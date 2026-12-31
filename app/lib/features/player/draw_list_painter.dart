/// GPU 合成：纹理缓存 + 绘制清单执行。
///
/// 这一层取代了原来的 `FramePainter`（它只画一张整屏位图）。新职责：
///
///   1. **纹理缓存**：按 TexID 存已解码的 `ui.Image`。资产图解码一次就常驻
///      显存（VN 里同一张背景/立绘会反复出现几百帧）；引擎只在像素变化时
///      重传（36KB/帧 vs 位图路径 3600KB/帧）。
///   2. **离屏 pass**：用 `saveLayer` 让 GPU 合成组（原来这是 CPU 逐像素
///      混合 92 万像素的活）。
///   3. **屏幕 pass**：按清单顺序 `drawImageRect`，混合模式走 Flutter 原生
///      或一个统一的 shader（引擎的混合公式不是 Photoshop 的，必须自己算）。
///
/// 坐标约定：清单里所有几何量都是**引擎像素、已 round 成整数**，到了这里
/// 只做一次 `contain` 缩放到屏幕，绝不二次取整。
library;

import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import 'draw_list.dart';
import 'draw_list_texture_policy.dart';
import 'draw_list_transition.dart';
import 'frame_channel.dart';

/// 排序器比较：先 order 后 layer（与 Go 侧 stage.CompareSorter 同口径）。
int compareKzSorter(int aOrder, int aLayer, int bOrder, int bLayer) {
  if (aOrder != bOrder) {
    return aOrder < bOrder ? -1 : 1;
  }
  if (aLayer != bLayer) {
    return aLayer < bLayer ? -1 : 1;
  }
  return 0;
}

/// 优先使用引擎给出的树遍历顺序；旧协议按 (order, layer) 稳定排序。
///
/// Dart 的 List.sort 不稳定；相同排序器的 run 必须保持引擎给出的原始顺序
/// （MWND 窗口的 name/body/ruby、同一节点的多个字形），所以用下标打破平局。
List<TextRun> stableSortedRuns(List<TextRun> runs) {
  final useSequence = runs.every((run) => run.seq > 0);
  final indexed = List<int>.generate(runs.length, (i) => i);
  indexed.sort((a, b) {
    if (useSequence) {
      final sequence = runs[a].seq.compareTo(runs[b].seq);
      if (sequence != 0) return sequence;
      if (runs[a].seqBefore != runs[b].seqBefore) {
        return runs[a].seqBefore ? -1 : 1;
      }
    }
    final c = compareKzSorter(
        runs[a].order, runs[a].layer, runs[b].order, runs[b].layer);
    return c != 0 ? c : a.compareTo(b);
  });
  return [for (final i in indexed) runs[i]];
}

/// 合并比较：DFS 序号优先，同序号再比 (order, layer)。
///
/// 两条流来自同一棵树：op 的 seq 是它在展平 sprite 流里的 1-based 下标，
/// run 的 seq 是所属对象组首个 sprite 的同一下标（组没有 sprite 时
/// [TextRun.seqBefore] 置位，run 排在同序号 op 之前）。seq 缺失（0）时退回
/// 旧的纯排序器比较，行为与之前一致。
int compareRunToOp(TextRun run, KzDrawOp op) {
  final seq = run.seq;
  if (seq > 0 && op.seq > 0) {
    if (seq != op.seq) {
      return seq < op.seq ? -1 : 1;
    }
    if (run.seqBefore) {
      return -1;
    }
  }
  return compareKzSorter(run.order, run.layer, op.order, op.layer);
}

/// 一个 run 在某一趟 op 流里的落点：返回该 run 应插到哪个 op 之前
/// （ops.length 表示画在最后一个 op 之后）。纯函数，供单元测试直接验证。
List<int> planTextSlots(List<KzDrawOp> ops, List<TextRun> runs) {
  final slots = List<int>.filled(runs.length, ops.length);
  var next = 0;
  for (var i = 0; i < ops.length && next < runs.length; i++) {
    final op = ops[i];
    if (op.kind != KzDrawOpKind.layer && op.kind != KzDrawOpKind.solid &&
        op.fxMode != 3000 && op.fxMode != 3001) {
      // 组/过渡 op 是屏障：文字只与真实 sprite 比较，不会被排到转场之前。
      continue;
    }
    while (next < runs.length && compareRunToOp(runs[next], op) < 0) {
      slots[next++] = i;
    }
  }
  return slots;
}

/// 把一帧的文字分派到各趟 pass。
///
/// 普通清单：全部文字进屏幕 pass，与该 pass 的 op 合并排序。
/// Siglus WIPE 清单的形状固定为 [旧场景离屏, 新场景离屏, 屏幕/over]：
///   - under 文字同时进两个场景（原版 under 层也被复制进两侧）；
///   - target 文字进新场景；带 wipeOld 的旧场景文字进旧场景（真实交叉淡化）；
///   - over 文字进屏幕 pass，画在转场之后；
///   - 没有分区信息（旧引擎）时保持旧行为：全部画在最上面。
Map<int, List<TextRun>> planPassRuns(KzDrawList dl, List<TextRun> runs) {
  final out = <int, List<TextRun>>{};
  if (runs.isEmpty) {
    return out;
  }
  final sorted = stableSortedRuns(runs);
  final screen = _screenPassIndex(dl);
  if (screen < 0) {
    return out;
  }
  if (!_isSiglusWipeShape(dl)) {
    // No recognised wipe: old-scene snapshot runs would just duplicate the
    // current text, so drop them.
    out[screen] = [
      for (final run in sorted)
        if (!run.wipeOld) run
    ];
    return out;
  }
  final oldScene = <TextRun>[];
  final newTarget = <TextRun>[];
  final over = <TextRun>[];
  for (final run in sorted) {
    if (run.wipeOld) {
      // Pre-wipe snapshot: only the target band is kept by the engine.
      oldScene.add(run);
      continue;
    }
    switch (run.wipePartition) {
      case 1: // under: shared by both scenes
        oldScene.add(run);
        newTarget.add(run);
      case 2: // target
        newTarget.add(run);
      case 3: // over
        over.add(run);
      default:
        // 旧引擎没有分区字段：保持"文字在最上面"的旧行为。
        over.add(run);
    }
  }
  out[0] = oldScene;
  out[1] = newTarget;
  out[screen] = over;
  return out;
}

int _screenPassIndex(KzDrawList dl) {
  for (var i = dl.passes.length - 1; i >= 0; i--) {
    if (!dl.passes[i].offscreen) {
      return i;
    }
  }
  return -1;
}

/// Siglus WIPE 的清单形状。
///
/// 不能只看 [KzDrawList.hasTransitions]：基础淡入淡出（wipe type 0/1/2）的屏幕
/// 趟只有两个 group op，没有 transition。因此按引擎写出的结构识别：
///   - 恰好三趟 pass：前两趟离屏、最后一趟屏幕；
///   - 两趟离屏的目标 ID 是 buildDrawList 固定的 MaxUint32 / MaxUint32-1；
///   - 屏幕趟以旧场景 group 开头，第二个是 group（基础淡化）或 transition。
bool _isSiglusWipeShape(KzDrawList dl) {
  if (dl.passes.length != 3) {
    return false;
  }
  final old = dl.passes[0];
  final front = dl.passes[1];
  final screen = dl.passes[2];
  if (!old.offscreen || !front.offscreen || screen.offscreen) {
    return false;
  }
  const maxU32 = 0xFFFFFFFF;
  if (old.texId != maxU32 || front.texId != maxU32 - 1) {
    return false;
  }
  if (screen.ops.length < 2) {
    return false;
  }
  final first = screen.ops[0];
  final second = screen.ops[1];
  if (first.kind != KzDrawOpKind.group) {
    return false;
  }
  return second.kind == KzDrawOpKind.group ||
      second.kind == KzDrawOpKind.transition;
}

/// 原生烘焙在上传边界转换成预乘 BGRA；这里按相同像素格式呈现，不再乘 alpha。
Future<ui.Image> decodeBgra(Uint8List bgra, int width, int height) async {
  final buffer = await ui.ImmutableBuffer.fromUint8List(bgra);
  ui.ImageDescriptor? descriptor;
  try {
    descriptor = ui.ImageDescriptor.raw(
      buffer,
      width: width,
      height: height,
      pixelFormat: ui.PixelFormat.bgra8888,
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

/// 纹理缓存：保留屏幕工作集，以及有限的近期历史，避免安卓长会话显存持续增长。
class KzTextureCache {
  final Map<int, ui.Image> _images = <int, ui.Image>{};
  final Map<int, int> _revs = <int, int>{};
  final transition = KzTransitionShader();
  bool _disposed = false;
  int _bytes = 0;
  static const _budget = 96 << 20;

  /// 取一张纹理（未就绪返回 null，调用方跳过这一层）。
  ui.Image? operator [](int texId) => _images[texId];

  /// 已缓存多少张（诊断用）。
  int get length => _images.length;

  /// 收下一张新解码的纹理（同 ID 覆盖旧的并释放旧图）。
  void put(int texId, int rev, ui.Image image) {
    if (_disposed) {
      image.dispose();
      return;
    }
    _remove(texId);
    _images[texId] = image;
    _bytes += image.width * image.height * 4;
    _revs[texId] = rev;
  }

  void _remove(int id) {
    final image = _images.remove(id);
    _revs.remove(id);
    if (image != null) {
      _bytes -= image.width * image.height * 4;
      image.dispose();
    }
  }

  void retainFrame(KzDrawList list) {
    if (_bytes <= _budget) {
      return;
    }
    final live = kzPresentedTextureIds(list);
    for (final id in _images.keys.toList()) {
      if (!live.contains(id)) {
        _remove(id);
        if (_bytes <= _budget) {
          break;
        }
      }
    }
  }

  /// 该 ID 的当前修订号（0 = 未缓存）。
  int revOf(int texId) => _revs[texId] ?? 0;

  /// 释放全部（播放页退出时调用；漏掉会每次进出漏一批 ui.Image）。
  void dispose() {
    _disposed = true;
    transition.dispose();
    for (final image in _images.values) {
      image.dispose();
    }
    _images.clear();
    _revs.clear();
    _bytes = 0;
  }
}

/// 把 9 种引擎混合模式映射到 Flutter 的等价物。
///
/// **注意**：引擎的 Multiply/Screen/Lighten/Darken/Difference/Exclusion
/// 在 CPU 实现里**忽略源 alpha**（只有 sa==0 时提前返回），而 Flutter 的
/// 对应 `BlendMode` 是 pre-multiplied alpha 语义——直接映射会有可见偏差。
/// Stage 1 先用 Flutter 原生模式（对绝大多数场景足够），后续换成统一 shader
/// 来实现逐像素一致（见 blend 公式的参考实现）。
BlendMode blendModeOf(KzBlend b) => switch (b) {
      KzBlend.normal => BlendMode.srcOver,
      KzBlend.add => BlendMode.plus,
      KzBlend.multiply => BlendMode.multiply,
      KzBlend.screen => BlendMode.screen,
      KzBlend.lighten => BlendMode.lighten,
      KzBlend.darken => BlendMode.darken,
      KzBlend.difference => BlendMode.difference,
      KzBlend.exclusion => BlendMode.exclusion,
      // Subtract 在 Flutter 里没有等价物；用 difference 近似（差异很小，
      // 且该模式在语料里几乎不出现）。
      KzBlend.subtract => BlendMode.difference,
      KzBlend.siglusSubtract => BlendMode.plus,
    };

/// 执行一份绘制清单。
///
/// [offscreen] 缓存离屏 pass 的结果（组合成）。组的像素每帧重算，但
/// **不需要回传给引擎**——它只是 GPU 内部的一个中间纹理。
///
/// [runs] 与 [paintText] 是可选文字层：给了就把文字按 (order, layer) 合并
/// 进同一趟 pass 的 op 流（WIPE 时按分区放进旧/新场景离屏 pass 或转场之后），
/// 没给则行为与旧版完全一致。
void paintDrawList(
  Canvas canvas,
  Size size,
  KzDrawList dl,
  KzTextureCache textures,
  Map<int, ui.Image> offscreenCache, {
  List<TextRun> runs = const <TextRun>[],
  void Function(Canvas canvas, TextRun run)? paintText,
}) {
  // 画布与清单尺寸的 contain 映射（与位图路径的 BoxFit.contain 同一口径，
  // 否则留边/裁切时图层会和文字层错位）。
  final fitted = applyBoxFit(
    BoxFit.contain,
    Size(dl.width.toDouble(), dl.height.toDouble()),
    size,
  );
  final rect = Alignment.center.inscribe(fitted.destination, Offset.zero & size);
  final scale = dl.width > 0 ? rect.width / dl.width : 1.0;
  if (scale <= 0) {
    return;
  }

  canvas.save();
  canvas.translate(rect.left, rect.top);
  canvas.scale(scale);
  final canvasRect = Rect.fromLTWH(0, 0, dl.width.toDouble(), dl.height.toDouble());
  canvas.clipRect(canvasRect, doAntiAlias: false);
  try {
    final clearColor = Color(dl.clear);
    if (clearColor.a > 0) {
      canvas.drawRect(canvasRect, Paint()..color = clearColor);
    }

    // 文字按 pass 分派：普通清单全进屏幕 pass；Siglus WIPE 的
    // [旧场景, 新场景, 屏幕] 三趟按 under/target/over 分区落位。
    final passRuns = planPassRuns(dl, paintText == null ? const <TextRun>[] : runs);

    // 新版清单只有屏幕 pass。旧版才需要计算尚未由引擎烘焙的离屏组。
    Set<int>? referenced;
    final rendered = <int>{};
    for (var i = 0; i < dl.passes.length; i++) {
      final p = dl.passes[i];
      if (!p.offscreen) {
        continue;
      }
      referenced ??= kzPresentedTextureIds(dl);
      if (!referenced.contains(p.texId) || textures[p.texId] != null) {
        continue;
      }
      final img = _renderOffscreen(p, dl, textures, offscreenCache,
          runs: passRuns[i] ?? const <TextRun>[], paintText: paintText);
      if (img != null) {
        offscreenCache.remove(p.texId)?.dispose();
        offscreenCache[p.texId] = img;
        rendered.add(p.texId);
      }
    }
    for (final id in offscreenCache.keys.toList()) {
      if (!rendered.contains(id)) {
        offscreenCache.remove(id)?.dispose();
      }
    }

    // 屏幕 pass：按 op 顺序叠加。
    for (var i = 0; i < dl.passes.length; i++) {
      final p = dl.passes[i];
      if (p.offscreen) {
        continue;
      }
      _paintOps(canvas, p.ops, textures, offscreenCache, dl.nearest,
          screenW: dl.width,
          screenH: dl.height,
          runs: passRuns[i] ?? const <TextRun>[],
          paintText: paintText);
    }
  } finally {
    canvas.restore();
  }
}

/// 渲染一个离屏 pass 到图片（组合成）。
///
/// 用 PictureRecorder + toImageSync：Impeller 会把它作为离屏渲染目标，
/// 实际合成在 GPU 上完成。这一步替代了原来 CPU 逐像素混合 92 万像素的
/// renderGroupPass（后者实测 5ms，GPU 这条路是 0.1ms 级）。
ui.Image? _renderOffscreen(
  KzDrawPass pass,
  KzDrawList dl,
  KzTextureCache textures,
  Map<int, ui.Image> offscreenCache, {
  List<TextRun> runs = const <TextRun>[],
  void Function(Canvas canvas, TextRun run)? paintText,
}) {
  if (pass.width <= 0 || pass.height <= 0) {
    return null;
  }
  final w = pass.width.toDouble();
  final h = pass.height.toDouble();
  final recorder = ui.PictureRecorder();
  final groupCanvas = Canvas(recorder, Rect.fromLTWH(0, 0, w, h));
  // 组清屏（引擎给的是 RGBA 顺序的 Clear，已换算成 0xAARRGGBB）。
  final clear = Color(pass.clear);
  if (clear.a > 0) {
    groupCanvas.drawRect(Rect.fromLTWH(0, 0, w, h), Paint()..color = clear);
  }
  // WIPE 场景趟里的文字必须画进离屏纹理：随后转场 shader 会把旧/新两张
  // 场景一起混合，文字因此和同分区的 sprite 一起被擦除，而不是浮在最上面。
  _paintOps(groupCanvas, pass.ops, textures, offscreenCache, dl.nearest,
      screenW: pass.width,
      screenH: pass.height,
      runs: runs,
      paintText: paintText);
  // 官方语义：组 RT 与屏幕的 alpha 最终强制不透明（引擎 alpha 写掩码）。
  // 不铺这一层的话，组外带半透明的层会因为 RT 的 alpha 而整体变淡
  // （与 CPU 合成器的 `pix[i]=255` 收尾不一致）。
  groupCanvas.drawRect(
    Rect.fromLTWH(0, 0, w, h),
    Paint()..blendMode = BlendMode.dstOver,
  );
  final picture = recorder.endRecording();
  try {
    return picture.toImageSync(pass.width, pass.height);
  } finally {
    picture.dispose();
  }
}

/// 按 op 顺序叠加，并把已排序的文字 run 合并进去。
///
/// 合并规则：只在真实 sprite op（layer/solid）之前插入更小的 run；
/// 组/过渡 op 是屏障，文字不会被排到转场之前。比较用 DFS 序号
/// （[compareRunToOp]），因此子树之间不会因为累积排序器回退而错位；
/// 同序号同排序器时 op 先画、文字后画（与原版"文字列表在 stage 对象树
/// 之后提交"一致）。
///
/// 已知限制：同一对象组内，文字只与组的首个 sprite 同序号，组内后续
/// sprite 仍按序号先后；旧场景快照的序号来自上一拍，统一停在旧 pass 末尾。
/// 图片 op 本身永不重排（本函数不改变 op 顺序），只影响文字的插入点。
void _paintOps(
  Canvas canvas,
  List<KzDrawOp> ops,
  KzTextureCache textures,
  Map<int, ui.Image> offscreenCache,
  bool nearest, {
  required int screenW,
  required int screenH,
  List<TextRun> runs = const <TextRun>[],
  void Function(Canvas canvas, TextRun run)? paintText,
}) {
  var next = 0;
  for (final op in ops) {
    final spriteOp =
        op.kind == KzDrawOpKind.layer || op.kind == KzDrawOpKind.solid ||
        op.fxMode == 3000 || op.fxMode == 3001;
    if (spriteOp && paintText != null) {
      while (next < runs.length && compareRunToOp(runs[next], op) < 0) {
        paintText(canvas, runs[next++]);
      }
    }
    if (op.blend == KzBlend.siglusSubtract) {
      // On an opaque target, max(dst - src, 0) equals
      // 1 - min((1 - dst) + src, 1). Limit both inversions to the sprite.
      final area = _spriteBounds(op);
      if (area.isEmpty) continue;
      final invert = Paint()
        ..color = const Color(0xffffffff)
        ..blendMode = BlendMode.difference
        ..isAntiAlias = false;
      canvas.save();
      canvas.clipRect(area, doAntiAlias: false);
      canvas.drawRect(area, invert);
      _paintOp(canvas, op, textures, offscreenCache, nearest,
          screenW: screenW, screenH: screenH);
      canvas.drawRect(area, invert);
      canvas.restore();
    } else {
      _paintOp(canvas, op, textures, offscreenCache, nearest,
          screenW: screenW, screenH: screenH);
    }
  }
  if (paintText != null) {
    while (next < runs.length) {
      paintText(canvas, runs[next++]);
    }
  }
}

Rect _spriteBounds(KzDrawOp op) {
  final matrix = op.affine;
  if (matrix == null) {
    return Rect.fromLTWH(op.x.toDouble(), op.y.toDouble(),
        op.w.abs().toDouble(), op.h.abs().toDouble());
  }
  final crop = op.source;
  final source = crop == null
      ? Rect.fromLTWH(0, 0, op.w.toDouble(), op.h.toDouble())
      : Rect.fromLTRB(crop[0].toDouble(), crop[1].toDouble(),
          crop[2].toDouble(), crop[3].toDouble());
  Offset transform(Offset p) => Offset(
        matrix[0] * p.dx + matrix[4] * p.dy + matrix[12],
        matrix[1] * p.dx + matrix[5] * p.dy + matrix[13],
      );
  final corners = [
    transform(source.topLeft),
    transform(source.topRight),
    transform(source.bottomLeft),
    transform(source.bottomRight),
  ];
  var left = corners.first.dx;
  var top = corners.first.dy;
  var right = left;
  var bottom = top;
  for (final point in corners.skip(1)) {
    left = point.dx < left ? point.dx : left;
    top = point.dy < top ? point.dy : top;
    right = point.dx > right ? point.dx : right;
    bottom = point.dy > bottom ? point.dy : bottom;
  }
  return Rect.fromLTRB(left.floorToDouble(), top.floorToDouble(),
      right.ceilToDouble(), bottom.ceilToDouble());
}

/// 画一条绘制项。
void _paintOp(
  Canvas canvas,
  KzDrawOp op,
  KzTextureCache textures,
  Map<int, ui.Image> offscreenCache,
  bool nearest, {
  int screenW = 0,
  int screenH = 0,
}) {
  // Shapes come with engine coordinates and color; the host only rasterizes.
  // Clip, alpha and blend are part of the op contract (Siglus solid rects
  // rely on all three), so honour them like every other op kind.
  if (op.kind == KzDrawOpKind.solid) {
    if (op.w > 0 && op.h > 0) {
      canvas.save();
      if (op.clip != null && op.clip!.length == 4) {
        canvas.clipRect(Rect.fromLTRB(
          op.clip![0].toDouble(), op.clip![1].toDouble(),
          op.clip![2].toDouble(), op.clip![3].toDouble(),
        ), doAntiAlias: false);
      }
      final alphaByte = (((op.color >> 24) & 0xFF) *
              op.alpha.clamp(0.0, 1.0))
          .round()
          .clamp(0, 255)
          .toInt();
      canvas.drawRect(
        Rect.fromLTWH(
            op.x.toDouble(), op.y.toDouble(), op.w.toDouble(), op.h.toDouble()),
        Paint()
          ..color = Color((alphaByte << 24) | (op.color & 0xFFFFFF))
          ..blendMode = blendModeOf(op.blend)
          ..isAntiAlias = false,
      );
      canvas.restore();
    }
    return;
  }
  // 查找顺序**必须先 textures 后 offscreenCache**：
  //
  // Go 侧对所有"渲染到纹理"的层（组离屏、CGACT 加工结果、COPY 快照）都做了
  // CPU 烘焙，并通过 Baked 段把真实像素传上来 → 存在 textures 里。
  // 而清单里的离屏 pass 的 ops 是空的（Copy/Image 不进 DrawOp），本地
  // _renderOffscreen 画出来的是**空白组**。若先查 offscreenCache，会用空白
  // 覆盖掉烘焙好的真实像素 —— 实测表现就是整屏黑。
  final image = textures[op.tex] ?? offscreenCache[op.tex];
  if (image == null) {
    // 纹理未就绪（异步解码中）：跳过这一层。宁可少画一层，也不要用
    // 占位色画错位（下一帧纹理会到，画面只是少一帧的过渡）。
    return;
  }
  final w = op.w.abs().toDouble();
  final h = op.h.abs().toDouble();
  if (w <= 0 || h <= 0) {
    return;
  }
  // 负尺寸 = 翻转：目标矩形先按正宽高摆放，再用缩放翻转。
  final dst = Rect.fromLTWH(op.x.toDouble(), op.y.toDouble(), w, h);
  final src = Rect.fromLTWH(
      0, 0, image.width.toDouble(), image.height.toDouble());

  canvas.save();
  if (op.clip != null && op.clip!.length == 4) {
    canvas.clipRect(Rect.fromLTRB(
      op.clip![0].toDouble(), op.clip![1].toDouble(),
      op.clip![2].toDouble(), op.clip![3].toDouble(),
    ), doAntiAlias: false);
  }
  final affine = op.affine;
  if (affine != null) {
    // Clip in screen coordinates first. Source rectangles stay in texture
    // pixels after applying the engine's transform.
    final bounds = op.source;
    final crop = bounds == null
        ? src
        : Rect.fromLTRB(bounds[0].toDouble(), bounds[1].toDouble(),
            bounds[2].toDouble(), bounds[3].toDouble());
    canvas.transform(affine);
    canvas.drawImageRect(image, crop, crop, Paint()
      ..blendMode = blendModeOf(op.blend)
      ..isAntiAlias = false
      ..filterQuality = FilterQuality.none
      ..color = Color.fromRGBO(255, 255, 255, op.alpha.clamp(0.0, 1.0)));
    canvas.restore();
    return;
  }
  if (op.kind != KzDrawOpKind.transition && (op.w < 0 || op.h < 0)) {
    // Ordinary images use the canvas matrix; psC flips integer engine pixels
    // in the fragment program so a mirrored pixel on a boundary agrees with Go.
    canvas.translate(dst.center.dx, dst.center.dy);
    canvas.scale(op.w < 0 ? -1 : 1, op.h < 0 ? -1 : 1);
    canvas.translate(-dst.center.dx, -dst.center.dy);
  }

  if (op.kind == KzDrawOpKind.transition) {
    final mask = textures[op.maskTex] ?? offscreenCache[op.maskTex];
    final shader = textures.transition.ready;
    if (mask != null && shader != null) {
      // Fragment uniforms follow the declaration order in engine_transition.frag.
      // The display list takes a snapshot for each draw, so one shader can be
      // reused for several transitions with different parameters in this frame.
      shader.setFloat(0, op.w.toDouble());
      shader.setFloat(1, op.h.toDouble());
      // Use the transition rectangle as the shader's local coordinate system.
      // Engine pixels then stay independent of letterboxing and device scale.
      canvas.translate(dst.left, dst.top);
      shader.setFloat(2, 0);
      shader.setFloat(3, 0);
      shader.setFloat(4, op.fade);
      shader.setFloat(5, op.ta.toDouble());
      shader.setFloat(6, op.alpha.clamp(0.0, 1.0));
      shader.setFloat(7, op.maskTransform.toDouble());
      shader.setFloat(8, image.width.toDouble());
      shader.setFloat(9, image.height.toDouble());
      shader.setFloat(10, mask.width.toDouble());
      shader.setFloat(11, mask.height.toDouble());
      // Fx families: maskTex slot is the old scene ("next"); options are
      // normalised against the logical screen size in the shader.
      shader.setFloat(12, op.fxMode.toDouble());
      for (var i = 0; i < 16; i++) {
        shader.setFloat(
            13 + i, i < op.fxParams.length ? op.fxParams[i] : 0.0);
      }
      shader.setFloat(29, (screenW > 0 ? screenW : w).toDouble());
      shader.setFloat(30, (screenH > 0 ? screenH : h).toDouble());
      shader.setImageSampler(0, image);
      shader.setImageSampler(1, mask);
      canvas.drawRect(
        Rect.fromLTWH(0, 0, w, h),
        Paint()
          ..shader = shader
          ..isAntiAlias = false,
      );
    } else {
      // No shader or no mask/next texture yet: draw the new scene plain
      // rather than dropping the layer (a missing layer reads as a black
      // frame; the next frame replaces this with the real transition).
      canvas.drawImageRect(
        image, src, dst,
        Paint()
          ..blendMode = blendModeOf(op.blend)
          ..isAntiAlias = !nearest
          ..filterQuality = nearest ? FilterQuality.none : FilterQuality.low
          ..color = Color.fromRGBO(255, 255, 255, op.alpha.clamp(0.0, 1.0)),
      );
    }
  } else {
    canvas.drawImageRect(
      image, src, dst,
      Paint()
        ..blendMode = blendModeOf(op.blend)
        // 普通 tile 也必须关掉边缘抗锯齿：清单几何是引擎像素、已 round 成
        // 整数，抗锯齿会在相邻层/图块接缝处留下半透明描边。nearest 时同样
        // 不插值，两种情况统一用 isAntiAlias = !nearest。
        ..isAntiAlias = !nearest
        ..filterQuality = nearest ? FilterQuality.none : FilterQuality.low
        ..color = Color.fromRGBO(255, 255, 255, op.alpha.clamp(0.0, 1.0)),
    );
  }
  canvas.restore();
}
