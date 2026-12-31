package session

import (
	"encoding/binary"
	"strconv"

	"kizuna/enginego/brand/dxlib/persist"
	"kizuna/enginego/brand/dxlib/script"
)

// Numbered slots contain the local banks. The permanent scene flags and
// settings still live in save00, so loading a slot cannot roll them back.
var nativeBanks = [...]struct {
	key          byte
	count, width int
}{
	{'E', 10000, 2}, {'U', 30000, 1}, {'C', 10000, 0},
	{'A', 2000, 4}, {'M', 2000, 2},
}

func encodeNativeVariables(dst *[persist.SlotVariables]byte, vars map[string]script.Value) {
	offset := 0
	for _, bank := range nativeBanks {
		for name, value := range vars {
			if len(name) < 2 || name[0] != bank.key {
				continue
			}
			i, err := strconv.Atoi(name[1:])
			if err != nil || i < 0 || i >= bank.count {
				continue
			}
			v := uint32(value.Int())
			switch bank.width {
			case 0:
				if v != 0 {
					dst[offset+i/8] |= 1 << uint(i%8)
				}
			case 1:
				dst[offset+i] = byte(v)
			case 2:
				binary.LittleEndian.PutUint16(dst[offset+i*2:], uint16(v))
			case 4:
				binary.LittleEndian.PutUint32(dst[offset+i*4:], v)
			}
		}
		offset += max(bank.count*bank.width, bank.count/8)
	}
}

func decodeNativeVariables(src *[persist.SlotVariables]byte) map[string]script.Value {
	vars := make(map[string]script.Value)
	offset := 0
	for _, bank := range nativeBanks {
		for i := 0; i < bank.count; i++ {
			var v int32
			switch bank.width {
			case 0:
				v = int32(src[offset+i/8]>>uint(i%8)) & 1
			case 1:
				v = int32(src[offset+i])
			case 2:
				v = int32(int16(binary.LittleEndian.Uint16(src[offset+i*2:])))
			case 4:
				v = int32(binary.LittleEndian.Uint32(src[offset+i*4:]))
			}
			if v != 0 {
				vars[string(bank.key)+strconv.Itoa(i)] = script.IntValue(int64(v))
			}
		}
		offset += max(bank.count*bank.width, bank.count/8)
	}
	return vars
}
