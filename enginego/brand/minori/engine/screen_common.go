package engine

import (
	"math"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/gfx"
)

// 鉴赏子页共用的配色。文字交给宿主字体，底板和格子仍由引擎软件合成。
const (
	screenTextColor   uint32 = 0xFFFFFFFF
	screenDimColor    uint32 = 0xFFB0B0B0
	screenAccentColor uint32 = 0xFFFFD24A
)

// screenW/screenH 返回逻辑画布尺寸。
func (r *Runtime) screenW() float32 { return float32(r.Width) }
func (r *Runtime) screenH() float32 { return float32(r.Height) }

// ensureScreenSurface 保证画布与逻辑尺寸一致。
//
// 鉴赏子页由宿主直接驱动，不一定先经过 compose()，所以这里自己补齐，
// 避免 drawImage/drawSolid 解引用 nil surface。
func (r *Runtime) ensureScreenSurface() bool {
	if r.Width <= 0 || r.Height <= 0 {
		return false
	}
	if r.surface == nil || r.surface.W != r.Width || r.surface.H != r.Height {
		r.surface = gfx.NewSurface(r.Width, r.Height)
		r.shown = nil
	}
	return true
}

// beginScreenFrame 清屏并重置文字收集器，返回是否可以继续绘制。
func (r *Runtime) beginScreenFrame() bool {
	if !r.ensureScreenSurface() {
		return false
	}
	r.surface.Fill([4]uint8{0, 0, 0, 255})
	r.collector.Reset()
	return true
}

// finishScreenFrame 把 collector 同步给 TextRuns()，与 compose() 的收尾一致。
func (r *Runtime) finishScreenFrame() {
	r.textRuns = append(r.textRuns[:0], r.collector.Runs()...)
}

// screenDrawBase 整屏贴底图；没有底图时铺深色底板并返回 false。
func (r *Runtime) screenDrawBase(name string) bool {
	if name != "" && r.image(name) != nil {
		r.drawImage(name, [4]float32{0, 0, r.screenW(), r.screenH()}, 1, gfx.BlendNormal)
		return true
	}
	r.surface.Fill([4]uint8{18, 18, 24, 255})
	return false
}

// screenGfxRect 把 gallery 的 [x0,y0,x1,y1] 转成 gfx 裁剪矩形。
func screenGfxRect(rect gallery.Rect) gfx.Rect {
	return gfx.Rect{
		X: int(math.Round(float64(rect[0]))), Y: int(math.Round(float64(rect[1]))),
		W: int(math.Round(float64(rect[2] - rect[0]))), H: int(math.Round(float64(rect[3] - rect[1]))),
	}
}

// screenRectF 把 gallery 矩形转成 drawImage/drawSolid 的 [x,y,w,h]。
func screenRectF(rect gallery.Rect) [4]float32 {
	return [4]float32{rect[0], rect[1], rect[2] - rect[0], rect[3] - rect[1]}
}

// screenFillRect 不透明填充一个 gallery 矩形。
func (r *Runtime) screenFillRect(rect gallery.Rect, color [4]uint8) {
	r.surface.FillRect(screenGfxRect(rect), color)
}

// screenShadeRect 半透明压暗；未解锁格子、选中行都用它。
func (r *Runtime) screenShadeRect(rect gallery.Rect, color [4]uint8) {
	r.drawSolid(screenRectF(rect), color)
}

// insetRect 四边内缩；缩没了返回空矩形。
func insetRect(rect gallery.Rect, pad float32) gallery.Rect {
	out := gallery.Rect{rect[0] + pad, rect[1] + pad, rect[2] - pad, rect[3] - pad}
	if out[2] <= out[0] || out[3] <= out[1] {
		return gallery.Rect{}
	}
	return out
}

// screenAddText 追加一条基线坐标的文字 run。
func (r *Runtime) screenAddText(value string, x, y, size float32, color uint32) {
	r.collector.AddCore(coreTextRun(value, x, y, size, color))
}

// screenAddCenteredText 在矩形里水平居中，并按行高把基线放到垂直中间。
func (r *Runtime) screenAddCenteredText(value string, rect gallery.Rect, size float32, color uint32) {
	metrics := r.textMetrics()
	width := float32(0)
	for _, ch := range value {
		width += metrics.Advance(ch, size)
	}
	x := rect[0] + ((rect[2]-rect[0])-width)*0.5
	y := rect[1] + (rect[3]-rect[1])*0.5 + size*0.35
	r.screenAddText(value, x, y, size, color)
}

// screenDrawThumb 在格子里按原图比例贴缩略图；素材缺失时返回 false。
func (r *Runtime) screenDrawThumb(name string, rect gallery.Rect) bool {
	img := r.image(name)
	if img == nil || img.W <= 0 || img.H <= 0 {
		return false
	}
	rw, rh := rect[2]-rect[0], rect[3]-rect[1]
	if rw <= 0 || rh <= 0 {
		return false
	}
	scale := math.Min(float64(rw)/float64(img.W), float64(rh)/float64(img.H))
	w, h := float32(float64(img.W)*scale), float32(float64(img.H)*scale)
	x := rect[0] + (rw-w)*0.5
	y := rect[1] + (rh-h)*0.5
	r.drawImage(name, [4]float32{x, y, w, h}, 1, gfx.BlendNormal)
	return true
}

// screenRestorePrev 回到进入子页前的界面；没有 Prev 时回鉴赏主页。
func (r *Runtime) screenRestorePrev() {
	if prev := r.Phase.Prev; prev != nil {
		r.Phase = *prev
	} else {
		r.Phase = Phase{Kind: PhaseMemories, TitleSelection: 0, TitleHover: -1}
	}
	r.setStepFromVM()
}

// screenStopAllAudio 在进入鉴赏子页时停掉游戏 BGM，与原版 memories_activate 一致。
func (r *Runtime) screenStopAllAudio() {
	if r.Host == nil || r.Host.Audio == nil {
		return
	}
	r.Host.Audio.StopAll()
	r.flushPendingAudio()
}
