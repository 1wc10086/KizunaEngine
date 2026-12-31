package classic

// 医院地图先查全局事件，再查道具和个人会话。sub_439e00 对整张地图分两遍
// 扫描，任一地点有集体事件时，其余地点只能触发对应时段的空事件。
func (p program) hospitalPlaces() *linkPlaces {
	t := &linkPlaces{}
	for j := range t.marker {
		t.marker[j] = p.name(0x4e5080 + uint32(8*j))
		t.portrait[j] = p.name(0x4e5084 + uint32(8*j))
	}
	for j := range 10 {
		addr := 0x4e50d8 + uint32(28*j)
		b := p.at(addr)
		if len(b) < 28 {
			return nil
		}
		for phase := range 2 {
			btn := le.Uint32(b[12+8*phase:])
			r := placeRow{name: p.name(addr), normal: p.name(btn + 4), focus: p.name(btn + 8), empty: p.name(addr + 16 + uint32(8*phase)), x: num(b[4:]), y: num(b[8:])}
			t.rooms[phase] = append(t.rooms[phase], r)
		}
	}
	var week [8]uint16
	for i := range week {
		for d := range 7 {
			switch p.name(0x4dd58c + uint32(i*32+d*4)) {
			case "○":
				week[i] |= 1 << d
			case "×":
			default:
				return nil
			}
		}
	}
	for j := range 31 {
		a := 0x4dd398 + uint32(j*16)
		b := p.at(a)
		if len(b) < 16 || b[0] < 'A' || b[0] > 'H' {
			return nil
		}
		v := placeEvent{week[b[0]-'A'], p.name(a + 8), p.name(a + 12)}
		if j < 24 {
			t.events[j/6] = append(t.events[j/6], v)
		} else {
			t.items = append(t.items, v)
		}
	}
	return t
}

func (t *linkPlaces) hospitalEvents(s *Session, day, phase int) map[string]int {
	out := make(map[string]int)
	if day < 0 || day >= 7 || len(t.items) != 7 {
		return out
	}
	group := [...]bool{
		phase != 0 && s.vars[26] == 3,
		s.vars[27] == 3,
		phase != 0 && s.vars[26] == 4 && s.vars[27] == 4 && s.vars[28] == 2,
		s.vars[26] == 4 && s.vars[27] == 4 && s.vars[28] == 3,
	}
	for j, ok := range group {
		v := t.items[j]
		if ok && v.days&(1<<day) != 0 {
			out[v.place] = j + 4
		}
	}
	if len(out) != 0 || phase != 0 {
		return out
	}
	for j, need := range [...]int32{2, 2, 1} {
		v := t.items[j+4]
		if s.vars[j+26] == need && v.days&(1<<day) != 0 {
			out[v.place] = j + 8
		}
	}
	for j, list := range t.events {
		n := int(s.vars[22+j])
		if n < 0 || n >= len(list) {
			continue
		}
		v := list[n]
		if _, occupied := out[v.place]; !occupied && v.days&(1<<day) != 0 {
			out[v.place] = j
		}
	}
	return out
}
