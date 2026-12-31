package gfx

import "kizuna/enginego/brand/reallive/format"

// Surface is a minimal RGBA drawing surface, the local stand-in for the Rust
// reference's copy-on-write Surface. Pixels are 4 bytes per pixel, row-major,
// R, G, B, A.
//
// Only what the ported Graphics methods need is implemented: fill, a masked
// blit and a straight copy. The full compositor (transforms, blend modes,
// clipping) lives in the Rust reference and is reduced to DrawOps here.
type Surface struct {
	Width  int32
	Height int32
	RGBA   []byte
}

// NewSurface allocates a transparent surface.
func NewSurface(width, height int32) *Surface {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	return &Surface{
		Width:  width,
		Height: height,
		RGBA:   make([]byte, int(width)*int(height)*4),
	}
}

// Rect is the surface's full rectangle.
func (s *Surface) Rect() format.Rect {
	return format.NewRect(0, 0, s.Width, s.Height)
}

// Pixel returns the pixel at (x, y), or zero outside the surface.
func (s *Surface) Pixel(x, y int32) [4]uint8 {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return [4]uint8{}
	}
	at := (int(y)*int(s.Width) + int(x)) * 4
	return [4]uint8{s.RGBA[at], s.RGBA[at+1], s.RGBA[at+2], s.RGBA[at+3]}
}

// Fill paints a rectangle with a colour, blended by alpha.
func (s *Surface) Fill(area format.Rect, colour [4]uint8, alpha uint8) {
	area = area.Intersect(s.Rect())
	if area.Empty() {
		return
	}
	for y := area.Y; y < area.Bottom(); y++ {
		for x := area.X; x < area.Right(); x++ {
			at := (int(y)*int(s.Width) + int(x)) * 4
			if alpha == 255 {
				copy(s.RGBA[at:at+4], colour[:])
				continue
			}
			sourceAlpha := uint32(colour[3]) * uint32(alpha) / 255
			inverse := 255 - sourceAlpha
			for c := 0; c < 4; c++ {
				s.RGBA[at+c] = uint8((uint32(colour[c])*sourceAlpha +
					uint32(s.RGBA[at+c])*inverse) / 255)
			}
		}
	}
}

// BlitMask draws the source rectangle of an image at (dx, dy) using the
// image's alpha as a mask, scaled by alpha.
func (s *Surface) BlitMask(image format.Image, source format.Rect, dx, dy int32, alpha uint8) {
	source = source.Intersect(format.NewRect(0, 0, int32(image.Width), int32(image.Height)))
	if source.Empty() {
		return
	}
	for y := source.Y; y < source.Bottom(); y++ {
		for x := source.X; x < source.Right(); x++ {
			tx := dx + x - source.X
			ty := dy + y - source.Y
			if tx < 0 || ty < 0 || tx >= s.Width || ty >= s.Height {
				continue
			}
			srcAt := (int(y)*image.Width + int(x)) * 4
			if srcAt+3 >= len(image.Pixels) {
				continue
			}
			sourceAlpha := uint32(image.Pixels[srcAt+3]) * uint32(alpha) / 255
			if sourceAlpha == 0 {
				continue
			}
			dstAt := (int(ty)*int(s.Width) + int(tx)) * 4
			inverse := 255 - sourceAlpha
			for c := 0; c < 4; c++ {
				s.RGBA[dstAt+c] = uint8((uint32(image.Pixels[srcAt+c])*sourceAlpha +
					uint32(s.RGBA[dstAt+c])*inverse) / 255)
			}
		}
	}
}

// BlitCopy copies as much of source as fits, without scaling or blending.
func (s *Surface) BlitCopy(source *Surface) {
	if source == nil {
		return
	}
	width := source.Width
	if width > s.Width {
		width = s.Width
	}
	height := source.Height
	if height > s.Height {
		height = s.Height
	}
	for y := int32(0); y < height; y++ {
		from := int(y) * int(source.Width) * 4
		to := int(y) * int(s.Width) * 4
		copy(s.RGBA[to:to+int(width)*4], source.RGBA[from:from+int(width)*4])
	}
}

// cloneSurface deep-copies a surface. The Rust reference snapshots share
// copy-on-write handles; copying the pixels gives the same observable
// behaviour.
func cloneSurface(s *Surface) *Surface {
	if s == nil {
		return nil
	}
	return &Surface{
		Width:  s.Width,
		Height: s.Height,
		RGBA:   append([]byte(nil), s.RGBA...),
	}
}
