package textops

import (
	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/brand/shiinario/render"
)

func textColor(r, g, b byte) uint32 {
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// paintCharacter follows DrawWithEffects: restore the saved background,
// offer the script callback its veto, then draw shadow, edges and foreground.
func (s *State) paintCharacter(rec *record, ch []byte, cells, surface int) {
	if s.charKind(rec, ch) == gaiji.End {
		return
	}
	style := rec
	if rec.inRuby && rec.ruby != nil {
		style = rec.ruby
	}
	x, y := rec.x, rec.y
	width, height := s.fixedOr(style, ch, cells)
	box := render.RectOf(x, y, max(width, 1), max(height, 1))
	glyph, known := s.characterGlyph(style, ch)
	if known {
		box = box.Union(render.RectOf(x+glyph.mask.Left, y+glyph.mask.Top, glyph.mask.Width, glyph.mask.Height))
	}
	effects := style.effects
	if effects&1 != 0 {
		box = box.Union(box.Translate(style.shadowX, style.shadowY))
	}
	ex, ey := max(0, min(style.edgeX, 32)), max(0, min(style.edgeY, 32))
	if effects&0xDFE != 0 {
		box = render.Rect{L: box.L-ex, T: box.T-ey, R: box.R+ex, B: box.B+ey}
	}
	var skip int32
	if rec.beforeChar != -1 {
		skip = s.runTextCallback(rec, rec.beforeChar)
	}
	if skip&2 == 0 && style.backSurface != -1 {
		s.m.RestoreGlyphBackground(surface, style.backSurface, box)
	}
	if skip&1 != 0 {
		return
	}
	text := s.decodeText(style, ch)
	if !known {
		s.emitChar(style, text, surface, render.RectOf(x, y, max(width, 1), max(height, 1)), false)
		return
	}
	layer := style.layer
	if layer != -1 {
		x += style.offsetX
		y += style.offsetY
	}
	draw := func(dx, dy int, color uint32, alpha, edgeX, edgeY int) {
		if style.bkMode == 2 && layer == -1 {
			s.m.FillGlyphCell(surface, render.RectOf(x+dx, y+dy, glyph.advance, glyph.height),
				textColor(style.bkR, style.bkG, style.bkB))
		}
		s.m.PaintGlyph(surface, layer, style.layerIndex, glyph.mask, x+dx, y+dy, color, alpha,
			style.antialias == 0, edgeX, edgeY)
	}
	if effects&1 != 0 {
		draw(style.shadowX, style.shadowY, textColor(style.shadowR, style.shadowG, style.shadowB), style.shadowAlpha, 0, 0)
	}
	edge := textColor(style.edgeR, style.edgeG, style.edgeB)
	for _, direction := range [...]struct{ bit, x, y int }{
		{0x40, -1, -1}, {0x80, 0, -1}, {0x100, 1, -1},
		{0x10, -1, 0}, {0x20, 1, 0},
		{2, -1, 1}, {4, 0, 1}, {8, 1, 1},
	} {
		if effects&direction.bit != 0 {
			draw(direction.x*ex, direction.y*ey, edge, style.alpha, 0, 0)
		}
	}
	if effects&0x400 != 0 {
		for dx := -ex; dx <= ex; dx++ {
			for dy := -ey; dy <= ey; dy++ {
				draw(dx, dy, edge, style.alpha, 0, 0)
			}
		}
	}
	if effects&0x800 != 0 {
		draw(0, 0, edge, style.alpha, ex, ey)
	}
	draw(0, 0, textColor(style.textR, style.textG, style.textB), style.alpha, 0, 0)
	if layer == -1 {
		s.emitChar(style, text, surface, render.RectOf(rec.x, rec.y, max(width, 1), max(height, 1)), true)
		if int(s.m.DisplaySurface()) == surface {
			s.m.InvalidateRect(box)
			s.m.ShowFrame()
		}
	}
}
