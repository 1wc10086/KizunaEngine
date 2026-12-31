package session

import (
	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

func (s *Session) presentPlace() bool {
	mode := s.engine.PlaceMode()
	if mode != rt.ModeSelectPlace && mode != rt.ModeSelectPlace2 {
		return false
	}
	f := s.uiFields(rt.SystemModeName(mode))
	if len(f) == 0 {
		return false
	}
	n, v := textlayout.Number, textlayout.Value
	p := s.newPanel(mode, f, "idou_bg")
	places, chars := s.engine.Places(), s.engine.PlaceCharacters()
	type placeTarget struct {
		control panelControl
		id, cue int
	}
	var targets []placeTarget
	m := &originalModal{s: s, p: p, f: f, images: make(map[string]*render.Texture)}
	w, h := slotSize(n(f, "areaSizeX", 160)), slotSize(n(f, "areaSizeY", 100))
	cols := max(1, min(4, s.info.Width/w))
	for i, state := range places {
		if state == 0 {
			continue
		}
		index := panelIndex(i)
		tag := "place" + index
		box := render.Rect{X: n(f, "areaX"+index, i%cols*w), Y: n(f, "areaY"+index, i/cols*h), Width: w, Height: h}
		label := s.decodeGameText(v(f, tag+"Name", v(f, "placeAppearVarName"+index, "地点 "+index)))
		var choose func()
		if state == 2 {
			choose = func() {
				s.leavePanel(func() {
					s.closePanel()
					if mode == rt.ModeSelectPlace2 {
						s.actModal(game.ModalChoose, i+1)
					} else {
						input := s.input
						input.Choice = uint32(i + 1)
						s.stepLocked(input)
						s.input.Choice = 0
					}
				})
			}
		}
		button := s.panelButtonWithDefaults(f, tag, "place1", label, box, choose)
		button.onRelease = true
		p.controls = append(p.controls, button)
		if state == 2 || n(f, "autoPicCannotOk", 0) != 0 {
			targets = append(targets, placeTarget{control: button, id: i + 1, cue: n(f, tag+"EnterSound", n(f, "place1EnterSound", 0))})
		}
		if i >= len(chars) || chars[i] <= 0 || state != 2 || n(f, "charaFlag", 0) == 0 {
			continue
		}
		char := chars[i]
		shared := n(f, "allCharaFlag", 0) != 0
		name := v(f, "fileNameCharaBase", "ta_chara") + panelIndex(char-1)
		if shared {
			name = v(f, "fileNameAllChara", "ta_allchara")
		}
		tex := m.tex(name)
		if tex == nil {
			continue
		}
		dx, dy := n(f, "charaX", 0), n(f, "charaY", 0)
		if n(f, "charaCustomFlag", 0) != 0 {
			dx, dy = n(f, "charaX"+index, dx), n(f, "charaY"+index, dy)
		}
		cw, ch := slotSize(n(f, "charaSizeX", 32)), slotSize(n(f, "charaSizeY", 32))
		columns, maxFrames := 0, tex.CanvasWidth/cw
		if shared {
			if char > tex.CanvasWidth/cw {
				continue
			}
			columns, maxFrames = (char-1)*cw, tex.CanvasHeight/ch
		}
		art := titleArt{x: columns, kind: n(f, "charaAnimeType", 1), count: textlayout.Clamp(n(f, "charaAnimePattern", 1), 1, max(1, min(256, maxFrames))),
			speed: textlayout.Clamp(n(f, "charaAnimeSpeed", 1), 1, 1000)}
		p.animate = p.animate || art.count > 1
		m.parts = append(m.parts, modalSprite{texture: tex, animation: art, horizontal: !shared,
			box: render.Rect{X: box.X + dx, Y: box.Y + dy, Width: cw, Height: ch}})
	}
	if n(f, "charaPrintUpper", 1) != 0 {
		p.overlay = m.paintParts
	} else {
		p.custom = m.paintParts
	}
	var preview int
	p.observe = func(op uint32, x, y int) {
		if op != pointerPress && op != pointerMove && op != pointerDrag {
			return
		}
		id, cue := 0, 0
		for _, target := range targets {
			if target.control.contains(x, y) {
				id, cue = target.id, target.cue
				break
			}
		}
		if id == preview {
			return
		}
		preview = id
		if p.layer != nil {
			p.layer.SetUIPlacePreview(uint32(id))
			p.layer.SetUIVariable(v(f, "onButtonVarName", ""), int32(id))
			if n(f, "onButtonChangeToRestartBackScript", 0) != 0 || n(f, "autoPicRestartBackScript", 0) != 0 {
				p.script = v(f, "backScriptName", "")
				p.layer.StartUIBackground(p.script, int(mode), false)
			}
		}
		if cue > 0 {
			s.controls.pendingSE = cue
		}
	}
	p.cancel = func() bool {
		if n(f, "optionOK", 1) != 0 && s.engine.OptionsEnabled() {
			s.openViewOptions(p)
		}
		return true
	}
	s.openPanel(p)
	return true
}

func (s *Session) openViewOptions(previous *gamePanel) {
	fields := s.uiFields("systemmenu")
	var preview *render.Surface
	if s.lastRasterKey.panel == previous && s.lastPresented != nil && s.lastPresented.Valid() {
		frame := s.lastPresented.Clone()
		preview = &frame
	}
	// An overlay returns to the same unadvanced select-place/chart VM.
	s.openSystemMenuWithPreview(fields, preview)
	if p := s.panel; p != nil && p != previous {
		p.returnToView = func() {
			s.closePanel()
			if !s.presentOriginalView() {
				s.presentPlace()
			}
		}
		p.back = p.returnToView
	}
}
