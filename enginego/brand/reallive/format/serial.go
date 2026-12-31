package format

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Save serialization: a small binary format used for save files.
//
// Values are little-endian; strings and byte blocks are length-prefixed.
// Subsystems write named, length-prefixed sections so a reader can skip
// sections it does not know and old saves stay loadable when state is added.

var (
	// ErrSerialTruncated is returned when a read runs past the end.
	ErrSerialTruncated = errors.New("reallive: save data is truncated")
)

// Writer builds a serialization stream. Data is the buffer being written
// (the reference's `bytes` field; it is named Data because Bytes is the
// length-prefixed block method).
type Writer struct {
	Data []byte
}

// NewWriter returns an empty writer.
func NewWriter() *Writer { return &Writer{} }

func (w *Writer) U8(value byte) { w.Data = append(w.Data, value) }

func (w *Writer) Bool(value bool) {
	if value {
		w.U8(1)
	} else {
		w.U8(0)
	}
}

func (w *Writer) U32(value uint32) {
	w.Data = binary.LittleEndian.AppendUint32(w.Data, value)
}

func (w *Writer) I32(value int32) { w.U32(uint32(value)) }

func (w *Writer) U64(value uint64) {
	w.Data = binary.LittleEndian.AppendUint64(w.Data, value)
}

func (w *Writer) F32(value float32) { w.U32(math.Float32bits(value)) }

// Len writes a length prefix.
func (w *Writer) Len(value int) { w.U32(uint32(value)) }

// Bytes writes a length-prefixed byte block.
func (w *Writer) Bytes(value []byte) {
	w.Len(len(value))
	w.Data = append(w.Data, value...)
}

// Str writes a length-prefixed string.
func (w *Writer) Str(value string) { w.Bytes([]byte(value)) }

// I32s writes a length-prefixed int32 list.
func (w *Writer) I32s(values []int32) {
	w.Len(len(values))
	for _, value := range values {
		w.I32(value)
	}
}

// Strs writes a length-prefixed string list.
func (w *Writer) Strs(values []string) {
	w.Len(len(values))
	for _, value := range values {
		w.Str(value)
	}
}

// Section writes a named section whose body is produced by body.
func (w *Writer) Section(name string, body func(*Writer)) {
	inner := NewWriter()
	body(inner)
	w.Str(name)
	w.Bytes(inner.Data)
}

// Reader consumes a serialization stream.
type Reader struct {
	data []byte
	pos  int
}

// NewReader reads from data. The returned slices share its storage.
func NewReader(data []byte) *Reader { return &Reader{data: data} }

// IsEmpty reports whether the stream is exhausted.
func (r *Reader) IsEmpty() bool { return r.pos >= len(r.data) }

func (r *Reader) take(count int) ([]byte, error) {
	if count < 0 || r.pos+count > len(r.data) {
		return nil, ErrSerialTruncated
	}
	slice := r.data[r.pos : r.pos+count]
	r.pos += count
	return slice, nil
}

func (r *Reader) U8() (byte, error) {
	slice, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return slice[0], nil
}

func (r *Reader) Bool() (bool, error) {
	value, err := r.U8()
	return value != 0, err
}

func (r *Reader) U32() (uint32, error) {
	slice, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(slice), nil
}

func (r *Reader) I32() (int32, error) {
	value, err := r.U32()
	return int32(value), err
}

func (r *Reader) U64() (uint64, error) {
	slice, err := r.take(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(slice), nil
}

func (r *Reader) F32() (float32, error) {
	value, err := r.U32()
	return math.Float32frombits(value), err
}

// Len reads a length prefix, rejecting values the remaining data cannot
// plausibly hold (the reference guards against corrupt saves allocating
// gigabytes).
func (r *Reader) Len() (int, error) {
	value, err := r.U32()
	if err != nil {
		return 0, err
	}
	length := int(value)
	remaining := int64(len(r.data) - r.pos)
	limit := remaining * 8
	if limit < 1<<20 {
		limit = 1 << 20
	}
	if int64(length) > limit {
		return 0, fmt.Errorf("reallive: save data has an implausible length %d", length)
	}
	return length, nil
}

// Bytes reads a length-prefixed byte block.
func (r *Reader) Bytes() ([]byte, error) {
	count, err := r.Len()
	if err != nil {
		return nil, err
	}
	return r.take(count)
}

// Str reads a length-prefixed string (invalid UTF-8 is replaced, never an
// error: saves must stay loadable).
func (r *Reader) Str() (string, error) {
	value, err := r.Bytes()
	if err != nil {
		return "", err
	}
	return string(value), nil
}

// I32s reads a length-prefixed int32 list.
func (r *Reader) I32s() ([]int32, error) {
	count, err := r.Len()
	if err != nil {
		return nil, err
	}
	out := make([]int32, count)
	for i := range out {
		if out[i], err = r.I32(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Strs reads a length-prefixed string list.
func (r *Reader) Strs() ([]string, error) {
	count, err := r.Len()
	if err != nil {
		return nil, err
	}
	out := make([]string, count)
	for i := range out {
		if out[i], err = r.Str(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Section is one named, length-prefixed block.
type Section struct {
	Name string
	Body []byte
}

// Sections reads every remaining section as (name, body).
func (r *Reader) Sections() ([]Section, error) {
	var out []Section
	for !r.IsEmpty() {
		name, err := r.Str()
		if err != nil {
			return nil, err
		}
		body, err := r.Bytes()
		if err != nil {
			return nil, err
		}
		out = append(out, Section{Name: name, Body: body})
	}
	return out, nil
}

// Fill copies values into slots: extra values are ignored, missing ones
// keep their current value.
func Fill[T any](slots, values []T) {
	for i := 0; i < len(slots) && i < len(values); i++ {
		slots[i] = values[i]
	}
}
