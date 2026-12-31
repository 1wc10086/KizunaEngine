package gfx

import (
	"math"
	"strconv"

	"kizuna/enginego/brand/reallive/format"
)

// ObjectCount is the number of object slots per layer (`OBJECT_COUNT`).
const ObjectCount = 256

// TextParams is the state of a text object (`objText*`).
type TextParams struct {
	Text   string
	Size   int32
	XSpace int32
	YSpace int32
	// CharCount is the characters per line (0 = unlimited); the vertical
	// flag of `objTextOpts` makes it 1.
	CharCount int32
	Colour    int32
	// Shadow is the shadow colour index, or -1 for none.
	Shadow int32
}

// DefaultTextParams returns the Rust `TextParams::default`.
func DefaultTextParams() TextParams {
	return TextParams{Size: 14, Shadow: -1}
}

// DigitParams is the state of a digits object (`objDigit*`).
type DigitParams struct {
	Value  int32
	Digits int32
	Zero   int32
	Sign   int32
	Pack   int32
	Space  int32
}

// DriftParams is the state of a particle/drift object (`objDrift*`).
type DriftParams struct {
	Count         int32
	UseAnimation  int32
	StartPattern  int32
	EndPattern    int32
	AnimationTime int32
	YTime         int32
	Period        int32
	Amplitude     int32
	UseDrift      int32
	Unknown       int32
	DriftSpeed    int32
	Area          format.Rect
}

// DefaultDriftParams returns the Rust `DriftParams::default`.
func DefaultDriftParams() DriftParams {
	return DriftParams{
		Count: 1,
		YTime: 1000,
		Area:  format.NewRect(0, 0, 640, 480),
	}
}

// ButtonParams is the state of a button object (`objButton*`).
type ButtonParams struct {
	IsButton int32
	Action   int32
	SE       int32
	Group    int32
	Number   int32
	// State is 0 normal, 1 hover, 2 pressed (pattern offsets).
	State int32
}

// ObjectParams is everything scripts can set on an object.
type ObjectParams struct {
	Visible bool
	X, Y    int32

	AdjustX    [8]int32
	AdjustY    [8]int32
	AdjustVert int32

	Origin    [2]int32
	RepOrigin [2]int32

	// Width and Height are percentages.
	Width, Height int32
	// HqWidth and HqHeight are thousandths.
	HqWidth, HqHeight int32
	// Rotation is in tenths of a degree, clockwise.
	Rotation int32
	Pattern  int32
	Alpha    int32

	AdjustAlpha [8]int32

	Clip    *format.Rect
	OwnClip *format.Rect

	Mono   int32
	Invert int32
	Light  int32
	Tint   [3]int32
	// Colour is r, g, b, level.
	Colour [4]int32
	// Composite is 0 normal, 1 add, 2 subtract.
	Composite  int32
	ScrollRate [2]int32

	ZOrder int32
	ZLayer int32
	ZDepth int32

	QuarterView int32
	WipeCopy    bool

	Text   TextParams
	Digits DigitParams
	Drift  DriftParams
	Button ButtonParams

	// Fade holds `objFadeOpts` values (min alpha, max alpha, ...).
	Fade [5]int32
}

// DefaultObjectParams returns the Rust `ObjectParams::default`.
func DefaultObjectParams() ObjectParams {
	return ObjectParams{
		Width:       100,
		Height:      100,
		HqWidth:     1000,
		HqHeight:    1000,
		Alpha:       255,
		AdjustAlpha: fullAdjustAlpha(),
		Text:        DefaultTextParams(),
		Drift:       DefaultDriftParams(),
		Fade:        [5]int32{0, 255, 0, 0, 0},
	}
}

func fullAdjustAlpha() [8]int32 {
	return [8]int32{255, 255, 255, 255, 255, 255, 255, 255}
}

// AdjustSum is the sum of the eight adjustment offsets plus AdjustVert.
func (p *ObjectParams) AdjustSum() (int32, int32) {
	var x, y int32
	for _, adjust := range p.AdjustX {
		x += adjust
	}
	for _, adjust := range p.AdjustY {
		y += adjust
	}
	return x, y + p.AdjustVert
}

// Scale is the combined percentage/high-quality scale.
func (p *ObjectParams) Scale() (float64, float64) {
	return float64(p.Width) / 100 * float64(p.HqWidth) / 1000,
		float64(p.Height) / 100 * float64(p.HqHeight) / 1000
}

// ComputedAlpha is Alpha with every adjustment multiplied in.
func (p *ObjectParams) ComputedAlpha() int32 {
	alpha := clampInt32(p.Alpha, 0, 255)
	for _, adjust := range p.AdjustAlpha {
		alpha = alpha * clampInt32(adjust, 0, 255) / 255
	}
	return alpha
}

// HasEffects reports whether any colour effect applies.
func (p *ObjectParams) HasEffects() bool {
	return p.Mono != 0 || p.Invert != 0 || p.Light != 0 ||
		p.Tint != [3]int32{} || p.Colour[3] != 0
}

// Shade applies the per-pixel colour pipeline: colour mix, tint, light, mono
// and invert, in the reference's order. The alpha channel is kept.
func (p ObjectParams) Shade(pixel [4]uint8) [4]uint8 {
	rgb := [3]uint8{pixel[0], pixel[1], pixel[2]}
	if level := clampInt32(p.Colour[3], 0, 255); level != 0 {
		for c := 0; c < 3; c++ {
			target := uint32(clampInt32(p.Colour[c], 0, 255))
			rgb[c] = uint8((uint32(rgb[c])*(255-uint32(level)) + target*uint32(level)) / 255)
		}
	}
	if p.Tint != [3]int32{} {
		rgb = applyTint(rgb, p.Tint)
	}
	if p.Light != 0 {
		rgb = applyTint(rgb, [3]int32{p.Light, p.Light, p.Light})
	}
	if p.Mono != 0 {
		grey := uint8((uint32(rgb[0])*77 + uint32(rgb[1])*151 + uint32(rgb[2])*28) >> 8)
		level := uint32(clampInt32(p.Mono, 0, 255))
		for c := range rgb {
			rgb[c] = uint8((uint32(rgb[c])*(255-level) + uint32(grey)*level) / 255)
		}
	}
	if p.Invert != 0 {
		level := uint32(clampInt32(p.Invert, 0, 255))
		for c := range rgb {
			inverted := 255 - uint32(rgb[c])
			rgb[c] = uint8((uint32(rgb[c])*(255-level) + inverted*level) / 255)
		}
	}
	return [4]uint8{rgb[0], rgb[1], rgb[2], pixel[3]}
}

// AfterAnimation is how a pattern or GAN animation ends.
type AfterAnimation uint8

const (
	// AfterStop stays on the last frame (`Play`).
	AfterStop AfterAnimation = iota
	// AfterClear deletes the object (`PlayOnce`).
	AfterClear
	// AfterLoop starts again (`Loop`).
	AfterLoop
	// AfterBlink plays forwards and back, pauses about three seconds and
	// repeats (`Blink`).
	AfterBlink
)

// BlinkPause is the pause between blink cycles, in ms.
const BlinkPause uint64 = 3000

// Animation is a running pattern or GAN animation.
type Animation struct {
	Start uint64
	After AfterAnimation
	// Parameter is ms per pattern for pattern animations and the set
	// index for GAN animations.
	Parameter int32
	Finished  bool
}

// ObjectDataKind discriminates ObjectData.
type ObjectDataKind uint8

const (
	ObjectDataNone ObjectDataKind = iota
	ObjectDataFile
	ObjectDataGan
	ObjectDataText
	ObjectDataDigits
	ObjectDataDrift
	ObjectDataRect
	ObjectDataParent
)

// ObjectData is what an object shows: a bitmap pattern set, a GAN
// animation, text, digits, drifting particles, a filter rectangle or a
// parent of child objects.
//
// This is the Go form of the Rust enum of the same name: Kind selects which
// fields are meaningful.
type ObjectData struct {
	Kind ObjectDataKind

	// Name is the script name of the image for File, Digits and Drift.
	// It is resolved from Graphics.Images when the object is created.
	Name  string
	Image format.Image

	// GanName names the GAN and Gan holds its animation sets.
	GanName string
	Gan     *Gan

	// Rect is the filter area of a Rect object.
	Rect format.Rect

	// Children are the child objects of a Parent object.
	Children []*Object
}

// GanFrame is one frame of a GAN animation set.
type GanFrame struct {
	Pattern int32
	X, Y    int32
	Alpha   int32
	Time    int32
}

// GanSet is a sequence of GAN frames.
type GanSet []GanFrame

// Gan is the reduced form of the GAN animation data: only the frame sets
// the object model needs. Loading and decoding GAN files is the session's
// job, like images.
type Gan struct {
	Sets []GanSet
}

// Set returns set `index`, or nil when it does not exist.
func (g *Gan) Set(index int32) GanSet {
	if g == nil || index < 0 || int(index) >= len(g.Sets) {
		return nil
	}
	return g.Sets[index]
}

// ganSetTotal is the duration of a GAN set, in ms.
func ganSetTotal(set GanSet) uint64 {
	var total uint64
	for _, frame := range set {
		total += uint64(max32(frame.Time, 1))
	}
	return total
}

// GanFrameAt selects the frame shown after elapsed ms of a GAN set: frames
// play in order for their Time, and the last one holds after the end.
func GanFrameAt(set GanSet, elapsed uint64) (GanFrame, bool) {
	if len(set) == 0 {
		return GanFrame{}, false
	}
	remaining := elapsed
	for _, frame := range set {
		time := uint64(max32(frame.Time, 1))
		if remaining < time {
			return frame, true
		}
		remaining -= time
	}
	return set[len(set)-1], true
}

// PropertyKind identifies a script-settable object property.
type PropertyKind uint8

// Property kinds; the order follows the Rust enum.
const (
	PropertyX PropertyKind = iota
	PropertyY
	PropertyAlpha
	PropertyAdjustX
	PropertyAdjustY
	PropertyMono
	PropertyInvert
	PropertyLight
	PropertyTintR
	PropertyTintG
	PropertyTintB
	PropertyColR
	PropertyColG
	PropertyColB
	PropertyColLevel
	PropertyAdjustVert
	PropertyAdjustAlpha
	PropertyWidth
	PropertyHeight
	PropertyRotation
	PropertyRepOriginX
	PropertyRepOriginY
	PropertyOriginX
	PropertyOriginY
	PropertyHqWidth
	PropertyHqHeight
	PropertyVisible
	PropertyClipX
	PropertyClipY
	PropertyClipW
	PropertyClipH
	PropertyClipRight
	PropertyClipBottom
	PropertyOwnClipX
	PropertyOwnClipY
	PropertyOwnClipW
	PropertyOwnClipH
	PropertyOwnClipRight
	PropertyOwnClipBottom
)

// Property is a property that `objEve*` functions can animate. Index is
// only meaningful for the indexed kinds (AdjustX, AdjustY, AdjustAlpha).
type Property struct {
	Kind  PropertyKind
	Index int
}

// noClipRect is an unset clip: large enough not to clip.
func noClipRect() format.Rect {
	return format.NewRect(0, 0, 0x4000, 0x4000)
}

func clipOr(clip *format.Rect) format.Rect {
	if clip != nil {
		return *clip
	}
	return noClipRect()
}

// Get reads the property from params.
func (p Property) Get(params *ObjectParams) int32 {
	switch p.Kind {
	case PropertyX:
		return params.X
	case PropertyY:
		return params.Y
	case PropertyAlpha:
		return params.Alpha
	case PropertyAdjustX:
		return params.AdjustX[p.Index&7]
	case PropertyAdjustY:
		return params.AdjustY[p.Index&7]
	case PropertyMono:
		return params.Mono
	case PropertyInvert:
		return params.Invert
	case PropertyLight:
		return params.Light
	case PropertyTintR:
		return params.Tint[0]
	case PropertyTintG:
		return params.Tint[1]
	case PropertyTintB:
		return params.Tint[2]
	case PropertyColR:
		return params.Colour[0]
	case PropertyColG:
		return params.Colour[1]
	case PropertyColB:
		return params.Colour[2]
	case PropertyColLevel:
		return params.Colour[3]
	case PropertyAdjustVert:
		return params.AdjustVert
	case PropertyAdjustAlpha:
		return params.AdjustAlpha[p.Index&7]
	case PropertyWidth:
		return params.Width
	case PropertyHeight:
		return params.Height
	case PropertyRotation:
		return params.Rotation
	case PropertyRepOriginX:
		return params.RepOrigin[0]
	case PropertyRepOriginY:
		return params.RepOrigin[1]
	case PropertyOriginX:
		return params.Origin[0]
	case PropertyOriginY:
		return params.Origin[1]
	case PropertyHqWidth:
		return params.HqWidth
	case PropertyHqHeight:
		return params.HqHeight
	case PropertyVisible:
		return boolToInt32(params.Visible)
	case PropertyClipX:
		return clipOr(params.Clip).X
	case PropertyClipY:
		return clipOr(params.Clip).Y
	case PropertyClipW:
		return clipOr(params.Clip).W
	case PropertyClipH:
		return clipOr(params.Clip).H
	case PropertyClipRight:
		return clipOr(params.Clip).Right()
	case PropertyClipBottom:
		return clipOr(params.Clip).Bottom()
	case PropertyOwnClipX:
		return clipOr(params.OwnClip).X
	case PropertyOwnClipY:
		return clipOr(params.OwnClip).Y
	case PropertyOwnClipW:
		return clipOr(params.OwnClip).W
	case PropertyOwnClipH:
		return clipOr(params.OwnClip).H
	case PropertyOwnClipRight:
		return clipOr(params.OwnClip).Right()
	case PropertyOwnClipBottom:
		return clipOr(params.OwnClip).Bottom()
	default:
		return 0
	}
}

// Set writes the property into params.
func (p Property) Set(params *ObjectParams, value int32) {
	switch p.Kind {
	case PropertyX:
		params.X = value
	case PropertyY:
		params.Y = value
	case PropertyAlpha:
		params.Alpha = value
	case PropertyAdjustX:
		params.AdjustX[p.Index&7] = value
	case PropertyAdjustY:
		params.AdjustY[p.Index&7] = value
	case PropertyMono:
		params.Mono = value
	case PropertyInvert:
		params.Invert = value
	case PropertyLight:
		params.Light = value
	case PropertyTintR:
		params.Tint[0] = value
	case PropertyTintG:
		params.Tint[1] = value
	case PropertyTintB:
		params.Tint[2] = value
	case PropertyColR:
		params.Colour[0] = value
	case PropertyColG:
		params.Colour[1] = value
	case PropertyColB:
		params.Colour[2] = value
	case PropertyColLevel:
		params.Colour[3] = value
	case PropertyAdjustVert:
		params.AdjustVert = value
	case PropertyAdjustAlpha:
		params.AdjustAlpha[p.Index&7] = value
	case PropertyWidth:
		params.Width = value
	case PropertyHeight:
		params.Height = value
	case PropertyRotation:
		params.Rotation = value
	case PropertyRepOriginX:
		params.RepOrigin[0] = value
	case PropertyRepOriginY:
		params.RepOrigin[1] = value
	case PropertyOriginX:
		params.Origin[0] = value
	case PropertyOriginY:
		params.Origin[1] = value
	case PropertyHqWidth:
		params.HqWidth = value
	case PropertyHqHeight:
		params.HqHeight = value
	case PropertyVisible:
		params.Visible = value != 0
	case PropertyClipX, PropertyClipY, PropertyClipW, PropertyClipH,
		PropertyClipRight, PropertyClipBottom:
		if params.Clip == nil {
			clip := noClipRect()
			params.Clip = &clip
		}
		rect := params.Clip
		switch p.Kind {
		case PropertyClipX:
			rect.X = value
		case PropertyClipY:
			rect.Y = value
		case PropertyClipW:
			rect.W = value
		case PropertyClipH:
			rect.H = value
		case PropertyClipRight:
			rect.W = value - rect.X
		default:
			rect.H = value - rect.Y
		}
	case PropertyOwnClipX, PropertyOwnClipY, PropertyOwnClipW, PropertyOwnClipH,
		PropertyOwnClipRight, PropertyOwnClipBottom:
		if params.OwnClip == nil {
			clip := noClipRect()
			params.OwnClip = &clip
		}
		rect := params.OwnClip
		switch p.Kind {
		case PropertyOwnClipX:
			rect.X = value
		case PropertyOwnClipY:
			rect.Y = value
		case PropertyOwnClipW:
			rect.W = value
		case PropertyOwnClipH:
			rect.H = value
		case PropertyOwnClipRight:
			rect.W = value - rect.X
		default:
			rect.H = value - rect.Y
		}
	}
}

// MutatorTarget is one animated property: its start and end values.
type MutatorTarget struct {
	Property Property
	From     int32
	To       int32
}

// Mutator is an `objEve*` animation of one or more properties.
type Mutator struct {
	// ID is the unified property id (base id of the `obj*` family).
	ID       int32
	Repno    int32
	Targets  []MutatorTarget
	Start    uint64
	Duration int32
	Delay    int32
	// Curve is 0 linear, 1 accelerating, 2 decelerating. Values from the
	// special ranges below select wave/flash/blink/repeat shapes.
	Curve int32
}

// Curve constants, matching the Rust reference.
const (
	// CurveWave is a damped wave: targets are (property, amplitude,
	// cycles) and settle at 0.
	CurveWave int32 = 3
	// AllMutators matches every running `objEve*` animation.
	AllMutators int32 = -1
	// CurveWaveAround+n is a damped wave of n cycles around a base:
	// targets are (property, base, amplitude).
	CurveWaveAround int32 = 1000
	// CurveFlash+n is n damped pulses from the base towards base +
	// amplitude and back.
	CurveFlash int32 = 2000
	// CurveBlink+n is n times base + amplitude, then base (on/off).
	CurveBlink int32 = 3000
	// CurveRepeat+n is n undamped trips to base + amplitude and back.
	CurveRepeat int32 = 4000
)

func (m *Mutator) valueAt(from, to int32, now uint64) (int32, bool) {
	begin := m.Start + uint64(max32(m.Delay, 0))
	if now < begin {
		return from, false
	}
	if m.Duration <= 0 || now >= begin+uint64(m.Duration) {
		return to, true
	}
	t := float64(now-begin) / float64(m.Duration)
	if m.Curve >= CurveRepeat {
		cycles := float64(m.Curve - CurveRepeat)
		phase := math.Mod(t*cycles, 1)
		tri := 1 - math.Abs(phase*2-1)
		return int32(math.Round(float64(from) + float64(to)*tri)), false
	}
	if m.Curve >= CurveBlink {
		cycles := float64(m.Curve - CurveBlink)
		on := math.Mod(t*cycles, 1) < 0.5
		if on {
			return from + to, false
		}
		return from, false
	}
	if m.Curve >= CurveFlash {
		cycles := float64(m.Curve - CurveFlash)
		pulse := math.Abs(math.Sin(t*cycles*math.Pi)) * (1 - t)
		return int32(math.Round(float64(from) + float64(to)*pulse)), false
	}
	if m.Curve >= CurveWaveAround {
		cycles := float64(m.Curve - CurveWaveAround)
		wave := math.Sin(t*cycles*2*math.Pi) * (1 - t)
		return int32(math.Round(float64(from) + float64(to)*wave)), false
	}
	if m.Curve == CurveWave {
		wave := math.Sin(t*float64(to)*2*math.Pi) * (1 - t)
		return int32(math.Round(float64(from) * wave)), false
	}
	shaped := t
	switch m.Curve {
	case 1:
		shaped = t * t
	case 2:
		shaped = 1 - (1-t)*(1-t)
	}
	return int32(math.Round(float64(from) + float64(to-from)*shaped)), false
}

// Apply applies the value for now; it reports whether the mutator finished.
func (m *Mutator) Apply(params *ObjectParams, now uint64) bool {
	done := true
	for _, target := range m.Targets {
		value, finished := m.valueAt(target.From, target.To, now)
		switch {
		case finished && m.Curve >= CurveWaveAround:
			target.Property.Set(params, target.From)
		case finished:
			m.finishOne(params, target.Property, target.To)
		case target.Property.Kind == PropertyVisible:
			// Shown while the effect runs, whatever it ends with.
			target.Property.Set(params, 1)
		default:
			target.Property.Set(params, value)
		}
		done = done && finished
	}
	return done
}

func (m *Mutator) finishOne(params *ObjectParams, property Property, to int32) {
	value := to
	if m.Curve == CurveWave {
		value = 0
	}
	property.Set(params, value)
}

// Finish applies the final value of every target immediately.
func (m *Mutator) Finish(params *ObjectParams) {
	for _, target := range m.Targets {
		if m.Curve >= CurveWaveAround {
			target.Property.Set(params, target.From)
		} else {
			m.finishOne(params, target.Property, target.To)
		}
	}
}

// Object is a retained graphics object composited over DC 0.
type Object struct {
	Params    ObjectParams
	Data      *ObjectData
	Animation *Animation
	Mutators  []Mutator
}

// RenderContext is what rendering needs besides the object: the palette, the
// clock, the screen bounds and the text draw data collected from text
// objects (gfx has no font set, so glyphs are the host's job).
type RenderContext struct {
	Tone func(int, format.Image) format.Image
	Slot int
	Colours [][3]uint8
	Now     uint64
	Screen  format.Rect
	Text    []TextDraw
}

// NewObject creates an object showing data with default parameters.
func NewObject(data ObjectData) *Object {
	return &Object{Params: DefaultObjectParams(), Data: &data}
}

// EmptyObject creates an object with no data.
func EmptyObject() *Object {
	return &Object{Params: DefaultObjectParams()}
}

// Clone deep-copies the object tree (images and GAN sets are shared: they
// are immutable decoded data).
func (o *Object) Clone() *Object {
	if o == nil {
		return nil
	}
	clone := &Object{
		Params:   o.Params,
		Mutators: cloneMutators(o.Mutators),
	}
	if o.Animation != nil {
		animation := *o.Animation
		clone.Animation = &animation
	}
	clone.Data = cloneData(o.Data)
	return clone
}

func cloneMutators(mutators []Mutator) []Mutator {
	if mutators == nil {
		return nil
	}
	out := make([]Mutator, len(mutators))
	for i, mutator := range mutators {
		out[i] = mutator
		out[i].Targets = append([]MutatorTarget(nil), mutator.Targets...)
	}
	return out
}

func cloneData(data *ObjectData) *ObjectData {
	if data == nil {
		return nil
	}
	clone := *data
	if data.Kind == ObjectDataParent {
		clone.Children = make([]*Object, len(data.Children))
		for i, child := range data.Children {
			clone.Children[i] = child.Clone()
		}
	}
	return &clone
}

// Image returns the bitmap of an image-backed object.
func (o *Object) Image() (format.Image, bool) {
	if o.Data == nil {
		return format.Image{}, false
	}
	switch o.Data.Kind {
	case ObjectDataFile, ObjectDataGan, ObjectDataDigits, ObjectDataDrift:
		return o.Data.Image, true
	}
	return format.Image{}, false
}

// ImageMut returns the bitmap of an image-backed object for in-place
// effects (tone curves), or nil.
func (o *Object) ImageMut() *format.Image {
	if o.Data == nil {
		return nil
	}
	switch o.Data.Kind {
	case ObjectDataFile, ObjectDataGan, ObjectDataDigits, ObjectDataDrift:
		return &o.Data.Image
	}
	return nil
}

// frameCount is the number of patterns of the running animation.
func (o *Object) frameCount(parameter int32) int {
	if o.Data == nil {
		return 0
	}
	switch o.Data.Kind {
	case ObjectDataGan:
		return len(o.Data.Gan.Set(parameter))
	case ObjectDataFile:
		return len(o.Data.Image.Regions)
	}
	return 0
}

// Update advances animations and mutators; it reports whether anything
// changed.
func (o *Object) Update(now uint64) bool {
	changed := false
	if len(o.Mutators) > 0 {
		kept := o.Mutators[:0]
		for i := range o.Mutators {
			if !o.Mutators[i].Apply(&o.Params, now) {
				kept = append(kept, o.Mutators[i])
			}
		}
		o.Mutators = kept
		changed = true
	}
	if animation := o.Animation; animation != nil && !animation.Finished {
		changed = true
		frames := o.frameCount(animation.Parameter)
		switch {
		case frames == 0:
			animation.Finished = true
		case o.Data != nil && o.Data.Kind == ObjectDataGan:
			if set := o.Data.Gan.Set(animation.Parameter); set != nil {
				total := ganSetTotal(set)
				elapsed := saturatingSub(now, animation.Start)
				switch animation.After {
				case AfterLoop, AfterBlink:
				default:
					if elapsed >= total {
						animation.Finished = true
					}
				}
			}
		default:
			per := uint64(max32(animation.Parameter, 1))
			elapsed := saturatingSub(now, animation.Start)
			if (animation.After == AfterStop || animation.After == AfterClear) &&
				elapsed >= per*uint64(frames) {
				animation.Finished = true
			}
		}
		if animation.Finished && animation.After == AfterClear {
			o.Data = nil
		}
	}
	if o.Data != nil && o.Data.Kind == ObjectDataParent {
		for _, child := range o.Data.Children {
			if child != nil && child.Update(now) {
				changed = true
			}
		}
	}
	return changed
}

// AnimationCycle is the length of one cycle of the running animation, in
// ms.
func (o *Object) AnimationCycle() (uint64, bool) {
	if o.Animation == nil || o.Data == nil {
		return 0, false
	}
	switch o.Data.Kind {
	case ObjectDataGan:
		set := o.Data.Gan.Set(o.Animation.Parameter)
		if set == nil {
			return 0, false
		}
		return ganSetTotal(set), true
	case ObjectDataFile:
		return uint64(maxInt(len(o.Data.Image.Regions), 1)) *
			uint64(max32(o.Animation.Parameter, 1)), true
	}
	return 0, false
}

// IsAnimating reports whether a stop/clear animation is running.
func (o *Object) IsAnimating() bool {
	animation := o.Animation
	return animation != nil && !animation.Finished &&
		(animation.After == AfterStop || animation.After == AfterClear)
}

// HasMutator reports whether a matching mutator is running.
func (o *Object) HasMutator(id int32, repno *int32) bool {
	for _, mutator := range o.Mutators {
		if (id == AllMutators || mutator.ID == id) &&
			(repno == nil || *repno == mutator.Repno) {
			return true
		}
	}
	return false
}

// EndMutators finishes matching mutators immediately.
func (o *Object) EndMutators(id int32, repno *int32) {
	kept := o.Mutators[:0]
	for i := range o.Mutators {
		mutator := &o.Mutators[i]
		matches := (id == AllMutators || mutator.ID == id) &&
			(repno == nil || *repno == mutator.Repno)
		if matches {
			mutator.Finish(&o.Params)
		} else {
			kept = append(kept, *mutator)
		}
	}
	o.Mutators = kept
}

// CurrentFrame is the pattern, GAN offset and frame alpha shown at now.
func (o *Object) CurrentFrame(now uint64) (int32, [2]int32, int32) {
	pattern := o.Params.Pattern
	if o.Animation == nil || o.Data == nil {
		return pattern, [2]int32{}, 255
	}
	animation := o.Animation
	elapsed := saturatingSub(now, animation.Start)
	switch o.Data.Kind {
	case ObjectDataGan:
		set := o.Data.Gan.Set(animation.Parameter)
		if len(set) == 0 {
			return pattern, [2]int32{}, 255
		}
		total := ganSetTotal(set)
		var t uint64
		switch animation.After {
		case AfterLoop:
			t = elapsed % maxU64(total, 1)
		case AfterBlink:
			cycle := total + BlinkPause
			phase := elapsed % cycle
			if phase >= total {
				t = total
			} else {
				t = phase
			}
		default:
			t = minU64(elapsed, total)
		}
		if frame, ok := GanFrameAt(set, t); ok {
			return frame.Pattern + pattern, [2]int32{frame.X, frame.Y}, frame.Alpha
		}
		return pattern, [2]int32{}, 255
	case ObjectDataFile:
		frames := uint64(maxInt(len(o.Data.Image.Regions), 1))
		per := uint64(max32(animation.Parameter, 1))
		step := elapsed / per
		var index uint64
		switch animation.After {
		case AfterLoop:
			index = step % frames
		case AfterBlink:
			// 0..n-1..0, then a pause on frame 0.
			sweep := frames*2 - 1
			pause := BlinkPause / per
			phase := step % (sweep + pause)
			switch {
			case phase < frames:
				index = phase
			case phase < sweep:
				index = sweep - 1 - phase
			default:
				index = 0
			}
		default:
			index = minU64(step, frames-1)
		}
		return int32(index), [2]int32{}, 255
	}
	return pattern, [2]int32{}, 255
}

// driftParticle is one particle of a drift object at a moment in time.
type driftParticle struct {
	X, Y    int32
	Pattern int32
}

// driftParticles places a drift object's particles at now. Placement is
// pseudo-random but deterministic per particle, so redraws do not flicker.
func (o *Object) driftParticles(now uint64, offset [2]int32) []driftParticle {
	d := &o.Params.Drift
	area := format.NewRect(d.Area.X+offset[0], d.Area.Y+offset[1], d.Area.W, d.Area.H)
	count := clampInt32(d.Count, 0, 256)
	if count <= 0 {
		return nil
	}
	fallTime := uint64(max32(d.YTime, 1))
	out := make([]driftParticle, 0, count)
	for i := int32(0); i < count; i++ {
		// Deterministic pseudo-random placement per particle.
		seed := uint64(uint32(i))*0x9e3779b97f4a7c15 ^ 0x5851f42d
		random := func(k uint64) uint64 {
			z := seed + k*0xbf58476d1ce4e5b9
			z = (z ^ (z >> 31)) * 0x94d049bb133111eb
			return z ^ (z >> 29)
		}
		phase := random(1) % fallTime
		t := (now + phase) % fallTime
		cycle := (now + phase) / fallTime
		x := area.X + int32(random(2+cycle)%uint64(max32(area.W, 1)))
		y := area.Y + int32(int64(t)*int64(area.H)/int64(fallTime))
		if d.UseDrift != 0 && d.Amplitude != 0 && d.Period > 0 {
			angle := float64(now+phase) / float64(d.Period) * 2 * math.Pi
			x += int32(math.Sin(angle) * float64(d.Amplitude))
		}
		pattern := o.Params.Pattern
		if d.UseAnimation != 0 && d.EndPattern >= d.StartPattern {
			frames := uint64(d.EndPattern - d.StartPattern + 1)
			per := uint64(max32(d.AnimationTime, 1)) / frames
			if per < 1 {
				per = 1
			}
			pattern = d.StartPattern + int32((now+phase)/per%frames)
		}
		out = append(out, driftParticle{X: x, Y: y, Pattern: pattern})
	}
	return out
}

// Dimensions is the size of the current pattern (for `objGetDims`).
//
// Text objects are measured from the text layout with format.CellWidth:
// glyph rendering is reduced to DrawOp descriptions, so no font metrics are
// applied.
func (o *Object) Dimensions(now uint64, colours [][3]uint8) (int32, int32) {
	_ = colours
	scaleX, scaleY := o.Params.Scale()
	var w, h int32
	if o.Data != nil {
		switch o.Data.Kind {
		case ObjectDataFile, ObjectDataGan:
			pattern, _, _ := o.CurrentFrame(now)
			region := RegionOf(o.Data.Image, pattern)
			w, h = region.Rect.W, region.Rect.H
		case ObjectDataText:
			w, h = textDimensions(&o.Params.Text)
		case ObjectDataRect:
			w, h = o.Data.Rect.W, o.Data.Rect.H
		case ObjectDataDigits, ObjectDataDrift:
			region := RegionOf(o.Data.Image, 0)
			w, h = region.Rect.W, region.Rect.H
		}
	}
	return int32(math.Round(float64(w) * scaleX)),
		int32(math.Round(float64(h) * scaleY))
}

// Bounds is the unrotated screen bounds (button hit testing). Offset is the
// parent's position for child objects.
func (o *Object) Bounds(now uint64, colours [][3]uint8, offset [2]int32) format.Rect {
	p := &o.Params
	w, h := o.Dimensions(now, colours)
	anchorX, anchorY := p.Origin[0], p.Origin[1]
	if p.Origin == [2]int32{} && o.Data != nil &&
		(o.Data.Kind == ObjectDataFile || o.Data.Kind == ObjectDataGan) {
		pattern, _, _ := o.CurrentFrame(now)
		origin := RegionOf(o.Data.Image, pattern).Origin
		anchorX, anchorY = origin[0], origin[1]
	}
	scaleX, scaleY := p.Scale()
	pivotX, pivotY := anchorX+p.RepOrigin[0], anchorY+p.RepOrigin[1]
	adjustX, adjustY := p.AdjustSum()
	x := float64(p.X+adjustX+offset[0]+pivotX-anchorX) - float64(pivotX)*scaleX
	y := float64(p.Y+adjustY+offset[1]+pivotY-anchorY) - float64(pivotY)*scaleY
	return format.NewRect(int32(math.Round(x)), int32(math.Round(y)), w, h)
}

// renderClip is the clip rectangle of a render: the object's clip limited
// to the parent's own clip and the screen.
func (o *Object) renderClip(screen format.Rect, parent *ObjectParams, px, py int32) format.Rect {
	clip := screen
	if o.Params.Clip != nil {
		clip = *o.Params.Clip
	}
	if parent != nil && parent.OwnClip != nil {
		own := *parent.OwnClip
		clip = clip.Intersect(format.NewRect(px+own.X, py+own.Y, own.W, own.H))
	}
	return clip
}

// RegionOf finds a pattern by its number (falling back to slice
// order and then the whole image). A negative pattern is a blank cell.
func RegionOf(image format.Image, pattern int32) format.Region {
	if pattern < 0 {
		return format.Region{Number: pattern}
	}
	for _, region := range image.Regions {
		if region.Number == pattern {
			return region
		}
	}
	if int(pattern) < len(image.Regions) {
		return image.Regions[pattern]
	}
	if len(image.Regions) == 0 {
		return format.Region{
			Number: pattern,
			Rect:   format.NewRect(0, 0, int32(image.Width), int32(image.Height)),
		}
	}
	return format.Region{Number: pattern}
}

// DigitPatterns are the patterns drawn for a digits object: 0-9 digits,
// 10 `+`, 11 `-`, 12 `±`; -1 is a blank cell.
func DigitPatterns(d *DigitParams) []int32 {
	negative := d.Value < 0
	value := int64(d.Value)
	if value < 0 {
		value = -value
	}
	text := strconv.FormatInt(value, 10)
	digits := make([]int32, 0, len(text))
	for _, c := range text {
		digits = append(digits, c-'0')
	}
	sign := int32(-1)
	if negative {
		sign = 11
	} else if d.Sign != 0 {
		if d.Value == 0 {
			sign = 12
		} else {
			sign = 10
		}
	}
	width := maxInt(int(d.Digits), 0)
	countedSign := 0
	if sign >= 0 && d.Sign == 0 {
		countedSign = 1
	}
	padLen := width - (len(digits) + countedSign)
	if padLen < 0 {
		padLen = 0
	}
	padValue := int32(-1)
	if d.Zero != 0 {
		padValue = 0
	}
	out := make([]int32, 0, padLen+len(digits)+1)
	appendSign := func() {
		if sign >= 0 {
			out = append(out, sign)
		}
	}
	appendPadding := func() {
		for i := 0; i < padLen; i++ {
			out = append(out, padValue)
		}
	}
	if d.Zero != 0 || d.Pack == 0 {
		// Sign first, then padding.
		appendSign()
		appendPadding()
	} else {
		// Padding first, sign next to the number.
		appendPadding()
		appendSign()
	}
	return append(out, digits...)
}

func boolToInt32(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

func clampInt32(value, low, high int32) int32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxU64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

func minU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

func saturatingSub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}


func (ctx *RenderContext) objectImage(image format.Image) format.Image {
	if ctx.Tone != nil {
		return ctx.Tone(ctx.Slot, image)
	}
	return image
}
