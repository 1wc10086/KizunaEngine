package gfx

// 原版 SurfaceFilter 先将各通道的亮度贡献存为单精度，再求和并截断。
// 预先生成三个小表，避免按像素重复乘浮点系数或过早舍去小数。
var luminance = func() [3][256]float64 {
	var table [3][256]float64
	for c, weight := range [...]float32{0.11448, 0.58661, 0.29891} {
		for i := range table[c] {
			table[c][i] = float64(float32(i) * weight)
		}
	}
	return table
}()

// Monochrome 将亮度映射到黑色与指定颜色之间，保留立绘边缘的原始透明度。
func (s *Surface) Monochrome(r, g, b byte) {
	if s.empty() {
		return
	}
	for i := 0; i < s.W*s.H*4; i += 4 {
		p := s.Pix[i : i+4]
		y := int(luminance[0][p[0]] + luminance[1][p[1]] + luminance[2][p[2]])
		p[0], p[1], p[2] = byte(y*int(b)/255), byte(y*int(g)/255), byte(y*int(r)/255)
	}
}
