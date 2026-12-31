// SPDX-License-Identifier: MPL-2.0

package session

import (
	"math"
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

type counter struct {
	elapsed, start, end, duration int64
	running, real, frame, loop    bool
}

func (c *counter) value() int64 {
	if !c.frame {
		return c.elapsed
	}
	span := c.end - c.start
	if c.duration <= 0 || span == 0 {
		return c.end
	}
	if c.loop {
		// A full frame duration advances by exactly span, so reducing the
		// clock before multiplication preserves the modulo for either sign.
		return c.start + span*(c.elapsed%c.duration)/c.duration
	}
	if c.elapsed >= c.duration {
		return c.end
	}
	return min(max(c.start+span*c.elapsed/c.duration, min(c.start, c.end)), max(c.start, c.end))
}

func (c *counter) set(value int64) {
	if !c.frame {
		c.elapsed = value
		return
	}
	if c.start == c.end {
		c.elapsed = 0
		return
	}
	elapsed := (value - c.start) * c.duration / (c.end - c.start)
	end := c.duration
	if c.loop {
		end--
	}
	// This is the original branch order when a script sets a value on a
	// zero-duration loop: clamp the low side before checking the high side.
	if elapsed < 0 {
		c.elapsed = 0
	} else {
		c.elapsed = min(elapsed, end)
	}
}

func (c *counter) tick(game, real int64) {
	if c.running {
		delta := game
		if c.real {
			delta = real
		}
		c.elapsed = min(math.MaxInt64-delta, c.elapsed) + delta
	}
	if c.frame && !c.loop && c.elapsed >= c.duration {
		c.running = false
	}
}

type counterThreshold struct {
	index        int
	value        int64
	key, returns bool
	// list 非 nil 时等待读 EXCALL 本地列表（转发期间登记，见 excall.go）。
	list *[]counter
}

func (h *hostBridge) counterCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) == 2 && chain[1] == vm.ELM_COUNTERLIST_GET_SIZE {
		h.StackPush(vm.IntValue(int64(len(h.counters))))
		return true
	}
	if len(chain) < 3 || len(chain) > 4 || chain[1] != vm.ElmArray {
		return false
	}
	index := int(max(0, chain[2]))
	if index >= 1<<16 {
		return false
	}
	if missing := index + 1 - len(h.counters); missing > 0 {
		h.counters = append(h.counters, make([]counter, missing)...)
	}
	c := &h.counters[index]
	if len(chain) == 3 {
		if meta.AlID == 1 && len(args) > 0 {
			c.set(intArg(args, 0))
		} else if meta.RetForm == int64(vm.FM_COUNTER) {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
			return true
		} else {
			h.StackPush(vm.IntValue(c.value()))
			return true
		}
	} else {
		switch op := chain[3]; op {
		case vm.ELM_COUNTER_SET:
			c.set(intArg(args, 0))
		case vm.ELM_COUNTER_GET:
			h.StackPush(vm.IntValue(c.value()))
			return true
		case vm.ELM_COUNTER_RESET:
			*c = counter{}
		case vm.ELM_COUNTER_START, vm.ELM_COUNTER_START_REAL:
			*c = counter{running: true, real: op == vm.ELM_COUNTER_START_REAL}
		case vm.ELM_COUNTER_START_FRAME, vm.ELM_COUNTER_START_FRAME_REAL,
			vm.ELM_COUNTER_START_FRAME_LOOP, vm.ELM_COUNTER_START_FRAME_LOOP_REAL:
			*c = counter{
				start: intArg(args, 0), end: intArg(args, 1), duration: intArg(args, 2),
				running: true, frame: true,
				real: op == vm.ELM_COUNTER_START_FRAME_REAL || op == vm.ELM_COUNTER_START_FRAME_LOOP_REAL,
				loop: op == vm.ELM_COUNTER_START_FRAME_LOOP || op == vm.ELM_COUNTER_START_FRAME_LOOP_REAL,
			}
		case vm.ELM_COUNTER_STOP:
			c.running = false
		case vm.ELM_COUNTER_RESUME:
			c.running = true
		case vm.ELM_COUNTER_WAIT, vm.ELM_COUNTER_WAIT_KEY:
			h.counterWait = counterThreshold{
				index: index, value: intArg(args, 0), key: op == vm.ELM_COUNTER_WAIT_KEY,
				returns: op == vm.ELM_COUNTER_WAIT_KEY && meta.RetForm != int64(vm.FM_VOID),
			}
			h.waitKind = waitCounter
			h.blockGen++
			return true
		case vm.ELM_COUNTER_CHECK_VALUE:
			h.StackPush(vm.IntValue(boolInt(c.value() >= intArg(args, 0))))
			return true
		case vm.ELM_COUNTER_CHECK_ACTIVE:
			h.StackPush(vm.IntValue(boolInt(c.running)))
			return true
		default:
			return false
		}
	}
	h.StackPush(vm.IntValue(0))
	return true
}

func (h *hostBridge) tickCounters(now time.Time) {
	if h.counterClock.IsZero() {
		h.counterClock = now
		return
	}
	real := now.Sub(h.counterClock).Milliseconds()
	if real <= 0 {
		return
	}
	h.counterClock = h.counterClock.Add(time.Duration(real) * time.Millisecond)
	game := real
	if h.scriptSkipping() {
		game *= 32
	}
	if !h.timeStop && !h.counterTimeStop {
		for i := range h.counters {
			h.counters[i].tick(game, real)
		}
	}
	// EXCALL 本地计数器按原版 eng_frame.cpp 始终推进（不受 TIME_STOP/
	// COUNTER_TIME_STOP 门控），否则配置菜单里的计数动画会随正文一起冻住。
	for _, sel := range []int32{0, 1} {
		cl := h.excallCounters(sel)
		for i := range *cl {
			(*cl)[i].tick(game, real)
		}
	}
	if h.waitKind == waitCounter {
		list := h.counterWait.list
		if list == nil {
			list = &h.counters
		}
		if h.counterWait.index >= 0 && h.counterWait.index < len(*list) &&
			(*list)[h.counterWait.index].value() >= h.counterWait.value {
			h.completeCounterWait(0)
		}
	}
}

func (h *hostBridge) completeCounterWait(result int64) {
	h.waitKind = waitNone
	h.blockGen++
	if h.counterWait.returns {
		h.StackPush(vm.IntValue(result))
	}
	h.counterWait = counterThreshold{}
}
