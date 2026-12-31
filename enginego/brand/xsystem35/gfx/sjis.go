// 本文件对应上游 src/utfsjis.c / utfsjis.h：SJIS↔UTF-8 转换、字符边界判定。
//
// 与上游的差异：上游用 s2utbl.h 的查表完成 SJIS→Unicode；本移植按共享契约
// 统一使用 core/textcodec 的 DecodeCP932/EncodeCP932，不另带转换表。
package gfx

import (
	"strings"

	"kizuna/enginego/core/textcodec"
)

// CharacterEncoding 对应 utfsjis.h 的 CharacterEncoding。
type CharacterEncoding int

const (
	EncodingShiftJIS CharacterEncoding = iota
	EncodingUTF8
	EncodingGBK
	EncodingMax = EncodingUTF8
)

// MAX_SJIS_BYTES_PAR_CHAR / MAX_UTF8_BYTES_PAR_CHAR。
const (
	MaxSjisBytesParChar = 2
	MaxUTF8BytesParChar = 4
)

// MaxBytesParChar 对应 MAX_BYTES_PAR_CHAR 宏。
func MaxBytesParChar(enc CharacterEncoding) int {
	if enc == EncodingShiftJIS || enc == EncodingGBK {
		return MaxSjisBytesParChar
	}
	return MaxUTF8BytesParChar
}

// CheckSjis1Byte 对应 CHECKSJIS1BYTE：SJIS 双字节字符的首字节
// （0x81-0x9F 或 0xE0-0xFC）。
func CheckSjis1Byte(b byte) bool {
	return b&0xe0 == 0x80 || b&0xe0 == 0xe0
}

// UTF8TrailByte 对应 UTF8_TRAIL_BYTE：把字节当 signed char，值小于 -0x40
// 即 UTF-8 续字节 0x80-0xBF。
func UTF8TrailByte(b byte) bool {
	return int8(b) < -0x40
}

// CodeConv 对应 codeconv。上游用 NULL 表示不支持，这里用 ok 表示。
// 同编码时上游 strdup，Go string 不可变，直接返回原串即可。
func CodeConv(to, from CharacterEncoding, str string) (string, bool) {
	if to == from {
		return str, true
	}
	if to == EncodingUTF8 && from == EncodingShiftJIS {
		return Sjis2Utf(str), true
	}
	if to == EncodingShiftJIS && from == EncodingUTF8 {
		return Utf2Sjis(str), true
	}
	return "", false
}

// Sjis2Utf 对应 sjis2utf。上游逐字节查 s2utbl；这里交给 DecodeCP932，
// 因此非法字节与未定义码位输出 U+FFFD（上游表里用 U+30FB 作替代字符）。
func Sjis2Utf(src string) string {
	return textcodec.DecodeCP932([]byte(cString(src)))
}

// Utf2Sjis 对应 utf2sjis。逐码点用 CP932 编码；0xFF61-0xFF9F 的半角假名
// 直接写成 0xA1-0xDF（与上游一致），无法编码的码点写成 '?'。
func Utf2Sjis(src string) string {
	src = cString(src)
	var dst strings.Builder
	dst.Grow(len(src))
	for len(src) > 0 {
		r, rest := UTF8NextCodepoint(src)
		src = rest
		if r > 0xff60 && r <= 0xff9f {
			dst.WriteByte(byte(r - 0xff60 + 0xa0))
			continue
		}
		b, err := textcodec.EncodeCP932(string(r))
		if err != nil || len(b) == 0 {
			dst.WriteByte('?')
			continue
		}
		dst.Write(b)
	}
	return dst.String()
}

// SjisHasHankaku 对应 sjis_has_hankaku：字符串里是否有半角假名/ASCII 等
// 单字节字符。
func SjisHasHankaku(src string) bool {
	for i := 0; i < len(src) && src[i] != 0; {
		if CheckSjis1Byte(src[i]) {
			i++
		} else {
			return true
		}
		i++
	}
	return false
}

// SjisHasZenkaku 对应 sjis_has_zenkaku：字符串里是否有全角（双字节）字符。
func SjisHasZenkaku(src string) bool {
	for i := 0; i < len(src) && src[i] != 0; i++ {
		if CheckSjis1Byte(src[i]) {
			return true
		}
	}
	return false
}

// UTF8NextCodepoint 对应 utf8_next_codepoint：解码一个码点并返回剩余串。
//
// 与 Go 的 utf8 包不同，上游对非法起始字节只前进 1 字节并返回 '?'，对
// 0xF8 以上的序列返回 U+FFFD 并吞掉后续续字节；这里保持同样的行为。
// 截断的多字节序列按 C 字符串结尾的 NUL 补齐。
func UTF8NextCodepoint(s string) (rune, string) {
	if s == "" {
		return 0, s
	}
	at := func(i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	b := s[0]
	switch {
	case b <= 0x7f:
		return rune(b), s[1:]
	case b <= 0xbf:
		// 非法 UTF-8 起始字节
		return '?', s[1:]
	case b <= 0xdf:
		code := rune(b&0x1f)<<6 | rune(at(1)&0x3f)
		return code, s[min(2, len(s)):]
	case b <= 0xef:
		code := rune(b&0xf)<<12 | rune(at(1)&0x3f)<<6 | rune(at(2)&0x3f)
		return code, s[min(3, len(s)):]
	case b <= 0xf7:
		code := rune(b&0x7)<<18 | rune(at(1)&0x3f)<<12 | rune(at(2)&0x3f)<<6 | rune(at(3)&0x3f)
		return code, s[min(4, len(s)):]
	default:
		// 0xF8 以上：U+FFFD，并吞掉后续续字节
		i := 1
		for i < len(s) && s[i] >= 0x80 && s[i] <= 0xbf {
			i++
		}
		return 0xfffd, s[i:]
	}
}

// AdvanceChar 对应 advance_char：返回下一个字符的起点。
// 未知编码时上游返回 NULL，Go 用空串表示。
func AdvanceChar(s string, enc CharacterEncoding) string {
	switch enc {
	case EncodingShiftJIS:
		return s[sjisCharLen(s):]
	case EncodingGBK:
		return s[gbkCharLen(s):]
	case EncodingUTF8:
		if s == "" {
			return s
		}
		i := 1
		for i < len(s) && UTF8TrailByte(s[i]) {
			i++
		}
		return s[i:]
	}
	return ""
}

// sjisCharLen 返回 SJIS 字符的字节数，与 advance_char 的 SHIFT_JIS 分支一致：
// 双字节首字节且下一字节非 NUL 时为 2，否则为 1。
func sjisCharLen(s string) int {
	if len(s) == 0 {
		return 0
	}
	if CheckSjis1Byte(s[0]) && len(s) > 1 && s[1] != 0 {
		return 2
	}
	return 1
}

func gbkCharLen(s string) int {
	if len(s) == 0 {
		return 0
	}
	if len(s) > 1 && textcodec.IsGBKLead(s[0]) && textcodec.IsGBKTrail(s[1]) {
		return 2
	}
	return 1
}

// cString 截断到第一个 NUL：上游所有字符串 API 都以 C 字符串为准，
// Go string 允许内嵌 NUL，移植时显式还原这一语义。
func cString(s string) string {
	if i := strings.IndexByte(s, 0); i >= 0 {
		return s[:i]
	}
	return s
}
