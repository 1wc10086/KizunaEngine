package classic

import (
	"strings"
	"unicode/utf8"

	"kizuna/enginego/core"
)

// RT_MENU 中命令号在 MFC 与早期手写窗口间会复用。保留盘片自己的
// 菜单文字，按可识别的命令映射功能，不执行 PE 中的窗口过程。
func menuCommands(b []byte, p program) map[string]string {
	cmds := make(map[string]string)
	for _, blob := range resourceBlobs(b, p, 4, []int{101, 128}) {
		if len(blob) < 4 || word(blob) != 0 {
			continue
		}
		r := dialogReader{b: blob, pos: 4 + word(blob[2:])}
		for j := 0; j < 256 && !r.failed && r.pos < len(blob); j++ {
			flags := r.u16()
			if flags&16 == 0 {
				r.u16()
			}
			_, label := r.field()
			if r.failed {
				break
			}
			label, _, _ = strings.Cut(label, "\t")
			label, _, _ = strings.Cut(label, "(&")
			label = strings.TrimRight(label, ". ")
			var key string
			switch label {
			case "セーブ", "ｾｰﾌﾞ":
				key = "save"
			case "ロード", "ﾛｰﾄﾞ":
				key = "load"
			case "設定", "設定変更", "環境設定":
				key = "settings"
			case "タイトルに戻る", "タイトルへ戻る", "ﾀｲﾄﾙに戻る":
				key = "title"
			case "ゲーム終了", "終了":
				key = "exit"
			case "戻る":
				key = "back"
			}
			if key != "" {
				cmds[key] = label
			}
		}
	}
	return cmds
}
func (s *Session) commandWindow() bool {
	return len(s.ui.commands) > 0 && (s.panel.page == "menu" || s.panel.page == "advanced" || s.panel.page == "speakers" || s.panel.page == "exit" || s.panel.page == "qsave" || s.panel.page == "qload" || s.panel.page == "overwrite" || s.panel.page == "title" || s.panel.page == "bonus")
}
func (s *Session) commandItems() []core.TitleMenuItem {
	var out []core.TitleMenuItem
	w, h := s.info.Width, s.info.Height
	add := func(key, label string) {
		if v := s.ui.commands[key]; v != "" {
			label = v
		}
		out = append(out, button(key, label, w/2-122, 0, 244, 36))
	}
	if s.step == core.StepAwaitInput {
		add("save", "セーブ")
	}
	if s.hasNativeSlots() {
		add("load", "ロード")
	}
	add("gallery", "ＣＧ鑑賞")
	if s.book != nil && len(s.book.entries) > 0 {
		add("replay", "シーン回想")
	}
	add("settings", "設定")
	if s.step != core.StepAwaitTitle {
		add("title", "タイトルに戻る")
	}
	add("back", "戻る")
	for i := range out {
		out[i].Y = int32((h-len(out)*36)/2 + 36*i)
	}
	return out
}
func (s *Session) drawCommands(items []core.TitleMenuItem) {
	if s.step == core.StepAwaitTitle {
		s.frame.Blit(s.title, 0, 0)
	} else if s.stage != nil {
		s.frame.Blit(s.stage, 0, 0)
	} else {
		s.frame.Clear(0xff000000)
	}
	if len(items) == 0 {
		return
	}
	x, y, right, bottom := s.info.Width, s.info.Height, 0, 0
	for _, r := range items {
		x = min(x, int(r.X))
		y = min(y, int(r.Y))
		right = max(right, int(r.X)+int(r.Width))
		bottom = max(bottom, int(r.Y)+int(r.Height))
	}
	fill := s.frame.FillRect
	fill(x-7, y-7, right-x+14, bottom-y+14, 0xff777777)
	fill(x-7, y-7, right-x+12, bottom-y+12, 0xffffffff)
	fill(x-5, y-5, right-x+10, bottom-y+10, 0xffd4d0c8)
	for _, r := range items {
		a, b, w, h := int(r.X), int(r.Y), int(r.Width), int(r.Height)
		if s.focus == r.Key {
			fill(a, b, w, h, 0xff0a246a)
		} else if s.panel.page != "menu" {
			fill(a, b, w, 1, 0xffffffff)
			fill(a, b, 1, h, 0xffffffff)
			fill(a, b+h-1, w, 1, 0xff808080)
			fill(a+w-1, b, 1, h, 0xff808080)
		}
	}
}
func (s *Session) commandText() []core.TextRun {
	var out []core.TextRun
	for _, r := range s.panelItems() {
		n := max(1, utf8.RuneCountInString(r.Label))
		size := max(8, min(17, (int(r.Width)-8)/n, int(r.Height)*2/3))
		color := uint32(0xff101010)
		if r.Key == s.focus {
			color = 0xffffffff
		}
		x := int(r.X) + (int(r.Width)-size*n)/2
		if s.panel.page == "menu" {
			x = int(r.X) + 22
		}
		out = append(out, core.TextRun{Text: r.Label, Color: color, Size: int32(size), Width: int32(r.Width), X: int32(x), Y: r.Y + int32((int(r.Height)+size)/2)})
	}
	return out
}
