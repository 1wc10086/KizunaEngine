// 本文件对应上游 src/ags.c 的 ags_drawString 与 src/gfx_draw.c 的
// gfx_drawString：把一行 SJIS 文字排成 TextRun。
//
// 上游把字形写入画布。这里把字形和包围盒保存在对应 Surface，
// 画布拷贝和窗口恢复可同步处理文字，由宿主完成最后的字形绘制。
package gfx

import (
	"unicode"
	"unicode/utf8"

	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// DrawString 对应 ags_drawString。src 使用当前剧本编码，y 是字符格顶边。
// 返回整行的 advance 与字符格矩形。
//
// 坐标换算：core.TextRun.Y 是基线，而上游按字符格顶边定位。这里用
// size*4/5（四舍五入）近似 ascent；这是宿主字体度量替代 TTF 度量后的
// 近似值，不追求与某个具体字体一致，但保证同一字号下基线稳定。
func (a *AGS) DrawString(x, y int, src string, col, size int) (advance int, rect Rect) {
	if !a.CheckParamXY(&x, &y) {
		return 0, Rect{X: x, Y: y}
	}
	c := a.GetPaletteColor(uint8(col))
	shadow := a.GetPaletteColor(uint8(a.TextDecorationColor))
	var decorations []textDecoration
	if a.TextDecorationType >= 0 && a.TextDecorationType < len(textDecorations) {
		decorations = textDecorations[a.TextDecorationType]
	}
	var painted Rect
	for _, decoration := range decorations {
		color := shadow
		if decoration.useTextColor {
			color = c
		}
		_, bounds := a.drawString(a.DIB, x+decoration.x, y+decoration.y, src, color, size, a.FontWeight)
		painted = textRectUnion(painted, bounds)
	}
	advance, rect = a.drawString(a.DIB, x, y, src, c, size, a.FontWeight)
	return advance, textRectUnion(painted, rect)
}

func textRectUnion(a, b Rect) Rect {
	if a.Empty() {
		return b
	}
	if b.Empty() {
		return a
	}
	x, y := min(a.X, b.X), min(a.Y, b.Y)
	return Rect{X: x, Y: y, W: max(a.X+a.W, b.X+b.W) - x, H: max(a.Y+a.H, b.Y+b.H) - y}
}

type textDecoration struct {
	x, y         int
	useTextColor bool
}

// 原版装饰是合成前按固定像素偏移绘制的字形，离屏拷贝需要同时保留这些字形。
var textDecorations = [16][]textDecoration{
	TextDecorationDropShadowBottom:      {{0, 1, false}},
	TextDecorationDropShadowRight:       {{1, 0, false}},
	TextDecorationDropShadowBottomRight: {{1, 1, false}},
	TextDecorationOutline:               {{-1, 0, false}, {1, 0, false}, {0, -1, false}, {0, 1, false}},
	TextDecorationBoldHorizontal:         {{1, 0, true}},
	TextDecorationBoldVertical:           {{0, 1, true}},
	TextDecorationBoldHorizontalVertical: {{1, 1, true}},
	TextDecorationDropShadowOutline:      {{-1, 0, false}, {1, 0, false}, {0, -1, false}, {0, 1, false}, {2, 2, false}},
}

// DrawStringRGB 对应 SACT 的 true-color 文字绘制，可写入临时画布。
func (a *AGS) DrawStringRGB(dst *Surface, x, y int, src string, color Color, size, weight int) int {
	advance, _ := a.drawString(dst, x, y, src, color, size, weight)
	return advance
}

func (a *AGS) drawString(dst *Surface, x, y int, src string, c Color, size, weight int) (advance int, rect Rect) {
	if dst == nil || x >= dst.Width || y >= dst.Height || size <= 0 {
		return 0, Rect{X: x, Y: y}
	}
	if src == "" {
		return 0, Rect{}
	}

	color := argbTextColor(c)
	bold := weight == FontWeightBold
	baseline := y + (size*4+2)/5 // round(4*size/5)

	pen := x
	for i := 0; i < len(src) && src[i] != 0; {
		var n int
		var text string
		if a.TextEncoding == EncodingUTF8 {
			r, size := utf8.DecodeRuneInString(src[i:])
			if size <= 0 {
				break
			}
			n = size
			text = string(r)
		} else if a.TextEncoding == EncodingGBK {
			n = gbkCharLen(src[i:])
			text = textcodec.DecodeGBK([]byte(src[i : i+n]))
		} else {
			n = sjisCharLen(src[i:])
			if n == 0 {
				break
			}
			text = textcodec.DecodeCP932([]byte(src[i : i+n]))
		}
		i += n

		// 上游按字形 advance 累加；宿主字体不可测，用字符格近似：
		// 全角（双字节/非 ASCII）= size，半角（ASCII/半角假名）= size/2。
		adv := size
		if isHalfWidth(text, n) {
			adv = size / 2
		}

		// 逐字符生成 run：宿主字体的字宽未必等于上面的格子宽度，
		// 每个字符单独定位才能钉住引擎算出的网格。
		if visibleText(text) && pen < dst.Width {
			dst.text = append(dst.text, surfaceGlyph{run: core.TextRun{
				Text:  text,
				X:     int32(pen),
				Y:     int32(baseline),
				Size:  int32(size),
				Color: color,
				Bold:  bold,
			}, bounds: Rect{X: pen, Y: y, W: max(adv, 1), H: size}})
		}
		pen += adv
	}

	advance = pen - x
	return advance, Rect{X: x, Y: y, W: advance, H: size}
}

func argbTextColor(c Color) uint32 {
	return 0xff000000 | uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

type surfaceGlyph struct {
	run    core.TextRun
	bounds Rect
}

// CopyText 与像素的非混合拷贝共用裁剪后的矩形。先快照源文字，允许同一图层内重叠拷贝。
func (s *Surface) CopyText(dx, dy int, src *Surface, rect Rect) {
	s.copyText(dx, dy, src, rect, true)
}

func (s *Surface) copyText(dx, dy int, src *Surface, rect Rect, whole bool) {
	if s == src && dx == rect.X && dy == rect.Y {
		return
	}
	glyphs := src.textIn(rect, dx-rect.X, dy-rect.Y, whole)
	s.ClearText(Rect{X: dx, Y: dy, W: rect.W, H: rect.H})
	s.text = append(s.text, glyphs...)
}

func (s *Surface) textIn(rect Rect, dx, dy int, whole bool) []surfaceGlyph {
	var out []surfaceGlyph
	for _, glyph := range s.text {
		// 宿主以整字绘制。沿拷贝边缘保留完整字格，避免把残字画到目标区域之外。
		if clipped, ok := Intersect(glyph.bounds, rect); !ok || (whole && clipped != glyph.bounds) {
			continue
		}
		glyph.bounds.X += dx
		glyph.bounds.Y += dy
		glyph.run.X += int32(dx)
		glyph.run.Y += int32(dy)
		out = append(out, glyph)
	}
	return out
}

// ClearText 清除与已覆盖像素相交的字形。
func (s *Surface) ClearText(rect Rect) {
	if s == nil || rect.Empty() {
		return
	}
	kept := s.text[:0]
	for _, glyph := range s.text {
		if _, hit := Intersect(glyph.bounds, rect); !hit {
			kept = append(kept, glyph)
		}
	}
	clear(s.text[len(kept):])
	s.text = kept
}

func (a *AGS) ClearTextRect(rect Rect) { a.DIB.ClearText(rect) }

// ViewTextRuns 将世界坐标换成窗口坐标，供普通合成和批量帧共用。
func (a *AGS) ViewTextRuns() []core.TextRun {
	if a.DIB == nil {
		return nil
	}
	var out []core.TextRun
	view := a.ViewArea
	surface := a.DIB
	if a.window != nil {
		surface = a.window
		view.X, view.Y = 0, 0
	}
	for _, glyph := range surface.text {
		if _, ok := Intersect(glyph.bounds, view); ok {
			run := glyph.run
			run.X -= int32(view.X)
			run.Y -= int32(view.Y)
			out = append(out, run)
		}
	}
	return out
}

// isHalfWidth 判断字符在字格里是否占半角：ASCII 与 SJIS 单字节
// （半角假名）是半角，其余（全角假名/汉字）占一格。
func isHalfWidth(text string, byteLen int) bool {
	r, _ := utf8.DecodeRuneInString(text)
	if r < 0x80 {
		return true
	}
	return byteLen == 1
}

// visibleText 判断解码后的字符是否需要交给宿主：空白和控制字符没有可见
// 字形（advance 已单独计入），不生成空 run。
func visibleText(text string) bool {
	r, _ := utf8.DecodeRuneInString(text)
	return r != ' ' && r != '\u3000' && !unicode.IsControl(r)
}
