package vm

// ThreadSystem holds the one cooperative work process exposed by SoftPAL.
// The interpreter shares scene and memory banks with the main script, while
// the worker owns its program counter, variable bank, stacks and wait.
type ThreadSystem struct {
	Point int32
	Running int32
	PC uint32
	HasPC bool
	Vars []int32
	Stack []int32
	ArgStack []int32
	CallStack []uint32
	ArgBase int32
	Wait Wait
	WaitStartMS uint32
	WaitFrames int32
}

func (m *Machine) threadExt(index uint16, a *Assets) Outcome {
	switch index {
	case 0:
		point := argsSourceOrder(m.popArgs(1), 1)[0]
		m.Thread = ThreadSystem{Point: point}
		if point > 0 {
			if pc, ok, err := a.Points.ResolveTargetPC(uint32(point)); err == nil && ok {
				m.Thread.Running = 1
				m.Thread.PC, m.Thread.HasPC = pc, true
			}
		}
		return valueOutcome(1)
	case 1:
		m.Thread = ThreadSystem{}
		return valueOutcome(1)
	case 2:
		old := m.Thread.Running
		m.Thread.Running = argsSourceOrder(m.popArgs(1), 1)[0]
		return valueOutcome(old)
	case 3:
		return valueOutcome(m.Thread.Point)
	}
	return skipOutcome()
}

// RunThread advances one bounded work-process slice per host frame, even
// while ADV is parked. Waits never replace the main script's parked state.
func (m *Machine) RunThread(a *Assets, budget int) Status {
	t := &m.Thread
	if m.Status.Kind >= StatusHalted || t.Running == 0 || !t.HasPC || m.Movie.Playing || !m.threadWaitReady() {
		return m.Status
	}
	t.Wait = Wait{}
	pc, vars, stack := m.PC, m.Vars, m.Stack
	argStack, argBase, calls := m.ArgumentStack, m.ArgumentBase, m.CallStack
	status, fault := m.Status, m.Fault
	dst, size := m.ExtcallDstRaw, m.ExtcallInstrSize

	m.PC, m.Vars, m.Stack = t.PC, t.Vars, t.Stack
	if len(m.Vars) == 0 {
		m.Vars = make([]int32, defaultVarCount)
	}
	m.ArgumentStack, m.ArgumentBase, m.CallStack = t.ArgStack, t.ArgBase, t.CallStack
	m.Status = Status{Kind: StatusRunning, PC: m.PC}
	m.inThread = true

	for i := 0; i < min(64, max(1, budget)); i++ {
		result, wait := m.step(a)
		if result == StepBlockedWithWait {
			t.Wait, t.WaitStartMS, t.WaitFrames = wait, m.TimeMS, wait.N
			break
		}
		if result != StepContinue || t.Running == 0 {
			break
		}
	}
	workerStatus := m.Status
	if workerStatus.Kind == StatusHalted {
		m.Thread = ThreadSystem{Point: t.Point}
	} else if t.HasPC {
		t.PC, t.Vars, t.Stack = m.PC, m.Vars, m.Stack
		t.ArgStack, t.ArgBase, t.CallStack = m.ArgumentStack, m.ArgumentBase, m.CallStack
	}

	m.PC, m.Vars, m.Stack = pc, vars, stack
	m.ArgumentStack, m.ArgumentBase, m.CallStack = argStack, argBase, calls
	m.Status, m.Fault = status, fault
	m.inThread = false
	m.ExtcallDstRaw, m.ExtcallInstrSize = dst, size
	switch workerStatus.Kind {
	case StatusFaulted, StatusUnsupportedCommand, StatusUnsupportedExtCall:
		return workerStatus
	default:
		return status
	}
}

func (m *Machine) threadWaitReady() bool {
	t := &m.Thread
	w := t.Wait
	elapsed := m.TimeMS-t.WaitStartMS >= uint32(max(0, w.N))
	switch w.Kind {
	case WaitFrame:
		if w.N < 0 {
			return false
		}
		if t.WaitFrames > 0 {
			t.WaitFrames--
		}
		return t.WaitFrames == 0
	case WaitTime, WaitTextReveal:
		return elapsed
	case WaitClick:
		return m.Input.ClickPush
	case WaitSoundEffect:
		return m.SoundEffectWaitReady(w.N)
	case WaitSpriteMovie:
		return m.SpriteMovieWaitReady(w.N)
	case WaitSpriteFx:
		return m.SpriteFxWaitReady(w.N)
	case WaitClickOrTime, WaitAutoClickOrTime:
		return m.Input.ClickPush || elapsed
	}
	return true
}
