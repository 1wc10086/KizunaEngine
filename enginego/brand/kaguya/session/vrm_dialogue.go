package session

import (
	"fmt"
	"image"
	"strings"

	"kizuna/enginego/core"
)

func (s *Session) originalDialogueButtons() []vrmButton {
	if len(s.shortAlbum.tabs)>0 { return s.shortDialogueButtons() }
	if s.prestar {
		return s.prestarDialogueButtons()
	}
	var buttons []vrmButton
	for _, item := range []menuButton{
		{"quick-load", "クイックロード", s.hasQuickSlots && !s.replaying},
		{"quick-save", "クイックセーブ", !s.replaying},
		{"load", "ロード", s.hasSlots && !s.replaying},
		{"save", "セーブ", !s.replaying},
		{"auto", "オート", true},
		{"skip", "スキップ", true},
		{"voice-replay", "ボイス", len(s.lastVoices) != 0},
		{"opacity", "透明度", true},
		{"status", "好感度", s.machine != nil && !s.replaying},
		{"title", "タイトル", true},
		{"dialogue-hide", "非表示", true},
	} {
		// The replay stop control occupies the normal title button's cell.
		if s.replaying && item.key == "title" {
			item.key, item.label = "stop-replay", "ストップ"
		}
		button := vrmButton{
			key: item.key, label: item.label, enabled: item.enabled,
			base: "コマンドオン" + item.label + ".alp", locked: "コマンドオフ" + item.label + ".alp",
			target: "コマンドターゲット" + item.label + ".alp", click: "コマンドクリック" + item.label + ".alp",
		}
		// Keep the authored hit rectangle even when the corresponding
		// bitmap has been evicted from the image cache.
		button.rect = s.vrmRect(vrmButton{base: "コマンド範囲" + item.label + ".alp"})
		switch item.key {
		case "auto":
			if s.vrmAuto {
				button.base = "コマンドプレイオート.alp"
			}
		case "skip":
			if s.vrmSkip {
				button.base = "コマンドプレイスキップ.alp"
			}
		}
		buttons = append(buttons, button)
	}
	if s.vrmOpacityOpen {
		buttons = append(buttons, vrmButton{key: "opacity-level", label: "透明度", enabled: true,
			rect: s.storyOpacity().bounds()})
	}
	return buttons
}

const nativeLogRows = 4

func (s *Session) originalLogButtons() []vrmButton {
	out := []vrmButton{
		{key: "back", label: "戻る", enabled: true, rect: image.Rect(0, 0, 170, 62)},
		{key: "log-up", label: "前へ", base: "ログオン上.alp", locked: "ログオフ上.alp",
			target: "ログターゲット上.alp", click: "ログクリック上.alp", enabled: s.vrmLogOffset+nativeLogRows < len(s.backlog)},
		{key: "log-down", label: "次へ", base: "ログオン下.alp", locked: "ログオフ下.alp",
			target: "ログターゲット下.alp", click: "ログクリック下.alp", enabled: s.vrmLogOffset > 0},
	}
	first := max(0, len(s.backlog)-nativeLogRows-s.vrmLogOffset)
	last := max(first, len(s.backlog)-s.vrmLogOffset)
	for i := first; i < last; i++ {
		y := 68 + (i-first)*150
		rect := image.Rect(162, y, 202, y+32)
		if s.smallLINK() {
			y = 55 + (i-first)*142
			rect = image.Rect(170, y, 217, y+41)
		}
		out = append(out, vrmButton{key: fmt.Sprintf("log-voice:%d", i), label: "音声再生", enabled: len(s.vrmBacklogVoices[i]) != 0,
			base: "音声再生オン.alp", locked: "音声再生オフ.alp", click: "音声再生クリック.alp", target: "音声再生ターゲット.alp",
			rect: rect, drawAt: true})
	}
	return out
}

func (s *Session) drawOriginalLog() {
	s.vrmSprite("ログ枠.alp")
	first := max(0, len(s.backlog)-nativeLogRows-s.vrmLogOffset)
	last := max(first, len(s.backlog)-s.vrmLogOffset)
	for i := first; i < last; i++ {
		x, y, width := 220, 54+(i-first)*150, 785
		if s.smallLINK() {
			x, y, width = 151, 16+(i-first)*142, 639
		}
		s.vrmAt("ログ文章枠.alp", x, y)
		text := s.backlog[i].Text
		textX := x + 19
		if s.smallLINK() {
			textX = 227
		}
		s.textRuns = append(s.textRuns, layoutMessage(text, "", textX, y+30, width, 116)...)
	}
	cursorX, cursorY, travel := 1126, 520, 411
	if s.smallLINK() {
		cursorX, cursorY, travel = 921, 498, 426
	}
	if len(s.backlog) > nativeLogRows {
		cursorY -= travel * s.vrmLogOffset / (len(s.backlog) - nativeLogRows)
	}
	s.vrmAt("ログカーソル.alp", cursorX, cursorY)
}

func (s *Session) originalNameButtons() []vrmButton {
	// Early releases open a system dialog and ship no title name plate.
	if s.earlyTitle && s.screen == menuName {
		buttons := s.camoNameButtons()
		if s.params.Field2C&3 == 0 {
			buttons[0].enabled, buttons[1].enabled = true, true
		}
		return s.desktopButtons(buttons)
	}
	buttons := []vrmButton{
		{key: "name-last", label: "苗字", enabled: true, rect: image.Rect(416, 317, 586, 362)},
		{key: "name-first", label: "名前", enabled: true, rect: image.Rect(648, 317, 877, 362)},
		{key: "name-default", label: "初期設定", enabled: true, rect: image.Rect(362, 436, 517, 485),
			target: "タイトル画面_名前変更_初期設定target.alp", click: "タイトル画面_名前変更_初期設定click.alp"},
		{key: "name-apply", label: "決定", enabled: true, rect: image.Rect(542, 436, 738, 485),
			target: "タイトル画面_名前変更_決定target.alp", click: "タイトル画面_名前変更_決定click.alp"},
		{key: "name-cancel", label: "閉じる", enabled: true, rect: image.Rect(762, 436, 917, 485),
			target: "タイトル画面_名前変更_閉じるtarget.alp", click: "タイトル画面_名前変更_閉じるclick.alp"},
	}
	return buttons
}

func (s *Session) drawOriginalName() {
	if s.earlyTitle && s.screen == menuName {
		s.drawOriginalSettings()
		for _, button := range s.originalSettingsButtons() {
			s.drawVRMButton(button)
		}
		s.drawDesktopNamePanel()
		return
	}
	s.drawNameBackdrop()
	s.vrmSprite(s.namePlate(""))
	last, first := s.vrmNamesForDrawing()
	s.vrmText(last, 437, 352, 28, 0xff40313d)
	s.vrmText(first, 669, 352, 28, 0xff40313d)
}

// Some archives rename only the plate, keeping 名前変更 for the buttons.
func (s *Session) namePlate(suffix string) string {
	name := "タイトル画面_名前変更" + suffix + ".alp"
	if s.edition == mamaPicker {
		return "タイトル画面_初期設定" + suffix + ".alp"
	}
	return name
}

func (s *Session) drawNameBackdrop() {
	s.vrmSprite("タイトル画面ベース.bmp")
	for _, item := range s.originalTitleButtons() {
		s.drawVRMButton(item)
	}
}

func (s *Session) vrmNamesForDrawing() (last, first string) {
	last, first = s.vrmNameLast, s.vrmNameFirst
	if s.vrmNamePrompt {
		if s.vrmNamePart == "first" {
			first = s.vrmNameDraft
		} else {
			last = s.vrmNameDraft
		}
	}
	return last, first
}

func (s *Session) SubmitName(name string) bool {
	if !s.vrmNamePrompt {
		return false
	}
	name = strings.TrimSpace(name)
	if name != "" && len([]rune(name)) <= 8 {
		if s.vrmNamePart == "first" {
			s.vrmNameFirst = name
		} else {
			s.vrmNameLast = name
		}
	}
	s.vrmNamePrompt = false
	s.step = core.StepAwaitTitle
	s.invalidate()
	return true
}

// The host opens its transparent IME over the original name plate. The
// draft stays in Go so the artwork and the input text share one viewport.
func (s *Session) PromptDialog() core.PromptDialog {
	if !s.vrmNamePrompt {
		return core.PromptDialog{}
	}
	return core.PromptDialog{Active: true, MaxLength: 8, Edit: s.vrmNameDraft}
}

func (s *Session) SetPromptText(text string) {
	if !s.vrmNamePrompt {
		return
	}
	runes := []rune(text)
	s.vrmNameDraft = string(runes[:min(8, len(runes))])
	s.invalidate()
}

func (s *Session) originNameFocus(part string) (core.Step, error) {
	if s.vrmNamePrompt {
		if s.vrmNamePart == part {
			return s.step, nil
		}
		s.SubmitName(s.vrmNameDraft)
	}
	s.vrmNamePart = part
	s.vrmNameDraft = s.vrmNameLast
	if part == "first" {
		s.vrmNameDraft = s.vrmNameFirst
	}
	s.vrmNamePrompt = true
	s.step = core.StepAwaitName
	s.invalidate()
	return s.step, nil
}

func (s *Session) originalCommand(key string) (core.Step, error) {
	switch key {
	case "auto", "skip":
		s.raiseHostRequest(key)
	case "voice-replay":
		s.playLineVoice(s.lastVoices, s.advanced.loop && !s.vrmAuto && !s.vrmSkip)
		if s.advanced.hideReplay && s.lineVoice.path != "" {
			s.dialogueHidden = true
		}
	case "opacity":
		s.vrmOpacityOpen = !s.vrmOpacityOpen
	case "dialogue-hide":
		s.dialogueHidden = true
	case "save":
		s.resumeStep = s.step
		s.showSlots(menuSave)
	case "load":
		s.resumeStep = s.step
		s.showSlots(menuLoad)
	case "status":
		s.statusTab = 0
		s.resumeStep = s.step
		s.setMenu(menuStatus)
	}
	s.invalidate()
	return s.step, nil
}

// The choice plate is an unanchored original sprite. Fit the stack between
// the top of the viewport and the dialogue window so long choice lists fit.
func (s *Session) originalChoiceButtons() []vrmButton {
	width, choiceWidth, choiceHeight, bottom := 1280, 962, 68, 475
	if s.params != nil && s.params.Width == 1024 {
		width, choiceWidth, bottom = 1024, 801, 412
	}
	if len(s.choices) == 0 {
		return nil
	}
	row := max(1, min(choiceHeight+8, (bottom-25)/len(s.choices)))
	height := min(choiceHeight, row)
	top := (bottom - row*len(s.choices)) / 2
	out := make([]vrmButton, 0, len(s.choices))
	for i, choice := range s.choices {
		x, y := (width-choiceWidth)/2, top+i*row
		if s.prestar && len(s.choices) <= 3 {
			// 原始选择表有三个固定槽位，间距 105 像素。
			x, y = 115, 107+i*105
		}
		out = append(out, vrmButton{
			key: fmt.Sprintf("choice:%d", i), label: choice.Name, enabled: !choice.Disabled,
			base: "選択肢.alp", target: "選択肢ターゲット.alp", click: "選択肢クリック.alp",
			rect: image.Rect(x, y, x+choiceWidth, y+height), drawAt: true,
		})
	}
	return out
}

func (s *Session) drawOriginalChoiceLabel(button vrmButton) {
	size := min(msgFontSize, button.rect.Dy()/2)
	width := 0
	for _, r := range button.label {
		width += textWidth(r)
	}
	if width > 0 {
		size = min(size, max(1, (button.rect.Dx()-36)*msgFontSize/width))
	}
	s.drawCamoCenteredText(button.label, button.rect, size, 0xff4e354d)
}
