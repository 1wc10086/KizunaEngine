package vm

const (
	KeyEscape    uint32 = 1 << 0
	KeySpace     uint32 = 1 << 1
	KeyReturn    uint32 = 1 << 2
	KeyUp        uint32 = 1 << 7
	KeyDown      uint32 = 1 << 8
	KeyMouseLeft uint32 = 1 << 23
	KeyMouseRight uint32 = 1 << 24
)

var virtualKeys = map[uint32]uint32{
	0x1B: KeyEscape, 0x20: KeySpace, 0x0D: KeyReturn,
	0x11: 1 << 3, 0x10: 1 << 4, 0x12: 1 << 5, 0x09: 1 << 6,
	0x26: KeyUp, 0x28: KeyDown, 0x25: 1 << 9, 0x27: 1 << 10,
	0x01: KeyMouseLeft, 0x02: KeyMouseRight, 0x04: 1 << 25,
	0x59: 1 << 26, 0x4E: 1 << 27, 0x5A: 1 << 28, 0x58: 1 << 29,
}

// InputKeyBit converts the Kizuna host's Win32 virtual key code into
// PAL's GetKeyPush/On/Pull bit order.
func InputKeyBit(vk uint32) uint32 {
	if vk >= 0x70 && vk <= 0x7B {
		return 1 << (vk - 0x70 + 11)
	}
	return virtualKeys[vk]
}

func (in *Input) suppress(keys, extended uint32) {
	in.KeyPush &^= keys
	in.KeyOn &^= keys
	in.KeyPull &^= keys
	if keys&KeyMouseLeft != 0 {
		in.ClickPush = false
	}
	if keys&KeyMouseRight != 0 {
		in.CancelPush = false
	}
	if extended&0x10 != 0 {
		in.Wheel = 0
	}
}

// PollSystemButtons walks the Game.exe shortcut slots in their native order.
// A matching slot always ends the scan, even if its callback is empty.
func (m *Machine) PollSystemButtons(releaseMode bool, pointerCaptured bool) {
	aux := m.Buttons.aux
	if aux == nil || len(aux.system) == 0 || len(m.PendingGosubPoints) != 0 || m.ButtonInputSuppressed() {
		return
	}
	held := m.Input.KeyOn
	if m.Registered {
		held &^= 0x780
	}
	if held != 0 || (m.ShortcutGateSet && m.TimeMS-m.ShortcutGateMS < 50) {
		return
	}
	for slot := int32(0); slot < 32; slot++ {
		entry := aux.system[slot]
		if entry == nil || !entry.Enabled {
			continue
		}
		pressed := m.Input.KeyPush
		if releaseMode && (slot == 0 || slot == 3) {
			pressed = m.Input.KeyPull
		}
		match := false
		switch {
		case slot == 0:
			match = pressed&KeyMouseRight != 0
		case slot == 1:
			match = m.Input.Wheel < 0
		case slot == 2:
			match = m.Input.Wheel > 0
		case slot == 3:
			match = !pointerCaptured && pressed&KeyMouseLeft != 0
		case slot >= 4 && slot <= 15:
			match = pressed&(1<<(slot+7)) != 0
		case slot == 16:
			match = pressed&KeyEscape != 0
		case slot >= 17 && slot <= 20:
			match = pressed&(1<<(slot-10)) != 0
		case slot >= 21:
			match = true
		}
		if !match {
			continue
		}
		if entry.Image > 0 {
			m.PendingGosubPoints = append(m.PendingGosubPoints, uint32(entry.Image))
			m.ShortcutGateSet, m.ShortcutGateMS = m.SkipState == 0, m.TimeMS
			m.Input.KeyPush = 0
			m.Input.ClickPush, m.Input.CancelPush = false, false
		}
		return
	}
}

// History and scene replay use distinct PAL masks. Ordinary skip is the
// player/script toggle and is exposed independently to the presentation layer.
func (m *Machine) RefreshSkipState() {
	switch {
	case m.HistoryReplaying():
		m.SkipState = -17
	case m.System.SceneSkip && m.Registered:
		m.SkipState = -33
	case m.System.SceneSkip:
		m.SkipState = -1
	default:
		m.SkipState = boolToI32(m.SkipEnabled)
	}
}
