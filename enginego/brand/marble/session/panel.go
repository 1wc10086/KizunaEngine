package session

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/bmp"

	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

type panelKind uint8

const (
	panelNone panelKind = iota
	panelMenu
	panelSlots
	panelConfig
	panelBacklog
	panelGallery
	panelPanic
	panelConfirm
	panelNames
	panelRoute
	panelWorldMap
	panelRecollection
	panelGameStatus
	panelTournamentTraining
)

type panelAction uint8

const (
	actionAuto panelAction = iota + 1
	actionSkip
	actionBacklog
	actionHide
	actionVoice
	actionQuickLoad
	actionQuickSave
	actionLoad
	actionSave
	actionSettings
	actionTitle
	actionExit
	actionDelete
	actionOverwrite
	actionLeaveReplay
	actionRewind
	actionWindowPosition
	actionAutoFaster
	actionAutoSlower
	actionStatus
)

type panelState struct {
	kind      panelKind
	previous  core.Step
	confirmOf *panelState
	action    panelAction
	prompt    string
	origin    image.Point
	page      int
	index     int
	save      bool
	gallery   string
	variant   int
	photos    []string
	names     nameInput
	openedAt  time.Duration
	training  trainingSelection
}

func (s *Session) openPanel(kind panelKind) {
	prior := s.step
	if s.ui.kind != panelNone {
		prior = s.ui.previous
	}
	s.ui = panelState{kind: kind, previous: prior, index: -1}
	s.step = core.StepAwaitSelect
	s.dirty()
}

func (s *Session) dismissPanel() {
	if s.ui.kind == panelNone {
		return
	}
	s.step = s.ui.previous
	s.ui = panelState{}
	s.dragging = false
	s.dirty()
}

func (s *Session) confirm(prompt string, action panelAction) {
	ui := s.ui
	s.openPanel(panelConfirm)
	s.ui.confirmOf, s.ui.action, s.ui.prompt = &ui, action, prompt
}

func (s *Session) cancelConfirm() {
	if before := s.ui.confirmOf; before != nil && before.kind != panelNone {
		s.ui = *before
		s.dirty()
		return
	}
	s.dismissPanel()
}

func (s *Session) backPanel() (core.Step, error) {
	switch s.ui.kind {
	case panelConfirm:
		s.cancelConfirm()
	case panelGallery:
		if len(s.ui.photos) != 0 {
			s.ui.photos = nil
			s.dirty()
		} else {
			s.dismissPanel()
		}
	case panelWorldMap:
		if s.world.Dialect == "exec" {
			if s.ui.variant != 0 {
				s.ui.variant = 0
				s.dirty()
			}
		} else if err := s.finishMap(0, ""); err != nil {
			return s.step, err
		}
	case panelRoute:
		s.cancelTree()
	case panelTournamentTraining:
		s.backTournamentTraining()
	case panelNames:
		if err := s.finishNames(false); err != nil {
			return s.step, err
		}
	case panelConfig:
		s.dismissPanel()
		return s.step, s.writeProgress()
	default:
		s.dismissPanel()
	}
	return s.pump(defaultBudget)
}

type menuRow struct {
	label  string
	action panelAction
}

// Delphi PopupMenu3 defines both the order and separator groups. The overlay
// uses a single rectangle per row so touch and mouse operate on the same list.
var menuRows = [...]menuRow{
	{"オートプレイ", actionAuto}, {"メッセージスキップ", actionSkip}, {"バックログ", actionBacklog},
	{"テキストウィンドウ消去", actionHide}, {"直前の音声を再生", actionVoice}, {},
	{"クイックロード", actionQuickLoad}, {"クイックセーブ", actionQuickSave}, {"ロード", actionLoad},
	{"セーブ", actionSave}, {}, {"設定", actionSettings}, {}, {"タイトルへ戻る", actionTitle}, {"ゲーム終了", actionExit},
}

const menuWidth = 250

func (s *Session) menuItems() []menuRow {
	if s.replay == nil {
		return menuRows[:]
	}
	rows := append([]menuRow(nil), menuRows[:]...)
	return append(rows[:len(rows)-2], menuRow{"回想モード終了", actionLeaveReplay}, rows[len(rows)-1])
}

func rowHeight(row menuRow) int {
	if row.action == 0 {
		return 8
	}
	return 24
}

func (s *Session) menuBounds() image.Rectangle {
	h := 6
	for _, row := range s.menuItems() {
		h += rowHeight(row)
	}
	x := min(max(0, s.ui.origin.X), stage.Width-menuWidth)
	y := min(max(0, s.ui.origin.Y), stage.Height-h)
	return image.Rect(x, y, x+menuWidth, y+h)
}

func (s *Session) actionEnabled(action panelAction) bool {
	switch action {
	case actionSave, actionQuickSave:
		return s.canSave()
	case actionQuickLoad:
		return s.replay == nil && s.slotAvailable(quickSlot)
	case actionLoad:
		return s.replay == nil
	case actionVoice:
		return s.lastVoice != ""
	case actionStatus:
		return s.statusBackground() != ""
	case actionBacklog, actionRewind:
		return len(s.history) != 0
	default:
		return true
	}
}

func (s *Session) action(action panelAction) (core.Step, error) {
	if !s.actionEnabled(action) {
		return s.step, nil
	}
	switch action {
	case actionAuto, actionSkip:
		s.dismissPanel()
		if action == actionAuto {
			s.request("auto")
		} else {
			s.request("skip")
		}
	case actionBacklog:
		s.openBacklog()
	case actionHide:
		s.dismissPanel()
		s.hidden = true
		s.dirty()
	case actionVoice:
		s.dismissPanel()
		return s.step, s.playVoice(s.lastVoice)
	case actionQuickLoad:
		if s.slotAvailable(quickSlot) {
			return s.loadLocked(quickSlot)
		}
	case actionQuickSave:
		s.dismissPanel()
		return s.step, s.saveLocked(quickSlot, "Quick Save")
	case actionLoad, actionSave:
		s.openSlots(action == actionSave)
	case actionSettings:
		s.openPanel(panelConfig)
	case actionTitle:
		s.confirm("タイトルへ戻りますか？", actionTitle)
	case actionExit:
		s.confirm("ゲームを終了しますか？", actionExit)
	case actionLeaveReplay:
		return s.step, s.leaveReplay()
	case actionRewind:
		s.dismissPanel()
		return s.step, s.rewind(-1)
	case actionWindowPosition:
		s.messageAtTop = !s.messageAtTop
		s.dirty()
	case actionAutoFaster:
		s.setAutoSpeed(s.settings().AutoSpeed + 10)
	case actionAutoSlower:
		s.setAutoSpeed(s.settings().AutoSpeed - 10)
	case actionStatus:
		s.openPanel(panelGameStatus)
	}
	return s.step, nil
}

var (
	confirmBox = image.Rect(237, 234, 563, 366)
	confirmYes = image.Rect(327, 317, 391, 343)
	confirmNo  = image.Rect(409, 317, 473, 343)
)

func (s *Session) confirmLayout() (box, yes, no image.Rectangle, art bool) {
	if s.edition.UsePanel && s.isImage("SYS_PANEL") && s.isImage("SYS_PANEL_Y1") && s.isImage("SYS_PANEL_N1") {
		p := s.edition.PanelOrigin
		return image.Rect(0, 0, 400, 140).Add(p), image.Rect(0, 0, 88, 35).Add(p.Add(s.edition.PanelYes)),
			image.Rect(0, 0, 88, 35).Add(p.Add(s.edition.PanelNo)), true
	}
	return confirmBox, confirmYes, confirmNo, false
}

func (s *Session) acceptConfirm() (core.Step, error) {
	action, before := s.ui.action, s.ui.confirmOf
	s.cancelConfirm()
	switch action {
	case actionExit:
		if err := s.writeProgress(); err != nil {
			return s.step, err
		}
		s.request("exit")
		s.step = core.StepFinished
		s.cutAudio()
	case actionTitle:
		return s.returnToTitle()
	case actionDelete:
		if before != nil && before.index > 0 {
			if err := s.store.Delete(uint32(before.index)); err != nil {
				return s.step, err
			}
			s.forgetThumbnails()
			s.dirty()
		}
	case actionOverwrite:
		if before != nil && before.index > 0 {
			id := uint32(before.index)
			s.dismissPanel()
			return s.step, s.saveLocked(id, "")
		}
	}
	return s.step, nil
}

func (s *Session) clickPanel(pt image.Point) (core.Step, error) {
	switch s.ui.kind {
	case panelMenu:
		bounds := s.menuBounds()
		if !pt.In(bounds) {
			s.dismissPanel()
			return s.step, nil
		}
		y := bounds.Min.Y + 3
		for _, row := range s.menuItems() {
			h := rowHeight(row)
			if pt.Y >= y && pt.Y < y+h && row.action != 0 {
				return s.action(row.action)
			}
			y += h
		}
	case panelRecollection:
		if err := s.clickRecollection(pt); err != nil {
			return s.step, err
		}
		return s.pump(defaultBudget)
	case panelRoute:
		if err := s.clickTree(pt); err != nil {
			return s.step, err
		}
		return s.pump(defaultBudget)
	case panelWorldMap:
		if err := s.clickWorldMap(pt); err != nil {
			return s.step, err
		}
		return s.pump(defaultBudget)
	case panelTournamentTraining:
		s.clickTournamentTraining(pt)
		return s.pump(defaultBudget)
	case panelNames:
		if err := s.clickNames(pt); err != nil {
			return s.step, err
		}
		return s.pump(defaultBudget)
	case panelSlots:
		return s.clickSlots(pt)
	case panelConfig:
		return s.step, s.clickConfig(pt)
	case panelBacklog:
		return s.step, s.clickBacklog(pt)
	case panelGallery:
		return s.step, s.clickGallery(pt)
	case panelPanic, panelGameStatus:
		s.dismissPanel()
	case panelConfirm:
		_, yes, no, _ := s.confirmLayout()
		if pt.In(yes) {
			return s.acceptConfirm()
		}
		if pt.In(no) {
			return s.backPanel()
		}
	}
	return s.step, nil
}

func (s *Session) openPanic() error {
	if s.appearance == nil {
		items, err := os.ReadDir(s.root)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.IsDir() || !strings.EqualFold(item.Name(), "panic.bmp") {
				continue
			}
			path := filepath.Join(s.root, item.Name())
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			cfg, err := bmp.DecodeConfig(f)
			if err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 4096 && cfg.Height <= 4096 {
				_, err = f.Seek(0, 0)
				if err == nil {
					s.appearance, err = bmp.Decode(f)
				}
			}
			_ = f.Close()
			if err != nil {
				return err
			}
			break
		}
	}
	if s.appearance != nil {
		s.generated["#panic"] = s.appearance
		s.openPanel(panelPanic)
	}
	return nil
}

const slotsPerPage = 20

func (s *Session) openSlots(save bool) {
	s.forgetThumbnails()
	s.openPanel(panelSlots)
	s.ui.save = save
	i := s.global.LastSlot
	if i == 0 || i > manualSlots {
		i = 1
	}
	s.ui.index = int(i)
	s.ui.page = (int(i) - 1) / slotsPerPage
}

func (s *Session) slotPage(delta int) {
	page := min(max(0, s.ui.page+delta), manualSlots/slotsPerPage-1)
	if page != s.ui.page {
		s.ui.page = page
		s.ui.index = 1 + page*slotsPerPage
		s.dirty()
	}
}

func slotRect(i int) image.Rectangle {
	// The original slot sheet is column-major: 10 rows in each of two
	// columns, 30 pixels apart. The grid is independent of page number.
	x, y := 42+(i%2)*300, 120+(i/2)*30
	return image.Rect(x, y, x+278, y+25)
}

var (
	slotDelete = image.Rect(396, 514, 472, 559)
	slotClose  = image.Rect(489, 514, 565, 559)
	slotApply  = image.Rect(582, 514, 658, 559)
)

func slotTab(page int) image.Rectangle {
	x := 37 + page*91
	return image.Rect(x, 49, x+88, 96)
}

func (s *Session) clickSlots(pt image.Point) (core.Step, error) {
	for i := 0; i < manualSlots/slotsPerPage; i++ {
		if pt.In(slotTab(i)) {
			s.slotPage(i - s.ui.page)
			return s.step, nil
		}
	}
	for i := 0; i < slotsPerPage; i++ {
		if pt.In(slotRect(i)) {
			s.ui.index = 1 + s.ui.page*slotsPerPage + i
			s.dirty()
			return s.step, nil
		}
	}
	slot := uint32(max(0, s.ui.index))
	switch {
	case pt.In(slotClose):
		return s.backPanel()
	case pt.In(slotDelete) && s.store.Exists(slot):
		s.confirm("選択したデータを削除しますか？", actionDelete)
	case pt.In(slotApply) && slot != 0:
		if s.ui.save {
			if s.store.Exists(slot) {
				s.confirm("上書きしてもよろしいですか？", actionOverwrite)
			} else {
				s.dismissPanel()
				return s.step, s.saveLocked(slot, "")
			}
		} else if s.slotAvailable(slot) {
			return s.loadLocked(slot)
		}
	}
	return s.step, nil
}

func (s *Session) forgetThumbnails() {
	clear(s.slotRows)
	for k := range s.generated {
		if strings.HasPrefix(k, "#slot-") {
			delete(s.generated, k)
			s.render.Forget(k)
		}
	}
}

func (s *Session) openBacklog() {
	s.openPanel(panelBacklog)
	s.ui.index = max(0, len(s.history)-1)
}

const backlogRows = 10

func (s *Session) scrollBacklog(delta int) {
	idx := min(max(0, s.ui.index+delta), max(0, len(s.history)-1))
	if idx != s.ui.index {
		s.ui.index = idx
		s.dirty()
	}
}

func (s *Session) clickBacklog(pt image.Point) error {
	if pt.X > 740 && pt.Y < 25 {
		s.dismissPanel()
		return nil
	}
	if pt.X >= 672 && pt.Y >= 17 && pt.Y < 589 && len(s.history) > 0 {
		s.ui.index = min(len(s.history)-1, max(0, (pt.Y-17)*len(s.history)/572))
		s.dirty()
		return nil
	}
	i := max(0, s.ui.index-backlogRows+1) + (pt.Y-27)/54
	if pt.Y >= 27 && i >= 0 && i <= s.ui.index && i < len(s.history) && s.history[i].Voice != "" {
		return s.playVoice(s.history[i].Voice)
	}
	return nil
}

func (s *Session) dragPanel(pt image.Point, prevY int) {
	switch s.ui.kind {
	case panelBacklog:
		delta := (prevY - pt.Y) / 12
		if delta == 0 && pt.Y != prevY {
			if pt.Y > prevY {
				delta = -1
			} else {
				delta = 1
			}
		}
		s.scrollBacklog(delta)
	case panelConfig:
		if err := s.adjustSlider(pt); err != nil {
			s.lastErr = err.Error()
		}
	case panelNone:
		if s.lastAuto && s.messageOpen {
			s.changeAutoSpeedAt(pt)
		}
	}
}

func (s *Session) clickQuick(pt image.Point) (bool, error) {
	if s.lastAuto && s.changeAutoSpeedAt(pt) {
		return true, nil
	}
	for _, button := range s.edition.QuickButtons {
		if pt.In(s.quickButtonBounds(button)) && s.quickButtonTexture(button, 0) != "" {
			_, err := s.action(button.Action)
			return true, err
		}
	}
	return false, nil
}

func slotLabel(i int, title string) string {
	text := fmt.Sprintf("%02d", i)
	if title != "" {
		text += "   " + title
	}
	return text
}
