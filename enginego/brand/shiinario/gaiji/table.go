// Package gaiji ports the script-visible character table for UTF-8 translations.
package gaiji

import (
	"bytes"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	bom = "\xef\xbb\xbf"
	trails = 188
	reservedSingles = 400
)

var leads = [...]byte{0xF0, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0xF8, 0xF9, 0x85, 0x86, 0xEB, 0xEC, 0xEF}

type Kind byte

const (
	None Kind = iota
	Letters
	Space
	End
)

// Table assigns private CP932 pairs in the order the script loads text.
// Existing codes stay valid for already loaded strings and file-cache entries.
type Table struct {
	codes map[string]uint16
	texts map[uint16]string
	order []string
	epoch uint64
}

func (t *Table) assign(text string) uint16 {
	if t.codes == nil {
		t.codes = make(map[string]uint16)
		t.texts = make(map[uint16]string)
		t.assign("")
	}
	if code, exists := t.codes[text]; exists {
		return code
	}
	index := len(t.order)
	if index == len(leads)*trails {
		return 0x8148
	}
	lead, trail := leads[index/trails], index%trails
	if trail < 63 {
		trail += 0x40
	} else {
		trail += 0x80-63
	}
	code := uint16(lead)<<8 | uint16(trail)
	// A grapheme can be a substring of a large scenario read. Retain only its bytes.
	text = strings.Clone(text)
	t.codes[text], t.texts[code] = code, text
	t.order = append(t.order, text)
	return code
}

func (t *Table) appendCode(out []byte, text string) []byte {
	code := t.assign(text)
	return append(out, byte(code>>8), byte(code))
}

func (t *Table) Lookup(data []byte) (string, Kind) {
	if len(data) != 2 {
		return "", None
	}
	text, found := t.texts[uint16(data[0])<<8|uint16(data[1])]
	switch {
	case !found:
		return "", None
	case text == "":
		return text, End
	case text == " ":
		return text, Space
	default:
		return text, Letters
	}
}

func (t *Table) Active() bool { return len(t.order) > 1 }

// Epoch changes when a restored snapshot replaces an existing code assignment.
func (t *Table) Epoch() uint64 { return t.epoch }

func (t *Table) Snapshot() []string { return append([]string(nil), t.order...) }

func (t *Table) Restore(order []string) {
	matching := len(t.order) >= len(order)
	if matching {
		for i, text := range order {
			if t.order[i] != text {
				matching = false
				break
			}
		}
	}
	if matching {
		return
	}
	*t = Table{epoch: t.epoch + 1}
	for _, text := range order {
		t.assign(text)
	}
}

func HasBOM(data []byte) bool { return bytes.HasPrefix(data, []byte(bom)) }

func normal(text string) string {
	return norm.NFC.String(strings.ToValidUTF8(text, "\ufffd"))
}

func (t *Table) Scenario(data []byte) []byte {
	if !HasBOM(data) {
		return data
	}
	text := normal(string(data[len(bom):]))
	out := make([]byte, 0, len(text))
	for text != "" {
		line, rest, lf := strings.Cut(text, "\n")
		body := strings.TrimRight(line, "\r")
		trimmed := strings.TrimFunc(body, unicode.IsSpace)
		switch {
		case trimmed == "" || trimmed[0] == ';' || trimmed[0] == '$':
			out = t.plain(out, body)
		case strings.HasPrefix(trimmed, "【"):
			shown, internal, split := strings.Cut(body, "/")
			out = t.message(out, shown, false)
			if split {
				out = append(out, '/')
				out = t.plain(out, internal)
			}
		default:
			out = t.message(out, body, true)
		}
		out = append(out, line[len(body):]...)
		if lf {
			out = append(out, '\n')
		}
		text = rest
	}
	return out
}

func (t *Table) Text(text string) string {
	return string(t.message(nil, normal(text), true))
}

func encode(text string) []byte {
	out, err := EncodeCP932(text)
	if err != nil || len(out) > 4 {
		return nil
	}
	return out
}

func ascii(element string) bool {
	return len(element) == 1 && element[0] < 0x80
}

func (t *Table) plain(out []byte, line string) []byte {
	for element := range elements(line) {
		if ascii(element) {
			out = append(out, element[0])
		} else if encoded := encode(element); len(encoded) != 0 {
			out = append(out, encoded...)
		} else {
			out = t.appendCode(out, element)
		}
	}
	return out
}

func isLatin(line string) bool {
	for element := range elements(line) {
		if ascii(element) {
			b := element[0] | 0x20
			if b >= 'a' && b <= 'z' {
				return true
			}
		} else if len(encode(element)) == 0 {
			return true
		}
	}
	return false
}

func (t *Table) message(out []byte, line string, end bool) []byte {
	latin := isLatin(line)
	pending := ""
	for element := range elements(line) {
		if !ascii(element) && !(latin && strings.Contains("“”‘’…–—", element)) {
			if encoded := encode(element); len(encoded) != 0 {
				if pending != "" {
					out = t.appendCode(out, pending)
					pending = ""
				}
				out = append(out, encoded...)
				continue
			}
		}
		if pending != "" {
			if element != " " && element != "\t" {
				pair := pending + element
				if _, known := t.codes[pair]; known || len(t.order) < len(leads)*trails-reservedSingles {
					out = t.appendCode(out, pair)
					pending = ""
					continue
				}
			}
			out = t.appendCode(out, pending)
			pending = ""
		}
		if element == " " || element == "\t" {
			out = t.appendCode(out, " ")
		} else {
			pending = element
		}
	}
	if pending != "" {
		out = t.appendCode(out, pending)
	}
	if end {
		out = t.appendCode(out, "")
	}
	return out
}
