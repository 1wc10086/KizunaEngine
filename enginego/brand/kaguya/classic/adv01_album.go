package classic

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

const adv01Table = 0x41a980

// sub_403bb0 按 EXE 中的组号筛选，env.ini 仍使用全局表序号。
// 归档多出的四幅图不参与达成率，也不能使后续解锁位错位。
func (s *Session) adv01Catalog(p program) *catalog {
	c := &catalog{edition: edition{cg: adv01Table, count: 165, stride: 2, size: 0x2c0, images: 0x14, events: 0x2a8}, pictures: map[string]int{}, pending: map[int]bool{}}
	a, b := s.arcs["cg_"], s.arcs["bg_"]
	if a == nil || b == nil {
		return nil
	}
	for i := range c.count {
		addr := uint32(adv01Table + 8*i)
		row := p.at(addr)
		if len(row) < 8 {
			return nil
		}
		g := num(row)
		name := p.name(addr + 4)
		if g < 0 || g >= len(c.groups) || name == "" || !a.Has(name+".cg_") || !b.Has(name+"s.bg_") {
			return nil
		}
		if _, exists := c.pictures[name]; exists {
			return nil
		}
		c.groups[g] = append(c.groups[g], i)
		c.pictures[name] = i
		id := uint32(i)
		c.scenes = append(c.scenes, core.Scene{ID: id, Index: id, Name: name, Title: name, Images: []string{name}})
		c.thumbs = append(c.thumbs, "")
	}
	for _, group := range c.groups {
		if len(group) == 0 {
			return nil
		}
	}
	return c
}

// 只保留当前页的八张小图。触摸悬停触发重绘时不再重新解压角色和缩略图。
type adv01Album struct {
	group                                  int
	title, rate, caption, side, next, prev *format.Image
	digits                                 [10]*format.Image
	tabs                                   [6]*format.Image
	arrows                                 [2][2]*format.Image
	thumbs                                 [8]*format.Image
}

func (s *Session) newADV01Album() *adv01Album {
	v := s.art("vram01")
	w := s.art("vram02")
	if v == nil || w == nil {
		return nil
	}
	a := &adv01Album{group: -1}
	a.title = cut(v, 17, 0, 229, 40, 205, 30)
	a.rate = cut(v, 17, 40, 100, 50, 525, 20)
	a.caption = cut(v, 17, 90, 74, 19, 538, 80)
	a.digits[0] = cut(v, 17, 109, 17, 19, 0, 0)
	for i := 1; i <= 9; i++ {
		a.digits[i] = cut(v, 0, 19*(i-1), 17, 19, 0, 0)
	}
	for i := range a.tabs {
		a.tabs[i] = s.art(fmt.Sprintf("ca%03da", i+1))
	}
	for j := range 2 {
		a.arrows[0][j] = cut(w, 511, j*62, 61, 62, 330, 40)
		a.arrows[1][j] = cut(w, 450, j*62, 61, 62, 330, 380)
	}
	a.next = cut(w, 450, 124, 41, 21, 340, 120)
	a.prev = cut(w, 491, 124, 41, 21, 340, 340)
	return a
}
func (a *adv01Album) items(p *controls) []core.TitleMenuItem {
	var items []core.TitleMenuItem
	add := func(k string, x, y, w, h int) { items = append(items, button(k, "", x, y, w, h)) }
	switch {
	case a.group < 0:
		for i := range a.tabs {
			add(fmt.Sprintf("group:%d", i), 5+i*106, 120, 100, 300)
		}
		add("back", 0, 425, 640, 55)
	case p.page == "image":
		add("back", 0, 0, 640, 480)
	default:
		for j := 0; j < 8 && p.offset+j < len(p.images); j++ {
			n := p.offset + j
			key := "cell:"
			if !p.images[n].Unlocked {
				key = "locked:"
			}
			add(key+strconv.Itoa(n), 32+j%2*152, 24+j/2*114, 120, 90)
			items[len(items)-1].Enabled = p.images[n].Unlocked
		}
		if p.offset+8 < len(p.images) {
			add("next", 330, 40, 61, 62)
		}
		if p.offset > 0 {
			add("prev", 330, 380, 61, 62)
		}
		// PC 版右键退回。触屏也允许轻触右侧立绘返回，不在原画上叠加文字按钮。
		add("back", 415, 30, 210, 420)
	}
	return items
}
func (s *Session) albumAction(key string) bool {
	p := &s.panel
	a := p.album
	switch {
	case strings.HasPrefix(key, "group:"):
		n, err := strconv.Atoi(key[6:])
		if err != nil || n < 0 || n >= len(a.tabs) {
			return true
		}
		a.group = n
		a.side = s.art(fmt.Sprintf("ca%03db", n+1))
		p.images = nil
		for _, idx := range s.book.groups[n] {
			p.images = append(p.images, s.book.scenes[idx])
		}
		p.offset = 0
	case key == "next":
		p.offset += 8
	case key == "prev":
		p.offset -= 8
	case key == "back" && p.page == "image":
		p.page = "gallery"
		return true
	case key == "back" && a.group >= 0:
		a.side = nil
		a.group = -1
		p.offset = 0
		p.images = nil
		a.thumbs = [8]*format.Image{}
		return true
	default:
		return false
	}
	for j := range a.thumbs {
		n := p.offset + j
		a.thumbs[j] = nil
		if n >= len(p.images) {
			continue
		}
		key := "notst"
		if v := p.images[n]; v.Unlocked {
			key = v.Name + "s"
		}
		a.thumbs[j] = s.art(key)
	}
	return true
}
func (s *Session) drawAlbum() {
	p := &s.panel
	a := p.album
	if p.page == "image" {
		s.drawCG(p.images[p.selected], 0, 0, 640, 480, false)
		return
	}
	s.stamp(p.background, 0, 0, 256)
	draw := func(m *format.Image) {
		if m != nil {
			s.stamp(m, m.OffsetX, m.OffsetY, 256)
		}
	}
	if a.group < 0 {
		draw(a.title)
		draw(a.rate)
		draw(a.caption)
		// 原版个位锚点固定在 (576,35)，百分号已画在背景中。
		for x, n := 576, p.percent; ; x, n = x-17, n/10 {
			s.stamp(a.digits[n%10], x, 35, 256)
			if n < 10 {
				break
			}
		}
		for i, im := range a.tabs {
			alpha := 128
			if s.focus == "group:"+strconv.Itoa(i) {
				alpha = 256
			}
			s.stamp(im, 5+106*i, 120, alpha)
		}
		return
	}
	s.stamp(a.side, 415, 30, 256)
	for j, m := range a.thumbs {
		alpha := 128
		if s.focus == "cell:"+strconv.Itoa(p.offset+j) {
			alpha = 256
		}
		s.stamp(m, 32+j%2*152, 24+j/2*114, alpha)
	}
	for j, k := range []string{"next", "prev"} {
		if j == 0 && p.offset+8 >= len(p.images) || j == 1 && p.offset == 0 {
			continue
		}
		state := 0
		if s.focus == k {
			state = 1
		}
		draw(a.arrows[j][state])
		if j == 0 {
			draw(a.next)
		} else {
			draw(a.prev)
		}
	}
}
