package trace

import (
	"crypto/sha256"
	"encoding/hex"
)

// Sha256 计算内容身份(十六进制小写)。
//
// 为什么用 SHA-256 而不是 FNV:内容身份用于判断"两帧是否逐字节相同"。
// 非加密哈希在长内容上有可构造的碰撞,一旦碰撞就会把不同的帧判成相同,
// 对拍直接失去意义。SHA-256 有标准库实现,不引入新依赖。
func Sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
