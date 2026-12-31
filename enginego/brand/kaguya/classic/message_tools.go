package classic

import (
	"fmt"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
	"strings"
)

// 部分作品把常态图画在消息框内，只提供焦点和按下两张差分。
// 这一类按钮空闲时保留底图，不在透明区域重复混合底图。
type messageTool struct {
	item                  core.TitleMenuItem
	normal, over, pressed *format.Image
}

func (s *Session) addTool(key string, normal, over, pressed *format.Image, x, y int) {
	im := normal
	if im == nil {
		im = over
	}
	if im == nil || x < 0 || y < 0 || x >= s.info.Width || y >= s.info.Height {
		return
	}
	// KATEONE 右侧两张按钮图包含屏幕外的透明边。与 Blend 一样只裁剪可见区域。
	s.ui.tools = append(s.ui.tools, messageTool{button("msg."+key, "", x, y, min(im.Width, s.info.Width-x), min(im.Height, s.info.Height-y)), normal, over, pressed})
}
func (s *Session) linkTools() {
	u := &s.ui
	if u.message == nil {
		return
	}
	switch {
	case s.linkSave == linkVer3Line:
		// 首版 AP 没有锚点。原程序从 0x4f1688 取九个控件，每项十个 DWORD。
		for j, key := range []string{"save", "load", "x", "back", "auto", "skip", "voice", "qsave", "qload"} {
			stem := "ボタン" + key
			s.addTool(key, s.art(stem+"オン"), s.art(stem+"重"), s.art(stem+"クリック"), 705+j%3*31, 505+j/3*31)
		}
		u.textX, u.textY, u.textW, u.fontSize = 19, 513, 656, 20
		u.speakerX, u.speakerY = 87, 472
	case s.records != nil:
		for _, key := range []string{"load", "save", "qload", "qsave", "voice", "auto", "skip", "back", "x"} {
			stem := "ボタン" + key
			if im := s.plate(stem+"オフ"); im != nil {
				s.addTool(key, im, s.plate(stem+"重"), s.plate(stem+"クリック"), im.OffsetX, im.OffsetY)
			}
		}
	case u.bar != nil:
		for _, key := range []string{"load", "save", "voice", "auto", "skip", "back", "winoff"} {
			stem := "ボタン" + key
			if n := s.plate(stem + "0"); n != nil {
				s.addTool(key, n, s.plate(stem+"1"), s.plate(stem+"2"), n.OffsetX, n.OffsetY)
			}
		}
	case s.vfs.HasEntry("vrm.arc", "メッセボタン01カ.alp"):
		for j, key := range []string{"skip", "back", "auto", "voice", "winoff"} {
			stem := fmt.Sprintf("メッセボタン%02d", j+1)
			if over := s.plate(stem + "カ"); over != nil {
				s.addTool(key, nil, over, s.plate(stem+"ク"), over.OffsetX, over.OffsetY)
			}
		}
		u.textY = 388
	case s.vfs.HasEntry("vrm.arc", "ボタンautoオン.alp"):
		for j, key := range []string{"skip", "auto", "back", "qsave", "qload", "voice", "x"} {
			stem := "ボタン" + key
			s.addTool(key, nil, s.art(stem+"重"), s.art(stem+"クリック"), []int{741, 754, 755, 5, 8, 21, 1}[j], 491+[]int{10, 29, 50, 44, 64, 84, 87}[j])
		}
		u.textX, u.textY, u.textW = 91, 505, 648
	case s.vfs.HasEntry("vrm.arc", "mb1on.alp"):
		for j, key := range []string{"back", "auto", "skip", "load", "winoff"} {
			stem := fmt.Sprintf("mb%d", j+1)
			s.addTool(key, nil, s.art(stem+"on"), s.art(stem+"cl"), 27+[]int{423, 456, 494, 529, 565}[j], 392)
		}
		u.textX, u.textY, u.textW = 156, 409, 443
	case s.vfs.HasEntry("vrm.arc", "butt00.alp"):
		for j, key := range []string{"winoff", "skip", "back"} {
			stem := fmt.Sprintf("butt%02d", j)
			s.addTool(key, s.art(stem), s.art(stem+"_n"), s.art(stem+"_c"), []int{599, 532, 565}[j], 382)
		}
		u.textW = 490
	case s.vfs.HasEntry("vrm.arc", "文字枠.alp"):
		u.textY = 531
		u.textX = 29
		u.textW = 742
	}
}
func (s *Session) advTools(sheet *format.Image) {
	if s.book == nil {
		return
	}
	add := func(k string, sx, sy, w, h, shift, x, y int) {
		s.addTool(k, cut(sheet, sx, sy, w, h, 0, 0), cut(sheet, sx+shift, sy, w, h, 0, 0), nil, x, y)
	}
	switch s.book.cg {
	case 0x42da48:
		for j, k := range []string{"skip", "back", "auto"} {
			add(k, 0, 46+j*24, 59, 24, 59, 564, 361+j*31)
		}
	case 0x49c158, 0x4a8790, 0x49aa80:
		for j, k := range []string{"skip", "back", "auto", "voice"} {
			add(k, 160+j*40, 226, 40, 18, 200, 419+j*40, 458)
		}
	case 0x46c0a0:
		for j, k := range []string{"skip", "back", "auto", "voice"} {
			add(k, 111+j*38, 79, 38, 18, 190, 403+j*38, 361)
		}
	case 0x4a43b8:
		for j, k := range []string{"skip", "back", "auto", "voice", "qsave", "qload"} {
			add(k, (j%2)*51, 166+(j/2)*33, 51, 33, 102, 696+(j%2)*51, 490+(j/2)*33)
		}
	case 0x4a9618:
		for j, k := range []string{"skip", "back", "auto", "voice"} {
			add(k, j*40, 120, 40, 28, 160, 15+j*40, 450)
		}
	}
}
func (s *Session) drawTool(r core.TitleMenuItem) bool {
	if !strings.HasPrefix(r.Key, "msg.") {
		return false
	}
	for _, t := range s.ui.tools {
		if t.item.Key != r.Key {
			continue
		}
		im := t.normal
		if s.focus == r.Key || r.Key == "msg.auto" && s.auto || r.Key == "msg.skip" && s.skip {
			im = t.over
			if s.down && s.focus == r.Key && t.pressed != nil {
				im = t.pressed
			}
		}
		s.stamp(im, int(r.X), int(r.Y), (100-s.transparency)*256/100)
		return true
	}
	return false
}
func (s *Session) host(action string) { s.request = action; s.requestSerial++ }
func (s *Session) toolAction(key string) error {
	switch key {
	case "auto":
		s.SetOption(2, !s.auto)
	case "skip":
		s.SetOption(1, !s.skip)
	case "winoff", "x":
		s.pauseText()
		s.hidden = true
	case "voice":
		if s.clip != "" {
			s.repeatVoice(s.line.Speaker, s.clip)
		}
	case "back":
		s.openPanel("backlog")
	case "qsave", "qload":
		if key == "qsave" && s.confirmQuickSave || key == "qload" && s.confirmQuickLoad {
			s.openPanel(key)
			return nil
		}
		return s.quick(key == "qsave")
	case "load":
		s.openPanel("load")
	case "save":
		s.openPanel("save")
	}
	s.dirty = true
	return nil
}
