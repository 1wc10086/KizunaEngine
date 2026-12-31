package session

import (
	"unsafe"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type rasterKey struct {
	panel                       *gamePanel
	choice                      *choicePlane
	choiceRevision, choiceFrame uint64
	choiceRemaining             uint32
	statusRevision, statusFrame uint64
	panelRevision, panelScene   uint64
	panelFade                   uint32
	panelButtonFrame            uint32
	panelReveal                 int
	titleTransition             int
	scene                       uint64
	overlay                     [192]atlasSample
	window                      bool
	name                        bool
	variant                     int
	windowConfig                int
	font                        int
	opacity                     int
	title                       bool
	logoRGB                     [3]int
	logoFade                    int
	storyControls               bool
	cursor                      cursorSample
}

// ComposeFrame publishes a display sample. The host retains the previous
// bitmap when dirty is false, even if it supplied a different ring buffer.
func (s *Session) ComposeFrame(dst unsafe.Pointer, size int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.composeLocked(dst, size, true)
}

func (s *Session) composeLocked(dst unsafe.Pointer, n int, retain bool) (bool, error) {
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	if p := s.panel; p != nil {
		key := rasterKey{panel: p, panelRevision: p.revision}
		if p.layer != nil {
			key.panelScene = p.layer.FrameRevision()
		}
		if p.fade.duration != 0 {
			key.panelFade = p.age / max(1, s.frameMSLocked())
		}
		key.panelReveal = min(s.panelRevealFrame(p), p.reveal.wait+p.reveal.frames)
		if p.animatedControls() {
			key.panelButtonFrame = p.age / max(1, s.frameMSLocked())
		}
		if s.lastComposeValid && key == s.lastRasterKey && n == s.lastComposeLen &&
			(retain || uintptr(dst) == s.lastComposeAddr) {
			return false, nil
		}
		return s.writeRaster(dst, n, key, s.paintPanel(&s.panelPixels))
	}
	key := rasterKey{scene: s.engine.FrameRevision()}
	if len(s.statusActive) > 0 && s.startup.stage == 0 {
		key.statusRevision = s.statusRevision
		if s.statusOverlayAnimating() {
			key.statusFrame = s.visualMS / uint64(max(1, s.frameMSLocked()))
		}
	}
	if c := s.choiceUI; c != nil && s.step == core.StepAwaitChoice {
		key.choice, key.choiceRevision = c, c.revision
		key.choiceFrame = s.visualMS / uint64(max(1, s.frameMSLocked()))
		key.choiceRemaining = s.engine.State().ChoiceRemainingMS
	}
	if s.title != nil {
		key.title = true
		key.scene = s.title.background.FrameRevision()
		if s.startup.stage == 0 {
			for i, button := range s.title.buttons {
				key.overlay[i] = s.title.buttonSource(button)
			}
		}
		key.logoRGB, key.logoFade = s.logoFade()
		if s.startup.stage == 0 && !s.title.controlsReady() {
			key.titleTransition = int(s.title.elapsed/uint64(max(1, s.title.background.FrameMS()))) + 1
		}
	}
	if s.title == nil {
		key.storyControls = s.showStoryControls() && len(s.controls.buttons) != 0
		if key.storyControls {
			period := uint64(max(1, s.engine.FrameMS()))
			for i, control := range s.controls.buttons {
				state, elapsed := 0, s.visualMS
				if !s.controlEnabled(control) {
					state = 3
				} else if s.controls.hovered == control.button.item.Key {
					state, elapsed = 1, s.visualMS-s.controls.hoverSince
				}
				if control.button.item.Key != "film-skip" || state != 3 {
					key.overlay[i] = control.button.atlas(state, elapsed/period)
				}
			}
		}
		key.cursor = s.messageCursor()
	}
	if window, _ := s.messageVisibility(); window && s.message.configured {
		d := s.engine.Text()
		key.window, key.variant, key.font = true, d.WindowType, d.FontType
		key.windowConfig = int(s.engine.Runtime().MessageWindow())
		key.name = s.prepareMessage(d).nameSkin
		key.opacity = s.engine.WindowOpacityPercent()
	}
	address := uintptr(dst)
	// Modal panels own a separate surface and report their own invalidation.
	panelDirty := s.engine.PresentationPending()
	if s.lastComposeValid && key == s.lastRasterKey && !panelDirty &&
		n == s.lastComposeLen && (retain || address == s.lastComposeAddr) {
		return false, nil
	}
	var base *render.Surface
	if s.title != nil {
		base = s.title.background.Surface()
	} else {
		base = s.engine.Surface()
	}
	if key.title || key.window || key.storyControls || key.cursor.name != "" || key.choice != nil || key.statusRevision != 0 {
		if !s.plate.Valid() || s.plate.Width != base.Width || s.plate.Height != base.Height {
			s.plate.ResizeRaw(base.Width, base.Height)
		}
		copy(s.plate.RGB, base.RGB)
		if key.title {
			s.title.paint(&s.plate, &key.overlay, s.startup.stage == 0)
			if key.logoFade > 0 {
				render.PaintRectangle(&s.plate, render.Rect{Width: base.Width, Height: base.Height},
					key.logoRGB, key.logoFade)
			}
		}
		if key.window {
			s.paintMessageWindow(&s.plate, key.windowConfig, key.opacity)
		}
		if key.cursor.name != "" {
			render.PaintTexture(&s.plate, s.message.loaded[key.cursor.name], key.cursor.src, key.cursor.at, key.cursor.alpha)
		}
		if key.storyControls {
			for i, control := range s.controls.buttons {
				src := key.overlay[i]
				if !src.first.Empty() {
					target := render.Rect{X: int(control.button.item.X), Y: int(control.button.item.Y), Width: src.first.Width, Height: src.first.Height}
					src.paint(&s.plate, control.button.texture, revealSample{area: target, clip: target, alpha: 100})
				}
			}
		}
		if key.choice != nil {
			s.paintChoice(&s.plate)
		}
		if key.statusRevision != 0 {
			s.paintStatusOverlays(&s.plate)
		}
		base = &s.plate
		if s.onTitle() && s.title.fade.duration > 0 && s.title.elapsed < uint64(s.title.fade.duration) {
			fade := s.title.fade
			width, height := base.Width, base.Height
			before := &fade.before
			if fade.kind == -1 {
				s.panelTarget.ResizeRaw(width, height)
				render.PaintRectangle(&s.panelTarget, render.Rect{Width: width, Height: height}, fade.color, 100)
				before = &s.panelTarget
			}
			s.panelWipe.ResizeRaw(width, height)
			period := max(1, s.frameMSLocked())
			if render.DrawWipe(&s.panelWipe, before, base, max(0, fade.kind-1), uint32(s.title.elapsed)/period, fade.duration/period) == nil {
				base = &s.panelWipe
			}
		}
	}
	return s.writeRaster(dst, n, key, base)
}

func (s *Session) writeRaster(dst unsafe.Pointer, n int, key rasterKey, base *render.Surface) (bool, error) {
	dirty, err := composeBGRA(dst, n, base)
	if dirty {
		s.lastPresented = base
		s.lastRasterKey = key
		s.lastComposeValid = true
		s.lastComposeAddr, s.lastComposeLen = uintptr(dst), n
	}
	return dirty, err
}

func (t *titleScreen) paint(out *render.Surface, sources *[192]atlasSample, buttons bool) {
	if t.image != nil {
		target := render.Rect{Width: out.Width, Height: out.Height}
		render.PaintTextureRect(out, t.image, fullTexture(t.image), target, 100)
	}
	if !buttons {
		return
	}
	frame := t.revealFrame()
	for i, button := range t.buttons {
		if button.invisible {
			continue
		}
		bounds := render.Rect{X: int(button.item.X), Y: int(button.item.Y), Width: int(button.item.Width), Height: int(button.item.Height)}
		sample := t.reveal.sample(bounds, i, len(t.buttons), frame)
		if sample.alpha <= 0 {
			continue
		}
		src := sources[i]
		if button.texture != nil && !src.first.Empty() {
			src.paint(out, button.texture, sample)
		} else {
			render.PaintRectangle(out, sample.clip, [3]int{28, 30, 38}, sample.alpha*85/100)
		}
	}

}

func (t *titleScreen) buttonSource(button titleButton) atlasSample {
	if button.texture == nil {
		return atlasSample{}
	}
	state := 0
	switch {
	case !button.item.Enabled:
		state = 3
	case t.pressed == button.item.Key:
		state = 2
	case t.hovered == button.item.Key:
		state = 1
	}
	return button.atlas(state, t.elapsed/uint64(max(1, t.background.FrameMS())))
}

type atlasSample struct {
	first, second render.Rect
	mix           int
}

func (sample atlasSample) paint(out *render.Surface, tex *render.Texture, reveal revealSample) {
	first, target := reveal.source(sample.first)
	if sample.mix <= 0 || sample.first == sample.second {
		render.PaintTextureRect(out, tex, first, target, reveal.alpha)
		return
	}
	second, _ := reveal.source(sample.second)
	render.PaintTextureTransition(out, tex, first, second, target, 100-sample.mix, reveal.alpha)
}

func (button titleButton) atlas(state int, frame uint64) atlasSample {
	art := button.states[state]
	if art.x < 0 || art.y < 0 {
		art, frame = button.states[0], 0
	}
	return spriteAtlas(button.texture, art, int(button.item.Width), int(button.item.Height), button.sideways, frame)
}

func spriteAtlas(texture *render.Texture, art titleArt, w, h int, sideways bool, tick uint64) atlasSample {
	sample := atlasSample{first: spriteSource(texture, art, w, h, sideways, tick)}
	if art.kind >= 5 && art.count > 1 {
		speed := uint64(max(1, art.speed))
		sample.second = spriteSource(texture, art, w, h, sideways, tick-tick%speed+speed)
		sample.mix = int(100 * (tick % speed) / speed)
	}
	return sample
}

func spriteSource(atlas *render.Texture, art titleArt, width, height int, sideways bool, ticks uint64) render.Rect {
	frame := animationFrame(art, ticks)
	x, y := art.x, art.y
	if sideways {
		cols := max(1, (atlas.CanvasWidth-x)/width)
		if frame < cols {
			x += frame * width
		} else {
			extra, span := frame-cols, max(1, atlas.CanvasWidth/width)
			x, y = extra%span*width, y+(1+extra/span)*height
		}
	} else {
		rows := max(1, (atlas.CanvasHeight-y)/height)
		if frame < rows {
			y += frame * height
		} else {
			extra, span := frame-rows, max(1, atlas.CanvasHeight/height)
			x, y = x+(1+extra/span)*width, extra%span*height
		}
	}
	if x >= atlas.CanvasWidth || y >= atlas.CanvasHeight {
		x, y = art.x, art.y
	}
	return render.Rect{X: x, Y: y, Width: width, Height: height}
}

func animationFrame(art titleArt, ticks uint64) int {
	kind := art.kind
	pingPong := kind == 3 || kind == 4 || kind == 7 || kind == 8
	limited := kind == 2 || kind == 4 || kind == 6 || kind == 8
	cycle := max(1, art.count)
	if pingPong {
		cycle = max(1, (art.count-1)*2)
	}
	frame := ticks / uint64(max(1, art.speed))
	if limited {
		last := cycle - 1
		if pingPong {
			last = cycle
		}
		frame = min(frame, uint64(last))
	} else {
		frame %= uint64(cycle)
	}
	if pingPong && int(frame) >= art.count {
		return max(0, 2*(art.count-1)-int(frame))
	}
	return int(frame)
}

func (s *Session) titleRuns() []core.TextRun {
	if !s.title.controlsReady() {
		return nil
	}
	runs := s.titleTextRuns[:0]
	for _, button := range s.title.buttons {
		if button.texture != nil || button.invisible {
			continue
		}
		color := uint32(0xfff8f8fa)
		if !button.item.Enabled {
			color = 0xffadadb4
		}
		runs = append(runs, messageRun(button.item.Label, int(button.item.X)+12,
			int(button.item.Y)+int(button.item.Height)/2+6, 18, color, 0xff000000, true))
	}
	s.titleTextRuns = runs
	return runs
}

// Story waits retain their configured frame debt, even on faster displays.
func (s *Session) stepStory(input game.InputState, elapsed uint32) core.Step {
	if c := s.choiceUI; c != nil && c.pending >= 0 {
		delay := uint64(textlayout.Clamp(textlayout.Number(c.config, "clickingTime", 5), 0, 1000)) * uint64(max(1, s.frameMSLocked()))
		if s.visualMS-c.confirmed >= delay {
			input.Choice = uint32(c.pending + 1)
		} else {
			input.ExpireChoices = false
		}
	}
	if s.step == core.StepAwaitInput && !input.Advance {
		if s.engine.SkipEffective() {
			input.Advance = s.engine.RequestAdvance()
		} else {
			input.Advance = s.engine.AutoReady(elapsed, s.engine.TextComplete())
		}
	}
	frame := s.engine.Step(game.FrameTiming{ElapsedMS: elapsed, AnimationMS: s.engine.Pace(elapsed)}, input)
	frame = s.settleMovie(frame)
	s.syncChoicePlane(frame)
	s.updateReveal(frame, elapsed)
	if frame.Wait == game.WaitDialogue && frame.Dialogue.Sequence != 0 {
		// The Go engine keeps a complete checkpoint for the current line.
		// A nonzero cursor identifies it without storing a second input log.
		s.engine.CaptureBacklogJump(uint32(frame.Dialogue.Sequence%0xffffffff) + 1)
	}
	if frame.Wait == game.WaitError {
		s.lastErr = frame.Error
	}
	if s.replayStory != nil && (frame.Wait == game.WaitEnded || frame.Wait == game.WaitError) {
		s.finishGalleryReplay()
		return s.step
	}
	if frame.Wait == game.WaitEnded && frame.EndReason == game.EndExit && s.engine.UIConfig("title") != "" {
		s.returnToTitle()
		if s.title != nil {
			return s.step
		}
	}
	s.step = mapWait(frame.Wait)
	s.syncStatusOverlays(rt.RuntimeMode(s.engine.Mode()), false)
	s.presentOriginalView()
	return s.step
}
