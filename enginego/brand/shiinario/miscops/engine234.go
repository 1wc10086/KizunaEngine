package miscops

import (
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerEngine234 ports ScnVm.Engine234.cpp's plain registrations for
// engine v2.34, and the PolledOld loop for the old engines (<236). 0028's
// SleepOld and the 03BB/03BC/03BE stopwatch already live in the runtime core
// with the same semantics, and 04BD's sprite layout is the runtime's, so
// none of them is re-registered here.
func (s *state) registerEngine234() {
	// 0A28 buffer: the game's folder (DataPath), '\' at its end — scripts
	// append "save\system.bin" and the like.
	s.add(0x0A28, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(m.WriteString(uint32(args[0]), []byte(m.DataPath())))
	})

	// 0A5C v: v = the engine draws with MMX. The x86 routines run here, so
	// the answer is yes.
	s.add(0x0A5C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 1))
	})

	// 0502 ms, level: the screen fades from the level it is at (0500) to
	// level over ms, from surface 1 as 0500 shows it. The engine loops
	// inside the opcode; here the task waits a frame at a time (StatusWait
	// rewinds it to this instruction, as native returns 3).
	s.add(0x0502, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		ms, to := args[0], args[1]
		fade, found := s.fades234[task.Slot]
		if !found {
			from := int32(255)
			if level := m.EngineGlobalOr(0x4880D8, 256); level >= 0 && level <= 255 {
				from = level
			}
			fade = fade234State{start: s.now(), from: from, to: clampInt32(to, 0, 255)}
			s.fades234[task.Slot] = fade
		}
		elapsed := s.now() - fade.start
		done := ms <= 0 || elapsed >= uint32(ms)
		level := fade.to
		if !done {
			level = fade.from + int32(int64(fade.to-fade.from)*int64(elapsed)/int64(ms))
		}
		m.SetEngineGlobal(0x4880D8, level)
		showAtLevelSurface(m, 1, level)
		m.InvalidateWindow()
		m.ShowFrame()
		if !done {
			return runtime.StatusWait, nil
		}
		delete(s.fades234, task.Slot)
		return runtime.StatusOK, nil
	})

	s.registerPolledOld()
}

// showAtLevelSurface is ScnVm::ShowAtLevel: surface 0 becomes surface source
// at a brightness of 0..255 (0 black, 255 a copy). Native works on the raw
// surface bytes at any depth; the render helper is 24-bit only, the same
// limit the runtime's own 0500 has.
func showAtLevelSurface(m *runtime.Machine, source int, level int32) {
	dst, err := m.Surface(0)
	if err != nil || dst == nil {
		return
	}
	src, err := m.Surface(source)
	if err != nil || src == nil {
		return
	}
	if !render.ShowAtLevel(dst, src, int(level)) {
		return
	}
	_ = m.StoreSurface(0, dst)
}

func clampInt32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// registerPolledOld installs PolledOld (ScnVm.Engine234.cpp:11-48) for the
// old engines: the later handler of each polled opcode is saved first
// (m_polledLater), then the wrapper takes its place below v2.36.
func (s *state) registerPolledOld() {
	for _, op := range []uint16{0x0456, 0x0458, 0x03BD, 0x03BC, 0x03B6, 0x05B9, 0x06E8} {
		op := op
		base := s.m.HandlerFor(op)
		if base == nil {
			// Nothing to wrap (05B9/06E8 live in mediaops, registered
			// before miscops in the session): the opcode stays unhandled
			// rather than waiting forever on a missing reader.
			continue
		}
		s.addRange(0, 235, op, s.polledOld(op, base))
	}
}

// polledOld is the wrapper: a task that reads the mouse or the time twice in
// one frame waits for the next frame at the second read, where it re-reads
// fresh — native returns 3 with PC rewound and FrameShown set, it does not
// replay a cached value. 03BD is special: in one frame, a read in a later
// round than the first, or again at the same PC in the same round, waits;
// two places in one round give the same time. Every other opcode waits at
// its second read by the same slot in the frame, at any PC.
func (s *state) polledOld(op uint16, base runtime.Handler) func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
	return func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		frame := m.FrameNumber()
		wait := false
		if op == 0x03BD {
			read := s.clocks234[task.Slot]
			if read == nil {
				read = &clock234State{pcs: make(map[uint32]bool)}
				s.clocks234[task.Slot] = read
			}
			rounds := m.Rounds()
			wait = read.frame == frame && (read.round != rounds || read.pcs[task.Current])
			if !wait {
				if read.frame != frame || read.round != rounds {
					read.frame = frame
					read.round = rounds
					read.pcs = make(map[uint32]bool)
				}
				read.pcs[task.Current] = true
			}
		} else {
			key := polledKey{slot: task.Slot, op: op}
			if seen, ok := s.polled[key]; ok && seen == frame {
				wait = true
			} else {
				s.polled[key] = frame
			}
		}
		if wait {
			m.ShowFrame()
			return runtime.StatusWait, nil
		}
		return base(m, task, instruction)
	}
}
