package game

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

// Tyranor's Android host exposes Enigma Virtual Box patch assets under
// translation/. Index them in place so opening a game neither writes to its
// directory nor expands every asset before the first frame.
const (
	evbChunkSize = 64 << 10
	evbMaxTree   = 16 << 20
	evbMaxFile   = 64 << 20
	evbMaxTotal  = 256 << 20
	evbMaxFiles  = 4096
)

var errEVB = errors.New("shiinario: invalid EVB data")

type evbOverlay struct {
	file    *os.File
	entries map[string]evbEntry
}

type evbEntry struct {
	offset int64
	size   int
	stored int
}

type evbCandidate struct {
	path    string
	name    string
	hinted  bool
	modtime time.Time
	section int64
	size    int64
}

func findEVB(folder, target string) []evbCandidate {
	files, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	target = strings.TrimSpace(target)
	var candidates []evbCandidate
	for _, file := range files {
		name := strings.ToLower(file.Name())
		if file.IsDir() || !strings.HasSuffix(name, ".exe") {
			continue
		}
		explicit := strings.EqualFold(file.Name(), target) && !strings.Contains(target, "..")
		if !explicit && evbIgnoredExe(name) {
			continue
		}
		path := filepath.Join(folder, file.Name())
		probe, err := os.Open(path)
		if err != nil {
			continue
		}
		info, err := probe.Stat()
		if err != nil || !info.Mode().IsRegular() {
			probe.Close()
			continue
		}
		offset, size := evbSection(probe, info.Size())
		probe.Close()
		if size == 0 {
			continue
		}
		c := evbCandidate{path: path, name: name, hinted: evbTranslationHint(name), modtime: info.ModTime(), section: offset, size: size}
		if explicit {
			return []evbCandidate{c}
		}
		candidates = append(candidates, c)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.hinted != b.hinted {
			return a.hinted
		}
		if !a.modtime.Equal(b.modtime) {
			return a.modtime.After(b.modtime)
		}
		return a.name > b.name
	})
	return candidates
}

func evbIgnoredExe(name string) bool {
	for _, prefix := range [...]string{"unins", "setup", "config", "update", "install", "redist", "dxsetup"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func evbTranslationHint(name string) bool {
	for _, hint := range [...]string{"chs", "cht", "cn", "zh", "sc", "tc", "han", "汉化", "中文"} {
		if strings.Contains(name, hint) {
			return true
		}
	}
	return false
}

func evbSection(file io.ReaderAt, length int64) (offset, size int64) {
	var dos [64]byte
	if _, err := file.ReadAt(dos[:], 0); err != nil || string(dos[:2]) != "MZ" {
		return 0, 0
	}
	pe := int64(binary.LittleEndian.Uint32(dos[60:]))
	var coff [24]byte
	if pe < int64(len(dos)) || pe > length-int64(len(coff)) {
		return 0, 0
	}
	if _, err := file.ReadAt(coff[:], pe); err != nil || string(coff[:4]) != "PE\x00\x00" {
		return 0, 0
	}
	table := pe + int64(len(coff)) + int64(binary.LittleEndian.Uint16(coff[20:]))
	count := int64(binary.LittleEndian.Uint16(coff[6:]))
	if table+40*count > length {
		return 0, 0
	}
	var section [40]byte
	for i := int64(0); i < count; i++ {
		if _, err := file.ReadAt(section[:], table+40*i); err != nil {
			return 0, 0
		}
		if string(section[:8]) == ".enigma1" {
			size = int64(binary.LittleEndian.Uint32(section[16:]))
			offset = int64(binary.LittleEndian.Uint32(section[20:]))
			if size > length-offset {
				return 0, 0
			}
			return offset, size
		}
	}
	return 0, 0
}

func openEVB(candidate evbCandidate) (*evbOverlay, error) {
	file, err := os.Open(candidate.path)
	if err != nil {
		return nil, err
	}
	entries, err := readEVBTree(io.NewSectionReader(file, candidate.section, candidate.size), candidate.section)
	if err != nil {
		file.Close()
		return nil, err
	}
	return &evbOverlay{file: file, entries: entries}, nil
}

func readEVBTree(section *io.SectionReader, fileOffset int64) (map[string]evbEntry, error) {
	magic, err := findEVBHeader(section)
	if err != nil {
		return nil, err
	}
	if magic+0x53 > section.Size() {
		return nil, fmt.Errorf("%w: truncated header", errEVB)
	}
	var size [4]byte
	if _, err := section.ReadAt(size[:], magic+0x40); err != nil {
		return nil, err
	}
	treeSize := int64(binary.LittleEndian.Uint32(size[:]))
	dataBase := magic + 0x44 + treeSize
	if treeSize < 0x0f || treeSize > evbMaxTree || dataBase > section.Size() {
		return nil, fmt.Errorf("%w: invalid tree size", errEVB)
	}
	tree := make([]byte, treeSize-0x0f)
	if _, err := section.ReadAt(tree, magic+0x53); err != nil {
		return nil, err
	}
	return parseEVBTree(tree, fileOffset+dataBase, uint64(section.Size()-dataBase))
}

func findEVBHeader(section *io.SectionReader) (int64, error) {
	buffer := make([]byte, evbChunkSize)
	var offset int64
	carry := 0
	for offset < section.Size() {
		n := int(min(int64(len(buffer)-carry), section.Size()-offset))
		if _, err := section.ReadAt(buffer[carry:carry+n], offset); err != nil {
			return 0, err
		}
		if at := bytes.Index(buffer[:carry+n], []byte("EVB\x00")); at >= 0 {
			return offset - int64(carry) + int64(at), nil
		}
		offset += int64(n)
		valid := carry + n
		carry = min(3, valid)
		copy(buffer, buffer[valid-carry:valid])
	}
	return 0, fmt.Errorf("%w: missing header", errEVB)
}

type evbFolder struct {
	depth uint32
	name  string
	bytes int
	valid bool
}

func parseEVBTree(tree []byte, base int64, dataSize uint64) (map[string]evbEntry, error) {
	entries := make(map[string]evbEntry)
	var folders []evbFolder
	var names []string
	var nameBuffer []uint16
	var total uint64
	fileCount := 0
	for len(tree) != 0 {
		if len(tree) < 12 {
			return nil, fmt.Errorf("%w: truncated directory header", errEVB)
		}
		depth := binary.LittleEndian.Uint32(tree[4:])
		tree = tree[12:]
		nameBuffer = nameBuffer[:0]
		for len(tree) >= 2 && binary.LittleEndian.Uint16(tree) != 0 {
			if len(nameBuffer) < 32768 {
				nameBuffer = append(nameBuffer, binary.LittleEndian.Uint16(tree))
			}
			tree = tree[2:]
		}
		if len(tree) < 3 {
			return nil, fmt.Errorf("%w: truncated filename", errEVB)
		}
		name := ""
		if len(nameBuffer) < 32768 {
			name = string(utf16.Decode(nameBuffer))
		}
		kind := tree[2]
		tree = tree[3:]
		for len(folders) != 0 && folders[len(folders)-1].depth >= depth {
			folders = folders[:len(folders)-1]
		}
		hasParent := len(folders) != 0
		inDefault := hasParent && folders[len(folders)-1].valid
		pathBytes := len(name)
		if inDefault {
			pathBytes += folders[len(folders)-1].bytes + 1
		}
		switch kind {
		case 3:
			if len(tree) < 29 {
				return nil, fmt.Errorf("%w: truncated folder", errEVB)
			}
			tree = tree[29:]
			folder := evbFolder{depth: depth, name: name, bytes: pathBytes, valid: inDefault && pathBytes <= 32767 && evbPath(name) != ""}
			if !hasParent {
				folder.valid = strings.EqualFold(name, "%DEFAULT FOLDER%")
				folder.bytes = -1 // The root's name and separator are omitted.
			}
			folders = append(folders, folder)
		case 2:
			if len(tree) < 57 {
				return nil, fmt.Errorf("%w: truncated file entry", errEVB)
			}
			size := binary.LittleEndian.Uint64(tree[2:])
			offset := binary.LittleEndian.Uint64(tree[41:])
			stored := binary.LittleEndian.Uint64(tree[49:])
			tree = tree[57:]
			if !inDefault || pathBytes > 32767 || evbPath(name) == "" || evbBlocked(name) {
				continue
			}
			if size > evbMaxFile || stored > evbMaxFile+(1<<20) || offset > dataSize || stored > dataSize-offset {
				return nil, fmt.Errorf("%w: file bounds for %q", errEVB, name)
			}
			fileCount++
			total += size
			if fileCount > evbMaxFiles || total > evbMaxTotal {
				return nil, fmt.Errorf("%w: asset limits exceeded", errEVB)
			}
			// Keep only each folder's own name while walking the tree. Deep
			// trees otherwise retain a copy of every ancestor path per node.
			names = names[:0]
			for _, folder := range folders[1:] {
				names = append(names, folder.name)
			}
			names = append(names, name)
			path := evbPath(strings.Join(names, "/"))
			if path != "" {
				entries[FoldCase(path)] = evbEntry{offset: base + int64(offset), size: int(size), stored: int(stored)}
			}
		default:
			return nil, fmt.Errorf("%w: unknown entry type %d", errEVB, kind)
		}
	}
	return entries, nil
}

func evbPath(raw string) string {
	if strings.ContainsRune(raw, ':') || strings.IndexFunc(raw, unicode.IsControl) >= 0 || len(raw) > 32767 {
		return ""
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	for _, segment := range strings.Split(normalized, "/") {
		if segment == "." || segment == ".." || strings.TrimSpace(segment) == "" {
			return ""
		}
	}
	return normalized
}

func evbBlocked(name string) bool {
	switch strings.ToLower(dataExtension(name)) {
	case ".dll", ".exe", ".sys", ".ocx", ".scr", ".bat", ".cmd", ".com", ".msi", ".pdb", ".reg":
		return true
	default:
		return false
	}
}

func (overlay *evbOverlay) read(entry evbEntry) ([]byte, error) {
	if entry.size == 0 {
		return []byte{}, nil
	}
	source := io.NewSectionReader(overlay.file, entry.offset, int64(entry.stored))
	result := make([]byte, entry.size)
	if entry.stored == entry.size {
		_, err := io.ReadFull(source, result)
		return result, err
	}
	// The chunk directory interleaves a size and the next offset. Consume
	// it once, reading each payload directly into a reusable chunk buffer.
	var header [12]byte
	if _, err := io.ReadFull(source, header[:8]); err != nil {
		return nil, err
	}
	dataStart := binary.LittleEndian.Uint64(header[:8])
	chunks := (entry.size + evbChunkSize - 1) / evbChunkSize
	if dataStart != uint64(12*chunks) || dataStart > uint64(entry.stored) {
		return nil, fmt.Errorf("%w: invalid chunk header", errEVB)
	}
	var compressed []byte
	offset := dataStart
	for chunk := 0; chunk < chunks; chunk++ {
		headerLen := 12
		if chunk == chunks-1 {
			headerLen = 4
		}
		if _, err := io.ReadFull(source, header[:headerLen]); err != nil {
			return nil, err
		}
		size := uint64(binary.LittleEndian.Uint32(header[:4]))
		if offset > uint64(entry.stored) || size > uint64(entry.stored)-offset {
			return nil, fmt.Errorf("%w: invalid chunk bounds", errEVB)
		}
		from := chunk * evbChunkSize
		dst := result[from:min(from+evbChunkSize, len(result))]
		if int(size) == len(dst) {
			if _, err := source.ReadAt(dst, int64(offset)); err != nil {
				return nil, err
			}
		} else {
			if cap(compressed) < int(size) {
				compressed = make([]byte, size)
			}
			compressed = compressed[:int(size)]
			if _, err := source.ReadAt(compressed, int64(offset)); err != nil {
				return nil, err
			}
			if err := decodeAplib(dst, compressed); err != nil {
				return nil, err
			}
		}
		offset = binary.LittleEndian.Uint64(header[4:])
	}
	return result, nil
}

// LoadEVB opens the Tyranor-compatible translation overlay. Call it before
// starting the VM. A nonempty loose translation directory is authoritative.
func (d *GameData) LoadEVB(target string) error {
	if d.evb != nil {
		return nil
	}
	if folder := findChildFold(d.folder, TranslationFolder, true); folder != "" {
		entries, err := os.ReadDir(folder)
		if err != nil || len(entries) != 0 {
			return nil
		}
	}
	candidates := findEVB(d.folder, target)
	if len(candidates) == 0 {
		return nil
	}
	overlay, err := openEVB(candidates[0])
	if err != nil {
		return fmt.Errorf("shiinario: EVB translation %q: %w", candidates[0].name, err)
	}
	d.evb = overlay
	return nil
}

// ReadEVB returns assets only for requests beneath translation/. GameData's
// normal archive and loose-file ordering stays under the existing host API.
func (d *GameData) ReadEVB(name string) ([]byte, bool) {
	entry, ok := d.evbEntry(name)
	if !ok {
		return nil, false
	}
	data, err := d.evb.read(entry)
	return data, err == nil
}

func (d *GameData) SizeEVB(name string) (int64, bool) {
	entry, ok := d.evbEntry(name)
	return int64(entry.size), ok
}

func (d *GameData) evbEntry(name string) (evbEntry, bool) {
	if d.evb == nil {
		return evbEntry{}, false
	}
	// Scripts may use more than one separator, like d\\\\black.s25.
	// Directory listing resolution already treats those as one separator.
	parts := pathParts(name)
	if len(parts) < 2 || !EqualFold(parts[0], TranslationFolder) {
		return evbEntry{}, false
	}
	key := evbPath(strings.Join(parts[1:], "/"))
	entry, ok := d.evb.entries[FoldCase(key)]
	return entry, ok
}
