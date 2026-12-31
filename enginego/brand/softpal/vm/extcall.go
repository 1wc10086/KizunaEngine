package vm

import "kizuna/enginego/brand/softpal/script"

// extKey is one extcall coordinate. The pair is the unit of dispatch,
// metadata lookup and signature lookup.
type extKey struct {
	category uint16
	index    uint16
}

// outcomeKind classifies what an extcall handler did.
type outcomeKind uint8

const (
	// outContinue means the handler ran without producing a value.
	outContinue outcomeKind = iota
	// outValue means the handler produced the value written to the extcall
	// destination slot.
	outValue
	// outYield ends this VM slice without a wait (native control return).
	outYield
	// outWait parks the script on a host-owned wait.
	outWait
	// outSkip means no handler exists: pop the audited argument count, write
	// zero and continue, exactly like a null native dispatch entry.
	outSkip
	// outBlock means a recognised handler refused to continue; the VM stops
	// with an unsupported-extcall status instead of corrupting state.
	outBlock
)

// Outcome is the result of one extcall handler.
type Outcome struct {
	kind     outcomeKind
	value    int32
	hasValue bool
	wait     Wait
}

func continueOutcome() Outcome     { return Outcome{kind: outContinue} }
func valueOutcome(v int32) Outcome { return Outcome{kind: outValue, value: v, hasValue: true} }
func yieldOutcome(v int32) Outcome { return Outcome{kind: outYield, value: v, hasValue: true} }
func yieldNoValueOutcome() Outcome { return Outcome{kind: outYield} }
func waitOutcome(v int32, w Wait) Outcome {
	return Outcome{kind: outWait, value: v, hasValue: true, wait: w}
}
func skipOutcome() Outcome  { return Outcome{kind: outSkip} }
func blockOutcome() Outcome { return Outcome{kind: outBlock} }

// popArgs removes count values from the value stack, newest first. It mirrors
// pop_ext_args: handlers see args[0] as the last value pushed by the script.
func (m *Machine) popArgs(count int) []int32 {
	available := count
	if available > len(m.Stack) {
		available = len(m.Stack)
	}
	args := make([]int32, 0, available)
	for i := 0; i < available; i++ {
		args = append(args, m.Stack[len(m.Stack)-1])
		m.Stack = m.Stack[:len(m.Stack)-1]
	}
	return args
}

// argsSourceOrder reverses popped args into script source order, so
// result[0] is the first argument the script wrote. Handlers that model a
// function signature use this to avoid off-by-one argument bugs.
func argsSourceOrder(args []int32, n int) []int32 {
	ordered := make([]int32, n)
	dst := 0
	for i := len(args) - 1; i >= 0 && dst < n; i-- {
		ordered[dst] = args[i]
		dst++
	}
	return ordered
}

// extArg reads a 1-based argument from the packed argument stack. It is the
// Go form of extcall_arg, used by handlers that read arguments without
// popping them.
func (m *Machine) extArg(lo int) int32 {
	depth := len(m.ArgumentStack)
	if lo == 0 || lo > depth {
		return 0
	}
	return m.ArgumentStack[depth-lo]
}

// dispatchExt routes one extcall to its subsystem. Each subsystem reports
// handled=false when it has no handler, and the next layer tries.
func (m *Machine) dispatchExt(key extKey, a *Assets) Outcome {
	switch {
	case key.category == 2 && key.index == 47:
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome()
		}
		m.Text.AnimationMode, m.Text.AnimationConfigured = args[0], true
		m.Text.AnimationFade, m.Text.AnimationSpaces = args[1] != 0, args[2] != 0
		m.Text.Dirty = true
		return continueOutcome()
	case key.category == 14 && (key.index == 21 || key.index == 24):
		return m.historyIconExt(key.index, a)
	case key.category == 18 && key.index == 89:
		return valueOutcome(boolToI32(m.HostTouch))
	case key.category == 18 && key.index == 91:
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome()
		}
		m.System.TouchEnabled = args[0] != 0
		return continueOutcome()
	case key.category == 18 && key.index == 54:
		m.Save.Armed = true
		if a.SaveCheckpoint != nil && !m.inThread {
			a.SaveCheckpoint(m, false)
		}
		m.captureHistoryCheckpoint(a)
		return continueOutcome()
	}
	if a.Registered {
		switch {
		case key.category == 5 && key.index <= 18:
			return m.registeredSEExt(key.index, a)
		case key.category == 18 && (key.index == 88 || (key.index >= 97 && key.index <= 99)):
			return m.registeredHostStatus(key.index, a)
		case key.category == 18 && key.index == 90:
			if len(m.popArgs(8)) != 8 {
				return blockOutcome()
			}
			return continueOutcome()
		case key.category == 18 && key.index == 96:
			if m.HostGPURenderer {
				return valueOutcome(8)
			}
			return valueOutcome(0)
		case key.category == 18 && key.index == 127:
			return valueOutcome(int32(m.System.WindowModeChangedMS))
		case key.category == 10 && key.index >= 37 && key.index <= 39:
			return m.historyNavigationExt(key.index, a)
		case key.category == 9 && key.index == 57:
			return m.setHistoryReplayTarget()
		}
	}
	switch key.category {
	case 2:
		if out, ok := m.dispatchTextExt(key.index, a); ok {
			return out
		}
	case 3:
		if out, ok := m.dispatchSpriteExt(key.index, a); ok {
			return out
		}
	case 4, 5, 13:
		if out, ok := m.dispatchAudioExt(key.category, key.index, a); ok {
			return out
		}
	case 6:
		if out, ok := m.dispatchSelectExt(key.index, a); ok {
			return out
		}
	case 8, 12:
		if out, ok := m.dispatchButtonExt(key.category, key.index, a); ok {
			return out
		}
	case 9:
		if out, ok := m.dispatchSystemExt(key.index, a); ok {
			return out
		}
	case 14:
		if out, ok := m.historyExt(key.index, a); ok {
			return out
		}
	case 10, 15:
		if out, ok := m.dispatchSaveExt(key.category, key.index, a); ok {
			return out
		}
	case 16:
		if out := m.windowEffectExt(key.index); out.kind != outSkip {
			return out
		}
	case 19:
		if key.index <= 3 {
			return m.spriteEffectExt(key.index + 4)
		}
	case 17:
		if out := m.actionExt(key.index, a); out.kind != outSkip {
			return out
		}
	case 18:
		if out, ok := m.dispatchFileExt(key.index, a); ok {
			return out
		}
	case 7:
		return m.dispatchWaitExt(key.index)
	case 23:
		// The registered primary wait aliases reuse legacy message slots.
		if a.Registered && key.index <= 2 {
			return m.dispatchWaitExt(key.index)
		}
		if out := m.messageExt(key.index, a); out.kind != outSkip {
			return out
		}
	case 11:
		if out, ok := m.movieExt(key.index, a); ok {
			return out
		}
	case 20:
		if out := m.randomExt(key.index); out.kind != outSkip {
			return out
		}
	case 22:
		if key.index >= 4 && key.index <= 7 {
			return m.spriteEffectExt(key.index)
		}
		if out := m.runExt(key.index); out.kind != outSkip {
			return out
		}
	case 21:
		if out := m.threadExt(key.index, a); out.kind != outSkip {
			return out
		}
	}
	// Name-based fallbacks: several coordinates in different categories share
	// one native handler name, so the name is the stable identity.
	if out, ok := m.dispatchNamedExt(key, a); ok {
		return out
	}
	return skipOutcome()
}

// dispatchNamedExt handles extcalls whose native identity is their name
// rather than one category number (aliases across categories).
func (m *Machine) dispatchNamedExt(key extKey, a *Assets) (Outcome, bool) {
	switch scriptExtName(key) {
	case "set_voice_info":
		return m.voiceConfigExt(4, a), true
	case "voice_info_enable":
		return m.voiceConfigExt(7, a), true
	case "voice_autopan_initialize":
		return m.voiceConfigExt(14, a), true
	case "voice_autopan_enable":
		return m.voiceConfigExt(15, a), true
	case "set_voice_autopan_size_over":
		return m.voiceConfigExt(16, a), true
	case "is_voice_autopan_enable":
		return m.voiceConfigExt(17, a), true
	case "skip_set":
		return m.systemExt(0, a)
	case "skip_is":
		return m.systemExt(1, a)
	case "auto_set":
		return m.systemExt(2, a)
	case "auto_is":
		return m.systemExt(3, a)
	case "auto_set_speed":
		return m.systemExt(4, a)
	case "auto_get_time":
		return m.systemExt(5, a)
	case "effect_stop", "effect_stop_skip":
		return m.windowEffectExt(0), true
	case "fx_effect_cls":
		return m.spriteEffectExt(4), true
	case "fx_raster_stop":
		return m.spriteEffectExt(5), true
	case "fx_effect_wait":
		return m.spriteEffectExt(6), true
	case "fx_raster_start":
		return m.spriteEffectExt(7), true
	case "msp_set_loop_sp_ep":
		return m.spriteMovieExt(1, a)
	case "msp_cls":
		return m.spriteMovieExt(2, a)
	case "msp_wait":
		return m.spriteMovieExt(3, a)
	case "msp_lock":
		return m.spriteMovieExt(4, a)
	case "msp_unlock":
		return m.spriteMovieExt(5, a)
	case "msp_play":
		return m.spriteMovieExt(6, a)
	case "msp_stop":
		return m.spriteMovieExt(7, a)
	case "create_thread":
		return m.threadExt(0, a), true
	case "exit_thread":
		return m.threadExt(1, a), true
	case "suspend_thread":
		return m.threadExt(2, a), true
	case "get_thread":
		return m.threadExt(3, a), true
	case "movie_play":
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		name, ok := m.resolveResourceString(args[0], a)
		if !ok {
			return continueOutcome(), true
		}
		// The newer wrapper accepts an explicit suffix and strips it; PAL
		// itself takes the bare name and probes WMV/MPG/AVI.
		if m.Registered {
			if dot := lastDotNotPath(name); dot >= 0 {
				name = name[:dot]
			}
		}
		if a.ResourceExists != nil {
			if name = movieResource(name, a.ResourceExists); name == "" {
				return continueOutcome(), true
			}
		}
		if !m.RequestMovie(name, args[1]) {
			return continueOutcome(), true
		}
		// The host must see the request before the following instruction.
		return yieldNoValueOutcome(), true
	}
	return Outcome{}, false
}

// scriptExtName looks a coordinate up in the generated name table.
func scriptExtName(key extKey) string {
	return script.ExtName(key.category, key.index)
}

// lastDotNotPath returns the index of the last '.' that is not part of a
// directory component, or -1.
func lastDotNotPath(name string) int {
	for i := len(name) - 1; i >= 0; i-- {
		switch name[i] {
		case '/', '\\':
			return -1
		case '.':
			return i
		}
	}
	return -1
}
