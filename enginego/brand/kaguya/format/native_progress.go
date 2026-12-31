package format

import (
	"encoding/binary"
	"errors"
)

type ReadFlags [3][]byte

func readFlagSections(data []byte, counts []int) ([][]byte, error) {
	sections := make([][]byte, len(counts))
	for i, count := range counts {
		if len(data) < 4 || count < 0 || count > len(data)-4 ||
			binary.LittleEndian.Uint32(data) != uint32(count) {
			return nil, errors.New("kaguya: save progress table does not match game data")
		}
		sections[i], data = data[4:4+count], data[4+count:]
	}
	if len(data) != 0 {
		return nil, errors.New("kaguya: unexpected save progress trailer")
	}
	return sections, nil
}

// ReadUnreadFlags uses table lengths from this edition's message.dat. The
// final section is reserved by the original engine and is kept on writeback.
func ReadUnreadFlags(data []byte, counts [3]int) (ReadFlags, error) {
	layout := counts[:]
	if counts[2] == 0 {
		layout = layout[:2]
	}
	if counts[1] == 0 && counts[2] == 0 && len(data) == 4+counts[0] {
		sections, err := readFlagSections(data, counts[:1])
		if err != nil {
			return ReadFlags{}, err
		}
		return ReadFlags{sections[0], nil, nil}, nil
	}
	sections, err := readFlagSections(data, layout)
	if err != nil {
		return ReadFlags{}, err
	}
	flags := ReadFlags{sections[0], sections[1], nil}
	if len(sections) == 3 {
		flags[2] = sections[2]
	}
	return flags, nil
}

func (f ReadFlags) MarshalBinary() []byte {
	out := make([]byte, 0, 12+len(f[0])+len(f[1])+len(f[2]))
	for _, table := range f {
		if table == nil {
			continue
		}
		out = binary.LittleEndian.AppendUint32(out, uint32(len(table)))
		out = append(out, table...)
	}
	return out
}

// NativeGalleryFlags reads the native game's saved CG and replay registrations.
// Each nonzero record is validated against the matching title's registration
// table before making its corresponding gallery entry visible.
func NativeGalleryFlags(data, registration []byte, cgCount, sceneCount int) ([]bool, []bool, error) {
	sections, err := gallerySections(data, cgCount, sceneCount)
	if err != nil {
		return nil, nil, err
	}
	half := len(registration)/2
	if half == 0 || cgCount > half || sceneCount > len(registration)-half {
		return nil, nil, errors.New("kaguya: invalid native gallery registration table")
	}
	flags := func(section, keys []byte) []bool {
		out := make([]bool, len(section))
		for i, value := range section {
			out[i] = value != 0 && value == nativeProgressByte(keys[i])
		}
		return out
	}
	return flags(sections[0], registration), flags(sections[1], registration[half:]), nil
}

func nativeProgressByte(value byte) byte {
	if value == 0 {
		return 0xff
	}
	return value
}

// GlobalValues carries the 32 installation-wide words, including fields whose
// setting names vary by title. Keep the entire array when updating a word.
type GlobalValues [32]uint16

func ReadGlobalValues(data, registration []byte) (GlobalValues, error) {
	var values GlobalValues
	if len(data) != 2*len(values) || len(registration)/2 < len(values) {
		return values, errors.New("kaguya: invalid native global settings")
	}
	for i := range values {
		values[i] = binary.LittleEndian.Uint16(data[2*i:]) ^ globalWordMask(registration, i)
	}
	return values, nil
}

func (values GlobalValues) Encode(registration []byte) ([]byte, error) {
	if len(registration)/2 < len(values) {
		return nil, errors.New("kaguya: invalid global settings table")
	}
	data := make([]byte, 0, 2*len(values))
	for i, value := range values {
		data = binary.LittleEndian.AppendUint16(data, value ^ globalWordMask(registration, i))
	}
	return data, nil
}

func globalWordMask(registration []byte, index int) uint16 {
	return uint16(nativeProgressByte(registration[index])) |
		uint16(nativeProgressByte(registration[len(registration)/2+index]))<<8
}

// MergeGalleryFlags preserves every on-disk registration and fills only
// newly unlocked entries. Each section uses its own half of BmpKey.
func MergeGalleryFlags(data, key []byte, cg, scenes []bool) ([]byte, error) {
	half := len(key)/2
	if half == 0 || len(cg) > half || len(scenes) > len(key)-half {
		return nil, errors.New("kaguya: missing gallery registration data")
	}
	if data == nil {
		data = make([]byte, 8+len(cg)+len(scenes))
		binary.LittleEndian.PutUint32(data, uint32(len(cg)))
		binary.LittleEndian.PutUint32(data[4+len(cg):], uint32(len(scenes)))
	}
	sections, err := gallerySections(data, len(cg), len(scenes))
	if err != nil {
		return nil, err
	}
	for section, entries := range [][]bool{cg, scenes} {
		for i, visible := range entries {
			if visible {
				sections[section][i] = nativeProgressByte(key[section*half+i])
			}
		}
	}
	return data, nil
}

// Patched releases can retain additional registrations after the entries
// known to params.dat. Use each on-disk count to locate the next section,
// but only expose its known prefix. This also preserves any extra flags
// byte-for-byte on merge. Reject truncated tables and unrelated trailers.
func gallerySections(data []byte, cg, scenes int) ([][]byte, error) {
	if len(data) < 8 || cg < 0 || scenes < 0 {
		return nil, errors.New("kaguya: incomplete gallery registration")
	}
	first := int(binary.LittleEndian.Uint32(data))
	if first < cg || first > len(data)-8 {
		return nil, errors.New("kaguya: incompatible gallery registration")
	}
	second := int(binary.LittleEndian.Uint32(data[4+first:]))
	// 有的 5.4 作品把四个附加登记字节放在 CG 与回想之间。
	// 跳过该表时保留原切片，更新回想不能覆盖这四个独立标志。
	if second == 4 && len(data) == first+16+scenes &&
		int(binary.LittleEndian.Uint32(data[12+first:])) == scenes {
		return [][]byte{data[4:4+cg], data[16+first:]}, nil
	}
	if second < scenes || second != len(data)-8-first {
		return nil, errors.New("kaguya: incompatible scene registration")
	}
	return [][]byte{data[4:4+cg], data[8+first:8+first+scenes]}, nil
}
