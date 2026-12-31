package session

import (
	"strings"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
)

// uiConfig preserves the bytes after the first separator. The reference's menu
// reader ignores @-prefixed fields and preserves spaces in labels and filenames.
func uiConfig(raw string) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.FieldsFunc(raw, func(c rune) bool { return c == '\r' || c == '\n' }) {
		line = strings.Trim(line, " \t")
		end := strings.IndexAny(line, " \t")
		if end <= 0 {
			continue
		}
		key := nnnruntime.AsciiLower(line[:end])
		if strings.IndexFunc(key, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_')
		}) >= 0 {
			continue
		}
		if _, exists := fields[key]; !exists {
			fields[key] = strings.TrimLeft(line[end:], " \t")
		}
	}
	return fields
}
