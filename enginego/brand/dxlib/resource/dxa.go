package resource

import (
	"fmt"
	"os"
	"strings"
)

// dxaKeyBytes is the 12-byte DXA key produced by DxKey.CreateKey for an
// empty password: GARbro's DxKey transform applied to twelve 0xAA bytes.
// It is the key both shipped titles use for md_se/md_cv/md_cv2.
var dxaKeyBytes = [12]byte{0x55, 0xAA, 0x20, 0x55, 0x55, 0x06, 0x55, 0xAA, 0x55, 0xD5, 0x7C, 0x66}

// dxaSignatureMask is key[0:4]; signature ^ mask must end in "DX" with the
// version in the high 16 bits (ArcDX.TryOpen).
const dxaSignatureMask = 0x5520AA55

const dxaDXMarker = 0x5844 // 'DX'

// parseDXA opens a DxLib DXA container. Only versions 1-4 are accepted: the
// v6/v8 key-guessing paths have no sample in these installs and are not wired.
func parseDXA(f *os.File, size int64, kind Kind) (*Archive, error) {
	if size < 0x1C {
		return nil, ErrUnknownFormat
	}
	var sigBuf [4]byte
	if err := readAtFull(f, sigBuf[:], 0); err != nil {
		return nil, fmt.Errorf("read signature: %w", err)
	}
	sig := le32(sigBuf[:])
	test := sig ^ dxaSignatureMask
	if uint16(test) != dxaDXMarker {
		return nil, ErrUnknownFormat
	}
	version := int(uint16(test >> 16))
	if version < 1 || version > 4 {
		return nil, fmt.Errorf("DXA version %d: %w", version, ErrUnsupported)
	}

	var hdr [0x18]byte
	if err := readAtFull(f, hdr[:], 4); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	dxor(hdr[:], dxaKeyBytes[:], 4)
	indexSize := int64(le32(hdr[0:4]))
	baseOffset := int64(le32(hdr[4:8]))
	indexOffset := int64(le32(hdr[8:12]))
	fileTable := int64(le32(hdr[12:16]))
	dirTable := int64(le32(hdr[16:20]))

	if indexSize <= 0 || indexSize > maxDXAIndexBytes {
		return nil, fmt.Errorf("DXA index size %d: %w", indexSize, ErrUnknownFormat)
	}
	if baseOffset < 0x1C || baseOffset > size {
		return nil, fmt.Errorf("DXA base offset %d: %w", baseOffset, ErrUnknownFormat)
	}
	if indexOffset <= baseOffset || indexOffset > size || indexOffset+indexSize > size {
		return nil, fmt.Errorf("DXA index span %d+%d outside %d: %w", indexOffset, indexSize, size, ErrUnknownFormat)
	}
	if fileTable < 0 || fileTable >= indexSize || dirTable < 0 || dirTable >= indexSize {
		return nil, fmt.Errorf("DXA tables %d/%d outside index: %w", fileTable, dirTable, ErrUnknownFormat)
	}

	idx := make([]byte, indexSize)
	if err := readAtFull(f, idx, indexOffset); err != nil {
		return nil, fmt.Errorf("read DXA index: %w", err)
	}
	dxor(idx, dxaKeyBytes[:], indexOffset)

	entrySize := 0x2C
	if version < 2 {
		entrySize = 0x28
	}
	parser := dxaIndex{
		idx: idx, fileTable: fileTable, dirTable: dirTable, entrySize: entrySize,
		baseOffset: baseOffset, fileSize: size, kind: kind,
	}
	if err := parser.readTable("", 0, 0); err != nil {
		return nil, err
	}
	if len(parser.entries) == 0 {
		return nil, fmt.Errorf("%w: DXA has no members", ErrUnknownFormat)
	}
	if err := checkDXAAnchor(f, parser.entries); err != nil {
		return nil, err
	}
	return newArchive(f.Name(), FormatDXA4, kind, f, size, parser.entries, dxaKeyBytes[:]), nil
}

type dxaIndex struct {
	idx        []byte
	fileTable  int64
	dirTable   int64
	entrySize  int
	baseOffset int64
	fileSize   int64
	kind       Kind
	entries    []Entry
}

// nameAt resolves a name table offset. A name record starts with a u16 that
// is multiplied by four and biased by four; the CP932 string follows at that
// position. Offsets are absolute within the decrypted index (ArcDX
// ExtractFileName).
func (d *dxaIndex) nameAt(off int64) (string, error) {
	if off < 0 || off >= int64(len(d.idx)) {
		return "", fmt.Errorf("DXA name offset %d outside index: %w", off, ErrUnknownFormat)
	}
	if int64(len(d.idx))-off < 2 {
		return "", fmt.Errorf("DXA truncated name record: %w", ErrUnknownFormat)
	}
	skip := int64(le16(d.idx[off:off+2]))*4 + 4
	pos := off + skip
	if pos <= 0 || pos >= int64(len(d.idx)) {
		return "", fmt.Errorf("DXA name payload outside index: %w", ErrUnknownFormat)
	}
	end := pos + int64(maxEntryName)
	if end > int64(len(d.idx)) {
		end = int64(len(d.idx))
	}
	raw := d.idx[pos:end]
	if i := indexNUL(raw); i >= 0 {
		raw = raw[:i]
	}
	name := cleanEntryName(string(raw))
	if name == "" || !plausibleName(name) {
		return "", fmt.Errorf("DXA implausible member name %q: %w", name, ErrUnknownFormat)
	}
	return name, nil
}

func (d *dxaIndex) readTable(prefix string, tableOffset int64, depth int) error {
	if depth > maxDXADirectoryDepth {
		return fmt.Errorf("DXA directory nesting too deep: %w", ErrUnknownFormat)
	}
	pos := d.dirTable + tableOffset
	if pos < 0 || pos+16 > int64(len(d.idx)) {
		return fmt.Errorf("DXA directory record outside index: %w", ErrUnknownFormat)
	}
	dirOffset := int64(int32(le32(d.idx[pos : pos+4])))
	parentOffset := int64(int32(le32(d.idx[pos+4 : pos+8])))
	fileCount := int64(int32(le32(d.idx[pos+8 : pos+12])))
	fileTableRel := int64(le32(d.idx[pos+12 : pos+16]))

	if dirOffset != -1 && parentOffset != -1 {
		name, err := d.nameAt(dirOffset)
		if err != nil {
			return err
		}
		prefix = prefix + "/" + name
	}
	if fileCount < 0 || fileCount > maxDXAEntries || int64(len(d.entries))+fileCount > maxDXAEntries {
		return fmt.Errorf("DXA file count %d: %w", fileCount, ErrUnknownFormat)
	}
	tableStart := d.fileTable + fileTableRel
	if tableStart < 0 || tableStart+fileCount*int64(d.entrySize) > int64(len(d.idx)) {
		return fmt.Errorf("DXA file table outside index: %w", ErrUnknownFormat)
	}

	for i := int64(0); i < fileCount; i++ {
		rec := tableStart + i*int64(d.entrySize)
		nameOff := int64(le32(d.idx[rec : rec+4]))
		attr := le32(d.idx[rec+4 : rec+8])
		off := int64(le32(d.idx[rec+0x20 : rec+0x24]))
		size := int64(le32(d.idx[rec+0x24 : rec+0x28]))
		if attr&0x10 != 0 {
			if off == 0 || off == tableOffset {
				return fmt.Errorf("DXA directory recursion loop: %w", ErrUnknownFormat)
			}
			if err := d.readTable(prefix, off, depth+1); err != nil {
				return err
			}
			continue
		}
		var packed int64 = -1
		if d.entrySize >= 0x2C {
			packed = int64(int32(le32(d.idx[rec+0x28 : rec+0x2C])))
		}
		if packed != -1 {
			// No shipped member is compressed. Do not wire an unverified path.
			return fmt.Errorf("DXA packed member (packed_size=%d): %w", packed, ErrUnsupported)
		}
		name, err := d.nameAt(nameOff)
		if err != nil {
			return err
		}
		if size < 0 || off < 0 {
			return fmt.Errorf("DXA member %q has negative placement: %w", name, ErrUnknownFormat)
		}
		abs := d.baseOffset + off
		if abs > d.fileSize || size > d.fileSize-abs {
			return fmt.Errorf("DXA member %q outside file: %w", name, ErrUnknownFormat)
		}
		display := name
		if prefix != "" {
			display = strings.TrimPrefix(prefix+"/"+name, "/")
		}
		d.entries = append(d.entries, Entry{
			Name:      display,
			Size:      size,
			Offset:    abs,
			Kind:      d.kind,
			Container: containerHint(FormatDXA4, name),
		})
	}
	return nil
}

// knownMediaMagic reports whether a decrypted DXA member begins with a
// container this package or the host media layer understands. It is used
// only as a detection anchor, never to choose a decoder.
func knownMediaMagic(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	switch {
	case string(head[0:4]) == "OggS", // Ogg Vorbis
		string(head[0:4]) == "RIFF",        // WAVE
		head[0] == 'Y' && head[1] == 'B',   // YB/PRS image
		head[0] == 'B' && head[1] == 'M',   // BMP
		head[0] == 0xFF && head[1] == 0xD8, // JPEG
		head[0] == 0x89 && head[1] == 'P':  // PNG
		return true
	case string(head[0:4]) == "WADY":
		return true
	}
	return false
}

// checkDXAAnchor samples decrypted members and requires the overwhelming
// majority to begin with a known media container. The shipped DXA archives
// hold Ogg Vorbis only; without this anchor a random file that happens to
// satisfy the key test must not be accepted.
func checkDXAAnchor(f *os.File, entries []Entry) error {
	const sampleTarget = 64
	step := 1
	if len(entries) > sampleTarget {
		step = len(entries) / sampleTarget
	}
	checked, ok := 0, 0
	for i := 0; i < len(entries); i += step {
		e := &entries[i]
		n := int64(8)
		if e.Size < n {
			n = e.Size
		}
		buf := make([]byte, n)
		if err := readAtFull(f, buf, e.Offset); err != nil {
			return fmt.Errorf("read %q: %w", e.Name, err)
		}
		dxor(buf, dxaKeyBytes[:], e.Offset)
		checked++
		if knownMediaMagic(buf) {
			ok++
		}
	}
	if checked == 0 || ok*10 < checked*9 {
		return fmt.Errorf("DXA members not proven media (%d/%d): %w", ok, checked, ErrUnknownFormat)
	}
	return nil
}
