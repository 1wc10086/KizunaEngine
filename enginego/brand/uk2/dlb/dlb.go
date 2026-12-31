// Package dlb 读取 UK2 的 DLB 归档。
//
// 布局（来自参考实现与 UK2.EXE 的读取代码）：
//
//	0x16 字节  "<< dlb file Ver1.00>>\0"
//	u16 LE     条目数 N
//	N * 0x15   条目表
//
// 条目：0x0D 字节 NUL 结尾的 Shift-JIS 文件名、u32 LE 绝对偏移、
// u32 LE 长度。数据区紧跟条目表。
package dlb

import (
	"encoding/binary"
	"fmt"
	"strings"

	"kizuna/enginego/brand/uk2/nls"
)

const (
	magicLen  = 22
	entrySize = 0x15
)

var magic = []byte("<< dlb file Ver1.00>>\x00")

// Entry 是归档里的一条。
type Entry struct {
	Name   string
	Offset uint32
	Size   uint32
}

// Archive 是一个已解析的 DLB。
type Archive struct {
	bytes   []byte
	entries []Entry
	byName  map[string]int
}

// Parse 解析 DLB 字节。encoding 决定文件名的解释方式。
func Parse(bytes []byte, encoding nls.Encoding) (*Archive, error) {
	if len(bytes) < magicLen+2 {
		return nil, fmt.Errorf("uk2: DLB is smaller than its header")
	}
	if string(bytes[:magicLen]) != string(magic) {
		return nil, fmt.Errorf("uk2: expected DLB Ver1.00 header")
	}
	count := int(binary.LittleEndian.Uint16(bytes[magicLen:]))
	tableAt := magicLen + 2
	tableEnd := tableAt + count*entrySize
	if tableEnd > len(bytes) {
		return nil, fmt.Errorf("uk2: DLB entry table exceeds archive length")
	}
	entries := make([]Entry, 0, count)
	byName := make(map[string]int, count)
	for index := 0; index < count; index++ {
		at := tableAt + index*entrySize
		rawName := bytes[at : at+0x0d]
		name := nls.DecodeName(encoding, rawName)
		offset := binary.LittleEndian.Uint32(bytes[at+0x0d:])
		size := binary.LittleEndian.Uint32(bytes[at+0x11:])
		end := uint64(offset) + uint64(size)
		if int(offset) < tableEnd || end > uint64(len(bytes)) {
			return nil, fmt.Errorf("uk2: DLB entry %q lies outside archive data", name)
		}
		entries = append(entries, Entry{Name: name, Offset: offset, Size: size})
		// 原版按不区分大小写查找；同名条目后出现的覆盖前者。
		byName[strings.ToUpper(name)] = len(entries) - 1
	}
	return &Archive{bytes: bytes, entries: entries, byName: byName}, nil
}

// Entries 返回条目表（保持文件顺序）。
func (a *Archive) Entries() []Entry { return a.entries }

// Lookup 按名字（不区分大小写）找条目。
func (a *Archive) Lookup(name string) (Entry, bool) {
	index, ok := a.byName[strings.ToUpper(name)]
	if !ok {
		return Entry{}, false
	}
	return a.entries[index], true
}

// Read 读取一个条目。返回的切片指向归档内部，调用方不得修改。
func (a *Archive) Read(name string) ([]byte, error) {
	entry, ok := a.Lookup(name)
	if !ok {
		return nil, fmt.Errorf("uk2: DLB entry %q was not found", name)
	}
	start := int(entry.Offset)
	return a.bytes[start : start+int(entry.Size)], nil
}
