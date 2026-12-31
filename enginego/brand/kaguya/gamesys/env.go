package gamesys

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

// The fixed prefix ends before four variable-length CP932 names and five key
// maps. Patch the original byte slice so customized names and bindings survive.
type gameEnvironment struct {
	legacy legacyEnvironment
	data []byte
	layout compactEnv
	dirty, readOnly, dorm bool
	audioIndex map[string]map[string]string
}

func (e *gameEnvironment) value(offset int) int {
	field := offset
	if e.layout != 0 {
		field = e.layout.field(offset)
		if field < 0 {
			switch offset {
			case 8:
				return 1
			case 0x74:
				return 100
			}
			return 0
		}
	}
	if field < 0 || field > len(e.data)-4 {
		return 0
	}
	v := int(int32(binary.LittleEndian.Uint32(e.data[field:])))
	if e.layout.attenuation(offset) {
		return min(100, max(0, 100+v/40))
	}
	return v
}

func (e *gameEnvironment) set(offset, value int) {
	field := offset
	if e.layout != 0 {
		field = e.layout.field(offset)
	}
	if field < 0 || field > len(e.data)-4 || e.value(offset) == value {
		return
	}
	if e.legacy.raw != nil {
		e.legacy.patch(offset, value)
	}
	if e.layout.attenuation(offset) {
		value = (value-100)*40
	}
	binary.LittleEndian.PutUint32(e.data[field:], uint32(value))
	e.dirty = true
}

func (e *gameEnvironment) enabled(offset int) bool { return e.value(offset) != 0 }

func (e *gameEnvironment) opacity() int {
	return (255-min(255, max(0, e.value(0x24))))*256/255
}

func (e *gameEnvironment) autoWait() int {
	return max(0, min(100, 100-e.value(0x20)/50))
}

func (s *Session) loadEnvironment() {
	e := &s.env
	*e = gameEnvironment{}
	// KA-0125 also uses separate slider fills, but its gallery, system
	// and slot atlases use the standard layout. Only KA-0128 has a frame.
	for _, name := range s.archives["parts"].Names() {
		if name == "system/sys_frame.ap3" {
			e.dorm = true
			break
		}
	}
	e.audioIndex = make(map[string]map[string]string)
	file := filepath.Join(s.saveDir, "env.ini")
	e.layout = compactLayout(s.progress.product)
	info, err := os.Stat(file)
	if err == nil && info.Size() >= 5*88*4 && info.Size() <= 1<<20 {
		e.data, err = os.ReadFile(file)
		if err == nil && e.layout != 0 && validKeyMaps(e.data, int(e.layout)) {
			return
		}
		if err == nil && e.loadLegacy(s.progress.product, e.data) {
			return
		}
		if err == nil && validEnvironment(e.data) {
			e.layout = 0
			return
		}
	}
	// A new installation needs a full KeyConfig. A damaged or newer file is
	// preserved on disk until its layout can be interpreted safely.
	e.readOnly = !os.IsNotExist(err)
	if !e.readOnly && legacyKeyOffset(s.progress.product) != 0 {
		raw := newLegacyEnvironment(s.progress.product, s.info.Width, s.info.Height)
		if e.loadLegacy(s.progress.product, raw) {
			e.dirty = true
			return
		}
	}
	if e.layout != 0 {
		e.data = newCompactEnvironment(e.layout)
	} else {
		e.data = defaultEnvironment(e.dorm)
	}
	e.dirty = !e.readOnly
}

func validEnvironment(data []byte) bool {
	p := 0x378
	for range 4 {
		for p < len(data) && data[p] != 0 {
			p++
		}
		p++
	}
	return validKeyMaps(data, p)
}

func validKeyMaps(data []byte, p int) bool {
	for range 5*88 {
		if p > len(data)-4 {
			return false
		}
		n := binary.LittleEndian.Uint32(data[p:])
		p += 4
		if uint64(n)*4 > uint64(len(data)-p) {
			return false
		}
		p += int(n)*4
	}
	return p == len(data)
}

func (s *Session) saveEnvironment() error {
	e := &s.env
	if !e.dirty {
		return nil
	}
	if e.readOnly {
		return fmt.Errorf("kaguya: cannot overwrite unrecognized SAVE/env.ini")
	}
	data := e.data
	if e.legacy.raw != nil {
		data = e.legacy.raw
	}
	if err := writeAtomic(filepath.Join(s.saveDir, "env.ini"), data); err != nil {
		return err
	}
	e.dirty = false
	return nil
}

func defaultEnvironment(dorm bool) []byte {
	e := gameEnvironment{data: make([]byte, 0x378, 0xc24)}
	for i, v := range []int{
		1,1,1,1,1,1,1,25,2000,127,1,1,1,1,1,0,0,0,0,0,0,0,
		1,1,1,1,1,1,1,100,75,100,100,1,0,-1,0,-1,12,
	} {
		e.set(i*4, v)
	}
	for off := 0x9c; off < 0x228; off += 4 {
		e.set(off, 1)
	}
	for off := 0x228; off <= 0x2fc; off += 4 {
		e.set(off, 100)
	}
	for off := 0x2fc; off < 0x34c; off += 8 {
		e.set(off, 100)
	}
	e.set(0x34c, 1)
	if dorm {
		e.set(0, 0)
		e.set(0x24, 165)
		e.set(0x34c, 2)
	}
	e.set(0x350, 1)
	e.set(0x364, 1280)
	e.set(0x368, 720)
	e.set(0x36c, 1)
	e.set(0x370, 1)
	// Original placeholder names, テスト and 太郎, twice in CP932.
	for range 2 {
		e.data = append(e.data, 0x83,0x65,0x83,0x58,0x83,0x67,0,0x91,0xbe,0x98,0x59,0)
	}
	return appendKeyMaps(e.data, false)
}

func appendKeyMaps(data []byte, compact bool) []byte {
	maps := [5][88][]uint32{
		{32:{0},33:{1},34:{2},35:{3},36:{4},37:{5}},
		{{38,104},{40,98},{37,100},{39,102},{13,32},{27},{33},{34},{8},{82},{65},{17},
			{90},{77},{16},{83},{76},{73},{112},{113},{67},{70},{68},{74},{32},{88},{86},{66},{78},{72},{79},{9}},
		{{0},{1},{2},{3},{5},{6},{11},{10},{13},{14},{12},{9},{4},{7},{8}},
		{{0},{1},{2},{3},nil,{6},{11},{10},{13},{14},{12},{9},{5},{7},{8},18:{4}},
		{{200,72},{208,80},{203,75},{205,77},{28,57},{1},{201},{209},{14},{19},{30},{29,157},{44},
			{50},{42,54},{31},{38},{23},{59},{60},{46},{33},{32},{36},{57},{45},28:{49},29:{35},31:{15}},
	}
	if compact {
		maps[0] = [88][]uint32{27:{0},28:{1},29:{2},30:{3},31:{4},32:{5}}
		maps[1][26] = []uint32{78}
		maps[4][26] = []uint32{49}
		clear(maps[1][27:])
		clear(maps[4][27:])
	}
	for _, keys := range maps {
		for _, codes := range keys {
			data = binary.LittleEndian.AppendUint32(data, uint32(len(codes)))
			for _, code := range codes {
				data = binary.LittleEndian.AppendUint32(data, code)
			}
		}
	}
	return data
}
