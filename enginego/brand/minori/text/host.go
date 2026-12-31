package text

import "math"

// HeuristicMetrics 是交给宿主的排版度量。
//
// Flutter 最终用设备字体画字，Go 侧拿不到字体度量；原版 Minori 的字格本身
// 也以全角/半角为单位（消息窗按固定格宽排版），所以这里用同一套近似：
// ASCII 半角、其余全角。基线取字号的 0.88 倍，接近常见日文字体的 ascent。
// 真正需要像素级字形对齐时，应由宿主回传字体度量而不是在这里写死。
type HeuristicMetrics struct{}

// Advance 返回字符在给定字号下的水平步进。
func (HeuristicMetrics) Advance(r rune, size float32) float32 {
	if r < 0x80 {
		return size * 0.5
	}
	return size
}

// Ascent 返回基线以上的高度。
func (HeuristicMetrics) Ascent(size float32) float32 {
	return float32(math.Round(float64(size) * 0.88))
}
