package vm

import (
	"math"
	"math/bits"
	"slices"
)

// RasterEffect keeps the two native ramps and their shared PAL phase clock.
// Stopping restarts at full amplitude even if the entry ramp is incomplete.
type RasterEffect struct {
	State int32
	Started, Duration, Period uint32
	Horizontal, Vertical float32
	Phase, X, Y float32
}

func newRaster(x, y, duration int32, now uint32) RasterEffect {
	return RasterEffect{
		State: 1, Started: now, Duration: uint32(duration), Period: uint32(duration),
		Horizontal: float32(uint32(x))*0.01, Vertical: float32(uint32(y))*0.01,
	}
}

func (fx *RasterEffect) stop(duration, now uint32) {
	fx.State, fx.Duration, fx.Started = 2, duration, now
}

func (fx *RasterEffect) tick(now uint32, clock *uint32, clockSet *bool) {
	if fx.State == 0 {
		return
	}
	elapsed := now-fx.Started
	progress := float32(1)
	if elapsed < fx.Duration {
		progress = float32(elapsed)/float32(fx.Duration)
	}
	if fx.State == 2 {
		if elapsed >= fx.Duration {
			*fx = RasterEffect{}
			return
		}
		progress = 1-progress
	}
	if !*clockSet {
		*clock, *clockSet = now, true
	}
	if phase := now-*clock; phase < fx.Period {
		fx.Phase = float32(phase)/float32(fx.Period)
	} else {
		fx.Phase, *clock = 1, now
	}
	fx.X, fx.Y = fx.Horizontal*progress, fx.Vertical*progress
}

type windowFlash struct {
	Color uint32
	Started, Duration uint32
}

type windowShake struct {
	X, Y, Phase int32
	Started, Duration uint32
}

type WindowEffects struct {
	Flash windowFlash
	Shake windowShake
	Raster RasterEffect
	RasterDepth int32
	RasterClock uint32
	RasterClockSet bool
}

func (m *Machine) windowEffectExt(index uint16) Outcome {
	switch index {
	case 0:
		args := m.popArgs(2)
		flags, duration := int32(0x1d), uint32(0)
		if len(args) > 0 {
			flags = args[0]
		}
		if len(args) > 1 && m.SkipState == 0 {
			duration = uint32(max(0, args[1]))
		}
		if flags&1 != 0 && m.Run.EffectActive {
			m.Run.EffectActive = false
			m.Run.EffectSerial++
		}
		if flags&4 != 0 {
			m.Effects.Shake = windowShake{}
		}
		if flags&8 != 0 {
			m.Effects.Flash = windowFlash{}
		}
		if flags&16 != 0 && m.Effects.Raster.State == 1 {
			m.Effects.Raster.stop(duration, m.TimeMS)
		}
	case 1, 2:
		args := m.popArgs(4)
		args = append(args, make([]int32, 4-len(args))...)
		if m.System.EffectEnabled == 0 {
			return valueOutcome(1)
		}
		if index == 1 {
			m.Effects.Shake = windowShake{X: args[0], Y: args[1], Phase: args[3], Started: m.TimeMS, Duration: uint32(max(1, args[2]))}
		} else {
			color := uint32(clampI32(args[0], 0, 255))<<16 | uint32(clampI32(args[1], 0, 255))<<8 | uint32(clampI32(args[2], 0, 255))
			m.Effects.Flash = windowFlash{Color: color, Started: m.TimeMS, Duration: uint32(max(1, args[3]))}
		}
	case 5:
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome()
		}
		if m.Effects.Raster.State == 0 {
			m.Effects.RasterDepth = spritePriority(args[0], m.Sprites.priorityCursor)
			m.Effects.Raster = newRaster(args[1], args[2], args[3], m.TimeMS)
		}
		return waitOutcome(1, Wait{Kind: WaitFrame, N: 1})
	default:
		return skipOutcome()
	}
	return valueOutcome(1)
}

func (m *Machine) spriteEffectExt(index uint16) Outcome {
	count := 1
	if index == 5 {
		count = 2
	} else if index == 7 {
		count = 4
	}
	args := m.popArgs(count)
	if len(args) != count {
		return blockOutcome()
	}
	if fx := m.spriteRaster(args[0]); fx != nil {
		switch index {
		case 4:
			*fx = RasterEffect{}
		case 5:
			fx.stop(uint32(args[1]), m.TimeMS)
		case 6:
			if fx.State != 0 && m.SkipState == 0 {
				return waitOutcome(1, Wait{Kind: WaitSpriteFx, N: args[0]})
			}
		case 7:
			if fx.State == 0 {
				*fx = newRaster(args[1], args[2], args[3], m.TimeMS)
			}
		}
	}
	return valueOutcome(1)
}

func (m *Machine) spriteRaster(slot int32) *RasterEffect {
	if sp := m.spriteAt(slot); sp != nil {
		return &sp.Raster
	}
	if uint32(slot)&0x0f000000 == 0x02000000 {
		if btn := m.Buttons.Get(int32(uint32(slot)>>20&15), slot&0xffff); btn != nil {
			return &btn.Raster
		}
	}
	return nil
}

func (m *Machine) SpriteFxWaitReady(slot int32) bool {
	fx := m.spriteRaster(slot)
	return m.Input.ClickPush || fx == nil || fx.State == 0
}

func (m *Machine) tickRasterEffects() {
	e := &m.Effects
	e.Raster.tick(m.TimeMS, &e.RasterClock, &e.RasterClockSet)
	var slots []int32
	for slot, sp := range m.Sprites.slots {
		if sp.Raster.State != 0 {
			slots = append(slots, slot)
		}
	}
	slices.Sort(slots)
	for _, slot := range slots {
		m.Sprites.slots[slot].Raster.tick(m.TimeMS, &e.RasterClock, &e.RasterClockSet)
	}
	for _, key := range m.Buttons.order {
		btn := m.Buttons.buttons[key]
		btn.Raster.tick(m.TimeMS, &e.RasterClock, &e.RasterClockSet)
	}
}

func (e WindowEffects) FlashColor(now uint32) (uint32, float32) {
	elapsed := now-e.Flash.Started
	if elapsed >= e.Flash.Duration {
		return 0, 0
	}
	return e.Flash.Color, 1-float32(elapsed)/float32(e.Flash.Duration)
}

func (e WindowEffects) ShakeOffset(now uint32) (int32, int32) {
	shake := e.Shake
	elapsed := now-shake.Started
	if elapsed >= shake.Duration {
		return 0, 0
	}
	remaining := 1-float32(elapsed)/float32(shake.Duration)
	seed := uint32(shake.Phase) + (elapsed/33)*0x9e3779b9 + bits.RotateLeft32(shake.Started, 7)
	return shakeSample(seed, shake.X, remaining), shakeSample(seed^0xa5a55a5a, shake.Y, remaining)
}

func shakeSample(seed uint32, amplitude int32, remaining float32) int32 {
	span := int64(min(math.Round(math.Abs(float64(amplitude))*float64(remaining)), float64(math.MaxInt32/2)))
	seed ^= seed>>16
	seed *= 0x7feb352d
	seed ^= seed>>15
	seed *= 0x846ca68b
	seed ^= seed>>16
	return int32(int64(seed)%(span*2+1)-span)
}
