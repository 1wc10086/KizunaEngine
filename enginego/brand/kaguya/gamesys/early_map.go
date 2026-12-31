package gamesys

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// Earlier SceneMap tables pair a numbered chapter group with a local
// sequence counter. File jumps at the end of each chapter own all counter
// increments and the final transition into the individual scenario.
type earlyBoard struct {
	background string
	counters, art []string
	combined string
	endings []string
}

var earlyBoards = map[string]earlyBoard{
	"KA-065": {"menu_chara_bg", []string{"nam", "yom", "set", "hik"}, []string{"chara_sel_01", "chara_sel_02", "chara_sel_03", "chara_sel_04"}, "", nil},
	"KA-0071": {"map_bg", []string{"sio", "rio", "suz", "air"}, []string{"map_chara_sio", "map_chara_rio", "map_chara_suz", "map_chara_air"}, "", nil},
	"KA-0075": {"menu_chara_bg", []string{"kag", "mit", "hin"}, []string{"chara_sel_01", "chara_sel_02", "chara_sel_03"}, "", nil},
	"KA-0079": {"map_bg", []string{"iri", "cre", "aya", "eir"}, []string{"map_chara_iri", "map_chara_cre", "map_chara_aya", "map_chara_eir"}, "", nil},
	"KA-0081": {"menu_top", []string{"hon", "kan", "ren"}, []string{"bg_hon", "bg_kan", "bg_ren"}, "13_har_01", []string{"hon_a", "kan_a", "ren_a", "nin", "oya"}},
	"KA-0083": {"menu_chara_bg", []string{"kyo", "ain", "mam", "mih"}, []string{"chara_sel_01", "chara_sel_02", "chara_sel_03", "chara_sel_04"}, "", nil},
	"KA-0085": {"menu_bg", []string{"mom", "aya", "air"}, []string{"menu_mom", "menu_aya", "menu_air"}, "12_her_01", []string{"mom_a", "aya_a", "air_a", "sae"}},
	"KA-0087": {"map_bg", []string{"rin", "hik", "san", "man"}, []string{"map_chara_rin", "map_chara_hik", "map_chara_san", "map_chara_man"}, "", nil},
	"KA-0098": {"menu_bg_1", []string{"iro", "asa", "mah", "yuu"}, []string{"menu_iro", "menu_asa", "menu_mah", "menu_yuu"}, "10_har_01", []string{"iro_a", "asa_a", "mah_a", "yuu_a"}},
	"KA-0101": {"menu_bg", []string{"sak", "miy"}, []string{"menu_1", "menu_2"}, "07_har_01", []string{"sak_a", "miy_a", "iti_a"}},
	"KA-0111": {"menu_bg", []string{"sat", "tih"}, []string{"menu_sat", "menu_tih"}, "07_har_01", []string{"sat_a", "tih_a", "sor_a"}},
	"KA-0102": {"menu_bg.prs", []string{"min", "ren", "hut", "koy"}, []string{"menu_1", "menu_2", "menu_3", "menu_4"}, "", nil},
	"KA-0099": {"map_bg", []string{"har", "nar", "tug", "suz"}, []string{"map_chara_a", "map_chara_b", "map_chara_c", "map_chara_d"}, "", nil},
	"KA-0089": {"menu_bg", []string{"kya", "rei", "sio"}, []string{"menu_kya", "menu_rei", "menu_sio"}, "", nil},
	"KA-0095": {"map_bg", []string{"kok", "yut", "miy", "you"}, []string{"chara_sel_01", "chara_sel_02", "chara_sel_03", "chara_sel_04"}, "", nil},
	"KA-0093": {"menu_bg", []string{"mit", "miy", "suz"}, []string{"menu_mit", "menu_miy", "menu_suz"}, "", nil},
}

func (s *Session) prepareEarlyBoard(b earlyBoard) error {
	var bg tile
	var err error
	if strings.HasSuffix(b.background, ".prs") {
		raw, err := s.archives["parts"].Read("map/"+b.background)
		if err != nil {
			return err
		}
		bg.image, err = format.DecodeGameSysPicture(raw)
		if err != nil {
			return err
		}
		bg.rect = image.Rect(0, 0, bg.image.Width, bg.image.Height)
	} else {
		art, err := s.atlas("map/"+b.background+".ap3")
		if err != nil {
			return err
		}
		bg = art[0]
	}
	var m routeMap
	if s.progress.product == "KA-065" || s.progress.product == "KA-0083" {
		art, err := s.atlas("map/heart.ap3")
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		// Group zero is the placeholder. The original selects motion 1.
		for _, frame := range art {
			if frame.group == 1 {
				m.hearts = append(m.hearts, frame)
			}
		}
	}
	var buttons []menuButton
	scripts := s.archives["scr"].Names()
	slices.Sort(scripts)
	var hearts []tile
	if s.progress.product == "KA-0081" {
		hearts, err = s.atlas("map/heart_btn.ap3")
		if err != nil {
			return err
		}
	}
	for i, key := range b.counters {
		r := routeChoice{key: key, sequence: int32(slices.Index(s.progress.names, key+"_seq"))}
		r.chapters = boardChapters(s.progress.product, i, scripts)
		if len(r.chapters) == 0 || r.sequence < 0 {
			return fmt.Errorf("incomplete GAME_SYS route %s", key)
		}
		// Card artwork and progress indicators are indexed by the script counter.
		if s.progress.product == "KA-0081" {
			// The cards share pixels, but each column owns its placement.
			r.meter = slices.Clone(hearts)
			for j := range r.meter {
				r.meter[j].x += 14 + 340*i
				r.meter[j].y += 12
			}
			frames := [3][5]int{{1, 1, 2, 3, 2}, {1, 2, 3, 4, 5}, {1, 2, 1, 3, 4}}
			var cards [6][]tile
			for _, n := range frames[i] {
				if cards[n] == nil {
					cards[n], err = s.atlas(fmt.Sprintf("map/%s%02d.ap3", b.art[i], n))
					if err != nil {
						return err
					}
				}
				r.cards = append(r.cards, cards[n])
			}
		} else if s.progress.product == "KA-0111" {
			for j := range r.chapters {
				card, err := s.atlas(fmt.Sprintf("map/%s%d.ap3", b.art[i], j+1))
				if err != nil {
					return err
				}
				r.cards = append(r.cards, card)
			}
		} else {
			art, err := s.atlas("map/"+b.art[i]+".ap3")
			if err != nil {
				return err
			}
			switch s.progress.product {
			case "KA-0085":
				r.meter, err = s.atlas("map/"+b.art[i]+"_star.ap3")
				if err != nil {
					return err
				}
			case "KA-0089", "KA-0099":
				// Local sprites have offsets within a cell of the board.
				for j := range art {
					if s.progress.product == "KA-0089" {
						art[j].x += 83 + 135*i
						art[j].y += 119
					} else {
						// The four markers belong to distinct landmarks on
						// map_bg, with transparent padding inside each atlas.
						at := [...]image.Point{{155,199},{615,90},{395,409},{944,262}}[i]
						art[j].x += at.X
						art[j].y += at.Y
					}
				}
			}
			r.cards = [][]tile{art}
		}
		m.routes = append(m.routes, r)
		buttons = append(buttons, menuButton{key: key, states: r.cards[0]})
	}
	if b.combined != "" {
		raw, err := s.archives["scr"].Read("globalvalue.tbl")
		if err != nil {
			return err
		}
		var names []string
		for _, line := range bytes.Split(raw, []byte("\r\n")) {
			names = append(names, format.GameSysString(line))
		}
		for _, key := range b.endings {
			index := slices.Index(names, "%"+key+"_end")
			if index < 0 || index >= len(s.progress.global) {
				return fmt.Errorf("missing GAME_SYS ending %s", key)
			}
			m.endings = append(m.endings, int32(index))
		}
		m.cancel = int32(slices.Index(s.progress.names, "harem_cancel_fg"))
		for _, name := range scripts {
			if strings.HasPrefix(name, b.combined) {
				m.combined = name
				break
			}
		}
		if m.cancel < 0 || m.combined == "" {
			return fmt.Errorf("incomplete GAME_SYS combined scenario")
		}
		background := "menu_har_bg"
		options := []string{"gohar_verify_yes", "gohar_verify_no"}
		switch s.progress.product {
		case "KA-0085":
			background, options = "menu_bg_har", []string{"menu_har", "menu_skip"}
			top, err := s.atlas("map/menu_top.ap3")
			if err != nil {
				return err
			}
			m.decor = append(m.decor, top[0])
		case "KA-0081":
			// CMapView inserts a fourth card above the three columns.
			// Choosing a column dismisses the offer for this playthrough.
			background, options = "", []string{"bg_har"}
		}
		if background != "" {
			art, err := s.atlas("map/" + background + ".ap3")
			if err != nil {
				return err
			}
			m.prompt = art[0]
		}
		for i, option := range options {
			art, err := s.atlas("map/" + option + ".ap3")
			if err != nil {
				return err
			}
			key := []string{"map:yes", "map:no"}[i]
			m.answers = append(m.answers, menuButton{key: key, states: art})
		}
	}
	if s.progress.product == "KA-0093" || s.progress.product == "KA-0089" {
		buttons, err = s.earlyBonusRoutes(&m, scripts, buttons)
		if err != nil {
			return err
		}
	}
	if s.progress.product == "KA-0089" {
		board, err := s.atlas("map/menu_board.ap3")
		if err != nil {
			return err
		}
		m.underlay = board[0]
	}
	sys, err := s.atlas("adv/sys_button.ap3")
	if err != nil {
		return err
	}
	s.mapBackground, s.routeMap = bg, m
	s.mapButtons = append(buttons, menuButton{key: "map:system", states: sys})
	return nil
}

func (s *Session) mapCardOffset() int {
	m := &s.routeMap
	if m.confirming && s.progress.product == "KA-0081" && len(m.answers) != 0 {
		return m.answers[0].states[0].rect.Dy()
	}
	return 0
}

// Compute the current card on demand. Slot previews share immutable atlases
// with the session, but must not change its active button or hit rectangle.
func (s *Session) currentMapButtons() []menuButton {
	if s.routeMap.practice != nil {
		return s.practiceButtons()
	}
	if len(s.routeMap.routes) == 0 || len(s.routeMap.routes[0].cards) == 0 {
		return s.mapButtons
	}
	buttons := slices.Clone(s.mapButtons)
	for i, r := range s.routeMap.routes {
		index := max(0, min(int(s.variables[r.sequence]), len(r.cards)-1))
		buttons[i].states = r.cards[index]
		if dy := s.mapCardOffset(); dy > 0 {
			// Slot previews share the original card slices with the live map.
			buttons[i].states = slices.Clone(buttons[i].states)
			for j := range buttons[i].states {
				t := &buttons[i].states[j]
				t.y += dy
				t.rect.Max.Y = max(t.rect.Min.Y, min(t.rect.Max.Y, t.rect.Min.Y+s.mapBackground.rect.Dy()-t.y))
			}
		}
	}
	if m, ok := chapterMaps[s.progress.product]; ok && len(s.routeMap.routes) == len(m.rooms) {
		s.placeChapterMarkers(m, buttons)
	}
	for i := range s.routeMap.bonus {
		b := &buttons[len(s.routeMap.routes)+i]
		if b.key == "har" && !s.bonusAvailable(b.key) {
			return append(buttons[:len(s.routeMap.routes)], buttons[len(buttons)-1])
		}
		if !s.bonusAvailable(b.key) && len(b.states) >= 3 {
			b.states = b.states[2:3]
		}
	}
	return buttons
}

// KA-0093 has two single-file routes in addition to the three sequence
// counters. CMapView (0x457410) checks four ending flags for nat, then
// nat_end for tru. Recheck them on each map entry and on direct dispatch
// because loading a slot does not roll back global completion flags.
type bonusRoute struct {
	key, chapter string
	required []int32
}

func (s *Session) bonusAvailable(key string) bool {
	for _, bonus := range s.routeMap.bonus {
		if bonus.key == key {
			if key == "har" && s.variables[s.routeMap.cancel] != 0 {
				return false
			}
			for _, index := range bonus.required {
				if s.progress.global[index] == 0 {
					return false
				}
			}
		}
	}
	return true
}

func (s *Session) earlyBonusRoutes(m *routeMap, scripts []string, buttons []menuButton) ([]menuButton, error) {
	raw, err := s.archives["scr"].Read("globalvalue.tbl")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range bytes.Split(raw, []byte("\r\n")) {
		names = append(names, format.GameSysString(line))
	}
	type gate struct {
		key, prefix string
		flags []string
	}
	gates := []gate{
		{"nat", "08_nat_01", []string{"%mit_a_end", "%miy_a_end", "%suz_a_end", "%har_end"}},
		{"tru", "10_tru_01", []string{"%nat_end"}},
	}
	if s.progress.product == "KA-0089" {
		// CMapView::0x455610 checks four global endings and the local
		// cancellation flag before creating the fourth map card.
		m.cancel = int32(slices.Index(s.progress.names, "harem_cancel_fg"))
		if m.cancel < 0 {
			return nil, fmt.Errorf("missing GAME_SYS cancellation flag")
		}
		gates = []gate{{"har", "12_har_01", []string{"%kya_a_end", "%rei_a_end", "%sio_a_end", "%mik_end"}}}
	}
	for _, spec := range gates {
		r := bonusRoute{key: spec.key}
		for _, flag := range spec.flags {
			index := slices.Index(names, flag)
			if index < 0 || index >= len(s.progress.global) {
				return nil, fmt.Errorf("missing GAME_SYS ending %s", flag)
			}
			r.required = append(r.required, int32(index))
		}
		for _, name := range scripts {
			if strings.HasPrefix(name, spec.prefix) && strings.HasSuffix(name, ".scr") {
				r.chapter = name
				break
			}
		}
		if r.chapter == "" {
			return nil, fmt.Errorf("missing GAME_SYS chapter %s", spec.prefix)
		}
		art, err := s.atlas("map/menu_"+r.key+".ap3")
		if err != nil {
			return nil, err
		}
		m.bonus = append(m.bonus, r)
		buttons = append(buttons, menuButton{key: r.key, states: art})
	}
	return buttons, nil
}

// KA-065 and KA-0071 interleave the four heroines in a shared chapter
// group. Their individual scenarios begin only after the final common
// event. Keep these IDs explicit so a missing file cannot shift a route.
func boardChapters(product string, actor int, scripts []string) []string {
	group := actor + 2
	var rows []int
	switch product {
	case "KA-0075", "KA-0079":
		group++
	case "KA-065":
		rows = []int{11, 19, 23}
	case "KA-0071":
		rows = []int{8, 14, 20, 25}
	}
	var chapters []string
	if rows != nil {
		for _, row := range rows {
			prefix := fmt.Sprintf("02_kyo_%02d", row+actor)
			pos, _ := slices.BinarySearch(scripts, prefix)
			if pos == len(scripts) || !strings.HasPrefix(scripts[pos], prefix) || !strings.HasSuffix(scripts[pos], ".scr") {
				return nil
			}
			chapters = append(chapters, scripts[pos])
		}
		return chapters
	}
	prefix := fmt.Sprintf("%02d_", group)
	for _, f := range scripts {
		if strings.HasPrefix(f, prefix) && strings.HasSuffix(f, ".scr") {
			chapters = append(chapters, f)
		}
	}
	return chapters
}
