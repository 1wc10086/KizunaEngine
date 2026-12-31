package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/core"
)

const (
	camoPrologueVar  = 10
	camoPrologueWord = 0
)

// This edition uses a separate title and prologue chooser. Both sets of
// sprites carry their hit rectangles, so the engine and Flutter agree on
// which column was selected without maintaining a second coordinate table.
func (s *Session) camoScreen() bool {
	return s.camoUI && s.screen != menuNone
}

// This order is prog_result's order in the prologue's script.
var camoCharacters = [...]string{"彩葉", "透子", "琉奈", "碧衣"}

func (s *Session) camoButtons() []vrmButton {
	if s.vrmConfirm != "" {
		if camoQuickDialog(s.vrmConfirm) != "" {
			return camoSlotConfirmButtons("confirm-yes")
		}
		if s.vrmConfirm == "version" {
			return []vrmButton{
				camoAt("cancel", "ＯＫ", "dialog_ＯＫ", "", "on", "click", image.Rect(705, 373, 834, 459)),
			}
		}
		left, right := camoConfirmButtons()
		return []vrmButton{
			camoAt("confirm-yes", "はい", "dialog_はい", "", "on", "click", left),
			camoAt("cancel", "いいえ", "dialog_いいえ", "", "on", "click", right),
		}
	}
	switch s.screen {
	case menuNone:
		return s.camoStoryButtons()
	case menuSystem:
		return s.camoPopupButtons(false)
	case menuCamoTitlePopup, menuCamoGalleryPopup:
		return s.camoPopupButtons(true)
	case menuBacklog:
		return s.camoLogButtons()
	case menuStartupName, menuName:
		return s.camoNameButtons()
	case menuSave, menuLoad:
		return s.camoSlotButtons()
	case menuSettings:
		return s.camoSettingsButtons()
	case menuCG, menuScenes, menuMusic, menuViewer:
		return s.camoGalleryButtons()
	case menuCamoMap:
		return s.camoMapButtons()
	}
	if s.screen == menuCamoCharacter {
		buttons := make([]vrmButton, 0, len(camoCharacters))
		for i, name := range s.camoPrologueCast() {
			if s.params != nil && s.params.Width == 1024 {
				idle, hover := "選択肢", "カーソル"
				if s.mapStyle == &officeMap || s.mapStyle == &milkMap {
					hover = "ターゲット"
				}
				if s.mapStyle == &beachMap {
					idle = "選択枝"
				}
				buttons = append(buttons, vrmStates(strconv.Itoa(i), name, "キャラ選択　"+name, idle, hover, "クリック", "", true))
				continue
			}
			buttons = append(buttons, vrmStates(strconv.Itoa(i), name,
				"キャラ選択　"+name+"　", "ノーマル", "カーソル", "クリック", "", true))
		}
		return buttons
	}
	if s.screen == menuTitle && s.vfs != nil && s.vfs.HasEntry("vrm.arc", "タイトル画面ターゲットはじめ.alp") {
		return s.embeddedTitleButtons(false)
	}
	type titleButton struct {
		key, label, sprite string
		enabled            bool
	}
	items := []titleButton{
		{"start", "はじめから", "はじめ", true},
		{"load", "つづきから", "つづき", true},
		{"extras", "オプション", "オプシ", true},
		{"quit", "終わる", "終わる", true},
		{"title-menu", "メニュー", "メニュ", true},
	}
	// The two title pages reuse the same four button coordinates.
	if s.screen == menuCamoExtras {
		items = []titleButton{
			{"cg", "CG鑑賞", "ＣＧ鑑", len(s.params.CgGroups) > 0},
			{"scenes", "シーン鑑賞", "シーン", len(s.params.SceneEntries) > 0},
			{"music", "音楽鑑賞", "音楽鑑", len(s.musicTracks) > 0},
			{"title", "戻る", "戻る", true},
			{"title-menu", "メニュー", "メニュ", true},
		}
	}
	buttons := make([]vrmButton, 0, len(items))
	for _, item := range items {
		stem := "タ画面" + item.sprite
		button := vrmStates(item.key, item.label, stem, "", "on1", "on2", "", item.enabled)
		button.base = stem + ".alp"
		buttons = append(buttons, button)
	}
	return buttons
}

// Native AP sprites without a stored offset are placed by the dialog.
func camoAt(key, label, stem, normal, target, click string, rect image.Rectangle) vrmButton {
	button := vrmStates(key, label, stem, normal, target, click, "", true)
	if normal == "" {
		button.base = stem + ".alp"
	}
	button.rect, button.drawAt = rect, true
	return button
}

// Several screens bake the normal button into the backdrop. Use the hover
// sprite to derive the hit rectangle while leaving the backdrop visible.
func camoHot(key, label, stem, target, click string, enabled bool) vrmButton {
	button := vrmStates(key, label, stem, target, target, click, "", enabled)
	button.backdrop = true
	return button
}

func (s *Session) activateCamoButton(key string, x int32) (core.Step, error) {
	group, value, _ := strings.Cut(key, ":")
	switch group {
	case "choice":
		return s.playCamoChoice(key)
	case "map":
		index, err := strconv.Atoi(value)
		if err == nil && s.screen == menuCamoMap && index >= 0 && index <= len(s.camoMapCast()) {
			if background, names, _ := s.legacyPickerArt(); background != "" {
				if index >= len(names) {
					return s.step, nil
				}
				if background == "キャラ選択.bmp" {
					if err := s.selectLegacyEvent(index); err != nil {
						return s.step, err
					}
				}
				return s.finishCamoPicker(index)
			}
			if index != len(s.camoMapCast()) {
				if _, present := s.camoMapPosition(index); !present {
					return s.step, nil
				}
			}
			return s.finishCamoPicker(index)
		}
	case "log-up", "log-down":
		delta := 1
		if group == "log-down" {
			delta = -1
		}
		s.scrollCamoLog(delta)
		return s.step, nil
	case "log-voice":
		index, err := strconv.Atoi(value)
		if err == nil && index >= 0 && index < len(s.vrmBacklogVoices) {
			s.playLineVoice(s.vrmBacklogVoices[index], s.advanced.loop)
		}
		return s.step, nil
	case "volume":
		return s.step, s.writeOriginalVolume(value, s.volumeAtKey(key, x))
	case "color":
		s.setCamoColor(key, x)
		return s.step, s.saveCamoSettings()
	case "opacity-level":
		transparency := s.opacityAt(x)
		s.vrmOpacity, s.camoSettings.Transparency = transparency, &transparency
		return s.step, s.saveCamoSettings()
	}
	if s.screen == menuCamoCharacter {
		index, err := strconv.Atoi(key)
		if err == nil && index >= 0 && index < len(s.camoPrologueCast()) {
			return s.finishCamoPicker(index)
		}
	}
	if s.vrmConfirm != "" {
		action := s.vrmConfirm
		s.vrmConfirm = ""
		s.invalidate()
		if camoQuickDialog(action) != "" && s.screen == menuSystem {
			s.resumeVRMStory()
		}
		if key != "confirm-yes" {
			return s.step, nil
		}
		switch action {
		case "quit":
			s.raiseHostRequest("exit")
		case "title":
			s.showTitle()
		case "quick-save":
			return s.step, s.Save(s.nextRotatingSlot(quickSlotBase), "クイックセーブ")
		case "quick-load":
			if slot, ok := s.latestQuickSlot(); ok {
				return s.Load(slot)
			}
			s.hasQuickSlots = false
		}
		return s.step, nil
	}
	switch s.screen {
	case menuStartupName, menuName:
		return s.activateCamoName(key)
	case menuSave, menuLoad:
		return s.activateCamoSlot(key)
	case menuSettings:
		return s.activateCamoSettings(key)
	case menuCG, menuScenes, menuMusic, menuViewer:
		return s.activateCamoGallery(key)
	case menuCamoGalleryPopup:
		switch key {
		case "cg", "scenes", "music":
			return s.activateCamoGallery(key)
		case "gallery-list":
			s.closeCamoGalleryPopup()
			return s.activateCamoGallery("back")
		case "title":
			s.showTitle()
			return s.step, nil
		}
	}
	switch key {
	case "start":
		if !s.camoSettings.HideName && s.params.Field2C&3 != 0 {
			s.vrmNameFirst, s.vrmNameLast = s.vrmFirstName, s.vrmLastName
			s.setMenu(menuStartupName)
			break
		}
		return s.startCamoStory(s.bootFile(), 0, false)
	case "extras":
		s.setMenu(menuCamoExtras)
	case "title-menu":
		s.camoTitlePage = s.screen
		s.setMenu(menuCamoTitlePopup)
	case "back":
		if s.camoPopupBranch != "" && (s.screen == menuCamoTitlePopup || s.screen == menuCamoGalleryPopup || s.screen == menuSystem) {
			s.camoPopupBranch = ""
			s.invalidate()
			return s.step, nil
		}
		if s.screen == menuCamoGalleryPopup {
			s.closeCamoGalleryPopup()
		} else if s.screen == menuCamoTitlePopup {
			s.setMenu(s.camoTitlePage)
		} else if s.screen == menuCamoExtras {
			s.setMenu(menuTitle)
		} else {
			return s.openSystemMenu()
		}
	case "system", "place-menu":
		return s.openSystemMenu()
	case "resume":
		return s.openSystemMenu()
	case "menu-file", "menu-display":
		if s.camoPopupBranch == key {
			s.camoPopupBranch = ""
		} else {
			s.camoPopupBranch = key
		}
		s.invalidate()
	case "version":
		s.camoVersions = readCamoVersions(s.root)
		s.vrmConfirm = "version"
		s.invalidate()
	case "windowed", "fullscreen":
		s.camoPopupBranch = ""
		return s.activateCamoSettings(key)
	case "replay-end":
		if s.mapStyle != nil {
			s.returnToScenes()
		} else {
			s.showTitle()
		}
	case "map-menu":
		s.camoSuspended = s.screen
		s.resumeStep = s.step
		s.setMenu(menuSystem)
	case "backlog":
		if s.screen == menuNone {
			s.resumeStep = s.step
		}
		s.vrmLogOffset = 0
		s.setMenu(menuBacklog)
	case "quick-save", "quick-load", "quit", "title":
		if key == "title" && s.screen == menuCamoTitlePopup && s.camoTitlePage == menuCamoExtras {
			s.setMenu(menuTitle)
			break
		}
		if key == "title" && s.screen == menuCamoExtras {
			s.setMenu(menuTitle)
			break
		}
		if key == "quick-save" && !s.camoSettings.ConfirmSave {
			return s.step, s.Save(s.nextRotatingSlot(quickSlotBase), "クイックセーブ")
		}
		if key == "quick-load" && !s.camoSettings.ConfirmLoad {
			if slot, ok := s.latestQuickSlot(); ok {
				return s.Load(slot)
			}
			return s.step, nil
		}
		if s.screen == menuNone {
			s.resumeStep = s.step
			s.setMenu(menuSystem)
		}
		s.vrmConfirm = key
		s.invalidate()
	case "auto", "skip", "voice-replay", "dialogue-hide", "save", "load", "config":
		// Enter from the suspended story so Back returns to the same PC.
		if s.screen == menuSystem && s.camoSuspended == menuCamoMap {
			switch key {
			case "save":
				s.showSlots(menuSave)
				s.menuParent = menuNone
			case "load":
				s.showSlots(menuLoad)
				s.menuParent = menuNone
			case "config":
				s.enterSubmenu(menuSettings)
			}
			return s.step, nil
		}
		if s.screen == menuSystem && key != "voice-replay" {
			s.resumeVRMStory()
		}
		if s.screen == menuNone {
			if key == "config" {
				s.resumeStep = s.step
				s.enterSubmenu(menuSettings)
			} else if key == "auto" || key == "skip" {
				option, active := uint32(2), s.vrmAuto
				if key == "skip" {
					option, active = 1, s.vrmSkip
				}
				s.SetOption(option, !active)
				request := key + ":on"
				if active {
					request = key + ":off"
				}
				s.raiseHostRequest(request)
			} else {
				return s.originalCommand(key)
			}
			break
		}
		return s.selectMenuItem(key)
	default:
		if key == "cg" || key == "scenes" {
			s.vrmCharacter = 0
			s.camoReplayCard = -1
			s.camoPlayTrack(2)
		}
		return s.selectMenuItem(key)
	}
	return s.step, nil
}

func (s *Session) finishCamoPicker(index int) (core.Step, error) {
	if s.screen == menuCamoMap {
		s.stopMusic()
	}
	s.setProgResult(int32(index))
	s.screen, s.menuHover = menuNone, ""
	s.invalidate()
	return s.run(4096)
}

func (s *Session) drawCamoScreen(now time.Time) {
	switch s.screen {
	case menuTitle, menuCamoExtras:
		s.vrmSprite("タイトル画面.bmp")
	case menuCamoGalleryPopup:
		s.drawCamoGalleryParent(now)
		if s.vrmConfirm == "" {
			s.drawCamoPopupPanels(true)
		}
	case menuCamoTitlePopup:
		s.drawCamoTitleButtons(s.camoTitlePage)
		if s.vrmConfirm == "" {
			s.drawCamoPopupPanels(true)
		}
	case menuCamoCharacter:
		if s.params.Width == 1024 {
			s.vrmSprite("キャラ選択画面.bmp")
		} else {
			s.vrmSprite("キャラ選択.bmp")
		}
	case menuCamoMap:
		s.drawCamoMap(now)
	case menuSystem:
		if s.camoSuspended == menuCamoMap {
			s.drawCamoMap(now)
		} else {
			s.renderStory(now, true)
		}
		if s.vrmConfirm == "" {
			s.drawCamoPopupPanels(false)
		}
	case menuBacklog:
		s.drawCamoLog(now)
	case menuStartupName, menuName:
		s.drawCamoName()
	case menuCG, menuScenes, menuMusic, menuViewer:
		s.drawCamoGallery(now)
	case menuSave, menuLoad:
		s.drawCamoSlots(now)
	case menuSettings:
		s.drawCamoSettings()
	}
	if s.vrmConfirm != "" {
		if s.screen == menuTitle || s.screen == menuCamoExtras {
			s.drawCamoTitleButtons(s.screen)
		}
		if artwork := camoQuickDialog(s.vrmConfirm); artwork != "" {
			s.drawCamoSlotConfirm(artwork)
		} else if s.vrmConfirm == "version" {
			s.drawCamoVersion()
		} else {
			if s.desktopDialogs() {
				d := s.dialogOffset()
				s.desktopPanel(446+d.X, 245+d.Y, 834+d.X, 464+d.Y)
			}
			s.vrmAt("dialog_ベース00.alp", 457, 241)
			message := map[string]string{
				"quit": "ゲームを終了しますか？", "title": "タイトルに戻りますか？",
			}[s.vrmConfirm]
			// The native dialog draws its caption 22 pixels above center.
			ink := uint32(0xffffffff)
			if s.desktopDialogs() {
				ink = desktopInk
			}
			s.drawCamoCenteredText(message, image.Rect(457, 305, 824, 371).Add(s.dialogOffset()), 24, ink)
		}
	}
	s.drawVRMButtons()
}

func camoQuickDialog(action string) string {
	switch action {
	case "quick-save":
		return "セーブ"
	case "quick-load":
		return "クイックセーブデータロード"
	}
	return ""
}

func (s *Session) drawCamoTitleButtons(screen menuScreen) {
	s.vrmSprite("タイトル画面.bmp")
	current, confirm := s.screen, s.vrmConfirm
	s.screen, s.vrmConfirm = screen, ""
	s.drawVRMButtons()
	s.screen, s.vrmConfirm = current, confirm
}

func (s *Session) drawCamoPopup(x, y, rows int) {
	if s.desktopDialogs() {
		s.desktopPanel(x, y, x+226, y+58+rows*27)
		return
	}
	s.vrmAt("popup_背景パーツ上.alp", x, y)
	for i := range rows {
		s.vrmAt("popup_背景パーツ中.alp", x, y+30+i*27)
	}
	s.vrmAt("popup_背景パーツ下.alp", x, y+30+rows*27)
}

func camoPopupItem(key, label string, x, y int) vrmButton {
	return camoAt(key, label, "popup_"+label, "", "on", "on", image.Rect(x, y, x+157, y+27))
}

func camoConfirmButtons() (image.Rectangle, image.Rectangle) {
	return image.Rect(486, 361, 615, 447), image.Rect(665, 361, 794, 447)
}

func (s *Session) drawCamoCenteredText(text string, rect image.Rectangle, size int, color uint32) {
	x := camoTextLeft(text, rect.Min.X, rect.Dx(), size)
	s.vrmText(text, x, rect.Min.Y+(rect.Dy()+size)/2, size, color)
}

func camoTextLeft(text string, x, width, size int) int {
	var measured int
	for _, r := range text {
		measured += textWidth(r) * size / msgFontSize
	}
	return x + max(0, (width-measured)/2)
}

func (s *Session) drawCamoButtonOverlay(button vrmButton) {
	switch s.screen {
	case menuNone:
		if strings.HasPrefix(button.key, "choice:") {
			s.drawCamoChoice(button)
		}
	case menuSave, menuLoad:
		s.drawCamoSlotOverlay(button)
	case menuCG, menuScenes, menuViewer:
		s.drawCamoGalleryOverlay(button)
	}
}

func (s *Session) camoPlayTrack(index int) {
	if index >= 0 && index < len(s.musicTracks) {
		id := s.musicTracks[index].fileID
		if s.bgmTrack != id {
			s.playVRMMusic(id)
		}
	}
}

func camoDigits(value int, prefix, suffix string, x, y, spacing int, draw func(string, int, int)) {
	for i, digit := range strconv.Itoa(value) {
		draw(fmt.Sprintf("%s%c%s.alp", prefix, digit, suffix), x+i*spacing, y)
	}
}
