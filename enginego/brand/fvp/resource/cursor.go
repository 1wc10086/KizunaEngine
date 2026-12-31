package resource

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
)

type CursorFrame struct {
	Image      *Image
	HotX, HotY int
}

type ANICursor struct {
	Frames []CursorFrame
	Ticks  uint32
}

// DecodeANICursor reads the same icon-frame RIFF container as rfvp's ani.rs.
// rfvp plays the stored frame order at the anih rate.
func DecodeANICursor(data []byte) (*ANICursor, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "ACON" {
		return nil, fmt.Errorf("fvp cursor: missing RIFF ACON")
	}
	length := uint64(binary.LittleEndian.Uint32(data[4:8])) + 8
	if length < 12 || length > uint64(len(data)) {
		return nil, fmt.Errorf("fvp cursor: truncated RIFF")
	}
	var cursor ANICursor
	var frames []byte
	err := cursorChunks(data[12:int(length)], func(kind string, chunk []byte) error {
		switch {
		case kind == "anih" && len(chunk) >= 36:
			flags := binary.LittleEndian.Uint32(chunk[32:])
			if flags&1 == 0 {
				return fmt.Errorf("fvp cursor: raw ANI frames")
			}
			cursor.Ticks = max(1, binary.LittleEndian.Uint32(chunk[28:]))
		case kind == "LIST" && len(chunk) >= 4 && string(chunk[:4]) == "fram":
			frames = chunk[4:]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cursor.Ticks == 0 || len(frames) == 0 {
		return nil, fmt.Errorf("fvp cursor: missing header or frames")
	}
	err = cursorChunks(frames, func(kind string, chunk []byte) error {
		if kind != "icon" {
			return nil
		}
		if len(cursor.Frames) >= 256 {
			return fmt.Errorf("fvp cursor: too many frames")
		}
		frame, err := decodeCursorIcon(chunk)
		if err != nil {
			return err
		}
		cursor.Frames = append(cursor.Frames, frame)
		return nil
	})
	if err != nil || len(cursor.Frames) == 0 {
		return nil, fmt.Errorf("fvp cursor: invalid icon frames: %v", err)
	}
	return &cursor, nil
}

func cursorChunks(data []byte, consume func(string, []byte) error) error {
	for len(data) >= 8 {
		n := uint64(binary.LittleEndian.Uint32(data[4:8]))
		padded := n + n%2
		if padded > uint64(len(data)-8) {
			return fmt.Errorf("fvp cursor: truncated RIFF chunk")
		}
		if err := consume(string(data[:4]), data[8:8+int(n)]); err != nil {
			return err
		}
		data = data[8+int(padded):]
	}
	return nil
}

func decodeCursorIcon(data []byte) (CursorFrame, error) {
	var frame CursorFrame
	if len(data) < 22 || binary.LittleEndian.Uint16(data) != 0 || binary.LittleEndian.Uint16(data[4:]) == 0 {
		return frame, fmt.Errorf("fvp cursor: invalid icon directory")
	}
	kind := binary.LittleEndian.Uint16(data[2:])
	if kind == 2 {
		frame.HotX = int(binary.LittleEndian.Uint16(data[10:]))
		frame.HotY = int(binary.LittleEndian.Uint16(data[12:]))
	}
	size := uint64(binary.LittleEndian.Uint32(data[14:]))
	off := uint64(binary.LittleEndian.Uint32(data[18:]))
	if off < 22 || off+size > uint64(len(data)) {
		return frame, fmt.Errorf("fvp cursor: invalid icon bounds")
	}
	pixels := data[off:off+size]
	var err error
	if bytes.HasPrefix(pixels, []byte("\x89PNG\r\n\x1a\n")) {
		cfg, cfgErr := png.DecodeConfig(bytes.NewReader(pixels))
		if cfgErr != nil || cfg.Width > 256 || cfg.Height > 256 {
			return frame, fmt.Errorf("fvp cursor: invalid PNG dimensions")
		}
		img, decodeErr := png.Decode(bytes.NewReader(pixels))
		err = decodeErr
		if err == nil {
			frame.Image = imageToStraightRGBA(img)
		}
	} else {
		frame.Image, err = decodeCursorDIB(pixels)
	}
	if err != nil {
		return frame, err
	}
	frame.HotX = min(frame.HotX, frame.Image.Width-1)
	frame.HotY = min(frame.HotY, frame.Image.Height-1)
	return frame, nil
}

func decodeCursorDIB(data []byte) (*Image, error) {
	if len(data) < 40 {
		return nil, fmt.Errorf("fvp cursor: short DIB")
	}
	header := uint64(binary.LittleEndian.Uint32(data))
	w, h := int32(binary.LittleEndian.Uint32(data[4:])), int32(binary.LittleEndian.Uint32(data[8:]))/2
	depth := int(binary.LittleEndian.Uint16(data[14:]))
	if header < 40 || header > uint64(len(data)) || w <= 0 || h <= 0 || w > 256 || h > 256 ||
		binary.LittleEndian.Uint32(data[16:]) != 0 {
		return nil, fmt.Errorf("fvp cursor: unsupported DIB dimensions or compression")
	}
	switch depth {
	case 1, 4, 8, 24, 32:
	default:
		return nil, fmt.Errorf("fvp cursor: unsupported %d-bit icon", depth)
	}
	width, height := int(w), int(h)
	paletteCount := int(binary.LittleEndian.Uint32(data[32:]))
	if depth <= 8 {
		if paletteCount == 0 {
			paletteCount = 1 << depth
		}
		if paletteCount < 0 || paletteCount > 256 {
			return nil, fmt.Errorf("fvp cursor: invalid palette")
		}
	} else {
		paletteCount = 0
	}
	xorStride, andStride := (width*depth+31)/32*4, (width+31)/32*4
	off := int(header)+paletteCount*4
	xorEnd := off+xorStride*height
	if xorEnd > len(data) {
		return nil, fmt.Errorf("fvp cursor: short XOR image")
	}
	out := &Image{Width: width, Height: height, RGBA: make([]byte, width*height*4)}
	hasAlpha := false
	for y := 0; y < height; y++ {
		src := off+(height-1-y)*xorStride
		for x := 0; x < width; x++ {
			idx := (y*width+x)*4
			if depth >= 24 {
				at := src+x*(depth/8)
				out.RGBA[idx], out.RGBA[idx+1], out.RGBA[idx+2] = data[at+2], data[at+1], data[at]
				if depth == 32 {
					out.RGBA[idx+3] = data[at+3]
					hasAlpha = hasAlpha || data[at+3] != 0
				}
			} else {
				bit := x*depth
				pal := int(data[src+bit/8] >> (8-depth-bit%8)) & ((1<<depth)-1)
				if pal < paletteCount {
					at := int(header)+pal*4
					out.RGBA[idx], out.RGBA[idx+1], out.RGBA[idx+2] = data[at+2], data[at+1], data[at]
				}
			}
		}
	}
	if !hasAlpha {
		for y := 0; y < height; y++ {
			row := xorEnd+(height-1-y)*andStride
			for x := 0; x < width; x++ {
				if xorEnd+andStride*height > len(data) || data[row+x/8]&(0x80>>uint(x%8)) == 0 {
					out.RGBA[(y*width+x)*4+3] = 255
				}
			}
		}
	}
	return out, nil
}
