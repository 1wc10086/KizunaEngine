package stage

import (
	"fmt"
	"image"
	"image/color"
)

// ActorCoverage fuses the old 24-bit RGB and mask surfaces at asset load. The
// masks in the game are grayscale but Marble supplied one byte per channel;
// averaging retains the intended opacity without baking the background in.
func ActorCoverage(src, mask image.Image) (image.Image, error) {
	bounds, mb := src.Bounds(), mask.Bounds()
	if mb.Size() != bounds.Size() {
		return nil, fmt.Errorf("marble: sprite and coverage sizes differ: %v vs %v", bounds, mb)
	}
	out := image.NewNRGBA(bounds)
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			px, py := x+bounds.Min.X, y+bounds.Min.Y
			r, g, b, _ := mask.At(x+mb.Min.X, y+mb.Min.Y).RGBA()
			a := uint8(((r >> 8) + (g >> 8) + (b >> 8)) / 3)
			c := color.NRGBAModel.Convert(src.At(px, py)).(color.NRGBA)
			c.A = uint8(uint16(c.A) * uint16(a) / 255)
			out.SetNRGBA(px, py, c)
		}
	}
	return out, nil
}
