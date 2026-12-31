package classic

import (
	"fmt"
	"kizuna/enginego/core"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 保留模板的对话框单位，在整个窗口上统一缩放。绘制、触控、
// CAPI 语义按钮都使用同一个矩形，避免分开取整后压住相邻的滑块。
type widget struct {
	core.TitleMenuItem
	kind    string
	checked bool
	value   int
}

func (s *Session) nativeDialog() bool {
	return s.panel.page == "settings" && s.panel.tab >= 0 && s.panel.tab < len(s.ui.dialogs)
}
func (s *Session) dialogWidgets() []widget {
	p := &s.panel
	d := s.ui.dialogs[p.tab]
	w, h := s.info.Width, s.info.Height
	tabs := s.ui.dialogs
	tabH := 0
	if len(tabs) > 1 {
		tabH = 34
	}
	// 顶部预留页签条、底部预留按钮栏，客户区整体下移到页签下方。
	avail := max(40, h-16-tabH-42)
	scale := min((w-46)*1000/max(1, 2*d.w), avail*1000/max(1, d.h), 3600)
	width, height := d.w*2*scale/1000, d.h*scale/1000
	left, top := (w-width)/2, 8+tabH+(avail-height)/2
	var out []widget
	add := func(kind, key, label string, x, y, cw, ch int, enabled, checked bool, val int) {
		if cw < 1 || ch < 1 {
			return
		}
		r := button(key, label, x, y, cw, ch)
		r.Enabled = enabled
		out = append(out, widget{r, kind, checked, val})
	}
	if len(tabs) > 1 {
		tabWidth := (w - 40) / len(tabs)
		for j, t := range tabs {
			add("tab", "tab:"+strconv.Itoa(j), t.title, 20+j*tabWidth, 8, tabWidth-1, tabH-4, true, j == p.tab, 0)
		}
	}
	sound := d.id == 210 || d.id == 105
	for j, c := range d.controls {
		x, y := left+c.x*width/d.w, top+c.y*height/d.h
		cw, ch := c.w*width/d.w, c.h*height/d.h
		label := strings.Join(strings.Fields(strings.ReplaceAll(c.label, "&", "")), " ")
		if s.book != nil && s.book.cg == 0x4a43b8 && d.id == 102 && c.id == 0x3f6 && !s.book.academyMenuEnabled {
			label = "？？？"
		}
		key, kind := "", "static"
		checked := false
		val := 0
		if c.id == 1 || c.id == 2 {
			continue
		}
		if c.class == 0x80 {
			switch c.style & 15 {
			case 7:
				kind = "frame"
			case 2, 3, 4, 5, 6, 9:
				kind = "check"
			default:
				kind = "button"
			}
		}
		if strings.EqualFold(c.name, "msctls_trackbar32") {
			kind, label = "slider", ""
			track := -1
			if sound {
				switch c.id {
				case 0x3fa:
					track = 0
				case 0x3ed:
					track = 1
				case 0x3ee:
					track = 2
				}
			} else if d.id == 135 {
				switch c.id {
				case 0x3f9:
					track = 0
				case 0x3fa:
					track = 1
				case 0x3ed:
					track = 2
				}
			}
			switch {
			case c.id == 1052 && (d.id == 211 || d.id == 217 || d.id == 180) && s.linkDisplayOffset() != 0:
				key = "volume:effect"
				val = s.effectSlider(p.options.effectRate) * 100 / 3
			case c.id == 1053 && d.id == 217 && s.length == 1108:
				key = "volume:scroll"
				val = s.effectSlider(p.options.freeScrollRate) * 100 / 3
			case track >= 0:
				key = fmt.Sprintf("volume:%d", track)
				val = max(0, 80+p.draft.db[track]/50) * 100 / 80
			case d.id == 102 && c.id == 0x3ec || d.id == 103 && c.id == 0x3f2 || s.vfs != nil && c.id == 0x3fb:
				key = "volume:text"
				val = p.options.textRate * 25
			case d.id == 103 && c.id == 1000 || s.vfs != nil && c.id == 0x3f9:
				key = "volume:wait"
				val = 100 - p.options.speed
			}
		} else if kind == "check" || kind == "button" {
			switch {
			case d.id == 212 && c.id == 0x3e9:
				key = "color:unread:change"
			case d.id == 212 && c.id == 0x3ea:
				key = "color:unread:default"
			case d.id == 212 && c.id == 1006:
				key = "color:read:change"
			case d.id == 212 && c.id == 0x405:
				key = "color:read:default"
			case s.length == 1108 && d.id == 211 && c.id == 0x405:
				key = "showChoice"
				checked = p.options.showChoice
			case s.length == 1108 && d.id == 211 && c.id == 0x406:
				key = "choice:inside"
				checked = !p.options.showChoice && p.options.choiceInside
			case s.length == 1108 && d.id == 211 && c.id == 0x407 && strings.Contains(label, "外"):
				key = "choice:outside"
				checked = !p.options.showChoice && !p.options.choiceInside
			// 原版 KATEONE（1108 字节版）216 页：0x400 在自动存档组、0x403 在快存组，
			// 虽然按钮文字同为「ｾｰﾌﾞﾃﾞｰﾀを削除」，但分别清 asave 与 qsave（sub_4202d0/sub_420730）。
			case s.length == 1108 && d.id == 216 && c.id == 0x400:
				key = "delete:autosave"
			case s.length == 1108 && d.id == 216 && c.id == 0x403:
				key = "delete:quicksave"
			case (d.id == 210 || d.id == 105) && c.id == 0x412:
				key = "voice:preview"
			case s.length != 1108 && d.id == 210 && c.id == 0x3f9:
				key = "voice:roleNew"
			case s.length != 1108 && d.id == 210 && c.id == 0x3fb:
				key = "voice:roleOld"
			case s.length != 1108 && d.id == 210 && c.id == 0x3fc:
				key = "voice:allNew"
			case s.length != 1108 && d.id == 210 && c.id == 0x3fd:
				key = "voice:allOld"
			case s.effectKey(d.id, c.id) != "":
				key = s.effectKey(d.id, c.id)
				if v := p.options.setting(key); v != nil {
					checked = *v
				}
				if key == "thumbnail" || key == "effectSkip" {
					checked = !checked
				}
			case (d.id == 210 || d.id == 105) && c.id == 0x3f0:
				key = "switch1"
				checked = !p.draft.disabled[1]
			case (d.id == 210 || d.id == 105) && c.id == 0x3f2:
				key = "switch2"
				checked = !p.draft.disabled[2]
			case s.linkDisplayOffset() > 0 && c.id == 0x3ff && strings.Contains(label, "アンチ"):
				key = "smooth"
				checked = p.options.smooth
			case d.id == 135 && c.id >= 1021 && c.id <= 1023 && strings.Contains(label, "ミュート"):
				channel := c.id - 1021
				key = "mute" + strconv.Itoa(channel)
				checked = p.draft.disabled[channel]
			case d.id == 102 && s.voices.adv.controls[c.id] != "":
				key = "cast:" + strconv.Itoa(c.id)
				checked = !p.options.muted[s.voices.adv.controls[c.id]]
			case strings.HasPrefix(label, "ＢＧＭ") || strings.HasPrefix(label, "BGM"):
				key = "switch0"
				checked = !p.draft.disabled[0]
			case label == "効果音" || label == "効果音 ON" || label == "効果音ON":
				key = "switch1"
				checked = !p.draft.disabled[1]
			case label == "音声" || label == "音声 ON" || label == "全ての音声 ON":
				key = "switch2"
				checked = !p.draft.disabled[2]
			case s.nativeOptions.flags > 0 && c.id == 0x407 && strings.Contains(label, "音声再生時"):
				key = "hideVoice"
				checked = p.options.hideDuringVoice
			case s.nativeOptions.flags > 0 && c.id == 0x3f1 && strings.Contains(label, "スキップ中音声"):
				key = "skipVoice"
				checked = p.options.muteSkipVoice
			case s.nativeOptions.flags > 0 && c.id == 0x3f2 && strings.Contains(label, "スキップ中効果音"):
				key = "skipSE"
				checked = p.options.muteSkipSE
			case s.linkDisplayOffset() > 0 && c.id == 0x40f && strings.Contains(label, "アニメーション"):
				key = "stopAnimation"
				checked = p.options.stopAnimation
			case s.linkDisplayOffset() > 0 && c.id == 0x3fd && strings.Contains(label, "文字に影"):
				key = "shadow"
				checked = !p.options.noShadow
			case strings.Contains(label, "未読") && strings.Contains(label, "スキップ"):
				key = "unread"
				checked = !p.options.readOnly
			case (strings.Contains(label, "選択肢") || s.vfs != nil) && (strings.Contains(label, "スキップを継続") || strings.Contains(label, "スキップ継続")):
				key = "choiceStop"
				checked = !p.options.stopAtChoice
			case d.id == 102 && kind == "check" && s.roomEdition() != "" &&
				c.id >= 1000 && c.id <= 1023 && label != "" && !strings.HasPrefix(label, "その他"):
				key = "speakerMute:" + label
				checked = !p.options.muted[label]
			case c.id == 0x401 && strings.Contains(label, "音声"):
				key = "holdVoice"
				checked = !p.options.keepVoice
			case strings.Contains(label, "音声を切らない"):
				key = "holdVoice"
				checked = p.options.keepVoice
			case c.id == 0x419 && len(s.speakerNames()) > 0:
				key = "speakers"
			case s.nativeOptions.level > 0 && (label == "EASY" || label == "NORMAL" || label == "HARD"):
				level := map[string]int{"EASY": 0, "NORMAL": 1, "HARD": 2}[label]
				key = "level:" + strconv.Itoa(level)
				checked = p.options.difficulty == level
			}
		}
		enabled := key != "" && c.style&0x08000000 == 0
		if s.book != nil && s.book.cg == 0x4a43b8 && d.id == 102 && c.id == 0x3f6 {
			// 原版 sub_433980：ITEMFLAG id2（dat_4c11a0）置位前禁用ツカサ语音项。
			if s.book.academyMenuEnabled {
				label = strings.Replace(label, c.label, "ツカサ", 1)
			} else {
				enabled = false
			}
		}
		if key == "" {
			key = "resource:" + strconv.Itoa(j)
		}
		if kind == "check" {
			if checked {
				label = "☑ " + label
			} else {
				label = "☐ " + label
			}
		}
		add(kind, key, label, x, y, cw, ch, enabled, checked, val)
	}
	// 原版角色语音列表是带滚动条的 ListView，模板里取不到每一行。
	// 这里在原列表矩形内合成角色行：左侧切换新/旧，中间启停并选中，
	// 右侧循环调整该角色音量（0 到 -10000 的百分之一分贝）。
	if len(s.voices.labels) > 0 && s.nativeOptions.flags > 0 {
		var list *winControl
		for j := range d.controls {
			c := &d.controls[j]
			if c.id == 0x418 || d.id == 210 && c.id == 0x3fb {
				if c.w > 8 && c.h > 8 {
					list = c
					break
				}
			}
		}
		if list != nil {
			n := len(s.voices.labels)
			lx, ly := left+list.x*width/d.w, top+list.y*height/d.h
			lw, lh := list.w*width/d.w, list.h*height/d.h
			rowH := max(1, lh/max(1, n))
			for i := 0; i < n; i++ {
				add("button", fmt.Sprintf("voice:role:%d", i), s.voiceRoleLabel(i),
					lx, ly+i*rowH, lw, max(1, rowH-1), true, p.selected == i, 0)
			}
		}
	}
	for j, key := range []string{"apply", "back"} {
		add("button", key, []string{"OK", "キャンセル"}[j], w/2-140+j*145, h-39, 135, 28, true, false, 0)
	}
	if p.deleteConfirm != "" {
		// 模态确认层：底层控件不进入命中/键盘焦点列表，视觉上也只画确认框。
		out = nil
		bw, bh := min(380, w-80), min(190, h-120)
		bx, by := (w-bw)/2, (h-bh)/2
		title, msg := s.deleteConfirmText(p.deleteConfirm)
		out = append(out, widget{button("delete:title", title, bx+16, by+12, bw-32, 24), "static", false, 0})
		out = append(out, widget{button("delete:message", msg, bx+20, by+48, bw-40, 40), "static", false, 0})
		if p.deleteErr != "" {
			out = append(out, widget{button("delete:err", p.deleteErr, bx+20, by+88, bw-40, 20), "static", false, 0})
		}
		// 文案类静态项不能作为可点击按钮暴露给键盘导航。
		out[0].Enabled = false
		out[1].Enabled = false
		add("button", "delete:confirm", "はい", bx+44, by+bh-50, 120, 34, true, false, 0)
		add("button", "delete:cancel", "いいえ", bx+bw-164, by+bh-50, 120, 34, true, false, 0)
	}
	return out
}

// deleteConfirmText 返回原版 MessageBoxA 的标题与正文（KATEONE 0x4c9650/0x4c9614、0x4c96c0/0x4c9680）。
func (s *Session) deleteConfirmText(scope string) (string, string) {
	if scope == "asave" {
		return "オートセーブの初期化", "オートセーブされたデータを全て削除します。よろしいですか？"
	}
	return "クイックセーブの初期化", "クイックセーブされたデータを全て削除します。よろしいですか？"
}

func (s *Session) dialogItems() []core.TitleMenuItem {
	widgets := s.dialogWidgets()
	out := make([]core.TitleMenuItem, 0, len(widgets))
	for _, v := range widgets {
		if v.Enabled && v.kind != "static" {
			out = append(out, v.TitleMenuItem)
		}
	}
	return out
}
func (s *Session) dialogPointer(op uint32, x, y int32) bool {
	if !s.nativeDialog() || op != 1 && op != 3 && op != 6 {
		return false
	}
	p := &s.panel
	for _, r := range s.dialogItems() {
		if x < r.X || y < r.Y || uint32(x-r.X) >= r.Width || uint32(y-r.Y) >= r.Height {
			continue
		}
		if strings.HasPrefix(r.Key, "volume:") {
			n, span := int(x-r.X), int(r.Width)-1
			if r.Height > r.Width {
				span = int(r.Height) - 1
				n = span - int(y-r.Y)
			}
			v := (n*80 + span/2) / max(1, span)
			switch r.Key {
			case "volume:effect":
				p.options.effectRate = s.effectSlider((n*3 + span/2) / max(1, span))
			case "volume:scroll":
				p.options.freeScrollRate = s.effectSlider((n*3 + span/2) / max(1, span))
			case "volume:text":
				p.options.textRate = (v + 10) / 20
			case "volume:wait":
				p.options.speed = 100 - (v+10)/20*25
			default:
				i := int(r.Key[len(r.Key)-1] - '0')
				p.draft.db[i] = (v - 80) * 50
				if v == 0 {
					p.draft.db[i] = -10000
				}
			}
			s.dirty = true
			return true
		}
		// 角色行的左、中、右三区需要指针横坐标。其余按钮交给统一的
		// panelAction，在点击确认时只执行一次，避免按下后取消也改变选项。
		if op == 3 && strings.HasPrefix(r.Key, "voice:role:") {
			i, err := strconv.Atoi(r.Key[len("voice:role:"):])
			if err != nil || i < 0 || i >= len(s.voices.labels) {
				return false
			}
			s.focus, s.down = "", false
			p.selected = i
			w := int(r.Width)
			n := int(x - r.X)
			label := s.voices.labels[i]
			if n < max(1, w/5) {
				if s.length == 1108 && s.nativeOptions.stride >= 12 {
					if i < len(p.options.oldVoice) {
						p.options.oldVoice[i] = !p.options.oldVoice[i]
					}
				} else {
					p.options.muted[label] = !p.options.muted[label]
				}
			} else if n > w*3/4 {
				p.options.cycleRoleDB(i)
			} else if s.length == 1108 {
				p.options.muted[label] = !p.options.muted[label]
			}
			s.dirty = true
			return true
		}
	}
	return false
}
func (s *Session) drawDialog() {
	w, h := s.info.Width, s.info.Height
	if s.step == core.StepAwaitTitle {
		s.frame.Blit(s.title, 0, 0)
	} else if s.stage != nil {
		s.frame.Blit(s.stage, 0, 0)
	} else {
		s.frame.Clear(0xff000000)
	}
	fill := s.frame.FillRect
	edge := func(x, y, w, h int, pressed bool) {
		a, b := uint32(0xffffffff), uint32(0xff686868)
		if pressed {
			a, b = b, a
		}
		fill(x, y, w, 1, a)
		fill(x, y, 1, h, a)
		fill(x+w-1, y, 1, h, b)
		fill(x, y+h-1, w, 1, b)
	}
	fill(13, 6, w-26, h-12, 0xffd4d0c8)
	edge(13, 6, w-26, h-12, false)
	if p := s.panel.deleteConfirm; p != "" {
		bw, bh := min(380, w-80), min(190, h-120)
		bx, by := (w-bw)/2, (h-bh)/2
		fill(bx-8, by-8, bw+16, bh+16, 0xffd4d0c8)
		edge(bx-8, by-8, bw+16, bh+16, false)
	}
	for _, v := range s.dialogWidgets() {
		x, y, cw, ch := int(v.X), int(v.Y), int(v.Width), int(v.Height)
		switch v.kind {
		case "frame":
			edge(x, y+min(9, ch/3), cw, ch-min(9, ch/3), true)
		case "button", "tab":
			edge(x, y, cw, ch, v.checked || s.focus == v.Key)
		case "slider":
			if cw >= ch {
				fill(x+3, y+ch/2-2, cw-6, 3, 0xff707070)
				a := x + (cw-10)*v.value/100
				fill(a, y, 10, ch, 0xffd4d0c8)
				edge(a, y, 10, ch, false)
			} else {
				fill(x+cw/2-2, y+3, 3, ch-6, 0xff707070)
				a := y + (ch-10)*(100-v.value)/100
				fill(x, a, cw, 10, 0xffd4d0c8)
				edge(x, a, cw, 10, false)
			}
		}
	}
}
func (s *Session) dialogText() []core.TextRun {
	var runs []core.TextRun
	for _, v := range s.dialogWidgets() {
		if v.Label == "" {
			continue
		}
		x, y, w, h := int(v.X), int(v.Y), int(v.Width), int(v.Height)
		size := max(7, min(16, h*3/4, (w-2)/max(1, utf8.RuneCountInString(v.Label))))
		c := uint32(0xff111111)
		if !v.Enabled && v.kind != "static" && v.kind != "frame" {
			c = 0xff777777
		}
		if v.kind == "button" || v.kind == "tab" {
			x += max(0, (w-utf8.RuneCountInString(v.Label)*size)/2)
		}
		if v.kind == "frame" {
			x += 6
			y += size
		} else {
			y += (h + size) / 2
		}
		runs = append(runs, core.TextRun{Text: v.Label, X: int32(x), Y: int32(y), Size: int32(size), Color: c})
	}
	return runs
}

// 早期 MFC 属性页直接保存滑块位置，后期 Win32 版在读写时均执行 3-pos。
func (s *Session) effectSlider(pos int) int {
	if s.length == 829 {
		return pos
	}
	return 3 - pos
}
