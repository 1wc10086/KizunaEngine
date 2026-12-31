// Package archive 读取 AVG32 的 PACL 封包（对应 Rust crates/avg32/src/archive.rs）。
//
// PACL 是 AVG32 的数据封包：0x20 字节头 + 每条 0x20 字节的目录项，目录项里
// 是 16 字节文件名、偏移、压缩大小、解压大小。封包内各条目通常用 PACK 头
// 包着的 LZ 流压缩，少数条目原样存储（压缩大小 == 解压大小）。
package archive

import (
	"errors"
	"fmt"
	"os"

	"kizuna/enginego/brand/avg32/nls"
)

const (
	headerSize = 0x20
	entrySize  = 0x20
)

// Entry 是 PACL 目录中的一条记录。
type Entry struct {
	Name         string
	Offset       uint32
	PackedSize   uint32
	UnpackedSize uint32
}

// Archive 是整个 PACL 封包的内存副本加目录。
//
// 整个封包一次读进内存：AVG32 的封包最大也就几十 MB，而按需 seek 会在
// Android 的 FUSE 存储上产生大量小随机读；一次性读入后所有取条目都是纯内存切片。
type Archive struct {
	bytes   []byte
	entries []Entry
}

var (
	errShortHeader = errors.New("avg32: PACL archive is smaller than its header")
	errBadMagic    = errors.New("avg32: expected PACL archive magic")
	errTableRange  = errors.New("avg32: PACL entry table exceeds archive size")
)

// FromPath 读取并解析一个 PACL 文件。
func FromPath(path string) (*Archive, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read AVG32 PACL archive %s: %w", path, err)
	}
	return FromBytes(bytes)
}

// FromBytes 解析内存里的 PACL 封包。
func FromBytes(bytes []byte) (*Archive, error) {
	if len(bytes) < headerSize {
		return nil, errShortHeader
	}
	if string(bytes[:4]) != "PACL" {
		return nil, errBadMagic
	}
	count := uint64(readU32(bytes, 0x10))
	if count > uint64((len(bytes)-headerSize)/entrySize) {
		return nil, errTableRange
	}
	tableEnd := headerSize + int(count)*entrySize
	entries := make([]Entry, 0, count)
	for index := 0; index < int(count); index++ {
		at := headerSize + index*entrySize
		nameBytes := bytes[at : at+0x10]
		nameEnd := 0x10
		for i, b := range nameBytes {
			if b == 0 {
				nameEnd = i
				break
			}
		}
		if nameEnd == 0 {
			return nil, fmt.Errorf("avg32: PACL entry %d has an empty name", index)
		}
		name := nls.DecodeName(nameBytes[:nameEnd])
		offset := readU32(bytes, at+0x10)
		packedSize := readU32(bytes, at+0x14)
		unpackedSize := readU32(bytes, at+0x18)
		// 目录只验证数据起点。压缩大小可能包含未写入的末尾填充，
		// 实际载荷是否完整由 ReadEntry 根据压缩流判断。
		if uint64(offset) < uint64(tableEnd) || uint64(offset) > uint64(len(bytes)) {
			return nil, fmt.Errorf("avg32: PACL entry %s is outside archive data", name)
		}
		entries = append(entries, Entry{
			Name:         name,
			Offset:       offset,
			PackedSize:   packedSize,
			UnpackedSize: unpackedSize,
		})
	}
	return &Archive{bytes: bytes, entries: entries}, nil
}

// Entries 返回目录（只读）。
func (a *Archive) Entries() []Entry { return a.entries }

// Entry 按名字查找条目（ASCII 大小写不敏感，找不到时再按 Shift-JIS 读法试一次）。
func (a *Archive) Entry(name string) (Entry, bool) {
	find := func(wanted string) (Entry, bool) {
		for _, entry := range a.entries {
			if equalFoldASCII(entry.Name, wanted) {
				return entry, true
			}
		}
		return Entry{}, false
	}
	if entry, ok := find(name); ok {
		return entry, true
	}
	if fallback, ok := nls.SjisFallback(name); ok {
		return find(fallback)
	}
	return Entry{}, false
}

// Read 按名字读取条目，压缩条目会自动解压。
func (a *Archive) Read(name string) ([]byte, error) {
	entry, ok := a.Entry(name)
	if !ok {
		return nil, fmt.Errorf("avg32: PACL entry %q was not found", name)
	}
	return a.ReadEntry(entry)
}

// ReadEntry 读取指定条目。
func (a *Archive) ReadEntry(entry Entry) ([]byte, error) {
	start := uint64(entry.Offset)
	end := start + uint64(entry.PackedSize)
	fileSize := uint64(len(a.bytes))
	if start > fileSize {
		return nil, fmt.Errorf("avg32: PACL entry %s is outside archive data", entry.Name)
	}
	if entry.PackedSize == entry.UnpackedSize {
		if end > fileSize {
			return nil, fmt.Errorf("avg32: uncompressed PACL entry %s is truncated", entry.Name)
		}
		return append([]byte(nil), a.bytes[start:end]...), nil
	}
	packed := a.bytes[start:min(end, fileSize)]
	if len(packed) < 0x10 || string(packed[:4]) != "PACK" {
		return nil, fmt.Errorf("avg32: compressed PACL entry %s has no PACK header", entry.Name)
	}
	declaredUnpacked := readU32(packed, 8)
	declaredPacked := readU32(packed, 12)
	if declaredUnpacked != entry.UnpackedSize || declaredPacked != entry.PackedSize {
		return nil, fmt.Errorf("avg32: PACK sizes disagree with PACL entry %s", entry.Name)
	}
	payload := packed[0x10:]
	// 每个匹配 token 最多生成 17 个字节。先用实际载荷长度排除不可能的
	// 声明尺寸，避免为截断或错误的封包申请大块输出内存。
	if uint64(declaredUnpacked) > uint64(len(payload))*17 {
		return nil, fmt.Errorf("avg32: incomplete PACK payload for %s", entry.Name)
	}
	// LZ 解出声明的长度即完成。KANON 汉化版末条记录的目录和 PACK 头
	// 都把末尾填充计入压缩大小，但文件结束在最后一个有效 token 之后。
	out, err := UnpackLZ(payload, int(declaredUnpacked))
	if err != nil {
		return nil, fmt.Errorf("failed to decompress AVG32 PACL entry %s: %w", entry.Name, err)
	}
	return out, nil
}

// UnpackLZ 展开 AVG32 的 MSB-first LZ 流（PACL 的 PACK 载荷与 PDT10 共用）。
//
// 每 8 个 token 共用一个标志字节，标志位从高位到低位：1 = 一个字面字节；
// 0 = 两个字节的匹配 token：低 4 位 +2 是复制长度，高 12 位 +1 是回退距离。
// 复制按字节逐个进行，允许与输出区重叠（RUN 式复制）。
func UnpackLZ(input []byte, outputLen int) ([]byte, error) {
	if outputLen < 0 {
		return nil, errors.New("avg32: negative LZ output length")
	}
	at := 0
	output := make([]byte, 0, outputLen)
	for len(output) < outputLen {
		if at >= len(input) {
			return nil, errors.New("avg32: LZ stream ended before flags")
		}
		flags := input[at]
		at++
		for bit := 0; bit < 8 && len(output) < outputLen; bit++ {
			if flags&(0x80>>bit) != 0 {
				if at >= len(input) {
					return nil, errors.New("avg32: LZ literal runs past input")
				}
				output = append(output, input[at])
				at++
				continue
			}
			if at+1 >= len(input) {
				return nil, errors.New("avg32: LZ match runs past input")
			}
			token := uint16(input[at]) | uint16(input[at+1])<<8
			at += 2
			count := int(token&0x0f) + 2
			distance := int(token>>4) + 1
			if distance > len(output) {
				return nil, errors.New("avg32: LZ match refers before output start")
			}
			for i := 0; i < count && len(output) < outputLen; i++ {
				output = append(output, output[len(output)-distance])
			}
		}
	}
	return output, nil
}

func readU32(bytes []byte, at int) uint32 {
	if at < 0 || at+4 > len(bytes) {
		return 0
	}
	return uint32(bytes[at]) | uint32(bytes[at+1])<<8 | uint32(bytes[at+2])<<16 | uint32(bytes[at+3])<<24
}

// equalFoldASCII 只折叠 ASCII 大小写：文件名是 CP932/GBK 字节解码出来的，
// 对非 ASCII 做 Unicode 折叠可能把两个不同的日文名字当成同一个。
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
