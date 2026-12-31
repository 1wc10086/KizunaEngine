package format

import (
	"encoding/binary"
	"image"
)

// DecodeBMP32 handles YU-RIS's 32-bit BI_RGB assets. The unused byte in
// ordinary BMP is a real alpha channel if any pixel makes use of it. If all
// alpha bytes are zero, treat the asset as the legacy opaque BMP variant.
// Other BMP variants stay in the generic decoder. A recognized but invalid
// bitmap returns nil, true so it cannot fall through to a different reading.
func DecodeBMP32(data []byte) (*image.NRGBA, bool) {
	if len(data) < 54 || string(data[:2]) != "BM" {
		return nil, false
	}
	le := binary.LittleEndian
	dib := int64(le.Uint32(data[14:18]))
	if dib < 40 || le.Uint16(data[28:30]) != 32 || le.Uint32(data[30:34]) != 0 {
		return nil, false
	}
	start := int64(le.Uint32(data[10:14]))
	w := int64(int32(le.Uint32(data[18:22])))
	h := int64(int32(le.Uint32(data[22:26])))
	topDown := h < 0
	if topDown {
		h = -h
	}
	// Match the compositor's allocation bounds before calculating any offsets.
	if w <= 0 || h <= 0 || w > 0x2000 || h > 0x2000 || w*h > 16<<20 ||
		le.Uint16(data[26:28]) != 1 || start < 14+dib || start+w*h*4 > int64(len(data)) {
		return nil, true
	}
	width, height := int(w), int(h)
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	stride := width * 4
	var alpha byte
	for y := range height {
		row := y
		if !topDown {
			row = height - 1 - y
		}
		off := int(start) + row*stride
		src := data[off : off+stride]
		dst := out.Pix[y*stride : (y+1)*stride]
		for i := 0; i < stride; i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
			alpha |= src[i+3]
		}
	}
	if alpha == 0 {
		for i := 3; i < len(out.Pix); i += 4 {
			out.Pix[i] = 255
		}
	}
	return out, true
}
