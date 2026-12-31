// Image decoding for Marble archives.
//
// PRS (YB) and YP loaders are Go ports of GARbro's
// ArcFormats/Marble/ImagePRS.cs and ArcFormats/Marble/ImageYP.cs:
//
//	Copyright (C) 2015-2017 by morkt, MIT license (see NOTICE in this directory).
//
// mg_gra entries are zlib streams wrapping a BMP. Loose graphics may be YB
// (PRS), YP, zlib BMP, or plain BMP/PNG; DecodeImage sniffs rather than
// trusting the archive name extension alone.
package resource

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"

	"golang.org/x/image/bmp"
)

// Texture limits mirror the renderer's CAPI budget: 64 MiB RGBA, 16384 px per
// axis, with our own 8192 px cap for Marble-era art.
const (
	maxImageDim    = 8192
	maxImageBytes  = 64 << 20
	maxDecodeDepth = 3
	maxUnpackBytes = 64 << 20
)

// DecodeImage decodes image bytes found in mg_gra or loose on disk.
func DecodeImage(data []byte) (image.Image, error) {
	return decodeImage(data, 0)
}

func decodeImage(data []byte, depth int) (image.Image, error) {
	if len(data) == 0 {
		return nil, errors.New("marble: empty image")
	}
	if depth > maxDecodeDepth {
		return nil, errors.New("marble: image nesting too deep")
	}
	// mg_gra packs entries as zlib streams around BMP payloads.
	if len(data) >= 2 && data[0] == 0x78 {
		reader, err := zlib.NewReader(bytes.NewReader(data))
		if err == nil {
			defer reader.Close()
			unpacked, err := io.ReadAll(io.LimitReader(reader, maxUnpackBytes+1))
			if err != nil {
				return nil, fmt.Errorf("marble: inflate image: %w", err)
			}
			if len(unpacked) > maxUnpackBytes {
				return nil, errors.New("marble: inflated image exceeds budget")
			}
			if len(unpacked) > 0 {
				return decodeImage(unpacked, depth+1)
			}
		}
	}
	if len(data) >= 2 && data[0] == 'Y' && data[1] == 'B' {
		return decodeYB(data)
	}
	if len(data) >= 2 && data[0] == 'Y' && data[1] == 'P' {
		return decodeYP(data, depth+1)
	}
	// PNG first: the session's synthetic fixtures and loose conversions use it.
	if len(data) >= 8 && string(data[1:4]) == "PNG" {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("marble: PNG header: %w", err)
		}
		if err := checkImageSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		return png.Decode(bytes.NewReader(data))
	}
	if len(data) >= 18 && data[0] == 'B' && data[1] == 'M' {
		cfg, err := bmp.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("marble: BMP header: %w", err)
		}
		if err := checkImageSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		return bmp.Decode(bytes.NewReader(data))
	}
	// Last resort: loose BMPs may lack a sane file header but still decode;
	// DecodeConfig still gates the allocation.
	if cfg, err := bmp.DecodeConfig(bytes.NewReader(data)); err == nil {
		if err := checkImageSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		if img, err := bmp.Decode(bytes.NewReader(data)); err == nil {
			return img, nil
		}
	}
	return nil, fmt.Errorf("marble: unrecognized image (%d bytes)", len(data))
}

func checkImageSize(width, height int) error {
	if width <= 0 || height <= 0 || width > maxImageDim || height > maxImageDim {
		return fmt.Errorf("marble: invalid image size %dx%d", width, height)
	}
	if int64(width)*int64(height) > maxImageBytes/4 {
		return fmt.Errorf("marble: image %dx%d exceeds texture budget", width, height)
	}
	return nil
}

// decodeYB is the PRS-style Marble image: 16-byte header
//
//	0 YB, 2 flag, 3 depth (3=RGB, 4=RGBA/BGRA),
//	4 packed size, 12 width, 14 height
//
// followed by a bitstream with LZ copies and delta (XOR-accumulated) rows.
func decodeYB(data []byte) (image.Image, error) {
	if len(data) < 0x10 {
		return nil, errors.New("marble: YB header truncated")
	}
	depth := int(data[3])
	if depth != 3 && depth != 4 {
		return nil, fmt.Errorf("marble: unsupported YB depth %d", depth)
	}
	flag := data[2]
	width := int(binary.LittleEndian.Uint16(data[12:14]))
	height := int(binary.LittleEndian.Uint16(data[14:16]))
	if err := checkImageSize(width, height); err != nil {
		return nil, err
	}
	need := int64(width) * int64(height) * int64(depth)
	if need > maxImageBytes {
		return nil, errors.New("marble: YB pixel data exceeds budget")
	}
	out := make([]byte, int(need))
	packed := int64(binary.LittleEndian.Uint32(data[4:8]))
	if packed <= 0 || packed > int64(len(data)-0x10) {
		packed = int64(len(data) - 0x10)
	}
	lengthTable := prsLengthTable()
	dst := 0
	remaining := int(packed)
	pos := 0x10
	bit := 0
	ctl := 0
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
			shift |= (b & 0x3f) << 8
			if b&0x40 != 0 {
				if remaining <= 0 || pos >= len(data) {
					break
				}
				offset := int(data[pos])
				pos++
				remaining--
				length = lengthTable[offset]
			} else {
				length = (shift & 0xf) + 3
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
				remaining -= length
				dst += length
				continue
			}
			shift = length
			length = b + 2
		}
		shift++
		if dst < shift {
			return nil, errors.New("marble: invalid YB back-reference")
		}
		if length > len(out)-dst {
			length = len(out) - dst
		}
		copyOverlapped(out, dst-shift, dst, length)
		dst += length
	}
	// Actual archives must fill the declared raster; a short stream is corrupt
	// and must not be presented as a partially decoded image.
	if dst != len(out) {
		return nil, fmt.Errorf("marble: YB stream truncated (%d/%d bytes)", dst, len(out))
	}
	if flag&0x80 != 0 {
		for i := depth; i < len(out); i++ {
			out[i] += out[i-depth]
		}
	}
	return rgbaFrom(depth, out, width, height), nil
}

func prsLengthTable() [256]int {
	var table [256]int
	for i := 0; i < 0xfe; i++ {
		table[i] = i + 3
	}
	table[0xfe] = 0x400
	table[0xff] = 0x1000
	return table
}

// copyOverlapped reproduces GameRes.Utility.Binary.CopyOverlapped: a byte-wise
// forward copy so LZ matches may overlap their own output.
func copyOverlapped(dst []byte, src, at, count int) {
	for i := 0; i < count; i++ {
		dst[at+i] = dst[src+i]
	}
}

// decodeYP is DarkNiteSystem's YP predecessor, as in ImageYP.cs: 24-bit
// unpacked and packed sizes, then an LZ stream whose output is a BMP.
func decodeYP(data []byte, depth int) (image.Image, error) {
	if len(data) < 8 {
		return nil, errors.New("marble: YP header truncated")
	}
	unpacked := int(data[2]) | int(data[3])<<8 | int(data[4])<<16
	if unpacked <= 0 || unpacked > maxUnpackBytes {
		return nil, fmt.Errorf("marble: invalid YP unpacked size %d", unpacked)
	}
	payload, err := ypUnpack(data[8:], unpacked)
	if err != nil {
		return nil, err
	}
	if len(payload) >= 18 && payload[0] == 'B' && payload[1] == 'M' {
		cfg, err := bmp.DecodeConfig(bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("marble: YP BMP header: %w", err)
		}
		if err := checkImageSize(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		return bmp.Decode(bytes.NewReader(payload))
	}
	if depth > maxDecodeDepth {
		return nil, errors.New("marble: YP payload nesting too deep")
	}
	if img, err := decodeImage(payload, depth); err == nil {
		return img, nil
	}
	return nil, errors.New("marble: YP payload is not a BMP")
}

var ypCountTable = [16]int{3, 4, 5, 6, 7, 8, 9, 0xA, 0xB, 0xC, 0xE, 0x10, 0x18, 0x20, 0x40, 0x80}

func ypUnpack(input []byte, unpacked int) ([]byte, error) {
	output := make([]byte, unpacked)
	frame := make([]byte, 0x4000)
	dst := 0
	ctlBits := 0
	ctlMask := 0
	framePos := 0
	pos := 0
	for dst < unpacked {
		if ctlMask == 0 {
			if pos >= len(input) {
				break
			}
			ctlBits = int(input[pos])
			pos++
			ctlMask = 0x80
		}
		if ctlBits&ctlMask != 0 {
			if pos+2 > len(input) {
				return nil, errors.New("marble: truncated YP match")
			}
			lo := input[pos]
			hi := input[pos+1]
			pos += 2
			count := ypCountTable[lo&0xF]
			if count > unpacked-dst {
				count = unpacked - dst
			}
			offset := int(hi)<<4 | int(lo)>>4
			src := framePos - offset
			for i := 0; i < count; i++ {
				v := frame[src&0x3FFF]
				output[dst] = v
				dst++
				frame[framePos&0x3FFF] = v
				framePos++
				src++
			}
		} else {
			if pos >= len(input) {
				break
			}
			v := input[pos]
			pos++
			output[dst] = v
			dst++
			frame[framePos&0x3FFF] = v
			framePos++
		}
		ctlMask >>= 1
	}
	if dst != unpacked {
		return nil, fmt.Errorf("marble: YP stream truncated (%d/%d bytes)", dst, unpacked)
	}
	return output, nil
}

// rgbaFrom converts packed BGR/BGRA. Mono-constant dummy alpha is opaque;
// a real fourth channel stays straight until texture upload premultiplies it.
func rgbaFrom(depth int, pixels []byte, width, height int) image.Image {
	if depth == 3 {
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			src := pixels[y*width*3:]
			for x := 0; x < width; x++ {
				o := img.PixOffset(x, y)
				img.Pix[o+0] = src[x*3+2]
				img.Pix[o+1] = src[x*3+1]
				img.Pix[o+2] = src[x*3+0]
				img.Pix[o+3] = 0xFF
			}
		}
		return img
	}
	dummy := pixels[3] != 0xFF
	if dummy {
		for i := 7; i < len(pixels); i += 4 {
			if pixels[i] != pixels[3] {
				dummy = false
				break
			}
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		src := pixels[y*width*4:]
		for x := 0; x < width; x++ {
			o := img.PixOffset(x, y)
			img.Pix[o+0] = src[x*4+2]
			img.Pix[o+1] = src[x*4+1]
			img.Pix[o+2] = src[x*4+0]
			a := src[x*4+3]
			if dummy {
				a = 0xFF
			}
			img.Pix[o+3] = a
		}
	}
	return img
}

var ErrImageNotFound = errors.New("marble: no image")

// Set.Image resolves name in the graphic group and returns raw pixels; B*/M*
// sprite-mask pairing is merged by the session (stage.Coverage).
func (s *Set) Image(name string) (image.Image, error) {
	arc, item := s.findArchive(Graphic, name)
	if item == nil {
		arc, item = s.findArchive(Any, name)
	}
	if item == nil {
		return nil, fmt.Errorf("%w %q", ErrImageNotFound, name)
	}
	data, err := s.Read(arc.group, item.Name)
	if err != nil {
		return nil, err
	}
	return DecodeImage(data)
}
