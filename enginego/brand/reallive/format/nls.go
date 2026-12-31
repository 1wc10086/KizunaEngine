// Package format ports the on-disk formats and bytecode decoder of the
// RealLive engine from 项目参考/siglus_rs-main (crates/reallive, MPL-2.0).
//
// It is deliberately free of runtime state: everything here is pure data
// parsing so the VM and the Flutter session can be tested separately.
package format

import (
	"fmt"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

// Nls is the text encoding of scenarios, configuration files and saves.
//
// RealLive itself has no notion of Unicode: text is raw bytes in the code
// page of the release (cp932 for Japan) and translated builds re-encode it
// as GBK, Big5, UTF-8, cp1252 or cp949. RLdev-compiled scenarios record the
// encoding in their metadata block, which is why the value travels with
// every Scenario instead of being global.
type Nls int

const (
	// Sjis is cp932 (Shift-JIS), the default for Japanese releases.
	Sjis Nls = iota
	Gbk
	Big5
	Utf8
	// Western is cp1252, used by RLdev English/European translations.
	Western
	// Korean is cp949.
	Korean
)

// AllNls lists every encoding in the order the reference probes them.
var AllNls = []Nls{Sjis, Gbk, Big5, Utf8, Western, Korean}

func (n Nls) String() string {
	switch n {
	case Gbk:
		return "gbk"
	case Big5:
		return "big5"
	case Utf8:
		return "utf8"
	case Western:
		return "western"
	case Korean:
		return "korean"
	default:
		return "sjis"
	}
}

// encodingFor maps to x/text. x/text is already a module dependency (the
// project uses it for CP932 elsewhere) and covers all six code pages,
// including cp949/cp1252 which core/textcodec does not implement.
func (n Nls) encodingFor() encoding.Encoding {
	switch n {
	case Gbk:
		return simplifiedchinese.GBK
	case Big5:
		return traditionalchinese.Big5
	case Utf8:
		return unicode.UTF8
	case Western:
		return charmap.Windows1252
	case Korean:
		return korean.EUCKR
	default:
		return japanese.ShiftJIS
	}
}

// FromRldev maps the encoding code stored in an RLdev metadata block.
// Unknown codes return false so the caller keeps the configured encoding.
func FromRldev(code byte) (Nls, bool) {
	switch code {
	case 0:
		return Sjis, true
	case 1:
		return Gbk, true
	case 2:
		return Western, true
	case 3:
		return Korean, true
	default:
		return Sjis, false
	}
}

// CharLen is the byte length of the character that starts with b.
//
// The bytecode scanner runs over raw bytes, so a trail byte that happens to
// be ASCII syntax (0x40 '@', 0x5c '\\', 0x22 '"') must not be mistaken for
// a delimiter: the length table is the only thing that keeps those strings
// intact.
func (n Nls) CharLen(b byte) int {
	switch n {
	case Utf8:
		switch {
		case b >= 0xc0 && b <= 0xdf:
			return 2
		case b >= 0xe0 && b <= 0xef:
			return 3
		case b >= 0xf0 && b <= 0xf7:
			return 4
		default:
			return 1
		}
	case Western:
		return 1
	case Sjis:
		if (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc) {
			return 2
		}
		return 1
	default: // Gbk, Big5, Korean
		if b >= 0x81 && b <= 0xfe {
			return 2
		}
		return 1
	}
}

// IsLead reports whether b starts a multi-byte character.
func (n Nls) IsLead(b byte) bool { return n.CharLen(b) > 1 }

// Decode converts bytes to text, replacing invalid sequences (the reference
// uses encoding_rs' lossy decoding for display text).
func (n Nls) Decode(bytes []byte) string {
	decoded, err := n.encodingFor().NewDecoder().Bytes(bytes)
	if err != nil {
		// A decoder error here can only mean a broken stream; keep the
		// raw bytes as latin-1 so text never disappears entirely.
		runes := make([]rune, len(bytes))
		for i, b := range bytes {
			runes[i] = rune(b)
		}
		return string(runes)
	}
	return string(decoded)
}

// DecodeStrict converts bytes only when the whole input is valid.
func (n Nls) DecodeStrict(bytes []byte) (string, bool) {
	decoded, err := n.encodingFor().NewDecoder().Bytes(bytes)
	if err != nil {
		return "", false
	}
	return string(decoded), true
}

// Encode converts text back to the code page, replacing what cannot be
// represented (the reference's encoding_rs encode is lossy too).
func (n Nls) Encode(text string) []byte {
	encoded, err := n.encodingFor().NewEncoder().Bytes([]byte(text))
	if err != nil {
		return []byte(text)
	}
	return encoded
}

// DecodeName decodes a file name: this encoding when valid, otherwise
// Shift-JIS (translations usually keep the original resource names).
func (n Nls) DecodeName(bytes []byte) string {
	if text, ok := n.DecodeStrict(bytes); ok {
		return text
	}
	return Sjis.Decode(bytes)
}

// SjisFallback is the Shift-JIS reading of a name decoded with this
// encoding, when it differs. Resource lookup tries both spellings.
func (n Nls) SjisFallback(name string) (string, bool) {
	if n == Sjis || isASCII(name) {
		return "", false
	}
	fallback, ok := Sjis.DecodeStrict(n.Encode(name))
	return fallback, ok && fallback != name
}

func isASCII(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] >= 0x80 {
			return false
		}
	}
	return true
}

// ParseNls accepts the names used by configuration and the reference CLI.
func ParseNls(text string) (Nls, error) {
	var key strings.Builder
	for _, c := range strings.ToLower(text) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			key.WriteRune(c)
		}
	}
	switch key.String() {
	case "sjis", "shiftjis", "cp932", "ms932", "ja":
		return Sjis, nil
	case "gbk", "gb2312", "gb18030", "cp936", "chs", "zhcn":
		return Gbk, nil
	case "big5", "cp950", "cht", "zhtw":
		return Big5, nil
	case "utf8", "utf", "unicode":
		return Utf8, nil
	case "western", "cp1252", "latin1", "en":
		return Western, nil
	case "korean", "cp949", "euckr", "ko":
		return Korean, nil
	default:
		return Sjis, fmt.Errorf("format: unknown NLS encoding %q (expected sjis, gbk, big5, utf8, western or korean)", text)
	}
}

// CellWidth is the display width of a character in half-width cells: 1 for
// ASCII and half-width katakana, 2 for everything else. RealLive measures
// string lengths and window columns this way, so layout must use the same
// metric as the original.
func CellWidth(character rune) int {
	switch {
	case character <= 0x7f, character >= 0xff61 && character <= 0xff9f:
		return 1
	case character >= 0x80 && character <= 0x24f:
		// Latin-1 and other alphabetic scripts are half-width in the
		// western encodings.
		return 1
	default:
		return 2
	}
}

// TextWidth is the width of text in half-width cells.
func TextWidth(text string) int {
	width := 0
	for _, character := range text {
		width += CellWidth(character)
	}
	return width
}

var halfKana = []rune("｡｢｣､･ｦｧｨｩｪｫｬｭｮｯｰｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾅﾆﾇﾈﾉﾊﾋﾌﾍﾎﾏﾐﾑﾒﾓﾔﾕﾖﾗﾘﾙﾚﾛﾜﾝﾞﾟ")

var fullKana = []rune("。「」、・ヲァィゥェォャュョッーアイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワン゛゜")

// HanToZen converts ASCII (and half-width katakana) to full-width forms.
func HanToZen(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == ' ':
			return '\u3000'
		case c >= '!' && c <= '~':
			return c - 0x21 + 0xff01
		}
		for i, half := range halfKana {
			if half == c {
				return fullKana[i]
			}
		}
		return c
	}, text)
}

// ZenToHan converts full-width ASCII (and katakana) to half-width forms.
func ZenToHan(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\u3000':
			return ' '
		case c >= 0xff01 && c <= 0xff5e:
			return c - 0xff01 + 0x21
		}
		for i, full := range fullKana {
			if full == c {
				return halfKana[i]
			}
		}
		return c
	}, text)
}
