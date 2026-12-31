package vm

// RunSystem models Game.exe's run/run_stack pipeline (category 22).
//
// The session composites queued PalEffectEx requests using the VM clock.
type RunSystem struct {
	// StackEnabled is set by run_stack(1).
	StackEnabled bool
	// PendingKind is 0 none, 1 effect, 2 no-wait.
	PendingKind     int32
	PendingEffectID int32
	PendingArg1     int32
	PendingArg2     int32
	// EffectActive reports whether a transition is running.
	EffectActive bool
	EffectID int32
	EffectArg int32
	EffectSerial uint32
	// LastRunTimeMS and LastRunArg1 mirror the native run-timing fields.
	LastRunTimeMS uint32
	LastRunArg1   int32
	// NoWaitLatch records run_no_wait.
	NoWaitLatch bool
}

// skipState is the cached GetSkipState value. The session refreshes it from
// the host playback modes before each slice; a handler that runs without input
// access reads the same value the native per-frame poll would have seen.
func (m *Machine) skipState() int32 { return m.SkipState }

// runExt ports category 22.
func (m *Machine) runExt(index uint16) Outcome {
	switch index {
	case 0: // run(effect_id, duration_ms, effect_arg)
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome()
		}
		effectID, duration, arg := args[0], args[1], args[2]
		if effectID < 0 || effectID > 100 {
			return valueOutcome(0)
		}
		if m.Run.StackEnabled {
			m.Run.PendingKind = 1
			m.Run.PendingEffectID = effectID
			m.Run.PendingArg1 = duration
			m.Run.PendingArg2 = arg
			return valueOutcome(1)
		}
		if effectID != 0 && m.skipState() != 0 {
			// Skip mode drops the transition entirely and does not wait.
			m.startTransition(0, duration, 0)
			return valueOutcome(1)
		}
		m.startTransition(effectID, duration, arg)
		if effectID != 0 && duration > 0 {
			return waitOutcome(1, Wait{Kind: WaitTime, N: duration})
		}
		return valueOutcome(1)
	case 1: // run_no_wait
		if m.Run.StackEnabled {
			m.Run.PendingKind = 2
		} else {
			m.Run.NoWaitLatch = true
		}
		return valueOutcome(1)
	case 2: // run_stack(enabled)
		args := m.popArgs(1)
		enabled := int32(0)
		if len(args) > 0 {
			enabled = args[0]
		}
		m.Run.StackEnabled = enabled != 0
		if !m.Run.StackEnabled {
			switch m.Run.PendingKind {
			case 1:
				m.startTransition(m.Run.PendingEffectID, m.Run.PendingArg1, m.Run.PendingArg2)
			case 2:
				m.Run.NoWaitLatch = true
			}
		}
		m.Run.PendingKind = 0
		return valueOutcome(1)
	}
	return skipOutcome()
}


// startTransition increments a serial because two scripts can request the
// same effect during one PAL clock sample.
func (m *Machine) startTransition(id, duration, arg int32) {
	m.Run.EffectActive = id != 0 && m.System.EffectEnabled != 0
	m.Run.EffectID = id
	m.Run.EffectArg = arg
	m.Run.EffectSerial++
	m.Run.LastRunTimeMS = m.TimeMS
	m.Run.LastRunArg1 = duration
}
