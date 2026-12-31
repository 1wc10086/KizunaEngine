package gfx

// BlitOptions 控制一次绘制的额外透明度、翻转与混合模式。
type BlitOptions struct {
	// Alpha 是 0..255 的额外透明度乘数。
	// 为了零值可用，0 与 255 都表示不透明；半透明取 1..254
	// （全透明绘制没有意义，直接跳过调用即可）。
	Alpha uint8
	FlipX bool
	FlipY bool
	Blend BlendMode
}

// opacity 归一化 Alpha：零值 BlitOptions 应当画出不透明内容。
func (o BlitOptions) opacity() uint8 {
	if o.Alpha == 0 {
		return 255
	}
	return o.Alpha
}

// MaskOptions 是 BlitMask 的选项：在 BlitOptions 之上增加遮罩反转。
type MaskOptions struct {
	BlitOptions
	// Invert 反转遮罩，使用 255-红色通道。
	Invert bool
}

// ScaleMode 选择 BlitScaled 的采样方式。
type ScaleMode uint8

const (
	// ScaleNearest 是最近邻，默认值，用于立绘整数缩放，速度快。
	ScaleNearest ScaleMode = iota
	// ScaleBilinear 是双线性，用于任意比例缩放；按预乘 alpha 插值，
	// 避免透明边缘把背景颜色渗进 RGB。
	ScaleBilinear
)

// ScaleOptions 是 BlitScaled 的选项。
type ScaleOptions struct {
	BlitOptions
	Mode ScaleMode
}

// Blit 把 img 的 src 矩形绘制到 (dx, dy)。src 宽或高 <= 0 时取整图；
// 其余情况先裁剪到图像边界。目标端再做一次裁剪，所以负坐标和越界都安全。
//
// 复杂度 O(可见像素数)，每行调用一次 blendSpan；不分配（FlipX 时只分配
// 一行宽的复用缓冲）。
func (s *Surface) Blit(img *Image, src Rect, dx, dy int, opt *BlitOptions) {
	if s == nil || img == nil || !s.Valid() || !img.Valid() {
		return
	}
	if src.W <= 0 || src.H <= 0 {
		src = img.Rect()
	} else {
		src = src.Intersect(img.Rect())
	}
	if src.Empty() {
		return
	}
	o := BlitOptions{}
	if opt != nil {
		o = *opt
	}
	alpha := o.opacity()
	dst := Rect{X: dx, Y: dy, W: src.W, H: src.H}.Intersect(s.Rect())
	if dst.Empty() {
		return
	}
	var row []byte
	if o.FlipX {
		row = make([]byte, dst.W*4)
	}
	for y := 0; y < dst.H; y++ {
		rowOff := dst.Y + y - dy
		sy := src.Y + rowOff
		if o.FlipY {
			sy = src.Y + src.H - 1 - rowOff
		}
		dstOff := (dst.Y+y)*s.W*4 + dst.X*4
		dstRow := s.Pix[dstOff : dstOff+dst.W*4]
		colOff := dst.X - dx
		if !o.FlipX {
			// 未翻转时源行连续，直接把这一段交给混合器。
			srcOff := (sy*img.W + src.X + colOff) * 4
			blendSpan(dstRow, img.RGBA[srcOff:srcOff+dst.W*4], dst.W, alpha, o.Blend)
			continue
		}
		for x := 0; x < dst.W; x++ {
			sx := src.X + src.W - 1 - (colOff + x)
			copy(row[x*4:x*4+4], img.RGBA[(sy*img.W+sx)*4:])
		}
		blendSpan(dstRow, row, dst.W, alpha, o.Blend)
	}
}

// BlitMask 用 mask 的红色通道调制 img 的 alpha 后绘制，用于转场/淡入。
// 遮罩与图像使用同一套源坐标（翻转对两者一起生效），越界处夹取边缘。
// mask 为 nil 时退化成 Blit；Invert 时取 255-红色通道。
//
// 与 GPU MASK_WGSL 的 alpha 相乘一致；GPU 那里用 `m <= progress` 的硬阈值，
// 渐进的红色通道在这里直接作为 alpha，阈值遮罩（红通道只有 0/255）两者等价。
//
// 性能：每行先复制源像素到一行复用缓冲并乘遮罩，再走共享的混合器；
// 只在调用时分配一行，不在像素循环里分配。
func (s *Surface) BlitMask(img, mask *Image, src Rect, dx, dy int, opt *MaskOptions) {
	if mask == nil {
		if opt != nil {
			s.Blit(img, src, dx, dy, &opt.BlitOptions)
		} else {
			s.Blit(img, src, dx, dy, nil)
		}
		return
	}
	if s == nil || img == nil || !s.Valid() || !img.Valid() || !mask.Valid() || mask.W == 0 || mask.H == 0 {
		return
	}
	if src.W <= 0 || src.H <= 0 {
		src = img.Rect()
	} else {
		src = src.Intersect(img.Rect())
	}
	if src.Empty() {
		return
	}
	o := MaskOptions{}
	if opt != nil {
		o = *opt
	}
	alpha := o.opacity()
	dst := Rect{X: dx, Y: dy, W: src.W, H: src.H}.Intersect(s.Rect())
	if dst.Empty() {
		return
	}
	row := make([]byte, dst.W*4)
	for y := 0; y < dst.H; y++ {
		rowOff := dst.Y + y - dy
		sy := src.Y + rowOff
		if o.FlipY {
			sy = src.Y + src.H - 1 - rowOff
		}
		my := clampInt(sy, 0, mask.H-1)
		dstOff := (dst.Y+y)*s.W*4 + dst.X*4
		dstRow := s.Pix[dstOff : dstOff+dst.W*4]
		colOff := dst.X - dx
		for x := 0; x < dst.W; x++ {
			sx := src.X + colOff + x
			if o.FlipX {
				sx = src.X + src.W - 1 - (colOff + x)
			}
			so := (sy*img.W + sx) * 4
			m := uint32(mask.RGBA[(my*mask.W+clampInt(sx, 0, mask.W-1))*4])
			if o.Invert {
				m = 255 - m
			}
			row[x*4] = img.RGBA[so]
			row[x*4+1] = img.RGBA[so+1]
			row[x*4+2] = img.RGBA[so+2]
			row[x*4+3] = uint8(mul255(uint32(img.RGBA[so+3]), m))
		}
		blendSpan(dstRow, row, dst.W, alpha, o.Blend)
	}
}

// BlitScaled 把 img 的 src 矩形缩放到 dstRect。src 宽或高 <= 0 时取整图。
//
// 最近邻（默认）的列映射在调用开始时预计算成一张表，行内只做查表和拷贝；
// 双线性按预乘 alpha 插值，再反预乘写回非预乘像素。1:1 且无翻转时直接走
// Blit。复杂度 O(目标可见像素数)，每次调用最多分配 O(目标宽度) 的辅助表。
func (s *Surface) BlitScaled(img *Image, src Rect, dstRect Rect, opt *ScaleOptions) {
	if s == nil || img == nil || !s.Valid() || !img.Valid() {
		return
	}
	if src.W <= 0 || src.H <= 0 {
		src = img.Rect()
	} else {
		src = src.Intersect(img.Rect())
	}
	if src.Empty() || dstRect.W <= 0 || dstRect.H <= 0 {
		return
	}
	o := ScaleOptions{}
	if opt != nil {
		o = *opt
	}
	if dstRect.W == src.W && dstRect.H == src.H && !o.FlipX && !o.FlipY {
		s.Blit(img, src, dstRect.X, dstRect.Y, &o.BlitOptions)
		return
	}
	clip := dstRect.Intersect(s.Rect())
	if clip.Empty() {
		return
	}
	row := make([]byte, clip.W*4)
	if o.Mode == ScaleBilinear {
		s.blitScaledBilinear(img, src, dstRect, clip, row, o)
		return
	}
	// 最近邻：预计算每个可见目标列对应的源列。
	cols := make([]int32, clip.W)
	for x := 0; x < clip.W; x++ {
		colOff := clip.X + x - dstRect.X
		if o.FlipX {
			colOff = dstRect.W - 1 - colOff
		}
		sx := src.X + int((int64(2*colOff+1)*int64(src.W))/(int64(2*dstRect.W)))
		cols[x] = int32(clampInt(sx, src.X, src.Right()-1))
	}
	for y := 0; y < clip.H; y++ {
		rowOff := clip.Y + y - dstRect.Y
		if o.FlipY {
			rowOff = dstRect.H - 1 - rowOff
		}
		sy := src.Y + int((int64(2*rowOff+1)*int64(src.H))/(int64(2*dstRect.H)))
		sy = clampInt(sy, src.Y, src.Bottom()-1)
		for x := 0; x < clip.W; x++ {
			so := (sy*img.W + int(cols[x])) * 4
			copy(row[x*4:x*4+4], img.RGBA[so:so+4])
		}
		dstOff := (clip.Y+y)*s.W*4 + clip.X*4
		blendSpan(s.Pix[dstOff:dstOff+clip.W*4], row, clip.W, o.opacity(), o.Blend)
	}
}

// blitScaledBilinear 是 BlitScaled 的双线性路径：每列/每行的采样坐标与
// 权重只算一次，内层只做 4 像素加权。
func (s *Surface) blitScaledBilinear(img *Image, src, dstRect, clip Rect, row []byte, o ScaleOptions) {
	x0s := make([]int32, clip.W)
	x1s := make([]int32, clip.W)
	txs := make([]float32, clip.W)
	sxScale := float32(src.W) / float32(dstRect.W)
	for x := 0; x < clip.W; x++ {
		colOff := clip.X + x - dstRect.X
		if o.FlipX {
			colOff = dstRect.W - 1 - colOff
		}
		fx := float32(src.X) + (float32(colOff)+0.5)*sxScale - 0.5
		ix := int(floor32(fx))
		txs[x] = fx - float32(ix)
		x0s[x] = int32(clampInt(ix, src.X, src.Right()-1))
		x1s[x] = int32(clampInt(ix+1, src.X, src.Right()-1))
	}
	syScale := float32(src.H) / float32(dstRect.H)
	for y := 0; y < clip.H; y++ {
		rowOff := clip.Y + y - dstRect.Y
		if o.FlipY {
			rowOff = dstRect.H - 1 - rowOff
		}
		fy := float32(src.Y) + (float32(rowOff)+0.5)*syScale - 0.5
		iy := int(floor32(fy))
		ty := fy - float32(iy)
		y0 := clampInt(iy, src.Y, src.Bottom()-1)
		y1 := clampInt(iy+1, src.Y, src.Bottom()-1)
		for x := 0; x < clip.W; x++ {
			p := bilinearPixel(img, int(x0s[x]), int(x1s[x]), y0, y1, txs[x], ty)
			row[x*4] = p[0]
			row[x*4+1] = p[1]
			row[x*4+2] = p[2]
			row[x*4+3] = p[3]
		}
		dstOff := (clip.Y+y)*s.W*4 + clip.X*4
		blendSpan(s.Pix[dstOff:dstOff+clip.W*4], row, clip.W, o.opacity(), o.Blend)
	}
}

// bilinearPixel 在 (x0,y0)..(x1,y1) 间按 tx/ty 插值。
// RGB 先乘 alpha 再插值、最后除以插值后的 alpha，这样透明像素不会污染颜色。
func bilinearPixel(img *Image, x0, x1, y0, y1 int, tx, ty float32) [4]uint8 {
	o00 := (y0*img.W + x0) * 4
	o10 := (y0*img.W + x1) * 4
	o01 := (y1*img.W + x0) * 4
	o11 := (y1*img.W + x1) * 4
	w00 := (1 - tx) * (1 - ty)
	w10 := tx * (1 - ty)
	w01 := (1 - tx) * ty
	w11 := tx * ty
	a00 := float32(img.RGBA[o00+3])
	a10 := float32(img.RGBA[o10+3])
	a01 := float32(img.RGBA[o01+3])
	a11 := float32(img.RGBA[o11+3])
	a := w00*a00 + w10*a10 + w01*a01 + w11*a11
	if a <= 0 {
		return [4]uint8{}
	}
	r := (w00*a00*float32(img.RGBA[o00]) + w10*a10*float32(img.RGBA[o10]) +
		w01*a01*float32(img.RGBA[o01]) + w11*a11*float32(img.RGBA[o11])) / a
	g := (w00*a00*float32(img.RGBA[o00+1]) + w10*a10*float32(img.RGBA[o10+1]) +
		w01*a01*float32(img.RGBA[o01+1]) + w11*a11*float32(img.RGBA[o11+1])) / a
	b := (w00*a00*float32(img.RGBA[o00+2]) + w10*a10*float32(img.RGBA[o10+2]) +
		w01*a01*float32(img.RGBA[o01+2]) + w11*a11*float32(img.RGBA[o11+2])) / a
	return [4]uint8{round8(r), round8(g), round8(b), round8(a)}
}

// Composite 把 src 以 alpha 一次性叠加到 s（Normal 混合）。
//
// StageFade 需要让整个图层区间的合成结果一起淡入：逐层淡入会让新背景
// 透过立绘。正确做法是先把区间画到临时 Surface，再用本方法整体淡入。
func (s *Surface) Composite(src *Surface, alpha uint8) {
	if src == nil || alpha == 0 || !src.Valid() {
		return
	}
	view := &Image{
		RGBA:     src.Pix,
		W:        src.W,
		H:        src.H,
		LogicalW: float32(src.W),
		LogicalH: float32(src.H),
	}
	if alpha == 255 {
		s.Blit(view, src.Rect(), 0, 0, nil)
		return
	}
	s.Blit(view, src.Rect(), 0, 0, &BlitOptions{Alpha: alpha})
}

// clampInt 把 v 夹到 [lo, hi]。
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// floor32 是 math.Floor 的 float32 版本，避免内层循环里的类型转换开销。
func floor32(v float32) float32 {
	f := float32(int(v))
	if v < 0 && f != v {
		f--
	}
	return f
}

// round8 把 0..255 的浮点颜色四舍五入成字节。
func round8(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
