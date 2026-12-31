/// 播放通道的纯调度件：显示节拍、离散输入队列、输入可见性屏障。
///
/// 这些类型不依赖 Flutter、bridge 或玩家状态，方便单元测试直接驱动；播放页的
/// ViewModel（`player_notifier.dart`）只负责把它们串起来。语义刻意保持与
/// YU-RIS 的参考实现一致：
///
///   - 节拍按整数微秒的单调相位推进，落后时合并为一拍，不补发；
///   - 离散输入一次只交一条，按到达顺序，Go 拒绝时原对象重试，绝不补发；
///   - 一次点击（tap/advance/key/wheel/rightClick，以及会触发按钮的**新按下**）
///     的可见结果必须真的上屏后，才允许下一条会推进脚本的离散输入；
///   - 光标移动与"释放已接受的按住"不受该屏障限制，避免 hover 挡点击、
///     避免按下/抬起对被拆散。
library;

import 'dart:collection';

import '../../core/bridge/protocol_consts.dart';

/// 按整数微秒周期推进的显示相位。
///
/// 不以 `Duration` 的毫秒精度为准：60Hz 的 1000/60 会 round 成 17ms，节拍
/// 会系统性偏慢约 2%。首拍立即发出（进游戏第一帧不必等一个间隔）。
class PlaybackCadence {
  PlaybackCadence({required this.intervalUs}) : assert(intervalUs > 0);

  final int intervalUs;
  Duration _nextDue = Duration.zero;
  bool _started = false;

  bool due(Duration elapsed) {
    if (!_started) {
      _started = true;
      _nextDue = elapsed + Duration(microseconds: intervalUs);
      return true;
    }
    if (elapsed < _nextDue) {
      return false;
    }
    // 落后很多个周期（卡顿/后台回来）时只补一拍：一次回调提交一次请求，
    // 把积压的相位一次追平，而不是连发一串。
    final behind = (elapsed - _nextDue).inMicroseconds;
    final intervals = behind ~/ intervalUs + 1;
    _nextDue += Duration(microseconds: intervalUs * intervals);
    return true;
  }
}

/// 一条要交给 [EngineBridge.playbackFrame] 的输入。
///
/// [pauseMs] 只随 [PlaybackInput.releaseAll] 使用：宿主从后台/失焦回来时，
/// 把前台暂停的单调时长交给 Go，让引擎时钟跳过这一段（其它输入恒为 0）。
class PlaybackInput {
  final int action;
  final int pointerOp;
  final int x;
  final int y;
  final int key;
  final int wheel;
  final bool hasCursor;

  /// 前台暂停时长（毫秒），仅 releaseAll 携带；0 表示没有暂停时钟可用。
  final int pauseMs;

  const PlaybackInput({
    required this.action,
    this.pointerOp = 0,
    this.x = -1,
    this.y = -1,
    this.key = 0,
    this.wheel = 0,
    this.hasCursor = false,
    this.pauseMs = 0,
  });

  factory PlaybackInput.pointer(int op, int x, int y) => PlaybackInput(
        action: KzPlaybackInput.pointer,
        pointerOp: op,
        x: x,
        y: y,
        hasCursor: true,
      );

  factory PlaybackInput.keyEvent(int code) =>
      PlaybackInput(action: KzPlaybackInput.key, key: code);

  factory PlaybackInput.wheelEvent(int delta, {int x = -1, int y = -1}) =>
      PlaybackInput(
        action: KzPlaybackInput.wheel,
        wheel: delta,
        x: x,
        y: y,
        hasCursor: x >= 0 && y >= 0,
      );

  factory PlaybackInput.advance() =>
      const PlaybackInput(action: KzPlaybackInput.advance);

  /// 应用/焦点丢失后清掉引擎侧残留的按住；[pauseMs] 可携带前台暂停时长。
  factory PlaybackInput.releaseAll({int pauseMs = 0}) =>
      PlaybackInput(action: KzPlaybackInput.releaseAll, pauseMs: pauseMs);

  /// 只更新引擎侧光标位置的事件：可以合并，且不需要 Go 回 accepted。
  bool get isCursorMove =>
      action == KzPlaybackInput.pointer &&
      (pointerOp == KzPointer.move || pointerOp == KzPointer.drag);

  /// 会推进脚本 / 改变可见界面的离散输入。
  ///
  /// `press` 也算：按下沿可能命中引擎自绘的按钮或打开菜单，和 tap 一样需要
  /// "结果真的上屏"才能放行下一次推进。`release` 不在此列——它只负责抬起一个
  /// 已被引擎采样的按住，必须能越过屏障（[PlaybackInputQueue.take] 的
  /// `releasesAcceptedHold` 规则）。
  bool get isAdvancing {
    if (action == KzPlaybackInput.advance ||
        action == KzPlaybackInput.key ||
        action == KzPlaybackInput.wheel) {
      return true;
    }
    if (action != KzPlaybackInput.pointer) {
      return false;
    }
    return pointerOp == KzPointer.tap ||
        pointerOp == KzPointer.press ||
        pointerOp == KzPointer.rightClick;
  }

  /// 抬起沿：只释放已经接受的按住，不推进脚本。
  bool get isRelease =>
      action == KzPlaybackInput.pointer &&
      (pointerOp == KzPointer.release || pointerOp == KzPointer.cancelPress);

  /// 会更新引擎侧光标的**新按下**：按下沿同样命中按钮，必须先过可见屏障。
  bool get isCursorSample =>
      action == KzPlaybackInput.pointer && hasCursor;
}

/// 播放通道的输入队列。
///
/// [take] 只拿一条离散输入；Go 拒绝（`inputAccepted` 为假）时保留它，下一次
/// 显示回调重发同一条。拒绝不等于需要补发 release：Go 在同一次回包里已经
/// 采样过 release/抬起沿，宿主再发 releaseAll 会把一次按下消费两遍。
///
/// 屏障有两个独立维度：
///   - `allowDiscrete`：完全不允许新的离散输入（只允许合并后的光标样本）；
///   - `allowAdvancing`：允许"不推进脚本"的离散输入（抬起/光标）通过，
///     会推进的（tap/新按下/按键/滚轮/advance）继续排队。
///
/// 只有 [take] 被允许返回、且确实被 Go 接受后，队列才出队（`accepted`）；
/// 被接受的原始输入永不重放。
class PlaybackInputQueue {
  final Queue<PlaybackInput> _discrete = Queue<PlaybackInput>();
  PlaybackInput? _cursor;
  PlaybackInput? _pending;
  // 引擎侧是否真的存在"已被接受、还没抬起"的按住。只有这种抬起才能越过
  // 屏障插队；否则会把一个尚未被采样的按下/抬起对拆散。
  bool _acceptedHold = false;

  bool get hasAcceptedHold => _acceptedHold;

  void enqueue(PlaybackInput input) {
    if (input.isCursorMove) {
      _cursor = input;
      return;
    }
    // 离散事件自带坐标时，之前合并下来的光标样本可能比这个事件更早；
    // 不能让它排在点击之后覆盖掉命中位置。
    if (input.hasCursor) {
      _cursor = null;
    }
    _discrete.add(input);
  }

  /// 应用/焦点丢失：丢弃所有还没确认的事件（含 Go 已拒绝、等待重发的那条）。
  /// 队列里没有"已接受但未确认"的输入——接受即出队，所以这里清空就是清干净。
  void dropDiscrete() {
    _discrete.clear();
    _cursor = null;
    _pending = null;
    _acceptedHold = false;
  }

  /// 队列里是否还有任何待发事件（离散或光标）。
  bool get idle => _discrete.isEmpty && _cursor == null && _pending == null;

  /// 取一条输入。
  ///
  /// 关键规则（修 bug）：`allowDiscrete: false` 时**绝不返回** `_pending`
  /// （它是等待重发的离散输入，重发会越过屏障），只返回合并后的光标样本。
  PlaybackInput? take({
    required bool allowDiscrete,
    bool allowAdvancing = true,
    bool engineMenuOwnsPointer = false,
  }) {
    // Menus may be static or keep requesting DISP. Their pointer stream
    // must continue even while a story frame awaits a painted ACK.
    bool canSend(PlaybackInput event) =>
        allowAdvancing ||
        !event.isAdvancing ||
        (engineMenuOwnsPointer && event.action == KzPlaybackInput.pointer);
    if (!allowDiscrete) {
      return _takeCursor();
    }
    final pending = _pending;
    if (pending != null) {
      if (!canSend(pending)) {
        // 已拒绝、等待重发的推进输入也必须继续挡住；但已接受的按住要能抬起。
        return _takeReleaseOfAcceptedHold() ?? _takeCursor();
      }
      return pending;
    }
    if (!allowAdvancing) {
      final release = _takeReleaseOfAcceptedHold();
      if (release != null) {
        return release;
      }
    }
    if (_discrete.isNotEmpty) {
      final head = _discrete.first;
      if (!canSend(head)) {
        return _takeCursor();
      }
      _pending = _discrete.removeFirst();
      return _pending;
    }
    return _takeCursor();
  }

  PlaybackInput? _takeCursor() {
    final cursor = _cursor;
    _cursor = null;
    return cursor;
  }

  /// 抬起一个**已被接受**的按住，可以越过推进屏障；返回 null 表示队列里
  /// 没有这样的抬起（此时按下/抬起对保持原顺序，不会拆散）。
  ///
  PlaybackInput? _takeReleaseOfAcceptedHold() {
    if (!_acceptedHold) {
      return null;
    }
    PlaybackInput? release;
    for (final candidate in _discrete) {
      // Do not steal the release that belongs to a later press.
      if (candidate.action == KzPlaybackInput.pointer &&
          candidate.pointerOp == KzPointer.press) {
        break;
      }
      if (candidate.isRelease) {
        release = candidate;
        break;
      }
    }
    if (release != null) {
      _discrete.remove(release);
    }
    return release;
  }

  void accepted(PlaybackInput input) {
    if (identical(_pending, input)) {
      _pending = null;
    }
    if (input.action != KzPlaybackInput.pointer) {
      return;
    }
    // 引擎侧按住状态只由 press/release 改变：tap/rightClick 是原子点击，
    // 不留下按住；move/drag 不改变按住。
    if (input.pointerOp == KzPointer.press) {
      _acceptedHold = true;
    } else if (input.isRelease) {
      _acceptedHold = false;
    }
  }

  void rejected(PlaybackInput input) {
    // 只有当前等待重发的那条能被拒绝；别的对象（例如应用切走时已丢弃）
    // 不能被重新塞回队列。Go 会在下一次回调重新采样，保留原对象即可。
    if (identical(_pending, input)) {
      return;
    }
  }
}

/// 输入可见性屏障。
///
/// 一次会推进脚本的输入被 Go 接受后，下一条推进输入必须等它的**结果帧真的
/// 画到屏幕上**。两条判据缺一不可：
///
///   1. Go 的 `textPresentationPending`（f143）为假：快速显示请求的收尾帧
///      已经由 VM 真正绘制（不能只凭"点击被接受"）；
///   2. 该拍呈现结果对应的 [FrameBus] 代次已被 UI 绘制确认（painted 信号），
///      不是只发布（publish）了 [FrameData]。
///
/// 只有本屏障相关的拍才会更新目标代次；无关的动画/空 tick 不会解除别的点击
/// 的等待。Go 报告某拍"画面无变化"（unchanged/retained 且确认有效）时，若当前
/// 代次已经画过，则立即满足——否则菜单背景、终帧之类视觉不变的画面会永久
/// 挡住输入。
class PlaybackPaintBarrier {
  int _serial = 0;
  bool _active = false;
  bool _textPending = false;
  bool _awaitingOutcome = false;
  int _floorSerial = 0;
  int _requiredGeneration = 0;
  // 上一次合并的 f143 值。只有 true→false 的跨越才允许抬高目标拍序号：
  // 之后每拍的空回包也报告 false，若每次都抬 floor，等待中的有效呈现结果
  // 会被不断推后（饿死），点击永远放不出去。
  bool _reportedPending = false;
  // 是否已经捕获到这次点击的结果帧。只认第一条 complete 的结果：后续每拍的
  // 新画面不能不断把目标代次后移，否则连续动画期间 painted 永远追不上最新
  // 目标，点击会被饿死。
  bool _haveOutcome = false;

  bool get active => _active;
  bool get textPending => _textPending;
  bool get awaitingOutcome => _awaitingOutcome;

  /// 单调的请求序号：每一拍 RPC 一个，屏障用它拒绝"旧拍"的迟到呈现结果。
  int nextSerial() => ++_serial;

  /// 一条推进输入在序号 [serial] 的拍子上被 Go 接受。
  ///
  /// 同时清掉上一轮的 textPending：Go 会在本次回包里重新报告 f143，旧的完成
  /// 等待不能泄漏到新点击上。
  void acceptAdvancing(int serial) {
    _active = true;
    _awaitingOutcome = true;
    _textPending = false;
    _reportedPending = false;
    _haveOutcome = false;
    _floorSerial = serial;
    _requiredGeneration = 0;
  }

  /// 合并 Go 的 f143。
  ///
  /// 为真时锁定"还不能放行"：即使本拍已经发布了清单，那只是快速显示请求被
  /// 接受，收尾字形尚未绘制。
  ///
  /// 为假时只有**从 true 跨到 false** 才把目标拍序号抬到本拍（收尾结果可能
  /// 出现在本拍或之后的拍）。若本拍与上一拍都是 false（空节拍回复），绝不
  /// 抬高 floor：否则已经在等 painted ACK 的那张有效呈现会被每拍推后，
  /// 永远落在 floor 之前而被丢弃。
  /// [advanceFloor] 为假时只更新 f143 锁与跨越状态，不把目标拍序号抬到
  /// [serial]。用于"本拍没有启动呈现、上一张呈现还在准备"的 tick：它报告的
  /// f143 会把已发布但尚未确认的那张呈现（serial 更小）挡在 floor 之前，
  /// 导致那张有效帧永远无法回填。
  void notePresentationPending(int serial, bool pending,
      {bool advanceFloor = true}) {
    if (pending) {
      _active = true;
      _textPending = true;
      _reportedPending = true;
      // 新一轮快速显示收尾即将到来：之前捕获的结果帧不再是最终画面。
      _haveOutcome = false;
      if (advanceFloor && serial > _floorSerial) {
        _floorSerial = serial;
      }
      _requiredGeneration = 0;
      return;
    }
    final wasPending = _reportedPending;
    _reportedPending = false;
    _textPending = false;
    if (wasPending && advanceFloor && serial > _floorSerial) {
      _floorSerial = serial;
    }
  }

  /// 某一拍的呈现结果。
  ///
  /// 只在 [complete]（画面有定论：新清单/新位图已发布、unchanged、或 retained
  /// 基准相符）且本拍不早于目标拍时记录 [generation]。纹理未齐、deferred、
  /// 回退合成排队中的拍 complete 为假，不能作为点击的结果帧。
  void noteOutcome(int serial, int generation, {required bool complete}) {
    if (!_active || !complete || generation <= 0 || _textPending) {
      return;
    }
    if (serial < _floorSerial) {
      // 旧拍的迟到结果：不能把更早的画面当成这次点击的结果。
      return;
    }
    if (_haveOutcome) {
      // 已经捕获到结果帧：后续 tick 的新画面不移动目标，避免动画期间
      // painted 永远追不上最新代次而饿死输入。
      return;
    }
    _haveOutcome = true;
    _requiredGeneration = generation;
    _awaitingOutcome = false;
  }

  /// UI 已绘制到 [paintedGeneration] 时调用；满足返回 true 并解除屏障。
  bool settle(int paintedGeneration) {
    if (!_active) {
      return true;
    }
    if (_textPending || _awaitingOutcome) {
      return false;
    }
    if (_requiredGeneration <= 0 || paintedGeneration < _requiredGeneration) {
      return false;
    }
    clearPending();
    return true;
  }

  /// 终端/暂停/退出：不再等待任何画面，也不保留与已结束会话关联的序号。
  void clear() {
    _active = false;
    _textPending = false;
    _awaitingOutcome = false;
    _reportedPending = false;
    _haveOutcome = false;
    _floorSerial = _serial;
    _requiredGeneration = 0;
  }

  /// 只清屏障状态但保留序号（settle 成功后调用）。
  void clearPending() {
    _active = false;
    _textPending = false;
    _awaitingOutcome = false;
    _reportedPending = false;
    _haveOutcome = false;
    _requiredGeneration = 0;
  }
}
