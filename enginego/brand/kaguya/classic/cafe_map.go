package classic

import "kizuna/enginego/core"

// sub_407360 以日、时段和路线为键取出一张地点表。角色编号决定图集帧，
// 不是地点编号。同一角色的同一段剧情在不同日期可从不同地点进入。
type cafeCalendar struct {
	costumes    [3][12]string
	defaults    [3][4]string
	outfitEvent [12]string
	days        [5][31][2][]mapEvent
	school      []mapEvent
	positions   [14][3][2]int
	gathering   [5][2]int
	campus      [7][2]int
}

func (p program) cafeCalendar() *storyTables {
	q := &cafeCalendar{}
	t := &storyTables{cafe: q, rects: make(map[int][]mapSprite)}
	pos := func(addr uint32) [2]int {
		b := p.at(addr)
		if len(b) < 8 {
			return [2]int{}
		}
		return [2]int{num(b), num(b[4:])}
	}
	for j := range q.positions {
		for k := range 3 {
			q.positions[j][k] = pos(0x46b208 + uint32((j*3+k)*8))
		}
	}
	for j := range q.gathering {
		q.gathering[j] = pos(0x46b370 + uint32(j*8))
	}
	for j := range q.campus {
		q.campus[j] = pos(0x46b390 + uint32(j*8))
	}
	read := func(a uint32, count, cols int) []mapEvent {
		b := p.at(a)
		if len(b) < 4 {
			return nil
		}
		base := le.Uint32(b)
		if len(p.at(base)) < count*8 {
			return nil
		}
		var list []mapEvent
		for j := range count {
			row := base + uint32(j*8)
			who := num(p.at(row))
			if who < 0 || who >= cols {
				continue
			}
			if file := p.name(row + 4); file != "" && file != "non_char" {
				list = append(list, mapEvent{file, j / cols, who})
			}
		}
		return list
	}
	for k, base := range [...]uint32{0x46b1d0, 0x46aec0, 0x46afc0, 0x46b078, 0x46b130} {
		// 五组指针表连续存放且长度不同。不能跨过本路线末尾取下一组指针。
		last := [...]int{5, 19, 23, 23, 20}[k]
		for day := 1; day <= last; day++ {
			for phase := range 2 {
				q.days[k][day][phase] = read(base+uint32(day*8+phase*4), 75, 5)
			}
		}
	}
	q.school = read(0x46b200, 7, 7)
	for j := range q.outfitEvent {
		q.outfitEvent[j] = p.name(0x465338 + uint32(4*j))
	}
	for stage := range 3 {
		for _, tab := range []struct {
			addr uint32
			dst  []string
		}{{0x465398, q.defaults[stage][:]}, {0x465434, q.costumes[stage][:]}} {
			row := p.at(tab.addr + uint32(4*stage))
			if len(row) < 4 {
				continue
			}
			for i := range tab.dst {
				tab.dst[i] = p.name(le.Uint32(row) + uint32(i*4))
			}
		}
	}
	for id, n := range map[int]int{71: 10, 72: 3, 73: 14, 74: 1, 75: 32, 76: 1, 77: 1, 78: 2, 79: 2, 80: 1} {
		t.rects[id] = p.spriteRows(0x464780, id, n)
	}
	return t
}

func (s *Session) cafeMap() error {
	q := s.book.story.cafe
	m, d, phase := int(s.selectorBank[15]), int(s.selectorBank[1]), int(s.selectorBank[2])
	if d < 1 || phase < 0 || phase > 2 {
		return bad
	}
	school := m == 5 && d == 6
	route, slot := s.cafeRoute(), 0
	if phase == 2 {
		slot = 1
	}
	list := q.days[route][min(30, d)][slot]
	art := "map"
	if school {
		list = q.school
		art = "school"
	}
	if len(list) == 0 {
		return s.enter("chk_day", false)
	}
	s.beginWorld(art, "vram03")
	w := s.world
	var counts, seen [15]int
	for _, e := range list {
		counts[e.place]++
	}
	for _, e := range list {
		who, place := e.phase, e.place
		var pt [2]int
		switch {
		case school:
			if (who == 4 || who == 5) && s.book.cafeGlobals[0] == 0 && s.book.cafeGlobals[1] == 0 && s.book.cafeGlobals[2] == 0 && s.book.cafeGlobals[3] == 0 {
				continue
			}
			pt = q.campus[who]
		case place == 14 || counts[place] > 2:
			pt = q.gathering[who]
		case counts[place] == 2:
			pt = q.positions[place][1+seen[place]]
			seen[place]++
		default:
			pt = q.positions[place][0]
		}
		b := storyButton{place: place, who: who, file: e.file, normal: s.mapPart(w.sheet, 73, who*2, pt[0], pt[1]), over: s.mapPart(w.sheet, 73, who*2+1, pt[0], pt[1])}
		s.addMapButton(b, e.file)
	}
	if len(w.buttons) == 0 {
		return bad
	}
	w.decor = append(w.decor, s.mapPart(w.sheet, 74, 0, 8, 8), s.mapPart(w.sheet, 71, m, 31, 26), s.mapPart(w.sheet, 72, phase, 51, 99))
	if d >= 10 {
		w.decor = append(w.decor, s.mapPart(w.sheet, 71, d/10, 46, 57), s.mapPart(w.sheet, 71, d%10, 74, 57))
	} else {
		w.decor = append(w.decor, s.mapPart(w.sheet, 71, d, 60, 57))
	}
	s.focus, s.down = "", false
	return nil
}
func (s *Session) chooseCafe(b storyButton) (core.Step, error) {
	if s.world.wardrobe != nil {
		return s.chooseCostume(b)
	}
	if err := s.enter(b.file, false); err != nil {
		return s.fail(err)
	}
	s.selectorBank[4], s.selectorBank[6] = int32(b.who), int32(b.place)
	s.world, s.options = nil, nil
	s.focus, s.step, s.dirty = "", core.StepContinue, true
	return s.step, nil
}

// VM 块从 game+0x8f0 起原样保存。selector 5 是 role[selector 4] 的视图，
// 不能把最近一次查询值覆盖到所有角色，也不能随槽位回滚周目开关。
func (s *Session) cafeSnapshot(p []byte, save bool) {
	if s.layout.size != 0x2124 || len(p) != 0x2124 {
		return
	}
	field := func(pos, reg int) {
		if save {
			le.PutUint32(p[pos:], uint32(s.selectorBank[reg]))
		} else {
			s.selectorBank[reg] = int32(num(p[pos:]))
		}
	}
	for reg, off := range [...]int{0, 0x40, 0x44, 0x48, 0x80, 0, 0x84, 0x58, 0x5c, 0x60, 0x64, 0x68, 0x6c, 0x70, 0x74, 0x3c, 0x78, 0x7c} {
		if off != 0 {
			field(off, reg)
		}
	}
	for j := range 7 {
		field(0x88+4*j, 64+j)
	}
}
