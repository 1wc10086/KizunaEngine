package textlayout

import (
	"strconv"
	"strings"
)

// ParseNamePalette decodes namecol.xtx (or the XOR'd namecol.fxf after the
// caller decrypts and decodes it).
//
// Each row is "name... R G B". Rows shorter than four fields, rows starting
// with '@' or "//", and rows whose last three fields are not integers are
// ignored. The first color for a name wins, matching DialogueStyle.load.
func ParseNamePalette(text string) map[string]uint32 {
	palette := make(map[string]uint32)
	rows := strings.FieldsFunc(text, func(r rune) bool {
		return r == '\r' || r == '\n'
	})
	for _, row := range rows {
		fields := strings.Fields(row)
		if len(fields) < 4 || strings.HasPrefix(fields[0], "@") || strings.HasPrefix(fields[0], "//") {
			continue
		}
		at := len(fields) - 3
		var name strings.Builder
		name.WriteString(fields[0])
		for i := 1; i < at; i++ {
			name.WriteByte(' ')
			name.WriteString(fields[i])
		}
		r, errR := strconv.Atoi(fields[at])
		g, errG := strconv.Atoi(fields[at+1])
		b, errB := strconv.Atoi(fields[at+2])
		if errR != nil || errG != nil || errB != nil {
			continue
		}
		key := name.String()
		if _, exists := palette[key]; exists {
			continue
		}
		palette[key] = 0xff000000 | uint32(r&255)<<16 | uint32(g&255)<<8 | uint32(b&255)
	}
	return palette
}
