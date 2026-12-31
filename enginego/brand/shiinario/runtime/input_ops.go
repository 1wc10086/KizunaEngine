package runtime

import (
	"kizuna/enginego/brand/shiinario/vm"
)

// keyDown reports a held virtual key from queued events or the host.
func (m *Machine) keyDown(vk int) bool {
	if m.keys[vk] {
		return true
	}
	return m.host != nil && m.host.KeyDown(vk)
}

// isActive reports whether the game window is in front. A queued focus event
// wins over the host's current answer.
func (m *Machine) isActive() bool {
	if !m.active {
		return false
	}
	if m.host == nil {
		return true
	}
	return m.host.Active()
}

// mouseButtons returns held buttons, combining queued events with the host.
func (m *Machine) heldMouseButtons() int32 {
	buttons := m.mouseButtons
	if m.host != nil {
		buttons |= int32(m.host.MouseButtons())
	}
	return buttons
}

// mousePosition returns the mouse point, preferring queued events.
func (m *Machine) mousePosition() (int32, int32) {
	if m.localMouse {
		return m.mouseX, m.mouseY
	}
	if m.host != nil {
		x, y := m.host.MousePosition()
		return int32(x), int32(y)
	}
	return 0, 0
}

// buttons is FUN_00413630: the engine's button mask from the keyboard, mouse
// and joystick. It is zero while the window is inactive.
func (m *Machine) buttons() int32 {
	if !m.isActive() {
		return 0
	}
	down := func(keys ...int) bool {
		for _, key := range keys {
			if m.keyDown(key) {
				return true
			}
		}
		return false
	}
	var mask int32
	if down(0x26, 0x68) {
		mask |= 1
	}
	if down(0x28, 0x62) {
		mask |= 2
	}
	if down(0x25, 0x64) {
		mask |= 4
	}
	if down(0x27, 0x66) {
		mask |= 8
	}
	if down(0x5A, 0x20, 0x0D) {
		mask |= 0x20
	}
	if down(0x58) {
		mask |= 0x10
	}
	if down(0x24, 0x60, 0x1B) {
		mask |= 0x40
	}
	if down(0x23) {
		mask |= 0x80
	}
	if down(0x11) {
		mask |= 0x100
	}
	if down(0x09) {
		mask |= 0x200
	}
	mouse := m.heldMouseButtons()
	if mouse&1 != 0 {
		mask |= 0x20
	}
	if mouse&2 != 0 {
		mask |= 0x10
	}
	if mouse&4 != 0 {
		mask |= 0x800
	}
	if m.host != nil {
		if joy, ok := m.host.Joystick(); ok {
			var j int32
			if joy.X < 0x2000 {
				j |= 4
			}
			if joy.X > 0xDFFF {
				j |= 8
			}
			if joy.Y < 0x4000 {
				j |= 1
			}
			if joy.Y > 0xDFFF {
				j |= 2
			}
			if joy.Buttons&1 != 0 {
				j |= 0x20
			}
			if joy.Buttons&2 != 0 {
				j |= 0x10
			}
			if j != 0 {
				m.engineGlobals[0x13B4404] = 1
			}
			mask |= j
		}
	}
	return mask
}

// repeatButtons is FUN_00413810's key repeat for one caller. The RIO.INI
// delays are not available at this layer; the engine defaults 300/50 ms are
// used, and a session that parses RIO.INI can call SetRepeatTiming.
func (m *Machine) repeatButtons(caller int32, buttons int32) int32 {
	if m.repeatDelay <= 0 {
		m.repeatDelay = 300
	}
	if m.repeatSpeed <= 0 {
		m.repeatSpeed = 50
	}
	if buttons == 0 {
		delete(m.repeatState, int(caller))
		return 0
	}
	state := m.repeatState[int(caller)]
	now := m.clock()
	var delay int32
	if state.Last&buttons == buttons && state.Phase != 0 {
		if state.Phase != 1 {
			state.Last = buttons
			if now-state.Start >= uint32(state.Delay) {
				state.Phase = 1
			}
			m.repeatState[int(caller)] = state
			return 0
		}
		delay = m.repeatSpeed
	} else {
		delay = m.repeatDelay
	}
	m.repeatState[int(caller)] = repeatState{Phase: 2, Last: buttons, Start: now, Delay: delay}
	return buttons
}

// SetRepeatTiming overrides the 300/50 ms key-repeat defaults, for a session
// that has read RIO.INI.
func (m *Machine) SetRepeatTiming(delayMS, speedMS int32) {
	if delayMS > 0 {
		m.repeatDelay = delayMS
	}
	if speedMS > 0 {
		m.repeatSpeed = speedMS
	}
}

func (m *Machine) registerInput() {
	// 03E8 vk, v: GetAsyncKeyState as a signed short (0 when inactive).
	m.handlers.registerBase(0x03E8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		vk, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		var state int32
		if m.isActive() && m.keyDown(int(vk)) {
			state = -0x8000
		}
		return statusFromError(m.argStore(task, instruction, 1, state))
	})
	// 0456 x, y: the mouse position in window-client coordinates.
	m.handlers.registerBase(0x0456, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		m.mouseRead(task)
		sx, sy := m.mousePosition()
		x, y := m.ScreenToClient(sx, sy)
		m.engineGlobals[0xBCE348] = x
		m.engineGlobals[0xBCE344] = y
		if err := m.argStore(task, instruction, 0, x); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, y))
	})
	// 0457 x, y: move the mouse to a window-client point.
	m.handlers.registerBase(0x0457, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		x, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		y, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		m.engineGlobals[0xBCE348] = x
		m.engineGlobals[0xBCE344] = y
		sx, sy := m.ClientToScreen(x, y)
		if m.host != nil {
			m.host.SetMousePosition(int(sx), int(sy))
		}
		m.mouseX, m.mouseY = sx, sy
		m.localMouse = true
		return StatusOK, nil
	})
	// 0458 l, r: the left and right mouse buttons held.
	m.handlers.registerBase(0x0458, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		m.mouseRead(task)
		buttons := int32(0)
		if m.isActive() {
			buttons = m.heldMouseButtons()
		}
		if err := m.argStore(task, instruction, 0, buttons&1); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, (buttons>>1)&1))
	})
	// 0459 v: all held buttons, optionally with left/right swapped.
	m.handlers.registerBase(0x0459, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		buttons := m.heldMouseButtons()
		if m.EngineGlobal(0x13B52BC) != 0 {
			buttons = (buttons & 4) | (buttons&1)<<1 | (buttons&2)>>1
		}
		return statusFromError(m.argStore(task, instruction, 0, buttons&7))
	})
	// 0460 / 0461: show / hide the mouse pointer.
	m.handlers.registerBase(0x0460, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		if m.host != nil {
			m.host.ShowPointer(true)
		}
		return StatusOK, nil
	})
	m.handlers.registerBase(0x0461, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		if m.host != nil {
			m.host.ShowPointer(false)
		}
		return StatusOK, nil
	})
	// 044C n, file and 046A v: cursor assets are the host's business; the
	// script values are still evaluated so errors and side effects match.
	m.handlers.registerBase(0x044C, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		_, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		_, err = m.argValue(task, instruction, 1)
		return statusFromError(err)
	})
	m.handlers.registerBase(0x046A, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		_, err := m.argValue(task, instruction, 0)
		return statusFromError(err)
	})
	// 0492 x, y: window point -> picture point.
	m.handlers.registerBase(0x0492, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		x, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		y, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		px, py := m.ClientToScreen(x, y)
		if err := m.argStore(task, instruction, 0, px); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, py))
	})
	// 03E9 v: all held buttons.
	m.handlers.registerBase(0x03E9, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, m.buttons()))
	})
	// 03EA v: the buttons with key repeat.
	m.handlers.registerBase(0x03EA, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, m.repeatButtons(0x100, m.buttons())))
	})
	// 03EB mask: wait until every button is released, then until mask is
	// pressed. Phase is kept per slot because the instruction re-runs.
	m.handlers.registerBase(0x03EB, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		mask, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		phase := m.buttonWaits[task.Slot]
		buttons := m.repeatButtons(0x100, m.buttons())
		if phase == 0 {
			if buttons != 0 {
				m.buttonWaits[task.Slot] = 0
				m.SetWaitReason(WaitInput)
				return StatusWait, nil
			}
			phase = 1
		}
		if mask&buttons == 0 {
			m.buttonWaits[task.Slot] = phase
			m.SetWaitReason(WaitInput)
			return StatusWait, nil
		}
		delete(m.buttonWaits, task.Slot)
		return StatusOK, nil
	})
	// 03F2 v: whether the joystick has been used (engine global 0x13B4404).
	m.handlers.registerBase(0x03F2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value := m.EngineGlobal(0x13B4404)
		return statusFromError(m.argStore(task, instruction, 0, value))
	})
}
