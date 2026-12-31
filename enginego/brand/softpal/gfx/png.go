package gfx

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
)

// decodePNG decodes PNG through the standard library. Go's decoder expands
// palettes and low bit depths; 16-bit samples are narrowed to their high byte
// by the NRGBA conversion, matching the reference EXPAND|STRIP_16 transform.
// Samples keep straight alpha and no color management is applied.
func decodePNG(data []byte) (DecodedImage, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return DecodedImage{}, err
	}
	if _, err := boundedRGBALen(uint32(config.Width), uint32(config.Height)); err != nil {
		return DecodedImage{}, err
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return DecodedImage{}, err
	}
	bounds := src.Bounds()
	width := uint32(bounds.Dx())
	height := uint32(bounds.Dy())
	dst := image.NewNRGBA(image.Rect(0, 0, int(width), int(height)))
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
	return DecodedImage{
		Width:      width,
		Height:     height,
		CellWidth:  width,
		CellHeight: height,
		RGBA:       dst.Pix,
	}, nil
}
