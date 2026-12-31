package persist

import (
	"encoding/binary"
	"fmt"
	"image"
	"path/filepath"

	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// This file holds the write side of the native formats. Import stays read-only;
// export always targets a caller-supplied compatibility directory, so the
// original installation's save0.dat, save/saveNN.dat and kaiso.dat are never
// opened for writing here.

// ErrNativeWrite marks a value the original reader could not accept either.
var ErrNativeWrite = fmt.Errorf("marble: native save is not encodable")

// rawCRC32 is the original's checksum, not the standard CRC-32: it starts from
// 1234, consumes each byte with the reflected polynomial, and leaves both the
// initial and final complements out. L0043E3A4 (EXECUTIVE), L0043D558
// (BIKYAKU) and L0043C97C (ELF_TWIN_P) all run this exact loop, then
// fwrite(&crc, 4, 1). Verified byte-for-byte against the three shipped samples.
func rawCRC32(seed uint32, data []byte) uint32 {
	crc := seed
	for _, b := range data {
		crc ^= uint32(b)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xEDB88320
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// EncodeNativeProgress serialises the 128 flags + 512 viewed + 256 events +
// 10240 read-mark banks followed by the raw CRC. It is byte-identical to the
// three shipped 11140-byte samples: the wide layout is the only one the real
// files attest, so a narrower build is not invented here.
func EncodeNativeProgress(p NativeProgress) []byte {
	data := make([]byte, nativeWideSize)
	copy(data[0:128], p.Flags[:])
	copy(data[128:640], p.Viewed[:])
	copy(data[640:896], p.Events[:])
	copy(data[896:11136], p.Read[:])
	binary.LittleEndian.PutUint32(data[11136:], rawCRC32(1234, data[:11136]))
	return data
}

// WriteNativeProgress writes save0.dat under dir. dir must be a separate
// compatibility directory prepared by the caller; this package never writes
// the game's own save root.
func WriteNativeProgress(dir string, p NativeProgress) error {
	if !core.EnsureDir(dir) {
		return fmt.Errorf("marble: cannot create %s", dir)
	}
	return core.AtomicWrite(slotJoin(dir, "save0.dat"), EncodeNativeProgress(p))
}

// EncodeKaiso reproduces the two consecutive fwrite calls: ten 50-word int32
// groups (2000 bytes) then ten 64-byte captions (640 bytes). The original
// writes no checksum trailer.
func EncodeKaiso(k NativeKaiso) []byte {
	data := make([]byte, kaisoSize)
	at := 0
	for group := range kaisoGroups {
		for word := range kaisoGroupWords {
			binary.LittleEndian.PutUint32(data[at:], uint32(k.Words[group][word]))
			at += 4
		}
	}
	for group := range kaisoGroups {
		copy(data[at:], k.Labels[group][:])
		at += kaisoLabelBytes
	}
	return data
}

// WriteKaiso writes kaiso.dat under a compatibility directory with the
// original name and layout.
func WriteKaiso(dir string, k NativeKaiso) error {
	if !core.EnsureDir(dir) {
		return fmt.Errorf("marble: cannot create %s", dir)
	}
	return core.AtomicWrite(slotJoin(dir, "kaiso.dat"), EncodeKaiso(k))
}

func slotJoin(dir, name string) string {
	return filepath.Join(dir, name)
}

// NativeField is one region of a saveNN.dat slot. Offsets and sizes follow the
// original writer's fwrite sequence (L00436DC0 in EXECUTIVE, L00437D34 in
// ELF_TWIN_P, L0043647C in BIKYAKU). The arithmetic is identical across the
// three titles and ends at 163138, after which the writer emits 480 bytes ×
// 120 rows: the 160×120 BGR thumbnail trailer. The per-bank sizes (100000,
// 14000, 12800, 6400, 2048, 1250, 11140 …) all appear as immediates in the
// shipped exe.dat files, but the summed file sizes 163138, 145098 and 220738 do
// not: they are computed, not stored. This is why the writer sum is the ground
// truth for the layout and why the preview seek of 87498 is treated as a legacy
// path rather than the current size.
type NativeField struct {
	Name   string
	Offset int
	Size   int
}

// SlotPayloadSize is the byte count before the thumbnail trailer and
// SlotFileSize includes it. Both describe the writer sequence at 163138 and are
// aliases of the reader's extended constant. Legacy slot files (144978 and
// 145098 bytes) put the same 160×120 BGR thumbnail at a smaller trailer offset.
// PatchNativeSlot accepts every layout, so these constants describe the primary
// writer rather than gating the patcher.
const (
	SlotPayloadSize = extendedSlotSize - slotThumbBytes // 163138
	SlotFileSize    = extendedSlotSize                  // 220738
	// slotSharedEnd is where the three shipped layouts stop interpreting the
	// same fields: title, flags, engine block, values, system, read marks, tree,
	// cursor and the asset/name/summary banks all end here. Everything after it
	// differs per layout and is copied verbatim from the template.
	slotSharedEnd = 39538
)

// nativeSlotFields returns the ordered slot map. Only the fields that
// parseNativeSlot interprets are named after their reader meaning; the large
// banks without a verified reader keep their writer offsets and must be
// preserved verbatim from an original template. The map is contiguous and ends
// exactly at SlotPayloadSize; a test asserts that, so an offset edit cannot
// leave a silent hole.
func nativeSlotFields() []NativeField {
	return []NativeField{
		{"title", 0, 128},         // preview reads 96..128
		{"flags", 128, 128},       // 1024 release bits
		{"engine1024", 256, 1024}, // +26824, opaque here
		{"values", 1280, 4000},    // 1000 int32
		{"system", 5280, 800},     // 200 int32
		{"read", 6080, 10240},     // 81920 read bits
		{"tree", 16320, 1250},     // 10000 tree bits
		{"cursor", 17570, 256},    // depth + 9 offsets + cursor@word 26
		{"history", 17826, 14000}, // +5562492, opaque here
		{"bank2048", 31826, 2048}, // +5577216, opaque here
		{"stack", 33874, 1024},    // 9×30 names, then cursor/background/actor/voice
		{"names", 34898, 640},     // 20×32
		{"summary", 35538, 2000},  // 20×100
		{"bank2000", 37538, 2000}, // +29849, opaque here
		{"bank100000", 39538, 100000},
		{"bank50a", 139538, 200},
		{"bank50b", 139738, 2000},
		{"bank50c", 141738, 2000},
		{"bank50d", 143738, 6400},
		{"bank50e", 150138, 12800},
		{"bank50f", 162938, 200},
	}
}

// PatchNativeSlot overlays the fields this package can map onto a template
// copied from an original slot. Every byte outside the written regions, and
// every bank this package does not interpret, is copied unchanged.
//
// The template may use any shipped slot layout: the shared fields end at
// slotSharedEnd in all three, and the thumbnail is always the trailing 57600
// bytes. A template whose size is not one of the reader's accepted layouts is
// refused rather than padded, because the unread banks carry scene state.
func PatchNativeSlot(template []byte, slot NativeSlot, thumb *image.RGBA) ([]byte, error) {
	size := len(template)
	if !nativeSlotSize(int64(size)) {
		return nil, fmt.Errorf("%w: template size %d is not a shipped slot layout", ErrNativeWrite, size)
	}
	out := make([]byte, size)
	copy(out, template)
	slotAsset := slotAssetOffset

	// Title: the preview routine seeks to 96 and reads 32 bytes, so only that
	// span is meaningful; the rest of the 128-byte record stays as written.
	if err := putCP932(out[96:128], slot.Title); err != nil {
		return nil, fmt.Errorf("%w: title: %w", ErrNativeWrite, err)
	}

	// Flags are a 1024-bit bank stored as 128 bytes.
	copy(out[128:256], slot.Flags[:])

	// Values and system registers are int32 words.
	for i, v := range slot.Values {
		binary.LittleEndian.PutUint32(out[1280+4*i:], uint32(v))
	}
	for i, v := range slot.System {
		binary.LittleEndian.PutUint32(out[5280+4*i:], uint32(v))
	}

	// Tree is a 10000-bit bank; the read-mark bank follows it directly.
	copy(out[16320:17570], slot.Tree[:])
	copy(out[6080:16320], slot.Read[:])

	// Cursor words: word 0 is the call depth, words 1..depth are return
	// offsets, word 25 is the command-start cursor, word 26 is the read
	// position, and word 29 carries the runtime message-layout mode. Names live
	// in the asset bank: stack names at 30*i, current file at 300, background at
	// 330, actor spec at 360 (60 bytes) and voice at 480.
	stack := min(len(slot.Stack), 9)
	binary.LittleEndian.PutUint32(out[slotVMOffset:], uint32(stack))
	for i := range stack {
		binary.LittleEndian.PutUint32(out[slotVMOffset+4*(i+1):], uint32(slot.Stack[i].Offset))
		if err := putCP932(out[slotAsset+30*i:slotAsset+30*(i+1)], slot.Stack[i].File); err != nil {
			return nil, fmt.Errorf("%w: return cursor %d: %w", ErrNativeWrite, i, err)
		}
	}
	binary.LittleEndian.PutUint32(out[slotVMOffset+4*25:], uint32(slot.Cursor.Offset))
	binary.LittleEndian.PutUint32(out[slotVMOffset+4*26:], uint32(slot.Cursor.Offset))
	binary.LittleEndian.PutUint32(out[slotVMOffset+4*29:], uint32(slot.TextMode))
	for _, f := range []struct {
		at    int
		width int
		text  string
	}{
		{300, 30, slot.Cursor.File},
		{330, 30, slot.Background},
		{360, 60, slot.ActorSpec},
		{480, 30, slot.Voice},
	} {
		if err := putCP932(out[slotAsset+f.at:slotAsset+f.at+f.width], f.text); err != nil {
			return nil, fmt.Errorf("%w: field %d: %w", ErrNativeWrite, f.at, err)
		}
	}

	// The asset bank's names and summary lines follow the cursor block.
	for i, name := range slot.Names {
		if i >= 20 {
			break
		}
		if err := putCP932(out[34898+32*i:34898+32*(i+1)], name); err != nil {
			return nil, fmt.Errorf("%w: name %d: %w", ErrNativeWrite, i, err)
		}
	}
	lines := splitSummary(slot.Summary)
	for i := 0; i < len(lines) && i < 20; i++ {
		if err := putCP932(out[35538+100*i:35538+100*(i+1)], lines[i]); err != nil {
			return nil, fmt.Errorf("%w: summary %d: %w", ErrNativeWrite, i, err)
		}
	}

	// The shared region ends at slotSharedEnd in every shipped layout, and the
	// thumbnail is always the trailing 57600 bytes, so the trailer offset is
	// derived from the template size instead of a single constant.
	copyThumb(out[size-slotThumbBytes:], thumb)
	return out, nil
}

// EncodeNativeSlot builds a slot from zero-filled banks. The large banks this
// package does not interpret cannot be reconstructed from portable state, so
// this shape is only correct when the caller accepts a record the original
// resolves back to a scenario start. Prefer PatchNativeSlot whenever an
// original file exists to copy.
func EncodeNativeSlot(slot NativeSlot, thumb *image.RGBA) ([]byte, error) {
	if slot.Cursor.File == "" {
		return nil, fmt.Errorf("%w: empty cursor", ErrNativeWrite)
	}
	return PatchNativeSlot(make([]byte, SlotFileSize), slot, thumb)
}

func splitSummary(summary string) []string {
	lines := make([]string, 0, 20)
	start := 0
	for i := 0; i <= len(summary); i++ {
		if i == len(summary) || summary[i] == '\n' {
			lines = append(lines, summary[start:i])
			start = i + 1
		}
	}
	return lines
}

// putCP932 encodes a field the original reads as CP932 into a NUL-terminated
// fixed-width slot. The caller's destination is cleared first so a shorter value
// cannot inherit template text or lose its terminator, and truncation backs off
// to a character boundary: CP932 has two-byte sequences, and cutting one in half
// makes the original decode the tail as a different glyph.
func putCP932(dst []byte, text string) error {
	encoded, err := textcodec.EncodeCP932(text)
	if err != nil {
		return err
	}
	clear(dst)
	if len(encoded) > len(dst)-1 {
		encoded = truncateCP932(encoded, len(dst)-1)
	}
	copy(dst, encoded)
	return nil
}

// truncateCP932 keeps the longest valid character prefix within `limit`.
// A CP932 trail byte can itself fall in the lead range (0x81..0x9F, 0xE0..0xFC),
// so the cutoff cannot be judged from the last byte alone: the scan walks from
// the start, pairing each lead with its trail, and stops before a pair that
// would not fit.
func truncateCP932(encoded []byte, limit int) []byte {
	end := 0
	for i := 0; i < len(encoded) && i < limit; {
		// A lead byte opens a two-byte pair. 0x81..0x9F and 0xE0..0xFC are
		// lead ranges; 0xA1..0xDF are single-byte half-width katakana and must
		// not swallow the following character.
		if b := encoded[i]; b >= 0x81 && b <= 0x9F || b >= 0xE0 && b <= 0xFC {
			if i+1 >= limit {
				break
			}
			i += 2
		} else {
			i++
		}
		end = i
	}
	return encoded[:end]
}

func copyThumb(dst []byte, thumb *image.RGBA) {
	if len(dst) != slotThumbBytes || thumb == nil || !thumb.Bounds().Size().Eq(image.Pt(160, 120)) {
		return
	}
	for y := range 120 {
		for x := range 160 {
			i := thumb.PixOffset(x, y)
			d := (y*160 + x) * 3
			dst[d] = thumb.Pix[i+2] // B
			dst[d+1] = thumb.Pix[i+1]
			dst[d+2] = thumb.Pix[i]
		}
	}
}
