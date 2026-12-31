// 对应上游 alpha_plane.c 与 image.c 的 alpha 平面部分，以及 ags.c 里操作
// alpha 平面的包装函数。
//
// 数据模型：Surface.Alpha 与上游 surface_t.alpha 同构，每像素 1 字节；
// 像素本身仍是原始值（8bpp 下标 / RGB565 / RGB888）。
//
// 与 draw.go 的边界：draw.go 处理“像素+alpha”的合成拷贝（阴影/透明）；
// 本文件只处理 alpha 平面自身的读写，以及 alpha 与颜色通道之间的拷贝。
//
// depth == 8 时的行为与上游一致：所有 alpha 相关函数直接返回（8bpp 没有
// alpha 平面）。
//
// 未移植：image_setdepth 只是给函数指针赋值的分派设置；Go 版本在
// copyFromAlpha/copyToAlpha 里按 DIB.Depth 运行时分支，不需要它。
package gfx

// alphaSetPixels 对应 alpha_set_pixels：从 src 的 srcOffset 开始，每行
// 取 w 字节、行距 srcPitch，写进 dst 的 alpha 平面。
func alphaSetPixels(dst *Surface, dx, dy, w, h int, src []byte, srcOffset, srcPitch int) {
	if dst == nil || dst.Alpha == nil {
		return
	}
	for row := 0; row < h; row++ {
		py := dy + row
		if py < 0 || py >= dst.Height {
			continue
		}
		so := srcOffset + row*srcPitch
		for x := 0; x < w; x++ {
			px := dx + x
			if px < 0 || px >= dst.Width {
				continue
			}
			if so+x < 0 || so+x >= len(src) {
				continue
			}
			dst.Alpha[py*dst.Width+px] = src[so+x]
		}
	}
}

// AlphaGetPixel 对应 ags_alpha_getPixel。
//
// 上游把 vmvar_t* 强转成 uint8_t* 只写低字节，高字节保持不变；Go 里直接
// 返回完整值（高字节为 0）。无效坐标返回 0。
func (a *AGS) AlphaGetPixel(x, y int) uint16 {
	if a.WorldDepth == 8 {
		return 0
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParamXY(&x, &y) {
		return 0
	}
	return uint16(a.DIB.Alpha[y*a.DIB.Width+x])
}

// AlphaSetPixel 对应 ags_alpha_setPixel。
//
// 上游先把调用者给的 (x,y) 裁到画布内，再用裁掉的偏移去定位调用者缓冲区
// b：offset = |savey-y|*savew + |savex-x|，行距仍是原始宽度 savew。
func (a *AGS) AlphaSetPixel(x, y, w, h int, b []byte) {
	savex, savey, savew := x, y, w
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&x, &y, &w, &h) {
		return
	}
	offset := absInt(savey-y)*savew + absInt(savex-x)
	alphaSetPixels(a.DIB, x, y, w, h, b, offset, savew)
}

// AlphaUppercut 对应 ags_alpha_uppercut → alpha_uppercut：alpha >= s 的
// 像素改成 d。
func (a *AGS) AlphaUppercut(sx, sy, w, h, s, d int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&sx, &sy, &w, &h) {
		return
	}
	alpha := a.DIB.Alpha
	ss, dd := uint8(s), uint8(d)
	for y := 0; y < h; y++ {
		base := (sy+y)*a.DIB.Width + sx
		for x := 0; x < w; x++ {
			if alpha[base+x] >= ss {
				alpha[base+x] = dd
			}
		}
	}
}

// AlphaLowercut 对应 ags_alpha_lowercut → alpha_lowercut：alpha <= s 的
// 像素改成 d。
func (a *AGS) AlphaLowercut(sx, sy, w, h, s, d int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&sx, &sy, &w, &h) {
		return
	}
	alpha := a.DIB.Alpha
	ss, dd := uint8(s), uint8(d)
	for y := 0; y < h; y++ {
		base := (sy+y)*a.DIB.Width + sx
		for x := 0; x < w; x++ {
			if alpha[base+x] <= ss {
				alpha[base+x] = dd
			}
		}
	}
}

// AlphaSetLevel 对应 ags_alpha_setLevel → alpha_set_level。
func (a *AGS) AlphaSetLevel(x, y, w, h, lv int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&x, &y, &w, &h) {
		return
	}
	v := uint8(lv)
	for row := 0; row < h; row++ {
		base := (y+row)*a.DIB.Width + x
		for i := 0; i < w; i++ {
			a.DIB.Alpha[base+i] = v
		}
	}
}

// AlphaCopyArea 对应 ags_alpha_copyArea → alpha_copy_area。
//
// 目标是 alpha 平面，源和目标可能重叠：向上移动时从最后一行往前拷，
// 其余情况从前往后。Go 的 copy 本身按 memmove 处理重叠，所以顺序只是
// 为了与上游的读写顺序一致。
func (a *AGS) AlphaCopyArea(sx, sy, w, h, dx, dy int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	alpha := a.DIB.Alpha
	stride := a.DIB.Width
	if sy <= dy && dy < sy+h {
		for row := h - 1; row >= 0; row-- {
			copy(alpha[(dy+row)*stride+dx:(dy+row)*stride+dx+w],
				alpha[(sy+row)*stride+sx:(sy+row)*stride+sx+w])
		}
	} else {
		for row := 0; row < h; row++ {
			copy(alpha[(dy+row)*stride+dx:(dy+row)*stride+dx+w],
				alpha[(sy+row)*stride+sx:(sy+row)*stride+sx+w])
		}
	}
}

// CopyFromAlpha 对应 ags_copyFromAlpha → image_copy_from_alpha：
// 把 alpha 平面的值写进像素的某个颜色通道。
func (a *AGS) CopyFromAlpha(sx, sy, w, h, dx, dy int, flag AlphaCopyType) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyFromAlpha(sx, sy, w, h, dx, dy, flag)
}

// CopyToAlpha 对应 ags_copyToAlpha → image_copy_to_alpha：
// 把像素的某个颜色通道写进 alpha 平面。
func (a *AGS) CopyToAlpha(sx, sy, w, h, dx, dy int, flag AlphaCopyType) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || a.DIB.Alpha == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyToAlpha(sx, sy, w, h, dx, dy, flag)
}

// copyFromAlpha 对应 image_copy_from_alpha16 / 24 的分支表。
// 16bpp 画布：像素是 RGB565；24bpp：0x00RRGGBB。
func (a *AGS) copyFromAlpha(sx, sy, w, h, dx, dy int, flag AlphaCopyType) {
	s := a.DIB
	for row := 0; row < h; row++ {
		syy, dyy := sy+row, dy+row
		if syy < 0 || syy >= s.Height || dyy < 0 || dyy >= s.Height {
			continue
		}
		for x := 0; x < w; x++ {
			sxx, dxx := sx+x, dx+x
			if sxx < 0 || sxx >= s.Width || dxx < 0 || dxx >= s.Width {
				continue
			}
			av := uint32(s.Alpha[syy*s.Width+sxx])
			i := dyy*s.Width + dxx
			p := s.Pix[i]
			switch s.Depth {
			case 16:
				switch flag {
				case To16H:
					// 高字节 = alpha，低字节保留
					s.Pix[i] = av<<8 | (p & 0x00ff)
				case To16L:
					s.Pix[i] = av | (p & 0xff00)
				case To24R:
					s.Pix[i] = uint32(pack565(uint8(av), green565(p), blue565(p)))
				case To24G:
					s.Pix[i] = uint32(pack565(red565(p), uint8(av), blue565(p)))
				case To24B:
					s.Pix[i] = uint32(pack565(red565(p), green565(p), uint8(av)))
				}
			case 24:
				switch flag {
				case To16H, To16L:
					// 上游对 24bpp 画布的 TO_16H/TO_16L 是注释掉的空循环。
				case To24R:
					s.Pix[i] = av<<16 | (p & 0x00ffff)
				case To24G:
					s.Pix[i] = (p & 0xff00ff) | av<<8
				case To24B:
					s.Pix[i] = (p & 0xffff00) | av
				}
			default:
				return // 8bpp 没有 alpha 平面
			}
		}
	}
}

// copyToAlpha 对应 image_copy_to_alpha16 / 24 的分支表。
func (a *AGS) copyToAlpha(sx, sy, w, h, dx, dy int, flag AlphaCopyType) {
	s := a.DIB
	for row := 0; row < h; row++ {
		syy, dyy := sy+row, dy+row
		if syy < 0 || syy >= s.Height || dyy < 0 || dyy >= s.Height {
			continue
		}
		for x := 0; x < w; x++ {
			sxx, dxx := sx+x, dx+x
			if sxx < 0 || sxx >= s.Width || dxx < 0 || dxx >= s.Width {
				continue
			}
			p := s.Pix[syy*s.Width+sxx]
			var av uint8
			switch s.Depth {
			case 16:
				switch flag {
				case From16H:
					av = uint8(p >> 8)
				case From16L:
					av = uint8(p)
				case From24R:
					av = red565(p)
				case From24G:
					av = green565(p)
				case From24B:
					av = blue565(p)
				}
			case 24:
				switch flag {
				case From16H:
					av = uint8(pack565(uint8(p>>16), uint8(p>>8), uint8(p)) >> 8)
				case From16L:
					av = uint8(pack565(uint8(p>>16), uint8(p>>8), uint8(p)))
				case From24R:
					av = uint8(p >> 16)
				case From24G:
					av = uint8(p >> 8)
				case From24B:
					av = uint8(p)
				}
			default:
				return
			}
			s.Alpha[dyy*s.Width+dxx] = av
		}
	}
}
