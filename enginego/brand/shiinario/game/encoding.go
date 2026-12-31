package game

import (
	"strings"

	"kizuna/enginego/core/textcodec"
)

// DecodeCP932 是 decodeCP932 的导出薄封装，供 session/runtime 适配脚本路径等
// 需要与 OpenShiina 逐字节一致的 CP932 解码场景使用。解码行为完全不变：
// 非法前导/尾字节按原版规则回退，不做 U+FFFD 替换。
func DecodeCP932(data []byte) string {
	return decodeCP932(data)
}

// decodeCP932 复刻 OpenShiina Text::Cp932ToUtf8 的“宽容”行为。
//
// 为什么不用直接 textcodec.DecodeCP932：原生解码器对非法字节的替换值与它不同。
// 这里保留原版的精确规则（RIO.INI / 旧 INI / 剧本名的兼容性依赖这些边角行为）：
//
//   - 非前导字节（0x00–0x7F、0xA1–0xDF、0x80 等）按 CP932 单字节表映射；
//     单字节表里的空洞（没有对应字符的高字节）输出 '?'。
//   - 0x81–0x9F、0xE0–0xFC 视为前导字节，并且“无条件吃掉下一个字节”——
//     即使下一个字节不是合法尾字节。这模拟 .NET code page 932 的 DFS 状态机。
//   - 前导字节在文件末尾，或双字节对在表里无字符时，输出 U+30FB（片假名中点）。
//     这与 Windows/.NET  decoder 的 fallback 一致；若换成 U+FFFD，旧 INI 的
//     版本串边界可能被改变。
//
// 码表本身来自 core/textcodec（Windows 932 码页），与 OpenShiina 的 Cp932Table.inc 同源。
func decodeCP932(data []byte) string {
	table := textcodec.WinTableFor(textcodec.Cp932)
	var out strings.Builder
	out.Grow(len(data) * 3 / 2)
	for i := 0; i < len(data); i++ {
		lead := data[i]
		if !textcodec.IsCP932Lead(lead) {
			if lead < 0x80 {
				out.WriteRune(rune(lead))
				continue
			}
			if r, ok := table.SingleAt(lead); ok {
				out.WriteRune(r)
			} else {
				// 原版对表中为 0 的高字节单字节写 '?'，不是 U+FFFD。
				out.WriteByte('?')
			}
			continue
		}
		// 前导字节：无论下一字节是什么都消费掉（.NET 932 的行为）。
		if i+1 >= len(data) {
			out.WriteRune(0x30FB)
			continue
		}
		trail := data[i+1]
		i++
		if r, ok := table.RuneAt(lead, trail); ok {
			out.WriteRune(r)
		} else {
			out.WriteRune(0x30FB)
		}
	}
	return out.String()
}

// decodeBOMText 解码“带 BOM 的表文件”，对应 TranslationTables.cpp 的 Tsv::Decode。
//
// 顺序必须严格按原生实现：先 UTF-32 LE（FF FE 00 00），再 UTF-16 LE（FF FE），
// 再 UTF-16 BE（FE FF），最后才是 UTF-8（可带 EF BB BF）。若先判 UTF-16，
// FF FE 00 00 会被读成两个 NUL 字符，Excel 另存的 UTF-32 表就会整体错位。
func decodeBOMText(file []byte) string {
	p := file
	n := len(p)
	if n >= 4 && p[0] == 0xFF && p[1] == 0xFE && p[2] == 0 && p[3] == 0 {
		var out strings.Builder
		out.Grow(n)
		for i := 4; i+3 < n; i += 4 {
			out.WriteRune(rune(littleEndianU32(p[i:])))
		}
		return out.String()
	}
	if n >= 2 && p[0] == 0xFF && p[1] == 0xFE {
		return decodeUTF16(p[2:], false)
	}
	if n >= 2 && p[0] == 0xFE && p[1] == 0xFF {
		return decodeUTF16(p[2:], true)
	}
	skip := 0
	if n >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF {
		skip = 3
	}
	return textcodec.DecodeLooseUtf8(p[skip:])
}

func littleEndianU32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// decodeUTF16 对应原生的 Utf16ToUtf8：正确处理代理对，孤立代理/末尾奇数字节输出 U+FFFD。
func decodeUTF16(data []byte, bigEndian bool) string {
	var out strings.Builder
	out.Grow(len(data))
	for i := 0; i+1 < len(data); i += 2 {
		u := uint16(data[i]) | uint16(data[i+1])<<8
		if bigEndian {
			u = uint16(data[i])<<8 | uint16(data[i+1])
		}
		if u >= 0xD800 && u <= 0xDBFF && i+3 < len(data) {
			v := uint16(data[i+2]) | uint16(data[i+3])<<8
			if bigEndian {
				v = uint16(data[i+2])<<8 | uint16(data[i+3])
			}
			if v >= 0xDC00 && v <= 0xDFFF {
				out.WriteRune(0x10000 + rune(u-0xD800)<<10 + rune(v-0xDC00))
				i += 2
				continue
			}
		}
		if u >= 0xD800 && u <= 0xDFFF {
			out.WriteRune(0xFFFD)
			continue
		}
		out.WriteRune(rune(u))
	}
	if len(data)%2 != 0 {
		out.WriteRune(0xFFFD)
	}
	return out.String()
}
