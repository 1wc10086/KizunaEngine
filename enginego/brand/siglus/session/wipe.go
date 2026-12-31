// SPDX-License-Identifier: MPL-2.0

package session

import (
	"math"
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

func (h *hostBridge) wipeCommand(op int32, args []vm.Value, returns bool) bool {
	if h.s.stage == nil {
		return false
	}
	// WIPE 落在当前舞台形态（ALLOC 就绪 → EXCALL 独立舞台，否则主舞台）。
	rt := h.s.activeWipeStage()
	switch op {
	case vm.ELM_GLOBAL_WIPE_END:
		rt.EndWipe()
		return true
	case vm.ELM_GLOBAL_CHECK_WIPE:
		value := int64(0)
		if rt.Wiping() {
			value = 1
		}
		h.StackPush(vm.IntValue(value))
		return true
	case vm.ELM_GLOBAL_WAIT_WIPE:
		key := h.wipeSkipEnabled()
		for _, arg := range args {
			if n, ok := arg.AsI64(); arg.Kind == vm.VNamed && arg.Name == 0 && ok {
				if n == 0 || n == 1 {
					key = n == 1
				}
			}
		}
		h.waitForWipe(key, returns)
		return true
	}

	conf := stage.WipeConfig{DurationMS: 500, BeginLayer: math.MinInt32, EndLayer: math.MaxInt32}
	isMask := op == vm.ELM_GLOBAL_MASK_WIPE || op == vm.ELM_GLOBAL_MASK_WIPE_ALL
	isAll := op == vm.ELM_GLOBAL_WIPE_ALL || op == vm.ELM_GLOBAL_MASK_WIPE_ALL
	wait, key := true, h.wipeSkipEnabled()
	position := 0
	for _, arg := range args {
		if arg.Kind == vm.VNamed {
			continue
		}
		if isMask && position == 0 {
			conf.MaskName, _ = arg.AsStr()
		} else {
			id := position
			if isMask {
				id--
			}
			if id <= 3 {
				applyWipeArg(&conf, id, arg, &wait, &key)
			}
		}
		position++
	}
	// The guest first supplies the positional defaults, then overrides them
	// with named values. Extra positional arguments are outside the ABI.
	for _, arg := range args {
		if arg.Kind == vm.VNamed {
			applyWipeArg(&conf, int(arg.Name), arg, &wait, &key)
		}
	}
	if isAll {
		conf.EndOrder = math.MaxInt32
	}
	// BACK to FRONT happens for every WIPE, regardless of whether the
	// presenter can implement the selected effect.
	if rt != h.s.stage && h.s.stage.Wiping() {
		h.s.stage.EndWipe()
	}
	// The previous presentation packet may be missing or may precede text
	// emitted in this same script tick. Capture FRONT before BeginWipe
	// changes its objects, then use the actual joint bounds to pick NEXT text.
	h.cachedRuns = h.buildTextRuns()
	changes := rt.BeginWipe(conf, time.Now())
	h.moveWipeObjectEvents(rt != h.s.stage, changes)
	h.moveWipeMwndText(rt, rt != h.s.stage, changes.Windows)
	h.wipeWasActive = false
	h.captureWipeOldRuns(h.s.stage.JointWipeBounds(h.s.excall, h.s.stage.ExcallOrder()))
	h.textRev++
	if wait {
		h.waitForWipe(key, false)
	}
	return true
}

func (h *hostBridge) moveWipeMwndText(rt *stage.Runtime, excall bool, slots []int32) {
	for _, idx := range slots {
		back := mwndWindowKey(excall, 0, idx)
		front := mwndWindowKey(excall, 1, idx)
		next := mwndWindowKey(excall, 2, idx)
		states := h.forms.mwndTexts
		if st := states[next]; st != nil && st == h.waitMwnd {
			h.releaseRevealWait()
		}
		if st := states[front]; st != nil {
			states[next] = st
		} else {
			delete(states, next)
		}
		if st := states[back]; st != nil {
			states[front] = st
		} else {
			delete(states, front)
		}
		delete(states, back)
		if h.mwndTargetIsMainCurrent(excall, 1, idx) {
			st := h.currentMwndText()
			h.s.text, h.s.speaker = st.text, st.name
			h.messageVisible = rt.MwndIsOpen(1, idx)
		}
	}
}

func (h *hostBridge) wipeSkipEnabled() bool {
	return h.cfgGetInt(vm.ELM_SYSCOM_GET_SKIP_WIPE_ANIME_ONOFF,
		boolInt64(h.gameexeBool("CONFIG.SKIP_WIPE_ANIME.ONOFF", true))) != 0
}

func applyWipeArg(conf *stage.WipeConfig, id int, arg vm.Value, wait, key *bool) {
	if id == 3 {
		if list, ok := arg.AsList(); ok {
			conf.Options = [16]int32{}
			conf.OptionCount = min(len(conf.Options), len(list))
			for i := range conf.OptionCount {
				conf.Options[i] = int32(intArg(list, i))
			}
		}
		return
	}
	value, ok := arg.AsI64()
	if !ok {
		return
	}
	n := int32(value)
	switch id {
	case 0:
		conf.Type = n
	case 1:
		conf.DurationMS = n
	case 2:
		conf.Speed = n
	case 4:
		conf.BeginOrder = n
	case 5:
		conf.EndOrder = n
	case 6:
		conf.BeginLayer = n
	case 7:
		conf.EndLayer = n
	case 8:
		*wait = n != 0
	case 9:
		if n == 0 || n == 1 {
			*key = n == 1
		}
	case 10:
		conf.WithLowOrder = n != 0
	case 11:
		conf.StartMS = n
	}
}

func (h *hostBridge) waitForWipe(key, returns bool) {
	rt := h.s.activeWipeStage()
	if !rt.Wiping() {
		if returns {
			h.StackPush(vm.IntValue(0))
		}
		return
	}
	h.wipeWaitKey, h.wipeWaitResult = key, returns
	h.wipeWaitStage = rt
	h.waitKind = waitWipe
	h.blockGen++
	h.RequestProcBoundary(vm.ProcWipeWait)
}

func (h *hostBridge) endWipeWait(result int64) {
	h.waitKind = waitNone
	if h.wipeWaitResult {
		h.StackPush(vm.IntValue(result))
	}
	h.wipeWaitResult, h.wipeWaitKey = false, false
	h.wipeWaitStage = nil
	h.blockGen++
}
