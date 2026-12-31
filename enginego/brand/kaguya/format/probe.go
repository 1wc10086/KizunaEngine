package format

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func LooksLikeGame(dir string) bool {
	if dir == "" {
		return false
	}
	return hasScriptParams(dir) || LegacyScriptPath(dir) != "" || ClassicScriptPath(dir) != ""
}

func hasScriptParams(dir string) bool {
	head := make([]byte, len("[SCR-PARAMS]"))
	f, err := os.Open(filepath.Join(dir, "params.dat"))
	if err != nil {
		return false
	}
	defer f.Close()
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return string(head) == "[SCR-PARAMS]"
}

// LegacyScriptPath recognizes the AF01 script/UF01 string-table layout used
// by GAME_SYS editions. They lack params.dat and use a different VM from LINK.
func LegacyScriptPath(dir string) string {
	archive := findKaguyaChild(dir, "ARC", true)
	if archive == "" {
		return ""
	}
	script := findKaguyaChild(archive, "SCR.ARC", false)
	if !hasLegacyScriptArchive(script) {
		return ""
	}
	if !hasLegacyStringTable(findKaguyaChild(archive, "TBLSTR.ARC", false)) &&
		!hasLegacyStringTable(findKaguyaChild(archive, "TBLSTR.CHS", false)) {
		return ""
	}
	return script
}

func findKaguyaChild(parent, name string, directory bool) string {
	path := filepath.Join(parent, name)
	if info, err := os.Stat(path); err == nil && info.IsDir() == directory {
		return path
	}
	children, err := os.ReadDir(parent)
	if err != nil {
		return ""
	}
	for _, child := range children {
		if strings.EqualFold(child.Name(), name) {
			path := filepath.Join(parent, child.Name())
			if info, err := os.Stat(path); err == nil && info.IsDir() == directory {
				return path
			}
		}
	}
	return ""
}

func hasLegacyScriptArchive(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var head [16]byte
	if _, err := io.ReadFull(file, head[:]); err != nil {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	index := int64(binary.LittleEndian.Uint32(head[8:])) + 8
	nameSize := int64(binary.LittleEndian.Uint32(head[12:]))
	header := int64(12)
	switch string(head[:4]) {
	case "WFL1":
		header, index = 4, info.Size()
		nameSize = int64(binary.LittleEndian.Uint32(head[4:]))
	case "UF01":
		header = 8
		index = int64(binary.LittleEndian.Uint32(head[4:])) + 4
		nameSize = int64(binary.LittleEndian.Uint32(head[8:]))
	case "AF01":
	default:
		return false
	}
	payload := header + nameSize + 10
	if nameSize <= 0 || nameSize > 256 || payload+12 > index || index > info.Size() || header != 4 && index+4 > info.Size() {
		return false
	}
	var entry [18]byte
	if _, err := file.ReadAt(entry[:], payload-6); err != nil {
		return false
	}
	// Some WFL1 editions sort eventfg.tbl before the first scenario.
	// Check a real SCR entry through the sidecar instead of requiring it
	// to be the first payload. Retain the normal fast path for scripts.
	if header == 4 {
		var tag [8]byte
		if _, err := file.ReadAt(tag[:], payload); err == nil && tag != [8]byte{1, 12, 13, 10, 12, ';', 3, 5} {
			a, err := OpenGameSysArchive(path)
			if err != nil {
				return false
			}
			defer a.Close()
			b, err := a.Read("init.scr")
			return err == nil && len(b) >= 12 && bytes.Equal(b[:8], []byte{1, 12, 13, 10, 12, ';', 3, 5}) &&
				int64(binary.LittleEndian.Uint32(b[8:])) == int64(len(b)-12)
		}
	}
	// The script archive begins with a plain SCR record. Check its header,
	// avoiding false positives from resource-only AF01 archives.
	size := int64(binary.LittleEndian.Uint32(entry[2:]))
	return binary.LittleEndian.Uint16(entry[:]) == 0 &&
		size >= 12 && payload+size <= index &&
		bytes.Equal(entry[6:14], []byte{1, 12, 13, 10, 12, ';', 3, 5}) &&
		int64(binary.LittleEndian.Uint32(entry[14:])) == size-12
}

func hasLegacyStringTable(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var head [8]byte
	if _, err := io.ReadFull(file, head[:]); err != nil {
		return false
	}
	if string(head[:4]) != "UF01" {
		info, err := file.Stat()
		if err != nil || int64(binary.LittleEndian.Uint32(head[:])) != info.Size() {
			return false
		}
		idx, err := os.Open(gameSysSidecar(path))
		if err != nil {
			return false
		}
		defer idx.Close()
		stat, err := idx.Stat()
		if err != nil || stat.Size() < 8 || stat.Size() > 32<<20 {
			return false
		}
		_, err = io.ReadFull(idx, head[:])
		return err == nil && int64(binary.LittleEndian.Uint32(head[:]))*4 == stat.Size()
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	index := int64(binary.LittleEndian.Uint32(head[4:]))
	countBytes := info.Size() - index
	if index < 16 || countBytes < 4 || countBytes%4 != 0 {
		return false
	}
	var first [4]byte
	if _, err := file.ReadAt(first[:], index); err != nil {
		return false
	}
	offset := int64(binary.LittleEndian.Uint32(first[:]))
	return offset >= 8 && offset+8 <= index
}

// FindGameDir accepts a game directory or a single installation wrapper.
func FindGameDir(dir string) (string, bool) {
	if LooksLikeGame(dir) {
		return dir, true
	}
	children, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, child := range children {
		if child.IsDir() {
			path := filepath.Join(dir, child.Name())
			if LooksLikeGame(path) {
				return path, true
			}
		}
	}
	return "", false
}
