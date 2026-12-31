package format

// YSTB 分段异或密钥与 CRC-32。
//
// 参考 RxYuris/lib/YurisStaticLibrary/YSTB.cpp `YSTB_Coder::Xor`（分段语义，
// 已与本仓库实证一致）+ 旁线 RE 取证：引擎启动时以表驱动 CRC-32（反射多项式
// 0xEDB88320）计算 CRC32("Yu-ris") = 0xD36FAC96，按大端写入内存
// DAT_00801354..57，得到字节序列 D3 6F AC 96；FUN_004518e9 以该 4 字节对四
// 区段分别从下标 0 异或。
//
// 因此参与异或的密钥字节 = [D3, 6F, AC, 96]，即 u32 0x96AC6FD3 的小端字节序。

// DefaultKeyU32 是默认异或密钥（引擎内存中的小端读数）。
const DefaultKeyU32 uint32 = 0x96AC6FD3

// DefaultKey 是密钥字节序列（异或循环实际使用）。
var DefaultKey = [4]byte{0xD3, 0x6F, 0xAC, 0x96}

// DefaultKeyBytes 是 DefaultKey 的只读别名（对应 Rust `DEFAULT_KEY_BYTES`）。
//
// 调用方常把它当常量用（传指针给 XorSegment）。单独给一个名字是为了让
// 移植过来的代码不必改标识符，也提示"这是 CRC32("Yu-ris") 的大端字节"。
var DefaultKeyBytes = DefaultKey

// CRC32 是标准 CRC-32（反射，多项式 0xEDB88320，初值/终值取反）。
func CRC32(data []byte) uint32 {
	crc := ^uint32(0)
	for _, b := range data {
		crc ^= uint32(b)
		for i := 0; i < 8; i++ {
			mask := -(crc & 1)
			crc = (crc >> 1) ^ (0xEDB88320 & mask)
		}
	}
	return ^crc
}

// XorSegment 用 4 字节密钥对分段做原地异或，每个分段从 key[0] 重新开始。
// 异或是对合运算，同一函数既解密也加密。
func XorSegment(seg []byte, key *[4]byte) {
	for i := range seg {
		seg[i] ^= key[i&3]
	}
}
