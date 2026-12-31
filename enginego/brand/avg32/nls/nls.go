// Package nls 是 AVG32 作品文本编码的 Go 端口（对应 Rust crates/avg32/src/nls.rs）。
//
// AVG32 作品的剧本、配置和存档都是 Shift-JIS；汉化/英化版会把剧本重新编码成
// GBK、Big5 或 UTF-8。引擎内部一律以"当前编码的原始字节"保存字符串，只在
// 绘制或查文件名时才解码。文件名先按当前编码解释，找不到时再按 Shift-JIS
// 重试一次（翻译版通常只改剧本，资源名保持原样）。
package nls

import (
	"errors"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// Nls 是一种文本编码。
type Nls uint8

const (
	Sjis Nls = iota
	Gbk
	Big5
	Utf8
)

// All 按 Rust 的 Nls::ALL 顺序列出全部编码（全局 current 用它做下标）。
var All = [...]Nls{Sjis, Gbk, Big5, Utf8}

// Name 返回命令行/日志里的稳定名字。
func (n Nls) Name() string {
	switch n {
	case Gbk:
		return "gbk"
	case Big5:
		return "big5"
	case Utf8:
		return "utf8"
	default:
		return "sjis"
	}
}

// Encoding 返回 x/text 的对应编码；UTF-8 返回 nil（不需要转换器）。
//
// encoding_rs 与 x/text 对非法字节的处理略有差异：解码时两者都会替换成
// U+FFFD，因此正常文本完全一致；只有损坏文件的最末尾可能差一个替换符。
func (n Nls) Encoding() encoding.Encoding {
	switch n {
	case Gbk:
		return simplifiedchinese.GBK
	case Big5:
		return traditionalchinese.Big5
	case Sjis:
		return japanese.ShiftJIS
	default:
		return nil
	}
}

// CharLen 是首字节为 first 的字符的字节长度（ASCII 和控制字节为 1）。
//
// 这是 AVG32 自己的判定规则，不能换成 utf8.RuneLen：Shift-JIS 的 0xA0 是
// 单字节而 0x82 是双字节，必须按各编码的前导字节区间区分。
func (n Nls) CharLen(first byte) int {
	switch n {
	case Sjis:
		if (first >= 0x81 && first <= 0x9f) || (first >= 0xe0 && first <= 0xfc) {
			return 2
		}
		return 1
	case Gbk, Big5:
		if first >= 0x81 && first <= 0xfe {
			return 2
		}
		return 1
	default:
		switch {
		case first >= 0xc0 && first <= 0xdf:
			return 2
		case first >= 0xe0 && first <= 0xef:
			return 3
		case first >= 0xf0 && first <= 0xf7:
			return 4
		default:
			return 1
		}
	}
}

// Decode 解码字节串，非法序列替换为 U+FFFD（对应 encoding_rs 的
// decode_without_bom_handling）。
func (n Nls) Decode(bytes []byte) string {
	if n == Utf8 {
		// encoding_rs 的 UTF-8 解码器会把非法序列替换成 U+FFFD；Go 的
		// string 转换会原样保留非法字节，所以逐 rune 走一遍 DecodeRune。
		var builder strings.Builder
		builder.Grow(len(bytes))
		for len(bytes) > 0 {
			r, size := utf8.DecodeRune(bytes)
			builder.WriteRune(r)
			bytes = bytes[size:]
		}
		return builder.String()
	}
	decoded, _ := n.Encoding().NewDecoder().Bytes(bytes)
	return string(decoded)
}

// DecodeStrict 只在字节串完全合法时返回文本。
func (n Nls) DecodeStrict(bytes []byte) (string, bool) {
	if n == Utf8 {
		if !utf8.Valid(bytes) {
			return "", false
		}
		return string(bytes), true
	}
	decoded, err := n.Encoding().NewDecoder().Bytes(bytes)
	if err != nil || strings.ContainsRune(string(decoded), utf8.RuneError) {
		return "", false
	}
	return string(decoded), true
}

// Encode 使用与 Rust encoding_rs 相同的数字字符引用回退，保留无法编码的
// 字符之后的正文。名字输入也依靠编码后的实际字节数来判断长度。
func (n Nls) Encode(text string) []byte {
	if n == Utf8 {
		return []byte(text)
	}
	encoded, _ := encoding.HTMLEscapeUnsupported(n.Encoding().NewEncoder()).Bytes([]byte(text))
	return encoded
}

var errUnknownNls = errors.New("unknown NLS encoding")

// Parse 解析用户/配置里的编码名，接受 Rust 版同一组别名。
func Parse(text string) (Nls, error) {
	key := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		c := text[i]
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !letter {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		key = append(key, c)
	}
	switch string(key) {
	case "sjis", "shiftjis", "cp932", "ms932", "jis", "ja":
		return Sjis, nil
	case "gbk", "gb2312", "gb18030", "cp936", "chs", "zhcn":
		return Gbk, nil
	case "big5", "cp950", "cht", "zhtw":
		return Big5, nil
	case "utf8", "utf", "unicode":
		return Utf8, nil
	}
	return Sjis, errUnknownNls
}

// current 是进程级当前编码（对应 Rust 的 static CURRENT）。
//
// 用 atomic.Uint32 而不是普通全局：打开游戏在主线程，资源加载可能在别的
// goroutine 上读文件名。
var current atomic.Uint32

// Current 返回当前编码。
func Current() Nls {
	index := int(current.Load())
	if index < 0 || index >= len(All) {
		return Sjis
	}
	return All[index]
}

// Set 设置当前编码。
func Set(n Nls) {
	index := 0
	for i, each := range All {
		if each == n {
			index = i
			break
		}
	}
	current.Store(uint32(index))
}

// Decode 用当前编码解码。
func Decode(bytes []byte) string { return Current().Decode(bytes) }

// Encode 用当前编码编码。
func Encode(text string) []byte { return Current().Encode(text) }

// CharLen 用当前编码判断字符长度。
func CharLen(byte0 byte) int { return Current().CharLen(byte0) }

// CharAt 解码 bytes 开头的字符，返回 (字符, 字节长度)。
func CharAt(bytes []byte) (rune, int) {
	if len(bytes) == 0 {
		return 0, 0
	}
	length := CharLen(bytes[0])
	if length > len(bytes) {
		length = len(bytes)
	}
	text := Decode(bytes[:length])
	for _, r := range text {
		return r, length
	}
	return ' ', length
}

// SjisCode 返回字符的 Shift-JIS 编码（空格为 0x8140，A 为 0x41）。
//
// 换行规则与 JIS 索引的书本字体都用它定位字符在日文字形表中的位置。
func SjisCode(r rune) (uint16, bool) {
	encoded, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(string(r)))
	if err != nil || len(encoded) == 0 {
		return 0, false
	}
	switch len(encoded) {
	case 1:
		return uint16(encoded[0]), true
	case 2:
		return uint16(encoded[0])<<8 | uint16(encoded[1]), true
	}
	return 0, false
}

// FromSjis 把引擎内部生成的 Shift-JIS 字节（如全角数字）转成当前编码。
func FromSjis(bytes []byte) []byte {
	if Current() == Sjis {
		return append([]byte(nil), bytes...)
	}
	decoded, _ := japanese.ShiftJIS.NewDecoder().Bytes(bytes)
	return Current().Encode(string(decoded))
}

// DetectTranslation 只用于带 _cn 配置名的发行版。两种中文编码有重叠，
// 以整份配置的解码错误数作线索，避免用纯 ASCII 的标题猜编码。
func DetectTranslation(data []byte) Nls {
	if utf8.Valid(data) {
		for _, b := range data {
			if b >= utf8.RuneSelf {
				return Utf8
			}
		}
		return Gbk
	}
	best := Gbk
	errors := strings.Count(Gbk.Decode(data), "\uFFFD")
	if count := strings.Count(Big5.Decode(data), "\uFFFD"); count < errors {
		best = Big5
	}
	return best
}

// DecodeFileText 解码游戏文件里的文本：先试 UTF-8，再试当前编码，
// 最后退回 Shift-JIS。
//
// 发行版里混着 UTF-8 的纯文本配置（SETUP.INI 常见），先试 UTF-8 可以避免
// 把合法的 UTF-8 日文按 Shift-JIS 解成乱码。
func DecodeFileText(bytes []byte) string { return Current().DecodeFileText(bytes) }

func (n Nls) DecodeFileText(bytes []byte) string {
	if utf8.Valid(bytes) {
		return string(bytes)
	}
	if text, ok := n.DecodeStrict(bytes); ok {
		return text
	}
	return Sjis.Decode(bytes)
}

// DecodeName 解码封包/目录里的文件名：当前编码合法时用它，否则 Shift-JIS。
func DecodeName(bytes []byte) string {
	if text, ok := Current().DecodeStrict(bytes); ok {
		return text
	}
	return Sjis.Decode(bytes)
}

// SjisFallback 返回"按当前编码解出的文件名"的 Shift-JIS 读法（若不同）。
//
// 用于大小写折叠之后的第二次查找：翻译版把资源名也重编码过时，两种读法
// 里总有一种能命中真实文件。
func SjisFallback(name string) (string, bool) {
	n := Current()
	if n == Sjis || isASCII(name) {
		return "", false
	}
	bytes := n.Encode(name)
	fallback, ok := Sjis.DecodeStrict(bytes)
	if !ok || fallback == name {
		return "", false
	}
	return fallback, true
}

func isASCII(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] >= 0x80 {
			return false
		}
	}
	return true
}
