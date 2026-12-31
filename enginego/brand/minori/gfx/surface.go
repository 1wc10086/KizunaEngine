package gfx

// Surface 是可写的 RGBA8888 画布（非预乘），与 Image 的像素布局一致。
// Pix 长度至少为 W*H*4，行优先。
type Surface struct {
	W, H int
	Pix  []byte
}

// NewSurface 分配一张透明画布。
func NewSurface(w, h int) *Surface {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &Surface{W: w, H: h, Pix: make([]byte, w*h*4)}
}

// Valid 检查尺寸非负且像素缓冲足够。
func (s *Surface) Valid() bool {
	if s == nil || s.W < 0 || s.H < 0 {
		return false
	}
	need := int64(s.W) * int64(s.H) * 4
	return int64(len(s.Pix)) >= need
}

// Rect 返回整块画布区域；无效画布返回空矩形。
func (s *Surface) Rect() Rect {
	if !s.Valid() {
		return Rect{}
	}
	return Rect{W: s.W, H: s.H}
}

// At 返回 (x, y) 的像素，越界时返回零值。
func (s *Surface) At(x, y int) [4]uint8 {
	if !s.Valid() || x < 0 || y < 0 || x >= s.W || y >= s.H {
		return [4]uint8{}
	}
	o := (y*s.W + x) * 4
	return [4]uint8{s.Pix[o], s.Pix[o+1], s.Pix[o+2], s.Pix[o+3]}
}

// Set 直接写入 (x, y) 的像素（不混合），越界时忽略。
func (s *Surface) Set(x, y int, c [4]uint8) {
	if !s.Valid() || x < 0 || y < 0 || x >= s.W || y >= s.H {
		return
	}
	o := (y*s.W + x) * 4
	s.Pix[o] = c[0]
	s.Pix[o+1] = c[1]
	s.Pix[o+2] = c[2]
	s.Pix[o+3] = c[3]
}

// Clear 把整块画布清成透明黑。
func (s *Surface) Clear() {
	if s == nil || !s.Valid() {
		return
	}
	clear(s.Pix[:s.W*s.H*4])
}

// Fill 用颜色 c 覆盖整块画布（包括 alpha，不做混合）。
func (s *Surface) Fill(c [4]uint8) {
	if !s.Valid() || s.W == 0 || s.H == 0 {
		return
	}
	s.fillRows(s.Rect(), c)
}

// FillRect 用颜色 c 覆盖矩形 r（裁剪到画布，不混合）。
func (s *Surface) FillRect(r Rect, c [4]uint8) {
	if !s.Valid() {
		return
	}
	r = r.Intersect(s.Rect())
	if r.Empty() {
		return
	}
	s.fillRows(r, c)
}

// fillRows 先铺满一行再倍增复制，避免逐像素写 4 个字节。
func (s *Surface) fillRows(r Rect, c [4]uint8) {
	row := s.Pix[r.Y*s.W*4+r.X*4 : (r.Y*s.W+r.X+r.W)*4]
	row[0], row[1], row[2], row[3] = c[0], c[1], c[2], c[3]
	for n := 4; n < len(row); n *= 2 {
		copy(row[n:], row[:n])
	}
	for y := r.Y + 1; y < r.Bottom(); y++ {
		off := y * s.W * 4
		copy(s.Pix[off+r.X*4:off+(r.X+r.W)*4], row)
	}
}
