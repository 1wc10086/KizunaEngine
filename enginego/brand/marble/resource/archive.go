// Package resource reads the Marble engine resource archives used by the
// LUNE titles in this family: mg_data.mbl and its mg_data2.mbl patch, the
// mg_gra*.mbl and mg_gjp.mbl graphics, mg_bgm.mbl/mg_ogm.mbl music, the
// mg_se*.mbl/mg_wav*.mbl sound effects, mg_ogg*.mbl voice and mg_anim*.mbl
// video. mg_mf*.mbl are CRC-protected installer filler, not archives, and are
// never indexed.
//
// Archive index layouts and the PRS/WADY encodings are ports of GARbro's
// ArcFormats/Marble sources:
//
//	Copyright (C) 2015-2017 by morkt
//	Released under the MIT license (see NOTICE in this directory).
//
// The per-title script ciphers, CP932 NUL-separated names and patch
// precedence were determined from the shipped executables; see
// script_cipher.go. Detection is by payload content and works for every
// sample regardless of the install directory name.
package resource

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

	"golang.org/x/text/encoding/japanese"
)

// Group selects one logical class of resources inside a game directory.
type Group int

const (
	Script Group = iota
	Graphic
	Music
	Sound
	Voice
	Animation
	Any
)

// Group names are used only in diagnostics.
func (g Group) String() string {
	switch g {
	case Script:
		return "script"
	case Graphic:
		return "graphic"
	case Music:
		return "music"
	case Sound:
		return "sound"
	case Voice:
		return "voice"
	case Animation:
		return "animation"
	default:
		return "any"
	}
}

type entry struct {
	Name   string // display name including extension, CP932 decoded
	Offset int64
	Size   int64
	ext    string // extension as stored (may be truncated by the name field)
	stem   string // lower-case name without extension, for stem lookup
	key    string // lower-case full name
}

type archive struct {
	path   string
	file   *os.File
	group  Group
	rank   int // smaller wins inside the same group (patch before base)
	src    int // 0 = primary directory, >0 = extra directory order
	items  []entry
	byKey  map[string]int
	byStem map[string]int
	// cipher decodes script payloads; nil for non-script archives.
	cipher *scriptCipher
}

// Set is a collection of the Marble archives found in one data directory.
// Extra directories are searched after the primary one and never displace it.
type Set struct {
	dir      string // primary data directory, used to locate the loader literal
	archives []*archive
	groups   map[Group][]*archive
	closed   bool
	edition  string
	// Diagnostics records non-fatal skips (empty mg_se0, installer mg_mf
	// filler, unrecognized names) so a host can log them without failing.
	Diagnostics []string
}

// Open opens every *.mbl archive in dir. extraDirs are searched afterwards.
//
// A corrupt main archive is a hard error. An empty pack does not define any
// resources, and an incomplete sound-effect header can only disable that
// optional bank. Both are diagnosed; real index corruption is not ignored.
// Script and graphic archives are mandatory.
func Open(dir string, extraDirs []string) (*Set, error) {
	if dir == "" {
		return nil, errors.New("marble: empty resource directory")
	}
	dir = filepath.Clean(dir)
	sources := []string{dir}
	for _, extra := range extraDirs {
		if extra == "" {
			continue
		}
		extra = filepath.Clean(extra)
		if extra == dir {
			continue
		}
		duplicate := false
		for _, seen := range sources {
			if seen == extra {
				duplicate = true
				break
			}
		}
		if !duplicate {
			sources = append(sources, extra)
		}
	}
	set := &Set{dir: dir, groups: make(map[Group][]*archive), edition: "unknown"}
	for src, source := range sources {
		names, err := os.ReadDir(source)
		if err != nil {
			if src == 0 {
				return nil, fmt.Errorf("marble: read %s: %w", source, err)
			}
			continue
		}
		for _, de := range names {
			if de.IsDir() || !strings.EqualFold(filepath.Ext(de.Name()), ".mbl") {
				continue
			}
			base := strings.ToLower(de.Name())
			// mg_mf*.mbl is a CRC-protected original-install check, not an
			// archive. Do not read its index.
			if strings.HasPrefix(base, "mg_mf") {
				set.Diagnostics = append(set.Diagnostics,
					fmt.Sprintf("%s: installer filler, skipped", de.Name()))
				continue
			}
			path := filepath.Join(source, de.Name())
			group, _ := classify(base)
			arc, err := openArchive(path, src)
			if err != nil {
				switch {
				case errors.Is(err, errEmptyIndex):
					set.Diagnostics = append(set.Diagnostics,
						fmt.Sprintf("%s: empty index, skipped", de.Name()))
					continue
				case errors.Is(err, errShortIndex) && group == Sound:
					set.Diagnostics = append(set.Diagnostics,
						fmt.Sprintf("%s: incomplete optional sound index, skipped", de.Name()))
					continue
				case !recognizedPack(base):
					set.Diagnostics = append(set.Diagnostics,
						fmt.Sprintf("%s: unrecognized archive, skipped", de.Name()))
					continue
				}
				_ = set.Close()
				return nil, fmt.Errorf("marble: %s: %w", de.Name(), err)
			}
			set.archives = append(set.archives, arc)
			set.groups[arc.group] = append(set.groups[arc.group], arc)
		}
	}
	if len(set.archives) == 0 {
		return nil, fmt.Errorf("marble: no readable .mbl archive in %s", dir)
	}
	sortSet(set)
	if len(set.groups[Script]) == 0 {
		_ = set.Close()
		return nil, fmt.Errorf("marble: no readable script archive in %s", dir)
	}
	if len(set.groups[Graphic]) == 0 {
		_ = set.Close()
		return nil, fmt.Errorf("marble: no readable graphic archive in %s", dir)
	}
	if err := resolveScriptCiphers(set); err != nil {
		_ = set.Close()
		return nil, err
	}
	return set, nil
}

func sortSet(set *Set) {
	for _, list := range set.groups {
		sort.Slice(list, func(i, j int) bool {
			// The primary directory always outranks extras, so a stray patch
			// or duplicate copy cannot replace the installed base archive.
			// Inside one directory, a patch (rank 0) shadows its base and
			// original numeric order decides sibling generations. The exact
			// file name keeps the order stable.
			if list[i].src != list[j].src {
				return list[i].src < list[j].src
			}
			if list[i].rank != list[j].rank {
				return list[i].rank < list[j].rank
			}
			a, b := strings.ToLower(filepath.Base(list[i].path)), strings.ToLower(filepath.Base(list[j].path))
			if a != b {
				return naturalLess(a, b)
			}
			return false
		})
	}
}

// naturalLess compares names so embedded decimal runs sort by value.
func naturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		da, db := isDigit(a[i]), isDigit(b[j])
		if da && db {
			si, sj := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			na, nb := a[si:i], b[sj:j]
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if a[i] != b[j] {
			return a[i] < b[j]
		}
		i++
		j++
	}
	return len(a)-i < len(b)-j
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func resolveScriptCiphers(set *Set) error {
	scripts := set.groups[Script]
	for _, arc := range scripts {
		arc.cipher = detectScriptCipher(sampleScriptHeads(arc.file, arc.items))
	}
	// A title whose pad is not in the built-in table still ships the literal
	// beside its loader. Recover it from the install's executable so a new
	// edition opens without a code change; the recovered pad must satisfy the
	// same marker/printability anchors as a built-in scheme.
	for _, arc := range scripts {
		if arc.cipher != nil {
			continue
		}
		if cipher := recoverScriptCipher(set.dir, sampleScriptHeads(arc.file, arc.items)); cipher != nil {
			arc.cipher = cipher
			set.Diagnostics = append(set.Diagnostics,
				fmt.Sprintf("%s: script pad recovered from executable", filepath.Base(arc.path)))
		}
	}
	// A binary-only patch must use a proven base transform. Do not infer a
	// transform for a standalone base from an unrelated extra directory.
	for _, arc := range scripts {
		if arc.cipher != nil {
			continue
		}
		if arc.rank == 0 {
			for _, base := range scripts {
				if base.rank == 1 && base.src == arc.src && base.cipher != nil {
					arc.cipher = base.cipher
					set.Diagnostics = append(set.Diagnostics,
						fmt.Sprintf("%s: no script anchor, inherited base scheme", filepath.Base(arc.path)))
					break
				}
			}
		}
		if arc.cipher == nil {
			return fmt.Errorf("marble: %s: script cipher does not validate", filepath.Base(arc.path))
		}
	}
	// The base archive describes the engine variant even when a plaintext
	// translation patch shadows some of its records.
	base := scripts[0]
	for _, arc := range scripts {
		if arc.src == base.src && arc.rank == 1 {
			base = arc
			break
		}
	}
	if base.cipher != &plaintextScriptCipher {
		set.edition = base.cipher.id
	}
	return nil
}

// ScriptEdition reports the stable variant id proven from the script payloads
// (for example "mofukuduma", "val1" or "yu_ko_dc"), or "unknown" when no
// scheme validated. It never derives the id from the install directory.
func (s *Set) ScriptEdition() string {
	if s == nil {
		return "unknown"
	}
	if s.edition == "" {
		return "unknown"
	}
	return s.edition
}

// Close releases every archive file. It is safe to call more than once.
func (s *Set) Close() error {
	if s == nil || s.closed {
		return nil
	}
	s.closed = true
	var err error
	for _, arc := range s.archives {
		if arc.file != nil {
			err = errors.Join(err, arc.file.Close())
			arc.file = nil
		}
	}
	return err
}

// Names returns the display names of all entries in group, in archive priority
// order. Entries shadowed by a higher-priority archive are omitted.
func (s *Set) Names(group Group) []string {
	if s == nil || s.closed {
		return nil
	}
	lists := s.lookupLists(group)
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, arc := range lists {
		for i := range arc.items {
			item := &arc.items[i]
			if seen[item.key] {
				continue
			}
			seen[item.key] = true
			out = append(out, item.Name)
		}
	}
	return out
}

// Stat reports the stored size of name in group.
func (s *Set) Stat(group Group, name string) (int64, bool) {
	item := s.find(group, name)
	if item == nil {
		return 0, false
	}
	return item.Size, true
}

// Read returns the entry payload. Script entries are decrypted with the
// archive's proven scheme; all other entries are returned exactly as stored
// (audio archives hold WADY/OggS payloads, mg_gra entries are zlib-wrapped).
func (s *Set) Read(group Group, name string) ([]byte, error) {
	arc, item := s.findArchive(group, name)
	if item == nil {
		return nil, fmt.Errorf("marble: no %s resource %q", group, name)
	}
	return arc.read(item)
}

// ReadBaseScript returns a shadowed entry from the primary original archive.
// Native saves refer to that record stream even when a translated patch wins
// normal resource lookup. Never fall back to a different install directory.
func (s *Set) ReadBaseScript(name string) ([]byte, error) {
	active, found := s.findArchive(Script, name)
	if found != nil && active.rank == 0 && active.src == 0 {
		for _, base := range s.groups[Script] {
			if base.src != 0 || base.rank != 1 {
				continue
			}
			if item := base.find(name); item != nil {
				return base.read(item)
			}
		}
	}
	return nil, fmt.Errorf("marble: no shadowed base script %q: %w", name, os.ErrNotExist)
}

func (arc *archive) read(item *entry) ([]byte, error) {
	// VM offsets are bounded to 16 MiB, so reject excessive script entries
	// before the buffer allocation as well as at the parser boundary.
	if arc.group == Script && item.Size > 16<<20 {
		return nil, fmt.Errorf("marble: script resource %q is too large", item.Name)
	}
	data := make([]byte, item.Size)
	if len(data) == 0 {
		return data, nil
	}
	if _, err := arc.file.ReadAt(data, item.Offset); err != nil {
		return nil, fmt.Errorf("marble: read %s/%s: %w", arc.group, item.Name, err)
	}
	if arc.group == Script {
		arc.cipher.decode(data)
	}
	return data, nil
}

// Section returns a bounded reader over an entry's raw stored bytes without
// buffering them or applying the script cipher. Animation entries are large
// (the SOULEATER opening is ~120 MB), so callers stream frames from it.
func (s *Set) Section(group Group, name string) (*io.SectionReader, error) {
	arc, item := s.findArchive(group, name)
	if item == nil {
		return nil, fmt.Errorf("marble: no %s resource %q", group, name)
	}
	return io.NewSectionReader(arc.file, item.Offset, item.Size), nil
}

// Copy writes an entry payload to w without buffering non-script archives in
// memory. Script archives are small and must be decrypted first.
func (s *Set) Copy(group Group, name string, w io.Writer) error {
	if w == nil {
		return errors.New("marble: nil writer")
	}
	arc, item := s.findArchive(group, name)
	if item == nil {
		return fmt.Errorf("marble: no %s resource %q", group, name)
	}
	if item.Size == 0 {
		return nil
	}
	if arc.group == Script {
		data, err := s.Read(group, name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	section := io.NewSectionReader(arc.file, item.Offset, item.Size)
	_, err := io.Copy(w, section)
	return err
}

func (s *Set) lookupLists(group Group) []*archive {
	if group == Any {
		// Search content classes before Script so a loose fallback cannot
		// resolve an image/audio name to a same-stem scenario entry.
		var out []*archive
		for _, g := range []Group{Graphic, Animation, Music, Sound, Voice, Script} {
			for _, arc := range s.groups[g] {
				duplicate := false
				for _, seen := range out {
					if seen == arc {
						duplicate = true
						break
					}
				}
				if !duplicate {
					out = append(out, arc)
				}
			}
		}
		for _, arc := range s.groups[Any] {
			out = append(out, arc)
		}
		return out
	}
	return s.groups[group]
}

func (s *Set) find(group Group, name string) *entry {
	_, item := s.findArchive(group, name)
	return item
}

func (s *Set) findArchive(group Group, name string) (*archive, *entry) {
	if s == nil || s.closed || name == "" {
		return nil, nil
	}
	for _, arc := range s.lookupLists(group) {
		if item := arc.find(name); item != nil {
			return arc, item
		}
	}
	return nil, nil
}

func (arc *archive) find(name string) *entry {
	key := strings.ToLower(strings.TrimSpace(name))
	if i, ok := arc.byKey[key]; ok {
		return &arc.items[i]
	}
	if i, ok := arc.byStem[stemOf(key)]; ok {
		return &arc.items[i]
	}
	return nil
}

var (
	errEmptyIndex = errors.New("empty index")
	errShortIndex = errors.New("index is too small")
)

func openArchive(path string, src int) (*archive, error) {
	group, rank := classify(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if info.Size() == 0 {
		return nil, errEmptyIndex
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	var head [8]byte
	n, err := f.ReadAt(head[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		_ = f.Close()
		return nil, err
	}
	if n >= 4 && binary.LittleEndian.Uint32(head[:4]) == 0 {
		// Original empty banks use count zero; the absent/unused width can
		// be a sentinel (0xfffffffd) rather than a legal name width.
		_ = f.Close()
		return nil, errEmptyIndex
	}
	if n < len(head) {
		_ = f.Close()
		return nil, errShortIndex
	}
	// Original script indexes start at 4 with a fixed 16- or 56-byte name.
	// Native media indexes use count, width, records; older repackers also
	// produce width, count. Try both without accepting an invalid payload span.
	first := int(binary.LittleEndian.Uint32(head[0:4]))
	second := int(binary.LittleEndian.Uint32(head[4:8]))
	var layouts []layoutAttempt
	if group == Script {
		layouts = []layoutAttempt{{4, 0x10, first}, {4, 0x38, first}, {8, second, first}, {8, first, second}}
	} else {
		layouts = []layoutAttempt{{8, second, first}, {8, first, second}, {4, 0x10, first}, {4, 0x38, first}}
	}
	var parsed []entry
	var layoutErr error
	base := strings.ToLower(filepath.Base(path))
	bestScore := int64(-1)
	for _, attempt := range layouts {
		if !sanityIndex(attempt.width, attempt.count) {
			continue
		}
		items, err := parseIndex(f, info.Size(), attempt.start, attempt.width, attempt.count, base)
		if err != nil {
			layoutErr = err
			continue
		}
		if plausibleIndex(items) {
			// Prefer the parse that consumes the index and ends just before
			// the first resource; alternate strides can yield in-file offsets.
			if score := indexQuality(items, attempt); score > bestScore {
				parsed, bestScore = items, score
			}
		}
	}
	if parsed == nil {
		_ = f.Close()
		if info.Size() == int64(len(head)) && second == 0 && group != Script && group != Graphic && sanityIndex(first, 1) {
			return nil, errEmptyIndex // width-first empty optional bank
		}
		if layoutErr != nil {
			return nil, layoutErr
		}
		return nil, errors.New("no valid index")
	}
	arc := &archive{
		path: path, file: f, group: group, rank: rank, src: src,
		items:  parsed,
		byKey:  make(map[string]int, len(parsed)),
		byStem: make(map[string]int, len(parsed)),
	}
	for i := range parsed {
		item := &parsed[i]
		if _, ok := arc.byKey[item.key]; !ok {
			arc.byKey[item.key] = i
		}
		if _, ok := arc.byStem[item.stem]; !ok {
			arc.byStem[item.stem] = i
		}
	}
	return arc, nil
}

type layoutAttempt struct{ start, width, count int }

// indexQuality scores how completely a candidate layout consumes the index.
func indexQuality(items []entry, attempt layoutAttempt) int64 {
	score := int64(len(items)) * 1 << 20
	indexEnd := int64(attempt.start + (attempt.width+8)*attempt.count)
	if items[0].Offset >= indexEnd && items[0].Offset <= indexEnd+4096 {
		score += 1 << 10
	}
	return score
}

// recognizedPack lists the names whose failure must surface as an error.
func recognizedPack(base string) bool {
	switch {
	case base == "mg_data.mbl", base == "mg_data2.mbl",
		strings.HasPrefix(base, "mg_gra"),
		strings.HasPrefix(base, "mg_gjp"),
		strings.HasPrefix(base, "mg_bgm"),
		strings.HasPrefix(base, "mg_ogm"),
		strings.HasPrefix(base, "mg_se"),
		strings.HasPrefix(base, "mg_wav"),
		strings.HasPrefix(base, "mg_ogg"),
		strings.HasPrefix(base, "mg_anim"):
		return true
	}
	return false
}

func sanityIndex(width, count int) bool {
	if width < 2 || width > 0x40 {
		return false
	}
	if count <= 0 || count > 1<<20 {
		return false
	}
	return true
}

// plausibleIndex guards against reading an index with the wrong stride, which
// still yields in-file offsets but mangled names.
func plausibleIndex(items []entry) bool {
	if len(items) == 0 {
		return false
	}
	printable := 0
	for i := range items {
		name := items[i].stem
		if name == "" {
			return false
		}
		if isPlausibleName(name) && isPlausibleExtension(items[i].ext) {
			printable++
		}
	}
	return printable*4 >= len(items)*3
}

func isPlausibleName(name string) bool {
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == ' ' || r == '+' || r == '&' || r == '(' || r == ')':
		case r >= 0x80: // CP932 ideographs decode to runes above ASCII
		default:
			return false
		}
	}
	return true
}

// isPlausibleExtension rejects the byte soup produced by reading an index
// with the wrong stride. Real extensions are short ASCII fragments; a
// truncated tail ("O", "OG", "W", "PR") is still ASCII.
func isPlausibleExtension(ext string) bool {
	if len(ext) > 8 {
		return false
	}
	for i := 0; i < len(ext); i++ {
		c := ext[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

// parseIndex reads records starting at start. Record layout is identical in
// both index variants: [width name][u32 offset][u32 size], stride width+8.
// The extension field is whatever follows the name's NUL inside the field,
// terminated by the next NUL; fixed-width fields truncate it, so the pack
// family restores the canonical extension afterwards.
func parseIndex(f *os.File, fileSize int64, start, width, count int, base string) ([]entry, error) {
	stride := width + 8
	indexEnd := int64(start) + int64(stride)*int64(count)
	if indexEnd > fileSize {
		return nil, errors.New("index outside file")
	}
	raw := make([]byte, stride*count)
	if len(raw) > 0 {
		if _, err := f.ReadAt(raw, int64(start)); err != nil {
			return nil, err
		}
	}
	out := make([]entry, 0, count)
	for i := 0; i < count; i++ {
		rec := raw[i*stride : (i+1)*stride]
		nameBytes := rec[:width]
		// A zero first byte terminates the directory. Extras and a few
		// packers intentionally leave empty tail records; they carry no
		// payload and are not corruption.
		if nameBytes[0] == 0 {
			break
		}
		n := bytes.IndexByte(nameBytes, 0)
		stemBytes := nameBytes
		extBytes := []byte(nil)
		if n >= 0 {
			stemBytes = nameBytes[:n]
			if n+1 < width {
				extBytes = nameBytes[n+1:]
				if k := bytes.IndexByte(extBytes, 0); k >= 0 {
					extBytes = extBytes[:k]
				}
			}
		}
		stem := decodeCP932(stemBytes)
		if stem == "" {
			break
		}
		ext := decodeCP932(extBytes)
		canonical := canonicalExtension(base, ext)
		name := changeExtension(stem, canonical)
		offset := int64(binary.LittleEndian.Uint32(rec[width : width+4]))
		size := int64(binary.LittleEndian.Uint32(rec[width+4 : width+8]))
		if offset < indexEnd || offset > fileSize || size < 0 || size > fileSize-offset {
			return nil, fmt.Errorf("record %d outside file", i)
		}
		out = append(out, entry{
			Name: name, Offset: offset, Size: size, ext: ext,
			key: strings.ToLower(name), stem: strings.ToLower(stemOf(name)),
		})
	}
	if len(out) == 0 {
		return nil, errors.New("empty index")
	}
	return out, nil
}

// canonicalExtension repairs extensions truncated by the fixed name field.
// Voice packs store OGG, sound packs WAY, graphics PRS, mg_gjp JPG; a
// one- or two-letter fragment that is a proper prefix of the family's
// extension is completed (for example "O" and "OG" become "OGG"). An empty
// extension stays empty and callers resolve by stem.
func canonicalExtension(base, ext string) string {
	ext = strings.TrimSpace(ext)
	if ext == "" {
		return ""
	}
	// Only synthesize when the fragment is an ASCII prefix of a longer known
	// extension; already complete extensions are preserved.
	known := func(want string) string {
		if len(ext) < len(want) && strings.HasPrefix(strings.ToUpper(want), strings.ToUpper(ext)) {
			if isASCIIAlnum(ext) {
				return want
			}
		}
		return ""
	}
	switch {
	case strings.HasPrefix(base, "mg_ogg"):
		if want := known("OGG"); want != "" {
			return want
		}
	case strings.HasPrefix(base, "mg_ogm"):
		if want := known("OGM"); want != "" {
			return want
		}
	case strings.HasPrefix(base, "mg_se"), strings.HasPrefix(base, "mg_wav"):
		if want := known("WAY"); want != "" {
			return want
		}
	case strings.HasPrefix(base, "mg_gra"), strings.HasPrefix(base, "mg_gjp"):
		for _, want := range []string{"PRS", "JPG", "BMP", "PNG"} {
			if canon := known(want); canon != "" {
				return canon
			}
		}
	case strings.HasPrefix(base, "mg_bgm"), strings.HasPrefix(base, "mg_anim"):
		// These packs usually carry no extension; leave anything explicit.
	}
	return ext
}

func isASCIIAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

func decodeCP932(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	s, err := japanese.ShiftJIS.NewDecoder().Bytes(b)
	if err != nil {
		return string(b)
	}
	return strings.TrimRight(string(s), "\x00")
}

func changeExtension(stem, ext string) string {
	if ext == "" {
		return stem
	}
	if dot := strings.LastIndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	return stem + "." + ext
}

func stemOf(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[:dot]
	}
	return name
}

// classify maps an archive file name to its content group and patch rank. The
// name identifies the archive family, not the install directory; payload
// detection decides the script edition.
func classify(path string) (Group, int) {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case base == "mg_data2.mbl":
		return Script, 0 // patch archive: highest script priority
	case base == "mg_data.mbl":
		return Script, 1
	case strings.HasPrefix(base, "mg_anim2"):
		return Animation, 0
	case strings.HasPrefix(base, "mg_anim"):
		return Animation, 1
	case strings.HasPrefix(base, "mg_gra2"):
		return Graphic, 0
	case strings.HasPrefix(base, "mg_gra"):
		return Graphic, 1
	case strings.HasPrefix(base, "mg_gjp"):
		return Graphic, 2
	case strings.HasPrefix(base, "mg_bgm"):
		return Music, 0
	case strings.HasPrefix(base, "mg_ogm"):
		return Music, 1
	case strings.HasPrefix(base, "mg_ogg"):
		return Voice, 2
	case strings.HasPrefix(base, "mg_se"):
		return Sound, 3
	case strings.HasPrefix(base, "mg_wav"):
		return Sound, 4
	}
	return Any, 5
}

// IsGameDir reports whether dir itself contains both archives. Detection is
// deliberately immediate: callers that want a child directory use
// FindGameDir.
func IsGameDir(dir string) bool {
	if dir == "" {
		return false
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	return hasFile(dir, "mg_data.mbl") && hasFile(dir, "mg_gra.mbl")
}

// FindGameDir returns dir when it is a Marble data directory, otherwise the
// first immediate child directory that is one. A file path (archive or exe)
// resolves to its parent directory first.
func FindGameDir(dir string) string {
	if dir == "" {
		return ""
	}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	if IsGameDir(dir) {
		return dir
	}
	children, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, child := range children {
		if !child.IsDir() {
			continue
		}
		candidate := filepath.Join(dir, child.Name())
		if IsGameDir(candidate) {
			return candidate
		}
	}
	return ""
}

// ScriptArchive returns the path library and session code display as the
// script entry point. mg_data2.mbl is only a patch, so mg_data.mbl wins
// whenever both are present.
func ScriptArchive(dir string) string {
	if dir == "" {
		return ""
	}
	if name := findFile(dir, "mg_data.mbl"); name != "" {
		return filepath.Join(dir, name)
	}
	if name := findFile(dir, "mg_data2.mbl"); name != "" {
		return filepath.Join(dir, name)
	}
	return filepath.Join(dir, "mg_data.mbl")
}

func hasFile(dir, name string) bool {
	return findFile(dir, name) != ""
}

func findFile(dir, name string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		if strings.EqualFold(de.Name(), name) {
			return de.Name()
		}
	}
	return ""
}
