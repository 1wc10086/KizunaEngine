package session

import (
	"image"
	"strconv"
	"time"
)

// Program 2 numbers the districts in table order. The first four results
// are reserved for character events, so exploration returns 4 + district.
var sisterDistricts = [...]string{
	"レストラン", "ノービリスアクィラ", "アーユス・ラクシュミー", "コンビニ",
	"長岡家", "雨宮歯科医院", "駅前", "雨宮家", "初月駅", "楠国家", "高鷲家", "初月学園",
}

var sisterAnchors = [...]image.Point{
	{15, 84}, {156, 273}, {18, 464}, {373, 110}, {498, 299}, {576, 488},
	{689, 12}, {728, 203}, {830, 492}, {1035, 12}, {1020, 203}, {1053, 382},
}

var friendEvents = [...]string{"瑛巳", "史乃亜", "莉愛", "由依子", "ハーレム", "その他"}
// Button IDs and gallery tabs are in a different order from route
// counters. The same permutation applies to locations and status.
var friendCounter = [...]int{0, 2, 1, 3, 4, 5}
// Bunny uses visual order for result IDs, counters and course portraits.
// Only the gallery and sound configuration put 伽奈 second.
var bunnyStatusCounter = [...]int{0, 3, 1, 2}

// Start.exe 0x55cf18. Script variables 62–67 index this table directly.
var friendBackgrounds = [...]string{
	"ＢＧ日野家外観昼", "ＢＧ日野家外観夜", "ＢＧ日野家リビング夜",
	"ＢＧ日野家お風呂場夜", "ＢＧ翔太の部屋昼", "ＢＧ翔太の部屋夜",
	"ＢＧ瑛巳の部屋昼", "ＢＧ瑛巳の部屋夜", "ＢＧ梨木家リビング昼",
	"ＢＧ梨木家リビング夜", "ＢＧ莉愛の部屋夜", "ＢＧ有馬家リビング昼",
	"ＢＧ史乃亜の部屋夜", "ＢＧ穂之上学園正門昼", "ＢＧ穂之上学園正門夕",
	"ＢＧ穂之上学園正門夜", "ＢＧ穂之上学園正門雨", "ＢＧ穂之上学園教室昼",
	"ＢＧ穂之上学園廊下昼", "ＢＧ穂之上学園廊下夜", "ＢＧ穂之上学園文芸部室昼",
	"ＢＧ穂之上学園文芸部室夜", "ＢＧ穂之上学園文芸部室雨", "ＢＧ穂之上学園音楽室昼",
	"ＢＧ穂之上学園音楽室夜", "ＢＧ穂之上学園保健室昼", "ＢＧ穂之上駅前昼",
	"ＢＧ穂之上駅前夜",
}

var bunnyEvents = [...]string{"凛子", "清子", "紬貴", "伽奈", "ハーレム"}

func (s *Session) eventButtons() []vrmButton {
	v := s.machine.Variables()
	n := s.routePicker.character
	var buttons []vrmButton
	switch s.edition {
	case sistersPicker:
		if s.routePicker.program == programChooser {
			for i, label := range []string{"雑談", "エッチな話", "趣味話"} {
				stem := "AVG選択画面_"+label+"_"
				b := vrmStates("pick:"+strconv.Itoa(i), label, stem, "off", "target", "click", "", true)
				b.mask = stem+"hitcheck.alp"
				buttons = append(buttons, b)
			}
			return buttons
		}
		// The idle state is baked into the background. Use the target
		// silhouette for both bounds and hit testing, never as idle art.
		add := func(key, label string, enabled bool) {
			b := vrmStates(key, label, "MAP画面_"+label+"_", "target", "target", "click", "lock", enabled)
			b.backdrop, b.mask = true, b.base
			buttons = append(buttons, b)
		}
		if n >= 0 {
			for i, label := range []string{"佳伽", "伊鞠", "璃燈", "ハーレム"} {
				location := [...]int32{62, 63, 64, 79}[i]
				add("pick:"+strconv.Itoa(i), label, int(v.Get(location)) == n)
			}
			add("pick:"+strconv.Itoa(4+n), "探索", true)
			add("pick-close", "戻る", true)
			return buttons
		}
		for i, label := range sisterDistricts {
			add("pick-panel:"+strconv.Itoa(i), label, true)
		}
	case friendPicker:
		for i, label := range friendEvents {
			enabled := i == 5 || v.Get(int32(68+friendCounter[i])) >= 0
			stem := "キャラクター選択_選択バー"+label+"_"
			b := vrmStates("pick-panel:"+strconv.Itoa(i), label, stem, "off", "target", "click", "lock", enabled)
			if i == n {
				b.base = stem+"on.alp"
			}
			buttons = append(buttons, b)
			if i == n && enabled {
				buttons = append(buttons, vrmStates("pick:"+strconv.Itoa(i), label, "キャラクター選択_"+label+"イベント選択_", "off", "target", "click", "lock", true))
			}
		}
	case bunnyPicker:
		stem, names := "キャラクター選択_", bunnyEvents[:]
		course := v.Get(13) == 2
		if course {
			stem, names = "個人ルート選択_", []string{"7日間コース", "７つのお願いコース", "ゴールドバッジコース"}
		}
		if n >= 0 && n < len(names) {
			return []vrmButton{
				vrmStates("pick:"+strconv.Itoa(n), "はい", stem+"選択肢_はい", "off", "target", "click", "", true),
				vrmStates("pick-close", "いいえ", stem+"選択肢_いいえ", "off", "target", "click", "", true),
			}
		}
		for i, label := range names {
			buttons = append(buttons, vrmStates("pick-panel:"+strconv.Itoa(i), label, stem+label, "off", "target", "click", "lock", course || v.Get(int32(55+i)) > 0))
		}
	}
	return s.appendRouteCommands(buttons)
}

func (s *Session) drawEventPicker() {
	v := s.machine.Variables()
	n := s.routePicker.character
	period := "昼"
	if v.Get(30) == 2 {
		period = "夜"
	}
	switch s.edition {
	case sistersPicker:
		if s.routePicker.program == programChooser {
			s.renderStory(time.Now(), false)
			s.vrmSprite("AVG選択画面_文字.alp")
			return
		}
		s.vrmSprite("MAP画面_べース_"+period+".bmp")
		s.drawPickerCalendar()
		cast := s.galleryCast()
		var used [len(sisterDistricts)]int
		for i := 0; i < 3; i++ {
			room := int(v.Get(int32(62+i)))
			if room >= 0 && room < len(used) {
				at := sisterAnchors[room]
				s.vrmAt("MAP画面_シンボルマーク_"+cast[i]+".alp", at.X+75*used[room], at.Y)
				used[room]++
			}
		}
		if v.Get(79) >= 0 {
			s.vrmSprite("MAP画面_シンボルマーク_ハーレム.alp")
		}
		if n >= 0 {
			s.vrmSprite("MAP画面_キャラ選択.alp")
		}
	case friendPicker:
		room := 0
		if n >= 0 && n < len(friendCounter) {
			room = friendCounter[n]
		}
		index := v.Get(int32(62+room))
		if index >= 0 && int(index) < len(friendBackgrounds) {
			item := s.res.load("bgd:"+friendBackgrounds[index]+".bmp")
			if item != nil {
				drawAsset(s.frame, item.image, 0, 0, 0, nil)
			}
		} else {
			s.drawScene(s.frame, time.Now())
		}
		s.vrmSprite("キャラクター選択_下地.alp")
		if n >= 0 && n < len(friendEvents)-1 {
			s.vrmSprite("キャラクター選択_"+friendEvents[n]+"ベース.alp")
		}
		s.vrmSprite("キャラクター選択_ベース.alp")
		s.vrmSprite("キャラクター選択_"+period+".alp")
		s.drawPickerCalendar()
	case bunnyPicker:
		stem := "キャラクター選択_"
		if v.Get(13) == 2 {
			stem = "個人ルート選択_"
		}
		s.vrmSprite(stem+"ベース.bmp")
		if v.Get(13) != 2 {
			s.drawPickerCalendar()
		}
		if i := v.Get(14); v.Get(13) == 2 && i >= 0 && i < 4 {
			s.vrmSprite(stem+bunnyEvents[i]+".alp")
		}
		if n >= 0 {
			// The confirmation owns all hits. Keep the underlying event
			// buttons visible until the player commits or cancels.
			s.routePicker.character = -1
			for _, b := range s.eventButtons() {
				s.drawVRMButton(b)
			}
			s.drawEditionBadges()
			s.routePicker.character = n
			s.vrmSprite("キャラクター選択_下地.alp")
			s.vrmSprite(stem+"選択肢枠.alp")
		}
	}
}
