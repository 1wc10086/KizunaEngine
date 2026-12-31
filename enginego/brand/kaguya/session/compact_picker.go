package session

import (
	"image"
	"strconv"
	"time"
)

// The UI order is independent of both the CG tabs and the order of the
// script archive. Keep the script result on the button through hit testing.
func (s *Session) compactPickerButtons() []vrmButton {
	var buttons []vrmButton
	v := s.machine.Variables()
	switch s.edition {
	case sistersCardPicker, petCardPicker:
		names := []string{"乃絵実", "友梨音", "実桜", "奈留", "その他"}
		if s.edition == petCardPicker {
			names = []string{"咲耶", "シュリ", "琴梨", "双子"}
		}
		for i, name := range names {
			stem := "キャラ選択"+name
			b := vrmStates("pick:"+strconv.Itoa(i), name, stem, "オフ", "ターゲット", "クリック", "", true)
			b.mask = stem+"範囲.alp"
			buttons = append(buttons, b)
		}
	case clockworkPicker:
		// The first two location variables are in the opposite order
		// from the result comparisons in ルート処理.
		for i, name := range []string{"るり", "めい", "さき", "イバラキ"} {
			location := [...]int32{41, 40, 42, 43}[i]
			buttons = append(buttons, vrmStates("pick:"+strconv.Itoa(i), name, name, "ノーマル", "ターゲット", "クリック", "オフ", v.Get(location) >= 0))
		}
		if v.Get(44) >= 0 {
			buttons = append(buttons, camoHot("pick:4", "ハーレム", "map_ボタン_ハーレム", "ターゲット", "クリック", true))
		}
	case spiritPicker:
		if s.routePicker.program == programChooser {
			name := s.galleryCast()[min(3, max(0, v.Get(13)))]
			for i, side := range []string{"妖怪", "人間"} {
				stem := "キャラ選択"+name+side
				b := camoHot("pick:"+strconv.Itoa(i), side, stem, "選択", "選択", true)
				b.mask = "キャラ選択"+side+"ターゲット範囲.alp"
				buttons = append(buttons, b)
			}
			return buttons
		}
		buttons = s.spiritMarkers()
	}
	return buttons
}

// The room order follows ルート処理 and the first background of each
// corresponding event. The map has no regular grid. Keep every actor
// above its landmark caption and the bottom command strip.
var spiritPlaces = [...]image.Point{
	{555, 385}, {922, 304}, {318, 436}, {510, 196},
	{299, 317}, {953, 193}, {663, 250}, {762, 375},
	{671, 83}, {113, 170}, {830, 132}, {466, 276},
}

func (s *Session) spiritMarkers() []vrmButton {
	v := s.machine.Variables()
	var count, used [len(spiritPlaces)]int
	for i := range 6 {
		room := int(v.Get(43+int32(i)))
		if room >= 0 && room < len(count) {
			count[room]++
		}
	}
	var buttons []vrmButton
	for i, name := range []string{"星花", "ルル", "由夏", "倫寧", "アイテム", "人間ハーレム"} {
		room := int(v.Get(43+int32(i)))
		if room < 0 || room >= len(count) {
			continue
		}
		if i < 4 {
			name += strconv.Itoa(1+int(min(1, max(0, v.Get(49+int32(i))))))
		} else if i == 5 && v.Get(55) != 0 {
			name = "妖怪ハーレム"
		}
		stem := "MAPキャラ選択_"+name
		b := camoHot("pick:"+strconv.Itoa(i), name, stem, "_ターゲット", "_クリック", true)
		r := s.vrmRect(b)
		// A group may include three students at school and a fourth
		// visitor. Center the row as a unit before clamping at the edges.
		n, index := count[room], used[room]
		used[room]++
		center := spiritPlaces[room]
		start := min(1024-120*n, max(0, center.X-60*n))
		x := start+120*index+(120-r.Dx())/2
		y := min(562-r.Dy(), max(0, center.Y-r.Dy()/2))
		b.drawAt = true
		b.rect = image.Rect(x, y, x+r.Dx(), y+r.Dy())
		b.mask = stem+"_範囲.alp"
		buttons = append(buttons, b)
	}
	return buttons
}

func (s *Session) drawCompactPicker() {
	switch s.edition {
	case sistersCardPicker, petCardPicker:
		s.vrmSprite("キャラ選択画面.bmp")
	case clockworkPicker:
		s.vrmSprite("キャラ選択画面ベース.bmp")
		s.vrmSprite("お出かけ場所選択前.alp")
		if s.machine.Variables().Get(44) >= 0 {
			s.vrmSprite("ＭＡＰ選択ハーレム.alp")
		}
	case spiritPicker:
		if s.routePicker.program == programChooser {
			name := s.galleryCast()[min(3, max(0, s.machine.Variables().Get(13)))]
			s.vrmSprite("キャラ選択"+name+".bmp")
			return
		}
		s.vrmSprite("MAP選択背景.bmp")
		now := time.Now()
		for _, b := range s.spiritMarkers() {
			if s.menuHover != b.key {
				origin := b.rect.Min
				if img := s.vrmImage(b.base); img != nil {
					origin = origin.Sub(image.Pt(img.OffsetX, img.OffsetY))
				}
				s.drawAnimated(s.frame, s.res.load("vrm:MAPキャラ選択_"+b.label+".anm"), s.messageStarted, now, origin.X, origin.Y, 0, nil)
			}
		}
	}
}
