package classic

import (
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

type mapPoint struct{ x, y int }
type clinicPlace struct {
	name, empty, highlight string
	origin, marker         mapPoint
	faces                  [2]mapPoint
}
type visit struct {
	place int
	file  string
	days  uint32
}
type clinicSchedule struct {
	places           [9]clinicPlace
	events           [5][9]visit
	portraits        [5]string
	normal, selected [5]string
	rows             [2]mapPoint
}

// sub_4401b0 按地点名关联事件。sub_440d40 的十行日历各有 30 个
// 指向○或×的指针，前 15 列是上午，后 15 列是下午，不能交替取列。
func (p program) clinicSchedule() *clinicSchedule {
	if p.name(0x523400) != "mapbg.bgd" || p.name(0x5231d8) != "map_p.vrm" {
		return nil
	}
	var table clinicSchedule
	places := make(map[string]int, 9)
	point := func(b []byte) mapPoint { return mapPoint{num(b), num(b[4:])} }
	for i := range table.places {
		a := uint32(0x5231e0 + 36*i)
		b := p.at(a)
		if len(b) < 36 {
			return nil
		}
		ptr := le.Uint32(b[4:])
		h := p.at(ptr)
		if len(h) < 40 {
			return nil
		}
		r := clinicPlace{name: p.name(a), empty: p.name(a + 32), highlight: p.name(ptr + 4), origin: point(h[28:]), marker: point(b[8:]), faces: [2]mapPoint{point(b[16:]), point(b[24:])}}
		if r.name == "" || !strings.HasSuffix(r.empty, ".scr") || !strings.HasSuffix(r.highlight, ".vrm") {
			return nil
		}
		for _, pt := range []mapPoint{r.origin, r.marker, r.faces[0], r.faces[1]} {
			if pt.x < 0 || pt.x >= 640 || pt.y < 0 || pt.y >= 480 {
				return nil
			}
		}
		places[r.name] = i
		table.places[i] = r
	}
	if len(places) != 9 {
		return nil
	}
	var days [10]uint32
	for j := range days {
		a := uint32(0x51d1b0 + 124*j)
		row := p.at(a)
		if len(row) < 124 || row[0] != byte('A'+j) {
			return nil
		}
		for d := 0; d < 30; d++ {
			switch p.name(a + 4 + uint32(d*4)) {
			case "○":
				days[j] |= 1 << d
			case "×":
			default:
				return nil
			}
		}
	}
	for i := range table.events {
		table.portraits[i] = p.name(0x5231b0 + uint32(i*4))
		table.normal[i] = p.name(0x523338 + uint32(i*40))
		table.selected[i] = p.name(0x52333c + uint32(i*40))
		for j := range table.events[i] {
			a := uint32(0x51cf90 + (i*9+j)*12)
			b := p.at(a)
			if len(b) < 12 || b[0] < 'A' || b[0] > 'J' {
				return nil
			}
			// 3、6 阶段由 34 号调用接管，地图表内的占位项不能作为脚本执行。
			name := p.name(a + 4)
			if name == "ダミー" {
				continue
			}
			loc, ok := places[name]
			file := p.name(a + 8)
			if !ok || !strings.HasSuffix(file, ".scr") {
				return nil
			}
			table.events[i][j] = visit{loc, file, days[b[0]-'A']}
		}
	}
	for i := range table.rows {
		b := p.at(0x523324 + uint32(8*i))
		if len(b) < 8 {
			return nil
		}
		table.rows[i] = point(b)
		if pt := table.rows[i]; pt.x < 0 || pt.x > 329 || pt.y < 0 || pt.y > 432 {
			return nil
		}
	}
	return &table
}

// prog_result 为零时只接受进入诊察阶段的角色。非零调用查询已登场角色。
// 返回值是角色原始下标，不能将过滤后的顺序写回脚本。
func clinicCandidate(vars map[int]int32) int32 {
	result := int32(-1)
	for i := range 5 {
		stage := vars[22+i]
		if stage == 0 || vars[17] == 0 && stage != 3 && stage != 6 {
			continue
		}
		if result >= 0 {
			return 5
		}
		result = int32(i)
	}
	return result
}

type clinicVisit struct {
	who   int
	file  string
	known bool
}
type clinicMap struct {
	visits [9][]clinicVisit
	masks  [9]*format.Image
	faces  [5]*format.Image
	rows   [2][2]*format.Image
	items  []core.TitleMenuItem
	place  int
}

// sub_4401b0/sub_440c90 的优先级：外层扫地点 0..8，内层扫角色 0..4，
// 每个地点只有两个槽位（两位 bitmask），先占先得；第三个及以后的角色
// 即使同日同地点也丢弃。sub_440d40 的日程按 day clamp 1..15 与
// vars[9]（dayz，非零为下午）查 30 列，上午 0..14 / 下午 15..29。
func (t *clinicSchedule) available(vars map[int]int32) [9][]clinicVisit {
	var out [9][]clinicVisit
	if t == nil {
		return out
	}
	day := min(15, max(1, int(vars[4]))) - 1
	if vars[9] != 0 {
		day += 15
	}
	if day < 0 || day >= 30 {
		return out
	}
	mask := uint32(1) << day
	for place := 0; place < len(out); place++ {
		slots := 0
		for who := 0; who < 5; who++ {
			stage := int(vars[22+who])
			if stage < 0 || stage >= len(t.events[who]) {
				continue
			}
			e := t.events[who][stage]
			if e.place != place || e.file == "" || e.days&mask == 0 {
				continue
			}
			// 两个槽位对应原版地点对象里的 1、2 号位；超出即舍弃。
			var bit int
			switch {
			case slots&1 == 0:
				bit = 1
			case slots&2 == 0:
				bit = 2
			default:
				continue
			}
			slots |= bit
			out[place] = append(out[place], clinicVisit{who, e.file, stage > 0})
		}
	}
	return out
}

func (s *Session) openClinicMap() bool {
	t := s.schedule
	if t == nil || !s.vfs.HasEntry("bgd.arc", "mapbg.bmp") {
		return false
	}
	m := &clinicMap{visits: t.available(s.vars), place: -1}
	for i, r := range t.places {
		m.masks[i] = s.art(r.highlight)
		if m.masks[i] == nil || !s.vfs.HasEntry("scr.arc", r.empty) {
			return false
		}
		for _, v := range m.visits[i] {
			if !s.vfs.HasEntry("scr.arc", v.file) {
				return false
			}
			if v.known {
				m.faces[v.who] = s.art(t.portraits[v.who])
			}
		}
	}
	s.town = m
	s.setClinicPlace(-1)
	var scene [16]layer
	scene[0] = layer{group: "bgd", name: "mapbg"}
	// 九个标记共用一份只读动画，同一个时钟，避免每帧解码或为每处复制帧。
	if b, err := s.resource("map_p", "vrm"); err == nil {
		if anim, err := format.DecodeANM(b); err == nil {
			scene[1] = layer{group: "vrm", name: "map_p", animation: anim, tried: true, start: time.Now()}
			for i, r := range t.places {
				scene[i+1] = scene[1]
				scene[i+1].dx, scene[i+1].dy = r.marker.x, r.marker.y
			}
		}
	}
	s.replaceLayers(scene)
	s.step = core.StepAwaitChoice
	return true
}

func (s *Session) setClinicPlace(place int) {
	m, t := s.town, s.schedule
	m.place = place
	s.focus, s.down = "", false
	s.dirty = true
	m.items = nil
	s.options = nil
	add := func(name string, x, y, w, h int) {
		i := len(m.items)
		m.items = append(m.items, button(fmt.Sprintf("choice:%d", i), name, x, y, w, h))
		s.options = append(s.options, core.Choice{Name: name, Value: int32(i)})
	}
	if place < 0 {
		for i, r := range t.places {
			im := m.masks[i]
			// 地点外接矩形互相重叠。宿主只接管图块中心，边缘由 Go 按原图 alpha 判定。
			add(r.name, r.origin.x+im.Width/2-8, r.origin.y+im.Height/2-8, 16, 16)
		}
		return
	}
	for i, v := range m.visits[place] {
		m.rows[i] = [2]*format.Image{s.art(t.normal[v.who]), s.art(t.selected[v.who])}
		pt := t.rows[i]
		name, _, _ := strings.Cut(v.file, "（")
		add(name, pt.x, pt.y, 311, 48)
	}
}

func (s *Session) chooseClinicPlace(i int) (core.Step, error) {
	m := s.town
	var file string
	if m.place >= 0 {
		file = m.visits[m.place][i].file
	} else {
		switch len(m.visits[i]) {
		case 2:
			s.setClinicPlace(i)
			return s.step, nil
		case 1:
			file = m.visits[i][0].file
		default:
			file = s.schedule.places[i].empty
		}
	}
	// 这些 SCR 由原 EXE 动态选取，多数没有 F-NAME 编号。交还脚本后由
	// next.scr 和诊察イベント.scr 设置下一时段，不在此处预增日期或角色进度。
	if err := s.enter(file, false); err != nil {
		return s.fail(err)
	}
	s.town = nil
	s.options = nil
	s.focus, s.down = "", false
	s.next = time.Time{}
	s.step = core.StepContinue
	s.dirty = true
	return s.step, nil
}

func (s *Session) clinicMapPointer(op uint32, x, y int32) (core.Step, error) {
	m := s.town
	if op == 4 && m.place >= 0 {
		s.setClinicPlace(-1)
		return s.step, nil
	}
	hit := -1
	for i, r := range m.items {
		if m.place >= 0 {
			if x >= r.X && y >= r.Y && uint32(x-r.X) < r.Width && uint32(y-r.Y) < r.Height {
				hit = i
				break
			}
			continue
		}
		pt := s.schedule.places[i].origin
		u, v := int(x)-pt.x, int(y)-pt.y
		im := m.masks[i]
		if u >= 0 && v >= 0 && u < im.Width && v < im.Height && im.Pix[(v*im.Width+u)*4+3] != 0 {
			hit = i
			break
		}
	}
	key := ""
	if hit >= 0 && (op == 0 || op == 1 || op == 6) {
		key = m.items[hit].Key
	}
	if s.focus != key {
		s.focus = key
		s.dirty = true
	}
	if op == 3 && hit >= 0 {
		return s.Choose(uint32(hit))
	}
	return s.step, nil
}
func (s *Session) drawClinicMap() {
	m, t := s.town, s.schedule
	for i, r := range t.places {
		if i == m.place || m.place < 0 && s.focus == m.items[i].Key {
			s.stamp(m.masks[i], r.origin.x, r.origin.y, 256)
		}
		for j, v := range m.visits[i] {
			if v.known {
				s.stamp(m.faces[v.who], r.faces[j].x, r.faces[j].y, 256)
			}
		}
	}
	if m.place >= 0 {
		for i, r := range m.items {
			im := m.rows[i][0]
			if s.focus == r.Key && m.rows[i][1] != nil {
				im = m.rows[i][1]
			}
			s.stamp(im, int(r.X), int(r.Y), 256)
		}
	}
}
