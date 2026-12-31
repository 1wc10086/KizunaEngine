package gamesys

import (
	"fmt"
	"strings"
)

// 旧版的 54:0 按作品创建不同的 Scene。日历和好感度的推进仍由
// 当前剧本及其下一段负责，返回地图时重新读取变量，不能复用上次的目标。
func (s *Session) legacyMapScene(flags uint16) bool {
	switch s.progress.product {
	case "old-mini":
		return flags == 1
	case "old-ward":
		return flags == 0 || flags == 0x100 && s.variables[37] == 1 && s.scriptName == "prog.scr" && s.pc == 12+0x60
	case "old-splash","old-kiriya","old-train":
		return flags == 0
	}
	return false
}

func (s *Session) prepareLegacyMap() error {
	var stem string
	var board routeMap
	var buttons []menuButton
	var err error
	add := func(key, art, chapter string, x, y int) {
		if err != nil || chapter == "" || !s.archives["scr"].Has(chapter) {
			return
		}
		var frames []tile
		frames, err = s.atlas(art+".ap3")
		if err != nil {
			err = fmt.Errorf("map %s: %w", art, err)
			return
		}
		if x >= 0 {
			frames = positioned(frames, x, y)
		}
		key = "map:"+key
		board.routes = append(board.routes, routeChoice{key: key, sequence: -1, chapters: []string{chapter}})
		buttons = append(buttons, menuButton{key:key, states:frames})
	}
	switch s.progress.product {
	case "old-mini":
		stem = "map/map_bg"
		for i, name := range []string{"yurina", "mai", "reika"} {
			n := int(s.variables[int32(i+9)])
			if n < 0 || n >= 5 {
				continue
			}
			chapter := []string{"由梨奈ｍａｐ"+string(rune('①'+n)), "舞　ｍａｐ"+string(rune('１'+n)), fmt.Sprintf("reika_map%02d0", n+1)}[i]
			add(name, "map/map_chara_"+name, chapter+".scr", []int{104,638,808}[i], []int{68,479,324}[i])
		}
	case "old-splash":
		stem = "select/ch_bg"
		for _, name := range []string{"nanami", "minamo", "rin"} {
			add(name, "select/ch_"+name, "check.scr", -1, 0)
		}
	case "old-ward":
		phase := int(s.variables[37])
		if phase < 0 || phase > 1 {
			return errNativeData
		}
		stem = fmt.Sprintf("map/map_bg_%02d", phase+1)
		for i, name := range []string{"紗良","レイナ","百合花","あずみ","輪廻"} {
			seq := int(s.variables[int32(8+i)])
			if seq < 0 || seq >= 16 || seq%2 != phase {
				continue
			}
			prefix := []string{"■02_調査イベント","■03_特別診察"}[phase]
			add(name, fmt.Sprintf("map/map_chara_%02d",i+1), fmt.Sprintf("%s%s%02d.scr",prefix,name,seq/2+1), -1,0)
		}
		add("skip", "map/map_skip", "ターン制御.scr", -1,0)
	case "old-train":
		stem, err = s.trainCalendar(&board)
		if err != nil {
			return err
		}
		for i, actor := range trainActors {
			name := actor.name
			seq := int(s.variables[actor.seq]) + 1
			// sel.scr 在日末自动 CALL 这些事件。直接从地图启动会丢失返回地址。
			if s.variables[actor.available] == 0 || s.variables[actor.ready] != 0 ||
				seq == 2 && i != 8 || i == 4 && seq == 4 || i == 8 && (seq == 1 || seq == 3) {
				continue
			}
			if i == 1 && (seq == 13 || seq == 14) {
				seq = 27-seq
			}
			prefix := fmt.Sprintf("ev%02d_%s_%02d",i+1,name,seq)
			for _, suffix := range []string{"","_m","_c","_h","_ex"} {
				file := prefix+suffix+".scr"
				if s.archives["scr"].Has(file) {
					add(name, fmt.Sprintf("map/map_icon_chara_%02d",i+1), file, 94+i%3*228, 97+i/3*140)
					break
				}
			}
		}
		add("skip", "map/map_skip", s.trainMapAfterEvent(), -1, 0)
	case "old-kiriya":
		day, hour := int(s.variables[19]), int(s.variables[20])
		stem = fmt.Sprintf("map_bg_%02d", map[int]int{9:1,15:2,21:3,0:4}[hour])
		if !s.archives["parts"].Has(stem+".prs") {
			stem = "map_bg"
		}
		for i, code := range []string{"nad", "ai", "kur", "smr", "sum", "aya", "ryo", "lyu", "bot", "nez", "oth"} {
			target := s.kiriyaEvent(day, hour, code)
			art := "map_chara_sel_" + code
			if code == "ai" {
				art = "map_chara_sel_aix"
			}
			if day >= 8 {
				// 个人路线改用另一组事件，同一时段最多三个候选点。
				i = len(buttons)
			}
			add(code, art, target, 78+i%3*236, 76+i/3*155)
		}
	}
	if err != nil {
		return err
	}
	if len(buttons) == 0 {
		return fmt.Errorf("no available events in %s", stem)
	}
	bg, err := s.atlas(stem+".ap3")
	if err != nil {
		return fmt.Errorf("map %s: %w", stem, err)
	}
	sys, err := s.atlas("adv/sys_button.ap3")
	if err != nil {
		return err
	}
	buttons = append(buttons, menuButton{key:"map:system", states:sys})
	s.routeMap, s.mapBackground, s.mapButtons = board, bg[0], buttons
	return nil
}

// 每天公共段的编号并不固定。按 SCR 末尾设置的 MAP_DATE、MAP_TIME
// 和跳转目标建立对应关系，避免每次进入地图都读取和解析整个剧本包。
// 同一天同一人的第二次事件也有独立的入口。
var kiriyaSchedule = map[[2]int][]string{
	{1, 9}:  {"kur01", "smr01", "sum01", "aya01"},
	{1, 15}: {"ai01", "nad01", "ryo01"},
	{1, 21}: {"kur02", "lyu01"},
	{2, 9}:  {"aya01", "kur01", "sum01"},
	{2, 15}: {"ai01", "nad01", "smr01"},
	{2, 21}: {"lyu01", "ryo01"},
	{3, 9}:  {"aya01"},
	{3, 15}: {"ai01", "lyu01", "nad01", "ryo01", "smr01"},
	{3, 21}: {"kur01", "lyu02", "nad02", "sum01"},
	{4, 15}: {"ai01", "aya01", "bot01", "kur01", "ryo01", "smr01"},
	{4, 21}: {"bot02", "lyu01", "nad01", "smr02"},
	{5, 9}:  {"kur01", "ryo01", "sum01"},
	{5, 15}: {"aya01", "kur02", "nad01", "ryo02", "smr01"},
	{5, 21}: {"ai01", "bot01", "lyu01"},
	{6, 15}: {"ai01", "kur01", "sum01"},
	{6, 21}: {"bot01", "lyu01", "smr01"},
	{7, 15}: {"ai01", "bot01", "kur01", "smr01"},
	{7, 21}: {"aya01", "sum01"},
}

func (s *Session) visitedScenario(stem string) bool {
	for _, flag := range s.scenarios {
		if strings.EqualFold(flag.name, stem) {
			return flag.value != 0
		}
	}
	return false
}

func (s *Session) kiriyaEvent(day, hour int, code string) string {
	if day >= 8 {
		return s.kiriyaRouteEvent(day, hour, code)
	}
	if hour == 0 {
		stem := fmt.Sprintf("st%04dyo_%s", day, code)
		if day == 1 && s.visitedScenario(stem) {
			return ""
		}
		return stem + ".scr"
	}
	for _, event := range kiriyaSchedule[[2]int{day, hour}] {
		if event[:len(event)-2] == code {
			return fmt.Sprintf("st%04d_%s.scr", day, event)
		}
	}
	return ""
}

// 第八天以后，事件文件的前两位表示出场人物，末尾编号才对应当前
// 路线。用原档里的 in_flg_* 定位路线，读档后无需依赖上次调用栈。
func (s *Session) kiriyaRouteEvent(day, hour int, code string) string {
	route := 0
	for i, flag := range [...]int32{98, 100, 101, 102} {
		if s.variables[flag] != 0 {
			route = i+1
			break
		}
	}
	if day == 8 && hour == 15 && route != 0 {
		for i, actor := range [...]string{"nad", "ai", "kur", "smr"} {
			if code == actor && i+1 != route {
				number := route+1
				if route > i+1 {
					number--
				}
				return fmt.Sprintf("st%02d08_%s%02d.scr", i+1, actor, number)
			}
		}
	}
	if route == 3 && day >= 8 && day <= 11 && (hour == 15 || hour == 18) {
		if day == 8 && hour != 18 {
			return ""
		}
		scene := 2
		if day == 8 {
			scene = 5
		}
		if code == "kur" || code == "nez" {
			variant := 1
			if code == "nez" {
				variant = 2
			}
			return fmt.Sprintf("st03%02d_kur%02d_%02d.scr", day, scene, variant)
		}
	}
	if route == 2 && day >= 10 && day <= 12 && (hour == 9 || hour == 15) {
		event := (day-10)*2 + 1
		if hour == 15 {
			event++
		}
		if code == "ai" || code == "oth" {
			if code == "oth" {
				code = "cho"
			}
			return fmt.Sprintf("st02_map_%s_%02d.scr", code, event)
		}
	}
	if day == 9 && s.variables[105] != 0 {
		if hour == 15 && code == "ryo" {
			return "st0609_aya02.scr"
		}
		if hour == 21 && code == "sum" {
			return "st0609_aya04.scr"
		}
	}
	return ""
}
