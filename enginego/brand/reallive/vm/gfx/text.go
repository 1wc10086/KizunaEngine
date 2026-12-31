package gfx

// Text layout and draw data for text objects.
//
// The Rust reference rasterises glyphs (render_text_object -> Surface) with
// its built-in font. gfx has no font set, so the same layout is emitted as
// draw data (TextDraw) and the host draws the glyphs.

import (
	"strconv"

	"kizuna/enginego/brand/reallive/format"
)

// textItem is one laid-out character with its position, size and palette
// index.
type textItem struct {
	char   rune
	x, y   int32
	size   int32
	colour int32
}

// layoutText walks the text-object control syntax (#c, #d, #s, #x, #y, ##)
// and places every character, wrapping at CharCount full-width cells.
func layoutText(params *TextParams) []textItem {
	baseSize := max32(params.Size, 1)
	size := baseSize
	colour := max32(params.Colour, 0)
	x, y := int32(0), int32(0)
	onLine := int32(0)
	chars := []rune(params.Text)
	items := make([]textItem, 0, len(chars))
	readNumber := func(index *int) (int32, bool) {
		start := *index
		end := start
		if end < len(chars) && chars[end] == '-' {
			end++
		}
		for end < len(chars) && chars[end] >= '0' && chars[end] <= '9' {
			end++
		}
		value, err := strconv.ParseInt(string(chars[start:end]), 10, 32)
		if err != nil {
			return 0, false
		}
		*index = end
		return int32(value), true
	}
	lineHeight := func(size int32) int32 { return size + params.YSpace }
	for i := 0; i < len(chars); {
		c := chars[i]
		if c == '#' && i+1 < len(chars) {
			next := chars[i+1]
			if next >= 'A' && next <= 'Z' {
				next += 'a' - 'A'
			}
			switch next {
			case '#':
				i += 2
				continue
			case 'd':
				i += 2
				x = 0
				y += lineHeight(size)
				onLine = 0
				continue
			case 'c':
				i += 2
				if value, ok := readNumber(&i); ok {
					colour = max32(value, 0)
				} else {
					colour = max32(params.Colour, 0)
				}
				continue
			case 's':
				i += 2
				if value, ok := readNumber(&i); ok {
					size = max32(value, 1)
				} else {
					size = baseSize
				}
				continue
			case 'x':
				i += 2
				if value, ok := readNumber(&i); ok {
					x = value
				} else {
					x = 0
				}
				continue
			case 'y':
				i += 2
				if value, ok := readNumber(&i); ok {
					y = value
				} else {
					y = 0
				}
				continue
			}
		}
		cells := int32(format.CellWidth(c))
		width := cells * size / 2
		// CharCount is measured in full-width characters.
		if params.CharCount > 0 && onLine > 0 && onLine+cells > params.CharCount*2 {
			x = 0
			y += lineHeight(size)
			onLine = 0
		}
		items = append(items, textItem{char: c, x: x, y: y, size: size, colour: colour})
		x += width + params.XSpace
		onLine += cells
		i++
	}
	return items
}

// textLayoutSize is the bitmap size render_text_object would produce: the
// furthest extent of the placed characters plus room for a shadow and a
// 2-pixel margin.
func textLayoutSize(items []textItem, params *TextParams) (int32, int32) {
	shadow := int32(0)
	if params.Shadow >= 0 {
		shadow = 1
	}
	width := int32(0)
	height := int32(0)
	for _, item := range items {
		if w := item.x + int32(format.CellWidth(item.char))*item.size/2; w > width {
			width = w
		}
		if h := item.y + item.size; h > height {
			height = h
		}
	}
	return max32(width+shadow+2, 1), max32(height+shadow+2, 1)
}

// textDimensions is the laid-out size of a text object.
func textDimensions(params *TextParams) (int32, int32) {
	return textLayoutSize(layoutText(params), params)
}

// TextRun is one character of a text object with its position and style.
type TextRun struct {
	Char   rune
	X, Y   int32
	Size   int32
	Colour [3]uint8
}

// TextDraw is the draw data of a text object: the runs to draw, the laid-out
// size and the placement/style the object gives them. It replaces the Rust
// render_text_object's rasterised glyph surface.
type TextDraw struct {
	Runs   []TextRun
	Width  int32
	Height int32
	// X and Y are the object's position on screen.
	X, Y int32
	// ScaleX and ScaleY include the object's and its parent's scaling.
	ScaleX, ScaleY float64
	// Rotation is clockwise, in degrees.
	Rotation float64
	Alpha    int32
	Shadow   bool
	// ShadowColour is the palette colour of the shadow (zero without one).
	ShadowColour [3]uint8
}

// RenderTextObject lays out a text object and returns its draw data. The
// control syntax and wrapping are the same as textDimensions.
func RenderTextObject(params *TextParams, colours [][3]uint8) TextDraw {
	items := layoutText(params)
	colourOf := func(index int32) [3]uint8 {
		if index >= 0 && int(index) < len(colours) {
			return colours[index]
		}
		return [3]uint8{255, 255, 255}
	}
	width, height := textLayoutSize(items, params)
	draw := TextDraw{
		Runs:   make([]TextRun, 0, len(items)),
		Width:  width,
		Height: height,
		ScaleX: 1,
		ScaleY: 1,
		Alpha:  255,
		Shadow: params.Shadow >= 0,
	}
	if draw.Shadow {
		draw.ShadowColour = colourOf(params.Shadow)
	}
	for _, item := range items {
		draw.Runs = append(draw.Runs, TextRun{
			Char:   item.char,
			X:      item.x,
			Y:      item.y,
			Size:   item.size,
			Colour: colourOf(item.colour),
		})
	}
	return draw
}
