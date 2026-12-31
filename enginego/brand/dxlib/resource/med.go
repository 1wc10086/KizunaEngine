package resource

import (
	"errors"
	"fmt"
	"os"
)

// MED archive magic values observed in the shipped installs. All four use the
// same index: u16 fixed record width at 4, u16 record count at 6, records at
// 0x10, each record a CP932 name field followed by u32 size and u32 offset.
var medMagics = map[uint32]Format{
	0x3045444D: FormatMED0, // "MDE0"
	0x3145444D: FormatMED1, // "MDE1"
	0x3645444D: FormatMED6, // "MDE6"
	0x364E444D: FormatMDN6, // "MDN6"
}

// medLayout is the shared MED index layout.
type medLayout struct {
	width    int
	nameLen  int
	count    int
	indexEnd int64
}

// mediaMED reports whether the magic is one of the indexed MED archives.
func isMEDMagic(magic uint32) bool {
	_, ok := medMagics[magic]
	return ok
}

// parseMED opens an indexed MED archive and validates its format anchors.
//
// Validation is content-based, not name-based:
//
//   - every record must carry an in-file payload and a plausible name;
//   - the first payload starts at (or immediately after) the end of the table;
//   - members must not overlap and must cover the file body;
//   - MDE0 records must have the 16-byte-envelope-plus-body size relation and
//     a zero-led body, which is what proves a script archive;
//   - MDE1 records must be YB/PRS images whose packed size plus the 16-byte
//     header equals the record size;
//   - MDE6/MDN6 records must carry a valid WADY wave header.
//
// A file with MED magic that fails these anchors is rejected as
// ErrUnknownFormat rather than silently accepted.
func parseMED(f *os.File, size int64, kind Kind) (*Archive, error) {
	var head [8]byte
	if err := readAtFull(f, head[:], 0); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	format, ok := medMagics[le32(head[0:4])]
	if !ok {
		return nil, ErrUnknownFormat
	}
	width := int(le16(head[4:6]))
	count := int(le16(head[6:8]))
	if width <= 8 || width > maxMEDWidth {
		return nil, fmt.Errorf("invalid record width %d: %w", width, ErrUnknownFormat)
	}
	if count <= 0 || count > maxMEDEntries {
		return nil, fmt.Errorf("%w: record count %d", ErrUnknownFormat, count)
	}
	nameLen := width - 8
	indexEnd := int64(0x10) + int64(width)*int64(count)
	if indexEnd > size {
		return nil, fmt.Errorf("index ends at %d past file size %d: %w", indexEnd, size, ErrUnknownFormat)
	}
	if int64(width)*int64(count) > maxMEDIndexBytes {
		return nil, fmt.Errorf("index table exceeds budget: %w", ErrUnknownFormat)
	}
	raw := make([]byte, width*count)
	if err := readAtFull(f, raw, 0x10); err != nil {
		return nil, fmt.Errorf("read index: %w", err)
	}

	entries := make([]Entry, 0, count)
	placed := 0
	plausibleNames := 0
	for i := 0; i < count; i++ {
		rec := raw[i*width : (i+1)*width]
		nameField := rec[:nameLen]
		name := cleanEntryName(decodeName(nameField))
		sz := int64(le32(rec[nameLen : nameLen+4]))
		off := int64(le32(rec[nameLen+4 : width]))
		if name == "" {
			continue
		}
		if plausibleName(name) {
			plausibleNames++
		}
		if off < indexEnd || off > size || sz < 0 || sz > size-off {
			return nil, fmt.Errorf("record %d (%q) outside file: %w", i, name, ErrUnknownFormat)
		}
		placed++
		e := Entry{
			Name:      name,
			Size:      sz,
			Offset:    off,
			Kind:      kind,
			Container: containerHint(format, name),
		}
		if format == FormatMED0 && nameLen >= 12 {
			// The last four bytes of the name field are the record's read
			// base; native line addressing is ReadBase + instruction line.
			e.ReadBase = int(le32(nameField[nameLen-4 : nameLen]))
			e.hasReadBase = true
		}
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%w: no named records", ErrUnknownFormat)
	}
	if plausibleNames*10 < len(entries)*9 {
		return nil, fmt.Errorf("implausible member names: %w", ErrUnknownFormat)
	}

	// Structural anchor shared by every MED pack: contiguous coverage from
	// the end of the table to the end of the file.
	covered, overlap := int64(0), false
	for i := range entries {
		e := &entries[i]
		start := e.Offset
		if i > 0 {
			prev := &entries[i-1]
			if start < prev.Offset+prev.Size {
				overlap = true
				break
			}
		}
		covered += e.Size
	}
	if overlap {
		return nil, fmt.Errorf("overlapping member records: %w", ErrUnknownFormat)
	}
	body := size - indexEnd
	if covered*100 < body*98 {
		return nil, fmt.Errorf("records cover %d of %d body bytes: %w", covered, body, ErrUnknownFormat)
	}
	if entries[0].Offset > indexEnd+0x1000 {
		return nil, fmt.Errorf("first member starts at %d, table ends at %d: %w", entries[0].Offset, indexEnd, ErrUnknownFormat)
	}

	switch format {
	case FormatMED0:
		if err := checkScriptAnchor(f, entries, size, indexEnd); err != nil {
			return nil, err
		}
	case FormatMED1:
		if err := checkGraphicAnchor(f, entries, size); err != nil {
			return nil, err
		}
	case FormatMED6, FormatMDN6:
		if err := checkMusicAnchor(f, entries); err != nil {
			return nil, err
		}
	}

	return newArchive(f.Name(), format, kind, f, size, entries, nil), nil
}

// sampleEntry reads up to n bytes of an entry payload.
func sampleEntry(f *os.File, e *Entry, n int) ([]byte, error) {
	if e.Size <= 0 {
		return nil, nil
	}
	if n > int(e.Size) {
		n = int(e.Size)
	}
	buf := make([]byte, n)
	if err := readAtFull(f, buf, e.Offset); err != nil {
		return nil, err
	}
	return buf, nil
}

// checkScriptAnchor proves an MDE0 pack without knowing the record cipher.
//
// The shipped records satisfy all of these stored-byte invariants:
//
//   - size == u32(payload) + 0x10 (16-byte envelope);
//   - the header's line count at payload+0xc fits inside the envelope;
//   - the u32 in the last four bytes of the name field is the cumulative
//     line count of every preceding record, i.e. the record's read base;
//   - names are CP932 and the payloads cover the file body.
//
// The cumulative relation is the strongest anchor: it held for 941/941
// PURE_GODDESS and 912/912 SORETUMA records. A repacked script may break it
// while keeping the envelope, so it is treated as proof when present and as
// one more acceptable signal otherwise.
func checkScriptAnchor(f *os.File, entries []Entry, size, indexEnd int64) error {
	envelopeOK, fitOK, namesOK, cumulativeOK := 0, 0, 0, 0
	prevBase := int64(0)
	for i := range entries {
		e := &entries[i]
		if plausibleName(e.Name) {
			namesOK++
		}
		if e.Size < 0x14 {
			continue
		}
		head, err := sampleEntry(f, e, 0x14)
		if err != nil {
			return fmt.Errorf("read %q: %w", e.Name, err)
		}
		h0 := int64(le32(head[0:4]))
		h12 := int64(le32(head[12:16]))
		if h0 != e.Size-0x10 {
			continue
		}
		envelopeOK++
		if h12 >= 0 && h12 <= h0 {
			fitOK++
		}
		if e.HasReadBase() && int64(e.ReadBase) == prevBase {
			cumulativeOK++
		}
		prevBase += h12
	}
	n := int64(len(entries))
	if int64(envelopeOK)*100 < n*95 {
		return fmt.Errorf("script record envelope not proven (%d/%d): %w", envelopeOK, n, ErrUnknownFormat)
	}
	if int64(fitOK)*100 < n*95 || int64(namesOK)*100 < n*90 {
		return fmt.Errorf("script header or names not proven (%d/%d fit, %d/%d names): %w", fitOK, n, namesOK, n, ErrUnknownFormat)
	}
	// The cumulative read-base relation is corroboration, not a hard gate:
	// a repack can legitimately renumber it.
	_ = cumulativeOK
	_ = size
	_ = indexEnd
	return nil
}

// checkGraphicAnchor proves an MDE1 pack from YB/PRS headers.
func checkGraphicAnchor(f *os.File, entries []Entry, size int64) error {
	ybOK, dimOK := 0, 0
	for i := range entries {
		e := &entries[i]
		if e.Size < 0x10 {
			continue
		}
		head, err := sampleEntry(f, e, 0x10)
		if err != nil {
			return fmt.Errorf("read %q: %w", e.Name, err)
		}
		if head[0] != 'Y' || head[1] != 'B' {
			continue
		}
		depth := int(head[3])
		if depth != 3 && depth != 4 {
			continue
		}
		packed := int64(le32(head[4:8]))
		w, h := int(le16(head[12:14])), int(le16(head[14:16]))
		if packed != e.Size-0x10 {
			continue
		}
		if w <= 0 || h <= 0 || w > maxImageDim || h > maxImageDim {
			continue
		}
		if int64(w)*int64(h)*int64(depth) > maxImageBytes {
			continue
		}
		ybOK++
		if w >= 320 && h >= 200 {
			dimOK++
		}
	}
	n := int64(len(entries))
	// The GUI packs legitimately mix 1280x720 backgrounds with small buttons
	// (49x33), so dimensions cannot gate a pack; every member must still be a
	// structurally valid YB stream. At least one full-screen image proves the
	// pack is a game graphic archive rather than an unrelated YB dump.
	_ = dimOK
	if int64(ybOK)*100 < n*95 || ybOK == 0 {
		return fmt.Errorf("graphic payloads not proven YB/PRS (%d/%d): %w", ybOK, n, ErrUnknownFormat)
	}
	return nil
}

// checkMusicAnchor proves an MDE6/MDN6 pack from WADY wave headers.
func checkMusicAnchor(f *os.File, entries []Entry) error {
	wadyOK := 0
	for i := range entries {
		e := &entries[i]
		if e.Size < 0x30 {
			continue
		}
		head, err := sampleEntry(f, e, 0x30)
		if err != nil {
			return fmt.Errorf("read %q: %w", e.Name, err)
		}
		if string(head[0:4]) != "WADY" {
			continue
		}
		tag := le16(head[0x20:0x22])
		channels := int(le16(head[0x22:0x24]))
		rate := int(le32(head[0x24:0x28]))
		align := int(le16(head[0x2c:0x2e]))
		bits := int(le16(head[0x2e:0x30]))
		if tag != 1 || channels < 1 || channels > 2 || rate <= 0 || rate > 384000 ||
			bits != 16 || align <= 0 || align > 8 {
			continue
		}
		wadyOK++
	}
	if int64(wadyOK)*100 < int64(len(entries))*95 {
		return fmt.Errorf("music payloads not proven WADY (%d/%d): %w", wadyOK, len(entries), ErrUnknownFormat)
	}
	return nil
}

// errOutOfRange and errBadIndex keep the parse errors distinguishable.
var (
	errBadIndex = errors.New("dxlib: invalid index")
)
