package session

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/game/minigame"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type miniEntry struct {
	index   int
	kind    int
	control panelControl
	area    bool
}
type miniState struct {
	board                          *minigame.Board
	config                         map[string]string
	random                         *rand.Rand
	panel                          *gamePanel
	first, second, atlas, congrats *render.Texture
	instructions                   []*render.Texture
	index, page, from              int
	cells                          []render.Rect
	cardW, cardH                   int
	stock, waste                   render.Rect
	hint                           render.Rect
	cursor, congra, velocity       render.Point
	painted, paintFront, paintBack render.Surface
	brush                          [64 * 64]byte
	remainder                      uint32
	holding, skipRelease, outcome  bool
}

func (s *Session) miniEntries(parent map[string]string, mode string) []miniEntry {
	n, v := textlayout.Number, textlayout.Value
	if n(parent, "miniGameFlag", 0) == 0 {
		return nil
	}
	f := s.uiFields("minigame")
	count := textlayout.Clamp(n(f, "addMiniGame", 0), 0, 64)
	checks := textlayout.Clamp(n(f, "miniGameCheckNumber", count), 0, count)
	buttons := n(f, "areaButtonMode", 0) != 0
	caller := "omake"
	area := render.Rect{Width: 16, Height: 16}
	button := render.Rect{Width: 16, Height: 16}
	art := ""
	var out []miniEntry
	for i := 0; i < checks; i++ {
		number := panelIndex(i)
		caller = v(f, "miniGameCheckMode"+number, caller)
		area.X, area.Y = n(f, "miniGameCheckX"+number, area.X), n(f, "miniGameCheckY"+number, area.Y)
		area.Width, area.Height = textlayout.Clamp(n(f, "miniGameCheckSizeX"+number, area.Width), 1, 4096), textlayout.Clamp(n(f, "miniGameCheckSizeY"+number, area.Height), 1, 4096)
		tag := "miniGameButton" + number
		control := s.panelButton(f, tag, "小游戏 "+number, button, nil)
		art = v(f, tag+"FileName", art)
		if control.art == nil && art != "" {
			control.art = s.engine.UITexture(art)
		}
		button = control.bounds
		if !buttons {
			control = panelControl{bounds: area}
		}
		entryMode := 4
		if mode == "omake" {
			entryMode = 15
		}
		kind := n(f, "miniGame"+number, 0)
		variable := v(f, "checkVarName"+number, "")
		if kind >= minigame.Puzzle && kind <= minigame.Kushi &&
			(strings.EqualFold(caller, mode) || caller == strconv.Itoa(entryMode)) &&
			(variable == "" || s.engine.NamedVariable(variable, true, -1) != 0) {
			out = append(out, miniEntry{index: i, kind: kind, control: control, area: !buttons})
		}
		area.X += area.Width
		button.X += button.Width
	}
	return out
}

func (s *Session) appendMiniEntries(p *gamePanel, mode string) {
	for _, entry := range s.miniEntries(p.config, mode) {
		c := entry.control
		c.action = func(int, int) { s.openMiniGame(entry.index, entry.kind, mode) }
		p.controls = append(p.controls, c)
	}
}

func (s *Session) openMiniGame(index, kind int, caller string) {
	f := s.uiFields("minigame")
	n, v := textlayout.Number, textlayout.Value
	prefix := "trump"
	w, h := 96, 144
	if kind >= minigame.Nikaku {
		prefix = "mahjong"
		w, h = 16, 16
	}
	w, h = textlayout.Clamp(n(f, prefix+"PicSizeX", w), 1, 512), textlayout.Clamp(n(f, prefix+"PicSizeY", h), 1, 512)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	p := s.newPanel(rt.ModeMinigame, f, "")
	m := &miniState{config: f, random: rng, index: index, from: -1, panel: p, cardW: w, cardH: h,
		board: minigame.New(kind, rng, w, h), atlas: s.engine.UITexture(v(f, prefix+"PicFileName", "")),
		congrats: s.engine.UITexture(v(f, "congraFileName", "ta_congra"))}
	if s.gallery == nil {
		s.gallery = s.loadGallery()
	}
	g := s.gallery
	g.keys = s.engine.Runtime().SnapshotGallery()
	var names []string
	for group, album := range g.albums {
		for i := range album {
			for _, variant := range g.cgUnlocked(group, i) {
				if variant.difference && n(f, "sabunOkFlag", 0) == 0 || strings.HasPrefix(strings.ToLower(variant.name), "ta") {
					continue
				}
				name := variant.name
				if len(name) >= 2 && !strings.ContainsAny(name, "/\\") {
					name = name[:2] + "/" + name
				}
				names = append(names, name)
			}
		}
	}
	rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	firstName := ""
	for _, name := range names {
		if name == firstName {
			continue
		}
		img := s.engine.Artwork(name)
		if img == nil {
			continue
		}
		if m.first == nil {
			m.first = img
			firstName = name
		} else {
			m.second = img
			break
		}
	}
	if m.first == nil {
		m.first = s.engine.UITexture(v(f, "noCGFileName", "nnnlogo"))
	}
	if m.second == nil {
		m.second = s.engine.UITexture(v(f, "filenameBG2", ""))
	}
	for i := 0; i < textlayout.Clamp(n(f, "miniGameDescNumber"+panelIndex(index), 0), 0, 16); i++ {
		if img := s.engine.UITexture(v(f, "miniGameDescFileName"+panelIndex(index)+"_"+panelIndex(i), "bg_desc")); img != nil {
			m.instructions = append(m.instructions, img)
		}
	}
	m.layout(s.info.Width, s.info.Height)
	p.custom = m.paint
	p.input = func(op uint32, x, y int) bool { s.miniPointer(m, op, x, y); return true }
	p.back = func() {
		s.mini = nil
		if caller == "omake" {
			s.showGallery(rt.ModeOmake, 0, 0, 0)
		} else {
			s.closePanel()
			if s.title != nil {
				s.configureTitleBackground()
			}
		}
	}
	s.mini = m
	s.openPanel(p)
	s.miniControls(m)
	if track := n(f, "bgmNumber", 1); track > 0 && s.audio != nil {
		if path, ok := s.audio.bgmPath(track); ok {
			s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: audioKzBGM, Path: path, Loop: n(f, "bgmLoop", 0) == 0, Volume: gain(int32(n(f, "bgmVolume", 0)))})
		}
	}
}

func (s *Session) miniControls(m *miniState) {
	p := m.panel
	p.controls = p.controls[:0]
	if m.page < len(m.instructions) {
		return
	}
	n := textlayout.Number
	w, h := n(m.config, "exitSizeX", 128), n(m.config, "exitSizeY", 48)
	c := s.panelButton(m.config, "exit", "返回", render.Rect{X: s.info.Width - w - 12, Y: s.info.Height - h - 12, Width: w, Height: h}, s.panelBack)
	suffix := panelIndex(m.index)
	c.bounds.X = n(m.config, "exitPrintX"+suffix, c.bounds.X)
	c.bounds.Y = n(m.config, "exitPrintY"+suffix, c.bounds.Y)
	p.controls = append(p.controls, c)
	if m.board.GameOver {
		p.controls = append(p.controls, s.panelButton(nil, "retry", "重试", render.Rect{X: 12, Y: s.info.Height - 55, Width: 110, Height: 42}, func() {
			m.board = minigame.New(m.board.Type, m.random, m.cardW, m.cardH)
			m.outcome = false
			m.remainder = 0
			s.miniControls(m)
			p.revision++
		}))
	}
}

func (m *miniState) layout(width, height int) {
	b := m.board
	m.cells = make([]render.Rect, len(b.Cells))
	put := func(i, x, y, w, h int) { m.cells[i] = render.Rect{X: x, Y: y, Width: w, Height: h} }
	if b.Type == minigame.Puzzle {
		w, h := width/8, height/8
		for i := 0; i < 9; i++ {
			put(i, (i%3*4+3)*w/2, (i/3*4+3)*h/2, w, h)
		}
		for i := 0; i < 12; i++ {
			y := h / 4
			if i >= 6 {
				y = 27 * h / 4
			}
			put(i+9, (i%6+1)*w, y, w, h)
		}
		for i := 0; i < 6; i++ {
			x := w / 4
			if i >= 3 {
				x = 27 * w / 4
			}
			put(i+21, x, (i%3*4+3)*h/2, w, h)
		}
		return
	}
	if b.Type <= minigame.Slide {
		for i := range m.cells {
			x, y := i%b.Columns, i/b.Columns
			put(i, x*width/b.Columns, y*height/b.Rows, (x+1)*width/b.Columns-x*width/b.Columns, (y+1)*height/b.Rows-y*height/b.Rows)
		}
		return
	}
	cw, ch := m.cardW, m.cardH
	field := func(key string, fallback int) int {
		return textlayout.Number(m.config, "miniGame"+panelIndex(m.index)+key, fallback)
	}
	r := func(x, y int) render.Rect { return render.Rect{X: x, Y: y, Width: cw, Height: ch} }
	if b.Type == minigame.Pyramid {
		gap := textlayout.Clamp((width-cw*7)/7, 0, cw*3/4)
		dx, dy := field("nextX", cw-(cw-gap)/2), field("nextY", (height-16-ch)/6)
		x, y := field("startX", width/2-cw/2-6*dx), field("startY", 8)
		m.stock, m.waste = r(x, y), r(x+2*dx, y)
		for row := 0; row < b.Rows; row++ {
			for col := 0; col <= row; col++ {
				m.cells[row*b.Columns+col] = r(x+dx*(2*col+6-row), y+row*dy)
			}
		}
		return
	}
	x, y, dx, dy := cw, ch, cw, ch
	switch b.Type {
	case minigame.Monte:
		dx, dy = field("nextX", 100), field("nextY", 150)
		x, y = field("startX", 4), field("startY", 2)
		m.stock = r(x+7*dx, y)
	case minigame.Golf:
		gap := (width - cw*7) / 7
		dx, dy = cw+gap, (height-ch-16)/6
		x, y = gap/2, 8
		m.stock, m.waste = r(x+dx*4, y+dy*4+ch+8), r(x+dx*3, y+dy*4+ch+8)
	default:
		x, y = field("startX", 0)+cw, field("startY", 0)+ch
		m.hint = r(cw, height-ch-16)
	}
	for i := range m.cells {
		m.cells[i] = r(x+i%b.Columns*dx, y+i/b.Columns*dy)
	}
}

func hitRect(r render.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x-r.X < r.Width && y-r.Y < r.Height
}
func (m *miniState) cellAt(x, y int) int {
	for i := len(m.cells) - 1; i >= 0; i-- {
		if hitRect(m.cells[i], x, y) && (m.board.Type <= minigame.Slide || m.board.Exposed(i)) {
			return i
		}
	}
	return minigame.None
}
func (s *Session) miniPointer(m *miniState, op uint32, x, y int) {
	b := m.board
	if op == pointerTap {
		s.miniPointer(m, pointerPress, x, y)
		s.miniPointer(m, pointerRelease, x, y)
		return
	}
	m.cursor = render.Point{X: x, Y: y}
	switch op {
	case pointerPress:
		m.holding = true
		m.skipRelease = b.DismissHint() || m.page >= len(m.instructions) && b.PressAnimation()
		m.from = m.cellAt(x, y)
		if !m.skipRelease && b.Type == minigame.Paint && m.page >= len(m.instructions) {
			m.stroke(x, y, s.info.Width, s.info.Height, false)
		}
	case pointerMove, pointerDrag:
		if m.holding && !m.skipRelease && b.Type == minigame.Paint && m.page >= len(m.instructions) {
			m.stroke(x, y, s.info.Width, s.info.Height, false)
		}
	case pointerRelease:
		if !m.holding {
			return
		}
		m.holding = false
		if m.skipRelease {
			m.skipRelease = false
			break
		}
		switch {
		case m.page < len(m.instructions):
			m.page++
			s.miniControls(m)
		case hitRect(m.stock, x, y):
			b.DrawStock()
		case hitRect(m.waste, x, y):
			b.Choose(minigame.Waste)
		case b.Type >= minigame.Nikaku && x >= m.hint.X && x < m.hint.X+m.cardW*b.Hints && y >= m.hint.Y && y < m.hint.Y+m.cardH:
			b.ShowHint()
		default:
			target := m.cellAt(x, y)
			if b.Type == minigame.Puzzle && m.from >= 0 && target >= 0 && target != m.from && b.Held < 0 {
				b.Choose(m.from)
			}
			b.Choose(target)
		}
	}
	s.miniResult(m)
	m.panel.revision++
}
func (s *Session) tickMiniGame(elapsed uint32) {
	m := s.mini
	if m == nil || m.page < len(m.instructions) || m.panel.fade.duration != 0 {
		return
	}
	period := max(1, s.frameMSLocked())
	b := m.board
	if !b.AnimationRunning() && !(b.Cleared && m.congrats != nil) {
		m.remainder = 0
		return
	}
	m.remainder += elapsed
	ticks := min(m.remainder/period, 8)
	m.remainder %= period
	for range ticks {
		b.Tick()
		if b.Cleared && m.congrats != nil {
			m.congra.X += m.velocity.X
			m.velocity.Y += 2
			m.congra.Y += m.velocity.Y
			maxX, maxY := max(0, s.info.Width-m.congrats.CanvasWidth), max(0, s.info.Height-m.congrats.CanvasHeight)
			if m.congra.X < 0 || m.congra.X > maxX {
				m.congra.X = textlayout.Clamp(m.congra.X, 0, maxX)
				m.velocity.X = -m.velocity.X
			}
			if m.congra.Y > maxY {
				m.congra.Y = maxY
				m.velocity.Y = -max(20, m.velocity.Y*8/10)
			}
		}
	}
	if ticks != 0 {
		m.panel.revision++
		s.miniResult(m)
	}
}
func (s *Session) miniResult(m *miniState) {
	b := m.board
	sound := b.Sound
	b.Sound = ""
	if !m.outcome && (b.Cleared || b.GameOver) {
		m.outcome = true
		sound = "Gameover"
		if b.Cleared {
			sound = "Clear"
			m.congra = render.Point{X: s.info.Width / 2, Y: s.info.Height / 2}
			m.velocity.X = 4
			s.engine.CompleteMiniGame(m.index)
			s.persistRewards()
		}
		s.miniControls(m)
	}
	if sound != "" {
		s.controls.pendingSE = textlayout.Number(m.config, "miniGame"+sound+"Sound", 0)
	}
}

func (m *miniState) paint(out *render.Surface) {
	bounds := render.Rect{Width: out.Width, Height: out.Height}
	render.PaintRectangle(out, bounds, [3]int{0, 64, 128}, 100)
	if m.page < len(m.instructions) {
		tex := m.instructions[m.page]
		render.PaintTextureRect(out, tex, fullTexture(tex), bounds, 100)
		return
	}
	b := m.board
	bg := m.first
	if b.Type == minigame.Paint {
		bg = m.second
		if m.painted.Valid() {
			copy(out.RGB, m.painted.RGB)
			return
		}
	}
	if bg != nil {
		render.PaintTextureRect(out, bg, fullTexture(bg), bounds, 100)
	}
	switch {
	case b.Type <= minigame.Slide:
		m.paintPuzzle(out)
	case b.Cleared:
	case b.Type <= minigame.Golf:
		m.paintCards(out)
	default:
		m.paintTiles(out)
	}
	if b.Cleared && m.congrats != nil {
		render.PaintTexture(out, m.congrats, fullTexture(m.congrats), m.congra, 100)
	} else if b.GameOver {
		render.PaintRectangle(out, bounds, [3]int{0, 0, 0}, 38)
	}
}

func (m *miniState) backgroundPart(out *render.Surface, t *render.Texture, source, target render.Rect) {
	if t == nil {
		return
	}
	src := render.Rect{X: source.X * t.CanvasWidth / out.Width, Y: source.Y * t.CanvasHeight / out.Height,
		Width: max(1, source.Width*t.CanvasWidth/out.Width), Height: max(1, source.Height*t.CanvasHeight/out.Height)}
	render.PaintTextureRect(out, t, src, target, 100)
}
func (m *miniState) paintPuzzle(out *render.Surface) {
	b := m.board
	draw := func(value int, r render.Rect) {
		if value < 0 {
			render.PaintRectangle(out, r, [3]int{0, 0, 0}, 70)
			return
		}
		t := m.first
		src := r
		switch b.Type {
		case minigame.Cross:
			if value != 0 {
				t = m.second
				if t == nil {
					render.PaintRectangle(out, r, [3]int{20, 82, 128}, 63)
				}
			}
		case minigame.Puzzle:
			if value >= 9 {
				t = m.second
			}
			src = m.cells[value%9]
		default:
			if value < len(m.cells) {
				src = m.cells[value]
			}
		}
		m.backgroundPart(out, t, src, r)
	}
	for i, value := range b.Cells {
		r := m.cells[i]
		draw(value, r)
		if !b.Cleared {
			render.PaintRectangle(out, render.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: 1}, [3]int{123, 148, 166}, 40)
			render.PaintRectangle(out, render.Rect{X: r.X, Y: r.Y, Width: 1, Height: r.Height}, [3]int{123, 148, 166}, 40)
		}
	}
	if b.Held >= 0 {
		base := m.cells[0]
		base.X, base.Y = m.cursor.X-base.Width/2, m.cursor.Y-base.Height/2
		draw(b.Held, base)
	}
}

func (m *miniState) paintPiece(out *render.Surface, value int, r render.Rect, opacity int) {
	if value < 0 || r.Empty() {
		return
	}
	w, h := m.cardW, m.cardH
	col, row := value%13, value/13
	if m.board.Type >= minigame.Nikaku {
		group := value / 4
		switch {
		case value == 144:
			col, row = 0, 6
		case value == 145:
			col, row = 8, 6
		case group < 27:
			col, row = group%9, group/9
			if value%4 == 3 && (col == 2 || col == 4) {
				col, row = row*2+flag(col == 4), 5
			}
		case group < 34:
			col, row = group-27, 3
		default:
			col, row = value-136, 4
		}
	} else if m.atlas != nil && m.atlas.CanvasWidth < w*13 && !(row < 4 && col < 10) {
		if row < 3 {
			col, row = row*3+col-10, 4
		} else {
			col, row = (value-49)%10, (value-49)/10+5
		}
	}
	if m.atlas != nil && col >= 0 && row >= 0 && (col+1)*w <= m.atlas.CanvasWidth && (row+1)*h <= m.atlas.CanvasHeight {
		render.PaintTextureRect(out, m.atlas, render.Rect{X: col * w, Y: row * h, Width: w, Height: h}, r, opacity)
	} else {
		c := [3]int{220, 218, 205}
		if value == 54 || value == 144 {
			c = [3]int{55, 95, 150}
		}
		render.PaintRectangle(out, r, c, opacity)
	}
}
func interpolate(from, to render.Rect, frame, limit int) render.Rect {
	frame = min(max(0, frame), limit)
	limit = max(1, limit)
	from.X += (to.X - from.X) * frame / limit
	from.Y += (to.Y - from.Y) * frame / limit
	return from
}
func (m *miniState) paintCards(out *render.Surface) {
	b := m.board
	stock := 55
	if len(b.Stock) > 0 || b.Phase == minigame.Recycle {
		stock = 54
	}
	m.paintPiece(out, stock, m.stock, 100)
	fade := max(1, 100*(b.Limit-b.Frame)/max(1, b.Limit))
	if !m.waste.Empty() && b.Phase != minigame.CollectCard {
		erase := b.Phase == minigame.RemoveCards && b.Marked(minigame.Waste)
		w := b.WasteCard(erase)
		if w < 0 || b.Phase == minigame.Recycle {
			w = 55
		}
		m.paintPiece(out, w, m.waste, 100)
		if erase {
			m.paintPiece(out, b.WasteCard(false), m.waste, fade)
		}
	}
	if b.Phase == minigame.TurnCard {
		m.paintPiece(out, b.TurningCard, interpolate(m.stock, m.waste, b.Frame, b.Limit), 30+70*b.Frame/max(1, b.Limit))
	}
	if b.Phase == minigame.Recycle {
		for i, value := range b.WastePile {
			count := b.Frame + i - minigame.TurnFrames
			if count >= 0 && count <= minigame.TurnFrames {
				m.paintPiece(out, value, interpolate(m.waste, m.stock, count, minigame.TurnFrames), 30+70*count/minigame.TurnFrames)
			}
		}
	}
	for order, i := range b.DealOrder {
		value := b.Cells[i]
		if value < 0 {
			continue
		}
		r := m.cells[i]
		alpha := 100
		switch {
		case b.Phase == minigame.CollectCard && b.Marked(i):
			r = interpolate(r, m.waste, b.Frame, b.Limit)
			alpha = min(99, 50+fade/2)
		case b.Phase == minigame.Deal || b.Phase == minigame.Refill && order >= b.FirstDealt:
			delay := order
			if b.Phase == minigame.Refill {
				delay -= b.FirstDealt
			}
			if b.Frame < delay && b.Type != minigame.Monte {
				continue
			}
			r = interpolate(m.stock, r, b.Frame-delay, minigame.TravelFrames)
		case b.Phase == minigame.Compact:
			r = interpolate(r, m.cells[b.MovingTo[i]], b.Frame, b.Limit)
		case b.Phase == minigame.RemoveCards && b.Marked(i):
			alpha = fade
		}
		m.paintPiece(out, value, r, alpha)
		if b.Selected == i {
			render.PaintRectangle(out, r, [3]int{0, 128, 255}, 41)
		}
	}
}
func (m *miniState) paintTiles(out *render.Surface) {
	b := m.board
	for i := 0; i < b.Hints && !b.GameOver; i++ {
		r := m.hint
		r.X += i * m.cardW
		m.paintPiece(out, 145, r, 100)
	}
	for i, v := range b.Cells {
		r := m.cells[i]
		removed := v == minigame.RemovedTile
		if v < 0 && (!removed || b.Phase == minigame.FallTiles) {
			continue
		}
		alpha := 100
		if b.GameOver {
			alpha = 40
		}
		if removed || b.Phase == minigame.RevealTiles && v >= b.Frame {
			v = 144
		}
		if b.Phase == minigame.EraseTiles && (removed || b.Type == minigame.Kushi && b.Marked(i)) {
			alpha = 100 * (b.Limit - b.Frame) / max(1, b.Limit)
		}
		if b.Phase == minigame.FallTiles || b.Phase == minigame.ShiftTiles {
			to := m.cells[b.MovingTo[i]]
			d := minigame.Distance(b.Frame)
			if b.Phase == minigame.FallTiles {
				r.Y += min(d, to.Y-r.Y)
			} else {
				r.X -= min(d, r.X-to.X)
			}
		}
		m.paintPiece(out, v, r, alpha)
		if b.Selected == i {
			render.PaintRectangle(out, r, [3]int{0, 128, 255}, 41)
		}
		if b.Hint != nil && b.Hint[i] && b.HintRemaining%5 < 3 {
			render.PaintRectangle(out, r, [3]int{255, 64, 128}, 50+b.HintRemaining*50/minigame.HintFrames)
		}
	}
	if b.Phase == minigame.ReturnTiles {
		for col, v := range b.Incoming {
			if v >= 0 {
				r := m.cells[col]
				r.Y += min(b.EmptyTopRows(col)*m.cardH, minigame.Distance(b.Frame)) - m.cardH
				m.paintPiece(out, v, r, 100)
			}
		}
	} else if b.Phase == minigame.ConnectTiles {
		steps := minigame.ConnectionFrames
		active := b.Frame / (steps + 1)
		origin := m.cells[0]
		for i := 0; i <= active && i*2+3 < len(b.Connection); i++ {
			at := i * 2
			tick := steps
			if i == active {
				tick = b.Frame % (steps + 1)
			}
			x, y := origin.X+m.cardW/2+b.Connection[at]*m.cardW, origin.Y+m.cardH/2+b.Connection[at+1]*m.cardH
			dx, dy := (b.Connection[at+2]-b.Connection[at])*m.cardW*tick/steps, (b.Connection[at+3]-b.Connection[at+1])*m.cardH*tick/steps
			render.PaintRectangle(out, render.Rect{X: min(x, x+dx) - 4, Y: min(y, y+dy) - 4, Width: max(dx, -dx) + 9, Height: max(dy, -dy) + 9}, [3]int{64, 255, 128}, 100)
		}
	}
}
func (m *miniState) stroke(x, y, width, height int, erase bool) {
	if !m.painted.Valid() {
		bounds := render.Rect{Width: width, Height: height}
		for _, surface := range []*render.Surface{&m.paintFront, &m.paintBack, &m.painted} {
			surface.ResizeRaw(width, height)
			render.PaintRectangle(surface, bounds, [3]int{0, 64, 128}, 100)
		}
		if m.first != nil {
			render.PaintTextureRect(&m.paintFront, m.first, fullTexture(m.first), bounds, 100)
		}
		if m.second != nil {
			render.PaintTextureRect(&m.paintBack, m.second, fullTexture(m.second), bounds, 100)
		}
		copy(m.painted.RGB, m.paintBack.RGB)
		for i := range m.brush {
			dx, dy := i%64-32, i/64-32
			d := int(math.Sqrt(float64(dx*dx+dy*dy) * 1.5))
			if d < 48 {
				m.brush[i] = byte(50 - d + m.random.Intn(5))
			}
		}
	}
	src := m.paintFront.RGB
	if erase {
		src = m.paintBack.RGB
	}
	for yy := max(0, y-32); yy < min(height, y+32); yy++ {
		for xx := max(0, x-32); xx < min(width, x+32); xx++ {
			at := (yy*width + xx) * 3
			a := uint(m.brush[(yy-y+32)*64+xx-x+32])
			for channel := 0; channel < 3; channel++ {
				i := at + channel
				m.painted.RGB[i] = byte((uint(src[i])*a + uint(m.painted.RGB[i])*(256-a)) >> 8)
			}
		}
	}
}
func miniTitleKey(index int) string { return fmt.Sprintf("minigame-%d", index) }
