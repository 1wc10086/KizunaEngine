package classic

import "kizuna/enginego/core"

// LINK3 的 prologue_flag 是环境进度。start.scr 只清本局变量，原程序在
// 启动后另外注入此值。只在收到事件 2 时置位，读档与回想不算看完序章。
// KATEONE、Chijoku、Nurse 的序列化器在 CG 表前顺序写 32 个 WORD。
// Dokidoki 和 Mahokoi 则直接写设置结构中的 DWORD。
func (c *catalog) linkPrologue() (reg, offset, size int) {
	switch c.cg {
	case 0x4e65f8:
		return 12, 178, 2
	case 0x51a3e0:
		return 14, 174, 2
	case 0x4d7b50:
		return 12, 138, 2
	case 0x49ed18:
		return 10, 112, 4
	case 0x4cc410:
		return 11, 128, 4
	}
	return 0, 0, 0
}

// sub_40f690 从对象 +4 写出 0xc4 字节，因此 +0x98/+0x9a 的跨周目
// 钥匙进度在文件 +0x94/+0x96。只有收齐一整把才跨周目保留。
const schoolKeyOffset = 0x94

func (c *catalog) readLinkProgress(b []byte) {
	_, off, size := c.linkPrologue()
	if size == 0 || off+size > len(b) {
		return
	}
	if size == 2 {
		c.prologue = word(b[off:]) == 1
	} else {
		c.prologue = num(b[off:]) == 1
	}
	if c.cg == 0x4cc410 && len(b) >= schoolKeyOffset+4 {
		for j := range c.schoolKeys {
			c.schoolKeys[j] = word(b[schoolKeyOffset+2*j:]) == 3
		}
	}
}

func (c *catalog) mergeLinkProgress(b []byte) {
	_, off, size := c.linkPrologue()
	if c.prologue && off+size <= len(b) {
		if size == 2 && word(b[off:]) == 0 || size == 4 && num(b[off:]) == 0 {
			b[off] = 1
		}
	}
	if c.cg == 0x4cc410 && len(b) >= schoolKeyOffset+4 {
		for j, complete := range c.schoolKeys {
			pos := schoolKeyOffset + 2*j
			if complete && word(b[pos:]) < 3 {
				le.PutUint16(b[pos:], 3)
			}
		}
	}
}

func (s *Session) restoreSchoolKeys() {
	for j, complete := range s.book.schoolKeys {
		if complete {
			s.vars[29+j] = 3
		}
	}
}

func (s *Session) linkProgressEvent(id int) bool {
	c := s.book
	if c == nil {
		return false
	}
	switch {
	case id == 2:
		reg, _, _ := c.linkPrologue()
		if reg == 0 {
			return false
		}
		if s.parent == nil && !c.prologue {
			c.prologue, c.linkDirty = true, true
		}
	case c.cg == 0x4cc410 && id == 6:
		if s.parent == nil {
			for j, complete := range c.schoolKeys {
				if !complete && s.vars[29+j] == 3 {
					c.schoolKeys[j], c.linkDirty = true, true
				}
			}
		}
	case c.cg == 0x4cc410 && id == 7:
		s.restoreSchoolKeys()
	default:
		return false
	}
	if c.path == "" && c.linkDirty {
		c.unsaved = true
	}
	return true
}

// sub_445e30 使用 prog_result 选择两张原版契约底图。按钮 ALP 自带坐标。
// 确认和拒绝只写 menu_result，下一条 SCR 比较负责决定后续剧情。
func (s *Session) schoolContract() error {
	page := "同意画面1"
	if s.vars[13] != 0 {
		page = "同意画面2"
	}
	var buttons [2]storyButton
	for i, key := range [...]string{"同意する", "同意しない"} {
		buttons[i] = storyButton{normal: s.art(key + "1"), over: s.art(key + "2")}
		if buttons[i].normal == nil || buttons[i].over == nil {
			return bad
		}
	}
	bg := s.art(page)
	if bg == nil {
		return bad
	}
	s.world = &storyMap{contract: true}
	s.options, s.routes = nil, nil
	s.world.decor = append(s.world.decor, bg)
	for j, b := range buttons {
		s.addMapButton(b, [...]string{"同意する", "同意しない"}[j])
	}
	s.focus, s.down, s.dirty, s.step = "", false, true, core.StepAwaitChoice
	return nil
}
