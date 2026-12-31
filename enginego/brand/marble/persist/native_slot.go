package persist

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/core/textcodec"
)

const (
	slotVMOffset    = 17570
	slotAssetOffset = 33874
	// Three shipped slot layouts. The shared field prefix is identical; only
	// the trailer thumbnail position differs. The pseudo-C preview code seeks
	// to the thumbnail before reading 480×120 BGR rows:
	// 87378 (MOFUKUDUMA), 87498 (FUURINKANZAN/SOULEATER) and 163138 (later
	// build). Thumbnail bytes are always the trailer.
	legacySlotSize   = 144978 // 87378 + 57600
	wideSlotSize     = 145098 // 87498 + 57600
	extendedSlotSize = 220738 // 163138 + 57600
	slotThumbBytes   = 160 * 120 * 3
)

func nativeSlotSize(size int64) bool {
	return size == legacySlotSize || size == wideSlotSize || size == extendedSlotSize
}

var ErrNativeSlot = errors.New("marble: unsupported native slot layout")

type NativeCursor struct {
	File   string
	Offset int
}

// NativeSlot is a checked projection of the original little-endian save file.
// Disk paths, raw DIB padding and executable pointers never enter the runtime.
// Offsets are narrowed further against the current game's decrypted scripts.
type NativeSlot struct {
	Cursor                       NativeCursor
	Stack                        []NativeCursor
	Title, Summary               string
	SavedAt                      time.Time
	Thumb                        *image.RGBA
	Background, ActorSpec, Voice string
	Flags                        [128]byte
	Tree                         [1250]byte
	// Read holds the 81920-bit message read-mark bank the slot writer emits
	// right after the tree bank (fwrite count 10240 at +6080). It mirrors the
	// session-wide bank in save0.dat but stores the state at save time.
	Read   [nativeReadBytes]byte
	Values [1000]int32
	System [200]int32
	Names  [32]string
	// TextMode is the slot's runtime message layout word. The writer stores the
	// engine's 13184 field in cursor word 25 (the command-start cursor) and the
	// read-position cursor in word 26; both are recomputed from the session.
	TextMode int
}

func nativeString(b []byte) string {
	if n := bytes.IndexByte(b, 0); n >= 0 {
		b = b[:n]
	}
	return strings.TrimSpace(textcodec.DecodeCP932(b))
}

// nativeSlotPath resolves save/saveNN.dat exactly once. Some Windows copies use
// an upper-case directory or extension, so the actual spelling is preserved and
// reported back. A missing slot reports os.ErrNotExist; a directory that
// cannot be listed reports its own error. This is the only place that guesses
// the original file's path.
func nativeSlotPath(dir string, slot uint32) (path string, err error) {
	if slot == 0 || slot > 99 {
		return "", os.ErrNotExist
	}
	roots, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, folder := range roots {
		if !folder.IsDir() || !strings.EqualFold(folder.Name(), "save") {
			continue
		}
		parent := filepath.Join(dir, folder.Name())
		entries, err := os.ReadDir(parent)
		if err != nil {
			return "", err
		}
		name := fmt.Sprintf("save%02d.dat", slot)
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !strings.EqualFold(entry.Name(), name) {
				continue
			}
			return filepath.Join(parent, entry.Name()), nil
		}
	}
	return "", os.ErrNotExist
}

// ReadNativeSlot opens only save/saveNN.dat under the game directory.
// Borrowed saves are never modified by the portable store.
func ReadNativeSlot(dir string, slot uint32) (NativeSlot, error) {
	path, err := nativeSlotPath(dir, slot)
	if err != nil {
		return NativeSlot{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return NativeSlot{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return NativeSlot{}, err
	}
	if !info.Mode().IsRegular() || !nativeSlotSize(info.Size()) {
		return NativeSlot{}, ErrNativeSlot
	}
	data := make([]byte, info.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return NativeSlot{}, err
	}
	rec, err := parseNativeSlot(data)
	rec.SavedAt = info.ModTime()
	return rec, err
}

// ReadNativeSlotTemplate reads an original slot whose bytes are returned
// verbatim for lossless export. Any shipped slot layout is accepted, because
// PatchNativeSlot derives the thumbnail trailer from the template size. A size
// outside the reader's layouts is ErrNativeSlot, so an export can fall back to
// an explicit zero-filled record instead of silently truncating history.
func ReadNativeSlotTemplate(dir string, slot uint32) ([]byte, string, error) {
	path, err := nativeSlotPath(dir, slot)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	if !nativeSlotSize(int64(len(data))) {
		return nil, "", ErrNativeSlot
	}
	return data, path, nil
}

func parseNativeSlot(data []byte) (NativeSlot, error) {
	var out NativeSlot
	if !nativeSlotSize(int64(len(data))) {
		return out, ErrNativeSlot
	}
	// The shared prefix is in the fwrite sequence (e.g. MOFUKUDUMA 24990
	// and FUURINKANZAN 31783). The later build expands the history records
	// after the string bank. Its normal slot's thumbnail is still the trailer.
	u32 := binary.LittleEndian.Uint32
	word := func(i int) int { return int(int32(u32(data[slotVMOffset+i*4:]))) }
	field := func(start, width int) string {
		return nativeString(data[slotAssetOffset+start : slotAssetOffset+start+width])
	}
	validCursor := func(c NativeCursor) bool {
		return c.File != "" && !strings.ContainsAny(c.File, "/\\:\x00") && c.Offset >= 0 && c.Offset <= 16<<20
	}
	out.Cursor = NativeCursor{field(300, 30), word(26)}
	depth := word(0)
	if depth < 0 || depth > 9 || !validCursor(out.Cursor) {
		return out, fmt.Errorf("%w: bad script cursor or stack", ErrNativeSlot)
	}
	for i := 0; i < depth; i++ {
		c := NativeCursor{field(i*30, 30), word(i + 1)}
		if !validCursor(c) {
			return out, fmt.Errorf("%w: invalid return cursor %d", ErrNativeSlot, i)
		}
		out.Stack = append(out.Stack, c)
	}
	out.Title = nativeString(data[96:128])
	out.Background, out.ActorSpec, out.Voice = field(330, 30), field(360, 60), field(480, 30)
	copy(out.Flags[:], data[128:256])
	copy(out.Tree[:], data[16320:17570])
	copy(out.Read[:], data[6080:16320])
	// Word 29 carries the engine's message-layout field (13184 in the slot
	// writer's copy of the session). It is only meaningful within the small
	// range the original swaps between.
	if mode := word(29); mode >= -1 && mode <= 8 {
		out.TextMode = mode
	}
	for i := range out.Values {
		out.Values[i] = int32(u32(data[1280+4*i:]))
	}
	for i := range out.System {
		out.System[i] = int32(u32(data[5280+4*i:]))
	}
	for i := range 20 {
		out.Names[i] = nativeString(data[34898+32*i : 34898+32*(i+1)])
	}
	var summary []string
	for i := range 20 {
		if line := nativeString(data[35538+i*100 : 35538+(i+1)*100]); line != "" {
			summary = append(summary, line)
		}
	}
	out.Summary = strings.Join(summary, "\n")
	out.Thumb = image.NewRGBA(image.Rect(0, 0, 160, 120))
	bgr := data[len(data)-slotThumbBytes:]
	for i := 0; i < 160*120; i++ {
		out.Thumb.Pix[i*4], out.Thumb.Pix[i*4+1], out.Thumb.Pix[i*4+2], out.Thumb.Pix[i*4+3] = bgr[i*3+2], bgr[i*3+1], bgr[i*3], 255
	}
	return out, nil
}
