package session

import (
	"encoding/binary"
	"io"
	"os"
	"strings"
)

type referenceSlotPreview struct {
	title string
	pixelsAt int64
	width, height int
}

// A standalone SENARSAV contains its title and preview after the VM banks.
// Scan only the bounded prefix and skip the large vectors and history records.
// Opening a save menu should never decode sprites, audio state or actions.
func readReferenceSlotPreview(file *os.File) (referenceSlotPreview, bool) {
	var preview referenceSlotPreview
	offset, ok := referenceSlotOffset(file)
	if !ok {
		return preview, false
	}
	info, err := file.Stat()
	if err != nil || offset > info.Size()-12 {
		return preview, false
	}
	reader := io.NewSectionReader(file, offset, info.Size()-offset)
	var failed bool
	word := func() uint32 {
		var field [4]byte
		if failed {
			return 0
		}
		if _, err := io.ReadFull(reader, field[:]); err != nil {
			failed = true
			return 0
		}
		return binary.LittleEndian.Uint32(field[:])
	}
	skip := func(size int64) {
		if failed {
			return
		}
		pos, err := reader.Seek(size, io.SeekCurrent)
		failed = err != nil || pos > reader.Size() || size < 0
	}
	skipVector := func(elementSize int64, limit uint32) {
		count := word()
		if count > limit {
			failed = true
		}
		skip(int64(count)*elementSize)
	}
	skip(8)
	version := word()
	if version == 1 {
		return preview, !failed
	}
	skip(4) // PC
	for range 5 {
		skipVector(4, 65536)
	}
	skipVector(36, 10000) // History records
	skip(25 + 4) // Text arguments, base/mode, visibility, argument base
	for range 3 {
		skipVector(4, 65536)
	}
	skip(42) // Initialized, eight init arguments, two colors, wait mark
	titleLen := word()
	if failed || titleLen > 256 {
		return preview, false
	}
	title := make([]byte, int(titleLen))
	if _, err := io.ReadFull(reader, title); err != nil {
		return preview, false
	}
	preview.title = strings.ToValidUTF8(string(title), "\uFFFD")
	w, h, n := word(), word(), word()
	if failed {
		return preview, false
	}
	if n == 0 {
		return preview, true
	}
	if w == 0 || h == 0 || w > thumbnailLimit || h > thumbnailLimit || uint64(w)*uint64(h)*4 != uint64(n) {
		return preview, false
	}
	pos, err := reader.Seek(0, io.SeekCurrent)
	if err != nil || int64(n) > reader.Size()-pos {
		return preview, false
	}
	preview.pixelsAt, preview.width, preview.height = offset+pos, int(w), int(h)
	return preview, true
}
