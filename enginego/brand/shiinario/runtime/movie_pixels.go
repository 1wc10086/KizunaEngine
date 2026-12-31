package runtime

import "kizuna/enginego/brand/shiinario/render"

// WriteMovieSurface copies the decoder's latest BGR frame into a script
// surface. Return true only when there are pixels in the intersecting area.
func (m *Machine) WriteMovieSurface(index, x, y, width, height int, pixels []byte) bool {
	addr, _ := m.SurfaceField(index, 2)
	pitch, _ := m.SurfaceField(index, 10)
	w, _ := m.SurfaceField(index, 7)
	h, _ := m.SurfaceField(index, 8)
	bits, _ := m.SurfaceField(index, 9)
	bpp := int(bits >> 3)
	if addr == 0 || width <= 0 || height <= 0 || len(pixels)/3/width < height ||
		(bpp != 3 && bpp != 4) || uint64(pitch) < uint64(w)*uint64(bpp) {
		return false
	}
	rect := render.RectOf(x, y, width, height).Clip(int(w), int(h))
	if rect.IsEmpty() {
		return false
	}
	m.eraseSurfaceText(index, rect)
	for dy := rect.T; dy < rect.B; dy++ {
		from := ((dy-y)*width + rect.L-x)*3
		src := pixels[from:from+rect.Width()*3]
		if bpp == 4 {
			dst := m.glyphScratch(rect.Width()*4)
			for i := 0; i < rect.Width(); i++ {
				copy(dst[i*4:i*4+3], src[i*3:i*3+3])
				dst[i*4+3] = 0
			}
			src = dst
		}
		_ = m.WriteBytes(addr+uint32(dy)*pitch+uint32(rect.L*bpp), src)
	}
	if index == int(m.DisplaySurface()) {
		m.ShowFrame()
	}
	return true
}
