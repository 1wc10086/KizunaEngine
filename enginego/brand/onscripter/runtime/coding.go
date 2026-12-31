package runtime

import (
	"unicode/utf8"

	"kizuna/enginego/core/textcodec"
)

// 剧本文本编码。原版用 coding2utf16 的 SJIS/GBK/UTF-8 实现区分；
// 这里保留同样的三种，但复用 core/textcodec 的转换表。
const (
	CodingSJIS = iota
	CodingGBK
	CodingUTF8
)

// FatalError 是原版 errorAndExit 的 Go 等价物。
//
// 原版直接 exit(-1)；在共享库里那会连宿主一起杀掉。这里统一 panic 成
// FatalError，由 session 的 Run/Advance 边界 recover 后转成 wire 错误。
type FatalError struct {
	Message string
}

func (e *FatalError) Error() string { return e.Message }

// DecodeText 把剧本编码的字节转成 UTF-8 交给宿主。
// 剧本缓冲区本身保持原始编码（存档偏移依赖它），只有显示文本需要转换。
func (s *Script) DecodeText(b []byte) string {
	switch s.Coding {
	case CodingUTF8:
		return string(b)
	case CodingGBK:
		return textcodec.DecodeGBK(b)
	default:
		return textcodec.DecodeCP932(b)
	}
}

// DecodeTextString 同 DecodeText，输入是 string。
func (s *Script) DecodeTextString(text string) string {
	return s.DecodeText([]byte(text))
}

// EncodeText 把 UTF-8 文本转回剧本编码（文件名、标签等内部比较用）。
func (s *Script) EncodeText(text string) []byte {
	switch s.Coding {
	case CodingUTF8:
		return []byte(text)
	case CodingGBK:
		if b, err := textcodec.EncodeGBK(text); err == nil {
			return b
		}
	default:
		if b, err := textcodec.EncodeCP932(text); err == nil {
			return b
		}
	}
	return []byte(text)
}

// DetectCoding 根据剧本内容选择编码。
//
// 原版靠命令行 --enc 指定；宿主没有这个选项，所以在打开剧本后自动判断：
// 合法 UTF-8 优先，否则比较 CP932 与 GBK 的合法序列得分。
func (s *Script) DetectCoding() {
	if s.CodingOverride >= 0 {
		s.Coding = s.CodingOverride
		s.ForceUTF8 = s.Coding == CodingUTF8
		return
	}
	if textcodec.IsUtf8Block(s.ScriptBuffer) {
		s.Coding = CodingUTF8
		s.ForceUTF8 = true
		return
	}
	s.ForceUTF8 = false
	if textcodec.ScoreGBK(s.ScriptBuffer) > textcodec.ScoreCP932(s.ScriptBuffer) {
		s.Coding = CodingGBK
	} else {
		s.Coding = CodingSJIS
	}
}

// CharLen 返回 pos 处字符占用的字节数：UTF-8 按 lead byte 计算，
// CP932/GBK 下 >0x80（0xff 除外）是两字节。
func (s *Script) CharLen(b []byte, pos int) int {
	if pos < 0 || pos >= len(b) {
		return 1
	}
	if s.ForceUTF8 {
		if b[pos] < 0x80 {
			return 1
		}
		_, size := utf8.DecodeRune(b[pos:])
		return size
	}
	if b[pos] > 0x80 && b[pos] != 0xff && pos+1 < len(b) && b[pos+1] != 0 {
		return 2
	}
	return 1
}

// CharLenAt 是 CharLen 的便捷版本。
func (s *Script) CharLenAt(pos int) int {
	return s.CharLen(s.ScriptBuffer, pos)
}
