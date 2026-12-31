package session

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

type advancedSettings struct {
	antialias, readColor, hideReplay, cutVoice, hideStartup bool
	confirm [10]bool
	wait, effectSpeed, eventAlpha int
	eventPreview, loop bool
	sample string
	eventFiles map[int32]bool
}

var confirmationKeys = [...]string{"save", "load", "overwrite", "quick-save", "quick-load", "delete", "delete-all", "title", "quit", "reset-settings"}
var rightActions = [...]string{"", "dialogue-hide", "load", "save", "skip", "auto"}
var sharedOptions = [...]string{
	"shadow", "antialias", "hide-replay", "cut-voice", "read-color",
	"skip-unread", "skip-choice", "skip-voice", "skip-effects",
	"thumb", "history", "autosave", "hide-startup", "hide-name", "disable-effects",
	"freeze-animation", "freeze-choice", "loop",
}

func (s *Session) preference(key string) *bool {
	if key == "hide-name" && s.linkPreferences() {
		return &s.vrmHideStartupName
	}
	if flag := s.camoSetting(key); flag != nil {
		return flag
	}
	switch key {
	case "read-color":
		return &s.advanced.readColor
	}
	for i, action := range confirmationKeys {
		if key == "ask-"+action {
			return &s.advanced.confirm[i]
		}
	}
	return nil
}

func (s *Session) defaultAdvanced() {
	s.advanced = advancedSettings{
		antialias: true, readColor: true, hideStartup: false, wait: 1, effectSpeed: 2, eventAlpha: 154,
		confirm: [10]bool{true, true, false, false, true, true, true, true, true, true},
	}
	if s.linkPreferences() {
		if s.params != nil {
			s.advanced.eventFiles = make(map[int32]bool, len(s.params.SceneEntries))
			for _, entry := range s.params.SceneEntries {
				s.advanced.eventFiles[entry.Field4] = true
			}
		}
		s.camoSettings = defaultCamoSettings
		s.camoSettings.ConfirmSave = false
		s.vrmHideStartupName = false
		s.vrmRightClick = rightActions[1]
	}
}

func (s *Session) loadAdvanced() {
	s.advanced = advancedSettings{}
	if !s.linkPreferences() && !s.desktopDialogs() {
		return
	}
	s.defaultAdvanced()
	data, _ := readSlotBytes(filepath.Join(s.root, "Save", "env.ini"), 1<<20)
	if format.EarlyEnvironment(data) {
		if c, valid := format.CamoColors(data); valid {
			s.vrmDialogue.color, s.vrmDialogue.readColor, s.camoSettings.PlateColor = c[0], c[1], c[2]
		}
		if _, transparency, valid := format.EnvironmentMessagePlate(data); valid {
			s.vrmOpacity = 256 - transparency
		}
	}
	v, ok := format.OpenEnvironmentOptions(data)
	if !ok {
		return
	}
	s.visitSwitches(func(key string, flag *bool) {
		if n, found := v.Get(key); found {
			*flag = n != 0
		}
	})
	if n, found := v.Get("wait"); found {
		s.advanced.wait = n
	}
	if n, found := v.Get("effect-speed"); found {
		s.advanced.effectSpeed = n
	}
	if n, found := v.Get("event-transparency"); found {
		s.advanced.eventAlpha = 256-n
	}
	if n, found := v.Get("right-click"); found {
		if s.linkPreferences() {
			s.vrmRightClick = rightActions[n]
		} else {
			s.camoSettings.RightMenu = n == 0
		}
	}
}

func (s *Session) visitSwitches(visit func(string, *bool)) {
	for _, key := range sharedOptions {
		visit(key, s.preference(key))
	}
	for _, action := range confirmationKeys {
		key := "ask-"+action
		visit(key, s.preference(key))
	}
}

func boolValue(value bool) int {
	if value {
		return 1
	}
	return 0
}

// Always patch a fresh buffer. Name changes, mixer writes and settings
// edits all share the same file, including between two slider releases.
func (s *Session) saveAdvanced(only string) error {
	s.invalidate()
	if !s.linkPreferences() && !s.desktopDialogs() {
		return nil
	}
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	v, ok := format.OpenEnvironmentOptions(data)
	if !ok {
		return nil
	}
	changed := false
	set := func(key string, value int) {
		if only == "" || only == key {
			if before, found := v.Get(key); found && before != value && v.Set(key, value) {
				changed = true
			}
		}
	}
	s.visitSwitches(func(key string, flag *bool) { set(key, boolValue(*flag)) })
	set("wait", s.advanced.wait)
	set("effect-speed", s.advanced.effectSpeed)
	set("event-transparency", 256-s.advanced.eventAlpha)
	if s.linkPreferences() {
		for i, action := range rightActions {
			if action == s.vrmRightClick {
				set("right-click", i)
			}
		}
	} else {
		set("right-click", boolValue(!s.camoSettings.RightMenu))
	}
	if changed {
		return writeSaveAtomically(path, data)
	}
	return nil
}

func (s *Session) askBefore(action string) bool {
	if action == "slot-title" {
		action = "title"
	}
	if s.linkPreferences() {
		if flag := s.preference("ask-"+action); flag != nil {
			return *flag
		}
	}
	return true
}

func (s *Session) selectPreference(value string) error {
	key, choice, _ := strings.Cut(value, ":")
	flag := s.preference(key)
	if flag == nil || choice != "0" && choice != "1" {
		return nil
	}
	*flag = choice == "1"
	if key == "loop" {
		s.stopSample()
		s.stopLineVoice()
	}
	return s.saveAdvanced(key)
}

func (s *Session) messageAlpha() *int {
	if s.linkPreferences() {
		if s.screen == menuSettings {
			if s.advanced.eventPreview {
				return &s.advanced.eventAlpha
			}
		} else if s.replaying || s.advanced.eventFiles[s.fileID] {
			return &s.advanced.eventAlpha
		}
	}
	return &s.vrmOpacity
}

// The native setting page stores these in the same 16-bit words read
// by program 12. Leave word 4 and all route progress untouched.
var sceneDefaults = map[int]int{2: -1, 3: -1, 5: 0, 6: 1, 7: 0, 8: 0}

func (s *Session) scenePreference(value string) error {
	k, v, _ := strings.Cut(value, ":")
	i, err := strconv.Atoi(k)
	n, parseErr := strconv.Atoi(v)
	_, known := sceneDefaults[i]
	if !known || err != nil || parseErr != nil || n < -1 || n > 2 ||
		(i != 6 && n > 1) || (i > 5 && n < 0) {
		return nil
	}
	s.writeProgramWord(i, int32(n))
	s.invalidate()
	return s.flushNativeGlobal()
}

func (s *Session) resetDesktopPage() error {
	c := &s.camoSettings
	switch s.vrmSettingsTab {
	case 0:
		s.initCamoColors(nil)
		c.Shadow, c.TextSpeed, s.vrmOpacity = true, 1, 153
		c.SkipUnread, c.SkipChoice, c.SkipVoice, c.SkipEffects = false, false, false, false
		s.advanced.antialias, s.advanced.wait = false, 1
		s.advanced.hideReplay, s.advanced.cutVoice = false, false
		s.vrmTextInterval = linkIntervals[1]
		if err := s.saveCamoSettings(); err != nil {
			return err
		}
	case 2:
		c.Thumbnail, c.History, c.AutoSave = true, true, true
		c.ConfirmSave, c.ConfirmLoad = false, false
	case 3:
		c.RightMenu, c.HideName = true, false
		c.FreezeAnimation, c.FreezeChoice, c.DisableEffects = false, false, false
		s.advanced.effectSpeed, s.advanced.hideStartup = 2, false
		s.writeProgramWord(2, -1)
		s.writeProgramWord(3, -1)
		if err := s.flushNativeGlobal(); err != nil {
			return err
		}
	}
	return s.saveAdvanced("")
}

func (s *Session) dialogueFlags() uint32 {
	if (s.linkPreferences() || s.desktopDialogs()) && !s.advanced.antialias {
		return core.TextRunNoAntialias
	}
	return 0
}
