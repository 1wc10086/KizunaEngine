// 演示类模块：modules/AliceLogo、NightDemonDemo、dDemo、eDemo、eeDemo、
// nDEMO、nDEMOE、oDEMO、tDemo 的移植。
//
// 实现范围：
//   - AliceLogo：参数读取（Init 写结果变量）。
//   - NightDemonDemo / tDemo：ALK 归档逐帧 JPEG 幻灯片 + BGM，时序与上游
//     相同（30fps，按键可取消）。
//   - dDemo：上游 972 行的 13 段 SDL 渲染动画。宿主没有 SDL 渲染器，
//     所以把 SDL_RenderGeometry/RenderTexture 换成本文件的软件光栅化器
//     （ddsRenderQuad/ddsBlit），其余时间轴、插值、场景切换逐段照抄。
//   - eDemo/eeDemo/nDEMO/nDEMOE/oDEMO：上游本身就是 TRACE_UNIMPLEMENTED，
//     只按原顺序消费参数；这里保持同样的行为，不臆造动画。
//
// 与其它文件的边界：图形写到 gfx.AGS 的 DIB；音频走 MusicEngine；
// 等待走 wait.go 的阻塞原语（keyWait/sleep）。ALK 解析是小型的本地实现
// （modules/lib/alk.c），因为其它子代理的文件不需要它。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package engine

import (
	"math"
	"os"

	"kizuna/enginego/brand/xsystem35/gfx"
)

// tDemo 的背景音乐编号（tDemo.c 的 TDEMO_MUSIC_NO）。
const tDemoMusicNo = 1

// ---- ALK 归档（modules/lib/alk.c） ----

// demoAlkEntry 对应 struct alk_entry：data 是文件内的切片。
type demoAlkEntry struct {
	data []byte
}

// demoAlkArchive 对应 alk_t。上游 mmap 整个文件；这里一次读出。
type demoAlkArchive struct {
	entries []demoAlkEntry
}

// demoAlkNew 对应 alk_new：校验 "ALK0" 魔数并建立条目表。
func (e *Engine) demoAlkNew(path string) *demoAlkArchive {
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		e.logWarning("Cannot open %s", path)
		return nil
	}
	if len(raw) < 8 || string(raw[:4]) != "ALK0" {
		e.logWarning("%s: not an ALK file", path)
		return nil
	}
	nr := int(le32(raw, 4))
	if nr < 0 || nr > (len(raw)-8)/8 {
		e.logWarning("%s: broken ALK header", path)
		return nil
	}
	a := &demoAlkArchive{entries: make([]demoAlkEntry, nr)}
	for i := 0; i < nr; i++ {
		off := int(le32(raw, 8+i*8))
		size := int(le32(raw, 8+i*8+4))
		// 上游 mmap 后直接指针相加，越界是未定义行为；这里跳过坏条目。
		if off < 0 || size < 0 || off > len(raw) || size > len(raw)-off {
			e.logWarning("%s: ALK entry %d out of range", path, i)
			continue
		}
		a.entries[i].data = raw[off : off+size]
	}
	return a
}

// ---- 演示用图像 ----

// demoImage 是把 CG 统一成 0xAARRGGBB 的软件纹理，供本文件的渲染器采样。
type demoImage struct {
	w, h int
	pix  []uint32
}

// demoCGToImage 把 gfx.CG 转成 demoImage。
//
// asAlpha 对应上游 cg_load_as_sdlsurface_from_data 的 as_alpha：PMS8 被当作
// alpha map 时忽略调色板，颜色固定白色、alpha 取像素值（cg.c 的原逻辑）。
func (e *Engine) demoCGToImage(cg *gfx.CG, asAlpha bool) *demoImage {
	if cg == nil || cg.Width <= 0 || cg.Height <= 0 {
		return nil
	}
	n := cg.Width * cg.Height
	img := &demoImage{w: cg.Width, h: cg.Height, pix: make([]uint32, n)}
	for i := 0; i < n; i++ {
		var r, g, b uint8
		switch cg.Depth {
		case 8:
			if i >= len(cg.Pic) {
				return img
			}
			idx := int(cg.Pic[i])
			var c gfx.Color
			if idx < len(cg.Pal) {
				c = cg.Pal[idx]
			} else if e.AGS != nil {
				c = e.AGS.Pal[idx&0xff]
			}
			r, g, b = c.R, c.G, c.B
		case 16:
			if i*2+1 >= len(cg.Pic) {
				return img
			}
			v := uint32(cg.Pic[i*2]) | uint32(cg.Pic[i*2+1])<<8
			r, g, b = gfx.RGB(v, 16, nil)
		default:
			if i*3+2 >= len(cg.Pic) {
				return img
			}
			// CG 的 24bpp 像素是 B,G,R 字节序（见 gfx/cg.go 的布局说明）。
			r, g, b = cg.Pic[i*3+2], cg.Pic[i*3+1], cg.Pic[i*3]
		}
		alpha := uint8(0xff)
		if cg.Alpha != nil && i < len(cg.Alpha) {
			alpha = cg.Alpha[i]
		}
		if asAlpha && cg.Type == gfx.CGPMS8 && i < len(cg.Pic) {
			alpha = cg.Pic[i]
			r, g, b = 255, 255, 255
		}
		img.pix[i] = uint32(alpha)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	}
	return img
}

// demoLoadImage 对应 cg_load_as_sdlsurface_from_data 的解码部分。
func (e *Engine) demoLoadImage(data []byte, asAlpha bool) *demoImage {
	cg, ok := gfx.ExtractCG(data)
	if !ok || cg == nil {
		return nil
	}
	return e.demoCGToImage(cg, asAlpha)
}

// ---- dDemo 状态与软件渲染器 ----

const (
	ddsNRScenes   = 13
	ddsNRTextures = 86

	// 透视投影参数（dDemo.c 的 PROJ_SCALE_X/Y、PROJ_W_DENOM）。
	ddsProjScaleX = 1.2993
	ddsProjScaleY = 1.7321
	ddsProjWDenom = 0.5000625

	// ddsFPS 对应上游的 sys_wait_vsync（宿主 60Hz）。
	ddsFPS = 60
)

// ddsSceneDuration 与上游 scene_duration[] 完全相同（毫秒）。
var ddsSceneDuration = [ddsNRScenes]int{
	5400, 4752, 24963, 4000, 20000, 4000, 21000, 4000, 6402, 4000, 10370, 31613, 10338,
}

// ddsVertex 对应 SDL_Vertex：屏幕坐标、纹理坐标、顶点色/alpha。
type ddsVertex struct {
	x, y float32
	u, v float32
	// color 是 0xRRGGBB；alpha 单独存放，对应 SDL_Vertex.color 的 A 分量。
	color uint32
	alpha uint8
}

// ddsState 是 dDemo.c 的 static struct dd。
type ddsState struct {
	loop      bool
	keyCancel bool
	images    [ddsNRTextures]*demoImage
	scene     int
	elapsed   int
}

var dds ddsState

// ddsPalCache 缓存 8bpp 画布的 RGB→调色板下标结果。
// 演示里调色板在运行期间不变，所以可以跨帧复用；上限防止异常输入撑爆内存。
var ddsPalCache map[uint32]uint32

// ddsViewW/ddsViewH 对应上游 view_w/view_h（主表面尺寸）。
func (e *Engine) ddsViewW() int {
	if e.AGS == nil || e.AGS.DIB == nil {
		return 0
	}
	return e.AGS.DIB.Width
}

func (e *Engine) ddsViewH() int {
	if e.AGS == nil || e.AGS.DIB == nil {
		return 0
	}
	return e.AGS.DIB.Height
}

// ddsClear 对应每帧开头的 SDL_RenderClear（黑）。
func (e *Engine) ddsClear() {
	if e.AGS == nil || e.AGS.DIB == nil {
		return
	}
	e.AGS.FillRectangle(0, 0, e.AGS.DIB.Width, e.AGS.DIB.Height, 0)
}

// ddsPack 把 RGB 打包成当前画布的原始像素值。
func (e *Engine) ddsPack(r, g, b uint8) uint32 {
	dib := e.AGS.DIB
	switch dib.Depth {
	case 16:
		return uint32(uint16(r&0xf8)<<8 | uint16(g&0xfc)<<3 | uint16(b)>>3)
	case 24:
		return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	default:
		// 8bpp：加权平方距离最近色（与 gfx 的 nearest_color 同权重）。
		key := uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		if ddsPalCache != nil {
			if idx, ok := ddsPalCache[key]; ok {
				return idx
			}
		}
		best, bestDist := 0, int(^uint(0)>>1)
		for i := 0; i < 256; i++ {
			c := e.AGS.Pal[i]
			dr := int(r) - int(c.R)
			dg := int(g) - int(c.G)
			db := int(b) - int(c.B)
			dist := dr*dr*30 + dg*dg*59 + db*db*11
			if dist < bestDist {
				bestDist = dist
				best = i
			}
		}
		if ddsPalCache == nil {
			ddsPalCache = make(map[uint32]uint32, 1024)
		}
		if len(ddsPalCache) < 65536 {
			ddsPalCache[key] = uint32(best)
		}
		return uint32(best)
	}
}

// ddsWritePixel 写一个像素；blend 时按 alpha 与已有像素混合。
// 非混合模式下忽略 alpha（与 SDL_BLENDMODE_NONE 一致）。
func (e *Engine) ddsWritePixel(x, y int, r, g, b, alpha uint8, blend bool) {
	dib := e.AGS.DIB
	if dib == nil || x < 0 || y < 0 || x >= dib.Width || y >= dib.Height {
		return
	}
	if blend && alpha == 0 {
		return
	}
	i := y*dib.Width + x
	if blend && alpha < 255 {
		dr, dg, db := gfx.RGB(dib.Pix[i], dib.Depth, &e.AGS.Pal)
		a := int(alpha)
		r = uint8((int(r)*a + int(dr)*(255-a)) / 255)
		g = uint8((int(g)*a + int(dg)*(255-a)) / 255)
		b = uint8((int(b)*a + int(db)*(255-a)) / 255)
	}
	dib.Pix[i] = e.ddsPack(r, g, b)
}

// ddsFillRect 对应 SDL_RenderFillRect（带可选 alpha 混合）。
func (e *Engine) ddsFillRect(x, y, w, h int, rgb uint32, alpha uint8, blend bool) {
	r := uint8(rgb >> 16)
	g := uint8(rgb >> 8)
	b := uint8(rgb)
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			e.ddsWritePixel(x+col, y+row, r, g, b, alpha, blend)
		}
	}
}

// ddsFadeOverlay 对应 fade_overlay：整屏叠加一层颜色。
func (e *Engine) ddsFadeOverlay(r, g, b, alpha uint8) {
	e.ddsFillRect(0, 0, e.ddsViewW(), e.ddsViewH(), uint32(r)<<16|uint32(g)<<8|uint32(b), alpha, true)
}

// ddsSample 最近邻采样（SDL 默认的 nearest 缩放）。
func ddsSample(img *demoImage, u, v float32) (uint32, uint8) {
	if img == nil || img.w <= 0 || img.h <= 0 || len(img.pix) == 0 {
		return 0, 0
	}
	x := int(u * float32(img.w))
	y := int(v * float32(img.h))
	if x < 0 {
		x = 0
	} else if x >= img.w {
		x = img.w - 1
	}
	if y < 0 {
		y = 0
	} else if y >= img.h {
		y = img.h - 1
	}
	i := y*img.w + x
	if i < 0 || i >= len(img.pix) {
		return 0, 0
	}
	p := img.pix[i]
	return p & 0xffffff, uint8(p >> 24)
}

// ddsClamp8 把浮点颜色分量四舍五入到 0..255。
func ddsClamp8(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func ddsMin3(a, b, c float32) float32 {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

func ddsMax3(a, b, c float32) float32 {
	m := a
	if b > m {
		m = b
	}
	if c > m {
		m = c
	}
	return m
}

// ddsLerpColor 在三角形内按重心坐标插值顶点色。
func ddsLerpColor(v0, v1, v2 ddsVertex, l0, l1, l2 float32) (uint8, uint8, uint8) {
	r := l0*float32((v0.color>>16)&0xff) + l1*float32((v1.color>>16)&0xff) + l2*float32((v2.color>>16)&0xff)
	g := l0*float32((v0.color>>8)&0xff) + l1*float32((v1.color>>8)&0xff) + l2*float32((v2.color>>8)&0xff)
	b := l0*float32(v0.color&0xff) + l1*float32(v1.color&0xff) + l2*float32(v2.color&0xff)
	return ddsClamp8(r), ddsClamp8(g), ddsClamp8(b)
}

// ddsRenderQuad 对应 render_quad：把四边形拆成两个三角形光栅化。
// img 为 nil 时用顶点色填充（对应 SDL_RenderGeometry 的 tex=NULL）。
func (e *Engine) ddsRenderQuad(img *demoImage, verts [4]ddsVertex, blend bool) {
	e.ddsRenderTriangle(img, verts[0], verts[1], verts[2], blend)
	e.ddsRenderTriangle(img, verts[0], verts[2], verts[3], blend)
}

// ddsRenderTriangle 用重心坐标插值 UV/颜色，实现 SDL_RenderGeometry 的
// 三角形填充语义。
func (e *Engine) ddsRenderTriangle(img *demoImage, v0, v1, v2 ddsVertex, blend bool) {
	dib := e.AGS.DIB
	if dib == nil {
		return
	}
	denom := (v1.y-v2.y)*(v0.x-v2.x) + (v2.x-v1.x)*(v0.y-v2.y)
	if denom == 0 {
		return
	}

	minX := int(math.Floor(float64(ddsMin3(v0.x, v1.x, v2.x))))
	maxX := int(math.Ceil(float64(ddsMax3(v0.x, v1.x, v2.x))))
	minY := int(math.Floor(float64(ddsMin3(v0.y, v1.y, v2.y))))
	maxY := int(math.Ceil(float64(ddsMax3(v0.y, v1.y, v2.y))))
	if minX < 0 {
		minX = 0
	}
	if minY < 0 {
		minY = 0
	}
	if maxX >= dib.Width {
		maxX = dib.Width - 1
	}
	if maxY >= dib.Height {
		maxY = dib.Height - 1
	}

	for y := minY; y <= maxY; y++ {
		py := float32(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float32(x) + 0.5
			l0 := ((v1.y-v2.y)*(px-v2.x) + (v2.x-v1.x)*(py-v2.y)) / denom
			l1 := ((v2.y-v0.y)*(px-v2.x) + (v0.x-v2.x)*(py-v2.y)) / denom
			l2 := 1 - l0 - l1
			if l0 < 0 || l1 < 0 || l2 < 0 {
				continue
			}
			cr, cg, cb := ddsLerpColor(v0, v1, v2, l0, l1, l2)
			alpha := ddsClamp8(l0*float32(v0.alpha) + l1*float32(v1.alpha) + l2*float32(v2.alpha))
			if img != nil {
				u := l0*v0.u + l1*v1.u + l2*v2.u
				v := l0*v0.v + l1*v1.v + l2*v2.v
				trgb, ta := ddsSample(img, u, v)
				cr = uint8(int(cr) * int((trgb>>16)&0xff) / 255)
				cg = uint8(int(cg) * int((trgb>>8)&0xff) / 255)
				cb = uint8(int(cb) * int(trgb&0xff) / 255)
				alpha = uint8(int(alpha) * int(ta) / 255)
			}
			e.ddsWritePixel(x, y, cr, cg, cb, alpha, blend)
		}
	}
}

// ddsBlit 对应 sdl_RenderTexture：把源子矩形最近邻缩放到目标矩形，
// 并应用 alpha mod / 颜色 mod / 混合模式。
func (e *Engine) ddsBlit(img *demoImage, sx, sy, sw, sh, dx, dy, dw, dh int, alphaMod uint8, colorMod uint32, blend bool) {
	if img == nil || sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return
	}
	cr := uint8((colorMod >> 16) & 0xff)
	cg := uint8((colorMod >> 8) & 0xff)
	cb := uint8(colorMod & 0xff)
	for row := 0; row < dh; row++ {
		srcY := sy + row*sh/dh
		if srcY < 0 {
			srcY = 0
		} else if srcY >= img.h {
			srcY = img.h - 1
		}
		for col := 0; col < dw; col++ {
			srcX := sx + col*sw/dw
			if srcX < 0 {
				srcX = 0
			} else if srcX >= img.w {
				srcX = img.w - 1
			}
			p := img.pix[srcY*img.w+srcX]
			a := uint8(int(uint8(p>>24)) * int(alphaMod) / 255)
			r := uint8(int(uint8(p>>16)) * int(cr) / 255)
			g := uint8(int(uint8(p>>8)) * int(cg) / 255)
			b := uint8(int(uint8(p)) * int(cb) / 255)
			e.ddsWritePixel(dx+col, dy+row, r, g, b, a, blend)
		}
	}
}

// ddsBlitFull 整幅不透明贴图。
func (e *Engine) ddsBlitFull(img *demoImage) {
	if img == nil {
		return
	}
	e.ddsBlit(img, 0, 0, img.w, img.h, 0, 0, img.w, img.h, 255, 0xffffff, false)
}

// ddsBlitFullAlpha 整幅带 alpha mod 贴图。
func (e *Engine) ddsBlitFullAlpha(img *demoImage, alpha uint8, blend bool) {
	if img == nil {
		return
	}
	e.ddsBlit(img, 0, 0, img.w, img.h, 0, 0, img.w, img.h, alpha, 0xffffff, blend)
}

// ddsProject 对应 dDemo.c 的透视投影（NDC → 屏幕）。
func (e *Engine) ddsProject(wx, wy, wz float64) (float32, float32) {
	w := -wz * ddsProjWDenom
	if w <= 0 {
		w = 1e-5
	}
	x := (wx*ddsProjScaleX/w + 1.0) * float64(e.ddsViewW()) * 0.5
	y := (wy*ddsProjScaleY/w + 1.0) * float64(e.ddsViewH()) * 0.5
	return float32(x), float32(y)
}

// ddsLerpf 对应 lerpf。
func ddsLerpf(a, b, t float64) float64 { return a + (b-a)*t }

// ddsClampRectToScreen 对应 clamp_rect_to_screen：先把越界的角拉回，
// 再把所有角硬裁剪到屏幕边界。
func (e *Engine) ddsClampRectToScreen(xs, ys *[4]int) {
	vw, vh := e.ddsViewW(), e.ddsViewH()
	if vw <= 0 || vh <= 0 {
		return
	}
	for i := 0; i < 4; i++ {
		if xs[i] < 0 {
			for j := 0; j < 4; j++ {
				if j != i {
					xs[j] -= xs[i]
				}
			}
			xs[i] = 0
		}
		if ys[i] < 0 {
			for j := 0; j < 4; j++ {
				if j != i {
					ys[j] -= ys[i]
				}
			}
			ys[i] = 0
		}
		if xs[i] >= vw-1 {
			for j := 0; j < 4; j++ {
				if j != i {
					xs[j] += vw - 1 - xs[i]
				}
			}
			xs[i] = vw - 1
		}
		if ys[i] >= vh-1 {
			for j := 0; j < 4; j++ {
				if j != i {
					ys[j] += vh - 1 - ys[i]
				}
			}
			ys[i] = vh - 1
		}
	}
	for i := 0; i < 4; i++ {
		if xs[i] < 0 {
			xs[i] = 0
		}
		if xs[i] >= vw {
			xs[i] = vw - 1
		}
		if ys[i] < 0 {
			ys[i] = 0
		}
		if ys[i] >= vh {
			ys[i] = vh - 1
		}
	}
}

// ddsRenderAffineBg 对应 render_affine_bg：两次四边形映射
// （正向不透明 + 180° 旋转 50% alpha）。
func (e *Engine) ddsRenderAffineBg(img *demoImage, elapsed, duration int, angleDeg, scale float64, offsetX, offsetY int) {
	if img == nil || duration <= 0 || img.w <= 0 || img.h <= 0 {
		return
	}
	w := float64(e.ddsViewW())
	h := float64(e.ddsViewH())
	angle := angleDeg * math.Pi / 180
	hw, hh := w*0.5, h*0.5
	cosA, sinA := math.Cos(angle), math.Sin(angle)

	cxs := [4]float64{-hw, hw, hw, -hw}
	cys := [4]float64{-hh, -hh, hh, hh}
	var xs, ys [4]int
	for i := 0; i < 4; i++ {
		xs[i] = int((cosA*cxs[i]-sinA*cys[i])*scale+hw) + offsetX
		ys[i] = int((sinA*cxs[i]+cosA*cys[i])*scale+hh) + offsetY
	}
	e.ddsClampRectToScreen(&xs, &ys)

	t := float64(elapsed) / float64(duration)
	var uv [4][2]float64
	uv[0][0] = 0
	uv[0][1] = ddsLerpf(0, float64(ys[0]), t)
	uv[1][0] = ddsLerpf(w-1, float64(xs[1]), t)
	uv[1][1] = ddsLerpf(0, float64(ys[1]), t)
	uv[2][0] = ddsLerpf(w-1, float64(xs[2]), t)
	uv[2][1] = ddsLerpf(h-1, float64(ys[2]), t)
	uv[3][0] = ddsLerpf(0, float64(xs[3]), t)
	uv[3][1] = ddsLerpf(h-1, float64(ys[3]), t)
	for i := 0; i < 4; i++ {
		uv[i][0] /= float64(img.w)
		uv[i][1] /= float64(img.h)
	}

	var verts [4]ddsVertex
	for i := 0; i < 4; i++ {
		verts[i] = ddsVertex{color: 0xffffff, alpha: 255}
		if i == 1 || i == 2 {
			verts[i].x = float32(w)
		}
		if i == 2 || i == 3 {
			verts[i].y = float32(h)
		}
		verts[i].u = float32(uv[i][0])
		verts[i].v = float32(uv[i][1])
	}

	// Pass 1：正向映射层。
	e.ddsRenderQuad(img, verts, false)
	// Pass 2：180° 旋转映射层（TL<->BR、TR<->BL），半透明。
	for i := 0; i < 4; i++ {
		verts[i].alpha = 128
	}
	verts[0].u, verts[0].v = float32(uv[2][0]), float32(uv[2][1])
	verts[1].u, verts[1].v = float32(uv[3][0]), float32(uv[3][1])
	verts[2].u, verts[2].v = float32(uv[0][0]), float32(uv[0][1])
	verts[3].u, verts[3].v = float32(uv[1][0]), float32(uv[1][1])
	e.ddsRenderQuad(img, verts, true)
}

// ddsRenderScene0 对应 render_scene0。
func (e *Engine) ddsRenderScene0(elapsed int) {
	scrollBg := dds.images[79]
	sprite := dds.images[77]
	if sprite == nil {
		return
	}
	sprW, sprH := sprite.w, sprite.h
	const slideEnd = 4700
	duration := ddsSceneDuration[0]

	// 背景：DrawAffineSurfaceAlpha50 x2。
	e.ddsRenderAffineBg(scrollBg, elapsed, duration, 40.0, 0.55, -20, 100)

	destY := (e.ddsViewH() - sprH) / 2
	if elapsed < slideEnd {
		// 三份残影从更宽/更左的位置收拢到最终位置。
		a0Vals := [3]int{640, 480, 320}
		for _, a0 := range a0Vals {
			destW := a0 - ((a0-sprW)*elapsed)/slideEnd
			if destW <= 0 {
				continue
			}
			e.ddsBlit(sprite, 0, 0, sprW, sprH, e.ddsViewW()-2*destW, destY, destW, sprH, 0x80, 0xffffff, true)
		}
	} else {
		e.ddsBlit(sprite, 0, 0, sprW, sprH, e.ddsViewW()-2*sprW, destY, sprW, sprH, 0xd0, 0xffffff, true)
	}

	// 水平装饰线（向右生长）。
	lineW := 640
	if elapsed < slideEnd {
		lineW = 639*elapsed/slideEnd + 1
	}
	e.ddsFillRect(0, (sprH+e.ddsViewH())/2-4, lineW, 2, 0xc0c0c0, 255, false)

	// 垂直装饰线（贴着精灵右缘向下生长）。
	lineH := 480
	if elapsed < slideEnd {
		lineH = 479*elapsed/slideEnd + 1
	}
	e.ddsFillRect(e.ddsViewW()-sprW, 0, 2, lineH, 0xc0c0c0, 255, false)
}

// ddsRenderScene1 对应 render_scene1。
func (e *Engine) ddsRenderScene1(elapsed int) {
	scrollBg := dds.images[78]
	sprite := dds.images[76]
	if sprite == nil {
		return
	}
	duration := ddsSceneDuration[1]

	e.ddsRenderAffineBg(scrollBg, elapsed, duration, -45.0, 0.1, 0, 200)

	alpha := 255
	if elapsed < 3000 {
		alpha = elapsed * 255 / 3000
	}
	e.ddsBlit(sprite, 0, 0, sprite.w, sprite.h,
		(e.ddsViewW()-sprite.w)/2, (e.ddsViewH()-sprite.h)/2, sprite.w, sprite.h,
		uint8(alpha), 0xffffff, true)

	// 4000ms 之后淡到黑。
	if elapsed > 4000 {
		fadeAlpha := (elapsed - 4000) * 255 / (duration - 4000)
		if fadeAlpha > 255 {
			fadeAlpha = 255
		}
		e.ddsFadeOverlay(0, 0, 0, uint8(fadeAlpha))
	}
}

// ddsRenderScene2463D 对应 render_scene_2_4_6_3d：八阶段接近/停留/远离。
func (e *Engine) ddsRenderScene2463D(elapsed, phaseDur int, tex1, tex2 *demoImage) {
	bgMv := [4][3]float64{
		{-1.00000, -0.73446, 0.0},
		{+1.00000, -0.73446, 0.0},
		{+1.00000, +0.73446, 0.0},
		{-1.00000, +0.73446, 0.0},
	}
	objMv := [4][3]float64{
		{-1.00885, -0.74655, 0.0},
		{+1.00885, -0.74655, 0.0},
		{+1.00885, +0.74655, 0.0},
		{-1.00885, +0.74655, 0.0},
	}
	muv := [4][2]float32{
		{0.0, 0.0}, {1.0, 0.0}, {1.0, 1.0}, {0.0, 1.0},
	}

	var tx, tz, rotYDeg float64
	var tex *demoImage
	phase := float64(phaseDur)
	switch {
	case float64(elapsed) < phase:
		// Phase 0：接近，带 X 摆动，tex1。
		t := float64(elapsed) / phase
		tx = math.Sin(t*math.Pi) * -1.5
		tz = ddsLerpf(-9.0, -3.75, t)
		rotYDeg = ddsLerpf(-90.0, 0.0, t)
		tex = tex1
	case float64(elapsed) < phase*3:
		// Phase 1：静止，tex1。
		tx, tz, rotYDeg = 0.0, -3.75, 0.0
		tex = tex1
	case float64(elapsed) < phase*4:
		// Phase 2：远离，带 X 摆动，tex1。
		t := (float64(elapsed) - phase*3) / phase
		tx = math.Sin(t*math.Pi) * 1.5
		tz = ddsLerpf(-3.75, -9.0, t)
		rotYDeg = ddsLerpf(0.0, 90.0, t)
		tex = tex1
	case float64(elapsed) < phase*5:
		// Phase 3：接近，tex2。
		t := (float64(elapsed) - phase*4) / phase
		tx = math.Sin(t*math.Pi) * -1.5
		tz = ddsLerpf(-9.0, -3.75, t)
		rotYDeg = ddsLerpf(-90.0, 0.0, t)
		tex = tex2
	case float64(elapsed) < phase*7:
		// Phase 4：静止，tex2。
		tx, tz, rotYDeg = 0.0, -3.75, 0.0
		tex = tex2
	case float64(elapsed) < phase*8:
		// Phase 5：远离，tex2。
		t := (float64(elapsed) - phase*7) / phase
		tx = math.Sin(t*math.Pi) * 1.5
		tz = ddsLerpf(-3.75, -9.0, t)
		rotYDeg = ddsLerpf(0.0, 90.0, t)
		tex = tex2
	default:
		return
	}
	if tex == nil {
		return
	}

	angle := rotYDeg * math.Pi / 180
	cosA, sinA := math.Cos(angle), math.Sin(angle)

	var bgVerts, objVerts [4]ddsVertex
	for i := 0; i < 4; i++ {
		for pass := 0; pass < 2; pass++ {
			mv := bgMv
			if pass == 1 {
				mv = objMv
			}
			rx := cosA*mv[i][0] + sinA*mv[i][2]
			ry := mv[i][1]
			rz := -sinA*mv[i][0] + cosA*mv[i][2]
			wx := rx + tx
			wy := ry
			wz := rz + tz
			vx, vy := e.ddsProject(wx, wy, wz)
			v := ddsVertex{x: vx, y: vy, u: muv[i][0], v: muv[i][1], color: 0xffffff, alpha: 255}
			if pass == 0 {
				bgVerts[i] = v
			} else {
				objVerts[i] = v
			}
		}
	}

	// 对象边框先画成实色，再让背景四边形盖住中间，只留一圈边。
	for i := 0; i < 4; i++ {
		objVerts[i].color = 0xf4ddb5
	}
	e.ddsRenderQuad(nil, objVerts, false)

	for i := 0; i < 4; i++ {
		bgVerts[i].color = 0xffffff
	}
	e.ddsRenderQuad(tex, bgVerts, false)
}

// ddsRenderScene246 对应 render_scene_2_4_6。
func (e *Engine) ddsRenderScene246(elapsed, sceneIdx, spriteIdx, tex1Idx, tex2Idx int) {
	if sceneIdx < 0 || sceneIdx >= ddsNRScenes {
		return
	}
	duration := ddsSceneDuration[sceneIdx]
	bg := dds.images[9]
	sprite := dds.images[spriteIdx]
	shadowIdx := spriteIdx + 73
	var shadow *demoImage
	if shadowIdx >= 0 && shadowIdx < ddsNRTextures {
		shadow = dds.images[shadowIdx]
	}

	// 1. 背景整屏贴图。
	e.ddsBlitFull(bg)

	// 2. 3D 旋转四边形。
	phaseDur := (duration - 1000) / 8
	var tex1, tex2 *demoImage
	if tex1Idx >= 0 && tex1Idx < ddsNRTextures {
		tex1 = dds.images[tex1Idx]
	}
	if tex2Idx >= 0 && tex2Idx < ddsNRTextures {
		tex2 = dds.images[tex2Idx]
	}
	e.ddsRenderScene2463D(elapsed, phaseDur, tex1, tex2)

	// 3. 滚动精灵：从屏幕左外到右外。
	spriteW := 0
	if sprite != nil {
		spriteW = sprite.w
	}
	x := 0
	if spriteW != 0 {
		x = ((spriteW+e.ddsViewW())*elapsed)/duration - spriteW
	}

	if shadow != nil {
		// 阴影先画，颜色调成黑色。
		e.ddsBlit(shadow, 0, 0, shadow.w, shadow.h, x, 0, shadow.w, shadow.h, 255, 0, true)
	}
	if sprite != nil {
		e.ddsBlit(sprite, 0, 0, sprite.w, sprite.h, x, 0, sprite.w, sprite.h, 255, 0xffffff, true)
	}
}

// ddsRenderScene3579 对应 render_scene_3_5_7_9。
func (e *Engine) ddsRenderScene3579(elapsed, imageIdx int) {
	var mainImg, overlay *demoImage
	if imageIdx >= 0 && imageIdx < ddsNRTextures {
		mainImg = dds.images[imageIdx]
	}
	overlay = dds.images[9]

	if mainImg != nil {
		alpha := 0
		switch {
		case elapsed < 250:
			alpha = 0
		case elapsed < 1000:
			alpha = (elapsed - 250) * 255 / 750
		case elapsed < 3000:
			alpha = 255
		default:
			alpha = (4000 - elapsed) * 255 / 1000
		}
		if alpha < 0 {
			alpha = 0
		}
		if alpha > 255 {
			alpha = 255
		}
		if alpha > 0 {
			e.ddsBlit(mainImg, 0, 0, mainImg.w, mainImg.h, 0, 0, mainImg.w, mainImg.h,
				uint8(alpha), 0xffffff, alpha < 255)
		}
	}

	// Overlay：50% alpha，角点沿边旋转的四边形扭曲。
	if overlay != nil {
		t3 := float32(elapsed) / 12000.0 // 0 → 1/3
		w := float32(e.ddsViewW())
		h := float32(e.ddsViewH())
		verts := [4]ddsVertex{
			{x: 0, y: 0, u: t3, v: 0, color: 0xffffff, alpha: 128},         // TL
			{x: w, y: 0, u: 1.0, v: t3, color: 0xffffff, alpha: 128},       // TR
			{x: w, y: h, u: 1.0 - t3, v: 1.0, color: 0xffffff, alpha: 128}, // BR
			{x: 0, y: h, u: 0, v: 1.0 - t3, color: 0xffffff, alpha: 128},   // BL
		}
		e.ddsRenderQuad(overlay, verts, true)
	}
}

// ddsRenderScene8 对应 render_scene8：6 张图的交叉淡入淡出。
func (e *Engine) ddsRenderScene8(elapsed int) {
	duration := ddsSceneDuration[8]
	seg := duration / 7
	imgs := dds.images[80:86]

	if elapsed < seg {
		// 第 1 段：从黑淡入 image[0]。
		alpha := 255
		if seg > 0 {
			alpha = elapsed * 255 / seg
		}
		if alpha > 255 {
			alpha = 255
		}
		if imgs[0] != nil {
			e.ddsBlitFullAlpha(imgs[0], uint8(alpha), true)
		}
	} else if elapsed < 6*seg {
		// 第 2–6 段：image[idx] → image[idx+1] 交叉淡化。
		idx := elapsed/seg - 1 // 0..4
		alpha := 255
		if seg > 0 {
			alpha = ((elapsed - (idx+1)*seg) * 255) / seg
		}
		if alpha > 255 {
			alpha = 255
		}
		if imgs[idx] != nil {
			e.ddsBlitFull(imgs[idx])
		}
		if imgs[idx+1] != nil {
			e.ddsBlitFullAlpha(imgs[idx+1], uint8(alpha), true)
		}
	} else {
		// 第 7 段：保持 image[5]。
		if imgs[5] != nil {
			e.ddsBlitFull(imgs[5])
		}
	}
}

// ddsRenderScene10 对应 render_scene10。
func (e *Engine) ddsRenderScene10(elapsed int) {
	duration := ddsSceneDuration[10]
	surface3 := dds.images[10]

	if elapsed < 6454 {
		// Phase 1：14 帧动画，每帧 461ms 内轮换三张小图。
		frame := elapsed / 461
		phase := elapsed % 461
		var idx int
		if phase < 153 {
			idx = 18 + frame
		} else if phase < 307 {
			idx = 32 + frame*2
		} else {
			idx = 32 + frame*2 + 1
		}
		if idx >= 0 && idx < ddsNRTextures {
			if tex := dds.images[idx]; tex != nil {
				e.ddsBlitFull(tex)
			}
		}
	} else if elapsed < 9610 {
		// Phase 2：从底部中央小区域放大到全屏（四次方 ease-in）。
		h4 := e.ddsViewH() / 4
		progress := 1.0 - float64(elapsed-6454)/float64(9610-6454)
		ease := math.Pow(progress, 4.0)
		srcW := ddsLerpf(float64(e.ddsViewW()), 16.0, ease)
		srcH := ddsLerpf(float64(e.ddsViewH()), float64(h4), ease)
		sx := int((float64(e.ddsViewW()) - srcW) * 0.5)
		sy := int(float64(e.ddsViewH()) - srcH)
		if surface3 != nil {
			e.ddsBlit(surface3, sx, sy, int(srcW), int(srcH), 0, 0,
				e.ddsViewW(), e.ddsViewH(), 255, 0xffffff, true)
		}
	} else {
		// Phase 3：淡出到黑。
		blendAlpha := (elapsed - 9610) * 255 / (duration - 9610)
		if blendAlpha > 255 {
			blendAlpha = 255
		}
		combined := 255 - blendAlpha
		if surface3 != nil {
			e.ddsBlit(surface3, 0, 0, surface3.w, surface3.h, 0, 0,
				surface3.w, surface3.h, uint8(combined), 0xffffff, combined < 255)
		}
	}
}

// ddsSlideImage 是 scene11 的“从上往下穿过屏幕”的半透明贴图。
func (e *Engine) ddsSlideImage(tex *demoImage, t, unit int) {
	if tex == nil || unit <= 0 {
		return
	}
	y := (tex.h+e.ddsViewH())*t/unit - tex.h
	e.ddsBlit(tex, 0, 0, tex.w, tex.h, (e.ddsViewW()-tex.w)/2, y, tex.w, tex.h, 0x80, 0xffffff, true)
}

// ddsOverlayPingpong 是 scene11 的乒乓淡入淡出 overlay。
func (e *Engine) ddsOverlayPingpong(tex *demoImage, t, unit int) {
	if tex == nil || unit <= 0 || unit/2 <= 0 {
		return
	}
	t2 := t % unit
	if t2 >= unit/2 {
		t2 = unit - t2
	}
	alpha := t2 * 255 / (unit / 2)
	if alpha > 255 {
		alpha = 255
	}
	e.ddsBlitFullAlpha(tex, uint8(alpha), true)
}

// ddsRenderScene11 对应 render_scene11：31.6 秒、8 段的分层动画。
func (e *Engine) ddsRenderScene11(elapsed int) {
	duration := ddsSceneDuration[11]
	unit := duration / 8
	bg := dds.images[60]

	// 背景：整段时长内从下往上滚动。
	if bg != nil {
		scroll := (bg.h - e.ddsViewH()) * elapsed / duration
		srcY := (bg.h - e.ddsViewH()) - scroll
		if srcY < 0 {
			srcY = 0
		}
		srcW := e.ddsViewW()
		if bg.w < srcW {
			srcW = bg.w
		}
		e.ddsBlit(bg, 0, srcY, srcW, e.ddsViewH(), 0, 0, srcW, e.ddsViewH(), 255, 0xffffff, false)
	}

	switch {
	case elapsed < unit:
		// 第 0 段：只有背景。
	case elapsed < unit*2:
		e.ddsSlideImage(dds.images[63], elapsed-unit, unit)
	case elapsed < unit*3:
		e.ddsOverlayPingpong(dds.images[69], elapsed, unit)
	case elapsed < unit*4:
		e.ddsSlideImage(dds.images[62], elapsed-unit*3, unit)
	case elapsed < unit*5:
		e.ddsOverlayPingpong(dds.images[70], elapsed, unit)
	case elapsed < unit*6:
		e.ddsSlideImage(dds.images[61], elapsed-unit*5, unit)
	case elapsed < unit*7:
		e.ddsOverlayPingpong(dds.images[71], elapsed, unit)
	default:
		// 第 7 段：白色淡出。
		fadeAlpha := 255
		if duration > unit*7 {
			fadeAlpha = (elapsed - unit*7) * 255 / (duration - unit*7)
		}
		if fadeAlpha > 255 {
			fadeAlpha = 255
		}
		e.ddsFadeOverlay(0xff, 0xff, 0xff, uint8(fadeAlpha))
	}
}

// ddsRenderScene12_3D 对应 render_scene12_3d：绕 Y 轴旋转两圈的菱形四边形。
func (e *Engine) ddsRenderScene12_3D(elapsed int) {
	tex := dds.images[67]
	if tex == nil {
		return
	}
	mv := [4][3]float64{
		{0.00000, -0.51524, 0.0},
		{0.28806, 0.22720, 0.0},
		{0.00000, 0.51524, 0.0},
		{-0.28806, -0.22720, 0.0},
	}
	muv := [4][2]float32{
		{0.0, 0.0}, {1.0, 0.0}, {1.0, 1.0}, {0.0, 1.0},
	}

	t := float64(elapsed - 7803)
	angle := t * (4.0 * math.Pi / 1594.0)
	cosA, sinA := math.Cos(angle), math.Sin(angle)

	var verts [4]ddsVertex
	for i := 0; i < 4; i++ {
		rx := cosA*mv[i][0] + sinA*mv[i][2]
		ry := mv[i][1]
		rz := -sinA*mv[i][0] + cosA*mv[i][2]
		wx := rx + 0.01
		wy := ry
		wz := rz - 2.4
		x, y := e.ddsProject(wx, wy, wz)
		verts[i] = ddsVertex{x: x, y: y, u: muv[i][0], v: muv[i][1], color: 0xffffff, alpha: 255}
	}
	e.ddsRenderQuad(tex, verts, false)
}

// ddsRenderScene12 对应 render_scene12。
func (e *Engine) ddsRenderScene12(elapsed int) {
	bgA := dds.images[64]
	bgB := dds.images[65]
	overlay := dds.images[66]
	w, h := e.ddsViewW(), e.ddsViewH()

	switch {
	case elapsed < 2076:
		e.ddsBlitFull(bgA)
		whiteAlpha := 0xff - (elapsed*0xff)/2076
		e.ddsFadeOverlay(0xff, 0xff, 0xff, uint8(whiteAlpha))
	case elapsed < 2226:
		e.ddsBlitFull(bgA)
	case elapsed < 3826:
		e.ddsBlitFull(bgA)
		alpha := ((elapsed - 2226) * 0xff) / 1600
		if alpha > 0xff {
			alpha = 0xff
		}
		e.ddsBlitFullAlpha(bgB, uint8(alpha), true)
	case elapsed < 3976:
		e.ddsBlitFull(bgB)
	case elapsed < 7803:
		if bgB != nil {
			e.ddsBlit(bgB, 0, 0, bgB.w, bgB.h, 0, 0, bgB.w, bgB.h, 255, 0xffffff, true)
		}
		whiteAlpha := ((elapsed - 3976) * 0xff) / 3827
		if whiteAlpha > 0xff {
			whiteAlpha = 0xff
		}
		e.ddsFadeOverlay(0xff, 0xff, 0xff, uint8(whiteAlpha))
	case elapsed < 9397:
		// 白底 + 3D 旋转四边形 + overlay 淡入。
		e.ddsFillRect(0, 0, w, h, 0xffffff, 255, false)
		e.ddsRenderScene12_3D(elapsed)
		if overlay != nil {
			alpha := ((elapsed - 7803) * 0xff) / 1594
			if alpha > 0xff {
				alpha = 0xff
			}
			e.ddsBlitFullAlpha(overlay, uint8(alpha), true)
		}
	default:
		e.ddsBlitFull(overlay)
	}
}

// ddsRedraw 对应 redraw：清屏后按当前场景绘制。
func (e *Engine) ddsRedraw() {
	e.ddsClear()
	switch dds.scene {
	case 0:
		e.ddsRenderScene0(dds.elapsed)
	case 1:
		e.ddsRenderScene1(dds.elapsed)
	case 2:
		e.ddsRenderScene246(dds.elapsed, 2, 0, 3, 4)
	case 3:
		e.ddsRenderScene3579(dds.elapsed, 11)
	case 4:
		e.ddsRenderScene246(dds.elapsed, 4, 1, 5, 6)
	case 5:
		e.ddsRenderScene3579(dds.elapsed, 12)
	case 6:
		e.ddsRenderScene246(dds.elapsed, 6, 2, 7, 8)
	case 7:
		e.ddsRenderScene3579(dds.elapsed, 13)
	case 8:
		e.ddsRenderScene8(dds.elapsed)
	case 9:
		e.ddsRenderScene3579(dds.elapsed, 14)
	case 10:
		e.ddsRenderScene10(dds.elapsed)
	case 11:
		e.ddsRenderScene11(dds.elapsed)
	case 12:
		e.ddsRenderScene12(dds.elapsed)
	}
}

// ---- NightDemonDemo / tDemo 共用 ----

// demoPlayAlk 逐帧播放 ALK 里的 JPEG，30fps，按键可取消。
//
// 上游 sys_keywait(wait_ms, KEYWAIT_CANCELABLE) 在等待期间收按键；
// 这里用 wait.go 的 keyWait（阻塞原语），语义相同。
func (e *Engine) demoPlayAlk(alk *demoAlkArchive, mus int) {
	if alk == nil {
		return
	}
	// while (sys_getInputInfo()); // wait for key up
	e.keyReleaseWait(e.getInputInfo(), false)

	if mus != 0 && e.Music != nil {
		e.Music.BGMPlay(mus, 0, 100, 0)
	}

	start := e.nowMS
	for !e.IsQuit {
		i := int((e.nowMS - start) / (1000 / 30))
		if i >= len(alk.entries) {
			break
		}
		e.demoPlayAlkFrame(alk, i)

		waitMS := (i+1)*(1000/30) - int(e.nowMS-start)
		if waitMS > 0 {
			if e.keyWait(waitMS, keywaitCancelable) != 0 {
				break
			}
		} else {
			e.AGS.UpdateFull()
			if e.getInputInfo() != 0 {
				break
			}
			// 上游在这里忙等；VM 里必须让出，否则宿主没有机会推进时钟。
			e.sleep(1)
		}
	}

	if mus != 0 && e.Music != nil {
		e.Music.BGMStop(mus, 0)
	}
}

// demoPlayAlkFrame 解码一帧 JPEG 并整屏贴到画布。
func (e *Engine) demoPlayAlkFrame(alk *demoAlkArchive, i int) {
	if i < 0 || i >= len(alk.entries) {
		return
	}
	cg, ok := gfx.JpegExtract(alk.entries[i].data)
	if !ok || cg == nil {
		e.logWarning("Cannot decode CG %d", i)
		return
	}
	img := e.demoCGToImage(cg, false)
	if img == nil {
		return
	}
	e.ddsBlit(img, 0, 0, img.w, img.h, 0, 0, img.w, img.h, 255, 0xffffff, false)
	e.AGS.UpdateFull()
}

// ---- AliceLogo ----

func (e *Engine) aliceLogoInit() {
	e.getCaliValue() // ISys3x
	e.getCaliValue() // IWinMsg
	e.getCaliValue() // ITimer
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

func (e *Engine) aliceLogoSetWaveNum() {
	e.getCaliValue()
	e.getCaliValue()
}

func (e *Engine) aliceLogoRun() {
	e.getCaliValue()
	e.getCaliValue()
}

// ---- NightDemonDemo ----

func (e *Engine) nightDemonDemoInit() {
	e.getCaliValue() // ISys3x
	e.getCaliValue() // IWinMsg
	e.getCaliValue() // ITimer
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

func (e *Engine) nightDemonDemoRun() {
	demonum := e.getCaliValue() // デモ番号 0,1,2
	e.getCaliValue()

	if demonum < 0 || demonum >= 3 {
		e.logWarning("NightDemonDemo: invalid demo number %d", demonum)
		return
	}
	// 上游 nact->files.alk[demonum + 1] 与 ndemo_mus[demonum]。
	alk := e.demoAlkNew(e.Files.ALK[demonum+1])
	mus := [3]int{0, 1, 85}[demonum]
	e.demoPlayAlk(alk, mus)
}

// ---- dDemo ----

func (e *Engine) dDemoInit() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	v := e.getCaliVariable()

	path := e.Files.ALK[0] // dDEMO.alk
	if path == "" {
		e.logWarning("dDEMO.alk not found")
		return // 上游在这里不写结果变量
	}
	alk := e.demoAlkNew(path) // 打不开时 demoAlkNew 已经记录警告
	if alk == nil {
		if v != nil {
			*v = 0
		}
		return
	}
	if len(alk.entries) < ddsNRTextures {
		e.logWarning("dDEMO.alk has %d entries, expected %d", len(alk.entries), ddsNRTextures)
		if v != nil {
			*v = 0
		}
		return
	}
	for i := 0; i < ddsNRTextures; i++ {
		loadAsAlpha := i < 18 || i > 60
		dds.images[i] = e.demoLoadImage(alk.entries[i].data, loadAsAlpha)
		if dds.images[i] == nil {
			e.logWarning("failed to load image %d in dDEMO.alk", i)
		}
	}
	if v != nil {
		*v = 1
	}
}

func (e *Engine) dDemoSetKeyCancelFlag() {
	dds.keyCancel = e.getCaliValue() != 0
}

func (e *Engine) dDemoSetLoopFlag() {
	dds.loop = e.getCaliValue() != 0
}

func (e *Engine) dDemoRun() {
	if e.Music != nil {
		e.cmdSCDStart(13, 1)
	}

	start := e.nowMS
	currentScene := 0
	dds.scene = 0
	dds.elapsed = 0
	for !e.IsQuit && !(e.getInputInfo() != 0 && dds.keyCancel) {
		now := e.nowMS
		if currentScene < ddsNRScenes && now-start >= int64(ddsSceneDuration[currentScene]) {
			currentScene++
			if currentScene < ddsNRScenes {
				start = now
			} else if dds.loop {
				if e.Music != nil {
					e.cmdSCDStop()
				}
				currentScene = 0
				start = now
				if e.Music != nil {
					e.cmdSCDStart(13, 1)
				}
			}
		}
		if currentScene >= ddsNRScenes {
			break
		}
		dds.scene = currentScene
		dds.elapsed = int(now - start)
		e.ddsRedraw()
		e.sleep(1000 / ddsFPS) // sys_wait_vsync
	}

	if e.Music != nil {
		e.cmdSCDStop()
	}
	for i := range dds.images {
		dds.images[i] = nil
	}
}

// ---- eDemo / eeDemo / nDEMO / nDEMOE / oDEMO ----
//
// 上游这些模块的 Init 写结果变量（nDEMO 写 0，nDEMOE 不写），其余函数
// 只消费参数。没有可移植的动画逻辑，这里保持完全相同的参数顺序。

func (e *Engine) eDemoInit() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

func (e *Engine) eDemoSetKeyCancelFlag() { e.getCaliValue() }
func (e *Engine) eDemoSetLoopFlag()      { e.getCaliValue() }
func (e *Engine) eDemoSetDrawStaffFlag() { e.getCaliValue() }
func (e *Engine) eDemoRun()              {}

func (e *Engine) eeDemoInit() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

func (e *Engine) eeDemoSetKeyCancelFlag() { e.getCaliValue() }
func (e *Engine) eeDemoSetLoopFlag()      { e.getCaliValue() }
func (e *Engine) eeDemoRun()              { e.getCaliValue() }

func (e *Engine) nDemoInit() {
	e.getCaliValue() // ISys3x
	e.getCaliValue() // IWinMsg
	e.getCaliValue() // ITimer
	if v := e.getCaliVariable(); v != nil {
		*v = 0
	}
}

func (e *Engine) nDemoSetKeyCancelFlag() { e.getCaliValue() }
func (e *Engine) nDemoSetLoopFlag()      { e.getCaliValue() }
func (e *Engine) nDemoRun()              {}

func (e *Engine) nDemoEInit() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliVariable() // 上游读了但不写
}

func (e *Engine) nDemoESetKeyCancelFlag() { e.getCaliValue() }
func (e *Engine) nDemoERun()              {}

func (e *Engine) oDemoInit() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

func (e *Engine) oDemoSetKeyCancelFlag() { e.getCaliValue() }
func (e *Engine) oDemoSetLoopFlag()      { e.getCaliValue() }
func (e *Engine) oDemoRun()              {}

// ---- tDemo ----

func (e *Engine) tDemoInit() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

func (e *Engine) tDemoSetKeyCancelFlag() { e.getCaliValue() }
func (e *Engine) tDemoSetLoopFlag()      { e.getCaliValue() }

func (e *Engine) tDemoRun() {
	alk := e.demoAlkNew(e.Files.ALK[0]) // tDEMO.alk
	e.demoPlayAlk(alk, tDemoMusicNo)
}

func init() {
	registerModule(Module{
		Name: "AliceLogo",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).aliceLogoInit},
			{Name: "Run", Entry: (*Engine).aliceLogoRun},
			{Name: "SetWaveNum", Entry: (*Engine).aliceLogoSetWaveNum},
		},
	})
	registerModule(Module{
		Name: "NightDemonDemo",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).nightDemonDemoInit},
			{Name: "Run", Entry: (*Engine).nightDemonDemoRun},
		},
	})
	registerModule(Module{
		Name: "dDemo",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).dDemoInit},
			{Name: "Run", Entry: (*Engine).dDemoRun},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).dDemoSetKeyCancelFlag},
			{Name: "SetLoopFlag", Entry: (*Engine).dDemoSetLoopFlag},
		},
	})
	registerModule(Module{
		Name: "eDemo",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).eDemoInit},
			{Name: "Run", Entry: (*Engine).eDemoRun},
			{Name: "SetDrawStaffFlag", Entry: (*Engine).eDemoSetDrawStaffFlag},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).eDemoSetKeyCancelFlag},
			{Name: "SetLoopFlag", Entry: (*Engine).eDemoSetLoopFlag},
		},
	})
	registerModule(Module{
		Name: "eeDemo",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).eeDemoInit},
			{Name: "Run", Entry: (*Engine).eeDemoRun},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).eeDemoSetKeyCancelFlag},
			{Name: "SetLoopFlag", Entry: (*Engine).eeDemoSetLoopFlag},
		},
	})
	registerModule(Module{
		Name: "nDEMO",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).nDemoInit},
			{Name: "Run", Entry: (*Engine).nDemoRun},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).nDemoSetKeyCancelFlag},
			{Name: "SetLoopFlag", Entry: (*Engine).nDemoSetLoopFlag},
		},
	})
	registerModule(Module{
		Name: "nDEMOE",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).nDemoEInit},
			{Name: "Run", Entry: (*Engine).nDemoERun},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).nDemoESetKeyCancelFlag},
		},
	})
	registerModule(Module{
		Name: "oDEMO",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).oDemoInit},
			{Name: "Run", Entry: (*Engine).oDemoRun},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).oDemoSetKeyCancelFlag},
			{Name: "SetLoopFlag", Entry: (*Engine).oDemoSetLoopFlag},
		},
	})
	registerModule(Module{
		Name: "tDemo",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: (*Engine).tDemoInit},
			{Name: "Run", Entry: (*Engine).tDemoRun},
			{Name: "SetKeyCancelFlag", Entry: (*Engine).tDemoSetKeyCancelFlag},
			{Name: "SetLoopFlag", Entry: (*Engine).tDemoSetLoopFlag},
		},
	})
}
