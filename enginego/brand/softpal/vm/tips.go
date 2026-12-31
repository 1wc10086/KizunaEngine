package vm

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

type tipRecord struct {
	Params  [11]int32
	Strings [3]string
	Wrapped bool
	From, To int
}

type TipsSystem struct {
	Records [32]tipRecord
	Pending []tipRecord
	Spans []tipRecord
	Callbacks [2]uint32
	Colors [2]int32
	Mode uint16
	Count int
	Paused bool
	CustomColors bool
	Active bool
}

// tipExt follows the PAL record ring. Record indices name script slots, not
// visual layout rows, so callers can query the same entry across line wraps.
func (m *Machine) tipExt(index uint16) Outcome {
	count := map[uint16]int{36: 2, 38: 3, 39: 2, 41: 1, 42: 2}[index]
	args := m.popArgs(count)
	if len(args) != count {
		return blockOutcome()
	}
	tips := &m.Tips
	switch index {
	case 36:
		tips.Callbacks = [2]uint32{uint32(args[0]), uint32(args[1])}
		tips.Records = [32]tipRecord{}
	case 37:
		return valueOutcome(int32(max(0, tips.Count-1)))
	case 38:
		if args[0] < 0 || args[0] >= int32(len(tips.Records)) || args[2] < 0 || args[2] >= 3 {
			return valueOutcome(0)
		}
		slot, ok := dynamicStringIndex(args[1])
		if !ok {
			return valueOutcome(0)
		}
		rec := tips.Records[args[0]]
		m.Strings.Set(slot, rec.Strings[args[2]])
		return valueOutcome(rec.Params[0])
	case 39:
		switch args[1] {
		case 12, 13, 14, 15, 16, 17:
			fields := [6]int{7, 6, 5, 2, 1, 0}
			return valueOutcome(m.Text.InitArgs[fields[args[1]-12]])
		}
		if args[0] < 0 || args[0] >= int32(len(tips.Records)) {
			return valueOutcome(0)
		}
		rec := tips.Records[args[0]]
		switch selector := args[1]; {
		case selector >= 0 && selector <= 8:
			return valueOutcome(rec.Params[selector])
		case selector == 9:
			return valueOutcome(boolInt(rec.Wrapped))
		case selector == 10 || selector == 11:
			padding := int32(0)
			switch m.Font.Effect {
			case 1, 2:
				padding = 2
			case 3:
				padding = 4
			case 0:
			default:
				return valueOutcome(0)
			}
			return valueOutcome(rec.Params[selector-1] + padding)
		}
		return valueOutcome(0)
	case 40:
		if tips.Count < len(tips.Records) {
			tips.Records[tips.Count] = tipRecord{}
		}
		tips.Records[0] = tipRecord{}
		tips.Count, tips.Mode = 0, 1
	case 41:
		if slot, ok := dynamicStringIndex(args[0]); ok && slot < len(m.Strings.slots) {
			needle := m.Strings.Get(slot)
			for i := tips.Count - 1; i >= 0; i-- {
				if tips.Records[i].Strings[0] == needle {
					return valueOutcome(int32(i))
				}
			}
		}
		return valueOutcome(-1)
	case 42:
		tips.CustomColors = args[0] != -1
		if tips.CustomColors {
			tips.Colors = [2]int32{args[0], args[1]}
		}
	case 43:
		tips.Mode = 256
	case 44:
		return valueOutcome(boolInt(tips.Paused))
	case 45:
		*tips = TipsSystem{}
	case 46:
		old := tips.Paused
		tips.Paused = !old
		return valueOutcome(boolInt(old))
	}
	return valueOutcome(1)
}

func (m *Machine) captureTips(raw string) {
	t := &m.Tips
	t.Pending, t.Spans = nil, nil
	t.Active, t.Mode = true, t.Mode&0xFF00
	leading, _ := textStripDirectives(raw)
	leadingRunes := visibleTipRunes(leading[:len(leading)-len(strings.TrimLeft(leading, " \t\r\n"))])
	start, id := -1, int32(-1)
	for offset := 0; offset < len(raw); {
		left := strings.IndexByte(raw[offset:], '<')
		if left < 0 {
			break
		}
		left += offset
		right := strings.IndexByte(raw[left:], '>')
		if right < 0 {
			break
		}
		offset = left + right + 1
		tag := raw[left+1 : offset-1]
		if tag == "/d" && start >= 0 {
			before, _ := textStripDirectives(raw[:start])
			after, _ := textStripDirectives(raw[:left])
			from := max(0, visibleTipRunes(before)-leadingRunes)
			to := max(0, visibleTipRunes(after)-leadingRunes)
			if record, ok := m.tipLayout(id, raw[start:left], from, to); ok {
				t.Pending = append(t.Pending, record)
				t.Spans = append(t.Spans, record)
			}
			start = -1
		} else if suffix, ok := strings.CutPrefix(tag, "d"); ok {
			if value, err := strconv.ParseInt(suffix, 10, 32); err == nil || suffix == "" {
				id = int32(value)
				if suffix == "" {
					id = -1
				}
				start = offset
			}
		}
	}
}

func visibleTipRunes(text string) int {
	return utf8.RuneCountInString(text) - strings.Count(text, "\n")
}

func (m *Machine) tipLayout(id int32, raw string, from, to int) (tipRecord, bool) {
	first, last := -1, -1
	firstX, lastX, offset, cut := int32(0), int32(0), 0, 0
	font := m.Font
	for i, line := range m.Text.Lines {
		runes := []rune(line.Text)
		end := offset + len(runes)
		font.Size = line.Size
		if first < 0 && from >= offset && from < end {
			first, firstX = i, font.Measure(string(runes[:from-offset]))
		}
		if to > offset && to <= end {
			last, lastX, cut = i, font.Measure(string(runes[:to-offset])), offset-from
			break
		}
		offset = end
	}
	if first < 0 || last < first {
		return tipRecord{}, false
	}
	rec := tipRecord{From: from, To: to, Wrapped: first != last}
	rec.Strings[0] = raw
	lines := m.Text.Lines
	firstY, lastY := lines[first].Y, lines[last].Y
	lastH := lines[last].Size
	rec.Params = [11]int32{id, firstX, firstY, lastX, lastY + lastH, 0, 0, 0, 0, font.Size, lastH}
	if rec.Wrapped {
		split := tipRawSplit(raw, cut)
		rec.Strings[1], rec.Strings[2] = raw[:split], raw[split:]
		rec.Params[3], rec.Params[4] = font.Measure(lines[last-1].Text), lastY
		rec.Params[6], rec.Params[7], rec.Params[8] = lastY, lastX, lastY+lastH
	}
	return rec, true
}

func tipRawSplit(raw string, target int) int {
	for at, n := 0, 0; at < len(raw); {
		if raw[at] == '<' {
			if end := strings.IndexByte(raw[at:], '>'); end > 0 && textIsTag(raw[at+1:at+end]) {
				at += end + 1
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(raw[at:])
		if r != '\n' {
			if n == target {
				return at
			}
			n++
		}
		at += size
	}
	return len(raw)
}

func (m *Machine) visibleTextRunes() int {
	count := 0
	for _, line := range m.Text.Lines {
		count += utf8.RuneCountInString(line.Text)
	}
	if elapsed := m.TimeMS - m.Text.RevealStartMS; elapsed < m.Text.RevealMS {
		return int(uint64(count) * uint64(elapsed) / uint64(m.Text.RevealMS))
	}
	return count
}

func (m *Machine) updateTips(finish bool) {
	t := &m.Tips
	visible := m.visibleTextRunes()
	for len(t.Pending) != 0 && (finish || t.Pending[0].To <= visible) {
		if t.Count == 31 {
			t.Count = 0
		}
		t.Records[t.Count] = t.Pending[0]
		t.Pending = t.Pending[1:]
		t.Count++
		t.Mode = 257
	}
}

func (m *Machine) QueueTipsTick(a *Assets) {
	t := &m.Tips
	m.updateTips(false)
	if !t.Active || t.Mode&0xFF == 0 || m.modalReturn != nil || len(m.PendingGosubPoints) != 0 ||
		m.Input.ClickPush || m.Input.CancelPush || m.Input.KeyPush != 0 {
		return
	}
	if pc, ok, err := a.Points.ResolveTargetPC(t.Callbacks[0]); err == nil && ok && uint64(pc)+4 <= uint64(a.Script.Len()) {
		t.Paused = true
		m.PendingGosubPoints = append(m.PendingGosubPoints, t.Callbacks[0])
	}
}

func (m *Machine) FinishTipsText() {
	t := &m.Tips
	if !t.Active {
		return
	}
	m.updateTips(true)
	t.Active = false
	if t.Mode&0xFF00 != 0 && t.Callbacks[1] != 0 {
		m.PendingGosubPoints = append(m.PendingGosubPoints, t.Callbacks[1])
		t.Paused = false
	}
}

// ADVTextRuns keeps each color span immutable while revealing it through a
// pixel clip. The glyph cache can therefore reuse the same text surface from
// the first visible fragment to the end of the line.
func (m *Machine) ADVTextRuns() []TextLine {
	text := &m.Text
	if !text.Visible {
		return nil
	}
	runs := make([]TextLine, 0, len(text.Lines)+1)
	if text.HasName && text.NameLine.Text != "" {
		runs = append(runs, m.advNameVisual(text.NameLine))
	}
	elapsed := m.TimeMS - text.RevealStartMS
	revealing := elapsed < text.RevealMS
	if !revealing && !m.Tips.CustomColors {
		for _, line := range text.Lines {
			if line.Text != "" {
				runs = append(runs, m.ADVVisual(line))
			}
		}
		return runs
	}

	layouts := make([]advRevealLine, len(text.Lines))
	var count int
	var surfaceWidth int32
	for i, line := range text.Lines {
		font := m.Font
		font.Size = line.Size
		layouts[i] = measureADVRevealLine(&font, line.Text)
		positions := layouts[i].positions
		surfaceWidth = max(surfaceWidth, satAdd32(positions[len(positions)-1], 2))
		count += len(positions)-1
	}

	registered := revealing && text.AnimationConfigured
	progress := uint64(count) * uint64(elapsed)
	animation := newADVRevealAnimation(text, layouts, surfaceWidth, elapsed)
	offset := 0
	for row, line := range text.Lines {
		layout := layouts[row]
		runes, positions := layout.runes, layout.positions
		limit := len(runes)
		partial := int32(0)
		if revealing && !registered {
			visible := int(progress / uint64(text.RevealMS))
			if visible < offset {
				break
			}
			limit = min(limit, visible-offset)
			if limit < len(runes) {
				advance := max(0, positions[limit+1]-positions[limit])
				partial = int32(uint64(advance) * (progress % uint64(text.RevealMS)) / uint64(text.RevealMS))
			}
		}
		revealWidth := positions[limit] + partial
		clipLine := limit < len(runes)
		for from := 0; from < len(runes); {
			to := len(runes)
			run := line
			if m.Tips.CustomColors {
				position := offset + from
				for _, span := range m.Tips.Spans {
					if position < span.From {
						to = min(to, span.From-offset)
						break
					}
					if position < span.To {
						to = min(to, span.To-offset)
						run.Color = uint32(m.Tips.Colors[0]) | 0xFF000000
						run.Outline = uint32(m.Tips.Colors[1]) | 0xFF000000
						break
					}
				}
			}
			start := positions[from]
			if clipLine && start >= revealWidth {
				break
			}
			run.X += start
			run.Text = line.Text
			if from != 0 || to != len(runes) {
				run.Text = string(runes[from:to])
			}
			if registered {
				run.RevealBands = animation.bands(row, positions, from, to, m.Font.Effect)
				if len(run.RevealBands) == 0 {
					from = to
					continue
				}
			} else if clipLine && revealWidth <= positions[to] {
				run.ClipWidth = revealWidth - start
			}
			runs = append(runs, m.ADVVisual(run))
			from = to
		}
		offset += len(runes)
		animation.nextLine(positions[len(runes)])
	}
	return runs
}
