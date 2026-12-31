package vm

import (
	"encoding/binary"
	"strconv"
	"strings"
	"unicode/utf8"
)

// textExt ports Game.exe category 2, the ADV text/message-window family.
//
// Each arm mirrors the softpal-rs dispatch_text_stub case of the same index:
// the VM pops the script arguments, mutates TextSystem and returns a small
// status value. No glyphs are rasterized here; Lines/NameLine carry the layout
// the host renders, and voice playback is only an AudioCommand.
func (m *Machine) textExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // text_init
		// Source order is (mode, name_y, name_x, height, width, body_y,
		// body_x, font_size); native pops them top-first into ctx+16..+44.
		ordered := argsSourceOrder(m.popArgs(8), 8)
		var init [8]int32
		copy(init[:], ordered)
		m.Text.InitArgs = init
		m.Text.Mode = ordered[0]
		m.Text.Initialized = true
		m.Text.Visible = true
		m.Text.LastEventMS = m.TimeMS
		m.Text.Dirty = true
		// The eighth argument is the ADV font size shared by body and name.
		m.Font.Size = max32(ordered[7], 1)
		return valueOutcome(1), true

	case 1, 14:
		count := 4
		if index == 14 {
			count = 2
		}
		args := argsSourceOrder(m.popArgs(count), count)
		m.Text.Icon = args[count-1]
		return valueOutcome(1), true

	case 2, 15, 16, 17: // text, text_w, text_a, text_wa
		return m.textSubmitLine(index, a), true

	case 3: // text_hide
		// Native clears the visible text sprites; the redraw flag is unused in
		// the portable state because the host redraws from Dirty.
		m.popArgs(1)
		m.Text.Visible = false
		m.Text.RevealMS = 0
		m.Text.ShowWaitMark = false
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 4: // text_show
		// Native ignores the argument value and always shows the window.
		m.popArgs(1)
		m.Text.Visible = true
		m.Text.LastEventMS = m.TimeMS
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 5: // text_set_btn
		args := m.popArgs(1)
		m.Text.ButtonGroup = textArg(args, 0, 0)
		return valueOutcome(1), true

	case 6: // text_uninit
		m.popArgs(0)
		m.textUninit()
		return valueOutcome(1), true

	case 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46:
		return m.tipExt(index), true

	case 8: // text_clear
		m.popArgs(0)
		m.textClear()
		return valueOutcome(1), true

	case 9: // text_set_speed
		// koikake 0x429740 clamps unsigned against 100, so negatives become
		// 100 as well; the SYSTEM slider pushes 100 - percent.
		args := m.popArgs(1)
		speed := textArg(args, 0, 0)
		if speed < 0 || speed > 100 {
			speed = 100
		}
		m.Text.SpeedPercent = speed
		return valueOutcome(1), true

	case 10: // text_get_time
		m.popArgs(0)
		return valueOutcome(m.Text.SpeedPercent), true

	case 11: // text_window_set_alpha
		args := m.popArgs(2)
		if len(args) > 0 {
			m.Text.Alpha = args[0]
		}
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 12: // text_voice_play
		args := m.popArgs(1)
		if !m.Text.Initialized {
			return valueOutcome(0), true
		}
		// The operand is the loop flag for the current ADV voice; it does not
		// address the text or resource table.
		looping := textArg(args, 0, 0) != 0
		m.textPlayVoice(m.Text.Args[3], looping, a)
		return valueOutcome(1), true

	case 13, 26, 27:
		if index != 13 {
			m.Text.RevealMS = 0
		}
		m.Text.Dirty = true
		m.Text.LastEventMS = m.TimeMS
		return valueOutcome(1), true

	case 18, 19, 33: // text_n, text_cat, text_vn_br
		m.popArgs(0)
		m.Text.LastEventMS = m.TimeMS
		return valueOutcome(1), true

	case 20: // set_history
		args := m.popArgs(1)
		m.Text.HistoryEnabled = textArg(args, 0, 1) != 0
		return valueOutcome(1), true

	case 21: // is_text_visible
		m.popArgs(0)
		return valueOutcome(boolToI32(m.Text.Visible)), true

	case 22: // text_set_base
		// (mode, x, y, base_resource): only the File.dat base id is kept; the
		// x/y overrides are 0x0FFFFFFF sentinels in the main route.
		ordered := argsSourceOrder(m.popArgs(4), 4)
		m.Text.Base = ordered[3]
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 23:
		m.Text.VoiceCutEnabled = textArg(m.popArgs(1),0,1)!=0
		return valueOutcome(1),true
	case 24:
		return valueOutcome(boolToI32(m.Text.VoiceCutEnabled)),true
	case 25:
		m.popArgs(5)
		m.Text.Dirty = true
		m.Text.LastEventMS = m.TimeMS
		return valueOutcome(1),true

	case 28: // text_set_color
		// (slot, label, text_color, effect_color): the portable renderer has
		// one active ADV color pair, so the latest table entry wins.
		ordered := argsSourceOrder(m.popArgs(4), 4)
		m.Text.Color = uint32(ordered[2])
		m.Text.EffectColor = uint32(ordered[3])
		m.Text.RevealMS = 0
		m.textLayout()
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 29: // textredraw
		m.popArgs(0)
		m.Text.LastEventMS = m.TimeMS
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 30: // set_text_mode
		args := m.popArgs(1)
		m.Text.Mode = textArg(args, 0, 0)
		return valueOutcome(1), true

	case 31:
		ordered := argsSourceOrder(m.popArgs(4),4)
		copy(m.Text.Rect[:],ordered)
		m.Text.Initialized, m.Text.Visible, m.Text.Dirty = true,true,true
		m.textLayout()
		return valueOutcome(1),true
	case 32:
		m.Text.Icon = textArg(m.popArgs(1),0,0)
		return valueOutcome(1),true

	case 50, 60:
		return m.voiceExt(2, a)
	case 51, 59:
		return m.voiceExt(3, a)
	case 53:
		m.Text.VoiceEnabled = textArg(m.popArgs(1), 0, 1) != 0
		return valueOutcome(1), true
	case 54, 61:
		return valueOutcome(boolToI32(m.Text.VoiceEnabled)), true
	case 62, 63, 64, 65:
		return m.voiceConfigExt(index-48, a), true
	case 56, 57:
		return m.voiceExt(index-48, a)
	case 67, 68, 69, 70:
		return m.voiceExt(index-48, a)

	case 58: // bgv_enable
		m.Text.BGVEnabled = textArg(m.popArgs(1), 0, 1) != 0
		return valueOutcome(1), true

	case 72: // voice_mute
		// softpal-rs dispatch_text_stub writes the BGV mute latch for this
		// coordinate; the per-character voice mute is category 13 (13:24).
		m.Text.BGVMuted = textArg(m.popArgs(1), 0, 1) != 0
		return valueOutcome(1), true
	}
	return Outcome{}, false
}

// textArg reads a popped argument with a native default when the script pushed
// fewer values than the handler expects.
func textArg(args []int32, pos int, fallback int32) int32 {
	if pos < len(args) {
		return args[pos]
	}
	return fallback
}

// textSubmitLine is the shared body of text/text_w/text_a/text_wa. The four
// source-order arguments are (timing_or_mode, text_id, name_id, voice_id).
//
// The VM parks after submitting text so later script lines cannot replace
// it while the player is still reading. The session samples the PAL clock
// and consumes a reveal-completion click before accepting an advance.
func (m *Machine) textSubmitLine(index uint16, a *Assets) Outcome {
	ordered := argsSourceOrder(m.popArgs(4), 4)
	m.Text.Args = [4]int32{ordered[0], ordered[1], ordered[2], ordered[3]}
	m.Text.LastTextValue = ordered[1]
	m.noteReadText(ordered[1], a)
	m.Text.LastEventMS = m.TimeMS
	m.Text.Visible = true
	m.Text.ShowWaitMark = false
	m.Text.Dirty = true
	m.Text.Body = m.textResolveDialog(ordered[1], a)
	m.Text.Name = m.textResolveDialog(ordered[2], a)
	m.Text.Voice = ordered[3]
	raw, _ := m.resolveScriptString(ordered[1], a)
	_, m.Text.BodySize = textStripDirectives(raw)
	nameRaw,_ := m.resolveScriptString(ordered[2],a)
	_,m.Text.NameSize = textStripDirectives(nameRaw)
	m.textLayout()
	m.syncADVVoiceButton()
	m.captureTips(raw)

	if m.ExtcallInstrSize != 0 && m.PC >= m.ExtcallInstrSize {
		m.Text.LastTextPC = m.PC - m.ExtcallInstrSize
	}
	if m.Text.HistoryEnabled && ordered[1] != 0 && ordered[1] != 0x0FFF_FFFF {
		voice, _ := m.resolveResourceString(ordered[3], a)
		checkpoint := int32(0)
		if m.History.icons.SecondaryEnabled {
			checkpoint = m.History.checkpoint
		}
		m.History.Push(HistoryRecord{
			Name: m.Text.Name, Body: m.Text.Body, Voice: ordered[3],
			VoiceAsset: voice, TextArgs: m.Text.Args, PC: m.Text.LastTextPC,
			Checkpoint: checkpoint, FaceIcon: m.History.icons.FaceCapture,
		})
	}
	if !m.HistoryReplaying() {
		m.textPlayVoice(ordered[3], false, a)
	}
	m.Text.RevealStartMS = m.TimeMS
	m.Text.RevealMS = 0
	lineUnits := max(1, utf8.RuneCountInString(m.Text.Body)*24/int(max(1, m.Font.Size)))
	if index != 16 {
		if ordered[0] > 0 {
			m.Text.RevealMS = uint32(ordered[0])
		} else if m.Text.SpeedPercent > 0 {
			m.Text.RevealMS = uint32(min(8000, max(60, int(m.Text.SpeedPercent)*lineUnits)))
		}
	}
	if m.HistoryReplaying() {
		m.Text.RevealMS = 0
		return valueOutcome(1)
	}
	if m.SkipState != 0 && (m.System.SkipGate != 0 || m.CurrentLineRead) {
		m.Text.RevealMS = 0
		return waitOutcome(1, Wait{Kind: WaitTextReveal, N: 1})
	}
	m.Text.ShowWaitMark = true
	if m.AutoMode {
		hold := max(500, int(m.System.AutoSpeedPercent)*lineUnits+500)
		return waitOutcome(1, Wait{Kind: WaitAutoClickOrTime, N: int32(hold)})
	}
	return waitOutcome(1, Wait{Kind: WaitClick})
}

// textResolveDialog ports resolved_dialog_text_arg: 0 and 0x0FFFFFFF mean "no
// text", directives are stripped and surrounding whitespace is dropped.
func (m *Machine) textResolveDialog(value int32, a *Assets) string {
	if value == 0 || value == 0x0FFF_FFFF {
		return ""
	}
	text, ok := m.resolveScriptString(value, a)
	if !ok {
		return ""
	}
	text, _ = textStripDirectives(text)
	return strings.TrimSpace(text)
}

// textPlayVoice resolves the voice asset and queues it on the voice group.
// Audio decoding stays in the host, so the VM only forwards the name.
func (m *Machine) textPlayVoice(value int32, looping bool, a *Assets) {
	if value == 0 || value == 0x0FFF_FFFF || !m.Text.VoiceEnabled {
		return
	}
	name, ok := m.resolveResourceString(value, a)
	if !ok {
		return
	}
	lower := strings.ToLower(name)
	// "#" is the native clear sentinel and URLs are dynamic strings that are
	// not voice resources; native rejects them before loading.
	if name == "" || name == "#" || strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:") {
		return
	}
	m.playVoiceResource(0, name, boolToI32(looping), 0, a)
}

// textUninit ports text_uninit: the whole ADV state returns to its defaults
// while the color pair (owned by the font/UI state) survives. The message
// speed is a settings value, so it survives as well.
func (m *Machine) textUninit() {
	speed := m.Text.SpeedPercent
	color, effect := m.Text.Color, m.Text.EffectColor
	m.Text = newTextSystem()
	m.Text.SpeedPercent = speed
	m.Text.Color = color
	m.Text.EffectColor = effect
	m.Text.Dirty = true
}

// textClear drops the current line; the window visibility is untouched, as in
// native text_clear.
func (m *Machine) textClear() {
	m.Text.LastTextValue = 0
	m.Text.RevealMS = 0
	m.Text.Args = [4]int32{}
	m.Text.Body = ""
	m.Text.Name = ""
	m.Text.Voice = 0
	m.Text.BodySize, m.Text.NameSize = 0, 0
	m.Text.Lines = nil
	m.Text.NameLine = TextLine{}
	m.Text.HasName = false
	m.Text.LastEventMS = m.TimeMS
	m.Text.Dirty = true
}

// textGeometry returns the ADV layout geometry from text_init:
// InitArgs = (mode, name_y, name_x, height, width, body_y, body_x, font_size).
// Without text_init the documented safe defaults apply.
func (m *Machine) textGeometry() (bodyX, bodyY, wrap, size, pitch int32) {
	size = m.Font.Size
	if size <= 0 {
		size = 28
	}
	wrap, bodyX, bodyY = 1280, 0, 0
	if m.Text.Initialized {
		if m.Text.InitArgs[7]>0 {
			size=m.Text.InitArgs[7]
		}
		if m.Text.InitArgs[4]>0 {
			wrap=m.Text.InitArgs[4]
		} else if m.Text.Rect[2]>0 {
			wrap=m.Text.Rect[2]
		}
		bodyX,bodyY=m.Text.InitArgs[6],m.Text.InitArgs[5]
		if bodyX==0 {
			bodyX= m.Text.Rect[0]+24
		}
		if bodyY==0 {
			bodyY=m.Text.Rect[1]+18
		}
	}
	if m.Text.BodySize>0 {
		size=m.Text.BodySize
	}
	pitch = size+2+max(4,size/4)
	if pitch < 1 {
		pitch = 1
	}
	return
}

// textLayout wraps the current body at the init width and fills Lines and
// NameLine. Pitch follows the backlog typesetting rule recovered from
// historybegin: font size + first init argument (or +2 when it is zero).
func (m *Machine) textLayout() {
	bodyX, bodyY, wrap, size, pitch := m.textGeometry()
	font := m.Font
	font.Size = size
	m.Text.Lines = nil
	if m.Text.Body != "" {
		for i, line := range textWrapLines(&font, m.Text.Body, wrap) {
			m.Text.Lines = append(m.Text.Lines, TextLine{
				Text:    line,
				X:       bodyX,
				Y:       bodyY + max(1,size/4) + int32(i)*pitch,
				Size:    size,
				Color:   m.Text.Color,
				Outline: m.Text.EffectColor,
			})
		}
	}
	m.Text.HasName = m.Text.Name != ""
	if !m.Text.HasName {
		m.Text.NameLine = TextLine{}
		return
	}
	nameX := bodyX
	nameY := bodyY
	if m.Text.Initialized {
		if m.Text.InitArgs[2] != 0 {
			nameX = m.Text.InitArgs[2]
		}
		if m.Text.InitArgs[1] != 0 {
			nameY = m.Text.InitArgs[1]
		}
	}
	nameSize:=m.Font.Size
	if m.Text.InitArgs[7]>0 {
		nameSize=m.Text.InitArgs[7]
	}
	if m.Text.NameSize>0 {
		nameSize=m.Text.NameSize
	}
	if m.Text.InitArgs[0]!=1 {
		nameY+=2
	}
	m.Text.NameLine = TextLine{
		Text:    m.Text.Name,
		X:       nameX,
		Y:       nameY,
		Size:    max(1,nameSize),
		Color:   m.Text.Color,
		Outline: m.Text.EffectColor,
	}
}

// textWrapLines breaks each hard newline paragraph at maxWidth using the
// supplied font metrics; it always returns at least one line.
func textWrapLines(font *FontSystem, text string, maxWidth int32) []string {
	if maxWidth < 1 {
		maxWidth = 1
	}
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		// Measure each character once. Re-measuring every growing prefix
		// calls into the bitmap-font index quadratically on long dialogue.
		bitmap := font.Bitmap(paragraph, font.Size)
		start, width := 0, int32(0)
		for at, ch := range paragraph {
			advance := font.GlyphAdvance(bitmap, ch, font.Size)
			if at > start && satAdd32(width, advance) > maxWidth {
				lines = append(lines, paragraph[start:at])
				start, width = at, 0
			}
			width = satAdd32(width, advance)
		}
		lines = append(lines, paragraph[start:])
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

// textStripDirectives removes PAL inline tags from a resolved string and
// reports a temporary font size requested by the leading <sNN>/<size=NN>
// directive. <br> is the renderer's hard line break and becomes '\n'.
func textStripDirectives(text string) (string, int32) {
	runes := []rune(text)
	var size int32
	if len(runes) > 0 && runes[0] == '<' {
		for i := 1; i < len(runes); i++ {
			if runes[i] == '>' {
				if v, ok := textDirectiveSize(string(runes[1:i])); ok {
					size = v
				}
				break
			}
		}
	}
	var out strings.Builder
	for i := 0; i < len(runes); {
		if runes[i] != '<' {
			out.WriteRune(runes[i])
			i++
			continue
		}
		end := -1
		for j := i + 1; j < len(runes); j++ {
			if runes[j] == '>' {
				end = j
				break
			}
		}
		if end < 0 {
			out.WriteRune(runes[i])
			i++
			continue
		}
		tag := string(runes[i+1 : end])
		switch {
		case tag == "br":
			out.WriteRune('\n')
		case textIsTag(tag):
			// Formatting tag: consumed by the native renderer.
		default:
			out.WriteString(string(runes[i : end+1]))
		}
		i = end + 1
	}
	return out.String(), size
}

// textDirectiveSize parses <sNN> and <...;size=NN;...> forms.
func textDirectiveSize(directive string) (int32, bool) {
	if rest, ok := strings.CutPrefix(directive, "s"); ok {
		if v, err := strconv.Atoi(rest); err == nil {
			return max32(int32(v), 1), true
		}
	}
	for _, part := range strings.FieldsFunc(directive, func(r rune) bool {
		return r == ';' || r == ',' || r == ' '
	}) {
		if raw, ok := strings.CutPrefix(part, "size="); ok {
			if v, err := strconv.Atoi(raw); err == nil {
				return max32(int32(v), 1), true
			}
		}
	}
	return 0, false
}

// textIsTag matches the native inline tag vocabulary (is_pal_text_tag).
func textIsTag(tag string) bool {
	normalized := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(tag), "/"))
	if normalized == "" {
		return true
	}
	if rest, ok := strings.CutPrefix(normalized, "d"); ok {
		allDigits := true
		for _, r := range rest {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return true
		}
	}
	for _, prefix := range []string{"s", "size=", "color", "font", "ruby", "r="} {
		if strings.HasPrefix(normalized, prefix) {
			return true
		}
	}
	return false
}

// The Text.dat record header is the native read-bitmap index; dynamic
// strings and inline/sentinel text do not consume a read entry.
func (m *Machine) noteReadText(value int32, a *Assets) {
	m.CurrentLineRead = true
	if _, dynamic := dynamicStringIndex(value); dynamic || value <= 0 || value == 0x0fffffff ||
		int64(value)+4 > int64(len(a.TextDat)) {
		return
	}
	id := binary.LittleEndian.Uint32(a.TextDat[int(value):])
	m.CurrentLineRead = m.ReadTextIDs[id]
	m.ReadTextIDs[id] = true
	if !m.CurrentLineRead && m.System.SkipGate == 0 && m.SkipEnabled && !m.HistoryReplaying() {
		m.Messages[1] = scriptMessage{Active: true}
		m.SkipEnabled = false
		m.RefreshSkipState()
	}
}
