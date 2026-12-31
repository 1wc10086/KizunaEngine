/// 清单纹理的**纯判定逻辑**（不依赖 Flutter、不依赖 bridge）。
///
/// 抽出来单独成文件是为了让"哪张纹理需要重传 / 一帧是否完整"这两条
/// 关键正确性规则可以被单元测试直接覆盖：它们出错的表现是**画面复用旧
/// 像素或画半份图层**（看起来像渲染 bug，实际是缓存判定 bug），而这条
/// 路径在真机上很难复现（需要离屏组尺寸不变但内容变化）。
library;

import 'draw_list.dart';

/// 宿主缓存里某张纹理的当前快照（用于判定新旧）。
class KzCachedTex {
  final int width;
  final int height;
  final int rev;

  const KzCachedTex({
    required this.width,
    required this.height,
    required this.rev,
  });
}

/// 一张纹理是否需要（重新）上传。
///
/// 规则（按优先级）：
///  1. 缓存没有 → 需要；
///  2. 权威尺寸 > 0 且与缓存尺寸不一致 → 需要（同 ID 的层尺寸变了）；
///  3. 描述符带 rev（非 0）：只有缓存 rev **小于**权威 rev 才需要。
///     缓存 rev 更大说明已有更新的像素，不能被旧描述符拉回去重传；
///     内容变化但尺寸相同正是靠这条覆盖 —— 只比尺寸会复用旧像素。
///  4. rev 为 0（旧引擎不投影修订号）：只有引擎把它列进 needTextures
///     才认定"变了"，否则按缓存命中（否则每帧会重传全部纹理）。
bool kzNeedsTextureUpload({
  required KzTexDesc desc,
  required KzCachedTex? cached,
  required bool explicit,
}) {
  if (desc.kind == KzTexKind.movie) {
    // 影片帧由宿主平台解码，引擎没有可烘焙像素。
    return false;
  }
  if (cached == null) {
    return true;
  }
  if (desc.width > 0 &&
      desc.height > 0 &&
      (cached.width != desc.width || cached.height != desc.height)) {
    return true;
  }
  if (desc.rev != 0) {
    return cached.rev < desc.rev;
  }
  return explicit;
}

/// 清单里被绘制项**实际引用**到的纹理 ID（含过渡遮罩与离屏 pass 的 op）。
Set<int> kzReferencedTextureIds(KzDrawList list) {
  final ids = <int>{};
  for (final pass in list.passes) {
    for (final op in pass.ops) {
      if (op.tex != 0) {
        ids.add(op.tex);
      }
      if (op.maskTex != 0) {
        ids.add(op.maskTex);
      }
    }
  }
  return ids;
}

/// 屏幕实际消费的纹理。新版清单只发屏幕 pass；旧版若发来已烘焙的组，
/// 只需要该组的结果。只有未烘焙的旧组才递归同步内部素材。
Set<int> kzPresentedTextureIds(KzDrawList list) {
  final baked = <int>{for (final desc in list.textures) if (desc.rev != 0) desc.id};
  final groups = {for (final pass in list.passes) if (pass.offscreen) pass.texId: pass};
  final passes = [for (final pass in list.passes) if (!pass.offscreen) pass];
  final ids = <int>{};
  void visit(int id) {
    if (id == 0 || !ids.add(id) || baked.contains(id)) {
      return;
    }
    final group = groups[id];
    if (group != null) {
      passes.add(group);
    }
  }

  for (var i = 0; i < passes.length; i++) {
    for (final op in passes[i].ops) {
      visit(op.tex);
      visit(op.maskTex);
    }
  }
  return ids;
}
