package gamesys

import "encoding/binary"

// 早期 Win32 版直接写 CEnvData 本体。末尾的两套 30 键记录不含
// 长度前缀，不能交给后期五组变长按键表的解析器。
type legacyEnvironment struct {
	raw []byte
	keys int
}

// MiniPai 的 CEnvData::vfunc_1 在 50 个开关后又写入 50 个
// 独立的音量衰减值，后续窗口状态和 KeyConfig 要整体后移。
const miniKeys = 0x164 + 50*4

func legacyKeyOffset(product string) int {
	switch product {
	case "old-kiriya", "old-splash":
		return 0x158
	case "old-train":
		return 0x160
	case "old-maid", "old-osakon", "old-eren", "old-koki", "old-ward", "old-quartet", "old-super":
		return 0x164
	case "old-mini":
		return miniKeys
	}
	return 0
}

var legacyDelay = [...]int{0, 10, 50, 100, 500}

// 界面与声音混合器继续使用统一的字段编号，只在文件边界转换。
// 旧版没有透明度、确认对话框等新字段，不能把它们写进键盘数据。
func (l legacyEnvironment) field(offset int) int {
	shift := min(l.keys, 0x164) - 0x164
	switch offset {
	case 0, 4:
		return offset
	case 0x0c, 0x10, 0x14, 0x18, 0x1c, 0x20:
		return offset-4
	case 0x28, 0x2c, 0x30, 0x34:
		return offset-8
	case 0x38, 0x3c, 0x40, 0x44:
		if l.keys == 0x158 {
			return offset-8
		}
		return offset-4
	case 0x48:
		if l.keys != 0x158 {
			return 0x44
		}
	case 0x78, 0x7c, 0x80:
		if l.keys == 0x158 {
			return 0x44 + offset-0x78
		}
		return 0x4c + offset-0x78
	case 0x228:
		if l.keys >= 0x164 {
			return 0x58
		}
	case 0x88:
		return 0x60+shift
	case 0x350:
		return l.keys - 0x24
	case 0x364, 0x368:
		return l.keys - 12 + offset - 0x364
	case 0x374:
		return l.keys - 0x20
	}
	if offset >= 0x9c && offset < 0x164 {
		return 0x74 + shift + offset - 0x9c
	}
	if l.keys == miniKeys && offset >= 0x22c && offset < 0x2f4 {
		return 0x13c + offset - 0x22c
	}
	return -1
}

func (l legacyEnvironment) patch(offset, value int) {
	field := l.field(offset)
	if field < 0 {
		return
	}
	switch offset {
	case 0x1c:
		for i, delay := range legacyDelay {
			if value <= delay || i == len(legacyDelay)-1 {
				value = i
				break
			}
		}
	case 0x20:
		value = min(4, max(0, (value+250)/500))
	case 0x350:
		value = 1 - value
	default:
		if legacyVolume(offset) {
			value = (value - 100) * 40
		}
	}
	binary.LittleEndian.PutUint32(l.raw[field:], uint32(value))
}

func legacyVolume(offset int) bool {
	return offset >= 0x78 && offset <= 0x80 || offset >= 0x228 && offset < 0x2f4
}

func (e *gameEnvironment) loadLegacy(product string, raw []byte) bool {
	keys := legacyKeyOffset(product)
	if keys == 0 {
		return false
	}
	if product == "old-super" || product == "old-mini" {
		// 自定义按键会改变文件总长，只按五组绑定逐项验证。早期发行的
		// 兼容层曾给 MiniPai 写入短表，补入默认的 0 dB 衰减，
		// 并完整保留原有按键和窗口配置，直到下次修改才写回。
		if !validKeyMaps(raw, keys) {
			if keys != miniKeys || !validKeyMaps(raw, 0x164) {
				return false
			}
			expanded := make([]byte, len(raw)+50*4)
			copy(expanded, raw[:0x13c])
			copy(expanded[0x204:], raw[0x13c:])
			raw = expanded
		}
	} else {
		if len(raw) != keys+60*40 {
			return false
		}
		for p := keys; p < len(raw); p += 40 {
			if binary.LittleEndian.Uint32(raw[p:]) > 3 {
				return false
			}
		}
	}
	l := legacyEnvironment{raw: raw, keys: keys}
	e.data = defaultEnvironment(false)
	for offset := 0; offset < 0x378; offset += 4 {
		field := l.field(offset)
		if field < 0 {
			continue
		}
		value := int(int32(binary.LittleEndian.Uint32(raw[field:])))
		switch offset {
		case 0x1c:
			value = legacyDelay[max(0, min(4, value))]
		case 0x20:
			value = min(4, max(0, value))*500
		case 0x350:
			value = 1 - value
		default:
			if legacyVolume(offset) {
				value = min(100, max(0, 100+value/40))
			}
		}
		binary.LittleEndian.PutUint32(e.data[offset:], uint32(value))
	}
	e.legacy = l
	return true
}

func newLegacyEnvironment(product string, width, height int) []byte {
	keys := legacyKeyOffset(product)
	raw := make([]byte, keys)
	put := func(pos, value int) { binary.LittleEndian.PutUint32(raw[pos:], uint32(value)) }
	for pos := 4; pos < 0x38; pos += 4 {
		put(pos, 1)
	}
	put(0x18, 2)
	if keys == 0x158 {
		put(0x34, 0)
		put(0x44, -1000)
	} else {
		put(0x4c, -1000)
	}
	prefix := min(keys, 0x164)
	for i, value := range []int{1, 0, -1, 0, -1, 12} {
		put(prefix-0x108+4*i, value)
	}
	for pos := prefix-0xf0; pos < prefix-0x28; pos += 4 {
		put(pos, 1)
	}
	put(keys-0x28, 2)
	put(keys-0x24, 1)
	put(keys-16, 2)
	put(keys-12, width)
	put(keys-8, height)
	put(keys-4, 60)
	if product == "old-super" || product == "old-mini" {
		return appendKeyMaps(raw, true)
	}
	raw = append(raw, make([]byte, 2400)...)
	for bank := range 2 {
		for i, code := range [...]int{104,98,100,102,13,27,33,34,8,82,65,17,90,77,16,83,76,73,112,113,67,70,68,74,32,88,78} {
			p := keys+(bank*30+i)*40
			put(p, 1)
			put(p+12, code)
			if i < 5 {
				put(p, 2)
				put(p+24, [...]int{38,40,37,39,32}[i])
			}
		}
	}
	return raw
}
