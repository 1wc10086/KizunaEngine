package session

import (
	"fmt"
	"image"
	"strings"
	"strconv"
	"time"
)

// 19《姉です。》的 5 页槽位映射（PE 0x4f55e4）：
// 页 1..3 普通槽 (类别 0, 起点 0/10/20)，页 4 quick 10 槽，页 5 auto 10 槽。
// 卡位坐标来自 PE 0x4f21b0 的 10 组 {cardX,cardY,numX,numY}。
var ane19CardPos = [10][4]int{
	{17, 175, 29, 195}, {170, 175, 182, 195}, {323, 175, 335, 195}, {476, 175, 488, 195}, {629, 175, 641, 195},
	{17, 342, 29, 364}, {170, 342, 182, 364}, {323, 342, 335, 364}, {476, 342, 488, 364}, {629, 342, 641, 364},
}

// Ver4 places the tabs and card grid above its wider confirmation controls.
func (s *Session) shortCardRect(index int) image.Rectangle {
	if s.ver4Save {
		x, y := 1+index%5*157, 112+index/5*185
		return image.Rect(x, y, x+157, y+185)
	}
	p := ane19CardPos[index]
	return image.Rect(p[0], p[1], p[0]+152, p[1]+166)
}

func (s *Session) ane19SlotPage() int {
	if s.vrmSlotKind == nativeQuickSlots {
		return 3
	}
	if s.vrmSlotKind == nativeAutoSlots {
		return 4
	}
	return min(2, max(0, s.menuPage))
}

func (s *Session) ane19SlotButtons() []vrmButton {
	if s.slotMenu.confirm {
		key, label := "overwrite", "上書き保存"
		if s.screen == menuLoad {
			key, label = "load-confirm", "ロード"
		}
		// 19 没有短标签专属确认 ALP，沿用已有的 desktop 确认路径所需按钮。
		return []vrmButton{
			{key: key, label: label, rect: image.Rect(238, 332, 388, 372), enabled: true},
			{key: "cancel", label: "キャンセル", rect: image.Rect(412, 332, 562, 372), enabled: true},
		}
	}
	active := s.ane19SlotPage()
	buttons := make([]vrmButton, 0, 20)
	first := s.visibleSlotBase()
	for i := 0; i < 10; i++ {
		id := first + uint32(i)
		enabled := s.screen == menuSave || s.slotMenu.slots[id].Exists
		buttons = append(buttons, vrmButton{
			key: fmt.Sprintf("slot:%d", id), label: strconv.Itoa(int(id) + 1),
			rect: s.shortCardRect(i), enabled: enabled,
		})
	}
	// 5 个页按钮：页 1..3 普通槽，页 4 quick，页 5 auto。
	for page := 0; page < 5; page++ {
		// 页 0..2 走 slot-page；页 3/4 用 dedicated key 切换 kind 并归零 menuPage。
		key := "slot-page:" + strconv.Itoa(page)
		if page == 3 {
			key = "normal-slots-page:quick"
		} else if page == 4 {
			key = "normal-slots-page:auto"
		}
		buttons = append(buttons, vrmButton{
			key: key, label: strconv.Itoa(page + 1),
			base: fmt.Sprintf("ページ%dボタン1.alp", page+1),
			target: fmt.Sprintf("ページ%dボタン2.alp", page+1),
			click: fmt.Sprintf("ページ%dボタン3.alp", page+1),
			enabled: page != active,
		})
	}
	// PE 控件表：Save 画面控件 0x2048 引用 L切替（切去 Load，id 0x13），
	// Load 画面控件 0x20e8 引用 S切替（切去 Save，id 0x12），T戻り 为 id 0x14。
	switchKey, switchLabel, switchStem, switchEnabled := "switch-load", "ロード画面へ", "l切替ボタン", false
	if s.screen == menuLoad {
		switchKey, switchLabel, switchStem = "switch-save", "セーブ画面へ", "s切替ボタン"
	}
	switchEnabled = s.screen == menuSave || s.machine != nil
	cancel := "キャンセル"
	if s.ver4Save {
		cancel = "saveキャンセル"
		if s.screen == menuLoad {
			cancel = "loadキャンセル"
		}
	}
	buttons = append(buttons, vrmButton{
		key: "back", label: "戻る", base: cancel+"1.alp",
		target: cancel+"2.alp", click: cancel+"2.alp", enabled: true,
	})
	buttons = append(buttons,
		vrmButton{
			key: switchKey, label: switchLabel,
			base: switchStem + "消.alp", target: switchStem + "ターゲット.alp", click: switchStem + "クリック.alp",
			enabled: switchEnabled,
		},

	)
	if s.menuParent != menuTitle && s.machine != nil {
		buttons = append(buttons, vrmButton{
			key: "slot-title", label: "タイトルへ",
			base: "t戻りボタン1.alp", target: "t戻りボタン2.alp", click: "t戻りボタン2.alp",
			rect: image.Rect(588, 92, 800, 131), enabled: true,
		})
	}
	return buttons
}

func (s *Session) drawAne19Slots(now time.Time) {
	if s.menuParent == menuTitle {
		s.vrmSprite("タイトル画面.bmp")
	} else if s.machine != nil {
		s.drawScene(s.frame, now)
	}
	if s.slotMenu.confirm {
		if s.screen == menuLoad {
			s.vrmSprite("load画面.alp")
		} else {
			s.vrmSprite("save画面.alp")
		}
		s.desktopPanel(192, 228, 608, 388)
		msg := "上書き保存しますか？"
		if s.screen == menuLoad {
			msg = "このデータをロードしますか？"
		}
		s.vrmText(msg, 250, 280, 20, 0xff222222)
		s.vrmText("上書き保存", 258, 358, 17, 0xff111111)
		s.vrmText("キャンセル", 432, 358, 17, 0xff111111)
		return
	}
	if s.screen == menuLoad {
		s.vrmSprite("load画面.alp")
	} else {
		s.vrmSprite("save画面.alp")
	}
}

func (s *Session) drawAne19SlotOverlay(button vrmButton) {
	if button.key != "slot-page:0" {
		if len(button.key) >= len("slot-page:") && button.key[:len("slot-page:")] == "slot-page:" || button.key == "normal-slots-page:quick" || button.key == "normal-slots-page:auto" {
			return
		}
	}
	if len(button.key) < 5 || button.key[:5] != "slot:" {
		return
	}
	index, err := strconv.Atoi(button.key[5:])
	if err != nil {
		return
	}
	// 卡位相对序号 0..9。
	pos := index - int(s.visibleSlotBase())
	if pos < 0 || pos >= 10 {
		return
	}
	rect := s.shortCardRect(pos)
	x, y := rect.Min.X, rect.Min.Y
	if s.vrmButtonPressedOrHover(button.key) {
		s.vrmAt("saveload選択枠.alp", x, y)
	}
	preview := s.slotMenu.previews[uint32(index)]
	if s.slotMenu.slots[uint32(index)].Exists {
		s.vrmAt(fmt.Sprintf("セーブ時間カラー%02d.alp", pos+1), x, y)
		if preview.Thumb.Width > 0 {
			s.drawOriginalThumbnail(preview, x+2, y+2, rect.Dx()-4, 108)
		}
	}
	digit := "セーブ番号数字"+strconv.Itoa(pos%10)+".alp"
	if s.vrmImage(digit) != nil {
		s.vrmAt(digit, x+2, y+2)
	} else {
		s.vrmText(strconv.Itoa(pos+1), x+8, y+22, 16, 0xffffffff)
	}
}

func (s *Session) vrmButtonPressedOrHover(key string) bool {
	return s.vrmPressed == key || s.menuHover == key
}

// handleAne19SlotKey 处理 19 专属的页 4/5 直达键。
func (s *Session) handleAne19SlotKey(key string) bool {
	if !s.shortCardSlots() || s.screen != menuSave && s.screen != menuLoad {
		return false
	}
	switch key {
	case "normal-slots-page:quick":
		s.vrmSlotKind, s.menuPage = nativeQuickSlots, 0
	case "normal-slots-page:auto":
		s.vrmSlotKind, s.menuPage = nativeAutoSlots, 0
	default:
		page, ok := strings.CutPrefix(key, "slot-page:")
		if !ok {
			return false
		}
		n, err := strconv.Atoi(page)
		if err != nil || n < 0 || n >= 3 {
			return false
		}
		s.vrmSlotKind, s.menuPage = nativeNormalSlots, n
	}
	s.slotMenu.pageList = false
	s.loadSlotPage()
	s.invalidate()
	return true
}
