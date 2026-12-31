package format

// Molebox STELPACK（.mys）只读归档：移植参考解析器。
//
// 算法参考：ShinkiEMU 94f5a10 的 Metadata/patches/common/molebox.luau
// （M.open、M.read_member）。密码与 loader LZ 在 molebox_codec.go；本文件只解析
// 结构并按块读取，逐块 seek，绝不整包解压。
//
// 这里的 CRC-16/IBM 就是 CRC 目录里的 CRC-16/ARC：反射多项式 0x8005（0xA001）、
// 初值 0、无最终异或，对 "123456789" 的校验值是 0xBB3D。
//
// 名字匹配方式与参考实现一致：把 ASCII 大写后的路径按 UTF-16LE 字节做 MD5。
// 非 ASCII 名字直接报错，不做 Unicode 折叠，因为参考实现只匹配调用方的原始
// ASCII 路径。密钥材料由 open 的调用方传入。

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sync"
)

const (
	// mysHeaderLen 是头指针处解密后的头长度。
	mysHeaderLen = 48
	// mysMaxIndex 是索引允许的最大字节数。
	mysMaxIndex = 16 * 1024 * 1024
	// mysMaxMembers 是单个封包的成员上限。
	mysMaxMembers = 65536
	// mysMaxMember 是单个成员解码后的字节上限。
	mysMaxMember = 64 * 1024 * 1024
	// mysBlockSize 是每个存储块的逻辑字节数。
	mysBlockSize = 49152
	// mysNodeLen 是节点公共头到块描述表之前的长度。
	mysNodeLen = 52
	// mysDescriptorLen 是一个块描述：coded、decoded、flags、crc16、相对偏移。
	mysDescriptorLen = 12
	// mysBlockCompressed 与 mysBlockEncrypted 是描述符里的压缩/加密标志。
	mysBlockCompressed = 2
	mysBlockEncrypted  = 4
	// mysBlockFlagMask 是参考实现定义的全部标志位。
	mysBlockFlagMask = 0xfff9
)

// MysArchive 是一个已打开索引的 STELPACK 归档；块数据在 Read 时按需读取。
type MysArchive struct {
	mu           sync.Mutex
	file         *os.File
	seed         [16]byte
	substitution [256]byte
	members      []mysMember
	byIdentity   map[[16]byte]int
}

type mysMember struct {
	size   uint64
	blocks []mysBlock
}

type mysBlock struct {
	offset  uint64
	coded   uint32
	decoded uint32
	flags   uint16
	crc16   uint16
}

// OpenMys 解析 path 的 STELPACK 索引；块负载按需读取。
func OpenMys(path string, seed [16]byte, substitution [256]byte) (*MysArchive, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			file.Close()
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	fileLen := uint64(info.Size())
	var pointer [4]byte
	if err := readAtMys(file, 0, pointer[:]); err != nil {
		return nil, err
	}
	headerOffset := uint64(uint32LE(pointer[:]))
	if headerOffset > fileLen || headerOffset+mysHeaderLen > fileLen {
		return nil, fmt.Errorf("MYS 头指针 %#x 超出文件", headerOffset)
	}
	rawHeader := make([]byte, mysHeaderLen)
	if err := readAtMys(file, headerOffset, rawHeader); err != nil {
		return nil, err
	}
	header := MoleboxDecode(rawHeader, seed, substitution, true)
	if !bytes.Equal(header[40:48], []byte("STELPACK")) {
		return nil, errors.New("MYS 不是 CBC STELPACK 归档")
	}
	indexLength, err := mysU32At(header, 4)
	if err != nil {
		return nil, err
	}
	if indexLength < 52 || indexLength > mysMaxIndex {
		return nil, fmt.Errorf("MYS 索引长度 %d 超出 52..=%d", indexLength, mysMaxIndex)
	}
	if uint64(indexLength) > headerOffset {
		return nil, fmt.Errorf("MYS 索引长度 %d 超过头指针 %#x", indexLength, headerOffset)
	}
	indexOffset := headerOffset - uint64(indexLength)
	rawIndex := make([]byte, indexLength)
	if err := readAtMys(file, indexOffset, rawIndex); err != nil {
		return nil, err
	}
	index := MoleboxDecode(rawIndex, seed, substitution, true)
	expectedCRC, err := mysU32At(header, 16)
	if err != nil {
		return nil, err
	}
	if crc32.ChecksumIEEE(index) != expectedCRC {
		return nil, errors.New("MYS 索引 CRC32 不匹配")
	}
	baseRelative, err := mysU32At(header, 12)
	if err != nil {
		return nil, err
	}
	if uint64(baseRelative) > headerOffset {
		return nil, errors.New("MYS 数据基址超出文件")
	}
	base := headerOffset - uint64(baseRelative)
	if base > fileLen {
		return nil, errors.New("MYS 数据基址超出文件")
	}
	rootOffset, err := mysU32At(header, 8)
	if err != nil {
		return nil, err
	}
	reader := &mysIndexReader{bytes: index}
	if _, err := reader.slice(uint64(rootOffset), mysNodeLen); err != nil {
		return nil, err
	}
	rootFlags, err := reader.u32(uint64(rootOffset) + 40)
	if err != nil {
		return nil, err
	}
	if rootFlags != 0x8000_0000 {
		return nil, errors.New("MYS 根节点不是目录布局")
	}
	countValue, err := reader.u32(uint64(rootOffset) + 48)
	if err != nil {
		return nil, err
	}
	count := int(countValue)
	if count > mysMaxMembers {
		return nil, fmt.Errorf("MYS 成员数 %d 超过 %d", count, mysMaxMembers)
	}
	if _, err := reader.slice(uint64(rootOffset)+mysNodeLen, uint64(count)*4); err != nil {
		return nil, err
	}
	lookup, err := mysU32At(header, 20)
	if err != nil {
		return nil, err
	}
	lookupCountValue, err := mysU32At(header, 24)
	if err != nil {
		return nil, err
	}
	lookupCount := int(lookupCountValue)
	if _, err := reader.slice(uint64(lookup), uint64(lookupCount)*4); err != nil {
		return nil, err
	}
	if lookupCount != count {
		return nil, errors.New("MYS 根节点数与 lookup 数不一致")
	}
	members := make([]mysMember, 0, count)
	byIdentity := make(map[[16]byte]int, count)
	nodeOffsets := make(map[uint32]struct{}, count)
	for position := 0; position < count; position++ {
		nodeOffset, err := reader.u32(uint64(rootOffset) + mysNodeLen + uint64(position)*4)
		if err != nil {
			return nil, err
		}
		node := uint64(nodeOffset)
		if _, err := reader.slice(node, mysNodeLen); err != nil {
			return nil, err
		}
		if _, ok := nodeOffsets[nodeOffset]; ok {
			return nil, fmt.Errorf("MYS 根节点重复 %#x", nodeOffset)
		}
		nodeOffsets[nodeOffset] = struct{}{}
		flags, err := reader.u32(node + 40)
		if err != nil {
			return nil, err
		}
		logicalValue, err := reader.u32(node + 44)
		if err != nil {
			return nil, err
		}
		blocksValue, err := reader.u32(node + 48)
		if err != nil {
			return nil, err
		}
		logical := uint64(logicalValue)
		blocks := uint64(blocksValue)
		zeroA, err := reader.u32(node + 8)
		if err != nil {
			return nil, err
		}
		zeroB, err := reader.u32(node + 12)
		if err != nil {
			return nil, err
		}
		if flags != 7 || zeroA != 0 || zeroB != 0 {
			return nil, fmt.Errorf("MYS 成员 %d 不是剥名文件布局", position)
		}
		if blocks != (logical+mysBlockSize-1)/mysBlockSize {
			return nil, fmt.Errorf("MYS 成员 %d 块数与逻辑大小不符", position)
		}
		if logical > mysMaxMember {
			return nil, fmt.Errorf("MYS 成员 %d 逻辑大小 %d 超过 %d", position, logical, mysMaxMember)
		}
		if _, err := reader.slice(node+mysNodeLen, blocks*mysDescriptorLen); err != nil {
			return nil, err
		}
		identityBytes, err := reader.slice(node+20, 16)
		if err != nil {
			return nil, err
		}
		var identity [16]byte
		copy(identity[:], identityBytes)
		if _, ok := byIdentity[identity]; ok {
			return nil, errors.New("MYS 路径标识重复")
		}
		descriptors := make([]mysBlock, 0, blocks)
		var summed uint64
		for block := uint64(0); block < blocks; block++ {
			at := node + mysNodeLen + block*mysDescriptorLen
			coded, err := reader.u16(at)
			if err != nil {
				return nil, err
			}
			decoded, err := reader.u16(at + 2)
			if err != nil {
				return nil, err
			}
			blockFlags, err := reader.u16(at + 4)
			if err != nil {
				return nil, err
			}
			crc16, err := reader.u16(at + 6)
			if err != nil {
				return nil, err
			}
			relative, err := reader.u32(at + 8)
			if err != nil {
				return nil, err
			}
			if summed > logical {
				return nil, fmt.Errorf("MYS 成员 %d 块长度超过逻辑大小", position)
			}
			remaining := logical - summed
			want := remaining
			if want > mysBlockSize {
				want = mysBlockSize
			}
			if coded == 0 || uint64(decoded) != want || blockFlags&mysBlockFlagMask != 0 {
				return nil, fmt.Errorf("MYS 成员 %d 块 %d 描述非法", position, block)
			}
			offset := base + uint64(relative)
			if offset < base {
				return nil, fmt.Errorf("MYS 成员 %d 块 %d 偏移溢出", position, block)
			}
			end := offset + uint64(coded)
			if end < offset {
				return nil, fmt.Errorf("MYS 成员 %d 块 %d 范围溢出", position, block)
			}
			if offset < base || end > indexOffset || end > fileLen {
				return nil, fmt.Errorf("MYS 成员 %d 块 %d 越过数据区", position, block)
			}
			descriptors = append(descriptors, mysBlock{
				offset:  offset,
				coded:   uint32(coded),
				decoded: uint32(decoded),
				flags:   blockFlags,
				crc16:   crc16,
			})
			summed += uint64(decoded)
		}
		if summed != logical {
			return nil, fmt.Errorf("MYS 成员 %d 解码长度与逻辑大小不符", position)
		}
		member := len(members)
		members = append(members, mysMember{size: logical, blocks: descriptors})
		byIdentity[identity] = member
	}
	lookedUp := make(map[uint32]struct{}, count)
	for position := 0; position < lookupCount; position++ {
		offset, err := reader.u32(uint64(lookup) + uint64(position)*4)
		if err != nil {
			return nil, err
		}
		if _, ok := nodeOffsets[offset]; !ok {
			return nil, errors.New("MYS lookup 与根节点集合不一致")
		}
		if _, ok := lookedUp[offset]; ok {
			return nil, errors.New("MYS lookup 与根节点集合不一致")
		}
		lookedUp[offset] = struct{}{}
	}
	success = true
	return &MysArchive{
		file:         file,
		seed:         seed,
		substitution: substitution,
		members:      members,
		byIdentity:   byIdentity,
	}, nil
}

// Close 关闭底层文件。
//
// Rust 依赖 Drop；Go 需要显式释放，归档不再使用时必须调用。
func (a *MysArchive) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.file.Close()
}

// Len 返回封包内的成员数。
func (a *MysArchive) Len() int { return len(a.members) }

// Contains 报告是否存在这个精确名字的成员；非 ASCII 名字永远不匹配。
func (a *MysArchive) Contains(name string) bool {
	identity, err := mysNameIdentity(name)
	if err != nil {
		return false
	}
	_, ok := a.byIdentity[identity]
	return ok
}

// Read 解码一个成员；成员不存在时返回 (nil, false, nil)。
//
// 非 ASCII 名字返回错误而不是查找失败，因为参考实现只匹配调用方的
// ASCII 大写路径。
func (a *MysArchive) Read(name string) ([]byte, bool, error) {
	identity, err := mysNameIdentity(name)
	if err != nil {
		return nil, false, err
	}
	memberIndex, ok := a.byIdentity[identity]
	if !ok {
		return nil, false, nil
	}
	member := &a.members[memberIndex]
	capacity := int(member.size)
	if uint64(capacity) != member.size {
		return nil, false, errors.New("MYS 成员大小超出内存")
	}
	output := make([]byte, 0, capacity)
	a.mu.Lock()
	defer a.mu.Unlock()
	for position, block := range member.blocks {
		stored := make([]byte, block.coded)
		if _, err := a.file.Seek(int64(block.offset), io.SeekStart); err != nil {
			return nil, false, err
		}
		if _, err := io.ReadFull(a.file, stored); err != nil {
			return nil, false, err
		}
		bytes, err := mysBlockBytes(a.seed, a.substitution, block, stored)
		if err != nil {
			return nil, false, fmt.Errorf("MYS 成员块 %d: %w", position, err)
		}
		output = append(output, bytes...)
	}
	if len(output) != capacity {
		return nil, false, errors.New("MYS 成员长度与索引不符")
	}
	return output, true, nil
}

// mysBlockBytes 解密、解压并校验一个存储块。
func mysBlockBytes(seed [16]byte, substitution [256]byte, block mysBlock, stored []byte) ([]byte, error) {
	if block.flags&mysBlockEncrypted != 0 {
		stored = MoleboxDecode(stored, seed, substitution, true)
	}
	decoded := int(block.decoded)
	var plain []byte
	if block.flags&mysBlockCompressed != 0 {
		reader := bytes.NewReader(stored)
		zr, err := zlib.NewReader(reader)
		if err != nil {
			return nil, fmt.Errorf("zlib 流无效: %v", err)
		}
		buffer := make([]byte, decoded+1)
		n, readErr := io.ReadFull(zr, buffer)
		if readErr != nil && readErr != io.ErrUnexpectedEOF && readErr != io.EOF {
			return nil, fmt.Errorf("zlib 流无效: %v", readErr)
		}
		if n == decoded+1 {
			return nil, fmt.Errorf("zlib 流未在 %d 字节内结束", decoded)
		}
		if n != decoded {
			return nil, fmt.Errorf("zlib 输出 %d 字节，索引要求 %d", n, decoded)
		}
		// 再读一次让 zlib 消耗校验和并确认流真的结束；多出字节说明声明太小。
		var extra [1]byte
		for {
			m, extraErr := zr.Read(extra[:])
			if m != 0 {
				return nil, fmt.Errorf("zlib 流未在 %d 字节内结束", decoded)
			}
			if extraErr == io.EOF {
				break
			}
			if extraErr != nil {
				return nil, fmt.Errorf("zlib 流无效: %v", extraErr)
			}
		}
		consumed := len(stored) - reader.Len()
		if consumed > len(stored) {
			return nil, fmt.Errorf("zlib 消耗 %d 字节超过输入 %d", consumed, len(stored))
		}
		padding := len(stored) - consumed
		if padding > 7 || (padding != 0 && len(stored)%8 != 0) {
			return nil, fmt.Errorf("压缩块填充 %d 字节非法", padding)
		}
		plain = buffer[:decoded]
	} else {
		if len(stored) != decoded {
			return nil, fmt.Errorf("未压缩块 %d 字节，索引要求 %d", len(stored), decoded)
		}
		plain = stored
	}
	if crc16IBM(plain) != block.crc16 {
		return nil, errors.New("块 CRC16 不匹配")
	}
	return plain, nil
}

// crc16IBM 是 CRC-16/ARC（目录里的 CRC-16/IBM）：反射 0x8005、初值 0。
func crc16IBM(bytes []byte) uint16 {
	var crc uint16
	for _, b := range bytes {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xa001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// mysNameIdentity 是 ASCII 大写名字的 UTF-16LE 字节的 MD5。
func mysNameIdentity(name string) ([16]byte, error) {
	var identity [16]byte
	if !isASCII(name) {
		return identity, fmt.Errorf("MYS 名字必须为 ASCII，拒绝非 ASCII 名 %q", name)
	}
	upper := []byte(name)
	for i, b := range upper {
		if b >= 'a' && b <= 'z' {
			upper[i] = b - 'a' + 'A'
		}
	}
	utf16 := make([]byte, 0, len(upper)*2)
	for _, b := range upper {
		utf16 = append(utf16, b, 0)
	}
	return md5.Sum(utf16), nil
}

// readAtMys 从 offset 读满 buffer。
func readAtMys(file *os.File, offset uint64, buffer []byte) error {
	if _, err := file.Seek(int64(offset), io.SeekStart); err != nil {
		return err
	}
	_, err := io.ReadFull(file, buffer)
	return err
}

// mysU32At 从 bytes 的 at 处读小端 u32，越界报错。
func mysU32At(bytes []byte, at int) (uint32, error) {
	if at < 0 || at > len(bytes)-4 {
		return 0, fmt.Errorf("MYS 索引在 %d 处被截断", at)
	}
	return uint32LE(bytes[at:]), nil
}

// mysIndexReader 是解密后索引的有界读取器。
type mysIndexReader struct {
	bytes []byte
}

func (r *mysIndexReader) slice(at, length uint64) ([]byte, error) {
	start := at
	if start > uint64(len(r.bytes)) {
		return nil, fmt.Errorf("MYS 索引偏移 %#x 超出内存", at)
	}
	if length > uint64(len(r.bytes))-start {
		return nil, fmt.Errorf("MYS 索引在 %#x 处被截断", at)
	}
	return r.bytes[start : start+length], nil
}

func (r *mysIndexReader) u16(at uint64) (uint16, error) {
	slice, err := r.slice(at, 2)
	if err != nil {
		return 0, err
	}
	return uint16LE(slice), nil
}

func (r *mysIndexReader) u32(at uint64) (uint32, error) {
	slice, err := r.slice(at, 4)
	if err != nil {
		return 0, err
	}
	return uint32LE(slice), nil
}
