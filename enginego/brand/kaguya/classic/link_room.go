package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

// LINK3 有两种角色目录。一种是以 -1 结尾的短整数数组，另一种在
// 每个下标后另存一枚按钮指针。同一个事件也可能在不同角色页各出现一次。
type linkRoomLayout struct {
	groups       [][]int
	names        []string
	normal, over []string
}

func (p program) linkSceneLayout(c *catalog) *linkRoomLayout {
	var table uint32
	stride := 2
	r := &linkRoomLayout{normal: make([]string, c.total), over: make([]string, c.total)}
	switch c.cg {
	case 0x4e65f8:
		table, stride = 0x4ebe60, 8
		r.names = []string{"理央", "渚", "沙良", "天音", "その他"}
	case 0x4d7b50:
		table, stride = 0x4dce50, 8
		r.names = []string{"涼子", "舞", "鈴", "沙耶香", "その他"}
	case 0x49ed18:
		table = 0x4a2cdc
		r.names = []string{"瞳", "みちる", "葉月", "玲子", "その他"}
	case 0x4cc410:
		table = 0x4ce980
		r.names = []string{"茜", "葵", "日", "シ", "他"}
	case 0x51a3e0:
		table = 0x51ba08
		r.names = []string{"1", "2", "3", "4", "5", "6", "7"}
	case 0x4fd300:
		table = 0x4fdea4
		r.names = []string{"1", "2", "3", "4", "5", "6"}
	default:
		return nil
	}
	for j := range r.names {
		b := p.at(table + uint32(j*4))
		if len(b) < 4 {
			return nil
		}
		row := p.at(le.Uint32(b))
		var group []int
		for {
			if len(row) < 2 || len(group) > c.total {
				return nil
			}
			id := word(row)
			if id == 0xffff {
				break
			}
			if id >= c.total || len(row) < stride {
				return nil
			}
			var ptr uint32
			if stride == 8 {
				ptr = le.Uint32(row[4:])
			} else {
				v := p.at(c.replay + uint32(id*8+4))
				if len(v) < 4 {
					return nil
				}
				ptr = le.Uint32(v)
			}
			r.normal[id], r.over[id] = p.name(ptr), p.name(ptr+4)
			group = append(group, id)
			row = row[stride:]
		}
		r.groups = append(r.groups, group)
	}
	return r
}

func (s *Session) linkRoomPage(group, page int) {
	b, c := s.panel.room, s.book
	r := c.linkRoom
	if group < 0 || group >= len(r.names) || page < 0 {
		return
	}
	name := r.names[group]
	bg := ""
	cols, rows, x, y, dx, dy := 3, 4, 336, 117, 167, 100
	switch c.cg {
	case 0x4e65f8:
		bg = "再生モード" + name + strconv.Itoa(page+1)
	case 0x4d7b50:
		bg = "再生モード" + name
	case 0x49ed18:
		bg = "再生" + name
		x, y, dx, dy = 98, 67, 110, 80
	case 0x4cc410:
		bg = "再生bg" + name + strconv.Itoa(page+1)
		cols, rows, x, y, dx, dy = 2, 4, 332, 66, 140, 90
	case 0x51a3e0:
		bg = "sin_bg" + name + "1"
		cols, rows, x, y, dx, dy = 2, 3, 346, 102, 149, 95
	case 0x4fd300:
		bg = "cg_bg" + name
		cols, rows, x, y, dx, dy = 3, 2, 52, 107, 120, 90
	}
	size := cols * rows
	ids := r.groups[group]
	if page > 0 && page*size >= len(ids) {
		return
	}
	im := s.roomArt(b, bg)
	if im == nil {
		return
	}
	b.group, b.page = group, page
	b.items = nil
	b.hover = make(map[string]*format.Image)
	if b.base == nil {
		b.base = gfx.New(s.info.Width, s.info.Height)
	}
	b.base.Clear(0xff000000)
	put := func(v *format.Image, x, y int) {
		if v != nil {
			b.base.Blend(&gfx.Surface{W: v.Width, H: v.Height, Pix: v.Pix}, x, y, 256)
		}
	}
	put(im, 0, 0)
	// 原版回想底图只烘焙「回収率/達成率 + %」，数字是独立 .alp 位图精灵，此前漏画只剩 %。
	drawRate := func(prefix string, rate int, x [3]int, y int) {
		for j, d := range [...]int{100, 10, 1} {
			if rate < d && d != 1 {
				continue
			}
			put(s.slotArt(prefix+strconv.Itoa(rate/d%10)), x[j], y)
		}
	}
	rateOf := func(gids []int) int {
		n := 0
		for _, id := range gids {
			if id < len(c.unlocked) && c.unlocked[id] {
				n++
			}
		}
		rate := n * 100 / max(1, len(gids))
		if rate == 0 && n > 0 {
			rate = 1 // 原版 sub_42ff60/sub_43d960 等：有解锁但不足 1% 时显示 1
		}
		return rate
	}
	// 坐标数组按百/十/个位顺序，取自各作 PE 坐标表。
	switch c.cg {
	case 0x4e65f8, 0x4d7b50: // KATEONE sub_42ff60 / Nurse sub_42bf50
		drawRate("数％", rateOf(ids), [3]int{641, 672, 703}, 54)
	case 0x51a3e0: // Chijoku sub_43d960
		drawRate("cgno_", rateOf(ids), [3]int{517, 542, 567}, 0)
	case 0x4cc410: // Mahokoi sub_435120
		drawRate("％", rateOf(ids), [3]int{532, 550, 569}, 5)
	case 0x49ed18: // Dokidoki sub_413050：全％全局事件总率 + 個％当前角色组率
		allIDs := make([]int, len(c.unlocked))
		for i := range allIDs {
			allIDs[i] = i
		}
		drawRate("全％", rateOf(allIDs), [3]int{126, 139, 152}, 2)
		drawRate("個％", rateOf(ids), [3]int{179, 195, 211}, 22)
	case 0x4fd300: // Kyouin（当前菜单无回想入口，保留同版式兼容）
		drawRate("cgtno", rateOf(ids), [3]int{29, 49, 69}, 63)
	}
	add := func(key, asset string, x, y, w, h int) {
		var normal *format.Image
		// KATEONE 等版本把常态帧命名为 クリック、焦点帧为 重。
		// 底图只是背景，必须把常态帧打进 base，并把焦点帧留在 hover 层。
		if strings.HasSuffix(asset, "重") {
			normal = s.plate(strings.TrimSuffix(asset, "重") + "クリック")
		}
		over := s.plate(asset)
		if normal != nil {
			put(normal, normal.OffsetX, normal.OffsetY)
			if over == nil {
				over = normal
			}
		}
		if over != nil {
			b.hover[key] = over
			x, y, w, h = over.OffsetX, over.OffsetY, over.Width, over.Height
		} else if normal != nil {
			x, y, w, h = normal.OffsetX, normal.OffsetY, normal.Width, normal.Height
		}
		if w > 0 && h > 0 {
			b.items = append(b.items, button(key, "", x, y, w, h))
		}
	}
	for j, n := range r.names {
		key := "role:" + strconv.Itoa(j)
		switch c.cg {
		case 0x4e65f8, 0x4d7b50:
			add(key, "ボタン"+n+"重", 214+96*j, 13, 96, 40)
		case 0x49ed18:
			add(key, "ボタン"+n+"on1", 62+72*j, 441, 71, 39)
		case 0x4cc410:
			add(key, "", j*113, 450, 113, 30)
		case 0x4fd300:
			add(key, "", j*106, 0, 106, 30)
		}
	}
	switch c.cg {
	case 0x4e65f8, 0x4d7b50:
		back := "ボタン戻る重"
		if c.cg == 0x4d7b50 {
			back = "戻る重なり"
		}
		add("back", back, 706, 559, 73, 37)
		if page > 0 {
			add("prev", "ボタン前重", 285, 508, 131, 41)
		}
		if (page+1)*size < len(ids) {
			add("next", "ボタン次重", 654, 508, 132, 41)
		}
	case 0x49ed18:
		add("back", "ボタン戻るon1", 0, 441, 60, 39)
	case 0x4cc410:
		add("back", "", 567, 448, 70, 30)
		if page > 0 {
			add("prev", "再生p1-2", 502, 415, 13, 17)
		}
		if (page+1)*size < len(ids) {
			add("next", "再生p2-2", 530, 415, 13, 17)
		}
		for i := 1; i <= 2; i++ {
			k := "1"
			if i == page+1 {
				k = "2"
			}
			if v := s.plate("再生p" + strconv.Itoa(i) + "-" + k); v != nil {
				put(v, v.OffsetX, v.OffsetY)
			}
		}
	case 0x51a3e0:
		add("back", "", 308, 429, 122, 42)
		if group > 0 {
			add("role:"+strconv.Itoa(group-1), "", 351, 389, 93, 34)
		}
		if group+1 < len(r.groups) {
			add("role:"+strconv.Itoa(group+1), "", 534, 389, 93, 34)
		}
	case 0x4fd300:
		add("back", "", 577, 444, 57, 25)
	}
	for j, id := range ids[page*size:] {
		if j >= size {
			break
		}
		xx, yy := x+dx*(j%cols), y+dy*(j/cols)
		on := id < len(c.unlocked) && c.unlocked[id]
		k := "locked:" + strconv.Itoa(id)
		w, h := min(100, dx), min(75, dy)
		if on {
			k = "cell:" + strconv.Itoa(id)
			if v := s.roomPicture(b, r.normal[id]); v != nil {
				w, h = v.Width, v.Height
				put(v, xx, yy)
			}
			b.hover[k] = offsetCopy(s.roomPicture(b, r.over[id]), xx, yy)
		}
		it := button(k, "", xx, yy, w, h)
		it.Enabled = on
		b.items = append(b.items, it)
	}
	s.focus = ""
	s.dirty = true
}

// 再診察使用单独的十枚按钮。选项下标固定为角色×2+阶段，不能按已读数压缩。
func (s *Session) openClinicRoom() {
	c := s.book
	if c == nil || c.cg != 0x51a3e0 || s.vfs == nil {
		return
	}
	bg := s.art("sai_bg")
	if bg == nil {
		return
	}
	b := &sceneRoom{base: gfx.New(s.info.Width, s.info.Height), hover: make(map[string]*format.Image)}
	b.base.Blit(&gfx.Surface{W: bg.Width, H: bg.Height, Pix: bg.Pix}, 0, 0)
	n := 0
	for id, file := range c.entries {
		replay := clinicScript(file)
		if replay == "" {
			continue
		}
		if n >= 10 {
			break
		}
		stem := "sai_b" + strconv.Itoa(n)
		x, y := 45+(n%2)*278, 91+(n/2)*69
		n++
		if id >= len(c.unlocked) || !c.unlocked[id] || !s.vfs.HasEntry("scr.arc", replay) {
			continue
		}
		if im := s.art(stem); im != nil {
			key := "practice:" + strconv.Itoa(id)
			b.base.Blend(&gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}, x, y, 256)
			b.hover[key] = placed(s.art(stem+"on"), x, y)
			b.items = append(b.items, button(key, "", x, y, im.Width, im.Height))
		}
	}
	b.items = append(b.items, button("back", "", 0, 0, s.info.Width, 80))
	s.panel.room = b
}
