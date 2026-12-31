package runtime

import (
	"encoding/binary"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
)

// GlyphMask is the SCN grayscale bitmap, in the original 0..64 coverage
// scale. Left and Top are offsets from the script's character origin.
type GlyphMask struct {
	Width, Height int
	Left, Top int
	Coverage []byte
}

type glyphSurface struct {
	pixels, pitch uint32
	width, height int
}

func (m *Machine) glyphSurface(index int) glyphSurface {
	pixels, _ := m.SurfaceField(index, 2)
	w, _ := m.SurfaceField(index, 7)
	h, _ := m.SurfaceField(index, 8)
	pitch, _ := m.SurfaceField(index, 10)
	if w > 1<<20 || h > 1<<20 || pitch < w*3 || pitch > 1<<24 {
		return glyphSurface{}
	}
	return glyphSurface{pixels: pixels, pitch: pitch, width: int(w), height: int(h)}
}

// RestoreGlyphBackground ports the BitBlt before DrawWithEffects. Both
// surfaces are at the same coordinates, including clipping at either edge.
func (m *Machine) RestoreGlyphBackground(dst, src int, region render.Rect) {
	d, s := m.glyphSurface(dst), m.glyphSurface(src)
	region = region.Clip(min(d.width, s.width), min(d.height, s.height))
	if s.pixels == 0 || d.pixels == 0 || dst == src || region.IsEmpty() {
		return
	}
	commit := m.TrackSurfaceTextCopy(dst, src, region, region)
	n := region.Width()*3
	row := m.glyphScratch(n)
	for y := region.T; y < region.B; y++ {
		from := s.pixels + uint32(y)*s.pitch + uint32(region.L*3)
		to := d.pixels + uint32(y)*d.pitch + uint32(region.L*3)
		m.space.ReadInto(from, row)
		_ = m.WriteBytes(to, row)
	}
	if commit != nil {
		commit()
	}
}

func (m *Machine) FillGlyphCell(index int, region render.Rect, color uint32) {
	d := m.glyphSurface(index)
	region = region.Clip(d.width, d.height)
	if d.pixels == 0 || region.IsEmpty() {
		return
	}
	m.eraseSurfaceText(index, region)
	row := m.glyphScratch(region.Width()*3)
	for i := 0; i < len(row); i += 3 {
		row[i], row[i+1], row[i+2] = byte(color), byte(color>>8), byte(color>>16)
	}
	for y := region.T; y < region.B; y++ {
		_ = m.WriteBytes(d.pixels+uint32(y)*d.pitch+uint32(region.L*3), row)
	}
}

func (m *Machine) glyphScratch(n int) []byte {
	if cap(m.glyphRow) < n {
		m.glyphRow = make([]byte, n)
	}
	return m.glyphRow[:n]
}

// PaintGlyph writes to SCN surface memory or a picture's ABGR row. Flutter
// presents the composited frame, so sprite effects and script pixel reads
// see exactly the same drawing as the player.
func (m *Machine) PaintGlyph(surface, layer, frame int, mask GlyphMask, x, y int, color uint32, alpha int, solid bool, edgeX, edgeY int) {
	if mask.Width <= 0 || mask.Height <= 0 || mask.Height > len(mask.Coverage)/mask.Width {
		return
	}
	box := render.RectOf(x+mask.Left, y+mask.Top, mask.Width, mask.Height)
	d := m.glyphSurface(surface)
	clip := box.Clip(d.width, d.height)
	if clip.IsEmpty() {
		return
	}
	alpha = max(0, min(alpha, 256))
	if layer >= 0 && edgeX == 0 && edgeY == 0 {
		m.paintLayerGlyph(layer, frame, mask, box, clip, color, alpha)
		return
	}
	if d.pixels == 0 {
		return
	}

	// The 0x800 outline blends each inked pixel over its entire edge box
	// before moving to the next source pixel, including the native byte-row
	// wrap at the sides. Ordinary glyphs borrow one contiguous row at a time.
	if edgeX > 0 || edgeY > 0 {
		m.paintGlyphBlocks(d, mask, box, clip, color, alpha, solid, min(edgeX, 32), min(edgeY, 32))
		return
	}
	for y := clip.T; y < clip.B; y++ {
		at := d.pixels + uint32(y)*d.pitch + uint32(clip.L*3)
		row, err := m.space.Block(at, clip.Width()*3)
		if err != nil {
			row = m.glyphScratch(clip.Width()*3)
			m.space.ReadInto(at, row)
		}
		from := (y-box.T)*mask.Width + clip.L-box.L
		for i, coverage := range mask.Coverage[from:from+clip.Width()] {
			blendGlyphBGR(row[i*3:i*3+3], color, glyphAlpha(coverage, alpha, solid))
		}
		if err != nil {
			_ = m.WriteBytes(at, row)
		}
	}
}

func glyphAlpha(coverage byte, alpha int, solid bool) int {
	if solid {
		if coverage >= 32 {
			return 256
		}
		return 0
	}
	return (int(min(coverage, 64))*255 >> 6)*alpha >> 8
}

func blendGlyphBGR(pixel []byte, color uint32, alpha int) {
	if alpha == 0 {
		return
	}
	for i := range pixel[:3] {
		d := int(pixel[i])
		pixel[i] = byte(d + ((int(byte(color>>uint(8*i)))-d)*alpha >> 8))
	}
}

func (m *Machine) paintGlyphBlocks(target glyphSurface, mask GlyphMask, box, clip render.Rect, color uint32, alpha int, solid bool, edgeX, edgeY int) {
	const bpp = 3
	limit := int64(target.pitch)*int64(target.height)
	for y := clip.T; y < clip.B; y++ {
		for x := clip.L; x < clip.R; x++ {
			coverage := mask.Coverage[(y-box.T)*mask.Width+x-box.L]
			a := glyphAlpha(coverage, alpha, solid)
			if a == 0 {
				continue
			}
			for dy := -edgeY; dy <= edgeY; dy++ {
				for dx := -edgeX; dx <= edgeX; dx++ {
					at := int64(y+dy)*int64(target.pitch) + int64(x+dx)*bpp
					if at < 0 || at+bpp > limit {
						continue
					}
					addr := target.pixels+uint32(at)
					var pixel [bpp]byte
					m.space.ReadInto(addr, pixel[:])
					blendGlyphBGR(pixel[:], color, a)
					_ = m.WriteBytes(addr, pixel[:])
				}
			}
		}
	}
}

var glyphLayerShare, glyphLayerAlpha = makeGlyphLayerTables()

func makeGlyphLayerTables() (share, alpha [1<<16]byte) {
	for sa := 0; sa < 256; sa++ {
		for da := 0; da < 256; da++ {
			index := sa<<8 | da
			weight := 255
			if da != 0 {
				a, b := float64(sa)*(1.0/255.0), float64(da)*(1.0/255.0)
				q := a/b
				weight = min(255, int(q/(1-a+q)*255))
			}
			share[index] = byte(weight)
			alpha[index] = byte(255-(255-da)*(255-sa)/255)
		}
	}
	return
}

func (m *Machine) paintLayerGlyph(slot, frame int, mask GlyphMask, box, clip render.Rect, color uint32, alpha int) {
	picture, _ := m.Picture(slot)
	if picture == 0 || frame < 0 {
		return
	}
	count, _ := m.ReadU32(picture+4)
	if uint32(frame) >= count {
		return
	}
	header, _ := m.ReadU32(picture+8+uint32(frame)*4)
	if header == 0 || m.frameBytes(picture, int32(frame)) != 4 {
		return
	}
	w, _ := m.ReadU32(header)
	h, _ := m.ReadU32(header+4)
	if w > 1<<20 || h > 1<<20 {
		return
	}
	clip = clip.Clip(int(w), int(h))
	if clip.IsEmpty() {
		return
	}
	decoded := m.pictures[slot].Frame(frame)
	for y := clip.T; y < clip.B; y++ {
		raw, _ := m.ReadU32(header+0x14+uint32(y)*4)
		if raw == 0 || !m.nativePictureRow(raw, int(w), 4) {
			continue
		}
		at := vm.Add32(raw, uint32(8+clip.L*4))
		row, err := m.space.Block(at, clip.Width()*4)
		if err != nil {
			row = m.glyphScratch(clip.Width()*4)
			m.space.ReadInto(at, row)
		}
		from := (y-box.T)*mask.Width+clip.L-box.L
		for i, coverage := range mask.Coverage[from:from+clip.Width()] {
			if coverage == 0 {
				continue
			}
			blendGlyphABGR(row[i*4:i*4+4], color, glyphAlpha(coverage, alpha, false))
		}
		if err != nil {
			_ = m.WriteBytes(at, row)
		}
		if decoded != nil && y < len(decoded.Rows) {
			decoded.Rows[y].ReplaceNativePixels(clip.L, row)
		}
	}
}

func blendGlyphABGR(pixel []byte, color uint32, alpha int) {
	if alpha == 255 {
		binary.LittleEndian.PutUint32(pixel, color<<8|255)
		return
	}
	index := alpha<<8 | int(pixel[0])
	share := int(glyphLayerShare[index])
	blendGlyphBGR(pixel[1:], color, share)
	pixel[0] = glyphLayerAlpha[index]
}
