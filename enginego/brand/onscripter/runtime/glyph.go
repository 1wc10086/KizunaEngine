package runtime

import (
	"image"
	"os"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"kizuna/enginego/core"
)

const glyphCacheBytes = 8 << 20

type glyphKey struct {
	character rune
	size      int
}

type glyphMask struct {
	surface *Surface
	offset  image.Point
}

type glyphRenderer struct {
	source *opentype.Font
	faces  map[int]font.Face
	masks  map[glyphKey]glyphMask
	bytes  int
}

// loadGlyphRenderer uses the same game font as Yuri. The existing host text
// runs are the fallback for loose projects that ship without a font.
func (e *Engine) loadGlyphRenderer() {
	var data []byte
	if filepath.IsAbs(e.FontFile) {
		data, _ = os.ReadFile(e.FontFile)
	} else if e.Script.Reader != nil {
		data = e.Script.Reader.ReadFile(e.FontFile)
	}
	if len(data) != 0 {
		e.glyphs = newGlyphRenderer(data)
		if e.glyphs == nil {
			core.Logf("onscripter: could not load game font %s", e.FontFile)
		}
	}
}

func newGlyphRenderer(data []byte) *glyphRenderer {
	collection, err := opentype.ParseCollection(data)
	if err != nil || collection.NumFonts() == 0 {
		return nil
	}
	source, err := collection.Font(0)
	if err != nil {
		return nil
	}
	return &glyphRenderer{
		source: source,
		faces:  make(map[int]font.Face),
		masks:  make(map[glyphKey]glyphMask),
	}
}

func (r *glyphRenderer) glyph(character rune, size int) (glyphMask, bool) {
	if size < 1 || size > 512 {
		return glyphMask{}, false
	}
	key := glyphKey{character, size}
	if mask, ok := r.masks[key]; ok {
		return mask, true
	}
	face := r.faces[size]
	if face == nil {
		var err error
		face, err = opentype.NewFace(r.source, &opentype.FaceOptions{
			Size: float64(size), DPI: 72, Hinting: font.HintingNone,
		})
		if err != nil {
			return glyphMask{}, false
		}
		if len(r.faces) >= 24 {
			for _, old := range r.faces {
				_ = old.Close()
			}
			clear(r.faces)
		}
		r.faces[size] = face
	}
	metrics := face.Metrics()
	// Yuri centers the font's measured line height within the requested size.
	baseline := metrics.Ascent.Ceil() - (metrics.Height.Ceil()-size)/2
	bounds, alpha, origin, _, ok := face.Glyph(fixed.P(0, baseline), character)
	if !ok {
		bounds, alpha, origin, _, _ = face.Glyph(fixed.P(0, baseline), '\uFFFD')
	}
	mask := glyphMask{offset: bounds.Min}
	if alpha != nil && !bounds.Empty() {
		mask.surface = NewTransparentSurface(bounds.Dx(), bounds.Dy())
		// Glyph's mask aliases the face's work buffer. Copy it once so later
		// glyphs, sprite cells and pages can reuse the immutable coverage.
		for y := 0; y < bounds.Dy(); y++ {
			for x := 0; x < bounds.Dx(); x++ {
				_, _, _, a := alpha.At(origin.X+x, origin.Y+y).RGBA()
				mask.surface.Pix[y*bounds.Dx()+x] = (a >> 8) << 24
			}
		}
	}
	cost := 64
	if mask.surface != nil {
		cost += len(mask.surface.Pix) * 4
	}
	if r.bytes+cost > glyphCacheBytes {
		clear(r.masks)
		r.bytes = 0
	}
	r.masks[key] = mask
	r.bytes += cost
	return mask, true
}

func (e *Engine) drawRasterGlyph(dst *Surface, cache *Animation, info *Font, rgb [3]uint8, mask glyphMask, xy [2]int, clip *Rect, rotate bool) Rect {
	maskSurface := mask.surface
	if maskSurface == nil {
		return Rect{}
	}
	rect := Rect{
		X: xy[0] + mask.offset.X, Y: xy[1] + mask.offset.Y,
		W: maskSurface.W, H: maskSurface.H,
	}
	if rotate {
		rect.W, rect.H = rect.H, rect.W
		rect.X += (info.FontSizeXY[0] - rect.W) / 2
	}
	if clip == nil && cache != nil && cache.TransMode == TransString {
		cell := Rect{W: cache.Pos.W, H: cache.Pos.H}
		clip = &cell
	}
	blend := func(at Rect, color [3]uint8) {
		if cache != nil {
			cache.BlendText(maskSurface, at.X, at.Y, color, clip, rotate)
		}
		if dst != nil {
			e.AlphaBlendText(dst, at, maskSurface, color, clip, rotate)
		}
	}
	if info.IsShadow {
		if e.RenderFontOutline {
			shade := [3]uint8{}
			if max(rgb[0], rgb[1], rgb[2]) < 0x80 {
				shade = [3]uint8{255, 255, 255}
			}
			for y := -1; y <= 1; y++ {
				for x := -1; x <= 1; x++ {
					if x != 0 || y != 0 {
						at := rect
						at.X += x
						at.Y += y
						blend(at, shade)
					}
				}
			}
		} else {
			at := rect
			at.X += e.ShadeDistance[0]
			at.Y += e.ShadeDistance[1]
			blend(at, [3]uint8{})
		}
	}
	blend(rect, rgb)
	return rect
}
