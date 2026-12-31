package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// 二代日程对应 sub_4402e0。每行是时段、车站两个 WORD 和脚本名指针。
// day_check 自己处理午间剧情和换日，地图只消费结果，不递增日期或改写好感度。
type railwaySchedule struct {
	roles   [7][]mapEvent
	special [31]mapEvent
	free    [31][3]string
	faces   [8][2]int
	r2      *railway2Table
}

func (p program) railwayTables() *storyTables {
	q := &railwaySchedule{}
	t := &storyTables{rail: q, rects: make(map[int][]mapSprite)}
	read := func(a uint32) mapEvent {
		r := p.at(a)
		if len(r) < 8 {
			return mapEvent{}
		}
		return mapEvent{p.name(a + 4), int(word(r[2:])), int(word(r))}
	}
	for i, a := range [...]uint32{0x4b0af8, 0x4b0b38, 0x4b0b90, 0x4b0be0, 0x4b0c18, 0x4b0c48, 0x4b0c80} {
		for j := range [...]int{8, 11, 10, 7, 6, 7, 9}[i] {
			q.roles[i] = append(q.roles[i], read(a+uint32(j*8)))
		}
	}
	for day := 1; day <= 30; day++ {
		q.special[day] = read(0x4b0cc0 + uint32(day*8))
		for j := range 3 {
			q.free[day][j] = p.name(0x4b0e24 + uint32(day*12+4*j))
		}
	}
	for i := range q.faces {
		if row := p.at(0x4b1010 + uint32(i*16)); len(row) >= 8 {
			q.faces[i] = [2]int{num(row), num(row[4:])}
		}
	}
	for id := 110; id <= 138; id++ {
		if id >= 115 && id <= 129 && id%2 == 1 {
			continue
		}
		n := 2
		if id < 112 {
			n = 10
		} else if id == 112 {
			n = 3
		} else if id >= 130 && id <= 137 {
			n = 3
		}
		t.rects[id] = p.spriteRows(0x4930d8, id, n)
	}
	q.r2 = p.railway2Table()
	return t
}

func (s *Session) railwayMap() error {
	c := s.book
	q := c.story.rail
	day, phase := int(s.vars[29]), int(s.vars[30])
	slot := 0
	switch phase {
	case 0:
	case 2:
		slot = 1
	case 3:
		slot = 2
	default:
		return bad
	}
	if day < 1 || day > 30 {
		return bad
	}
	s.beginWorld("map"+strconv.Itoa(slot+1), "vram03")
	w := s.world
	add := func(who int, v mapEvent) {
		if v.phase == phase && v.place >= 0 && v.place <= 8 && v.file != "" {
			w.locations[v.place] = append(w.locations[v.place], storyButton{who: who, place: v.place, file: v.file})
		}
	}
	for who, list := range q.roles {
		if who == 5 && s.vars[1] == 0 || who == 6 && s.vars[2] < 2 {
			continue
		}
		n := int(s.vars[13+who])
		if n >= 0 && n < len(list) {
			add(who, list[n])
		}
	}
	v := q.special[day]
	if off := railwayFlag(v.file); off != 0 && !c.railFlags[off] {
		add(7, v)
	}
	// 没有事件的第九项按日期和时段查三列空行程表。普通车站无事件时仅显示地名。
	points := [...][2]int{{382, 81}, {53, 186}, {221, 260}, {343, 320}, {392, 203}, {144, 105}, {212, 149}, {327, 123}, {385, 21}}
	w.decor = append(w.decor, s.mapPart(w.sheet, 110, day%10, 55, 3), s.mapPart(w.sheet, 112, slot, 1, 41))
	if day >= 10 {
		w.decor = append(w.decor, s.mapPart(w.sheet, 111, day/10, 30, 3))
	}
	for i, pt := range points {
		id := 114 + 2*i
		if i == 8 {
			id = 113
		}
		norm := s.mapPart(w.sheet, id, 0, pt[0], pt[1])
		a := w.locations[i]
		if len(a) == 0 && i != 8 {
			w.decor = append(w.decor, norm)
			continue
		}
		b := storyButton{place: i, who: -1, file: q.free[day][slot], normal: norm, over: s.mapPart(w.sheet, id, 1, pt[0], pt[1])}
		if len(a) > 0 {
			b.file = a[0].file
		}
		s.addMapButton(b, b.file)
	}
	w.stationButtons = w.buttons
	w.stationDecor = len(w.decor)
	s.railwayFaces(-1)
	if len(w.buttons) == 0 {
		return bad
	}
	return nil
}

func (s *Session) railwayFaces(station int) {
	w := s.world
	w.stationOpen = station >= 0
	w.decor = w.decor[:w.stationDecor]
	w.buttons, s.options = nil, nil
	for _, b := range w.stationButtons {
		if station < 0 {
			s.addMapButton(b, b.file)
		} else if b.place == station {
			w.decor = append(w.decor, b.over)
		} else {
			w.decor = append(w.decor, b.normal)
		}
	}
	if s.book.story.first != nil {
		s.firstRailFaces(station)
		return
	}
	for who, pt := range s.book.story.rail.faces {
		id := 130 + who
		normal := s.mapPart(w.sheet, id, 0, pt[0], pt[1])
		w.decor = append(w.decor, normal)
	}
	if station >= 0 {
		for _, b := range w.locations[station] {
			pt := s.book.story.rail.faces[b.who]
			b.normal = s.mapPart(w.sheet, 130+b.who, 1, pt[0], pt[1])
			b.over = s.mapPart(w.sheet, 130+b.who, 2, pt[0], pt[1])
			s.addMapButton(b, b.file)
		}
	}
	s.focus, s.down, s.dirty = "", false, true
}

// 同伴和道具各自从零编号。原版用两个互不重叠的环境区间，均不随读档回滚。
func railwayFlag(file string) int {
	if len(file) != 6 {
		return 0
	}
	j, err := strconv.Atoi(file[3:])
	if err != nil || j < 1 {
		return 0
	}
	switch file[:3] {
	case "nak":
		if j <= 7 {
			return 0x11c + 4*(j-1)
		}
	case "itm":
		if j <= 3 {
			return 0x138 + 4*(j-1)
		}
	}
	return 0
}

func (s *Session) markRailway(off int) {
	c := s.book
	if s.parent != nil || c == nil || off == 0 || c.railFlags[off] {
		return
	}
	if c.railFlags == nil {
		c.railFlags = make(map[int]bool)
	}
	c.railFlags[off] = true
	c.mark(off, 0)
}

func (s *Session) railwayItem(kind string, idx int) {
	switch strings.ToLower(kind) {
	case "nakama":
		if idx >= 0 && idx < 7 {
			s.markRailway(0x11c + idx*4)
		}
	case "item":
		if idx >= 0 && idx < 3 {
			s.markRailway(0x138 + idx*4)
		}
	}
}

func (s *Session) chooseRailway(b storyButton) (core.Step, error) {
	w := s.world
	if !w.stationOpen && len(w.locations[b.place]) != 0 {
		s.railwayFaces(b.place)
		if len(w.buttons) == 0 {
			s.railwayFaces(-1)
			return s.fail(bad)
		}
		return s.step, nil
	}
	if err := s.enter(b.file, false); err != nil {
		return s.fail(err)
	}
	s.world, s.options = nil, nil
	s.focus, s.step, s.dirty = "", core.StepContinue, true
	return s.step, nil
}
