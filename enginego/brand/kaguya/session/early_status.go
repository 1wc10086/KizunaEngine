package session

import (
	"image"
	"strconv"

	"kizuna/enginego/brand/kaguya/gfx"
)

// These six games share the toolbar command, but their status pages do
// not share the gallery order, number of tabs or placement of the exit.
func (s *Session) earlyStatusButtons() []vrmButton {
	var out []vrmButton
	tab := func(i int, label, stem, target, click string) {
		out = append(out, camoHot("status-tab:"+strconv.Itoa(i), label, stem, target, click, true))
	}
	back := func(stem, target, click string) []vrmButton {
		return append(out, camoHot("back", "戻る", stem, target, click, true))
	}
	switch s.edition {
	case sistersCardPicker, petCardPicker, clockworkPicker, spiritPicker:
		return back("好感度非表示", "ターゲット", "クリック")
	case islandPicker:
		for i, name := range s.statusTabs() {
			tab(i, name, "好感度_選択タブ"+name, "target", "click")
		}
		return back("好感度_非表示", "target", "click")
	case bakuPicker:
		n := len(bakuCast)
		tab((s.statusTab+n-1)%n, "前へ", "個人ルート左変更", "ターゲット", "クリック")
		tab((s.statusTab+1)%n, "次へ", "個人ルート右変更", "ターゲット", "クリック")
		return back("個人ルートキャンセル", "ターゲット", "クリック")
	case campusPicker:
		return back("ステータス画面_非表示", "target", "click")
	case lovePicker:
		for i, label := range []string{"キャラ一覧1", "キャラ一覧2", "アイテム欄"} {
			tab(i, label, "ステータス画面_"+label, "target", "click")
		}
		return append(out, vrmStates("back", "退出", "共通_退出ボタン", "on", "target", "click", "", true))
	case homePicker:
		for i, label := range s.statusTabs() {
			tab(i, label, "好感度画面_"+label, "target", "click")
		}
		return back("好感度画面_戻る", "target", "click")
	case mamaPicker:
		for i, label := range s.statusTabs() {
			tab(i, label, "好感度画面_キャラ選択"+label, "ターゲット", "クリック")
		}
		tab((s.statusTab+4)%5, "前へ", "好感度画面_キャラ選択前へ", "ターゲット", "クリック")
		tab((s.statusTab+1)%5, "次へ", "好感度画面_キャラ選択次へ", "ターゲット", "クリック")
		return back("好感度画面_閉じる", "ターゲット", "クリック")
	case anePicker:
		return back("好感度画面_EXIT", "target", "click")
	}
	return nil
}

func (s *Session) drawEarlyStatus() {
	switch s.edition {
	case sistersCardPicker, petCardPicker, clockworkPicker, spiritPicker:
		s.vrmSprite("好感度枠.alp")
		s.drawCompactStatus()
		s.vrmSprite("好感度非表示オン.alp")
		return
	case islandPicker:
		s.drawIslandStatus()
		return
	}
	v := s.machine.Variables()
	i := min(len(s.statusTabs())-1, max(0, s.statusTab))
	switch s.edition {
	case bakuPicker:
		s.vrmSprite("個人ルート"+bakuCast[i]+".bmp")
		if i < 3 {
			for j, name := range []string{"恋愛値8_", "親愛値8_"} {
				n := min(8, int(v.Get(36+int32(2*i+j))))
				if n > 0 {
					s.vrmSprite(name+strconv.Itoa(n)+".alp")
				}
			}
		}
		if i == 5 {
			s.vrmSprite("個人ルートハーレム条件表示.alp")
		}
	case campusPicker:
		s.drawCampusStatus()
	case lovePicker:
		s.drawLoveStatus(i)
	case homePicker:
		s.drawHomeStatus(i)
	case mamaPicker:
		name := s.statusTabs()[i]
		level := v.Get([...]int32{44, 46, 48, 50, 51}[i])
		base := "メインキャラ溺愛"
		if i >= 3 {
			base = "サブキャラ好感"
		}
		s.vrmSprite("好感度画面_ベース"+base+".alp")
		s.vrmSprite("好感度画面_"+name+strconv.Itoa(1+int(boolToInt(level >= 10)))+".alp")
		// Heart halves use separate local sprites at the same five anchors.
		for n := 0; n < min(10, int(level)); n++ {
			s.vrmAt("好感度画面_ハートゲージ"+[]string{"左", "右"}[n%2]+".alp", 712+97*(n/2), 205+66*((n/2)%2))
		}
		if i < 3 {
			for n := 1; n <= min(10, int(v.Get(45+int32(i*2)))); n++ {
				s.vrmSprite("好感度画面_聖乳メモリ"+strconv.Itoa(n)+".alp")
			}
		}
	case anePicker:
		s.vrmSprite("好感度画面_ベース.alp")
		// The heart table at 0x55f278 uses two rows of five per variable.
		for j, at := range [...]image.Point{{410,109},{410,228},{919,109},{919,228},{410,445},{410,564},{919,445}} {
			for k := 0; k < min(10, int(v.Get(41+int32(j)))); k++ {
				s.vrmAt("好感度ハートマーク.alp", at.X+41*(k%5), at.Y+39*(k/5))
			}
		}
	}
}

func (s *Session) drawCampusStatus() {
	s.vrmSprite("ステータス画面_ベース.bmp")
	v := s.machine.Variables()
	for j, label := range []string{"知識", "体力", "社交性", "魅力", "テク"} {
		n := min(20, max(0, int(v.Get(41+int32(j)))))
		stem := "ステータス画面_主人公_"+label
		s.vrmSprite(stem+"RANK_"+string("EDCBA"[n/5])+".alp")
		// The extra ス is part of the shipped numeric atlas name.
		if j == 2 {
			stem = "ステータス画面_主人公ス_社交性"
		}
		remainder := n%5
		if n == 20 {
			remainder = 5
		}
		s.vrmSprite(stem+"数値_"+strconv.Itoa(remainder)+".alp")
	}
	for j, name := range []string{"佳純","汐梨","百香","紅伽","依里子"} {
		n := min(4, max(0, v.Get(46+int32(j))))
		suffix := [...]string{"1","25","50","75","MAX"}[n]
		s.vrmSprite("ステータス画面_好感度_"+name+"_"+suffix+".alp")
	}
}

func (s *Session) drawLoveStatus(page int) {
	const prefix = "ステータス画面_"
	s.vrmSprite(prefix+[]string{"ページ1（キャラ一覧1）","ページ2（キャラ一覧2）","ページ3（アイテム欄）"}[page]+".alp")
	v := s.machine.Variables()
	if page == 2 {
		for j := 0; j < 8; j++ {
			if v.Get(57+int32(j)) > 0 {
				s.vrmSprite(prefix+"アイテム欄on_"+strconv.Itoa(j+1)+".alp")
			}
		}
		return
	}
	img := s.vrmImage(prefix+"好感度ゲージ.alp")
	if img == nil {
		return
	}
	src := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
	gauge := func(index int32, x, y int) {
		n := min(100, max(0, int(v.Get(index))))
		if n > 0 {
			s.frame.BlendRect(&src, image.Rect(0, 0, img.Width*n/100, img.Height), x, y)
		}
		camoDigits(n, prefix+"好感度数値", "", x+img.Width-10*len(strconv.Itoa(n)), y-15, 10, s.vrmAt)
	}
	if page == 0 {
		for j, at := range [...]image.Point{{332,67},{682,67},{507,240}} {
			gauge(43+int32(j), at.X, at.Y)
			gauge(49+int32(2*j), at.X, at.Y+38)
			gauge(50+int32(2*j), at.X, at.Y+76)
		}
	} else {
		gauge(46, 332, 67)
		gauge(55, 332, 105)
		gauge(47, 682, 67)
		gauge(48, 507, 240)
	}
}

func (s *Session) drawHomeStatus(i int) {
	s.vrmSprite("好感度画面_"+s.statusTabs()[i]+".alp")
	v := s.machine.Variables()
	base := [...]int32{43,46,49,51}[i]
	// Start.exe 0x55c730 describes six or eight hearts. The second
	// pair of characters omits the middle row and stores only two stats.
	xs := []int{680,722,765,807,850,892}
	y := 524
	if i >= 2 {
		xs = []int{676,706,736,766,796,826,856,886}
		y = 402
	}
	points := int(v.Get(base))
	for j, x := range xs {
		if points <= 2*j {
			break
		}
		name := "好感度画面_恋愛Ｐ"
		if points == 2*j+1 {
			name += "ハーフ"
		}
		s.vrmAt(name+".alp", x, 266+27*(j%2))
	}
	if i < 2 {
		for j, x := range [...]int{674,711,748,785,822,858,895} {
			if j < int(v.Get(base+1)) {
				s.vrmAt("好感度画面_母性愛Ｐ.alp", x, 391+25*(j%2))
			}
		}
		base++
	}
	for j, x := range [...]int{680,733,785,838,891} {
		if j < int(v.Get(base+1)) {
			s.vrmAt("好感度画面_妊娠Ｐ.alp", x, y)
		}
	}
}
