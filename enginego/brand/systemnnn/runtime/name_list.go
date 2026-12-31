package runtime

import (
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/script"
)

// MaxNameTokenBytes is CNameList's per-token limit (128 bytes).
const MaxNameTokenBytes = 128

// NameToken consumes one comma-separated CNameList token. CNameList consumes
// one comma before whitespace, so adjacent commas can represent an empty
// field. A whole encoded CP932 character is skipped even when a translated
// game's second byte looks like a separator.
func NameToken(text string, cursor *int) (string, bool) {
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
	at := *cursor
	if at < len(text) && text[at] == ',' {
		at++
	}
	for at < len(text) && space(text[at]) {
		at++
	}
	if at == len(text) || text[at] == 0 {
		*cursor = at
		return "", false
	}
	start := at
	for at < len(text) && text[at] != 0 && !space(text[at]) && text[at] != ',' {
		if resource.CP932Lead(text[at]) && at+1 < len(text) && text[at+1] != 0 {
			at += 2
		} else {
			at++
		}
	}
	*cursor = at
	return text[start:at], true
}

// BoundedNameToken is NameToken with CNameList's 128-byte limit enforced.
func BoundedNameToken(text string, cursor *int) (string, bool, error) {
	value, ok := NameToken(text, cursor)
	if ok && len(value) > MaxNameTokenBytes {
		return "", false, errNameTokenTooLong
	}
	return value, ok, nil
}

// ReadNameRow reads N consecutive bounded tokens into fields. It returns
// false as soon as one is missing; already-read fields stay filled.
func ReadNameRow(text string, cursor *int, fields []string) (bool, error) {
	for i := range fields {
		value, ok, err := BoundedNameToken(text, cursor)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
		fields[i] = value
	}
	return true, nil
}

// NameNumber parses a CNameList setup number: a signed decimal prefix.
// Out-of-range input saturates to the int32 limits; non-numeric input is 0.
func NameNumber(text string) script.Value {
	if text == "" {
		return 0
	}
	if text[0] == '+' {
		text = text[1:]
		if text == "" || text[0] < '0' || text[0] > '9' {
			return 0
		}
	}
	at := 0
	negative := false
	if at < len(text) && text[at] == '-' {
		negative = true
		at++
	}
	start := at
	var value int64
	overflow := false
	for ; at < len(text) && text[at] >= '0' && text[at] <= '9'; at++ {
		if overflow {
			continue
		}
		value = value*10 + int64(text[at]-'0')
		if value > int64(^uint32(0)>>1)+1 {
			overflow = true
		}
	}
	if at == start {
		return 0
	}
	if overflow {
		if negative {
			return script.Value(-1 << 31)
		}
		return script.Value(1<<31 - 1)
	}
	if negative {
		if value >= 1<<31 {
			return script.Value(-1 << 31)
		}
		return script.Value(-value)
	}
	if value > 1<<31-1 {
		return script.Value(1<<31 - 1)
	}
	return script.Value(value)
}

// NameListSetup is CNameList's key/value setup reader. Keys are case-folded
// ASCII; duplicate keys keep the first occurrence like std::map::emplace. A
// token longer than the source limit is recorded and returned by Err.
type NameListSetup struct {
	fields map[string]string
	err    error
}

// NewNameListSetup parses consecutive two-token rows.
func NewNameListSetup(text string) *NameListSetup {
	setup := &NameListSetup{fields: make(map[string]string)}
	cursor := 0
	var pair [2]string
	for {
		ok, err := ReadNameRow(text, &cursor, pair[:])
		if err != nil {
			setup.err = err
			break
		}
		if !ok {
			break
		}
		key := AsciiLower(pair[0])
		if _, exists := setup.fields[key]; !exists {
			setup.fields[key] = pair[1]
		}
	}
	return setup
}

// Err reports the first parse error (an over-long token).
func (s *NameListSetup) Err() error { return s.err }

// Field returns a raw setup string.
func (s *NameListSetup) Field(key string) (string, bool) {
	value, ok := s.fields[AsciiLower(key)]
	return value, ok
}

// Integer parses a numeric setup field, or returns fallback when absent.
func (s *NameListSetup) Integer(key string, fallback script.Value) script.Value {
	if value, ok := s.Field(key); ok {
		return NameNumber(value)
	}
	return fallback
}

// FindNameList resolves a script-side list path relative to root. The path is
// CP932-normalized (separators outside double-byte characters, folded case);
// a missing .xtx falls back to the same-named .fxf.
func FindNameList(root, relative string, encode FilenameEncoder) string {
	name := normalizeCP932Path(relative)
	if name == "" {
		return ""
	}
	directory := root
	start := 0
	for {
		end := strings.IndexByte(name[start:], '/')
		if end < 0 {
			break
		}
		end += start
		directory = resource.FindDirectory(directory, name[start:end], encode)
		start = end + 1
	}
	basename := name[start:]
	path := resource.FindFile(directory, basename, encode)
	if path == "" && len(basename) >= 4 && basename[len(basename)-4:] == ".xtx" {
		path = resource.FindFile(directory, basename[:len(basename)-4]+".fxf", encode)
	}
	return path
}

type nameListError string

func (e nameListError) Error() string { return string(e) }

const errNameTokenTooLong = nameListError("Name list token exceeds CNameList limit")
