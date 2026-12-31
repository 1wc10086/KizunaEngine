package format

import (
	"errors"
	"math"
)

// Scenario compression: an LZ77 variant whose stream is XORed with a fixed
// 256-byte mask, plus the "second-level" XOR that newer compilers (versions
// 110002 and 1110002) apply to a region of the decompressed bytecode with a
// per-title 16-byte key.
//
// Known keys are listed by #REGNAME. For titles that are not in the list,
// DeriveXor2Key recovers the key statistically from the scenarios
// themselves.

// xorMask is the fixed first-level mask (the same table the original
// executable uses; it is itself a fragment of x86 machine code).
var xorMask = [256]byte{
	0x8b, 0xe5, 0x5d, 0xc3, 0xa1, 0xe0, 0x30, 0x44, 0x00, 0x85, 0xc0, 0x74, 0x09, 0x5f, 0x5e, 0x33,
	0xc0, 0x5b, 0x8b, 0xe5, 0x5d, 0xc3, 0x8b, 0x45, 0x0c, 0x85, 0xc0, 0x75, 0x14, 0x8b, 0x55, 0xec,
	0x83, 0xc2, 0x20, 0x52, 0x6a, 0x00, 0xe8, 0xf5, 0x28, 0x01, 0x00, 0x83, 0xc4, 0x08, 0x89, 0x45,
	0x0c, 0x8b, 0x45, 0xe4, 0x6a, 0x00, 0x6a, 0x00, 0x50, 0x53, 0xff, 0x15, 0x34, 0xb1, 0x43, 0x00,
	0x8b, 0x45, 0x10, 0x85, 0xc0, 0x74, 0x05, 0x8b, 0x4d, 0xec, 0x89, 0x08, 0x8a, 0x45, 0xf0, 0x84,
	0xc0, 0x75, 0x78, 0xa1, 0xe0, 0x30, 0x44, 0x00, 0x8b, 0x7d, 0xe8, 0x8b, 0x75, 0x0c, 0x85, 0xc0,
	0x75, 0x44, 0x8b, 0x1d, 0xd0, 0xb0, 0x43, 0x00, 0x85, 0xff, 0x76, 0x37, 0x81, 0xff, 0x00, 0x00,
	0x04, 0x00, 0x6a, 0x00, 0x76, 0x43, 0x8b, 0x45, 0xf8, 0x8d, 0x55, 0xfc, 0x52, 0x68, 0x00, 0x00,
	0x04, 0x00, 0x56, 0x50, 0xff, 0x15, 0x2c, 0xb1, 0x43, 0x00, 0x6a, 0x05, 0xff, 0xd3, 0xa1, 0xe0,
	0x30, 0x44, 0x00, 0x81, 0xef, 0x00, 0x00, 0x04, 0x00, 0x81, 0xc6, 0x00, 0x00, 0x04, 0x00, 0x85,
	0xc0, 0x74, 0xc5, 0x8b, 0x5d, 0xf8, 0x53, 0xe8, 0xf4, 0xfb, 0xff, 0xff, 0x8b, 0x45, 0x0c, 0x83,
	0xc4, 0x04, 0x5f, 0x5e, 0x5b, 0x8b, 0xe5, 0x5d, 0xc3, 0x8b, 0x55, 0xf8, 0x8d, 0x4d, 0xfc, 0x51,
	0x57, 0x56, 0x52, 0xff, 0x15, 0x2c, 0xb1, 0x43, 0x00, 0xeb, 0xd8, 0x8b, 0x45, 0xe8, 0x83, 0xc0,
	0x20, 0x50, 0x6a, 0x00, 0xe8, 0x47, 0x28, 0x01, 0x00, 0x8b, 0x7d, 0xe8, 0x89, 0x45, 0xf4, 0x8b,
	0xf0, 0xa1, 0xe0, 0x30, 0x44, 0x00, 0x83, 0xc4, 0x08, 0x85, 0xc0, 0x75, 0x56, 0x8b, 0x1d, 0xd0,
	0xb0, 0x43, 0x00, 0x85, 0xff, 0x76, 0x49, 0x81, 0xff, 0x00, 0x00, 0x04, 0x00, 0x6a, 0x00, 0x76,
}

// XorSegment is one XOR key segment: Length bytes from Offset of the
// decompressed bytecode are XORed with Key repeated.
type XorSegment struct {
	Key    [16]byte
	Offset int
	Length int
}

// Xor2Key is a title's complete second-level key (one or more segments).
type Xor2Key struct {
	Segments []XorSegment
}

// SingleXor2Key builds the common one-segment key.
func SingleXor2Key(key [16]byte) Xor2Key {
	return Xor2Key{Segments: []XorSegment{{Key: key, Offset: 256, Length: 257}}}
}

// Apply XORs the key over data in place. Positions past the data are
// ignored: short scenarios are legal.
func (k Xor2Key) Apply(data []byte) {
	for _, segment := range k.Segments {
		for i := 0; i < segment.Length; i++ {
			at := segment.Offset + i
			if at >= 0 && at < len(data) {
				data[at] ^= segment.Key[i%16]
			}
		}
	}
}

// KnownXor2Key returns the second-level key of titles known to use one,
// selected by #REGNAME (decoded as Shift-JIS).
func KnownXor2Key(regname string) (Xor2Key, bool) {
	switch regname {
	case `KEY\CLANNAD_FV`:
		return SingleXor2Key([16]byte{
			0xaf, 0x2f, 0xfb, 0x6b, 0xaf, 0x30, 0x77, 0x17, 0x87, 0x48, 0xfe, 0x2c, 0x68, 0x1a,
			0xb9, 0xf0,
		}), true
	case `KEY\リトルバスターズ！`:
		return SingleXor2Key([16]byte{
			0xa8, 0x28, 0xfd, 0x66, 0xa0, 0x23, 0x77, 0x69, 0xf9, 0x45, 0xf8, 0x2c, 0x7c, 0x00,
			0xad, 0xf4,
		}), true
	case `KEY\リトルバスターズ！ＥＸ`:
		return Xor2Key{Segments: []XorSegment{
			{
				Key: [16]byte{
					0xa8, 0x28, 0xfd, 0x71, 0xb4, 0x23, 0x64, 0x15, 0x96, 0x48, 0x8a, 0x43,
					0x62, 0x0e, 0xad, 0xf0,
				},
				Offset: 256,
				Length: 128,
			},
			{
				Key: [16]byte{
					0xde, 0xd9, 0x4a, 0x18, 0xaf, 0x23, 0x1d, 0x9a, 0xac, 0x23, 0x25, 0x48,
					0xd8, 0xd4, 0x8f, 0xa7,
				},
				Offset: 384,
				Length: 128,
			},
			{
				Key: [16]byte{
					0xde, 0xf1, 0xb7, 0x69, 0x1b, 0x00, 0x79, 0x8f, 0x3a, 0x6b, 0xaf, 0x0b,
					0xba, 0xda, 0x22, 0x57,
				},
				Offset: 512,
				Length: 16,
			},
			{
				Key: [16]byte{
					0x76, 0xf1, 0xb7, 0x69, 0x1b, 0x00, 0x79, 0x8f, 0x3a, 0x6b, 0xaf, 0x0b,
					0xba, 0xda, 0x22, 0x57,
				},
				Offset: 528,
				Length: 113,
			},
		}}, true
	case `StudioMebius\SNOWSE`:
		return SingleXor2Key([16]byte{
			0xe4, 0xab, 0xa2, 0xc9, 0xec, 0x39, 0x36, 0x62, 0xc9, 0x03, 0xba, 0x6d, 0x2e, 0x9c,
			0xf2, 0x64,
		}), true
	case `KEY\クドわふたー`:
		return SingleXor2Key([16]byte{
			0x67, 0x1c, 0x21, 0xbe, 0x6f, 0xef, 0xb5, 0x16, 0x4a, 0x82, 0x39, 0x2b, 0xad, 0x3a,
			0x71, 0x3f,
		}), true
	case `KEY\クドわふたー【全年齢対象版】`:
		return SingleXor2Key([16]byte{
			0xaf, 0x3f, 0xe6, 0x63, 0xad, 0x3a, 0x69, 0x18, 0x85, 0x45, 0xe5, 0x40, 0x1e, 0x7e,
			0xb9, 0xe0,
		}), true
	default:
		return Xor2Key{}, false
	}
}

// Decompress expands a scenario code block: src starts with the 8-byte
// block header (packed and unpacked size), unpackedLen comes from the
// scenario header.
//
// The bit stream is a flag byte followed by eight items; a set bit is a
// literal byte, a clear bit is a back reference (u16: distance<<4 | length-2).
// Copies may overlap their own output, so they are byte-by-byte.
func Decompress(src []byte, unpackedLen int) ([]byte, error) {
	out := make([]byte, 0, unpackedLen)
	at := 8
	mask := uint8(8)
	next := func() (byte, bool) {
		if at >= len(src) {
			return 0, false
		}
		byteValue := src[at] ^ xorMask[mask]
		at++
		mask++
		return byteValue, true
	}
	flag, ok := next()
	if !ok {
		return nil, errors.New("format: empty compressed block")
	}
	bit := uint32(1)
	for at < len(src) && len(out) < unpackedLen {
		if bit == 256 {
			bit = 1
			flag, ok = next()
			if !ok {
				break
			}
		}
		if uint32(flag)&bit != 0 {
			byteValue, ok := next()
			if !ok {
				break
			}
			out = append(out, byteValue)
		} else {
			low, okLow := next()
			high, okHigh := next()
			if !okLow || !okHigh {
				break
			}
			count := int(low) | int(high)<<8
			distance := count >> 4
			length := (count & 0x0f) + 2
			if distance == 0 || distance > len(out) {
				return nil, errors.New("format: corrupt compressed data")
			}
			start := len(out) - distance
			for i := 0; i < length; i++ {
				if len(out) >= unpackedLen {
					break
				}
				out = append(out, out[start+i])
			}
		}
		bit <<= 1
	}
	return out, nil
}

// CompressLiteral encodes data as literal-only LZ, so Decompress restores
// it. Used by tests and the scenario writer, not size-optimal.
func CompressLiteral(data []byte) []byte {
	raw := make([]byte, 8, 8+len(data)+len(data)/8+1)
	for start := 0; start < len(data); start += 8 {
		chunk := data[start:min(start+8, len(data))]
		var flag byte
		if len(chunk) == 8 {
			flag = 0xff
		} else {
			flag = byte((1 << len(chunk)) - 1)
		}
		raw = append(raw, flag)
		raw = append(raw, chunk...)
	}
	packed := uint32(len(raw))
	raw[0] = byte(packed)
	raw[1] = byte(packed >> 8)
	raw[2] = byte(packed >> 16)
	raw[3] = byte(packed >> 24)
	raw[4] = byte(len(data))
	raw[5] = byte(len(data) >> 8)
	raw[6] = byte(len(data) >> 16)
	raw[7] = byte(len(data) >> 24)
	for i := 8; i < len(raw); i++ {
		raw[i] ^= xorMask[i%256]
	}
	return raw
}

// DeriveXor2Key recovers an unknown second-level key from the
// first-level-decompressed code of many scenarios.
//
// The key covers a fixed range of every scenario (starting at byte 256), so
// each byte position is XORed with the same value in every file. The part of
// each file past that range is plain bytecode whose byte distribution is
// very uneven ('$', '#', 0xff, 0, text lead bytes). For every position the
// XOR value that makes the samples of all files look most like that
// distribution is chosen; positions whose best value is 0 are unencrypted.
// It returns false when too few scenarios are long enough for a reliable
// estimate.
func DeriveXor2Key(codes [][]byte) (Xor2Key, bool) {
	const start, end = 256, 1024
	counts := [256]float64{}
	for i := range counts {
		counts[i] = 1.0
	}
	for _, code := range codes {
		for position := end; position < len(code); position++ {
			counts[code[position]]++
		}
	}
	total := 0.0
	for _, count := range counts {
		total += count
	}
	if total < 10_000 {
		return Xor2Key{}, false
	}
	var logP [256]float64
	for i, count := range counts {
		logP[i] = math.Log(count / total)
	}
	xor := make([]byte, end-start)
	any := false
	for position := start; position < end; position++ {
		samples := make([]byte, 0, len(codes))
		for _, code := range codes {
			if position < len(code) {
				samples = append(samples, code[position])
			}
		}
		if len(samples) < 16 {
			break
		}
		score := func(x byte) float64 {
			sum := 0.0
			for _, sample := range samples {
				sum += logP[sample^x]
			}
			return sum
		}
		best, bestScore := byte(0), score(0)
		for x := 1; x <= 255; x++ {
			if candidate := score(byte(x)); candidate > bestScore {
				best, bestScore = byte(x), candidate
			}
		}
		// Prefer "not encrypted" unless another value is clearly better.
		if best != 0 && bestScore-score(0) > float64(len(samples))*0.5 {
			xor[position-start] = best
			any = true
		}
	}
	if !any {
		return Xor2Key{}, false
	}
	// Smooth with the key's 16-byte period: an isolated disagreement with
	// both neighbours one period away is almost certainly noise.
	for i := 16; i < len(xor)-16; i++ {
		if xor[i-16] == xor[i+16] && xor[i] != xor[i-16] {
			xor[i] = xor[i-16]
		}
	}
	// Pack runs of 16-periodic bytes into segments.
	var segments []XorSegment
	for i := 0; i < len(xor); {
		if xor[i] == 0 && (i+16 >= len(xor) || xor[i+16] == 0) {
			i++
			continue
		}
		segmentStart := i
		var key [16]byte
		for k := range key {
			if segmentStart+k < len(xor) {
				key[k] = xor[segmentStart+k]
			}
		}
		position := segmentStart
		for position < len(xor) && xor[position] == key[(position-segmentStart)%16] {
			position++
		}
		// Trailing positions that are plain zero bytes of the key are
		// indistinguishable from unencrypted ones; that is harmless.
		segments = append(segments, XorSegment{Key: key, Offset: start + segmentStart, Length: position - segmentStart})
		if position <= segmentStart {
			position = segmentStart + 1
		}
		i = position
	}
	return Xor2Key{Segments: segments}, true
}
