package session

import (
	"fmt"
	"image"
	"strconv"
	"time"

	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

const (
	nativeNormalSlots = iota
	nativeQuickSlots
	nativeAutoSlots
)

func (s *Session) visibleSlotBase() uint32 {
	switch s.vrmSlotKind {
	case nativeQuickSlots:
		return quickSlotBase
	case nativeAutoSlots:
		return s.autoSlotBase()
	default:
		return uint32(s.menuPage*s.slotsPerPanel())
	}
}

func (s *Session) originalSlotButtons() []vrmButton {
	if s.shortCardSlots() {
		return s.ane19SlotButtons()
	}
	if s.slotMenu.confirm {
		stem, key, label := "セーブ", "overwrite", "上書き保存"
		if s.screen == menuLoad {
			stem, key, label = "ロード", "load-confirm", "ロード"
		}
		if s.slotsPerPanel() == 6 {
			return s.earlySlotConfirm(stem, key)
		}
		return []vrmButton{
			vrmStates(key, label, stem+"確認", "ノーマル", "ターゲット", "クリック", "", true),
			vrmStates("cancel", "キャンセル", stem+"やめる", "ノーマル", "ターゲット", "クリック", "", true),
		}
	}
	prefix, titleLocked := "", ""
	swap, label := "switch-load", "ロード画面へ"
	if s.screen == menuLoad {
		prefix, swap, label = "L", "switch-save", "セーブ画面へ"
		titleLocked = "オフ"
	}
	if s.slotMenu.pageList {
		return s.pageListButtons(prefix)
	}
	var buttons []vrmButton
	first := s.visibleSlotBase()
	limit := s.normalSlotLimit()
	if s.vrmSlotKind != nativeNormalSlots {
		limit = s.autoSlotBase() + uint32(s.slotsPerPanel())
		if s.shortCardSlots() {
			limit = s.slotLimit()
		}
	}
	for i := range s.slotsPerPanel() {
		id := first + uint32(i)
		if id >= limit {
			break
		}
		buttons = append(buttons, vrmButton{
			key: fmt.Sprintf("slot:%d", id), label: fmt.Sprintf("%02d", i+1),
			base: prefix + "ファイルノーマル.alp", target: prefix + "ファイルタゲ.alp",
			click: prefix + "ファイルタゲ.alp",
			rect: s.slotArtworkRect(i), drawAt: true, enabled: s.screen == menuSave || s.slotMenu.slots[id].Exists,
		})
	}
	normal := s.vrmSlotKind == nativeNormalSlots
	buttons = append(buttons,
		vrmStates("previous", "前へ", prefix+"タブ移動左", "ノーマル", "タゲ", "クリック", "オフ", normal && s.menuPage > 0),
		vrmStates("next", "次へ", prefix+"タブ移動右", "ノーマル", "タゲ", "クリック", "オフ", normal && uint32((s.menuPage+1)*s.slotsPerPanel()) < limit),
		vrmStates("back", "キャンセル", prefix+"キャンセル", "ノーマル", "タゲ", "クリック", "", true),
		vrmStates("slot-title", "タイトルへ", prefix+"タイトルへ", "ノーマル", "タゲ", "クリック", titleLocked, s.menuParent != menuTitle && s.machine != nil),
		vrmStates(swap, label, label, "ノーマル", "タゲ", "クリック", "オフ", s.screen == menuSave || s.machine != nil),
	)
	if s.screen == menuLoad {
		buttons = append(buttons, vrmStates("normal-slots", "通常ロード", "通常セーブ",
			"ノーマル", "ターゲット", "クリック", "オフ", !normal))
		buttons = append(buttons,
			vrmStates("quick-slots", "クイックセーブ", "クイックセーブ", "ノーマル", "ターゲット", "クリック", "オフ", s.vrmSlotKind != nativeQuickSlots),
			vrmStates("auto-slots", "オートセーブ", "オートセーブ", "ノーマル", "ターゲット", "クリック", "オフ", s.vrmSlotKind != nativeAutoSlots),
		)
	}
	if s.slotsPerPanel() == 6 {
		return s.earlySlotButtons(buttons, prefix)
	}
	if s.linkControls() {
		buttons = s.slotDeleteButtons(buttons, prefix)
	}
	return buttons
}

// The early LINK releases use six cards even on a 1280x720 canvas.
// Their normal DAT numbering wraps with the plate, just like quick saves.
func (s *Session) slotArtworkRect(i int) image.Rectangle {
	if s.shortCardSlots() {
		return s.shortCardRect(i)
	}
	if s.slotsPerPanel() != 6 {
		return vrmSlotRect(i)
	}
	if s.params.Width == 1024 {
		x, y := 120+i%3*282, 98
		if s.fiveSlotTabs() {
			y = 102
		}
		if i >= 3 {
			y = 329
		}
		height := 212
		if s.fiveSlotTabs() {
			height = 210
		}
		return image.Rect(x, y, x+268, y+height)
	}
	x, y := 157+i%3*323, 148+i/3*252
	return image.Rect(x,y,x+320,y+248)
}

func vrmSlotRect(index int) image.Rectangle {
	// Coordinates from the eight SaveLoadPage00 plate positions in Start.exe.
	x := 159 + index%4*271
	y := 215 + index/4*203
	return image.Rect(x, y, x+259, y+194)
}

func (s *Session) drawOriginalSlots(now time.Time) {
	if s.shortCardSlots() {
		s.drawAne19Slots(now)
		return
	}
	// The main plates have translucent pixels. Composite over the title
	// or the running scene, which is also the source of the opening wipe.
	if s.menuParent == menuTitle {
		if s.earlyTitle {
			s.vrmSprite("タイトル画面.bmp")
		} else {
			s.vrmSprite("タイトル画面ベース.bmp")
		}
	} else if s.machine != nil {
		s.drawScene(s.frame, now)
	}
	name := "セーブ基本.alp"
	prefix := ""
	if s.screen == menuLoad {
		name, prefix = "ロード基本.alp", "L"
		switch s.vrmSlotKind {
		case nativeQuickSlots:
			name = "クイックロード基本.alp"
		case nativeAutoSlots:
			name = "オートロード基本.alp"
		}
	}
	if s.slotsPerPanel() == 6 && s.vrmSlotKind != nativeNormalSlots {
		name = "ロード基本.alp"
		if s.fiveSlotTabs() {
			name = "ロード基本クイック＆オート.alp"
		}
	}
	s.vrmSprite(name)
	if s.vrmSlotKind == nativeNormalSlots && s.slotsPerPanel() != 6 {
		s.drawVRMDigits(prefix, s.menuPage+1, 604, 132)
		s.drawVRMDigits(prefix, maxSlots/slotsPerPage, 710, 132)
	}
	if s.slotMenu.pageList {
		s.slotMenu.pageList = false
		s.drawVRMButtons()
		s.slotMenu.pageList = true
		s.drawPageList(prefix)
	}
	if s.slotMenu.confirm {
		s.slotMenu.confirm = false
		s.drawVRMButtons()
		s.slotMenu.confirm = true
		s.vrmSprite("確認画面用半透明黒.alp")
		s.drawOriginalSlotConfirm()
	}
}

func (s *Session) drawVRMDigits(prefix string, value, x, y int) {
	digits := strconv.Itoa(value)
	for i, digit := range digits {
		s.vrmAt(fmt.Sprintf("%sp%cノーマル.alp", prefix, digit), x-(len(digits)-1-i)*22, y)
	}
}

func (s *Session) drawOriginalSlotOverlay(button vrmButton) {
	if s.shortCardSlots() {
		s.drawAne19SlotOverlay(button)
		return
	}
	if s.slotsPerPanel() == 6 {
		prefix := ""
		if s.screen == menuLoad {
			prefix = "L"
		}
		s.drawEarlySlot(button, prefix)
		return
	}
	if len(button.key) <= len("slot:") || button.key[:len("slot:")] != "slot:" {
		return
	}
	index, err := strconv.Atoi(button.key[len("slot:"):])
	if err != nil {
		return
	}
	prefix := ""
	if s.screen == menuLoad {
		prefix = "L"
	}
	box := button.rect
	s.vrmAt(fmt.Sprintf("%sf%d.alp", prefix, index-int(s.visibleSlotBase())+1), box.Min.X+12, box.Min.Y+9)
	preview := s.slotMenu.previews[uint32(index)]
	if !s.slotMenu.slots[uint32(index)].Exists {
		s.vrmAt(prefix+"NODATA.alp", box.Min.X+12, box.Min.Y+30)
	} else {
		s.drawOriginalThumbnail(preview, box.Min.X+12, box.Min.Y+30, 236, 133)
		s.vrmText(preview.SavedAt, box.Min.X+39, box.Min.Y+22, 16, 0xff432d43)
	}
}

func (s *Session) drawOriginalThumbnail(preview core.SlotPreview, x, y, w, h int) {
	frame := preview.Thumb
	if frame.Width <= 0 || frame.Height <= 0 {
		return
	}
	image := gfx.Surface{W: frame.Width, H: frame.Height, Pix: frame.Pixels}
	if scaled := image.Scale(w, h, false); scaled != nil {
		s.frame.Blit(scaled, x, y)
	}
}

func (s *Session) drawOriginalSlotConfirm() {
	prefix := "セーブ"
	if s.screen == menuLoad {
		prefix = "ロード"
	}
	preview := s.slotMenu.previews[s.slotMenu.pending]
	if s.slotsPerPanel() == 6 && s.params.Width == 1024 {
		if s.fiveSlotTabs() {
			s.vrmSprite(prefix + "確認画面.alp")
		} else {
			s.vrmAt(prefix+"確認.alp", 297, 136)
		}
		s.drawOriginalThumbnail(preview, 389, 199, 246, 146)
		s.vrmText(preview.SavedAt, 392, 375, 16, 0xff432d43)
		return
	}
	s.vrmSprite(prefix + "確認.alp")
	s.drawOriginalThumbnail(preview, 459, 190, 392, 220)
	s.vrmText(preview.SavedAt, 461, 429, 19, 0xff432d43)
}
