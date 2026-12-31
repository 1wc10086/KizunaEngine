package session

import (
	"image"

	"kizuna/enginego/core"
)

// Start.exe's in-game name dialog places these rectangles on the 1280×720 canvas.
var camoNameFields = [...]image.Rectangle{
	image.Rect(523, 305, 660, 345),
	image.Rect(523, 375, 660, 415),
}

func (s *Session) camoNameButtons() []vrmButton {
	buttons := []vrmButton{
		{key: "name-last", label: "苗字", enabled: s.params.Field2C&1 != 0, rect: camoNameFields[0]},
		{key: "name-first", label: "名前", enabled: s.params.Field2C&2 != 0, rect: camoNameFields[1]},
		camoAt("name-apply", "ＯＫ", "dialog_登録名設定_ＯＫ", "", "on", "click", image.Rect(693, 296, 785, 340)),
		camoAt("name-cancel", "キャンセル", "dialog_登録名設定_キャンセル", "", "on", "click", image.Rect(686, 334, 793, 373)),
		camoAt("name-default", "デフォルトに戻す", "dialog_登録名設定_デフォルトに戻す", "", "on", "click", image.Rect(670, 371, 808, 419)),
		camoAt("name-hide", "次回からこのダイアログを表示しない", "dialog_登録名設定_次回からこのダイアログを表示しない", "", "on", "click", image.Rect(485, 416, 790, 464)),
	}
	if s.screen == menuName {
		// Startup visibility is a separate control on the settings page.
		return buttons[:len(buttons)-1]
	}
	return buttons
}

func (s *Session) drawCamoName() {
	if s.screen == menuName {
		s.drawCamoSettings()
	} else {
		s.drawCamoTitleButtons(menuTitle)
	}
	if s.desktopDialogs() {
		s.drawDesktopNamePanel()
		return
	}
	s.vrmAt("dialog_ベース00.alp", 457, 241)
	s.vrmAt("dialog_登録名設定.alp", 471, 249)
	last, first := s.vrmNamesForDrawing()
	for i, name := range [...]string{last, first} {
		if s.params.Field2C&(1<<i) == 0 {
			continue
		}
		field := camoNameFields[i]
		if s.vrmNamePrompt && ((i == 1) == (s.vrmNamePart == "first")) {
			s.frame.FillRect(field.Min.X, field.Max.Y-1, field.Dx(), 1, 0xfff6ddf8)
		}
		s.drawCamoCenteredText(name, field, 24, 0xffffffff)
	}
	mark := "gui_チェックボックスoff.alp"
	if s.camoSettings.HideName {
		mark = "gui_チェックボックスon.alp"
	}
	s.vrmAt(mark, 485, 429)
}

func (s *Session) activateCamoName(key string) (core.Step, error) {
	switch key {
	case "name-last":
		return s.originNameFocus("last")
	case "name-first":
		return s.originNameFocus("first")
	case "name-default":
		s.vrmNameFirst, s.vrmNameLast = s.params.FirstName, s.params.LastName
	case "name-hide":
		s.camoSettings.HideName = !s.camoSettings.HideName
	case "name-cancel", "back", "cancel":
		if s.screen == menuName {
			s.setMenu(menuSettings)
			return s.step, nil
		}
		s.loadCamoSettings()
		s.loadAdvanced()
		s.setMenu(menuTitle)
	case "name-apply":
		if err := s.saveProtagonistNames(s.vrmNameFirst, s.vrmNameLast); err != nil {
			return s.step, err
		}
		if err := s.saveAdvanced("hide-name"); err != nil {
			return s.step, err
		}
		s.vrmFirstName, s.vrmLastName = s.vrmNameFirst, s.vrmNameLast
		if s.screen == menuName {
			s.setMenu(menuSettings)
			return s.step, nil
		}
		return s.startCamoStory(s.bootFile(), 0, false)
	}
	s.invalidate()
	return s.step, nil
}

func (s *Session) drawDesktopNamePanel() {
	d := s.dialogOffset()
	s.desktopPanel(447+d.X, 235+d.Y, 837+d.X, 481+d.Y)
	s.vrmText("登録名設定", 470+d.X, 274+d.Y, 22, desktopInk)
	s.vrmText("苗字", 470+d.X, 332+d.Y, 17, desktopInk)
	s.vrmText("名前", 470+d.X, 401+d.Y, 17, desktopInk)
}
