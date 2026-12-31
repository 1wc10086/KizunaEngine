package glyph

import (
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// hintingNone 是 sfnt 的 hinting 参数（font.HintingNone）。
const hintingNone = font.HintingNone

// Mask 是单字形栅格化结果（coverage）。
//
// 坐标约定（与参考 GlyphBitmap 一致）：
//   - Pix 是 8-bit coverage，行优先、自上而下，len(Pix) == W*H；
//   - X 是左缘相对 pen 原点（右正，像素）；
//   - Y 是顶缘相对 baseline 的 y-down 坐标（基线以上为负）；
//   - Advance 是 1/256 px 的水平步进。
//
// 合成方按 X/Y 摆放到目标，再按 DrawMode 混合；本包不碰层。
type Mask struct {
	Pix     []byte
	W, H    int
	X, Y    int
	Advance int32
}

// Empty 报告是否无墨（宽或高为 0）。
func (m *Mask) Empty() bool { return m == nil || m.W <= 0 || m.H <= 0 }

// Mass 返回 coverage 总和（稳定的形状/权重代理，测试用）。
func (m *Mask) Mass() int {
	if m == nil {
		return 0
	}
	sum := 0
	for _, v := range m.Pix {
		sum += int(v)
	}
	return sum
}

// Rasterizer 是无状态栅格器；并发安全（每次调用自带 Buffer/vector）。
//
// 度量与字形都从 sfnt.Font 取，栅格走 x/image/vector（CPU，无 hinting）。
// hinting 关闭：参考的 swash 路径也 hint(false)，GDI 的 hinting 未取证
// （DIV-FONT-002），这里不做像素级对齐声称。
type Rasterizer struct{}

// NewRasterizer 建栅格器。
func NewRasterizer() *Rasterizer { return &Rasterizer{} }

// rasterParams 是一次栅格的完整输入。
type rasterParams struct {
	sx, sy int // 引擎像素原值（0 = 不画；不按缺省 20 替换）
	aa     AAMode
}

// Rasterize 栅格一个字符。st.Face 无效返回 glyph.no_face；AA=ClearType
// 返回 glyph.unimplemented；缺字形返回 glyph.glyph_missing（可回退）。
//
// 字号取 Style 的**原始** SX/SY：参考 `yu-font::Rasterizer::rasterize` 在
// `params.sx == 0 || params.sy == 0` 时直接返回 `GlyphBitmap::empty(0)`
// （"the engine accepts 0 and draws nothing"）。`EffectiveSX/SY` 的 0→20
// 缺省只属于排版单元宽度/行高（yu-gfx `cell_width`/`line_height`），不属
// 栅格层；在栅格层套用会把 SX=0 的单元格画成 20px 实心字。
func (r *Rasterizer) Rasterize(f Face, ch rune, st Style) (*Mask, error) {
	if !f.Valid() || f.src == nil {
		return nil, errf(CodeNoFace, SeverityFatal, "Style.Face is not set")
	}
	if st.AA == AAClearType {
		return nil, errf(CodeUnimplemented, SeverityUnimplemented,
			"ClearType is not used by the 0.495 engine and is not implemented")
	}
	if st.SX < 0 || st.SX > 0x100 || st.SY < 0 || st.SY > 0x100 {
		return nil, errf(CodeStyleRange, SeverityFatal, "SX/SY must be 0..=256 (engine clamps); got %dx%d", st.SX, st.SY)
	}
	if st.SY == 0 || st.SX == 0 {
		// 引擎接受 0 并什么都不画；步进仍为 0（参考 empty(0)）。
		return &Mask{Advance: 0}, nil
	}
	sy := st.SY
	p := rasterParams{sx: st.SX, sy: sy, aa: st.AA}

	advance, err := r.AdvancePx(f, ch, st)
	if err != nil {
		return nil, err
	}
	if ch == 0 || isSpace(ch) {
		// 空白/控制字符：有步进、无墨。
		return &Mask{Advance: advance}, nil
	}

	var mask *Mask
	err = f.src.withFaceData(f, func(data []byte, index int) error {
		font, err := f.src.fontAt(data, index)
		if err != nil {
			return err
		}
		buf := &sfnt.Buffer{}
		gid, err := font.GlyphIndex(buf, ch)
		if err != nil {
			return err
		}
		if gid == 0 {
			return errf(CodeGlyphMissing, SeverityRecoverable,
				"U+%04X has no glyph in face %s", ch, f.String())
		}
		segments, err := font.LoadGlyph(buf, gid, fixed.I(sy), nil)
		if err != nil {
			if err == sfnt.ErrColoredGlyph {
				// 彩色 emoji：按缺字形处理（不画），可回退。
				return errf(CodeGlyphMissing, SeverityRecoverable,
					"U+%04X is a colored glyph; monochrome renderer skips it", ch)
			}
			return errf(CodeBadFace, SeverityFatal, "load glyph U+%04X: %v", ch, err)
		}
		mask, err = rasterizeSegments(segments, st)
		return err
	})
	if err != nil {
		return nil, err
	}
	if mask == nil {
		mask = &Mask{}
	}
	mask.Advance = advance
	if p.aa == AANone {
		for i := range mask.Pix {
			if mask.Pix[i] >= 128 {
				mask.Pix[i] = 255
			} else {
				mask.Pix[i] = 0
			}
		}
	}
	return mask, nil
}

// AdvancePx 返回字符水平步进（1/256 px）。缺字形时返回 0 与诊断。
//
// 字号取 Style 的原始值：参考 `FontSource::advance_px` 在 `sy == 0` 时直接
// 返回 0（"no height ⇒ no advance"）。0 只在栅格/排版层是"不画"，不是
// 缺省 20 —— 用 EffectiveSY 会把 SX/SY=0 的单元格排成 20px 步进。
func (r *Rasterizer) AdvancePx(f Face, ch rune, st Style) (int32, error) {
	if !f.Valid() || f.src == nil {
		return 0, errf(CodeNoFace, SeverityFatal, "Style.Face is not set")
	}
	sy := st.SY
	if sy == 0 {
		return 0, nil
	}
	var adv int32
	err := f.src.withFaceData(f, func(data []byte, index int) error {
		font, err := f.src.fontAt(data, index)
		if err != nil {
			return err
		}
		buf := &sfnt.Buffer{}
		gid, gerr := font.GlyphIndex(buf, ch)
		if gerr != nil {
			return gerr
		}
		if gid == 0 && ch != 0 {
			return errf(CodeGlyphMissing, SeverityRecoverable,
				"U+%04X has no glyph in face %s", ch, f.String())
		}
		a, aerr := font.GlyphAdvance(buf, gid, fixed.I(sy), hintingNone)
		if aerr != nil {
			return errf(CodeBadFace, SeverityFatal, "advance U+%04X: %v", ch, aerr)
		}
		// sfnt 的 advance 是 26.6（1/64 px）；本包契约是 1/256 px ⇒ ×4。
		// 非等比 SX/SY：水平再乘 SX/SY（与栅格的 xScale 同口径）。
		v := int64(a) * 4
		if sx := st.SX; sx != sy && sy > 0 {
			v = v * int64(sx) / int64(sy)
		}
		adv = int32(v)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return adv, nil
}

// AscentPx 返回 cell 顶边到 baseline 的距离（px，y-down）。
//
// 与参考 ascent_px 同口径：hhea ascent 缩放到 sy（GDI TextOutA 的
// 位图顶行 = 字体单元顶边，baseline 在 ascent 处）。lfHeight 的整数舍入
// 未取证（DIV-FONT-011），这里给整像素（四舍五入）。
func (r *Rasterizer) AscentPx(f Face, sy int) int {
	if !f.Valid() || f.src == nil || sy <= 0 {
		return 0
	}
	var out int
	err := f.src.withFaceData(f, func(data []byte, index int) error {
		font, err := f.src.fontAt(data, index)
		if err != nil {
			return err
		}
		m, err := font.Metrics(nil, fixed.I(sy), hintingNone)
		if err != nil {
			return err
		}
		out = m.Ascent.Round()
		return nil
	})
	if err != nil {
		return sy // 兜底：至少给出一个可用的行盒高度
	}
	return out
}

// CellWidth 返回单元宽度（像素）：全角 = SX，半角 = SX/2。
func (r *Rasterizer) CellWidth(st Style, full bool) int {
	return st.CellWidth(full)
}

// rasterizeSegments 把 sfnt 轮廓栅格化成 coverage。
//
// 坐标：sfnt.Segments 已把 Y 翻成向下（字形空间）。bitmap 原点在
// (minX, minY)（字形空间，y-down），Mask.X/Y 即该原点相对 pen/baseline。
// 非等比 SX/SY 用 xScale 乘 X（在最终尺寸栅格，不是位图拉伸）。
// 合成粗体用 coverage 膨胀（dilate），剪切用 X' = X + shearTan*Y。
func rasterizeSegments(segs sfnt.Segments, st Style) (*Mask, error) {
	bounds := segs.Bounds()
	minX := bounds.Min.X.Floor()
	minY := bounds.Min.Y.Floor()
	maxX := bounds.Max.X.Ceil()
	maxY := bounds.Max.Y.Ceil()
	w := maxX - minX
	h := maxY - minY
	if w <= 0 || h <= 0 {
		return &Mask{}, nil
	}
	const maxDim = 4096
	if w > maxDim || h > maxDim {
		return nil, errf(CodeStyleRange, SeverityFatal, "glyph bitmap %dx%d exceeds %d", w, h, maxDim)
	}
	// 非等比：把 X 缩放到"最终尺寸"再栅格（不是位图拉伸）；外接框按缩放后
	// 重算，否则 bitmap 会被 clip。字号用原始值：调用方已在 SX/SY=0 时提前
	// 返回空位图（参考 rasterize 同口径），这里不再套 0→20 的排版缺省。
	xScale := 1.0
	if st.SY > 0 {
		xScale = float64(st.SX) / float64(st.SY)
	}
	shear := st.Italic.ShearTan()
	if xScale != 1 {
		sx0 := float64(minX) * xScale
		sx1 := float64(maxX) * xScale
		minX, maxX = floorF(sx0), ceilF(sx1)
		w = maxX - minX
		if w <= 0 {
			return &Mask{}, nil
		}
	}

	rast := vector.NewRasterizer(w, h)
	for _, seg := range segs {
		ax, ay := xf(seg.Args[0], minX, minY, xScale, shear)
		switch seg.Op {
		case sfnt.SegmentOpMoveTo:
			rast.MoveTo(ax, ay)
		case sfnt.SegmentOpLineTo:
			rast.LineTo(ax, ay)
		case sfnt.SegmentOpQuadTo:
			bx, by := xf(seg.Args[1], minX, minY, xScale, shear)
			cx, cy := xf(seg.Args[2], minX, minY, xScale, shear)
			rast.QuadTo(bx, by, cx, cy)
		case sfnt.SegmentOpCubeTo:
			// CFF 轮廓用 CubeTo 的三个参数（Args[0..2]）；TrueType 也用
			// Args[0..2]。sfnt 的 Args 长度是 3，不是 4 —— 这里按规范取。
			bx, by := xf(seg.Args[0], minX, minY, xScale, shear)
			cx, cy := xf(seg.Args[1], minX, minY, xScale, shear)
			dx, dy := xf(seg.Args[2], minX, minY, xScale, shear)
			rast.CubeTo(bx, by, cx, cy, dx, dy)
		}
	}
	dst := image.NewAlpha(image.Rect(0, 0, w, h))
	rast.DrawOp = draw.Src
	rast.Draw(dst, dst.Bounds(), image.Opaque, image.Point{})
	pix := append([]byte(nil), dst.Pix...)

	mask := &Mask{Pix: pix, W: w, H: h, X: minX, Y: minY}
	if st.Bold {
		// 合成粗体：膨胀半径取整（sy*0.04 clamp 0.5..2.0）。
		r := int(syntheticBoldAmount(st.SY, true) + 0.5)
		if r > 0 {
			mask = dilateMask(mask, r)
		}
	}
	return mask, nil
}

// xf 把字形空间坐标映射到 raster 空间（含 xScale 与剪切）。
func xf(p fixed.Point26_6, minX, minY int, xScale, shear float64) (float32, float32) {
	x := (float64(p.X)/64 - float64(minX)) * xScale
	y := float64(p.Y)/64 - float64(minY)
	x += shear * y
	return float32(x), float32(y)
}

// syntheticBoldAmount 复刻参考能力矩阵的合成量 (sy*0.04).clamp(0.5,2.0)。
// 以 coverage 膨胀实现（round），与参考的 embolden 语义等价（净扩约 1px）。
func syntheticBoldAmount(sy int, bold bool) float64 {
	if !bold {
		return 0
	}
	v := float64(sy) * 0.04
	if v < 0.5 {
		v = 0.5
	}
	if v > 2.0 {
		v = 2.0
	}
	return v
}

// dilateMask 把 coverage 按半径 r 做圆形膨胀（1px AA 带），返回扩大 r 的掩码。
//
// 对每个 0 像素找最近 >=128 的源像素，按欧氏距离给 AA：d<=r-0.5 全 255，
// d>=r+0.5 为 0，中间线性。与参考 render.rs::dilate 同口径。r<=2（引擎
// 字号下合成量上限 2px），O(n*r^2) 可接受。
func dilateMask(m *Mask, r int) *Mask {
	if m.Empty() || r <= 0 {
		return m
	}
	src := m.Pix
	w, h := m.W, m.H
	dst := make([]byte, len(src))
	copy(dst, src)
	span := r + 1
	full := float64(r) - 0.5
	zero := float64(r) + 0.5
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if src[i] >= 128 {
				dst[i] = src[i]
				continue
			}
			best := -1
			for dy := -span; dy <= span; dy++ {
				py := y + dy
				if py < 0 || py >= h {
					continue
				}
				for dx := -span; dx <= span; dx++ {
					px := x + dx
					if px < 0 || px >= w {
						continue
					}
					if src[py*w+px] < 128 {
						continue
					}
					d2 := dx*dx + dy*dy
					if best < 0 || d2 < best {
						best = d2
					}
				}
			}
			if best < 0 {
				continue
			}
			d := math.Sqrt(float64(best))
			var a float64
			switch {
			case d <= full:
				a = 255
			case d >= zero:
				a = 0
			default:
				a = 255 * (zero - d)
			}
			v := int(a + 0.5)
			if v > 255 {
				v = 255
			}
			if v > int(dst[i]) {
				dst[i] = byte(v)
			}
		}
	}
	// 膨胀向外扩 r：原点左/上移 r 并补边。
	pad := r
	fw, fh := w+pad*2, h+pad*2
	final := make([]byte, fw*fh)
	for y := 0; y < fh; y++ {
		for x := 0; x < fw; x++ {
			sx, sy := x-pad, y-pad
			if sx < 0 || sx >= w || sy < 0 || sy >= h {
				continue
			}
			final[y*fw+x] = dst[sy*w+sx]
		}
	}
	return &Mask{Pix: final, W: fw, H: fh, X: m.X - pad, Y: m.Y - pad, Advance: m.Advance}
}

func isSpace(ch rune) bool {
	switch ch {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0x3000, 0x00A0:
		return true
	}
	return false
}
