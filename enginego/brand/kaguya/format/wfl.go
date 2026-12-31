package format

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func gameSysSidecar(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	sidecar := ".ari"
	if strings.EqualFold(ext, ".chsarc") {
		sidecar = ".chsari"
	}
	return findKaguyaChild(filepath.Dir(path), strings.TrimSuffix(base, ext)+sidecar, false)
}

func readARI(path string) ([]byte, error) {
	f, err := os.Open(gameSysSidecar(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if size := stat.Size(); size < 4 || size > 32<<20 {
		return nil, errors.New("kaguya: invalid ARI size")
	}
	buf := make([]byte, int(stat.Size()))
	_, err = io.ReadFull(f, buf)
	return buf, err
}

// In WFL1 the directory is a sidecar containing a copy of each inline
// header, without the expanded size. Prefer a sequential read of that index
// over one seek per voice clip. Missing indexes can be rebuilt in memory.
func (a *GameSysArchive) readWFLIndex() error {
	stat, err := a.file.Stat()
	if err != nil {
		return err
	}
	end := stat.Size()
	dir, err := readARI(a.file.Name())
	if err == nil && a.indexRecords(dir, 4, 10, end) == nil && len(a.entries) > 0 {
		return nil
	}
	a.names, dir = nil, nil
	var header [266]byte
	for pos := int64(4); pos < end; {
		if _, err := a.file.ReadAt(header[:4], pos); err != nil {
			return err
		}
		n := int(binary.LittleEndian.Uint32(header[:]))
		if n <= 0 || n > 256 || len(dir)+n+10 > 32<<20 {
			return errors.New("invalid WFL1 record")
		}
		if _, err := a.file.ReadAt(header[4:n+10], pos+4); err != nil {
			return err
		}
		dir = append(dir, header[:n+10]...)
		pos += int64(n+10) + int64(binary.LittleEndian.Uint32(header[n+6:]))
		if binary.LittleEndian.Uint16(header[n+4:]) == 1 {
			pos += 4
		}
	}
	return a.indexRecords(dir, 4, 10, end)
}

// TBLSTR.ARI starts with its own word count. Only dialogue bodies have
// indices. Other records are addressed directly by their offsets in ARC.
func ReadGameSysText(path string, data []byte) ([]GameSysText, map[int32]string, error) {
	if len(data) >= 4 && string(data[:4]) == "UF01" {
		lines, err := ParseGameSysText(data)
		return lines, nil, err
	}
	idx, err := readARI(path)
	if err != nil {
		return nil, nil, err
	}
	return parseWFLText(data, idx)
}

func parseWFLText(data, idx []byte) ([]GameSysText, map[int32]string, error) {
	u32 := binary.LittleEndian.Uint32
	bad := errors.New("kaguya: invalid WFL1 string table")
	if len(data) < 12 || len(idx) < 8 || len(idx)%4 != 0 || int(u32(data)) != len(data) ||
		int(u32(idx)) != len(idx)/4 || len(idx)/4 > len(data)/8+1 {
		return nil, nil, bad
	}
	lines := make([]GameSysText, len(idx)/4)
	labels := make(map[int32]string)
	next := 1
	for p := 4; p < len(data); {
		if len(data)-p < 8 {
			return nil, nil, bad
		}
		size := int64(u32(data[p+4:]))
		if size > int64(len(data)-p-8) {
			return nil, nil, bad
		}
		kind := u32(data[p:])
		raw := data[p+8:p+8+int(size)]
		// Inverted CP932 is followed by a literal NUL and alignment bytes.
		for j, c := range raw {
			if c == 0 {
				raw = raw[:j]
				break
			}
		}
		text := gameSysString(raw)
		if next < len(lines) && int(u32(idx[4*next:])) == p {
			lines[next] = GameSysText{Kind: kind, Text: text}
			next++
		} else {
			labels[int32(p)] = text
		}
		p += 8 + int(size)
	}
	if next != len(lines) {
		return nil, nil, bad
	}
	return lines, labels, nil
}
