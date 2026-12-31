package format

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf16"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// LINK 封包索引里的一条。
//
// Size 是「条目起点到数据末尾」的长度减去头部和名字，也就是真正能从
// Offset 读到的字节数；原版的 size 字段包含条目头+名字，所以必须先算出
// 数据起点才能得到净长度。
type linkEntry struct {
	Name         string
	Offset       int64
	Size         int64
	UnpackedSize int64 // pack=1 时为数据前 4 字节；pack=2 时只在 BMR 头存在
	PackType     int   // flags&3：0 原样，1 LZSS，2 BMR
	Packed       bool
	Encrypted    bool
	arc          *linkArchive
	headerOffset int64
	nativeIndex  bool
}

type linkArchive struct {
	version int
	path    string
	f       *os.File
	entries []*linkEntry
}

func openLinkArchive(path string) (*linkArchive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("kaguya: %w", err)
	}
	a := &linkArchive{path: path, f: f}
	entries, err := a.readIndex()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("kaguya: %s: %w", path, err)
	}
	a.entries = entries
	for _, e := range entries {
		e.arc = a
	}
	return a, nil
}

// seekReader 把顺序读取器挪到 off。索引条目之间夹着数据，用 Seek 跳过
// 数据而不是真的读一遍，否则建索引就要把整个封包从磁盘扫一次。
func seekReader(f *os.File, br *bufio.Reader, off int64) error {
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return err
	}
	br.Reset(f)
	return nil
}

func (a *linkArchive) readIndex() ([]*linkEntry, error) {
	fi, err := a.f.Stat()
	if err != nil {
		return nil, err
	}
	fileSize := fi.Size()
	// Modern LINK directories interleave each small header with its payload.
	// Small read-ahead avoids reading megabytes of voice data while mounting.
	br := bufio.NewReaderSize(a.f, 4096)
	if err := seekReader(a.f, br, 0); err != nil {
		return nil, err
	}
	var header [8]byte
	if _, err := io.ReadFull(br, header[:]); err != nil {
		return nil, err
	}
	if string(header[:4]) != "LINK" {
		return nil, errors.New("not a LINK archive")
	}
	// 版本字节形如 '6'；更老的封包这里是目录项数的一部分，只能靠范围判断。
	version := int(header[4] - '0')
	a.version = version
	if version < 3 || version > 6 {
		return a.readOldIndex(br, fileSize)
	}

	// v6 在 8 处还有一个长度由 d[7] 决定的标签串（如 "bgd"），索引起点在其后。
	// v4/v5 固定 0xA，v3 固定 8。
	var base int64
	switch {
	case version == 6:
		base = 8 + int64(header[7])
	case version == 4 || version == 5:
		base = 0xA
	default:
		base = 8
	}
	if err := seekReader(a.f, br, base); err != nil {
		return nil, err
	}

	var entries []*linkEntry
	pos := base
	for pos+4 < fileSize {
		baseOffset := pos
		var buf4 [4]byte
		if _, err := io.ReadFull(br, buf4[:]); err != nil {
			return nil, err
		}
		entrySize := binary.LittleEndian.Uint32(buf4[:])
		if entrySize == 0 {
			break // 末尾填充/结束标记
		}
		if entrySize < 0x10 || int64(entrySize) > fileSize-baseOffset {
			return nil, fmt.Errorf("invalid entry size %d at offset %d", entrySize, baseOffset)
		}
		var buf2 [2]byte
		if _, err := io.ReadFull(br, buf2[:]); err != nil {
			return nil, err
		}
		flags := binary.LittleEndian.Uint16(buf2[:])
		if _, err := br.Discard(7); err != nil {
			return nil, err
		}
		pos += 13

		var name string
		if version == 6 {
			if _, err := io.ReadFull(br, buf2[:]); err != nil {
				return nil, err
			}
			n := int(binary.LittleEndian.Uint16(buf2[:]))
			if n > 0x400 {
				return nil, fmt.Errorf("name length %d too large", n)
			}
			raw := make([]byte, n)
			if _, err := io.ReadFull(br, raw); err != nil {
				return nil, err
			}
			name = decodeLinkNameUTF16(raw)
			pos += 2 + int64(n)
		} else {
			n, err := br.ReadByte()
			if err != nil {
				return nil, err
			}
			if _, err := br.Discard(2); err != nil {
				return nil, err
			}
			raw := make([]byte, int(n))
			if _, err := io.ReadFull(br, raw); err != nil {
				return nil, err
			}
			name = decodeLinkNameCP932(raw)
			pos += 3 + int64(n)
		}
		if name == "" {
			return nil, errors.New("empty entry name")
		}

		e := &linkEntry{
			Name:      name,
			Offset:    pos,
			PackType:  int(flags & 3),
			Encrypted: flags&4 != 0,
		}
		e.Size = int64(entrySize) - (pos - baseOffset)
		if e.Size < 0 {
			return nil, fmt.Errorf("entry %q size underflow", name)
		}
		switch e.PackType {
		case 1:
			// 数据前 4 字节是解压后大小，属于包头而不是压缩流。
			if e.Size < 4 {
				return nil, fmt.Errorf("entry %q lzss header truncated", name)
			}
			if _, err := io.ReadFull(br, buf4[:]); err != nil {
				return nil, err
			}
			e.Packed = true
			// LINK3 marks BMR as pack type 1. Its magic is part of the
			// compressed data, not the LZSS uncompressed length.
			if version == 3 && string(buf4[:3]) == "BMR" {
				if e.Size < 20 {
					return nil, errors.New("short LINK3 BMR header")
				}
				if _, err := io.ReadFull(br, buf4[:]); err != nil {
					return nil, err
				}
				e.PackType = 2
				e.UnpackedSize = int64(binary.LittleEndian.Uint32(buf4[:]))
				if e.UnpackedSize > gameSysMaxEntry {
					return nil, errors.New("oversized LINK3 BMR image")
				}
				var sizes [8]byte
				if _, err := io.ReadFull(br, sizes[:]); err != nil {
					return nil, err
				}
				if binary.LittleEndian.Uint32(sizes[4:]) > gameSysMaxEntry {
					return nil, errors.New("oversized LINK3 BMR stream")
				}
				break
			}
			e.UnpackedSize = int64(binary.LittleEndian.Uint32(buf4[:]))
			e.Offset += 4
			e.Size -= 4
		case 2:
			// 只有以 "BMR" 开头才是压缩数据；否则原版把它当普通数据，
			// 后面还可能落入 OpenEntry 的 "BM" 特殊分支。
			if _, err := io.ReadFull(br, buf4[:]); err != nil {
				return nil, err
			}
			if string(buf4[:3]) == "BMR" {
				if _, err := io.ReadFull(br, buf4[:]); err != nil {
					return nil, err
				}
				e.Packed = true
				e.UnpackedSize = int64(binary.LittleEndian.Uint32(buf4[:]))
			}
		}
		entries = append(entries, e)

		pos = baseOffset + int64(entrySize)
		if err := seekReader(a.f, br, pos); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

// readOldIndex 是版本不在 3..6 时的目录：count、名字区长度、CP932 名字，
// 随后是 offset/size 表。见 ArcLINK.cs ReadOldIndex。
func (a *linkArchive) readOldIndex(br *bufio.Reader, fileSize int64) ([]*linkEntry, error) {
	if err := seekReader(a.f, br, 4); err != nil {
		return nil, err
	}
	var buf4 [4]byte
	if _, err := io.ReadFull(br, buf4[:]); err != nil {
		return nil, err
	}
	count := int(int32(binary.LittleEndian.Uint32(buf4[:])))
	if count <= 0 || count > 0x100000 {
		return nil, fmt.Errorf("sane count expected, got %d", count)
	}
	if _, err := io.ReadFull(br, buf4[:]); err != nil {
		return nil, err
	}
	namesSize := int64(binary.LittleEndian.Uint32(buf4[:]))
	if 12+namesSize > fileSize {
		return nil, errors.New("name table out of bounds")
	}

	names := make([]string, 0, count)
	for i := 0; i < count; i++ {
		var raw []byte
		for {
			b, err := br.ReadByte()
			if err != nil {
				return nil, err
			}
			if b == 0 {
				break
			}
			raw = append(raw, b)
		}
		names = append(names, decodeLinkNameCP932(raw))
	}

	if err := seekReader(a.f, br, 12+namesSize); err != nil {
		return nil, err
	}
	entries := make([]*linkEntry, 0, count)
	for _, name := range names {
		if _, err := io.ReadFull(br, buf4[:]); err != nil {
			return nil, err
		}
		offset := int64(binary.LittleEndian.Uint32(buf4[:]))
		if _, err := io.ReadFull(br, buf4[:]); err != nil {
			return nil, err
		}
		size := int64(binary.LittleEndian.Uint32(buf4[:]))
		if offset < 0 || size < 0 || offset+size > fileSize {
			return nil, fmt.Errorf("entry %q out of bounds", name)
		}
		entries = append(entries, &linkEntry{Name: name, Offset: offset, Size: size})
	}
	return entries, nil
}

func decodeLinkNameUTF16(raw []byte) string {
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return string(utf16.Decode(u))
}

func decodeLinkNameCP932(raw []byte) string {
	out, _, err := transform.Bytes(japanese.ShiftJIS.NewDecoder(), raw)
	if err != nil {
		return string(raw)
	}
	return string(out)
}
