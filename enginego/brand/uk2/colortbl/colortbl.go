// Package colortbl 解析 UK2 的 COLOR.BIN/COLOR.TBL 硬件调色板库。
//
// 每个色板 16 色、每色一个 12 位小端字，按 PC-98 的 0xGRB 顺序存储。
// 脚本里的色板号从 1 开始，0 是非法值。
package colortbl

import (
	"fmt"
)

const (
	// ColorsPerBank 是一个色板的颜色数。
	ColorsPerBank = 16
	// BankBytes 是一个色板的字节数。
	BankBytes = ColorsPerBank * 2
	// MaxBanks 是 UK2 支持的最大色板数。
	MaxBanks = 10
)

// Table 是一组色板。
type Table struct {
	banks [][ColorsPerBank]uint16
}

// Parse 解析原始字节。
func Parse(bytes []byte) (Table, error) {
	if len(bytes) == 0 || len(bytes)%BankBytes != 0 {
		return Table{}, fmt.Errorf("uk2: COLOR.TBL length must be a nonzero multiple of %d", BankBytes)
	}
	count := len(bytes) / BankBytes
	if count > MaxBanks {
		return Table{}, fmt.Errorf("uk2: COLOR.TBL has %d banks; UK2 supports at most %d", count, MaxBanks)
	}
	table := Table{banks: make([][ColorsPerBank]uint16, 0, count)}
	for bankIndex := 0; bankIndex < count; bankIndex++ {
		var bank [ColorsPerBank]uint16
		chunk := bytes[bankIndex*BankBytes:]
		for colorIndex := 0; colorIndex < ColorsPerBank; colorIndex++ {
			at := colorIndex * 2
			value := uint16(chunk[at]) | uint16(chunk[at+1])<<8
			if value > 0x0fff {
				return Table{}, fmt.Errorf("uk2: COLOR.TBL bank %d color %d exceeds 12 bits", bankIndex, colorIndex)
			}
			bank[colorIndex] = value
		}
		table.banks = append(table.banks, bank)
	}
	return table, nil
}

// Bank 取一个从 1 开始的色板。
func (t Table) Bank(oneBased uint16) ([ColorsPerBank]uint16, error) {
	if oneBased == 0 {
		return [ColorsPerBank]uint16{}, fmt.Errorf("uk2: COLOR.TBL bank index is one-based")
	}
	index := int(oneBased) - 1
	if index >= len(t.banks) {
		return [ColorsPerBank]uint16{}, fmt.Errorf("uk2: COLOR.TBL bank %d is missing (%d banks loaded)", oneBased, len(t.banks))
	}
	return t.banks[index], nil
}

// Len 是色板数。
func (t Table) Len() int { return len(t.banks) }

// WordToRGB 把 0xGRB 调色板字展开成 8 位 RGB。
func WordToRGB(color uint16) [3]byte {
	return [3]byte{
		byte((color>>4)&0xf) * 17,
		byte((color>>8)&0xf) * 17,
		byte(color&0xf) * 17,
	}
}

// TransitionRGBA 把一个索引图对应的 RGBA 向目标色板插值。
// numerator/denominator 是进度（原版按 16 步渐变）。
func TransitionRGBA(rgba, indexed []byte, target [ColorsPerBank]uint16, numerator, denominator byte) ([]byte, error) {
	if denominator == 0 || numerator > denominator || len(rgba)%4 != 0 || len(rgba) != len(indexed)*8 {
		return nil, fmt.Errorf("uk2: invalid RGBA palette transition parameters")
	}
	var rgb [ColorsPerBank][3]byte
	for i, word := range target {
		rgb[i] = WordToRGB(word)
	}
	out := append([]byte(nil), rgba...)
	scale := uint32(denominator)
	step := uint32(numerator)
	for pixel := 0; pixel < len(rgba)/4; pixel++ {
		packed := indexed[pixel/2]
		var index byte
		if pixel&1 == 0 {
			index = packed >> 4
		} else {
			index = packed & 0x0f
		}
		for channel := 0; channel < 3; channel++ {
			from := uint32(rgba[pixel*4+channel])
			to := uint32(rgb[index][channel])
			out[pixel*4+channel] = byte((from*(scale-step) + to*step) / scale)
		}
	}
	return out, nil
}
