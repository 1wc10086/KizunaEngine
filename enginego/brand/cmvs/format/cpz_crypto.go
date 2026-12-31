package format

import (
	"crypto/md5"
	"encoding/binary"
	"math/bits"
)

// 本文件照抄 Rust cpz/crypto.rs 的共享原语（外层索引、目录/文件索引、资源解密、校验和），
// 只保留解密方向。compress 是经改初始值/输出序的 MD5 压缩轮，CPZ5/6/7 的摘要全走它。
// md5Bytes 用标准库 crypto/md5：Rust 自带实现与 MD5 完全一致（有标准测试向量），效果等价。

var cpzTableBytes = [96]byte{
	0x89, 0xf0, 0x90, 0xcd, 0x82, 0xb7, 0x82, 0xe9, 0x88, 0xab, 0x82, 0xa2, 0x8e, 0x71, 0x82, 0xcd,
	0x83, 0x8a, 0x83, 0x52, 0x82, 0xaa, 0x82, 0xa8, 0x8e, 0x64, 0x92, 0x75, 0x82, 0xab, 0x82, 0xb5,
	0x82, 0xbf, 0x82, 0xe1, 0x82, 0xa2, 0x82, 0xdc, 0x82, 0xb7, 0x81, 0x42, 0x8e, 0xf4, 0x82, 0xed,
	0x82, 0xea, 0x82, 0xbf, 0x82, 0xe1, 0x82, 0xa2, 0x82, 0xdc, 0x82, 0xb7, 0x82, 0xe6, 0x81, 0x60,
	0x81, 0x41, 0x82, 0xc6, 0x82, 0xa2, 0x82, 0xa4, 0x82, 0xa9, 0x82, 0xe0, 0x82, 0xa4, 0x8e, 0xf4,
	0x82, 0xc1, 0x82, 0xbf, 0x82, 0xe1, 0x82, 0xa2, 0x82, 0xdc, 0x82, 0xb5, 0x82, 0xbd, 0x81, 0xf4,
}

func wordLE(b []byte) uint32 { return binary.LittleEndian.Uint32(b[:4]) }

func putWordLE(b []byte, v uint32) { binary.LittleEndian.PutUint32(b[:4], v) }

func md5Bytes(b []byte) [16]byte { return md5.Sum(b) }

func compressBlock(initial [4]uint32, block [16]uint32) [4]uint32 {
	// Go 的常量不能是数组字面量（数组字面量不是常量表达式），用局部变量。
	k64 := [64]uint32{
		0xd76aa478, 0xe8c7b756, 0x242070db, 0xc1bdceee, 0xf57c0faf, 0x4787c62a, 0xa8304613,
		0xfd469501, 0x698098d8, 0x8b44f7af, 0xffff5bb1, 0x895cd7be, 0x6b901122, 0xfd987193,
		0xa679438e, 0x49b40821, 0xf61e2562, 0xc040b340, 0x265e5a51, 0xe9b6c7aa, 0xd62f105d,
		0x02441453, 0xd8a1e681, 0xe7d3fbc8, 0x21e1cde6, 0xc33707d6, 0xf4d50d87, 0x455a14ed,
		0xa9e3e905, 0xfcefa3f8, 0x676f02d9, 0x8d2a4c8a, 0xfffa3942, 0x8771f681, 0x6d9d6122,
		0xfde5380c, 0xa4beea44, 0x4bdecfa9, 0xf6bb4b60, 0xbebfbc70, 0x289b7ec6, 0xeaa127fa,
		0xd4ef3085, 0x04881d05, 0xd9d4d039, 0xe6db99e5, 0x1fa27cf8, 0xc4ac5665, 0xf4292244,
		0x432aff97, 0xab9423a7, 0xfc93a039, 0x655b59c3, 0x8f0ccc92, 0xffeff47d, 0x85845dd1,
		0x6fa87e4f, 0xfe2ce6e0, 0xa3014314, 0x4e0811a1, 0xf7537e82, 0xbd3af235, 0x2ad7d2bb,
		0xeb86d391,
	}
	a, b, c, d := initial[0], initial[1], initial[2], initial[3]
	for i, k := range k64 {
		var f uint32
		var g, shift int
		switch {
		case i <= 15:
			f = d ^ (b & (c ^ d))
			g = i
			shift = [4]int{7, 12, 17, 22}[i%4]
		case i <= 31:
			f = c ^ (d & (b ^ c))
			g = (5*i + 1) % 16
			shift = [4]int{5, 9, 14, 20}[i%4]
		case i <= 47:
			f = b ^ c ^ d
			g = (3*i + 5) % 16
			shift = [4]int{4, 11, 16, 23}[i%4]
		default:
			f = c ^ (b | ^d)
			g = (7 * i) % 16
			shift = [4]int{6, 10, 15, 21}[i%4]
		}
		next := bits.RotateLeft32(a+f+k+block[g], shift) + b
		a, d, c, b = d, c, b, next
	}
	return [4]uint32{a + initial[0], b + initial[1], c + initial[2], d + initial[3]}
}

// customDigest 只压一轮：输入四字 + 0x80填充 + 尾块计数值 128（对应 Rust block[14]=128）。
func customDigest(input [4]uint32, initial [4]uint32) [4]uint32 {
	var block [16]uint32
	copy(block[:4], input[:])
	block[4] = 0x80
	block[14] = 128
	return compressBlock(initial, block)
}

func cpzDigestWords(input [4]uint32) [4]uint32 {
	state := customDigest(input, [4]uint32{0xc74a2b01, 0xe7c8ab8f, 0xd8bedc4e, 0x7302a4c5})
	return [4]uint32{state[3], state[1], state[2], state[0]}
}

type cpzKeys struct {
	key    uint32
	seed   uint32
	digest [4]uint32
}

func keysFromHeader(header []byte) cpzKeys {
	masks := [4]uint32{0x43de7c1a, 0xcc65f416, 0xd016a93d, 0x97a3ba9b}
	var input [4]uint32
	for i := 0; i < 4; i++ {
		input[i] = wordLE(header[32+4*i:]) ^ masks[i]
	}
	hash := cpzDigestWords(input)
	hash[0], hash[2] = hash[2], hash[0]
	hash[2], hash[3] = hash[3], hash[2]
	hash[0] ^= 0x45a76c2f
	hash[1] -= 0x5ba17fcb
	hash[2] ^= 0x79abe8ad
	hash[3] -= 0x1c08561b
	return cpzKeys{
		key: wordLE(header[48:]) ^ 0xae7d39b7,
		seed: bits.RotateLeft32(wordLE(header[56:])^0x37acf832, -5)*0x7da8f173 +
			0x13712765,
		digest: hash,
	}
}

func keysFromHeaderV7(header []byte) cpzKeys {
	keys := keysFromHeader(header)
	masks := [4]uint32{0x43de7c1a, 0xcc65f416, 0xd016a93d, 0x97a3ba9b}
	var input [4]uint32
	for i := 0; i < 4; i++ {
		input[i] = wordLE(header[32+4*i:]) ^ masks[i]
	}
	state := customDigest(input, [4]uint32{0xc74a2b02, 0xe7c8ab8f, 0x38bebc4e, 0x7531a4c3})
	keys.digest = [4]uint32{
		state[2] ^ 0x53a76d2e,
		state[1] + 0x5bb17fda,
		state[0] + 0x6853e14d,
		state[3] ^ 0xf5c6a9a3,
	}
	return keys
}

func (k cpzKeys) directoryKey() [4]uint32 {
	return [4]uint32{
		k.digest[0] ^ (k.key + 0x76a3bf29),
		k.key ^ k.digest[1],
		k.digest[2] ^ (k.key + 0x10000000),
		k.key ^ k.digest[3],
	}
}

func (k cpzKeys) fileKey(directory uint32) [4]uint32 {
	return [4]uint32{
		directory ^ k.digest[0],
		(directory + 0x11003322) ^ k.digest[1],
		directory ^ k.digest[2],
		(directory + 0x34216785) ^ k.digest[3],
	}
}

// substitutionTable 生成字节置换表；乘数通用版 0x1a74f195，CPZ5 各 mode 不同（见 cpz.go）。
func substitutionTable(key, seed, multiplier uint32) [256]byte {
	var table [256]byte
	for i := range table {
		table[i] = byte(i)
	}
	for n := 0; n < 256; n++ {
		table[(key>>16)&255], table[key&255] = table[key&255], table[(key>>16)&255]
		table[(key>>8)&255], table[(key>>24)&255] = table[(key>>24)&255], table[(key>>8)&255]
		key = bits.RotateLeft32(key, -2)*multiplier + seed
	}
	return table
}

func applySubstitution(b []byte, table [256]byte, xorByte byte) {
	for i := range b {
		b[i] = table[b[i]^xorByte]
	}
}

// outerIndexCrypt 是 CPZ6（countdownTail=false）/CPZ7（true）的“外层索引”解密，
// 尾字节移位方式两者不同——这是最易抄错的花点，严格区分。
func outerIndexCrypt(b []byte, key uint32, countdownTail bool) {
	key ^= 0x3795b39a
	var table [24]uint32
	for i := 0; i < 24; i++ {
		table[i] = wordLE(cpzTableBytes[4*i:]) - key
	}
	shift := int(((key ^ (key >> 8) ^ (key >> 16) ^ (key >> 24) ^ 0xfffffffb) & 15) + 7)
	flag := 5
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32((wordLE(b[off:])^table[flag])+0x784c5062, -shift) + 0x01010101
		putWordLE(b[off:], value)
		flag = (flag + 1) % 24
	}
	length := len(b)
	for i := nWords * 4; i < length; i++ {
		var amt int
		if countdownTail {
			amt = length - i
		} else {
			amt = i % 4
		}
		b[i] = (b[i] ^ byte(table[flag]>>(4*amt))) - 0x7d
		flag = (flag + 1) % 24
	}
}

// directoryIndexCore 做目录块解密（置换已在表里生成好，故把表与四字密钥传进来），
// step 为种子递增量（通用 0x10fb562a，CPZ7 为参数^该值）。
func directoryIndexCore(b []byte, sub [256]byte, dk [4]uint32, step uint32) {
	applySubstitution(b, sub, 0x3a)
	seed := uint32(0x76548aef)
	flag := 0
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32((wordLE(b[off:])^dk[flag])-0x4a91c262, 3) - seed
		putWordLE(b[off:], value)
		seed += step
		flag = (flag + 1) & 3
	}
	for i := nWords * 4; i < len(b); i++ {
		b[i] = (b[i] ^ byte(dk[flag]>>6)) + 0x37
		flag = (flag + 1) & 3
	}
}

// fileIndexCore 做单目录内文件块解密；tailAdd 通用 +3，CPZ5 为 +5。
// 种子步长也按版本不同：CPZ5 是 0x2a65cb4e（Rust cpz5.rs:168），CPZ6/7 是
// 0x2a65cb4f。读错种子不会报结构错，只会把文件名/偏移解成垃圾，所以单独拆出带
// 种子的版本，调用方必须按版本传对。
func fileIndexCore(b []byte, sub [256]byte, fk [4]uint32, step uint32, tailAdd byte) {
	fileIndexCoreSeed(b, sub, fk, step, tailAdd, 0x2a65cb4f)
}

func fileIndexCoreSeed(b []byte, sub [256]byte, fk [4]uint32, step uint32, tailAdd byte, seedStart uint32) {
	applySubstitution(b, sub, 0x7e)
	seed := seedStart
	flag := 0
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32((wordLE(b[off:])^fk[flag])-seed, 2) + 0x37a19e8b
		putWordLE(b[off:], value)
		seed -= step
		flag = (flag + 1) & 3
	}
	for i := nWords * 4; i < len(b); i++ {
		b[i] = (b[i] ^ byte(fk[flag]>>4)) + tailAdd
		flag = (flag + 1) & 3
	}
}

type resourceCipher struct {
	table       [256]byte
	baseWords   [16]uint32
	digest      [4]uint32
	initialKey  uint32
	initialFlag int
	tailXor     byte
}

func newResourceCipher(table [256]byte, tableBytes []byte, keys cpzKeys, initialKey uint32, initialFlag int, tailXor byte) resourceCipher {
	shiftByte := byte(keys.digest[1] >> 2)
	var keyBytes [64]byte
	for i := 0; i < 64; i++ {
		keyBytes[i] = shiftByte ^ table[tableBytes[i]]
	}
	var base [16]uint32
	for i := 0; i < 16; i++ {
		base[i] = wordLE(keyBytes[4*i:])
	}
	return resourceCipher{
		table: table, baseWords: base, digest: keys.digest,
		initialKey: initialKey, initialFlag: initialFlag, tailXor: tailXor,
	}
}

func forCpz67Cipher(keys cpzKeys) resourceCipher {
	t := substitutionTable(keys.digest[3], keys.key, 0x1a74f195)
	return newResourceCipher(t, cpzTableBytes[:], keys, 0x2748c39e, 10, 0xae)
}

// decrypt 原地解密资源（CPZ5/6/7 共用）。initialFlag 把 16 字密钥表预旋转对齐
// （CPZ5 为 9，CPZ6/7 为 10），使每个 64 字节块内的下标都从 0 开始。
func (c *resourceCipher) decrypt(b []byte, seed uint32) {
	var dec [16]uint32
	var decShr [16]uint32
	for i := 0; i < 16; i++ {
		dec[i] = c.baseWords[i] ^ seed
	}
	// 旋转会读取尚未遍历的表项，必须先填满整张表。
	for i := range decShr {
		decShr[i] = dec[(i+c.initialFlag)&15] >> 1
	}
	key := c.initialKey
	stepWord := func(raw uint32, i int) uint32 {
		value := ((decShr[i] ^ dec[(key>>6)&15] ^ raw) - seed) ^ c.digest[key&3]
		key = key + seed + value
		return value
	}
	full := len(b) / 64 * 64
	for off := 0; off < full; off += 64 {
		for i := 0; i < 16; i++ {
			o := off + i*4
			putWordLE(b[o:], stepWord(wordLE(b[o:]), i))
		}
	}
	rest := b[full:]
	nWords := len(rest) / 4
	for i := 0; i < nWords; i++ {
		o := i * 4
		putWordLE(rest[o:], stepWord(wordLE(rest[o:]), i))
	}
	for i := nWords * 4; i < len(rest); i++ {
		rest[i] = c.table[rest[i]^c.tailXor]
	}
}

func checksumChunk(sum uint32, b []byte) uint32 {
	nWords := len(b) / 4
	for i := 0; i < nWords; i++ {
		sum += wordLE(b[i*4:])
	}
	for i := nWords * 4; i < len(b); i++ {
		sum += uint32(b[i])
	}
	return sum
}

// dataChecksum 是 CPZ5/6/7 的资源/头校验和（种子 0x5a902b7c）。
func dataChecksum(b []byte) uint32 { return checksumChunk(0x5a902b7c, b) }

// cpz3Checksum 是 CPZ2/3 专用的校验和（种子不同：0x78341256）。
func cpz3Checksum(b []byte) uint32 { return checksumChunk(0x78341256, b) }

// --- CPZ1 字节密码（索引与资源各从 i=0 重启） ---

func cpz1Crypt(ciphertext []byte) {
	phrase := "\x88\xc3\x8d\x86\x82\xcd\x82\xcb\x81\x41\x89\xf0\x90\xcd\x82\xb5\x82\xbf\x82\xe1\x83\x5f\x83\x81\x82\xc8\x82\xcc\x81\x63\x82\xd9\x82\xf1\x82\xc6\x82\xbe\x82\xe6\x81\xf4\x82\xa0\x82\xea\x81\x41\x92\x4e\x82\xc9\x8c\xbe\x82\xc1\x82\xc4\x82\xe9\x82\xcc\x81\x48"
	var key [64]byte
	for i := 0; i < 64; i++ {
		key[i] = phrase[i] + 10
	}
	for i := range ciphertext {
		ciphertext[i] = (ciphertext[i] ^ key[i&63]) - 108
	}
}

// --- CPZ2 字密码（解密方向） ---

func cpz2CryptDecrypt(b []byte, key uint32) {
	phrase := "\x88\xc3\x8d\x86\x82\xcd\x82\xcb\x81\x41\x89\xf0\x90\xcd\x82\xb5\x82\xbf\x82\xe1\x83\x5f\x83\x81\x82\xc8\x82\xcc\x81\x63\x82\xd9\x82\xf1\x82\xc6\x82\xbe\x82\xe6\x81\xf4\x82\xa0\x82\xea\x81\x63\x92\x4e\x82\xc9\x8c\xbe\x82\xc1\x82\xc4\x82\xe9\x82\xcc\x81\x48"
	var base [16]uint32
	for i := 0; i < 64; i++ {
		by := phrase[i] ^ byte(55-byte(i)*41)
		base[i/4] |= uint32(by) << (8 * (i % 4))
	}
	var table [16]uint32
	for i := range table {
		table[i] = base[i] + key
	}
	fold := uint32(5)
	for n := 0; n < 8; n++ {
		fold ^= key >> (4 * n)
	}
	shift := int((fold & 15) + 8)
	flag := 0
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32((wordLE(b[off:])^table[flag])-0x0015c3e7, -shift)
		putWordLE(b[off:], value)
		flag = (flag + 1) & 15
	}
	for i := nWords * 4; i < len(b); i++ {
		xorByte := byte(table[flag] >> (4 * (i - nWords*4)))
		b[i] = (b[i] ^ xorByte) + 55
		flag = (flag + 1) & 15
	}
}

// --- CPZ3 字密码（解密方向） ---

func cpz3CryptDecrypt(b []byte, key uint32) {
	base := [16]uint32{
		0x4d0d4a5e, 0xb3abf3e1, 0x3c37336d, 0x86c3f5f3, 0x7d4f9b89, 0x58d7de11, 0x6367778d,
		0xa5f34629, 0x067fa4b5, 0xed0ae742, 0xb19450cc, 0xe7204a5a, 0xd9af04f5, 0x5d3b687f,
		0xc1c7a6fd, 0xfc502289,
	}
	var table [16]uint32
	for i := range table {
		table[i] = base[i] + key
	}
	fold := uint32(0xfd)
	for n := 0; n < 8; n++ {
		fold ^= key >> (4 * n)
	}
	shift := int((fold & 15) + 8)
	flag := 3
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32((wordLE(b[off:])^table[flag])+0x6e58a5c2, shift)
		putWordLE(b[off:], value)
		flag = (flag + 1) & 15
	}
	// 坑：尾字节移位用 (length-i) 从大到小（length 为尾长度 1..3），与 CPZ2 的正序不同。
	tailLen := len(b) - nWords*4
	for i := 0; i < tailLen; i++ {
		pos := nWords*4 + i
		xorByte := byte(table[flag] >> (4 * (tailLen - i)))
		b[pos] = (b[pos] ^ xorByte) + 0x52
		flag = (flag + 1) & 15
	}
}
