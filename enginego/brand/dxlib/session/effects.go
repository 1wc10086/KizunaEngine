package session

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"kizuna/enginego/brand/dxlib/script"
	"kizuna/enginego/core/layers"
)

const (
	transitionTexture = "@dxlib/previous"
	effectTick        = 16 * time.Millisecond
)

// Screen fades. Opcodes 0x24/0x25 set the native fade counters 0x6ec274
// (fade-in) and 0x6ec278 (fade-out) to 1 and yield; the renderer at 0x41e4dd
// then advances the active counter by 10 per update and scales the whole
// backbuffer toward black by that counter, so a full sweep takes 26 updates.
// 0x6d8a44 is the "screen lit" flag: 0x41e534 sets it when a fade-in
// completes and 0x41e5bf clears it when a fade-out completes.
//
// Crucially the per-frame draw entry 0x418d70 re-arms a fade-in whenever the
// screen is not lit (0x418eb5: `cmp lit,0; jne skip; mov fadeInCounter,1`).
// A fade-out therefore never leaves the engine black: the very next frame
// starts fading back in. That self-heal is what makes the title screen visible
// after the script's opening 0x25, and it must be reproduced here.
const fadeFrames = 26 // 0xff step at 10 per update

type fadeState struct {
	active  bool // a sweep is running
	in      bool // sweep target: true reaches lit, false reaches dark
	start   time.Duration
	hold    int  // alpha held after a sweep ends (0 lit, 255 dark)
	settled bool // a sweep has completed; the zero value means "startup: dark"
}

// alpha returns the screen's current dark-overlay alpha (0 = fully visible,
// 255 = black). Unlike hold, a running sweep is always animated; a settled
// state is normally "lit", because settleFade re-arms a fade-in whenever the
// screen is dark, mirroring 0x418eb5.
func (f fadeState) alpha(now time.Duration) int {
	if f.active {
		t := min(255, int(255*max(0, now-f.start)/(fadeFrames*effectTick)))
		if f.in {
			return 255 - t
		}
		return t
	}
	if f.settled {
		return f.hold
	}
	// The zero value is the engine's startup state: 0x6d8a44 is zeroed, which
	// means "not lit yet". Rendering starts fully dark and settleFade fades in.
	return 255
}

// running reports whether the sweep is still in progress at now.
func (f fadeState) running(now time.Duration) bool {
	return f.active && now < f.start+fadeFrames*effectTick
}

type screenShake struct {
	start                  time.Duration
	axis, amplitude, steps int
}

func (sh screenShake) end() time.Duration { return sh.start + time.Duration(sh.steps*3)*effectTick }

func (sh screenShake) offset(now time.Duration) image.Point {
	if sh.steps == 0 || now >= sh.end() {
		return image.Point{}
	}
	tick := int(max(0, now-sh.start) / effectTick)
	remaining := sh.steps - tick/3
	amplitude := sh.amplitude * remaining / sh.steps
	if remaining&1 != 0 {
		amplitude = -amplitude
	}
	switch sh.axis {
	case 0:
		return image.Pt(amplitude, 0)
	case 1:
		return image.Pt(0, amplitude)
	default:
		// Use one pair per engine update so repeated reads of a frame agree.
		seed := uint32(tick+1)*1664525 + 1013904223
		size := uint32(2 * sh.amplitude)
		x := (int((seed>>16)%size) - sh.amplitude) * remaining / sh.steps
		seed = seed*1664525 + 1013904223
		y := (int((seed>>16)%size) - sh.amplitude) * remaining / sh.steps
		return image.Pt(x, y)
	}
}

// beginFade starts a screen fade. Opcode 0x24 fades in from dark and 0x25
// fades out to dark. The native handlers are guarded by the lit flag at
// 0x6d8a44: 0x4129ec starts a fade-in only while the screen is dark and
// 0x412a4e starts a fade-out only while it is lit, so a request that targets
// the state the screen is already in is a no-op.
// Both opcodes yield, so the caller resumes after the sweep; Ctrl/skip bypass
// the wait entirely as in the native fast path.
func (s *Session) beginFade(in bool) {
	if s.screenLit() == in {
		return
	}
	s.visual.fade = fadeState{active: true, in: in, start: s.clock.now}
	if !s.skip && !s.ctrlDown {
		s.wait(fadeFrames*effectTick, waitEffect)
	}
	s.dirty()
}

// screenLit reports the native 0x6d8a44 "screen lit" flag. The engine starts
// dark (the flag is zeroed at startup and only 0x41e534, 0x418eab and
// 0x42a566 ever set it), and a fade-in is re-armed every frame while the flag
// is clear (0x418eb5), so "not lit" means "a fade-in is running or imminent".
// A completed fade-out is therefore never a resting state.
func (s *Session) screenLit() bool {
	if f := s.visual.fade; f.active {
		// During a sweep the flag keeps its pre-sweep value; 0x41e534/0x41e5bf
		// flip it only at the end.
		if f.running(s.clock.now) {
			return !f.in
		}
		return f.in
	}
	// A settled sweep already adopted its endpoint into hold.
	return s.visual.fade.settled && s.visual.fade.hold == 0
}

// settleFade performs the per-frame self-heal from 0x418eb5: while the screen
// is not lit and no sweep is running, start a fade-in. This is what recovers
// from a script-issued 0x25 that no matching 0x24 follows, which is exactly
// the shipped title and chapter opening sequences.
func (s *Session) settleFade() {
	f := &s.visual.fade
	if f.active && !f.running(s.clock.now) {
		// A sweep finished this update: adopt its endpoint as the lit state.
		f.hold, f.settled = 255, true
		if f.in {
			f.hold = 0
		}
		f.active = false
	}
	if f.active || s.screenLit() {
		return
	}
	// Screen is dark and idle: launch the fade-in the native draw loop would.
	*f = fadeState{active: true, in: true, start: s.clock.now, hold: 255}
	s.dirty()
}

func (s *Session) startShake(args []byte) error {
	if len(args) != 5 || args[0] > 2 {
		return fmt.Errorf("dxlib: malformed shake")
	}
	amplitude := int(args[1])
	if amplitude == 0 {
		amplitude = 10
	}
	duration := int(args[3])
	if duration == 0 {
		duration = 80
	}
	steps := duration / 10
	if s.skip || s.ctrlDown {
		steps /= 2
	}
	if steps == 0 {
		steps = 2
	}
	s.visual.shake = screenShake{s.clock.now, int(args[0]), amplitude, steps}
	s.dirty()
	return nil
}

func (s *Session) commitVisual(before layers.Scene, mode int) error {
	if _, err := s.layoutScene(); err != nil {
		return err
	}
	// Mode 4 is the native "no transition" path (the new picture appears
	// instantly), and the settings/skip switches disable every blend.
	if mode == 4 || !s.settings.graphicsEffects || s.skip || s.ctrlDown {
		s.clearTransition()
		s.dirty()
		return nil
	}
	if mode == 0 && s.visual.transition.mode == 0 && s.visual.transition.previous != nil {
		return nil
	}
	// DxLib captures the outgoing surface once. During a blend the new
	// scene can keep changing while the captured pixels stay immutable.
	old, err := s.gfx.Raster(before)
	if err != nil {
		return err
	}
	tr := transitionState{mode: mode, start: s.clock.now, previous: old}
	if mode != 0 {
		tr.end = tr.start + s.transitionDuration(mode)
	}
	if tr.needsRaster() {
		tr.rule, err = s.transitionRule(mode)
		if err != nil {
			return err
		}
	}
	s.gfx.Forget(transitionTexture)
	s.visual.frozen, s.visual.transition = nil, tr
	s.dirty()
	return nil
}

func (s *Session) clearTransition() {
	s.visual.frozen, s.visual.transition = nil, transitionState{}
	if s.gfx != nil {
		s.gfx.Forget(transitionTexture)
	}
}

func (s *Session) transitionDuration(mode int) time.Duration {
	var frames int
	switch mode {
	case 1:
		frames = 8 // 255 decreases by 32 per update in the fastest blend.
	case 2, 5, 8:
		frames = 16
	case 6, 9, 14:
		frames = 32
	case 3, 7, 10:
		frames = 64
	case 11, 13:
		frames = (s.cfg.Size.X/32 + 32) / 2
	case 12:
		frames = (s.cfg.Size.Y/32 + 32) / 2
	case 15:
		frames = 16
	case 16, 17, 18:
		frames = (s.cfg.Size.X + 31) / 32
	default:
		if mode >= 0x80 {
			frames = ((mode-0x7f)*100)/17 + 1
		}
	}
	return time.Duration(max(1, frames)) * effectTick
}

func (s *Session) visualAnimating() bool {
	fade := s.visual.fade
	return s.visual.transition.end > s.clock.now || s.visual.shake.end() > s.clock.now ||
		fade.active && s.clock.now < fade.start+fadeFrames*effectTick
}

func (s *Session) updateVisual() bool {
	animated := false
	if tr := &s.visual.transition; tr.end != 0 {
		if s.clock.now >= tr.end {
			s.clearTransition()
		} else if tr.needsRaster() {
			s.gfx.Forget(transitionTexture)
		}
		animated = true
	}
	if sh := &s.visual.shake; sh.steps != 0 {
		if s.clock.now >= sh.end() {
			*sh = screenShake{}
		}
		animated = true
	}
	if f := &s.visual.fade; f.active && f.running(s.clock.now) {
		animated = true
	}
	// 0x418d70: every frame, an unlit idle screen re-arms a fade-in. Doing the
	// same here is what prevents the permanent black frame a lone 0x25 would
	// otherwise cause.
	s.settleFade()
	return animated
}

func (tr transitionState) needsRaster() bool {
	return tr.mode >= 5 && tr.mode <= 10 || tr.mode == 14 || tr.mode == 15
}

func (tr transitionState) progress(now time.Duration) int {
	if tr.end <= tr.start {
		return 0
	}
	return min(255, int(255*max(0, now-tr.start)/(tr.end-tr.start)))
}

func (s *Session) transitionRule(mode int) (*image.Gray, error) {
	rule := image.NewGray(image.Rectangle{Max: s.cfg.Size})
	if mode >= 5 && mode <= 10 && s.visual.mask != "" {
		img, err := s.gfx.Image(s.visual.mask)
		if err != nil {
			return nil, err
		}
		b := img.Bounds()
		for y := 0; y < rule.Rect.Dy(); y++ {
			for x := 0; x < rule.Rect.Dx(); x++ {
				v := img.At(b.Min.X+x*b.Dx()/rule.Rect.Dx(), b.Min.Y+y*b.Dy()/rule.Rect.Dy())
				rule.SetGray(x, y, color.GrayModel.Convert(v).(color.Gray))
			}
		}
		return rule, nil
	}
	for y := 0; y < rule.Rect.Dy(); y++ {
		for x := 0; x < rule.Rect.Dx(); x++ {
			v := min(y, rule.Rect.Dy()-y-1) * 255 / rule.Rect.Dy()
			if mode == 14 {
				v = min(x, rule.Rect.Dx()-x-1) * 255 / rule.Rect.Dx()
			}
			rule.Pix[y*rule.Stride+x] = byte(v)
		}
	}
	return rule, nil
}

func (tr transitionState) texture(now time.Duration) image.Image {
	if !tr.needsRaster() || tr.rule == nil {
		return tr.previous
	}
	out := image.NewRGBA(tr.previous.Bounds())
	threshold := tr.progress(now)
	softness := 64
	if tr.mode >= 8 && tr.mode <= 10 {
		softness = 1
	}
	for y := 0; y < out.Rect.Dy(); y++ {
		mask := tr.rule.Pix[y*tr.rule.Stride:]
		src := tr.previous.Pix[y*tr.previous.Stride:]
		dst := out.Pix[y*out.Stride:]
		for x := 0; x < out.Rect.Dx(); x++ {
			alpha := max(0, min(255, (int(mask[x])+softness-threshold*(255+softness)/255)*255/softness))
			for component := 0; component < 4; component++ {
				i := x*4 + component
				dst[i] = byte(int(src[i]) * alpha / 255)
			}
		}
	}
	return out
}

func (s *Session) sceneWithEffects() (layers.Scene, error) {
	scene, err := s.layoutScene()
	if err != nil {
		return scene, err
	}
	if at := s.visual.shake.offset(s.clock.now); at != (image.Point{}) {
		for i := range scene.Layers {
			scene.Layers[i].X += at.X
			scene.Layers[i].Y += at.Y
			if clip := scene.Layers[i].Clip; !clip.Empty() {
				scene.Layers[i].Clip = clip.Add(at)
			}
		}
	}
	tr := s.visual.transition
	if tr.previous == nil {
		if s.visual.frozen != nil {
			return *s.visual.frozen, nil
		}
		return scene, nil
	}
	progress := tr.progress(s.clock.now)
	switch tr.mode {
	case 11, 12, 13, 16, 17, 18:
		tr.paintWipe(&scene, s.cfg.Size, progress)
	default:
		l := layers.Sprite(transitionTexture, 0, 0)
		if !tr.needsRaster() {
			l.Opacity = byte(255 - progress)
		}
		scene.Add(l)
	}
	return scene, nil
}

// applyFade appends the screen-fade filter. The native renderer scales the
// whole backbuffer toward black by the active counter (0x41e4dd), so the
// overlay must sit above every stage, message and panel layer: callers add it
// last, in sceneFrame. A zero alpha is dropped so a fully lit screen is
// bit-identical to no fade.
func (s *Session) applyFade(f *layers.Frame) {
	a := s.visual.fade.alpha(s.clock.now)
	if a <= 0 {
		return
	}
	f.Add(layers.Rect(image.Rectangle{Max: s.cfg.Size}, uint32(a)<<24))
}

func (tr transitionState) paintWipe(scene *layers.Scene, size image.Point, progress int) {
	add := func(r image.Rectangle) {
		if !r.Empty() {
			l := layers.Sprite(transitionTexture, 0, 0)
			l.Clip = r
			scene.Add(l)
		}
	}
	if tr.mode == 16 {
		w := (size.X - size.X*progress/255) / 2
		add(image.Rect(0, 0, w, size.Y))
		add(image.Rect(size.X-w, 0, size.X, size.Y))
		return
	}
	const strip = 32
	vertical := tr.mode == 12 || tr.mode == 18
	reverse := tr.mode == 13 || tr.mode == 18
	major, minor := size.X, size.Y
	if vertical {
		major, minor = size.Y, size.X
	}
	for p := 0; p < major; p += strip {
		i := p / strip
		if reverse {
			i = (major-1)/strip - i
		}
		done := progress*(strip+(major-1)/strip)/255 - i
		done = max(0, min(strip, done))
		lo, hi := p+done, min(p+strip, major)
		if reverse {
			lo, hi = p, hi-done
		}
		if lo >= hi {
			continue
		}
		if vertical {
			add(image.Rect(0, lo, minor, hi))
		} else {
			add(image.Rect(lo, 0, hi, minor))
		}
	}
}

// setViewport implements opcode 0x38: a full-screen "screen transition"
// cover. The first byte is the blend mode (0..18 match the 0x10 background
// modes), the u16 names either a composite from _BGSET, a solid S<rrggbb>
// colour, or 0xffff for "no cover" (or a 0xNNNN literal for the 4-digit
// form). The cover is committed through the same transition machinery the
// background opcodes use, so its wipe/blend matches the native screen.
func (s *Session) setViewport(p *script.Program, args []byte) error {
	if len(args) != 3 {
		return fmt.Errorf("dxlib: malformed viewport")
	}
	before, err := s.visibleScene()
	if err != nil {
		return err
	}
	id, _ := words(args, 1)
	name := ""
	if id != 0xffff {
		name, err = stringAt(p, args, 1)
		if err != nil {
			return err
		}
	}
	s.visual.viewport = name
	return s.commitVisual(before, int(args[0]))
}
