package textlayout

// GlyphMetrics supplies the font measurements used for laying out one
// message. All values are in the same pixel unit as the emitted Layout.
//
// Advance is called once per rune on the hot path, so implementations should
// be cheap and allocation-free.
type GlyphMetrics interface {
	// Advance returns the horizontal advance of r in pixels.
	Advance(r rune) int
	// LineHeight is the row height in pixels.
	LineHeight() int
	// Ascent is the distance from a line's top to its baseline in pixels
	// (positive, unlike Android's Paint.ascent()).
	Ascent() int
}

// Style is the resolved drawing style of one Run.
//
// Color is ARGB (0xAARRGGBB), the same encoding as Android's Color and
// Flutter's Color. RubyText is the ruby or emphasis label attached to the
// run's base text; the renderer draws it above the baseline by RubyOffsetY
// using the MarkupStyle color. Outline and Bold apply to the body text.
type Style struct {
	FontSize    int
	Color       uint32
	Outline     bool
	Bold        bool
	Ruby        bool
	RubyText    string
	RubyOffsetY int
	Emphasis    bool
}

// Run is a maximal span of text sharing one Style.
//
// X is the pen position from the line's left edge and Y is the baseline,
// measured from the top of the Layout.
type Run struct {
	Text  string
	X     int
	Y     int
	Style Style
}

// Line is one laid-out row.
//
// Runs are ordered left to right. Width is the full advance of the row
// (including text hidden by a reveal cut, matching an Android Layout), Height
// is the row height, and Baseline is the baseline measured from the top of the
// Layout.
type Line struct {
	Runs     []Run
	Height   int
	Baseline int
	Width    int
}

// Layout is the complete geometry for one message.
//
// Lines stack from y=0 in order. Markup keeps the parsed annotations and
// colors so an overlay can draw them without parsing again, and Style keeps
// the ruby settings used. Reveal is the rune offset where output was cut for
// the typewriter effect; it equals the text rune length when everything is
// shown.
type Layout struct {
	Lines  []Line
	Width  int
	Height int
	Reveal int
	Markup Markup
	Style  MarkupStyle
}

// Options configures Build.
//
// The zero value is usable: no wrapping, font size 0, transparent black text,
// everything revealed. MaxWidth <= 0 disables wrapping (explicit line breaks
// still apply). Reveal > 0 limits the output to that many glyphs, where line
// separators do not count; Reveal <= 0 shows the whole message.
type Options struct {
	MaxWidth    int
	FontSize    int
	Color       uint32
	Outline     bool
	Bold        bool
	Reveal      int
	MarkupStyle MarkupStyle
}

// BuildText parses text with style and lays it out.
func BuildText(text string, metrics GlyphMetrics, style MarkupStyle, options Options) Layout {
	options.MarkupStyle = style
	return Build(style.Parse(text), metrics, options)
}

// Build lays out a parsed message.
//
// Wrapping is greedy and width-based: it prefers the last ASCII space on the
// row and otherwise breaks between runes (CJK-style). It approximates
// Android's TextView break strategy; kinsoku rules and grapheme clustering are
// not applied. Ruby and emphasis annotations never change body wrapping, just
// like DialogueTextView.drawRuby.
func Build(markup Markup, metrics GlyphMetrics, options Options) Layout {
	text := markup.Text
	runes := make([]rune, 0, len(text))
	byteOffsets := make([]int, 0, len(text)+1)
	for i, r := range text {
		runes = append(runes, r)
		byteOffsets = append(byteOffsets, i)
	}
	byteOffsets = append(byteOffsets, len(text))
	n := len(runes)

	// Prefix advances allow O(1) width queries for any rune range.
	prefix := make([]int, n+1)
	for i, r := range runes {
		advance := 0
		if r != '\n' && r != '\r' {
			advance = metrics.Advance(r)
		}
		prefix[i+1] = prefix[i] + advance
	}

	lineHeight := metrics.LineHeight()
	if lineHeight < 0 {
		lineHeight = 0
	}
	ascent := Clamp(metrics.Ascent(), 0, lineHeight)

	// Resolve which annotation owns each rune. Later annotations win because
	// the Android view draws them in order and the last paint is on top.
	annotations := markup.Annotations
	var annotationAt []int32
	var labels [][]rune
	if len(annotations) > 0 {
		annotationAt = make([]int32, n)
		for i := range annotationAt {
			annotationAt[i] = -1
		}
		for index, annotation := range annotations {
			start, end := annotation.Start, annotation.End
			if start < 0 {
				start = 0
			}
			if end > n {
				end = n
			}
			for k := start; k < end; k++ {
				annotationAt[k] = int32(index)
			}
		}
		labels = make([][]rune, len(annotations))
		for i, annotation := range annotations {
			labels[i] = []rune(annotation.Label)
		}
	}

	revealOffset := n
	if options.Reveal > 0 && options.Reveal < markup.GlyphCount {
		revealOffset = markup.OffsetForGlyphs(options.Reveal)
	}

	result := Layout{
		Markup: markup,
		Style:  options.MarkupStyle,
		Reveal: revealOffset,
	}
	colorAt := 0
	top := 0
	widest := 0
	for _, row := range wrapLines(runes, prefix, options.MaxWidth) {
		line := Line{
			Height:   lineHeight,
			Baseline: top + ascent,
			Width:    prefix[row.end] - prefix[row.start],
		}
		widest = max(widest, line.Width)
		limit := min(row.end, revealOffset)
		if row.start < limit {
			colorFor := func(k int) uint32 {
				for colorAt < len(markup.Colors) && k >= markup.Colors[colorAt].End {
					colorAt++
				}
				if colorAt < len(markup.Colors) && k >= markup.Colors[colorAt].Start {
					return markup.Colors[colorAt].Color
				}
				return options.Color
			}
			annotationFor := func(k int) int32 {
				if annotationAt == nil {
					return -1
				}
				return annotationAt[k]
			}
			runs := make([]Run, 0, 4)
			for k := row.start; k < limit; {
				color := colorFor(k)
				annotationIndex := annotationFor(k)
				groupStart := k
				k++
				for k < limit && colorFor(k) == color && annotationFor(k) == annotationIndex {
					k++
				}
				groupEnd := k
				style := Style{
					FontSize: options.FontSize,
					Color:    color,
					Outline:  options.Outline,
					Bold:     options.Bold,
				}
				if annotationIndex >= 0 {
					annotation := annotations[annotationIndex]
					style.Ruby = !annotation.Emphasis
					style.Emphasis = annotation.Emphasis
					style.RubyOffsetY = options.MarkupStyle.OffsetY
					label := labels[annotationIndex]
					labelStart := annotation.LabelOffset(groupStart)
					labelEnd := annotation.LabelOffset(groupEnd)
					labelStart = min(labelStart, len(label))
					labelEnd = min(labelEnd, len(label))
					if labelStart < labelEnd {
						style.RubyText = string(label[labelStart:labelEnd])
					}
				}
				runs = append(runs, Run{
					Text:  text[byteOffsets[groupStart]:byteOffsets[groupEnd]],
					X:     prefix[groupStart] - prefix[row.start],
					Y:     line.Baseline,
					Style: style,
				})
			}
			line.Runs = runs
		}
		result.Lines = append(result.Lines, line)
		top += lineHeight
	}
	result.Width = widest
	result.Height = top
	return result
}

// lineRange is a [start,end) rune range of one row.
type lineRange struct {
	start int
	end   int
}

// wrapLines splits text into rows. Explicit "\n", "\r" and "\r\n" always
// break; when maxWidth > 0 an overflowing row breaks after its last ASCII
// space, or before the current rune when there is none. Every row gets at
// least one rune, so a width smaller than one glyph still makes progress.
func wrapLines(runes []rune, prefix []int, maxWidth int) []lineRange {
	lines := make([]lineRange, 0, len(runes)/8+1)
	lineStart := 0
	lastSpace := -1
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == '\n' || r == '\r' {
			lines = append(lines, lineRange{lineStart, i})
			if r == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			i++
			lineStart = i
			lastSpace = -1
			continue
		}
		if maxWidth > 0 && i > lineStart && prefix[i+1]-prefix[lineStart] > maxWidth {
			breakAt := i
			if lastSpace >= lineStart {
				breakAt = lastSpace + 1
			}
			if breakAt <= lineStart {
				breakAt = i
			}
			lines = append(lines, lineRange{lineStart, breakAt})
			lineStart = breakAt
			lastSpace = -1
			continue
		}
		if r == ' ' {
			lastSpace = i
		}
		i++
	}
	lines = append(lines, lineRange{lineStart, len(runes)})
	return lines
}
