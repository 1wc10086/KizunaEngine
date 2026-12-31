package miscops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerWindow ports the remaining handlers of ScnVm.Window.cpp. 0136 is
// already the old-engine flag-file save registered by fileops, so it is not
// touched here.
func (s *state) registerWindow() {
	// 07EE hwnd, index, v: GetClassLong of the game window's class. The
	// engine answers 0x0B for GCL_HCURSOR (-26) when nothing was stored.
	s.add(0x07EE, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		value, found := s.classLongs[args[1]]
		if !found && args[1] == -26 {
			value = 0x0B
		}
		return finish(store(m, task, instruction, 2, value))
	})

	// 07EF hwnd, index, value: SetClassLong.
	s.add(0x07EF, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 3)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		s.classLongs[args[1]] = args[2]
		return runtime.StatusOK, nil
	})

	// 07B2 class, title, v: FindWindow. A single running copy has no other
	// window to find, so the handle is 0.
	s.add(0x07B2, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 2); err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 2, 0))
	})

	// 07B3 v: the game window's handle.
	s.add(0x07B3, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, windowHandle))
	})

	// 07BC / 07BD hwnd, message, wparam, lparam: PostMessage / SendMessage.
	// Every message is offered to Machine.WindowMessage (the host-message
	// dispatch of ScnVm.Events.cpp: message hooks, wheel, click slots), and
	// WM_CLOSE / WM_DESTROY additionally end the game. Native's opcode form
	// (ScnVm.Window.cpp WindowMessage(c, i)) only quits on close and never
	// reaches the hooks; the dispatch is kept because a posted message is
	// indistinguishable from a host one once queued.
	for _, op := range []uint16{0x07BC, 0x07BD} {
		op := op
		s.add(op, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			args, err := values(m, task, instruction, 4)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			m.WindowMessage(args[1], args[2], args[3])
			if args[1] == 0x10 || args[1] == 0x02 {
				return finish(m.Notify(runtime.Event{Kind: runtime.EventClose}))
			}
			return runtime.StatusOK, nil
		})
	}

	// UpdateWindow runs WM_PAINT synchronously, so the next clock read can
	// distinguish a real paint from an UpdateWindow with no invalid region.
	s.add(0x07D1, func(m *runtime.Machine, task *vm.Task, _ *vm.Instruction) (runtime.Status, error) {
		if m.PaintWindow() {
			m.NotePaint(task.Slot)
		}
		return runtime.StatusOK, nil
	})

	// 07D2 l, t, r, b: ValidateRect. The values are evaluated and dropped.
	s.add(0x07D2, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(evalAll(m, task, instruction))
	})

	// 07A8 hwnd, text: SetWindowTextA. A control's text is stored in the
	// emulated control table; the game window's title goes to the host.
	s.add(0x07A8, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		text, err := m.ReadString(uint32(args[1]))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if _, found := s.controls[args[0]]; found {
			s.controls[args[0]] = text
		} else if args[0] == 0 || args[0] == windowHandle {
			s.title = text
			if host := m.Host(); host != nil {
				host.SetTitle(text)
			}
		}
		return runtime.StatusOK, nil
	})

	// 07A9 hwnd, buffer, size: GetWindowTextA, at most size-1 bytes and a NUL.
	s.add(0x07A9, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 3)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		var text string
		if value, found := s.controls[args[0]]; found {
			text = value
		} else if args[0] == 0 || args[0] == windowHandle {
			text = s.title
		}
		size := args[2]
		if size <= 0 {
			return runtime.StatusOK, nil
		}
		n := len(text)
		if limit := int(size) - 1; n > limit {
			n = limit
		}
		if n < 0 {
			n = 0
		}
		buffer := uint32(args[1])
		if n > 0 {
			if err := m.WriteBytes(buffer, []byte(text[:n])); err != nil {
				return runtime.StatusScriptError, err
			}
		}
		return finish(m.WriteByte(uint32(int64(buffer)+int64(n)), 0))
	})

	// 0960 text, x, y, w, h, v: an edit box. The host draws no control yet, so
	// the text is kept and v receives a handle the scripts can pass to 097E.
	s.add(0x0960, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 5)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		text, err := m.ReadString(uint32(args[0]))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if len(s.controls) >= maxControls {
			return runtime.StatusScriptError, fmt.Errorf("miscops: 0960 control table is full (%d)", maxControls)
		}
		handle := controlHandle
		for {
			if _, found := s.controls[handle]; !found {
				break
			}
			handle++
		}
		s.controls[handle] = text
		return finish(store(m, task, instruction, 5, handle))
	})

	// 097E hwnd: the control goes.
	s.add(0x097E, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		delete(s.controls, args[0])
		return runtime.StatusOK, nil
	})

	// 0778 on: full screen on or off, then repaint.
	s.add(0x0778, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if host := m.Host(); host != nil {
			host.SetFullScreen(args[0] != 0)
		}
		m.InvalidateWindow()
		return runtime.StatusOK, nil
	})

	// 0776: full screen off, then repaint.
	s.add(0x0776, func(m *runtime.Machine, _ *vm.Task, _ *vm.Instruction) (runtime.Status, error) {
		if host := m.Host(); host != nil {
			host.SetFullScreen(false)
		}
		m.InvalidateWindow()
		return runtime.StatusOK, nil
	})

	// 079E / 079F: add / remove the maximise box. Native keeps them as
	// no-ops that do not even evaluate an operand (ScnVm.Window.cpp), and
	// the host owns the window frame besides, so they stay no-ops here.
	s.add(0x079E, func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
		return runtime.StatusOK, nil
	})
	s.add(0x079F, func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
		return runtime.StatusOK, nil
	})

	// Engine settings kept in globals: 076C activate, 076D deactivate,
	// 078A close, 0794 Alt+Enter and 07E4 the per-message hook slot.
	s.add(0x076C, globalWriter(globalActivate))
	s.add(0x076D, globalWriter(globalDeactivate))
	s.add(0x078A, globalWriter(globalClose))
	s.add(0x0794, globalWriter(globalAltEnter))
	s.add(0x07E4, globalWriter(globalMessage))
}
