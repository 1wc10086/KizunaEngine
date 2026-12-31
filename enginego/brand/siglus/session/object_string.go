// SPDX-License-Identifier: MPL-2.0

package session

import (
	"math"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
)

type objectStringGlyph struct {
	character   rune
	x, y        float64
	size, color int32
}

type objectStringStyle struct {
	size, color        int32
	spacingX, spacingY int32
	lineCells          int64
	vertical           bool
}

// layoutObjectString mirrors C_elm_object's glyph list. Inline coordinates are
// in object pixels and stay separate from glyph drawing in the Flutter host.
func layoutObjectString(source string, style objectStringStyle) []objectStringGlyph {
	chars := []rune(norm.NFC.String(source))
	size, color := max(1, style.size), style.color
	var x, y float64
	var cells int64
	var glyphs []objectStringGlyph
	nextLine := func() {
		step := float64(size) + float64(style.spacingY)
		if style.vertical {
			x, y = x-step, 0
		} else {
			x, y = 0, y+step
		}
		cells = 0
	}
	for i := 0; i < len(chars); {
		ch := chars[i]
		i++
		switch {
		case ch == '\n':
			nextLine()
			continue
		case ch == '\r':
			continue
		case ch == '#' && i < len(chars):
			switch chars[i] {
			case '#':
				i++
			case 'D':
				i++
				nextLine()
				continue
			default:
				if value, end, ok := objectStringInteger(chars, i); ok && end < len(chars) {
					relative := chars[end] == 'R' && end+1 < len(chars) && (chars[end+1] == 'X' || chars[end+1] == 'Y')
					if relative {
						end++
					}
					switch chars[end] {
					case 'C':
						color = value
					case 'S':
						size = max(1, value)
					case 'X':
						if relative {
							x += float64(value)
						} else {
							x = float64(value)
						}
					case 'Y':
						if relative {
							y += float64(value)
						} else {
							y = float64(value)
						}
					default:
						end = -1
					}
					if end >= 0 {
						i = end + 1
						continue
					}
				}
			}
		}
		columns := objectStringColumns(ch)
		if style.lineCells > 0 && cells > 0 && cells+columns > style.lineCells {
			nextLine()
		}
		glyphs = append(glyphs, objectStringGlyph{ch, x, y, size, color})
		cells += columns
		if columns > 0 {
			advance := float64((int64(size)*columns+1)/2) + float64(style.spacingX)
			if style.vertical {
				y += advance
			} else {
				x += advance
			}
		}
	}
	return glyphs
}

func objectStringInteger(chars []rune, i int) (int32, int, bool) {
	sign := int64(1)
	if i < len(chars) && (chars[i] == '-' || chars[i] == '+') {
		if chars[i] == '-' {
			sign = -1
		}
		i++
	}
	start := i
	var value int64
	for i < len(chars) && chars[i] >= '0' && chars[i] <= '9' {
		value = min(int64(math.MaxInt32)+1, value*10+int64(chars[i]-'0'))
		i++
	}
	return int32(min(math.MaxInt32, max(math.MinInt32, value*sign))), i, i > start
}

func objectStringColumns(ch rune) int64 {
	if unicode.IsMark(ch) || unicode.IsControl(ch) || unicode.Is(unicode.Cf, ch) {
		return 0
	}
	switch width.LookupRune(ch).Kind() {
	case width.EastAsianFullwidth, width.EastAsianWide:
		return 2
	case width.EastAsianAmbiguous:
		if !unicode.IsLetter(ch) && !unicode.IsNumber(ch) {
			return 2
		}
	}
	return 1
}
