package render

import "math"

// RainPlane is one parallax plane of effect 56's rain texture.
type RainPlane struct {
	X, Y, SpeedX, SpeedY, RandomX, RandomY int64
}

// RainDrop is one drop of effect 13's line rain.
type RainDrop struct {
	X, Y, Direction int64
	Speed, Length   int
}

// Firefly is one particle of effect 138.
type Firefly struct {
	X, Y, SpeedX, SpeedY                float32
	Frame, In, Keep, Out, Phase, Period int
}

// OldFirefly is one particle of effect 71.
type OldFirefly struct {
	X, Y, SpeedX, SpeedY int64
	Phase, Period        int
}

// NoiseBand is one vertical noise band of effect 106.
type NoiseBand struct {
	Remaining, Y, Length, Strength int
}

// FilmScratch is one scratch line of effect 55.
type FilmScratch struct {
	X, Speed              int64
	Change, Life, Percent int
	Visible               bool
}

// Shard is one fragment of effect 81.
type Shard struct {
	Points         [][2]int
	SpeedX, SpeedY float32
	Gravity        float32
}

// Particle is the shared particle record. Effects reuse the fields: Row is a
// second velocity for grass waves, Variant is a frame or size, Period/Phase
// drive the wobble.
type Particle struct {
	X, Y, VelocityX, VelocityY  int
	Phase, Period, Variant, Row int
	Reverse                     bool
}

// BlurredBackground caches a completed opaque background blur. Texture is kept
// strongly referenced so the pointer identity check stays valid.
type BlurredBackground struct {
	Texture     *Texture
	Destination Rect
	KernelX     int
	KernelY     int
	Pixels      Surface
}

// EffectState holds all per-layer animation state. The reference stores every
// family in one struct; keeping that shape makes snapshot round-trips and the
// continuation rules (effects 70/71/83) straightforward.
type EffectState struct {
	OffsetX, OffsetY int
	Distance         int
	Seed             uint32
	Rain             [4]RainPlane
	RainInitialized  bool
	Noise            []uint32
	NoisePhase       uint
	Fireflies        []Firefly
	Bands            []NoiseBand
	Raster           []int
	Drops            []RainDrop
	OldFireflies     []OldFirefly
	WaterCount       int
	Scratches        []FilmScratch
	LampMode         int
	LampTime         int
	LampVisible      bool
	Shards           []Shard
	OnceDrawn        bool
	Particles        []Particle
	Condensation     []byte
	BackgroundBlur   *BlurredBackground
}

// param reads a layer parameter. The reference indexes unconditionally after
// configure() padded the vector; returning zero keeps malformed script input
// from panicking.
func param(l *Layer, index int) int {
	if index < 0 || index >= len(l.Parameters) {
		return 0
	}
	return int(l.Parameters[index])
}

// setParam writes a parameter, growing the vector like configure() does.
func setParam(l *Layer, index, v int) {
	if index < 0 {
		return
	}
	if index >= len(l.Parameters) {
		grown := make([]int32, index+1)
		copy(grown, l.Parameters)
		l.Parameters = grown
	}
	l.Parameters[index] = int32(v)
}

// ensureParams grows the parameter vector to at least n entries, preserving
// the reference's zero padding.
func ensureParams(l *Layer, n int) {
	if len(l.Parameters) >= n {
		return
	}
	grown := make([]int32, n)
	copy(grown, l.Parameters)
	l.Parameters = grown
}

// clampInt narrows a 64-bit intermediate back to the reference's 32-bit int.
func clampInt(v int64) int {
	if v < math.MinInt32 {
		return math.MinInt32
	}
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	return int(v)
}

func clampIntFromFloat(v float64) int {
	return int(clampF(v, math.MinInt32, math.MaxInt32))
}

// randomNext is the xorshift32 generator used by every effect family.
func randomNext(n *uint32) uint32 {
	*n ^= *n << 13
	*n ^= *n >> 17
	*n ^= *n << 5
	return *n
}

func randomBelow(l *Layer, limit int64) int {
	if limit < 1 {
		limit = 1
	}
	return int((randomNext(&l.EffectState.Seed) & 0x7fff) % uint32(limit))
}

// interpolateAt runs the shared curve and optional hash jitter. Types above
// 100 reverse the endpoints, types above 200 scale by a stable hash.
func interpolateAt(l *Layer, first, last, effectType, delay int, tick uint32, length int) int {
	if (effectType/100)%2 != 0 {
		first, last = last, first
	}
	t := curve(float64(tick), length, effectType%100, delay)
	if effectType/200 != 0 {
		hash := l.EffectState.Seed ^ (tick * 0x9e3779b9)
		hash ^= hash >> 16
		hash *= 0x7feb352d
		hash ^= hash >> 15
		hash *= 0x846ca68b
		hash ^= hash >> 16
		t *= float64(hash%10000) * 0.0001
	}
	return clampIntFromFloat(float64(first) + (float64(last)-float64(first))*t + 0.5)
}

func interpolate(l *Layer, first, last, effectType, delay int) int {
	return interpolateAt(l, first, last, effectType, delay, l.Count, int(duration(l)))
}

// fixedPercent interpolates in 1/100 percent units, matching the original's
// fixed-point parameters.
func fixedPercent(l *Layer, first, last, effectType, delay int) int {
	return interpolate(l, clampInt(int64(first)*256), clampInt(int64(last)*256), effectType, delay) / 100
}

// position is the layer-move interpolation: linear in count, rounded to the
// nearest whole pixel.
func position(from, to int, count uint32, length uint32) int {
	if length == 0 || count >= length {
		return to
	}
	delta := int64(to) - int64(from)
	magnitude := abs64(delta) * int64(count)
	offset := (magnitude + int64(length)/2) / int64(length)
	if delta < 0 {
		return clampInt(int64(from) - offset)
	}
	return clampInt(int64(from) + offset)
}

// spline evaluates the quadratic/cubic Bezier used by the turn effects.
func spline(t, a, b, c, d float32, cubic bool) int {
	u := 1 - t
	var v float32
	if cubic {
		v = (u*u*u)*a + 3*(t*u*u)*b + 3*(t*t*u)*c + (t*t*t)*d
	} else {
		v = (u*u)*a + 2*(t*u)*b + (t*t)*c
	}
	return int(clampF(float64(v+0.5), -10000000, 10000000))
}

// windowOrigin is the texture-space origin that keeps a layer's rectangle on
// screen, clamped into the texture canvas.
func windowOrigin(out *Surface, l *Layer, t *Texture) Point {
	dst := destination(l)
	return Point{
		X: int(clampInt64(-int64(dst.X), 0, int64(t.CanvasWidth)-int64(out.Width))),
		Y: int(clampInt64(-int64(dst.Y), 0, int64(t.CanvasHeight)-int64(out.Height))),
	}
}

// animationIndex maps an elapsed count to a looped or clamped frame index.
func animationIndex(count uint32, step, patterns int, loop bool) int {
	index := int(count / uint32(maxInt(1, step)))
	if loop {
		return index % patterns
	}
	return minInt(index, patterns-1)
}

// packedCount is the number of packed parameter records that fit after the
// fixed 16-entry header, bounded by both the record count and the script value.
func packedCount(l *Layer, parameter, stride, maxCount int) int {
	if len(l.Parameters) < 16 {
		return 0
	}
	count := (len(l.Parameters) - 16) / stride
	return minInt(count, clampIntRange(param(l, parameter), 0, maxCount))
}

// resizeSlice grows or shrinks a slice like std::vector::resize: existing
// elements survive, new elements are zero values, and capacity is reused.
func resizeSlice[T any](s []T, n int) []T {
	if n <= len(s) {
		return s[:n]
	}
	if cap(s) < n {
		grown := make([]T, n)
		copy(grown, s)
		return grown
	}
	old := len(s)
	s = s[:n]
	var zero T
	for i := old; i < n; i++ {
		s[i] = zero
	}
	return s
}

// progress exposes the shared curve for callers that need the same easing.
func Progress(tick float64, length, effectType, delay int) float64 {
	return curve(tick, length, effectType, delay)
}

func curve(tick float64, length, effectType, delay int) float64 {
	if delay < 0 {
		delay = 0
	}
	duration := float64(maxInt(1, length))
	d := float64(maxInt(1, delay))
	c := clampF(tick, 0, duration)
	t := c / duration
	mode := maxInt(effectType, 0) % 100
	phase := math.Mod(c, 2*d) / d
	switch mode % 15 {
	case 1:
		t = (c - float64(delay)) / math.Max(1, duration-float64(delay))
	case 2:
		if c < float64(delay) {
			t = c / d
		} else {
			t = 1
		}
	case 3:
		if c < float64(delay) {
			t = c / d
		} else {
			t = (duration - c) / math.Max(1, duration-float64(delay))
		}
	case 4:
		if c < float64(delay) {
			t = c / d
		} else if c >= duration-float64(delay) {
			t = (duration - c) / d
		} else {
			t = 1
		}
	case 5:
		t = 1 - math.Abs(1-phase)
	case 6:
		t = math.Abs(1 - phase)
	case 7:
		t = math.Mod(c, d) / d
	case 8:
		t = 1 - math.Mod(c, d)/d
	case 9:
		last := duration - 4*d
		half := math.Max(1, math.Floor(last/2))
		offset := c - 4*d
		if c <= 4*d {
			t = 1 - math.Abs(1-phase)
		} else if offset <= half {
			t = offset / half
		} else {
			t = (last - offset) / half
		}
	case 10:
		if c <= 2*d {
			t = math.Mod(c, d) / d
		} else {
			t = (c - 2*d) / math.Max(1, duration-2*d)
		}
	}
	t = clampF(t, 0, 1)
	switch mode / 15 {
	case 2:
		t *= t
	case 3:
		// The original default custom exponent is 100 percent.
	case 4:
		t = math.Sqrt(t)
	case 5:
		t = (1 - math.Cos(t*3.14159)) * 0.5
	}
	if (effectType/100)%2 != 0 {
		return 1 - t
	}
	return t
}
