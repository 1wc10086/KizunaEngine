package stage

import (
	"fmt"
	"image"
	"strings"
	"unicode"

	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

// Line positions are retained at full length while typing. A newly revealed
// wide glyph must not change wrapping of text that is already visible.
type Line struct {
	Text       string
	X, Y       int
	Start, End int
}

func CellCount(text string) int {
	n := 0
	for _, r := range text {
		n += cells(r)
	}
	return n
}

func cells(r rune) int {
	switch {
	case unicode.Is(unicode.Mn, r):
		return 0
	case r <= 0x7f || r >= 0xff61 && r <= 0xff9f:
		return 1
	default:
		return 2
	}
}

// kinsokuHanging is the "may not begin a line" set of the native text loop:
// punctuation and small kana hang past the right margin instead of starting
// the next line. The shipped scripts rely on it for lines ending in 、。」。
var kinsokuHanging = map[rune]bool{
	'、': true, '。': true, '・': true, '？': true, '！': true, '々': true,
	'ー': true, '―': true, '～': true, '…': true, '」': true, '】': true,
	'－': true, 'ァ': true, 'ィ': true, 'ゥ': true, 'ェ': true, 'ォ': true,
}

// Wrap packs Japanese double-width and Latin single-width cells using the
// window's configured column count. CRLF is a single line break.
//
// The budget is measured in half-cells (one Latin glyph = 1, one full-width
// glyph = 2). Hanging punctuation raises the budget by one full-width cell so
// it may overflow the right margin; it must never begin a line.
func Wrap(text string, layout TextLayout) []Line {
	if text == "" || layout.Columns <= 0 || layout.Pitch.Y <= 0 {
		return nil
	}
	limit := 2 * layout.Columns
	origin := layout.Box.Min.Add(layout.Area.Min)
	var out []Line
	var b strings.Builder
	used, start, at := 0, 0, 0
	line := func() {
		out = append(out, Line{Text: b.String(), X: origin.X, Y: origin.Y + len(out)*layout.Pitch.Y, Start: start, End: at})
		b.Reset()
		used, start = 0, at
	}
	for _, r := range text {
		if r == '\r' {
			continue
		}
		if r == '\n' {
			line()
			continue
		}
		extra := 0
		if kinsokuHanging[r] {
			extra = 2
		}
		if used != 0 && used >= limit+extra {
			line()
		}
		b.WriteRune(r)
		used += cells(r)
		at++
	}
	if at > start {
		line()
	}
	return out
}

func Glyphs(s string) int {
	n := 0
	for _, r := range s {
		if r != '\r' && r != '\n' {
			n++
		}
	}
	return n
}

func prefix(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

func AddText(f *layers.Frame, text string, at image.Point, size int, color uint32) {
	if text == "" {
		return
	}
	f.Text = append(f.Text, core.TextRun{Text: text, X: int32(at.X), Y: int32(at.Y + size), Size: int32(size), Color: color})
}

// GlyphSize is the em size the message grid was authored for: one full-width
// cell is exactly Pitch.X wide, so a CJK face advances one cell per glyph.
// The value comes from the grid on purpose, not from FontSize: the shipped
// _CONFIG records store 18 there while their grids are 26x34, and 28 columns of
// 26px fill the 752px text area, which only holds if the face advances ~26px.
func (l TextLayout) GlyphSize() int {
	if l.Pitch.X <= 0 {
		return 0
	}
	return l.Pitch.X
}

// BaselineOffset converts a line's top edge to the alphabetic baseline the
// host expects. CJK faces sit ~0.88 em above the baseline (MS UI Gothic's own
// ascent ratio), so the baseline lands inside the row rather than on its bottom
// edge; a host handed the top edge would paint every line one leading low.
func (l TextLayout) BaselineOffset() int {
	size := l.GlyphSize()
	return int(float64(size)*0.88 + 0.5)
}

// cellAdvance is the horizontal advance of `half` half-cells (one Latin glyph
// is one half-cell, one full-width glyph two). Positions are computed per glyph
// instead of per line so the host's font metrics cannot change the native
// column grid: a proportional platform face at the same em size still lands on
// exactly the same x.
func (l TextLayout) cellAdvance(half int) int {
	if half <= 0 {
		return 0
	}
	return (l.Pitch.X*half + 1) / 2
}

// TextOrigin is the top-left of the first message row in engine pixels.
func (l TextLayout) TextOrigin() image.Point { return l.Box.Min.Add(l.Area.Min) }

// PaintMessage draws the dialogue exactly as the native routine does.
//
// Layout: the message art (SYS_TW, authored 1280x240) is blitted at
// Message.Box.Min and the text surface starts at Message.Box.Min +
// Message.Area.Min, with rows one Pitch.Y apart and columns one Pitch.X apart.
// The origin is not guessed: PURE_GODDESS and SORETUMA ship the same 26x34 /
// 28x4 grid at (272,80) inside a (0,480) window, and 28*26 = 728 fits 752.
//
// Narration (TW_SET 1) is the same layout with the window art suppressed: the
// scripts use it over full-screen CGs, and the original keeps the text in the
// window's own text area so line breaks never move. Using the backlog record
// there (the old port did) put the first line at y=660 and the rest off-screen,
// which is the garbled text position players saw.
func (c Config) PaintMessage(f *layers.Frame, speaker, text string, shown int, opacity byte) {
	layout := c.Message
	narration := c.TextMode == 1
	if !narration {
		window := layers.Sprite("SYS_TW", layout.Box.Min.X, layout.Box.Min.Y)
		window.W, window.H, window.Opacity = layout.Box.Dx(), layout.Box.Dy(), opacity
		f.Add(window)
	}
	size := layout.GlyphSize()
	if size <= 0 {
		return
	}
	baseline := layout.BaselineOffset()
	ink := uint32(0xffffffff)
	stroke, strokeColor := int32(0), uint32(0)
	if narration {
		// No window behind the text: the original draws an edge so white text
		// stays legible over a bright CG.
		stroke, strokeColor = 2, 0xcc000000
	}
	if speaker != "" {
		origin := layout.Box.Min
		if !c.NameInWindow {
			origin = origin.Add(c.NamePlate)
			f.Add(layers.Sprite("SYS_NP", origin.X, origin.Y))
		}
		at := origin.Add(c.NameText)
		AddRun(f, speaker, at.X, at.Y+baseline, size, ink, stroke, strokeColor)
	}
	for i, l := range Wrap(text, layout) {
		if i == layout.Rows || shown <= l.Start {
			break
		}
		visible := min(shown, l.End) - l.Start
		x := l.X
		for _, r := range l.Text {
			if visible <= 0 {
				break
			}
			half := cells(r)
			if half == 0 {
				// Combining marks attach to the previous glyph and consume no
				// cell; the host's shaping draws them with their base. They
				// still count as revealed so the typewriter position stays in
				// step with Wrap's rune count.
				visible--
				continue
			}
			AddRun(f, string(r), x, l.Y+baseline, size, ink, stroke, strokeColor)
			x += layout.cellAdvance(half)
			visible--
		}
	}
}

// AddRun appends one single-glyph text run. Runs are per glyph because the
// native renderer places every glyph on a fixed cell grid; a host drawing a
// whole line with its own advance drifts by (font advance - pitch) per
// character, which is what made long lines run past the window.
func AddRun(f *layers.Frame, text string, x, baselineY, size int, color uint32, stroke int32, strokeColor uint32) {
	if text == "" {
		return
	}
	f.Text = append(f.Text, core.TextRun{
		Text: text, X: int32(x), Y: int32(baselineY), Size: int32(size),
		Color: color, StrokeWidth: stroke, StrokeColor: strokeColor,
	})
}

// PaintWait draws the native click-wait strip. SYS_CLICKW is one horizontal
// sprite sheet of square cells (3480x58 = 60 cells of 58px in both installs)
// and one cell is shown per animation frame at the native 60 fps. The strip is
// anchored at Message.Box.Min + Waiting.Offset, inside the dialogue window;
// the cell count comes from the art, not from the two _CONFIG bytes there
// (those are the default text/auto speeds: 60/1 in one title, 7/10 in the other).
func (c Config) PaintWait(f *layers.Frame, art image.Point, frame int) {
	n := c.WaitFrames(art)
	if n <= 0 || art.Y <= 0 || art.X < n {
		return
	}
	cell := art.X / n
	x := (frame % n) * cell
	at := c.Message.Box.Min.Add(c.Waiting.Offset)
	f.Add(layers.Piece("SYS_CLICKW", image.Rect(x, 0, x+cell, art.Y), at.X, at.Y))
}

// WaitFrames reports how many cells the wait sheet holds: the sheet is a
// horizontal run of squares, so width/height is the count. Odd art falls back
// to the configured count so a truncated sheet still animates.
func (c Config) WaitFrames(art image.Point) int {
	if art.Y > 0 && art.X > 0 && art.X%art.Y == 0 {
		if n := art.X / art.Y; n > 0 && n <= 256 {
			return n
		}
	}
	return c.Waiting.Frames
}

type QuickButton struct {
	Index int
	Rect  image.Rectangle
}

func QuickAsset(index int, variant byte) string {
	return fmt.Sprintf("SYS_QB%02d%c", index+1, variant)
}

// Use the configured anchor and the actual image size, not a shared touch
// grid. Editions omit different numbered buttons but keep their positions.
func (c Config) QuickRects(size func(string) (image.Point, bool)) []QuickButton {
	var out []QuickButton
	for index, at := range c.QuickButtons {
		if wh, ok := size(QuickAsset(index, 'A')); ok && wh.X > 0 && wh.Y > 0 {
			if c.QuickRelative {
				at = at.Add(c.Message.Box.Min)
			}
			out = append(out, QuickButton{Index: index, Rect: image.Rectangle{Min: at, Max: at.Add(wh)}})
		}
	}
	return out
}
