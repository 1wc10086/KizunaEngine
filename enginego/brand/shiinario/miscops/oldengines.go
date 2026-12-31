package miscops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// bRegionAddress is ScnVm::BRegion, the b[] array the 0191 library call
// reads and writes (its BAddress formula is region + index*4).
const bRegionAddress uint32 = 0x02000000

// Click-slot globals of EDEN4.EXE, read by Machine.WindowMessage when a
// mouse button goes down (ScnVm.OldEngines.cpp Left/RightClickSlotGlobal).
const (
	leftClickSlotGlobal  int32 = 0x437840
	rightClickSlotGlobal int32 = 0x43783C
)

// registerOldEngines ports ScnVm.OldEngines.cpp's plain registrations (for
// every engine — the later tables have them all with the same operands).
// Already handled elsewhere and not duplicated: the 0138-013B flag files
// (fileops), 0064/0065/007A/00AA/00AE (textops), 0119 and 0A3D (fileops) and
// 06EB (mediaops).
func (s *state) registerOldEngines() {
	// 0474 slot / 0475 slot: the slot the left / right mouse button starts
	// (-1: none), kept in the EDEN4 globals Machine.WindowMessage reads.
	s.add(0x0474, globalWriter(leftClickSlotGlobal))
	s.add(0x0475, globalWriter(rightClickSlotGlobal))

	// 03CA lo, hi / 03CB lo, hi: QueryPerformanceCounter /
	// QueryPerformanceFrequency, here a counter of microseconds on the
	// scripts' clock (100 more at each read: Hana no Kioku's START waits
	// 4 ms in a loop of reads that does not yield).
	s.add(0x03CA, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		s.counterReads += 100
		now := int64(s.now())*1000 + s.counterReads
		if err := store(m, task, instruction, 0, int32(now)); err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 1, int32(now>>32)))
	})
	s.add(0x03CB, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if err := store(m, task, instruction, 0, 1000000); err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 1, 0))
	})

	// 050C x, y, from, fx, fy, w, h, to, tx, ty, ms, flags: 050A on a
	// rectangle, over ms, the rectangles clipped to the screen first. Its
	// timing shares 050A's table, as native m_crossfades does.
	s.add(0x050C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 12)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		t, waited, err := s.crossfadeT(task.Slot, args[10])
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if err := crossfadeRectSurfaces(m, args[2], args[3], args[4], args[7], args[8], args[9], args[0], args[1], args[5], args[6], t); err != nil {
			return runtime.StatusScriptError, err
		}
		m.InvalidateRect(render.RectOf(int(args[0]), int(args[1]), int(args[5]), int(args[6])))
		m.ShowFrame()
		if waited {
			return runtime.StatusWait, nil
		}
		return runtime.StatusOK, nil
	})

	// 053C dx, dy, l, t, r, b, cl, ct, cr, cb: ScrollWindowEx of the
	// window. The players paint from the screen surface whole, so the
	// rectangle is simply presented again.
	s.add(0x053C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 10)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		m.InvalidateRect(render.Rect{L: int(args[2]), T: int(args[3]), R: int(args[4]), B: int(args[5])})
		return runtime.StatusOK, nil
	})

	// 0191 name: a function of the library 0190 loaded called by name with
	// the addresses of b[], a[], s[], f[] and the stack. Only
	// GetFreeDiskSpace is answered (64 GB into b[990]/b[991], as native
	// does for Itsuka's SUBLIB.DLL); any other name is a script error.
	// 0190 itself is Engine233's Register234 no-op, registered there.
	s.add(0x0191, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		name, err := m.ReadString(uint32(args[0]))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if name != "GetFreeDiskSpace" {
			return scriptErrorf("miscops: 0191 library function %q is not supported", name)
		}
		free := int64(64) << 30
		if err := m.WriteU32(vm.Add32(bRegionAddress, 990*4), uint32(free)); err != nil {
			return runtime.StatusScriptError, fmt.Errorf("miscops: 0191 b[990]: %w", err)
		}
		if err := m.WriteU32(vm.Add32(bRegionAddress, 991*4), uint32(free>>32)); err != nil {
			return runtime.StatusScriptError, fmt.Errorf("miscops: 0191 b[991]: %w", err)
		}
		return runtime.StatusOK, nil
	})

	// 077C window, after, x, y, w, h, flags: SetWindowPos. The host places
	// the window, so the operands are only evaluated.
	s.add(0x077C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		_, err := values(m, task, instruction, 7)
		return finish(err)
	})

	// 08A2 v: CreatePopupMenu, v = a new menu (the Foster games' right-click
	// menu). Popup menus are kept as handles nothing shows — the appended
	// items' slots are never chosen, as with the window menu bar.
	s.add(0x08A2, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		handle := s.nextMenu
		s.nextMenu++
		return finish(store(m, task, instruction, 0, handle))
	})

	// 08B6 menu, flags, x, y: TrackPopupMenu at (x, y). Nothing is shown
	// and no item is chosen; native's follow-up "menu closed" message
	// (0x7E8) therefore never arrives either.
	s.add(0x08B6, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		_, err := values(m, task, instruction, 4)
		return finish(err)
	})
}
