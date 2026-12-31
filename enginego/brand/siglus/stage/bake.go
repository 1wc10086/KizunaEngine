// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"

	"kizuna/enginego/brand/siglus/format"
)

// spriteEffects 是对象 MONO/REVERSE/BRIGHT/DARK/COLOR_RATE/COLOR/COLOR_ADD
// 的一帧快照（值与 makeSprite 的 clamp 口径一致）。
type spriteEffects struct {
	mono, reverse, bright, dark int32
	colorRate                   int32
	color, colorAdd             [3]int32 // [R,G,B]，与 object.color 同序
}

func (e spriteEffects) any() bool {
	return e.mono != 0 || e.reverse != 0 || e.bright != 0 || e.dark != 0 ||
		e.colorRate != 0 || e.colorAdd != [3]int32{} || e.color != [3]int32{}
}

func effectsOf(o *object) spriteEffects {
	return spriteEffects{
		mono: clampByte(o.mono), reverse: clampByte(o.reverse),
		bright: clampByte(o.bright), dark: clampByte(o.dark),
		colorRate: clampByte(o.colorRate), color: o.color, colorAdd: o.colorAdd,
	}
}

// bakeAlphaMode 是烘焙输出 alpha 通道的收尾方式，对应 OBJECT.ALPHA_BLEND=0
// 的覆盖绘制：Rust 此时管线无 blend state（BlendState::NONE），片元 RGB 直接
// 写目标、alpha 原样写入。Kizuna 的画布与组最终强制不透明，所以覆盖写出的
// alpha 固定为 255。alpha_test 在覆盖前丢弃 alpha<1/255 的片元，等价于让这些
// 像素保持 alpha 0（宿主不画）。keep 是普通烘焙。
type bakeAlphaMode uint8

const (
	bakeAlphaKeep bakeAlphaMode = iota
	bakeAlphaOpaque
	bakeAlphaTest
)

// bakeOpts carries the optional bake-time inputs beyond tone curve +
// sprite effects: a screen-space mask (uv_aux multiply, mirroring the
// CPU blit's clamp-to-edge sampling), the fog term, and the opaque-write
// alpha mode of OBJECT.ALPHA_BLEND=0. The zero value is the plain
// tone/fx bake. Mask mapping: when maskAffine is set the caller supplies
// the sprite's axis-aligned affine so mask texels are sampled at screen
// positions (ax*(x+.5)+tx); otherwise picture-local coordinates are used
// as screen coordinates (translation-identity placement). Both layouts
// are part of the cache key.
type bakeOpts struct {
	mask               *picture
	maskOffX, maskOffY int32
	maskAffine         bool
	ax, by, tx, ty     float64
	fog                *fogBake
	alphaMode          bakeAlphaMode
}

// bakeKey 定位一张"已烘焙派生图"：原图 id + 修订号 + 曲线号 + 效果组合 +
// 遮罩身份（id/rev/偏移/仿射）+ 雾参数。修订号必须进 key：E-mote 每帧复用
// 同一 picture id 只涨 rev（见 refreshEmote），只按 id 缓存会把旧图的结果
// 串给新图；遮罩同理（同图换遮罩必须重烘）。
type bakeKey struct {
	id   uint32
	rev  uint32
	tone int32
	fx   spriteEffects

	maskID             uint32
	maskRev            uint32
	maskOffX, maskOffY int32
	maskAffine         bool
	ax, by, tx, ty     float64

	// Fog inputs; the affine/viewport participate because the fog texture is
	// sampled in screen space.
	fogTexID, fogTexRev uint32
	fogFactor           float32
	fogScroll           float32
	fogColor            [3]float32
	fogAff              affine
	fogViewW, fogViewH  int

	alphaMode bakeAlphaMode
}

const bakeCacheLimit = 16

// bakePicture 返回 p 应用色调曲线（tone>=0 时）与逐像素效果后的派生图。
//
// 为什么烘焙而不是给 wire 加效果字段：效果（mono/reverse/亮度/色偏）与
// 色调曲线都是逐像素纯函数，烘焙后派生纹理在 DrawList 与位图两条路径上
// 共用同一结果，DrawList 不再因为任一对象带效果而整帧回退位图（旧行为
// 让带 mono 的演出段帧率掉到 CPU 合成的水平）。顺序严格复刻 Rust shader
// （sprite.wgsl）：fog（混合雾色/雾纹理）→ 亮度 mono_y（用雾后颜色，只算
// 一次）→ 曲线饱和混合（用 mono_y）→ LUT → reverse → mono（仍用同一
// mono_y）→ bright/dark → colorRate → colorAdd → mask multiply
// （Rust 里 has_mask 在雾与效果之后相乘）。
// 派生图走 LRU 缓存（16 张，命中移到队首）：同图同组合只算一次全图拷贝，
// 无上限缓存会让每张背景的双份像素常驻内存。
func (r *Runtime) bakePicture(p *picture, tone int32, fx spriteEffects) *picture {
	return r.bakePictureOpts(p, tone, fx, bakeOpts{})
}

func (r *Runtime) bakePictureOpts(p *picture, tone int32, fx spriteEffects, opts bakeOpts) *picture {
	if p == nil {
		return p
	}
	var row *format.ToneRow
	if tone >= 0 && r.toneCurve != nil {
		row = r.toneCurve.Row(tone)
	}
	maskOn := opts.mask != nil && len(opts.mask.Pixels) > 0
	fogOn := opts.fog != nil && opts.fog.factor > 0
	if row == nil && !fx.any() && !maskOn && !fogOn && opts.alphaMode == bakeAlphaKeep {
		return p
	}
	key := bakeKey{id: p.id, rev: p.rev, tone: tone, fx: fx, alphaMode: opts.alphaMode}
	if row == nil {
		// 无曲线行时 tone 号不影响结果，归一化让不同号共用同一条目。
		key.tone = -1
	}
	if maskOn {
		key.maskID, key.maskRev = opts.mask.id, opts.mask.rev
		key.maskOffX, key.maskOffY = opts.maskOffX, opts.maskOffY
		key.maskAffine = opts.maskAffine
		key.ax, key.by, key.tx, key.ty = opts.ax, opts.by, opts.tx, opts.ty
	}
	if fogOn {
		f := opts.fog
		key.fogFactor, key.fogColor = f.factor, f.color
		if f.tex != nil {
			key.fogTexID, key.fogTexRev = f.tex.id, f.tex.rev
			key.fogScroll = f.scrollX
			key.fogAff = f.aff
			key.fogViewW, key.fogViewH = f.viewW, f.viewH
		}
	}
	for i, item := range r.bakeOrder {
		if item == key {
			copy(r.bakeOrder[1:i+1], r.bakeOrder[:i])
			r.bakeOrder[0] = key
			return r.bakeCache[key]
		}
	}
	frame := p.cloneFrame()
	bakePixelsOpts(frame.Pixels, frame.Width, frame.Height, row, fx, opts)
	derived := r.store.newPicture(frame)
	if r.bakeCache == nil {
		r.bakeCache = make(map[bakeKey]*picture, bakeCacheLimit)
	}
	r.bakeCache[key] = derived
	r.bakeOrder = append([]bakeKey{key}, r.bakeOrder...)
	for len(r.bakeOrder) > bakeCacheLimit {
		old := r.bakeOrder[len(r.bakeOrder)-1]
		delete(r.bakeCache, old)
		r.bakeOrder = r.bakeOrder[:len(r.bakeOrder)-1]
	}
	return derived
}

// bakePixels keeps the historical signature (tone/fx only) for callers
// that don't need mask/fog; width/height are unknown here so masking is
// skipped (mask requires pixel coordinates — use bakePixelsOpts).
func bakePixels(px []byte, row *format.ToneRow, fx spriteEffects) {
	bakePixelsOpts(px, 0, 0, row, fx, bakeOpts{})
}

// bakePixelsOpts 就地执行曲线+效果+雾+遮罩链（BGRA）。公式与 blendAt 逐像素
// 路径共用同一口径（mixByte/clampByte），保证烘焙后走 DrawList 与走位图
// 回退像素一致。遮罩采样与 blit 相同：uv_aux = (屏幕坐标 − maskOff +
// maskCenter)/maskSize，CLAMP 到边缘，四通道相乘。
func bakePixelsOpts(px []byte, w, h int, row *format.ToneRow, fx spriteEffects, opts bakeOpts) {
	var sat int32
	if row != nil {
		sat = row.SatRate()
	}
	maskOn := opts.mask != nil && w > 0 && h > 0 && len(opts.mask.Pixels) > 0
	fogOn := opts.fog != nil && opts.fog.factor > 0 && w > 0 && h > 0
	for i := 0; i+3 < len(px); i += 4 {
		ch := [3]int32{int32(px[i]), int32(px[i+1]), int32(px[i+2])} // B,G,R
		if fogOn {
			// sprite.wgsl mixes fog before the tonecurve/effect chain and the
			// mask multiply. Texture fog keeps RGB only here: the alpha channel
			// is owned by alphaMode (bakeAlphaOpaque/Test).
			f := opts.fog
			idx := i / 4
			x, y := idx%w, idx/w
			if f.tex != nil {
				u, v := f.fogUVAt(x, y)
				sample := fogTexel(f.tex, u, v)
				for c := 0; c < 3; c++ {
					ch[c] = clampByte(int32(float64(ch[c]) + (float64(sample[c])-float64(ch[c]))*float64(f.factor) + 0.5))
				}
			} else {
				fogBGR := [3]float32{f.color[2], f.color[1], f.color[0]}
				for c := 0; c < 3; c++ {
					fogV := int32(fogBGR[c]*255 + 0.5)
					ch[c] = clampByte(int32(float64(ch[c]) + (float64(fogV)-float64(ch[c]))*float64(f.factor) + 0.5))
				}
			}
		}
		lum := (ch[2]*2989 + ch[1]*5886 + ch[0]*1145) / 10000
		if row != nil {
			if sat != 0 {
				for c := range ch {
					ch[c] = (ch[c]*(255-sat) + lum*sat + 127) / 255
				}
			}
			ch[0] = int32(row.B[byte(ch[0])])
			ch[1] = int32(row.G[byte(ch[1])])
			ch[2] = int32(row.R[byte(ch[2])])
		}
		if fx.any() {
			for c := 0; c < 3; c++ {
				v := ch[c]
				v = mixByte(v, 255-v, fx.reverse)
				v = mixByte(v, lum, fx.mono) + fx.bright - fx.dark
				v = clampByte(mixByte(v, clampByte(fx.color[2-c]), fx.colorRate) + clampByte(fx.colorAdd[2-c]))
				ch[c] = v
			}
		}
		px[i], px[i+1], px[i+2] = byte(ch[0]), byte(ch[1]), byte(ch[2])
		if maskOn {
			idx := i / 4
			x, y := idx%w, idx/w
			var sx, sy float64
			if opts.maskAffine {
				sx = opts.ax*(float64(x)+0.5) + opts.tx
				sy = opts.by*(float64(y)+0.5) + opts.ty
			} else {
				sx, sy = float64(x)+0.5, float64(y)+0.5
			}
			mask := opts.mask
			mx := int(math.Floor(sx - float64(opts.maskOffX) + float64(mask.CenterX)))
			my := int(math.Floor(sy - float64(opts.maskOffY) + float64(mask.CenterY)))
			mx = min(max(mx, 0), mask.Width-1)
			my = min(max(my, 0), mask.Height-1)
			mi := (my*mask.Width + mx) * 4
			if mi+3 < len(mask.Pixels) {
				for c := 0; c < 4; c++ {
					px[i+c] = byte(uint32(px[i+c]) * uint32(mask.Pixels[mi+c]) / 255)
				}
			}
		}
		// alpha_test 在遮罩之后判 alpha（sprite.wgsl：has_mask → mask_mode →
		// alpha_test discard），覆盖写则把写出的 alpha 固定为不透明。
		switch opts.alphaMode {
		case bakeAlphaOpaque:
			px[i+3] = 255
		case bakeAlphaTest:
			if px[i+3] != 0 {
				px[i+3] = 255
			}
		}
	}
}
