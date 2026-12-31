package session

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type originalModal struct {
	s            *Session
	p            *gamePanel
	f            map[string]string
	images       map[string]*render.Texture
	parts        []modalSprite
	chartPointer chartGesture
	gray         map[*render.Texture]*render.Texture
}

type modalSprite struct {
	texture     *render.Texture
	source, box render.Rect
	animation   titleArt
	horizontal  bool
}

func (s *Session) presentOriginalView() bool {
	frame := s.engine.State()
	if s.panel != nil {
		return false
	}
	if !frame.HasModal {
		if frame.Wait == game.WaitPlace {
			return s.presentPlace()
		}
		return false
	}
	switch frame.Modal.Mode {
	case rt.ModePrintTerm, rt.ModeListenVoice:
		return s.presentCatalog()
	case rt.ModeSelectPlace2:
		return s.presentPlace()
	case rt.ModeSelectChart, rt.ModePrintAchievement, rt.ModeMyPrintResult, rt.ModePrintItem, rt.ModeShop, rt.ModePrintStatus, rt.ModePrintParty:
	default:
		return false
	}
	m := s.newOriginalModal(frame.Modal.Mode)
	s.openPanel(m.p)
	m.rebuild()
	return true
}

func (s *Session) newOriginalModal(mode rt.RuntimeMode) *originalModal {
	f := s.uiFields(rt.SystemModeName(mode))
	if len(f) == 0 && mode == rt.ModeSelectChart {
		f = s.uiFields("chart")
	}
	p := s.newPanelInitial(mode, f, "", func(layer *game.Session) {
		page := s.engine.State().Modal.Page + 1
		layer.SetUIVariable(textlayout.Value(f, "pageNumberVarName", ""), int32(page))
	})
	p.loop = textlayout.Number(f, "backScriptLoopFlag", 1) != 0
	return &originalModal{s: s, p: p, f: f, images: make(map[string]*render.Texture)}
}

func (m *originalModal) reset() {
	p := m.p
	p.controls, p.runs = p.controls[:0], p.runs[:0]
	p.extraText = nil
	m.parts = m.parts[:0]
	p.held, p.hover = -1, -1
	p.wheel, p.input, p.cancel, p.tick, p.overlay = nil, nil, nil, nil, nil
	p.observe, p.afterControls = nil, nil
	p.customBackdrop = false
	p.animate = false
	p.revision++
	p.custom = m.paintParts
}

func (m *originalModal) rebuild() {
	m.reset()
	frame := m.s.engine.State()
	if !frame.HasModal {
		return
	}
	switch frame.Modal.Mode {
	case rt.ModePrintAchievement, rt.ModeMyPrintResult:
		m.progress(frame.Modal)
	case rt.ModePrintItem, rt.ModeShop:
		m.inventory(frame.Modal)
	case rt.ModePrintStatus, rt.ModePrintParty:
		m.status(frame.Modal)
	case rt.ModeSelectChart:
		m.chart(frame.Modal)
	}
}

func (m *originalModal) act(action game.ModalAction, value int) {
	s, p := m.s, m.p
	if s.panel != p {
		return
	}
	old := s.engine.State().Modal
	result := game.ModalResult(s.engine.ActModal(old.Request, int(action), value))
	if result == game.ModalRejected || result == game.ModalUnavailable {
		return
	}
	if result == game.ModalLeaveReady {
		s.leavePanel(func() { m.act(game.ModalCommit, 0) })
		return
	}
	frame := s.engine.State()
	if frame.HasModal && frame.Modal.Mode == old.Mode && result != game.ModalEnterStory {
		if frame.Modal.Page != old.Page && p.layer != nil {
			f := m.f
			p.layer.SetUIVariable(textlayout.Value(f, "pageNumberVarName", ""), int32(frame.Modal.Page+1))
			if p.mode == rt.ModeSelectChart || textlayout.Number(f, "changePageRestartScriptFlag", 0) != 0 {
				p.script = textlayout.Value(f, "backScriptName", "")
				p.layer.StartUIBackground(p.script, int(p.mode), false)
			}
		}
		m.rebuild()
		return
	}
	s.closePanel()
	if result == game.ModalEnterStory {
		s.galleryModal = false
		s.retireTitle()
		s.step = s.stepLocked(s.input)
		return
	}
	if s.restoreGalleryModal() {
		return
	}
	if s.title != nil && !frame.HasModal {
		s.step = core.StepAwaitTitle
	} else {
		s.step = mapWait(frame.Wait)
	}
	s.presentOriginalView()
}

func (m *originalModal) tex(name string) *render.Texture {
	if name == "" || name == "@" {
		return nil
	}
	if t, ok := m.images[name]; ok {
		return t
	}
	t := m.s.engine.UITexture(name)
	if t == nil {
		t = m.s.engine.Artwork(name)
	}
	m.images[name] = t
	return t
}

func (m *originalModal) grayTexture(t *render.Texture) *render.Texture {
	if m.gray == nil {
		m.gray = make(map[*render.Texture]*render.Texture)
	}
	if image := m.gray[t]; image != nil {
		return image
	}
	out := *t
	out.RGBA = append([]byte(nil), t.RGBA...)
	for i := 0; i+3 < len(out.RGBA); i += 4 {
		y := byte((int(out.RGBA[i])*54 + int(out.RGBA[i+1])*183 + int(out.RGBA[i+2])*19) >> 8)
		out.RGBA[i], out.RGBA[i+1], out.RGBA[i+2] = y, y, y
	}
	m.gray[t] = &out
	return &out
}

func (m *originalModal) picture(name string, x, y int) {
	if t := m.tex(name); t != nil {
		m.parts = append(m.parts, modalSprite{texture: t, source: fullTexture(t),
			box: render.Rect{X: x, Y: y, Width: t.CanvasWidth, Height: t.CanvasHeight}})
	}
}

func (m *originalModal) crop(name string, source, target render.Rect) {
	if t := m.tex(name); t != nil && !source.Empty() && !target.Empty() {
		m.parts = append(m.parts, modalSprite{texture: t, source: source, box: target})
	}
}

func (m *originalModal) animatedPicture(name, key string, box render.Rect, horizontal bool) {
	t := m.tex(name)
	if t == nil {
		return
	}
	n := textlayout.Number
	art := titleArt{kind: n(m.f, key+"Type", 1), count: textlayout.Clamp(n(m.f, key+"Pattern", 1), 1, 256),
		speed: textlayout.Clamp(n(m.f, key+"Speed", 1), 1, 1000)}
	m.p.animate = m.p.animate || art.count > 1
	m.parts = append(m.parts, modalSprite{texture: t, box: box, animation: art, horizontal: horizontal})
}

func (m *originalModal) paintParts(out *render.Surface) {
	tick := uint64(m.p.age / max(1, m.s.frameMSLocked()))
	for _, part := range m.parts {
		if part.animation.count > 0 {
			spriteAtlas(part.texture, part.animation, part.box.Width, part.box.Height, part.horizontal, tick).
				paint(out, part.texture, revealSample{area: part.box, clip: part.box, alpha: 100})
		} else {
			render.PaintTextureRect(out, part.texture, part.source, part.box, 100)
		}
	}
}

func (m *originalModal) text(raw string, x, y, size int, color uint32) {
	if raw != "" {
		m.p.runs = append(m.p.runs, messageRun(m.s.decodeGameText(raw), x, y+size, size, color, 0xff121212, false))
	}
}

func (m *originalModal) digits(image string, value, places, w, h, step, x, y int, zeros, left bool) {
	if value < 0 || m.tex(image) == nil {
		return
	}
	label := slotSerial(value, places, zeros)
	label = label[max(0, len(label)-places):]
	if !left {
		x += max(0, places-len(label)) * step
	}
	for _, ch := range label {
		m.crop(image, render.Rect{X: int(ch-'0') * w, Width: w, Height: h}, render.Rect{X: x, Y: y, Width: w, Height: h})
		x += step
	}
}

func (m *originalModal) number(fields map[string]string, key string, value, x, y int) {
	n, v := textlayout.Number, textlayout.Value
	w, h := slotSize(n(fields, key+"FontSizeX", 16)), slotSize(n(fields, key+"FontSizeY", 16))
	name := v(fields, "filename"+key, v(fields, key+"Filename", ""))
	m.digits(name, value, textlayout.Clamp(n(fields, key+"Keta", 2), 1, 9), w, h, n(fields, key+"NextX", w), x, y,
		n(fields, key+"UpZeroFlag", 0) != 0, n(fields, key+"LeftFlag", 0) != 0)
}

func (m *originalModal) button(fields map[string]string, tag, label string, r render.Rect, action func()) panelControl {
	c := m.s.panelButton(fields, tag, label, r, action)
	c.onRelease = true
	return c
}

func (m *originalModal) tabs(prefix string, count, selected int, enabled func(int) bool, choose func(int), decorate func(int, panelControl)) {
	previous := panelControl{bounds: render.Rect{Width: 16, Height: 16}}
	reset := textlayout.Number(m.s.uiFields("game"), "notSrcCopyFlagEnable", 0) != 0
	for i := 0; i < count; i++ {
		tag := prefix + panelIndex(i) + "Button"
		next := previous.bounds
		if i > 0 {
			next.X += next.Width
		}
		var action func()
		if enabled == nil || enabled(i) {
			action = func() { choose(i) }
		}
		off := m.button(m.f, tag+"1", strconv.Itoa(i+1), next, action)
		off = m.s.inheritPanelArt(m.f, tag+"1", previous, off, reset)
		on := m.button(m.f, tag+"2", strconv.Itoa(i+1), off.bounds, nil)
		on = m.s.inheritPanelArt(m.f, tag+"2", off, on, false)
		previous = on
		current := off
		if i == selected {
			on.selected, on.normalOnly = true, true
			current = on
		}
		if decorate != nil {
			decorate(i, current)
		}
		if current.art != nil || action != nil || i == selected {
			m.p.controls = append(m.p.controls, current)
		}
	}
}

func (m *originalModal) navigation(modal game.ScriptModal, showPage bool) {
	f, n := m.f, textlayout.Number
	gameFields := m.s.uiFields("game")
	back, pages := f, f
	if n(f, "backButtonType", 0) == 1 || n(f, "useCommonBackSetup", 0) != 0 {
		back = gameFields
	}
	if n(f, "updownButtonType", 0) == 1 || n(f, "useCommonUpDownSetup", 0) != 0 {
		pages = gameFields
	}
	m.p.back = func() { m.act(game.ModalBack, 0) }
	backRect := render.Rect{X: max(0, m.s.info.Width-145), Y: max(0, m.s.info.Height-53), Width: 130, Height: 42}
	backButton := m.button(back, "Back", "返回", backRect, m.s.panelBack)
	m.p.controls = append(m.p.controls, backButton)
	if showPage && modal.Pages > 1 {
		up := m.button(pages, "Up", "上一页", render.Rect{X: 16, Y: backRect.Y, Width: 85, Height: 40}, func() { m.act(game.ModalPage, modal.Page-1) })
		dn := m.button(pages, "Down", "下一页", render.Rect{X: up.bounds.X + up.bounds.Width, Y: up.bounds.Y + up.bounds.Height, Width: up.bounds.Width, Height: up.bounds.Height}, func() { m.act(game.ModalPage, modal.Page+1) })
		if modal.Page > 0 {
			m.p.controls = append(m.p.controls, up)
		}
		if modal.Page+1 < modal.Pages {
			m.p.controls = append(m.p.controls, dn)
		}
		m.p.wheel = func(delta int) {
			if delta < 0 {
				m.act(game.ModalPage, modal.Page-1)
			} else {
				m.act(game.ModalPage, modal.Page+1)
			}
		}
	}
}
