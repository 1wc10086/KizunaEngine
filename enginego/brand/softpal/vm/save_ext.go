package vm

import "time"

// saveExt implements the save/load extcall groups. Category 10 is the slot
// table, savepoint and save-menu drawing state; category 15 is the
// miscellaneous system window/debug entries.
//
// The VM never touches the filesystem: save and load only fill the
// SaveSystem requests that the session applies at the frame boundary. Every
// known coordinate still pops its native argument count so the value stack
// stays balanced even when the effect is host-owned.
func (m *Machine) saveExt(category, index uint16, a *Assets) (Outcome, bool) {
	switch category {
	case 10:
		return m.saveExt10(index, a)
	case 15:
		return m.miscSystemExt15(index, a)
	}
	return Outcome{}, false
}

// saveExt10 is the category-10 save dispatcher (reference
// dispatch_save_stub).
func (m *Machine) saveExt10(index uint16, a *Assets) (Outcome, bool) {
	s := &m.Save
	switch index {
	case 0: // save(slot, remember)
		args := m.popArgs(2)
		slot := saveArgAt(args, 0)
		remember := saveArgAt(args, 1)
		s.LastSlot = slot
		if !s.Armed {
			// Native save returns success without writing when no
			// savepoint armed the checkpoint.
			s.LastResult = 1
			return valueOutcome(1), true
		}
		if slot < 0 || slot >= 1000 {
			s.LastResult = 1
			return valueOutcome(1), true
		}
		if remember != 0 {
			s.RememberedSlot = slot
		}
		s.LastResult = 1
		s.RequestSave = true
		s.RequestSlot = slot
		s.RequestTitle = m.saveRequestTitle()
		// End the slice so the session snapshots the state at this call.
		return yieldOutcome(1), true

	case 1: // load(slot)
		args := m.popArgs(1)
		slot := saveArgAt(args, 0)
		s.LastSlot = slot
		if slot >= 0 && !s.HasSave(slot) {
			s.LastResult = 0
			return valueOutcome(0), true
		}
		s.LastResult = 1
		s.RequestLoad = true
		s.RequestSlot = slot
		// The session restores the snapshot at the frame boundary; stop the
		// slice so no instruction from the pre-load state runs.
		return yieldNoValueOutcome(), true

	case 2: // save_set_title(title)
		args := m.popArgs(1)
		s.Title = saveArgAt(args, 0)
		if text, ok := m.resolveScriptString(s.Title, a); ok {
			s.TitleText = text
		}
		return valueOutcome(1), true

	case 3: // save_data(value)
		m.popArgs(1)
		return valueOutcome(1), true

	case 4: // save_set_thumbnail_size(width, height)
		args := m.popArgs(2)
		s.ThumbnailSize = [2]int32{saveArgAt(args, 0), saveArgAt(args, 1)}
		return valueOutcome(1), true

	case 5: // thumbnail_set(sprite_slot, save_slot, x, y)
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil && a.Thumbnail != nil {
			image := a.Thumbnail(args[1])
			sp.Thumbnail = nil
			if len(image.RGBA) != 0 {
				sp.Thumbnail = &thumbnailOverlay{
					Image: image, X:args[2], Y:args[3], Revision:m.nextDrawable(),
				}
			}
		}
		return valueOutcome(1), true

	case 6: // pop one, report success
		m.popArgs(1)
		return valueOutcome(1), true

	case 7: // save_set_font_size(size)
		args := m.popArgs(1)
		s.FontSize = saveArgAt(args, 0)
		return valueOutcome(1), true

	case 8: // pop one, report failure
		m.popArgs(1)
		return valueOutcome(0), true

	case 9: // is_save(slot): -1 asks whether any slot exists
		args := m.popArgs(1)
		slot := saveArgAt(args, 0)
		s.LastSlot = slot
		if s.HasSave(slot) {
			s.LastResult = 1
		} else {
			s.LastResult = 0
		}
		return valueOutcome(s.LastResult), true

	case 10: // getsaveusermemory
		m.popArgs(1)
		return valueOutcome(0), true

	case 11: // savepoint(slot): 1000 clears the latch
		args := m.popArgs(1)
		slot := saveArgAt(args, 0)
		s.LastSlot = slot
		if slot == savepointClearSlot {
			s.Armed = false
			s.DropCheckpoint = true
			return valueOutcome(1), true
		}
		if s.Locked {
			s.LastResult = 1
			return valueOutcome(1), true
		}
		s.Armed = true
		s.CaptureCheckpoint = true
		s.LastResult = 1
		return valueOutcome(1), true

	case 12: // save_thumbnail_mosaic_set(enabled)
		args := m.popArgs(1)
		s.MosaicEnabled = saveArgAt(args, 0) != 0
		return valueOutcome(1), true

	case 13: // savetimedraw(sprite_slot, save_slot, x, y, format_mode)
		args := m.popArgs(5)
		if len(args) < 5 {
			return blockOutcome(), true
		}
		if slot, ok := s.Slot(args[1]); ok && slot.Exists {
			m.placeSaveLabel(args[0], args[2], args[3], formatSaveTime(slot.SavedMS, args[4]))
		}
		return valueOutcome(1), true

	case 14: // savedaydraw(sprite_slot, save_slot, x, y, format_mode)
		args := m.popArgs(5)
		if len(args) < 5 {
			return blockOutcome(), true
		}
		if slot, ok := s.Slot(args[1]); ok && slot.Exists {
			m.placeSaveLabel(args[0], args[2], args[3], formatSaveDay(slot.SavedMS, args[4]))
		}
		return valueOutcome(1), true

	case 15: // save_set_text_rect(x, y)
		args := m.popArgs(2)
		s.TextRect[0] = saveArgAt(args, 0)
		s.TextRect[1] = saveArgAt(args, 1)
		return valueOutcome(1), true

	case 16: // savetextdraw(sprite_slot, save_slot, x, y)
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		if slot, ok := s.Slot(args[1]); ok && slot.Exists && slot.Title != "" {
			m.placeSaveLabel(args[0], args[2], args[3], slot.Title)
		}
		return valueOutcome(1), true

	case 17: // get_new_savefile: the remembered slot
		m.popArgs(0)
		return valueOutcome(s.RememberedSlot), true

	case 21: // setsavetext(value)
		m.popArgs(1)
		return valueOutcome(1), true

	case 22: // thumbnail_renew
		if a.CaptureThumbnail != nil {
			a.CaptureThumbnail("")
		}
		return valueOutcome(1), true

	case 23: // save_set_font_type(font_type)
		args := m.popArgs(1)
		s.FontType = saveArgAt(args, 0)
		return valueOutcome(1), true

	case 24: // set_load_after_process(point)
		args := m.popArgs(1)
		s.LoadAfterPoint = saveArgAt(args, 0)
		s.HasLoadAfterPoint = true
		return valueOutcome(1), true

	case 25: // savesystemdata
		m.popArgs(0)
		if a.WriteSystemData != nil && a.WriteSystemData(m) != nil {
			return valueOutcome(0), true
		}
		return valueOutcome(1), true

	case 26: // save_set_font_effect(effect)
		args := m.popArgs(1)
		s.FontEffect = saveArgAt(args, 0)
		return valueOutcome(1), true

	case 27: // save_set_font_color(color, extra)
		args := m.popArgs(2)
		s.FontColor = saveArgAt(args, 0)
		return valueOutcome(1), true

	case 28: // delete_file(slot)
		args := m.popArgs(1)
		slot := saveArgAt(args, 0)
		if s.RememberedSlot == slot {
			s.RememberedSlot = -1
		}
		return valueOutcome(boolToI32(a.DeleteSaveSlot != nil && a.DeleteSaveSlot(slot))), true

	case 29: // save_tmp_dat(value)
		m.popArgs(1)
		return valueOutcome(1), true

	case 30: // copy_file(dest, src)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		return valueOutcome(boolToI32(a.CopySaveSlot != nil && a.CopySaveSlot(args[0], args[1]))), true

	case 31: // load_thumbnail(value); the sentinel captures the screen
		args := m.popArgs(1)
		value := saveArgAt(args, 0)
		s.CaptureFromScreen = value == loadThumbnailCaptureSentinel
		if !s.CaptureFromScreen && a.CaptureThumbnail != nil {
			if name, ok := m.resolveResourceString(value, a); ok && name != "" {
				a.CaptureThumbnail(name)
			}
		}
		return valueOutcome(1), true

	case 32: // save_lock(slot, value)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		s.LastSlot = args[0]
		s.SetLock(args[0], args[1])
		if a.WriteSystemData != nil {
			_ = a.WriteSystemData(m)
		}
		return valueOutcome(1), true

	case 33: // is_save_lock(slot)
		args := m.popArgs(1)
		slot := saveArgAt(args, 0)
		s.LastSlot = slot
		return valueOutcome(s.LockValue(slot)), true

	case 34: // is_prev_data: success of the last operation
		m.popArgs(0)
		if s.LastResult != 0 {
			return valueOutcome(1), true
		}
		return valueOutcome(0), true

	case 35: // save_point_clear
		m.popArgs(0)
		s.Armed = false
		s.DropCheckpoint = true
		return valueOutcome(1), true

	case 36: // save_point_lock(locked)
		args := m.popArgs(1)
		s.Locked = saveArgAt(args, 0) != 0
		return valueOutcome(1), true
	}
	return Outcome{}, false
}

// miscSystemExt15 is the category-15 miscellaneous system dispatcher
// (reference dispatch_misc_system_stub).
func (m *Machine) miscSystemExt15(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 2: // set_window_text(text, title_mode): captures a savepoint
		args := m.popArgs(2)
		if text, ok := m.resolveScriptString(saveArgAt(args, 0), a); ok && text != "" {
			m.Save.TitleText = text
		}
		m.Save.Armed = true
		if !m.Save.Locked {
			m.Save.CaptureCheckpoint = true
		}
		m.Save.LastResult = 1
		return valueOutcome(1), true

	case 4: // debug_print(format, v1..v7): always pops eight
		if len(m.popArgs(8)) != 8 {
			return blockOutcome(), true
		}
		return valueOutcome(1), true

	case 5: // debug_window_set(state): returns the previous state
		args := m.popArgs(1)
		old := m.System.DebugWindow
		m.System.DebugWindow = saveArgAt(args, 0)
		return valueOutcome(old), true

	case 6: // debug_window_get
		m.popArgs(0)
		return valueOutcome(m.System.DebugWindow), true
	}
	return Outcome{}, false
}

// savepointClearSlot is the native savepoint(1000) clear request.
const savepointClearSlot int32 = 1000

// loadThumbnailCaptureSentinel makes load_thumbnail capture the screen
// instead of opening a resource.
const loadThumbnailCaptureSentinel int32 = 0x0FFF_FFFF

// saveArgAt reads popped args by position, defaulting missing ones to zero.
func saveArgAt(args []int32, i int) int32 {
	if i < len(args) {
		return args[i]
	}
	return 0
}

// saveRequestTitle builds a slot title from the current ADV line, matching
// the native save stub: name and body joined, the non-empty one alone, and
// the save_set_title text as the last fallback.
func (m *Machine) saveRequestTitle() string {
	name, body := m.Text.Name, m.Text.Body
	switch {
	case name == "" && body == "":
		return m.Save.TitleText
	case name == "":
		return body
	case body == "":
		return name
	default:
		return name + " " + body
	}
}

// placeSaveLabel writes a save-menu label into a sprite slot. The host
// rasterizes Text; the VM only owns the slot's content and position, like the
// native PalSpriteCreateText path.
func (m *Machine) placeSaveLabel(slot, x, y int32, text string) {
	if text == "" {
		return
	}
	sp := m.Sprites.slots[slot]
	if sp == nil {
		sp = &Sprite{
			ScaleX: 100, ScaleY: 100, Alpha: 255, Visible: true,
			Priority: spritePriority(slot, m.Sprites.priorityCursor),
		}
		m.Sprites.slots[slot] = sp
	}
	sp.Text = text
	sp.X, sp.Y = x, y
	sp.Visible = true
}

// formatSaveTime renders a slot timestamp (epoch seconds) like the native
// save-time label: colon or compact time depending on the mode.
func formatSaveTime(savedMS uint32, mode int32) string {
	t := time.Unix(int64(savedMS), 0)
	switch mode {
	case 1:
		return t.Format("150405")
	case 2:
		return t.Format("15:04")
	case 3:
		return t.Format("1504")
	default:
		return t.Format("15:04:05")
	}
}

// formatSaveDay renders a slot date; modes other than 0 append the weekday,
// escaped because the label is game data, not source text.
func formatSaveDay(savedMS uint32, mode int32) string {
	t := time.Unix(int64(savedMS), 0)
	date := t.Format("06/01/02")
	if mode == 0 {
		return date
	}
	week := [...]string{"\u65e5", "\u6708", "\u706b", "\u6c34", "\u6728", "\u91d1", "\u571f"}[int(t.Weekday())%7]
	return date + " (" + week + ")"
}
