package session

import (
	"math"
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

type chartGesture struct {
	down, pointer  render.Point
	startScroll    int
	capture        int
	moved, pressed bool
}

func chartRect(r rt.ChartRect) render.Rect {
	return render.Rect{X: int(r.X), Y: int(r.Y), Width: int(r.W), Height: int(r.H)}
}

func chartPoint(x, y int) int {
	if x < 0 || y < 0 || x > 32767 || y > 32767 {
		return -1
	}
	return x<<16 | y
}

func (m *originalModal) chart(state game.ScriptModal) {
	view, ok := m.s.engine.ChartScene()
	if !ok {
		m.navigation(state, false)
		return
	}
	n, v, f, p := textlayout.Number, textlayout.Value, m.f, m.p
	p.animate = true
	gesture := &m.chartPointer
	tabArt := make([]panelControl, len(view.Tabs))
	m.tabs("grow", len(view.Tabs), state.Page, func(i int) bool { return view.Pending < 0 && view.Tabs[i].Enabled }, func(i int) {
		*gesture = chartGesture{}
		m.act(game.ModalPage, i)
	}, func(i int, c panelControl) { tabArt[i] = c })
	// Closed chapters don't occupy a live touch target, but still contribute
	// to the inherited atlas coordinates of the next chapter.
	var controls []panelControl
	for i, t := range tabArt {
		if view.Tabs[i].Visible && (t.art != nil || t.action != nil || i == state.Page) {
			controls = append(controls, t)
		}
	}
	p.controls = controls
	if state.HasReturnMode && view.Pending < 0 {
		m.navigation(state, false)
	}
	if view.Pending >= 0 {
		r := render.Rect{X: n(f, "dialogX", 236), Y: n(f, "dialogY", 160)}
		ok := m.s.menuDialogButton(p, r, "dialogOk", "确认跳转", 0, 0, func() { m.act(game.ModalConfirm, 1) }, true)
		no := m.s.menuDialogButton(p, r, "dialogCancel", "取消跳转", ok.bounds.Width, 0, func() { m.act(game.ModalConfirm, 0) }, true)
		p.controls = []panelControl{ok, no}
		p.cancel = func() bool { m.act(game.ModalConfirm, 0); return true }
	}
	if n(f, "disableQuickSystemMenuButton", 0) == 0 && view.Pending < 0 {
		option := m.s.uiFields("optionButton")
		if v(option, "optionButtonFileName", "") != "" {
			p.controls = append(p.controls, m.button(option, "optionButton", "菜单", render.Rect{Width: 56, Height: 40}, func() { m.s.openViewOptions(p) }))
		}
		if !state.HasReturnMode {
			p.cancel = func() bool { m.s.openViewOptions(p); return true }
		}
	}
	p.custom = func(out *render.Surface) {
		m.paintChart(out, view, tabArt)
	}
	p.customBackdrop = p.layer != nil
	if p.layer != nil {
		p.afterControls = func(out *render.Surface) {
			p.layer.Layers().DrawChartRange(out, 14, 16)
		}
	}
	p.wheel = func(delta int) {
		if view.Pending < 0 {
			m.act(game.ModalScroll, int(view.Visit.ScrollY)+delta*max(1, int(view.Setup.ScrollSpeed)))
		}
	}
	p.input = func(op uint32, x, y int) bool {
		if view.Pending >= 0 {
			return true
		}
		pos := render.Point{X: x, Y: y}
		gesture.pointer = pos
		mini := chartRect(view.Page.MinimapArea)
		node := m.chartNodeAt(view, x, y)
		scroll := func(value int) { m.act(game.ModalScroll, textlayout.Clamp(value, view.ScrollMin, view.ScrollMax)) }
		hover := func() {
			point := chartPoint(x, y)
			f := m.s.engine.State()
			if f.HasModal && f.Modal.Mode == rt.ModeSelectChart {
				m.s.engine.ActModal(f.Modal.Request, int(game.ModalHover), point)
				if refreshed, ok := m.s.engine.ChartScene(); ok {
					view = refreshed
					m.chartDescription(refreshed, m.s.engine.State().Modal.Text)
					p.revision++
				}
			}
		}
		switch op {
		case pointerPress:
			gesture.down, gesture.startScroll, gesture.pressed, gesture.moved = pos, int(view.Visit.ScrollY), true, false
			gesture.capture = 0
			if pointInPanelRect(mini, x, y) && view.ScrollMax > view.ScrollMin {
				gesture.capture = 1
				if view.Setup.JumpMinimap {
					scroll(view.ScrollMin + (y-mini.Y)*(view.ScrollMax-view.ScrollMin)/max(1, mini.Height))
				}
			} else if !node && view.Setup.MainCapture != 0 && pointInPanelRect(chartRect(view.Setup.SlotArea), x, y) {
				gesture.capture = 2
			} else {
				hover()
			}
		case pointerMove, pointerDrag:
			dy := y - gesture.down.Y
			if !gesture.pressed || gesture.capture == 0 {
				hover()
			}
			if gesture.pressed {
				gesture.moved = gesture.moved || dy > 6 || dy < -6 || x-gesture.down.X > 6 || x-gesture.down.X < -6
				switch gesture.capture {
				case 1:
					scroll(gesture.startScroll + dy*(view.ScrollMax-view.ScrollMin)/max(1, mini.Height))
				case 2:
					if view.Setup.MainCapture == 3 {
						dy = dy * (view.ScrollMax - view.ScrollMin) / max(1, m.s.info.Height)
					}
					if view.Setup.CaptureReverse {
						dy = -dy
					}
					if view.Setup.MainCapture == 1 || view.Setup.MainCapture == 3 {
						scroll(gesture.startScroll - dy)
					}
				}
			}
		case pointerTap, pointerRelease:
			if node && (op == pointerTap || gesture.pressed && !gesture.moved && gesture.capture == 0) {
				m.act(game.ModalChoose, chartPoint(x, y))
			}
			*gesture = chartGesture{}
		}
		return true
	}
	m.chartDescription(view, state.Text)
}

func (m *originalModal) chartNodeAt(view game.ChartScene, x, y int) bool {
	w, h := int(view.Setup.SlotWidth), int(view.Setup.SlotHeight)
	for _, node := range view.Nodes {
		r := render.Rect{X: int(node.Screen.X) - w/2, Y: int(node.Screen.Y) - h/2, Width: w, Height: h}
		if pointInPanelRect(r, x, y) {
			return true
		}
	}
	return false
}

func (m *originalModal) chartDescription(view game.ChartScene, lines []string) {
	m.p.runs = m.p.runs[:0]
	if len(lines) == 0 {
		return
	}
	box := m.chartDescriptionRect(view)
	n, f := textlayout.Number, m.f
	font := textlayout.Clamp(n(f, "descFontSize", 20), 1, 128)
	for i, line := range lines {
		m.text(line, box.X+n(f, "descPrintX", 32), box.Y+n(f, "descPrintY", 16)+i*n(f, "descNextY", font+8), font,
			textlayout.ConfigColor(f, "descColor", 0xffffffff))
	}
}

func (m *originalModal) chartDescriptionRect(view game.ChartScene) render.Rect {
	n, v, f := textlayout.Number, textlayout.Value, m.f
	w, h := min(560, m.s.info.Width), 100
	if image := m.tex(v(f, "filenameDescWindow", "ta_chart_meswin1")); image != nil {
		w, h = image.CanvasWidth, image.CanvasHeight
	}
	x, top := (m.s.info.Width-w)/2, (m.s.info.Height/2-h)/2
	if view.PointerY >= m.s.info.Height/2 {
		return render.Rect{X: n(f, "upperDescWindowPrintX", x), Y: n(f, "upperDescWindowPrintY", top), Width: w, Height: h}
	}
	return render.Rect{X: n(f, "lowerDescWindowPrintX", x), Y: n(f, "lowerDescWindowPrintY", m.s.info.Height-top-h), Width: w, Height: h}
}

func chartPulse(tick int, period, lo, hi int) int {
	period = max(1, period)
	at := tick % (period * 2)
	if at > period {
		at = 2*period - at
	}
	return lo + (hi-lo)*at/period
}

func (m *originalModal) paintChart(out *render.Surface, view game.ChartScene, tabs []panelControl) {
	n, v, f := textlayout.Number, textlayout.Value, m.f
	draw := func(name string, x, y int) {
		if t := m.tex(name); t != nil {
			render.PaintTexture(out, t, fullTexture(t), render.Point{X: x, Y: y}, 100)
		}
	}
	tick := int(m.p.age / max(1, m.s.frameMSLocked()))
	backY := view.BackY
	var layers *render.Layers
	center := textlayout.Clamp(int(view.Setup.CenterLayer), 0, 31)
	if m.p.layer != nil {
		layers = m.p.layer.Layers()
	}
	if layers != nil && view.Setup.ScriptTiles {
		count := n(f, "backPicNumber"+strconv.Itoa(int(view.Page.ID)+1), n(f, "backPicNumberCommon", 2))
		for i := 0; i < textlayout.Clamp(count, 1, 4); i++ {
			if t := layers.Slots[i].Texture; t != nil {
				render.PaintOpaqueTexture(out, t, render.Point{X: 0, Y: backY})
				backY += t.CanvasHeight
			}
		}
	} else {
		for _, name := range view.Page.BackTiles {
			if t := m.tex(name); t != nil {
				render.PaintOpaqueTexture(out, t, render.Point{X: 0, Y: backY})
				backY += t.CanvasHeight
			}
		}
	}
	if layers != nil {
		layers.DrawChartRange(out, 0, center)
	}
	t := m.tex(view.Page.CenterAsset)
	if layers != nil && view.Setup.ScriptTiles && layers.Slots[center].Texture != nil {
		t = layers.Slots[center].Texture
	}
	if t != nil {
		speed := n(f, "scrollSpeedX"+strconv.Itoa(int(view.Page.ID)+1), -1)
		x := (tick * speed) % t.CanvasWidth
		y := int(int64(view.BackY)*int64(view.Setup.CenterMultiplier)/100) % t.CanvasHeight
		if x > 0 {
			x -= t.CanvasWidth
		}
		if y > 0 {
			y -= t.CanvasHeight
		}
		for py := y; py < out.Height; py += t.CanvasHeight {
			for px := x; px < out.Width; px += t.CanvasWidth {
				render.PaintTexture(out, t, fullTexture(t), render.Point{X: px, Y: py}, 100)
			}
		}
	}
	if layers != nil {
		layers.DrawChartRange(out, center+1, 14)
	}
	baseColors := [...][3]int{{128, 180, 255}, {36, 99, 192}, {62, 85, 101}, {191, 217, 255}, {72, 148, 255}}
	for i, color := range baseColors {
		for c, ch := range [...]string{"R", "G", "B"} {
			baseColors[i][c] = n(f, "lineColor"+ch+panelIndex(i), color[c])
		}
	}
	pulse := chartPulse(tick, n(f, "lineColorCount", 20), 0, 100)
	for _, edge := range view.Roads {
		style := int(edge.Style)
		color := baseColors[style]
		if edge.Style == rt.ChartEdgeStyleHover {
			for i := range color {
				color[i] = (baseColors[3][i]*(100-pulse) + color[i]*pulse) / 100
			}
		}
		a, b := render.Point{X: int(edge.From.X), Y: int(edge.From.Y)}, render.Point{X: int(edge.To.X), Y: int(edge.To.Y)}
		weight := 2
		if style == 0 || style == 4 {
			weight = 3
		}
		paintModalLine(out, a, b, weight, color, 100)
	}
	if n(f, "debugDontPrintButton", 0) == 0 {
		m.paintChartNodes(out, view, tick)
	}
	for i, tab := range view.Tabs {
		if i >= len(tabs) || !tab.Visible {
			continue
		}
		b := tabs[i].bounds
		if tab.Current {
			draw(v(f, "filenameNowChart", "ta_chartmap_cur01"), b.X, b.Y)
		}
		if tab.New && n(f, "newMarkPrintFlag", 0) != 0 {
			t := m.tex(v(f, "filenameNewMark", "ta_anime"))
			if t != nil {
				r := render.Rect{X: b.X + n(f, "newMarkPrintX", 0), Y: b.Y + n(f, "newMarkPrintY", 0),
					Width: slotSize(n(f, "newMarkSizeX", 16)), Height: slotSize(n(f, "newMarkSizeY", 16))}
				a := titleArt{kind: n(f, "newMarkType", 1), count: textlayout.Clamp(n(f, "newMarkPattern", 1), 1, 256), speed: max(1, n(f, "newMarkSpeed", 1))}
				spriteAtlas(t, a, r.Width, r.Height, true, uint64(tick)).paint(out, t, revealSample{area: r, clip: r, alpha: 100})
			}
		}
	}
	m.chartMinimap(out, view, tick)
	draw(v(f, "filenameTasseido", "ta_chart_comp"), n(f, "tasseidoBaseX", 0), n(f, "tasseidoBaseY", 0))
	digits := m.tex(v(f, "filenameChartFont", "ta_chart_font01"))
	w, h := slotSize(n(f, "chartFontSizeX", 11)), slotSize(n(f, "chartFontSizeY", 18))
	for i, val := range [...]int{view.TotalPercent, view.PagePercent} {
		if digits == nil || val < 0 {
			continue
		}
		label := slotSerial(val, 3, n(f, "chartFontUpZeroFlag", 0) != 0)
		step := n(f, "chartFontNextX", w)
		x, y := n(f, "totalTasseidoX", 80), n(f, "totalTasseidoY", 20)
		if i == 1 {
			x, y = n(f, "tasseidoX", 80), n(f, "tasseidoY", 34)
		}
		if n(f, "chartFontLeftFlag", 0) == 0 {
			x += max(0, 3-len(label)) * step
		}
		for _, digit := range label {
			render.PaintTexture(out, digits, render.Rect{X: int(digit-'0') * w, Width: w, Height: h}, render.Point{X: x, Y: y}, 100)
			x += step
		}
	}
	if len(m.s.engine.State().Modal.Text) > 0 {
		r := m.chartDescriptionRect(view)
		draw(v(f, "filenameDescWindow", "ta_chart_meswin1"), r.X, r.Y)
	}
	if m.chartPointer.capture == 2 {
		r := m.chartPointer.pointer
		draw(v(f, "filenameCapturePic", "ta_capture"), r.X+n(f, "capturePrintX", 0), r.Y+n(f, "capturePrintY", 0))
	}
	if view.Pending >= 0 {
		draw(v(f, "filenameDialog", "ta_dialog_4"), n(f, "dialogX", 236), n(f, "dialogY", 160))
	}
}

func (m *originalModal) paintChartNodes(out *render.Surface, view game.ChartScene, tick int) {
	n, f := textlayout.Number, m.f
	w, h := int(view.Setup.SlotWidth), int(view.Setup.SlotHeight)
	pulse := chartPulse(tick, n(f, "buttonMultiCount", 40), 100, textlayout.Clamp(n(f, "buttonMulti", 140), 1, 300))
	mark := m.tex(view.Setup.CompleteAsset)
	for _, node := range view.Nodes {
		size, alpha := 100, 100
		switch node.Style {
		case rt.ChartNodeStyleForward:
			size, alpha = pulse, n(f, "selectOkSlotTransPercent", 80)
		case rt.ChartNodeStyleHover:
			size, alpha = n(f, "selectButtonMulti2", 120), n(f, "selectSlotTransPercent", 80)
			if node.Access == rt.ChartAccessForward {
				size = n(f, "selectButtonMulti", 140)
			}
		case rt.ChartNodeStyleCurrentHover:
			size = n(f, "selectButtonMulti2", 120)
		}
		size = textlayout.Clamp(size, 1, 300)
		dw, dh := w*size/100, h*size/100
		r := render.Rect{X: int(node.Screen.X) - dw/2, Y: int(node.Screen.Y) - dh/2, Width: dw, Height: dh}
		if r.X >= out.Width || r.Y >= out.Height || r.X+r.Width <= 0 || r.Y+r.Height <= 0 {
			continue
		}
		src := chartRect(node.Slice.Source)
		image := m.tex(node.Slice.Asset)
		if node.Style == rt.ChartNodeStyleUnseen {
			image, src = m.tex(view.Setup.UnseenAsset), render.Rect{Width: w, Height: h}
		}
		if image != nil {
			if node.Style == rt.ChartNodeStyleDisabled {
				render.PaintTextureRect(out, m.grayTexture(image), src, r, alpha)
			} else {
				render.PaintTextureRect(out, image, src, r, alpha)
			}
		}
		if node.Current {
			if now := m.tex(view.Setup.CurrentAsset); now != nil {
				render.PaintTextureRect(out, now, fullTexture(now), r, 100)
			}
		}
		if mark != nil && node.Seen != 0 {
			mw, mh := slotSize(n(f, "compSizeX", mark.CanvasWidth)), slotSize(n(f, "compSizeY", mark.CanvasHeight))
			for i := 0; i < textlayout.Clamp(node.Routes, 1, 8); i++ {
				opacity := n(f, "compPercent", 20)
				if node.Seen&(1<<i) != 0 {
					opacity = 100
				}
				render.PaintTexture(out, mark, render.Rect{Width: mw, Height: mh}, render.Point{
					X: r.X + n(f, "compPrintX", 60) + i*n(f, "compNextX", mw)*size/100,
					Y: r.Y + n(f, "compPrintY", 5) + i*n(f, "compNextY", 0)}, opacity)
			}
		}
	}
}

func (m *originalModal) chartMinimap(out *render.Surface, vw game.ChartScene, tick int) {
	n, v, f := textlayout.Number, textlayout.Value, m.f
	a := chartRect(vw.Page.MinimapArea)
	if bg := m.tex(vw.Page.MinimapAsset); bg != nil {
		render.PaintTexture(out, bg, fullTexture(bg), render.Point{X: int(vw.Page.MinimapBase.X), Y: int(vw.Page.MinimapBase.Y)}, 100)
	}
	if a.Empty() {
		return
	}
	w, h := slotSize(n(f, "miniMapButtonSizeX", 12)), slotSize(n(f, "miniMapButtonSizeY", 3))
	if dots := m.tex(v(f, "filenameMiniMapButton", "ta_chart_minimap01")); dots != nil {
		for _, node := range vw.Nodes {
			state := 0
			mask := (1 << textlayout.Clamp(node.Routes, 1, 8)) - 1
			if node.Seen&mask == mask {
				state = 1
			}
			if node.Current {
				state = 2
			}
			if node.Access == rt.ChartAccessForward {
				if (tick+1)/max(1, n(f, "miniButtonTime", 10))%2 == 0 {
					continue
				}
				state = 3
			}
			x := a.X + int(node.Center.X)*a.Width/max(1, int(vw.Setup.SlotArea.W)) - w/2
			y := a.Y + int(node.Center.Y)*a.Height/max(1, int(vw.Page.Extent)) - h/2
			render.PaintTexture(out, dots, render.Rect{X: state * w, Width: w, Height: h}, render.Point{X: x, Y: y}, 100)
		}
	}
	if win := m.tex(v(f, "filenameMiniMapWindow", "ta_chart_minimap03")); win != nil {
		length := min(a.Height, max(1, a.Height*out.Height/max(1, int(vw.Page.Extent))))
		y := a.Y + (int(vw.Visit.ScrollY)-vw.ScrollMin)*(a.Height-length)/max(1, vw.ScrollMax-vw.ScrollMin)
		up, down := max(0, n(f, "miniMapWindowUpSize", 15)), max(0, n(f, "miniMapWindowDownSize", 15))
		width := min(win.CanvasWidth, slotSize(n(f, "miniMapWindowSizeX", win.CanvasWidth)))
		x := a.X + n(f, "miniMapWindowPrintX", (a.Width-width)/2)
		y += n(f, "miniMapWindowPrintY", -up)
		middle := win.CanvasHeight - up - down
		opacity := chartPulse(tick+1, n(f, "miniWindowTime", 30), n(f, "miniWindowPercent1", 30), n(f, "miniWindowPercent2", 90))
		if middle > 0 {
			for _, piece := range [...][4]int{{0, y - up, up, up}, {up, y, middle, length}, {up + middle, y + length, down, down}} {
				render.PaintTextureRect(out, win, render.Rect{Y: piece[0], Width: width, Height: piece[2]},
					render.Rect{X: x, Y: piece[1], Width: width, Height: piece[3]}, opacity)
			}
		}
	}
}

// Limit work to the visible portion of a long chart road.
func paintModalLine(out *render.Surface, a, b render.Point, width int, color [3]int, opacity int) {
	dx, dy := float64(b.X-a.X), float64(b.Y-a.Y)
	length := math.Max(math.Abs(dx), math.Abs(dy))
	if length == 0 {
		render.PaintRectangle(out, render.Rect{X: a.X, Y: a.Y, Width: width, Height: width}, color, opacity)
		return
	}
	lo, hi := 0.0, 1.0
	for _, axis := range [...][4]float64{{float64(a.X), dx, float64(-width), float64(out.Width)},
		{float64(a.Y), dy, float64(-width), float64(out.Height)}} {
		if axis[1] == 0 {
			if axis[0] < axis[2] || axis[0] > axis[3] {
				return
			}
			continue
		}
		from, to := (axis[2]-axis[0])/axis[1], (axis[3]-axis[0])/axis[1]
		lo, hi = math.Max(lo, math.Min(from, to)), math.Min(hi, math.Max(from, to))
	}
	if hi < lo {
		return
	}
	steps := max(1, int(math.Ceil((hi-lo)*length)))
	opacity = textlayout.Clamp(opacity, 0, 100)
	for i := range color {
		color[i] = textlayout.Clamp(color[i], 0, 255) * opacity
	}
	for i := 0; i <= steps; i++ {
		t := lo + (hi-lo)*float64(i)/float64(steps)
		x, y := a.X+int(math.Round(t*dx)), a.Y+int(math.Round(t*dy))
		left, top := x-width/2, y-width/2
		for row := max(0, top); row < min(out.Height, top+width); row++ {
			pixels := out.RGB[row*out.Width*3:]
			for col := max(0, left); col < min(out.Width, left+width); col++ {
				for c := range color {
					at := col*3 + c
					pixels[at] = byte((int(pixels[at])*(100-opacity) + color[c]) / 100)
				}
			}
		}
	}
}
