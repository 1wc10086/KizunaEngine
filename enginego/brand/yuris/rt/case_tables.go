package rt

import (
	"embed"
	"strconv"
	"strings"
	"sync"
)

// HANTOZEN/ZENTOHAN 的官方转换表（对应参考实现 yu-rt::case_tables）。
//
// 表字节直接取自官方 0.495 引擎（sha256 4f5eefa3…），data/case-tables-0495.tsv
// 是可审计的转写：
//
//	| 表 | 地址 | 项数 | 语义 |
//	| A | 0x5b5170 | 95 | ASCII 0x20..0x7e → 全角 2 字节 |
//	| K | 0x808840 | 63 | 半角片假名 0xa1..0xdf → 全角 2 字节 |
//	| S | 0x5b5230 | 126 | 全角 → 半角 (src, dst, span) |
//
// 表是数据，不是猜的规则：任何一项都能回指官方 exe 的字节。

//go:embed data/case-tables-0495.tsv
var caseTableFS embed.FS

// WideToNarrow 是全角 → 半角的一项。
type WideToNarrow struct {
	Src  byte
	Dst  uint16
	Span byte
}

// CaseTables 是三张表的只读视图。
type CaseTables struct {
	ASCIIFull    []uint16
	KanaHalf     []uint16
	WideToNarrow []WideToNarrow
}

var (
	caseTablesOnce sync.Once
	caseTables     CaseTables
)

// GetCaseTables 返回官方表（首次访问时解析）。
func GetCaseTables() *CaseTables {
	caseTablesOnce.Do(func() {
		data, err := caseTableFS.ReadFile("data/case-tables-0495.tsv")
		if err != nil {
			return
		}
		caseTables = parseCaseTables(string(data))
	})
	return &caseTables
}

func parseCaseTables(text string) CaseTables {
	var out CaseTables
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		switch parts[0] {
		case "A":
			if len(parts) >= 2 {
				if v, err := strconv.ParseUint(parts[1], 16, 16); err == nil {
					out.ASCIIFull = append(out.ASCIIFull, uint16(v))
				}
			}
		case "K":
			if len(parts) >= 2 {
				if v, err := strconv.ParseUint(parts[1], 16, 16); err == nil {
					out.KanaHalf = append(out.KanaHalf, uint16(v))
				}
			}
		case "S":
			if len(parts) < 4 {
				continue
			}
			src, err1 := strconv.ParseUint(parts[1], 16, 8)
			dst, err2 := strconv.ParseUint(parts[2], 16, 16)
			span, err3 := strconv.ParseUint(parts[3], 10, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				out.WideToNarrow = append(out.WideToNarrow, WideToNarrow{
					Src: byte(src), Dst: uint16(dst), Span: byte(span),
				})
			}
		}
	}
	return out
}

func charLen(codec codecLike, b byte) int {
	if codec.IsLead(b) {
		return 2
	}
	return 1
}

// codecLike 是 format.Codec 的最小接口（避免 import cycle 的别名）。
type codecLike interface{ IsLead(byte) bool }

// hanChar 是 0x46b327：单字节 → 全角码，未命中返回原值。
func hanChar(c byte) uint16 {
	t := GetCaseTables()
	if c >= 0x20 && c <= 0x7e {
		return t.ASCIIFull[c-0x20]
	}
	if c == 0xdc {
		return 0x838f
	}
	if c >= 0xa1 && c <= 0xdf {
		for i := range t.WideToNarrow {
			if c == t.WideToNarrow[i].Src {
				return t.WideToNarrow[i].Dst
			}
		}
	}
	return uint16(c)
}

// zenCode 是 0x46b395：全角码 → 半角码。
func zenCode(code uint16) uint16 {
	t := GetCaseTables()
	for i, v := range t.ASCIIFull {
		if v == code {
			return uint16(0x20 + i)
		}
	}
	if code > 0x8396 {
		return code
	}
	for i := range t.WideToNarrow {
		e := &t.WideToNarrow[i]
		if code == e.Dst {
			return uint16(e.Src)
		}
		// 同一上位字节内、落在 [dst, dst+span) 的码映射到同一半角字符。
		if (code^e.Dst)&0xff00 == 0 && code > e.Dst && code-e.Dst < uint16(e.Span) {
			return uint16(e.Src)
		}
	}
	return code
}

// HantozenWith 是 VARACT[HANTOZEN]：半角→全角。
func HantozenWith(bytes []byte, codec codecLike) []byte {
	t := GetCaseTables()
	out := make([]byte, 0, len(bytes)*2)
	i := 0
	for i < len(bytes) {
		c := bytes[i]
		if charLen(codec, c) > 1 {
			end := i + 2
			if end > len(bytes) {
				end = len(bytes)
			}
			out = append(out, bytes[i:end]...)
			i = end
			continue
		}
		if c >= 0xa1 && c <= 0xdf {
			// 引擎按两个字节读表并原序写出（0x4546ee/0x454700）；
			// TSV 里存的是这两字节的小端 u16，先低字节后高字节。
			v := t.KanaHalf[c-0xa1]
			out = append(out, byte(v&0xff), byte(v>>8))
		} else {
			e := hanChar(c)
			if byte(e&0xff) == c {
				out = append(out, c)
			} else {
				out = append(out, byte(e>>8), byte(e&0xff))
			}
		}
		i++
	}
	return out
}

// ZentohanWith 是 VARACT[ZENTOHAN]：全角→半角。
func ZentohanWith(bytes []byte, codec codecLike) []byte {
	out := make([]byte, 0, len(bytes))
	i := 0
	for i < len(bytes) {
		c := bytes[i]
		if charLen(codec, c) == 2 && i+1 < len(bytes) {
			code := uint16(c)<<8 | uint16(bytes[i+1])
			mapped := zenCode(code)
			if mapped == code {
				out = append(out, c, bytes[i+1])
			} else {
				out = append(out, byte(mapped&0xff))
			}
			i += 2
		} else {
			out = append(out, c)
			i++
		}
	}
	return out
}
