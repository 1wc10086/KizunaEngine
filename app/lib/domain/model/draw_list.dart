/// GPU 合成清单的 Dart 侧模型与解析。
///
/// 对应 Go 侧 `core/drawlist.go` 与 `capi/drawlist_wire.go`。设计意图：
///
///   - 引擎（Go）只给"画什么"——图层几何、alpha、混合模式、纹理引用；
///   - 纹理像素只在**变化时**上传（实测 36KB/帧，位图路径是 3600KB/帧）；
///   - 屏幕合成完全由 Impeller（原生 GPU）执行，CPU 不再逐像素混合。
///
/// 与位图路径的坐标约定完全一致：所有几何量都是**引擎像素且已 round 成整数**，
/// 宿主不得再次取整，否则累积误差会让立绘与对话框错位。
library;

import 'dart:typed_data';

/// 纹理种类（对应 Go 侧 core.TexKind）。
enum KzTexKind {
  asset, // 解码后的资产图（常驻显存）
  solid, // 1×1 实色（Layer.Fill 或 CG[FILE=""]）
  offscreen, // 组离屏合成结果
  snapshot, // COPY/COPY2 冻结快照
  movie; // 平台解码的影片帧

  static KzTexKind fromValue(int v) => switch (v) {
        0 => KzTexKind.asset,
        1 => KzTexKind.solid,
        2 => KzTexKind.offscreen,
        3 => KzTexKind.snapshot,
        _ => KzTexKind.movie,
      };
}

/// 一张纹理的来历。
class KzTexDesc {
  final int id;
  final KzTexKind kind;

  /// 资产键（引擎已做过扩展名探测，宿主直接按它读图）。
  final String asset;
  final int width;
  final int height;

  /// 实色 0xAARRGGBB（kind == solid 时有效）。
  final int rgba;

  /// 快照号（kind == snapshot 时宿主按它缓存）。
  final int copyId;

  /// 内容修订号：offscreen 每帧可能变化，宿主按 (id, rev) 缓存。
  final int rev;

  /// CG[FILE=""] 的 1×1 空白面读法：true = 透明（像素运算源口径），
  /// false = 不透明黑（直接绘制口径）。见 Go 侧 DIV-GFX-085 的注释。
  final bool blankAsTransparent;

  const KzTexDesc({
    required this.id,
    required this.kind,
    this.asset = '',
    this.width = 0,
    this.height = 0,
    this.rgba = 0,
    this.copyId = 0,
    this.rev = 0,
    this.blankAsTransparent = false,
  });
}

/// 绘制项种类。
enum KzDrawOpKind { layer, group, transition, solid }

/// 混合模式（引擎侧已过 EngineEffective 归约，这里只处理真实生效的 9 种）。
enum KzBlend {
  normal,
  add,
  subtract,
  multiply,
  screen,
  lighten,
  darken,
  difference,
  exclusion,
  siglusSubtract;

  static KzBlend fromValue(int v) => switch (v) {
        0 => KzBlend.normal,
        1 => KzBlend.add,
        2 => KzBlend.subtract,
        3 => KzBlend.multiply,
        4 => KzBlend.screen,
        5 => KzBlend.lighten,
        6 => KzBlend.darken,
        7 => KzBlend.difference,
        9 => KzBlend.siglusSubtract,
        _ => KzBlend.exclusion,
      };
}

/// 一条绘制项。
class KzDrawOp {
  final KzDrawOpKind kind;

  /// 主纹理 ID（layer 的图 / group 的离屏结果）。
  final int tex;

  /// 目标左上角与尺寸（引擎像素，已 round）。**负的 w/h 表示翻转**。
  final int x, y, w, h;

  /// 层 alpha，0..1。
  final double alpha;
  final KzBlend blend;

  /// 源 sprite 在引擎渲染树里的绘制排序器。文字 run 带同一排序空间，
  /// 宿主据此把两路流按原始稳定顺序合并（不是永远把文字画在最上面）。
  final int order;
  final int layer;

  /// 本 sprite 在展平 DFS 流里的 1-based 下标（0 = 无序号）。文字 run 带同一
  /// 条流的插入序号，合并时先比 [seq]，同组内再比 (order, layer)。
  final int seq;
  final int color;

  /// 裁剪矩形 [x0,y0,x1,y1]（空 = 不裁剪）。
  final List<int>? clip;

  /// Optional source bounds and source-pixel-to-canvas transform.
  final List<int>? source;
  final Float64List? affine;

  /// 过渡专用：遮罩纹理 ID、进度、TA 原值。
  final int maskTex;
  final double fade;
  final int ta;
  final int maskTransform;

  /// Siglus shader-effect family (Rust wipe type: 50/200/210…243/300/301).
  /// 0 = legacy mask reveal. For fx modes [maskTex] carries the OLD scene
  /// (the "next" texture), not a mask.
  final int fxMode;

  /// Family options 0..15 as sent by Go (missing entries read as 0).
  final List<double> fxParams;

  const KzDrawOp({
    required this.kind,
    required this.tex,
    required this.x,
    required this.y,
    required this.w,
    required this.h,
    required this.alpha,
    required this.blend,
    this.order = 0,
    this.layer = 0,
    this.seq = 0,
    this.color = 0,
    this.clip,
    this.source,
    this.affine,
    this.maskTex = 0,
    this.fade = 0,
    this.ta = 0,
    this.maskTransform = 0,
    this.fxMode = 0,
    this.fxParams = const <double>[],
  });
}

/// 一次绘制目标（屏幕或离屏）。
class KzDrawPass {
  final bool offscreen;
  final int texId;
  final int width;
  final int height;
  final int clear;
  final List<KzDrawOp> ops;

  const KzDrawPass({
    required this.offscreen,
    required this.texId,
    required this.width,
    required this.height,
    required this.clear,
    required this.ops,
  });
}

/// 一帧的完整绘制清单。
class KzDrawList {
  final int version;
  final int listId;
  final int sig;
  final bool textOnly;

  /// Geometry and pixels are already staged by the host under [sig].
  final bool retained;
  final int width;
  final int height;
  final bool nearest;
  final int clear;
  final List<KzTexDesc> textures;
  final List<KzDrawPass> passes;

  /// 非空表示本帧含清单表达不了的内容，宿主必须退回位图路径。
  final String unsupported;

  /// 为真表示纹理像素还在分批传输：缺纹理的层留空，后续帧补上。
  final bool partial;

  /// 本帧需要、但宿主缓存里可能没有的纹理 ID（宿主据此逐张按需拉取）。
  final List<int> needTextures;

  const KzDrawList({
    required this.version,
    required this.listId,
    required this.sig,
    required this.textOnly,
    required this.width,
    required this.height,
    required this.nearest,
    required this.clear,
    required this.textures,
    required this.passes,
    this.retained = false,
    this.unsupported = '',
    this.partial = false,
    this.needTextures = const <int>[],
  });

  /// 本帧是否可用清单渲染。
  bool get usable => version > 0 && unsupported.isEmpty;

  bool get hasTransitions => passes.any(
        (pass) => pass.ops.any((op) => op.kind == KzDrawOpKind.transition),
      );
}

/// 一批需要新上传的纹理像素（BGRA）。
class KzBakedTex {
  final int texId;
  final int width;
  final int height;
  final Uint8List bgra;
  final int rev;

  const KzBakedTex({
    required this.texId,
    required this.width,
    required this.height,
    required this.bgra,
    required this.rev,
  });
}

/// 引擎返回的一帧：清单 + 变化纹理。
class KzFramePacket {
  final KzDrawList list;
  final List<KzBakedTex> textures;
  final List<int> retained;

  const KzFramePacket({
    required this.list,
    this.textures = const <KzBakedTex>[],
    this.retained = const <int>[],
  });

  /// 空包（旧库不认识 OpDrawList 时）——宿主据此永久退回位图路径。
  static const empty = KzFramePacket(
    list: KzDrawList(
      version: 0, listId: 0, sig: 0, textOnly: false,
      width: 0, height: 0, nearest: false, clear: 0,
      textures: <KzTexDesc>[], passes: <KzDrawPass>[],
    ),
  );
}
