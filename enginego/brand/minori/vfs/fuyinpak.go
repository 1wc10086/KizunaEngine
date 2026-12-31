package vfs

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
)

// FUYINPAK 是汉化组使用的背景补丁封包：
//
//	0..8    魔数 "FUYINPAK"
//	8       u32 数据区起点
//	16      u32 索引起点
//	20      u32 索引长度
//
// 索引由 20 字节记录组成：name_start、name_size、data_offset、stored_size、
// original_size。名称是 Shift-JIS 且以 NUL 结尾，数据是 32 位 BMP。
const (
	fuyinpakMagic      = "FUYINPAK"
	fuyinpakHeaderSize = 24
	fuyinpakRecordSize = 20
	// maxFuyinpakBitmap 与参考实现一致：64 MiB 像素上限加 54 字节头。
	maxFuyinpakBitmap = 64*1024*1024 + 54
)

// fuyinpakEntry 是一个成员在文件里的区间。
type fuyinpakEntry struct {
	offset uint64
	size   int
}

// BackgroundPatch 是已验证索引的 FUYINPAK 背景补丁。
//
// 打开时只校验并记录区间；读取时再按记录打开文件，不把整包载入内存。
type BackgroundPatch struct {
	path    string
	entries map[string]fuyinpakEntry
}

// fuyinpakField 读取 u32 字段并扩展成 u64。
func fuyinpakField(bytes []byte, offset int) uint64 {
	return uint64(binary.LittleEndian.Uint32(bytes[offset : offset+4]))
}

// checkedAdd 做溢出安全的加法；溢出返回 false。
func checkedAdd(a, b uint64) (uint64, bool) {
	if a > math.MaxUint64-b {
		return 0, false
	}
	return a + b, true
}

// OpenBackgroundPatch 打开 path。
//
// 文件不是 FUYINPAK 时返回 (nil, nil)，让调用方继续把它当作普通 PAZ。
// 一旦魔数匹配，任何索引越界、成员重叠或名称非法都返回错误：
// 损坏的汉化包不能静默通过，否则读取阶段会信任错误偏移。
func OpenBackgroundPatch(path string) (*BackgroundPatch, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var magic [8]byte
	if _, err := io.ReadFull(file, magic[:]); err != nil {
		if err == io.ErrUnexpectedEOF || err == io.EOF {
			return nil, nil
		}
		return nil, err
	}
	if string(magic[:]) != fuyinpakMagic {
		return nil, nil
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	size := uint64(info.Size())
	header := make([]byte, fuyinpakHeaderSize)
	if _, err := file.ReadAt(header, 0); err != nil {
		return nil, err
	}
	dataStart := fuyinpakField(header, 8)
	indexStart := fuyinpakField(header, 16)
	indexSize := fuyinpakField(header, 20)
	indexEnd, ok := checkedAdd(indexStart, indexSize)
	if !ok ||
		dataStart < fuyinpakHeaderSize ||
		dataStart > indexStart ||
		indexEnd != size ||
		indexSize == 0 ||
		indexSize > 4096*fuyinpakRecordSize ||
		indexSize%fuyinpakRecordSize != 0 {
		return nil, fmt.Errorf("FUYINPAK 索引范围无效")
	}
	index := make([]byte, int(indexSize))
	if _, err := file.ReadAt(index, int64(indexStart)); err != nil {
		return nil, err
	}
	entries := make(map[string]fuyinpakEntry)
	type interval struct{ start, end uint64 }
	intervals := make([]interval, 0, 2*(len(index)/fuyinpakRecordSize))
	for at := 0; at < len(index); at += fuyinpakRecordSize {
		record := index[at : at+fuyinpakRecordSize]
		nameStart := fuyinpakField(record, 0)
		nameSize := fuyinpakField(record, 4)
		dataOffset := fuyinpakField(record, 8)
		storedSize := fuyinpakField(record, 12)
		originalSize := fuyinpakField(record, 16)
		nameEnd, nameOK := checkedAdd(nameStart, nameSize)
		if !nameOK ||
			nameSize < 2 || nameSize > 256 ||
			nameStart < dataStart ||
			nameEnd > indexStart {
			return nil, fmt.Errorf("FUYINPAK 名称范围无效")
		}
		dataEnd, dataOK := checkedAdd(dataOffset, storedSize)
		if !dataOK ||
			storedSize != originalSize ||
			storedSize < 54 || storedSize > maxFuyinpakBitmap ||
			dataOffset < dataStart ||
			dataEnd > indexStart {
			return nil, fmt.Errorf("FUYINPAK 图像范围或存储方式无效")
		}
		intervals = append(intervals, interval{nameStart, nameEnd}, interval{dataOffset, dataEnd})
		nameBytes := make([]byte, int(nameSize))
		if _, err := file.ReadAt(nameBytes, int64(nameStart)); err != nil {
			return nil, err
		}
		if nameBytes[len(nameBytes)-1] != 0 {
			return nil, fmt.Errorf("FUYINPAK 名称缺少结束符")
		}
		name, valid := decodeShiftJISStrict(nameBytes[:len(nameBytes)-1])
		if !valid {
			return nil, fmt.Errorf("FUYINPAK 名称无效")
		}
		canonical, ok := CanonicalResourceName(name)
		if !ok || strings.ContainsAny(canonical, "/\x00") {
			return nil, fmt.Errorf("FUYINPAK 名称无效")
		}
		stem, ok := strings.CutSuffix(canonical, ".bmp")
		if !ok {
			return nil, fmt.Errorf("FUYINPAK 成员不是 BMP")
		}
		signature := make([]byte, 2)
		if _, err := file.ReadAt(signature, int64(dataOffset)); err != nil {
			return nil, err
		}
		if string(signature) != "BM" {
			return nil, fmt.Errorf("FUYINPAK BMP 签名无效")
		}
		key := stem + ".png"
		if _, exists := entries[key]; exists {
			return nil, fmt.Errorf("FUYINPAK 成员重名")
		}
		entries[key] = fuyinpakEntry{offset: dataOffset, size: int(storedSize)}
	}
	sort.Slice(intervals, func(i, j int) bool {
		if intervals[i].start != intervals[j].start {
			return intervals[i].start < intervals[j].start
		}
		return intervals[i].end < intervals[j].end
	})
	for i := 1; i < len(intervals); i++ {
		if intervals[i-1].end > intervals[i].start {
			return nil, fmt.Errorf("FUYINPAK 成员重叠")
		}
	}
	return &BackgroundPatch{path: path, entries: entries}, nil
}

// Contains 报告补丁里是否有这张背景（键是规范化后的 .png 名）。
func (p *BackgroundPatch) Contains(name string) bool {
	if p == nil {
		return false
	}
	_, ok := p.entries[name]
	return ok
}

// Read 读取一个成员的原始 BMP 字节。
func (p *BackgroundPatch) Read(name string) ([]byte, error) {
	entry, ok := p.entries[name]
	if !ok {
		return nil, fmt.Errorf("FUYINPAK 找不到背景 %s", name)
	}
	file, err := os.Open(p.path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bytes := make([]byte, entry.size)
	if _, err := file.ReadAt(bytes, int64(entry.offset)); err != nil {
		return nil, err
	}
	return bytes, nil
}
