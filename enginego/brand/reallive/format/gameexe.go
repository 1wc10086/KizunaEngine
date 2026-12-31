package format

import (
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Gameexe is the per-title configuration (Gameexe.ini).
//
// Every line of the form `#KEY = value, value, ...` becomes an entry.
// Values are integers or double-quoted strings; everything else between
// them (`=`, `,`, `:`, `(`, `)` and spaces) is a separator, and a `-`
// directly after a digit separates numbers (`0-99` is two values) while one
// in front of a digit is a sign. Keys may repeat (#DSTRACK, #SE.nnn, ...):
// lookups return the first occurrence and Filter walks all of them in file
// order. Keys are case-insensitive.
type Gameexe struct {
	entries []GameexeEntry
	index   map[string]int
}

// GameexeValue is one parsed value: an integer or a string.
type GameexeValue struct {
	IsString bool
	Int      int32
	Str      string
}

// GameexeEntry is one `#KEY = ...` line.
type GameexeEntry struct {
	// Key is the key without '#', upper-cased.
	Key    string
	Values []GameexeValue
}

// KeyParts splits `WINDOW.000.ATTR` into ["WINDOW", "000", "ATTR"].
func (e *GameexeEntry) KeyParts() []string { return strings.Split(e.Key, ".") }

// KeyNumber is the numeric key part at index (`SE.012` -> 12 for index 1).
func (e *GameexeEntry) KeyNumber(index int) (int32, bool) {
	parts := strings.Split(e.Key, ".")
	if index >= len(parts) {
		return 0, false
	}
	value, err := strconv.ParseInt(strings.TrimSpace(parts[index]), 10, 32)
	if err != nil {
		return 0, false
	}
	return int32(value), true
}

// Int is the integer value at index.
func (e *GameexeEntry) Int(index int) (int32, bool) {
	if index >= len(e.Values) || e.Values[index].IsString {
		return 0, false
	}
	return e.Values[index].Int, true
}

// Str is the string value at index.
func (e *GameexeEntry) Str(index int) (string, bool) {
	if index >= len(e.Values) || !e.Values[index].IsString {
		return "", false
	}
	return e.Values[index].Str, true
}

// Ints is every integer value in order.
func (e *GameexeEntry) Ints() []int32 {
	out := make([]int32, 0, len(e.Values))
	for _, value := range e.Values {
		if !value.IsString {
			out = append(out, value.Int)
		}
	}
	return out
}

// Strs is every string value in order.
func (e *GameexeEntry) Strs() []string {
	out := make([]string, 0, len(e.Values))
	for _, value := range e.Values {
		if value.IsString {
			out = append(out, value.Str)
		}
	}
	return out
}

// OpenGameexe reads and parses a Gameexe.ini in the given encoding.
func OpenGameexe(path string, nls Nls) (*Gameexe, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseGameexe(DecodeConfig(bytes, nls)), nil
}

// DecodeConfig decodes a configuration file: UTF-8 when valid, then nls,
// then Shift-JIS.
func DecodeConfig(bytes []byte, nls Nls) string {
	if text, ok := DecodeUTF8Strict(bytes); ok {
		return strings.TrimPrefix(text, "\ufeff")
	}
	if text, ok := nls.DecodeStrict(bytes); ok {
		return text
	}
	return Sjis.Decode(bytes)
}

// DecodeUTF8Strict is a small helper shared by config and save parsing:
// UTF-8 is the one encoding every platform agrees on.
func DecodeUTF8Strict(bytes []byte) (string, bool) {
	// utf8.Valid is cheap and avoids pulling the decoder for ASCII files.
	if !utf8.Valid(bytes) {
		return "", false
	}
	return string(bytes), true
}

// ParseGameexe parses configuration text.
func ParseGameexe(text string) *Gameexe {
	gameexe := &Gameexe{index: make(map[string]int)}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if entry, ok := parseGameexeLine(line); ok {
			gameexe.push(entry)
		}
	}
	return gameexe
}

func (g *Gameexe) push(entry GameexeEntry) {
	if _, exists := g.index[entry.Key]; !exists {
		g.index[entry.Key] = len(g.entries)
	}
	g.entries = append(g.entries, entry)
}

// Entries returns every entry in file order.
func (g *Gameexe) Entries() []GameexeEntry { return g.entries }

func normalizeKey(key string) string {
	return strings.ToUpper(strings.TrimPrefix(key, "#"))
}

// Get returns the first entry with this key.
func (g *Gameexe) Get(key string) (*GameexeEntry, bool) {
	index, ok := g.index[normalizeKey(key)]
	if !ok {
		return nil, false
	}
	return &g.entries[index], true
}

// Exists reports whether the key is present.
func (g *Gameexe) Exists(key string) bool {
	_, ok := g.Get(key)
	return ok
}

// Int is the first integer value of the key.
func (g *Gameexe) Int(key string) (int32, bool) {
	entry, ok := g.Get(key)
	if !ok {
		return 0, false
	}
	return entry.Int(0)
}

// IntOr is Int with a default.
func (g *Gameexe) IntOr(key string, fallback int32) int32 {
	if value, ok := g.Int(key); ok {
		return value
	}
	return fallback
}

// IntAt is the integer value at index.
func (g *Gameexe) IntAt(key string, index int) (int32, bool) {
	entry, ok := g.Get(key)
	if !ok {
		return 0, false
	}
	return entry.Int(index)
}

// Ints returns every integer of the key.
func (g *Gameexe) Ints(key string) []int32 {
	entry, ok := g.Get(key)
	if !ok {
		return nil
	}
	return entry.Ints()
}

// Str is the first string value of the key.
func (g *Gameexe) Str(key string) (string, bool) {
	entry, ok := g.Get(key)
	if !ok {
		return "", false
	}
	return entry.Str(0)
}

// StrOr is Str with a default.
func (g *Gameexe) StrOr(key, fallback string) string {
	if value, ok := g.Str(key); ok {
		return value
	}
	return fallback
}

// Filter walks every entry whose key starts with prefix, in file order.
func (g *Gameexe) Filter(prefix string) []*GameexeEntry {
	prefix = normalizeKey(prefix)
	var out []*GameexeEntry
	for i := range g.entries {
		if strings.HasPrefix(g.entries[i].Key, prefix) {
			out = append(out, &g.entries[i])
		}
	}
	return out
}

// Set adds or replaces an entry (runtime defaults and script changes).
func (g *Gameexe) Set(key string, values []GameexeValue) {
	key = normalizeKey(key)
	if index, ok := g.index[key]; ok {
		g.entries[index].Values = values
		return
	}
	g.push(GameexeEntry{Key: key, Values: values})
}

// IntValue builds an integer value.
func IntValue(value int32) GameexeValue { return GameexeValue{Int: value} }

// StrValue builds a string value.
func StrValue(value string) GameexeValue { return GameexeValue{IsString: true, Str: value} }

func parseGameexeLine(line string) (GameexeEntry, bool) {
	hash := strings.IndexByte(line, '#')
	if hash < 0 {
		return GameexeEntry{}, false
	}
	// A '#' inside a comment or string further along would be matched too;
	// the original only honours a leading one.
	if strings.TrimSpace(line[:hash]) != "" {
		return GameexeEntry{}, false
	}
	rest := line[hash+1:]
	key, value := rest, ""
	if equal := strings.IndexByte(rest, '='); equal >= 0 {
		key, value = rest[:equal], rest[equal+1:]
	}
	key = strings.ToUpper(strings.TrimSpace(key))
	if key == "" {
		return GameexeEntry{}, false
	}
	return GameexeEntry{Key: key, Values: tokenizeGameexe(value)}, true
}

func tokenizeGameexe(value string) []GameexeValue {
	chars := []rune(value)
	isNum := func(c rune) bool { return c == '-' || (c >= '0' && c <= '9') }
	var values []GameexeValue
	for at := 0; at < len(chars); {
		c := chars[at]
		if c == '"' {
			start := at + 1
			end := start
			for end < len(chars) && chars[end] != '"' {
				end++
			}
			values = append(values, StrValue(string(chars[start:end])))
			at = end + 1
		} else if isNum(c) {
			var token strings.Builder
			last := rune(0)
			for at < len(chars) {
				c := chars[at]
				if c == '-' {
					if last >= '0' && last <= '9' {
						at++
						break
					}
					token.WriteRune(c)
				} else if c >= '0' && c <= '9' {
					token.WriteRune(c)
				} else {
					break
				}
				last = c
				at++
			}
			if text := token.String(); text != "-" && text != "" {
				values = append(values, IntValue(parseGameexeInt(text)))
			}
		} else {
			at++
		}
	}
	return values
}

// parseGameexeInt parses a decimal token with saturation. Leading zeros are
// common (#SEEN_START=0001) and huge values must not wrap.
func parseGameexeInt(token string) int32 {
	negative := strings.HasPrefix(token, "-")
	digits := strings.TrimLeft(token, "-")
	magnitude := int64(0)
	for i := 0; i < len(digits); i++ {
		magnitude = magnitude*10 + int64(digits[i]-'0')
		if magnitude > int64(^uint32(0)>>1)+1 {
			magnitude = int64(^uint32(0)>>1) + 1
		}
	}
	if negative {
		magnitude = -magnitude
	}
	const minInt32, maxInt32 = -1 << 31, 1<<31 - 1
	if magnitude < minInt32 {
		return minInt32
	}
	if magnitude > maxInt32 {
		return maxInt32
	}
	return int32(magnitude)
}
