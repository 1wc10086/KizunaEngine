package session

import (
	"fmt"
	"image"
	"sort"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

type mapPlace struct {
	ID    int
	Icon  int // flat form: system register controlling availability
	Hit   image.Rectangle
	Pin   image.Point
	Call  string
	Title string
}

type routeDot struct {
	At        image.Point
	Direction int
}

type mapRoute struct {
	ID, A, B int
	Dots     []routeDot
}

type roadMap struct {
	Places map[int]mapPlace
	Routes []mapRoute
	// Flat marks the five-field table used by VAL_G/ELF_TWIN_P and the older
	// SONIC_M release: "place,iconRegister,x,y,scenario". Every entry is an
	// icon button whose call target is edited by the script itself; the engine
	// does not write a result register for these tables.
	Flat bool
	// Dialect names the table layout that produced this map. "exec" is
	// EXECUTIVE's four-field conquest board; "flat" is the icon route; "graph"
	// is the :PLACE/:ROUTE road network.
	Dialect string
	// Exec keeps the conquest board's draw order. Each row becomes one icon at
	// a slot inside its rank group; availability comes from V800+id.
	Exec []execPlace
}

// execPlace is one EXECUTIVE "MAPCTRL" row: id,icon,rank,scenario. Field 0 is
// the record id (the original stores per-id arrays and gates the icon on
// V800+id); field 1 is the MPI icon index; field 2 is the rank group 1..3.
type execPlace struct {
	ID, Icon, Rank, Slot int
	Call                 string
}

// EXECUTIVE's conquest board uses ids 1..24 from MAP_COLOR's 24-colour table
// plus three fixed regions handled by L00461E74/L00462424.
const (
	execQuitID   = 25 // 探索を終了する (evBP1502)
	execStatusID = 26 // 攻略状況 (stat_base)
	execSummonID = 27 // 女幹部を呼び出す (evBP1501)
)

// execFixed mirrors the three unconditional blits in L004615EC: id 25 at
// (315,290), id 27 at (432,500) and the status plate (id 26) at (15,20).
var execFixed = []struct {
	ID   int
	X, Y int
	Icon int
}{
	{execQuitID, 315, 290, 13},
	{execSummonID, 432, 500, 12},
	{execStatusID, 15, 20, 14},
}

// parseRoadMap accepts the two MAPCTRL layouts shipped in this family.
//
// The graph form (:PLACE/:ROUTE) is used by FUURINKANZAN, INMU and VAL2:
//
//	:PLACE  id,x0,y0,x1,y1,pinX,pinY,script,title
//	:ROUTE  id,a,b,x,y,dir,x,y,dir...
//
// The flat form is used by SONIC_M and has no block headers at all:
//
//	1,144,371,322,syKW
//	...
//	:END
//
// The executable's flat loader (L00455460) parses five comma fields per row
// and terminates when the first character of a row is ':'. Its draw loop
// (L00455830) blits map_base1/2/3, loads mpi{n}1/mpi{n}2 for n=1..8, and
// L00455B6C hit-tests a 72x72 rectangle at the row's (x,y).
func parseRoadMap(data []byte) (roadMap, error) {
	rows := mapRecords(data)
	for _, row := range rows {
		switch {
		case strings.HasPrefix(row.Text, ":"):
			if n := strings.TrimPrefix(row.Text, ":"); isDecimalSection(n) {
				// BIKYAKU's three-step training table: :1/:2/:3 sections with
				// id,label,code rows. It has no icon board here.
				return roadMap{}, fmt.Errorf("marble: MAPCTRL training table has no route")
			}
			return parseRoadGraph(rows)
		case row.Text != "" && (row.Text[0] >= '0' && row.Text[0] <= '9' || row.Text[0] == '-'):
			return parseNumericMap(rows)
		}
	}
	return roadMap{}, fmt.Errorf("marble: MAPCTRL has no recognized records")
}

// isDecimalSection reports whether a ":" header is a plain number, as in
// BIKYAKU's :1/:2/:3 training sections. Graph blocks always spell a name.
func isDecimalSection(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, c := range name {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// parseNumericMap distinguishes the two numeric MAPCTRL layouts by field
// count: EXECUTIVE rows are id,icon,rank,scenario; VAL_G/ELF/SONIC rows are
// place,icon,x,y,scenario. A mixed table is rejected rather than guessed.
func parseNumericMap(rows []mapRecord) (roadMap, error) {
	for _, row := range rows {
		if strings.HasPrefix(row.Text, ":") || strings.EqualFold(row.Text, "*end") || strings.EqualFold(row.Text, "@end") {
			break
		}
		if row.Text == "" || strings.HasPrefix(row.Text, ";") {
			continue
		}
		switch n := len(fields(row.Text)); n {
		case 4:
			return parseExecMap(rows)
		case 5:
			return parseFlatMap(rows)
		default:
			return roadMap{}, fmt.Errorf("marble: malformed MAPCTRL record %d (fields=%d)", row.Line, n)
		}
	}
	return roadMap{}, fmt.Errorf("marble: MAPCTRL has no numeric map rows")
}

type mapRecord struct {
	Text string
	Line int
}

func mapRecords(data []byte) []mapRecord {
	var out []mapRecord
	for _, rec := range script.Records(data) {
		row := strings.TrimSpace(rec.Text)
		if row == "" || strings.HasPrefix(row, ";") {
			continue
		}
		out = append(out, mapRecord{Text: row, Line: rec.Line})
	}
	return out
}

func parseRoadGraph(rows []mapRecord) (roadMap, error) {
	out := roadMap{Places: make(map[int]mapPlace)}
	var block string
	usedRoutes := make(map[int]bool)
	for _, rec := range rows {
		row := rec.Text
		if strings.HasPrefix(row, ":") {
			block = strings.ToUpper(row)
			if block == ":END" {
				break
			}
			continue
		}
		f := fields(row)
		bad := fmt.Errorf("marble: malformed MAPCTRL record %d", rec.Line)
		read := func(n int) ([]int, bool) {
			if len(f) < n {
				return nil, false
			}
			x := make([]int, n)
			for i := range x {
				k, err := integer(f[i])
				if err != nil || k < 0 || k > 16384 {
					return nil, false
				}
				x[i] = k
			}
			return x, true
		}
		switch block {
		case ":PLACE":
			x, ok := read(7)
			if !ok || x[0] < 1 || x[0] > 29 || len(f) < 9 || x[1] > x[3] || x[2] > x[4] || x[3] >= stage.Width || x[4] >= stage.Height {
				return out, bad
			}
			if _, duplicate := out.Places[x[0]]; duplicate {
				return out, bad
			}
			out.Places[x[0]] = mapPlace{ID: x[0], Hit: image.Rect(x[1], x[2], x[3]+1, x[4]+1),
				Pin: image.Pt(x[5], x[6]), Call: f[7], Title: f[8]}
		case ":ROUTE":
			x, ok := read(len(f))
			if !ok || len(x) < 6 || (len(x)-3)%3 != 0 || len(x) > 63 || x[0] < 1 || x[0] > 99 || usedRoutes[x[0]] {
				return out, bad
			}
			route := mapRoute{ID: x[0], A: x[1], B: x[2]}
			for j := 3; j < len(x); j += 3 {
				if x[j] >= stage.Width || x[j+1] >= stage.Height || x[j+2] >= 16 {
					return out, bad
				}
				route.Dots = append(route.Dots, routeDot{image.Pt(x[j], x[j+1]), x[j+2]})
			}
			usedRoutes[route.ID] = true
			out.Routes = append(out.Routes, route)
		default:
			return out, bad
		}
	}
	if len(out.Places) == 0 || len(out.Routes) == 0 {
		return out, fmt.Errorf("marble: MAPCTRL has no road graph")
	}
	for _, route := range out.Routes {
		if out.Places[route.A].ID == 0 || out.Places[route.B].ID == 0 || route.A == route.B {
			return out, fmt.Errorf("marble: invalid MAPCTRL endpoints for route %d", route.ID)
		}
	}
	return out, nil
}

// 72 pixels is the flat table's click square; the executable compares both
// coordinates against "<pin> <= p < <pin>+72" (L00455B6C).
const flatMapHit = 72

// parseFlatMap reads SONIC_M's "place,register,x,y,scenario" rows. Field 1 is
// the S register whose bit gates the icon: the loader stores it at
// 5622276+4*placeId and the draw loop reads 5622280+4*placeId (S144..S151 in
// the shipped table). The mpi{N} artwork is indexed by the place id (1..8),
// not by record position.
func parseFlatMap(rows []mapRecord) (roadMap, error) {
	out := roadMap{Places: make(map[int]mapPlace), Flat: true, Dialect: "flat"}
	for _, rec := range rows {
		row := rec.Text
		if strings.HasPrefix(row, ":") || strings.EqualFold(row, "*end") || strings.EqualFold(row, "@end") {
			break
		}
		f := fields(row)
		if len(f) != 5 {
			return out, fmt.Errorf("marble: malformed flat MAPCTRL record %d", rec.Line)
		}
		id, err := integer(f[0])
		if err != nil || id < 1 || id > 8 {
			return out, fmt.Errorf("marble: flat MAPCTRL record %d has invalid place id", rec.Line)
		}
		if _, dup := out.Places[id]; dup {
			return out, fmt.Errorf("marble: duplicate flat MAPCTRL place %d", id)
		}
		icon, err := integer(f[1])
		if err != nil || icon < 0 || icon > 999 {
			return out, fmt.Errorf("marble: flat MAPCTRL place %d has invalid icon register", id)
		}
		x, err := integer(f[2])
		if err != nil || x < 0 || x > stage.Width-flatMapHit {
			return out, fmt.Errorf("marble: flat MAPCTRL place %d has invalid x", id)
		}
		y, err := integer(f[3])
		if err != nil || y < 0 || y > stage.Height-flatMapHit {
			return out, fmt.Errorf("marble: flat MAPCTRL place %d has invalid y", id)
		}
		if strings.TrimSpace(f[4]) == "" {
			return out, fmt.Errorf("marble: flat MAPCTRL place %d has no scenario", id)
		}
		out.Places[id] = mapPlace{ID: id, Icon: icon, Hit: image.Rect(x, y, x+flatMapHit, y+flatMapHit),
			Pin: image.Pt(x, y), Call: strings.TrimSpace(f[4])}
	}
	if len(out.Places) == 0 {
		return out, fmt.Errorf("marble: MAPCTRL has no map places")
	}
	return out, nil
}

// parseExecMap retains scenario IDs through 100. The 24-color hit sheet
// addresses display slots assigned from the active scenario IDs at runtime.
func parseExecMap(rows []mapRecord) (roadMap, error) {
	out := roadMap{Places: make(map[int]mapPlace), Dialect: "exec"}
	for _, rec := range rows {
		row := rec.Text
		if strings.HasPrefix(row, ":") || strings.EqualFold(row, "*end") || strings.EqualFold(row, "@end") {
			break
		}
		f := fields(row)
		if len(f) != 4 {
			return out, fmt.Errorf("marble: malformed conquest MAPCTRL record %d", rec.Line)
		}
		id, err := integer(f[0])
		if err != nil || id < 1 || id > 100 {
			return out, fmt.Errorf("marble: conquest MAPCTRL record %d has invalid place id", rec.Line)
		}
		icon, err := integer(f[1])
		if err != nil || icon < 1 || icon > 14 {
			return out, fmt.Errorf("marble: conquest MAPCTRL place %d has invalid icon %q", id, f[1])
		}
		rank, err := integer(f[2])
		if err != nil || rank < 1 || rank > 3 {
			return out, fmt.Errorf("marble: conquest MAPCTRL place %d has invalid rank %q", id, f[2])
		}
		if strings.TrimSpace(f[3]) == "" {
			return out, fmt.Errorf("marble: conquest MAPCTRL place %d has no scenario", id)
		}
		if _, dup := out.Places[id]; dup {
			return out, fmt.Errorf("marble: duplicate conquest MAPCTRL place %d", id)
		}
		call := strings.TrimSpace(f[3])
		out.Places[id] = mapPlace{ID: id, Icon: icon, Call: call}
		out.Exec = append(out.Exec, execPlace{ID: id, Icon: icon, Rank: rank, Call: call})
	}
	sort.Slice(out.Exec, func(i, j int) bool { return out.Exec[i].ID < out.Exec[j].ID })
	if len(out.Places) == 0 {
		return out, fmt.Errorf("marble: MAPCTRL has no conquest places")
	}
	return out, nil
}

// execSlotAt reproduces L004615EC placement: three ranks of two rows each, an
// 85 px pitch. Slots >= 4 fall into the second row of the rank.
func execSlotAt(rank, slot int) image.Point {
	switch rank {
	case 1:
		if slot >= 4 {
			return image.Pt(-100+85*slot, 90)
		}
		return image.Pt(196+85*slot, 15)
	case 2:
		if slot >= 4 {
			return image.Pt(-296+85*slot, 395)
		}
		return image.Pt(85*slot, 320)
	default:
		if slot >= 4 {
			return image.Pt(66+85*slot, 395)
		}
		return image.Pt(447+85*slot, 320)
	}
}

var mapBack = image.Rect(648, 543, 797, 600)

func (s *Session) openNativeMap(args string) error {
	if strings.EqualFold(strings.TrimSpace(args), "clr") {
		for i := 800; i < 900; i++ {
			s.vm.SetVar(fmt.Sprintf("V%03d", i), script.IntValue(0))
		}
		s.dirty()
		return nil
	}
	if s.isImage("TR_HITMAP") && s.isImage("TR_BASE1A") {
		return s.openTournamentTraining(args)
	}
	if s.isImage("TREE_CC") && s.isImage("TREE3C") {
		s.openPanel(panelWorldMap)
		s.ui.page = -1 // native pixel hit map, not the road graph
		s.ui.openedAt = s.clock.now
		return nil
	}
	if s.world.Places == nil {
		data, err := s.packs.Read(resource.Script, "mapctrl")
		if err != nil {
			return err
		}
		world, err := parseRoadMap(data)
		if err != nil {
			return err
		}
		s.world = world
	}
	if s.world.Dialect == "exec" {
		s.openPanel(panelWorldMap)
		return nil
	}
	if s.world.Flat {
		// Flat tables index every entry from its own call target; there is no
		// current-place register. Keep page at a non-negative sentinel so the
		// training-map painter is not selected.
		s.openPanel(panelWorldMap)
		s.ui.page = 0
		s.ui.openedAt = s.clock.now
		return nil
	}
	loc := s.reg("V900")
	if s.world.Places[loc].ID == 0 {
		return fmt.Errorf("marble: unknown MAPCTRL place %d", loc)
	}
	s.openPanel(panelWorldMap)
	s.ui.page = loc
	return nil
}

func (s *Session) mapNeighbor(r mapRoute) int {
	switch s.ui.page {
	case r.A:
		return r.B
	case r.B:
		return r.A
	}
	return 0
}

func (s *Session) finishMap(place int, target string) error {
	if target != "" {
		if err := s.vm.Call(target); err != nil {
			return err
		}
	}
	if !s.world.Flat {
		// The graph releases its selected place in V022 (V020 while the
		// training pixel map is active). Flat tables are script-driven and
		// must not receive an invented result register.
		reg := "V022"
		if s.ui.page < 0 {
			reg = "V020"
		}
		s.vm.SetVar(reg, script.IntValue(int64(place)))
	}
	s.dismissPanel()
	return nil
}

func (s *Session) clickWorldMap(pt image.Point) error {
	if s.world.Dialect == "exec" {
		return s.clickConquestMap(pt)
	}
	if s.ui.page < 0 {
		value, category := s.trainingHit(pt)
		if category != 0 {
			s.ui.index = category
			s.dirty()
			return nil
		}
		if value > 0 || value == 0 && s.ui.index != 0 {
			return s.finishMap(value, "")
		}
		return nil
	}
	if s.world.Flat {
		for _, id := range s.flatMapOrder() {
			place := s.world.Places[id]
			if s.reg(fmt.Sprintf("S%03d", place.Icon)) == 0 {
				continue
			}
			if pt.In(place.Hit) {
				return s.finishMap(id, place.Call)
			}
		}
		return nil
	}
	if pt.In(mapBack) {
		return s.finishMap(0, "")
	}
	for _, route := range s.world.Routes {
		id := s.mapNeighbor(route)
		place := s.world.Places[id]
		if id == 0 || !pt.In(place.Hit) {
			continue
		}
		s.vm.SetVar("V900", script.IntValue(int64(id)))
		visited := fmt.Sprintf("F%03d", 900+id)
		if s.reg(visited) != 0 {
			s.ui.page = id
			s.dirty()
			return nil
		}
		s.vm.SetVar(fmt.Sprintf("F%03d", 800+route.ID), script.IntValue(1))
		s.vm.SetVar(visited, script.IntValue(1))
		return s.finishMap(id, place.Call)
	}
	return nil
}

// flatMapOrder returns the native place ids in ascending order. Artwork and
// gating registers are keyed by place id (mpi{id}1/mpi{id}2 and S{icon}), so
// draw order is deterministic even if the table is reordered.
func (s *Session) flatMapOrder() []int {
	ids := make([]int, 0, len(s.world.Places))
	for id := range s.world.Places {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

func (s *Session) trainingHit(pt image.Point) (value, category int) {
	img, err := s.render.Image("TREE_CC")
	if err != nil || !pt.In(img.Bounds()) {
		return -1, 0
	}
	r, g, b, _ := img.At(pt.X, pt.Y).RGBA()
	// The hidden atlas is an RGB ID map, not an alpha mask. The executable
	// rounds each channel to multiples of 40 before switching on its color.
	q := func(x uint32) int { return (int(x>>8) + 19) / 40 * 40 }
	code := q(r)<<16 | q(g)<<8 | q(b)
	switch code {
	case 0xf0:
		if s.reg("F030") != 0 {
			return 0, 0
		}
	case 0x00f000:
		return -1, 2
	case 0xf00000:
		return -1, 1
	case 0x0000c8:
		return -1, 3
	}
	// First ID in each group is gated by F031, F034 or F038 respectively.
	var choice int
	var group int
	switch code {
	case 10485760, 7864320, 5242880:
		choice, group = (10485760-code)/2621440+1, 1
	case 40960, 30720, 20480, 10240:
		choice, group = (40960-code)/10240+4, 2
	case 160, 120, 80:
		choice, group = (160-code)/40+8, 3
	}
	if group != 0 && s.ui.index == group && s.reg(fmt.Sprintf("F%03d", 30+choice)) != 0 {
		return choice, 0
	}
	return -1, 0
}

func (s *Session) paintWorldMap(f *stage.Frame, pt image.Point) {
	f.Text = nil
	if s.world.Dialect == "exec" {
		s.paintConquestMap(f, pt)
		return
	}
	if s.ui.page < 0 {
		s.paintTrainingMap(f, pt)
		return
	}
	if s.world.Flat {
		s.paintFlatMap(f, pt)
		return
	}
	f.Scene.Background("MAP1")
	for _, route := range s.world.Routes {
		visited := s.reg(fmt.Sprintf("F%03d", 800+route.ID)) != 0
		id := s.mapNeighbor(route)
		if !visited && id == 0 {
			continue
		}
		active := id != 0 && pt.In(s.world.Places[id].Hit)
		for _, dot := range route.Dots {
			if active {
				y := dot.Direction * 12
				s.piece(f, "MAP_ARW", image.Rect(0, y, 16, y+12), dot.At)
			} else {
				s.piece(f, "MAP_BALL", image.Rect(0, 0, 16, 12), dot.At)
			}
		}
		if active {
			p := s.world.Places[id]
			s.piece(f, "MAP2", p.Hit, p.Hit.Min)
		}
	}
	for i, x := range [...]int{8, 43} {
		value := fmt.Sprintf("%d", max(0, s.reg(fmt.Sprintf("V%03d", 20+i))))
		for j, digit := range value {
			y := int(digit-'0') * 24
			s.piece(f, "MAP_NUM", image.Rect(0, y, 24, y+24), image.Pt(x, 401+j*25))
		}
	}
}

// paintFlatMap mirrors L00455830. The base sheet is chosen by S143, which
// GAMEMAIN sets to V900+1: <=1->map_base1, 2->map_base2, 3->map_base3.
// Each row's field 1 names the S register (144..151) whose bit the native
// drawing loop reads at 5622280+4*placeId; a zero slot hides its mpi icon.
// MPI sheets pack a 72 px color half and a 72 px coverage half, so only the
// masked color square is presented at the pin.
func (s *Session) paintFlatMap(f *stage.Frame, pt image.Point) {
	base := 1
	if v := s.reg("S143"); v >= 1 && v <= 3 {
		base = v
	}
	if name := fmt.Sprintf("MAP_BASE%d", base); s.isImage(name) {
		f.Scene.Background(name)
	}
	for _, id := range s.flatMapOrder() {
		place := s.world.Places[id]
		if s.reg(fmt.Sprintf("S%03d", place.Icon)) == 0 {
			continue
		}
		name := fmt.Sprintf("MPI%d1", place.ID)
		if pt.In(place.Hit) && s.isImage(fmt.Sprintf("MPI%d2", place.ID)) {
			name = fmt.Sprintf("MPI%d2", place.ID)
		}
		// MPI sheets pack a 72 px color half and a 72 px coverage half;
		// paintCoveredSheet presents the masked color half at the pin.
		s.paintCoveredSheet(f, name, place.Pin)
	}
	// MAP_ACT draws min(4, 4-S142) action buttons at x=664+26*i, y=530,
	// each a 24x24 logical cell of a 48x24 color+coverage sheet.
	if s.isImage("MAP_ACT") {
		n := max(0, min(4, 4-s.reg("S142")))
		for i := 0; i < n; i++ {
			s.paintCoveredSheet(f, "MAP_ACT", image.Pt(664+26*i, 530))
		}
	}
}

func (s *Session) paintTrainingMap(f *stage.Frame, pt image.Point) {
	_, hover := s.trainingHit(pt)
	age := max(0, s.clock.now-s.ui.openedAt)
	t := int(min(8, age/(30*time.Millisecond)))
	for i := 1; i <= 4; i++ {
		name := fmt.Sprintf("TREE%dA", i)
		if i == hover || i == s.ui.index {
			name = fmt.Sprintf("TREE%dB", i)
		}
		x := (i - 1) * 200
		x = 300 + (x-300)*t/8
		s.piece(f, name, image.Rect(0, 0, 200, 200), image.Pt(x, 226))
	}
	if s.ui.index >= 1 && s.ui.index <= 3 {
		value, _ := s.trainingHit(pt)
		for i := 1; i <= 4; i++ {
			k := [...]int{0, 0, 3, 7}[s.ui.index] + i
			if s.reg(fmt.Sprintf("F%03d", 30+k)) == 0 {
				continue
			}
			name := fmt.Sprintf("TREE%d-%dA", s.ui.index, i)
			if k == value {
				name = fmt.Sprintf("TREE%d-%dB", s.ui.index, i)
			}
			s.piece(f, name, image.Rect(0, 0, 136, 136), image.Pt((s.ui.index-1)*200+32, 55+(i-1)*136))
		}
	}
}

func (s *Session) mapClockActive() bool {
	return s.ui.kind == panelWorldMap && s.ui.page < 0 && s.clock.now-s.ui.openedAt <= 270*time.Millisecond
}
