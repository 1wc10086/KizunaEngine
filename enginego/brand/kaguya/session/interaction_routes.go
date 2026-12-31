package session

import (
	"strconv"
	"strings"
)

// 0x55ee24 stores the order on screen. The script stores 詩子 before
// 青葉, so indexing v48 by the visible column would mix their chapters.
var aneRoutes = [...]int32{48, 50, 49, 51, 52}

func (s *Session) aneChapter(i int) (int, bool) {
	if i < 0 || i >= len(aneRoutes) {
		return -1, false
	}
	chapter := int(s.machine.Variables().Get(aneRoutes[i]))
	if chapter < 0 || chapter >= [...]int{12, 12, 12, 8, 1}[i] {
		return -1, false
	}
	// The decision table at 0x55ef08 pairs button IDs 26 and 27 for
	// these chapters only. All other entries use the single YES button.
	return chapter, (i < 2 && chapter == 3) || (i < 3 && chapter == 7)
}

const anePrefix = "キャラクター選択画面_"

func (s *Session) aneButtons() []vrmButton {
	var buttons []vrmButton
	for i, name := range sisterCast {
		chapter, _ := s.aneChapter(i)
		if i == 4 && chapter < 0 {
			continue
		}
		buttons = append(buttons, vrmStates("pick-panel:"+strconv.Itoa(i), name,
			anePrefix+"キャラ選択"+name, "on", "target", "click", "off", chapter >= 0))
	}
	chapter, split := s.aneChapter(s.routePicker.character)
	if chapter < 0 {
		return buttons
	}
	if !split {
		return append(buttons, vrmStates("pick:0", "YES", anePrefix+"YESボタン", "on", "target", "click", "", true))
	}
	for i, label := range []string{"選択肢ボタン1", "選択肢ボタン2"} {
		buttons = append(buttons, vrmStates("pick:"+strconv.Itoa(i), label, anePrefix+label, "on", "target", "click", "", true))
	}
	return buttons
}

func (s *Session) drawAnePicker() {
	i := s.routePicker.character
	chapter, _ := s.aneChapter(i)
	if chapter < 0 {
		i, _ = strconv.Atoi(strings.TrimPrefix(s.menuHover, "pick-panel:"))
		if i < 0 || i >= len(sisterCast) {
			i = 0
		}
	}
	s.vrmSprite(anePrefix+"背景"+sisterCast[i]+".bmp")
	if chapter >= 0 {
		s.vrmSprite(anePrefix+sisterCast[i]+strconv.Itoa(chapter+1)+".alp")
	}
}

var rituals = [...]struct {
	name, left, right string
}{
	{"紅音", "左吸血鬼", "右雪女"},
	{"セイラ", "左暴竜", "右聖竜"},
	{"鈴鹿", "左悪鬼", "右善鬼"},
}

func (s *Session) ritualChoice() bool {
	return s.edition == lovePicker && s.routePicker.program == programChooser
}

func (s *Session) ritualButtons() []vrmButton {
	r := rituals[min(2, max(0, s.machine.Variables().Get(13)))]
	var buttons []vrmButton
	for i, label := range []string{r.left, r.right} {
		b := vrmStates("pick:"+strconv.Itoa(i), label, "儀式画面_"+r.name+"_"+label,
			"_off", "_target", "_click", "", true)
		b.mask = "儀式画面_選択範囲_"+[]string{"左", "右"}[i]+".alp"
		buttons = append(buttons, b)
	}
	return s.appendRouteCommands(buttons)
}

func (s *Session) drawRitual() {
	v := s.machine.Variables()
	r := rituals[min(2, max(0, v.Get(13)))]
	s.vrmSprite("儀式画面_"+r.name+".bmp")
	s.drawMagicGauge()
	s.vrmSprite("儀式画面_魔素消費パターン"+strconv.Itoa(1+int(min(2, max(0, v.Get(14)))))+".alp")
}

// File letters follow scenario order. The affinity counters in Love×Holic
// instead use the order on the status page, where D and E are reversed.
func commandGaugeVar(edition pickerEdition, file string) int32 {
	base := int32(72)
	if edition == lovePicker {
		base = 43
	}
	if len(file) == 0 {
		return base
	}
	switch file[0] {
	case 'D', 'd':
		if edition == lovePicker {
			return base+2
		}
		return base+1
	case 'E', 'e':
		if edition == lovePicker {
			return base+1
		}
		return base+2
	}
	return base
}
