// Package gfx ports the RealLive graphics system from
// 项目参考/siglus_rs-main (crates/reallive/src/graphics.rs and object.rs).
//
// Simplifications from the Rust reference:
//   - There is no compositor: DCs are a small RGBA Surface local to this
//     package and object rendering is reduced to DrawOp descriptions (see
//     Graphics.DrawObjects). Rotation, clipping and colour effects are not
//     baked into the ops.
//   - Images are provided by the session with SetImage instead of being
//     decoded from G00 resources.
//   - GAN animation data is reduced to the frame sets the object model
//     needs (see Gan).
//   - format.Region carries no pattern origin, so pattern origins are
//     treated as (0, 0).
//   - HIK playback, shakes, tone curves, serial animations, captures and
//     save/load serialisation are out of scope; the fields they need are
//     omitted.
package gfx

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/reallive/format"
)

// DCCount is the number of device contexts (`DC_COUNT`).
const DCCount = 16

// DrawMode is the automatic/semi-automatic/manual drawing mode.
type DrawMode uint8

const (
	DrawAuto DrawMode = iota
	DrawSemiAuto
	DrawManual
)

// ObjectSettings is one `#OBJECT.nnn` line: layer, space_key, obj_on_off,
// time_mod, disp_sort, init_mod, weather_on_off.
type ObjectSettings struct {
	Layer        int32
	SpaceKey     int32
	ObjOnOff     int32
	TimeMod      int32
	DispSort     int32
	InitMod      int32
	WeatherOnOff int32
}

func objectSettingsFromValues(values []int32) ObjectSettings {
	get := func(index int) int32 {
		if index < len(values) {
			return values[index]
		}
		return 0
	}
	return ObjectSettings{
		Layer:        get(0),
		SpaceKey:     get(1),
		ObjOnOff:     get(2),
		TimeMod:      get(3),
		DispSort:     get(4),
		InitMod:      get(5),
		WeatherOnOff: get(6),
	}
}

// ObjectRef addresses an object slot: foreground or background, a buffer
// number and optionally a child of it (modtype 2 functions).
type ObjectRef struct {
	// Bg selects the background layer instead of the foreground.
	Bg  bool
	Buf int32
	// Child is a child of Buf, or nil.
	Child *int32
}

// FgObjectRef addresses a foreground buffer.
func FgObjectRef(buf int32) ObjectRef {
	return ObjectRef{Buf: buf}
}

// BgObjectRef addresses a background buffer.
func BgObjectRef(buf int32) ObjectRef {
	return ObjectRef{Bg: true, Buf: buf}
}

// ChildObjectRef addresses a child of a foreground buffer.
func ChildObjectRef(buf, child int32) ObjectRef {
	return ObjectRef{Buf: buf, Child: &child}
}

// HaikeiMove is a background scroll to (X, Y) over Time ms; either axis may
// be nil and keep its position.
type HaikeiMove struct {
	X    *int32
	Y    *int32
	Time uint64
}

// HaikeiScroll is a running background scroll.
type HaikeiScroll struct {
	From  [2]int32
	To    [2]int32
	Start uint64
	Time  uint64
}

// StartHaikeiScroll begins a scroll from `from` for the move `m` at `now`.
func StartHaikeiScroll(from [2]int32, m HaikeiMove, now uint64) HaikeiScroll {
	to := from
	if m.X != nil {
		to[0] = *m.X
	}
	if m.Y != nil {
		to[1] = *m.Y
	}
	return HaikeiScroll{From: from, To: to, Start: now, Time: m.Time}
}

// At is the scroll position at `now`.
func (s HaikeiScroll) At(now uint64) [2]int32 {
	if s.Time == 0 || now >= s.Start+s.Time {
		return s.To
	}
	t := float64(now-s.Start) / float64(s.Time)
	lerp := func(a, b int32) int32 {
		return a + int32(math.Round(float64(b-a)*t))
	}
	return [2]int32{lerp(s.From[0], s.To[0]), lerp(s.From[1], s.To[1])}
}

// Finished reports whether the scroll has reached its destination.
func (s HaikeiScroll) Finished(now uint64) bool {
	return now >= s.Start+s.Time
}

// Flash is a flash of colour over the screen or part of it.
type Flash struct {
	Area   *format.Rect
	Colour [3]uint8
	Start  uint64
	// Time is the length of one flash, in ms.
	Time uint64
	// Count is how many times it flashes.
	Count uint32
	// Fade fades out instead of cutting off.
	Fade bool
	// Blink marks a `*PIKACHU*` (blink) command.
	Blink bool
}

// Finished reports whether the flash is over at `now`.
func (f Flash) Finished(now uint64) bool {
	count := f.Count
	if count < 1 {
		count = 1
	}
	return now >= f.Start+f.Time*uint64(count)
}

// Alpha is the opacity at `now` (0 when off).
func (f Flash) Alpha(now uint64) uint8 {
	if now < f.Start || f.Finished(now) || f.Time == 0 {
		return 0
	}
	t := (now - f.Start) % f.Time
	blinking := f.Count > 1
	// Blinks are on for the first half of each period.
	on := f.Time
	if blinking {
		on = f.Time / 2
	}
	if on < 1 {
		on = 1
	}
	if t >= on {
		return 0
	}
	if f.Fade {
		return uint8(255 * (1 - float64(t)/float64(on)))
	}
	return 255
}

// HikState stands in for hik::HikRenderer: the animated background's name
// and scroll offset. Playing the HIK script is out of scope.
type HikState struct {
	Name   string
	Offset [2]int32
}

// GraphicsSnapshot is the graphics state captured at a savepoint.
type GraphicsSnapshot struct {
	DCs   []*Surface
	FG    []*Object
	BG    []*Object
	Stack []string
	// Hik is the HIK background: name and position.
	Hik *HikState
}

// QueuedAnimation is an animation waiting to start (`*GANANM_NEXT_*`).
type QueuedAnimation struct {
	Ref       ObjectRef
	Due       *uint64
	Animation Animation
}

// PreloadedImage is a decoded bitmap retained by a numbered script buffer.
type PreloadedImage struct {
	Name  string
	Image format.Image
}

// Graphics is the state of the device contexts, object layers and scene.
type Graphics struct {
	Width  int32
	Height int32
	// DCs are the device contexts; 0 is the screen and 1 a work surface.
	DCs []*Surface

	FG []*Object
	BG []*Object

	SerialPDT format.PDTSerial

	// Images maps lower-cased script names to decoded images. The session
	// fills it with SetImage.
	Images    map[string]format.Image
	Preloaded map[int32]PreloadedImage
	Colours   [][3]uint8

	ObjectSettings        map[int32]ObjectSettings
	DefaultObjectSettings ObjectSettings

	DrawMode         DrawMode
	RefreshRequested bool
	// Dirty means the screen needs redrawing.
	Dirty bool
	// Stack holds entries of the graphics stack (`stackSize` and friends).
	Stack []string
	// ScreenShake is a whole-screen shake (`ShakeScreen`, `ShakeSpec`).
	ScreenShake *Shake
	// LayerShake is a layer shake (`ShakeLayers*`).
	LayerShake *Shake

	// Transition is the running screen transition (#SEL effect), if any.
	Transition *Transition
	// TransitionFrame is the frame to show instead of composing while a
	// transition runs (the reference's transition_frame).
	TransitionFrame *Surface

	// InterfaceHidden is `ShowBackground` / the space key: hide the
	// interface.
	InterfaceHidden bool
	// CcomHiddenObjects is `CCOM_OBJECT_OFF`: foreground objects hidden
	// while a system menu is up.
	CcomHiddenObjects map[int32]struct{}
	// CcomHideButtons is `CCOM_BTNSEL_OFF`.
	CcomHideButtons bool

	// PausedAnimations is `OBJFRONTANM_PAUSE`: frozen objects and the time
	// they stopped at.
	PausedAnimations map[int]uint64
	// QueuedAnimations are animations to start when the running one ends.
	QueuedAnimations []QueuedAnimation

	Hik *HikState

	// HaikeiPos is `HAIKEI_SET_POS`: the background scroll position.
	HaikeiPos [2]int32
	// HaikeiImage is the picture `bgrLoadHaikei` showed.
	HaikeiImage *format.Image
	// HaikeiScroll is the running scroll, HaikeiQueue those queued after it
	// (`_NEXT`) and HaikeiReady those waiting for `_READY_SYNC`.
	HaikeiScroll *HaikeiScroll
	HaikeiQueue  []HaikeiMove
	HaikeiReady  []HaikeiMove

	// Flash is a screen flash (`BOXFLUSH` and friends).
	Flash *Flash

	Snapshot GraphicsSnapshot
	// LoadedImages are image names loaded since the last query.
	LoadedImages []string
}

// NewGraphics builds the graphics state from the game configuration.
func NewGraphics(gameexe *format.Gameexe) *Graphics {
	if gameexe == nil {
		gameexe = &format.Gameexe{}
	}
	width, height := ScreenSize(gameexe)

	colours := make([][3]uint8, 256)
	for i := range colours {
		colours[i] = [3]uint8{255, 255, 255}
	}
	for _, entry := range gameexe.Filter("COLOR_TABLE.") {
		values := entry.Ints()
		index, ok := entry.KeyNumber(1)
		if !ok || len(values) < 3 {
			continue
		}
		if index < 0 {
			index = 0
		}
		if int(index) < len(colours) {
			colours[index] = [3]uint8{
				clamp8(values[0]),
				clamp8(values[1]),
				clamp8(values[2]),
			}
		}
	}

	defaultSettings := ObjectSettings{}
	if entry, ok := gameexe.Get("OBJECT.999"); ok {
		defaultSettings = objectSettingsFromValues(entry.Ints())
	}
	objectSettings := make(map[int32]ObjectSettings)
	for _, entry := range gameexe.Filter("OBJECT.") {
		parts := entry.KeyParts()
		if len(parts) < 2 {
			continue
		}
		bounds := parseObjectRange(parts[1])
		settings := objectSettingsFromValues(entry.Ints())
		switch len(bounds) {
		case 1:
			objectSettings[bounds[0]] = settings
		case 2:
			for index := int64(bounds[0]); index <= int64(bounds[1]); index++ {
				objectSettings[int32(index)] = settings
			}
		}
	}

	dcs := make([]*Surface, DCCount)
	dcs[0] = NewSurface(width, height)
	dcs[1] = NewSurface(width, height)

	return &Graphics{
		Width:                 width,
		Height:                height,
		DCs:                   dcs,
		FG:                    make([]*Object, ObjectCount),
		BG:                    make([]*Object, ObjectCount),
		Images:                make(map[string]format.Image),
		Preloaded:             make(map[int32]PreloadedImage),
		Colours:               colours,
		ObjectSettings:        objectSettings,
		DefaultObjectSettings: defaultSettings,
		DrawMode:              DrawAuto,
		Dirty:                 true,
		CcomHiddenObjects:     make(map[int32]struct{}),
		PausedAnimations:      make(map[int]uint64),
	}
}

func parseObjectRange(text string) []int32 {
	var out []int32
	for _, part := range strings.FieldsFunc(text, func(c rune) bool {
		return c == ':' || c == '-'
	}) {
		value, err := strconv.ParseInt(strings.TrimSpace(part), 10, 32)
		if err != nil {
			continue
		}
		out = append(out, int32(value))
	}
	return out
}

func clamp8(value int32) uint8 {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return uint8(value)
}

// ScreenRect is the whole screen.
func (g *Graphics) ScreenRect() format.Rect {
	return format.NewRect(0, 0, g.Width, g.Height)
}

// ---- DCs ----------------------------------------------------------------

func dcIndex(dc int32) (int, error) {
	if dc < 0 || int(dc) >= DCCount {
		return 0, fmt.Errorf("gfx: invalid DC %d", dc)
	}
	return int(dc), nil
}

// DC returns a DC, allocated at screen size if it was empty.
func (g *Graphics) DC(dc int32) (*Surface, error) {
	index, err := dcIndex(dc)
	if err != nil {
		return nil, err
	}
	if g.DCs[index] == nil {
		g.DCs[index] = NewSurface(g.Width, g.Height)
	}
	return g.DCs[index], nil
}

// DCMut returns a DC for drawing; writing to DC 0 marks the screen dirty.
func (g *Graphics) DCMut(dc int32) (*Surface, error) {
	index, err := dcIndex(dc)
	if err != nil {
		return nil, err
	}
	if index == 0 {
		g.Dirty = true
	}
	if g.DCs[index] == nil {
		g.DCs[index] = NewSurface(g.Width, g.Height)
	}
	return g.DCs[index], nil
}

// SetDC replaces a DC.
func (g *Graphics) SetDC(dc int32, surface *Surface) error {
	index, err := dcIndex(dc)
	if err != nil {
		return err
	}
	if index == 0 {
		g.Dirty = true
	}
	g.DCs[index] = surface
	return nil
}

// AllocDC is `allocDC(dc, w, h)`; DC 1 is never smaller than the screen and
// DC 0 cannot be reallocated.
func (g *Graphics) AllocDC(dc, width, height int32) error {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	if dc == 1 {
		if width < g.Width {
			width = g.Width
		}
		if height < g.Height {
			height = g.Height
		}
	}
	if dc == 0 {
		return nil
	}
	return g.SetDC(dc, NewSurface(width, height))
}

// FreeDC is `freeDC(dc)`: DC 1 is blanked instead and DC 0 is kept.
func (g *Graphics) FreeDC(dc int32) error {
	index, err := dcIndex(dc)
	if err != nil {
		return err
	}
	switch index {
	case 0:
	case 1:
		g.DCs[1] = NewSurface(g.Width, g.Height)
	default:
		g.DCs[index] = nil
	}
	return nil
}

// EnsureDCSize grows a DC to at least width x height, keeping its pixels.
func (g *Graphics) EnsureDCSize(dc, width, height int32) error {
	current, err := g.DC(dc)
	if err != nil {
		return err
	}
	if current.Width >= width && current.Height >= height {
		return nil
	}
	grownWidth, grownHeight := current.Width, current.Height
	if width > grownWidth {
		grownWidth = width
	}
	if height > grownHeight {
		grownHeight = height
	}
	grown := NewSurface(grownWidth, grownHeight)
	grown.BlitCopy(current)
	return g.SetDC(dc, grown)
}

// ---- images -------------------------------------------------------------

func imageKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// SetImage caches a decoded image under its script name. Live objects
// retain their own image data, and numbered preload slots survive eviction.
func (g *Graphics) SetImage(name string, im format.Image) {
	if g.Images == nil {
		g.Images = make(map[string]format.Image)
	} else if len(g.Images) > 256 {
		clear(g.Images)
		for _, entry := range g.Preloaded {
			g.Images[imageKey(entry.Name)] = entry.Image
		}
	}
	g.Images[imageKey(name)] = im
}

// Image returns a registered image by script name.
func (g *Graphics) Image(name string) (format.Image, bool) {
	im, ok := g.Images[imageKey(name)]
	return im, ok
}

// ---- objects ------------------------------------------------------------

func (g *Graphics) layer(bg bool) []*Object {
	if bg {
		return g.BG
	}
	return g.FG
}

// Object returns the object at r, or nil.
func (g *Graphics) Object(r ObjectRef) *Object {
	if r.Buf < 0 || int(r.Buf) >= ObjectCount {
		return nil
	}
	parent := g.layer(r.Bg)[r.Buf]
	if parent == nil {
		return nil
	}
	if r.Child == nil {
		return parent
	}
	if parent.Data == nil || parent.Data.Kind != ObjectDataParent {
		return nil
	}
	child := *r.Child
	if child < 0 || int(child) >= len(parent.Data.Children) {
		return nil
	}
	return parent.Data.Children[child]
}

// ObjectMut returns the object at r, creating it empty if absent (a parent
// is created for child references).
func (g *Graphics) ObjectMut(r ObjectRef) (*Object, error) {
	if r.Buf < 0 || int(r.Buf) >= ObjectCount {
		return nil, fmt.Errorf("gfx: invalid object %d", r.Buf)
	}
	g.Dirty = true
	var layer *[]*Object
	if r.Bg {
		layer = &g.BG
	} else {
		layer = &g.FG
	}
	if (*layer)[r.Buf] == nil {
		(*layer)[r.Buf] = EmptyObject()
	}
	parent := (*layer)[r.Buf]
	if r.Child == nil {
		return parent, nil
	}
	child := *r.Child
	if child < 0 || int(child) >= ObjectCount {
		return nil, fmt.Errorf("gfx: invalid child object %d", child)
	}
	if parent.Data == nil || parent.Data.Kind != ObjectDataParent {
		parent.Data = &ObjectData{
			Kind:     ObjectDataParent,
			Children: make([]*Object, ObjectCount),
		}
	}
	if parent.Data.Children[child] == nil {
		parent.Data.Children[child] = EmptyObject()
	}
	return parent.Data.Children[child], nil
}

// SetObject replaces the data of an object, resetting its parameters. Image
// names in data are resolved from the registered images.
func (g *Graphics) SetObject(r ObjectRef, data ObjectData) (*Object, error) {
	object, err := g.ObjectMut(r)
	if err != nil {
		return nil, err
	}
	*object = *NewObject(g.resolveData(data))
	return object, nil
}

// resolveData fills image fields from Graphics.Images when the data only
// carries a name.
func (g *Graphics) resolveData(data ObjectData) ObjectData {
	switch data.Kind {
	case ObjectDataFile, ObjectDataGan, ObjectDataDigits, ObjectDataDrift:
		if data.Name != "" && data.Image.Width == 0 && data.Image.Height == 0 &&
			len(data.Image.Pixels) == 0 {
			if image, ok := g.Image(data.Name); ok {
				data.Image = image
			}
		}
	case ObjectDataParent:
		for _, child := range data.Children {
			if child == nil || child.Data == nil {
				continue
			}
			resolved := g.resolveData(*child.Data)
			child.Data = &resolved
		}
	}
	return data
}

// DeleteObject removes an object's data (`objDelete`) or everything
// (`objClear`).
func (g *Graphics) DeleteObject(r ObjectRef, clearParams bool) error {
	object, err := g.ObjectMut(r)
	if err != nil {
		return err
	}
	object.Data = nil
	object.Animation = nil
	object.Mutators = nil
	if clearParams {
		object.Params = ObjectParams{}
	}
	return nil
}

// PromoteObjects is layer promotion (`grpOpenBg`, `grpDisplay`, ...):
// foreground objects without the wipe-copy flag are deleted and background
// objects move to the foreground.
func (g *Graphics) PromoteObjects() {
	g.SerialPDT.Promote()
	for index := 0; index < ObjectCount; index++ {
		background := g.BG[index]
		g.BG[index] = nil
		if background != nil && background.Data != nil {
			g.FG[index] = background
			continue
		}
		if foreground := g.FG[index]; foreground != nil && !foreground.Params.WipeCopy {
			g.FG[index] = nil
		}
	}
	g.Dirty = true
}

// SettingsFor is the `#OBJECT.nnn` settings of a buffer, or the default.
func (g *Graphics) SettingsFor(buf int) ObjectSettings {
	if settings, ok := g.ObjectSettings[int32(buf)]; ok {
		return settings
	}
	return g.DefaultObjectSettings
}

// ---- background ---------------------------------------------------------

// SetHaikeiPos moves the background (`HAIKEI_*_POS`), redrawing a picture
// background on DC 0.
func (g *Graphics) SetHaikeiPos(pos [2]int32) {
	if pos == g.HaikeiPos && g.Hik == nil {
		return
	}
	g.HaikeiPos = pos
	if g.Hik != nil {
		g.Hik.Offset = pos
	}
	g.DrawHaikei()
}

// DrawHaikei draws the picture background onto DC 0 at the scroll position.
func (g *Graphics) DrawHaikei() {
	if g.HaikeiImage == nil {
		return
	}
	x, y := g.HaikeiPos[0], g.HaikeiPos[1]
	dc0, err := g.DCMut(0)
	if err != nil {
		return
	}
	rect := dc0.Rect()
	dc0.Fill(rect, [4]uint8{0, 0, 0, 255}, 255)
	image := *g.HaikeiImage
	src := format.NewRect(x, y, rect.W, rect.H).
		Intersect(format.NewRect(0, 0, int32(image.Width), int32(image.Height)))
	dc0.BlitMask(image, src, src.X-x, src.Y-y, 255)
}

// ---- update -------------------------------------------------------------

// Update advances animations and mutators, background scroll and flash.
func (g *Graphics) Update(now uint64) {
	g.UpdateAfterScript(now, false)
}

// The transition long operation has already sampled and painted its frame.
// Other graphics callers can still advance independent transitions with Update.
func (g *Graphics) UpdateAfterScript(now uint64, transitionDriven bool) {
	changed := false
	if len(g.SerialPDT.FG) > 0 {
		if dc0, err := g.DCMut(0); err == nil {
			// Both image views share the DC bytes. Serial PDT paints into
			// the same plane that the script and compositor read.
			image := format.Image{Width: int(dc0.Width), Height: int(dc0.Height), Pixels: dc0.RGBA}
			changed = g.SerialPDT.Update(&image, now)
		}
		for buffer, animation := range g.SerialPDT.FG {
			if animation.Finished {
				delete(g.SerialPDT.FG, buffer)
			}
		}
	}
	if g.Hik != nil {
		changed = true
	}
	if g.HaikeiScroll != nil {
		scroll := *g.HaikeiScroll
		g.SetHaikeiPos(scroll.At(now))
		changed = true
		if scroll.Finished(now) {
			if len(g.HaikeiQueue) > 0 {
				next := StartHaikeiScroll(scroll.To, g.HaikeiQueue[0], now)
				g.HaikeiQueue = g.HaikeiQueue[1:]
				g.HaikeiScroll = &next
			} else {
				g.HaikeiScroll = nil
			}
		}
	}
	if g.Flash != nil {
		changed = true
		if g.Flash.Finished(now) {
			g.Flash = nil
		}
	}
	if g.ScreenShake != nil || g.LayerShake != nil {
		// ShakeOffsets clears the shakes that have run out.
		g.ShakeOffsets(now)
		changed = true
	}
	if g.Transition != nil && !transitionDriven {
		g.UpdateTransition(now)
		changed = true
	}
	if len(g.QueuedAnimations) > 0 {
		queued := g.QueuedAnimations
		g.QueuedAnimations = nil
		for _, item := range queued {
			object, err := g.ObjectMut(item.Ref)
			if err != nil {
				continue
			}
			ready := false
			if item.Due != nil {
				ready = now >= *item.Due
			} else {
				ready = !object.IsAnimating()
			}
			if ready {
				animation := item.Animation
				start := now
				if item.Due != nil && *item.Due < now {
					start = *item.Due
				}
				animation.Start = start
				object.Animation = &animation
				changed = true
			} else {
				g.QueuedAnimations = append(g.QueuedAnimations, item)
			}
		}
	}
	for _, layer := range [][]*Object{g.FG, g.BG} {
		for _, object := range layer {
			if object != nil && object.Update(now) {
				changed = true
			}
		}
	}
	if changed {
		g.Dirty = true
	}
}

// HasObjectMotion avoids retaining per-frame pixels from an active sprite.
func (g *Graphics) HasObjectMotion() bool {
	for _, object := range g.FG {
		if timeDependentObject(object) {
			return true
		}
	}
	return false
}

func timeDependentObject(object *Object) bool {
	if object == nil || object.Data == nil {
		return false
	}
	if object.Data.Kind == ObjectDataDrift || object.Animation != nil && !object.Animation.Finished || len(object.Mutators) > 0 {
		return true
	}
	for _, child := range object.Data.Children {
		if timeDependentObject(child) {
			return true
		}
	}
	return false
}

// ---- transitions --------------------------------------------------------

// StartTransition starts a screen transition from before to after at now
// (start_transition): the effect is rendered per frame by Update and shown by
// DrawTransition until it ends. It returns the running transition.
func (g *Graphics) StartTransition(params TransitionParams, before, after *Surface, now uint64) *Transition {
	g.Transition = NewTransition(params, before, after, now)
	g.TransitionFrame = nil
	g.Dirty = true
	return g.Transition
}

// UpdateTransition advances the running transition to now and stores its
// frame. It reports whether the transition is still running; the state is
// cleared when it ends.
func (g *Graphics) UpdateTransition(now uint64) bool {
	if g.Transition == nil {
		return false
	}
	if g.Transition.Update(now) {
		g.TransitionFrame = g.Transition.Frame
		g.Dirty = true
		return true
	}
	g.Transition = nil
	g.TransitionFrame = nil
	g.Dirty = true
	return false
}

// EndTransition stops the running transition and drops its frame.
func (g *Graphics) EndTransition() {
	g.Transition = nil
	g.TransitionFrame = nil
	g.Dirty = true
}

// DrawTransition paints the running transition into frame in place of the
// composed scene (the draw path of the reference's transition_frame). It
// reports whether a transition frame was drawn.
func (g *Graphics) DrawTransition(frame *Surface) bool {
	if frame == nil || g.TransitionFrame == nil {
		return false
	}
	area := g.TransitionFrame.Rect().Intersect(frame.Rect())
	if area.Empty() {
		return false
	}
	frame.Blit(g.TransitionFrame, area, area.X, area.Y, 255, BlendCopy, nil)
	return true
}

// PauseAnimation is `OBJFRONTANM_PAUSE`.
func (g *Graphics) PauseAnimation(index int, now uint64) {
	if _, ok := g.PausedAnimations[index]; !ok {
		g.PausedAnimations[index] = now
	}
}

// ResumeAnimation is `OBJFRONTANM_RESUME`: continue from where it stopped.
func (g *Graphics) ResumeAnimation(index int, now uint64) {
	since, ok := g.PausedAnimations[index]
	if !ok {
		return
	}
	delete(g.PausedAnimations, index)
	if index < 0 || index >= len(g.FG) || g.FG[index] == nil || g.FG[index].Animation == nil {
		return
	}
	g.FG[index].Animation.Start += now - since
}

// ---- savepoints ---------------------------------------------------------

// TakeSavepoint captures the current state.
func (g *Graphics) TakeSavepoint() {
	dcs := g.Snapshot.DCs
	if len(dcs) != len(g.DCs) {
		dcs = make([]*Surface, len(g.DCs))
	}
	for i, surface := range g.DCs {
		if surface == nil {
			dcs[i] = nil
			continue
		}
		if dcs[i] == nil || dcs[i].Width != surface.Width || dcs[i].Height != surface.Height {
			dcs[i] = cloneSurface(surface)
		} else {
			copy(dcs[i].RGBA, surface.RGBA)
		}
	}
	snapshot := GraphicsSnapshot{
		DCs:   dcs,
		FG:    cloneObjects(g.FG),
		BG:    cloneObjects(g.BG),
		Stack: append([]string(nil), g.Stack...),
	}
	if g.Hik != nil {
		hik := *g.Hik
		snapshot.Hik = &hik
	}
	g.Snapshot = snapshot
}

func cloneObjects(objects []*Object) []*Object {
	out := make([]*Object, len(objects))
	for i, object := range objects {
		out[i] = object.Clone()
	}
	return out
}

// Reset returns to the initial screen state.
func (g *Graphics) Reset() {
	g.DCs = make([]*Surface, DCCount)
	g.DCs[0] = NewSurface(g.Width, g.Height)
	g.DCs[1] = NewSurface(g.Width, g.Height)
	g.FG = make([]*Object, ObjectCount)
	g.BG = make([]*Object, ObjectCount)
	g.Stack = nil
	g.ScreenShake = nil
	g.LayerShake = nil
	g.Transition = nil
	g.TransitionFrame = nil
	g.InterfaceHidden = false
	g.Hik = nil
	g.HaikeiImage = nil
	g.HaikeiScroll = nil
	g.HaikeiQueue = nil
	g.HaikeiReady = nil
	g.Flash = nil
	g.SerialPDT = format.PDTSerial{}
	g.Dirty = true
}

// RebaseTimes is called after a load, when the clock has a different
// origin: running property animations finish and pattern animations restart
// now.
func (g *Graphics) RebaseTimes(now uint64) {
	var rebase func(object *Object)
	rebase = func(object *Object) {
		if object == nil {
			return
		}
		mutators := object.Mutators
		object.Mutators = nil
		for i := range mutators {
			mutators[i].Finish(&object.Params)
		}
		if object.Animation != nil {
			object.Animation.Start = now
		}
		if object.Data != nil && object.Data.Kind == ObjectDataParent {
			for _, child := range object.Data.Children {
				rebase(child)
			}
		}
	}
	for _, layer := range [][]*Object{g.FG, g.BG} {
		for _, object := range layer {
			rebase(object)
		}
	}
}

// ---- drawing ------------------------------------------------------------

// ShowFlags selects which optional object groups are enabled
// (`ShowObject1`, ...).
type ShowFlags struct {
	Object1 bool
	Object2 bool
	Weather bool
}

// DefaultShowFlags enables every optional group.
func DefaultShowFlags() ShowFlags {
	return ShowFlags{Object1: true, Object2: true, Weather: true}
}

// DrawOp is a reduced drawing instruction: what to draw, where, and in which
// order. Kind selects the meaningful fields.
//
// For DrawOpImage, Src is the source rectangle of Image and X, Y, W, H the
// unrotated destination box. For DrawOpText, Text, FontSize and Colour (packed
// 0xRRGGBB) describe the text. For DrawOpRect, the box is the filter area.
// Rotation, clipping and per-pixel colour effects are not represented.
type DrawOp struct {
	X, Y, W, H int32
	Src        format.Rect
	Image      *format.Image
	Alpha      int32
	Text       string
	FontSize   int32
	Colour     uint32
	Order      int32
	Layer      int32
	Kind       uint8
	// Clip limits where the op may draw; nil means the screen.
	Clip *format.Rect
	// Rotation is the clockwise rotation in degrees (the object stores
	// tenths).
	Rotation float64
}

// DrawOp kinds.
const (
	DrawOpImage uint8 = iota
	DrawOpText
	DrawOpRect
)

// DrawObjects walks the foreground object tree in draw order and describes
// what would be drawn at `now`. Order is the object's z_order and Layer its
// z_layer; z_depth only affects sorting.
func (g *Graphics) DrawObjects(now uint64) []DrawOp {
	return g.DrawObjectsWith(now, DefaultShowFlags())
}

// DrawObjectsWith is DrawObjects with explicit show flags.
func (g *Graphics) DrawObjectsWith(now uint64, show ShowFlags) []DrawOp {
	return g.DrawObjectsOffset(now, show, [2]int32{})
}

// DrawObjectsOffset is draw_objects_offset: DrawObjectsWith with every object
// shifted by offset (the layer shake).
func (g *Graphics) DrawObjectsOffset(now uint64, show ShowFlags, offset [2]int32) []DrawOp {
	var out []DrawOp
	for _, index := range g.objectDrawOrder(show) {
		object := g.FG[index]
		if object == nil {
			continue
		}
		objectNow := now
		if paused, ok := g.PausedAnimations[index]; ok {
			objectNow = paused
		}
		g.appendOps(&out, object, objectNow, object.Params.ZOrder, object.Params.ZLayer, nil, offset)
	}
	return out
}

// RenderObjects draws the foreground objects into frame as pixels, in draw
// order and shifted by offset. Text objects cannot be rasterised without a
// font set, so their draw data is returned instead.
func (g *Graphics) RenderObjects(frame *Surface, now uint64, show ShowFlags, offset [2]int32) []TextDraw {
	return g.RenderObjectsWithTone(frame, now, show, offset, nil)
}

// RenderObjectsWithTone applies the interpreter's per-slot image treatment
// before object shading and blending.
func (g *Graphics) RenderObjectsWithTone(frame *Surface, now uint64, show ShowFlags, offset [2]int32, tone func(int, format.Image) format.Image) []TextDraw {
	ctx := RenderContext{Colours: g.Colours, Now: now, Screen: g.ScreenRect()}
	for _, index := range g.objectDrawOrder(show) {
		object := g.FG[index]
		if object == nil {
			continue
		}
		ctx.Now = now
		if paused, ok := g.PausedAnimations[index]; ok {
			ctx.Now = paused
		}
		ctx.Tone, ctx.Slot = tone, index
		object.renderAt(frame, &ctx, nil, offset)
	}
	return ctx.Text
}

// objectDrawOrder is the indices of the foreground objects to draw, sorted
// by (z_order, z_layer, z_depth, slot).
func (g *Graphics) objectDrawOrder(show ShowFlags) []int {
	type entry struct {
		zOrder int32
		zLayer int32
		zDepth int32
		index  int
	}
	var order []entry
	for index, object := range g.FG {
		if object == nil || !object.Params.Visible || object.Data == nil {
			continue
		}
		if _, hidden := g.CcomHiddenObjects[int32(index)]; hidden {
			continue
		}
		settings := g.SettingsFor(index)
		hidden := (settings.ObjOnOff == 1 && !show.Object1) ||
			(settings.ObjOnOff == 2 && !show.Object2) ||
			(settings.WeatherOnOff != 0 && !show.Weather) ||
			(settings.SpaceKey != 0 && g.InterfaceHidden)
		if hidden {
			continue
		}
		params := &object.Params
		order = append(order, entry{params.ZOrder, params.ZLayer, params.ZDepth, index})
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.zOrder != b.zOrder {
			return a.zOrder < b.zOrder
		}
		if a.zLayer != b.zLayer {
			return a.zLayer < b.zLayer
		}
		if a.zDepth != b.zDepth {
			return a.zDepth < b.zDepth
		}
		return a.index < b.index
	})
	out := make([]int, len(order))
	for i, item := range order {
		out[i] = item.index
	}
	return out
}

// appendOps reduces Object::render to DrawOps, recursing into parents.
func (g *Graphics) appendOps(out *[]DrawOp, object *Object, now uint64, order, layer int32, parent *ObjectParams, offset [2]int32) {
	params := &object.Params
	if !params.Visible || object.Data == nil {
		return
	}
	data := object.Data
	px, py := int32(0), int32(0)
	parentAlpha := int32(255)
	parentScale := [2]float64{1, 1}
	if parent != nil {
		adjustX, adjustY := parent.AdjustSum()
		px, py = parent.X+adjustX, parent.Y+adjustY
		parentAlpha = parent.ComputedAlpha()
		scaleX, scaleY := parent.Scale()
		parentScale = [2]float64{scaleX, scaleY}
	} else {
		px, py = offset[0], offset[1]
	}
	alpha := params.ComputedAlpha() * parentAlpha / 255
	clip := object.renderClip(g.ScreenRect(), parent, px, py)
	switch data.Kind {
	case ObjectDataRect:
		// A filter: shade what lies beneath. The op describes the area;
		// the colour pipeline is applied by the consumer.
		area := format.NewRect(data.Rect.X+px, data.Rect.Y+py, data.Rect.W, data.Rect.H).
			Intersect(clip)
		if !area.Empty() && params.HasEffects() {
			*out = append(*out, DrawOp{
				X: area.X, Y: area.Y, W: area.W, H: area.H,
				Alpha: clampInt32(alpha, 0, 255),
				Order: order, Layer: layer, Kind: DrawOpRect,
			})
		}
	case ObjectDataParent:
		combined := *params
		combined.X += px
		combined.Y += py
		combined.Alpha = alpha
		combined.AdjustAlpha = fullAdjustAlpha()
		for _, child := range data.Children {
			if child != nil {
				g.appendOps(out, child, now, order, layer, &combined, [2]int32{})
			}
		}
	case ObjectDataDigits:
		adjustX, adjustY := params.AdjustSum()
		x := params.X + adjustX + px
		y := params.Y + adjustY + py
		for _, pattern := range DigitPatterns(&params.Digits) {
			region := RegionOf(data.Image, pattern)
			if pattern >= 0 {
				if op, ok := regionOp(&data.Image, region, params, [2]int32{x, y},
					[2]int32{}, alpha, parentScale, clip, order, layer); ok {
					*out = append(*out, op)
				}
			}
			if params.Digits.Space > 0 {
				x += params.Digits.Space
			} else {
				x += region.Rect.W
			}
		}
	case ObjectDataDrift:
		g.appendDriftOps(out, object, data.Image, now, alpha, order, layer, px, py, clip)
	case ObjectDataText:
		adjustX, adjustY := params.AdjustSum()
		width, height := textDimensions(&params.Text)
		scaleX, scaleY := params.Scale()
		scaleX *= parentScale[0]
		scaleY *= parentScale[1]
		opWidth := int32(math.Round(float64(width) * scaleX))
		opHeight := int32(math.Round(float64(height) * scaleY))
		if alpha > 0 && opWidth > 0 && opHeight > 0 {
			colour := uint32(0xffffff)
			if index := int(params.Text.Colour); index >= 0 && index < len(g.Colours) {
				rgb := g.Colours[index]
				colour = uint32(rgb[0])<<16 | uint32(rgb[1])<<8 | uint32(rgb[2])
			}
			clipCopy := clip
			*out = append(*out, DrawOp{
				X: params.X + adjustX + px, Y: params.Y + adjustY + py,
				W: opWidth, H: opHeight,
				Alpha: clampInt32(alpha, 0, 255),
				Text:  params.Text.Text, FontSize: params.Text.Size, Colour: colour,
				Order: order, Layer: layer, Kind: DrawOpText,
				Clip: &clipCopy, Rotation: float64(params.Rotation) / 10,
			})
		}
	case ObjectDataFile, ObjectDataGan:
		pattern, frameOffset, frameAlpha := object.CurrentFrame(now)
		if pattern < 0 {
			return
		}
		pattern += max32(params.Button.State, 0) * boolToInt32(params.Button.IsButton != 0)
		alpha = alpha * clampInt32(frameAlpha, 0, 255) / 255
		region := RegionOf(data.Image, pattern)
		adjustX, adjustY := params.AdjustSum()
		position := [2]int32{
			params.X + adjustX + px + frameOffset[0],
			params.Y + adjustY + py + frameOffset[1],
		}
		if op, ok := regionOp(&data.Image, region, params, position, [2]int32{},
			alpha, parentScale, clip, order, layer); ok {
			*out = append(*out, op)
		}
	}
}

// appendDriftOps reduces render_drift: one op per deterministic particle.
func (g *Graphics) appendDriftOps(out *[]DrawOp, object *Object, image format.Image, now uint64, alpha int32, order, layer, px, py int32, clip format.Rect) {
	for _, particle := range object.driftParticles(now, [2]int32{px, py}) {
		region := RegionOf(image, particle.Pattern)
		if region.Rect.Empty() || alpha <= 0 {
			continue
		}
		clipCopy := clip
		*out = append(*out, DrawOp{
			X: particle.X, Y: particle.Y,
			W: region.Rect.W, H: region.Rect.H,
			Src:   region.Rect,
			Image: &image,
			Alpha: clampInt32(alpha, 0, 255),
			Order: order, Layer: layer, Kind: DrawOpImage,
			Clip: &clipCopy,
		})
	}
}

// regionOp reduces blit_region to a DrawOp: the unrotated destination box of
// a pattern after origin and scale. Rotation and the colour pipeline are
// carried separately (Rotation, and the consumer applying ObjectParams).
func regionOp(image *format.Image, region format.Region, params *ObjectParams, position, patternOrigin [2]int32, alpha int32, parentScale [2]float64, clip format.Rect, order, layer int32) (DrawOp, bool) {
	rect := ownClippedRegion(region.Rect, params.OwnClip)
	if rect.Empty() || alpha <= 0 {
		return DrawOp{}, false
	}
	anchorX, anchorY := patternOrigin[0], patternOrigin[1]
	if params.Origin[0] != 0 || params.Origin[1] != 0 {
		anchorX, anchorY = params.Origin[0], params.Origin[1]
	}
	scaleX, scaleY := params.Scale()
	scaleX *= parentScale[0]
	scaleY *= parentScale[1]
	pivotX, pivotY := anchorX+params.RepOrigin[0], anchorY+params.RepOrigin[1]
	x := int32(math.Round(float64(position[0]+pivotX-anchorX) - float64(pivotX)*scaleX))
	y := int32(math.Round(float64(position[1]+pivotY-anchorY) - float64(pivotY)*scaleY))
	width := int32(math.Round(float64(rect.W) * scaleX))
	height := int32(math.Round(float64(rect.H) * scaleY))
	if width <= 0 || height <= 0 {
		return DrawOp{}, false
	}
	clipCopy := clip
	return DrawOp{
		X: x, Y: y, W: width, H: height,
		Src:   rect,
		Image: image,
		Alpha: clampInt32(alpha, 0, 255),
		Order: order, Layer: layer, Kind: DrawOpImage,
		Clip: &clipCopy, Rotation: float64(params.Rotation) / 10,
	}, true
}

// ScreenSize is `#SCREENSIZE_MOD`: 0 is 640x480, 1 is 800x600; later
// interpreters accept larger sizes.
func ScreenSize(gameexe *format.Gameexe) (int32, int32) {
	values := gameexe.Ints("SCREENSIZE_MOD")
	if len(values) > 0 {
		switch values[0] {
		case 1:
			return 800, 600
		case 2:
			return 1024, 768
		case 3:
			return 1280, 720
		case 999:
			if len(values) >= 3 && values[1] > 0 && values[2] > 0 {
				return values[1], values[2]
			}
		}
	}
	return 640, 480
}
