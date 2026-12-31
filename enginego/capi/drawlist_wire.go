package capi

import (
	"unsafe"

	"kizuna/enginego/core"
	"kizuna/enginego/wire"
)

// GPU 合成清单的 wire 编码。
//
// 字段号从 123 起（122 已被外字占用，见 protocol_consts.dart 的 runHasTint）。
// 嵌套列表复用 wire.Writer.List（子列表自身也是 TLV 序列），所以结构是：
//
//	f123 version, f124 listID, f125 sig, f126 textOnly, f127 w, f128 h,
//	f129 nearest, f130 clear, f131 unsupported,
//	f132 纹理表（每项：1 id/2 kind/3 asset/4 w/5 h/7 rgba/8 copyID/10 rev/11 blank）
//	f133 pass 表（每项：1 target/2 texID/3 w/4 h/5 clear/6 ops 列表）
//	      op 子项：1 kind/2 tex/3 maskTex/4 x/5 y/6 w/7 h/8 alpha/9 blend/10 clip/11 fade/12 ta/13 maskTransform
//
// 与 OpFrame 共用文字字段（104..122）：宿主拿清单 + 文字一起画。
const (
	dlFieldVersion     = 123
	dlFieldListID      = 124
	dlFieldSig         = 125
	dlFieldTextOnly    = 126
	dlFieldWidth       = 127
	dlFieldHeight      = 128
	dlFieldNearest     = 129
	dlFieldClear       = 130
	dlFieldUnsupported = 131
	// dlFieldPartial 表示纹理像素仍在分批传输（宿主应容忍缺纹理的层）。
	dlFieldPartial = 137
	// dlFieldNeedTextures 是本帧需要、宿主缓存里可能没有的纹理 ID 列表。
	// 宿主据此调 OpBakeTexture 逐张补像素（单次几十字节，不阻塞 UI 线程）。
	dlFieldNeedTextures = 138
	dlFieldTextures     = 132
	dlFieldPasses       = 133
	// dlFieldBaked 是本次需要上传的纹理像素段（只含变化的）。
	// 每项：1 texID / 2 w / 3 h / 4 rev / 5 bgra 原始字节。
	dlFieldBaked = 136

	// 纹理子项字段。
	texFieldID     = 1
	texFieldKind   = 2
	texFieldAsset  = 3
	texFieldW      = 4
	texFieldH      = 5
	texFieldRGBA   = 7
	texFieldCopyID = 8
	texFieldRev    = 10
	texFieldBlank  = 11

	// pass 子项字段。
	passFieldTarget = 1
	passFieldTexID  = 2
	passFieldW      = 3
	passFieldH      = 4
	passFieldClear  = 5
	passFieldOps    = 6

	// op 子项字段。
	opFieldKind          = 1
	opFieldTex           = 2
	opFieldMask          = 3
	opFieldX             = 4
	opFieldY             = 5
	opFieldW             = 6
	opFieldH             = 7
	opFieldAlpha         = 8
	opFieldBlend         = 9
	opFieldClip          = 10
	opFieldFade          = 11
	opFieldTA            = 12
	opFieldMaskTransform = 13
	opFieldColor         = 14 // OpKindSolid, packed 0xAARRGGBB
	opFieldAffine        = 15
	opFieldSource        = 16
	opFieldFxMode        = 17 // OpKindTransition shader family; absent = mask crossfade
	opFieldFxParams      = 18 // [4]f64 family parameters
	opFieldOrder         = 19 // draw sorter order (host merges text runs)
	opFieldLayer         = 20 // draw sorter layer
	opFieldSeq           = 21 // 1-based DFS index in the flattened sprite stream
	opFieldClipXY        = 0  // clip 用嵌套列表：0=x0,1=y0,2=x1,3=y1
)

// opDrawList 处理 OpDrawList：返回清单 + 文字覆盖层。
//
// 未实现 DrawListReporter 的引擎返回空响应体（宿主据"没有 f123"退回位图路径）。
// Request f1 is a capability bitset (zero for older hosts). Response layout
// is unchanged: only a host advertising psC can get its shader-only textures.
func opDrawList(e core.Engine, seq uint32, r *wire.Reader) []byte {
	w := wire.NewWriter()
	if writeDrawListFrame(w, e, core.DrawListCapabilities(r.U32(1)), r.U64(wire.FieldRetainedListSig)) {
		writeTextRuns(w, e)
	}
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func writeDrawListFrame(w *wire.Writer, e core.Engine, caps core.DrawListCapabilities, retainedSig uint64) bool {
	reporter, ok := e.(core.DrawListReporter)
	if !ok || reporter == nil {
		return false
	}
	var dl core.DrawList
	if capable, ok := e.(core.DrawListCapabilityReporter); ok {
		dl = capable.DrawListWithCapabilities(caps)
	} else {
		dl = reporter.DrawList()
	}
	if dl.Version == 0 {
		return false
	}
	writeDrawListUpdate(w, dl, retainedSig)
	return true
}

func writeDrawListUpdate(w *wire.Writer, dl core.DrawList, retainedSig uint64) {
	// A host acknowledges only a list whose textures all reached the display
	// cache. Old hosts or clients retrying an incomplete upload need the full
	// list, even when the engine itself reused the baked pixels.
	if retainedSig != 0 && retainedSig == dl.Sig && dl.Unsupported == "" &&
		!dl.Partial && len(dl.NeedTextures) == 0 && len(dl.Baked) == 0 {
		w.U32(dlFieldVersion, dl.Version)
		w.U64(dlFieldListID, dl.ListID)
		w.U64(dlFieldSig, dl.Sig)
		w.I32(dlFieldWidth, dl.Width)
		w.I32(dlFieldHeight, dl.Height)
		w.Bool(wire.FieldListRetained, true)
		return
	}
	writeDrawList(w, dl)
	writeBakedTextures(w, dl)
}

// writeDrawList 编码一份清单。
func writeDrawList(w *wire.Writer, dl core.DrawList) {
	w.U32(dlFieldVersion, dl.Version)
	w.U64(dlFieldListID, dl.ListID)
	w.U64(dlFieldSig, dl.Sig)
	w.Bool(dlFieldTextOnly, dl.TextOnly)
	w.I32(dlFieldWidth, dl.Width)
	w.I32(dlFieldHeight, dl.Height)
	w.Bool(dlFieldNearest, dl.Nearest)
	w.U32(dlFieldClear, dl.Clear)
	w.Str(dlFieldUnsupported, dl.Unsupported)
	w.Bool(dlFieldPartial, dl.Partial)
	if len(dl.NeedTextures) > 0 {
		w.List(dlFieldNeedTextures, func(nw *wire.Writer) {
			for _, id := range dl.NeedTextures {
				// 子项是纯 u32，用 id=0 承载（与 Dart 侧 each 的约定一致）。
				nw.List(0, func(item *wire.Writer) {
					item.U32(0, id)
				})
			}
		})
	}

	w.List(dlFieldTextures, func(tw *wire.Writer) {
		for i := range dl.Textures {
			t := &dl.Textures[i]
			tw.List(0, func(item *wire.Writer) {
				item.U32(texFieldID, t.ID)
				item.U32(texFieldKind, uint32(t.Kind))
				if t.Asset != "" {
					item.Str(texFieldAsset, t.Asset)
				}
				item.U32(texFieldW, t.W)
				item.U32(texFieldH, t.H)
				item.U32(texFieldRGBA, t.RGBA)
				if t.CopyID != 0 {
					item.U64(texFieldCopyID, t.CopyID)
				}
				if t.Rev != 0 {
					item.U32(texFieldRev, t.Rev)
				}
				// 只有"透明口径"才写这一位（默认不透明黑），省掉常量的 1 字节。
				if t.BlankAsTransparent {
					item.Bool(texFieldBlank, true)
				}
			})
		}
	})

	w.List(dlFieldPasses, func(pw *wire.Writer) {
		for i := range dl.Passes {
			p := &dl.Passes[i]
			pw.List(0, func(item *wire.Writer) {
				item.U32(passFieldTarget, uint32(p.Target))
				item.U32(passFieldTexID, p.TexID)
				item.U32(passFieldW, p.W)
				item.U32(passFieldH, p.H)
				item.U32(passFieldClear, p.Clear)
				item.List(passFieldOps, func(ow *wire.Writer) {
					for j := range p.Ops {
						op := &p.Ops[j]
						ow.List(0, func(opw *wire.Writer) {
							opw.U32(opFieldKind, uint32(op.Kind))
							opw.U32(opFieldTex, op.Tex)
							if op.Kind == core.OpKindSolid {
								opw.U32(opFieldColor, op.Color)
							}
							if op.MaskTex != 0 {
								opw.U32(opFieldMask, op.MaskTex)
								opw.F64(opFieldFade, op.Fade)
								opw.I32(opFieldTA, op.TA)
								if op.MaskTransform != 0 {
									opw.U32(opFieldMaskTransform, uint32(op.MaskTransform))
								}
							}
							// FxMode 只对 Transition 有意义；0 不写，旧宿主走遮罩淡化。
							if op.Kind == core.OpKindTransition && op.FxMode != 0 {
								opw.U32(opFieldFxMode, op.FxMode)
								opw.List(opFieldFxParams, func(fw *wire.Writer) {
									for k, value := range op.FxParams {
										fw.F64(uint16(k), value)
									}
								})
							}
							opw.I32(opFieldX, op.X)
							opw.I32(opFieldY, op.Y)
							opw.I32(opFieldW, op.W)
							opw.I32(opFieldH, op.H)
							opw.F64(opFieldAlpha, float64(op.Alpha))
							opw.U32(opFieldBlend, uint32(op.Blend))
							// Composite sorter: absent reads as zero, so only
							// nonzero values need to travel.
							if op.Order != 0 {
								opw.I32(opFieldOrder, op.Order)
							}
							if op.Layer != 0 {
								opw.I32(opFieldLayer, op.Layer)
							}
							if op.Seq != 0 {
								opw.I32(opFieldSeq, op.Seq)
							}
							if op.Affine != nil {
								opw.List(opFieldAffine, func(matrix *wire.Writer) {
									for k, value := range op.Affine {
										matrix.F64(uint16(k), value)
									}
								})
							}
							if op.Source != nil {
								opw.List(opFieldSource, func(bounds *wire.Writer) {
									for k, value := range op.Source {
										bounds.I32(uint16(k), value)
									}
								})
							}
							if op.Clip != nil {
								opw.List(opFieldClip, func(cw *wire.Writer) {
									for k := 0; k < 4; k++ {
										cw.I32(uint16(opFieldClipXY+k), op.Clip[k])
									}
								})
							}
						})
					}
				})
			})
		}
	})
}

// writeBakedTextures 编码本次需要上传的纹理像素。
//
// 只有 **像素真的变了** 的纹理才进这一段（烘焙器按内容指纹判重）。实测
// 稳态 36KB/帧（位图路径是 3600KB/帧）——这个量级差距就是清单路径的主要
// 收益来源：带宽与 Dart 侧解码成本都随之下跌两个数量级。
func writeBakedTextures(w *wire.Writer, dl core.DrawList) {
	baked := dl.Baked
	if len(baked) == 0 {
		return
	}
	w.List(dlFieldBaked, func(bw *wire.Writer) {
		for i := range baked {
			b := &baked[i]
			bw.List(0, func(item *wire.Writer) {
				item.U32(1, b.TexID)
				item.U32(2, uint32(b.W))
				item.U32(3, uint32(b.H))
				item.U32(4, b.Rev)
				item.Raw(5, b.BGRA)
			})
		}
	})
}

// opBakeTexture 把一张已烘焙纹理的像素写进宿主给的缓冲。
//
// 这是 GPU 合成路径的**第二段**：OpDrawList 只说"有哪些纹理、怎么画"，
// 这里按需把像素逐张送下去。两者分开的原因见 wire.OpBakeTexture 的注释。
func opBakeTexture(e core.Engine, seq uint32, r *wire.Reader) []byte {
	baker, ok := e.(core.DrawListBakeProvider)
	if !ok || baker == nil {
		return wire.BuildResponse(wire.StatusOK, seq, nil)
	}
	texID := r.U32(20)
	p := r.U64(15)
	n := int(r.U32(16))
	if p == 0 || n <= 0 || texID == 0 {
		return respondError(seq, wire.StatusBadRequest, "bake: bad request")
	}
	dst := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), p)), n)
	b, wrote := baker.BakeTextureInto(texID, dst)
	w := wire.NewWriter()
	w.U32(25, uint32(wrote))
	if wrote > 0 {
		w.U32(26, uint32(b.W))
		w.U32(27, uint32(b.H))
		w.U32(28, b.Rev)
	} else {
		// 纹理还没烘焙好（本帧尚未投影到它）：告诉宿主下一帧再试。
		w.Bool(29, true)
	}
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}
