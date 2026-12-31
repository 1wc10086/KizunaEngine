package session

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

func (m *originalModal) progress(state game.ScriptModal) {
	f, n, v := m.f, textlayout.Number, textlayout.Value
	if state.Mode == rt.ModePrintAchievement {
		w, h := slotSize(n(f, "suujiFontSizeX", 16)), slotSize(n(f, "suujiFontSizeY", 16))
		for _, row := range state.Rows {
			status := "not"
			if row.Flags&game.ModalRowSelected != 0 {
				status = "ok"
			}
			key := "achievement" + strconv.Itoa(row.ID) + status
			x, y := n(f, key+"PrintX", 0), n(f, key+"PrintY", 0)
			m.animatedPicture(v(f, "filename"+key, "ta_anime"), key, render.Rect{X: x, Y: y,
				Width: slotSize(n(f, key+"SizeX", 16)), Height: slotSize(n(f, key+"SizeY", 16))}, true)
			if n(f, "percentPrintFlag", 0) != 0 {
				if percent, err := strconv.Atoi(row.Detail); err == nil {
					m.digits(v(f, "filenameSuuji", ""), percent, 3, w, h, n(f, "suujiNextX", w), x+2*n(f, "percentPrintX", 0),
						y+2*n(f, "percentPrintY", 0), n(f, "suujiUpZeroFlag", 0) != 0, n(f, "suujiLeftFlag", 0) != 0)
				}
			}
		}
		m.navigation(state, false)
		return
	}
	cols, rows := textlayout.Clamp(n(f, "resultsNumberX", 5), 1, 1024), textlayout.Clamp(n(f, "resultsNumberY", 2), 1, 1024)
	w, h := slotSize(n(f, "resultsSizeX", 150)), slotSize(n(f, "resultsSizeY", 200))
	x, y := n(f, "resultsPrintX", 25), n(f, "resultsPrintY", 70)
	dx, dy := n(f, "resultsNextX", w), n(f, "resultsNextY", h)
	var pending string
	type resultHit struct {
		box render.Rect
		id  int
	}
	var hits []resultHit
	for _, row := range state.Rows {
		if row.Flags&game.ModalRowNew != 0 {
			if row.ID == state.Selection {
				pending = row.Asset
			}
			continue
		}
		at := max(0, row.ID-1) % (cols * rows)
		cx, cy := at%cols, at/cols
		box := render.Rect{X: x + cx*dx, Y: y + cy*dy, Width: w, Height: h}
		m.crop(row.Asset, render.Rect{X: cx * w, Y: cy * h, Width: w, Height: h}, box)
		if state.Selection == 0 && row.Flags&game.ModalRowEnabled != 0 {
			hits = append(hits, resultHit{box, row.ID})
		}
	}
	if state.Selection != 0 {
		x, y := n(f, "dialogPrintX", 170), n(f, "dialogPrintY", 130)
		r := render.Rect{X: x, Y: y, Width: slotSize(n(f, "dialogSizeX", 460)), Height: slotSize(n(f, "dialogSizeY", 260))}
		m.crop(pending, render.Rect{Width: r.Width, Height: r.Height}, r)
		c := m.button(f, "Ok", "确定", render.Rect{Width: 105, Height: 38}, func() { m.act(game.ModalConfirm, state.Selection) })
		c.bounds.X, c.bounds.Y = c.bounds.X+x, c.bounds.Y+y
		m.p.controls = append(m.p.controls, c)
		m.p.cancel = func() bool { m.act(game.ModalBack, 0); return true }
		return
	}
	p, s := m.p, m.s
	hovered, start, last := state.Group, p.age, p.age
	p.observe = func(op uint32, x, y int) {
		if op != pointerMove && op != pointerPress && op != pointerTap && op != pointerDrag {
			return
		}
		id := 0
		for _, hit := range hits {
			if pointInPanelRect(hit.box, x, y) {
				id = hit.id
				break
			}
		}
		if id == hovered {
			return
		}
		hovered, start, last = id, p.age, p.age
		frame := s.engine.State()
		s.engine.ActModal(frame.Modal.Request, int(game.ModalHover), id)
		p.animate = id > 0
		p.revision++
	}
	p.tick = func() {
		elapsed := (p.age - last) / max(1, s.frameMSLocked())
		if elapsed > 0 && hovered > 0 {
			s.engine.AdvanceModal(s.engine.State().Modal.Request, elapsed)
			last += elapsed * max(1, s.frameMSLocked())
		}
	}
	p.extraText = func(runs []core.TextRun) []core.TextRun {
		state := s.engine.State().Modal
		font := textlayout.Clamp(n(f, "messageFontSize", 22), 1, 256)
		x, y := n(f, "messagePrintX", 56), n(f, "messagePrintY", 484)
		advance := max(1, font+n(f, "messageSukima", 1))
		if s.engine.OneByteText() {
			advance = max(1, font/2+n(f, "messageSukima", 1))
		}
		capacity := textlayout.Clamp(n(f, "messageLength", 33), 1, 1024)
		for i, line := range state.Text {
			runes := []rune(s.decodeGameText(line))
			shift := 0
			if n(f, "descPrintType", 1) == 1 {
				tick := int((p.age - start) / max(1, s.frameMSLocked()))
				shift = min(max(0, len(runes)-capacity)*advance, max(0, tick-n(f, "scrollStartWait", 150))*textlayout.Clamp(n(f, "scrollSpeed", 3), 1, 4096))
			}
			first := min(len(runes), shift/advance)
			end := min(len(runes), first+capacity)
			if first < end {
				runs = append(runs, messageRun(string(runes[first:end]), x-shift%advance, y+i*n(f, "messageNextY", font+font/2)+font,
					font, textlayout.ConfigColor(f, "messageColor", 0xfffff799), 0xff151515, false))
			}
		}
		return runs
	}
	m.navigation(state, true)
}
