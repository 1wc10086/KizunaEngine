// Package music 解析 UK2 的 MMD/MMM 音乐资源外层结构。
//
// 实际的 FM 合成（PMD/YM2608）不在 Go 侧做：按本项目的分工，音频播放
// 交给 Flutter 的音频宿主。这里保留参考实现的目录解析，因为：
//   - M0 需要用 UK2.CFG 的 MIDI_EXT/FM_EXT 决定读哪个资源；
//   - 宿主需要知道资源字节与曲名（写临时文件、显示曲目信息）。
package music

import (
	"encoding/binary"
	"fmt"
	"strings"
)

const (
	mmmTrackCount   = 13
	mmmTrackTable   = mmmTrackCount * 2
	mmdTrackCount   = 18
	mmdTrackStart   = 2
	mmdTrackTable   = mmdTrackCount * 4
	mmdDirectoryEnd = mmdTrackStart + mmdTrackTable
	mmdTitleOffset  = 0x50
)

// Kind 是音乐资源类型。
type Kind int

const (
	Mmd Kind = iota
	Mmm
)

// Track 是一个通道流（MMM 用 big-endian 偏移表，MMD 用 18 项目录）。
type Track struct {
	Index    int
	Offset   int
	HasData  bool
	DataFrom int
	DataTo   int
	// Channel 仅 MMD 有效：0xFF 表示驱动控制流。
	Channel int
	Key     byte
}

// File 是一个已解析的音乐资源。
type File struct {
	kind        Kind
	bytes       []byte
	mmdTempo    byte
	mmdKey      byte
	hasMmdMeta  bool
	mmdTitleEnd int
	tracks      []Track
}

// FromBytes 解析资源。
func FromBytes(kind Kind, bytes []byte) (*File, error) {
	if len(bytes) == 0 {
		return nil, fmt.Errorf("uk2: music resource is empty")
	}
	file := &File{kind: kind, bytes: bytes}
	var err error
	if kind == Mmd {
		err = file.parseMmd()
	} else {
		err = file.parseMmm()
	}
	if err != nil {
		return nil, err
	}
	return file, nil
}

// Kind 返回资源类型。
func (f *File) Kind() Kind { return f.kind }

// Bytes 是原始资源。
func (f *File) Bytes() []byte { return f.bytes }

// Tracks 是解析出的通道表。
func (f *File) Tracks() []Track { return f.tracks }

// MmdTempo 是 MMD 的速度（仅 MMD）。
func (f *File) MmdTempo() (byte, bool) { return f.mmdTempo, f.hasMmdMeta }

// MmdKey 是 MMD 的全局移调（仅 MMD）。
func (f *File) MmdKey() (byte, bool) { return f.mmdKey, f.hasMmdMeta }

// MmdTitle 是 0x50 起 NUL 结尾的标题。
func (f *File) MmdTitle() ([]byte, bool) {
	if !f.hasMmdMeta {
		return nil, false
	}
	return f.bytes[mmdTitleOffset:f.mmdTitleEnd], true
}

// TrackBytes 取一个通道的数据切片。
func (f *File) TrackBytes(index int) ([]byte, bool) {
	if index < 0 || index >= len(f.tracks) {
		return nil, false
	}
	track := f.tracks[index]
	if !track.HasData {
		return nil, false
	}
	return f.bytes[track.DataFrom:track.DataTo], true
}

func (f *File) parseMmd() error {
	bytes := f.bytes
	if len(bytes) < mmdDirectoryEnd || len(bytes) <= mmdTitleOffset {
		return fmt.Errorf("uk2: MMD resource is %d bytes, shorter than its track directory or title field", len(bytes))
	}
	f.mmdTempo = bytes[0]
	f.mmdKey = bytes[1]
	f.hasMmdMeta = true
	if f.mmdTempo == 0 {
		return fmt.Errorf("uk2: MMD tempo is zero")
	}
	titleEnd := mmdTitleOffset
	for titleEnd < len(bytes) && bytes[titleEnd] != 0 {
		titleEnd++
	}
	if titleEnd == len(bytes) {
		return fmt.Errorf("uk2: MMD title at %#x is not NUL terminated", mmdTitleOffset)
	}
	f.mmdTitleEnd = titleEnd
	titleDataEnd := titleEnd + 1
	type dirEntry struct {
		channel int
		key     byte
		offset  int
	}
	directory := make([]dirEntry, mmdTrackCount)
	previous := 0
	for slot := 0; slot < mmdTrackCount; slot++ {
		start := mmdTrackStart + slot*4
		offset := int(binary.LittleEndian.Uint16(bytes[start:]))
		key := bytes[start+2]
		channelID := bytes[start+3]
		if offset < titleDataEnd || offset >= len(bytes) {
			return fmt.Errorf("uk2: MMD track %d offset %#x is outside the score data", slot, offset)
		}
		if offset < previous {
			return fmt.Errorf("uk2: MMD track %d offset %#x is not monotonic", slot, offset)
		}
		previous = offset
		channel := -1
		if channelID != 0xff {
			if channelID >= 16 {
				return fmt.Errorf("uk2: MMD track %d has invalid MIDI channel %#x", slot, channelID)
			}
			channel = int(channelID)
		}
		directory[slot] = dirEntry{channel: channel, key: key, offset: offset}
	}
	for slot, entry := range directory {
		end := len(bytes)
		for _, candidate := range directory {
			if candidate.offset > entry.offset && candidate.offset < end {
				end = candidate.offset
			}
		}
		f.tracks = append(f.tracks, Track{
			Index: slot, Offset: entry.offset, HasData: true,
			DataFrom: entry.offset, DataTo: end,
			Channel: entry.channel, Key: entry.key,
		})
	}
	if directory[0].offset != titleDataEnd {
		return fmt.Errorf("uk2: MMD first track starts at %#x, after title terminator %#x", directory[0].offset, titleDataEnd)
	}
	return nil
}

func (f *File) parseMmm() error {
	bytes := f.bytes
	if len(bytes) < mmmTrackTable {
		return fmt.Errorf("uk2: MMM resource is %d bytes, shorter than its %d-entry offset table", len(bytes), mmmTrackCount)
	}
	offsets := make([]int, mmmTrackCount)
	for i := range offsets {
		offsets[i] = int(binary.BigEndian.Uint16(bytes[i*2:]))
	}
	for index, offset := range offsets {
		// 表内的值是空通道标记而不是字节偏移；真实数据从 26 字节目录之后开始。
		if offset < mmmTrackTable || offset >= len(bytes) {
			f.tracks = append(f.tracks, Track{Index: index, HasData: false})
			continue
		}
		end := len(bytes)
		for _, candidate := range offsets {
			if candidate > offset && candidate < len(bytes) && candidate < end {
				end = candidate
			}
		}
		f.tracks = append(f.tracks, Track{
			Index: index, Offset: offset, HasData: true, DataFrom: offset, DataTo: end,
		})
	}
	return nil
}

// MapVirtualExtension 把引擎的虚拟扩展名还原成真实扩展名：
// ".mes1" -> ".mes"、".pdt1" -> ".pdt"、".map1" -> ".map"。
// 只有以 '1' 结尾且长度大于 1 的扩展名会被映射。
func MapVirtualExtension(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return name
	}
	extension := name[dot+1:]
	if len(extension) > 1 && extension[len(extension)-1] == '1' {
		return name[:dot+1] + extension[:len(extension)-1]
	}
	return name
}
