// Package textlayout ports SystemNNN's Android dialogue text layout to pure
// Go: inline message commands, the window/font configuration tables, and the
// per-line run geometry a text overlay needs.
//
// The package performs no drawing and no I/O. Input is already decoded
// Unicode text (the engine keeps the original CP932 bytes elsewhere). All
// offsets are rune (code point) offsets. The Java reference used UTF-16
// offsets because java.lang.String is UTF-16; for BMP text the two agree, and
// for supplementary characters a rune offset counts the character once where
// UTF-16 counted two code units.
package textlayout

import (
	"strings"
	"unicode/utf8"
)

// Annotation is one ruby (furigana) or emphasis command target.
//
// Start and End are rune offsets into Markup.Text; Label is the text between
// the command and its closing marker. The original
// DialogueMarkup.Annotation stored UTF-16 offsets for the same range.
type Annotation struct {
	Start    int
	End      int
	Label    string
	Emphasis bool
}

// LabelOffset maps a rune offset inside [Start,End) to a rune offset in Label.
//
// Ruby labels are spread proportionally over their base text, rounding to the
// nearest glyph: (preceding*labelLen + count/2) / count. Emphasis labels
// advance one label glyph per base glyph. Java also passed the body string
// because it had to convert UTF-16 offsets; rune offsets make that redundant.
func (a Annotation) LabelOffset(offset int) int {
	labelLen := utf8.RuneCountInString(a.Label)
	if offset <= a.Start {
		return 0
	}
	if offset >= a.End {
		return labelLen
	}
	preceding := offset - a.Start
	if a.Emphasis {
		// The parser only attaches emphasis when the label has exactly as
		// many glyphs as the base, but clamp defensively for hand-built data.
		if preceding > labelLen {
			return labelLen
		}
		return preceding
	}
	count := a.End - a.Start
	if count <= 0 || labelLen == 0 {
		return 0
	}
	at := (preceding*labelLen + count/2) / count
	if at > labelLen {
		at = labelLen
	}
	return at
}

// ColorRun is a [Start,End) rune range of visible text painted by the PC
// backlog color commands (#B/#U/... or their CP932 kanji equivalents).
type ColorRun struct {
	Start int
	End   int
	Color uint32
}

// Markup is a dialogue message after SystemNNN's inline commands were removed.
//
// Text is the visible body, GlyphCount counts Text runes excluding line
// separators (the PC reveal budget), Annotations and Colors keep the command
// metadata, and OmittedSymbol reports that a backlog decorative glyph (#猫)
// was dropped because the player cannot render it.
type Markup struct {
	Text          string
	GlyphCount    int
	Annotations   []Annotation
	Colors        []ColorRun
	OmittedSymbol bool
}

// PlainMarkup wraps text that contains no commands.
func PlainMarkup(text string) Markup {
	return newMarkup(text, nil, nil, false)
}

func newMarkup(text string, annotations []Annotation, colors []ColorRun, omittedSymbol bool) Markup {
	glyphs := 0
	for _, r := range text {
		if r != '\n' && r != '\r' {
			glyphs++
		}
	}
	return Markup{
		Text:          text,
		GlyphCount:    glyphs,
		Annotations:   annotations,
		Colors:        colors,
		OmittedSymbol: omittedSymbol,
	}
}

// OffsetForGlyphs converts a reveal budget in glyphs to a rune offset.
//
// Line separators take no reveal time, so they are skipped without spending
// budget. A budget at or beyond GlyphCount returns the full text length, and
// separators before the first visible glyph are consumed even for a zero
// budget, exactly like DialogueMarkup.offsetForGlyphs.
func (m Markup) OffsetForGlyphs(count int) int {
	if count >= m.GlyphCount {
		return utf8.RuneCountInString(m.Text)
	}
	offset := 0
	for _, r := range m.Text {
		if r != '\n' && r != '\r' {
			if count <= 0 {
				break
			}
			count--
		}
		offset++
	}
	return offset
}

// WithoutFinalLineBreak drops one trailing "\n" and then one trailing "\r".
//
// The Android player uses this for backlog rows so the final script newline
// does not produce an extra empty row. Note the order: "x\r\n" loses both,
// while "x\n\r" only loses the "\r".
func (m Markup) WithoutFinalLineBreak() Markup {
	runeEnd := utf8.RuneCountInString(m.Text)
	end := len(m.Text)
	if end > 0 && m.Text[end-1] == '\n' {
		end--
		runeEnd--
	}
	if end > 0 && m.Text[end-1] == '\r' {
		end--
		runeEnd--
	}
	return m.Slice(0, runeEnd)
}

// Slice returns the [start,end) rune range with annotations and colors
// clipped and rebased to the new origin.
//
// Java's substring throws on bad bounds; here out-of-range values are clamped
// so a malformed line range can never swallow or panic on text. Annotation
// labels are re-sliced through LabelOffset, which is what keeps the second
// half of a wrapped ruby attached to the right base glyphs.
func (m Markup) Slice(start, end int) Markup {
	runes := []rune(m.Text)
	if start < 0 {
		start = 0
	}
	if end > len(runes) {
		end = len(runes)
	}
	if end < start {
		end = start
	}
	if start == 0 && end == len(runes) {
		return m
	}
	spans := make([]Annotation, 0, len(m.Annotations))
	for _, annotation := range m.Annotations {
		first := max(start, annotation.Start)
		last := min(end, annotation.End)
		if first >= last {
			continue
		}
		labelStart := annotation.LabelOffset(first)
		labelEnd := annotation.LabelOffset(last)
		if labelStart < labelEnd {
			spans = append(spans, Annotation{
				Start:    first - start,
				End:      last - start,
				Label:    runeSlice(annotation.Label, labelStart, labelEnd),
				Emphasis: annotation.Emphasis,
			})
		}
	}
	kept := make([]ColorRun, 0, len(m.Colors))
	for _, color := range m.Colors {
		from := max(start, color.Start)
		to := min(end, color.End)
		if from < to {
			kept = append(kept, ColorRun{Start: from - start, End: to - start, Color: color.Color})
		}
	}
	return newMarkup(string(runes[start:end]), spans, kept, m.OmittedSymbol)
}

func runeSlice(s string, from, to int) string {
	runes := []rune(s)
	if from < 0 {
		from = 0
	}
	if to > len(runes) {
		to = len(runes)
	}
	if to <= from {
		return ""
	}
	return string(runes[from:to])
}

// MarkupStyle is the subset of game.ini / printmessage settings that controls
// ruby and emphasis parsing and drawing.
type MarkupStyle struct {
	// SingleByte is true when codeByte==1, switching commands from the CP932
	// full-width alphabet to ASCII.
	SingleByte bool
	// Enabled mirrors rubiFlag!=0; annotations are also suppressed when
	// Percent is zero.
	Enabled bool
	// Percent is the ruby font size percentage, clamped to 0..200.
	Percent int
	// OffsetY is the ruby baseline shift, clamped to -256..256.
	OffsetY int
	// Spacing is the extra gap between ruby glyphs, clamped to -64..64.
	Spacing int
	// Color is the ARGB ruby paint color (0xff000000 | R<<16 | G<<8 | B).
	Color uint32
}

// ParseMarkupStyle reads the ruby settings from a game config map.
func ParseMarkupStyle(game map[string]string) MarkupStyle {
	component := func(key string) uint32 {
		return uint32(Clamp(Number(game, key, 255), 0, 255))
	}
	return MarkupStyle{
		SingleByte: Number(game, "codeByte", 2) == 1,
		Enabled:    Number(game, "rubiFlag", 0) != 0,
		Percent:    Clamp(Number(game, "rubiPercent", 40), 0, 200),
		OffsetY:    Clamp(Number(game, "rubiDeltaY", 0), -256, 256),
		Spacing:    Clamp(Number(game, "rubiSukima", 1), -64, 64),
		Color:      0xff000000 | component("rubiColorR")<<16 | component("rubiColorG")<<8 | component("rubiColorB"),
	}
}

// Parse removes annotation commands from source using this style.
func (s MarkupStyle) Parse(source string) Markup {
	return parseMarkup(source, s.SingleByte, s.Enabled && s.Percent > 0, false)
}

// Backlog is Parse plus the original PC backlog commands: color tags and the
// #猫 decorative glyph.
func (s MarkupStyle) Backlog(source string) Markup {
	return parseMarkup(source, s.SingleByte, s.Enabled && s.Percent > 0, true)
}

// ParseMarkup removes ruby/emphasis commands from source.
//
// singleByte selects the one-byte command alphabet used when codeByte==1:
// '[' '.' ']' instead of the CP932 full-width '［' '強' '］'. When
// showAnnotations is false valid commands are still consumed, only the
// annotation records are dropped (rubiFlag off must not leak control codes
// into the body).
func ParseMarkup(source string, singleByte, showAnnotations bool) Markup {
	return parseMarkup(source, singleByte, showAnnotations, false)
}

// ParseMarkupBacklog is ParseMarkup with the PC backlog color and decorative
// glyph commands enabled.
func ParseMarkupBacklog(source string, singleByte, showAnnotations bool) Markup {
	return parseMarkup(source, singleByte, showAnnotations, true)
}

// colorTag maps a backlog color command to ARGB. Both the ASCII letter and
// the CP932 kanji spelling are accepted: #B/#黒, #U/#青, #R/#赤, #P/#紫,
// #G/#緑, #C/#水, #Y/#黄, #W/#白, #O/#橙. Zero means "not a color command".
func colorTag(tag rune) uint32 {
	switch tag {
	case 'B', '\u9ed2':
		return 0xff000000
	case 'U', '\u9752':
		return 0xff0000ff
	case 'R', '\u8d64':
		return 0xffff0000
	case 'P', '\u7d2b':
		return 0xffff00ff
	case 'G', '\u7dd1':
		return 0xff00ff00
	case 'C', '\u6c34':
		return 0xff00ffff
	case 'Y', '\u9ec4':
		return 0xffffff00
	case 'W', '\u767d':
		return 0xffffffff
	case 'O', '\u6a59':
		return 0xffff8000
	default:
		return 0
	}
}

// parseMarkup is the direct port of DialogueMarkup.parse.
//
// Command grammar (double-byte mode shown):
//
//	#［N ruby］  ruby for the preceding N glyphs on this line
//	#強 mark    emphasis for the preceding len(mark) glyphs
//	#］         close marker, always consumed
//	#B ... #O   backlog colors only (ASCII or kanji tag)
//	#猫         backlog decorative glyph, dropped and reported
//
// Anything that does not match stays literal: the '#' is appended and parsing
// continues one rune later, so malformed input is never swallowed.
func parseMarkup(source string, singleByte, showAnnotations, backlog bool) Markup {
	if strings.IndexByte(source, '#') < 0 {
		return PlainMarkup(source)
	}
	// CP932 (double-byte) mode uses full-width markers; codeByte==1 uses the
	// ASCII equivalents.
	ruby, emphasis, closeMarker, omitted := '［', '強', '］', '猫'
	if singleByte {
		ruby, emphasis, closeMarker, omitted = '[', '.', ']', 'c'
	}
	runes := []rune(source)
	visible := make([]rune, 0, len(runes))
	var spans []Annotation
	var colors []ColorRun
	var color uint32
	colorStart := 0
	omittedSymbol := false
	lineGlyphs, lineAnnotations := 0, 0
	for i := 0; i < len(runes); {
		character := runes[i]
		if character == '#' && i+1 < len(runes) {
			command := runes[i+1]
			var nextColor uint32
			if backlog {
				nextColor = colorTag(command)
			}
			if nextColor != 0 {
				// Colors only change the following text; an empty span is not
				// recorded so consecutive tags collapse to the last one.
				if color != 0 && len(visible) > colorStart {
					colors = append(colors, ColorRun{colorStart, len(visible), color})
				}
				color = nextColor
				colorStart = len(visible)
				i += 2
				continue
			}
			if backlog && command == omitted {
				omittedSymbol = true
				i += 2
				continue
			}
			if command == closeMarker {
				i += 2
				continue
			}
			if command == ruby || command == emphasis {
				marks := command == emphasis
				start := i + 2
				count := 0
				if !marks && start < len(runes) {
					digit := runes[start]
					start++
					// '１'..'９' subtract '0'; everything else is treated as
					// a full-width '０'..'９' and validated by the range check.
					if digit >= '1' && digit <= '9' {
						count = int(digit - '0')
					} else {
						count = int(digit - '０')
					}
				}
				if marks || (count >= 1 && count <= 9) {
					end := start
					labelGlyphs := 0
					// The label stops at its close marker, a script newline,
					// or 100 glyphs (the PC buffer limit).
					for end < len(runes) && labelGlyphs < 100 {
						next := runes[end]
						if next == closeMarker || next == '\n' || next == '\r' {
							break
						}
						end++
						labelGlyphs++
					}
					if labelGlyphs > 0 && labelGlyphs < 100 && end < len(runes) && runes[end] == closeMarker {
						baseGlyphs := labelGlyphs
						if !marks {
							baseGlyphs = count
						}
						// Annotations never cross a script newline and at
						// most 256 attach to one line. A rejected annotation
						// still consumes the command.
						if showAnnotations && baseGlyphs <= lineGlyphs && lineAnnotations < 256 {
							baseEnd := len(visible)
							baseStart := baseEnd - baseGlyphs
							if baseStart < 0 {
								baseStart = 0
							}
							spans = append(spans, Annotation{
								Start:    baseStart,
								End:      baseEnd,
								Label:    string(runes[start:end]),
								Emphasis: marks,
							})
							lineAnnotations++
						}
						i = end + 1
						continue
					}
				}
			}
		}
		visible = append(visible, character)
		if character == '\n' || character == '\r' {
			lineGlyphs = 0
			lineAnnotations = 0
		} else {
			lineGlyphs++
		}
		i++
	}
	if color != 0 && len(visible) > colorStart {
		colors = append(colors, ColorRun{colorStart, len(visible), color})
	}
	return newMarkup(string(visible), spans, colors, omittedSymbol)
}
