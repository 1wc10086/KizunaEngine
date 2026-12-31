package session

import (
	"os"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

var camoSettingsTabs = [...]string{"メッセージ", "サウンド", "セーブ・ロード", "システム", "戻る"}

type camoOption struct {
	key, name string
	x, y, width int
}

var camoMessageOptions = [...]camoOption{
	{"shadow", "文字に影を付ける", 104, 241, 157},
	{"skip-unread", "未読文章をスキップする", 446, 509, 205},
	{"skip-choice", "選択またはマップ選択後スキップを継続する", 446, 547, 348},
	{"skip-voice", "スキップ中、音声を消去する", 446, 585, 228},
	{"skip-effects", "スキップ中、効果音を消去する", 446, 623, 245},
}

var camoSaveOptions = [...]camoOption{
	{"thumb", "セーブ時サムネイルを作成する", 104, 241, 250},
	{"history", "メッセージ履歴をセーブする", 104, 279, 234},
	{"autosave", "選択肢が表示する時に自動でセーブする", 446, 241, 316},
	{"ask-quick-save", "クイックセーブする時に確認する", 845, 241, 266},
	{"ask-quick-load", "クイックロードする時に確認する", 845, 279, 266},
}

type camoSettings struct {
	SkipUnread  bool
	SkipChoice  bool
	SkipVoice   bool
	SkipEffects bool
	Shadow      bool
	AutoSave    bool
	ConfirmSave bool
	ConfirmLoad bool
	History     bool
	Thumbnail   bool
	TextSpeed   int
	Transparency *int
	PlateColor    uint32
	RightMenu   bool
	HideName    bool
	FreezeAnimation bool
	FreezeChoice bool
	DisableEffects bool
}

var defaultCamoSettings = camoSettings{
	Shadow: true, AutoSave: true, ConfirmSave: true, ConfirmLoad: true, History: true, Thumbnail: true,
	TextSpeed: 1, RightMenu: true,
}

var camoTextSpeeds = [...]time.Duration{42*time.Millisecond, 18*time.Millisecond, 10*time.Millisecond, 0}

func (s *Session) loadCamoPlate() {
	s.camoDialoguePlate, s.camoChoicePlate = nil, nil
	s.camoSettings.PlateColor, s.vrmOpacity = 0, 153
	data, err := readSlotBytes(filepath.Join(s.root, "Save", "env.ini"), 1<<20)
	if s.mapStyle != nil {
		s.initCamoColors(data)
	}
	if err == nil {
		if color, transparency, ok := format.EnvironmentMessagePlate(data); ok {
			s.camoSettings.PlateColor, s.vrmOpacity = color, transparency
		}
	}
}

func (s *Session) loadCamoSettings() {
	s.camoSettings = defaultCamoSettings
	for i, interval := range s.textIntervals() {
		if s.vrmTextInterval == interval {
			s.camoSettings.TextSpeed = i
			break
		}
	}
	s.camoSettings.TextSpeed = min(len(camoTextSpeeds)-1, max(0, s.camoSettings.TextSpeed))
	s.vrmTextInterval = s.textIntervals()[s.camoSettings.TextSpeed]
	s.loadCamoPlate()
}

func (s *Session) saveCamoSettings() error {
	s.invalidate()
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !format.SetCamoDisplay(data, s.camoSettings.TextSpeed+1, s.vrmOpacity) {
		return nil
	}
	if s.mapStyle != nil {
		format.SetCamoColors(data, s.camoColorValues())
	}
	return writeSaveAtomically(path, data)
}

func (s *Session) camoSetting(key string) *bool {
	switch key {
	case "cut-voice":
		return &s.advanced.cutVoice
	case "hide-replay":
		return &s.advanced.hideReplay
	case "loop":
		return &s.advanced.loop
	case "antialias":
		return &s.advanced.antialias
	case "hide-startup":
		return &s.advanced.hideStartup
	case "shadow":
		return &s.camoSettings.Shadow
	case "skip-unread":
		return &s.camoSettings.SkipUnread
	case "skip-choice":
		return &s.camoSettings.SkipChoice
	case "skip-voice":
		return &s.camoSettings.SkipVoice
	case "skip-effects":
		return &s.camoSettings.SkipEffects
	case "thumb":
		return &s.camoSettings.Thumbnail
	case "history":
		return &s.camoSettings.History
	case "autosave":
		return &s.camoSettings.AutoSave
	case "ask-quick-save":
		return &s.camoSettings.ConfirmSave
	case "ask-quick-load":
		return &s.camoSettings.ConfirmLoad
	case "freeze-animation":
		return &s.camoSettings.FreezeAnimation
	case "freeze-choice":
		return &s.camoSettings.FreezeChoice
	case "disable-effects":
		return &s.camoSettings.DisableEffects
	case "hide-name":
		return &s.camoSettings.HideName
	}
	return nil
}

var camoVolumeControls = [...]vrmVolume{{"bgm", "BGM", 241}, {"effects", "効果音", 346}, {"voice", "音声", 451}}

func (s *Session) camoSettingsButtons() []vrmButton {
	buttons := make([]vrmButton, 0, 19)
	for i, label := range camoSettingsTabs {
		x := 381 + i*123
		key := "setting-tab:" + strconv.Itoa(i)
		if i == len(camoSettingsTabs)-1 {
			key = "back"
			x = 1035
		}
		button := camoAt(key, label, "setting_ボタン_"+label, "on", "on", "click", image.Rect(x, 0, x+123, 157))
		button.backdrop = true
		buttons = append(buttons, button)
	}
	// The checkbox table stores the label anchor and a separate checkbox
	// origin at (-6,-3). Include both in the hit region and draw each once.
	options := func(items []camoOption) {
		for _, item := range items {
			buttons = append(buttons, s.camoCheckButton("setting:"+item.key, item.name, item.x, item.y, item.width))
		}
	}
	switch s.vrmSettingsTab {
	case 0:
		options(camoMessageOptions[:])
		if s.mapStyle != nil {
			buttons = appendCamoColors(buttons)
		}
		for i, name := range [...]string{"遅い", "普通", "速い", "瞬間"} {
			x := 510 + i*60
			if s.desktopDialogs() {
				// Native desktop trackbars put the fastest value on the left.
				name = [...]string{"最速", "速い", "普通", "遅い"}[i]
			}
			buttons = append(buttons, vrmButton{key: "text-speed:"+strconv.Itoa(i), label: name, enabled: true,
				rect: image.Rect(x, 302, x+60, 336)})
		}
		buttons = append(buttons, vrmButton{key: "opacity-level", label: "透明度", enabled: true, rect: image.Rect(884, 500, 1124, 534)})
	case 1:
		if s.summer {
			buttons = append(buttons, s.summerSoundButtons()...)
		} else if s.mapStyle != nil {
			buttons = append(buttons, s.mapSoundButtons()...)
		}
		for _, control := range camoVolumeControls {
			buttons = append(buttons,
				vrmButton{key: "volume:"+control.key, label: control.label, enabled: true, rect: image.Rect(s.camoBarX(control.key)-20, control.y+21, s.camoBarX(control.key)+220, control.y+55)},
				s.camoCheckButton("mute:"+control.key, control.label, 89, control.y, 69))
		}
	case 2:
		options(camoSaveOptions[:])
	case 3:
		buttons = append(buttons,
			camoAt("right-action:menu", "メニュー表示", "setting_メニュー表示", "", "on", "on", image.Rect(94, 466, 215, 487)),
			camoAt("right-action:hide", "ウインドウ消去", "setting_ウインドウ消去", "", "on", "on", image.Rect(237, 466, 373, 487)))
		options([]camoOption{
			{"freeze-animation", "アニメーションを停止する", 425, 241, 222},
			{"freeze-choice", "選択肢表示中のアニメーションを停止する", 425, 279, 334},
			{"disable-effects", "画面エフェクトを使用しない", 425, 466, 239},
			{"hide-name", "名前変更ダイアログを表示しない", 817, 241, 268},
		})
	}
	if s.desktopDialogs() {
		switch s.vrmSettingsTab {
		case 0:
			options([]camoOption{
				{"antialias", "文字にアンチエイリアスを使用する", 104, 280, 293},
				{"cut-voice", "次のメッセージへ進むとき音声を消去する", 446, 212, 353},
				{"hide-replay", "音声再生時にメッセージウィンドウを消去する", 446, 248, 377},
			})
			for i := 0; i <= 4; i++ {
				x := 510+i*48
				buttons = append(buttons, vrmButton{key: "wait-step:"+strconv.Itoa(i), label: strconv.Itoa(i),
					enabled: true, rect: image.Rect(x, 391, x+48, 425)})
			}
		case 1:
			options([]camoOption{{"loop", "音声をループして再生", 89, 559, 226}})
		case 3:
			buttons = s.desktopSystemButtons(buttons)
			options([]camoOption{{"hide-startup", "起動設定ダイアログを表示しない", 94, 241, 294}})
			for i := 0; i <= 3; i++ {
				x := 425+i*66
				buttons = append(buttons, vrmButton{key: "effect-step:"+strconv.Itoa(3-i), label: strconv.Itoa(i+1),
					enabled: !s.camoSettings.DisableEffects, rect: image.Rect(x, 548, x+66, 582)})
			}
		}
	}
	reset := [...]image.Point{{X: 260, Y: 467}, {X: 260, Y: 642}, {X: 1063, Y: 612}, {X: 1056, Y: 340}}[s.vrmSettingsTab]
	buttons = append(buttons, camoAt("reset-settings", "デフォルトに戻す", "setting_デフォルトに戻す", "", "on", "on",
		image.Rect(reset.X, reset.Y, reset.X+117, reset.Y+21)))
	return buttons
}

func (s *Session) camoCheckButton(key, label string, x, y, width int) vrmButton {
	return vrmButton{key: key, label: label, enabled: true,
		rect: image.Rect(x-6, y-3, x+width, y+21)}
}

func (s *Session) drawCamoCheck(button vrmButton, checked bool) {
	x, y := button.rect.Min.X, button.rect.Min.Y
	label := "setting_" + button.label
	if s.menuHover == button.key {
		label += "on"
	}
	// The label sprite already includes the empty square. The separate
	// check art overlaps it at the second anchor from the native table.
	s.vrmAt(label+".alp", x+6, y+3)
	mark := "gui_チェックボックスoff.alp"
	if checked {
		mark = "gui_チェックボックスon.alp"
	}
	s.vrmAt(mark, x, y)
}

func (s *Session) drawCamoSettings() {
	if s.desktopDialogs() {
		s.frame.Clear(0xffe5ebf3)
		r := s.settingsRect(image.Rect(54, 176, 1226, 688))
		s.desktopPanel(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y)
		s.settingsText("設定", 92, 103, 32, desktopInk)
		if s.vrmSettingsTab == 3 {
			s.settingsText("エフェクトの速度　速い ～ 遅い", 425, 531, 16, desktopInk)
			s.settingsText("選択肢の設定", 817, 411, 18, desktopInk)
			s.settingsText("挿入", 817, 450, 16, desktopInk)
			s.settingsText("フェラチオ", 817, 520, 16, desktopInk)
		}
		if s.vrmSettingsTab == 0 {
			s.drawCamoColors()
			s.settingsText("テキストの待ち時間　短い ～ 長い", 465, 373, 16, desktopInk)
			s.settingsText("文字表示速度", 513, 282, 17, desktopInk)
			s.settingsText("透明度", 904, 486, 17, desktopInk)
			for _, g := range camoColors {
				s.settingsText(g.label, g.x, g.y-24, 16, desktopInk)
			}
		}
		return
	}
	panes := [...]string{"メッセージ", "サウンド", "セーブ・ロード", "システム"}
	s.vrmSprite("setting_" + panes[s.vrmSettingsTab] + "画面.alp")
	if s.mapStyle != nil {
		switch s.vrmSettingsTab {
		case 0:
			s.drawCamoColors()
		case 3:
			mode := "ウインドウ"
			if s.camoPopupFullscreen {
				mode = "フルスクリーン"
			}
			s.vrmText(mode, 249, 318, 17, 0xff632b43)
			s.vrmText(s.vrmLastName, 840, 332, 20, 0xff632b43)
			s.vrmText(s.vrmFirstName, 1014, 332, 20, 0xff632b43)
		}
	}
	for _, button := range s.camoSettingsButtons() {
		key, value, _ := strings.Cut(button.key, ":")
		switch key {
		case "setting":
			if setting := s.camoSetting(value); setting != nil {
				s.drawCamoCheck(button, *setting)
			}
		case "speaker":
			i, _ := strconv.Atoi(value)
			enabled := !s.audio.island.muted[i]
			s.drawCamoCheck(button, enabled)
			if s.mapStyle != nil {
				portrait := "setting_" + button.label + "キャラ"
				if !enabled {
					portrait += "off"
				}
				s.vrmAt(portrait+".alp", 1060, 230+i*87)
			}
		case "mute":
			s.drawCamoCheck(button, s.originalVolume(value) > 0)
		case "right-action":
			if s.camoSettings.RightMenu == (value == "menu") {
				s.vrmAt("setting_●ラジオボタン.alp", button.rect.Min.X+1, button.rect.Min.Y+2)
			}
		case "volume":
			level := s.originalVolume(value)
			if s.vrmPressed == button.key {
				level = s.vrmVolumeDrag
			}
			y := button.rect.Min.Y + 17
			x := s.camoBarX(value)
			s.vrmAt("setting_バー_線.alp", x, y-3)
			s.vrmAt(s.camoSliderMark(button.key), x-20+level*2, y-17)
			s.vrmText(strconv.Itoa(level), x+207, y+8, 16, 0xff632b43)
		case "text-speed":
			i, _ := strconv.Atoi(value)
			if i == 0 {
				s.vrmAt("setting_バー_線.alp", 530, 316)
			}
			if i == s.camoSettings.TextSpeed {
				s.vrmAt(s.camoSliderMark(button.key), 510+i*200/(len(camoTextSpeeds)-1), 302)
			}
		case "opacity-level":
			s.vrmAt("setting_バー_線.alp", 904, 517)
			s.vrmAt(s.camoSliderMark(button.key), 884+s.vrmOpacity*200/256, 503)
		case "windowed", "fullscreen":
			s.vrmText(button.label, button.rect.Min.X, button.rect.Min.Y+22, 19, 0xff632b43)
		}
	}
}

func (s *Session) camoSliderMark(key string) string {
	if s.vrmPressed == key {
		return "setting_バー_●on.alp"
	}
	return "setting_バー_●.alp"
}

func (s *Session) activateCamoSettings(key string) (core.Step, error) {
	group, value, _ := strings.Cut(key, ":")
	switch group {
	case "back", "cancel":
		s.stopSample()
		return s.openSystemMenu()
	case "name-change":
		s.vrmNameFirst, s.vrmNameLast = s.vrmFirstName, s.vrmLastName
		s.setMenu(menuName)
		return s.step, nil
	case "scene-pref":
		return s.step, s.scenePreference(value)
	case "sample":
		s.playSample(value)
		return s.step, nil
	case "wait-step", "effect-step":
		i, err := strconv.Atoi(value)
		if err != nil || i < 0 || i > 4 || !s.desktopDialogs() {
			return s.step, nil
		}
		if group == "wait-step" {
			s.advanced.wait = i
			return s.step, s.saveAdvanced("wait")
		}
		if i <= 3 {
			s.advanced.effectSpeed = i
			return s.step, s.saveAdvanced("effect-speed")
		}
	case "setting-tab":
		s.stopSample()
		i, err := strconv.Atoi(value)
		if err != nil || i < 0 || i >= 4 {
			return s.step, nil
		}
		s.vrmSettingsTab = i
	case "setting":
		if value == "loop" {
			s.stopSample()
			s.stopLineVoice()
		}
		if option := s.camoSetting(value); option != nil {
			*option = !*option
		}
		if s.desktopDialogs() {
			return s.step, s.saveAdvanced(value)
		}
		return s.step, s.saveCamoSettings()
	case "right-action":
		s.camoSettings.RightMenu = value == "menu"
		if s.desktopDialogs() {
			return s.step, s.saveAdvanced("right-click")
		}
		return s.step, s.saveCamoSettings()
	case "text-speed":
		i, err := strconv.Atoi(value)
		if err != nil || i < 0 || i >= len(camoTextSpeeds) {
			return s.step, nil
		}
		s.camoSettings.TextSpeed = i
		s.vrmTextInterval = s.textIntervals()[i]
		return s.step, s.saveCamoSettings()
	case "speaker":
		s.stopSample()
		return s.step, s.toggleSummerVoice(value)
	case "mute":
		s.stopSample()
		level := s.originalVolume(value)
		if level == 0 {
			level = s.vrmUnmuted[value]
			if level == 0 {
				level = 100
			}
		} else {
			s.vrmUnmuted[value], level = level, 0
		}
		return s.step, s.writeOriginalVolume(value, level)
	case "reset-settings":
		s.stopSample()
		if s.desktopDialogs() && s.vrmSettingsTab != 1 {
			return s.step, s.resetDesktopPage()
		}
		if s.mapStyle != nil && s.vrmSettingsTab == 1 {
			if s.desktopDialogs() {
				s.stopLineVoice()
				s.advanced.loop = false
				if err := s.saveAdvanced("loop"); err != nil {
					return s.step, err
				}
			}
			return s.step, s.resetGroupedSound()
		}
		if s.mapStyle != nil && s.vrmSettingsTab == 0 {
			s.initCamoColors(nil)
			return s.step, s.saveCamoSettings()
		}
		s.camoSettings = defaultCamoSettings
		s.loadCamoPlate()
		s.vrmTextInterval = s.textIntervals()[s.camoSettings.TextSpeed]
		if err := s.setMixer(mixerSettings{BGM: 100, Effects: 100, Voice: 100}); err != nil {
			return s.step, err
		}
		return s.step, s.saveCamoSettings()
	case "windowed", "fullscreen":
		s.camoPopupFullscreen = key == "fullscreen"
		request := "fullscreen:off"
		if key == "fullscreen" {
			request = "fullscreen:on"
		}
		s.raiseHostRequest(request)
	}
	s.invalidate()
	return s.step, nil
}
