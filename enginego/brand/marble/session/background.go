package session

import (
	"fmt"
	"image"
	"image/draw"
	"strings"

	"kizuna/enginego/brand/marble/stage"
)

const backgroundSourcePrefix = "#marble:bg-source:"

// _BGSET and _SPRSET share the label/part grammar, but not their pixel
// layout. The background base fills the stage from its left half; subsequent
// pieces are color/coverage pairs in the two halves of a single asset.
func (s *Session) compositeBackground(key string) (image.Image, error) {
	parts := s.backgroundSets[strings.ToUpper(key)]
	if len(parts) == 0 {
		return nil, fmt.Errorf("marble: missing _BGSET background %q", key)
	}
	// Cache the undecorated sources separately from actor textures; a file
	// reused by two expressions should not be decompressed twice.
	base, err := s.render.Image(backgroundSourcePrefix + parts[0].Asset)
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, stage.Width, stage.Height))
	draw.Draw(out, out.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds().Intersect(image.Rectangle{Max: base.Bounds().Size()}), base, base.Bounds().Min, draw.Over)
	for _, part := range parts[1:] {
		sheet, err := s.render.Image(backgroundSourcePrefix + part.Asset)
		if err != nil {
			return nil, err
		}
		if err := blendBackground(out, sheet, part.At); err != nil {
			return nil, fmt.Errorf("marble: _BGSET %s, part %s: %w", key, part.Asset, err)
		}
	}
	return out, nil
}

func blendBackground(dst *image.RGBA, sheet image.Image, at image.Point) error {
	// The native bitmap merge blends each BGR channel with the corresponding
	// coverage byte. Collapsing the RGB mask to alpha changes colored edges.
	b := sheet.Bounds()
	w := b.Dx() / 2
	if w == 0 || b.Dx() != 2*w {
		return fmt.Errorf("invalid color/coverage sheet %v", b)
	}
	for y := max(0, at.Y); y < min(dst.Bounds().Max.Y, at.Y+b.Dy()); y++ {
		for x := max(0, at.X); x < min(dst.Bounds().Max.X, at.X+w); x++ {
			sx, sy := x-at.X+b.Min.X, y-at.Y+b.Min.Y
			r, g, b, _ := sheet.At(sx, sy).RGBA()
			mr, mg, mb, _ := sheet.At(sx+w, sy).RGBA()
			i := dst.PixOffset(x, y)
			dst.Pix[i] = blendCoverage(dst.Pix[i], r, mr)
			dst.Pix[i+1] = blendCoverage(dst.Pix[i+1], g, mg)
			dst.Pix[i+2] = blendCoverage(dst.Pix[i+2], b, mb)
		}
	}
	return nil
}

func blendCoverage(base byte, color, mask uint32) byte {
	coverage := mask >> 8
	if coverage == 0 {
		return base
	}
	return byte(((color>>8)*coverage + uint32(base)*(255-coverage)) >> 8)
}
