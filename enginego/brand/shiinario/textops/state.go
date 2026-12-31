package textops

import (
	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

const (
	// The executable's surface table size (ScnVm.h SurfaceCount).
	textSurfaceCount = 1024
	// Engine globals shared by "$"/"{"/"}" and "~".
	rubyMarkXAddress   = 0x5E3AA8
	rubyMarkYAddress   = 0x5E3AF4
	rubyEndXAddress    = 0x5E3AAC
	rubyEndYAddress    = 0x5E3AF8
	engineVolumeAddress = 0x5E3B00
	// Macro table size and nesting limit (ScnVm.Text.cpp).
	macroSlots   = 0x101
	maxMacroDepth = 1000
	// m_rubyRecord's value in ScnVm.h.
	defaultRubyRecord = 16
)

// State owns the per-machine text records. It is intentionally private:
// callers only need Register, which installs the handlers and keeps State
// reachable through their closures.
type State struct {
	m       *runtime.Machine
	records []*record
	// Engine-wide text state (not part of a record in ScnVm).
	rubyRecord int
	macros     [][]byte
	saved      *record
	// 0064 and 0065 read the last after-character callback's data across slots.
	charBox    [4]int
	charBytes  [4]byte
	charLength int

	translations translatedStrings
	// 009C's table (ScnVm::m_glyphs250), keyed by (text record, index).
	glyphs250 map[glyph250Key]*glyph250Def
	fonts      *Fonts
	// "_(" / "_)" pen save slots, engine-wide as in ScnVm.
	savedX [19]int
	savedY [19]int
	// Snapshots taken by 00A0 and redrawn by 00A1, one per text record.
	snapshots []snapshot
}

// snapshot is ScnVm's per-record 0x2C48-byte 00A0 copy plus the cursor limit
// 00A1 keeps at its end. Only the fields that matter to semantics are copied.
type snapshot struct {
	rec        *record
	limit      int
	charTime   uint32
	waitStart  uint32
	waits      bool
}

// glyph250Key is one 009C table key: a text record and a character index in it.
type glyph250Key struct {
	record, index int
}

// glyph250Def owns the coverage snapshot taken by 009C.
type glyph250Def struct {
	code          uint16
	width, height int
	coverage      []byte
}

// glyph250For returns the lowest-index
// definition for record whose code matches the drawn character's bytes (a
// single byte sign-extended, otherwise the big-endian pair, as DrawGlyph
// computes it). The table is empty for every non-v2.50 game, so the scan
// costs nothing there.
func (s *State) glyph250For(record int, ch []byte) (*glyph250Def, bool) {
	if len(s.glyphs250) == 0 || len(ch) == 0 {
		return nil, false
	}
	var code uint16
	if len(ch) == 1 {
		code = uint16(int16(int8(ch[0])))
	} else {
		code = uint16(ch[0])<<8 | uint16(ch[1])
	}
	var def *glyph250Def
	best := 0
	found := false
	for key, glyph := range s.glyphs250 {
		if key.record == record && glyph.code == code && (!found || key.index < best) {
			def, best, found = glyph, key.index, true
		}
	}
	return def, found
}

// cursorFrame is one text source. text == nil means the engine's flat address
// space at addr; otherwise it is a macro body and addr is unused.
type cursorFrame struct {
	text []byte
	addr uint32
	pos  int
	// macro marks a macro body; a zero macro frame reads the flat address
	// space at addr instead, so an empty macro is distinguishable from EOF.
	macro bool
}

// record mirrors the dword fields of a ScnVm text record that affect layout.
// Field names follow ScnVm.Text.cpp's R* enum. Font handles and their glyph cache are managed by Fonts.
type record struct {
	index int

	// CreateFontA arguments.
	height, width, weight int
	italic, strikeOut     int
	quality, charSet      int
	pitchFamily           int
	face                  string

	// Layout.
	x, y, left, prevX, prevY int
	pitch, widePitch, spacing int
	lineHeight               int
	right, indent            int
	lineStart, wrapped       int
	kinsoku                  int
	align, aligned           int
	measured                 int
	measuring                int
	count, countMark         int
	cellsOnLine, lineCells   int
	lastKind                gaiji.Kind
	inTranslation            bool
	translatedText           bool
	state                    int
	contextSlot              int

	// Timing.
	waits                          bool
	wait                           int32
	waitStart                      uint32
	charDelay                      int32
	charTime                       uint32
	skipKeys                       int
	antialias                      int

	// Control-code flags.
	zenkaku, zenkakuSpace, katakana int
	afterChar, beforeChar           int
	effects                         int
	fontDirty, glyphsDirty          int
	colorDirty                      int

	// Colours and effects.
	textR, textG, textB          byte
	edgeR, edgeG, edgeB          byte
	shadowR, shadowG, shadowB    byte
	bkR, bkG, bkB                byte
	shadowX, shadowY             int
	edgeX, edgeY                 int
	alpha, bkAlpha, shadowAlpha  int
	bkMode                       int
	backSurface                  int

	// Glyph cell sizes and layers.
	glyphW, glyphH int
	fixedW, fixedH int
	layer, layerIndex int
	offsetX, offsetY int

	// Ruby.
	rubyW, rubyH int
	rubyRecord   int

	// Lists from "_P" and "_i".
	indents                       [][]byte
	kinsoku1, kinsoku2, kinsoku3 []byte

	// Text state.
	textAddr  uint32
	utf8      bool
	cursor    []cursorFrame
	progress  int


	// Ruby execution state.
	inRuby      bool
	ruby        *record
	rubyRetX    int
	rubyRetY    int
	rubyRetPitch int
	rubyRetWide int
	markX, markY int
}

func newRecord(index int) *record {
	r := &record{index: index}
	// ScnVm::ResetRecord.
	r.height = 0x10
	r.weight = 400
	r.face = "ＭＳ ゴシック"
	r.backSurface = -1
	r.bkMode = 1
	r.alpha = 0x100
	r.bkAlpha = 0x100
	r.shadowAlpha = 0x100
	r.textR, r.textG, r.textB = 0xFF, 0xFF, 0xFF
	r.shadowX, r.shadowY = 1, 1
	r.edgeX, r.edgeY = 1, 1
	r.pitch = 8
	r.widePitch = 0x10
	r.lineHeight = 0x10
	r.waits = true
	r.right = 0x280
	r.lineStart = 1
	r.zenkaku = 1
	r.afterChar = -1
	r.beforeChar = -1
	r.fontDirty = 1
	r.layer = -1
	r.rubyRecord = -1
	return r
}

func newState(m *runtime.Machine) *State {
	count := m.Config().TextRecords
	if count <= 0 {
		count = runtime.DefaultTextRecords
	}
	s := &State{
		m:         m,
		records:   make([]*record, count),
		saved:     nil,
		glyphs250: make(map[glyph250Key]*glyph250Def),
	}
	for i := range s.records {
		s.records[i] = newRecord(i)
	}
	s.snapshots = make([]snapshot, count)
	if count > 0 {
		s.rubyRecord = defaultRubyRecord % count
	}
	if host, ok := m.Host().(interface{ TextFonts() *Fonts }); ok {
		s.fonts = host.TextFonts()
	}
	s.macros = make([][]byte, macroSlots)
	return s
}

func (s *State) count() int { return len(s.records) }

func (s *State) record(index int) *record {
	if len(s.records) == 0 {
		return newRecord(0)
	}
	if index < 0 || index >= len(s.records) {
		index = 0
	}
	return s.records[index]
}

func (s *State) current(task *vm.Task) *record {
	return s.record(int(task.TextRecord))
}

func (s *State) runTextCallback(rec *record, slot int) int32 {
	task := s.m.Task(slot)
	if task == nil {
		return 0
	}
	task.TextRecord = uint32(rec.index)
	return s.m.RunSlotSync(slot)
}

func (s *State) surface(value int32) int {
	// 0084/0083 map everything outside the table (and below -1) to -1.
	if value < -1 || value >= textSurfaceCount {
		return -1
	}
	return int(value)
}

// peek returns the byte at offset from the current cursor source. A read
// failure or an offset outside a macro body reads as NUL, which is how both
// engines treat the end of a piece of text.
func (s *State) peek(rec *record, offset int) byte {
	if len(rec.cursor) == 0 {
		return 0
	}
	frame := &rec.cursor[len(rec.cursor)-1]
	at := frame.pos + offset
	if at < 0 {
		return 0
	}
	if frame.macro {
		if at >= len(frame.text) {
			return 0
		}
		return frame.text[at]
	}
	value, err := s.m.ReadByte(frame.addr + uint32(at))
	if err != nil {
		return 0
	}
	return value
}

// peekN copies up to n bytes from the current source, stopping at its end.
func (s *State) peekN(rec *record, n int) []byte {
	out := make([]byte, 0, n)
	for i := 0; i < n; i++ {
		value := s.peek(rec, i)
		if value == 0 {
			break
		}
		out = append(out, value)
	}
	return out
}

func (s *State) advance(rec *record, n int) {
	if len(rec.cursor) == 0 {
		return
	}
	frame := &rec.cursor[len(rec.cursor)-1]
	if frame.pos+n < 0 {
		frame.pos = 0
	} else {
		frame.pos += n
	}
	rec.progress += n
	if rec.progress < 0 {
		rec.progress = 0
	}
}

func (s *State) pushMacro(rec *record) {
	n := uint32(s.parseNumber(rec))
	if n >= macroSlots {
		return
	}
	if len(rec.cursor) >= maxMacroDepth {
		return
	}
	rec.cursor = append(rec.cursor, cursorFrame{text: s.macros[n], pos: 0, macro: true})
}

func (s *State) popMacro(rec *record) bool {
	if len(rec.cursor) <= 1 {
		return false
	}
	rec.cursor = rec.cursor[:len(rec.cursor)-1]
	return true
}

func (s *State) defineMacro(rec *record) {
	n := s.parseNumber(rec)
	if n < 0 || n >= macroSlots {
		return
	}
	text := s.readField(rec)
	if text == nil {
		text = []byte{}
	}
	s.macros[n] = append([]byte(nil), text...)
}

func cloneBytes(data []byte) []byte {
	if data == nil {
		return nil
	}
	return append([]byte(nil), data...)
}

func cloneFrame(frame cursorFrame) cursorFrame {
	return cursorFrame{text: cloneBytes(frame.text), addr: frame.addr, pos: frame.pos, macro: frame.macro}
}

func cloneRecord(src *record) *record {
	if src == nil {
		return nil
	}
	dst := *src
	dst.cursor = make([]cursorFrame, len(src.cursor))
	for i := range src.cursor {
		dst.cursor[i] = cloneFrame(src.cursor[i])
	}
	dst.indents = make([][]byte, len(src.indents))
	for i := range src.indents {
		dst.indents[i] = cloneBytes(src.indents[i])
	}
	dst.kinsoku1 = cloneBytes(src.kinsoku1)
	dst.kinsoku2 = cloneBytes(src.kinsoku2)
	dst.kinsoku3 = cloneBytes(src.kinsoku3)
	if src.ruby != nil {
		dst.ruby = cloneRecord(src.ruby)
	}
	return &dst
}

func cloneCursor(src []cursorFrame) []cursorFrame {
	dst := make([]cursorFrame, len(src))
	for i := range src {
		dst[i] = cloneFrame(src[i])
	}
	return dst
}

// startText is ScnVm::SetText: it rewinds the record to a new string but keeps
// the record's style, font and colour.
func (s *State) startText(rec *record, address uint32) {
	address = s.translations.address(s.m, address)
	rec.textAddr = address
	rec.translatedText = s.hasTranslation(address)
	rec.utf8 = !rec.translatedText && s.utf8At(address)
	rec.cursor = append(rec.cursor[:0], cursorFrame{addr: address})
	if rec.utf8 && s.peek(rec, 0) == 0xEF && s.peek(rec, 1) == 0xBB && s.peek(rec, 2) == 0xBF {
		rec.cursor[0].pos = 3
	}
	rec.state = 1
	rec.lastKind = gaiji.None
	rec.inTranslation = false
	rec.cellsOnLine = 0
	rec.waits = true
	rec.count = 0
	rec.countMark = 0
	rec.measured = 0
	rec.measuring = 0
	rec.kinsoku = 0
	rec.aligned = 0
	rec.prevX = rec.x
	rec.prevY = rec.y
	rec.wait = 0
	rec.charTime = 0
	rec.waitStart = 0
	rec.progress = 0
	rec.inRuby = false
	rec.ruby = nil
	rec.markX = rec.x
	rec.markY = rec.y
	if len(rec.indents) > 1 && rec.indents[1] != nil {
		rec.indent = 0
	}
}
