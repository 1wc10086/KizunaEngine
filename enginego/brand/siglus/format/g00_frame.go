// SPDX-License-Identifier: MPL-2.0

package format

import "fmt"

// G00Frame stores straight BGRA for script pixel queries and texture baking.
// Width and Height describe the display rectangle. The original cut size is
// available separately because OBJECT.GET_SIZE reads the untrimmed dimensions.
type G00Frame struct {
	Width, Height                 int
	OriginalWidth, OriginalHeight int
	CenterX, CenterY               int
	Pixels                         []byte
}

// StorageBytes measures the underlying file or decompressed chip storage
// retained by the album, to let the resource cache account for both.
func (g *G00) StorageBytes() int {
	return g.storageBytes
}

// DecodeFrame materializes a single PATNO texture. The album owns the chip
// table so selecting another pattern can reuse the same decompressed archive.
func (g *G00) DecodeFrame(index int) (G00Frame, error) {
	if index < 0 || index >= len(g.Cuts) {
		return G00Frame{}, fmt.Errorf("g00: pattern %d out of range", index)
	}
	cut := &g.Cuts[index]
	if cut.Width == 0 {
		return G00Frame{Width: 1, Height: 1, Pixels: make([]byte, 4)}, nil
	}
	w := int64(cut.DispRight) - int64(cut.DispLeft)
	h := int64(cut.DispBottom) - int64(cut.DispTop)
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 || w*h > (64<<20)/4 {
		return G00Frame{}, ErrG00BadSize
	}
	f := G00Frame{
		Width: int(w), Height: int(h),
		OriginalWidth: int(cut.Width), OriginalHeight: int(cut.Height),
		CenterX: int(cut.CenterX) - int(cut.DispLeft),
		CenterY: int(cut.CenterY) - int(cut.DispTop),
	}
	var dec Decoder
	if g.Type != G00Type2 {
		pixels, err := cut.Chips[0].DecodeBGRA(&dec)
		f.Pixels = pixels
		return f, err
	}
	f.Pixels = make([]byte, int(w*h)*4)
	for i := range cut.Chips {
		chip := &cut.Chips[i]
		x := int64(chip.X) - int64(cut.DispLeft)
		y := int64(chip.Y) - int64(cut.DispTop)
		if x < 0 || y < 0 || x+int64(chip.Width) > w || y+int64(chip.Height) > h {
			return G00Frame{}, fmt.Errorf("g00: chip %d outside pattern %d display rectangle", i, index)
		}
		pixels, err := chip.DecodeBGRA(&dec)
		if err != nil {
			return G00Frame{}, err
		}
		// C_d3d_texture::load_g00_cut copies whole chip rows, including
		// transparent pixels. Blending overlapping chips changes the cut.
		stride := int(chip.Width) * 4
		for row := 0; row < int(chip.Height); row++ {
			d := ((int(y)+row)*f.Width + int(x)) * 4
			copy(f.Pixels[d:d+stride], pixels[row*stride:(row+1)*stride])
		}
	}
	return f, nil
}
