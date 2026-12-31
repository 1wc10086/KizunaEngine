package gfx

// Screen and layer shake (`ShakeScreen`, `ShakeSpec`, `shake`): the Go form
// of the Rust crate::shake types Graphics holds.

// ShakeOffset is a pixel offset (and zoom) from a shake.
type ShakeOffset struct {
	X, Y int32
	Zoom float64
}

// ShakeLayers selects which layers a layer shake moves.
type ShakeLayers struct {
	Background bool
	Objects    bool
	Foreground bool
}

// AllShakeLayers moves every layer.
var AllShakeLayers = ShakeLayers{Background: true, Objects: true, Foreground: true}

// Shake is a running screen or layer shake.
type Shake struct {
	Start uint64
	Time  uint64
	// Interval is the time between new random offsets in ms (0 = every ms).
	Interval uint64
	// Amplitude is the largest offset.
	Amplitude ShakeOffset
	// Layers is which layers a layer shake moves.
	Layers ShakeLayers
	// Seed makes the offset sequence deterministic.
	Seed uint64
}

// OffsetAt returns the offset at now and whether the shake still runs.
func (s *Shake) OffsetAt(now uint64) (ShakeOffset, bool) {
	if s == nil || s.Time == 0 {
		return ShakeOffset{}, false
	}
	if now < s.Start {
		// Not started yet: keep the shake, offset zero.
		return ShakeOffset{}, true
	}
	if now >= s.Start+s.Time {
		return ShakeOffset{}, false
	}
	step := now - s.Start
	if s.Interval > 0 {
		step /= s.Interval
	}
	// Deterministic noise: the same clock always shakes the same way, so
	// replays and save states stay consistent.
	random := func(k uint64) int32 {
		z := s.Seed + k*0x9e3779b97f4a7c15 + step*0xbf58476d1ce4e5b9
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		z ^= z >> 31
		return int32(z%2001) - 1000
	}
	return ShakeOffset{
		X:    s.Amplitude.X * random(1) / 1000,
		Y:    s.Amplitude.Y * random(2) / 1000,
		Zoom: s.Amplitude.Zoom,
	}, true
}

// ShakeOffsets is the current offset of the screen shake, which layers the
// layer shake moves and its offset. Finished shakes are cleared, like the
// reference.
func (g *Graphics) ShakeOffsets(now uint64) (screen ShakeOffset, layers ShakeLayers, layer ShakeOffset) {
	layers = AllShakeLayers
	if g.ScreenShake != nil {
		if offset, running := g.ScreenShake.OffsetAt(now); running {
			screen = offset
		} else {
			g.ScreenShake = nil
		}
	}
	if g.LayerShake != nil {
		if offset, running := g.LayerShake.OffsetAt(now); running {
			layers = g.LayerShake.Layers
			layer = offset
		} else {
			g.LayerShake = nil
		}
	}
	return screen, layers, layer
}

// IsShaking reports whether a screen or layer shake is running.
func (g *Graphics) IsShaking() bool {
	return g.ScreenShake != nil || g.LayerShake != nil
}
