package text

import "strings"

// wideKana is the two-byte font form of half-width katakana 0xff61..0xff9f,
// in code-point order. It is copied verbatim from the original NAMEINPUT
// behaviour: the game expands a typed key in two-byte font mode.
const wideKana = "。「」、・ヲァィゥェォャュョッーアイウエオカキクケコサシスセソ" +
	"タチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワン゛゜"

// wideKanaRunes is wideKana indexed by code point; the string is BMP-only so
// rune and UTF-16 char indices agree.
var wideKanaRunes = []rune(wideKana)

// FullWidthName applies the NAMEINPUT full-width expansion for ASCII and
// half-width katakana keys. Other characters pass through unchanged.
func FullWidthName(value string) string {
	var converted strings.Builder
	converted.Grow(len(value))
	for _, ch := range value {
		switch ch {
		case ' ':
			converted.WriteRune('　')
		case '"':
			converted.WriteRune('”')
		case '\'':
			converted.WriteRune('’')
		case '\\':
			converted.WriteRune('￥')
		case '`':
			converted.WriteRune('‘')
		default:
			switch {
			case ch >= 0x21 && ch <= 0x7e:
				converted.WriteRune(ch + 0xfee0)
			case ch >= 0xff61 && ch <= 0xff9f:
				converted.WriteRune(wideKanaRunes[ch-0xff61])
			default:
				converted.WriteRune(ch)
			}
		}
	}
	return converted.String()
}
