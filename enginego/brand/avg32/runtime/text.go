package runtime

import "kizuna/enginego/brand/avg32/nls"

// drawChar 把轮廓字形合成到 PDT。笔位以基线为原点，字模自带的边距
// 负责放置上伸部、下伸部和侧边留白。完成整块绘制后由调用者呈现。
func (s *System) drawChar(buffer int, x, baseline int32, character rune, size int32, colour [3]byte) {
	if glyph := s.font.Glyph(character, size); glyph != nil {
		s.Gfx.DrawCoverage(buffer, x+int32(glyph.Left), baseline+int32(glyph.Top),
			glyph.Width, glyph.Height, glyph.Coverage, colour)
	}
}

func (s *System) drawTextChar(x, baseline int32, character rune, size int32, colour [3]byte) {
	if shadow := s.shadowColour(); shadow != nil {
		s.drawChar(0, x+1, baseline+1, character, size, *shadow)
	}
	s.drawChar(0, x, baseline, character, size, colour)
}

// drawStringAt 按脚本中的编码字节数推进半角格。轮廓字体的字宽只影响
// 字形的像素覆盖范围，原版固定格的选项排列与文字位置由 FontX 决定。
func (s *System) drawStringAt(buffer int, x, baseline int32, text []byte, size int32, colour [3]byte, shadow bool) {
	unit := max32(s.Ini().FontX, 1)
	var shadowColour *[3]byte
	if shadow {
		shadowColour = s.shadowColour()
	}
	for at := 0; at < len(text) && text[at] != 0; {
		character, length := nls.CharAt(text[at:])
		if shadowColour != nil {
			s.drawChar(buffer, x+1, baseline+1, character, size, *shadowColour)
		}
		s.drawChar(buffer, x, baseline, character, size, colour)
		x += unit
		if length > 1 {
			x += unit
		}
		at += max(length, 1)
	}
}
