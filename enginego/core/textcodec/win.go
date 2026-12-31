package textcodec

import (
	"fmt"
	"sync"

	"kizuna/enginego/core/textcodec/tables"
)

// WinTable 是一张 Windows 代码页码表（CP932 / CP936-GBK / CP950-Big5）。
//
// 为什么单独抽出来：yuris 内核必须用 **Windows 码页**而不是 WHATWG 映射
// （PUA、NEC/IBM 选字、别名码的系统首选都不同），而其它 brand 也需要同一套
// 表。表数据放在 core/textcodec/tables，format 层只保留严格/宽容解码与诊断
// 包装，不再各自维护一份（两套表迟早会漂移）。
//
// 约定：Rows 按 `[lead-LeadLo][trail-TrailLo]` 索引，0 = 非法；Single 覆盖
// 0x80..0xFF 单字节；Overrides 是多码一符时的系统首选编码（后写覆盖）。
type WinTable struct {
	LeadLo  byte
	LeadHi  byte
	TrailLo byte
	TrailHi byte
	Single  [0x80]uint16
	Rows    [][]uint16
	// Overrides 是 (Unicode 码位, 编码值) 的系统首选覆盖。
	Overrides [][2]uint16
	Entries   int
	Aliases   int

	once        sync.Once
	encodeCache map[rune]uint16
}

var (
	winCP932 = &WinTable{
		LeadLo: tables.Cp932WinLeadLo, LeadHi: tables.Cp932WinLeadHi,
		TrailLo: tables.Cp932WinTrailLo, TrailHi: tables.Cp932WinTrailHi,
		Single: tables.Cp932WinSingle, Rows: tables.Cp932WinRows,
		Overrides: tables.Cp932WinOverrides,
		Entries:   tables.Cp932WinEntries, Aliases: tables.Cp932WinAliases,
	}
	winGBK = &WinTable{
		LeadLo: tables.GbkWinLeadLo, LeadHi: tables.GbkWinLeadHi,
		TrailLo: tables.GbkWinTrailLo, TrailHi: tables.GbkWinTrailHi,
		Single: tables.GbkWinSingle, Rows: tables.GbkWinRows,
		Overrides: tables.GbkWinOverrides,
		Entries:   tables.GbkWinEntries, Aliases: tables.GbkWinAliases,
	}
	winBig5 = &WinTable{
		LeadLo: tables.Big5WinLeadLo, LeadHi: tables.Big5WinLeadHi,
		TrailLo: tables.Big5WinTrailLo, TrailHi: tables.Big5WinTrailHi,
		Single: tables.Big5WinSingle, Rows: tables.Big5WinRows,
		Overrides: tables.Big5WinOverrides,
		Entries:   tables.Big5WinEntries, Aliases: tables.Big5WinAliases,
	}
)

// WinTableFor 返回编码对应的 Windows 码页表；未知/非码表编码回落到 CP932。
func WinTableFor(encoding Encoding) *WinTable {
	switch encoding {
	case Gbk:
		return winGBK
	case Big5:
		return winBig5
	default:
		return winCP932
	}
}

// unitToRune 过滤零值与 UTF-16 代理区（表里不应出现，但防御畸形数据）。
func unitToRune(unit uint16) (rune, bool) {
	if unit == 0 || (unit >= 0xD800 && unit <= 0xDFFF) {
		return 0, false
	}
	return rune(unit), true
}

// step 从 b[i] 解一步；ok=false 表示非法/不完整。
//
// 单字节表优先：CP932 的 0xA1..0xDF 半角假名与 GBK 的 0x80 欧元符都在
// 这里命中，若先按前导区间判双字节会把它们误读成半个双字节字符。
func (t *WinTable) step(b []byte, i int) (rune, int, bool) {
	lead := b[i]
	if lead >= 0x80 {
		if unit := t.Single[lead-0x80]; unit != 0 {
			if r, ok := unitToRune(unit); ok {
				return r, 1, true
			}
		}
	}
	if i+1 < len(b) && lead >= t.LeadLo && lead <= t.LeadHi {
		trail := b[i+1]
		if trail >= t.TrailLo && trail <= t.TrailHi {
			row := int(lead - t.LeadLo)
			col := int(trail - t.TrailLo)
			if row < len(t.Rows) && col < len(t.Rows[row]) {
				if r, ok := unitToRune(t.Rows[row][col]); ok {
					return r, 2, true
				}
			}
		}
	}
	return 0, 0, false
}

// RuneAt 解码一个双字节单元（路径归一/探测用）。
func (t *WinTable) RuneAt(lead, trail byte) (rune, bool) {
	if lead < t.LeadLo || lead > t.LeadHi || trail < t.TrailLo || trail > t.TrailHi {
		return 0, false
	}
	row := int(lead - t.LeadLo)
	col := int(trail - t.TrailLo)
	if row >= len(t.Rows) || col >= len(t.Rows[row]) {
		return 0, false
	}
	return unitToRune(t.Rows[row][col])
}

// SingleAt 解码一个单字节单元。
func (t *WinTable) SingleAt(b byte) (rune, bool) {
	if b < 0x80 {
		return rune(b), true
	}
	return unitToRune(t.Single[b-0x80])
}

// buildEncodeMap 建反查表：先到先得 + 系统首选覆盖（与 WideCharToMultiByte
// 的别名选择一致）。once 保证并发安全，map 只读共享。
func (t *WinTable) buildEncodeMap() {
	cache := make(map[rune]uint16, 24000)
	for i, unit := range t.Single {
		if r, ok := unitToRune(unit); ok {
			cache[r] = uint16(0x80 + i)
		}
	}
	for ri, row := range t.Rows {
		lead := uint16(t.LeadLo) + uint16(ri)
		for ci, unit := range row {
			r, ok := unitToRune(unit)
			if !ok {
				continue
			}
			if _, exists := cache[r]; !exists {
				trail := uint16(t.TrailLo) + uint16(ci)
				cache[r] = lead | (trail << 8)
			}
		}
	}
	for _, pair := range t.Overrides {
		if r, ok := unitToRune(pair[0]); ok {
			cache[r] = pair[1]
		}
	}
	t.encodeCache = cache
}

// encodeMap 返回反查表（首次调用时构建）。
func (t *WinTable) encodeMap() map[rune]uint16 {
	t.once.Do(t.buildEncodeMap)
	return t.encodeCache
}

// IsBig5Lead 报告 b 是否是 Big5/CP950 的前导字节。
func IsBig5Lead(b byte) bool { return b >= 0x81 && b <= 0xFE }

// IsBig5Trail 报告 b 是否是 CP950 的合法尾字节（0x7F..0xA0 是空洞）。
func IsBig5Trail(b byte) bool {
	return (b >= 0x40 && b <= 0x7E) || (b >= 0xA1 && b <= 0xFE)
}

// DecodeBig5 宽容解码 Big5/CP950：非法/截断序列记 U+FFFD。
//
// 与 DecodeCP932/DecodeGBK 同型，是给通用工具（翻译、文件处理）用的入口；
// yuris 的严格解码走 format.Codec.DecodeStrict（同一张表，失败带字节偏移）。
func DecodeBig5(b []byte) string {
	var out []rune
	for i := 0; i < len(b); {
		lead := b[i]
		switch {
		case lead < 0x80:
			out = append(out, rune(lead))
			i++
		case IsBig5Lead(lead):
			if i+1 >= len(b) || !IsBig5Trail(b[i+1]) {
				out = append(out, 0xFFFD)
				i++
				continue
			}
			if r, ok := winBig5.RuneAt(lead, b[i+1]); ok {
				out = append(out, r)
			} else {
				out = append(out, 0xFFFD)
			}
			i += 2
		default:
			if r, ok := winBig5.SingleAt(lead); ok {
				out = append(out, r)
			} else {
				out = append(out, 0xFFFD)
			}
			i++
		}
	}
	return string(out)
}

// EncodeBig5 把 UTF-8 文本编码成 Big5/CP950；不可映射字符返回错误（含偏移）。
func EncodeBig5(s string) ([]byte, error) {
	m := winBig5.encodeMap()
	out := make([]byte, 0, len(s))
	for i, r := range s {
		if r < 0x80 {
			out = append(out, byte(r))
			continue
		}
		code, ok := m[r]
		if !ok {
			return nil, fmt.Errorf("textcodec: big5 cannot encode U+%04X at offset %d", r, i)
		}
		out = append(out, byte(code&0xFF), byte(code>>8))
	}
	return out, nil
}
