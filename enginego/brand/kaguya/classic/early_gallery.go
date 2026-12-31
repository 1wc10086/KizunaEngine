package classic

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

const (
	adv02Table = 0x425fb0
	adv03Table = 0x423d68
)

type albumMount struct {
	page, x, y int
	thumb      string
}
type earlyGallery struct {
	// ADV02 的角色入口由同一张图集提供，后七个头像共用最后一组。
	atlas     *format.Image
	portraits bool
}

// ADV02 的 0x406250 和 ADV03 的 0x406100 均以目录序号访问
// env.ini + 0x24 的 DWORD。资源包中还有未列入鉴赏的素材，不能排序后代替目录。
func (s *Session) readEarlyGallery(root string, p program) bool {
	a := s.arcs["cg_"]
	if a == nil {
		return false
	}
	var base uint32
	var count, stride, size int
	path := filepath.Join(root, "env.ini")
	switch s.layout.size {
	case 0x474:
		base, count, stride, size = adv02Table, 59, 8, 716
		if st, err := os.Stat(path); err == nil && st.Size() == 728 {
			size = 728
		}
	case 0x488:
		base, count, stride, size = adv03Table, 132, 28, 728
	default:
		return false
	}
	c := &catalog{edition: edition{cg: base, count: count, images: 36, size: size}, pictures: map[string]int{}, pending: map[int]bool{}}
	groups := map[string]int{}
	for i := range count {
		pos := base + uint32(stride*i)
		row := p.at(pos)
		if len(row) < stride {
			return false
		}
		slot := 0
		name, thumb := "", ""
		if base == adv02Table {
			slot = num(row)
			name = p.name(pos + 4)
			if slot < 0 || slot >= 5 {
				return false
			}
			c.groups[slot] = append(c.groups[slot], i)
		} else {
			name = p.name(pos)
			thumb = p.name(pos + 4)
			if !strings.HasPrefix(thumb, "s") || !a.Has(thumb) {
				return false
			}
			groups[thumb]++
		}
		if !strings.HasPrefix(name, "cg") || !a.Has(name+".cg_") {
			return false
		}
		if _, dup := c.pictures[name]; dup {
			return false
		}
		c.pictures[name] = i
		id := uint32(i)
		c.scenes = append(c.scenes, core.Scene{ID: id, Index: id, Name: name, Title: name, Images: []string{name}})
		c.thumbs = append(c.thumbs, thumb)
	}
	if base == adv03Table {
		// 每行依次为页号/样式、缩略图指针、装订页上的实际 X 和 Y。
		for i := range 80 {
			pos := uint32(0x424bd8 + i*16)
			row := p.at(pos)
			if len(row) < 16 {
				return false
			}
			thumb := p.name(pos + 4)
			page, x, y := int(row[0]), num(row[8:]), num(row[12:])
			if groups[thumb] == 0 || page < 1 || page > 10 || x < 0 || x >= 640 || y < 0 || y >= 480 {
				return false
			}
			delete(groups, thumb)
			c.mounts = append(c.mounts, albumMount{page, x, y, thumb})
		}
		if len(groups) > 0 {
			return false
		}
	}
	c.bind(path, 4)
	c.music = p.musicRows(base)
	s.book = c
	return true
}
func (s *Session) earlyBoard() *galleryBoard {
	c, p := s.book, &s.panel
	b := &galleryBoard{early: &earlyGallery{}}
	switch c.cg {
	case adv02Table:
		b.cols, b.rows, b.x, b.y, b.dx, b.dy, b.w, b.h = 4, 3, 72, 160, 128, 100, 112, 84
		b.early.atlas = s.art("album3")
		b.early.portraits = true
		if b.early.atlas == nil {
			return nil
		}
		for j, list := range c.groups {
			for n, id := range list {
				if n%12 == 0 {
					b.pages = append(b.pages, galleryPage{art: "album2", tab: j, number: n / 12})
				}
				f := &b.pages[len(b.pages)-1]
				g := galleryGroup{first: id, total: 1}
				if p.images[id].Unlocked {
					g.available = 1
				}
				f.groups = append(f.groups, g)
			}
		}
	case adv03Table:
		// 原版 0x409bec/0x4154b0：底图 alb_bg，ritu_0..9.vrm 为 13x25 位图数字，
		// 个/十/百位左上 x=557/544/531、y=37（右边缘 570、底边 62），按宽度右对齐恰好落位。
		b.digits = "ritu_"
		b.right, b.bottom, b.size = 570, 62, 25
		if im := s.art("alb_bg"); im != nil {
			p.background = im
		}
		b.pages = make([]galleryPage, 10)
		index := map[string][]int{}
		for i, t := range c.thumbs {
			index[t] = append(index[t], i)
		}
		for _, m := range c.mounts {
			ids := index[m.thumb]
			g := galleryGroup{first: ids[0], total: len(ids), mount: m}
			for _, id := range ids {
				if p.images[id].Unlocked {
					if g.available == 0 {
						g.first = id
					}
					g.available++
				}
			}
			f := &b.pages[m.page-1]
			f.art = "alb_bg"
			f.number = m.page - 1
			f.groups = append(f.groups, g)
		}
		s.mountPage(b)
	default:
		return nil
	}
	return b
}

// ADV03 每个缩略图的尺寸不同，点击区随所在页图片更新。换页时释放
// 已经离开的图片，避免将整本画册以及所有高亮图长时间保存在内存。
func (s *Session) mountPage(b *galleryBoard) {
	if b.early == nil || len(s.book.mounts) == 0 {
		return
	}
	for j := range b.pages {
		for i := range b.pages[j].groups {
			g := &b.pages[j].groups[i]
			g.print = nil
			g.over = nil
			if j == b.index && g.available != 0 {
				g.print = s.galleryImage(g.mount.thumb, false)
				if g.print != nil {
					g.over = s.galleryImage(strings.TrimSuffix(g.mount.thumb, ".cg_")+"_on.cg_", false)
				}
			}
		}
	}
}
func (b *galleryBoard) rect(j int, g galleryGroup) (x, y, w, h int) {
	if g.mount.thumb != "" {
		if g.print == nil {
			return 0, 0, 0, 0
		}
		return g.mount.x, g.mount.y, g.print.W, g.print.H
	}
	return b.x + j%b.cols*b.dx, b.y + j/b.cols*b.dy, b.w, b.h
}
func portraitPoint(j int) (int, int) {
	if j < 4 {
		return 11 + 106*j, 47
	}
	if j < 10 {
		return 11 + 106*(j-4), 191
	}
	return 64, 335
}
func (s *Session) portraitItems() []core.TitleMenuItem {
	var out []core.TitleMenuItem
	for j := range 11 {
		x, y := portraitPoint(j)
		out = append(out, button("portrait:"+strconv.Itoa(j), "", x, y, 90, 120))
	}
	return append(out, button("back", "", 578, 416, 62, 64))
}
func (s *Session) drawPortraits() {
	s.panelBase()
	a := s.panel.board.early.atlas
	value := s.panel.percent
	for j := 0; j < 3; j++ {
		s.stamp(cut(a, 192+30*(value%10), 240, 30, 50, 0, 0), 514-30*j, 419, 256)
		value /= 10
		if value == 0 {
			break
		}
	}
	for j := range 11 {
		if s.focus == "portrait:"+strconv.Itoa(j) {
			x, y := portraitPoint(j)
			s.stamp(cut(a, j%7*90, j/7*120, 90, 120, 0, 0), x, y, 256)
			break
		}
	}
}
func (s *Session) earlyAction(key string) bool {
	p := &s.panel
	b := p.board
	if b.early == nil || s.book.cg != adv02Table || p.page != "gallery" {
		return false
	}
	if b.early.portraits {
		if !strings.HasPrefix(key, "portrait:") {
			return false
		}
		j, err := strconv.Atoi(key[9:])
		if err != nil || j < 0 || j > 10 {
			return true
		}
		for k, f := range b.pages {
			if f.tab == min(j, 4) {
				b.early.portraits = false
				p.background = s.slotArt("album2")
				b.index = k
				b.cache = nil
				break
			}
		}
		return true
	}
	if key == "back" {
		b.early.portraits = true
		p.background = s.slotArt("album1")
		b.cache = nil
		return true
	}
	return false
}
func (s *Session) drawEarlyHeader() {
	b := s.panel.board
	if b.early == nil || b.early.atlas == nil {
		return
	}
	f := b.pages[b.index]
	a := b.early.atlas
	if f.tab < 4 {
		s.stamp(cut(a, 90*f.tab, 0, 90, 120, 0, 0), 52, 24, 256)
	} else {
		s.stamp(cut(a, 0, 324, 630, 120, 0, 0), 4, 24, 256)
	}
	for _, r := range s.boardItems() {
		if r.Key != "next" && r.Key != "prev" {
			continue
		}
		x := 112
		if r.Key == "prev" {
			x += 40
		}
		if s.focus == r.Key {
			x += 20
		}
		s.stamp(cut(a, x, 240, 20, 84, 0, 0), int(r.X), int(r.Y), 256)
	}
}
