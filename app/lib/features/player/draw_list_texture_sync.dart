/// 清单纹理同步：先准备一整批，再一次性提交，避免当前画面混用新旧修订。
library;

import 'dart:ui' as ui;

import '../../core/bridge/engine_bridge.dart';
import 'draw_list.dart';
import 'draw_list_painter.dart' show KzTextureCache, decodeBgra;
import 'draw_list_texture_policy.dart';

typedef KzTextureUpload = ({int id, int rev, int bytes, ui.Image image});

class KzTextureSyncResult {
  final List<KzTextureUpload> uploads;
  final bool complete;
  final bool failed;

  const KzTextureSyncResult({
    required this.complete,
    this.failed = false,
    this.uploads = const [],
  });

  int get bytes => uploads.fold(0, (total, upload) => total + upload.bytes);

  void dispose() {
    for (final upload in uploads) {
      upload.image.dispose();
    }
  }
}

class DrawListTextureSync {
  DrawListTextureSync(this._cache);

  final KzTextureCache _cache;
  static const _maxConcurrent = 4;
  static const _maxBatchBytes = 12 << 20;
  static const _maxTextureDimension = 16384;
  static const _maxTextureBytes = 64 << 20;

  KzCachedTex? _cached(int id) {
    final image = _cache[id];
    if (image == null) {
      return null;
    }
    return KzCachedTex(width: image.width, height: image.height, rev: _cache.revOf(id));
  }

  Future<KzTextureSyncResult> prepare(
    EngineBridge bridge,
    KzDrawList list, {
    required List<KzBakedTex> inline,
    required bool Function() isClosed,
  }) async {
    final descById = {for (final desc in list.textures) desc.id: desc};
    final inlineById = {for (final texture in inline) texture.texId: texture};
    final explicit = list.needTextures.toSet();
    final references = kzPresentedTextureIds(list);
    final offscreen = {for (final pass in list.passes) if (pass.offscreen) pass.texId};
    final queue = <KzTexDesc>[];
    for (final id in references) {
      final desc = descById[id];
      if (offscreen.contains(id) && (desc == null || desc.rev == 0)) {
        continue; // 旧库交给宿主合成的离屏 pass，不会有可拉取的烘焙像素。
      }
      if (desc == null) {
        if (_cache[id] == null) {
          return const KzTextureSyncResult(complete: false);
        }
        continue;
      }
      final cached = _cached(id);
      // 新修订不能用来呈现旧清单。不同步而不是把缓存回滚到旧版本。
      if (desc.rev != 0 && cached != null && cached.rev > desc.rev) {
        return const KzTextureSyncResult(complete: false);
      }
      if (kzNeedsTextureUpload(desc: desc, cached: cached, explicit: explicit.contains(id))) {
        if (!_validSize(desc.width, desc.height)) {
          return const KzTextureSyncResult(complete: false);
        }
        queue.add(desc);
      }
    }

    var index = 0;
    final staged = <KzTextureUpload>[];
    while (index < queue.length && !isClosed()) {
      final batch = <Future<({KzTextureUpload? upload, bool failed})>>[];
      var bytes = 0;
      while (index < queue.length && batch.length < _maxConcurrent) {
        final desc = queue[index];
        final need = desc.width * desc.height * 4;
        if (batch.isNotEmpty && bytes + need > _maxBatchBytes) {
          break;
        }
        index++;
        bytes += need;
        batch.add(_fetch(bridge, desc, inlineById[desc.id]));
      }
      final replies = await Future.wait(batch);
      var incomplete = false;
      var failed = false;
      for (final reply in replies) {
        final upload = reply.upload;
        if (upload == null) {
          incomplete = true;
          failed |= reply.failed;
        } else {
          staged.add(upload);
        }
      }
      if (incomplete || isClosed()) {
        KzTextureSyncResult(complete: false, uploads: staged).dispose();
        return KzTextureSyncResult(complete: false, failed: failed);
      }
    }
    return KzTextureSyncResult(complete: !isClosed(), uploads: staged);
  }

  static bool _validSize(int w, int h) => w > 0 && h > 0 &&
      w <= _maxTextureDimension && h <= _maxTextureDimension &&
      w * h * 4 <= _maxTextureBytes;

  static Future<({KzTextureUpload? upload, bool failed})> _fetch(
    EngineBridge bridge,
    KzTexDesc desc,
    KzBakedTex? inline,
  ) async {
    final need = desc.width * desc.height * 4;
    Future<KzTextureUpload?> decode(KzBakedTex baked) async {
      if (baked.texId != desc.id || baked.width != desc.width ||
          baked.height != desc.height || baked.bgra.length != need ||
          (desc.rev != 0 && desc.rev != baked.rev)) {
        return null;
      }
      final image = await decodeBgra(baked.bgra, baked.width, baked.height);
      return (id: baked.texId, rev: baked.rev, bytes: need, image: image);
    }

    try {
      if (inline != null) {
        final upload = await decode(inline);
        if (upload != null) {
          return (upload: upload, failed: false);
        }
      }
      final upload = await bridge.withBakedTexture<KzTextureUpload>(desc.id, need, decode);
      return (upload: upload, failed: false);
    } catch (_) {
      return (upload: null, failed: true);
    }
  }
}
