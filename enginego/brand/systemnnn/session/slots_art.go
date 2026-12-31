package session

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

type slotCard struct {
	info           game.SlotInfo
	bounds         render.Rect
	quick, enabled bool
}

type slotCardPreview struct {
	thumb  *render.Texture
	date   save.PCGameDate
	art    int
	hasArt bool
}

type slotDraw struct {
	image        *render.Texture
	source, dest render.Rect
	fill         [3]int
	card         int
}

func (m *slotsPanel) texture(name string) *render.Texture {
	if tex, known := m.textures[name]; known {
		return tex
	}
	tex := m.session.engine.UITexture(name)
	m.textures[name] = tex
	return tex
}

func (m *slotsPanel) previewFor(index uint32) slotCardPreview {
	if preview, ok := m.preview[index]; ok {
		return preview
	}
	p := m.session.slotCardPreview(index, m.native[index])
	// A page scroll only retains a bounded set of textures. Large PC saves
	// can carry 512-square previews, even when the game draws a small card.
	if tex := p.thumb; tex != nil {
		n := textlayout.Number
		w := min(tex.Width, slotSize(n(m.data, "picSizeX", m.layout.card.Width)))
		h := min(tex.Height, slotSize(n(m.data, "picSizeY", m.layout.card.Height)))
		budget := (6 * 1024 * 1024) / m.layout.perPage()
		for w*h > budget {
			w, h = max(1, w/2), max(1, h/2)
		}
		if w != tex.Width || h != tex.Height {
			resized := &render.Texture{Width: w, Height: h, CanvasWidth: w, CanvasHeight: h, HasMask: true, RGBA: make([]byte, w*h*4)}
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					source := (y*tex.Height/h*tex.Width + x*tex.Width/w) * 4
					dest := (y*w + x) * 4
					copy(resized.RGBA[dest:dest+4], tex.RGBA[source:source+4])
				}
			}
			p.thumb = resized
		}
	}
	m.preview[index] = p
	return p
}

func slotBaseName(data map[string]string, saving, quick bool) string {
	n, v := textlayout.Number, textlayout.Value
	if n(data, "basePrintFlag", 0) == 0 {
		return ""
	}
	key, quickKey := "filenameLoadBase", "filenameQuickLoadBase"
	if saving && n(data, "baseChangeLoadSave", 1) != 0 {
		key, quickKey = "filenameSaveBase", "filenameQuickSaveBase"
	}
	name := v(data, key, "")
	if quick {
		return v(data, quickKey, name)
	}
	return name
}

func (m *slotsPanel) buildCard(card *slotCard) {
	n, v, f, r := textlayout.Number, textlayout.Value, m.data, card.bounds
	info := card.info
	base := m.texture(slotBaseName(f, m.saving, card.quick))
	m.addClipped(base, r, 0, 0, baseBounds(base))
	fallback := len(f) == 0 || n(f, "basePrintFlag", 0) != 0 && base == nil
	if fallback && base == nil {
		m.draws = append(m.draws, slotDraw{dest: r, fill: [3]int{26, 33, 48}})
	}
	if info.Corrupt {
		image := m.texture(v(f, "fileNameError", ""))
		x, y := n(f, "errorPrintX", 0), n(f, "errorPrintY", 0)
		if image == nil {
			image = m.texture(v(f, "fileNameBad", ""))
			x = n(f, "badPrintX", n(f, "oldPrintX", x))
			y = n(f, "badPrintY", n(f, "oldPrintY", y))
		}
		m.addClipped(image, r, x, y, baseBounds(image))
		if image == nil {
			m.slotText("存档无法读取", r.X+5, r.Y+8, 15, 0xffffc394)
		}
		return
	}
	if fallback && !info.Exists {
		label := fmt.Sprintf("%02d", info.Index+1)
		if card.quick {
			label = "快速存档"
		}
		m.slotText(label, r.X+6, r.Y+5, 15, 0xffe4eafa)
	}
	if !info.Exists {
		return
	}
	preview := m.previewFor(info.Index)
	x, y := n(f, "picPrintX", 0), n(f, "picPrintY", 0)
	w := slotSize(n(f, "picSizeX", r.Width))
	h := slotSize(n(f, "picSizeY", r.Height))
	if fallback && preview.thumb == nil {
		m.slotText(fmt.Sprintf("%02d", info.Index+1), r.X+6, r.Y+5, 15, 0xffe4eafa)
	}
	m.addClipped(preview.thumb, r, x, y, render.Rect{Width: w, Height: h})
	m.addArtwork(r, preview)
	if n(f, "saveTimePrintFlag", 1) != 0 {
		x, y := r.X+n(f, "saveTimePrintX", 0), r.Y+n(f, "saveTimePrintY", 0)
		timeText := m.slotTimestamp(info.SavedAt)
		face := m.texture(v(f, "fileNameSaveTimeFont", "ta_sl_font"))
		w, h := slotSize(n(f, "saveTimeFontSizeX", 10)), slotSize(n(f, "saveTimeFontSizeY", 10))
		if !m.addGlyphs(face, timeText, x, y, w, h, n(f, "saveTimeFontNextX", w)) && fallback {
			m.slotText(timeText, r.X+5, r.Y+max(0, r.Height-20), 12, 0xfff5f5f5)
		}
	}
	if n(f, "serialPrintFlag", 0) != 0 {
		places := textlayout.Clamp(n(f, "serialNumberKeta", 2), 1, 4)
		text := slotSerial(int(info.Index)+1, places, n(f, "logPrintFlag", 0) != 0 && n(f, "logSerialUpZeroPrintFlag", 0) != 0)
		w, h := slotSize(n(f, "serialFontSizeX", 12)), slotSize(n(f, "serialFontSizeY", 12))
		step := max(1, n(f, "serialFontNextX", w))
		x, y := r.X+n(f, "serialPrintX", 0)+max(0, places-len(text))*step, r.Y+n(f, "serialPrintY", 0)
		m.addGlyphs(m.texture(v(f, "fileNameSerialNumberFont", "ta_sl_font")), text, x, y, w, h, step)
	}
	if n(f, "textPrintFlag", 0) != 0 || fallback && preview.thumb == nil {
		x, y := n(f, "textPrintX", 5), n(f, "textPrintY", 22)
		size := textlayout.Clamp(n(f, "textFontSize", 12), 8, 64)
		lines := textlayout.Clamp(n(f, "textPrintNumber", 1), 1, 4)
		step := n(f, "textNextY", 30)
		color := textlayout.ConfigColor(f, "textColor", 0xffffffff)
		text := info.Summary
		if text == "" {
			text = info.Title
		}
		for _, row := range wrapSlotSummary(text, max(1, r.Width-x-4), size, lines) {
			if y+size > r.Height {
				break
			}
			m.slotText(row, r.X+x, r.Y+y, size, color)
			y += step
		}
	}
	m.addGameDate(r, preview.date)
}

func wrapSlotSummary(text string, width, size, lines int) []string {
	var out []string
	var line strings.Builder
	length := 0
	for _, ch := range text {
		w := size
		if ch < 128 {
			w = max(1, size/2)
		}
		if ch == '\n' || length+w > width && length > 0 {
			out = append(out, line.String())
			if len(out) >= lines {
				return out
			}
			line.Reset()
			length = 0
			if ch == '\n' {
				continue
			}
		}
		line.WriteRune(ch)
		length += w
	}
	if line.Len() != 0 {
		out = append(out, line.String())
	}
	return out
}

func (m *slotsPanel) slotText(value string, x, y, size int, color uint32) {
	if value != "" {
		m.panel.runs = append(m.panel.runs, messageRun(value, x, y+size, size, color, 0xff151515, true))
	}
}

func slotSize(v int) int { return textlayout.Clamp(v, 1, 4096) }

func baseBounds(img *render.Texture) render.Rect {
	if img == nil {
		return render.Rect{}
	}
	return fullTexture(img)
}

func (m *slotsPanel) addClipped(image *render.Texture, r render.Rect, x, y int, size render.Rect) {
	if image == nil || size.Empty() {
		return
	}
	dest := render.Rect{X: r.X + x, Y: r.Y + y, Width: size.Width, Height: size.Height}
	source, target := (revealSample{area: dest, clip: r, alpha: 100}).source(fullTexture(image))
	if !target.Empty() {
		m.draws = append(m.draws, slotDraw{image: image, source: source, dest: target})
	}
}

func (m *slotsPanel) addGlyphs(face *render.Texture, value string, x, y, w, h, step int) bool {
	if face == nil || face.CanvasWidth < 10*w || face.CanvasHeight < h {
		return false
	}
	for _, ch := range value {
		glyph := int(ch - '0')
		switch ch {
		case ':':
			glyph = 10
		case '/':
			glyph = 11
		}
		m.addGlyph(face, glyph, x, y, w, h)
		x += step
	}
	return true
}

func (m *slotsPanel) addGlyph(face *render.Texture, cell, x, y, w, h int) {
	if face == nil || cell < 0 || cell >= face.CanvasWidth/w || h > face.CanvasHeight {
		return
	}
	m.draws = append(m.draws, slotDraw{image: face, source: render.Rect{X: cell * w, Width: w, Height: h},
		dest: render.Rect{X: x, Y: y, Width: w, Height: h}})
}

func (m *slotsPanel) addArtwork(r render.Rect, preview slotCardPreview) {
	n, v, f := textlayout.Number, textlayout.Value, m.data
	if !preview.hasArt || n(f, "addPicPrintFlag", 0) == 0 {
		return
	}
	minimum := -1
	if n(f, "specialNumberPrintFlag", 0) != 0 {
		minimum = n(f, "specialNumberPrintLimit", -1)
	}
	if n(f, "addPicWithSpecialFlag", 0) != 0 && preview.art < minimum {
		return
	}
	art := m.texture(v(f, "fileNameAddPic", "ta_sl_font"))
	w, h := slotSize(n(f, "addPicSizeX", 16)), slotSize(n(f, "addPicSizeY", 16))
	source := render.Rect{Width: w, Height: h}
	if n(f, "addPicMultiFlag", 0) != 0 {
		cols := max(1, n(f, "addPicMultiNumberX", 1))
		if preview.art < 0 || art == nil || preview.art%cols >= art.CanvasWidth/w || preview.art/cols >= art.CanvasHeight/h {
			return
		}
		source.X, source.Y = preview.art%cols*w, preview.art/cols*h
	}
	if art != nil && w <= art.CanvasWidth && h <= art.CanvasHeight {
		m.draws = append(m.draws, slotDraw{image: art, source: source,
			dest: render.Rect{X: r.X + n(f, "addPicPrintX", 0), Y: r.Y + n(f, "addPicPrintY", 0), Width: w, Height: h}})
	}
}

func (m *slotsPanel) addGameDate(r render.Rect, date save.PCGameDate) {
	n, v, f := textlayout.Number, textlayout.Value, m.data
	yearFlag, dateFlag := n(f, "gameYearPrintFlag", 0), n(f, "gameDatePrintFlag", 0)
	if !date.Valid || yearFlag == 0 && dateFlag == 0 {
		return
	}
	w, h := slotSize(n(f, "gameTimeFontSizeX", 16)), slotSize(n(f, "gameTimeFontSizeY", 16))
	step := textlayout.Clamp(n(f, "gameTimeFontNextX", w), 1, 512)
	baseX, baseY := n(f, "gameTimePrintX", 0), n(f, "gameTimePrintY", 0)
	face := m.texture(v(f, "fileNameGameTimeFont", "ta_font"))
	slash := n(f, "gameDateSlashPrintFlag", 1)
	for _, part := range []struct {
		key                                     string
		value, places, enabled, suffix, advance int
	}{
		{"gameYear", date.Year, 4, yearFlag, yearFlag * 2 * slash, 5},
		{"gameMonth", date.Month, 2, n(f, "gameMonthPrintFlag", 1), n(f, "gameMonthPrintFlag", 1) * 2 * slash, 3},
		{"gameDay", date.Day, 2, n(f, "gameDayPrintFlag", 1), 0, 2},
	} {
		if part.enabled == 0 {
			continue
		}
		x, y := n(f, part.key+"PrintX", baseX), n(f, part.key+"PrintY", baseY)
		suffix := n(f, part.key+"SlashPrintFlag", part.suffix)
		if part.value >= 0 {
			text := slotSerial(part.value, part.places, n(f, part.key+"UpZeroPrintFlag", 1) != 0)
			if len(text) > part.places {
				text = text[len(text)-part.places:]
			}
			m.addGlyphs(face, text, r.X+x+max(0, part.places-len(text))*step, r.Y+y, w, h, step)
		}
		if suffix != 0 {
			m.addGlyph(face, suffix+9, r.X+x+part.places*step, r.Y+y, w, h)
		}
		baseX, baseY = x+(part.advance+flag(part.key == "gameDay" && suffix != 0))*step, y
	}
	if n(f, "gameWeekPrintFlag", 1) != 0 {
		font := m.texture(v(f, "fileNameGameWeekFont", "ta_font"))
		w, h := slotSize(n(f, "gameWeekFontSizeX", w)), slotSize(n(f, "gameWeekFontSizeY", h))
		step := textlayout.Clamp(n(f, "gameWeekFontNextX", w), 1, 512)
		x, y := r.X+n(f, "gameWeekPrintX", baseX), r.Y+n(f, "gameWeekPrintY", baseY)
		m.addGlyph(font, date.Weekday, x, y, w, h)
		if you := n(f, "gameWeekYouPrintFlag", 1); you != 0 {
			m.addGlyph(font, you+9, x+step, y, w, h)
		}
		if bi := n(f, "gameWeekBiPrintFlag", 2); bi != 0 {
			m.addGlyph(font, bi+9, x+2*step, y, w, h)
		}
	}
}

func (m *slotsPanel) addTabs() {
	p, s := m.panel, m.session
	previous := panelControl{bounds: render.Rect{Width: 16, Height: 16}}
	reset := textlayout.Number(m.game, "notSrcCopyFlagEnable", 0) != 0
	for i := 0; i < m.layout.pages; i++ {
		tag := "tab" + panelIndex(i) + "Button"
		next := previous.bounds
		if i > 0 {
			next.X += next.Width
		}
		off := s.panelButton(p.config, tag+"1", strconv.Itoa(i+1), next, func() { m.changePage(i) })
		off = s.inheritPanelArt(p.config, tag+"1", previous, off, reset)
		on := s.panelButton(p.config, tag+"2", strconv.Itoa(i+1), off.bounds, nil)
		on = s.inheritPanelArt(p.config, tag+"2", off, on, false)
		previous = on
		if i == m.page {
			on.selected, on.normalOnly = true, true
			p.controls = append(p.controls, on)
		} else {
			off.onRelease = true
			p.controls = append(p.controls, off)
		}
	}
}

func (m *slotsPanel) addPageNumber() {
	n, v, f := textlayout.Number, textlayout.Value, m.panel.config
	places := textlayout.Clamp(n(f, "pageKeta", 2), 1, 4)
	w, h := slotSize(n(f, "pageFontSizeX", 21)), slotSize(n(f, "pageFontSizeY", 27))
	step := max(1, n(f, "pageFontNextX", w))
	x, y := n(f, "pagePrintX", 0), n(f, "pagePrintY", 0)
	face := m.texture(v(f, "fileNamePageFont", "ta_font_sl3"))
	zero := n(f, "pageUpZeroPrintFlag", 0)
	cur := slotSerial(m.page+1, places, zero != 0)
	if !m.addGlyphs(face, cur, x+max(0, places-len(cur))*step, y, w, h, step) {
		m.slotText(fmt.Sprintf("%d / %d", m.page+1, m.layout.pages), x, y, 17, 0xffffffff)
		return
	}
	if n(f, "pageMaxPrintFlag", 0) == 0 {
		return
	}
	value := slotSerial(m.layout.pages, places, n(f, "maxPageUpZeroPrintFlag", zero) != 0)
	maxX := n(f, "pageMaxPrintX", x+(places+1)*step)
	if n(f, "pageMaxLeftAlign", 0) == 0 {
		maxX += max(0, places-len(value)) * step
	}
	m.addGlyphs(face, value, maxX, n(f, "pageMaxPrintY", y), w, h, step)
	if n(f, "slashPrintFlag", 0) != 0 {
		m.addGlyph(face, 11, n(f, "slashPrintX", x+places*step), n(f, "slashPrintY", y), w, h)
	}
}

func (m *slotsPanel) paint(out *render.Surface) {
	p := m.panel
	reveal := m.session.panelRevealFrame(p)
	for i, draw := range m.draws {
		opacity := 100
		if i < m.cardDraws && !p.reveal.ready(reveal) {
			r := m.cards[draw.card].bounds
			sample := p.reveal.sample(r, draw.card, len(m.cards), reveal)
			opacity = sample.alpha
			if opacity == 0 {
				continue
			}
			target := render.Rect{
				X:     sample.area.X + (draw.dest.X-r.X)*sample.area.Width/r.Width,
				Y:     sample.area.Y + (draw.dest.Y-r.Y)*sample.area.Height/r.Height,
				Width: draw.dest.Width * sample.area.Width / r.Width, Height: draw.dest.Height * sample.area.Height / r.Height,
			}
			part := revealSample{area: target, clip: sample.clip, alpha: opacity}
			draw.source, draw.dest = part.source(draw.source)
		}
		if draw.image == nil {
			render.PaintRectangle(out, draw.dest, draw.fill, opacity)
		} else {
			render.PaintTextureRect(out, draw.image, draw.source, draw.dest, opacity)
		}
	}
	if m.dialog != nil {
		r := m.dialogBounds()
		image := m.texture(textlayout.Value(m.panel.config, "filenameDialog", "ta_dialog_save"))
		if image != nil {
			render.PaintTextureRect(out, image, fullTexture(image), r, 100)
		} else {
			render.PaintRectangle(out, r, [3]int{32, 40, 57}, 100)
		}
	}
}

type slotCursor struct {
	pattern, kind, speed int
}

// Cursor strips use the original forward/ping-pong and loop/hold modes.
// Types 5–8 cross-fade between the current and next frame.
func (a slotCursor) frame(tick uint32) (first, second, opacity int, running bool) {
	if a.pattern <= 1 {
		return 0, 0, 100, false
	}
	reverse := a.kind == 3 || a.kind == 4 || a.kind == 7 || a.kind == 8
	once := a.kind == 2 || a.kind == 4 || a.kind == 6 || a.kind == 8
	span := a.pattern
	if reverse {
		span = (span - 1) * 2
	}
	cycle := uint32(span * a.speed)
	running = !once || tick < cycle
	at := tick % cycle
	if once {
		at = min(tick, cycle)
	}
	first, second = int(at)/a.speed, int(at)/a.speed+1
	if once && !reverse {
		first, second = min(first, span-1), min(second, span-1)
	}
	first, second = first%span, second%span
	if reverse {
		if first >= a.pattern {
			first = span - first
		}
		if second >= a.pattern {
			second = span - second
		}
	}
	opacity = 100
	if a.kind >= 5 {
		opacity = 100 * (a.speed - int(at)%a.speed) / a.speed
	}
	return
}

func (m *slotsPanel) selectedCursor() (card *slotCard, elapsed uint32, pressed bool) {
	if m.dialog != nil {
		return nil, 0, false
	}
	if m.selected != nil {
		return m.selected, m.panel.age - m.selectedAt, true
	}
	if m.panel.hover >= 0 && m.panel.hover < len(m.cards) && m.cards[m.panel.hover].enabled {
		return &m.cards[m.panel.hover], m.panel.age - min(m.panel.age, m.panel.hoverFrom), false
	}
	return nil, 0, false
}

func (m *slotsPanel) cursorArt(card *slotCard, pressed bool) (*render.Texture, render.Rect, slotCursor) {
	n, v, f, r := textlayout.Number, textlayout.Value, m.data, card.bounds
	x, y := n(f, "picPrintX", 0), n(f, "picPrintY", 0)
	w, h := slotSize(n(f, "picSizeX", r.Width)), slotSize(n(f, "picSizeY", r.Height))
	box := render.Rect{X: r.X + n(f, "selectPrintX", x), Y: r.Y + n(f, "selectPrintY", y),
		Width: slotSize(n(f, "selectSizeX", w)), Height: slotSize(n(f, "selectSizeY", h))}
	mode := n(f, "selectPrintMode", 0)
	if mode == 0 {
		return nil, box, slotCursor{}
	}
	selectName := v(f, "fileNameSelectPic", "ta_sl_font")
	saveName := v(f, "fileNameSaveCursor", selectName)
	loadName := v(f, "fileNameLoadCursor", saveName)
	fallback, prefix := loadName, "load"
	if m.saving {
		fallback, prefix = saveName, "save"
		if card.info.Exists {
			prefix = "overwrite"
		}
	}
	var tex *render.Texture
	if mode == 1 {
		tex = m.texture(selectName)
	}
	if tex == nil && m.saving && card.info.Exists {
		tex = m.texture(v(f, "fileNameOverwriteCursor", loadName))
	}
	if tex == nil {
		tex = m.texture(fallback)
	}
	if tex == nil || tex.CanvasWidth < box.Width || tex.CanvasHeight < box.Height || mode != 2 {
		return tex, box, slotCursor{}
	}
	param := func(name string, value int) int {
		value = n(f, prefix+name, value)
		if pressed {
			value = n(f, prefix+name+"2", value)
		}
		return value
	}
	return tex, box, slotCursor{pattern: textlayout.Clamp(param("AnimePattern", 0), 0, min(256, tex.CanvasHeight/box.Height)),
		kind: param("AnimeType", 1), speed: textlayout.Clamp(param("AnimeSpeed", 1), 1, 10000)}
}

func (m *slotsPanel) lastMarker() (int, *render.Texture, titleArt, render.Rect) {
	n, v := textlayout.Number, textlayout.Value
	p, f := m.panel, m.data
	if n(p.config, "lastSelectFlag", 0) == 0 {
		return 0, nil, titleArt{}, render.Rect{}
	}
	state := m.session.slotUI()
	index := state.Last - m.page*m.layout.perPage()
	if index < 0 || index >= len(m.cards) {
		return 0, nil, titleArt{}, render.Rect{}
	}
	card := m.cards[index]
	if !card.info.Exists || card.info.Corrupt || card.info.SavedAt != state.LastTime {
		return 0, nil, titleArt{}, render.Rect{}
	}
	tex := m.texture(v(f, "filenameLastSave", ""))
	r := render.Rect{X: card.bounds.X + n(f, "lastSavePrintX", 0), Y: card.bounds.Y + n(f, "lastSavePrintY", 0),
		Width: slotSize(n(f, "lastSaveSizeX", 16)), Height: slotSize(n(f, "lastSaveSizeY", 16))}
	return index, tex, titleArt{kind: n(f, "lastSaveType", 1), count: textlayout.Clamp(n(f, "lastSavePattern", 1), 1, 1024),
		speed: textlayout.Clamp(n(f, "lastSaveSpeed", 1), 1, 1000)}, r
}

func (m *slotsPanel) slotAnimating() bool {
	period := max(1, m.session.frameMSLocked())
	if card, elapsed, pressed := m.selectedCursor(); card != nil {
		_, _, cursor := m.cursorArt(card, pressed)
		if _, _, _, running := cursor.frame(elapsed / period); running {
			return true
		}
	}
	_, tex, art, _ := m.lastMarker()
	if tex == nil || art.count <= 1 {
		return false
	}
	tick := int((m.panel.age - min(m.panel.age, m.lastMarkAt)) / period)
	_, _, _, running := (slotCursor{pattern: art.count, kind: art.kind, speed: art.speed}).frame(uint32(tick))
	return running
}

func (m *slotsPanel) paintOverlay(out *render.Surface) {
	if m.dialog != nil {
		return
	}
	period := max(1, m.session.frameMSLocked())
	if card, elapsed, pressed := m.selectedCursor(); card != nil {
		tex, box, anime := m.cursorArt(card, pressed)
		n, f := textlayout.Number, m.data
		mode, tick := n(f, "selectPrintMode", 0), elapsed/period
		switch {
		case pressed && mode != 2 && tick%2 == 0:
		case mode == 0:
			color := [3]int{n(f, "selectColorR", 230), n(f, "selectColorG", 0), n(f, "selectColorB", 255)}
			render.PaintRectangle(out, box, color, n(f, "selectPercent", n(f, "selectColorPercent", 50)))
		case tex != nil && tex.CanvasWidth >= box.Width && tex.CanvasHeight >= box.Height:
			src := render.Rect{Width: box.Width, Height: box.Height}
			if pressed && mode == 2 && tex.CanvasWidth >= 2*box.Width {
				src.X = box.Width
			}
			a, b, opacity, _ := anime.frame(tick)
			src.Y = a * box.Height
			if a == b || opacity >= 100 {
				render.PaintTextureRect(out, tex, src, box, 100)
			} else {
				next := src
				next.Y = b * box.Height
				render.PaintTextureTransition(out, tex, src, next, box, opacity, 100)
			}
		}
	}
	if _, tex, art, box := m.lastMarker(); tex != nil {
		elapsed := (m.panel.age - min(m.panel.age, m.lastMarkAt)) / period
		src := spriteAtlas(tex, art, box.Width, box.Height, true, uint64(elapsed))
		src.paint(out, tex, revealSample{area: box, clip: box, alpha: 100})
	}
}
