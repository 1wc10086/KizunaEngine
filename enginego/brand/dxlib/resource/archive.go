package resource

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Format identifies the verified on-disk layout of an archive.
type Format int

const (
	FormatUnknown Format = iota
	// FormatMED0 is the MDE0 script index: fixed-width CP932 name field,
	// u32 payload envelope + 16, u32 absolute offset.
	FormatMED0
	// FormatMED1 is an MDE1 graphic index whose members are YB/PRS images.
	FormatMED1
	// FormatMED6 is the MDE6 music index whose members are WADY audio.
	FormatMED6
	// FormatMDN6 is the MDN6 variant of the music index (SORETUMA).
	FormatMDN6
	// FormatDXA4 is a DxLib DXA v4 container with the empty-password key.
	FormatDXA4
)

// String names the format for diagnostics.
func (f Format) String() string {
	switch f {
	case FormatMED0:
		return "MED0"
	case FormatMED1:
		return "MED1"
	case FormatMED6:
		return "MED6"
	case FormatMDN6:
		return "MDN6"
	case FormatDXA4:
		return "DXA4"
	default:
		return "unknown"
	}
}

// Entry describes one stored member. Offset and Size locate the stored bytes
// exactly as the archive records them; media is decrypted for DXA archives
// transparently by Read and Stream.
type Entry struct {
	// Name is the CP932-decoded member name as stored (graphic members often
	// have no extension because the fixed-width field truncated it).
	Name string
	// Size is the stored payload length in bytes.
	Size int64
	// Offset is the absolute byte offset of the payload in the archive.
	Offset int64
	// Kind is the resource class of the archive the member belongs to.
	Kind Kind
	// Container is a best-effort hint ("YB", "OGG", "WADY", "MDE0",
	// "JPEG", "PNG", "MOVIE") derived from the pack family and stored
	// extension. It never triggers a decoder by itself.
	Container string
	// ReadBase is the MDE0 script record's read base: the u32 stored in the
	// last four bytes of the name field. Native line addressing is
	// ReadBase plus the script instruction line. It is meaningful only for
	// script archives and only when HasReadBase reports true.
	ReadBase    int
	hasReadBase bool
}

// HasReadBase reports whether ReadBase came from a verified MDE0 record tail.
func (e Entry) HasReadBase() bool { return e.hasReadBase }

// Archive is one opened MED index or DXA container. It is safe for concurrent
// reads through Read, Stream and Entry; Close must not race with them.
type Archive struct {
	path    string
	format  Format
	kind    Kind
	file    *os.File
	size    int64
	entries []Entry
	byKey   map[string]int
	byStem  map[string]int
	key     []byte // DXA XOR key; nil for MED
	closed  bool
}

// Path is the archive's file path.
func (a *Archive) Path() string { return a.path }

// Format is the verified archive layout.
func (a *Archive) Format() Format { return a.format }

// Kind is the resource class inferred from the archive family name.
func (a *Archive) Kind() Kind { return a.kind }

// Count is the number of indexed members.
func (a *Archive) Count() int { return len(a.entries) }

// Entries returns a copy of the member table in stored order.
func (a *Archive) Entries() []Entry {
	out := make([]Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

// Entry resolves name case-insensitively, accepting a missing or altered
// extension when the stem is unique.
func (a *Archive) Entry(name string) (Entry, bool) {
	if a == nil || a.closed || name == "" {
		return Entry{}, false
	}
	key := normalizeKey(name)
	if i, ok := a.byKey[key]; ok {
		return a.entries[i], true
	}
	if i, ok := a.byStem[stemKey(key)]; ok {
		return a.entries[i], true
	}
	return Entry{}, false
}

// Read returns the member payload. DXA member bytes are XOR-decrypted. MED
// script bytes are returned exactly as stored; the script layer owns the
// record cipher. Members above the single-call budget must use Stream.
func (a *Archive) Read(name string) ([]byte, error) {
	e, ok := a.Entry(name)
	if !ok {
		return nil, fmt.Errorf("dxlib: %s: no member %q", filepath.Base(a.path), name)
	}
	return a.readEntry(e)
}

// Stream returns a bounded reader over the member payload without buffering.
// For DXA archives the reader removes the container XOR on the fly.
func (a *Archive) Stream(name string) (io.ReadCloser, error) {
	e, ok := a.Entry(name)
	if !ok {
		return nil, fmt.Errorf("dxlib: %s: no member %q", filepath.Base(a.path), name)
	}
	return a.streamEntry(e)
}

func (a *Archive) readEntry(e Entry) ([]byte, error) {
	if a == nil || a.closed {
		return nil, errors.New("dxlib: archive is closed")
	}
	if e.Size < 0 || e.Size > maxArchiveRead {
		return nil, fmt.Errorf("dxlib: member %q (%d bytes): %w", e.Name, e.Size, ErrTooLarge)
	}
	if e.Size == 0 {
		return []byte{}, nil
	}
	data := make([]byte, e.Size)
	if _, err := a.file.ReadAt(data, e.Offset); err != nil {
		return nil, fmt.Errorf("dxlib: read %s/%s: %w", filepath.Base(a.path), e.Name, err)
	}
	if a.format == FormatDXA4 {
		dxor(data, a.key, e.Offset)
	}
	return data, nil
}

func (a *Archive) streamEntry(e Entry) (io.ReadCloser, error) {
	if a == nil || a.closed {
		return nil, errors.New("dxlib: archive is closed")
	}
	sr := io.NewSectionReader(a.file, e.Offset, e.Size)
	if a.format != FormatDXA4 {
		return io.NopCloser(sr), nil
	}
	return &xorReader{r: sr, key: a.key, start: e.Offset}, nil
}

// Close releases the archive file. It is safe to call more than once.
func (a *Archive) Close() error {
	if a == nil || a.closed {
		return nil
	}
	a.closed = true
	err := a.file.Close()
	a.file = nil
	return err
}

// OpenArchive opens one MED or DXA file, validates its index and anchors, and
// resolves the member table. The archive class comes from the file name; an
// unrecognised name yields Kind Other.
func OpenArchive(path string) (*Archive, error) {
	if path == "" {
		return nil, errors.New("dxlib: empty archive path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("dxlib: %s is not a regular file", path)
	}
	if info.Size() == 0 {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrEmptyArchive)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	var head [4]byte
	if _, err := f.ReadAt(head[:], 0); err != nil && !errors.Is(err, io.EOF) {
		_ = f.Close()
		return nil, fmt.Errorf("dxlib: read %s: %w", path, err)
	}
	kind := KindOfPack(path)
	var arc *Archive
	switch {
	case head[0] == 'M' && head[1] == 'D':
		arc, err = parseMED(f, info.Size(), kind)
	default:
		arc, err = parseDXA(f, info.Size(), kind)
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return arc, nil
}

func newArchive(path string, format Format, kind Kind, f *os.File, size int64, entries []Entry, key []byte) *Archive {
	arc := &Archive{
		path: path, format: format, kind: kind, file: f, size: size,
		entries: entries, key: key,
		byKey:  make(map[string]int, len(entries)),
		byStem: make(map[string]int, len(entries)),
	}
	for i := range entries {
		key := normalizeKey(entries[i].Name)
		if _, ok := arc.byKey[key]; !ok {
			arc.byKey[key] = i
		}
		if stem := stemKey(key); stem != "" {
			if _, ok := arc.byStem[stem]; !ok {
				arc.byStem[stem] = i
			}
		}
	}
	return arc
}

func readAtFull(f *os.File, buf []byte, off int64) error {
	if len(buf) == 0 {
		return nil
	}
	if _, err := f.ReadAt(buf, off); err != nil {
		return err
	}
	return nil
}

func le32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
func le16(b []byte) uint16 { return binary.LittleEndian.Uint16(b) }

// dxor XORs data with the DXA key starting at absolute offset start.
func dxor(data, key []byte, start int64) {
	if len(key) == 0 {
		return
	}
	kp := int(start % int64(len(key)))
	if kp < 0 {
		kp += len(key)
	}
	for i := range data {
		data[i] ^= key[kp]
		kp++
		if kp == len(key) {
			kp = 0
		}
	}
}

// xorReader decrypts a bounded DXA member while it is streamed.
type xorReader struct {
	r     *io.SectionReader
	key   []byte
	start int64
	pos   int64
}

func (x *xorReader) Read(p []byte) (int, error) {
	n, err := x.r.Read(p)
	if n > 0 && len(x.key) > 0 {
		kp := int((x.start + x.pos) % int64(len(x.key)))
		if kp < 0 {
			kp += len(x.key)
		}
		for i := 0; i < n; i++ {
			p[i] ^= x.key[kp]
			kp++
			if kp == len(x.key) {
				kp = 0
			}
		}
		x.pos += int64(n)
	}
	return n, err
}

func (x *xorReader) Close() error { return nil }
