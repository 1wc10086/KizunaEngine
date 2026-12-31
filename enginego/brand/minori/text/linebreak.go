// Package text 移植 Tyranor-Next-Minori 的文本排版逻辑：断行、正文标记解析、
// 注音和文本盒排版。它只产出逻辑坐标，字形栅格化与绘制由 Flutter 宿主完成。
package text

import "strings"

// shadowPad 是阴影让每个字符多占的宽度，与排版层的 ShadowOffset 相同。
const shadowPad float32 = 2

// HangChars 是允许悬挂在行尾的标点。
const HangChars = "．。、」』）？！"

// IsHang 报告 c 是否允许悬挂在行尾。
func IsHang(c rune) bool { return strings.ContainsRune(HangChars, c) }

func isHangOpen(c rune) bool  { return c == '―' || c == '｜' }
func isHangClose(c rune) bool { return c == '‖' || c == '／' }

// Line 是断行器产出的一行。
type Line struct {
	Text          string
	StartX        float32
	ExplicitBreak bool
}

// LineBreaker 按字符宽度累积笔位，在行宽用尽时折行。
//
// 连续的西文单词整体挪到下一行，中日文等其它字符仍逐字折行。
type LineBreaker struct {
	left      float32
	right     float32
	cell      float32
	shadow    bool
	autowrap  bool
	pen       float32
	hangOpen  int
	hangWidth float32
	// word 是当前行里正在排的西文单词：（在行内文本中的字节起点，起点处的笔位）。
	word  *wordStart
	lines []Line
}

type wordStart struct {
	start int
	pen   float32
}

// isWordChar 报告 c 是否属于西文单词：非空格的 ASCII 可见字符和拉丁字母。
// 连续的这类字符整体折行，中日文等其它字符仍逐字折行。
func isWordChar(c rune) bool {
	return (c >= '!' && c <= '~') || (c >= '\u00C0' && c <= '\u024F') || c == '\u2019' || c == '\u201D'
}

// NewLineBreaker 创建断行器。
//
// rectLeft、rectRight 是排版区域的左右边界；cell 是字号，用于预留一个字符的
// 折行余量；shadow 为真时每个字符多占 shadowPad 的阴影宽度；autowrap 为假时
// 只在显式换行处断行。
func NewLineBreaker(rectLeft, rectRight, cell float32, shadow, autowrap bool) *LineBreaker {
	return &LineBreaker{
		left:     rectLeft,
		right:    rectRight,
		cell:     cell,
		shadow:   shadow,
		autowrap: autowrap,
		pen:      rectLeft,
		lines:    []Line{{StartX: rectLeft}},
	}
}

// limits 返回软、硬两个右界：软界内正常放字；软界到硬界之间只允许悬挂标点，
// 关闭自动折行时也放行。
func (b *LineBreaker) limits() (soft, hard float32) {
	hard = b.right - b.cell + 1
	if b.shadow {
		hard -= shadowPad
	}
	return hard - b.cell, hard
}

func (b *LineBreaker) newline(explicit bool) {
	b.word = nil
	start := b.left
	if b.hangOpen > 0 {
		start += b.hangWidth
	}
	b.pen = start
	b.lines = append(b.lines, Line{StartX: start, ExplicitBreak: explicit})
}

// PushChar 追加一个字符及其步进宽度，必要时先折行。
func (b *LineBreaker) PushChar(c rune, advance float32) {
	extra := float32(0)
	if b.shadow && c != '￥' && c != '№' {
		extra = shadowPad
	}
	adv := advance + extra
	soft, hard := b.limits()
	wordChar := isWordChar(c)
	if !wordChar {
		b.word = nil
	}
	if !(b.pen <= soft || (b.pen < hard && (IsHang(c) || !b.autowrap))) {
		if b.word != nil && wordChar && b.word.start > 0 {
			// 整个单词挪到下一行，不在单词中间断开。
			line := &b.lines[len(b.lines)-1]
			moved := line.Text[b.word.start:]
			line.Text = line.Text[:b.word.start]
			width := b.pen - b.word.pen
			b.newline(false)
			last := &b.lines[len(b.lines)-1]
			last.Text += moved
			b.pen += width
			b.word = &wordStart{start: 0, pen: b.pen - width}
		} else {
			b.newline(false)
		}
	}
	if wordChar && b.word == nil {
		b.word = &wordStart{start: len(b.lines[len(b.lines)-1].Text), pen: b.pen}
	}
	if isHangOpen(c) {
		if b.hangOpen == 0 {
			b.hangWidth = adv
		}
		b.hangOpen++
	} else if isHangClose(c) {
		b.hangOpen--
	}
	last := &b.lines[len(b.lines)-1]
	last.Text += string(c)
	b.pen += adv
}

// PushBreak 开始新的一行，并把它标记为显式换行。
func (b *LineBreaker) PushBreak() { b.newline(true) }

// Finish 返回所有行；末尾既没有内容也没有显式换行的空行会被丢弃。
func (b *LineBreaker) Finish() []Line {
	if n := len(b.lines); n > 0 {
		last := b.lines[n-1]
		if last.Text == "" && !last.ExplicitBreak {
			b.lines = b.lines[:n-1]
		}
	}
	return b.lines
}
