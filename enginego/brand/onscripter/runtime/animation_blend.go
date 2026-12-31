package runtime

// 本文件是 AnimationInfo.cpp 中绘制/混合相关函数的移植，只保留标量路径。
//
// 原版在小端机器上用字节指针访问像素的第 4 个字节作为 alpha；Go 的 Surface
// 是 []uint32（0xAARRGGBB），所以 alpha 统一取 uint8(p>>24)。
// 所有 USE_SIMD / Parallel 分支都忽略：标量宏（BLEND_PIXEL 等）才是语义参考。

// 通道掩码，与原版 RMASK/GMASK/BMASK/AMASK/RBMASK 一致。
const (
	animRMask  = 0x00ff0000
	animGMask  = 0x0000ff00
	animBMask  = 0x000000ff
	animAMask  = 0xff000000
	animRBMask = animRMask | animBMask
)

// animTexARGB8888 是原版 SDL_PIXELFORMAT_ARGB8888 的数值。
// Go 端口只有 32 位 0xAARRGGBB 一种纹理格式。
const animTexARGB8888 uint32 = 0x16662004

// animInvAlphaLUT 对应 AnimationInfo 构造时初始化的 inv_alpha_lut。
// 注意原版循环只填到 254，下标 255 保持 0，这里保持一致。
var animInvAlphaLUT = func() [256]uint32 {
	var lut [256]uint32
	lut[0] = 255
	for i := 1; i < 255; i++ {
		lut[i] = 0xffff / uint32(i)
	}
	return lut
}()

// animBlendPixel 对应 BLEND_PIXEL 的标量版本。
func animBlendPixel(src, dst, mask2 uint32) uint32 {
	temp := dst & 0xff00ff
	maskRB := (((((src & 0xff00ff) - temp) * mask2) >> 8) + temp) & 0xff00ff
	temp = dst & 0x00ff00
	maskG := (((((src & 0x00ff00) - temp) * mask2) >> 8) + temp) & 0x00ff00
	return maskRB | maskG | 0xff000000
}

// animAddBlendRain 对应 rainAddBlendPixel32 的标量版本：逐通道饱和相加，
// 保留目标像素的 alpha 字节（原版只遍历内存前 3 个字节）。
func animAddBlendRain(dst, src uint32) uint32 {
	out := dst & 0xff000000
	for shift := uint(0); shift < 24; shift += 8 {
		v := int((dst>>shift)&0xff) + int((src>>shift)&0xff)
		if v > 255 {
			v = 255
		}
		out |= uint32(v) << shift
	}
	return out
}

// animAddBlendPixel 对应 ADDBLEND_PIXEL 的标量版本。
func animAddBlendPixel(src, dst, mask2 uint32) uint32 {
	maskRB := (dst & animRBMask) + (((src & animRBMask) * mask2 >> 8) & animRBMask)
	if maskRB&animAMask != 0 {
		maskRB |= animRMask
	}
	if maskRB&animGMask != 0 {
		maskRB |= animBMask
	}
	maskG := (dst & animGMask) + (((src & animGMask) * mask2 >> 8) & animGMask)
	if maskG&animRMask != 0 {
		maskG |= animGMask
	}
	return (maskRB & animRBMask) | (maskG & animGMask) | 0xff000000
}

// animSubBlendPixel 对应 SUBBLEND_PIXEL 的标量版本。
func animSubBlendPixel(src, dst, mask2 uint32) uint32 {
	maskR := (dst & animRMask) - (((src & animRMask) * mask2 >> 8) & animRMask)
	if maskR&animAMask != 0 {
		maskR = 0
	}
	maskG := (dst & animGMask) - (((src & animGMask) * mask2 >> 8) & animGMask)
	if maskG&^uint32(animGMask|animBMask) != 0 {
		maskG = 0
	}
	maskB := (dst & animBMask) - (((src & animBMask) * mask2 >> 8) & animBMask)
	if maskB&^uint32(animBMask) != 0 {
		maskB = 0
	}
	return (maskR & animRMask) | (maskG & animGMask) | (maskB & animBMask) | 0xff000000
}

// BlendOnSurface 对应 AnimationInfo::blendOnSurface：把当前 cell 按 alpha
// 混合到 dst。pitch 恒等于 Surface.W（像素连续存储）。
func (a *Animation) BlendOnSurface(dst *Surface, dstX, dstY int, clip Rect, alpha int) {
	if a.ImageSurface == nil || dst == nil {
		return
	}

	dstRect := Rect{X: dstX, Y: dstY, W: a.Pos.W, H: a.Pos.H}
	var srcRect Rect
	if doClipping(&dstRect, clip, &srcRect) != 0 {
		return
	}
	if alpha == 0 {
		return
	}

	// 原版假定 clip 在目标画布内；这里补一次防御性裁剪，避免越界写。
	if dstRect.X < 0 {
		srcRect.X -= dstRect.X
		dstRect.W += dstRect.X
		dstRect.X = 0
	}
	if dstRect.Y < 0 {
		srcRect.Y -= dstRect.Y
		dstRect.H += dstRect.Y
		dstRect.Y = 0
	}
	if dstRect.X+dstRect.W > dst.W {
		dstRect.W = dst.W - dstRect.X
	}
	if dstRect.Y+dstRect.H > dst.H {
		dstRect.H = dst.H - dstRect.Y
	}
	if dstRect.W <= 0 || dstRect.H <= 0 {
		return
	}

	alpha &= 0xff
	img := a.ImageSurface
	pitch := img.W

	cellOffset := 0
	if a.NumOfCells > 0 {
		cellOffset = img.W * a.CurrentCell / a.NumOfCells
	}
	srcStart := pitch*srcRect.Y + cellOffset + srcRect.X
	dstStart := dst.W*dstRect.Y + dstRect.X

	for i := 0; i < dstRect.H; i++ {
		si := srcStart + pitch*i
		di := dstStart + dst.W*i
		if a.BlendingMode == BlendAdd {
			// 原版标量加法混合：跳过全透明像素，不做 alpha 加权。
			for j := 0; j < dstRect.W; j++ {
				s := img.Pix[si]
				if s != animAMask {
					dst.Pix[di] = animAddBlendRain(dst.Pix[di], s)
				}
				si++
				di++
			}
			continue
		}
		srcRow := img.Pix[si : si+dstRect.W]
		dstRow := dst.Pix[di : di+dstRect.W]
		for j, pixel := range srcRow {
			coverage := uint32(Alpha(pixel))
			// Match the reference SIMD path's transparent and opaque cases
			// without touching the destination for transparent sprite pixels.
			if coverage == 255 && alpha == 255 {
				dstRow[j] = pixel
			} else if coverage != 0 {
				dstRow[j] = animBlendPixel(pixel, dstRow[j], coverage*uint32(alpha)>>8)
			}
		}
	}
}

// animBlendLine 对应 blendOnSurface2 里 Blender::blendLine 的标量版本。
func (a *Animation) animBlendLine(line []uint32, size int, dst *Surface, dstIdx *int, alpha uint8) {
	di := *dstIdx
	switch a.BlendingMode {
	case BlendNormal:
		for i := 0; i < size; i++ {
			if di >= 0 && di < len(dst.Pix) {
				mask2 := (uint32(Alpha(line[i])) * uint32(alpha)) >> 8
				dst.Pix[di] = animBlendPixel(line[i], dst.Pix[di], mask2)
			}
			di++
		}
	case BlendAdd:
		for i := 0; i < size; i++ {
			if di >= 0 && di < len(dst.Pix) {
				mask2 := (uint32(Alpha(line[i])) * uint32(alpha)) >> 8
				dst.Pix[di] = animAddBlendPixel(line[i], dst.Pix[di], mask2)
			}
			di++
		}
	default: // BLEND_SUB
		for i := 0; i < size; i++ {
			if di >= 0 && di < len(dst.Pix) {
				mask2 := (uint32(Alpha(line[i])) * uint32(alpha)) >> 8
				dst.Pix[di] = animSubBlendPixel(line[i], dst.Pix[di], mask2)
			}
			di++
		}
	}
	*dstIdx = di
}

// BlendOnSurface2 对应 AnimationInfo::blendOnSurface2：按仿射矩阵做逆投影，
// 逐行扫描光栅化后混合。只有标量路径。
func (a *Animation) BlendOnSurface2(dst *Surface, dstX, dstY int, clip Rect, alpha int) {
	if a.ImageSurface == nil || dst == nil {
		return
	}
	if a.ScaleX == 0 || a.ScaleY == 0 {
		return
	}

	// 包围盒投影后与 clip 求交。
	minXY := [2]int{a.BoundingRect.X, a.BoundingRect.Y}
	maxXY := [2]int{a.BoundingRect.X + a.BoundingRect.W - 1, a.BoundingRect.Y + a.BoundingRect.H - 1}

	if maxXY[0] < clip.X {
		return
	}
	if maxXY[0] >= clip.X+clip.W {
		maxXY[0] = clip.X + clip.W - 1
	}
	if minXY[0] >= clip.X+clip.W {
		return
	}
	if minXY[0] < clip.X {
		minXY[0] = clip.X
	}
	if maxXY[1] < clip.Y {
		return
	}
	if maxXY[1] >= clip.Y+clip.H {
		maxXY[1] = clip.Y + clip.H - 1
	}
	if minXY[1] >= clip.Y+clip.H {
		return
	}
	if minXY[1] < clip.Y {
		minXY[1] = clip.Y
	}

	if minXY[1] < 0 {
		minXY[1] = 0
	}
	if maxXY[1] >= dst.H {
		maxXY[1] = dst.H - 1
	}

	alpha &= 0xff
	img := a.ImageSurface
	pitch := img.W
	cx2 := a.AffinePos.X*2 + a.AffinePos.W // 中心 x 乘 2
	cy2 := a.AffinePos.Y*2 + a.AffinePos.H // 中心 y 乘 2

	var srcRect [2][2]int // 裁剪后的源图包围盒
	srcRect[0][0] = a.AffinePos.X
	srcRect[0][1] = a.AffinePos.Y
	srcRect[1][0] = a.AffinePos.X + a.AffinePos.W - 1
	srcRect[1][1] = a.AffinePos.Y + a.AffinePos.H - 1
	if srcRect[0][0] < 0 {
		srcRect[0][0] = 0
	}
	if srcRect[0][1] < 0 {
		srcRect[0][1] = 0
	}
	if srcRect[1][0] >= a.Pos.W {
		srcRect[1][0] = a.Pos.W - 1
	}
	if srcRect[1][1] >= a.Pos.H {
		srcRect[1][1] = a.Pos.H - 1
	}

	cellw := a.Pos.W * a.CurrentCell

	for y := minXY[1]; y <= maxXY[1]; y++ {
		// 计算该扫描行的起止点。
		rasterMin, rasterMax := minXY[0], maxXY[0]
		for i := 0; i < 4; i++ {
			i2 := (i + 1) & 3
			if a.CornerXY[i][1] == a.CornerXY[i2][1] {
				continue
			}
			x := (a.CornerXY[i2][0]-a.CornerXY[i][0])*(y-a.CornerXY[i][1])/(a.CornerXY[i2][1]-a.CornerXY[i][1]) + a.CornerXY[i][0]
			if a.CornerXY[i2][1]-a.CornerXY[i][1] > 0 {
				if rasterMin < x {
					rasterMin = x
				}
			} else if rasterMax > x {
				rasterMax = x
			}
		}

		if rasterMin < 0 {
			rasterMin = 0
		}
		if rasterMax >= dst.W {
			rasterMax = dst.W - 1
		}

		di := dst.W*y + rasterMin

		// 逆投影。
		xOffset2 := (a.InvMat[0][1] * (y - dstY) >> 9) + cx2
		yOffset2 := (a.InvMat[1][1] * (y - dstY) >> 9) + cy2
		if rasterMax-rasterMin+1 <= 0 {
			continue
		}
		line := make([]uint32, rasterMax-rasterMin+1)
		linePos := 0
		for x := rasterMin - dstX; x <= rasterMax-dstX; x++ {
			x2 := ((a.InvMat[0][0] * x >> 9) + xOffset2) >> 1
			y2 := ((a.InvMat[1][0] * x >> 9) + yOffset2) >> 1

			if x2 < srcRect[0][0] || x2 >= srcRect[1][0] ||
				y2 < srcRect[0][1] || y2 >= srcRect[1][1] {
				a.animBlendLine(line, linePos, dst, &di, uint8(alpha))
				// 原版在 blendLine 已推进指针后又加了一次 line_pos；为保真保持一致。
				di += linePos
				linePos = 0
				continue
			}

			line[linePos] = img.Pix[pitch*y2+x2+cellw]
			linePos++
		}
		a.animBlendLine(line, linePos, dst, &di, uint8(alpha))
	}
}

// BlendText 对应 AnimationInfo::blendText：把字形 alpha（存放在 surface
// 像素的高字节）着色后混合到图片表面。原版 surface 是 8 位掩码图，这里按
// Go 的 32 位 Surface 约定取 alpha 通道。
func (a *Animation) BlendText(surface *Surface, dstX, dstY int, color [3]uint8, clip *Rect, rotateFlag bool) {
	if a.ImageSurface == nil || surface == nil {
		return
	}

	dstRect := Rect{X: dstX, Y: dstY, W: surface.W, H: surface.H}
	if rotateFlag {
		dstRect.W = surface.H
		dstRect.H = surface.W
	}
	srcRect := Rect{}
	var clipped Rect

	// 第一次裁剪：窗口。
	if clip != nil {
		if doClipping(&dstRect, *clip, &clipped) != 0 {
			return
		}
		srcRect.X += clipped.X
		srcRect.Y += clipped.Y
	}

	// 第二次裁剪：图片表面。
	clipRect := Rect{W: a.ImageSurface.W, H: a.ImageSurface.H}
	if doClipping(&dstRect, clipRect, &clipped) != 0 {
		return
	}
	srcRect.X += clipped.X
	srcRect.Y += clipped.Y

	srcColor1 := uint32(color[0])<<16 | uint32(color[2])
	srcColor2 := uint32(color[1]) << 8
	srcColor := srcColor1 | srcColor2 | 0xff000000

	cellOffset := 0
	if a.NumOfCells > 0 {
		cellOffset = a.ImageSurface.W * a.CurrentCell / a.NumOfCells
	}
	di := a.ImageSurface.W*dstRect.Y + cellOffset + dstRect.X

	blend := func(srcPix uint32) {
		mask2 := uint32(Alpha(srcPix))
		switch {
		case mask2 == 255:
			a.ImageSurface.Pix[di] = srcColor
		case mask2 != 0:
			dstAlpha := a.ImageSurface.Pix[di] >> 24
			mask1 := ((0xff ^ mask2) * dstAlpha) >> 8
			dstAlpha = animInvAlphaLUT[mask1+mask2]
			maskRB := (a.ImageSurface.Pix[di]&0xff00ff)*mask1 + srcColor1*mask2
			maskRB = (((maskRB >> 16) * dstAlpha) & 0x00ff0000) |
				((((maskRB & 0xffff) * dstAlpha) >> 16) & 0xff)
			maskG := (((a.ImageSurface.Pix[di]&0x00ff00)*mask1 + srcColor2*mask2) * dstAlpha >> 16) & 0x00ff00
			a.ImageSurface.Pix[di] = maskRB | maskG | ((mask1 + mask2) << 24)
		}
	}

	if !rotateFlag {
		si := surface.W*srcRect.Y + srcRect.X
		for i := dstRect.H; i != 0; i-- {
			for j := dstRect.W; j != 0; j-- {
				blend(surface.Pix[si])
				si++
				di++
			}
			di += a.ImageSurface.W - dstRect.W
			si += surface.W - dstRect.W
		}
	} else {
		for i := 0; i < dstRect.H; i++ {
			si := surface.W*(surface.H-srcRect.X-1) + srcRect.Y + i
			for j := dstRect.W; j != 0; j-- {
				blend(surface.Pix[si])
				si -= surface.W
				di++
			}
			di += a.ImageSurface.W - dstRect.W
		}
	}
}

// AllocSurface 对应 allocSurface。Go 端口只有 32 位 ARGB8888，
// 相当于 SDL_CreateRGBSurface 的零初始化（全透明）。
func (a *Animation) AllocSurface(w, h int) *Surface {
	return NewTransparentSurface(w, h)
}

// Alloc32BitSurface 对应 alloc32bitSurface：RGB565 也提升为 32 位 ARGB8888。
func (a *Animation) Alloc32BitSurface(w, h int) *Surface {
	return a.AllocSurface(w, h)
}

// AllocImage 对应 allocImage：尺寸变化时重建图片表面，并重置位置信息。
func (a *Animation) AllocImage(w, h int) {
	if a.ImageSurface == nil || a.ImageSurface.W != w || a.ImageSurface.H != h {
		a.DeleteSurface(false)
		a.ImageSurface = a.AllocSurface(w, h)
	}

	a.AbsFlag = true
	a.Pos.W = w
	if a.NumOfCells > 0 { // 原版直接除，Go 里避免除零
		a.Pos.W = w / a.NumOfCells
	}
	a.Pos.H = h

	a.AffinePos = Rect{X: 0, Y: 0, W: a.Pos.W, H: a.Pos.H}
}

// CopySurface 对应 copySurface：把 surface 的一块区域原样拷到图片表面。
func (a *Animation) CopySurface(surface *Surface, srcRect, dstRect *Rect) {
	if a.ImageSurface == nil || surface == nil {
		return
	}

	_dst := Rect{}
	if dstRect != nil {
		_dst = *dstRect
	}

	_src := Rect{W: surface.W, H: surface.H}
	if srcRect != nil {
		_src = *srcRect
	}

	if _src.X >= surface.W || _src.Y >= surface.H {
		return
	}

	if _src.X+_src.W >= surface.W {
		_src.W = surface.W - _src.X
	}
	if _src.Y+_src.H >= surface.H {
		_src.H = surface.H - _src.Y
	}

	if _dst.X+_src.W > a.ImageSurface.W {
		_src.W = a.ImageSurface.W - _dst.X
	}
	if _dst.Y+_src.H > a.ImageSurface.H {
		_src.H = a.ImageSurface.H - _dst.Y
	}

	// 原版在非法参数下会越界写；Go 里直接放弃。
	if _src.W <= 0 || _src.H <= 0 || _dst.X < 0 || _dst.Y < 0 {
		return
	}

	for i := 0; i < _src.H; i++ {
		d := a.ImageSurface.W*(_dst.Y+i) + _dst.X
		s := surface.W*(_src.Y+i) + _src.X
		copy(a.ImageSurface.Pix[d:d+_src.W], surface.Pix[s:s+_src.W])
	}
}

// Fill 对应 fill：用 ARGB 颜色填满图片表面。
// Go 端口固定 ARGB8888，各通道没有 loss，直接移位即可。
func (a *Animation) Fill(r, g, b, alpha uint8) {
	if a.ImageSurface == nil {
		return
	}
	rgb := uint32(r)<<16 | uint32(g)<<8 | uint32(b) | uint32(alpha)<<24
	for i := range a.ImageSurface.Pix {
		a.ImageSurface.Pix[i] = rgb
	}
}

// SetupImageAlpha 对应 setupImageAlpha：按 trans_mode 生成/改写 alpha 通道。
// surface 原地修改并返回；TRANS_ALPHA 且源图无 alpha 时，原版会新建一张
// 半宽的表面并返回它，这里同样处理。orig_pos 记录原始尺寸。
func (a *Animation) SetupImageAlpha(surface, surfaceMask *Surface, hasAlpha bool) *Surface {
	if surface == nil {
		return nil
	}

	w, h := surface.W, surface.H
	a.OrigPos.W, a.OrigPos.H = w, h

	cells := a.NumOfCells
	w2 := w
	if cells > 0 { // 原版直接除，Go 里避免除零
		w2 = w / cells
	}

	refColor := uint32(0)
	switch a.TransMode {
	case TransTopLeft:
		if len(surface.Pix) > 0 {
			refColor = surface.Pix[0]
		}
	case TransTopRight:
		if surface.W > 0 && len(surface.Pix) > 0 {
			refColor = surface.Pix[surface.W-1]
		}
	case TransDirect:
		refColor = uint32(a.DirectColor[0])<<16 | uint32(a.DirectColor[1])<<8 | uint32(a.DirectColor[2])
	}
	refColor &= 0xffffff

	if a.TransMode == TransAlpha && !hasAlpha {
		// 源图是“左右并排”的两半：左半是颜色，右半的蓝通道取反作为 alpha。
		w22 := w2 / 2
		w3 := w22 * cells
		a.OrigPos.W = w3
		out := NewTransparentSurface(w3, h)

		src, dst := 0, 0
		for i := 0; i < h; i++ {
			for c := 0; c < cells; c++ {
				for j := 0; j < w22; j++ {
					p := surface.Pix[src]
					m := surface.Pix[src+w22]
					out.Pix[dst] = (p & 0x00ffffff) | (uint32(uint8(m)^0xff) << 24)
					src++
					dst++
				}
				src += w2 - w22
			}
			src += surface.W - w2*cells
			dst += out.W - w22*cells
		}
		return out
	}

	if a.TransMode == TransMask {
		if surfaceMask != nil {
			mw := surfaceMask.W
			mwh := surfaceMask.W * surfaceMask.H

			i2 := 0
			src := 0
			for i := 0; i < h; i++ {
				for c := 0; c < cells; c++ {
					j2 := 0
					for j := 0; j < w2; j++ {
						// 原版 j2 的判断在使用之后，越界时会读到下一行；这里加边界保护。
						var m uint32
						if i2+j2 < len(surfaceMask.Pix) {
							m = surfaceMask.Pix[i2+j2]
						}
						if src < len(surface.Pix) {
							surface.Pix[src] = (surface.Pix[src] & 0x00ffffff) | (uint32(uint8(m)^0xff) << 24)
						}
						src++
						if j2 >= mw {
							j2 = 0
						} else {
							j2++
						}
					}
				}
				if i2 >= mwh {
					i2 = 0
				} else {
					i2 += mw
				}
			}
		}
	} else if a.TransMode == TransTopLeft || a.TransMode == TransTopRight || a.TransMode == TransDirect {
		for i := range surface.Pix {
			if surface.Pix[i]&0xffffff == refColor {
				surface.Pix[i] &= 0x00ffffff
			} else {
				surface.Pix[i] |= 0xff000000
			}
		}
	} else if a.TransMode == TransString {
		// alpha 本来就在像素高字节；原版写回的也是同一个值，等价于不变。
	} else if a.TransMode != TransAlpha { // TRANS_COPY 等
		for i := range surface.Pix {
			surface.Pix[i] |= 0xff000000
		}
	}

	return surface
}

// SetImage 对应 setImage：接管 surface 并同步尺寸信息。
// 原版由调用方传入 texture_format；Go 端口固定 ARGB8888。
func (a *Animation) SetImage(surface *Surface) {
	if surface == nil {
		return
	}
	a.TextureFormat = animTexARGB8888
	a.ImageSurface = surface // 调用前应先 DeleteSurface
	a.AllocImage(surface.W, surface.H)
}
