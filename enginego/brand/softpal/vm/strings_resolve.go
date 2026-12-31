package vm

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"

	"kizuna/enginego/brand/softpal/format"
)

// textFieldSeparator joins the per-language fields of an FHD text record.
const textFieldSeparator = "\u203B" // ※

// dynamicStringBase tags handles into StringSystem. Values carrying the
// 0x10000000 bit are not Text.dat offsets.
const dynamicStringBase uint32 = 0x1000_0000

// dynamicStringIndex decodes a dynamic-string handle.
func dynamicStringIndex(value int32) (int, bool) {
	raw := uint32(value)
	if raw&dynamicStringBase == 0 {
		return 0, false
	}
	return int(raw & 0x0FFF_FFFF), true
}

// FileDatLayout is the slot layout of File.dat. The header stores the slot
// count, which fixes the stride; FHD tables widen names to UTF-16LE (0x40).
type FileDatLayout struct {
	Base   int
	Stride int
	UTF16  bool
}

// DefaultFileDatLayout is the original 0x20-byte slot layout.
func DefaultFileDatLayout() FileDatLayout {
	return FileDatLayout{Base: 0x10, Stride: 0x20}
}

// DetectFileDatLayout probes the $FILE_LIST__ header. A table that does not
// divide evenly keeps the historical fixed layout so an original install
// behaves exactly as before.
func DetectFileDatLayout(bytes []byte) FileDatLayout {
	fallback := DefaultFileDatLayout()
	if len(bytes) < 0x10 || string(bytes[:12]) != "$FILE_LIST__" {
		return fallback
	}
	count := int(binary.LittleEndian.Uint32(bytes[0x0C:]))
	payload := len(bytes) - 0x10
	if count == 0 || payload%count != 0 {
		return fallback
	}
	stride := payload / count
	if stride == 0 {
		return fallback
	}
	return FileDatLayout{Base: 0x10, Stride: stride, UTF16: slotsAreUTF16(bytes, stride)}
}

// slotsAreUTF16 votes over the first slots: a UTF-16LE name puts a NUL on the
// second byte, which a single-byte name only does for a one-character name.
func slotsAreUTF16(bytes []byte, stride int) bool {
	const probeSlots = 64
	utf16Votes, singleVotes := 0, 0
	for offset := 0x10; offset+stride <= len(bytes) && utf16Votes+singleVotes < probeSlots; offset += stride {
		first, second := bytes[offset], bytes[offset+1]
		if first == 0 {
			continue // empty slot: no evidence
		}
		if second == 0 {
			utf16Votes++
		} else {
			singleVotes++
		}
	}
	return utf16Votes > singleVotes
}

// readCString reads a NUL-terminated string in the archive NLS.
func readCString(bytes []byte, offset int, nls format.Nls) (string, bool) {
	if offset < 0 || offset >= len(bytes) {
		return "", false
	}
	end := offset
	for end < len(bytes) && bytes[end] != 0 {
		end++
	}
	if end == offset {
		return "", true
	}
	text, err := nls.Decode(bytes[offset:end])
	if err != nil {
		return "", false
	}
	return text, true
}

// readUTF16CString reads a NUL-terminated UTF-16LE string.
func readUTF16CString(bytes []byte, offset int) (string, bool) {
	if offset < 0 || offset >= len(bytes) {
		return "", false
	}
	units := make([]uint16, 0, 64)
	for pos := offset; pos+2 <= len(bytes); pos += 2 {
		unit := binary.LittleEndian.Uint16(bytes[pos:])
		if unit == 0 {
			break
		}
		units = append(units, unit)
	}
	return string(utf16.Decode(units)), true
}

// selectTextField picks the configured language field of a multilingual
// record. Single-language records contain no separator and pass through.
func selectTextField(text string, lang int, multilingual bool) string {
	if !multilingual || !strings.Contains(text, textFieldSeparator) {
		return text
	}
	fields := strings.Split(text, textFieldSeparator)
	if lang >= 0 && lang < len(fields) {
		return fields[lang]
	}
	return text
}

// readTextRecordString reads a Text.dat record: a 4-byte header then the
// string (NLS or UTF-16LE for FHD pools).
func readTextRecordString(bytes []byte, offset int, nls format.Nls, multilingual bool) (string, bool) {
	start := offset + 4
	if multilingual {
		return readUTF16CString(bytes, start)
	}
	return readCString(bytes, start, nls)
}

// isPlausibleResourceName filters table noise that would otherwise be turned
// into a bogus file path by asset probes.
func isPlausibleResourceName(value string) bool {
	if value == "" || strings.HasPrefix(value, "$") || strings.Contains(value, "*") || strings.Contains(value, "__3I") {
		return false
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') {
			continue
		}
		switch b {
		case '_', '-', '#', '.':
		default:
			return false
		}
	}
	return true
}

// resolveScriptString resolves a script value that may be a dynamic string, a
// Text.dat id or a File.dat id, in that order (the native lookup order).
func (m *Machine) resolveScriptString(value int32, a *Assets) (string, bool) {
	if value == 0x0FFF_FFFF {
		return "", true
	}
	if index, ok := dynamicStringIndex(value); ok {
		return m.Strings.Get(index), true
	}
	offset := int(value)
	if text, ok := readTextRecordString(a.TextDat, offset, a.NLS, a.TextDatMultilingual); ok {
		return selectTextField(text, m.TextLang, a.TextDatMultilingual), true
	}
	if text, ok := readCString(a.TextDat, offset, a.NLS); ok {
		return text, true
	}
	return readCString(a.FileDat, offset, a.NLS)
}

// resolveResourceString resolves an asset name argument: dynamic string,
// then File.dat slot table, then loose File.dat string.
func (m *Machine) resolveResourceString(value int32, a *Assets) (string, bool) {
	if value == 0x0FFF_FFFF {
		return "", true
	}
	if index, ok := dynamicStringIndex(value); ok {
		return m.Strings.Get(index), true
	}
	if text, ok := readFileSlotString(a.FileDat, value, a.NLS, a.FileLayout); ok {
		return text, true
	}
	return readCString(a.FileDat, int(value), a.NLS)
}

// readFileSlotString reads File.dat slot `value`, filtered to plausible names.
func readFileSlotString(bytes []byte, value int32, nls format.Nls, layout FileDatLayout) (string, bool) {
	if value < 0 {
		return "", false
	}
	offset := layout.Base + int(value)*layout.Stride
	var text string
	var ok bool
	if layout.UTF16 {
		text, ok = readUTF16CString(bytes, offset)
	} else {
		text, ok = readCString(bytes, offset, nls)
	}
	if !ok || !isPlausibleResourceName(text) {
		return "", false
	}
	return text, true
}
