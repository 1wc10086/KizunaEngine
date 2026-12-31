package format

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SEEN.TXT: the scenario archive.
//
// The file starts with a table of 10 000 (offset, length) pairs, one per
// scenario number; a zero offset marks an absent scenario. Loose
// SEENnnnn.TXT files next to the archive override its entries (patches and
// translations ship them this way).

// tocEntries is the fixed size of the archive table.
const tocEntries = 10_000

type archiveSource struct {
	packed bool
	offset int
	length int
	loose  string
}

// KeySource records where the second-level XOR key came from.
type KeySource int

const (
	KeyNotNeeded KeySource = iota
	KeyKnown
	KeyDerived
	KeyMissing
)

// Archive is an opened SEEN.TXT plus loose scenario overrides.
type Archive struct {
	path      string
	data      []byte
	entries   map[int32]archiveSource
	numbers   []int32
	cache     map[int32]*Scenario
	xor2      *Xor2Key
	KeyOrigin KeySource
	Nls       Nls
}

// OpenArchive reads SEEN.TXT (it may be missing when only loose files
// exist). regname is #REGNAME, used to pick a known second-level key.
func OpenArchive(path, regname string, nls Nls) (*Archive, error) {
	var data []byte
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		if data, err = os.ReadFile(path); err != nil {
			return nil, fmt.Errorf("format: failed to read %s: %w", path, err)
		}
	}
	archive := &Archive{
		path:      path,
		data:      data,
		entries:   make(map[int32]archiveSource),
		cache:     make(map[int32]*Scenario),
		KeyOrigin: KeyNotNeeded,
		Nls:       nls,
	}
	if len(data) >= tocEntries*8 {
		for index := 0; index < tocEntries; index++ {
			at := index * 8
			offset := int(leU32(data[at:]))
			length := int(leU32(data[at+4:]))
			if offset != 0 && offset+length <= len(data) {
				archive.entries[int32(index)] = archiveSource{packed: true, offset: offset, length: length}
			}
		}
	}
	if directory := filepath.Dir(path); directory != "" {
		if listing, err := os.ReadDir(directory); err == nil {
			for _, entry := range listing {
				name := strings.ToUpper(entry.Name())
				if len(name) == 12 && strings.HasPrefix(name, "SEEN") && strings.HasSuffix(name, ".TXT") && digitsOnly(name[4:8]) {
					number := int32(atoiDigits(name[4:8]))
					archive.entries[number] = archiveSource{loose: filepath.Join(directory, entry.Name())}
				}
			}
		}
	}
	if len(archive.entries) == 0 {
		return nil, fmt.Errorf("format: no scenarios found at %s", path)
	}
	for number := range archive.entries {
		archive.numbers = append(archive.numbers, number)
	}
	sort.Slice(archive.numbers, func(i, j int) bool { return archive.numbers[i] < archive.numbers[j] })
	archive.selectXor2Key(regname)
	return archive, nil
}

func leU32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func digitsOnly(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return len(text) > 0
}

func atoiDigits(text string) int {
	value := 0
	for i := 0; i < len(text); i++ {
		value = value*10 + int(text[i]-'0')
	}
	return value
}

// selectXor2Key decides whether this title needs the second-level XOR and
// finds the key from the registry name or statistically.
func (a *Archive) selectXor2Key(regname string) {
	needs := false
	checked := 0
	for _, number := range a.numbers {
		if checked >= 8 {
			break
		}
		checked++
		raw, err := a.Raw(number)
		if err != nil {
			continue
		}
		header, err := ParseHeader(raw)
		if err == nil && header.UsesXor2 {
			needs = true
			break
		}
	}
	if !needs {
		return
	}
	if key, ok := KnownXor2Key(regname); ok {
		a.xor2 = &key
		a.KeyOrigin = KeyKnown
		return
	}
	var codes [][]byte
	for _, number := range a.numbers {
		raw, err := a.Raw(number)
		if err != nil {
			continue
		}
		header, err := ParseHeader(raw)
		if err != nil {
			continue
		}
		code, err := header.DecompressCode(raw)
		if err != nil {
			continue
		}
		codes = append(codes, code)
	}
	if key, ok := DeriveXor2Key(codes); ok {
		a.xor2 = &key
		a.KeyOrigin = KeyDerived
	} else {
		a.KeyOrigin = KeyMissing
	}
}

// Path is the archive file path.
func (a *Archive) Path() string { return a.path }

// Xor2Key is the second-level key, if known.
func (a *Archive) Xor2Key() *Xor2Key { return a.xor2 }

// Numbers lists the scenario numbers in ascending order.
func (a *Archive) Numbers() []int32 { return a.numbers }

// Contains reports whether a scenario number exists.
func (a *Archive) Contains(number int32) bool {
	_, ok := a.entries[number]
	return ok
}

// First is the lowest scenario number.
func (a *Archive) First() (int32, bool) {
	if len(a.numbers) == 0 {
		return 0, false
	}
	return a.numbers[0], true
}

// Raw is the still-compressed scenario file.
func (a *Archive) Raw(number int32) ([]byte, error) {
	source, ok := a.entries[number]
	if !ok {
		return nil, fmt.Errorf("format: SEEN%04d does not exist", number)
	}
	if !source.packed {
		return os.ReadFile(source.loose)
	}
	end := source.offset + source.length
	if source.offset < 0 || end > len(a.data) {
		return nil, fmt.Errorf("format: SEEN%04d lies outside the archive", number)
	}
	return append([]byte(nil), a.data[source.offset:end]...), nil
}

// Scenario decodes and caches one scenario.
func (a *Archive) Scenario(number int32) (*Scenario, error) {
	if scenario, ok := a.cache[number]; ok {
		return scenario, nil
	}
	raw, err := a.Raw(number)
	if err != nil {
		return nil, err
	}
	scenario, err := ParseScenario(number, raw, a.xor2, a.Nls)
	if err != nil {
		return nil, err
	}
	a.cache[number] = scenario
	return scenario, nil
}

// ProbableEncoding is the encoding named by RLdev metadata in any scenario
// (other than the default Shift-JIS).
func (a *Archive) ProbableEncoding() (Nls, bool) {
	for _, number := range a.numbers {
		raw, err := a.Raw(number)
		if err != nil {
			continue
		}
		header, err := ParseHeader(raw)
		if err != nil || header.RldevEncoding == nil {
			continue
		}
		if *header.RldevEncoding != Sjis {
			return *header.RldevEncoding, true
		}
	}
	return Sjis, false
}

// BuildArchive assembles a SEEN.TXT archive (tests and tools).
func BuildArchive(scenarios [][2]any) []byte {
	out := make([]byte, tocEntries*8)
	for _, item := range scenarios {
		number := item[0].(int32)
		data := item[1].([]byte)
		offset := uint32(len(out))
		at := int(number) * 8
		out[at] = byte(offset)
		out[at+1] = byte(offset >> 8)
		out[at+2] = byte(offset >> 16)
		out[at+3] = byte(offset >> 24)
		length := uint32(len(data))
		out[at+4] = byte(length)
		out[at+5] = byte(length >> 8)
		out[at+6] = byte(length >> 16)
		out[at+7] = byte(length >> 24)
		out = append(out, data...)
	}
	return out
}
