// 本文件解析旧世代 TMR-Hiro 的“文本 .sct”容器（MAIMIKO 等 2006 年前后作品）。
//
// 容器结构与新世代（u16 长度前缀 + nibble 交换）完全不同：
//
//	u32 count
//	count × { encrypted bytes ... 0x0A }
//
// 每条记录没有长度字段，以原始换行 0x0A 结束；原引擎 sub_40DCE0 逐行
// 解密：`x = rot4(x ^ 0x0A)`，解密后的 0x00 是行尾（原引擎把它替换成 NUL）。
// 翻译工作流可能把记录改写成明文 UTF-8，因此这里同时接受“已解密”的
// 明文记录：只要首字节是已知命令码就按明文处理。
//
// 命令码不是新世代的 (op,arg) 两层结构，而是一张单字节表。为了让上层 VM
// 只写一套逻辑，这里把命令码归一化成新世代的 Op/Arg，并把原命令码放在
// Record.Cmd、把按逗号/空格切开的操作数字段放在 Record.Fields。
package script

import (
	"encoding/binary"
	"fmt"
	"strings"

	"kizuna/enginego/core/textcodec"
)

// Format 标识记录来自哪一代容器。
type Format uint8

const (
	// FormatBinary 是新世代 u16 长度前缀的 .sct。
	FormatBinary Format = iota
	// FormatText 是旧世代 NUL 分隔的文本 .sct（MAIMIKO）。
	FormatText
)

// 旧世代文本容器里实际出现的命令码（按语义分组）。
//
// 这些数字不能和 FormatBinary 的 Op 值混用：Cmd 只用于 Text 分支内部。
const (
	TextCmdNarrate   byte = 0x14 // 旁白
	TextCmdVoiceNarr byte = 0x15 // 资源,旁白
	TextCmdName      byte = 0x16 // 名字,正文
	TextCmdVoiceName byte = 0x17 // 语音,名字,正文
	TextCmdJump      byte = 0x1E
	TextCmdCall      byte = 0x1F
	TextCmdReturn    byte = 0x20
	TextCmdLabel     byte = 0x21
	TextCmdCond      byte = 0x22
	TextCmdChoice    byte = 0x23
	TextCmdMenu24    byte = 0x24
	TextCmdMenu25    byte = 0x25
	TextCmdMenu26    byte = 0x26
	TextCmdMenuEnd   byte = 0x27
	TextCmdMenuBegin byte = 0x28
	TextCmdMenu29    byte = 0x29
	TextCmdGraphic   byte = 0x2A
	TextCmdImage2D   byte = 0x2D
	TextCmdScreenBase byte = 0x2E
	TextCmdMapButton byte = 0x31
)

// IsTextScript 判断数据是否像旧世代文本容器。
//
// 只做结构性判断（u32 计数 + 恰好 count 个 NUL 结尾记录），命令码在
// ParseText 里逐条校验；这样既能识别原版加密数据，也能识别翻译后的
// 明文 UTF-8，不会把新世代二进制 .sct 误认成文本。
func IsTextScript(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	count := int(binary.LittleEndian.Uint32(data[0:4]))
	if count <= 0 || count > 1<<20 {
		return false
	}
	pos := 4
	for i := 0; i < count; i++ {
		end := pos
		for end < len(data) && data[end] != 0x0A {
			end++
		}
		if end >= len(data) {
			return false
		}
		// 空行是合法的空记录（12 条），不要拒绝。
		pos = end + 1
	}
	// 25 个脚本在最后一条记录后还留了一个空行；只允许尾随 0x0A。
	for pos < len(data) && data[pos] == 0x0A {
		pos++
	}
	return pos == len(data)
}

// ParseText 解析旧世代文本 .sct。
func ParseText(name string, data []byte) (*Script, error) {
	if !IsTextScript(data) {
		return nil, fmt.Errorf("tmrhiro/script: %s 不是文本 .sct", name)
	}
	count := int(binary.LittleEndian.Uint32(data[0:4]))
	s := &Script{Name: name, Format: FormatText, Records: make([]Record, 0, count), Labels: make(map[string]int, 64)}
	pos := 4
	chunks := make([][]byte, 0, count)
	for i := 0; i < count; i++ {
		end := pos
		for end < len(data) && data[end] != 0x0A {
			end++
		}
		if end >= len(data) {
			return nil, fmt.Errorf("tmrhiro/script: %s 记录 %d 没有结尾换行", name, i)
		}
		chunks = append(chunks, data[pos:end])
		pos = end + 1
	}
	encrypted := likelyEncryptedText(chunks)
	for i, chunk := range chunks {
		cmd, operand := decodeTextChunk(chunk, encrypted)
		op, arg := textCommand(cmd)
		fields := textFields(cmd, operand)
		s.Records = append(s.Records, Record{
			Index: i, Op: op, Arg: arg, Cmd: cmd, Format: FormatText,
			Raw: operand, Fields: fields,
		})
	}
	s.indexText()
	return s, nil
}

// decodeTextChunk 返回（命令码，解密后的操作数）。
//
// 翻译文件可能是明文 UTF-8：首字节直接是命令码。原版数据首字节是加密后的
// 值（例如 0x14 加密后是 0xE1），因此“首字节是否是已知命令”是可靠的判据。
func decodeTextChunk(chunk []byte, encrypted bool) (byte, []byte) {
	if len(chunk) == 0 {
		return 0, nil
	}
	if !encrypted {
		return chunk[0], chunk[1:]
	}
	decoded := make([]byte, len(chunk))
	for i, b := range chunk {
		x := b ^ 0x0A
		decoded[i] = (x << 4) | ((x >> 4) & 0x0F)
	}
	if len(decoded) > 0 && knownTextCommand(decoded[0]) {
		return decoded[0], decoded[1:]
	}
	// 未知命令也保留，交给 VM no-op；不能因为个别未知码让整部作品打不开。
	return decoded[0], decoded[1:]
}

// likelyEncryptedText 用“命令码命中率”判断整份文件是否加密。
//
// 不能只看第一条：加密后的 0x16（对白）首字节恰好是 0x6B，而 0x6B 本身
// 是合法音频命令，逐条猜会把对白当停止命令。整份文件里加密数据的解密命中
// 率接近 100%，明文翻译则相反。
func likelyEncryptedText(chunks [][]byte) bool {
	rawHits, decHits := 0, 0
	for _, chunk := range chunks {
		if len(chunk) == 0 {
			continue
		}
		if knownTextCommand(chunk[0]) {
			rawHits++
		}
		var first byte
		x := chunk[0] ^ 0x0A
		first = (x << 4) | ((x >> 4) & 0x0F)
		if knownTextCommand(first) {
			decHits++
		}
	}
	return decHits > rawHits
}

func knownTextCommand(cmd byte) bool {
	switch cmd {
	case 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1A, 0x1B,
		0x1E, 0x1F, 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26,
		0x27, 0x28, 0x29, 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x2F,
		0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39,
		0x3A, 0x3B, 0x3C, 0x3D, 0x3E, 0x3F, 0x46, 0x47, 0x48,
		0x49, 0x4A, 0x4B, 0x4C, 0x50, 0x51, 0x55, 0x59, 0x5A,
		0x5B, 0x5C, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66, 0x69,
		0x6A, 0x6B, 0x6E, 0x6F, 0x73, 0x74, 0x76, 0x78, 0x82,
		0x83, 0x8C, 0x8D, 0x8E, 0x8F, 0x90, 0x91, 0x96, 0x97,
		0x98, 0x99, 0x9A, 0x9B, 0x9C, 0x9D, 0xA0, 0xA1, 0xA3,
		0xA4, 0xA5, 0xA6, 0xAA, 0xC8, 0xC9, 0xCA, 0xD2, 0xD3,
		0xD4, 0xD5:
		return true
	default:
		return false
	}
}

// textCommand 把单字节命令码归一到新世代的 Op/Arg。
//
// Arg 只在 VM 的 Text 分支使用；二进制分支永远不会看到 FormatText 的记录。
func textCommand(cmd byte) (uint16, uint16) {
	switch cmd {
	case 0x14:
		return OpText, 0x0000
	case 0x15:
		return OpText, 0x0010
	case 0x16:
		return OpText, 0x0020
	case 0x17:
		return OpText, 0x0030
	case 0x18:
		return OpText, 0x0040
	case 0x19:
		return OpText, 0x0050
	case 0x1A:
		return OpText, 0x0060
	case 0x1B:
		return OpText, 0x0070
	case 0x1E, 0x1F:
		return OpFlow, 0x0010
	case 0x20:
		return OpFlow, 0x0030
	case 0x21:
		return OpFlow, 0x0000
	case 0x22:
		return OpFlow, 0x0040
	case 0x23:
		return OpFlow, 0x0041
	case 0x25, 0x26:
		return OpFlow, 0x0023
	case 0x27, 0x28:
		return OpFlow, 0x0082
	case 0x2E:
		return OpFlow, 0x0092
	case 0x31:
		return OpFlow, 0x0023
	case 0x2A:
		return OpSystem, 0x00C3
	case 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39,
		0x3A, 0x3B, 0x3C, 0x3D, 0x3E, 0x3F, 0x46, 0x47,
		0x48, 0x49, 0x4A, 0x4B, 0x4C, 0x50, 0x51, 0x2D:
		return OpImage, 0x0000
	case 0x5B:
		return OpImage, 0x1009
	case 0x5C:
		return OpImage, 0x00E6
	case 0x59:
		return OpImage, 0x0080
	case 0x5A:
		return OpSystem, 0x0071
	case 0x55:
		return OpMisc, 0x0014
	case 0x64, 0x65, 0x66, 0x69, 0x6A, 0x6B, 0x6E, 0x6F,
		0x73, 0x74, 0x76, 0x78:
		return OpAudio, 0x0000
	case 0x82, 0x9D:
		return OpMisc, 0x0010
	case 0xA0:
		return OpMisc, 0x0014
	case 0xA1:
		return OpMisc, 0x0015
	case 0x96, 0x97, 0x98, 0x99, 0x9A, 0x9B, 0x9C:
		return OpSystem, 0x0090
	case 0x8C, 0x8D, 0x8E, 0x8F, 0x90, 0x91:
		return OpSystem, 0x0080
	case 0xA3, 0xA4, 0xA5, 0xA6, 0xAA:
		return OpSystem, 0x00A0
	case 0xC8, 0xC9, 0xCA:
		return OpSystem, 0x0064
	case 0xD2, 0xD3, 0xD4, 0xD5:
		return OpSystem, 0x00D2
	default:
		return OpMisc, 0x00FF
	}
}

// textFields 把操作数按常见的分隔符切成字段。
//
// 文本命令用逗号；菜单/条件/变量用空格。这里同时给出两种视图：Fields
// 是按逗号切开的字段，Words 是按空格切开的字段（Record.Words）。
func textFields(cmd byte, operand []byte) []string {
	text := DecodeText(operand)
	switch cmd {
	case 0x14:
		// 旁白正文里可能含半角逗号；0x14 没有其他字段，整段保留。
		return []string{strings.TrimSpace(text)}
	case 0x15, 0x16:
		return splitMaxFields(text, ",", 2)
	case 0x17:
		return splitMaxFields(text, ",", 3)
	case 0x18, 0x19, 0x1A, 0x1B:
		return splitMaxFields(text, ",", 3)
	case 0x22:
		// [cmp][type][target]VAR VALUE LABEL
		body := text
		if len(operand) >= 3 {
			body = DecodeText(operand[3:])
		}
		return splitFields(body, " ")
	case 0x25, 0x26:
		// 计数 + 底图/悬停图 + 每个按钮的 12 位十六进制矩形与标签。
		return splitFields(text, ",")
	default:
		if strings.Contains(text, ",") {
			return splitFields(text, ",")
		}
		return []string{strings.TrimSpace(text)}
	}
}

// splitMaxFields 按 sep 切成最多 want 段，余下的全部留在最后一段。
func splitMaxFields(text, sep string, want int) []string {
	if want <= 0 {
		return nil
	}
	parts := make([]string, 0, want)
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] != sep[0] || len(parts) >= want-1 {
			continue
		}
		parts = append(parts, strings.TrimSpace(text[start:i]))
		start = i + 1
	}
	parts = append(parts, strings.TrimSpace(text[start:]))
	return parts
}

func splitFields(text, sep string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, sep)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// indexText 为旧世代脚本建立标签表、章节号/标题。
func (s *Script) indexText() {
	for i := range s.Records {
		r := &s.Records[i]
		if r.Format != FormatText {
			continue
		}
		switch r.Cmd {
		case TextCmdLabel:
			if label := strings.TrimSpace(DecodeText(r.Raw)); label != "" {
				s.Labels[label] = r.Index
			}
		case 0xA0:
			if v, err := parseTextInt(DecodeText(r.Raw)); err == nil {
				s.ID = v
			}
		case 0xA1:
			s.Title = strings.TrimSpace(DecodeText(r.Raw))
		}
	}
}

func parseTextInt(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, fmt.Errorf("empty")
	}
	n := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a number")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

// DecodeTextAuto 解码一段剧本字符串：优先 UTF-8（翻译后的文件），
// 不是严格 UTF-8 时退回 CP932（原版）。UTF-8 判定要求至少有一个
// 多字节字符，避免纯 ASCII 被误判（两者结果相同）。
func DecodeTextAuto(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	if textcodec.HasHighByte(raw) && textcodec.IsStrictUtf8(raw) {
		return textcodec.DecodeUTF8(raw)
	}
	return textcodec.DecodeCP932(raw)
}
