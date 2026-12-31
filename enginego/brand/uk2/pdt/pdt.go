// Package pdt 解码 PC-98 的 PDT34 平面图像。
//
// 布局来自 UK2.EXE 的 sub_226B7/sub_225BE：
//
//	0x00  tag 0x34
//	0x01  16 个小端 12 位调色板字（硬件 0xGRB 顺序）
//	0x21  两个 RLE 标记字节（alternating / solid）
//	0x23  矩形：left/right 是 8 像素字节列，top/bottom 是扫描线
//	0x2B  四条平面流，每条按列编码行对
//
// 屏幕固定 640x400，4 个位平面。
package pdt

import (
	"encoding/binary"
	"fmt"
)

const (
	// Width/Height 是 PC-98 图形平面的尺寸。
	Width  = 640
	Height = 400

	paletteOffset = 1
	markersOffset = 0x21
	rectOffset    = 0x23
	dataOffset    = 0x2b
	planeRowBytes = Width / 8
	planeRows     = Height
)

// Rect 是 PDT 的显示矩形（字节列/扫描线，含端点）。
type Rect struct {
	Left, Top, Right, Bottom uint16
}

// Header 是 PDT34 的头部。
type Header struct {
	Palette     [16]uint16
	MarkerAlt   byte
	MarkerSolid byte
	Rect        Rect
}

// Image 是解码后的图像：Indexed 是 4bpp 索引（每字节两像素），
// RGBA 是行优先的 8 位 RGBA。
type Image struct {
	Width   uint32
	Height  uint32
	Indexed []byte
	RGBA    []byte
}

// ParseHeader 解析 PDT34 头部并校验矩形。
func ParseHeader(bytes []byte) (Header, error) {
	var header Header
	if len(bytes) < dataOffset {
		return header, fmt.Errorf("uk2: PDT34 is smaller than its %#x-byte header", dataOffset)
	}
	if bytes[0] != 0x34 {
		return header, fmt.Errorf("uk2: expected PDT34 tag 0x34, got %#04x", bytes[0])
	}
	for index := 0; index < 16; index++ {
		at := paletteOffset + index*2
		color := binary.LittleEndian.Uint16(bytes[at:])
		if color > 0x0fff {
			return header, fmt.Errorf("uk2: PDT34 palette entry %d exceeds 12 bits", index)
		}
		header.Palette[index] = color
	}
	header.MarkerAlt = bytes[markersOffset]
	header.MarkerSolid = bytes[markersOffset+1]
	header.Rect = Rect{
		Left:   binary.LittleEndian.Uint16(bytes[rectOffset:]),
		Top:    binary.LittleEndian.Uint16(bytes[rectOffset+2:]),
		Right:  binary.LittleEndian.Uint16(bytes[rectOffset+4:]),
		Bottom: binary.LittleEndian.Uint16(bytes[rectOffset+6:]),
	}
	if err := validateRect(header.Rect); err != nil {
		return header, err
	}
	return header, nil
}

func validateRect(rect Rect) error {
	if rect.Right < rect.Left {
		return fmt.Errorf("uk2: PDT34 rectangle has right edge before left edge")
	}
	if rect.Bottom < rect.Top {
		return fmt.Errorf("uk2: PDT34 rectangle has bottom edge before top edge")
	}
	if int(rect.Right) >= planeRowBytes {
		return fmt.Errorf("uk2: PDT34 rectangle exceeds the 80-byte screen row")
	}
	if int(rect.Bottom) >= planeRows {
		return fmt.Errorf("uk2: PDT34 rectangle exceeds the 400-line screen")
	}
	// 平面按行对编码：起始扫描线必须是偶数行，结束在奇数行。
	if rect.Top&1 != 0 || rect.Bottom&1 != 1 {
		return fmt.Errorf("uk2: PDT34 rectangle must start on an even line and end on an odd line")
	}
	return nil
}

// PaletteNibbles 返回调色板字的 G/R/B 4 位分量（PC-98 是 0xGRB）。
func (h Header) PaletteNibbles(index int) (g, r, b byte, ok bool) {
	if index < 0 || index >= len(h.Palette) {
		return 0, 0, 0, false
	}
	value := h.Palette[index]
	return byte((value >> 8) & 0xf), byte((value >> 4) & 0xf), byte(value & 0xf), true
}

// Decode 把整张 PDT 解成 640x400 的索引图与 RGBA。
func (h Header) Decode(bytes []byte) (Image, error) {
	if len(bytes) < dataOffset {
		return Image{}, fmt.Errorf("uk2: truncated PDT34 payload")
	}
	payload := bytes[dataOffset:]
	cursor := 0
	planes := make([][]byte, 4)
	for i := range planes {
		planes[i] = make([]byte, planeRowBytes*planeRows)
		if err := h.decodePlane(payload, &cursor, planes[i]); err != nil {
			return Image{}, fmt.Errorf("uk2: PDT34 plane %d decode failed: %w", i, err)
		}
	}
	indexed := make([]byte, Width*Height/2)
	for y := 0; y < planeRows; y++ {
		for xByte := 0; xByte < planeRowBytes; xByte++ {
			at := y*planeRowBytes + xByte
			for bit := 0; bit < 8; bit++ {
				var color byte
				for plane := 0; plane < 4; plane++ {
					color |= ((planes[plane][at] >> (7 - bit)) & 1) << plane
				}
				pixel := y*Width + xByte*8 + bit
				if pixel&1 == 0 {
					indexed[pixel/2] = color << 4
				} else {
					indexed[pixel/2] |= color
				}
			}
		}
	}
	return Image{
		Width:   Width,
		Height:  Height,
		Indexed: indexed,
		RGBA:    UnpackIndexedToRGBA(indexed, h.Palette),
	}, nil
}

// Decode 是 "解析头部并解码" 的便捷入口。
func Decode(bytes []byte) (Image, error) {
	header, err := ParseHeader(bytes)
	if err != nil {
		return Image{}, err
	}
	return header.Decode(bytes)
}

func (h Header) decodePlane(input []byte, cursor *int, plane []byte) error {
	width := int(h.Rect.Right-h.Rect.Left) + 1
	rowPairs := int((h.Rect.Bottom-h.Rect.Top)/2) + 1
	for column := 0; column < width; column++ {
		x := int(h.Rect.Left) + column
		for rowPair := 0; rowPair < rowPairs; {
			first, err := readByte(input, cursor)
			if err != nil {
				return err
			}
			var repeat int
			var top, bottom byte
			switch first {
			case h.MarkerAlt:
				r, err := readByte(input, cursor)
				if err != nil {
					return err
				}
				t, err := readByte(input, cursor)
				if err != nil {
					return err
				}
				b, err := readByte(input, cursor)
				if err != nil {
					return err
				}
				repeat, top, bottom = int(r), t, b
			case h.MarkerSolid:
				r, err := readByte(input, cursor)
				if err != nil {
					return err
				}
				c, err := readByte(input, cursor)
				if err != nil {
					return err
				}
				repeat, top, bottom = int(r), c, c
			default:
				b, err := readByte(input, cursor)
				if err != nil {
					return err
				}
				repeat, top, bottom = 1, first, b
			}
			if repeat == 0 || rowPair+repeat > rowPairs {
				return fmt.Errorf("PDT34 run length %d exceeds remaining rectangle rows", repeat)
			}
			for offset := 0; offset < repeat; offset++ {
				line := int(h.Rect.Top) + (rowPair+offset)*2
				plane[line*planeRowBytes+x] = top
				plane[(line+1)*planeRowBytes+x] = bottom
			}
			rowPair += repeat
		}
	}
	return nil
}

func readByte(input []byte, cursor *int) (byte, error) {
	if *cursor >= len(input) {
		return 0, fmt.Errorf("truncated PDT34 plane stream")
	}
	value := input[*cursor]
	*cursor++
	return value, nil
}

// UnpackIndexedToRGBA 把 4bpp 索引展开成 RGBA8。
func UnpackIndexedToRGBA(indexed []byte, palette [16]uint16) []byte {
	rgba := make([]byte, 0, len(indexed)*2*4)
	for _, packed := range indexed {
		for _, nibble := range [2]byte{packed >> 4, packed & 0x0f} {
			color := palette[nibble]
			g := byte((color>>8)&0xf) * 0x11
			r := byte((color>>4)&0xf) * 0x11
			b := byte(color&0xf) * 0x11
			rgba = append(rgba, r, g, b, 255)
		}
	}
	return rgba
}

// CompositeSprite 把源图的矩形按 8 像素列/扫描线坐标贴到目标图，
// 索引 0 视为透明。x/y 等于 1000 时保留源矩形坐标（原版约定）。
func CompositeSprite(dst *Image, src *Image, rect Rect, x, y uint16) error {
	if err := validateRect(rect); err != nil {
		return err
	}
	if dst.Width != Width || dst.Height != Height || src.Width != Width || src.Height != Height {
		return fmt.Errorf("uk2: PDT34 sprite composition requires 640x400 images")
	}
	width := (int(rect.Right-rect.Left) + 1) * 8
	height := int(rect.Bottom-rect.Top) + 1
	sourceX := int(rect.Left) * 8
	sourceY := int(rect.Top)
	targetX := int(x) * 8
	if x == 1000 {
		targetX = sourceX
	}
	targetY := int(y)
	if y == 1000 {
		targetY = sourceY
	}
	maxX := min(targetX+width, int(dst.Width))
	maxY := min(targetY+height, int(dst.Height))
	sourceWidth := int(src.Width)
	destinationWidth := int(dst.Width)
	for dstY := max(targetY, 0); dstY < maxY; dstY++ {
		srcY := sourceY + dstY - targetY
		if srcY < 0 || srcY >= int(src.Height) {
			continue
		}
		for dstX := max(targetX, 0); dstX < maxX; dstX++ {
			srcX := sourceX + dstX - targetX
			sourcePixel := srcY*sourceWidth + srcX
			packed := src.Indexed[sourcePixel/2]
			var paletteIndex byte
			if sourcePixel&1 == 0 {
				paletteIndex = packed >> 4
			} else {
				paletteIndex = packed & 0x0f
			}
			if paletteIndex == 0 {
				continue
			}
			copy(dst.RGBA[(dstY*destinationWidth+dstX)*4:], src.RGBA[sourcePixel*4:sourcePixel*4+4])
			destinationPixel := dstY*destinationWidth + dstX
			if destinationPixel&1 == 0 {
				dst.Indexed[destinationPixel/2] = (dst.Indexed[destinationPixel/2] & 0x0f) | paletteIndex<<4
			} else {
				dst.Indexed[destinationPixel/2] = (dst.Indexed[destinationPixel/2] & 0xf0) | paletteIndex
			}
		}
	}
	return nil
}
