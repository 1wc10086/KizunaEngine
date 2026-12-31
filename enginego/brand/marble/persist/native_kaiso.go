package persist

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

const (
	// kaiso.dat is written by the original executable as two consecutive
	// fwrite calls: ten groups of fifty little-endian int32 words (500 × 4 =
	// 2000 bytes), then ten 64-byte group captions (640 bytes). No checksum
	// follows, so the file is exactly 2640 bytes.
	kaisoGroups     = 10
	kaisoGroupWords = 50
	kaisoLabelBytes = 64
	kaisoSize       = kaisoGroups*kaisoGroupWords*4 + kaisoGroups*kaisoLabelBytes // 2640
)

var ErrNativeKaiso = errors.New("marble: unsupported native kaiso layout")

// NativeKaiso is a read-only projection of the original recollection bank.
// The word bank is a native playlist, not a cursor table: the shipped
// executable copies one 50-word group into its replay queue, treats each
// nonzero word as a zero-based row of the SYS_FLASHBAK catalogue, and
// resolves that row to a `k_<name>` entry (the catalogue name is prefixed with
// "k_" in a 100-byte wrapper). The words are therefore catalogue positions.
// A zero terminates the group; entries must be skipped, never reinterpreted
// as a script byte offset.
type NativeKaiso struct {
	Words  [kaisoGroups][kaisoGroupWords]int32
	Labels [kaisoGroups][kaisoLabelBytes]byte
}

// ReadKaiso opens kaiso.dat under dir. It never writes or repairs the file;
// a missing or differently sized file is reported and ignored by callers.
func ReadKaiso(dir string) (NativeKaiso, error) {
	var out NativeKaiso
	files, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	var path string
	for _, d := range files {
		if !d.IsDir() && strings.EqualFold(d.Name(), "kaiso.dat") {
			path = filepath.Join(dir, d.Name())
			break
		}
	}
	if path == "" {
		return out, os.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() || info.Size() != kaisoSize {
		return out, ErrNativeKaiso
	}
	data := make([]byte, kaisoSize)
	if _, err := io.ReadFull(f, data); err != nil {
		return out, err
	}
	return parseKaiso(data)
}

func parseKaiso(data []byte) (NativeKaiso, error) {
	var out NativeKaiso
	if len(data) != kaisoSize {
		return out, ErrNativeKaiso
	}
	at := 0
	for group := range kaisoGroups {
		for word := range kaisoGroupWords {
			out.Words[group][word] = int32(binary.LittleEndian.Uint32(data[at:]))
			at += 4
		}
	}
	for group := range kaisoGroups {
		copy(out.Labels[group][:], data[at:at+kaisoLabelBytes])
		at += kaisoLabelBytes
	}
	// Bounds are structural: anything outside the fixed arrays means a bad
	// length, not a recoverable record.
	if at != len(data) {
		return out, fmt.Errorf("%w: trailing bytes", ErrNativeKaiso)
	}
	return out, nil
}

// GroupCaption returns the CP932 caption bytes with any trailing padding
// removed. It is intentionally not decoded: callers that display it use the
// session text decoder and the same CP932 policy as scenario names.
func (k NativeKaiso) GroupCaption(group int) []byte {
	if group < 0 || group >= kaisoGroups {
		return nil
	}
	b := k.Labels[group][:]
	if n := bytes.IndexByte(b, 0); n >= 0 {
		b = b[:n]
	}
	return b
}
