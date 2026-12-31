import 'dart:async';
import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import 'draw_list.dart';
import 'draw_list_painter.dart';
import 'frame_channel.dart';

/// RGBA 字节 → [ui.Image]，全在 UI isolate 上跑。
///
/// 这里有一次无法回避的拷贝：[ui.ImmutableBuffer.fromUint8List] 会把 [bytes]
/// 拷进引擎侧内存（Uint8List 走的就是这条拷贝路径，没有只借指针的 API）。
/// [ui.ImageDescriptor] 不需要 targetWidth/targetHeight —— 目标尺寸就是原尺寸，
/// 递进去只会多走一次缩放采样。
///
/// 临时对象的释放顺序：codec → descriptor → buffer（descriptor 自己持有
/// buffer 的引用，先放 buffer 会在 debug 下报"descriptor 用到了已释放的 buffer"）。
/// 返回的 image 已经解码完成，不依赖这两个对象，可以安全释放。
Future<ui.Image> decodeRgbaImage(
    Uint8List bytes, int width, int height, {
    ui.PixelFormat pixelFormat = ui.PixelFormat.rgba8888,
}) async {
  final buffer = await ui.ImmutableBuffer.fromUint8List(bytes);
  ui.ImageDescriptor? descriptor;
  try {
    descriptor = ui.ImageDescriptor.raw(
      buffer,
      width: width,
      height: height,
      pixelFormat: pixelFormat,
    );
    final codec = await descriptor.instantiateCodec();
    try {
      final frame = await codec.getNextFrame();
      return frame.image;
    } finally {
      codec.dispose();
    }
  } finally {
    descriptor?.dispose();
    buffer.dispose();
  }
}

/// 排版结果缓存：一次 [TextPainter.layout] 就是一次字形整形 + 断行，日文文本
/// 尤其贵。krkr 的动画期间位图每帧都换、文字却几乎不动（对白静止、只有背景/
/// 立绘在动），不缓存就等于每帧给同样的文字重新做一次排版。
///
/// 只在 UI isolate 上访问（FramePainter.paint），所以不需要锁。键包含所有会
/// 改变排版或外观的输入：文本、字号、字重、颜色、折行宽度、描边色与线宽。
/// 颜色也计入键是刻意的——文字淡入会逐帧改 alpha，那段时间缓存会失效，但
/// 那种动画本身的时长有限，而"背景在动、文字不动"才是常态。
class _TextLayoutCache {
  // 一条对白通常只有几十个 run，128 条足以覆盖"上一句 + 当前句"并留出余量；
  // 超出后按插入顺序淘汰（对话流本身就是时序的，FIFO 比 LRU 更省一个链表）。
  static const int _capacity = 128;
  final Map<String, TextPainter> _painters = <String, TextPainter>{};
  final List<String> _order = <String>[];
  // 被淘汰但还没释放的 TextPainter。不能在淘汰现场就 dispose：同一个 paint
  // 里可能已经取出了某个 painter（例如正文），紧接着的影子/描边 layout 把它
  // 挤出了缓存，之后再用它画就会打到已释放的原生段落。这里先挂起，等本次
  // paint 结束（FramePainter.paint 的 finally）再统一释放。
  final List<TextPainter> _retired = <TextPainter>[];

  TextPainter layout(String text, TextStyle style, double maxWidth, String key) {
    final cached = _painters[key];
    if (cached != null) {
      return cached;
    }
    final painter = TextPainter(
      text: TextSpan(text: text, style: style),
      textDirection: TextDirection.ltr,
    );
    painter.layout(maxWidth: maxWidth);
    if (_order.length >= _capacity) {
      final oldest = _order.removeAt(0);
      final evicted = _painters.remove(oldest);
      if (evicted != null) {
        _retired.add(evicted);
      }
    }
    _painters[key] = painter;
    _order.add(key);
    return painter;
  }

  /// 释放本轮不再被引用的 painter。只在一次 paint 全部画完之后调用。
  void flushRetired() {
    if (_retired.isEmpty) {
      return;
    }
    for (final painter in _retired) {
      painter.dispose();
    }
    _retired.clear();
  }

  void dispose() {
    flushRetired();
    for (final painter in _painters.values) {
      painter.dispose();
    }
    _painters.clear();
    _order.clear();
  }
}

// 进程级单例：FramePainter 每帧都会重建（CustomPainter 的正常用法），缓存必须
// 活得比它久；播放页销毁时由 [clearTextLayoutCache] 收尾。
final _TextLayoutCache _textLayoutCache = _TextLayoutCache();

/// 释放排版缓存里的 TextPainter（原生段落对象）。播放页退出时调用。
void clearTextLayoutCache() => _textLayoutCache.dispose();

class FramePainter extends CustomPainter {
  final ui.Image? image;

  /// 与 [image] 配套的文字覆盖层（引擎坐标系）。
  final List<TextRun> runs;

  /// 外字图像缓存（资产名 → 已解码的 ui.Image）。
  ///
  /// 由 FrameSourceView 在收到新帧时按 run.image 预取并注入；painter 本身
  /// 不做异步解码（CustomPainter 的 paint 必须是同步的）。
  final Map<String, ui.Image> glyphImages;

  /// GPU 合成清单（非空时忽略 [image]，按清单逐层绘制）。
  final KzDrawList? drawList;

  /// 清单模式的纹理缓存。
  final KzTextureCache? textureCache;

  /// 清单模式的离屏组合成缓存。
  final Map<int, ui.Image>? offscreenCache;

  const FramePainter(this.image,
      {this.runs = const <TextRun>[],
      this.glyphImages = const <String, ui.Image>{},
      this.drawList,
      this.textureCache,
      this.offscreenCache});

  @override
  void paint(Canvas canvas, Size size) {
    canvas.drawRect(
        Offset.zero & size, Paint()..color = const Color(0xFF000000));

    // GPU 合成清单模式：由 Impeller 逐层绘制，CPU 不做任何像素合成。
    final dl = drawList;
    final cache = textureCache;
    if (dl != null && cache != null) {
      // retained 清单只有信封没有 pass：没有可合并的 op 流，文字仍按
      // 覆盖层画（几何沿用上一份已发布的完整清单时由调用方复用）。
      final hasPasses = dl.passes.isNotEmpty;
      try {
        // 文字与清单 op 在同一趟里按排序器合并（WIPE 时进场景离屏 pass），
        // 不再是无条件浮在最上面的覆盖层。画布已由 paintDrawList 变换到
        // 引擎坐标系，所以 run 的 rect 就是整张清单、scale=1。
        paintDrawList(canvas, size, dl, cache,
            offscreenCache ?? <int, ui.Image>{},
            runs: hasPasses ? runs : const <TextRun>[],
            paintText: hasPasses
                ? (textCanvas, run) => _paintRun(
                    textCanvas,
                    run,
                    Rect.fromLTWH(
                        0, 0, dl.width.toDouble(), dl.height.toDouble()),
                    1)
                : null);
        if (!hasPasses) {
          _paintRunsOnViewport(canvas, size, dl.width, dl.height);
        }
      } finally {
        _textLayoutCache.flushRetired();
      }
      return;
    }

    final img = image;
    if (img == null) {
      return;
    }
    paintImage(
      canvas: canvas,
      rect: Offset.zero & size,
      image: img,
      fit: BoxFit.contain,
      filterQuality: FilterQuality.medium,
    );
    // 文字坐标是引擎坐标系（与位图同尺寸），按 paintImage 同一套 contain
    // 映射落到屏幕上；wipeOld 快照与排序在 _paintRunsOnViewport 里统一处理。
    _paintRunsOnViewport(canvas, size, img.width, img.height);
  }

  void _paintRun(Canvas canvas, TextRun run, Rect rect, double scale) {
    if (run.pixelsPresent) {
      return;
    }
    // 外字（YU-RIS 的 CG 素材直接当字符画）：这一段不是字体字形，text 为空。
    // 官方把它写进层表面（引擎侧已同时走像素管线），宿主这一遍是给"外字
    // 没有落进位图"的兼容兜底（例如层被隐藏但脚本仍要求显示该字）。
    // 引擎的 run 只带资产名与目标尺寸，图像解码由 FrameSourceView 预取后
    // 注入到 glyphImages；取不到就跳过 —— 缺图时宁可少画，不要画错位。
    if (run.isImage) {
      final glyph = glyphImages[run.image];
      if (glyph == null) {
        return;
      }
      final dstW = (run.imageWidth > 0 ? run.imageWidth : glyph.width) * scale;
      final dstH = (run.imageHeight > 0 ? run.imageHeight : glyph.height) * scale;
      if (dstW <= 0 || dstH <= 0) {
        return;
      }
      final left = rect.left + run.x * scale;
      final top = rect.top + run.y * scale;
      final dst = Rect.fromLTWH(left, top, dstW, dstH);
      final paint = Paint()
        ..filterQuality = FilterQuality.low
        ..color = Color.fromRGBO(255, 255, 255, run.alpha.clamp(0.0, 1.0));
      if (run.imageHasTint) {
        // MEIDO 的乘法着色：引擎按通道 ×(byte/128)，这里用 srcIn 混合近似
        // （把着色层压在字形上再乘回去），视觉上与文档口径一致。
        paint.colorFilter = ColorFilter.mode(
          Color(0xFF000000 | run.imageTint),
          BlendMode.modulate,
        );
      }
      canvas.save();
      if (run.rotation != 0) {
        canvas.translate(left, top);
        canvas.rotate(run.rotation * math.pi / 180.0);
        canvas.translate(-left, -top);
      }
      canvas.drawImageRect(glyph,
          Rect.fromLTWH(0, 0, glyph.width.toDouble(), glyph.height.toDouble()),
          dst, paint);
      canvas.restore();
      return;
    }
    final fontSize = run.size * scale;
    if (run.text.isEmpty || fontSize <= 0) {
      return;
    }
    final weight = run.bold ? FontWeight.bold : FontWeight.normal;
    final maxWidth = run.width > 0 ? run.width * scale : double.infinity;
    final left = rect.left + run.x * scale;
    final y = rect.top + run.y * scale;
    // 缓存键带上字号（scale 已折进去）与折行宽度：缩放/旋转屏幕后同一句文本
    // 必须重新排版，键里的数值就是这两者的最终像素值。
    final family = run.fontFamily.isEmpty ? null : run.fontFamily;
    // Alpha/rotation/vertical change the picture, so they belong in the key
    // next to size and wrap width (a cached painter must never be reused
    // for a differently-transformed run).
    final baseKey = '${run.text}\u0000$fontSize\u0000${run.bold}'
        '\u0000$maxWidth\u0000$family\u0000${run.alpha}'
        '\u0000${run.rotation}\u0000${run.vertical}\u0000${run.disableAntialias}';
    // Siglus per-run opacity multiplies every colour's alpha byte.
    int scaledArgb(int argb) {
      final a = (((argb >> 24) & 0xFF) * run.alpha.clamp(0.0, 1.0))
          .round()
          .clamp(0, 255)
          .toInt();
      return (a << 24) | (argb & 0xFFFFFF);
    }

    final fillColor = Color(scaledArgb(run.color));
    // The fill and its offset shadow must use the same edge treatment.
    Paint? glyphPaint(Color color) => run.disableAntialias
        ? (Paint()
          ..color = color
          ..isAntiAlias = false)
        : null;

    // 阴影/描边只是同一段文字换画笔，字号与折行宽度都一样，所以共用正文的
    // ascent 定位顶边，不必各测一次基线。
    final fill = _textLayoutCache.layout(
      run.text,
      TextStyle(
        fontSize: fontSize,
        fontFamily: family,
        fontWeight: weight,
        color: run.disableAntialias ? null : fillColor,
        foreground: glyphPaint(fillColor),
      ),
      maxWidth,
      '$baseKey\u0000fill\u0000${fillColor.toARGB32()}\u0000${run.gradation}\u0000${run.color2}',
    );
    final ascent =
        fill.computeDistanceToActualBaseline(TextBaseline.alphabetic);
    final top = run.topAligned ? y : y - ascent;
    final shadowX = run.shadowX != 0 ? run.shadowX : run.shadow;
    final shadowY = run.shadowY != 0 ? run.shadowY : run.shadow;
    final shadowColor = scaledArgb(run.shadowColor != 0
        ? run.shadowColor
        : (((run.color >> 24) & 0xFF) * 0.6).round() << 24);
    final outlineColor =
        scaledArgb(run.strokeWidth > 0 ? run.strokeColor : run.outline);
    final outlineWidth = run.strokeWidth > 0 ? run.strokeWidth : 1;
    // Rotation is around the run origin (left, baseline y): save, rotate the
    // whole run (shadow/outline/fill share the transform), then restore.
    canvas.save();
    if (run.rotation != 0) {
      canvas.translate(left, y);
      canvas.rotate(run.rotation * math.pi / 180.0);
      canvas.translate(-left, -y);
    }
    if (run.clipWidth > 0) {
      final clipLeft = left - 2 * scale;
      canvas.clipRect(
        Rect.fromLTRB(clipLeft, rect.top, clipLeft + run.clipWidth * scale,
            rect.bottom),
      );
    }
    if (run.vertical) {
      _paintVerticalRun(canvas, run, left, top, fontSize, fillColor, baseKey,
          rect, shadowX * scale, shadowY * scale, shadowColor, outlineColor,
          math.max(outlineWidth * scale, 2.0 * scale));
      canvas.restore();
      return;
    }
    // PAL supplies horizontal alpha bands in logical pixels. Clip opaque
    // reveals directly. A fading run reuses the same shaped text and applies
    // its mask to the composed fill and outline in one bounded layer.
    Rect? revealBounds;
    if (run.revealBands.isNotEmpty) {
      final bands = run.revealBands;
      final padding = math.max(outlineWidth * scale, 2.0 * scale);
      final bounds = Rect.fromLTRB(
        left + bands.first.left * scale,
        top + math.min(0.0, shadowY * scale) - padding,
        left + bands.last.right * scale,
        top + fill.height + math.max(0.0, shadowY * scale) + padding,
      );
      canvas.clipRect(bounds, doAntiAlias: false);
      if (bands.length != 1 || bands.first.opacity != 64) {
        revealBounds = bounds;
        canvas.saveLayer(bounds, Paint());
      }
    }
    if (shadowX != 0 || shadowY != 0) {
      final painter = _textLayoutCache.layout(
        run.text,
        TextStyle(
          fontSize: fontSize,
          fontFamily: family,
          fontWeight: weight,
          color: run.disableAntialias ? null : Color(shadowColor),
          foreground: glyphPaint(Color(shadowColor)),
        ),
        maxWidth,
        '$baseKey\u0000shadow\u0000$shadowColor\u0000$shadowX\u0000$shadowY',
      );
      painter.paint(canvas,
          Offset(left + shadowX * scale, top + shadowY * scale));
    }
    if (((outlineColor >> 24) & 0xFF) != 0) {
      // The wire width is in engine pixels. Keep a small AA-coverage floor while
      // respecting larger script widths instead of turning every outline into 1px.
      final strokeWidth = math.max(outlineWidth * scale, 2.0 * scale);
      final painter = _textLayoutCache.layout(
        run.text,
        TextStyle(
          fontSize: fontSize,
          fontFamily: family,
          fontWeight: weight,
          foreground: Paint()
            ..style = PaintingStyle.stroke
            ..strokeWidth = strokeWidth
            ..color = Color(outlineColor),
        ),
        maxWidth,
        '$baseKey\u0000outline\u0000$outlineColor\u0000$strokeWidth',
      );
      painter.paint(canvas, Offset(left, top));
    }
    if (run.hasColor2) {
      // Gradient end colour: paint a one-off painter whose foreground shader
      // spans this run's laid-out box (the cached solid painter cannot carry
      // a position-dependent shader). Disposed after paint, like SelectOverlay.
      final gradient = TextPainter(
        text: TextSpan(
          text: run.text,
          style: TextStyle(
            fontSize: fontSize,
            fontFamily: family,
            fontWeight: weight,
            foreground: Paint()
              ..shader = LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: <Color>[fillColor, Color(scaledArgb(run.color2))],
              ).createShader(Rect.fromLTWH(0, 0, fill.width, fill.height)),
          ),
        ),
        textDirection: TextDirection.ltr,
      );
      gradient.layout(maxWidth: maxWidth);
      gradient.paint(canvas, Offset(left, top));
      gradient.dispose();
    } else {
      fill.paint(canvas, Offset(left, top));
    }
    if (revealBounds != null) {
      final bands = run.revealBands;
      final start = bands.first.left;
      final width = bands.last.right - start;
      final colors = <Color>[];
      final stops = <double>[];
      var previous = start;
      for (final band in bands) {
        if (band.left > previous) {
          colors.addAll(const [Colors.transparent, Colors.transparent]);
          stops.addAll([(previous - start) / width, (band.left - start) / width]);
        }
        final color = Color.fromARGB((band.opacity * 255) ~/ 64, 255, 255, 255);
        colors.addAll([color, color]);
        stops.addAll([(band.left - start) / width, (band.right - start) / width]);
        previous = band.right;
      }
      canvas.drawRect(
        revealBounds,
        Paint()
          ..blendMode = BlendMode.dstIn
          ..shader = ui.Gradient.linear(
            revealBounds.topLeft, revealBounds.topRight, colors, stops,
          ),
      );
      canvas.restore();
    }
    canvas.restore();
  }

  /// Vertical layout: glyphs run top-to-bottom, columns right-to-left.
  ///
  /// Column height is the run width in engine pixels when the engine gave
  /// one, otherwise the fitted picture height below the run origin. Use the
  /// same decorations as horizontal text so an outline-only run remains
  /// visible when the engine schedules it separately from the body.
  void _paintVerticalRun(
    Canvas canvas,
    TextRun run,
    double left,
    double top,
    double fontSize,
    Color fillColor,
    String baseKey,
    Rect rect,
    double shadowX,
    double shadowY,
    int shadowColor,
    int outlineColor,
    double strokeWidth,
  ) {
    if (fontSize <= 0 || run.size <= 0) {
      return;
    }
    final scale = fontSize / run.size;
    final columnHeight =
        run.width > 0 ? run.width * scale : math.max(0.0, rect.bottom - top);
    if (columnHeight <= 0) {
      return;
    }
    final bottom = top + columnHeight;
    final family = run.fontFamily.isEmpty ? null : run.fontFamily;
    final weight = run.bold ? FontWeight.bold : FontWeight.normal;
    final style = TextStyle(
      fontSize: fontSize,
      fontFamily: family,
      fontWeight: weight,
    );
    final shadowStyle =
        (shadowX != 0 || shadowY != 0) && (shadowColor >> 24) != 0
            ? style.copyWith(color: Color(shadowColor))
            : null;
    final outlineStyle = (outlineColor >> 24) != 0
        ? style.copyWith(
            foreground: Paint()
              ..style = PaintingStyle.stroke
              ..strokeWidth = strokeWidth
              ..color = Color(outlineColor),
          )
        : null;
    final fillStyle = style.copyWith(color: fillColor);
    var x = left;
    var cursorY = top;
    for (final rune in run.text.runes) {
      if (cursorY >= bottom) {
        x -= fontSize;
        cursorY = top;
      }
      final ch = String.fromCharCode(rune);
      if (ch == '\n') {
        x -= fontSize;
        cursorY = top;
        continue;
      }
      final key = '$baseKey\u0000v\u0000$ch';
      if (shadowStyle != null) {
        _textLayoutCache
            .layout(ch, shadowStyle, double.infinity, '$key\u0000s$shadowColor')
            .paint(canvas, Offset(x + shadowX, cursorY + shadowY));
      }
      if (outlineStyle != null) {
        _textLayoutCache
            .layout(ch, outlineStyle, double.infinity,
                '$key\u0000o$outlineColor\u0000$strokeWidth')
            .paint(canvas, Offset(x, cursorY));
      }
      if ((fillColor.toARGB32() >> 24) != 0) {
        _textLayoutCache
            .layout(ch, fillStyle, double.infinity,
                '$key\u0000f${fillColor.toARGB32()}')
            .paint(canvas, Offset(x, cursorY));
      }
      cursorY += fontSize;
    }
  }

  /// 在引擎坐标系的画布上绘制文字层（清单模式与位图模式共用同一套排版）。
  ///
  /// 与位图模式的文字绘制口径一致：按 contain 映射到屏幕，用引擎给的
  /// 基线坐标，绝不二次取整。
  void _paintRunsOnViewport(Canvas canvas, Size size, int viewW, int viewH) {
    if (runs.isEmpty || viewW <= 0 || viewH <= 0) {
      return;
    }
    // 位图路径没有可合并的 op 流，但 run 之间仍按引擎排序器稳定排序
    // （相同排序器保持原列表顺序）。wipeOld 是给清单离屏 pass 的旧场景
    // 快照，位图路径没有离屏 pass，画出来只会和正文重叠。
    final orderedRuns =
        stableSortedRuns(runs.where((run) => !run.wipeOld).toList(growable: false));
    final fitted = applyBoxFit(
      BoxFit.contain,
      Size(viewW.toDouble(), viewH.toDouble()),
      size,
    );
    final rect = Alignment.center.inscribe(fitted.destination, Offset.zero & size);
    final scale = rect.width / viewW;
    if (scale <= 0) {
      return;
    }
    canvas.save();
    canvas.clipRect(rect);
    try {
      for (final run in orderedRuns) {
        _paintRun(canvas, run, rect, scale);
      }
    } finally {
      canvas.restore();
      _textLayoutCache.flushRetired();
    }
  }

  @override
  bool shouldRepaint(FramePainter oldDelegate) =>
      oldDelegate.image != image ||
      oldDelegate.drawList != drawList ||
      !listEquals(oldDelegate.runs, runs);
}

class FrameView extends StatefulWidget {
  final Uint8List? bytes;
  final int width;
  final int height;

  /// 位图内容号：只有像素真的变了才自增（见 FrameData.bitmap）。像素缓冲会被合成侧
  /// 复用，所以不能用对象身份判断"同不同一张图"。
  final int bitmap;
  final bool bgra;

  /// 与 [bytes] 同批发布的文字覆盖层；画在帧位图之上。
  final List<TextRun> runs;

  /// 解码忙闲回报（可选）：合成侧据此做背压，解码没跑完就不去要新帧。
  final ValueChanged<bool>? onDecoding;

  /// 这一帧的发布代次（[FrameData.generation]）；0 = 未知。
  final int generation;

  /// 该代次的画面已真正画到屏幕上时上报（同一次绘制的下一帧回调）。
  ///
  /// 与 [onDecoding] 不同：解码结束只是"能画了"，本回调代表"已经画上了"。
  /// 回退位图必须等对应 bitmap 的解码被接受（或确认复用）后才上报；清单路径
  /// 在提交后立即上报。播放通道用它放行下一条离散输入。
  final ValueChanged<int>? onPainted;

  /// GPU 合成清单（非空表示这一帧走清单路径，此时 [bytes] 为空）。
  final KzDrawList? drawList;

  /// 清单模式的纹理缓存。
  final KzTextureCache? textureCache;

  /// 外字资产读取回调（可选）：给资产名（引擎内相对路径），返回已解码的图片。
  ///
  /// 为什么由调用方注入而不是 FrameView 自己读：读资产要跨 isolate 调引擎 RPC，
  /// 而 FrameView 是纯 UI 组件（拿不到 Riverpod container）。播放页持有 bridge，
  /// 由它把回调传下来，职责边界更清楚。
  final Future<ui.Image?> Function(String asset)? loadGlyphImage;

  const FrameView(
      {super.key,
      required this.bytes,
      required this.width,
      required this.height,
      this.bitmap = 0,
      this.bgra = false,
      this.runs = const <TextRun>[],
      this.loadGlyphImage,
      this.drawList,
      this.textureCache,
      this.generation = 0,
      this.onDecoding,
      this.onPainted});

  @override
  State<FrameView> createState() => _FrameViewState();
}

class _FrameViewState extends State<FrameView> {
  ui.Image? _image;
  int? _decodedBitmap;
  /// 当前生效的清单（非空 = 清单模式）。
  KzDrawList? _imageDrawList;
  /// 组合成缓存（离屏 pass 的 ui.Image，跨帧复用）。
  final Map<int, ui.Image> _offscreenCache = <int, ui.Image>{};
  Uint8List? _pending;
  int _pendingWidth = 0;
  int _pendingHeight = 0;
  int _pendingBitmap = 0;
  int _pendingGeneration = 0;
  bool _pendingBgra = false;
  // 解码是异步的：文字必须和同一帧的位图一起上屏，不能跟着 widget 立刻更新，
  // 否则新文字会先画在旧画面上错开一拍。
  List<TextRun> _pendingRuns = const <TextRun>[];
  List<TextRun> _imageRuns = const <TextRun>[];
  // 外字图像缓存（资产名 → 已解码图）。外字的像素来自资产图片而不是字体，
  // 必须在这里先解码好，painter 才能同步把它贴上去。
  final Map<String, ui.Image> _glyphImages = <String, ui.Image>{};
  final Set<String> _glyphLoading = <String>{};
  bool _decoding = false;
  bool _reported = false;
  // 回调缓存一份：解码 await 回来时 State 可能已经 dispose，那时不能再读 widget。
  ValueChanged<bool>? _onDecoding;
  ValueChanged<int>? _onPainted;
  // 已经显示、等待下一帧回调确认"已画上"的最大代次。同一帧里可能连续提交
  // 几次，只报最新的那次（绘制回调时屏幕上就是最新内容）。
  int _paintedPending = 0;

  /// 画面已经落到屏幕（setState 提交或解码结果被接受）后，在下一帧回调里
  /// 上报该代次。为什么不是立即回调：此刻只是配置好了 painter，真正的
  /// 光栅化发生在下一次绘制；提前放行输入会让下一句插在上一句画面之前。
  void _queuePainted(int generation) {
    if (generation <= 0 || generation <= _paintedPending) {
      return;
    }
    _paintedPending = generation;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final generation = _paintedPending;
      if (!mounted || generation <= 0) {
        return;
      }
      _paintedPending = 0;
      _onPainted?.call(generation);
    });
  }

  @override
  void initState() {
    super.initState();
    _onDecoding = widget.onDecoding;
    _onPainted = widget.onPainted;
    _maybeDecode();
  }

  @override
  void didUpdateWidget(FrameView oldWidget) {
    super.didUpdateWidget(oldWidget);
    _onDecoding = widget.onDecoding;
    _onPainted = widget.onPainted;
    _maybeDecode();
  }

  @override
  void dispose() {
    // 解码还在飞时销毁：这里先把忙标记归零，_decodeLoop 的 finally 再报一次就是空操作，
    // 否则合成侧要等 _decodeStuckMs 兜底才恢复出帧。
    _report(false);
    _image?.dispose();
    _image = null;
    // 外字图像也是 ui.Image，同样要在页面退出时释放（否则每次进出播放页
    // 都漏掉一批已解码的外字位图）。
    for (final glyph in _glyphImages.values) {
      glyph.dispose();
    }
    _glyphImages.clear();
    // 清单模式的离屏组纹理同样要释放（每帧可能新建几十张）。
    for (final img in _offscreenCache.values) {
      img.dispose();
    }
    _offscreenCache.clear();
    super.dispose();
  }

  void _report(bool value) {
    if (value == _reported) {
      return;
    }
    _reported = value;
    _onDecoding?.call(value);
  }

  void _maybeDecode() {
    // 清单模式：没有位图要解码，直接换画（纹理已在缓存里）。
    //
    // 这是整个 GPU 合成架构的收益落地点——位图路径每帧要解 3.7MB，
    // 清单路径通常一帧不落（稳态下纹理像素 0–2 张变化）。
    if (widget.drawList != null) {
      _imageDrawList = widget.drawList;
      _imageRuns = widget.runs;
      _pending = null;
      _pendingRuns = widget.runs;
      unawaited(_ensureGlyphImages(widget.runs));
      // 清单模式不需要整屏位图：把位图路径留下的那张释放掉，否则它在整个
      // 播放期间白占 3.7MB×N 显存，且 painter 会优先用 drawList 而永远不用它。
      if (_image != null) {
        _image?.dispose();
        _image = null;
        _decodedBitmap = null;
      }
      if (mounted) {
        setState(() {});
        // 清单路径没有异步解码：提交即已在绘制队列里，下一帧回调确认上屏。
        _queuePainted(widget.generation);
      }
      return;
    }
    _pending = widget.bytes;
    _pendingWidth = widget.width;
    _pendingHeight = widget.height;
    _pendingBitmap = widget.bitmap;
    _pendingGeneration = widget.generation;
    _pendingBgra = widget.bgra;
    _pendingRuns = widget.runs;
    if (_decoding) {
      return;
    }
    unawaited(_decodeLoop());
  }

  // 解码是 UI isolate 的重活（3.7MB RGBA → ui.Image）；串行且只保留最新帧，
  // 防止角色 CG 连续变化时解码队列把 UI 堵死。忙标记的进入/退出成对出现
  // （_decoding 只在循环外沿置位，_report 在函数入口与 finally 各一次），
  // 中途 return/continue 都不会漏报。
  Future<void> _decodeLoop() async {
    _decoding = true;
    _report(true);
    try {
      while (mounted) {
        final bytes = _pending;
        if (bytes == null) {
          return;
        }
        // 位图没换（只换了文字）：不必重新解码。缓冲会被复用，所以按 bitmap 号比，
        // 不能按 Uint8List 身份比。
        if (_pendingBitmap == _decodedBitmap && _image != null) {
          final generation = _pendingGeneration;
          if (!identical(_pendingRuns, _imageRuns)) {
            _imageRuns = _pendingRuns;
            unawaited(_ensureGlyphImages(_pendingRuns));
            if (mounted) {
              setState(() {});
            }
          }
          _pending = null;
          // 只换文字：位图已画过，文字也已随本次 setState 提交；同样要等
          // 下一帧回调才算"画上"（文字-only 的收尾帧常走这条）。
          if (mounted) {
            _queuePainted(generation);
          }
          return;
        }
        final width = _pendingWidth;
        final height = _pendingHeight;
        if (width <= 0 || height <= 0) {
          _decodedBitmap = _pendingBitmap;
          _pending = null;
          _imageRuns = _pendingRuns;
          unawaited(_ensureGlyphImages(_pendingRuns));
          final old = _image;
          _image = null;
          old?.dispose();
          if (mounted) {
            setState(() {});
            _queuePainted(_pendingGeneration);
          }
          return;
        }
        // 记下这次要解的是哪一版位图：解码期间 _pendingBitmap 可能被新帧改掉，
        // 回来时按它判断"这张图是不是已经过时了"。
        final decodedBitmap = _pendingBitmap;
        final ui.Image img;
        try {
          img = await decodeRgbaImage(bytes, width, height,
              pixelFormat: _pendingBgra ? ui.PixelFormat.bgra8888 : ui.PixelFormat.rgba8888);
        } catch (_) {
          if (_pendingBitmap == decodedBitmap) {
            _pending = null;
            return;
          }
          continue;
        }
        if (!mounted) {
          img.dispose();
          return;
        }
        // 解码期间又来了更新的帧：丢弃旧图，继续解码最新帧，避免排队。
        if (_pending == null || _pendingBitmap != decodedBitmap) {
          img.dispose();
          continue;
        }
        // 接受这张图，但不在这里清 _pending：解码期间可能又来了"只换文字"的发布
        // （逐字显示时位图不变），那一批 runs 必须跟着同一张位图上屏。
        // 回到循环顶部按 bitmap 号判断：位图没变就只更新文字，变了就再解一张。
        final old = _image;
        _image = img;
        _imageDrawList = null;
        _imageRuns = _pendingRuns;
        unawaited(_ensureGlyphImages(_imageRuns));
        _decodedBitmap = decodedBitmap;
        old?.dispose();
        setState(() {});
      }
    } finally {
      _decoding = false;
      _report(false);
    }
  }

  // _ensureGlyphImages 预取本帧出现的外字图像。
  //
  // 只解码还没缓存过的资产（外字在会话内反复出现，重复解码会把 UI 线程拖慢）；
  // 失败时记一条空占位避免每帧重试同一个坏资产。解码完成后只需要一次
  // setState —— painter 通过 glyphImages 表读到新图。
  Future<void> _ensureGlyphImages(List<TextRun> runs) async {
    final loader = widget.loadGlyphImage;
    if (loader == null) {
      return;
    }
    var added = false;
    for (final run in runs) {
      if (!run.isImage || _glyphImages.containsKey(run.image) || !_glyphLoading.add(run.image)) {
        continue;
      }
      ui.Image? image;
      try {
        image = await loader(run.image);
      } finally {
        _glyphLoading.remove(run.image);
      }
      if (image == null) {
        continue;
      }
      if (!mounted) {
        image.dispose();
        return;
      }
      _glyphImages[run.image] = image;
      added = true;
    }
    if (added && mounted) {
      setState(() {});
    }
  }

  @override
  Widget build(BuildContext context) {
    // RepaintBoundary：位图换帧只重绘自己这一层，不连累 Stack 里的兄弟控件
    // （文本框、按钮、overlay）重新光栅化。
    return RepaintBoundary(
      child: CustomPaint(
        painter: FramePainter(
          _image,
          runs: _imageRuns,
          glyphImages: _glyphImages,
          drawList: _imageDrawList,
          textureCache: widget.textureCache,
          offscreenCache: _offscreenCache,
        ),
      ),
    );
  }
}

/// 播放页的帧视图：位图由 [FrameBus] 驱动，帧到达只重建这一个 widget。
///
/// 以前播放页在 playerProvider 上 select(frameBytes)，每合成一帧就通知一次全局
/// state，播放页所有订阅者都得重算一遍选择器；拆出 FrameBus 后这条路径只走
/// ValueNotifier，不经过 Riverpod。
class FrameSourceView extends StatefulWidget {
  final FrameBus bus;

  /// 外字资产读取（可选，见 FrameView.loadGlyphImage）。
  final Future<ui.Image?> Function(String asset)? loadGlyphImage;

  /// GPU 清单模式的纹理缓存（由 PlayerNotifier 持有并跨帧复用）。
  final KzTextureCache? textureCache;

  const FrameSourceView(
      {super.key, required this.bus, this.loadGlyphImage, this.textureCache});

  @override
  State<FrameSourceView> createState() => _FrameSourceViewState();
}

class _FrameSourceViewState extends State<FrameSourceView> {
  FrameData? _frame;
  int _generation = 0;

  @override
  void initState() {
    super.initState();
    _frame = widget.bus.frame.value;
    _generation = _frame?.generation ?? 0;
    widget.bus.frame.addListener(_onFrame);
  }

  @override
  void didUpdateWidget(FrameSourceView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.bus == widget.bus) {
      return;
    }
    oldWidget.bus.frame.removeListener(_onFrame);
    _frame = widget.bus.frame.value;
    _generation = _frame?.generation ?? 0;
    widget.bus.frame.addListener(_onFrame);
  }

  @override
  void dispose() {
    // 监听挂在 bus 上（不是本 widget 上），必须显式摘掉，否则 bus 会一直持有
    // 已销毁 State 的回调。
    widget.bus.frame.removeListener(_onFrame);
    super.dispose();
  }

  void _onFrame() {
    final next = widget.bus.frame.value;
    if (identical(next, _frame) ||
        (next != null && next.generation == _generation)) {
      return;
    }
    _generation = next?.generation ?? 0;
    if (!mounted) {
      _frame = next;
      return;
    }
    setState(() {
      _frame = next;
    });
  }

  @override
  Widget build(BuildContext context) {
    final frame = _frame;
    final textureId = frame?.textureId;
    if (frame != null && textureId != null) {
      return SizedBox.expand(
        child: ColoredBox(
          color: const Color(0xff000000),
          child: FittedBox(
            fit: BoxFit.contain,
            child: SizedBox(
              width: frame.width.toDouble(),
              height: frame.height.toDouble(),
              child: Texture(textureId: textureId, filterQuality: FilterQuality.low),
            ),
          ),
        ),
      );
    }
    return FrameView(
      bytes: frame?.bytes,
      width: frame?.width ?? 0,
      height: frame?.height ?? 0,
      bitmap: frame?.bitmap ?? 0,
      bgra: frame?.bgra ?? false,
      runs: frame?.runs ?? const <TextRun>[],
      onDecoding: widget.bus.setDecoding,
      // 只有真正画到屏幕的代次才回报给 FrameBus：播放通道的输入屏障拿它
      // 作为"上一句真的上屏"的判据（仅发布不够）。
      generation: frame?.generation ?? 0,
      onPainted: widget.bus.markPainted,
      loadGlyphImage: widget.loadGlyphImage,
      drawList: frame?.drawList,
      textureCache: widget.textureCache,
    );
  }
}

/// 解码任意图片字节（PNG/JPEG/BMP…）成 [ui.Image]。
///
/// 用于外字资产：它们的编码由游戏发行方决定（多为 PNG，也可能 BMP），
/// 让 Flutter 的通用 codec 自己识别，比在这里按魔数分支更可靠。
///
/// 与 [decodeRgbaImage] 的区别：那条走的是"引擎已解好的 RGBA 原始像素"
/// 路径（ImageDescriptor.raw），这条走的是"压缩图片字节"路径（instantiateImageCodec）。
Future<ui.Image> decodeFlutterImage(Uint8List bytes) async {
  final codec = await ui.instantiateImageCodec(bytes);
  try {
    final frame = await codec.getNextFrame();
    return frame.image;
  } finally {
    codec.dispose();
  }
}
