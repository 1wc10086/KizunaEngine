package render

import (
	"bytes"
	"errors"
	"fmt"
	"math"
)

// ErrUnsupportedEffect is returned when a script asks for an effect number the
// port does not implement. The layer state is still updated, mirroring the
// reference's "unknown effects still draw their texture" contract.
var ErrUnsupportedEffect = errors.New("render: unsupported effect")

// ErrInvalidCanvas is returned by NewLayers for out-of-range dimensions.
var ErrInvalidCanvas = errors.New("render: invalid game canvas size")

// ErrInvalidLayerCount is returned when the layer count is not 16 or 32.
var ErrInvalidLayerCount = errors.New("render: invalid game layer count")

// FragmentMesh is an optional script-supplied shard mesh (effect 81).
type FragmentMesh struct {
	Vertices []Point
	Faces    [][]int
}

// Layer is one of the 32 composition slots.
type Layer struct {
	Texture     *Texture
	Source      Rect
	From        Rect
	To          Rect
	Parameters  []int32
	EffectState *EffectState
	Count       uint32
	Effect      int
	Enabled     bool
	Opaque      bool
}

// OverlapDecoration decorates the outgoing wipe frame with host UI.
type OverlapDecoration func(*Surface)

// OverlapCapture captures the outgoing RGB frame. It returns false when no
// host frame is available.
type OverlapCapture func(*Surface) bool

// AnimationTexture resolves an animation asset by name.
type AnimationTexture func(name string) *Texture

// Layers owns the 32 slots and all composition buffers. Buffers persist
// across frames so dirty-region reuse does not allocate.
type Layers struct {
	Slots             [32]Layer
	AnimationTextures AnimationTexture

	Output                Surface
	Previous              Surface
	Target                Surface
	Saved                 Surface
	OverlapDisplay        Surface
	LastDecoratedEndpoint Surface
	Presented             Surface

	OverlapTime     uint32
	OverlapCount    uint32
	WipeType        int
	ScreenSlot      uint
	Hidden          uint32
	Revision        uint64
	Dirty           bool
	OutputChanged   bool
	HasRendered     bool
	SavedBackground bool
	AnimationOff    bool
	Speaking        bool
}

// NewLayers creates a composition canvas. layerCount must be 16 or 32;
// the last slot is the screen-effect slot.
func NewLayers(width, height, layerCount int) (*Layers, error) {
	if width <= 0 || height <= 0 || width > MaxDimension || height > MaxDimension ||
		int64(width)*int64(height) > MaxPixels {
		return nil, ErrInvalidCanvas
	}
	if layerCount != 16 && layerCount != 32 {
		return nil, ErrInvalidLayerCount
	}
	l := &Layers{ScreenSlot: uint(layerCount - 1), Dirty: true}
	l.Output.Resize(width, height)
	l.ClearAll()
	return l, nil
}

// Width is the canvas width.
func (l *Layers) Width() int { return l.Output.Width }

// Height is the canvas height.
func (l *Layers) Height() int { return l.Output.Height }

// LayerCount is the active slot count including the screen slot.
func (l *Layers) LayerCount() uint { return l.ScreenSlot + 1 }

// Invalidate marks the composition dirty and bumps the revision.
func (l *Layers) Invalidate() {
	l.Dirty = true
	l.Revision++
}

// NeedsRedraw reports whether the platform should present a new frame.
func (l *Layers) NeedsRedraw() bool { return l.Dirty || l.OutputChanged }

// HasLastDecoratedEndpoint reports a decorated endpoint retained for resuming.
func (l *Layers) HasLastDecoratedEndpoint() bool { return len(l.LastDecoratedEndpoint.RGB) != 0 }

// PresentedSurface is the last frame handed to the platform.
func (l *Layers) PresentedSurface() *Surface { return &l.Presented }

// Clear resets one slot to a full-canvas default layer.
func (l *Layers) Clear(slot uint) {
	if slot >= 32 {
		return
	}
	l.Slots[slot] = Layer{}
	l.Slots[slot].Source = Rect{0, 0, l.Output.Width, l.Output.Height}
	l.Slots[slot].From = l.Slots[slot].Source
	l.Slots[slot].To = l.Slots[slot].Source
	l.Invalidate()
}

// ClearAll resets every slot. Script mutations do not erase the frame that is
// still on screen, so Output is left alone.
func (l *Layers) ClearAll() {
	for i := range l.Slots {
		l.Clear(uint(i))
	}
}

// Bind attaches a texture. preload keeps the layer disabled, matching the
// reference's preload path.
func (l *Layers) Bind(slot uint, texture *Texture, preload bool) {
	if slot >= 32 {
		return
	}
	layer := &l.Slots[slot]
	if layer.Effect == 97 && layer.EffectState != nil &&
		(layer.Texture != texture || arg(layer, 8, 0) != 0) {
		layer.EffectState.Condensation = nil
	}
	layer.Texture = texture
	if !preload && texture != nil {
		layer.Enabled = true
		layer.Source = Rect{0, 0, texture.CanvasWidth, texture.CanvasHeight}
		layer.From = layer.Source
		layer.To = layer.Source
	}
	l.Invalidate()
}

// Rectangle sets the script from/to rectangles used by movement interpolation.
func (l *Layers) Rectangle(slot uint, from, to Rect) {
	if slot >= 32 {
		return
	}
	l.Slots[slot].From = from
	l.Slots[slot].To = to
	l.Invalidate()
}

// Effect applies a script effect to a slot. It returns ErrUnsupportedEffect
// (after updating the layer exactly like the reference) for unknown numbers.
func (l *Layers) Effect(slot uint, number int, parameters []int, mesh *FragmentMesh) error {
	if slot >= 32 {
		return fmt.Errorf("%w: slot %d", ErrUnsupportedEffect, slot)
	}
	if number == -1 {
		l.Clear(slot)
		return nil
	}
	layer := &l.Slots[slot]
	if number == 1 {
		// MAE retains the preceding effect and its counter.
		return nil
	}
	if ((number == 40 || number == 59 || number == 123) && len(parameters) < 2) ||
		((number == 60 || number == 101) && len(parameters) < 3) {
		return nil
	}
	continues := number == layer.Effect && (number == 70 || number == 71) &&
		len(parameters) > 12 && parameters[12] != 0
	var state *EffectState
	if continues || (number == 83 && layer.Effect == 83) {
		state = layer.EffectState
	}
	continuesAnimation := number == 137 && layer.Effect == 137 && layer.Enabled &&
		len(layer.Parameters) > 7 && param(layer, 7) == 0
	previousAnimation := 0
	if continuesAnimation {
		previousAnimation = animationFrame(layer, l.AnimationOff)
	}
	layer.Effect = number
	layer.Parameters = layer.Parameters[:0]
	if cap(layer.Parameters) < len(parameters) {
		layer.Parameters = make([]int32, len(parameters))
	} else {
		layer.Parameters = layer.Parameters[:len(parameters)]
	}
	for i, v := range parameters {
		layer.Parameters[i] = int32(v)
	}
	layer.Enabled = true
	layer.Opaque = false
	layer.Count = 0
	l.Invalidate()
	layer.EffectState = state
	if effectsKnown(number) {
		effectsConfigure(layer, slot, l.Output.Width, l.Output.Height, mesh)
	} else {
		configureBasic(layer, l.Width(), l.Height())
	}
	if continuesAnimation {
		setParam(layer, 13, 1)
		setParam(layer, 15, previousAnimation)
	}
	if basicKnown(number) || effectsKnown(number) {
		return nil
	}
	return fmt.Errorf("%w: %d", ErrUnsupportedEffect, number)
}

// RestoreLayer restores a saved layer record (snapshot support lives in the
// upper packages; this keeps the reference re-configuration semantics).
func (l *Layers) RestoreLayer(slot uint, layer Layer, mesh *FragmentMesh) error {
	if slot >= 32 {
		return fmt.Errorf("%w: slot %d", ErrUnsupportedEffect, slot)
	}
	if layer.Parameters != nil {
		layer.Parameters = append([]int32(nil), layer.Parameters...)
	}
	l.Slots[slot] = layer
	restored := &l.Slots[slot]
	number := restored.Effect
	hasState := restored.EffectState != nil
	if restored.Enabled && effectsKnown(number) {
		effectsConfigure(restored, slot, l.Width(), l.Height(), mesh)
	} else if restored.Enabled {
		configureBasic(restored, l.Width(), l.Height())
	}
	if restored.Enabled && number == 94 && !hasState {
		restored.EffectState.OffsetX = arg(restored, 14, 0) % l.Width()
		restored.EffectState.OffsetY = arg(restored, 15, 0) % l.Height()
	}
	l.Invalidate()
	if basicKnown(number) || effectsKnown(number) {
		return nil
	}
	return fmt.Errorf("%w: %d", ErrUnsupportedEffect, number)
}

// Duration is the effective frame length of a slot.
func (l *Layers) Duration(slot uint) uint {
	if slot >= 32 {
		return 0
	}
	return uint(durationOf(&l.Slots[slot]))
}

// Destination is the interpolated draw rectangle of a slot.
func (l *Layers) Destination(slot uint) Rect {
	if slot >= 32 {
		return Rect{}
	}
	return destination(&l.Slots[slot])
}

// SaveParameters returns the parameters to persist, including effect 94's
// accumulated scroll offset which lives outside the script parameters.
func (l *Layers) SaveParameters(slot uint) []int {
	if slot >= 32 {
		return nil
	}
	layer := &l.Slots[slot]
	parameters := make([]int, len(layer.Parameters))
	for i, v := range layer.Parameters {
		parameters[i] = int(v)
	}
	if layer.Effect == 94 && layer.EffectState != nil {
		for len(parameters) < 16 {
			parameters = append(parameters, 0)
		}
		parameters[12] = int(layer.Count)
		parameters[13] = 0
		parameters[14] = layer.EffectState.OffsetX
		parameters[15] = layer.EffectState.OffsetY
	}
	return parameters
}

// HideLayers applies a bit mask of hidden slots.
func (l *Layers) HideLayers(mask uint32) {
	l.Hidden = mask
	l.Invalidate()
}

// HiddenLayers returns the hidden mask.
func (l *Layers) HiddenLayers() uint32 { return l.Hidden }

// SetSpeaking toggles the lip-sync flag; only effect 98 layers care.
func (l *Layers) SetSpeaking(value bool) {
	if l.Speaking == value {
		return
	}
	l.Speaking = value
	for i := range l.Slots {
		layer := &l.Slots[i]
		if layer.Enabled && layer.Effect == 98 {
			l.Invalidate()
			break
		}
	}
}

// SetAnimationOff disables external animation frame advance.
func (l *Layers) SetAnimationOff(off bool) {
	l.AnimationOff = off
	l.Invalidate()
}

// Advanced reports whether a layer needs per-frame ticks.
func animatedEffect(e int) bool {
	switch e {
	case 9, 10, 11, 17, 52, 61, 65, 99, 100:
		return true
	}
	return false
}

// Advance ticks every enabled layer by frames. During an overlap only the
// overlap counter moves, exactly like the reference.
func (l *Layers) Advance(frames uint32, cursor Point) {
	if frames == 0 {
		return
	}
	if l.Overlapping() {
		l.OverlapCount += minU32(frames, l.OverlapTime-l.OverlapCount)
		if l.OverlapCount == l.OverlapTime {
			l.FinishOverlap()
		} else {
			l.Invalidate()
		}
		return
	}
	for slot := uint(0); slot < l.LayerCount(); slot++ {
		layer := &l.Slots[slot]
		if !layer.Enabled {
			continue
		}
		if effectsKnown(layer.Effect) {
			length := duration(layer)
			for i := uint32(0); i < frames; i++ {
				if layer.Count >= length && (layer.Effect != 94 || param(layer, 3) == 0) &&
					!effectContinuous(layer.Effect) {
					break
				}
				if layer.Count < length {
					layer.Count++
				}
				reached := layer.Count >= length
				effectsAdvance(layer, l.Output.Width, l.Output.Height, cursor)
				if reached {
					layer.From = layer.To
				}
				l.Invalidate()
			}
			if layer.Count >= length {
				layer.From = layer.To
			}
			continue
		}
		length := uint32(durationOf(layer))
		previous := layer.Count
		layer.Count += minU32(frames, length-minU32(length, layer.Count))
		if layer.Count == previous {
			continue
		}
		if animatedEffect(layer.Effect) || layer.From.X != layer.To.X || layer.From.Y != layer.To.Y ||
			layer.From.Width != layer.To.Width || layer.From.Height != layer.To.Height || layer.Effect == 2 {
			l.Invalidate()
		}
		if layer.Count == length {
			switch layer.Effect {
			case 52, 100, 10:
				layer.From = layer.To
				layer.Effect = 0
				layer.Enabled = layer.Texture != nil
			case 11, 17:
				var c [3]int
				if layer.Effect == 11 {
					c = color(layer, 1, 0)
				} else {
					c = color(layer, 3, 255)
				}
				layer.Effect = 54
				layer.Parameters = []int32{0, int32(c[0]), int32(c[1]), int32(c[2])}
			}
		}
	}
}

func minU32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

// Overlapping reports whether a transition is in progress.
func (l *Layers) Overlapping() bool { return l.OverlapTime != 0 }

// OverlapRemaining is the number of frames left in the transition.
func (l *Layers) OverlapRemaining() uint32 { return l.OverlapTime - l.OverlapCount }

// OverlapType is the active (registry-checked) wipe type.
func (l *Layers) OverlapType() int { return l.WipeType }

// HasOverlapDecoration reports a decorated endpoint is available.
func (l *Layers) HasOverlapDecoration() bool { return len(l.OverlapDisplay.RGB) != 0 }

// PrepareOverlap captures the outgoing frame before pending layer changes are
// drawn. When explicit present tracking is active the previous frame comes
// strictly from the last presented frame.
func (l *Layers) PrepareOverlap(capture OverlapCapture) {
	scene := &l.Output
	if !l.HasRendered && l.SavedBackground && len(l.Saved.RGB) != 0 {
		scene = &l.Saved
	}
	endpoint := &l.LastDecoratedEndpoint
	if !l.Overlapping() && l.HasOverlapDecoration() && !l.OutputChanged {
		endpoint = &l.OverlapDisplay
	}
	if capture == nil || len(scene.RGB) == 0 {
		if len(l.Presented.RGB) != 0 {
			copySurface(&l.Previous, &l.Presented)
			return
		}
		if len(endpoint.RGB) == 0 {
			copySurface(&l.Previous, scene)
		} else {
			copySurface(&l.Previous, endpoint)
		}
		return
	}
	copySurface(&l.Previous, scene)
	if !capture(&l.Previous) {
		if len(l.Presented.RGB) != 0 {
			copySurface(&l.Previous, &l.Presented)
		} else if len(endpoint.RGB) != 0 {
			copySurface(&l.Previous, endpoint)
		} else {
			copySurface(&l.Previous, scene)
		}
	}
}

// StartOverlap begins a transition. It composes the incoming (decorated)
// target and returns whether the wipe type is supported; unsupported types
// fall back to the cross-fade wipe type 0.
func (l *Layers) StartOverlap(frames uint32, wipeType int, decorate OverlapDecoration, capture OverlapCapture) bool {
	if frames != 0 && len(l.Previous.RGB) == 0 {
		l.PrepareOverlap(capture)
	}
	l.LastDecoratedEndpoint = Surface{}
	l.OverlapDisplay = Surface{}
	l.Compose(&l.Target, decorate)
	l.OverlapTime = frames
	l.OverlapCount = 0
	l.Invalidate()
	supported := SupportsWipe(wipeType)
	if supported {
		l.WipeType = wipeType
	} else {
		l.WipeType = 0
	}
	if frames == 0 {
		l.FinishOverlap()
	}
	return supported
}

// FinishOverlap commits the target as the new presented composition.
func (l *Layers) FinishOverlap() {
	if len(l.Target.RGB) != 0 {
		l.Output = l.Target
		l.Target = Surface{}
		l.OutputChanged = true
	}
	l.Previous = Surface{}
	l.OverlapTime, l.OverlapCount = 0, 0
	l.WipeType = 0
	l.Dirty = false
	l.Revision++
}

// ResumeOverlapScene keeps a decorated endpoint for the next transition.
func (l *Layers) ResumeOverlapScene() {
	if !l.Overlapping() && l.HasOverlapDecoration() {
		if !l.OutputChanged {
			l.LastDecoratedEndpoint = l.OverlapDisplay
		}
		l.OverlapDisplay = Surface{}
		l.OutputChanged = true
	}
}

// Compose draws all slots into out. A non-nil decorate renders the decorated
// overlap display in addition to the plain frame.
func (l *Layers) Compose(out *Surface, decorate OverlapDecoration) {
	last := l.ScreenSlot
	if l.SavedBackground && len(l.Saved.RGB) != 0 {
		copySurface(out, &l.Saved)
	} else if keepsOncePixels(&l.Slots, l.Hidden, last) {
		if out != &l.Output {
			copySurface(out, &l.Output)
		}
	} else if out.Width != l.Output.Width || out.Height != l.Output.Height {
		out.Resize(l.Output.Width, l.Output.Height)
	} else {
		clear(out.RGB)
	}
	for i := uint(0); i < last; i++ {
		if l.Hidden&(uint32(1)<<i) != 0 {
			continue
		}
		l.drawLayer(out, &l.Slots, i, last, &l.Saved, &l.Saved, l.AnimationTextures, l.AnimationOff, l.Speaking)
	}
	if decorate != nil {
		// Keep a plain endpoint for resuming the script. The wipe shows the
		// PC target with its message window below the final screen effect.
		copySurface(&l.OverlapDisplay, out)
		decorate(&l.OverlapDisplay)
		if l.Hidden&(uint32(1)<<last) != 0 {
			return
		}
		layer := &l.Slots[last]
		var once *EffectState
		if layer.Effect == 75 {
			once = layer.EffectState
		}
		wasDrawn := once != nil && once.OnceDrawn
		if layer.Effect != 73 {
			l.drawLayer(out, &l.Slots, last, last, &l.Saved, &l.Saved, l.AnimationTextures, l.AnimationOff, l.Speaking)
		}
		if once != nil {
			once.OnceDrawn = wasDrawn
		}
		l.drawLayer(&l.OverlapDisplay, &l.Slots, last, last, &l.Saved, &l.Saved, l.AnimationTextures, l.AnimationOff, l.Speaking)
		return
	}
	if l.Hidden&(uint32(1)<<last) == 0 {
		l.drawLayer(out, &l.Slots, last, last, &l.Saved, &l.Saved, l.AnimationTextures, l.AnimationOff, l.Speaking)
	}
}

// DrawChartRange composites one of the PC chart's three layer ranges over
// the already drawn backdrop, center image or graph. Destination-reading
// effects therefore see the chart pixels that precede their layer.
func (l *Layers) DrawChartRange(out *Surface, first, last int) {
	for i := max(0, first); i < min(last, len(l.Slots)); i++ {
		layer := &l.Slots[i]
		if !layer.Enabled || layer.Effect < 0 || layer.Effect == 66 {
			continue
		}
		l.drawLayer(out, &l.Slots, uint(i), l.ScreenSlot, &l.Saved, &l.Saved, l.AnimationTextures, l.AnimationOff, l.Speaking)
	}
}

// PaintOpaqueTexture is the group-0 chart tile blit, where the original
// engine discards the source mask.
func PaintOpaqueTexture(out *Surface, texture *Texture, origin Point) {
	source := Rect{Width: texture.CanvasWidth, Height: texture.CanvasHeight}
	picture(out, texture, source, Rect{X: origin.X, Y: origin.Y, Width: source.Width, Height: source.Height},
		100, [3]int{}, false, false, false, PictureStandard)
}

// Surface returns the current composed frame, drawing the wipe or scene when
// dirty. The returned surface is owned by Layers.
func (l *Layers) Surface() *Surface {
	l.OutputChanged = false
	l.HasRendered = true
	if !l.Overlapping() && l.HasOverlapDecoration() {
		return &l.OverlapDisplay
	}
	if l.Overlapping() {
		if l.Dirty {
			target := &l.Target
			if l.HasOverlapDecoration() {
				target = &l.OverlapDisplay
			}
			_ = DrawWipe(&l.Output, &l.Previous, target, l.WipeType, l.OverlapCount, l.OverlapTime)
			l.Dirty = false
		}
		return &l.Output
	}
	if l.Dirty {
		l.Compose(&l.Output, nil)
		l.Dirty = false
	}
	return &l.Output
}

// SceneSurface is the scene-only counterpart of Surface: it never returns the
// decorated overlap display.
func (l *Layers) SceneSurface() *Surface {
	l.HasRendered = true
	if !l.Overlapping() && l.HasOverlapDecoration() {
		return &l.OverlapDisplay
	}
	if l.Dirty {
		if l.Overlapping() {
			target := &l.Target
			if l.HasOverlapDecoration() {
				target = &l.OverlapDisplay
			}
			_ = DrawWipe(&l.Output, &l.Previous, target, l.WipeType, l.OverlapCount, l.OverlapTime)
			l.Dirty = false
		} else {
			l.Compose(&l.Output, nil)
			l.Dirty = false
		}
	}
	return &l.Output
}

// AfterPresent records the just-presented frame.
func (l *Layers) AfterPresent() {
	copySurface(&l.Presented, l.Surface())
	l.LastDecoratedEndpoint = Surface{}
}

// SetPresentedSolid records a solid presented frame (used when the platform
// showed a fill instead of the composition).
func (l *Layers) SetPresentedSolid(r, g, b byte) {
	l.Presented.ResizeRaw(l.Width(), l.Height())
	for i := 0; i+2 < len(l.Presented.RGB); i += 3 {
		l.Presented.RGB[i], l.Presented.RGB[i+1], l.Presented.RGB[i+2] = r, g, b
	}
	l.LastDecoratedEndpoint = Surface{}
}

// SavedScreen stores a captured screen for effects 2/59/60/69/101.
func (l *Layers) SavedScreen(frame Surface, background bool) {
	l.CommitScreenCapture(frame)
	l.SavedBackground = background
	l.Invalidate()
}

// CommitScreenCapture validates and stores a capture. It only invalidates
// when an enabled layer actually reads the capture and the pixels changed.
func (l *Layers) CommitScreenCapture(frame Surface) {
	if frame.Width != l.Output.Width || frame.Height != l.Output.Height ||
		len(frame.RGB) != len(l.Output.RGB) {
		return
	}
	used := l.SavedBackground
	for i := uint(0); !used && i < l.LayerCount(); i++ {
		layer := &l.Slots[i]
		used = layer.Enabled && l.Hidden&(uint32(1)<<i) == 0 && readsCapture(layer)
	}
	if used && !bytes.Equal(frame.RGB, l.Saved.RGB) {
		l.Invalidate()
	}
	l.Saved = frame
}

// composeSurface copies src into dst while reusing dst's buffer.
func copySurface(dst, src *Surface) {
	dst.Width, dst.Height = src.Width, src.Height
	if cap(dst.RGB) < len(src.RGB) {
		dst.RGB = make([]byte, len(src.RGB))
	} else {
		dst.RGB = dst.RGB[:len(src.RGB)]
	}
	copy(dst.RGB, src.RGB)
}

func arg(l *Layer, index, def int) int {
	if index < len(l.Parameters) {
		return int(l.Parameters[index])
	}
	return def
}

func color(l *Layer, index, def int) [3]int {
	r := arg(l, index, def)
	g := arg(l, index+1, r)
	return [3]int{r, g, arg(l, index+2, g)}
}

func extent(value float64) int {
	return int(math.Round(clampF(value, -10000000, 10000000)))
}

func mix(a, b int, t float64) int {
	return extent(float64(a) + (float64(b)-float64(a))*t)
}

// durationOf is the layer-level duration: known effects use their own
// registry, while a few legacy numbers have fixed lengths.
func durationOf(l *Layer) int {
	if effectsKnown(l.Effect) {
		return int(duration(l))
	}
	switch l.Effect {
	case 0:
		return 99999
	case 8:
		return 1
	case 54:
		return 9999
	}
	return maxInt(1, arg(l, 0, 20))
}

// basicKnown is the layer-level whitelist for non-effects numbers.
func basicKnown(e int) bool {
	switch e {
	case -1, 0, 1, 2, 8, 9, 10, 11, 17, 52, 54, 61, 65, 66, 73, 99, 100:
		return true
	}
	return false
}

// configureBasic fills the omitted-argument defaults of the legacy effects.
// SETEFFECT accepts omitted arguments while a PC slot record does not carry
// their original count, so defaults are materialized before zero padding.
func configureBasic(layer *Layer, width, height int) {
	if !basicKnown(layer.Effect) || layer.Effect <= 1 {
		return
	}
	given := len(layer.Parameters)
	ensureParams(layer, maxInt(given, 37))
	def := func(i, v int) {
		if i >= given {
			layer.Parameters[i] = int32(v)
		}
	}
	rgb := func(i int, v int) {
		def(i, v)
		def(i+1, param(layer, i))
		def(i+2, param(layer, i+1))
	}
	def(0, 20)
	switch layer.Effect {
	case 2, 10, 11, 54:
		rgb(1, 0)
	case 8:
		def(1, 50)
	case 9:
		def(1, 50)
		def(2, 100)
		def(8, width)
		def(9, height)
		for i := 0; i < 4; i++ {
			def(10+i, param(layer, 6+i))
		}
		for i := 0; i < 3; i++ {
			def(18+i, param(layer, 15+i))
		}
	case 17:
		def(1, 1)
		def(2, param(layer, 1))
		rgb(3, 255)
	case 61:
		def(2, 1)
		def(3, 1)
		def(4, maxInt(1, param(layer, 0)))
		def(11, 100)
		def(12, param(layer, 11))
		for _, base := range []int{13, 19, 27} {
			for i := 0; i < 4; i++ {
				def(base+i, param(layer, 3+i))
			}
		}
		def(23, 100)
		def(24, 100)
		def(25, param(layer, 23))
		def(26, param(layer, 24))
		for i := 0; i < 3; i++ {
			def(34+i, param(layer, 31+i))
		}
	case 65:
		def(3, 100)
		def(4, param(layer, 3))
		def(5, param(layer, 3))
		def(6, param(layer, 4))
		def(10, 100)
		def(11, 100)
		for i := 0; i < 3; i++ {
			def(18+i, param(layer, 15+i))
		}
	case 99:
		rgb(1, 0)
		for i := 0; i < 3; i++ {
			def(4+i, param(layer, 1+i))
		}
		def(7, 1)
	case 100:
		def(1, 20)
		def(3, 25)
		def(4, 25)
		rgb(8, 0)
	}
}

// phase is the curve over the layer counter, optionally looped.
func phase(l *Layer, loop bool, length int, effectType, delay int) float64 {
	n := float64(maxInt(1, length))
	c := float64(l.Count)
	if loop {
		return curve(math.Mod(c, n), length, effectType, delay)
	}
	return curve(c, length, effectType, delay)
}

func movementOffset(from, to, progress, movementType int) int {
	delta := int64(to) - int64(from)
	if movementType == 0 {
		return int(clampInt64(int64(from)+delta*int64(progress)/1000, -10000000, 10000000))
	}
	t := float64(progress) * 0.001
	truncate := func(value float64) int {
		return int(clampF(value, -10000000, 10000000))
	}
	switch movementType {
	case 1:
		return truncate(float64(from) + math.Trunc(float64(delta)*(1-math.Cos(t*3.14159))*0.5+0.5))
	case 2:
		return truncate(2*t*(1-t)*float64(from) + t*t*float64(to) + 0.5)
	}
	return 0
}

func scaleAbout(dst *Rect, sx, sy, anchorX, anchorY, centerX, centerY float64) {
	dst.X = extent(centerX - anchorX*sx)
	dst.Y = extent(centerY - anchorY*sy)
	dst.Width = extent(float64(dst.Width) * sx)
	dst.Height = extent(float64(dst.Height) * sy)
}

func drawCapturePicture(out *Surface, layer *Layer) {
	if layer.Texture == nil {
		return
	}
	dst := destination(layer)
	src := layer.Source
	dst.Width = minInt(dst.Width, src.Width)
	src.Width = dst.Width
	dst.Height = minInt(dst.Height, src.Height)
	src.Height = dst.Height
	picture(out, layer.Texture, src, dst, 100, [3]int{}, !layer.Opaque, false, false, PictureStandard)
}

func readsCapture(layer *Layer) bool {
	switch layer.Effect {
	case 2:
		return layer.Count != 0 || arg(layer, 4, 0) != 0
	case 59:
		return arg(layer, 7, 0) != 0 || arg(layer, 8, 0) != 0
	case 60:
		return arg(layer, 6, 0) != 0 || arg(layer, 7, 0) != 0
	case 69:
		return arg(layer, 15, 0) != 0 || (arg(layer, 1, 0) != -1 && arg(layer, 16, 0) != 0)
	case 101:
		return arg(layer, 5, 0) != 0 || arg(layer, 6, 0) != 0
	}
	return false
}

// keepsOncePixels reports whether the previous frame must be kept because a
// background layer or a once-shot picture still depends on it.
func keepsOncePixels(layers *[32]Layer, hidden uint32, screenSlot uint) bool {
	background := func(layer *Layer) bool {
		return layer.Enabled && ((layer.Texture != nil && layer.Effect != 66) ||
			layer.Effect == 54 || layer.Effect == 79)
	}
	anyBackground := false
	for i := 0; i < 4; i++ {
		if background(&layers[i]) {
			anyBackground = true
			break
		}
	}
	if !anyBackground && (screenSlot != 31 || !background(&layers[30])) {
		return false
	}
	for slot := uint(0); slot <= screenSlot; slot++ {
		layer := &layers[slot]
		if hidden&(uint32(1)<<slot) == 0 && layer.Enabled && layer.Effect == 75 && layer.Texture != nil {
			return true
		}
	}
	return false
}

// drawLayer is the per-slot dispatcher shared by scene composition, chart
// mattes and overlap decoration. chart enables the effect-0 matte path used by
// SELECTCHART.
func (l *Layers) drawLayer(out *Surface, slots *[32]Layer, slot, screenSlot uint, saved, saveTarget *Surface,
	animation AnimationTexture, animationOff, speaking bool) {
	layer := &slots[slot]
	if !layer.Enabled || layer.Effect == 66 {
		// BUFFER keeps the picture available without drawing the slot.
		return
	}
	background := slot < 4 || slot+1 == screenSlot
	if effectsKnown(layer.Effect) {
		_ = effectsDraw(out, slots, slot, saved, background, animation, animationOff, speaking)
		return
	}
	durationValue := durationOf(layer)
	switch layer.Effect {
	case 73:
		drawCapturePicture(out, layer)
		copySurface(saveTarget, out)
		return
	case 54:
		tint(out, color(layer, 1, 0), 255)
		return
	}
	if (layer.Effect == 10 || layer.Effect == 11 || layer.Effect == 17) && layer.Texture != nil {
		src := layer.Source
		dst := destination(layer)
		src.Width = minInt(src.Width, dst.Width)
		src.Height = minInt(src.Height, dst.Height)
		picture(out, layer.Texture, src, Rect{dst.X, dst.Y, src.Width, src.Height},
			100, [3]int{}, !background && !layer.Opaque, false, false, PictureStandard)
	}
	if layer.Effect == 10 || layer.Effect == 11 {
		f := curve(float64(layer.Count), durationValue, arg(layer, 4, 0), arg(layer, 5, 0))
		alpha := 255 * f
		if layer.Effect == 10 {
			alpha = 255 * (1 - f)
		}
		tint(out, color(layer, 1, 0), extent(alpha))
		return
	}
	if layer.Effect == 17 {
		on := maxInt(0, arg(layer, 1, 1))
		off := maxInt(0, arg(layer, 2, on))
		period := max64(1, int64(on)+int64(off))
		if layer.Count >= uint32(durationValue) || int64(layer.Count)%period < int64(on) {
			tint(out, color(layer, 3, 255), 255)
		}
		return
	}
	if layer.Effect == 2 && len(saved.RGB) != 0 && (layer.Count != 0 || arg(layer, 4, 0) != 0) {
		copySurface(out, saved)
		return
	}
	shakeX, shakeY := 0, 0
	if layer.Effect == 100 {
		strength := 1.0
		if arg(layer, 11, 0) != 0 {
			strength = curve(float64(layer.Count), durationValue, arg(layer, 12, 0), arg(layer, 13, 0))
		}
		wave := func(amplitude, speed int) int {
			p := math.Mod(1.0*float64(arg(layer, 6, 0))+math.Mod(float64(layer.Count)*float64(speed), 100.0)+50.0, 100.0)
			if p < 0 {
				p += 100
			}
			return extent(float64(amplitude) * strength * (1.0 - math.Abs(p-50.0)/25.0))
		}
		shakeX = wave(arg(layer, 1, 20), arg(layer, 3, 25))
		shakeY = wave(arg(layer, 2, 0), arg(layer, 4, 25))
		if arg(layer, 5, 0) == 1 {
			shiftScreen(out, shakeX, shakeY, color(layer, 8, 0), arg(layer, 7, 0) != 0)
			return
		}
	}
	if layer.Texture == nil {
		if layer.Effect == 2 {
			tint(out, color(layer, 1, 0), 255)
		}
		return
	}
	tex := layer.Texture
	dst := destination(layer)
	src := layer.Source
	src.Width = minInt(src.Width, dst.Width)
	src.Height = minInt(src.Height, dst.Height)
	dst.Width = src.Width
	dst.Height = src.Height
	opacity := 100
	useAlpha := layer.Effect != 0 || !background
	add := [3]int{}
	switch layer.Effect {
	case 8:
		opacity = arg(layer, 1, 50)
	case 9:
		f := curve(float64(layer.Count), durationValue, arg(layer, 3, 0), arg(layer, 4, 0))
		opacity = mix(arg(layer, 2, 100), arg(layer, 1, 50), f)
		if arg(layer, 5, 0) != 0 {
			x := mix(arg(layer, 10, arg(layer, 6, 0)), arg(layer, 6, 0), f)
			y := mix(arg(layer, 11, arg(layer, 7, 0)), arg(layer, 7, 0), f)
			w := mix(arg(layer, 12, arg(layer, 8, out.Width)), arg(layer, 8, out.Width), f)
			h := mix(arg(layer, 13, arg(layer, 9, out.Height)), arg(layer, 9, out.Height), f)
			left := maxInt(dst.X, x)
			top := maxInt(dst.Y, y)
			src.X += left - dst.X
			src.Y += top - dst.Y
			dst.Width = minInt(dst.X+dst.Width, x+w) - left
			src.Width = dst.Width
			dst.Height = minInt(dst.Y+dst.Height, y+h) - top
			src.Height = dst.Height
			dst.X, dst.Y = left, top
		}
		if arg(layer, 14, 0) != 0 {
			t := curve(float64(layer.Count), durationValue, arg(layer, 21, 0), arg(layer, 22, 0))
			for j := 0; j < 3; j++ {
				add[j] = mix(arg(layer, 18+j, arg(layer, 15+j, 0)), arg(layer, 15+j, 0), t)
			}
		}
	case 65:
		f := curve(float64(layer.Count), durationValue, arg(layer, 7, 0), arg(layer, 8, 0))
		ex := arg(layer, 3, 100)
		ey := arg(layer, 4, ex)
		sx := float64(mix(arg(layer, 5, ex), ex, f)) / 100.0
		sy := float64(mix(arg(layer, 6, ey), ey, f)) / 100.0
		if arg(layer, 9, 0) != 0 {
			opacity = mix(arg(layer, 11, 100), arg(layer, 10, 100),
				curve(float64(layer.Count), durationValue, arg(layer, 12, 0), arg(layer, 13, 0)))
		}
		src = Rect{0, 0, tex.CanvasWidth, tex.CanvasHeight}
		dst.Width, dst.Height = src.Width, src.Height
		scaleAbout(&dst, sx, sy, float64(src.Width)*0.5+float64(arg(layer, 1, 0)),
			float64(src.Height)*0.5+float64(arg(layer, 2, 0)),
			float64(dst.X)+0.5*float64(out.Width), float64(dst.Y)+0.5*float64(out.Height))
		if arg(layer, 14, 0) != 0 {
			t := curve(float64(layer.Count), durationValue, arg(layer, 21, 0), arg(layer, 22, 0))
			for j := 0; j < 3; j++ {
				add[j] = mix(arg(layer, 18+j, arg(layer, 15+j, 0)), arg(layer, 15+j, 0), t)
			}
		}
	case 61:
		progress := extent(1000 * phase(layer, arg(layer, 3, 1) != 0,
			arg(layer, 4, durationValue), arg(layer, 5, 0), arg(layer, 6, 0)))
		dst.X += movementOffset(arg(layer, 7, 0), arg(layer, 9, 0), progress, arg(layer, 1, 0))
		dst.Y += movementOffset(arg(layer, 8, 0), arg(layer, 10, 0), progress, arg(layer, 1, 0))
		opacity = mix(arg(layer, 12, arg(layer, 11, 100)), arg(layer, 11, 100),
			phase(layer, arg(layer, 13, arg(layer, 3, 1)) != 0, arg(layer, 14, arg(layer, 4, durationValue)),
				arg(layer, 15, arg(layer, 5, 0)), arg(layer, 16, arg(layer, 6, 0))))
		z := phase(layer, arg(layer, 19, arg(layer, 3, 1)) != 0, arg(layer, 20, arg(layer, 4, durationValue)),
			arg(layer, 21, arg(layer, 5, 0)), arg(layer, 22, arg(layer, 6, 0)))
		ex := arg(layer, 23, 100)
		ey := arg(layer, 24, 100)
		sx := float64(mix(arg(layer, 25, ex), ex, z)) / 100.0
		sy := float64(mix(arg(layer, 26, ey), ey, z)) / 100.0
		src = Rect{0, 0, tex.CanvasWidth, tex.CanvasHeight}
		dst.Width, dst.Height = src.Width, src.Height
		scaleAbout(&dst, sx, sy, float64(src.Width)*0.5, float64(src.Height)*0.5,
			float64(dst.X)+float64(src.Width)*0.5, float64(dst.Y)+float64(src.Height)*0.5)
		useAlpha = arg(layer, 2, 1) != 0
		c := phase(layer, arg(layer, 27, arg(layer, 3, 1)) != 0, arg(layer, 28, arg(layer, 4, durationValue)),
			arg(layer, 29, arg(layer, 5, 0)), arg(layer, 30, arg(layer, 6, 0)))
		for j := 0; j < 3; j++ {
			add[j] = mix(arg(layer, 34+j, arg(layer, 31+j, 0)), arg(layer, 31+j, 0), c)
		}
	case 99:
		target := color(layer, 1, 0)
		t := curve(float64(layer.Count), durationValue, arg(layer, 8, 0), arg(layer, 9, 0))
		for j := 0; j < 3; j++ {
			add[j] = mix(arg(layer, 4+j, target[j]), target[j], t)
		}
		useAlpha = arg(layer, 7, 1) != 0
	case 100:
		dst.X += shakeX
		dst.Y += shakeY
	}
	picture(out, tex, src, dst, opacity, add, useAlpha && !layer.Opaque, false, false, PictureStandard)
}
