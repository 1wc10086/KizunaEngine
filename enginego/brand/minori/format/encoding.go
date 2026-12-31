// Package format 移植自 Tyranor Next · Minori 的 crates/formats：
// PAZ/MYS/SQZ/ANI 封包、脚本 IR、ASS 字幕、存档与 system.dat 等纯字节格式。
//
// 本包只做字节格式与数据结构，不含 GUI、音频或视频；平台相关的解码留给宿主。
package format

import (
	"fmt"
	"strings"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// decodeWithErrors 用一个 x/text 解码器解码，第二个返回值表示是否出现解码错误。
//
// x/text 的解码器不会返回 error，而是按 WHATWG 规则把非法序列替换成 U+FFFD；
// 这与 Rust encoding_rs 的 had_errors 语义一致，且 CP932/GBK 本身没有任何字符
// 映射到 U+FFFD，所以出现替换字符就一定是输入有非法字节。
func decodeWithErrors(decoder transform.Transformer, bytes []byte) (string, bool) {
	decoded, _, err := transform.Bytes(decoder, bytes)
	text := string(decoded)
	if err != nil {
		return text, true
	}
	return text, strings.ContainsRune(text, '\uFFFD')
}

// CP932ToString 按 CP932（Windows-31J）有损解码，非法序列变成 U+FFFD。
//
// 与原实现一样不返回错误：调用方通常是文件名或脚本文本，宁可带替换字符也要
// 保留其余内容。
func CP932ToString(bytes []byte) string {
	text, _ := decodeWithErrors(japanese.ShiftJIS.NewDecoder(), bytes)
	return text
}

// CP932OrGBKToString 先按 CP932 解码；只有 CP932 出现非法序列时才改用严格
// GBK，GBK 也失败则回退到 CP932 的有损结果。
//
// 汉化补丁常把 CP932 的命令元数据与 GBK 的正文/文件名混在一起，先 CP932 可避免
// 破坏本来合法的日文；严格的 GBK 尝试则保证不会把半个合法序列当正文。
func CP932OrGBKToString(bytes []byte) string {
	first, hadErrors := decodeWithErrors(japanese.ShiftJIS.NewDecoder(), bytes)
	if !hadErrors {
		return first
	}
	// WHATWG 的 GBK 解码器就是 gb18030 解码器，x/text 的 GBK 不含四字节序列，
	// 用 GB18030 才能与原实现保持同样的字节语义。
	if text, gbkErrors := decodeWithErrors(gbkDecoder(), bytes); !gbkErrors {
		return text
	}
	return first
}

// gbkDecoder 返回与 encoding_rs::GBK 语义一致的解码器。
//
// x/text 的 GBK 不接受四字节 gb18030 序列，而 WHATWG 规定 GBK 标签使用
// gb18030 解码器，因此这里用 GB18030。
func gbkDecoder() transform.Transformer {
	return simplifiedchinese.GB18030.NewDecoder()
}

// StringToCP932 按 CP932 编码，无法表示的字符写成十进制 HTML 数字字符引用
// （如 "&#9312;"），与 encoding_rs 的有损编码一致。
func StringToCP932(s string) []byte {
	if encoded, ok := StringToCP932Strict(s); ok {
		return encoded
	}
	var out []byte
	encoder := japanese.ShiftJIS.NewEncoder()
	for _, r := range s {
		part, _, err := transform.Bytes(encoder, []byte(string(r)))
		if err != nil {
			out = append(out, fmt.Sprintf("&#%d;", r)...)
			continue
		}
		out = append(out, part...)
	}
	return out
}

// StringToCP932Strict 只在整串都能用 CP932 表示时返回编码结果。
//
// 第二个返回值对应 Rust 的 Option：false 表示至少有一个字符不可表示，
// 此时返回的字节没有意义。
func StringToCP932Strict(s string) ([]byte, bool) {
	encoded, _, err := transform.Bytes(japanese.ShiftJIS.NewEncoder(), []byte(s))
	return encoded, err == nil
}
