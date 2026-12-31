package miscops

import (
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerMisc ports the remaining ScnVm.Misc.cpp handlers. The background
// file-load group (00CE-00D1) and the virtual disc/folder ops (0A30/0A31)
// belong to fileops and are not duplicated here.
func (s *state) registerMisc() {
	// 02C1 n, v: field n of GlobalMemoryStatus. A current PC reports more than
	// the 2 GB the engine's call knew.
	s.add(0x02C1, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		var value int32
		switch args[0] {
		case 0:
			value = 0x20
		case 1:
			value = 50
		default:
			value = 0x7FFFFFFF
		}
		return finish(store(m, task, instruction, 1, value))
	})

	// 03EC key, v: a DirectInput scan code with key repeat, 0 while the
	// window is inactive.
	s.add(0x03EC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if !s.active() {
			return finish(store(m, task, instruction, 1, 0))
		}
		var held int32
		if vk, found := dikToVK[int(args[0]&0xFF)]; found && m.Host().KeyDown(vk) {
			held = 0x80
		}
		return finish(store(m, task, instruction, 1, s.repeat(args[0], held)))
	})

	// 03ED buffer: the keyboard as DirectInput's GetDeviceState gives it,
	// 256 bytes indexed by scan code, 0x80 for a held key.
	s.add(0x03ED, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(m.WriteBytes(uint32(args[0]), s.keyboardState()))
	})

	// 03EE buffer: the same bytes, each key through key repeat with its scan
	// code as the caller.
	s.add(0x03EE, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		keys := s.keyboardState()
		for k := range keys {
			keys[k] = byte(s.repeat(int32(k), int32(keys[k]&0x80)))
		}
		return finish(m.WriteBytes(uint32(args[0]), keys))
	})

	// 06C3: release the movie player's DirectShow objects. The media family
	// already models the player without COM, so this is a successful no-op.
	s.add(0x06C3, func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
		return runtime.StatusOK, nil
	})

	// 0140 program, arguments: CreateProcess of a program in the game folder.
	// The player starts no external programs; the script goes on as after one
	// that started.
	s.add(0x0140, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 2); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})
}

// dikToVK is ScnVm.Misc.cpp's DirectInput scan-code to virtual-key table for
// the main keys. It is immutable and shared by every Machine.
var dikToVK = buildDIKTable()

func buildDIKTable() map[int]int {
	table := map[int]int{
		0x01: 0x1B, 0x0E: 0x08, 0x0F: 0x09, 0x1C: 0x0D, 0x1D: 0x11, 0x2A: 0x10, 0x36: 0x10, 0x38: 0x12,
		0x39: 0x20, 0x9C: 0x0D, 0x9D: 0x11, 0xB8: 0x12, 0xC7: 0x24, 0xC8: 0x26, 0xC9: 0x21, 0xCB: 0x25,
		0xCD: 0x27, 0xCF: 0x23, 0xD0: 0x28, 0xD1: 0x22, 0xD2: 0x2D, 0xD3: 0x2E, 0x47: 0x67, 0x48: 0x68,
		0x49: 0x69, 0x4B: 0x64, 0x4C: 0x65, 0x4D: 0x66, 0x4F: 0x61, 0x50: 0x62, 0x51: 0x63, 0x52: 0x60,
	}
	for k := 0; k < 9; k++ {
		table[0x02+k] = '1' + k
	}
	table[0x0B] = '0'
	rows := []struct {
		start   int
		letters string
	}{
		{0x10, "QWERTYUIOP"},
		{0x1E, "ASDFGHJKL"},
		{0x2C, "ZXCVBNM"},
	}
	for _, row := range rows {
		for k, ch := range row.letters {
			table[row.start+k] = int(ch)
		}
	}
	for k := 0; k < 10; k++ {
		table[0x3B+k] = 0x70 + k
	}
	table[0x57] = 0x7A
	table[0x58] = 0x7B
	return table
}

// keyboardState builds 03ED/03EE's 256-byte DirectInput device state.
func (s *state) keyboardState() []byte {
	keys := make([]byte, 256)
	host := s.m.Host()
	if host == nil || !host.Active() {
		return keys
	}
	for dik, vk := range dikToVK {
		if host.KeyDown(vk) {
			keys[dik&0xFF] = 0x80
		}
	}
	return keys
}

// repeat is FUN_00413810's key repeat: a new press at once, then after the
// delay, then every speed interval. It mirrors runtime's unexported
// repeatButtons using the exported host clock, so 03EC/03EE behave the same.
func (s *state) repeat(caller, buttons int32) int32 {
	if s.repeatDelay <= 0 {
		s.repeatDelay = 300
	}
	if s.repeatSpeed <= 0 {
		s.repeatSpeed = 50
	}
	if buttons == 0 {
		delete(s.repeats, caller)
		return 0
	}
	current := s.repeats[caller]
	now := s.now()
	var delay int32
	if current.last&buttons == buttons && current.phase != 0 {
		if current.phase != 1 {
			current.last = buttons
			if now-current.start >= uint32(current.delay) {
				current.phase = 1
			}
			s.repeats[caller] = current
			return 0
		}
		delay = s.repeatSpeed
	} else {
		delay = s.repeatDelay
	}
	s.repeats[caller] = repeatState{phase: 2, last: buttons, start: now, delay: delay}
	return buttons
}
