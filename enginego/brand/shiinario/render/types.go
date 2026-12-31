package render

// Color is the engine's 0x00BBGGRR colour word: the low byte is red, the
// middle byte green and bits 16-23 blue. This is the order the scripting
// opcodes pass to FillRect, Ellipse and the rule/tint effects.
type Color uint32

// RGB builds a Color from components in the conventional order.
func RGB(r, g, b byte) Color {
	return Color(uint32(r) | uint32(g)<<8 | uint32(b)<<16)
}

// Red returns the low byte of the colour word.
func (c Color) Red() byte { return byte(c) }

// Green returns bits 8-15.
func (c Color) Green() byte { return byte(c >> 8) }

// Blue returns bits 16-23.
func (c Color) Blue() byte { return byte(c >> 16) }

// Alpha returns bits 24-31, which the engine's fills normally leave zero.
func (c Color) Alpha() byte { return byte(c >> 24) }

// Rect is a half-open rectangle: columns [L,R) and rows [T,B). It matches the
// engine's ScreenArea and its r/l/FUN_00417790 clipping.
type Rect struct {
	L, T, R, B int
}

// RectOf builds a rectangle from its origin and size.
func RectOf(x, y, w, h int) Rect { return Rect{L: x, T: y, R: x + w, B: y + h} }

// IsEmpty reports whether the rectangle contains no pixels.
func (r Rect) IsEmpty() bool { return r.R <= r.L || r.B <= r.T }

// Width returns R-L.
func (r Rect) Width() int { return r.R - r.L }

// Height returns B-T.
func (r Rect) Height() int { return r.B - r.T }

// Clip limits the rectangle to the half-open box (0,0)-(width,height).
func (r Rect) Clip(width, height int) Rect {
	return Rect{L: max(r.L, 0), T: max(r.T, 0), R: min(r.R, width), B: min(r.B, height)}
}

// Intersect returns the common part of two rectangles.
func (r Rect) Intersect(other Rect) Rect {
	return Rect{L: max(r.L, other.L), T: max(r.T, other.T), R: min(r.R, other.R), B: min(r.B, other.B)}
}

// Union returns the smallest rectangle containing both.
func (r Rect) Union(other Rect) Rect {
	if r.IsEmpty() {
		return other
	}
	if other.IsEmpty() {
		return r
	}
	return Rect{L: min(r.L, other.L), T: min(r.T, other.T), R: max(r.R, other.R), B: max(r.B, other.B)}
}

// Translate moves the rectangle.
func (r Rect) Translate(dx, dy int) Rect { return Rect{L: r.L + dx, T: r.T + dy, R: r.R + dx, B: r.B + dy} }

// Contains reports whether (x,y) is inside the half-open rectangle.
func (r Rect) Contains(x, y int) bool { return x >= r.L && x < r.R && y >= r.T && y < r.B }

// DirtyRegion keeps the rectangle union and, optionally, each rectangle the
// engine invalidated separately (m_invalid in ScnVm.Paint.cpp). The union is
// what TakeChangedArea reports; the list lets a host upload tighter bands.
//
// Rectangles are appended to a caller-reusable slice. Reset keeps that
// capacity, so a steady frame loop does not allocate after the first frame.
type DirtyRegion struct {
	Bounds Rect
	rects  []Rect
}

// Mark adds a rectangle.
func (d *DirtyRegion) Mark(r Rect) {
	if r.IsEmpty() {
		return
	}
	d.Bounds = d.Bounds.Union(r)
	d.rects = append(d.rects, r)
}

// MarkList adds each rectangle in rs.
func (d *DirtyRegion) MarkList(rs []Rect) {
	for _, r := range rs {
		d.Mark(r)
	}
}

// BoundsClip returns the union clipped to the given surface size.
func (d *DirtyRegion) BoundsClip(width, height int) Rect { return d.Bounds.Clip(width, height) }

// Rects returns the invalidated rectangles without clipping. The slice is
// owned by DirtyRegion and is valid until the next Mark or Reset.
func (d *DirtyRegion) Rects() []Rect { return d.rects }

// IsEmpty reports whether nothing has been marked.
func (d *DirtyRegion) IsEmpty() bool { return d.Bounds.IsEmpty() }

// Reset drops both the union and the rectangles but keeps their capacity.
func (d *DirtyRegion) Reset() {
	d.Bounds = Rect{}
	d.rects = d.rects[:0]
}

// TakeChangedArea returns the clipped union and resets the region, matching
// ScnVm::TakeChangedArea.
func (d *DirtyRegion) TakeChangedArea(width, height int) Rect {
	area := d.BoundsClip(width, height)
	d.Reset()
	return area
}

// Pen is the solid pen used by the shapes GDI draws. Style follows the
// Windows constants: 0 PS_SOLID, 5 PS_NULL, 6 PS_INSIDEFRAME (the styles the
// scripts use).
type Pen struct {
	Style int
	Width int
	Color Color
}

// Pen styles accepted by Ellipse.
const (
	PenSolid        = 0
	PenNull         = 5
	PenInsideFrame  = 6
)

// TextAlign is the horizontal alignment of a text record.
type TextAlign uint8

const (
	TextAlignLeft TextAlign = iota
	TextAlignCenter
	TextAlignRight
)

// FontRef names a font and the style flags the script selected. The Flutter
// host resolves the actual font asset.
type FontRef struct {
	Name   string
	Size   int
	Bold   bool
	Italic bool
}

// TextRecord is a semantic piece of text. Pixels never contain glyphs; the
// Flutter host draws these records in order after compositing. X/Y are in the
// owning surface's coordinate system; Color is 0x00BBGGRR.
type TextRecord struct {
	X, Y   int
	Text   string
	Font   FontRef
	Color  Color
	Align  TextAlign
	Clip   *Rect
	Scale  float64
}
