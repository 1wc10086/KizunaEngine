// Package scene 解析 AVG32 的 TPC32 场景头与紧凑数值编码（对应 Rust
// crates/avg32/src/scene.rs）。
//
// 场景头除了标签表，还可能描述“剧情菜单”(smenu)：两级章节列表，条目指向
// 字节码里的子块。带菜单的场景一次只跑一个子块，块内的跳转是相对当前块的
// 位移而不是绝对偏移，所以解析子块起点时必须从 menu_start 开始逐块累加，
// 每块的开头是一个 4 字节长度字段（长度之后才是数据），累加时加 4。
package scene

import "fmt"

// Submenu 是菜单下的一项（对应 Rust SceneSubmenu）。
type Submenu struct {
	ID byte
	// String 是菜单字符串表的下标。
	String int
	// Flags 每次重复一项：该次重复条件列表的最后一个标志字节。
	Flags []byte
	// Starts 每次重复一项：子块的代码偏移。
	Starts []int32
}

// Menu 是剧情菜单的一章（对应 Rust SceneMenu）。
type Menu struct {
	ID       byte
	String   int
	Submenus []Submenu
}

// Header 是 TPC32 场景头（对应 Rust Avg32SceneHeader）。
type Header struct {
	Labels      []uint32
	Menus       []Menu
	MenuStrings [][]byte
	// MenuStart 是 smenu.start：显示菜单的 0x00 字节的代码偏移（已减一）。
	MenuStart int32
	// Loopback 是第一个可重复块的偏移（没有可重复块时为 0）。
	Loopback int32
	// CodeOffset 是头部之后第一条指令的字节偏移。
	CodeOffset int
}

// ValueKind 区分常量与变量引用。
type ValueKind uint8

const (
	Constant ValueKind = iota
	Variable
)

// Value 是紧凑编码的整数/变量引用（对应 Rust SceneValue）。
type Value struct {
	Value uint32
	Kind  ValueKind
}

// readI32 读小端 i32；越界报错而不是 panic，方便把损坏的文件当成解析失败。
func readI32(data []byte, at int) (int32, error) {
	if at < 0 || at > len(data)-4 {
		return 0, fmt.Errorf("avg32: truncated scene header at %#x", at)
	}
	raw := uint32(data[at]) | uint32(data[at+1])<<8 | uint32(data[at+2])<<16 | uint32(data[at+3])<<24
	return int32(raw), nil
}

func readByte(data []byte, at int) (byte, error) {
	if at < 0 || at >= len(data) {
		return 0, fmt.Errorf("avg32: truncated scene header at %#x", at)
	}
	return data[at], nil
}

// ParseHeader 解析 TPC32 场景头。
func ParseHeader(data []byte) (Header, error) {
	if len(data) < 5 || string(data[:5]) != "TPC32" {
		return Header{}, fmt.Errorf("avg32: expected TPC32 scene magic")
	}
	labelCount, err := readI32(data, 0x18)
	if err != nil {
		return Header{}, err
	}
	if labelCount < 0 || labelCount > 0x10000 {
		return Header{}, fmt.Errorf("avg32: unreasonable label count %d", labelCount)
	}
	labels := make([]uint32, 0, int(labelCount))
	for index := int32(0); index < labelCount; index++ {
		value, err := readI32(data, 0x20+int(index)*4)
		if err != nil {
			return Header{}, err
		}
		labels = append(labels, uint32(value))
	}
	// pad 指向标签表之后的变长部分；0x50 是固定头加标签表之前的长度。
	pad := int(labelCount)*4 + 0x50
	marker, err := readI32(data, pad)
	if err != nil {
		return Header{}, err
	}
	// 某些版本在菜单数据前多 4 字节，用 pad 处的标记值 5 区分。
	pad2 := 0
	if marker == 5 {
		pad2 = 4
	}
	menuCount, err := readI32(data, pad-0x24)
	if err != nil {
		return Header{}, err
	}
	repeatRaw, err := readI32(data, pad-0x28)
	if err != nil {
		return Header{}, err
	}
	repeatCount := repeatRaw - 1
	if menuCount < 0 || menuCount > 8 {
		return Header{}, fmt.Errorf("avg32: unreasonable scenario menu count %d", menuCount)
	}
	menus := make([]Menu, 0, int(menuCount))
	stringCount := 0
	for m := int32(0); m < menuCount; m++ {
		id, err := readByte(data, pad)
		if err != nil {
			return Header{}, err
		}
		submenuCount, err := readByte(data, pad+1)
		if err != nil {
			return Header{}, err
		}
		pad += 2
		menuString := stringCount
		stringCount++
		submenus := make([]Submenu, 0, int(submenuCount))
		for s := 0; s < int(submenuCount); s++ {
			subID, err := readByte(data, pad)
			if err != nil {
				return Header{}, err
			}
			repeats, err := readByte(data, pad+1)
			if err != nil {
				return Header{}, err
			}
			pad += 2
			subString := stringCount
			stringCount++
			flagList := make([]byte, 0, int(repeats))
			for r := 0; r < int(repeats); r++ {
				conditions, err := readByte(data, pad)
				if err != nil {
					return Header{}, err
				}
				pad++
				var last byte
				for c := 0; c < int(conditions); c++ {
					last, err = readByte(data, pad)
					if err != nil {
						return Header{}, err
					}
					// 每个条件占 3 字节：1 字节标志数 + 2 字节操作数。
					pad += 3
				}
				flagList = append(flagList, last)
			}
			submenus = append(submenus, Submenu{ID: subID, String: subString, Flags: flagList})
		}
		menus = append(menus, Menu{ID: id, String: menuString, Submenus: submenus})
	}
	menuStrings := make([][]byte, 0, stringCount)
	for i := 0; i < stringCount; i++ {
		length, err := readByte(data, pad)
		if err != nil {
			return Header{}, err
		}
		// 与 Rust 的 bytes.get(range).unwrap_or(&[]) 一致：整段越界时按空串处理，
		// 而不是截断成半段。
		var text []byte
		if start := pad + 1; start <= len(data) && int(length) <= len(data)-start {
			text = data[start : start+int(length)]
		}
		end := len(text)
		for i, b := range text {
			if b == 0 {
				end = i
				break
			}
		}
		menuStrings = append(menuStrings, append([]byte(nil), text[:end]...))
		pad += int(length) + 1
	}
	menuStart, err := readI32(data, pad+pad2+0x0f)
	if err != nil {
		return Header{}, err
	}
	menuStart--
	codeOffset := pad + pad2 + 0x13
	if codeOffset > len(data) {
		return Header{}, fmt.Errorf("avg32: scene header runs past the end of the scene")
	}
	code := data[codeOffset:]
	loopback := int32(0)
	if len(menus) > 0 {
		cursor := menuStart + 1
		if repeatCount > 0 {
			loopback = cursor + 4
			for i := int32(0); i < repeatCount; i++ {
				at := cursor
				if at < 0 {
					at = 0
				}
				step, err := readI32(code, int(at))
				if err != nil {
					return Header{}, err
				}
				cursor += step + 4
			}
		}
		for mi := range menus {
			for si := range menus[mi].Submenus {
				sub := &menus[mi].Submenus[si]
				for range sub.Flags {
					// 块起点是“长度字段之后”的位置，所以是 cursor+4。
					sub.Starts = append(sub.Starts, cursor+4)
					at := cursor
					if at < 0 {
						at = 0
					}
					step, err := readI32(code, int(at))
					if err != nil {
						return Header{}, err
					}
					cursor += step + 4
				}
			}
		}
	}
	return Header{
		Labels:      labels,
		Menus:       menus,
		MenuStrings: menuStrings,
		MenuStart:   menuStart,
		Loopback:    loopback,
		CodeOffset:  codeOffset,
	}, nil
}

// ParseValue 解析 AVG32 的紧凑整数/变量引用编码，返回值和占用的字节数。
//
// 首字节高半字节里的低 3 位是总长度，低半字节是最低 4 位数值；其余字节
// 按小端反向拼接（最后一个字节是次高 8 位）。最高位 0x80 表示变量引用。
func ParseValue(data []byte) (Value, int, error) {
	if len(data) == 0 {
		return Value{}, 0, fmt.Errorf("avg32: missing scene value")
	}
	first := data[0]
	length := int((first >> 4) & 0x07)
	if length == 0 || length > len(data) {
		return Value{}, 0, fmt.Errorf("avg32: malformed compact scene value")
	}
	var value uint32
	for i := length - 1; i >= 1; i-- {
		value = (value << 8) | uint32(data[i])
	}
	value = (value << 4) | uint32(first&0x0f)
	kind := Constant
	if first&0x80 != 0 {
		kind = Variable
	}
	return Value{Value: value, Kind: kind}, length, nil
}
