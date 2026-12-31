package vm

import (
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/sysenv"
)

// Extra request kinds let the host queue the engine's native slot menus.
const (
	RequestSaveMenu sysenv.RequestKind = 100 + iota
	RequestLoadMenu
)

// returnToMenu restarts at #SEEN_MENU with fresh local state. fade fades the
// screen out first (the menu version).
func returnToMenu(m *Machine, fade bool) error {
	scene, ok := m.Gameexe.Int("SEEN_MENU")
	if !ok {
		scene, ok = m.Gameexe.Int("SEEN_START")
	}
	if !ok {
		if first, exists := m.Archive.First(); exists {
			scene = first
		} else {
			scene = 1
		}
	}
	scenario, err := m.Archive.Scenario(scene)
	if err != nil {
		return err
	}
	ip, _ := scenario.Entrypoint(0)
	if fade {
		m.Sys.RequestFadeOut()
	}
	m.ClearLongOps()
	m.InInterrupt = false
	m.Sys.ResetPresentation()
	// Local variables and call frames belong to the old scene; global
	// memory and the read flags survive (a return to the title is not a
	// full reset).
	m.Memory.Local = NewLocalMemory()
	m.InitLocalMemory()
	m.Stack = []*Frame{NewFrame(scenario, ip, FrameRoot)}
	m.Halted = false
	m.Sys.InMenu = false
	m.MarkSavepoint()
	return nil
}

// cancelCall is #CANCELCALL: the scenario and entrypoint of a custom menu,
// if enabled.
func cancelCall(m *Machine) (scene, entrypoint int32, ok bool) {
	if m.Gameexe.IntOr("CANCELCALL_MOD", 0) == 0 {
		return 0, 0, false
	}
	values := m.Gameexe.Ints("CANCELCALL")
	if len(values) == 0 {
		return 0, 0, false
	}
	entrypoint = int32(0)
	if len(values) > 1 {
		entrypoint = values[1]
	}
	return values[0], entrypoint, true
}

// openContextMenu handles a right click or ContextMenu(): it opens the
// built-in system command menu unless a custom #CANCELCALL menu is set.
func openContextMenu(m *Machine) {
	if !m.Sys.Syscom.MenuEnabled {
		return
	}
	if _, _, ok := cancelCall(m); ok {
		// ContextMenu() has no effect when a custom menu is installed.
		return
	}
	m.Sys.UI.Request(sysenv.NewSyscomMenuRequest())
}

// invokeCancelCall runs the custom menu (right click with #CANCELCALL).
// The paused operation stays on the long-operation stack and resumes when
// the menu returns with rtlCancel.
func invokeCancelCall(m *Machine) (bool, error) {
	scene, entrypoint, ok := cancelCall(m)
	if !ok {
		return false, nil
	}
	scenario, err := m.Archive.Scenario(scene)
	if err != nil {
		return false, err
	}
	ip, _ := scenario.Entrypoint(entrypoint)
	m.Stack = append(m.Stack, NewFrame(scenario, ip, FrameFarcall))
	m.Sys.InMenu = true
	return true, nil
}

// invokeSyscom is InvokeSyscom(n[, value]). It returns true when the
// machine jumped (the caller must not advance the instruction pointer).
func invokeSyscom(m *Machine, index int32, value *int32) (bool, error) {
	switch index {
	case sysenv.SyscomSave:
		m.PushLongOp(UIDialogNewSlotMenu(m, UIDialogSlotSave))
	case sysenv.SyscomLoad:
		m.PushLongOp(UIDialogNewSlotMenu(m, UIDialogSlotLoad))
	case sysenv.SyscomMenuReturn:
		if err := returnToMenu(m, true); err != nil {
			return false, err
		}
		return true, nil
	case sysenv.SyscomExitGame:
		m.Sys.QuitRequested = true
		m.Halt()
		return true, nil
	case sysenv.SyscomShowBackground:
		showBackground(m)
	case sysenv.SyscomReturnToPreviousSelection:
		return sysExtraReturnToPreviousSelection(m)
	case sysenv.SyscomHideMenu:
	case sysenv.SyscomSetSkipMode:
		if value != nil {
			m.Sys.Syscom.SkipMode = *value != 0
		} else {
			m.Sys.Syscom.SkipMode = !m.Sys.Syscom.SkipMode
		}
	case sysenv.SyscomAutoMode:
		if value != nil {
			m.Sys.Settings.AutoMode = *value != 0
		} else {
			m.Sys.Settings.AutoMode = !m.Sys.Settings.AutoMode
		}
	default:
		if value != nil {
			sysExtraWriteSyscom(m, index, *value)
		} else {
			m.Sys.UI.Request(sysenv.NewSettingsDialogRequest(index))
		}
	}
	return false, nil
}

// textInput executes CreateInput, CloseInput, CloseAllInputs, FocusInput,
// SetInput and GetInput.
func textInput(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	case 1700:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		index := int32(0)
		if len(values) > 0 {
			index = values[0]
			m.Sys.UI.CreateInput(index, values[1:])
		} else {
			m.Sys.UI.CreateInput(index, nil)
		}
	case 1701:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		delete(m.Sys.UI.Inputs, index)
	case 1702:
		m.Sys.UI.Inputs = make(map[int32]sysenv.InputBox)
	case 1703:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.UI.FocusedInput = &index
	case 1710:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		text, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if input, ok := m.Sys.UI.Inputs[index]; ok {
			input.Text = text
			m.Sys.UI.Inputs[index] = input
		}
	case 1711:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		target, err := m.StrTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		input := m.Sys.UI.Inputs[index]
		return NextAdvance, m.WriteString(target, input.Text)
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
