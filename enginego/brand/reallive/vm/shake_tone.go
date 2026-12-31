package vm

// This file ports two small RealLive subsystems from the Rust reference
// (crates/reallive/src/shake.rs and crates/reallive/src/tone_curve.rs):
//
//   - ShakeState: screen and layer shaking, either a #SHAKE.nnn pattern or a
//     procedural oscillation/bounce/zoom.
//   - ToneCurves: the .tcc per-channel lookup tables that recolour images.
//
// The Rust enums carry their payload inline; Go structs cannot, so ShakeState
// flattens the variants into one struct selected by Kind. The tone curve cache
// is keyed by the pixel buffer address instead of Rc::as_ptr: Go images are
// values sharing a slice, and the cache holds the original image strongly, so
// an address in the cache can never be reused by a different image.

import (
	"encoding/binary"
	"math"
	"reflect"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// ---- shake ---------------------------------------------------------------

// ShakeMotion is a procedural shake movement.
type ShakeMotion uint8

const (
	ShakeMotionDownUp ShakeMotion = iota
	ShakeMotionRightLeft
	ShakeMotionUp
	ShakeMotionDown
	ShakeMotionLeft
	ShakeMotionRight
	ShakeMotionZoom
)

// ShakeKind selects which fields of ShakeState describe the movement.
type ShakeKind uint8

const (
	// ShakeKindPattern is a list of (x, y, wait) steps.
	ShakeKindPattern ShakeKind = iota
	// ShakeKindSingle is one motion with an amount and a cycle speed.
	ShakeKindSingle
	// ShakeKindTwoD oscillates horizontally and vertically together.
	ShakeKindTwoD
	// ShakeKindCircle is QUAKE_CIRCLE: cosine horizontally, sine
	// vertically, so equal amounts and periods trace a circle.
	ShakeKindCircle
)

// ShakePatternStep is one (x, y, wait) triple of a #SHAKE pattern.
type ShakePatternStep struct {
	X, Y, Wait int32
}

// ShakeLayers selects which parts of the screen a shake moves.
type ShakeLayers struct {
	Window     bool
	Text       bool
	Background bool
	Objects    bool
}

// ShakeLayersAll is Layers::ALL: every part of the screen.
var ShakeLayersAll = ShakeLayers{Window: true, Text: true, Background: true, Objects: true}

// ShakeLayer is one targetable part of the screen, used to index the offsets
// of a ShakeSet.
type ShakeLayer uint8

const (
	ShakeLayerWindow ShakeLayer = iota
	ShakeLayerText
	ShakeLayerBackground
	ShakeLayerObjects
	// ShakeLayerCount is the number of layers (not a layer itself).
	ShakeLayerCount
)

// Has reports whether layer is shaken.
func (l ShakeLayers) Has(layer ShakeLayer) bool {
	switch layer {
	case ShakeLayerWindow:
		return l.Window
	case ShakeLayerText:
		return l.Text
	case ShakeLayerBackground:
		return l.Background
	case ShakeLayerObjects:
		return l.Objects
	}
	return false
}

// ShakeStop is the fade-out of a shake: it shrinks from Start over Duration
// ms (the Rust Option<(u64, u64)>).
type ShakeStop struct {
	Start    uint64
	Duration uint64
}

// ShakeOffsets is the displacement a shake applies at a moment.
type ShakeOffsets struct {
	DX float64
	DY float64
	// Zoom is an extra zoom factor (0 = none, 0.05 = 105 %).
	Zoom float64
}

// ShakeState is one running shake (the Rust Shake).
type ShakeState struct {
	Kind ShakeKind

	// Pattern steps (ShakeKindPattern).
	Pattern []ShakePatternStep
	// Single motion (ShakeKindSingle): pixels, or percent for zoom.
	Motion ShakeMotion
	Amount int32
	Speed  int32
	// TwoD and Circle oscillation.
	HAmount int32
	HSpeed  int32
	VAmount int32
	VSpeed  int32

	Start   uint64
	Rep     int32
	FadeRep int32
	Layers  ShakeLayers
	// Stop is set by StopAt: fading out since Start over Duration.
	Stop *ShakeStop
}

// NewShakePattern starts a #SHAKE.nnn pattern.
func NewShakePattern(steps []ShakePatternStep, start uint64, rep, fadeRep int32, layers ShakeLayers) ShakeState {
	return ShakeState{
		Kind: ShakeKindPattern, Pattern: steps,
		Start: start, Rep: rep, FadeRep: fadeRep, Layers: layers,
	}
}

// NewShakeSingle starts one procedural motion.
func NewShakeSingle(motion ShakeMotion, amount, speed int32, start uint64, rep, fadeRep int32, layers ShakeLayers) ShakeState {
	return ShakeState{
		Kind: ShakeKindSingle, Motion: motion, Amount: amount, Speed: speed,
		Start: start, Rep: rep, FadeRep: fadeRep, Layers: layers,
	}
}

// NewShakeTwoD starts a horizontal and vertical oscillation.
func NewShakeTwoD(hAmount, hSpeed, vAmount, vSpeed int32, start uint64, rep, fadeRep int32, layers ShakeLayers) ShakeState {
	return ShakeState{
		Kind: ShakeKindTwoD, HAmount: hAmount, HSpeed: hSpeed, VAmount: vAmount, VSpeed: vSpeed,
		Start: start, Rep: rep, FadeRep: fadeRep, Layers: layers,
	}
}

// NewShakeCircle starts a QUAKE_CIRCLE shake.
func NewShakeCircle(hAmount, hSpeed, vAmount, vSpeed int32, start uint64, rep, fadeRep int32, layers ShakeLayers) ShakeState {
	return ShakeState{
		Kind: ShakeKindCircle, HAmount: hAmount, HSpeed: hSpeed, VAmount: vAmount, VSpeed: vSpeed,
		Start: start, Rep: rep, FadeRep: fadeRep, Layers: layers,
	}
}

// StopAt begins a fade-out at now over duration ms (ShakeStop(time)).
func (s *ShakeState) StopAt(now, duration uint64) {
	s.Stop = &ShakeStop{Start: now, Duration: duration}
}

// CycleLength is the duration of one cycle in ms.
func (s ShakeState) CycleLength() float64 {
	switch s.Kind {
	case ShakeKindPattern:
		total := int32(0)
		for _, step := range s.Pattern {
			total += max(step.Wait, 1)
		}
		return float64(total)
	case ShakeKindSingle:
		return float64(max(s.Speed, 1))
	default:
		return float64(max(max(s.HSpeed, s.VSpeed), 1))
	}
}

// envelope is the extent multiplier at elapsed time, or false when done.
func (s ShakeState) envelope(elapsed float64, now uint64) (float64, bool) {
	cycle := s.CycleLength()
	extent := 1.0
	if s.Rep != 0 || s.FadeRep != 0 {
		cycles := elapsed / cycle
		rep := float64(max(s.Rep, 0))
		fade := float64(max(s.FadeRep, 0))
		switch {
		case cycles < rep:
			extent = 1.0
		case cycles < rep+fade:
			extent = 1.0 - (cycles-rep)/fade
		default:
			return 0, false
		}
	}
	if s.Stop != nil {
		stop := *s.Stop
		if stop.Duration == 0 || now >= stop.Start+stop.Duration {
			return 0, false
		}
		since := uint64(0)
		if now > stop.Start {
			since = now - stop.Start
		}
		extent *= 1.0 - float64(since)/float64(stop.Duration)
	}
	return extent, true
}

// Offsets is the displacement at now, or false when the shake is over.
func (s ShakeState) Offsets(now uint64) (ShakeOffsets, bool) {
	elapsed := float64(shakeElapsed(now, s.Start))
	if s.Kind == ShakeKindPattern {
		// Patterns play once per repetition.
		total := s.CycleLength()
		repeats := float64(max(s.Rep, 1) + max(s.FadeRep, 0))
		if elapsed >= total*repeats {
			return ShakeOffsets{}, false
		}
		extent, ok := s.envelope(elapsed, now)
		if !ok {
			extent = 0
		}
		if extent < 0 {
			extent = 0
		}
		t := math.Mod(elapsed, total)
		for _, step := range s.Pattern {
			wait := float64(max(step.Wait, 1))
			if t < wait {
				return ShakeOffsets{
					DX: float64(step.X) * extent,
					DY: float64(step.Y) * extent,
				}, true
			}
			t -= wait
		}
		return ShakeOffsets{}, true
	}
	extent, ok := s.envelope(elapsed, now)
	if !ok {
		return ShakeOffsets{}, false
	}
	wave := func(speed int32) float64 {
		phase := elapsed / float64(max(speed, 1))
		return math.Sin(phase * 2 * math.Pi)
	}
	bounce := func(speed int32) float64 {
		phase := elapsed / float64(max(speed, 1))
		phase -= math.Floor(phase)
		return math.Sin(phase * math.Pi)
	}
	switch s.Kind {
	case ShakeKindSingle:
		a := float64(s.Amount) * extent
		switch s.Motion {
		case ShakeMotionDownUp:
			return ShakeOffsets{DY: a * wave(s.Speed)}, true
		case ShakeMotionRightLeft:
			return ShakeOffsets{DX: a * wave(s.Speed)}, true
		case ShakeMotionUp:
			return ShakeOffsets{DY: -a * bounce(s.Speed)}, true
		case ShakeMotionDown:
			return ShakeOffsets{DY: a * bounce(s.Speed)}, true
		case ShakeMotionLeft:
			return ShakeOffsets{DX: -a * bounce(s.Speed)}, true
		case ShakeMotionRight:
			return ShakeOffsets{DX: a * bounce(s.Speed)}, true
		case ShakeMotionZoom:
			return ShakeOffsets{Zoom: a / 100.0 * bounce(s.Speed)}, true
		}
	case ShakeKindTwoD:
		return ShakeOffsets{
			DX: float64(s.HAmount) * extent * wave(s.HSpeed),
			DY: float64(s.VAmount) * extent * wave(s.VSpeed),
		}, true
	case ShakeKindCircle:
		phase := func(speed int32) float64 {
			return elapsed / float64(max(speed, 1)) * 2 * math.Pi
		}
		return ShakeOffsets{
			DX: float64(s.HAmount) * extent * math.Cos(phase(s.HSpeed)),
			DY: float64(s.VAmount) * extent * math.Sin(phase(s.VSpeed)),
		}, true
	}
	return ShakeOffsets{}, false
}

// Done reports whether the shake has finished at now.
func (s ShakeState) Done(now uint64) bool {
	_, running := s.Offsets(now)
	return !running
}

// shakeElapsed is now.saturating_sub(start).
func shakeElapsed(now, start uint64) uint64 {
	if now < start {
		return 0
	}
	return now - start
}

// ShakeSet is the shakes running together: the session keeps one and asks for
// the summed displacement of each layer every frame.
type ShakeSet []ShakeState

// Add starts a shake.
func (s *ShakeSet) Add(shake ShakeState) {
	*s = append(*s, shake)
}

// StopAll fades every running shake out from now over duration ms.
func (s ShakeSet) StopAll(now, duration uint64) {
	for i := range s {
		s[i].StopAt(now, duration)
	}
}

// Offsets sums the displacement of each layer at now. Indices are ShakeLayer
// values.
func (s ShakeSet) Offsets(now uint64) [ShakeLayerCount]ShakeOffsets {
	var out [ShakeLayerCount]ShakeOffsets
	for _, shake := range s {
		offset, running := shake.Offsets(now)
		if !running {
			continue
		}
		for layer := ShakeLayer(0); layer < ShakeLayerCount; layer++ {
			if !shake.Layers.Has(layer) {
				continue
			}
			out[layer].DX += offset.DX
			out[layer].DY += offset.DY
			out[layer].Zoom += offset.Zoom
		}
	}
	return out
}

// Prune drops shakes that have finished.
func (s *ShakeSet) Prune(now uint64) {
	kept := (*s)[:0]
	for _, shake := range *s {
		if !shake.Done(now) {
			kept = append(kept, shake)
		}
	}
	*s = kept
}

// ---- tone curves ---------------------------------------------------------

// ToneCurveTable is one .tcc table: a 256-entry lookup for red, green and blue.
type ToneCurveTable [3][256]uint8

// ToneCurves is the parsed dat/*.tcc tone curves plus the cache of recoloured
// images.
type ToneCurves struct {
	tables []ToneCurveTable
	cache  map[toneCurveCacheKey]toneCurveCacheEntry
}

// toneCurveCacheKey identifies a recoloured copy: an image buffer (address,
// length, size) and a table.
type toneCurveCacheKey struct {
	data   uintptr
	length int
	width  int
	height int
	table  int
}

type toneCurveCacheEntry struct {
	original format.Image
	toned    format.Image
}

// ParseToneCurves reads a .tcc file: it starts with 1000 and the table count;
// the tables follow from 0xFA8, each a 0x40-byte header and 256 red, green and
// blue entries.
func ParseToneCurves(data []byte) *ToneCurves {
	curves := &ToneCurves{}
	if toneCurveWord(data, 0) != 1000 {
		return curves
	}
	count := toneCurveWord(data, 4)
	if count < 0 {
		count = 0
	}
	at := 0xFA8 + 0x40
	for i := int32(0); i < count; i++ {
		if at < 0 || at+768 > len(data) {
			break
		}
		bytes := data[at : at+768]
		var table ToneCurveTable
		for channel := range table {
			copy(table[channel][:], bytes[channel*256:(channel+1)*256])
		}
		curves.tables = append(curves.tables, table)
		at += 768 + 0x40
	}
	return curves
}

// toneCurveWord is the little-endian i32 at at, or 0 outside the data.
func toneCurveWord(data []byte, at int) int32 {
	if at < 0 || at+4 > len(data) {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(data[at : at+4]))
}

// TableCount is the number of parsed tables.
func (c *ToneCurves) TableCount() int { return len(c.tables) }

// TableAt returns the table at an index.
func (c *ToneCurves) TableAt(index int) (ToneCurveTable, bool) {
	if index < 0 || index >= len(c.tables) {
		return ToneCurveTable{}, false
	}
	return c.tables[index], true
}

// Table maps a script number to a table index. Scripts count from 100 (LB
// passes 100 and 101 for its two times of day); smaller numbers are taken as
// table indices.
func (c *ToneCurves) Table(number int32) (int, bool) {
	index := number
	if number >= 100 {
		index = number - 100
	}
	if index < 0 || int(index) >= len(c.tables) {
		return 0, false
	}
	return int(index), true
}

// ApplyToPixels recolours RGBA pixels in place.
func (c *ToneCurves) applyToPixels(pixels []byte, table int) {
	if table < 0 || table >= len(c.tables) {
		return
	}
	lookup := &c.tables[table]
	for at := 0; at+3 < len(pixels); at += 4 {
		for channel := 0; channel < 3; channel++ {
			pixels[at+channel] = lookup[channel][pixels[at+channel]]
		}
	}
}

// ApplyToSurface recolours a graphics surface in place (apply_to).
func (c *ToneCurves) ApplyToSurface(surface *gfx.Surface, table int) {
	if surface == nil {
		return
	}
	c.applyToPixels(surface.RGBA, table)
}

// ApplyToImage recolours an image in place.
func (c *ToneCurves) ApplyToImage(image *format.Image, table int) {
	if image == nil {
		return
	}
	c.applyToPixels(image.Pixels, table)
}

// Apply returns image recoloured with table, cached.
//
// The cache assumes images are not mutated in place after being toned: Go
// images share their pixel slice, so unlike the Rust Rc<Image> there is no
// copy-on-write to detect a mutation. Callers that edit an image should drop
// the cached copy (or tone a fresh copy) afterwards.
func (c *ToneCurves) Apply(image format.Image, table int) format.Image {
	key := toneCurveKey(image, table)
	if entry, ok := c.cache[key]; ok && toneCurveSameImage(entry.original, image) {
		return entry.toned
	}
	toned := format.Image{
		Width:   image.Width,
		Height:  image.Height,
		Pixels:  append([]byte(nil), image.Pixels...),
		Regions: append([]format.Region(nil), image.Regions...),
	}
	c.applyToPixels(toned.Pixels, table)
	if c.cache == nil {
		c.cache = make(map[toneCurveCacheKey]toneCurveCacheEntry)
	}
	if len(c.cache) > 64 {
		c.cache = make(map[toneCurveCacheKey]toneCurveCacheEntry)
	}
	c.cache[key] = toneCurveCacheEntry{original: image, toned: toned}
	return toned
}

// ClearCache drops every recoloured copy, e.g. after mutating images.
func (c *ToneCurves) ClearCache() { c.cache = nil }

func toneCurveKey(image format.Image, table int) toneCurveCacheKey {
	return toneCurveCacheKey{
		data:   toneCurveDataPointer(image.Pixels),
		length: len(image.Pixels),
		width:  image.Width,
		height: image.Height,
		table:  table,
	}
}

func toneCurveDataPointer(pixels []byte) uintptr {
	return reflect.ValueOf(pixels).Pointer()
}

// toneCurveSameImage is the Rc::ptr_eq check: the cached original must still
// be the same image, not a new one at the same address.
func toneCurveSameImage(a, b format.Image) bool {
	return a.Width == b.Width && a.Height == b.Height &&
		len(a.Pixels) == len(b.Pixels) &&
		toneCurveDataPointer(a.Pixels) == toneCurveDataPointer(b.Pixels)
}
