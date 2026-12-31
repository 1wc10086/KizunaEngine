package format

import (
	"fmt"
	"strings"
)

// ResourceKind 是资源类别，决定用哪一条 RC4 口令。
type ResourceKind uint8

const (
	// ResourceScript 是脚本（.sc）与 #include 的 .inc 文件。
	ResourceScript ResourceKind = iota
	// ResourceImage 是图片（.png）。
	ResourceImage
	// ResourceAudio 是音频（.ogg）以及没有扩展名的条目。
	ResourceAudio
)

// RC4String 返回该类资源的 RC4 口令。
func (k ResourceKind) RC4String() string {
	switch k {
	case ResourceScript:
		return "N426Fd94"
	case ResourceImage:
		return "p37j344s"
	case ResourceAudio:
		return "ol0lOrAf"
	default:
		return ""
	}
}

// ResourceKindFromName 按扩展名判断资源类别。
//
// 第二个返回值对应 Rust 的 Option：false 表示未知扩展名。没有扩展名的条目
// 按音频处理（原实现的规则）；.inc 与脚本同样用脚本密钥。
func ResourceKindFromName(name string) (ResourceKind, bool) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".sc") || strings.HasSuffix(lower, ".inc"):
		return ResourceScript, true
	case strings.HasSuffix(lower, ".png"):
		return ResourceImage, true
	case strings.HasSuffix(lower, ".ogg") || !strings.Contains(lower, "."):
		return ResourceAudio, true
	default:
		return 0, false
	}
}

// KeyString 返回 "<小写名字> <8 位大写十六进制大小> <口令>"。
func KeyString(name string, size uint32, kind ResourceKind) string {
	return fmt.Sprintf("%s %08X %s", strings.ToLower(name), size, kind.RC4String())
}

// KeyBytes 构造资源 RC4 密钥：文件名用 CP932（Windows 原引擎按本地代码页处理
// 全角/日文条目名），只有 CP932 无法表示时才退回 UTF-8。
func KeyBytes(name string, size uint32, password string) []byte {
	lower := strings.ToLower(name)
	out, ok := StringToCP932Strict(lower)
	if !ok {
		out = []byte(lower)
	}
	out = append(out, fmt.Sprintf(" %08X %s", size, password)...)
	return out
}

// RC4Xor 用密钥原地异或 data。
func RC4Xor(key []byte, data []byte) {
	RC4XorSkip(key, 0, data)
}

// RC4XorSkip 先丢弃密钥流的前 skip 字节再原地异或。
//
// PAZ v2 的资源加密按 CRC32(密钥) 推导跳过长度，因此这里必须与 RC4 的
// 逐字节状态推进完全一致；key 为空会 panic（与原实现的取模一致）。
func RC4XorSkip(key []byte, skip int, data []byte) {
	if len(key) == 0 {
		panic("format: RC4 密钥不能为空")
	}
	var s [256]byte
	for i := range s {
		s[i] = byte(i)
	}
	j := 0
	for i := 0; i < 256; i++ {
		j = (j + int(s[i]) + int(key[i%len(key)])) & 0xFF
		s[i], s[j] = s[j], s[i]
	}
	i, j := 0, 0
	for k := 0; k < skip; k++ {
		i = (i + 1) & 0xFF
		j = (j + int(s[i])) & 0xFF
		s[i], s[j] = s[j], s[i]
	}
	for n := range data {
		i = (i + 1) & 0xFF
		j = (j + int(s[i])) & 0xFF
		s[i], s[j] = s[j], s[i]
		data[n] ^= s[(int(s[i])+int(s[j]))&0xFF]
	}
}

// DecodeResource 按资源名、逻辑大小和类别解密 data。
func DecodeResource(name string, size uint32, kind ResourceKind, data []byte) {
	key := KeyBytes(name, size, kind.RC4String())
	RC4Xor(key, data)
}
