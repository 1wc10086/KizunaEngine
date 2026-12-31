package session

import (
	"image"
	"strconv"
	"strings"
)

// These releases use Win32 controls instead of shipping dialog_*, popup_*
// or setting_* artwork. Keep their controls in the same CAPI hit list as
// the skinned editions. Flutter still measures and paints the text runs.
const desktopInk uint32 = 0xff22354b

func (s *Session) desktopDialogs() bool {
	return s.camoUI && (s.nativeDialogs || s.mapStyle != nil && s.mapStyle.desktop)
}

func (s *Session) desktopPanel(x, y, right, bottom int) {
	s.frame.FillRect(x, y, right-x, bottom-y, 0xff647f99)
	s.frame.FillRect(x+2, y+2, right-x-4, bottom-y-4, 0xfff9fbfe)
	s.frame.FillRect(x+2, y+2, right-x-4, 5, 0xff3974ac)
}

func (s *Session) desktopBar(r image.Rectangle, value, limit int) {
	pad := s.settingsPoint(20, 0).X
	x, y := r.Min.X+pad, (r.Min.Y+r.Max.Y)/2
	width := r.Dx() - 2*pad
	fill := width*min(limit, max(0, value))/limit
	s.frame.FillRect(x, y-2, width, 5, 0xffccd7e3)
	s.frame.FillRect(x, y-2, fill, 5, 0xff3974ac)
	s.frame.FillRect(x+fill-5, y-9, 11, 19, 0xff245e96)
}

func (s *Session) drawDesktopControl(b vrmButton) bool {
	r, label := b.rect, b.label
	active := false
	key, value, _ := strings.Cut(b.key, ":")
	switch {
	case s.vrmConfirm != "", (s.screen == menuSave || s.screen == menuLoad) && s.slotMenu.confirm:
		active = b.key == "confirm-yes" || b.key == "overwrite" || b.key == "load-confirm"
	case s.screen == menuStartupName || s.screen == menuName:
		switch key {
		case "name-last", "name-first":
			last, first := s.vrmNamesForDrawing()
			label = last
			if key == "name-first" {
				label = first
			}
			active = s.vrmNamePrompt && (key == "name-first") == (s.vrmNamePart == "first")
		case "name-hide":
			active = s.camoSettings.HideName
		case "name-apply":
			active = true
		}
	case s.screen == menuSystem, s.screen == menuCamoTitlePopup, s.screen == menuCamoGalleryPopup:
		if key == "back" || key == "popup-panel" {
			return true
		}
		if key == "menu-file" || key == "menu-display" {
			label += "  ›"
		}
	case s.screen == menuSettings:
		i, _ := strconv.Atoi(value)
		switch key {
		case "volume":
			level := s.originalVolume(value)
			if b.key == s.vrmPressed {
				level = s.vrmVolumeDrag
			}
			s.desktopBar(r, level, 100)
			s.vrmText(strconv.Itoa(level), r.Max.X+2, r.Min.Y+23, 15, desktopInk)
			return true
		case "opacity-level":
			s.desktopBar(r, s.vrmOpacity, 256)
			return true
		case "color":
			group, channel, _ := strings.Cut(value, ":")
			for j, g := range camoColors {
				if g.key == group {
					offset := strings.Index("RGB", channel)
					if offset >= 0 && offset < 3 {
						s.desktopBar(r, int(byte(s.camoColorValues()[j] >> (16-8*offset))), 255)
						s.vrmText(channel, r.Min.X-5, r.Min.Y+23, 15, desktopInk)
					}
				}
			}
			return true
		case "scene-pref":
			index, choice, _ := strings.Cut(value, ":")
			word, _ := strconv.Atoi(index)
			n, _ := strconv.Atoi(choice)
			active = (word == 2 || word == 3) && int(int16(s.programWords[word])) == n
		case "setting-tab", "back":
			active = key != "back" && i == s.vrmSettingsTab
		case "setting":
			if setting := s.camoSetting(value); setting != nil {
				active = *setting
			}
		case "sample":
			active = s.advanced.loop && s.advanced.sample == value
		case "speaker":
			active = !s.audio.island.muted[i]
		case "mute":
			active = s.originalVolume(value) > 0
		case "right-action":
			active = s.camoSettings.RightMenu == (value == "menu")
		case "wait-step":
			active = i == s.advanced.wait
		case "effect-step":
			active = i == s.advanced.effectSpeed
		case "text-speed":
			active = i == s.camoSettings.TextSpeed
		}
	default:
		return false
	}
	if r.Empty() {
		return true
	}
	ink, bg := desktopInk, uint32(0xffe6edf5)
	switch {
	case !b.enabled:
		ink, bg = 0xff8291a2, 0xffedf1f6
	case s.vrmPressed == b.key:
		ink, bg = 0xffffffff, 0xff1d4876
	case active:
		ink, bg = 0xffffffff, 0xff316ea9
	case s.menuHover == b.key:
		bg = 0xffcbe3ff
	}
	r = r.Inset(1)
	s.frame.FillRect(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), bg)
	size := min(18, max(12, (r.Dx()-6)/max(1, len([]rune(label)))))
	s.drawCamoCenteredText(label, r, size, ink)
	return true
}

// Desktop releases expose the same two signed choice words as the LINK
// settings page. Their scripts have no countdown controls on this dialog.
func (s *Session) desktopSystemButtons(buttons []vrmButton) []vrmButton {
	if s.params != nil && s.params.Field2C&3 != 0 {
		buttons = append(buttons, vrmButton{
			key: "name-change", label: "登録名の変更", enabled: true,
			rect: image.Rect(811, 281, 980, 322),
		})
	}
	for row, labels := range [2][3]string{
		{"選択肢を表示", "中に出す", "外に出す"},
		{"選択肢を表示", "口内に出す", "口外に出す"},
	} {
		for index, label := range labels {
			x, y := 811+index*124, 461+row*70
			buttons = append(buttons, vrmButton{
				key: "scene-pref:"+strconv.Itoa(2+row)+":"+strconv.Itoa(index-1),
				label: label, enabled: true, rect: image.Rect(x, y, x+121, y+38),
			})
		}
	}
	return buttons
}
