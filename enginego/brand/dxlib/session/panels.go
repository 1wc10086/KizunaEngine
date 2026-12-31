package session

import (
	"fmt"
	"image"
	"strings"
	"time"
	"unicode"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
	"kizuna/enginego/core/textcodec"
)

type panelKind byte

const (
	panelNone panelKind = iota
	panelMenu
	panelSettings
	panelName
	panelConfirm
	panelSlots
	panelGallery
	panelBacklog
	panelPanic
	panelSpecial
	panelStatus
	panelInfo
	panelNamePrompt
	panelHelp
)

type specialState struct {
	radar    stage.Radar
	board    *boardState
	nextTick time.Duration
}

type confirmation byte

const (
	confirmDismiss confirmation = iota
	confirmName
	confirmExit
	confirmTitle
	confirmSave
	confirmLoad
	confirmDelete
)

type panelState struct {
	kind                    panelKind
	resume                  core.Step
	start                   time.Duration
	permission, specialMode byte
	overlayMode             byte
	confirm                 confirmation
	prompt, edit            string
	parent                  *panelState

	saveMode   bool
	page, slot int
	gallery    galleryState
	backlog    int
	special    specialState
	help       string
}

func (s *Session) setPanel(kind panelKind) {
	if s.panel.kind == panelNone {
		s.panel.resume, s.panel.start = s.step, s.clock.now
	}
	s.panel.kind = kind
	s.step = core.StepAwaitSelect
	if kind == panelName || kind == panelConfirm {
		s.step = core.StepAwaitName
	}
	// panelNamePrompt stays in AwaitSelect on purpose: the visual state
	// reports it as AwaitingName (with the engine already drawing the plate),
	// but the script must stay suspended, since there is no yes/no answer
	// for it to resume on.
	s.dirty()
}

func (s *Session) closePanel() {
	old := s.panel
	if old.kind == panelNone {
		return
	}
	elapsed := max(0, s.clock.now-old.start)
	if s.waitUntil != 0 {
		s.waitUntil += elapsed
	}
	if s.autoAt != 0 {
		s.autoAt += elapsed
	}
	s.message.next += elapsed
	s.step = old.resume
	s.panel = panelState{permission: old.permission, specialMode: old.specialMode, overlayMode: old.overlayMode}
	s.dirty()
}

func (s *Session) confirm(action confirmation, prompt string) {
	if s.panel.kind != panelNone {
		parent := s.panel
		s.panel.parent = &parent
	}
	s.setPanel(panelConfirm)
	s.panel.confirm, s.panel.prompt = action, prompt
}

func (s *Session) confirmResult(yes bool) error {
	panel := s.panel
	if panel.parent != nil {
		s.panel, s.step = *panel.parent, core.StepAwaitSelect
		s.dirty()
	} else {
		s.closePanel()
	}
	if !yes {
		return nil
	}
	switch panel.confirm {
	case confirmName:
		s.setPanel(panelName)
		s.panel.edit = s.names[0]
	case confirmExit:
		if err := s.flushSaves(); err != nil {
			return err
		}
		s.request("exit")
	case confirmTitle:
		s.closeIfPanel()
		return s.returnTitle()
	case confirmSave:
		return s.saveSlotLocked(uint32(panel.slot), "")
	case confirmLoad:
		return s.loadSlotLocked(panel.slot)
	case confirmDelete:
		return s.deleteSlotLocked(panel.slot)
	}
	return nil
}

func (s *Session) closeIfPanel() {
	if s.panel.kind != panelNone {
		s.closePanel()
	}
}

func constrainName(value string) string {
	var out strings.Builder
	left := 8 // DxLib MakeKeyInput(8, true, false, false).
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsControl(r) {
			continue
		}
		b, err := textcodec.EncodeCP932(string(r))
		if err != nil || len(b) > left {
			break
		}
		left -= len(b)
		out.WriteRune(r)
	}
	return out.String()
}

func (s *Session) finishName(text string) error {
	if s.panel.kind != panelName && s.panel.kind != panelNamePrompt {
		return nil
	}
	if text = constrainName(text); text == "" {
		text = s.cfg.DefaultName
	}
	s.names[0] = text
	// The native screen edits the display name only. The old name must not
	// keep playing the voiced variants (voice files append X when the name
	// changed), so lineVoice is cleared too.
	if s.names[0] != s.cfg.DefaultName {
		s.lineVoice = ""
	}
	s.closePanel()
	s.saveSettings()
	return nil
}

func (s *Session) SetPromptText(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel.kind == panelName || s.panel.kind == panelNamePrompt {
		s.panel.edit = constrainName(text)
		s.dirty()
	}
}

func (s *Session) SubmitName(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel.kind != panelName && s.panel.kind != panelNamePrompt {
		return false
	}
	return s.finishName(text) == nil
}

func (s *Session) SubmitYesNo(yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panel.kind != panelConfirm {
		return false
	}
	if err := s.confirmResult(yes); err != nil {
		_, _ = s.fail(err)
		return false
	}
	return true
}

// promptRects lays the SYS_PANEL dialog out the way the native message box
// does: the plate is centred on the canvas and the two pill buttons (YES and
// NO) sit side by side under the plate, not at the plate's bottom corners.
// The art already carries the two pill variants (SYS_PANEL_Y1/N1 and the
// pressed Y2/N2).
func (s *Session) promptRects() (image.Rectangle, image.Rectangle, image.Rectangle) {
	size, _ := s.assetDimensions("SYS_PANEL")
	button, _ := s.assetDimensions("SYS_PANEL_Y1")
	origin := s.cfg.Size.Sub(size).Div(2)
	// The button pair is centred in the plate's lower half, 16 px above the
	// plate edge, with a gap of 16 px between the pills.
	gap := 16
	total := button.X*2 + gap
	left := image.Pt(origin.X+(size.X-total)/2, origin.Y+size.Y/2-button.Y/2+8)
	right := image.Pt(left.X+button.X+gap, left.Y)
	return image.Rectangle{Min: origin, Max: origin.Add(size)},
		image.Rectangle{Min: left, Max: left.Add(button)}, image.Rectangle{Min: right, Max: right.Add(button)}
}

func (s *Session) PromptDialog() core.PromptDialog {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	if p.kind != panelName && p.kind != panelNamePrompt && p.kind != panelConfirm {
		return core.PromptDialog{}
	}
	_, yes, no := s.promptRects()
	btn := func(id string, rect image.Rectangle) core.PromptButton {
		return core.PromptButton{ID: id, X: int32(rect.Min.X), Y: int32(rect.Min.Y), W: int32(rect.Dx()), H: int32(rect.Dy())}
	}
	if p.kind == panelName || p.kind == panelNamePrompt {
		return core.PromptDialog{Active: true, Prompt: "名前入力", Edit: p.edit, MaxLength: 8, DefaultButton: 1,
			Buttons: []core.PromptButton{btn(core.PromptButtonConfirm, yes), btn(core.PromptButtonCancel, no)}}
	}
	return core.PromptDialog{Active: true, YesNo: true, Prompt: p.prompt, DefaultButton: 1,
		Buttons: []core.PromptButton{btn(core.PromptButtonYes, yes), btn(core.PromptButtonNo, no)}}
}

func (s *Session) paintPrompt(f *layers.Frame) {
	r, yes, no := s.promptRects()
	if _, ok := s.pack.Stat(resource.Graphics, "SYS_PANEL"); ok {
		f.Add(layers.Sprite("SYS_PANEL", r.Min.X, r.Min.Y))
	} else {
		f.Add(layers.Rect(r, 0xf0252525))
	}
	for _, b := range []struct {
		r    image.Rectangle
		name string
	}{{yes, "SYS_PANEL_Y"}, {no, "SYS_PANEL_N"}} {
		variant := "1"
		if s.cursor.In(b.r) {
			variant = "2"
		}
		f.Add(layers.Sprite(b.name+variant, b.r.Min.X, b.r.Min.Y))
	}
	text := s.panel.prompt
	if s.panel.kind == panelName || s.panel.kind == panelNamePrompt {
		text = s.panel.edit
	}
	width := stage.CellCount(text) * s.cfg.Message.Pitch.X
	at := image.Pt(r.Min.X+(r.Dx()-width)/2, r.Min.Y+r.Dy()/2-s.cfg.FontSize/2)
	stage.AddText(f, text, at, s.cfg.FontSize, 0xffffffff)
}

// returnTitle is the native「タイトルへ戻る」. STITLE is split by the OPEN_1
// label: the first half is the opening logo sequence, the second half (from
// OPEN_1) is the title/menu loop that STOP/START would otherwise re-enter.
// The scenario state is torn down BEFORE starting the title script, because
// clearScenario resets the panel that the caller may still be closing, and
// the title script must see a clean visual/mix slate.
func (s *Session) returnTitle() error {
	if s.replay != nil {
		return s.endReplay()
	}
	if s.vm == nil {
		return errNotOpen
	}
	s.mix.stopAll()
	s.clearScenario()
	if err := s.vm.Start("STITLE:OPEN_1"); err != nil {
		return err
	}
	s.step = core.StepContinue
	s.dirty()
	return s.flushSaves()
}

func (s *Session) cancelPanel() error {
	switch s.panel.kind {
	case panelInfo:
		s.infoVisible = false
		s.closePanel()
		return nil
	case panelConfirm:
		return s.confirmResult(false)
	case panelSpecial:
		return s.cancelSpecial()
	case panelGallery:
		return s.closeGallery()
	case panelSettings:
		s.saveSettings()
	}
	s.closePanel()
	return nil
}

func (s *Session) clickPanel(at image.Point) error {
	switch s.panel.kind {
	case panelConfirm, panelName:
		_, yes, no := s.promptRects()
		if at.In(no) {
			return s.cancelPanel()
		}
		if at.In(yes) {
			if s.panel.kind == panelConfirm {
				return s.confirmResult(true)
			}
			return s.finishName(s.panel.edit)
		}
	case panelMenu:
		return s.clickMenu(at)
	case panelSettings:
		return s.clickSettings(at, false)
	case panelSlots:
		return s.clickSlots(at)
	case panelGallery:
		return s.clickGallery(at)
	case panelBacklog:
		return s.clickBacklog(at)
	case panelSpecial:
		return s.clickSpecial(at)
	case panelInfo:
		// The information window is a passive plate: any click dismisses it
		// (the native opens it with a click and closes it with the next one
		// or a right click).
		s.infoVisible = false
		s.closePanel()
	case panelNamePrompt:
		// OK confirms the edit, 戻る cancels it. Anywhere else on the plate
		// keeps the prompt open (the native screen does not close on a stray
		// click).
		_, okButton, backButton := s.promptRects()
		if at.In(okButton) {
			return s.finishName(s.panel.edit)
		}
		if at.In(backButton) {
			return s.cancelPanel()
		}
		return nil
	case panelPanic, panelHelp, panelStatus:
		s.closePanel()
	}
	return nil
}

func (s *Session) dragPanel(from, at image.Point) error {
	switch s.panel.kind {
	case panelSettings:
		return s.clickSettings(at, true)
	case panelBacklog:
		if delta := (from.Y - at.Y) / 10; delta != 0 {
			s.scrollBacklog(delta)
		}
	}
	return nil
}

func (s *Session) updatePanel() error {
	if s.panel.kind == panelSpecial {
		return s.updateSpecial()
	}
	return nil
}

// paintNamePrompt draws the native 名前入力 screen: the tinted panel plate
// with the two button graphics and the edited name (both display names are
// shown, since the script asks for 名前 and 名字 together).
func (s *Session) paintNamePrompt(f *layers.Frame) {
	// The native 名前入力 screen is the same SYS_PANEL plate with an OK /
	// 戻る pair (SYS_PANEL_O / SYS_PANEL_D) under it. Both display names are
	// edited in one box, so the current pair is printed as two rows and the
	// IME layer only keeps focus.
	r, okButton, backButton := s.promptRects()
	if _, ok := s.pack.Stat(resource.Graphics, "SYS_PANEL"); ok {
		f.Add(layers.Sprite("SYS_PANEL", r.Min.X, r.Min.Y))
	} else {
		f.Add(layers.Rect(r, 0xf0252525))
	}
	for _, b := range []struct {
		r    image.Rectangle
		name string
	}{{okButton, "SYS_PANEL_O"}, {backButton, "SYS_PANEL_D"}} {
		variant := "1"
		if s.cursor.In(b.r) {
			variant = "2"
		}
		if _, ok := s.pack.Stat(resource.Graphics, b.name+"1"); !ok {
			continue
		}
		f.Add(layers.Sprite(b.name+variant, b.r.Min.X, b.r.Min.Y))
	}
	at := image.Pt(r.Min.X+32, r.Min.Y+28)
	stage.AddText(f, s.names[0], at, s.cfg.FontSize, 0xffffffff)
	stage.AddText(f, s.names[1], at.Add(image.Pt(0, s.cfg.Message.Pitch.Y)), s.cfg.FontSize, 0xffffffcc)
}

func (s *Session) paintPanel(f *layers.Frame) {
	switch s.panel.kind {
	case panelConfirm, panelName:
		if s.panel.parent != nil && s.panel.parent.kind == panelSlots {
			s.paintSlots(f)
		}
		s.paintPrompt(f)
	case panelMenu:
		s.paintMenu(f)
	case panelSettings:
		s.paintSettings(f)
	case panelSlots:
		s.paintSlots(f)
	case panelGallery:
		s.paintGallery(f)
	case panelBacklog:
		s.paintBacklog(f)
	case panelSpecial:
		s.paintSpecial(f)
	case panelStatus:
		s.paintStatus(f)
	case panelInfo:
		s.paintInfo(f)
	case panelNamePrompt:
		s.paintNamePrompt(f)
	case panelHelp:
		f.Scene.Background(s.panel.help)
	}
}

// quickAvailable decides which strip button the pointer can hit. The strip
// is one shared asset set (SYS_QB01..09, QB10, QB11) for the scenario and the
// title screens; the native dispatcher hides entries per screen and per the
// script's UI lock (opcode 0x2d):
//
//	permission 0 free   — every button works
//	permission 1 locked — save/load and the strip's system entries are hidden
//	permission 2 cut    — the strip is reduced to the window/skip pair
//
// quickFlag is the active screen: 0 scenario, 1 title menu, 2 extra menu.
// The save/load entries belong to the scenario only, so they are hidden
// while a title or extra menu owns the strip.
func (s *Session) quickAvailable(index int) bool {
	if s.panel.kind != panelNone {
		return false
	}
	// The status screen only exists in PURE_GODDESS, and a held ESC must not
	// open it (the native key-latch test at 0x41422c).
	if index == 10 && (s.edition != "pure-goddess" || s.escPending) {
		return false
	}
	switch index {
	case 4, 6: // quick save (5), save screen (7)
		return s.panel.permission == 0 && s.quickFlag == 0
	case 5, 7: // quick load (6), load screen (8)
		return s.panel.permission <= 1 && s.quickFlag == 0
	case 8: // settings (9)
		return s.panel.permission <= 2
	case 9: // voice replay (10) — a scenario action, not a title one
		return s.quickFlag == 0
	}
	return true
}

// quickFlag mirrors the native 0x6d8a10 word. The title menu writes it (the
// title and extra screens each pick their own strip layout) and the strip
// teardown clears it. The scenario scripts themselves never set it, so it is
// derived from the active choice screen instead of guessed from a bare
// permission byte.
func (s *Session) syncQuickFlag() {
	flag := byte(0)
	if s.choice.hitmap != nil && s.choice.title {
		// TITLE_MAP's marker count selects the strip: the title uses one
		// layout, the extra menu another.
		flag = 1
		if len(s.choice.items) > 1 {
			flag = 2
		}
	}
	s.quickFlag = flag
}

// quickVariant picks the drawn frame: C while the mode is engaged, B while
// the cursor is over the button, A otherwise. Native 0x41c48b..0x41c4a5
// stores a per-button frame word (0x6ec3d8) with the same precedence.
func (s *Session) quickVariant(index int) byte {
	switch index + 1 {
	case 1:
		if s.skip || s.ctrlDown {
			return 'C'
		}
	case 4:
		if s.auto {
			return 'C'
		}
	}
	if s.cursor.In(s.quickRect(index)) {
		return 'B'
	}
	return 'A'
}

func (s *Session) quickRect(index int) image.Rectangle {
	for _, b := range s.quick {
		if b.Index == index {
			return b.Rect
		}
	}
	return image.Rectangle{}
}

// quickButton is the native action table at 0x41c512 (dispatch 0x41c50b) with
// the per-button preconditions folded in from 0x41c6aa..0x41c788. The shipped
// installs only populate 11 slots, so indices 12..15 have no asset and are
// never hit; index 16 is the title-strip entry and is unreachable here.
//
// The permission word (0x6d8a0c) is the script's UI lock from opcode 0x2d:
//
//	0 free   – every button works
//	1 locked – save/load and the strip's system entries are hidden
//	2 cut    – the strip is reduced to the window/skip pair
func (s *Session) quickButton(index int) error {
	switch index + 1 {
	case 1:
		// 0x41c556: toggles skip. The native flips its own flag and repaints
		// the strip's C frame immediately, so a click has visible feedback
		// even before the host's next state sample. The engine mirrors the
		// toggle locally AND tells the host, which keeps its toolbar in step
		// (the host then samples the same value back through the auto/skip
		// bits, so the two can never drift).
		s.skip = !s.skip
		if !s.skip {
			s.skipStop = false
		}
		s.dirty()
		if s.skip {
			s.request("skip:on")
		} else {
			s.request("skip:off")
		}
	case 2:
		// 0x41c5ff: hides the message window (0x6ec278) and yields a frame.
		// The native hides the whole strip with it; a later click anywhere
		// restores the window (advanceAt's hidden branch).
		s.hidden = true
		s.dirty()
	case 3:
		// 0x41c630: opens the backlog.
		s.toggleBacklog()
	case 4:
		// 0x41c63f: toggles auto. Same rationale as skip: flip locally so the
		// C art appears on this frame, and inform the host so its toolbar
		// state follows.
		s.auto = !s.auto
		s.autoAt = 0
		s.dirty()
		if s.auto {
			s.request("auto:on")
		} else {
			s.request("auto:off")
		}
	case 5:
		// 0x41c6aa: quick save. Requires permission == 0 and the scenario
		// strip (quickFlag 0); the native writer starts at slot 91 (0x5b) and
		// rolls the ring.
		if s.panel.permission == 0 && s.quickFlag == 0 {
			return s.quickSave()
		}
	case 6:
		// 0x41c70a: quick load. The reader takes the newest ring slot.
		if s.panel.permission <= 1 && s.quickFlag == 0 {
			return s.quickLoad()
		}
	case 7:
		// 0x41c72b: save screen. Requires permission == 0.
		if s.panel.permission == 0 && s.quickFlag == 0 {
			s.openSlots(true)
		}
	case 8:
		// 0x41c744: load screen. Requires permission <= 1.
		if s.panel.permission <= 1 && s.quickFlag == 0 {
			s.openSlots(false)
		}
	case 9:
		// 0x41c75b: settings. Requires permission <= 2.
		if s.panel.permission <= 2 {
			s.openSettings()
		}
	case 10:
		// 0x41c76b: replays the last voice line (0x6ec1ec).
		_, err := s.keyLocked('R')
		return err
	case 11:
		// 0x41c777: status screen (PURE_GODDESS only).
		_, err := s.showStatus(nil)
		return err
	case 16:
		// 0x41c783: panic/quit confirm. Only the title strip reaches it.
		if foldedGameFile(s.gameDir, "panic.bmp") != "" {
			s.setPanel(panelPanic)
		}
	}
	return nil
}

func (s *Session) paintQuick(f *layers.Frame) {
	for _, b := range s.quick {
		if !s.quickAvailable(b.Index) {
			continue
		}
		f.Add(layers.Sprite(stage.QuickAsset(b.Index, s.quickVariant(b.Index)), b.Rect.Min.X, b.Rect.Min.Y))
	}
}

// The in-game menu bar ("メニューバー") is a full-screen system screen, not a
// floating box: script opcode 0x03 hands the whole screen to the system UI
// (STITLE, SMP, SKDT and TXKST_01_01 all place 0x03 outside their branch
// bodies), and the native right click opens the same screen. The原始 art
// for the entries is script-driven (タイトルへ戻る / ゲーム終了 branch to
// STITLE's OPEN_1 and the exit request), so the entries are drawn with the
// game font over the L-PHONE sheet and the real save/settings screens open
// behind them.
var menuEntries = [...]struct {
	Label string
	Run   func(*Session) error
}{
	{"セーブ", func(s *Session) error { s.openSlots(true); return nil }},
	{"ロード", func(s *Session) error { s.openSlots(false); return nil }},
	{"設定", func(s *Session) error { s.openSettings(); return nil }},
	{"タイトルへ戻る", func(s *Session) error {
		s.confirm(confirmTitle, "タイトルへ戻りますか？")
		return nil
	}},
	{"ゲーム終了", func(s *Session) error {
		s.confirm(confirmExit, "ゲームを終了しますか？")
		return nil
	}},
}

// openMenu opens the menu bar. It is reachable from two sides: the script's
// 0x03 system-page instruction (executed while the VM is at Continue) and the
// native right click (while the scenario is at AwaitInput). A recollection
// has no menu, so the replay guard stays.
func (s *Session) openMenu() bool {
	if s.panel.kind != panelNone || s.replay != nil {
		return false
	}
	s.setPanel(panelMenu)
	return true
}

// menuWidgets lays the entries out as the original menu sheet: full-width
// horizontal bars stacked in the middle of the screen. SYS_SEL / SYS_SEL2 are
// exactly that bar (1280x40, a dark fill with a white top/bottom edge, and a
// lighter variant for the hovered row), so the bar size is taken from the art
// instead of being invented; only the column of labels is engine-drawn.
func (s *Session) menuWidgets() []image.Rectangle {
	bar, ok := s.assetDimensions("SYS_SEL")
	if !ok || bar.X <= 0 || bar.Y <= 0 {
		bar = image.Pt(s.cfg.Size.X, 40)
	}
	total := len(menuEntries) * bar.Y
	y := max(0, (s.cfg.Size.Y-total)/2)
	out := make([]image.Rectangle, len(menuEntries))
	for i := range out {
		top := y + i*bar.Y
		out[i] = image.Rect(0, top, s.cfg.Size.X, top+bar.Y)
	}
	return out
}

func (s *Session) paintMenu(f *layers.Frame) {
	// The native menu is the game scene dimmed, with one full-width bar per
	// entry. SYS_SEL is the resting bar and SYS_SEL2 the highlighted one; the
	// labels are drawn with the system font (18 px, the _CONFIG FontSize).
	f.Scene.Background(s.visual.background)
	f.Add(layers.Rect(image.Rectangle{Max: s.cfg.Size}, 0x88000000))
	f.Text = f.Text[:0]
	size := s.cfg.FontSize
	if size <= 0 {
		size = 18
	}
	for i, r := range s.menuWidgets() {
		hover := s.cursor.In(r)
		name := "SYS_SEL"
		if hover {
			name = "SYS_SEL2"
		}
		if _, ok := s.assetDimensions(name); ok {
			l := layers.Sprite(name, r.Min.X, r.Min.Y)
			l.W, l.H = r.Dx(), r.Dy()
			f.Add(l)
		} else {
			color := uint32(0xe0202020)
			if hover {
				color = 0xe05a5a5a
			}
			f.Add(layers.Rect(r, color))
		}
		stage.AddText(f, menuEntries[i].Label, image.Pt(r.Min.X+64, (r.Min.Y+r.Max.Y-size)/2), size, 0xffffffff)
	}
}

func (s *Session) clickMenu(at image.Point) error {
	for i, r := range s.menuWidgets() {
		if !at.In(r) {
			continue
		}
		s.closePanel()
		return menuEntries[i].Run(s)
	}
	s.closePanel()
	return nil
}

func (s *Session) openHelp(page byte) error {
	// The 2011 builds return immediately before the legacy help-page body.
	// In particular SORETUMA executes @help 2 on the quit branch.
	if page <= 3 {
		return nil
	}
	return fmt.Errorf("invalid native help page %d", page)
}
