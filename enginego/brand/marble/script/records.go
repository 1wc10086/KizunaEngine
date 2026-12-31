package script

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/core/textcodec"
)

const utf8BOM = "\xef\xbb\xbf"

// Record coordinates refer to the decrypted bytes, not the decoded runes.
// In particular, the first record starts at zero even if it has a UTF-8 BOM.
type Record struct {
	Text   string
	Offset int
	Line   int
}

// Records reads textual entries after archive decryption. Decide the encoding
// once per entry: a CP932 row can look like valid UTF-8 by itself, and switching
// the decoder halfway through a scenario would change its dialogue and labels.
// Native entries use NUL records; line endings are for unpacked/repacked text.
func Records(data []byte) []Record {
	sep := recordSeparator(data)
	bom := bytes.HasPrefix(data, []byte(utf8BOM))
	unicode := bom || utf8.Valid(data)
	var out []Record
	for off := 0; off < len(data); {
		end := len(data)
		if n := bytes.IndexByte(data[off:], sep); n >= 0 {
			end = off + n
		}
		row := data[off:end]
		if off == 0 && bom {
			row = row[len(utf8BOM):]
		}
		if sep == '\n' {
			row = bytes.TrimSuffix(row, []byte{'\r'})
		}
		var text string
		if unicode {
			text = string(row)
			if bom && !utf8.ValidString(text) {
				text = strings.ToValidUTF8(text, "\ufffd")
			}
		} else {
			text = textcodec.DecodeCP932(row)
		}
		out = append(out, Record{Text: text, Offset: off, Line: len(out) + 1})
		off = end + 1
	}
	return out
}

func recordSeparator(data []byte) byte {
	if bytes.IndexByte(data, 0) >= 0 {
		return 0
	}
	return '\n'
}

// TranslatedRecords identifies a representation that is not a native CP932
// NUL stream. A native save offset must not be reused directly in this data.
// ASCII alone is intentionally not evidence of translation.
func TranslatedRecords(data []byte) bool {
	if bytes.HasPrefix(data, []byte(utf8BOM)) || recordSeparator(data) == '\n' && bytes.IndexByte(data, '\n') >= 0 {
		return true
	}
	for _, c := range data {
		if c >= utf8.RuneSelf {
			return utf8.Valid(data)
		}
	}
	return false
}

// DialogueRecords shares the VM's record/command grammar with text export.
// Tables in mg_data also have labels and numbers; only executable scenarios
// starting with a command have dialogue rows.
func DialogueRecords(data []byte) []Record {
	var out []Record
	started := false
	for _, row := range Records(data) {
		in := parseRecord("", row.Offset, row.Line, row.Text)
		if !started {
			switch in.Name {
			case "", ":label":
				continue
			}
			if !strings.HasPrefix(in.Name, "*") && !strings.HasPrefix(in.Name, "@") || in.Kind == KindUnknown {
				return nil
			}
			started = true
		}
		if in.Name == "text" {
			row.Text = in.Args
			out = append(out, row)
		}
	}
	return out
}
