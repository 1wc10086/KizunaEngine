package session

import (
	"strconv"
)

// Program 2 writes its selection into prog_result. In the district
// editions, location variables are parallel to event IDs. The renderer
// and input both read them afresh after a native slot restore.
type districtBoard struct {
	prefix string
	locations, events []string
	first int32
	explore bool
}

var earlyDistricts = map[pickerEdition]districtBoard{
	islandPicker: {"MAP選択_", []string{"ホテル", "ビーチ", "島の道", "船発着場", "スパ", "ショッピングモール", "鍾乳洞", "天文台"},
		[]string{"楓", "華蓮", "里美", "冬海", "モニカ", "ハーレム"}, 57, true},
	campusPicker: {"MAP画面_", []string{"自然公園","文化施設","大学病院","学生寮","大学教室","モノレール","スポーツ施設","駅前"},
		[]string{"佳純","汐梨","百香","紅伽","依里子","ハーレム"}, 57, true},
	lovePicker: {"MAP選択画面_", []string{"ウォーターフロント","天野家","蒼江家","阿陣塚学園","阿陣塚駅","鬼上温泉街","鬼上麓ケーブル駅"},
		[]string{"紅音","セイラ","鈴鹿","舞凍","桔梗","アヴリル","母娘","グリグラ","ハーレム"}, 74, true},
	homePicker: {"MAP選択画面_", []string{"マンションエントランス","マンション最上階プール","北川家","商店街","女子高正門","川島家","自然公園","道路","駅改札前","麻木坂大学","麻木第一学園"},
		[]string{"響子","千景","雪舞","亜季","ハーレム千景響子","ハーレム響子雪舞","ハーレム千景亜季"}, 60, false},
	mamaPicker: {"MAP画面_", []string{"ウォーターフロント","天野家","蒼江家","阿陣塚学園","阿陣塚駅","鬼上温泉街","鬼上麓ケーブル駅","通学路","阿陣塚病院","鬼乃崎海岸","魔封監獄"},
		[]string{"舞凍","夜叉","サリー","茜","ミーメ","ハーレム"}, 58, true},
}

var sisterCast = [...]string{"藍衣","青葉","詩子","時雨","ハーレム"}
var bakuCast = [...]string{"律香","和奏","真白","深蘭","沙也加","未開放"}

func (s *Session) boardPeriod() string {
	period := s.machine.Variables().Get(30)
	if s.edition == islandPicker && period == 2 {
		return "晩"
	}
	if period == 0 {
		return "昼"
	}
	if s.edition == campusPicker || s.edition == mamaPicker && period >= 2 {
		return "夜"
	}
	return "夕"
}

func (s *Session) districtButton(b districtBoard, i int) vrmButton {
	name, number := b.locations[i], strconv.Itoa(i+1)
	stem, target, click := b.prefix+name, "target", "click"
	mask := ""
	switch s.edition {
	case islandPicker:
		v := camoHot("pick-panel:"+strconv.Itoa(i), name, b.prefix, "target演出"+name, "click演出"+name, true)
		v.mask = b.prefix+"カーソル範囲"+name+".alp"
		v.rect = s.vrmRect(vrmButton{base: v.mask})
		return v
	case campusPicker:
		stem = b.prefix+"map選択"+s.boardPeriod()
		target, click = "target_"+number, "clik_"+number
		mask = b.prefix+"map選択範囲_"+number+".alp"
	case lovePicker:
		stem += "_"
	}
	v := vrmStates("pick-panel:"+strconv.Itoa(i), name, stem, target, target, click, "", b.explore)
	v.mask, v.backdrop = mask, true
	for id := range b.events {
		if s.machine.Variables().Get(b.first+int32(id)) == int32(i) {
			v.enabled = true
			break
		}
	}
	return v
}

func (s *Session) districtPanel(b districtBoard, n int) []vrmButton {
	var buttons []vrmButton
	for i, name := range b.events {
		if s.machine.Variables().Get(b.first+int32(i)) != int32(n) {
			continue
		}
		// Locations follow the executable's variable table, while
		// ルート処理 compares prog_result in a different order.
		key := "pick:"+strconv.Itoa(s.districtResult(i))
		var v vrmButton
		switch s.edition {
		case campusPicker:
			number := strconv.Itoa(i+1)
			if i == 5 {
				number = "7"
			}
			v = vrmStates(key, name, b.prefix+"キャラ選択", "on_"+number, "target_"+number, "clik_"+number, "", true)
		case homePicker, islandPicker:
			v = vrmStates(key, name, b.prefix+name, "on", "target", "click", "", true)
		default:
			stem := b.prefix+name
			if s.edition == mamaPicker {
				stem = b.prefix+"キャラ選択_"+name
			}
			v = vrmStates(key, name, stem, "_off", "_target", "_click", "", true)
			v.base = stem+".alp"
		}
		buttons = append(buttons, v)
	}
	key := "pick:"+strconv.Itoa(len(b.events)+n)
	var back vrmButton
	switch s.edition {
	case islandPicker:
		// Result 5 is the combined event. Exploration uses 6 + room.
		if s.machine.Variables().Get(62) != int32(n) {
			buttons = append(buttons, vrmStates(key, "探索", b.prefix+"探索", "on", "target", "click", "", true))
		}
		back = vrmStates("pick-close", "戻る", b.prefix+"非表示", "on", "target", "click", "", true)
	case campusPicker:
		stem := b.prefix+"キャラ選択"
		buttons = append(buttons, vrmStates(key,"探索",stem,"on_6","target_6","clik_6","",true))
		back = vrmStates("pick-close","戻る",stem,"target_非表示","target_非表示","clik_非表示","",true)
	case lovePicker:
		buttons = append(buttons, vrmStates(key,"魔素",b.prefix+"魔素","_off","_target","_click","",true))
		back = vrmStates("pick-close","戻る",b.prefix+"キャラ選択非表示","target","target","click","",true)
	case homePicker:
		back = vrmStates("pick-close","戻る",b.prefix+"戻る","target","target","click","",true)
	case mamaPicker:
		stem := b.prefix+"キャラ選択_"
		buttons = append(buttons, vrmStates(key,"探索",stem+"探索","_lock","_target","_click","",true))
		buttons[len(buttons)-1].base = stem+"探索.alp"
		back = vrmStates("pick-close","戻る",stem+"非表示","_off","_target","_click","",true)
	}
	back.backdrop = s.edition != mamaPicker && s.edition != islandPicker
	return append(buttons, back)
}

func (s *Session) earlyPickerButtons() []vrmButton {
	var buttons []vrmButton
	switch s.edition {
	case sistersCardPicker, petCardPicker, clockworkPicker, spiritPicker:
		return s.compactPickerButtons()
	case bakuPicker:
		for i, name := range bakuCast {
			// State 1 previews the next route but its counter is still
			// negative. Dispatching it would immediately reopen this menu.
			state := s.machine.Variables().Get(48+2*int32(i))
			unlocked := state == 2
			if i == 5 && state == 0 {
				continue
			}
			v := vrmStates("pick:"+strconv.Itoa(i),name,"キャラ選択","ターゲット"+name,"ターゲット"+name,"クリック"+name,"",unlocked)
			v.backdrop = true
			if i < 5 {
				v.mask = "キャラ選択"+name+"範囲.alp"
			}
			buttons = append(buttons,v)
		}
	case anePicker:
		return s.aneButtons()
	default:
		board := earlyDistricts[s.edition]
		for i := range board.locations {
			buttons = append(buttons,s.districtButton(board,i))
		}
	}
	return buttons
}

func (s *Session) drawEarlyPicker() {
	switch s.edition {
	case sistersCardPicker, petCardPicker, clockworkPicker, spiritPicker:
		s.drawCompactPicker()
		return
	case bakuPicker:
		s.vrmSprite("キャラ選択.bmp")
		if s.machine.Variables().Get(58) == 0 {
			s.vrmSprite("キャラ選択未開放.alp")
		}
		return
	case anePicker:
		s.drawAnePicker()
		return
	}
	b := earlyDistricts[s.edition]
	period := s.boardPeriod()
	switch s.edition {
	case islandPicker:
		s.vrmSprite(b.prefix+"ベースMAP"+period+".bmp")
	case campusPicker:
		s.vrmSprite(b.prefix+period+"on.bmp")
	case lovePicker:
		s.vrmSprite("MAP選択画面.bmp")
		s.drawMagicGauge()
	case homePicker:
		s.vrmSprite(b.prefix+"MAP.bmp")
	case mamaPicker:
		s.vrmSprite(b.prefix+"べース_"+period+".bmp")
	}
	n := s.routePicker.character
	if n < 0 || n >= len(b.locations) {
		for i := range b.locations {
			for j := range b.events {
				if s.machine.Variables().Get(b.first+int32(j)) != int32(i) {
					continue
				}
				r := s.vrmRect(s.districtButton(b,i))
				mark := b.prefix+"イベントマーク.alp"
				if s.edition == campusPicker || s.edition == islandPicker {
					mark = "MAP選択_キャラハートマーク.alp"
				} else if s.edition == mamaPicker {
					mark = b.prefix+"シンボルマーク_"+b.events[j]+".alp"
				}
				if img := s.vrmImage(mark); img != nil && !r.Empty() {
					s.vrmAt(mark, r.Min.X+(r.Dx()-img.Width)/2, r.Min.Y+(r.Dy()-img.Height)/2)
				}
				break
			}
		}
		return
	}
	name := b.locations[n]
	switch s.edition {
	case islandPicker:
		s.vrmSprite(b.prefix+name+period+".alp")
	case campusPicker:
		s.vrmSprite(b.prefix+period+"_"+strconv.Itoa(n+1)+"_"+name+".bmp")
	case lovePicker:
		s.vrmSprite(b.prefix+name+"_"+period+".alp")
	case homePicker:
		s.vrmSprite(b.prefix+"キャラ選択.alp")
	case mamaPicker:
		s.vrmSprite(b.prefix+"キャラ選択_"+name+"_"+period+".alp")
	}
}

// Both Holic scripts test 4 for the fourth location variable and 3 for
// the fifth. The art and location still belong to the original index.
func (s *Session) districtResult(i int) int {
	if (s.edition == mamaPicker || s.edition == lovePicker) && (i == 3 || i == 4) {
		return 7-i
	}
	return i
}
