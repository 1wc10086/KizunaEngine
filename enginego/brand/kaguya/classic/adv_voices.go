package classic

import "strings"

// ADV 各角色的复选框顺序和位序不同。同一个复选框也可能控制几十种
// 文件前缀，尤其是数字开头的配角，不能按“第一个数字前是姓名”切分。
type advVoiceBank struct {
	offset   int
	masks    map[string]uint32
	controls map[int]string
}

func (s *Session) readADVVoices(p program) {
	var table uint32
	var ids []int
	var count, off int
	switch s.book.cg {
	case 0x49c158:
		table, count, off = 0x49eba0, 37, 100
		ids = []int{0x3f0, 0x3f3, 0x3ec, 0x3f2, 0x3ef, 0x3f1, 0x3f4, 0x3f5, 0x3f6, 0x3f9, 0x3f7, 0x3fa}
	case 0x4a43b8:
		table, count, off = 0x4a7838, 53, 108
		ids = []int{0x3f0, 0x3f3, 0x3ec, 0x3f2, 0x3ef, 0x3f1, 0x3f4, 0x3f6, 0x3f7, 0x3f8, 0x3f9, 0x3fb, 0x3fc, 0x3f5, 0x3fa}
	case 0x49aa80:
		table, count, off = 0x49d018, 45, 112
		ids = []int{0x3ef, 0x3f0, 0x3f2, 0x3fc, 0x3f9, 0x3ec, 0x3f3, 0x3fb, 0x3f5, 0x3fa}
	case 0x4a9618:
		table, count, off = 0x4ad190, 12, 100
		ids = []int{0x3f0, 0x3ec, 0x3f3, 0x3f2, 0x3ef, 0, 0, 0, 0, 0, 0, 0x3fa}
	default:
		return
	}
	bank := advVoiceBank{off, map[string]uint32{}, map[int]string{}}
	v := voiceList{prefixes: map[string]string{}}
	byMask := map[uint32]string{}
	for _, d := range s.ui.dialogs {
		if d.id != 102 {
			continue
		}
		for _, c := range d.controls {
			for bit, id := range ids {
				if id == 0 || c.id != id || c.label == "" {
					continue
				}
				name := c.label
				mask := uint32(1) << bit
				bank.controls[id] = name
				bank.masks[name] = mask
				byMask[mask] = name
				v.labels = append(v.labels, name)
			}
		}
	}
	// 仅在文件表和对话框能互相验证的版本上启用原生位图写回。
	for i := range count {
		pos := table + uint32(i*12)
		row := p.at(pos)
		if len(row) < 12 {
			return
		}
		label := byMask[le.Uint32(row[8:])]
		prefix, ext := p.name(pos), p.name(pos+4)
		if label == "" || len(prefix) != 3 || !strings.HasPrefix(ext, ".vo") {
			return
		}
		v.prefixes[prefix] = label
	}
	v.adv = bank
	s.voices = v
}

// 写回只合并实际改动的角色，使其他选项和未定义的高位保持原样。
func (s *Session) mergeADVVoices(b []byte, p playback) {
	bank := s.voices.adv
	if bank.offset <= 0 || bank.offset > len(b)-4 {
		return
	}
	raw := b[bank.offset:]
	flags := le.Uint32(raw)
	for label, mask := range bank.masks {
		if p.muted[label] == s.muted[label] {
			continue
		}
		if p.muted[label] {
			flags &^= mask
		} else {
			flags |= mask
		}
	}
	le.PutUint32(raw, flags)
}
