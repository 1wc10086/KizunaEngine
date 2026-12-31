package gamesys

import (
	"image"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/core"
)

// AdvView uses three coordinate spaces. Older message boards are relative
// to avg_mes_window, some names are relative to avg_namebg, and the choice
// caption always starts at a local offset inside the selectable plate.
type messageLayout struct {
	name, body, choice image.Point
	size, choiceSize   int
}

func (s *Session) messageLayout() messageLayout {
	pt := image.Pt
	// WFL1 的 800×600 画板有两类，独立姓名条在正文框之上，
	// 合并姓名条则占用首行。所有坐标以实际解出的窗口为基准。
	if s.info.Width == 800 {
		y := s.messagePlate.y
		switch s.progress.product {
		case "old-kiriya", "old-train", "old-ward":
			return messageLayout{pt(65, 455), pt(103, y+18), pt(34, 5), 20, 20}
		case "old-splash", "old-quartet":
			return messageLayout{pt(71, y+7), pt(120, y+34), pt(38, 16), 20, 21}
		case "old-koki":
			return messageLayout{pt(75, y+10), pt(136, y+40), pt(42, 14), 20, 21}
		default:
			return messageLayout{pt(62, y+9), pt(105, y+38), pt(33, 12), 19, 20}
		}
	}
	if s.info.Width == 1024 {
		y := s.messagePlate.y
		name := pt(s.namePlate.x, s.namePlate.y)
		switch s.progress.product {
		case "old-mini":
			return messageLayout{name.Add(pt(18, 2)), pt(211, y+47), pt(81, 12), 22, 22}
		case "old-super":
			return messageLayout{pt(92, 461), pt(214, y+34), pt(66, 12), 22, 22}
		case "KA-065":
			return messageLayout{pt(161, 466), pt(241, y+49), pt(42, 5), 21, 22}
		case "KA-0071":
			return messageLayout{pt(161, 459), pt(241, y+42), pt(42, 12), 21, 22}
		case "KA-0073":
			return messageLayout{name.Add(pt(46, 6)), pt(229, y+40), pt(79, 8), 21, 22}
		case "KA-0075":
			return messageLayout{pt(113, 462), pt(193, y+42), pt(42, 12), 24, 24}
		case "KA-0079":
			return messageLayout{pt(161, 462), pt(205, 488), pt(42, 15), 24, 24}
		case "KA-0081":
			return messageLayout{name.Add(pt(18, 6)), pt(229, 490), pt(81, 12), 21, 22}
		case "KA-0083":
			return messageLayout{pt(161, 462), pt(241, 490), pt(57, 15), 24, 22}
		case "KA-0085":
			return messageLayout{name.Add(pt(0, 6)), pt(229, 490), pt(82, 15), 24, 22}
		case "KA-0087":
			return messageLayout{pt(89, 462), pt(241, 490), pt(57, 15), 24, 22}
		}
		return messageLayout{pt(120, 449), pt(209, 482), pt(228, 13), 24, 24}
	}
	if s.env.dorm {
		return messageLayout{pt(248, 573), pt(337, 608), pt(228, 21), 24, 24}
	}
	return messageLayout{pt(248, 571), pt(337, 612), pt(228, 13), 24, 24}
}

type messageRow struct {
	start, end int
}

// UF01 contains authored newlines, including one terminator after the
// last line. Cache byte ranges once per line so revealing a glyph never
// moves earlier text. Some translated strings exceed the 26-cell board.
func splitMessage(text string) []messageRow {
	text = strings.TrimSuffix(text, "\n")
	var rows []messageRow
	for start := 0; start <= len(text); {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += start
		}
		stop := end
		if stop > start && text[stop-1] == '\r' {
			stop--
		}
		n := 0
		for at := start; at < stop; {
			_, size := utf8.DecodeRuneInString(text[at:stop])
			if n == 26 {
				rows = append(rows, messageRow{start, at})
				start, n = at, 0
			}
			at += size
			n++
		}
		rows = append(rows, messageRow{start, stop})
		start = end + 1
	}
	return rows
}

func messageRun(text string, x, y, size int) core.TextRun {
	// Width zero disables TextPainter's secondary wrap. A run always
	// contains one authored row and fits the board before submission.
	return core.TextRun{Text: text, X: int32(x), Y: int32(y), Size: int32(size),
		Align: core.TextRunTopAligned, Color: 0xffffffff, Outline: 0xff000000}
}

func (s *Session) dialogueRuns() []core.TextRun {
	layout := s.messageLayout()
	runs := make([]core.TextRun, 0, len(s.rows)+1+len(s.choices))
	if s.text.Speaker != "" {
		runs = append(runs, messageRun(s.text.Speaker, layout.name.X, layout.name.Y, layout.size))
	}
	visible := s.visibleText()
	// TextBoardActor has three rows with a one-pixel gap. Keep
	// extra translation rows inside the strip above the command buttons.
	pitch := max(2, min(layout.size+1, 78/max(1, len(s.rows))))
	for i, row := range s.rows {
		if row.start >= len(visible) {
			break
		}
		line := visible[row.start:min(row.end, len(visible))]
		if line != "" {
			runs = append(runs, messageRun(line, layout.body.X, layout.body.Y+i*pitch, pitch-1))
		}
	}
	return runs
}

// The table at 0x74b8e0 / 0x73d8e0 is indexed by the number of choices.
// All three consumers (art, text and touch) must use the same origin.
func (s *Session) choiceBounds(i int) image.Rectangle {
	y, pitch := 295, 65
	switch len(s.choices) {
	case 2:
		y, pitch = 249, 93
	case 3:
		y, pitch = 213, 82
	case 4:
		y = 198
	case 5:
		y = 165
	}
	at := image.Pt(172, y+i*pitch)
	size := image.Pt(937, 53)
	if len(s.choicePlate) > 0 {
		size = s.choicePlate[0].rect.Size()
	}
	if s.info.Width == 800 || s.info.Width == 1024 {
		at = image.Pt((s.info.Width-size.X)/2, at.Y-60)
		if isLegacyBoard(s.progress.product) {
			// 保持选项组居中，较多选项时先缩减间距，不把末项挤到屏幕外。
			n := max(1, len(s.choices))
			pitch = min(size.Y+22, max(1, (s.messagePlate.y-24)/n))
			at.Y = (s.messagePlate.y-size.Y-(n-1)*pitch)/2 + i*pitch
		}
		// These SceneAdv tables contain separate rows for each choice
		// count. In particular the two-choice spacing need not equal
		// the pitch of the three- or four-choice plate.
		n := len(s.choices)
		if table, ok := compactChoices[s.progress.product]; ok && n >= 2 && n <= 5 && i >= 0 && i < n {
			at = image.Pt(table.x, table.y[n*(n-1)/2-1+i])
		}
	}
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

type compactChoiceTable struct {
	x int
	y [14]int
}

var compactChoices = map[string]compactChoiceTable{
	"old-mini": {210, [14]int{130, 247, 120, 208, 296, 106, 174, 242, 310, 102, 162, 222, 282, 342}},
	"KA-0079": {250, [14]int{147, 237, 110, 200, 290, 86, 156, 226, 296, 62, 132, 202, 272, 342}},
	"KA-0085": {212, [14]int{192, 285, 153, 235, 317, 141, 206, 271, 336, 108, 173, 238, 303, 368}},
	"KA-0075": {250, [14]int{147, 237, 110, 200, 290, 86, 156, 226, 296, 86, 156, 226, 296, 366}},
	"KA-0081": {214, [14]int{216, 269, 199, 252, 305, 163, 216, 269, 322, 146, 199, 252, 305, 358}},
	"KA-0071": {250, [14]int{147, 237, 110, 200, 290, 86, 156, 226, 296, 75, 145, 215, 285, 355}},
	"KA-065": {250, [14]int{147, 237, 110, 200, 290, 86, 156, 226, 296, 102, 162, 222, 282, 342}},
	"KA-0073": {214, [14]int{180, 251, 145, 215, 285, 110, 180, 250, 320, 75, 145, 215, 285, 355}},
	"KA-0083": {228, [14]int{138, 278, 110, 200, 290, 86, 156, 226, 296, 86, 146, 206, 266, 326}},
	"KA-0087": {228, [14]int{138, 278, 110, 200, 290, 86, 156, 226, 296, 108, 173, 238, 303, 368}},
}
