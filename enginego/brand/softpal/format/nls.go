package format

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

// Nls is the national language encoding the original PAL engine uses for
// asset names. External names are accepted as UTF-8 and converted through the
// selected Nls before they become 32-byte PAC lookup keys.
//
// The zero value is NlsShiftJIS, matching the Rust Default impl.
type Nls int

const (
	NlsShiftJIS Nls = iota
	NlsGBK
	NlsUTF8
)

func (n Nls) String() string {
	switch n {
	case NlsGBK:
		return "gbk"
	case NlsUTF8:
		return "utf-8"
	default:
		return "sjis"
	}
}

// Encoding returns the x/text encoding backing this NLS.
func (n Nls) Encoding() encoding.Encoding {
	switch n {
	case NlsGBK:
		return simplifiedchinese.GBK
	case NlsUTF8:
		return unicode.UTF8
	default:
		return japanese.ShiftJIS
	}
}

// Decode converts raw PAL bytes to a UTF-8 Go string.
func (n Nls) Decode(b []byte) (string, error) {
	if n == NlsUTF8 {
		// encoding_rs reports invalid UTF-8 through had_errors; x/text's
		// UTF-8 decoder would silently substitute, so validate directly.
		if !utf8.Valid(b) {
			return "", &AssetError{Kind: AssetErrEncodingDecode, NLS: n.String()}
		}
		return string(b), nil
	}

	out, err := n.Encoding().NewDecoder().Bytes(b)
	if err != nil {
		return "", &AssetError{Kind: AssetErrEncodingDecode, NLS: n.String()}
	}
	s := string(out)
	// x/text decoders replace malformed sequences with U+FFFD instead of
	// returning an error. Treat a replacement rune as a decode failure, which
	// matches encoding_rs' had_errors flag used by the Rust version. U+FFFD is
	// not representable in Shift-JIS or GBK, so it can only come from a
	// substitution here.
	if strings.ContainsRune(s, utf8.RuneError) {
		return "", &AssetError{Kind: AssetErrEncodingDecode, NLS: n.String()}
	}
	return s, nil
}

// Encode converts a UTF-8 Go string to raw PAL bytes.
func (n Nls) Encode(text string) ([]byte, error) {
	if n == NlsUTF8 {
		if !utf8.ValidString(text) {
			return nil, &AssetError{Kind: AssetErrEncodingEncode, NLS: n.String(), Text: text}
		}
		return []byte(text), nil
	}

	enc := n.Encoding()
	out, err := enc.NewEncoder().Bytes([]byte(text))
	if err != nil {
		return nil, &AssetError{Kind: AssetErrEncodingEncode, NLS: n.String(), Text: text}
	}
	// x/text encoders usually report unmappable runes as errors, but some
	// encodings substitute instead. Round-tripping turns any silent
	// substitution into an error so a bad name never becomes a wrong PAC key,
	// which is what encoding_rs' had_errors gave the Rust version.
	back, derr := enc.NewDecoder().Bytes(out)
	if derr != nil || string(back) != text {
		return nil, &AssetError{Kind: AssetErrEncodingEncode, NLS: n.String(), Text: text}
	}
	return out, nil
}

// ParseNls accepts the same aliases as the Rust FromStr impl.
func ParseNls(value string) (Nls, error) {
	switch strings.ToLower(value) {
	case "sjis", "shift-jis", "shift_jis", "cp932", "932":
		return NlsShiftJIS, nil
	case "gbk", "cp936", "936":
		return NlsGBK, nil
	case "utf8", "utf-8":
		return NlsUTF8, nil
	default:
		return NlsShiftJIS, fmt.Errorf("unsupported nls %q; expected sjis, gbk, or utf-8", value)
	}
}
