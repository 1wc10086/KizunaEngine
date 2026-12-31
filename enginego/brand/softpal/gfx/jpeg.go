package gfx

import (
	"bytes"
	"image/color"
	"image/jpeg"
)

// decodeJPEG decodes JPEG through the standard library. Grayscale expands to
// opaque RGB and CMYK uses the SoftPAL ink formula ((255-C)*(255-K)/255)
// instead of Go's premultiplied color.CMYK conversion. Output alpha is opaque.
func decodeJPEG(data []byte) (DecodedImage, error) {
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return DecodedImage{}, err
	}
	rgbaLen, err := boundedRGBALen(uint32(config.Width), uint32(config.Height))
	if err != nil {
		return DecodedImage{}, err
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return DecodedImage{}, err
	}
	bounds := src.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width*height*4 != rgbaLen {
		return DecodedImage{}, errSizeMismatch
	}
	rgba := make([]byte, rgbaLen)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			dst := (y*width + x) * 4
			switch pixel := src.At(bounds.Min.X+x, bounds.Min.Y+y).(type) {
			case color.Gray:
				rgba[dst] = pixel.Y
				rgba[dst+1] = pixel.Y
				rgba[dst+2] = pixel.Y
			case color.CMYK:
				black := 255 - uint16(pixel.K)
				rgba[dst] = byte((255 - uint16(pixel.C)) * black / 255)
				rgba[dst+1] = byte((255 - uint16(pixel.M)) * black / 255)
				rgba[dst+2] = byte((255 - uint16(pixel.Y)) * black / 255)
			case color.YCbCr:
				r, g, b := color.YCbCrToRGB(pixel.Y, pixel.Cb, pixel.Cr)
				rgba[dst] = r
				rgba[dst+1] = g
				rgba[dst+2] = b
			default:
				converted := color.NRGBAModel.Convert(src.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
				rgba[dst] = converted.R
				rgba[dst+1] = converted.G
				rgba[dst+2] = converted.B
			}
			rgba[dst+3] = 255
		}
	}
	return DecodedImage{
		Width:      uint32(width),
		Height:     uint32(height),
		CellWidth:  uint32(width),
		CellHeight: uint32(height),
		RGBA:       rgba,
	}, nil
}
