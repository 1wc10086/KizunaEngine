package vm

// systemExt is the system extcall group (category 9). The reference release
// overloads this group with font and input entries; this port keeps the
// script-visible state in SystemState and leaves font rasterization to the
// host. Handled entries return (Outcome, true); anything else reports false so
// the null-handler path can pop the audited signature and continue.
func (m *Machine) systemExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // skip_set(enabled)
		enabled := textArg(m.popArgs(1), 0, 0) != 0
		if enabled && m.System.SkipGate == 0 && !m.CurrentLineRead {
			m.Messages[1] = scriptMessage{Active: true}
			return valueOutcome(1), true
		}
		m.SkipEnabled = enabled
		m.RefreshSkipState()
		return valueOutcome(1), true
	case 1: // skip_is()
		return valueOutcome(boolToI32(m.SkipEnabled)), true
	case 2: // auto_set(enabled)
		m.AutoMode = textArg(m.popArgs(1), 0, 0) != 0
		return valueOutcome(1), true
	case 3: // auto_is()
		return valueOutcome(boolToI32(m.AutoMode)), true
	case 4: // auto_set_speed(value)
		m.System.AutoSpeedPercent = clampPercent(textArg(m.popArgs(1), 0, 0))
		return valueOutcome(1), true

	case 5: // auto speed get (zero arguments)
		m.popArgs(0)
		return valueOutcome(m.System.AutoSpeedPercent), true

	case 6: // window_change_mode(mode)
		args := m.popArgs(1)
		mode := int32(0)
		if len(args) > 0 {
			mode = args[0]
		}
		if m.System.WindowMode != mode {
			m.System.WindowModeChangedMS = m.TimeMS
		}
		m.System.WindowMode = mode
		m.System.WindowRequest = windowRequestName(mode)
		return valueOutcome(1), true

	case 7: // skip type set (also the window mode cache slot)
		args := m.popArgs(1)
		mode := int32(0)
		if len(args) > 0 {
			mode = args[0]
		}
		m.System.SkipGate = mode
		m.System.WindowModeCache = mode
		return valueOutcome(1), true

	case 8: // effect_enable(enabled)
		args := m.popArgs(1)
		enabled := int32(0)
		if len(args) > 0 && args[0] != 0 {
			enabled = 1
		}
		m.System.EffectEnabled = enabled
		return valueOutcome(1), true

	case 9: // script window mode get (zero arguments)
		m.popArgs(0)
		return valueOutcome(m.System.WindowMode), true

	case 10: // skip gate get (zero arguments)
		m.popArgs(0)
		return valueOutcome(m.System.SkipGate), true

	case 11: // pop one and report success
		m.popArgs(1)
		return valueOutcome(1), true

	case 12: // input_mouse_to_mem(dst_x, dst_y)
		// Coordinates are logical window units. -1 skips a lane, matching the
		// native slider track-click handlers.
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		if args[0] >= 0 {
			m.writeMemDatWord(int(args[0]), m.Input.MouseX)
		}
		if args[1] >= 0 {
			m.writeMemDatWord(int(args[1]), m.Input.MouseY)
		}
		return valueOutcome(1), true

	case 14: // clear temp bank (zero arguments)
		m.popArgs(0)
		for i := range m.TempMem {
			m.TempMem[i] = 0
		}
		return valueOutcome(1), true

	case 17: // set_language(font_type)
		args := m.popArgs(1)
		if len(args) > 0 {
			m.Font.Type = args[0]
			m.System.Language = args[0]
		}
		return valueOutcome(1), true

	case 18: // input_key_cancel(key_mask, extended_mask)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		keyMask := uint32(args[0])
		extMask := uint32(args[1])
		m.System.InputCancelKeys = keyMask
		m.System.InputCancelExtended = extMask
		// Clearing a persistent mask cannot resurrect an edge removed
		// earlier in this frame. The next sample starts from host state.
		m.Input.suppress(keyMask, extMask)
		return valueOutcome(1), true

	case 21: // memory_stack_push (temp work bank only)
		m.popArgs(0)
		if len(m.MemoryStateStack) < 32 {
			snapshot := append([]int32(nil), m.TempMem...)
			m.MemoryStateStack = append(m.MemoryStateStack, snapshot)
		}
		return valueOutcome(1), true

	case 22: // memory_stack_pop
		m.popArgs(0)
		if n := len(m.MemoryStateStack); n > 0 {
			m.TempMem = m.MemoryStateStack[n-1]
			m.MemoryStateStack = m.MemoryStateStack[:n-1]
		}
		return valueOutcome(1), true

	case 23: // list_stack_push_point(point_id)
		args := m.popArgs(1)
		point := int32(0)
		if len(args) > 0 {
			point = args[0]
		}
		if point > 0 {
			m.ListPointStack = append(m.ListPointStack, uint32(point))
			target := uint32(point)
			m.PendingJumpPoint = &target
		}
		return valueOutcome(1), true

	case 24: // list_stack_pop_count(count_mode)
		args := m.popArgs(1)
		mode := int32(0)
		if len(args) > 0 {
			mode = args[0]
		}
		popCount := 1
		if mode > 0 {
			popCount = int(mode)
		}
		for i := 0; i < popCount && len(m.ListPointStack) > 0; i++ {
			m.ListPointStack = m.ListPointStack[:len(m.ListPointStack)-1]
		}
		return valueOutcome(1), true

	case 25: // list scratch clear (zero arguments)
		m.popArgs(0)
		m.System.Scratch = 0
		return valueOutcome(1), true

	case 26: // list scratch get (zero arguments)
		m.popArgs(0)
		return valueOutcome(m.System.Scratch), true

	case 32: // get_pull_key
		return valueOutcome(int32(m.Input.KeyPull)), true

	case 33: // get_on_key
		return valueOutcome(int32(m.Input.KeyOn)), true

	case 34: // get_push_key
		m.popArgs(0)
		return valueOutcome(int32(m.Input.KeyPush)), true

	case 35: // input_clear (zero arguments, destination preserved)
		m.popArgs(0)
		m.Input.KeyPush, m.Input.KeyOn, m.Input.KeyPull = 0, 0, 0
		m.Input.ClickPush, m.Input.CancelPush = false, false
		return continueOutcome(), true

	case 44: // set_system_path(profile)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		if a.SelectArchiveProfile == nil {
			return valueOutcome(0), true
		}
		m.System.SystemPaths = args[0]
		m.System.ArchiveProfileSelected = true
		return valueOutcome(boolInt(a.SelectArchiveProfile(int(args[0])) == nil)), true

	case 51: // scene_skip(arg)
		m.popArgs(1)
		m.System.SceneSkip = true
		m.RefreshSkipState()
		return valueOutcome(1), true

	case 52: // cancel_scene_skip (zero arguments)
		m.popArgs(0)
		m.System.SceneSkip = false
		m.RefreshSkipState()
		return valueOutcome(1), true

	case 53: // list_stack_get_count (zero arguments)
		m.popArgs(0)
		return valueOutcome(int32(len(m.ListPointStack))), true

	case 54: // get_async_key(virtual_key)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		return valueOutcome(boolInt((m.Input.KeyOn|m.Input.KeyPush)&InputKeyBit(uint32(args[0])) != 0)), true

	case 57: // history navigation target
		args := m.popArgs(1)
		if len(args) > 0 {
			m.System.HistoryTarget = args[0]
		}
		return valueOutcome(1), true

	case 60: // set_language(field) for the multilingual FHD text pool
		args := m.popArgs(1)
		if len(args) > 0 && args[0] != 0 {
			// Field 1 is simplified Chinese, 2 traditional; 0 keeps the
			// host-configured language, matching the boot default.
			if field := args[0]; field == 1 || field == 2 {
				m.TextLang = int(field)
			}
		}
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 63: // host active query (zero arguments)
		m.popArgs(0)
		if m.HostActive {
			return valueOutcome(1), true
		}
		return valueOutcome(0), true
	}
	return m.dispatchFontExt(index, a)
}

// windowRequestName maps a PAL window mode onto the request string the
// session forwards to the host. Unknown modes leave no request behind.
func windowRequestName(mode int32) string {
	switch mode {
	case 0:
		return "windowed"
	case 1:
		return "fullscreen"
	case 2:
		return "quit"
	default:
		return ""
	}
}

// randomExt is the category 20 random group. Only the two-argument range call
// is recovered; it mirrors PalRandomEx with the lo/hi order normalized.
func (m *Machine) randomExt(index uint16) Outcome {
	if index != 0 {
		return skipOutcome()
	}
	args := m.popArgs(2)
	if len(args) < 2 {
		return blockOutcome()
	}
	return valueOutcome(m.Random.RandomRange(args[0], args[1]))
}
