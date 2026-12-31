package render

import "encoding/binary"

// Surface is a top-down DIB in CPU memory, mirroring the engine's numbered
// surfaces (0x7DDF90 + n*0x2C) and the 32-bit pictures the layer opcodes draw
// into. Stride is the byte distance between rows; the default constructor uses
// Width*BPP, which is what CreateSurface does.
type Surface struct {
	Width  int
	Height int
	BPP    int // 3 (BGR) or 4 (BGRA)
	Stride int
	Pix    []byte

	// Text holds semantic records in this surface's coordinate system. It is
	// cleared with the pixels, so a reused surface does not carry text over.
	Text []TextRecord

	// Dirty accumulates the rectangles changed by the effect and draw helpers.
	Dirty DirtyRegion
}

// NewSurface makes a zeroed surface with pitch Width*bpp.
func NewSurface(width, height, bpp int) *Surface {
	if width <= 0 || height <= 0 {
		panic("render: surface dimensions must be positive")
	}
	if bpp != 3 && bpp != 4 {
		panic("render: surface must be 3 or 4 bytes per pixel")
	}
	return NewSurfaceStride(width, height, bpp, width*bpp)
}

// NewSurfaceStride makes a zeroed surface with an explicit row pitch. The
// pitch must be at least Width*bpp.
func NewSurfaceStride(width, height, bpp, stride int) *Surface {
	if width <= 0 || height <= 0 || (bpp != 3 && bpp != 4) || stride < width*bpp {
		panic("render: invalid surface geometry")
	}
	return &Surface{
		Width:  width,
		Height: height,
		BPP:    bpp,
		Stride: stride,
		Pix:    make([]byte, stride*height),
	}
}

// RowBytes returns Width*BPP, the meaningful part of each row.
func (s *Surface) RowBytes() int { return s.Width * s.BPP }

// Row returns the bytes of row y without its trailing stride padding. It
// panics when y is outside the surface.
func (s *Surface) Row(y int) []byte {
	if y < 0 || y >= s.Height {
		panic("render: row out of range")
	}
	start := y * s.Stride
	return s.Pix[start : start+s.RowBytes()]
}

// Offset returns the byte offset of pixel (x,y), or -1 when outside.
func (s *Surface) Offset(x, y int) int {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return -1
	}
	return y*s.Stride + x*s.BPP
}

// Pixel reads a pixel as blue, green, red, alpha. A 3-byte surface reports
// alpha 255. The boolean is false outside the surface.
func (s *Surface) Pixel(x, y int) (b, g, r, a byte, ok bool) {
	off := s.Offset(x, y)
	if off < 0 {
		return 0, 0, 0, 0, false
	}
	b = s.Pix[off]
	g = s.Pix[off+1]
	r = s.Pix[off+2]
	if s.BPP == 4 {
		a = s.Pix[off+3]
	} else {
		a = 255
	}
	return b, g, r, a, true
}

// SetPixel writes a pixel. The alpha byte is ignored on a 3-byte surface.
func (s *Surface) SetPixel(x, y int, b, g, r, a byte) {
	off := s.Offset(x, y)
	if off < 0 {
		return
	}
	s.Pix[off] = b
	s.Pix[off+1] = g
	s.Pix[off+2] = r
	if s.BPP == 4 {
		s.Pix[off+3] = a
	}
}

// Clear fills the whole surface with a colour and drops text. A 3-byte
// surface ignores alpha.
func (s *Surface) Clear(b, g, r, a byte) {
	if s.BPP == 4 {
		pattern := uint32(b) | uint32(g)<<8 | uint32(r)<<16 | uint32(a)<<24
		for off := 0; off+4 <= len(s.Pix); off += 4 {
			binary.LittleEndian.PutUint32(s.Pix[off:], pattern)
		}
	} else {
		row := s.Width * 3
		for off := 0; off < row; off += 3 {
			s.Pix[off] = b
			s.Pix[off+1] = g
			s.Pix[off+2] = r
		}
		for y := 1; y < s.Height; y++ {
			copy(s.Pix[y*s.Stride:y*s.Stride+row], s.Pix[:row])
		}
	}
	s.Text = s.Text[:0]
}

// FillRect overwrites a rectangle with a Color (0x00BBGGRR). A 32-bit
// surface's fourth byte is zero, as the engine's 04D8 writes it.
func (s *Surface) FillRect(r Rect, c Color) {
	s.FillRectA(r, c.Blue(), c.Green(), c.Red(), 0)
}

// FillRectA overwrites a rectangle with explicit bytes.
func (s *Surface) FillRectA(r Rect, b, g, rr, a byte) {
	r = r.Clip(s.Width, s.Height)
	if r.IsEmpty() {
		return
	}
	if s.BPP == 4 {
		pattern := uint32(b) | uint32(g)<<8 | uint32(rr)<<16 | uint32(a)<<24
		for y := r.T; y < r.B; y++ {
			off := y*s.Stride + r.L*4
			for x := r.L; x < r.R; x++ {
				binary.LittleEndian.PutUint32(s.Pix[off:], pattern)
				off += 4
			}
		}
	} else {
		for y := r.T; y < r.B; y++ {
			off := y*s.Stride + r.L*3
			for x := r.L; x < r.R; x++ {
				s.Pix[off] = b
				s.Pix[off+1] = g
				s.Pix[off+2] = rr
				off += 3
			}
		}
	}
}

// MarkDirty records the same rectangle the engine would invalidate.
func (s *Surface) MarkDirty(r Rect) {
	s.Dirty.Mark(r.Clip(s.Width, s.Height))
}

// TakeChangedArea returns the clipped dirty union and clears it.
func (s *Surface) TakeChangedArea() Rect {
	return s.Dirty.TakeChangedArea(s.Width, s.Height)
}

// AppendText appends semantic text records.
func (s *Surface) AppendText(records ...TextRecord) {
	s.Text = append(s.Text, records...)
}

// TakeText returns the text records and clears the list, so a reused surface
// does not emit the previous frame's text again.
func (s *Surface) TakeText() []TextRecord {
	records := s.Text
	s.Text = nil
	return records
}

// Blit copies a rectangle from src to this surface. The destination rectangle
// is clipped to this surface and the source rectangle follows the clipped
// destination, as BitBlt/FUN_00417900 do. Bytes-per-pixel are converted when
// they differ: going to 4 bytes sets alpha 255, going to 3 drops alpha.
func Blit(dst *Surface, x, y, w, h int, src *Surface, sx, sy int) bool {
	if w <= 0 || h <= 0 || src == nil {
		return false
	}
	r := RectOf(x, y, w, h)
	c := r.Clip(dst.Width, dst.Height)
	if c.IsEmpty() {
		return false
	}
	sx += c.L - r.L
	sy += c.T - r.T
	for row := 0; row < c.Height(); row++ {
		dy := c.T + row
		syRow := sy + row
		if syRow < 0 || syRow >= src.Height {
			continue
		}
		// Source columns actually covered, clipped to the source surface.
		sc0 := max(sx, 0)
		sc1 := min(sx+c.Width(), src.Width)
		if sc0 >= sc1 {
			continue
		}
		dx0 := c.L + (sc0 - sx)
		dxOff := dy*dst.Stride + dx0*dst.BPP
		sxOff := syRow*src.Stride + sc0*src.BPP
		n := sc1 - sc0
		if dst.BPP == src.BPP {
			copy(dst.Pix[dxOff:dxOff+n*dst.BPP], src.Pix[sxOff:sxOff+n*dst.BPP])
			continue
		}
		// Convert one pixel at a time. Both directions preserve the three
		// colour bytes and only invent/drop the alpha byte.
		if dst.BPP == 4 {
			for i := 0; i < n; i++ {
				dst.Pix[dxOff] = src.Pix[sxOff]
				dst.Pix[dxOff+1] = src.Pix[sxOff+1]
				dst.Pix[dxOff+2] = src.Pix[sxOff+2]
				dst.Pix[dxOff+3] = 0xFF
				dxOff += 4
				sxOff += 3
			}
		} else {
			for i := 0; i < n; i++ {
				dst.Pix[dxOff] = src.Pix[sxOff+1]
				dst.Pix[dxOff+1] = src.Pix[sxOff+2]
				dst.Pix[dxOff+2] = src.Pix[sxOff+3]
				dxOff += 3
				sxOff += 4
			}
		}
	}
	return true
}

// CopyRect is the same-surface rectangle copy (04E2) without conversion.
func CopyRect(dst *Surface, dstRect Rect, src *Surface, srcRect Rect) bool {
	return Blit(dst, dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height(), src, srcRect.L, srcRect.T)
}

// SamplePixel returns a pixel by coordinate, or zero outside. It is used by
// the stretch/rotate effects where the source coordinate is computed.
func SamplePixel(s *Surface, x, y int) uint32 {
	off := s.Offset(x, y)
	if off < 0 {
		return 0
	}
	if s.BPP == 4 {
		return binary.LittleEndian.Uint32(s.Pix[off:])
	}
	return uint32(s.Pix[off]) | uint32(s.Pix[off+1])<<8 | uint32(s.Pix[off+2])<<16
}

// StorePixel writes a packed pixel. For 3-byte surfaces the fourth byte is
// ignored.
func StorePixel(s *Surface, x, y int, pixel uint32) {
	off := s.Offset(x, y)
	if off < 0 {
		return
	}
	if s.BPP == 4 {
		binary.LittleEndian.PutUint32(s.Pix[off:], pixel)
		return
	}
	s.Pix[off] = byte(pixel)
	s.Pix[off+1] = byte(pixel >> 8)
	s.Pix[off+2] = byte(pixel >> 16)
}
