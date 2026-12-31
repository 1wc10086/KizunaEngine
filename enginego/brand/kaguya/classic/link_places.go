package classic

import (
	"strconv"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// LINK3 的地点名是关联键，表的顺序与画面内按钮编号不同。
// 房间表按星期循环，魔法学校则按剧本的 days（不是日期）读十五列。
type placeEvent struct {
	days        uint16
	place, file string
}
type placeRow struct {
	name, normal, focus, preview, empty string
	x, y                                int
}
type linkPlaces struct {
	rooms            [3][]placeRow
	events           [4][]placeEvent
	items            []placeEvent
	marker, portrait [11]string
}
type placeView struct {
	masks, preview, portrait []*format.Image
}

func (p program) linkPlaces(cg uint32) *linkPlaces {
	t := &linkPlaces{}
	var calendar, base uint32
	var n, days, rows int
	switch cg {
	case 0x4d7b50:
		return p.hospitalPlaces()
	case 0x4e65f8:
		calendar, base, n, days, rows = 0x4f3030, 0x4f2f10, 6, 7, 9
		for j := range 4 {
			t.marker[j] = p.name(0x4f34a8 + uint32(j*8))
			t.portrait[j] = p.name(0x4f34ac + uint32(j*8))
		}
		for i := range 11 {
			a := 0x4f33f8 + uint32(i*16)
			b := p.at(a)
			if len(b) < 16 {
				return nil
			}
			k := num(b[12:])
			if k < 1 || k > 11 {
				return nil
			}
			btn := 0x4f321c + uint32(k*40)
			t.rooms[0] = append(t.rooms[0], placeRow{name: p.name(a), normal: p.name(btn), focus: p.name(btn + 4), empty: "イベントなし.scr", x: num(b[4:]), y: num(b[8:])})
		}
		t.rooms[0] = append(t.rooms[0], placeRow{name: "キャンセル", normal: p.name(0x4f321c), focus: p.name(0x4f3220), empty: "授業チェック.scr"})
	case 0x4cc410:
		calendar, base, n, days, rows = 0x4d0a38, 0x4d08a0, 5, 15, 7
		for phase := range 3 {
			table, buttons := uint32(0x4d5970), uint32(0x4d59e0)
			if phase != 0 {
				table, buttons = 0x4d5b48, 0x4d57e8
			}
			for i := range 9 {
				a, btn := table+uint32(i*12), buttons+uint32(i*40)
				t.rooms[phase] = append(t.rooms[phase], placeRow{name: p.name(a + 4), normal: p.name(btn + 4), focus: p.name(btn + 8), preview: p.name(a), empty: p.name(a + 8)})
			}
		}
	default:
		return nil
	}
	var masks [256]uint16
	for j := range rows {
		a := calendar + uint32(j*(days+1)*4)
		b := p.at(a)
		if len(b) < 4 {
			return nil
		}
		for d := range days {
			switch p.name(a + uint32(d*4+4)) {
			case "○":
				masks[b[0]] |= 1 << d
			case "×":
			default:
				return nil
			}
		}
	}
	read := func(a uint32) placeEvent {
		if b := p.at(a); len(b) > 0 {
			return placeEvent{masks[b[0]], p.name(a + 4), p.name(a + 8)}
		}
		return placeEvent{}
	}
	for i := range t.events {
		for j := range n {
			t.events[i] = append(t.events[i], read(base+uint32((i*n+j)*12)))
		}
	}
	if cg == 0x4cc410 {
		for j := range 14 {
			t.items = append(t.items, read(0x4d0990+uint32(j*12)))
		}
	}
	return t
}

func (t *linkPlaces) match(s *Session, room string, day int, home bool) (int, string) {
	if day < 0 || day >= 15 {
		return -1, ""
	}
	base := 15
	if home {
		base = 22
	}
	for who, list := range t.events {
		j := int(s.vars[base+who])
		if j >= 0 && j < len(list) && list[j].place == room && list[j].days&(1<<day) != 0 {
			return who, list[j].file
		}
	}
	if home {
		return -1, ""
	}
	// sub_443db0：職員室 + 綾フラグ(20)==0 + 四名完熟度全为2。
	if room == "職員室" && s.vars[20] == 0 && s.vars[15] == 2 && s.vars[16] == 2 && s.vars[17] == 2 && s.vars[18] == 2 {
		return 5, "綾　ルート①.scr"
	}
	// sub_444040：屋上 + 夕姫フラグ(19)==0 + 四名完熟度全为3。
	if room == "屋上" && s.vars[19] == 0 && s.vars[15] == 3 && s.vars[16] == 3 && s.vars[17] == 3 && s.vars[18] == 3 {
		return 4, "夕姫　ルート①.scr"
	}
	for j, v := range t.items {
		if room != v.place || v.days&(1<<day) == 0 {
			continue
		}
		reg, need := 0, 0
		if j < 8 {
			reg = [...]int{23, 22, 28, 26, 21, 27, 24, 25}[j]
		} else if j < 11 {
			reg, need = 29, (j-8)%3 // 鍵1 部件 1..3：等级 0..2 时对应表项
		} else {
			// 伪C 0x4435c9 起先要求 鍵1 == 3，再读 鍵2 < 3 查 0x4d0a14 表。
			if s.vars[29] != 3 {
				continue
			}
			reg, need = 30, (j-11)%3
		}
		if int(s.vars[reg]) == need {
			return 6, v.file
		}
	}
	return -1, ""
}

func (s *Session) openLinkPlaces() bool {
	if s.book == nil || s.book.places == nil {
		return false
	}
	t := s.book.places
	home := s.book.cg == 0x4e65f8
	phase, day, art := 0, int(s.vars[4])%7, "map画面"
	hospital := s.book.cg == 0x4d7b50
	var visits map[string]int
	if hospital {
		if s.vars[5] != 0 {
			phase = 1
		}
		art = [...]string{"map昼画面", "map夜画面"}[phase]
		visits = t.hospitalEvents(s, day, phase)
	} else if !home {
		day = min(14, int(s.vars[6]))
		if s.vars[5] != 0 {
			phase = 1
		} else if s.vars[4] == 6 {
			phase = 2
		}
		art = [...]string{"map午前ベース", "map午後ベース", "map午前ベース日"}[phase]
	}
	var layers [16]layer
	layers[0] = layer{group: "vrm", name: art}
	m := &placeView{}
	w := &storyMap{places: m}
	now := time.Now()
	for _, r := range t.rooms[phase] {
		normal, over := s.art(r.normal), s.art(r.focus)
		if normal == nil || over == nil {
			return false
		}
		who, file := -1, ""
		if hospital {
			if id, ok := visits[r.name]; ok {
				who = id
				if id >= 4 {
					file = t.items[id-4].file
				} else {
					file = t.events[id][s.vars[22+id]].file
				}
			}
		} else {
			who, file = t.match(s, r.name, day, home)
		}
		if file == "" {
			file = r.empty
		}
		if !s.vfs.HasEntry("scr.arc", file) {
			return false
		}
		var portrait *format.Image
		if who >= 0 {
			if home || hospital {
				portrait = s.art(t.portrait[who])
				if data, err := s.resource(t.marker[who], "vrm"); err == nil {
					if anim, err := format.DecodeANM(data); err == nil {
						layers[who+1] = layer{group: "vrm", name: t.marker[who], animation: anim, tried: true, start: now, dx: r.x, dy: r.y}
					}
				}
			} else {
				key := "map午前キャラ"
				if phase == 1 {
					key = "map午後キャラ"
				}
				key += [...]string{"1茜", "2葵", "3日", "4シ", "5夕", "6綾", "7ア"}[who]
				portrait = s.art(key)
				if who == 6 {
					if data, err := s.resource(key, "vrm"); err == nil {
						if anim, err := format.DecodeANM(data); err == nil && len(anim.Frames) > 0 {
							portrait = anim.Frames[0]
						}
					}
				}
			}
		}
		m.masks = append(m.masks, normal)
		m.preview = append(m.preview, s.art(r.preview))
		m.portrait = append(m.portrait, portrait)
		w.buttons = append(w.buttons, storyButton{normal: normal, over: over, who: who, file: file})
	}
	w.decor = s.mapStatus()
	s.replaceLayers(layers)
	s.world = w
	for i := range w.buttons {
		key := "choice:" + strconv.Itoa(i)
		it := m.target(i, key)
		w.buttons[i].item = it
		s.options = append(s.options, core.Choice{Name: t.rooms[phase][i].name, Value: int32(i)})
	}
	s.focus, s.down, s.step, s.dirty = "", false, core.StepAwaitChoice, true
	return true
}

func (s *Session) drawLinkPlaces() {
	w := s.world
	draw := func(im *format.Image) {
		if im != nil {
			s.stamp(im, im.OffsetX, im.OffsetY, 256)
		}
	}
	for _, im := range w.decor {
		draw(im)
	}
	for i, b := range w.buttons {
		if b.item.Key == s.focus {
			draw(b.over)
			draw(w.places.preview[i])
			draw(w.places.portrait[i])
		} else if s.book.cg == 0x4cc410 || (s.book.cg == 0x4e65f8 && i == len(w.buttons)-1) {
			draw(b.normal)
		}
	}
}

// 蒙版按原表顺序命中。CAPI 的矩形中心也必须能选中同一地点，
// 例如医院走廊的外接矩形跨过几间病房，正中心其实属于更衣室。
func (m *placeView) hit(x, y int) int {
	for i, im := range m.masks {
		u, v := x-im.OffsetX, y-im.OffsetY
		if u >= 0 && v >= 0 && u < im.Width && v < im.Height && im.Pix[(v*im.Width+u)*4+3] != 0 {
			return i
		}
	}
	return -1
}

func (m *placeView) target(index int, key string) core.TitleMenuItem {
	im := m.masks[index]
	x, y := im.OffsetX, im.OffsetY
	if m.hit(x+im.Width/2, y+im.Height/2) == index {
		return button(key, "", x, y, im.Width, im.Height)
	}
	// 仅在中心失效时求蒙版内部的最大正方形。单行保存上一行的结果，
	// 只在打开地图时计算一次。实际指针仍能点击整片不规则区域。
	row := make([]int, im.Width+1)
	left, top, side := x, y, 0
	for v := range im.Height {
		diagonal := 0
		for u := range im.Width {
			above := row[u+1]
			row[u+1] = 0
			if im.Pix[(v*im.Width+u)*4+3] != 0 && m.hit(x+u, y+v) == index {
				n := min(row[u], above, diagonal) + 1
				row[u+1] = n
				if n > side {
					left, top, side = x+u-n+1, y+v-n+1, n
				}
			}
			diagonal = above
		}
	}
	it := button(key, "", left, top, side, side)
	it.Enabled = side > 0
	return it
}

func (s *Session) placePointer(op uint32, x, y int32) (core.Step, error) {
	w := s.world
	hit := w.places.hit(int(x), int(y))
	key := ""
	if hit >= 0 {
		key = w.buttons[hit].item.Key
	}
	if op == 7 {
		key = ""
	}
	if key != s.focus {
		s.focus, s.dirty = key, true
	}
	if hit >= 0 && op == 3 {
		return s.Choose(uint32(hit))
	}
	if op == 4 && s.book.cg == 0x4e65f8 {
		return s.Choose(uint32(len(w.buttons) - 1))
	}
	return s.step, nil
}

func (s *Session) chooseLinkPlace(b storyButton) (core.Step, error) {
	if err := s.enter(b.file, false); err != nil {
		return s.fail(err)
	}
	s.world, s.options = nil, nil
	s.focus, s.down, s.step, s.dirty = "", false, core.StepContinue, true
	return s.step, nil
}
