package sysenv

import (
	"math"
	"time"
)

// ClockMode selects what drives a Clock.
type ClockMode int

const (
	// ClockReal reads the wall clock.
	ClockReal ClockMode = iota
	// ClockVirtual only moves with Advance (headless tools and tests).
	ClockVirtual
)

// Clock is milliseconds since the interpreter started, either from the wall
// clock or advanced explicitly.
type Clock struct {
	Mode  ClockMode
	Start time.Time // real mode: the instant time is measured from
	// Millis is the current time in virtual mode.
	Millis uint64
}

// NewClock starts a wall clock now.
func NewClock() Clock { return Clock{Start: time.Now()} }

// NewVirtualClock starts a clock at an explicit time.
func NewVirtualClock(millis uint64) Clock {
	return Clock{Mode: ClockVirtual, Millis: millis}
}

// Now returns the current time in milliseconds.
//
// The zero Clock is stopped (it reads 0) until given a Start, so a zero value
// never reports time since the zero time.
func (c Clock) Now() uint64 {
	if c.Mode == ClockVirtual {
		return c.Millis
	}
	if c.Start.IsZero() {
		return 0
	}
	elapsed := time.Since(c.Start).Milliseconds()
	if elapsed < 0 {
		return 0
	}
	return uint64(elapsed)
}

// Advance moves a virtual clock; real clocks ignore it.
func (c *Clock) Advance(ms uint64) {
	if c.Mode == ClockVirtual {
		c.Millis += ms
	}
}

// TimerCount is the number of timers per layer.
const TimerCount = 256

// Unclamped timer arithmetic bounds: any elapsed time past maxUint32 already
// clamps to maxInt32 for every possible timer value.
const (
	maxInt32  = int64(1<<31 - 1)
	maxUint32 = uint64(1<<32 - 1)
)

// timerSlot is when a timer was set and to what.
type timerSlot struct {
	setAt uint64
	value int64
}

// Timers are two layers (basic and "Ex") of 256 timers. A timer that was
// never set reads the time since the interpreter started.
type Timers struct {
	slots [2][]timerSlot
}

// NewTimers returns timers with both layers allocated.
func NewTimers() Timers {
	var timers Timers
	for layer := range timers.slots {
		timers.slots[layer] = make([]timerSlot, TimerCount)
	}
	return timers
}

// Set stores a timer value at the current time.
func (t *Timers) Set(layer int, counter int32, now uint64, value int32) {
	if layer < 0 || layer >= len(t.slots) || counter < 0 || int(counter) >= TimerCount {
		return
	}
	if t.slots[layer] == nil {
		t.slots[layer] = make([]timerSlot, TimerCount)
	}
	t.slots[layer][counter] = timerSlot{setAt: now, value: int64(value)}
}

// Read returns the timer value plus the time elapsed since it was set,
// clamped to [0, MaxInt32]. Unset timers read the elapsed engine time.
func (t Timers) Read(layer int, counter int32, now uint64) int32 {
	if layer < 0 || layer >= len(t.slots) || counter < 0 || int(counter) >= TimerCount {
		return 0
	}
	var slot timerSlot
	if slots := t.slots[layer]; slots != nil {
		slot = slots[counter]
	}
	elapsed := uint64(0)
	if now >= slot.setAt {
		elapsed = now - slot.setAt
	}
	if elapsed > maxUint32 {
		return int32(maxInt32)
	}
	value := slot.value + int64(elapsed)
	if value < 0 {
		return 0
	}
	if value > maxInt32 {
		return int32(maxInt32)
	}
	return int32(value)
}

// FrameKind is the interpolation of a FrameCounter.
type FrameKind int

const (
	FrameKindSimple FrameKind = iota
	FrameKindLoop
	FrameKindTurn
	FrameKindAccel
	FrameKindDecel
)

// FrameKindFromOpcode maps InitFrame opcodes 500-504 / 520-524 / 600-604 /
// 620-624 to their kind.
func FrameKindFromOpcode(opcode uint16) FrameKind {
	switch opcode % 10 {
	case 1:
		return FrameKindLoop
	case 2:
		return FrameKindTurn
	case 3:
		return FrameKindAccel
	case 4:
		return FrameKindDecel
	default:
		return FrameKindSimple
	}
}

// FrameCounter counts from from to to over duration ms.
//
// The value is a pure function of the elapsed time, so it does not depend on
// how often the game polls it.
type FrameCounter struct {
	kind     FrameKind
	from     int32
	to       int32
	duration uint64
	start    uint64
	// value is the value while stopped.
	value  int32
	active bool
}

// NewFrameCounter starts a counter at now.
func NewFrameCounter(kind FrameKind, from, to, duration int32, now uint64) FrameCounter {
	if duration < 0 {
		duration = 0
	}
	counter := FrameCounter{
		kind:     kind,
		from:     from,
		to:       to,
		duration: uint64(duration),
		start:    now,
		value:    from,
		active:   duration > 0 && from != to,
	}
	if duration == 0 {
		counter.value = to
	}
	return counter
}

func (c *FrameCounter) progress(now uint64) float64 {
	elapsed := uint64(0)
	if now >= c.start {
		elapsed = now - c.start
	}
	return float64(elapsed) / float64(c.duration)
}

// Read updates the stopped state and returns the current value.
func (c *FrameCounter) Read(now uint64) int32 {
	if !c.active {
		return c.value
	}
	span := float64(c.to - c.from)
	t := c.progress(now)
	var fraction float64
	switch c.kind {
	case FrameKindSimple:
		fraction = t
	case FrameKindLoop:
		fraction = t - math.Trunc(t)
	case FrameKindTurn:
		phase := math.Mod(t, 2.0)
		if phase <= 1.0 {
			fraction = phase
		} else {
			fraction = 2.0 - phase
		}
	// Accel starts slowly and speeds up, Decel the opposite; the rate
	// changes linearly from 0.9x to 1.1x (and back) of the mean speed.
	case FrameKindAccel:
		fraction = 5.0 * math.Log(1.1/(1.1-0.2*math.Min(t, 1.0))) / (5.0 * math.Log(1.1/0.9))
	case FrameKindDecel:
		fraction = 5.0 * math.Log((0.9+0.2*math.Min(t, 1.0))/0.9) / (5.0 * math.Log(1.1/0.9))
	}
	finished := (c.kind == FrameKindSimple || c.kind == FrameKindAccel || c.kind == FrameKindDecel) && t >= 1.0
	if finished {
		c.active = false
		c.value = c.to
		return c.value
	}
	value := float64(c.from) + span*fraction
	// Truncate towards the starting value, as integer counters do.
	return int32(math.Trunc(value))
}

// IsActive reports whether the counter is still running.
func (c *FrameCounter) IsActive(now uint64) bool {
	c.Read(now)
	return c.active
}

// Stop freezes the counter at value.
func (c *FrameCounter) Stop(value int32) {
	c.active = false
	c.value = value
}

// FrameCounterCount is the number of frame counters per layer.
const FrameCounterCount = 256

// FrameCounters are two layers (basic and "Ex") of frame counters.
type FrameCounters struct {
	layers [2][]FrameCounter
}

// NewFrameCounters returns frame counters with both layers allocated.
func NewFrameCounters() FrameCounters {
	var counters FrameCounters
	for layer := range counters.layers {
		counters.layers[layer] = make([]FrameCounter, FrameCounterCount)
	}
	return counters
}

// GetMut returns a counter, allocating its layer on first use.
func (f *FrameCounters) GetMut(layer int, counter int32) *FrameCounter {
	if layer < 0 || layer >= len(f.layers) || counter < 0 || int(counter) >= FrameCounterCount {
		return nil
	}
	if f.layers[layer] == nil {
		f.layers[layer] = make([]FrameCounter, FrameCounterCount)
	}
	return &f.layers[layer][counter]
}

// Set replaces a counter.
func (f *FrameCounters) Set(layer int, counter int32, value FrameCounter) {
	if slot := f.GetMut(layer, counter); slot != nil {
		*slot = value
	}
}

// Read returns the current value of a counter.
func (f *FrameCounters) Read(layer int, counter int32, now uint64) int32 {
	if slot := f.GetMut(layer, counter); slot != nil {
		return slot.Read(now)
	}
	return 0
}

// Active reports whether a counter is still running.
func (f *FrameCounters) Active(layer int, counter int32, now uint64) bool {
	slot := f.GetMut(layer, counter)
	return slot != nil && slot.IsActive(now)
}

// AnyActive reports whether any counter of the layer is still running.
func (f *FrameCounters) AnyActive(layer int, now uint64) bool {
	if layer < 0 || layer >= len(f.layers) || f.layers[layer] == nil {
		return false
	}
	for index := range f.layers[layer] {
		if f.layers[layer][index].IsActive(now) {
			return true
		}
	}
	return false
}

// ClearAll stops every counter of the layer at value.
func (f *FrameCounters) ClearAll(layer int, value int32) {
	if layer < 0 || layer >= len(f.layers) || f.layers[layer] == nil {
		return
	}
	for index := range f.layers[layer] {
		f.layers[layer][index].Stop(value)
	}
}
