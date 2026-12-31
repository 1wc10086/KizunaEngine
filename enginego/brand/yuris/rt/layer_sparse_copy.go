package rt

// Small regional COPY2s (font cells, button strips) keep their source-sized
// coordinate space. Their pixels outside the copied block are transparent;
// allocating and tinting an entire atlas for every character is unnecessary.
// Readers that need arbitrary pixels materialize the same full surface on demand.
const (
	minSparseCanvasBytes = 64 << 10
	maxSparseCopyBytes   = 64 << 10
)

func newSparseCopy(src *rsSurface, region CopyRegion) *rsSurface {
	if !rsSurfaceValid(src) || len(src.pix) < minSparseCanvasBytes {
		return nil
	}
	x0, y0, x1, y1 := region.Resolve(uint32(src.w), uint32(src.h))
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, int64(src.w-1)), min(y1, int64(src.h-1))
	if x1 < x0 || y1 < y0 {
		return nil
	}
	w, h := int(x1-x0)+1, int(y1-y0)+1
	if n := w * h * 4; n > maxSparseCopyBytes || n > len(src.pix)/4 {
		return nil
	}
	crop := newRSSurface(w, h)
	crop.opaque = src.opaque
	for y := 0; y < h; y++ {
		from := ((int(y0)+y)*src.w + int(x0)) * 4
		copy(crop.pix[y*w*4:(y+1)*w*4], src.pix[from:from+w*4])
	}
	return assignSurfaceSerial(&rsSurface{w: src.w, h: src.h, crop: crop})
}

func (s *rsSurface) dense() *rsSurface {
	if s == nil || s.crop == nil || s.pix != nil {
		return s
	}
	p := make([]byte, s.w*s.h*4)
	for y := 0; y < s.crop.h; y++ {
		copy(p[y*s.w*4:y*s.w*4+s.crop.w*4], s.crop.pix[y*s.crop.w*4:(y+1)*s.crop.w*4])
	}
	s.pix = p
	return s
}
