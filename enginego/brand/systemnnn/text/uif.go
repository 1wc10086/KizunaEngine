package text

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// maxUIFBytes is the UIF configuration limit from the Android reference.
const maxUIFBytes = 1024 * 1024

// parseSubstitutions reads the optional UIF JSON configuration. Only
// character_substitution is interpreted; other injector options are parsed but
// ignored as text rules. A nil config yields an empty table.
func parseSubstitutions(config []byte) (map[rune]rune, error) {
	table := make(map[rune]rune)
	if config == nil {
		return table, nil
	}
	if len(config) > maxUIFBytes {
		return nil, errors.New("UIF text configuration exceeds limit")
	}
	// Java decodes with a reporting UTF-8 decoder; encoding/json would
	// silently replace malformed bytes with U+FFFD, so validate first.
	if !utf8.Valid(config) {
		return nil, errors.New("UIF configuration is not valid UTF-8")
	}
	// The reference JSON reader skips a leading BOM itself; encoding/json
	// does not, so strip exactly one UTF-8 BOM.
	config = bytes.TrimPrefix(config, []byte{0xef, 0xbb, 0xbf})
	var root any
	decoder := json.NewDecoder(bytes.NewReader(config))
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("Invalid UIF JSON: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("Invalid UIF JSON: trailing content")
	}
	object, ok := root.(map[string]any)
	if !ok {
		return nil, errors.New("UIF configuration must be a JSON object")
	}
	sectionValue := object["character_substitution"]
	if sectionValue == nil {
		return table, nil
	}
	section, ok := sectionValue.(map[string]any)
	if !ok {
		return nil, errors.New("Invalid UIF character_substitution object")
	}
	var enabled bool
	if enabledValue := section["enable"]; enabledValue != nil {
		flag, ok := enabledValue.(bool)
		if !ok {
			return nil, errors.New("Invalid UIF substitution enable flag")
		}
		enabled = flag
	}
	if !enabled {
		return table, nil
	}
	source, okSource := section["source_characters"].(string)
	target, okTarget := section["target_characters"].(string)
	if !okSource || !okTarget {
		return nil, errors.New("Missing UIF character substitution strings")
	}
	from, err := substitutionCodePoints(source)
	if err != nil {
		return nil, err
	}
	to, err := substitutionCodePoints(target)
	if err != nil {
		return nil, err
	}
	if len(from) != len(to) {
		return nil, errors.New("UIF character substitution lengths differ")
	}
	for index := range from {
		if _, duplicate := table[from[index]]; duplicate {
			return nil, errors.New("Duplicate UIF source character")
		}
		table[from[index]] = to[index]
	}
	return table, nil
}

// substitutionCodePoints splits text into code points and rejects NUL and
// surrogate values, which cannot appear in valid UTF-8 but can arrive through
// JSON escapes.
func substitutionCodePoints(text string) ([]rune, error) {
	result := make([]rune, 0, utf8.RuneCountInString(text))
	for _, point := range text {
		if point == 0 || (point >= 0xd800 && point <= 0xdfff) {
			return nil, errors.New("Invalid UIF substitution character")
		}
		result = append(result, point)
	}
	return result, nil
}
