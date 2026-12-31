// Package gfx 是 xsystem35 的软件图形层。
//
// 对应上游 src/ags.c、gfx_*.c、effect.c、ecopy.c、image.c、bmp.c、qnt.c、
// cg.c、font.c、hankaku.c、utfsjis.c、vsp.c、pms.c。上游把画布存在
// SDL_Surface 里，本移植用一个等价的 Go Surface 保存同样的“原始像素值”：
//
//   - Depth 8：Pix 里是调色板下标（0..255），与 SDL_PIXELFORMAT_INDEX8 一致；
//   - Depth 16：Pix 里是 RGB565，与 SDL_PIXELFORMAT_RGB565 一致；
//   - Depth 24：Pix 里是 0x00RRGGBB，与 SDL_PIXELFORMAT_RGB888 一致。
//
// 不把像素统一展开成 RGBA 的原因：上游大量命令按“颜色号”做运算
// （ags_changeColorArea、ags_copyPaletteShift、wrapColor），一旦提前展开就再也
// 拿不回原始下标，行为会变。只有真正交给宿主的最后一帧才做调色板展开。
package gfx

import (
	"math"

	"kizuna/enginego/core"
)

// Color 对应 SDL_Color。
type Color struct{ R, G, B, A uint8 }

// Rect 对应 SDL_Rect。
type Rect struct{ X, Y, W, H int }

// Empty 报告矩形是否不含任何像素。
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Intersect 对应 SDL_GetRectIntersection：返回交集与是否相交。
func Intersect(a, b Rect) (Rect, bool) {
	x := max(a.X, b.X)
	y := max(a.Y, b.Y)
	right := min(a.X+a.W, b.X+b.W)
	bottom := min(a.Y+a.H, b.Y+b.H)
	if right <= x || bottom <= y {
		return Rect{}, false
	}
	return Rect{X: x, Y: y, W: right - x, H: bottom - y}, true
}

// Surface 对应上游的 SDL_Surface（只保留 xsystem35 实际用到的部分）。
type Surface struct {
	Width, Height int
	Depth         int
	// Pix 每像素一个 uint32：8bpp 存下标，16bpp 存 RGB565，24bpp 存 RGB888。
	Pix []uint32
	// Alpha 是可选 alpha 平面（depth > 8 时由 ags_setWorldSize 分配），
	// 每个像素一个字节，与上游 surface_t.alpha 同构。
	Alpha []byte
	text  []surfaceGlyph
}

// NewSurface 分配一块画布。深度只允许 8/16/24，与上游 SDL 表面格式一致。
func NewSurface(width, height, depth int) *Surface {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	if depth != 8 && depth != 16 && depth != 24 {
		depth = 8
	}
	s := &Surface{Width: width, Height: height, Depth: depth}
	s.Pix = make([]uint32, width*height)
	return s
}

// Index 返回 (x,y) 在 Pix 中的下标；越界返回 -1。
func (s *Surface) Index(x, y int) int {
	if s == nil || x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return -1
	}
	return y*s.Width + x
}

// Pixel 读原始像素值；越界返回 0（上游指针越界是未定义行为，这里给安全值）。
func (s *Surface) Pixel(x, y int) uint32 {
	if i := s.Index(x, y); i >= 0 {
		return s.Pix[i]
	}
	return 0
}

// SetPixel 写原始像素值。
func (s *Surface) SetPixel(x, y int, v uint32) {
	if i := s.Index(x, y); i >= 0 {
		s.Pix[i] = v
	}
}

// AlphaAt 返回 alpha 平面上的字节指针；没有 alpha 平面或越界返回 nil。
func (s *Surface) AlphaAt(x, y int) *byte {
	i := s.Index(x, y)
	if i < 0 || s.Alpha == nil {
		return nil
	}
	return &s.Alpha[i]
}

// Fill 用原始像素值填满整块画布。
func (s *Surface) Fill(v uint32) {
	for i := range s.Pix {
		s.Pix[i] = v
	}
}

// RGB 把原始像素值按当前深度展开成 8 位分量。8bpp 需要调色板。
func RGB(pixel uint32, depth int, pal *[256]Color) (r, g, b uint8) {
	switch depth {
	case 8:
		c := pal[byte(pixel)]
		return c.R, c.G, c.B
	case 16:
		v := uint16(pixel)
		r = uint8((v >> 11) & 0x1f)
		g = uint8((v >> 5) & 0x3f)
		b = uint8(v & 0x1f)
		return r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2
	default:
		return uint8(pixel >> 16), uint8(pixel >> 8), uint8(pixel)
	}
}

// ToRGBA 把画布展开成宿主使用的 RGBA8888。alpha 平面缺省按不透明处理。
func (s *Surface) ToRGBA(dst []byte, pal *[256]Color) {
	s.writePixels(dst, pal, 0, 2)
}

func (s *Surface) writePixels(dst []byte, pal *[256]Color, red, blue int) {
	if s == nil || len(dst) < s.Width*s.Height*4 {
		return
	}
	out := dst
	switch s.Depth {
	case 8:
		// 8bpp 是热路径：先把 256 色调色板展开成查找表，再逐像素查表，
		// 避免每个像素都做一次结构体解引用和分支。
		var lut [256]uint32
		for i := range lut {
			c := pal[i]
			lut[i] = uint32(c.R)<<uint(red*8) | uint32(c.G)<<8 | uint32(c.B)<<uint(blue*8)
		}
		for i, p := range s.Pix {
			v := lut[byte(p)]
			o := i * 4
			out[o+0] = byte(v)
			out[o+1] = byte(v >> 8)
			out[o+2] = byte(v >> 16)
			out[o+3] = 0xff
		}
	case 16:
		for i, p := range s.Pix {
			v := uint16(p)
			r := uint8((v >> 11) & 0x1f)
			g := uint8((v >> 5) & 0x3f)
			b := uint8(v & 0x1f)
			o := i * 4
			out[o+red] = r<<3 | r>>2
			out[o+1] = g<<2 | g>>4
			out[o+blue] = b<<3 | b>>2
			out[o+3] = 0xff
		}
	default:
		for i, p := range s.Pix {
			o := i * 4
			out[o+red] = byte(p >> 16)
			out[o+1] = byte(p >> 8)
			out[o+blue] = byte(p)
			out[o+3] = 0xff
		}
	}
	if s.Alpha != nil {
		for i := range s.Alpha {
			out[i*4+3] = s.Alpha[i]
		}
	}
}

// AGS 对应上游全局结构 nact->ags（ags.h 的 struct _ags）。
//
// 与 SDL 相关的字段（窗口、渲染器、纹理、调色板对象）被去掉：Kizuna 的宿主
// 只接收最终像素与文字 run。其余字段保持上游语义。
type AGS struct {
	Pal        [256]Color // 系统调色板
	PalChanged bool

	WorldWidth  int
	WorldHeight int
	WorldDepth  int

	ViewArea Rect

	DIB *Surface // 主画布
	// window 是脚本显式使用 grBlt 后的窗口纹理。它独立于 DIB，避免把显示拷贝写回场景资源。
	window *Surface

	FontType            int
	FontWeight          int
	TextDecorationType  int
	TextDecorationColor int

	MouseWarpEnabled bool
	NoAntialias      bool
	NoImageCursor    bool
	imageCursorType  int
	imageCursors     map[int]*imageCursor
	// TextEncoding 是 VM 传入文本的编码（SJIS 或 UTF-8）。上游在
	// nact->encoding 里保存它，文字绘制时按同一编码切分字符。
	TextEncoding CharacterEncoding

	// NeedUpdate/FadeOuted 对应 ags.c 的 need_update/fade_outed。
	NeedUpdate bool
	FadeOuted  bool
	// FadeMask 是显示层的不透明度（0..255），对应上游“改系统调色板”的淡入
	// 淡出效果：255 显示原画，0 显示 FadeBaseColor。它只影响 ToRGBA 的输出，
	// 绝不修改 DIB 像素，所以淡出后再淡入能恢复原画面。
	FadeMask uint8
	// FadeBaseColor 为真时淡出到白色（WhiteOut/WhiteIn），否则黑色。
	FadeBaseColor bool
	// CursorMoveTime 对应 ags.c 的 cursor_move_time（毫秒）。
	CursorMoveTime int
}

// 与上游 xsystem35.h 相同的默认尺寸。
const (
	DefaultWidth  = 640
	DefaultHeight = 480
	DefaultDepth  = 8
)

// 字体类型与字重（font.h）。
const (
	FontGothic = iota
	FontMincho
	FontTypeMax
)

const (
	FontWeightNormal = iota
	FontWeightBold
)

// 文字装饰类型（ags.h 的 TextDecorationType）。
const (
	TextDecorationNone = iota
	TextDecorationDropShadowBottom
	TextDecorationDropShadowRight
	TextDecorationDropShadowBottomRight
	TextDecorationOutline
	_
	TextDecorationBoldHorizontal
	TextDecorationBoldVertical
	TextDecorationBoldHorizontalVertical
	TextDecorationUnderline
	TextDecorationDropShadowOutline
)

// NewAGS 对应上游 ags_init：建立默认画布与初始调色板。
// 上游在这里创建 SDL 窗口；宿主侧没有窗口，所以只保留状态初始化。
func NewAGS() *AGS {
	a := &AGS{
		WorldWidth:       DefaultWidth,
		WorldHeight:      DefaultHeight,
		WorldDepth:       DefaultDepth,
		ViewArea:         Rect{W: DefaultWidth, H: DefaultHeight},
		FontType:         FontGothic,
		FontWeight:       FontWeightBold,
		MouseWarpEnabled: true,
		NeedUpdate:       true,
		CursorMoveTime:   50,
		FadeMask:         255,
		TextEncoding:     EncodingShiftJIS,
	}
	a.DIB = NewSurface(DefaultWidth, DefaultHeight, DefaultDepth)
	a.InitPalette()
	return a
}

// initialPalette 是上游 ags.c initPal 的内置调色板，保留原始值。
var initialPalette = [256]Color{
	0:   {R: 0, G: 0, B: 0},
	1:   {R: 128, G: 0, B: 0},
	2:   {R: 0, G: 128, B: 0},
	3:   {R: 128, G: 128, B: 0},
	4:   {R: 0, G: 0, B: 128},
	5:   {R: 128, G: 0, B: 128},
	6:   {R: 0, G: 128, B: 128},
	7:   {R: 192, G: 192, B: 192},
	8:   {R: 192, G: 220, B: 192},
	9:   {R: 166, G: 202, B: 240},
	15:  {R: 255, G: 255, B: 255},
	246: {R: 255, G: 251, B: 240},
	247: {R: 160, G: 160, B: 164},
	248: {R: 128, G: 128, B: 128},
	249: {R: 255, G: 0, B: 0},
	250: {R: 0, G: 255, B: 0},
	251: {R: 255, G: 255, B: 0},
	252: {R: 0, G: 0, B: 255},
	253: {R: 255, G: 0, B: 255},
	254: {R: 0, G: 255, B: 255},
	255: {R: 255, G: 255, B: 255},
}

// InitPalette 对应 initPal：重置为内置调色板并标记变更。
func (a *AGS) InitPalette() {
	a.Pal = initialPalette
	for i := range a.Pal {
		a.Pal[i].A = 255
	}
	a.PalChanged = true
}

// SetWorldSize 对应 ags_setWorldSize：重建画布与 alpha 平面。
func (a *AGS) SetWorldSize(width, height, depth int) {
	a.WorldWidth = width
	a.WorldHeight = height
	a.WorldDepth = depth
	a.DIB = NewSurface(width, height, depth)
	if depth > 8 {
		a.DIB.Alpha = make([]byte, width*height)
		for i := range a.DIB.Alpha {
			a.DIB.Alpha[i] = 255
		}
	}
	a.FadeOuted = false
	a.PalChanged = true
}

// SetViewArea 对应 ags_setViewArea。
func (a *AGS) SetViewArea(x, y, w, h int) {
	if a.window != nil && (a.ViewArea.W != w || a.ViewArea.H != h) {
		if w > 0 && h > 0 && int64(w)*int64(h) <= 16*1024*1024 {
			a.window = NewSurface(w, h, 24)
		} else {
			a.window = nil
		}
	}
	a.ViewArea = Rect{X: x, Y: y, W: w, H: h}
}

// CheckParam 对应 ags_check_param：把矩形裁到世界范围内。
// 返回值表示裁剪后是否仍有可见区域；x/y/w/h 会被原地修改，调用方必须使用新值。
func (a *AGS) CheckParam(x, y, w, h *int) bool {
	if *x >= a.WorldWidth {
		core.Logf("ags: Illegal Param x = %d (max=%d)", *x, a.WorldWidth)
		return false
	}
	if *y >= a.WorldHeight {
		core.Logf("ags: Illegal Param y = %d (max=%d)", *y, a.WorldHeight)
		return false
	}
	if *x < 0 {
		*w += *x
		*x = 0
	}
	if *y < 0 {
		*h += *y
		*y = 0
	}
	if *x+*w > a.WorldWidth {
		*w = a.WorldWidth - *x
	}
	if *y+*h > a.WorldHeight {
		*h = a.WorldHeight - *y
	}
	return *w > 0 && *h > 0
}

// CheckParamXY 对应 ags_check_param_xy。
func (a *AGS) CheckParamXY(x, y *int) bool {
	if *x >= a.WorldWidth || *y >= a.WorldHeight {
		return false
	}
	if *x < 0 {
		*x = 0
	}
	if *y < 0 {
		*y = 0
	}
	return true
}

// SetExposeSwitch 对应 ags_setExposeSwitch。
func (a *AGS) SetExposeSwitch(on bool) { a.NeedUpdate = on }

// UpdateArea 对应 ags_updateArea。显式使用窗口纹理的剧本按可见区局部更新。
func (a *AGS) UpdateArea(x, y, w, h int) {
	if a.window == nil || a.FadeOuted || !a.NeedUpdate {
		return
	}
	a.refreshWindow(Rect{X: x, Y: y, W: w, H: h})
}

// UpdateFull 对应 ags_updateFull。
func (a *AGS) UpdateFull() {
	if a.window == nil || a.FadeOuted || !a.NeedUpdate {
		return
	}
	a.refreshWindow(a.ViewArea)
}

func (a *AGS) refreshWindow(rect Rect) {
	if r, ok := Intersect(rect, a.ViewArea); ok {
		// 逐字输出可能以比字格小的条带刷新。更新字形记录时纳入整个相交字格。
		a.copyToWindow(r, r.X-a.ViewArea.X, r.Y-a.ViewArea.Y, false)
	}
}

// BlitToWindow 对应 gfx_updateArea，目标是窗口坐标，源是世界画布坐标。
// 常规同步在无需独立纹理时直接从 DIB 取帧，先以当前视口初始化再处理显式拷贝。
func (a *AGS) BlitToWindow(src Rect, dx, dy int) {
	view := a.ViewArea
	if a.DIB == nil || view.Empty() || int64(view.W)*int64(view.H) > 16*1024*1024 {
		return
	}
	if a.window == nil {
		a.window = NewSurface(view.W, view.H, 24)
		a.refreshWindow(view)
	}
	a.copyToWindow(src, dx, dy, true)
}

func (a *AGS) copyToWindow(src Rect, dx, dy int, whole bool) {
	dib, window := a.DIB, a.window
	if !ClipCopyRect(Rect{W: dib.Width, H: dib.Height}, Rect{W: window.Width, H: window.Height},
		&src.X, &src.Y, &dx, &dy, &src.W, &src.H) {
		return
	}
	for row := 0; row < src.H; row++ {
		si := (src.Y+row)*dib.Width + src.X
		di := (dy+row)*window.Width + dx
		if dib.Depth == 24 {
			copy(window.Pix[di:di+src.W], dib.Pix[si:si+src.W])
			continue
		}
		for x := 0; x < src.W; x++ {
			r, g, b := RGB(dib.Pix[si+x], dib.Depth, &a.Pal)
			window.Pix[di+x] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		}
	}
	window.copyText(dx, dy, dib, src, whole)
}

// ClipCopyRect 对应 ags_clipCopyRect：把源/目标矩形同时裁到各自窗口内。
func ClipCopyRect(sw, dw Rect, sx, sy, dx, dy, w, h *int) bool {
	sr, ok := Intersect(Rect{X: *sx, Y: *sy, W: *w, H: *h}, sw)
	if !ok {
		return false
	}
	dxShift := *dx + (sr.X - *sx)
	dyShift := *dy + (sr.Y - *sy)
	dr, ok := Intersect(Rect{X: dxShift, Y: dyShift, W: sr.W, H: sr.H}, dw)
	if !ok {
		return false
	}
	sr.X += dr.X - dxShift
	sr.Y += dr.Y - dyShift
	*sx, *sy, *w, *h = sr.X, sr.Y, dr.W, dr.H
	*dx, *dy = dr.X, dr.Y
	return true
}

// FillRectangle 对应 gfx_fillRectangle：原始像素值填充。
func (a *AGS) FillRectangle(x, y, w, h int, col uint32) {
	if a.DIB == nil || !a.CheckParam(&x, &y, &w, &h) {
		return
	}
	for row := 0; row < h; row++ {
		base := (y+row)*a.DIB.Width + x
		for i := 0; i < w; i++ {
			a.DIB.Pix[base+i] = col
		}
	}
	// 像素被覆盖，对应的文字 run 也必须消失，否则宿主会继续把旧文字
	// 画在新背景上。
	a.ClearTextRect(Rect{X: x, Y: y, W: w, H: h})
}

// DrawRectangle 对应 gfx_drawRectangle：只画四边。
func (a *AGS) DrawRectangle(x, y, w, h int, col uint32) {
	if a.DIB == nil || !a.CheckParam(&x, &y, &w, &h) {
		return
	}
	if w == 1 || h == 1 {
		a.FillRectangle(x, y, w, h, col)
		return
	}
	for i := 0; i < w; i++ {
		a.DIB.SetPixel(x+i, y, col)
		a.DIB.SetPixel(x+i, y+h-1, col)
	}
	for i := 1; i < h-1; i++ {
		a.DIB.SetPixel(x, y+i, col)
		a.DIB.SetPixel(x+w-1, y+i, col)
	}
}

// DrawLine 对应 gfx_drawLine（Bresenham）。
func (a *AGS) DrawLine(x0, y0, x1, y1 int, col uint32) {
	if a.DIB == nil {
		return
	}
	dx, dy := absInt(x1-x0), -absInt(y1-y0)
	sx, sy := -1, -1
	if x0 < x1 {
		sx = 1
	}
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		a.DIB.SetPixel(x0, y0, col)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

// CopyArea 对应 gfx_copyArea：同表面区间拷贝，支持重叠。
func (a *AGS) CopyArea(sx, sy, w, h, dx, dy int) {
	if a.DIB == nil {
		return
	}
	bounds := Rect{W: a.DIB.Width, H: a.DIB.Height}
	if !ClipCopyRect(bounds, bounds, &sx, &sy, &dx, &dy, &w, &h) {
		return
	}
	s := a.DIB
	s.CopyText(dx, dy, s, Rect{X: sx, Y: sy, W: w, H: h})
	if dy < sy {
		for row := 0; row < h; row++ {
			copy(s.Pix[(dy+row)*s.Width+dx:(dy+row)*s.Width+dx+w],
				s.Pix[(sy+row)*s.Width+sx:(sy+row)*s.Width+sx+w])
		}
	} else {
		for row := h - 1; row >= 0; row-- {
			copy(s.Pix[(dy+row)*s.Width+dx:(dy+row)*s.Width+dx+w],
				s.Pix[(sy+row)*s.Width+sx:(sy+row)*s.Width+sx+w])
		}
	}
}

// Region 对应上游 ags_saveRegion 返回的不透明块。
type Region struct {
	W, H int
	Pix  []uint32
	text []surfaceGlyph
}

// SaveRegion 对应 gfx_saveRegion：保存矩形内像素。
func (a *AGS) SaveRegion(x, y, w, h int) *Region {
	if a.DIB == nil || !a.CheckParam(&x, &y, &w, &h) {
		return nil
	}
	r := &Region{W: w, H: h, Pix: make([]uint32, w*h),
		text: a.DIB.textIn(Rect{X: x, Y: y, W: w, H: h}, -x, -y, true)}
	for row := 0; row < h; row++ {
		copy(r.Pix[row*w:(row+1)*w], a.DIB.Pix[(y+row)*a.DIB.Width+x:(y+row)*a.DIB.Width+x+w])
	}
	return r
}

// PutRegion 对应 gfx_putRegion：把保存的像素贴回。
func (a *AGS) PutRegion(r *Region, x, y int) {
	if a.DIB == nil || r == nil || !a.CheckParamXY(&x, &y) {
		return
	}
	a.putRegionClipped(r, x, y)
}

// GetPixel 对应 gfx_getPixel。
func (a *AGS) GetPixel(x, y int) uint32 {
	if a.DIB == nil || !a.CheckParamXY(&x, &y) {
		return 0
	}
	return a.DIB.Pixel(x, y)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ToRGBA 把可见区域传给宿主。DIB 的 alpha 平面供脚本混合使用，
// 上游的窗口纹理从 DIB 只取颜色，并将视口原点映射到窗口左上角。
func (a *AGS) ToRGBA(dst []byte) { a.writeView(dst, 0, 2) }

// ToBGRA 写出 Go FFI 播放路径要求的 BGRA8888，避免在宿主再次遍历像素。
func (a *AGS) ToBGRA(dst []byte) { a.writeView(dst, 2, 0) }

func (a *AGS) writeView(dst []byte, red, blue int) {
	view := a.ViewArea
	if a.DIB == nil || view.Empty() || len(dst)/4/view.W < view.H {
		return
	}
	dst = dst[:view.W*view.H*4]
	canvas := *a.DIB
	if a.window != nil {
		canvas = *a.window
		view.X, view.Y = 0, 0
	}
	canvas.Alpha = nil
	if view == (Rect{W: canvas.Width, H: canvas.Height}) {
		canvas.writePixels(dst, &a.Pal, red, blue)
	} else {
		visible, ok := Intersect(view, Rect{W: canvas.Width, H: canvas.Height})
		if !ok || visible != view {
			clear(dst)
			for i := 3; i < len(dst); i += 4 {
				dst[i] = 255
			}
		}
		if ok {
			row := Surface{Width: visible.W, Height: 1, Depth: canvas.Depth}
			for y := visible.Y; y < visible.Y+visible.H; y++ {
				src := y*canvas.Width + visible.X
				out := ((y-view.Y)*view.W + visible.X - view.X) * 4
				row.Pix = canvas.Pix[src : src+visible.W]
				row.writePixels(dst[out:out+visible.W*4], &a.Pal, red, blue)
			}
		}
	}
	if a.FadeMask >= 255 {
		return
	}
	base := 0
	if a.FadeBaseColor {
		base = 255
	}
	mask := int(a.FadeMask)
	for i := 0; i+3 < len(dst); i += 4 {
		for k := 0; k < 3; k++ {
			v := int(dst[i+k])
			dst[i+k] = byte(base + (v-base)*mask/255)
		}
	}
}

// pow2 用于缩放等需要整数幂的场合。
func pow2(v int) int { return int(math.Pow(2, float64(v))) }
