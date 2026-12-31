package runtime

// 本文件是 ONScripter_image.cpp 的移植，只保留标量参考路径。
//
// 像素格式固定为 0xAARRGGBB（ARGB8888）：
// Rmask=0x00ff0000 Gmask=0x0000ff00 Bmask=0x000000ff Amask=0xff000000。
// 原版按 SDL_PixelFormat 的掩码与位深分支的地方，这里都收敛成一条路径。

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"kizuna/enginego/brand/onscripter/archive"
)

// LoadImage 对应 ONScripter::loadImage：从文件名或 ">矩形" 描述创建画布。
// 固定 32 位格式，原版的格式转换分支恒为恒等。
func (e *Engine) LoadImage(filename string, hasAlpha *bool, location *int, alpha []byte) *Surface {
	if filename == "" {
		return nil
	}
	if location != nil {
		*location = archive.ArchiveTypeNone
	}
	var tmp *Surface
	if filename[0] == '>' {
		tmp = e.CreateRectangleSurface(filename, hasAlpha, alpha)
	} else {
		tmp = e.CreateSurfaceFromFile(filename, hasAlpha, location)
	}
	return tmp
}

// CreateRectangleSurface 解析 ">w,h,#rrggbb #rrggbb ..." 形式的矩形图片：
// 每个颜色占等宽的一条竖带。
func (e *Engine) CreateRectangleSurface(filename string, hasAlpha *bool, alpha []byte) *Surface {
	c, w, h := 1, 0, 0
	decimalFlag := false
	for c < len(filename) && filename[c] != 0x0a {
		ch := filename[c]
		if !decimalFlag && ch >= '0' && ch <= '9' {
			w = w*10 + int(ch-'0')
		}
		if ch == '.' {
			decimalFlag = true
		}
		if ch == ',' {
			c++
			break
		}
		c++
	}

	decimalFlag = false
	for c < len(filename) && filename[c] != 0x0a {
		ch := filename[c]
		if !decimalFlag && ch >= '0' && ch <= '9' {
			h = h*10 + int(ch-'0')
		}
		if ch == '.' {
			decimalFlag = true
		}
		if ch == ',' {
			c++
			break
		}
		c++
	}

	for c < len(filename) && (filename[c] == ' ' || filename[c] == '\t') {
		c++
	}
	n := 0
	c2 := c
	for c < len(filename) && filename[c] == '#' {
		n++
		c += 7
		for c < len(filename) && (filename[c] == ' ' || filename[c] == '\t') {
			c++
		}
	}

	tmp := NewTransparentSurface(w, h)
	c = c2
	for i := 0; i < n; i++ {
		if c+7 > len(filename) {
			break
		}
		var col [3]uint8
		e.ReadColor(&col, filename[c:])
		c += 7
		for c < len(filename) && (filename[c] == ' ' || filename[c] == '\t') {
			c++
		}
		a := uint8(0xff)
		if len(alpha) > 0 {
			a = alpha[0]
		}
		rect := Rect{X: w * i / n, Y: 0, H: h}
		rect.W = w*(i+1)/n - rect.X
		if i == n-1 {
			rect.W = w - rect.X
		}
		tmp.FillRect(rect, ARGB(col[0], col[1], col[2], a))
	}

	if hasAlpha != nil {
		// 固定格式始终带 alpha 通道（原版 32 位构建同样如此）。
		*hasAlpha = true
	}
	return tmp
}

// CreateSurfaceFromFile 从归档/松散文件读入并解码图片。
func (e *Engine) CreateSurfaceFromFile(filename string, hasAlpha *bool, location *int) *Surface {
	if e.Script.Reader == nil {
		return nil
	}
	data := e.Script.Reader.ReadFile(filename)
	if data == nil {
		return nil
	}

	if e.FilelogFlag {
		e.Script.FindAndAddLog(&e.Script.LogInfo[FileLog], filename, true)
	}
	// 原版用 tmp_image_buf 复用缓冲；Go 交给 GC，只保留统计。
	e.MeanSizeOfLoadedImages += uint64(len(data) * 6 / 5)
	e.NumLoadedImages++

	tmp := decodeImageBytes(data)
	if tmp != nil && hasAlpha != nil {
		// 原版：surface 有 Amask 或是 PNG 就算带 alpha。
		*hasAlpha = imgIsPNG(data) || imgSurfaceHasAlpha(tmp)
	}
	if location != nil {
		*location = archive.ArchiveTypeNone
	}
	return tmp
}

// decodeImageBytes 解码 PNG/JPEG/GIF/BMP/WebP 为 0xAARRGGBB 的 Surface。
// image.Image 给出的是预乘 alpha 的 16 位通道，先经 NRGBAModel 还原成
// 直通 alpha，才能与 ONScripter 的像素语义一致。
func decodeImageBytes(data []byte) *Surface {
	if len(data) == 0 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return NewTransparentSurface(0, 0)
	}
	s := NewTransparentSurface(w, h)

	switch src := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			row := src.Pix[y*src.Stride : y*src.Stride+w*4]
			dst := s.Pix[y*w : (y+1)*w]
			for x := range dst {
				o := x * 4
				dst[x] = ARGB(row[o], row[o+1], row[o+2], row[o+3])
			}
		}
		return s
	case *image.RGBA:
		for y := 0; y < h; y++ {
			row := src.Pix[y*src.Stride : y*src.Stride+w*4]
			dst := s.Pix[y*w : (y+1)*w]
			for x := range dst {
				o := x * 4
				r, g, b, a := row[o], row[o+1], row[o+2], row[o+3]
				switch a {
				case 0:
					dst[x] = 0
				case 255:
					dst[x] = ARGB(r, g, b, a)
				default:
					// Undo premultiplication with the same rounding as
					// color.NRGBAModel's 16-bit conversion.
					r = uint8((uint32(r) * 0xffff / uint32(a)) >> 8)
					g = uint8((uint32(g) * 0xffff / uint32(a)) >> 8)
					b = uint8((uint32(b) * 0xffff / uint32(a)) >> 8)
					dst[x] = ARGB(r, g, b, a)
				}
			}
		}
		return s
	case *image.YCbCr:
		// JPEG backgrounds are opaque YCbCr. Work on the typed planes
		// directly, avoiding image.Image.At and Color interfaces per pixel.
		for y := 0; y < h; y++ {
			yOffset := src.YOffset(b.Min.X, b.Min.Y+y)
			dst := s.Pix[y*w : (y+1)*w]
			for x := range dst {
				c := src.COffset(b.Min.X+x, b.Min.Y+y)
				r, g, blue := color.YCbCrToRGB(src.Y[yOffset+x], src.Cb[c], src.Cr[c])
				dst[x] = ARGB(r, g, blue, 255)
			}
		}
		return s
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			n := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			s.Pix[y*w+x] = ARGB(n.R, n.G, n.B, n.A)
		}
	}
	return s
}

// imgIsPNG 判断文件头是否是 PNG（原版 is_png）。
func imgIsPNG(data []byte) bool {
	return len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n"
}

// imgSurfaceHasAlpha 报告画布是否有非不透明像素。
func imgSurfaceHasAlpha(s *Surface) bool {
	for _, p := range s.Pix {
		if p>>24 != 0xff {
			return true
		}
	}
	return false
}

// ResizeSurface 是 ONScripter::resizeSurface 的移植：保留原版的临时缓冲
// 大小记账，实际缩放由 resize.go 的 ResizeSurface 完成。
func (e *Engine) ResizeSurface(src, dst *Surface) int {
	if src != nil {
		need := src.W*(src.H+1)*4 + 4
		if len(e.ResizeBuffer) < need {
			e.ResizeBuffer = make([]byte, need)
		}
	}
	return ResizeSurface(src, dst)
}

// imgBlendPixelMask 对应 BLEND_PIXEL_MASK 的 32 位标量版本。
func imgBlendPixelMask(src1, src2, mask2 uint32) uint32 {
	temp := src1 & 0xff00ff
	maskRB := (((((src2 & 0xff00ff) - temp) * mask2) >> 8) + temp) & 0xff00ff
	temp = src1 & 0x00ff00
	maskG := (((((src2 & 0x00ff00) - temp) * mask2) >> 8) + temp) & 0x00ff00
	return maskRB | maskG
}

// imgAlphaBlendMask 对应 alphaBlend32 的标量版本：mask 是遮罩图的一整行，
// 从 rectX 开始循环取样。
func imgAlphaBlendMask(src1, src2, dst, mask []uint32, maskValue, overflowMask uint32, maskW, rectX, rectW int) {
	if maskW <= 0 {
		return
	}
	j2 := rectX
	for j := 0; j < rectW; j++ {
		var mask2, m uint32
		if j2 >= 0 && j2 < len(mask) {
			m = mask[j2] & 0xff
		}
		if maskValue > m {
			mask2 = maskValue - m
			if mask2&overflowMask != 0 {
				mask2 = 0xff
			}
		}
		dst[j] = imgBlendPixelMask(src1[j], src2[j], mask2)
		if j2 >= maskW {
			j2 = 0
		} else {
			j2++
		}
	}
}

// imgAlphaBlendConst 对应 alphaBlendConst32 的标量版本。
func imgAlphaBlendConst(src1, src2, dst []uint32, mask2 uint32, remain int) {
	for i := 0; i < remain; i++ {
		temp := src1[i] & 0xff00ff
		maskRB := (((((src2[i] & 0xff00ff) - temp) * mask2) >> 8) + temp) & 0xff00ff
		temp = src1[i] & 0x00ff00
		maskG := (((((src2[i] & 0x00ff00) - temp) * mask2) >> 8) + temp) & 0x00ff00
		dst[i] = maskRB | maskG
	}
}

// AlphaBlend 对应 ONScripter::alphaBlend。
// surfaces 依次是 src1、src2、dst（对应原版默认参数），缺省时分别回落到
// effect_src_surface / effect_dst_surface / accumulation_surface。
func (e *Engine) AlphaBlend(maskSurface *Surface, transMode int, maskValue int, clip *Rect, surfaces ...*Surface) {
	rect := e.ScreenRect

	var src1, src2, dst *Surface
	if len(surfaces) > 0 {
		src1 = surfaces[0]
	}
	if len(surfaces) > 1 {
		src2 = surfaces[1]
	}
	if len(surfaces) > 2 {
		dst = surfaces[2]
	}

	if src1 == nil {
		src1 = e.EffectSrcSurface
	}
	if src2 == nil {
		src2 = e.EffectDstSurface
	}
	if dst == nil {
		dst = e.AccumulationSurface
	}
	if src1 == nil || src2 == nil || dst == nil {
		return
	}

	// 裁剪（原版只对 clip 做一次 doClipping）。
	if clip != nil {
		if doClipping(&rect, *clip, nil) != 0 {
			return
		}
	}
	// 防御性裁剪到目标画布，避免越界。
	if rect.X < 0 {
		rect.W += rect.X
		rect.X = 0
	}
	if rect.Y < 0 {
		rect.H += rect.Y
		rect.Y = 0
	}
	if rect.X+rect.W > dst.W {
		rect.W = dst.W - rect.X
	}
	if rect.Y+rect.H > dst.H {
		rect.H = dst.H - rect.Y
	}
	if rect.W <= 0 || rect.H <= 0 {
		return
	}

	// 固定 ARGB8888：最低字节是 B，Bloss=0。
	const lowestLoss = 0
	lowestMask := uint32(0x000000ff)
	overflowMask := ^lowestMask
	if transMode == AlphaBlendFadeMask {
		overflowMask = 0xffffffff
	}
	mask := uint32(maskValue) >> lowestLoss

	if (transMode == AlphaBlendFadeMask || transMode == AlphaBlendCrossfadeMask) && maskSurface != nil {
		if maskSurface.W <= 0 || maskSurface.H <= 0 {
			return
		}
		for i := 0; i < rect.H; i++ {
			y := rect.Y + i
			if y < 0 || y >= src1.H || y >= src2.H {
				continue
			}
			if rect.X < 0 || rect.X+rect.W > src1.W || rect.X+rect.W > src2.W {
				continue
			}
			s1 := src1.W*y + rect.X
			s2 := src2.W*y + rect.X
			d := dst.W*y + rect.X
			m := maskSurface.W * (y % maskSurface.H)
			imgAlphaBlendMask(src1.Pix[s1:s1+rect.W], src2.Pix[s2:s2+rect.W],
				dst.Pix[d:d+rect.W], maskSurface.Pix[m:],
				mask, overflowMask, maskSurface.W, rect.X, rect.W)
		}
	} else {
		mask2 := mask & lowestMask
		for i := 0; i < rect.H; i++ {
			y := rect.Y + i
			if y < 0 || y >= src1.H || y >= src2.H {
				continue
			}
			if rect.X < 0 || rect.X+rect.W > src1.W || rect.X+rect.W > src2.W {
				continue
			}
			s1 := src1.W*y + rect.X
			s2 := src2.W*y + rect.X
			d := dst.W*y + rect.X
			imgAlphaBlendConst(src1.Pix[s1:s1+rect.W], src2.Pix[s2:s2+rect.W],
				dst.Pix[d:d+rect.W], mask2, rect.W)
		}
	}
}

// imgBlendTextPixel 对应 BLEND_PIXEL_TEXT 的 32 位标量版本。
// mask2 是字形覆盖率（0..255）。
func imgBlendTextPixel(dst, mask2, srcColor1, srcColor2, srcColor3 uint32) uint32 {
	if mask2 == 255 {
		return srcColor3
	}
	if mask2 == 0 {
		return dst
	}
	mask1 := mask2 ^ 0xff
	maskRB := (((dst&0xff00ff)*mask1 + srcColor1*mask2) >> 8) & 0xff00ff
	maskG := (((dst&0x00ff00)*mask1 + srcColor2*mask2) >> 8) & 0x00ff00
	return 0xff000000 | maskRB | maskG
}

// AlphaBlendText 对应 ONScripter::alphaBlendText：把 8 位字形掩码着色后
// 混合到目标画布。移植约定：掩码值存放在 Surface 像素的 alpha 通道
// （与原版 8 位 surface 的单字节等价，见 BlendText）。
func (e *Engine) AlphaBlendText(dstSurface *Surface, dstRect Rect, srcSurface *Surface, color [3]uint8, clip *Rect, rotateFlag bool) {
	if dstSurface == nil || srcSurface == nil {
		return
	}

	x2, y2 := 0, 0
	var clipped Rect

	// 第一次裁剪：窗口。
	if clip != nil {
		if doClipping(&dstRect, *clip, &clipped) != 0 {
			return
		}
		x2 += clipped.X
		y2 += clipped.Y
	}

	// 第二次裁剪：目标画布。
	clipRect := Rect{W: dstSurface.W, H: dstSurface.H}
	if doClipping(&dstRect, clipRect, &clipped) != 0 {
		return
	}
	x2 += clipped.X
	y2 += clipped.Y

	srcColor1 := uint32(color[0])<<16 | uint32(color[2])
	srcColor2 := uint32(color[1]) << 8
	srcColor3 := uint32(0xff)<<24 | srcColor1 | srcColor2

	di := dstSurface.W*dstRect.Y + dstRect.X

	if !rotateFlag {
		si := srcSurface.W*y2 + x2
		for i := 0; i < dstRect.H; i++ {
			for j := 0; j < dstRect.W; j++ {
				if si >= 0 && si < len(srcSurface.Pix) && di >= 0 && di < len(dstSurface.Pix) {
					mask2 := uint32(Alpha(srcSurface.Pix[si]))
					dstSurface.Pix[di] = imgBlendTextPixel(dstSurface.Pix[di], mask2, srcColor1, srcColor2, srcColor3)
				}
				si++
				di++
			}
			si += srcSurface.W - dstRect.W
			di += dstSurface.W - dstRect.W
		}
	} else {
		for i := 0; i < dstRect.H; i++ {
			si := srcSurface.W*(srcSurface.H-x2-1) + y2 + i
			for j := 0; j < dstRect.W; j++ {
				if si >= 0 && si < len(srcSurface.Pix) && di >= 0 && di < len(dstSurface.Pix) {
					mask2 := uint32(Alpha(srcSurface.Pix[si]))
					dstSurface.Pix[di] = imgBlendTextPixel(dstSurface.Pix[di], mask2, srcColor1, srcColor2, srcColor3)
				}
				si -= srcSurface.W
				di++
			}
			di += dstSurface.W - dstRect.W
		}
	}
}

// imgClipBounds 把 clip 夹到画布内，返回 [x0,x1) × [y0,y1)。
func imgClipBounds(s *Surface, clip Rect) (x0, y0, x1, y1 int) {
	x0, y0 = clip.X, clip.Y
	x1, y1 = clip.X+clip.W, clip.Y+clip.H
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
	return
}

// MakeNegaSurface 对应 ONScripter::makeNegaSurface：反转 RGB，保留 alpha。
func (e *Engine) MakeNegaSurface(surface *Surface, clip Rect) {
	if surface == nil {
		return
	}
	// Rmask|Gmask|Bmask，固定 ARGB8888。
	const mask uint32 = 0x00ffffff
	x0, y0, x1, y1 := imgClipBounds(surface, clip)
	for y := y0; y < y1; y++ {
		row := y * surface.W
		for x := x0; x < x1; x++ {
			surface.Pix[row+x] ^= mask
		}
	}
}

// MakeMonochromeSurface 对应 ONScripter::makeMonochromeSurface。
func (e *Engine) MakeMonochromeSurface(surface *Surface, clip Rect) {
	if surface == nil {
		return
	}
	x0, y0, x1, y1 := imgClipBounds(surface, clip)
	for y := y0; y < y1; y++ {
		row := y * surface.W
		for x := x0; x < x1; x++ {
			p := surface.Pix[row+x]
			c := (int(Red(p))*77 + int(Green(p))*151 + int(Blue(p))*28) >> 8
			lut := e.MonocroColorLUT[c]
			// 原版只写 RGB 三个通道，alpha 位为 0。
			surface.Pix[row+x] = ARGB(lut[0], lut[1], lut[2], 0)
		}
	}
}

// RefreshSurface 对应 ONScripter::refreshSurface：按图层顺序重新合成一帧。
func (e *Engine) RefreshSurface(surface *Surface, clipSrc *Rect, refreshMode int) {
	if refreshMode == RefreshNoneMode || surface == nil {
		return
	}

	clip := Rect{X: 0, Y: 0, W: surface.W, H: surface.H}
	if clipSrc != nil {
		if doClipping(&clip, *clipSrc, nil) != 0 {
			return
		}
	}

	top := 0
	if e.BgInfo.ImageSurface != nil {
		surface.CopyFrom(e.BgInfo.ImageSurface, clip, clip.X, clip.Y)
	}

	if !e.AllSpriteHideFlag {
		if e.ZOrder < 10 && refreshMode&RefreshSayaMode != 0 {
			top = 9
		} else {
			top = e.ZOrder
		}
		for i := MaxSpriteNum - 1; i > top; i-- {
			if i < len(e.SpriteInfo) && e.SpriteInfo[i].Visible && (e.SpriteInfo[i].ImageSurface != nil || e.SpriteInfo[i].TransMode == TransLayer) {
				e.DrawTaggedSurface(surface, &e.SpriteInfo[i], clip)
			}
		}
	}

	if !e.AllSpriteHideFlag {
		for i := 0; i < 3; i++ {
			n := e.HumanOrder[2-i]
			if n >= 0 && n < len(e.TachiInfo) && e.TachiInfo[n].ImageSurface != nil {
				e.DrawTaggedSurface(surface, &e.TachiInfo[n], clip)
			}
		}
	}

	if e.WindowbackFlag {
		if e.NegaMode == 1 {
			e.MakeNegaSurface(surface, clip)
		}
		if e.MonocroFlag {
			e.MakeMonochromeSurface(surface, clip)
		}
		if e.NegaMode == 2 {
			e.MakeNegaSurface(surface, clip)
		}

		if !e.AllSprite2HideFlag {
			for i := MaxSprite2Num - 1; i >= 0; i-- {
				if i < len(e.Sprite2Info) && e.Sprite2Info[i].ImageSurface != nil && e.Sprite2Info[i].Visible {
					e.DrawTaggedSurface(surface, &e.Sprite2Info[i], clip)
				}
			}
		}

		if refreshMode&RefreshShadowMode != 0 {
			e.ShadowTextDisplay(surface, clip)
		}
		if refreshMode&RefreshTextMode != 0 {
			e.TextInfo.BlendOnSurface(surface, 0, 0, clip, 0xff)
		}
	}

	if !e.AllSpriteHideFlag {
		if refreshMode&RefreshSayaMode != 0 {
			top = 10
		} else {
			top = 0
		}
		for i := e.ZOrder; i >= top; i-- {
			if i >= 0 && i < len(e.SpriteInfo) && e.SpriteInfo[i].Visible && (e.SpriteInfo[i].ImageSurface != nil || e.SpriteInfo[i].TransMode == TransLayer) {
				e.DrawTaggedSurface(surface, &e.SpriteInfo[i], clip)
			}
		}
	}

	if !e.WindowbackFlag {
		if !e.AllSprite2HideFlag {
			for i := MaxSprite2Num - 1; i >= 0; i-- {
				if i < len(e.Sprite2Info) && e.Sprite2Info[i].ImageSurface != nil && e.Sprite2Info[i].Visible {
					e.DrawTaggedSurface(surface, &e.Sprite2Info[i], clip)
				}
			}
		}

		if e.NegaMode == 1 {
			e.MakeNegaSurface(surface, clip)
		}
		if e.MonocroFlag {
			e.MakeMonochromeSurface(surface, clip)
		}
		if e.NegaMode == 2 {
			e.MakeNegaSurface(surface, clip)
		}
	}

	if refreshMode&RefreshSayaMode == 0 {
		for i := 0; i < MaxParamNum; i++ {
			if e.BarInfo[i] != nil {
				e.DrawTaggedSurface(surface, e.BarInfo[i], clip)
			}
		}
		for i := 0; i < MaxParamNum; i++ {
			if e.PrnumInfo[i] != nil {
				e.DrawTaggedSurface(surface, e.PrnumInfo[i], clip)
			}
		}
	}

	if !e.WindowbackFlag {
		if refreshMode&RefreshShadowMode != 0 {
			e.ShadowTextDisplay(surface, clip)
		}
		if refreshMode&RefreshTextMode != 0 {
			e.TextInfo.BlendOnSurface(surface, 0, 0, clip, 0xff)
		}
	}

	if refreshMode&RefreshCursorMode != 0 && e.TextgosubLabel == "" {
		if e.ClickstrState == ClickWait {
			e.DrawTaggedSurface(surface, &e.CursorInfo[0], clip)
		} else if e.ClickstrState == ClickNewpage {
			e.DrawTaggedSurface(surface, &e.CursorInfo[1], clip)
		}
	}

	if e.ShowDialogFlag {
		e.DrawTaggedSurface(surface, &e.DialogInfo, clip)
	}

	for bl := e.RootButtonLink.Next; bl != nil; bl = bl.Next {
		if bl.ShowFlag > 0 && bl.ShowFlag <= len(bl.Anim) && bl.Anim[bl.ShowFlag-1] != nil {
			e.DrawTaggedSurface(surface, bl.Anim[bl.ShowFlag-1], clip)
		}
	}
}

// RefreshSprite 对应 ONScripter::refreshSprite：可见性/cell/裁剪变化时标脏。
func (e *Engine) RefreshSprite(spriteNo int, activeFlag bool, cellNo int, checkSrcRect, checkDstRect *Rect) {
	if spriteNo < 0 || spriteNo >= len(e.SpriteInfo) {
		return
	}
	si := &e.SpriteInfo[spriteNo]
	if si.ImageSurface != nil &&
		(si.Visible != activeFlag ||
			(cellNo >= 0 && si.CurrentCell != cellNo) ||
			doClipping(checkSrcRect, si.Pos, nil) == 0 ||
			doClipping(checkDstRect, si.Pos, nil) == 0) {

		if cellNo >= 0 {
			si.SetCell(cellNo)
		}
		si.Visible = activeFlag
		e.DirtyRect.Add(si.Pos)
	}
}

// CreateBackground 对应 ONScripter::createBackground：按 bg_info.file_name
// 准备背景画布（纯色、#RRGGBB 或 tagged 图片）。
func (e *Engine) CreateBackground() {
	e.BgInfo.NumOfCells = 1
	e.BgInfo.TransMode = TransCopy
	e.BgInfo.Pos.X = 0
	e.BgInfo.Pos.Y = 0
	e.BgInfo.AllocImage(e.ScreenWidth, e.ScreenHeight)

	switch {
	case e.BgInfo.FileName == "white":
		e.BgInfo.Color[0], e.BgInfo.Color[1], e.BgInfo.Color[2] = 0xff, 0xff, 0xff
	case e.BgInfo.FileName == "black" || e.BgInfo.FileName == "*bgcpy":
		e.BgInfo.Color[0], e.BgInfo.Color[1], e.BgInfo.Color[2] = 0x00, 0x00, 0x00
	case len(e.BgInfo.FileName) > 0 && e.BgInfo.FileName[0] == '#':
		e.ReadColor(&e.BgInfo.Color, e.BgInfo.FileName)
	default:
		anim := *NewAnimation()
		e.SetStr(&anim.ImageName, e.BgInfo.FileName, -1)
		e.ParseTaggedString(&anim)
		anim.TransMode = TransCopy
		e.SetupAnimationInfo(&anim, nil)

		e.BgInfo.Fill(0, 0, 0, 0xff)
		if anim.ImageSurface != nil {
			srcRect := Rect{X: 0, Y: 0, W: anim.ImageSurface.W, H: anim.ImageSurface.H}
			dstRect := Rect{}
			if e.ScreenWidth >= anim.ImageSurface.W {
				dstRect.X = (e.ScreenWidth - anim.ImageSurface.W) / 2
			} else {
				srcRect.X = (anim.ImageSurface.W - e.ScreenWidth) / 2
				srcRect.W = e.ScreenWidth
			}

			if e.ScreenHeight >= anim.ImageSurface.H {
				dstRect.Y = (e.ScreenHeight - anim.ImageSurface.H) / 2
			} else {
				srcRect.Y = (anim.ImageSurface.H - e.ScreenHeight) / 2
				srcRect.H = e.ScreenHeight
			}
			e.BgInfo.CopySurface(anim.ImageSurface, &srcRect, &dstRect)
		}
		return
	}

	e.BgInfo.Fill(e.BgInfo.Color[0], e.BgInfo.Color[1], e.BgInfo.Color[2], 0xff)
}
