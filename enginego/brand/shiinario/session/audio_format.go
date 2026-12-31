package session

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// prepareAudio unwraps ShiinaRio formats before handing the asset to Flutter.
// Standard WAVE and Vorbis are decoded and played by the Flutter audio backend.
func prepareAudio(data []byte) ([]byte, error) {
	if len(data) < 3 {
		return data, nil
	}
	switch string(data[:3]) {
	case "OGV":
		if len(data) >= 20 && bytes.Equal(data[12:16], []byte("fmt ")) {
			pos := 20 + int64(binary.LittleEndian.Uint32(data[16:20]))
			if pos+12 <= int64(len(data)) && string(data[pos:pos+4]) == "data" &&
				string(data[pos+8:pos+12]) == "OggS" {
				// The chunk's size is for decoded PCM, not the Vorbis payload.
				return data[pos+8:], nil
			}
		}
		return nil, errors.New("invalid ShiinaRio OGV container")
	case "PAD":
		return decodePAD(data)
	default:
		return data, nil
	}
}

// decodePAD ports OpenShiina's AudioDecoder.UnpackPad. The predictor state
// crosses block boundaries, and the right channel's upper nibble is unsigned.
func decodePAD(data []byte) ([]byte, error) {
	const headerSize = 44
	if len(data) < headerSize {
		return nil, errors.New("truncated ShiinaRio PAD header")
	}
	size := int(binary.LittleEndian.Uint32(data[40:44]))
	channels := int(binary.LittleEndian.Uint16(data[22:24]))
	if size < 0 || size > 128<<20 || size%2 != 0 || channels < 1 || channels > 2 {
		return nil, errors.New("invalid ShiinaRio PAD geometry")
	}
	wave := make([]byte, headerSize+size)
	copy(wave[:headerSize], data[:headerSize])
	copy(wave, "RIFF")
	binary.LittleEndian.PutUint32(wave[4:8], uint32(size+36))

	input := data[headerSize:]
	out := wave[headerSize:]
	var values [69]float64
	copy(values[4:12], []float64{0.9375, 0, 1.796875, -0.8125, 1.53125, -0.859375, 1.90625, -0.9375})
	var leftPrevious, rightLast, rightPrevious float64
	read, written := 0, 0
	for read+1 < len(input) && input[read] != 0xFF && written < len(out) {
		left := input[read+1]
		read += 2
		var right byte
		if channels == 2 {
			if read+1 >= len(input) {
				break
			}
			right = input[read+1]
			read += 2
		}
		leftPredictor, leftShift := int(left>>4)*2+2, left&15
		rightPredictor, rightShift := int(right>>4)*2+2, right&15
		for i := 13; i < 41 && read < len(input); i += 2 {
			value := input[read]
			read++
			values[i] = float64(int16(value&15) << 12 >> leftShift)
			values[i+1] = float64(int16(value&0xF0) << 8 >> leftShift)
		}
		if channels == 2 {
			for i := 41; i < 69 && read < len(input); i += 2 {
				value := input[read]
				read++
				values[i] = float64(int16(value&15) << 12 >> rightShift)
				values[i+1] = float64(int(value&0xF0) << 8 >> rightShift)
			}
		}
		for i := 13; i < 41 && written+2 <= len(out); i++ {
			correction := leftPrevious * values[leftPredictor+1]
			leftPrevious = values[0]
			values[i] += correction + leftPrevious*values[leftPredictor]
			values[0] = values[i]
			binary.LittleEndian.PutUint16(out[written:], uint16(int64(values[i]+0.5)))
			written += 2
			if channels == 2 && written+2 <= len(out) {
				j := i + 28
				values[j] += rightPrevious*values[rightPredictor+1] + rightLast*values[rightPredictor]
				rightPrevious, rightLast = rightLast, values[j]
				binary.LittleEndian.PutUint16(out[written:], uint16(int64(values[j]+0.5)))
				written += 2
			}
		}
	}
	return wave, nil
}
