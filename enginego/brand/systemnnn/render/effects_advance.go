package render

import "math"

// advanceEffect ticks one known effect. The switch order matters: effects
// that own their counter (ambient families) return early, while the trailing
// rules handle the shared count wrap-around of a few legacy effects.
func advanceEffect(l *Layer, width, height int, cursor Point) {
	switch l.Effect {
	case 12, 14, 57:
		fallingTick(l, width, height)
		return
	case 15:
		raysTick(l)
		return
	case 27, 108:
		spritesTick(l, width, height)
		return
	case 42:
		sparklesTick(l, width, height)
		return
	case 51:
		flareTick(l)
		return
	case 70:
		petalsTick(l, width, height)
		return
	case 82:
		cloudTick(l)
		return
	case 83:
		shoreTick(l)
		return
	case 85:
		speedStreakTick(l)
		return
	case 91:
		if l.EffectState.Distance < math.MaxInt32 {
			l.EffectState.Distance++
		} else {
			l.EffectState.Distance = 0
		}
		return
	case 92:
		if param(l, 6) != 0 && param(l, 1) > 0 {
			l.Count %= uint32(param(l, 1))
		}
		setParam(l, 12, int((int64(param(l, 12))+int64(param(l, 11)))%int64(maxInt(1, param(l, 10)))))
		return
	case 93:
		grassGustTick(l)
		return
	case 96:
		l.EffectState.OffsetY = int((int64(l.EffectState.OffsetY) + int64(param(l, 6))) % int64(height))
		return
	case 97:
		bathWindowTick(l, width, height, cursor)
		return
	case 104:
		tick := l.EffectState.Distance
		if tick >= 10000 {
			tick = param(l, 11)
		} else {
			tick++
		}
		l.EffectState.Distance = tick
		l.Count = uint32(maxInt(0, tick))
		return
	case 111:
		fishTick(l)
		return
	}
	switch l.Effect {
	case 98:
		advanceFace(l)
		return
	case 132:
		charaBureTick(l)
		return
	case 26:
		if l.EffectState.Distance < 100000000 {
			l.EffectState.Distance++
		} else {
			l.EffectState.Distance = 0
		}
		return
	}
	if (l.Effect == 18 || l.Effect == 39 || l.Effect == 48) && l.Count >= duration(l) {
		defeated := l.Effect == 48
		flag := param(l, 3)
		if l.Effect == 18 {
			flag = param(l, 2)
		}
		if !defeated && flag != 0 {
			l.Count = 0
		} else {
			l.Effect = 0
			l.Enabled = !defeated && l.Texture != nil
			l.EffectState = nil
		}
		return
	}
	if l.Effect == 19 && param(l, 10) != 0 {
		period := uint64(maxInt(1, param(l, 1))) * uint64(uint32(maxInt(1, param(l, 2))))
		l.Count = uint32(uint64(l.Count) % period)
		return
	}
	if l.Effect == 63 && param(l, 14) > 0 {
		l.Count %= uint32(param(l, 14))
		return
	}
	if l.Effect == 137 && l.Count >= 99999 && l.Count >= duration(l) &&
		param(l, 3) != 0 && param(l, 7) == 0 {
		l.Count = 0
		return
	}
	if l.Effect == 55 {
		scratchTick(l)
		return
	}
	if l.Effect == 109 {
		lampTick(l)
		return
	}
	if l.Effect == 22 {
		start := uint32(maxInt(0, param(l, 3)))
		if l.Count >= start {
			l.Count = (l.Count-start)%9000 + start
		}
		return
	}
	if l.Effect == 24 {
		l.EffectState.WaterCount++
		if l.EffectState.WaterCount > 1000000 {
			l.EffectState.WaterCount = 0
		}
		return
	}
	if l.Effect == 71 {
		oldFireflyTick(l, width, height)
		return
	}
	if l.Effect == 13 {
		rainTick(l, width, height)
		return
	}
	if l.Effect == 106 {
		noiseTick(l, width, height)
		return
	}
	if l.Effect == 138 {
		fireflyTick(l, width, height)
		return
	}
	if l.Effect == 29 {
		sunaTick(l)
		return
	}
	if l.Effect == 56 {
		if l.Texture == nil || l.Texture.CanvasWidth <= 0 || l.Texture.CanvasHeight <= 0 {
			return
		}
		state := l.EffectState
		count := param(l, 3)
		tw, th := l.Texture.CanvasWidth, l.Texture.CanvasHeight
		if !state.RainInitialized {
			for i := 0; i < count; i++ {
				plane := &state.Rain[i]
				plane.X = int64(randomNext(&state.Seed) % uint32(tw))
				plane.Y = int64(randomNext(&state.Seed) % uint32(th))
			}
			state.RainInitialized = true
		}
		for axis := 0; axis < 2; axis++ {
			for i := 0; i < count; i++ {
				plane := &state.Rain[i]
				speed := &plane.SpeedX
				jitter := plane.RandomX
				if axis != 0 {
					speed = &plane.SpeedY
					jitter = plane.RandomY
				}
				divisor := param(l, 7)
				if jitter <= 0 || divisor <= 0 || randomNext(&state.Seed)%uint32(divisor) != 0 {
					continue
				}
				delta := int64(randomNext(&state.Seed) % uint32(jitter))
				if randomNext(&state.Seed)%100 < 50 {
					delta = -delta
				}
				base := int64(param(l, axisBase(axis))) * 100
				maxDelta := int64(param(l, axisMax(axis))) * 100
				*speed = max64(*speed+delta, base-maxDelta)
				*speed = min64(*speed, base+maxDelta)
				if axis != 0 && *speed < 100 {
					*speed = 100
				}
			}
		}
		boundX := minInt(tw, width)
		boundY := minInt(th, height)
		if boundX <= 0 || boundY <= 0 {
			return
		}
		for i := 0; i < count; i++ {
			plane := &state.Rain[i]
			plane.X += plane.SpeedX
			plane.Y += plane.SpeedY
			bx := int64(boundX) * 100
			by := int64(boundY) * 100
			if plane.X <= -bx {
				plane.X += bx * 10
			}
			if plane.X >= bx || plane.X <= -bx {
				plane.X %= bx
			}
			if plane.Y < -by {
				plane.Y += by * 10
			}
			if plane.Y >= by || plane.Y < -by {
				plane.Y %= by
			}
		}
		return
	}
	if l.Effect == 102 {
		d := int64(l.EffectState.Distance) + int64(param(l, 4))
		if param(l, 4) < 0 && d < int64(param(l, 3)) {
			l.EffectState.Distance = param(l, 2)
		} else if param(l, 4) >= 0 && d > int64(param(l, 2)) {
			l.EffectState.Distance = param(l, 3)
		} else {
			l.EffectState.Distance = clampInt(d)
		}
		return
	}
	if l.Effect == 40 && l.Count == duration(l) {
		trans := interpolate(l, param(l, 3), param(l, 2), param(l, 6), param(l, 7))
		change := interpolate(l, 100, 0, param(l, 4), param(l, 5))
		first := clampIntRange(clampInt(int64(change)*int64(trans)/100), 0, 100)
		second := clampIntRange(clampInt((100-int64(change))*int64(trans)/100), 0, 100)
		if first == 0 && second > 0 && second < 100 {
			setParam(l, 1, second)
		} else if second == 0 && first > 0 && first < 100 {
			setParam(l, 1, first)
		}
		return
	}
	if l.Effect != 94 {
		return
	}
	endpoint := l.Count >= duration(l)
	step := 1
	if endpoint && param(l, 3) == 0 {
		step = 0
	}
	l.EffectState.OffsetX = int((int64(l.EffectState.OffsetX) + int64(param(l, 1))*int64(step)) % int64(width))
	l.EffectState.OffsetY = int((int64(l.EffectState.OffsetY) + int64(param(l, 2))*int64(step)) % int64(height))
	if endpoint && param(l, 3) != 0 {
		l.Count = 0
	}
}

func axisBase(axis int) int {
	if axis != 0 {
		return 2
	}
	return 1
}

func axisMax(axis int) int {
	if axis != 0 {
		return 5
	}
	return 4
}
