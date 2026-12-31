package archive

import (
	"os"
	"sync"
)

// Entry is one record from a WARC index.
//
// WARC 1.1-1.7 records carry a file time and flags; WARC 1.0 (Forest) records
// have neither. Size is the stored (possibly packed) length, UnpackedSize the
// length the game reads. Offset is relative to the archive file start and has
// already been checked against the file length when the archive was opened.
type Entry struct {
	// Name is the CP932 name decoded to UTF-8.
	Name string
	// Type is guessed from the extension: image, audio, text or binary.
	Type string
	// Offset and Size locate the stored bytes.
	Offset int64
	Size   uint32
	// UnpackedSize is the size after the YH1/YPK/YLZ/Ylz unpacker.
	UnpackedSize uint32
	// IsPacked is Size != UnpackedSize, as in OpenShiina.
	IsPacked bool
	// IsWarc is true for WARC 1.1+ records; WARC 1.0 has no time/flags.
	IsWarc   bool
	FileTime int64
	Flags    uint32
}

// CheckPlacement reports whether the entry lies inside a file of maxOffset
// bytes. Both endpoints are checked without overflowing int64. A negative
// offset is rejected even though the C++ helper would accept it; parsed WARC
// offsets are unsigned, so this only tightens a degenerate case.
func (e Entry) CheckPlacement(maxOffset int64) bool {
	if e.Offset < 0 || e.Offset >= maxOffset {
		return false
	}
	if int64(e.Size) > maxOffset {
		return false
	}
	return e.Offset <= maxOffset-int64(e.Size)
}

// Archive is an opened WARC file. Its entry index is immutable; the file and
// decoder PRNG are shared and serialized by lock.
type Archive struct {
	// Entries is the de-duplicated directory in index order. Treat it as
	// read-only: it is shared with the Archive's name lookup.
	Entries []Entry
	// SchemeName is the scheme that opened the archive (folder name for 1.0/1.1).
	SchemeName string

	path    string
	version int
	file    *os.File
	size    int64
	decoder *Decoder
	byName  map[string]int
	lock    sync.Mutex
}

// Version returns 100 for 1.0 through 170 for 1.7.
func (a *Archive) Version() int { return a.version }

// Path returns the archive path given to Open.
func (a *Archive) Path() string { return a.path }

// Scheme returns the encryption scheme that opened the archive. It also carries
// the engine Version and LargeAddressAware flag the SCN VM needs. Treat the
// returned scheme as read-only.
func (a *Archive) Scheme() *EncryptionScheme {
	if a == nil || a.decoder == nil {
		return nil
	}
	return a.decoder.Scheme()
}

// Close closes the underlying file. It is safe to call more than once; later
// reads return ErrClosed.
func (a *Archive) Close() error {
	if a == nil {
		return nil
	}
	a.lock.Lock()
	defer a.lock.Unlock()
	if a.file == nil {
		return nil
	}
	err := a.file.Close()
	a.file = nil
	return err
}

// EntryAt returns a copy of entry i (index into Entries).
func (a *Archive) EntryAt(i int) (Entry, bool) {
	if a == nil || i < 0 || i >= len(a.Entries) {
		return Entry{}, false
	}
	return a.Entries[i], true
}

// Find maps a name to its entry index. It uses the same case folding as
// OpenShiina: the first record with a folded name wins, duplicates are ignored.
func (a *Archive) Find(name string) (int, bool) {
	if a == nil || name == "" || a.byName == nil {
		return 0, false
	}
	i, ok := a.byName[foldCase(name)]
	return i, ok
}

// Names returns the entry names in index order. The slice is newly allocated;
// the strings themselves are shared with Entries and must not be modified.
func (a *Archive) Names() []string {
	if a == nil {
		return nil
	}
	names := make([]string, len(a.Entries))
	for i := range a.Entries {
		names[i] = a.Entries[i].Name
	}
	return names
}
