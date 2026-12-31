package format

import (
	"bytes"
	"encoding/binary"
	"unicode"
	"unicode/utf16"
)

// ParseMIX reads PAL's zero-padded 32-byte or 32-code-unit voice lists.
// Try the UTF-16 form first, since its record size also fits the narrow form.
func ParseMIX(data []byte) ([]string, bool) {
	if len(data) == 0 || len(data)%32 != 0 || len(data) > 64*4096 {
		return nil, false
	}
	for _, magic := range []string{"OggS", "RIFF", "ID3", "\x30\x26\xb2\x75", "\xff\xfb"} {
		if bytes.HasPrefix(data, []byte(magic)) {
			return nil, false
		}
	}
	if len(data)%64 == 0 {
		names := make([]string, 0, len(data)/64)
		for off := 0; off < len(data); off += 64 {
			name, ok := wideMIXName(data[off:off+64])
			if !ok {
				break
			}
			names = append(names, name)
		}
		if len(names) == len(data)/64 {
			return names, true
		}
	}
	names := make([]string, 0, len(data)/32)
	for off := 0; off < len(data); off += 32 {
		field := data[off:off+32]
		end := bytes.IndexByte(field, 0)
		if end <= 0 || len(bytes.Trim(field[end:], "\x00")) != 0 {
			return nil, false
		}
		for _, b := range field[:end] {
			if b <= 0x20 || b == 0x7f {
				return nil, false
			}
		}
		name, err := NlsShiftJIS.Decode(field[:end])
		if err != nil || name == "" {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

func wideMIXName(field []byte) (string, bool) {
	var words [32]uint16
	end := len(words)
	for i := range words {
		word := binary.LittleEndian.Uint16(field[i*2:])
		if word == 0 && end == len(words) {
			end = i
		}
		if i >= end && word != 0 {
			return "", false
		}
		words[i] = word
	}
	if end == 0 || end == len(words) || words[0] < 0x21 || words[0] > 0x7e {
		return "", false
	}
	decoded := utf16.Decode(words[:end])
	for _, r := range decoded {
		if r == unicode.ReplacementChar || unicode.IsControl(r) {
			return "", false
		}
	}
	return string(decoded), true
}
