package gfx

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// decodePGDGE decodes a GE/PGD bitmap. Header words (little-endian):
//
//	0x04 offset x (i32)   0x08 offset y (i32)
//	0x0C width            0x10 height
//	0x14 cell width       0x18 cell height
//	0x1C method (u16)     0x20 unpacked payload size
//	0x28 payload
//
// method 3 is a row-predicted 24/32 bpp bitmap; methods 1 and 2 are LZ-packed
// planar BGRA or YUV-like data.
func decodePGDGE(data []byte) (DecodedImage, error) {
	if len(data) < 0x28 {
		return DecodedImage{}, errors.New("PGD/GE header truncated")
	}
	offsetX, err := readU32LE(data, 0x04)
	if err != nil {
		return DecodedImage{}, err
	}
	offsetY, err := readU32LE(data, 0x08)
	if err != nil {
		return DecodedImage{}, err
	}
	widthRaw, err := readU32LE(data, 0x0C)
	if err != nil {
		return DecodedImage{}, err
	}
	heightRaw, err := readU32LE(data, 0x10)
	if err != nil {
		return DecodedImage{}, err
	}
	cellWidth, err := readU32LE(data, 0x14)
	if err != nil {
		return DecodedImage{}, err
	}
	cellHeight, err := readU32LE(data, 0x18)
	if err != nil {
		return DecodedImage{}, err
	}
	method, err := readU16LE(data, 0x1C)
	if err != nil {
		return DecodedImage{}, err
	}
	unpackedSize, err := readU32LE(data, 0x20)
	if err != nil {
		return DecodedImage{}, err
	}
	if cellWidth < 1 {
		cellWidth = 1
	}
	if cellHeight < 1 {
		cellHeight = 1
	}

	width := int(widthRaw)
	height := int(heightRaw)
	var rgba []byte

	if method == 3 {
		stream := newGeStream(&byteCursor{data: data, pos: 0x28}, int(unpackedSize))
		var header [8]byte
		for i := range header {
			value, err := stream.read()
			if err != nil {
				return DecodedImage{}, err
			}
			header[i] = value
		}
		bpp := binary.LittleEndian.Uint16(header[2:4])
		width = int(binary.LittleEndian.Uint16(header[4:6]))
		height = int(binary.LittleEndian.Uint16(header[6:8]))
		pixelSize := 0
		switch bpp {
		case 24:
			pixelSize = 3
		case 32:
			pixelSize = 4
		default:
			return DecodedImage{}, fmt.Errorf("unsupported PGD/GE bpp %d", bpp)
		}
		length, err := boundedRGBALen(uint32(width), uint32(height))
		if err != nil {
			return DecodedImage{}, err
		}
		pixels := make([]byte, length)
		err = visitPalRows(stream, width, height, pixelSize, func(y int, row []byte) error {
			start := y * width * 4
			for x := 0; x < width; x++ {
				src := row[x*pixelSize:]
				dst := pixels[start+x*4:]
				// Stored BGR(A), emitted as RGBA.
				dst[0] = src[2]
				dst[1] = src[1]
				dst[2] = src[0]
				if pixelSize == 4 {
					dst[3] = src[3]
				} else {
					dst[3] = 255
				}
			}
			return nil
		})
		if err != nil {
			return DecodedImage{}, err
		}
		rgba = pixels
	} else {
		cursor := &byteCursor{data: data, pos: 0x28}
		unpacked, err := unpackGePre(cursor, int(unpackedSize))
		if err != nil {
			return DecodedImage{}, err
		}
		switch method {
		case 1:
			rgba, err = postProcessPlanesBGRAtoRGBA(unpacked)
		case 2:
			rgba, err = postProcessYUVLikeToRGBA(unpacked, width, height)
		default:
			return DecodedImage{}, fmt.Errorf("unsupported PGD/GE method %d", method)
		}
		if err != nil {
			return DecodedImage{}, err
		}
	}

	expected := uint64(width) * uint64(height) * 4
	if uint64(len(rgba)) != expected {
		return DecodedImage{}, fmt.Errorf("PGD/GE decoded size mismatch: got %d, expected %d", len(rgba), expected)
	}
	if cellWidth > uint32(width) {
		cellWidth = uint32(width)
	}
	if cellHeight > uint32(height) {
		cellHeight = uint32(height)
	}
	if cellWidth < 1 {
		cellWidth = 1
	}
	if cellHeight < 1 {
		cellHeight = 1
	}
	return DecodedImage{
		Width:      uint32(width),
		Height:     uint32(height),
		CellWidth:  cellWidth,
		CellHeight: cellHeight,
		OffsetX:    int32(offsetX),
		OffsetY:    int32(offsetY),
		RGBA:       rgba,
	}, nil
}

// decodePGD3Delta decodes a PGD3 patch: the base image is decoded first, then
// the LZ stream XORs a rectangular region into it. Header words are
// little-endian:
//
//	0x04 offset x (i16)   0x06 offset y (i16)
//	0x08 width (u16)     0x0A height (u16)   0x0C bpp (u16)
//	0x0E base resource name (NUL padded to 0x30)
//	0x30 unpacked size   0x34 packed size   0x38 packed stream
//
// The patch pixels are BGR(A); the XOR below maps them onto the base RGBA.
func decodePGD3Delta(data []byte, resolve func(name string) ([]byte, error)) (DecodedImage, error) {
	if len(data) < 0x38 {
		return DecodedImage{}, errors.New("PGD3 header truncated")
	}
	if resolve == nil {
		return DecodedImage{}, errors.New("PGD3 delta image requires a base-resource resolver")
	}
	offsetX, err := readU16LE(data, 0x04)
	if err != nil {
		return DecodedImage{}, err
	}
	offsetY, err := readU16LE(data, 0x06)
	if err != nil {
		return DecodedImage{}, err
	}
	width, err := readU16LE(data, 0x08)
	if err != nil {
		return DecodedImage{}, err
	}
	height, err := readU16LE(data, 0x0A)
	if err != nil {
		return DecodedImage{}, err
	}
	bpp, err := readU16LE(data, 0x0C)
	if err != nil {
		return DecodedImage{}, err
	}
	baseName, err := pgd3BaseName(data)
	if err != nil {
		return DecodedImage{}, err
	}
	unpackedSize, err := readU32LE(data, 0x30)
	if err != nil {
		return DecodedImage{}, err
	}
	packedSize, err := readU32LE(data, 0x34)
	if err != nil {
		return DecodedImage{}, err
	}
	dataEnd := uint64(0x38) + uint64(packedSize)
	if dataEnd > uint64(len(data)) {
		return DecodedImage{}, fmt.Errorf("PGD3 packed stream out of bounds: end %d, len %d", dataEnd, len(data))
	}

	pixelSize := 0
	switch bpp {
	case 24:
		pixelSize = 3
	case 32:
		pixelSize = 4
	default:
		return DecodedImage{}, fmt.Errorf("unsupported PGD3 bpp %d", bpp)
	}

	baseBytes, err := resolve(baseName)
	if err != nil {
		return DecodedImage{}, err
	}
	base, err := DecodeWithResolver(baseBytes, resolve)
	if err != nil {
		return DecodedImage{}, fmt.Errorf("PGD3 base %q decode failed: %w", baseName, err)
	}

	stream := newGeStream(&byteCursor{data: data[:dataEnd], pos: 0x38}, int(unpackedSize))
	if err := xorPGD3Stream(&base, int32(int16(offsetX)), int32(int16(offsetY)), int(width), int(height), pixelSize, stream); err != nil {
		return DecodedImage{}, err
	}
	return base, nil
}

func pgd3BaseName(data []byte) (string, error) {
	if len(data) < 0x30 {
		return "", errors.New("PGD3 base name out of bounds")
	}
	nameBytes := data[0x0E:0x30]
	end := len(nameBytes)
	for i, value := range nameBytes {
		if value == 0 {
			end = i
			break
		}
	}
	if end == 0 {
		return "", errors.New("PGD3 base name is empty")
	}
	return string(nameBytes[:end]), nil
}

func xorPGD3Stream(base *DecodedImage, offsetX, offsetY int32, width, height, pixelSize int, stream *geStream) error {
	if offsetX < 0 || offsetY < 0 || width == 0 || height == 0 {
		return errors.New("PGD3 invalid patch geometry")
	}
	x, y := int(offsetX), int(offsetY)
	if x+width > int(base.Width) || y+height > int(base.Height) {
		return errors.New("PGD3 patch exceeds base image")
	}
	return visitPalRows(stream, width, height, pixelSize, func(rowY int, row []byte) error {
		start := ((y+rowY)*int(base.Width) + x) * 4
		for i := 0; i < width; i++ {
			dst := base.RGBA[start+i*4:]
			patch := row[i*pixelSize:]
			dst[0] ^= patch[2]
			dst[1] ^= patch[1]
			dst[2] ^= patch[0]
			if pixelSize == 4 {
				dst[3] ^= patch[3]
			}
		}
		return nil
	})
}

// geStream is the LZ/repeat stream shared by GE and PGD3 payloads. A 12-bit
// back-reference distance is kept against a 4 KiB ring history so the stream
// never needs the full unpacked buffer.
type geStream struct {
	input    *byteCursor
	history  [4096]byte
	size     int
	produced int
	control  uint16
	run      int
	distance int
}

func newGeStream(input *byteCursor, size int) *geStream {
	return &geStream{input: input, size: size, control: 2}
}

func (s *geStream) read() (byte, error) {
	if s.produced >= s.size {
		return 0, errors.New("PGD unpacked stream exhausted")
	}
	for s.run == 0 {
		s.control >>= 1
		if s.control == 1 {
			value, err := s.input.readU8()
			if err != nil {
				return 0, err
			}
			s.control = uint16(value) | 0x100
		}
		if s.control&1 != 0 {
			raw, err := s.input.readU16()
			if err != nil {
				return 0, err
			}
			count := int(raw & 7)
			if raw&8 == 0 {
				value, err := s.input.readU8()
				if err != nil {
					return 0, err
				}
				count = (count << 8) | int(value)
			}
			s.run = count + 4
			s.distance = int(raw >> 4)
			if s.distance == 0 || s.distance > s.produced {
				return 0, errors.New("invalid PGD back-reference distance")
			}
		} else {
			value, err := s.input.readU8()
			if err != nil {
				return 0, err
			}
			s.run = int(value)
			s.distance = 0
		}
		if s.run > s.size-s.produced {
			return 0, errors.New("PGD token exceeds unpacked stream")
		}
	}
	var value byte
	if s.distance == 0 {
		read, err := s.input.readU8()
		if err != nil {
			return 0, err
		}
		value = read
	} else {
		value = s.history[(s.produced-s.distance)&4095]
	}
	s.history[s.produced&4095] = value
	s.produced++
	s.run--
	return value, nil
}

// unpackGePre expands an LZ stream into exactly unpackedSize bytes. Each
// control bit (LSB first, refilled from a byte with a sentinel 1 bit) selects
// either a back-reference or a literal run: a set bit reads a 16-bit token
// whose low 3 bits (plus an optional extra byte when bit 3 is clear) encode
// count-4 and whose high 12 bits are the distance; a clear bit reads a length
// byte followed by that many literal bytes.
func unpackGePre(input *byteCursor, unpackedSize int) ([]byte, error) {
	if unpackedSize < 0 || unpackedSize > maxRasterBytes {
		return nil, errors.New("PGD/GE unpacked size exceeds limit")
	}
	output := make([]byte, unpackedSize)
	dst := 0
	control := uint16(2)
	for dst < len(output) {
		control >>= 1
		if control == 1 {
			value, err := input.readU8()
			if err != nil {
				return nil, err
			}
			control = uint16(value) | 0x100
		}
		count := 0
		if control&1 != 0 {
			raw, err := input.readU16()
			if err != nil {
				return nil, err
			}
			count = int(raw & 7)
			if raw&8 == 0 {
				value, err := input.readU8()
				if err != nil {
					return nil, err
				}
				count = (count << 8) | int(value)
			}
			count += 4
			offset := int(raw >> 4)
			if offset == 0 || offset > dst {
				return nil, fmt.Errorf("invalid PGD/GE back-reference offset %d at %d", offset, dst)
			}
			if err := copyOverlapped(output, dst-offset, dst, count); err != nil {
				return nil, err
			}
		} else {
			value, err := input.readU8()
			if err != nil {
				return nil, err
			}
			count = int(value)
			if dst+count > len(output) {
				return nil, errors.New("PGD/GE input range out of bounds")
			}
			literal, err := input.readExact(count)
			if err != nil {
				return nil, err
			}
			copy(output[dst:dst+count], literal)
		}
		dst += count
	}
	return output, nil
}

// copyOverlapped copies byte by byte so LZ runs may overlap their source.
func copyOverlapped(output []byte, src, dst, count int) error {
	if dst+count < dst || dst+count > len(output) {
		return errors.New("PGD/GE overlap copy out of bounds")
	}
	for i := 0; i < count; i++ {
		output[dst+i] = output[src+i]
	}
	return nil
}

// postProcessPlanesBGRAtoRGBA interleaves four planes stored in A, R, G, B
// order into RGBA pixels.
func postProcessPlanesBGRAtoRGBA(input []byte) ([]byte, error) {
	if len(input)%4 != 0 {
		return nil, errors.New("PGD/GE method 1 payload is not four planes")
	}
	plane := len(input) / 4
	a := input[:plane]
	r := input[plane : plane*2]
	g := input[plane*2 : plane*3]
	b := input[plane*3:]
	output := make([]byte, 0, len(input))
	for i := 0; i < plane; i++ {
		output = append(output, r[i], g[i], b[i], a[i])
	}
	return output, nil
}

// postProcessYUVLikeToRGBA expands a 2x2-block YUV-like payload: two signed
// chroma deltas per block plus a luma byte for each of the four pixels.
func postProcessYUVLikeToRGBA(input []byte, width, height int) ([]byte, error) {
	if width%2 != 0 || height%2 != 0 {
		return nil, errors.New("PGD/GE method 2 dimensions must be even")
	}
	segment := width * height / 4
	if len(input) < segment*3 {
		return nil, errors.New("PGD/GE method 2 payload too short")
	}
	src0, src1, src2 := 0, segment, segment*2
	stride := width * 4
	output := make([]byte, stride*height)
	points := [4]int{0, 1, width, width + 1}
	for y := 0; y < height/2; y++ {
		for x := 0; x < width/2; x++ {
			if src0 >= len(input) || src1 >= len(input) {
				return nil, errors.New("PGD/GE method 2 payload too short")
			}
			i0 := int32(int8(input[src0]))
			i1 := int32(int8(input[src1]))
			bDelta := 226 * i0
			gDelta := -43*i0 - 89*i1
			rDelta := 179 * i1
			src0++
			src1++
			for _, point := range points {
				if src2+point >= len(input) {
					return nil, errors.New("PGD/GE method 2 payload too short")
				}
				base := int32(input[src2+point]) << 7
				px := ((y*2)*width + (x * 2) + point) * 4
				output[px] = clampU8((base + rDelta) >> 7)
				output[px+1] = clampU8((base + gDelta) >> 7)
				output[px+2] = clampU8((base + bDelta) >> 7)
				output[px+3] = 255
			}
			src2 += 2
		}
		src2 += width
	}
	return output, nil
}

func clampU8(value int32) byte {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return byte(value)
}

// visitPalRows expands row-predicted pixels. Every row starts with a control
// byte: bit 0 selects horizontal prediction from the previous pixel, bit 1
// selects vertical prediction from the previous row, otherwise a 2D
// (average) predictor is used. Each byte is a wrapped delta.
func visitPalRows(stream *geStream, width, height, pixelSize int, visit func(y int, row []byte) error) error {
	stride := width * pixelSize
	required := (uint64(stride) + 1) * uint64(height)
	if width == 0 || height == 0 || required > uint64(stream.size-stream.produced) {
		return errors.New("PGD row data out of bounds")
	}
	controls := make([]byte, height)
	for i := range controls {
		value, err := stream.read()
		if err != nil {
			return err
		}
		controls[i] = value
	}
	previous := make([]byte, stride)
	row := make([]byte, stride)
	for y, control := range controls {
		if control&1 == 0 && control&2 != 0 && y == 0 {
			return errors.New("PGD row references previous row before row 0")
		}
		for x := 0; x < stride; x++ {
			delta, err := stream.read()
			if err != nil {
				return err
			}
			switch {
			case control&1 != 0:
				if x < pixelSize {
					row[x] = delta
				} else {
					row[x] = row[x-pixelSize] - delta
				}
			case control&2 != 0:
				row[x] = previous[x] - delta
			case y == 0 || x < pixelSize:
				row[x] = delta
			default:
				value := byte((uint16(previous[x]) + uint16(row[x-pixelSize])) / 2)
				row[x] = value - delta
			}
		}
		if err := visit(y, row); err != nil {
			return err
		}
		row, previous = previous, row
	}
	for stream.produced < stream.size {
		if _, err := stream.read(); err != nil {
			return err
		}
	}
	return nil
}

// byteCursor is a bounds-checked reader over a byte slice.
type byteCursor struct {
	data []byte
	pos  int
}

func (c *byteCursor) readU8() (byte, error) {
	if c.pos >= len(c.data) {
		return 0, errors.New("PGD/GE input out of bounds")
	}
	value := c.data[c.pos]
	c.pos++
	return value, nil
}

func (c *byteCursor) readU16() (uint16, error) {
	value, err := readU16LE(c.data, c.pos)
	if err != nil {
		return 0, err
	}
	c.pos += 2
	return value, nil
}

func (c *byteCursor) readExact(count int) ([]byte, error) {
	if count < 0 || c.pos+count < c.pos || c.pos+count > len(c.data) {
		return nil, errors.New("PGD/GE input range out of bounds")
	}
	value := c.data[c.pos : c.pos+count]
	c.pos += count
	return value, nil
}
