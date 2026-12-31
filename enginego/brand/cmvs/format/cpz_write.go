package format

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/bits"
)

// 本文件对应 Rust cmvs-core 的 CPZ 写入方向，逐段移植自：
//   format/cpz/write.rs        —— 通用重写（解码索引 → 改记录 → 重新编码）
//   format/cpz/write/cipher.rs  —— 索引/资源变换的逆变换
//   format/cpz/write/create.rs  —— CPZ5/6/7 新归档的确定性布局
//   format/cpz/write/flat.rs    —— CPZ1/2/3 扁平归档的创建与重写
//   format/cpz/cpz3/write.rs    —— CPZ3 便捷入口（新归档用零密钥）
//   format/cpz/cpz7/write.rs    —— CPZ7 替换入口（复用通用重写）
//
// 读取方向在 cpz.go，共享原语（密钥派生、摘要、置换表、资源解密）在 cpz_crypto.go；
// 本文件只新增写方向，不改动它们。所有 API 在内存中完成，与既有 Archive 整文件
// 驻留内存的模型一致：BuildCPZ 返回完整归档，WriteCPZ 再写到 io.Writer，
// Archive.Replace 在原归档字节上做替换重写。

// ArchiveFile 是一个文件的原始名字节（通常 SJIS）与明文内容。
type ArchiveFile struct {
	Name []byte
	Data []byte
}

// ArchiveDirectory 是按归档顺序排列的一个目录；空名字表示根目录。
// CPZ1/2/3 没有目录概念，BuildCPZ 会把所有目录里的文件按顺序摊平。
type ArchiveDirectory struct {
	Name  []byte
	Files []ArchiveFile
}

// CPZWriteOptions 选择要构建的容器版本与版本相关参数。
//
// Version 必填：1、2、3、5、6、7。
// Cpz5Mode 仅 CPZ5 使用，0 视为 Rust 的默认 Mode9。
// Cpz7 仅 CPZ7 使用（目录/文件步长、索引种子、资源种子的异或参数）。
// Plaintext 仅 CPZ5/CPZ7 有效：true 表示资源不加密（头部加密模式 0）；
// CPZ6 的 Rust 实现始终加密，故忽略此字段。零值 false 即“加密”，
// 与 Rust 便捷入口 Cpz5Index::write / Cpz6Index::write 的默认行为一致。
type CPZWriteOptions struct {
	Version   int
	Cpz5Mode  Cpz5Mode
	Cpz7      Cpz7Params
	Plaintext bool
}

// BuildCPZ 在内存中构建一份新 CPZ 归档。目录型版本（5/6/7）保留目录名、
// 文件顺序与重名；扁平版本（1/2/3）按目录顺序摊平文件，只使用文件名与内容。
func BuildCPZ(dirs []ArchiveDirectory, opts CPZWriteOptions) ([]byte, error) {
	switch opts.Version {
	case 1, 2, 3:
		var files []ArchiveFile
		for _, d := range dirs {
			files = append(files, d.Files...)
		}
		return buildFlatCPZ(opts.Version, files)
	case 5, 6, 7:
		return buildDirectoryCPZ(opts, dirs)
	}
	return nil, fmt.Errorf("unsupported CPZ version: %d", opts.Version)
}

// BuildCPZ1/2/3 对应 ArchiveVersion::write_flat；CPZ3 另对应 Rust Cpz3Index::write
// （新归档用零密钥）。files 的顺序与重名都原样保留。
func BuildCPZ1(files []ArchiveFile) ([]byte, error) { return buildFlatCPZ(1, files) }
func BuildCPZ2(files []ArchiveFile) ([]byte, error) { return buildFlatCPZ(2, files) }
func BuildCPZ3(files []ArchiveFile) ([]byte, error) { return buildFlatCPZ(3, files) }

// BuildCPZ5 对应 Rust Cpz5Index::write：按给定打包模式、资源加密模式 1 新建。
// mode 为 0 时用默认 Mode9。
func BuildCPZ5(dirs []ArchiveDirectory, mode Cpz5Mode) ([]byte, error) {
	return buildDirectoryCPZ(CPZWriteOptions{Version: 5, Cpz5Mode: mode}, dirs)
}

// BuildCPZ6 对应 Rust Cpz6Index::write：资源加密模式固定为 1。
func BuildCPZ6(dirs []ArchiveDirectory) ([]byte, error) {
	return buildDirectoryCPZ(CPZWriteOptions{Version: 6}, dirs)
}

// BuildCPZ7 对应 Rust DirectoryFormat::Cpz7：encrypted 为 false 时资源不加密。
func BuildCPZ7(dirs []ArchiveDirectory, params Cpz7Params, encrypted bool) ([]byte, error) {
	return buildDirectoryCPZ(CPZWriteOptions{Version: 7, Cpz7: params, Plaintext: !encrypted}, dirs)
}

// WriteCPZ 等价于 BuildCPZ 后把完整字节写入 w。
func WriteCPZ(w io.Writer, dirs []ArchiveDirectory, opts CPZWriteOptions) error {
	b, err := BuildCPZ(dirs, opts)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, bytes.NewReader(b))
	return err
}

// Replace 以本 Archive 打开时的源字节为基础，按条目下标替换明文内容并重写归档。
// replacements 里没有的条目原样复制（复制前校验盘上校验和），索引中的目录结构、
// 文件名、密钥、打包/加密模式全部保留；不能增删条目。对应 Rust
// ArchiveIndex::write_replacements / Cpz7Index::write_replacements。
// a 必须来自 OpenArchive（或至少由完整归档字节填充），否则 data 为空会报错。
func (a *Archive) Replace(replacements map[int][]byte) ([]byte, error) {
	if a == nil {
		return nil, errors.New("nil archive")
	}
	for i, b := range replacements {
		if i < 0 || i >= len(a.infos) || uint64(len(b)) > maxPayload {
			return nil, errors.New("CPZ replacement index or size exceeds bounds")
		}
	}
	if len(a.data) == 0 {
		return nil, errors.New("CPZ archive has no source bytes")
	}
	switch a.Version {
	case 1, 2, 3:
		return a.replaceFlat(replacements)
	case 5, 6, 7:
		return a.replaceDirectory(replacements)
	}
	return nil, fmt.Errorf("unsupported CPZ version: %d", a.Version)
}

// WriteReplacements 等价于 Replace 后把完整归档写入 w（对应 Rust
// ArchiveIndex::write_replacements 的 output 参数）。
func (a *Archive) WriteReplacements(w io.Writer, replacements map[int][]byte) error {
	b, err := a.Replace(replacements)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, bytes.NewReader(b))
	return err
}

// CopyEntryVerified 解密第 i 条并写入 out，对应 Rust copy_entry_verified：
// CPZ1 没有校验和，其余版本在解密前校验盘上（加密后）字节的校验和——
// 这一步已由 ReadEntry 完成。
func (a *Archive) CopyEntryVerified(i int, out io.Writer) error {
	if a == nil || i < 0 || i >= len(a.infos) {
		return errors.New("CPZ entry out of bounds")
	}
	b, err := a.ReadEntry(a.infos[i].entry)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, bytes.NewReader(b))
	return err
}

// VerifyWrittenIndex 对应 Rust verify_written_index：早期读取器容忍 CPZ6 头部
// 未受检字段，发布前这里重算索引 MD5 与头校验和，要求与盘上头部完全一致。
// 其它版本无此额外步骤，直接通过。
func (a *Archive) VerifyWrittenIndex() error {
	if a == nil || a.Version != 6 {
		return nil
	}
	if len(a.data) < 64 {
		return errors.New("truncated CPZ6 header")
	}
	h := append([]byte(nil), a.data[:64]...)
	dirBytes := wordLE(h[8:]) ^ 0x37f298e8
	fileBytes := wordLE(h[12:]) ^ 0x7a6f3a2d
	dataOffset := uint64(64) + uint64(dirBytes) + uint64(fileBytes)
	if dataOffset > uint64(len(a.data)) {
		return errors.New("CPZ6 indexes exceed archive length")
	}
	index := append([]byte(nil), a.data[64:dataOffset]...)
	expected := append([]byte(nil), h...)
	finishCPZHeader(expected, index)
	if !bytes.Equal(expected, h) {
		return errors.New("CPZ6 index digest or header checksum mismatch")
	}
	return nil
}

// ---------- 写方向通用原语（cipher.rs） ----------

// inverseSubstitutionTable 求字节置换表的逆表。
func inverseSubstitutionTable(table [256]byte) [256]byte {
	var inv [256]byte
	for i, b := range table {
		inv[b] = byte(i)
	}
	return inv
}

// substituteInverse 是 applySubstitution 的逆：先查逆表再异或。
func substituteInverse(b []byte, table [256]byte, xorByte byte) {
	inv := inverseSubstitutionTable(table)
	for i := range b {
		b[i] = inv[b[i]] ^ xorByte
	}
}

// directoryIndexEncode 是 directoryIndexCore 的逆变换。
// step 为目录种子步长（通用 0x10fb562a，CPZ7 为参数^该值）。
func directoryIndexEncode(b []byte, sub [256]byte, dk [4]uint32, step uint32) {
	seed := uint32(0x76548aef)
	flag := 0
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32(wordLE(b[off:])+seed, -3) + 0x4a91c262
		putWordLE(b[off:], value^dk[flag])
		seed += step
		flag = (flag + 1) & 3
	}
	for i := nWords * 4; i < len(b); i++ {
		b[i] = (b[i] - 0x37) ^ byte(dk[flag]>>6)
		flag = (flag + 1) & 3
	}
	substituteInverse(b, sub, 0x3a)
}

// fileIndexEncode 是 fileIndexCore 的逆变换。
// early 为 CPZ5：种子初值 0x2a65cb4e（通用 0x2a65cb4f）、尾字节加 5（通用 3）。
func fileIndexEncode(b []byte, sub [256]byte, fk [4]uint32, step uint32, tailAdd byte, early bool) {
	seed := uint32(0x2a65cb4f)
	if early {
		seed = 0x2a65cb4e
	}
	flag := 0
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32(wordLE(b[off:])-0x37a19e8b, -2) + seed
		putWordLE(b[off:], value^fk[flag])
		seed -= step
		flag = (flag + 1) & 3
	}
	for i := nWords * 4; i < len(b); i++ {
		b[i] = (b[i] - tailAdd) ^ byte(fk[flag]>>4)
		flag = (flag + 1) & 3
	}
	substituteInverse(b, sub, 0x7e)
}

// fileIndexDecodeCpz5 是 Rust cpz5.rs file_index 的解码方向。与通用 fileIndexCore
// 的唯一差别是种子初值 0x2a65cb4e（通用 0x2a65cb4f）；cpz.go 的 CPZ5 读取复用了通用
// 版本，而替换重写必须与 Rust 的 CPZ5 编解码严格互逆，故在此单独实现。
func fileIndexDecodeCpz5(b []byte, sub [256]byte, fk [4]uint32, step uint32) {
	applySubstitution(b, sub, 0x7e)
	seed := uint32(0x2a65cb4e)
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
		b[i] = (b[i] ^ byte(fk[flag]>>4)) + 5
		flag = (flag + 1) & 3
	}
}

// outerIndexEncode 是外层索引解密的逆变换（CPZ5/6/7 共用）。
// phrase 为 96 字节短语表（CPZ5 随打包模式不同），add 与 tailSub 也是版本相关常量：
//
//	CPZ5: add=0x784c5962，尾减 0x79（Mode9 为 0x73），尾移位从长到短
//	CPZ6: add=0x784c5062，尾减 0x7d，尾移位按下标 i 递增
//	CPZ7: add=0x784c5062，尾减 0x7d，尾移位从长到短
func outerIndexEncode(b []byte, key uint32, countdownTail bool, phrase []byte, add uint32, tailSub byte) {
	key ^= 0x3795b39a
	var table [24]uint32
	for i := 0; i < 24; i++ {
		table[i] = wordLE(phrase[4*i:]) - key
	}
	shift := int(((key ^ (key >> 8) ^ (key >> 16) ^ (key >> 24) ^ 0xfffffffb) & 15) + 7)
	flag := 5
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32(wordLE(b[off:])-0x01010101, shift) - add
		putWordLE(b[off:], value^table[flag])
		flag = (flag + 1) % 24
	}
	tailLen := len(b) - nWords*4
	for i := 0; i < tailLen; i++ {
		pos := nWords*4 + i
		amt := i
		if countdownTail {
			amt = tailLen - i
		}
		b[pos] = (b[pos] + tailSub) ^ byte(table[flag]>>(4*amt))
		flag = (flag + 1) % 24
	}
}

// encrypt 是 resourceCipher.decrypt 的逆变换：先按密钥表生成掩码，
// 用明文原文推进反馈 key（Rust Resource::transform 的 encode 分支）。
func (c resourceCipher) encrypt(b []byte, seed uint32) {
	inv := inverseSubstitutionTable(c.table)
	var dec [16]uint32
	for i := 0; i < 16; i++ {
		dec[i] = c.baseWords[i] ^ seed
	}
	key := c.initialKey
	flag := c.initialFlag
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		raw := wordLE(b[off:])
		mask := (dec[flag] >> 1) ^ dec[(key>>6)&15]
		value := ((raw ^ c.digest[key&3]) + seed) ^ mask
		putWordLE(b[off:], value)
		key = key + seed + raw
		flag = (flag + 1) & 15
	}
	for i := nWords * 4; i < len(b); i++ {
		b[i] = inv[b[i]] ^ c.tailXor
	}
}

// ---------- 扁平密码的加密方向（cpz1/2/3.rs） ----------

// cpz1Encrypt 是 cpz1Crypt 的逆。密钥不直接复制常量：对全零缓冲解密一次，
// 得到 key-108（逐字节回绕），加回 108 即得原始 64 字节密钥。
func cpz1Encrypt(b []byte) {
	var probe [64]byte
	cpz1Crypt(probe[:])
	for i := range b {
		b[i] = (b[i] + 108) ^ (probe[i&63] + 108)
	}
}

// cpz2Encrypt 是 cpz2CryptDecrypt 的逆。移位公式与解密相同；16 字表通过对全零
// 缓冲调用现有解密反推（table = rotl(decrypted, shift) + 0x0015c3e7），
// 不复制短语常量。
func cpz2Encrypt(b []byte, key uint32) {
	fold := uint32(5)
	for n := 0; n < 8; n++ {
		fold ^= key >> (4 * n)
	}
	shift := int((fold & 15) + 8)
	var probe [64]byte
	cpz2CryptDecrypt(probe[:], key)
	var table [16]uint32
	for i := range table {
		table[i] = bits.RotateLeft32(wordLE(probe[i*4:]), shift) + 0x0015c3e7
	}
	flag := 0
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32(wordLE(b[off:]), shift) + 0x0015c3e7
		putWordLE(b[off:], value^table[flag])
		flag = (flag + 1) & 15
	}
	for i := nWords * 4; i < len(b); i++ {
		b[i] = (b[i] - 55) ^ byte(table[flag]>>(4*(i-nWords*4)))
		flag = (flag + 1) & 15
	}
}

// cpz3Encrypt 是 cpz3CryptDecrypt 的逆；16 字表同样由现有解密在零缓冲上反推：
// table = rotr(decrypted, shift) - 0x6e58a5c2。尾字节移位与解密一致，从长到短。
func cpz3Encrypt(b []byte, key uint32) {
	fold := uint32(0xfd)
	for n := 0; n < 8; n++ {
		fold ^= key >> (4 * n)
	}
	shift := int((fold & 15) + 8)
	var probe [64]byte
	cpz3CryptDecrypt(probe[:], key)
	var table [16]uint32
	// 解密时 flag 从 3 开始：probe 的第 i 个字用的是 table[(i+3)&15]，要放回原下标。
	for i := range table {
		table[(i+3)&15] = bits.RotateLeft32(wordLE(probe[i*4:]), -shift) - 0x6e58a5c2
	}
	flag := 3
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := bits.RotateLeft32(wordLE(b[off:]), -shift) - 0x6e58a5c2
		putWordLE(b[off:], value^table[flag])
		flag = (flag + 1) & 15
	}
	tailLen := len(b) - nWords*4
	for i := 0; i < tailLen; i++ {
		pos := nWords*4 + i
		xorByte := byte(table[flag] >> (4 * (tailLen - i)))
		b[pos] = (b[pos] - 0x52) ^ xorByte
		flag = (flag + 1) & 15
	}
}

// flatCrypt 统一 CPZ1/2/3 的加解密入口；CPZ1 忽略 key。
func flatCrypt(b []byte, version int, key uint32, encrypt bool) {
	switch version {
	case 1:
		if encrypt {
			cpz1Encrypt(b)
		} else {
			cpz1Crypt(b)
		}
	case 2:
		if encrypt {
			cpz2Encrypt(b, key)
		} else {
			cpz2CryptDecrypt(b, key)
		}
	case 3:
		if encrypt {
			cpz3Encrypt(b, key)
		} else {
			cpz3CryptDecrypt(b, key)
		}
	}
}

// ---------- 目录型归档的资源密码与种子 ----------

// cpzResourceCipher 对应 Rust Cipher::resource 里的 Resource 构造。
func cpzResourceCipher(version int, keys cpzKeys, mode Cpz5Mode) resourceCipher {
	if version == 5 {
		table := substitutionTable(keys.digest[3], keys.key, cpz5Multiplier(mode))
		initialKey := uint32(0x2547a39e)
		tailXor := byte(0xbc)
		if mode == Cpz5Mode9 {
			initialKey = 0x2547b39e
			tailXor = 0xcb
		}
		return newResourceCipher(table, cpz5TableBytes(mode), keys, initialKey, 9, tailXor)
	}
	return forCpz67Cipher(keys)
}

// cpzResourceSeed 与 Archive.resourceSeed（cpz.go）同式，但显式接收密钥/参数，
// 供尚不存在 Archive 的新归档构建使用。注意 CPZ7 的常量是 0xa3c61785，
// 与 CPZ5/6 的 0xa3d61785 差一个 nibble。
func cpzResourceSeed(version int, keys cpzKeys, params Cpz7Params, dirKey, fileKey, dirCount uint32) uint32 {
	sum := dirKey + fileKey
	switch version {
	case 5:
		return (keys.key ^ sum) + dirCount + 0xa3d61785
	case 6:
		return keys.seed ^ ((keys.key ^ sum) + dirCount + 0xa3d61785)
	case 7:
		return keys.seed ^ ((((keys.key ^ sum) + dirCount) ^ params.ResourceKey) + 0xa3c61785)
	}
	return 0
}

// encodeCPZFileBlock 是单目录文件索引块的编码；directory 在新建归档时为 0，
// 在替换重写时为原目录键。CPZ5 走特殊的 early 密钥与 tail+5。
func encodeCPZFileBlock(version int, keys cpzKeys, mode Cpz5Mode, params Cpz7Params, block []byte, directory uint32) {
	early := version == 5
	var sub [256]byte
	var fk [4]uint32
	step := uint32(0x0139fa9b)
	tailAdd := byte(3)
	if early {
		sub = substitutionTable(keys.key, keys.digest[2], cpz5Multiplier(mode))
		fk = [4]uint32{
			directory ^ keys.digest[0],
			(directory + 0x00112233) ^ keys.digest[1],
			directory ^ keys.digest[2],
			(directory + 0x34258765) ^ keys.digest[3],
		}
		tailAdd = 5
	} else {
		sub = substitutionTable(keys.key, keys.digest[2], 0x1a74f195)
		fk = keys.fileKey(directory)
		if version == 7 {
			step = params.FileKey ^ 0x0139fa9b
		}
	}
	fileIndexEncode(block, sub, fk, step, tailAdd, early)
}

// encodeCPZDirectoryBlock 是目录索引块的编码。
func encodeCPZDirectoryBlock(version int, keys cpzKeys, mode Cpz5Mode, params Cpz7Params, block []byte) {
	multiplier := uint32(0x1a74f195)
	step := uint32(0x10fb562a)
	if version == 5 {
		multiplier = cpz5Multiplier(mode)
	}
	if version == 7 {
		step = params.DirectoryKey ^ 0x10fb562a
	}
	sub := substitutionTable(keys.key, keys.digest[1], multiplier)
	directoryIndexEncode(block, sub, keys.directoryKey(), step)
}

// encodeCPZOuterIndex 是外层索引的编码（版本相关的短语表、加法常量与尾字节规则）。
func encodeCPZOuterIndex(version int, mode Cpz5Mode, b []byte, key uint32) {
	switch version {
	case 5:
		tailSub := byte(0x79)
		if mode == Cpz5Mode9 {
			tailSub = 0x73
		}
		outerIndexEncode(b, key, true, cpz5TableBytes(mode), 0x784c5962, tailSub)
	case 6:
		outerIndexEncode(b, key, false, cpzTableBytes[:], 0x784c5062, 0x7d)
	default: // CPZ7
		outerIndexEncode(b, key, true, cpzTableBytes[:], 0x784c5062, 0x7d)
	}
}

// finishCPZHeader 写入索引 MD5 与头部校验和，对应 Rust finish_header：
// CPZ7 的校验和覆盖前 64 字节并把 [64] 的字折进来；CPZ5/6 覆盖前 60 字节。
func finishCPZHeader(header, index []byte) {
	digest := md5Bytes(index)
	copy(header[16:32], digest[:])
	if len(header) == 72 {
		putWordLE(header[68:], dataChecksum(header[:64])-0x5a902b7c+wordLE(header[64:])-0x6dc5a9b4)
	} else {
		putWordLE(header[60:], dataChecksum(header[:60])-0x5a902b7c-0x6dc5a9b4)
	}
}

// ---------- CPZ5/6/7 新建（create.rs） ----------

// validCPZName 对应 Rust valid_name：是否允许空名、长度上限 4096、禁止 NUL。
func validCPZName(name []byte, empty bool) bool {
	return (empty || len(name) != 0) && len(name) <= 4096 && bytes.IndexByte(name, 0) < 0
}

func buildDirectoryCPZ(opts CPZWriteOptions, dirs []ArchiveDirectory) ([]byte, error) {
	version := opts.Version
	early := version == 5
	v7 := version == 7
	mode := opts.Cpz5Mode
	if early {
		if mode == 0 {
			mode = Cpz5Mode9
		}
		if mode < Cpz5Mode5 || mode > Cpz5Mode9 {
			return nil, errors.New("unsupported CPZ5 packing mode")
		}
	}
	encrypted := !opts.Plaintext
	if version == 6 {
		// Rust 的 Cpz6Index::write / DirectoryFormat::Cpz6 固定加密。
		encrypted = true
	}
	fixed := 24
	if v7 {
		fixed = 28
	}
	var dirBytes, fileBytes []byte
	count := 0
	for _, dir := range dirs {
		if !validCPZName(dir.Name, true) {
			return nil, errors.New("invalid CPZ directory name")
		}
		dirBytes = appendWord(dirBytes, uint32(17+len(dir.Name)))
		dirBytes = appendWord(dirBytes, uint32(len(dir.Files)))
		dirBytes = appendWord(dirBytes, uint32(len(fileBytes)))
		dirBytes = appendWord(dirBytes, 0)
		dirBytes = append(dirBytes, dir.Name...)
		dirBytes = append(dirBytes, 0)
		for _, f := range dir.Files {
			if !validCPZName(f.Name, false) || (!v7 && len(f.Name) >= 64) {
				return nil, errors.New("invalid CPZ filename")
			}
			if uint64(len(f.Data)) > maxPayload {
				return nil, errors.New("CPZ resource exceeds allocation limit")
			}
			count++
			if count > 1_000_000 || len(dirBytes)+len(fileBytes)+fixed+1+len(f.Name) > maxPayload {
				return nil, errors.New("CPZ index exceeds allocation limit")
			}
			at := len(fileBytes)
			recordLen := fixed + len(f.Name) + 1
			fileBytes = append(fileBytes, make([]byte, recordLen)...)
			putWordLE(fileBytes[at:], uint32(recordLen))
			copy(fileBytes[at+fixed:], f.Name)
		}
		if len(dirBytes)+len(fileBytes) > maxPayload {
			return nil, errors.New("CPZ index exceeds allocation limit")
		}
	}
	// CPZ7 的索引密钥块：一个只有根叶的 Huffman 树 → 全零密钥。
	// 长度字段 1024，后 12 字节参与 MD5，前 16 字节存摘要；[20..24] 是异或掩码（全零）。
	var keyBlock []byte
	if v7 {
		keyBlock = make([]byte, 28)
		putWordLE(keyBlock[16:], 1024)
		digest := md5Bytes(keyBlock[16:])
		copy(keyBlock[:16], digest[:])
	}
	if len(dirBytes)+len(fileBytes)+len(keyBlock) > maxPayload {
		return nil, errors.New("CPZ index exceeds allocation limit")
	}
	headerSize := 64
	if v7 {
		headerSize = 72
	}
	header := make([]byte, headerSize)
	switch version {
	case 5:
		copy(header[:4], "CPZ5")
	case 6:
		copy(header[:4], "CPZ6")
	case 7:
		copy(header[:4], "CPZ7")
	}
	dirCountMask := uint32(0xfe3a53da)
	dirBytesMask := uint32(0x37f298e8)
	fileBytesMask := uint32(0x7a6f3a2d)
	encModeMask := uint32(0xfb73a956)
	masks := [4]uint32{0x43de7c1a, 0xcc65f416, 0xd016a93d, 0x97a3ba9b}
	if early {
		dirCountMask = 0xfe3a53d9
		dirBytesMask = 0x37f298e7
		fileBytesMask = 0x7a6f3a2c
		encModeMask = 0xfb73a955
		masks = [4]uint32{0x43de7c19, 0xcc65f415, 0xd016a93c, 0x97a3ba9a}
	}
	putWordLE(header[4:], uint32(len(dirs))^dirCountMask)
	putWordLE(header[8:], uint32(len(dirBytes))^dirBytesMask)
	putWordLE(header[12:], uint32(len(fileBytes))^fileBytesMask)
	for i, mask := range masks {
		putWordLE(header[32+i*4:], mask)
	}
	if early {
		putWordLE(header[48:], 0xae7d39bf)
	} else {
		putWordLE(header[48:], 0xae7d39b7)
	}
	var encBit uint32
	if encrypted {
		encBit = 1
	}
	putWordLE(header[52:], encBit^encModeMask)
	if !early {
		putWordLE(header[56:], 0x37acf832)
	}
	var keys cpzKeys
	switch version {
	case 5:
		keys = cpz5KeysForMode(mode, header)
	case 6:
		keys = keysFromHeader(header)
	default: // CPZ7
		putWordLE(header[64:], uint32(len(keyBlock))^0x65ef99f3)
		keys = keysFromHeaderV7(header)
		keys.seed += opts.Cpz7.IndexSeed
	}
	cipher := cpzResourceCipher(version, keys, mode)
	var data []byte
	fileAt := 0
	for _, dir := range dirs {
		start := fileAt
		for _, f := range dir.Files {
			offset := len(data)
			if early && uint64(offset) > uint64(^uint32(0)) {
				return nil, errors.New("CPZ5 data offset exceeds 32 bits")
			}
			chunk := append([]byte(nil), f.Data...)
			if encrypted {
				cipher.encrypt(chunk, cpzResourceSeed(version, keys, opts.Cpz7, 0, 0, uint32(len(dirs))))
			}
			sum := dataChecksum(chunk)
			data = append(data, chunk...)
			putWordLE(fileBytes[fileAt+4:], uint32(offset))
			putWordLE(fileBytes[fileAt+8:], uint32(uint64(offset)>>32))
			putWordLE(fileBytes[fileAt+12:], uint32(len(f.Data)))
			if v7 {
				putWordLE(fileBytes[fileAt+20:], sum)
			} else {
				putWordLE(fileBytes[fileAt+16:], sum)
			}
			fileAt += fixed + 1 + len(f.Name)
		}
		encodeCPZFileBlock(version, keys, mode, opts.Cpz7, fileBytes[start:fileAt], 0)
	}
	encodeCPZDirectoryBlock(version, keys, mode, opts.Cpz7, dirBytes)
	index := append(append([]byte(nil), dirBytes...), fileBytes...)
	encodeCPZOuterIndex(version, mode, index, keys.key)
	index = append(index, keyBlock...)
	finishCPZHeader(header, index)
	out := append(header, index...)
	out = append(out, data...)
	return out, nil
}

// appendWord 追加一个小端 u32。
func appendWord(b []byte, v uint32) []byte {
	var w [4]byte
	putWordLE(w[:], v)
	return append(b, w[:]...)
}

// ---------- CPZ1/2/3 新建（flat.rs + cpz3/write.rs） ----------

func buildFlatCPZ(version int, files []ArchiveFile) ([]byte, error) {
	if len(files) > 1_000_000 {
		return nil, errors.New("flat archive file count exceeds allocation limit")
	}
	var index []byte
	for _, f := range files {
		name := f.Name
		if len(name) == 0 || bytes.IndexByte(name, 0) >= 0 || (version == 3 && len(name) > 4096) {
			return nil, errors.New("invalid flat archive filename")
		}
		if uint64(len(f.Data)) > maxPayload {
			return nil, errors.New("CPZ resource exceeds allocation limit")
		}
		if len(name)+25 > maxPayload-len(index) {
			return nil, errors.New("flat archive index exceeds allocation limit")
		}
		at := len(index)
		recordLen := 25 + len(name)
		index = append(index, make([]byte, recordLen)...)
		putWordLE(index[at:], uint32(recordLen))
		switch version {
		case 2:
			putWordLE(index[at+20:], cpz2FileKeyMask)
		case 3:
			putWordLE(index[at+20:], cpz3FileKeyMask)
		}
		copy(index[at+24:], name)
		// 末尾终止符由 make 的零填充提供。
	}
	headerSize := 16
	if version != 1 {
		headerSize = 20
	}
	var countMask, sizeMask uint32
	switch version {
	case 2:
		countMask, sizeMask = 0xe47c59f3, 0x3f71de2a
	case 3:
		countMask, sizeMask = 0x5e9c4f37, 0xf32aed17
	}
	header := make([]byte, headerSize)
	copy(header[:4], []byte{'C', 'P', 'Z', byte('0' + version)})
	putWordLE(header[4:], uint32(len(files))^countMask)
	putWordLE(header[8:], uint32(len(index))^sizeMask)
	switch version {
	case 2:
		putWordLE(header[16:], cpz2IndexKeyMask)
	case 3:
		putWordLE(header[16:], cpz3IndexKeyMask)
	}
	var data []byte
	at := 0
	for _, f := range files {
		offset := len(data)
		if uint64(offset) > uint64(^uint32(0)) {
			return nil, errors.New("flat archive data offset exceeds 32 bits")
		}
		chunk := append([]byte(nil), f.Data...)
		flatCrypt(chunk, version, 0, true)
		data = append(data, chunk...)
		putWordLE(index[at+4:], uint32(len(f.Data)))
		putWordLE(index[at+8:], uint32(offset))
		if version != 1 {
			putWordLE(index[at+16:], cpz3Checksum(chunk))
		}
		at += 25 + len(f.Name)
	}
	flatCrypt(index, version, 0, true)
	if version != 1 {
		putWordLE(header[12:], cpz3Checksum(index))
	}
	out := append(header, index...)
	out = append(out, data...)
	return out, nil
}

// ---------- 替换重写（write.rs / flat.rs） ----------

// sourceEntry 返回条目在源归档中的盘上字节（加密后），并做边界检查。
func (a *Archive) sourceEntry(info *entryInfo) ([]byte, error) {
	e := info.entry
	if e.Offset > uint64(len(a.data)) || e.Size > uint64(len(a.data))-e.Offset {
		return nil, errors.New("CPZ resource exceeds archive length")
	}
	return a.data[e.Offset : e.Offset+e.Size], nil
}

// replaceFlat 对应 Rust write_flat_replacements：在原索引上就地更新
// 大小/偏移/校验和，保留记录长度、名字、原始密钥与索引填充。
func (a *Archive) replaceFlat(replacements map[int][]byte) ([]byte, error) {
	headerSize := 16
	var sizeMask uint32
	switch a.Version {
	case 2:
		headerSize, sizeMask = 20, 0x3f71de2a
	case 3:
		headerSize, sizeMask = 20, 0xf32aed17
	}
	if len(a.data) < headerSize {
		return nil, errors.New("truncated CPZ header")
	}
	header := append([]byte(nil), a.data[:headerSize]...)
	indexBytes := wordLE(header[8:]) ^ sizeMask
	dataStart := uint64(headerSize) + uint64(indexBytes)
	if dataStart > uint64(len(a.data)) {
		return nil, errors.New("CPZ index exceeds archive length")
	}
	index := append([]byte(nil), a.data[headerSize:dataStart]...)
	var indexKey uint32
	if a.Version != 1 {
		if cpz3Checksum(index) != wordLE(header[12:]) {
			return nil, errors.New("CPZ index checksum mismatch")
		}
		if a.Version == 2 {
			indexKey = wordLE(header[16:]) ^ cpz2IndexKeyMask
		} else {
			indexKey = wordLE(header[16:]) ^ cpz3IndexKeyMask
		}
	}
	// CPZ1 的索引同样加密（只是没有校验和），三个版本都必须先解密再改记录。
	flatCrypt(index, a.Version, indexKey, false)
	var data []byte
	off := 0
	for i := range a.infos {
		info := &a.infos[i]
		if off+4 > len(index) {
			return nil, errors.New("truncated CPZ file record")
		}
		length := int(wordLE(index[off:]))
		if length < 25 || off+length > len(index) {
			return nil, errors.New("CPZ record exceeds index or is too short")
		}
		rec := index[off : off+length]
		src, err := a.sourceEntry(info)
		if err != nil {
			return nil, err
		}
		offset := len(data)
		if uint64(offset) > uint64(^uint32(0)) {
			return nil, errors.New("flat archive data offset exceeds 32 bits")
		}
		if replacement, ok := replacements[i]; ok {
			if a.Version != 1 && cpz3Checksum(src) != info.checksum {
				return nil, errors.New("CPZ resource checksum mismatch")
			}
			chunk := append([]byte(nil), replacement...)
			flatCrypt(chunk, a.Version, info.cryptKey, true)
			data = append(data, chunk...)
			putWordLE(rec[4:], uint32(len(replacement)))
			if a.Version != 1 {
				putWordLE(rec[16:], cpz3Checksum(chunk))
			}
		} else {
			if a.Version != 1 && cpz3Checksum(src) != info.checksum {
				return nil, errors.New("CPZ resource checksum mismatch")
			}
			data = append(data, src...)
		}
		putWordLE(rec[8:], uint32(offset))
		off += length
	}
	flatCrypt(index, a.Version, indexKey, true)
	if a.Version != 1 {
		putWordLE(header[12:], cpz3Checksum(index))
	}
	out := append(header, index...)
	out = append(out, data...)
	return out, nil
}

// replaceDirectory 对应 Rust write_replacement_streams 的 CPZ5/6/7 分支：
// 先按打开参数解码整个索引，再逐目录解码文件块、更新记录、重新编码。
func (a *Archive) replaceDirectory(replacements map[int][]byte) ([]byte, error) {
	headerSize := 64
	if a.Version == 7 {
		headerSize = 72
	}
	if len(a.data) < headerSize {
		return nil, errors.New("truncated CPZ header")
	}
	header := append([]byte(nil), a.data[:headerSize]...)
	var dirIdxBytes, fileIdxBytes uint32
	keyBlockLen := 0
	switch a.Version {
	case 5:
		dirIdxBytes = wordLE(header[8:]) ^ 0x37f298e7
		fileIdxBytes = wordLE(header[12:]) ^ 0x7a6f3a2c
	case 6:
		dirIdxBytes = wordLE(header[8:]) ^ 0x37f298e8
		fileIdxBytes = wordLE(header[12:]) ^ 0x7a6f3a2d
	case 7:
		dirIdxBytes = wordLE(header[8:]) ^ 0x37f298e8
		fileIdxBytes = wordLE(header[12:]) ^ 0x7a6f3a2d
		keyBlockLen = int(wordLE(header[64:]) ^ 0x65ef99f3)
		if keyBlockLen < 24 {
			return nil, errors.New("CPZ7 index-key block is too short")
		}
	}
	dataOffset := uint64(headerSize) + uint64(dirIdxBytes) + uint64(fileIdxBytes) + uint64(keyBlockLen)
	if dataOffset > uint64(len(a.data)) {
		return nil, errors.New("CPZ indexes exceed archive length")
	}
	indexWithKey := append([]byte(nil), a.data[headerSize:dataOffset]...)
	indexBytes := int(dirIdxBytes) + int(fileIdxBytes)
	keyBlock := indexWithKey[indexBytes:]
	var indexKey []byte
	if a.Version == 7 {
		key, err := unpackIndexKey(keyBlock)
		if err != nil {
			return nil, err
		}
		indexKey = key
		for i := range indexWithKey[:indexBytes] {
			indexWithKey[i] ^= indexKey[(i+3)%0x3ff]
		}
	}
	work := append([]byte(nil), indexWithKey[:indexBytes]...)
	if a.Version == 5 {
		cpz5OuterIndex(work, a.cpz5Mode, a.keys.key)
	} else {
		outerIndexCrypt(work, a.keys.key, a.Version == 7)
	}
	dirsBytes := work[:dirIdxBytes]
	filesBytes := work[dirIdxBytes:]
	if a.Version == 5 {
		sub := substitutionTable(a.keys.key, a.keys.digest[1], cpz5Multiplier(a.cpz5Mode))
		directoryIndexCore(dirsBytes, sub, a.keys.directoryKey(), 0x10fb562a)
	} else {
		step := uint32(0x10fb562a)
		if a.Version == 7 {
			step = a.cpz7Params.DirectoryKey ^ 0x10fb562a
		}
		sub := substitutionTable(a.keys.key, a.keys.digest[1], 0x1a74f195)
		directoryIndexCore(dirsBytes, sub, a.keys.directoryKey(), step)
	}
	dirs, err := parseDirRecords(dirsBytes, a.dirCount, len(filesBytes))
	if err != nil {
		return nil, err
	}
	var data []byte
	entry := 0
	for d := range dirs {
		block, err := dirBlock(filesBytes, dirs, d)
		if err != nil {
			return nil, err
		}
		var subFile [256]byte
		var fk [4]uint32
		step := uint32(0x0139fa9b)
		tailAdd := byte(3)
		if a.Version == 5 {
			subFile = substitutionTable(a.keys.key, a.keys.digest[2], cpz5Multiplier(a.cpz5Mode))
			fk = [4]uint32{
				dirs[d].key ^ a.keys.digest[0],
				(dirs[d].key + 0x00112233) ^ a.keys.digest[1],
				dirs[d].key ^ a.keys.digest[2],
				(dirs[d].key + 0x34258765) ^ a.keys.digest[3],
			}
			tailAdd = 5
		} else {
			subFile = substitutionTable(a.keys.key, a.keys.digest[2], 0x1a74f195)
			fk = a.keys.fileKey(dirs[d].key)
			if a.Version == 7 {
				step = a.cpz7Params.FileKey ^ 0x0139fa9b
			}
		}
		if a.Version == 5 {
			fileIndexDecodeCpz5(block, subFile, fk, step)
		} else {
			fileIndexCore(block, subFile, fk, step, tailAdd)
		}
		off := 0
		for n := uint32(0); n < dirs[d].count; n++ {
			if off+4 > len(block) {
				return nil, errors.New("truncated CPZ file record")
			}
			length := int(wordLE(block[off:]))
			if length < 25 || off+length > len(block) {
				return nil, errors.New("CPZ record exceeds its index block")
			}
			if entry >= len(a.infos) {
				return nil, errors.New("CPZ file count/length mismatch")
			}
			rec := block[off : off+length]
			// 记录字段就是 Rust 的 before.*：CPZ5 只认低 32 位偏移、校验和在 +16、
			// 文件密钥在 +20；CPZ6 相同但偏移是 64 位；CPZ7 校验和/密钥后移到 +20/+24。
			relative := uint64(wordLE(rec[4:]))
			if a.Version != 5 {
				relative |= uint64(wordLE(rec[8:])) << 32
			}
			size := uint64(wordLE(rec[12:]))
			checksum := wordLE(rec[16:])
			fileKey := wordLE(rec[20:])
			if a.Version == 7 {
				checksum = wordLE(rec[20:])
				fileKey = wordLE(rec[24:])
			}
			srcOffset := dataOffset + relative
			if srcOffset > uint64(len(a.data)) || size > uint64(len(a.data))-srcOffset {
				return nil, errors.New("CPZ resource exceeds archive length")
			}
			src := a.data[srcOffset : srcOffset+size]
			info := entryInfo{
				entry:    Entry{Offset: srcOffset, Size: size, Packed: size},
				checksum: checksum,
				dirKey:   dirs[d].key,
				fileKey:  fileKey,
			}
			offset := len(data)
			if a.Version == 5 && uint64(offset) > uint64(^uint32(0)) {
				return nil, errors.New("CPZ5 data offset exceeds 32 bits")
			}
			if replacement, ok := replacements[entry]; ok {
				if dataChecksum(src) != info.checksum {
					return nil, errors.New("CPZ resource checksum mismatch")
				}
				chunk := append([]byte(nil), replacement...)
				if a.encMode == 1 {
					if a.cipher == nil {
						return nil, errors.New("CPZ resource cipher not initialized")
					}
					cipher := *a.cipher
					cipher.encrypt(chunk, a.resourceSeed(&info))
				}
				sum := dataChecksum(chunk)
				data = append(data, chunk...)
				putWordLE(rec[4:], uint32(offset))
				if a.Version != 5 {
					putWordLE(rec[8:], uint32(uint64(offset)>>32))
				}
				putWordLE(rec[12:], uint32(len(replacement)))
				if a.Version == 7 {
					putWordLE(rec[20:], sum)
				} else {
					putWordLE(rec[16:], sum)
				}
			} else {
				if dataChecksum(src) != info.checksum {
					return nil, errors.New("CPZ resource checksum mismatch")
				}
				data = append(data, src...)
				putWordLE(rec[4:], uint32(offset))
				if a.Version != 5 {
					putWordLE(rec[8:], uint32(uint64(offset)>>32))
				}
			}
			off += length
			entry++
		}
		if off != len(block) {
			return nil, errors.New("CPZ file count/length mismatch")
		}
		fileIndexEncode(block, subFile, fk, step, tailAdd, a.Version == 5)
	}
	if entry != len(a.infos) {
		return nil, errors.New("CPZ file count/length mismatch")
	}
	if a.Version == 5 {
		sub := substitutionTable(a.keys.key, a.keys.digest[1], cpz5Multiplier(a.cpz5Mode))
		directoryIndexEncode(dirsBytes, sub, a.keys.directoryKey(), 0x10fb562a)
	} else {
		step := uint32(0x10fb562a)
		if a.Version == 7 {
			step = a.cpz7Params.DirectoryKey ^ 0x10fb562a
		}
		sub := substitutionTable(a.keys.key, a.keys.digest[1], 0x1a74f195)
		directoryIndexEncode(dirsBytes, sub, a.keys.directoryKey(), step)
	}
	encodeCPZOuterIndex(a.Version, a.cpz5Mode, work, a.keys.key)
	if a.Version == 7 {
		for i := range work {
			work[i] ^= indexKey[(i+3)%0x3ff]
		}
	}
	index := append(append([]byte(nil), work...), keyBlock...)
	finishCPZHeader(header, index)
	out := append(header, index...)
	out = append(out, data...)
	return out, nil
}
