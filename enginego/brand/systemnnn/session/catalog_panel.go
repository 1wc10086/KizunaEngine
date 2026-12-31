package session

import (
	"fmt"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

func (s *Session) presentCatalog() bool {
	frame := s.engine.State()
	mode := frame.Modal.Mode
	if !frame.HasModal || mode != rt.ModePrintTerm && mode != rt.ModeListenVoice {
		return false
	}
	if s.panel != nil && s.panel.mode == mode {
		return true
	}
	f := s.uiFields(rt.SystemModeName(mode))
	n, v := textlayout.Number, textlayout.Value
	p := s.newPanel(mode, f, "")
	first, lastPage, lastGroup := 0, -1, -1
	scrollDetail := 0
	var rebuild func()
	action := func(op game.ModalAction, value int) {
		current := s.engine.State()
		if current.HasModal && current.Modal.Mode == mode {
			s.engine.ActModal(current.Modal.Request, int(op), value)
			rebuild()
		}
	}
	skinnedButton := func(cfg map[string]string, tag, label string, box render.Rect, apply func()) panelControl {
		c := s.panelButton(cfg, tag, label, box, apply)
		c.onRelease = true
		return c
	}
	terms := mode == rt.ModePrintTerm
	p.back = func() {
		s.releasePanel()
		s.actModal(game.ModalBack, 0)
		s.lastComposeValid = false
	}
	rebuild = func() {
		modal := s.engine.State().Modal
		if lastPage != modal.Page || lastGroup != modal.Group {
			first, lastPage, lastGroup = 0, modal.Page, modal.Group
		}
		p.controls, p.runs = p.controls[:0], p.runs[:0]
		p.hover, p.held = -1, -1
		p.revision++
		prefix, count := "voiceChara", n(f, "voiceCharaNumber", 1)
		if terms {
			prefix, count = "termType", n(f, "termTypeNumber", 1)
		}
		previous := panelControl{bounds: render.Rect{Width: 16, Height: 16}}
		reset := n(s.uiFields("game"), "notSrcCopyFlagEnable", 0) != 0
		for i := 0; i < textlayout.Clamp(count, 1, 256) && count > 1; i++ {
			tag := prefix + panelIndex(i) + "Button"
			next := previous.bounds
			if i > 0 {
				next.X += next.Width
			}
			off := skinnedButton(f, tag+"1", panelIndex(i), next, func() { scrollDetail = 0; action(game.ModalGroup, i) })
			off = s.inheritPanelArt(f, tag+"1", previous, off, reset)
			on := skinnedButton(f, tag+"2", panelIndex(i), off.bounds, nil)
			on = s.inheritPanelArt(f, tag+"2", off, on, false)
			previous = on
			if i == modal.Group {
				on.selected, on.normalOnly = true, true
				p.controls = append(p.controls, on)
			} else {
				p.controls = append(p.controls, off)
			}
		}
		nav, back := f, f
		if n(f, "updownButtonType", 0) == 1 || n(f, "useCommonUpDownSetup", 0) != 0 {
			nav = s.uiFields("game")
		}
		if n(f, "backButtonType", 0) == 1 || n(f, "useCommonBackSetup", 0) != 0 {
			back = s.uiFields("game")
		}
		y := s.info.Height - 52
		if modal.Page > 0 {
			p.controls = append(p.controls, skinnedButton(nav, "Up", "上一页", render.Rect{X: 16, Y: y, Width: 85, Height: 40}, func() { scrollDetail = 0; action(game.ModalPage, modal.Page-1) }))
		}
		if modal.Page+1 < modal.Pages {
			p.controls = append(p.controls, skinnedButton(nav, "Down", "下一页", render.Rect{X: 112, Y: y, Width: 85, Height: 40}, func() { scrollDetail = 0; action(game.ModalPage, modal.Page+1) }))
		}
		w, h := 130, 42
		p.controls = append(p.controls, skinnedButton(back, "Back", "返回", render.Rect{X: max(0, s.info.Width-w-15), Y: y, Width: w, Height: h}, s.panelBack))
		x0, y0 := min(100, max(0, s.info.Width-300)), min(200, max(0, s.info.Height-40))
		visible := min(len(modal.Rows), 1+max(0, s.info.Width-x0-300)/30, 1+max(0, s.info.Height-y0-40)/50)
		last := max(0, len(modal.Rows)-visible)
		first = textlayout.Clamp(first, 0, last)
		var markers []render.Rect
		for i := 0; i < visible; i++ {
			row := modal.Rows[i+first]
			x, y := x0+i*30, y0+i*50
			label := s.decodeGameText(row.Label)
			if row.Flags&game.ModalRowLocked != 0 {
				label = s.decodeGameText(v(f, "unknownVoice", "？？？"))
			}
			var apply func(int, int)
			if row.Flags&game.ModalRowEnabled != 0 {
				apply = func(int, int) { scrollDetail = 0; action(game.ModalChoose, row.ID) }
			}
			r := render.Rect{X: x, Y: y, Width: min(300, s.info.Width-x), Height: 40}
			p.controls = append(p.controls, panelControl{bounds: r, label: label, action: apply, onRelease: true, selected: row.Flags&game.ModalRowSelected != 0})
			if terms && n(f, "createNewMark", 0) != 0 && row.Flags&game.ModalRowNew != 0 {
				markers = append(markers, render.Rect{X: x + n(f, "newMarkPrintDeltaX", 0), Y: y + n(f, "newMarkPrintDeltaY", 0),
					Width: slotSize(n(f, "newMarkSizeX", 16)), Height: slotSize(n(f, "newMarkSizeY", 16))})
			}
		}
		marker := s.engine.UITexture(v(f, "filenameNewMark", "ta_anime"))
		art := titleArt{kind: n(f, "newMarkType", 1), count: textlayout.Clamp(n(f, "newMarkPattern", 1), 1, 256),
			speed: textlayout.Clamp(n(f, "newMarkSpeed", 1), 1, 1000)}
		p.animate = marker != nil && len(markers) > 0 && art.count > 1
		p.overlay = func(out *render.Surface) {
			if marker == nil || !p.reveal.ready(s.panelRevealFrame(p)) {
				return
			}
			at := uint64(p.age / max(1, s.frameMSLocked()))
			for _, dest := range markers {
				spriteAtlas(marker, art, dest.Width, dest.Height, true, at).paint(out, marker, revealSample{area: dest, clip: dest, alpha: 100})
			}
		}
		var detail []string
		if terms && modal.Selection != 0 && s.info.Width > 400 && s.info.Height > 200 {
			for _, raw := range modal.Text {
				plain := textlayout.ParseMarkup(s.decodeGameText(raw), s.engine.OneByteText(), false).Text
				detail = append(detail, wrapSlotSummary(plain, s.info.Width-400, 16, 64)...)
			}
		}
		detailRows := max(1, (s.info.Height-200)/30)
		lastDetail := max(0, len(detail)-detailRows)
		scrollDetail = textlayout.Clamp(scrollDetail, 0, lastDetail)
		for i, body := range detail[scrollDetail:min(len(detail), scrollDetail+detailRows)] {
			p.runs = append(p.runs, messageRun(body, 400, 216+i*30, 16, 0xffffffff, 0xff141414, false))
		}
		p.wheel = func(delta int) {
			direction := 1
			if delta < 0 {
				direction = -1
			}
			if s.input.MouseX >= 400 && lastDetail > 0 {
				scrollDetail += direction
			} else {
				first += direction
			}
			rebuild()
		}
		if len(modal.Rows) == 0 {
			p.runs = append(p.runs, messageRun(fmt.Sprintf("%d / %d", modal.Page+1, max(1, modal.Pages)), x0, y0+16, 16, 0xffffffff, 0xff141414, false))
		}
	}
	s.openPanel(p)
	rebuild()
	s.step = core.StepAwaitSelect
	return true
}
