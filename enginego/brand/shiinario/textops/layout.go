package textops

import (
	"unicode"
	"unicode/utf8"

	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core"
)

// stepTaskText advances the record without re-executing the 0083 opcode.
func (s *State) stepTaskText(task *vm.Task, synchronous bool) bool {
	rec := s.current(task)
	surface := s.surface(int32(task.TextSurface))
	rec.contextSlot = task.Slot
	progress := rec.progress
	waits := rec.waits
	if synchronous {
		rec.waits = false
	}
	s.textStep(rec, surface, synchronous)
	if synchronous {
		rec.waits = waits
	}
	if rec.state == 0 {
		task.Flags &^= vm.FlagTextWait
		return true
	}
	if rec.progress == progress {
		s.m.SetWaitReason(runtime.WaitText)
		return false
	}
	return true
}

// isLive reports whether rec is one of the machine's real records rather than
// a measurement clone.
func (s *State) isLive(rec *record) bool {
	return rec != nil && rec.index >= 0 && rec.index < len(s.records) && s.records[rec.index] == rec
}

// textStep is ScnVm::TextStep: control codes up to the next drawable character,
// which is laid out and emitted as a run. It stops at the end of the text, at a
// wait, or at the next character when the record has waits on.
func (s *State) textStep(rec *record, surface int, ignoreWaits bool) {
	s.alignLine(rec, surface)
	rec.state = 2

	if !ignoreWaits && rec.waits {
		// The skip keys were read from v2.33 on and only while waits are on.
		if rec.skipKeys != 0 && s.m.Version() >= 233 && s.skipPressed(rec.skipKeys) {
			rec.waits = false
		}
		if rec.wait != 0 {
			if uint32(s.clock()-rec.waitStart) < uint32(rec.wait) {
				return
			}
			rec.wait = 0
		}
	}
	if surface >= 0 {
		s.useColor(rec, rec.textR, rec.textG, rec.textB)
	}

	for {
		b := s.peek(rec, 0)
		next := s.peek(rec, 1)
		s.advance(rec, 1)
		literal := false

		switch b {
		case 0:
			// A macro's NUL returns to its caller; the main text's NUL ends.
			if s.popMacro(rec) {
				continue
			}
			rec.state = 0
			return
		case '$':
			if next == '$' {
				literal = true
			} else {
				rec.markX, rec.markY = rec.x, rec.y
				rec.countMark = rec.count
				s.m.SetEngineGlobal(rubyMarkXAddress, int32(rec.x))
				s.m.SetEngineGlobal(rubyMarkYAddress, int32(rec.y))
				continue
			}
		case '*':
			if next == '*' {
				literal = true
			} else {
				s.pushMacro(rec)
				continue
			}
		case '+':
			if next == '+' {
				literal = true
			} else {
				s.defineMacro(rec)
				continue
			}
		case '@':
			if next == '@' {
				literal = true
			} else {
				if rec.katakana == 0 {
					rec.katakana = 1
				} else {
					rec.katakana = 0
				}
				continue
			}
		case '_':
			if next == '_' {
				literal = true
			} else {
				s.controlCode(rec, surface)
				if !ignoreWaits && rec.wait != 0 {
					return
				}
				continue
			}
		case '{':
			if next == '{' {
				literal = true
			} else {
				s.rubyStart(rec)
				continue
			}
		case '}':
			if next == '}' {
				literal = true
			} else {
				s.rubyEnd(rec)
				continue
			}
		case '|':
			if next == '|' {
				literal = true
			} else {
				if rec.zenkaku == 0 {
					rec.zenkaku = 1
				} else {
					rec.zenkaku = 0
				}
				continue
			}
		case '~':
			if next == '~' {
				literal = true
			} else {
				s.tilde(rec)
				continue
			}
		}

		// A literal character (or an escaped marker's second byte) is drawn.
		// For an ordinary byte the executable rewinds to it before TakeChar;
		// an escape leaves the cursor on the second marker byte.
		if !literal {
			s.advance(rec, -1)
		}
		if !s.drawChar(rec, surface) {
			return
		}
	}
}

// drawChar is ScnVm::DrawChar: layout around the character, emit its run, then
// advance the pen and wrap. It returns false when a wait ends the step.
func (s *State) drawChar(rec *record, surface int) bool {
	now := s.clock()
	if rec.waits && rec.charDelay != 0 {
		if uint32(now-rec.charTime) < uint32(rec.charDelay) {
			return false
		}
		rec.charTime = s.clock()
	}
	dc := surface >= 0
	if dc && rec.fontDirty != 0 {
		// Font handles live in the host; the semantic style below is updated.
		rec.fontDirty = 0
	}
	if rec.indent == 0 {
		s.findIndent(rec, dc)
	}
	if (rec.translatedText || rec.utf8) && rec.left < 0 {
		shift := -rec.left
		rec.left = 0
		rec.x += shift
		rec.prevX += shift
	}

	ch, cells := s.takeChar(rec)
	if len(ch) == 0 {
		rec.state = 0
		return true
	}
	kind := s.charKind(rec, ch)
	if kind == gaiji.Letters && rec.lastKind != gaiji.Letters && dc && rec.x > rec.left+rec.indent &&
		s.pastRight(s.translationRight(rec), rec.x+s.translatedWordWidth(rec, ch, cells)-1) {
		s.wrapBefore(rec)
	}
	noteKind(rec, kind)
	rec.cellsOnLine++

	// Wrap before a character that would cross the right edge and may not
	// end a line (the second "_P" list).
	if s.pastRight(rec.right, rec.x+s.advanceFor(rec, ch, cells)) && findIn(rec.kinsoku2, ch) {
		s.wrapBefore(rec)
	}
	// A character that may not start a line goes back to the previous one.
	if rec.kinsoku == 0 {
		if (rec.x == rec.left || rec.wrapped != 0) && rec.lineStart != 0 {
			following := s.nextCharBytes(rec)
			var back bool
			if !findIn(rec.kinsoku3, ch) {
				back = findIn(rec.kinsoku1, ch)
			} else {
				back = findIn(rec.kinsoku3, following) || !findIn(rec.kinsoku1, following)
			}
			if back {
				rec.x = rec.prevX
				rec.y = rec.prevY
				rec.kinsoku = 1
			}
			rec.wrapped = 0
		}
	} else {
		rec.kinsoku = 0
	}

	if dc {
		s.paintCharacter(rec, ch, cells, surface)
	}

	if rec.afterChar != -1 {
		advance := s.advanceFor(rec, ch, cells)
		s.charBox = [4]int{rec.x, rec.y, rec.x + advance, rec.y + rec.height}
		s.charLength = copy(s.charBytes[:], ch)
		s.runTextCallback(rec, rec.afterChar)
	}

	rec.x += s.advanceFor(rec, ch, cells)
	rec.count += cells
	rec.lineStart = 0
	if s.pastRight(rec.right, rec.x) {
		rec.prevX = rec.x
		rec.x = rec.left
		rec.prevY = rec.y
		rec.y += rec.lineHeight
		rec.x += rec.indent
		rec.lineStart = 1
		rec.wrapped = 1
	}
	return !(dc && rec.waits && (rec.wait != 0 || rec.charDelay != 0))
}

// A translated word is measured before its first letter. Preserve the
// original record margin when the script has no learned line width.
func (s *State) translationRight(rec *record) int {
	if rec.lineCells <= 0 {
		return rec.right
	}
	cell := rec.fixedW
	if cell == 0 {
		cell = rec.widePitch
		if rec.pitch == -1 {
			cell, _ = s.extent(rec, []byte{0x81, 0x40}, 2)
		}
	}
	if cell <= 0 {
		return rec.right
	}
	return min(rec.right, rec.left+rec.lineCells*cell)
}

func translatedLetter(r rune) bool {
	// CJK can break at character boundaries. Latin, Greek and Cyrillic
	// words may contain combining marks or apostrophes.
	return unicode.IsLetter(r) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
		unicode.IsMark(r) || r == '\'' || r == '’'
}

func (s *State) translatedWordWidth(rec *record, first []byte, cells int) int {
		width := s.advanceFor(rec, first, cells)
	if !rec.utf8 {
		for at := 0; ; at += 2 {
			next := []byte{s.peek(rec, at), s.peek(rec, at+1)}
			if _, kind := s.m.Gaiji().Lookup(next); kind != gaiji.Letters {
				return width
			}
			width += s.advanceFor(rec, next, 2)
		}
	}
	for at := 0; at < 1024; {
		var buf [utf8.UTFMax]byte
		buf[0] = s.peek(rec, at)
		if buf[0] == 0 {
			break
		}
		n := 1
		for !utf8.FullRune(buf[:n]) && n < len(buf) {
			buf[n] = s.peek(rec, at+n)
			n++
		}
		r, size := utf8.DecodeRune(buf[:n])
		if !translatedLetter(r) {
			break
		}
		width += s.advanceFor(rec, buf[:size], 1)
		at += size
	}
	return width
}

func (s *State) pastRight(right, x int) bool {
	if s.m.Gaiji().Active() {
		return right <= x
	}
	return uint32(right) <= uint32(x)
}

func (s *State) charKind(rec *record, ch []byte) gaiji.Kind {
	if rec.utf8 {
		r, _ := utf8.DecodeRune(ch)
		if translatedLetter(r) {
			return gaiji.Letters
		}
		return gaiji.None
	}
	_, kind := s.m.Gaiji().Lookup(ch)
	return kind
}

func noteKind(rec *record, kind gaiji.Kind) {
	rec.lastKind = kind
	switch kind {
	case gaiji.Letters, gaiji.Space:
		rec.inTranslation = true
	case gaiji.End:
		rec.inTranslation = false
	}
}


func (s *State) wrapBefore(rec *record) {
	oldX := rec.x
	rec.x = rec.left
	rec.prevY = rec.y
	rec.prevX = oldX
	rec.y += rec.lineHeight
	rec.x += rec.indent
	rec.lineStart = 1
}

// nextCharBytes returns the next drawable character's bytes without consuming
// it, used by the starting-kinsoku rule.
func (s *State) nextCharBytes(rec *record) []byte {
	if rec.utf8 {
		first := s.peek(rec, 0)
		size := 1
		if first >= 0xC2 && first <= 0xDF {
			size = 2
		} else if first >= 0xE0 && first <= 0xEF {
			size = 3
		} else if first >= 0xF0 && first <= 0xF4 {
			size = 4
		}
		return s.peekN(rec, size)
	}
	if isLead(s.peek(rec, 0)) {
		return s.peekN(rec, 2)
	}
	return s.peekN(rec, 1)
}

// advanceFor is the pen advance DrawChar uses for one character.
func (s *State) advanceFor(rec *record, ch []byte, cells int) int {
	if rec.utf8 || rec.pitch == -1 || s.charKind(rec, ch) != gaiji.None {
		width, _ := s.fixedOr(rec, ch, cells)
		return width
	}
	pitch := rec.pitch
	if cells == 2 {
		pitch = rec.widePitch
	}
	return pitch + rec.spacing*cells
}

// fixedOr is ScnVm::FixedOr: the fixed cell when "_p" set one, otherwise the
// host (or the fallback em) extent.
func (s *State) fixedOr(rec *record, ch []byte, cells int) (int, int) {
	if rec.fixedW == 0 {
		return s.extent(rec, ch, cells)
	}
	if !rec.utf8 && s.charKind(rec, ch) == gaiji.None {
		return rec.fixedW, rec.fixedH
	}
	// A translated character takes its own width, in the fixed height.
	width, _ := s.extent(rec, ch, cells)
	return width, rec.fixedH
}

func (s *State) extent(rec *record, ch []byte, cells int) (int, int) {
	if glyph, ok := s.characterGlyph(rec, ch); ok {
		return glyph.advance, glyph.height
	}
	height := rec.height
	if height < 0 {
		height = -height
	}
	if height <= 0 {
		height = 0x10
	}
	if rec.width > 0 {
		if cells >= 2 {
			return rec.width, height
		}
		if rec.width/2 > 0 {
			return rec.width / 2, height
		}
		return 1, height
	}
	if cells >= 2 {
		return height, height
	}
	if height/2 > 0 {
		return height / 2, height
	}
	return 1, height
}

// characterGlyph checks the script bitmap table before the font backend.
func (s *State) characterGlyph(rec *record, ch []byte) (fontGlyph, bool) {
	if !rec.utf8 {
		if text, kind := s.m.Gaiji().Lookup(ch); kind != gaiji.None {
			if kind == gaiji.End {
				return fontGlyph{}, true
			}
			if s.fonts == nil {
				return fontGlyph{}, false
			}
			return s.fonts.glyphText(rec, text)
		}
	}
	if def, ok := s.glyph250For(rec.index, ch); ok {
		return fontGlyph{
			mask: runtime.GlyphMask{Width: def.width, Height: def.height, Coverage: def.coverage},
			advance: def.width, height: def.height,
		}, true
	}
	if s.fonts == nil {
		return fontGlyph{}, false
	}
	r, _ := utf8.DecodeRuneInString(s.decodeText(rec, ch))
	return s.fonts.glyph(rec, r)
}

func (s *State) emitChar(rec *record, text string, surface int, box render.Rect, drawn bool) {
	if text == "" || rec.layer != -1 {
		return
	}
	run := s.runFor(rec, text)
	run.X, run.Y = int32(box.L), int32(box.T)
	if drawn {
		run.Align |= core.TextRunPixelsPresent
	}
	s.m.DrawSurfaceText(surface, run, box)
}

func modAlpha(value int) byte {
	if value <= 0 {
		return 0
	}
	if value >= 255 {
		return 255
	}
	return byte(value)
}

func argb(alpha byte, r, g, b byte) uint32 {
	return uint32(alpha)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// runFor maps the record's style to the shared semantic text unit. Glyph
// pixels blend into SCN memory when the font backend supplies coverage.
func (s *State) runFor(rec *record, text string) core.TextRun {
	size := int32(rec.height)
	if size <= 0 {
		size = 0x10
	}
	color := argb(modAlpha(rec.alpha), rec.textR, rec.textG, rec.textB)
	run := core.TextRun{
		Text:       text,
		Size:       size,
		Color:      color,
		Bold:       rec.weight >= 600,
		FontFamily: rec.face,
		Align:      core.TextRunTopAligned,
	}
	if rec.effects&1 != 0 {
		run.ShadowX = int32(rec.shadowX)
		run.ShadowY = int32(rec.shadowY)
		run.ShadowColor = argb(modAlpha(rec.shadowAlpha), rec.shadowR, rec.shadowG, rec.shadowB)
		run.Shadow = int32(rec.shadowX)
	}
	// Shadow/outline bits: the eight-direction edge set, the all-round edge
	// and the block outline. A TextRun carries one outline; the host draws it.
	if rec.effects&(0x1FE|0x400|0x800) != 0 {
		run.Outline = argb(modAlpha(rec.alpha), rec.edgeR, rec.edgeG, rec.edgeB)
		run.StrokeColor = run.Outline
		run.StrokeWidth = int32(rec.edgeX)
	}
	return run
}

// measureLine is ScnVm::MeasureLine on a scratch copy: advance through the
// line without emitting, to "_r" or the end of the text.
func (s *State) measureLine(rec *record) (int, int) {
	rec.measuring = 1
	for {
		b := s.peek(rec, 0)
		next := s.peek(rec, 1)
		s.advance(rec, 1)
		literal := false
		switch b {
		case 0:
			rec.measuring = 0
			return rec.x, rec.count
		case '$', '}':
			if next != b {
				continue
			}
			literal = true
		case '*':
			if next == '*' {
				literal = true
				break
			}
			s.pushMacro(rec)
			continue
		case '+':
			if next == '+' {
				literal = true
				break
			}
			s.defineMacro(rec)
			continue
		case '@':
			if next == '@' {
				literal = true
				break
			}
			if rec.katakana == 0 {
				rec.katakana = 1
			} else {
				rec.katakana = 0
			}
			continue
		case '_':
			if next == '_' {
				literal = true
				break
			}
			s.controlCode(rec, 0)
			if rec.measuring == 0 {
				return rec.x, rec.count
			}
			continue
		case '{':
			if next == '{' {
				literal = true
				break
			}
			s.skipRuby(rec)
			continue
		case '|':
			if next == '|' {
				literal = true
				break
			}
			if rec.zenkaku == 0 {
				rec.zenkaku = 1
			} else {
				rec.zenkaku = 0
			}
			continue
		case '~':
			if next == '~' {
				literal = true
				break
			}
			s.tilde(rec)
			continue
		}
		_ = literal
		if !literal {
			s.advance(rec, -1)
		}
		if rec.fontDirty != 0 {
			rec.fontDirty = 0
		}
		ch, cells := s.takeChar(rec)
		if len(ch) == 0 {
			rec.measuring = 0
			return rec.x, rec.count
		}
		rec.cellsOnLine++
		noteKind(rec, s.charKind(rec, ch))
		rec.x += s.advanceFor(rec, ch, cells)
		rec.count += cells
	}
}

// skipRuby consumes a "{...}" annotation in a measurement walk.
func (s *State) skipRuby(rec *record) {
	for {
		b := s.peek(rec, 0)
		if b == 0 {
			return
		}
		s.advance(rec, 1)
		if b == '}' {
			return
		}
	}
}

// alignLine is ScnVm::AlignLine: measure the rest of the line in a scratch
// copy, then centre or right-align it against the record's left margin.
func (s *State) alignLine(rec *record, surface int) {
	if surface == -1 || rec.align == 0 || rec.aligned != 0 {
		return
	}
	copyRecord := cloneRecord(rec)
	copyRecord.x = 0
	width, count := s.measureLine(copyRecord)
	rec.count = count
	rec.measured = width
	switch rec.align & 0xF {
	case 1:
		rec.x = rec.left - width/2
	case 2:
		rec.x = rec.left - width
	}
	rec.aligned = 1
}

// findIndent is ScnVm::FindIndent: the first "_i/" string found in the rest of
// the text sets the wrapped-line indent.
func (s *State) findIndent(rec *record, dc bool) {
	if len(rec.indents) == 0 {
		return
	}
	rest := s.remainingBytes(rec)
	for _, needle := range rec.indents {
		length := len(needle)
		if length != 0 && !findIn(rest, needle) {
			continue
		}
		if rec.pitch == -1 {
			width := rec.fixedW
			if width == 0 && dc {
				width, _ = s.extent(rec, needle, 2)
			}
			rec.indent = rec.spacing*length - rec.left + rec.x + width
		} else {
			rec.indent = length/2*rec.widePitch + rec.spacing*length - rec.left + rec.x
		}
		return
	}
}

func (s *State) remainingBytes(rec *record) []byte {
	out := make([]byte, 0, 128)
	for i := 0; i < 0x10000; i++ {
		value := s.peek(rec, i)
		if value == 0 {
			break
		}
		out = append(out, value)
	}
	return out
}

// rubyStart is ScnVm::RubyStart: the base span from "$" is kept, the ruby
// record's font is used, its characters are spread over the base width and
// raised by the ruby height.
func (s *State) rubyStart(rec *record) {
	width := (rec.count - rec.countMark) * rec.pitch
	rec.rubyRetX, rec.rubyRetY = rec.x, rec.y
	rec.rubyRetPitch, rec.rubyRetWide = rec.pitch, rec.widePitch
	s.m.SetEngineGlobal(rubyEndXAddress, int32(rec.x))
	s.m.SetEngineGlobal(rubyEndYAddress, int32(rec.y))

	ruby := cloneRecord(s.record(s.rubyRecord))
	rec.inRuby = true
	rec.ruby = ruby

	bytes := 0
	for {
		b := s.peek(rec, bytes)
		if b == 0 || b == '}' {
			break
		}
		bytes++
	}
	rubyW := ruby.rubyW
	span := 0
	pitch := 0
	if bytes == 2 {
		span = rubyW
	} else {
		span = rubyW * bytes / 2
		if width-span <= 0 || bytes/2 == 0 {
			pitch = rubyW / 2
		} else {
			pitch = width / (bytes / 2) / 2
			span = rubyW + (bytes/2-1)*pitch*2
		}
	}
	rec.pitch = pitch
	rec.x = rec.markX + (width-span)/2
	rec.widePitch = pitch << 1
	rec.y = rec.markY - ruby.rubyH
}

// rubyEnd is the "}" half of RubyStart: the base pen and pitch return, and the
// next base character continues right of the annotated span.
func (s *State) rubyEnd(rec *record) {
	rec.x = rec.rubyRetX
	rec.y = rec.rubyRetY
	rec.pitch = rec.rubyRetPitch
	rec.widePitch = rec.rubyRetWide
	rec.inRuby = false
	rec.ruby = nil
}

// skipPressed mirrors the bits ScnVm::TextStep reads for text skip keys from
// v2.33. The host exposes held keys and buttons; the engine's repeat filter is
// not reproduced here.
func (s *State) skipPressed(keys int) bool {
	host := s.m.Host()
	buttons := int32(0)
	if host.KeyDown(0x5A) || host.KeyDown(0x20) || host.KeyDown(0x0D) {
		buttons |= 0x20
	}
	if host.KeyDown(0x58) {
		buttons |= 0x10
	}
	if host.KeyDown(0x11) {
		buttons |= 0x100
	}
	mouse := host.MouseButtons()
	if mouse&1 != 0 {
		buttons |= 0x20
	}
	if mouse&2 != 0 {
		buttons |= 0x10
	}
	if mouse&4 != 0 {
		buttons |= 0x800
	}
	if keys&1 != 0 && buttons&0x20 != 0 {
		return true
	}
	if keys&2 != 0 && buttons&0x10 != 0 {
		return true
	}
	if keys&4 != 0 && buttons&0x100 != 0 {
		return true
	}
	if keys&8 != 0 && s.m.EngineGlobal(0x13B52B4) != 0 {
		return true
	}
	return false
}
