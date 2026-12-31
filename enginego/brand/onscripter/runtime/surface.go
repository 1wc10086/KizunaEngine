package runtime

// Surface 是 ONScripter 的 32 位画布（原版 SDL_Surface 的 ARGB8888 格式）。
//
// 像素值是 0xAARRGGBB：高字节 alpha，然后是红、绿、蓝。小端机器上的内存
// 顺序是 B,G,R,A，正好是 Flutter 宿主要求的 BGRA 缓冲，合成时可以整行拷贝，
// 不需要再做一次通道交换。
type Surface struct {
	W   int
	H   int
	Pix []uint32
}

// NewSurface 分配一块不透明黑色画布。
func NewSurface(w, h int) *Surface {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	s := &Surface{W: w, H: h, Pix: make([]uint32, w*h)}
	for i := range s.Pix {
		s.Pix[i] = 0xff000000
	}
	return s
}

// NewTransparentSurface 分配一块全透明画布。
func NewTransparentSurface(w, h int) *Surface {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &Surface{W: w, H: h, Pix: make([]uint32, w*h)}
}

// ARGB 把各通道合成一个像素。
func ARGB(r, g, b, a uint8) uint32 {
	return uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// Red/Green/Blue/Alpha 取出通道。
func Red(p uint32) uint8   { return uint8(p >> 16) }
func Green(p uint32) uint8 { return uint8(p >> 8) }
func Blue(p uint32) uint8  { return uint8(p) }
func Alpha(p uint32) uint8 { return uint8(p >> 24) }

// At 返回 (x,y) 的像素；越界返回透明。
func (s *Surface) At(x, y int) uint32 {
	if s == nil || x < 0 || y < 0 || x >= s.W || y >= s.H {
		return 0
	}
	return s.Pix[y*s.W+x]
}

// Set 写入 (x,y) 的像素；越界忽略。
func (s *Surface) Set(x, y int, p uint32) {
	if s == nil || x < 0 || y < 0 || x >= s.W || y >= s.H {
		return
	}
	s.Pix[y*s.W+x] = p
}

// Fill 用同一颜色填满。
func (s *Surface) Fill(p uint32) {
	for i := range s.Pix {
		s.Pix[i] = p
	}
}

// FillRect 填充矩形（自动裁剪）。
func (s *Surface) FillRect(r Rect, p uint32) {
	if s == nil {
		return
	}
	x0, y0, x1, y1 := r.X, r.Y, r.X+r.W, r.Y+r.H
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > s.W {
		x1 = s.W
	}
	if y1 > s.H {
		y1 = s.H
	}
	for y := y0; y < y1; y++ {
		row := s.Pix[y*s.W : y*s.W+s.W]
		for x := x0; x < x1; x++ {
			row[x] = p
		}
	}
}

// Clone 深拷贝。
func (s *Surface) Clone() *Surface {
	if s == nil {
		return nil
	}
	c := &Surface{W: s.W, H: s.H, Pix: make([]uint32, len(s.Pix))}
	copy(c.Pix, s.Pix)
	return c
}

// CopyFrom 把 src 的 srcRect 拷到 (dstX,dstY)，不做混合（原版 memcpy 语义）。
func (s *Surface) CopyFrom(src *Surface, srcRect Rect, dstX, dstY int) {
	if s == nil || src == nil {
		return
	}
	x0, y0, x1, y1 := srcRect.X, srcRect.Y, srcRect.X+srcRect.W, srcRect.Y+srcRect.H
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > src.W {
		x1 = src.W
	}
	if y1 > src.H {
		y1 = src.H
	}
	w, h := x1-x0, y1-y0
	if w <= 0 || h <= 0 {
		return
	}
	if dstX+w > s.W {
		w = s.W - dstX
	}
	if dstY+h > s.H {
		h = s.H - dstY
	}
	if w <= 0 || h <= 0 {
		return
	}
	for y := 0; y < h; y++ {
		copy(s.Pix[(dstY+y)*s.W+dstX:(dstY+y)*s.W+dstX+w], src.Pix[(y0+y)*src.W+x0:(y0+y)*src.W+x0+w])
	}
}

// doClipping 对应 AnimationInfo::doClipping：把 dst 裁剪到 clip 内，
// clipped 返回被裁掉的源偏移。返回 -1 表示完全不可见。
func doClipping(dst *Rect, clip Rect, clipped *Rect) int {
	if clipped != nil {
		clipped.X, clipped.Y = 0, 0
	}
	if dst == nil ||
		dst.X >= clip.X+clip.W || dst.X+dst.W <= clip.X ||
		dst.Y >= clip.Y+clip.H || dst.Y+dst.H <= clip.Y {
		return -1
	}
	if dst.X < clip.X {
		dst.W -= clip.X - dst.X
		if clipped != nil {
			clipped.X = clip.X - dst.X
		}
		dst.X = clip.X
	}
	if clip.X+clip.W < dst.X+dst.W {
		dst.W = clip.X + clip.W - dst.X
	}
	if dst.Y < clip.Y {
		dst.H -= clip.Y - dst.Y
		if clipped != nil {
			clipped.Y = clip.Y - dst.Y
		}
		dst.Y = clip.Y
	}
	if clip.Y+clip.H < dst.Y+dst.H {
		dst.H = clip.Y + clip.H - dst.Y
	}
	if clipped != nil {
		clipped.W, clipped.H = dst.W, dst.H
	}
	return 0
}

// DirtyRect 对应 DirtyRect.h：只记录需要重绘的外接矩形。
type DirtyRect struct {
	ScreenWidth  int
	ScreenHeight int
	BoundingBox  Rect
}

// SetDimension 设置屏幕尺寸。
func (d *DirtyRect) SetDimension(w, h int) {
	d.ScreenWidth, d.ScreenHeight = w, h
}

// Add 把一个矩形并入脏区。
func (d *DirtyRect) Add(src Rect) {
	if src.W == 0 || src.H == 0 {
		return
	}
	if src.X < 0 {
		if src.W < -src.X {
			return
		}
		src.W += src.X
		src.X = 0
	}
	if src.Y < 0 {
		if src.H < -src.Y {
			return
		}
		src.H += src.Y
		src.Y = 0
	}
	if src.X >= d.ScreenWidth {
		return
	}
	if src.X+src.W >= d.ScreenWidth {
		src.W = d.ScreenWidth - src.X
	}
	if src.Y >= d.ScreenHeight {
		return
	}
	if src.Y+src.H >= d.ScreenHeight {
		src.H = d.ScreenHeight - src.Y
	}
	d.BoundingBox = calcBoundingBox(d.BoundingBox, src)
}

// calcBoundingBox 合并两个矩形。
func calcBoundingBox(src1, src2 Rect) Rect {
	if src2.W == 0 || src2.H == 0 {
		return src1
	}
	if src1.W == 0 || src1.H == 0 {
		return src2
	}
	if src1.X > src2.X {
		src1.W += src1.X - src2.X
		src1.X = src2.X
	}
	if src1.Y > src2.Y {
		src1.H += src1.Y - src2.Y
		src1.Y = src2.Y
	}
	if src1.X+src1.W < src2.X+src2.W {
		src1.W = src2.X + src2.W - src1.X
	}
	if src1.Y+src1.H < src2.Y+src2.H {
		src1.H = src2.Y + src2.H - src1.Y
	}
	return src1
}

// Clear 清空脏区。
func (d *DirtyRect) Clear() { d.BoundingBox.W, d.BoundingBox.H = 0, 0 }

// Fill 把整个屏幕标记为脏。
func (d *DirtyRect) Fill(w, h int) {
	d.BoundingBox = Rect{X: 0, Y: 0, W: w, H: h}
}
