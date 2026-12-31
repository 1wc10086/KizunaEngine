package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// RunMethod is the three-bit method of an S25 row run. The layout matches
// ScnVm.Sprites.cpp: methods 0 and 1 draw nothing, 2 is per-pixel BGR, 3 is
// one BGR colour, 4 is per-pixel ABGR, and 5 and above are one ABGR colour.
type RunMethod uint8

const (
	RunTransparent  RunMethod = 0
	RunTransparent1 RunMethod = 1
	RunBGR          RunMethod = 2
	RunColor        RunMethod = 3
	RunBGRA         RunMethod = 4
	RunColorA       RunMethod = 5
)

// Row is one frame row. Run headers are aligned from Data offset zero.
// Rows loaded from the same picture may share bytes and are read-only.
type Row struct {
	Pixels int
	BPP    int
	Data   []byte
	owned  bool
}

// Frame is one picture frame: its size, frame origin (the x/y stored at
// frame+8 and frame+0xC) and rows in run form.
type Frame struct {
	Width, Height  int
	OriginX, OriginY int
	BPP            int
	Flags          uint32
	Rows           []Row
}

// Bounds returns the frame's placement rectangle at the origin.
func (f *Frame) Bounds() Rect {
	return Rect{L: f.OriginX, T: f.OriginY, R: f.OriginX + f.Width, B: f.OriginY + f.Height}
}

// Picture is an in-memory picture slot: one or more frames.
type Picture struct {
	Frames []*Frame
}

// Frame returns frame index or nil.
func (p *Picture) Frame(index int) *Frame {
	if p == nil || index < 0 || index >= len(p.Frames) {
		return nil
	}
	return p.Frames[index]
}

// runPayload returns the number of bytes a run's payload occupies.
func runPayload(method RunMethod, count int) int {
	switch method {
	case RunBGR:
		return count * 3
	case RunColor:
		return 3
	case RunBGRA:
		return count * 4
	default:
		if method >= RunColorA {
			return 4
		}
		return 0
	}
}

// runEnd mirrors ScnVm::RunEnd: the offset just past the run's data.
func runEnd(method RunMethod, count, data int) int {
	switch {
	case method < RunBGR:
		return data
	case method == RunBGR:
		return data + count*3
	case method == RunColor:
		return data + 3
	case method == RunBGRA:
		return data + count*4
	default:
		return data + 4
	}
}

// appendRun appends a run to a normalised stream. payload is nil for methods
// 0 and 1, three bytes for method 3 and a single colour in four bytes for
// methods above 4.
func appendRun(dst []byte, method RunMethod, count int, payload []byte) []byte {
	if len(dst)&1 != 0 {
		dst = append(dst, 0)
	}
	haveCount := count > 0x7FF
	code := uint16(method) << 13
	if !haveCount {
		code |= uint16(count)
	}
	dst = append(dst, byte(code), byte(code>>8))
	if haveCount {
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], uint32(count))
		dst = append(dst, n[:]...)
	}
	dst = append(dst, payload...)
	return dst
}

// runCursor walks a normalised run stream. It performs no allocation and has
// the same semantics as ReadRunAt once the stream starts at an even offset.
type runCursor struct {
	data []byte
	off  int
}

func (c *runCursor) next() (method RunMethod, count, dataOffset, next int, ok bool) {
	c.off = (c.off + 1) &^ 1
	if c.off+2 > len(c.data) {
		return 0, 0, 0, c.off, false
	}
	code := binary.LittleEndian.Uint16(c.data[c.off:])
	method = RunMethod(code >> 13)
	count = int(code & 0x7FF)
	dataOffset = c.off + 2 + int((code>>11)&3)
	if count == 0 {
		if dataOffset+4 > len(c.data) {
			return 0, 0, 0, c.off, false
		}
		count = int(binary.LittleEndian.Uint32(c.data[dataOffset:]))
		dataOffset += 4
	}
	if count <= 0 || count > 0x100000 {
		return 0, 0, 0, c.off, false
	}
	payload := runPayload(method, count)
	if dataOffset > len(c.data) || payload > len(c.data)-dataOffset {
		return 0, 0, 0, c.off, false
	}
	next = runEnd(method, count, dataOffset)
	if next > len(c.data) {
		return 0, 0, 0, c.off, false
	}
	c.off = next
	return method, count, dataOffset, next, true
}

// NativePixels decodes a row into the picture's native memory order: BGR for
// three-byte frames, ABGR (alpha first) for four-byte frames. Transparent
// runs leave the zero-filled destination untouched. The returned slice is
// freshly allocated; callers that reuse buffers should pass their own
// destination to nativeRowInto.
func (r *Row) NativePixels() []byte {
	out := make([]byte, r.Pixels*r.BPP)
	r.nativeRowInto(out)
	return out
}

// NativePixelsInto decodes the row into out in native memory order, reusing
// the caller's buffer. out must hold at least Pixels*BPP bytes.
func (r *Row) NativePixelsInto(out []byte) {
	r.nativeRowInto(out)
}

func (r *Row) nativeRowInto(out []byte) {
	row := r.Pixels
	bpp := r.BPP
	// Transparent runs leave no pixel data. Clear reused output rows.
	clear(out[:row*bpp])
	pos := 0
	cursor := runCursor{data: r.Data}
	for {
		method, count, dataAt, _, ok := cursor.next()
		if !ok || pos >= row {
			break
		}
		n := min(count, row-pos)
		switch method {
		case RunBGR:
			for i := 0; i < n; i++ {
				s := dataAt + i*3
				if bpp == 4 {
					o := (pos + i) * 4
					out[o] = 0xFF
					out[o+1] = r.Data[s]
					out[o+2] = r.Data[s+1]
					out[o+3] = r.Data[s+2]
				} else {
					o := (pos + i) * 3
					out[o] = r.Data[s]
					out[o+1] = r.Data[s+1]
					out[o+2] = r.Data[s+2]
				}
			}
		case RunColor:
			b, g, rr := r.Data[dataAt], r.Data[dataAt+1], r.Data[dataAt+2]
			for i := 0; i < n; i++ {
				if bpp == 4 {
					o := (pos + i) * 4
					out[o] = 0xFF
					out[o+1] = b
					out[o+2] = g
					out[o+3] = rr
				} else {
					o := (pos + i) * 3
					out[o] = b
					out[o+1] = g
					out[o+2] = rr
				}
			}
		case RunBGRA:
			for i := 0; i < n; i++ {
				s := dataAt + i*4
				if bpp == 4 {
					o := (pos + i) * 4
					out[o] = r.Data[s]
					out[o+1] = r.Data[s+1]
					out[o+2] = r.Data[s+2]
					out[o+3] = r.Data[s+3]
				} else {
					o := (pos + i) * 3
					out[o] = r.Data[s+1]
					out[o+1] = r.Data[s+2]
					out[o+2] = r.Data[s+3]
				}
			}
		default:
			if method >= RunColorA {
				a, b, g, rr := r.Data[dataAt], r.Data[dataAt+1], r.Data[dataAt+2], r.Data[dataAt+3]
				for i := 0; i < n; i++ {
					if bpp == 4 {
						o := (pos + i) * 4
						out[o] = a
						out[o+1] = b
						out[o+2] = g
						out[o+3] = rr
					} else {
						o := (pos + i) * 3
						out[o] = b
						out[o+1] = g
						out[o+2] = rr
					}
				}
			}
		}
		pos += n
	}
}

// rowFromNative encodes one row as a single per-pixel run whose payload is
// exactly the native bytes. It is used when an operation has to rewrite a
// frame row (FillPicture, picture-to-picture, layer blits).
func rowFromNative(width, bpp int, native []byte) Row {
	out := make([]byte, 0, len(native)+16)
	if bpp == 4 {
		out = appendRun(out, RunBGRA, width, native)
	} else {
		out = appendRun(out, RunBGR, width, native)
	}
	return Row{Pixels: width, BPP: bpp, Data: out, owned: true}
}

// Materialize decodes the frame into BGRA (bpp 4) or BGR (bpp 3) pixels in a
// new top-down buffer of pitch Width*BPP. This is the representation used by
// the surface effects and the scalers.
func (f *Frame) Materialize() []byte {
	out := make([]byte, f.Width*f.Height*f.BPP)
	scratch := make([]byte, f.Width*f.BPP)
	for y := 0; y < f.Height && y < len(f.Rows); y++ {
		row := &f.Rows[y]
		scratch = scratch[:f.Width*f.BPP]
		row.nativeRowInto(scratch)
		for x := 0; x < f.Width; x++ {
			d := (y*f.Width + x) * f.BPP
			s := x * f.BPP
			if f.BPP == 4 {
				// native is A,B,G,R; surface order is B,G,R,A.
				out[d] = scratch[s+1]
				out[d+1] = scratch[s+2]
				out[d+2] = scratch[s+3]
				out[d+3] = scratch[s]
			} else {
				out[d] = scratch[s]
				out[d+1] = scratch[s+1]
				out[d+2] = scratch[s+2]
			}
		}
	}
	return out
}

// SetPixels replaces the frame's rows with the supplied BGRA/BGR pixels.
func (f *Frame) SetPixels(pix []byte) error {
	if len(pix) < f.Width*f.Height*f.BPP {
		return errors.New("render: frame pixel buffer too small")
	}
	scratch := make([]byte, f.Width*f.BPP)
	f.Rows = make([]Row, f.Height)
	for y := 0; y < f.Height; y++ {
		for x := 0; x < f.Width; x++ {
			s := (y*f.Width + x) * f.BPP
			d := x * f.BPP
			if f.BPP == 4 {
				scratch[d] = pix[s+3]
				scratch[d+1] = pix[s]
				scratch[d+2] = pix[s+1]
				scratch[d+3] = pix[s+2]
			} else {
				scratch[d] = pix[s]
				scratch[d+1] = pix[s+1]
				scratch[d+2] = pix[s+2]
			}
		}
		f.Rows[y] = rowFromNative(f.Width, f.BPP, scratch)
	}
	return nil
}

// CreatePicture mirrors ScnVm::CreatePicture: frames blank pictures of the
// requested size and bytes per pixel, each row one all-zero run.
func CreatePicture(width, height, bpp, frames int) *Picture {
	if width <= 0 || height <= 0 || frames <= 0 || (bpp != 3 && bpp != 4) {
		return nil
	}
	p := &Picture{Frames: make([]*Frame, frames)}
	blank := rowFromNative(width, bpp, make([]byte, width*bpp))
	for fi := 0; fi < frames; fi++ {
		f := &Frame{Width: width, Height: height, BPP: bpp, Rows: make([]Row, height)}
		for y := 0; y < height; y++ {
			f.Rows[y] = blank
		}
		p.Frames[fi] = f
	}
	return p
}

// FillPicture mirrors ScnVm::FillPicture. It writes the exact bytes the
// executable writes: a four-byte frame gets the colour dword as-is, a
// three-byte frame gets bytes 2, 3 and 1 of it. That is a deliberate raw
// quirk of op_055B, kept apart from the BGRA surface convention.
func FillPicture(p *Picture, frame, x, y, w, h int, color uint32) bool {
	f := p.Frame(frame)
	if f == nil || w <= 0 || h <= 0 {
		return false
	}
	r := RectOf(x, y, w, h).Clip(f.Width, f.Height)
	if r.IsEmpty() {
		return false
	}
	rowLen := f.Width * f.BPP
	scratch := make([]byte, rowLen)
	for yy := r.T; yy < r.B; yy++ {
		f.Rows[yy].nativeRowInto(scratch)
		if f.BPP == 4 {
			pattern := [4]byte{byte(color), byte(color >> 8), byte(color >> 16), byte(color >> 24)}
			for xx := r.L; xx < r.R; xx++ {
				o := xx * 4
				scratch[o] = pattern[0]
				scratch[o+1] = pattern[1]
				scratch[o+2] = pattern[2]
				scratch[o+3] = pattern[3]
			}
		} else {
			b0, b1, b2 := byte(color>>16), byte(color>>24), byte(color>>8)
			for xx := r.L; xx < r.R; xx++ {
				o := xx * 3
				scratch[o] = b0
				scratch[o+1] = b1
				scratch[o+2] = b2
			}
		}
		f.Rows[yy] = rowFromNative(f.Width, f.BPP, scratch)
	}
	return true
}

// DecodeS25Relocated reads rows already prepared in script memory.
func DecodeS25Relocated(data []byte, base uint32) (*Picture, error) {
	picture, _, err := decodePicture(data, base, false)
	return picture, err
}

// DecodeS25 reads an S25 file with the normal 04B0 load semantics.
func DecodeS25(data []byte) (*Picture, error) {
	picture, _, err := PrepareS25(data)
	return picture, err
}

// PrepareS25 returns the decoded view and the bytes 04B0 should copy to
// script memory before relocation. It clones incremental pictures so native
// predecoding cannot mutate buffers shared with the file cache.
func PrepareS25(data []byte) (*Picture, []byte, error) {
	if len(data) < 8 || binary.LittleEndian.Uint32(data) != 0x00353253 {
		return nil, nil, errors.New("render: not an S25 picture")
	}
	return decodePicture(data, 0, true)
}

// UpgradeRelocatedS25 prepares incremental rows from older snapshots that
// stored unprocessed bytes in script memory.
func UpgradeRelocatedS25(data []byte, base uint32) (*Picture, []byte, error) {
	return decodePicture(data, base, true)
}

func decodePicture(data []byte, base uint32, predecode bool) (*Picture, []byte, error) {
	if len(data) < 8 {
		return nil, nil, errors.New("render: S25 header too short")
	}
	count := int(binary.LittleEndian.Uint32(data[4:]))
	if count < 0 || count > 0x10000 || 8+count*4 > len(data) {
		return nil, nil, errors.New("render: S25 frame table out of range")
	}
	offset := func(pointer uint32) int { return int(int64(pointer) - int64(base)) }
	picture := &Picture{Frames: make([]*Frame, count)}
	if predecode {
		for i := range picture.Frames {
			frame := offset(binary.LittleEndian.Uint32(data[8+i*4:]))
			if frame > 0 && frame <= len(data)-0x14 && binary.LittleEndian.Uint32(data[frame+16:])&0x80000000 != 0 {
				data = bytes.Clone(data)
				break
			}
		}
	}
	for i := range picture.Frames {
		pointer := binary.LittleEndian.Uint32(data[8+i*4:])
		if pointer == 0 {
			continue
		}
		frameOffset := offset(pointer)
		if frameOffset < 0 || frameOffset > len(data)-0x14 {
			return nil, nil, fmt.Errorf("render: S25 frame %d out of range", i)
		}
		header := data[frameOffset:]
		width := int(int32(binary.LittleEndian.Uint32(header)))
		height := int(int32(binary.LittleEndian.Uint32(header[4:])))
		flags := binary.LittleEndian.Uint32(header[16:])
		if width <= 0 || width > 0x10000 || height <= 0 || height > 0x10000 || height > (len(header)-0x14)/4 {
			return nil, nil, fmt.Errorf("render: S25 frame %d has invalid size", i)
		}
		bpp := 3
		firstPointer := binary.LittleEndian.Uint32(header[0x14:])
		firstRow := offset(firstPointer)
		if firstPointer != 0 && firstRow >= 0 && firstRow <= len(data)-4 && binary.LittleEndian.Uint32(data[firstRow:])&0x80000000 != 0 {
			bpp = 4
		}
		frame := &Frame{
			Width: width, Height: height, BPP: bpp,
			OriginX: int(int32(binary.LittleEndian.Uint32(header[8:]))),
			OriginY: int(int32(binary.LittleEndian.Uint32(header[12:]))),
			Flags:   flags,
			Rows:    make([]Row, height),
		}
		for y := range frame.Rows {
			row := Row{Pixels: width, BPP: bpp}
			rowPointer := binary.LittleEndian.Uint32(header[0x14+y*4:])
			if rowPointer != 0 {
				var err error
				row.Data, err = readPictureRow(data, offset(rowPointer), base, width, predecode && flags&0x80000000 != 0)
				if err != nil {
					return nil, nil, fmt.Errorf("render: S25 frame %d row %d: %w", i, y, err)
				}
			}
			frame.Rows[y] = row
		}
		picture.Frames[i] = frame
	}
	return picture, data, nil
}

func readPictureRow(data []byte, offset int, base uint32, width int, predecode bool) ([]byte, error) {
	if offset < 0 || offset > len(data)-2 {
		return nil, errors.New("row pointer out of range")
	}
	rowLength := int(binary.LittleEndian.Uint16(data[offset:]))
	limit := len(data)
	if rowLength != 0 {
		// ReadRow allows 16 extra bytes. Script-made rows of length zero
		// instead terminate at their pixel count.
		limit = min(limit, offset+rowLength+16)
	}
	// The length word is at the row pointer. The first run starts just
	// after it, rounded up to an even absolute address.
	start := offset + 2 + ((int(base&1) + offset) & 1)
	if start > limit {
		return nil, errors.New("row header out of range")
	}
	runs := data[start:limit]
	cursor := runCursor{data: runs}
	for remaining := width; remaining > 0; {
		method, count, at, end, ok := cursor.next()
		if !ok {
			return nil, errors.New("invalid or truncated row run")
		}
		if predecode {
			switch method {
			case RunBGR, RunBGRA:
				step := 3
				if method == RunBGRA {
					step = 4
				}
				// Native predecoding writes this row once per reference.
				// Aliased rows observe the final result through Data.
				for k := at + step; k < end; k++ {
					runs[k] += runs[k-step]
				}
			}
		}
		remaining -= count
	}
	return runs[:cursor.off:cursor.off], nil
}

// DecodeS25RowCount returns the number of frames and the rows of frame 0 of
// an S25 header without decoding pixels. It is useful for a cache probe.
func DecodeS25RowCount(data []byte) (frames, width, height int, ok bool) {
	if len(data) < 8 || binary.LittleEndian.Uint32(data) != 0x00353253 {
		return 0, 0, 0, false
	}
	frames = int(binary.LittleEndian.Uint32(data[4:]))
	if frames <= 0 || 8+frames*4 > len(data) {
		return 0, 0, 0, false
	}
	frameOff := int(binary.LittleEndian.Uint32(data[8:]))
	if frameOff <= 0 || frameOff+8 > len(data) {
		return 0, 0, 0, false
	}
	width = int(int32(binary.LittleEndian.Uint32(data[frameOff:])))
	height = int(int32(binary.LittleEndian.Uint32(data[frameOff+4:])))
	return frames, width, height, true
}

// ReplaceNativePixels updates a span of a decoded frame row. Re-encode only
// when the row does not already have a private, per-pixel backing run.
func (r *Row) ReplaceNativePixels(x int, pixels []byte) {
	if r.BPP < 3 || x < 0 || x > r.Pixels || len(pixels) > (r.Pixels-x)*r.BPP {
		return
	}
	if r.owned {
		payload := len(r.Data)-r.Pixels*r.BPP
		copy(r.Data[payload+x*r.BPP:], pixels)
		return
	}
	native := r.NativePixels()
	copy(native[x*r.BPP:], pixels)
	*r = rowFromNative(r.Pixels, r.BPP, native)
}
