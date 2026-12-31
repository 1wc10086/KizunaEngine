// 对应上游 ags.c 的绘制/调色板/区域部分，以及 gfx_draw.c、gfx_image.c 的
// 绘制原语（不含文字渲染）。
//
// 实现范围：
//   - 调色板：GetPaletteColor / SetPaletteColors / SetPalettes / SetPalette /
//     SetPaletteToSystem；
//   - 基本图元：FillRectangleRGB、FillCircle、FloodFill、WrapColor；
//   - 拷贝：ScaledCopyArea、CopyAreaSP、CopyPaletteShift、ChangeColorArea；
//   - 混合拷贝：CopyAreaShadow、CopyAreaShadowWithRate、CopyAreaTransparent、
//     CopyAreaAlphaLevel、CopyAreaAlphaBlend；
//   - CG 贴图：DrawCg（drawImage8/16/24 与 alpha map）；
//   - 区域：RestoreRegion、DelRegion、FlipSurfaceHorizontal/Vertical。
//
// 与 surface.go 的边界：surface.go 已经实现 FillRectangle、DrawRectangle、
// DrawLine、CopyArea、SaveRegion、PutRegion、GetPixel、CheckParam、
// CheckParamXY、UpdateArea、UpdateFull 等，本文件不重复定义。
//
// 与 alpha.go 的边界：alpha.go 负责 alpha 平面本身（alpha_plane.c / image.c）；
// 本文件只负责“像素 + alpha 一起参与”的阴影/透明拷贝。
//
// 跳过（理由）：
//   - ags_drawString / gfx_drawString / gfx_drawAntiAlias_8bpp：
//     文字子代理负责（字形栅格化换成 core.TextRun）。
//   - ags_setTextDecorationType/Color、ags_setAntialiasedStringMode/Get：
//     文字渲染状态，由文字子代理实现。
//   - ags_setCursorType/loadCursor/setCursorLocation/setCursorMoveTime 等：
//     cursor.c 与宿主指针，窗口系统由宿主提供。
//   - ags_setWindowTitle / ags_getDisplayInfo：窗口系统信息。
//   - ags_remove / ags_reset 的宿主生命周期部分：NewAGS 已在 surface.go，
//     事件与窗口由宿主管理（调色板部分由 InitPalette 覆盖）。
//   - gfx_updateScreen / gfx_setRedrawHandler / gfx_requestRedraw：
//     窗口/渲染管线；effect.go 直接把每帧写进 DIB。
//   - ags_autorepeat：上游已经是空实现（SDL 按键重复由事件层处理）。
package gfx

// AlphaCopyType 对应 ags.h 的 ALPHA_DIB_COPY_TYPE：像素与 alpha 平面之间
// 拷贝时要读写哪个通道。
type AlphaCopyType int

const (
	From16H AlphaCopyType = iota
	From16L
	From24R
	From24G
	From24B
	To16H
	To16L
	To24R
	To24G
	To24B
)

// CGData 是 CG 的别名：两层子代理并行移植时各自定义了同构类型，
// 集成时统一成 gfx.CG（cg.go），避免同一份像素数据出现两套结构。
type CGData = CG

// ---- 像素格式辅助（对应 ags.h 的 PIX* 宏） ----

// packRGB 把 8 位分量打包成指定深度的原始像素值。depth 8 无法从 RGB 反推
// 调色板下标，调用方必须先用 nearestPaletteIndex；这里只返回红分量占位。
func packRGB(depth int, r, g, b uint8) uint32 {
	switch depth {
	case 16:
		return uint32(pack565(r, g, b))
	case 24:
		return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	default:
		return uint32(r)
	}
}

// pack565 对应 ags.h 的 PIX16。
func pack565(r, g, b uint8) uint16 {
	return uint16(r&0xf8)<<8 | uint16(g&0xfc)<<3 | uint16(b)>>3
}

// red565/green565/blue565 对应 PIXR16/PIXG16/PIXB16（8 位扩展值）。
func red565(v uint32) uint8   { return uint8((v & 0xf800) >> 8) }
func green565(v uint32) uint8 { return uint8((v & 0x07e0) >> 3) }
func blue565(v uint32) uint8  { return uint8((v & 0x001f) << 3) }

// colorMod 对应 SDL 的 color mod：每个通道乘以 mod/255。
func colorMod(v uint8, mod int) uint8 {
	if mod == 255 {
		return v
	}
	return uint8(int(v) * mod / 255)
}

// nearestPaletteIndex 对应 gfx_draw.c 的 nearest_color：加权平方距离
// （人眼对绿色最敏感，权重 30/59/11）。
func (a *AGS) nearestPaletteIndex(r, g, b uint8) uint32 {
	best, bestDist := 0, int(^uint(0)>>1)
	for i := 0; i < 256; i++ {
		c := a.Pal[i]
		dr := int(r) - int(c.R)
		dg := int(g) - int(c.G)
		db := int(b) - int(c.B)
		d := dr*dr*30 + dg*dg*59 + db*db*11
		if d < bestDist {
			bestDist = d
			best = i
		}
	}
	return uint32(best)
}

// PalettePixel 对应 gfx_draw.c 的 palette_color：8bpp 直接返回颜色号，
// 否则把调色板颜色映射成当前画布格式。
func (a *AGS) PalettePixel(c uint32) uint32 {
	if a.DIB == nil || a.DIB.Depth == 8 {
		return c & 0xff
	}
	col := a.Pal[byte(c)]
	return packRGB(a.DIB.Depth, col.R, col.G, col.B)
}

// spriteColorKey 把命令里的颜色号转成当前画布上的色键值。
// 上游 gfx_copyAreaSP 的参数是 uint8_t，所以先截断到低 8 位。
func (a *AGS) spriteColorKey(c uint32) uint32 {
	return a.PalettePixel(c & 0xff)
}

// writePixel 把 8 位 RGB 写进目标表面（按目标深度转换；8bpp 查最近调色板）。
func (a *AGS) writePixel(s *Surface, i int, r, g, b uint8) {
	if s == nil || i < 0 || i >= len(s.Pix) {
		return
	}
	switch s.Depth {
	case 8:
		s.Pix[i] = a.nearestPaletteIndex(r, g, b)
	case 16:
		s.Pix[i] = uint32(pack565(r, g, b))
	default:
		s.Pix[i] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	}
}

// blendPixel 按 SDL_BLENDMODE_BLEND 的 src-over 公式把 src 叠到 dst 上。
// alpha 是 0..255 的有效不透明度。8bpp 在 SDL 里其实不支持混合，
// 这里为了不丢结果退化为“混合后查最近调色板”。
func (a *AGS) blendPixel(src, dst uint32, alpha int) uint32 {
	if alpha <= 0 {
		return dst
	}
	if alpha >= 255 {
		return src
	}
	depth := 24
	if a.DIB != nil {
		depth = a.DIB.Depth
	}
	sr, sg, sb := RGB(src, depth, &a.Pal)
	dr, dg, db := RGB(dst, depth, &a.Pal)
	r := uint8((int(sr)*alpha + int(dr)*(255-alpha)) / 255)
	g := uint8((int(sg)*alpha + int(dg)*(255-alpha)) / 255)
	b := uint8((int(sb)*alpha + int(db)*(255-alpha)) / 255)
	if depth == 8 {
		return a.nearestPaletteIndex(r, g, b)
	}
	return packRGB(depth, r, g, b)
}

// ---- 调色板 ----

// GetPaletteColor 对应 gfx_getPaletteColor。
func (a *AGS) GetPaletteColor(c uint8) Color { return a.Pal[c] }

// SetPaletteColors 对应 gfx_setPalette：把 pal 写进调色板的 [first, first+count)。
func (a *AGS) SetPaletteColors(pal []Color, first, count int) {
	for i := 0; i < count; i++ {
		d := first + i
		if d < 0 || d >= len(a.Pal) || i >= len(pal) {
			continue
		}
		a.Pal[d] = pal[i]
	}
	a.PalChanged = true
}

// SetPalettes 对应 ags_setPalettes。
func (a *AGS) SetPalettes(src []Color, dst, cnt int) {
	a.SetPaletteColors(src, dst, cnt)
}

// SetPalette 对应 ags_setPalette。
func (a *AGS) SetPalette(no, red, green, blue int) {
	if no < 0 || no >= len(a.Pal) {
		return
	}
	a.Pal[no] = Color{R: uint8(red), G: uint8(green), B: uint8(blue), A: 255}
	a.PalChanged = true
}

// SetPaletteToSystem 对应 ags_setPaletteToSystem。
//
// 上游有两份调色板：nact->ags.pal（逻辑色）与 gfx_palette（SDL 表面实际
// 使用的色表），这个函数负责后者。本移植只有 a.Pal 一份，所以无事可做。
func (a *AGS) SetPaletteToSystem(src, cnt int) {}

// ---- 基本图元 ----

// FillRectangleRGB 对应 gfx_fillRectangleRGB：8bpp 直接返回（RGB 无法定位
// 调色板颜色），否则按当前深度填 RGB。
func (a *AGS) FillRectangleRGB(x, y, w, h int, r, g, b uint8) {
	if a.DIB == nil || a.DIB.Depth == 8 {
		return
	}
	a.FillRectangle(x, y, w, h, packRGB(a.DIB.Depth, r, g, b))
}

// FillCircle 对应 gfx_fillCircle。
//
// 直径向下取偶数；每一行从左右对称的圆内最左点开始填满整行，
// 判别式 dy²+dx² <= diameter² 与 System3.9 的 grDrawFillCircle 逐像素一致。
func (a *AGS) FillCircle(left, top, diameter int, c uint32) {
	diameter &= ^1
	if diameter <= 0 {
		return
	}
	col := a.PalettePixel(c)
	for y := 0; y < diameter; y++ {
		dy := diameter - 2*y
		dx := diameter - 1
		for x := 0; 2*x < diameter; x++ {
			if dy*dy+dx*dx <= diameter*diameter {
				a.FillRectangle(left+x, top+y, diameter-2*x, 1, col)
				break
			}
			dx -= 2
		}
	}
}

// FloodFill 对应 gfx_floodFill（flood.h 的扫描线种子填充）。
//
// 上游按表面 bpp 实例化三份模板；本移植的 Pix 统一是 uint32（8/16/24bpp
// 的原始值都放得下），所以一份实现即可。返回值是实际填充的包围盒。
func (a *AGS) FloodFill(x, y int, c int) Rect {
	if a.DIB == nil || !a.CheckParamXY(&x, &y) {
		return Rect{}
	}
	return a.floodFill(x, y, a.PalettePixel(uint32(c)))
}

func (a *AGS) floodFill(x, y int, col uint32) Rect {
	s := a.DIB
	old := s.Pix[y*s.Width+x]
	if old == col {
		return Rect{}
	}
	minx, maxx := x, x
	miny, maxy := y, y

	// 显式栈，容量从 64 开始按需翻倍（与上游一致）。
	stack := make([][2]int, 0, 64)
	stack = append(stack, [2]int{x, y})

	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		x, y = p[0], p[1]
		line := y * s.Width

		// 往左找到当前 span 的起点。
		for x >= 0 && s.Pix[line+x] == old {
			x--
		}
		x++
		if x < minx {
			minx = x
		}

		spanAbove, spanBelow := false, false
		for ; x < s.Width && s.Pix[line+x] == old; x++ {
			s.Pix[line+x] = col
			if y > 0 {
				v := s.Pix[line-s.Width+x]
				if !spanAbove && v == old {
					stack = append(stack, [2]int{x, y - 1})
					spanAbove = true
				} else if spanAbove && v != old {
					spanAbove = false
				}
			}
			if y < s.Height-1 {
				v := s.Pix[line+s.Width+x]
				if !spanBelow && v == old {
					stack = append(stack, [2]int{x, y + 1})
					spanBelow = true
				} else if spanBelow && v != old {
					spanBelow = false
				}
			}
		}
		if x-1 > maxx {
			maxx = x - 1
		}
		if y < miny {
			miny = y
		}
		if y > maxy {
			maxy = y
		}
	}
	return Rect{X: minx, Y: miny, W: maxx - minx + 1, H: maxy - miny + 1}
}

// ---- 区域拷贝 ----

// ScaledCopyArea 对应 ags_scaledCopyArea → gfx_scaledCopyArea。
//
// mirrorSW 的 bit0 是上下翻转，bit1 是左右翻转（与上游顺序一致：
// 先 vertical 再 horizontal）。最近邻缩放。
func (a *AGS) ScaledCopyArea(sx, sy, sw, sh, dx, dy, dw, dh, mirrorSW int) {
	if a.DIB == nil {
		return
	}
	if !a.CheckParam(&sx, &sy, &sw, &sh) || !a.CheckParam(&dx, &dy, &dw, &dh) {
		return
	}
	s := a.DIB

	// 先快照源区域：SDL_StretchSurface 在源/目标重叠时行为依赖内部顺序，
	// 快照后写目标可保证“读到的都是原始像素”。
	tmp := make([]uint32, sw*sh)
	for row := 0; row < sh; row++ {
		copy(tmp[row*sw:(row+1)*sw], s.Pix[(sy+row)*s.Width+sx:(sy+row)*s.Width+sx+sw])
	}
	for y := 0; y < dh; y++ {
		syy := y * sh / dh
		dst := (dy+y)*s.Width + dx
		for x := 0; x < dw; x++ {
			s.Pix[dst+x] = tmp[syy*sw+x*sw/dw]
		}
	}

	if mirrorSW != 0 {
		r, ok := Intersect(Rect{X: dx, Y: dy, W: dw, H: dh}, Rect{W: s.Width, H: s.Height})
		if ok {
			if mirrorSW&1 != 0 {
				a.flipVerticalIn(r)
			}
			if mirrorSW&2 != 0 {
				a.flipHorizontalIn(r)
			}
		}
	}
}

// FlipSurfaceHorizontal 对应 gfx_FlipSurfaceHorizontal。
//
// 只翻转像素，不翻转 Alpha 平面：上游 alpha 是独立数组，SDL_FlipSurface
// 也不会碰它。保留这个行为以免改变游戏逻辑。
func (a *AGS) FlipSurfaceHorizontal(s *Surface) {
	if s == nil {
		return
	}
	for y := 0; y < s.Height; y++ {
		row := s.Pix[y*s.Width : (y+1)*s.Width]
		for i, j := 0, len(row)-1; i < j; i, j = i+1, j-1 {
			row[i], row[j] = row[j], row[i]
		}
	}
}

// FlipSurfaceVertical 对应 gfx_FlipSurfaceVertical。
func (a *AGS) FlipSurfaceVertical(s *Surface) {
	if s == nil {
		return
	}
	for y := 0; y < s.Height/2; y++ {
		top := s.Pix[y*s.Width : (y+1)*s.Width]
		bottom := s.Pix[(s.Height-1-y)*s.Width : (s.Height-y)*s.Width]
		for x := range top {
			top[x], bottom[x] = bottom[x], top[x]
		}
	}
}

func (a *AGS) flipHorizontalIn(r Rect) {
	s := a.DIB
	for y := r.Y; y < r.Y+r.H; y++ {
		for i, j := r.X, r.X+r.W-1; i < j; i, j = i+1, j-1 {
			row := y * s.Width
			s.Pix[row+i], s.Pix[row+j] = s.Pix[row+j], s.Pix[row+i]
		}
	}
}

func (a *AGS) flipVerticalIn(r Rect) {
	s := a.DIB
	for y := 0; y < r.H/2; y++ {
		top := (r.Y + y) * s.Width
		bottom := (r.Y + r.H - 1 - y) * s.Width
		for x := r.X; x < r.X+r.W; x++ {
			s.Pix[top+x], s.Pix[bottom+x] = s.Pix[bottom+x], s.Pix[top+x]
		}
	}
}

// CopyAreaSP 对应 ags_copyAreaSP → gfx_copyAreaSP：带色键的区域拷贝。
func (a *AGS) CopyAreaSP(sx, sy, w, h, dx, dy int, col uint32) {
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyAreaColorKey(sx, sy, w, h, dx, dy, a.spriteColorKey(col))
}

// copyAreaColorKey 是同表面带色键拷贝。
//
// 上游是 SDL_BlitSurface 同表面重叠拷贝；这里按方向处理，保证与
// CopyArea 一样是“先读后写”的快照语义。
func (a *AGS) copyAreaColorKey(sx, sy, w, h, dx, dy int, key uint32) {
	s := a.DIB
	if dy < sy || (dy == sy && dx < sx) {
		for row := 0; row < h; row++ {
			si := (sy+row)*s.Width + sx
			di := (dy+row)*s.Width + dx
			for x := 0; x < w; x++ {
				v := s.Pix[si+x]
				if v != key {
					s.Pix[di+x] = v
				}
			}
		}
	} else {
		for row := h - 1; row >= 0; row-- {
			si := (sy+row)*s.Width + sx
			di := (dy+row)*s.Width + dx
			for x := w - 1; x >= 0; x-- {
				v := s.Pix[si+x]
				if v != key {
					s.Pix[di+x] = v
				}
			}
		}
	}
}

// CopyPaletteShift 对应 ags_copyPaletteShift。
//
// 逐字节操作（uint8 指针），所以只对 8bpp 有意义；深度 > 8 时上游会破坏
// 像素的其他字节，这里保留“只看低 8 位、只改低 8 位”的原始行为。
func (a *AGS) CopyPaletteShift(sx, sy, w, h, dx, dy int, sprite uint8) {
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	s := a.DIB
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := (sy+y)*s.Width + sx + x
			di := (dy+y)*s.Width + dx + x
			src := uint8(s.Pix[si])
			if src != sprite {
				// (src & 0xf0) | (dst & 0x0f)
				s.Pix[di] = uint32(src&0xf0) | (s.Pix[di] & 0x0f)
			}
		}
	}
}

// ChangeColorArea 对应 ags_changeColorArea：只在 8bpp 下把 [src, src+cnt)
// 的颜色号整体平移 dst-src。
func (a *AGS) ChangeColorArea(sx, sy, w, h, dst, src, cnt int) {
	if a.WorldDepth != 8 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) {
		return
	}
	s := a.DIB
	srcLast := src + cnt
	dif := dst - src
	for y := 0; y < h; y++ {
		base := (sy+y)*s.Width + sx
		for x := 0; x < w; x++ {
			v := int(uint8(s.Pix[base+x]))
			if v >= src && v < srcLast {
				// 上游对 uint8 做 +=，溢出按 256 取模。
				s.Pix[base+x] = uint32(uint8(v + dif))
			}
		}
	}
}

// ---- 区域保存/恢复 ----

// RestoreRegion 对应 ags_restoreRegion → gfx_restoreRegion：贴回后销毁 region。
func (a *AGS) RestoreRegion(r *Region, x, y int) {
	if r == nil {
		return
	}
	if a.DIB == nil || !a.CheckParamXY(&x, &y) {
		return
	}
	a.putRegionClipped(r, x, y)
	a.DelRegion(r)
}

// DelRegion 对应 gfx_delRegion。Go 由 GC 回收，清空引用即可。
func (a *AGS) DelRegion(r *Region) {
	if r == nil {
		return
	}
	r.Pix = nil
	r.text = nil
	r.W, r.H = 0, 0
}

// putRegionClipped 让 PutRegion 和 RestoreRegion 以同一裁剪区恢复像素与文字。
func (a *AGS) putRegionClipped(r *Region, x, y int) {
	s := a.DIB
	sx, sy, w, h := 0, 0, r.W, r.H
	if !ClipCopyRect(Rect{W: w, H: h}, Rect{W: s.Width, H: s.Height}, &sx, &sy, &x, &y, &w, &h) {
		return
	}
	for row := 0; row < h; row++ {
		si := (sy+row)*r.W + sx
		di := (y+row)*s.Width + x
		copy(s.Pix[di:di+w], r.Pix[si:si+w])
	}
	s.CopyText(x, y, &Surface{text: r.text}, Rect{X: sx, Y: sy, W: w, H: h})
}

// ---- 半透明 / 阴影 / alpha 级混合 ----

// CopyAreaShadow 对应 ags_copyArea_shadow（lv 固定 255）。
func (a *AGS) CopyAreaShadow(sx, sy, w, h, dx, dy int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyAreaShadow(sx, sy, w, h, dx, dy, 255)
}

// CopyAreaShadowWithRate 对应 ags_copyArea_shadow_withrate。
func (a *AGS) CopyAreaShadowWithRate(sx, sy, w, h, dx, dy, lv int) {
	if a.WorldDepth == 8 || lv == 0 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyAreaShadow(sx, sy, w, h, dx, dy, lv)
}

// copyAreaShadow 对应 gfx_copyAreaSP16_shadow：把源区域连同 alpha 平面做成
// 一张 ARGB 图，乘 alphaMod lv 后用 BLEND 贴回目标。
//
// 上游先把整块源拷到独立表面再贴，所以是快照语义；这里按方向遍历，
// 保证重叠时不会读到已经写过的像素。
func (a *AGS) copyAreaShadow(sx, sy, w, h, dx, dy, lv int) {
	s := a.DIB
	if s == nil || s.Alpha == nil {
		return
	}
	mod := int(uint8(lv)) // SDL_SetSurfaceAlphaMod 的参数是 Uint8
	backward := dy > sy || (dy == sy && dx > sx)
	for i := 0; i < h; i++ {
		row := i
		if backward {
			row = h - 1 - i
		}
		for j := 0; j < w; j++ {
			x := j
			if backward {
				x = w - 1 - j
			}
			si := (sy+row)*s.Width + sx + x
			di := (dy+row)*s.Width + dx + x
			alpha := int(s.Alpha[si]) * mod / 255
			if alpha == 0 {
				continue
			}
			s.Pix[di] = a.blendPixel(s.Pix[si], s.Pix[di], alpha)
		}
	}
}

// CopyAreaTransparent 对应 ags_copyArea_transparent（深度 > 8 才有效）。
func (a *AGS) CopyAreaTransparent(sx, sy, w, h, dx, dy, col int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyAreaColorKey(sx, sy, w, h, dx, dy, a.spriteColorKey(uint32(col)))
}

// CopyAreaAlphaBlend 对应 ags_copyArea_alphaBlend。
func (a *AGS) CopyAreaAlphaBlend(sx, sy, w, h, dx, dy, lv int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	a.copyAreaAlphaBlend(sx, sy, w, h, dx, dy, lv)
}

func (a *AGS) copyAreaAlphaBlend(sx, sy, w, h, dx, dy, lv int) {
	s := a.DIB
	if s == nil {
		return
	}
	alpha := int(uint8(lv))
	if alpha == 0 {
		return
	}
	backward := dy > sy || (dy == sy && dx > sx)
	for i := 0; i < h; i++ {
		row := i
		if backward {
			row = h - 1 - i
		}
		for j := 0; j < w; j++ {
			x := j
			if backward {
				x = w - 1 - j
			}
			si := (sy+row)*s.Width + sx + x
			di := (dy+row)*s.Width + dx + x
			s.Pix[di] = a.blendPixel(s.Pix[si], s.Pix[di], alpha)
		}
	}
}

// CopyAreaAlphaLevel 对应 ags_copyArea_alphaLevel。
//
// 上游先 FillRect(dst, 0)（不参与混合，直接写 0），再以 alpha lv 把源叠上去。
// 目标与源重叠时，填 0 会先破坏源，这在上游同样发生，保留该顺序。
func (a *AGS) CopyAreaAlphaLevel(sx, sy, w, h, dx, dy, lv int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return
	}
	s := a.DIB
	alpha := int(uint8(lv))
	for row := 0; row < h; row++ {
		base := (dy+row)*s.Width + dx
		for x := 0; x < w; x++ {
			s.Pix[base+x] = 0
		}
	}
	for row := 0; row < h; row++ {
		si := (sy+row)*s.Width + sx
		di := (dy+row)*s.Width + dx
		for x := 0; x < w; x++ {
			s.Pix[di+x] = a.blendPixel(s.Pix[si+x], s.Pix[di+x], alpha)
		}
	}
}

// WrapColor 对应 ags_wrapColor → gfx_wrapColor：把颜色 c 以 rate/255
// 的不透明度盖到区域上（深度 8 直接返回）。
func (a *AGS) WrapColor(x, y, w, h, p1, p2 int) {
	if a.WorldDepth == 8 {
		return
	}
	if a.DIB == nil || !a.CheckParam(&x, &y, &w, &h) {
		return
	}
	alpha := int(uint8(p2))
	if alpha == 0 {
		return
	}
	col := a.PalettePixel(uint32(p1))
	s := a.DIB
	for row := 0; row < h; row++ {
		base := (y+row)*s.Width + x
		for i := 0; i < w; i++ {
			s.Pix[base+i] = a.blendPixel(col, s.Pix[base+i], alpha)
		}
	}
}

// ---- CG 贴图 ----

// DrawCg 对应 ags_drawCg：按 CG 自身深度选择 8/16/24bpp 的贴图路径。
func (a *AGS) DrawCg(cg *CGData, x, y, brightness, spriteColor int, alphaBlend bool) {
	if a.DIB == nil || cg == nil {
		return
	}
	switch cg.Depth {
	case 8:
		a.drawImage8(cg, x, y, spriteColor)
	case 16:
		a.drawImage16(cg, a.DIB, x, y, brightness, alphaBlend)
	case 24:
		a.drawImage24(cg, a.DIB, x, y, brightness)
	}
}

// drawImage8 对应 gfx_drawImage8。
//
// 目标为 8bpp 时直接拷贝下标（带色键）；否则用 CG 自带调色板（没有就用
// 系统调色板）展开成 RGB。
func (a *AGS) drawImage8(cg *CGData, dx, dy, spriteColor int) {
	s := a.DIB
	for row := 0; row < cg.Height; row++ {
		py := dy + row
		if py < 0 || py >= s.Height {
			continue
		}
		for col := 0; col < cg.Width; col++ {
			px := dx + col
			if px < 0 || px >= s.Width {
				continue
			}
			i := row*cg.Width + col
			if i >= len(cg.Pic) {
				break
			}
			idx := cg.Pic[i]
			if spriteColor != -1 && int(idx) == spriteColor {
				continue
			}
			if s.Depth == 8 {
				s.Pix[py*s.Width+px] = uint32(idx)
			} else {
				var c Color
				if int(idx) < len(cg.Pal) {
					c = cg.Pal[idx]
				} else {
					c = a.Pal[idx]
				}
				s.Pix[py*s.Width+px] = packRGB(s.Depth, c.R, c.G, c.B)
			}
		}
	}
}

// drawImage16 对应 gfx_drawImage16。
func (a *AGS) drawImage16(cg *CGData, sf *Surface, dx, dy, brightness int, alphaBlend bool) {
	if sf == nil {
		return
	}
	if cg.Alpha != nil && !alphaBlend {
		a.drawImageAlphaMap(cg, sf, dx, dy)
	}
	for row := 0; row < cg.Height; row++ {
		py := dy + row
		if py < 0 || py >= sf.Height {
			continue
		}
		for col := 0; col < cg.Width; col++ {
			px := dx + col
			if px < 0 || px >= sf.Width {
				continue
			}
			i := row*cg.Width + col
			if i*2+1 >= len(cg.Pic) {
				break
			}
			v := uint32(uint16(cg.Pic[i*2]) | uint16(cg.Pic[i*2+1])<<8)
			r, g, b := RGB(v, 16, &a.Pal)
			r = colorMod(r, brightness)
			g = colorMod(g, brightness)
			b = colorMod(b, brightness)

			di := py*sf.Width + px
			if cg.Alpha != nil && alphaBlend && sf.Depth != 8 {
				// ARGB 源表面按 per-pixel alpha 混合；8bpp 目标没有混合能力。
				if i >= len(cg.Alpha) {
					break
				}
				alpha := int(cg.Alpha[i])
				dr, dg, db := RGB(sf.Pix[di], sf.Depth, &a.Pal)
				r = uint8((int(r)*alpha + int(dr)*(255-alpha)) / 255)
				g = uint8((int(g)*alpha + int(dg)*(255-alpha)) / 255)
				b = uint8((int(b)*alpha + int(db)*(255-alpha)) / 255)
			}
			a.writePixel(sf, di, r, g, b)
		}
	}
}

// drawImage24 对应 gfx_drawImage24。
func (a *AGS) drawImage24(cg *CGData, sf *Surface, x, y, brightness int) {
	if sf == nil {
		return
	}
	if cg.Alpha != nil {
		a.drawImageAlphaMap(cg, sf, x, y)
	}
	for row := 0; row < cg.Height; row++ {
		py := y + row
		if py < 0 || py >= sf.Height {
			continue
		}
		for col := 0; col < cg.Width; col++ {
			px := x + col
			if px < 0 || px >= sf.Width {
				continue
			}
			i := row*cg.Width + col
			if i*3+2 >= len(cg.Pic) {
				break
			}
			r := colorMod(cg.Pic[i*3], brightness)
			g := colorMod(cg.Pic[i*3+1], brightness)
			b := colorMod(cg.Pic[i*3+2], brightness)
			a.writePixel(sf, py*sf.Width+px, r, g, b)
		}
	}
}

// drawImageAlphaMap 对应 gfx_drawImageAlphaMap：把 CG 的 alpha 平面逐行
// 拷进画布的 alpha 平面。上游不检查越界，这里做裁剪。
func (a *AGS) drawImageAlphaMap(cg *CGData, sf *Surface, x, y int) {
	if cg.Alpha == nil || sf == nil || sf.Alpha == nil {
		return
	}
	for row := 0; row < cg.Height; row++ {
		py := y + row
		if py < 0 || py >= sf.Height {
			continue
		}
		for col := 0; col < cg.Width; col++ {
			px := x + col
			if px < 0 || px >= sf.Width {
				continue
			}
			i := row*cg.Width + col
			if i >= len(cg.Alpha) {
				break
			}
			sf.Alpha[py*sf.Width+px] = cg.Alpha[i]
		}
	}
}
