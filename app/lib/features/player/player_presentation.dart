import 'dart:async';
import 'dart:typed_data';

import 'package:flutter/foundation.dart' show debugPrint, listEquals;

import '../../core/bridge/engine_bridge.dart' hide TextRun;
import '../../data/services/krkr_texture_service.dart';
import 'draw_list.dart';
import 'draw_list_painter.dart' show KzTextureCache;
import 'draw_list_texture_sync.dart';
import 'frame_channel.dart';

typedef BitmapPresentation = ({
  bool ready,
  bool retry,
  int width,
  int height,
  bool published,
});

// 文档里的业务状态与画面的发布频率不同。ViewModel 只接收提交结果和尺寸，
// 解码、缓存、回退及帧通知由这一层处理，不让每帧像素进入 Riverpod 状态。
class PlayerPresentation {
  final FrameBus frames = FrameBus();
  final _krkrTexture = KrkrTextureService();
  final KzTextureCache textures = KzTextureCache();
  late final DrawListTextureSync _textureSync = DrawListTextureSync(textures);

  bool _closed = false;
  bool _active = false;
  bool _measured = false;
  bool _rasterMeasured = false;
  int _rasterTicks = 0;
  int _slowRasterTicks = 0;
  int _longestRasterUs = 0;
  final Stopwatch _startup = Stopwatch();
  final Stopwatch _sample = Stopwatch();
  int _openUs = 0;
  int _startUs = 0;
  int _lists = 0;
  int _retained = 0;
  int _bitmaps = 0;
  int _listUs = 0;
  int _uploadUs = 0;
  int _uploadBytes = 0;
  int _bitmapUs = 0;
  final _fallbacks = <String, int>{};

  final _pixels = <Uint8List>[];
  int _cursor = 0;
  bool _hasBitmap = false;
  // 最近一次走位图回退发布到屏幕的代次。回退像素缓冲是轮转复用的：
  // 下一张合成会写进另一块，但**旧块可能还在 UI 异步解码**。用"已绘制代次"
  // 而不是"是否正在解码"做背压：只有这张位图真的上屏后，才允许合成下一张。
  // 这样缓冲生命周期由 VM 节拍而不是 UI 解码时序决定，避免覆写半读的像素。
  // 回退合成正在采样 VM 状态（Compose FFI 在飞）。只有这一小段需要与逻辑
  // tick 互斥：Go 的 Compose 与 OpPlaybackFrame 共用 handle.mu，若另一拍的
  // 逻辑先推进，合成回报的就是新状态，画面与文字/屏障代次会错拍。
  // UI 侧的位图解码不在这个门内——它异步进行，由 painted 代次兜底。
  bool _composing = false;
  // 只记录"真正发布上屏"的清单与签名。位图回退后必须清空：Go 的 retained
  // 回应以宿主上报的签名为基准，拿回退前的旧清单做基准会固化成一张
  // 与当前屏幕不符的清单（图层几何已变、纹理也可能已被回收）。
  KzDrawList? _publishedList;
  int _publishedSig = 0;
  int _incomplete = 0;
  int _errors = 0;
  int _seedRetries = 0;
  int _staleRetained = 0;

  bool get active => _active;
  bool get usingDrawList => frames.frame.value?.drawList != null;

  /// 当前屏幕上这张清单的签名（0 表示没有已发布的清单/上次发布的是位图）。
  /// 播放通道把它作为 retained 回应的基准上报给 Go。
  int get publishedSig => _publishedSig;

  /// 宿主是否已经有可采样的过渡遮罩 shader（清单请求带 PSC 位的条件）。
  bool get transitionReady => textures.transition.ready != null;

  /// 回退合成是否正在采样 VM 状态（Compose RPC 在飞）。
  /// 调用方（播放节拍）据此暂停启动新的逻辑 tick，保证合成看到的状态与
  /// 这一拍的 f143/屏障序号一致；位图解码本身不受此门限制。
  bool get composing => _composing;

  void begin({required bool measure, bool measureRaster = false}) {
    _rasterMeasured = measureRaster;
    _measured = measure || measureRaster;
    if (measure) unawaited(textures.transition.preload());
    if (_measured) {
      _startup.start();
      _sample.start();
    }
  }

  void prepareTransitions() {
    unawaited(textures.transition.preload());
  }

  void openedIn(int us) => _openUs = us;
  void startedIn(int us) => _startUs = us;

  Future<({bool ready, bool retry, int width, int height})> render(
    EngineBridge bridge,
    int width,
    int height, {
    required bool drawList,
  }) async {
    if (_closed || _active || width <= 0 || height <= 0) {
      return (ready: false, retry: true, width: width, height: height);
    }
    _active = true;
    try {
      if (drawList && bridge.drawListSupported) {
        final outcome = await _presentDrawList(bridge);
        switch (outcome) {
          case _DrawListOutcome.published:
          case _DrawListOutcome.unchanged:
            final list = _publishedList ?? frames.frame.value?.drawList;
            if (list != null) {
              return (ready: true, retry: false, width: list.width, height: list.height);
            }
            break;
          case _DrawListOutcome.retained:
            return (ready: false, retry: true, width: width, height: height);
          case _DrawListOutcome.raster:
            break;
        }
      }
      if (_closed) {
        return (ready: false, retry: false, width: width, height: height);
      }
      // Once Android owns the frame, input and movie callbacks must keep
      // presenting through that texture as well. Switching back would recreate
      // Flutter's bitmap decoder and lose the native surface's warm buffers.
      if (_rasterMeasured && frames.frame.value?.textureId != null) {
        final surface = await _krkrTexture.configure(width, height);
        if (surface != null && !_closed) {
          final output = await bridge.presentKrkrTexture(surface.token);
          final frame = await _applyTexture(output, surface, width, height);
          if (!output.status.requiresBitmap) {
            return (ready: frame.ready, retry: frame.retry,
                width: frame.width, height: frame.height);
          }
        }
      }
      final bitmap = await _presentBitmap(bridge, width, height);
      return (ready: bitmap.ready, retry: bitmap.retry,
          width: bitmap.width, height: bitmap.height);
    } finally {
      _active = false;
      _reportSample();
    }
  }

  Future<_DrawListOutcome> _presentDrawList(EngineBridge bridge) async {
    final call = Stopwatch()..start();
    KzFramePacket? packet;
    try {
      packet = await bridge.drawList(transitionPSC: textures.transition.ready != null);
    } catch (_) {
      _fallback('list_rpc');
      return _DrawListOutcome.raster;
    } finally {
      _listUs += call.elapsedMicroseconds;
    }
    if (_closed) {
      return _DrawListOutcome.retained;
    }
    if (packet == null) {
      return _DrawListOutcome.raster;
    }
    return _stageList(bridge, packet, _toFrameRuns(bridge.lastDrawListRuns));
  }

  /// 两张入口（旧 drawList RPC 与新成批回包）共用的一段：校验、同步纹理、
  /// 计错误/不完整、提交。统计与回退逻辑只有这一份，避免两条路径各自漂移。
  Future<_DrawListOutcome> _stageList(
      EngineBridge bridge, KzFramePacket packet, List<TextRun> runs) async {
    final list = packet.list;
    if (!list.usable || list.width <= 0 || list.height <= 0) {
      _fallback(list.unsupported.isEmpty ? 'invalid_list' : list.unsupported);
      return _DrawListOutcome.raster;
    }
    if (list.hasTransitions && textures.transition.ready == null) {
      _fallback('transition_shader');
      return _DrawListOutcome.raster;
    }
    final upload = Stopwatch()..start();
    final prepared = await _textureSync.prepare(bridge, list,
        inline: packet.textures, isClosed: () => _closed);
    _uploadUs += upload.elapsedMicroseconds;
    if (_closed) {
      prepared.dispose();
      return _DrawListOutcome.retained;
    }
    _errors = prepared.failed ? _errors + 1 : 0;
    if (_errors >= 60) {
      prepared.dispose();
      // 持续的实际解码错误才禁用能力，合法黑帧或未就绪不能算失败。
      bridge.disableDrawList();
      _fallback('texture_error');
      return _DrawListOutcome.raster;
    }
    if (!prepared.complete) {
      prepared.dispose();
      _incomplete++;
      if (_publishedList != null && _incomplete < 30) {
        return _DrawListOutcome.retained;
      }
      _incomplete = 0;
      _fallback('texture_incomplete');
      return _DrawListOutcome.raster;
    }
    _incomplete = 0;
    return _commitDrawList(list, runs, prepared);
  }

  /// 提交一张通过纹理准备的新清单。
  ///
  /// 无 await 的提交区：上一帧直到本帧完整才会看到替换，未齐的纹理不进缓存。
  /// 只有真正发布上屏的清单才记录签名——位图回退后 [_publishedSig] 归零，
  /// 播放通道下一次 retained 回应就会因基准不符而要求完整清单。
  _DrawListOutcome _commitDrawList(
      KzDrawList list, List<TextRun> runs, KzTextureSyncResult prepared) {
    final current = frames.frame.value;
    if (current?.drawList != null && list.sig != 0 &&
        current!.drawList!.sig == list.sig && prepared.uploads.isEmpty &&
        _sameRuns(runs, current.runs)) {
      _retained++;
      return _DrawListOutcome.unchanged;
    }
    for (final item in prepared.uploads) {
      textures.put(item.id, item.rev, item.image);
    }
    textures.retainFrame(list);
    _uploadBytes += prepared.bytes;
    _publishedList = list;
    _publishedSig = list.sig;
    _hasBitmap = false;
    _pixels.clear();
    _seedRetries = 0;
    _lists++;
    frames.publishDrawList(list, runs);
    _firstFrame('drawlist');
    return _DrawListOutcome.published;
  }

  /// 播放通道的呈现入口：消费 [EnginePlaybackFrame] 里的成批结果。
  ///
  /// 与 [render] 的区别是**不再另发 drawList RPC**：Go 已经把清单、变化纹理与
  /// 同批文字放进本次回包，重新取一次会看到下一帧的状态（画面与文字错拍），
  /// 也会白跑一次 RPC。[requestedDrawList] 为 false 表示这一拍刻意只要逻辑
  /// 节拍（调用方已决定不排画面），此时不发布画面；[allowRaster] 为 false 表示
  /// UI 还在解码上一张回退位图，这一拍也不排合成（但仍推进逻辑）。
  ///
  /// 返回的 `published` 只在**真的把新画面提交上屏**时为真（新清单或新位图）。
  /// deferred（没请求画面/解码背压）、retained、unchanged 都不算：调用方据此
  /// 判断"输入已被接受但画面还没落地"，下一步不能再抢新的离散输入。
  ///
  /// retained 回应（[KzDrawList.retained]）只以宿主上报的"实际发布签名"为准：
  /// 相符则沿用现有几何、只按需更新文字层；不符则返回 retry，让下一拍请求
  /// 完整清单。绝不用位图回退前的旧清单做基准。
  Future<PlaybackPresentation> presentPlayback(
    EngineBridge bridge,
    int width,
    int height, {
    required EnginePlaybackFrame frame,
    required bool requestedDrawList,
    required bool allowRaster,
  }) async {
    if (_closed || _active) {
      return (
        ready: frames.frame.value != null,
        retry: true,
        width: width,
        height: height,
        published: false,
        complete: false,
        generation: frames.frame.value?.generation ?? 0,
      );
    }
    _active = true;
    try {
      final packet = frame.packet;
      if (packet != null) {
        if (bridge.drawListSupported) {
          final outcome = await _presentPlaybackPacket(bridge, packet, frame.runs);
          switch (outcome) {
            case _DrawListOutcome.published:
            case _DrawListOutcome.unchanged:
              final list = _publishedList ?? frames.frame.value?.drawList;
              if (list != null) {
                return (
                  ready: true,
                  retry: false,
                  width: list.width,
                  height: list.height,
                  published: outcome == _DrawListOutcome.published,
                  // unchanged 表示清单与文字都已确认，current 屏上画面有效。
                  complete: true,
                  generation: frames.frame.value?.generation ?? 0,
                );
              }
              break;
            case _DrawListOutcome.retained:
              return (
                ready: frames.frame.value != null,
                retry: true,
                width: width,
                height: height,
                published: false,
                complete: false,
                generation: frames.frame.value?.generation ?? 0,
              );
            case _DrawListOutcome.raster:
              break;
          }
        }
      } else if (!requestedDrawList) {
        // 这一拍没有画面请求：保留上一帧，逻辑节拍照常继续。
        return (
          ready: frames.frame.value != null,
          retry: false,
          width: width,
          height: height,
          published: false,
          // 刻意没请求画面：本拍没有画面定论，保留屏障。
          complete: false,
          generation: frames.frame.value?.generation ?? 0,
        );
      }
      if (_closed) {
        return (
          ready: false,
          retry: false,
          width: width,
          height: height,
          published: false,
          complete: false,
          generation: frames.frame.value?.generation ?? 0,
        );
      }
      if (!allowRaster) {
        // UI 还在解码上一张回退位图：这一拍不排合成，避免把画面工作叠起来。
        return (
          ready: frames.frame.value != null,
          retry: true,
          width: width,
          height: height,
          published: false,
          complete: false,
          generation: frames.frame.value?.generation ?? 0,
        );
      }
      // 回退合成本身不再按 UI 解码忙闲排队：`active`（本方法的单飞标记）
      // 已经把同一次 VM 节拍里的 Compose 采样串起来，且 [_nextPixels] 轮转
      // 三块缓冲并跳过刚发布的块，UI 异步解码不会读到正在被写的缓冲。
      final bitmap = await _presentBitmap(bridge, width, height);
      return (
        ready: bitmap.ready,
        retry: bitmap.retry,
        width: bitmap.width,
        height: bitmap.height,
        published: bitmap.published,
        // 位图路径 ready 且不在重试 → 像素已就位（含 dirty=false 的
        // 文字-only 复用）；否则仍在等种子帧/分辨率。
        complete: bitmap.ready && !bitmap.retry,
        generation: frames.frame.value?.generation ?? 0,
      );
    } finally {
      _active = false;
      _reportSample();
    }
  }

  Future<_DrawListOutcome> _presentPlaybackPacket(
      EngineBridge bridge, KzFramePacket packet, TextRunSnapshot runs) async {
    final list = packet.list;
    if (list.retained) {
      // Go 明确说这就是上次宿主已发布的那张清单：只核对签名，不重做几何。
      // retained 仍带同批文字（文字可能在未换几何时单独变化）。
      if (_publishedList != null && list.sig != 0 && list.sig == _publishedSig) {
        _retained++;
        final frameRuns = _toFrameRuns(runs);
        final current = frames.frame.value;
        if (current?.drawList != null && !_sameRuns(frameRuns, current!.runs)) {
          frames.publishDrawList(current.drawList!, frameRuns);
        }
        return _DrawListOutcome.unchanged;
      }
      // 基准已过期（例如中间发生过位图回退，或另一张清单已发布）。
      _staleRetained++;
      _fallback('retained_stale');
      return _DrawListOutcome.retained;
    }
    // 其余校验/纹理同步/提交与旧 drawList 入口共用同一段实现。
    return _stageList(bridge, packet, _toFrameRuns(runs));
  }

  Future<({RasterTickResult tick, BitmapPresentation? frame})> renderRasterTick(
    EngineBridge bridge,
    int width,
    int height,
  ) async {
    if (_closed || _active || frames.decodeBusy || width <= 0 || height <= 0) {
      return (tick: await bridge.runRasterFrame(), frame: null);
    }
    _active = true;
    final call = Stopwatch()..start();
    try {
      final surface = bridge.frameDriven
          ? await _krkrTexture.configure(width, height)
          : null;
      if (surface != null && !_closed) {
        final tick = await bridge.runRasterFrame(textureToken: surface.token);
        final output = tick.texture ?? (
          status: KrkrTextureStatus.unavailable, width: width, height: height,
        );
        return (tick: tick, frame: await _applyTexture(output, surface, width, height));
      }
      if (_closed) {
        return (tick: await bridge.runRasterFrame(), frame: null);
      }
      final current = frames.frame.value;
      final pixels = _nextPixels(bridge, width * height * 4, current?.bytes);
      final tick = await bridge.runRasterFrame(pixels: pixels, width: width, height: height);
      final bitmap = tick.bitmap;
      return (
        tick: tick,
        frame: bitmap == null
            ? null
            : _publishBitmap(bitmap, pixels, current, width, height, bridge.composeBgra),
      );
    } finally {
      _active = false;
      if (_rasterMeasured) {
        final us = call.elapsedMicroseconds;
        _rasterTicks++;
        if (us >= 16667) _slowRasterTicks++;
        if (us > _longestRasterUs) _longestRasterUs = us;
        _bitmapUs += us;
        _reportSample();
      }
    }
  }

  Future<BitmapPresentation> _applyTexture(KrkrTextureResult output,
      KrkrTexture surface, int width, int height) async {
    if (output.status.requiresBitmap) {
      debugPrint('[kizuna] krkr Android texture fallback status=${output.status.name}');
      await _krkrTexture.disable();
      _hasBitmap = false;
      return (ready: false, retry: true, width: width, height: height, published: false);
    }
    final ready = output.status == KrkrTextureStatus.ready;
    final resize = output.status == KrkrTextureStatus.resize;
    final published = ready && !_closed &&
        (frames.frame.value?.textureId != surface.id ||
         frames.frame.value?.width != output.width || frames.frame.value?.height != output.height);
    if (published) {
      debugPrint('[kizuna] krkr Android texture active ${output.width}x${output.height}');
      frames.publishTexture(surface.id, output.width, output.height);
      _firstFrame('android-texture');
      // The bitmap ring is only needed again if the Android producer fails.
      _pixels.clear();
      _hasBitmap = false;
    }
    return (
      ready: ready,
      retry: !ready,
      width: resize || ready ? output.width : width,
      height: resize || ready ? output.height : height,
      published: published,
    );
  }

  Future<BitmapPresentation> _presentBitmap(EngineBridge bridge, int width, int height) async {
    final current = frames.frame.value;
    final pixels = _nextPixels(bridge, width * height * 4, current?.bytes);
    final call = Stopwatch()..start();
    _composing = true;
    try {
      final result = await bridge.composeIsolate(pixels, width: width, height: height);
      return _publishBitmap(result, pixels, current, width, height, bridge.composeBgra);
    } catch (_) {
      return (ready: false, retry: _seedRetries++ < 8, width: width, height: height,
          published: false);
    } finally {
      _composing = false;
      _bitmapUs += call.elapsedMicroseconds;
    }
  }

  BitmapPresentation _publishBitmap(ComposeResult result, Uint8List pixels,
      FrameData? current, int width, int height, bool bgra) {
    if (_closed) {
      return (ready: false, retry: false, width: width, height: height,
          published: false);
    }
    if (result.width > 0 && result.height > 0 &&
        (result.width != width || result.height != height)) {
      _hasBitmap = false;
      _pixels.clear();
      return (ready: false, retry: true, width: result.width, height: result.height,
          published: false);
    }
    final runs = _toFrameRuns(result.runs);
    var published = false;
    if (result.dirty) {
      _hasBitmap = true;
      _seedRetries = 0;
      _bitmaps++;
      // 位图已取代清单：清掉发布签名，retained 回应必须看到基准不符。
      _publishedList = null;
      _publishedSig = 0;
      frames.publish(pixels, width: width, height: height, runs: runs, bgra: bgra);
      published = true;
      _firstFrame('bitmap');
    } else if (_hasBitmap && current != null && current.drawList == null &&
        current.width == width && current.height == height) {
      if (!_sameRuns(runs, current.runs)) {
        frames.publish(current.bytes,
            width: width, height: height, runs: runs, bgra: bgra, bitmapChanged: false);
        published = true;
      }
    } else {
      // dirty=false 不能当作空白位图发布。等一张真正写过的回退种子帧。
      return (ready: false, retry: _seedRetries++ < 8, width: width, height: height,
          published: false);
    }
    return (ready: true, retry: false, width: width, height: height,
        published: published);
  }

  Uint8List _nextPixels(EngineBridge bridge, int length, Uint8List? published) {
    // 只在位图回退真的发生时分配，并且不覆盖最后发布的像素。
    if (_pixels.isEmpty || _pixels.first.length != length) {
      _pixels
        ..clear()
        ..addAll(List.generate(3, (_) => bridge.allocateComposePixels(length)));
      _cursor = 0;
    }
    var pixels = _pixels[_cursor++ % _pixels.length];
    if (identical(pixels, published)) {
      pixels = _pixels[_cursor++ % _pixels.length];
    }
    return pixels;
  }

  void _firstFrame(String path) {
    if (!_startup.isRunning) {
      return;
    }
    _startup.stop();
    debugPrint('[kizuna] ${_rasterMeasured ? 'krkr' : 'yuris'} startup open_us=$_openUs start_us=$_startUs '
        'first_publish_us=${_startup.elapsedMicroseconds} path=$path '
        'list_us=$_listUs texture_us=$_uploadUs texture_bytes=$_uploadBytes');
  }

  void _fallback(String reason) {
    if (_measured) {
      _fallbacks.update(reason, (count) => count + 1, ifAbsent: () => 1);
    }
  }

  void _reportSample() {
    if (!_measured || _sample.elapsed.inSeconds < 10) {
      return;
    }
    if (_rasterMeasured) {
      debugPrint('[kizuna] raster playback sampled_ticks=$_rasterTicks '
          'slow_ticks=$_slowRasterTicks longest_us=$_longestRasterUs '
          'published_bitmaps=$_bitmaps tick_and_compose_us=$_bitmapUs');
      _rasterTicks = _slowRasterTicks = _longestRasterUs = _bitmaps = _bitmapUs = 0;
      _sample.reset();
      return;
    }
    debugPrint('[kizuna] yuris presentation lists=$_lists unchanged=$_retained '
        'stale=$_staleRetained bitmaps=$_bitmaps list_us=$_listUs '
        'texture_us=$_uploadUs texture_bytes=$_uploadBytes bitmap_us=$_bitmapUs '
        'fallback=$_fallbacks');
    _sample.reset();
    _lists = _retained = _staleRetained = _bitmaps = _listUs = _uploadUs =
        _uploadBytes = _bitmapUs = 0;
    _fallbacks.clear();
  }

  void dispose() {
    _closed = true;
    unawaited(_krkrTexture.close());
    _composing = false;
    frames.dispose();
    textures.dispose();
    _pixels.clear();
  }
}

enum _DrawListOutcome { published, unchanged, retained, raster }

/// 播放通道一次呈现的结果。
///
/// [published] 只在真的把一帧新画面提交上屏时为真：新建清单或新位图。
/// [complete] 表示本拍的呈现工作已有定论：新帧已发布、unchanged、或清单/文字
/// 已确认仍然有效。deferred（本拍没请求画面）、纹理未齐、回退合成还在排队
/// 的拍 complete 为假。调用方用 complete 放行下一条离散输入——只认 published
/// 会被"视觉不变"的画面（菜单背景、终帧 retained）永久挡住。
typedef PlaybackPresentation = ({
  bool ready,
  bool retry,
  int width,
  int height,
  bool published,
  bool complete,
  /// 本次结果对应的屏幕代次（[FrameData.generation]）；0 = 还没有画面。
  /// 屏障用它与 UI 上报的 painted 代次比对，只有真正画到屏幕的那一帧才放行。
  int generation,
});

// 协议 DTO 不依赖 Flutter。外字也属于画面状态，位移、素材或着色变化都必须发布。
List<TextRun> _toFrameRuns(TextRunSnapshot runs) => [
      for (final run in runs)
        TextRun(
          text: run.text,
          x: run.x,
          y: run.y,
          size: run.size,
          color: run.color,
          outline: run.outline,
          shadow: run.shadow,
          color2: run.color2,
          hasColor2: run.hasColor2,
          gradation: run.gradation,
          strokeColor: run.strokeColor,
          strokeWidth: run.strokeWidth,
          shadowX: run.shadowX,
          shadowY: run.shadowY,
          shadowColor: run.shadowColor,
          width: run.width,
          clipWidth: run.clipWidth,
          revealBands: run.revealBands,
          topAligned: (run.align & 0x80000000) != 0,
          pixelsPresent: (run.align & 0x40000000) != 0,
          disableAntialias: (run.align & 0x20000000) != 0,
          bold: run.bold,
          fontFamily: run.fontFamily,
          image: run.image,
          imageWidth: run.imageWidth,
          imageHeight: run.imageHeight,
          imageTint: run.imageTint,
          imageHasTint: run.imageHasTint,
          rotation: run.rotation,
          alpha: run.alpha,
          vertical: run.vertical,
          order: run.order,
          layer: run.layer,
          wipeOrder: run.wipeOrder,
          wipeLayer: run.wipeLayer,
          wipePartition: run.wipePartition,
          wipeOld: run.wipeOld,
          seq: run.seq,
          seqBefore: run.seqBefore,
        ),
    ];

bool _sameRuns(List<TextRun> a, List<TextRun> b) {
  if (a.length != b.length) {
    return false;
  }
  for (var i = 0; i < a.length; i++) {
    final l = a[i];
    final r = b[i];
    if (l.text != r.text || l.x != r.x || l.y != r.y || l.size != r.size ||
        l.color != r.color || l.outline != r.outline || l.shadow != r.shadow ||
        l.color2 != r.color2 || l.hasColor2 != r.hasColor2 ||
        l.gradation != r.gradation || l.strokeColor != r.strokeColor ||
        l.strokeWidth != r.strokeWidth || l.shadowX != r.shadowX ||
        l.shadowY != r.shadowY || l.shadowColor != r.shadowColor ||
        l.width != r.width || l.clipWidth != r.clipWidth || l.bold != r.bold ||
        !listEquals(l.revealBands, r.revealBands) ||
        l.disableAntialias != r.disableAntialias ||
        l.topAligned != r.topAligned || l.pixelsPresent != r.pixelsPresent ||
        l.fontFamily != r.fontFamily || l.image != r.image ||
        l.imageWidth != r.imageWidth || l.imageHeight != r.imageHeight ||
        l.imageTint != r.imageTint || l.imageHasTint != r.imageHasTint ||
        l.rotation != r.rotation || l.alpha != r.alpha ||
        l.vertical != r.vertical ||
        l.order != r.order || l.layer != r.layer ||
        l.wipeOrder != r.wipeOrder || l.wipeLayer != r.wipeLayer ||
        l.wipePartition != r.wipePartition || l.wipeOld != r.wipeOld ||
        l.seq != r.seq || l.seqBefore != r.seqBefore) {
      return false;
    }
  }
  return true;
}
