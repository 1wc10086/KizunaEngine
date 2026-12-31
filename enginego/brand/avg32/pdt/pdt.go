// Package pdt 解码 AVG32 的 PDT10/PDT11 位图（对应 Rust crates/avg32/src/pdt.rs）。
//
// PDT 是 AVG32 的图片格式：PDT10 是 BGR 像素 + 可选 8 位掩码，PDT11 是
// 调色板索引图 + 可选掩码。颜色流本身是 AVG32 的 LZ 变体，但 token 语义与
// PACL 的 PACK 流不同（PDT10 的长度/距离基数不同，PDT11 的距离来自 16 项表），
// 所以这里各自实现，不能共用一个解压器。
package pdt

import (
	"errors"
	"fmt"
)

// Image 是解码后的位图：RGBA8，颜色已经按掩码预乘，掩码存成 alpha。
type Image struct {
	Width   uint32
	Height  uint32
	RGBA    []byte
	HasMask bool
}

var (
	errShortHeader = errors.New("avg32: PDT file is smaller than its header")
	errBadMagic    = errors.New("avg32: expected PDT10 or PDT11 magic")
	errSize        = errors.New("avg32: PDT header size does not match input")
	errMaskOffset  = errors.New("avg32: PDT mask offset is outside input")
)

// Decode 解码一份 PDT 文件。
func Decode(bytes []byte) (Image, error) {
	if len(bytes) < 0x20 {
		return Image{}, errShortHeader
	}
	kind := string(bytes[:5])
	if kind != "PDT10" && kind != "PDT11" {
		return Image{}, errBadMagic
	}
	if int(readU32(bytes, 8)) != len(bytes) {
		return Image{}, errSize
	}
	width := readU32(bytes, 0x0c)
	height := readU32(bytes, 0x10)
	pixels64 := uint64(width) * uint64(height)
	if pixels64 > uint64(int(^uint(0)>>1)) || pixels64 > 1<<30 {
		return Image{}, errors.New("avg32: PDT dimensions overflow")
	}
	pixels := int(pixels64)
	maskAt := int(readU32(bytes, 0x1c))
	if maskAt != 0 && (maskAt < 0x20 || maskAt > len(bytes)) {
		return Image{}, errMaskOffset
	}

	var rgba []byte
	var err error
	if kind == "PDT10" {
		colourEnd := len(bytes)
		if maskAt != 0 {
			colourEnd = maskAt
		}
		rgba, err = decodePDT10Colours(bytes[0x20:colourEnd], pixels)
	} else {
		rgba, err = decodePDT11Colours(bytes, pixels, maskAt)
	}
	if err != nil {
		return Image{}, err
	}

	if maskAt != 0 {
		alpha, err := unpackMask(bytes[maskAt:], pixels)
		if err != nil {
			return Image{}, err
		}
		for i := 0; i < pixels; i++ {
			rgba[i*4+3] = alpha[i]
		}
	}
	return Image{Width: width, Height: height, RGBA: rgba, HasMask: maskAt != 0}, nil
}

// decodePDT10Colours 展开 BGR 三通道 LZ 流。
//
// token：低 4 位 +1 是复制的**像素**数，高 12 位 +1 是回退的**像素**距离；
// 与 PACL 的字节级 LZ 不同，这里所有计数都以 3 字节像素为单位。
func decodePDT10Colours(input []byte, pixels int) ([]byte, error) {
	at := 0
	bgr := make([]byte, 0, pixels*3)
	for len(bgr) < pixels*3 {
		flags, err := next(input, &at, "PDT10 flags")
		if err != nil {
			return nil, err
		}
		for bit := 0; bit < 8 && len(bgr) < pixels*3; bit++ {
			if flags&(0x80>>bit) != 0 {
				for i := 0; i < 3; i++ {
					literal, err := next(input, &at, "PDT10 literal")
					if err != nil {
						return nil, err
					}
					bgr = append(bgr, literal)
				}
			} else {
				lo, err := next(input, &at, "PDT10 match")
				if err != nil {
					return nil, err
				}
				hi, err := next(input, &at, "PDT10 match")
				if err != nil {
					return nil, err
				}
				token := uint16(lo) | uint16(hi)<<8
				count := int(token&0x0f) + 1
				distance := int(token>>4) + 1
				if distance*3 > len(bgr) {
					return nil, errors.New("avg32: PDT10 match refers before image start")
				}
				for i := 0; i < count && len(bgr) < pixels*3; i++ {
					src := len(bgr) - distance*3
					bgr = append(bgr, bgr[src], bgr[src+1], bgr[src+2])
				}
			}
		}
	}
	rgba := make([]byte, 0, pixels*4)
	for i := 0; i+2 < len(bgr); i += 3 {
		rgba = append(rgba, bgr[i+2], bgr[i+1], bgr[i], 255)
	}
	return rgba, nil
}

// decodePDT11Colours 把索引流经调色板展开成 RGBA。
//
// 调色板在 0x20（每色 4 字节 BGRA 顺序），0x420 起的 16 个 u32 是索引压缩流
// 的回退距离表。
func decodePDT11Colours(bytes []byte, pixels, maskAt int) ([]byte, error) {
	if len(bytes) < 0x460 {
		return nil, errors.New("avg32: PDT11 file is smaller than palette/index tables")
	}
	colourEnd := len(bytes)
	if maskAt != 0 {
		colourEnd = maskAt
	}
	if colourEnd < 0x460 {
		return nil, errors.New("avg32: PDT11 colour stream overlaps its header")
	}
	var table [16]uint32
	for index := range table {
		table[index] = readU32(bytes, 0x420+index*4)
	}
	indices, err := unpackPDT11Indices(bytes[0x460:colourEnd], pixels, table)
	if err != nil {
		return nil, err
	}
	rgba := make([]byte, 0, pixels*4)
	for _, index := range indices {
		colour := readU32(bytes, 0x20+int(index)*4)
		rgba = append(rgba, byte(colour>>16), byte(colour>>8), byte(colour), 255)
	}
	return rgba, nil
}

// unpackPDT11Indices 展开 8 位索引流：标志位 1 = 字面索引；
// 0 = 单字节 token：高 4 位 +2 是长度，低 4 位查距离表。
func unpackPDT11Indices(input []byte, pixels int, table [16]uint32) ([]byte, error) {
	at := 0
	output := make([]byte, 0, pixels)
	for len(output) < pixels {
		flags, err := next(input, &at, "PDT11 flags")
		if err != nil {
			return nil, err
		}
		for bit := 0; bit < 8 && len(output) < pixels; bit++ {
			if flags&(0x80>>bit) != 0 {
				literal, err := next(input, &at, "PDT11 literal")
				if err != nil {
					return nil, err
				}
				output = append(output, literal)
			} else {
				token, err := next(input, &at, "PDT11 match")
				if err != nil {
					return nil, err
				}
				count := int(token>>4) + 2
				distance := int(table[token&0x0f])
				if distance == 0 || distance > len(output) {
					return nil, errors.New("avg32: PDT11 match refers before image start")
				}
				for i := 0; i < count && len(output) < pixels; i++ {
					output = append(output, output[len(output)-distance])
				}
			}
		}
	}
	return output, nil
}

// unpackMask 展开 8 位掩码流：标志位 1 = 字面值；
// 0 = 两字节 token：长度 = 低字节 + 2，距离 = 高字节 + 1。
func unpackMask(input []byte, pixels int) ([]byte, error) {
	at := 0
	output := make([]byte, 0, pixels)
	for len(output) < pixels {
		flags, err := next(input, &at, "PDT mask flags")
		if err != nil {
			return nil, err
		}
		for bit := 0; bit < 8 && len(output) < pixels; bit++ {
			if flags&(0x80>>bit) != 0 {
				literal, err := next(input, &at, "PDT mask literal")
				if err != nil {
					return nil, err
				}
				output = append(output, literal)
			} else {
				low, err := next(input, &at, "PDT mask match")
				if err != nil {
					return nil, err
				}
				high, err := next(input, &at, "PDT mask match")
				if err != nil {
					return nil, err
				}
				count := int(low) + 2
				distance := int(high) + 1
				if distance > len(output) {
					return nil, errors.New("avg32: PDT mask match refers before output start")
				}
				for i := 0; i < count && len(output) < pixels; i++ {
					output = append(output, output[len(output)-distance])
				}
			}
		}
	}
	return output, nil
}

func next(input []byte, at *int, what string) (byte, error) {
	if *at >= len(input) {
		return 0, fmt.Errorf("avg32: truncated %s", what)
	}
	value := input[*at]
	*at = *at + 1
	return value, nil
}

func readU32(bytes []byte, at int) uint32 {
	if at < 0 || at+4 > len(bytes) {
		return 0
	}
	return uint32(bytes[at]) | uint32(bytes[at+1])<<8 | uint32(bytes[at+2])<<16 | uint32(bytes[at+3])<<24
}
