package session

import (
	"image"
	"strconv"

	"kizuna/enginego/brand/kaguya/gfx"
)

func (s *Session) statusTabs() []string {
	switch s.edition {
	case islandPicker:
		// The fourth and fifth tabs reverse the event table order.
		return []string{"楓", "華蓮", "里美", "モニカ", "冬海"}
	case bakuPicker:
		return bakuCast[:]
	case homePicker:
		return earlyDistricts[homePicker].events[:4]
	case mamaPicker:
		return earlyDistricts[mamaPicker].events[:5]
	case lovePicker:
		return []string{"キャラ一覧1", "キャラ一覧2", "アイテム欄"}
	}
	tabs := s.galleryCast()
	if s.edition == sistersPicker {
		return tabs[:3]
	}
	if s.edition == wardPicker || s.edition == friendPicker || s.edition == bunnyPicker {
		return tabs[:4]
	}
	if s.edition == cityPicker {
		tabs[4] = "絆石"
	}
	return tabs[:]
}

func (s *Session) editionStatusButtons() []vrmButton {
	if s.edition >= bakuPicker {
		return s.earlyStatusButtons()
	}
	var out []vrmButton
	sep, back, base := "", "戻る", "off"
	switch s.edition {
	case sistersPicker:
		for i, name := range s.statusTabs() {
			b := vrmStates("status-tab:"+strconv.Itoa(i), name, "好感度画面_キャラ選択"+name, "ターゲット", "ターゲット", "クリック", "", true)
			b.backdrop = i != s.statusTab
			out = append(out, b)
		}
		close := vrmStates("back", "閉じる", "好感度画面_閉じる", "ターゲット", "ターゲット", "クリック", "", true)
		close.backdrop = true
		return append(out, close)
	case friendPicker:
		sep = "_"
	case cityPicker:
		sep, back = "_", "閉じる"
	case estatePicker:
		base = "on"
	}
	for i, name := range s.statusTabs() {
		stem, normal := name, "off"
		if s.edition == friendPicker {
			stem = "キャラ選択"+name
		}
		if s.edition == estatePicker && i == 4 && s.machine.Variables().Get(73) == 0 {
			stem += "解放前"
		}
		if i == s.statusTab {
			normal = "on"
		}
		out = append(out, vrmStates("status-tab:"+strconv.Itoa(i), name, "ステータス画面_"+stem+sep, normal, "target", "click", "", true))
	}
	return append(out, vrmStates("back", back, "ステータス画面_"+back+sep, base, "target", "click", "", true))
}

func (s *Session) drawEditionStatus() {
	if s.edition >= bakuPicker {
		s.drawEarlyStatus()
		return
	}
	names := s.statusTabs()
	i := min(len(names)-1, max(0, s.statusTab))
	name := names[i]
	v := s.machine.Variables()
	switch s.edition {
	case sistersPicker:
		s.vrmSprite("好感度画面_ベース.alp")
		s.vrmSprite("好感度画面_"+name+".alp")
		s.drawEventStatus(i)
		return
	case friendPicker, bunnyPicker:
		s.vrmSprite("ステータス画面_ベース.alp")
		s.vrmSprite("ステータス画面_"+name+"ベース.alp")
		s.drawEventStatus(i)
		return
	}
	s.vrmSprite("ステータス画面_ベース.bmp")
	const stem = "ステータス画面_"
	// The three editions position their digit sprites independently of
	// the backdrop. Coordinates refer to the ones digit, growing left.
	number := func(prefix string, n int32, x, y, advance int) {
		n = max(0,min(n,999))
		for {
			s.vrmAt(stem+prefix+strconv.Itoa(int(n%10))+".alp", x, y)
			n /= 10
			if n == 0 {
				break
			}
			x -= advance
		}
	}
	switch s.edition {
	case estatePicker:
		if i == 4 && v.Get(73) == 0 {
			s.vrmSprite(stem+"その他ベース_解放前.alp")
		} else {
			s.vrmSprite(stem+name+"ベース.alp")
		}
		if i < 4 {
			for j := 1; j <= 12; j++ {
				asset := stem+name+"_収集情報"+strconv.Itoa(j)
				if v.Get(int32(68+i))&(1<<(j-1)) == 0 {
					asset += "_解放前"
				}
				s.vrmSprite(asset+".alp")
			}
		}
	case cityPicker:
		s.vrmSprite(stem+name+"_ベース.alp")
		if i < 3 {
			number("魅了ゲージ数値_", v.Get(int32(49+i)), 1018,349,15)
			if v.Get(int32(53+i)) != 0 {
				s.vrmSprite(stem+name+"_種族因果律.alp")
			}
		} else {
			for j, stone := range []string{"蒼江","鬼上","仙賀"} {
				if v.Get(int32(62+j)) != 0 {
					s.vrmSprite(stem+name+"_"+stone+"の絆石.alp")
				}
			}
			if i == 4 {
				for j, person := range []string{"舞凍","紅音","夜叉","鈴鹿","サリー","セイラ"} {
					for k := 1; k <= min(3,int(v.Get(int32(56+j)))); k++ {
						s.vrmSprite(stem+"絆石の欠片_"+person+strconv.Itoa(k)+".alp")
					}
				}
			}
		}
	case wardPicker:
		s.vrmSprite(stem+name+"ベース.alp")
		if i < 3 {
			for j := 0; j < 3; j++ {
				s.drawWardGauge(j, int(v.Get(int32(58+i*3+j))))
			}
		} else {
			s.drawWardGauge(3, int(v.Get(67)))
			for j := 0; j < min(4,int(v.Get(68))); j++ {
				s.vrmAt(stem+"治験P.alp", [...]int{540,637,735,832}[j],545)
			}
		}
	}
}

// The UP layer is a prepainted full gauge. Crop it from the bottom
// instead of scaling it, preserving the frame and the original tick spacing.
func (s *Session) drawWardGauge(kind, value int) {
	const stem = "ステータス画面_"
	cell := [...]struct {
		name string
		cap, center, y, maxX, maxY int
	}{
		{"好感度", 13, 781, 330, 845, 297},
		{"淫乱度", 13, 550, 398, 614, 365},
		{"独占欲", 6, 708, 549, 774, 516},
		{"好感度_藤夏", 13, 709, 311, 773, 279},
	}[kind]
	value = min(cell.cap, max(0, value))
	frame := stem + cell.name + "_枠"
	s.vrmSprite(frame + ".alp")
	if value > 0 {
		if img := s.vrmImage(frame + "UP.alp"); img != nil {
			top := img.Height - img.Height/cell.cap*value
			if value == cell.cap {
				top = 0
			}
			fill := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
			s.frame.BlendRect(&fill, image.Rect(0, top, img.Width, img.Height), img.OffsetX, img.OffsetY+top)
		}
	}
	x := cell.center
	if value >= 10 {
		s.vrmAt(stem+"1.alp", x-23, cell.y)
		x += 24
	}
	s.vrmAt(stem+strconv.Itoa(value%10)+".alp", x, cell.y)
	if value == cell.cap {
		s.vrmAt(stem+"MAXアイコン.alp", cell.maxX, cell.maxY)
	}
}

// The point icons are local AP images. Their screen anchors live in the
// executable, not in the character backgrounds. Clamp to the actual number
// of cells so a higher score cannot cover the navigation controls.
func (s *Session) drawEventStatus(i int) {
	v := s.machine.Variables()
	base := int32(47+3*i)
	switch s.edition {
	case sistersPicker:
		for j := range min(12, int(v.Get(base))) {
			s.vrmAt("好感度画面_恋愛P.alp", 673+70*(j/2)+33*(j%2), 157+50*(j%2))
		}
		for j := range min(12, int(v.Get(base+1))) {
			s.vrmAt("好感度画面_淫欲P.alp", 671+70*(j/2)+24*(j%2), 289+56*(j%2))
		}
		for j := range min(8, int(v.Get(base+2))) {
			s.vrmAt("好感度画面_ハーレムP.alp", 651+j*58, 431)
		}
	case friendPicker:
		if i == 3 {
			return
		}
		base = int32(47+3*friendCounter[i])
		for row, name := range []string{"好感度P", "淫欲P"} {
			score := min(8, int(v.Get(base+int32(row))))
			for j := 0; j*2 < score; j++ {
				suffix := ""
				if j*2+1 == score {
					suffix = "ハーフ"
				}
				s.vrmAt("ステータス画面_"+name+suffix+".alp", 549+6*row+j*121, 162+175*row)
			}
		}
		for j := range min(3, int(v.Get(base+2))) {
			s.vrmAt("ステータス画面_独占欲P.alp", 582+157*j, 528)
		}
	case bunnyPicker:
		i = bunnyStatusCounter[i]
		for j := range min(8, int(v.Get(47+int32(i)))) {
			s.vrmAt("ステータス画面_好感度P.alp", 471+123*(j%4), 184+188*(j/4))
		}
		if v.Get(51+int32(i)) != 0 {
			s.vrmSprite("ステータス画面_ゴールドバッジ.alp")
		}
	}
}
