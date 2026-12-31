package vm

// Window buttons and the engine's own overlays.
//
// This file ports two reference modules:
//
//   - crates/reallive/src/window_buttons.rs: the buttons a window frame
//     declares (#WAKU.set.no.CLEAR_BOX and friends), their hit testing and
//     what a click does;
//   - crates/reallive/src/ui_render.rs: the layout of the system dialogs
//     (menu, name entry, save/load) and of the backlog.
//
// The reference draws both into a pixel Surface. This VM never owns pixels:
// every drawing function returns a layout description (rectangles, text runs
// and image blits) that the Flutter host paints. The decisions about WHAT is
// drawn, and where, are kept identical to the reference.

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// ---- window buttons -------------------------------------------------------

// WindowButtonFamily is the button family a window frame can declare.
type WindowButtonFamily uint8

const (
	WindowButtonClear WindowButtonFamily = iota
	WindowButtonMsgBk
	WindowButtonMsgBkLeft
	WindowButtonMsgBkRight
	// WindowButtonExtra is `#WBCALL.nnn`, a script routine; the number is
	// carried in WindowButtonKind.Extra.
	WindowButtonExtra
	WindowButtonKoePlay
	WindowButtonReadJump
	WindowButtonAutoMode
)

// WindowButtonKind names one button. Extra is only meaningful for
// WindowButtonExtra.
type WindowButtonKind struct {
	Family WindowButtonFamily
	Extra  int
}

// WindowButtonExtraKind builds the kind of `#WBCALL.nnn` button n.
func WindowButtonExtraKind(n int) WindowButtonKind {
	return WindowButtonKind{Family: WindowButtonExtra, Extra: n}
}

// WindowButtonAllKinds is every button a frame can declare, in drawing and
// hit order (the reference's Kind::ALL). A fresh slice is returned so callers
// cannot change the order for everyone.
func WindowButtonAllKinds() []WindowButtonKind {
	kinds := make([]WindowButtonKind, 0, 15)
	kinds = append(kinds,
		WindowButtonKind{Family: WindowButtonClear},
		WindowButtonKind{Family: WindowButtonMsgBk},
		WindowButtonKind{Family: WindowButtonMsgBkLeft},
		WindowButtonKind{Family: WindowButtonMsgBkRight},
	)
	for n := 0; n < 8; n++ {
		kinds = append(kinds, WindowButtonExtraKind(n))
	}
	kinds = append(kinds,
		WindowButtonKind{Family: WindowButtonKoePlay},
		WindowButtonKind{Family: WindowButtonReadJump},
		WindowButtonKind{Family: WindowButtonAutoMode},
	)
	return kinds
}

// windowButtonName is the Gameexe name of the button (`CLEAR`, `EXBTN_000`, ...).
func windowButtonName(kind WindowButtonKind) string {
	switch kind.Family {
	case WindowButtonClear:
		return "CLEAR"
	case WindowButtonMsgBk:
		return "MSGBK"
	case WindowButtonMsgBkLeft:
		return "MSGBKLEFT"
	case WindowButtonMsgBkRight:
		return "MSGBKRIGHT"
	case WindowButtonKoePlay:
		return "KOEPLAY"
	case WindowButtonReadJump:
		return "READJUMP"
	case WindowButtonAutoMode:
		return "AUTOMODE"
	case WindowButtonExtra:
		return fmt.Sprintf("EXBTN_%03d", kind.Extra)
	default:
		return ""
	}
}

// windowButtonBasePattern is the first pattern of the button in the frame's
// `BTN` image. The pattern within the eight-pattern group is the state:
// 0 normal, 1 under the pointer, 2 pressed, 3 on (skip/auto toggles), 4 on and
// under the pointer.
func windowButtonBasePattern(kind WindowButtonKind) int32 {
	switch kind.Family {
	case WindowButtonClear:
		return 8
	case WindowButtonMsgBk:
		return 16
	case WindowButtonMsgBkLeft:
		return 24
	case WindowButtonMsgBkRight:
		return 32
	case WindowButtonExtra:
		return 40 + 8*int32(kind.Extra)
	case WindowButtonKoePlay:
		return 120
	case WindowButtonReadJump:
		return 104
	case WindowButtonAutoMode:
		return 112
	default:
		return 0
	}
}

// windowButtonGlobalUse is the global switch that hides a family
// (`#WINDOW_CLEAR_USE`...). A missing switch means enabled.
func windowButtonGlobalUse(kind WindowButtonKind) string {
	switch kind.Family {
	case WindowButtonClear:
		return "WINDOW_CLEAR_USE"
	case WindowButtonMsgBk:
		return "WINDOW_MSGBK_USE"
	case WindowButtonMsgBkLeft:
		return "WINDOW_MSGBKLEFT_USE"
	case WindowButtonMsgBkRight:
		return "WINDOW_MSGBKRIGHT_USE"
	case WindowButtonKoePlay:
		return "WINDOW_KOEPLAY_USE"
	case WindowButtonReadJump:
		return "WINDOW_READJUMP_USE"
	case WindowButtonAutoMode:
		return "WINDOW_AUTOMODE_USE"
	case WindowButtonExtra:
		return "WINDOW_EXBTN_USE"
	default:
		return ""
	}
}

// WindowButton is a placed button: which one and where.
type WindowButton struct {
	Kind WindowButtonKind
	Rect format.Rect
}

// WindowButtonExtraEnabled reports whether an extra button is switched on
// (`SET_WINDOW_EXBTN_MOD`, `CCOM_SET_WINDOW_EXBTN_ON/OFF`). The default is on.
func WindowButtonExtraEnabled(sys *Sys, n int) bool {
	value, ok := sys.Remembered[sysMaxExbtnMod+uint16(n)]
	if !ok {
		value = 1
	}
	return value != 0 && !sys.ExbtnHidden[n]
}

// WindowButtonGeometry is the pixel geometry of window index. Frame image
// sizes come from images the host already registered in Gfx under the names
// the window's `#WAKU.set.pattern.NAME` / `.BACK` entries give; without them
// the text area alone decides the size.
func WindowButtonGeometry(sys *Sys, index int) text.Geometry {
	if index < 0 || index >= len(sys.Text.Windows) {
		return text.Geometry{}
	}
	config := &sys.Text.Windows[index]
	frame := loadMessageFrame(sys, config.WakuSetno, config.WakuPattern(sys.Settings.WakuAll))
	return messageGeometry(sys, index, frame, nil)
}

// WindowButtonList is the buttons of window index placed on geometry.
func WindowButtonList(sys *Sys, index int, geometry text.Geometry) []WindowButton {
	if index < 0 || index >= len(sys.Text.Windows) {
		return nil
	}
	config := &sys.Text.Windows[index]
	prefix := fmt.Sprintf("WAKU.%03d.%03d.", config.WakuSetno, config.WakuPattern(sys.Settings.WakuAll))
	// No button image means the frame declares no buttons at all.
	if name, ok := sys.Gameexe.Str(prefix + "BTN"); !ok || name == "" {
		return nil
	}
	window := geometry.Window
	var out []WindowButton
	for _, kind := range WindowButtonAllKinds() {
		if sys.Gameexe.IntOr(windowButtonGlobalUse(kind), 1) == 0 {
			continue
		}
		if used, ok := config.Buttons[windowButtonName(kind)+"_USE"]; ok && !used {
			continue
		}
		if kind.Family == WindowButtonExtra && !WindowButtonExtraEnabled(sys, kind.Extra) {
			continue
		}
		values := sys.Gameexe.Ints(prefix + windowButtonName(kind) + "_BOX")
		if len(values) < 5 {
			continue
		}
		origin, x, y, w, h := values[0], values[1], values[2], values[3], values[4]
		if w <= 0 || h <= 0 {
			continue
		}
		// The box is measured from a corner of the window.
		bx := window.X + x
		if origin == 1 || origin == 3 {
			bx = window.Right() - x - w
		}
		by := window.Y + y
		if origin == 2 || origin == 3 {
			by = window.Bottom() - y - h
		}
		out = append(out, WindowButton{Kind: kind, Rect: format.NewRect(bx, by, w, h)})
	}
	return out
}

// WindowButtonPaint is one button as the host should paint it: the pattern
// region of the frame's BTN image and the destination box.
type WindowButtonPaint struct {
	Kind    WindowButtonKind
	Image   string
	Pattern int32
	// Src is the pattern's region in Image; Dest is the button box moved by
	// the window offset. They are normally the same size.
	Src   format.Rect
	Dest  format.Rect
	Alpha uint8
}

// WindowButtonLayout describes the buttons of window index at offset, as the
// reference's draw() would paint them. The BTN image is loaded (and cached)
// through Sys.LoadImage because the pattern fallback needs its region table;
// painting itself stays with the host.
func WindowButtonLayout(sys *Sys, index int, geometry text.Geometry, offset [2]int32, alpha uint8) []WindowButtonPaint {
	list := WindowButtonList(sys, index, geometry)
	if len(list) == 0 {
		return nil
	}
	config := &sys.Text.Windows[index]
	key := fmt.Sprintf("WAKU.%03d.%03d.BTN", config.WakuSetno, config.WakuPattern(sys.Settings.WakuAll))
	name, ok := sys.Gameexe.Str(key)
	if !ok {
		return nil
	}
	image, ok := sys.LoadImage(name)
	if !ok {
		return nil
	}
	mouse := sys.Input.Mouse
	held := sys.Input.KeysHeld[100]
	out := make([]WindowButtonPaint, 0, len(list))
	for _, button := range list {
		over := button.Rect.Contains(mouse[0], mouse[1])
		toggled := false
		switch button.Kind.Family {
		case WindowButtonReadJump:
			toggled = sys.Syscom.SkipMode
		case WindowButtonAutoMode:
			toggled = sys.Settings.AutoMode
		}
		state := 0
		switch {
		case toggled && over:
			state = 4
		case toggled:
			state = 3
		case over && held:
			state = 2
		case over:
			state = 1
		}
		base := windowButtonBasePattern(button.Kind)
		pattern := base + int32(state)
		region := image.Region(pattern)
		// Patterns a frame leaves empty fall back to the plain one. The
		// reference tests x2 > x1; Rect stores inclusive corners, so the Go
		// equivalent is W > 1.
		if region.W <= 1 {
			pattern = base
			region = image.Region(pattern)
		}
		out = append(out, WindowButtonPaint{
			Kind:    button.Kind,
			Image:   name,
			Pattern: pattern,
			Src:     region,
			Dest:    format.NewRect(button.Rect.X+offset[0], button.Rect.Y+offset[1], button.Rect.W, button.Rect.H),
			Alpha:   alpha,
		})
	}
	return out
}

// WindowButtonHit is the button under the pointer in a visible window, if any.
func WindowButtonHit(sys *Sys) (WindowButtonKind, bool) {
	if sys.Text.HiddenTemporarily || sys.Gfx.InterfaceHidden {
		return WindowButtonKind{}, false
	}
	mouse := sys.Input.Mouse
	for index := range sys.Text.States {
		if !sys.Text.States[index].Visible {
			continue
		}
		if index < len(sys.Text.DisplayOff) && sys.Text.DisplayOff[index] {
			continue
		}
		geometry := WindowButtonGeometry(sys, index)
		for _, button := range WindowButtonList(sys, index, geometry) {
			if button.Rect.Contains(mouse[0], mouse[1]) {
				return button.Kind, true
			}
		}
	}
	return WindowButtonKind{}, false
}

// WindowButtonPress carries out a click on a button. It returns true when the
// machine jumped (an extra button's routine was called).
func WindowButtonPress(m *Machine, kind WindowButtonKind) (bool, error) {
	sys := m.Sys
	switch kind.Family {
	case WindowButtonClear:
		sys.Text.HiddenTemporarily = true
	case WindowButtonMsgBk, WindowButtonMsgBkLeft:
		BacklogOpen(sys)
	case WindowButtonMsgBkRight:
		// The "next" button only advances; the wait already consumed the
		// click that got here.
	case WindowButtonKoePlay:
		if sys.LastKoe[0] >= 0 {
			koePlay(m, sys.LastKoe[0], nil)
		}
	case WindowButtonReadJump:
		sys.Syscom.SkipMode = !sys.Syscom.SkipMode
	case WindowButtonAutoMode:
		sys.Settings.AutoMode = !sys.Settings.AutoMode
	case WindowButtonExtra:
		values := m.Gameexe.Ints(fmt.Sprintf("WBCALL.%03d", kind.Extra))
		if len(values) == 0 {
			return false, nil
		}
		scene := values[0]
		entrypoint := int32(0)
		if len(values) > 1 {
			entrypoint = values[1]
		}
		scenario, err := m.Archive.Scenario(scene)
		if err != nil {
			return false, err
		}
		ip, ok := scenario.Entrypoint(entrypoint)
		if !ok {
			ip = 0
		}
		// The paused wait resumes when the routine returns (rtlButton).
		m.Stack = append(m.Stack, NewFrame(scenario, ip, FrameFarcall))
		sys.InMenu = true
		return true, nil
	}
	return false, nil
}

// ---- UI rendering ---------------------------------------------------------

// UIRenderItemKind selects what a UIRenderItem describes.
type UIRenderItemKind uint8

const (
	// UIRenderItemRect darkens Rect by Alpha (the reference's darken()).
	UIRenderItemRect UIRenderItemKind = iota
	// UIRenderItemText is a text run at (Rect.X, Rect.Y) in FontSize.
	UIRenderItemText
)

// UIRenderItem is one paint instruction. For text, Y is the top of the text
// cell: the host adds its own ascent when it paints.
type UIRenderItem struct {
	Kind     UIRenderItemKind
	Rect     format.Rect
	Text     string
	FontSize int32
	Colour   [3]uint8
	// Alpha is the darkening amount of a rectangle (0 transparent, 255 black).
	Alpha uint8
	// Width is the advance of Text (UIRenderTextWidth).
	Width int32
}

// UIRenderLayout is an ordered list of items: later items paint over earlier
// ones, exactly in the reference's drawing order.
type UIRenderLayout struct {
	Items []UIRenderItem
}

// uiRenderDarken adds a darkening rectangle, clipped to the screen like the
// reference's darken() clips to the frame.
func (l *UIRenderLayout) uiRenderDarken(area format.Rect, amount uint8, screen format.Rect) {
	area = area.Intersect(screen)
	if area.Empty() {
		return
	}
	l.Items = append(l.Items, UIRenderItem{Kind: UIRenderItemRect, Rect: area, Alpha: amount})
}

// uiRenderText adds a text run and measures its advance.
func (l *UIRenderLayout) uiRenderText(value string, x, y, size int32, colour [3]uint8) {
	width := UIRenderTextWidth(value, size)
	l.Items = append(l.Items, UIRenderItem{
		Kind:     UIRenderItemText,
		Rect:     format.NewRect(x, y, width, size),
		Text:     value,
		FontSize: size,
		Colour:   colour,
		Width:    width,
	})
}

// The reference's dialog palette. Treat them as constants; they are variables
// because Go has no constant arrays.
var (
	UIRenderTextColour      = [3]uint8{240, 240, 240}
	UIRenderDimColour       = [3]uint8{120, 120, 120}
	UIRenderHighlightColour = [3]uint8{255, 220, 120}
)

// UIRenderTextWidth is the advance of value at size, the sum of the per-cell
// advances the reference's text() advances its pen by.
func UIRenderTextWidth(value string, size int32) int32 {
	var width int32
	for _, c := range value {
		width += int32(format.CellWidth(c)) * size / 2
	}
	return width
}

// UIRenderBacklogLayout describes one page of the backlog: a darkened screen,
// the speaker name, the lines and the page counter. page may be out of range
// (the reference's get() then draws only the background).
func UIRenderBacklogLayout(sys *Sys, page int) UIRenderLayout {
	var layout UIRenderLayout
	if sys == nil || sys.Gfx == nil {
		return layout
	}
	w, h := sys.Gfx.Width, sys.Gfx.Height
	screen := format.NewRect(0, 0, w, h)
	layout.uiRenderDarken(screen, 170, screen)
	size := clamp(h/24, 14, 32)
	if sys.Text == nil || page < 0 || page >= len(sys.Text.Backlog) {
		return layout
	}
	entry := sys.Text.Backlog[page]
	y := size * 2
	margin := w / 12
	if entry.Name != "" {
		layout.uiRenderText("【"+entry.Name+"】", margin, y, size, UIRenderHighlightColour)
		y += size * 3 / 2
	}
	for _, line := range entry.Lines {
		layout.uiRenderText(line, margin, y, size, UIRenderTextColour)
		y += size * 3 / 2
	}
	footer := fmt.Sprintf("%d / %d", page+1, len(sys.Text.Backlog))
	layout.uiRenderText(footer, w-margin-size*4, h-size*2, size*3/4, UIRenderDimColour)
	return layout
}

// UIRenderOverlay describes the active dialog (if any) over the backlog (if
// one is open) and records the dialog's row hit rectangles in
// sys.UI.Overlay.HitRects.
func UIRenderOverlay(sys *Sys) UIRenderLayout {
	var layout UIRenderLayout
	if sys == nil {
		return layout
	}
	if sys.Text != nil && sys.Gfx != nil && sys.Text.BacklogView != nil {
		layout = UIRenderBacklogLayout(sys, *sys.Text.BacklogView)
	}
	if sys.UI == nil || sys.UI.Overlay == nil || sys.Gfx == nil {
		return layout
	}
	overlay := sys.UI.Overlay
	w, h := sys.Gfx.Width, sys.Gfx.Height
	screen := format.NewRect(0, 0, w, h)
	size := clamp(h/26, 12, 28)
	rowH := size * 3 / 2
	visible := len(overlay.Rows)
	if visible > 10 {
		visible = 10
	}
	boxW := min(max(w*3/4, 200), w)
	boxH := rowH*int32(visible+2) + size
	bx := (w - boxW) / 2
	by := max((h-boxH)/2, 0)
	layout.uiRenderDarken(format.NewRect(bx, by, boxW, boxH), 190, screen)
	layout.uiRenderText(overlay.Title, bx+size, by+size/2, size, UIRenderHighlightColour)
	overlay.HitRects = nil
	first := overlay.Scroll
	if last := len(overlay.Rows) - visible; first > last {
		first = last
	}
	if first < 0 {
		first = 0
	}
	for slot := 0; slot < visible; slot++ {
		index := first + slot
		row := overlay.Rows[index]
		y := by + rowH*int32(slot+1) + size/2
		rect := format.NewRect(bx+size/2, y-size/4, boxW-size, rowH)
		if index == overlay.Selected {
			layout.uiRenderDarken(rect, 120, screen)
		}
		colour := UIRenderTextColour
		if !row.Enabled {
			colour = UIRenderDimColour
		} else if index == overlay.Selected {
			colour = UIRenderHighlightColour
		}
		label := row.Text
		if index == overlay.Selected && overlay.Editing != nil {
			editing := *overlay.Editing
			if !strings.HasSuffix(label, editing) {
				label += editing
			}
			label += "_"
		}
		layout.uiRenderText(label, bx+size, y, size, colour)
		overlay.HitRects = append(overlay.HitRects, sysenv.HitRect{
			Row: index, X: rect.X, Y: rect.Y, W: rect.W, H: rect.H,
		})
	}
	return layout
}

// ---- painting the engine UI into a frame ---------------------------------

// UIDrawDialogBox is the screen rectangle and text metrics UIRenderOverlay
// lays the active dialog out with.
type UIDrawDialogBox struct {
	X, Y, W, H int32
	FontSize   int32
	RowHeight  int32
	// Visible is the number of rows the box shows at once.
	Visible int
}

// UIDrawDialogGeometry is the box of the active dialog overlay, if any.
func UIDrawDialogGeometry(sys *Sys) (UIDrawDialogBox, bool) {
	if sys == nil || sys.UI == nil || sys.UI.Overlay == nil || sys.Gfx == nil {
		return UIDrawDialogBox{}, false
	}
	w, h := sys.Gfx.Width, sys.Gfx.Height
	size := clamp(h/26, 12, 28)
	rowH := size * 3 / 2
	visible := len(sys.UI.Overlay.Rows)
	if visible > 10 {
		visible = 10
	}
	boxW := min(max(w*3/4, 200), w)
	boxH := rowH*int32(visible+2) + size
	return UIDrawDialogBox{
		X: (w - boxW) / 2, Y: max((h-boxH)/2, 0), W: boxW, H: boxH,
		FontSize: size, RowHeight: rowH, Visible: visible,
	}, true
}

// UIDrawFrame paints a one-pixel border inside area, so the engine's dialogs
// read as boxes and not only as darkened rectangles.
func UIDrawFrame(frame *gfx.Surface, area format.Rect, colour [3]uint8) {
	if frame == nil {
		return
	}
	area = area.Intersect(frame.Rect())
	if area.Empty() {
		return
	}
	thickness := int32(1)
	if min(frame.Width, frame.Height) >= 720 {
		thickness = 2
	}
	fill := [4]uint8{colour[0], colour[1], colour[2], 255}
	frame.Fill(format.NewRect(area.X, area.Y, area.W, thickness), fill, 255)
	frame.Fill(format.NewRect(area.X, area.Bottom()-thickness, area.W, thickness), fill, 255)
	frame.Fill(format.NewRect(area.X, area.Y, thickness, area.H), fill, 255)
	frame.Fill(format.NewRect(area.Right()-thickness, area.Y, thickness, area.H), fill, 255)
}

// UIDrawOverlay paints the engine UI of this frame into frame: the backlog
// when one is open, then the active dialog (the reference's draw_overlay).
// Backgrounds, the selected row and the frame borders become pixels; text
// items are returned instead because the VM has no font set and the host
// draws them from the TextRuns Compose reports.
func UIDrawOverlay(sys *Sys, frame *gfx.Surface) []UIRenderItem {
	layout := UIRenderOverlay(sys)
	var textItems []UIRenderItem
	for _, item := range layout.Items {
		switch item.Kind {
		case UIRenderItemRect:
			if frame != nil {
				frame.Fill(item.Rect, [4]uint8{0, 0, 0, 255}, item.Alpha)
			}
		case UIRenderItemText:
			textItems = append(textItems, item)
		}
	}
	if frame == nil || sys == nil || sys.UI == nil || sys.UI.Overlay == nil {
		return textItems
	}
	box, ok := UIDrawDialogGeometry(sys)
	if !ok {
		return textItems
	}
	UIDrawFrame(frame, format.NewRect(box.X, box.Y, box.W, box.H), [3]uint8{210, 210, 220})
	// The cursor: the selected row keeps a brighter frame around it.
	for _, hit := range sys.UI.Overlay.HitRects {
		if hit.Row == sys.UI.Overlay.Selected {
			UIDrawFrame(frame, format.NewRect(hit.X, hit.Y, hit.W, hit.H), UIRenderHighlightColour)
			break
		}
	}
	return textItems
}
