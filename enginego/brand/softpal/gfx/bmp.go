package gfx

import (
	"errors"
	"fmt"
	"math"
)

// decodeBMP ports the SoftPAL bitmap reader used by Mask/MaskNN.bmp
// transitions: uncompressed (BI_RGB) 1/4/8/24/32 bpp with a DIB header of at
// least 40 bytes. Palette and pixel bytes are BGR(A); the reserved fourth byte
// (including palette entries) becomes opaque alpha. Rows are bottom-up unless
// the height is negative.
func decodeBMP(data []byte) (DecodedImage, error) {
	pixelOffset, err := readU32LE(data, 10)
	if err != nil {
		return DecodedImage{}, err
	}
	dibSize, err := readU32LE(data, 14)
	if err != nil {
		return DecodedImage{}, err
	}
	if dibSize < 40 {
		return DecodedImage{}, fmt.Errorf("unsupported BMP DIB header size %d", dibSize)
	}
	headerEnd := uint64(14) + uint64(dibSize)
	if headerEnd > uint64(len(data)) || headerEnd > uint64(pixelOffset) {
		return DecodedImage{}, errors.New("truncated BMP header")
	}
	widthRaw, err := readU32LE(data, 18)
	if err != nil {
		return DecodedImage{}, err
	}
	heightRaw, err := readU32LE(data, 22)
	if err != nil {
		return DecodedImage{}, err
	}
	width := int32(widthRaw)
	signedHeight := int32(heightRaw)
	if width <= 0 || signedHeight == 0 || signedHeight == math.MinInt32 {
		return DecodedImage{}, errors.New("invalid BMP dimensions")
	}
	planes, err := readU16LE(data, 26)
	if err != nil {
		return DecodedImage{}, err
	}
	if planes != 1 {
		return DecodedImage{}, errors.New("invalid BMP plane count")
	}
	bppRaw, err := readU16LE(data, 28)
	if err != nil {
		return DecodedImage{}, err
	}
	bpp := int(bppRaw)
	compression, err := readU32LE(data, 30)
	if err != nil {
		return DecodedImage{}, err
	}
	if compression != 0 || !(bpp == 1 || bpp == 4 || bpp == 8 || bpp == 24 || bpp == 32) {
		return DecodedImage{}, fmt.Errorf("unsupported BMP encoding: %d bpp, compression %d", bpp, compression)
	}
	w := int(width)
	h := int(signedHeight)
	if signedHeight < 0 {
		h = -h
	}
	stride := (w*bpp + 31) / 32 * 4
	end := uint64(pixelOffset) + uint64(h)*uint64(stride)
	if end > uint64(len(data)) {
		return DecodedImage{}, errors.New("truncated BMP pixel array")
	}
	paletteEntries := 0
	if bpp <= 8 {
		used, err := readU32LE(data, 46)
		if err != nil {
			return DecodedImage{}, err
		}
		if used == 0 {
			paletteEntries = 1 << bpp
		} else {
			paletteEntries = int(used)
		}
	}
	paletteEnd := headerEnd + uint64(paletteEntries)*4
	if paletteEntries > 256 || paletteEnd > uint64(pixelOffset) {
		return DecodedImage{}, errors.New("truncated BMP palette")
	}
	if _, err := boundedRGBALen(uint32(w), uint32(h)); err != nil {
		return DecodedImage{}, err
	}
	rgba := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		rowY := y
		if signedHeight > 0 {
			rowY = h - 1 - y
		}
		row := data[int(pixelOffset)+rowY*stride:]
		for x := 0; x < w; x++ {
			var pixel []byte
			if bpp <= 8 {
				bit := x * bpp
				index := int(row[bit/8]>>(8-bpp-bit%8)) & (1<<bpp - 1)
				if index >= paletteEntries {
					return DecodedImage{}, errors.New("BMP palette index out of range")
				}
				start := int(headerEnd) + index*4
				pixel = data[start : start+4]
			} else {
				start := x * (bpp / 8)
				pixel = row[start : start+bpp/8]
			}
			dst := (y*w + x) * 4
			rgba[dst] = pixel[2]
			rgba[dst+1] = pixel[1]
			rgba[dst+2] = pixel[0]
			rgba[dst+3] = 255
		}
	}
	return DecodedImage{
		Width:      uint32(w),
		Height:     uint32(h),
		CellWidth:  uint32(w),
		CellHeight: uint32(h),
		RGBA:       rgba,
	}, nil
}
