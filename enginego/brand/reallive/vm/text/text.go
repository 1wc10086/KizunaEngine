// Package text ports RealLive's text windows, pages and backlog
// (crates/reallive/src/text.rs) plus the pure layout half of textout.rs.
//
// It owns WindowConfig/WindowState and the fixed character-placement grid.
// Rendering into pixels, input handling and the long operations that drive
// them belong to the VM and the Flutter host, which draws text from the
// state this package exposes.
package text

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/reallive/format"
)

const (
	// WindowCount is the number of `#WINDOW.nnn.*` blocks RealLive reads.
	WindowCount = 64
	// BacklogPages is how many screens of text the backlog keeps.
	BacklogPages = 256
	// FaceCount is the number of face slots per window.
	FaceCount = 8
)

// WindowPos is `#WINDOW.nnn.POS = origin : x, y`.
type WindowPos struct {
	// Origin is 0 top-left, 1 top-right, 2 bottom-left, 3 bottom-right.
	Origin int32
	X      int32
	Y      int32
}

// WindowAttr is the five components of a window background
// (`#WINDOW_ATTR`).
type WindowAttr struct {
	R     int32
	G     int32
	B     int32
	Alpha int32
	// Filter is 0 subtractive, 1 alpha blend.
	Filter int32
}

// DefaultWindowAttr is the attribute used when none is configured.
func DefaultWindowAttr() WindowAttr {
	return WindowAttr{Alpha: 128, Filter: 1}
}

// WindowAttrFromSlice parses `#WINDOW_ATTR = r, g, b, alpha, filter` (the
// filter is optional, as in the original).
func WindowAttrFromSlice(values []int32) (WindowAttr, bool) {
	switch {
	case len(values) >= 5:
		return WindowAttr{R: values[0], G: values[1], B: values[2], Alpha: values[3], Filter: values[4]}, true
	case len(values) == 4:
		return WindowAttr{R: values[0], G: values[1], B: values[2], Alpha: values[3], Filter: 1}, true
	default:
		return WindowAttr{}, false
	}
}

// Pair is a two-integer tuple from Gameexe, e.g. MOJI_CNT = columns, rows.
type Pair struct {
	X int32
	Y int32
}

// KeyCur is `KEYCUR_MOD = mode : x, y`.
type KeyCur struct {
	Mode int32
	X    int32
	Y    int32
}

// Face is one `FACE.n = x, y, behind` entry of a window.
type Face struct {
	X      int32
	Y      int32
	Behind int32
}

// WindowConfig is a window's static configuration plus the parts scripts
// can change.
type WindowConfig struct {
	Index      int
	Pos        WindowPos
	DefaultPos WindowPos
	AttrMod    int32
	Attr       WindowAttr
	WakuSetno  int32
	WakuMod    int32
	WakuNo     int32
	// Keycur is `KEYCUR_MOD = mode : x, y`.
	Keycur       KeyCur
	OpenAnmMod   int32
	OpenAnmTime  int32
	CloseAnmMod  int32
	CloseAnmTime int32
	AnmEnabled   bool
	// MojiCnt is characters per line and lines.
	MojiCnt Pair
	// MojiPos is padding: top, bottom, left, right.
	MojiPos            [4]int32
	MojiSize           int32
	MojiRep            Pair
	LubySize           int32
	IndentUse          bool
	MojiShadow         bool
	KinsokuUse         bool
	RCommandMod        int32
	SelcomUse          bool
	MojiMin            Pair
	SelcomSetpos       [4]int32
	SelcomMojipos      int32
	SelcomCursorselect int32
	SelcomCursorno     int32
	SelcomMojidark     int32
	SelcomMouseset     bool
	NameMod            int32
	NamePos            Pair
	NameMojiSize       int32
	NameMojiRep        int32
	NameMojiPos        Pair
	NameMojiMin        int32
	NameWakuDir        int32
	NameWakuSetno      int32
	NameCentering      bool
	MsgbkUse           bool
	// Faces is `FACE.n = x, y, behind, ...`.
	Faces []Face
	// Buttons holds button flags keyed by name (CLEAR_USE, EXBTN_000_USE, ...).
	Buttons map[string]bool
}

// WindowConfigFromGameexe builds the configuration of window `index` from
// the `#WINDOW.nnn.*` entries (Rust's WindowConfig::from_gameexe).
func WindowConfigFromGameexe(exe *format.Gameexe, index int) WindowConfig {
	if exe == nil {
		exe = format.ParseGameexe("")
	}
	key := func(name string) string { return fmt.Sprintf("WINDOW.%03d.%s", index, name) }
	ints := func(name string) []int32 { return exe.Ints(key(name)) }
	intOr := func(name string, fallback int32) int32 { return exe.IntOr(key(name), fallback) }
	pair := func(name string, fallback Pair) Pair {
		values := ints(name)
		out := fallback
		if len(values) > 0 {
			out.X = values[0]
		}
		if len(values) > 1 {
			out.Y = values[1]
		}
		return out
	}
	at := func(values []int32, index int) int32 {
		if index >= 0 && index < len(values) {
			return values[index]
		}
		return 0
	}

	posValues := ints("POS")
	pos := WindowPos{Origin: at(posValues, 0), X: at(posValues, 1), Y: at(posValues, 2)}

	var mojiPos [4]int32
	for i, value := range ints("MOJI_POS") {
		if i >= len(mojiPos) {
			break
		}
		mojiPos[i] = value
	}

	keycurValues := ints("KEYCUR_MOD")
	keycur := KeyCur{Mode: at(keycurValues, 0), X: at(keycurValues, 1), Y: at(keycurValues, 2)}

	var selcomSetpos [4]int32
	for i, value := range ints("SELCOM_SETPOS") {
		if i >= len(selcomSetpos) {
			break
		}
		selcomSetpos[i] = value
	}

	var faces []Face
	for face := 0; face < FaceCount; face++ {
		values := exe.Ints(fmt.Sprintf("WINDOW.%03d.FACE.%03d", index, face))
		if len(values) >= 2 {
			faces = append(faces, Face{X: values[0], Y: values[1], Behind: at(values, 2)})
		}
	}

	prefix := fmt.Sprintf("WINDOW.%03d.", index)
	buttons := make(map[string]bool)
	for _, entry := range exe.Filter(prefix) {
		name := strings.TrimPrefix(entry.Key, prefix)
		if strings.HasSuffix(name, "_USE") && name != "INDENT_USE" && name != "KINSOKU_USE" {
			value, _ := entry.Int(0)
			buttons[name] = value != 0
		}
	}

	mojiSize := intOr("MOJI_SIZE", 25)
	attr, ok := WindowAttrFromSlice(ints("ATTR"))
	if !ok {
		attr = DefaultWindowAttr()
	}

	return WindowConfig{
		Index:              index,
		Pos:                pos,
		DefaultPos:         pos,
		AttrMod:            intOr("ATTR_MOD", 0),
		Attr:               attr,
		WakuSetno:          intOr("WAKU_SETNO", 0),
		WakuMod:            intOr("WAKU_MOD", 0),
		WakuNo:             intOr("WAKU_NO", 0),
		Keycur:             keycur,
		OpenAnmMod:         intOr("OPEN_ANM_MOD", 0),
		OpenAnmTime:        intOr("OPEN_ANM_TIME", 0),
		CloseAnmMod:        intOr("CLOSE_ANM_MOD", 0),
		CloseAnmTime:       intOr("CLOSE_ANM_TIME", 0),
		AnmEnabled:         true,
		MojiCnt:            pair("MOJI_CNT", Pair{X: 20, Y: 3}),
		MojiPos:            mojiPos,
		MojiSize:           mojiSize,
		MojiRep:            pair("MOJI_REP", Pair{}),
		LubySize:           intOr("LUBY_SIZE", 0),
		IndentUse:          intOr("INDENT_USE", 1) != 0,
		MojiShadow:         intOr("MOJI_SHADOW", 1) != 0,
		KinsokuUse:         intOr("KINSOKU_USE", 1) != 0,
		RCommandMod:        intOr("R_COMMAND_MOD", 0),
		SelcomUse:          intOr("SELCOM_USE", 1) != 0,
		MojiMin:            pair("MOJI_MIN", Pair{}),
		SelcomSetpos:       selcomSetpos,
		SelcomMojipos:      intOr("SELCOM_MOJIPOS", 0),
		SelcomCursorselect: intOr("SELCOM_CURSORSELECT", 0),
		SelcomCursorno:     intOr("SELCOM_CURSORNO", 0),
		SelcomMojidark:     intOr("SELCOM_MOJIDARK", 64),
		SelcomMouseset:     intOr("SELCOM_MOUSESET", 0) != 0,
		NameMod:            intOr("NAME_MOD", 0),
		NamePos:            pair("NAME_POS", Pair{}),
		NameMojiSize:       intOr("NAME_MOJI_SIZE", mojiSize),
		NameMojiRep:        intOr("NAME_MOJI_REP", 0),
		NameMojiPos:        pair("NAME_MOJI_POS", Pair{}),
		NameMojiMin:        intOr("NAME_MOJI_MIN", 0),
		NameWakuDir:        intOr("NAME_WAKU_DIR", 0),
		NameWakuSetno:      intOr("NAME_WAKU_SETNO", 0),
		NameCentering:      intOr("NAME_CENTERING", 0) != 0,
		MsgbkUse:           intOr("MSGBK_USE", 1) != 0,
		Faces:              faces,
		Buttons:            buttons,
	}
}

// WakuPattern is the effective waku pattern given the global SetWakuAll
// value.
func (c *WindowConfig) WakuPattern(wakuAll int32) int32 {
	if c.WakuMod != 0 {
		return c.WakuNo
	}
	return wakuAll
}

// EffectiveAttr is the window attribute, falling back to the global one.
func (c *WindowConfig) EffectiveAttr(global WindowAttr) WindowAttr {
	if c.AttrMod != 0 {
		return c.Attr
	}
	return global
}

// PlacedChar is a character placed in a window.
type PlacedChar struct {
	C      rune
	X      int32
	Y      int32
	Size   int32
	Colour [3]uint8
	Shadow *[3]uint8
}

// Ruby is a gloss over x1..x2 of the line at y.
type Ruby struct {
	Text string
	X1   int32
	X2   int32
	Y    int32
}

// ColourPair is a (text, shadow) colour index pair.
type ColourPair struct {
	Text   int32
	Shadow int32
}

// Animation is an open/close animation: when it started and whether it is
// opening.
type Animation struct {
	Start   uint64
	Opening bool
}

// KoeMarker is a voice replay marker: position and voice id.
type KoeMarker struct {
	X   int32
	Y   int32
	Koe int32
}

// WindowState is what a window currently shows.
type WindowState struct {
	Visible bool
	Chars   []PlacedChar
	Rubies  []Ruby
	// Name is the speaker set by 【name】.
	Name string
	// Namebox is the text of the separate name box (NAME_MOD 1).
	Namebox *string
	// X/Y is the insertion point in pixels, relative to the text area.
	X      int32
	Y      int32
	Indent int32
	Line   int32
	// SizeOverride is `FontSize()` until the next pause.
	SizeOverride *int32
	// ColourOverride is `FontColour()` until the next pause.
	ColourOverride *ColourPair
	// Colour is `SetFontColour()`.
	Colour      *ColourPair
	RubyStart   *int32
	LastWasName bool
	// CharsSincePause counts characters since the last pause (auto mode timing).
	CharsSincePause int32
	Faces           [FaceCount]*string
	// Animation is the open/close animation in progress.
	Animation  *Animation
	KoeMarkers []KoeMarker
}

// BacklogPage is one screen of text kept for the message backlog.
type BacklogPage struct {
	Name   string
	Lines  []string
	Voices []int32
}

// TextSystem holds every text window, its state and the backlog.
type TextSystem struct {
	Windows []WindowConfig
	States  []WindowState
	Active  int
	// FastText is `FastText()`.
	FastText bool
	// SpeedOverride is `MESSAGE_SPEED(speed)`: ms per character until the
	// next pause.
	SpeedOverride *int32
	kidokuRead    bool
	// Log is every piece of text output, in order (headless tools and tests).
	Log         []string
	Backlog     []BacklogPage
	CurrentPage BacklogPage
	// BacklogView is the index of the backlog page being viewed, if any.
	BacklogView *int
	// WaitingSince is set while waiting for a click: when the key cursor
	// started animating.
	WaitingSince *uint64
	// HiddenTemporarily marks windows hidden by `msgHideAllTemp` /
	// `ShowBackground`.
	HiddenTemporarily bool
	// DisplayOff is `SET_WINDOW_DISP_OFF` / `CCOM_MESSAGEWINDOW_OFF`: windows
	// not drawn.
	DisplayOff []bool
	// BacklogEnabled is `SET_MSGBK_ON` / `SET_MSGBK_OFF`: whether pages enter
	// the backlog.
	BacklogEnabled bool
	// Palette resolves RealLive colour indices for PlacedChar. A nil palette
	// resolves to white, like a missing GFX colour.
	Palette [][3]uint8
	// FontShadow is the global font shadow setting (0 disables shadows).
	FontShadow int32

	// savepointPositions are the window positions at the last savepoint.
	savepointPositions []WindowPos
	savepointActive int
}

// NewTextSystem builds the 64 windows and their states from Gameexe.
func NewTextSystem(exe *format.Gameexe) *TextSystem {
	windows := make([]WindowConfig, WindowCount)
	for index := range windows {
		windows[index] = WindowConfigFromGameexe(exe, index)
	}
	savepoint := make([]WindowPos, WindowCount)
	for i, window := range windows {
		savepoint[i] = window.Pos
	}
	return &TextSystem{
		Windows:            windows,
		States:             make([]WindowState, WindowCount),
		DisplayOff:         make([]bool, WindowCount),
		BacklogEnabled:     true,
		FontShadow:         1,
		savepointPositions: savepoint,
	}
}

// NewDefaultTextSystem is a TextSystem configured from an empty Gameexe
// (Rust's TextSystem::default).
func NewDefaultTextSystem() *TextSystem {
	return NewTextSystem(format.ParseGameexe(""))
}

// Window returns window `index`, or false when it is out of range.
func (t *TextSystem) Window(index int32) (*WindowConfig, bool) {
	if index < 0 || int(index) >= len(t.Windows) {
		return nil, false
	}
	return &t.Windows[index], true
}

// WindowMut is Window for changes.
func (t *TextSystem) WindowMut(index int32) (*WindowConfig, bool) {
	if index < 0 || int(index) >= len(t.Windows) {
		return nil, false
	}
	return &t.Windows[index], true
}

// State returns the state of window `index`, clamped to the window count.
func (t *TextSystem) State(index int) *WindowState {
	return &t.States[clampWindow(index)]
}

// StateMut is State for changes.
func (t *TextSystem) StateMut(index int) *WindowState {
	return &t.States[clampWindow(index)]
}

// ActiveState is the state of the active window.
func (t *TextSystem) ActiveState() *WindowState {
	return t.StateMut(t.Active)
}

// PageIsEmpty reports whether the active window's page has no text yet
// (savepoints happen here).
func (t *TextSystem) PageIsEmpty() bool {
	return len(t.States[clampWindow(t.Active)].Chars) == 0
}

// SetKidokuRead sets whether the current text has been read before (skip
// mode).
func (t *TextSystem) SetKidokuRead(read bool) {
	t.kidokuRead = read
}

// KidokuRead reports whether the current text has been read before.
func (t *TextSystem) KidokuRead() bool {
	return t.kidokuRead
}

// CommitPage moves the current page into the backlog.
func (t *TextSystem) CommitPage() {
	page := t.CurrentPage
	t.CurrentPage = BacklogPage{}
	if !t.BacklogEnabled || allLinesEmpty(page.Lines) {
		return
	}
	t.Backlog = append(t.Backlog, page)
	if len(t.Backlog) > BacklogPages {
		t.Backlog = t.Backlog[1:]
	}
}

// TakeSavepoint records the current window positions.
func (t *TextSystem) TakeSavepoint() {
	t.savepointActive = t.Active
	if len(t.savepointPositions) != len(t.Windows) {
		t.savepointPositions = make([]WindowPos, len(t.Windows))
	}
	for i, window := range t.Windows {
		t.savepointPositions[i] = window.Pos
	}
}

// SavepointWindowLayout is the positions and active window paired with the
// saved stack so replay places dialogue in the same window as before.
func (t *TextSystem) SavepointWindowLayout() ([]WindowPos, int) {
	return t.savepointPositions, t.savepointActive
}

// Reset clears every window state and the current page (the backlog is
// kept).
func (t *TextSystem) Reset() {
	for i := range t.States {
		t.States[i] = WindowState{}
	}
	t.Active = 0
	t.CurrentPage = BacklogPage{}
	t.BacklogView = nil
	t.WaitingSince = nil
	t.HiddenTemporarily = false
}

// TODO(serial): Save/Load of savepoint positions and the active window need
// the VM's serial reader/writer, which lives outside this package.

func clampWindow(index int) int {
	if index < 0 {
		return 0
	}
	if index >= WindowCount {
		return WindowCount - 1
	}
	return index
}

func allLinesEmpty(lines []string) bool {
	for _, line := range lines {
		if line != "" {
			return false
		}
	}
	return true
}
