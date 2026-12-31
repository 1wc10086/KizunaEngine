package vm

// buttonExt ports the button extcall groups: category 8 (PAL button groups
// and entries) and category 12 indices 0..2 (the system shortcut buttons).
//
// buttons.go owns the button table, the press latch and the per-group push
// queue, and the session drives Press/Release from pointer input. This file
// only fills in the script-side state those lanes read or mutate.
func (m *Machine) buttonExt(category, index uint16, a *Assets) (Outcome, bool) {
	m.expireButtonLocks()
	switch category {
	case 8:
		return m.buttonGroupExt(index, a)
	case 12:
		return m.systemButtonExt(index)
	}
	return Outcome{}, false
}

// buttonGroupExt is the category 8 switch. Index numbers match the native
// table so a handler can be checked against softpal-rs by grep.
func (m *Machine) buttonGroupExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // btn_init(group, normal_image, hover_image)
		return m.buttonInit(), true
	case 1: // btn_uninit(group)
		return m.buttonUninit(), true
	case 3: // btn_set(group, index, name, callback, hover_in, hover_out, flag)
		return m.buttonSet(a), true
	case 4: // btn_hide(group, index)
		return m.buttonViewCtrl(false), true
	case 5: // btn_show(group, index)
		return m.buttonViewCtrl(true), true
	case 6: // btn_set_pos(group, index, x, y)
		return m.buttonSetPos(), true
	case 7: // btn_set_rect(group, index, width, height, offset_x, offset_y)
		return m.buttonSetRect(), true
	case 8: // btn_release(group, index)
		return m.buttonRelease(), true
	case 9: // btn_slider_get(group, index, limit, axis, snap)
		return m.buttonSliderGet(), true
	case 10: // btn_slider_set(group, index, travel, axis, value)
		return m.buttonSliderSet(), true
	case 11: // btn_slider_begin(group, index)
		return m.buttonSliderBegin(), true
	case 12: // btn_on_check(group, index)
		return m.buttonOnCheck(), true
	case 13: // btn_set_toggle(group, index, toggle)
		return m.buttonSetToggle(), true
	case 14: // btn_get_pos(group, index, x_slot, y_slot)
		return m.buttonGetPos(), true
	case 15: // btn_enable(group, index, enabled)
		return m.buttonEnable(), true
	case 16: // btn_set_alpha_0x(group, index, alpha)
		return m.buttonSetAlpha(), true
	case 17: // btn_get_push(group)
		return m.buttonGetPush(), true
	case 18: // btn_expansion(mode, index, state)
		return m.buttonExpansion(), true
	case 19: // btn_lock(group, duration_ms)
		return m.buttonLock(), true
	case 20: // btn_unlock(group)
		return m.buttonUnlock(), true
	case 21: // btn_set_anim(group, index, anim, play_flag)
		return m.buttonSetAnim(a), true
	case 22: // btn_set_hit(group, index)
		return m.buttonSetHit(), true
	case 23: // btn_get_onmouse(group)
		return m.buttonGetOnmouse(), true
	case 24: // btn_anim_clear(group, index)
		args := m.popArgs(2)
		if len(args) == 2 {
			for _, btn := range m.matchingButtons(args[0], args[1]) {
				commitButtonMotion(btn, btn.Motion.sample(m.TimeMS))
				btn.Motion = spriteMotion{}
			}
		}
		return continueOutcome(), true
	case 25: // btn_get_offmouse(group)
		return m.buttonGetOffmouse(), true
	case 26: // btn_onmouse_clear(group)
		return m.buttonOnmouseClear(), true
	case 29: // btn_set_state(group, index, ctrl, state)
		return m.buttonSetState(), true
	case 36: // btn_mode(mode)
		return m.buttonMode(), true
	case 37: // btn_get_alpha_0x(group, index)
		return m.buttonGetAlpha(), true
	case 38: // btn_get_reaction(group, index), registered profile
		if m.Registered {
			return m.buttonGetReaction(), true
		}
	case 39: // btn_get_toggle(group, index), registered profile
		if m.Registered {
			return m.buttonGetToggle(), true
		}
	case 40: // btn_get_info(group, index, base), registered profile
		if m.Registered {
			return m.buttonGetInfo(), true
		}
	case 41: // btn_register_frame: table-driven constructor
		return m.buttonRegisterFrame(a), true
	case 42, 43, 45, 47:
		if m.Registered {
			return m.registeredButtonExt(index), true
		}
	case 44: // is button group locked, registered profile
		if m.Registered {
			return m.buttonGroupLockedQuery(), true
		}
	case 46: // is a button reaction pending, registered profile
		if m.Registered {
			return m.buttonReactionPending(), true
		}
	case 48: // button status flags, registered profile
		if m.Registered {
			return m.buttonStatusFlags(), true
		}
	case 49, 51, 55, 56:
		// Audited no-op coordinates: consume the two arguments and report 1.
		m.popArgs(2)
		return valueOutcome(1), true
	case 52, 57, 58:
		// Audited query stubs: consume one argument and report 0.
		m.popArgs(1)
		return valueOutcome(0), true
	}
	return Outcome{}, false
}

type buttonAuxTable struct {
	groups map[int32]*buttonGroupRecord
	system map[int32]*systemButtonEntry
}

// buttonGroupRecord mirrors the native GameButtonGroup.
type buttonGroupRecord struct {
	NormalImage   int32
	HoverImage    int32
	OnmouseIndex  int32
	OffmouseIndex int32
	RawToggle     int32
	SliderEnded   bool
	Locked        bool
	LockStartMS   uint32
	LockDuration  uint32
	AdvVoice      int32 // -1 when unset
}

// systemButtonEntry mirrors the category-12 shortcut slot.
type systemButtonEntry struct {
	Image   int32
	State   int32
	Enabled bool
}

func (m *Machine) buttonAuxTable() *buttonAuxTable {
	if m.Buttons.aux == nil {
		m.Buttons.aux = &buttonAuxTable{
			groups: make(map[int32]*buttonGroupRecord),
			system: make(map[int32]*systemButtonEntry),
		}
	}
	return m.Buttons.aux
}

func (m *Machine) buttonAuxTableExisting() *buttonAuxTable { return m.Buttons.aux }

func (m *Machine) pruneButtonAux() {
	if table := m.Buttons.aux; table != nil && len(table.groups) == 0 && len(table.system) == 0 {
		m.Buttons.aux = nil
	}
}

func (m *Machine) buttonGroupState(group int32) *buttonGroupRecord {
	table := m.buttonAuxTable()
	if state := table.groups[group]; state != nil {
		return state
	}
	state := &buttonGroupRecord{AdvVoice: -1}
	table.groups[group] = state
	return state
}

func (m *Machine) lookupButtonGroup(group int32) *buttonGroupRecord {
	table := m.buttonAuxTableExisting()
	if table == nil {
		return nil
	}
	return table.groups[group]
}

func (m *Machine) dropButtonGroups(group int32) {
	table := m.buttonAuxTableExisting()
	if table == nil {
		return
	}
	if group < 0 {
		table.groups = make(map[int32]*buttonGroupRecord)
	} else {
		delete(table.groups, group)
	}
	m.pruneButtonAux()
}

// allButtonGroupIDs is the set of groups the native group table knows: every
// group with a record plus every group owning a button entry.
func (m *Machine) allButtonGroupIDs() []int32 {
	seen := make(map[int32]bool)
	table := m.buttonAuxTableExisting()
	if table != nil {
		for group := range table.groups {
			seen[group] = true
		}
	}
	for _, btn := range m.Buttons.All() {
		seen[btn.Group] = true
	}
	ids := make([]int32, 0, len(seen))
	for group := range seen {
		ids = append(ids, group)
	}
	return ids
}

func (m *Machine) systemButton(slot int32) *systemButtonEntry {
	table := m.buttonAuxTable()
	if entry := table.system[slot]; entry != nil {
		return entry
	}
	entry := &systemButtonEntry{}
	table.system[slot] = entry
	return entry
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

func buttonMatches(btn *Button, group, index int32) bool {
	return (group < 0 || btn.Group == group) && (index < 0 || btn.Index == index)
}

// matchingButtons collects the live entries selected by group/index; -1 is
// the native wildcard.
func (m *Machine) matchingButtons(group, index int32) []*Button {
	var out []*Button
	for _, btn := range m.Buttons.All() {
		if buttonMatches(btn, group, index) {
			out = append(out, btn)
		}
	}
	return out
}

// writeButtonTempAbsolute writes the temp work bank at an absolute index,
// growing it like the native flat region when a frame addresses past the
// default. The button subsystem owns this helper because file_ext.go has its
// own copy with file-specific bounds.
func (m *Machine) writeButtonTempAbsolute(index, value int32) {
	if index < 0 {
		return
	}
	if int(index) >= len(m.TempMem) {
		grown := make([]int32, index+1)
		copy(grown, m.TempMem)
		m.TempMem = grown
	}
	m.TempMem[index] = value
}

func boolWord(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

func clampButtonOffset(v, lo, hi int64) int32 {
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	return int32(v)
}

// clearButtonEntries removes matching entries, clears their queued pushes and
// drops the press latch when it pointed at a removed entry.
func (m *Machine) clearButtonEntries(group, index int32) {
	for _, btn := range m.Buttons.All() {
		if !buttonMatches(btn, group, index) {
			continue
		}
		if m.Buttons.pressed == btn {
			m.Buttons.pressed = nil
		}
		m.Buttons.Remove(btn.Group, btn.Index)
	}
	if group < 0 {
		m.Buttons.pushQueue = make(map[int32][]int32)
	} else {
		delete(m.Buttons.pushQueue, group)
	}
}

// expireButtonLocks ports the per-frame lock timeout check.
func (m *Machine) expireButtonLocks() {
	table := m.buttonAuxTableExisting()
	if table == nil {
		return
	}
	for group, state := range table.groups {
		if !state.Locked || state.LockDuration == 0 {
			continue
		}
		if m.TimeMS-state.LockStartMS < state.LockDuration {
			continue
		}
		state.Locked = false
		for _, btn := range m.matchingButtons(group, -1) {
			btn.Locked = false
		}
	}
}

// ---------------------------------------------------------------------------
// Category 8 handlers
// ---------------------------------------------------------------------------

// buttonInit ports sub_40FC60: it registers a group with its two palette image
// ids. The native call returns nothing; an existing group is left untouched.
func (m *Machine) buttonInit() Outcome {
	args := m.popArgs(3)
	if len(args) < 3 {
		return blockOutcome()
	}
	group := args[0]
	if m.lookupButtonGroup(group) != nil {
		return continueOutcome()
	}
	state := m.buttonGroupState(group)
	state.NormalImage = args[1]
	state.HoverImage = args[2]
	delete(m.Buttons.pushQueue, group)
	return continueOutcome()
}

// buttonUninit releases every entry of a group (-1 means all groups).
func (m *Machine) buttonUninit() Outcome {
	args := m.popArgs(1)
	group := int32(-1)
	if len(args) > 0 {
		group = args[0]
	}
	m.clearButtonEntries(group, -1)
	m.dropButtonGroups(group)
	return valueOutcome(1)
}

// buttonSet binds hit-testing to the same cell the renderer displays.
func (m *Machine) buttonSet(a *Assets) Outcome {
	args := m.popArgs(7)
	if len(args) < 7 {
		return blockOutcome()
	}
	name, ok := m.resolveResourceString(args[2], a)
	if !ok {
		return valueOutcome(0)
	}
	return m.createButtonFromName(args, name, a)
}

func (m *Machine) createButtonFromName(args []int32, name string, a *Assets) Outcome {
	if name == "" {
		return valueOutcome(1)
	}
	group, index := args[0], args[1]
	callback := int32(0)
	if args[3] > 0 {
		callback = args[3]
	}
	// Native checks the group table without creating a record, so a later
	// btn_init still owns the group images.
	locked := false
	if state := m.lookupButtonGroup(group); state != nil {
		locked = state.Locked
	}
	var layout ImageLayout
	solidColor, solid := solidColorARGB(name)
	if solid {
		layout = ImageLayout{Width: 288, Height: 96, CellWidth: 288, CellHeight: 96}
	} else if a.ImageLayout != nil {
		var ok bool
		layout, ok = a.ImageLayout(name)
		if !ok && !isAnimationName(name) {
			m.Buttons.Remove(group, index)
			return valueOutcome(0)
		}
		if !ok {
			layout = ImageLayout{CellWidth: 288, CellHeight: 96}
		}
	}
	btn := &Button{
		Group:      group,
		Index:      index,
		X: layout.OffsetX, Y: layout.OffsetY,
		Width: layout.CellWidth, Height: layout.CellHeight,
		Priority: spritePriority(index, m.Sprites.priorityCursor) + 133,
		Flags: uint32(args[6]), Solid: solid, Color: solidColor,
		Asset:      name,
		Generation: m.nextDrawable(),
		VisualScale: 100,
		Visible:    true,
		Enabled:    true,
		Locked:     locked,
		Alpha:      255,
		GosubPoint: callback,
		HoverEnter: args[4], HoverLeave: args[5],
	}
	if isAnimationName(name) {
		if motion, ok := m.openAnimation(name, a); ok {
			m.bindButtonMotion(btn, motion)
		}
		// Animation-only entries still provide a transparent PAL hit surface.
		btn.TextureWidth, btn.TextureHeight = 288, 96
		btn.Width, btn.Height = 288, 96
		btn.Surface = make([]byte, 288*96*4)
	}
	m.Buttons.Register(btn)
	return valueOutcome(1)
}

// buttonViewCtrl ports btn_hide/btn_show (sub_40F290/sub_40F1B0).
func (m *Machine) buttonViewCtrl(visible bool) Outcome {
	args := m.popArgs(2)
	group, index := int32(-1), int32(-1)
	if len(args) > 0 {
		group = args[0]
	}
	if len(args) > 1 {
		index = args[1]
	}
	for _, btn := range m.matchingButtons(group, index) {
		btn.Visible = visible
	}
	return valueOutcome(1)
}

func (m *Machine) buttonSetPos() Outcome {
	args := m.popArgs(4)
	if len(args) < 4 {
		return blockOutcome()
	}
	for _, btn := range m.matchingButtons(args[0], args[1]) {
		if rect := btn.HitRect; rect != nil {
			rect[0] += args[2] - btn.X
			rect[1] += args[3] - btn.Y
		}
		btn.X, btn.Y = args[2], args[3]
	}
	return valueOutcome(1)
}

// buttonSetRect applies the native source rect and offset rect. The Go entry
// has no decoded surface, so the offset is folded into the hit rectangle: the
// hit area is the cell placed at position + offset.
func (m *Machine) buttonSetRect() Outcome {
	args := m.popArgs(6)
	if len(args) < 6 {
		return blockOutcome()
	}
	for _, btn := range m.matchingButtons(args[0], args[1]) {
		btn.Width, btn.Height = args[2], args[3]
		rect := [4]int32{btn.X + args[4], btn.Y + args[5], args[2], args[3]}
		btn.HitRect = &rect
	}
	return continueOutcome()
}

// buttonRelease drops matching entries and their queued pushes.
func (m *Machine) buttonRelease() Outcome {
	args := m.popArgs(2)
	group, index := int32(-1), int32(-1)
	if len(args) > 0 {
		group = args[0]
	}
	if len(args) > 1 {
		index = args[1]
	}
	m.clearButtonEntries(group, index)
	return valueOutcome(1)
}

// buttonSliderGet ports the slider query. The registered profile uses the
// native arithmetic on the entry's base position and cell size; the legacy
// profile rounds to hundred-steps. The returned value is the clamped offset
// before any snap.
func (m *Machine) buttonSliderGet() Outcome {
	args := m.popArgs(5)
	if len(args) != 5 {
		return blockOutcome()
	}
	group, index, limit, axis, snap := args[0], args[1], args[2], args[3], args[4]
	if axis < 0 || axis > 1 {
		return continueOutcome()
	}
	btn := m.Buttons.Get(group, index)
	if btn == nil {
		return continueOutcome()
	}
	mouse := m.Input.MouseX
	base := btn.X
	cell := btn.Width
	if axis == 1 {
		mouse = m.Input.MouseY
		base = btn.Y
		cell = btn.Height
	}
	if m.Registered {
		raw := mouse - base - cell/2
		result := limit
		if raw <= limit {
			result = raw
			if result < 0 {
				result = 0
			}
		}
		stored := result
		if snap != 0 && axis == 1 {
			top := limit
			if top < 100 {
				top = 100
			}
			step := top / 100
			if remainder := stored % step; stored != top && remainder != 0 {
				stored += remainder
			}
		}
		btn.SliderOffset = stored
		return valueOutcome(result)
	}
	maxOffset := limit
	if maxOffset < 0 {
		maxOffset = 0
	}
	offset := mouse - base - cell/2
	if offset < 0 {
		offset = 0
	}
	if offset > maxOffset {
		offset = maxOffset
	}
	if snap != 0 && maxOffset >= 100 && offset != 0 && offset != maxOffset {
		percent := (int64(offset)*100 + int64(maxOffset)/2) / int64(maxOffset)
		offset = int32(percent * int64(maxOffset) / 100)
	}
	btn.SliderOffset = offset
	return valueOutcome(offset)
}

// buttonSliderSet stores the knob offset for a logical slider value. The
// registered profile keeps the wrapping native product; the legacy profile
// clamps to the travel.
func (m *Machine) buttonSliderSet() Outcome {
	args := m.popArgs(5)
	if len(args) < 5 {
		return blockOutcome()
	}
	group, index, travel, _, value := args[0], args[1], args[2], args[3], args[4]
	var offset int32
	if m.Registered {
		// Native 0x40EC60 multiplies in 32 bits without clamping.
		offset = value * travel / 100
	} else {
		if travel < 0 {
			travel = 0
		}
		offset = clampButtonOffset(int64(travel)*int64(value)/100, 0, int64(travel))
	}
	for _, btn := range m.matchingButtons(group, index) {
		btn.SliderOffset = offset
	}
	return valueOutcome(1)
}

// buttonSliderBegin arms the drag loop. The input layer carries no key-pull
// mask in this port, so the held press latch is the ended test.
func (m *Machine) buttonSliderBegin() Outcome {
	args := m.popArgs(2)
	if len(args) != 2 {
		return blockOutcome()
	}
	state := m.buttonGroupState(args[0])
	state.SliderEnded = m.Buttons.pressed == nil
	return continueOutcome()
}

// buttonOnCheck keeps a script drag loop alive. The session latches a press
// into ButtonSystem.pressed and a completed click into the per-group push
// queue; the first value survives until the pointer leaves, the queued push
// is consumed once so the loop terminates after the release edge.
func (m *Machine) buttonOnCheck() Outcome {
	args := m.popArgs(2)
	if len(args) != 2 {
		return blockOutcome()
	}
	group, index := args[0], args[1]
	state := m.buttonGroupState(group)
	if pressed := m.Buttons.pressed; pressed != nil && buttonMatches(pressed, group, index) {
		state.SliderEnded = false
		return valueOutcome(pressed.Index)
	}
	if queue := m.Buttons.pushQueue[group]; len(queue) > 0 {
		value := queue[0]
		m.Buttons.pushQueue[group] = queue[1:]
		state.SliderEnded = false
		return valueOutcome(value)
	}
	state.SliderEnded = true
	return valueOutcome(-1)
}

// buttonSetToggle stores the selection state. The reference multiplies it by
// three to select a sprite cell row; the Go entry keeps the raw toggle and the
// session owns cell selection.
func (m *Machine) buttonSetToggle() Outcome {
	args := m.popArgs(3)
	if len(args) < 3 {
		return blockOutcome()
	}
	group, index, toggle := args[0], args[1], args[2]
	if m.Buttons.Get(group, index) != nil {
		m.buttonGroupState(group).RawToggle = toggle
	}
	for _, btn := range m.matchingButtons(group, index) {
		btn.Toggle = toggle
	}
	return valueOutcome(1)
}

// buttonGetPos writes the entry position into two caller-chosen temp slots.
func (m *Machine) buttonGetPos() Outcome {
	args := m.popArgs(4)
	if len(args) < 4 {
		return blockOutcome()
	}
	btn := m.Buttons.Get(args[0], args[1])
	if btn == nil {
		return valueOutcome(0)
	}
	m.writeButtonTempAbsolute(args[2], btn.X)
	m.writeButtonTempAbsolute(args[3], btn.Y)
	return valueOutcome(1)
}

func (m *Machine) buttonEnable() Outcome {
	args := m.popArgs(3)
	if len(args) < 3 {
		return blockOutcome()
	}
	for _, btn := range m.matchingButtons(args[0], args[1]) {
		btn.Enabled = args[2] != 0
	}
	return continueOutcome()
}

func (m *Machine) buttonSetAlpha() Outcome {
	args := m.popArgs(3)
	if len(args) < 3 {
		return blockOutcome()
	}
	alpha := uint8(args[2])
	for _, btn := range m.matchingButtons(args[0], args[1]) {
		btn.Alpha = alpha
	}
	return valueOutcome(1)
}

// buttonGetPush reads the completed-callback latch without consuming it.
func (m *Machine) buttonGetPush() Outcome {
	args := m.popArgs(1)
	if len(args) < 1 {
		return blockOutcome()
	}
	group := args[0]
	if group < 0 {
		return valueOutcome(0)
	}
	if queue := m.Buttons.pushQueue[group]; len(queue) > 0 {
		return valueOutcome(queue[0])
	}
	return valueOutcome(0)
}

// buttonExpansion handles the ADV voice binding and the menu toggle rows.
func (m *Machine) buttonExpansion() Outcome {
	args := m.popArgs(3)
	if len(args) < 3 {
		return blockOutcome()
	}
	mode, index, state := args[0], args[1], args[2]
	switch {
	case state == 2:
		// Registers the group control ADV updates when a voiced line runs.
		m.buttonGroupState(mode).AdvVoice = index
		m.Text.Dirty = true
	case mode == 0 && ((index == 0 && state == 1) || (index == 1 && state == 3)):
		for _, btn := range m.matchingButtons(0, index) {
			btn.Toggle = state
		}
	}
	return valueOutcome(1)
}

func (m *Machine) lockButtonGroup(group int32, duration int32) {
	if group < 0 {
		for _, id := range m.allButtonGroupIDs() {
			state := m.buttonGroupState(id)
			state.Locked = true
			state.LockStartMS = m.TimeMS
			state.LockDuration = uint32(duration)
		}
	} else if state := m.lookupButtonGroup(group); state != nil {
		// Native iterates the existing group table; locking an unknown group
		// only affects matching entries.
		state.Locked = true
		state.LockStartMS = m.TimeMS
		state.LockDuration = uint32(duration)
	}
	for _, btn := range m.matchingButtons(group, -1) {
		btn.Locked = true
	}
}

// buttonLock ports sub_40E0C0. Duration zero means locked until btn_unlock.
func (m *Machine) buttonLock() Outcome {
	args := m.popArgs(2)
	group := int32(-1)
	duration := int32(0)
	if len(args) > 0 {
		group = args[0]
	}
	if len(args) > 1 {
		duration = args[1]
	}
	m.lockButtonGroup(group, duration)
	return valueOutcome(1)
}

// buttonUnlock ports sub_40E040.
func (m *Machine) buttonUnlock() Outcome {
	args := m.popArgs(1)
	group := int32(-1)
	if len(args) > 0 {
		group = args[0]
	}
	ids := []int32{group}
	if group < 0 {
		ids = m.allButtonGroupIDs()
	}
	for _, id := range ids {
		if state := m.lookupButtonGroup(id); state != nil {
			state.Locked = false
		}
	}
	for _, btn := range m.matchingButtons(group, -1) {
		btn.Locked = false
	}
	return valueOutcome(1)
}

// buttonSetAnim applies a named ANI to each matching legacy button.
func (m *Machine) buttonSetAnim(a *Assets) Outcome {
	args := m.popArgs(4)
	if len(args) < 4 {
		return blockOutcome()
	}
	buttons := m.matchingButtons(args[0], args[1])
	if len(buttons) == 0 {
		// Native returns success without touching resources when the entry is
		// absent.
		return valueOutcome(1)
	}
	name, resolved := m.resolveResourceString(args[2], a)
	if !resolved || a.OpenResource == nil {
		for _, btn := range buttons {
			btn.Toggle = args[3]
		}
	} else if motion, ok := m.openAnimation(name, a); ok {
		for _, btn := range buttons {
			m.bindButtonMotion(btn, motion)
		}
	}
	return valueOutcome(1)
}

// buttonSetHit starts a synthetic reaction: queue the entry push and its
// callback so a later poll sees a completed click.
func (m *Machine) buttonSetHit() Outcome {
	args := m.popArgs(2)
	group, index := int32(-1), int32(-1)
	if len(args) > 0 {
		group = args[0]
	}
	if len(args) > 1 {
		index = args[1]
	}
	if btn := m.Buttons.Get(group, index); btn != nil {
		m.Buttons.pushQueue[group] = append(m.Buttons.pushQueue[group], index)
		if btn.GosubPoint > 0 {
			m.PendingGosubPoints = append(m.PendingGosubPoints, uint32(btn.GosubPoint))
		}
	}
	return continueOutcome()
}

func (m *Machine) buttonGetOnmouse() Outcome {
	args := m.popArgs(1)
	if len(args) < 1 {
		return blockOutcome()
	}
	state := m.lookupButtonGroup(args[0])
	if state == nil {
		return valueOutcome(0)
	}
	return valueOutcome(state.OnmouseIndex)
}

func (m *Machine) buttonGetOffmouse() Outcome {
	args := m.popArgs(1)
	if len(args) < 1 {
		return blockOutcome()
	}
	state := m.lookupButtonGroup(args[0])
	if state == nil {
		return valueOutcome(0)
	}
	return valueOutcome(state.OffmouseIndex)
}

// buttonOnmouseClear leaves the hovered entry: the hover index becomes the
// new offmouse index, matching leave_button_hover.
func (m *Machine) buttonOnmouseClear() Outcome {
	args := m.popArgs(1)
	if len(args) < 1 {
		return blockOutcome()
	}
	if state := m.lookupButtonGroup(args[0]); state != nil {
		state.OffmouseIndex = state.OnmouseIndex
		state.OnmouseIndex = 0
	}
	return continueOutcome()
}

func (m *Machine) buttonSetState() Outcome {
	args := m.popArgs(4)
	if len(args) < 4 {
		return blockOutcome()
	}
	for _, btn := range m.matchingButtons(args[0], args[1]) {
		btn.Enabled = args[2] != 0
		btn.Toggle = args[3]
	}
	return valueOutcome(1)
}

// buttonMode ports Block+616: react on release instead of press.
func (m *Machine) buttonMode() Outcome {
	args := m.popArgs(1)
	mode := int32(0)
	if len(args) > 0 {
		mode = args[0]
	}
	m.Buttons.releaseMode = mode != 0
	return valueOutcome(1)
}

func (m *Machine) buttonGetAlpha() Outcome {
	args := m.popArgs(2)
	if len(args) < 2 {
		return blockOutcome()
	}
	btn := m.Buttons.Get(args[0], args[1])
	if btn == nil {
		return valueOutcome(0)
	}
	return valueOutcome(int32(btn.Alpha))
}

// buttonRegisterFrame ports index 41: keep the seven btn_set fields from a
// thirteen-value table record and re-dispatch through btn_set.
func (m *Machine) buttonRegisterFrame(a *Assets) Outcome {
	args := m.popArgs(13)
	if len(args) < 13 {
		return valueOutcome(0)
	}
	m.Stack = append(m.Stack, args[6], args[5], args[4], args[3], args[2], args[1], args[0])
	return m.buttonSet(a)
}

// buttonGetReaction answers whether a completed reaction is pending. The push
// is consumed like take_button_reaction.
func (m *Machine) buttonGetReaction() Outcome {
	args := m.popArgs(2)
	if len(args) != 2 {
		return blockOutcome()
	}
	group, index := args[0], args[1]
	if group < 0 || group >= 16 || index < 0 || index >= 128 {
		return yieldOutcome(0)
	}
	if m.Buttons.Get(group, index) == nil {
		return valueOutcome(0)
	}
	if queue := m.Buttons.pushQueue[group]; len(queue) > 0 {
		m.Buttons.pushQueue[group] = queue[1:]
		return valueOutcome(1)
	}
	return valueOutcome(0)
}

func (m *Machine) buttonGetToggle() Outcome {
	args := m.popArgs(2)
	if len(args) < 2 {
		return blockOutcome()
	}
	group, index := args[0], args[1]
	if group < 0 || group >= 16 || index < 0 || index >= 128 {
		return valueOutcome(0)
	}
	if m.Buttons.Get(group, index) == nil {
		return valueOutcome(0)
	}
	state := m.lookupButtonGroup(group)
	if state == nil {
		return valueOutcome(0)
	}
	return valueOutcome(state.RawToggle)
}

// buttonGetInfo writes six geometry words (position, cell, texture) into the
// temp bank. The VM has no decoded texture, so the texture size repeats the
// cell size.
func (m *Machine) buttonGetInfo() Outcome {
	args := m.popArgs(3)
	if len(args) != 3 {
		return blockOutcome()
	}
	group, index, base := args[0], args[1], args[2]
	if group < 0 || group >= 16 || index < 0 || index >= 128 {
		return valueOutcome(0)
	}
	btn := m.Buttons.Get(group, index)
	if btn == nil {
		return continueOutcome()
	}
	if uint32(base) > 120 {
		return valueOutcome(0)
	}
	words := [6]int32{btn.X, btn.Y, btn.Width, btn.Height, btn.Width, btn.Height}
	for offset, value := range words {
		m.writeButtonTempAbsolute(base+int32(offset), value)
	}
	return valueOutcome(1)
}

// buttonGroupLockedQuery ports extension 44: a bad group yields -1, otherwise
// the group lock flag.
func (m *Machine) buttonGroupLockedQuery() Outcome {
	args := m.popArgs(1)
	if len(args) < 1 {
		return blockOutcome()
	}
	group := args[0]
	if uint32(group) >= 16 {
		return valueOutcome(-1)
	}
	state := m.lookupButtonGroup(group)
	return valueOutcome(boolWord(state != nil && state.Locked))
}

// buttonReactionPending ports extension 46: is a completed reaction queued?
func (m *Machine) buttonReactionPending() Outcome {
	args := m.popArgs(1)
	if len(args) < 1 {
		return blockOutcome()
	}
	group := args[0]
	if group != -1 && uint32(group) >= 16 {
		return yieldOutcome(0)
	}
	for id, queue := range m.Buttons.pushQueue {
		if (group == -1 || id == group) && id >= 0 && id < 16 && len(queue) > 0 && m.lookupButtonGroup(id) != nil {
			return valueOutcome(1)
		}
	}
	return valueOutcome(0)
}

// buttonStatusFlags ports extension 48: bit 0 blocked input,
// bit 1 missing group, bit 2 locked group, bit 3 disabled entry, bit 4 missing
// entry.
func (m *Machine) buttonStatusFlags() Outcome {
	args := m.popArgs(2)
	if len(args) < 2 {
		return blockOutcome()
	}
	group, index := args[0], args[1]
	if uint32(group) >= 16 || uint32(index) >= 128 {
		return valueOutcome(-1)
	}
	btn := m.Buttons.Get(group, index)
	status := boolWord(m.buttonInputBlocked())
	if state := m.lookupButtonGroup(group); state == nil {
		status |= 1 << 1
	} else if state.Locked {
		status |= 1 << 2
	}
	if btn != nil && !btn.Enabled {
		status |= 1 << 3
	}
	if btn == nil {
		status |= 1 << 4
	}
	return valueOutcome(status)
}

// ---------------------------------------------------------------------------
// Category 12: system shortcut buttons
// ---------------------------------------------------------------------------

func (m *Machine) systemButtonExt(index uint16) (Outcome, bool) {
	switch index {
	case 0: // system_btn_set(slot, image, state)
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		entry := m.systemButton(args[0])
		entry.Image = args[1]
		entry.State = args[2]
		entry.Enabled = true
		return valueOutcome(1), true
	case 1: // system_btn_release(slot)
		args := m.popArgs(1)
		slot := int32(0xFFFF)
		if len(args) > 0 {
			slot = args[0]
		}
		if table := m.buttonAuxTableExisting(); table != nil {
			if slot == 0xFFFF {
				table.system = make(map[int32]*systemButtonEntry)
			} else {
				delete(table.system, slot)
			}
			m.pruneButtonAux()
		}
		return valueOutcome(1), true
	case 2: // system_btn_enable(slot, enabled)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		slot, enabled := args[0], args[1] != 0
		if slot == 0xFFFF {
			table := m.buttonAuxTable()
			for _, entry := range table.system {
				entry.Enabled = enabled
			}
		} else {
			m.systemButton(slot).Enabled = enabled
		}
		return valueOutcome(1), true
	}
	return Outcome{}, false
}
