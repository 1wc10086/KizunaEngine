package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"

	"golang.org/x/text/encoding/japanese"
)

const (
	environmentMama = 0x260100
	environmentCamo = 0xa00100
	environmentSummer = 0x9f0100
)

// CSaveData serializes the startup-dialog flag as the very first byte.
// Toggling it must not make the mixer, names or display record unrecognizable.
func environmentLayout(data []byte) uint32 {
	return binary.LittleEndian.Uint32(data) &^ 1
}

// These releases have different product IDs but the same variable-length
// sound tree, two CP932 names and 46-byte message preferences.
func compactEnvironment(version uint32) bool {
	switch version {
	case environmentCamo, environmentSummer, 0x2910100, 0x2510100, 0x2710100, 0x25c0100,
		0x2b60000, 0x2580100, 0x26a0100, 0x45f0100:
		return true
	}
	return false
}

func dualWindowEnvironment(version uint32) bool {
	switch version {
	case 0x3300100, 0x27b0100, 0x31b0100,
		0x3170100, 0x2eb0100, 0x54f0100, 0x3710100, 0x3390100, 0x21c0000:
		return true
	}
	return false
}

// EnvironmentVolumes reads the three top-level mixer groups in a v5.8
// env.ini. The groups are serialized before the nested per-character volumes
// and use a NUL-terminated CP932 name, a type byte and a little-endian value.
func EnvironmentVolumes(data []byte) (bgm, effects, voice int, ok bool) {
	offsets, ok := environmentVolumeOffsets(data)
	if !ok {
		return 0, 0, 0, false
	}
	return int(binary.LittleEndian.Uint32(data[offsets[0]:])),
		int(binary.LittleEndian.Uint32(data[offsets[1]:])),
		int(binary.LittleEndian.Uint32(data[offsets[2]:])), true
}

// SetEnvironmentVolumes 只更新原版文件中识别出的三组音量。其它设置
// 和未识别的字段原样保留。调用方只在解析成功后写回磁盘。
func SetEnvironmentVolumes(data []byte, bgm, effects, voice int) error {
	offsets, ok := environmentVolumeOffsets(data)
	if !ok {
		return errors.New("kaguya: unrecognized v5.8 environment settings")
	}
	values := [...]int{bgm, effects, voice}
	for _, value := range values {
		if value < 0 || value > 100 {
			return errors.New("kaguya: mixer volume outside 0–100")
		}
	}
	for i, offset := range offsets {
		binary.LittleEndian.PutUint32(data[offset:], uint32(values[i]))
	}
	return nil
}

func environmentVolumeOffsets(data []byte) (offsets [3]int, ok bool) {
	if _, _, _, levels, found := earlyEnvironment(data); found {
		return levels, true
	}
	return environmentVolumeRecord(data, true)
}

func environmentVolumeRecord(data []byte, allowCamo bool) (offsets [3]int, ok bool) {
	if len(data) < 20 {
		return offsets, false
	}
	version := environmentLayout(data)
	if version != environmentMama && version != 0x2810100 && !dualWindowEnvironment(version) && version != 0x100 && !(allowCamo && compactEnvironment(version)) {
		return offsets, false
	}
	records := binary.LittleEndian.Uint32(data[12:])
	if uint64(records) > uint64(len(data)-20)/16 {
		return offsets, false
	}
	pos := 16+16*int(records)
	if binary.LittleEndian.Uint32(data[pos:]) != 3 {
		return offsets, false
	}
	pos += 4
	for range 3 {
		end := bytes.IndexByte(data[pos:], 0)
		if end < 0 || len(data)-pos-end < 6 || data[pos+end+1] != 0 {
			return offsets, false
		}
		offset := pos + end + 2
		value := binary.LittleEndian.Uint32(data[offset:])
		if value > 100 {
			return offsets, false
		}
		switch decodeCP932Plain(data[pos : pos+end]) {
		case "BGM":
			offsets[0] = offset
		case "効果音":
			offsets[1] = offset
		case "音声":
			offsets[2] = offset
		}
		pos = offset + 4
	}
	return offsets, offsets[0] != 0 && offsets[1] != 0 && offsets[2] != 0
}

// EnvironmentNames locates the two names after the variable-length sound
// tree. Other preferences and unknown bytes stay in their original encoding.
func EnvironmentNames(data []byte) (first, last string, ok bool) {
	start, split, end, ok := environmentNameRange(data, true)
	if !ok {
		return "", "", false
	}
	return decodeCP932Plain(data[start:split]), decodeCP932Plain(data[split+1:end]), true
}

func WithEnvironmentNames(data []byte, first, last string) ([]byte, error) {
	start, split, end, ok := environmentNameRange(data, true)
	if !ok {
		return nil, errors.New("kaguya: unrecognized native name fields")
	}
	encode := func(text string, original []byte) ([]byte, error) {
		if text == decodeCP932Plain(original) {
			return original, nil
		}
		if strings.ContainsRune(text, 0) {
			return nil, errors.New("kaguya: name contains a NUL character")
		}
		encoded, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(text))
		if err != nil {
			return nil, errors.New("kaguya: name contains characters outside CP932")
		}
		return encoded, nil
	}
	left, err := encode(first, data[start:split])
	if err != nil {
		return nil, err
	}
	right, err := encode(last, data[split+1:end])
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(data)+len(left)+len(right)-(end-start-1))
	out = append(out, data[:start]...)
	out = append(out, left...)
	out = append(out, 0)
	out = append(out, right...)
	return append(out, data[end:]...), nil
}

// EnvironmentCharacterFlag reads the enable byte of an original character sound
// group. Programs 16 and 17 address these groups by their zero-based index.
func EnvironmentCharacterFlag(data []byte, index int, name string) (enabled, ok bool) {
	offset, ok := environmentCharacterFlagOffset(data, index, name)
	return ok && data[offset] != 0, ok
}

func SetEnvironmentCharacterFlag(data []byte, index int, name string, enabled bool) bool {
	offset, ok := environmentCharacterFlagOffset(data, index, name)
	if ok {
		data[offset] = 0
		if enabled {
			data[offset] = 1
		}
	}
	return ok
}

func environmentCharacterFlagOffset(data []byte, index int, name string) (int, bool) {
	offset := -1
	_, ok := environmentAfterSounds(data, func(i int, group []byte, pos int) {
		if i == index && decodeCP932Plain(group) == name && data[pos] <= 1 {
			offset = pos
		}
	})
	return offset, ok && offset >= 0
}

func environmentCString(r *kaguyaReader) []byte {
	if r.err != nil {
		return nil
	}
	n := bytes.IndexByte(r.data[r.pos:], 0)
	if n < 0 {
		r.fail("environment: unterminated name")
		return nil
	}
	return r.take(n+1)[:n]
}

func environmentAfterSounds(data []byte, group func(index int, name []byte, flag int)) (kaguyaReader, bool) {
	return walkEnvironmentSounds(data, group, nil)
}

func walkEnvironmentSounds(data []byte, group func(int, []byte, int), item func(int, []byte, int)) (kaguyaReader, bool) {
	volumes, ok := environmentVolumeRecord(data, true)
	if !ok {
		return kaguyaReader{}, false
	}
	version := environmentLayout(data)
	if version != environmentMama && version != 0x2810100 && !dualWindowEnvironment(version) && !compactEnvironment(version) {
		return kaguyaReader{}, false
	}
	r := kaguyaReader{data: data, pos: max(volumes[0], volumes[1], volumes[2]) + 4}
	readItems := func(owner int) {
		for range r.count(6) {
			if r.err != nil {
				break
			}
			name := environmentCString(&r)
			kind := r.u8()
			pos := r.pos
			level := r.i32()
			if item != nil && r.err == nil && kind == 0 && level >= 0 && level <= 100 {
				item(owner, name, pos)
			}
		}
	}
	r.u8() // sound tree flag
	for index := range r.count(1) {
		if r.err != nil {
			break
		}
		if r.u8() == 0 {
			continue
		}
		name := environmentCString(&r)
		pos := r.pos
		r.u8()
		if r.err == nil && group != nil {
			group(index, name, pos)
		}
		readItems(index)
	}
	readItems(-1)
	return r, r.err == nil
}

func environmentNameRange(data []byte, allowCamo bool) (start, split, end int, ok bool) {
	if allowCamo {
		if a, b, c, _, found := earlyEnvironment(data); found {
			return a, b, c, true
		}
	}
	r, ok := environmentAfterSounds(data, nil)
	if !ok {
		return 0, 0, 0, false
	}
	r.take(3*4 + 1) // text speed, window flags, delay, and an option byte
	start = r.pos
	environmentCString(&r)
	split = r.pos - 1
	environmentCString(&r)
	end = r.pos - 1
	// Both editions serialize the sound and name fields alike, but
	// CAMOCAMO writes a shorter settings record after the last name.
	size := 63
	if compactEnvironment(environmentLayout(data)) {
		if !allowCamo {
			return 0, 0, 0, false
		}
		size = 46
	}
	return start, split, end, r.err == nil && r.remaining() >= size
}

// EnvironmentTextSpeed reads the four-step message speed next to the
// interface settings following the sound tree.
func EnvironmentTextSpeed(data []byte) (int, bool) {
	start, _, _, ok := environmentNameRange(data, true)
	if !ok {
		return 0, false
	}
	speed := binary.LittleEndian.Uint32(data[start-13:])
	return int(speed), speed >= 1 && speed <= 4
}

// EnvironmentMessagePlate reads CAMOCAMO's text window RGB and transparency.
// CAMOCAMO serializes both immediately after the two protagonist names.
func EnvironmentMessagePlate(data []byte) (color uint32, transparency int, ok bool) {
	if len(data) < 4 || !compactEnvironment(environmentLayout(data)) && !EarlyEnvironment(data) {
		return 0, 0, false
	}
	_, _, end, ok := environmentNameRange(data, true)
	if !ok {
		return 0, 0, false
	}
	rgb := data[end+1 : end+5]
	value := binary.LittleEndian.Uint32(data[end+5:])
	if rgb[3] != 0 || value > 256 {
		return 0, 0, false
	}
	return 0xff000000 | uint32(rgb[0])<<16 | uint32(rgb[1])<<8 | uint32(rgb[2]), int(value), true
}

// SetCamoDisplay patches only the two known scalar fields. The opaque tail
// differs from other LINK games, even with an identical params version.
func SetCamoDisplay(data []byte, speed, transparency int) bool {
	if _, _, ok := EnvironmentMessagePlate(data); !ok || speed < 1 || speed > 4 || transparency < 0 || transparency > 256 {
		return false
	}
	start, _, end, ok := environmentNameRange(data, true)
	if !ok {
		return false
	}
	binary.LittleEndian.PutUint32(data[start-13:], uint32(speed))
	binary.LittleEndian.PutUint32(data[end+5:], uint32(transparency))
	return true
}

// EnvironmentBus locates a nested gain in the native sound tree. Character
// owner indices are separate from the final, unnamed effects collection (-1).
// Offsets are only valid for the buffer just parsed. Always re-read env.ini
// before editing because name changes and different editions alter its layout.
func EnvironmentBus(data []byte, owner int, label string) (int, bool) {
	at := -1
	_, ok := walkEnvironmentSounds(data, nil, func(group int, name []byte, pos int) {
		if group == owner && decodeCP932Plain(name) == label {
			at = pos
		}
	})
	return at, ok && at >= 0
}

// CamoColors reads RGBX tuples in the compact message preferences. The
// name lengths vary, so the positions must follow the two native C strings.
func CamoColors(data []byte) (colors [3]uint32, ok bool) {
	if _, _, ok := EnvironmentMessagePlate(data); !ok {
		return colors, false
	}
	_, _, end, ok := environmentNameRange(data, true)
	if !ok {
		return colors, false
	}
	for i, offset := range [...]int{12, 16, 0} {
		p := data[end+1+offset:]
		if p[3] != 0 {
			return colors, false
		}
		colors[i] = 0xff000000 | uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
	}
	return colors, true
}

func SetCamoColors(data []byte, colors [3]uint32) bool {
	if _, ok := CamoColors(data); !ok {
		return false
	}
	_, _, end, _ := environmentNameRange(data, true)
	for i, offset := range [...]int{12, 16, 0} {
		p := data[end+1+offset:]
		p[0], p[1], p[2] = byte(colors[i]>>16), byte(colors[i]>>8), byte(colors[i])
	}
	return true
}

// LINKDisplay reads the normal-scene window in the two-window editions.
// env.ini stores transparency (65% -> 166), while the compositor takes alpha.
// The second window follows at +8 and has its own independent setting.
func LINKDisplay(data []byte) (speed, transparency int, ok bool) {
	start, _, end, ok := environmentNameRange(data, false)
	if !ok {
		return 0, 0, false
	}
	if !dualWindowEnvironment(environmentLayout(data)) {
		return 0, 0, false
	}
	step := binary.LittleEndian.Uint32(data[start-13:])
	value := binary.LittleEndian.Uint32(data[end+5:])
	return int(step), int(value), step >= 1 && step <= 4 && value <= 256
}

func SetLINKDisplay(data []byte, speed, transparency int) bool {
	if _, _, ok := LINKDisplay(data); !ok || speed < 1 || speed > 4 || transparency < 0 || transparency > 256 {
		return false
	}
	start, _, end, _ := environmentNameRange(data, false)
	binary.LittleEndian.PutUint32(data[start-13:], uint32(speed))
	binary.LittleEndian.PutUint32(data[end+5:], uint32(transparency))
	return true
}
