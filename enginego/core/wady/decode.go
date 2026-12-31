// WADY audio decoding.
//
// Port of GARbro's ArcFormats/Marble/AudioWADY.cs:
//
//	Copyright (C) 2015 by morkt, MIT license (see NOTICE in this directory).
//
// Header (offsets confirmed against WadyInput):
//
//	0  "WADY"
//	5  multiplier byte (delta scale)
//	12 int32 source size (byte-coded branch when this equals payload length)
//	32 WAVEFORMATEX: 0x20 tag, 0x22 channels, 0x24 rate, 0x28 avg bytes,
//	    0x2c block align, 0x2e bits
//	48 sample payload
package wady

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Decode returns 16-bit PCM RIFF/WAVE bytes for a WADY payload.
func Decode(data []byte) ([]byte, error) {
	if len(data) < 0x30 || string(data[:4]) != "WADY" {
		return nil, errors.New("wady: not a WADY stream")
	}
	mul := data[5]
	srcSize := int(int32(binary.LittleEndian.Uint32(data[12:16])))
	off := 0x20
	formatTag := binary.LittleEndian.Uint16(data[off : off+2])
	channels := int(binary.LittleEndian.Uint16(data[off+2 : off+4]))
	rate := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
	_ = binary.LittleEndian.Uint32(data[off+8 : off+12])
	_ = binary.LittleEndian.Uint16(data[off+12 : off+14])
	bits := int(binary.LittleEndian.Uint16(data[off+14 : off+16]))
	if channels <= 0 || channels > 2 || rate <= 0 || rate > 384000 || bits != 16 || formatTag != 1 {
		return nil, fmt.Errorf("wady: unsupported WADY format tag=%d ch=%d rate=%d bits=%d", formatTag, channels, rate, bits)
	}
	payload := data[off+16:]
	var samples []int16
	var err error
	if len(payload) == srcSize {
		samples, err = decodeWADYBytes(payload, channels, mul)
	} else {
		samples, err = decodeWADYBlocks(payload, channels)
	}
	if err != nil {
		return nil, err
	}
	return encodePCM16(channels, rate, samples), nil
}

// decodeWADYBytes is the reference Decode branch: one control byte per
// sample, high bit = absolute start (v<<9), otherwise a delta from
// SampleTable scaled by the header multiplier. Stereo consumes two bytes per
// iteration and increments i an extra time.
func decodeWADYBytes(payload []byte, channels int, mul byte) ([]int16, error) {
	var left, right uint16
	samples := make([]int16, 0, len(payload))
	for i := 0; i < len(payload); i++ {
		v := payload[i]
		if v&0x80 != 0 {
			left = uint16(v) << 9
		} else {
			left += uint16(mul) * sampleTable[v]
		}
		samples = append(samples, int16(left))
		if channels != 1 {
			if i+1 >= len(payload) {
				return nil, errors.New("wady: odd stereo WADY payload")
			}
			i++
			v = payload[i]
			if v&0x80 != 0 {
				right = uint16(v) << 9
			} else {
				right += uint16(mul) * sampleTable[v]
			}
			samples = append(samples, int16(right))
		}
	}
	return samples, nil
}

// decodeWADYBlocks is the reference Decode2 branch. The payload begins with
// an int32 block size; for stereo, plane 2 starts at 0x38 (relative to the
// block start) and both planes interleave at a stride of 2 bytes.
func decodeWADYBlocks(payload []byte, channels int) ([]int16, error) {
	if channels != 1 {
		if len(payload) < 4 {
			return nil, errors.New("wady: truncated WADY channel table")
		}
		channelSize := int(int32(binary.LittleEndian.Uint32(payload[0:4])))
		// Decode3 reads the first plane right after the size word (file
		// offset 0x34) and the second plane at absolute 0x38+channel_size,
		// which is payload index 8+channel_size.
		plane2 := 8 + channelSize
		if channelSize <= 0 || plane2 > len(payload) {
			return nil, fmt.Errorf("wady: invalid WADY channel size %d", channelSize)
		}
		left, err := decodeWADYPlane(payload[4:plane2])
		if err != nil {
			return nil, err
		}
		right, err := decodeWADYPlane(payload[plane2:])
		if err != nil {
			return nil, err
		}
		n := min(len(left), len(right))
		out := make([]int16, 0, n*2)
		for i := 0; i < n; i++ {
			out = append(out, left[i], right[i])
		}
		return out, nil
	}
	return decodeWADYPlane(payload)
}

// decodeWADYPlane is the reference Decode3: int32 unpacked size, int32 count,
// int16 seed sample, then the coded samples.
func decodeWADYPlane(data []byte) ([]int16, error) {
	if len(data) < 10 {
		return nil, errors.New("wady: truncated WADY plane header")
	}
	_ = binary.LittleEndian.Uint32(data[0:4]) // unpacked size (unused by Decode3)
	count := int(int32(binary.LittleEndian.Uint32(data[4:8])))
	if count < 0 || count > 1<<24 || count > len(data)-10 {
		return nil, fmt.Errorf("wady: invalid WADY sample count %d", count)
	}
	sample := int16(binary.LittleEndian.Uint16(data[8:10]))
	body := data[10:]
	out := make([]int16, 0, count+1)
	out = append(out, sample)
	pos := 0
	for i := 0; i < count; i++ {
		if count-300 == i {
			sample = 0
		}
		if pos >= len(body) {
			return nil, errors.New("wady: WADY sample stream truncated")
		}
		v := int(body[pos])
		pos++
		if v&1 != 0 {
			v14 := (v >> 1) & 0x7F
			if v14&0x40 != 0 {
				sample = int16(uint16(v14) << 10)
			} else {
				sample += int16(sampleTable2[v14])
			}
			out = append(out, sample)
			continue
		}
		if pos >= len(body) {
			return nil, errors.New("wady: WADY sample stream truncated")
		}
		v |= int(body[pos]) << 8
		pos++
		repeat := sizeTable[(v>>1)&7]
		if len(out) > (1<<25)-repeat {
			return nil, errors.New("wady: decoded sample limit exceeded")
		}
		end := int16(uint16(v & 0xFFF0))
		inc := float64(int(end)-int(sample)) / float64(repeat)
		cur := float64(sample)
		for j := 0; j < repeat; j++ {
			cur += inc
			out = append(out, int16(cur))
		}
		sample = end
	}
	return out, nil
}

var sizeTable = [8]int{3, 4, 5, 6, 8, 0x10, 0x20, 0x100}

var sampleTable = [128]uint16{
	0x0000, 0x0002, 0x0004, 0x0006, 0x0008, 0x000A, 0x000C, 0x000F,
	0x0012, 0x0015, 0x0018, 0x001C, 0x0020, 0x0024, 0x0028, 0x002C,
	0x0031, 0x0036, 0x003B, 0x0040, 0x0046, 0x004C, 0x0052, 0x0058,
	0x005F, 0x0066, 0x006D, 0x0074, 0x007C, 0x0084, 0x008C, 0x0094,
	0x00A0, 0x00AA, 0x00B4, 0x00BE, 0x00C8, 0x00D2, 0x00DC, 0x00E6,
	0x00F0, 0x00FF, 0x010E, 0x011D, 0x012C, 0x0140, 0x0154, 0x0168,
	0x017C, 0x0190, 0x01A9, 0x01C2, 0x01DB, 0x01F4, 0x020D, 0x0226,
	0x0244, 0x0262, 0x028A, 0x02BC, 0x02EE, 0x0320, 0x0384, 0x03E8,
	0x0000, 0xFFFE, 0xFFFC, 0xFFFA, 0xFFF8, 0xFFF6, 0xFFF4, 0xFFF1,
	0xFFEE, 0xFFEB, 0xFFE8, 0xFFE4, 0xFFE0, 0xFFDC, 0xFFD8, 0xFFD4,
	0xFFCF, 0xFFCA, 0xFFC5, 0xFFC0, 0xFFBA, 0xFFB4, 0xFFAE, 0xFFA8,
	0xFFA1, 0xFF9A, 0xFF93, 0xFF8C, 0xFF84, 0xFF7C, 0xFF74, 0xFF6C,
	0xFF60, 0xFF56, 0xFF4C, 0xFF42, 0xFF38, 0xFF2E, 0xFF24, 0xFF1A,
	0xFF10, 0xFF01, 0xFEF2, 0xFEE3, 0xFED4, 0xFEC0, 0xFEAC, 0xFE98,
	0xFE84, 0xFE70, 0xFE57, 0xFE3E, 0xFE25, 0xFE0C, 0xFDF3, 0xFDDA,
	0xFDBC, 0xFD9E, 0xFD76, 0xFD44, 0xFD12, 0xFCE0, 0xFC7C, 0xFC18,
}

var sampleTable2 = [64]uint16{
	0x0000, 0x0004, 0x0008, 0x000C, 0x0013, 0x0018, 0x001E, 0x0026,
	0x002F, 0x003B, 0x004A, 0x005C, 0x0073, 0x0090, 0x00B4, 0x00E1,
	0x0119, 0x0160, 0x01B8, 0x0226, 0x02AF, 0x035B, 0x0431, 0x053E,
	0x068E, 0x0831, 0x0A3D, 0x0CCD, 0x1000, 0x1400, 0x1900, 0x1F40,
	0x0000, 0xFFFC, 0xFFF8, 0xFFF4, 0xFFED, 0xFFE8, 0xFFE2, 0xFFDA,
	0xFFD1, 0xFFC5, 0xFFB6, 0xFFA4, 0xFF8D, 0xFF70, 0xFF4C, 0xFF1F,
	0xFEE7, 0xFEA0, 0xFE48, 0xFDDA, 0xFD51, 0xFCA5, 0xFBCF, 0xFAC2,
	0xF972, 0xF7CF, 0xF5C3, 0xF333, 0xF000, 0xEC00, 0xE700, 0xE0C0,
}

// encodePCM16 writes a canonical 44-byte RIFF/WAVE header followed by the
// interleaved samples. The host audio path accepts RIFF only.
func encodePCM16(channels, rate int, samples []int16) []byte {
	dataSize := len(samples) * 2
	out := make([]byte, 44+dataSize)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+dataSize))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(out[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(out[32:34], uint16(channels*2))
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(dataSize))
	for i, v := range samples {
		binary.LittleEndian.PutUint16(out[44+i*2:], uint16(v))
	}
	return out
}
