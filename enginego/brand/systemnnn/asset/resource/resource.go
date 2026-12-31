// Package resource handles SystemNNN's CP932 resource names and the
// case-insensitive directory lookups used to resolve them on the host
// filesystem.
//
// The engine stores names as raw CP932 bytes. Folding only lowercases ASCII
// letters that are not the trail byte of a double-byte character; path
// separators are normalized only when they are not part of a CP932 pair.
package resource

import (
	"os"
	"path/filepath"
	"strings"
)

// FilenameEncoder converts one non-ASCII UTF-8 host filename component to its
// original game encoding. It returns false when the component cannot be
// represented without substitution. The reference implementation had no
// encoder on Android, so callers that need one must supply it.
type FilenameEncoder func(string) (string, bool)

// CP932Lead reports whether c starts a CP932 double-byte character.
func CP932Lead(c byte) bool { return (c >= 0x81 && c <= 0x9f) || (c >= 0xe0 && c <= 0xfc) }

// CP932Trail reports whether c can be the second byte of a CP932 character.
func CP932Trail(c byte) bool { return c >= 0x40 && c <= 0xfc && c != 0x7f }

// FoldCP932 lowercases ASCII A-Z while skipping CP932 double-byte pairs. The
// returned string may alias the input when nothing changed.
func FoldCP932(value string) string {
	var folded []byte
	for i := 0; i < len(value); i++ {
		c := value[i]
		if CP932Lead(c) && i+1 < len(value) {
			if folded != nil {
				folded = append(folded, c, value[i+1])
			}
			i++
			continue
		}
		lower := c
		if c >= 'A' && c <= 'Z' {
			lower = c + ('a' - 'A')
		}
		if folded == nil && lower != c {
			folded = []byte(value[:i])
		}
		if folded != nil {
			folded = append(folded, lower)
		}
	}
	if folded == nil {
		return value
	}
	return string(folded)
}

// ValidComponent reports whether encoded is one legal filename component in
// the original game's encoding: nonempty, not ending in dot or space, with no
// control characters or Windows-reserved punctuation.
func ValidComponent(encoded string) bool {
	if encoded == "" || encoded[len(encoded)-1] == '.' || encoded[len(encoded)-1] == ' ' {
		return false
	}
	for i := 0; i < len(encoded); i++ {
		c := encoded[i]
		if CP932Lead(c) {
			i++
			if i >= len(encoded) || !CP932Trail(encoded[i]) {
				return false
			}
		} else if c < 0x20 || c == 0x7f || c == '/' || c == '\\' || c == ':' || c == '*' || c == '?' ||
			c == '"' || c == '<' || c == '>' || c == '|' {
			return false
		}
	}
	return true
}

// NormalizeCP932Path accepts a relative game path, validates every component,
// turns both slash characters into '/', and folds ASCII case. It returns the
// empty string when any component is invalid. CP932 pairs are never split.
func NormalizeCP932Path(encoded string) string {
	start := 0
	for i := 0; i < len(encoded); i++ {
		c := encoded[i]
		if CP932Lead(c) && i+1 < len(encoded) {
			i++
			continue
		}
		if encoded[i] != '/' && encoded[i] != '\\' {
			continue
		}
		if !ValidComponent(encoded[start:i]) {
			return ""
		}
		start = i + 1
	}
	if !ValidComponent(encoded[start:]) {
		return ""
	}
	if !strings.ContainsRune(encoded, '\\') {
		return FoldCP932(encoded)
	}
	normalized := []byte(encoded)
	for i := 0; i < len(normalized); i++ {
		if CP932Lead(normalized[i]) && i+1 < len(normalized) {
			i++
			continue
		}
		if normalized[i] == '\\' {
			normalized[i] = '/'
		}
	}
	return FoldCP932(string(normalized))
}

func ascii(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x80 {
			return false
		}
	}
	return true
}

// FilenameKey converts one host filename component to a folded CP932 lookup
// key. ASCII components are used verbatim. Non-ASCII components require
// encode; without it they are rejected, matching the Android reference build
// which had no iconv-based host encoder.
func FilenameKey(component string, encode FilenameEncoder) (string, bool) {
	if component != filepath.Base(component) {
		return "", false
	}
	if ascii(component) {
		if !ValidComponent(component) {
			return "", false
		}
		return FoldCP932(component), true
	}
	if encode == nil {
		return "", false
	}
	encoded, ok := encode(component)
	if !ok || !ValidComponent(encoded) {
		return "", false
	}
	return FoldCP932(encoded), true
}

// RelativeKey builds a normalized lookup key for a relative host path. Rooted
// or empty paths fail. Empty components are skipped, as std::filesystem does;
// "." and ".." are rejected by ValidComponent.
func RelativeKey(path string, encode FilenameEncoder) (string, bool) {
	if path == "" || strings.HasPrefix(path, "/") {
		return "", false
	}
	var key strings.Builder
	for _, component := range strings.Split(path, "/") {
		if component == "" {
			continue
		}
		part, ok := FilenameKey(component, encode)
		if !ok {
			return "", false
		}
		if key.Len() != 0 {
			key.WriteByte('/')
		}
		key.WriteString(part)
	}
	return key.String(), true
}

// findChild resolves name below parent with CP932 case folding. An ASCII name
// first tries the exact path; then directory entries are compared by folded
// filename key. The lexicographically smallest matching path wins. It returns
// "" when nothing matches.
func findChild(parent, name string, directory bool, encode FilenameEncoder) string {
	if parent == "" || !ValidComponent(name) {
		return ""
	}
	wanted := func(path string) bool {
		info, err := os.Stat(path)
		if err != nil {
			return false
		}
		if directory {
			return info.IsDir()
		}
		return info.Mode().IsRegular()
	}
	asciiName := ascii(name)
	if asciiName {
		exact := filepath.Join(parent, name)
		if wanted(exact) {
			return exact
		}
	}
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return ""
	}
	key := FoldCP932(name)
	found := ""
	entries, err := os.ReadDir(parent)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		component := entry.Name()
		if asciiName && !ascii(component) {
			continue
		}
		candidate, ok := FilenameKey(component, encode)
		if !ok || candidate != key {
			continue
		}
		path := filepath.Join(parent, component)
		if !wanted(path) {
			continue
		}
		if found == "" || path < found {
			found = path
		}
	}
	return found
}

// FindDirectory returns the matching child directory of parent, or "".
func FindDirectory(parent, name string, encode FilenameEncoder) string {
	return findChild(parent, name, true, encode)
}

// FindFile returns the matching regular child file of parent, or "".
func FindFile(parent, name string, encode FilenameEncoder) string {
	return findChild(parent, name, false, encode)
}
