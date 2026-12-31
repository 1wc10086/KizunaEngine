package session

import "strconv"

// The 1024-pixel editions use the same close button but different score
// banks. Read the VM on each redraw so a slot restore and an in-game
// increment follow the same path. All marks are local, unscaled sprites.
func (s *Session) drawCompactStatus() {
	v := s.machine.Variables()
	switch s.edition {
	case sistersCardPicker:
		s.drawSisterScores()
	case clockworkPicker:
		for row, y := range []int{142, 258, 370} {
			for i := 0; i < min(7, int(v.Get(34+int32(row)))); i++ {
				s.vrmAt("好感度ハートオン.alp", 424+50*i, y+24*(i%2))
			}
		}
		for i := 0; i < min(4, int(v.Get(37))); i++ {
			s.vrmAt("好感度ゼンマイオン.alp", 403+67*i, 494)
		}
	case petCardPicker:
		// Each character has consecutive romance and obedience counters.
		// Four marks fit on the first row and three on the indented row.
		for row, y := range []int{183, 319, 456} {
			base := int32(35+row*2)
			for i := 0; i < min(7, int(v.Get(base))); i++ {
				s.vrmAt("好感度フラグ恋愛オン.alp", 565+61*(i%4)+31*(i/4), y+56*(i/4))
			}
			for i := 0; i < min(7, int(v.Get(base+1))); i++ {
				s.vrmAt("好感度フラグ従順オン.alp", 237+58*(i%4)+18*(i/4), y-6+63*(i/4))
			}
		}
	case spiritPicker:
		// The human branch increments the even member of each pair
		// relative to slot 35, although it appears on the right.
		for row := range 4 {
			base := int32(35+row*2)
			y := 186+104*row
			for i := 0; i < min(3, int(v.Get(base))); i++ {
				s.vrmAt("好感度フラグ恋愛オン.alp", 589+70*i, y)
			}
			for i := 0; i < min(3, int(v.Get(base+1))); i++ {
				s.vrmAt("好感度フラグ妖怪オン.alp", 238+70*i, y)
			}
		}
	}
}

func (s *Session) drawSisterScores() {
	v := s.machine.Variables()
	names := [...]string{"乃絵実", "友梨音", "実桜", "菜留", "アリス"}
	var scores [5]int
	leader := 0
	for i := range names {
		scores[i] = min(100, max(0, int(v.Get(33+int32(i)))))
		if scores[i] > scores[leader] {
			leader = i
		}
	}
	expression := "微笑み"
	if scores[leader] == 100 {
		expression = "喜び"
	}
	s.vrmSprite("好感度"+names[leader]+expression+".alp")
	for i, name := range names {
		prefix := "好感度名前表示"
		if i == leader {
			prefix = "好感度トップ表示"
		}
		// Three VRM directory entries include a space before the suffix.
		if i >= 1 && i <= 3 {
			name += " "
		}
		s.vrmSprite(prefix+name+".alp")
		n := scores[i]
		camoDigits(n, "好感度数字", "", 736-29*len(strconv.Itoa(n)), 146+73*i, 29, s.vrmAt)
	}
}

// The route script resets points at each promotion. Its chapter counter
// stores the rank in hundreds and uses 1000 for a completed track.
func (s *Session) drawIslandStatus() {
	s.vrmSprite("好感度_枠.alp")
	tabs := s.statusTabs()
	i := min(len(tabs)-1, max(0, s.statusTab))
	s.vrmSprite("好感度_選択タブ"+tabs[i]+"on.alp")
	s.vrmSprite("好感度_"+tabs[i]+".alp")
	v := s.machine.Variables()
	actor := [...]int32{0, 1, 2, 4, 3}[i]
	base := 36+3*actor
	rank := min(4, max(0, int(v.Get(51+actor))/100))
	points := min(5, max(0, int(v.Get(base))))
	s.vrmAt("好感度_ヤル気Rank"+string("EDCBA"[rank])+".alp", 726, 205)
	s.vrmAt("好感度_ヤル気p"+strconv.Itoa(points)+".alp", 715, 252)
	rate := "好感度_合格率"+strconv.Itoa(rank*25)+".alp"
	if img := s.vrmImage(rate); img != nil {
		s.vrmAt(rate, 755-img.Width, 299)
	}
	for j := 0; j < min(9, int(v.Get(base+1))); j++ {
		s.vrmAt("好感度_純愛度マークon.alp", 632+31*(j%5), 353+36*(j/5))
	}
	for j := 0; j < min(9, int(v.Get(base+2))); j++ {
		s.vrmAt("好感度_淫乱度マークon.alp", 635+30*(j%5), 442+36*(j/5))
	}
}
