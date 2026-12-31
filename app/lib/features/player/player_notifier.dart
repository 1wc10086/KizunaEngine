import 'dart:async';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart'
    show debugPrint, listEquals, mapEquals;
import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/bridge/engine_bridge.dart';
import '../../core/bridge/protocol_consts.dart';
import '../../core/settings/settings_models.dart';
import '../../core/settings/settings_snapshot.dart';
import '../../core/settings/yuris_launch_settings.dart';
import '../../data/repositories/player_session_repository.dart';
import '../../data/services/native_engine_service.dart';
import '../settings/viewmodel/settings_notifier.dart';
import 'draw_list_painter.dart' show KzTextureCache;
import 'frame_channel.dart';
import 'frame_painter.dart' show clearTextLayoutCache, decodeFlutterImage;
import 'playback_schedule.dart';
import 'player_presentation.dart';
import 'model/player_state.dart';

// Preserve existing imports of the pure scheduling types from this module.
export 'playback_schedule.dart';
export 'model/player_state.dart';

abstract class GameAudio {
  Future<void> dispatchEvent(AudioEvent event, {bool explicitStart = false});
  Future<void> dispose();
}

abstract interface class PlatformFileAudio {
  set preferPlatformFiles(bool value);
}

abstract interface class SaveAudioPositions {
  List<EngineAudioPosition> snapshotPositions();
}

class StubGameAudio implements GameAudio {
  @override
  Future<void> dispatchEvent(AudioEvent event, {bool explicitStart = false}) async {}

  @override
  Future<void> dispose() async {}
}

class PlayerSessionNotifier extends Notifier<EngineBridge?> {
  @override
  EngineBridge? build() => null;

  void set(EngineBridge? bridge) {
    state = bridge;
  }
}

final playerSessionProvider =
    NotifierProvider<PlayerSessionNotifier, EngineBridge?>(
        PlayerSessionNotifier.new);

class PlayerNotifier extends Notifier<PlayerState> {
  // 用户点击/按键路径不自旋：Go 侧的 advanceTap/runClick 已经在一次调用里跨过 story
  // 任务的 WAIT 链，剩下的 cont 链由 16ms tick 的 _pump 接续（_lastStep==cont 就是它的
  // 触发条件）。原先每次 press/release 各自旋最多 64 次 run（约 120ms 墙钟），一次点击
  // 两轮，连点时前一轮的自旋把后一轮点击挡在队列里，累积成 1–2 秒延迟。
  static const int _inputSpins = 0;
  // 自动 pump / 文本等待链仍按原预算跑完 cont，保持脚本自身 WAIT 节奏不变。
  static const int _pumpSpins = 64;
  // YU-RIS 的 Run 是一个逻辑帧，不是命令预算。连跑会快进或抢占输入。
  PlayerSessionRepository? _sessionRepository;
  EngineBridge? get _bridge => _sessionRepository?.bridge;
  bool _pumpOncePerTick = false;
  bool _siglus = false;
  bool _fvp = false;
  bool _realLive = false;
  bool _softpal = false;
  // xsystem35 是阻塞式 VM：计时等待（消息逐字、动画、选择轮询）必须以
  // Run 唤醒，不能用 Advance 合成一次点击。
  bool _xsystem35 = false;
  bool _commandAudio = false;
  bool _slotMediaEnabled = false;
  EngineMovieProgress? _movieProgress;
  /// 当前会话是否由引擎自绘全部界面（dxlib 的 DxLib/Lune 引擎）。
  /// 这类品牌的消息框、工具条、菜单、存读档、回想、设置与鉴赏都画进帧，
  /// 宿主不能叠 Flutter 的覆盖层，也不能在引擎画面上开手势热区。
  bool _avg32 = false;
  bool _kaguya = false;
  bool get isKaguya => _kaguya;
  bool _isKaguyaClassic = false;
  bool get isKaguyaClassic => _isKaguyaClassic;
  bool _engineDrawnUi = false;
  bool get engineDrawnUi => _engineDrawnUi;

  /// 当前品牌是 YU-RIS（Go 侧"真鼠标按住"语义 + 空闲仍需 Run 推进）。
  ///
  /// 其它品牌的按下/抬起可能各算一次点击，不能使用 YU-RIS 的补发语义。
  bool get _yuris => _pumpOncePerTick && !_fvp;
  GameAudio _audio = StubGameAudio();
  bool _dead = false;
  bool _pumping = false;
  bool _resolving = false;
  bool _busy = false;
  // 用户输入路径（_action→tap/press/release→_resolve）里 _pumping 恒为 false，
  // 旧自旋守卫靠 _pumping && _busy 判断"用户是否在排队"永远不成立；
  // 这里显式计数排队中的用户 action，供 _resolve 自旋让出。计数由 _finishInput 在
  // action 结束时归还，所以正在跑的那次也能看到排在它后面的点击。
  int _pendingInput = 0;
  // A queued user action invalidates both the due timer and the state result
  // of any older YU-RIS tick that is still crossing the native bridge.
  int _inputGeneration = 0;
  bool _pressSent = false;
  // YU-RIS 专用：引擎侧是否真的处于"鼠标按住"（op=1 已发、op=2 还没发）。
  // 与 _pressSent 的区别：_pressSent 是宿主侧"这次点击还没收尾"的门（会随时间
  // 超时清掉）；_pressHeld 只在真的发过按下的品牌上置位，用于超时后补发抬起。
  bool _pressHeld = false;
  // press 发出的时刻：release 事件可能被系统吞掉（窗口失焦、触摸被系统手势抢走），
  // _pressSent 残留为真会让 _onTick 的 due 永久为 false（定时推进停摆），用它做 800ms 兜底。
  int _pressAt = 0;
  bool _needsCompose = true;
  bool _waitPending = false;
  bool _frameWanted = false;
  bool _hoverQueued = false;
  bool _dragQueued = false;
  // 回想界面由宿主打开（引擎只发 hostRequest），这个标记要和引擎
  // State.backlogActive 取并集，否则下一次 _sync 会把它覆盖掉。
  bool _localBacklog = false;
  int _waitMs = 0;
  int _waitDueMs = 0;
  EngineStep _lastStep = EngineStep.wait;
  int _hoverX = -1;
  int _hoverY = -1;
  int _pointerX = -1;
  int _pointerY = -1;
  int _pendingHoverX = -1;
  int _pendingHoverY = -1;
  int _pendingDragX = -1;
  int _pendingDragY = -1;
  Timer? _ticker;
  // 新原生 YU-RIS（OpPlaybackFrame=47）的显示节拍：Ticker 跟随 vsync，
  // 相位累积到设置的间隔才发一次请求（默认 60Hz）。与旧 16ms Timer 互斥：
  // 只有引擎在 OpOpen 里声明支持 playbackFrames 时才启用。
  Ticker? _presentTicker;
  PlaybackCadence? _cadence;
  // 模态/影片等"等待宿主或外部"的 step，在没有排队工作、没有未发布画面、
  // 没有动画时降到约 15Hz（默认 60Hz 的四倍周期）：仍然能发现晚到的音频
  // 事件、影片结束和 shader 就绪，但不必每秒发 60 次空请求。
  PlaybackCadence? _idleCadence;
  final PlaybackInputQueue _playbackInputs = PlaybackInputQueue();
  bool _playbackInFlight = false;
  Future<void>? _playbackFuture;
  // 屏障看门狗：一次"会推进脚本"的输入被接受后，如果连续这么多拍都没有
  // 画面定论（complete 一直为假），就强制解除屏障。典型场景是回退合成
  // 种子重试耗尽或纹理长时间未齐：此时永不放行会让**所有**后续点击被队列
  // 吞掉（玩家看到的就是"点哪里都没反应"），比放过一次点击更糟。
  bool _engineMenuOwnsPointer = false;
  static const int _barrierWatchdogTicks = 24;
  int _barrierIncompleteTicks = 0;
  // 单飞请求耗时观测：bridge 在 isolate 退出/关闭时会把在飞调用 reject，
  // 因此这里只记录一次"响应偏慢"日志，绝不因为超时就把 RPC 解锁放新请求
  // （那会让旧回包的帧乱序、已发出的输入被重放）。
  final Stopwatch _playbackFlightWatch = Stopwatch();
  static const int _playbackSlowMs = 8000;
  bool _playbackSlowLogged = false;
  EngineStep _playbackStep = EngineStep.wait;
  // 快照节流用单调 Stopwatch（不是墙钟）：系统改时间/休眠不能让状态轮询
  // 忽快忽慢或永远不到期。
  final Stopwatch _playbackSinceSnapshot = Stopwatch();
  bool _playbackNeedSnapshot = true;
  // 前台之外暂停节拍：后台不解码、不推进脚本。回到前台补一次输入清理。
  AppLifecycleListener? _playbackLifecycle;
  // 前台的单调暂停计时：onHide/onPause 起表，onResume 把时长经 releaseAll
  // 的 pauseMs 交给 Go，让引擎时钟跳过这一段（避免回到前台后补播一长段）。
  final Stopwatch _playbackPauseWatch = Stopwatch();
  int _playbackPauseMs = 0;
  // 输入可见性屏障：离散推进输入被 Go 接受后，必须等 f143 清零且**对应代次
  // 真的画上屏**才允下一条推进输入。这是"已接受但画面未落地"的唯一判据，
  // 比旧 `_playbackUnpublished`（发布即放行）更严格，连点不会抢在上一句之前。
  final PlaybackPaintBarrier _paintBarrier = PlaybackPaintBarrier();
  // 应用/焦点丢失时把引擎侧可能残留的按住清掉：这是 releaseAll 唯一用途。
  bool _playbackReleasePending = false;
  // 新通道里 host 侧是否还有"按下已排队、还没被原子 tap 覆盖"的按住。
  bool _playbackPressHeld = false;
  // 有离散输入/模态变化时让下一个显示回调越过相位闸门（仍是一次真实回调，
  // 不合成 tick，也不重置相位）。
  bool _playbackKick = false;
  // 串行闸门：模态/存档等宿主动作执行期间不允许新的播放 tick 插队。
  int _playbackHold = 0;
  int _playbackTicks = 0;
  final _presentation = PlayerPresentation();
  // 呈现任务与 RPC 解耦：回包一到就把"准备纹理/发布画面"作为独立 future 启动，
  // 逻辑 tick 只负责同步/音频；呈现完成后再回填尺寸与屏障结果。单槽 + 运行
  // 标记保证同一时刻最多一个呈现任务，不会无限堆积。
  Future<void>? _presentationTask;
  bool _presentationRunning = false;
  FrameBus get frameBus => _presentation.frames;
  KzTextureCache get drawListTextures => _presentation.textures;

  Future<void> _tail = Future<void>.value();
  // 音频与引擎逻辑队列分开：voice 走 SoLoud.loadFile 可能耗时数秒甚至失败，
  // 和 _tail 共用会让点击后的文本/状态更新排在音频加载后面。
  Future<void> _audioTail = Future<void>.value();
  int _lastComposeAt = 0;
  // Software fallback samples idle dialogue at 30 Hz. A retained draw list
  // follows the display setting so animations can update while text waits.
  int _lastIdleComposeAt = 0;
  // 语音/BGM 物化已挪到 Go 后台，播放事件会晚于触发出现；引擎停在 awaitInput 空闲时
  // 不走 _sync（没有 run/pointer），晚到的事件就得等下次点击才播。
  // 故由 ticker 周期兜底轮询（约 8 次/秒的空 RPC，开销可忽略），_audioDraining 防重入。
  int _audioPollAt = 0;
  bool _audioDraining = false;
  // 最近一次 _sync 的时刻：_sync 已经 drain 过 audio，_drainAudio 的周期轮询要避开这个窗口，
  // 否则点击瞬间会往引擎队列里多塞一个空 RPC，排在真正的点击请求前面。
  int _syncAt = 0;
  // faulted/finished 已经拉过 lastError 的时刻：拉取本身是一次 RPC，终端 step 之后
  // 按钮/点击仍会调 _resolve→_sync，不加节流每次点击都会多打一次 lastError。
  int _faultFetchAt = 0;

  /// 设置里的帧率上限（合成间隔毫秒）。
  ///
  /// 语义（与「帧率设置」页面一致）：
  ///  - `auto` = **0**：不设上限，每个逻辑 tick（16ms）都合成。合成的真实
  ///    节拍由 [_onTick] 的唤醒频率与解码背压决定，正常情况下就是 60fps。
  ///  - 30/60/90/120 = 硬性上限（如 60 → 16ms，30 → 33ms）。
  ///
  /// 历史教训：旧实现把 `auto` 硬编码成 33ms，等于**永远锁 30fps**，玩家把
  /// 设置调到 60/120 也毫无效果（只在数字上变小）。Go 侧合成已经做了
  /// 跨帧表面复用（`screenScratch`/`groupScratch`）与整行快路径，单帧成本
  /// 从 ~70ms 降到 ~20ms，没有理由再对帧率设死上限。
  int _composeIntervalMs() {
    final rate = ref.read(appSettingsProvider).valueOrDefault.frameRate;
    return rate.intervalMs; // auto → 0（不限）
  }

  @override
  PlayerState build() {
    final repository = PlayerSessionRepository(ref.read(nativeEngineServiceProvider));
    _sessionRepository = repository;
    ref.onDispose(() {
      _dead = true;
      _ticker?.cancel();
      _ticker = null;
      // Release the frame callback before disposing its presentation resources.
      _presentTicker?.dispose();
      _presentTicker = null;
      _cadence = null;
      _idleCadence = null;
      _playbackLifecycle?.dispose();
      _playbackLifecycle = null;
      _playbackInputs.dropDiscrete();
      _engineMenuOwnsPointer = false;
      _paintBarrier.clear();
      _presentation.dispose();
      // 排版缓存持有 TextPainter（原生段落对象）：播放页退出时一并释放，
      // 避免每进出一部作品都多留一份已排版的日文段落。
      clearTextLayoutCache();
      final bridge = repository.bridge;
      _sessionRepository = null;
      if (ref.read(playerSessionProvider) == bridge) {
        ref.read(playerSessionProvider.notifier).set(null);
      }
      unawaited(_audio.dispose());
      unawaited(repository.close());
    });
    return const PlayerState();
  }

  void attachAudio(GameAudio audio) {
    _audio = audio;
  }

  /// 退出播放页时立刻截断音频：先置静音标记，再让全局音频停掉所有声音。
  ///
  /// 只靠 notifier 销毁时的 stopAll 不够：页面 pop 动画期间 ticker 还在跑
  /// （约 300ms），_sync/_drainAudio 可能在这段时间里把刚取到的 BGM 事件
  /// 派发出去，stopAll 若先执行、事件随后到达，音乐就会在游戏库里响起来。
  /// [_audioMuted] 让 _queueAudio 直接丢弃此后的事件，与销毁顺序无关。
  /// 新开一局是新的 notifier 实例，标记天然复位，不影响下一局。
  bool _audioMuted = false;

  void muteAudio() {
    if (_audioMuted) {
      return;
    }
    _audioMuted = true;
    unawaited(_audio.dispose());
  }

  Future<void> _enqueue(Future<void> Function() job) {
    final next = _tail.then((_) async {
      if (_dead) {
        return;
      }
      // 新播放通道：先等在飞的 OpPlaybackFrame 回来，再执行宿主动作
      // （模态提交/存档/读档/影片完成），并在这期间禁止新 tick 插队。
      // 否则模态动作的 RPC 会和一拍画面请求交错，顺序不确定。
      final flight = _playbackFuture;
      if (flight != null) {
        await flight;
      }
      if (_dead) {
        return;
      }
      // 呈现任务可能还在准备纹理/发布画面：需要改会话状态的宿主动作
      // （模态提交/存档/读档/影片完成）必须排在它之后，避免两路同时写
      // 引擎状态或抢同一批纹理。
      final presentation = _presentationTask;
      if (presentation != null) {
        await presentation.catchError((_) {});
      }
      if (_dead) {
        return;
      }
      _playbackHold++;
      try {
        await job();
      } finally {
        _playbackHold--;
      }
    });
    _tail = next.catchError((_) {});
    return next;
  }

  // 音频事件（尤其 voice 的 SoLoud.loadFile）可能耗时数秒；放在后台串行队列，
  // 文本/状态先更新，避免点击被音频加载拖住；串行保证 stop/play 顺序。
  void _queueAudio(List<AudioEvent> events) {
    if (events.isEmpty || _dead || _audioMuted) {
      return;
    }
    _audioTail = _audioTail.then((_) async {
      if (_dead || _audioMuted) {
        return;
      }
      for (final event in events) {
        if (_dead || _audioMuted) {
          return;
        }
        try {
          // Siglus sends one start command per cue like YU-RIS/dxlib: the
          // same file must restart, so it joins the explicit-start brands.
          await _audio.dispatchEvent(event,
              explicitStart: _yuris || _commandAudio || _siglus || _softpal);
        } catch (_) {}
      }
    });
  }

  Future<void> _action(Future<void> Function(EngineBridge bridge) job) {
    _inputGeneration++;
    _waitPending = false;
    _waitDueMs = 0;
    // 已有 action 在执行，说明本次要排队：记一笔，让正在自旋的 _resolve 立刻让出，
    // 否则排队中的点击要等前一次自旋跑完才被处理。
    final queued = _busy;
    if (queued) {
      _pendingInput++;
    }
    _busy = true;
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        _finishInput(queued);
        return;
      }
      try {
        await job(bridge);
      } catch (error) {
        // 用户退出播放页时，在飞的 RPC 会被 bridge 在 dispose 里 reject（不再永久挂住），
        // 这时 notifier 已经销毁，写 state 会抛"已销毁"的 StateError：判 _dead 跳过。
        if (!_dead) {
          state = state.copyWith(error: '$error');
        }
      } finally {
        _finishInput(queued);
      }
    });
  }

  // 计数在本次 action 结束时才归还：原实现在 action *开始* 时递减，减掉的是排在它
  // 后面的那次点击，于是 press 自旋看到的 _pendingInput 恒为 0、一路跑满 64 次 run，
  // 真正排队的 release 反而没有让出。_busy 也要保持到队列清空，否则 press 跑完、
  // release 还没开始时 _onTick 会插进一次自动 pump 的 advance 抢走这次点击。
  void _finishInput(bool queued) {
    if (queued && _pendingInput > 0) {
      _pendingInput--;
    }
    _busy = _pendingInput > 0;
  }

  /// [cacheDir] 传的是 Future：缓存目录准备（平台 channel 查询 + mkdir）与引擎 isolate 启动
  /// 互不依赖，调用方先发起、这里在 open 之前才收口，两边重叠执行；空值表示不用缓存目录。
  ///
  /// [yurisLaunch] 是 YU-RIS 单游戏启动配置。只有宿主已知道这次启动是
  /// YU-RIS 时才会写进 wire；其它品牌（含品牌未知的深链接启动）完全不带
  /// 这三个字段，UI 与协议侧都没有变化。null/默认值 = 自动/默认。
  Future<void> start(
    String dir, {
    String brandId = '',
    List<String> extraDirs = const <String>[],
    Future<String>? cacheDir,
    YurisLaunchConfig? yurisLaunch,
  }) {
    return _enqueue(() async {
      state = state.copyWith(clearError: true);
      try {
        // YU-RIS 与 Siglus 都是「宿主每帧推一次、VM 自己决定跑多久」的泵模型；
        // 其它品牌按"输入驱动"跑（每次点击推进后跑满预算）。
        _fvp = brandId == 'fvp';
        _pumpOncePerTick = brandId == 'yuris' ||
            brandId == 'siglus' ||
            brandId == 'reallive' ||
            brandId == 'fvp' ||
            brandId == 'cmvs' ||
            brandId == 'cvns';
        _presentation.begin(measure: _yuris, measureRaster: brandId.startsWith('krkr'));
        // 已知品牌不是 yuris 时直接丢弃配置：非 YU-RIS 的启动报文保持原样。
        final YurisLaunchConfig? launch =
            brandId == 'yuris' ? yurisLaunch : null;
        // isolate 启动（加载 native 库 + 建引擎实例，几十 ms）与缓存目录准备并行：
        // 两个 Future 都先发出去再分别 await，open 需要 cacheDir，所以它最后收口。
        final bridgeFuture = _sessionRepository!.open(brandId);
        final cacheDirFuture = cacheDir ?? Future<String>.value('');
        // 顺带挂一个空的错误处理：spawn 先失败时不会再 await 它，
        // 免得那个未来没被 await 的异常冒到 zone 里（真正 await 时照样能拿到同一个错误）。
        unawaited(cacheDirFuture.then<void>((_) {}, onError: (Object error) {}));
        final bridge = await bridgeFuture;
        if (bridge == null || _dead) {
          return;
        }
        ref.read(playerSessionProvider.notifier).set(bridge);
        final cache = await cacheDirFuture;
        if (_dead) {
          return;
        }
        final phase = Stopwatch()..start();
        final opened = await bridge.open(
          dir: dir,
          brandId: brandId,
          extraDirs: extraDirs,
          cacheDir: cache,
          yurisPatch: launch?.encoding.patchWire ?? '',
          yurisFontFamily: launch?.fontFamily ?? '',
          yurisInitialFps: launch?.initialFps.fps ?? 0,
        );
        final openUs = phase.elapsedMicroseconds;
        if (_dead) {
          return;
        }
        if (!opened.ok) {
          throw KzEngineException(await bridge.lastError());
        }
        if (!_yuris && opened.brandId == 'yuris') {
          _pumpOncePerTick = true;
          _presentation.begin(measure: true);
        }
        // RealLive reveals text one character at a time on the engine clock,
        // so the host must tick every frame instead of only on input.
        _softpal = opened.brandId == 'softpal';
        if (_softpal) _presentation.prepareTransitions();
        _xsystem35 = opened.brandId == 'xsystem35' || brandId == 'xsystem35';
        _realLive = opened.brandId == 'reallive';
        if (_realLive) {
          _pumpOncePerTick = true;
        }
        if (_audio case final PlatformFileAudio audio) {
          audio.preferPlatformFiles = opened.brandId == 'reallive';
        }
        // 深链接/无品牌启动时自动探测到 Siglus：同样切到每帧泵模型。
        _siglus = opened.brandId == 'siglus';
        _avg32 = opened.brandId == 'avg32' || brandId == 'avg32';
        _kaguya = opened.brandId == 'kaguya';
        _isKaguyaClassic =
            _kaguya && bridge.isKaguyaClassic;
        if (_siglus) {
          _pumpOncePerTick = true;
        }
        // FVP 的 Run 是一个逻辑帧（计时器、逐字显示、motion 都在引擎时钟上走），
        // 和 Siglus/RealLive 一样必须每 tick 泵一帧，否则动画与等待会停住。
        // 文本由 Go 按原版坐标产 TextRun 并在有 run 时隐藏宿主消息框（见下方
        // engineTextRuns）；音频是逐条 syscall 命令驱动，同文件重播必须重启声道。
        _fvp = opened.brandId == 'fvp';
        if (_fvp || opened.brandId == 'cmvs' || opened.brandId == 'cvns') {
          // The engine advances scene tracks and polls input on each VM frame.
          // A burst of Run calls would advance those tracks before Flutter can present them.
          _pumpOncePerTick = true;
        }
        // DxLib and ShiinaRio emit one event per script cue. Repeated sound
        // commands restart their channel even when the same file is named.
        // These runtimes need their host media state reset when restoring a slot.
        _slotMediaEnabled = opened.brandId == 'shiinario' || _fvp || _siglus ||
            // SystemNNN 的原生存档带 BGM/语音状态，读档后要复位宿主媒体。
            opened.brandId == 'systemnnn' ||
            // System35 的 .asd 会恢复音频通道状态，读档后同样要复位。
            _xsystem35;
        _commandAudio = _kaguya || opened.brandId == 'dxlib' ||
            brandId == 'dxlib' ||
            opened.brandId == 'shiinario' ||
            opened.brandId == 'siglus' ||
            opened.brandId == 'fvp' ||
            opened.brandId == 'reallive' ||
            // SystemNNN 的 MUSIC/VOICE/SOUND 是逐条脚本命令，同文件重播
            // 也必须重启声道，与 Siglus/DxLib 同属命令驱动音频。
            opened.brandId == 'systemnnn' ||
            // System35 的 S/W/M 命令逐条驱动音频通道。
            _xsystem35 ||
            // AVG32 在每条指令处发音频事件(原版是逐通道命令),
            // 与 DxLib/Siglus 同属"命令驱动音频"。
            _avg32;
        // TMR-Hiro 的标题菜单、对话框、工具条、选项、存读档/鉴赏全部由
        // Go 引擎按原版位图坐标画进帧；宿主 TitleLayer 再叠一层热区会
        // 和引擎 pointer 抢点击，表现出来就是“刚进主界面点按钮没反应”。
        // Siglus sends choices and messages through the same bridge but
        // uses the host overlays for presentation.
        _engineDrawnUi = _softpal || opened.brandId == 'reallive' ||
            (_commandAudio && !_siglus && !_kaguya && !bridge.rasterFramesSupported) ||
            opened.brandId == 'tmrhiro' ||
            brandId == 'tmrhiro' ||
            opened.brandId == 'shiinario' ||
            // xsystem35 的消息窗与选择肢窗口都画进帧，并且自己处理点击命中。
            _xsystem35 ||
            // UK2 的窗口、菜单、消息框全部由 Go 引擎画进帧；宿主只保留
            // 指针转发，不能再叠 Flutter 的 MessageBox/选项层。
            opened.brandId == 'uk2' ||
            brandId == 'uk2';
        // The engine paints the message window from its first frame; the
        // host message layer must disappear before the first compose, not
        // one state poll later.
        state = state.copyWith(engineMessageWindow: _engineDrawnUi || bridge.frameDriven);
        if (bridge.rasterFramesSupported) {
          _presentation.begin(measure: false, measureRaster: true);
        }
        _presentation.openedIn(openUs);
        state = state.copyWith(width: opened.width, height: opened.height);
        phase.reset();
        final step = await bridge.start();
        _presentation.startedIn(phase.elapsedMicroseconds);
        if (_dead) {
          return;
        }
        if (bridge.playbackFramesSupported) {
          // The first batched reply carries state and presentation together.
          // Start already ran the initialization tick; do not query it again
          // with a separate snapshot RPC before the display loop starts.
          if (step != null) {
            _playbackStep = step;
            _lastStep = step;
          }
          // begin() 已在 open 阶段调用过（YU-RIS 会带 measure=true）；这里
          // 只预载过渡 shader，避免重复启动统计 Stopwatch。
          unawaited(_presentation.textures.transition.preload());
          _startPlaybackTicker();
        } else if ((bridge.frameDriven || bridge.rasterFramesSupported) &&
            step != null) {
          // KRKR captured its first frame during open. Publish it without
          // running a second engine iteration before the loading UI can clear.
          await _resolve(step);
        } else if (!_yuris || step == null) {
          // 非 YU-RIS 的不同内核保留原先的启动顺序。旧版 YU-RIS 的 Start 也只有成功位。
          await _compose();
          if (_dead) {
            return;
          }
          await _resolve(await bridge.run(budget: 4096));
        } else {
          await _resolve(step, maxSpins: 0);
        }
        if (_dead) {
          return;
        }
        // 先同步启动 step，再启动 ticker，避免抢跑到对白、影片或模态窗之后。
        // 新通道用 display callback 的 Ticker；旧引擎/旧库仍用 16ms Timer。
        if (!bridge.playbackFramesSupported) {
          if (opened.brandId == 'cmvs' || opened.brandId == 'cvns') {
            // System variables store game-script preferences as well as progress.
            // Android can terminate a backgrounded process without disposing the page.
            _playbackLifecycle?.dispose();
            _playbackLifecycle = AppLifecycleListener(
              onHide: () {
                unawaited(bridge.checkpoint().catchError((Object error) {
                  debugPrint('CMVS checkpoint: $error');
                }));
              },
            );
          }
          _ticker?.cancel();
          if (bridge.frameDriven || bridge.rasterFramesSupported || _kaguya) {
            _startRasterTicker(nativeRefresh: _kaguya);
          } else {
            _ticker = Timer.periodic(const Duration(milliseconds: 16), (_) => _onTick());
          }
        }
      } catch (error) {
        if (!_dead) {
          state = state.copyWith(
            error: '$error',
            nativeEngineUnavailable: error is NativeEngineLaunchException,
          );
        }
      }
    });
  }

  /// 点击主界面菜单项。
  ///
  /// 单独一条路径而不是复用 [tap]：主界面的点击语义是"选中某个菜单项"，
  /// 由引擎按 key 分派（开始剧情 / 播 OP / 交给宿主开界面），
  /// 和"点画面推进对白"完全不同，混在 pointer 里会让坐标命中逻辑两头不讨好。
  Future<void> selectTitleItem(String key) {
    if (_kaguya) {
      // A key selection is the release edge of this native menu button.
      _pressSent = false;
      _pressHeld = false;
    }
    return _action((bridge) async {
      final step = await bridge.selectTitleItem(key);
      // 读档/鉴赏/设置/退出这几项引擎会停在标题，具体界面由 TitleLayer 分派；
      // 这里只把 step 同步回来（start 会返回剧情里的新 step）。
      await _resolve(step, compose: _kaguya);
      if (_playbackFrames) {
        _invalidatePlaybackPresentation();
      }
    });
  }

  /// 影片播完后通知引擎继续脚本。
  ///
  /// 清掉 moviePath 是让覆盖层立刻消失：引擎侧要等这次调用返回才会推进，
  /// 如果等返回值再清，玩家会看到影片结束后黑着停一帧。
  ///
  /// [serial] 是 MovieLayer 播放的那一部影片的序号。给了就只在仍是当前影片时
  /// 生效：上一次影片的 dispose/迟到回调（换片、页面切换、解码线程收尾）会把
  /// 新一部影片提前判完，脚本于是跳过一整段剧情。省略时按"无条件完成当前影片"
  /// 处理，供宿主自己的跳过按钮/退出路径使用。
  void noteMovieProgress(int serial, Duration position, int loops) {
    if (_dead || serial != state.movieSerial || state.moviePath.isEmpty) {
      return;
    }
    _movieProgress = (
      serial: serial,
      positionMs: position.inMilliseconds.clamp(0, 0xFFFFFFFF).toInt(),
      loops: loops,
    );
  }

  Future<void> finishMovie({int? serial}) {
    // provider 可能已经销毁（玩家退出播放页）：此后读写 state 会抛，而
    // MovieLayer 的 dispose 仍会回调进来。
    if (_dead) {
      return Future<void>.value();
    }
    final path = state.moviePath;
    if (path.isEmpty) {
      // 没有待播影片：仍然发一次 movieDone 是危险的（会让引擎推进未等待的脚本），
      // 直接返回；MovieLayer 的幂等标记保证它不会重复调到这里。
      return Future<void>.value();
    }
    if (serial != null && serial != state.movieSerial) {
      return Future<void>.value();
    }
    _movieProgress = null;
    state = state.copyWith(
      moviePath: '',
      movieSerial: 0,
      movieAudioGain: 1.0,
      movieStartMs: 0,
      moviePaused: false,
      movieLoop: false,
      movieX: 0,
      movieY: 0,
      movieW: 0,
      movieH: 0,
      movieKeySkip: true,
      moviePicH: 0,
      movieCodedH: 0,
    );
    return _action((bridge) async {
      final step = await bridge.movieDone(serial: serial ?? 0);
      await _resolve(step, compose: false);
      if (_playbackFrames) {
        // 影片结束后引擎恢复推进/画面：让新通道下一拍立即取样。
        _invalidatePlaybackPresentation();
      }
    });
  }

  Future<void> tap() {
    // 手册：AUTO 中点击画面即停止自动播放。只有用户真实点击走这里；
    // ticker 的自动推进走 _pump，不会误关。
    if (state.auto && !_siglus && !_kaguya) {
      setAuto(false);
    }
    final x = _pointerX >= 0 ? _pointerX : _centerX();
    final y = _pointerY >= 0 ? _pointerY : _centerY();
    _pointerX = x;
    _pointerY = y;
    if (_playbackFrames) {
      // 新通道：一次 tap 作为一个离散事件排队，由下一拍的 OpPlaybackFrame
      // 原子采样按下+抬起。坐标来自真实事件（tapAt 已写入 _pointerX/Y）。
      _pressSent = false;
      _pressHeld = false;
      _playbackPressHeld = false;
      _playbackInputs
          .enqueue(PlaybackInput.pointer(KzPointer.tap, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    // 按住标记继续用来挡 ticker 的定时 advance 与合成，只是存活期缩短为一次 RPC 的往返：
    // press 与 release 现在由引擎在一次 pointer 调用里原子完成。
    _pressSent = true;
    // tap 是原子按下+抬起：引擎侧不会残留"按住"，清掉可能从 press 路径留下的标记。
    _pressHeld = false;
    _pressAt = DateTime.now().millisecondsSinceEpoch;
    return _action((bridge) async {
      EngineStep step;
      try {
        if (_yuris || _fvp || _kaguya) {
          step = await bridge.pointer(KzPointer.tap, x, y);
        } else {
          try {
            step = await bridge.pointer(KzPointer.tap, x, y);
          } on KzEngineException {
            // Legacy engines may not implement an atomic tap. YU-RIS always
            // does, and retrying after its native call may repeat the edge.
            await bridge.pointer(KzPointer.press, x, y);
            step = await bridge.pointer(KzPointer.release, x, y);
          }
        }
      } finally {
        _pressSent = false;
      }
      await _resolve(step, compose: _kaguya, maxSpins: _inputSpins);
    });
  }

  /// 用舞台换算后的引擎坐标提交一次已识别的点击。按压反馈可以先到，
  /// 但引擎处理点击时不依赖之前收到按下事件。
  Future<void> tapAt(int x, int y) {
    _pointerX = x;
    _pointerY = y;
    return tap();
  }

  Future<void> press(int x, int y) {
    _pointerX = x;
    _pointerY = y;
    if (_playbackFrames) {
      _playbackPressHeld = true;
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.press, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    _pressSent = true;
    // 轮询鼠标状态的引擎需要收到 release，包括对话框遮挡或系统取消触摸。
    _pressHeld = _yuris || _fvp || _xsystem35 || _kaguya;
    _pressAt = DateTime.now().millisecondsSinceEpoch;
    return _action((bridge) async {
      // Kaguya draws the pressed sprite until release. Publish that frame
      // inside the input queue so a short tap can still display it.
      await _resolve(await bridge.pointer(KzPointer.press, x, y),
          compose: _kaguya, maxSpins: _inputSpins);
    });
  }

  /// Sends a tap at (x, y) for the movie skip button BEFORE movieDone, so
  /// Go records skip result 1 (its tap during waitMovie ends the movie as
  /// skipped; a plain movieDone would read as "played to the end"). Sent as
  /// one direct pointer RPC on the action queue, so the order tap ->
  /// movieDone is serial even on the playback-frame channel.
  Future<void> tapMovieSkip(int x, int y) {
    _pointerX = x;
    _pointerY = y;
    return _action((bridge) async {
      try {
        await bridge.pointer(KzPointer.tap, x, y);
      } catch (_) {
        // The tap is best-effort: finishMovie still runs after it and the
        // script proceeds either way.
      }
    });
  }

  Future<void> release({int? x, int? y}) {
    if (x != null) _pointerX = x;
    if (y != null) _pointerY = y;
    if (_playbackFrames) {
      if (!_playbackPressHeld) {
        return Future<void>.value();
      }
      _playbackPressHeld = false;
      final rx = _pointerX;
      final ry = _pointerY;
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.release, rx, ry));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    // 超时兜底可能已经清掉 _pressSent，但 YU-RIS 的引擎侧按下沿仍在：
    // 这时真正的抬起事件到达仍要发给引擎，否则鼠标会一直按着。
    if (!_pressSent && !_pressHeld) {
      return Future<void>.value();
    }
    // The stage sends taps only on a recognized tap-up. A cancellation can
    // release an actual YU-RIS hold, but must not enqueue another tap.
    if (_yuris && !_pressHeld) {
      return Future<void>.value();
    }
    _pressSent = false;
    _pressHeld = false;
    final rx = _pointerX;
    final ry = _pointerY;
    return _action((bridge) async {
      // Kaguya commits native menu buttons on release. Publish the resulting
      // screen immediately, even if the display ticker is paused or idle.
      await _resolve(await bridge.pointer(KzPointer.release, rx, ry),
          compose: _kaguya, maxSpins: _inputSpins);
    });
  }

  Future<void> cancelPointerPress() {
    if (_dead || !(_siglus || _xsystem35 || _kaguya)) {
      return Future<void>.value();
    }
    if (_playbackFrames) {
      if (_playbackPressHeld) {
        _playbackPressHeld = false;
        _playbackInputs
            .enqueue(PlaybackInput.pointer(KzPointer.cancelPress, -1, -1));
        _schedulePlaybackPoll();
      }
      return Future<void>.value();
    }
    if (!_pressSent && !_pressHeld) {
      return Future<void>.value();
    }
    _pressSent = false;
    _pressHeld = false;
    return _action((bridge) async {
      await _resolve(await bridge.pointer(KzPointer.cancelPress, -1, -1),
          compose: _kaguya, maxSpins: _inputSpins);
    });
  }

  /// 超时兜底：把 YU-RIS 引擎侧残留的"按住"抬起。
  ///
  /// 只发 pointer(release)，不走 [_resolve]（不推进脚本、不取状态）：
  /// 这是修补一个丢失的手势，不是新的一次点击。走 [_enqueue] 保证排在
  /// 那次 press 动作之后，不会与按下沿乱序。
  ///
  /// 关键：真正清 [_pressHeld] 的动作放到队列闭包**里面**，并且执行前再
  /// 查一次。玩家的真实 release 若在这之前到达，[release] 已经同步把
  /// [_pressHeld] 置 false 并自己发了抬起 —— 这里看到 false 就直接跳过，
  /// 不会补发第二次 release（YU-RIS 的 release 会推进一帧，重复抬起等于
  /// 多推进一句）。
  Future<void> _releaseExpiredHold() {
    final x = _pointerX;
    final y = _pointerY;
    return _enqueue(() async {
      if (!_pressHeld) {
        return;
      }
      _pressHeld = false;
      final bridge = _bridge;
      if (bridge == null || _dead) {
        return;
      }
      try {
        await bridge.pointer(KzPointer.release, x, y);
      } catch (_) {
        // 会话已关/在飞失败：下一次真实点击会重新建立按下沿，这里不必报错。
      }
    });
  }

  Future<void> hover(int x, int y) {
    _pointerX = x;
    _pointerY = y;
    _hoverX = x;
    _hoverY = y;
    if (_playbackFrames) {
      // 光标跟随只保留最新位置：连点期间不占队列位次，也不会把点击挤后。
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.move, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    _pendingHoverX = x;
    _pendingHoverY = y;
    // 连点期间（已排了 >=2 个点击）丢弃 hover/move：它们只是光标跟随，每个都要占一次引擎
    // 队列位次，会把真正的点击挤到后面。点击不丢，只丢这一批光标更新；
    // 位置上面已经记下，队列清空后的下一次 hover 会用最新值补上。
    if (_hoverQueued || _pendingInput >= 2) {
      return Future<void>.value();
    }
    _hoverQueued = true;
    return _enqueue(() async {
      _hoverQueued = false;
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      if (_dead) {
        return;
      }
      final px = _pendingHoverX;
      final py = _pendingHoverY;
      if (px < 0 || py < 0) {
        return;
      }
      try {
        await bridge.pointer(KzPointer.move, px, py);
        _frameWanted = true;
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  /// 触屏滚动：触屏没有滚轮，舞台层把纵向拖动转成 pointer 子协议 6。
  /// 引擎只把它当滚动/拖滚动条（当前打开的系统界面），不会推进对白。
  ///
  /// 一次拖动会连续触发几十次 update，和 hover 一样合并：队列里已有一发就只更新
  /// 最新坐标，等它在引擎侧跑完再带走最新值。否则每个像素排一次 isolate RPC，
  /// 滚动会被人为排队拖慢。不调 _resolve：引擎返回当前 step，合成交给 ticker。
  Future<void> drag(int x, int y) {
    _pointerX = x;
    _pointerY = y;
    _hoverX = x;
    _hoverY = y;
    if (_playbackFrames) {
      // 拖动也是光标移动：合并成最新位置，由引擎按命中 sprite 消化。
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.drag, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    _pendingDragX = x;
    _pendingDragY = y;
    if (_dragQueued) {
      return Future<void>.value();
    }
    _dragQueued = true;
    return _enqueue(() async {
      _dragQueued = false;
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      if (_dead) {
        return;
      }
      final px = _pendingDragX;
      final py = _pendingDragY;
      if (px < 0 || py < 0) {
        return;
      }
      try {
        await bridge.pointer(KzPointer.drag, px, py);
        _frameWanted = true;
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  Future<void> rightClickAt(int x, int y) {
    _pointerX = x;
    _pointerY = y;
    _hoverX = x;
    _hoverY = y;
    if (_playbackFrames) {
      _playbackInputs
          .enqueue(PlaybackInput.pointer(KzPointer.rightClick, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await _resolve(await bridge.pointer(KzPointer.rightClick, x, y),
            compose: false, maxSpins: _inputSpins);
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  Future<void> advance() {
    if (_playbackFrames) {
      _playbackInputs.enqueue(PlaybackInput.advance());
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _action((bridge) async {
      // 回车/空格的推进和点击同级：同样不等全帧合成，渲染交给 ticker。
      await _resolve(await bridge.advance(),
          compose: false, maxSpins: _inputSpins);
    });
  }

  /// Whether input is queued for the batched playback channel.
  bool get usesPlaybackInput => _playbackFrames;

  /// 把桌面键盘快捷键/工具栏菜单按钮转给引擎。
  ///
  /// 游戏内菜单条、存读档画面都做成引擎模态界面后，宿主只需要送一个 ESC：
  /// 引擎自己决定是关界面还是展开菜单，避免宿主复制一套界面状态。
  Future<void> sendKey(int code) {
    if (_playbackFrames) {
      _playbackInputs.enqueue(PlaybackInput.keyEvent(code));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _action((bridge) async {
      await _resolve(await bridge.key(code),
          compose: _kaguya, maxSpins: _inputSpins);
    });
  }

  /// Android 系统返回：classic 先尝试让引擎关面板/退回想/开系统菜单；
  /// 返回 false 时由 View 弹 l10n 退出确认框，绝不绕过 ViewModel 直接碰 bridge。
  Future<bool> handleBackNavigation() async {
    if (!isKaguyaClassic || _dead || _bridge == null) {
      return false;
    }
    var consumed = false;
    await _action((bridge) async {
      final r = await bridge.panelCommand(3);
      consumed = r.consumed;
      await _resolve(r.step, compose: true, maxSpins: _inputSpins);
    });
    return consumed;
  }

  Future<void> choose(int index) {
    return _action((bridge) async {
      // 选择肢也是点击：同一套节奏，合成交给 ticker。
      await _resolve(await bridge.choose(index),
          compose: false, maxSpins: _inputSpins);
    });
  }

  Future<void> chooseMapPixel(int x, int y) {
    if (_playbackFrames) {
      // 地图/选择页命中：按顺序排一条 press、一条 release，由引擎下一拍
      // 分别采样（新通道一个 tick 只消化一次按下沿）。
      _pointerX = x;
      _pointerY = y;
      _hoverX = x;
      _hoverY = y;
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.press, x, y));
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.release, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _action((bridge) async {
      // 这里必须用 press，不能用 tap：op=3 在新 Go 语义下已经自带 release
      // （session.go Pointer 的 case 3 = press+release 原子执行，返回 release 后的 step），
      // 后面还有一次显式 release；用 tap 会把这次点击消费两次（双推进）。
      await _resolve(await bridge.pointer(KzPointer.press, x, y),
          compose: false, maxSpins: _inputSpins);
      await _resolve(await bridge.pointer(KzPointer.release, x, y),
          compose: false, maxSpins: _inputSpins);
    });
  }

  Future<void> chooseButton(int index) {
    if (_playbackFrames) {
      MapButton? target;
      for (final button in state.mapButtons) {
        if (button.index == index) {
          target = button;
        }
      }
      if (target == null) {
        return Future<void>.value();
      }
      final x = target.x + target.width ~/ 2;
      final y = target.y + target.height ~/ 2;
      _pointerX = x;
      _pointerY = y;
      _hoverX = x;
      _hoverY = y;
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.press, x, y));
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.release, x, y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _action((bridge) async {
      MapButton? target;
      for (final button in state.mapButtons) {
        if (button.index == index) {
          target = button;
        }
      }
      if (target == null) {
        return;
      }
      final button = target;
      final x = button.x + button.width ~/ 2;
      final y = button.y + button.height ~/ 2;
      // 同 chooseMapPixel：op=3 自带 release，这里后面还要补一次 release，
      // 所以本步只能发 press（op=1），否则这次点击被消费两次（双推进）。
      await _resolve(await bridge.pointer(KzPointer.press, x, y),
          compose: false, maxSpins: _inputSpins);
      await _resolve(await bridge.pointer(KzPointer.release, x, y),
          compose: false, maxSpins: _inputSpins);
    });
  }

  Future<void> setHover(int x, int y) async {
    final bridge = _bridge;
    if (bridge == null || _dead) {
      return;
    }
    _hoverX = x;
    _hoverY = y;
    if (_playbackFrames) {
      // 覆盖层（地图/选择页）的悬停同样是光标移动：合并最新位置。
      _pointerX = x;
      _pointerY = y;
      _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.move, x, y));
      _schedulePlaybackPoll();
      return;
    }
    try {
      await bridge.pointer(KzPointer.move, x, y);
      _frameWanted = true;
    } catch (_) {}
  }

  Future<void> clearHover() async {
    _hoverX = -1;
    _hoverY = -1;
    if (_playbackFrames) {
      // 把引擎侧光标移出画面：一次合并的 move，下一拍带给 Go。
      final cx = state.width;
      final cy = state.height;
      if (cx > 0 && cy > 0) {
        _pointerX = cx;
        _pointerY = cy;
        _playbackInputs.enqueue(PlaybackInput.pointer(KzPointer.move, cx, cy));
        _schedulePlaybackPoll();
      }
      return;
    }
    final bridge = _bridge;
    if (bridge == null || _dead) {
      return;
    }
    _frameWanted = true;
    final x = state.width;
    final y = state.height;
    if (x <= 0 || y <= 0) {
      return;
    }
    try {
      await bridge.pointer(KzPointer.move, x, y);
    } catch (_) {}
  }

  Future<void> rightClick() {
    if (_playbackFrames) {
      _playbackInputs.enqueue(PlaybackInput.pointer(
          KzPointer.rightClick, _hoverX, _hoverY));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await _resolve(
            await bridge.pointer(KzPointer.rightClick, _hoverX, _hoverY),
            compose: false,
            maxSpins: _inputSpins);
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  /// 滚轮。
  ///
  /// [x]/[y] 是滚轮发生时的指针位置（引擎坐标）。滚轮事件本身不带坐标，
  /// 引擎靠"最后一次指针位置"判断要滚哪一栏（例如 BGV 鉴赏室的 5 栏），
  /// 而 hover 事件可能被节流丢弃、方向键滚动又没有坐标，所以带坐标时
  /// 先补发一次 move，再发滚轮，引擎才知道滚的是哪一栏。
  Future<void> wheel(int delta, {int x = -1, int y = -1}) {
    if (_playbackFrames) {
      // 滚轮事件本身没有坐标：带坐标时把位置一起交给 Go（同一次输入里的
      // hasCursor），Go 先落光标再判命中，不必宿主先补一发 move。
      if (x >= 0 && y >= 0) {
        _pointerX = x;
        _pointerY = y;
        _hoverX = x;
        _hoverY = y;
      }
      _playbackInputs
          .enqueue(PlaybackInput.wheelEvent(delta >= 0 ? 1 : -1, x: x, y: y));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        if (x >= 0 && y >= 0) {
          _pointerX = x;
          _pointerY = y;
          _hoverX = x;
          _hoverY = y;
          await bridge.pointer(KzPointer.move, x, y);
        }
        await _resolve(await bridge.wheel(delta >= 0 ? 1 : -1),
            compose: false, maxSpins: _inputSpins);
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  Future<void> key(int code) {
    if (_playbackFrames) {
      _playbackInputs.enqueue(PlaybackInput.keyEvent(code));
      _schedulePlaybackPoll();
      return Future<void>.value();
    }
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await _resolve(await bridge.key(code),
            compose: false, maxSpins: _inputSpins);
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  /// 把透明 IME 层的当前文字交给引擎，由引擎画进 prompt 输入框。
  /// 不推进脚本；确认/取消仍由引擎自绘按钮的 Pointer 命中完成。
  Future<void> setPromptText(String text) {
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await bridge.setPromptText(text);
        if (_playbackFrames) {
          // 引擎自绘 prompt 的文字变了：即使停在模态，也要请求下一拍重新
          // 取样/呈现，不能等到下一次点击。
          _invalidatePlaybackPresentation();
        } else {
          // 非逐帧通道（如 Kaguya VRM 自绘改名框）也必须立即合成，否则打字后
          // 引擎帧里的名字在静止界面下永远不会刷新。
          _needsCompose = true;
          await _compose();
        }
      } catch (error) {
        if (!_dead) {
          state = state.copyWith(error: '$error');
        }
      }
    });
  }

  bool get usesNativeKeys => _playbackFrames || _realLive || _fvp;
  bool get isRealLive => _realLive;

  bool get usesSoftwareMovieFrames => !_playbackFrames || _fvp;

  Future<bool> submitMoviePixels({
    required int serial,
    required int positionMs,
    required int loops,
    required int width,
    required int height,
    required Uint8List rgba,
  }) async {
    final bridge = _bridge;
    if (_dead || bridge == null || !state.surfaceMovies.any((m) => m.serial == serial)) {
      return false;
    }
    final accepted = await bridge.submitMoviePixels(
      serial: serial,
      positionMs: positionMs,
      loops: loops,
      width: width,
      height: height,
      rgba: rgba,
    );
    if (accepted && !_dead) {
      if (_playbackFrames) {
        _schedulePlaybackPoll();
      } else {
        _needsCompose = true;
      }
    }
    return accepted;
  }

  Future<void> finishSurfaceMovie(int serial) async {
    final bridge = _bridge;
    if (_dead || bridge == null || !state.surfaceMovies.any((m) => m.serial == serial)) {
      return;
    }
    if (!_playbackFrames) {
      await _action((bridge) async {
        if (!state.surfaceMovies.any((m) => m.serial == serial)) return;
        await _resolve(await bridge.movieDone(serial: serial));
      });
      return;
    }
    await bridge.movieDone(serial: serial);
    if (!_dead) {
      _playbackNeedSnapshot = true;
      _schedulePlaybackPoll();
    }
  }

  Future<void> submitPromptButton(int serial, int code) {
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null || _dead) {
        return;
      }
      try {
        if (!await bridge.submitPromptButton(serial, code)) {
          return;
        }
        final step = await bridge.run(budget: 4096);
        // The next instruction may open a new dialog without leaving awaitName.
        state = state.copyWith(clearHostDialog: true);
        await _resolve(step);
        if (_playbackFrames) {
          _invalidatePlaybackPresentation();
        }
      } catch (error) {
        if (!_dead) {
          state = state.copyWith(error: '$error');
        }
      }
    });
  }

  Future<void> submitYesNo(bool yes) {
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await bridge.submitYesNo(yes);
        await _resolve(await bridge.run(budget: 4096));
        // 模态回答后引擎会推进脚本/换画面：新通道下一拍立即取样。
        if (_playbackFrames) {
          _invalidatePlaybackPresentation();
        }
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  Future<void> submitName(String value) {
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await bridge.submitName(value);
        await _resolve(await bridge.run(budget: 4096));
        if (_playbackFrames) {
          _invalidatePlaybackPresentation();
        }
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  void setAuto(bool value) {
    if (_siglus || _realLive) {
      _setNativePlaybackMode(KzOption.autoMode, value);
      return;
    }
    if (_yuris) {
      _inputGeneration++;
      _waitPending = false;
    }
    state = state.copyWith(auto: value, clearError: true);
    if (_kaguya) {
      // Clear the previous timer and serialize mode changes with pointer
      // input before asking Go for the current line's remaining delay.
      _setNativePlaybackMode(KzOption.autoMode, value);
      return;
    }
    // 把 AUTO 状态同步给引擎：emon 用它维护 SkipModeFlag 的 0x04 位，
    // 原版 AUTO 图标是脚本读该变量后自己切精灵的（不占用宿主画面）。
    final autoBridge = _bridge;
    if (autoBridge != null) {
      unawaited(autoBridge.setOption(KzOption.autoMode, value));
    }
    if (_playbackFrames) {
      // Go 负责 auto 的时间决策与推进；这里只把状态经由下一拍的 auto 位
      // 告诉它，不跑旧的 run 自旋。
      _schedulePlaybackPoll();
      return;
    }
    if (value) {
      _enqueue(() async {
        final bridge = _bridge;
        if (bridge == null) {
          return;
        }
        try {
          await _resolve(await bridge.run(budget: 4096));
        } catch (error) {
          state = state.copyWith(error: '$error');
        }
      });
    }
  }

  void setSkip(bool value) {
    if (_siglus || _realLive) {
      _setNativePlaybackMode(KzOption.skipOverlay, value);
      return;
    }
    if (_yuris) {
      _inputGeneration++;
      _waitPending = false;
    }
    state = state.copyWith(skip: value, clearError: true);
    if (_kaguya) {
      // Queue the toggle before the next pointer action so the first manual
      // click arrives after Go has left skip mode.
      _setNativePlaybackMode(KzOption.skipOverlay, value);
      return;
    }
    // 把跳过状态同步给引擎，由引擎画原版的 SKIPPING 条；失败不影响跳过本身。
    final bridge = _bridge;
    if (bridge != null) {
      unawaited(bridge.setOption(KzOption.skipOverlay, value));
    }
    if (_playbackFrames) {
      // 新通道的 skip 由 Go 决策（原生只做文字快进）；宿主不模拟鼠标，
      // 也不跑 run 自旋。
      _schedulePlaybackPoll();
      return;
    }
    if (value) {
      _enqueue(() async {
        final bridge = _bridge;
        if (bridge == null) {
          return;
        }
        try {
          await _resolve(await bridge.run(budget: 4096));
        } catch (error) {
          state = state.copyWith(error: '$error');
        }
      });
    }
  }

  void _setNativePlaybackMode(int option, bool value) {
    unawaited(_action((bridge) async {
      await bridge.setOption(option, value);
      if (_playbackFrames) {
        _invalidatePlaybackPresentation();
      } else {
        await _resolve(await bridge.run(budget: 4096), compose: false);
      }
    }));
  }

  Future<void> openBacklog() async {
    if (isKaguyaClassic) {
      // classic 的历史是引擎自绘面板（s.panel.page="backlog"），不是宿主 BacklogLayer。
      _localBacklog = false;
      await _action((bridge) async {
        final r = await bridge.panelCommand(1);
        await _resolve(r.step, compose: true, maxSpins: _inputSpins);
      });
      return;
    }
    if (_realLive) {
      await wheel(-1);
      return;
    }
    _localBacklog = true;
    state = state.copyWith(backlogActive: true);
  }

  Future<void> exitBacklog() async {
    if (isKaguyaClassic) {
      _localBacklog = false;
      await _action((bridge) async {
        final r = await bridge.panelCommand(2);
        await _resolve(r.step, compose: true, maxSpins: _inputSpins);
      });
      return;
    }
    if (_realLive) {
      await _action((bridge) async {
        await bridge.setOption(KzOption.closeBacklog, true);
        await _resolve(await bridge.run(budget: 4096), compose: false);
      });
      return;
    }
    if (_siglus) {
      final bridge = _bridge;
      if (bridge != null) {
        try {
          await bridge.setOption(KzOption.closeBacklog, true);
        } catch (error) {
          if (!_dead) state = state.copyWith(error: '$error');
          return;
        }
      }
      if (_dead || bridge != _bridge) return;
    }
    _localBacklog = false;
    state = state.copyWith(backlogActive: false);
    if (_playbackFrames) {
      // 回想关闭后引擎里的画面/状态可能已经推进：下一拍立即取样。
      _invalidatePlaybackPresentation();
    }
  }

  Future<List<TextEntry>> backlog() async {
    final bridge = _bridge;
    if (bridge == null) {
      return const <TextEntry>[];
    }
    try {
      return await bridge.textList();
    } catch (_) {
      return const <TextEntry>[];
    }
  }

  /// 宿主兜底存档（无原版存档界面的作品走这里）。
  ///
  /// 走 [_action] 而不是直接调 bridge：存档要等前面的 pointer/compose 跑完，
  /// 否则可能存到“半次点击”的中间状态（变量已改、画面还没合成）。
  // Siglus 不在 Flutter 工具栏放存档/读档按钮：原版界面（脚本场景或引擎
  // 兜底菜单经 HostRequest 打开 _showSlots）才是唯一入口，工具栏再放一层
  // 会和游戏内界面重复、且存档标题/槽位语义对不上原版。

  /// Brand is Siglus (engine-drawn text detection).
  bool get isSiglus => _siglus;
  bool get isXSystem35 => _xsystem35;

  bool get usesEngineCursor => _siglus || _fvp;

  Future<bool> saveSlot(int slot, {String title = ''}) async {
    var ok = false;
    await _action((bridge) async {
      if (!_slotMediaEnabled) {
        ok = await bridge.save(slot, title);
        return;
      }
      // Commands from the last frame must reach the decoder before sampling
      // its playhead. _action holds further VM frames until the save returns.
      await _audioTail;
      final audio = _audio;
      final positions = audio is SaveAudioPositions
          ? (audio as SaveAudioPositions).snapshotPositions()
          : const <EngineAudioPosition>[];
      ok = await bridge.save(slot, title, audio: positions, movie: _movieProgress);
    });
    return ok;
  }

  /// 宿主兜底读档（无原版存档界面的作品走这里）。
  ///
  /// 必须经过 [_action] + [_resolve]：引擎读档后会换成存档时的台词、立绘、
  /// BGM 和画面，宿主这边如果不做一次完整同步，state 里还留着读档前的
  /// 文本/动画标记，ticker 也不知道要重新合成——表现就是“点了读档，画面
  /// 还是旧的，或者过几句话就推不动”。这里的 [_resolve] 用默认 compose=true，
  /// 让恢复后的画布立刻上屏。
  Future<void> loadSlot(int slot) {
    return _action((bridge) async {
      final restored = await bridge.loadWithMedia(slot);
      if (_slotMediaEnabled) {
        _movieProgress = null;
        _playbackInputs.dropDiscrete();
      }
      // Publish the restored movie controls from the load reply so the host
      // decoder can seek before opening a widget at the start of the file.
      await _resolve(
        restored.step,
        compose: !_playbackFrames,
        restoredMovie: restored.movie,
        restoredSurfaceMovies: _slotMediaEnabled ? restored.surfaceMovies : null,
      );
      if (_playbackFrames) {
        // 读档会整体换掉画面/文本：新通道下一拍必须重新取样。
        _invalidatePlaybackPresentation();
      }
    });
  }

  Future<void> resync() {
    return _enqueue(() async {
      final bridge = _bridge;
      if (bridge == null) {
        return;
      }
      try {
        await _resolve(await bridge.run(budget: 4096));
      } catch (error) {
        state = state.copyWith(error: '$error');
      }
    });
  }

  // compose=false 时只推进逻辑并置 _needsCompose，渲染留给 _onTick 在下一个 tick 补，
  // 这样用户的点击 action 不必等 Go 侧全帧合成（+3.7MB 拷贝与 RGBA 解码）后才返回。
  // maxSpins 是这次调用的自旋上限：点击/按键传 _inputSpins（不再自旋），自动 pump 与文本
  // 等待链用 _pumpSpins 保持原节奏。
  // idle=true 表示对白等输入时只推进后台任务。画面按 _onTick 采样，
  // 状态 RPC 则每约 64ms 取一次，仍能及时发现新出现的 DIALOG 或影片。
  Future<void> _resolve(EngineStep first,
      {bool compose = true,
      int maxSpins = _pumpSpins,
      bool idle = false,
      int? inputGeneration,
      EngineFrameSnapshot? snapshot,
      bool frameDirty = true,
      EnginePlaybackMovie? restoredMovie,
      List<EnginePlaybackMovie>? restoredSurfaceMovies}) async {
    final bridge = _bridge;
    if (bridge == null || _dead) {
      return;
    }
    if (bridge.frameDriven || bridge.rasterFramesSupported ||
        _pumpOncePerTick || _playbackFrames) {
      // 新通道的继续推进/自动 timing 全在 OpPlaybackFrame 里，宿主不再自旋 run。
      maxSpins = 0;
    }
    _resolving = true;
    try {
      var step = first;
      var spins = 0;
      var started = DateTime.now();
      while (!_dead) {
        // 自旋只在自动 pump 路径上有意义（把一次 advance 之后的 cont 链跑完）；用户点击
        // 路径传 maxSpins=0，RPC 立刻返回，剩下的 cont 由 _onTick 的 pump 在 16ms 内接续。
        // _pendingInput 抢占：只要还有用户输入在排队就立刻退出，让 pointer 请求排在引擎
        // isolate 队列前面。!(_pumping && _busy) 保留：自动 pump 自旋期间用户 action 启动
        // 时同样让出。
        const spinBudgetMs = 120;
        while (step == EngineStep.cont &&
            spins < maxSpins &&
            DateTime.now().difference(started).inMilliseconds < spinBudgetMs &&
            _pendingInput == 0 &&
            !(_pumping && _busy) &&
            !_dead) {
          step = await bridge.run(budget: 4096);
          spins++;
        }
        if (inputGeneration != null && inputGeneration != _inputGeneration) {
          return;
        }
        await _sync(
          step,
          idle: idle,
          inputGeneration: inputGeneration,
          snapshot: snapshot,
          movie: restoredMovie,
          surfaceMovies: restoredSurfaceMovies,
          refreshLists: snapshot == null || !bridge.rasterFramesSupported ||
              step != _lastStep,
        );
        snapshot = null;
        restoredMovie = null;
        restoredSurfaceMovies = null;
        if (_dead ||
            (inputGeneration != null && inputGeneration != _inputGeneration)) {
          return;
        }
        // awaitMovie 不可点击推进：影片由 MovieLayer 播，播完它自己回调 movieDone。
        // 若把这里算成 clickable，玩家点一下就会在影片播放期间推进脚本。
        final clickable =
            step == EngineStep.wait || step == EngineStep.awaitInput;
        if (_realLive || bridge.rasterFramesSupported ||
            (_fvp && step == EngineStep.wait) ||
            !clickable ||
            state.backlogActive) {
          _waitPending = false;
          break;
        }
        final timed = step == EngineStep.wait ||
            (step == EngineStep.awaitInput && (state.auto || state.skip));
        if (!timed) {
          _waitPending = false;
          break;
        }
        _needsCompose = true;
        final due = DateTime.now().millisecondsSinceEpoch + _delayFor(step);
        if (!_waitPending || due < _waitDueMs) {
          _waitDueMs = due;
        }
        _waitPending = true;
        break;
      }
      if (idle) {
        // Idle painting is driven by the presentation cadence in _onTick.
        _lastStep = step;
      } else {
        _needsCompose = _needsCompose || frameDirty;
      }
      if (compose && !_playbackFrames) {
        // 新通道的下一帧画面由播放 tick 的成批回包发布；这里再合成一次
        // 会与播放节拍抢同一个 isolate，并让画面与文字错拍。
        await _compose();
      }
    } finally {
      _resolving = false;
    }
  }

  /// 把引擎状态同步进宿主 state。
  ///
  /// [idle] 为真表示这是 YURIS 空闲 Run 的周期同步：只按 ~64ms 节流取状态
  /// （空闲推进可能让脚本进入 DIALOG/影片等模态，必须能发现；但没必要把
  /// 每次 16ms Run 都变成一次 frame RPC，那会挤掉真实点击的应答）。
  /// 节流跳过时保留上一次 state，step 本身仍写回 [_lastStep]（由 _resolve 维护）。
  Future<void> _sync(EngineStep step,
      {bool idle = false,
      int? inputGeneration,
      EngineFrameSnapshot? snapshot,
      EnginePlaybackMovie? movie,
      List<EnginePlaybackMovie>? surfaceMovies,
      bool refreshLists = true}) async {
    final bridge = _bridge;
    if (bridge == null || _dead) {
      return;
    }
    final terminal = step == EngineStep.finished || step == EngineStep.faulted;
    // 空闲节流只适用于"没有随包快照、step 也没变"的重复轮询。调用方带着
    // 快照（通常是 step 变化时 Go 主动附带的那一份）时绝不能丢：音频与模态
    // 状态已经在这一拍被 Go 取走，丢弃等于永久丢音/丢状态。
    if (idle && snapshot == null && !terminal && step == _lastStep) {
      final now = DateTime.now().millisecondsSinceEpoch;
      if (now - _syncAt < 64) {
        return;
      }
    }
    // 先记"刚同步过"：本次 _sync 会把 audio 事件取走，_drainAudio 的周期轮询要避开这个窗口，
    // 否则点击瞬间会往引擎队列多塞一个空 RPC（排在真正的点击请求前面）。
    _syncAt = DateTime.now().millisecondsSinceEpoch;
    // 一次 RPC 取齐 text/state/audio（旧库不认识 OpFrame(37) 时 bridge 内部自动回退三连 RPC）。
    // 新播放通道的回包已经带着同样的快照：直接复用，省掉这一发 OpFrame。
    // 快照只对它被取样的那一步有效（Go 即使宿主没请求，也可能在 step 变化时附带一份），
    // 所以调用方必须确认 step 匹配后再传进来。
    final snap = snapshot ?? await bridge.frame();
    if (_dead) {
      return;
    }
    // Audio is a drain, not a snapshot. A superseded state result still owns
    // these events, so forward them before discarding the obsolete state.
    _queueAudio(snap.audio);
    if (inputGeneration != null && inputGeneration != _inputGeneration) {
      return;
    }
    final text = snap.text;
    final st = snap.state;
    _waitMs = st.waitMs;
    // 播放通道一拍一次的轮询里，choices/select/map/title 只在 step 变化时可能变。
    // refreshLists 为假表示调用方已确认 step 未变：直接沿用 state 里的列表，
    // 免掉每拍 3~5 次 isolate 往返（这些 RPC 会挤在按键/点击应答前面）。
    final List<EngineChoice> choices = step == EngineStep.awaitChoice
        ? (refreshLists ? await bridge.choices() : state.choices)
        : const <EngineChoice>[];
    List<SelectItem> items = const <SelectItem>[];
    Map<String, EngineFrame> frames = const <String, EngineFrame>{};
    List<MapButton> buttons = const <MapButton>[];
    MapMask mask = const (has: false, width: 0, height: 0);
    // Engine-drawn brands paint their own selection screens; the host layers
    // are gated off for them, and these RPCs would only return empty data.
    if (step == EngineStep.awaitSelect && !_engineDrawnUi) {
      if (refreshLists) {
        items = await bridge.selectItems();
        buttons = await bridge.mapButtons();
        mask = await bridge.mapMask();
        final names = <String>{};
        for (final item in items) {
          if (item.frame.isNotEmpty) {
            names.add(item.frame);
          }
        }
        if (names.isNotEmpty) {
          final resolved = <String, EngineFrame>{};
          for (final name in names) {
            final frame = await bridge.selectFrame(name);
            if (frame.width > 0 && frame.height > 0) {
              resolved[name] = frame;
            }
          }
          frames = resolved;
        }
      } else {
        items = state.selectItems;
        buttons = state.mapButtons;
        mask = state.mapMask;
        frames = state.selectFrames;
      }
    }
    if (_dead) {
      return;
    }
    // 主界面：引擎停在 AwaitTitle 时把菜单项取回来；离开时清空，
    // 否则标题按钮会一直盖在剧情画面上。
    List<TitleMenuItem> titleMenu = const <TitleMenuItem>[];
    if (step == EngineStep.awaitTitle ||
        (_kaguya &&
            (step == EngineStep.awaitChoice ||
                step == EngineStep.wait))) {
      // Kaguya also supplies hit regions for its script choices and for
      // dismissing the training result while the VM is on a timed wait.
      // 同一 step 的重复采样沿用现有菜单；step 变化（refreshLists 为真）
      // 或从标题以外回来时才重新取。
      titleMenu = refreshLists ? await bridge.titleMenu() : state.titleMenu;
    }
    // Kaguya's story toolbar changes within the same step (scene pauses,
    // voice availability, quick-save). The stage sends the actual tap to Go
    // so hit testing always uses the controls on the current frame.
    // 引擎自绘输入框：只在等输入时取。快照带着引擎里已有的文本（edit）和
    // 字符上限，宿主用它预填 IME 层；缺了它，玩家第一次按键会覆盖原名而不是
    // 追加。StepAwaitName 之外没有输入框，不必发这个 RPC。
    String promptEdit = state.promptEdit;
    EnginePromptDialog? hostDialog = state.hostDialog;
    if (step == EngineStep.awaitName && (refreshLists || (_commandAudio && hostDialog == null))) {
      final dialog = await bridge.promptDialog();
      if (dialog.active) {
        promptEdit = dialog.edit;
        if (dialog.serial != 0) {
          hostDialog = dialog;
        }
      }
    }
    // 影片：引擎停在 awaitMovie（剧本影片）或 awaitTitle（标题 OP）时才会有请求。
    // 引擎在播完之前对每次轮询都返回同一个请求（同序号、同路径），所以"序号和
    // 路径都没变"就等于"这一部已经在播"，不能再触发一次；播完清空后脚本再次
    // 请求同一路径时序号会变，于是正常重新弹出。
    //
    // 这里同时把序号写进 state：MovieLayer 完成时带回来，只有它的序号还是"当前
    // 影片"才允许推进脚本。引擎不等待影片时 current_movie() 返回空，下面的空
    // 结果分支会清掉宿主残留的影片状态；各品牌在宿主播完回告之前都保持返回
    // 同一请求（同序号同路径），空串只代表影片真的结束了（或引擎侧已 MovieStop）。
    //
    // YU-RIS 的影片请求只在两个 step 上可能出现（Go 侧 publish 的顺序是
    // MoviePlaying → StepAwaitMovie，否则继续），而引擎已经明确"影片播放期间
    // 停在这个 step"。其它品牌（Bishop/blackpackage/emon）的 current_movie()
    // 可能在没有停住 step 时也返回非空（它们的影片状态与 step 分开维护），
    // 所以只对 YU-RIS 省掉这次每 sync 都发的 RPC；别的品牌保持原样轮询。
    String moviePath = state.moviePath;
    int movieSerial = state.movieSerial;
    double movieAudioGain = state.movieAudioGain;
    var movieStartMs = state.movieStartMs;
    var moviePaused = state.moviePaused;
    var movieLoop = state.movieLoop;
    var movieX = state.movieX;
    var movieY = state.movieY;
    var movieW = state.movieW;
    var movieH = state.movieH;
    var movieKeySkip = state.movieKeySkip;
    var moviePicH = state.moviePicH;
    var movieCodedH = state.movieCodedH;
    // 同一 step 的重复采样不必每拍都发 movie RPC：影片请求只在 step 变化
    // 或宿主刚完成一部影片后才可能改变。refreshLists 为假时直接沿用。
    final mayQueryMovie = !_fvp && refreshLists &&
        (bridge.frameDriven
            ? step == EngineStep.awaitMovie || moviePath.isNotEmpty
            : !_yuris ||
            (_siglus && (step == EngineStep.wait || moviePath.isNotEmpty)) ||
            step == EngineStep.awaitMovie ||
            step == EngineStep.awaitTitle);
    movie ??= snap.movie;
    if (movie != null) {
      moviePath = movie.path;
      movieSerial = movie.serial;
      movieAudioGain = movie.gain;
      movieStartMs = movie.startMs;
      moviePaused = movie.paused;
      movieLoop = movie.loop;
      movieX = movie.x;
      movieY = movie.y;
      movieW = movie.w;
      movieH = movie.h;
      movieKeySkip = movie.keySkip;
      moviePicH = movie.picH;
      movieCodedH = movie.codedH;
    } else if (mayQueryMovie) {
      final request = await bridge.movie();
      if (request.path.isNotEmpty) {
        final replaying = moviePath.isNotEmpty &&
            request.serial == movieSerial &&
            _sameMoviePath(request.path, moviePath);
        if (!replaying) {
          moviePath = request.path;
          movieSerial = request.serial;
          movieAudioGain = request.audioGain;
          // The legacy movie op carries no geometry or f154: keep the old
          // fullscreen layout and the always-visible skip button.
          movieX = 0;
          movieY = 0;
          movieW = 0;
          movieH = 0;
          movieKeySkip = true;
          moviePicH = 0;
          movieCodedH = 0;
        }
      } else if (_siglus || _fvp) {
        // 引擎当前没有影片：清掉宿主残留状态。只对确认“宿主播完/回告之前
        // 一直返回同一路径”的品牌做：Siglus 与 FVP 都是引擎等待宿主回告的
        // 模型；其它品牌（Bishop/blackpackage/emon 等）的影片状态与 step
        // 分开维护，先保留旧行为，避免在宿主播到一半时拆掉覆盖层。
        // FVP 可能主动停片（MovieStop、层影片播完），不清理会永远停在最后一帧。
        moviePath = '';
        movieSerial = 0;
        movieAudioGain = 1;
        movieW = 0;
        movieH = 0;
        moviePicH = 0;
        movieCodedH = 0;
      }
    }
    // Do not publish a terminal result after the await has outlived this
    // session or the input that initiated the request.
    final faultReason = terminal
        ? (state.faultReason.isNotEmpty
            ? state.faultReason
            : await _fetchFaultReason(bridge))
        : '';
    if (_dead ||
        (inputGeneration != null && inputGeneration != _inputGeneration)) {
      return;
    }
    _lastStep = step;
    final wasSkip = state.skip;
    // Riverpod 3 不做深比较：每次 copyWith 都是新对象，订阅者（画面、文本、按钮、
    // overlay）会全部重算。空闲轮询里绝大多数 tick 的内容与上一拍完全相同，
    // 这里逐字段比对，真变了才赋值。
    final next = state.copyWith(
      autoWait: st.autoWait,
      auto: (_siglus || _realLive || _softpal || bridge.rasterFramesSupported || _isKaguyaClassic)
          ? st.autoActive : null,
      skip: (_siglus || _realLive || _softpal || bridge.rasterFramesSupported || _isKaguyaClassic)
          ? st.skipActive : null,
      titleMenu: titleMenu,
      surfaceMovies: surfaceMovies ?? snap.surfaceMovies,
      moviePath: moviePath,
      movieSerial: movieSerial,
      movieAudioGain: movieAudioGain,
      movieStartMs: movieStartMs,
      moviePaused: moviePaused,
      movieLoop: movieLoop,
      movieX: movieX,
      movieY: movieY,
      movieW: movieW,
      movieH: movieH,
      movieKeySkip: movieKeySkip,
      moviePicH: moviePicH,
      movieCodedH: movieCodedH,
      // Siglus text runs already draw the message (and name plate) into the
      // frame; the host MessageBox hides while any run is present.
      engineTextRuns: (_kaguya && st.messageWindowVisible) ||
          ((_siglus || _fvp || bridge.rasterFramesSupported) &&
              snap.runs.isNotEmpty),
      hostRequest: st.hostRequest,
      hostRequestSerial: st.hostRequestSerial,
      speaker: text.speaker,
      text: text.text,
      choices: choices,
      selectItems: items,
      selectFrames: frames,
      mapButtons: buttons,
      mapMask: mask,
      messageWindowVisible: st.messageWindowVisible,
      engineMessageWindow: st.engineMessageWindow,
      awaitingName: st.awaitingName || step == EngineStep.awaitName,
      promptIsYesNo: st.promptIsYesNo,
      enginePrompt: st.enginePrompt,
      hostDialog: hostDialog,
      clearHostDialog: step != EngineStep.awaitName,
      promptMaxLength: st.promptMaxLength,
      promptEdit: promptEdit,
      namePrompt: st.namePrompt,
      replayActive: st.replayActive,
      backlogActive: st.backlogActive || _localBacklog,
      isAnimating: st.animating,
      finished: step == EngineStep.finished,
      faulted: step == EngineStep.faulted,
      faultReason: faultReason,
    );
    if (!_sameState(state, next)) {
      state = next;
    }
    // 原版跳过规则（MD2 コンフィグ）：
    //  - 「選択肢でスキップを解除する」开：选择肢/地图出现时停；
    //  - 「未読文章もスキップする」关：遇到未读句子停。
    // 两条都必须在状态同步后立刻关掉 skip，否则 ticker 的下一拍又会推进。
    if (wasSkip && !_siglus && !_realLive && !bridge.rasterFramesSupported) {
      final stopForChoice = st.ceaseSkip &&
          (step == EngineStep.awaitChoice || step == EngineStep.awaitSelect);
      final stopForUnread =
          !st.skipUnread && step == EngineStep.awaitInput && st.messageUnread;
      if (stopForChoice || stopForUnread) {
        setSkip(false);
        _waitPending = false;
      }
    }
  }

  /// 终端 step 之后拉一次 [EngineBridge.lastError] 给错误层展示。
  ///
  /// 拉取失败（isolate 已关、引擎未 open）直接回空串：展示层会回退到通用文案，
  /// 绝不能让"取错误信息"这件事本身再抛一个错把故障层盖掉。
  Future<String> _fetchFaultReason(EngineBridge bridge) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    if (now - _faultFetchAt < 500) {
      return state.faultReason;
    }
    _faultFetchAt = now;
    try {
      return (await bridge.lastError()).trim();
    } catch (_) {
      return '';
    }
  }

  void _onTick() {
    if (_dead) {
      return;
    }
    final now = DateTime.now().millisecondsSinceEpoch;
    // 终端 step（finished/faulted）之后引擎不再推进：自动/跳过/interp 的 pump 若继续跑，
    // 只会反复对已结束的会话发 advance/run，还会把故障层底下的帧刷来刷去。
    // ticker 不停（帧合成/音频 drain 仍需要它），只挡逻辑推进这一路。
    if (state.finished || state.faulted) {
      _waitPending = false;
      _needsCompose = false;
      _frameWanted = false;
      return;
    }
    // 按住未抬起（_pressSent）时不跑定时 advance：press 已经写进 @147=1，此刻 advance 会
    // 先把脚本推进过这次点击，真正的 release 到了就只能再跳一句（点一下跳两句），或者
    // 被 pressSeen 判成重复点击而丢给脚本自己的 WaitMs —— 玩家看到的就是 1 秒级延迟。
    // 只挡定时 advance；_lastStep==cont 走的是 run（不消费 WAIT），按住期间照常跑。
    // release 可能永远不来（窗口失焦、触摸被系统手势抢走）——_pressSent 一旦残留为真，
    // 下面的 due 恒为 false、定时 advance 永久停摆，玩家看到的就是"点一下之后卡死"。
    // 按住超过 800ms 仍未 release 视为丢失，清掉标记让定时推进恢复。
    if (_pressSent && now - _pressAt >= 800) {
      _pressSent = false;
      // YU-RIS 的 press 在引擎侧是真的"鼠标按住"（Go 会话保留按下沿直到
      // release）：宿主超时只清自己的标记会让引擎永远收不到抬起沿，后续
      // 点击全部被吞。这里补发一次真实的 release（不推进脚本，只抬起）。
      // 其它品牌不补：它们的 press/release 各自算一次点击，补发会多推一句。
      if (_pressHeld && ((_yuris && !_siglus) || _fvp || _xsystem35)) {
        unawaited(_releaseExpiredHold());
      }
    }
    // YU-RIS 在"文本等点击"（StepAwaitInput）时仍要按 tick 发 Run：
    // 参考实现每个 vsync 推进**所有存活任务**，不只是停在文本让出的那个。
    // 少了这条，环境动画/定时任务在玩家读字时全部冻住。Run 不消费点击沿，
    // 所以玩家真实点击的节奏不变；自动/跳过 due 时优先 Advance。
    // 模态（awaitName/Dialog）与影片（awaitMovie/moviePath）期间不跑。
    //
    // 定时 advance 仍受 _pressSent 约束（点击在飞时不能再推进一句）；
    // YU-RIS 的按住只在引擎侧持有，Run 不消费点击，所以它不挡这里的 Run。
    final due = _waitPending && !_pressSent && now >= _waitDueMs &&
        (!_yuris || state.auto || state.skip || _lastStep == EngineStep.wait);
    final yurisIdle = _yuris &&
        _lastStep == EngineStep.awaitInput &&
        !state.awaitingName &&
        state.moviePath.isEmpty;
    // Rust ticks the VM and media during all RealLive waits. Synthetic
    // Advance injects a click and can cancel an animation or cut off voice.
    final realLiveIdle = _realLive && _lastStep != EngineStep.cont;
    // FVP scripts poll input and movie state even while a thread is waiting.
    // Tick the engine clock without synthesizing a click for a timed wait.
    final fvpIdle = _fvp && _lastStep != EngineStep.cont;
    final batchedRaster = _bridge?.rasterFramesSupported == true;
    final rasterTicker = _bridge?.frameDriven == true || batchedRaster;
    final rasterIdle = batchedRaster && _lastStep != EngineStep.awaitMovie &&
        _lastStep != EngineStep.awaitName && !state.backlogActive;
    final composeIntervalMs = _composeIntervalMs();
    final idleSampleMs = _presentation.usingDrawList ? composeIntervalMs : 32;
    if ((yurisIdle || fvpIdle) &&
        !state.isAnimating &&
        now - _lastIdleComposeAt >= idleSampleMs) {
      _lastIdleComposeAt = now;
      _needsCompose = true;
    }
    final wants = state.isAnimating ||
        due ||
        _frameWanted ||
        _lastStep == EngineStep.cont ||
        yurisIdle ||
        realLiveIdle ||
        fvpIdle ||
        rasterIdle;
    if (!_resolving && !_pumping && !_busy && wants) {
      _pump(due: due, idleRun: (yurisIdle || realLiveIdle || fvpIdle) && !due);
    }
    if (!_busy &&
        _pendingInput == 0 &&
        (!_pressSent || _yuris || _kaguya) &&
        !_presentation.active &&
        (!rasterTicker || !_pumping) &&
        !frameBus.decodeBusy &&
        (_needsCompose || (!rasterTicker && state.isAnimating)) &&
        (rasterTicker || now - _lastComposeAt >= composeIntervalMs)) {
      _lastComposeAt = now;
      unawaited(_compose());
    }
    // 语音/BGM 物化已挪到 Go 后台，播放事件会晚于触发出现；引擎停在 awaitInput 空闲时
    // 没有 _sync 轮询，晚到的事件会一直等到下次点击才播。这里按约 120ms 兜底 drain 一次
    // （一次空 RPC，开销可忽略），_audioDraining 防重入。
    // 但要避开两个窗口：用户输入在途（别把空 RPC 排在点击前面）、最近 300ms 内 sync 过
    // （_sync 已经取走事件，纯属重复）。_audioPollAt 只在真正发包时更新，所以被挡住的
    // 这段时间不会攒成连续的补发。
    if (!_busy &&
        _pendingInput == 0 &&
        !_pressSent &&
        !_audioDraining &&
        now - _syncAt >= 300 &&
        now - _audioPollAt >= 120) {
      _audioPollAt = now;
      _audioDraining = true;
      _drainAudio();
    }
  }

  Future<void> _drainAudio() async {
    try {
      final bridge = _bridge;
      if (bridge == null || _dead) {
        return;
      }
      final events = await bridge.audio();
      _queueAudio(events);
    } catch (_) {
      // 轮询失败不影响逻辑，下一个周期重试。
    } finally {
      _audioDraining = false;
    }
  }

  Future<void> _pump({bool due = false, bool idleRun = false}) async {
    final bridge = _bridge;
    if (bridge == null || _pumping || _dead) {
      return;
    }
    _frameWanted = false;
    _pumping = true;
    final generation = _yuris ? _inputGeneration : null;
    try {
      if (due) {
        _waitPending = false;
        // Siglus treats Advance as a decide button. Timeouts and DISP/FRAME
        // boundaries must resume from a normal frame tick.
        // System35 同理：StepWait 是计时等待（消息速度、动画、选择轮询），
        // Advance 会合成一次点击，把它当成玩家输入。
        final step = (_siglus || _xsystem35) && _lastStep == EngineStep.wait
            ? await bridge.run(budget: 4096)
            : await bridge.advance();
        await _resolve(step, compose: false, inputGeneration: generation);
      } else if (bridge.rasterFramesSupported ||
          bridge.frameDriven && _lastStep == EngineStep.cont) {
        final composeNow = _pendingInput == 0 &&
            (!_pressSent || bridge.rasterFramesSupported) &&
            !_presentation.active && !frameBus.decodeBusy;
        if (composeNow) _needsCompose = false;
        final result = composeNow
            ? await _presentation.renderRasterTick(bridge, state.width, state.height)
            : (tick: await bridge.runRasterFrame(), frame: null);
        if (_dead) return;
        final frame = result.frame;
        if (frame != null) {
          _needsCompose = _needsCompose || frame.retry;
          if (frame.width != state.width || frame.height != state.height ||
              (frame.ready && !state.ready)) {
            state = state.copyWith(width: frame.width, height: frame.height,
                ready: state.ready || frame.ready);
          }
        }
        final tick = result.tick;
        final terminal = tick.snapshot.step == EngineStep.finished ||
            tick.snapshot.step == EngineStep.awaitMovie;
        final needsBitmap = tick.texture?.status.requiresBitmap ?? true;
        await _resolve(tick.snapshot.step,
            compose: terminal && (_needsCompose || (needsBitmap && tick.framePending)) &&
                !frameBus.decodeBusy,
            snapshot: tick.snapshot, frameDirty: needsBitmap && tick.framePending);
      } else if (_lastStep == EngineStep.cont || idleRun) {
        // Keep background tasks live even during a text wait; unlike
        // Advance, Run does not synthesize an input button.
        final step = await bridge.run(budget: 4096);
        await _resolve(step, compose: false, idle: idleRun,
            inputGeneration: generation);
      } else {
        _needsCompose = true;
      }
    } catch (_) {
    } finally {
      _pumping = false;
    }
  }

  Future<void> _compose() async {
    final bridge = _bridge;
    if (bridge == null || _dead || _presentation.active ||
        state.width <= 0 || state.height <= 0) {
      return;
    }
    _needsCompose = false;
    final frame = await _presentation.render(
      bridge,
      state.width,
      state.height,
      drawList: _yuris,
    );
    if (_dead) {
      return;
    }
    _needsCompose = _needsCompose || frame.retry;
    if (frame.width != state.width || frame.height != state.height ||
        (frame.ready && !state.ready)) {
      state = state.copyWith(width: frame.width, height: frame.height,
          ready: state.ready || frame.ready);
    }
  }

  // -------------------------------------------------------------------------
  // 新原生 YU-RIS 播放通道（OpPlaybackFrame=47）
  //
  // 旧路径（16ms Timer + 独立 OpFrame/OpDrawList/OpPointer）继续服务其它引擎与
  // 旧库。新通道里 Go 负责逻辑时间（Mono）、脚本 auto/skip 的决策与每拍最多
  // 一个采样输入；Flutter 只做三件事：
  //   1. 按显示回调的单调相位决定"这一拍要不要发请求"（默认 ~60Hz）；
  //   2. 把离散输入按到达顺序一次交一条，把光标移动合并成最新位置；
  //   3. 消费回包里的成批清单/纹理/文字并发布，必要时才退回位图合成。
  // 同一时刻只有一个请求在飞（[_playbackInFlight]）；离散输入的接受与画面发布
  // 之间保持先后，避免第二个点击插到第一个点击的画面之前。
  // -------------------------------------------------------------------------

  bool get _playbackFrames => _bridge?.playbackFramesSupported == true;

  void _startRasterTicker({bool nativeRefresh = false}) {
    _presentTicker?.dispose();
    // Follow display callbacks without replaying missed ticks after a slow
    // frame. Kaguya samples animation time in Go and lets _onTick apply the
    // user's composition limit, including an uncapped display refresh rate.
    var cadence = PlaybackCadence(intervalUs: _playbackIntervalUs());
    final ticker = Ticker((elapsed) {
      if (nativeRefresh || cadence.due(elapsed)) _onTick();
    });
    _presentTicker = ticker;
    _playbackLifecycle?.dispose();
    _playbackLifecycle = AppLifecycleListener(
      onHide: ticker.stop,
      onPause: ticker.stop,
      onInactive: ticker.stop,
      onResume: () {
        if (_dead || ticker.isActive) return;
        _needsCompose = true;
        cadence = PlaybackCadence(intervalUs: _playbackIntervalUs());
        ticker.start();
      },
    );
    if (WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) {
      ticker.start();
    }
  }

  void _startPlaybackTicker() {
    _presentTicker?.dispose();
    final intervalUs = _playbackIntervalUs();
    _cadence = PlaybackCadence(intervalUs: intervalUs);
    _idleCadence = PlaybackCadence(intervalUs: intervalUs * 4);
    final ticker = Ticker(_onPlaybackTick);
    _presentTicker = ticker;
    ticker.start();
    // 前台之外停掉节拍：后台不推进脚本、不解码画面。回到前台时清掉可能
    // 残留的按住（releaseAll），并只让下一拍立刻处理一次。
    _playbackLifecycle?.dispose();
    // 只在 onResume 恢复：onShow 与 onResume 在冷启动/切回时会先后都触发，
    // 两次 start 会让 Ticker 断言（已在运行）。暂停走 onHide/onPause/onInactive。
    _playbackLifecycle = AppLifecycleListener(
      onHide: _suspendPlayback,
      onPause: _suspendPlayback,
      onInactive: _suspendPlayback,
      onResume: _resumePlayback,
    );
  }

  void _suspendPlayback() {
    _presentTicker?.stop();
    _playbackInputs.dropDiscrete();
    // 会话级重置：暂停期间的迟到 painted 代次与旧序号都作废，回来重新从
    // 当前画面开始判定。队列已清空，不存在"已接受未落地"的输入要续等。
    _paintBarrier.clear();
    _playbackKick = false;
    // 起表只在第一次 hide/pause 时；onHide→onPause 会连发两次，不能从零重计。
    if (!_playbackPauseWatch.isRunning) {
      _playbackPauseWatch
        ..reset()
        ..start();
      final bridge = _bridge;
      if (_fvp && bridge != null) {
        unawaited(bridge.checkpoint().catchError((Object error) {
          debugPrint('FVP checkpoint: $error');
        }));
      }
    }
  }

  void _resumePlayback() {
    if (_dead) {
      return;
    }
    // 应用可能在前台失焦时丢过抬手：让 Go 清一次按住。这是 releaseAll 的
    // 唯一用途；它不是"输入被拒绝"的补发。暂停时长随它交给 Go，引擎时钟
    // 跳过这段，回来不会把后台时间当成需要补播的动画进度。
    _playbackPauseMs = 0;
    if (_playbackPauseWatch.isRunning) {
      _playbackPauseWatch.stop();
      _playbackPauseMs = _playbackPauseWatch.elapsedMilliseconds;
    }
    _playbackReleasePending = true;
    _playbackKick = true;
    final ticker = _presentTicker;
    if (ticker == null || ticker.isActive) {
      return;
    }
    // stop() 之后再 start() 会把 Ticker 的 elapsed 归零：相位基准必须重建，
    // 否则新周期要等旧相位追上才会到期（切回前台会先空转一段）。
    _cadence = PlaybackCadence(intervalUs: _playbackIntervalUs());
    _idleCadence = PlaybackCadence(
        intervalUs: _playbackIntervalUs() * 4);
    ticker.start();
  }

  /// 让下一个显示回调立刻处理排队的输入（点击/按键/prompt 变化）。
  /// 不合成 tick：只是跳过相位闸门一次，节拍基准不变。
  void _schedulePlaybackPoll() {
    _playbackKick = true;
  }

  /// prompt 输入文字变化：引擎自绘的 prompt 框可能需要重画。即使当前停在
  /// 模态（awaitName 等），也要请求下一拍并让呈现层以为有变化——不能等
  /// 用户再点一下。
  void _invalidatePlaybackPresentation() {
    _playbackNeedSnapshot = true;
    _playbackKick = true;
  }

  /// 屏障是否已满足：f143 已清零、UI 已把目标代次画上屏，且呈现层没有
  /// 未确认的回退位图。返回 true 时屏障内部已被清除，本拍可以再取一条会
  /// 推进脚本的离散输入。未满足时仍允许"不推进"的离散输入（抬起已接受的
  /// 按住、光标采样）。
  ///
  /// 呈现忙（同一拍还有清单准备/合成在跑）时同样不放行推进：那一拍没有
  /// 请求到新画面，此时消费点击会让玩家点在一个尚未确认的帧上。这里只看
  /// 呈现单飞标记，不看 UI 解码忙闲（解码由 painted 代次判据兜底）。
  bool _barrierSettled() {
    // _presentationRunning 覆盖"presentPlayback 刚返回、whenComplete 还没跑"
    // 的微任务窗口：这段里 active 已为假但结果尚未回填，放行会丢一拍的
    // noteOutcome，屏障永远等不到。
    if (_presentation.active || _presentationRunning) {
      return false;
    }
    return _paintBarrier.settle(frameBus.paintedGeneration);
  }

  /// 播放通道是否处于"没有画面/输入工作"的模态空闲。
  bool get _playbackIsIdle {
    if (_fvp) return false;
    if (!state.ready ||
        state.isAnimating ||
        _paintBarrier.active ||
        _presentationRunning ||
        _presentation.active ||
        _playbackNeedSnapshot ||
        _playbackReleasePending ||
        !_playbackInputs.idle) {
      return false;
    }
    if (state.moviePath.isNotEmpty ||
        state.awaitingName ||
        state.backlogActive ||
        state.titleMenu.isNotEmpty) {
      return true;
    }
    return _playbackStep == EngineStep.awaitChoice ||
        _playbackStep == EngineStep.awaitSelect ||
        _playbackStep == EngineStep.awaitName ||
        _playbackStep == EngineStep.awaitTitle ||
        _playbackStep == EngineStep.awaitMovie;
  }

  int _playbackIntervalUs() {
    // 直接按帧率求周期：60Hz = 16667us。用 intervalMs（1000/60 会 round 成 17ms）
    // 会让节拍系统性偏慢约 2%，越跑越落后于显示回调。
    final hz = ref.read(appSettingsProvider).valueOrDefault.frameRate.hz;
    if (hz <= 0) {
      // auto = 不限流：跟显示回调，默认按 60Hz 的相位节流。
      return Duration.microsecondsPerSecond ~/ 60;
    }
    return Duration.microsecondsPerSecond ~/ hz;
  }

  void _onPlaybackTick(Duration elapsed) {
    if (_dead) {
      return;
    }
    final cadence = _cadence;
    if (cadence == null) {
      return;
    }
    // 终端 step（finished/faulted）之后不再需要逻辑节拍；但首帧可能还没
    // 发布（启动即结束/纹理失败后的终帧重试），此时必须继续采样直到画面
    // 真正就位，否则玩家会永远停在黑屏。之后才彻底停。
    if ((state.finished || state.faulted) &&
        state.ready &&
        !_paintBarrier.active &&
        _playbackInputs.idle &&
        !_playbackReleasePending &&
        !_playbackNeedSnapshot) {
      return;
    }
    final kick = _playbackKick;
    if (!kick && !cadence.due(elapsed)) {
      return;
    }
    // 模态/影片 idle：没有排队输入、没有未发布画面、没有动画且画面已就绪时，
    // 只按 idleCadence（约 15Hz）取样一次，避免每帧空转 isolate。
    if (!kick && _playbackIsIdle) {
      final idle = _idleCadence;
      if (idle != null && !idle.due(elapsed)) {
        return;
      }
    }
    // 同一时刻只有一个请求在飞。这一拍被跳过不会丢逻辑：下一个显示回调会
    // 拿到同样的单调相位继续；kick 也留到下一拍真正能启动时再消费，
    // 免得"在飞时把 kick 吃掉"把一次点击延后到相位窗口之后。
    if (_playbackInFlight) {
      // 慢响应只记一次诊断；解锁必须等 RPC 自身完成或 bridge 关闭（reject）。
      if (!_playbackSlowLogged && _playbackFlightWatch.isRunning &&
          _playbackFlightWatch.elapsedMilliseconds >= _playbackSlowMs) {
        _playbackSlowLogged = true;
        debugPrint('[kizuna] yuris playback tick slow '
            '(${_playbackFlightWatch.elapsedMilliseconds}ms)');
      }
      return;
    }
    // 回退合成正在采样 VM 状态（Compose RPC 在飞）时，本拍不启动新的逻辑
    // tick：Go 侧 Compose 与 OpPlaybackFrame 共用逻辑锁，先推进会让合成回报
    // 新状态，画面/文字与屏障序号错拍。这里只挡一小段采样窗口，不挡解码。
    if (_presentation.composing) {
      return;
    }
    if (_playbackHold > 0 || _busy || _resolving || _pumping) {
      return;
    }
    _playbackKick = false;
    _playbackTicks++;
    _playbackInFlight = true;
    _playbackFlightWatch
      ..reset()
      ..start();
    final future = _playbackTick().catchError((Object error) {
      if (!_dead) {
        state = state.copyWith(error: '$error');
      }
    });
    _playbackFuture = future;
    unawaited(future.whenComplete(() {
      _playbackInFlight = false;
      _playbackFuture = null;
      _playbackFlightWatch.stop();
      _playbackSlowLogged = false;
    }));
  }

  Future<void> _playbackTick() async {
    final bridge = _bridge;
    if (bridge == null || _dead || state.width <= 0 || state.height <= 0) {
      return;
    }
    // 输入屏障：上一条推进输入是否已经"f143 清零 + 对应代次真的画上屏"。
    // 只有落地后才允许下一条会推进脚本的离散输入；释放已接受的按住与光标
    // 采样不受拦（否则按下/抬起对会被拆散，hover 也会被点击挡住）。
    // 每一拍 RPC 一个序号：屏障用它区分"这次点击的结果"和迟到的旧拍画面。
    final serial = _paintBarrier.nextSerial();
    final allowAdvancing = _barrierSettled();
    final PlaybackInput? input;
    if (_playbackReleasePending) {
      // 应用/焦点丢失：清引擎侧可能残留的按住。这是 releaseAll 的唯一用途。
      _playbackReleasePending = false;
      input = PlaybackInput.releaseAll(pauseMs: _playbackPauseMs);
      _playbackPauseMs = 0;
    } else {
      input = _playbackInputs.take(
          allowDiscrete: true,
        allowAdvancing: allowAdvancing,
        engineMenuOwnsPointer: _engineMenuOwnsPointer,
      );
    }

    final previousStep = _playbackStep;
    final requestSnapshot =
        _playbackNeedSnapshot || _playbackSinceSnapshot.elapsedMilliseconds >= 64;

    // 纹理准备/呈现正在进行，或上一张回退位图还没上屏：这一拍只推进逻辑，
    // 不再请求清单/合成。判据放在 VM 侧（呈现层状态 + 已绘制代次），不依赖
    // UI 异步解码的忙闲；否则会在"上一批纹理还在准备"时又拉一批新的覆盖它。
    final presenting = _presentation.active || _presentationRunning;
    // 呈现忙时仍推进逻辑，但不排新画面：否则上一批纹理还没准备完就又拉
    // 一批新的覆盖它，或本拍的画面被已占用的呈现吞掉。
    final wantDrawList = !presenting;
    final retainedSig = wantDrawList ? _presentation.publishedSig : 0;

    EnginePlaybackFrame frame;
    try {
      frame = await bridge.playbackFrame(
        action: input?.action ?? KzPlaybackInput.none,
        pointerOp: input?.pointerOp ?? 0,
        x: input?.x ?? -1,
        y: input?.y ?? -1,
        key: input?.key ?? 0,
        wheel: input?.wheel ?? 0,
        hasCursor: input?.hasCursor ?? false,
        // 只有 releaseAll 携带前台暂停时长；其它输入恒为 0，引擎时钟照常走。
        pauseMs: input?.pauseMs ?? 0,
        auto: state.auto,
        skip: state.skip,
        requestSnapshot: requestSnapshot,
        movieProgress: _movieProgress,
        previousStep: previousStep,
        requestDrawList: wantDrawList,
        transitionPSC: wantDrawList && _presentation.transitionReady,
        retainedListSig: retainedSig,
      );
    } catch (error) {
      if (!_dead) {
        state = state.copyWith(error: '$error');
      }
      // 这一拍失败时命令可能已经执行过（连接层只能报告"没拿到回包"），
      // 重发同一输入会变成双击。当前输入按已消费处理，后面的离散事件保持
      // 原顺序；服务是否还活着由后续调用暴露。
      if (input != null) {
        _playbackInputs.accepted(input);
      }
      return;
    }
    if (_dead) {
      return;
    }

    var inputAccepted = true;
    // 光标跟随不是"离散输入"：Go 不需要回 accepted，也不该因为它进入
    // "已接受未发布"的屏障，否则高频 hover 会挡住点击。
    if (input != null && !input.isCursorMove) {
      switch (input.action) {
        case KzPlaybackInput.releaseAll:
          // 清按住不看接受位，也不需要重发。
          break;
        case KzPlaybackInput.none:
          break;
        default:
          inputAccepted = frame.inputAccepted;
          if (inputAccepted) {
            _playbackInputs.accepted(input);
          } else {
            // Go 在同一次回包里已经采样过抬起沿：下一拍重发同一条即可，
            // 绝不能补发 release（会把一次按下消费两遍）。
            _playbackInputs.rejected(input);
          }
      }
    }

    // 屏障收到本拍的推进输入（Go 已接受）与 f143：序号的拍子归属就在这里。
    // 先 accept 再取本拍 f143：若本轮快速显示还没收尾，textPending 必须压住
    // 下面刚记录的代次，不能因为"已发布清单"就放行点击。
    // When the menu opens, a queued story paint may still be outstanding.
    // On exit, the first story action again waits for the returning frame.
    final menuWasOpen = _engineMenuOwnsPointer;
    _engineMenuOwnsPointer = frame.menuOwnsPointer;
    if (_engineMenuOwnsPointer) {
      _paintBarrier.clearPending();
    } else if ((input != null && inputAccepted && input.isAdvancing) ||
        menuWasOpen) {
      _paintBarrier.acceptAdvancing(serial);
    }
    // 本拍没启动呈现（上一张仍在准备）时不要把 floor 抬到本拍序号：
    // 那张呈现的 serial 更小，抬高会让它的有效帧被当成"旧拍"丢弃。
    _paintBarrier.notePresentationPending(serial, frame.textPresentationPending,
        advanceFloor: wantDrawList);

    final snap = frame.snapshot;
    if (snap != null || requestSnapshot) {
      // 不论 Go 是否附带快照，都算过了一个 64ms 的状态窗口。
      _playbackSinceSnapshot
        ..reset()
        ..start();
      _playbackNeedSnapshot = false;
    }

    _playbackStep = frame.step;
    if (state.nativeCursorHidden != frame.nativeCursorHidden) {
      state = state.copyWith(nativeCursorHidden: frame.nativeCursorHidden);
    }

    // 回包一到就启动画面准备/发布，不等它完成：纹理同步/发布可能耗时几十
    // 毫秒，不应把 RPC 的单飞标记与后续遥测同步都堵在后面。启动时 synchronously
    // 把 _presentation.active 置真，下一拍据此不排新清单。
    _startPlaybackPresentation(
      bridge: bridge,
      frame: frame,
      serial: serial,
      wantDrawList: wantDrawList,
      allowRaster: !presenting,
      input: input,
      inputAccepted: inputAccepted,
    );

    try {
      // 遥测/音频/列表同步独立于呈现结果：即便画面这一拍没定论，快照也已经
      // 被 Go 取走，必须消费掉（否则丢音频、丢对话框/影片状态）。
      if (snap != null) {
        await _sync(frame.step,
            idle: true,
            snapshot: snap,
            movie: frame.movie,
            surfaceMovies: frame.surfaceMovies,
            // 同一 step 的连续采样沿用现有选项/地图/标题列表，
            // 免掉每拍 3~5 次 isolate 往返。
            refreshLists: !state.ready || previousStep != frame.step);
      } else if (previousStep != frame.step) {
        // 理论上 Go 在 step 变化时会附带快照；没附带的极少数情况补一次同步。
        await _sync(frame.step, idle: true, refreshLists: true);
      }
    } catch (error) {
      // 遥测同步失败（例如会话被关）：本拍就此收束，不让异常跳出 tick future，
      // 否则 in-flight 标记永远清不掉、节拍停摆。
      if (!_dead) {
        state = state.copyWith(error: '$error');
      }
    }
    _reportPlayback();
  }

  /// 启动一拍画面的准备/发布，不阻塞 RPC 收尾。
  ///
  /// `presentPlayback` 在第一个 await 之前就把 `active` 置真（异步函数同步执行
  /// 到首个 await），因此后续逻辑 tick 看到 `active` 时不会重复排画面，也不会
  /// 在上一批纹理准备没完成时去拉新清单。完成时统一回填尺寸、屏障代次与重试
  /// 标志，异常写进 state。
  void _startPlaybackPresentation({
    required EngineBridge bridge,
    required EnginePlaybackFrame frame,
    required int serial,
    required bool wantDrawList,
    required bool allowRaster,
    PlaybackInput? input,
    required bool inputAccepted,
  }) {
    if (_presentationRunning) {
      return;
    }
    _presentationRunning = true;
    // 错误只在这一条派生 future 上收敛：whenComplete/catchError 各自派生一条
    // future，若分别 unawaited 会把同一次异常变成未处理异常冒到 zone。
    final future = _finishPlaybackPresentation(
      bridge: bridge,
      frame: frame,
      serial: serial,
      wantDrawList: wantDrawList,
      allowRaster: allowRaster,
      input: input,
      inputAccepted: inputAccepted,
    ).catchError((Object error) {
      if (!_dead) {
        state = state.copyWith(error: '$error');
      }
    });
    _presentationTask = future;
    unawaited(future.whenComplete(() {
      _presentationRunning = false;
      _presentationTask = null;
    }));
  }

  Future<void> _finishPlaybackPresentation({
    required EngineBridge bridge,
    required EnginePlaybackFrame frame,
    required int serial,
    required bool wantDrawList,
    required bool allowRaster,
    required PlaybackInput? input,
    required bool inputAccepted,
  }) async {
    if (_dead) {
      return;
    }
    final outcome = await _presentation.presentPlayback(
      bridge,
      state.width,
      state.height,
      frame: frame,
      requestedDrawList: wantDrawList,
      allowRaster: allowRaster,
    );
    if (_dead) {
      return;
    }
    // 画布尺寸/就绪只来自实际呈现结果（回包里没有 width/height 字段）。
    if (outcome.width != state.width || outcome.height != state.height ||
        (outcome.ready && !state.ready)) {
      state = state.copyWith(
        width: outcome.width,
        height: outcome.height,
        ready: state.ready || outcome.ready,
      );
    }
    // 本拍画面是否有定论：新清单/新位图发布、unchanged、retained 基准相符
    // 都算 complete；deferred（没请求画面/编码背压）、纹理未齐、合成未定
    // 则为假，屏障继续挡下一条推进输入。complete 时记下代次，UI 真的画到
    // 这一代后（painted ACK）下一拍才解除。
    _paintBarrier.noteOutcome(serial, outcome.generation,
        complete: outcome.complete);
    // 看门狗：被接受的推进输入迟迟等不到画面定论时，宁可放过这一次点击，
    // 也不能永久扣住输入队列。只在"确实有推进输入在等"时计数，纯动画拍
    // 不会触发。
    if (_paintBarrier.active &&
        !_paintBarrier.settle(frameBus.paintedGeneration)) {
      _barrierIncompleteTicks++;
      if (_barrierIncompleteTicks >= _barrierWatchdogTicks) {
        _barrierIncompleteTicks = 0;
        _paintBarrier.clearPending();
        _playbackNeedSnapshot = true;
        _playbackKick = true;
      }
    } else {
      _barrierIncompleteTicks = 0;
    }
    if (!outcome.complete && input != null && inputAccepted &&
        input.isAdvancing) {
      // 画面还没落地，但输入已被接受：下一拍必须继续取样补发布，
      // 不能让 idle cadence 把它降到 15Hz。
      _playbackNeedSnapshot = true;
      _playbackKick = true;
    }
    // 终端 step 之后不会再有可推进的输入：屏障在此收尾，避免为了等一张
    // 永远不会再来的 painted ACK 让 ticker 空转。
    if (frame.step == EngineStep.finished ||
        frame.step == EngineStep.faulted) {
      _paintBarrier.clear();
    }
    // 呈现需要重试（纹理未齐/基准过期/回退合成待种子帧）：下一拍必须再请求。
    if (outcome.retry) {
      _playbackNeedSnapshot = true;
      _playbackKick = true;
    }
  }

  void _reportPlayback() {
    // 每 10 秒打一行基线，便于真机对照 engine.log 的采样节奏。
    if (_playbackTicks % 600 != 0) {
      return;
    }
    debugPrint('[kizuna] yuris playback ticks=$_playbackTicks '
        'sig=${_presentation.publishedSig} step=${_playbackStep.name}');
  }

  /// 影片路径比较：引擎可能给出绝对路径或游戏内的相对名，同一个文件不应被
  /// 当成两部影片重复触发。大小写不敏感（Windows 盘/资源包里的名字大小写不一致）。
  static bool _sameMoviePath(String left, String right) =>
      left.toLowerCase() == right.toLowerCase();

  /// 两个 [PlayerState] 在"会惊动订阅者的字段"上是否完全一致。
  ///
  /// 列表按元素逐项比对（record 的 == 是结构性的）；error 是瞬时提示，不回写就不算变化。
  static bool _sameState(PlayerState a, PlayerState b) {
    if (identical(a, b)) {
      return true;
    }
    return a.speaker == b.speaker &&
        a.text == b.text &&
        listEquals(a.choices, b.choices) &&
        listEquals(a.selectItems, b.selectItems) &&
        mapEquals(a.selectFrames, b.selectFrames) &&
        listEquals(a.mapButtons, b.mapButtons) &&
        a.mapMask == b.mapMask &&
        a.width == b.width &&
        a.height == b.height &&
        a.messageWindowVisible == b.messageWindowVisible &&
        a.engineMessageWindow == b.engineMessageWindow &&
        a.awaitingName == b.awaitingName &&
        a.promptIsYesNo == b.promptIsYesNo &&
        a.enginePrompt == b.enginePrompt &&
        a.hostDialog?.serial == b.hostDialog?.serial &&
        a.promptMaxLength == b.promptMaxLength &&
        a.promptEdit == b.promptEdit &&
        a.namePrompt == b.namePrompt &&
        a.replayActive == b.replayActive &&
        a.backlogActive == b.backlogActive &&
        a.isAnimating == b.isAnimating &&
        listEquals(a.titleMenu, b.titleMenu) &&
        a.moviePath == b.moviePath &&
        a.movieSerial == b.movieSerial &&
        a.movieX == b.movieX &&
        a.movieY == b.movieY &&
        a.movieW == b.movieW &&
        a.movieH == b.movieH &&
        a.movieKeySkip == b.movieKeySkip &&
        a.moviePicH == b.moviePicH &&
        a.movieCodedH == b.movieCodedH &&
        a.engineTextRuns == b.engineTextRuns &&
        listEquals(a.surfaceMovies, b.surfaceMovies) &&
        a.movieAudioGain == b.movieAudioGain &&
        a.movieStartMs == b.movieStartMs &&
        a.moviePaused == b.moviePaused &&
        a.movieLoop == b.movieLoop &&
        a.hostRequest == b.hostRequest &&
        a.hostRequestSerial == b.hostRequestSerial &&
        a.auto == b.auto &&
        a.skip == b.skip &&
        a.autoWait == b.autoWait &&
        a.ready == b.ready &&
        a.finished == b.finished &&
        a.faulted == b.faulted &&
        a.faultReason == b.faultReason &&
        a.error == b.error &&
        a.nativeEngineUnavailable == b.nativeEngineUnavailable;
  }

  int _clampWait(int value) {
    // 0/帧等待必须在下一个 tick 恢复：最小值 40ms 会跨两个 33ms tick，
    // 把 60fps 的游戏直接拖成约 15fps（WAIT FRAME=1 的文字/过渡被拉长到 1–2 秒）。
    // 规格里的"帧等待"（StepWait 且 WaitMs==0，宿主 pump 一次 = 一游戏帧）也走这条下限：16ms。
    if (value < 16) {
      return 16;
    }
    if (value > 8000) {
      return 8000;
    }
    return value;
  }

  int _delayFor(EngineStep step) {
    if (step == EngineStep.awaitInput) {
      if (state.skip) return 16;
      // LINK includes the reveal and speech wait in its own clock.
      // Other editions leave waitMs at zero for the host default.
      if (_kaguya && _waitMs > 0) return _waitMs;
      return _autoDelayMs(state.text);
    }
    // StepWait：_waitMs==0 是"帧等待"，_clampWait 会归一到 16ms —— 每个 16ms tick 武装一次
    // advance，正好一个游戏帧（见 _clampWait 注释）。
    return state.skip ? 16 : _clampWait(_waitMs);
  }

  int _centerX() {
    return state.width > 0 ? state.width ~/ 2 : -1;
  }

  int _centerY() {
    return state.height > 0 ? state.height ~/ 2 : -1;
  }

  int _autoDelayMs(String text) {
    // autoWait 是引擎设置值 +1；0 表示该作品没有オート速度设置
    // （非 Bishop 引擎的 State 不填这个字段），退回旧的文本长度公式。
    if (state.autoWait <= 0) {
      var seconds = 0.9 + text.length * 0.08;
      if (seconds < 0.9) {
        seconds = 0.9;
      }
      if (seconds > 6.0) {
        seconds = 6.0;
      }
      return (seconds * 1000).round();
    }
    // 原版「オート再生速度」是 10 档；引擎设置里存 0..100，越大越快。
    // 不要再用固定公式：那样玩家调了滑块完全没效果。这里把 0..100 线性
    // 映射到"基础停顿 2600..400ms + 每字 8..2ms"，并给整句留出朗读时间。
    final speed = (state.autoWait - 1).clamp(0, 100);
    final base = 2600 - speed * 22.0;
    final perChar = 8.0 - speed * 0.06;
    final ms = (base + text.length * perChar).round();
    return ms.clamp(300, 6000).toInt();
  }

  // 外字图像解码：资产名 → 已解码 ui.Image。
  //
  // 为什么放在 notifier 而不是 UI 层：读资产要经 bridge 跨 isolate，而 bridge
  // 只有播放会话持有。解码本身是一次 PNG/BMP 解码 + ui.Image 创建，调用方
  // （FrameView）会按资产名缓存结果，所以这里不做缓存、也不并发去重。
  //
  // 失败返回 null：外字缺资产时宁可少画一个字符，也不要把异常抛进绘制回调
  // （CustomPainter 里抛异常会让整帧黑掉）。
  Future<ui.Image?> loadGlyphImage(String asset) async {
  final bridge = _bridge;
  if (bridge == null || _dead) {
  return null;
  }
  try {
  final size = await bridge.assetSize(asset);
  if (size <= 0) {
  return null;
  }
  final bytes = Uint8List(size);
  final written = await bridge.readAsset(asset, bytes);
  if (written <= 0) {
  return null;
  }
  final payload = written < size ? Uint8List.sublistView(bytes, 0, written) : bytes;
  // 复用帧解码同一条路径（PNG/JPEG/BMP 由 Flutter 的 image codec 处理），
  // 尺寸交给解码器自己读，不在这里假设。
  return await decodeFlutterImage(payload);
  } catch (_) {
  return null;
  }
  }
}

final playerProvider =
    NotifierProvider.autoDispose<PlayerNotifier, PlayerState>(
        PlayerNotifier.new);
