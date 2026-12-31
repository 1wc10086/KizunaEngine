package glyph

import (
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Renderer 拥有 Source + 有界缓存，是主渲染入口。
//
// 并发模型：RenderGlyph/RenderRun **不**并发安全（缓存可变）。rt 合成器在
// 单帧合成路径上单 goroutine 调用；若宿主多 goroutine 复用，需要外部加锁
// 或每 goroutine 一个 Renderer（Source 可共享）。
type Renderer struct {
	src      *Source
	rast     *Rasterizer
	cache    *glyphCache
	fallback bool
	pol      StylePolicy
	// fallbackMemo (主 face, ch) -> 回退 face（-1 = 无候选）。
	fallbackMemo map[fallbackKey]int32
}

type fallbackKey struct {
	face Face
	ch   rune
}

// NewRenderer 建渲染器。src 可为 nil（此时 RenderGlyph 返回 glyph.no_source，
// 不 panic；测试用空 Source 也可）。limits 为零值时用默认。
func NewRenderer(src *Source, limits CacheLimits) *Renderer {
	return &Renderer{
		src:          src,
		rast:         NewRasterizer(),
		cache:        newGlyphCache(limits),
		pol:          PolicyStrict,
		fallbackMemo: map[fallbackKey]int32{},
	}
}

// SetPolicy 设置样式策略（默认 Strict；参考渲染路径用 PolicyReference）。
func (r *Renderer) SetPolicy(p StylePolicy) {
	if r.pol == p {
		return
	}
	r.pol = p
	r.cache.clear()
}

func (r *Renderer) policy() StylePolicy { return r.pol }

// Source 返回渲染器的字体源（可 nil）。
func (r *Renderer) Source() *Source { return r.src }

// SetFallback 开关逐字形缺字回退（默认关 = 官方缺字即不画）。
// 关闭时清缓存，避免上一模式的回退字形继续命中。
func (r *Renderer) SetFallback(on bool) {
	if r.fallback == on {
		return
	}
	r.fallback = on
	r.cache.clear()
}

// Fallback 报告当前回退开关。
func (r *Renderer) Fallback() bool { return r.fallback }

// CacheStats 返回缓存计数。
func (r *Renderer) CacheStats() CacheStats { return r.cache.stats }

// ClearCache 清空缓存。
func (r *Renderer) ClearCache() { r.cache.clear() }

// Rasterize 栅格一个字符（无缓存；调用方自.manage缓存）。
func (r *Renderer) Rasterize(f Face, ch rune, st Style) (*Mask, error) {
	st.Face = f
	return r.rast.Rasterize(f, ch, st)
}

// AscentPx 返回 cell 顶边到 baseline 的距离（px）。
func (r *Renderer) AscentPx(f Face, sy int) int { return r.rast.AscentPx(f, sy) }

// AdvancePx 返回字符步进（1/256 px）。
func (r *Renderer) AdvancePx(f Face, ch rune, st Style) (int32, error) {
	return r.rast.AdvancePx(f, ch, st)
}

// CellWidth 返回单元宽度（像素）。
func (r *Renderer) CellWidth(st Style, full bool) int { return st.CellWidth(full) }

// RenderGlyph 渲染一个字符的完整样式层（带缓存）。
//
// 注意：这里用 PolicyStrict 门控未取证效果；参考渲染器要画渐变/描边时用
// RenderGlyphReference（PolicyReference）。
//
// policy=PolicyStrict 时未取证效果返回 glyph.unverified。WholeRun 渐变不进
// 缓存（需要 run 范围）。
func (r *Renderer) RenderGlyph(ch rune, st Style) (*Image, error) {
	if r.src == nil {
		return nil, errf(CodeNoSource, SeverityFatal, "renderer has no font source")
	}
	if !st.Face.Valid() || st.Face.src == nil {
		return nil, errf(CodeNoFace, SeverityFatal, "Style.Face is not set")
	}
	if st.Face.src != r.src {
		return nil, errf(CodeNoFace, SeverityFatal, "Style.Face is not from this renderer's Source")
	}
	if err := st.Validate(r.policy()); err != nil {
		return nil, err
	}
	if st.Scope == GradationWholeRun {
		base, err := r.rasterizeBase(ch, st)
		if err != nil {
			return nil, err
		}
		return composeGlyph(base, st, nil), nil
	}
	key := styleKey(st.Face, ch, st)
	if im, ok := r.cache.get(key); ok {
		return im, nil
	}
	base, err := r.rasterizeBase(ch, st)
	if err != nil {
		return nil, err
	}
	im := composeGlyph(base, st, nil)
	return r.cache.insert(key, im), nil
}

// rasterizeBase 栅格主 face，缺字时按回退开关找候选 face。
func (r *Renderer) rasterizeBase(ch rune, st Style) (*Mask, error) {
	m, err := r.rast.Rasterize(st.Face, ch, st)
	if err == nil || !r.fallback || !IsGlyphMissing(err) {
		return m, err
	}
	fb, ok := r.fallbackFace(st.Face, ch)
	if !ok {
		return nil, err
	}
	// 基线/字号沿用主样式；回退 face 自己的 advance 与 bearing 由栅格器给。
	st2 := st
	st2.Face = fb
	return r.rast.Rasterize(fb, ch, st2)
}

// fallbackFace 在 Source 里替 primary 找一个含 ch 的 face（确定性序）：
// embedded 优先，然后系统；每 (primary, ch) 只扫一次。
func (r *Renderer) fallbackFace(primary Face, ch rune) (Face, bool) {
	k := fallbackKey{face: primary, ch: ch}
	if idx, ok := r.fallbackMemo[k]; ok {
		if idx < 0 {
			return Face{}, false
		}
		return Face{src: r.src, index: idx}, true
	}
	found := r.pickFallbackFace(primary, ch)
	idx := int32(-1)
	if found.Valid() {
		idx = found.index
	}
	if len(r.fallbackMemo) >= 4096 {
		r.fallbackMemo = map[fallbackKey]int32{}
	}
	r.fallbackMemo[k] = idx
	return found, found.Valid()
}

func (r *Renderer) pickFallbackFace(primary Face, ch rune) Face {
	if r.src == nil {
		return Face{}
	}
	// 先游戏字体目录（embedded），再系统。
	r.src.mu.Lock()
	recs := append([]faceRecord(nil), r.src.faces...)
	r.src.mu.Unlock()
	for _, origin := range []FaceOrigin{OriginEmbedded, OriginSystem} {
		for i := range recs {
			rec := &recs[i]
			if rec.origin != origin {
				continue
			}
			f := Face{src: r.src, index: int32(i)}
			if f == primary {
				continue
			}
			if r.src.FaceHasChar(f, ch) {
				return f
			}
		}
	}
	return Face{}
}

// RenderRun 是**参考渲染器便利函数**（不是引擎排版）：单行水平步进，
// 可选字距；不做换行/对齐/ruby/逐字节奏。
func (r *Renderer) RenderRun(text []rune, st Style) (*Run, error) {
	if r.src == nil {
		return nil, errf(CodeNoSource, SeverityFatal, "renderer has no font source")
	}
	if !st.Face.Valid() || st.Face.src != r.src {
		return nil, errf(CodeNoFace, SeverityFatal, "Style.Face is not from this renderer's Source")
	}
	if err := st.Validate(r.policy()); err != nil {
		return nil, err
	}
	if len(text) == 0 {
		return &Run{W: 1, H: 1, BaselineY: 1, Pix: make([]byte, 4)}, nil
	}

	images := make([]*Image, 0, len(text))
	if st.Scope == GradationWholeRun {
		bases := make([]*Mask, 0, len(text))
		var minTop, maxBottom int
		first := true
		for _, ch := range text {
			base, err := r.rasterizeBase(ch, st)
			if err != nil {
				return nil, err
			}
			bases = append(bases, base)
			im := composeGlyph(base, st, nil)
			if first || im.Y < minTop {
				minTop = im.Y
			}
			if first || im.Y+im.H > maxBottom {
				maxBottom = im.Y + im.H
			}
			first = false
		}
		rng := [2]float64{float64(minTop), float64(maxBottom)}
		for _, base := range bases {
			images = append(images, composeGlyph(base, st, &rng))
		}
	} else {
		for _, ch := range text {
			im, err := r.RenderGlyph(ch, st)
			if err != nil {
				return nil, err
			}
			images = append(images, im)
		}
	}

	// 布局：pen 单位 1/256 px；可选字距。
	pen := int64(0)
	placed := make([]struct {
		pen int64
		im  *Image
	}, 0, len(images))
	prevGID := int32(-1)
	for i, ch := range text {
		if i > 0 && st.Kerning {
			if prevGID >= 0 {
				if gid, err := r.glyphIndex(st.Face, ch); err == nil && gid >= 0 {
					if k := r.kerningPx(st.Face, prevGID, gid, st); k != 0 {
						pen += int64(k)
					}
				}
			}
		}
		placed = append(placed, struct {
			pen int64
			im  *Image
		}{pen, images[i]})
		pen += int64(images[i].Advance)
		if gid, err := r.glyphIndex(st.Face, ch); err == nil {
			prevGID = gid
		} else {
			prevGID = -1
		}
	}

	minLeft, maxRight := 0, 1
	minTop, maxBottom := 0, 1
	for _, p := range placed {
		x := int(p.pen/256) + p.im.X
		if x < minLeft {
			minLeft = x
		}
		if x+p.im.W > maxRight {
			maxRight = x + p.im.W
		}
		if p.im.Y < minTop {
			minTop = p.im.Y
		}
		if p.im.Y+p.im.H > maxBottom {
			maxBottom = p.im.Y + p.im.H
		}
	}
	w := maxRight - minLeft
	h := maxBottom - minTop
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	pix := make([]byte, w*h*4)
	for _, p := range placed {
		penX := int(p.pen/256) - minLeft
		baseY := -minTop
		// DrawOnto 内部加 im.X/im.Y；replace 会覆盖（含透明），blend 走 over。
		p.im.DrawOnto(pix, w, h, penX, baseY, st.DrawMode == DrawBlend)
	}
	return &Run{Pix: pix, W: w, H: h, BaselineX: -minLeft, BaselineY: -minTop, Advance: int32(pen)}, nil
}

// glyphIndex 取字符的 gid（-1 = 无）。
func (r *Renderer) glyphIndex(f Face, ch rune) (int32, error) {
	var gid int32 = -1
	err := r.src.withFaceData(f, func(data []byte, index int) error {
		font, err := r.src.fontAt(data, index)
		if err != nil {
			return err
		}
		g, err := font.GlyphIndex(nil, ch)
		if err != nil {
			return err
		}
		gid = int32(g)
		return nil
	})
	return gid, err
}

// kerningPx 返回字距调整（1/256 px）。
//
// 字号用原始 SY：Kern 取 hhea/GPOS 的单位字距再按字号缩放，SY=0 时步进本身
// 就是 0（参考 advance_px 同口径），套 0→20 缺省会给不画的单元格制造字距。
func (r *Renderer) kerningPx(f Face, left, right int32, st Style) int32 {
	if st.SY == 0 {
		return 0
	}
	var out int32
	err := r.src.withFaceData(f, func(data []byte, index int) error {
		font, err := r.src.fontAt(data, index)
		if err != nil {
			return err
		}
		k, err := font.Kern(nil, sfnt.GlyphIndex(left), sfnt.GlyphIndex(right), fixed.I(st.SY), hintingNone)
		if err != nil {
			return nil // 无 kern 表不是错误
		}
		// 26.6 → 1/256 px（×4）；非等比再乘 SX/SY。
		v := int64(k) * 4
		if sx, syp := st.SX, st.SY; syp > 0 && sx != syp {
			v = v * int64(sx) / int64(syp)
		}
		out = int32(v)
		return nil
	})
	if err != nil {
		return 0
	}
	return out
}
