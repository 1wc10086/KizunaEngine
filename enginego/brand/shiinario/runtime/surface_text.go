package runtime

import (
	"slices"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core"
)

type surfaceGlyph struct {
	run core.TextRun
	cell render.Rect
	pixels uint32
	backing uint64
}

// DrawSurfaceText records a glyph one SCN surface at a time. Window paints and
// surface copies carry the glyph alongside the pixels for Flutter to render.
func (m *Machine) DrawSurfaceText(index int, run core.TextRun, cell render.Rect) {
	if m.surfaceText == nil {
		m.surfaceText = make(map[int][]surfaceGlyph)
	}
	pixels, backing, ok := m.textBacking(index, cell)
	if !ok {
		return
	}
	m.eraseSurfaceText(index, cell)
	m.surfaceText[index] = append(m.surfaceText[index], surfaceGlyph{run, cell, pixels, backing})
	if int(m.DisplaySurface()) == index {
		m.InvalidateRect(cell)
		m.ShowFrame()
	}
}

// textBacking samples each cell's background. Direct SCN memory writes can
// bypass the graphics opcodes, so check the backing before reusing a glyph.
func (m *Machine) textBacking(index int, cell render.Rect) (uint32, uint64, bool) {
	pixels, _ := m.SurfaceField(index, 2)
	width, _ := m.SurfaceField(index, 7)
	height, _ := m.SurfaceField(index, 8)
	bits, _ := m.SurfaceField(index, 9)
	pitch, _ := m.SurfaceField(index, 10)
	cell = cell.Clip(int(width), int(height))
	bpp := uint32(bits >> 3)
	if pixels == 0 || cell.IsEmpty() || (bpp != 3 && bpp != 4) {
		return 0, 0, false
	}
	hash := uint64(14695981039346656037)
	for _, y := range [...]int{cell.T, cell.T + cell.Height()/2, cell.B - 1} {
		for _, x := range [...]int{cell.L, cell.L + cell.Width()/2, cell.R - 1} {
			var sample [3]byte
			m.space.ReadInto(vm.Add32(pixels, uint32(y)*pitch+uint32(x)*bpp), sample[:])
			for _, value := range sample {
				hash = (hash ^ uint64(value)) * 1099511628211
			}
		}
	}
	return pixels, hash, true
}

func (m *Machine) eraseSurfaceText(index int, rect render.Rect) {
	if len(m.surfaceText[index]) != 0 {
		m.surfaceText[index] = removeGlyphs(m.surfaceText[index], rect)
	}
}

func removeGlyphs(glyphs []surfaceGlyph, rect render.Rect) []surfaceGlyph {
	return slices.DeleteFunc(glyphs, func(g surfaceGlyph) bool {
		return !g.cell.Intersect(rect).IsEmpty()
	})
}

func (m *Machine) surfaceGlyphs(index int, region render.Rect) []surfaceGlyph {
	glyphs := m.surfaceText[index]
	if len(glyphs) == 0 {
		return nil
	}
	var visible []surfaceGlyph
	m.surfaceText[index] = slices.DeleteFunc(glyphs, func(g surfaceGlyph) bool {
		if g.cell.Intersect(region).IsEmpty() {
			return false
		}
		pixels, hash, ok := m.textBacking(index, g.cell)
		if !ok || pixels != g.pixels || hash != g.backing {
			return true
		}
		visible = append(visible, g)
		return false
	})
	return visible
}

func mapGlyph(glyph surfaceGlyph, dstRect, srcRect render.Rect) surfaceGlyph {
	dx := func(x int) int { return dstRect.L + int(int64(x-srcRect.L)*int64(dstRect.Width())/int64(srcRect.Width())) }
	dy := func(y int) int { return dstRect.T + int(int64(y-srcRect.T)*int64(dstRect.Height())/int64(srcRect.Height())) }
	glyph.cell = render.Rect{L: dx(glyph.cell.L), T: dy(glyph.cell.T), R: dx(glyph.cell.R), B: dy(glyph.cell.B)}
	glyph.run.X, glyph.run.Y = int32(dx(int(glyph.run.X))), int32(dy(int(glyph.run.Y)))
	glyph.run.Size = int32(int64(glyph.run.Size)*int64(dstRect.Height())/int64(srcRect.Height()))
	glyph.run.ImageWidth = int32(int64(glyph.run.ImageWidth)*int64(dstRect.Width())/int64(srcRect.Width()))
	glyph.run.ImageHeight = int32(int64(glyph.run.ImageHeight)*int64(dstRect.Height())/int64(srcRect.Height()))
	return glyph
}

// TrackSurfaceTextCopy captures source glyphs before a copy, including copies
// within the same surface. The returned commit runs after the pixel write.
func (m *Machine) TrackSurfaceTextCopy(dst, src int, dstRect, srcRect render.Rect) func() {
	if dstRect.IsEmpty() || srcRect.IsEmpty() || (len(m.surfaceText[src]) == 0 && len(m.surfaceText[dst]) == 0) {
		return nil
	}
	glyphs := m.surfaceGlyphs(src, srcRect)
	return func() {
		m.eraseSurfaceText(dst, dstRect)
		for _, glyph := range glyphs {
			if glyph.cell.Intersect(srcRect) != glyph.cell {
				continue
			}
			glyph = mapGlyph(glyph, dstRect, srcRect)
			pixels, hash, ok := m.textBacking(dst, glyph.cell)
			if ok {
				glyph.pixels, glyph.backing = pixels, hash
				m.surfaceText[dst] = append(m.surfaceText[dst], glyph)
			}
		}
	}
}

func (m *Machine) paintSurfaceText(index int, rect render.Rect) {
	m.blitWindowText(index, rect, rect)
}

func (m *Machine) blitWindowText(index int, dstRect, srcRect render.Rect) {
	if dstRect.IsEmpty() || srcRect.IsEmpty() ||
		(len(m.windowText) == 0 && len(m.surfaceText[index]) == 0) {
		return
	}
	m.windowText = removeGlyphs(m.windowText, dstRect)
	for _, glyph := range m.surfaceGlyphs(index, srcRect) {
		m.windowText = append(m.windowText, mapGlyph(glyph, dstRect, srcRect))
	}
	m.windowTextChanged = true
}

func (m *Machine) publishWindowText() {
	if !m.windowTextChanged {
		return
	}
	m.windowTextChanged = false
	runs := m.textScratch[:0]
	for _, glyph := range m.windowText {
		runs = append(runs, glyph.run)
	}
	if len(runs) < len(m.textScratch) {
		clear(m.textScratch[len(runs):])
	}
	m.textScratch = runs
	if !slices.Equal(runs, m.lastTextRuns) {
		m.EmitText(runs)
	}
}
