package session

import (
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/core"
)

func (s *Session) pointerVRM(op uint32, x, y int32) (core.Step, bool, error) {
	s.finishExpiredVRMWipe(time.Now())
	if s.moviePath != "" || s.vrmWipe.active {
		return s.step, true, nil
	}
	if s.prestarPanelInput(op, x, y) {
		return s.step, true, nil
	}
	if op == pointerRight {
		if s.screen == menuEdition && s.tradingItems() && s.routePicker.character < 0 {
			step, err := s.exitTrade()
			return step, true, err
		}
		if s.screen == menuEdition && (s.routePicker.character >= 0 || s.routePicker.hint) {
			step, err := s.chooseEdition("pick-close")
			return step, true, err
		}
		if s.camoUI {
			return s.camoRightClick()
		}
		if s.linkPreferences() && s.screen == menuNone && s.dialogueHidden {
			s.dialogueHidden = false
			s.invalidate()
			return s.step, true, nil
		}
		action := s.vrmRightClick
		if s.screen == menuNone && !s.vrmOpacityOpen && action != "" && s.machine != nil &&
			s.awaitingText && !s.menuPending && !s.dialogueHidden &&
			(action != "load" || s.hasSlots && !s.replaying) && (action != "save" || !s.replaying) {
			step, err := s.originalCommand(action)
			return step, true, err
		}
		step, err := s.closeVRMScreen()
		return step, true, err
	}
	if op == pointerCancel {
		if s.linkPreferences() && s.vrmPressed == "opacity-level" {
			*s.messageAlpha() = s.vrmOpacityBeforeDrag
		}
		s.vrmPointerDown, s.vrmDragged = false, false
		s.vrmPressed, s.menuHover, s.vrmTop = "", "", false
		s.invalidate()
		return s.step, true, nil
	}
	if !s.camoUI && (s.screen == menuTitle || s.screen == menuNone) && s.vrmConfirm == "" {
		top := y >= 0 && y < 59 && x >= 446 && x < 1280
		if s.params != nil && s.params.Width == 1024 {
			top = y >= 0 && y < 46 && x >= 380 && x < 1024
		}
		if top && s.shortTitle && s.screen == menuTitle {
			// A toolbar revealed by moving the pointer must not replace
			// the title action that is already under that pointer.
			point := image.Pt(int(x), int(y))
			for _, button := range s.originalTitleButtons() {
				if point.In(s.vrmRect(button)) {
					top = false
					break
				}
			}
		}
		if top != s.vrmTop {
			s.vrmTop = top
			s.invalidate()
		}
	}
	key, disabled := s.vrmHit(x, y)
	if used,err:=s.shortLevelPointer(op,key,x,y);used { return s.step,true,err }
	if key != s.menuHover {
		s.menuHover = key
		s.invalidate()
	}

	// A slider owns the pointer until release, including motion outside its
	// track. Commit once to avoid rewriting env.ini on every drag sample.
	pressed := s.vrmPressed
	switch op {
	case pointerPress:
		s.vrmPointerDown, s.vrmDragged, s.vrmPointerY = true, false, y
		s.vrmPressed = key
		if key == "pages-scroll" {
			s.scrollPageList(y)
		} else if strings.HasPrefix(key, "volume:") {
			s.vrmVolumeDrag = s.volumeAtKey(key, x)
		} else if strings.HasPrefix(key, "color:") {
			s.setCamoColor(key, x)
		} else if linkSlider(key) {
			s.vrmVolumeDrag = s.linkSliderAt(key, x)
		} else if key == "opacity-level" {
			s.vrmOpacityBeforeDrag = *s.messageAlpha()
			*s.messageAlpha() = s.opacityAt(x)
		}
		if key != "" {
			s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.vrmDownCue, 14))
			s.invalidate()
		}
	case pointerMove, pointerDrag:
		if op == pointerDrag && s.vrmPointerDown {
			s.vrmDragged = true
			if s.screen == menuBacklog && pressed == "" {
				if s.camoUI {
					s.dragCamoLog(y)
				} else {
					s.dragOriginalBacklog(y)
				}
			}
		}
		if pressed == "pages-scroll" && s.slotMenu.pageList {
			s.scrollPageList(y)
		}
		if strings.HasPrefix(pressed, "color:") && x >= 0 {
			s.setCamoColor(pressed, x)
		}
		if linkSlider(pressed) && x >= 0 && s.vrmVolumeDrag != s.linkSliderAt(pressed, x) {
			s.vrmVolumeDrag = s.linkSliderAt(pressed, x)
			s.invalidate()
		}
		if pressed == "opacity-level" && x >= 0 {
			level := s.opacityAt(x)
			if level != *s.messageAlpha() {
				*s.messageAlpha() = level
				s.invalidate()
			}
		}
		if strings.HasPrefix(pressed, "volume:") && x >= 0 {
			value := s.volumeAtKey(pressed, x)
			if value != s.vrmVolumeDrag {
				s.vrmVolumeDrag = value
				s.invalidate()
			}
		}
	case pointerRelease, pointerTap:
		dragged := s.vrmDragged
		s.vrmPointerDown, s.vrmDragged = false, false
		s.vrmPressed = ""
		if pressed != "" {
			s.invalidate()
		}
		if pressed == "pages-scroll" || op == pointerTap && key == "pages-scroll" {
			if y >= 0 {
				s.scrollPageList(y)
			}
			return s.step, true, nil
		}
		// Disabled toolbar entries still occupy the message window. A tap
		// on unavailable voice or quick load must stay on the current line.
		if disabled {
			return s.step, true, nil
		}
		if op == pointerRelease && (strings.HasPrefix(pressed, "volume:") || strings.HasPrefix(pressed, "color:") || pressed == "opacity-level" || linkSlider(pressed)) {
			key = pressed
			if x < 0 {
				if s.linkPreferences() && pressed == "opacity-level" {
					*s.messageAlpha() = s.vrmOpacityBeforeDrag
				}
				return s.step, true, nil
			}
		} else if op == pointerRelease && dragged {
			return s.step, true, nil
		} else if op == pointerRelease && key != pressed {
			// Pressing a button and dragging away must not advance dialogue.
			if pressed != "" || key != "" {
				return s.step, true, nil
			}
		}
		if key != "" {
			step, err := s.activateVRM(key, x)
			if err == nil {
				// Touch can send a press for feedback before committing
				// the tap. Only synthesize the down cue if it was missed.
				if op == pointerTap && pressed != key {
					s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.vrmDownCue, 14))
				}
				s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.vrmSelectCue, 15))
			}
			return step, true, err
		}
		if s.vrmOpacityOpen {
			s.vrmOpacityOpen = false
			s.invalidate()
			return s.step, true, nil
		}
		if s.screen == menuNone && !s.vrmTop && x >= 0 && y >= 0 {
			return s.step, false, nil
		}
	}
	return s.step, true, nil
}

// Dragging can scroll an already-open log. Opening it uses the engine's
// wheel or configured right-click action, independent of touch movement.
func (s *Session) dragOriginalBacklog(y int32) {
	delta := y-s.vrmPointerY
	if delta >= 50 || delta <= -50 {
		s.scrollOriginalLog(int(delta/50))
		s.vrmPointerY = y
	}
}

func (s *Session) volumeAt(x int32) int {
	if s.camoUI {
		return min(100, max(0, (int(x)-175)*100/200))
	}
	if s.smallLINK() {
		return min(100, max(0, (int(x)-150)*100/132))
	}
	return min(100, max(0, (int(x)-278)*100/126))
}

func (s *Session) opacityAt(x int32) int {
	if s.camoUI {
		return min(256, max(0, (int(s.settingsInputX(x))-904)*256/200))
	}
	if s.linkPreferences() && s.screen == menuSettings {
		return 256 - s.settingsTrack("opacity-level").value(x, 256)
	}
	return s.storyOpacity().value(x, 256)
}

func (s *Session) resumeVRMStory() {
	// A looping history entry belongs to the log, even when AUTO is
	// suspended underneath it. Do not let it block the resumed line.
	if s.screen == menuBacklog && s.lineVoice.loop {
		s.stopLineVoice()
	}
	if s.camoUI {
		s.beginVRMWipe(s.camoSuspended)
	}
	s.screen, s.step = menuNone, s.resumeStep
	if s.camoUI && s.camoSuspended != menuNone {
		s.screen, s.camoSuspended = s.camoSuspended, menuNone
	}
	s.vrmConfirm, s.vrmPressed, s.menuHover = "", "", ""
	s.camoPopupBranch = ""
	s.vrmTop = false
	s.armAuto(time.Now())
	s.invalidate()
}

func (s *Session) closeVRMScreen() (core.Step, error) {
	if s.menuParent == menuTitle && s.shortExtras {
		// 关闭标题二级菜单（设置/CG 等子页返回标题主菜单）时复位 shortExtras，
		// 防止第二次进入子页或返回剧情时停留在扩展标题分支。
		if s.screen == menuSettings || s.screen == menuTitle || s.screen == menuNone {
			s.shortExtras = false
		}
	}
	if s.vrmConfirm != "" {
		return s.activateVRM("confirm-no", 0)
	}
	switch s.screen {
	case menuNone:
		if s.vrmOpacityOpen {
			s.vrmOpacityOpen = false
			s.invalidate()
			return s.step, nil
		}
		if s.machine != nil && len(s.backlog) != 0 {
			s.resumeStep = s.step
			s.vrmLogOffset = 0
			s.setMenu(menuBacklog)
		}
	case menuBacklog, menuSystem, menuStatus:
		if s.screen == menuStatus && s.routePicker.active() {
			s.setMenu(s.routePicker.screen)
		} else {
			s.resumeVRMStory()
		}
	case menuName:
		s.setMenu(menuSettings)
	case menuStartupName:
		s.vrmHideStartupName = false
		s.setMenu(menuTitle)
	case menuSettings:
		s.stopSample()
		if s.vrmSettingsParent == menuNone {
			s.resumeVRMStory()
		} else {
			s.setMenu(s.vrmSettingsParent)
		}
	case menuSave, menuLoad:
		if s.slotMenu.pageList {
			s.slotMenu.pageList = false
			s.invalidate()
		} else if s.slotMenu.confirm {
			s.slotMenu.confirm = false
			s.invalidate()
		} else {
			parent := s.menuParent
			if parent == menuNone {
				s.resumeVRMStory()
			} else {
				s.setMenu(parent)
			}
			s.slotMenu = slotMenu{}
		}
	case menuViewer:
		if (s.smallLINK() || len(s.shortAlbum.tabs)>0) && (s.vrmVariants || s.vrmGalleryHidden) {
			s.vrmVariants, s.vrmGalleryHidden = false, false
			s.invalidate()
			break
		}
		s.setMenu(menuCG)
		s.menuPage = s.vrmGalleryPage
	case menuMusic:
		s.stopMusic()
		s.setMenu(menuTitle)
		s.vrmTitleMusicPending = true
	case menuCG, menuScenes:
		s.setMenu(menuTitle)
	}
	return s.step, nil
}

func (s *Session) activateVRM(key string, x int32) (core.Step, error) {
	if s.prestarPanel {
		s.prestarPanel = false
		s.menuHover = ""
		s.invalidate()
	}
	if s.camoUI {
		return s.activateCamoButton(key, x)
	}
	group, value, _ := strings.Cut(key, ":")
	if s.handleAne19SlotKey(key) {
		return s.step, nil
	}
	switch group {
	case "short-ink":
		s.shortAlbum.readInk=value=="1"
		s.invalidate()
	case "short-default":
		return s.shortDefault(value)
	case "short-map":
		return s.pickShortMap(key)
	case "stop-replay":
		if s.replaying {
			s.returnToScenes()
		}
		return s.step, nil
	case "status-tab":
		if i, err := strconv.Atoi(value); err == nil && s.screen == menuStatus && i >= 0 && i < len(s.statusTabs()) {
			s.statusTab = i
			s.invalidate()
		}
		return s.step, nil
	case "pick", "pick-panel", "pick-close", "pick-hint":
		return s.chooseEdition(key)
	case "route-person", "route-train", "route-special", "route-depart", "route-spring", "route-result":
		return s.activateRoute(group, value)
	case "choice":
		index, err := strconv.ParseUint(value, 10, 32)
		if err == nil {
			return s.Choose(uint32(index))
		}
	case "back", "name-cancel":
		return s.closeVRMScreen()
	case "extras":
		if s.shortTitle && s.screen == menuTitle {
			s.shortExtras = !s.shortExtras
			s.menuHover, s.vrmPressed = "", ""
			s.invalidate()
		}
	case "start":
		if s.earlyTitle || s.vrmHideStartupName {
			return s.startVRMStory()
		}
		s.vrmNameFirst, s.vrmNameLast = s.vrmFirstName, s.vrmLastName
		s.setMenu(menuStartupName)
	case "startup-show":
		s.vrmHideStartupName = false
	case "startup-hide":
		s.vrmHideStartupName = true
	case "track":
		index, err := strconv.Atoi(value)
		if err == nil && index >= 0 && index < len(s.musicTracks) {
			id := s.musicTracks[index].fileID
			if id == s.bgmTrack {
				s.stopMusic()
			} else {
				s.playVRMMusic(id)
			}
		}
	case "cg", "scenes":
		if s.screen == menuMusic {
			s.stopMusic()
		}
		return s.selectMenuItem(key)
	case "quit", "title", "slot-title", "reset-settings", "quick-load", "quick-save":
		if s.screen == menuNone {
			s.resumeStep = s.step
			s.setMenu(menuSystem)
		}
		s.vrmConfirm = key
		if !s.askBefore(key) {
			return s.activateVRM("confirm-yes", 0)
		}
	case "confirm-no", "confirm-yes":
		action := s.vrmConfirm
		s.vrmConfirm = ""
		if s.screen == menuSystem {
			s.resumeVRMStory()
		}
		if key == "confirm-yes" {
			switch action {
			case "quit":
				s.raiseHostRequest("exit")
			case "title", "slot-title":
				s.showTitle()
			case "quick-load":
				if slot, ok := s.latestQuickSlot(); ok {
					return s.Load(slot)
				}
				s.hasQuickSlots = false
				s.invalidate()
			case "quick-save":
				return s.step, s.Save(s.nextRotatingSlot(quickSlotBase), "クイックセーブ")
			case "delete", "delete-all":
				return s.step, s.deleteVisibleSlots(action == "delete-all")
			case "reset-settings":
				clear(s.vrmUnmuted)
				s.vrmOpacity = defaultVRMOpacity(s.params)
				s.vrmRightClick = ""
				if s.linkControls() {
					s.stopSample()
					s.stopLineVoice()
					s.defaultAdvanced()
					for i, n := range sceneDefaults {
						s.writeProgramWord(i, int32(n))
					}
					if err := s.flushNativeGlobal(); err != nil {
						return s.step, err
					}
					if err := s.saveAdvanced(""); err != nil {
						return s.step, err
					}
					s.vrmTextInterval = linkIntervals[1]
					// Native transparency is truncated before conversion to alpha.
					s.vrmOpacity = 90
					if err := s.saveLINKDisplay(); err != nil {
						return s.step, err
					}
					return s.step, s.resetGroupedSound()
				}
				if s.linkPreferences() {
					s.defaultAdvanced()
					s.vrmTextInterval = linkIntervals[1]
					if err := s.saveAdvanced(""); err != nil {
						return s.step, err
					}
					if err := s.saveLINKDisplay(); err != nil {
						return s.step, err
					}
				}
				s.invalidate()
				return s.step, s.setMixer(mixerSettings{BGM: 100, Effects: 100, Voice: 100})
			}
		}
	case "config":
		if s.screen == menuNone {
			s.resumeStep = s.step
		}
		s.vrmSettingsParent = s.screen
		s.setMenu(menuSettings)
	case "windowed":
		s.raiseHostRequest("fullscreen:off")
	case "fullscreen":
		s.raiseHostRequest("fullscreen:on")
	case "tab":
		s.stopSample()
		return s.activateVRMSettings(value)
	case "pref":
		return s.step, s.selectPreference(value)
	case "window-sample":
		s.advanced.eventPreview = value == "1"
	case "scene-pref":
		return s.step, s.scenePreference(value)
	case "sample":
		s.playSample(value)
	case "text-wait":
		s.advanced.wait = s.linkSliderAt(key, x)
		return s.step, s.saveAdvanced("wait")
	case "effect-speed":
		s.advanced.effectSpeed = s.linkSliderAt(key, x)
		return s.step, s.saveAdvanced("effect-speed")
	case "right-click":
		s.vrmRightClick = value
		return s.step, s.saveAdvanced("right-click")
	case "sound-page":
		s.stopSample()
		if s.linkControls() && len(s.audio.island.speakers) > 4 {
			s.vrmSoundPage = 1 - s.vrmSoundPage
		}
	case "text-speed":
		if s.linkPreferences() {
			s.vrmTextInterval = linkIntervals[3-s.linkSliderAt(key, x)]
			s.invalidate()
			return s.step, s.saveLINKDisplay()
		}
	case "opacity-level":
		*s.messageAlpha() = s.opacityAt(x)
		if s.messageAlpha() == &s.advanced.eventAlpha {
			return s.step, s.saveAdvanced("event-transparency")
		}
		if s.linkPreferences() {
			s.invalidate()
			return s.step, s.saveLINKDisplay()
		}
	case "volume":
		s.invalidate()
		return s.step, s.writeOriginalVolume(value, s.volumeAtKey(key, x))
	case "mute":
		s.stopSample()
		level := s.originalVolume(value)
		if level != 0 {
			s.vrmUnmuted[value] = level
			return s.step, s.writeOriginalVolume(value, 0)
		}
		level = s.vrmUnmuted[value]
		if level == 0 {
			level = 100
		}
		return s.step, s.writeOriginalVolume(value, level)
	case "auto", "skip", "voice-replay", "dialogue-hide", "opacity", "status":
		if s.screen == menuSettings {
			s.resumeVRMStory()
		}
		return s.originalCommand(key)
	case "save", "load":
		if s.screen == menuNone || s.screen == menuDiet || s.screen == menuSpring || s.screen == menuEdition {
			return s.originalCommand(key)
		}
		return s.selectMenuItem(key)
	case "delete", "delete-all":
		return s.requestSlotDelete(group, value)
	case "switch-save", "switch-load":
		page, parent := s.menuPage, s.menuParent
		target := menuLoad
		if key == "switch-save" {
			target = menuSave
		}
		s.setMenu(target)
		if !s.shortCardSlots() {
			s.menuPage = page
		}
		s.menuParent = parent
		s.vrmSlotKind = nativeNormalSlots
		s.loadSlotPage()
	case "page-list":
		s.slotMenu.listFirst = min(s.menuPage, s.lastPageListStart())
		s.slotMenu.pageList = true
		s.invalidate()
	case "pages-up", "pages-down":
		step := s.earlyPageList().rows
		if group == "pages-up" {
			step = -step
		}
		s.slotMenu.listFirst = min(s.lastPageListStart(), max(0, s.slotMenu.listFirst+step))
		s.invalidate()
	case "slot-page":
		page, err := strconv.Atoi(value)
		maxN := s.normalSlotLimit()
		if err == nil && page >= 0 && page < (int(maxN)+s.slotsPerPanel()-1)/s.slotsPerPanel() &&
			(s.screen == menuSave || s.screen == menuLoad) && s.vrmSlotKind == nativeNormalSlots {
			s.slotMenu.pageList = false
			s.menuPage = page
			s.loadSlotPage()
			s.invalidate()
		}
	case "normal-slots", "quick-slots", "auto-slots":
		s.vrmSlotKind = nativeNormalSlots
		if key == "quick-slots" {
			s.vrmSlotKind = nativeQuickSlots
		} else if key == "auto-slots" {
			s.vrmSlotKind = nativeAutoSlots
		}
		s.loadSlotPage()
	case "character":
		index, err := strconv.Atoi(value)
		if err == nil && index >= 0 && index < len(s.galleryTabs()) {
			s.vrmCharacter, s.menuPage = index, 0
		}
	case "gallery-hide", "gallery-show":
		s.vrmGalleryHidden = key == "gallery-hide"
	case "variants":
		s.vrmVariants = !s.vrmVariants
		perPage := vrmVariantsPerPage
		if s.smallLINK() {
			perPage = camoVariantsPerPage
		}
		s.vrmVariantPage = max(0, s.galleryPart) / perPage
	case "variant-panel":
		return s.step, nil
	case "variant":
		index, err := strconv.Atoi(value)
		if err == nil {
			s.galleryPart = index
			if s.smallLINK() {
				s.vrmVariants = false
			}
			s.galleryStarted = time.Time{}
		}
	case "variant-page":
		delta, err := strconv.Atoi(value)
		if err == nil {
			s.vrmVariantPage += delta
		}
	case "log-up":
		s.scrollOriginalLog(1)
	case "log-down":
		s.scrollOriginalLog(-1)
	case "log-voice":
		index, err := strconv.Atoi(value)
		if err == nil && index >= 0 && index < len(s.vrmBacklogVoices) {
			s.playLineVoice(s.vrmBacklogVoices[index], s.advanced.loop)
		}
	case "name-change":
		s.vrmNameFirst, s.vrmNameLast = s.vrmFirstName, s.vrmLastName
		s.setMenu(menuName)
	case "name-first":
		return s.originNameFocus("first")
	case "name-last":
		return s.originNameFocus("last")
	case "name-default":
		s.vrmNamePrompt = false
		s.step = core.StepAwaitTitle
		s.vrmNameFirst, s.vrmNameLast = s.params.FirstName, s.params.LastName
	case "name-apply":
		s.SubmitName(s.vrmNameDraft)
		if err := s.saveProtagonistNames(s.vrmNameFirst, s.vrmNameLast); err != nil {
			return s.step, err
		}
		s.vrmFirstName, s.vrmLastName = s.vrmNameFirst, s.vrmNameLast
		if s.screen == menuStartupName {
			if err := s.saveAdvanced("hide-name"); err != nil {
				return s.step, err
			}
			return s.startVRMStory()
		}
		s.setMenu(menuSettings)
	default:
		return s.selectMenuItem(key)
	}
	s.invalidate()
	return s.step, nil
}

func (s *Session) scrollOriginalLog(delta int) {
	offset := min(max(0, len(s.backlog)-nativeLogRows), max(0, s.vrmLogOffset+delta))
	if s.vrmLogOffset != offset {
		s.vrmLogOffset = offset
		s.invalidate()
	}
}
