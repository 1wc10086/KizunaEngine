package format

// SJIS 隧道表的显式构造与反向编码（对应 yu-format/src/text.rs 的
// `TunnelTable::from_pairs` / `encode_char` / `pairs`）。
//
// `ParseTunnelTable` 只支持「索引 → 字符」形态（码对由 `IdxToCodePoint`
// 推出）。运行时翻译要在既有表上**追加新分配**的码对，其中一部分来自固定
// 索引、另一部分来自分配算法，两者混在一张表里就无法再用索引表达 —— 因此
// 增加按 `(码对, 字符)` 显式构造的入口。

import (
	"sort"

	"kizuna/enginego/brand/yuris/diag"
)

// TunnelPair 是一条显式隧道映射。
type TunnelPair struct {
	Lead  byte
	Trail byte
	Ch    rune
}

func tunnelPairValid(lead, trail byte) bool {
	leadOK := lead >= 0x81 && lead <= 0x9F || lead >= 0xE0 && lead <= 0xFC
	if !leadOK {
		return false
	}
	standard := trail >= 0x40 && trail <= 0x7E || trail >= 0x80 && trail <= 0xFC
	if standard {
		return true
	}
	// 官方分配算法的低位尾字节；五个保留字节会破坏脚本词法。
	if trail >= 0x01 && trail <= 0x3F {
		switch trail {
		case 0x09, 0x0A, 0x0D, 0x20, 0x2C:
			return false
		}
		return true
	}
	return false
}

// TunnelTableFromPairs 由显式 `(码对, 字符)` 对构造隧道表。
//
// 重复码对/重复字符（同一字符取**最小**码对，与参考 `reverse.entry().or_insert()`）
// 与非法码对均显式报错。结果与 `ParseTunnelTable` 构造的表在 `CharFor`
// 语义上等价，并额外支持 `EncodeChar`（字符 → 码对）。
// 空输入对返回**空表**（参考 `TunnelTable::from_pairs` 对空迭代器不报错，
// 只得到 `is_empty() == true` 的表）：调用方「保留既有表 + 无新分配」的
// 合并结果可能正好为空，把它当错误会让不需要隧道的译文加载失败。
func TunnelTableFromPairs(pairs []TunnelPair) (*TunnelTable, diag.Diag) {
	if len(pairs) == 0 {
		return &TunnelTable{
			chars:   []rune{},
			pairs:   map[byte][]tunnelPair{},
			reverse: map[rune][2]byte{},
			digest:  fnv1a64(nil),
		}, diag.Diag{}
	}
	sorted := make([]TunnelPair, len(pairs))
	copy(sorted, pairs)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Lead != sorted[j].Lead {
			return sorted[i].Lead < sorted[j].Lead
		}
		return sorted[i].Trail < sorted[j].Trail
	})
	t := &TunnelTable{
		chars: make([]rune, 0, len(sorted)),
		pairs: make(map[byte][]tunnelPair, 0xE0),
	}
	// 反向表按码对升序遍历，天然取到每个字符的最小码对。
	t.reverse = make(map[rune][2]byte, len(sorted))
	var digestBytes []byte
	for _, p := range sorted {
		if !tunnelPairValid(p.Lead, p.Trail) {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"隧道码对 %02X%02X 不在可用隧道空间", p.Lead, p.Trail)
		}
		if _, dup := t.CharFor([2]byte{p.Lead, p.Trail}); dup {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"隧道码对 %02X%02X 重复", p.Lead, p.Trail)
		}
		t.chars = append(t.chars, p.Ch)
		t.pairs[p.Lead] = append(t.pairs[p.Lead], tunnelPair{trail: p.Trail, ch: p.Ch})
		if _, seen := t.reverse[p.Ch]; !seen {
			t.reverse[p.Ch] = [2]byte{p.Lead, p.Trail}
		}
		digestBytes = append(digestBytes, p.Lead, p.Trail)
		digestBytes = append(digestBytes, []byte(string(p.Ch))...)
	}
	t.digest = fnv1a64(digestBytes)
	return t, diag.Diag{}
}

// Pairs 是已分配的 `(码对, 字符)`（按码对升序；用于合并/审计）。
func (t *TunnelTable) Pairs() []TunnelPair {
	if t == nil {
		return nil
	}
	out := make([]TunnelPair, 0, len(t.chars))
	for lead, entries := range t.pairs {
		for _, entry := range entries {
			out = append(out, TunnelPair{Lead: lead, Trail: entry.trail, Ch: entry.ch})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Lead != out[j].Lead {
			return out[i].Lead < out[j].Lead
		}
		return out[i].Trail < out[j].Trail
	})
	return out
}

// EncodeChar 是字符 → 隧道码对（同一字符取最小码对）。
//
// 由字节表解析的实例第一次调用时惰性建反向表（按索引升序，天然最小码对）；
// 显式构造的实例在构造函数里已填好。
func (t *TunnelTable) EncodeChar(ch rune) ([2]byte, bool) {
	if t == nil || len(t.chars) == 0 {
		return [2]byte{}, false
	}
	if t.reverse == nil {
		reverse := make(map[rune][2]byte, len(t.chars))
		for idx, candidate := range t.chars {
			lead, trail := IdxToCodePoint(idx)
			if _, seen := reverse[candidate]; !seen {
				reverse[candidate] = [2]byte{lead, trail}
			}
		}
		t.reverse = reverse
	}
	pair, ok := t.reverse[ch]
	return pair, ok
}
