package miscops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerEngine233 ports ScnVm.Engine233.cpp. Plain registrations are for
// every version; Register234 ones take the 0..235 range and
// RegisterBefore240 ones 0..239 (native HandlerFor consults the 234 table
// only on old engines and the before-240 table below v2.40 — in that order,
// which the range lookup preserves by registration order here).
//
// Already handled elsewhere and deliberately not re-registered: 0029
// (runtime core's SleepOld range, identical semantics) and the v2.33 movie
// window 0578/0579/057A/057E/057F/09CF (mediaops' pre-2.40 handlers, whose
// state — the window-movie record on handle 0x200 — miscops cannot see;
// their Go semantics differ from native only in that 0579 waits for the
// movie through waitMovie where native returns started, and 0581 below
// delegates to them for 234..239). 0580/0581 are Register234 natively, so
// the <236 wrappers here fill mediaops' 0..233 gap and delegate where its
// handler exists.
func (s *state) registerEngine233() {
	// 0263 index: gosub the index-th label of the switch list; the return
	// goes to the end of the list (Raw[0]). An index past the list is a
	// script error.
	s.add(0x0263, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 1 || len(instruction.Raw) < 1 {
			return scriptErrorf("miscops: 0263 lacks its switch table")
		}
		index, err := m.Value(task, instruction.Args[0])
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if index < 0 || int(index) >= len(instruction.Targets) {
			return scriptErrorf("miscops: 0263 index %d past %d labels", index, len(instruction.Targets))
		}
		if err := pushStack(m, task, int32(task.Base)); err != nil {
			return runtime.StatusScriptError, err
		}
		if err := pushStack(m, task, int32(vm.Add32(task.Base, uint32(instruction.Raw[0])))); err != nil {
			return runtime.StatusScriptError, err
		}
		task.PC = vm.Add32(task.Base, instruction.Targets[index])
		return runtime.StatusOK, nil
	})

	// 073E v: v = the screen has a mode of the window's size at its colour
	// depth (EnumDisplaySettings, full screen possible).
	s.add(0x073E, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 1))
	})

	// 07C6 v: an engine flag (0x46716C) = v.
	s.add(0x07C6, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		m.SetEngineGlobal(0x46716C, args[0])
		return runtime.StatusOK, nil
	})

	// 08CA: DrawMenuBar — the player's window has no menu bar; native
	// evaluates nothing.
	s.add(0x08CA, func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
		return runtime.StatusOK, nil
	})

	// 08D4 menu, item, flags: EnableMenuItem, evaluated and dropped.
	s.add(0x08D4, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(evalAll(m, task, instruction))
	})

	// 004A v: v = the CPU pause every n instructions is on (0047/0048 turn
	// it on/off elsewhere). The player paces its frames itself.
	s.add(0x004A, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 0))
	})

	// 004B v: the main loop sleeps v ms after the window's messages; only
	// kept for 004C, the player pacing its own frames.
	s.add(0x004B, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		s.loopSleep = args[0]
		return runtime.StatusOK, nil
	})

	// 004C v: v = that ms.
	s.add(0x004C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, s.loopSleep))
	})

	// 050A to, from, ms, flags: the screen goes from surface from (bit 31:
	// the grey from&0xFF) to surface to over ms, painted at each step. The
	// engine waits in its own loop; here the task waits a frame at a time.
	// Every engine keeps 050A, so this is a plain registration shared with
	// 050C's timing table.
	s.add(0x050A, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 4)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		to, from, ms := args[0], args[1], args[2]
		t, waited, err := s.crossfadeT(task.Slot, ms)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if err := crossfadeSurfaces(m, from, to, t); err != nil {
			return runtime.StatusScriptError, err
		}
		m.InvalidateWindow()
		m.ShowFrame()
		if waited {
			return runtime.StatusWait, nil
		}
		return runtime.StatusOK, nil
	})

	// ---- Register234 (<236) ----

	// 0190 name: the game folder's DLL loaded, the one before freed. The
	// player loads no DLL and answers as loaded.
	s.addRange(0, 235, 0x0190, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		_, err := values(m, task, instruction, 1)
		return finish(err)
	})

	// 0A29 text / 0A2A text: paths of the engine's / SetCurrentDirectoryA.
	// The player's files are found from the game folder whatever the
	// current directory, so both evaluate and do nothing (native's 0A2A
	// failure return is not kept by this port, as native answers 0).
	s.addRange(0, 235, 0x0A29, evalOne)
	s.addRange(0, 235, 0x0A2A, evalOne)

	// 073A v: v = DirectShow is there. The player decodes movies itself.
	s.addRange(0, 235, 0x073A, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 1))
	})

	// 0654 v: an engine setting (0x686A2C) the player has no use for.
	s.addRange(0, 235, 0x0654, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		m.SetEngineGlobal(0x686A2C, args[0])
		return runtime.StatusOK, nil
	})

	// 06E0 s, v: the stream's volume as DirectSound takes it (hundredths
	// of a dB), not 06DF's 0..100. Mediaops' base handler is exactly this,
	// so the <236 wrapper delegates to it (captured at Register time).
	s.addRange(0, 235, 0x06E0, delegateOrEval(s.m.HandlerFor(0x06E0), 2))

	// 06DD and 06DE share the media package's stream state. The media
	// handlers choose the old timer semantics from the machine version.
	s.addRange(0, 235, 0x06DD, delegateOrEval(s.m.HandlerFor(0x06DD), 3))
	s.addRange(0, 235, 0x06DE, delegateOrEval(s.m.HandlerFor(0x06DE), 3))

	// 0580 seconds: the window movie put at that time. The player's movies
	// do not seek, so it is evaluated and passed over (mediaops agrees for
	// 234..239; this fills 0..233).
	s.addRange(0, 235, 0x0580, evalOne)

	// 0581 v: v = how many times the looping window movie came to its end
	// (-1 once closed). Delegates to mediaops where it registered one
	// (234..239); before that the loop count lives in mediaops' private
	// state, so the answer is the closed value -1.
	windowLoopBase := s.m.HandlerFor(0x0581)
	s.addRange(0, 235, 0x0581, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if windowLoopBase != nil {
			return windowLoopBase(m, task, instruction)
		}
		return finish(store(m, task, instruction, 0, -1))
	})

	// ---- RegisterBefore240 (<240) ----

	// FDF2/FDFC/FE06/FE10 v: an operand read, nothing done (v2.47 has
	// handlers of its own for them, not read yet in native either).
	for _, op := range []uint16{0xFDF2, 0xFDFC, 0xFE06, 0xFE10} {
		s.addRange(0, 239, op, evalOne)
	}

	// 0532 slot, file: load an MI4 picture into the table of 256 bitmaps;
	// a script error when it does not load.
	s.addRange(0, 239, 0x0532, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		name, err := m.ReadString(uint32(args[1]))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		data, ok := m.ReadScriptFile(name)
		if !ok {
			return scriptErrorf("miscops: 0532 cannot read %q", name)
		}
		picture, ok := decodeMI4(data)
		if !ok {
			return scriptErrorf("miscops: 0532 %q is not an MI4 picture", name)
		}
		s.bitmaps[args[0]&0xFF] = picture
		return runtime.StatusOK, nil
	})

	// 0533 slot: let the bitmap go (DeleteObject). A slot past 256 is a
	// script error, native's uint32 check.
	s.addRange(0, 239, 0x0533, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if uint32(args[0]) > 0x100 {
			return scriptErrorf("miscops: 0533 slot %d", args[0])
		}
		delete(s.bitmaps, args[0])
		return runtime.StatusOK, nil
	})

	// 0534 surface, slot, x, y, rop: put the bitmap into the surface at
	// (x, y), the rop copied whatever it is; for surface 0 the window
	// paints that rectangle again.
	s.addRange(0, 239, 0x0534, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 5)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		target, slot, x, y := args[0], args[1], args[2], args[3]
		surface := target
		if uint32(target) >= 0xFFFF {
			surface = target - 0x30000
		}
		picture, found := s.bitmaps[slot]
		if !found || surface < 0 || surface >= surfaceCount {
			return scriptErrorf("miscops: 0534 surface %d slot %d", surface, slot)
		}
		if err := putPicture(m, surface, picture, x, y); err != nil {
			return runtime.StatusScriptError, err
		}
		if target == 0 {
			m.InvalidateRect(render.RectOf(int(x), int(y), picture.width, picture.height))
		}
		return runtime.StatusOK, nil
	})

	// 07BE: WaitMessage — the task waits for the next frame.
	s.addRange(0, 239, 0x07BE, func(m *runtime.Machine, _ *vm.Task, _ *vm.Instruction) (runtime.Status, error) {
		m.ShowFrame()
		return runtime.StatusWait, nil
	})
}

// evalOne evaluates the first operand and drops it (the read-only handlers).
func evalOne(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	_, err := values(m, task, instruction, 1)
	return finish(err)
}

// delegateOrEval forwards to a base handler captured at Register time, or
// evaluates n operands when none was captured — the wrapping form for
// opcodes whose Go base semantics already match the old-engine ones.
func delegateOrEval(base runtime.Handler, operands int) func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
	return func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if base != nil {
			return base(m, task, instruction)
		}
		_, err := values(m, task, instruction, operands)
		return finish(err)
	}
}

// crossfadeT is 050A/050C's shared timing (m_crossfades): the slot's fade
// start is kept on its first step, t is the part of ms passed out of 255,
// and the slot must wait while t < 255. The entry is dropped at the end.
func (s *state) crossfadeT(slot int, ms int32) (t int32, waited bool, err error) {
	start, found := s.crossfades[slot]
	if !found {
		start = s.now()
		s.crossfades[slot] = start
	}
	passed := s.now() - start
	if ms <= 0 || passed >= uint32(ms) {
		delete(s.crossfades, slot)
		return 255, false, nil
	}
	return int32(int64(passed) * 255 / int64(ms)), true, nil
}

// putPicture copies a BGR picture into a surface at (x, y), clipped (24- or
// 32-bit surfaces), as ScnVm::PutPicture does.
func putPicture(m *runtime.Machine, surface int32, picture mi4Bitmap, x, y int32) error {
	field := func(f int) (uint32, error) { return m.SurfaceField(int(surface), f) }
	pixels, err := field(2)
	if err != nil {
		return err
	}
	swU, err := field(7)
	if err != nil {
		return err
	}
	shU, err := field(8)
	if err != nil {
		return err
	}
	bits, err := field(9)
	if err != nil {
		return err
	}
	pitch, err := field(10)
	if err != nil {
		return err
	}
	sw, sh := int32(swU), int32(shU)
	bpp := int32(bits >> 3)
	if pixels == 0 || bpp < 3 {
		return nil
	}
	x0 := max(int32(0), -x)
	x1 := min(int32(picture.width), sw-x)
	if x1 <= x0 {
		return nil
	}
	line := make([]byte, int(x1-x0)*int(bpp))
	for row := max(int32(0), -y); row < int32(picture.height) && y+row < sh; row++ {
		for col := x0; col < x1; col++ {
			src := int(row)*picture.width*3 + int(col)*3
			dst := int(col-x0) * int(bpp)
			line[dst] = picture.bgr[src]
			line[dst+1] = picture.bgr[src+1]
			line[dst+2] = picture.bgr[src+2]
		}
		address := vm.Add32(pixels, uint32(y+row)*pitch+uint32(x+x0)*uint32(bpp))
		if err := m.WriteBytes(address, line); err != nil {
			return fmt.Errorf("miscops: 0534 write: %w", err)
		}
	}
	return nil
}
