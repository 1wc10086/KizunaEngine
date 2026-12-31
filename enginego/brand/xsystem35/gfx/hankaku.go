// 本文件对应上游 src/hankaku.c / hankaku.h：全角↔半角转换与数字格式化。
//
// 输入输出都是引擎内部的原生字符串：SJIS 分支按原始字节处理，UTF8 分支
// 才按 UTF-8 码点处理。上游的 hankakutable/kanatbl/zenkaku_digits 原样保留；
// 只有 C 里会越界读的边角输入（悬空的首字节、负数字符串）做了安全处理。
package gfx

import (
	"fmt"
	"strconv"
	"strings"
)

// hankakutable 对应上游静态表：0x81-0x83 区的全角符号 → 半角。
var hankakutable = [3][192]byte{{
	// 0x8140 - 0x81ff
	' ', 0xa4, 0xa1, ',', '.', 0xa5, ':', ';',
	'?', '!', 0xde, 0xdf, 0, '`', 0, '^',
	'~', '_', 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0xb0, 0, 0, '/', 0,
	0, 0, '|', 0, 0, 0, '\'', 0,
	'"', '(', ')', 0, 0, '[', ']', '{',
	'}', 0, 0, 0, 0, 0xa2, 0xa3, 0,
	0, 0, 0, '+', '-', 0, 0, 0,
	0, '=', 0, '<', '>', 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, '\\',
	'$', 0, 0, '%', '#', '&', '*', '@',
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
}, {
	// 0x8240 - 0x82ff
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, '0',
	'1', '2', '3', '4', '5', '6', '7', '8',
	'9', 0, 0, 0, 0, 0, 0, 0,
	'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H',
	'I', 'J', 'K', 'L', 'M', 'N', 'O', 'P',
	'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X',
	'Y', 'Z', 0, 0, 0, 0, 0, 0,
	0, 'a', 'b', 'c', 'd', 'e', 'f', 'g',
	'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w',
	'x', 'y', 'z', 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
}, {
	// 0x8340 - 0x83ff
	0xa7, 0xb1, 0xa8, 0xb2, 0xa9, 0xb3, 0xaa, 0xb4,
	0xab, 0xb5, 0xb6, 0, 0xb7, 0, 0xb8, 0,
	0xb9, 0, 0xba, 0, 0xbb, 0, 0xbc, 0,
	0xbd, 0, 0xbe, 0, 0xbf, 0, 0xc0, 0,
	0xc1, 0, 0xaf, 0xc2, 0, 0xc3, 0, 0xc4,
	0, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0,
	0, 0xcb, 0, 0, 0xcc, 0, 0, 0xcd,
	0, 0, 0xce, 0, 0, 0xcf, 0xd0, 0,
	0xd1, 0xd2, 0xd3, 0xac, 0xd4, 0xad, 0xd5, 0xae,
	0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xdb, 0, 0xdc,
	0, 0, 0xa6, 0xdd, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
}}

// kanatbl 对应上游 kanatbl：半角片假名 0xA0-0xDF → 全角 SJIS。
var kanatbl = [...]uint16{
	0x8140, 0x8142, 0x8175, 0x8176, 0x8141, 0x8145, 0x82f0, 0x829f,
	0x82a1, 0x82a3, 0x82a5, 0x82a7, 0x82e1, 0x82e3, 0x82e5, 0x82c1,
	0x815b, 0x82a0, 0x82a2, 0x82a4, 0x82a6, 0x82a8, 0x82a9, 0x82ab,
	0x82ad, 0x82af, 0x82b1, 0x82b3, 0x82b5, 0x82b7, 0x82b9, 0x82bb,
	0x82bd, 0x82bf, 0x82c2, 0x82c4, 0x82c6, 0x82c8, 0x82c9, 0x82ca,
	0x82cb, 0x82cc, 0x82cd, 0x82d0, 0x82d3, 0x82d6, 0x82d9, 0x82dc,
	0x82dd, 0x82de, 0x82df, 0x82e0, 0x82e2, 0x82e4, 0x82e6, 0x82e7,
	0x82e8, 0x82e9, 0x82ea, 0x82eb, 0x82ed, 0x82f1, 0x814a, 0x814b,
}

// zenkakuDigits 对应上游 zenkaku_digits：0-9 与空格的全角 SJIS。
var zenkakuDigits = [...][3]byte{
	{0x82, 0x4f, 0x00}, // 0
	{0x82, 0x50, 0x00}, // 1
	{0x82, 0x51, 0x00}, // 2
	{0x82, 0x52, 0x00}, // 3
	{0x82, 0x53, 0x00}, // 4
	{0x82, 0x54, 0x00}, // 5
	{0x82, 0x55, 0x00}, // 6
	{0x82, 0x56, 0x00}, // 7
	{0x82, 0x57, 0x00}, // 8
	{0x82, 0x58, 0x00}, // 9
	{0x81, 0x40, 0x00}, // space
}

// zen2hanUTF8Table 是上游 zen2han_utf8 的 switch 表：全角 → 半角字符串。
var zen2hanUTF8Table = map[rune]string{
	'’': "'",
	'”': "\"",
	'　': " ",
	'、': "､",
	'。': "｡",
	'「': "｢",
	'」': "｣",
	'゛': "ﾞ",
	'゜': "ﾟ",
	'ァ': "ｧ",
	'ア': "ｱ",
	'ィ': "ｨ",
	'イ': "ｲ",
	'ゥ': "ｩ",
	'ウ': "ｳ",
	'ェ': "ｪ",
	'エ': "ｴ",
	'ォ': "ｫ",
	'オ': "ｵ",
	'カ': "ｶ",
	'キ': "ｷ",
	'ク': "ｸ",
	'ケ': "ｹ",
	'コ': "ｺ",
	'サ': "ｻ",
	'シ': "ｼ",
	'ス': "ｽ",
	'セ': "ｾ",
	'ソ': "ｿ",
	'タ': "ﾀ",
	'チ': "ﾁ",
	'ッ': "ｯ",
	'ツ': "ﾂ",
	'テ': "ﾃ",
	'ト': "ﾄ",
	'ナ': "ﾅ",
	'ニ': "ﾆ",
	'ヌ': "ﾇ",
	'ネ': "ﾈ",
	'ノ': "ﾉ",
	'ハ': "ﾊ",
	'ヒ': "ﾋ",
	'フ': "ﾌ",
	'ヘ': "ﾍ",
	'ホ': "ﾎ",
	'マ': "ﾏ",
	'ミ': "ﾐ",
	'ム': "ﾑ",
	'メ': "ﾒ",
	'モ': "ﾓ",
	'ャ': "ｬ",
	'ヤ': "ﾔ",
	'ュ': "ｭ",
	'ユ': "ﾕ",
	'ョ': "ｮ",
	'ヨ': "ﾖ",
	'ラ': "ﾗ",
	'リ': "ﾘ",
	'ル': "ﾙ",
	'レ': "ﾚ",
	'ロ': "ﾛ",
	'ワ': "ﾜ",
	'ヲ': "ｦ",
	'ン': "ﾝ",
	'・': "･",
	'ー': "ｰ",
	'！': "!",
	'＃': "#",
	'＄': "$",
	'％': "%",
	'＆': "&",
	'（': "(",
	'）': ")",
	'＊': "*",
	'＋': "+",
	'，': ",",
	'－': "-",
	'．': ".",
	'／': "/",
	'０': "0",
	'１': "1",
	'２': "2",
	'３': "3",
	'４': "4",
	'５': "5",
	'６': "6",
	'７': "7",
	'８': "8",
	'９': "9",
	'：': ":",
	'；': ";",
	'＜': "<",
	'＝': "=",
	'＞': ">",
	'？': "?",
	'＠': "@",
	'Ａ': "A",
	'Ｂ': "B",
	'Ｃ': "C",
	'Ｄ': "D",
	'Ｅ': "E",
	'Ｆ': "F",
	'Ｇ': "G",
	'Ｈ': "H",
	'Ｉ': "I",
	'Ｊ': "J",
	'Ｋ': "K",
	'Ｌ': "L",
	'Ｍ': "M",
	'Ｎ': "N",
	'Ｏ': "O",
	'Ｐ': "P",
	'Ｑ': "Q",
	'Ｒ': "R",
	'Ｓ': "S",
	'Ｔ': "T",
	'Ｕ': "U",
	'Ｖ': "V",
	'Ｗ': "W",
	'Ｘ': "X",
	'Ｙ': "Y",
	'Ｚ': "Z",
	'［': "[",
	'］': "]",
	'＾': "^",
	'＿': "_",
	'｀': "`",
	'ａ': "a",
	'ｂ': "b",
	'ｃ': "c",
	'ｄ': "d",
	'ｅ': "e",
	'ｆ': "f",
	'ｇ': "g",
	'ｈ': "h",
	'ｉ': "i",
	'ｊ': "j",
	'ｋ': "k",
	'ｌ': "l",
	'ｍ': "m",
	'ｎ': "n",
	'ｏ': "o",
	'ｐ': "p",
	'ｑ': "q",
	'ｒ': "r",
	'ｓ': "s",
	'ｔ': "t",
	'ｕ': "u",
	'ｖ': "v",
	'ｗ': "w",
	'ｘ': "x",
	'ｙ': "y",
	'ｚ': "z",
	'｛': "{",
	'｜': "|",
	'｝': "}",
	'￣': "~",
	'￥': "\\",
}

// zen2hanSjis 对应 zen2han_sjis：SJIS 全角符号 → 半角，其余原样保留。
func zen2hanSjis(src string) string {
	src = cString(src)
	dst := make([]byte, 0, len(src))
	for i := 0; i < len(src); {
		c0 := src[i]
		i++
		switch {
		case c0 < 0x81:
			dst = append(dst, c0)
		case c0 <= 0x83:
			if i >= len(src) {
				// C 里这里读到结尾 NUL，再以负下标访问表（未定义行为）；
				// 这里只保留首字节。
				dst = append(dst, c0)
				continue
			}
			c1 := src[i]
			i++
			var h byte
			if idx := int(c1) - 0x40; idx >= 0 && idx < len(hankakutable[c0-0x81]) {
				h = hankakutable[c0-0x81][idx]
			}
			if h != 0 {
				dst = append(dst, h)
			} else {
				dst = append(dst, c0, c1)
			}
		case c0 < 0xa0:
			dst = append(dst, c0)
			if i < len(src) {
				dst = append(dst, src[i])
				i++
			}
		case c0 < 0xe0:
			dst = append(dst, c0)
		default:
			dst = append(dst, c0)
			if i < len(src) {
				dst = append(dst, src[i])
				i++
			}
		}
	}
	return string(dst)
}

// zen2hanUTF8 对应 zen2han_utf8：按码点查表，未命中的码点原样输出。
func zen2hanUTF8(src string) string {
	src = cString(src)
	var dst strings.Builder
	dst.Grow(len(src))
	for len(src) > 0 {
		prev := src
		r, rest := UTF8NextCodepoint(src)
		src = rest
		if h, ok := zen2hanUTF8Table[r]; ok {
			dst.WriteString(h)
		} else {
			// 上游把码点的原始字节拷过去（可能是非法 UTF-8）。
			dst.WriteString(prev[:len(prev)-len(rest)])
		}
	}
	return dst.String()
}

// Zen2Han 对应 zen2han：全角→半角。未知编码原样返回（上游返回同一指针）。
func Zen2Han(src string, enc CharacterEncoding) string {
	switch enc {
	case EncodingShiftJIS:
		return zen2hanSjis(src)
	case EncodingUTF8:
		return zen2hanUTF8(src)
	default:
		return src
	}
}

// Han2Zen 对应 han2zen：半角→全角。上游只实现了 SHIFT_JIS，
// 其它编码原样返回。
func Han2Zen(src string, enc CharacterEncoding) string {
	if enc != EncodingShiftJIS {
		return src
	}
	src = cString(src)
	dst := make([]byte, 0, len(src)*2)
	for i := 0; i < len(src); {
		c0 := src[i]
		i++
		switch {
		case c0 == 0x20:
			dst = append(dst, 0x81, 0x40)
		case c0 < 0x80:
			dst = append(dst, c0)
		case c0 >= 0xe0:
			dst = append(dst, c0)
			if i < len(src) {
				dst = append(dst, src[i])
				i++
			}
		case c0 >= 0xa0:
			kana := kanatbl[c0-0xa0]
			dst = append(dst, byte(kana>>8), byte(kana))
		default:
			dst = append(dst, c0)
			if i < len(src) {
				dst = append(dst, src[i])
				i++
			}
		}
	}
	return string(dst)
}

// FormatNumber 对应 format_number：width>0 时右对齐到 width 列，并返回
// 最后 width 个字符（上游返回缓冲区中间的指针）。width<=0 时返回完整数字；
// 上游对负 width 会返回缓冲区外指针，这里按 0 处理。
func FormatNumber(n, width int) string {
	if width > 0 {
		s := fmt.Sprintf("%*d", width, n)
		return s[len(s)-width:]
	}
	return strconv.Itoa(n)
}

// FormatNumberZenkaku 对应 format_number_zenkaku：把数字逐位换成 SJIS 全角。
func FormatNumberZenkaku(n, width int) string {
	s := FormatNumber(n, width)
	var dst strings.Builder
	dst.Grow(len(s) * 2)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == ' ':
			dst.Write(zenkakuDigits[10][:2])
		case c >= '0' && c <= '9':
			dst.Write(zenkakuDigits[c-'0'][:2])
		default:
			// 上游对 '-' 等字符会越界索引 zenkaku_digits；这里原样保留。
			dst.WriteByte(c)
		}
	}
	return dst.String()
}
