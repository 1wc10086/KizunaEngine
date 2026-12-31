import 'dart:async';
import 'dart:ffi';
import 'dart:isolate';
import 'dart:typed_data';

import '../diagnostics/crash.dart';
import '../platform/app_paths.dart';
import '../text/host_text.dart';
import 'engine_error.dart';
import 'native.dart';
import 'protocol_consts.dart';
import 'wire.dart';

// 取请求头里的 seq：每条通道的所有 RPC 共用一个回包端口，靠 seq 配对，
// 所以 worker 的每条回包都必须带上请求里的 seq（包括 native 库加载失败的兜底应答）。
int _requestSeq(Object? message) {
  if (message is! Uint8List || message.length < 12) {
    return 0;
  }
  return ByteData.sublistView(message).getUint32(8, Endian.little);
}

// 参数 = [回包端口, native 库的基名, 字形光栅化端口]：基名决定 worker 打开
// libenginego 还是 libenginekr（作品走哪个内核由主 isolate 在 spawn 时定，worker
// 内不再二次判断）。第三项非空表示要安装宿主字形 hook：C 侧在 **调用线程** 上
// 同步回调，所以 NativeCallable 只能由这个 isolate 创建（见 host_text.dart）。
// 注意：字形 hook 是进程级全局变量，一旦本 worker 装上，**任何** 调用 enginekr
// 的线程都会被回调进来。所以 enginekr 只允许由本 isolate 调 KzcEngineInvoke
// （EngineBridge.spawn 因此不为 enginekr 起 compose worker）。
// ready 消息 = [worker 的请求端口, engine handle 地址(int)]。地址为 0 表示 handle
// 没建起来（native 库缺失等）：主 isolate 据此跳过 compose worker，两个 worker 都照旧
// 对每个请求回错误响应。
void _engineWorkerMain(List<Object?> args) {
  final mainPort = args[0] as SendPort;
  final nativeLibrary = args[1] as String;
  final rasterizerPort = args.length > 2 ? args[2] as SendPort? : null;
  final crashLogDir = args.length > 3 ? args[3] as String? ?? '' : '';
  final incoming = ReceivePort();
  NativeEngineBindings? bindings;
  Pointer<Void>? handle;
  Object? failure;
  try {
    bindings = NativeEngineBindings.open(nativeLibrary);
    // 原生崩溃日志要早于 create()：从建引擎到进游戏的每一步都可能被信号打死，
    // 报告只能由 C++ 侧 signal 处理器写进私有目录（见 core/diagnostics/crash.dart）。
    if (crashLogDir.isNotEmpty) {
      installNativeCrashLog(bindings.library, crashLogDir);
    }
    // 必须早于 create()：引擎一建好就可能开始排版，晚注册会让前几帧白走 FreeType。
    if (rasterizerPort != null) {
      installHostText(bindings.library, rasterizerPort);
    }
    handle = bindings.create();
  } catch (error) {
    failure = error;
  }
  final created = handle;
  if (created == null || created == nullptr) {
    mainPort.send(<Object?>[incoming.sendPort, 0,
        failure?.toString() ?? "native engine creation failed"]);
    incoming.listen((message) {
      final parts = message as List;
      final reply = parts[1] as SendPort;
      // shutdown（parts[0]==null）也要回 ack，否则 dispose 等不到。
      if (parts[0] == null) {
        incoming.close();
        // A subsequent KRKR session may register its callback as soon as the
        // previous worker acknowledges shutdown.
        uninstallHostText();
        reply.send(Uint8List(0));
        return;
      }
      reply.send(kzBuildErrorResponse(_requestSeq(parts[0]),
          failure?.toString() ?? 'native engine creation failed'));
    });
    return;
  }
  final engine = bindings!;
  // 把 handle 地址交给主 isolate：它据此 spawn compose worker —— 两个 worker 共享同一个
  // 引擎实例，Go 侧按 uintptr 在 handles 表里查到同一个 *handle。
  mainPort.send(<Object?>[incoming.sendPort, created.address]);
  Pointer<Void>? owned = created;
  incoming.listen((message) {
    final parts = message as List;
    final reply = parts[1] as SendPort;
    if (parts[0] == null) {
      final h = owned;
      owned = null;
      incoming.close();
      // 先 destroy 再注销 hook：注销会先把 C 侧指针置空，但中间若还有渲染线程，
      // 顺序反了就会调到已关闭的 NativeCallable。
      if (h != null) {
        engine.destroy(h);
      }
      uninstallHostText();
      reply.send(Uint8List(0));
      return;
    }
    final request = parts[0] as Uint8List;
    try {
      reply.send(engine.invoke(owned!, request));
    } catch (error) {
      reply.send(kzBuildErrorResponse(_requestSeq(request), '$error'));
    }
  });
}

// compose 专用 worker：只跑 OpCompose，参数是 [回包/控制端口, engine handle 地址, native 库基名]。
//
// 它不创建也不销毁 handle —— 句柄归属权始终在主 worker 手里，这里拿到的只是一个整数地址，
// 用 Pointer.fromAddress 还原后直接交给 KzEngineInvoke。Go 侧每次调用都用 uintptr 在
// handles 表里查同一个 *handle。自 1.0.4 回退后 OpCompose 以 composeMu → mu
// 整段持 mu（见 enginego/capi/capi.go 的 dispatchCompose），与其余 op 串行，两
// 个 isolate 并发调用只会排队、不会真并发（Dart 侧另由 EngineBridge 的
// _composeFlight 单飞），因此共享同一个句柄值是安全的。
//
// 库基名必须与主 worker 一致：两个 isolate 打开同一份库，handle 才属于同一张句柄表。
//
// 生命周期：收到 shutdown（null）时只关闭自己的输入口并回 ack，绝不 destroy。
// 主 isolate 必须先等到这个 ack 才能让主 worker destroy handle —— listen 回调是串行
// 执行的，ack 只会在排在它前面的消息（含其中的同步 FFI 调用）彻底跑完之后才发出，
// 所以 ack 到手就等于"本 isolate 不会再碰这个指针"，此后 destroy 才是内存安全的。
void _composeWorkerMain(List<Object?> args) {
  final mainPort = args[0] as SendPort;
  final handle = Pointer<Void>.fromAddress(args[1] as int);
  final nativeLibrary = args[2] as String;
  final incoming = ReceivePort();
  mainPort.send(incoming.sendPort);
  NativeEngineBindings? bindings;
  try {
    bindings = NativeEngineBindings.open(nativeLibrary);
  } catch (_) {
    // native 库打不开就直接退出：主 isolate 的 onExit 会把这条通道标记为已死并 reject
    // 在飞请求，composeIsolate() 之后每一帧都回退到主 worker 的合成路径，画面不冻结。
    incoming.close();
    return;
  }
  final engine = bindings;
  incoming.listen((message) {
    final parts = message as List;
    final reply = parts[1] as SendPort;
    if (parts[0] == null) {
      incoming.close();
      reply.send(Uint8List(0));
      return;
    }
    final request = parts[0] as Uint8List;
    try {
      reply.send(engine.invoke(handle, request));
    } catch (error) {
      reply.send(kzBuildErrorResponse(_requestSeq(request), '$error'));
    }
  });
}

// 一条"主 isolate ↔ 某个 worker isolate"的 RPC 通道：一个请求端口、一个共享回包端口、
// 一张 seq→completer 配对表、独立的 seq 计数器，外加错误/退出端口。
// 主 worker 与 compose worker 各持一条：端口不同、配对表与 seq 空间互不相干，
// 两条通道同时有请求在飞也不会串号。
class EngineRpcChannel {
  EngineRpcChannel(this._port, this._inbox, this._errors, this._exits) {
    _inbox.listen(_onResponse);
    _errors.listen(_onError);
    _exits.listen(_onExit);
  }

  final SendPort _port;
  final ReceivePort _inbox;
  final ReceivePort _errors;
  final ReceivePort _exits;
  final Map<int, Completer<Uint8List>> _pending = <int, Completer<Uint8List>>{};
  // isolate 自己死掉（native 崩溃等）时用它叫醒 shutdown：否则等 ack 会永久挂住。
  final Completer<void> _exited = Completer<void>();
  int _seq = 0;
  bool _closed = false;

  /// isolate 已经退出（或崩溃）：在飞调用已被 reject，新的调用没有意义。
  bool get dead => _exited.isCompleted;

  // 跳过 0 与仍在飞的号：32 位回绕时才可能撞上。
  int _nextSeq() {
    var seq = _seq;
    do {
      seq = (seq + 1) & 0xFFFFFFFF;
    } while (seq == 0 || _pending.containsKey(seq));
    _seq = seq;
    return seq;
  }

  Future<KzReader> invoke(int op, Uint8List payload) async {
    if (_closed) {
      throw const KzEngineException('engine bridge is closed');
    }
    final seq = _nextSeq();
    final completer = Completer<Uint8List>();
    _pending[seq] = completer;
    try {
      _port.send(<Object?>[kzBuildRequest(op, seq, payload), _inbox.sendPort]);
      final raw = await completer.future;
      final response = kzParseResponse(raw);
      if (response.status != KzStatus.ok) {
        throw KzEngineException(
            response.reader.str(KzField.f42), response.status);
      }
      return response.reader;
    } finally {
      // 正常回包、被 reject、发起方提前放弃，都要把占位清掉，否则回绕时会误判 seq 占用。
      _pending.remove(seq);
    }
  }

  // 用响应头里的 seq 找回发起这次调用的 completer；迟到/未知 seq 直接丢弃。
  void _onResponse(Object? message) {
    if (message is! Uint8List || message.length < 16) {
      // 这个端口上只会有响应报文：出现短包说明协议已经错乱，
      // 不能让在飞请求静默挂死，统一报错。
      rejectPending('malformed engine response');
      return;
    }
    final seq = ByteData.sublistView(message).getUint32(8, Endian.little);
    final completer = _pending.remove(seq);
    if (completer == null || completer.isCompleted) {
      return;
    }
    completer.complete(message);
  }

  void _onError(Object? error) {
    rejectPending('engine isolate error: $error');
  }

  void _onExit(Object? _) {
    if (!_exited.isCompleted) {
      _exited.complete();
    }
    rejectPending('engine isolate exited');
  }

  // isolate 出错/退出后回包永远不会来：在飞调用必须以异常结束，而不是永久挂住。
  void rejectPending(String message) {
    if (_pending.isEmpty) {
      return;
    }
    final pending = _pending.values.toList(growable: false);
    _pending.clear();
    for (final completer in pending) {
      if (!completer.isCompleted) {
        completer.completeError(KzEngineException(message));
      }
    }
  }

  // 请 worker 关掉自己的输入口并回 ack。返回即代表该 isolate 不会再发起新的 FFI 调用
  // （回调串行，ack 排在它前面所有消息之后）；isolate 已经死过时由 dead 立刻叫醒，不空等。
  Future<void> shutdown() async {
    if (_closed) {
      return;
    }
    _closed = true;
    final ack = ReceivePort();
    _port.send(<Object?>[null, ack.sendPort]);
    await Future.any<void>(<Future<void>>[
      ack.first.then<void>((_) {}),
      _exited.future,
    ]);
    ack.close();
  }

  void close() {
    _inbox.close();
    _errors.close();
    _exits.close();
  }
}

/// Owns the native library workers and their request/reply channels.
class EngineTransport {
  EngineTransport._(this.logic, this._logicIsolate, this.compose,
      this._composeIsolate);

  final EngineRpcChannel logic;
  final EngineRpcChannel? compose;
  final Isolate _logicIsolate;
  final Isolate? _composeIsolate;

  static Future<EngineTransport> spawn({
    String nativeLibrary = 'enginego',
    bool composeWorker = true,
  }) async {
    final ready = ReceivePort();
    final inbox = ReceivePort();
    final errors = ReceivePort();
    final exits = ReceivePort();
    // 字形光栅化服务跑在 root isolate（调用 spawn 的这个）：dart:ui 的文字/
    // 图像 API 只有这里保证可用。服务是进程内单例（main.dart 启动时已经建好，
    // 这里 ensure 只是兜底），生命周期跟着进程走，不由单个引擎实例关闭——
    // 播放页退出后马上又进下一部作品时，worker 会重新连同一个端口。
    final rasterizer =
        nativeLibrary == 'enginekr' ? HostTextRasterizer.ensure() : null;
    // 原生崩溃日志目录与 Dart 崩溃日志同一个（<appPrivate>/crashes）：signal
    // 处理器要尽早拿到目录，所以随 spawn 传给 worker，在 create() 之前装好。
    String crashLogDir = '';
    try {
      final support = await appPrivateDirectory();
      crashLogDir = '${support.path}/crashes';
    } catch (_) {
      // 目录解析失败就让崩溃报告退化到 stderr/logcat，不影响启动。
    }
    // errorsAreFatal: false —— worker 里的未捕获异常经 errors 端口回报，在飞请求全部 reject；
    // 真死了还有 exits 端口叫醒等待方（原实现只有一个 ready 端口，请求会永久挂住）。
    try {
      final isolate = await Isolate.spawn<List<Object?>>(
        _engineWorkerMain,
        <Object?>[ready.sendPort, nativeLibrary, rasterizer?.sendPort, crashLogDir],
        onError: errors.sendPort,
        onExit: exits.sendPort,
        errorsAreFatal: false,
      );
      final hello = await ready.first as List;
      ready.close();
      // handle 由主 worker 创建（ready 消息里带回地址），compose worker 只拿这个地址用。
      final handleAddress = hello[1] as int;
      final main = EngineRpcChannel(hello[0] as SendPort, inbox, errors, exits);
      if (handleAddress == 0) {
        // Shut down the partially initialized worker before exposing the error.
        // The next launch may immediately install a new KRKR text callback.
        await main.shutdown();
        isolate.kill();
        main.close();
        throw NativeEngineLaunchException(nativeLibrary,
            hello.length > 2 ? hello[2].toString() : 'native engine creation failed');
      }
      EngineRpcChannel? compose;
      Isolate? composeIsolate;
      if (composeWorker && handleAddress != 0 && rasterizer == null) {
        // compose worker 用自己的一套端口：回包/错误/退出三对都与主 worker 独立，
        // 一边死掉不影响另一边，配对表也不会串号。
        final composeReady = ReceivePort();
        final composeInbox = ReceivePort();
        final composeErrors = ReceivePort();
        final composeExits = ReceivePort();
        try {
          composeIsolate = await Isolate.spawn<List<Object?>>(
            _composeWorkerMain,
            <Object?>[composeReady.sendPort, handleAddress, nativeLibrary],
            onError: composeErrors.sendPort,
            onExit: composeExits.sendPort,
            errorsAreFatal: false,
          );
          final composePort = await composeReady.first as SendPort;
          composeReady.close();
          compose = EngineRpcChannel(
              composePort, composeInbox, composeErrors, composeExits);
        } catch (_) {
          // 第二个 isolate 起不来不该拖垮引擎：回收它的端口，
          // composeIsolate() 会走主 worker 的合成路径，画面照出，只是改走主通道排队
          // （Go 侧合成本就与逻辑 RPC 串行，见 dispatchCompose）。
          composeIsolate?.kill();
          composeReady.close();
          composeInbox.close();
          composeErrors.close();
          composeExits.close();
          compose = null;
          composeIsolate = null;
        }
      }
      return EngineTransport._(main, isolate, compose, composeIsolate);
    } catch (_) {
      // 起不来时（native 库缺失等）端口全部回收：留着就是四个收不到消息的 ReceivePort。
      ready.close();
      inbox.close();
      errors.close();
      exits.close();
      rethrow;
    }
  }


  Future<void>? _closing;

  Future<void> close() => _closing ??= _close();

  Future<void> _close() async {
    // The compose worker borrows the main worker's handle. Its shutdown
    // acknowledgement must arrive before the main worker destroys that handle.
    await compose?.shutdown();
    await logic.shutdown();
    _composeIsolate?.kill();
    _logicIsolate.kill();
    logic.rejectPending('engine bridge is closed');
    compose?.rejectPending('engine bridge is closed');
    logic.close();
    compose?.close();
  }
}
