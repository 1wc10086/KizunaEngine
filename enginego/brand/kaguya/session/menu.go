package session

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/core"
)

type menuScreen uint8

const (
	menuNone menuScreen = iota
	menuTitle
	menuSystem
	menuCG
	menuScenes
	menuViewer
	menuSettings
	menuSave
	menuLoad
	menuMusic
	menuBacklog
	menuName
	menuStartupName
	menuStatus
	menuDiet
	menuSpring
	menuCamoCharacter
	menuCamoExtras
	menuCamoMap
	menuShortMap
	menuCamoTitlePopup
	menuEdition
	menuCamoGalleryPopup
)

const (
	titleArt     = "vrm:タイトル画面ベース.bmp"
	menuPageSize = 10
)

func (s *Session) hasTitleArt() bool {
	return s.camoUI || s.earlyTitle || s.vfs != nil && s.vfs.HasEntry("vrm.arc", "タイトル画面ベース.bmp")
}

func (s *Session) showTitle() {
	s.shortExtras = false
	animate := s.camoUI && !s.camoSettings.DisableEffects && s.started && s.frame != nil
	if animate {
		s.captureVRMWipe(false)
	}
	s.resetRun()
	s.setMenu(menuTitle)
	if animate {
		s.beginCamoMask(false)
	}
	if s.hasOriginalUI() || s.camoUI {
		s.vrmTitleMusicPending = true
	}
}

func (s *Session) setMenu(screen menuScreen) {
	if (s.screen == menuNone || s.screen == menuBacklog) && screen != s.screen && s.lineVoice.loop {
		s.stopLineVoice()
	}
	if s.screen == menuSettings && screen != menuSettings {
		s.stopSample()
	}
	s.beginVRMWipe(screen)
	s.screen = screen
	s.camoPopupBranch = ""
	s.menuPage = 0
	s.menuHover, s.vrmPressed, s.vrmConfirm = "", "", ""
	s.vrmTop, s.vrmNamePrompt, s.vrmOpacityOpen, s.prestarPanel = false, false, false, false
	s.step = core.StepAwaitTitle
	s.invalidate()
}

func (s *Session) enterSubmenu(screen menuScreen) {
	s.menuParent = s.screen
	s.setMenu(screen)
}

func (s *Session) openSystemMenu() (core.Step, error) {
	if s.hasOriginalUI() {
		return s.closeVRMScreen()
	}
	if s.camoUI {
		switch s.screen {
		case menuCG, menuScenes, menuMusic, menuViewer, menuCamoGalleryPopup:
			return s.activateCamoButton("back", 0)
		}
	}
	switch s.screen {
	case menuNone:
		if s.machine == nil {
			return s.step, nil
		}
		s.resumeStep = s.step
		s.setMenu(menuSystem)
	case menuSystem:
		s.resumeVRMStory()
	case menuSettings, menuSave, menuLoad:
		if s.slotMenu.confirm {
			s.slotMenu.confirm = false
			s.invalidate()
		} else {
			s.slotMenu = slotMenu{}
			if s.menuParent == menuNone {
				s.resumeVRMStory()
			} else {
				s.setMenu(s.menuParent)
			}
		}
	case menuBacklog:
		s.resumeVRMStory()
	case menuMusic:
		s.stopMusic()
		s.leaveGallery()
	case menuCG, menuScenes:
		s.leaveGallery()
	case menuViewer:
		s.setMenu(menuCG)
		s.menuPage = s.galleryItem / menuPageSize
	}
	return s.step, nil
}

func (s *Session) leaveGallery() {
	if s.camoUI {
		s.setMenu(menuCamoExtras)
	} else {
		s.setMenu(menuTitle)
	}
}

type menuButton struct {
	key     string
	label   string
	enabled bool
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	if s.moviePath != "" {
		return nil
	}
	if s.screen == menuNone {
		if s.camoUI {
			return s.originalMenuItems(s.camoStoryButtons())
		}
		if s.hasOriginalUI() {
			return s.originalMenuItems(s.vrmButtons())
		}
		return nil
	}
	if s.hasOriginalUI() || s.camoScreen() {
		return s.originalMenuItems(s.vrmButtons())
	}
	active := func(key, label string) menuButton { return menuButton{key, label, true} }
	var buttons []menuButton
	switch s.screen {
	case menuTitle:
		buttons = []menuButton{
			active("start", "はじめから"),
			{"load", "つづきから", s.hasSlots},
			{"cg", "ＣＧ鑑賞", len(s.params.CgGroups) != 0},
			{"scenes", "シーン鑑賞", len(s.params.SceneEntries) != 0},
			{"music", "音楽鑑賞", len(s.musicTracks) != 0},
			active("config", "設定"),
			active("quit", "ゲーム終了"),
		}
		if s.openingMovie != "" {
			buttons = append(buttons, active("op", "オープニング"))
		}
	case menuSystem:
		buttons = []menuButton{
			active("resume", "ゲームに戻る"),
			{"save", "セーブ", !s.replaying},
			{"load", "ロード", s.hasSlots},
			{"backlog", "履歴", len(s.backlog) != 0},
			{"voice-replay", "音声リプレイ", len(s.lastVoices) != 0},
			{"dialogue-hide", "ウィンドウを隠す", s.awaitingText && !s.menuPending},
			{"auto", "オート", s.awaitingText && !s.menuPending},
			{"skip", "スキップ", s.awaitingText && !s.menuPending},
			active("config", "設定"),
			active("title", "タイトルへ"),
			active("quit", "ゲーム終了"),
		}
	case menuCG, menuScenes:
		count := len(s.params.CgGroups)
		if s.screen == menuScenes {
			count = len(s.params.SceneEntries)
		}
		for index := s.menuPage * menuPageSize; index < min(count, (s.menuPage+1)*menuPageSize); index++ {
			key := "item:" + strconv.Itoa(index)
			if s.screen == menuCG {
				group := s.params.CgGroups[index]
				enabled := false
				for _, ref := range group.Items {
					if s.progress.Refs[ref] {
						enabled = true
						break
					}
				}
				buttons = append(buttons, menuButton{key, group.Name, enabled})
			} else {
				buttons = append(buttons, menuButton{key, s.params.SceneEntries[index].Name, s.SceneUnlocked(index)})
			}
		}
		buttons = append(buttons, menuButton{"previous", "前へ", s.menuPage > 0},
			menuButton{"next", "次へ", (s.menuPage+1)*menuPageSize < count}, active("back", "戻る"))
	case menuMusic:
		buttons = s.musicButtons()
	case menuSettings:
		buttons = s.mixerButtons()
	case menuSave, menuLoad:
		buttons = s.slotButtons()
	case menuViewer:
		buttons = []menuButton{
			active("previous", "前へ"),
			active("next", "次へ"),
			active("back", "一覧に戻る"),
		}
	}

	out := make([]core.TitleMenuItem, 0, len(buttons))
	for i, button := range buttons {
		x, y, w, h := 64+(i%2)*584, 204+(i/2)*62, 544, 48
		if s.screen == menuTitle {
			x, y, w, h = 44+(i%4)*301, 584+(i/4)*54, 279, 48
		} else if s.screen == menuViewer {
			x, y, w, h = 756+i*164, 640, 148, 48
		}
		out = append(out, core.TitleMenuItem{
			Key: button.key, Label: button.label, Enabled: button.enabled,
			X: int32(x * s.info.Width / 1280), Y: int32(y * s.info.Height / 720),
			Width: uint32(w * s.info.Width / 1280), Height: uint32(h * s.info.Height / 720),
		})
	}
	return out
}

func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	for _, item := range s.TitleMenu() {
		if item.Key == key && item.Enabled {
			if s.hasOriginalUI() || s.camoUI {
				now := time.Now()
				s.finishExpiredVRMWipe(now)
				if s.vrmWipe.active || (s.screen == menuNone && !s.vrmMessageVisible(now)) {
					return s.step, nil
				}
				// The host can send the menu key even if Android lost the
				// corresponding pointer-down event. Consume the pending press
				// without depending on its coordinates or replaying a click.
				pressed := s.vrmPressed == key
				s.vrmPointerDown, s.vrmDragged = false, false
				s.vrmPressed = ""
				s.invalidate()
				step, err := s.activateVRM(key, item.X+int32(item.Width)/2)
				if err == nil && s.audio != nil {
					if !pressed {
						s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.vrmDownCue, 14))
					}
					s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.vrmSelectCue, 15))
				}
				return step, err
			}
			return s.selectMenuItem(key)
		}
	}
	return s.step, nil
}

func (s *Session) selectMenuItem(key string) (core.Step, error) {
	if s.screen == menuSave || s.screen == menuLoad {
		return s.selectSlot(key)
	}
	switch key {
	case "op":
		s.moviePath = s.openingMovie
		s.movieSerial++
		s.step = core.StepAwaitMovie
		return s.step, nil
	case "start":
		return s.startScript(s.bootFile(), 0, false)
	case "resume", "back":
		return s.openSystemMenu()
	case "backlog", "auto", "skip":
		step, err := s.openSystemMenu()
		s.raiseHostRequest(key)
		return step, err
	case "voice-replay":
		step, err := s.openSystemMenu()
		s.playLineVoice(s.lastVoices, s.advanced.loop && !s.vrmAuto && !s.vrmSkip)
		return step, err
	case "dialogue-hide":
		step, err := s.openSystemMenu()
		s.dialogueHidden = true
		s.invalidate()
		return step, err
	case "music":
		if s.hasOriginalUI() || s.camoUI {
			s.vrmTitleMusicPending = false
			s.stopMusic()
		}
		s.setMenu(menuMusic)
	case "music-stop":
		s.stopMusic()
	case "title":
		s.showTitle()
	case "save":
		s.showSlots(menuSave)
	case "load":
		s.showSlots(menuLoad)
	case "config":
		s.enterSubmenu(menuSettings)
	case "app-settings":
		s.raiseHostRequest("settings")
	case "quit":
		s.raiseHostRequest("exit")
	case "bgm-", "bgm+", "effects-", "effects+", "voice-", "voice+":
		return s.step, s.adjustMixer(key)
	case "cg":
		s.setMenu(menuCG)
	case "scenes":
		s.setMenu(menuScenes)
	case "previous", "next":
		dir := 1
		if key == "previous" {
			dir = -1
		}
		if s.screen == menuViewer {
			s.changeVariant(dir)
		} else {
			s.menuPage += dir
		}
		s.invalidate()
	default:
		if s.screen == menuMusic {
			index, err := strconv.Atoi(strings.TrimPrefix(key, "track:"))
			if err == nil && index >= 0 && index < len(s.musicTracks) {
				track := s.musicTracks[index]
				event := s.audio.bgmEvent(track.fileID)
				s.audioEvents = append(s.audioEvents, event)
				if event.Kind == audioBGM {
					s.bgmTrack = track.fileID
				}
				s.invalidate()
			}
			return s.step, nil
		}
		index, err := strconv.Atoi(strings.TrimPrefix(key, "item:"))
		if err != nil {
			return s.step, nil
		}
		if s.screen == menuCG {
			s.vrmGalleryPage = s.menuPage
			s.vrmGalleryHidden, s.vrmVariants, s.vrmVariantPage = false, false, 0
			s.galleryItem, s.galleryPart = index, -1
			s.changeVariant(1)
			s.setMenu(menuViewer)
		} else if s.screen == menuScenes {
			scene := s.params.SceneEntries[index]
			script, err := s.loadScript(scene.Field4)
			if err != nil {
				return s.step, err
			}
			offset, ok := script.CodeOffset(uint32(scene.Field8))
			if !ok || offset == len(script.Code) {
				return s.step, fmt.Errorf("kaguya: scene %d has invalid entry %d", index, scene.Field8)
			}
			s.vrmGalleryPage = s.menuPage
			if s.camoUI {
				return s.startCamoStory(scene.Field4, offset, true)
			}
			return s.startScript(scene.Field4, offset, true)
		}
	}
	return s.step, nil
}

func (s *Session) changeVariant(direction int) {
	refs := s.params.CgGroups[s.galleryItem].Items
	index := s.galleryPart
	for range refs {
		index = (index + direction + len(refs)) % len(refs)
		if s.progress.Refs[refs[index]] {
			s.galleryPart = index
			s.galleryStarted = time.Time{}
			return
		}
	}
}

func (s *Session) renderMenu() {
	s.frame.Clear(0xff202331)
	heading := s.info.Title
	switch s.screen {
	case menuTitle:
		if art := s.res.load(titleArt); art != nil {
			drawAsset(s.frame, art.image, 0, 0, 0, nil)
		}
	case menuSystem:
		s.renderStory(time.Now(), true)
		s.textRuns = s.textRuns[:0]
		s.animationDue = time.Time{}
		heading = "システムメニュー"
	case menuMusic:
		heading = "音楽鑑賞"
	case menuSettings:
		heading = "サウンド設定"
	case menuSave, menuLoad:
		title := "セーブ"
		if s.screen == menuLoad {
			title = "ロード"
		}
		heading = fmt.Sprintf("%s　%d / %d", title, s.menuPage+1, (maxSlots+slotsPerPage-1)/slotsPerPage)
	case menuCG:
		heading = "ＣＧ鑑賞"
	case menuScenes:
		heading = "シーン鑑賞"
	case menuViewer:
		variants := s.params.CgGroups[s.galleryItem].Variants
		if s.galleryPart >= 0 && s.galleryPart < len(variants) {
			s.drawGalleryAt(s.frame, variants[s.galleryPart], time.Now())
		}
	}
	if s.screen == menuTitle {
		// 只占底部的操作区，给原安装目录里的标题画面留出完整主体。
		s.frame.FillRect(0, s.frame.H*79/100, s.frame.W, s.frame.H*21/100, 0xff281d2a)
		s.frame.FillRect(0, s.frame.H*79/100, s.frame.W, max(1, s.frame.H/360), 0xffa9687e)
	} else if s.screen != menuViewer {
		s.frame.FillRect(0, s.frame.H/7, s.frame.W, 5*s.frame.H/7, 0xff281d2a)
		s.textRuns = append(s.textRuns, core.TextRun{
			Text: heading, X: int32(s.frame.W/20), Y: int32(s.frame.H/4), Color: 0xffffffff,
			Size: int32(max(16, s.frame.H/19)),
		})
	}
	for _, item := range s.TitleMenu() {
		color, bg, edge := uint32(0xfff7e9ed), uint32(0xff483144), uint32(0xff99667d)
		if !item.Enabled {
			color, bg, edge = 0xffbaabb3, 0xff362a36, 0xff665061
		} else if s.menuHover == item.Key || (s.screen == menuTitle && item.Key == "start") {
			color, bg, edge = 0xff2b1c25, 0xffe9bcc7, 0xfff5dde5
		}
		itemX, itemY, width, height := int(item.X), int(item.Y), int(item.Width), int(item.Height)
		s.frame.FillRect(itemX, itemY, width, height, bg)
		s.frame.FillRect(itemX, itemY+height-2, width, 2, edge)
		if s.screen == menuSave || s.screen == menuLoad {
			s.renderSlotPreview(item)
		}
		s.textRuns = append(s.textRuns, core.TextRun{
			Text: item.Label, X: item.X + 12, Y: item.Y + int32(item.Height*2/3),
			Size: int32(max(12, item.Height/2)), Color: color,
		})
	}
}

func (s *Session) hoverMenu(x, y int32) {
	if s.screen == menuNone {
		return
	}
	key := ""
	for _, item := range s.TitleMenu() {
		if item.Enabled && x >= item.X && y >= item.Y &&
			x < item.X+int32(item.Width) && y < item.Y+int32(item.Height) {
			key = item.Key
			break
		}
	}
	if s.menuHover != key {
		s.menuHover = key
		s.invalidate()
	}
}

// The message window exposes an on-canvas menu target for touch devices.
func (s *Session) systemButton() (x, y, width, height int) {
	return s.info.Width * 7 / 8, s.info.Height / 32, s.info.Width / 10, s.info.Height / 18
}

func (s *Session) hitSystemButton(x, y int32) bool {
	left, top, width, height := s.systemButton()
	return s.awaitingText && !s.menuPending && int(x) >= left && int(x) < left+width &&
		int(y) >= top && int(y) < top+height
}

func (s *Session) drawSystemButton() {
	x, y, width, height := s.systemButton()
	s.frame.FillRect(x, y, width, height, 0xff38304d)
	s.textRuns = append(s.textRuns, core.TextRun{
		Text: "メニュー", X: int32(x+8), Y: int32(y+height*2/3),
		Size: int32(max(10, height/2)), Color: 0xfff8f0ff,
	})
}
