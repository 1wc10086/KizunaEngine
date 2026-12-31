package session

import "strconv"

// The city map displays the elapsed day (zero-based "days" + 1).
// The other two dialogs display the calendar day, including month rollover.
func (s *Session) drawPickerCalendar() {
	v := s.machine.Variables()
	digits := func(prefix string, n int32, x, y, tx, ty int) {
		if n < 0 || n > 99 {
			return
		}
		s.vrmAt(prefix+strconv.Itoa(int(n%10))+".alp", x, y)
		if n >= 10 {
			s.vrmAt(prefix+strconv.Itoa(int(n/10))+".alp", tx, ty)
		}
	}
	switch s.edition {
	case friendPicker:
		digits("キャラクター選択日付_", v.Get(31)+1, 130, 72, 87, 72)
	case bunnyPicker:
		month, day := v.Get(27), v.Get(28)
		digits("キャラクター選択日付_", month, 1094, 598, 1061, 598)
		digits("キャラクター選択日付_", day, 1187, 598, 1154, 598)
	case sistersPicker:
		digits("MAP画面日付_", v.Get(31)+1, 113, 19, 87, 19)
	case cityPicker:
		digits("MAP画面日付_", v.Get(31)+1, 46, 5, 8, 5)
	case estatePicker:
		digits("選択画面_", v.Get(43), 125, 42, 83, 49)
		if t := v.Get(45); t >= 0 && t <= 2 {
			s.vrmSprite("選択画面_時間_" + [...]string{"AM", "PM", "Night"}[t] + ".alp")
		}
	case wardPicker:
		digits("キャラ選択_", v.Get(43), 202, 124, 170, 124)
		if m := v.Get(42); m == 8 || m == 9 {
			s.vrmSprite("キャラ選択_" + [...]string{"AUG", "SEP"}[m-8] + ".alp")
		}
		if t := v.Get(45); t == 0 || t == 1 {
			s.vrmSprite("キャラ選択_" + [...]string{"AM", "PM"}[t] + ".alp")
		}
	}
}

// Event artwork has no embedded position. These anchors come from each
// dialog's button table. Paint after hover/press art without adding hits.
func (s *Session) drawEditionBadges() {
	if s.machine == nil || s.routePicker.hint {
		return
	}
	v := s.machine.Variables()
	panel := s.routePicker.character
	switch s.edition {
	case friendPicker:
		if panel >= 0 && panel < 5 {
			names := [...]string{"通常イベント", "Hイベント", "ルート", "ハーレム"}
			if n := v.Get(int32(68+friendCounter[panel])); n >= 0 && n < int32(len(names)) {
				s.vrmSprite("キャラクター選択_シンボル"+names[n]+".alp")
			}
		}
	case bunnyPicker:
		if v.Get(13) != 1 || panel >= 0 {
			return
		}
		for col := 0; col < 4; col++ {
			id := int32(col)
			x := [...]int{28, 266, 505, 743}[col]
			if v.Get(51+id) != 0 {
				s.vrmAt("キャラクター選択_ゴールドバッジ.alp", x+133, 407)
			}
			if v.Get(60+id) == 0 && v.Get(55+id) != 0 {
				s.vrmAt("キャラクター選択_Ｈイベント.alp", x, 190)
			}
		}
	case wardPicker:
		names := [...]string{"通常イベント", "Hイベント", "恋人ルート", "束縛ルート"}
		for i, p := range [...][2]int{{444, 163}, {576, 415}, {795, 217}, {1014, 392}} {
			if event := v.Get(int32(70+i)); event >= 0 && event < int32(len(names)) {
				s.vrmAt("キャラ選択_"+names[event]+".alp", p[0], p[1])
			}
		}
	case estatePicker:
		names := [...]string{"通常イベント", "Hイベントアイコン", "個別ルートアイコン"}
		badge := func(slot, x, y int) {
			if event := v.Get(int32(slot)); event >= 0 && event < int32(len(names)) {
				s.vrmAt("選択画面_"+names[event]+".alp", x, y)
			}
		}
		if panel >= 0 && panel < 4 {
			badge(80+panel, 848, 208)
			badge(74+panel, 848, 369)
			return
		}
		for i, x := range [...]int{192, 367, 741, 917} {
			if v.Get(int32(74+i)) >= 0 || v.Get(int32(80+i)) >= 0 {
				s.vrmAt("選択画面_イベント発生アイコン.alp", x, 411)
			}
		}
		badge(84, 381, 581)
		badge(85, 557, 581)
		badge(86, 726, 581)
		badge(79, 469, 156)
	case cityPicker:
		if panel < 0 {
			anchors := [...][2]int{{426, 74}, {69, 260}, {138, 446}, {803, 184}, {855, 302}, {721, 403}, {1219, 388}, {1160, 591}}
			var drawn [len(anchors)]bool
			for i := range cityEvents {
				d := s.cityLocation(i)
				if d >= 0 && d < len(anchors) && !drawn[d] {
					drawn[d] = true
					s.vrmAt("MAP画面_イベントシンボル.alp", anchors[d][0], anchors[d][1])
				}
			}
			return
		}
		if panel != 6 {
			return
		}
		for i, x := range [...]int{343, 574, 802, 1031} {
			switch v.Get(int32(75 + i)) {
			case 0:
				s.vrmAt("キャラ選択_"+cityCast[i]+"ルート.alp", x, 169)
			case 1:
				s.vrmAt("キャラ選択_Hイベント.alp", x, 169)
			case 2:
				if i < 3 {
					s.vrmAt("キャラ選択_trueルート（"+cityCast[i]+"）.alp", x, 169)
				}
			}
		}
		if v.Get(78) >= 0 {
			for i, name := range [...]string{"蒼江", "鬼上", "仙賀"} {
				stem := "MAP画面_キャラ選択_モルガン_" + name + "の絆石"
				if v.Get(int32(62+i)) == 0 {
					stem += "_lock"
				}
				s.vrmSprite(stem + ".alp")
			}
		}
	}
}
