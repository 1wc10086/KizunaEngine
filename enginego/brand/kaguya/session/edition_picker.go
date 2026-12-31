package session

import (
	"image"
	"strconv"

	"kizuna/enginego/core"
)

// Program IDs are local to a title. In particular, program 2 can mean
// either a room map or a two-stage district/character selector.
type pickerEdition uint8

const (
	noPicker pickerEdition = iota
	estatePicker
	cityPicker
	wardPicker
	sistersPicker
	friendPicker
	bunnyPicker
	bakuPicker
	campusPicker
	lovePicker
	homePicker
	mamaPicker
	anePicker
	sistersCardPicker
	petCardPicker
	clockworkPicker
	spiritPicker
	islandPicker
)

// These four executables share the shorter system-variable table. Keep
// the scene reset and native save layout together: the legacy place and
// restart_point indices (47, 54) are both live route variables here.
func (e pickerEdition) compactSystemVars() bool {
	switch e {
	case cityPicker, sistersPicker, friendPicker, bunnyPicker, bakuPicker, campusPicker, lovePicker, homePicker, mamaPicker, anePicker, sistersCardPicker, petCardPicker, clockworkPicker, spiritPicker, islandPicker:
		return true
	}
	return false
}

var estateCast = [...]string{"小羽玖", "永久", "碧桜", "朱夏", "その他"}
var cityCast = [...]string{"ハトホル", "アストライア", "アルル", "モルガン", "その他"}
var wardCast = [...]string{"ヒナタ", "凛音", "茅乃", "藤夏", "その他"}

func (s *Session) galleryCast() [5]string {
	switch s.edition {
	case sistersCardPicker:
		return [5]string{"乃絵実", "友梨音", "実桜", "菜留", "その他"}
	case petCardPicker:
		return [5]string{"咲耶", "琴梨", "シュリ", "双子", "その他"}
	case clockworkPicker:
		return [5]string{"芽依", "瑠璃香", "紗希", "イバラキ", "その他"}
	case spiritPicker:
		return [5]string{"星花", "ルル", "由夏", "倫寧", "その他"}
	case islandPicker:
		return [5]string{"楓", "華蓮", "里美", "その他"}
	case bakuPicker:
		return [5]string{"律香","和奏","真白","深蘭","その他"}
	case campusPicker:
		return [5]string{"佳純","汐梨","百香","依里子","その他"}
	case lovePicker:
		return [5]string{"紅音","鈴鹿","セイラ","舞凍","その他"}
	case homePicker:
		return [5]string{"響子","千景","雪舞","亜季","その他"}
	case mamaPicker:
		return [5]string{"舞凍","夜叉","サリー","茜","その他"}
	case anePicker:
		return [5]string{"藍衣","青葉","詩子","時雨","その他"}
	case estatePicker:
		return estateCast
	case cityPicker:
		return cityCast
	case wardPicker:
		return wardCast
	case sistersPicker:
		return [5]string{"佳伽", "伊鞠", "璃燈", "その他"}
	case friendPicker:
		return [5]string{"瑛巳", "史乃亜", "莉愛", "由依子", "その他"}
	case bunnyPicker:
		return [5]string{"凛子", "伽奈", "清子", "紬貴", "その他"}
	}
	return galleryCharacters
}

func (s *Session) editionProgram(sub int32) bool {
	switch s.edition {
	case sistersCardPicker, petCardPicker, clockworkPicker:
		return sub == programChooser
	case spiritPicker:
		return sub == 2 || sub == programChooser
	case islandPicker:
		return sub == 2
	}
	if sub == loveTradeProgram {
		return s.edition == lovePicker
	}
	if sub == earlyCommandProgram {
		return s.edition == campusPicker || s.edition == lovePicker
	}
	if s.edition == sistersPicker || s.edition == lovePicker {
		return sub == 2 || sub == programChooser
	}
	if s.edition == cityPicker || s.edition >= bakuPicker {
		return sub == 2
	}
	return (s.edition == estatePicker || s.edition == wardPicker || s.edition == friendPicker || s.edition == bunnyPicker) && sub == programChooser
}

func (s *Session) editionButtons() []vrmButton {
	if s.tradingItems() {
		return s.tradeButtons()
	}
	if s.ritualChoice() {
		return s.ritualButtons()
	}
	if s.earlyCommand() {
		return s.appendRouteCommands(s.commandButtons())
	}
	if s.edition >= bakuPicker {
		board := earlyDistricts[s.edition]
		if n := s.routePicker.character; n >= 0 && n < len(board.locations) {
			return s.districtPanel(board, n)
		}
		return s.appendRouteCommands(s.earlyPickerButtons())
	}
	vars := s.machine.Variables()
	var buttons []vrmButton
	switch s.edition {
	case sistersPicker, friendPicker, bunnyPicker:
		return s.eventButtons()
	case estatePicker:
		// Art spells the first heroine's name differently from RegistCg.
		people := [...]string{"小羽久", "永久", "碧桜", "朱夏"}
		if n := s.routePicker.character; n >= 0 && n < len(people) {
			for i, name := range []string{"面会", "情報収集", "閉じる"} {
				key := "pick-close"
				if i < 2 {
					key = "pick:"+strconv.Itoa(n+i*6)
				}
				buttons = append(buttons, vrmStates(key, name, "選択画面_選択分岐_"+name, "on", "target", "click", "", true))
			}
			return buttons
		}
		for i, name := range people {
			personal, main := vars.Get(74+int32(i)) >= 0, vars.Get(80+int32(i)) >= 0
			key := "pick:"+strconv.Itoa(i)
			if main && personal {
				key = "pick-panel:"+strconv.Itoa(i)
			} else if main {
				key = "pick:"+strconv.Itoa(i+6)
			}
			buttons = append(buttons, vrmStates(key, estateCast[i], "選択画面_"+name, "on", "target", "click", "lock", personal || main))
		}
		for i, name := range []string{"ハーレム", "探索", "刑二", "晶絵", "七井", "SKIP"} {
			id := [...]int{4,5,10,11,12,13}[i]
			if id == 11 && vars.Get(73) == 0 {
				name += "解放前"
			}
			buttons = append(buttons, vrmStates("pick:"+strconv.Itoa(id), name, "選択画面_"+name, "on", "target", "click", "lock", id == 13 || vars.Get(int32(74+id)) >= 0))
		}
	case wardPicker:
		for i, name := range []string{"ヒナタ", "凛音", "芽乃", "藤夏", "ハーレム", "スキップ"} {
			// The group event flag precedes the four individual flags.
			enabled := i == 5 || vars.Get(int32(70+i)) >= 0
			if i == 4 {
				enabled = vars.Get(69) >= 0
			}
			b := vrmStates("pick:"+strconv.Itoa(i), name, "キャラ選択_"+name, "off", "target", "click", "lock", enabled)
			if i < 4 {
				b.mask = "キャラ選択_"+name+"hitcheck.alp"
			}
			buttons = append(buttons, b)
		}
	case cityPicker:
		if s.routePicker.hint {
			// The hint covers the entire map. No district or quick-save
			// command underneath it may receive the dismissal tap.
			return []vrmButton{{key: "pick-close", label: "閉じる", rect: image.Rect(0, 0, 1280, 720), enabled: true}}
		}
		buttons = s.cityButtons()
		if s.routePicker.character >= 0 {
			return buttons
		}
	}
	return s.appendRouteCommands(buttons)
}

// Order of the eight hit masks in Start_Crack.exe at 0x5642d4.
// The first four result IDs are the main cast, then the ten optional
// events assigned to districts by script variables 65 through 74.
var districts = [...]string{"鬼上温泉街", "鬼上麓ケーブル駅", "天野家", "蒼江家", "阿陣塚学園", "通学路", "渡航ゲート", "ウォーターフロント"}
var cityEvents = [...]string{"ハトホル", "アストライア", "アルル", "モルガン", "舞凍", "紅音", "蒼江の絆", "夜叉", "鈴鹿", "鬼上の絆", "サリー", "セイラ", "仙賀の絆", "Trueroute"}

func (s *Session) cityLocation(i int) int {
	v := s.machine.Variables()
	if i < 4 {
		if v.Get(75+int32(i)) >= 0 {
			return 6
		}
		return -1
	}
	return int(v.Get(61+int32(i)))
}

func (s *Session) cityButtons() []vrmButton {
	var buttons []vrmButton
	panel := s.routePicker.character
	if panel < 0 {
		var active [len(districts)]bool
		for i := range cityEvents {
			if place := s.cityLocation(i); place >= 0 && place < len(active) {
				active[place] = true
			}
		}
		for i, name := range districts {
			stem := "MAP画面_"+name+"_"
			b := vrmStates("pick-panel:"+strconv.Itoa(i), name, stem, "off", "target", "click", "lock", active[i])
			b.mask = stem+"hitcheck.alp"
			buttons = append(buttons, b)
		}
		hint := vrmStates("pick-hint", "ヒント", "MAP画面_ヒントボタン_", "off", "target", "click", "", true)
		hint.mask = "MAP画面_ヒントボタン_hitcheck.alp"
		return append(buttons, hint)
	}
	for i, name := range cityEvents {
		if s.cityLocation(i) == panel {
			buttons = append(buttons, vrmStates("pick:"+strconv.Itoa(i), name, "MAP画面_キャラ選択_"+name+"_", "off", "target", "click", "", true))
		}
	}
	return append(buttons, vrmStates("pick-close", "閉じる", "MAP画面_キャラ選択閉じる_", "off", "target", "click", "", true))
}

func (s *Session) drawEditionPicker() {
	if s.edition >= bakuPicker {
		s.drawEarlyPicker()
		return
	}
	n := s.routePicker.character
	switch s.edition {
	case sistersPicker, friendPicker, bunnyPicker:
		s.drawEventPicker()
	case wardPicker:
		s.vrmSprite("キャラ選択_ベース.bmp")
		s.drawPickerCalendar()
	case estatePicker:
		s.vrmSprite("選択画面_ベース.bmp")
		s.drawPickerCalendar()
		if n >= 0 && n < 4 {
			s.vrmSprite("選択画面_下地.alp")
			s.vrmSprite("選択画面_選択分岐_"+[...]string{"小羽久","永久","碧桜","朱夏"}[n]+".alp")
		}
	case cityPicker:
		s.vrmSprite("MAP画面_ベース.bmp")
		s.vrmSprite("MAP画面_日付.alp")
		s.drawPickerCalendar()
		if s.routePicker.hint {
			s.vrmSprite("MAP画面_ヒント画面.alp")
			return
		}
		if n >= 0 && n < len(districts) {
			s.vrmSprite("MAP画面_キャラ選択_"+districts[n]+".alp")
		}
	}
}

func (s *Session) chooseEdition(key string) (core.Step, error) {
	if s.screen != menuEdition || s.machine == nil {
		return s.step, nil
	}
	if s.edition == anePicker && key == "pick-close" {
		s.routePicker.character = -1
		s.menuHover, s.vrmPressed = "", ""
		s.invalidate()
		return s.step, nil
	}
	// Validate keyboard/menu dispatch against the same script flags as touch.
	for _, b := range s.editionButtons() {
		if b.key != key || !b.enabled {
			continue
		}
		if key == "pick-hint" {
			s.routePicker.hint = true
		} else if key == "pick-close" {
			s.routePicker.hint = false
			s.routePicker.character = -1
		} else if len(key) > len("pick-panel:") && key[:len("pick-panel:")] == "pick-panel:" {
			s.routePicker.character, _ = strconv.Atoi(key[len("pick-panel:"):])
		} else if len(key) > len("pick:") && key[:len("pick:")] == "pick:" {
			id, _ := strconv.Atoi(key[len("pick:"):])
			if s.tradingItems() {
				if id == 0 {
					return s.exitTrade()
				}
				s.tradeConfirm()
				return s.step, nil
			}
			if s.edition == anePicker {
				return s.finishRoutePicker(int32(s.routePicker.character), int32(id))
			}
			if s.ritualChoice() {
				// The map checks the cost before opening the encounter. Only
				// commit it here, after a valid decision, never while drawing.
				v := s.machine.Variables()
				// 0x546ba0 has a separate price for each side at each tier.
				cost := 1 + int32(id) + min(2, max(0, v.Get(14)))
				v.Set(41, max(0, v.Get(41)-cost))
			}
			if s.earlyCommand() || s.edition == sistersPicker && s.routePicker.program == programChooser {
				// Topic scripts test the normal choice variable, not prog_result.
				s.machine.Variables().Set(0, int32(id))
			}
			return s.finishRoutePicker(int32(id), s.machine.Variables().Get(13))
		}
		s.menuHover, s.vrmPressed = "", ""
		s.invalidate()
		break
	}
	return s.step, nil
}
