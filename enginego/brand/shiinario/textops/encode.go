package textops

import (
	"encoding/base64"
	"unicode/utf8"

	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/core/textcodec"
)

// zenkakuBase64 is the 0x485504 table from ScnVm.Text.cpp: 256 half-width to
// full-width Shift-JIS mappings followed by the 256 katakana mappings (1024
// bytes). The bytes are decoded once; a corrupt table falls back to leaving
// text alone.
const zenkakuBase64 = "QIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBSYFogZSB" +
	"kIGTgZWBZoFpgWqBloF7gUOBfIFEgV6BT4JQglGCUoJTglSCVYJWgleCWIJGgUeBg4GBgYSBSIGXgWCCYYJigmOCZIJlgmaC" +
	"Z4JogmmCaoJrgmyCbYJugm+CcIJxgnKCc4J0gnWCdoJ3gniCeYJtgY+BboFPgVGBZYGBgoKCg4KEgoWChoKHgoiCiYKKgouC" +
	"jIKNgo6Cj4KQgpGCkoKTgpSClYKWgpeCmIKZgpqCb4FigXCBYIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCB" +
	"QIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUKBdYF2gUGBRYHwgp+CoYKjgqWCp4LhguOC5YLBgluBoIKigqSC" +
	"poKogqmCq4Ktgq+CsYKzgrWCt4K5gruCvYK/gsKCxILGgsiCyYLKgsuCzILNgtCC04LWgtmC3ILdgt6C34LgguKC5ILmgueC" +
	"6ILpguqC64LtgvGCSoFLgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCB" +
	"QIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCB" +
	"QIFJgWiBlIGQgZOBlYFmgWmBaoGWgXuBQ4F8gUSBXoFPglCCUYJSglOCVIJVglaCV4JYgkaBR4GDgYGBhIFIgZeBYIJhgmKC" +
	"Y4JkgmWCZoJngmiCaYJqgmuCbIJtgm6Cb4JwgnGCcoJzgnSCdYJ2gneCeIJ5gm2Bj4FugU+BUYFlgYGCgoKDgoSChYKGgoeC" +
	"iIKJgoqCi4KMgo2CjoKPgpCCkYKSgpOClIKVgpaCl4KYgpmCmoJvgWKBcIFggUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCB" +
	"QIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQoF1gXaBQYFFgZKDQINCg0SDRoNIg4ODhYOHg2KD" +
	"W4FBg0ODRYNHg0mDSoNMg06DUINSg1SDVoNYg1qDXINeg2CDY4Nlg2eDaYNqg2uDbINtg26DcYN0g3eDeoN9g36DgIOBg4KD" +
	"hIOGg4iDiYOKg4uDjIONg4+Dk4NKgUuBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCBQIFAgUCB" +
	"QIFAgUCBQIFAgUCBQIFAgQ=="

var zenkakuTable []byte

func init() {
	if data, err := base64.StdEncoding.DecodeString(zenkakuBase64); err == nil && len(data) >= 0x400 {
		zenkakuTable = data
	}
}

func isLead(value byte) bool {
	return (value >= 0x81 && value <= 0x9F) || (value >= 0xE0 && value <= 0xFC)
}

// hasTranslation scans complete CP932 characters within the native 4 KiB limit.
func (s *State) hasTranslation(address uint32) bool {
	if address == 0 || !s.m.Gaiji().Active() {
		return false
	}
	for at := uint32(0); at < 4096; at++ {
		lead, err := s.m.ReadByte(address + at)
		if err != nil || lead == 0 {
			break
		}
		if isLead(lead) {
			at++
			trail, err := s.m.ReadByte(address + at)
			if err != nil {
				break
			}
			if _, kind := s.m.Gaiji().Lookup([]byte{lead, trail}); kind != gaiji.None {
				return true
			}
		}
	}
	return false
}

// utf8At accepts preexisting records supplied directly to the text API.
func (s *State) utf8At(address uint32) bool {
	text, err := s.m.ReadString(address)
	if err != nil || len(text) == 0 {
		return false
	}
	data := []byte(text)
	if len(data) > 2 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return utf8.Valid(data[3:])
	}
	if !utf8.Valid(data) {
		return false
	}
	return textcodec.HasHighByte(data)
}

// takeChar is ScnVm::TakeChar. It stores the character bytes in the record's
// RChar slot, maps half-widths to full-widths for "_Z" mode, advances the
// cursor past the original character, and returns the bytes and the number of
// cells the character occupies (1 for half-width, 2 for full-width).
func (s *State) takeChar(rec *record) ([]byte, int) {
	if rec.utf8 {
		first := s.peek(rec, 0)
		size := 1
		if first >= 0xC2 && first <= 0xDF {
			size = 2
		} else if first >= 0xE0 && first <= 0xEF {
			size = 3
		} else if first >= 0xF0 && first <= 0xF4 {
			size = 4
		}
		data := s.peekN(rec, size)
		if len(data) == 0 {
			return nil, 0
		}
		if len(data) > 1 && !utf8.Valid(data) {
			data = data[:1]
		}
		s.advance(rec, len(data))
		cells := 1
		if len(data) > 1 {
			r, _ := utf8.DecodeRune(data)
			if isWideRune(r) {
				cells = 2
			}
		}
		return data, cells
	}

	first := s.peek(rec, 0)
	length := 1
	if isLead(first) {
		length = 2
	}
	data := s.peekN(rec, length)
	if len(data) == 0 {
		return nil, 0
	}
	cells := len(data)
	if len(data) == 1 && rec.zenkaku != 0 && (rec.zenkakuSpace != 0 || first != ' ') {
		index := int(first)
		if rec.katakana != 0 {
			index += 0x100
		}
		if zenkakuTable != nil && 2*index+1 < len(zenkakuTable) {
			// The table holds little-endian 16-bit Shift-JIS codes, so the
			// trail byte is stored first; the executable's WriteBytes writes
			// the pair as a 16-bit value and its lead byte is the high one.
			data = []byte{zenkakuTable[2*index+1], zenkakuTable[2*index]}
			cells = 2
		}
	}
	s.advance(rec, length)
	return data, cells
}

func isWideRune(r rune) bool {
	if r < 0x1100 {
		return false
	}
	// The CJK/full-width blocks a Shift-JIS text can draw. Latin, Cyrillic and
	// other narrow scripts keep half-width cells.
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x3FFFD)
}

// decodeText turns a Shift-JIS or already-UTF-8 character into the UTF-8 text
// a core.TextRun carries. textcodec matches the interpreter's CP932 decoding.
func (s *State) decodeText(rec *record, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if text, kind := s.m.Gaiji().Lookup(data); !rec.utf8 && kind != gaiji.None {
		return text
	}
	if rec.utf8 || textcodec.IsStrictUtf8(data) {
		return string(data)
	}
	return textcodec.DecodeCP932(data)
}

// findIn is FUN_00445B72: a byte search that steps whole Shift-JIS characters,
// so a lead byte's trail byte cannot satisfy the needle by itself.
func findIn(haystack, needle []byte) bool {
	if len(needle) == 0 {
		return true
	}
	last := len(haystack) - len(needle)
	for at := 0; at < len(haystack) && at <= last; {
		matched := true
		for k := 0; k < len(needle); k++ {
			if at+k >= len(haystack) || haystack[at+k] != needle[k] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
		step := 1
		if isLead(haystack[at]) {
			step = 2
		}
		at += step
	}
	return false
}
