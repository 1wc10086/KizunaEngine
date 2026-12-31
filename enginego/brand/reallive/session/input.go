package session

import (
	"fmt"

	"kizuna/enginego/brand/reallive/vm"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/core"
)

var (
	_ core.KeyReceiver   = (*Session)(nil)
	_ core.WheelReceiver = (*Session)(nil)
	_ core.OptionSetter = (*Session)(nil)
)

var virtualKeys = map[uint32]sysenv.Key{
	0x08: sysenv.KeyBackspace,
	0x09: sysenv.KeyTab,
	0x0d: sysenv.KeyEnter,
	0x10: sysenv.KeyShift,
	0x11: sysenv.KeyCtrl,
	0x1b: sysenv.KeyEscape,
	0x20: sysenv.KeySpace,
	0x21: sysenv.KeyPageUp,
	0x22: sysenv.KeyPageDown,
	0x23: sysenv.KeyEnd,
	0x24: sysenv.KeyHome,
	0x25: sysenv.KeyLeft,
	0x26: sysenv.KeyUp,
	0x27: sysenv.KeyRight,
	0x28: sysenv.KeyDown,
}

func inputKey(code uint32) (sysenv.Key, bool) {
	switch {
	case code >= 0x70 && code <= 0x7b:
		return sysenv.KeyF(uint8(code - 0x6f)), true
	case code >= 0x30 && code <= 0x39:
		return sysenv.KeyChar(rune(code)), true
	case code >= 0x60 && code <= 0x69:
		return sysenv.KeyChar(rune('0' + code - 0x60)), true
	case code >= 0x41 && code <= 0x5a:
		return sysenv.KeyChar(rune('a' + code - 0x41)), true
	default:
		key, ok := virtualKeys[code]
		return key, ok
	}
}

// PressKey translates the existing Win32 VK protocol to RealLive's key table.
// Keep down/up distinct so Ctrl skip ends when the player releases the key.
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	const release = 0x10000
	key, ok := inputKey(code &^ release)
	if !ok {
		return s.step, nil
	}
	event := sysenv.KeyDownEvent(key)
	if code&release != 0 {
		event = sysenv.KeyUpEvent(key)
	}
	s.sys.Input.Now = s.sys.Now()
	s.sys.Input.Push(event)
	return s.pumpLocked(1)
}

func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	if delta == 0 {
		return s.step, nil
	}
	button := sysenv.ButtonWheelDown
	if delta < 0 {
		button = sysenv.ButtonWheelUp
	}
	s.sys.Input.Now = s.sys.Now()
	s.sys.Input.Push(sysenv.PressEvent(button))
	return s.pumpLocked(1)
}

// These keys are shared with the player's playback controls.
const (
	optionReadSkip     uint32 = 1
	optionAutoMode     uint32 = 2
	optionCloseBacklog uint32 = 3
)

func (s *Session) SetOption(option uint32, active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return
	}
	switch option {
	case optionReadSkip:
		s.sys.Syscom.SkipMode = active && s.sys.Syscom.SkipModeAllowed
	case optionAutoMode:
		s.sys.Settings.AutoMode = active
		s.checkpointGlobal(false)
	case optionCloseBacklog:
		if active {
			vm.BacklogClose(s.sys)
			s.sys.Gfx.RefreshRequested = true
		}
	}
}

var (
	_ core.PromptDialogExposer = (*Session)(nil)
	_ core.PromptTextSetter = (*Session)(nil)
	_ core.NamePrompter = (*Session)(nil)
)

func (s *Session) nameEntryLocked() *vm.UIDialogNameEntry {
	if s.machine == nil {
		return nil
	}
	entry, _ := s.machine.CurrentLongOp().(*vm.UIDialogNameEntry)
	return entry
}

func (s *Session) namePromptLocked() core.PromptDialog {
	entry := s.nameEntryLocked()
	if entry == nil {
		return core.PromptDialog{}
	}
	index, label, edit, active := entry.ActiveField()
	if !active {
		return core.PromptDialog{}
	}
	return core.PromptDialog{
		Active: true, Title: fmt.Sprintf("%d %s", index, label),
		Edit: edit, MaxLength: vm.UIDialogNameMaxLen(s.machine),
	}
}

func (s *Session) PromptDialog() core.PromptDialog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.namePromptLocked()
}

func (s *Session) SetPromptText(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry := s.nameEntryLocked(); entry != nil && entry.EditField(s.machine, value) {
		s.sys.Gfx.RefreshRequested = true
	}
}

func (s *Session) SubmitName(value string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.nameEntryLocked()
	if entry == nil || !entry.EditField(s.machine, value) {
		return false
	}
	s.sys.Input.Push(sysenv.KeyDownEvent(sysenv.KeyEnter))
	return true
}
