package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const gameSysMaxEntry = 96 << 20

// GameSysArchive indexes AF01, UF01 and WFL1 once and reads entries on demand. Large audio
// and background archives can stay mapped to a file descriptor.
type GameSysArchive struct {
	file    *os.File
	entries map[string]gameSysEntry
	names   []string
}

type gameSysEntry struct {
	offset int64
	size, unpacked uint32
	packed, inlineSize, shortWindow bool
}

func OpenGameSysArchive(path string) (*GameSysArchive, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	archive := &GameSysArchive{file: file}
	if err := archive.readIndex(); err != nil {
		file.Close()
		return nil, fmt.Errorf("kaguya: %s: %w", filepath.Base(path), err)
	}
	return archive, nil
}

func (a *GameSysArchive) readIndex() error {
	var head [12]byte
	if _, err := io.ReadFull(a.file, head[:]); err != nil {
		return err
	}
	if string(head[:4]) == "LIN2" || string(head[:4]) == "LINK" {
		return a.readClassicIndex(head[:])
	}
	if string(head[:4]) == "WFL1" || string(head[:4]) == "FL03" || string(head[:4]) == "FL04" {
		return a.readWFLIndex()
	}
	legacy := string(head[:4]) == "UF01"
	if !legacy && string(head[:4]) != "AF01" {
		return errors.New("invalid AF01 signature")
	}
	info, err := a.file.Stat()
	if err != nil {
		return err
	}
	index := int64(binary.LittleEndian.Uint32(head[8:])) + 8
	header, record := 12, 14
	// UF01 omits the duplicate expanded size from the directory. Keep
	// the inline size with the payload to avoid a seek per voice clip.
	if legacy {
		index = int64(binary.LittleEndian.Uint32(head[4:])) + 4
		header, record = 8, 10
	}
	size := info.Size() - index
	if index < int64(header) || size <= 0 || size > 32<<20 {
		return errors.New("invalid AF01 directory extent")
	}
	dir := make([]byte, int(size))
	if _, err := a.file.ReadAt(dir, index); err != nil {
		return err
	}
	return a.indexRecords(dir, header, record, index)
}

func (a *GameSysArchive) indexRecords(dir []byte, header, record int, index int64) error {
	legacy := record == 10
	a.entries = make(map[string]gameSysEntry)
	dataPos := int64(header)
	for len(dir) > 0 {
		if len(dir) < record {
			return io.ErrUnexpectedEOF
		}
		nameSize := int(binary.LittleEndian.Uint32(dir))
		if nameSize <= 0 || nameSize > 256 || nameSize > len(dir)-record {
			return errors.New("invalid AF01 filename length")
		}
		name := gameSysKey(gameSysString(dir[4 : 4+nameSize]))
		meta := dir[4+nameSize:]
		flags := binary.LittleEndian.Uint16(meta)
		unpacked := binary.LittleEndian.Uint32(meta[record-8:])
		entry := gameSysEntry{offset: dataPos + int64(10+nameSize), size: unpacked}
		if flags == 1 {
			if legacy {
				entry.inlineSize = true
			} else {
				entry.offset += 4
			}
			entry.size = binary.LittleEndian.Uint32(meta[2:])
			entry.unpacked, entry.packed = unpacked, true
		}
		dataPos = entry.offset + int64(entry.size)
		if entry.inlineSize {
			dataPos += 4
		}
		if dataPos > index || name == "" {
			return errors.New("invalid AF01 entry extent")
		}
		if _, ok := a.entries[name]; !ok {
			a.entries[name] = entry
			a.names = append(a.names, name)
		}
		dir = meta[record-4:]
	}
	if header == 4 && dataPos != index {
		return errors.New("WFL1 index does not cover archive")
	}
	return nil
}

func (a *GameSysArchive) Close() error { return a.file.Close() }

func (a *GameSysArchive) Names() []string { return append([]string(nil), a.names...) }

func (a *GameSysArchive) Has(name string) bool {
	_, ok := a.entries[gameSysKey(name)]
	return ok
}

func (a *GameSysArchive) Read(name string) ([]byte, error) {
	entry, ok := a.entries[gameSysKey(name)]
	if !ok {
		return nil, os.ErrNotExist
	}
	if entry.size > gameSysMaxEntry || entry.unpacked > gameSysMaxEntry {
		return nil, errors.New("kaguya: AF01 entry exceeds resource limit")
	}
	size := int(entry.size)
	if entry.inlineSize {
		size += 4
	}
	data := make([]byte, size)
	if _, err := a.file.ReadAt(data, entry.offset); err != nil {
		return nil, err
	}
	if entry.shortWindow {
		return unpackShortWindow(data)
	}
	if entry.packed {
		if entry.inlineSize {
			entry.unpacked, data = binary.LittleEndian.Uint32(data), data[4:]
		}
		if entry.unpacked > gameSysMaxEntry || uint64(entry.unpacked) > uint64(entry.size)*8 {
			return nil, errors.New("kaguya: invalid AF01 expansion")
		}
		return unpackGameSysLZSS(data, int(entry.unpacked))
	}
	return data, nil
}

// AF01 specifies the decompressed extent. Unlike LINK, a zero window
// position is a valid copy source and does not terminate the record.
func unpackGameSysLZSS(data []byte, size int) ([]byte, error) {
	out := make([]byte, size)
	reader := msbBits{data: data}
	var window [4096]byte
	pos := 1
	for i := 0; i < len(out); {
		switch reader.bit() {
		case 0:
			from, count := reader.getBits(12), reader.getBits(4)
			if from < 0 || count < 0 || count+2 > len(out)-i {
				return nil, errors.New("kaguya: invalid AF01 back reference")
			}
			for n := range count + 2 {
				value := window[(from+n)&4095]
				window[pos], out[i] = value, value
				pos = (pos + 1) & 4095
				i++
			}
		case 1:
			value := reader.getBits(8)
			if value < 0 {
				return nil, io.ErrUnexpectedEOF
			}
			window[pos], out[i] = byte(value), byte(value)
			pos = (pos + 1) & 4095
			i++
		default:
			return nil, io.ErrUnexpectedEOF
		}
	}
	return out, nil
}

func gameSysKey(name string) string {
	return strings.ToLower(strings.TrimLeft(strings.ReplaceAll(name, "\\", "/"), "/"))
}

// GameSysString decodes the byte-inverted CP932 convention used by AF01
// names, UF01 strings and inline SCR string operands.
func GameSysString(data []byte) string { return gameSysString(data) }

func gameSysString(data []byte) string {
	if end := bytes.IndexByte(data, 255); end >= 0 {
		data = data[:end]
	}
	raw := make([]byte, len(data))
	for i, b := range data {
		raw[i] = ^b
	}
	return decodeCP932Plain(raw)
}

type GameSysText struct {
	Kind uint32
	Text string
}

// ParseGameSysText reads UF01's indexed string records. Record indices
// correspond directly to the operands in opcode 0x13 and the choice table.
func ParseGameSysText(data []byte) ([]GameSysText, error) {
	if len(data) < 20 || string(data[:4]) != "UF01" {
		return nil, errors.New("kaguya: invalid UF01 string table")
	}
	index := int64(binary.LittleEndian.Uint32(data[4:]))
	if index < 16 || index >= int64(len(data)) || (int64(len(data))-index)%4 != 0 {
		return nil, errors.New("kaguya: invalid UF01 index extent")
	}
	count := (len(data) - int(index)) / 4
	lines := make([]GameSysText, count)
	for i := range lines {
		pos := int64(binary.LittleEndian.Uint32(data[int(index)+4*i:]))
		if pos < 8 || pos+8 > index {
			return nil, fmt.Errorf("kaguya: invalid UF01 record %d", i)
		}
		size := int64(binary.LittleEndian.Uint32(data[pos+4:]))
		if pos+8+size > index {
			return nil, fmt.Errorf("kaguya: truncated UF01 text %d", i)
		}
		lines[i] = GameSysText{binary.LittleEndian.Uint32(data[pos:]), gameSysString(data[pos+8 : pos+8+size])}
	}
	return lines, nil
}

// GameSysTile describes a rectangle in an APS3 atlas and its position on the
// game canvas. The shared sprite decoder still owns the pixel payload.
type GameSysTile struct {
	Index, Ticks int
	X, Y, Left, Top, Width, Height int
}

func GameSysTiles(data []byte) ([]GameSysTile, error) {
	if len(data) < 9 || string(data[:5]) != "\x04APS3" {
		var tiles []GameSysTile
		_, err := decodeParts(data, &tiles, false)
		return tiles, err
	}
	count := uint64(binary.LittleEndian.Uint32(data[5:]))
	if count > 1000 || count*33 > uint64(len(data)-9) {
		return nil, fmt.Errorf("kaguya: invalid APS3 tile count")
	}
	data = data[9:]
	tiles := make([]GameSysTile, 0, count)
	for range count {
		if len(data) < 5 || int(data[4])+33 > len(data) {
			return nil, io.ErrUnexpectedEOF
		}
		n := int(data[4])
		id := int(binary.LittleEndian.Uint32(data))
		meta := data[5+n:]
		if n != 0 {
			left, top := imgI32(meta, 0), imgI32(meta, 4)
			tiles = append(tiles, GameSysTile{
				Index: id, Left: left, Top: top, Width: imgI32(meta, 8)-left, Height: imgI32(meta, 12)-top,
				Ticks: imgI32(meta, 16), X: imgI32(meta, 20), Y: imgI32(meta, 24),
			})
		}
		data = meta[28:]
	}
	return tiles, nil
}

func DecodeGameSysPicture(data []byte) (*Image, error) {
	if len(data) >= 2 && string(data[:2]) == "AO" {
		return decodeAO(data, true)
	}
	if len(data) >= 5 && string(data[:5]) == "\x04APS3" {
		return decodeAPS3(data, true)
	}
	// 早期 PARTS 把覆盖率放在 24 位 AP 的第四字节。白色文字
	// 的 RGB 完全相同，按普通背景强制不透明会把整块按钮涂白。
	if len(data) >= 4 {
		if n := imgI16(data, 0); n > 0 && n <= 1000 {
			return decodeParts(data, nil, true)
		}
	}
	return DecodeVRMImage(data)
}
