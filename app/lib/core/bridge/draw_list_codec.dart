/// GPU 合成清单的 wire 解析。
///
/// 字段号与 Go 侧 `capi/drawlist_wire.go` 一一对应。这里刻意集中在一个文件、
/// 集中声明常量：清单结构嵌套三层（pass → op → clip），字段号散落在多处
/// 会导致"改了一处漏了一处"的静默错位（值读串了但类型恰好兼容，画面
/// 只是轻微错位，很难定位）。
library;

import 'dart:typed_data';

import 'protocol_consts.dart';
import 'wire.dart';
import '../../domain/model/draw_list.dart';

/// 清单信封字段（与 Go 侧 dlField* 常量对应）。
abstract final class _F {
  static const version = 123;
  static const listId = 124;
  static const sig = 125;
  static const textOnly = 126;
  static const width = 127;
  static const height = 128;
  static const nearest = 129;
  static const clear = 130;
  static const unsupported = 131;
  static const partial = 137;
  static const needTextures = 138;
  static const textures = 132;
  static const passes = 133;

  // 纹理子项。
  static const texId = 1;
  static const texKind = 2;
  static const texAsset = 3;
  static const texW = 4;
  static const texH = 5;
  static const texRGBA = 7;
  static const texCopyId = 8;
  static const texRev = 10;
  static const texBlank = 11;

  // pass 子项。
  static const passTarget = 1;
  static const passTexId = 2;
  static const passW = 3;
  static const passH = 4;
  static const passClear = 5;
  static const passOps = 6;

  // op 子项。
  static const opKind = 1;
  static const opTex = 2;
  static const opMask = 3;
  static const opX = 4;
  static const opY = 5;
  static const opW = 6;
  static const opH = 7;
  static const opAlpha = 8;
  static const opBlend = 9;
  static const opClip = 10;
  static const opFade = 11;
  static const opTA = 12;
  static const opMaskTransform = 13;
  static const opColor = 14;
  static const opAffine = 15;
  static const opSource = 16;
  static const opFxMode = 17;
  static const opFxParams = 18;
  static const opOrder = 19;
  static const opLayer = 20;
  static const opSeq = 21;

  // clip 嵌套列表内的四个坐标。
  static const clip0 = 0;
  static const clip1 = 1;
  static const clip2 = 2;
  static const clip3 = 3;
}

/// 解析 OpDrawList 的响应体。
///
/// 返回 null 表示"引擎不支持清单路径"（响应里没有 f123）。调用方据此永久
/// 退回位图路径——不要每帧重试，那会让每次合成多一次空 RPC。
KzDrawList? parseDrawList(KzReader r) {
  final version = r.u32(_F.version);
  if (version == 0) {
    return null;
  }
  final textures = <KzTexDesc>[];
  r.each(_F.textures, (t) {
    textures.add(KzTexDesc(
      id: t.u32(_F.texId),
      kind: KzTexKind.fromValue(t.u32(_F.texKind)),
      asset: t.str(_F.texAsset),
      width: t.u32(_F.texW),
      height: t.u32(_F.texH),
      rgba: t.u32(_F.texRGBA),
      copyId: t.u64(_F.texCopyId),
      rev: t.u32(_F.texRev),
      blankAsTransparent: t.boolean(_F.texBlank),
    ));
  });

  final passes = <KzDrawPass>[];
  r.each(_F.passes, (p) {
    final ops = <KzDrawOp>[];
    p.each(_F.passOps, (o) {
      // Go writes clip/affine/source as direct fields inside the list
      // payload (which `each` cannot see); read them in wire order first
      // and keep the nested-list form as a fallback for other writers.
      List<int>? clip;
      final clipValues = o.i32Values(_F.opClip);
      if (clipValues.length >= 4) {
        clip = clipValues.sublist(0, 4);
      } else {
        o.each(_F.opClip, (c) {
          clip = <int>[
            c.i32(_F.clip0), c.i32(_F.clip1),
            c.i32(_F.clip2), c.i32(_F.clip3),
          ];
        });
      }
      Float64List? affine;
      final affineValues = o.f64Values(_F.opAffine);
      if (affineValues.length >= 6) {
        // Canvas.transform expects a column-major 4x4 matrix.
        affine = Float64List.fromList([
          affineValues[0], affineValues[1], 0, 0,
          affineValues[2], affineValues[3], 0, 0,
          0, 0, 1, 0,
          affineValues[4], affineValues[5], 0, 1,
        ]);
      } else {
        o.each(_F.opAffine, (matrix) {
          affine = Float64List.fromList([
            matrix.f64(0), matrix.f64(1), 0, 0,
            matrix.f64(2), matrix.f64(3), 0, 0,
            0, 0, 1, 0,
            matrix.f64(4), matrix.f64(5), 0, 1,
          ]);
        });
      }
      List<int>? source;
      final sourceValues = o.i32Values(_F.opSource);
      if (sourceValues.length >= 4) {
        source = sourceValues.sublist(0, 4);
      } else {
        o.each(_F.opSource, (bounds) {
          source = [bounds.i32(0), bounds.i32(1), bounds.i32(2), bounds.i32(3)];
        });
      }
      final kindVal = o.u32(_F.opKind);
      // Unknown kinds are skipped, not guessed as transitions: rendering an
      // unrecognised op with the wrong texture roles corrupts the frame,
      // while dropping it only loses that one layer.
      final kind = switch (kindVal) {
        0 => KzDrawOpKind.layer,
        1 => KzDrawOpKind.group,
        2 => KzDrawOpKind.transition,
        3 => KzDrawOpKind.solid,
        _ => null,
      };
      if (kind == null) {
        return;
      }
      // Go writes fxParams as direct f64 fields 0..15 inside the f18 list
      // payload; f64Values also unwraps the nested-list form.
      final fxParams = o.f64Values(_F.opFxParams);
      ops.add(KzDrawOp(
        kind: kind,
        tex: o.u32(_F.opTex),
        x: o.i32(_F.opX),
        y: o.i32(_F.opY),
        w: o.i32(_F.opW),
        h: o.i32(_F.opH),
        alpha: o.f64(_F.opAlpha),
        blend: KzBlend.fromValue(o.u32(_F.opBlend)),
        order: o.i32(_F.opOrder),
        layer: o.i32(_F.opLayer),
        seq: o.i32(_F.opSeq),
        color: o.u32(_F.opColor),
        clip: clip,
        source: source,
        affine: affine,
        maskTex: o.u32(_F.opMask),
        fade: o.f64(_F.opFade),
        ta: o.i32(_F.opTA),
        maskTransform: o.u32(_F.opMaskTransform),
        fxMode: o.u32(_F.opFxMode),
        fxParams: fxParams,
      ));
    });
    passes.add(KzDrawPass(
      offscreen: p.u32(_F.passTarget) != 0,
      texId: p.u32(_F.passTexId),
      width: p.u32(_F.passW),
      height: p.u32(_F.passH),
      clear: p.u32(_F.passClear),
      ops: ops,
    ));
  });

  final need = <int>[];
  r.each(_F.needTextures, (t) {
    // needTextures 的子项是纯 u32 值（不是嵌套 list），用 id=0 承载。
    need.add(t.u32(0));
  });

  return KzDrawList(
    needTextures: need,
    version: version,
    listId: r.u64(_F.listId),
    sig: r.u64(_F.sig),
    textOnly: r.boolean(_F.textOnly),
    retained: r.boolean(KzField.listRetained),
    width: r.i32(_F.width),
    height: r.i32(_F.height),
    nearest: r.boolean(_F.nearest),
    clear: r.u32(_F.clear),
    textures: textures,
    passes: passes,
    unsupported: r.str(_F.unsupported),
    partial: r.boolean(_F.partial),
  );
}

/// 解析帧包里的纹理像素段（f136：每项 {1 texId, 2 w, 3 h, 4 rev, 5 bgra}）。
///
/// 为什么像素单独一段而不是挂在 TexDesc 上：清单本身要能在"只有文字变化"
/// 时整份复用（TextOnly），而像素段必须退化到空；把两者混在一起会让每次
/// 文字推进都重传纹理。
List<KzBakedTex> parseBakedTextures(KzReader r, int field) {
  final out = <KzBakedTex>[];
  r.each(field, (t) {
    final w = t.u32(2);
    final h = t.u32(3);
    final bgra = t.raw(5);
    if (w <= 0 || h <= 0 || bgra.length < w * h * 4) {
      return;
    }
    out.add(KzBakedTex(
      texId: t.u32(1),
      width: w,
      height: h,
      bgra: bgra,
      rev: t.u32(4),
    ));
  });
  return out;
}
