package render

import "fmt"

// Known reports whether the effect registry has a renderer for this number.
func Known(number int) bool { return effectsKnown(number) }

// KnownV5 reports whether the number is part of the v5 effect set (used by
// snapshot compatibility in the reference).
func KnownV5(number int) bool { return knownV5(number) }

// Continuous reports whether an effect keeps ticking after its nominal
// duration (particles, rain, fish and similar ambient families).
func Continuous(number int) bool { return effectContinuous(number) }

func knownV5(number int) bool {
	switch number {
	case 13, 20, 22, 23, 24, 29, 31, 37, 40, 43, 50, 55, 56, 60, 62, 64, 67, 71, 74, 77, 81, 86, 94,
		102, 106, 109, 110, 112, 119, 122, 123, 124, 125, 126, 127, 128, 129, 131, 136, 138, 139, 140:
		return true
	}
	return false
}

func effectsKnown(number int) bool {
	if knownV5(number) || geometryEffect(number) {
		return true
	}
	switch number {
	case 12, 14, 15, 18, 19, 26, 27, 28, 32, 33, 36, 39, 42, 48, 51, 57, 59, 63, 68, 69, 70, 72,
		75, 76, 78, 79, 80, 82, 83, 84, 85, 90, 91, 92, 93, 96, 97, 98, 101, 103, 104, 105, 107,
		108, 111, 120, 121, 130, 132, 133, 137:
		return true
	}
	return false
}

func effectContinuous(number int) bool {
	switch number {
	case 12, 13, 14, 15, 24, 26, 29, 42, 51, 55, 56, 57, 71, 83, 85, 91, 92, 93, 96, 102, 106, 109, 132, 138:
		return true
	}
	return false
}

func geometryEffect(number int) bool {
	return (number >= 87 && number <= 89) || number == 95 || number == 113 || (number >= 114 && number <= 118)
}

// duration is the effect's nominal frame length. Several continuous families
// use a very large sentinel so the layer keeps ticking until the script
// disables it.
func duration(l *Layer) uint32 {
	switch l.Effect {
	case 12, 24, 26, 42:
		return 99999
	case 55, 94, 88, 95, 97, 98, 113, 117:
		return 9999
	}
	return uint32(maxInt(0, param(l, 0)))
}

// destination interpolates the layer rectangle over its duration. Width and
// height snap to the target rectangle on the final frame.
func destination(l *Layer) Rect {
	var length uint32
	if effectsKnown(l.Effect) {
		length = duration(l)
	} else {
		switch l.Effect {
		case 0:
			length = 99999
		case 8:
			length = 1
		case 54:
			length = 9999
		default:
			def := 20
			if len(l.Parameters) != 0 {
				def = int(l.Parameters[0])
			}
			length = uint32(maxInt(1, def))
		}
	}
	dst := l.From
	dst.X = position(l.From.X, l.To.X, l.Count, length)
	dst.Y = position(l.From.Y, l.To.Y, l.Count, length)
	if l.Count >= length {
		dst.Width = l.To.Width
		dst.Height = l.To.Height
	}
	return dst
}

// BlurSize is the effective (kernelX,kernelY) of the blur family, clamped to
// the reference's 256-tap budget.
func BlurSize(l *Layer) [2]int {
	return blurSize(l)
}

func blurSize(l *Layer) [2]int {
	ps := interpolate(l, param(l, 4), param(l, 3), param(l, 5), param(l, 6))
	x := clampIntRange(param(l, 1)*ps/100, 1, 256)
	y := clampIntRange(param(l, 2)*ps/100, 1, 256)
	if param(l, 7) != 0 {
		if x > 1 && x%2 == 0 {
			x--
		}
		if y > 1 && y%2 == 0 {
			y--
		}
	}
	if x*y > 256 {
		y = 256 / x
	}
	return [2]int{x, y}
}

// animationFrame resolves the frame index of external animations.
func animationFrame(l *Layer, off bool) int {
	start := param(l, 2)
	if off {
		return start
	}
	index := animationIndex(l.Count, param(l, 4), maxInt(1, param(l, 1)),
		param(l, 3) != 0 || param(l, 7) != 0)
	return clampInt(int64(start) + int64(index))
}

// effectsConfigure initializes parameters and animation state for a known
// effect. It must run after EffectState has been attached.
func effectsConfigure(l *Layer, slot uint, width, height int, mesh *FragmentMesh) {
	if l.EffectState == nil {
		l.EffectState = &EffectState{}
		l.EffectState.Seed = 0x6d2b79f5 ^ (uint32(slot) * 0x9e3779b9)
		// State's C++ default is one water tick, visible even before effect
		// 24 advances for the first time.
		l.EffectState.WaterCount = 1
	}
	configureEffect(l, width, height, mesh)
}

// effectsAdvance ticks one effect frame.
func effectsAdvance(l *Layer, width, height int, cursor Point) {
	advanceEffect(l, width, height, cursor)
}

// effectsDraw renders one effect slot.
func effectsDraw(out *Surface, layers *[32]Layer, slot uint, saved *Surface, background bool,
	animation AnimationTexture, animationOff, speaking bool) error {
	return drawEffect(out, layers, slot, saved, background, animation, animationOff, speaking)
}

// errUnsupportedEffect formats the diagnostic for a number with no renderer.
func errUnsupportedEffect(number int) error {
	return fmt.Errorf("%w: %d", ErrUnsupportedEffect, number)
}
