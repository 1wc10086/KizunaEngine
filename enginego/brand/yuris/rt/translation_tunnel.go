package rt

// 隧道表的运行时扩展与 CP932 编码辅助（对应 yu-format/src/text.rs 的
// `TunnelTable::from_pairs` / `encode_char` / `pairs`）。
//
// format 层的 `TunnelTable` 支持按 `(码对, 字符)` 显式构造
// （`format.TunnelTableFromPairs`），因此这里只做「收集既有表 + 合并新分配」
// 与「字符 → 码对」两条薄封装。

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// codecEncodeChar 返回该字符在 codec 中的码位单元（与参考 `encode_char` 同口径）。
//
// ASCII 恒可编码；UTF-8 返回 false（没有 u16 单元）；其余查编码表。
// 返回的单元对双字节字符是 **lead | trail<<8**（与 format 的编码表布局一致）。
func codecEncodeChar(codec format.Codec, ch rune) (uint16, bool) {
	if ch < 0x80 {
		// ASCII 的单元就是字符本身。
		return uint16(ch), true
	}
	if codec == format.CodecUTF8 {
		return 0, false
	}
	raw, d := codec.Encode(string(ch))
	if d.Code != "" || len(raw) == 0 {
		return 0, false
	}
	if len(raw) == 1 {
		return uint16(raw[0]), true
	}
	// 编码输出是 [lead, trail]，与 format 内部码位布局一致。
	return uint16(raw[0]) | uint16(raw[1])<<8, true
}

// tunnelEncodeChar 查隧道表：字符 → 码对（同一字符取最小码对）。
func tunnelEncodeChar(tunnel *format.TunnelTable, ch rune) ([2]byte, bool) {
	if tunnel == nil {
		return [2]byte{}, false
	}
	return tunnel.EncodeChar(ch)
}

// collectTunnelPairs 枚举既有隧道表的 `(码对, 字符)` 对。
func collectTunnelPairs(tunnel *format.TunnelTable) []format.TunnelPair {
	if tunnel == nil {
		return nil
	}
	return tunnel.Pairs()
}

// buildTunnelTable 把既有表与新分配对合并成扩展表。
func buildTunnelTable(base *format.TunnelTable, allocated [][2]byte, mapping map[rune][2]byte) (*format.TunnelTable, diag.Diag) {
	pairs := collectTunnelPairs(base)
	for _, pair := range allocated {
		ch, ok := mappingLookup(mapping, pair)
		if !ok {
			continue
		}
		pairs = append(pairs, format.TunnelPair{Lead: pair[0], Trail: pair[1], Ch: ch})
	}
	return format.TunnelTableFromPairs(pairs)
}

// mappingLookup 反查「码对 → 字符」（分配表规模 = 新增字符数，线性足够）。
func mappingLookup(mapping map[rune][2]byte, pair [2]byte) (rune, bool) {
	for ch, candidate := range mapping {
		if candidate == pair {
			return ch, true
		}
	}
	return 0, false
}
