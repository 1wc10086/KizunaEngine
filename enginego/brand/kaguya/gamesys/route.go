package gamesys

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

type routeChoice struct {
	key      string
	sequence int32
	chapters []string
	meter    []tile
	cards    [][]tile
}

type routeMap struct {
	ending *trainEnding
	train *trainBoard
	hearts     []tile
	heartStart time.Time
	routes     []routeChoice
	bonus      []bonusRoute
	decor      []tile
	underlay   tile
	combined   string
	cancel     int32
	endings    []int32
	confirming bool
	prompt     tile
	answers    []menuButton
	monster    *monsterMap
	practice   *practiceMap
}

// Reading labels is cheap and needed even for a direct load or a replay.
// Defer the full-size character atlases until prog.scr requests SceneMap.
func (s *Session) loadMap() error {
	raw, err := s.archives["scr"].Read("label.tbl")
	if err != nil {
		return err
	}
	s.labels, err = parseScriptLabels(raw)
	return err
}

func (s *Session) prepareMap() error {
	if isLegacyBoard(s.progress.product) {
		return s.prepareLegacyMap()
	}
	if len(s.mapButtons) != 0 {
		return nil
	}
	if s.progress.product == "KA-0073" {
		return s.preparePracticeMap()
	}
	if board, ok := earlyBoards[s.progress.product]; ok {
		return s.prepareEarlyBoard(board)
	}
	if s.progress.product == "KA-0120" {
		return s.prepareMonsterMap()
	}
	spa := s.progress.product == "KA-0115"
	background := "map/menu_bg.ap3"
	if spa {
		background = "map/menu_top.ap3"
	}
	bg, err := s.atlas(background)
	if err != nil {
		return err
	}
	archive := s.archives["scr"]
	scripts := archive.Names()
	slices.Sort(scripts)
	var m routeMap
	var buttons []menuButton
	// These tables live in the original executables, outside SCR. The
	// four-character edition has a single entry per button. Two of those
	// entries start with an entire exchange arc before the personal route.
	entries := []struct{ key, prefix string }{
		{"rub", "02_kyo_rub_01"}, {"aqu", "03_kyo_aku_01"},
		{"kag", "06_kag_01"}, {"dai", "07_dai_01"},
	}
	dorm := slices.Contains(s.progress.names, "tow_seq")
	school := s.progress.product == "KA-0125"
	if spa {
		entries = []struct{ key, prefix string }{{"lux", "02_kyo_lux_"}, {"ame", "03_kyo_ame_"}}
	} else if school {
		entries = []struct{ key, prefix string }{{"mok", "02_kyo_mok_"}, {"aki", "03_kyo_aki_"}, {"kok", "04_kyo_kok_"}}
	} else if dorm {
		entries = []struct{ key, prefix string }{{"tow", "02_kyo_tow_"}, {"set", "03_kyo_set_"}}
	}
	for _, entry := range entries {
		art, err := s.atlas("map/menu_" + entry.key + ".ap3")
		if err != nil {
			return err
		}
		buttons = append(buttons, menuButton{key: entry.key, states: art})
		r := routeChoice{key: entry.key}
		for _, name := range scripts {
			if strings.HasPrefix(name, entry.prefix) && strings.HasSuffix(name, ".scr") {
				r.chapters = append(r.chapters, name)
			}
		}
		if dorm || school || spa {
			// Each of the first four exchange scripts increments its own
			// sequence, then jumps through map_loop.scr back to SceneMap.
			r.sequence = int32(slices.Index(s.progress.names, entry.key+"_seq"))
			if dorm {
				r.meter, err = s.atlas("map/menu_flo_" + entry.key + ".ap3")
				if err != nil {
					return err
				}
			}
			if r.sequence < 0 || len(r.chapters) != 5 {
				return fmt.Errorf("incomplete GAME_SYS sequence for %q", entry.key)
			}
		} else if len(r.chapters) != 1 {
			return fmt.Errorf("ambiguous GAME_SYS route %q", entry.key)
		}
		m.routes = append(m.routes, r)
	}
	if dorm || school || spa {
		m.cancel = int32(slices.Index(s.progress.names, "harem_cancel_fg"))
		globals, err := archive.Read("globalvalue.tbl")
		if err != nil {
			return err
		}
		var names []string
		for _, field := range bytes.Split(globals, []byte("\r\n")) {
			names = append(names, format.GameSysString(field))
		}
		if spa {
			// The two side routes branch inside the personal scripts. All
			// four endings are required to offer the combined route.
			for _, key := range []string{"lux", "ame", "pur", "mil"} {
				m.endings = append(m.endings, int32(slices.Index(names, "%"+key+"_a_end")))
			}
		} else {
			for _, entry := range entries {
				m.endings = append(m.endings, int32(slices.Index(names, "%"+entry.key+"_end")))
			}
		}
		combined := "06_har_01"
		if school || spa {
			combined = "08_har_01"
		}
		for _, name := range scripts {
			if strings.HasPrefix(name, combined) && strings.HasSuffix(name, ".scr") {
				m.combined = name
				break
			}
		}
		if m.cancel < 0 || m.combined == "" {
			return fmt.Errorf("incomplete GAME_SYS combined route")
		}
		for _, index := range m.endings {
			if index < 0 || int(index) >= len(s.progress.global) {
				return fmt.Errorf("invalid GAME_SYS ending index %d", index)
			}
		}
		for _, key := range []string{"bar", "word", "har_bg"} {
			if (school || spa) && key != "har_bg" {
				continue
			}
			art, err := s.atlas("map/menu_" + key + ".ap3")
			if err != nil {
				return err
			}
			if key == "har_bg" {
				m.prompt = art[0]
			} else {
				m.decor = append(m.decor, art[0])
			}
		}
		for _, key := range []string{"yes", "no"} {
			art, err := s.atlas("map/gohar_verify_" + key + ".ap3")
			if err != nil {
				return err
			}
			m.answers = append(m.answers, menuButton{key: "map:" + key, states: art})
		}
	}
	sys, err := s.atlas("adv/sys_button.ap3")
	if err != nil {
		return err
	}
	buttons = append(buttons, menuButton{key: "map:system", states: sys})
	s.routeMap, s.mapBackground, s.mapButtons = m, bg[0], buttons
	return nil
}

// KA-0125 has three personal routes. Both a resumed map and its save
// preview must require all ending flags from the same installation.
func (s *Session) completedMapRoutes() bool {
	for _, index := range s.routeMap.endings {
		if s.progress.global[index] == 0 {
			return false
		}
	}
	return len(s.routeMap.endings) > 0
}

func (s *Session) enterMap() error {
	if err := s.prepareMap(); err != nil {
		return err
	}
	m := &s.routeMap
	if p := m.practice; p != nil {
		// A restored session may share the old artwork, but changing the
		// selected tab must never mutate the previous session.
		view := *p
		m.practice = &view
		if err := s.showPractice(int(s.variables[p.character])); err != nil {
			return err
		}
	}
	// Declining the combined route suppresses this prompt for the rest
	// of this playthrough. Only the two ending flags are global.
	m.confirming = m.combined != "" && s.variables[m.cancel] == 0 &&
		s.completedMapRoutes()
	if s.progress.product != "old-ward" {
		s.calls = nil
	}
	s.finishVoice()
	s.stopBGM()
	s.buttonHover, s.buttonPress = "", ""
	m.heartStart = time.Time{}
	s.choosingRoute, s.dirty, s.step = true, true, core.StepAwaitTitle
	return nil
}

func (s *Session) drawMap() {
	m := &s.routeMap
	s.drawTile(s.mapBackground)
	if m.monster != nil {
		s.drawMonsterMap()
		return
	}
	if p := m.practice; p != nil {
		s.drawTile(p.portrait)
		s.drawTile(p.description)
	}
	s.drawTile(m.underlay)
	buttons := s.currentMapButtons()
	var system []menuButton
	if n := len(buttons); n > 0 && buttons[n-1].key == "map:system" {
		system, buttons = buttons[n-1:], buttons[:n-1]
	}
	s.drawButtons(buttons)
	s.drawMapHearts(buttons)
	for _, r := range m.routes {
		if len(r.meter) != 0 {
			i := max(0, min(int(s.variables[r.sequence]), len(r.meter)-1))
			meter := r.meter[i]
			meter.y += s.mapCardOffset()
			s.drawTile(meter)
		}
	}
	for _, t := range m.decor {
		s.drawTile(t)
	}
	s.drawButtons(system)
	if m.confirming {
		s.drawTile(m.prompt)
		s.drawButtons(m.answers)
	}
}

func (s *Session) mapMenu() []core.TitleMenuItem {
	buttons := s.currentMapButtons()
	if s.routeMap.monster != nil {
		buttons = s.monsterButtons()
	}
	if s.routeMap.confirming {
		if s.mapCardOffset() > 0 {
			buttons = append(buttons, s.routeMap.answers...)
		} else {
			buttons = s.routeMap.answers
		}
	}
	items := make([]core.TitleMenuItem, 0, len(buttons))
	for _, b := range buttons {
		t := b.states[0]
		items = append(items, core.TitleMenuItem{
			Key: b.key, Label: b.label, Enabled: !strings.HasPrefix(b.key, "lesson:") && s.bonusAvailable(b.key),
			X: int32(t.x), Y: int32(t.y), Width: uint32(t.rect.Dx()), Height: uint32(t.rect.Dy()),
		})
	}
	// The system icon is painted over the card at the bottom right.
	// Pointer dispatch chooses the first matching rectangle.
	for i := range items {
		if items[i].Key == "map:system" && i > 0 {
			sys := items[i]
			copy(items[1:i+1], items[:i])
			items[0] = sys
			break
		}
	}
	return items
}

func (s *Session) chooseRoute(key string) (core.Step, error) {
	if s.routeMap.ending != nil {
		return s.chooseTrainEnding(key)
	}
	if s.routeMap.train != nil {
		return s.chooseTrainCommand(key)
	}
	m := &s.routeMap
	var name string
	if p := m.practice; p != nil && key != "map:system" {
		if strings.HasPrefix(key, "tab:") {
			for i, tab := range p.tabs {
				if tab.key == key && s.practiceAvailable(i) {
					if err := s.showPractice(i); err != nil {
						return s.step, err
					}
					s.variables[p.character] = int32(i)
					s.dirty = true
					s.buttonHover, s.buttonPress = "", ""
					break
				}
			}
			return s.step, nil
		}
		// Skip goes through the script's date rollover and end-of-month
		// branch, just like a completed lesson. It never advances a track.
		if key == "map:skip" {
			name = "map_loop.scr"
		} else {
			r := m.routes[p.displayed]
			if key != r.key || !s.practiceAvailable(p.displayed) || p.lesson < 0 || p.lesson >= len(r.chapters) {
				return s.step, nil
			}
			name = r.chapters[p.lesson]
		}
		if s.practiceAvailable(5) {
			s.variables[p.cancel] = 1
		}
		if p.displayed == 5 {
			s.variables[p.character] = 0
		}
	} else if m.confirming && (s.mapCardOffset() == 0 || key == "map:yes") {
		switch key {
		case "map:no":
			s.variables[m.cancel], m.confirming = 1, false
			s.buttonHover, s.buttonPress, s.dirty = "", "", true
			return s.step, nil
		case "map:yes":
			name = m.combined
		}
	} else if m.monster != nil && key != "map:system" {
		name = s.monsterChapter(key)
	} else if key == "map:system" {
		return s.openMenu("system")
	} else {
		if !s.bonusAvailable(key) {
			return s.step, nil
		}
		for _, bonus := range m.bonus {
			if bonus.key == key {
				name = bonus.chapter
				break
			}
		}
		for _, r := range m.routes {
			if r.key != key {
				continue
			}
			var index int32
			if len(r.chapters) > 1 {
				index = s.variables[r.sequence]
			}
			if index < 0 || int(index) >= len(r.chapters) {
				return s.fail(fmt.Errorf("GAME_SYS route %q has invalid sequence %d", key, index))
			}
			name = r.chapters[index]
			break
		}
	}
	if name == "" {
		return s.step, nil
	}
	if err := s.loadScript(name); err != nil {
		return s.fail(err)
	}
	if s.progress.product == "old-splash" {
		s.variables[5] = map[string]int32{"map:nanami":1, "map:minamo":2, "map:rin":3}[key]
	} else if s.progress.product == "old-ward" {
		if key == "map:skip" {
			if err := s.returnScript(); err != nil {
				return s.fail(err)
			}
		} else {
			s.calls = nil
		}
	}
	if s.mapCardOffset() > 0 && key != "map:yes" {
		s.variables[m.cancel] = 1
	}
	s.buttonHover, s.buttonPress = "", ""
	s.choosingRoute, m.confirming = false, false
	s.step, s.dirty = core.StepContinue, true
	return s.Run(4096)
}

func (s *Session) finishChapter() error {
	s.finishVoice()
	if s.menu.replaying {
		return s.finishReplay()
	}
	if !s.ready {
		s.step = core.StepFinished
		return nil
	}
	// A route ending returns to the title. Commit the ending flags before
	// resetting locals, so the next session can enter the combined route.
	if err := s.Checkpoint(); err != nil {
		return err
	}
	_, err := s.Start(0)
	return err
}
