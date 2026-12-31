// SPDX-License-Identifier: MPL-2.0

package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

const (
	originalSaveHeader       = 40 + 7*512 + 256*4 + 4
	originalLegacySaveHeader = originalSaveHeader - 3*512
	originalSplitSaveHeader  = originalLegacySaveHeader + 4
	maxOriginalSaveBytes     = 64 << 20
)

var errOriginalSave = errors.New("siglus: invalid original save layout")

type OriginalSlotHeader struct {
	Year, Month, Day, Weekday  int32
	Hour, Minute, Second, MS   int32
	AppendDir, AppendName      string
	Title, Message, FullMessage string
	Comment, Comment2          string
	Flags                      [256]int32
	headerSize, mainSize, exSize int
}

// ReadOriginalSlotHeader recognizes the current and both legacy 1.0 headers.
// Match the packed stream boundary against the actual file size before using
// a candidate layout. Listing slots only reads the fixed-size prefix.
func ReadOriginalSlotHeader(r io.ReaderAt, size int64) (OriginalSlotHeader, error) {
	if size < originalLegacySaveHeader || size > maxOriginalSaveBytes {
		return OriginalSlotHeader{}, errOriginalSave
	}
	var prefix [originalSaveHeader]byte
	limit := min(int64(len(prefix)), size)
	if _, err := r.ReadAt(prefix[:limit], 0); err != nil {
		return OriginalSlotHeader{}, err
	}
	for _, headerSize := range [...]int{originalSaveHeader, originalLegacySaveHeader, originalSplitSaveHeader} {
		if int64(headerSize) > limit {
			continue
		}
		in := saveReader{data: prefix[:headerSize]}
		if in.i32() != 1 || in.i32() != 0 {
			return OriginalSlotHeader{}, errOriginalSave
		}
		h := OriginalSlotHeader{
			Year: in.i32(), Month: in.i32(), Day: in.i32(), Weekday: in.i32(),
			Hour: in.i32(), Minute: in.i32(), Second: in.i32(), MS: in.i32(),
			headerSize: headerSize,
		}
		current := headerSize == originalSaveHeader
		if current {
			h.AppendDir, h.AppendName = in.text(256, true), in.text(256, true)
		}
		h.Title, h.Message = in.text(256, true), in.text(256, true)
		h.FullMessage = h.Message
		if current {
			h.FullMessage = in.text(256, true)
		}
		h.Comment, h.Comment2 = in.text(256, true), in.text(256, true)
		for j := range h.Flags {
			h.Flags[j] = in.i32()
		}
		h.mainSize = int(in.i32())
		if headerSize == originalSplitSaveHeader {
			h.exSize = int(in.i32())
		}
		if in.err == nil && h.mainSize >= 0 && h.exSize >= 0 &&
			int64(headerSize)+int64(h.mainSize)+int64(h.exSize) == size {
			return h, nil
		}
	}
	return OriginalSlotHeader{}, errOriginalSave
}

type OriginalLocalSave struct {
	ID                            [7]uint16
	AppendDir, AppendName         string
	Title, Message, FullMessage   string
	Local, Extra                 []byte
	Selection                    []OriginalLocalSave
}

// ReadOriginalLocalSave separates the VM and auxiliary streams without
// assigning them to a live VM. Legacy split saves carry two packed blocks.
func ReadOriginalLocalSave(r io.ReaderAt, size int64) (OriginalSlotHeader, OriginalLocalSave, error) {
	h, err := ReadOriginalSlotHeader(r, size)
	if err != nil {
		return h, OriginalLocalSave{}, err
	}
	main, err := readPackedSave(r, int64(h.headerSize), h.mainSize)
	if err != nil {
		return h, OriginalLocalSave{}, err
	}
	if h.headerSize == originalSplitSaveHeader {
		extra, err := readPackedSave(r, int64(h.headerSize+h.mainSize), h.exSize)
		return h, OriginalLocalSave{
			ID: [7]uint16{uint16(h.Year), uint16(h.Month), uint16(h.Day), uint16(h.Hour), uint16(h.Minute), uint16(h.Second), uint16(h.MS)},
			Title: h.Title, Message: h.Message, FullMessage: h.FullMessage, Local: main, Extra: extra,
		}, err
	}
	in := saveReader{data: main}
	legacy := h.headerSize != originalSaveHeader
	env := in.envelope(legacy)
	count := in.count(22)
	env.Selection = make([]OriginalLocalSave, count)
	for i := range env.Selection {
		env.Selection[i] = in.envelope(legacy)
	}
	if legacy {
		env.Title, env.Message, env.FullMessage = h.Title, h.Message, h.FullMessage
	}
	return h, env, in.err
}

type OriginalVoiceLook struct {
	Name string
	Look bool
}

type OriginalGlobalSave struct {
	PlayTime       int64
	G, Z, CG, BGM []int32
	M, Names      []string
	VoiceLook     []OriginalVoiceLook
}

func ReadOriginalGlobalSave(data []byte) (OriginalGlobalSave, error) {
	in := saveReader{data: data}
	major, minor, size := in.i32(), in.i32(), int(in.i32())
	if !((major == 1 && (minor == 2 || minor == 5)) || (major == 2 && minor == 0)) {
		return OriginalGlobalSave{}, fmt.Errorf("siglus: unsupported original global save version %d.%d", major, minor)
	}
	raw, err := readPackedSave(bytes.NewReader(data), 12, size)
	if err != nil {
		return OriginalGlobalSave{}, err
	}
	in = saveReader{data: raw}
	var out OriginalGlobalSave
	if playTime := in.take(8); playTime != nil {
		out.PlayTime = int64(binary.LittleEndian.Uint64(playTime))
	}
	out.G, out.Z = in.fixedInts(), in.fixedInts()
	out.M, out.Names = in.fixedStrings(), in.fixedStrings()
	in.i32() // reserved native check ID
	if len(in.data)-in.pos >= 4 && binary.LittleEndian.Uint32(in.data[in.pos:]) == 0 {
		in.i32() // a native game without a CG table stores an extendable empty list
	} else {
		out.CG = in.fixedInts()
	}
	out.BGM = in.fixedInts()
	n := in.count(5)
	if n > 256 {
		return OriginalGlobalSave{}, errOriginalSave
	}
	out.VoiceLook = make([]OriginalVoiceLook, n)
	for i := range out.VoiceLook {
		out.VoiceLook[i].Name = in.string()
		b := in.take(1)
		if b != nil {
			out.VoiceLook[i].Look = b[0] != 0
		}
	}
	if in.pos != len(raw) {
		return OriginalGlobalSave{}, errOriginalSave
	}
	return out, in.err
}

// EncodeOriginalGlobalSave writes the C++ 2.0 layout used by siglus_rs.
// Playback settings and local VM state are stored in separate native files.
func EncodeOriginalGlobalSave(state OriginalGlobalSave) []byte {
	stream := saveWriter(binary.LittleEndian.AppendUint64(nil, uint64(state.PlayTime)))
	stream.fixedInts(state.G)
	stream.fixedInts(state.Z)
	stream.fixedStrings(state.M)
	stream.fixedStrings(state.Names)
	stream.word(0)
	if len(state.CG) == 0 {
		stream.word(0)
	} else {
		stream.fixedInts(state.CG)
	}
	stream.fixedInts(state.BGM)
	stream.word(int32(len(state.VoiceLook)))
	for _, voice := range state.VoiceLook {
		stream.text(voice.Name)
		value := byte(0)
		if voice.Look {
			value = 1
		}
		stream = append(stream, value)
	}
	return makeSaveFile(2, 0, stream, -1)
}

type OriginalReadRow struct {
	Scene string
	Flags []byte
}

func ReadOriginalReadSave(data []byte) ([]OriginalReadRow, error) {
	in := saveReader{data: data}
	if in.i32() != 1 || in.i32() != 0 {
		return nil, errOriginalSave
	}
	size, rows := int(in.i32()), int(in.i32())
	if in.err != nil || rows < 0 {
		return nil, errOriginalSave
	}
	payload, err := readPackedSave(bytes.NewReader(data), 16, size)
	if err != nil || rows > len(payload)/8 {
		if err == nil {
			err = errOriginalSave
		}
		return nil, err
	}
	in = saveReader{data: payload}
	out := make([]OriginalReadRow, rows)
	for i := range out {
		out[i].Scene = in.string()
		out[i].Flags = in.take(int(in.i32()))
	}
	if in.pos != len(payload) {
		return nil, errOriginalSave
	}
	return out, in.err
}

func EncodeOriginalReadSave(rows []OriginalReadRow) []byte {
	var stream saveWriter
	for _, row := range rows {
		stream.text(row.Scene)
		stream.word(int32(len(row.Flags)))
		stream = append(stream, row.Flags...)
	}
	return makeSaveFile(1, 0, stream, len(rows))
}

type saveReader struct {
	data []byte
	pos  int
	err  error
}

func (r *saveReader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.data)-r.pos {
		r.err = errOriginalSave
		return nil
	}
	start := r.pos
	r.pos += n
	return r.data[start:r.pos]
}

func (r *saveReader) i32() int32 {
	if b := r.take(4); b != nil {
		return int32(binary.LittleEndian.Uint32(b))
	}
	return 0
}

func (r *saveReader) count(minBytes int) int {
	n := int(r.i32())
	if n < 0 || n > (len(r.data)-r.pos)/minBytes || n > 1<<20 {
		r.err = errOriginalSave
		return 0
	}
	return n
}

func (r *saveReader) string() string {
	return r.text(r.count(2), false)
}

func (r *saveReader) text(count int, fixed bool) string {
	data := r.take(count * 2)
	if len(data) == 0 {
		return ""
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 0; i < len(data); i += 2 {
		u := binary.LittleEndian.Uint16(data[i:])
		if fixed && u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}

func (r *saveReader) envelope(legacy bool) OriginalLocalSave {
	var out OriginalLocalSave
	for i := range out.ID {
		if b := r.take(2); b != nil {
			out.ID[i] = binary.LittleEndian.Uint16(b)
		}
	}
	if !legacy {
		out.AppendDir, out.AppendName = r.string(), r.string()
		out.Title, out.Message, out.FullMessage = r.string(), r.string(), r.string()
	}
	out.Local, out.Extra = r.take(int(r.i32())), r.take(int(r.i32()))
	return out
}

func (r *saveReader) fixedInts() []int32 {
	end := int(r.i32())
	count := r.count(4)
	if end < r.pos || end > len(r.data) || count > (end-r.pos)/4 {
		r.err = errOriginalSave
		return nil
	}
	out := make([]int32, count)
	for i := range out {
		out[i] = r.i32()
	}
	r.pos = end
	return out
}

func (r *saveReader) fixedStrings() []string {
	end := int(r.i32())
	count := r.count(4)
	if end < r.pos || end > len(r.data) || count > (end-r.pos)/4 {
		r.err = errOriginalSave
		return nil
	}
	out := make([]string, count)
	for i := range out {
		out[i] = r.string()
	}
	if r.pos > end {
		r.err = errOriginalSave
		return nil
	}
	r.pos = end
	return out
}

type saveWriter []byte

func (s *saveWriter) word(v int32) { *s = binary.LittleEndian.AppendUint32(*s, uint32(v)) }
func (s *saveWriter) text(value string) {
	start := len(*s)
	s.word(0)
	for _, ch := range value {
		if ch <= 0xffff {
			*s = binary.LittleEndian.AppendUint16(*s, uint16(ch))
		} else {
			hi, lo := utf16.EncodeRune(ch)
			*s = binary.LittleEndian.AppendUint16(*s, uint16(hi))
			*s = binary.LittleEndian.AppendUint16(*s, uint16(lo))
		}
	}
	binary.LittleEndian.PutUint32((*s)[start:], uint32((len(*s)-start-4)/2))
}

func (s *saveWriter) fixedInts(values []int32) {
	s.word(int32(len(*s) + 8 + 4*len(values)))
	s.word(int32(len(values)))
	for _, v := range values {
		s.word(v)
	}
}

func (s *saveWriter) fixedStrings(values []string) {
	start := len(*s)
	s.word(0)
	s.word(int32(len(values)))
	for _, v := range values {
		s.text(v)
	}
	binary.LittleEndian.PutUint32((*s)[start:], uint32(len(*s)))
}

func readPackedSave(r io.ReaderAt, offset int64, size int) ([]byte, error) {
	if size < 8 || size > maxOriginalSaveBytes {
		return nil, errOriginalSave
	}
	data := make([]byte, size)
	if _, err := r.ReadAt(data, offset); err != nil {
		return nil, err
	}
	XORCycleInPlace(data, originalSaveCode[:])
	// Empty original streams still have an LZSS header. The other LZSS
	// callers reject empty assets, but an empty local-extra stream is valid.
	arc, unpacked, err := lzssHeader(data)
	if err != nil || arc < 8 || arc > len(data) || unpacked < 0 || unpacked > maxOriginalSaveBytes {
		return nil, errOriginalSave
	}
	if unpacked == 0 {
		return nil, nil
	}
	return LZSSUnpack(data)
}

func makeSaveFile(major, minor int32, raw []byte, count int) []byte {
	arc := 8 + len(raw) + (len(raw)+7)/8
	headerSize := 12
	if count >= 0 {
		headerSize = 16
	}
	stream := make(saveWriter, 0, headerSize+arc)
	stream.word(major)
	stream.word(minor)
	stream.word(int32(arc))
	if count >= 0 {
		stream.word(int32(count))
	}
	stream.word(int32(arc))
	stream.word(int32(len(raw)))
	for len(raw) != 0 {
		n := min(8, len(raw))
		stream = append(stream, byte((1<<n)-1))
		stream = append(stream, raw[:n]...)
		raw = raw[n:]
	}
	XORCycleInPlace(stream[headerSize:], originalSaveCode[:])
	return stream
}

var originalSaveCode = [256]byte{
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
