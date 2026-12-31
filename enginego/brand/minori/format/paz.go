package format

// PAZ 归档读取：v0（4 字节头）、v1/v2（36 字节头）、分卷、外层整文件
// BlockRC4 包裹，以及按方案表选择密钥。
//
// 索引与数据都先用文件级 XOR 字节处理，再用 Blowfish（索引密钥或数据密钥）
// 解密；条目名是 CP932/GBK 混合编码。v2 的 mov 资源还叠加 RC4 密钥流或
// 替换表。所有范围都先做 checked 运算，越界返回 PAZError 而不是 panic。

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	// PAZHeaderLen 是 v1/v2 头长度：32 字节前缀 + u32 索引长度。
	PAZHeaderLen = 36
	// PAZV0HeaderLen 是 v0 头长度：u32 索引长度（最高字节是 XOR 键）。
	PAZV0HeaderLen = 4
)

// PazKeySetKind 是密钥集合的类别。
type PazKeySetKind uint8

const (
	// PazKeyKindPrimary 是内置的 SLOT0 密钥。
	PazKeyKindPrimary PazKeySetKind = iota
	// PazKeyKindAlternate 是内置的 SLOTN 密钥。
	PazKeyKindAlternate
	// PazKeyKindKnown 指向 schemes 里的某个方案。
	PazKeyKindKnown
	// PazKeyKindPlain 是完全不加密的 v1 布局：文件 XOR 0、明文索引、原始条目数据。
	PazKeyKindPlain
)

// PazKeySet 是“内置密钥/已知方案/明文”三选一；Index 只在 Known 时有意义。
type PazKeySet struct {
	Kind  PazKeySetKind
	Index int
}

// schemeVersion 返回方案对应的 PAZ 版本；内置密钥都按 v1 处理。
func schemeVersion(set PazKeySet) uint8 {
	if set.Kind == PazKeyKindKnown && set.Index >= 0 && set.Index < len(schemes) {
		return schemes[set.Index].version
	}
	return 1
}

// invertV0MovieTable 把 v0 的 256 字节影片替换表求逆；不是双射时失败。
func invertV0MovieTable(videoKey [256]byte) (*[256]byte, bool) {
	var table [256]byte
	var seen [256]bool
	for i, b := range videoKey {
		if seen[b] {
			return nil, false
		}
		seen[b] = true
		table[b] = byte(i)
	}
	return &table, true
}

// schemeSlot 把 10 个归档槽压缩到方案的 8 个密钥槽。
func schemeSlot(slot int) int {
	switch slot {
	case 0:
		return 0
	case 1, 2:
		return 1
	case 3:
		return 2
	case 4:
		return 3
	case 5:
		return 4
	case 6:
		return 5
	case 7, 8:
		return 6
	default:
		return 7
	}
}

// archiveKey 返回某槽的 32 字节 Blowfish 密钥。
func archiveKey(set PazKeySet, slot int, data bool) [32]byte {
	if set.Kind == PazKeyKindKnown && set.Index >= 0 && set.Index < len(schemes) {
		keys := schemes[set.Index].keys[schemeSlot(slot)]
		if data {
			return keys.data
		}
		return keys.index
	}
	var keys *[10][32]byte
	switch {
	case set.Kind == PazKeyKindPrimary && !data:
		keys = &IndexKeysSlot0
	case set.Kind == PazKeyKindPrimary && data:
		keys = &DataKeysSlot0
	case !data:
		keys = &IndexKeysSlotN
	default:
		keys = &DataKeysSlotN
	}
	return NegateKey(keys[KeyIndex(slot)])
}

// PAZEntry 是索引里的一个条目。
type PAZEntry struct {
	Name     string
	Offset   uint32
	OffsetHi uint32
	Size     uint32
	Stored   uint32
	Aligned  uint32
	Method   uint32
}

// Offset64 返回 64 位数据偏移（低 32 位 + 高 32 位）。
func (e *PAZEntry) Offset64() uint64 {
	return uint64(e.Offset) | uint64(e.OffsetHi)<<32
}

// PAZHeader 是解密后的归档头。
type PAZHeader struct {
	Prefix    string
	IndexSize uint32
	xorKey    byte
}

// PAZIndex 是解密并解析后的索引；私有字段只在打开阶段使用。
type PAZIndex struct {
	Prefix      string
	Entries     []PAZEntry
	slot        int
	xorKey      byte
	rc4Material *[256]byte
	keySet      PazKeySet
}

// XorKey 返回文件级 XOR 字节。
func (i *PAZIndex) XorKey() byte { return i.xorKey }

// PAZErrorKind 区分 PAZ 错误类别。
type PAZErrorKind uint8

const (
	PAZErrorIO PAZErrorKind = iota
	PAZErrorBadIndex
	PAZErrorUnsupportedScheme
	PAZErrorEntryNotFound
	PAZErrorRangeOutOfBounds
	PAZErrorInvalidEntry
	PAZErrorUnsupportedMethod
)

// PAZError 是 PAZ 读取错误；不同 Kind 使用不同字段。
type PAZError struct {
	Kind    PAZErrorKind
	Err     error
	Prefix  string
	Name    string
	Offset  uint64
	Length  int
	FileLen uint64
	Reason  string
	Method  uint32
}

func (e *PAZError) Error() string {
	switch e.Kind {
	case PAZErrorIO:
		return "io error: " + e.Err.Error()
	case PAZErrorBadIndex:
		return "bad paz index"
	case PAZErrorUnsupportedScheme:
		return fmt.Sprintf("Minori PAZ: no matching archive key for prefix %q; unsupported scheme or damaged index", e.Prefix)
	case PAZErrorEntryNotFound:
		return "entry not found: " + e.Name
	case PAZErrorRangeOutOfBounds:
		return fmt.Sprintf("paz range %#x+%#x exceeds file length %#x", e.Offset, uint64(e.Length), e.FileLen)
	case PAZErrorInvalidEntry:
		return e.Name + ": " + e.Reason
	default:
		return fmt.Sprintf("%s: unsupported paz method %d", e.Name, e.Method)
	}
}

// Unwrap 暴露底层 IO 错误。
func (e *PAZError) Unwrap() error { return e.Err }

func pazBadIndex() error { return &PAZError{Kind: PAZErrorBadIndex} }

func pazIOError(err error) error { return &PAZError{Kind: PAZErrorIO, Err: err} }

// pazVolume 是虚拟文件的一段。
type pazVolume struct {
	file   *os.File
	start  uint64
	length uint64
}

func (v *pazVolume) end() uint64 { return v.start + v.length }

// FileRangeSource 是可能分卷的 PAZ 归档的只读视图。
//
// base.paz 加上连续的 base.pazA..base.pazZ 组成一个虚拟文件：索引里的偏移
// 是拼接后的逻辑偏移，读取时按卷逐段读，只读请求的字节。探测遵循 GARbro 的
// 规则，遇到第一个缺失的后缀就停止。只有 .paz 路径会探测分卷。
type FileRangeSource struct {
	mu      sync.Mutex
	volumes []pazVolume
	length  uint64
	wrapper *BlockRc4
}

// OpenFileRangeSource 打开 base 路径并探测同名分卷。
func OpenFileRangeSource(path string) (*FileRangeSource, error) {
	base, err := os.Open(path)
	if err != nil {
		return nil, pazIOError(err)
	}
	info, err := base.Stat()
	if err != nil {
		base.Close()
		return nil, pazIOError(err)
	}
	baseLen := uint64(info.Size())
	length, err := appendVolumeLen(0, baseLen)
	if err != nil {
		base.Close()
		return nil, err
	}
	source := &FileRangeSource{}
	source.volumes = append(source.volumes, pazVolume{file: base, start: 0, length: baseLen})
	for _, volumePath := range pazVolumePaths(path) {
		file, err := os.Open(volumePath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			source.closeVolumes()
			return nil, pazIOError(err)
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			source.closeVolumes()
			return nil, pazIOError(err)
		}
		volumeLen := uint64(info.Size())
		start := length
		length, err = appendVolumeLen(length, volumeLen)
		if err != nil {
			file.Close()
			source.closeVolumes()
			return nil, err
		}
		source.volumes = append(source.volumes, pazVolume{file: file, start: start, length: volumeLen})
	}
	source.length = length
	return source, nil
}

// Close 关闭所有卷文件（Rust 依赖 Drop）。
func (s *FileRangeSource) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeVolumes()
}

func (s *FileRangeSource) closeVolumes() error {
	var first error
	for i := range s.volumes {
		if err := s.volumes[i].file.Close(); err != nil && first == nil {
			first = err
		}
	}
	s.volumes = nil
	return first
}

// WrapperTitle 返回整文件包裹层的标题；第二个返回值对应 Option。
func (s *FileRangeSource) WrapperTitle() (string, bool) {
	if s.wrapper == nil {
		return "", false
	}
	return s.wrapper.Title(), true
}

// detectWrapper 通过“解码后的前 36 字节像 v1/v2 头而原始字节不像”来识别
// 已知的整文件包裹。
func (s *FileRangeSource) detectWrapper() error {
	if s.length < PAZHeaderLen {
		return nil
	}
	raw, err := s.ReadRange(0, PAZHeaderLen)
	if err != nil {
		return err
	}
	if plausibleV12Header(raw, s.length) {
		return nil
	}
	for _, known := range wrapperPasswords {
		cipher := NewBlockRc4(known.Title, known.Password)
		decoded := append([]byte(nil), raw...)
		cipher.Apply(0, decoded)
		if plausibleV12Header(decoded, s.length) {
			s.wrapper = cipher
			return nil
		}
	}
	return nil
}

// Len 返回虚拟文件总长度。
func (s *FileRangeSource) Len() uint64 { return s.length }

// IsEmpty 报告虚拟文件是否为空。
func (s *FileRangeSource) IsEmpty() bool { return s.length == 0 }

// ReadRange 读取 offset 起的 length 字节；跨卷自动拼接，越界报错。
func (s *FileRangeSource) ReadRange(offset uint64, length int) ([]byte, error) {
	length64 := uint64(length)
	end := offset + length64
	if end < offset || end > s.length {
		return nil, &PAZError{Kind: PAZErrorRangeOutOfBounds, Offset: offset, Length: length, FileLen: s.length}
	}
	bytes := make([]byte, length)
	if length == 0 {
		return bytes, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	position := offset
	written := 0
	for i := range s.volumes {
		volume := &s.volumes[i]
		if position >= end {
			break
		}
		if position >= volume.end() {
			continue
		}
		skip := position - volume.start
		take := end - position
		if remaining := volume.length - skip; take > remaining {
			take = remaining
		}
		if _, err := volume.file.Seek(int64(skip), io.SeekStart); err != nil {
			return nil, pazIOError(err)
		}
		if _, err := io.ReadFull(volume.file, bytes[written:written+int(take)]); err != nil {
			return nil, pazIOError(err)
		}
		written += int(take)
		position += take
	}
	if written != length {
		return nil, &PAZError{Kind: PAZErrorRangeOutOfBounds, Offset: offset, Length: length, FileLen: s.length}
	}
	if s.wrapper != nil {
		s.wrapper.Apply(offset, bytes)
	}
	return bytes, nil
}

// appendVolumeLen 累加分卷长度，溢出时返回 IO 类错误。
func appendVolumeLen(total, volumeLen uint64) (uint64, error) {
	if total > ^uint64(0)-volumeLen {
		return 0, pazIOError(errors.New("PAZ volume total length overflows u64"))
	}
	return total + volumeLen, nil
}

// plausibleV12Header 判断原始字节是否像一个合理的 v1/v2 头。
func plausibleV12Header(raw []byte, fileLen uint64) bool {
	if len(raw) < PAZHeaderLen {
		return false
	}
	header, err := ParsePAZHeader(raw, raw[35])
	if err != nil {
		return false
	}
	if header.Prefix == "" {
		return false
	}
	for i := 0; i < len(header.Prefix); i++ {
		b := header.Prefix[i]
		if b < 0x21 || b > 0x7E {
			return false
		}
	}
	return header.IndexSize <= 64*1024*1024 && PAZHeaderLen+uint64(header.IndexSize) < fileLen
}

// pazVolumePaths 返回 base.pazA..base.pazZ；path 不是 .paz 时返回空。
func pazVolumePaths(path string) []string {
	extension := filepath.Ext(path)
	if !strings.EqualFold(extension, ".paz") {
		return nil
	}
	base := strings.TrimSuffix(path, extension)
	paths := make([]string, 0, 26)
	for suffix := 'A'; suffix <= 'Z'; suffix++ {
		paths = append(paths, base+".paz"+string(suffix))
	}
	return paths
}

// PAZArchive 是完整打开的 PAZ 归档。
type PAZArchive struct {
	Prefix      string
	XorKey      byte
	Entries     []PAZEntry
	source      *FileRangeSource
	slot        int
	rc4Material *[256]byte
	keySet      PazKeySet
}

// Close 关闭底层文件。
func (a *PAZArchive) Close() error {
	if a.source == nil {
		return nil
	}
	return a.source.Close()
}

// IntoMovieReader 把某个影片条目包装成可随机访问的解密读取器。
//
// 只按请求读取范围，绝不把归档或影片复制到另一个文件。
func (a *PAZArchive) IntoMovieReader(name string) (*PAZMovieReader, error) {
	entry := a.Find(name)
	if entry == nil {
		return nil, &PAZError{Kind: PAZErrorEntryNotFound, Name: name}
	}
	clone := *entry
	if a.rc4Material == nil {
		return nil, pazBadIndex()
	}
	material := a.rc4Material
	if _, err := entryReadLen(true, &clone, a.source.Len()); err != nil {
		return nil, err
	}
	var cipher movieCipher
	switch {
	case a.keySet.Kind == PazKeyKindPlain:
		cipher.stream = make([]byte, 65536)
	case schemeVersion(a.keySet) == 0:
		table, ok := invertV0MovieTable(*material)
		if !ok {
			return nil, pazBadIndex()
		}
		cipher.table = table
	default:
		headerLength := int(clone.Size)
		if headerLength > 12 {
			headerLength = 12
		}
		header, err := a.source.ReadRange(clone.Offset64(), headerLength)
		if err != nil {
			return nil, err
		}
		applyFileXor(header, a.XorKey)
		if isPlainMovie(*material, header) {
			cipher.stream = make([]byte, 65536)
		} else {
			cipher.stream = movieKeyStreamFor(a.keySet, *material, &clone)
		}
	}
	return &PAZMovieReader{
		source: a.source,
		offset: clone.Offset64(),
		length: uint64(clone.Size),
		xorKey: a.XorKey,
		cipher: cipher,
	}, nil
}

// OpenAuto 通过验证解密后的索引结构来探测 XOR 字节、格式版本与已知密钥族。
//
// 选择只依赖归档结构，绝不依赖机器相关的路径。
func OpenAuto(path string, slot int, material bool) (*PAZArchive, error) {
	source, err := OpenFileRangeSource(path)
	if err != nil {
		return nil, err
	}
	if err := source.detectWrapper(); err != nil {
		source.Close()
		return nil, err
	}
	var v12Prefix *string
	if source.Len() >= PAZHeaderLen {
		raw, err := source.ReadRange(0, PAZHeaderLen)
		if err != nil {
			source.Close()
			return nil, err
		}
		if plausibleV12Header(raw, source.Len()) {
			header, err := ParsePAZHeader(raw, raw[35])
			if err != nil {
				source.Close()
				return nil, err
			}
			encrypted, err := source.ReadRange(PAZHeaderLen, int(header.IndexSize))
			if err != nil {
				source.Close()
				return nil, err
			}
			blockAligned := header.IndexSize&7 == 0
			if blockAligned {
				prefix := header.Prefix
				v12Prefix = &prefix
			}
			candidates := make([]PazKeySet, 0, len(schemes)+3)
			if header.xorKey == 0 {
				candidates = append(candidates, PazKeySet{Kind: PazKeyKindPlain})
			}
			if blockAligned {
				candidates = append(candidates,
					PazKeySet{Kind: PazKeyKindPrimary},
					PazKeySet{Kind: PazKeyKindAlternate})
				for i, s := range schemes {
					if s.version > 0 {
						candidates = append(candidates, PazKeySet{Kind: PazKeyKindKnown, Index: i})
					}
				}
			}
			for _, keySet := range candidates {
				index, err := ParsePAZIndexWithKeys(header, encrypted, slot, material, keySet)
				if err != nil {
					continue
				}
				indexEnd := uint64(PAZHeaderLen) + uint64(header.IndexSize)
				bad := false
				for i := range index.Entries {
					entry := &index.Entries[i]
					if entry.Name == "" {
						bad = true
						break
					}
					if _, err := index.EntryReadLen(entry, source.Len()); err != nil {
						bad = true
						break
					}
					if keySet.Kind == PazKeyKindPlain &&
						(hasControlByte(entry.Name) || entry.Offset64() < indexEnd) {
						bad = true
						break
					}
				}
				if bad {
					continue
				}
				return &PAZArchive{
					Prefix: index.Prefix, XorKey: index.xorKey, Entries: index.Entries,
					source: source, slot: slot, rc4Material: index.rc4Material, keySet: keySet,
				}, nil
			}
		}
	}
	// 再试 PAZ v0：没有 32 字节前缀，开头是 u32le 索引长度，最高字节是 XOR 键。
	if source.Len() > PAZV0HeaderLen {
		raw4, err := source.ReadRange(0, PAZV0HeaderLen)
		if err != nil {
			source.Close()
			return nil, err
		}
		if header, err := ParsePAZV0Header(raw4); err == nil {
			if header.IndexSize <= 64*1024*1024 && PAZV0HeaderLen+uint64(header.IndexSize) < source.Len() {
				encrypted, err := source.ReadRange(PAZV0HeaderLen, int(header.IndexSize))
				if err != nil {
					source.Close()
					return nil, err
				}
				for i, scheme := range schemes {
					if scheme.version != 0 {
						continue
					}
					keySet := PazKeySet{Kind: PazKeyKindKnown, Index: i}
					index, err := ParsePAZIndexWithKeys(header, encrypted, slot, material, keySet)
					if err != nil {
						continue
					}
					if material {
						if index.rc4Material == nil {
							continue
						}
						if _, ok := invertV0MovieTable(*index.rc4Material); !ok {
							continue
						}
					}
					bad := false
					for j := range index.Entries {
						entry := &index.Entries[j]
						if entry.Name == "" || hasControlByte(entry.Name) {
							bad = true
							break
						}
						if _, err := index.EntryReadLen(entry, source.Len()); err != nil {
							bad = true
							break
						}
					}
					if bad {
						continue
					}
					return &PAZArchive{
						Prefix: index.Prefix, XorKey: index.xorKey, Entries: index.Entries,
						source: source, slot: slot, rc4Material: index.rc4Material, keySet: keySet,
					}, nil
				}
			}
		}
	}
	source.Close()
	if v12Prefix != nil {
		return nil, &PAZError{Kind: PAZErrorUnsupportedScheme, Prefix: *v12Prefix}
	}
	return nil, pazBadIndex()
}

// Version 返回归档的 PAZ 版本（0/1/2）。
func (a *PAZArchive) Version() uint8 { return schemeVersion(a.keySet) }

// OpenMain 用已知 XOR 字节打开主归档（不读取 RC4 材料）。
func OpenMain(path string, slot int, xorKey byte) (*PAZArchive, error) {
	return openMainInner(path, slot, xorKey, false)
}

// OpenMainWithMaterial 用已知 XOR 字节打开主归档并读取 RC4 材料。
func OpenMainWithMaterial(path string, slot int, xorKey byte) (*PAZArchive, error) {
	return openMainInner(path, slot, xorKey, true)
}

func openMainInner(path string, slot int, xorKey byte, material bool) (*PAZArchive, error) {
	source, err := OpenFileRangeSource(path)
	if err != nil {
		return nil, err
	}
	rawHeader, err := source.ReadRange(0, PAZHeaderLen)
	if err != nil {
		source.Close()
		return nil, err
	}
	header, err := ParsePAZHeader(rawHeader, xorKey)
	if err != nil {
		source.Close()
		return nil, err
	}
	rawIndex, err := source.ReadRange(PAZHeaderLen, int(header.IndexSize))
	if err != nil {
		source.Close()
		return nil, err
	}
	index, err := ParsePAZIndex(header, rawIndex, slot, material)
	if err != nil {
		source.Close()
		return nil, err
	}
	return &PAZArchive{
		Prefix: index.Prefix, XorKey: index.xorKey, Entries: index.Entries,
		source: source, slot: index.slot, rc4Material: index.rc4Material, keySet: index.keySet,
	}, nil
}

// Find 按条目名查找（反斜杠/斜杠等价、ASCII 大小写不敏感）。
func (a *PAZArchive) Find(name string) *PAZEntry {
	return findPAZEntry(a.Entries, name)
}

// Read 读取并解码一个条目。
func (a *PAZArchive) Read(name string) ([]byte, error) {
	entry := a.Find(name)
	if entry == nil {
		return nil, &PAZError{Kind: PAZErrorEntryNotFound, Name: name}
	}
	clone := *entry
	length, err := entryReadLen(a.rc4Material != nil, &clone, a.source.Len())
	if err != nil {
		return nil, err
	}
	encrypted, err := a.source.ReadRange(clone.Offset64(), length)
	if err != nil {
		return nil, err
	}
	return decodeEntryImpl(a.keySet, a.slot, a.XorKey, a.rc4Material, &clone, encrypted)
}

// SchemeTitle 返回识别出的方案标题。
func (a *PAZArchive) SchemeTitle() string {
	switch a.keySet.Kind {
	case PazKeyKindKnown:
		if a.keySet.Index >= 0 && a.keySet.Index < len(schemes) {
			return schemes[a.keySet.Index].title
		}
		return "eden*"
	case PazKeyKindPlain:
		return "unencrypted"
	default:
		return "eden*"
	}
}

// WrapperTitle 返回外层整文件包裹的标题。
func (a *PAZArchive) WrapperTitle() (string, bool) { return a.source.WrapperTitle() }

// DecodeResource 在条目 method == 0 时按资源密钥解密 data。
func (a *PAZArchive) DecodeResource(name string, size uint32, kind ResourceKind, data []byte) {
	if entry := a.Find(name); entry != nil && entry.Method == 0 {
		decodeResourceFor(a.keySet, name, size, kind, data)
	}
}

// PAZGroupName 返回归档槽的逻辑名。
func PAZGroupName(slot int) string {
	if slot >= 0 && slot < len(ArchiveOrder) {
		return ArchiveOrder[slot]
	}
	return "?"
}

// movieCipher 是影片条目的两种解密方式：密钥流或替换表。
type movieCipher struct {
	stream []byte
	table  *[256]byte
}

// PAZMovieReader 是可 Seek 的影片解密读取器。
type PAZMovieReader struct {
	source   *FileRangeSource
	offset   uint64
	length   uint64
	position uint64
	xorKey   byte
	cipher   movieCipher
}

// Len 返回影片条目长度。
func (r *PAZMovieReader) Len() uint64 { return r.length }

// Read 读取并解密一段影片数据。
func (r *PAZMovieReader) Read(output []byte) (int, error) {
	count := uint64(len(output))
	if remaining := r.length - r.position; count > remaining {
		count = remaining
	}
	if count == 0 {
		return 0, nil
	}
	bytes, err := r.source.ReadRange(r.offset+r.position, int(count))
	if err != nil {
		return 0, err
	}
	if r.cipher.table != nil {
		for i, b := range bytes {
			output[i] = r.cipher.table[b^r.xorKey]
		}
	} else {
		for i, b := range bytes {
			output[i] = b ^ r.xorKey ^ r.cipher.stream[(r.position+uint64(i))&0xffff]
		}
	}
	r.position += count
	return int(count), nil
}

// Seek 在条目范围内移动读取位置。
func (r *PAZMovieReader) Seek(offset int64, whence int) (int64, error) {
	var next uint64
	switch whence {
	case io.SeekStart:
		if offset < 0 || uint64(offset) > r.length {
			return 0, errors.New("movie seek outside archive entry")
		}
		next = uint64(offset)
	case io.SeekEnd:
		if offset > 0 {
			return 0, errors.New("movie seek outside archive entry")
		}
		distance := uint64(-(offset + 1)) + 1 // 避免 -MinInt64 溢出
		if distance > r.length {
			return 0, errors.New("movie seek outside archive entry")
		}
		next = r.length - distance
	case io.SeekCurrent:
		if offset >= 0 {
			if uint64(offset) > r.length-r.position {
				return 0, errors.New("movie seek outside archive entry")
			}
			next = r.position + uint64(offset)
		} else {
			distance := uint64(-(offset + 1)) + 1
			if distance > r.position {
				return 0, errors.New("movie seek outside archive entry")
			}
			next = r.position - distance
		}
	default:
		return 0, errors.New("movie seek outside archive entry")
	}
	if next > uint64(^uint64(0)>>1) {
		return 0, errors.New("movie seek outside archive entry")
	}
	r.position = next
	return int64(next), nil
}

// movieKeyStreamFor 由 256 字节材料和条目名生成 64 KiB RC4 密钥流。
func movieKeyStreamFor(set PazKeySet, material [256]byte, entry *PAZEntry) []byte {
	password := "Uyiu4Ruy"
	if set.Kind == PazKeyKindKnown && set.Index >= 0 && set.Index < len(schemes) {
		password = schemes[set.Index].passwords[3]
	}
	text := []byte(fmt.Sprintf("%s %08X %s", strings.ToLower(entry.Name), entry.Size, password))
	if len(text) == 0 {
		text = []byte{0}
	}
	key := make([]byte, len(material))
	for i, b := range material {
		key[i] = b ^ text[i%len(text)]
	}
	stream := make([]byte, 0x10000)
	RC4Xor(key, stream)
	return stream
}

// isPlainMovie 判断条目是否是未加密重打包的 AVI。
func isPlainMovie(material [256]byte, bytes []byte) bool {
	for _, b := range material {
		if b != 0 {
			return false
		}
	}
	return len(bytes) >= 12 && string(bytes[:4]) == "RIFF" && string(bytes[8:12]) == "AVI "
}

// hasControlByte 报告名字是否含 ASCII 控制字节。
func hasControlByte(name string) bool {
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 {
			return true
		}
	}
	return false
}

// entryNameEq 比较条目名：反斜杠等同斜杠，ASCII 大小写不敏感。
func entryNameEq(left, right string) bool {
	canonical := func(b byte) byte {
		if b == '\\' {
			return '/'
		}
		if b >= 'A' && b <= 'Z' {
			return b - 'A' + 'a'
		}
		return b
	}
	if len(left) != len(right) {
		return false
	}
	for i := 0; i < len(left); i++ {
		if canonical(left[i]) != canonical(right[i]) {
			return false
		}
	}
	return true
}

// findPAZEntry 在条目表里线性查找。
func findPAZEntry(entries []PAZEntry, name string) *PAZEntry {
	for i := range entries {
		if entryNameEq(entries[i].Name, name) {
			return &entries[i]
		}
	}
	return nil
}

// entryReadLen 计算应该从归档读取的字节数。
//
// mov 条目只读逻辑大小；其它条目在有 8 字节对齐信息时读对齐后的长度，
// 否则读到文件末尾（老格式的最后一个条目）。
func entryReadLen(mov bool, entry *PAZEntry, fileLen uint64) (int, error) {
	offset := entry.Offset64()
	if offset >= fileLen {
		return 0, &PAZError{Kind: PAZErrorRangeOutOfBounds, Offset: offset, Length: 0, FileLen: fileLen}
	}
	var length64 uint64
	switch {
	case mov:
		length64 = uint64(entry.Size)
	case entry.Aligned >= 8:
		length64 = uint64(entry.Aligned)
	default:
		length64 = fileLen - offset
	}
	if length64 > uint64(^uint(0)>>1) {
		return 0, &PAZError{Kind: PAZErrorInvalidEntry, Name: entry.Name, Reason: "entry range cannot fit in memory"}
	}
	length := int(length64)
	end := offset + length64
	if end < offset || end > fileLen {
		return 0, &PAZError{Kind: PAZErrorRangeOutOfBounds, Offset: offset, Length: length, FileLen: fileLen}
	}
	return length, nil
}

// applyFileXor 对整个缓冲区异或文件级键。
func applyFileXor(bytes []byte, xorKey byte) {
	if xorKey == 0 {
		return
	}
	for i := range bytes {
		bytes[i] ^= xorKey
	}
}

// decodeEntryImpl 按条目的加密方式解密、解压并截到逻辑大小。
func decodeEntryImpl(keySet PazKeySet, slot int, xorKey byte, rc4Material *[256]byte, entry *PAZEntry, encrypted []byte) ([]byte, error) {
	applyFileXor(encrypted, xorKey)
	if keySet.Kind == PazKeyKindPlain && rc4Material != nil {
		return takeLogicalSize(entry, encrypted)
	}
	if rc4Material != nil {
		if schemeVersion(keySet) == 0 {
			table, ok := invertV0MovieTable(*rc4Material)
			if !ok {
				return nil, pazBadIndex()
			}
			for i := range encrypted {
				encrypted[i] = table[encrypted[i]]
			}
			return takeLogicalSize(entry, encrypted)
		}
		if isPlainMovie(*rc4Material, encrypted) {
			return takeLogicalSize(entry, encrypted)
		}
		if len(encrypted) != int(entry.Size) {
			return nil, invalidLength(entry, "mov", len(encrypted), int(entry.Size))
		}
		keyStream := movieKeyStreamFor(keySet, *rc4Material, entry)
		for i := range encrypted {
			encrypted[i] ^= keyStream[i&0xffff]
		}
		return append([]byte(nil), encrypted...), nil
	}
	if entry.Aligned >= 8 && len(encrypted) != int(entry.Aligned) {
		return nil, invalidLength(entry, "Blowfish", len(encrypted), int(entry.Aligned))
	}
	if keySet.Kind != PazKeyKindPlain {
		dataKey := archiveKey(keySet, slot, true)
		NewBlowfish(dataKey[:]).Decrypt(encrypted)
	}
	switch entry.Method {
	case 0:
		return takeLogicalSize(entry, encrypted)
	case 1:
		stored := int(entry.Stored)
		if stored > len(encrypted) {
			return nil, &PAZError{Kind: PAZErrorInvalidEntry, Name: entry.Name,
				Reason: fmt.Sprintf("stored size %d exceeds decrypted range", stored)}
		}
		decoded, err := inflateAll(encrypted[:stored])
		if err != nil {
			return nil, &PAZError{Kind: PAZErrorInvalidEntry, Name: entry.Name,
				Reason: fmt.Sprintf("method=1 zlib inflate failed: %v", err)}
		}
		return takeLogicalSize(entry, decoded)
	default:
		return nil, &PAZError{Kind: PAZErrorUnsupportedMethod, Name: entry.Name, Method: entry.Method}
	}
}

// invalidLength 生成“条目被截断”的错误。
func invalidLength(entry *PAZEntry, kind string, actual, expected int) error {
	return &PAZError{Kind: PAZErrorInvalidEntry, Name: entry.Name,
		Reason: fmt.Sprintf("truncated %s entry: received %d, expected %d", kind, actual, expected)}
}

// takeLogicalSize 把解码结果截到条目声明的逻辑大小。
func takeLogicalSize(entry *PAZEntry, bytes []byte) ([]byte, error) {
	logical := int(entry.Size)
	if len(bytes) < logical {
		return nil, &PAZError{Kind: PAZErrorInvalidEntry, Name: entry.Name,
			Reason: fmt.Sprintf("decoded size %d is shorter than logical size %d", len(bytes), logical)}
	}
	return append([]byte(nil), bytes[:logical]...), nil
}

// decodeResourceFor 按方案口令解密资源；明文方案直接跳过。
func decodeResourceFor(set PazKeySet, name string, size uint32, kind ResourceKind, data []byte) {
	if set.Kind == PazKeyKindPlain {
		return
	}
	if set.Kind != PazKeyKindKnown || set.Index < 0 || set.Index >= len(schemes) {
		DecodeResource(name, size, kind, data)
		return
	}
	scheme := &schemes[set.Index]
	kindIndex := 0
	switch kind {
	case ResourceImage:
		kindIndex = 1
	case ResourceAudio:
		kindIndex = 2
	}
	password := scheme.passwords[kindIndex]
	if password == "" {
		return
	}
	key := KeyBytes(name, size, password)
	skip := 0
	if scheme.version >= 2 {
		skip = int(crc32.ChecksumIEEE(key)>>12) & 255
	}
	RC4XorSkip(key, skip, data)
}

// ParsePAZV0Header 解析 4 字节 v0 头。
func ParsePAZV0Header(header []byte) (PAZHeader, error) {
	if len(header) < PAZV0HeaderLen {
		return PAZHeader{}, pazBadIndex()
	}
	xorKey := header[3]
	var decoded [4]byte
	for i := range decoded {
		decoded[i] = header[i] ^ xorKey
	}
	indexSize := uint32LE(decoded[:])
	if indexSize == 0 || indexSize&7 != 0 {
		return PAZHeader{}, pazBadIndex()
	}
	return PAZHeader{IndexSize: indexSize, xorKey: xorKey}, nil
}

// ParsePAZHeader 解析 36 字节 v1/v2 头。
func ParsePAZHeader(header []byte, xorKey byte) (PAZHeader, error) {
	if len(header) < PAZHeaderLen {
		return PAZHeader{}, pazBadIndex()
	}
	var decoded [PAZHeaderLen]byte
	for i := range decoded {
		decoded[i] = header[i] ^ xorKey
	}
	prefix := decoded[:32]
	if end := indexByte(prefix, 0); end >= 0 {
		prefix = prefix[:end]
	}
	indexSize := uint32LE(decoded[32:])
	if indexSize == 0 {
		return PAZHeader{}, pazBadIndex()
	}
	return PAZHeader{Prefix: lossyUTF8(prefix), IndexSize: indexSize, xorKey: xorKey}, nil
}

// indexByte 是 bytes.IndexByte 的本地版本，避免与参数名冲突。
func indexByte(data []byte, b byte) int {
	for i, v := range data {
		if v == b {
			return i
		}
	}
	return -1
}

// ParsePAZIndex 用内置密钥解析索引。
func ParsePAZIndex(header PAZHeader, encryptedIndex []byte, slot int, material bool) (*PAZIndex, error) {
	return ParsePAZIndexWithKeys(header, encryptedIndex, slot, material, PazKeySet{Kind: PazKeyKindPrimary})
}

// ParsePAZIndexWithKeys 用指定密钥集合解析并校验索引。
func ParsePAZIndexWithKeys(header PAZHeader, encryptedIndex []byte, slot int, material bool, keySet PazKeySet) (*PAZIndex, error) {
	if keySet.Kind == PazKeyKindKnown && (keySet.Index < 0 || keySet.Index >= len(schemes)) {
		return nil, pazBadIndex()
	}
	indexSize := int(header.IndexSize)
	if indexSize < 4 || len(encryptedIndex) != indexSize {
		return nil, pazBadIndex()
	}
	index := append([]byte(nil), encryptedIndex...)
	applyFileXor(index, header.xorKey)
	if slot < 0 || slot >= len(ArchiveOrder) {
		return nil, pazBadIndex()
	}
	if keySet.Kind != PazKeyKindPlain {
		indexKey := archiveKey(keySet, slot, false)
		NewBlowfish(indexKey[:]).Decrypt(index)
	}
	count := int(uint32LE(index[:4]))
	cursor := 4
	var rc4Material *[256]byte
	if material {
		if len(index) < 260 {
			return nil, pazBadIndex()
		}
		var value [256]byte
		copy(value[:], index[4:260])
		rc4Material = &value
		cursor = 260
	}
	if count == 0 || count > (len(index)-cursor)/25 {
		return nil, pazBadIndex()
	}
	entries := make([]PAZEntry, 0, count)
	for i := 0; i < count; i++ {
		if cursor > len(index) {
			return nil, pazBadIndex()
		}
		remaining := index[cursor:]
		nul := indexByte(remaining, 0)
		if nul < 0 {
			return nil, pazBadIndex()
		}
		name := CP932OrGBKToString(remaining[:nul])
		cursor += nul + 1
		end := cursor + 24
		if end < cursor || end > len(index) {
			return nil, pazBadIndex()
		}
		metadata := index[cursor:end]
		fields := [6]uint32{}
		for field := range fields {
			fields[field] = uint32LE(metadata[field*4:])
		}
		cursor = end
		entries = append(entries, PAZEntry{
			Name: name, Offset: fields[0], OffsetHi: fields[1], Size: fields[2],
			Stored: fields[3], Aligned: fields[4], Method: fields[5],
		})
	}
	return &PAZIndex{
		Prefix: header.Prefix, Entries: entries, slot: slot, xorKey: header.xorKey,
		rc4Material: rc4Material, keySet: keySet,
	}, nil
}

// DecodeResource 在索引里找到 method == 0 的条目时解密资源。
func (i *PAZIndex) DecodeResource(name string, size uint32, kind ResourceKind, data []byte) {
	if entry := findPAZEntry(i.Entries, name); entry != nil && entry.Method == 0 {
		decodeResourceFor(i.keySet, name, size, kind, data)
	}
}

// Find 在索引里查找条目。
func (i *PAZIndex) Find(name string) *PAZEntry { return findPAZEntry(i.Entries, name) }

// EntryReadLen 计算条目应读取的字节数。
func (i *PAZIndex) EntryReadLen(entry *PAZEntry, fileLen uint64) (int, error) {
	return entryReadLen(i.rc4Material != nil, entry, fileLen)
}

// DecodeEntry 解码一个已读取的加密条目。
func (i *PAZIndex) DecodeEntry(entry *PAZEntry, encrypted []byte) ([]byte, error) {
	return decodeEntryImpl(i.keySet, i.slot, i.xorKey, i.rc4Material, entry, encrypted)
}
