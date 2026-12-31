package vm

import "kizuna/enginego/brand/softpal/gfx"

// FontSystem is the PAL font state. Glyph rasterization is the host's job;
// the VM keeps the selected font type, size and effect flags so text layout
// and script queries (font size, text width) stay engine-side.
type FontSystem struct {
	// Type is the PAL font type (0/2/3 TrueType faces, 4 bitmap DAT font).
	Type int32
	Registered bool
	BitmapRevision uint32
	bitmap *gfx.BitmapFont
	outline *gfx.OutlineFont
	// Size is the body font size in logical pixels.
	Size int32
	// Effect is the outline/shadow mode.
	Effect int32
	// AddName/ExName are the configured font resource names.
	AddName string
	ExName  string
	// LinePitch is the extra leading between wrapped lines.
	LinePitch int32
}

func newFontSystem() FontSystem {
	return FontSystem{Type: 0, Size: 28, LinePitch: 0}
}

// Bitmap returns the configured PAL bitmap only when the active font type
// and every glyph in the run can use it. A mixed run keeps one layout path.
func (f *FontSystem) Bitmap(text string, size int32) *gfx.BitmapFont {
	if f.Type != 4 || f.bitmap == nil {
		return nil
	}
	for _, ch := range text {
		if ch == ' ' || ch == '\u3000' {
			continue
		}
		if _, ok := f.bitmap.Glyph(ch, size, f.Registered, false); !ok {
			return nil
		}
	}
	return f.bitmap
}

func (f *FontSystem) Measure(text string) int32 {
	bitmap := f.Bitmap(text, f.Size)
	var width int32
	for _, ch := range text {
		width = satAdd32(width, f.GlyphAdvance(bitmap, ch, f.Size))
	}
	return width
}

func (f *FontSystem) GlyphAdvance(bitmap *gfx.BitmapFont, ch rune, size int32) int32 {
	if ch == ' ' {
		return size / 2
	}
	if ch == '\u3000' {
		return size
	}
	if bitmap != nil {
		if glyph, ok := bitmap.Glyph(ch, size, f.Registered, false); ok {
			return glyph.Advance
		}
	}
	if advance, ok := f.outline.Advance(ch,size); ok {
		return advance
	}
	if ch < 0x80 {
		return size / 2
	}
	return size
}

// dispatchFontExt handles font-related category 9 entries. Implemented in
// font_ext.go.
func (m *Machine) dispatchFontExt(index uint16, a *Assets) (Outcome, bool) {
	return m.fontExt(index, a)
}
