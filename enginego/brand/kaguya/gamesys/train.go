package gamesys

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

type trainPoint struct{ x, y int }
type trainLayout struct {
	anchors [3]trainPoint
	actions [6][]uint16
}

type trainEvent struct {
	actor, stage int
	gauge int32
	finish, gameOver, skill int
	layout [3]int
}

type trainBoard struct {
	group int
	layout *trainLayout
	event trainEvent
	art map[string][]tile
}

// 普通事件完成后保留同一角色的进度。下一段有自己的下限，不能在
// 每次重新进入界面时清空进度，否则限回合的事件永远无法结束。
func (e trainEvent) limits() (int32, int32) {
	if e.actor == 9 {
		return 0, 300
	}
	return int32(e.stage)*200, min(500, int32(e.stage+1)*200)
}

func (e trainEvent) phase(value int32) int {
	start, _ := e.limits()
	phase := min(2, int(max(0, value-start)/100))
	for phase > 0 && e.layout[phase] < 0 {
		phase--
	}
	return phase
}

func (s *Session) trainCaller() (trainEvent, int, bool) {
	for i := len(s.calls)-1; i >= 0; i-- {
		if event, ok := trainEvents[s.calls[i].script]; ok {
			return event, i, true
		}
	}
	return trainEvent{}, -1, false
}

// 同一段 prog.scr 通过 54:1 初次进入，通过 54:101 在命令执行后返回。
// 当前事件、失败续点保留在原生调用栈，局部变量保存计数和剩余回合。
// 不将这一层交给 enterMap，后者会清空调用栈并重新调度整段剧情。
func (s *Session) enterTrainTurn(first, restoring bool) error {
	event, frame, ok := s.trainCaller()
	if !ok {
		return fmt.Errorf("missing event caller for train scene")
	}
	v := s.variables
	start, goal := event.limits()
	if first && !restoring {
		v[129] = v[157+int32(event.actor)]
		if v[129] < 1 {
			v[129] = 7
		}
		v[event.gauge] = max(start, v[event.gauge])
		for j := int32(185); j <= 190; j++ {
			v[j] = 0
		}
	} else if !restoring {
		v[129]--
	}
	if v[event.gauge] >= goal || v[129] <= 0 {
		id := event.gameOver
		if v[event.gauge] >= goal {
			id = event.finish
		}
		caller := s.calls[frame]
		s.calls = s.calls[:frame]
		s.routeMap.train = nil
		if id != 0 {
			if id >= len(s.labels) || s.labels[id].script != caller.script {
				return errNativeData
			}
			caller.offset = s.labels[id].offset
		}
		if err := s.loadScript(caller.script); err != nil {
			return err
		}
		return s.jump(caller.offset)
	}
	phase := event.phase(v[event.gauge])
	idx := event.layout[phase]
	if idx < 0 || idx >= len(trainLayouts) {
		return errNativeData
	}
	board := s.routeMap.train
	if first || board == nil {
		board = &trainBoard{art: make(map[string][]tile)}
	}
	board.layout, board.event = &trainLayouts[idx], event
	board.group = -1
	s.routeMap = routeMap{train: board}
	actor := [...]string{"ari","yur","kan","nao","sin","tuk","say","kao","rin","can"}[event.actor]
	imageNo := 1 + 4*phase
	if event.stage == 2 {
		imageNo = 1
	}
	name := fmt.Sprintf("e_%s%02d_%02d", actor, event.stage+1, imageNo)
	bg, err := s.readPicture(name, "cg_")
	if err != nil {
		return err
	}
	s.mapBackground = menuImage(bg)
	s.finishVoice()
	s.choosingRoute, s.step = true, core.StepAwaitTitle
	return s.buildTrainButtons()
}

func (s *Session) buildTrainButtons() error {
	b := s.routeMap.train
	s.buttonHover, s.buttonPress, s.dirty = "", "", true
	s.mapButtons = nil
	s.routeMap.decor = nil
	var firstErr error
	load := func(name string) []tile {
		if firstErr != nil {
			return nil
		}
		if b.art[name] == nil {
			b.art[name], firstErr = s.atlas("molest/mol_"+name+".ap3")
		}
		return b.art[name]
	}
	button := func(key, art string, x, y int) {
		frames := load("com_"+art)
		if len(frames) > 0 {
			s.mapButtons = append(s.mapButtons, menuButton{key:key, states:positioned(frames,x,y)})
		}
	}
	if b.group < 0 {
		for i, at := range b.layout.anchors {
			if at == (trainPoint{}) {
				at = trainPoint{145+i*250, 410}
			}
			button("turn:group:"+strconv.Itoa(i), "01_"+string(rune('a'+i)), min(550,max(7,at.x-121)), at.y-21)
		}
		button("turn:group:3", "01_d", 278, 488)
	} else {
		row := 0
		if b.group == 3 {
			for i := range 7 {
				if s.variables[4+int32(i)] > 0 {
					button("turn:skill:"+strconv.Itoa(i), "05_"+string(rune('a'+i)), 280, 86+row*48)
					row++
				}
			}
		} else {
			for i, group := range [...]int{0,0,1,1,1,2} {
				if group != b.group || len(b.layout.actions[i]) == 0 {
					continue
				}
				art := [...]string{"02_b","02_a","03_a","03_b","03_c","04_a"}[i]
				button("turn:action:"+strconv.Itoa(i), art, 280, 86+row*48)
				row++
			}
		}
		button("turn:back", "10_a", 280, 86+row*48)
	}
	for _, name := range []string{"rest_top","fl_top","fl_gage_frame"} {
		if frames := load(name); len(frames) != 0 {
			s.routeMap.decor = append(s.routeMap.decor, frames[0])
		}
	}
	digits := func(art string, value int32, right, top, dx int) {
		frames := load(art)
		n := strconv.Itoa(int(max(0, value)))
		for j, digit := range n {
			if i := int(digit-'0'); i < len(frames) {
				t := frames[i]
				t.x, t.y = right-(len(n)-j)*dx, top
				s.routeMap.decor = append(s.routeMap.decor, t)
			}
		}
	}
	digits("rest_number", s.variables[129], 136, 25, 44)
	digits("fl_number", s.variables[b.event.gauge], 778, 29, 47)
	return firstErr
}

func (s *Session) chooseTrainCommand(key string) (core.Step, error) {
	b := s.routeMap.train
	for _, button := range s.mapButtons {
		if key != button.key {
			continue
		}
		kind, val, _ := strings.Cut(strings.TrimPrefix(key,"turn:"),":")
		i, _ := strconv.Atoi(val)
		var id int
		switch kind {
		case "group", "back":
			b.group = i
			if kind == "back" {
				b.group = -1
			}
			return s.step, s.buildTrainButtons()
		case "action":
			ids := b.layout.actions[i]
			counter := int32(185+i)
			n := min(len(ids)-1, int(max(0, s.variables[counter])))
			id = int(ids[n])
			s.variables[counter] = int32(n+1)
		case "skill":
			id = b.event.skill+i
		default:
			return s.step, nil
		}
		if id < 0 || id >= len(s.labels) {
			return s.fail(errNativeData)
		}
		target := s.labels[id]
		if err := s.loadScript(target.script); err != nil {
			return s.fail(err)
		}
		if err := s.jump(target.offset); err != nil {
			return s.fail(err)
		}
		s.variables[40], s.variables[200] = 0, 0
		s.choosingRoute, s.dirty, s.step = false, true, core.StepContinue
		s.buttonHover, s.buttonPress = "", ""
		return s.Run(4096)
	}
	return s.step, nil
}
