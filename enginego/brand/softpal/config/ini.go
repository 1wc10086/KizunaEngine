package config

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/softpal/format"
)

// TextFieldSeparator joins the per-language fields of one FHD text record
// (日文※简体※繁体).
const TextFieldSeparator rune = '\u203B'

// IniValueKind distinguishes the two INI value shapes, mirroring the Rust
// IniValue enum.
type IniValueKind uint8

const (
	IniValueStr IniValueKind = iota
	IniValueInt
)

// IniValue is either a bare/quoted string or an integer. Keys and values are
// already NLS-decoded UTF-8 by the time they reach this type.
type IniValue struct {
	Kind IniValueKind
	Text string
	Num  int64
}

// IniString builds a string value.
func IniString(text string) IniValue { return IniValue{Kind: IniValueStr, Text: text} }

// IniInt builds an integer value.
func IniInt(num int64) IniValue { return IniValue{Kind: IniValueInt, Num: num} }

// AsStr returns the value as a string, if it is one.
func (v IniValue) AsStr() (string, bool) {
	if v.Kind != IniValueStr {
		return "", false
	}
	return v.Text, true
}

// AsInt returns the value as an integer. String values are parsed on demand,
// matching the Rust IniValue::as_int behaviour.
func (v IniValue) AsInt() (int64, bool) {
	if v.Kind == IniValueInt {
		return v.Num, true
	}
	num, err := strconv.ParseInt(v.Text, 10, 64)
	if err != nil {
		return 0, false
	}
	return num, true
}

// IniSection is one INI section. Keys are stored ASCII-lowercased, as the
// native parser is case-insensitive.
type IniSection map[string]IniValue

// Get looks a key up case-insensitively.
func (s IniSection) Get(key string) (IniValue, bool) {
	value, ok := s[asciiLower(key)]
	return value, ok
}

// IniFile maps lowercased section names to their contents.
type IniFile map[string]IniSection

// Section returns the named section (case-insensitive) or nil when absent.
func (f IniFile) Section(name string) IniSection {
	return f[asciiLower(strings.TrimSpace(name))]
}

// ParseIniNLS decodes raw bytes with nls and parses them as an INI file.
// Decode errors are returned as-is; there is no lossy fallback because a
// mis-decoded key could silently change engine behaviour.
func ParseIniNLS(data []byte, nls format.Nls) (IniFile, error) {
	text, err := nls.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("INI NLS decode failed (%s): %w", nls, err)
	}
	return ParseIniText(text), nil
}

// ParseSystemIni parses engine configuration, which must not disappear just
// because the caller's text encoding is wrong: the FHD Chinese releases keep
// SYSTEM.INI in the engine's Shift-JIS, so a failed caller decode falls back
// to Shift-JIS before giving up.
func ParseSystemIni(data []byte, nls format.Nls) (IniFile, error) {
	ini, requestedErr := ParseIniNLS(data, nls)
	if requestedErr == nil {
		return ini, nil
	}
	ini, engineErr := ParseIniNLS(data, format.NlsShiftJIS)
	if engineErr == nil {
		return ini, nil
	}
	return nil, fmt.Errorf(
		"SYSTEM.INI decode failed as %s (%v) and as Shift-JIS (%v)",
		nls, requestedErr, engineErr)
}

// LoadIniNLS reads and parses an INI file from disk.
func LoadIniNLS(path string, nls format.Nls) (IniFile, error) {
	data, err := format.ReadAll(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	ini, err := ParseSystemIni(data, nls)
	if err != nil {
		return nil, fmt.Errorf("%w (file: %s)", err, path)
	}
	return ini, nil
}

// LoadSystemIni loads root/SYSTEM.INI, returning nil when it does not exist.
func LoadSystemIni(root string, nls format.Nls) (IniFile, error) {
	path := filepath.Join(root, "SYSTEM.INI")
	if !format.IsFile(path) {
		return nil, nil
	}
	return LoadIniNLS(path, nls)
}

// ParseIniText parses already-decoded INI text. Rules:
//   - blank lines and lines starting with ';' or '#' are comments
//   - [section] starts a section (names are trimmed and lowercased)
//   - key = value sets a key; a fully quoted value keeps its inner text,
//     otherwise an integer is stored as such and everything else as a string
func ParseIniText(text string) IniFile {
	result := make(IniFile)
	currentSection := ""
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if inner, ok := strings.CutPrefix(trimmed, "["); ok {
			if inner, ok := strings.CutSuffix(inner, "]"); ok {
				currentSection = asciiLower(strings.TrimSpace(inner))
				if _, exists := result[currentSection]; !exists {
					result[currentSection] = make(IniSection)
				}
				continue
			}
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq < 0 {
			continue
		}
		key := asciiLower(strings.TrimSpace(trimmed[:eq]))
		if key == "" {
			continue
		}
		rawValue := strings.TrimSpace(trimmed[eq+1:])

		var value IniValue
		switch {
		case len(rawValue) >= 2 && rawValue[0] == '"' && rawValue[len(rawValue)-1] == '"':
			value = IniString(rawValue[1 : len(rawValue)-1])
		default:
			if num, err := strconv.ParseInt(rawValue, 10, 64); err == nil {
				value = IniInt(num)
			} else {
				value = IniString(rawValue)
			}
		}

		section, ok := result[currentSection]
		if !ok {
			section = make(IniSection)
			result[currentSection] = section
		}
		section[key] = value
	}
	return result
}

// TextLang selects which per-language field of a multi-language text record
// the engine reads, mirroring the native AdvCommandText0/1/2 variants.
type TextLang int

const (
	TextLangJp TextLang = iota
	TextLangCn
	TextLangTc
)

// FieldIndex is the zero-based text-record field this language selects.
func (l TextLang) FieldIndex() int {
	switch l {
	case TextLangCn:
		return 1
	case TextLangTc:
		return 2
	default:
		return 0
	}
}

// TextLangFromFieldIndex maps a field index back to a language. Out-of-range
// values name no field.
func TextLangFromFieldIndex(value int) (TextLang, bool) {
	switch value {
	case 0:
		return TextLangJp, true
	case 1:
		return TextLangCn, true
	case 2:
		return TextLangTc, true
	default:
		return TextLangJp, false
	}
}

// String is the short CLI/config name.
func (l TextLang) String() string {
	switch l {
	case TextLangCn:
		return "cn"
	case TextLangTc:
		return "tc"
	default:
		return "jp"
	}
}

// ArchiveList names the per-language archive path list shipped next to
// archive.dat by localized releases. The second result is false for Japanese,
// which keeps the original single-language search path.
func (l TextLang) ArchiveList() (string, bool) {
	switch l {
	case TextLangCn:
		return "archive_cn.dat", true
	case TextLangTc:
		return "archive_tc.dat", true
	default:
		return "", false
	}
}

// ParseTextLang accepts the aliases the Rust FromStr impl accepts.
func ParseTextLang(raw string) (TextLang, error) {
	normalized := asciiLower(strings.TrimSpace(raw))
	switch normalized {
	case "jp", "ja", "jpn":
		return TextLangJp, nil
	case "cn", "zh", "zh-cn", "sc", "chs":
		return TextLangCn, nil
	case "tc", "zh-tw", "zh-hk", "cht":
		return TextLangTc, nil
	default:
		return TextLangJp, fmt.Errorf("unknown language %q (expected jp, cn or tc)", normalized)
	}
}

// IniGraphicsSize reads [graphics] DEF_CG_WIDTH/DEF_CG_HEIGHT from SYSTEM.INI,
// falling back per dimension when the value is absent, non-numeric or
// non-positive. A nil IniFile is valid and yields the fallbacks.
func IniGraphicsSize(ini IniFile, fallbackWidth, fallbackHeight uint32) (uint32, uint32) {
	width := iniDimension(ini, "def_cg_width", fallbackWidth)
	height := iniDimension(ini, "def_cg_height", fallbackHeight)
	// The native engine never accepts a zero-sized logical screen.
	return max(width, 1), max(height, 1)
}

func iniDimension(ini IniFile, key string, fallback uint32) uint32 {
	value, ok := ini.Section("graphics").Get(key)
	if !ok {
		return fallback
	}
	num, ok := value.AsInt()
	if !ok || num <= 0 || num > int64(math.MaxUint32) {
		return fallback
	}
	return uint32(num)
}

// asciiLower lowercases ASCII only, matching Rust's to_ascii_lowercase: section
// and key names are ASCII, and non-ASCII bytes must be left untouched.
func asciiLower(text string) string {
	buf := []byte(text)
	for i, c := range buf {
		if c >= 'A' && c <= 'Z' {
			buf[i] = c + ('a' - 'A')
		}
	}
	return string(buf)
}
