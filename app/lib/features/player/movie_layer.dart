import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:fvp/fvp.dart' show FVPControllerExtensions;
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
// 用官方 video_player 的控制器接口，只把"平台实现"换成 fvp：
// 这样播放控制（initialize/play/dispose）走成熟实现，
// 解码器换成 libmdk 以支持 MPEG-1。
import 'package:video_player/video_player.dart';

import 'player_notifier.dart';

/// 影片播放层。
///
/// krkr 作品用 `op.mpg` / `staffroll.mpg` 这类 MPEG-1 Program Stream 做 OP 与片尾。
/// Flutter 官方 `video_player` 在 Android 上走 MediaCodec，对 MPEG-1 支持残缺，
/// 很多机型直接黑屏；这里改用 fvp（libmdk + ffmpeg 系解码器），
/// 它能稳定解 MPEG-1，也不需要额外转码游戏资源。
///
/// 生命周期要点：影片期间引擎停在 awaitMovie 等 `movieDone`。所以这里的每一条
/// 退出路径（正常播完 / 解码失败 / 超时 / 玩家跳过 / widget 提前 dispose）都
/// 必须且只能回调一次 [PlayerNotifier.finishMovie]，否则脚本要么永久卡死，
/// 要么被重复推进两句。
class MovieLayer extends StatefulWidget {
  final String path;

  /// 引擎给的影片序号：回调 movieDone 时带回去，上一次影片的迟到回调不会
  /// 被当成当前影片播完（详见 PlayerNotifier.finishMovie）。
  final int serial;

  /// 音轨增益（0..1），引擎的 audioVolume（KAG 的 `@movie volume=`）。
  /// 只对播放器的音频轨生效，画面不受影响。
  final double audioGain;
  final int startMs;
  final bool paused;
  final bool loop;
  final bool surfaceFrames;
  final bool limitSurfaceSize;

  /// Siglus global MOV rect in engine coordinates (w/h <= 0 = legacy
  /// fullscreen-centred), plus the engine canvas size to map it with.
  final int movieX;
  final int movieY;
  final int movieW;
  final int movieH;
  final int engineW;
  final int engineH;

  /// Whether a tap may skip (Siglus PLAY_WAIT_KEY). Legacy movies keep the
  /// old always-visible button (see build).
  final bool keySkip;

  /// OMV picture/coded heights: codedH > picH means the bottom alpha strip
  /// (codedH - picH rows) must be cropped off.
  final int picH;
  final int codedH;

  final PlayerNotifier notifier;

  const MovieLayer({
    super.key,
    required this.path,
    required this.serial,
    required this.audioGain,
    required this.notifier,
    this.startMs = 0,
    this.paused = false,
    this.loop = false,
    this.surfaceFrames = false,
    this.limitSurfaceSize = false,
    this.movieX = 0,
    this.movieY = 0,
    this.movieW = 0,
    this.movieH = 0,
    this.engineW = 0,
    this.engineH = 0,
    this.keySkip = true,
    this.picH = 0,
    this.codedH = 0,
  });

  @override
  State<MovieLayer> createState() => _MovieLayerState();
}

class _MovieLayerState extends State<MovieLayer> {
  // 212MB 的 op.mpg 在低端机上探测容器可能要十几秒；超过这个时间就当作
  // 打不开，让脚本继续，避免玩家永远停在黑屏。正常文件通常 1s 内完成。
  static const Duration _initializeTimeout = Duration(seconds: 20);
  // 解码失败时不要立刻收场：先让错误在屏幕上停留一会儿，
  // 玩家（和我们排查问题的人）才看得到究竟为什么播不出来。
  static const Duration _errorHold = Duration(milliseconds: 2500);
  // completed 事件在个别设备/文件上会丢（最后一帧被丢弃时尤其常见），
  // 用位置兜底：离结尾 60ms 内才视为播完（原 400ms 会提前切掉片尾帧/音频）。
  static const Duration _completionSlack = Duration(milliseconds: 60);
  // 播放中看门狗：position 长时间不动（解码线程僵死、Surface 丢失）时也要收场，
  // 否则引擎会一直等一个不会来的 movieDone。
  static const Duration _stallTimeout = Duration(seconds: 8);

  VideoPlayerController? _controller;
  bool _finished = false;
  bool _disposed = false;
  bool _configured = false;
  Timer? _frameTimer;
  bool _capturing = false;
  Duration? _capturedPosition;
  int _capturedLoops = 0;
  String? _error;
  Duration _lastPosition = Duration.zero;
  Duration _reportedPosition = Duration.zero;
  int _loopCount = 0;
  DateTime _lastProgressAt = DateTime.now();

  @override
  void initState() {
    super.initState();
    unawaited(_play());
  }

  Future<void> _play() async {
    final path = widget.path;
    VideoPlayerController? controller;
    try {
      debugPrint('movie: opening $path (serial ${widget.serial})');
      controller = VideoPlayerController.file(
        File(path),
        // Movie audio must not duck other audio (and must not be ducked
        // exclusively): mixWithOthers is always on for movie playback.
        videoPlayerOptions: VideoPlayerOptions(mixWithOthers: true),
      );
      _controller = controller;
      await controller.initialize().timeout(_initializeTimeout);
      if (_disposed || _finished) {
        // dispose()（或 _finish）可能已经把控制器摘走并释放了：只有还挂在
        // _controller 上时才由这里释放，避免二次 dispose。
        if (identical(_controller, controller)) {
          _controller = null;
          await controller.dispose();
        }
        return;
      }
      final value = controller.value;
      if (value.hasError) {
        throw StateError(value.errorDescription ?? 'unknown video error');
      }
      // 音轨增益必须在 play 之前设：先出声再改音量会有一个满音量的起手，
      // 而片子往往一开场就是音乐。fvp 之后改 setVolume 也生效，
      // 但这里一次到位更稳。
      await controller.setVolume(widget.audioGain.clamp(0.0, 1.0).toDouble());
      await controller.setLooping(widget.loop);
      if (widget.startMs > 0) {
        final start = Duration(milliseconds: widget.startMs);
        await controller.seekTo(start > value.duration ? value.duration : start);
      }
      if (_disposed || _finished) {
        return;
      }
      _configured = true;
      _reportedPosition = controller.value.position;
      controller.addListener(_onStateChanged);
      widget.notifier.noteMovieProgress(widget.serial, _reportedPosition, 0);
      if (!widget.paused) {
        await controller.play();
      }
      _lastProgressAt = DateTime.now();
      debugPrint(
        'movie: playing ${value.size.width.toInt()}x${value.size.height.toInt()} '
        'duration=${value.duration}',
      );
      if (mounted) {
        setState(() {});
      }
      if (widget.surfaceFrames) {
        _frameTimer = Timer.periodic(
          const Duration(milliseconds: 33),
          (_) => unawaited(_captureFrame()),
        );
        unawaited(_captureFrame());
      }
      _startWatchdog();
    } catch (error) {
      debugPrint('movie: failed to play $path: $error');
      if (_finished) {
        return;
      }
      // 初始化失败的控制器可能已半初始化：显式释放，避免解码器/文件句柄泄漏。
      // 同时把 _controller 摘掉，否则后面的 _finish 会再 dispose 同一个控制器。
      if (identical(_controller, controller)) {
        _controller = null;
      }
      if (controller != null) {
        try {
          await controller.dispose();
        } catch (_) {}
      }
      if (_disposed) {
        await _finish();
        return;
      }
      if (mounted) {
        setState(() {
          _error = '$error';
        });
      }
      if (!widget.surfaceFrames) {
        await Future<void>.delayed(_errorHold);
      }
      await _finish();
    }
  }

  // FVP supplies tightly packed RGBA. Allow just one readback in flight;
  // slow decoders drop intermediate frames instead of filling a queue.
  Future<void> _captureFrame() async {
    final controller = _controller;
    if (controller == null || _capturing || _disposed || _finished) {
      return;
    }
    _capturing = true;
    try {
      final position = await controller.position ?? controller.value.position;
      if (position == _capturedPosition) {
        return;
      }
      final previous = _capturedPosition;
      final loops = _capturedLoops + (widget.loop && previous != null && position < previous ? 1 : 0);
      final size = controller.value.size;
      final sourceWidth = size.width.round();
      final sourceHeight = size.height.round();
      if (sourceWidth <= 0 || sourceHeight <= 0) {
        return;
      }
      // Global composed movies know their on-screen extent. Downsample at
      // readback when the decoder is larger instead of transferring a 4K frame.
      final maxWidth = widget.movieW > 0 ? widget.movieW : widget.engineW;
      final maxHeight = widget.movieH > 0 ? widget.movieH : widget.engineH;
      final width = widget.limitSurfaceSize && maxWidth > 0
          ? sourceWidth.clamp(1, maxWidth).toInt()
          : sourceWidth;
      final height = widget.limitSurfaceSize && maxHeight > 0
          ? sourceHeight.clamp(1, maxHeight).toInt()
          : sourceHeight;
      if (width <= 0 || height <= 0 || width > 4096 || height > 4096) {
        return;
      }
      final pixels = await controller.snapshot(width: width, height: height)
          .timeout(const Duration(seconds: 2));
      if (_disposed || _finished || pixels == null || pixels.length != width * height * 4) {
        return;
      }
      if (await widget.notifier.submitMoviePixels(
        serial: widget.serial,
        positionMs: position.inMilliseconds,
        loops: loops,
        width: width,
        height: height,
        rgba: pixels,
      )) {
        _capturedPosition = position;
        _capturedLoops = loops;
      }
    } catch (error) {
      if (!_disposed && !_finished) {
        debugPrint('movie: surface readback failed: $error');
        unawaited(_finish());
      }
    } finally {
      _capturing = false;
    }
  }

  Future<void> _notifyFinished() => widget.surfaceFrames
      ? widget.notifier.finishSurfaceMovie(widget.serial)
      : widget.notifier.finishMovie(serial: widget.serial);

  /// 位置长时间不前进就收场。正常播放时 position 每帧都在变；僵死时它停在
  /// 某一帧不动，脚本会永远等下去。
  void _startWatchdog() {
    Timer.periodic(const Duration(seconds: 2), (timer) {
      if (_finished || _disposed) {
        timer.cancel();
        return;
      }
      final controller = _controller;
      if (controller == null) {
        timer.cancel();
        return;
      }
      if (widget.paused) {
        _lastProgressAt = DateTime.now();
        return;
      }
      final position = controller.value.position;
      if (position != _lastPosition) {
        _lastPosition = position;
        _lastProgressAt = DateTime.now();
        return;
      }
      if (DateTime.now().difference(_lastProgressAt) > _stallTimeout) {
        debugPrint('movie: playback stalled at $position, finishing');
        timer.cancel();
        unawaited(_finish());
      }
    });
  }

  void _onStateChanged() {
    final controller = _controller;
    if (controller == null || _finished) {
      return;
    }
    final value = controller.value;
    if (value.hasError) {
      debugPrint('movie: playback error ${value.errorDescription}');
      unawaited(_finish());
      return;
    }
    final position = value.position;
    if (position != _reportedPosition) {
      if (widget.loop && position < _reportedPosition) {
        _loopCount++;
      }
      _reportedPosition = position;
      widget.notifier.noteMovieProgress(widget.serial, position, _loopCount);
    }
    if (widget.loop || widget.paused) {
      return;
    }
    if (value.isCompleted) {
      unawaited(_finish());
      return;
    }
    if (!widget.surfaceFrames && value.duration > Duration.zero &&
        value.position >= value.duration - _completionSlack) {
      unawaited(_finish());
    }
  }

  /// Skip button: send the engine tap BEFORE movieDone so Go records skip
  /// result 1 (a bare movieDone reads as "played to the end"). The notifier
  /// serialises tap -> movieDone on one queue. [dispose] finishing without
  /// this tap is a teardown, not a skip, so it stays tap-free.
  Future<void> _skip() async {
    if (_finished) {
      return;
    }
    final cx = widget.movieW > 0
        ? widget.movieX + widget.movieW ~/ 2
        : (widget.engineW > 0 ? widget.engineW ~/ 2 : -1);
    final cy = widget.movieH > 0
        ? widget.movieY + widget.movieH ~/ 2
        : (widget.engineH > 0 ? widget.engineH ~/ 2 : -1);
    if (cx >= 0 && cy >= 0) {
      try {
        await widget.notifier.tapMovieSkip(cx, cy);
      } catch (_) {}
    }
    await _finish();
  }

  /// 结束播放并只回调一次。
  ///
  /// 四条路径会走到这里（正常播完 / 解码失败 / 播放僵死 / 玩家点跳过），
  /// 而引擎的 `movieDone` 会推进脚本，重复调用会让剧情跳两句，
  /// 所以用 _finished 做幂等保护。
  Future<void> _finish() async {
    if (_finished) {
      return;
    }
    _finished = true;
    _frameTimer?.cancel();
    final controller = _controller;
    _controller = null;
    if (controller != null) {
      controller.removeListener(_onStateChanged);
      try {
        await controller.pause();
      } catch (_) {}
      try {
        await controller.dispose();
      } catch (_) {}
    }
    // 带序号：如果这一部影片已经不是当前影片（换片/退出），notifier 会忽略它。
    try {
      await _notifyFinished();
    } catch (error) {
      // movieDone 的 RPC 失败（引擎已关）不能把异常抛回 ticker/监听器：
      // 这时覆盖层已经拆掉、脚本也不可能再推进，报错只会污染日志。
      debugPrint('movie: movieDone failed: $error');
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _frameTimer?.cancel();
    // widget 被提前移除（玩家退出播放页、换片）时也要把脚本推下去，
    // 否则引擎会一直等一个永远不会来的 movieDone。finishMovie 内部按序号判重，
    // 所以这里 fire-and-forget 是安全的。
    if (!_finished) {
      _finished = true;
      final controller = _controller;
      _controller = null;
      if (controller != null) {
        controller.removeListener(_onStateChanged);
        // 先暂停再释放：只调 dispose 时，已排队的解码帧仍可能播完一段
        // 音频才被回收，退出播放页后会听到影片音乐的尾巴。
        // 两条异步命令在同一通道上按调用顺序执行，顺序有保证。
        unawaited(() async {
          try {
            await controller.pause();
          } catch (_) {}
          try {
            await controller.dispose();
          } catch (_) {}
        }());
      }
      unawaited(_notifyFinished().catchError((Object error) {
        debugPrint('movie: completion failed: $error');
      }));
    }
    super.dispose();
  }

  @override
  void didUpdateWidget(MovieLayer oldWidget) {
    super.didUpdateWidget(oldWidget);
    final controller = _controller;
    if (controller == null || !_configured) {
      return;
    }
    if (oldWidget.audioGain != widget.audioGain) {
      _applyControl(controller.setVolume(widget.audioGain.clamp(0.0, 1.0).toDouble()));
    }
    if (oldWidget.loop != widget.loop) {
      _applyControl(controller.setLooping(widget.loop));
    }
    if (oldWidget.paused != widget.paused) {
      _lastProgressAt = DateTime.now();
      _applyControl(widget.paused ? controller.pause() : controller.play());
    }
  }

  void _applyControl(Future<void> command) {
    unawaited(command.then<void>((_) {}, onError: (Object error) {
      if (!_disposed && !_finished) {
        debugPrint('movie: playback control failed: $error');
        unawaited(_finish());
      }
    }));
  }

  @override
  Widget build(BuildContext context) {
    if (widget.surfaceFrames) {
      return const SizedBox.shrink();
    }
    final l10n = AppLocalizations.of(context);
    final controller = _controller;
    final ready = controller != null && controller.value.isInitialized;
    // KeySkip=false (Siglus PLAY_WAIT) hides the button. The wire omits the
    // field when false, and legacy movies never carried it at all, so only
    // movies using the extended fields (geometry or OMV heights) treat an
    // absent keySkip as "cannot skip"; legacy movies keep the old button.
    final hasExtended =
        widget.movieW > 0 || widget.movieH > 0 || widget.picH > 0 || widget.codedH > 0;
    final showSkip = widget.keySkip || !hasExtended;
    final videoArea = ColoredBox(
      color: const Color(0xFF000000),
      child: Stack(
        children: <Widget>[
          if (ready)
            Center(
              child: AspectRatio(
                aspectRatio: controller.value.aspectRatio,
                child: VideoPlayer(controller),
              ),
            )
          else if (_error != null)
            Center(
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: Text(
                  // 影片解码失败的可见文案：路径与底层原因必须留在屏幕上，
                  // 否则玩家只看到“出错了”无法判断是哪支片子坏了。
                  l10n.playerMovieUnplayable(widget.path, '$_error'),
                  textAlign: TextAlign.center,
                  style: const TextStyle(color: Color(0xFFB0B0B0)),
                ),
              ),
            )
          else
            const Center(child: CircularProgressIndicator()),
          // 跳过按钮：MPEG-1 影片可能很长（op.mpg 有 212MB），
          // 玩家应该有办法直接跳过，原引擎也支持点击跳过。
          if (showSkip)
            Positioned(
              right: 16,
              bottom: 16,
              child: TextButton(
                onPressed: _skip,
                child: Text(l10n.playerMovieSkip),
              ),
            ),
        ],
      ),
    );
    // Siglus MOV rect: map engine coordinates onto the picture rect with the
    // same linear fraction the frame painter uses (this widget's constraints
    // are exactly the picture area). OMV codedH > picH lays the player out
    // taller and clips the bottom alpha strip.
    final hasGeometry = widget.movieW > 0 &&
        widget.movieH > 0 &&
        widget.engineW > 0 &&
        widget.engineH > 0;
    if (!hasGeometry) {
      return Positioned.fill(child: videoArea);
    }
    // Positioned must stay a direct Stack child, so the LayoutBuilder sits
    // inside Positioned.fill and the offset rect is positioned by an inner
    // Stack instead.
    return Positioned.fill(
      child: LayoutBuilder(
        builder: (context, constraints) {
          final dw = constraints.maxWidth * widget.movieW / widget.engineW;
          final dh = constraints.maxHeight * widget.movieH / widget.engineH;
          final tallH = widget.picH > 0 && widget.codedH > widget.picH
              ? dh * widget.codedH / widget.picH
              : dh;
          return Stack(
            children: <Widget>[
              Positioned(
                left: constraints.maxWidth * widget.movieX / widget.engineW,
                top: constraints.maxHeight * widget.movieY / widget.engineH,
                width: dw,
                height: dh,
                child: ClipRect(
                  child: OverflowBox(
                    alignment: Alignment.topLeft,
                    minWidth: dw,
                    maxWidth: dw,
                    minHeight: tallH,
                    maxHeight: tallH,
                    child: SizedBox(width: dw, height: tallH, child: videoArea),
                  ),
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}

/// Mounts window playback and any concurrent SCN surface decoders.
class MovieGate extends ConsumerWidget {
  final PlayerNotifier notifier;

  const MovieGate({super.key, required this.notifier});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    // 一次 select 取齐三个字段：分两次 watch 会在引擎每帧重发同一部影片时
    // 触发两次重建（画面会闪一下）。
    final request = ref.watch(playerProvider.select((value) => (
          path: value.moviePath,
          serial: value.movieSerial,
          gain: value.movieAudioGain,
          startMs: value.movieStartMs,
          paused: value.moviePaused,
          loop: value.movieLoop,
          x: value.movieX,
          y: value.movieY,
          w: value.movieW,
          h: value.movieH,
          keySkip: value.movieKeySkip,
          picH: value.moviePicH,
          codedH: value.movieCodedH,
          engineW: value.width,
          engineH: value.height,
        )));
    final surfaces = ref.watch(playerProvider.select((value) => value.surfaceMovies));
    if (request.path.isEmpty && surfaces.isEmpty) {
      return const SizedBox.shrink();
    }
    return Positioned.fill(
      child: Stack(
        children: [
          for (final movie in surfaces)
            MovieLayer(
              key: ValueKey(movie.serial),
              path: movie.path,
              serial: movie.serial,
              audioGain: movie.gain,
              startMs: movie.startMs,
              paused: movie.paused,
              loop: movie.loop,
              surfaceFrames: true,
              limitSurfaceSize: notifier.usesSoftwareMovieFrames,
              movieX: movie.x,
              movieY: movie.y,
              movieW: movie.w,
              movieH: movie.h,
              engineW: request.engineW,
              engineH: request.engineH,
              keySkip: movie.keySkip,
              picH: movie.picH,
              codedH: movie.codedH,
              notifier: notifier,
            ),
          if (request.path.isNotEmpty)
            MovieLayer(
              key: ValueKey(request.serial),
              path: request.path,
              serial: request.serial,
              audioGain: request.gain,
              startMs: request.startMs,
              paused: request.paused,
              loop: request.loop,
              movieX: request.x,
              movieY: request.y,
              movieW: request.w,
              movieH: request.h,
              engineW: request.engineW,
              engineH: request.engineH,
              keySkip: request.keySkip,
              picH: request.picH,
              codedH: request.codedH,
              notifier: notifier,
            ),
        ],
      ),
    );
  }
}
