package runtime

import (
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
)

func windowBltRect(x, y, w, h int32) render.Rect {
	left, top, right, bottom := int(x), int(y), int(x)+int(w), int(y)+int(h)
	return render.Rect{L: min(left, right), T: min(top, bottom), R: max(left, right), B: max(top, bottom)}
}

func (m *Machine) InvalidateWindow() {
	m.InvalidateRect(render.Rect{R: m.cfg.ScreenWidth, B: m.cfg.ScreenHeight})
}

func (m *Machine) InvalidateRect(rect render.Rect) {
	rect = rect.Clip(m.cfg.ScreenWidth, m.cfg.ScreenHeight)
	if rect.IsEmpty() {
		return
	}
	if n := len(m.invalidPaint); n > 0 {
		last := &m.invalidPaint[n-1]
		if last.Intersect(rect) == rect {
			return
		}
		// Adjacent character cells on one line can be painted together
		// without exposing pixels beyond either invalid rectangle.
		if last.T == rect.T && last.B == rect.B && last.R >= rect.L && rect.R >= last.L {
			*last = last.Union(rect)
			return
		}
	}
	m.invalidPaint = append(m.invalidPaint, rect)
}

// PaintWindow performs WM_PAINT against the retained window. A task can draw
// into the display surface without exposing those pixels until it invalidates them.
func (m *Machine) PaintWindow() bool {
	if len(m.invalidPaint) == 0 || m.painting {
		return false
	}
	m.painting = true
	defer func() { m.painting = false }()
	if m.MessageHook(0x000F, 0, 0) {
		return false
	}
	m.runEventSlot(0x4880B0)
	m.ensureFrameBuffer()
	index := int(m.DisplaySurface())
	pixels, _ := m.SurfaceField(index, 2)
	width, _ := m.SurfaceField(index, 7)
	height, _ := m.SurfaceField(index, 8)
	bits, _ := m.SurfaceField(index, 9)
	pitch, _ := m.SurfaceField(index, 10)
	w, h := min(int(width), m.cfg.ScreenWidth), min(int(height), m.cfg.ScreenHeight)
	bpp := int(bits >> 3)
	if pixels != 0 && (bpp == 3 || bpp == 4) && uint64(pitch) >= uint64(w*bpp) {
		regions := m.invalidPaint
		for i, rect := range regions {
			if rect.L == 0 && rect.T == 0 && rect.R >= w && rect.B >= h {
				regions = regions[i : i+1]
				break
			}
		}
		if cap(m.paintRow) < w*7 {
			m.paintRow = make([]byte, w*7)
		}
		for _, pending := range regions {
			rect := pending.Clip(w, h)
			for y := rect.T; y < rect.B && rect.L < rect.R; y++ {
				row := m.paintRow[:rect.Width()*bpp]
				m.space.ReadInto(vm.Add32(pixels, uint32(y)*pitch+uint32(rect.L*bpp)), row)
				line := row
				if bpp == 4 {
					line = m.paintRow[w*4 : w*4+rect.Width()*3]
					render.BGRXToBGR(row, line, rect.Width())
				}
				start := y*m.frameStride + rect.L*3
				dst := m.frameBuffer[start : start+len(line)]
				first, last, changed := render.RowsDiffer(line, dst)
				if changed {
					copy(dst[first:last], line[first:last])
					m.windowDirty = m.windowDirty.Union(render.Rect{
						L: rect.L + first/3, T: y, R: rect.L + (last+2)/3, B: y + 1,
					})
				}
			}
			m.paintSurfaceText(index, rect)
		}
	}
	m.invalidPaint = m.invalidPaint[:0]
	m.paints++
	// Invalidations issued by the post-paint slot are for a later WM_PAINT.
	m.painting = false
	m.runEventSlot(0x4880B4)
	return true
}

// BlitToWindow implements the window destination of 0516. Keeping this draw
// separate prevents a later script read of the display DIB from seeing it.
func (m *Machine) BlitToWindow(index int, src *render.Surface, dstRect, srcRect render.Rect) {
	m.ensureFrameBuffer()
	if render.BlitToWindow(m.frameBuffer, m.frameStride, dstRect, src, srcRect, nil) {
		m.windowDirty = m.windowDirty.Union(dstRect.Clip(m.cfg.ScreenWidth, m.cfg.ScreenHeight))
		m.blitWindowText(index, dstRect, srcRect)
		m.ShowFrame()
	}
}
