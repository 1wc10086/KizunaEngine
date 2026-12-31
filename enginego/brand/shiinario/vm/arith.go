package vm

// Address-space geometry. These are the values of OpenShiina's
// ScnAddressSpace: a 32-bit address space committed in 1 MiB parts with a
// 64 KiB guard immediately above the top, so that a 16-byte access at address
// 0xFFFFFFFF has memory to read.
const (
	// Size is the number of addressable bytes, 4 GiB.
	Size uint64 = 1 << 32
	// PartBits is the log2 of one commit part.
	PartBits = 20
	// PartSize is the size of one commit part in bytes (1 MiB).
	PartSize = 1 << PartBits
	// PartCount is the number of parts covering the 4 GiB address space.
	PartCount = int(Size >> PartBits)
	// GuardSize is the zeroed memory above 4 GiB, reachable by a small
	// overrun but not part of the addressable space.
	GuardSize = 1 << 16
)

// Add32 returns a + b with 32-bit wrapping.
func Add32(a, b uint32) uint32 { return a + b }

// Sub32 returns a - b with 32-bit wrapping.
func Sub32(a, b uint32) uint32 { return a - b }

// Mul32 returns a * b with 32-bit wrapping.
func Mul32(a, b uint32) uint32 { return a * b }

// AddI32 returns a + b with 32-bit two's-complement wrapping, as the engine's
// 32-bit int arithmetic wraps.
func AddI32(a, b int32) int32 { return a + b }

// SubI32 returns a - b with 32-bit two's-complement wrapping.
func SubI32(a, b int32) int32 { return a - b }

// MulI32 returns a * b with 32-bit two's-complement wrapping.
func MulI32(a, b int32) int32 { return a * b }

// SignExtend16 returns v sign-extended from 16 bits to 32 bits.
func SignExtend16(v uint16) int32 {
	if v&0x8000 != 0 {
		return int32(v) | ^int32(0xFFFF)
	}
	return int32(v)
}

// Contiguous returns how many bytes of length from address stay below 4 GiB,
// at least 0. It mirrors ScnAddressSpace::Contiguous: a range past the top is
// split there, and the remainder wraps to zero when the caller reads or writes
// in pieces.
func Contiguous(address uint32, length int64) int64 {
	if length <= 0 {
		return 0
	}
	left := int64(Size) - int64(address)
	if length < left {
		return length
	}
	return left
}

// AlignUp returns v rounded up to a multiple of align, which must be a power of
// two. It uses 64-bit arithmetic and is intended for part and module sizes.
func AlignUp(v uint64, align uint64) uint64 {
	return (v + align - 1) &^ (align - 1)
}
