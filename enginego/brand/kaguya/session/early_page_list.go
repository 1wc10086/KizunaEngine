package session

import (
	"image"
	"strconv"
)

// The page list is modal. Keep its scroll position separate from menuPage,
// which owns the six thumbnails underneath and changes only on selection.
type pageListLayout struct {
	x, y, width, arrow, pitch, rows int
}

func (s *Session) earlyPageList() pageListLayout {
	if s.fiveSlotTabs() {
		return pageListLayout{828, 96, 167, 33, 30, 12}
	}
	if s.smallLINK() {
		return pageListLayout{831, 95, 161, 49, 33, 11}
	}
	return pageListLayout{1102, 147, 123, 41, 39, 10}
}

func (s *Session) lastPageListStart() int {
	return max(0, (maxSlots+s.slotsPerPanel()-1)/s.slotsPerPanel()-s.earlyPageList().rows)
}

func (s *Session) pageListButtons(prefix string) []vrmButton {
	layout := s.earlyPageList()
	buttons := []vrmButton{{key: "back", label: "閉じる", enabled: true, rect: image.Rectangle{Max: s.desktopSize()}}}
	y := layout.y
	add := func(b vrmButton, height int) {
		placeSlotButton(&b, layout.x, y, layout.width, height)
		buttons = append(buttons, b)
		y += height
	}
	add(vrmStates("pages-up", "前へ", prefix+"ページ表示上", "ノーマル", "タゲ", "クリック", "オフ", s.slotMenu.listFirst > 0), layout.arrow)
	if s.fiveSlotTabs() {
		y += 14
	}
	for i := range layout.rows {
		page := s.slotMenu.listFirst + i
		n := strconv.Itoa(page + 1)
		b := vrmStates("slot-page:"+strconv.Itoa(page), n, prefix+"ポップアップボタン",
			"ノーマル", "タゲ", "クリック", "オフ", page != s.menuPage)
		if s.fiveSlotTabs() {
			b.base, b.target = prefix+"ポップアップボタンタゲ＆ノーマル.alp", ""
			b.click = prefix + "ポップアップボタンクリック＆オフ.alp"
			b.locked = b.click
		}
		add(b, layout.pitch)
	}
	if s.fiveSlotTabs() {
		y += 14
	}
	add(vrmStates("pages-down", "次へ", prefix+"ページ表示下", "ノーマル", "タゲ", "クリック", "オフ",
		s.slotMenu.listFirst < s.lastPageListStart()), layout.arrow)
	buttons = append(buttons, vrmButton{key: "pages-scroll", label: "スクロール", enabled: true,
		rect: image.Rect(layout.x+layout.width, layout.y, layout.x+layout.width+24, y)})
	return buttons
}

func (s *Session) scrollPageList(y int32) {
	layout := s.earlyPageList()
	height, thumb := 2*layout.arrow+layout.rows*layout.pitch, 52
	if s.smallLINK() {
		thumb = 44
	}
	if s.fiveSlotTabs() {
		height, thumb = height+28, 113
	}
	travel, limit := height-thumb, s.lastPageListStart()
	top := min(travel, max(0, int(y)-layout.y-thumb/2))
	first := (top*limit + travel/2) / travel
	if first != s.slotMenu.listFirst {
		s.slotMenu.listFirst = first
		s.invalidate()
	}
}

func (s *Session) drawPageList(prefix string) {
	layout := s.earlyPageList()
	s.vrmAt(prefix+"ポップアップ中央.alp", layout.x, layout.y+layout.arrow)
	x := layout.x + layout.width
	s.vrmAt(prefix+"ポップアップバー.alp", x, layout.y)
	name := prefix + "スライドノーマル.alp"
	if knob := s.vrmImage(name); knob != nil {
		height := 2*layout.arrow + layout.rows*layout.pitch
		if s.fiveSlotTabs() {
			height += 28
		}
		offset := (height-knob.Height)*s.slotMenu.listFirst/max(1, s.lastPageListStart())
		s.vrmAt(name, x, layout.y+offset)
	}
}
