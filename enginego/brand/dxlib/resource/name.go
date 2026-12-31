package resource

import (
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/core/textcodec"
)

// Kind selects one logical class of resources. Any is a lookup wildcard, not
// a storage class.
type Kind int

const (
	Other Kind = iota
	Scripts
	Graphics
	Music
	Sound
	Voice
	Movie
	Any
)

// String names the kind for diagnostics.
func (k Kind) String() string {
	switch k {
	case Scripts:
		return "scripts"
	case Graphics:
		return "graphics"
	case Music:
		return "music"
	case Sound:
		return "sound"
	case Voice:
		return "voice"
	case Movie:
		return "movie"
	case Any:
		return "any"
	default:
		return "other"
	}
}

// packStems maps the executable's archive family names
// (\\md_scr%d.med and so on) to resource classes. Only names the original
// loader actually constructs are recognised; _CONFIG.MED, _FONTSET.MED and
// unrecognised md_*.dat files are not archives.
var packStems = map[string]Kind{
	"md_scr":  Scripts,
	"md_gra":  Graphics,
	"md_jpg":  Graphics,
	"md_bgm":  Music,
	"md_ogm":  Music,
	"md_se":   Sound,
	"md_cv":   Voice,
	"md_anim": Movie,
}

// packOrder breaks ties between families deterministically.
var packOrder = map[string]int{
	"md_scr":  0,
	"md_gra":  1,
	"md_jpg":  2,
	"md_bgm":  3,
	"md_ogm":  4,
	"md_cv":   5,
	"md_se":   6,
	"md_anim": 7,
}

// splitPackName splits the trailing decimal variant of a family name:
// "md_gra2" -> ("md_gra", 2), "md_scr" -> ("md_scr", 0).
func splitPackName(base string) (string, int) {
	i := len(base)
	for i > 0 && base[i-1] >= '0' && base[i-1] <= '9' {
		i--
	}
	if i == len(base) {
		return base, 0
	}
	n, err := strconv.Atoi(base[i:])
	if err != nil {
		return base, 0
	}
	return base[:i], n
}

// KindOfPack reports the resource class implied by an archive file name.
func KindOfPack(name string) Kind {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	stem, _ := splitPackName(base)
	if kind, ok := packStems[stem]; ok {
		return kind
	}
	return Other
}

// knownPack reports whether name is one of the loader's archive families.
func knownPack(name string) bool {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	switch filepath.Ext(strings.ToLower(name)) {
	case ".med", ".dxa", ".dat":
	default:
		return false
	}
	stem, _ := splitPackName(base)
	_, ok := packStems[stem]
	return ok
}

// packRank sorts packed families and their numbered variants.
func packRank(name string) (int, int) {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	stem, n := splitPackName(base)
	return packOrder[stem], n
}

// normalizeKey turns a lookup name into its canonical comparison key:
// forward slashes, trimmed, lower-case. The archives are case-insensitive
// because the original loader and Windows file systems are.
func normalizeKey(name string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(name, "\\", "/")))
}

// stemKey drops an extension so a caller may omit or change it, e.g. a MED
// gra entry stored as "AEA01_000" resolves from "aea01_000.prs".
func stemKey(key string) string {
	if i := strings.LastIndexByte(key, '.'); i > 0 {
		return key[:i]
	}
	return key
}

// cleanEntryName normalises a stored member name for display and lookup.
func cleanEntryName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	return strings.TrimPrefix(name, "/")
}

// plausibleName rejects control characters and path-like junk produced by a
// misparsed table while accepting CP932 ideographs and the punctuation the
// shipped archives use in rule records.
func plausibleName(name string) bool {
	if name == "" || len(name) > maxEntryName {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r >= 0x80: // CP932 ideographs and half-width katakana
		case r == '_' || r == '-' || r == '.' || r == ' ' || r == '+' ||
			r == '&' || r == '(' || r == ')' || r == '#':
		default:
			return false
		}
	}
	return true
}

// decodeName decodes a CP932 NUL-terminated index field.
func decodeName(field []byte) string {
	if i := indexNUL(field); i >= 0 {
		field = field[:i]
	}
	return strings.TrimSpace(textcodec.DecodeCP932(field))
}

func indexNUL(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return -1
}

// containerHint describes the stored container of a MED member. MED index
// fields truncate extensions, so the pack family carries the class and the
// member name only refines it.
func containerHint(format Format, name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ogg":
		return "OGG"
	case ".jpg", ".jpeg":
		return "JPEG"
	case ".png":
		return "PNG"
	case ".bmp":
		return "BMP"
	case ".wav":
		return "WAV"
	case ".way", ".wady":
		return "WADY"
	case ".mpg", ".mpeg", ".wmv", ".avi", ".mp4":
		return "MOVIE"
	}
	switch format {
	case FormatMED0:
		return "MDE0"
	case FormatMED1:
		return "YB"
	case FormatMED6, FormatMDN6:
		return "WADY"
	}
	return ""
}
