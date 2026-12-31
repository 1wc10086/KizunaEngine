package resource

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"

	// Image formats the shipped MED graphic packs and loose files use. YB
	// images are decoded here; the other formats are standard so a loose
	// PNG/BMP/JPEG can still be handed to the stage without a second path.
	_ "image/jpeg"
	_ "image/png"

	"golang.org/x/image/bmp"
)

// DecodeImage decodes the stored image payloads found in these installs:
// YB/PRS (the only container in md_gra*.med), plus PNG/JPEG/BMP for loose
// files and future packs. Unrecognised data is rejected.
func DecodeImage(data []byte) (image.Image, error) {
	switch {
	case len(data) >= 2 && data[0] == 'Y' && data[1] == 'B':
		return decodeYB(data)
	case len(data) >= 8 && bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}):
		cfg, err := decodeConfig(data)
		if err != nil {
			return nil, err
		}
		if err := checkImageSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		img, err := pngDecode(data)
		if err != nil {
			return nil, fmt.Errorf("dxlib: PNG: %w", err)
		}
		return img, nil
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8:
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("dxlib: JPEG: %w", err)
		}
		return img, nil
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		cfg, err := bmp.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("dxlib: BMP header: %w", err)
		}
		if err := checkImageSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		img, err := bmp.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("dxlib: BMP: %w", err)
		}
		return img, nil
	}
	return nil, fmt.Errorf("dxlib: unrecognized image (%d bytes)", len(data))
}

// compiled indirection keeps the format imports in one place.
var (
	pngDecode = func(data []byte) (image.Image, error) {
		img, _, err := image.Decode(bytes.NewReader(data))
		return img, err
	}
	decodeConfig = func(data []byte) (image.Config, error) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		return cfg, err
	}
)

// decodeYB is the YB/PRS image format of GARbro's ImagePRS.cs. Header:
//
//	0  "YB"
//	2  flag (0x80 = row delta accumulation)
//	3  depth in bytes per pixel (3 = BGR, 4 = BGRA)
//	4  u32 packed bitstream length
//	12 u16 width, 14 u16 height
//
// The stream is a bit-coded LZ copy: a control byte's clear bit means a
// literal, while a set bit introduces a match/length. A 0x40 match uses the
// 256-entry length table, otherwise the length is a 4-bit field. A two-bit
// class below the length selects 1-, 2- or 3-byte back-references; the
// literal-run escape is class 3. Rows are XOR delta-coded pixel by pixel
// when flag bit 0x80 is set.
func decodeYB(data []byte) (image.Image, error) {
	if len(data) < 0x10 {
		return nil, errors.New("dxlib: YB header truncated")
	}
	depth := int(data[3])
	if depth != 3 && depth != 4 {
		return nil, fmt.Errorf("dxlib: unsupported YB depth %d", depth)
	}
	flag := data[2]
	width := int(binary.LittleEndian.Uint16(data[12:14]))
	height := int(binary.LittleEndian.Uint16(data[14:16]))
	if err := checkImageSize(width, height); err != nil {
		return nil, err
	}
	need := int64(width) * int64(height) * int64(depth)
	if need > maxImageBytes {
		return nil, errors.New("dxlib: YB raster exceeds budget")
	}
	packed := int64(binary.LittleEndian.Uint32(data[4:8]))
	if packed < 0 || packed > int64(len(data)-0x10) {
		// Trust the record size over a corrupt header, like the reference
		// reader which stops at the declared packed length.
		packed = int64(len(data) - 0x10)
	}
	out := make([]byte, int(need))
	remaining := packed
	pos := 0x10
	dst := 0
	bit := 0
	var ctl int
	for remaining > 0 && dst < len(out) {
		bit >>= 1
		if bit == 0 {
			if pos >= len(data) {
				break
			}
			ctl = int(data[pos])
			pos++
			remaining--
			bit = 0x80
		}
		if remaining <= 0 {
			break
		}
		if ctl&bit == 0 {
			if pos >= len(data) {
				break
			}
			out[dst] = data[pos]
			dst++
			pos++
			remaining--
			continue
		}
		if pos >= len(data) {
			break
		}
		b := int(data[pos])
		pos++
		remaining--
		length := 0
		shift := 0
		if b&0x80 != 0 {
			if remaining <= 0 || pos >= len(data) {
				break
			}
			shift = int(data[pos])
			pos++
			remaining--
			shift |= (b & 0x3F) << 8
			if b&0x40 != 0 {
				if remaining <= 0 || pos >= len(data) {
					break
				}
				offset := int(data[pos])
				pos++
				remaining--
				length = ybLengthTable[offset]
			} else {
				length = (shift & 0xF) + 3
				shift >>= 4
			}
		} else {
			length = b >> 2
			b &= 3
			if b == 3 {
				length += 9
				if pos+length > len(data) || dst+length > len(out) {
					break
				}
				copy(out[dst:dst+length], data[pos:pos+length])
				pos += length
				remaining -= int64(length)
				dst += length
				continue
			}
			shift = length
			length = b + 2
		}
		shift++
		if dst < shift {
			return nil, fmt.Errorf("dxlib: invalid YB back-reference at %d", dst)
		}
		if length > len(out)-dst {
			length = len(out) - dst
		}
		copyOverlapped(out, dst-shift, dst, length)
		dst += length
	}
	if dst != len(out) {
		return nil, fmt.Errorf("dxlib: YB stream truncated (%d/%d bytes)", dst, len(out))
	}
	if flag&0x80 != 0 {
		for i := depth; i < len(out); i++ {
			out[i] += out[i-depth]
		}
	}
	return ybPixels(depth, out, width, height), nil
}

// ybLengthTable is ImagePRS's 256-entry match length table.
var ybLengthTable = func() [256]int {
	var t [256]int
	for i := 0; i < 0xFE; i++ {
		t[i] = i + 3
	}
	t[0xFE] = 0x400
	t[0xFF] = 0x1000
	return t
}()

// copyOverlapped performs the byte-wise forward copy the reference decoder
// uses, so LZ matches may overlap their own output.
func copyOverlapped(dst []byte, src, at, count int) {
	for i := 0; i < count; i++ {
		dst[at+i] = dst[src+i]
	}
}

// ybPixels converts stored BGR/BGRA rows to image.NRGBA. The alpha channel is
// kept as stored: the shipped full-screen backgrounds are all-zero alpha (a
// deliberate dummy plane), while sprite parts carry real coverage. Callers
// that composite flat layers must treat a constant zero alpha plane as opaque
// (the stage layer does).
func ybPixels(depth int, pixels []byte, width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	if depth == 3 {
		for y := 0; y < height; y++ {
			src := pixels[y*width*3:]
			dst := img.Pix[y*img.Stride:]
			for x := 0; x < width; x++ {
				dst[x*4+0] = src[x*3+2]
				dst[x*4+1] = src[x*3+1]
				dst[x*4+2] = src[x*3+0]
				dst[x*4+3] = 0xFF
			}
		}
		return img
	}
	for y := 0; y < height; y++ {
		src := pixels[y*width*4:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < width; x++ {
			dst[x*4+0] = src[x*4+2]
			dst[x*4+1] = src[x*4+1]
			dst[x*4+2] = src[x*4+0]
			dst[x*4+3] = src[x*4+3]
		}
	}
	return img
}

func checkImageSize(width, height int) error {
	if width <= 0 || height <= 0 || width > maxImageDim || height > maxImageDim {
		return fmt.Errorf("dxlib: invalid image size %dx%d", width, height)
	}
	if int64(width)*int64(height) > maxImagePixels {
		return fmt.Errorf("dxlib: image %dx%d exceeds pixel budget", width, height)
	}
	return nil
}

// ImageNRGBA resolves name in the graphic packs and returns straight-alpha
// pixels suitable for the stage loader.
func (s *Set) ImageNRGBA(name string) (*image.NRGBA, error) {
	img, err := s.Image(name)
	if err != nil {
		return nil, err
	}
	if n, ok := img.(*image.NRGBA); ok {
		return n, nil
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst, nil
}

// Image resolves name in the graphic packs (then any pack, then loose files)
// and decodes it. BGR/BGRA byte order is converted to RGBA.
func (s *Set) Image(name string) (image.Image, error) {
	data, err := s.Read(Graphics, name)
	if err != nil {
		if !errors.Is(err, errNotFound) {
			return nil, err
		}
		if data, err = s.Read(Any, name); err != nil {
			return nil, err
		}
	}
	return DecodeImage(data)
}
