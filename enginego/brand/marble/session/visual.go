package session

import (
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

// The visual script can prepare a background and three actor slots before a
// later blit. Keep those logical surfaces separate from the displayed scene.
type picture struct {
	Scene          stage.Scene
	Objects        objectState
	Base           string
	Actor          [3]string
	PreparedActors [3]string
	Parts          string
	WipeMask       string
	Staged         string
	LastClip       string
	LastClipAt     image.Point
	FlashUntil     time.Duration
	Animation      animation
	Transition     transition
	ProgramEffect  effectSequence
	Shake          shake
	// Overlay has its own coordinates and is composited above the actors.
	Overlay   string
	OverlayAt image.Point
}

type transition struct {
	Before             stage.Scene
	At, Duration, Tick time.Duration
	Mode, Steps        int
	Seed               uint32
	Mask               string
	MaskDelta          int
	BlendStep          int
}

type animation struct {
	Frames       []string
	Order        []int
	At, Interval time.Duration
	Loop         bool
	Index        int
}

type shake struct {
	At, Duration time.Duration
	Mode, Range  int
	Seed         uint32
	Interval     time.Duration
}

func fields(args string) []string {
	out := strings.Split(args, ",")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

func integer(s string) (int, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q", s)
	}
	return int(n), nil
}

func (s *Session) isImage(name string) bool {
	if id, ok := strings.CutPrefix(name, "#"); ok {
		key := strings.ToUpper(id)
		return len(s.actorSets[key]) > 0 || len(s.backgroundSets[key]) > 0
	}
	_, ok := s.packs.Stat(resource.Graphic, name)
	return ok
}

func (s *Session) imageContains(name string, rect image.Rectangle) bool {
	if name == "" || rect.Empty() {
		return false
	}
	img, err := s.render.Image(name)
	return err == nil && rect.In(image.Rectangle{Max: img.Bounds().Size()})
}

func (s *Session) actorMask(name string) string {
	name = strings.ToUpper(name)
	if len(name) > 1 && name[0] == 'B' {
		mask := "M" + name[1:]
		if s.isImage(mask) {
			return mask
		}
	}
	return ""
}

func isSolidName(name string) bool {
	if len(name) < 4 || name[0] != 'S' {
		return false
	}
	for _, c := range name[1:4] {
		if !strings.ContainsRune("0123456789ABCDEFG", c) {
			return false
		}
	}
	return true
}

// The Windows renderer treats Sxxx as three nibbles, with G selecting the
// full 255 endpoint rather than 15*16 (L0041DBB8 and L0041DC44).
func solidColor(name string) uint32 {
	c := uint32(0xff000000)
	if isSolidName(name) {
		for i := 1; i <= 3; i++ {
			v := strings.IndexByte("0123456789ABCDEFG", name[i])
			if v >= 0 {
				c |= uint32(min(v*16, 255)) << uint(8*(3-i))
			}
		}
	}
	return c
}

func (s *Session) setGraphic(args string, staged bool) error {
	return s.setGraphicVariant(args, staged, false)
}

func (s *Session) setBackgroundImage(args string) error {
	return s.setGraphicVariant(args, false, true)
}

func (s *Session) setGraphicVariant(args string, staged, keepActors bool) error {
	f := fields(args)
	if len(f) > 3 {
		return fmt.Errorf("invalid graphic operands %q", args)
	}
	name := strings.ToUpper(f[0])
	if name == "******" {
		// Sonic's GRA dispatch has no branch for this authored placeholder;
		// it leaves the previous image intact rather than opening a resource.
		return nil
	}
	slot, placed := 0, false
	effect := ""
	if len(f) > 1 {
		slot, placed = actorPosition(f[1])
		if !placed {
			effect = f[1]
		}
	}
	if len(f) == 3 {
		if !placed {
			return fmt.Errorf("invalid actor position %q", f[1])
		}
		effect = f[2]
	}
	mode := 0
	if effect != "" {
		// The native decimal reader stops at the first non-digit, e.g. one
		// shipped NANAKO record spells effect six as "6B".
		for _, c := range effect {
			if c < '0' || c > '9' {
				break
			}
			mode = mode*10 + int(c-'0')
			if mode > 255 {
				return fmt.Errorf("invalid graphic transition %q", effect)
			}
		}
	}
	v := &s.visual
	if staged && !placed {
		if !s.isImage(name) && !isSolidName(name) {
			core.Logf("marble: prepared graphic %q not found at %s:%d", name, s.vm.File(), s.vm.Offset())
			return nil
		}
		v.Staged = name
		return nil
	}
	key, composite := strings.CutPrefix(name, "#")
	isActor := !keepActors && (placed || s.actorMask(name) != "" || composite && len(s.actorSets[key]) != 0 ||
		s.usesPackedActors() && strings.HasPrefix(name, "B"))
	if name != "" && (isActor || !isSolidName(name)) {
		if _, err := s.render.Image(name); err != nil {
			if errors.Is(err, resource.ErrImageNotFound) {
				// Native GRA leaves the old surface when its archive lookup
				// fails. VAL1's evening map contains such an authored reference.
				core.Logf("marble: graphic %q not found at %s:%d", name, s.vm.File(), s.vm.Offset())
				return nil
			}
			return err
		}
	}
	old := s.sceneAt()
	if isActor {
		if staged {
			v.PreparedActors[slot] = name
			return nil
		}
		s.commitPrepared()
		if !placed {
			v.Actor = [3]string{}
		}
		v.Actor[slot] = name
		s.buildPicture()
		s.playTransition(old, mode)
		return nil
	}
	s.bgAnimationStop()
	s.clearClipStill()
	v.Objects.clearBlits()
	// BG swaps the backdrop under existing actors. GRA replaces the complete
	// scene, so later SPR commands start with empty actor slots.
	if !keepActors {
		v.Actor, v.PreparedActors = [3]string{}, [3]string{}
	}
	switch {
	case name == "" || isSolidName(name):
		v.Base = ""
		v.Scene.Clear = solidColor(name)
	default:
		v.Base = name
		v.Scene.Clear = 0xff000000
		s.unlockGraphic(name)
	}
	s.buildPicture()
	s.playTransition(old, mode)
	return nil
}

func (s *Session) commitPrepared() {
	v := &s.visual
	if v.Staged != "" {
		v.Base, v.Staged = v.Staged, ""
		v.Scene.Clear = 0xff000000
		if isSolidName(v.Base) {
			v.Scene.Clear, v.Base = solidColor(v.Base), ""
		}
	}
	for i, name := range v.PreparedActors {
		if name != "" {
			v.Actor[i], v.PreparedActors[i] = name, ""
		}
	}
}

func (s *Session) sprites(args string) error {
	f := fields(args)
	if len(f) < 2 || len(f) > 4 {
		return fmt.Errorf("invalid sprite operands %q", args)
	}
	mode, err := integer(f[len(f)-1])
	if err != nil {
		return err
	}
	old := s.sceneAt()
	s.commitPrepared()
	actors := f[:len(f)-1]
	positions := [...]int{1, 0, 2}
	switch len(actors) {
	case 1:
		positions[0] = 0
		s.visual.Actor[1], s.visual.Actor[2] = "", ""
	case 2:
		positions[1] = 2
		s.visual.Actor[0] = ""
	}
	for i, name := range actors {
		slot := positions[i]
		name = strings.ToUpper(name)
		switch name {
		case "-":
			// The interpreter compares '-' before replacing its stored slot.
		case "", "OFF":
			s.visual.Actor[slot] = ""
		default:
			if _, err := s.render.Image(name); err != nil {
				return err
			}
			s.visual.Actor[slot] = name
		}
	}
	s.buildPicture()
	s.playTransition(old, mode)
	return nil
}

func (s *Session) buildPicture() {
	v := &s.visual
	v.Scene.Background(v.Base)
	centers := [3]int{s.reg("S080"), s.reg("S081"), s.reg("S082")}
	if centers[0] == 0 {
		centers[0] = stage.Width / 2
	}
	if centers[1] == 0 {
		centers[1] = 220
	}
	if centers[2] == 0 {
		centers[2] = 580
	}
	for _, i := range [...]int{1, 2, 0} {
		if name := v.Actor[i]; name != "" {
			width := 600
			if img, err := s.render.Image(name); err == nil {
				width = img.Bounds().Dx()
			}
			y := s.reg(fmt.Sprintf("S%03d", 90+i))
			v.Scene.Add(stage.Sprite(name, centers[i]-width/2, y))
		}
	}
	s.dirty()
}

func (s *Session) playTransition(old stage.Scene, mode int) {
	v := &s.visual
	v.Transition = transition{}
	s.releasedEffects()
	if mode == 0 || s.reg("S011") != 0 || s.settings().GraphicSpeed == 0 || s.lastSkip && s.settings().SuppressEffects {
		return
	}
	steps, tick := stage.EffectTiming(mode, s.reg("S016"))
	blendStep := 0
	if s.edition.NativeConfig != nil {
		// This generation dispatches modes 1–3 to one crossfade loop. The
		// older executables use the same mode numbers for directional wipes.
		switch mode {
		case 1:
			blendStep, tick = 16, 10*time.Millisecond
		case 2:
			blendStep, tick = 8, 15*time.Millisecond
		case 3:
			_, tick, blendStep = maskTiming(s.reg("S016"))
		case 17:
			levels := s.reg("S016")
			if levels < 1 || levels > 128 {
				levels = 16
			}
			steps, tick = 4*levels, time.Millisecond*20
		}
		if blendStep != 0 {
			steps = 256 / blendStep
		}
	}
	if count, period := stage.RasterEffectTiming(mode); count > 0 {
		steps, tick = count, period
	}
	mask, delta := "", 0
	if mode == 5 {
		if v.WipeMask != "" {
			mask = v.WipeMask
			steps, tick, delta = maskTiming(s.reg("S016"))
		} else {
			// Older releases queue a shuffled 10×10 grid, with a 16-tick
			// blend tail on the last tile rather than a resource mask.
			steps, tick = 116, 20*time.Millisecond
		}
	}
	if mode == 4 {
		if s.edition.NativeConfig != nil {
			// These builds use mode 4 for the copy/blit branch.
			return
		}
		// The older case 4 extends a centered circle by ten pixels per
		// 20 ms pass before the final blit.
		steps, tick = 50, 20*time.Millisecond
	}
	if tick <= 0 {
		return
	}
	duration := time.Duration(steps) * tick
	v.Transition = transition{Before: old, At: s.clock.now, Duration: duration, Mode: mode, Tick: tick, Steps: steps,
		Mask: mask, MaskDelta: delta, BlendStep: blendStep, Seed: uint32(s.vm.Offset()) + 1}
	s.wait(duration, true)
	s.dirty()
}

func (s *Session) bgAnimationStop() {
	s.visual.Animation = animation{}
}

func (s *Session) bgAnimation(args string) error {
	f := fields(args)
	switch strings.ToUpper(f[0]) {
	case "END", "RELEASE":
		s.bgAnimationStop()
		s.dirty()
		return nil
	}
	code, err := integer(f[0])
	if err != nil {
		return err
	}
	v := &s.visual
	if code < 1 || code > 128 {
		return fmt.Errorf("invalid background animation interval %d", code)
	}
	interval := time.Duration(code*30) * time.Millisecond
	if len(f) == 1 {
		if len(v.Animation.Order) != 0 && v.Animation.Interval != interval {
			// A sole numeric argument changes the timer rate of the currently
			// registered sequence; it does not clear the cached frames.
			v.Animation.At = s.clock.now - time.Duration(max(0, v.Animation.Index))*interval
			v.Animation.Interval = interval
		}
		s.dirty()
		return nil
	}
	if len(f) > 129 {
		return fmt.Errorf("too many background animation operands")
	}
	frames := append([]string(nil), f[1:]...)
	sequence := f[len(f)-1]
	loop := true
	var order []int
	if len(sequence) > 0 && (sequence[0] == '#' || sequence[0] == '>') {
		loop = sequence[0] == '#'
		frames = frames[:len(frames)-1]
		for _, char := range sequence[1:] {
			i := strings.IndexRune("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", char)
			if i < 0 || i >= len(frames) {
				return fmt.Errorf("invalid animation frame %q", char)
			}
			order = append(order, i)
		}
	} else {
		for i := range frames {
			order = append(order, i)
		}
	}
	if len(order) == 0 || len(order) > 128 {
		return fmt.Errorf("invalid animation sequence length")
	}
	for _, name := range frames {
		if !s.isImage(name) {
			return fmt.Errorf("missing animation image %q", name)
		}
	}
	v.Animation = animation{Frames: frames, Order: order, At: s.clock.now, Interval: interval, Loop: loop, Index: -1}
	if !v.Animation.Loop {
		s.wait(interval*time.Duration(len(order)), true)
	}
	s.advanceAnimation()
	return nil
}

func (s *Session) advanceAnimation() bool {
	a := &s.visual.Animation
	if len(a.Order) == 0 || a.Interval <= 0 {
		return false
	}
	i := int(max(0, s.clock.now-a.At) / a.Interval)
	if a.Loop {
		i %= len(a.Order)
	} else {
		i = min(i, len(a.Order)-1)
	}
	if i == a.Index {
		return false
	}
	a.Index = i
	s.visual.Base = a.Frames[a.Order[i]]
	s.buildPicture()
	return true
}

func (s *Session) shakeScreen(args string) error {
	f := fields(args)
	if len(f) != 3 {
		return fmt.Errorf("invalid shake operands %q", args)
	}
	mode, err := integer(f[0])
	if err != nil {
		return err
	}
	n, err := integer(f[1])
	if err != nil {
		return err
	}
	ms, err := integer(f[2])
	if err != nil {
		return err
	}
	if mode < 0 || mode > 2 || n < 0 || n > 400 || ms < 0 || ms > 10000 {
		return fmt.Errorf("invalid shake operands %q", args)
	}
	if n == 0 || s.lastSkip && s.settings().SuppressEffects {
		return nil
	}
	interval := time.Duration(max(1, ms)) * time.Millisecond
	s.visual.Shake = shake{At: s.clock.now, Duration: interval * time.Duration(n), Mode: mode, Interval: interval, Range: n, Seed: uint32(s.vm.Offset()) + 1}
	s.wait(s.visual.Shake.Duration, true)
	s.dirty()
	return nil
}

func (s *Session) sceneAt() stage.Scene {
	v := &s.visual
	scene := v.Scene.Clone()
	s.objectLayers(&scene)
	if tr := v.Transition; tr.Duration > 0 && tr.Tick > 0 {
		elapsed := max(0, s.clock.now-tr.At)
		if elapsed < tr.Duration {
			scene = s.effectScene(tr, scene, int(elapsed/tr.Tick))
		}
	}
	if sh := v.Shake; sh.Duration > 0 && sh.Interval > 0 && s.clock.now-sh.At < sh.Duration {
		phase := int((s.clock.now - sh.At) / sh.Interval)
		shift := max(0, sh.Range-phase)
		dir := -1
		if shift&2 != 0 {
			dir = 1
		}
		var dx, dy int
		switch sh.Mode {
		case 0:
			dx = shift * dir
		case 1:
			dy = shift * dir
		case 2:
			// Eight compass directions, with decaying amplitude. Derive the
			// direction from the phase so a skipped render doesn't reroll it.
			n := (sh.Seed + uint32(phase)*1664525) ^ (uint32(phase) << 10)
			pt := [...]image.Point{{-1, 0}, {-1, 1}, {0, 1}, {1, 1}, {1, 0}, {1, -1}, {0, -1}, {-1, -1}}[(n>>8)&7]
			dx, dy = pt.X*shift, pt.Y*shift
		}
		for i := range scene.Layers {
			scene.Layers[i].X += dx
			scene.Layers[i].Y += dy
		}
	}
	if left := v.FlashUntil - s.clock.now; left > 0 && int((280*time.Millisecond-left)/(20*time.Millisecond))%2 == 0 {
		return stage.Scene{Clear: 0xffffffff}
	}
	s.appendClip(&scene)
	if v.Overlay != "" {
		scene.Add(stage.Sprite(v.Overlay, v.OverlayAt.X, v.OverlayAt.Y))
	}
	return s.applyProgramEffect(scene)
}
