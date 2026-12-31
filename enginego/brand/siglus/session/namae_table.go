// SPDX-License-Identifier: MPL-2.0

package session

import (
	"strings"

	"kizuna/enginego/brand/siglus/format"
)

type namaeTemplate struct {
	display                              string
	colorMode                            int32
	textColor, shadowColor, outlineColor int32
}

func findNamaeTemplate(cfg *format.GameexeConfig, source string) (namaeTemplate, bool) {
	if cfg == nil || source == "" {
		return namaeTemplate{}, false
	}
	for _, entry := range cfg.Entries {
		if entry.Key != "NAMAE" {
			continue
		}
		fields := splitNamaeFields(entry.Value)
		if len(fields) < 5 || strings.Trim(fields[0], `"`) != source {
			continue
		}
		// Unlike ordinary INI keys, this is an ordered mapping table: the
		// first matching source wins. Empty columns keep their position.
		template := namaeTemplate{
			display:   strings.Trim(fields[1], `"`),
			textColor: -1, shadowColor: -1, outlineColor: -1,
		}
		numbers := []*int32{&template.colorMode, &template.textColor, &template.shadowColor, &template.outlineColor}
		for i, field := range fields[2:min(6, len(fields))] {
			if n, ok := parseTableNumber(field); ok {
				*numbers[i] = int32(n)
			}
		}
		return template, true
	}
	return namaeTemplate{}, false
}

func splitNamaeFields(raw string) []string {
	var fields []string
	depth, start := 0, 0
	quoted := false
	for i, ch := range raw {
		if ch == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		switch ch {
		case '(':
			depth++
		case ')':
			depth = max(0, depth-1)
		case ',':
			if depth == 0 {
				fields = append(fields, strings.TrimSpace(raw[start:i]))
				start = i + 1
			}
		}
	}
	if last := strings.TrimSpace(raw[start:]); last != "" {
		fields = append(fields, last)
	}
	return fields
}
