package classic

import (
	"strconv"
	"strings"
)

// 特殊回想缩略图的指针表含空洞。按原下标读写进度，压缩空洞会让后面的角色串档。
// 二代最后两位在地图和回想里的顺序不同，入口脚本由静态 tcom 表反查。
type railwayRoom struct {
	cols, base      int
	thumbs, scripts []string
}

func (p program) railwayRoom(c *catalog) *railwayRoom {
	var addr uint32
	var n int
	r := &railwayRoom{}
	switch c.cg {
	case 0x49c158:
		addr, n, r.cols, r.base = 0x49b9d0, 18, 3, 0xe8
	case 0x4a8790:
		addr, n, r.cols, r.base = 0x4a80d0, 14, 2, 0xe4
	default:
		return nil
	}
	for j := range n {
		thumb := p.name(addr + uint32(4*j))
		r.thumbs = append(r.thumbs, thumb)
		file := ""
		if thumb != "" {
			if c.cg == 0x49c158 {
				role := j / r.cols
				suffix := [...]string{"_ti1", "_ti2", "_fd1"}[j%r.cols]
				if role >= 4 {
					suffix = [...]string{"_ti2", "_fd1", ""}[j%r.cols]
				}
				file = [...]string{"emi", "air", "tih", "mis", "yuk", "san"}[role] + suffix + ".scr"
			} else {
				k := j/2*2 + j%2
				if j == 12 {
					k = 11
				}
				if com := p.name(0x4a5b1c + uint32(64*k)); strings.HasSuffix(com, "tcom") {
					file = "k_" + strings.TrimSuffix(com, "com") + ".scr"
				}
			}
		}
		r.scripts = append(r.scripts, file)
	}
	return r
}

func (s *Session) railwayEvent() {
	c := s.book
	if c == nil || c.special == nil || s.parent != nil {
		return
	}
	room := c.special
	if c.cg == 0x49c158 {
		who, stage := int(s.vars[11]), int(s.vars[10])
		if who < 0 || who >= 6 || stage < 0 || stage >= 3 {
			return
		}
		j := 3*who + stage
		if room.scripts[j] == s.file {
			s.markRailway(room.base + j*4)
		}
		return
	}
	who := int(s.vars[21])
	if who < 0 || who >= 7 {
		return
	}
	stage := int(s.vars[22+who])
	if stage < 0 || stage > 1 {
		return
	}
	j := 2*who + stage
	if j >= len(room.scripts) || room.scripts[j] != "k_"+s.file {
		return
	}
	s.markRailway(room.base + j*4)
	s.vars[22+who] = 1
	s.vars[2]++
}

func (s *Session) openRailwayRoom() {
	c := s.book
	if c == nil || c.special == nil || c.room == nil || s.panel.background == nil {
		return
	}
	r := *c.room
	e := c.special
	r.tabs = r.tabs[:len(e.thumbs)/e.cols]
	b := &sceneRoom{layout: &r, sheet: s.art(r.sheet), groups: make([][]int, len(r.tabs)), event: e}
	if b.sheet == nil {
		return
	}
	for j, k := range e.thumbs {
		if k != "" {
			b.groups[j/e.cols] = append(b.groups[j/e.cols], j)
		}
	}
	s.panel.room = b
	s.scenePage(0, 0)
}

func (s *Session) railwayReplay(raw string) error {
	j, err := strconv.Atoi(raw)
	e := s.panel.room.event
	if err != nil || j < 0 || j >= len(e.scripts) || e.scripts[j] == "" || !s.book.railFlags[e.base+4*j] {
		return nil
	}
	return s.startReplay(e.scripts[j], uint32(j))
}
