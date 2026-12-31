package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
)

const (
	graphicRecordBase = 0x808
	graphicRecordSize = 0x84
)

// GraphicRecord maps a script image name to a replacement asset, an optional
// animation and the authored wrapper overrides in graphic.dat.
type GraphicRecord struct {
	Image, Animation string
	Priority, X, Y   int32
	Scale            int32
	Color            uint32
	HasColor         bool
}

type GraphicIndex map[string]GraphicRecord

func (g GraphicIndex) Lookup(name string) (GraphicRecord, bool) {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	stem, _, _ := strings.Cut(name, ".")
	key := []byte(stem)
	if len(key) > 32 {
		key = key[:32]
	}
	for i, b := range key {
		if b >= 'a' && b <= 'z' {
			key[i] = b - 'a' + 'A'
		}
	}
	record, found := g[string(key)]
	return record, found
}

// ParseGraphicIndex reads the compact on-disk record. The fields after
// +0x68 overlap bytes of the animation-name lane and count only when the
// corresponding flags are present.
func ParseGraphicIndex(data []byte, nls Nls) (GraphicIndex, error) {
	if len(data) < graphicRecordBase {
		return nil, errors.New("softpal: graphic.dat bucket table is truncated")
	}
	index := make(GraphicIndex)
	le := binary.LittleEndian
	for bucket := 0; bucket < PacBucketCount; bucket++ {
		table := 0x10 + bucket*8
		count := int64(le.Uint16(data[table:]))
		first := int64(le.Uint32(data[table+4:])) + graphicRecordBase
		end := first + count*graphicRecordSize
		if count == 0 {
			continue
		}
		if end > int64(len(data)) {
			return nil, errors.New("softpal: graphic.dat record is outside the table")
		}
		for pos := first; pos < end; pos += graphicRecordSize {
			raw := data[pos : pos+graphicRecordSize]
			key := graphicName(raw[:32])
			for i, b := range key {
				if b >= 'a' && b <= 'z' {
					key[i] = b - 'a' + 'A'
				}
			}
			if _, found := index[string(key)]; found {
				continue
			}
			flags := le.Uint32(raw[0x20:])
			image, _ := nls.Decode(graphicName(raw[0x24:0x40]))
			animation, _ := nls.Decode(graphicName(raw[0x44:]))
			record := GraphicRecord{Image: image, Animation: animation, Scale: 100}
			if flags&0x2000 != 0 {
				record.Priority = int32(min(int64((1<<31)-1), int64(int32(le.Uint32(raw[0x68:])))+1))
			}
			if flags&0x60000 != 0 {
				record.X = int32(le.Uint32(raw[0x6C:]))
				record.Y = int32(le.Uint32(raw[0x70:]))
			}
			if flags&0x100000 != 0 {
				record.Scale = int32(le.Uint32(raw[0x74:]))
			}
			if flags&0x80000 != 0 {
				record.HasColor = true
				record.Color = 0xFF000000 | le.Uint32(raw[0x78:])&0xFFFFFF
			}
			index[string(key)] = record
		}
	}
	return index, nil
}

func graphicName(raw []byte) []byte {
	name := make([]byte, len(raw))
	if len(raw) >= 4 && raw[1] == 0 && raw[3] == 0 {
		for i := 0; i < len(raw)/2; i++ {
			name[i] = raw[2*i]
		}
	} else {
		copy(name, raw)
	}
	if i := bytes.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	if i := bytes.IndexByte(name, 0xCC); i >= 0 {
		name = name[:i]
	}
	return name
}
