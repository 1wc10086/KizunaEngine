package archive

import "math"

// Binary and numeric helpers shared by the OpenShiina port.
//
// Every read from archive-controlled data goes through a checked helper. The
// Go slices used here are passed with an explicit start index, exactly like the
// C++ Bytes& helpers; an index outside the input is ErrCorrupt rather than a
// panic. Integer conversions from floating point are saturating, matching
// .NET 9+ and OpenShiina's SaturateTo* helpers: NaN becomes 0 and values outside
// the destination range clamp instead of wrapping.

const (
	// No archive may ask for a single entry or unpacked stream larger than this.
	// Real ShiinaRio assets are far below it (the largest movies are ~200 MB), so
	// the cap only rejects forged headers before an attacker-sized allocation.
	maxEntrySize = 1 << 30
	// The index buffers are bounded independently: (nameSize+24)*maxEntries.
	maxIndexBuffer = 64 << 20
)

func leU16(b []byte, i int) (uint16, error) {
	if i < 0 || i+2 > len(b) {
		return 0, ErrCorrupt
	}
	return uint16(b[i]) | uint16(b[i+1])<<8, nil
}

func leU32(b []byte, i int) (uint32, error) {
	if i < 0 || i+4 > len(b) {
		return 0, ErrCorrupt
	}
	return uint32(b[i]) | uint32(b[i+1])<<8 | uint32(b[i+2])<<16 | uint32(b[i+3])<<24, nil
}

func leU64(b []byte, i int) (uint64, error) {
	if i < 0 || i+8 > len(b) {
		return 0, ErrCorrupt
	}
	return uint64(leU32At(b, i)) | uint64(leU32At(b, i+4))<<32, nil
}

// leU32At is leU32 without the error return; callers must have checked bounds.
func leU32At(b []byte, i int) uint32 {
	return uint32(b[i]) | uint32(b[i+1])<<8 | uint32(b[i+2])<<16 | uint32(b[i+3])<<24
}

func beU32At(b []byte, i int) uint32 {
	return uint32(b[i])<<24 | uint32(b[i+1])<<16 | uint32(b[i+2])<<8 | uint32(b[i+3])
}

func xorLE32(b []byte, at int, key uint32) error {
	if at < 0 || at+4 > len(b) {
		return ErrCorrupt
	}
	b[at] ^= byte(key)
	b[at+1] ^= byte(key >> 8)
	b[at+2] ^= byte(key >> 16)
	b[at+3] ^= byte(key >> 24)
	return nil
}

func rotl32(v uint32, count int) uint32 {
	count &= 31
	if count == 0 {
		return v
	}
	return v<<uint(count) | v>>uint(32-count)
}

func rotr32(v uint32, count int) uint32 {
	count &= 31
	if count == 0 {
		return v
	}
	return v>>uint(count) | v<<uint(32-count)
}

func rotByteR(v byte, count int) byte {
	count &= 7
	if count == 0 {
		return v
	}
	return v>>uint(count) | v<<uint(8-count)
}

// copyOverlapped copies count bytes from src to dst inside data. When dst is
// ahead of src by less than count the source bytes already copied are repeated
// (an LZ back reference). A reference outside data is ErrCorrupt; this is the
// main safety gate for the WARC 1.0/1.1 and YLZ decoders.
func copyOverlapped(data []byte, src, dst, count int) error {
	if count <= 0 {
		return nil
	}
	if src < 0 || dst < 0 || src+count > len(data) || dst+count > len(data) {
		return ErrCorrupt
	}
	if dst > src {
		for count > 0 {
			preceding := dst - src
			if preceding > count {
				preceding = count
			}
			copy(data[dst:dst+preceding], data[src:src+preceding])
			dst += preceding
			count -= preceding
		}
		return nil
	}
	copy(data[dst:dst+count], data[src:src+count])
	return nil
}

// maskBits returns a mask of n low bits; n must be <= 32.
func maskBits(n int) uint32 {
	if n >= 32 {
		return 0xFFFFFFFF
	}
	if n <= 0 {
		return 0
	}
	return uint32(1)<<uint(n) - 1
}

// The next four functions reproduce OpenShiina's SaturateTo* conversions.
func saturateToUInt32(v float64) uint32 {
	if !(v > 0) { // catches NaN and non-positive values
		return 0
	}
	if v >= 4294967296.0 {
		return 0xFFFFFFFF
	}
	return uint32(v)
}

func saturateToInt64(v float64) int64 {
	if math.IsNaN(v) {
		return 0
	}
	if v <= -9223372036854775808.0 {
		return -9223372036854775808
	}
	if v >= 9223372036854775808.0 {
		return 9223372036854775807
	}
	return int64(v)
}

func saturateToInt32(v float64) int32 {
	if math.IsNaN(v) {
		return 0
	}
	if v <= -2147483648.0 {
		return -2147483648
	}
	if v >= 2147483648.0 {
		return 2147483647
	}
	return int32(v)
}

func saturateToByte(v float64) byte {
	if !(v > 0) {
		return 0
	}
	if v >= 255.0 {
		return 255
	}
	return byte(v)
}
