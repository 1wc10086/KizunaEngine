package text

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
)

// IsKinsoku reports whether c may not start a line.
func IsKinsoku(c rune) bool {
	switch c {
	case '、', '。', '，', '．', '：', '；', '？', '！', '゛', '゜', 'ヽ', 'ヾ', 'ゝ', 'ゞ', '々', 'ー',
		'）', '］', '｝', '」', '』', '〕', '〉', '》', '】', '’', '”',
		'ぁ', 'ぃ', 'ぅ', 'ぇ', 'ぉ', 'っ', 'ゃ', 'ゅ', 'ょ', 'ゎ',
		'ァ', 'ィ', 'ゥ', 'ェ', 'ォ', 'ッ', 'ャ', 'ュ', 'ョ', 'ヮ', 'ヵ', 'ヶ',
		'・', '…', '‥', '～', '─',
		',', '.', '!', '?', ')', ']', '}':
		return true
	}
	return false
}

// IsOpeningQuote reports whether c is an opening quote (it starts the
// indentation of the lines that follow).
func IsOpeningQuote(c rune) bool {
	switch c {
	case '「', '『', '（', '“', '〈', '《', '［', '〔':
		return true
	}
	return false
}

// Geometry is the pixel geometry of a window.
type Geometry struct {
	// Window is the whole window (frame included).
	Window format.Rect
	// Text is the text area (insertion points are relative to its origin).
	Text format.Rect
}

// Size is a width/height pair.
type Size struct {
	W int32
	H int32
}

// GeometryEnv carries the runtime values geometry() reads from the System:
// the screen size, the global waku pattern, the Gameexe and the content the
// window shows.
type GeometryEnv struct {
	ScreenWidth  int32
	ScreenHeight int32
	// WakuAll is the global SetWakuAll value.
	WakuAll int32
	Gameexe *format.Gameexe
	// ContentWidth/ContentHeight is what the window shows (placed text plus
	// selection items), used by frames that fit their content.
	ContentWidth  int32
	ContentHeight int32
	// FrameMain/FrameBack are the sizes of the loaded frame images, nil when
	// absent. Image loading belongs to the host, so geometry takes sizes.
	FrameMain *Size
	FrameBack *Size
}

// ContentSize is the extent of the characters placed in a window. Selection
// items are added by the caller (GeometryEnv.ContentWidth/ContentHeight).
func ContentSize(state *WindowState, config *WindowConfig) Size {
	line := LineHeight(config)
	var size Size
	for _, ch := range state.Chars {
		width := int32(format.CellWidth(ch.C)) * ch.Size / 2
		size.W = max32(size.W, ch.X+width)
		size.H = max32(size.H, ch.Y+line)
	}
	return size
}

// TextAreaSize is the size of the text area of a window.
func TextAreaSize(config *WindowConfig) (width int32, height int32) {
	cols, rows := config.MojiCnt.X, config.MojiCnt.Y
	cell := config.MojiSize + config.MojiRep.X
	line := LineHeight(config)
	// One extra cell for squeezed punctuation.
	return cols*cell + config.MojiSize, rows * line
}

// LineHeight is the distance between lines.
func LineHeight(config *WindowConfig) int32 {
	return config.MojiSize + config.MojiRep.Y + config.LubySize
}

// wakuInfo is the part of a waku pattern that affects layout: its type
// (nine-slice or fitting) and its area.
type wakuInfo struct {
	type4 bool
	fit   bool
	area  [4]int32
}

func loadWakuInfo(exe *format.Gameexe, config *WindowConfig, wakuAll int32) wakuInfo {
	setno := config.WakuSetno
	pattern := config.WakuPattern(wakuAll)
	key := func(part string) string {
		return fmt.Sprintf("WAKU.%03d.%03d.%s", setno, pattern, part)
	}
	var info wakuInfo
	if exe != nil {
		// Older games give the type per set (`#WAKU.002.TYPE`).
		kind, ok := exe.Int(key("TYPE"))
		if !ok {
			kind, ok = exe.Int(fmt.Sprintf("WAKU.%03d.TYPE", setno))
		}
		info.type4 = ok && (kind == 3 || kind == 4)
		info.fit = ok && kind == 3
		for i, value := range exe.Ints(key("AREA")) {
			if i >= len(info.area) {
				break
			}
			info.area[i] = value
		}
	}
	return info
}

// WindowGeometry computes the pixel geometry of a window: the frame rect and
// the text area inside it (Rust's geometry()).
func WindowGeometry(config *WindowConfig, env GeometryEnv) Geometry {
	tw, th := TextAreaSize(config)
	top, bottom, left, right := config.MojiPos[0], config.MojiPos[1], config.MojiPos[2], config.MojiPos[3]
	frame := loadWakuInfo(env.Gameexe, config, env.WakuAll)
	if frame.fit {
		// Between MOJI_MIN and MOJI_CNT characters / lines.
		cell := max32(config.MojiSize+config.MojiRep.X, 1)
		line := max32(LineHeight(config), 1)
		contentW, contentH := env.ContentWidth, env.ContentHeight
		minCols, minRows := config.MojiMin.X, config.MojiMin.Y
		// Choices longer than the window widen it (up to the screen).
		widest := env.ScreenWidth - left - right
		tw = min32(max32(contentW, minCols*cell), max32(widest, cell))
		value := (contentH + line - 1) / line * line
		low := min32(minRows*line, th)
		th = min32(max32(value, low), th)
	}
	// A window sized to its content keeps as much room on the right as on
	// the left, and room for a glyph wider than the character pitch.
	rightPad := right
	if frame.fit {
		rightPad = max32(right, left) + max32(-config.MojiRep.X, 0)
	}
	var sizeW, sizeH int32
	switch {
	case frame.type4:
		sizeW, sizeH = tw+left+rightPad, th+top+bottom
	case env.FrameMain != nil:
		sizeW, sizeH = env.FrameMain.W, env.FrameMain.H
	case env.FrameBack != nil:
		sizeW, sizeH = env.FrameBack.W, env.FrameBack.H
	default:
		sizeW, sizeH = tw+left+rightPad, th+top+bottom
	}
	x := config.Pos.X
	if config.Pos.Origin == 1 || config.Pos.Origin == 3 {
		x = env.ScreenWidth - sizeW - config.Pos.X
	}
	y := config.Pos.Y
	if config.Pos.Origin == 2 || config.Pos.Origin == 3 {
		y = env.ScreenHeight - sizeH - config.Pos.Y
	}
	// Keep the window on screen, as the interpreter does.
	x = max32(min32(x, env.ScreenWidth-sizeW), 0)
	y = max32(min32(y, env.ScreenHeight-sizeH), 0)
	return Geometry{
		Window: format.NewRect(x, y, sizeW, sizeH),
		Text:   format.NewRect(x+left, y+top, tw, th),
	}
}

// ---- layout ----------------------------------------------------------------

// advance is the advance of c at size in a window.
func advance(config *WindowConfig, size int32, c rune) int32 {
	full := size + config.MojiRep.X
	if format.CellWidth(c) == 1 {
		return full / 2
	}
	return full
}

// lineBreak starts a new line at the current indentation.
func lineBreak(sys *TextSystem, index int) {
	height := LineHeight(&sys.Windows[index])
	state := &sys.States[index]
	state.X = state.Indent
	state.Y += height
	state.Line++
	sys.CurrentPage.Lines = append(sys.CurrentPage.Lines, "")
}

// IsFull reports whether the window has no room for another line.
func IsFull(sys *TextSystem, index int) bool {
	config := &sys.Windows[index]
	return sys.States[index].Line >= max32(config.MojiCnt.Y, 1)
}

// ClearWindow clears a window's text (a new page).
func ClearWindow(sys *TextSystem, index int) {
	luby := sys.Windows[index].LubySize
	state := &sys.States[index]
	state.Chars = nil
	state.Rubies = nil
	state.KoeMarkers = nil
	state.X = 0
	state.Y = luby
	state.Indent = 0
	state.Line = 0
	state.RubyStart = nil
	state.ColourOverride = nil
	state.SizeOverride = nil
	state.LastWasName = false
	// A new page starts without a speaker.
	state.Namebox = nil
	state.Name = ""
	if index == sys.Active {
		sys.CommitPage()
	}
}

// shouldBreak reports whether c must move to the next line.
func shouldBreak(sys *TextSystem, index int, c rune, rest []rune) bool {
	config := &sys.Windows[index]
	state := &sys.States[index]
	size := config.MojiSize
	if state.SizeOverride != nil {
		size = *state.SizeOverride
	}
	width := advance(config, size, c)
	normal := config.MojiCnt.X * (config.MojiSize + config.MojiRep.X)
	extended := normal + config.MojiSize
	squeeze := config.KinsokuUse && (IsKinsoku(c) || c == ' ')
	if squeeze && state.X+width <= extended {
		return false
	}
	if state.X+width > normal {
		return true
	}
	// Keep a run of following kinsoku characters with this one.
	if config.KinsokuUse && !squeeze {
		end := state.X + width
		for _, next := range rest {
			if !IsKinsoku(next) {
				break
			}
			end += advance(config, size, next)
			if end > extended {
				return true
			}
		}
	}
	return false
}

// PlaceChar places one character; it returns false when the window is full.
func PlaceChar(sys *TextSystem, index int, c rune, rest []rune) bool {
	if IsFull(sys, index) {
		return false
	}
	config := &sys.Windows[index]
	sys.States[index].Visible = true
	state := &sys.States[index]
	indentAfter := (state.LastWasName && IsOpeningQuote(c)) ||
		(state.X == 0 && state.Line >= 0 && IsOpeningQuote(c) && config.IndentUse)
	if shouldBreak(sys, index, c, rest) {
		lineBreak(sys, index)
		if IsFull(sys, index) {
			return false
		}
	}
	state = &sys.States[index]
	size := config.MojiSize
	if state.SizeOverride != nil {
		size = *state.SizeOverride
	}
	textColour, shadowColour := int32(0), int32(-1)
	switch {
	case state.ColourOverride != nil:
		textColour, shadowColour = state.ColourOverride.Text, state.ColourOverride.Shadow
	case state.Colour != nil:
		textColour, shadowColour = state.Colour.Text, state.Colour.Shadow
	}
	colour := sys.colourIndex(textColour)
	var shadow *[3]uint8
	switch {
	case !config.MojiShadow || sys.FontShadow == 0:
		shadow = nil
	case shadowColour >= 0:
		value := sys.colourIndex(shadowColour)
		shadow = &value
	default:
		shadow = &[3]uint8{0, 0, 0}
	}
	state.Chars = append(state.Chars, PlacedChar{
		C:      c,
		X:      state.X,
		Y:      state.Y + (config.MojiSize - size),
		Size:   size,
		Colour: colour,
		Shadow: shadow,
	})
	state.X += advance(config, size, c)
	state.CharsSincePause++
	if indentAfter && config.IndentUse {
		state.Indent = state.X
	}
	state.LastWasName = false
	if index == sys.Active {
		page := &sys.CurrentPage
		if len(page.Lines) == 0 {
			page.Lines = append(page.Lines, "")
		}
		page.Lines[len(page.Lines)-1] += string(c)
	}
	return true
}

// SetName handles `【name】`: it records the speaker and displays it as the
// window wants. next is the character that follows the name, if any.
func SetName(sys *TextSystem, index int, name string, next *rune) {
	config := &sys.Windows[index]
	sys.States[index].Name = name
	if index == sys.Active {
		sys.CurrentPage.Name = name
	}
	switch config.NameMod {
	case 1:
		box := name
		sys.States[index].Namebox = &box
		sys.States[index].Visible = true
	case 2, 3:
	default:
		chars := []rune(name)
		for i, c := range chars {
			PlaceChar(sys, index, c, chars[i+1:])
		}
	}
	// Indentation starts after the name: an opening quote that follows is
	// printed first; otherwise an implicit full-width space.
	if config.NameMod != 1 && !(next != nil && IsOpeningQuote(*next)) {
		if config.NameMod == 0 || config.NameMod == 2 {
			PlaceChar(sys, index, '\u3000', nil)
		}
		if config.IndentUse {
			state := &sys.States[index]
			state.Indent = state.X
		}
	}
	sys.States[index].LastWasName = true
}

// InterpretNames replaces `＊Ａ`, `％Ａ` (and `＊ＡＢ`, and a trailing
// full-width digit selecting one character) with name variables. name is
// called with whether the variable is local (`％`) and its table index.
func InterpretNames(text string, name func(local bool, index int) string) string {
	chars := []rune(text)
	var out []rune
	out = make([]rune, 0, len(chars))
	letter := func(c rune) bool { return c >= 'Ａ' && c <= 'Ｚ' }
	for i := 0; i < len(chars); {
		c := chars[i]
		if (c == '＊' || c == '％') && i+1 < len(chars) && letter(chars[i+1]) {
			letters := []rune{chars[i+1]}
			j := i + 2
			if j < len(chars) && letter(chars[j]) {
				letters = append(letters, chars[j])
				j++
			}
			value := ""
			if index, ok := nameIndex(letters); ok && name != nil {
				value = name(c == '％', index)
			}
			valueChars := []rune(value)
			if j < len(chars) && chars[j] >= '０' && chars[j] <= '９' {
				nth := int(chars[j] - '０')
				if nth < len(valueChars) {
					out = append(out, valueChars[nth])
				}
				j++
			} else {
				out = append(out, valueChars...)
			}
			i = j
		} else {
			out = append(out, c)
			i++
		}
	}
	return string(out)
}

// nameIndex is the name table slot for `Ａ`..`Ｚ`, `ＡＡ`..`ＺＺ` (0-based).
func nameIndex(letters []rune) (int, bool) {
	digits := make([]int, 0, len(letters))
	for _, c := range letters {
		switch {
		case c >= 'Ａ' && c <= 'Ｚ':
			digits = append(digits, int(c-'Ａ'))
		case c >= 'A' && c <= 'Z':
			digits = append(digits, int(c-'A'))
		default:
			return 0, false
		}
	}
	switch len(digits) {
	case 1:
		return digits[0], true
	case 2:
		return 26 + digits[0]*26 + digits[1], true
	default:
		return 0, false
	}
}

// OpenWindow opens a window if it is closed (with its opening animation).
// now is the clock in milliseconds.
func OpenWindow(sys *TextSystem, index int, now uint64) {
	if sys.States[index].Visible {
		return
	}
	config := &sys.Windows[index]
	animate := config.AnmEnabled && config.OpenAnmMod != 0 && config.OpenAnmTime > 0
	state := &sys.States[index]
	state.Visible = true
	if animate {
		state.Animation = &Animation{Start: now, Opening: true}
	} else {
		state.Animation = nil
	}
}

// CloseWindow closes a window (with its closing animation).
func CloseWindow(sys *TextSystem, index int, now uint64) {
	if !sys.States[index].Visible {
		return
	}
	config := &sys.Windows[index]
	animate := config.AnmEnabled && config.CloseAnmMod != 0 && config.CloseAnmTime > 0
	luby := config.LubySize
	if index == sys.Active {
		sys.CommitPage()
	}
	state := &sys.States[index]
	if animate {
		state.Animation = &Animation{Start: now, Opening: false}
	} else {
		state.Visible = false
		state.Animation = nil
	}
	state.Chars = nil
	state.Rubies = nil
	state.Namebox = nil
	state.X = 0
	state.Y = luby
	state.Indent = 0
	state.Line = 0
}

// CloseAllExcept closes every window but keep.
func CloseAllExcept(sys *TextSystem, keep int, now uint64) {
	for index := range sys.States {
		if index != keep {
			CloseWindow(sys, index, now)
		}
	}
}

// PauseKind is what happens when a pause is dismissed.
type PauseKind int

const (
	// PauseKindPause is `pause()`: page or paragraph depending on
	// R_COMMAND_MOD.
	PauseKindPause PauseKind = iota
	// PauseKindPauseAll is `pause_all()`: as pause, never closing other
	// windows.
	PauseKindPauseAll
	// PauseKindPage is `page()`: clear the window and close the others.
	PauseKindPage
	// PauseKindSpause is `spause()`: continue in place.
	PauseKindSpause
	// PauseKindPageFull is the automatic pause when a window fills up:
	// continue on a new page.
	PauseKindPageFull
)

// FinishPause applies what a dismissed pause does to the text state. now is
// the clock in milliseconds.
func FinishPause(sys *TextSystem, kind PauseKind, now uint64) {
	index := sys.Active
	rCommand := sys.Windows[index].RCommandMod != 0
	{
		state := &sys.States[index]
		state.ColourOverride = nil
		state.SizeOverride = nil
		state.CharsSincePause = 0
	}
	sys.SpeedOverride = nil
	switch {
	case kind == PauseKindSpause:
	case kind == PauseKindPageFull:
		// Continue the same speech on a fresh page, keeping the name.
		name := sys.States[index].Name
		namebox := sys.States[index].Namebox
		indent := sys.States[index].Indent
		ClearWindow(sys, index)
		state := &sys.States[index]
		state.Name = name
		state.Namebox = namebox
		state.Indent = indent
		state.X = indent
	case (kind == PauseKindPause || kind == PauseKindPauseAll) && rCommand:
		// The next paragraph names its own speaker.
		sys.States[index].Namebox = nil
		lineBreak(sys, index)
		sys.States[index].Indent = 0
		sys.States[index].X = 0
	case kind == PauseKindPauseAll:
		ClearWindow(sys, index)
	case kind == PauseKindPause || kind == PauseKindPage:
		ClearWindow(sys, index)
		CloseAllExcept(sys, index, now)
	}
}

func (t *TextSystem) colourIndex(index int32) [3]uint8 {
	if index < 0 {
		index = 0
	}
	if int(index) < len(t.Palette) {
		return t.Palette[index]
	}
	return [3]uint8{255, 255, 255}
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// TODO(render): TextoutOp, PauseOp::step, draw_windows/draw_window,
// draw_glyph, draw_backing, draw_image, draw_type4, animation_state,
// draw_ruby, draw_name_box, draw_faces, draw_key_cursor and
// draw_string_to_dc render into a pixel Surface and drive the Machine's
// long-operation queue. The Flutter host draws text from
// TextSystem/WindowState instead; the VM owns input and timing.
