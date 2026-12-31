package save

// Snapshot binary codec, ported from core/include/nnn/snapshot.hpp.
//
// The reference format is a flat, sequential field stream: there are no field
// ids and no version tag at this level. Multi-byte numbers are little-endian,
// bools are one byte (0/1), strings and byte blobs carry a uint32 length
// prefix, and vectors carry a uint32 element count. The version tag seen in
// game snapshots is an ordinary first field written by the caller.
//
// The C++ writer/reader signal malformed input by throwing. The Go port keeps
// a sticky error instead, so a failed field stops all later fields exactly
// like an exception would, and callers check Err() once at the end.

import (
	"encoding/binary"
	"fmt"
	"math"
)

const (
	// SnapshotMaxBytes mirrors nnn::snapshot::max_bytes (48 MiB).
	SnapshotMaxBytes = 48 * 1024 * 1024
	// SnapshotStringMaxBytes mirrors the 1 MiB cap on a single string.
	SnapshotStringMaxBytes = 1024 * 1024
	// SnapshotVectorMaxElements mirrors the 65536 element cap on vectors.
	SnapshotVectorMaxElements = 65536
)

// SnapshotWriter appends reference-encoded fields to Bytes. The zero value is
// usable; NewSnapshotWriter preallocates when the final size is roughly known.
type SnapshotWriter struct {
	Bytes []byte
	err   error
}

// NewSnapshotWriter returns a writer with capacity bytes reserved (clamped to
// SnapshotMaxBytes). Preallocation avoids repeated growth for big snapshots.
func NewSnapshotWriter(capacity int) *SnapshotWriter {
	if capacity < 0 {
		capacity = 0
	}
	if capacity > SnapshotMaxBytes {
		capacity = SnapshotMaxBytes
	}
	return &SnapshotWriter{Bytes: make([]byte, 0, capacity)}
}

// Err reports the first encoding failure (capacity overflow).
func (w *SnapshotWriter) Err() error { return w.err }

func (w *SnapshotWriter) fail(message string) {
	if w.err == nil {
		w.err = fmt.Errorf("snapshot: %s", message)
	}
}

func (w *SnapshotWriter) room(n int) bool {
	if w.err != nil {
		return false
	}
	if n > SnapshotMaxBytes-len(w.Bytes) {
		w.fail("snapshot exceeds capacity")
		return false
	}
	return true
}

// Raw appends bytes verbatim, rejecting anything past SnapshotMaxBytes.
func (w *SnapshotWriter) Raw(data []byte) {
	if len(data) == 0 || !w.room(len(data)) {
		return
	}
	w.Bytes = append(w.Bytes, data...)
}

// U8 writes one byte.
func (w *SnapshotWriter) U8(value uint8) {
	if !w.room(1) {
		return
	}
	w.Bytes = append(w.Bytes, value)
}

// U16 writes a little-endian 16-bit word.
func (w *SnapshotWriter) U16(value uint16) {
	if !w.room(2) {
		return
	}
	w.Bytes = binary.LittleEndian.AppendUint16(w.Bytes, value)
}

// U32 writes a little-endian 32-bit word.
func (w *SnapshotWriter) U32(value uint32) {
	if !w.room(4) {
		return
	}
	w.Bytes = binary.LittleEndian.AppendUint32(w.Bytes, value)
}

// U64 writes a little-endian 64-bit word.
func (w *SnapshotWriter) U64(value uint64) {
	if !w.room(8) {
		return
	}
	w.Bytes = binary.LittleEndian.AppendUint64(w.Bytes, value)
}

// I8 writes a signed byte (two's complement, same encoding as U8).
func (w *SnapshotWriter) I8(value int8) { w.U8(uint8(value)) }

// I16 writes a signed 16-bit word.
func (w *SnapshotWriter) I16(value int16) { w.U16(uint16(value)) }

// I32 writes a signed 32-bit word.
func (w *SnapshotWriter) I32(value int32) { w.U32(uint32(value)) }

// I64 writes a signed 64-bit word.
func (w *SnapshotWriter) I64(value int64) { w.U64(uint64(value)) }

// Bool writes the canonical one-byte flag.
func (w *SnapshotWriter) Bool(value bool) {
	if value {
		w.U8(1)
	} else {
		w.U8(0)
	}
}

// F32 writes the IEEE-754 bit pattern (non-finite values are allowed on write;
// the reference only rejects them while reading).
func (w *SnapshotWriter) F32(value float32) { w.U32(math.Float32bits(value)) }

// F64 writes the IEEE-754 bit pattern.
func (w *SnapshotWriter) F64(value float64) { w.U64(math.Float64bits(value)) }

// Size writes a uint32 length after checking it against maximum.
func (w *SnapshotWriter) Size(n, maximum int) {
	if n < 0 || n > maximum {
		w.fail("snapshot field exceeds capacity")
		return
	}
	w.U32(uint32(n))
}

// String writes a length-prefixed string (raw bytes, no encoding conversion).
func (w *SnapshotWriter) String(value string) {
	w.Size(len(value), SnapshotStringMaxBytes)
	w.Raw([]byte(value))
}

// ByteString writes a length-prefixed byte blob.
func (w *SnapshotWriter) ByteString(value []byte) {
	w.Size(len(value), SnapshotMaxBytes)
	w.Raw(value)
}

// Records writes a length-prefixed list, then invokes each for every element.
func (w *SnapshotWriter) Records(length, maximum int, each func(i int)) {
	w.Size(length, maximum)
	for i := 0; i < length && w.err == nil; i++ {
		each(i)
	}
}

// Fixed writes count values without a length prefix, mirroring the reference
// handling of std::array<T,N>.
func (w *SnapshotWriter) Fixed(count int, each func(i int)) {
	for i := 0; i < count && w.err == nil; i++ {
		each(i)
	}
}

// SnapshotReader consumes fields written by SnapshotWriter. The zero value is
// not usable; call NewSnapshotReader.
type SnapshotReader struct {
	data     []byte
	position int
	err      error
}

// NewSnapshotReader wraps data. Buffers larger than SnapshotMaxBytes are
// rejected exactly like the reference constructor.
func NewSnapshotReader(data []byte) *SnapshotReader {
	r := &SnapshotReader{data: data}
	if len(data) > SnapshotMaxBytes {
		r.fail("invalid snapshot buffer")
	}
	return r
}

// Remaining reports how many bytes are left.
func (r *SnapshotReader) Remaining() int { return len(r.data) - r.position }

// Err reports the first decoding failure.
func (r *SnapshotReader) Err() error { return r.err }

func (r *SnapshotReader) fail(message string) {
	if r.err == nil {
		r.err = fmt.Errorf("snapshot: %s", message)
	}
}

// Raw consumes length bytes and returns them as a sub-slice of the input.
func (r *SnapshotReader) Raw(length int) []byte {
	if r.err != nil {
		return nil
	}
	if length < 0 || length > r.Remaining() {
		r.fail("truncated snapshot")
		return nil
	}
	start := r.position
	r.position += length
	return r.data[start:r.position]
}

// U8 reads one byte.
func (r *SnapshotReader) U8() uint8 {
	field := r.Raw(1)
	if len(field) < 1 {
		return 0
	}
	return field[0]
}

// U16 reads a little-endian 16-bit word.
func (r *SnapshotReader) U16() uint16 {
	field := r.Raw(2)
	if len(field) < 2 {
		return 0
	}
	return binary.LittleEndian.Uint16(field)
}

// U32 reads a little-endian 32-bit word.
func (r *SnapshotReader) U32() uint32 {
	field := r.Raw(4)
	if len(field) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(field)
}

// U64 reads a little-endian 64-bit word.
func (r *SnapshotReader) U64() uint64 {
	field := r.Raw(8)
	if len(field) < 8 {
		return 0
	}
	return binary.LittleEndian.Uint64(field)
}

// I8 reads a signed byte.
func (r *SnapshotReader) I8() int8 { return int8(r.U8()) }

// I16 reads a signed 16-bit word.
func (r *SnapshotReader) I16() int16 { return int16(r.U16()) }

// I32 reads a signed 32-bit word.
func (r *SnapshotReader) I32() int32 { return int32(r.U32()) }

// I64 reads a signed 64-bit word.
func (r *SnapshotReader) I64() int64 { return int64(r.U64()) }

// Bool reads a canonical flag; anything above 1 is rejected.
func (r *SnapshotReader) Bool() bool {
	flag := r.U8()
	if r.err != nil {
		return false
	}
	if flag > 1 {
		r.fail("invalid snapshot flag")
		return false
	}
	return flag != 0
}

// F32 reads a float and rejects NaN/Inf, matching std::isfinite in the
// reference reader.
func (r *SnapshotReader) F32() float32 {
	value := math.Float32frombits(r.U32())
	if r.err == nil && (math.IsNaN(float64(value)) || math.IsInf(float64(value), 0)) {
		r.fail("invalid snapshot number")
	}
	return value
}

// F64 reads a double and rejects NaN/Inf.
func (r *SnapshotReader) F64() float64 {
	value := math.Float64frombits(r.U64())
	if r.err == nil && (math.IsNaN(value) || math.IsInf(value, 0)) {
		r.fail("invalid snapshot number")
	}
	return value
}

// Size reads a uint32 length and checks it against maximum and the remaining
// input, so later allocations can never exceed the buffer.
func (r *SnapshotReader) Size(maximum int) int {
	n := r.U32()
	if r.err != nil {
		return 0
	}
	if uint64(n) > uint64(maximum) || uint64(n) > uint64(r.Remaining()) {
		r.fail("invalid snapshot field length")
		return 0
	}
	return int(n)
}

// String reads a length-prefixed string.
func (r *SnapshotReader) String() string {
	n := r.Size(SnapshotStringMaxBytes)
	if r.err != nil {
		return ""
	}
	return string(r.Raw(n))
}

// ByteString reads a length-prefixed blob. The result does not alias the
// reader's input, matching the reference's vector assignment.
func (r *SnapshotReader) ByteString() []byte {
	n := r.Size(SnapshotMaxBytes)
	field := r.Raw(n)
	if field == nil {
		return nil
	}
	return append([]byte(nil), field...)
}

// Records reads a length-prefixed list and invokes each per element.
func (r *SnapshotReader) Records(maximum int, each func(i int)) int {
	n := r.Size(maximum)
	for i := 0; i < n && r.err == nil; i++ {
		each(i)
	}
	return n
}

// Fixed reads count values without a length prefix (std::array<T,N>).
func (r *SnapshotReader) Fixed(count int, each func(i int)) {
	for i := 0; i < count && r.err == nil; i++ {
		each(i)
	}
}
