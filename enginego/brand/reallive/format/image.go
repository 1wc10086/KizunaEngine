package format

// RealLive bitmap decoding: G00 containers (types 0, 1 and 2) plus the
// common formats patched games use (PNG, JPEG, BMP).
//
// G00 layout (little-endian):
//
//   - type 0: type:u8 w:u16 h:u16 packed:u32 unpacked:u32, then LZ data whose
//     literals are 3-byte BGR pixels;
//   - type 1: same header; the LZ stream holds count:u16, count BGRA palette
//     entries and one index per pixel;
//   - type 2: type:u8 w:u16 h:u16 regions:u32, then 24 bytes per region
//     (x1 y1 x2 y2 origin_x origin_y), then packed:u32 unpacked:u32 and LZ
//     data with, per region, blocks of BGRA pixels. Regions are the
//     "patterns" objects select with objPattNo.
//
// Both LZ variants read flag bits least-significant first; a clear bit is a
// back reference d:u16 copying (d & 15) + k units from d >> 4 units back.

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"

	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
)

// DecodeImage decodes any supported bitmap. G00 has no magic, so it is only
// tried when the leading byte could be a G00 type; anything else goes to
// the common image decoders.
func DecodeImage(data []byte) (Image, error) {
	if len(data) >= 9 && data[0] <= 2 {
		if im, err := DecodeG00(data); err == nil {
			return im, nil
		}
	}
	// AVG32 PDT images are not handled here: the avg32 decoder is a
	// separate port.
	return decodeCommon(data)
}

// Region returns the pattern rectangle. Patterns are addressed by their
// number; a plain index is accepted as a fallback because G00 region tables
// number their entries sequentially. Unknown patterns cover the whole image.
func (im *Image) Region(pattern int32) Rect {
	for _, region := range im.Regions {
		if region.Number == pattern {
			return region.Rect
		}
	}
	if pattern >= 0 && int(pattern) < len(im.Regions) {
		return im.Regions[pattern].Rect
	}
	return NewRect(0, 0, int32(im.Width), int32(im.Height))
}

// DecodeG00 decodes a RealLive G00 container.
func DecodeG00(data []byte) (Image, error) {
	if len(data) < 9 {
		return Image{}, fmt.Errorf("format: truncated g00")
	}
	kind := data[0]
	rawWidth, err := leU16(data, 1)
	if err != nil {
		return Image{}, err
	}
	rawHeight, err := leU16(data, 3)
	if err != nil {
		return Image{}, err
	}
	width, height := int32(rawWidth), int32(rawHeight)

	switch kind {
	case 0, 1:
		unpacked, err := leI32(data, 9)
		if err != nil {
			return Image{}, err
		}
		if len(data) < 13 {
			return Image{}, fmt.Errorf("format: truncated g00")
		}
		size := int(max(unpacked, 0))
		src := data[13:]
		im := newImage(width, height)
		if kind == 0 {
			// Literals are BGR triples; expand to opaque RGBA.
			bgr := lzExtract(src, size, 3, 1)
			pixels := min(len(im.Pixels)/4, len(bgr)/3)
			for i := 0; i < pixels; i++ {
				s := bgr[i*3:]
				p := im.Pixels[i*4:]
				p[0], p[1], p[2], p[3] = s[2], s[1], s[0], 255
			}
		} else {
			decoded := lzExtract(src, size+1, 1, 2)
			if len(decoded) < 2 {
				return Image{}, fmt.Errorf("format: truncated g00 palette")
			}
			count := int(uint16(decoded[0]) | uint16(decoded[1])<<8)
			if count > 256 {
				count = 256
			}
			palette := make([][4]byte, count)
			for i := range palette {
				at := 2 + i*4
				if at+4 <= len(decoded) {
					b := decoded[at : at+4]
					palette[i] = [4]byte{b[2], b[1], b[0], b[3]}
				} else {
					palette[i] = [4]byte{0, 0, 0, 255}
				}
			}
			var indices []byte
			if 2+count*4 <= len(decoded) {
				indices = decoded[2+count*4:]
			}
			pixels := min(len(im.Pixels)/4, len(indices))
			for i := 0; i < pixels; i++ {
				colour := [4]byte{0, 0, 0, 255}
				if int(indices[i]) < len(palette) {
					colour = palette[indices[i]]
				}
				copy(im.Pixels[i*4:i*4+4], colour[:])
			}
		}
		return im, nil

	case 2:
		rawCount, err := leI32(data, 5)
		if err != nil {
			return Image{}, err
		}
		count := int(max(rawCount, 0))
		if count == 0 || 9+count*24 > len(data) {
			return Image{}, fmt.Errorf("format: invalid g00 region table")
		}
		regions := make([]Region, count)
		for i := range regions {
			at := 9 + i*24
			x1, err := leI32(data, at)
			if err != nil {
				return Image{}, err
			}
			y1, err := leI32(data, at+4)
			if err != nil {
				return Image{}, err
			}
			x2, err := leI32(data, at+8)
			if err != nil {
				return Image{}, err
			}
			y2, err := leI32(data, at+12)
			if err != nil {
				return Image{}, err
			}
			originX, _ := leI32(data, at+16)
			originY, _ := leI32(data, at+20)
			if width > 0 {
				x1 = clampI32(x1, 0, width-1)
				x2 = clampI32(x2, 0, width-1)
			}
			if height > 0 {
				y1 = clampI32(y1, 0, height-1)
				y2 = clampI32(y2, 0, height-1)
			}
			regions[i] = Region{
				Number: int32(i),
				Rect:   NewRect(x1, y1, x2-x1+1, y2-y1+1),
				Origin: [2]int32{originX, originY},
			}
		}

		// Newer files stack same-sized regions on top of each other: give
		// each one its own band of the canvas.
		realCount := 0
		var first Region
		allSame := true
		for _, r := range regions {
			if r.Rect.W > 0 && r.Rect.H > 0 {
				if realCount == 0 {
					first = r
				} else if r.Rect != first.Rect || r.Origin != first.Origin {
					allSame = false
				}
				realCount++
			}
		}
		if realCount > 1 && allSame {
			for i := range regions {
				regions[i].Rect.Y += int32(i) * height
			}
			height *= int32(count)
		}

		head := 9 + count*24
		unpacked, err := leI32(data, head+4)
		if err != nil {
			return Image{}, err
		}
		var packed []byte
		if head+8 < len(data) {
			packed = data[head+8:]
		}
		body := lzExtract(packed, int(max(unpacked, 0)), 1, 2)
		im := newImage(width, height)
		stored32, _ := leI32(body, 0)
		stored := min(int(max(stored32, 0)), count)
		for index := 0; index < stored; index++ {
			offset32, err := leI32(body, index*8+4)
			if err != nil {
				return Image{}, err
			}
			length32, err := leI32(body, index*8+8)
			if err != nil {
				return Image{}, err
			}
			region := regions[index]
			offset := int(max(offset32, 0))
			length := int(max(length32, 0))
			at := offset + 0x74
			end := min(offset+length, len(body))
			for at+0x5c <= end {
				x := int32(uint16(body[at])|uint16(body[at+1])<<8) + region.Rect.X
				y := int32(uint16(body[at+2])|uint16(body[at+3])<<8) + region.Rect.Y
				w := int32(uint16(body[at+6]) | uint16(body[at+7])<<8)
				h := int32(uint16(body[at+8]) | uint16(body[at+9])<<8)
				at += 0x5c
				for row := int32(0); row < h; row++ {
					dy := y + row
					for column := int32(0); column < w; column++ {
						dx := x + column
						source := at + int((int64(row)*int64(w)+int64(column))*4)
						if source+4 > len(body) {
							break
						}
						if dx < 0 || dy < 0 || dx >= width || dy >= height {
							continue
						}
						target := int((int64(dy)*int64(width) + int64(dx)) * 4)
						copy(im.Pixels[target:target+4], []byte{
							body[source+2], body[source+1], body[source], body[source+3],
						})
					}
				}
				at += int(int64(w) * int64(h) * 4)
			}
		}
		im.Regions = regions
		return im, nil
	}
	return Image{}, fmt.Errorf("format: unsupported g00 type %d", kind)
}

// newImage allocates a transparent image with one full-canvas region.
func newImage(width, height int32) Image {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	return Image{
		Width:   int(width),
		Height:  int(height),
		Pixels:  make([]byte, int(width)*int(height)*4),
		Regions: []Region{{Number: 0, Rect: NewRect(0, 0, width, height)}},
	}
}

func decodeCommon(data []byte) (Image, error) {
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Image{}, fmt.Errorf("format: unsupported bitmap: %w", err)
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
	im := newImage(int32(width), int32(height))
	im.Pixels = rgba.Pix
	return im, nil
}

// lzExtract expands the G00 LZ stream. unit is the literal size (3 for
// type 0, 1 otherwise) and min the smallest copy length in units.
func lzExtract(src []byte, unpacked, unit, minLength int) []byte {
	// Do not trust the header's unpacked size for the initial allocation:
	// it is attacker-controlled and can be gigabytes. append grows as needed.
	out := make([]byte, 0, min(unpacked, 1<<20))
	at := 0
	for at < len(src) && len(out) < unpacked {
		flag := src[at]
		at++
		for bit := 0; bit < 8; bit++ {
			if at >= len(src) || len(out) >= unpacked {
				break
			}
			if flag&(1<<bit) != 0 {
				end := min(at+unit, len(src))
				out = append(out, src[at:end]...)
				at = end
			} else {
				if at+2 > len(src) {
					at = len(src)
					break
				}
				d := int(src[at]) | int(src[at+1])<<8
				at += 2
				var distance, length int
				if unit == 3 {
					distance = (d >> 4) * 3
					length = ((d & 0x0f) + 1) * 3
				} else {
					distance = d >> 4
					length = (d & 0x0f) + minLength
				}
				if distance == 0 || distance > len(out) {
					// Corrupt reference: stop rather than read garbage.
					return out
				}
				start := len(out) - distance
				for i := 0; i < length; i++ {
					out = append(out, out[start+i])
				}
			}
		}
	}
	if len(out) > unpacked {
		out = out[:unpacked]
	}
	return out
}

func leU16(data []byte, at int) (uint16, error) {
	if at < 0 || at+2 > len(data) {
		return 0, fmt.Errorf("format: truncated bitmap at 0x%x", at)
	}
	return uint16(data[at]) | uint16(data[at+1])<<8, nil
}

func leI32(data []byte, at int) (int32, error) {
	if at < 0 || at+4 > len(data) {
		return 0, fmt.Errorf("format: truncated bitmap at 0x%x", at)
	}
	return int32(uint32(data[at]) |
		uint32(data[at+1])<<8 |
		uint32(data[at+2])<<16 |
		uint32(data[at+3])<<24), nil
}

// clampI32 limits v to [lo, hi]; it is a no-op when the range is inverted.
func clampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
