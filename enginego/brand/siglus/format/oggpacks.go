package format

// OVK（Ogg/Vorbis 封包）与 OWP（整文件异或的 Ogg）容器
// （crates/siglus_assets/src/ovk.rs、ogg_xor.rs）。
//
// 两者最终都交给宿主播放：
//   - OVK 的条目是完整 Ogg 流，可直接按 [offset, size) 切片交给平台解码器；
//   - OWP 是先异或 0x39 的 Ogg，宿主拿到的是**已解密**字节。
//
// Go 侧只做索引与子区间读出，不做 Vorbis 解码：整曲解码在手机上既慢又费
// 内存，而平台解码器（fvp/libmdk）本来就会做流式解码。

import (
	"errors"
	"fmt"
	"io"
)

var (
	ErrOVKZeroEntries = errors.New("ovk: zero entries")
	ErrOVKIndex       = errors.New("ovk: entry index out of range")
	ErrOVKZeroSize    = errors.New("ovk: zero-size entry")
	ErrOVKRange       = errors.New("ovk: subrange out of file")
	ErrOggMagic       = errors.New("ogg: missing OggS magic")
)

// OVKEntry 是封包里一条音频（完整 Ogg 流）。
type OVKEntry struct {
	Size        uint32
	Offset      uint32
	No          uint32
	SampleCount uint32
}

// OVKPack 持有 OVK 的索引与底层 reader。
type OVKPack struct {
	r       io.ReaderAt
	entries []OVKEntry
	fileLen int64
	// NoIndex 建立 "no → 索引" 映射：OVK 的 no 字段就是游戏脚本里引用的
	// 音频编号，直接按 no 查比按顺序下标查更贴近原引擎语义。
	NoIndex map[uint32]int
}

// OVKOpen 读头部条目表并校验每个条目范围。
func OVKOpen(r io.ReaderAt, fileLen int64) (*OVKPack, error) {
	var head [4]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return nil, err
	}
	count := uint32(head[0]) | uint32(head[1])<<8 | uint32(head[2])<<16 | uint32(head[3])<<24
	if count == 0 {
		return nil, ErrOVKZeroEntries
	}
	if count > 1<<20 {
		return nil, ErrOVKRange
	}
	table := make([]byte, int(count)*16)
	if _, err := r.ReadAt(table, 4); err != nil {
		return nil, err
	}
	pack := &OVKPack{r: r, fileLen: fileLen, entries: make([]OVKEntry, count), NoIndex: make(map[uint32]int, count)}
	for i := range pack.entries {
		at := i * 16
		pack.entries[i] = OVKEntry{
			Size:        binaryLE32(table[at:]),
			Offset:      binaryLE32(table[at+4:]),
			No:          binaryLE32(table[at+8:]),
			SampleCount: binaryLE32(table[at+12:]),
		}
	}
	for i := range pack.entries {
		e := &pack.entries[i]
		if e.Size == 0 {
			continue
		}
		if err := OggValidateSubrange(fileLen, int64(e.Offset), int64(e.Size)); err != nil {
			return nil, fmt.Errorf("ovk: entry[%d]: %w", i, err)
		}
		if _, dup := pack.NoIndex[e.No]; !dup {
			pack.NoIndex[e.No] = i
		}
	}
	return pack, nil
}

func binaryLE32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func (p *OVKPack) Entries() []OVKEntry { return p.entries }

// FindByNo 按音频编号查条目。
func (p *OVKPack) FindByNo(no uint32) (*OVKEntry, bool) {
	if i, ok := p.NoIndex[no]; ok {
		return &p.entries[i], true
	}
	return nil, false
}

// ReadEntry 读出条目字节（完整 Ogg 流）。
func (p *OVKPack) ReadEntry(idx int) ([]byte, error) {
	if idx < 0 || idx >= len(p.entries) {
		return nil, ErrOVKIndex
	}
	e := &p.entries[idx]
	if e.Size == 0 {
		return nil, ErrOVKZeroSize
	}
	out := make([]byte, e.Size)
	if _, err := p.r.ReadAt(out, int64(e.Offset)); err != nil {
		return nil, err
	}
	return out, nil
}

// OWP 是整文件异或的 Ogg 音频。
const OWPDefaultXORKey byte = 0x39

// OWPRead 读出整文件并解密。整文件读入是必要的：宿主解码器需要顺序流，
// 而文件通常只有几百 KB 到几 MB（单曲 BGM/SE），不值得为它做分块流式层。
func OWPRead(r io.ReaderAt, size int64, key byte) ([]byte, error) {
	if size <= 0 || size > 256<<20 {
		return nil, ErrOVKRange
	}
	out := make([]byte, size)
	if _, err := r.ReadAt(out, 0); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] ^= key
	}
	return out, nil
}

// OggValidateSubrange 校验 [offset, offset+size) 落在文件内。
// size==0 表示"到文件末尾"（原实现的约定）。
func OggValidateSubrange(fileLen, offset, size int64) error {
	if offset < 0 || offset > fileLen {
		return fmt.Errorf("%w: offset %d > file %d", ErrOVKRange, offset, fileLen)
	}
	if size == 0 {
		return nil
	}
	if offset+size > fileLen {
		return fmt.Errorf("%w: [%d,%d) > file %d", ErrOVKRange, offset, offset+size, fileLen)
	}
	return nil
}

// LooksLikeOgg 判断字节流是否以 OggS 开头。
func LooksLikeOgg(buf []byte) bool {
	return len(buf) >= 4 && buf[0] == 'O' && buf[1] == 'g' && buf[2] == 'g' && buf[3] == 'S'
}
