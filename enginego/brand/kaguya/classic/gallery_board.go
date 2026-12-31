package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// 同一张底图的表情差分共用一个缩略图。编号始终指向原目录，
// 不因解锁顺序、页签或缩略图缺失而改变 env.ini 中的位序。
type galleryGroup struct {
	mount                   albumMount
	print, over             *gfx.Surface
	first, available, total int
}
type galleryPage struct {
	art         string
	tab, number int
	groups      []galleryGroup
}
type galleryBoard struct {
	early                          *earlyGallery
	cols, rows, x, y, dx, dy, w, h int
	right, bottom, size            int
	digits                         string
	pages                          []galleryPage
	index                          int
	cache                          *gfx.Surface
	// 原版 WFL/LIN2 相册用 vram 图集切片的固定槽位数字，不经过 Flutter TextRun。
	rateDigits [10]*format.Image
	rateX      [3]int
	rateY      int
	rateFixed  bool
}

func (s *Session) makeBoard() *galleryBoard {
	p := &s.panel
	if p.album != nil || p.background == nil || len(p.images) == 0 {
		return nil
	}
	if s.book != nil && (s.book.cg == adv02Table || s.book.cg == adv03Table) {
		return s.earlyBoard()
	}
	b := &galleryBoard{}
	var tabs []string
	grid := func(c, r, x, y, dx, dy, w, h int) {
		b.cols, b.rows, b.x, b.y, b.dx, b.dy, b.w, b.h = c, r, x, y, dx, dy, w, h
	}
	rate := func(x, y, z int, key string) { b.right, b.bottom, b.size, b.digits = x, y, z, key }
	switch s.ui.gallery {
	case "cgモード理央1", "cgモード涼子1":
		grid(3, 4, 336, 117, 167, 100, 100, 75)
		rate(733, 103, 32, "数％")
		tabs = []string{"理央", "渚", "沙良", "天音", "その他"}
		if s.ui.gallery == "cgモード涼子1" {
			tabs = []string{"涼子", "舞", "鈴", "沙耶香", "その他"}
		}
	case "ｃｇm玲子1":
		grid(3, 4, 98, 67, 110, 80, 80, 60)
		rate(161, 16, 12, "全％")
		tabs = []string{"瞳", "みちる", "葉月", "玲子", "その他"}
	case "鑑賞bg茜1":
		grid(2, 4, 44, 60, 140, 90, 94, 70)
		rate(590, 30, 22, "％")
		tabs = []string{"茜", "葵", "日", "シ", "他"}
	case "cgk_bg11":
		grid(2, 3, 346, 102, 149, 95, 103, 75)
		rate(592, 53, 24, "cgno_")
		tabs = []string{"es1", "es2", "es3", "es4", "es5", "es6", "es7"}
	case "cg_bg1":
		grid(3, 2, 52, 107, 120, 90, 100, 75)
		rate(90, 89, 16, "cgtno")
		tabs = []string{"1", "2", "3", "4", "5", "6"}
	case "bgcgsil":
		grid(5, 5, 37, 115, 90, 85, 80, 60)
		rate(742, 520, 18, "")
		tabs = []string{"sil", "alc", "siz", "lyr", "mil", "ecl", "oth"}
	case "bgcg":
		grid(6, 4, 41, 77, 94, 78, 80, 60)
		rate(156, 451, 18, "")
	case "cg", "cgbg":
		b.right, b.bottom, b.size, _ = s.ratePosition()
		grid(6, 4, 46, 62, 94, 78, 80, 60)
		if s.ui.gallery == "cg" {
			grid(5, 4, 165, 99, 88, 77, 80, 60)
		}
		if b.right == 129 {
			grid(5, 5, 157, 52, 95, 77, 80, 60)
		}
	case "album1":
		grid(5, 4, 50, 46, 115, 92, 100, 75)
		rate(544, 463, 24, "")
	case "alb_bg":
		grid(6, 4, 48, 90, 93, 79, 80, 60)
		rate(580, 58, 18, "")
	default:
		return nil
	}
	buckets := make([][]galleryGroup, max(1, len(tabs)))
	var groups []galleryGroup
	seen := map[string]int{}
	for n, v := range p.images {
		key := v.Name
		if s.book != nil {
			if n < len(s.book.thumbs) && s.book.thumbs[n] != "" {
				key = s.book.thumbs[n]
			} else if strings.HasPrefix(key, "e_") && len(key) > 5 {
				key = key[:len(key)-1]
			}
		}
		k, found := seen[key]
		if !found {
			k = len(groups)
			seen[key] = k
			groups = append(groups, galleryGroup{first: n})
		}
		g := &groups[k]
		if v.Unlocked {
			if g.available == 0 {
				g.first = n
			}
			g.available++
		}
		g.total++
	}
	// 只有角色表恰好覆盖所有缩略图时才接纳，改版程序缺表时仍可按目录浏览。
	if s.book != nil && len(s.book.order) == len(tabs) && len(tabs) > 0 {
		used := make([]bool, len(groups))
		count := 0
		for j, indices := range s.book.order {
			for _, k := range indices {
				if k < 0 || k >= len(groups) || used[k] {
					continue
				}
				used[k] = true
				count++
				buckets[j] = append(buckets[j], groups[k])
			}
		}
		if count != len(groups) {
			clear(buckets)
			buckets[0] = groups
		}
	} else {
		for _, g := range groups {
			j := 0
			if len(tabs) > 0 {
				j = len(tabs) - 1
				for k, t := range tabs {
					if strings.Contains(p.images[g.first].Name, t) {
						j = k
						break
					}
				}
			}
			buckets[j] = append(buckets[j], g)
		}
	}
	for j, list := range buckets {
		for k := 0; len(list) > 0; k++ {
			art := s.ui.gallery
			num := strconv.Itoa(k + 1)
			switch art {
			case "cgモード理央1", "cgモード涼子1":
				art = "cgモード" + tabs[j] + num
			case "ｃｇm玲子1":
				art = "ｃｇm" + tabs[j] + num
			case "鑑賞bg茜1":
				art = "鑑賞bg" + tabs[j] + num
			case "cgk_bg11":
				art = "cgk_bg" + strconv.Itoa(j+1) + num
			case "cg_bg1":
				art = "cg_bg" + tabs[j]
			case "bgcgsil":
				art = "bgcg" + tabs[j]
			case "album1":
				art = "album2"
			}
			count := min(len(list), b.cols*b.rows)
			b.pages = append(b.pages, galleryPage{art, j, k, list[:count]})
			list = list[count:]
		}
	}
	s.bindFixedRate(b)
	s.setBoardPage(b, 0)
	return b
}

// bindFixedRate 绑定相册的固定位数位图数字。原版 WFL/LIN2 相册槽距常小于字宽
// （如 Serina 槽距 15、字宽 20），boardNumber 的按宽度右对齐会重叠错位，且仅发 TextRun 时数字不进 BGRA。
// 素材切片、图集名与 digitX/digitY 直接复用各作 EXE 的 sceneLayout（已核对与相册 sub_ 表一致）。
func (s *Session) bindFixedRate(b *galleryBoard) {
	if b == nil || b.early != nil || s.book == nil || s.book.room == nil {
		return
	}
	room := s.book.room
	rows := room.rects[room.digitID]
	sheet := s.art(room.sheet)
	if room.digitID == 0 || sheet == nil || len(rows) < 10 {
		return
	}
	for k := 0; k < 10; k++ {
		im := cut(sheet, rows[k].x, rows[k].y, rows[k].w, rows[k].h, 0, 0)
		if im == nil {
			return
		}
		b.rateDigits[k] = im
	}
	b.rateFixed = true
	b.rateX, b.rateY = room.digitX, room.digitY
}

// drawFixedRate 按 [百,十,个] 固定槽位绘制：百位 <100 隐藏、十位 <=9 隐藏，个位恒画。
// 与原版 sub_40c0a0/sub_4090e0 等相册绘制函数一致；直接 stamp 进 s.frame 使 BGRA 可见。
func (s *Session) drawFixedRate(b *galleryBoard, rate int) {
	rate = max(0, min(100, rate))
	for j, d := range [...]int{100, 10, 1} {
		if rate < d && d != 1 {
			continue
		}
		s.stamp(b.rateDigits[rate/d%10], b.rateX[j], b.rateY, 256)
	}
}
func (s *Session) setBoardPage(b *galleryBoard, i int) {
	if i < 0 || i >= len(b.pages) {
		return
	}
	p := &s.panel
	if p.background == nil || b.pages[i].art != b.pages[b.index].art || i == 0 && b.pages[i].art != s.ui.gallery {
		if im := s.art(b.pages[i].art); im != nil {
			p.background = im
		}
	}
	b.index = i
	b.cache = nil
	s.mountPage(b)
}
func (s *Session) boardItems() []core.TitleMenuItem {
	p := &s.panel
	b := p.board
	var out []core.TitleMenuItem
	add := func(key, label string, x, y, w, h int) { out = append(out, button(key, label, x, y, w, h)) }
	if p.page == "image" {
		w, h := s.info.Width, s.info.Height
		if p.adjacent(-1) >= 0 {
			add("prev", "", 0, 0, w/4, h)
		}
		if p.adjacent(1) >= 0 {
			add("next", "", w*3/4, 0, w/4, h)
		}
		add("back", "", w/4, 0, w/2, h)
		return out
	}
	if b.early != nil && b.early.portraits {
		return s.portraitItems()
	}
	page := b.pages[b.index]
	for j, g := range page.groups {
		key := "cell:"
		if g.available == 0 {
			key = "locked:"
		}
		x, y, w, h := b.rect(j, g)
		if w == 0 || h == 0 {
			continue
		}
		add(key+strconv.Itoa(g.first), "", x, y, w, h)
		out[len(out)-1].Enabled = g.available > 0
	}
	tabs := func(x, y, w, h int) {
		for i, f := range b.pages {
			if f.number == 0 {
				add("board:"+strconv.Itoa(i), "", x+w*f.tab, y, w, h)
			}
		}
	}
	nav := func(x1, x2, y, w, h, bx, by, bw, bh int, printed bool) {
		left, right, back := "◀", "▶", "戻る"
		if printed {
			left, right, back = "", "", ""
		}
		if b.index > 0 {
			add("prev", left, x1, y, w, h)
		}
		if b.index+1 < len(b.pages) {
			add("next", right, x2, y, w, h)
		}
		add("back", back, bx, by, bw, bh)
	}
	switch s.ui.gallery {
	case "cgモード理央1", "cgモード涼子1":
		tabs(216, 16, 96, 35)
		nav(285, 654, 508, 130, 40, 709, 562, 67, 32, true)
	case "ｃｇm玲子1":
		tabs(62, 439, 72, 41)
		nav(90, 250, 402, 145, 35, 7, 441, 47, 33, true)
	case "鑑賞bg茜1":
		tabs(0, 450, 113, 30)
		add("back", "", 567, 448, 70, 30)
		nextX := 58
		for i, f := range b.pages {
			if f.tab == page.tab {
				add("boardPage:"+strconv.Itoa(i), "", 58+28*f.number, 405, 27, 32)
				nextX = max(nextX, 58+28*f.number+28)
			}
		}
		// 同标签内跨页时提供前后页热区；首尾页不暴露越界按钮。
		if b.index > 0 {
			add("prev", "", 4, 405, 50, 32)
		}
		if b.index+1 < len(b.pages) && nextX+27 < 567 {
			add("next", "", nextX, 405, 27, 32)
		}
	case "cg_bg1":
		tabs(0, 0, 106, 30)
		nav(15, 405, 162, 28, 55, 577, 444, 57, 25, true)
	case "cgk_bg11":
		nav(351, 534, 389, 93, 34, 308, 429, 122, 42, false)
	case "bgcgsil":
		nav(300, 394, 542, 76, 41, 660, 546, 108, 40, false)
	case "album1":
		if b.early != nil {
			if page.number > 0 {
				add("prev", "", 16, 192, 20, 84)
			}
			if b.index+1 < len(b.pages) && b.pages[b.index+1].tab == page.tab {
				add("next", "", 604, 192, 20, 84)
			}
			add("back", "", 0, 0, 640, 145)
		} else {
			nav(80, 350, 425, 68, 40, 540, 425, 84, 40, false)
		}
	case "cgbg":
		if b.right == 129 {
			nav(6, 93, 382, 46, 39, 524, 440, 98, 34, false)
		} else {
			nav(138, 255, 386, 60, 38, 340, 386, 98, 38, false)
		}
	default:
		nav(190, 407, 413, 56, 37, 532, 413, 76, 37, false)
	}
	return out
}
func (s *Session) boardAction(key string) bool {
	if s.earlyAction(key) {
		return true
	}
	p := &s.panel
	b := p.board
	if p.page == "image" {
		if key == "back" {
			p.page = "gallery"
			return true
		}
		return false
	}
	switch key {
	case "prev":
		s.setBoardPage(b, b.index-1)
	case "next":
		s.setBoardPage(b, b.index+1)
	default:
		if !strings.HasPrefix(key, "board:") && !strings.HasPrefix(key, "boardPage:") {
			return false
		}
		_, str, _ := strings.Cut(key, ":")
		i, err := strconv.Atoi(str)
		if err == nil {
			s.setBoardPage(b, i)
		}
	}
	return true
}

// 数字素材的宽度与字体字号无关。固定个位的右边缘，不重复绘制底图里的百分号。
func (s *Session) boardNumber(prefix string, v, right, bottom int) bool {
	if prefix == "" {
		return false
	}
	str := strconv.Itoa(v)
	for i := range len(str) {
		if s.slotArt(prefix+str[i:i+1]) == nil {
			return false
		}
	}
	for i := len(str) - 1; i >= 0; i-- {
		m := s.slotArt(prefix + str[i:i+1])
		right -= m.Width
		s.stamp(m, right, bottom-m.Height, 256)
	}
	return true
}
func (b *galleryBoard) tabRate() int {
	total, available := 0, 0
	for _, p := range b.pages {
		if p.tab == b.pages[b.index].tab {
			for _, g := range p.groups {
				total += g.total
				available += g.available
			}
		}
	}
	return available * 100 / max(1, total)
}
func (s *Session) drawBoard() {
	p := &s.panel
	b := p.board
	if p.page == "image" {
		s.frame.Clear(0xff000000)
		s.drawCG(p.images[p.selected], 0, 0, s.info.Width, s.info.Height, false)
		return
	}
	if b.early != nil && b.early.portraits {
		s.drawPortraits()
		return
	}
	if b.early != nil {
		defer s.drawEarlyHeader()
	}
	if b.cache != nil {
		s.frame.Blit(b.cache, 0, 0)
		for _, g := range b.pages[b.index].groups {
			if g.over != nil && s.focus == "cell:"+strconv.Itoa(g.first) {
				s.frame.Blit(g.over, g.mount.x, g.mount.y)
			}
		}
		return
	}
	s.panelBase()
	for j, g := range b.pages[b.index].groups {
		x, y, w, h := b.rect(j, g)
		if w == 0 || h == 0 {
			continue
		}
		if g.print != nil {
			s.frame.Blit(g.print, x, y)
			continue
		}
		if g.available > 0 {
			s.drawCG(p.images[g.first], x, y, w, h, true)
		} else if m := s.ui.locked; m != nil {
			s.stamp(m, x, y, 256)
		}
		switch s.ui.gallery {
		case "cgモード理央1", "cgモード涼子1":
			s.boardNumber("数", g.available, x-25, y+40)
			s.boardNumber("数", g.total, x-2, y+61)
		case "ｃｇm玲子1":
			s.boardNumber("枚数", g.available, x-16, y+53)
			s.boardNumber("枚数", g.total, x-2, y+65)
		case "鑑賞bg茜1":
			s.boardNumber("鑑賞数", g.available, x+105, y+58)
			s.boardNumber("鑑賞数", g.total, x+118, y+69)
		case "cgk_bg11":
			s.boardNumber("数", g.available, x-17, y-1)
			s.boardNumber("数", g.total, x-1, y+15)
		}
	}
	rate := p.percent
	if b.digits == "数％" {
		rate = b.tabRate()
	}
	if b.rateFixed {
		// 原版数字位图同样遵循「数％」= 当前标签页达成率，其余 = 全相册达成率。
		s.drawFixedRate(b, rate)
	} else {
		s.boardNumber(b.digits, rate, b.right, b.bottom)
	}
	if b.digits == "全％" {
		s.boardNumber("個％", b.tabRate(), 226, 40)
	}
	// 缓存只保留当前页。触控焦点切换不应重新解码整页原图。
	b.cache = s.frame.Clone()
}
func (s *Session) boardText() []core.TextRun {
	p := &s.panel
	b := p.board
	if p.page == "image" || b.early != nil && b.early.atlas != nil {
		return nil
	}
	var out []core.TextRun
	add := func(text string, x, y, size, w int) {
		out = append(out, core.TextRun{Text: text, X: int32(x), Y: int32(y), Size: int32(size), Width: int32(w), Color: 0xffffffff, Outline: 0xff202020})
	}
	rate := p.percent
	if b.digits == "数％" {
		rate = b.tabRate()
	}
	if !b.rateFixed && (b.digits == "" || s.slotArt(b.digits+"0") == nil) {
		str := strconv.Itoa(rate)
		width := (len(str)*b.size*3 + 4) / 5
		add(str, b.right-width, b.bottom, b.size, width+4)
	}
	for _, r := range s.boardItems() {
		if r.Label != "" {
			add(r.Label, int(r.X)+8, int(r.Y)+int(r.Height)/2+6, 16, int(r.Width)-8)
		}
	}
	return out
}
