package format

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type nativeIndexBlock struct {
	size    uint64
	count   int
	records []byte
}

// readNativeIndex 读取 v6 原版的 finfo.ini。文件记录的是未调整过的
// LINK 条目偏移和长度，按封包分块。只扫描记录边界，名字推迟到封包
// 真正被使用时再解码，避免标题为了语音等资源分配上万条字符串。
func readNativeIndex(root string) map[string]nativeIndexBlock {
	f, err := os.Open(filepath.Join(root, "Save", "finfo.ini"))
	if err != nil {
		return nil
	}
	defer f.Close()
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) < 4 || len(data) > limit {
		return nil
	}
	remaining := int(binary.LittleEndian.Uint32(data))
	data = data[4:]
	if remaining <= 0 || remaining > len(data)/17 {
		return nil
	}
	blocks := make(map[string]nativeIndexBlock)
	for remaining > 0 {
		if len(data) < 29 {
			return nil
		}
		nameSize := int(data[0])
		if nameSize == 0 || len(data) < 29+nameSize {
			return nil
		}
		name := strings.ToLower(decodeLinkNameCP932(data[1 : 1+nameSize]))
		header := data[1+nameSize : 29+nameSize]
		size := binary.LittleEndian.Uint64(header[8:])
		version := binary.LittleEndian.Uint32(header[16:])
		count := int(binary.LittleEndian.Uint32(header[20:]))
		data = data[29+nameSize:]
		if version != 6 || count <= 0 || count > remaining || count > len(data)/17 {
			return nil
		}
		pos := 0
		for range count {
			if len(data)-pos < 17 || data[pos] != 1 {
				return nil
			}
			n := int(binary.LittleEndian.Uint16(data[pos+1:]))
			if n == 0 || n > len(data)-pos-17 {
				return nil
			}
			pos += 17 + n
		}
		if _, duplicate := blocks[name]; duplicate {
			return nil
		}
		blocks[name] = nativeIndexBlock{size: size, count: count, records: data[:pos]}
		data = data[pos:]
		remaining -= count
	}
	if len(data) != 0 {
		return nil
	}
	return blocks
}

func (block nativeIndexBlock) entries(archive *linkArchive) []*linkEntry {
	if block.count == 0 {
		return nil
	}
	info, err := archive.f.Stat()
	if err != nil || uint64(info.Size()) != block.size {
		return nil
	}
	var header [8]byte
	if _, err := archive.f.ReadAt(header[:], 0); err != nil || string(header[:5]) != "LINK6" {
		return nil
	}
	raw := block.records
	entries := make([]*linkEntry, 0, block.count)
	next := int64(8 + int(header[7]))
	for range block.count {
		n := int(binary.LittleEndian.Uint16(raw[1:]))
		name := decodeLinkNameCP932(raw[3 : 3+n])
		fields := raw[3+n:]
		offset := int64(binary.LittleEndian.Uint64(fields))
		size := int64(binary.LittleEndian.Uint32(fields[8:]))
		flags := binary.LittleEndian.Uint16(fields[12:])
		if name == "" || offset < next+15 || offset-next > 15+0x400 ||
			offset > info.Size() || size > info.Size()-offset {
			return nil
		}
		entries = append(entries, &linkEntry{
			Name: name, Offset: offset, Size: size, PackType: int(flags & 3),
			Encrypted: flags&4 != 0, arc: archive, headerOffset: next, nativeIndex: true,
		})
		next = offset + size
		raw = fields[14:]
	}
	if !matchesNativeEntry(entries[0]) || !matchesNativeEntry(entries[len(entries)-1]) {
		return nil
	}
	return entries
}

// matchesNativeEntry handles same-size archive replacements. The cache can
// suggest a position, but the on-disk header decides the name and codec.
func matchesNativeEntry(entry *linkEntry) bool {
	var record [15 + 0x400]byte
	n := int(entry.Offset - entry.headerOffset)
	if n < 15 || n > len(record) {
		return false
	}
	b := record[:n]
	if _, err := entry.arc.f.ReadAt(b, entry.headerOffset); err != nil {
		return false
	}
	flags := binary.LittleEndian.Uint16(b[4:])
	return int64(binary.LittleEndian.Uint32(b)) == int64(n)+entry.Size &&
		int(binary.LittleEndian.Uint16(b[13:])) == n-15 &&
		int(flags&3) == entry.PackType && (flags&4 != 0) == entry.Encrypted &&
		decodeLinkNameUTF16(b[15:]) == entry.Name
}
