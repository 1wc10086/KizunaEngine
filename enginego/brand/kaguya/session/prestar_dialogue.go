package session

import (
	"image"
	"unicode/utf8"
)

// Prestar 将常驻消息工具与右侧命令栏分成两张表。两者的部分图片
// 占用同一片屏幕，必须让绘制和命中只使用当前打开的一张表。
func (s *Session) prestarDialogueButtons() []vrmButton {
	if s.prestarPanel {
		return s.prestarCommands()
	}
	buttons := make([]vrmButton, 0, 8)
	for _, item := range [...]menuButton{
		{"voice-replay", "ボイス", len(s.lastVoices) != 0},
		{"dialogue-hide", "×", true},
		{"opacity", "透明度", true},
		{"quick-save", "クイックセーブ", !s.replaying},
		{"quick-load", "クイックロード", s.hasQuickSlots && !s.replaying},
		{"auto", "オート", true},
		{"skip", "スキップ", true},
	} {
		b := s.prestarButton("メッセ", item)
		switch item.key {
		case "opacity":
			b.click = b.target
		case "auto":
			if s.vrmAuto {
				b.base = "メッセプレイオート.alp"
			}
		case "skip":
			if s.vrmSkip {
				b.base = "メッセプレイスキップ.alp"
				b.target, b.click = b.base, b.base
			}
		}
		buttons = append(buttons, b)
	}
	if s.vrmOpacityOpen {
		buttons = append(buttons, vrmButton{key: "opacity-level", label: "透明度", enabled: true,
			rect: s.storyOpacity().bounds()})
	}
	return buttons
}

func (s *Session) prestarButton(prefix string, item menuButton) vrmButton {
	suffix := item.label + ".alp"
	b := vrmButton{
		key: item.key, label: item.label, enabled: item.enabled,
		base: prefix+"オン"+suffix, locked: prefix+"オフ"+suffix,
		target: prefix+"ターゲット"+suffix, click: prefix+"クリック"+suffix,
	}
	// 常态图只包围文字，鼠标经过时的高亮图才覆盖整块可点击区域。
	b.rect = s.vrmRect(vrmButton{base: b.target})
	return b
}

func (s *Session) prestarCommands() []vrmButton {
	items := [...]menuButton{
		{"dialogue-hide", "ウィンドウ消去", true},
		{"save", "セーブ", !s.replaying},
		{"load", "ロード", s.hasSlots && !s.replaying},
		{"quick-save", "クイックセーブ", !s.replaying},
		{"quick-load", "クイックロード", s.hasQuickSlots && !s.replaying},
		{"voice-replay", "ボイス", len(s.lastVoices) != 0},
		{"stop-replay", "ストップ", s.replaying},
	}
	out := make([]vrmButton, 0, len(items))
	for _, item := range items {
		out = append(out, s.prestarButton("コマンド", item))
	}
	return out
}

// 部分短篇把开始按钮放在右上角。触屏没有悬停阶段，绘制和点击
// 都要用同一块空白区域，避免第一次按下直接启动游戏。
func (s *Session) shortConfigRect() image.Rectangle {
	r:=image.Rect(674,0,800,40)
	if s.screen!=menuTitle { return r }
	buttons:=s.originalTitleButtons()
	for {
		right:=r.Max.X
		for _,b:=range buttons {
			if box:=s.vrmRect(b); box.Overlaps(r) { right=min(right,box.Min.X) }
		}
		if right==r.Max.X || right<126 { return r }
		r=image.Rect(right-126,0,right,40)
	}
}

func (s *Session) topButtons() []vrmButton {
	if len(s.shortAlbum.pages)>0 {
		return []vrmButton{{key:"config",label:"設定",rect:s.shortConfigRect(),enabled:true}}
	}
	if !s.prestar {
		return originalTopButtons()
	}
	return []vrmButton{
		s.prestarButton("メニュー", menuButton{"windowed", "ウィンドウ", true}),
		s.prestarButton("メニュー", menuButton{"fullscreen", "フルスクリーン", true}),
		s.prestarButton("メニュー", menuButton{"config", "コンフィグ", true}),
	}
}

// 鼠标可以悬停在右边缘调出命令栏。触屏用单击展开，下一次点击才
// 能激活命令，避免打开菜单的手势同时触发存读档。拖动滑杆时不抢输入。
func (s *Session) prestarPanelInput(op uint32, x, y int32) bool {
	if !s.prestar || s.screen != menuNone || !s.awaitingText || s.menuPending ||
		s.dialogueHidden || !s.showMessageFrame || s.vrmConfirm != "" || s.vrmOpacityOpen {
		return false
	}
	if s.prestarPanel {
		if op == pointerRight || op == pointerCancel ||
			(op == pointerMove || op == pointerTap || op == pointerRelease) &&
				!image.Pt(int(x), int(y)).In(image.Rect(902, 369, 1024, 600)) {
			s.prestarPanel, s.vrmPointerDown, s.vrmDragged = false, false, false
			s.menuHover, s.vrmPressed = "", ""
			s.invalidate()
			return true
		}
	} else if (op == pointerTap || op == pointerRelease || op == pointerMove && !s.vrmPointerDown) &&
		x >= 994 && x < 1024 && y >= 369 && y < 600 && s.vrmPressed == "" && !s.vrmDragged {
		s.prestarPanel, s.vrmTop, s.vrmPointerDown = true, false, false
		s.menuHover = ""
		s.invalidate()
		return true
	}
	return false
}

// 原版名字使用三段拼接的独立名牌。中片每增加一个全角字延长 22px，
// 名牌不参与正文换行，空白旁白也不保留上一个说话人的底图。
func (s *Session) prestarNamePlate() int {
	count := min(24, utf8.RuneCountInString(s.speaker))
	if count == 0 {
		return 0
	}
	s.vrmSprite("名前蘭左.alp")
	x := 283
	for i := 5; i < count; i++ {
		s.vrmAt("名前蘭中.alp", x, 427)
		x += 22
	}
	s.vrmAt("名前蘭右.alp", x, 427)
	return max(5, count)*22
}

// 右端的语音按钮从 x=833 开始。常规行最多容纳 28 个全角字，
// 译文超长时保留原来的三行容量，绘制阶段再按最长行等比缩小字号。
func (s *Session) prestarLines() ([]string, int) {
	lines := wrapText(s.text, 28*msgFontSize)
	if len(lines) <= 3 {
		return lines, 22
	}
	lines = wrapText(s.text, vrmMessageWidth*msgFontSize/vrmMessageFont)
	font := 22
	for _, line := range lines {
		span := 0
		for _, r := range line {
			span += textWidth(r)
		}
		if span > 0 {
			font = min(font, max(1, 616*msgFontSize/span))
		}
	}
	return lines, font
}
