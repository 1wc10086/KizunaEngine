package mediaops

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/shiinario/vm"
)

func errOperand(op uint16, index int) error {
	return fmt.Errorf("mediaops: opcode %04X lacks operand %d", op, index)
}

func u32(data []byte, at int) uint32 {
	return binary.LittleEndian.Uint32(data[at:])
}

func u64(data []byte, at int) uint64 {
	return binary.LittleEndian.Uint64(data[at:])
}

func hasASCII(data []byte, at int, text string) bool {
	return at >= 0 && at+len(text) <= len(data) && string(data[at:at+len(text)]) == text
}

// isSoundWave follows ScnVm::SoundToWave: only the formats the platform can
// decode are accepted, and an Ogg stream must carry a plausible Vorbis
// identification header near its start. No PCM is inspected or decoded.
func isSoundWave(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	magic := u32(data, 0)
	if magic == 0x46464952 && u32(data, 8) == 0x45564157 { // RIFF....WAVE
		return true
	}
	if (magic&0xFFFFFF) == 0x444150 && len(data) >= 0x2c { // PAD
		return true
	}
	if (magic&0xFFFFFF) == 0x56474F && len(data) >= 24 { // OGV
		return true
	}
	return magic == 0x5367674F && oggVorbisHeader(data)
}

func oggVorbisHeader(data []byte) bool {
	limit := len(data)
	if limit > 4096 {
		limit = 4096
	}
	at := bytes.Index(data[:limit], []byte{1, 'v', 'o', 'r', 'b', 'i', 's'})
	return at >= 0 && at+16 <= len(data) && data[at+11] > 0 && u32(data, at+12) > 0
}

// isMusicFile is ScnVm.Music.cpp's IsMusicFile: any of the four container
// kinds is accepted, because the host decodes them.
func isMusicFile(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	magic := u32(data, 0)
	return magic == 0x46464952 || magic == 0x5367674F ||
		(magic&0xFFFFFF) == 0x444150 || (magic&0xFFFFFF) == 0x56474F
}

// musicSampleRate follows MusicSampleRate: a RIFF "fmt " chunk, an Ogg Vorbis
// identification header, and 44100 for OGV/PAD or anything unrecognised.
func musicSampleRate(data []byte) int {
	if len(data) < 12 {
		return 44100
	}
	magic := u32(data, 0)
	if magic == 0x46464952 {
		for p := 12; p+16 <= len(data); {
			size := int64(u32(data, p+4))
			if hasASCII(data, p, "fmt ") {
				return int(u32(data, p+12))
			}
			step := int64(8) + size + (size & 1)
			if step <= 8 || step > int64(len(data)-p) {
				break
			}
			p += int(step)
		}
		return 44100
	}
	if magic == 0x5367674F {
		limit := len(data)
		if limit > 4096 {
			limit = 4096
		}
		at := bytes.Index(data[:limit], []byte{1, 'v', 'o', 'r', 'b', 'i', 's'})
		if at >= 0 && at+16 <= len(data) {
			return int(u32(data, at+12))
		}
	}
	return 44100
}

// musicLengthMs follows MusicLengthMs: an OGV's PCM byte count, or an Ogg
// stream's last-page granule position; uncompressed streams have no reading.
func musicLengthMs(data []byte) int {
	if len(data) < 12 {
		return 0
	}
	magic := u32(data, 0)
	if (magic&0xFFFFFF) == 0x56474F && len(data) >= 44 && hasASCII(data, 12, "fmt ") {
		perSecond := int64(u32(data, 28))
		count := int64(u32(data, 40))
		if perSecond > 0 {
			return clampInt32(count * 1000 / perSecond)
		}
		return 0
	}
	if magic != 0x5367674F {
		return 0
	}
	rate := musicSampleRate(data)
	if rate <= 0 {
		return 0
	}
	at := bytes.LastIndex(data, []byte("OggS"))
	if at < 0 || at+14 > len(data) {
		return 0
	}
	samples := u64(data, at+6)
	if samples == 0 {
		return 0
	}
	if samples > uint64(^uint64(0))/1000 {
		return 1<<31 - 1
	}
	return clampInt32(int64(samples * 1000 / uint64(rate)))
}

func clampInt32(value int64) int {
	if value > 1<<31-1 {
		return 1<<31 - 1
	}
	if value < -1<<31 {
		return -1 << 31
	}
	return int(value)
}

// memoryAssetName gives script-memory media a stable virtual name. The session
// materialises names through its archive-independent media cache and needs a
// non-empty lookup key; the extension also keeps the cache file recognisable.
func memoryAssetName(kind string, handle int, data []byte) string {
	ext := ".bin"
	switch {
	case len(data) >= 12 && u32(data, 0) == 0x46464952:
		ext = ".wav"
	case len(data) >= 4 && (u32(data, 0)&0xFFFFFF) == 0x56474F:
		ext = ".ogv"
	case len(data) >= 4 && (u32(data, 0)&0xFFFFFF) == 0x444150:
		ext = ".pad"
	case len(data) >= 4 && u32(data, 0) == 0x5367674F:
		ext = ".ogg"
	case len(data) >= 16 && bytes.Equal(data[:16], []byte{
		0x30, 0x26, 0xb2, 0x75, 0x8e, 0x66, 0xcf, 0x11,
		0xa6, 0xd9, 0x00, 0xaa, 0x00, 0x62, 0xce, 0x6c,
	}):
		ext = ".asf"
	case len(data) >= 4 && data[0] == 0 && data[1] == 0 && data[2] == 1 &&
		(data[3] == 0xba || data[3] == 0xb3):
		ext = ".mpg"
	}
	return fmt.Sprintf("memory/%s-%d%s", kind, handle, ext)
}

// A file loaded by the VM carries its real encoded length. A file copied by
// a script may only have its container header available.
func (o *State) loadedSize(address uint32) int32 {
	size := o.m.LoadedFileSize(address)
	if size == 0 {
		size = o.musicLengthInMemory(address)
	}
	if size < 0 || size > maxMemory {
		return 0
	}
	return int32(size)
}

// musicLengthInMemory follows ScnVm::MusicLength: a RIFF size, an OGV size, or
// the Ogg pages up to the page that ends the stream.
func (o *State) musicLengthInMemory(address uint32) int {
	magic, err := o.m.ReadU32(address)
	if err != nil {
		return 0
	}
	switch {
	case magic == 0x46464952:
		value, err := o.m.ReadU32(vm.Add32(address, 4))
		if err != nil {
			return 0
		}
		return int(value) + 8
	case (magic&0xFFFFFF) == 0x56474F:
		value, err := o.m.ReadU32(vm.Add32(address, 8))
		if err != nil {
			return 0
		}
		return int(value) + 52
	case magic == 0x5367674F:
		return o.oggLength(address)
	default:
		return 0
	}
}

// oggLength is ScnVm::OggLength: pages up to the one whose header type has bit
// 2 (end of stream), capped at 64 MiB.
func (o *State) oggLength(address uint32) int {
	at := address
	offset := uint32(0)
	for offset < 0x4000000 {
		magic, err := o.m.ReadU32(at)
		if err != nil || magic != 0x5367674F {
			break
		}
		typeByte, err := o.m.ReadByte(vm.Add32(at, 5))
		if err != nil {
			break
		}
		segments, err := o.m.ReadByte(vm.Add32(at, 26))
		if err != nil {
			break
		}
		size := 27 + int(segments)
		for k := 0; k < int(segments); k++ {
			value, err := o.m.ReadByte(vm.Add32(at, uint32(27+k)))
			if err != nil {
				break
			}
			size += int(value)
		}
		at = vm.Add32(at, uint32(size))
		offset = vm.Add32(offset, uint32(size))
		if typeByte&4 != 0 {
			break
		}
	}
	return int(offset)
}

// memorySoundLength is ScnVm.Sound.cpp's 06B1 length: an Ogg stream from its
// pages, otherwise the last loaded file size, at least twelve bytes.
func (o *State) memorySoundLength(address uint32) int32 {
	if magic, err := o.m.ReadU32(address); err == nil && magic == 0x5367674F {
		length := o.oggLength(address)
		if length < 12 {
			length = 12
		}
		if length > maxMemory {
			length = maxMemory
		}
		return int32(length)
	}
	size := int(o.m.EngineGlobal(0x4C4514))
	if size < 12 {
		size = 12
	}
	if size > maxMemory {
		size = maxMemory
	}
	return int32(size)
}
