// Package layers projects immutable sprite scenes into the C API draw list
// and its bitmap fallback. Brands own their layout, animation and input.
package layers

import (
	"image"

	"kizuna/enginego/core"
)

// Layer uses a source rectangle in texture-local coordinates. A zero source
// uses the entire image. Original menu sheets draw a cutout in place, not the
// whole hover image, so crop and destination clip are separate operations.
type Layer struct {
	Asset        string
	Source, Clip image.Rectangle
	X, Y, W, H   int
	Opacity      uint8
	Color        uint32
	Solid        bool
	FlipX, FlipY bool
}

func Sprite(name string, x, y int) Layer {
	return Layer{Asset: name, X: x, Y: y, Opacity: 255}
}

func Piece(name string, src image.Rectangle, x, y int) Layer {
	l := Sprite(name, x, y)
	l.Source = src
	return l
}

func Rect(rect image.Rectangle, argb uint32) Layer {
	return Layer{X: rect.Min.X, Y: rect.Min.Y, W: rect.Dx(), H: rect.Dy(), Opacity: 255, Color: argb, Solid: true}
}

// A Scene is cheap to copy into a save: it holds names and geometry, not the
// decoded images or an opaque pointer to a platform surface.
type Scene struct {
	Clear  uint32
	Layers []Layer
}

func (s Scene) Clone() Scene {
	s.Layers = append([]Layer(nil), s.Layers...)
	return s
}

func (s *Scene) Add(l Layer) {
	s.Layers = append(s.Layers, l)
}

func (s *Scene) Background(name string) {
	s.Layers = s.Layers[:0]
	if name != "" {
		s.Add(Sprite(name, 0, 0))
	}
}

// Frame is the visible projection at one instant. Text remains a separate
// overlay so revealing a glyph does not re-upload the background texture.
type Frame struct {
	Scene
	Text []core.TextRun
}

// EncodeBGRA converts at the upload boundary. image.Image.RGBA returns
// premultiplied components even for NRGBA, which is what the host expects.
func EncodeBGRA(dst []byte, src image.Image) int {
	r := src.Bounds()
	n := r.Dx() * r.Dy() * 4
	if len(dst) < n {
		return 0
	}
	switch m := src.(type) {
	case *image.RGBA:
		for y, at := 0, 0; y < r.Dy(); y++ {
			row := m.Pix[y*m.Stride : y*m.Stride+r.Dx()*4]
			for x := 0; x < len(row); x, at = x+4, at+4 {
				dst[at], dst[at+1], dst[at+2], dst[at+3] = row[x+2], row[x+1], row[x], row[x+3]
			}
		}
	case *image.NRGBA:
		for y, at := 0, 0; y < r.Dy(); y++ {
			row := m.Pix[y*m.Stride : y*m.Stride+r.Dx()*4]
			for x := 0; x < len(row); x, at = x+4, at+4 {
				a := uint32(row[x+3])
				dst[at], dst[at+1], dst[at+2], dst[at+3] = byte(uint32(row[x+2])*a/255), byte(uint32(row[x+1])*a/255), byte(uint32(row[x])*a/255), byte(a)
			}
		}
	default:
		at := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				r, g, b, a := src.At(x, y).RGBA()
				dst[at], dst[at+1], dst[at+2], dst[at+3] = byte(b>>8), byte(g>>8), byte(r>>8), byte(a>>8)
				at += 4
			}
		}
	}
	return n
}
