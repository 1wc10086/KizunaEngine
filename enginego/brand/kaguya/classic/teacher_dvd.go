package classic

import (
	"kizuna/enginego/core"
)

// DVD 版用 R23 分派主角，R6/R7 是日和时段。没有可选事件时由
// sub_4338b0 自动跨时段，不能套用初回版的 noplac00 或按文件序号搜索。
type dvdSchedule struct {
	spots [23][4]int
	items [9]mapEvent
}

func (p program) dvdSchedule() *storyTables {
	q := &dvdSchedule{}
	t := &storyTables{dvd: q, rects: make(map[int][]mapSprite)}
	for route, bases := range [2][5]uint32{{0x49d510, 0x49d570, 0x49d5b8, 0x49d5f8, 0x49d620}, {0x49d620, 0x49d658, 0x49d678, 0x49d6a0, 0x49d6c0}} {
		for i := range 4 {
			for a := bases[i]; a < bases[i+1]; a += 8 {
				row := p.at(a)
				if len(row) < 8 || word(row[2:]) >= len(q.spots) {
					return nil
				}
				t.events[route][i] = append(t.events[route][i], mapEvent{p.name(a + 4), word(row[2:]), word(row)})
			}
		}
	}
	for j := range 4 {
		a := 0x49d6c0 + uint32(8*j)
		row := p.at(a)
		if len(row) < 8 || word(row[2:]) >= len(q.spots) {
			return nil
		}
		t.events[2][0] = append(t.events[2][0], mapEvent{p.name(a + 4), word(row[2:]), word(row)})
	}
	for i := range q.items {
		a := 0x49d6e0 + uint32(i*16)
		row := p.at(a)
		if len(row) < 16 || num(row) != i+4 || word(row[8:]) >= len(q.spots) {
			return nil
		}
		q.items[i] = mapEvent{p.name(a + 12), word(row[8:]), num(row[4:])}
	}
	for j := range q.spots {
		for i, a := range [...]uint32{0x49d830, 0x49d9c0} {
			row := p.at(a + uint32(16*j))
			if len(row) < 16 {
				return nil
			}
			q.spots[j][2*i], q.spots[j][2*i+1] = num(row[8:]), num(row[12:])
		}
	}
	for i := 137; i <= 201; i++ {
		n := 2
		if i < 139 {
			n = 10
		} else if i == 139 {
			n = 4
		} else if i >= 163 && i <= 192 {
			n = 1
		}
		t.rects[i] = p.spriteRows(0x49a4b8, i, n)
	}
	return t
}
func (s *Session) dvdFixedEvent(route, day, phase int) string {
	v, g := s.vars, s.book.dvdGlobals
	if route == 2 {
		return ""
	}
	if day >= 24 {
		return [...]string{"yu_baded", "hi_baded"}[route]
	}
	if route == 1 {
		if phase == 1 {
			if day == 6 && v[29] != 1 {
				return ""
			}
			return map[int]string{3: "浩巳１", 6: "浩巳２", 7: "浩巳３", 9: "浩巳４", 11: "浩巳５", 13: "浩巳６"}[day]
		}
		if v[12] == 3 {
			return ""
		}
		if phase == 0 {
			return map[int]string{4: "rina_d05", 8: "rina_d06"}[day]
		}
		if phase == 2 {
			if day == 3 && v[25] != 0 || day == 5 && v[26] != 0 {
				return ""
			}
			return map[int]string{2: "rina_d04", 3: "rina_d01", 5: "rina_d02", 10: "rina_d08"}[day]
		}
		return ""
	}
	switch phase {
	case 0:
		if day >= 2 && day <= 5 && g[0x4b3a70+4*(day-2)] != 1 {
			return [...]string{"item01", "nao_day8", "nao_day9", "item02"}[day-2]
		}
	case 1:
		if v[24] == 1 {
			return "nao_day3"
		}
		if day == 7 && v[8] < 4 {
			return ""
		}
		return map[int]string{3: "nao_day1", 7: "nao_day2", 11: "nao_day4", 15: "nao_day6", 16: "nao_day7"}[day]
	case 2:
		return map[int]string{5: "nao_day5", 9: "祐一郎１", 13: "祐一郎２", 16: "祐一郎３", 17: "祐一郎４", 18: "祐一郎５", 19: "祐一郎６"}[day]
	}
	return ""
}

func (s *Session) dvdLocations(w *storyMap, route, day, phase int) int {
	t := s.book.story
	count := 0
	add := func(e mapEvent, who int) {
		w.locations[e.place] = append(w.locations[e.place], storyButton{place: e.place, who: who, file: e.file})
		count++
	}
	for who, list := range t.events[route] {
		if len(list) == 0 {
			continue
		}
		reg := 8 + who
		if route == 2 {
			reg = 13
		} else if route == 1 && who == 3 {
			reg = 12
		} else if route == 0 && who == 3 && day < 8 {
			continue
		}
		k := int(s.vars[reg])
		if k >= 0 && k < len(list) && (route == 2 || list[k].phase == phase) {
			add(list[k], who)
		}
	}
	if route == 0 {
		g := s.book.dvdGlobals
		for i, e := range t.dvd.items {
			addr := [...]int{0x4b3a24, 0x4b3a2c, 0x4b3a28, 0x4b3a30, 0x4b3a44, 0x4b3a44, 0x4b3a30, 0x4b3a40, 0x4b3a6c}[i]
			if i == 6 && (g[0x4b3a24] != 3 || g[0x4b3a28] != 3 || g[0x4b3a2c] != 3) {
				continue
			}
			if int(g[addr]) == e.phase && g[0x4b3a80+i*4] != 1 {
				add(e, 4)
			}
		}
	}
	return count
}
func (s *Session) dvdNextPhase() {
	s.vars[7]++
	if s.vars[7] >= 4 {
		s.vars[6]++
		s.vars[7] = 0
	}
}
func (s *Session) dvdMap() error {
	route := int(s.vars[23])
	if route < 0 || route > 2 {
		return bad
	}
	t := s.book.story
	for range 100 {
		day, phase := int(s.vars[6]), int(s.vars[7])
		if phase < 0 || day < 0 {
			return bad
		}
		if phase >= 4 {
			s.dvdNextPhase()
			continue
		}
		if file := s.dvdFixedEvent(route, day, phase); file != "" {
			return s.enter(file, false)
		}
		var available storyMap
		if s.dvdLocations(&available, route, day, phase) == 0 {
			if route == 2 {
				return bad
			}
			s.dvdNextPhase()
			continue
		}
		art := [...]string{"map01", "map01", "map02", "map03"}[phase]
		if route == 2 {
			art = "map04"
		}
		s.beginWorld(art, "vram05")
		w := s.world
		w.locations = available.locations
		for i, pt := range t.dvd.spots {
			if len(w.locations[i]) == 0 {
				continue
			}
			b := w.locations[i][0]
			b.normal = s.mapPart(w.sheet, 140+i, 0, pt[0], pt[1])
			b.over = s.mapPart(w.sheet, 140+i, 1, pt[0], pt[1])
			s.addMapButton(b, b.file)
		}
		if len(w.buttons) == 0 {
			return bad
		}
		if route != 2 {
			w.decor = append(w.decor, s.mapPart(w.sheet, 139, phase, 114, 24), s.mapPart(w.sheet, 138, day%10, 47, 24))
			if day >= 10 {
				w.decor = append(w.decor, s.mapPart(w.sheet, 137, day/10, 25, 24))
			}
			s.addMapButton(storyButton{place: 23, normal: s.mapPart(w.sheet, 200, 0, 505, 5), over: s.mapPart(w.sheet, 200, 1, 505, 5)}, "skip")
		}
		s.addMapButton(storyButton{place: 24, normal: s.mapPart(w.sheet, 201, 0, 568, 446), over: s.mapPart(w.sheet, 201, 1, 568, 446)}, "menu")
		s.focus, s.down = "", false
		return nil
	}
	return bad
}
func (s *Session) chooseDVDMap(b storyButton) (core.Step, error) {
	w := s.world
	if b.place == 24 {
		s.openPanel("menu")
		return s.step, nil
	}
	if b.place == 23 {
		s.world, s.options = nil, nil
		s.dvdNextPhase()
		s.step = core.StepContinue
		if err := s.dvdMap(); err != nil {
			return s.fail(err)
		}
		return s.step, nil
	}
	if list := w.locations[b.place]; len(list) > 1 {
		w.locations[b.place] = nil
		w.buttons, s.options = nil, nil
		for j, v := range list {
			x := 320 - 42*len(list) + 84*j
			id := 193 + v.who
			v.normal = s.mapPart(w.sheet, id, 0, x, 170)
			v.over = s.mapPart(w.sheet, id, 1, x, 170)
			s.addMapButton(v, v.file)
		}
		if len(w.buttons) == 0 {
			return s.fail(bad)
		}
		s.focus, s.down, s.dirty = "", false, true
		return s.step, nil
	}
	if err := s.enter(b.file, false); err != nil {
		return s.fail(err)
	}
	s.world, s.options = nil, nil
	s.focus, s.step, s.dirty = "", core.StepContinue, true
	return s.step, nil
}

// sub_423ba0 / sub_423bf0 从 0x4b2698 复制 0x1410 字节。仅合并脚本确实
// 改写的 DWORD，避免把尚未解锁的场景、设置或保留位用内存快照覆盖。
const dvdEnvBase = 0x4b2698

func dvdField(addr int) bool {
	return addr%4 == 0 && (addr >= 0x4b2714 && addr <= 0x4b2728 || addr >= 0x4b3a24 && addr <= 0x4b3aa0 || addr == 0x4b26a8 || addr == 0x4b26ac)
}
func (c *catalog) dvdSet(addr int, v int32) {
	if !dvdField(addr) || c.dvdGlobals[addr] == v {
		return
	}
	if c.dvdGlobals == nil {
		c.dvdGlobals = make(map[int]int32)
	}
	c.dvdGlobals[addr] = v
	c.mark(addr-dvdEnvBase, 0)
	c.dvdTitles()
}
func (c *catalog) dvdTitles() {
	ready := func(addr ...int) bool {
		for _, a := range addr {
			if c.dvdGlobals[a] != 1 {
				return false
			}
		}
		return true
	}
	c.gunRoute = ready(0x4b3a4c, 0x4b3a68, 0x4b3a64, 0x4b3a60)
	c.hiroRoute = ready(0x4b2714, 0x4b2718, 0x4b271c, 0x4b2720)
}
