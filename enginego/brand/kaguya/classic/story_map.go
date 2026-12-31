package classic

import (
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 地图的下一个事件由原盘 PE 表和脚本寄存器共同决定。文件编号不连续，
// 有些事件还会反复进入同一个脚本，因此这里不使用 seen 或文件名递增。
type mapEvent struct {
	file         string
	place, phase int
}

type mapSprite struct{ x, y, w, h int }
type storyTables struct {
	cafe           *cafeCalendar
	dvd            *dvdSchedule
	first          *firstRail
	rail           *railwaySchedule
	events         [3][6][]mapEvent
	morning, night [24]string
	places         [22][4]int
	rects          map[int][]mapSprite
}

func (p program) spriteRows(table uint32, id, count int) []mapSprite {
	b := p.at(table + uint32(id*4))
	if len(b) < 4 {
		return nil
	}
	b = p.at(le.Uint32(b))
	var rows []mapSprite
	for len(b) >= 16 && len(rows) < count {
		x, y := num(b), num(b[4:])
		w, h := num(b[8:])-x, num(b[12:])-y
		if x < 0 || y < 0 || w < 1 || h < 1 || x+w > 4096 || y+h > 4096 {
			break
		}
		rows = append(rows, mapSprite{x, y, w, h})
		b = b[16:]
	}
	return rows
}

func (p program) storyTables(id uint32) *storyTables {
	if id == 0x46c0a0 {
		return p.cafeCalendar()
	}
	if id == 0x49aa80 {
		return p.dvdSchedule()
	}
	if id == 0x49c158 {
		return p.firstRailTables()
	}
	if id == 0x4a8790 {
		return p.railwayTables()
	}
	if id != 0x42da48 && id != 0x4a43b8 {
		return nil
	}
	t := &storyTables{rects: make(map[int][]mapSprite)}
	if id == 0x4a43b8 {
		for i, base := range [...]uint32{0x4a7c00, 0x4a7c58, 0x4a7ce8, 0x4a7ca0, 0x4a7d18, 0x4a7d50} {
			for j := range [...]int{11, 9, 6, 9, 7, 7}[i] {
				t.events[0][i] = append(t.events[0][i], mapEvent{file: p.name(base + uint32(j*8+4))})
			}
		}
		for j := range t.morning {
			t.morning[j] = p.name(0x4a7d88 + uint32(j*4))
			t.night[j] = p.name(0x4a7de8 + uint32(j*4))
		}
		for i := 137; i <= 163; i++ {
			t.rects[i] = p.spriteRows(0x4a3ee0, i, 2)
		}
		t.rects[137] = p.spriteRows(0x4a3ee0, 137, 10)
		return t
	}
	for route, base := range [...]uint32{0x432200, 0x432310, 0x432364} {
		counts := [3][5]int{{12, 10, 8, 0, 4}, {7, 4, 5, 4, 0}, {1, 1, 1, 1, 0}}
		for who, n := range counts[route] {
			row := p.at(base + uint32(who*4))
			if n == 0 || len(row) < 4 {
				continue
			}
			for j := range n {
				a := le.Uint32(row) + uint32(12*j)
				b := p.at(a)
				if len(b) >= 12 && num(b[4:]) >= 0 && num(b[4:]) < len(t.places) {
					t.events[route][who] = append(t.events[route][who], mapEvent{p.name(a), num(b[4:]), num(b[8:])})
				}
			}
		}
	}
	for i := range t.places {
		if b := p.at(0x431bc8 + uint32(i*32)); len(b) >= 16 {
			t.places[i] = [4]int{num(b), num(b[4:]), num(b[8:]), num(b[12:])}
		}
	}
	for k, n := range map[int]int{77: 10, 78: 1, 81: 69, 82: 10, 83: 5, 11: 2, 13: 10, 14: 12, 15: 6, 16: 1, 17: 2, 18: 2} {
		t.rects[k] = p.spriteRows(0x42c0a8, k, n)
	}
	return t
}

type storyButton struct {
	item         core.TitleMenuItem
	normal, over *format.Image
	place, who   int
	file         string
}
type storyMap struct {
	dungeon        bool
	schoolDay      bool
	direct         bool
	tune           int
	contract       bool
	wardrobe       *cafeWardrobe
	places         *placeView
	stationButtons []storyButton
	stationDecor   int
	stationOpen    bool
	sheet          *format.Image
	buttons        []storyButton
	decor          []*format.Image
	locations      [23][]storyButton
}

func (s *Session) mapPart(sheet *format.Image, id, frame, x, y int) *format.Image {
	r := s.book.story.rects[id]
	if frame < 0 || frame >= len(r) {
		return nil
	}
	v := r[frame]
	return cut(sheet, v.x, v.y, v.w, v.h, x, y)
}

func (s *Session) addMapButton(b storyButton, label string) {
	im := b.normal
	if im == nil {
		return
	}
	b.item = button("choice:"+strconv.Itoa(len(s.options)), "", im.OffsetX, im.OffsetY, im.Width, im.Height)
	s.options = append(s.options, core.Choice{Name: label, Value: int32(len(s.options))})
	s.world.buttons = append(s.world.buttons, b)
}
func (s *Session) worldItems() []core.TitleMenuItem {
	items := make([]core.TitleMenuItem, len(s.world.buttons))
	for i, b := range s.world.buttons {
		items[i] = b.item
	}
	return items
}
func (s *Session) drawWorld() {
	if s.world.places != nil {
		s.drawLinkPlaces()
		return
	}
	draw := func(im *format.Image) {
		if im != nil && len(im.Pix) != 0 {
			s.stamp(im, im.OffsetX, im.OffsetY, 256)
		}
	}
	for _, v := range s.world.decor {
		draw(v)
	}
	for _, b := range s.world.buttons {
		if s.focus == b.item.Key && b.over != nil {
			draw(b.over)
		} else {
			draw(b.normal)
		}
	}
	if w := s.world.wardrobe; w != nil {
		for _, m := range w.marks {
			draw(m)
		}
		draw(w.marker)
	}
}

func (s *Session) beginWorld(art, sheet string) {
	s.options, s.routes = nil, nil
	s.world = &storyMap{sheet: s.art(sheet)}
	var layers [16]layer
	layers[0] = layer{group: "bg_", name: art}
	s.replaceLayers(layers)
	s.step, s.dirty = core.StepAwaitChoice, true
}

func (s *Session) academyMap() error {
	t := s.book.story
	day := int(s.vars[20])
	if day < 0 || day >= len(t.morning) {
		return bad
	}
	// 事件脚本会写回时段及日程索引。每周的课堂脚本自行推进索引，不能再插入夜间事件。
	switch s.vars[6] {
	case 1, 2:
		s.vars[6] = 3
		if t.night[day] != "none" {
			return s.enter(t.night[day], false)
		}
		fallthrough
	case 3:
		s.vars[5]++
		s.vars[6] = 0
		return s.enter(t.morning[day], false)
	}
	s.beginWorld("bgmap", "vram03")
	w := s.world
	for i, pos := range [...][2]int{{175, 230}, {390, 240}, {593, 240}, {195, 465}, {380, 480}, {590, 480}} {
		// 原按钮表中第三、四项与脚本变量的顺序相反。
		n := int(s.vars[[...]int{7, 8, 10, 9, 11, 12}[i]])
		list := t.events[0][i]
		if n < 0 || n >= len(list) {
			continue
		}
		x, y := pos[0], pos[1]
		s.addMapButton(storyButton{normal: s.mapPart(w.sheet, 140+i, 0, x, y), over: s.mapPart(w.sheet, 140+i, 1, x, y), file: list[n].file}, list[n].file)
	}
	for i := range 6 {
		if s.vars[13+i] != 0 {
			w.decor = append(w.decor, s.mapPart(w.sheet, 158+i, 0, 21, 389+35*i))
		}
	}
	d := int(s.vars[5])
	x := 44
	if d >= 10 {
		w.decor = append(w.decor, s.mapPart(w.sheet, 137, d/10, 28, 18))
		x = 60
	}
	w.decor = append(w.decor, s.mapPart(w.sheet, 137, d%10, x, 18))
	if len(w.buttons) == 0 {
		return bad
	}
	return nil
}

func (s *Session) teacherMap() error {
	t := s.book.story
	day, phase, route := int(s.selectorBank[1]), int(s.selectorBank[2]), int(s.selectorBank[3])
	if route < 0 || route > 2 {
		return bad
	}
	if route < 2 && day >= 20 {
		return s.enter([...]string{"yu_baded", "hi_baded"}[route], false)
	}
	if route == 2 {
		phase = 4
	}
	s.beginWorld([...]string{"map01", "map01", "map02", "map03", "map04"}[max(0, min(4, phase))], "vram05")
	w := s.world
	for i, list := range t.events[route] {
		n := int(s.selArr[i])
		if route == 2 {
			n = 0
			if i < 3 && s.gunVisited&(1<<i) != 0 || i == 3 && s.gunVisited != 7 {
				continue
			}
		} else if day < 8 && i >= 3 {
			continue
		}
		if n < 0 || n >= len(list) || list[n].phase != phase {
			continue
		}
		e := list[n]
		w.locations[e.place] = append(w.locations[e.place], storyButton{place: e.place, who: i, file: e.file})
	}
	// 同一地点最多三人。空地点也可调查，交由 noplac00 按地点和时段推进。
	for pass := 0; pass < 2; pass++ {
		for i, r := range t.places {
			a := w.locations[i]
			if (len(a) == 0) != (pass == 1) || len(a) == 0 && route == 2 {
				continue
			}
			b := storyButton{place: i, who: -1, file: "noplac00"}
			frame := r[2]
			if len(a) > 0 {
				b = a[0]
				frame = r[3]
			}
			b.normal = s.mapPart(w.sheet, 81, frame, r[0], r[1])
			b.over = s.mapPart(w.sheet, 81, r[2]+2, r[0], r[1])
			s.addMapButton(b, b.file)
		}
	}
	w.decor = append(w.decor, s.mapPart(w.sheet, 83, phase, 149, 35), s.mapPart(w.sheet, 82, day%10, 54, 10))
	if day >= 10 {
		w.decor = append(w.decor, s.mapPart(w.sheet, 82, day/10, 12, 10))
	}
	if len(w.buttons) == 0 {
		return bad
	}
	return nil
}

func (s *Session) chooseWorld(i int) (core.Step, error) {
	w := s.world
	b := w.buttons[i]
	if w.contract {
		s.vars[0] = int32(i)
		s.world, s.options = nil, nil
		s.focus, s.down, s.dirty, s.step = "", false, true, core.StepContinue
		return s.step, nil
	}
	if w.dungeon {
		return s.stepDungeon(b.place)
	}
	if w.schoolDay && b.file == "" {
		if b.place == -1 {
			// 角色页的“戻る”只回到主地点地图，不推进 vars[5] 也不重抽随机日常事件。
			if err := s.schoolLocations(-1); err != nil {
				return s.fail(err)
			}
			return s.step, nil
		}
		if err := s.schoolDayMap(b.place); err != nil {
			return s.fail(err)
		}
		return s.step, nil
	}
	switch w.tune {
	case 1:
		s.vars[15] = int32(b.who)
		s.world, s.options = nil, nil
		s.focus, s.down, s.dirty, s.step = "", false, true, core.StepContinue
		return s.step, nil
	case 2:
		s.vars[18]--
		s.vars[19] = int32(b.place)
	}
	if w.direct || w.places != nil {
		return s.chooseLinkPlace(b)
	}
	if s.book.story.cafe != nil {
		return s.chooseCafe(b)
	}
	if s.book.story.dvd != nil {
		return s.chooseDVDMap(b)
	}
	if s.train != nil {
		return s.chooseTrain(b)
	}
	if s.book.story.rail != nil || s.book.story.first != nil {
		return s.chooseRailway(b)
	}
	if s.book.cg == 0x42da48 {
		if a := w.locations[b.place]; len(a) > 1 {
			w.buttons, s.options = nil, nil
			w.locations[b.place] = nil
			w.decor = append(w.decor, s.mapPart(w.sheet, 78, 0, 195, 113))
			for j, v := range a {
				x := 299 + (len(a)-1-2*j)*45
				v.normal = s.mapPart(w.sheet, 77, 2*v.who, x, 126)
				v.over = s.mapPart(w.sheet, 77, 2*v.who+1, x, 126)
				s.addMapButton(v, v.file)
			}
			s.dirty = true
			return s.step, nil
		}
		s.selectorBank[6] = int32(b.place)
		if b.who >= 0 {
			s.selectorBank[4] = int32(b.who)
			if s.selectorBank[3] == 2 && b.who < 3 {
				s.gunVisited |= 1 << b.who
			}
		}
	} else {
		s.vars[6] = 1
	}
	s.world, s.options = nil, nil
	if err := s.enter(b.file, false); err != nil {
		return s.fail(err)
	}
	s.step, s.dirty = core.StepContinue, true
	return s.step, nil
}

// 初回版把整个 0x20b0 字节的 VM 块从 engine+0x3fc0 复制到存档。
// +0x38..+0x6f 是地图局内状态，+0x70 开始是脚本名。跨周目的 7..26
// 选择器位于独立环境块，读档时必须保留当前环境，不能随剧情快照回滚。
func (s *Session) teacherSnapshot(p []byte, save bool) {
	if s.layout.size != 0x20b0 || len(p) != s.layout.size {
		return
	}
	field := func(off int, v *int32) {
		if save {
			le.PutUint32(p[off:], uint32(*v))
		} else {
			*v = int32(num(p[off:]))
		}
	}
	for j, off := range [...]int{0, 0x38, 0x3c, 0x40, 0x50, 0, 0x54} {
		if off != 0 {
			field(off, &s.selectorBank[j])
		}
	}
	for j, off := range [...]int{0x44, 0x4c, 0x48} {
		bit := uint8(1 << j)
		v := boolInt32(s.gunVisited&bit != 0)
		field(off, &v)
		if !save {
			s.gunVisited &^= bit
			if v == 1 {
				s.gunVisited |= bit
			}
		}
	}
	for j := range 6 {
		field(0x58+4*j, &s.selArr[j])
	}
}
