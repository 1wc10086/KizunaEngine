package session

import (
	"strconv"
	"time"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type panelControl struct {
	bounds                  render.Rect
	art                     *render.Texture
	source                  render.Rect
	label                   string
	action                  func(x, y int)
	drag                    bool
	onRelease               bool
	fraction                func() int
	selected                bool
	normalOnly              bool
	front                   *render.Texture
	frontBounds             render.Rect
	buttonArt               *titleButton
	hitArea, hitSource      render.Rect
	pixelHit                bool
	clickFrames, clickSound int
}

type gamePanel struct {
	mode           rt.RuntimeMode
	config         map[string]string
	layer          *game.Session
	script         string
	loop           bool
	picture        *render.Texture
	backdrop       render.Surface
	viewPreview    *render.Surface
	returnToView   func()
	controls       []panelControl
	runs           []core.TextRun
	extraText      func([]core.TextRun) []core.TextRun
	custom         func(*render.Surface)
	overlay        func(*render.Surface)
	afterControls  func(*render.Surface)
	customBackdrop bool
	animate        bool
	input          func(op uint32, x, y int) bool
	observe        func(op uint32, x, y int)
	wheel          func(int)
	back           func()
	cancel         func() bool
	tick           func()
	inputLocked    bool
	revision       uint64
	hover          int
	held           int
	age            uint32
	fade           panelFade
	reveal         menuReveal
	systemReveal   bool
	revealFrom     uint32
	hoverFrom      uint32
	commit         *panelCommit
}

type panelCommit struct {
	index int
	at    uint32
	apply func()
}

type panelFade struct {
	before   render.Surface
	color    [3]int
	kind     int
	duration uint32
	skip     bool
	leaving  bool
	next     func()
}

func (s *Session) uiFields(name string) map[string]string { return uiConfig(s.engine.UIConfig(name)) }

func (s *Session) newPanel(mode rt.RuntimeMode, fields map[string]string, fallback string) *gamePanel {
	return s.newPanelInitial(mode, fields, fallback, nil)
}

func (s *Session) newPanelInitial(mode rt.RuntimeMode, fields map[string]string, fallback string, initialize func(*game.Session)) *gamePanel {
	p := &gamePanel{mode: mode, config: fields, hover: -1, held: -1}
	n, v := textlayout.Number, textlayout.Value
	if n(fields, "backScriptFlag", 0) != 0 {
		p.script = v(fields, "backScriptName", "")
	}
	p.loop = n(fields, "backScriptLoopFlag", 0) != 0
	if p.script != "" {
		layer, err := s.engine.NewMenuBackground()
		if err == nil {
			p.layer = layer
			layer.StartUIBackground(p.script, int(mode), false)
			if initialize != nil {
				initialize(layer)
			}
			frame := layer.StepUIBackground(game.DefaultInput(), p.loop, 1)
			if frame.Wait == game.WaitError || frame.Wait == game.WaitEnded {
				p.script = ""
				if frame.Wait == game.WaitError {
					_ = layer.Close()
					p.layer = nil
				}
			}
		}
	}
	if p.layer == nil {
		p.picture = s.engine.UITexture(v(fields, "filenameBG", fallback))
	}
	return p
}

func (s *Session) openPanel(p *gamePanel) {
	if s.panel == nil {
		s.panelReturn = s.step
	}
	fade := makePanelFade(p.config, "enterFadeIn", s.frameMSLocked())
	if fade.duration != 0 {
		fade.before = s.capturePanelFrame(fade.color)
	}
	p.fade = fade
	p.reveal = readMenuReveal(p.config)
	if p.systemReveal {
		p.reveal = readSystemMenuReveal(p.config)
	}
	p.revealFrom = fade.duration
	s.releasePanel()
	s.panel = p
	s.step = core.StepAwaitSelect
	s.lastComposeValid = false
	s.lastTick = time.Now()
}

func (s *Session) releasePanel() {
	if s.panel != nil && s.panel.layer != nil {
		_ = s.panel.layer.Close()
	}
	s.panel = nil
}

func (s *Session) closePanel() {
	s.releasePanel()
	s.step = s.panelReturn
	s.lastComposeValid = false
	s.lastTick = time.Now()
}

func (s *Session) panelBack() {
	p := s.panel
	if p.inputLocked || p.cancel != nil && p.cancel() {
		return
	}
	target := p.back
	if target == nil {
		target = s.closePanel
	}
	s.leavePanel(target)
}

func (s *Session) leavePanel(target func()) {
	p := s.panel
	if p.fade.leaving {
		return
	}
	fade := makePanelFade(p.config, "exitFadeOut", s.frameMSLocked())
	finish := func(frame render.Surface) {
		s.panelPrevious = &frame
		target()
		s.panelPrevious = nil
	}
	if fade.duration == 0 {
		var previous render.Surface
		if textlayout.Number(p.config, "createExitScreenFlag", 1) != 0 {
			previous = s.capturePanelFrame(fade.color)
		}
		finish(previous)
		return
	}
	fade.before = s.capturePanelFrame(fade.color)
	fade.leaving = true
	fade.next = func() {
		switch {
		case textlayout.Number(p.config, "fillExitScreenFlag", 1) != 0:
			frame := render.Surface{}
			frame.ResizeRaw(s.info.Width, s.info.Height)
			render.PaintRectangle(&frame, render.Rect{Width: frame.Width, Height: frame.Height}, fade.color, 100)
			finish(frame)
		case textlayout.Number(p.config, "createExitScreenFlag", 1) != 0:
			finish(fade.before)
		default:
			finish(render.Surface{})
		}
	}
	p.fade, p.age = fade, 0
	p.revision++
}

func makePanelFade(config map[string]string, prefix string, period uint32) panelFade {
	n := textlayout.Number
	kind := n(config, prefix+"Type", 0)
	if kind < -1 || kind == 0 || kind > 96 || kind == -1 && prefix == "exitFadeOut" {
		return panelFade{}
	}
	return panelFade{
		kind: kind, skip: n(config, prefix+"SkipOkFlag", 1) != 0,
		duration: uint32(textlayout.Clamp(n(config, prefix+"Time", 10), 0, 1000)) * max(1, period),
		color:    [3]int{n(config, prefix+"ColorR", 0), n(config, prefix+"ColorG", 0), n(config, prefix+"ColorB", 0)},
	}
}

func (s *Session) capturePanelFrame(color [3]int) render.Surface {
	out := render.Surface{}
	out.ResizeRaw(s.info.Width, s.info.Height)
	base := s.lastPresented
	if s.panelPrevious != nil {
		base = s.panelPrevious
	}
	if base != nil && base.Valid() {
		copy(out.RGB, base.RGB)
	} else {
		render.PaintRectangle(&out, render.Rect{Width: out.Width, Height: out.Height}, color, 100)
	}
	return out
}

func (s *Session) tickPanel(input game.InputState, elapsed uint32) core.Step {
	p := s.panel
	p.age += elapsed
	if p.fade.duration != 0 && p.age >= p.fade.duration {
		old := p.fade
		p.fade = panelFade{}
		p.revision++
		if old.leaving {
			old.next()
			return s.step
		}
	}
	if p.script != "" {
		frame := p.layer.TickUIBackground(input, p.loop, elapsed)
		if frame.Wait == game.WaitEnded || frame.Wait == game.WaitError {
			p.script = ""
		}
	}
	if p.animate && elapsed != 0 {
		p.revision++
	}
	if p.mode == rt.ModeMinigame {
		s.tickMiniGame(elapsed)
	}
	if p.tick != nil {
		p.tick()
	}
	if commit := p.commit; s.panel == p && commit != nil && p.age >= commit.at {
		p.commit, p.inputLocked = nil, false
		p.revision++
		commit.apply()
	}
	return s.step
}

func (s *Session) panelRevealFrame(p *gamePanel) int {
	if p.age < p.revealFrom {
		return -1
	}
	return int((p.age - p.revealFrom) / max(1, s.frameMSLocked()))
}

func (p *gamePanel) animatedControls() bool {
	for _, c := range p.controls {
		if c.buttonArt != nil && c.buttonArt.animated() {
			return true
		}
	}
	return false
}

func (s *Session) panelPointer(op uint32, x, y int) {
	p := s.panel
	if p.fade.duration != 0 {
		if op == pointerPress || op == pointerTap || op == pointerRightClick {
			if p.fade.skip {
				s.tickPanel(s.input, p.fade.duration)
			}
		}
		return
	}
	if p.inputLocked {
		return
	}
	if !p.reveal.ready(s.panelRevealFrame(p)) {
		if op == pointerPress || op == pointerTap {
			p.reveal = menuReveal{}
			p.revision++
		}
		return
	}
	if p.observe != nil {
		p.observe(op, x, y)
	}
	if op == pointerRightClick && p.mode == rt.ModeMinigame && s.mini != nil &&
		s.mini.board.Type == 3 && s.mini.page >= len(s.mini.instructions) {
		s.mini.stroke(x, y, s.info.Width, s.info.Height, true)
		p.revision++
		return
	}
	if op == pointerRightClick {
		s.panelBack()
		return
	}
	moved := op == pointerMove || op == pointerDrag
	pressed := p.held
	if op == pointerRelease {
		if p.held >= 0 {
			p.revision++
		}
		p.held = -1
	}
	if moved && p.held >= 0 && p.held < len(p.controls) {
		if control := p.controls[p.held]; control.drag {
			control.action(x, y)
			return
		}
	}
	hit := -1
	for i := len(p.controls) - 1; i >= 0; i-- {
		c := p.controls[i]
		if c.contains(x, y) {
			hit = i
			break
		}
	}
	if p.hover != hit {
		p.hover = hit
		p.hoverFrom = p.age
		p.revision++
	}
	if op == pointerRelease && hit >= 0 && pressed == hit {
		c := p.controls[hit]
		if c.onRelease && c.action != nil {
			s.commitPanelAction(p, hit, x, y)
			return
		}
	}
	if hit >= 0 && (op == pointerPress || op == pointerTap) {
		c := p.controls[hit]
		if c.action != nil {
			if c.drag || c.onRelease && op == pointerPress {
				p.held = hit
				p.revision++
			}
			if c.onRelease && op == pointerPress {
				return
			}
			s.commitPanelAction(p, hit, x, y)
		}
		return
	}
	if p.input != nil {
		p.input(op, x, y)
	}
}

func (c panelControl) contains(x, y int) bool {
	area := c.hitArea
	if area.Empty() {
		area = render.Rect{Width: c.bounds.Width, Height: c.bounds.Height}
	}
	x, y = x-c.bounds.X-area.X, y-c.bounds.Y-area.Y
	if x < 0 || y < 0 || x >= area.Width || y >= area.Height {
		return false
	}
	t := c.art
	if !c.pixelHit || t == nil || !t.HasMask || c.hitSource.X < 0 || c.hitSource.Y < 0 ||
		c.hitSource.X >= t.CanvasWidth || c.hitSource.Y >= t.CanvasHeight {
		return true
	}
	x, y = x+c.hitSource.X-t.ContentX, y+c.hitSource.Y-t.ContentY
	return x >= 0 && y >= 0 && x < t.Width && y < t.Height && t.RGBA[(y*t.Width+x)*4+3] != 0
}

func (s *Session) commitPanelAction(p *gamePanel, index, x, y int) {
	c := p.controls[index]
	if c.clickSound != 0 {
		s.controls.pendingSE = c.clickSound
	}
	if c.clickFrames <= 0 || c.drag {
		c.action(x, y)
		return
	}
	delay := uint32(c.clickFrames) * max(1, s.frameMSLocked())
	p.commit = &panelCommit{index: index, at: p.age + delay, apply: func() { c.action(x, y) }}
	p.inputLocked = true
	p.revision++
}

func (s *Session) paintPanel(out *render.Surface) *render.Surface {
	p := s.panel
	bounds := render.Rect{Width: s.info.Width, Height: s.info.Height}
	out.ResizeRaw(bounds.Width, bounds.Height)
	switch {
	case p.customBackdrop:
		clear(out.RGB)
	case p.layer != nil:
		copy(out.RGB, p.layer.Surface().RGB)
	case p.backdrop.Valid():
		copy(out.RGB, p.backdrop.RGB)
	case p.picture != nil:
		clear(out.RGB)
		render.PaintTextureRect(out, p.picture, fullTexture(p.picture), bounds, 100)
	case p.fade.before.Valid():
		copy(out.RGB, p.fade.before.RGB)
	default:
		clear(out.RGB)
	}
	if p.custom != nil {
		p.custom(out)
	}
	for index, c := range p.controls {
		sample := p.reveal.sample(c.bounds, index, len(p.controls), s.panelRevealFrame(p))
		if sample.alpha == 0 {
			continue
		}
		if c.art != nil {
			src := p.controlSource(index, s.frameMSLocked())
			if src.first.Empty() {
				src.first = fullTexture(c.art)
			}
			if c.fraction != nil {
				fraction := textlayout.Clamp(c.fraction(), 0, 100)
				src.first.Width = min(c.art.CanvasWidth, (c.bounds.Width*fraction+50)/100)
				src.first.Height = min(c.art.CanvasHeight, c.bounds.Height)
				sample.area.Width = sample.area.Width * src.first.Width / max(1, c.bounds.Width)
				sample.area.Height = sample.area.Height * src.first.Height / max(1, c.bounds.Height)
				if c.action == nil {
					sample.alpha = sample.alpha * 110 / 255
				}
			}
			src.paint(out, c.art, sample)
		} else if c.label != "" {
			color := [3]int{24, 27, 37}
			if p.hover == index && c.action != nil || c.selected {
				color = [3]int{64, 89, 124}
			}
			render.PaintRectangle(out, sample.clip, color, sample.alpha*92/100)
		}
		if c.front != nil && p.reveal.ready(s.panelRevealFrame(p)) {
			render.PaintTextureRect(out, c.front, fullTexture(c.front), c.frontBounds, 100)
		}
	}
	if p.overlay != nil {
		p.overlay(out)
	}
	if p.afterControls != nil {
		p.afterControls(out)
	}
	fade := p.fade
	if fade.duration > 0 && p.age < fade.duration && fade.before.Valid() {
		if fade.leaving || fade.kind == -1 {
			s.panelTarget.ResizeRaw(bounds.Width, bounds.Height)
			render.PaintRectangle(&s.panelTarget, bounds, fade.color, 100)
		}
		before, after := &fade.before, out
		switch {
		case fade.leaving:
			after = &s.panelTarget
		case fade.kind == -1:
			before = &s.panelTarget
		}
		s.panelWipe.ResizeRaw(bounds.Width, bounds.Height)
		period := max(1, s.frameMSLocked())
		frames := fade.duration / period
		if fade.leaving && frames > 1 {
			frames--
		}
		_ = render.DrawWipe(&s.panelWipe, before, after, max(0, fade.kind-1), p.age/period, frames)
		return &s.panelWipe
	}
	return out
}

func fullTexture(t *render.Texture) render.Rect {
	return render.Rect{Width: t.CanvasWidth, Height: t.CanvasHeight}
}

func (s *Session) panelRuns() []core.TextRun {
	p := s.panel
	if p.fade.duration != 0 && p.age < p.fade.duration || !p.reveal.ready(s.panelRevealFrame(p)) {
		return nil
	}
	out := append(s.panelText[:0], p.runs...)
	if p.extraText != nil {
		out = p.extraText(out)
	}
	for _, c := range p.controls {
		if c.label == "" || c.art != nil {
			continue
		}
		color := uint32(0xfffafafa)
		if c.action == nil {
			color = 0xff999999
		}
		size := min(22, max(12, c.bounds.Height-8))
		out = append(out, messageRun(c.label, c.bounds.X+8, c.bounds.Y+(c.bounds.Height+size)/2-3, size, color, 0xff000000, true))
	}
	s.panelText = out
	return out
}

func (p *gamePanel) controlSource(index int, period uint32) atlasSample {
	c := p.controls[index]
	if c.buttonArt == nil {
		return atlasSample{first: c.source}
	}
	state, elapsed := 0, p.age
	switch {
	case c.normalOnly:
	case c.action == nil:
		state = 3
	case p.held == index || p.commit != nil && p.commit.index == index || c.selected:
		state, elapsed = 2, 0
	case p.hover == index:
		state, elapsed = 1, p.age-min(p.age, p.hoverFrom)
	}
	src := c.buttonArt.atlas(state, uint64(elapsed/max(1, period)))
	if src.first.X < 0 || src.first.Y < 0 || src.first.X >= c.art.CanvasWidth || src.first.Y >= c.art.CanvasHeight {
		return atlasSample{first: c.source}
	}
	return src
}

// inheritPanelArt follows CMenuButtonSetup when one atlas entry provides the
// coordinates for the next. The new button dimensions and hit box stay local.
func (s *Session) inheritPanelArt(fields map[string]string, tag string, previous, button panelControl, reset bool) panelControl {
	if textlayout.Value(fields, tag+"FileName", "") == "" {
		button.art = previous.art
	}
	if button.art == nil {
		button.buttonArt = nil
		return button
	}
	var art titleButton
	if previous.buttonArt != nil {
		art = *previous.buttonArt
	} else {
		reset = true
		for i := range art.states {
			art.states[i] = titleArt{kind: 1, count: 1, speed: 1}
		}
	}
	if reset {
		for i := range art.states {
			art.states[i].x, art.states[i].y = i*button.bounds.Width, 0
		}
	}
	readTitleArt(fields, tag, &art.states)
	art.sideways = textlayout.Number(fields, tag+"TateYoko", flag(art.sideways)) != 0
	art.texture = button.art
	art.item.Width, art.item.Height = uint32(button.bounds.Width), uint32(button.bounds.Height)
	button.buttonArt = &art
	button.source = render.Rect{X: art.states[0].x, Y: art.states[0].y, Width: button.bounds.Width, Height: button.bounds.Height}
	return button
}

func (b titleButton) animated() bool {
	for _, state := range b.states {
		if state.count > 1 {
			return true
		}
	}
	return false
}

func (s *Session) panelButton(c map[string]string, tag, label string, bounds render.Rect, action func()) panelControl {
	return s.panelButtonWithDefaults(c, tag, "", label, bounds, action)
}

func (s *Session) panelButtonWithDefaults(c map[string]string, tag, fallback, label string, bounds render.Rect, action func()) panelControl {
	n := textlayout.Number
	v := textlayout.Value
	bounds = render.Rect{X: n(c, tag+"PrintX", bounds.X), Y: n(c, tag+"PrintY", bounds.Y),
		Width:  textlayout.Clamp(n(c, tag+"SizeX", n(c, fallback+"SizeX", bounds.Width)), 1, 4096),
		Height: textlayout.Clamp(n(c, tag+"SizeY", n(c, fallback+"SizeY", bounds.Height)), 1, 4096)}
	tex := s.engine.UITexture(v(c, tag+"FileName", v(c, fallback+"FileName", "")))
	srcX, srcY := n(c, tag+"PicSrcX1", n(c, fallback+"PicSrcX1", 0)), n(c, tag+"PicSrcY1", n(c, fallback+"PicSrcY1", 0))
	b := panelControl{bounds: bounds, label: label, art: tex,
		source: render.Rect{X: srcX, Y: srcY, Width: bounds.Width, Height: bounds.Height}}
	if tex != nil {
		states := [4]titleArt{}
		for i := range states {
			states[i] = titleArt{x: srcX, y: srcY, count: 1, speed: 1, kind: 1}
		}
		if fallback != "" {
			readTitleArt(c, fallback, &states)
		}
		readTitleArt(c, tag, &states)
		b.buttonArt = &titleButton{texture: tex, states: states, item: core.TitleMenuItem{Width: uint32(bounds.Width), Height: uint32(bounds.Height)},
			sideways: n(c, tag+"TateYoko", n(c, fallback+"TateYoko", 0)) != 0}
	}
	configNumber := func(field string, defaultValue int) int {
		return n(c, tag+field, n(c, fallback+field, defaultValue))
	}
	b.hitArea = render.Rect{X: configNumber("CheckDeltaX", 0), Y: configNumber("CheckDeltaY", 0),
		Width: configNumber("CheckSizeX", bounds.Width), Height: configNumber("CheckSizeY", bounds.Height)}
	b.hitSource = render.Rect{X: configNumber("CheckPicX", 0), Y: configNumber("CheckPicY", 0)}
	b.pixelHit = configNumber("PrintMode", 2) != 0
	if action != nil {
		b.clickFrames = textlayout.Clamp(configNumber("ClickTime", 0), 0, 1000)
		b.clickSound = configNumber("ClickSound", 0)
		b.action = func(int, int) { action() }
	}
	return b
}

func (s *Session) panelBackButton(p *gamePanel) panelControl {
	return s.panelButton(p.config, "Back", "返回", render.Rect{X: max(0, s.info.Width-145), Y: max(0, s.info.Height-52), Width: 130, Height: 42}, s.panelBack)
}

func panelIndex(n int) string { return strconv.Itoa(n + 1) }
