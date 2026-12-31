// mod_gpx_graph.go 是 Gpx 模块的图形层：私有 surface 管理、CG 展开、像素算法。
//
// 对应上游 modules/Gpx/：
//   - surface.c       私有 surface（像素面 + 独立 alpha 平面）的创建/复制/释放；
//   - cg.c            CG 归档数据展开到私有 surface；
//   - graph.c         裁剪、拷贝、填充、缩放、混合，以及文件末尾 include 的 graph2.c；
//   - graph_copy_amap.c / graph_fillrect_amap.c  alpha 平面的拷贝与矩形填充；
//   - effectcopy.c    带时间推进的效果切换（Gpx.EffectCopy）。
//
// 与 mod_gpx.go 的边界：模块函数（读剧本参数、surface 编号表）在 mod_gpx.go；
// 本文件只做“给定 surface 和坐标”的像素运算。所有名字带 gpx 前缀，避免与
// gfx 包及其它模块重名。
//
// 数据模型：私有 surface 直接复用 gfx.Surface（Pix 存原始像素值，Alpha 是
// 8 位 alpha 平面）。上游 surface_t 的 sdl_surface/alpha 两个可空指针在这里
// 对应 “Pix == nil / Alpha == nil”。私有 surface 固定为 24 位深度，Pix 就是
// 0x00RRGGBB，与上游 XRGB8888 的有效 24 位逐位相同，所以 ALPHABLEND24 /
// SUTURADD24 等宏可以原样照搬。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package engine

import (
	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
)

// ---------------------------------------------------------------------------
// surface.c：私有 surface 的创建、复制与释放
// ---------------------------------------------------------------------------

// gpxMaxSurfacePixels 是私有 surface 的像素上限。
//
// 上游 malloc 失败时返回 NULL，脚本看到的是 *var = 0；Go 的 make 对天文数字
// 会直接 panic，所以先挡住（16M 像素 = 4096x4096，远超 System3.x 的实际需求）。
const gpxMaxSurfacePixels = 1 << 24

// gpxNewAlpha 分配 alpha 平面。
//
// 上游是 calloc(width * (height + 1))：多出的一行是若干越界写算法（例如
// 缩放 alpha 拷贝）的缓冲。这里保留同样的尺寸，避免逐行写最后一行时越界。
func gpxNewAlpha(w, h int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	return make([]byte, w*(h+1))
}

// gpxValidSurfaceSize 对应上游 sdl_CreateSurface 对非法尺寸返回 NULL 的检查。
func gpxValidSurfaceSize(w, h int) bool {
	return w > 0 && h > 0 && int64(w)*int64(h) <= gpxMaxSurfacePixels
}

// gpxSfCreateSurface 对应 sf_create_surface：像素面 + alpha 平面。
func gpxSfCreateSurface(w, h int) *gfx.Surface {
	if !gpxValidSurfaceSize(w, h) {
		return nil
	}
	s := gfx.NewSurface(w, h, 24)
	s.Alpha = gpxNewAlpha(w, h)
	return s
}

// gpxSfCreateAlpha 对应 sf_create_alpha：只有 alpha 平面（Pix 为 nil）。
func gpxSfCreateAlpha(w, h int) *gfx.Surface {
	if !gpxValidSurfaceSize(w, h) {
		return nil
	}
	// 直接构造：NewSurface 总会分配 Pix，而“只有 alpha”必须让 IsPixel 返回 0。
	return &gfx.Surface{Width: w, Height: h, Depth: 24, Alpha: gpxNewAlpha(w, h)}
}

// gpxSfCreatePixel 对应 sf_create_pixel：只有像素面。
func gpxSfCreatePixel(w, h int) *gfx.Surface {
	if !gpxValidSurfaceSize(w, h) {
		return nil
	}
	return gfx.NewSurface(w, h, 24)
}

// gpxSfFree 对应 sf_free：上游释放像素与 alpha。
// Go 由 GC 回收，这里只断开大块内存的引用（调用方负责把编号表项置 nil）。
func gpxSfFree(s *gfx.Surface) {
	if s == nil {
		return
	}
	s.Pix = nil
	s.Alpha = nil
}

// gpxSfDup 对应 sf_dup：深拷贝像素与 alpha。
func gpxSfDup(in *gfx.Surface) *gfx.Surface {
	if in == nil {
		return nil
	}
	out := &gfx.Surface{Width: in.Width, Height: in.Height, Depth: in.Depth}
	if in.Pix != nil {
		out.Pix = append([]uint32(nil), in.Pix...)
	}
	if in.Alpha != nil {
		out.Alpha = append([]byte(nil), in.Alpha...)
	}
	return out
}

// ---------------------------------------------------------------------------
// cg.c：从 CG 归档展开私有 surface
// ---------------------------------------------------------------------------

// gpxSfLoadCGNo 对应 sf_loadcg_no：读 DRIFILE_CG 的第 no 号资源并展开。
func gpxSfLoadCGNo(e *Engine, no int) *gfx.Surface {
	dfile, err := e.DRI.Get(ald.DRIFileCG, no)
	if err != nil || dfile == nil {
		return nil
	}
	defer dfile.Release()
	return gpxSfGetCG(dfile.Bytes)
}

// gpxSfGetCG 对应 sf_getcg。
//
// 与 gfx.ExtractCG 的区别：Gpx 模块只认 QNT/PMS8/PMS16（上游 Gpx 自己的
// check_cgformat 也只查这三种），VSP/BMP/JPEG/WebP 在这里都是未知格式。
func gpxSfGetCG(data []byte) *gfx.Surface {
	switch {
	case gfx.QntCheckfmt(data):
		cg, ok := gfx.QntExtract(data)
		if !ok || cg == nil {
			return nil
		}
		s := gpxSfCreatePixelOrSurface(cg.Width, cg.Height, cg.Alpha != nil)
		if s == nil {
			return nil
		}
		gpxDrawCG24(cg, s)
		return s
	case gfx.Pms256Checkfmt(data):
		cg, ok := gfx.Pms256Extract(data)
		if !ok || cg == nil {
			return nil
		}
		s := gpxSfCreateAlpha(cg.Width, cg.Height)
		if s == nil {
			return nil
		}
		// 上游把 8bpp 像素整体当成 alpha map：cg->alpha = cg->pic; cg->pic = NULL，
		// 再用 gfx_drawImageAlphaMap 逐行拷进 alpha 平面。两者都是紧密排列，
		// 所以一次 copy 与逐行拷贝等价。
		copy(s.Alpha, cg.Pic)
		return s
	case gfx.Pms64kCheckfmt(data):
		cg, ok := gfx.Pms64kExtract(data)
		if !ok || cg == nil {
			return nil
		}
		s := gpxSfCreatePixelOrSurface(cg.Width, cg.Height, cg.Alpha != nil)
		if s == nil {
			return nil
		}
		gpxDrawCG16(cg, s)
		return s
	}
	return nil
}

// gpxSfCreatePixelOrSurface 对应上游按 cg->alpha 是否存在选择表面种类。
func gpxSfCreatePixelOrSurface(w, h int, withAlpha bool) *gfx.Surface {
	if withAlpha {
		return gpxSfCreateSurface(w, h)
	}
	return gpxSfCreatePixel(w, h)
}

// gpxDrawCG16 对应 gfx_drawImage16(cg, sf, 0, 0, 255, false)：
// 先把 alpha 平面拷进目标，再把 RGB565 像素展开成 24 位 RGB。
//
// 位布局：RGB565 是 rrrrrggggggbbbbb；展开到 8 位时低位用高位填充
// （r<<3|r>>2 等），与 SDL 的 565→888 映射一致。
func gpxDrawCG16(cg *gfx.CG, s *gfx.Surface) {
	w, h := cg.Width, cg.Height
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if i*2+1 >= len(cg.Pic) {
				break
			}
			j := y*s.Width + x
			if j >= len(s.Pix) {
				break
			}
			v := uint16(cg.Pic[i*2]) | uint16(cg.Pic[i*2+1])<<8
			r5 := uint8(v >> 11 & 0x1f)
			g6 := uint8(v >> 5 & 0x3f)
			b5 := uint8(v & 0x1f)
			r := r5<<3 | r5>>2
			g := g6<<2 | g6>>4
			b := b5<<3 | b5>>2
			s.Pix[j] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			if s.Alpha != nil && cg.Alpha != nil && i < len(cg.Alpha) {
				s.Alpha[j] = cg.Alpha[i]
			}
		}
	}
}

// gpxDrawCG24 对应 gfx_drawImage24(cg, sf, 0, 0, 255)：
// 先拷 alpha 平面，再把 24 位像素写进目标。
//
// cg.Pic 的布局是 B,G,R（小端 24 位整数 = 0xRRGGBB），这里重排成
// gfx.Surface 的 0x00RRGGBB。
func gpxDrawCG24(cg *gfx.CG, s *gfx.Surface) {
	w, h := cg.Width, cg.Height
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if i*3+2 >= len(cg.Pic) {
				break
			}
			j := y*s.Width + x
			if j >= len(s.Pix) {
				break
			}
			b := cg.Pic[i*3]
			g := cg.Pic[i*3+1]
			r := cg.Pic[i*3+2]
			s.Pix[j] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			if s.Alpha != nil && cg.Alpha != nil && i < len(cg.Alpha) {
				s.Alpha[j] = cg.Alpha[i]
			}
		}
	}
}

// ---------------------------------------------------------------------------
// 通用像素辅助
// ---------------------------------------------------------------------------

func gpxMin(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func gpxMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// gpxReadRGB 取下标 i 处像素的 8 位 RGB。8bpp 用系统调色板展开。
func gpxReadRGB(a *gfx.AGS, s *gfx.Surface, i int) (r, g, b uint8) {
	if s == nil || i < 0 || i >= len(s.Pix) {
		return 0, 0, 0
	}
	return gfx.RGB(s.Pix[i], s.Depth, &a.Pal)
}

// gpxPackRGB 把 8 位 RGB 打包成目标深度的原始像素值。
// 8bpp 无法从 RGB 反推出原下标，按调色板找最近色（与 SDL_MapSurfaceRGB 的用途一致）。
func gpxPackRGB(a *gfx.AGS, depth int, r, g, b uint8) uint32 {
	switch depth {
	case 8:
		return uint32(gpxNearestPaletteIndex(&a.Pal, r, g, b))
	case 16:
		return uint32(uint16(r&0xf8)<<8 | uint16(g&0xfc)<<3 | uint16(b)>>3)
	default:
		return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	}
}

// gpxWriteRGB 把 8 位 RGB 写进下标 i。
func gpxWriteRGB(a *gfx.AGS, s *gfx.Surface, i int, r, g, b uint8) {
	if s == nil || i < 0 || i >= len(s.Pix) {
		return
	}
	s.Pix[i] = gpxPackRGB(a, s.Depth, r, g, b)
}

// gpxNearestPaletteIndex 对应 SDL 的调色板近似映射：加权平方距离
// （人眼对绿最敏感，权重 30/59/11，与 gfx 包的映射保持一致）。
func gpxNearestPaletteIndex(pal *[256]gfx.Color, r, g, b uint8) int {
	best, bestDist := 0, int(^uint(0)>>1)
	for i := 0; i < 256; i++ {
		c := pal[i]
		dr := int(r) - int(c.R)
		dg := int(g) - int(c.G)
		db := int(b) - int(c.B)
		d := dr*dr*30 + dg*dg*59 + db*db*11
		if d < bestDist {
			bestDist = d
			best = i
		}
	}
	return best
}

// gpxAlphaBlend24 对应 ags.h 的 ALPHABLEND24：
//
//	每通道 ((f - b) * a) >> 8 + b
//
// 注意是 >>8 而不是 /255：a=255 时结果约等于 f - (f-b)/256，不精确等于 f。
// 这是上游的原始行为，不能“修正”。C 里 PIXR24 返回 uint8_t，参与运算时提升
// 为 int；a 也是 int，所以这里全程用 int，最后截断回 8 位。
func gpxAlphaBlend24(f, b uint32, a uint8) uint32 {
	fr, fg, fb := int(f>>16&0xff), int(f>>8&0xff), int(f&0xff)
	br, bg, bb := int(b>>16&0xff), int(b>>8&0xff), int(b&0xff)
	ai := int(a)
	r := uint8((((fr - br) * ai) >> 8) + br)
	g := uint8((((fg - bg) * ai) >> 8) + bg)
	bl := uint8((((fb - bb) * ai) >> 8) + bb)
	return uint32(r)<<16 | uint32(g)<<8 | uint32(bl)
}

// gpxSaturAdd24 对应 SUTURADD24：每通道饱和相加。
func gpxSaturAdd24(pa, pb uint32) uint32 {
	r := gpxMin(255, int(pa>>16&0xff)+int(pb>>16&0xff))
	g := gpxMin(255, int(pa>>8&0xff)+int(pb>>8&0xff))
	b := gpxMin(255, int(pa&0xff)+int(pb&0xff))
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// gpxClearText 清理写入区域内的旧字，包括 Gpx 的离屏画布。
func gpxClearText(dst *gfx.Surface, x, y, w, h int) {
	dst.ClearText(gfx.Rect{X: x, Y: y, W: w, H: h})
}

// ---------------------------------------------------------------------------
// graph.c：裁剪与表面拷贝
// ---------------------------------------------------------------------------

// gpxGrClip 对应 gr_clip：把源/目标矩形同时裁到两个 surface 内。
func gpxGrClip(ss *gfx.Surface, sx, sy, sw, sh *int, ds *gfx.Surface, dx, dy *int) bool {
	if ss == nil || ds == nil {
		return false
	}
	return gfx.ClipCopyRect(
		gfx.Rect{W: ss.Width, H: ss.Height},
		gfx.Rect{W: ds.Width, H: ds.Height},
		sx, sy, dx, dy, sw, sh)
}

// gpxGrClipXYWH 对应 gr_clip_xywh：把一个矩形裁到 surface 内。
func gpxGrClipXYWH(s *gfx.Surface, x, y, w, h *int) bool {
	if s == nil {
		return false
	}
	r, ok := gfx.Intersect(gfx.Rect{X: *x, Y: *y, W: *w, H: *h}, gfx.Rect{W: s.Width, H: s.Height})
	if !ok {
		return false
	}
	*x, *y, *w, *h = r.X, r.Y, r.W, r.H
	return true
}

// gpxGrInit 对应 gr_init：上游为空。
func gpxGrInit() {}

// gpxBlit 对应 SDL_BlitSurfaceUnchecked 的像素部分：
// 同深度直接拷贝原始像素值；不同深度经调色板/RGB 转换。
//
// dst == src 且区域重叠时先快照源行，保证“先读后写”（上游用临时表面实现）。
func gpxBlit(a *gfx.AGS, dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	if dst == src {
		tmp := make([]uint32, w*h)
		for row := 0; row < h; row++ {
			copy(tmp[row*w:(row+1)*w], src.Pix[(sy+row)*src.Width+sx:(sy+row)*src.Width+sx+w])
		}
		for row := 0; row < h; row++ {
			copy(dst.Pix[(dy+row)*dst.Width+dx:(dy+row)*dst.Width+dx+w], tmp[row*w:(row+1)*w])
		}
		return
	}
	if dst.Depth == src.Depth {
		for row := 0; row < h; row++ {
			copy(dst.Pix[(dy+row)*dst.Width+dx:(dy+row)*dst.Width+dx+w],
				src.Pix[(sy+row)*src.Width+sx:(sy+row)*src.Width+sx+w])
		}
		return
	}
	for row := 0; row < h; row++ {
		si := (sy+row)*src.Width + sx
		di := (dy+row)*dst.Width + dx
		for x := 0; x < w; x++ {
			r, g, b := gpxReadRGB(a, src, si+x)
			gpxWriteRGB(a, dst, di+x, r, g, b)
		}
	}
}

// gpxGrCopy 对应 gr_copy：surface 间区域拷贝（不带 alpha）。
func (e *Engine) gpxGrCopy(dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, sw, sh int) {
	if dst == nil || src == nil || dst.Pix == nil || src.Pix == nil {
		return
	}
	if !gpxGrClip(src, &sx, &sy, &sw, &sh, dst, &dx, &dy) {
		return
	}
	gpxBlit(e.AGS, dst, dx, dy, src, sx, sy, sw, sh)
	dst.CopyText(dx, dy, src, gfx.Rect{X: sx, Y: sy, W: sw, H: sh})
}

// gpxGrCopyBright 对应 gr_copy_bright：源像素每通道乘 lv/255 后覆盖目标。
// 上游用 SDL 的 color mod；这里直接做同样的 8 位乘法。
func (e *Engine) gpxGrCopyBright(dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, width, height, lv int) {
	if dst == nil || src == nil || dst.Pix == nil || src.Pix == nil {
		return
	}
	if !gpxGrClip(src, &sx, &sy, &width, &height, dst, &dx, &dy) {
		return
	}
	mod := int(uint8(lv)) // SDL_SetSurfaceColorMod 的参数是 Uint8
	for row := 0; row < height; row++ {
		si := (sy+row)*src.Width + sx
		di := (dy+row)*dst.Width + dx
		for x := 0; x < width; x++ {
			r, g, b := gpxReadRGB(e.AGS, src, si+x)
			gpxWriteRGB(e.AGS, dst, di+x, uint8(int(r)*mod/255), uint8(int(g)*mod/255), uint8(int(b)*mod/255))
		}
	}
	gpxClearText(dst, dx, dy, width, height)
}

// gpxGrFill 对应 gr_fill：用 RGB 填矩形。
//
// SDL_MapSurfaceRGB + SDL_FillSurfaceRect 会自行裁剪；8bpp 目标由调色板近似。
// 目标是主画布时走 AGS 的填充，顺带清掉被覆盖的文字 run。
func (e *Engine) gpxGrFill(dst *gfx.Surface, dx, dy, dw, dh, r, g, b int) {
	if dst == nil || dst.Pix == nil {
		return
	}
	if !gpxGrClipXYWH(dst, &dx, &dy, &dw, &dh) {
		return
	}
	col := gpxPackRGB(e.AGS, dst.Depth, uint8(r), uint8(g), uint8(b))
	if dst == e.AGS.DIB {
		e.AGS.FillRectangle(dx, dy, dw, dh, col)
		return
	}
	for row := 0; row < dh; row++ {
		base := (dy+row)*dst.Width + dx
		for x := 0; x < dw; x++ {
			dst.Pix[base+x] = col
		}
	}
	gpxClearText(dst, dx, dy, dw, dh)
}

// gpxGrCopyStretch 对应 gr_copy_stretch：最近邻缩放拷贝。
//
// SDL_BlitSurfaceScaled 会裁剪到目标表面；这里只裁目标，源坐标按原始映射
// 计算后逐像素判界，这样源矩形哪怕部分在界外，几何比例也不会变。
func (e *Engine) gpxGrCopyStretch(dst *gfx.Surface, dx, dy, dw, dh int, src *gfx.Surface, sx, sy, sw, sh int) {
	if dst == nil || src == nil || dst.Pix == nil || src.Pix == nil {
		return
	}
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return
	}
	x0, x1 := gpxMax(dx, 0), gpxMin(dx+dw, dst.Width)
	y0, y1 := gpxMax(dy, 0), gpxMin(dy+dh, dst.Height)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for y := y0; y < y1; y++ {
		syy := sy + (y-dy)*sh/dh
		if syy < 0 || syy >= src.Height {
			continue
		}
		di := y*dst.Width + x0
		for x := x0; x < x1; x++ {
			sxx := sx + (x-dx)*sw/dw
			if sxx >= 0 && sxx < src.Width {
				r, g, b := gpxReadRGB(e.AGS, src, syy*src.Width+sxx)
				gpxWriteRGB(e.AGS, dst, di, r, g, b)
			}
			di++
		}
	}
	gpxClearText(dst, x0, y0, x1-x0, y1-y0)
}

// gpxGrBlend 对应 gr_blend：以 lv 为不透明度把 src 混合到 dst。
//
// SDL_BLENDMODE_BLEND 的公式是 src*a/255 + dst*(255-a)/255（与 ALPHABLEND24
// 的 >>8 不同，因为这是 SDL 的混合器，不是 Gpx 自己的宏）。
func (e *Engine) gpxGrBlend(dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, width, height, lv int) {
	if dst == nil || src == nil || dst.Pix == nil || src.Pix == nil {
		return
	}
	if !gpxGrClip(src, &sx, &sy, &width, &height, dst, &dx, &dy) {
		return
	}
	a := int(uint8(lv))
	if a == 0 {
		return
	}
	for row := 0; row < height; row++ {
		si := (sy+row)*src.Width + sx
		di := (dy+row)*dst.Width + dx
		for x := 0; x < width; x++ {
			sr, sg, sb := gpxReadRGB(e.AGS, src, si+x)
			dr, dg, db := gpxReadRGB(e.AGS, dst, di+x)
			r := uint8((int(sr)*a + int(dr)*(255-a)) / 255)
			g := uint8((int(sg)*a + int(dg)*(255-a)) / 255)
			b := uint8((int(sb)*a + int(db)*(255-a)) / 255)
			gpxWriteRGB(e.AGS, dst, di+x, r, g, b)
		}
	}
	gpxClearText(dst, dx, dy, width, height)
}

// gpxGrBlendAlphaMap 对应 modules/lib/graph_blend_amap.c 的 gr_blend_alpha_map
// （Gpx.BlendAMap 用到；Gpx 目录里没有这个文件，函数在共享的 lib 目录）。
//
// 用源 alpha 平面做 alpha blend：
//   - 16bpp 目标：ALPHABLEND16，在 5/6/5 分量上做 ((f-b)*a)>>8 + b；
//   - 24/32bpp 目标：ALPHABLEND24，在 8 位分量上做同样公式；
//   - 8bpp 目标：上游的 switch 没有这一支，什么也不画（保持不动）。
//
// 上游 16bpp 分支把 32 位源表面强转成 uint16_t*，会读到错位的半字；这里按
// 源表面的真实像素取 RGB，再用同样的 565 算术混合，避免复刻这个越界读。
func (e *Engine) gpxGrBlendAlphaMap(dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, sw, sh int) {
	if dst == nil || src == nil {
		return
	}
	if !gpxGrClip(src, &sx, &sy, &sw, &sh, dst, &dx, &dy) {
		return
	}
	if src.Alpha == nil {
		e.logWarning("src alpha NULL")
		return
	}
	if dst.Pix == nil || src.Pix == nil {
		return
	}
	switch dst.Depth {
	case 16:
		for row := 0; row < sh; row++ {
			for x := 0; x < sw; x++ {
				si := (sy+row)*src.Width + sx + x
				di := (dy+row)*dst.Width + dx + x
				if si >= len(src.Pix) || si >= len(src.Alpha) || di >= len(dst.Pix) {
					break
				}
				sr, sg, sb := gpxReadRGB(e.AGS, src, si)
				f := uint16(sr&0xf8)<<8 | uint16(sg&0xfc)<<3 | uint16(sb)>>3
				b := uint16(dst.Pix[di])
				av := int(src.Alpha[si])
				// ALPHABLEND16：分量先按 PIXR16 等宏左移到 8 位空间，再混合。
				fr, fg, fb := int(f&0xf800)>>8, int(f&0x07e0)>>3, int(f&0x001f)<<3
				br, bg, bb := int(b&0xf800)>>8, int(b&0x07e0)>>3, int(b&0x001f)<<3
				r := uint8((((fr - br) * av) >> 8) + br)
				g := uint8((((fg - bg) * av) >> 8) + bg)
				bl := uint8((((fb - bb) * av) >> 8) + bb)
				dst.Pix[di] = uint32(uint16(r&0xf8)<<8 | uint16(g&0xfc)<<3 | uint16(bl)>>3)
			}
		}
		gpxClearText(dst, dx, dy, sw, sh)
	case 24:
		for row := 0; row < sh; row++ {
			for x := 0; x < sw; x++ {
				si := (sy+row)*src.Width + sx + x
				di := (dy+row)*dst.Width + dx + x
				if si >= len(src.Pix) || si >= len(src.Alpha) || di >= len(dst.Pix) {
					break
				}
				sr, sg, sb := gpxReadRGB(e.AGS, src, si)
				dr, dg, db := gpxReadRGB(e.AGS, dst, di)
				av := int(src.Alpha[si])
				r := uint8((((int(sr) - int(dr)) * av) >> 8) + int(dr))
				g := uint8((((int(sg) - int(dg)) * av) >> 8) + int(dg))
				b := uint8((((int(sb) - int(db)) * av) >> 8) + int(db))
				dst.Pix[di] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			}
		}
		gpxClearText(dst, dx, dy, sw, sh)
	}
}

// ---- graph.c 里上游本来就是空实现的函数 ----
// 它们不画任何像素；保留同名函数只为与上游文件结构一一对应。
// 对应的 Gpx.* 模块函数在 mod_gpx.go 里仍然完整读取参数。

func gpxGrBlendSrcBright()          {} // gr_blend_src_bright
func gpxGrBlendAddSatur()           {} // gr_blend_add_satur
func gpxGrBlendAMapSrcOnly()        {} // gr_blend_alpha_map_src_only
func gpxGrBlendAMapColor()          {} // gr_blend_alpha_map_color
func gpxGrBlendAMapColorAlpha()     {} // gr_blend_alpha_map_color_alpha
func gpxGrBlendAMapAlpha()          {} // gr_blend_alpha_map_alpha
func gpxGrBlendAMapBright()         {} // gr_blend_alpha_map_bright
func gpxGrBlendAMapAlphaSrcBright() {} // gr_blend_alpha_map_alpha_src_bright
func gpxGrBlendUseAMapColor()       {} // gr_blend_use_amap_color
func gpxGrBlendMultiply()           {} // gr_blend_multiply
func gpxGrBlendScreenAlpha()        {} // gr_blend_screen_alpha
func gpxGrScreenDAxSA()             {} // gr_screen_DA_DAxSA
func gpxGrAddDAxSA()                {} // gr_add_DA_DAxSA
func gpxGrCopyTextureWrap()         {} // gr_copy_texture_wrap
func gpxGrCopyTextureWrapAlpha()    {} // gr_copy_texture_wrap_alpha
func gpxGrCopyStretchBlend()        {} // gr_copy_stretch_blend

// gpxGrCopyStretchBlendAlphaMap 对应 gr_copy_stretch_blend_alpha_map：
// 缩放的同时用源 alpha 平面做 alpha blend。
//
// 上游用 float 累加建立列/行映射表（row[x]=x*sw/dw，col[y]=y*sh/dh），
// 然后对每个目标像素取 src[sy+col[y]][sx+row[x]]，用
// ALPHABLEND24(srcPixel, dstPixel, srcAlpha) 混合。当相邻两行的 col 相同时
// 直接重复填充，避免重复取源行。
//
// 这里把 24 位宏展开成逐通道的 int 运算（对 24 位表面逐位等价）；
// 对非 24 位目标通过 gpxReadRGB/gpxWriteRGB 转换，避免上游那种按 32 位
// 指针写 8/16 位表面造成的越界。
func (e *Engine) gpxGrCopyStretchBlendAlphaMap(dst *gfx.Surface, dx, dy, dw, dh int, src *gfx.Surface, sx, sy, sw, sh int) {
	if dst == nil || src == nil || dst.Pix == nil || src.Pix == nil || src.Alpha == nil {
		return
	}
	if dw <= 0 || dh <= 0 {
		return
	}
	if !gpxGrClipXYWH(dst, &dx, &dy, &dw, &dh) {
		return
	}
	if !gpxGrClipXYWH(src, &sx, &sy, &sw, &sh) {
		return
	}
	if sw <= 0 || sh <= 0 {
		return
	}
	a1 := float64(sw) / float64(dw)
	a2 := float64(sh) / float64(dh)
	// dw+1 / dh+1：与上游一样多留一格，防止 col[dw-1] 与 col[dw] 相同。
	row := make([]int, dw+1)
	col := make([]int, dh+1)
	xd := 0.0
	for x := 0; x < dw; x++ {
		row[x] = int(xd)
		xd += a1
	}
	yd := 0.0
	for y := 0; y < dh; y++ {
		col[y] = int(yd)
		yd += a2
	}
	for y := 0; y < dh; y++ {
		for {
			srcRow := sy + col[y]
			dstRow := dy + y
			if srcRow >= 0 && srcRow < src.Height && dstRow >= 0 && dstRow < dst.Height {
				for x := 0; x < dw; x++ {
					srcCol := sx + row[x]
					dstCol := dx + x
					if srcCol < 0 || srcCol >= src.Width || dstCol < 0 || dstCol >= dst.Width {
						continue
					}
					si := srcRow*src.Width + srcCol
					di := dstRow*dst.Width + dstCol
					sr, sg, sb := gpxReadRGB(e.AGS, src, si)
					dr, dg, db := gpxReadRGB(e.AGS, dst, di)
					av := int(src.Alpha[si])
					nr := uint8((((int(sr) - int(dr)) * av) >> 8) + int(dr))
					ng := uint8((((int(sg) - int(dg)) * av) >> 8) + int(dg))
					nb := uint8((((int(sb) - int(db)) * av) >> 8) + int(db))
					gpxWriteRGB(e.AGS, dst, di, nr, ng, nb)
				}
			}
			if y < dh-1 && col[y] == col[y+1] {
				y++
				continue
			}
			break
		}
	}
	gpxClearText(dst, dx, dy, dw, dh)
}

// gpxGrFillAlphaColor 对应 gr_fill_alpha_color：
// 用 (r,g,b,lv) 作为带 alpha 的源，把矩形混合到目标上。
//
// 上游先建一张 ARGB8888 源表面（alpha = lv），再用 BLENDMODE_BLEND 贴图；
// 等价于逐像素 dst = color*a/255 + dst*(255-a)/255。
func (e *Engine) gpxGrFillAlphaColor(dst *gfx.Surface, dx, dy, dw, dh, r, g, b, lv int) {
	if dst == nil || dst.Pix == nil {
		return
	}
	if !gpxGrClipXYWH(dst, &dx, &dy, &dw, &dh) {
		return
	}
	a := int(uint8(lv))
	cr, cg, cb := uint8(r), uint8(g), uint8(b)
	for row := 0; row < dh; row++ {
		base := (dy+row)*dst.Width + dx
		for x := 0; x < dw; x++ {
			i := base + x
			dr, dg, db := gpxReadRGB(e.AGS, dst, i)
			nr := uint8((int(cr)*a + int(dr)*(255-a)) / 255)
			ng := uint8((int(cg)*a + int(dg)*(255-a)) / 255)
			nb := uint8((int(cb)*a + int(db)*(255-a)) / 255)
			gpxWriteRGB(e.AGS, dst, i, nr, ng, nb)
		}
	}
	gpxClearText(dst, dx, dy, dw, dh)
}

// ---------------------------------------------------------------------------
// graph2.c：alpha 平面运算与饱和加算混合
// ---------------------------------------------------------------------------

// gpxGrFillAlphaOverBorder 对应 gr_fill_alpha_overborder：
// alpha >= 阈值的像素改成新值。
func gpxGrFillAlphaOverBorder(dst *gfx.Surface, dx, dy, dw, dh, s, d int) {
	if dst == nil {
		return
	}
	if !gpxGrClipXYWH(dst, &dx, &dy, &dw, &dh) {
		return
	}
	if dst.Alpha == nil {
		return
	}
	ss, dd := uint8(s), uint8(d)
	for y := 0; y < dh; y++ {
		base := (dy+y)*dst.Width + dx
		for x := 0; x < dw; x++ {
			if dst.Alpha[base+x] >= ss {
				dst.Alpha[base+x] = dd
			}
		}
	}
}

// gpxGrFillAlphaUnderBorder 对应 gr_fill_alpha_underborder：
// alpha <= 阈值的像素改成新值。
func gpxGrFillAlphaUnderBorder(dst *gfx.Surface, dx, dy, dw, dh, s, d int) {
	if dst == nil {
		return
	}
	if !gpxGrClipXYWH(dst, &dx, &dy, &dw, &dh) {
		return
	}
	if dst.Alpha == nil {
		return
	}
	ss, dd := uint8(s), uint8(d)
	for y := 0; y < dh; y++ {
		base := (dy+y)*dst.Width + dx
		for x := 0; x < dw; x++ {
			if dst.Alpha[base+x] <= ss {
				dst.Alpha[base+x] = dd
			}
		}
	}
}

// gpxGrCopyAlphaMapSprite 对应 gr_copy_alpha_map_sprite：
// 只拷贝不等于 cl 的 alpha 值。
//
// 同一个 surface 内重叠时，若目标在源下方（sy <= dy < sy+sh），必须从最后
// 一行往前拷，否则会读到已经被覆盖的源行。cl 是 int，与 uint8 的 alpha
// 比较时不做截断（与 C 的提升规则一致）。
func gpxGrCopyAlphaMapSprite(dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, sw, sh, cl int) {
	if !gpxGrClip(src, &sx, &sy, &sw, &sh, dst, &dx, &dy) {
		return
	}
	if src.Alpha == nil || dst.Alpha == nil {
		return
	}
	copyRow := func(row int) {
		sp := (sy+row)*src.Width + sx
		dp := (dy+row)*dst.Width + dx
		for x := 0; x < sw; x++ {
			if int(src.Alpha[sp+x]) != cl {
				dst.Alpha[dp+x] = src.Alpha[sp+x]
			}
		}
	}
	if src == dst && sy <= dy && dy < sy+sh {
		for row := sh - 1; row >= 0; row-- {
			copyRow(row)
		}
	} else {
		for row := 0; row < sh; row++ {
			copyRow(row)
		}
	}
}

// gpxGrBlendAlphaWDS 对应 gr_blend_alpha_wds：
//
//	dst = SATURADD(src1, ALPHABLEND(src1, src2, alpha(src1)))
//
// 即先用 src1 的 alpha 把 src2 混合到 src1 上，再与 src1 做饱和加算。
// 上游没有任何裁剪；Go 越界会 panic，所以这里逐像素检查三个表面的边界
// （合法输入下结果与上游完全一致）。
func (e *Engine) gpxGrBlendAlphaWDS(src1 *gfx.Surface, sx1, sy1 int, src2 *gfx.Surface, sx2, sy2 int, sw, sh int, dst *gfx.Surface, dx, dy int) {
	if src1 == nil || src2 == nil || dst == nil {
		return
	}
	if src1.Pix == nil || src2.Pix == nil || dst.Pix == nil || src1.Alpha == nil {
		return
	}
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			p1x, p1y := sx1+x, sy1+y
			p2x, p2y := sx2+x, sy2+y
			pdx, pdy := dx+x, dy+y
			if p1x < 0 || p1x >= src1.Width || p1y < 0 || p1y >= src1.Height {
				continue
			}
			if p2x < 0 || p2x >= src2.Width || p2y < 0 || p2y >= src2.Height {
				continue
			}
			if pdx < 0 || pdx >= dst.Width || pdy < 0 || pdy >= dst.Height {
				continue
			}
			i1 := p1y*src1.Width + p1x
			i2 := p2y*src2.Width + p2x
			id := pdy*dst.Width + pdx
			r1, g1, b1 := gpxReadRGB(e.AGS, src1, i1)
			r2, g2, b2 := gpxReadRGB(e.AGS, src2, i2)
			s1 := uint32(r1)<<16 | uint32(g1)<<8 | uint32(b1)
			s2 := uint32(r2)<<16 | uint32(g2)<<8 | uint32(b2)
			// dst = SATURADD(src1, ALPHABLEND(src1, src2, alpha(src1)))
			v := gpxSaturAdd24(s1, gpxAlphaBlend24(s1, s2, src1.Alpha[i1]))
			gpxWriteRGB(e.AGS, dst, id, uint8(v>>16), uint8(v>>8), uint8(v))
		}
	}
	gpxClearText(dst, dx, dy, sw, sh)
}

// gpxGrBlendAlphaWDSStretch2x2 对应 gr_blend_alpha_wds_stretch2x2：
// 先把 src2 放大 2 倍画到临时表面，再用 src1 与它做 WDS 混合。
//
// 注意上游的临时表面 alpha 全为 0（gr_copy_stretch 只拷像素），所以
// WDS 里 alpha 取的是临时表面的 0，结果退化为 SATURADD(tmp, src1)；
// 这是上游的真实行为，保持不改。
func (e *Engine) gpxGrBlendAlphaWDSStretch2x2(src1 *gfx.Surface, sx1, sy1 int, src2 *gfx.Surface, sx2, sy2 int, sw, sh int, dst *gfx.Surface, dx, dy int) {
	t := gpxSfCreateSurface(sw*2, sh*2)
	if t == nil {
		return
	}
	e.gpxGrCopyStretch(t, 0, 0, sw*2, sh*2, src2, sx2, sy2, sw, sh)
	e.gpxGrBlendAlphaWDS(t, 0, 0, src1, sx1, sy1, sw*2, sh*2, dst, dx, dy)
	gpxSfFree(t)
}

// ---------------------------------------------------------------------------
// graph_copy_amap.c / graph_fillrect_amap.c
// ---------------------------------------------------------------------------

// gpxGrCopyAlphaMap 对应 gr_copy_alpha_map：alpha 平面区域拷贝。
//
// 重叠时与上游客服的 memmove 语义一致：目标行在源行下方时从后往前。
func gpxGrCopyAlphaMap(dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, sw, sh int) {
	if !gpxGrClip(src, &sx, &sy, &sw, &sh, dst, &dx, &dy) {
		return
	}
	if src.Alpha == nil || dst.Alpha == nil {
		return
	}
	copyRow := func(row int) {
		copy(dst.Alpha[(dy+row)*dst.Width+dx:][:sw], src.Alpha[(sy+row)*src.Width+sx:][:sw])
	}
	if src == dst && sy <= dy && dy < sy+sh {
		for row := sh - 1; row >= 0; row-- {
			copyRow(row)
		}
	} else {
		for row := 0; row < sh; row++ {
			copyRow(row)
		}
	}
}

// gpxGrFillAlphaMap 对应 gr_fill_alpha_map：alpha 平面矩形填充。
func gpxGrFillAlphaMap(dst *gfx.Surface, dx, dy, dw, dh, lv int) {
	if dst == nil {
		return
	}
	if !gpxGrClipXYWH(dst, &dx, &dy, &dw, &dh) {
		return
	}
	if dst.Alpha == nil {
		return
	}
	v := uint8(lv) // memset 的值参数是 unsigned char
	for y := 0; y < dh; y++ {
		row := dst.Alpha[(dy+y)*dst.Width+dx:][:dw]
		for i := range row {
			row[i] = v
		}
	}
}

// ---------------------------------------------------------------------------
// effectcopy.c：带时间推进的效果切换
// ---------------------------------------------------------------------------

// gpxEffect 对应 effectcopy.c 的 gpx_effect：在 width×height 的区域上播放
// 从 dst 到 src 的过渡效果，并把每一帧写进主画布。
//
// 上游把动画交给 ags_runEffect 的阻塞循环；gfx 包已经把这个循环移植成可恢复
// 的 gfx.Wait（每帧由宿主时钟推进），所以这里只做：
//  1. 与上游相同的两次裁剪（dst/(dx,dy) 与 src/(sx,sy)，同步调整 (wx,wy)）；
//  2. 按 sact 编号取效果类型，未知编号告警后回退 crossfade；
//  3. 用 RunEffect 建动画，每 16ms 调一次 Step 推进，直到 Done；
//  4. 收尾：淡出填黑、淡白填白，其余贴新画面（与 effectcopy.c 的 switch 一致）。
//
// endtype 对应上游的 vmvar_t *endtype：在动画开始前写 0。
func (e *Engine) gpxEffect(no, wx, wy int, dst *gfx.Surface, dx, dy int, src *gfx.Surface, sx, sy, width, height, tm int, endtype *VMVar) {
	write := e.AGS.DIB
	if write == nil {
		return
	}
	// 第一次用 dst/(dx,dy) 裁剪，第二次用 src/(sx,sy)；两次都同步改写
	// 主画布上的位置 (wx,wy) 和区域大小（与上游的参数复用完全一致）。
	if !gpxGrClip(dst, &dx, &dy, &width, &height, write, &wx, &wy) {
		return
	}
	if !gpxGrClip(src, &sx, &sy, &width, &height, write, &wx, &wy) {
		return
	}
	// 效果纹理需要真实像素；只有 alpha 平面的 surface 在宿主里无法合成
	// （上游对 NULL 像素表面同样会崩，这里告警后放弃而不是让 VM 出错）。
	if dst.Pix == nil || src.Pix == nil {
		e.logWarning("Gpx.EffectCopy: surface has no pixel data")
		return
	}
	if endtype != nil {
		*endtype = 0
	}

	typ := gfx.FromSactEffect(no)
	if typ == gfx.EffectInvalid {
		e.logWarning("Unimplemented effect %d", no)
		typ = gfx.EffectCrossfade
	}
	if tm == 0 {
		// 上游默认：上下交叉淡化短一些，其余 2700ms。
		if no == gfx.SactEffectCrossfadeDown || no == gfx.SactEffectCrossfadeUp {
			tm = 1150
		} else {
			tm = 2700
		}
	}

	rect := gfx.Rect{X: wx, Y: wy, W: width, H: height}
	eff := e.AGS.EffectInit(rect, dst, dx, dy, src, sx, sy, typ)
	w := e.AGS.RunEffect(tm, false, func(arg any, progress float32) {
		ef := arg.(gfx.Effect)
		ef.Draw(progress)
		if progress >= 1 {
			ef.Finish()
		}
	}, eff)
	// 上游每帧等待约 16ms；Step 第一次只记录起点，之后按 nowMS 计算进度。
	for w.Step(int(e.nowMS)) {
		e.sleep(16)
	}

	// 收尾与 effectcopy.c 一致。
	switch no {
	case gfx.SactEffectFadeout:
		e.gpxGrFill(write, wx, wy, width, height, 0, 0, 0)
	case gfx.SactEffectWhiteout:
		e.gpxGrFill(write, wx, wy, width, height, 255, 255, 255)
	default:
		e.gpxGrCopy(write, wx, wy, src, sx, sy, width, height)
	}
	e.AGS.UpdateArea(wx, wy, width, height)
}
