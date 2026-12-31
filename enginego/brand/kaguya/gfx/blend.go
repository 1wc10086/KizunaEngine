package gfx

import "image"

// 本文件是图层合成：不透明拷贝、alpha 混合与颜色增减。
// 所有函数都按行切片处理，只做一次矩形裁剪，内层循环不碰边界判断。

// Blit 把 src 不透明地拷到 (dx,dy)，自动裁剪。
func (s *Surface) Blit(src *Surface, dx, dy int) {
	if s.empty() || src.empty() {
		return
	}
	x0, y0, x1, y1 := clipRect(dx, dy, src.W, src.H, s.W, s.H)
	if x0 == x1 {
		return
	}
	sx0, sy0 := x0-dx, y0-dy
	sst, dst := src.stride(), s.stride()
	n := (x1 - x0) * 4
	for y := y0; y < y1; y++ {
		copy(s.Pix[y*dst+x0*4:y*dst+x1*4], src.Pix[sy0*sst+sx0*4:sy0*sst+sx0*4+n])
		sy0++
	}
}

// BlitRect 拷贝 src 的子矩形 (sx,sy,sw,sh) 到 (dx,dy)。源和目标都裁剪。
func (s *Surface) BlitRect(src *Surface, sx, sy, sw, sh, dx, dy int) {
	if s.empty() || src.empty() {
		return
	}
	// 先裁源，目标坐标跟着平移同样的量。
	x0, y0, x1, y1 := clipRect(sx, sy, sw, sh, src.W, src.H)
	if x0 == x1 {
		return
	}
	dx += x0 - sx
	dy += y0 - sy
	// 再裁目标，源坐标反推回去。
	d0x, d0y, d1x, d1y := clipRect(dx, dy, x1-x0, y1-y0, s.W, s.H)
	if d0x == d1x {
		return
	}
	sx = x0 + (d0x - dx)
	sy = y0 + (d0y - dy)
	sst, dst := src.stride(), s.stride()
	n := (d1x - d0x) * 4
	for y := 0; y < d1y-d0y; y++ {
		copy(s.Pix[(d0y+y)*dst+d0x*4:(d0y+y)*dst+d1x*4],
			src.Pix[(sy+y)*sst+sx*4:(sy+y)*sst+sx*4+n])
	}
}

// Blend 把 src 以全局 alpha（0..256，256=不透明）混合到 (dx,dy)。
//
// 公式来自原版 SurfaceBlt 的语义：非预乘的 source-over。
// 每个源像素先把自身 alpha 乘以全局 alpha（sa = srcA*alpha>>8），然后
//
//	out = src*sa + dst*(255-sa)   （再除以 255）
//
// 原版画布的底色是不透明的，所以目标 alpha 通常恒为 255，这个式子等价于
// 常见的不透明底上的 over。我们仍然把目标 alpha 也合成一遍
// （outA = sa + dstA*(1-sa)），这样把图层画到透明画布上时也不会丢 alpha。
//
// 除以 255 用整数恒等式 (t + (t>>8) + 1) >> 8，对 t<=65025 精确，
// 比每通道一次 idiv 快很多（ARM 上整数除法是几十个周期）。
func (s *Surface) Blend(src *Surface, dx, dy, alpha int) {
	if s.empty() || src.empty() || alpha <= 0 {
		return
	}
	if alpha > 256 {
		alpha = 256
	}
	x0, y0, x1, y1 := clipRect(dx, dy, src.W, src.H, s.W, s.H)
	if x0 == x1 {
		return
	}
	sx0, sy0 := x0-dx, y0-dy
	sst, dst := src.stride(), s.stride()
	n := (x1 - x0) * 4
	for y := y0; y < y1; y++ {
		sp := src.Pix[sy0*sst+sx0*4 : sy0*sst+sx0*4+n]
		dp := s.Pix[y*dst+x0*4 : y*dst+x1*4]
		sy0++
		for i := 0; i < n; i += 4 {
			sa := int(sp[i+3]) * alpha >> 8
			if sa == 0 {
				continue
			}
			if sa == 255 {
				// 完全不透明时直接覆盖，省掉三次乘法。
				dp[i] = sp[i]
				dp[i+1] = sp[i+1]
				dp[i+2] = sp[i+2]
				dp[i+3] = 255
				continue
			}
			inv := 255 - sa
			for k := 0; k < 3; k++ {
				t := int(sp[i+k])*sa + int(dp[i+k])*inv
				dp[i+k] = byte((t + 1 + (t >> 8)) >> 8)
			}
			t := sa*255 + int(dp[i+3])*inv
			dp[i+3] = byte((t + 1 + (t >> 8)) >> 8)
		}
	}
}

// BlendPlate draws the tinted message plate over an opaque scene.
// Start.exe (sub_4324e0) subtracts the transparency setting from each
// pixel's alpha before SurfaceBlt. This preserves the authored soft edge.
func (s *Surface) BlendPlate(src *Surface, dx, dy, transparency int) {
	if s.empty() || src.empty() || transparency >= 255 {
		return
	}
	transparency = max(0, transparency)
	x0, y0, x1, y1 := clipRect(dx, dy, src.W, src.H, s.W, s.H)
	if x0 == x1 {
		return
	}
	width := (x1 - x0) * 4
	for y := y0; y < y1; y++ {
		start := ((y-dy)*src.W + x0-dx) * 4
		sp := src.Pix[start : start+width]
		start = (y*s.W + x0) * 4
		dp := s.Pix[start : start+width]
		for i := 0; i < width; i += 4 {
			weight := int(sp[i+3]) - transparency
			if weight <= 0 {
				continue
			}
			inv := 255 - weight
			dp[i] = byte(div255(int(sp[i])*weight + int(dp[i])*inv))
			dp[i+1] = byte(div255(int(sp[i+1])*weight + int(dp[i+1])*inv))
			dp[i+2] = byte(div255(int(sp[i+2])*weight + int(dp[i+2])*inv))
		}
	}
}

func clampByte(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// AddColor 给每个像素加 (r,g,b)，饱和到 0..255，alpha 不动。
// 参数是 RGB 顺序，而 Pix 是 BGRA，注意下标对应关系。
func (s *Surface) AddColor(r, g, b int) {
	if s.empty() {
		return
	}
	for i := 0; i+3 < len(s.Pix); i += 4 {
		s.Pix[i] = clampByte(int(s.Pix[i]) + b)
		s.Pix[i+1] = clampByte(int(s.Pix[i+1]) + g)
		s.Pix[i+2] = clampByte(int(s.Pix[i+2]) + r)
	}
}

// MulColor 给每个像素乘 (r,g,b)/255，alpha 不动。
// 用 256 项查找表代替每像素除法，这是每帧都可能跑的路径。
func (s *Surface) MulColor(r, g, b int) {
	if s.empty() {
		return
	}
	cr, cg, cb := clampByte(r), clampByte(g), clampByte(b)
	var tb, tg, tr [256]byte
	for v := 0; v < 256; v++ {
		tb[v] = byte(div255(v * int(cb)))
		tg[v] = byte(div255(v * int(cg)))
		tr[v] = byte(div255(v * int(cr)))
	}
	for i := 0; i+3 < len(s.Pix); i += 4 {
		s.Pix[i] = tb[s.Pix[i]]
		s.Pix[i+1] = tg[s.Pix[i+1]]
		s.Pix[i+2] = tr[s.Pix[i+2]]
	}
}

// div255 对 t<=65025 精确等于 t/255（向下取整）。
func div255(t int) int { return (t + 1 + (t >> 8)) >> 8 }

// Wipe 按灰度遮罩将两张不透明的场景混合。遮罩的灰度决定像素先后，
// 32 级的软边让同一张遮罩在不同的显示刷新率下仍然平滑。
func (s *Surface) Wipe(from, to *Surface, mask []byte, level int) {
	s.wipe(from, to, mask, level, 5)
}

// WipeLINK uses the 128-level feather specified by CEffectUniversal.
// The destination may alias to when compositing the settings overlay.
func (s *Surface) WipeLINK(from, to *Surface, mask []byte, level int) {
	s.wipe(from, to, mask, level, 7)
}

func (s *Surface) wipe(from, to *Surface, mask []byte, level int, shift uint) {
	width := 1 << shift
	for pixel, threshold := range mask {
		i := pixel * 4
		weight := level - int(threshold)
		switch {
		case weight <= 0:
			copy(s.Pix[i:i+4], from.Pix[i:i+4])
		case weight >= width:
			copy(s.Pix[i:i+4], to.Pix[i:i+4])
		default:
			a := from.Pix[i:i+4]
			b := to.Pix[i:i+4]
			out := s.Pix[i:i+4]
			inv := width - weight
			out[0] = byte((int(a[0])*inv + int(b[0])*weight) >> shift)
			out[1] = byte((int(a[1])*inv + int(b[1])*weight) >> shift)
			out[2] = byte((int(a[2])*inv + int(b[2])*weight) >> shift)
			out[3] = 255
		}
	}
}

// BlendRect draws an atlas tile over an opaque destination.
func (s *Surface) BlendRect(src *Surface, region image.Rectangle, x, y int) {
	if s.empty() || src.empty() || region.Empty() || !region.In(image.Rect(0, 0, src.W, src.H)) {
		return
	}
	left, top, right, bottom := clipRect(x, y, region.Dx(), region.Dy(), s.W, s.H)
	for row := top; row < bottom; row++ {
		base := ((region.Min.Y+row-y)*src.W + region.Min.X+left-x) * 4
		start := (row*s.W + left) * 4
		for i := 0; i < (right-left)*4; i += 4 {
			a := int(src.Pix[base+i+3])
			if a == 0 {
				continue
			}
			for c := range 3 {
				s.Pix[start+i+c] = byte(div255(int(src.Pix[base+i+c])*a + int(s.Pix[start+i+c])*(255-a)))
			}
		}
	}
}
