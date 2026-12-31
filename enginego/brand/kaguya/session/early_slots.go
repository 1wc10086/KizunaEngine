package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
)

// 六格版的标签、页码和部分按钮是没有坐标的 AP 图片。位置来自
// SaveLoadPage 的布局表；绘制和命中必须共享同一套矩形。
type slotTabs struct {
	x, y, width, height, pitch, count int
}

// These 1024-wide SaveLoadPage resources use five tabs and the
// "通常" suffix on Load. Their Save buttons still use "ノーマル".
func (e pickerEdition) usesFiveSlotTabs() bool {
	switch e {
	case bakuPicker, sistersCardPicker, petCardPicker, clockworkPicker, spiritPicker, islandPicker:
		return true
	}
	return false
}

func (s *Session) earlyTabs() slotTabs {
	if s.fiveSlotTabs() {
		return slotTabs{138, 60, 123, 35, 127, 5}
	}
	if s.params.Width == 1024 {
		return slotTabs{142, 59, 139, 37, 147, 4}
	}
	return slotTabs{357, 86, 201, 48, 206, 3}
}

func placeSlotButton(b *vrmButton, x, y, w, h int) {
	b.rect, b.drawAt = image.Rect(x, y, x+w, y+h), true
}

func (s *Session) earlySlotButtons(buttons []vrmButton, prefix string) []vrmButton {
	baku, small := s.fiveSlotTabs(), s.params.Width == 1024
	normal := s.vrmSlotKind == nativeNormalSlots
	tab := s.earlyTabs()
	for i := range buttons {
		b := &buttons[i]
		switch b.key {
		case "previous", "next":
			if !normal {
				b.base, b.locked, b.target, b.click = "", "", "", ""
				continue
			}
			if !small {
				// 部分宽屏作品未提供箭头的禁用图，保留普通图。
				b.locked = ""
				continue
			}
			x, y, w, h := 117, 65, 14, 24
			if baku {
				x, y, w, h = 116, 66, 12, 22
			}
			if b.key == "next" {
				x = tab.x + (tab.count-1)*tab.pitch + tab.width + 9
				if baku && prefix == "L" {
					b.base = "Lタブ移動右通常.alp"
				}
			}
			placeSlotButton(b, x, y, w, h)
		case "normal-slots", "quick-slots", "auto-slots":
			if baku {
				row := map[string]int{"normal-slots": 0, "quick-slots": 1, "auto-slots": 2}[b.key]
				placeSlotButton(b, 4, 121+row*101, 111, 71)
			}
		case "back":
			if baku && prefix == "L" {
				b.base = "Lキャンセル通常.alp"
			} else if baku {
				b.click = "キャンセルクリ.alp"
			}
		case "slot-title":
			if baku && prefix == "L" {
				b.base = "Lタイトルへ通常.alp"
			} else if baku {
				b.base, b.target, b.click = "タイトルノーマル.alp", "タイトルタゲ.alp", "タイトルクリ.alp"
			}
		case "switch-save":
			if baku {
				b.base = "セーブ画面へ通常.alp"
			}
		case "switch-load":
			if baku {
				b.base, b.target, b.click = "ロード画面ノーマル.alp", "ロード画面タゲ.alp", "ロード画面へクリ.alp"
			}
		default:
			if baku && prefix == "L" && strings.HasPrefix(b.key, "slot:") {
				b.base = "Lファイルサムネイルノーマル.alp"
				b.target = "Lファイルサムネイルターゲット.alp"
				b.click = b.target
			}
		}
	}
	if baku || s.edition == campusPicker {
		quit := vrmStates("quit", "ゲーム終了", prefix+"終了", "ノーマル", "タゲ", "クリック", "", true)
		if baku && prefix == "" {
			quit.click = "終了クリ.alp"
		}
		buttons = append(buttons, quit)
	}
	if !normal {
		return buttons
	}
	list := vrmStates("page-list", "ページ表示", prefix+"ページ表示", "ノーマル", "タゲ", "クリック", "", true)
	if baku && prefix == "L" {
		list.base = "Lページ表示通常.alp"
	} else if baku {
		list.click = "ページ表示クリ.alp"
	} else if small {
		placeSlotButton(&list, 864, 60, 139, 34)
	}
	buttons = append(buttons, list)
	first := s.menuPage / tab.count * tab.count
	for i := 0; i < tab.count && (first+i)*s.slotsPerPanel() < maxSlots; i++ {
		page := first+i
		b := vrmStates("slot-page:"+strconv.Itoa(page), strconv.Itoa(page+1), prefix+"タブ",
			"ノーマル", "タゲ", "クリック", "オフ", page != s.menuPage)
		placeSlotButton(&b, tab.x+tab.pitch*i, tab.y, tab.width, tab.height)
		buttons = append(buttons, b)
	}
	return buttons
}

func (s *Session) earlySlotConfirm(stem, key string) []vrmButton {
	if s.fiveSlotTabs() {
		action := "保存する"
		if s.screen == menuLoad {
			action = "ロードする"
		}
		return []vrmButton{
			vrmStates(key, action, stem+"確認　"+action, "ボタン", "ターゲット", "クリック", "", true),
			vrmStates("cancel", "やめる", stem+"確認　やめる", "ボタン", "ターゲット", "クリック", "", true),
		}
	}
	buttons := []vrmButton{
		vrmStates(key, stem, stem+"確認", "ノーマル", "ターゲット", "クリック", "", true),
		vrmStates("cancel", "キャンセル", stem+"やめる", "ノーマル", "ターゲット", "クリック", "", true),
	}
	if s.params.Width == 1024 {
		placeSlotButton(&buttons[0], 338, 419, 134, 30)
		placeSlotButton(&buttons[1], 552, 419, 134, 30)
	}
	return buttons
}

func (s *Session) drawEarlySlot(b vrmButton, prefix string) {
	if strings.HasPrefix(b.key, "slot-page:") {
		s.drawPageLabel(b, prefix)
		return
	}
	if !strings.HasPrefix(b.key, "slot:") {
		return
	}
	index, err := strconv.Atoi(strings.TrimPrefix(b.key, "slot:"))
	if err != nil {
		return
	}
	id := uint32(index)
	x, y := b.rect.Min.X, b.rect.Min.Y
	number := index-int(s.visibleSlotBase())+1
	w, h, dy := 294, 166, 13
	if s.params.Width == 1024 {
		w, h, dy = 246, 146, 10
	}
	dx := (b.rect.Dx()-w)/2
	if !s.slotMenu.slots[id].Exists {
		name := "NODATA.alp"
		if prefix != "" && s.vrmImage(prefix+name) != nil {
			name = prefix + name
		}
		s.vrmAt(name, x+dx, y+dy)
	} else {
		preview := s.slotMenu.previews[id]
		s.drawOriginalThumbnail(preview, x+dx, y+dy, w, h)
		s.drawEarlyStamp(prefix, preview.SavedAt, x, y)
	}
	if s.fiveSlotTabs() {
		s.vrmAt(prefix+"f0.alp", x+12, y+21)
		s.vrmAt(fmt.Sprintf("%sf%d.alp", prefix, number), x+29, y+21)
	} else if s.smallLINK() {
		s.vrmAt(fmt.Sprintf("%sf%d.alp", prefix, number), x+15, y+161)
	} else {
		s.vrmAt(fmt.Sprintf("%sf%d.alp", prefix, number), x+16, y+184)
	}
}

// SaveLoadPage uses different number atlases for tabs, list entries and
// timestamps. In particular, the page-list glyphs do not fit the wide tabs.
func (s *Session) drawPageLabel(b vrmButton, prefix string) {
	stem, dx, dy, pitch := "t", 20, 7, 33
	if s.smallLINK() {
		dy, pitch = 5, 22
	}
	if s.fiveSlotTabs() {
		stem, dx, dy = "", 9, 2
	}
	if s.slotMenu.pageList {
		stem, pitch = "p", 24
		height := 25
		if s.smallLINK() {
			pitch = 19
		}
		if s.fiveSlotTabs() {
			pitch, height = 23, 29
		}
		dx, dy = (b.rect.Dx()-4*pitch)/2, (b.rect.Dy()-height)/2
	}
	state := "ノーマル"
	if s.menuHover == b.key {
		state = "タゲ"
		if s.vrmPressed == b.key {
			state = "クリック"
		}
	} else if !b.enabled && !s.fiveSlotTabs() {
		state = "オフ"
	}
	for j, digit := range fmt.Sprintf("%04s", b.label) {
		name := prefix + stem + string(digit) + state + ".alp"
		s.vrmAt(name, b.rect.Min.X+dx+j*pitch, b.rect.Min.Y+dy)
	}
}

func (s *Session) drawEarlyStamp(prefix, stamp string, x, y int) {
	// nativeSlotHeader formats the file time as YYYY-MM-DD HH:MM.
	if len(stamp) != 16 || stamp[10] != ' ' {
		return
	}
	date := [...]int{134, 149, 164, 179, 196, 214, 229, 252, 267, 282}
	clock := [...]int{173, 190, 213, 224, 241}
	dateY, timeY := 190, 215
	if s.fiveSlotTabs() {
		date = [...]int{116, 130, 142, 156, 170, 184, 198, 212, 226, 240}
		clock = [...]int{184, 198, 212, 226, 240}
		dateY, timeY = 158, 186
	} else if s.smallLINK() {
		date = [...]int{121, 133, 144, 156, 171, 185, 196, 209, 221, 232}
		clock = [...]int{185, 196, 212, 221, 232}
		dateY, timeY = 162, 185
	}
	for i, ch := range stamp {
		if ch == ' ' {
			continue
		}
		var dx, dy int
		if i < 10 {
			dx, dy = date[i], dateY
		} else {
			dx, dy = clock[i-11], timeY
		}
		glyph := string(ch)
		if ch == '-' {
			glyph = "記号2_"
		} else if ch == ':' {
			glyph = "記号1_"
			if !s.fiveSlotTabs() {
				dy += 3
			}
		}
		s.vrmAt(prefix+"y"+glyph+".alp", x+dx, y+dy)
	}
}

func (s *Session) fiveSlotTabs() bool {
	return s.edition.usesFiveSlotTabs() || s.earlyTitle && s.vfs != nil && s.vfs.HasEntry("vrm.arc", "Lキャンセル通常.alp")
}
