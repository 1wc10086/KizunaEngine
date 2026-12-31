import 'dart:async';
import 'dart:ffi';
import 'dart:typed_data';

import 'package:ffi/ffi.dart';

import 'native.dart';
import '../../domain/model/draw_list.dart';
import '../../domain/model/engine_models.dart';
import 'draw_list_codec.dart';
import 'engine_error.dart';
import 'engine_transport.dart';
import '../../domain/model/scan_entry.dart';
import 'protocol_consts.dart';
import 'wire.dart';

export '../../domain/model/scan_entry.dart';
export '../../domain/model/engine_models.dart';
export 'engine_error.dart';

typedef RasterTickResult = ({
  EngineFrameSnapshot snapshot,
  bool framePending,
  ComposeResult? bitmap,
  KrkrTextureResult? texture,
});

typedef KrkrTextureResult = ({
  KrkrTextureStatus status,
  int width,
  int height,
});

enum KrkrTextureStatus {
  unavailable, queued, ready, failed, resize;

  bool get requiresBitmap => this == unavailable || this == failed;
}

/// 把 YU-RIS 启动配置写进 OpOpen 请求体。
///
/// 空串 / 0 = "自动/默认"，字段整体省略：旧库不认识 f135..f137 时不会
/// 被当成坏请求，其它品牌的报文也与加这个功能之前逐字节相同。
/// 单独抽出来的目的是让 [EngineBridge.open] 与 [buildOpenRequest]（测试用）
/// 共用一份"省略规则"，避免两处各写一遍后漂移。
void writeYurisLaunchFields(
  KzWriter writer, {
  String patch = '',
  String fontFamily = '',
  int initialFps = 0,
}) {
  final trimmedPatch = patch.trim();
  final trimmedFamily = fontFamily.trim();
  if (trimmedPatch.isNotEmpty) {
    writer.str(KzField.yurisPatch, trimmedPatch);
  }
  if (trimmedFamily.isNotEmpty) {
    writer.str(KzField.yurisFontFamily, trimmedFamily);
  }
  if (initialFps > 0) {
    writer.u32(KzField.yurisInitialFps, initialFps);
  }
}

/// 构造 OpOpen 的请求体（与 [EngineBridge.open] 完全同一份编码）。
///
/// 独立成顶层函数是为了能在纯 Dart 测试里断言 wire 字段号与省略语义，
/// 不需要加载原生库或起 isolate。
Uint8List buildOpenRequest({
  required String dir,
  String brandId = '',
  List<String> extraDirs = const <String>[],
  String cacheDir = '',
  String yurisPatch = '',
  String yurisFontFamily = '',
  int yurisInitialFps = 0,
}) {
  final writer = KzWriter();
  writer.str(KzField.f1, dir);
  writer.str(KzField.f44, brandId);
  writer.strList(KzField.f7, extraDirs);
  writer.str(KzField.f10, cacheDir);
  writeYurisLaunchFields(
    writer,
    patch: yurisPatch,
    fontFamily: yurisFontFamily,
    initialFps: yurisInitialFps,
  );
  return writer.takeBytes();
}

class EngineBridge {
  // 逻辑通道：pointer/advance/run/frame/audio/save/scenes… 全部走它。
  final EngineTransport _transport;
  EngineRpcChannel get _main => _transport.logic;
  // compose 专用通道：只跑 OpCompose。Go 侧自 1.0.4 回退后 OpCompose 与其余 op
  // 同持 mu 串行执行（见 enginego/capi/capi.go 的 dispatchCompose），并不真并发；
  // 独立通道只避免合成在 Dart 通道上排队堵住逻辑 RPC。
  // null 表示第二个 worker 没能起来（handle 没建起来或 spawn 失败）：此时
  // composeIsolate() 直接回退到 _main 的合成路径，行为与只有一个 worker 时一致。
  /// 最近一次 drawList() 带回的文字覆盖层（与清单一同解析）。
  TextRunSnapshot _lastRunsFromDrawList = const <TextRun>[];

  /// 引擎是否支持 GPU 合成清单。首次探测成功后置位；判定"不支持"后永久
  /// 关闭（避免每帧多一次空 RPC）。旧库/非 yuris 品牌一开始就是 false。
  bool _drawListSupported = true;
  bool get drawListSupported => _drawListSupported;
  void disableDrawList() { _drawListSupported = false; }

  /// 取最近一次 drawList() 的文字 layer（清单路径专用）。
  TextRunSnapshot get lastDrawListRuns => _lastRunsFromDrawList;

  EngineRpcChannel? get _compose => _transport.compose;
  bool _closed = false;

  /// 引擎是否"一帧一调用"自主推进（krkr 内核：每次 run/advance 恰好跑一个
  /// SDL_AppIterate，动画节奏由引擎自己的墙上时钟决定）。
  ///
  /// 宿主原来的 run 自旋（一次 advance 之后连跑最多 64 个 run，直到 120ms 用尽）
  /// 是为 Go 引擎设计的：Go 的 run 是一次脚本命令预算，返回 cont 表示"还有活没干完"。
  /// krkr 的 run 返回 cont 只表示"引擎还活着"，于是宿主会以 CPU 上限暴力重绘，
  /// 每个 16ms tick 都烧掉 120ms 的整帧软件渲染——这正是"有动画时帧率很低、很卡"
  /// 的来源。krkr 每 tick 只该推进一帧：引擎侧动画按真实时间走，不走预算。
  final bool frameDriven;

  /// OpCompose 的输出格式由原生库决定。Go 的 capi 统一输出 BGRA，
  /// C++ KiriKiri 直接输出 RGBA；品牌内部的显存格式不影响此契约。
  final bool composeBgra;
  // 合成缓冲持久复用：原先每帧 calloc+free 3.69MB 会造成持续 GC 压力，
  // 分辨率不变时同一块内存可以一直用。两条通道共用同一块缓冲也不会并发写：
  // 调用方单飞，同一时刻最多只有一个 compose 在飞（Go 侧另以 composeMu → mu
  // 整段持逻辑锁串行兜底，见 enginego/capi/capi.go 的 dispatchCompose）。
  Pointer<Uint8>? _composeBuf;
  int _composeBufSize = 0;
  // 记录在飞的 compose：dispose 时必须等它写完再释放缓冲，否则会踩已释放内存。
  ({Future<KzReader> reply, Uint8List pixels})? _composeFlight;
  final _nativeComposePixels = Expando<Pointer<Uint8>>();

  /// Allocates a presentation buffer. KRKR can write straight into the pixel
  /// ring across isolates, so the UI isolate does not copy every decoded frame.
  Uint8List allocateComposePixels(int length) {
    if (!frameDriven && !rasterFramesSupported) return Uint8List(length);
    final pointer = malloc<Uint8>(length);
    final pixels = pointer.asTypedList(length, finalizer: malloc.nativeFree);
    _nativeComposePixels[pixels] = pointer;
    return pixels;
  }
  // 旧库不认识 OpFrame(37) 时会回 StatusBadRequest；撞到一次即置 false，
  // 之后调用方直接走 text+state+audio 三连 RPC（等价旧行为），不再白跑一个失败往返。
  bool _frameSupported = true;
  bool _rasterFramesSupported = false;
  bool get rasterFramesSupported => _rasterFramesSupported;

  String _brandId = '';
  String get brandId => _brandId;
  String _engineVariant = '';
  String get engineVariant => _engineVariant;

  /// 同为 brandId == kaguya 时区分 classic 与 VRM/gamesys 子引擎：
  /// 只有 classic 把标题/菜单/历史/设置全部自绘进帧，才能安全关掉宿主覆盖层。
  bool get isKaguyaClassic =>
      _brandId == 'kaguya' && _engineVariant == 'kaguya-classic';

  bool _playbackFramesSupported = false;
  bool get playbackFramesSupported => _playbackFramesSupported;

  EngineBridge._(this._transport,
      {required this.frameDriven, required this.composeBgra});

  /// [nativeLibrary] 是要加载的引擎库基名：`enginego`（Go 引擎）或 `enginekr`
  /// （C++ KiriKiri 内核）。两个 worker 必须打开同一份库，handle 才属于同一张句柄表。
  ///
  /// 走 enginekr 时会顺带装上宿主字形 hook（见 `core/text/host_text.dart`）：C 侧
  /// 在调用 `KzcEngineInvoke` 的线程上同步回调，而 `NativeCallable.isolateLocal`
  /// 只允许在创建它的那个 isolate 上被调用。hook 是进程级全局函数指针，compose
  /// worker 一旦也调 enginekr（合成阶段必然排版文字），回调就会跨 isolate 进来 ——
  /// 那是未定义行为。所以 enginekr 不启动 compose worker：OpCompose 回退到主 worker，
  /// `composeIsolate()` 内部本来就有一条等价且已验证的回退路径。
  ///
  /// 代价可以忽略：`enginekr::engine_core::invoke` 本来就是所有 op 共用一把 mutex
  /// （见 other/enginekr/include/enginekr/feature/engine.cppm），两个 worker 对 enginekr 也
  /// 从不真并发；Go 引擎自 1.0.4 回退后 OpCompose 同样整段持 mu（composeMu → mu，
  /// 见 enginego/capi/capi.go 的 dispatchCompose），与逻辑 op 串行。
  /// [composeWorker] 为 false 时不起 compose 专用 isolate：游戏库扫描只发
  /// op 23、永远不合成，第二个 worker 纯属浪费（spawn 成本 + 常驻内存）。
  /// 播放页保持默认 true：独立通道只隔离 Dart 侧通道排队，合成仍与逻辑 RPC 串行。
  static Future<EngineBridge> spawn({
    String nativeLibrary = 'enginego',
    bool composeWorker = true,
  }) async {
    final transport = await EngineTransport.spawn(
      nativeLibrary: nativeLibrary,
      composeWorker: composeWorker,
    );
    return EngineBridge._(
      transport,
      frameDriven: nativeLibrary == 'enginekr',
      composeBgra: nativeLibrary == 'enginego',
    );
  }

  static String nativeVersion({String nativeLibrary = 'enginego'}) =>
      NativeEngineBindings.open(nativeLibrary).versionString();

  // 逻辑 RPC 全部经主通道；_closed 由 dispose 置位，之后一律立刻失败（与旧行为一致）。
  Future<KzReader> _invoke(int op, Uint8List payload) async {
    if (_closed) {
      throw const KzEngineException('engine bridge is closed');
    }
    return _main.invoke(op, payload);
  }

  Future<void>? _disposing;

  Future<void> dispose() => _disposing ??= _dispose();

  Future<void> _dispose() async {
    _closed = true;
    // 1) 先等在飞的 compose 收尾：这次合成可能已把 _composeBuf.address 交给 Go 侧写入，
    //    此刻 free 会让 Go 写进已释放的内存。_closed 已置位，新的 compose 不会开始。
    final flight = _composeFlight;
    if (flight != null) {
      try {
        await flight.reply;
      } catch (_) {}
    }
    // 2) 关 compose worker 的输入口并等 ack。必须早于第 4 步：主 worker 的 shutdown 会
    //    destroy handle，此时若 compose worker 还能调用 KzEngineInvoke 就是 use-after-free。
    //    ack 的含义：它已经处理完排在 shutdown 之前的所有消息（回调串行），
    //    所以这一步之后这条通道不可能再有任何 FFI 在跑或在排队。
    final compose = _compose;
    if (compose != null) {
      await compose.shutdown();
    }
    // 3) 到这一步合成通道已彻底停用（第 1 步保证了没有在飞的合成，第 2 步的 ack 保证了
    //    没有排在后面的合成），可以安全释放持久合成缓冲。
    final buffer = _composeBuf;
    _composeBuf = null;
    _composeBufSize = 0;
    if (buffer != null) {
      calloc.free(buffer);
    }
    // The transport owns the native handle and all isolate ports.
    await _transport.close();
  }

  EngineStep _stepOf(KzReader reader) =>
      EngineStep.fromValue(reader.u32(KzField.f10));

  // 下面三个解析函数同时服务旧 op（Text/State/Audio）与 OpFrame(37)：字段号逐一对齐，
  // 共用一份实现避免新增 op 后两边解析漂移（缺字段时 KzReader 返回默认值，不会抛）。
  static List<AudioEvent> _parseAudio(KzReader reader) {
    final out = <AudioEvent>[];
    reader.each(KzField.f26, (sub) {
      out.add((
        kind: sub.u32(KzField.f27),
        path: sub.str(KzField.f1),
        volume: sub.f64(KzField.f28),
        loop: sub.boolean(KzField.f29),
        channel: sub.u32(KzField.f3),
        group: sub.u32(KzField.f69),
        names: sub.strList(KzField.f70),
        frames: sub.u32(KzField.f71),
        paused: sub.boolean(KzField.audioPaused),
        startMs: sub.u32(KzField.audioStartMs),
        serial: sub.u32(KzField.audioSerial),
        loopStartMs: sub.u32(KzField.audioLoopStartMs),
        loopEndMs: sub.u32(KzField.audioLoopEndMs),
        fadeInMs: sub.u32(KzField.audioFadeInMs),
        // Absent rate means the legacy 1.0, not silence.
        rate: sub.has(KzField.audioRate) ? sub.f64(KzField.audioRate) : 1.0,
      ));
    });
    return out;
  }

  static EngineText _parseText(KzReader reader) {
    return (
      speaker: reader.str(KzField.f30),
      text: reader.str(KzField.f31),
      awaiting: reader.u32(KzField.f32),
    );
  }

  // f104 是"列表的列表"：外层列表的每个元素是一段文字的字段表。
  // 缺失（旧库或还没合成过帧）时 each 什么都不回调，自然得到空列表。
  static TextRunSnapshot _parseTextRuns(KzReader reader) {
    final out = <TextRun>[];
    reader.each(KzField.textRuns, (run) {
      final bands = <TextRevealBand>[];
      run.each(KzField.runRevealBands, (band) {
        final left = band.i32(1);
        final right = band.i32(2);
        final opacity = band.u32(3);
        if (right > left && opacity > 0 && opacity <= 64) {
          bands.add((left: left, right: right, opacity: opacity));
        }
      });
      out.add((
        text: run.str(KzField.runText),
        x: run.i32(KzField.f13),
        y: run.i32(KzField.f14),
        size: run.i32(KzField.runSize),
        color: run.u32(KzField.runColor),
        outline: run.u32(KzField.runOutline),
        shadow: run.i32(KzField.runShadow),
        color2: run.u32(KzField.runColor2),
        hasColor2: run.boolean(KzField.runHasColor2),
        gradation: run.u32(KzField.runGradation),
        strokeColor: run.u32(KzField.runStrokeColor),
        strokeWidth: run.i32(KzField.runStrokeWidth),
        shadowX: run.i32(KzField.runShadowX),
        shadowY: run.i32(KzField.runShadowY),
        shadowColor: run.u32(KzField.runShadowColor),
        align: run.u32(KzField.runAlign),
        width: run.i32(KzField.runWidth),
        bold: run.boolean(KzField.runBold),
        fontFamily: run.str(KzField.runFontFamily),
        image: run.str(KzField.runImage),
        imageWidth: run.i32(KzField.runImageWidth),
        imageHeight: run.i32(KzField.runImageHeight),
        imageTint: run.u32(KzField.runTint),
        imageHasTint: run.boolean(KzField.runHasTint),
        rotation: run.f64(KzField.runRotation),
        // Alpha is only written when the run carries one; absent = opaque.
        alpha: run.has(KzField.runAlpha)
            ? run.f64(KzField.runAlpha).clamp(0.0, 1.0).toDouble()
            : 1.0,
        vertical: run.boolean(KzField.runVertical),
        order: run.i32(KzField.runOrder),
        layer: run.i32(KzField.runLayer),
        wipeOrder: run.i32(KzField.runWipeOrder),
        wipeLayer: run.i32(KzField.runWipeLayer),
        wipePartition: run.i32(KzField.runWipePartition),
        wipeOld: run.boolean(KzField.runWipeOld),
        seq: run.i32(KzField.runSeq),
        seqBefore: run.boolean(KzField.runSeqBefore),
        clipWidth: run.i32(KzField.runClipWidth),
        revealBands: bands.isEmpty
            ? const <TextRevealBand>[]
            : List<TextRevealBand>.unmodifiable(bands),
      ));
    });
    return out;
  }

  static EngineState _parseState(KzReader reader) {
    return (
      bgm: reader.str(KzField.f35),
      pc: reader.u32(KzField.f36),
      scene: reader.u32(KzField.f37),
      animating: reader.boolean(KzField.f38),
      waitMs: reader.u32(KzField.f45),
      messageWindowVisible: reader.boolean(KzField.f46),
      engineMessageWindow: reader.boolean(KzField.f82),
      awaitingName: reader.boolean(KzField.f47),
      promptIsYesNo: reader.boolean(KzField.f92),
      enginePrompt: reader.boolean(KzField.f103),
      promptMaxLength: reader.u32(KzField.promptMaxLength),
      backlogActive: reader.boolean(KzField.f48),
      replayActive: reader.boolean(KzField.f49),
      instructionStart: reader.u32(KzField.f60),
      namePrompt: reader.str(KzField.f79),
      hostRequest: reader.str(KzField.f80),
      hostRequestSerial: reader.u32(KzField.f81),
      messageUnread: reader.boolean(KzField.f88),
      ceaseSkip: reader.boolean(KzField.f89),
      skipUnread: reader.boolean(KzField.f90),
      autoWait: reader.u32(KzField.f91),
      autoActive: (reader.u32(KzField.playbackModes) & 1) != 0,
      skipActive: (reader.u32(KzField.playbackModes) & 2) != 0,
    );
  }

  /// 打开游戏目录。
  ///
  /// [yurisPatch]/[yurisFontFamily]/[yurisInitialFps] 是 YU-RIS 专属的可选
  /// 启动配置（字段号见 [KzField.yurisPatch]）。默认值即"不携带"，与加这些
  /// 字段之前的报文逐字节相同；Go 侧旧库忽略未知字段，其它品牌也根本不读。
  /// 谁该带这三个值由调用方（PlayerNotifier/PlayerScreen）决定，这里只做编码。
  Future<OpenResult> open({
    required String dir,
    String brandId = '',
    List<String> extraDirs = const <String>[],
    String cacheDir = '',
    String yurisPatch = '',
    String yurisFontFamily = '',
    int yurisInitialFps = 0,
  }) async {
    final payload = buildOpenRequest(
      dir: dir,
      brandId: brandId,
      extraDirs: extraDirs,
      cacheDir: cacheDir,
      yurisPatch: yurisPatch,
      yurisFontFamily: yurisFontFamily,
      yurisInitialFps: yurisInitialFps,
    );
    final reader = await _invoke(KzOp.open, payload);
    _playbackFramesSupported = reader.boolean(KzField.playbackFrames);
    _rasterFramesSupported = reader.boolean(KzField.rasterFrames);
    _brandId = reader.has(KzField.f44) ? reader.str(KzField.f44) : brandId;
    _engineVariant = reader.has(KzField.f8) ? reader.str(KzField.f8) : '';
    return (
      ok: reader.boolean(KzField.f1),
      width: reader.u32(KzField.f2),
      height: reader.u32(KzField.f3),
      title: reader.str(KzField.f4),
      version: reader.str(KzField.f5),
      brandId: reader.has(KzField.f44) ? reader.str(KzField.f44) : brandId,
    );
  }

  Future<EngineInfo> info() async {
    final reader = await _invoke(KzOp.info, Uint8List(0));
    return (
      width: reader.u32(KzField.f2),
      height: reader.u32(KzField.f3),
      title: reader.str(KzField.f4),
      sceneCount: reader.u32(KzField.f6),
      entryCount: reader.u32(KzField.f7),
    );
  }

  /// 新库附带首个逻辑步的结果。旧库仍可启动，但不在这里猜测 step。
  Future<EngineStep?> start({int entryId = 0}) async {
    final writer = KzWriter();
    writer.u32(KzField.f8, entryId);
    final reader = await _invoke(KzOp.start, writer.takeBytes());
    if (!reader.boolean(KzField.f1)) {
      throw const KzEngineException('engine start failed');
    }
    return reader.has(KzField.f10) ? _stepOf(reader) : null;
  }

  Future<EngineStep> run({required int budget}) async {
    final writer = KzWriter();
    writer.u32(KzField.f9, budget);
    return _stepOf(await _invoke(KzOp.run, writer.takeBytes()));
  }

  Future<EngineStep> advance() async =>
      _stepOf(await _invoke(KzOp.advance, Uint8List(0)));

  /// Advance one display tick in the engine and return its presentation data.
  /// An unaccepted action is retried on the next tick, not with another RPC
  /// in the same tick; the returned frame may contain its release sample.
  Future<EnginePlaybackFrame> playbackFrame({
    int action = KzPlaybackInput.none,
    int pointerOp = 0,
    int x = -1,
    int y = -1,
    int key = 0,
    int wheel = 0,
    bool hasCursor = false,
    bool auto = false,
    bool skip = false,
    bool requestSnapshot = false,
    required EngineStep previousStep,
    bool requestDrawList = true,
    bool transitionPSC = false,
    int retainedListSig = 0,
    int pauseMs = 0,
    EngineMovieProgress? movieProgress,
  }) async {
    final writer = KzWriter();
    writer.u32(KzField.f9, action);
    writer.u32(KzField.f10, previousStep.index);
    if (action == KzPlaybackInput.releaseAll && pauseMs > 0) {
      writer.u32(KzField.playbackPauseMs, pauseMs > 0xFFFFFFFF ? 0xFFFFFFFF : pauseMs);
    }
    if (action == KzPlaybackInput.pointer) {
      writer.u32(KzField.f12, pointerOp);
    } else if (action == KzPlaybackInput.key) {
      writer.u32(KzField.f58, key);
    } else if (action == KzPlaybackInput.wheel) {
      writer.i32(KzField.f59, wheel);
    }
    if (hasCursor || action == KzPlaybackInput.pointer) {
      writer.i32(KzField.f13, x);
      writer.i32(KzField.f14, y);
      writer.boolean(KzField.f17, true);
    }
    if (auto) {
      writer.boolean(KzField.f7, true);
    }
    if (skip) {
      writer.boolean(KzField.f11, true);
    }
    if (requestSnapshot) {
      writer.boolean(KzField.f15, true);
      if (movieProgress != null) {
        writer.list(KzField.playbackMovie, (list) {
          list.list(0, (item) {
            item.u32(KzField.f69, movieProgress.serial);
            item.u32(KzField.audioStartMs, movieProgress.positionMs);
            item.u32(KzField.f3, movieProgress.loops);
          });
        });
      }
    }
    if (requestDrawList && _drawListSupported) {
      writer.boolean(KzField.f16, true);
      writer.u32(KzField.f2, KzDrawListCapability.solidRects |
          KzDrawListCapability.uploadTiles |
          KzDrawListCapability.affineLayers |
          KzDrawListCapability.siglusBlend |
          (transitionPSC
              ? KzDrawListCapability.transitionPsc | KzDrawListCapability.siglusMask
              : 0));
      if (retainedListSig != 0) {
        writer.u64(KzField.retainedListSig, retainedListSig);
      }
    }
    final reader = await _invoke(KzOp.playbackFrame, writer.takeBytes());
    final step = _stepOf(reader);
    final runs = _parseTextRuns(reader);
    EngineFrameSnapshot? snapshot;
    reader.each(KzField.playbackSnapshot, (sub) {
      snapshot = (
        step: step,
        text: _parseText(sub),
        state: _parseState(sub),
        audio: _parseAudio(sub),
        runs: runs,
        movie: null,
        surfaceMovies: null,
      );
    });
    final list = parseDrawList(reader);
    EnginePlaybackMovie? movie;
    reader.each(KzField.playbackMovie, (item) {
      movie = _parsePlaybackMovie(item);
    });
    final surfaceMovies = <EnginePlaybackMovie>[];
    reader.each(KzField.playbackSurfaceMovies, (item) {
      surfaceMovies.add(_parsePlaybackMovie(item));
    });
    return (
      step: step,
      inputAccepted: reader.boolean(KzField.f1),
      textPresentationPending: reader.boolean(KzField.textPresentationPending),
      nativeCursorHidden: reader.boolean(KzField.nativeCursorHidden),
      menuOwnsPointer: reader.boolean(KzField.playbackMenuOwnsPointer),
      snapshot: snapshot,
      packet: list == null
          ? null
          : KzFramePacket(list: list, textures: parseBakedTextures(reader, 136)),
      runs: runs,
      movie: movie,
      surfaceMovies: snapshot == null ? null : surfaceMovies,
    );
  }

  Future<EngineStep> choose(int index) async {
    final writer = KzWriter();
    writer.u32(KzField.f11, index);
    return _stepOf(await _invoke(KzOp.choose, writer.takeBytes()));
  }

  Future<EngineStep> pointer(int sub, int x, int y) async {
    final writer = KzWriter();
    writer.u32(KzField.f12, sub);
    writer.i32(KzField.f13, x);
    writer.i32(KzField.f14, y);
    return _stepOf(await _invoke(KzOp.pointer, writer.takeBytes()));
  }

  // 主 worker 上的合成：compose worker 不可用时的回退路径（也保留了改动前的调用方式）。
  Future<ComposeResult> compose(Uint8List dst, {int width = 0, int height = 0}) =>
      _composeOn(_main, dst, width, height);

  // compose 专用 isolate 上的合成：把 OpCompose 从逻辑链路上摘下来。注意并不真并发：
  // Go 侧自 1.0.4 回退后 dispatchCompose 以 composeMu → mu 整段持逻辑锁，与
  // pointer/advance/run 串行（Dart 侧另有 _composeFlight 单飞）。
  // 两条通道发的是同一个 OpCompose，只是"从哪条通道发"不同。
  Future<ComposeResult> composeIsolate(Uint8List dst, {int width = 0, int height = 0}) async {
    final channel = _compose;
    if (channel == null || channel.dead) {
      // 第二个 worker 起来失败、或它在运行中崩了：回退主 worker，画面不冻结，
      // 代价只是这一帧的合成重新走主通道排队（Go 侧本就与逻辑 op 串行）。
      return compose(dst, width: width, height: height);
    }
    try {
      return await _composeOn(channel, dst, width, height);
    } catch (_) {
      // channel.dead：这次请求在飞时 compose worker 死了（onExit 已 reject 在飞请求），
      // 本帧降级到主 worker 重试一次；此后每帧都会走上面那条回退分支。
      if (!channel.dead || _closed) {
        rethrow; // 引擎真的回了错误（未 open 等）：语义与改动前一致，交给调用方
      }
      return compose(dst, width: width, height: height);
    }
  }

  // OpCompose 的实际执行体，两条通道（主 worker / compose worker）共用。
  //
  // 回包里的 f104 是这一帧要画的文字：位置只对刚合成出的位图有效，所以必须和 dirty
  // 一起回来，宿主拿到就能直接画，不必再排一次 RPC。
  Future<ComposeResult> _composeOn(
      EngineRpcChannel channel, Uint8List dst, int width, int height) async {
    return _parseComposeResult(
        await _invokeWithPixels(channel, KzOp.compose, dst, width, height));
  }

  Future<KzReader> _invokeWithPixels(
      EngineRpcChannel channel, int op, Uint8List dst, int width, int height) async {
    if (_closed) {
      throw const KzEngineException('engine bridge is closed');
    }
    // A second caller can arrive while the first owns the native destination.
    // Wait for its response before resizing or reusing the shared buffer.
    while (_composeFlight != null) {
      try {
        await _composeFlight!.reply;
      } catch (_) {}
      if (_closed) {
        throw const KzEngineException('engine bridge is closed');
      }
    }
    final direct = _nativeComposePixels[dst];
    if (direct == null && (_composeBuf == null || _composeBufSize != dst.length)) {
      final old = _composeBuf;
      _composeBuf = null;
      _composeBufSize = 0;
      if (old != null) {
        calloc.free(old);
      }
      _composeBuf = calloc<Uint8>(dst.length);
      _composeBufSize = dst.length;
    }
    final buffer = direct ?? _composeBuf!;
    final writer = KzWriter();
    if (frameDriven || op == KzOp.run && rasterFramesSupported) {
      // KRKR returns the new canvas dimensions without scaling into an old
      // destination that the presenter would discard anyway.
      writer.boolean(KzField.f1, true);
    }
    writer.u64(KzField.f15, buffer.address);
    writer.u32(KzField.f16, dst.length);
    // 本次缓冲的几何：krkr 的启动选项窗口是 480x280，选完分辨率后画布会变成
    // 1920x1080。引擎按这里给出的尺寸写满缓冲区，并回包当前画布尺寸。
    writer.u32(KzField.surfaceWidth, width);
    writer.u32(KzField.surfaceHeight, height);
    final flight = channel.invoke(op, writer.takeBytes());
    // 登记在飞请求：dispose 要等它结束才能安全释放缓冲（缓冲地址已经交给 Go 侧写入）。
    final finished = flight.then((reader) {
      if (direct == null && reader.boolean(KzField.f17) &&
          (op == KzOp.compose || reader.has(KzField.canvasWidth))) {
        // 回包到达即代表 Go 侧已经写完这块缓冲（invoke 是同步 FFI），
        // 这里在主 isolate 上一次 memcpy 把它搬进调用方的 Uint8List。
        dst.setAll(0, buffer.asTypedList(dst.length));
      }
      return reader;
    });
    // Keep the finalizer-owned view live even if closing the player clears its ring.
    _composeFlight = (reply: finished, pixels: dst);
    try {
      return await finished;
    } finally {
      _composeFlight = null;
    }
  }

  static ComposeResult _parseComposeResult(KzReader reader) => (
        dirty: reader.boolean(KzField.f17),
        runs: _parseTextRuns(reader),
        width: reader.u32(KzField.canvasWidth),
        height: reader.u32(KzField.canvasHeight),
      );

  Future<List<EngineScene>> scenes() async {
    final reader = await _invoke(KzOp.scenes, Uint8List(0));
    final out = <EngineScene>[];
    reader.each(KzField.f18, (sub) {
      out.add((
        id: sub.u32(KzField.f19),
        name: sub.str(KzField.f20),
        group: sub.u32(KzField.f65),
        index: sub.u32(KzField.f66),
        title: sub.str(KzField.f80),
        images: sub.strList(KzField.f81),
        // 旧库不返回 f87 时按"已解锁"处理，避免整列表变灰（见 boolean 的 fallback）。
        unlocked: sub.boolean(KzField.f87, fallback: true),
      ));
    });
    return out;
  }

  Future<List<EngineSlot>> slots() async {
    final reader = await _invoke(KzOp.slots, Uint8List(0));
    final out = <EngineSlot>[];
    reader.each(KzField.f21, (sub) {
      out.add((
        index: sub.u32(KzField.f11),
        title: sub.str(KzField.f22),
        savedAt: sub.str(KzField.f24),
        summary: sub.str(KzField.f63),
        exists: sub.boolean(KzField.f64),
      ));
    });
    return out;
  }

  Future<bool> save(
    int slot,
    String title, {
    List<EngineAudioPosition> audio = const [],
    EngineMovieProgress? movie,
  }) async {
    final writer = KzWriter();
    writer.u32(KzField.f11, slot);
    writer.str(KzField.f24, title);
    if (audio.isNotEmpty) {
      writer.list(KzField.saveAudioPositions, (list) {
        for (final position in audio) {
          list.list(0, (item) {
            item.u32(KzField.f3, position.channel);
            item.u32(KzField.audioSerial, position.serial);
            item.u32(KzField.audioStartMs, position.positionMs);
          });
        }
      });
    }
    if (movie != null) {
      writer.list(KzField.playbackMovie, (list) {
        list.list(0, (item) {
          item.u32(KzField.f69, movie.serial);
          item.u32(KzField.f3, movie.loops);
          item.u32(KzField.audioStartMs, movie.positionMs);
        });
      });
    }
    final reader = await _invoke(KzOp.save, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<EngineStep> load(int slot) async => (await loadWithMedia(slot)).step;

  Future<({
    EngineStep step,
    EnginePlaybackMovie? movie,
    List<EnginePlaybackMovie> surfaceMovies,
  })> loadWithMedia(int slot) async {
    final writer = KzWriter();
    writer.u32(KzField.f11, slot);
    final reader = await _invoke(KzOp.load, writer.takeBytes());
    EnginePlaybackMovie? movie;
    reader.each(KzField.playbackMovie, (item) {
      movie = _parsePlaybackMovie(item);
    });
    final surfaceMovies = <EnginePlaybackMovie>[];
    reader.each(KzField.playbackSurfaceMovies, (item) {
      surfaceMovies.add(_parsePlaybackMovie(item));
    });
    return (step: _stepOf(reader), movie: movie, surfaceMovies: surfaceMovies);
  }

  Future<int> assetSize(String path) async {
    final writer = KzWriter();
    writer.str(KzField.f1, path);
    final reader = await _invoke(KzOp.assetSize, writer.takeBytes());
    return reader.u32(KzField.f25);
  }

  Future<int> readAsset(String path, Uint8List dst) async {
    final buffer = calloc<Uint8>(dst.length);
    try {
      final writer = KzWriter();
      writer.str(KzField.f1, path);
      writer.u64(KzField.f15, buffer.address);
      writer.u32(KzField.f16, dst.length);
      final reader = await _invoke(KzOp.readAsset, writer.takeBytes());
      final written = reader.u32(KzField.f25);
      final count = written < dst.length ? written : dst.length;
      dst.setAll(0, buffer.asTypedList(count));
      return written;
    } finally {
      calloc.free(buffer);
    }
  }

  /// 取 GPU 合成清单 + 变化纹理 + 文字覆盖层。
  ///
  /// 返回 null 表示引擎不支持清单路径（旧库或非 yuris 品牌）——调用方应
  /// 永久退回 [compose]，不要每帧重试（每次重试都是一次空 RPC）。
  ///
  /// 为什么清单与文字同批返回：文字坐标只对刚投影的这一帧有效，分两次
  /// 通知会让画面与文字错开一拍（与位图路径的 runs 同批发布同理）。
  /// 按需取一张纹理的像素（零拷贝：Go 直接写进本方法分配的 C 缓冲）。
  ///
  /// 返回 null 表示该纹理还没烘焙好（下一帧重试）。
  /// 为什么单独一次 RPC：首帧需要十几张纹理（11.9MB），一次性塞进清单响应
  /// 会让跨 isolate 拷贝十几 MB 并卡住 UI 线程 —— 实测那正是"进游戏一直
  /// 黑屏"的成因之一（纹理没到、宿主逐帧跳过所有层）。
  /// [consume] 在缓冲释放前完成上传；传入的视图不得保留在回调外。
  Future<T?> withBakedTexture<T>(
    int texId,
    int needBytes,
    Future<T?> Function(KzBakedTex) consume,
  ) async {
    if (texId == 0 || needBytes <= 0) {
      return null;
    }
    final buffer = calloc<Uint8>(needBytes);
    try {
      final writer = KzWriter();
      writer.u32(KzField.f20, texId);
      writer.u64(KzField.f15, buffer.address);
      writer.u32(KzField.f16, needBytes);
      final reader = await _invoke(KzOp.bakeTexture, writer.takeBytes());
      final written = reader.u32(KzField.f25);
      if (written <= 0 || written > needBytes) {
        return null;
      }
      final w = reader.u32(KzField.f26);
      final h = reader.u32(KzField.f27);
      final rev = reader.u32(KzField.f28);
      // Go 的同步写入已完成。让解码器直接读 C 缓冲，避免先拷进 Dart 堆。
      return await consume(KzBakedTex(
        texId: texId,
        width: w,
        height: h,
        bgra: buffer.asTypedList(written),
        rev: rev,
      ));
    } finally {
      calloc.free(buffer);
    }
  }

  Future<KzFramePacket?> drawList({bool transitionPSC = false}) async {
    // Request f1 is a draw-list capability bitset. Zero/absent preserves the
    // old bitmap path for host renderers that cannot sample raw masks.
    final request = KzWriter();
    request.u32(KzField.f1, KzDrawListCapability.affineLayers |
          KzDrawListCapability.solidRects |
          KzDrawListCapability.siglusBlend |
        (transitionPSC
            ? KzDrawListCapability.transitionPsc | KzDrawListCapability.siglusMask
            : 0));
    final reader = await _invoke(KzOp.drawList, request.takeBytes());
    final list = parseDrawList(reader);
    if (list == null) {
      // 引擎完全不支持清单（旧库/非 yuris）：永久关闭这条路径。
      _drawListSupported = false;
      return null;
    }
    if (!list.usable) {
      // 有清单但本帧内容表达不了（MID 掩码等）：本帧退回位图，但不关闭
      // 能力——下一帧可能就能用清单渲染了。
      return KzFramePacket(list: list);
    }
    final baked = parseBakedTextures(reader, 136);
    // 文字与清单同批：runs 属于刚投影的这一帧，调用方据此设置本帧文字层。
    _lastRunsFromDrawList = _parseTextRuns(reader);
    return KzFramePacket(list: list, textures: baked);
  }

  Future<List<AudioEvent>> audio() async =>
      _parseAudio(await _invoke(KzOp.audio, Uint8List(0)));

  Future<EngineText> text() async =>
      _parseText(await _invoke(KzOp.text, Uint8List(0)));

  Future<List<EngineChoice>> choices() async {
    final reader = await _invoke(KzOp.choices, Uint8List(0));
    return _parseChoices(reader);
  }

  static List<EngineChoice> _parseChoices(KzReader reader) {
    final out = <EngineChoice>[];
    reader.each(KzField.f33, (sub) {
      out.add((
        name: sub.str(KzField.f20),
        value: sub.i32(KzField.f34),
        disabled: sub.boolean(KzField.choiceDisabled),
      ));
    });
    return out;
  }

  /// Parser entry points exposed for wire-shape tests (no isolate needed).
  static List<AudioEvent> parseAudioEvents(KzReader reader) =>
      _parseAudio(reader);
  static List<EngineChoice> parseChoices(KzReader reader) =>
      _parseChoices(reader);
  static TextRunSnapshot parseTextRuns(KzReader reader) =>
      _parseTextRuns(reader);
  static EnginePlaybackMovie parsePlaybackMovie(KzReader reader) =>
      _parsePlaybackMovie(reader);

  Future<EngineState> state() async =>
      _parseState(await _invoke(KzOp.state, Uint8List(0)));

  EngineFrameSnapshot _parseFrameSnapshot(KzReader reader) {
    EnginePlaybackMovie? movie;
    reader.each(KzField.playbackMovie, (item) {
      movie = _parsePlaybackMovie(item);
    });
    final surfaces = <EnginePlaybackMovie>[];
    reader.each(KzField.playbackSurfaceMovies, (item) {
      surfaces.add(_parsePlaybackMovie(item));
    });
    return (
      step: _stepOf(reader),
      text: _parseText(reader),
      state: _parseState(reader),
      audio: _parseAudio(reader),
      runs: _parseTextRuns(reader),
      movie: movie,
      surfaceMovies: reader.has(KzField.playbackSurfaceMovies) ? surfaces : null,
    );
  }

  /// Advances the raster runtime once and returns state, audio and optionally the latest
  /// pixels. A busy Flutter decoder can omit the destination and keep ticking.
  Future<RasterTickResult> runRasterFrame({
    Uint8List? pixels,
    int width = 0,
    int height = 0,
    int? textureToken,
  }) async {
    final writer = KzWriter()..boolean(KzField.f1, true);
    if (textureToken != null) writer.u64(KzField.krkrTextureToken, textureToken);
    final reader = pixels != null
        ? await _invokeWithPixels(_main, KzOp.run, pixels, width, height)
        : await _invoke(KzOp.run, writer.takeBytes());
    if (!reader.has(KzField.f17)) {
      return (snapshot: await frame(), framePending: true, bitmap: null, texture: null);
    }
    final wroteBitmap = pixels != null && reader.has(KzField.canvasWidth);
    return (
      snapshot: _parseFrameSnapshot(reader),
      framePending: !wroteBitmap && reader.boolean(KzField.f17),
      bitmap: wroteBitmap ? _parseComposeResult(reader) : null,
      texture: textureToken == null ? null : _parseKrkrTexture(reader),
    );
  }

  /// Presents the current engine snapshot without advancing the script.
  Future<KrkrTextureResult> presentKrkrTexture(int token) async {
    final writer = KzWriter()..u64(KzField.krkrTextureToken, token);
    return _parseKrkrTexture(await _invoke(KzOp.compose, writer.takeBytes()));
  }

  static KrkrTextureResult _parseKrkrTexture(KzReader reader) {
    final status = reader.u32(KzField.krkrTextureStatus);
    return (
      status: status < KrkrTextureStatus.values.length
          ? KrkrTextureStatus.values[status]
          : KrkrTextureStatus.unavailable,
      width: reader.u32(KzField.canvasWidth),
      height: reader.u32(KzField.canvasHeight),
    );
  }

  // 一次 RPC 取齐 step/text/state/audio：走点击路径的 _sync 原先要 4~6 次 isolate 往返，
  // 每次都排在同一把引擎锁后面，这是"点击后文字上屏慢"的直接来源。
  // 兼容：旧库不认识 op 37 会回 StatusBadRequest，捕获一次即置 _frameSupported=false，
  // 之后直接走旧三连 RPC（与改动前的行为逐字等价，代价只是首帧多一次失败往返）。
  // 坑：回退分支拿不到 step（Text/State/Audio 都不返回它），填 cont；
  // 调用方必须用自己那次 advance/pointer/run 的返回值，不要用这里的 step。
  Future<EngineFrameSnapshot> frame() async {
    if (_frameSupported) {
      try {
        final reader = await _invoke(KzOp.frame, Uint8List(0));
        return _parseFrameSnapshot(reader);
      } on KzEngineException catch (error) {
        if (error.status != KzStatus.badRequest) {
          rethrow;
        }
        _frameSupported = false;
      }
    }
    // 旧三连 RPC 只给状态，不带这一帧的文字排版（f104 只出现在 OpFrame/OpCompose 里）：
    // 文字改由合成回包提供，这里给空列表。
    return (
      step: EngineStep.cont,
      text: _parseText(await _invoke(KzOp.text, Uint8List(0))),
      state: _parseState(await _invoke(KzOp.state, Uint8List(0))),
      audio: _parseAudio(await _invoke(KzOp.audio, Uint8List(0))),
      runs: const <TextRun>[],
      movie: null,
      surfaceMovies: null,
    );
  }

  Future<List<TextEntry>> textList() async {
    final reader = await _invoke(KzOp.textList, Uint8List(0));
    final out = <TextEntry>[];
    reader.each(KzField.f39, (sub) {
      out.add((
        id: sub.str(KzField.f19),
        text: sub.str(KzField.f40),
        file: sub.str(KzField.f41),
      ));
    });
    return out;
  }

  Future<String> lastError() async {
    final reader = await _invoke(KzOp.lastError, Uint8List(0));
    return reader.str(KzField.f42);
  }

  Future<List<BrandInfo>> brands() async {
    final reader = await _invoke(KzOp.brands, Uint8List(0));
    final out = <BrandInfo>[];
    reader.each(KzField.f18, (sub) {
      out.add((id: sub.str(KzField.f19), name: sub.str(KzField.f20)));
    });
    return out;
  }

  Future<DetectResult> detect(String dir) async {
    final writer = KzWriter();
    writer.str(KzField.f1, dir);
    final reader = await _invoke(KzOp.detect, writer.takeBytes());
    return (
      brandId: reader.str(KzField.f19),
      brandName: reader.str(KzField.f20),
    );
  }

  Future<List<ScanEntry>> scan(String root) async {
    final writer = KzWriter();
    writer.str(KzField.f1, root);
    final reader = await _invoke(KzOp.scan, writer.takeBytes());
    final out = <ScanEntry>[];
    reader.each(KzField.f71, (sub) {
      out.add((
        brandId: sub.str(KzField.f19),
        brandName: sub.str(KzField.f20),
        name: sub.str(KzField.f72),
        directory: sub.str(KzField.f73),
        dataDirectory: sub.str(KzField.f74),
        coverPath: sub.str(KzField.f75),
        extraDirs: sub.strList(KzField.f76),
        scriptPath: sub.str(KzField.f77),
        hasScript: sub.boolean(KzField.f78),
      ));
    });
    return out;
  }

  Future<bool> submitName(String value) async {
    final writer = KzWriter();
    writer.str(KzField.f1, value);
    final reader = await _invoke(KzOp.submitName, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  /// 读取引擎自绘输入框的完整快照（Op 43）。
  ///
  /// 引擎在 StepAwaitName 时已经知道输入框的标题、提示、已有文本、字符上限和
  /// 按钮矩形。宿主只用这份快照驱动 IME 覆盖层：把 edit 预填进去、按 maxLength
  /// 限制输入，并把按钮矩形交给指针命中。没有这个调用时，Dart 只能从扁平 State
  /// 字段重建输入框，预填值会丢失。
  Future<EnginePromptDialog> promptDialog() async {
    final reader = await _invoke(KzOp.promptDialog, Uint8List(0));
    final buttons = <EnginePromptButton>[];
    reader.each(KzField.promptButtons, (button) {
      buttons.add((
        id: button.str(KzField.promptButtonId),
        label: button.str(KzField.promptButtonLabel),
        code: button.u32(KzField.f3),
        x: button.i32(KzField.f13),
        y: button.i32(KzField.f14),
        width: button.i32(KzField.promptButtonWidth),
        height: button.i32(KzField.promptButtonHeight),
      ));
    });
    return (
      active: reader.boolean(KzField.f1),
      serial: reader.u32(KzField.f3),
      yesNo: reader.boolean(KzField.f2),
      title: reader.str(KzField.promptTitle),
      prompt: reader.str(KzField.promptMessage),
      edit: reader.str(KzField.promptEdit),
      maxLength: reader.u32(KzField.promptMaxLength),
      defaultButton: reader.u32(KzField.promptDefaultButton),
      buttons: buttons,
    );
  }

  Future<bool> setPromptText(String value) async {
    final writer = KzWriter();
    writer.str(KzField.f1, value);
    final reader = await _invoke(KzOp.promptText, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<bool> submitPromptButton(int serial, int code) async {
    final writer = KzWriter();
    writer.u32(KzField.f3, serial);
    writer.u32(KzField.f11, code);
    final reader = await _invoke(KzOp.promptButton, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<bool> submitYesNo(bool yes) async {
    final writer = KzWriter();
    writer.boolean(KzField.f2, yes);
    final reader = await _invoke(KzOp.submitYesNo, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<bool> audioDone({
    required String file,
    required bool voice,
    required int channel,
    int serial = 0,
  }) async {
    final writer = KzWriter();
    writer.str(KzField.f1, file);
    writer.boolean(KzField.f2, voice);
    writer.u32(KzField.f3, channel);
    if (serial != 0) {
      writer.u32(KzField.audioSerial, serial);
    }
    final reader = await _invoke(KzOp.audioDone, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<List<MapButton>> mapButtons() async {
    final reader = await _invoke(KzOp.mapButtons, Uint8List(0));
    final out = <MapButton>[];
    reader.each(KzField.f51, (sub) {
      out.add((
        index: sub.u32(KzField.f11),
        image: sub.str(KzField.f1),
        x: sub.i32(KzField.f13),
        y: sub.i32(KzField.f14),
        width: sub.u32(KzField.f2),
        height: sub.u32(KzField.f3),
        value: sub.i32(KzField.f34),
        label: sub.str(KzField.f20),
      ));
    });
    return out;
  }

  Future<MapMask> mapMask() async {
    final reader = await _invoke(KzOp.mapMask, Uint8List(0));
    return (
      has: reader.boolean(KzField.f1),
      width: reader.u32(KzField.f2),
      height: reader.u32(KzField.f3),
    );
  }

  Future<List<SelectItem>> selectItems() async {
    final reader = await _invoke(KzOp.selectItems, Uint8List(0));
    final out = <SelectItem>[];
    reader.each(KzField.f52, (sub) {
      out.add((
        index: sub.u32(KzField.f11),
        text: sub.str(KzField.f31),
        frame: sub.str(KzField.f1),
        x: sub.i32(KzField.f13),
        y: sub.i32(KzField.f14),
        width: sub.u32(KzField.f2),
        height: sub.u32(KzField.f3),
        textX: sub.i32(KzField.f15),
        textY: sub.i32(KzField.f16),
        alignment: sub.u32(KzField.f83),
        defaultColor: sub.u32(KzField.f84),
        selectColor: sub.u32(KzField.f85),
        disabled: sub.boolean(KzField.choiceDisabled),
      ));
    });
    return out;
  }

  Future<EngineFrame> selectFrame(String frame) async {
    final writer = KzWriter();
    writer.str(KzField.f1, frame);
    final reader = await _invoke(KzOp.selectFrame, writer.takeBytes());
    return (
      width: reader.u32(KzField.f2),
      height: reader.u32(KzField.f3),
      pixels: reader.raw(KzField.f5),
    );
  }

  Future<EngineFrame> composeImages(List<String> names) async {
    final writer = KzWriter();
    writer.strList(KzField.f53, names);
    final reader = await _invoke(KzOp.composeImages, writer.takeBytes());
    return (
      width: reader.u32(KzField.f2),
      height: reader.u32(KzField.f3),
      pixels: reader.raw(KzField.f5),
    );
  }

  Future<bool> setPreview({
    required int width,
    required int height,
    required Uint8List pixels,
  }) async {
    final writer = KzWriter();
    writer.u32(KzField.f2, width);
    writer.u32(KzField.f3, height);
    writer.raw(KzField.f5, pixels);
    final reader = await _invoke(KzOp.setPreview, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<SlotPreview> slotPreview(int slot) async {
    final writer = KzWriter();
    writer.u32(KzField.f11, slot);
    final reader = await _invoke(KzOp.slotPreview, writer.takeBytes());
    return (
      savedAt: reader.str(KzField.f24),
      summary: reader.str(KzField.f63),
      speaker: reader.str(KzField.f30),
      text: reader.str(KzField.f31),
      width: reader.u32(KzField.f2),
      height: reader.u32(KzField.f3),
      pixels: reader.raw(KzField.f5),
    );
  }

  Future<List<CgGroup>> cgCatalog() async {
    final reader = await _invoke(KzOp.cgCatalog, Uint8List(0));
    final out = <CgGroup>[];
    reader.each(KzField.f86, (group) {
      final variants = <CgVariant>[];
      group.each(KzField.f54, (variant) {
        variants.add((
          images: variant.strList(KzField.f56),
          // 旧库不返回 f87 时 reader 给默认 false；为了不让旧库下鉴赏全灰，
          // 这里把"字段缺失"当成已解锁（见 KzReader.boolean 的默认值语义）。
          unlocked: variant.boolean(KzField.f87, fallback: true),
        ));
      });
      out.add((name: group.str(KzField.f20), variants: variants));
    });
    return out;
  }

  /// 取主界面菜单项；空列表表示引擎当前不在主界面。
  Future<List<TitleMenuItem>> titleMenu() async {
    final reader = await _invoke(KzOp.titleMenu, Uint8List(0));
    final out = <TitleMenuItem>[];
    reader.each(KzField.f60, (item) {
      out.add((
        key: item.str(KzField.f61),
        label: item.str(KzField.f62),
        x: item.i32(KzField.f63),
        y: item.i32(KzField.f64),
        width: item.u32(KzField.f65),
        height: item.u32(KzField.f66),
        enabled: item.boolean(KzField.f67),
      ));
    });
    return out;
  }

  /// 回传主界面点击；key 来自 [TitleMenuItem.key]。
  Future<EngineStep> selectTitleItem(String key) async {
    final writer = KzWriter();
    writer.str(KzField.f61, key);
    return _stepOf(await _invoke(KzOp.titleSelect, writer.takeBytes()));
  }

  /// 取当前待播影片；path 为空表示没有影片。
  Future<MovieRequest> movie() async {
    final reader = await _invoke(KzOp.movie, Uint8List(0));
    // f117 是影片音轨增益；旧库不返回时按 1.0（满音量）处理，与原引擎初值一致。
    final gain = reader.has(KzField.movieAudioGain)
        ? reader.f64(KzField.movieAudioGain)
        : 1.0;
    return (
      path: reader.str(KzField.f68),
      serial: reader.u32(KzField.f69),
      audioGain: gain,
    );
  }

  static EnginePlaybackMovie _parsePlaybackMovie(KzReader item) => (
        path: item.str(KzField.f68),
        serial: item.u32(KzField.f69),
        startMs: item.u32(KzField.audioStartMs),
        gain: item.f64(KzField.movieAudioGain),
        paused: item.boolean(KzField.f1),
        loop: item.boolean(KzField.f2),
        x: item.i32(KzField.movieX),
        y: item.i32(KzField.movieY),
        w: item.i32(KzField.movieW),
        h: item.i32(KzField.movieH),
        // Only written when true; absent reads false (see MovieLayer for the
        // legacy-movie fallback that keeps the old skip button).
        keySkip: item.boolean(KzField.movieKeySkip),
        picH: item.i32(KzField.moviePicH),
        codedH: item.i32(KzField.movieCodedH),
      );

  Future<bool> submitMoviePixels({
    required int serial,
    required int positionMs,
    required int loops,
    required int width,
    required int height,
    required Uint8List rgba,
  }) async {
    final pixels = malloc<Uint8>(rgba.length);
    try {
      pixels.asTypedList(rgba.length).setAll(0, rgba);
      final writer = KzWriter();
      writer.u32(KzField.f69, serial);
      writer.u32(KzField.audioStartMs, positionMs);
      writer.u32(KzField.f11, loops);
      writer.u32(KzField.f2, width);
      writer.u32(KzField.f3, height);
      writer.u64(KzField.f15, pixels.address);
      writer.u32(KzField.f16, rgba.length);
      final result = await _invoke(KzOp.moviePixels, writer.takeBytes());
      return result.boolean(KzField.f1);
    } finally {
      malloc.free(pixels);
    }
  }

  /// 影片播完（或被跳过）后通知引擎继续脚本。
  Future<EngineStep> movieDone({int serial = 0}) async {
    final writer = KzWriter();
    if (serial != 0) {
      writer.u32(KzField.f69, serial);
    }
    return _stepOf(await _invoke(KzOp.movieDone, writer.takeBytes()));
  }

  Future<void> checkpoint() async {
    await _invoke(KzOp.checkpoint, Uint8List(0));
  }

  Future<bool> setOption(int key, bool value) async {
    final writer = KzWriter();
    writer.u32(KzField.f57, key);
    writer.boolean(KzField.f7, value);
    final reader = await _invoke(KzOp.setOption, writer.takeBytes());
    return reader.boolean(KzField.f1);
  }

  Future<EngineStep> key(int code) async {
    final writer = KzWriter();
    writer.u32(KzField.f58, code);
    return _stepOf(await _invoke(KzOp.key, writer.takeBytes()));
  }

  /// 引擎自绘面板指令（1=打开历史，2=关闭面板，3=系统返回分层导航）。
  /// 未实现该能力的引擎收到空响应：consumed 默认 true、step 默认 continue。
  Future<({bool consumed, EngineStep step})> panelCommand(int action) async {
    final writer = KzWriter();
    writer.u32(KzField.f57, action);
    final reader = await _invoke(KzOp.panelCommand, writer.takeBytes());
    return (
      consumed: reader.has(KzField.f1) ? reader.boolean(KzField.f1) : true,
      step: _stepOf(reader),
    );
  }

  Future<EngineStep> wheel(int delta) async {
    final writer = KzWriter();
    writer.i32(KzField.f59, delta);
    return _stepOf(await _invoke(KzOp.wheel, writer.takeBytes()));
  }
}
