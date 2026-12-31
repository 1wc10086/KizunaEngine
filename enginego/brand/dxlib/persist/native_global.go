// Package persist serializes the original Lune MED save files. Files kept
// here should remain readable by the Windows engine, not just by Kizuna.
package persist

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
)

const (
	GlobalSize = 0x10c15
	globalCRC  = GlobalSize - 4
)

// NativeGlobal is save00.sav. Preserve the entire record, including bits this
// port does not interpret. The four progress banks and the options block have
// different merge rules in the original executable.
type NativeGlobal struct {
	Mark    uint32
	Read    [0x10000]byte
	CG      [0x800]byte
	Extra   [0x200]byte
	Scene   [0x7d]byte
	Options [100]uint32
}

func nativeCRC(data []byte) uint32 {
	// Delphi starts the reflected IEEE loop at zero and returns the raw
	// accumulator. crc32.Update complements both the input and output.
	return ^crc32.Update(^uint32(0), crc32.IEEETable, data)
}

func DecodeGlobal(data []byte) (*NativeGlobal, error) {
	if len(data) != GlobalSize {
		return nil, fmt.Errorf("dxlib: save00.sav has %d bytes, want %d", len(data), GlobalSize)
	}
	bo := binary.LittleEndian
	if nativeCRC(data[:globalCRC]) != bo.Uint32(data[globalCRC:]) {
		return nil, fmt.Errorf("dxlib: save00.sav checksum does not match")
	}
	g := &NativeGlobal{Mark: bo.Uint32(data)}
	copy(g.Read[:], data[4:0x10004])
	copy(g.CG[:], data[0x10004:0x10804])
	copy(g.Extra[:], data[0x10804:0x10a04])
	copy(g.Scene[:], data[0x10a04:0x10a81])
	for i := range g.Options {
		g.Options[i] = bo.Uint32(data[0x10a81+i*4:])
	}
	return g, nil
}

func (g *NativeGlobal) Encode() []byte {
	b := make([]byte, GlobalSize)
	bo := binary.LittleEndian
	bo.PutUint32(b, g.Mark)
	copy(b[4:], g.Read[:])
	copy(b[0x10004:], g.CG[:])
	copy(b[0x10804:], g.Extra[:])
	copy(b[0x10a04:], g.Scene[:])
	for i, value := range g.Options {
		bo.PutUint32(b[0x10a81+i*4:], value)
	}
	bo.PutUint32(b[globalCRC:], nativeCRC(b[:globalCRC]))
	return b
}

func HasBit(bank []byte, bit int) bool {
	return bit >= 0 && bit/8 < len(bank) && bank[bit/8]&(1<<uint(bit%8)) != 0
}

func SetBit(bank []byte, bit int) bool {
	if bit < 0 || bit/8 >= len(bank) {
		return false
	}
	i, mask := bit/8, byte(1<<uint(bit%8))
	if bank[i]&mask != 0 {
		return false
	}
	bank[i] |= mask
	return true
}

// MergeProgress keeps newly unlocked flags if the original engine wrote to
// disk since this session opened. Preferences come from the current session.
func (g *NativeGlobal) MergeProgress(newer *NativeGlobal) {
	for _, p := range [][2][]byte{
		{g.Read[:], newer.Read[:]}, {g.CG[:], newer.CG[:]},
		{g.Extra[:], newer.Extra[:]}, {g.Scene[:], newer.Scene[:]},
	} {
		for i, v := range p[1] {
			p[0][i] |= v
		}
	}
}

func LoadGlobal(path string) (*NativeGlobal, error) {
	b, err := readExact(path, GlobalSize)
	if err != nil {
		return nil, err
	}
	return DecodeGlobal(b)
}

func SaveGlobal(path string, global *NativeGlobal) error {
	current, err := LoadGlobal(path)
	if err == nil {
		global.Mark = current.Mark
		global.MergeProgress(current)
	} else if !os.IsNotExist(err) {
		// Do not destroy a damaged or foreign original save by guessing.
		return err
	}
	return atomicReplace(path, global.Encode())
}

func readExact(path string, size int) ([]byte, error) {
	if info, err := os.Lstat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() || info.Size() != int64(size) {
		return nil, fmt.Errorf("dxlib: invalid native save length or file type at %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, size)
	_, err = io.ReadFull(f, b)
	return b, err
}

func atomicReplace(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".dxlib-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
