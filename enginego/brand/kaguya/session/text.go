package session

import (
	"strings"
	"unicode"

	"kizuna/enginego/core"
)

// 文字排版参数。原版用固定字格的位图字体，Flutter 用系统字体，
// 字宽不可能逐像素一致；这里只用「全角/半角」估算宽度来折行，
// 基线交给 TextRun 的 Y（基线语义，见 core.TextRun 注释）。
const (
	msgFontSize = 24
	msgLineGap  = 6
)

// textWidth 估算一个字符的像素宽度。
//
// 为什么不用字体度量：Go 侧没有平台字体，TextRun 的契约本身就是
// 「布局由引擎决定，Flutter 只按基线画」。东亚宽字符按一个字高，
// 其余按半字高，足以复现原版固定字格的折行位置。
func textWidth(r rune) int {
	switch {
	case r == '\t', r >= 0xff61 && r <= 0xff9f:
		return msgFontSize / 2
	case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hiragana, r),
		unicode.Is(unicode.Katakana, r), unicode.Is(unicode.Hangul, r),
		r >= 0x3000 && r <= 0x9fff, r >= 0xff00 && r <= 0xffef:
		return msgFontSize
	default:
		return msgFontSize / 2
	}
}

// wrapText 把一段文本按像素宽度折行，保留原文里的显式换行。
func wrapText(text string, width int) []string {
	if width <= 0 {
		return strings.Split(text, "\n")
	}
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		var line strings.Builder
		lineWidth := 0
		for _, r := range paragraph {
			w := textWidth(r)
			if lineWidth+w > width && line.Len() > 0 {
				lines = append(lines, line.String())
				line.Reset()
				lineWidth = 0
			}
			line.WriteRune(r)
			lineWidth += w
		}
		lines = append(lines, line.String())
	}
	return lines
}

// layoutMessage 把对白排成 TextRun。
//
// 坐标是引擎坐标系（1280x720 的逻辑画布），Y 是基线：首行基线 = 窗口
// 顶 + 内边距 + 字号（近似 ascent），之后每行加 字号+行距。
func layoutMessage(text, speaker string, x, y, width, height int) []core.TextRun {
	var runs []core.TextRun
	baseline := int32(y + msgFontSize)
	if speaker != "" {
		runs = append(runs, core.TextRun{
			Text:  speaker,
			X:     int32(x),
			Y:     int32(y + msgFontSize + 4),
			Size:  msgFontSize,
			Color: 0xffffe9a0,
		})
		baseline += msgFontSize + msgLineGap
	}
	maxLines := (height - int(baseline) + y) / (msgFontSize + msgLineGap)
	if maxLines < 1 {
		maxLines = 1
	}
	lines := wrapText(text, width)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	for i, line := range lines {
		if line == "" {
			continue
		}
		runs = append(runs, core.TextRun{
			Text:  line,
			X:     int32(x),
			Y:     baseline + int32(i*(msgFontSize+msgLineGap)),
			Size:  msgFontSize,
			Color: 0xffffffff,
		})
	}
	return runs
}
