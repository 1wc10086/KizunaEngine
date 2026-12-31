package format

// KOEPAC / NWK 语音封包解码（crates/reallive/src/sound.rs 的 VoiceArchive）。
//
// RealLive 系的语音有三种封包：
//   - KOEPAC：单声道 8-bit 平方律 DPCM，块大小固定 0x400；
//   - NWK：条目是完整音频流（RIFF WAVE / Ogg / NWA），容器只存
//     (length, offset, no) 三元组；
//   - OVK：见 oggpacks.go。
//
// 原引擎在 VoiceArchive::open 里按内容/扩展名选路：前 6 字节是 "KOEPAC"
// 就是 KOEPAC；否则扩展名是 .ovk 就是 OVK；其余按 NWK 解。Go 侧沿用同一
// 判定，避免依赖发行版实际用的扩展名（有的作品把 KOEPAC 存成 .wav）。
//
// 为什么 Go 要自己解 KOEPAC：宿主只认平台解码器能吃的容器（WAV/Ogg），
// 8-bit DPCM 必须先在引擎里还原成 PCM16。NWA 已经是这么做的（nwa.go）。

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"
)

const (
	koepacBlockSize   = 0x400
	koepacRateDefault = 22050
)

var (
	ErrKoepacMagic  = fmt.Errorf("koepac: bad magic")
	ErrKoepacBlocks = fmt.Errorf("koepac: invalid block count")
)

// KoepacArchive 是 KOEPAC 语音封包的索引。
type KoepacArchive struct {
	rate    uint32
	entries map[uint32]KoepacEntry
}

type KoepacEntry struct {
	Offset uint32
	Blocks uint32
}

// KoepacOpen 读 KOEPAC 头与条目表。count 在 0x10，采样率在 0x18
// （0 表示 22050），条目表在 0x20，每项 8 字节：
// u16 no、u16 blocks、u32 offset。
func KoepacOpen(r io.ReaderAt, size int64) (*KoepacArchive, error) {
	var head [0x20]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return nil, err
	}
	if string(head[:6]) != "KOEPAC" {
		return nil, ErrKoepacMagic
	}
	count := binary.LittleEndian.Uint32(head[0x10:])
	rate := binary.LittleEndian.Uint32(head[0x18:])
	if rate == 0 {
		rate = koepacRateDefault
	}
	if count == 0 || count > 1<<20 {
		return nil, ErrKoepacBlocks
	}
	table := make([]byte, int(count)*8)
	if _, err := r.ReadAt(table, 0x20); err != nil {
		return nil, err
	}
	a := &KoepacArchive{rate: rate, entries: make(map[uint32]KoepacEntry, count)}
	for i := range count {
		at := i * 8
		no := binary.LittleEndian.Uint16(table[at:])
		blocks := binary.LittleEndian.Uint16(table[at+2:])
		offset := binary.LittleEndian.Uint32(table[at+4:])
		a.entries[uint32(no)] = KoepacEntry{Offset: offset, Blocks: uint32(blocks)}
	}
	return a, nil
}

// Rate 返回封包采样率。
func (a *KoepacArchive) Rate() uint32 { return a.rate }

// FindByNo 按语音编号取条目。
func (a *KoepacArchive) FindByNo(no uint32) (KoepacEntry, bool) {
	e, ok := a.entries[no]
	return e, ok
}

// KoepacEntryWAV 解码一条 KOEPAC 语音为 RIFF PCM16 单声道 WAV。
func (a *KoepacArchive) KoepacEntryWAV(r io.ReaderAt, size int64, no uint32) ([]byte, error) {
	e, ok := a.FindByNo(no)
	if !ok {
		return nil, fmt.Errorf("koepac: entry %d not found", no)
	}
	if e.Blocks == 0 || e.Blocks > 1<<20 {
		return nil, ErrKoepacBlocks
	}
	sizes := make([]uint16, e.Blocks)
	buf := make([]byte, int(e.Blocks)*2)
	if _, err := r.ReadAt(buf, int64(e.Offset)); err != nil {
		return nil, fmt.Errorf("koepac: %w", err)
	}
	for i := range sizes {
		sizes[i] = binary.LittleEndian.Uint16(buf[i*2:])
	}
	samples := make([]int16, 0, int(e.Blocks)*koepacBlockSize)
	at := int64(e.Offset) + int64(e.Blocks)*2
	for _, sz := range sizes {
		block := make([]byte, int(sz))
		if sz > 0 {
			if _, err := r.ReadAt(block, at); err != nil {
				return nil, fmt.Errorf("koepac: %w", err)
			}
		}
		at += int64(sz)
		samples = append(samples, decodeKoepacBlock(block)...)
	}
	return monoPCM16WAV(a.rate, samples), nil
}

// decodeKoepacBlock 解一个 0x400 采样的块。size==0 是静音，0x400 是
// 原始平方律采样，其余是 nibble 差分流。
func decodeKoepacBlock(block []byte) []int16 {
	out := make([]int16, koepacBlockSize)
	if len(block) == 0 {
		return out
	}
	if len(block) == koepacBlockSize {
		for i, b := range block {
			out[i] = koeSample(b)
		}
		return out
	}
	var d byte
	produced := 0
	j := 0
	for j < len(block) && produced < koepacBlockSize {
		s := block[j]
		if (s+1)&0x0f != 0 {
			d -= koeDelta(s & 0x0f)
		} else {
			low := (s >> 4) & 0x0f
			j++
			var next byte
			if j < len(block) {
				next = block[j]
			}
			d -= koeDelta(low | ((next << 4) & 0xf0))
		}
		out[produced] = koeSample(d)
		produced++
		s >>= 4
		if (s+1)&0x0f != 0 {
			d -= koeDelta(s & 0x0f)
		} else {
			j++
			var next byte
			if j < len(block) {
				next = block[j]
			}
			d -= koeDelta(next)
		}
		out[produced] = koeSample(d)
		produced++
		j++
	}
	return out
}

// koeSample 把 8-bit 平方律采样展开成 i16。0/128/255 两端饱和，
// 其余按 sign(v)*(2v²-1)，与原解释器表逐项一致。
func koeSample(b byte) int16 {
	switch b {
	case 0:
		return math.MinInt16
	case 128:
		return 0
	case 255:
		return math.MaxInt16
	}
	v := int32(b) - 128
	mag := 2*v*v - 1
	if v < 0 {
		return int16(-mag)
	}
	return int16(mag)
}

// koeDelta 是差分解码表：code 0,1,2,... → 0,-1,+1,-2,...
func koeDelta(code byte) byte {
	if code&1 == 0 {
		return code >> 1
	}
	return 0xff - (code >> 1)
}

// NwkArchive 是 NWK 语音封包索引：count 在 0，随后每项 12 字节
// （u32 length、u32 offset、u32 no）。
type NwkArchive struct {
	entries map[uint32]NwkEntry
}

type NwkEntry struct {
	Size   uint32
	Offset uint32
	No     uint32
}

// NwkOpen 读 NWK 头与条目表。
func NwkOpen(r io.ReaderAt, size int64) (*NwkArchive, error) {
	var head [4]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return nil, err
	}
	count := binary.LittleEndian.Uint32(head[:])
	if count == 0 || count > 1<<20 {
		return nil, fmt.Errorf("nwk: invalid entry count %d", count)
	}
	table := make([]byte, int(count)*12)
	if _, err := r.ReadAt(table, 4); err != nil {
		return nil, err
	}
	a := &NwkArchive{entries: make(map[uint32]NwkEntry, count)}
	for i := range count {
		at := i * 12
		e := NwkEntry{
			Size:   binary.LittleEndian.Uint32(table[at:]),
			Offset: binary.LittleEndian.Uint32(table[at+4:]),
			No:     binary.LittleEndian.Uint32(table[at+8:]),
		}
		a.entries[e.No] = e
	}
	return a, nil
}

// FindByNo 按语音编号取条目。
func (a *NwkArchive) FindByNo(no uint32) (NwkEntry, bool) {
	e, ok := a.entries[no]
	return e, ok
}

// ReadEntry 读出一条 NWK 语音的原始字节（可能是 WAV/Ogg/NWA）。
func (a *NwkArchive) ReadEntry(r io.ReaderAt, size int64, no uint32) ([]byte, error) {
	e, ok := a.FindByNo(no)
	if !ok {
		return nil, fmt.Errorf("nwk: entry %d not found", no)
	}
	if e.Size == 0 || uint64(e.Offset)+uint64(e.Size) > uint64(size) {
		return nil, fmt.Errorf("nwk: entry %d out of range", no)
	}
	out := make([]byte, e.Size)
	if _, err := r.ReadAt(out, int64(e.Offset)); err != nil {
		return nil, err
	}
	return out, nil
}

// monoPCM16WAV 组装 44 字节 RIFF 头的单声道 PCM16 WAV。
func monoPCM16WAV(rate uint32, samples []int16) []byte {
	if rate == 0 {
		rate = koepacRateDefault
	}
	dataBytes := uint64(len(samples)) * 2
	h := NWAHeader{
		Channels: 1, BitsPerSample: 16, SamplesPerSec: rate,
	}
	wav := nwaWAVHeader(h, 2, dataBytes)
	for _, s := range samples {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], uint16(s))
		wav = append(wav, b[:]...)
	}
	return wav
}

// IsKoepacMagic 报告字节流是否以 KOEPAC 头开始。
func IsKoepacMagic(head []byte) bool { return strings.HasPrefix(string(head), "KOEPAC") }
