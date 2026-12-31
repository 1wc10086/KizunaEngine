package classic

import (
	"fmt"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// DVD 版标题命令 FE 对应独立的插画册。sub_424260 以屏幕顺序创建
// 按钮，图集按插画编号排列，不能用循环下标直接拼接文件名。
type dvdMount struct {
	x, y int
	rect [2][4]int
	file string
}

func (p program) dvdMounts() []dvdMount {
	mounts := make([]dvdMount, 17)
	for i := range mounts {
		m := &mounts[i]
		slot := 16
		m.x, m.y = 546, 411
		if i < 16 {
			row := p.at(0x49cde0 + 16*uint32(i))
			if len(row) < 16 {
				return nil
			}
			slot = num(row[4:]) - 268
			if slot < 0 || slot >= 16 || num(row) != 388+slot {
				return nil
			}
			m.x, m.y = num(row[8:]), num(row[12:])
			m.file = fmt.Sprintf("mm%02d", slot+1)
		}
		src := p.at(0x499f78 + 32*uint32(slot))
		if len(src) < 32 {
			return nil
		}
		for j := range m.rect {
			r := src[j*16:]
			x, y := num(r), num(r[4:])
			w, h := num(r[8:])-x, num(r[12:])-y
			if x < 0 || y < 0 || x > 640 || y > 960 || w <= 0 || h <= 0 || w > 640-x || h > 960-y ||
				m.x < 0 || m.y < 0 || m.x > 640-w || m.y > 480-h {
				return nil
			}
			m.rect[j] = [4]int{x, y, w, h}
		}
		if m.rect[0][2] != m.rect[1][2] || m.rect[0][3] != m.rect[1][3] {
			return nil
		}
	}
	return mounts
}

type dvdAlbum struct {
	items []core.TitleMenuItem
	tiles [17][2]*format.Image
	full  *format.Image
}

func (s *Session) openDVDAlbum() error {
	if len(s.book.dvd) != 17 {
		return bad
	}
	bg, sheet := s.art("bgmm2"), s.art("vram04")
	if bg == nil || sheet == nil {
		return bad
	}
	a := &dvdAlbum{}
	for i, m := range s.book.dvd {
		for j, r := range m.rect {
			im := cut(sheet, r[0], r[1], r[2], r[3], m.x, m.y)
			if im == nil {
				return bad
			}
			a.tiles[i][j] = im
		}
		key := "back"
		if m.file != "" {
			key = "illustration:" + m.file
		}
		a.items = append(a.items, button(key, "", m.x, m.y, m.rect[0][2], m.rect[0][3]))
	}
	s.openPanel("dvd")
	s.panel.dvd, s.panel.background = a, bg
	return nil
}

func (s *Session) dvdAction(key string) error {
	a := s.panel.dvd
	if key == "back" {
		if a.full != nil {
			a.full = nil
		} else {
			s.openPanel("")
		}
		return nil
	}
	// 保留底图和按钮，退出大图时不重解图集，也不触碰剧情的 CG 标志。
	for i, item := range a.items {
		if key == item.Key {
			a.full = s.art(s.book.dvd[i].file)
			if a.full == nil {
				return bad
			}
			break
		}
	}
	return nil
}

func (s *Session) drawDVDAlbum() {
	a := s.panel.dvd
	s.frame.Clear(0xff000000)
	if a.full != nil {
		s.stamp(a.full, a.full.OffsetX, a.full.OffsetY, 256)
		return
	}
	s.stamp(s.panel.background, 0, 0, 256)
	for i, item := range a.items {
		j := 0
		if s.focus == item.Key {
			j = 1
		}
		s.stamp(a.tiles[i][j], int(item.X), int(item.Y), 256)
	}
}
