package gamesys

import "encoding/binary"

// The old CEnvData serializers have no name strings before KeyConfig.
// KA-065 also predates the two choice preferences and ten effect records.
// Keep native bytes in memory so a single toggle never rewrites an unknown
// field, a custom binding, or a volume between two slider positions.
type compactEnv int

const (
	firstEnv compactEnv = 0x234
	threeChannelEnv compactEnv = 0x28c
	fourChannelEnv compactEnv = 0x294
)

func compactLayout(product string) compactEnv {
	switch product {
	case "KA-065":
		return firstEnv
	case "KA-0071", "KA-0073", "KA-0075":
		return threeChannelEnv
	case "KA-0079", "KA-0081", "KA-0083", "KA-0085", "KA-0087":
		return fourChannelEnv
	}
	return 0
}

// Translate the common settings API to the serialized offsets. There is
// only one enable bit per speaker and no separate system-voice mute bank.
func (layout compactEnv) field(off int) int {
	channel := 0x5c
	if layout == threeChannelEnv {
		channel = 0x58
	} else if layout == firstEnv {
		channel = 0x50
	}
	speaker := channel + 0x28
	if layout != fourChannelEnv {
		speaker -= 4
	}
	switch {
	case off < 8:
		return off
	case off <= 0x50:
		if layout == firstEnv && off >= 0x4c || off == 8 && layout != fourChannelEnv {
			return -1
		}
		if layout != fourChannelEnv {
			return off - 4
		}
		return off
	case off >= 0x74 && off <= 0x98:
		if layout == fourChannelEnv {
			return channel + off - 0x74
		}
		if off != 0x74 {
			return channel + off - 0x78
		}
	case off >= 0x9c && off < 0x164:
		return speaker + off - 0x9c
	case off >= 0x22c && off < 0x2f4:
		return speaker + 0xc8 + off - 0x22c
	case off == 0x350:
		return int(layout) - 0x24
	case off == 0x36c:
		return int(layout) - 0x20
	}
	return -1
}

func (layout compactEnv) attenuation(off int) bool {
	return layout == firstEnv && (off >= 0x78 && off <= 0x80 || off >= 0x22c && off < 0x2f4)
}

func newCompactEnvironment(layout compactEnv) []byte {
	e := gameEnvironment{layout: layout, data: make([]byte, int(layout))}
	for i, v := range []int{
		0, 1, 1, 1, 1, 1, 1, 25, 2000, 128, 1, 1, 1, 1, 1, 1,
		0, 0, 0, 0, 0,
	} {
		e.set(4*i, v)
	}
	for i, v := range []int{100, 75, 100, 100, 1, 0, -1, 0, -1, 12} {
		e.set(0x74+4*i, v)
	}
	for i := range 50 {
		e.set(0x9c+4*i, 1)
		e.set(0x22c+4*i, 100)
	}
	put := func(pos, value int) {
		binary.LittleEndian.PutUint32(e.data[pos:], uint32(value))
	}
	end := int(layout)
	if layout != firstEnv {
		put(end-0x7c, 100)
		put(end-0x78, 100)
		for i := range 10 {
			put(end-0x74+8*i, 100)
		}
	}
	put(end-0x28, 2)
	put(end-0x24, 1)
	put(end-16, 2)
	put(end-12, 1024)
	put(end-8, 600)
	put(end-4, 60)
	return appendKeyMaps(e.data, true)
}
