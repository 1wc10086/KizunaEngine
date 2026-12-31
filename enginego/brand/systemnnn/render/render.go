// Package render ports SystemNNN's software rendering layer: 32-slot layer
// composition, the effect families and transition wipes. It is self-contained:
// textures are plain RGBA byte slices and surfaces are opaque RGB byte slices,
// so nothing here depends on the rest of the brand packages.
//
// Coordinates are top-left based. All pixel buffers are tightly packed
// (RGB: width*height*3, RGBA: width*height*4) with no padding.
package render

import (
	"errors"
)

const (
	// MaxDimension mirrors emberfall::render::max_dimension.
	MaxDimension = 8192
	// MaxPixels mirrors emberfall::render::max_pixels.
	MaxPixels = 16 * 1024 * 1024
)

// Point is a top-left based integer coordinate.
type Point struct{ X, Y int }

// Rect is a top-left based integer rectangle. Width and Height may be
// negative in script-supplied values; callers that draw reject non-positive
// extents exactly like the reference implementation.
type Rect struct{ X, Y, Width, Height int }

// Empty reports whether the rectangle has no positive area.
func (r Rect) Empty() bool { return r.Width <= 0 || r.Height <= 0 }

// Surface is an opaque RGB8 image with a top-left origin. The reference
// treats the unused high byte of the native screen as opaque, so there is no
// alpha channel here.
type Surface struct {
	Width, Height int
	RGB           []byte
}

// Valid reports whether the surface dimensions and buffer length agree and
// are inside the reference limits.
func (s *Surface) Valid() bool {
	return dimensions(s.Width, s.Height, len(s.RGB), 3)
}

// Resize reuses the backing buffer when possible and zero-fills it.
func (s *Surface) Resize(width, height int) {
	if width < 0 || height < 0 {
		width, height = 0, 0
	}
	size := width * height * 3
	s.Width, s.Height = width, height
	if cap(s.RGB) < size {
		s.RGB = make([]byte, size)
		return
	}
	s.RGB = s.RGB[:size]
	clear(s.RGB)
}

// ResizeRaw resizes without clearing, for callers that overwrite every pixel.
func (s *Surface) ResizeRaw(width, height int) {
	size := width * height * 3
	s.Width, s.Height = width, height
	if cap(s.RGB) < size {
		s.RGB = make([]byte, size)
		return
	}
	s.RGB = s.RGB[:size]
}

// Clone returns a deep copy.
func (s Surface) Clone() Surface {
	rgb := make([]byte, len(s.RGB))
	copy(rgb, s.RGB)
	return Surface{Width: s.Width, Height: s.Height, RGB: rgb}
}

// Texture is a loaded picture. Script rectangles address the original canvas,
// while RGBA only stores the visible content region (Width x
// Height), starting at (ContentX, ContentY) in canvas space. HasMask
// says whether the alpha byte is meaningful; when false the RGB bytes are the
// picture and the first texel is the colour key.
type Texture struct {
	Name, Source              string
	CanvasWidth, CanvasHeight int
	ContentX, ContentY        int
	Width, Height             int
	RGBA                      []byte
	HasMask                   bool
}

// Content returns the visible region as a rectangle in canvas coordinates.
func (t *Texture) Content() Rect {
	return Rect{X: t.ContentX, Y: t.ContentY, Width: t.Width, Height: t.Height}
}

// PixelWidth is the row stride of RGBA. In this port the pixel storage always
// covers exactly the content rectangle.
func (t *Texture) PixelWidth() int { return t.Width }

// PixelHeight is the number of rows in RGBA.
func (t *Texture) PixelHeight() int { return t.Height }

// RGBAImage is a straight (non-premultiplied) RGBA8 image.
type RGBAImage struct {
	Width, Height int
	RGBA          []byte
}

// BlendProfile selects one of the two upstream alpha-mix formulas. They are
// not Android SRC_OVER and differ by one rounding step for alpha < 255.
type BlendProfile int

const (
	// BlendSource32Mmx is the 32-bit MMX profile: per-channel shifted products.
	BlendSource32Mmx BlendProfile = iota
	// BlendSource64Cpp is the 64-bit C++ profile: one widened multiply-add.
	BlendSource64Cpp
)

// Blit errors mirror the reference Status enum.
var (
	// ErrInvalidImage means the source or destination buffer does not match
	// its declared dimensions.
	ErrInvalidImage = errors.New("render: invalid image")
	// ErrInvalidRectangle means the source rectangle leaves the source image.
	ErrInvalidRectangle = errors.New("render: invalid rectangle")
	// ErrInvalidProfile means the blend profile is not one of the two known
	// upstream profiles.
	ErrInvalidProfile = errors.New("render: invalid blend profile")
)

func dimensions(width, height, bytes, channels int) bool {
	return width > 0 && height > 0 && width <= MaxDimension && height <= MaxDimension &&
		int64(width)*int64(height) <= MaxPixels &&
		int64(width)*int64(height)*int64(channels) == int64(bytes)
}

// Blit composites an RGBA source rectangle onto an opaque RGB surface.
// All validation finishes before any write. The source rectangle must lie
// inside the source image; destination edges clip it. Zero area is valid.
// There is no scaling or aliasing.
func Blit(source RGBAImage, destination *Surface, rect Rect, origin Point, profile BlendProfile) error {
	if profile != BlendSource32Mmx && profile != BlendSource64Cpp {
		return ErrInvalidProfile
	}
	if !dimensions(source.Width, source.Height, len(source.RGBA), 4) ||
		!dimensions(destination.Width, destination.Height, len(destination.RGB), 3) {
		return ErrInvalidImage
	}
	if rect.X < 0 || rect.Y < 0 || rect.Width < 0 || rect.Height < 0 ||
		uint64(uint32(rect.X))+uint64(uint32(rect.Width)) > uint64(source.Width) ||
		uint64(uint32(rect.Y))+uint64(uint32(rect.Height)) > uint64(source.Height) {
		return ErrInvalidRectangle
	}
	dx, dy := int64(origin.X), int64(origin.Y)
	firstX := max64(0, -dx)
	firstY := max64(0, -dy)
	afterX := min64(int64(rect.Width), int64(destination.Width)-dx)
	afterY := min64(int64(rect.Height), int64(destination.Height)-dy)
	if firstX >= afterX || firstY >= afterY {
		return nil
	}
	width := int(afterX-firstX)
	sourceStride, destStride := source.Width*4, destination.Width*3
	srcAt := (rect.Y+int(firstY))*sourceStride + (rect.X+int(firstX))*4
	dstAt := (origin.Y+int(firstY))*destStride + (origin.X+int(firstX))*3
	for y := firstY; y < afterY; y++ {
		src := source.RGBA[srcAt : srcAt+width*4]
		dst := destination.RGB[dstAt : dstAt+width*3]
		blendRow(dst, src, profile)
		srcAt += sourceStride
		dstAt += destStride
	}
	return nil
}

// Row-local cursors keep address arithmetic outside the pixel loop. Opaque
// stretches occur frequently inside DWQ portraits as well as background images.
func blendRow(dst, src []byte, profile BlendProfile) {
	for len(src) >= 4 {
		alpha := uint(src[3])
		switch alpha {
		case 0:
		case 255:
			pixels := 1
			for at := 7; at < len(src) && src[at] == 255; at += 4 {
				pixels++
			}
			copyOpaqueRow(dst, src, pixels)
			src, dst = src[pixels*4:], dst[pixels*3:]
			continue
		default:
			remain := 256 - alpha
			srcPixel, dstPixel := src[:3], dst[:3]
			if profile == BlendSource32Mmx {
				for channel := range dstPixel {
					dstPixel[channel] = byte((uint(srcPixel[channel])*alpha)>>8 +
						(uint(dstPixel[channel])*remain)>>8)
				}
			} else {
				for channel := range dstPixel {
					dstPixel[channel] = byte((uint(srcPixel[channel])*alpha + uint(dstPixel[channel])*remain) >> 8)
				}
			}
		}
		src, dst = src[4:], dst[3:]
	}
}

// blitTexture is Blit over a texture's content pixels: the rectangle is in
// content coordinates (as produced by picture's fast path).
func blitTexture(destination *Surface, t *Texture, rect Rect, origin Point, profile BlendProfile) error {
	return Blit(RGBAImage{Width: t.PixelWidth(), Height: t.PixelHeight(), RGBA: t.RGBA},
		destination, rect, origin, profile)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func clampIntRange(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func clampF(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
