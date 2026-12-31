package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

const camoSlotsPerPage = 15

func (s *Session) slotsPerPanel() int {
	if s.shortCardSlots() {
		return 10
	}
	if s.camoUI {
		return camoSlotsPerPage
	}
	if s.earlyTitle || s.edition == mamaPicker {
		return 6
	}
	return slotsPerPage
}

func (s *Session) autoSlotBase() uint32 {
	if s.shortCardSlots() {
		return uint32(quickSlotBase + 10)
	}
	return uint32(quickSlotBase + s.slotsPerPanel())
}

func (s *Session) slotLimit() uint32 {
	if s.shortCardSlots() {
		return uint32(quickSlotBase + 20)
	}
	return s.autoSlotBase() + uint32(s.slotsPerPanel())
}

func (s *Session) isQuickSlot(index uint32) bool {
	if s.shortCardSlots() {
		// shortCardSlots 使用 quick/auto 共 20 个槽位：autoSlotBase = quickSlotBase + 10。
		return index >= quickSlotBase && index < uint32(quickSlotBase)+10
	}
	return index >= quickSlotBase && index < s.autoSlotBase()
}

func (s *Session) nativeName(index uint32) string {
	if s.shortCardSlots() {
		switch {
		case index < 30:
			return fmt.Sprintf("save%04d.dat", index+1)
		case s.isQuickSlot(index):
			return fmt.Sprintf("qsave%04d.dat", index-quickSlotBase+1)
		default:
			return fmt.Sprintf("asave%04d.dat", index-s.autoSlotBase()+1)
		}
	}
	if s.earlyLinkSlots() {
		switch {
		case index < quickSlotBase:
			return fmt.Sprintf("save%04d.dat", index+1)
		case s.isQuickSlot(index):
			return fmt.Sprintf("qsave%04d.dat", index-quickSlotBase+1)
		default:
			return fmt.Sprintf("asave%04d.dat", index-s.autoSlotBase()+1)
		}
	}
	if !s.camoUI && s.slotsPerPanel() == slotsPerPage {
		return nativeSlotName(index)
	}
	switch {
	case index < quickSlotBase:
		return fmt.Sprintf("save%04d_%02d.dat", index/uint32(s.slotsPerPanel())+1, index%uint32(s.slotsPerPanel())+1)
	case s.isQuickSlot(index):
		return fmt.Sprintf("qsave%02d.dat", index-quickSlotBase+1)
	default:
		return fmt.Sprintf("asave%02d.dat", index-s.autoSlotBase()+1)
	}
}

// Tabs and slots must share the same origin in rendering and hit testing.
// Native file numbering is five columns by three rows in both layouts.
func (s *Session) camoSlotRect(i int, tab bool) image.Rectangle {
	x,y,w,h,top,tabHeight := 56+i%5*202,155+i/5*188,199,185,115,37
	if s.compactCamo() {
		x,y,w,h,top,tabHeight = 186+i%5*161,140+i/5*153,158,150,106,31
		if tab {
			w = 159
		}
	}
	if tab {
		y,h = top,tabHeight
	}
	return image.Rect(x,y,x+w,y+h)
}

func (s *Session) camoSlotButtons() []vrmButton {
	if s.slotMenu.confirm {
		key := "overwrite"
		if s.screen == menuLoad {
			key = "load-confirm"
		}
		return camoSlotConfirmButtons(key)
	}
	buttons := make([]vrmButton, 0, camoSlotsPerPage+8)
	first := s.visibleSlotBase()
	for i := range camoSlotsPerPage {
		index := first + uint32(i)
		if s.vrmSlotKind == nativeNormalSlots && index >= maxSlots {
			break
		}
		buttons = append(buttons, vrmButton{
			key: fmt.Sprintf("slot:%d", index), label: fmt.Sprintf("%02d", i+1), enabled: s.screen == menuSave || s.slotMenu.slots[index].Exists,
			target: "SAVELOAD選択枠.alp", click: "SAVELOAD選択枠.alp", rect: s.camoSlotRect(i,false), drawAt: true,
		})
	}
	normal := s.vrmSlotKind == nativeNormalSlots
	previous := vrmStates("previous", "前へ", "ページ左送り", "", "ターゲット", "クリック", "", normal && s.menuPage > 0)
	next := vrmStates("next", "次へ", "ページ右送り", "", "ターゲット", "クリック", "", normal && (s.menuPage+1)*camoSlotsPerPage < maxSlots)
	previous.base, next.base = "ページ左送り.alp", "ページ右送り.alp"
	buttons = append(buttons,
		previous, next,
		camoHot("title", "タイトルへ", "T戻りボタン", "ターゲット", "クリック", s.menuParent != menuTitle),
		camoHot("back", "キャンセル", "キャンセルボタン", "ターゲット", "クリック", true),
	)
	if normal {
		firstPage := s.menuPage / 4 * 4
		for i := 0; i < 4 && (firstPage+i)*camoSlotsPerPage < maxSlots; i++ {
			button := camoAt("slot-page:"+strconv.Itoa(firstPage+i), fmt.Sprint(firstPage+i+1),
				"ページ", "", "ターゲット", "クリック", s.camoSlotRect(i,true))
			button.backdrop = true
			buttons = append(buttons, button)
		}
	}
	if s.screen == menuLoad {
		buttons = append(buttons,
			camoHot("save", "セーブ画面へ", "S切替ボタン", "ターゲット", "クリック", s.machine != nil && !s.replaying),
			camoHot("normal-slots", "通常", "NS切替ボタン", "ターゲット", "クリック", !normal),
			camoHot("quick-slots", "クイック", "QS切替ボタン", "ターゲット", "クリック", s.vrmSlotKind != nativeQuickSlots),
			camoHot("auto-slots", "オート", "AS切替ボタン", "ターゲット", "クリック", s.vrmSlotKind != nativeAutoSlots),
		)
	} else {
		buttons = append(buttons, camoHot("load", "ロード画面へ", "L切替ボタン", "ターゲット", "クリック", true))
	}
	return buttons
}

func (s *Session) drawCamoSlots(now time.Time) {
	if s.machine != nil {
		s.drawScene(s.frame, now)
	} else {
		s.vrmSprite("タイトル画面.bmp")
	}
	asset := "SAVE画面.alp"
	if s.screen == menuLoad {
		asset = [...]string{"LOAD　NS画面.alp", "LOAD　QS画面.alp", "LOAD　AS画面.alp"}[s.vrmSlotKind]
	}
	s.vrmSprite(asset)
	if s.screen == menuLoad && s.machine == nil {
		s.vrmSprite("S切替ボタン消.alp")
	}
	if s.vrmSlotKind == nativeNormalSlots {
		// The backdrop leaves a strip for the four page tabs.
		first := s.menuPage / 4 * 4
		for i := 0; i < 4 && (first+i)*camoSlotsPerPage < maxSlots; i++ {
			at := s.camoSlotRect(i,true).Min
			dx,dy,spacing := 78,8,14
			if s.compactCamo() {
				dx,dy,spacing = 58,11,16
			}
			if first+i == s.menuPage {
				s.vrmAt("ページ決定.alp", at.X,at.Y)
			} else {
				s.vrmAt("ページ.alp", at.X,at.Y)
			}
			camoDigits(first+i+1, "ページ数", "ノーマル", at.X+dx,at.Y+dy,spacing,s.vrmAt)
		}
	}
	if s.slotMenu.confirm {
		s.slotMenu.confirm = false
		s.drawVRMButtons()
		s.slotMenu.confirm = true
		stem := "上書きセーブ"
		if s.screen == menuLoad {
			stem = [...]string{"ロード", "クイックセーブデータロード", "オートセーブデータロード"}[s.vrmSlotKind]
		}
		s.drawCamoSlotConfirm(stem)
	}
}

func camoSlotConfirmButtons(key string) []vrmButton {
	return []vrmButton{
		camoAt(key, "ＯＫ", "dialog_セーブロード確認_ＯＫ", "", "on", "click", image.Rect(497, 437, 620, 464)),
		camoAt("cancel", "キャンセル", "dialog_セーブロード確認_キャンセル", "", "on", "click", image.Rect(660, 437, 783, 464)),
	}
}

func (s *Session) drawCamoSlotConfirm(artwork string) {
	s.frame.MulColor(135, 135, 135)
	if s.desktopDialogs() {
		d := s.dialogOffset()
		s.desktopPanel(452+d.X, 253+d.Y, 828+d.X, 485+d.Y)
		s.drawCamoCenteredText(artwork+"しますか？", image.Rect(457, 304, 823, 386).Add(d), 19, desktopInk)
		return
	}
	s.vrmAt("dialog_"+artwork+"の確認.alp", 470, 250)
}

func (s *Session) drawCamoSlotOverlay(button vrmButton) {
	_, value, ok := strings.Cut(button.key, "slot:")
	if !ok {
		return
	}
	index, _ := strconv.Atoi(value)
	at := button.rect.Min
	preview := s.slotMenu.previews[uint32(index)]
	dx,dy,w,h := 2,29,192,108
	numberX,numberY,spacing,caption,size := 6,0,17,162,18
	if s.compactCamo() {
		dx,dy,w,h = 4,25,150,88
		numberX,numberY,spacing,caption,size = 5,7,13,133,14
	}
	if preview.Thumb.Width > 0 {
		source := gfx.Surface{W: preview.Thumb.Width, H: preview.Thumb.Height, Pix: preview.Thumb.Pixels}
		if thumb := source.Scale(w,h,false); thumb != nil {
			s.frame.Blit(thumb, at.X+dx,at.Y+dy)
		}
	} else {
		asset := "テータなし板.alp"
		if s.slotMenu.slots[uint32(index)].Exists {
			asset = "テータ無地板.alp"
		}
		s.vrmAt(asset, at.X+dx,at.Y+dy)
	}
	camoDigits(int(uint32(index)-s.visibleSlotBase()+1), "セーブ番号数字", "", at.X+numberX,at.Y+numberY,spacing,s.vrmAt)
	if preview.SavedAt != "" {
		s.vrmText(preview.SavedAt, at.X+numberX+2*spacing+4, at.Y+21, min(14,w/13), 0xfffdf4fa)
	}
	if preview.Summary != "" {
		s.textRuns = append(s.textRuns, core.TextRun{Text: preview.Summary, X: int32(at.X+5), Y: int32(at.Y+caption), Size: int32(size), Width: int32(w-4), Color: 0xfff5eafa})
	}
	if s.menuHover == button.key && button.enabled {
		s.vrmAt("SAVELOAD選択枠.alp", at.X, at.Y)
	}
}

func (s *Session) activateCamoSlot(key string) (core.Step, error) {
	if value, ok := strings.CutPrefix(key, "slot-page:"); ok {
		index, err := strconv.Atoi(value)
		if err == nil && index >= 0 && index*camoSlotsPerPage < maxSlots {
			s.menuPage = index
			s.loadSlotPage()
			s.invalidate()
		}
		return s.step, nil
	}
	next := s.screen
	switch key {
	case "title":
		s.vrmConfirm = "title"
		s.invalidate()
		return s.step, nil
	case "save", "load":
		next = menuSave
		if key == "load" {
			next = menuLoad
		}
		parent := s.menuParent
		s.showSlots(next)
		s.menuParent = parent
	case "normal-slots", "quick-slots", "auto-slots":
		s.vrmSlotKind = nativeNormalSlots
		if key == "quick-slots" {
			s.vrmSlotKind = nativeQuickSlots
		} else if key == "auto-slots" {
			s.vrmSlotKind = nativeAutoSlots
		}
		s.menuPage = 0
		s.loadSlotPage()
		s.invalidate()
	default:
		return s.selectSlot(key)
	}
	return s.step, nil
}
