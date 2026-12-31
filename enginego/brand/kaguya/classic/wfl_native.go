package classic

import (
	"path/filepath"
	"strings"
)

// 同一 WFL1 文件头跨越多代解释器。用发行版自己的脚本组合选择结构，
// 不按目录名或 ENV.INI 的长度猜测，尤其不能把迷宫版的角色数据当成变量表。
func (s *Session) wflLayout() advLayout {
	a := s.arcs["scr"]
	if a == nil || (s.info.Version != "Kaguya WFL1" && s.info.Version != "Kaguya FL03") {
		return advLayout{}
	}
	switch {
	case a.Has("asu001.scr") && a.Has("ev_end.scr"):
		return advLayout{0x2cd4, 16, 0xf0, 260, 0x1f4, 0xa14, 0xd8c, 0xd94, 28}
	case a.Has("オープニング.scr") && s.arcs["bg_"] != nil && s.arcs["bg_"].Has("bgcg_nat.bg_"):
		return advLayout{0x2cd8, 16, 0xf0, 260, 0x1f4, 0xa14, 0xd8c, 0xd98, 28}
	case a.Has("sal29end.scr") && a.Has("op01.scr"):
		return advLayout{0x34a4, 16, 0xec, 260, 0x1f0, 0xa10, 0xd88, 0xd94, 28}
	case a.Has("05_共通_ｏｐ_01.scr") && a.Has("init.scr"):
		return advLayout{0x36e4, 16, 0x190, 260, 0x294, 0xab4, 0xe2c, 0xe38, 28}
	case a.Has("mikako_end.scr") && a.Has("op00.scr"), a.Has("03_佳沙_74.scr") && a.Has("01_op_01.scr"):
		return advLayout{0x3648, 16, 0x1c8, 260, 0x2cc, 0xa18, 0xd90, 0xd9c, 28}
	case a.Has("clear_sct.scr") && a.Has("st01_01.scr"):
		return advLayout{0x3650, 16, 0x1d0, 260, 0x2d4, 0xa20, 0xd98, 0xda4, 28}
	case a.Has("12_sao_09.scr") && a.Has("01_op01.scr"),
		a.Has("st06_10_04.scr") && a.Has("st01_01.scr"),
		a.Has("kim_op.scr") && a.Has("miy_01.scr"):
		return advLayout{0x3658, 16, 0x1d0, 260, 0x2d4, 0xa20, 0xd98, 0xda4, 28}
	}
	return advLayout{}
}

func (l advLayout) hasCallTable() bool {
	return l.size == 0x3648 || l.size == 0x3650 || l.size == 0x3658
}

// 早期存储连续文件名。后期每个角色文件名后还保存四个 DWORD，
// 所以不能把右侧角色或离屏图集按固定的 260 字节步长读取。
func (l advLayout) pictureOffset(j int) int {
	off := l.picture + j*l.width
	if l.hasCallTable() && j > 2 {
		off += min(3, j-2) * 16
	}
	return off
}

func (l advLayout) registerCount() int {
	// 2000 个变量之后是动画和系统状态，读回后要原样保留。
	return min(2000, (l.size-l.variables)/4)
}

const wflFrameSize = 0x108

// 存档按栈顶到栈底写入脚本名和相对于脚本正文的返回 PC。
// 历史记录紧随调用表，空表也必须写入长度。
func (s *Session) saveFrames() ([]byte, error) {
	if !s.layout.hasCallTable() {
		if len(s.stack) != 0 {
			return nil, noSave
		}
		return nil, nil
	}
	if len(s.stack) > 64 {
		return nil, bad
	}
	b := make([]byte, 4+len(s.stack)*wflFrameSize)
	le.PutUint32(b, uint32(len(s.stack)))
	for i, frame := range s.stack {
		if frame.pc < 12 || frame.pc > len(frame.code)-4 {
			return nil, bad
		}
		dst := b[4+(len(s.stack)-1-i)*wflFrameSize:]
		if err := putName(dst[:260], strings.TrimSuffix(frame.file, ".scr")); err != nil {
			return nil, err
		}
		le.PutUint32(dst[260:], uint32(frame.pc-12))
	}
	return b, nil
}

func (s *Session) restoreFrames(b []byte) error {
	for len(b) != 0 {
		frame := b[len(b)-wflFrameSize:]
		b = b[:len(b)-wflFrameSize]
		name := plain(frame[:260])
		pc := num(frame[260:])
		if name == "" || pc < 0 || len(s.stack) >= 64 {
			return bad
		}
		if err := s.enter(name, false); err != nil {
			return err
		}
		if err := s.advBoundary(12 + pc); err != nil {
			return err
		}
		s.pc = 12 + pc
		s.stack = append(s.stack, s.scenario)
	}
	return nil
}

func (s *Session) wflSaveDirectory(root string) string {
	if s.wflSlots && s.layout.size >= 0x3400 {
		return filepath.Join(root, "SAVE")
	}
	return root
}

// 每层颜色是独立的有效标志和 COLORREF。内存多用一位区分黑色和未启用。
func (s *Session) wflTones(p []byte, save bool) {
	if !s.wflSlots {
		return
	}
	off := 0x144
	switch s.layout.size {
	case 0x2cd4, 0x2cd8:
		off = 0xb8
	case 0x34a4:
		off = 0xb4
	case 0x36e4:
		off = 0x158
	}
	for i := 0; i < 5; i++ {
		slot := p[off+8*i : off+8*i+8]
		l := &s.layers[i]
		if save {
			clear(slot)
			if l.tone != 0 && l.name != "" {
				le.PutUint32(slot, 1)
				le.PutUint32(slot[4:], l.tone&0xffffff)
			}
		} else if num(slot) != 0 && l.name != "" {
			l.tone = 1<<24 | le.Uint32(slot[4:])&0xffffff
		}
	}
}
