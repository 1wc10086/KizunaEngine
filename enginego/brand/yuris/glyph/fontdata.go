package glyph

import (
	"encoding/binary"
	"strings"

	"golang.org/x/image/font/sfnt"
)

func classifyFace(f *sfnt.Font, os2 []byte) FaceStyle {
	if len(os2) >= 64 && binary.BigEndian.Uint16(os2[62:])&1 != 0 {
		return FaceItalic
	}
	if pt := f.PostTable(); pt != nil && pt.ItalicAngle < -2 {
		return FaceOblique
	}
	var buf sfnt.Buffer
	for _, id := range [...]sfnt.NameID{sfnt.NameIDSubfamily, sfnt.NameIDTypographicSubfamily, sfnt.NameIDPostScript} {
		name, _ := f.Name(&buf, id)
		name = strings.ToLower(name)
		if strings.Contains(name, "oblique") {
			return FaceOblique
		}
		if strings.Contains(name, "italic") {
			return FaceItalic
		}
	}
	return FaceNormal
}

// faceTable reads metadata during discovery. TTC face directories are at
// separate offsets, but their table records point into the shared file.
func faceTable(data []byte, index int, name string) []byte {
	if len(data) < 12 || index < 0 || len(name) != 4 {
		return nil
	}
	var base uint64
	if string(data[:4]) == "ttcf" {
		i := uint64(index)
		if i >= uint64(binary.BigEndian.Uint32(data[8:])) || 16+i*4 > uint64(len(data)) {
			return nil
		}
		base = uint64(binary.BigEndian.Uint32(data[12+i*4:]))
	} else if index != 0 {
		return nil
	}
	if base+12 > uint64(len(data)) {
		return nil
	}
	n := uint64(binary.BigEndian.Uint16(data[base+4:]))
	if base+12+n*16 > uint64(len(data)) {
		return nil
	}
	for i := base + 12; i < base+12+n*16; i += 16 {
		if string(data[i:i+4]) != name {
			continue
		}
		off := uint64(binary.BigEndian.Uint32(data[i+8:]))
		size := uint64(binary.BigEndian.Uint32(data[i+12:]))
		if off+size <= uint64(len(data)) {
			return data[off : off+size]
		}
		break
	}
	return nil
}

