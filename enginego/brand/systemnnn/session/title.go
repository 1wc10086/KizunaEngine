package session

import (
	"net/url"
	"strconv"
	"time"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type titleArt struct {
	x, y, count, speed, kind int
}

type titleButton struct {
	item      core.TitleMenuItem
	texture   *render.Texture
	states    [4]titleArt
	accent    string
	mode      int
	scenario  int
	sideways  bool
	miniKind  int
	invisible bool
}

type titleScreen struct {
	background      *game.Session
	image           *render.Texture
	config          map[string]string
	buttons         []titleButton
	script          string
	loop            bool
	elapsed         uint64
	hovered         string
	pressed         string
	fade            panelFade
	reveal          menuReveal
	revealFrom      uint64
	backgroundEnded bool
}

var _ core.TitleMenuExposer = (*Session)(nil)

func (s *Session) openTitle() {
	fields := uiConfig(s.engine.UIConfig("title"))
	if len(fields) == 0 {
		return
	}
	background, err := s.engine.NewMenuBackground()
	if err != nil {
		core.Logf("systemnnn: title background: %v", err)
		return
	}
	title := &titleScreen{background: background, config: fields}
	s.title = title
	s.engine.EnterTitle()
	s.syncStatusOverlays(nnnruntime.ModeTitle, true)
	title.readButtons(s)
	s.step = core.StepAwaitTitle
}

func (s *Session) configureTitleBackground() {
	title := s.title
	number, value := textlayout.Number, textlayout.Value
	title.loop = number(title.config, "backScriptLoopFlag", 0) != 0
	if number(title.config, "backScriptFlag", 0) != 0 {
		title.script = value(title.config, "backScriptName", "")
	}
	title.backgroundEnded = false
	title.background.StartUIBackground(title.script, int(nnnruntime.ModeTitle), false)
	if title.script != "" {
		title.background.StepUIBackground(game.DefaultInput(), title.loop, 1)
	} else {
		title.image = s.engine.UITexture(value(title.config, "filenameBG", "title_bg"))
	}
	bgm := number(title.config, "bgmNumber", 1)
	title.background.MenuMusic(bgm, number(title.config, "bgmLoop", 0),
		number(title.config, "bgmVolume", 0), number(title.config, "bgmFadeInTime", -1))
}

func (t *titleScreen) readButtons(s *Session) {
	fields := t.config
	number, value := textlayout.Number, textlayout.Value
	keys := [...]string{"start", "load", "settings", "extras", "exit"}
	labels := [...]string{"新游戏", "读取存档", "设置", "鉴赏", "退出"}
	basic := textlayout.Clamp(number(fields, "basicButtonNumber", len(keys)), 0, 64)
	modes := textlayout.Clamp(number(fields, "extModeNumber", 0), 0, 32)
	mode := textlayout.Clamp(int(s.engine.NamedVariable(value(fields, "extModeCheckVarName", ""), false, 0)), 0, modes)
	extra := 0
	if modes > 0 {
		extra = textlayout.Clamp(number(fields, "extButtonNumber", 1), 0, 64)
	}
	skinned := value(fields, "menu1Button1FileName", "") != "" ||
		fields["menu1button1printx"] != "" || fields["menu1button1printy"] != ""
	if !skinned {
		for i := 2; i <= basic+extra; i++ {
			if value(fields, "menu1Button"+strconv.Itoa(i)+"FileName", "") != "" {
				skinned = true
				break
			}
		}
	}
	w, h := 216, 42
	if skinned {
		w, h = 128, 16
	}
	x, y := (s.info.Width-w)/2, (s.info.Height-(basic+1)*h)/2
	if skinned {
		x, y = 0, 0
	}
	var art [4]titleArt
	var image string
	var horizontal bool
	nextX := number(fields, "menuNextX", 0)
	nextY := number(fields, "menuNextY", number(fields, "menu1Button1SizeY", h))
	anySave, lastSave := false, false
	load := readSlotsLayout(s.uiFields("load"), s.uiFields("dataFile"), s.uiFields("game"), false)
	last := s.slotUI().Selected
	for _, slot := range s.pcSlots(s.engine.Slots()) {
		anySave = anySave || slot.Exists && int(slot.Index) < load.pages*load.perPage()
		lastSave = lastSave || slot.Exists && !slot.Corrupt && int(slot.Index) == last
	}
	for i := 0; i < basic+extra; i++ {
		index := strconv.Itoa(i + 1)
		tag := "menu1Button" + index
		if i != 0 {
			x, y = x+nextX, y+nextY
			if i == 1 && !skinned {
				y += nextY
			}
		}
		x, y = number(fields, tag+"PrintX", x), number(fields, tag+"PrintY", y)
		w = textlayout.Clamp(number(fields, tag+"SizeX", w), 1, 4096)
		h = textlayout.Clamp(number(fields, tag+"SizeY", h), 1, 4096)
		if i == 0 {
			for state := range art {
				art[state] = titleArt{x: state * w, count: 1, speed: 1, kind: 1}
			}
		}
		image = value(fields, tag+"FileName", image)
		horizontal = number(fields, tag+"TateYoko", flag(horizontal)) != 0
		readTitleArt(fields, tag, &art)
		exists := number(fields, tag+"ExistFlag", flag(i < basic)) != 0
		enabled := number(fields, tag+"EnableFlag", flag(exists)) != 0
		buttonArt, buttonImage, sideways := art, image, horizontal
		buttonX, buttonY, buttonW, buttonH := x, y, w, h
		for variant := 1; variant <= mode; variant++ {
			tag = "menu" + strconv.Itoa(variant+1) + "Button" + index
			exists = number(fields, tag+"ExistFlag", flag(exists || i >= basic && variant == 1)) != 0
			enabled = number(fields, tag+"EnableFlag", flag(exists && (i >= basic || enabled))) != 0
			buttonX, buttonY = number(fields, tag+"PrintX", buttonX), number(fields, tag+"PrintY", buttonY)
			buttonW = textlayout.Clamp(number(fields, tag+"SizeX", buttonW), 1, 4096)
			buttonH = textlayout.Clamp(number(fields, tag+"SizeY", buttonH), 1, 4096)
			buttonImage = value(fields, tag+"FileName", buttonImage)
			sideways = number(fields, tag+"TateYoko", flag(sideways)) != 0
			readTitleArt(fields, tag, &buttonArt)
		}
		if !exists {
			continue
		}
		b := titleButton{states: buttonArt, accent: value(fields, tag+"AccelKey1", "")}
		b.item = core.TitleMenuItem{X: int32(buttonX), Y: int32(buttonY),
			Width: uint32(buttonW), Height: uint32(buttonH), Enabled: enabled}
		if i < len(keys) {
			b.item.Key, b.item.Label = keys[i], labels[i]
			if i == 1 && number(fields, "noSaveDataToMaskMenu", 0) != 0 && !anySave {
				b.item.Enabled = false
			}
			if i == 3 && s.engine.UIConfig("omake") == "" {
				b.item.Enabled = false
			}
		} else {
			b.item.Key, b.item.Label = "extra-"+index, "剧情"
			b.mode = number(fields, "basicButtonSpecialMode"+index, -1)
			b.scenario = -(i - len(keys) + 1)
			if i >= basic {
				b.mode = number(fields, "extButtonSpecialMode"+strconv.Itoa(i-basic+1), -1)
				b.scenario = i - len(keys) + 1
			}
			if b.mode > 49 {
				continue
			}
		}
		if raw := value(fields, tag+"Name", ""); raw != "" {
			b.item.Label = s.decodeGameText(raw)
		}
		if buttonImage != "" {
			b.texture = s.engine.UITexture(buttonImage)
		}
		b.sideways = sideways
		t.buttons = append(t.buttons, b)
		if i == 0 && !skinned {
			cont := core.TitleMenuItem{Key: "continue", Label: "继续游戏", X: b.item.X, Y: b.item.Y + int32(nextY),
				Width: b.item.Width, Height: b.item.Height, Enabled: lastSave}
			t.buttons = append(t.buttons, titleButton{item: cont})
		}
	}
	add := func(tag, key, label string, enabled bool) {
		atX, atY := number(fields, tag+"PrintX", -1), number(fields, tag+"PrintY", -1)
		if atX >= 0 && atY >= 0 {
			bounds := render.Rect{X: atX, Y: atY, Width: number(fields, "menu1Button1SizeX", 216), Height: number(fields, "menu1Button1SizeY", 52)}
			control := s.panelButton(fields, tag, label, bounds, nil)
			button := titleButton{texture: control.art, item: core.TitleMenuItem{Key: key, Label: control.label,
				X: int32(atX), Y: int32(atY), Width: uint32(control.bounds.Width), Height: uint32(control.bounds.Height), Enabled: enabled}}
			if control.buttonArt != nil {
				button.states, button.sideways = control.buttonArt.states, control.buttonArt.sideways
			}
			t.buttons = append(t.buttons, button)
		}
	}
	if skinned && number(fields, "EnableLastLoadButton", 0) > 0 {
		add("LastLoad", "continue", "读取上次存档", lastSave)
	}
	if skinned && number(fields, "EnableHTMLButton", 0) != 0 {
		add("HTML", "website", "官方网站", titleWebsite(fields) != "")
	}
	for _, entry := range s.miniEntries(fields, "title") {
		c := entry.control
		button := titleButton{texture: c.art, scenario: entry.index, miniKind: entry.kind, invisible: entry.area,
			item: core.TitleMenuItem{Key: miniTitleKey(entry.index), Label: c.label, Enabled: true,
				X: int32(c.bounds.X), Y: int32(c.bounds.Y), Width: uint32(c.bounds.Width), Height: uint32(c.bounds.Height)}}
		for i := range button.states {
			button.states[i] = titleArt{x: c.source.X, y: c.source.Y, count: 1, speed: 1, kind: 1}
		}
		t.buttons = append(t.buttons, button)
	}

}

func flag(value bool) int {
	if value {
		return 1
	}
	return 0
}

func readTitleArt(config map[string]string, tag string, states *[4]titleArt) {
	for i, state := range states {
		n := strconv.Itoa(i + 1)
		states[i] = titleArt{
			x:     textlayout.Number(config, tag+"PicSrcX"+n, state.x),
			y:     textlayout.Number(config, tag+"PicSrcY"+n, state.y),
			count: textlayout.Clamp(textlayout.Number(config, tag+"AnimePattern"+n, state.count), 1, 1024),
			speed: textlayout.Clamp(textlayout.Number(config, tag+"AnimeSpeed"+n, state.speed), 1, 1000),
			kind:  textlayout.Clamp(textlayout.Number(config, tag+"AnimeType"+n, state.kind), 0, 8),
		}
	}
}

func (s *Session) onTitle() bool { return s.title != nil && s.step == core.StepAwaitTitle }

func (s *Session) advanceTitle(elapsed uint32, input game.InputState) core.Step {
	t := s.title
	t.elapsed += uint64(elapsed)
	if t.fade.duration != 0 && t.elapsed >= uint64(t.fade.duration) {
		t.fade = panelFade{}
	}
	if t.script != "" && t.elapsed >= t.revealFrom {
		state := t.background.TickUIBackground(input, t.loop, elapsed)
		if state.Wait == game.WaitError {
			core.Logf("systemnnn: title script: %s", state.Error)
			t.script = ""
		}
		t.backgroundEnded = state.Wait == game.WaitEnded
	}
	restart := startupMode(textlayout.Value(t.config, "restartNextMode", ""))
	limit := textlayout.Number(t.config, "autoRestartTime", 0)
	if restart != nnnruntime.ModeTitle && t.controlsReady() && t.pressed == "" && t.hovered == "" &&
		(t.backgroundEnded && textlayout.Number(t.config, "scriptEndIsModeEnd", 0) != 0 ||
			limit > 0 && t.elapsed/uint64(max(1, t.background.FrameMS())) >= uint64(limit)) {
		s.startup = startupSequence{}
		s.enterStartup(restart)
		return s.step
	}
	return core.StepAwaitTitle
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.onTitle() {
		return nil
	}
	items := make([]core.TitleMenuItem, 0, len(s.title.buttons))
	for _, button := range s.title.buttons {
		items = append(items, button.item)
	}
	return items
}

func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.onTitle() {
		return s.step, nil
	}
	if !s.title.controlsReady() {
		// A title button can receive a tap before its animation enters the
		// logical canvas. Treat that tap as the original fade skip.
		if s.title.fade.skip || s.title.fade.duration == 0 {
			s.title.elapsed = max(s.title.elapsed, s.title.revealFrom)
			s.title.fade = panelFade{}
			s.title.reveal = menuReveal{}
			s.lastComposeValid = false
		}
		return s.step, nil
	}
	for _, button := range s.title.buttons {
		if button.item.Key == key && button.item.Enabled {
			return s.selectTitle(button)
		}
	}
	return s.step, nil
}

func (s *Session) selectTitle(button titleButton) (core.Step, error) {
	if button.miniKind != 0 {
		s.openMiniGame(button.scenario, button.miniKind, "title")
		return s.step, nil
	}
	switch button.item.Key {
	case "load":
		s.openSlots(false)
	case "continue":
		if index := s.slotUI().Selected; index >= 0 {
			return s.loadLocked(uint32(index))
		}
	case "website":
		if target := titleWebsite(s.title.config); target != "" {
			s.requestHost("url:" + target)
		}
	case "exit":
		s.requestHost(button.item.Key)
	case "settings":
		s.openSettings()
	case "extras":
		s.openGallery()
	case "start":
		return s.startStory("", 0), nil
	default:
		if button.mode > 0 {
			s.openTitleModal(nnnruntime.RuntimeMode(button.mode))
		} else {
			name := textlayout.Value(s.title.config, "extModeReturnVarName", "")
			return s.startStory(name, button.scenario), nil
		}
	}
	return s.step, nil
}

func titleWebsite(config map[string]string) string {
	raw := textlayout.Value(config, "HTMLaddr", "")
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	return parsed.String()
}

func (s *Session) openTitleModal(mode nnnruntime.RuntimeMode) {
	if mode == nnnruntime.ModeLoad || mode == nnnruntime.ModeSave {
		s.openSlots(mode == nnnruntime.ModeSave)
		return
	}
	if s.engine.OpenModal(mode, nnnruntime.ModeTitle, true) {
		s.step = mapWait(s.engine.State().Wait)
		s.presentOriginalView()
	}
}

func (s *Session) requestHost(request string) {
	s.hostRequest = request
	s.hostRequestSerial++
}

func (s *Session) startStory(variable string, value int) core.Step {
	s.retireTitle()
	if variable != "" {
		s.engine.SetStoryVariable(variable, int32(value))
	}
	s.lastTick = time.Now()
	return s.stepStory(game.InputState{ExpireChoices: true, PlayMovies: true}, 0)
}

func (s *Session) retireTitle() {
	if s.title == nil {
		return
	}
	_ = s.title.background.Close()
	s.title = nil
	s.startup = startupSequence{}
	s.stopTitleBGM = true
	s.lastComposeValid = false
}

func (t *titleScreen) revealFrame() int {
	if t.elapsed < t.revealFrom {
		return -1
	}
	return int((t.elapsed - t.revealFrom) / uint64(max(1, t.background.FrameMS())))
}

func (t *titleScreen) controlsReady() bool { return t.reveal.ready(t.revealFrame()) }

func (s *Session) prepareTitleEntrance() {
	t := s.title
	fade := makePanelFade(t.config, "enterFadeIn", s.frameMSLocked())
	if fade.duration > 0 {
		fade.before = s.capturePanelFrame(fade.color)
	}
	t.elapsed, t.fade, t.revealFrom = 0, fade, uint64(fade.duration)
	t.reveal = readMenuReveal(t.config)
}

func (s *Session) titlePointer(op uint32, x, y int32) (core.Step, error) {
	t := s.title
	t.hovered = ""
	for _, button := range t.buttons {
		item := button.item
		if item.Enabled && buttonHit(item, x, y) {
			t.hovered = item.Key
			if op == pointerTap {
				return s.selectTitle(button)
			}
			break
		}
	}
	if op == pointerPress {
		t.pressed = t.hovered
	} else if op == pointerRelease {
		t.pressed = ""
	}
	return s.step, nil
}

// The title preview can be reused after exiting a story, but starting a new
// story requires a fresh VM. A successful staged constructor owns the game
// only after it is ready, so a failed restart preserves the old session.
func (s *Session) returnToTitle() {
	if s.engine.UIConfig("title") == "" {
		return
	}
	engine, err := s.engine.NewStoryForTitle()
	if err != nil {
		core.Logf("systemnnn: restart title: %v", err)
		return
	}
	_ = s.engine.Close()
	s.engine = engine
	s.choiceUI = nil
	s.engine.ResetFramePacing()
	s.input = game.DefaultInput()
	s.haveReveal = false
	s.lastMessageRuns = messageRunKey{}
	s.lastComposeValid = false
	s.openTitle()
	if s.title != nil {
		s.enterStartup(nnnruntime.ModeTitle)
	}
}
