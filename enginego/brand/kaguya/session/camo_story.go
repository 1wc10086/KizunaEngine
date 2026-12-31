package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

const (
	camoLogRows     = 5
	camoStoryPopupY = 365
)

// The place badge follows the current background's group, even when the
// script does not assign its place variable. Place.Field4 indexes the badge
// art in C8, whose order is independent of the background-group order.
func (s *Session) buildCamoPlaceBadges() {
	places := make(map[string]string, len(s.params.Places))
	for _, place := range s.params.Places {
		index := int(place.Field4)
		if index >= 0 && index < len(s.params.C8) {
			places[place.Name] = strings.TrimPrefix(s.params.C8[index], "vrm:\\")
		}
	}
	s.camoPlaceBadges = make(map[int32]string)
	for _, group := range s.params.BgGroups {
		name := group.Name
		for name != "" {
			if asset := places[name]; asset != "" {
				for _, ref := range group.Items {
					s.camoPlaceBadges[ref] = asset
				}
				break
			}
			last := strings.LastIndexByte(name, '\\')
			if last < 0 {
				break
			}
			name = name[:last]
		}
	}
}

func (s *Session) camoStoryButtons() []vrmButton {
	if !s.menuPending && !s.vrmMessageVisible(time.Now()) || s.dialogueHidden {
		return nil
	}
	if s.menuPending {
		buttons := make([]vrmButton, 0, len(s.choices))
		top, pitch, height, left, right := 314, 83, 60, 33, 1247
		size := s.desktopSize()
		if size.X == 1024 {
			top, pitch, height, left, right = 261, 70, 50, 0, 1024
		}
		// Preserve the two-row plate anchors. Longer menus grow upwards
		// before reducing the pitch, so the final item stays reachable.
		if n := len(s.choices); n > 2 {
			pitch = min(pitch, (size.Y-24)/n)
			height = min(height, pitch)
			top = min(top, (size.Y-pitch*n)/2)
		}
		for i, choice := range s.choices {
			y := top + i*pitch
			rect := image.Rect(left, y, right, y+height)
			buttons = append(buttons, vrmButton{
				key: fmt.Sprintf("choice:%d", i), label: choice.Name, enabled: !choice.Disabled,
				rect: rect,
			})
		}
		return buttons
	}
	if !s.awaitingText || !s.showMessageFrame {
		return nil
	}
	buttons := make([]vrmButton, 0, 10)
	for _, item := range []struct {
		key, sprite string
		enabled     bool
	}{
		{"backlog", "BACK", len(s.backlog) > 0},
		{"auto", "AUTO", true},
		{"skip", "SKIP", true},
		{"voice-replay", "VOICE", len(s.lastVoices) != 0},
		{"quick-save", "QSAVE", !s.replaying},
		{"quick-load", "QLOAD", s.hasQuickSlots && !s.replaying},
		{"save", "SAVE", !s.replaying},
		{"load", "LOAD", !s.replaying},
		{"system", "menu", true},
		{"dialogue-hide", "×", true},
	} {
		button := vrmStates(item.key, item.sprite, "メッセ"+item.sprite, "オフ", "ターゲット", "クリック", "", item.enabled)
		// The frame contains the normal toolbar. Start.exe loads the off
		// overlay only for disabled entries and uses distinct held sprites.
		button.backdrop, button.locked = true, button.base
		if item.key == "auto" && s.vrmAuto || item.key == "skip" && s.vrmSkip {
			button.base = "メッセ" + item.sprite + "オン.alp"
			button.backdrop = false
			if item.key == "auto" {
				button.target = button.base
			}
		} else if item.key == "system" {
			button.base = "メッセmenuノーマル.alp"
			button.backdrop = false
		}
		buttons = append(buttons, button)
	}
	if badge := s.camoPlaceBadge(); badge != "" {
		buttons = append(buttons, vrmButton{key: "place-menu", label: "場所", base: badge, enabled: true})
	}
	return buttons
}

func (s *Session) camoPlaceBadge() string {
	for _, layer := range s.patterns.visibleLayers() {
		if layer.number == 0 {
			return s.camoPlaceBadges[layer.ref]
		}
	}
	return ""
}

func (s *Session) drawCamoChoice(button vrmButton) {
	if button.enabled && s.menuHover == button.key {
		asset := "選択ターゲット.alp"
		if s.vrmPressed == button.key {
			asset = "選択クリック.alp"
		}
		x := button.rect.Min.X+23
		if button.rect.Dx() == 1024 {
			x = 0
		}
		s.vrmAt(asset, x, button.rect.Min.Y)
	}
	s.drawOriginalChoiceLabel(button)
}

func (s *Session) drawCamoMessage(now time.Time, full bool) {
	if s.showMessageFrame {
		s.drawCamoPlate(&s.camoDialoguePlate, "メッセージ板.alp")
		if !s.menuPending {
			s.vrmSprite("メッセージ枠.alp")
			if s.screen != menuNone || full {
				s.vrmSprite(s.camoPlaceBadge())
			}
		}
	}
	if s.menuPending {
		s.drawCamoPlate(&s.camoChoicePlate, "選択板２択.alp")
		s.vrmSprite("選択枠２択.alp")
	}
	color := s.vrmDialogue.color
	if s.vrmReadLine {
		color = s.vrmDialogue.readColor
	}
	font, nameStart, nameWidth, nameY := 28, 37, 178, 641
	bodyX, firstY, pitch, lineWidth := 231, 598, 39, 980
	if s.params != nil && s.params.Width == 1024 {
		font, nameStart, nameWidth, nameY = 23, 12, 148, 534
		bodyX, firstY, pitch, lineWidth = 172, 498, 33, 816
	}
	draw := func(text string, x, y, width int) {
		if text != "" {
			shadow := int32(0)
			if s.camoSettings.Shadow {
				shadow = 1
			}
			s.textRuns = append(s.textRuns, core.TextRun{
				Text: text, X: int32(x), Y: int32(y), Width: int32(width), Size: int32(font),
				FontFamily: "MS Gothic", Color: color, Align: s.dialogueFlags(), ShadowX: shadow, ShadowY: shadow, ShadowColor: 0xff000000,
			})
		}
	}
	// The name and place badge occupy the same left-hand column.
	nameX := camoTextLeft(s.speaker, nameStart, nameWidth, font)
	draw(s.speaker, nameX, nameY, nameStart+nameWidth-nameX)
	lines := s.vrmReveal.lines
	if lines == nil {
		lines = wrapText(s.text, vrmMessageWidth*msgFontSize/vrmMessageFont)
	}
	remaining := -1
	if !full && !s.vrmSkip && !s.menuPending && s.vrmReveal.active(now) {
		remaining = s.vrmReveal.visibleGlyphs(now)
		s.scheduleAnimation(s.vrmReveal.nextGlyph(remaining))
	}
	for i, line := range lines[:min(3, len(lines))] {
		if remaining >= 0 {
			for offset := range line {
				if remaining == 0 {
					draw(line[:offset], bodyX, firstY+i*pitch, lineWidth)
					return
				}
				remaining--
			}
		}
		draw(line, bodyX, firstY+i*pitch, lineWidth)
	}
}

func (s *Session) drawCamoPlate(cached **messageArtwork, name string) {
	if *cached == nil {
		img := s.vrmImage(name)
		if img == nil {
			return
		}
		// The ALP provides the shape and alpha. The original text window
		// resolves the fill separately through its color settings table.
		color := s.camoSettings.PlateColor
		if color == 0 {
			color = camoColor(s.params.ColorSettings, "ウィンドウ背景色")
		}
		if color == 0 {
			color = 0xff60464c
		}
		surface := gfx.New(img.Width, img.Height)
		for i := 0; i < len(surface.Pix); i += 4 {
			surface.Pix[i], surface.Pix[i+1], surface.Pix[i+2], surface.Pix[i+3] =
				byte(color), byte(color>>8), byte(color>>16), img.Pix[i+3]
		}
		*cached = &messageArtwork{surface: surface, x: img.OffsetX, y: img.OffsetY}
	}
	art := *cached
	s.frame.BlendPlate(art.surface, art.x, art.y, s.vrmOpacity)
}

func camoColor(group *format.SettingTag, name string) uint32 {
	if group == nil {
		return 0
	}
	if group.Name == name {
		for _, setting := range group.Values {
			if setting.Key == "Value" {
				color, _ := vrmRGB(setting.Value)
				return color
			}
		}
	}
	for i := range group.Children {
		if color := camoColor(&group.Children[i], name); color != 0 {
			return color
		}
	}
	return 0
}

func (s *Session) camoLogButtons() []vrmButton {
	buttons := []vrmButton{
		{key: "back", label: "戻る", enabled: true, rect: image.Rect(0, 0, 180, 52)},
		vrmStates("log-up", "前へ", "バックボタン上", "", "ターゲット", "クリック", "", s.vrmLogOffset+camoLogRows < len(s.backlog)),
		vrmStates("log-down", "次へ", "バックボタン下", "", "ターゲット", "クリック", "", s.vrmLogOffset > 0),
	}
	for i := range buttons[1:] {
		at := i + 1
		vert := [...]string{"上", "下"}[i]
		buttons[at].base = "バックボタン" + vert + ".alp"
	}
	first, last := s.camoLogRange()
	for i := first; i < last; i++ {
		at := 36 + (i-first)*132
		buttons = append(buttons, camoAt("log-voice:"+strconv.Itoa(i), "音声再生", "ボイスマーク", "", "", "", image.Rect(114, at+26, 220, at+56)))
		buttons[len(buttons)-1].enabled = i < len(s.vrmBacklogVoices) && len(s.vrmBacklogVoices[i]) > 0
		if !buttons[len(buttons)-1].enabled {
			buttons[len(buttons)-1].base = ""
		}
	}
	return buttons
}

func (s *Session) camoLogRange() (int, int) {
	last := max(0, len(s.backlog)-s.vrmLogOffset)
	return max(0, last-camoLogRows), last
}

func (s *Session) scrollCamoLog(delta int) {
	s.vrmLogOffset = min(max(0, len(s.backlog)-camoLogRows), max(0, s.vrmLogOffset+delta))
	s.invalidate()
}

func (s *Session) dragCamoLog(y int32) {
	delta := y - s.vrmPointerY
	if delta >= 42 || delta <= -42 {
		s.scrollCamoLog(int(delta / 42))
		s.vrmPointerY = y
	}
}

func (s *Session) drawCamoLog(now time.Time) {
	s.drawScene(s.frame, now)
	s.frame.MulColor(91, 73, 96)
	s.vrmSprite("バックバー.alp")
	count := max(1, len(s.backlog)-camoLogRows)
	s.vrmAt("バックバーカーソル.alp", 1216, 606-532*s.vrmLogOffset/count)
	s.vrmText("戻る", 41, 35, 24, 0xffffffff)
	first, last := s.camoLogRange()
	for i := first; i < last; i++ {
		y := 36 + (i-first)*132
		s.vrmAt("バック文字枠.alp", 241, y)
		s.textRuns = append(s.textRuns, layoutMessage(s.backlog[i].Text, "", 263, y+24, 725, 103)...)
	}
}

func (s *Session) camoRightClick() (core.Step, bool, error) {
	key := "back"
	if s.vrmConfirm != "" || s.slotMenu.confirm {
		key = "cancel"
	} else if s.screen == menuNone {
		if s.dialogueHidden {
			s.dialogueHidden = false
			s.invalidate()
			return s.step, true, nil
		}
		key = "system"
		if !s.camoSettings.RightMenu {
			key = "dialogue-hide"
		}
	} else if s.screen == menuCamoMap {
		key = "map-menu"
	}
	step, err := s.activateCamoButton(key, 0)
	return step, true, err
}

func (s *Session) playCamoChoice(key string) (core.Step, error) {
	index, err := strconv.ParseUint(strings.TrimPrefix(key, "choice:"), 10, 32)
	if err != nil {
		return s.step, nil
	}
	return s.Choose(uint32(index))
}
