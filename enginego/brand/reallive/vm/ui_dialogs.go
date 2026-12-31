package vm

// In-engine replacements for the interpreter's own dialogs, ported from
// siglus_rs-main crates/reallive/src/ui.rs: the system command menu, the
// save/load slot list, name entry and message boxes.
//
// Each dialog is a LongOp that refreshes Sys.UI.Overlay every frame. The host
// renderer draws the overlay and fills Overlay.HitRects; the dialog reads
// them back so a mouse click resolves to the row the player actually sees.
// The dialog keeps its own overlay instead of reading Sys.UI.Overlay directly
// because the renderer may show a different overlay (a backlog page, say)
// without the dialog being finished.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/sysenv"
)

// UIDialogSyncHitRects copies the rectangles the renderer laid out for the
// visible overlay into the dialog's own overlay.
func UIDialogSyncHitRects(m *Machine, overlay *sysenv.Overlay) {
	if m == nil || m.Sys == nil || m.Sys.UI == nil || m.Sys.UI.Overlay == nil {
		return
	}
	overlay.HitRects = append(overlay.HitRects[:0], m.Sys.UI.Overlay.HitRects...)
}

// UIDialogNavigate is the keyboard/mouse navigation shared by the list
// dialogs. It returns the chosen row and true when the player decided, with
// row -1 meaning cancel. All pending input events are consumed: a dialog owns
// the input while it is on top of the long-operation stack.
func UIDialogNavigate(m *Machine, overlay *sysenv.Overlay) (row int, decided bool) {
	count := len(overlay.Rows)
	if count == 0 {
		return -1, true
	}
	input := m.Sys.Input
	mx, my := input.Mouse[0], input.Mouse[1]
	hitRow := func() int {
		for _, rect := range overlay.HitRects {
			if mx >= rect.X && my >= rect.Y && mx < rect.X+rect.W && my < rect.Y+rect.H {
				return rect.Row
			}
		}
		return -1
	}
	// Hovering selects, like the reference: the pointer position is the
	// selection until a key changes it.
	if hit := hitRow(); hit >= 0 {
		overlay.Selected = hit
	}
	events := input.Events
	input.Events = nil

	result := -1
	for _, event := range events {
		keyDown := event.Kind == sysenv.InputEventKeyDown
		press := event.Kind == sysenv.InputEventPress
		switch {
		case keyDown && event.Key == sysenv.KeyUp, press && event.Button == sysenv.ButtonWheelUp:
			overlay.Selected = (overlay.Selected + count - 1) % count
		case keyDown && event.Key == sysenv.KeyDown, press && event.Button == sysenv.ButtonWheelDown:
			overlay.Selected = (overlay.Selected + 1) % count
		case keyDown && event.Key == sysenv.KeyPageUp:
			overlay.Selected = max(overlay.Selected-10, 0)
		case keyDown && event.Key == sysenv.KeyPageDown:
			overlay.Selected = min(overlay.Selected+10, count-1)
		case keyDown && (event.Key == sysenv.KeyEnter || event.Key == sysenv.KeySpace), press && event.Button == sysenv.ButtonLeft:
			hit := -1
			if press {
				hit = hitRow()
				// A left click outside every row is not a decision.
				if hit < 0 {
					continue
				}
			}
			chosen := overlay.Selected
			if hit >= 0 {
				chosen = hit
			}
			if chosen >= 0 && chosen < count && overlay.Rows[chosen].Enabled {
				result = chosen
				decided = true
			}
		case keyDown && event.Key == sysenv.KeyEscape, press && event.Button == sysenv.ButtonRight:
			result = -1
			decided = true
		}
		if decided {
			break
		}
	}
	// Keep the selection inside the ten-row window the renderer draws.
	if overlay.Selected < overlay.Scroll {
		overlay.Scroll = overlay.Selected
	} else if overlay.Selected >= overlay.Scroll+10 {
		overlay.Scroll = overlay.Selected + 1 - 10
	}
	return result, decided
}

// ---- save slots ---------------------------------------------------------

// UIDialogSlotMenuKind selects what a slot menu does with the chosen slot.
type UIDialogSlotMenuKind int

const (
	// UIDialogSlotSave writes the current savepoint into the slot.
	UIDialogSlotSave UIDialogSlotMenuKind = iota
	// UIDialogSlotLoad restores a slot.
	UIDialogSlotLoad
	// UIDialogSlotChoose only stores the slot number (extended menus).
	UIDialogSlotChoose
	UIDialogSlotChooseLoad
)

// UIDialogSlotState is what a slot list shows for one save.
type UIDialogSlotState struct {
	Title string
	// Date is y, m, d, weekday, hh, mm, ss, ms, like SaveNativeHeader.
	Date [8]int32
}

// UIDialogSlotCount is the number of save slots, from SAVE_CNT or
// SAVEFILE_CNT, clamped so a broken Gameexe cannot make a huge list.
func UIDialogSlotCount(m *Machine) int {
	count := int32(100)
	if m != nil && m.Gameexe != nil {
		if value, ok := m.Gameexe.Int("SAVE_CNT"); ok {
			count = value
		} else if value, ok := m.Gameexe.Int("SAVEFILE_CNT"); ok {
			count = value
		}
	}
	return int(min(max(count, 1), 1000))
}

// UIDialogQuickSlot is the quick-save slot: the one after the numbered slots.
func UIDialogQuickSlot(m *Machine) int32 { return int32(UIDialogSlotCount(m)) }

// UIDialogSlotPaths are the files a slot may live in. The first is the native
// container the session writes; the second is the Kizuna slot file. They are
// only tried when the host configured a save directory.
func (m *Machine) UIDialogSlotPaths(slot int32) []string {
	paths := SaveNativeSlotPaths(m, slot)
	if dir := SaveNativeSaveDir(m); dir != "" {
		paths = append(paths, filepath.Join(dir, fmt.Sprintf("slot%03d.sav", slot)), filepath.Join(dir, fmt.Sprintf("slot%d.sav", slot)))
	}
	return paths
}

// UIDialogParseSlot reads the title and date from either save container
// without restoring anything (the reference's slot_header).
func UIDialogParseSlot(data []byte) (UIDialogSlotState, bool) {
	if len(data) == 0 {
		return UIDialogSlotState{}, false
	}
	// Native RealLive container: the header section has everything the
	// list needs.
	if header, err := SaveNativeReadHeader(data); err == nil {
		return UIDialogSlotState{Title: header.Title, Date: header.Date}, true
	}
	// Kizuna's own container starts with magic, title and an RFC3339
	// timestamp. Its layout is duplicated here (two strings) rather than
	// imported: the session package owns it and imports vm, so using it
	// would create an import cycle.
	r := format.NewReader(data)
	magic, err := r.Str()
	if err != nil || magic != "KZRL1" {
		return UIDialogSlotState{}, false
	}
	title, err := r.Str()
	if err != nil {
		return UIDialogSlotState{}, false
	}
	state := UIDialogSlotState{Title: title}
	if savedAt, err := r.Str(); err == nil {
		if t, err := time.Parse(time.RFC3339, savedAt); err == nil {
			state.Date = [8]int32{
				int32(t.Year()), int32(t.Month()), int32(t.Day()), int32(t.Weekday()),
				int32(t.Hour()), int32(t.Minute()), int32(t.Second()),
				int32(t.Nanosecond() / 1_000_000),
			}
		}
	}
	return state, true
}

// UIDialogReadSlot is the header of a slot, from memory or from the save
// directory, without loading the game.
func (m *Machine) UIDialogReadSlot(slot int32) (UIDialogSlotState, bool) {
	if m == nil {
		return UIDialogSlotState{}, false
	}
	if data, ok := m.SavedInMemory[slot]; ok {
		if state, ok := UIDialogParseSlot(data); ok {
			return state, true
		}
	}
	for _, path := range m.UIDialogSlotPaths(slot) {
		data, err := ReadSaveMetadata(path)
		if err != nil {
			continue
		}
		if state, ok := UIDialogParseSlot(data); ok {
			return state, true
		}
	}
	return UIDialogSlotState{}, false
}

func (m *Machine) UIDialogSaveSlot(slot int32) error {
	return m.SaveNamedSlot(slot, sysMaxSaveThumbnail(m), "")
}

func (m *Machine) UIDialogLoadSlot(slot int32) error {
	var nativeErr error
	if data, ok := SaveNativeSlotBytes(m, slot); ok {
		nativeErr = m.LoadNativeSlot(data)
		if nativeErr == nil {
			return nil
		}
	}
	if dir := SaveNativeSaveDir(m); m.Sys.LoadLegacySlot != nil && dir != "" {
		for _, name := range []string{fmt.Sprintf("slot%03d.sav", slot), fmt.Sprintf("slot%d.sav", slot)} {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				return m.Sys.LoadLegacySlot(data)
			}
		}
	}
	if nativeErr != nil {
		return nativeErr
	}
	return fmt.Errorf("reallive: no save in slot %d", slot+1)
}

// UIDialogSlotMenu is the save/load slot list.
type UIDialogSlotMenu struct {
	kind    UIDialogSlotMenuKind
	overlay sysenv.Overlay
}

// UIDialogNewSlotMenu builds the slot list for a kind. Empty slots are
// selectable only when the menu writes.
func UIDialogNewSlotMenu(m *Machine, kind UIDialogSlotMenuKind) *UIDialogSlotMenu {
	saving := kind == UIDialogSlotSave || kind == UIDialogSlotChoose
	count := UIDialogSlotCount(m)
	rows := make([]sysenv.Row, count)
	for slot := 0; slot < count; slot++ {
		if state, ok := m.UIDialogReadSlot(int32(slot)); ok {
			rows[slot] = sysenv.Row{
				Text: fmt.Sprintf("%03d  %04d/%02d/%02d %02d:%02d  %s",
					slot+1,
					state.Date[0], state.Date[1], state.Date[2],
					state.Date[4], state.Date[5], state.Title),
				Enabled: true,
			}
		} else {
			rows[slot] = sysenv.Row{Text: fmt.Sprintf("%03d  ----", slot+1), Enabled: saving}
		}
	}
	selected := int(m.LatestSave)
	if selected < 0 {
		selected = 0
	}
	// SAVE_CNT can shrink between sessions, so a remembered slot may no
	// longer exist.
	if selected >= count {
		selected = count - 1
	}
	title := "セーブ"
	if !saving {
		title = "ロード"
	}
	return &UIDialogSlotMenu{
		kind:    kind,
		overlay: sysenv.Overlay{Title: title, Rows: rows, Selected: selected},
	}
}

// Step advances the slot menu.
func (o *UIDialogSlotMenu) Step(m *Machine) (bool, error) {
	UIDialogSyncHitRects(m, &o.overlay)
	row, decided := UIDialogNavigate(m, &o.overlay)
	if !decided {
		m.Sys.UI.Overlay = &o.overlay
		return false, nil
	}
	m.Sys.UI.Overlay = nil
	m.Store = int32(row)

	if row < 0 {
		return true, nil
	}
	slot := int32(row)
	switch o.kind {
	case UIDialogSlotSave:
		if err := m.UIDialogSaveSlot(slot); err != nil {
			m.Report(err.Error())
			m.PushLongOp(UIDialogNewMessageBox("セーブ", err.Error(), false))
		}
	case UIDialogSlotLoad:
		if err := m.UIDialogLoadSlot(slot); err != nil {
			m.Report(err.Error())
			m.PushLongOp(UIDialogNewMessageBox("ロード", err.Error(), false))
		}
	}
	return true, nil
}

// Name identifies the operation in diagnostics.
func (o *UIDialogSlotMenu) Name() string { return "slot menu" }

// ---- name entry ---------------------------------------------------------

// UIDialogNameField is one name variable edited by NameEntry.
type UIDialogNameField struct {
	// Index is the name table slot (％Ａ = 0, ＊Ａ = 0).
	Index int32
	Label string
}

// UIDialogNameEntry edits one or more name variables.
type UIDialogNameEntry struct {
	local   bool
	fields  []UIDialogNameField
	values  []string
	current int
}

// UIDialogNameMaxLen is NAME_MAXLEN, clamped to 6..10 like the reference.
func UIDialogNameMaxLen(m *Machine) int {
	value := int32(6)
	if m != nil && m.Gameexe != nil {
		value = m.Gameexe.IntOr("NAME_MAXLEN", 6)
	}
	return int(min(max(value, 6), 10))
}

// UIDialogNewNameEntry starts editing the given fields with their current
// values.
func UIDialogNewNameEntry(m *Machine, local bool, fields []UIDialogNameField) *UIDialogNameEntry {
	values := make([]string, len(fields))
	for i, field := range fields {
		values[i] = m.Memory.Name(local, int(max(field.Index, 0)))
	}
	return &UIDialogNameEntry{local: local, fields: fields, values: values}
}

// ActiveField supplies the value for the platform keyboard. Include the
// field index so adjacent fields with the same label have separate buffers.
func (o *UIDialogNameEntry) ActiveField() (index int, label, value string, ok bool) {
	if o.current >= len(o.fields) {
		return 0, "", "", false
	}
	return o.current, o.fields[o.current].Label, o.values[o.current], true
}

// EditField accepts a complete IME buffer. The engine still enforces the
// name length, input filtering and commit rules that physical keys use.
func (o *UIDialogNameEntry) EditField(m *Machine, value string) bool {
	if o.current >= len(o.fields) {
		return false
	}
	limit := UIDialogNameMaxLen(m)
	runes := make([]rune, 0, limit)
	for _, char := range value {
		if unicode.IsControl(char) {
			continue
		}
		runes = append(runes, char)
		if len(runes) == limit {
			break
		}
	}
	o.values[o.current] = string(runes)
	o.show(m)
	return true
}

// filled reports whether every field has non-blank text; blank names would be
// saved as empty entries the game could not display.
func (o *UIDialogNameEntry) filled() bool {
	for _, value := range o.values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

// Step advances name entry.
func (o *UIDialogNameEntry) Step(m *Machine) (bool, error) {
	if len(o.fields) == 0 {
		return true, nil
	}
	maxLen := UIDialogNameMaxLen(m)
	events := m.Sys.Input.Events
	m.Sys.Input.Events = nil
	done := false
	for _, event := range events {
		value := &o.values[o.current]
		switch {
		case event.Kind == sysenv.InputEventText:
			for _, c := range event.Text {
				if unicode.IsControl(c) {
					continue
				}
				if len([]rune(*value)) < maxLen {
					*value += string(c)
				}
			}
		case event.Kind == sysenv.InputEventKeyDown && event.Key == sysenv.KeyBackspace:
			if runes := []rune(*value); len(runes) > 0 {
				*value = string(runes[:len(runes)-1])
			}
		case event.Kind == sysenv.InputEventKeyDown && event.Key == sysenv.KeyUp:
			if o.current > 0 {
				o.current--
			}
		case event.Kind == sysenv.InputEventKeyDown && (event.Key == sysenv.KeyDown || event.Key == sysenv.KeyTab):
			if o.current+1 < len(o.fields) {
				o.current++
			}
		case event.Kind == sysenv.InputEventKeyDown && event.Key == sysenv.KeyEnter:
			if o.current+1 < len(o.fields) {
				o.current++
			} else if o.filled() {
				done = true
			}
		}
	}
	if done {
		for i, field := range o.fields {
			m.Memory.SetName(o.local, int(max(field.Index, 0)), strings.TrimSpace(o.values[i]))
		}
		m.Sys.UI.Overlay = nil
		return true, nil
	}
	o.show(m)
	return false, nil
}

func (o *UIDialogNameEntry) show(m *Machine) {
	editing := o.values[o.current]
	overlay := &sysenv.Overlay{
		Title:    "名前の入力",
		Rows:     make([]sysenv.Row, len(o.fields)),
		Selected: o.current,
		Editing:  &editing,
	}
	for i, field := range o.fields {
		overlay.Rows[i] = sysenv.Row{Text: field.Label + "  " + o.values[i], Enabled: true}
	}
	m.Sys.UI.Overlay = overlay
}

// Name identifies the operation in diagnostics.
func (o *UIDialogNameEntry) Name() string { return "name entry" }

// ---- system command menu ------------------------------------------------

// UIDialogSyscomMenu is the built-in system command menu (a right click
// without #CANCELCALL).
type UIDialogSyscomMenu struct {
	commands []int32
	overlay  sysenv.Overlay
}

// UIDialogNewSyscomMenu builds the menu from the commands this game shows.
func UIDialogNewSyscomMenu(m *Machine) *UIDialogSyscomMenu {
	order := []int32{
		sysenv.SyscomSave,
		sysenv.SyscomLoad,
		sysenv.SyscomReturnToPreviousSelection,
		sysenv.SyscomSetSkipMode,
		sysenv.SyscomAutoMode,
		sysenv.SyscomShowBackground,
		sysenv.SyscomMessageSpeed,
		sysenv.SyscomVolumeSettings,
		sysenv.SyscomMenuReturn,
		sysenv.SyscomExitGame,
	}
	var commands []int32
	var rows []sysenv.Row
	for _, index := range order {
		// State 0 hides, 1 shows, 2 shows disabled.
		state := m.Sys.Syscom.State(index)
		if state == 0 {
			continue
		}
		label, ok := m.Gameexe.Str(fmt.Sprintf("SYSCOM.%03d", index))
		if !ok || label == "" {
			label = sysenv.DefaultLabel(index)
		}
		// Returning to the previous selection is pointless without a
		// stored selection.
		enabled := state == 1 &&
			(index != sysenv.SyscomReturnToPreviousSelection || m.PreviousSelection != nil)
		commands = append(commands, index)
		rows = append(rows, sysenv.Row{Text: label, Enabled: enabled})
	}
	return &UIDialogSyscomMenu{
		commands: commands,
		overlay:  sysenv.Overlay{Title: "システム", Rows: rows},
	}
}

// Step advances the system menu.
func (o *UIDialogSyscomMenu) Step(m *Machine) (bool, error) {
	UIDialogSyncHitRects(m, &o.overlay)
	row, decided := UIDialogNavigate(m, &o.overlay)
	if !decided {
		m.Sys.UI.Overlay = &o.overlay
		return false, nil
	}
	m.Sys.UI.Overlay = nil
	m.Sys.InMenu = false
	if row >= 0 {
		if _, err := invokeSyscom(m, o.commands[row], nil); err != nil {
			return false, err
		}
	}
	return true, nil
}

// Name identifies the operation in diagnostics.
func (o *UIDialogSyscomMenu) Name() string { return "system menu" }

// ---- message box --------------------------------------------------------

// UIDialogButton is one button of a message box and the value it stores.
type UIDialogButton struct {
	Text   string
	Result int32
}

// UIDialogMessageBox is MsgBox: a message with OK (and Cancel) buttons;
// Store receives 1 for OK and 0 for Cancel.
type UIDialogMessageBox struct {
	overlay sysenv.Overlay
	results []int32
}

// UIDialogNewMessageBox builds the standard OK / OK-Cancel box.
func UIDialogNewMessageBox(title, message string, cancel bool) *UIDialogMessageBox {
	if cancel {
		return UIDialogNewMessageBoxWithButtons(title, message, []UIDialogButton{
			{Text: "OK", Result: 1},
			{Text: "キャンセル", Result: 0},
		})
	}
	return UIDialogNewMessageBoxWithButtons(title, message, []UIDialogButton{{Text: "OK", Result: 1}})
}

// UIDialogNewMessageBoxWithButtons builds a box with the given buttons.
func UIDialogNewMessageBoxWithButtons(title, message string, buttons []UIDialogButton) *UIDialogMessageBox {
	rows := make([]sysenv.Row, len(buttons))
	results := make([]int32, len(buttons))
	for i, button := range buttons {
		rows[i] = sysenv.Row{Text: button.Text, Enabled: true}
		results[i] = button.Result
	}
	if title == "" {
		title = message
	} else {
		title = title + "\n" + message
	}
	return &UIDialogMessageBox{
		overlay: sysenv.Overlay{Title: title, Rows: rows},
		results: results,
	}
}

// Step advances the message box.
func (o *UIDialogMessageBox) Step(m *Machine) (bool, error) {
	UIDialogSyncHitRects(m, &o.overlay)
	row, decided := UIDialogNavigate(m, &o.overlay)
	if !decided {
		m.Sys.UI.Overlay = &o.overlay
		return false, nil
	}
	m.Sys.UI.Overlay = nil
	// Cancelling picks the last button, like the reference.
	if row < 0 {
		row = len(o.results) - 1
	}
	if row >= 0 && row < len(o.results) {
		m.Store = o.results[row]
	} else {
		m.Store = 0
	}
	return true, nil
}

// Name identifies the operation in diagnostics.
func (o *UIDialogMessageBox) Name() string { return "message box" }

// ---- starting dialogs from UI requests -----------------------------------

// UIDrawDialogActive reports whether the engine's own UI dialog is on top of
// the long-operation stack.
func UIDrawDialogActive(m *Machine) bool {
	if m == nil {
		return false
	}
	switch m.CurrentLongOp().(type) {
	case *UIDialogSlotMenu, *UIDialogNameEntry, *UIDialogSyscomMenu, *UIDialogMessageBox, *uiSettingsDialog:
		return true
	}
	return false
}

// UIDrawStartRequests turns the pending UI requests the VM can draw itself
// into dialog long operations. Platform requests stay queued for the host.
// It returns true when an engine dialog is active.
func UIDrawStartRequests(m *Machine) bool {
	if m == nil || m.Sys == nil || m.Sys.UI == nil {
		return false
	}
	if UIDrawDialogActive(m) {
		return true
	}
	ui := m.Sys.UI
	for len(ui.Requests) > 0 {
		request := ui.Requests[0]
		switch request.Kind {
		case sysenv.RequestSyscomMenu:
			ui.Requests = ui.Requests[1:]
			m.Sys.InMenu = true
			m.PushLongOp(UIDialogNewSyscomMenu(m))
			return true
		case sysenv.RequestSettingsDialog:
			switch request.Command {
			case sysenv.SyscomMessageSpeed, sysenv.SyscomVolumeSettings:
				ui.Requests = ui.Requests[1:]
				m.PushLongOp(newUISettingsDialog(m, request.Command))
				m.Sys.Gfx.RefreshRequested = true
				return true
			default:
				return false
			}
		case RequestSaveMenu, RequestLoadMenu:
			ui.Requests = ui.Requests[1:]
			kind := UIDialogSlotSave
			if request.Kind == RequestLoadMenu {
				kind = UIDialogSlotLoad
			}
			m.PushLongOp(UIDialogNewSlotMenu(m, kind))
			return true
		default:
			// The host owns this request (and the ones queued behind it
			// stay in order).
			return false
		}
	}
	return false
}

// UIDialogHostRequest reports a dialog or focused input that needs host UI.
func UIDialogHostRequest(m *Machine) string {
	if m == nil || m.Sys == nil || m.Sys.UI == nil {
		return ""
	}
	ui := m.Sys.UI
	if overlay := ui.Overlay; overlay != nil {
		switch op := m.CurrentLongOp().(type) {
		case *UIDialogSlotMenu:
			if op.kind == UIDialogSlotLoad {
				return "load"
			}
			return "save"
		case *UIDialogNameEntry:
			return "edit_message"
		}
		if overlay.Editing != nil {
			return "edit_message"
		}
	}
	if ui.FocusedInput != nil {
		if _, ok := ui.Inputs[*ui.FocusedInput]; ok {
			return "edit_message"
		}
	}
	return ""
}
