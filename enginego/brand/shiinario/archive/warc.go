package archive

import (
	"fmt"
	"io"
	"os"
)

// WARC format summary (OpenShiina WarcOpener):
//
//	1.0  Forest's predecessor format: index at the dword at 8, 0x18-byte records
//	     (16-byte name, u32 offset, u32 size), index XORed with FE E5, entries
//	     optionally "Ylz"+size+Ylz16.
//	1.1  index in the clear, 16-byte names, no content keys.
//	1.2-1.6 index XORed with the index offset then range-coded (WarcRangeDecoder);
//	     entries may be encrypted with the game's scheme and packed as YH1/YPK/YLZ.
//	1.7  same as 1.2-1.6 but the index is zlib, XORed with ~version as well.
//
// Everything after opening is read through the file handle; Archive.lock
// serializes reads because the scheme PRNG is stateful.

// IsWarc reports whether path carries the ShiinaRio signature. OpenShiina only
// compares bytes 4..6 with " 1." plus the 16-byte minimum size; the version
// digit is validated by ArchiveVersion/Open.
func IsWarc(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() < 16 {
		return false
	}
	head, err := readFileAt(file, 0, 8)
	return err == nil && head[4] == ' ' && head[5] == '1' && head[6] == '.'
}

// ArchiveVersion returns 100 for "WARC 1.0" through 170 for "WARC 1.7". The
// full 8-byte signature must be present; an unrelated file returns false.
func ArchiveVersion(path string) (int, bool) {
	file, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer file.Close()
	head, err := readFileAt(file, 0, 8)
	if err != nil || head[0] != 'W' || head[1] != 'A' || head[2] != 'R' || head[3] != 'C' ||
		head[4] != ' ' || head[5] != '1' || head[6] != '.' {
		return 0, false
	}
	minor := int(head[7] - '0')
	if minor < 0 || minor > 7 {
		return 0, false
	}
	return 100 + minor*10, true
}

// NeedsNoScheme reports whether a WARC version stores entries without a game
// key: 1.0 and 1.1 use 16-byte names and plain (or Ylz-packed) data.
func NeedsNoScheme(version int) bool { return version <= 110 }

func readFileAt(file *os.File, offset int64, count int) ([]byte, error) {
	if offset < 0 || count < 0 {
		return nil, ErrCorrupt
	}
	buf := make([]byte, count)
	n, err := file.ReadAt(buf, offset)
	if n != count {
		return nil, ErrCorrupt
	}
	if err != nil && err != io.EOF {
		return nil, ErrCorrupt
	}
	return buf, nil
}

func readFileU32(file *os.File, offset int64) (uint32, error) {
	buf, err := readFileAt(file, offset, 4)
	if err != nil {
		return 0, err
	}
	return leU32At(buf, 0), nil
}

// Open opens path with the selected scheme. A nil scheme is resolved exactly as
// OpenShiina does: WARC 1.1 gets a keyless Warc110 scheme named after the
// selection (or empty); 1.2+ asks the default FormatManager to map the game
// executable or archive name to a scheme. Call OpenAuto to also get the
// folder-derived scheme for 1.0/1.1.
func Open(path string, selected *EncryptionScheme) (*Archive, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	size := info.Size()
	if size < 16 {
		file.Close()
		return nil, ErrNotWarc
	}
	head, err := readFileAt(file, 0, 8)
	if err != nil || head[4] != ' ' || head[5] != '1' || head[6] != '.' {
		file.Close()
		return nil, ErrNotWarc
	}
	minor := int(head[7] - '0')
	if minor < 0 || minor > 7 {
		file.Close()
		return nil, ErrUnsupportedVersion
	}
	version := 100 + minor*10

	selectedName := ""
	if selected != nil {
		selectedName = selected.Name
	}
	if version == 100 {
		return openForest(path, file, size, selectedName)
	}

	indexOffsetU32, err := readFileU32(file, 8)
	if err != nil {
		file.Close()
		return nil, err
	}
	// The index offset is stored as a dword XORed with this constant.
	indexOffset := uint64(indexOffsetU32) ^ uint64(0xF182AD82)
	if indexOffset >= uint64(size) {
		file.Close()
		return nil, ErrCorrupt
	}

	var scheme *EncryptionScheme
	if version == 110 {
		scheme = NewWarc110(selectedName)
	} else {
		scheme = selected
	}
	if scheme == nil {
		// No silent guessed fallback: the index does not depend on ShiinaImage,
		// so a wrong guess can open fine and then fail on every entry.
		if manager := DefaultManager(); manager != nil {
			if title, ok := manager.LookupGame(path); ok && title != "" {
				scheme = manager.Scheme(title)
			}
		}
	}
	if scheme == nil {
		file.Close()
		return nil, ErrNoScheme
	}

	decoder, err := NewDecoder(version, scheme)
	if err != nil {
		file.Close()
		return nil, err
	}
	maxIndexLength := int(decoder.MaxIndexLength())
	indexLength := uint64(maxIndexLength)
	if remain := uint64(size) - indexOffset; indexLength > remain {
		indexLength = remain
	}
	if indexLength < 8 {
		file.Close()
		return nil, ErrNotWarc
	}
	readLength := int(indexLength)

	// The C++ opener reads only indexLength bytes but keeps a full-sized,
	// zero-filled buffer: Decrypt uses its length to decide which key path
	// applies. Reproduce that layout.
	encIndex := make([]byte, maxIndexLength)
	if err := readFileInto(file, int64(indexOffset), encIndex[:readLength]); err != nil {
		file.Close()
		return nil, err
	}
	if err := decoder.DecryptIndex(uint32(indexOffset), encIndex); err != nil {
		file.Close()
		return nil, err
	}

	var index []byte
	switch {
	case version == 110:
		index = encIndex[:readLength]
	case version < 170:
		unpacked, err := DecodeRange(encIndex[:readLength], maxIndexLength)
		if err != nil {
			file.Close()
			return nil, err
		}
		if len(unpacked) == 0 {
			file.Close()
			return nil, ErrCorrupt
		}
		index = unpacked
	default:
		if readLength <= 8 || encIndex[8] != 0x78 {
			file.Close()
			return nil, fmt.Errorf("%w: index is not zlib", ErrWrongScheme)
		}
		inflated := make([]byte, maxIndexLength)
		n, err := inflateInto(encIndex[8:readLength], inflated)
		if err != nil {
			file.Close()
			return nil, err
		}
		if n == 0 {
			file.Close()
			return nil, ErrCorrupt
		}
		index = inflated[:n]
	}

	nameSize := decoder.EntryNameSize()
	recordSize := nameSize + 24
	dir := make([]Entry, 0, 256)
	unique := make(map[string]struct{}, 256)
	for pos := 0; pos+nameSize <= len(index); pos += recordSize {
		// A record cut short after its name is corrupt, as the C# BinaryReader
		// would throw on the missing fields.
		if pos+recordSize > len(index) {
			file.Close()
			return nil, ErrCorrupt
		}
		record := index[pos : pos+recordSize]
		name := cStringCP932(record[:nameSize])
		entry := Entry{
			Name:   name,
			Type:   guessType(name),
			IsWarc: true,
		}
		off, err := leU32(record, nameSize)
		if err != nil {
			file.Close()
			return nil, err
		}
		storedSize, err := leU32(record, nameSize+4)
		if err != nil {
			file.Close()
			return nil, err
		}
		// Checked in uint64: the C++ uint32 addition could wrap and accept an
		// entry that points outside the file.
		if uint64(off)+uint64(storedSize) > uint64(size) {
			file.Close()
			return nil, ErrCorrupt
		}
		entry.Offset = int64(off)
		entry.Size = storedSize
		entry.UnpackedSize, err = leU32(record, nameSize+8)
		if err != nil {
			file.Close()
			return nil, err
		}
		entry.IsPacked = entry.Size != entry.UnpackedSize
		fileTime, err := leU64(record, nameSize+12)
		if err != nil {
			file.Close()
			return nil, err
		}
		entry.FileTime = int64(fileTime)
		entry.Flags, err = leU32(record, nameSize+20)
		if err != nil {
			file.Close()
			return nil, err
		}
		if entry.Name != "" && record[0] < 0x80 {
			folded := foldCase(entry.Name)
			if _, dup := unique[folded]; !dup {
				unique[folded] = struct{}{}
				dir = append(dir, entry)
			}
		}
	}
	if len(dir) == 0 {
		file.Close()
		return nil, ErrCorrupt
	}

	warc := &Archive{
		Entries:    dir,
		SchemeName: scheme.Name,
		path:       path,
		version:    version,
		file:       file,
		size:       size,
		decoder:    decoder,
		byName:     make(map[string]int, len(dir)),
	}
	for i := range dir {
		key := foldCase(dir[i].Name)
		if _, exists := warc.byName[key]; !exists {
			warc.byName[key] = i
		}
	}
	return warc, nil
}

// OpenAuto resolves a scheme through the default FormatManager, installing the
// embedded Formats.Json manager if none is set. This gives WARC 1.0/1.1
// archives a folder-derived scheme name and lets other versions use the game
// mapping without any session setup. When the manager has no answer, Open's own
// fallback still applies.
func OpenAuto(path string) (*Archive, error) {
	manager := EnsureDefaultManager()
	var scheme *EncryptionScheme
	if manager != nil {
		scheme = manager.SchemeForArchive(path)
	}
	return Open(path, scheme)
}

// openForest parses WARC 1.0. The index offset is the plain dword at 8, the
// index is at most 0xC000 bytes, XORed byte-pairwise with FE E5, and holds at
// most 0x800 0x18-byte records.
func openForest(path string, file *os.File, size int64, schemeName string) (*Archive, error) {
	indexOffsetU32, err := readFileU32(file, 8)
	if err != nil {
		file.Close()
		return nil, err
	}
	indexOffset := uint64(indexOffsetU32)
	if indexOffset >= uint64(size) {
		file.Close()
		return nil, ErrCorrupt
	}
	countBytes := uint64(0xC000)
	if remain := uint64(size) - indexOffset; countBytes > remain {
		countBytes = remain
	}
	index, err := readFileAt(file, int64(indexOffset), int(countBytes))
	if err != nil {
		file.Close()
		return nil, err
	}
	count := len(index) / 0x18
	if count == 0 || count > 0x800 {
		file.Close()
		return nil, ErrNotWarc
	}
	for i := 0; i+1 < len(index); i += 2 {
		index[i] ^= 0xFE
		index[i+1] ^= 0xE5
	}

	dir := make([]Entry, 0, count)
	unique := make(map[string]struct{}, count)
	for i := 0; i < count; i++ {
		record := index[i*0x18 : (i+1)*0x18]
		entry := Entry{
			Name:         cStringCP932(record[:0x10]),
			Type:         guessType(cStringCP932(record[:0x10])),
			Offset:       int64(leU32At(record, 0x10)),
			Size:         leU32At(record, 0x14),
			UnpackedSize: leU32At(record, 0x14),
		}
		if !entry.CheckPlacement(size) {
			file.Close()
			return nil, ErrCorrupt
		}
		if entry.Name != "" {
			folded := foldCase(entry.Name)
			if _, dup := unique[folded]; !dup {
				unique[folded] = struct{}{}
				dir = append(dir, entry)
			}
		}
	}
	if len(dir) == 0 {
		file.Close()
		return nil, ErrCorrupt
	}
	decoder, err := NewDecoder(100, NewWarc110(schemeName))
	if err != nil {
		file.Close()
		return nil, err
	}
	warc := &Archive{
		Entries:    dir,
		SchemeName: schemeName,
		path:       path,
		version:    100,
		file:       file,
		size:       size,
		decoder:    decoder,
		byName:     make(map[string]int, len(dir)),
	}
	for i := range dir {
		key := foldCase(dir[i].Name)
		if _, exists := warc.byName[key]; !exists {
			warc.byName[key] = i
		}
	}
	return warc, nil
}

// Read returns an entry's decrypted and unpacked bytes. The name must match the
// archive's folded name exactly (OpenShiina has no extension fallback here).
func (a *Archive) Read(name string) ([]byte, error) {
	i, ok := a.Find(name)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrEntryNotFound, name)
	}
	return a.ReadAt(i)
}

// ReadAt returns entry i's bytes. Each call allocates one buffer sized by the
// entry; use ReadAtInto to reuse a scratch buffer for stored (unpacked) entries.
func (a *Archive) ReadAt(i int) ([]byte, error) {
	return a.ReadAtInto(i, nil)
}

// ReadAtInto reads entry i, using dst as scratch for the stored bytes when it
// has enough capacity. For a stored entry the result aliases dst (as
// dst[:Size]). For a packed entry dst is only scratch: the unpack buffer is
// allocated at the declared UnpackedSize, because the input and output must
// not overlap. The caller must not use dst after a packed read.
func (a *Archive) ReadAtInto(i int, dst []byte) ([]byte, error) {
	if a == nil || i < 0 || i >= len(a.Entries) {
		return nil, ErrEntryNotFound
	}
	a.lock.Lock()
	defer a.lock.Unlock()
	if a.file == nil {
		return nil, ErrClosed
	}
	entry := a.Entries[i]
	if a.version == 100 {
		return a.openForestEntryLocked(entry, dst)
	}
	return a.openEntryLocked(entry, dst)
}

func (a *Archive) readRawLocked(offset int64, buf []byte) error {
	if offset < 0 || uint64(offset)+uint64(len(buf)) > uint64(a.size) {
		return ErrCorrupt
	}
	n, err := a.file.ReadAt(buf, offset)
	if n != len(buf) {
		return ErrCorrupt
	}
	if err != nil && err != io.EOF {
		return ErrCorrupt
	}
	return nil
}

func (a *Archive) rawBuffer(size uint32, dst []byte) []byte {
	n := int(size)
	if cap(dst) >= n {
		return dst[:n]
	}
	return make([]byte, n)
}

// openEntryLocked handles WARC 1.1-1.7 entries. The lock is held for the whole
// read/decrypt/unpack sequence because the scheme PRNG is shared.
func (a *Archive) openEntryLocked(entry Entry, dst []byte) ([]byte, error) {
	if entry.Size > maxEntrySize {
		return nil, ErrCorrupt
	}
	raw := a.rawBuffer(entry.Size, dst)
	if err := a.readRawLocked(entry.Offset, raw); err != nil {
		return nil, err
	}
	if !entry.IsWarc || entry.Size <= 8 {
		return raw, nil
	}

	sig := leU32At(raw, 0)
	unpackedSize := leU32At(raw, 4)
	decoder := a.decoder
	if decoder.WarcVersion() > 110 {
		// Some repacked archives (English translations) store the signature in
		// the clear. Try the XORed form first, then the plain one, as the engine
		// does.
		packedSignature := func(s uint32) bool {
			switch s & 0xFFFFFF {
			case 0x314859, 0x4B5059, 0x5A4C59: // 'YH1', 'YPK', 'YLZ'
				return true
			}
			return false
		}
		plain := sig
		sig ^= (unpackedSize ^ 0x82AD82) & 0xFFFFFF
		if !packedSignature(sig) && packedSignature(plain) {
			sig = plain
		}

		if entry.Flags&0x80000000 != 0 {
			if err := decoder.Decrypt(raw, 8, entry.Size-8); err != nil {
				return nil, err
			}
		}
		if extra := decoder.ExtraCrypt(); extra != nil {
			if err := extra.Decrypt(raw, 8, entry.Size-8, 0x202); err != nil {
				return nil, err
			}
		}
		if entry.Flags&0x20000000 != 0 {
			if err := decoder.Decrypt2(raw, 8, entry.Size-8); err != nil {
				return nil, err
			}
		}
	}

	var unpack func(input, output []byte) error
	switch sig & 0xFFFFFF {
	case 0x314859:
		unpack = unpackYH1
	case 0x4B5059:
		unpack = unpackYPK
	case 0x5A4C59:
		unpack = unpackYLZ
	}
	if unpack == nil {
		return raw, nil
	}
	if unpackedSize > maxEntrySize {
		return nil, ErrCorrupt
	}

	unpacked := make([]byte, int(unpackedSize))
	if err := unpack(raw, unpacked); err != nil {
		return nil, err
	}
	if decoder.WarcVersion() > 110 {
		if entry.Flags&0x40000000 != 0 {
			if err := decoder.Decrypt2(unpacked, 0, uint32(len(unpacked))); err != nil {
				return nil, err
			}
		}
		if extra := decoder.ExtraCrypt(); extra != nil {
			if err := extra.Decrypt(unpacked, 0, uint32(len(unpacked)), 0x204); err != nil {
				return nil, err
			}
		}
	}
	return unpacked, nil
}

// openForestEntryLocked handles a WARC 1.0 entry: plain, or "Ylz" + i32 size +
// 0xE6-XORed LZ16 payload.
func (a *Archive) openForestEntryLocked(entry Entry, dst []byte) ([]byte, error) {
	if entry.Size > maxEntrySize {
		return nil, ErrCorrupt
	}
	raw := a.rawBuffer(entry.Size, dst)
	if err := a.readRawLocked(entry.Offset, raw); err != nil {
		return nil, err
	}
	if len(raw) < 8 || raw[0] != 'Y' || raw[1] != 'l' || raw[2] != 'z' {
		return raw, nil
	}
	unpacked := int32(leU32At(raw, 4))
	if unpacked < 0 || int64(unpacked) > maxEntrySize {
		return nil, ErrCorrupt
	}
	return unpackYlz16(raw[8:], int(unpacked))
}

// readFileInto fills dst from offset; a short read or an offset outside the
// file is ErrCorrupt. It exists so Open can report a bad index read before any
// allocation of the unpacked index.
func readFileInto(file *os.File, offset int64, dst []byte) error {
	if offset < 0 {
		return ErrCorrupt
	}
	n, err := file.ReadAt(dst, offset)
	if n != len(dst) {
		return ErrCorrupt
	}
	if err != nil && err != io.EOF {
		return ErrCorrupt
	}
	return nil
}
