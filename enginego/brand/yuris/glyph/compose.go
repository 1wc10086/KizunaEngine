package glyph

import (
	"image/color"
	"math"
)

func sinCos(rad float64) (sin, cos float64) { return math.Sin(rad), math.Cos(rad) }

// composeGlyph 从 base coverage 合成完整字形层（参考 render.rs::compose_glyph）。
//
// 固定管线：
//
//	base coverage
//	  → outline coverage（round 膨胀，1px AA 带）
//	  → shadow coverage（整数偏移；模糊未实现）
//	  → color/COLOR2/GRADATION 着色
//	  → 自底向上：shadow → outline → fill
//	  → ROTATION（绕 pen 原点旋转整个图层，双线性，直 alpha）
//
// gradientRange 覆盖竖直渐变跨度（GradationScopeWholeRun 用），y-down 光栅坐标。
func composeGlyph(base *Mask, st Style, gradientRange *[2]float64) *Image {
	if base.Empty() {
		return &Image{Advance: base.Advance}
	}
	baseLeft, baseTop := base.X, base.Y
	baseW, baseH := base.W, base.H

	// 描边矩形（相对 pen/baseline，y-down）。
	var outlineRect *[4]int
	if st.Outline != nil && st.Outline.Width > 0 {
		r := st.Outline.Width
		outlineRect = &[4]int{baseLeft - r, baseTop - r, baseW + r*2, baseH + r*2}
	}
	// 阴影剪影：include_outline 时取描边，否则取本体。
	silhouette := [4]int{baseLeft, baseTop, baseW, baseH}
	if st.Shadow != nil && st.Shadow.IncludeOutline && outlineRect != nil {
		silhouette = *outlineRect
	}
	var shadowRect *[4]int
	if st.Shadow != nil && st.Shadow.Blur == 0 {
		s := st.Shadow
		shadowRect = &[4]int{silhouette[0] + s.DX, silhouette[1] + s.DY, silhouette[2], silhouette[3]}
	}

	// 所有层的并集。
	x0, y0 := baseLeft, baseTop
	x1, y1 := baseLeft+baseW, baseTop+baseH
	if outlineRect != nil {
		x0 = minInt(x0, outlineRect[0])
		y0 = minInt(y0, outlineRect[1])
		x1 = maxInt(x1, outlineRect[0]+outlineRect[2])
		y1 = maxInt(y1, outlineRect[1]+outlineRect[3])
	}
	if shadowRect != nil {
		x0 = minInt(x0, shadowRect[0])
		y0 = minInt(y0, shadowRect[1])
		x1 = maxInt(x1, shadowRect[0]+shadowRect[2])
		y1 = maxInt(y1, shadowRect[1]+shadowRect[3])
	}
	w := x1 - x0
	h := y1 - y0
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}

	// base coverage 放进并集。
	fill := blitMax(nil, w, h, base.Pix, baseW, baseH, baseLeft-x0, baseTop-y0)

	// 描边 coverage（膨胀后的 base）投影进并集。
	var outlineCov []byte
	if st.Outline != nil && st.Outline.Width > 0 {
		r := st.Outline.Width
		dil := dilateMask(base, r)
		ow, oh := baseW+r*2, baseH+r*2
		outlineCov = blitMax(nil, w, h, dil.Pix, ow, oh, baseLeft-r-x0, baseTop-r-y0)
	}

	// 阴影 coverage（整数偏移；模糊=0）。
	var shadowCov []byte
	if st.Shadow != nil && st.Shadow.Blur == 0 {
		s := st.Shadow
		shadowCov = make([]byte, w*h)
		switch {
		case s.IncludeOutline && outlineCov != nil:
			blitMax(shadowCov, w, h, outlineCov, w, h, s.DX, s.DY)
		default:
			blitMax(shadowCov, w, h, base.Pix, baseW, baseH, baseLeft-x0+s.DX, baseTop-y0+s.DY)
		}
	}

	rgba := make([]byte, w*h*4)

	// 自底向上：shadow → outline → fill。
	if st.Shadow != nil && shadowCov != nil {
		paintSolid(rgba, w, h, shadowCov, st.Shadow.Color)
	}
	if st.Outline != nil && outlineCov != nil {
		paintSolid(rgba, w, h, outlineCov, st.Outline.Color)
	}
	paintGradient(rgba, w, h, fill, st, y0, gradientRange)

	im := &Image{Pix: rgba, W: w, H: h, X: x0, Y: y0, Advance: base.Advance}
	if st.Rotation != 0 {
		im = rotateImage(im, float64(st.Rotation)*45)
	}
	return im
}

// blitMax 把 src coverage 以 max 混合贴到 dst 的 (ox,oy)。src/dst 尺寸可不同。
func blitMax(dst []byte, dw, dh int, src []byte, sw, sh, ox, oy int) []byte {
	if dst == nil {
		dst = make([]byte, dw*dh)
	}
	for y := 0; y < sh; y++ {
		dy := oy + y
		if dy < 0 || dy >= dh {
			continue
		}
		for x := 0; x < sw; x++ {
			dx := ox + x
			if dx < 0 || dx >= dw {
				continue
			}
			v := src[y*sw+x]
			di := dy*dw + dx
			if dst[di] < v {
				dst[di] = v
			}
		}
	}
	return dst
}

// paintSolid 用纯色以 source-over 画 coverage。
func paintSolid(rgba []byte, w, h int, cov []byte, c uint32) {
	col := rgb(c)
	for i, a := range cov {
		if a == 0 || i >= w*h {
			continue
		}
		// 直 alpha 的 source-over（与 image.go 同口径）。
		sa := uint32(a)
		di := i * 4
		da := uint32(rgba[di+3])
		outA := sa + da*(255-sa)/255
		if outA == 0 {
			continue
		}
		blendCh := func(s, d uint8) uint8 {
			v := (uint32(s)*sa + uint32(d)*da*(255-sa)/255) / outA
			if v > 255 {
				v = 255
			}
			return uint8(v)
		}
		rgba[di+0] = blendCh(col.R, rgba[di+0])
		rgba[di+1] = blendCh(col.G, rgba[di+1])
		rgba[di+2] = blendCh(col.B, rgba[di+2])
		rgba[di+3] = uint8(outA)
	}
}

// paintGradient 按 COLOR→COLOR2 在 coverage 上着色（sRGB 字节空间插值）。
func paintGradient(rgba []byte, w, h int, cov []byte, st Style, originY int, rng *[2]float64) {
	uDen := float64(w) - 1
	if uDen < 1 {
		uDen = 1
	}
	vDen := float64(h) - 1
	if vDen < 1 {
		vDen = 1
	}
	var top, bottom float64
	haveRange := false
	if rng != nil && rng[1] > rng[0] {
		top, bottom, haveRange = rng[0], rng[1], true
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			a := cov[i]
			if a == 0 {
				continue
			}
			var u, v float64
			if haveRange {
				u = float64(x) / uDen
				v = (float64(originY+y) - top) / (bottom - top)
			} else {
				u = float64(x) / uDen
				v = float64(y) / vDen
			}
			t := gradationT(st.Gradation, u, v)
			col := lerpRGB(st.Color, st.Color2, t)
			sa := uint32(a)
			di := i * 4
			da := uint32(rgba[di+3])
			outA := sa + da*(255-sa)/255
			if outA == 0 {
				continue
			}
			blendCh := func(s, d uint8) uint8 {
				val := (uint32(s)*sa + uint32(d)*da*(255-sa)/255) / outA
				if val > 255 {
					val = 255
				}
				return uint8(val)
			}
			rgba[di+0] = blendCh(col.R, rgba[di+0])
			rgba[di+1] = blendCh(col.G, rgba[di+1])
			rgba[di+2] = blendCh(col.B, rgba[di+2])
			rgba[di+3] = uint8(outA)
		}
	}
}

// rotateImage 绕 pen 原点（局部 (0,0)）顺时针旋转整个字形层，双线性采样。
// 参考 render.rs::rotate_image 同口径（未取证语义，DIV-FONT-004）。
func rotateImage(im *Image, degrees float64) *Image {
	if degrees == 0 || im.Empty() {
		return im
	}
	rad := degrees * 3.14159265358979323846 / 180
	sinv, cosv := sinCos(rad)
	corners := [4][2]float64{
		{float64(im.X), float64(im.Y)},
		{float64(im.X + im.W), float64(im.Y)},
		{float64(im.X), float64(im.Y + im.H)},
		{float64(im.X + im.W), float64(im.Y + im.H)},
	}
	minX, minY := corners[0][0], corners[0][1]
	maxX, maxY := corners[0][0], corners[0][1]
	for _, c := range corners {
		rx := c[0]*cosv - c[1]*sinv
		ry := c[0]*sinv + c[1]*cosv
		minX = minF(minX, rx)
		minY = minF(minY, ry)
		maxX = maxF(maxX, rx)
		maxY = maxF(maxY, ry)
	}
	left := floorF(minX)
	top := floorF(minY)
	w := ceilF(maxX) - left
	h := ceilF(maxY) - top
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	out := make([]byte, w*h*4)
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			rx := float64(left+dx) + 0.5
			ry := float64(top+dy) + 0.5
			// 逆旋转。
			x := rx*cosv + ry*sinv
			y := -rx*sinv + ry*cosv
			px := sampleBilinear(im, x, y)
			if px == nil {
				continue
			}
			di := (dy*w + dx) * 4
			out[di] = px.R
			out[di+1] = px.G
			out[di+2] = px.B
			out[di+3] = px.A
		}
	}
	return &Image{Pix: out, W: w, H: h, X: left, Y: top, Advance: im.Advance}
}

// sampleBilinear 双线性采样（预乘累积，返回直 alpha）。
func sampleBilinear(im *Image, x, y float64) *color.RGBA {
	fx := x - float64(im.X)
	fy := y - float64(im.Y)
	if fx < 0 || fy < 0 || fx >= float64(im.W) || fy >= float64(im.H) {
		return nil
	}
	x0 := floorF(fx)
	y0 := floorF(fy)
	tx := fx - float64(x0)
	ty := fy - float64(y0)
	var acc [4]float64
	wsum := 0.0
	weights := [4]float64{
		(1 - tx) * (1 - ty),
		tx * (1 - ty),
		(1 - tx) * ty,
		tx * ty,
	}
	ox := [4]int{0, 1, 0, 1}
	oy := [4]int{0, 0, 1, 1}
	for k := 0; k < 4; k++ {
		px, py := x0+ox[k], y0+oy[k]
		if px < 0 || py < 0 || px >= im.W || py >= im.H {
			continue
		}
		si := (py*im.W + px) * 4
		a := float64(im.Pix[si+3]) / 255
		w := weights[k]
		acc[0] += float64(im.Pix[si]) * a * w
		acc[1] += float64(im.Pix[si+1]) * a * w
		acc[2] += float64(im.Pix[si+2]) * a * w
		acc[3] += a * w
		wsum += w
	}
	if wsum <= 0 || acc[3] <= 0 {
		return &color.RGBA{}
	}
	alpha := acc[3] / wsum
	un := func(v float64) uint8 {
		val := v/wsum/alpha + 0.5
		if val < 0 {
			val = 0
		}
		if val > 255 {
			val = 255
		}
		return uint8(val)
	}
	a8 := uint8(alpha*255 + 0.5)
	if a8 == 0 {
		return &color.RGBA{}
	}
	return &color.RGBA{R: un(acc[0]), G: un(acc[1]), B: un(acc[2]), A: a8}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func floorF(v float64) int {
	i := int(v)
	if float64(i) > v {
		i--
	}
	return i
}

func ceilF(v float64) int {
	i := int(v)
	if float64(i) < v {
		i++
	}
	return i
}
