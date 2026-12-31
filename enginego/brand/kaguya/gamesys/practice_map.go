package gamesys

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// KA-0073's second row is created conditionally each time the map opens.
// Keep the tab ID in LocalData and the ending flags in the global bank.
// Loading an earlier save must not roll back endings earned afterwards.
type practiceMap struct {
	character, date, cancel int32
	endings [8]int32
	tabs []menuButton
	lessons [][]menuButton
	portrait, description tile
	displayed, lesson int
}

func (s *Session) preparePracticeMap() error {
	img, err := s.readPicture("map/bg_01", "parts")
	if err != nil {
		return err
	}
	var m routeMap
	p := &practiceMap{displayed: -1}
	local := func(key string) int32 { return int32(slices.Index(s.progress.names, key)) }
	p.character, p.date, p.cancel = local("map_char_no"), local("MAP_DATE"), local("harem_cancel_fg")
	if p.character < 0 || p.date < 0 || p.cancel < 0 {
		return fmt.Errorf("incomplete GAME_SYS practice calendar")
	}
	raw, err := s.archives["scr"].Read("globalvalue.tbl")
	if err != nil {
		return err
	}
	var globals []string
	for _, line := range bytes.Split(raw, []byte("\r\n")) {
		globals = append(globals, format.GameSysString(line))
	}
	for i, key := range []string{"mik_a", "mik_b", "nat_a", "nat_b", "mak_a", "mak_b", "tom", "nar"} {
		j := slices.Index(globals, "%"+key+"_end")
		if j < 0 || j >= len(s.progress.global) {
			return fmt.Errorf("missing GAME_SYS practice ending %s", key)
		}
		p.endings[i] = int32(j)
	}
	names := s.archives["scr"].Names()
	slices.Sort(names)
	for i, key := range []string{"mik", "nat", "mak", "tom", "nar", "har"} {
		tab, err := s.atlas(fmt.Sprintf("map/map_tab_%c.ap3", 'a'+i))
		if err != nil {
			return err
		}
		for k := range tab {
			tab[k].x += 159 + 93*(i%3)
			tab[k].y += 213 - 27*(i/3)
		}
		p.tabs = append(p.tabs, menuButton{key: "tab:"+key, states: tab})
		// Preserve the file's revision suffix for subsequent script jumps.
		stem := []string{"美香共通", "菜摘共通", "大野茉希共通", "智子、①", "成実①", "17_ハーレムルート01"}[i]
		r := routeChoice{key: key, sequence: -1}
		count := 1
		if i < 3 {
			r.sequence = local(key+"_tokkun_seq")
			count = 5
		}
		for _, f := range names {
			if strings.Contains(f, stem) && strings.HasSuffix(f, ".scr") {
				r.chapters = append(r.chapters, f)
			}
		}
		if i < 3 && r.sequence < 0 || len(r.chapters) != count {
			return fmt.Errorf("incomplete GAME_SYS practice route %s", key)
		}
		var lessons []menuButton
		for j := range r.chapters {
			art, err := s.atlas(fmt.Sprintf("map/menubtn_%c%02d.ap3", 'a'+i, j+1))
			if err != nil {
				return err
			}
			lessons = append(lessons, menuButton{key: fmt.Sprintf("lesson:%s:%d", key, j), states: art})
		}
		p.lessons = append(p.lessons, lessons)
		m.routes = append(m.routes, r)
	}
	sys, err := s.atlas("adv/sys_button.ap3")
	if err != nil {
		return err
	}
	skip, err := s.atlas("map/map_skip.ap3")
	if err != nil {
		return err
	}
	m.practice = p
	s.mapBackground = menuImage(img)
	s.mapButtons = []menuButton{{key: "map:system", states: sys}, {key: "map:skip", states: skip}}
	s.routeMap = m
	return nil
}

func (s *Session) practiceAvailable(tab int) bool {
	p := s.routeMap.practice
	day := s.variables[p.date]
	switch tab {
	case 0, 1, 2:
		return true
	case 3:
		if day >= 23 {
			for _, flag := range p.endings[:6] {
				if s.progress.global[flag] == 1 {
					return true
				}
			}
		}
	case 4:
		return day >= 29 && s.progress.global[p.endings[6]] != 0
	case 5:
		return day == 18 && s.variables[p.cancel] != 1 && s.practiceComplete()
	}
	return false
}

func (s *Session) practiceComplete() bool {
	for _, flag := range s.routeMap.practice.endings {
		if s.progress.global[flag] == 0 {
			return false
		}
	}
	return true
}

func (s *Session) practiceLesson(tab int) int {
	if tab >= 3 {
		return 0
	}
	return int(s.variables[s.routeMap.routes[tab].sequence])
}

// Decode only the active pair of full-size overlays. Keep the previous
// pair until both reads succeed, including when restoring a native slot.
func (s *Session) showPractice(tab int) error {
	p := s.routeMap.practice
	if !s.practiceAvailable(tab) {
		tab = 0
	}
	seq := s.practiceLesson(tab)
	if p.displayed == tab && p.lesson == seq {
		return nil
	}
	portrait := p.portrait
	if tab != p.displayed {
		img, err := s.readPicture(fmt.Sprintf("map/chara_%02d", tab+1), "parts")
		if err != nil {
			return err
		}
		portrait = menuImage(img)
	}
	var description tile
	if seq >= 0 && seq < len(p.lessons[tab]) {
		img, err := s.readPicture(fmt.Sprintf("map/menu_%c%d", 'a'+tab, seq+1), "parts")
		if err != nil {
			return err
		}
		description = menuImage(img)
	}
	p.displayed, p.lesson = tab, seq
	p.portrait, p.description = portrait, description
	return nil
}

func (s *Session) practiceButtons() []menuButton {
	p := s.routeMap.practice
	buttons := make([]menuButton, 0, len(p.tabs)+len(s.mapButtons)+5)
	for i, b := range p.tabs {
		if !s.practiceAvailable(i) {
			continue
		}
		if i == p.displayed && len(b.states) >= 3 {
			b.states = b.states[2:3]
		}
		buttons = append(buttons, b)
	}
	buttons = append(buttons, s.mapButtons...)
	for i, b := range p.lessons[p.displayed] {
		if i == p.lesson {
			b.key = s.routeMap.routes[p.displayed].key
		} else if len(b.states) >= 3 {
			b.states = b.states[2:3]
		}
		buttons = append(buttons, b)
	}
	return buttons
}
