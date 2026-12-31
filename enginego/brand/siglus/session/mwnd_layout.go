// SPDX-License-Identifier: MPL-2.0

package session

// MWND 文本折行与几何辅助（Rust stage.rs mwnd_append_styled_text 的折行规则
// 与 ui.rs 窗口几何的 Go 侧实现，供 textruns.go 使用）。
//
// 为什么按"列"而不是按 rune 数折行：Siglus 的窗口宽度单位是字节/半角列
// （1 全角字 = 2 列，ASCII/半角片假名 = 1 列），并且有禁则处理（行首不能
// 出现句读/小假名，行尾不能留下开括号）。旧的 perLine/runes 切分在长行
// 或混排英文时会比原版多/少一个字，且句读落在行首。

import (
	"math"
	"unicode"
)

type mwndLine struct {
	text      string
	runeStart int // 在输入文本中的起始 rune 下标
	runeEnd   int
	colStart  int // 起始列（全角列单位，2 列/字）
	cols      int
}

func mwndRuneCols(r rune) int {
	if r < 0x80 || (r >= 0xFF61 && r <= 0xFF9F) {
		return 1
	}
	// 组合标记/零宽字符不占列。
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	return 2
}

// mwndKinsokuStart 是 Rust is_mwnd_kinsoku_moji 的集合：不允许出现在行首。
func mwndKinsokuStart(r rune) bool {
	switch r {
	case '。', '、', '！', '？', '：', '；', '」', '』', '）', '】', '〕', '〉', '》',
		'］', '｝', 'ー', '～', '…', '‥', '・', 'ゝ', 'ゞ', 'ヽ', 'ヾ', '々',
		'ぁ', 'ぃ', 'ぅ', 'ぇ', 'ぉ', 'っ', 'ゃ', 'ゅ', 'ょ', 'ゎ',
		'ァ', 'ィ', 'ゥ', 'ェ', 'ォ', 'ッ', 'ャ', 'ュ', 'ョ', 'ヮ', 'ヵ', 'ヶ',
		'!', '?', ':', ';', '%', ')', ']', '>', '}', '\'', '"', '°', '′', '.', ',':
		return true
	}
	return false
}

// mwndKinsokuEnd 是不允许留在行尾的字符（开括号/引号）。
func mwndKinsokuEnd(r rune) bool {
	switch r {
	case '「', '『', '（', '【', '〔', '〈', '《', '［', '｛', '(', '[', '{', '"', '“':
		return true
	}
	return false
}

// mwndWrapCells 按 maxCols（全角列单位，如 26 字窗口 = 52 列）贪心折行。
// 保留显式 '\n'（产生空行占位），处理行首禁则与行尾开括号。
func mwndWrapCells(text string, maxCols int) []mwndLine {
	runes := []rune(text)
	if maxCols <= 0 {
		maxCols = 52
	}
	var lines []mwndLine
	lineStart := 0
	lineCols := 0
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == '\n' {
			lines = append(lines, mwndLine{text: string(runes[lineStart:i]), runeStart: lineStart, runeEnd: i, colStart: 0, cols: lineCols})
			i++
			lineStart = i
			lineCols = 0
			continue
		}
		cw := mwndRuneCols(r)
		if lineCols+cw > maxCols && i > lineStart {
			// 行首禁则：当前字不能起行时允许它溢出本行（原版也挂一个字符）。
			if !mwndKinsokuStart(r) {
				// 行尾禁则：若本行最后一字是开括号，把它推到下一行。
				end := i
				startCols := lineCols
				if end > lineStart+1 && mwndKinsokuEnd(runes[end-1]) {
					end--
					startCols -= mwndRuneCols(runes[end])
					lines = append(lines, mwndLine{text: string(runes[lineStart:end]), runeStart: lineStart, runeEnd: end, colStart: 0, cols: startCols})
					lineStart = end
					lineCols = lineCols - startCols
					continue
				}
				lines = append(lines, mwndLine{text: string(runes[lineStart:i]), runeStart: lineStart, runeEnd: i, colStart: 0, cols: lineCols})
				lineStart = i
				lineCols = 0
				continue
			}
		}
		lineCols += cw
		i++
	}
	if lineStart < len(runes) || len(lines) == 0 {
		lines = append(lines, mwndLine{text: string(runes[lineStart:]), runeStart: lineStart, runeEnd: len(runes), colStart: 0, cols: lineCols})
	}
	return lines
}

// mwndNameTextWidth 复刻 Rust mwnd_rebuild_name_glyphs 的 nameWidth = x - spaceX：
// 名字逐字累加 advance（全角=size+spaceX，半角=(size+spaceX)/2，零宽=0）。
// Go 无字体度量，uses_font_metrics 分支回落到 columns 口径。
func mwndNameTextWidth(name string, size, spaceX int32) int32 {
	if name == "" {
		return 0
	}
	var x int32
	for _, ch := range name {
		cols := mwndRuneCols(ch)
		switch cols {
		case 0:
			// 零宽：不推进（glyph 复用前一字坐标）。
		case 1:
			x += (size + spaceX) / 2
		default:
			x += size + spaceX
		}
	}
	return x - spaceX
}

// mwndLocateRune 把文本 rune 下标换成 (行号, 行内全角列起点)。
func mwndLocateRune(lines []mwndLine, runeIdx int) (line, col int) {
	for i := range lines {
		ln := &lines[i]
		if runeIdx >= ln.runeStart && runeIdx <= ln.runeEnd {
			// 行内位置按 rune 逐个累加列宽；换行符和缩进空格按原字符算。
			runes := []rune(ln.text)
			prefixLen := runeIdx - ln.runeStart
			if prefixLen > len(runes) {
				prefixLen = len(runes)
			}
			for _, r := range runes[:prefixLen] {
				col += mwndRuneCols(r)
			}
			return i, col
		}
	}
	if len(lines) == 0 {
		return 0, 0
	}
	last := len(lines) - 1
	return last, lines[last].cols
}

// mwndAnimatedPoint 把窗口局部点套用窗口动画（围绕 pivot 缩放/旋转后平移）；
// 未激活时原样返回。
func mwndAnimatedPoint(anim mwndAnimView, x, y float64) (float64, float64) {
	if !anim.Active {
		return x, y
	}
	// 与 stage.WindowAnim.mwndAnimAffine 同一公式：pivot_abs 已含 dx/dy，
	// 旋转/缩放绕原始中心 pivot，再整体平移。
	px := float64(anim.PivotX) - float64(anim.DX)
	py := float64(anim.PivotY) - float64(anim.DY)
	sx, sy := float64(anim.ScaleX), float64(anim.ScaleY)
	rad := float64(anim.RotDeg) * 3.141592653589793 / 180
	s, c := math.Sincos(rad)
	dx := x - px
	dy := y - py
	nx := c*sx*dx - s*sy*dy
	ny := s*sx*dx + c*sy*dy
	return px + nx + float64(anim.DX), py + ny + float64(anim.DY)
}

// mwndAnimView 是 stage.WindowAnim 的会话侧镜像（避免 textruns 依赖具体
// 包内方法时被 stage 内部字段变化牵连）。
type mwndAnimView struct {
	Active bool
	DX, DY int32
	ScaleX float32
	ScaleY float32
	RotDeg float32
	Alpha  uint8
	PivotX float32
	PivotY float32
}
