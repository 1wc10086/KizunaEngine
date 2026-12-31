package gamesys

import (
	"fmt"
	"slices"
	"strings"
)

// KA-0120 keeps the three chapter counters in LocalData, but the two
// treasure chains share a counter in GlobalData. Loading an older slot
// must not award the same accessory twice.
type monsterMap struct {
	places [9][]tile
	costume []tile
	jewels [3][]tile
	box int32
}

var monsterRooms = [...]string{"are", "cav", "cou", "gat", "lab", "lec", "myr", "nur", "oce"}

// First location of each exchange chapter, in SCR order.
var monsterLocations = [...][5]int{
	{2, 0, 5, 8, 0},
	{4, 3, 8, 5, 3},
	{7, 5, 1, 4, 6},
	{6, 8, 7},
	{2, 1, 7},
}

func (s *Session) prepareMonsterMap() error {
	bg, err := s.atlas("map/map_bg.ap3")
	if err != nil {
		return err
	}
	layout := &monsterMap{box: 3}
	m := routeMap{monster: layout}
	for i, room := range monsterRooms {
		layout.places[i], err = s.atlas("map/map_loca_"+room+".ap3")
		if err != nil {
			return err
		}
	}
	layout.costume, err = s.atlas("map/map_costume.ap3")
	if err != nil {
		return err
	}
	scripts := s.archives["scr"].Names()
	slices.Sort(scripts)
	var buttons []menuButton
	for i, spec := range []struct{ key, prefix string; count int }{
		{"sha", "02_kyo_sha_", 5}, {"rin", "03_kyo_rin_", 5}, {"kur", "04_kyo_kur_", 5},
		{"nor", "05_kyo_tak01_", 3}, {"gol", "06_kyo_tak02_", 3}, {"har", "11_har02_01", 1},
	} {
		states, err := s.atlas("map/map_chara_"+spec.key+".ap3")
		if err != nil {
			return err
		}
		route := routeChoice{key: spec.key}
		if i < 3 {
			route.sequence = int32(slices.Index(s.progress.names, spec.key+"_seq"))
			if route.sequence < 0 {
				return fmt.Errorf("missing map counter for %s", spec.key)
			}
			layout.jewels[i], err = s.atlas("map/map_jewelry_"+spec.key+".ap3")
			if err != nil {
				return err
			}
		}
		for _, name := range scripts {
			if strings.HasPrefix(name, spec.prefix) && strings.HasSuffix(name, ".scr") {
				route.chapters = append(route.chapters, name)
			}
		}
		if len(route.chapters) != spec.count {
			return fmt.Errorf("invalid map chapters for %s", spec.key)
		}
		m.routes = append(m.routes, route)
		buttons = append(buttons, menuButton{key: spec.key, states: states})
	}
	sys, err := s.atlas("adv/sys_button.ap3")
	if err != nil {
		return err
	}
	s.mapButtons = append(buttons, menuButton{key: "map:system", states: sys})
	s.routeMap, s.mapBackground = m, bg[0]
	return nil
}

func (s *Session) monsterIndex(i int) int {
	m := &s.routeMap
	box := int(s.progress.global[m.monster.box])
	switch i {
	case 3:
		return box
	case 4:
		return box-3
	case 5:
		if box >= 6 {
			return 0
		}
		return -1
	}
	return int(s.variables[m.routes[i].sequence])
}

func (s *Session) monsterChapter(key string) string {
	for i, r := range s.routeMap.routes {
		if index := s.monsterIndex(i); key == r.key && index >= 0 && index < len(r.chapters) {
			return r.chapters[index]
		}
	}
	return ""
}

func (s *Session) monsterButtons() []menuButton {
	m := &s.routeMap
	var used [9]int
	buttons := make([]menuButton, 0, len(s.mapButtons))
	for i, r := range m.routes {
		n := s.monsterIndex(i)
		if n < 0 || n >= len(r.chapters) {
			continue
		}
		b := s.mapButtons[i]
		if i < len(monsterLocations) {
			room := monsterLocations[i][n]
			at := m.monster.places[room][0]
			// Share atlas pixels with map previews, never their mutable coordinates.
			b.states = slices.Clone(b.states)
			for j := range b.states {
				b.states[j].x = at.x+used[room]*60
				b.states[j].y = at.y+37
			}
			used[room]++
		}
		buttons = append(buttons, b)
	}
	return append(buttons, s.mapButtons[len(s.mapButtons)-1])
}

func (s *Session) drawMonsterMap() {
	layout := s.routeMap.monster
	for _, frames := range layout.places {
		s.drawTile(frames[0])
	}
	buttons := s.monsterButtons()
	s.drawButtons(buttons)
	for _, b := range buttons {
		i := slices.Index([]string{"sha", "rin", "kur"}, b.key)
		if i < 0 {
			continue
		}
		at := b.states[0]
		for j, states := range [][]tile{layout.costume, layout.jewels[i]} {
			flag := s.progress.global[4+i+3*j]
			t := states[min(len(states)-1, max(0, int(flag)))]
			t.x, t.y = at.x+j*34, at.y+58
			s.drawTile(t)
		}
	}
}
