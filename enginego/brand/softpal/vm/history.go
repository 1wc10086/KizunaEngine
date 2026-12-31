package vm

import "strings"

// HistoryRecord is one backlog entry: name and body strings plus the raw text
// values kept for replay.
type HistoryRecord struct {
	Name  string
	Body  string
	Voice int32
	VoiceAsset string
	PC uint32
	Checkpoint int32
	FaceIcon bool
	// TextArgs are the original text command arguments.
	TextArgs [4]int32
}

// HistorySystem owns the backlog ring.
type HistorySystem struct {
	records []HistoryRecord
	// max is the ring capacity; 0 means unlimited until the host sets one.
	max int
	// active is true while the backlog view is open.
	active bool
	rect [4]int32
	layout [7]int32
	colors [2]uint32
	scroll int32
	revision uint32
	cache *historyLayout
	icons historyIcons
	iconSprites []Sprite
	checkpoint int32
	replaying bool
	replayTarget uint32
}

func newHistorySystem() HistorySystem { return HistorySystem{max: 128} }

// Records returns the backlog oldest-first.
func (h *HistorySystem) Records() []HistoryRecord { return h.records }

// Push appends one record, trimming the oldest beyond capacity.
func (h *HistorySystem) Push(rec HistoryRecord) {
	h.revision++
	h.records = append(h.records, rec)
	if h.max > 0 && len(h.records) > h.max {
		h.records = append([]HistoryRecord(nil), h.records[len(h.records)-h.max:]...)
	}
}

type historyLayout struct {
	revision uint32
	rect [4]int32
	size, wrap, pitch, nameBlock, gap int32
	height, visible int32
	records []historyRow
}

type historyRow struct {
	name string
	lines []string
	height int32
}

func (m *Machine) historyExt(index uint16, a *Assets) (Outcome, bool) {
	h := &m.History
	switch index {
	case 0: // history_init
		args := m.popArgs(9)
		if len(args) != 9 {
			return blockOutcome(), true
		}
		h.clear()
		copy(h.layout[:], args[:7])
		h.colors = [2]uint32{uint32(args[7]) | 0xFF000000, uint32(args[8]) | 0xFF000000}
		h.rect = [4]int32{0, 0, a.Width, a.Height}
	case 1: // history_begin
		h.active, h.scroll = true, 0
	case 2: // history_end
		h.active = false
	case 3:
		return valueOutcome(int32(len(h.records))), true
	case 4:
		args := m.popArgs(1)
		h.scroll = clampI32(textArg(args, 0, 0), 0, int32(len(h.records)))
	case 5:
		return valueOutcome(m.historyLayout().height), true
	case 6:
		if h.active && m.Input.ClickPush {
			m.replayHistoryAtPointer(a)
		}
	case 7:
		return valueOutcome(h.scroll), true
	case 8:
		return valueOutcome(int32(len(h.records)) - m.historyLayout().visible), true
	case 9:
		return valueOutcome(m.historyLayout().visible), true
	case 10:
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		copy(h.rect[:], args)
	case 11:
		h.clear()
	case 12:
		args := m.popArgs(1)
		if a.Registered {
			h.icons.VoiceName, _ = m.resolveResourceString(textArg(args, 0, 0), a)
			h.icons.VoiceEnabled = true
		}
	case 17, 18, 19:
		if a.Registered {
			return m.historyIconExt(index, a), true
		}
		if index != 19 {
			m.popArgs(1)
		}
	case 20:
		return m.historyReadRecord(a), true
	case 13, 14, 15, 16, 22, 23:
		if a.Registered {
			return m.historyIconExt(index, a), true
		}
		return Outcome{}, false
	default:
		return Outcome{}, false
	}
	return valueOutcome(1), true
}

func (h *HistorySystem) clear() {
	h.records = nil
	h.scroll = 0
	h.revision++
}

func (m *Machine) historyReadRecord(a *Assets) Outcome {
	args := m.popArgs(4)
	if len(args) != 4 {
		return blockOutcome()
	}
	index := args[0]
	if index < 0 || int(index) >= len(m.History.records) {
		return valueOutcome(0)
	}
	var dst [3]int
	for i := range dst {
		slot, ok := dynamicStringIndex(args[1+i])
		if !ok {
			return valueOutcome(0)
		}
		dst[i] = slot
	}
	rec := m.History.records[len(m.History.records)-int(index)-1]
	m.Strings.Set(dst[0], rec.Name)
	m.Strings.Set(dst[1], m.historyVoice(rec, a))
	m.Strings.Set(dst[2], rec.Body)
	return valueOutcome(int32(rec.PC))
}

func (m *Machine) historyVoice(rec HistoryRecord, a *Assets) string {
	if rec.VoiceAsset != "" {
		return rec.VoiceAsset
	}
	if rec.Voice != 0 && rec.Voice != 0x0FFF_FFFF {
		name, _ := m.resolveResourceString(rec.Voice, a)
		return name
	}
	return ""
}

// All scroll queries and text placement use the same cached wrapped rows.
// PAL fills the view from the bottom, in records, dropping a row if it
// crosses the top instead of clipping it.
func (m *Machine) historyLayout() *historyLayout {
	h := &m.History
	cfg := h.layout
	rect := h.rect
	size, wrap, extra := int32(24), max(1, rect[2]-rect[0]-max(0, cfg[0])-max(0, cfg[2])), int32(2)
	if m.Text.Initialized {
		size = max(1, m.Text.InitArgs[7])
		wrap = max(1, m.Text.InitArgs[4])
		if m.Text.InitArgs[0] != 0 {
			extra = m.Text.InitArgs[0]
		}
	}
	pitch := max(1, size+extra)
	if c := h.cache; c != nil && c.revision == h.revision && c.rect == rect &&
		c.size == size && c.wrap == wrap && c.pitch == pitch {
		return c
	}
	c := &historyLayout{
		revision: h.revision, rect: rect, size: size, wrap: wrap, pitch: pitch,
		nameBlock: max(0, cfg[3]), gap: max(0, cfg[6]),
		records: make([]historyRow, len(h.records)),
	}
	font := m.Font
	font.Size = size
	for i, rec := range h.records {
		row := &c.records[i]
		name, _ := textStripDirectives(rec.Name)
		body, _ := textStripDirectives(rec.Body)
		if name = strings.TrimSpace(name); name != "" {
			row.name = name
			row.height = c.nameBlock
		}
		if body = strings.TrimSpace(body); body != "" {
			row.lines = textWrapLines(&font, body, wrap)
			row.height += int32(len(row.lines)) * c.pitch
		}
		if row.name != "" || len(row.lines) != 0 {
			row.height += c.gap
		}
		c.height = satAdd32(c.height, row.height)
	}
	c.height = max(0, c.height-c.gap)
	view := max(1, rect[3]-rect[1])
	for i := len(c.records) - 1; i >= 0; i-- {
		view -= c.records[i].height
		if view < 0 {
			break
		}
		c.visible++
	}
	h.cache = c
	return c
}

func (m *Machine) historyRows(visit func(i int, row historyRow, y int32) bool) {
	h := &m.History
	layout := m.historyLayout()
	end := len(layout.records) - int(clampI32(h.scroll, 0, int32(len(h.records))-layout.visible))
	y := h.rect[3]
	for i := end - 1; i >= 0; i-- {
		row := layout.records[i]
		y -= row.height
		if y < h.rect[1] || !visit(i, row, y) {
			return
		}
	}
}

func (m *Machine) replayHistoryAtPointer(a *Assets) {
	h := &m.History
	x, y := m.Input.MouseX, m.Input.MouseY
	if !m.Text.VoiceEnabled || x < h.rect[0] || x >= h.rect[2] {
		return
	}
	layout := m.historyLayout()
	m.historyRows(func(i int, row historyRow, top int32) bool {
		if row.name != "" {
			top += layout.nameBlock
		}
		if y < top || y >= top+int32(len(row.lines))*layout.pitch {
			return true
		}
		if name := m.historyVoice(h.records[i], a); name != "" && name != "#" {
			m.stopAudio(audioGroupVoice, -1, 0)
			m.playVoiceResource(0, name, 0, 0, a)
		}
		return false
	})
}

func (m *Machine) HistoryActive() bool { return m.History.active }

func (m *Machine) HistoryTextRuns() ([]TextLine, bool) {
	h := &m.History
	if !h.active {
		return nil, false
	}
	layout := m.historyLayout()
	var lines []TextLine
	m.historyRows(func(_ int, row historyRow, y int32) bool {
		if row.name != "" {
			lines = append(lines, TextLine{Text: row.name, X: h.rect[0] + h.layout[0], Y: y, Size: layout.size, Color: h.colors[0]})
			y += layout.nameBlock
		}
		for _, run := range row.lines {
			lines = append(lines, TextLine{Text: run, X: h.rect[0] + h.layout[2], Y: y, Size: layout.size, Color: h.colors[1]})
			y += layout.pitch
		}
		return true
	})
	return lines, true
}
