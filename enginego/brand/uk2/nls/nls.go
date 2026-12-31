// Package nls 处理 UK2 作品的文本编码。
//
// 原版是 PC-98 时代的 Shift-JIS；汉化/英化补丁可能给出 GBK、Big5 或
// EUC-KR。文件名与剧本字节都按同一套编码解释，所以集中在这里，
// 各处只引用本包，避免每个解析器各自挑选编码导致同一资源名
// 在不同路径上被解成不同的字符串。
package nls

import (
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// Encoding 是一部作品的双字节文本编码。
type Encoding int

const (
	// ShiftJIS 是原版默认编码。
	ShiftJIS Encoding = iota
	GBK
	Big5
	Korean
)

// Codec 返回对应的 x/text 编解码器。
func (e Encoding) Codec() encoding.Encoding {
	switch e {
	case GBK:
		return simplifiedchinese.GBK
	case Big5:
		return traditionalchinese.Big5
	case Korean:
		return korean.EUCKR
	default:
		return japanese.ShiftJIS
	}
}

// Name 是诊断用的稳定英文名。
func (e Encoding) Name() string {
	switch e {
	case GBK:
		return "GBK"
	case Big5:
		return "Big5"
	case Korean:
		return "EUC-KR"
	default:
		return "Shift-JIS"
	}
}

// Decode 把引擎里的原始字节解成 UTF-8 字符串。
//
// 解码失败时不报错而是保留可替换字符：老游戏的封包里常混着
// 半个字符或控制字节，为了一个坏名字放弃整个资源是不可取的。
func (e Encoding) Decode(bytes []byte) string {
	out, err := e.Codec().NewDecoder().Bytes(bytes)
	if err != nil {
		return strings.ToValidUTF8(string(bytes), "\uFFFD")
	}
	return string(out)
}

// IsSingleByte 判断一个字节是否自成字符，与参考实现的
// TextEncoding::is_single_byte 一致：Shift-JIS 的半角片假名
// (0xA0..0xDF) 也是单字节。
func (e Encoding) IsSingleByte(c byte) bool {
	if e == ShiftJIS {
		return c < 0x80 || (c >= 0xa0 && c < 0xe0)
	}
	return c < 0x81 || c == 0xff
}

// Parse 解析宿主/配置里的编码名（不区分大小写），未知值返回 false。
func Parse(name string) (Encoding, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sjis", "shift-jis", "shift_jis", "shiftjis", "cp932", "ms932", "jp":
		return ShiftJIS, true
	case "gbk", "gb2312", "gb18030", "zh-cn", "zh_cn":
		return GBK, true
	case "big5", "zh-tw", "zh_tw":
		return Big5, true
	case "euc-kr", "euckr", "cp949", "ko", "korean":
		return Korean, true
	}
	return ShiftJIS, false
}

// DecodeName 解码资源名并去掉尾部空格（引擎名字用 %-13.13s 填充）。
func DecodeName(e Encoding, bytes []byte) string {
	end := len(bytes)
	for i, b := range bytes {
		if b == 0 {
			end = i
			break
		}
	}
	trimmed := bytes[:end]
	for len(trimmed) > 0 && trimmed[len(trimmed)-1] == ' ' {
		trimmed = trimmed[:len(trimmed)-1]
	}
	return e.Decode(trimmed)
}
