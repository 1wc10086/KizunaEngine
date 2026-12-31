package render

// This file gathers the small convenience names promised to the session
// integration layer. The core implementations live in surface.go, paint.go,
// picture.go, sprites.go and subpixel.go.

// Bytes returns the raw pixel buffer. It is the surface's backing storage,
// not a copy.
func (s *Surface) Bytes() []byte { return s.Pix }

// Pixels is an alias of Bytes.
func (s *Surface) Pixels() []byte { return s.Pix }

// PixelOffset returns the byte offset of (x,y), or -1 outside.
func (s *Surface) PixelOffset(x, y int) int { return s.Offset(x, y) }

// TakeDirty is an alias of TakeChangedArea.
func (s *Surface) TakeDirty() Rect { return s.TakeChangedArea() }

// ClonePixels returns a copy of the pixel buffer for a host upload.
func (s *Surface) ClonePixels() []byte {
	out := make([]byte, len(s.Pix))
	copy(out, s.Pix)
	return out
}

// Reset reinitialises the surface without necessarily allocating a new
// buffer. It keeps the old buffer when its capacity is large enough.
func (s *Surface) Reset(width, height, bpp int) {
	if width <= 0 || height <= 0 || (bpp != 3 && bpp != 4) {
		panic("render: invalid surface geometry")
	}
	stride := width * bpp
	s.Width, s.Height, s.BPP, s.Stride = width, height, bpp, stride
	if cap(s.Pix) >= stride*height {
		s.Pix = s.Pix[:stride*height]
		clear(s.Pix)
	} else {
		s.Pix = make([]byte, stride*height)
	}
	s.Text = s.Text[:0]
	s.Dirty.Reset()
}

// PackBGR packs blue, green and red into the low three bytes of a 0x00BBGGRR
// word; the alpha byte is zero.
func PackBGR(b, g, r byte) uint32 { return uint32(b) | uint32(g)<<8 | uint32(r)<<16 }

// PackBGRA packs blue, green, red and alpha.
func PackBGRA(b, g, r, a byte) uint32 {
	return uint32(b) | uint32(g)<<8 | uint32(r)<<16 | uint32(a)<<24
}

// UnpackBGR splits the low three bytes of a packed pixel.
func UnpackBGR(p uint32) (b, g, r byte) { return byte(p), byte(p >> 8), byte(p >> 16) }

// UnpackBGRA splits a packed four-byte pixel.
func UnpackBGRA(p uint32) (b, g, r, a byte) { return byte(p), byte(p >> 8), byte(p >> 16), byte(p >> 24) }

// Add is an alias of DirtyRegion.Mark.
func (d *DirtyRegion) Add(r Rect) { d.Mark(r) }

// Take returns the clipped union and resets the region.
func (d *DirtyRegion) Take(width, height int) Rect { return d.TakeChangedArea(width, height) }

// DrawSprite composes one entry into a 24-bit surface. It is a convenience
// wrapper over Compose; the list version is preferable for hot loops.
func DrawSprite(dst *Surface, sp *Sprite, clip *Rect) error {
	if sp == nil {
		return nil
	}
	return Compose(dst, []Sprite{*sp}, clip, nil)
}

// DrawSprite32 is FUN_004437C0 for an explicit sprite entry.
func DrawSprite32(dst *Picture, dstFrame int, sp *Sprite, scratch []byte) bool {
	if sp == nil {
		return false
	}
	return DrawPictureOverPicture(dst, dstFrame, sp.Picture, sp.Frame, sp.X, sp.Y, scratch)
}

// DrawFrame draws a frame at (x,y) without a blend. On a 24-bit surface the
// runs are walked directly; on a 32-bit surface the frame is materialised to
// BGRA and copied with alpha 255.
func DrawFrame(dst *Surface, f *Frame, x, y int) bool {
	if dst == nil || f == nil {
		return false
	}
	if dst.BPP == 3 {
		px := x + f.OriginX
		py := y + f.OriginY
		r := RectOf(px, py, f.Width, f.Height).Clip(dst.Width, dst.Height)
		if r.IsEmpty() {
			return false
		}
		skip := r.L - px
		visible := r.Width()
		for row := 0; row < r.Height(); row++ {
			index := (r.T - py) + row
			if index < 0 || index >= len(f.Rows) {
				break
			}
			dOff := (r.T+row)*dst.Stride + r.L*3
			drawRowRuns(dst.Pix[dOff:dOff+visible*3], &f.Rows[index], skip, visible, dOff, nil)
		}
		return true
	}
	pix := f.Materialize()
	if f.BPP != 4 {
		// Expand the 24-bit materialised frame to BGRA before blitting.
		wide := make([]byte, f.Width*f.Height*4)
		for i := 0; i < f.Width*f.Height; i++ {
			wide[i*4] = pix[i*3]
			wide[i*4+1] = pix[i*3+1]
			wide[i*4+2] = pix[i*3+2]
			wide[i*4+3] = 0xFF
		}
		pix = wide
	}
	// Materialize has no stride of its own; Blit wants a Surface. Build a
	// temporary view only when the destination is 32-bit.
	view := NewSurfaceStride(f.Width, f.Height, 4, f.Width*4)
	copy(view.Pix, pix)
	return Blit(dst, x+f.OriginX, y+f.OriginY, f.Width, f.Height, view, 0, 0)
}

// BlitFrameRegion copies a rectangle of a frame into a surface.
func BlitFrameRegion(dst *Surface, f *Frame, dstRect Rect, srcRect Rect) bool {
	if dst == nil || f == nil {
		return false
	}
	pix := f.Materialize()
	w := f.Width
	if f.BPP == 4 {
		view := NewSurfaceStride(f.Width, f.Height, 4, f.Width*4)
		copy(view.Pix, pix)
		return Blit(dst, dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height(), view, srcRect.L, srcRect.T)
	}
	view := NewSurfaceStride(f.Width, f.Height, 3, w*3)
	copy(view.Pix, pix)
	return Blit(dst, dstRect.L, dstRect.T, dstRect.Width(), dstRect.Height(), view, srcRect.L, srcRect.T)
}

// Subpixel32Rect is Subpixel32 with a source rectangle whose left and top are
// the source position.
func Subpixel32Rect(dst *Surface, dstRect Rect, src *Surface, srcRect Rect, opts SubpixelOptions, work ...*SubpixelWork) bool {
	return Subpixel32(dst, dstRect, src, srcRect.L, srcRect.T, opts, work...)
}
