package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// 回想页的矩形编号来自各发行版的按钮指针表。只保留矩形，不让菜单持有整个 EXE。
type roomLayout struct {
	sheet                          string
	tabs                           []roomTab
	x, y, dx, dy, w, h, cols, rows int
	closeID, bx, by, lockID        int
	digitID, digitY                int
	digitX                         [3]int
	rects                          map[int][]mapSprite
}
type roomTab struct{ id, frame, x, y int }
type sceneRoom struct {
	event       *railwayRoom
	layout      *roomLayout
	sheet       *format.Image
	groups      [][]int
	items       []core.TitleMenuItem
	hover       map[string]*format.Image
	base        *gfx.Surface
	cache       map[string]*format.Image
	group, page int
}

// 缩略图与按钮帧在翻页往返时复用，避免每次重进页面都重新解压整张资源。
// false 也缓存，表示该版本/页面没有对应素材。
func (s *Session) roomArt(b *sceneRoom, name string) *format.Image {
	if b == nil || name == "" {
		return nil
	}
	if im, ok := b.cache[name]; ok {
		return im
	}
	im := s.art(name)
	if b.cache == nil {
		b.cache = make(map[string]*format.Image)
	}
	b.cache[name] = im
	return im
}
func (s *Session) roomPicture(b *sceneRoom, name string) *format.Image {
	if b == nil || name == "" {
		return nil
	}
	if im, ok := b.cache[name]; ok {
		return im
	}
	var im *format.Image
	if buf, err := s.resource(name, "vrm", "cgd"); err == nil {
		im = keyedPicture(buf, false)
	}
	if b.cache == nil {
		b.cache = make(map[string]*format.Image)
	}
	b.cache[name] = im
	return im
}
func offsetCopy(im *format.Image, x, y int) *format.Image {
	if im == nil {
		return nil
	}
	v := *im
	v.OffsetX, v.OffsetY = x, y
	return &v
}

func (p program) sceneLayout(id uint32) *roomLayout {
	r := &roomLayout{sheet: "vram01", w: 80, h: 60, cols: 5, rows: 5, dx: 84, dy: 78, x: 9, y: 49, bx: 582, by: 438, rects: make(map[int][]mapSprite)}
	var addr uint32
	side := func(first, n, x, y, delta int) {
		for i := range n {
			r.tabs = append(r.tabs, roomTab{first + i, 0, x, y + i*delta})
		}
	}
	switch id {
	case 0x42da48, 0x46c0a0:
		r.cols, r.rows, r.closeID, r.lockID = 4, 3, 11, 16
		if id == 0x42da48 {
			addr, r.sheet = 0x42c0a8, "vram02"
			r.x, r.y, r.dx, r.dy, r.w, r.h = 165, 93, 105, 100, 96, 72
			r.bx, r.by = 547, 411
			r.digitID, r.digitY, r.digitX = 13, 50, [3]int{497, 518, 539}
		} else {
			addr = 0x464780
			r.x, r.y, r.dx, r.dy, r.w, r.h = 135, 80, 120, 112, 112, 84
			r.bx, r.by = 569, 421
			// 原版 cosplay sub_41bb80/sub_41c570：回収率用 vram01 sprite 13 的 10 个 28x29 位图数字。
			r.digitID, r.digitY, r.digitX = 13, 414, [3]int{69, 95, 121}
		}
		for j := range 6 {
			x, y := 48, 90+24*j
			if id == 0x46c0a0 {
				x, y = 35, 82+43*j
			}
			r.tabs = append(r.tabs, roomTab{14, j * 2, x, y})
		}
		for k, n := range map[int]int{10: 1, 14: 12, 15: 6, 17: 2, 18: 2} {
			r.rects[k] = p.spriteRows(addr, k, n)
		}
	case 0x4a43b8:
		addr = 0x4a3ee0
		r.rects[220] = p.spriteRows(addr, 220, 1)
		r.x, r.y, r.dx, r.dy = 37, 115, 90, 85
		r.closeID, r.bx, r.by, r.lockID = 165, 702, 548, 195
		r.digitID, r.digitY, r.digitX = 221, 472, [3]int{638, 670, 704}
		for j := range 7 {
			x, y := 42+93*j, 28
			if j >= 3 {
				x, y = 42+93*(j-3), 66
			}
			r.tabs = append(r.tabs, roomTab{188 + j, 0, x, y})
		}
	case 0x49c158:
		addr, r.sheet, r.closeID, r.lockID = 0x496fc0, "vram02", 337, 393
		side(360, 7, 467, 55, 33)
		r.digitID = 396
	case 0x4a8790:
		addr, r.closeID, r.lockID = 0x4930d8, 149, 210
		side(177, 8, 467, 55, 33)
		r.digitID = 213
	case 0x49aa80:
		addr, r.closeID, r.lockID = 0x49a4b8, 284, 264
		r.x, r.y, r.rows, r.bx, r.by = 23, 66, 4, 546, 411
		side(232, 6, 446, 66, 44)
		// 原版 onnakyou_dvd sub_4234d0/sub_40c0a0：達成率用 sprite 265(0x109) 位图数字。
		r.digitID, r.digitY, r.digitX = 265, 420, [3]int{102, 119, 139}
	case 0x4a9618:
		addr, r.closeID, r.lockID = 0x4a4588, 233, 292
		r.x = 203
		side(263, 4, 26, 43, 76)
		// 原版 serina sub_42c1e0/sub_44fa00：sprite 293/294/295 共用同一 20x27 数字 rect 表。
		r.digitID, r.digitY, r.digitX = 293, 433, [3]int{82, 97, 112}
	default:
		return nil
	}
	if id == 0x49c158 || id == 0x4a8790 {
		r.digitY, r.digitX = 377, [3]int{537, 560, 582}
		r.rects[r.lockID-25] = p.spriteRows(addr, r.lockID-25, 2)
	}
	for _, v := range r.tabs {
		if r.rects[v.id] == nil {
			r.rects[v.id] = p.spriteRows(addr, v.id, 3)
		}
	}
	for _, k := range []int{r.closeID, r.lockID} {
		r.rects[k] = p.spriteRows(addr, k, 2)
	}
	if r.digitID != 0 {
		r.rects[r.digitID] = p.spriteRows(addr, r.digitID, 10)
	}
	return r
}

func (s *Session) openSceneRoom() {
	c := s.book
	if c != nil && c.linkRoom != nil {
		s.panel.room = &sceneRoom{}
		s.linkRoomPage(0, 0)
		if s.panel.room.base == nil {
			s.panel.room = nil
		}
		return
	}
	if c == nil || c.room == nil || len(c.entries) == 0 || len(c.replayGroup) != len(c.entries) {
		return
	}
	r := c.room
	b := &sceneRoom{layout: r, sheet: s.art(r.sheet), groups: make([][]int, len(r.tabs))}
	if b.sheet == nil || s.panel.background == nil {
		return
	}
	for i, g := range c.replayGroup {
		if g >= 0 && g < len(b.groups) {
			b.groups[g] = append(b.groups[g], i)
		}
	}
	s.panel.room = b
	s.scenePage(0, 0)
}

func (b *sceneRoom) part(id, frame, x, y int) *format.Image {
	v := b.layout.rects[id]
	if frame < 0 || frame >= len(v) {
		return nil
	}
	r := v[frame]
	return cut(b.sheet, r.x, r.y, r.w, r.h, x, y)
}

// 背景、缩略图和常态按钮仅在翻页时合成一次。指针移动只叠加焦点图。
func (s *Session) scenePage(group, page int) {
	b, c := s.panel.room, s.book
	if c.linkRoom != nil {
		s.linkRoomPage(group, page)
		return
	}
	r := b.layout
	size := r.cols * r.rows
	if group < 0 || group >= len(b.groups) || page < 0 || page > 0 && page*size >= len(b.groups[group]) {
		return
	}
	if c.cg == 0x4a43b8 && group != b.group {
		name := "bghscene" + [...]string{"sil", "alc", "siz", "lyr", "mil", "ecl", "oth"}[group]
		if im := s.art(name); im != nil {
			s.panel.background = im
		}
	}
	b.group, b.page = group, page
	b.items = nil
	b.hover = make(map[string]*format.Image)
	if b.base == nil {
		b.base = gfx.New(s.info.Width, s.info.Height)
	}
	b.base.Clear(0xff000000)
	put := func(im *format.Image) {
		if im != nil {
			b.base.Blend(&gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}, im.OffsetX, im.OffsetY, 256)
		}
	}
	put(s.panel.background)
	add := func(key string, id, frame, x, y int, selected bool) {
		normal := b.part(id, frame, x, y)
		if normal == nil {
			return
		}
		over := b.part(id, frame+1, x, y)
		// 有的按钮含画布外的透明边，命中矩形必须跟最终可见范围一致。
		width, height := min(normal.Width, b.base.W-x), min(normal.Height, b.base.H-y)
		if width <= 0 || height <= 0 {
			return
		}
		b.items = append(b.items, button(key, "", x, y, width, height))
		b.hover[key] = over
		if selected && over != nil {
			put(over)
		} else {
			put(normal)
		}
	}
	if c.cg == 0x42da48 && group < 5 {
		put(b.part(15, group, 43, 176))
	}
	if c.cg == 0x46c0a0 {
		put(b.part(15, group, 32, 79+43*group))
	}
	for j, v := range r.tabs {
		add("role:"+strconv.Itoa(j), v.id, v.frame, v.x, v.y, j == group)
	}
	add("back", r.closeID, 0, r.bx, r.by, false)
	if r.rows == 3 {
		px, nx, y := 234, 328, 409
		if c.cg == 0x46c0a0 {
			px, nx, y = 77, 100, 349
		}
		if page > 0 {
			add("prev", 18, 0, px, y, false)
		}
		if (page+1)*size < len(b.groups[group]) {
			add("next", 17, 0, nx, y, false)
		}
	}
	thumbs, unlocked := c.replayThumb, c.unlocked
	count := len(c.entries)
	if e := b.event; e != nil {
		thumbs = e.thumbs
		count = 0
		unlocked = make([]bool, len(thumbs))
		for j, v := range thumbs {
			if v != "" {
				count++
				unlocked[j] = c.railFlags[e.base+j*4]
			}
		}
	}
	if r.digitID != 0 {
		total := 0
		for _, v := range unlocked {
			if v {
				total++
			}
		}
		rate := total * 100 / max(1, count)
		for j, d := range [...]int{100, 10, 1} {
			if rate >= d || d == 1 {
				put(b.part(r.digitID, rate/d%10, r.digitX[j], r.digitY))
			}
		}
	}
	for j, id := range b.groups[group][page*size:] {
		if j >= size {
			break
		}
		x, y := r.x+j%r.cols*r.dx, r.y+j/r.cols*r.dy
		key := "cell:" + strconv.Itoa(id)
		unlocked := id < len(unlocked) && unlocked[id]
		if !unlocked {
			key = "locked:" + strconv.Itoa(id)
		}
		it := button(key, "", x, y, r.w, r.h)
		it.Enabled = unlocked
		b.items = append(b.items, it)
		if !unlocked {
			frame := 0
			if c.cg == 0x4a43b8 {
				frame = 1
			}
			if c.special != nil {
				put(b.part(r.lockID-25, 1, x, y))
			} else {
				put(b.part(r.lockID, frame, x, y))
			}
			continue
		}
		if id >= len(thumbs) {
			continue
		}
		if im := s.roomArt(b, thumbs[id]); im != nil {
			src := &gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
			if src.W != r.w || src.H != r.h {
				src = src.Scale(r.w, r.h, true)
			}
			b.base.Blit(src, x, y)
		}
		if c.special != nil {
			b.hover[key] = b.part(r.lockID, 0, x, y)
		}
		if c.cg == 0x4a43b8 {
			b.hover[key] = b.part(220, 0, x-20, y-2)
		}
		if r.rows == 3 {
			b.hover[key] = b.part(10, 0, x-(r.w-80)/8, y-(r.w-80)/8)
		}
	}
	s.focus = ""
	s.dirty = true
}
func (s *Session) sceneAction(key string) error {
	b := s.panel.room
	if s.panel.page == "clinic" {
		if raw, ok := strings.CutPrefix(key, "practice:"); ok {
			id, err := strconv.Atoi(raw)
			c := s.book
			if err == nil && id >= 0 && id < len(c.entries) && id < len(c.unlocked) && c.unlocked[id] {
				if file := clinicScript(c.entries[id]); file != "" {
					return s.startReplay(file, uint32(id))
				}
			}
		}
		return nil
	}
	switch key {
	case "next":
		s.scenePage(b.group, b.page+1)
	case "prev":
		s.scenePage(b.group, b.page-1)
	default:
		prefix, raw, ok := strings.Cut(key, ":")
		if !ok {
			return nil
		}
		i, err := strconv.Atoi(raw)
		if err != nil || i < 0 {
			return nil
		}
		switch prefix {
		case "role":
			s.scenePage(i, 0)
		case "cell":
			if b.event != nil {
				return s.railwayReplay(raw)
			}
			c := s.book
			if i < len(c.entries) && i < len(c.unlocked) && c.unlocked[i] {
				return s.startReplay(c.entries[i], uint32(i))
			}
		}
	}
	return nil
}
