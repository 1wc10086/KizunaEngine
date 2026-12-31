package gfx

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// looksLikeTGA sniffs an 18-byte TGA header: type 2/3 (raw) or 10/11 (RLE),
// 8/24/32 bpp, optional color map field.
func looksLikeTGA(data []byte) bool {
	if len(data) < 18 {
		return false
	}
	colorMapType := data[1]
	imageType := data[2]
	width := binary.LittleEndian.Uint16(data[12:14])
	height := binary.LittleEndian.Uint16(data[14:16])
	bpp := data[16]
	return width != 0 &&
		height != 0 &&
		colorMapType <= 1 &&
		(imageType == 2 || imageType == 3 || imageType == 10 || imageType == 11) &&
		(bpp == 8 || bpp == 24 || bpp == 32)
}

// decodeTGA decodes uncompressed and RLE true-color/grayscale TGA. The
// descriptor bits 0x20/0x10 select top/right origin; default is bottom-left.
// Stored pixels are BGR(A), 8 bpp is grayscale, and output is RGBA.
func decodeTGA(data []byte) (DecodedImage, error) {
	if len(data) < 18 {
		return DecodedImage{}, errors.New("TGA header truncated")
	}
	idLen := int(data[0])
	colorMapType := data[1]
	imageType := data[2]
	colorMapLen := int(binary.LittleEndian.Uint16(data[5:7]))
	colorMapBPP := int(data[7])
	width := int(binary.LittleEndian.Uint16(data[12:14]))
	height := int(binary.LittleEndian.Uint16(data[14:16]))
	bpp := int(data[16])
	descriptor := data[17]
	if width == 0 || height == 0 {
		return DecodedImage{}, errors.New("TGA has empty dimensions")
	}
	if colorMapType != 0 {
		return DecodedImage{}, errors.New("TGA color maps are not supported")
	}
	pixelBytes := 0
	switch bpp {
	case 8:
		pixelBytes = 1
	case 24:
		pixelBytes = 3
	case 32:
		pixelBytes = 4
	default:
		return DecodedImage{}, fmt.Errorf("unsupported TGA bpp %d", bpp)
	}
	colorMapBytes := colorMapLen * ((colorMapBPP + 7) / 8)
	pos := 18 + idLen + colorMapBytes
	if pos > len(data) {
		return DecodedImage{}, errors.New("TGA data offset outside file")
	}
	pixelCount := width * height
	if _, err := boundedRGBALen(uint32(width), uint32(height)); err != nil {
		return DecodedImage{}, err
	}
	rgba := make([]byte, pixelCount*4)
	originTop := descriptor&0x20 != 0
	originRight := descriptor&0x10 != 0
	writePixel := func(index int, pixel []byte) {
		x := index % width
		y := index / width
		dstX := x
		if originRight {
			dstX = width - 1 - x
		}
		dstY := y
		if !originTop {
			dstY = height - 1 - y
		}
		dst := (dstY*width + dstX) * 4
		switch pixelBytes {
		case 1:
			gray := pixel[0]
			copy(rgba[dst:dst+4], []byte{gray, gray, gray, 255})
		case 3:
			copy(rgba[dst:dst+4], []byte{pixel[2], pixel[1], pixel[0], 255})
		case 4:
			copy(rgba[dst:dst+4], []byte{pixel[2], pixel[1], pixel[0], pixel[3]})
		}
	}

	switch imageType {
	case 2, 3:
		need := pixelCount * pixelBytes
		if pos+need > len(data) {
			return DecodedImage{}, errors.New("TGA pixel data truncated")
		}
		for index := 0; index < pixelCount; index++ {
			start := pos + index*pixelBytes
			writePixel(index, data[start:start+pixelBytes])
		}
	case 10, 11:
		index := 0
		for index < pixelCount {
			if pos >= len(data) {
				return DecodedImage{}, errors.New("TGA RLE packet header truncated")
			}
			header := data[pos]
			pos++
			count := int(header&0x7F) + 1
			if header&0x80 != 0 {
				if pos+pixelBytes > len(data) {
					return DecodedImage{}, errors.New("TGA RLE pixel truncated")
				}
				pixel := data[pos : pos+pixelBytes]
				pos += pixelBytes
				for i := 0; i < count; i++ {
					if index >= pixelCount {
						return DecodedImage{}, errors.New("TGA RLE packet overruns image")
					}
					writePixel(index, pixel)
					index++
				}
			} else {
				for i := 0; i < count; i++ {
					if index >= pixelCount {
						return DecodedImage{}, errors.New("TGA raw packet overruns image")
					}
					if pos+pixelBytes > len(data) {
						return DecodedImage{}, errors.New("TGA raw pixel truncated")
					}
					writePixel(index, data[pos:pos+pixelBytes])
					pos += pixelBytes
					index++
				}
			}
		}
	default:
		return DecodedImage{}, fmt.Errorf("unsupported TGA image type %d", imageType)
	}

	return DecodedImage{
		Width:      uint32(width),
		Height:     uint32(height),
		CellWidth:  uint32(width),
		CellHeight: uint32(height),
		RGBA:       rgba,
	}, nil
}
