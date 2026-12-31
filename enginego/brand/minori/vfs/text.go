package vfs

import (
	"strings"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// decodeStrict 用 x/text 解码器解码，第二个返回值表示是否成功。
//
// x/text 解码器不返回错误，而是按 WHATWG 规则把非法序列替换成 U+FFFD；
// CP932/GBK 本身没有字符映射到 U+FFFD，所以出现替换字符就说明输入非法。
// 这与 Rust encoding_rs 的 decode_without_replacement 返回 Option 的语义一致。
func decodeStrict(decoder transform.Transformer, bytes []byte) (string, bool) {
	decoded, _, err := transform.Bytes(decoder, bytes)
	text := string(decoded)
	if err != nil || strings.ContainsRune(text, '\uFFFD') {
		return text, false
	}
	return text, true
}

// decodeShiftJISStrict 严格解码 CP932（Windows-31J）。
func decodeShiftJISStrict(bytes []byte) (string, bool) {
	return decodeStrict(japanese.ShiftJIS.NewDecoder(), bytes)
}

// decodeGBKStrict 严格解码 GBK。
//
// WHATWG 的 GBK 标签实际使用 gb18030 解码器，与 format 包保持一致。
func decodeGBKStrict(bytes []byte) (string, bool) {
	return decodeStrict(simplifiedchinese.GB18030.NewDecoder(), bytes)
}
