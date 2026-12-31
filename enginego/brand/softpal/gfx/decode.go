// Package gfx decodes SoftPAL image resources: GE/PGD bitmaps, PGD3 delta
// images, TGA, BMP, PNG and JPEG.
//
// Every decoder returns straight-alpha RGBA pixels in [r, g, b, a] byte order,
// row-major, matching the reference SoftPAL engine implementation.
package gfx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// DecodedImage is a decoded image. RGBA is row-major [r, g, b, a] with
// straight (non-premultiplied) alpha. CellWidth/CellHeight describe the
// sprite grid cell; OffsetX/OffsetY are the placement offset in pixels.
type DecodedImage struct {
	Width, Height         uint32
	CellWidth, CellHeight uint32
	OffsetX, OffsetY      int32
	RGBA                  []byte
}

// maxRasterBytes bounds the final decoded RGBA image (256 MiB).
const maxRasterBytes = 256 * 1024 * 1024

// boundedRGBALen validates width*height*4 and returns it as an int.
func boundedRGBALen(width, height uint32) (int, error) {
	length := uint64(width) * uint64(height) * 4
	if length == 0 || length > maxRasterBytes {
		return 0, errors.New("image dimensions exceed decoded size limit")
	}
	return int(length), nil
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

var errSizeMismatch = errors.New("decoded image size mismatch")

// Decode decodes an image resource. PGD3 delta images need a base resource
// resolver and therefore fail here; use DecodeWithResolver for those.
func Decode(data []byte) (DecodedImage, error) {
	if bytes.HasPrefix(data, pngSignature) {
		return decodePNG(data)
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return decodeJPEG(data)
	}
	if bytes.HasPrefix(data, []byte("BM")) {
		return decodeBMP(data)
	}
	if len(data) >= 0x20 && bytes.HasPrefix(data, []byte("GE ")) {
		return decodePGDGE(data)
	}
	if len(data) >= 0x38 && bytes.HasPrefix(data, []byte("PGD3")) {
		return DecodedImage{}, errors.New("PGD3 delta image requires a base-resource resolver")
	}
	if looksLikeTGA(data) {
		return decodeTGA(data)
	}
	return DecodedImage{}, errors.New("unsupported image signature")
}

// DecodeWithResolver decodes an image, resolving PGD3 delta bases through
// resolve (which receives the base resource name stored in the header).
func DecodeWithResolver(data []byte, resolve func(name string) ([]byte, error)) (DecodedImage, error) {
	if len(data) >= 0x38 && bytes.HasPrefix(data, []byte("PGD3")) {
		return decodePGD3Delta(data, resolve)
	}
	return Decode(data)
}

// The reference SoftPAL headers and stream words are little-endian.
func readU16LE(data []byte, offset int) (uint16, error) {
	if offset < 0 || offset+2 > len(data) {
		return 0, fmt.Errorf("u16 read out of bounds at 0x%X", offset)
	}
	return binary.LittleEndian.Uint16(data[offset:]), nil
}

func readU32LE(data []byte, offset int) (uint32, error) {
	if offset < 0 || offset+4 > len(data) {
		return 0, fmt.Errorf("u32 read out of bounds at 0x%X", offset)
	}
	return binary.LittleEndian.Uint32(data[offset:]), nil
}
