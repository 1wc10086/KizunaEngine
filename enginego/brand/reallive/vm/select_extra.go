package vm

// Selection layouts and button-object selections: the presentation half of
// crates/reallive/src/select.rs, from `pub struct Item` on.
//
// SelSelectOp owns input and layout. Sys.Selection is the protocol mirror
// used by hosts that paint window choices and send a choice index.

import (
	"fmt"
	"sort"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// ---- items and layouts ------------------------------------------------------

// SelItem is one laid-out option: the choice and the rectangle it occupies.
type SelItem struct {
	Choice Choice
	Rect   format.Rect
}

// SelButtonStyle is the `#SELBTN.nnn` presentation.
type SelButtonStyle struct {
	Name *string
	Back *string

	MojiSize      int32
	DefaultColour int32
	SelectColour  int32
	// Frames are (pattern, dx, dy) for normal, highlighted, pushed and
	// disabled, in that order.
	Frames [4][3]int32
}

// SelLayoutKind discriminates SelLayout.
type SelLayoutKind uint8

const (
	// SelLayoutWindow places the options in a text window; item rectangles
	// are relative to its text origin.
	SelLayoutWindow SelLayoutKind = iota
	// SelLayoutButtons places `#SELBTN` buttons in screen coordinates.
	SelLayoutButtons
)

// SelLayout is where a selection is shown: inside a text window or as
// `#SELBTN` buttons. This is the Go form of the Rust enum.
type SelLayout struct {
	Kind   SelLayoutKind
	Window int
	// Buttons is meaningful for SelLayoutButtons.
	Buttons SelButtonStyle
}

// ---- the full selection -----------------------------------------------------

// SelSelection is the full Rust Selection: layout, laid-out items, the
// highlighted item and whether the mouse button is held.
//
// It parallels the host-facing Selection of select.go, which only carries
// Choices, an index and a result. SelMirrorHost converts one into the other.
type SelSelection struct {
	Layout      SelLayout
	Items       []SelItem
	Highlighted *int
	Pressed     bool
}

// SelStepKind is what one input step produced.
type SelStepKind uint8

const (
	SelStepContinue SelStepKind = iota
	SelStepChosen
	SelStepMenu
)

// SelStep is the result of SelSelection.Step: keep going, an item was chosen
// (Index is its position in Items) or the system menu was requested.
type SelStep struct {
	Kind  SelStepKind
	Index int
}

// Hit is the item under (mx, my), if any. Item rectangles are relative to the
// window's text origin for window layouts and absolute for buttons.
func (s *SelSelection) Hit(sys *Sys, mx, my int32) *int {
	var origin [2]int32
	if s.Layout.Kind == SelLayoutWindow {
		geometry := SelWindowGeometry(sys, s.Layout.Window, s)
		origin = [2]int32{geometry.Text.X, geometry.Text.Y}
	}
	for i := range s.Items {
		r := s.Items[i].Rect
		x, y := mx-origin[0], my-origin[1]
		if x >= r.X && y >= r.Y && x < r.Right() && y < r.Bottom() {
			index := i
			return &index
		}
	}
	return nil
}

// selRemEuclid is isize::rem_euclid: the result is never negative.
func selRemEuclid(value, modulus int32) int32 {
	if modulus == 0 {
		return 0
	}
	remainder := value % modulus
	if remainder < 0 {
		remainder += modulus
	}
	return remainder
}

// Step consumes one frame of input: hover highlighting, cursor keys, digits,
// mouse presses and releases, the menu keys and the backlog keys. Events the
// selection does not use are left on the input queue.
func (s *SelSelection) Step(sys *Sys) SelStep {
	if sys == nil || sys.Input == nil {
		return SelStep{Kind: SelStepContinue}
	}
	count := len(s.Items)
	selectable := func(index int) bool { return s.Items[index].Choice.Enabled }
	moveBy := func(from *int, delta int) *int {
		if count == 0 {
			return from
		}
		at := int32(0)
		switch {
		case from != nil:
			at = int32(*from)
		case delta > 0:
			at = -1
		default:
			at = int32(count)
		}
		for i := 0; i < count; i++ {
			at = selRemEuclid(at+int32(delta), int32(count))
			if selectable(int(at)) {
				index := int(at)
				return &index
			}
		}
		return from
	}

	hovered := s.Hit(sys, sys.Input.Mouse[0], sys.Input.Mouse[1])
	if hovered != nil && !selectable(*hovered) {
		hovered = nil
	}
	if hovered != nil && (s.Highlighted == nil || *s.Highlighted != *hovered) {
		sys.PlaySE(0)
		index := *hovered
		s.Highlighted = &index
	}

	events := sys.Input.Events
	sys.Input.Events = nil
	var rest []sysenv.InputEvent
	result := SelStep{Kind: SelStepContinue}
	for _, event := range events {
		switch {
		case event.Kind == sysenv.InputEventKeyDown &&
			(event.Key == sysenv.KeyUp || event.Key == sysenv.KeyLeft):
			s.Highlighted = moveBy(s.Highlighted, -1)
		case event.Kind == sysenv.InputEventKeyDown &&
			(event.Key == sysenv.KeyDown || event.Key == sysenv.KeyRight || event.Key == sysenv.KeyTab):
			s.Highlighted = moveBy(s.Highlighted, 1)
		case event.Kind == sysenv.InputEventKeyDown &&
			(event.Key == sysenv.KeyEnter || event.Key == sysenv.KeySpace):
			if s.Highlighted != nil && selectable(*s.Highlighted) {
				result = SelStep{Kind: SelStepChosen, Index: *s.Highlighted}
			}
		case event.Kind == sysenv.InputEventKeyDown && event.Key.Kind == sysenv.KeyKindChar &&
			event.Key.Value >= '1' && event.Key.Value <= '9':
			// Digit keys pick the nth selectable option.
			n := int(event.Key.Value - '1')
			nth := -1
			seen := 0
			for i := 0; i < count; i++ {
				if !selectable(i) {
					continue
				}
				if seen == n {
					nth = i
					break
				}
				seen++
			}
			if nth >= 0 {
				result = SelStep{Kind: SelStepChosen, Index: nth}
			}
		case event.Kind == sysenv.InputEventPress && event.Button == sysenv.ButtonLeft:
			s.Pressed = true
			if hovered != nil {
				index := *hovered
				s.Highlighted = &index
			}
		case event.Kind == sysenv.InputEventRelease && event.Button == sysenv.ButtonLeft:
			s.Pressed = false
			if hovered != nil {
				result = SelStep{Kind: SelStepChosen, Index: *hovered}
			}
		case event.Kind == sysenv.InputEventPress && event.Button == sysenv.ButtonRight,
			event.Kind == sysenv.InputEventKeyDown && event.Key == sysenv.KeyEscape:
			result = SelStep{Kind: SelStepMenu}
		case event.Kind == sysenv.InputEventPress && event.Button == sysenv.ButtonWheelUp,
			event.Kind == sysenv.InputEventKeyDown && event.Key == sysenv.KeyPageUp:
			BacklogOpen(sys)
		default:
			rest = append(rest, event)
		}
		if result.Kind != SelStepContinue {
			// Like the Rust loop, events after the deciding one are dropped.
			break
		}
	}
	sys.Input.Events = rest
	return result
}

// SelMirrorHost converts the full selection into the host-facing Selection of
// select.go. Result starts at -1 (waiting); the host writes it through
// Machine.Choose and SelSelectOp reads it back.
func SelMirrorHost(selection *SelSelection) *Selection {
	if selection == nil {
		return nil
	}
	choices := make([]Choice, len(selection.Items))
	for i := range selection.Items {
		choices[i] = selection.Items[i].Choice
	}
	window := -1
	if selection.Layout.Kind == SelLayoutWindow {
		window = selection.Layout.Window
	}
	highlighted := -1
	if selection.Highlighted != nil {
		highlighted = *selection.Highlighted
	}
	return &Selection{
		Choices:     choices,
		Highlighted: highlighted,
		Result:      -1,
		Window:      window,
	}
}

// ---- window geometry --------------------------------------------------------

// SelWindowGeometry measures choices using the same window assets as composition.
func SelWindowGeometry(sys *Sys, window int, selection *SelSelection) text.Geometry {
	if sys == nil || sys.Text == nil || sys.Gfx == nil || window < 0 || window >= len(sys.Text.Windows) {
		return text.Geometry{}
	}
	config := &sys.Text.Windows[window]
	frame := loadMessageFrame(sys, config.WakuSetno, config.WakuPattern(sys.Settings.WakuAll))
	return messageGeometry(sys, window, frame, selection)
}

// ---- text-window layout -----------------------------------------------------

// SelLayOutInWindow places the options in a text window, below any text
// already shown. The window is cleared first when they do not fit.
func SelLayOutInWindow(sys *Sys, window int, choices []Choice) []SelItem {
	if sys == nil || sys.Text == nil || window < 0 || window >= len(sys.Text.Windows) {
		return nil
	}
	config := &sys.Text.Windows[window]
	line := text.LineHeight(config)
	cell := config.MojiSize + config.MojiRep.X
	rows := config.MojiCnt.Y

	state := &sys.Text.States[window]
	row := int32(0)
	if len(state.Chars) != 0 {
		row = state.Line
		if state.X > 0 {
			row++
		}
	}
	if row+int32(len(choices)) > max(rows, 1) {
		text.ClearWindow(sys.Text, window)
		row = 0
	}
	indent := int32(0)
	if config.SelcomUse {
		indent = max(config.SelcomMojipos, 0)
	}

	items := make([]SelItem, len(choices))
	for i, choice := range choices {
		var width int32
		for _, c := range choice.Text {
			width += int32(format.CellWidth(c)) * cell / 2
		}
		y := config.LubySize + (row+int32(i))*line
		items[i] = SelItem{
			Choice: choice,
			Rect:   format.NewRect(indent, y-config.MojiRep.Y/2, max(width, cell), line),
		}
	}
	return items
}

// ---- #SELBTN layout ---------------------------------------------------------

// SelReadButtonStyle reads the `#SELBTN.nnn.*` entries of one set. It also
// returns BASEPOS, REPPOS and the CENTERING flags.
func SelReadButtonStyle(sys *Sys, set int32) (SelButtonStyle, [2]int32, [2]int32, [2]bool) {
	var exe *format.Gameexe
	if sys != nil {
		exe = sys.Gameexe
	}
	if exe == nil {
		exe = format.ParseGameexe("")
	}
	key := func(part string) string { return fmt.Sprintf("SELBTN.%03d.%s", set, part) }
	pair := func(part string) [2]int32 {
		values := exe.Ints(key(part))
		var out [2]int32
		if len(values) > 0 {
			out[0] = values[0]
		}
		if len(values) > 1 {
			out[1] = values[1]
		}
		return out
	}
	frame := func(part string) [3]int32 {
		values := exe.Ints(key(part))
		var out [3]int32
		for i := 0; i < len(out) && i < len(values); i++ {
			out[i] = values[i]
		}
		return out
	}
	named := func(part string) *string {
		value, ok := exe.Str(key(part))
		if !ok || value == "" {
			return nil
		}
		return &value
	}

	defaultColour := exe.IntOr(key("MOJIDEFAULTCOL"), 0)
	selectColour := exe.IntOr(key("MOJISELECTCOL"), 1)
	if selectColour == defaultColour {
		// Highlighting in the default colour would be invisible.
		selectColour = 1
	}
	if selectColour < 0 {
		selectColour = defaultColour
	}
	centering := pair("CENTERING")
	style := SelButtonStyle{
		Name:          named("NAME"),
		Back:          named("BACK"),
		MojiSize:      max(exe.IntOr(key("MOJISIZE"), 24), 1),
		DefaultColour: defaultColour,
		SelectColour:  selectColour,
		Frames: [4][3]int32{
			frame("NORMAL"),
			frame("SELECT"),
			frame("PUSH"),
			frame("DONTSEL"),
		},
	}
	return style, pair("BASEPOS"), pair("REPPOS"),
		[2]bool{centering[0] != 0, centering[1] != 0}
}

// SelButtonSize is the size of a button: the BACK image, else the first
// frame of the NAME image, else a size derived from the font.
func SelButtonSize(sys *Sys, style SelButtonStyle) (int32, int32) {
	if sys != nil && sys.Gfx != nil {
		if style.Back != nil {
			if image, ok := sys.LoadImage(*style.Back); ok {
				return int32(image.Width), int32(image.Height)
			}
		}
		if style.Name != nil {
			if image, ok := sys.LoadImage(*style.Name); ok {
				region := gfx.RegionOf(image, style.Frames[0][0])
				return region.Rect.W, region.Rect.H
			}
		}
	}
	return style.MojiSize * 12, style.MojiSize * 3 / 2
}

// SelLayOutButtons places the options as `#SELBTN` buttons, honouring
// BASEPOS/REPPOS and the CENTERING flags.
func SelLayOutButtons(sys *Sys, set int32, choices []Choice) (SelButtonStyle, []SelItem) {
	style, base, rep, centre := SelReadButtonStyle(sys, set)
	sizeW, sizeH := SelButtonSize(sys, style)
	var screenW, screenH int32
	if sys != nil && sys.Gfx != nil {
		screenW, screenH = sys.Gfx.Width, sys.Gfx.Height
	}
	count := int32(len(choices))
	x, y := base[0], base[1]
	if centre[0] {
		x = (screenW - ((count-1)*rep[0] + sizeW)) / 2
	}
	if centre[1] {
		y = (screenH - ((count-1)*rep[1] + sizeH)) / 2
	}
	items := make([]SelItem, len(choices))
	for i, choice := range choices {
		items[i] = SelItem{
			Choice: choice,
			Rect:   format.NewRect(x+rep[0]*int32(i), y+rep[1]*int32(i), sizeW, sizeH),
		}
	}
	return style, items
}

// ---- the running select operation ------------------------------------------

// SelSelectOp is the Rust SelectOp: a running selection plus, for `select_w`,
// the window to restore afterwards.
type SelSelectOp struct {
	Selection     *SelSelection
	RestoreWindow *int
	// Host is the mirrored Selection in Sys.Selection (the view the Flutter
	// host paints and Choose writes to).
	Host *Selection
}

// SelNewSelectOp starts a selection: skip mode stops at choices and the
// initial highlight is the cursor option, else the first selectable one, and
// only shown when the mouse or cursor keys are enabled.
func SelNewSelectOp(m *Machine, layout SelLayout, items []SelItem, cursor *int, restore *int) *SelSelectOp {
	m.Sys.Syscom.SkipMode = false
	highlighted := cursor
	if highlighted == nil {
		for i := range items {
			if items[i].Choice.Enabled {
				index := i
				highlighted = &index
				break
			}
		}
	}
	keyMouse := m.Sys.Input != nil && m.Sys.Input.KeyMouse
	if !(keyMouse || cursor != nil) {
		highlighted = nil
	}
	selection := &SelSelection{
		Layout:      layout,
		Items:       items,
		Highlighted: highlighted,
	}
	host := SelMirrorHost(selection)
	m.Sys.Selection = host
	return &SelSelectOp{Selection: selection, RestoreWindow: restore, Host: host}
}

// SyncHost copies the changed presentation fields back into the mirror.
func (o *SelSelectOp) SyncHost() {
	if o.Host == nil {
		return
	}
	highlighted := -1
	if o.Selection.Highlighted != nil {
		highlighted = *o.Selection.Highlighted
	}
	o.Host.Highlighted = highlighted
	o.Host.Pressed = o.Selection.Pressed
}

// Name identifies the operation in diagnostics.
func (o *SelSelectOp) Name() string { return "select" }

// Step advances the selection. It returns true once a choice was made.
func (o *SelSelectOp) Step(m *Machine) (bool, error) {
	if o.Host != nil && m.Sys.Selection != o.Host {
		// A menu or a load replaced the selection.
		return true, nil
	}
	if m.Sys.Text.BacklogView != nil {
		BacklogHandleInput(m.Sys)
		return false, nil
	}
	if o.Host != nil && o.Host.Result >= 0 {
		// The host decided through Machine.Choose.
		for i := range o.Selection.Items {
			if o.Selection.Items[i].Choice.Index == o.Host.Result {
				return o.choose(m, i), nil
			}
		}
		m.Store = int32(o.Host.Result)
		m.Sys.Selection = nil
		return true, nil
	}
	step := o.Selection.Step(m.Sys)
	o.SyncHost()
	switch step.Kind {
	case SelStepContinue:
		return false, nil
	case SelStepMenu:
		invoked, err := invokeCancelCall(m)
		if err != nil {
			return false, err
		}
		if !invoked {
			openContextMenu(m)
		}
		return false, nil
	default:
		return o.choose(m, step.Index), nil
	}
}

// choose finishes the selection with item index: the store register receives
// the option's source position, the choice is logged and the window is
// cleared (or restored for `select_w`).
func (o *SelSelectOp) choose(m *Machine, index int) bool {
	choice := o.Selection.Items[index].Choice
	m.Sys.PlaySE(1)
	m.Sys.Selection = nil
	if m.SelpointAuto {
		sysExtraRememberSelection(m)
	}
	if m.Sys.ReadJumpCancel {
		m.Sys.Syscom.SkipMode = false
	}
	m.Store = int32(choice.Index)
	line := fmt.Sprintf("→ %s", choice.Text)
	m.Sys.Text.Log = append(m.Sys.Text.Log, line)
	m.Sys.Text.CurrentPage.Lines = append(m.Sys.Text.CurrentPage.Lines, line)
	m.Sys.Text.CommitPage()
	if o.Selection.Layout.Kind == SelLayoutWindow {
		window := o.Selection.Layout.Window
		if o.RestoreWindow != nil {
			text.CloseWindow(m.Sys.Text, window, m.Sys.Now())
			m.Sys.Text.Active = *o.RestoreWindow
		} else {
			text.ClearWindow(m.Sys.Text, window)
		}
	}
	return true
}

// SelWindowSelect is `select` / `select_w`: options in a text window.
// separateWindow is select_w: it may move the selection to its own window
// (the select expression's window, else DEFAULT_SEL_WINDOW) and restores the
// previous one afterwards.
func SelWindowSelect(m *Machine, sel *format.Select, separateWindow bool) error {
	choices, cursor, err := evaluateSelect(m, sel)
	if err != nil {
		return err
	}
	active := m.Sys.Text.Active
	var restore *int
	window := active
	if separateWindow {
		computed := int32(-1)
		if sel.Window != nil {
			computed, err = m.EvalInt(sel.Window)
			if err != nil {
				return err
			}
		}
		chosen := computed
		if chosen < 0 && m.Sys.Gameexe != nil {
			chosen = m.Sys.Gameexe.IntOr("DEFAULT_SEL_WINDOW", -1)
		}
		if chosen >= 0 && int(chosen) < len(m.Sys.Text.States) {
			window = int(chosen)
			restoreValue := active
			restore = &restoreValue
			now := m.Sys.Now()
			for index := range m.Sys.Text.States {
				if index != window {
					text.CloseWindow(m.Sys.Text, index, now)
				}
			}
			text.ClearWindow(m.Sys.Text, window)
			m.Sys.Text.Active = window
		}
	}
	text.OpenWindow(m.Sys.Text, window, m.Sys.Now())
	items := SelLayOutInWindow(m.Sys, window, choices)
	m.PushLongOp(SelNewSelectOp(m, SelLayout{Kind: SelLayoutWindow, Window: window}, items, cursor, restore))
	return nil
}

// SelButtonSelect is `select_s`: `#SELBTN` buttons. The requested set is used
// when `#SELBTN.nnn` exists, else set 0.
func SelButtonSelect(m *Machine, sel *format.Select) error {
	choices, cursor, err := evaluateSelect(m, sel)
	if err != nil {
		return err
	}
	requested := int32(0)
	if sel.Window != nil {
		requested, err = m.EvalInt(sel.Window)
		if err != nil {
			return err
		}
	}
	set := int32(0)
	if m.Sys.Gameexe != nil &&
		len(m.Sys.Gameexe.Filter(fmt.Sprintf("SELBTN.%03d", requested))) > 0 {
		set = requested
	}
	style, items := SelLayOutButtons(m.Sys, set, choices)
	m.PushLongOp(SelNewSelectOp(m, SelLayout{Kind: SelLayoutButtons, Buttons: style}, items, cursor, nil))
	return nil
}

// ---- drawing descriptions ---------------------------------------------------

// SelPaintKind selects what a SelPaintOp describes.
type SelPaintKind uint8

const (
	// SelPaintRect fills Rect with Colour (RGBA) blended by Alpha, using
	// Filter (0 subtractive, 1 alpha blend).
	SelPaintRect SelPaintKind = iota
	// SelPaintGlyph draws one character at X, Y with Size and Colour (RGB);
	// Shadow is the optional shadow colour.
	SelPaintGlyph
	// SelPaintImage draws an image from Graphics.Images. Pattern >= 0 draws
	// that region at X, Y; Pattern < 0 fits the whole image into Rect.
	SelPaintImage
)

// SelPaintOp is one drawing instruction of a selection, the host-painted
// replacement for writing into a Surface.
type SelPaintOp struct {
	Kind SelPaintKind

	// Rect is the area for SelPaintRect and the destination of a whole-image
	// SelPaintImage.
	Rect format.Rect
	// X, Y is the position of a glyph or of an image pattern.
	X, Y int32

	// Colour is RGBA for rectangles and RGB (alpha ignored) for glyphs.
	Colour [4]uint8
	// Shadow is the glyph shadow colour, nil for none.
	Shadow *[3]uint8
	// Alpha scales the whole op (0-255).
	Alpha uint8
	// Filter is the window attribute filter of a backing rectangle.
	Filter int32

	// Char and Size describe a glyph.
	Char rune
	Size int32

	// Image and Pattern name the image to draw for SelPaintImage.
	Image   string
	Pattern int32
}

// SelColourIndex resolves a RealLive colour index; a missing colour is white,
// like the Rust textout.
func SelColourIndex(sys *Sys, index int32) [3]uint8 {
	if index < 0 {
		index = 0
	}
	if sys != nil && sys.Gfx != nil && int(index) < len(sys.Gfx.Colours) {
		return sys.Gfx.Colours[index]
	}
	return [3]uint8{255, 255, 255}
}

// SelClamp8 clamps a colour component to a byte.
func SelClamp8(value int32) uint8 {
	switch {
	case value < 0:
		return 0
	case value > 255:
		return 255
	default:
		return uint8(value)
	}
}

// SelDrawWindowItems describes the options of a window selection. The Rust
// function read Sys.Selection; the full selection is passed here because
// Sys.Selection only holds the host-facing subset. Origin is the window's text
// origin.
func SelDrawWindowItems(sys *Sys, selection *SelSelection, window int, origin [2]int32, alpha uint8) []SelPaintOp {
	if sys == nil || sys.Text == nil || selection == nil {
		return nil
	}
	if selection.Layout.Kind != SelLayoutWindow || selection.Layout.Window != window {
		return nil
	}
	if window < 0 || window >= len(sys.Text.Windows) {
		return nil
	}
	config := &sys.Text.Windows[window]
	size := config.MojiSize
	cell := size + config.MojiRep.X
	var out []SelPaintOp
	for i, item := range selection.Items {
		if item.Choice.Blank {
			continue
		}
		highlighted := selection.Highlighted != nil && *selection.Highlighted == i
		r := item.Rect
		if highlighted {
			bar := format.NewRect(origin[0]+r.X-2, origin[1]+r.Y, r.W+4, r.H)
			out = append(out, SelPaintOp{
				Kind: SelPaintRect, Rect: bar,
				Colour: [4]uint8{255, 255, 255, 64},
				Alpha:  alpha, Filter: 1,
			})
		}
		colourIndex := int32(0)
		if item.Choice.Colour != nil {
			colourIndex = *item.Choice.Colour
		}
		colour := SelColourIndex(sys, colourIndex)
		if !item.Choice.Enabled ||
			(config.SelcomMojidark != 0 && !highlighted && selection.Highlighted != nil) {
			colour = [3]uint8{colour[0] / 2, colour[1] / 2, colour[2] / 2}
		}
		x := origin[0] + r.X
		y := origin[1] + r.Y + config.MojiRep.Y/2
		var shadow *[3]uint8
		if config.MojiShadow {
			shadow = &[3]uint8{0, 0, 0}
		}
		for _, c := range item.Choice.Text {
			out = append(out, SelPaintOp{
				Kind: SelPaintGlyph, X: x, Y: y, Char: c, Size: size,
				Colour: [4]uint8{colour[0], colour[1], colour[2], 255},
				Shadow: shadow, Alpha: alpha,
			})
			x += int32(format.CellWidth(c)) * cell / 2
		}
	}
	return out
}

// SelDrawButtons describes `#SELBTN` buttons. The Rust function read
// Sys.Selection; the full selection is passed for its style and items.
func SelDrawButtons(sys *Sys, selection *SelSelection) []SelPaintOp {
	if sys == nil || sys.Gfx == nil {
		return nil
	}
	if sys.Gfx.CcomHideButtons {
		return nil
	}
	if selection == nil || selection.Layout.Kind != SelLayoutButtons {
		return nil
	}
	style := selection.Layout.Buttons
	attr := sys.Settings.WindowAttr
	attrColour := [4]uint8{
		SelClamp8(attr.R), SelClamp8(attr.G), SelClamp8(attr.B), SelClamp8(attr.Alpha),
	}
	var name, back *string
	if style.Name != nil {
		if _, ok := sys.LoadImage(*style.Name); ok {
			name = style.Name
		}
	}
	if style.Back != nil {
		if _, ok := sys.LoadImage(*style.Back); ok {
			back = style.Back
		}
	}
	var out []SelPaintOp
	for i, item := range selection.Items {
		if item.Choice.Blank {
			continue
		}
		r := item.Rect
		highlighted := selection.Highlighted != nil && *selection.Highlighted == i
		state := 0
		switch {
		case !item.Choice.Enabled:
			state = 3
		case highlighted && selection.Pressed:
			state = 2
		case highlighted:
			state = 1
		}
		if back != nil {
			out = append(out, SelPaintOp{
				Kind: SelPaintRect, Rect: r, Colour: attrColour,
				Alpha: 255, Filter: attr.Filter, Image: *back,
			})
		}
		if name != nil {
			frame := style.Frames[state]
			out = append(out, SelPaintOp{
				Kind: SelPaintImage, Image: *name, Pattern: frame[0],
				X: r.X + frame[1], Y: r.Y + frame[2], Alpha: 255,
			})
		} else if back == nil {
			out = append(out, SelPaintOp{
				Kind: SelPaintRect, Rect: r, Colour: attrColour,
				Alpha: 255, Filter: attr.Filter,
			})
		}

		colourIndex := style.DefaultColour
		switch {
		case item.Choice.Colour != nil && (!highlighted || !item.Choice.Enabled):
			colourIndex = *item.Choice.Colour
		case highlighted:
			colourIndex = style.SelectColour
		}
		colour := SelColourIndex(sys, colourIndex)
		shadow := SelColourIndex(sys, 255)
		size := style.MojiSize
		var width int32
		for _, c := range item.Choice.Text {
			width += int32(format.CellWidth(c)) * size / 2
		}
		x := r.X + (r.W-width)/2
		y := r.Y + (r.H-size)/2
		for _, c := range item.Choice.Text {
			shadowValue := shadow
			out = append(out, SelPaintOp{
				Kind: SelPaintGlyph, X: x, Y: y, Char: c, Size: size,
				Colour: [4]uint8{colour[0], colour[1], colour[2], 255},
				Shadow: &shadowValue, Alpha: 255,
			})
			x += int32(format.CellWidth(c)) * size / 2
		}
	}
	return out
}

// ButtonSelection exposes the active authored button layout. Window choices
// still use the existing host choice protocol.
func (m *Machine) ButtonSelection() *SelSelection {
	if op, ok := m.CurrentLongOp().(*SelSelectOp); ok && op.Selection.Layout.Kind == SelLayoutButtons {
		return op.Selection
	}
	return nil
}

// SelPaint describes the whole selection: window items at the window's text
// origin, or `#SELBTN` buttons.
func SelPaint(sys *Sys, selection *SelSelection) []SelPaintOp {
	if selection == nil {
		return nil
	}
	if selection.Layout.Kind == SelLayoutWindow {
		geometry := SelWindowGeometry(sys, selection.Layout.Window, selection)
		return SelDrawWindowItems(sys, selection, selection.Layout.Window,
			[2]int32{geometry.Text.X, geometry.Text.Y}, 255)
	}
	return SelDrawButtons(sys, selection)
}

// ---- button objects ---------------------------------------------------------

// SelButtonHit is a button object under the mouse: the object reference and
// the script-visible button number.
type SelButtonHit struct {
	Object gfx.ObjectRef
	Number int32
}

// SelButtonCandidate is a hit-testable button object with its screen bounds.
type SelButtonCandidate struct {
	SelButtonHit
	Bounds format.Rect
}

// SelSameObject compares object references by value; ObjectRef.Child is a
// pointer, so comparing structs directly would compare addresses.
func SelSameObject(a, b gfx.ObjectRef) bool {
	if a.Bg != b.Bg || a.Buf != b.Buf {
		return false
	}
	if a.Child == nil || b.Child == nil {
		return a.Child == nil && b.Child == nil
	}
	return *a.Child == *b.Child
}

// SelSameHit compares optional button hits.
func SelSameHit(a, b *SelButtonHit) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return SelSameObject(a.Object, b.Object) && a.Number == b.Number
}

// SelSortKey is the draw-order key of a button object: its parent slot's
// z-order, z-layer and z-depth, then the buffer and child index. The renderer
// sorts parent slots and draws each parent's children in slot order, so
// hit-testing must use the same key.
func SelSortKey(parent *gfx.Object, reference gfx.ObjectRef) [5]int32 {
	child := int32(-1)
	if reference.Child != nil {
		child = *reference.Child
	}
	p := &parent.Params
	return [5]int32{p.ZOrder, p.ZLayer, p.ZDepth, reference.Buf, child}
}

// SelGroupButtons lists the visible button objects of a group, topmost first:
// object reference, button number and bounds.
func SelGroupButtons(sys *Sys, group int32) []SelButtonCandidate {
	if sys == nil || sys.Gfx == nil {
		return nil
	}
	now := sys.Now()
	type entry struct {
		button SelButtonCandidate
		key    [5]int32
	}
	var entries []entry
	for slot, object := range sys.Gfx.FG {
		if object == nil || !object.Params.Visible {
			continue
		}
		reference := gfx.FgObjectRef(int32(slot))
		button := &object.Params.Button
		if button.IsButton != 0 && button.Group == group {
			bounds := object.Bounds(now, sys.Gfx.Colours, [2]int32{})
			entries = append(entries, entry{
				button: SelButtonCandidate{
					SelButtonHit: SelButtonHit{Object: reference, Number: button.Number},
					Bounds:       bounds,
				},
				key: SelSortKey(object, reference),
			})
		}
		if object.Data == nil || object.Data.Kind != gfx.ObjectDataParent {
			continue
		}
		for index, child := range object.Data.Children {
			if child == nil || !child.Params.Visible {
				continue
			}
			childButton := &child.Params.Button
			if childButton.IsButton == 0 || childButton.Group != group {
				continue
			}
			childRef := gfx.ChildObjectRef(int32(slot), int32(index))
			bounds := child.ChildButtonBounds(now, sys.Gfx.Colours, sys.Gfx.ScreenRect(), &object.Params)
			entries = append(entries, entry{
				button: SelButtonCandidate{
					SelButtonHit: SelButtonHit{Object: childRef, Number: childButton.Number},
					Bounds:       bounds,
				},
				key: SelSortKey(object, childRef),
			})
		}
	}
	// Descending key order: the topmost object is hit first.
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i].key, entries[j].key
		for k := range a {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		return false
	})
	out := make([]SelButtonCandidate, len(entries))
	for i := range entries {
		out[i] = entries[i].button
	}
	return out
}

// SelHitButton is the topmost button object of a group under the mouse.
func SelHitButton(sys *Sys, group int32) *SelButtonHit {
	if sys == nil || sys.Input == nil {
		return nil
	}
	x, y := sys.Input.Mouse[0], sys.Input.Mouse[1]
	for _, candidate := range SelGroupButtons(sys, group) {
		if candidate.Bounds.Contains(x, y) {
			hit := candidate.SelButtonHit
			return &hit
		}
	}
	return nil
}

// SelSetButtonState sets a button object's hover/pressed state. A script may
// remove a hovered object between polls, so a missing object is ignored.
func SelSetButtonState(sys *Sys, reference gfx.ObjectRef, state int32) {
	if sys == nil || sys.Gfx == nil {
		return
	}
	if object := sys.Gfx.Object(reference); object != nil {
		object.Params.Button.State = state
	}
}

// ---- blocking object-button selection --------------------------------------

// SelObjectButtonSelect is `select_objbtn(group)`: it waits for a click on a
// button object. It is the Go form of the Rust ObjectButtonSelect and a
// LongOp, so it can be pushed where the Rust one was.
type SelObjectButtonSelect struct {
	Group      int32
	Cancelable bool
	Hovered    *SelButtonHit
	Pressed    bool
}

// SelNewObjectButtonSelect builds a blocking button-object selection.
func SelNewObjectButtonSelect(group int32, cancelable bool) *SelObjectButtonSelect {
	return &SelObjectButtonSelect{Group: group, Cancelable: cancelable}
}

// Update consumes one frame: hover highlighting, press and release. It
// returns the chosen button number, -1 for a cancelled selection, or nil
// while waiting.
func (s *SelObjectButtonSelect) Update(sys *Sys) *int32 {
	if sys == nil || sys.Input == nil {
		return nil
	}
	hit := SelHitButton(sys, s.Group)
	if !SelSameHit(hit, s.Hovered) {
		if s.Hovered != nil {
			SelSetButtonState(sys, s.Hovered.Object, 0)
		}
		if hit != nil {
			sys.PlaySE(0)
			SelSetButtonState(sys, hit.Object, 1)
		}
		s.Hovered = hit
	}
	events := sys.Input.Events
	sys.Input.Events = nil
	var rest []sysenv.InputEvent
	var result *int32
	for _, event := range events {
		switch {
		case event.Kind == sysenv.InputEventPress && event.Button == sysenv.ButtonLeft:
			s.Pressed = true
			if hit != nil {
				SelSetButtonState(sys, hit.Object, 2)
			}
		case event.Kind == sysenv.InputEventRelease && event.Button == sysenv.ButtonLeft:
			s.Pressed = false
			if hit != nil {
				SelSetButtonState(sys, hit.Object, 0)
				number := hit.Number
				result = &number
			}
		case (event.Kind == sysenv.InputEventPress && event.Button == sysenv.ButtonRight ||
			event.Kind == sysenv.InputEventKeyDown && event.Key == sysenv.KeyEscape) && s.Cancelable:
			number := int32(-1)
			result = &number
		default:
			rest = append(rest, event)
		}
		if result != nil {
			break
		}
	}
	sys.Input.Events = rest
	if result != nil {
		if *result >= 0 {
			sys.PlaySE(1)
		}
		if s.Hovered != nil {
			SelSetButtonState(sys, s.Hovered.Object, 0)
			s.Hovered = nil
		}
	}
	return result
}

// Name identifies the operation in diagnostics.
func (s *SelObjectButtonSelect) Name() string { return "select_objbtn" }

// Step advances the operation and stores the chosen button number.
func (s *SelObjectButtonSelect) Step(m *Machine) (bool, error) {
	number := s.Update(m.Sys)
	if number == nil {
		return false, nil
	}
	m.Store = *number
	return true, nil
}

// ---- polled object-button selection ----------------------------------------

// SelPushedButton is the button held down and whether with the right button.
type SelPushedButton struct {
	Object gfx.ObjectRef
	Number int32
	Right  bool
}

// SelDecidedButton is a click not yet collected by TakeDecided.
type SelDecidedButton struct {
	Number int32
	Right  bool
}

// SelPolledButtons is `select_btnobjstart`..`select_btnobjend`: a
// button-object selection the script polls (select_btnobjnow_hit,
// select_btnobjnow_decide) instead of waiting for it.
type SelPolledButtons struct {
	Group         int32
	HoveredButton *SelButtonHit
	PushedButton  *SelPushedButton
	DecidedButton *SelDecidedButton
	// RightClick is `select_btnobjstart_with_right_click`: right clicks work
	// buttons too.
	RightClick bool
}

// SelNewPolledButtons starts a polled selection of a button group.
func SelNewPolledButtons(group int32) *SelPolledButtons {
	return &SelPolledButtons{Group: group}
}

// Update consumes one frame: hover highlighting and clicks.
func (p *SelPolledButtons) Update(sys *Sys) {
	if sys == nil || sys.Input == nil {
		return
	}
	hit := SelHitButton(sys, p.Group)
	if !SelSameHit(hit, p.HoveredButton) {
		if p.HoveredButton != nil {
			SelSetButtonState(sys, p.HoveredButton.Object, 0)
		}
		if hit != nil {
			sys.PlaySE(0)
			SelSetButtonState(sys, hit.Object, 1)
		}
		p.HoveredButton = hit
	}
	if hit == nil {
		p.PushedButton = nil
		return
	}
	if p.PushedButton != nil &&
		(!SelSameObject(p.PushedButton.Object, hit.Object) || p.PushedButton.Number != hit.Number) {
		p.PushedButton = nil
	}
	events := sys.Input.Events
	sys.Input.Events = nil
	var rest []sysenv.InputEvent
	for _, event := range events {
		right := false
		switch {
		case event.Kind == sysenv.InputEventPress || event.Kind == sysenv.InputEventRelease:
			switch event.Button {
			case sysenv.ButtonLeft:
				right = false
			case sysenv.ButtonRight:
				if !p.RightClick {
					rest = append(rest, event)
					continue
				}
				right = true
			default:
				rest = append(rest, event)
				continue
			}
		default:
			rest = append(rest, event)
			continue
		}
		if event.Kind == sysenv.InputEventPress {
			SelSetButtonState(sys, hit.Object, 2)
			p.PushedButton = &SelPushedButton{Object: hit.Object, Number: hit.Number, Right: right}
		} else if p.DecidedButton == nil {
			SelSetButtonState(sys, hit.Object, 1)
			sys.PlaySE(1)
			p.PushedButton = nil
			p.DecidedButton = &SelDecidedButton{Number: hit.Number, Right: right}
		}
	}
	sys.Input.Events = rest
}

// Hovered is the hovered button number, or -1.
func (p *SelPolledButtons) Hovered() int32 {
	if p.HoveredButton == nil {
		return -1
	}
	return p.HoveredButton.Number
}

// Pushed is the button held down, or -1. right nil accepts either button.
func (p *SelPolledButtons) Pushed(right *bool) int32 {
	if p.PushedButton != nil && (right == nil || *right == p.PushedButton.Right) {
		return p.PushedButton.Number
	}
	return -1
}

// TakeDecided collects a click, or -1. right nil accepts either button.
func (p *SelPolledButtons) TakeDecided(right *bool) int32 {
	if p.DecidedButton != nil && (right == nil || *right == p.DecidedButton.Right) {
		number := p.DecidedButton.Number
		p.DecidedButton = nil
		return number
	}
	return -1
}

// Finish returns the highlighted button to its normal state.
func (p *SelPolledButtons) Finish(sys *Sys) {
	if p.HoveredButton != nil {
		SelSetButtonState(sys, p.HoveredButton.Object, 0)
		p.HoveredButton = nil
	}
}

func (s *Sys) finishPolledButtons() {
	if s.PolledButtons != nil {
		s.PolledButtons.Finish(s)
		s.PolledButtons = nil
	}
}
