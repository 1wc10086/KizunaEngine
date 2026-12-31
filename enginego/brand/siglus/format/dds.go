// SPDX-License-Identifier: MPL-2.0

package format

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
)

// DecodeDDS decodes the top mip level of the BC1/BC2/BC3 textures supported by
// the reference runtime's image loader. Siglus has no PATNO cuts for DDS.
func DecodeDDS(src io.Reader) (*image.NRGBA, error) {
	var header [128]byte
	if _, err := io.ReadFull(src, header[:]); err != nil {
		return nil, fmt.Errorf("DDS header: %w", err)
	}
	u32 := binary.LittleEndian.Uint32
	const requiredFlags = uint32(0x1007)
	const validFlags = requiredFlags | 0x8 | 0x20000 | 0x80000 | 0x800000
	if string(header[:4]) != "DDS " || u32(header[4:8]) != 124 ||
		u32(header[8:12])&(requiredFlags|^validFlags) != requiredFlags ||
		u32(header[76:80]) != 32 || u32(header[80:84])&4 == 0 {
		return nil, fmt.Errorf("invalid DDS header")
	}
	width, height := u32(header[16:20]), u32(header[12:16])
	if width == 0 || height == 0 || width > 16384 || height > 16384 ||
		uint64(width)*uint64(height) > (64<<20)/4 {
		return nil, fmt.Errorf("DDS dimensions %dx%d exceed texture limit", width, height)
	}
	if width%4 != 0 || height%4 != 0 {
		return nil, fmt.Errorf("DDS dimensions %dx%d do not fit 4x4 blocks", width, height)
	}

	fourCC := string(header[84:88])
	if fourCC == "DX10" {
		var extension [20]byte
		if _, err := io.ReadFull(src, extension[:]); err != nil {
			return nil, fmt.Errorf("DDS DX10 header: %w", err)
		}
		format, dimension, flags := u32(extension[:4]), u32(extension[4:8]), u32(extension[8:12])
		if dimension < 2 || dimension > 4 || flags&^uint32(4) != 0 ||
			(dimension == 4 && u32(extension[12:16]) != 1) || u32(extension[16:20]) > 4 {
			return nil, fmt.Errorf("invalid DDS DX10 header")
		}
		switch format {
		case 70, 71, 72:
			fourCC = "DXT1"
		case 73, 74, 75:
			fourCC = "DXT3"
		case 76, 77, 78:
			fourCC = "DXT5"
		default:
			return nil, fmt.Errorf("unsupported DDS DXGI format %d", format)
		}
	}
	blockSize := 16
	switch fourCC {
	case "DXT1":
		blockSize = 8
	case "DXT3", "DXT5":
	default:
		return nil, fmt.Errorf("unsupported DDS format %q", fourCC)
	}
	w, h := int(width), int(height)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	row := make([]byte, w/4*blockSize)
	for y := 0; y < h; y += 4 {
		if _, err := io.ReadFull(src, row); err != nil {
			return nil, fmt.Errorf("DDS blocks at row %d: %w", y, err)
		}
		for x := 0; x < w; x += 4 {
			start := x / 4 * blockSize
			block := row[start : start+blockSize]
			palette, selectors := ddsColorBlock(block[blockSize-8:], blockSize == 8)
			alpha := ddsAlphaBlock(block, fourCC)
			for dy := 0; dy < 4; dy++ {
				for dx := 0; dx < 4; dx++ {
					i := uint(dy*4 + dx)
					pixel := palette[(selectors>>(2*i))&3]
					if blockSize == 16 {
						pixel.A = alpha[i]
					}
					dst.SetNRGBA(x+dx, y+dy, pixel)
				}
			}
		}
	}
	return dst, nil
}

func ddsColorBlock(block []byte, bc1 bool) ([4]color.NRGBA, uint32) {
	c0 := binary.LittleEndian.Uint16(block[:2])
	c1 := binary.LittleEndian.Uint16(block[2:4])
	a, b := ddsRGB565(c0), ddsRGB565(c1)
	palette := [4]color.NRGBA{a, b}
	if bc1 && c0 <= c1 {
		palette[2] = ddsMix(a, b, 1, 1)
		// image 0.24 decodes DXT1 as RGB; the fourth entry is opaque black.
		palette[3] = color.NRGBA{A: 255}
	} else {
		palette[2] = ddsMix(a, b, 2, 1)
		palette[3] = ddsMix(a, b, 1, 2)
	}
	return palette, binary.LittleEndian.Uint32(block[4:8])
}

func ddsRGB565(v uint16) color.NRGBA {
	r, g, b := (v>>11)*255/31, ((v>>5)&63)*255/63, (v&31)*255/31
	return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}

func ddsMix(a, b color.NRGBA, wA, wB int) color.NRGBA {
	mix := func(a, b uint8) uint8 {
		return uint8((int(a)*wA + int(b)*wB + 1) / (wA + wB))
	}
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
}

func ddsAlphaBlock(block []byte, fourCC string) (alpha [16]uint8) {
	switch fourCC {
	case "DXT3":
		bits := binary.LittleEndian.Uint64(block[:8])
		for i := range alpha {
			alpha[i] = uint8(bits>>(4*i)&15) * 17
		}
	case "DXT5":
		a, b := int(block[0]), int(block[1])
		palette := [8]uint8{block[0], block[1]}
		if a > b {
			for i := 1; i <= 6; i++ {
				palette[i+1] = uint8(((7-i)*a + i*b) / 7)
			}
		} else {
			for i := 1; i <= 4; i++ {
				palette[i+1] = uint8(((5-i)*a + i*b) / 5)
			}
			palette[7] = 255
		}
		bits := binary.LittleEndian.Uint64(block[:8]) >> 16
		for i := range alpha {
			alpha[i] = palette[(bits>>(3*i))&7]
		}
	}
	return alpha
}
