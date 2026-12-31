package session

import (
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

type statusData struct {
	values  map[string]string
	options map[int]game.ScriptModalRow
}

func readStatusData(rows []game.ScriptModalRow) statusData {
	out := statusData{values: make(map[string]string), options: make(map[int]game.ScriptModalRow)}
	for _, row := range rows {
		if row.Label != "" {
			out.values[strings.ToLower(row.Label)] = row.Detail
		} else {
			out.options[row.ID] = row
		}
	}
	return out
}

func (d statusData) value(key string, fallback int) int {
	return nativeInteger(d.values[strings.ToLower(key)], fallback)
}

func (d statusData) replacement(kind, index int) string {
	prefix := ""
	if kind == 2 {
		prefix = "local"
	} else if kind == 3 {
		prefix = "system"
	}
	if prefix != "" && index >= 0 {
		return d.values[prefix+strconv.Itoa(index)]
	}
	return ""
}

func nativeInteger(value string, fallback int) int {
	number, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return number
}

func statusCount(f map[string]string, key string, fallback int) int {
	return textlayout.Clamp(textlayout.Number(f, key, fallback), 0, 256)
}

func (m *originalModal) status(state game.ScriptModal) {
	m.renderStatus(state, false)
}

func (m *originalModal) renderStatus(state game.ScriptModal, independent bool) {
	f, n := m.f, textlayout.Number
	d := readStatusData(state.Rows)
	party := state.Mode == rt.ModePrintParty
	legacy := party && n(f, "oldVersion", 0) != 0
	faces := m.s.uiFields("faceStatusList")
	count := statusCount(f, "setNumber", flag(!party))
	preset := max(1, state.Group+1)
	base := func(position int) render.Point {
		key, slot := strconv.Itoa(preset), panelIndex(position)
		if party {
			tag := "set" + key + "_" + slot
			return render.Point{X: n(f, tag+"PrintX", 100*(preset-1)), Y: n(f, tag+"PrintY", 100*position)}
		}
		return render.Point{X: n(f, "setPlaceSetX"+key+"_"+slot, n(f, "setPlaceX"+slot, 100*position)),
			Y: n(f, "setPlaceSetY"+key+"_"+slot, n(f, "setPlaceY"+slot, 0))}
	}
	position := func(id int) int {
		order := nativeInteger(d.options[id].Detail, id)
		return textlayout.Clamp(int(math.Abs(float64(order)))-1, 0, max(0, count-1))
	}
	extraBase := func(id int) render.Point {
		tag := "set" + strconv.Itoa(preset) + "_etc" + strconv.Itoa(id)
		return render.Point{X: n(f, tag+"PrintX", 50+100*(preset-1)), Y: n(f, tag+"PrintY", 50+100*(id-1))}
	}
	switch {
	case legacy:
		m.legacyParty(d)
	case party:
		m.partyMembers(d, faces, count, func(id int) render.Point { return base(position(id)) }, extraBase, independent)
	default:
		var graphs []statusGraph
		for id := 1; id <= count; id++ {
			if independent && nativeInteger(d.options[id].Detail, id) <= 0 {
				continue
			}
			graphs = append(graphs, m.statusGraph(d, base(position(id)), "set"+strconv.Itoa(id)))
		}
		m.p.custom = func(out *render.Surface) {
			m.paintParts(out)
			fraction := 100
			if !independent {
				fraction = textlayout.Clamp(m.s.engine.State().Modal.Selection, 0, 100)
			}
			for _, g := range graphs {
				g.paint(out, fraction)
			}
		}
		p := m.p
		period := max(1, m.s.frameMSLocked())
		last := p.age / period
		p.animate = state.Selection < 100
		p.tick = func() {
			at := p.age / period
			if at > last && p.animate {
				m.s.engine.AdvanceModal(m.s.engine.State().Modal.Request, at-last)
				p.animate = m.s.engine.State().Modal.Selection < 100
			}
			last = at
		}
	}
	if independent {
		m.p.tick = nil
		return
	}
	check := func(tag, label string, r render.Rect, row game.ScriptModalRow) {
		off := m.button(f, tag+"1", label, r, func() { m.act(game.ModalChoose, row.ID) })
		if row.Flags&game.ModalRowSelected != 0 {
			on := m.button(f, tag+"2", label, off.bounds, func() { m.act(game.ModalChoose, row.ID) })
			off = m.s.inheritPanelArt(f, tag+"2", off, on, false)
		}
		m.p.controls = append(m.p.controls, off)
	}
	for id := 1; id <= count; id++ {
		row := d.options[id]
		if row.Flags&game.ModalRowEnabled == 0 {
			continue
		}
		pos := position(id)
		at := base(pos)
		key := strconv.Itoa(id)
		check("onOff"+key+"Button", "显示 "+key, render.Rect{X: at.X + n(f, "checkPrintDeltaX", 100), Y: at.Y + n(f, "checkPrintDeltaY", 0), Width: 30, Height: 26}, row)
		if pos > 0 {
			m.p.controls = append(m.p.controls, m.button(f, "up"+key, "上移", render.Rect{X: at.X + n(f, "upPrintDeltaX", 150),
				Y: at.Y + n(f, "upPrintDeltaY", 0), Width: 38, Height: 28}, func() { m.act(game.ModalPage, -id) }))
		}
		if pos+1 < count {
			m.p.controls = append(m.p.controls, m.button(f, "down"+key, "下移", render.Rect{X: at.X + n(f, "downPrintDeltaX", 150),
				Y: at.Y + n(f, "downPrintDeltaY", 50), Width: 38, Height: 28}, func() { m.act(game.ModalPage, id) }))
		}
	}
	if n(f, "useRadio", 0) != 0 {
		m.tabs("radio", statusCount(f, "setPlaceSetNumber", 1), state.Group, nil, func(i int) { m.act(game.ModalGroup, i) }, nil)
	}
	if party && !legacy {
		for id := 1; id <= 1+statusCount(faces, "textNumber", 0)+statusCount(faces, "suujiNumber", 0)+statusCount(faces, "barNumber", 0); id++ {
			row := d.options[-id]
			if row.Flags&game.ModalRowEnabled != 0 {
				check("paramOff"+strconv.Itoa(id)+"Button", "显示参数", render.Rect{Width: 30, Height: 26}, row)
			}
		}
		for id := 1; id <= statusCount(faces, "etcNumber", 0); id++ {
			if row := d.options[-1000-id]; row.Flags&game.ModalRowEnabled != 0 {
				at := extraBase(id)
				check("etc"+strconv.Itoa(id)+"OnOffButton", "显示附加参数",
					render.Rect{X: at.X + 100, Y: at.Y + n(f, "etcPrintDeltaY", 0), Width: 30, Height: 26}, row)
			}
		}
	}
	m.navigation(state, false)
}

func (m *originalModal) legacyParty(d statusData) {
	f, n, v := m.f, textlayout.Number, textlayout.Value
	type field struct {
		x, y, kind, font int
		color            uint32
		key              string
	}
	var fields []field
	kind, font, color := 3, 24, uint32(0xffffffff)
	for i := 0; i <= statusCount(f, "statusNumber", 1); i++ {
		key := "status" + strconv.Itoa(i)
		if i == 1 {
			kind = 1
		}
		kind = n(f, key+"Type", kind)
		font = textlayout.Clamp(n(f, key+"FontSize", font), 1, 256)
		color = textlayout.ConfigColor(f, key+"FontColor", color)
		fields = append(fields, field{n(f, key+"PrintX", 0), n(f, key+"PrintY", 0), kind, font, color, key})
	}
	x, y := 0, 0
	for i := 1; i <= statusCount(f, "printNumber", 1); i++ {
		slot := strconv.Itoa(i)
		x, y = n(f, "party"+slot+"PrintX", x), n(f, "party"+slot+"PrintY", y)
		member := d.value("print"+slot+"Var", i)
		if member > 0 && member <= statusCount(f, "partyNumber", 1) {
			prefix := "party" + strconv.Itoa(member)
			m.picture(v(f, "filenamePlate", ""), x, y)
			m.picture(v(f, prefix+"Filename", ""), x+fields[0].x, y+fields[0].y)
			for j, part := range fields[1:] {
				key := prefix + "_" + panelIndex(j)
				switch part.kind {
				case 1:
					m.number(f, part.key, d.value(key+"Var", -1), x+part.x, y+part.y)
				case 2, 3:
					m.text(d.replacement(part.kind, n(f, key+"TextNumber", -1)), x+part.x, y+part.y, part.font, part.color)
				}
			}
		}
		x += n(f, "partyAreaNextX", 0)
		y += n(f, "partyAreaNextY", n(f, "partyAreaSizeY", 150))
	}
	last := fields[len(fields)-1]
	x, y = last.x, last.y
	for i := 1; i <= statusCount(f, "etcNumber", 0); i++ {
		key := "etc" + strconv.Itoa(i)
		x, y = n(f, key+"PrintX", x), n(f, key+"PrintY", y)
		m.number(f, key, d.value(key+"Var", 0), x, y)
	}
}

func (m *originalModal) partyMembers(d statusData, f map[string]string, count int, base, extra func(int) render.Point, independent bool) {
	n, v := textlayout.Number, textlayout.Value
	if d.value("statusPrintVarName", 0) == 0 {
		return
	}
	members := statusCount(f, "charaNumber", 1)
	visible := func(id int) bool { return !independent || nativeInteger(d.options[-id].Detail, 0) <= 0 }
	textCount, digitCount := statusCount(f, "textNumber", 0), statusCount(f, "suujiNumber", 0)
	for slot := 1; slot <= min(count, members); slot++ {
		if independent && nativeInteger(d.options[slot].Detail, slot) <= 0 {
			continue
		}
		at := base(slot)
		m.picture(v(f, "plateFilename", ""), at.X, at.Y)
		id := d.value("status"+strconv.Itoa(slot)+"PlayerVarName", 0)
		if id < 1 || id > members {
			continue
		}
		member := strconv.Itoa(id)
		key := "face" + member + "_1"
		tex := m.tex(v(f, "filename"+key, "ta_anime"))
		if tex != nil && visible(1) {
			w, h := slotSize(n(f, key+"SizeX", 16)), slotSize(n(f, key+"SizeY", 16))
			a := titleArt{kind: n(f, key+"Type", 1), count: textlayout.Clamp(n(f, key+"Pattern", 1), 1, 256), speed: max(1, n(f, key+"Speed", 1))}
			m.parts = append(m.parts, modalSprite{texture: tex, animation: a, horizontal: true,
				box: render.Rect{X: at.X + n(f, "facePrintX", 0), Y: at.Y + n(f, "facePrintY", 0), Width: w, Height: h}})
			m.p.animate = m.p.animate || a.count > 1
		}
		for i := 1; i <= textCount; i++ {
			if !visible(1 + i) {
				continue
			}
			tag := "text" + strconv.Itoa(i)
			index := d.value(tag+"_"+member+"VarName", 0)
			label := d.replacement(n(f, tag+"Type", 0), index)
			if label == "" && index >= 0 && index <= statusCount(f, tag+"MessageNumber", 1) {
				label = v(f, tag+"Message"+member+"_"+strconv.Itoa(max(1, index)), "")
			}
			m.text(label, at.X+n(f, tag+"PrintX", 0), at.Y+n(f, tag+"PrintY", 0),
				textlayout.Clamp(n(f, tag+"FontSize", 16), 1, 256), textlayout.ConfigColor(f, tag+"Color", 0xffffffff))
		}
		for i := 1; i <= digitCount; i++ {
			if !visible(1 + textCount + i) {
				continue
			}
			tag := "suuji" + strconv.Itoa(i)
			value := d.value("data"+strconv.Itoa(i)+"_"+member+"VarName", 0)
			m.number(f, tag, value, at.X+n(f, tag+"PrintX", 0), at.Y+n(f, tag+"PrintY", 0))
		}
		for i := 1; i <= statusCount(f, "barNumber", 0); i++ {
			if !visible(1 + textCount + digitCount + i) {
				continue
			}
			tag := "bar" + strconv.Itoa(i)
			x, y := at.X+n(f, tag+"BasePrintX", 0), at.Y+n(f, tag+"BasePrintY", 0)
			m.picture(v(f, tag+"BaseFilename", ""), x, y)
			w := modalExtent(n(f, tag+"SizeX", 50), d.value(tag+"_"+member+"VarName", 0), d.value(tag+"_"+member+"MaxVarName", 100), 100)
			h := slotSize(n(f, tag+"SizeY", 10))
			m.crop(v(f, tag+"Filename", ""), render.Rect{Width: w, Height: h}, render.Rect{X: x + n(f, tag+"PrintX", 2), Y: y + n(f, tag+"PrintY", 2), Width: w, Height: h})
		}
	}
	dx, dy := 0, 0
	for i := 1; i <= statusCount(f, "etcNumber", 0); i++ {
		tag := "etc" + strconv.Itoa(i)
		at := extra(i)
		dx, dy = n(f, tag+"PrintX", dx), n(f, tag+"PrintY", dy)
		if independent && nativeInteger(d.options[-1000-i].Detail, 0) != 0 {
			continue
		}
		m.picture(v(f, tag+"PlateFilename", ""), at.X, at.Y)
		m.number(f, tag+"suuji", d.value(tag+"VarName", 0), at.X+dx, at.Y+dy)
	}
}

type statusGraph struct {
	values           []statusValue
	style, lineWidth int
	sum, useImages   bool
}

type statusValue struct {
	box           render.Rect
	data, maximum int
	color         [3]int
	alpha         int
	image         *render.Texture
}

func (m *originalModal) statusGraph(d statusData, origin render.Point, key string) statusGraph {
	n, v, f := textlayout.Number, textlayout.Value, m.f
	g := statusGraph{style: n(f, key+"GraphType", 1), lineWidth: textlayout.Clamp(n(f, key+"LineSize", 3), 0, 64),
		sum: n(f, key+"PerFlag", 0) != 0, useImages: n(f, key+"PicFlag", 0) != 0}
	x, y, w, h, maximum := 0, 0, 64, 64, 100
	color, alpha, name := [3]int{255, 255, 255}, 100, ""
	for i := 0; i < statusCount(f, key+"GraphNumber", 1); i++ {
		tag := key + "_" + panelIndex(i)
		x, y = n(f, tag+"PrintX", x), n(f, tag+"PrintY", y)
		w, h = textlayout.Clamp(n(f, tag+"SizeX", w), 0, 4096), textlayout.Clamp(n(f, tag+"SizeY", h), 0, 4096)
		maximum = n(f, tag+"Max", maximum)
		for c, ch := range [...]string{"R", "G", "B"} {
			color[c] = n(f, tag+"Color"+ch, color[c])
		}
		alpha = textlayout.Clamp(n(f, tag+"ColorA", alpha), 0, 100)
		name = v(f, tag+"Filename", name)
		part := statusValue{box: render.Rect{X: origin.X + x, Y: origin.Y + y, Width: w, Height: h}, data: d.value(tag+"VarName", 0),
			maximum: maximum, color: color, alpha: alpha}
		if g.useImages {
			part.image = m.tex(name)
		}
		g.values = append(g.values, part)
		x += n(f, key+"NextX", 0)
		y += n(f, key+"NextY", 0)
	}
	return g
}

func modalExtent(extent, value, maximum, percent int) int {
	if maximum <= 0 || value <= 0 {
		return 0
	}
	return int(int64(extent) * int64(min(value, maximum)) * int64(percent) / (int64(maximum) * 100))
}

func (g statusGraph) paint(out *render.Surface, percent int) {
	if len(g.values) == 0 {
		return
	}
	switch g.style {
	case 1, 2:
		for _, part := range g.values {
			dst, src := part.box, render.Rect{Width: part.box.Width, Height: part.box.Height}
			if g.style == 1 {
				dst.Width = modalExtent(dst.Width, part.data, part.maximum, percent)
				src.Width = dst.Width
			} else {
				dst.Height = modalExtent(dst.Height, part.data, part.maximum, percent)
				src.Y, src.Height = part.box.Height-dst.Height, dst.Height
				dst.Y += 1 - dst.Height
			}
			if g.useImages {
				if part.image != nil {
					render.PaintTextureRect(out, part.image, src, dst, 100)
				}
			} else {
				render.PaintRectangle(out, dst, part.color, part.alpha)
			}
		}
	case 3:
		total := int64(g.values[0].maximum)
		if g.sum {
			total = 0
			for _, part := range g.values {
				total += int64(part.data)
			}
		}
		if total <= 0 {
			return
		}
		start := int64(0)
		at := g.values[0].box
		for _, part := range g.values {
			end := start + int64(part.data)
			if start < total && end > max(0, start) {
				radius := part.box.Height/2 - 1
				center := render.Point{X: at.X + part.box.Width/2, Y: at.Y + part.box.Height/2}
				from, to := float64(max(0, start))/float64(total), float64(min(total, end))/float64(total)
				paintGraphShape(out, part, at.X, at.Y, render.Rect{X: center.X - radius, Y: center.Y - radius, Width: 2*radius + 1, Height: 2*radius + 1},
					g.useImages, func(x, y int) bool {
						dx, dy := x-center.X, y-center.Y
						angle := math.Atan2(float64(dx), float64(-dy)) / (2 * math.Pi)
						if angle < 0 {
							angle++
						}
						return dx*dx+dy*dy <= radius*radius && angle >= from && angle <= to
					})
			}
			start = end
		}
	case 4:
		point := func(part statusValue) render.Point {
			return render.Point{X: part.box.X, Y: part.box.Y - modalExtent(part.box.Height, part.data, part.maximum, 100)}
		}
		for i, part := range g.values {
			at := point(part)
			if i+1 < len(g.values) && g.lineWidth > 0 {
				paintModalLine(out, at, point(g.values[i+1]), g.lineWidth, part.color, 100)
			}
			if part.image != nil {
				render.PaintTexture(out, part.image, fullTexture(part.image), render.Point{X: at.X - part.image.CanvasWidth/2, Y: at.Y - part.image.CanvasHeight/2}, 100)
			}
		}
	case 5:
		if len(g.values) < 3 {
			return
		}
		at := g.values[0].box
		angle := 2 * math.Pi / float64(len(g.values))
		for i, part := range g.values {
			r := max(0, part.box.Width/2-1)
			a := float64(i)*angle - math.Pi/2
			center := render.Point{X: at.X + part.box.Width/2, Y: at.Y + part.box.Height/2}
			point := func(value int, theta float64) render.Point {
				size := float64(modalExtent(r, value, part.maximum, 100))
				return render.Point{X: center.X + int(size*math.Cos(theta)), Y: center.Y + int(size*math.Sin(theta))}
			}
			b, c := point(part.data, a), point(g.values[(i+1)%len(g.values)].data, a+angle)
			left, top := min(center.X, b.X, c.X), min(center.Y, b.Y, c.Y)
			right, bottom := max(center.X, b.X, c.X), max(center.Y, b.Y, c.Y)
			paintGraphShape(out, part, at.X, at.Y, render.Rect{X: left, Y: top, Width: right - left + 1, Height: bottom - top + 1},
				g.useImages, func(x, y int) bool {
					side := func(u, v render.Point) int { return (v.X-u.X)*(y-u.Y) - (v.Y-u.Y)*(x-u.X) }
					ab, bc, ca := side(center, b), side(b, c), side(c, center)
					return min(ab, bc, ca) >= 0 || max(ab, bc, ca) <= 0
				})
		}
	}
}

// Fill contiguous ranges so textured pie and radar sectors retain the same
// atlas origin throughout their mask rather than stretching each sector.
func paintGraphShape(out *render.Surface, part statusValue, x, y int, bounds render.Rect, texture bool, inside func(int, int) bool) {
	right := min(out.Width, bounds.X+bounds.Width)
	for py := max(0, bounds.Y); py < min(out.Height, bounds.Y+bounds.Height); py++ {
		start := -1
		for px := max(0, bounds.X); px <= right; px++ {
			if px < right && inside(px, py) {
				if start < 0 {
					start = px
				}
				continue
			}
			if start >= 0 {
				dest := render.Rect{X: start, Y: py, Width: px - start, Height: 1}
				if texture {
					if part.image != nil {
						render.PaintTextureRect(out, part.image, render.Rect{X: start - x, Y: py - y, Width: dest.Width, Height: 1}, dest, 100)
					}
				} else {
					render.PaintRectangle(out, dest, part.color, part.alpha)
				}
				start = -1
			}
		}
	}
}
