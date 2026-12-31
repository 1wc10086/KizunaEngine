package session

import (
	"fmt"
	"image"
	"strconv"
	"time"
)

const (
	dietScreen   = "ダイエットゲーム画面"
	springScreen = "温泉旅行キャラ選択画面_"
)

var routeCharacters = [...]string{"心菜", "雪愛", "ブリュエット", "夏代子", "ハーレム"}
var trainingNames = [...]string{"ソフトトレーニング", "ノーマルトレーニング", "ハードトレーニング"}
var dietEvents = [...]string{"通常イベント", "Hイベント", "レベルアップイベント"}
var springEvents = [...]string{"通常イベント", "Hイベント", "個人ルート"}

func (s *Session) routeButtons() []vrmButton {
	vars := s.machine.Variables()
	if s.screen == menuSpring {
		buttons := make([]vrmButton, 0, 12)
		for i, name := range routeCharacters {
			stem := springScreen + name
			button := vrmStates("route-spring:"+strconv.Itoa(i), name, stem, "_on", "_target", "_click", "_lock",
				vars.Get(eventTypeVar+int32(i)) >= 0)
			button.rect = image.Rect(215+i*204, 0, 411+i*204, 689)
			buttons = append(buttons, button)
		}
		buttons = append(buttons, vrmStates("route-spring:5", "SKIP", springScreen+"SKIPボタン", "_on", "_target", "_click", "", true))
		return s.appendRouteCommands(buttons)
	}

	picker := s.routePicker
	if !picker.result.start.IsZero() {
		return []vrmButton{{key: "route-result", label: "続ける", enabled: true, rect: image.Rect(0, 0, 1280, 720)}}
	}
	buttons := make([]vrmButton, 0, 14)
	for i, name := range routeCharacters[:3] {
		base := "_off"
		if i == picker.character {
			base = "_on"
		}
		button := vrmStates("route-person:"+strconv.Itoa(i), name, dietScreen+name, base, "_target", "_click", "", true)
		button.rect = image.Rect(687+i*160, 0, 840+i*160, 690)
		buttons = append(buttons, button)
	}
	base := dietStats(picker.character)
	stress := vars.Get(base + 1)
	level := vars.Get(base + 2)
	for i, name := range trainingNames {
		// The original disables normal and hard at maximum stress. Soft
		// remains available even when the current character has no event.
		enabled := level >= 0 && level < 3 && (i == 0 || stress < 4)
		buttons = append(buttons, vrmStates("route-train:"+strconv.Itoa(i), name, dietScreen+name,
			"_on", "_target", "_click", "_lock", enabled))
	}
	event := vars.Get(eventTypeVar + int32(picker.character))
	buttons = append(buttons,
		vrmStates("route-special", "特殊メニュー", dietScreen+"特殊メニュー", "_on", "_target", "_click", "_lock", stress >= 4 && event >= 0 && event < 3),
		vrmStates("route-depart", "旅行出発", dietScreen+"旅行出発ボタン", "_on", "_target", "_click", "_lock", s.routeCanDepart()),
	)
	return s.appendRouteCommands(buttons)
}

func (s *Session) appendRouteCommands(buttons []vrmButton) []vrmButton {
	for _, button := range s.originalDialogueButtons() {
		switch button.key {
		case "quick-load", "quick-save", "load", "save", "status", "title":
			buttons = append(buttons, button)
		}
	}
	return buttons
}

func (s *Session) drawRouteScreen(now time.Time) {
	picker := s.routePicker
	vars := s.machine.Variables()
	if s.screen == menuSpring {
		s.vrmSprite(springScreen + "ベース.bmp")
		s.drawRouteDate("温泉旅行キャラ選択画面", springScreen)
		return
	}
	name := routeCharacters[picker.character]
	s.vrmSprite(dietScreen + "_" + name + "ベース.bmp")
	s.drawRouteDate(dietScreen, dietScreen)
	base := dietStats(picker.character)
	weight, stress := vars.Get(base), vars.Get(base+1)
	result := picker.result
	if !result.start.IsZero() {
		// Keep the live variables unchanged while the displayed values count
		// down. A save made during this interval still resumes at the chooser.
		loss, addedStress := result.counts(now)
		weight -= loss
		stress += addedStress
		if now.Before(s.waitUntil) {
			s.scheduleAnimation(now.Add(tickTime(2)))
		}
	}
	s.drawRouteWeight(weight, 532, 581, 134)
	if stress > 0 {
		s.vrmSprite(fmt.Sprintf("%sストレス_%d.alp", dietScreen, min(4, stress)))
	}
	level := min(2, max(0, vars.Get(base+2))) + 1
	s.vrmSprite(fmt.Sprintf("%sトレーニングレベル_%d.alp", dietScreen, level))
	if remaining := vars.Get(base + 3); remaining > 0 {
		s.vrmSprite(dietScreen + "_トレーニングレベル回数.alp")
		s.vrmSprite(fmt.Sprintf("%sレベルアップ回数_%d.alp", dietScreen, min(2, remaining)))
	}
	for _, training := range trainingNames {
		s.vrmSprite(fmt.Sprintf("%s%s_%sLV%d.alp", dietScreen, name, training, level))
	}
	if !result.start.IsZero() {
		s.vrmSprite(dietScreen + name + "_on.alp")
		s.vrmSprite(dietScreen + "トレーニング効果表示.alp")
	}
}

// Character illustrations already include their painted panels. These small
// event sprites sit above the selected art, so hover and press keep the badge.
func (s *Session) drawRouteBadges() {
	if s.screen == menuEdition {
		s.drawEditionBadges()
		return
	}
	if s.screen != menuDiet && s.screen != menuSpring {
		return
	}
	vars := s.machine.Variables()
	switch s.screen {
	case menuDiet:
		i := s.routePicker.character
		base := dietStats(i)
		event := vars.Get(eventTypeVar + int32(i))
		if s.routePicker.result.start.IsZero() && vars.Get(base+1) >= 4 &&
			event >= 0 && event < int32(len(dietEvents)) {
			s.vrmAt(dietScreen+"イベントシンボル_"+dietEvents[event]+".alp", 484, 490)
		}
		if vars.Get(routeStateVar+int32(i)) == 100 && vars.Get(base) == 0 &&
			(vars.Get(base+4) >= 50 || vars.Get(base+5) >= 50) {
			s.vrmSprite(dietScreen + "_追加シンボル.alp")
		}
	case menuSpring:
		origins := [...]image.Point{image.Pt(352, 433), image.Pt(557, 433), image.Pt(760, 355), image.Pt(962, 419), image.Pt(1168, 434)}
		for i, at := range origins {
			event := vars.Get(eventTypeVar + int32(i))
			if event >= 0 && event < int32(len(springEvents)) {
				label := springEvents[event]
				if i == 4 && event == 1 {
					label = "ハーレムルート"
				}
				s.vrmAt("温泉旅行キャラ選択画面イベントシンボル_"+label+".alp", at.X, at.Y)
			}
		}
	}
}

func (s *Session) drawRouteDate(numberStem, timeStem string) {
	vars := s.machine.Variables()
	digit := func(num int32, x int) {
		s.vrmAt(fmt.Sprintf("%s日付_数字%d.alp", numberStem, num), x, 27)
	}
	month, date := vars.Get(42), vars.Get(43)
	digit(max(0, month)%10, 11)
	if date >= 10 {
		digit(date/10%10, 55)
	}
	digit(max(0, date)%10, 79)
	period := "昼"
	if vars.Get(45) == 1 {
		period = "夜"
	}
	s.vrmSprite(timeStem + "時間帯_" + period + ".alp")
}

func (s *Session) drawRouteWeight(weight int32, tens, ones, y int) {
	if weight < 0 {
		s.vrmSprite("体重_数字－.alp")
		weight = -weight
	}
	s.vrmAt(fmt.Sprintf("体重_数字%d.alp", weight/10%10), tens, y)
	s.vrmAt(fmt.Sprintf("体重_数字%d.alp", weight%10), ones, y)
}

func (s *Session) drawRouteStat(now time.Time) {
	if s.routeStat.gainCount > 0 {
		s.drawWardCounter(now)
		return
	}
	effect := s.routeStat
	steps := effect.count(now)
	shown := effect.from + steps
	if effect.to < effect.from {
		shown = effect.from - steps
	}
	// Coordinates are the original count dialog's digit origins at
	// 0x60967c and 0x6096ec. Both panels use their own numeric sprites.
	digit := func(value int32, x int) {
		s.vrmAt(fmt.Sprintf("特別メニュー効果_%d.alp", value), x, 349)
	}
	if effect.showingLevel(now) {
		s.vrmSprite("特別メニュー効果_トレーニングLVアップ.alp")
	} else if effect.kind == 2 {
		s.vrmSprite("特別メニュー効果_ベース.alp")
		s.vrmSprite("特別メニュー効果_ダイエット効果発生.alp")
		if shown != 0 {
			s.vrmSprite("特別メニュー効果_－.alp")
		}
		digit(shown/10%10, 770)
		digit(shown%10, 816)
	} else {
		label := "親密度"
		if effect.kind == 1 {
			label = "依存度"
		}
		s.vrmSprite("特別メニュー効果_ベース.alp")
		s.vrmAt("特別メニュー効果_"+label+".alp", 592, 298)
		shown = max(0, shown)
		digit(shown%10, 623)
		if shown >= 10 {
			digit(shown/10%10, 587)
		}
		if shown >= 100 {
			digit(shown/100%10, 551)
		}
	}
	next := now.Add(33 * time.Millisecond)
	if effect.end.Before(next) {
		next = effect.end
	}
	s.scheduleAnimation(next)
}
