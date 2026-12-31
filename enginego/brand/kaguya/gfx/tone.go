package gfx

// BlendTone 以 Win32 COLORREF 指定的颜色对亮度着色。原版 GDI 使用
// 306.085888、600.689664、117.225472 加权后右移 10 位。
// 在合成中完成换色，避免修改共享立绘，也不用为每帧动画复制一张临时图。
func (s *Surface) BlendTone(src *Surface, dx, dy int, color uint32) {
	if s.empty() || src.empty() {
		return
	}
	x0, y0, x1, y1 := clipRect(dx, dy, src.W, src.H, s.W, s.H)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	b, g, r := int(byte(color>>16)), int(byte(color>>8)), int(byte(color))
	for y := y0; y < y1; y++ {
		a := ((y-dy)*src.W + x0 - dx) * 4
		d := (y*s.W + x0) * 4
		sp := src.Pix[a : a+(x1-x0)*4]
		dp := s.Pix[d : d+len(sp)]
		for i := 0; i < len(sp); i += 4 {
			alpha := int(sp[i+3])
			if alpha == 0 {
				continue
			}
			lum := (int(sp[i])*114478 + int(sp[i+1])*586611 + int(sp[i+2])*298912) / 1000000
			bb, gg, rr := lum*b/255, lum*g/255, lum*r/255
			if alpha == 255 {
				dp[i], dp[i+1], dp[i+2], dp[i+3] = byte(bb), byte(gg), byte(rr), 255
				continue
			}
			inv := 255 - alpha
			dp[i] = byte((bb*alpha + int(dp[i])*inv) / 255)
			dp[i+1] = byte((gg*alpha + int(dp[i+1])*inv) / 255)
			dp[i+2] = byte((rr*alpha + int(dp[i+2])*inv) / 255)
			dp[i+3] = byte(alpha + int(dp[i+3])*inv/255)
		}
	}
}
