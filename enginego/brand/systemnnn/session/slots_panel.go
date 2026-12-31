package session

import (
	"fmt"
	"time"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type slotsLayout struct {
	columns, rows, pages, pageMode int
	quick                          int
	card                           render.Rect
	stepX, stepY                   int
}

func readSlotsLayout(config, data, settings map[string]string, saving bool) slotsLayout {
	n := textlayout.Number
	layout := slotsLayout{
		columns:  textlayout.Clamp(n(config, "blockNumberX", 4), 1, 16),
		rows:     textlayout.Clamp(n(config, "blockNumberY", 3), 1, 16),
		pageMode: textlayout.Clamp(n(config, "pageMode", -1), -1, 2),
		quick:    -1,
		card: render.Rect{X: n(config, "printX", 85), Y: n(config, "printY", 113),
			Width:  textlayout.Clamp(n(data, "areaSizeX", 132), 1, 4096),
			Height: textlayout.Clamp(n(data, "areaSizeY", 100), 1, 4096)},
		stepX: n(config, "nextX", 166), stepY: n(config, "nextY", 124),
	}
	limit := game.MaxSlotCount / layout.perPage()
	if layout.pageMode == 2 {
		limit = min(limit, 193) // Seven original controls precede the tab atlas.
	}
	layout.pages = textlayout.Clamp(n(config, "page", 10), 1, limit)
	if layout.pageMode < 0 {
		layout.pageMode = flag(layout.pages > 1)
	}
	enableQuick := n(settings, "quickSaveEnable", 0)
	if !saving {
		enableQuick = n(settings, "quickLoadEnable", enableQuick)
	}
	if quick := n(data, "quickSlotNumber", 1) - 1; enableQuick != 0 && quick >= 0 && quick < layout.pages*layout.perPage() {
		layout.quick = quick
	}
	return layout
}

func (l slotsLayout) perPage() int { return l.columns * l.rows }

func (l slotsLayout) openPage(index int) int {
	if index < 0 || l.pageMode == 0 {
		return 0
	}
	return min(l.pages-1, index/l.perPage())
}

func (l slotsLayout) bounds(cell int) render.Rect {
	r := l.card
	r.X += cell % l.columns * l.stepX
	r.Y += cell / l.columns * l.stepY
	return r
}

type slotsPanel struct {
	session    *Session
	panel      *gamePanel
	data, game map[string]string
	layout     slotsLayout
	saving     bool
	page       int
	cards      []slotCard
	slots      map[uint32]game.SlotInfo
	native     map[uint32]bool
	preview    map[uint32]slotCardPreview
	textures   map[string]*render.Texture
	draws      []slotDraw
	cardDraws  int
	dialog     *slotCard
	selected   *slotCard
	selectedAt uint32
	lastMarkAt uint32
	shot       *render.Surface
	message    string
}

func (s *Session) canOpenSlots(saving bool) bool {
	if s.engine.ReplayActive() || s.movie.active {
		return false
	}
	if !saving {
		return true
	}
	if s.title != nil {
		return false
	}
	switch s.engine.State().Wait {
	case game.WaitDialogue, game.WaitChoice, game.WaitPlace:
		return true
	case game.WaitNativePanel:
		return s.engine.NativePanelCanSave()
	case game.WaitModal:
		return s.engine.ModalSavable()
	}
	return false
}

func (s *Session) openSlots(saving bool) {
	if !s.canOpenSlots(saving) {
		return
	}
	mode, image := rt.ModeLoad, "ta_loadbg01"
	if saving {
		mode, image = rt.ModeSave, "ta_savebg01"
	}
	config := s.uiFields(rt.SystemModeName(mode))
	data, settings := s.uiFields("dataFile"), s.uiFields("game")
	m := &slotsPanel{session: s, data: data, game: settings, saving: saving,
		layout:  readSlotsLayout(config, data, settings, saving),
		preview: make(map[uint32]slotCardPreview), textures: make(map[string]*render.Texture)}
	m.refreshSlots()
	if index := s.slotUI().Selected; index >= 0 {
		if rec, ok := m.slots[uint32(index)]; ok && rec.Exists && !rec.Corrupt {
			m.page = m.layout.openPage(index)
		}
	}
	p := s.newPanelInitial(mode, config, image, func(layer *game.Session) {
		layer.SetUIVariable(textlayout.Value(config, "pageNumberVarName", ""), int32(m.page+1))
	})
	p.loop = textlayout.Number(config, "backScriptLoopFlag", 1) != 0
	m.panel = p
	// Freeze the story frame before the slot background replaces the raster.
	// Keeping it for this visit also makes repeated saves on different pages identical.
	if saving {
		base := s.engine.Surface()
		if s.panel != nil && s.panel.viewPreview != nil {
			base = s.panel.viewPreview
		} else if s.lastRasterKey.panel == nil && s.lastPresented != nil && s.lastPresented.Valid() {
			base = s.lastPresented
		}
		if base != nil && base.Valid() {
			frame := base.Clone()
			m.shot = &frame
		}
	}
	p.custom = m.paint
	p.overlay = m.paintOverlay
	p.cancel = func() bool {
		if m.dialog == nil {
			return false
		}
		m.dialog = nil
		m.build()
		return true
	}
	p.tick = m.tick
	if previous := s.panel; previous != nil {
		p.back = previous.returnToView
		if previous.mode == rt.ModeOmake {
			p.back = func() { s.showGallery(rt.ModeOmake, 0, 0, 0) }
		}
	}
	s.openPanel(p)
	m.build()
}

func (m *slotsPanel) refreshSlots() {
	native := m.session.engine.Slots()
	m.native = make(map[uint32]bool, len(native))
	for _, entry := range native {
		m.native[entry.Index] = entry.Exists && !entry.Corrupt
	}
	m.slots = make(map[uint32]game.SlotInfo, len(native))
	for _, entry := range m.session.pcSlots(native) {
		m.slots[entry.Index] = entry
	}
}

func (m *slotsPanel) setBackgroundPage() {
	p := m.panel
	if p.layer == nil {
		return
	}
	n, v := textlayout.Number, textlayout.Value
	p.loop = n(p.config, "backScriptLoopFlag", 1) != 0
	if variable := v(p.config, "pageNumberVarName", ""); variable != "" {
		p.layer.SetUIVariable(variable, int32(m.page+1))
	}
	if n(p.config, "changePageRestartScriptFlag", 0) != 0 {
		p.script = v(p.config, "backScriptName", "")
		p.layer.StartUIBackground(p.script, int(p.mode), false)
		p.layer.StepUIBackground(game.DefaultInput(), p.loop, 1)
	}
}

func (m *slotsPanel) changePage(page int) {
	if page < 0 || page >= m.layout.pages || m.page == page || m.dialog != nil || m.selected != nil {
		return
	}
	m.page = page
	m.message = ""
	m.lastMarkAt = m.panel.age
	m.setBackgroundPage()
	m.build()
}

func (m *slotsPanel) build() {
	p, s := m.panel, m.session
	p.controls, p.runs = p.controls[:0], p.runs[:0]
	p.hover, p.held = -1, -1
	p.revision++
	p.wheel = nil
	if m.dialog != nil {
		m.buildDialog()
		return
	}
	if len(m.preview) > m.layout.perPage()*2 {
		clear(m.preview)
	}
	m.cards, m.draws = m.cards[:0], m.draws[:0]
	for cell := 0; cell < m.layout.perPage(); cell++ {
		index := uint32(m.page*m.layout.perPage() + cell)
		info := m.slots[index]
		info.Index = index
		quick := int(index) == m.layout.quick
		quickFlag := "quickLoadSelectOk"
		if m.saving {
			quickFlag = "quickSaveSelectOk"
		}
		allowed := (!quick || textlayout.Number(p.config, quickFlag, 0) != 0) &&
			(m.saving || info.Exists && !info.Corrupt)
		m.cards = append(m.cards, slotCard{info: info, bounds: m.layout.bounds(cell), quick: quick, enabled: allowed})
	}
	for i := range m.cards {
		card := &m.cards[i]
		start := len(m.draws)
		m.buildCard(card)
		for j := start; j < len(m.draws); j++ {
			m.draws[j].card = i
		}
		control := panelControl{bounds: card.bounds, onRelease: true}
		if card.enabled {
			control.action = func(int, int) { m.choose(card) }
		}
		p.controls = append(p.controls, control)
	}
	m.cardDraws = len(m.draws)
	m.addPageControls()
	back := render.Rect{X: s.info.Width * 1035 / 1280, Y: s.info.Height * 655 / 720,
		Width: max(80, s.info.Width*220/1280), Height: max(28, s.info.Height*54/720)}
	p.controls = append(p.controls, s.panelButton(p.config, "Back", "返回", back, s.panelBack))
	if m.message != "" {
		p.runs = append(p.runs, messageRun(m.message, 16, s.info.Height-18, 19, 0xffffd283, 0xff171717, true))
	}
}

func (m *slotsPanel) addPageControls() {
	p, s, l := m.panel, m.session, m.layout
	if l.pages > 1 && l.pageMode != 0 {
		p.wheel = func(delta int) {
			if delta < 0 {
				m.changePage(m.page - 1)
			} else {
				m.changePage(m.page + 1)
			}
		}
	}
	if l.pageMode == 1 && l.pages > 1 {
		x := s.info.Width * 616 / 1280
		if m.page > 0 {
			p.controls = append(p.controls, s.panelButton(p.config, "Up", "上一页", render.Rect{X: x, Y: 16, Width: 48, Height: 48}, func() { m.changePage(m.page - 1) }))
		}
		if m.page+1 < l.pages {
			p.controls = append(p.controls, s.panelButton(p.config, "Down", "下一页", render.Rect{X: x, Y: max(16, s.info.Height*646/720), Width: 48, Height: 48}, func() { m.changePage(m.page + 1) }))
		}
	}
	if l.pageMode == 2 {
		m.addTabs()
	}
	if textlayout.Number(p.config, "pagePrintFlag", 0) != 0 {
		m.addPageNumber()
	}
}

func (m *slotsPanel) choose(card *slotCard) {
	if m.saving && card.info.Exists && textlayout.Number(m.panel.config, "warningPrintFlag", 1) != 0 {
		m.session.controls.pendingSE = textlayout.Number(m.panel.config, "warningSound", 0)
		m.dialog = card
		m.build()
		return
	}
	m.beginSelect(card)
}

func (m *slotsPanel) beginSelect(card *slotCard) {
	// Rebuilding the controls can reuse the slice that held this card.
	selected := *card
	m.dialog = nil
	m.selected, m.selectedAt = &selected, m.panel.age
	m.panel.inputLocked, m.panel.animate = true, true
	if !m.saving {
		m.session.controls.pendingSE = textlayout.Number(m.panel.config, "loadSound", 0)
	}
	m.build()
	m.tick()
}

func (m *slotsPanel) tick() {
	if m.selected == nil {
		m.panel.animate = m.slotAnimating()
		return
	}
	p, s := m.panel, m.session
	delay := uint32(textlayout.Clamp(textlayout.Number(p.config, "clickTime", 8), 0, 1000)) * max(1, s.frameMSLocked())
	if p.age-m.selectedAt < delay {
		return
	}
	slot := m.selected.info.Index
	m.selected = nil
	p.inputLocked, p.animate = false, false
	if !m.saving {
		s.leavePanel(func() {
			if _, err := s.loadLocked(slot); err != nil {
				m.message = "读取存档失败"
				m.build()
			}
		})
		return
	}
	if err := s.saveSlotLocked(slot, "", false, m.shot); err != nil {
		m.message = "保存失败"
	} else {
		m.message = ""
		m.lastMarkAt = p.age
		s.controls.pendingSE = textlayout.Number(p.config, "saveSound", 0)
	}
	delete(m.preview, slot)
	m.refreshSlots()
	m.build()
}

func (m *slotsPanel) buildDialog() {
	p, s := m.panel, m.session
	r := m.dialogBounds()
	card := m.dialog
	if m.texture(textlayout.Value(p.config, "filenameDialog", "ta_dialog_save")) == nil {
		m.slotText("覆盖这个存档？", r.X+16, r.Y+12, 22, 0xffffffff)
	}
	p.controls = append(p.controls, s.menuDialogButton(p, r, "dialogOk", "覆盖保存", 90, 60, func() { m.beginSelect(card) }, true),
		s.menuDialogButton(p, r, "dialogCancel", "取消覆盖", 323, 60, func() { p.cancel() }, true))
}

func (m *slotsPanel) dialogBounds() render.Rect {
	return menuDialogRect(m.session.info, m.panel.config)
}

func (m *slotsPanel) slotTimestamp(t int64) string {
	if t <= 0 {
		return ""
	}
	return time.Unix(t, 0).Local().Format("2006/01/02 15:04")
}

func slotSerial(value, places int, zero bool) string {
	if zero {
		return fmt.Sprintf("%0*d", places, value)
	}
	return fmt.Sprintf("%d", value)
}

func slotThumb(frame core.Frame) *render.Texture {
	if frame.Width <= 0 || frame.Height <= 0 || len(frame.Pixels) != frame.Width*frame.Height*4 {
		return nil
	}
	return &render.Texture{Width: frame.Width, Height: frame.Height, CanvasWidth: frame.Width,
		CanvasHeight: frame.Height, RGBA: frame.Pixels, HasMask: true}
}
