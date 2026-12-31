package miscops

import (
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerMenus ports the remaining ScnVm.Menus.cpp handlers. Windows' menu
// bar is not drawn by the host: menus stay handles that scripts can create,
// fill and destroy, and no item is ever chosen. 012D is fileops' save rename.
//
// 0294 (qsort) and 0295 (comb sort) compare by running a script slot to its
// end with the two elements on its stack (l[0], l[1]); the runtime's
// RunSlotSyncPreservingQuit is that runner, with the quit flag preserved
// exactly as native SortElements preserves QuitRequested.
func (s *state) registerMenus() {
	// 06CC v: Direct3D 9 is there. The picture is made by the CPU/host path,
// so the answer is yes.
	s.add(0x06CC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 1))
	})

	// 07E5 / 07E6: Background on / off (SetRunsInBackground). Both the flag
	// op_07E8 reads and the engine global some scripts poke stay in sync.
	s.add(0x07E5, func(m *runtime.Machine, _ *vm.Task, _ *vm.Instruction) (runtime.Status, error) {
		m.SetBackground(true)
		m.SetEngineGlobal(globalBackground, 1)
		return runtime.StatusOK, nil
	})
	s.add(0x07E6, func(m *runtime.Machine, _ *vm.Task, _ *vm.Instruction) (runtime.Status, error) {
		m.SetBackground(false)
		m.SetEngineGlobal(globalBackground, 0)
		return runtime.StatusOK, nil
	})

	// 0A00 w, h, flags: the engine's screen becomes w x h at flags & 0xFF
	// bits (0: 24). The runtime exposes only the width stand-in; height,
	// colour depth and surface-retention bits have no public hook (see doc.go).
	s.add(0x0A00, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 3)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if args[0] > 0 && args[1] > 0 {
			s.clientWidth = args[0]
			s.clientHeight = args[1]
			m.SetEngineGlobal(clientWidthGlobal, args[0])
		}
		return runtime.StatusOK, nil
	})

	// 09DD index, v: GetSystemMetrics, as a 1920 x 1080 screen.
	s.add(0x09DD, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 1, systemMetric(args[0])))
	})

	// 0898 v: CreateMenu, v receives a new menu handle.
	s.add(0x0898, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		handle := s.nextMenu
		s.nextMenu++
		return finish(store(m, task, instruction, 0, handle))
	})

	// 08AC menu, flags, id, text, slot: AppendMenuA. The item would run the
	// slot for its id; no item is ever chosen, so the operands are only
	// evaluated.
	s.add(0x08AC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 5); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})

	// 08C0 menu: the window's menu bar; 08F2 menu: DestroyMenu.
	s.add(0x08C0, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 1); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})
	s.add(0x08F2, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 1); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})

	// 08E8 menu, item, flags: CheckMenuItem.
	s.add(0x08E8, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 3); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})

	// 08FC a, height: the menu bar's settings.
	s.add(0x08FC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 2); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})

	// 0014 v: the value the task was started with (a chosen menu item's id).
	// No item is chosen, so it is 0.
	s.add(0x0014, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 0))
	})

	// 030C a, b, v: v = the 16-bit word at a + b.
	s.add(0x030C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		value, err := m.ReadU16(vm.Add32(uint32(args[0]), uint32(args[1])))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 2, int32(value)))
	})

	// 030D a, b, v: the 16-bit word at a + b becomes v.
	s.add(0x030D, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 3)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(m.WriteU16(vm.Add32(uint32(args[0]), uint32(args[1])), uint16(args[2])))
	})

	// 0390 x, y: x and y swapped.
	s.add(0x0390, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if err := store(m, task, instruction, 0, args[1]); err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 1, args[0]))
	})

	// 09EC window, l, t, r, b: GetWindowRect. The host makes the window around
	// the picture, so the rectangle is the screen at (0, 0).
	s.add(0x09EC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 1); err != nil {
			return runtime.StatusScriptError, err
		}
		rect := []int32{0, 0, int32(m.Config().ScreenWidth), int32(m.Config().ScreenHeight)}
		for index, value := range rect {
			if err := store(m, task, instruction, index+1, value); err != nil {
				return runtime.StatusScriptError, err
			}
		}
		return runtime.StatusOK, nil
	})

	// 0A06 on: whether the window can be sized by its frame. The host's
	// window follows the player's settings, so the value is only consumed.
	s.add(0x0A06, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if _, err := values(m, task, instruction, 1); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	})

	// 0395 v: v = ~v.
	s.add(0x0395, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 0, ^args[0]))
	})

	// 0294 base, count, width, slot: the engine's VC6 qsort over count
	// elements of width bytes, compared by running slot (FUN_004174E0).
	s.add(0x0294, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return s.sortOp(m, task, instruction, false)
	})

	// 0295 base, count, width, slot: the same with the comb sort (FUN_00416780).
	s.add(0x0295, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return s.sortOp(m, task, instruction, true)
	})

	// 0BCC s, ch, v: v = strchr(s, ch), the first ch or the terminator's
	// address for ch 0, else 0.
	s.add(0x0BCC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		ch := byte(args[1])
		var found int32
		for p := uint32(args[0]); ; p = vm.Add32(p, 1) {
			value, err := m.ReadByte(p)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			if value == ch {
				found = int32(p)
				break
			}
			if value == 0 {
				break
			}
		}
		return finish(store(m, task, instruction, 2, found))
	})
}

// sortOp is 0294/0295's operand read: base, count, width, slot in order; a
// slot outside the task set is a script error (native return 2).
func (s *state) sortOp(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, comb bool) (runtime.Status, error) {
	args, err := values(m, task, instruction, 4)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if args[3] < 0 || int(args[3]) >= vm.SlotCount {
		return scriptErrorf("miscops: %04X slot %d is outside [0,%d)", instruction.Op, args[3], vm.SlotCount)
	}
	if err := s.sortElements(m, args[0], args[1], args[2], int(args[3]), comb); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// sortElements ports ScnVm::SortElements (ScnVm.Menus.cpp): the comparison
// runs the slot synchronously with l[0] the element in question and l[1] the
// one it is compared with, and the slot's "end" is the result. The native
// direct compare16 fast path is not taken: it needs nativeops' routine table
// to prove the slot is that one routine, which miscops cannot see. Running
// the slot gives identical results, only slower.
func (s *state) sortElements(m *runtime.Machine, lo, count, width int32, slot int, comb bool) error {
	if uint32(count) < 2 || width == 0 {
		return nil
	}
	if width < 0 {
		return nil // a negative width allocates absurdly in native; an empty range here
	}
	held := make([]byte, int(width))
	moved := make([]byte, int(width))
	swap := func(a, b int32) error {
		aBytes, err := m.ReadBytes(uint32(a), width)
		if err != nil {
			return err
		}
		copy(held, aBytes)
		bBytes, err := m.ReadBytes(uint32(b), width)
		if err != nil {
			return err
		}
		copy(moved, bBytes)
		if err := m.WriteBytes(uint32(a), moved); err != nil {
			return err
		}
		return m.WriteBytes(uint32(b), held)
	}
	compare := func(element, with int32) int32 {
		c := m.Task(slot)
		if c == nil || !c.Loaded || c.CodeBase == 0 || c.SP < 2 {
			return 1 // a slot without code compares as 1, as native does
		}
		c.SP -= 2
		_ = m.WriteU32(m.StackAddress(slot, c.SP), uint32(element))
		_ = m.WriteU32(m.StackAddress(slot, c.SP+1), uint32(with))
		result := m.RunSlotSyncPreservingQuit(slot)
		c.SP += 2
		return result
	}
	if comb {
		return combSort(lo, count, width, compare, swap)
	}
	return qsortRange(lo, count, width, compare, swap)
}

// combSort is 0295's FUN_00416780: the gap a tenth of 13 smaller before each
// pass (1 at least, 11 for 9 or 10), comparing each element with the one a
// gap after it, until a pass of gap 1 swaps none.
func combSort(lo, count, width int32, compare func(element, with int32) int32, swap func(a, b int32) error) error {
	gap := count
	sorted := false
	for gap > 1 || !sorted {
		gap = gap * 10 / 13
		if gap == 0 {
			gap = 1
		} else if gap == 9 || gap == 10 {
			gap = 11
		}
		sorted = true
		for k := int32(0); k < count-gap; k++ {
			a := lo + k*width
			b := a + gap*width
			if compare(a, b) > 0 {
				if err := swap(a, b); err != nil {
					return err
				}
				sorted = false
			}
		}
	}
	return nil
}

// qsortRange is 0294's VC6 qsort (FUN_004174E0 over FUN_00417360): a
// selection sort for 8 elements or fewer, partitioning otherwise, with its
// own stack of ranges. Ported step for step so the comparison sequence —
// and therefore what the slot observes last — matches the engine's.
func qsortRange(lo, count, width int32, compare func(element, with int32) int32, swap func(a, b int32) error) error {
	type span struct{ lo, hi int32 }
	var stack []span
	hi := lo + (count-1)*width
	for {
		size := uint32(hi-lo)/uint32(width) + 1
		if size <= 8 {
			// Selection sort: the greatest to the end, again and again.
			for top := hi; top > lo; top -= width {
				max := lo
				for p := lo + width; p <= top; p += width {
					if compare(p, max) > 0 {
						max = p
					}
				}
				if max != top {
					if err := swap(max, top); err != nil {
						return err
					}
				}
			}
		} else {
			mid := lo + int32(size/2)*width
			if mid != lo {
				if err := swap(mid, lo); err != nil {
					return err
				}
			}
			up, down := lo, hi+width
			for {
				for {
					up += width
					if up > hi || compare(up, lo) > 0 {
						break
					}
				}
				for {
					down -= width
					if down <= lo || compare(down, lo) < 0 {
						break
					}
				}
				if up > down {
					break
				}
				if up != down {
					if err := swap(up, down); err != nil {
						return err
					}
				}
			}
			if down != lo {
				if err := swap(lo, down); err != nil {
					return err
				}
			}
			if down-1-lo >= hi-up {
				if lo+width < down {
					stack = append(stack, span{lo, down - width})
				}
				if up < hi {
					lo = up
					continue
				}
			} else {
				if up < hi {
					stack = append(stack, span{up, hi})
				}
				if lo+width < down {
					hi = down - width
					continue
				}
			}
		}
		if len(stack) == 0 {
			return nil
		}
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		lo, hi = top.lo, top.hi
	}
}

// systemMetric is ScnVm.Menus.cpp's GetSystemMetrics answer for a 1920 x 1080
// screen.
func systemMetric(index int32) int32 {
	switch index {
	case 0, 16:
		return 1920
	case 1:
		return 1080
	case 17:
		return 1080 - 23
	case 4:
		return 23
	case 5, 6:
		return 1
	case 7, 8:
		return 3
	case 15:
		return 20
	case 32, 33:
		return 4
	default:
		return 0
	}
}
