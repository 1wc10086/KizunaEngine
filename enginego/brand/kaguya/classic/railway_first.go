package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// 初代用两个独立的矩阵决定事件是否出现以及它出现在哪个车站。
// R12/R13 由 day_chk、my_roomn 等脚本维护，地图不改动日历。
type firstRail struct {
	open         [6][6][3]bool
	stops        [3][6][8]bool
	scripts      [6][6]string
	points       [14][2]int
	results      [6][3][3]string
	scenes       [6][3]string
	sceneSets    [6][3][15]string
	actions      [6][3][5][6]string
	specials     [6][33]string
	restrictions [6][3]uint32
	patterns     [6][9][6]int
	tracks       [10][][3]int
}

func (p program) firstRailTables() *storyTables {
	q := &firstRail{}
	t := &storyTables{first: q, rects: make(map[int][]mapSprite)}
	read := func(a uint32) uint32 {
		b := p.at(a)
		if len(b) < 4 {
			return 0
		}
		return le.Uint32(b)
	}
	for j := range q.points {
		a := 0x4a0230 + uint32(j*12)
		if read(a) != uint32(377+j) {
			return nil
		}
		q.points[j] = [2]int{int(read(a + 4)), int(read(a + 8))}
	}
	for i := range q.open {
		for stage := range 6 {
			base := uint32(i*6 + stage)
			q.scripts[i][stage] = p.name(0x4a0170 + 4*base)
			for phase := range 3 {
				q.open[i][stage][phase] = read(0x49fc78+4*(base*3+uint32(phase))) != 0
			}
		}
		for phase := range 3 {
			for j := range 8 {
				q.stops[phase][i][j] = read(0x49fe70+4*uint32((phase*8+i)*8+j)) != 0
			}
		}
		endings := read(0x499adc + uint32(i*4))
		lines := read(0x499730 + uint32(i*4))
		pattern := read(0x498ac8 + uint32(i*4))
		special := read(0x4999e4 + uint32(i*4))
		for j := range 33 {
			q.specials[i][j] = strings.TrimSpace(p.name(special + 4*uint32(j)))
		}
		for stage := range 3 {
			off := uint32(4 * (3*i + stage))
			sceneRow := read(0x498e6c + off)
			for j := range 15 {
				q.sceneSets[i][stage][j] = strings.TrimSpace(p.name(sceneRow + 4*uint32(j)))
			}
			q.scenes[i][stage] = q.sceneSets[i][stage][0]
			q.restrictions[i][stage] = read(0x499c00 + off)
			for res := range 3 {
				q.results[i][stage][res] = p.name(endings + 4*uint32(stage*3+res))
			}
			for j := range 5 {
				for k := range 6 {
					q.actions[i][stage][j][k] = p.name(lines + 4*uint32((stage*5+j)*6+k))
				}
			}
		}
		for j := range 9 {
			for k := range 6 {
				q.patterns[i][j][k] = int(read(pattern + 4*uint32(j*6+k)))
			}
		}
	}
	for j := range q.tracks {
		a := 0x4985d8 + uint32(j*8)
		base, n := read(a), read(a+4)
		if n == 0 || n > 100 {
			return nil
		}
		for k := range n {
			a := base + k*12
			if read(a) == 0xffffffff {
				break
			}
			q.tracks[j] = append(q.tracks[j], [3]int{int(read(a)), int(read(a + 4)), int(read(a + 8))})
		}
	}
	for id := 317; id <= 333; id++ {
		n := 2
		if id < 319 {
			n = 10
		} else if id >= 328 || id == 319 {
			n = 3
		}
		t.rects[id] = p.spriteRows(0x496fc0, id, n)
	}
	// 0x496fc0 的 RECT 表下标：数字 10 帧、两条 350x16 进度条、面板 2 帧、
	// 五个菜单项共 10 帧、区域高亮 2 帧、轨道游标 3 帧、图标 9 帧。
	// 伪C 的 0x68.. 是运行时 UI 资源号，不是这张 RECT 表的直接下标。
	for id, n := range map[int]int{68: 10, 69: 1, 70: 1, 71: 2, 73: 10, 74: 2, 75: 3, 76: 9, 79: 1, 80: 1} {
		t.rects[id] = p.spriteRows(0x496fc0, id, n)
	}
	return t
}

func (q *firstRail) station(s *Session, w *storyMap, phase int) {
	for who := range q.open {
		if who >= 4 && s.vars[who-2] == 0 {
			continue
		}
		stage := int(s.vars[who+4])
		if stage < 0 || stage >= 6 || !q.open[who][stage][phase] {
			continue
		}
		for j, ok := range q.stops[phase][who] {
			if ok {
				w.locations[j] = append(w.locations[j], storyButton{place: j, who: who, file: q.scripts[who][stage]})
			}
		}
	}
}
func (s *Session) firstRailMap() error {
	phase, day := int(s.vars[13]), int(s.vars[12])
	if phase < 0 || phase > 2 {
		return bad
	}
	q := s.book.story.first
	s.beginWorld("map"+strconv.Itoa(phase+1), "vram03")
	w := s.world
	q.station(s, w, phase)
	if day >= 0 && day < 100 {
		if day >= 10 {
			w.decor = append(w.decor, s.mapPart(w.sheet, 317, day/10, 0, 0))
		}
		w.decor = append(w.decor, s.mapPart(w.sheet, 318, day%10, 34, 0))
	}
	for j, pt := range q.points[:8] {
		file := "nofnd"
		if a := w.locations[j]; len(a) > 0 {
			file = a[0].file
		}
		s.addMapButton(storyButton{place: j, who: -1, file: file, normal: s.mapPart(w.sheet, 320+j, 0, pt[0], pt[1]), over: s.mapPart(w.sheet, 320+j, 1, pt[0], pt[1])}, file)
	}
	if len(w.buttons) != 8 {
		return bad
	}
	w.stationButtons, w.stationDecor = w.buttons, len(w.decor)
	s.railwayFaces(-1)
	return nil
}
func (s *Session) firstRailFaces(station int) {
	w := s.world
	for who, pt := range s.book.story.first.points[8:] {
		id := 328 + who
		if station >= 0 {
			for _, b := range w.locations[station] {
				if b.who == who {
					b.normal = s.mapPart(w.sheet, id, 1, pt[0], pt[1])
					b.over = s.mapPart(w.sheet, id, 2, pt[0], pt[1])
					s.addMapButton(b, b.file)
				}
			}
		}
		w.decor = append(w.decor, s.mapPart(w.sheet, id, 0, pt[0], pt[1]))
	}
	s.focus, s.down, s.dirty = "", false, true
}

// 0x54 后紧邻 0x27。回合结算必须切换到结果脚本，不能让解释器落入结束指令。
func (s *Session) finishFirstRail(success bool) (core.Step, error) {
	g := s.train
	if g == nil {
		return s.step, nil
	}
	// 单独取消、跳过与正常结算都可能走到这里；清空前先置幂等标记。
	g.roundDone = true
	g.response = false
	s.train = nil
	s.world, s.options = nil, nil
	s.leaveTimedGame()
	if s.parent != nil {
		s.endReplay()
		return s.step, nil
	}
	result := 1
	if success {
		result = 0
		if g.cmd == 4 {
			result = 2
		}
		s.vars[4+g.who]++
		s.markRailway(s.book.special.base + 4*(g.who*3+g.stage))
	}
	if err := s.enter(s.book.story.first.results[g.who][g.stage][result], false); err != nil {
		return s.fail(err)
	}
	return s.step, nil
}
