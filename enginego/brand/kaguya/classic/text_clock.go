package classic

import (
	"kizuna/enginego/core"
	"strings"
	"time"
	"unicode/utf8"
)

// 行头禁则与行尾禁则。ADV01 sub_409300 用三张表判断字符类别，
// sub_4094e0 在 60 列处仅在禁则字符允许时放宽到 62 列（0x3e）。
var noLineStart = map[rune]bool{
	'、': true, '。': true, '，': true, '．': true, '・': true,
	'：': true, '；': true, '？': true, '！': true, 'ー': true,
	'…': true, '‥': true, '）': true, '］': true, '｝': true,
	'〉': true, '》': true, '」': true, '』': true, '】': true, '〕': true,
	'〗': true, '〙': true, '〟': true, '”': true, '’': true, '»': true,
	'ぁ': true, 'ぃ': true, 'ぅ': true, 'ぇ': true, 'ぉ': true, 'っ': true,
	'ゃ': true, 'ゅ': true, 'ょ': true, 'ゎ': true, 'ァ': true, 'ィ': true,
	'ゥ': true, 'ェ': true, 'ォ': true, 'ッ': true, 'ャ': true, 'ュ': true,
	'ョ': true, 'ヮ': true, 'ヵ': true, 'ヶ': true, '～': true,
	',': true, '.': true, ';': true, ':': true, '?': true, '!': true,
	')': true, ']': true, '}': true,
}

var noLineEnd = map[rune]bool{
	'（': true, '［': true, '｛': true, '〔': true, '〈': true, '《': true,
	'「': true, '『': true, '【': true, '〘': true, '〖': true, '〝': true,
	'‘': true, '“': true, '«': true, '(': true, '[': true, '{': true,
}

// 原版按 Shift-JIS 字节计列：ASCII 与半角片假名各 1 列，其余双字节 2 列。
func messageRuneCols(r rune) int {
	if r == '\t' {
		return 4
	}
	if r < 0x80 || r >= 0xff61 && r <= 0xff9f {
		return 1
	}
	return 2
}

// wrapMessageLines 按原版 sub_4094e0 的列宽规则折行：软上限 maxCols，
// 行头禁则字符最多挤到 maxCols+2，开括号不留在行尾；显式换行保留空行。
func wrapMessageLines(text string, maxCols int) []string {
	if maxCols < 2 {
		maxCols = 2
	}
	hard := maxCols + 2
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		var cur []rune
		col := 0
		flush := func() {
			if len(cur) == 0 {
				return
			}
			// 行尾不能是开括号：把它带到下一行。
			if len(cur) > 1 && noLineEnd[cur[len(cur)-1]] {
				moved := cur[len(cur)-1]
				cur = cur[:len(cur)-1]
				lines = append(lines, string(cur))
				cur = []rune{moved}
				col = messageRuneCols(moved)
				return
			}
			lines = append(lines, string(cur))
			cur = nil
			col = 0
		}
		for _, r := range para {
			cw := messageRuneCols(r)
			if len(cur) > 0 && col+cw > maxCols {
				allow := col+cw <= hard && noLineStart[r]
				if !allow {
					if noLineStart[r] && len(cur) > 1 && !noLineStart[cur[len(cur)-1]] {
						// 行首禁则：把上一个普通字符一起带到下一行，避免禁则字符打头。
						last := cur[len(cur)-1]
						cur = cur[:len(cur)-1]
						lines = append(lines, string(cur))
						cur = []rune{last}
						col = messageRuneCols(last)
					} else {
						flush()
					}
				}
			}
			cur = append(cur, r)
			col += cw
		}
		if len(cur) > 0 {
			flush()
		}
	}
	return lines
}

// 换行和字号用完整段落计算，逐字显示时只改变最后一行的可见长度。
// 时钟只在交付帧时推进，避免 CAPI 读文字和读画面时看到两个进度。
func (s *Session) startText() {
	s.visibleRunes, s.totalRunes = 0, 0
	s.textBegin = time.Time{}
	if s.skip || s.textRate <= 0 {
		return
	}
	s.totalRunes = utf8.RuneCountInString(strings.ReplaceAll(strings.TrimSpace(s.line.Text), "\n", ""))
	if s.totalRunes > 1 {
		s.visibleRunes = 1
	}
}
func (s *Session) textPending() bool {
	return s.panel.page == "" && !s.hidden && !s.voiceWindow && s.step == core.StepAwaitInput && s.visibleRunes > 0 && s.visibleRunes < s.totalRunes
}

// 打开菜单和隐藏文字时冻结进度。回到剧情的第一帧从已绘制的
// 字符数重新建立时间基准，不把用户在菜单停留的时间算入播放。
func (s *Session) pauseText() { s.textBegin = time.Time{} }
func (s *Session) tickText(now time.Time) {
	if s.voiceWindow && !now.Before(s.voiceEnd) {
		s.revealVoiceWindow()
	}
	if !s.textPending() {
		return
	}
	if s.textBegin.IsZero() {
		s.textBegin = now.Add(-time.Duration((s.visibleRunes-1)*s.textRate) * time.Second / 60)
		return
	}
	n := s.totalRunes
	if s.textRate > 0 && !s.skip {
		n = min(n, 1+int(now.Sub(s.textBegin)*60/time.Second)/s.textRate)
	}
	if s.visibleRunes != n {
		s.visibleRunes = n
		s.dirty = true
	}
}
