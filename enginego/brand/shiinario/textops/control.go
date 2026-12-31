package textops

// parseNumber is ScnVm::ParseNumber: a signed decimal or 0x hexadecimal
// number, terminated by ',', '.' or ' ', or a "{name}" named variable. The
// cursor is left where the executable leaves it, so PrevIsComma works.
func (s *State) parseNumber(rec *record) int {
	// Leading spaces are consumed; the cursor is then moved back onto the
	// first non-space byte, matching the executable's RPtr bookkeeping.
	for s.peek(rec, 0) == ' ' {
		s.advance(rec, 1)
	}
	if s.peek(rec, 0) == 0 {
		return 0
	}
	if s.peek(rec, 0) == '{' {
		s.advance(rec, 1)
		return s.namedValue(rec)
	}

	ch := s.peek(rec, 0)
	s.advance(rec, 1)
	sign := 1
	if ch == '-' {
		sign = -1
	} else if ch == '+' {
		// both signs are consumed; the value is parsed from the next byte.
	} else {
		// The first byte is the first digit; put it back for the loop.
		s.advance(rec, -1)
	}

	value := 0
	hex := false
	for {
		b := s.peek(rec, 0)
		s.advance(rec, 1)
		for b == 'x' {
			hex = true
			b = s.peek(rec, 0)
			s.advance(rec, 1)
		}
		if !hex {
			if b < '0' || b > '9' {
				if b != '.' && b != ',' && b != ' ' {
					s.advance(rec, -1)
				}
				return sign * value
			}
			value = int(b-'0') + value*10
			continue
		}
		if b > '9' {
			if (b < 'A' || b > 'F') && (b < 'a' || b > 'f') {
				s.advance(rec, -1)
				return sign * value
			}
			b = (b & 0xDF) - 7
		}
		if b < '0' {
			if b != '.' && b != ',' && b != ' ' {
				s.advance(rec, -1)
			}
			return sign * value
		}
		// (value-3)*16 + b == value*16 + (b - '0') for digits and for the
		// A-F adjustment above, as the executable's unsigned byte arithmetic.
		value = (value-3)*16 + int(b)
	}
}

// namedValue resolves "{name}" for a record's script context.
func (s *State) namedValue(rec *record) int {
	name := make([]byte, 0, 16)
	for {
		b := s.peek(rec, 0)
		if b == 0 || b == '}' {
			break
		}
		name = append(name, b)
		s.advance(rec, 1)
	}
	if s.peek(rec, 0) == '}' {
		s.advance(rec, 1)
	}
	if s.peek(rec, 0) == ',' {
		s.advance(rec, 1)
	}
	task := s.m.Task(rec.contextSlot)
	if task == nil {
		return 0
	}
	address, err := s.m.NamedAddress(task, name)
	if err != nil {
		return 0
	}
	value, err := s.m.ReadI32(address)
	if err != nil {
		return 0
	}
	return int(value)
}

// readField is ScnVm::ReadField: copy bytes up to "/" (eaten) or NUL (left at
// the cursor), at most 0xFE bytes. The returned slice is newly allocated.
func (s *State) readField(rec *record) []byte {
	out := make([]byte, 0, 32)
	for {
		b := s.peek(rec, 0)
		if b == '/' {
			s.advance(rec, 1)
			break
		}
		if b == 0 {
			break
		}
		out = append(out, b)
		s.advance(rec, 1)
		if len(out) >= 0xFE {
			break
		}
	}
	return out
}

// readKinsoku reads a "_P" list up to "//" (both eaten, true) or the end of
// the text (false), keeping at most 0xFE bytes; a single "/" is part of a list.
func (s *State) readKinsoku(rec *record) ([]byte, bool) {
	out := make([]byte, 0, 32)
	for {
		b := s.peek(rec, 0)
		if b == 0 {
			return out, false
		}
		if b == '/' && s.peek(rec, 1) == '/' {
			s.advance(rec, 2)
			return out, true
		}
		s.advance(rec, 1)
		if len(out) < 0xFE {
			out = append(out, b)
		}
	}
}

// previousByte returns the byte before the current position, if any.
func (s *State) previousByte(rec *record) byte {
	if len(rec.cursor) == 0 {
		return 0
	}
	frame := rec.cursor[len(rec.cursor)-1]
	if frame.pos <= 0 {
		return 0
	}
	return s.peek(rec, -1)
}

func (s *State) prevIsComma(rec *record) bool {
	return s.previousByte(rec) == ','
}

func (s *State) fontChanged(rec *record) {
	rec.fontDirty = 1
	rec.glyphsDirty = 1
}

func (s *State) useColor(rec *record, r, g, b byte) {
	rec.textR, rec.textG, rec.textB = r, g, b
}

// controlCode is ScnVm::ControlCode. The cursor is positioned on the letter
// after '_'; the letter is consumed here. The argument pointer conventions
// follow the executable (including the lookahead codes "Sa", "ca", "ba",
// "XZ", "q+", "q-", "t/", "t!", "r!" and "x/y" signs).
func (s *State) controlCode(rec *record, surface int) {
	op := s.peek(rec, 0)
	s.advance(rec, 1)
	next := s.peek(rec, 0)

	switch op {
	case '(':
		n := s.parseNumber(rec)
		if n >= 0 && n < 19 {
			s.savedX[n], s.savedY[n] = rec.x, rec.y
		}
	case ')':
		n := s.parseNumber(rec)
		if n >= 0 && n < 19 {
			rec.x, rec.y = s.savedX[n], s.savedY[n]
		}
	case 'A':
		rec.zenkaku = 0
	case 'B':
		rec.backSurface = s.parseNumber(rec)
	case 'C':
		charSet := 0
		if s.peek(rec, 0) == ',' {
			s.advance(rec, 1)
		} else {
			charSet = s.parseNumber(rec)
		}
		pitch := 1
		if s.prevIsComma(rec) {
			pitch = s.parseNumber(rec)
		}
		rec.charSet = charSet
		rec.pitchFamily = pitch
		rec.fontDirty = 1
		rec.glyphsDirty = 1
	case 'E':
		rec.edgeR = byte(s.parseNumber(rec))
		rec.edgeG = byte(s.parseNumber(rec))
		rec.edgeB = byte(s.parseNumber(rec))
		rec.edgeX = s.parseNumber(rec)
		rec.edgeY = s.parseNumber(rec)
	case 'F':
		rec.fontDirty = 1
		rec.glyphsDirty = 1
		rec.face = s.decodeText(rec, s.readField(rec))
	case 'G':
		for i := 0; i < 7; i++ {
			_ = s.parseNumber(rec)
		}
	case 'H':
		rec.fontDirty = 1
		rec.glyphsDirty = 1
		rec.height = s.parseNumber(rec)
	case 'I':
		rec.italic = s.parseNumber(rec)
		s.fontChanged(rec)
	case 'K':
		rec.katakana = 1
	case 'L':
		rec.left = s.parseNumber(rec)
	case 'O':
		rec.bkMode = 2
	case 'P':
		if list, ok := s.readKinsoku(rec); ok {
			rec.kinsoku1 = list
			if list, ok := s.readKinsoku(rec); ok {
				rec.kinsoku2 = list
				rec.kinsoku3 = s.readField(rec)
			}
		}
	case 'R', 'Y':
		rec.lineHeight = s.parseNumber(rec)
	case 'S':
		if next == 'a' {
			s.advance(rec, 1)
			rec.shadowAlpha = s.parseNumber(rec)
			return
		}
		rec.shadowR = byte(s.parseNumber(rec))
		rec.shadowG = byte(s.parseNumber(rec))
		rec.shadowB = byte(s.parseNumber(rec))
		rec.shadowX = s.parseNumber(rec)
		rec.shadowY = s.parseNumber(rec)
		if s.prevIsComma(rec) {
			rec.shadowAlpha = s.parseNumber(rec)
		}
	case 'T':
		rec.bkMode = 1
	case 'W':
		rec.wait = int32(s.parseNumber(rec))
		rec.waitStart = s.clock()
	case 'X':
		if next == 'Z' {
			s.advance(rec, 1)
			rec.widePitch = s.parseNumber(rec)
			return
		}
		pitch := s.parseNumber(rec)
		rec.pitch = pitch
		rec.widePitch = pitch * 2
		if s.prevIsComma(rec) {
			rec.spacing = s.parseNumber(rec)
		}
	case 'Z':
		rec.zenkaku = 1
		rec.zenkakuSpace = 0
	case 'a':
		rec.align = s.parseNumber(rec)
		if rec.measuring != 0 {
			rec.measuring = 0
			return
		}
		rec.aligned = 0
		s.alignLine(rec, surface)
	case 'b':
		if next == 'a' {
			s.advance(rec, 1)
			rec.bkAlpha = s.parseNumber(rec)
			return
		}
		rec.bkR = byte(s.parseNumber(rec))
		rec.bkG = byte(s.parseNumber(rec))
		rec.bkB = byte(s.parseNumber(rec))
		if s.prevIsComma(rec) {
			rec.bkAlpha = s.parseNumber(rec)
		}
	case 'c':
		if next == 'a' {
			s.advance(rec, 1)
			rec.alpha = s.parseNumber(rec)
			return
		}
		rec.textR = byte(s.parseNumber(rec))
		rec.textG = byte(s.parseNumber(rec))
		rec.textB = byte(s.parseNumber(rec))
		if s.prevIsComma(rec) {
			rec.alpha = s.parseNumber(rec)
		}
		if surface != -1 {
			s.useColor(rec, rec.textR, rec.textG, rec.textB)
		}
	case 'd':
		rec.glyphW = s.parseNumber(rec)
		if s.prevIsComma(rec) {
			rec.glyphH = s.parseNumber(rec)
		}
	case 'e':
		rec.effects = s.parseNumber(rec)
	case 'f':
		rec.weight = s.parseNumber(rec)
		s.fontChanged(rec)
	case 'g':
		rec.layer = s.parseNumber(rec)
		if s.prevIsComma(rec) {
			rec.layerIndex = s.parseNumber(rec)
		}
	case 'h':
		rec.width = s.parseNumber(rec)
		s.fontChanged(rec)
	case 'i':
		if next != '/' {
			rec.indents = nil
			rec.indent = s.parseNumber(rec)
			return
		}
		s.advance(rec, 1) // the first '/'
		if s.peek(rec, 0) == '/' {
			s.advance(rec, 1)
			rec.indents = nil
			return
		}
		text := s.readField(rec)
		if len(text) > 0 {
			rec.indents = append(rec.indents, text)
		}
	case 'k':
		rec.katakana = 0
	case 'l':
		rec.right = s.parseNumber(rec)
	case 'n':
		other := s.parseNumber(rec) % s.count()
		if s.isLive(rec) {
			s.swapRecords(rec, s.record(other))
		}
	case 'o':
		rec.strikeOut = s.parseNumber(rec)
		s.fontChanged(rec)
	case 'p':
		rec.fixedW = s.parseNumber(rec)
		if s.prevIsComma(rec) {
			rec.fixedH = s.parseNumber(rec)
		}
	case 'q':
		switch next {
		case '+':
			s.advance(rec, 1)
			rec.antialias = 1
		case '-':
			s.advance(rec, 1)
			rec.antialias = 0
		default:
			rec.quality = s.parseNumber(rec)
			s.fontChanged(rec)
		}
	case 'r':
		if rec.measuring != 0 {
			rec.measuring = 0
			return
		}
		// START can insert a cell-count break inside the translated message.
		// After a gaiji End, the same opcode is a real paragraph break.
		if rec.inTranslation || rec.utf8 {
			rec.lineCells = max(rec.lineCells, rec.cellsOnLine)
			rec.cellsOnLine = 0
			if next == '!' {
				s.advance(rec, 1)
			}
			return
		}
		rec.cellsOnLine = 0
		if next == '!' {
			s.advance(rec, 1)
			rec.lineStart = 0
		}
		if rec.lineStart == 0 {
			rec.x = rec.left
			rec.y += rec.lineHeight
			rec.x += rec.indent
		}
		rec.aligned = 0
		s.alignLine(rec, surface)
	case 's':
		rec.skipKeys = s.parseNumber(rec) & 0xFF
	case 't':
		if next == '/' {
			s.advance(rec, 1)
			rec.beforeChar = s.parseNumber(rec)
			return
		}
		if next != '!' {
			rec.afterChar = s.parseNumber(rec)
			return
		}
		s.advance(rec, 1)
		slot := s.parseNumber(rec)
		if s.isLive(rec) {
			s.runTextCallback(rec, slot)
		}
	case 'u':
		rubyIndex := s.parseNumber(rec) % s.count()
		ruby := s.record(rubyIndex)
		ruby.rubyW = s.parseNumber(rec)
		ruby.rubyH = s.parseNumber(rec)
		s.rubyRecord = rubyIndex
	case 'w':
		rec.charDelay = int32(s.parseNumber(rec))
		rec.charTime = s.clock()
	case 'x':
		if next == '-' || next == '+' {
			s.advance(rec, 1)
			dx := s.parseNumber(rec)
			rec.x += dx
			rec.left = rec.x
			return
		}
		x := s.parseNumber(rec)
		rec.x = x
		rec.left = x
	case 'y':
		if next == '-' || next == '+' {
			s.advance(rec, 1)
			rec.y += s.parseNumber(rec)
			return
		}
		rec.y = s.parseNumber(rec)
	case 'z':
		rec.zenkaku, rec.zenkakuSpace = 1, 1
	}
}

func (s *State) clock() uint32 {
	return s.m.Host().Milliseconds()
}

// tilde is ScnVm::Tilde: "~n" sets the global volume, "~+n"/"~-n" adds to it.
func (s *State) tilde(rec *record) {
	sign := s.peek(rec, 0)
	if sign == '-' || sign == '+' {
		s.advance(rec, 1)
		value := s.parseNumber(rec)
		s.m.SetEngineGlobal(engineVolumeAddress, s.m.EngineGlobal(engineVolumeAddress)+int32(value))
		return
	}
	s.m.SetEngineGlobal(engineVolumeAddress, int32(s.parseNumber(rec)))
}

// swapRecords is ScnVm::SwapRecords. The two records exchange their style,
// text and glyph state; the current record keeps the pen/cursor fields of the
// record it was before the swap, so drawing continues at the same place with
// the other record's font and colours.
func (s *State) swapRecords(current, other *record) {
	if current == nil || other == nil || current == other {
		return
	}
	a := *current
	b := *other

	// Layout state kept by the drawing record.
	keep := record{}
	keep.x, keep.y, keep.left = a.x, a.y, a.left
	keep.prevX, keep.prevY = a.prevX, a.prevY
	keep.pitch, keep.widePitch, keep.spacing = a.pitch, a.widePitch, a.spacing
	keep.lineHeight = a.lineHeight
	keep.wait, keep.waitStart, keep.waits = a.wait, a.waitStart, a.waits
	keep.state = a.state
	keep.measured = a.measured
	keep.count, keep.countMark = a.count, a.countMark
	keep.kinsoku = a.kinsoku
	keep.aligned = a.aligned
	keep.cursor = a.cursor
	keep.textAddr = a.textAddr
	keep.progress = a.progress

	*current = b
	*other = a
	current.index, other.index = a.index, b.index
	current.x, current.y, current.left = keep.x, keep.y, keep.left
	current.prevX, current.prevY = keep.prevX, keep.prevY
	current.pitch, current.widePitch, current.spacing = keep.pitch, keep.widePitch, keep.spacing
	current.lineHeight = keep.lineHeight
	current.wait, current.waitStart, current.waits = keep.wait, keep.waitStart, keep.waits
	current.state = keep.state
	current.measured = keep.measured
	current.count, current.countMark = keep.count, keep.countMark
	current.kinsoku = keep.kinsoku
	current.aligned = keep.aligned
	current.cursor = keep.cursor
	current.textAddr = keep.textAddr
	current.progress = keep.progress
	current.fontDirty = 1
	current.glyphsDirty = 0
}
