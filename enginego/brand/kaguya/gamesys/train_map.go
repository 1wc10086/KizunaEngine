package gamesys

import (
	"fmt"
	"slices"

	"kizuna/enginego/core"
)

// 顺序与原版 MAP_TIME 表、四张底图和 map_time 帧表一致。
var trainHours = [...]int32{12, 17, 20, 23}

func (s *Session) advanceTrainClock() {
	next := (slices.Index(trainHours[:], s.variables[19]) + 1) % len(trainHours)
	if next == 0 {
		s.variables[18]++
	}
	s.variables[19] = trainHours[next]
}

// 序章在 3 日 23 时结束，首个可操作时段是 4 日中午。只有脚本重新
// 调用 CALL_MAP 才消耗时段，读档和菜单预览直接按保存值绘制。
func (s *Session) enterTrainMap() error {
	if s.variables[207] == 0 {
		s.advanceTrainClock()
		if s.variables[18] > 23 {
			return s.loadScript("overwrite.scr")
		}
		sound := "マップ時間帯移動（クラクション）"
		if s.variables[19] >= 20 {
			sound = "マップ時間帯移動（電車走行音）"
		}
		s.playSound("wav", sound, 1, 0x11fe)
	}
	return s.enterMap()
}

func (s *Session) trainCalendar(board *routeMap) (string, error) {
	day := int(s.variables[18])
	phase := slices.Index(trainHours[:], s.variables[19])
	if phase < 0 || day < 4 || day > 23 {
		return "", fmt.Errorf("invalid train calendar: day %d, hour %d", day, s.variables[19])
	}
	for i, name := range [...]string{"date_201012", "date", "time"} {
		frames, err := s.atlas("map/map_" + name + ".ap3")
		if err != nil {
			return "", err
		}
		index := [...]int{0, day - 4, phase}[i]
		if index >= len(frames) {
			return "", errNativeData
		}
		board.decor = append(board.decor, frames[index])
	}
	return fmt.Sprintf("map/map_bg_%02d", phase+1), nil
}

// select_* 与 flag_*_go 是两组不同的变量。前者由事件末尾写入，
// 决定夜间路线选择是否可用，后者只控制地图上的人物是否已登场。
// label.tbl 中每人的 *_last 和 *_only 连续排列，共用同一个 SCR。
var trainActors = [...]struct {
	name string
	seq, available, ready int32
	last int
}{
	{"ari", 13, 104, 32, 25},
	{"yur", 14, 178, 54, 98},
	{"kan", 15, 179, 65, 164},
	{"nao", 16, 180, 73, 225},
	{"sin", 17, 181, 83, 291},
	{"tuk", 87, 36, 94, 350},
	{"say", 96, 31, 33, 427},
	{"kao", 109, 35, 115, 490},
	{"rin", 119, 37, 124, 549},
}

type trainEnding struct {
	actor, branch int
	portraits [len(trainActors)][]tile
	prompts []tile
}

func (s *Session) enterTrainEnding() error {
	bg, err := s.atlas("select/route_bg.ap3")
	if err != nil {
		return err
	}
	view := &trainEnding{actor: -1}
	m := routeMap{ending: view}
	var buttons []menuButton
	for i, a := range trainActors {
		frames, err := s.atlas(fmt.Sprintf("cg_event/menu_chara_sel_%02d.ap3", i+1))
		if err != nil {
			return err
		}
		if len(frames) < 4 {
			return errNativeData
		}
		if s.variables[a.ready] == 0 {
			m.decor = append(m.decor, frames[3])
			continue
		}
		if view.actor < 0 {
			view.actor = i
		}
		view.portraits[i] = frames
		buttons = append(buttons, menuButton{key: "ending:"+a.name, states: frames[:3]})
	}
	if view.actor < 0 {
		return errNativeData
	}
	view.prompts, err = s.atlas("select/route_checkwindow.ap3")
	if err != nil {
		return err
	}
	if len(view.prompts) < 2 {
		return errNativeData
	}
	for i, path := range [...]string{"select/route_frame_01", "select/route_frame_02", "system/menu_back", "save_load/menu_checkwindow_yes", "save_load/menu_checkwindow_no"} {
		frames, err := s.atlas(path+".ap3")
		if err != nil {
			return err
		}
		key := [...]string{"last", "only", "back", "yes", "no"}[i]
		b := menuButton{key: "ending:"+key, states: frames}
		if i < 3 {
			buttons = append(buttons, b)
		} else {
			m.answers = append(m.answers, b)
		}
	}
	s.routeMap, s.mapBackground, s.mapButtons = m, bg[0], buttons
	s.chooseEndingActor(view.actor)
	s.finishVoice()
	s.stopBGM()
	s.calls = nil
	s.buttonHover, s.buttonPress = "", ""
	s.choosingRoute, s.dirty, s.step = true, true, core.StepAwaitTitle
	return nil
}

func (s *Session) chooseEndingActor(actor int) {
	v := s.routeMap.ending
	v.actor = actor
	for i := range s.mapButtons {
		b := &s.mapButtons[i]
		for j, frames := range v.portraits {
			if len(frames) != 0 && b.key == "ending:"+trainActors[j].name {
				b.states = frames[:3]
				if j == actor {
					b.states = frames[2:3]
				}
				break
			}
		}
	}
}

func (s *Session) chooseTrainEnding(key string) (core.Step, error) {
	m := &s.routeMap
	v := m.ending
	s.buttonHover, s.buttonPress, s.dirty = "", "", true
	var label int
	if m.confirming {
		switch key {
		case "ending:no":
			m.confirming = false
			return s.step, nil
		case "ending:yes":
			label = trainActors[v.actor].last + v.branch
			s.playSound("wav", [...]string{"最終痴漢電車ルート選択時", "独占ルート選択時"}[v.branch], 1, 0x11fe)
		default:
			return s.step, nil
		}
	} else {
		switch key {
		case "ending:back":
			// sel:SELECT 重新询问是否选择路线，保留分支继续当晚的事件。
			label = 843
		case "ending:last", "ending:only":
			v.branch = 0
			if key == "ending:only" {
				v.branch = 1
			}
			m.confirming, m.prompt = true, v.prompts[v.branch]
			return s.step, nil
		default:
			for i, a := range trainActors {
				if key == "ending:"+a.name && len(v.portraits[i]) != 0 {
					s.chooseEndingActor(i)
					break
				}
			}
			return s.step, nil
		}
	}
	if label >= len(s.labels) {
		return s.fail(fmt.Errorf("invalid train ending label %d", label))
	}
	target := s.labels[label]
	if err := s.loadScript(target.script); err != nil {
		return s.fail(err)
	}
	if err := s.jump(target.offset); err != nil {
		return s.fail(err)
	}
	s.choosingRoute, m.confirming, s.step = false, false, core.StepContinue
	return s.Run(4096)
}

func (s *Session) trainMapAfterEvent() string {
	if s.variables[19] == 23 {
		return "sel.scr"
	}
	return "prog.scr"
}
