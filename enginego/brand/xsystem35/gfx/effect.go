// 对应上游 effect.c / effect.h：转场与特效。
//
// 与上游的结构差异：
//   - 上游用 SDL 纹理和硬件渲染器；本移植是纯软件光栅化：EffectTexture 变成
//     一块 ARGB 画布（effectCanvas），render target 变成临时画布，
//     几何绘制用三角形填充实现。最终每帧写回 AGS.DIB。
//   - ags_runEffect 是阻塞循环；这里拆成可恢复的 RunEffect，返回 Wait，
//     由 engine 每帧用 Step(nowMS) 推进，不阻塞命令执行。
//   - 窗口/纹理/重绘回调（gfx_updateScreen、gfx_setRedrawHandler 等）由
//     “直接把帧写进 DIB”替代。
//
// 与其它文件的边界：ecopy.go 负责 ECopyArea 的编排与旧式逐块动画；
// draw.go 负责 DIB 级绘制原语；本文件只负责特效本身。
package gfx

import (
	"math"

	"kizuna/enginego/core"
)

// ---- effect.h 的枚举 ----

// nact_effect：CE/CD 命令的效果编号。
const (
	NactEffectPanInDown       = 1
	NactEffectPanInUp         = 2
	NactEffectSkipLineUpDown  = 3
	NactEffectSkipLineLrRl    = 4
	NactSpEffectRasterBlend   = 5
	NactEffectWipeIn          = 7
	NactEffectWipeOut         = 8
	NactEffectZoomIn          = 10
	NactEffectBlindDown       = 11
	NactEffectWipeLr          = 12
	NactEffectWipeRl          = 13
	NactEffectWipeDown        = 14
	NactEffectWipeUp          = 15
	NactEffectWipeOutV        = 18
	NactEffectWipeInV         = 19
	NactEffectWipeOutH        = 20
	NactEffectWipeInH         = 21
	NactEffectMosaic          = 24
	NactEffectCircleWipeOut   = 25
	NactEffectCircleWipeIn    = 26
	NactEffectFadein          = 27
	NactEffectWhitein         = 28
	NactEffectFadeout         = 29
	NactEffectWhiteout        = 30
	NactEffectCrossfade       = 31
	NactEffectCrossfadeMosaic = 32
	NactEffectBlindUp         = 33
	NactEffectBlindUpDown     = 34
	NactEffectCrossfadeDown   = 35
	NactEffectCrossfadeUp     = 36
	NactEffectCrossfadeLr     = 37
	NactEffectCrossfadeRl     = 38
	NactEffectBlendUpDown     = 39
	NactEffectBlendLrRl       = 40
	NactEffectCrossfadeLrRl   = 41
	NactEffectCrossfadeUpDown = 42
	NactEffectMagnify         = 43
	NactEffectPentagramInOut  = 44
	NactEffectPentagramOutIn  = 45
	NactEffectHexagramInOut   = 46
	NactEffectHexagramOutIn   = 47
	NactEffectBlindLr         = 48
	NactEffectBlindRl         = 49
	NactEffectWindmill        = 50
	NactEffectWindmill180     = 51
	NactEffectWindmill360     = 52
	NactEffectLinearBlur      = 53
	NactEffectPaletteShift    = 1001
)

// sact_effect：SCAT.DrawEffect / Gpx.EffectCopy 的效果编号。
const (
	SactEffectCrossfade           = 1
	SactEffectFadeout             = 2
	SactEffectFadein              = 3
	SactEffectWhiteout            = 4
	SactEffectWhitein             = 5
	SactEffectCrossfadeMosaic     = 6
	SactEffectBlindDown           = 7
	SactEffectBlindLr             = 8
	SactEffectBlindDownLr         = 9
	SactEffectZoomBlendBlur       = 10
	SactEffectLinearBlur          = 11
	SactEffectCrossfadeDown       = 12
	SactEffectCrossfadeUp         = 13
	SactEffectPentagramInOut      = 14
	SactEffectPentagramOutIn      = 15
	SactEffectHexagramInOut       = 16
	SactEffectHexagramOutIn       = 17
	SactEffectAmapCrossfade       = 18
	SactEffectLinearBlurVert      = 19
	SactEffectRotateOut           = 20
	SactEffectRotateIn            = 21
	SactEffectRotateOutCw         = 22
	SactEffectRotateInCw          = 23
	SactEffectBlockDissolve       = 24
	SactEffectPolygonRotateY      = 25
	SactEffectPolygonRotateYCw    = 26
	SactEffectOscillate           = 27
	SactEffectPolygonRotateX      = 28
	SactEffectPolygonRotateXCw    = 29
	SactEffectRotateZoomBlendBlur = 30
	SactEffectZigzagCrossfade     = 31
	SactEffectTvSwitchOff         = 32
	SactEffectTvSwitchOn          = 33
	SactEffectPolygonExplosion    = 34
	SactEffectNoiseCrossfade      = 35
	SactEffectTurnPage            = 36
	SactEffectSepiaNoiseCrossfade = 37
	SactEffectCrumpledPaperPull   = 38
	SactEffectHorizontalZigzag    = 39
)

// EffectType 对应 effect.h 的 enum effect_type（内部编号，顺序与上游一致）。
type EffectType int

const (
	EffectInvalid EffectType = iota
	EffectCrossfade
	EffectFadeout
	EffectFadeoutFromNew
	EffectFadein
	EffectWhiteout
	EffectWhiteoutFromNew
	EffectWhitein
	EffectDitheringFadeout
	EffectDitheringFadein
	EffectDitheringWhiteout
	EffectDitheringWhitein
	EffectPanInDown
	EffectPanInUp
	EffectSkipLineUpDown
	EffectSkipLineLrRl
	EffectWipeIn
	EffectWipeOut
	EffectWipeLr
	EffectWipeRl
	EffectWipeDown
	EffectWipeUp
	EffectWipeOutV
	EffectWipeInV
	EffectWipeOutH
	EffectWipeInH
	EffectCircleWipeOut
	EffectCircleWipeIn
	EffectBlindDown
	EffectBlindUp
	EffectBlindLr
	EffectBlindRl
	EffectBlindUpDown
	EffectBlindDownLr
	EffectBlendUpDown
	EffectBlendLrRl
	EffectCrossfadeDown
	EffectCrossfadeUp
	EffectCrossfadeLr
	EffectCrossfadeRl
	EffectCrossfadeLrRl
	EffectCrossfadeUpDown
	EffectCrossfadeMosaic
	EffectMosaic
	EffectZoomBlendBlur
	EffectLinearBlur
	EffectLinearBlurVert
	EffectPentagramInOut
	EffectPentagramOutIn
	EffectHexagramInOut
	EffectHexagramOutIn
	EffectWindmill
	EffectWindmill180
	EffectWindmill360
	EffectZoomIn
	EffectRotateOut
	EffectRotateIn
	EffectRotateOutCw
	EffectRotateInCw
	EffectPolygonRotateY
	EffectPolygonRotateYCw
	EffectPolygonRotateX
	EffectPolygonRotateXCw
	EffectZigzagCrossfade
	EffectMagnify
	EffectRasterBlend
	EffectSactamask
)

// FromNactEffect 对应 from_nact_effect。
func FromNactEffect(effect int) EffectType {
	switch effect {
	case NactEffectPanInDown:
		return EffectPanInDown
	case NactEffectPanInUp:
		return EffectPanInUp
	case NactEffectSkipLineUpDown:
		return EffectSkipLineUpDown
	case NactEffectSkipLineLrRl:
		return EffectSkipLineLrRl
	case NactEffectWipeIn:
		return EffectWipeIn
	case NactEffectWipeOut:
		return EffectWipeOut
	case NactEffectZoomIn:
		return EffectZoomIn
	case NactEffectBlindDown:
		return EffectBlindDown
	case NactEffectWipeLr:
		return EffectWipeLr
	case NactEffectWipeRl:
		return EffectWipeRl
	case NactEffectWipeDown:
		return EffectWipeDown
	case NactEffectWipeUp:
		return EffectWipeUp
	case NactEffectWipeOutV:
		return EffectWipeOutV
	case NactEffectWipeInV:
		return EffectWipeInV
	case NactEffectWipeOutH:
		return EffectWipeOutH
	case NactEffectWipeInH:
		return EffectWipeInH
	case NactEffectMosaic:
		return EffectMosaic
	case NactEffectCircleWipeOut:
		return EffectCircleWipeOut
	case NactEffectCircleWipeIn:
		return EffectCircleWipeIn
	case NactEffectFadein:
		return EffectFadein
	case NactEffectWhitein:
		return EffectWhitein
	case NactEffectFadeout:
		// 注意：命令里的淡出用 tx_new 作为底色（EFFECT_FADEOUT_FROM_NEW）。
		return EffectFadeoutFromNew
	case NactEffectWhiteout:
		return EffectWhiteoutFromNew
	case NactEffectCrossfade:
		return EffectCrossfade
	case NactEffectCrossfadeMosaic:
		return EffectCrossfadeMosaic
	case NactEffectBlindUp:
		return EffectBlindUp
	case NactEffectBlindUpDown:
		return EffectBlindUpDown
	case NactEffectCrossfadeDown:
		return EffectCrossfadeDown
	case NactEffectCrossfadeUp:
		return EffectCrossfadeUp
	case NactEffectCrossfadeLr:
		return EffectCrossfadeLr
	case NactEffectCrossfadeRl:
		return EffectCrossfadeRl
	case NactEffectBlendUpDown:
		return EffectBlendUpDown
	case NactEffectBlendLrRl:
		return EffectBlendLrRl
	case NactEffectCrossfadeLrRl:
		return EffectCrossfadeLrRl
	case NactEffectCrossfadeUpDown:
		return EffectCrossfadeUpDown
	case NactEffectMagnify:
		return EffectMagnify
	case NactEffectPentagramInOut:
		return EffectPentagramInOut
	case NactEffectPentagramOutIn:
		return EffectPentagramOutIn
	case NactEffectHexagramInOut:
		return EffectHexagramInOut
	case NactEffectHexagramOutIn:
		return EffectHexagramOutIn
	case NactEffectBlindLr:
		return EffectBlindLr
	case NactEffectBlindRl:
		return EffectBlindRl
	case NactEffectWindmill:
		return EffectWindmill
	case NactEffectWindmill180:
		return EffectWindmill180
	case NactEffectWindmill360:
		return EffectWindmill360
	case NactEffectLinearBlur:
		return EffectLinearBlur
	default:
		return EffectInvalid
	}
}

// FromNactSpriteEffect 对应 from_nact_sprite_effect。
func FromNactSpriteEffect(effect int) EffectType {
	switch effect {
	case NactEffectPanInDown:
		return EffectPanInDown
	case NactEffectPanInUp:
		return EffectPanInUp
	case NactEffectSkipLineUpDown:
		return EffectSkipLineUpDown
	case NactEffectSkipLineLrRl:
		return EffectSkipLineLrRl
	case NactSpEffectRasterBlend:
		return EffectRasterBlend
	default:
		return EffectInvalid
	}
}

// FromSactEffect 对应 from_sact_effect。
func FromSactEffect(effect int) EffectType {
	switch effect {
	case SactEffectCrossfade:
		return EffectCrossfade
	case SactEffectFadeout:
		return EffectFadeout
	case SactEffectFadein:
		return EffectFadein
	case SactEffectWhiteout:
		return EffectWhiteout
	case SactEffectWhitein:
		return EffectWhitein
	case SactEffectCrossfadeMosaic:
		return EffectCrossfadeMosaic
	case SactEffectBlindDown:
		return EffectBlindDown
	case SactEffectBlindLr:
		return EffectBlindLr
	case SactEffectBlindDownLr:
		return EffectBlindDownLr
	case SactEffectZoomBlendBlur:
		return EffectZoomBlendBlur
	case SactEffectLinearBlur:
		return EffectLinearBlur
	case SactEffectCrossfadeDown:
		return EffectCrossfadeDown
	case SactEffectCrossfadeUp:
		return EffectCrossfadeUp
	case SactEffectPentagramInOut:
		return EffectPentagramInOut
	case SactEffectPentagramOutIn:
		return EffectPentagramOutIn
	case SactEffectHexagramInOut:
		return EffectHexagramInOut
	case SactEffectHexagramOutIn:
		return EffectHexagramOutIn
	case SactEffectLinearBlurVert:
		return EffectLinearBlurVert
	case SactEffectRotateOut:
		return EffectRotateOut
	case SactEffectRotateIn:
		return EffectRotateIn
	case SactEffectRotateOutCw:
		return EffectRotateOutCw
	case SactEffectRotateInCw:
		return EffectRotateInCw
	case SactEffectPolygonRotateY:
		return EffectPolygonRotateY
	case SactEffectPolygonRotateYCw:
		return EffectPolygonRotateYCw
	case SactEffectPolygonRotateX:
		return EffectPolygonRotateX
	case SactEffectPolygonRotateXCw:
		return EffectPolygonRotateXCw
	case SactEffectZigzagCrossfade:
		return EffectZigzagCrossfade
	default:
		return EffectInvalid
	}
}

// ---- 可恢复的动画驱动 ----

// Wait 是一个已经开始、由宿主时钟推进的可恢复动画。
//
// 调用方（engine 包）每帧调用 Step(nowMS)：
//   - 返回 true：动画未结束，保持 core.StepWait；
//   - 返回 false：动画已结束（或被打断），可以继续执行后续命令。
//
// Cancel(key) 模拟玩家按键打断（仅 cancelable 的动画有效），CancelKey()
// 返回打断的键码（0 表示正常结束）。nowMS 是单调递增的毫秒时钟。
type Wait interface {
	Step(nowMS int) bool
	Cancel(key int)
	Done() bool
	CancelKey() int
}

// finishedWait 表示一个立即完成的等待（用于没有动画的旧式效果）。
type finishedWait struct{ cancelKey int }

func (w finishedWait) Step(int) bool  { return false }
func (w finishedWait) Cancel(int)     {}
func (w finishedWait) Done() bool     { return true }
func (w finishedWait) CancelKey() int { return w.cancelKey }

// effectWait 对应上游 ags_runEffect 的循环：
//
//	for (t = 0; t < duration; t = now - start) { step(t/duration); wait(16ms); }
//	step(1.0);
//
// 这里不在创建时记录起点（RunEffect 拿不到时钟），而是在第一次 Step 时
// 确定起点；RunEffect 创建时先画 0 帧，与上游第一轮循环先画后等一致。
type effectWait struct {
	duration   int
	cancelable bool
	step       func(any, float32)
	arg        any

	started   bool
	start     int
	done      bool
	cancelKey int
}

func (w *effectWait) Step(nowMS int) bool {
	if w.done {
		return false
	}
	if !w.started {
		w.started = true
		w.start = nowMS
		return true
	}
	t := nowMS - w.start
	if t < 0 {
		t = 0
	}
	if t >= w.duration {
		w.finish()
		return false
	}
	w.step(w.arg, float32(t)/float32(w.duration))
	return true
}

func (w *effectWait) finish() {
	if w.done {
		return
	}
	w.done = true
	w.step(w.arg, 1.0)
}

func (w *effectWait) Cancel(key int) {
	if w.done || !w.cancelable || key == 0 {
		return
	}
	w.cancelKey = key
	w.finish()
}

func (w *effectWait) Done() bool     { return w.done }
func (w *effectWait) CancelKey() int { return w.cancelKey }

// RunEffect 对应 ags_runEffect，但可恢复、不阻塞。
//
// step(arg, progress) 在每一帧被调用，progress ∈ [0,1]；动画结束时保证
// 恰好再调用一次 step(arg, 1.0)。durationMS <= 0 时直接画最终帧。
func (a *AGS) RunEffect(durationMS int, cancelable bool, step func(any, float32), arg any) Wait {
	if step == nil {
		step = func(any, float32) {}
	}
	w := &effectWait{duration: durationMS, cancelable: cancelable, step: step, arg: arg}
	if durationMS <= 0 {
		w.done = true
		step(arg, 1.0)
		return w
	}
	step(arg, 0)
	return w
}

// ---- 淡入淡出 ----

// fadeMaskWait 用输出掩码实现上游的调色板淡入淡出。
//
// 上游 ags_fadeIn/Out 通过改系统调色板让画面变亮/变暗，DIB 不变。若把淡出
// 直接画进 DIB，之后的淡入就再也拿不回原画面（很多作品正是“淡出→换景→
// 淡入”）。这里改成只在 ToRGBA 输出时按掩码插值，像素与调色板完全不动。
type fadeMaskWait struct {
	a          *AGS
	from, to   int
	durationMS int
	startMS    int
	started    bool
	done       bool
	cancelable bool
	cancelKey  int
}

func (w *fadeMaskWait) Step(nowMS int) bool {
	if w.done {
		return false
	}
	if !w.started {
		w.started = true
		w.startMS = nowMS
		w.a.FadeMask = uint8(w.from)
		return true
	}
	t := nowMS - w.startMS
	if t < 0 {
		t = 0
	}
	if t >= w.durationMS {
		w.a.FadeMask = uint8(w.to)
		w.done = true
		return false
	}
	w.a.FadeMask = uint8(w.from + (w.to-w.from)*t/w.durationMS)
	return true
}

func (w *fadeMaskWait) Cancel(key int) {
	if w.done || !w.cancelable || key == 0 {
		return
	}
	w.cancelKey = key
	w.a.FadeMask = uint8(w.to)
	w.done = true
}

func (w *fadeMaskWait) Done() bool     { return w.done }
func (w *fadeMaskWait) CancelKey() int { return w.cancelKey }

// startFade 建立一次掩码淡变。in=true 表示淡入（掩码升到 255）。
func (a *AGS) startFade(rate int, cancelable, in, white bool) Wait {
	duration := rate * 16 * 1000 / 60
	if duration < 0 {
		duration = 0
	}
	a.FadeBaseColor = white
	a.FadeOuted = !in
	from := int(a.FadeMask)
	to := 255
	if !in {
		to = 0
	}
	if duration == 0 {
		a.FadeMask = uint8(to)
		return finishedWait{}
	}
	return &fadeMaskWait{a: a, from: from, to: to, durationMS: duration, cancelable: cancelable}
}

// FadeIn 对应 ags_fadeIn。
func (a *AGS) FadeIn(rate int, flag bool) Wait {
	if !a.NeedUpdate {
		return finishedWait{}
	}
	return a.startFade(rate, flag, true, false)
}

// FadeOut 对应 ags_fadeOut。
func (a *AGS) FadeOut(rate int, flag bool) Wait {
	if !a.NeedUpdate {
		a.FadeOuted = true
		a.FadeMask = 0
		return finishedWait{}
	}
	return a.startFade(rate, flag, false, false)
}

// WhiteIn 对应 ags_whiteIn。
func (a *AGS) WhiteIn(rate int, flag bool) Wait {
	if !a.NeedUpdate {
		return finishedWait{}
	}
	return a.startFade(rate, flag, true, true)
}

// WhiteOut 对应 ags_whiteOut。
func (a *AGS) WhiteOut(rate int, flag bool) Wait {
	if !a.NeedUpdate {
		a.FadeOuted = true
		a.FadeMask = 0
		a.FadeBaseColor = true
		return finishedWait{}
	}
	return a.startFade(rate, flag, false, true)
}

// fillViewArea 用指定 RGB 填满 view area。
//
// 保留给需要“真的改像素”的特效；淡入淡出已经改用 FadeMask，不再调用它。
func (a *AGS) fillViewArea(r, g, b uint8) {
	if a.DIB == nil {
		return
	}
	var v uint32
	switch a.DIB.Depth {
	case 8:
		v = a.nearestPaletteIndex(r, g, b)
	case 16:
		v = uint32(pack565(r, g, b))
	default:
		v = packRGB(24, r, g, b)
	}
	rct := a.ViewArea
	a.FillRectangle(rct.X, rct.Y, rct.W, rct.H, v)
}

// ---- 软件画布 ----

// effectCanvas 是一块 ARGB8888 画布（0xAARRGGBB），对应上游渲染目标/纹理。
type effectCanvas struct {
	W, H int
	Pix  []uint32
}

func newEffectCanvas(w, h int) *effectCanvas {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &effectCanvas{W: w, H: h, Pix: make([]uint32, w*h)}
}

// blendMode 对应 SDL 纹理混合模式。
type blendMode int

const (
	blendNone blendMode = iota
	blendBlend
	blendAdd
)

// effectTexture 对应上游 EffectTexture：一块画布 + 混合状态。
type effectTexture struct {
	canvas *effectCanvas
	// alpha 对应 SDL_SetTextureAlphaMod。
	alpha uint8
	// blend 对应 SDL_SetTextureBlendMode。
	blend blendMode
}

func textureOf(c *effectCanvas) *effectTexture {
	return &effectTexture{canvas: c, alpha: 255}
}

// ---- 算术/三角辅助 ----

const pi32 = float32(math.Pi)

func sin32(v float32) float32  { return float32(math.Sin(float64(v))) }
func cos32(v float32) float32  { return float32(math.Cos(float64(v))) }
func sqrt32(v float32) float32 { return float32(math.Sqrt(float64(v))) }

// blendARGB 把 src 按模式叠到 dst 上。
// alphaMod 对应纹理的 alpha mod：先乘到源 alpha 上。
func blendARGB(src, dst uint32, mode blendMode, alphaMod uint8) uint32 {
	if mode == blendNone {
		return src
	}
	sa := int(uint8(src>>24)) * int(alphaMod) / 255
	sr := int(uint8(src >> 16))
	sg := int(uint8(src >> 8))
	sb := int(uint8(src))
	switch mode {
	case blendAdd:
		// 加法混合：dst + src*alpha，通道饱和到 255。
		dr := min(255, int(uint8(dst>>16))+sr*sa/255)
		dg := min(255, int(uint8(dst>>8))+sg*sa/255)
		db := min(255, int(uint8(dst))+sb*sa/255)
		return uint32(uint8(dst>>24))<<24 | uint32(dr)<<16 | uint32(dg)<<8 | uint32(db)
	default: // blendBlend
		if sa == 0 {
			return dst
		}
		if sa == 255 {
			return src
		}
		da := int(uint8(dst >> 24))
		outA := sa + da*(255-sa)/255
		if outA == 0 {
			return 0
		}
		dr := int(uint8(dst >> 16))
		dg := int(uint8(dst >> 8))
		db := int(uint8(dst))
		ch := func(sc, dc int) uint32 {
			v := (sc*sa + dc*da*(255-sa)/255) / outA
			if v > 255 {
				v = 255
			}
			return uint32(v)
		}
		return uint32(outA)<<24 | ch(sr, dr)<<16 | ch(sg, dg)<<8 | ch(sb, db)
	}
}

// fillCanvasRect 对应 SDL_RenderFillRect：用当前颜色填充矩形。
func fillCanvasRect(target *effectCanvas, r Rect, color uint32, mode blendMode, alphaMod uint8) {
	if target == nil {
		return
	}
	rr, ok := Intersect(r, Rect{W: target.W, H: target.H})
	if !ok {
		return
	}
	for y := rr.Y; y < rr.Y+rr.H; y++ {
		base := y * target.W
		for x := rr.X; x < rr.X+rr.W; x++ {
			target.Pix[base+x] = blendARGB(color, target.Pix[base+x], mode, alphaMod)
		}
	}
}

// renderCanvasTo 对应 render_effect_texture：把 src 的 sr 区域缩放绘制到
// target 的 dr 区域。sr/dr 为 nil 表示整块；最近邻采样（SDL 在 Android 上
// 默认线性缩放，这里为了保证像素级可预测性改用最近邻并在此说明）。
func renderCanvasTo(target *effectCanvas, src *effectCanvas, sr, dr *Rect, mode blendMode, alphaMod uint8) {
	if target == nil || src == nil || src.W <= 0 || src.H <= 0 {
		return
	}
	s := Rect{0, 0, src.W, src.H}
	if sr != nil {
		s = *sr
	}
	d := Rect{0, 0, src.W, src.H}
	if dr != nil {
		d = *dr
	}
	if s.W <= 0 || s.H <= 0 || d.W <= 0 || d.H <= 0 {
		return
	}
	// 源裁剪到纹理内：目标按同一比例收缩并平移。
	sc, ok := Intersect(s, Rect{W: src.W, H: src.H})
	if !ok {
		return
	}
	if sc.W != s.W || sc.H != s.H {
		nw := sc.W * d.W / s.W
		nh := sc.H * d.H / s.H
		d.X += (sc.X - s.X) * d.W / s.W
		d.Y += (sc.Y - s.Y) * d.H / s.H
		d.W, d.H = nw, nh
	}
	// 目标裁剪到画布内：源按同一比例回推。
	dc, ok := Intersect(d, Rect{W: target.W, H: target.H})
	if !ok {
		return
	}
	if dc.W != d.W || dc.H != d.H {
		nw := dc.W * sc.W / d.W
		nh := dc.H * sc.H / d.H
		sc.X += (dc.X - d.X) * sc.W / d.W
		sc.Y += (dc.Y - d.Y) * sc.H / d.H
		sc.W, sc.H = nw, nh
	}
	if sc.W <= 0 || sc.H <= 0 || dc.W <= 0 || dc.H <= 0 {
		return
	}
	for y := 0; y < dc.H; y++ {
		sy := sc.Y + y*sc.H/dc.H
		for x := 0; x < dc.W; x++ {
			sx := sc.X + x*sc.W/dc.W
			p := src.Pix[sy*src.W+sx]
			i := (dc.Y+y)*target.W + dc.X + x
			target.Pix[i] = blendARGB(p, target.Pix[i], mode, alphaMod)
		}
	}
}

// renderTextureTo 是 renderCanvasTo 的纹理版本（应用纹理的 alpha mod 与混合模式）。
func renderTextureTo(target *effectCanvas, t *effectTexture, sr, dr *Rect) {
	if t == nil {
		return
	}
	renderCanvasTo(target, t.canvas, sr, dr, t.blend, t.alpha)
}

// edgeFn 是三角形光栅化的边函数。
func edgeFn(ax, ay, bx, by, px, py float32) float32 {
	return (bx-ax)*(py-ay) - (by-ay)*(px-ax)
}

// fillTriangle 把三角形涂成 color（对应 SDL_RenderGeometry 的纯色三角形）。
// 用边函数判断像素中心是否在三角形内；共享边可能被画两次，颜色相同无影响。
func fillTriangle(c *effectCanvas, x0, y0, x1, y1, x2, y2 float32, color uint32) {
	if c == nil {
		return
	}
	minX := int(math.Floor(float64(min(x0, x1, x2))))
	maxX := int(math.Ceil(float64(max(x0, x1, x2))))
	minY := int(math.Floor(float64(min(y0, y1, y2))))
	maxY := int(math.Ceil(float64(max(y0, y1, y2))))
	if maxX < 0 || maxY < 0 || minX >= c.W || minY >= c.H {
		return
	}
	if minX < 0 {
		minX = 0
	}
	if minY < 0 {
		minY = 0
	}
	if maxX >= c.W {
		maxX = c.W - 1
	}
	if maxY >= c.H {
		maxY = c.H - 1
	}
	area := edgeFn(x0, y0, x1, y1, x2, y2)
	if area == 0 {
		return
	}
	for y := minY; y <= maxY; y++ {
		py := float32(y) + 0.5
		base := y * c.W
		for x := minX; x <= maxX; x++ {
			px := float32(x) + 0.5
			w0 := edgeFn(x1, y1, x2, y2, px, py)
			w1 := edgeFn(x2, y2, x0, y0, px, py)
			w2 := edgeFn(x0, y0, x1, y1, px, py)
			inside := (w0 >= 0 && w1 >= 0 && w2 >= 0) || (w0 <= 0 && w1 <= 0 && w2 <= 0)
			if inside {
				c.Pix[base+x] = color
			}
		}
	}
}

func transposeRect(r *Rect) {
	r.X, r.Y = r.Y, r.X
	r.W, r.H = r.H, r.W
}

func flipRectH(r *Rect, w int) { r.X = w - r.X - r.W }
func flipRectV(r *Rect, h int) { r.Y = h - r.Y - r.H }

// ---- 效果基类 ----

// Effect 是一个正在播放的转场。Draw 画给定进度的一帧，Finish 收尾。
type Effect interface {
	Draw(progress float32)
	Finish()
}

type effectBase struct {
	a     *AGS
	dst   Rect
	frame *effectCanvas
	txOld *effectTexture
	txNew *effectTexture
}

// present 把当前效果帧交给窗口。使用独立纹理时，效果仍能直接更新窗口区域。
func (b *effectBase) present() {
	b.a.canvasToDIB(b.frame, b.dst.X, b.dst.Y)
	if b.a.window != nil {
		b.a.refreshWindow(b.dst)
	}
}

func (b *effectBase) release() {
	b.frame = nil
	b.txOld = nil
	b.txNew = nil
}

// effectImpl 对应上游 struct effect 的 draw/finish 函数指针。
type effectImpl struct {
	base     *effectBase
	drawFn   func(progress float32)
	finishFn func()
	finished bool
}

func (e *effectImpl) Draw(progress float32) {
	if e.finished || e.base == nil || e.base.frame == nil {
		return
	}
	if e.drawFn != nil {
		e.drawFn(progress)
	}
	e.base.present()
}

func (e *effectImpl) Finish() {
	if e.finished {
		return
	}
	e.finished = true
	if e.finishFn != nil {
		e.finishFn()
	}
	e.base.release()
}

// ---- DIB <-> ARGB 画布 ----

// dibToCanvas 把 DIB 的矩形转成 ARGB 画布（对应 gfx_createSurfaceView +
// 纹理上传）。越界像素留透明黑（上游越界是未定义行为，这里给安全值）。
func (a *AGS) dibToCanvas(s *Surface, x, y, w, h int, withAlpha bool) *effectCanvas {
	c := newEffectCanvas(w, h)
	if s == nil || w <= 0 || h <= 0 {
		return c
	}
	for row := 0; row < h; row++ {
		py := y + row
		if py < 0 || py >= s.Height {
			continue
		}
		for col := 0; col < w; col++ {
			px := x + col
			if px < 0 || px >= s.Width {
				continue
			}
			i := py*s.Width + px
			r, g, b := RGB(s.Pix[i], s.Depth, &a.Pal)
			alpha := uint32(255)
			if withAlpha && s.Alpha != nil {
				alpha = uint32(s.Alpha[i])
			}
			c.Pix[row*w+col] = alpha<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		}
	}
	return c
}

// canvasToDIB 把 ARGB 画布写回 DIB 的 (dx,dy)。8bpp 需要重新量化到调色板
// （上游特效画在窗口上，DIB 不变；本移植只能把可见结果写回 DIB）。
func (a *AGS) canvasToDIB(c *effectCanvas, dx, dy int) {
	s := a.DIB
	if s == nil || c == nil {
		return
	}
	for y := 0; y < c.H; y++ {
		py := dy + y
		if py < 0 || py >= s.Height {
			continue
		}
		for x := 0; x < c.W; x++ {
			px := dx + x
			if px < 0 || px >= s.Width {
				continue
			}
			p := c.Pix[y*c.W+x]
			r := uint8(p >> 16)
			g := uint8(p >> 8)
			b := uint8(p)
			i := py*s.Width + px
			switch s.Depth {
			case 8:
				s.Pix[i] = a.nearestPaletteIndex(r, g, b)
			case 16:
				s.Pix[i] = uint32(pack565(r, g, b))
			default:
				s.Pix[i] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			}
		}
	}
}

// newEffectTexture 从表面区域生成不透明 ARGB 纹理（上游纹理不含 alpha 平面）。
func (a *AGS) newEffectTexture(s *Surface, x, y, w, h int) *effectTexture {
	return &effectTexture{canvas: a.dibToCanvas(s, x, y, w, h, false), alpha: 255}
}

// newColorKeyTexture 对应 gfx_dib_to_surface_colorkey：色键像素保持透明。
func (a *AGS) newColorKeyTexture(x, y, w, h, col int) *effectTexture {
	c := newEffectCanvas(w, h)
	s := a.DIB
	key := a.spriteColorKey(uint32(col))
	if s != nil {
		for row := 0; row < h; row++ {
			py := y + row
			if py < 0 || py >= s.Height {
				continue
			}
			for col2 := 0; col2 < w; col2++ {
				px := x + col2
				if px < 0 || px >= s.Width {
					continue
				}
				v := s.Pix[py*s.Width+px]
				if v == key {
					continue
				}
				r, g, b := RGB(v, s.Depth, &a.Pal)
				c.Pix[row*w+col2] = 0xff000000 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			}
		}
	}
	return &effectTexture{canvas: c, alpha: 255, blend: blendBlend}
}

// ---- 各类效果的构造 ----

// newCrossfadeEffect 对应 crossfade_*。
func newCrossfadeEffect(base *effectBase) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)
		base.txNew.alpha = uint8(p * 255)
		base.txNew.blend = blendBlend
		renderTextureTo(base.frame, base.txNew, nil, nil)
		base.txNew.alpha = 255
		base.txNew.blend = blendNone
	}
	return e
}

// crossfadeAnimationDrawSub 对应 crossfade_animation_draw_sub。
//
// rect 是 frame 坐标系里的目标区域；txX/txY 是纹理坐标偏移。
func crossfadeAnimationDrawSub(base *effectBase, rect Rect, tx *effectTexture, txX, txY int, progress float32, bandWidth int, lr, flip bool) {
	maxStep := rect.H + bandWidth
	if lr {
		maxStep = rect.W + bandWidth
	}
	bandTop := int(float32(maxStep)*progress) - bandWidth
	if bandTop > 0 {
		sr := Rect{0, 0, rect.W, rect.H}
		if lr {
			sr.W = bandTop
		} else {
			sr.H = bandTop
		}
		if flip {
			if lr {
				flipRectH(&sr, rect.W)
			} else {
				flipRectV(&sr, rect.H)
			}
		}
		dr := sr
		sr.X += txX
		sr.Y += txY
		dr.X += rect.X - base.dst.X
		dr.Y += rect.Y - base.dst.Y
		renderTextureTo(base.frame, tx, &sr, &dr)
	}

	tx.blend = blendBlend
	for i := 0; i < bandWidth; i++ {
		var sr Rect
		if lr {
			x := bandTop + i
			if x < 0 || x >= rect.W {
				continue
			}
			sr = Rect{x, 0, 1, rect.H}
			if flip {
				flipRectH(&sr, rect.W)
			}
		} else {
			y := bandTop + i
			if y < 0 || y >= rect.H {
				continue
			}
			sr = Rect{0, y, rect.W, 1}
			if flip {
				flipRectV(&sr, rect.H)
			}
		}
		dr := sr
		sr.X += txX
		sr.Y += txY
		dr.X += rect.X - base.dst.X
		dr.Y += rect.Y - base.dst.Y
		// 256/bandWidth 是整数除法（上游如此），所以最淡的一条仍有 1/255。
		tx.alpha = uint8(255 - (i+1)*(256/bandWidth))
		renderTextureTo(base.frame, tx, &sr, &dr)
	}
	tx.alpha = 255
	tx.blend = blendNone
}

// newCrossfadeAnimationEffect 对应 crossfade_animation_*。
func newCrossfadeAnimationEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)
		switch typ {
		case EffectCrossfadeDown:
			crossfadeAnimationDrawSub(base, base.dst, base.txNew, 0, 0, p, 254, false, false)
		case EffectCrossfadeUp:
			crossfadeAnimationDrawSub(base, base.dst, base.txNew, 0, 0, p, 254, false, true)
		case EffectCrossfadeLr:
			crossfadeAnimationDrawSub(base, base.dst, base.txNew, 0, 0, p, 254, true, false)
		case EffectCrossfadeRl:
			crossfadeAnimationDrawSub(base, base.dst, base.txNew, 0, 0, p, 254, true, true)
		case EffectCrossfadeUpDown:
			dr := base.dst
			th := dr.H / 2
			dr.H = th
			crossfadeAnimationDrawSub(base, dr, base.txNew, 0, 0, p, 127, false, true)
			dr.Y += th
			dr.H = base.dst.H - th
			crossfadeAnimationDrawSub(base, dr, base.txNew, 0, th, p, 127, false, false)
		case EffectCrossfadeLrRl:
			dr := base.dst
			lw := dr.W / 2
			dr.W = lw
			crossfadeAnimationDrawSub(base, dr, base.txNew, 0, 0, p, 127, true, true)
			dr.X += lw
			dr.W = base.dst.W - lw
			crossfadeAnimationDrawSub(base, dr, base.txNew, lw, 0, p, 127, true, false)
		}
	}
	return e
}

// mosaicEffect 对应 struct mosaic_effect。
type mosaicEffect struct {
	*effectImpl
	tmpOld, tmpNew, txMosaic *effectCanvas
}

// mosaicStep 对应 mosaic()：先缩小画到 tmp，再放大画到 dst。
func mosaicStep(src *effectTexture, tmp, dst *effectCanvas, w, h int, scale float32) {
	cx, cy := w/2, h/2
	fr := Rect{
		X: int(float32(cx) - float32(cx)/scale),
		Y: int(float32(cy) - float32(cy)/scale),
		W: int(float32(w) / scale),
		H: int(float32(h) / scale),
	}
	renderTextureTo(tmp, src, nil, &fr)
	dstr := Rect{
		X: int(float32(w) * (1 - scale) / 2),
		Y: int(float32(h) * (1 - scale) / 2),
		W: int(float32(w) * scale),
		H: int(float32(h) * scale),
	}
	renderCanvasTo(dst, tmp, nil, &dstr, blendNone, 255)
}

// newMosaicEffect 对应 mosaic_*（EFFECT_MOSAIC / EFFECT_CROSSFADE_MOSAIC）。
func newMosaicEffect(base *effectBase, typ EffectType) Effect {
	w, h := base.dst.W, base.dst.H
	m := &mosaicEffect{effectImpl: &effectImpl{base: base}}
	m.tmpOld = newEffectCanvas(w, h)
	m.tmpNew = newEffectCanvas(w, h)
	m.txMosaic = newEffectCanvas(w, h)
	m.drawFn = func(p float32) {
		if typ == EffectMosaic {
			const maxScale = 80
			// int scale = (1-progress)*(max_scale-1)+1; 再转成 float。
			scale := float32(int((1-p)*float32(maxScale-1) + 1))
			mosaicStep(base.txNew, m.tmpNew, m.txMosaic, w, h, scale)
			renderCanvasTo(base.frame, m.txMosaic, nil, nil, blendNone, 255)
		} else { // EFFECT_CROSSFADE_MOSAIC
			const maxScale = 96
			pp := p
			if pp >= 0.5 {
				pp = 1 - pp
			}
			scale := pp*2*float32(maxScale-1) + 1
			mosaicStep(base.txOld, m.tmpOld, m.txMosaic, w, h, scale)
			renderCanvasTo(base.frame, m.txMosaic, nil, nil, blendNone, 255)
			mosaicStep(base.txNew, m.tmpNew, m.txMosaic, w, h, scale)
			renderCanvasTo(base.frame, m.txMosaic, nil, nil, blendBlend, uint8(p*255))
		}
	}
	return m
}

// newBrightnessEffect 对应 brightness_*：整块叠一层黑/白，alpha 随进度变化。
func newBrightnessEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		var tex *effectTexture
		color := uint32(0)
		alpha := 0
		switch typ {
		case EffectFadeout:
			tex, color, alpha = base.txOld, 0, int(p*255)
		case EffectFadeoutFromNew:
			tex, color, alpha = base.txNew, 0, int(p*255)
		case EffectFadein:
			tex, color, alpha = base.txNew, 0, int((1-p)*255)
		case EffectWhiteout:
			tex, color, alpha = base.txOld, 255, int(p*255)
		case EffectWhiteoutFromNew:
			tex, color, alpha = base.txNew, 255, int(p*255)
		case EffectWhitein:
			tex, color, alpha = base.txNew, 255, int((1-p)*255)
		}
		renderTextureTo(base.frame, tex, nil, nil)
		g := color
		fillCanvasRect(base.frame, Rect{0, 0, base.dst.W, base.dst.H},
			uint32(alpha)<<24|g<<16|g<<8|g, blendBlend, 255)
	}
	return e
}

// newDitherEffect 对应 dithering_fade_*：4x4 Bayer 点阵逐级盖住画面。
func newDitherEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	dx := [16]int{0, 2, 2, 0, 1, 3, 3, 1, 1, 3, 3, 1, 0, 2, 2, 0}
	dy := [16]int{0, 2, 0, 2, 1, 3, 1, 3, 0, 2, 0, 2, 1, 3, 1, 3}

	val := uint32(0)
	if typ == EffectDitheringWhiteout || typ == EffectDitheringWhitein {
		val = 255
	}
	// FADEIN/WHITEIN：上游销毁 old，把 new 当底色。
	if typ == EffectDitheringFadein || typ == EffectDitheringWhitein {
		base.txOld = base.txNew
	}
	base.txNew = &effectTexture{canvas: newDitherPattern(base.dst.W, base.dst.H, val), alpha: 255, blend: blendBlend}

	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)
		pp := p
		if typ == EffectDitheringFadein || typ == EffectDitheringWhitein {
			pp = 1 - pp
		}
		level := int(math.Round(float64(pp) * 16))
		for i := 0; i < level; i++ {
			dr := Rect{dx[i], dy[i], base.dst.W, base.dst.H}
			renderTextureTo(base.frame, base.txNew, nil, &dr)
		}
	}
	e.finishFn = func() {
		// 上游在 finish 里把整块涂黑/涂白（此时 16 级点阵其实已经盖满）。
		if typ == EffectDitheringFadeout {
			fillCanvasRect(base.frame, Rect{0, 0, base.dst.W, base.dst.H}, 0xff000000, blendNone, 255)
			base.present()
		} else if typ == EffectDitheringWhiteout {
			fillCanvasRect(base.frame, Rect{0, 0, base.dst.W, base.dst.H}, 0xffffffff, blendNone, 255)
			base.present()
		}
	}
	return e
}

// newDitherPattern 对应 create_dither_pattern_texture：每隔 4 像素一个不透明点。
func newDitherPattern(w, h int, val uint32) *effectCanvas {
	c := newEffectCanvas(w, h)
	col := uint32(255)<<24 | val<<16 | val<<8 | val
	for y := 0; y < h; y += 4 {
		for x := 0; x < w; x += 4 {
			c.Pix[y*w+x] = col
		}
	}
	return c
}

// newPanInEffect 对应 pan_in_*。
func newPanInEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)
		hh := int(float32(base.dst.H) * p)
		sr := Rect{0, 0, base.dst.W, hh}
		dr := Rect{0, 0, base.dst.W, hh}
		if typ == EffectPanInDown {
			sr.Y = base.dst.H - hh
		} else {
			dr.Y = base.dst.H - hh
		}
		renderTextureTo(base.frame, base.txNew, &sr, &dr)
	}
	return e
}

// newSkipLineEffect 对应 skip_line_*：隔行从两端向中间补线。
func newSkipLineEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)
		if typ == EffectSkipLineUpDown {
			hh := int(float32(base.dst.H) * p)
			sr := Rect{0, 0, base.dst.W, 1}
			dr := Rect{0, 0, base.dst.W, 1}
			bottom := (base.dst.H - 1) | 1
			for y := 0; y < hh; y += 2 {
				sr.Y = y
				dr.Y = y
				renderTextureTo(base.frame, base.txNew, &sr, &dr)
				if y == 0 && base.dst.H&1 != 0 {
					continue
				}
				sr.Y = bottom - y
				dr.Y = bottom - y
				renderTextureTo(base.frame, base.txNew, &sr, &dr)
			}
		} else {
			ww := int(float32(base.dst.W) * p)
			sr := Rect{0, 0, 1, base.dst.H}
			dr := Rect{0, 0, 1, base.dst.H}
			right := (base.dst.W - 1) | 1
			for x := 0; x < ww; x += 2 {
				sr.X = x
				dr.X = x
				renderTextureTo(base.frame, base.txNew, &sr, &dr)
				if x == 0 && base.dst.W&1 != 0 {
					continue
				}
				sr.X = right - x
				dr.X = right - x
				renderTextureTo(base.frame, base.txNew, &sr, &dr)
			}
		}
	}
	return e
}

// newWipeEffect 对应 wipe_*。
func newWipeEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		bg, fg := base.txOld, base.txNew
		switch typ {
		case EffectWipeRl, EffectWipeUp, EffectWipeIn, EffectWipeInV, EffectWipeInH:
			bg, fg = base.txNew, base.txOld
			p = 1 - p
		}
		renderTextureTo(base.frame, bg, nil, nil)

		sr := Rect{0, 0, base.dst.W, base.dst.H}
		dr := Rect{0, 0, base.dst.W, base.dst.H}
		switch typ {
		case EffectWipeLr, EffectWipeRl:
			sr.W = int(float32(sr.W) * p)
			dr.W = sr.W
		case EffectWipeDown, EffectWipeUp:
			sr.H = int(float32(sr.H) * p)
			dr.H = sr.H
		case EffectWipeOut, EffectWipeIn, EffectWipeOutV, EffectWipeInV:
			sr.W = int(float32(sr.W) * p)
			sr.X = (dr.W - sr.W) / 2
			dr.W = sr.W
			dr.X += sr.X
			if typ == EffectWipeOut || typ == EffectWipeIn {
				// 上游是 fallthrough：WIPE_OUT/IN 还要再按高度收一次。
				sr.H = int(float32(sr.H) * p)
				sr.Y = (dr.H - sr.H) / 2
				dr.H = sr.H
				dr.Y += sr.Y
			}
		case EffectWipeOutH, EffectWipeInH:
			sr.H = int(float32(sr.H) * p)
			sr.Y = (dr.H - sr.H) / 2
			dr.H = sr.H
			dr.Y += sr.Y
		}
		renderTextureTo(base.frame, fg, &sr, &dr)
	}
	return e
}

// newCircleWipeEffect 对应 circle_wipe_*。
func newCircleWipeEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		bg, fg := base.txOld, base.txNew
		if typ == EffectCircleWipeIn {
			bg, fg = base.txNew, base.txOld
			p = 1 - p
		}
		renderTextureTo(base.frame, bg, nil, nil)

		hw := base.dst.W / 2
		hh := base.dst.H / 2
		r := int(sqrt32(float32(hw*hw+hh*hh)) * p)
		for y := -r; y < r; y++ {
			if y < -hh || y >= hh {
				continue
			}
			for x := max(-r, -hw); x < 0; x++ {
				if y*y+x*x <= r*r {
					sr := Rect{hw + x, hh + y, -2 * x, 1}
					dr := sr
					renderTextureTo(base.frame, fg, &sr, &dr)
					break
				}
			}
		}
	}
	return e
}

// blindVDraw 对应 blind_vdraw。
func blindVDraw(e *effectImpl, progress float32, rect Rect, txNew *effectTexture, offsetY int, flip bool) {
	const n = 16
	nrBands := rect.H/n + n - 1
	step := int(float32(nrBands) * progress)

	top := (step - (n - 1)) * n
	if top > 0 {
		// 上游这里比较的是 rect->w（宽度）而不是高度，保留这个 bug。
		if top > rect.W {
			top = rect.W
		}
		sr := Rect{0, 0, rect.W, top}
		if flip {
			flipRectV(&sr, rect.H)
		}
		dr := sr
		dr.X += rect.X - e.base.dst.X
		dr.Y += rect.Y - e.base.dst.Y
		sr.Y += offsetY
		renderTextureTo(e.base.frame, txNew, &sr, &dr)
	}
	for i := 1; i < n; i++ {
		y := (step - i) * n
		if y < 0 || y >= rect.H {
			continue
		}
		sr := Rect{0, y, rect.W, i}
		if flip {
			flipRectV(&sr, rect.H)
		}
		dr := sr
		dr.X += rect.X - e.base.dst.X
		dr.Y += rect.Y - e.base.dst.Y
		sr.Y += offsetY
		renderTextureTo(e.base.frame, txNew, &sr, &dr)
	}
}

// newBlindEffect 对应 blind_*。
func newBlindEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	const n = 16
	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)

		if typ == EffectBlindDown || typ == EffectBlindUp || typ == EffectBlindDownLr {
			blindVDraw(e, p, base.dst, base.txNew, 0, typ == EffectBlindUp)
		}
		if typ == EffectBlindUpDown {
			topRect := base.dst
			topRect.H = topRect.H / (n * 2) * n
			blindVDraw(e, p, topRect, base.txNew, 0, false)

			bottomRect := base.dst
			bottomRect.Y += topRect.H
			bottomRect.H -= topRect.H
			blindVDraw(e, p, bottomRect, base.txNew, topRect.H, true)
		}
		if typ == EffectBlindLr || typ == EffectBlindRl || typ == EffectBlindDownLr {
			nrBands := base.dst.W/n + n - 1
			step := int(float32(nrBands) * p)

			lhs := (step - (n - 1)) * n
			if lhs > 0 {
				if lhs > base.dst.W {
					lhs = base.dst.W
				}
				sr := Rect{0, 0, lhs, base.dst.H}
				if typ == EffectBlindRl {
					flipRectH(&sr, base.dst.W)
				}
				dr := sr
				// 上游是 move_rect(&dr, rect->x, rect->y)；frame 的原点就是 rect，
				// 所以这里不需要平移。
				renderTextureTo(base.frame, base.txNew, &sr, &dr)
			}
			for i := 1; i < n; i++ {
				x := (step - i) * n
				if x < 0 || x >= base.dst.W {
					continue
				}
				sr := Rect{x, 0, i, base.dst.H}
				if typ == EffectBlindRl {
					flipRectH(&sr, base.dst.W)
				}
				dr := sr
				renderTextureTo(base.frame, base.txNew, &sr, &dr)
			}
		}
	}
	return e
}

// newBlendEffect 对应 blend_animation_*。
func newBlendEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	lr := typ == EffectBlendLrRl
	e.drawFn = func(p float32) {
		bg, fg := base.txOld, base.txNew
		if p >= 0.5 {
			bg, fg = base.txNew, base.txOld
			p = 1 - p
		}
		renderTextureTo(base.frame, bg, nil, nil)
		k := int(float32(base.dst.W) * p)
		if !lr {
			k = int(float32(base.dst.H) * p)
		}
		fg.blend = blendBlend
		fg.alpha = 127
		sr := Rect{0, 0, base.dst.W, base.dst.H}
		dr := Rect{0, 0, base.dst.W, base.dst.H}
		if lr {
			sr.W, dr.W = k, k
		} else {
			sr.H, dr.H = k, k
		}
		renderTextureTo(base.frame, fg, &sr, &dr)
		if lr {
			sr.X = base.dst.W - k
			dr.X += sr.X
		} else {
			sr.Y = base.dst.H - k
			dr.Y += sr.Y
		}
		renderTextureTo(base.frame, fg, &sr, &dr)
		fg.alpha = 255
		fg.blend = blendNone
	}
	return e
}

// zoomBlurEffect 对应 struct zoom_blend_blur_effect。
type zoomBlurEffect struct {
	*effectImpl
	ring  [6]*effectCanvas
	index int
}

// newZoomBlurEffect 对应 zoom_blend_blur_*。
func newZoomBlurEffect(base *effectBase) Effect {
	z := &zoomBlurEffect{effectImpl: &effectImpl{base: base}}
	w, h := base.dst.W, base.dst.H
	z.drawFn = func(p float32) {
		// update：把这一帧的缩放图存进环形缓冲。
		if z.ring[z.index] == nil {
			z.ring[z.index] = newEffectCanvas(w, h)
		}
		scale := p
		if p < 0.5 {
			scale = 1 - p*2
		} else {
			scale = (p - 0.5) * 2
		}
		scale = scale*0.9 + 0.1
		ww := int(float32(w) * scale)
		hh := int(float32(h) * scale)
		r := Rect{(w - ww) / 2, (h - hh) / 2, ww, hh}
		renderTextureTo(z.ring[z.index], base.txNew, &r, nil)
		z.index = (z.index + 1) % len(z.ring)

		// draw：黑底上叠加 6 层旧帧。
		fillCanvasRect(base.frame, Rect{0, 0, w, h}, 0xff000000, blendNone, 255)
		for i := 0; i < len(z.ring); i++ {
			if z.ring[i] == nil {
				renderTextureTo(base.frame, base.txNew, nil, nil)
			} else {
				renderCanvasTo(base.frame, z.ring[i], nil, nil, blendAdd, 255/uint8(len(z.ring)))
			}
		}
	}
	return z
}

// linearBlurEffect 对应 struct linear_blur_effect。
type linearBlurEffect struct {
	*effectImpl
	blurredOld [10]*effectTexture
	blurredNew [10]*effectTexture
}

// blurTexture 对应 linear_blur_effect 的 blur()。
func blurTexture(w, h int, vertical bool, src *effectTexture, stride int) *effectTexture {
	dst := newEffectCanvas(w, h)
	// SDL_RenderClear 用当前绘制色；这里固定黑色不透明。
	fillCanvasRect(dst, Rect{0, 0, w, h}, 0xff000000, blendNone, 255)

	src.blend = blendAdd
	src.alpha = 127
	dr := Rect{0, 0, w, h}
	if vertical {
		dr.Y = -stride / 2
	} else {
		dr.X = -stride / 2
	}
	renderTextureTo(dst, src, nil, &dr)
	if vertical {
		dr.Y = max(1, stride/2)
	} else {
		dr.X = max(1, stride/2)
	}
	renderTextureTo(dst, src, nil, &dr)

	// 边缘像素外推，模拟纹理 clamp。
	sr := Rect{0, 0, 1, h}
	if vertical {
		sr = Rect{0, 0, w, 1}
	}
	if vertical {
		dr.H = max(1, stride/2)
		dr.Y = 0
	} else {
		dr.W = max(1, stride/2)
		dr.X = 0
	}
	renderTextureTo(dst, src, &sr, &dr)
	if stride > 1 {
		if vertical {
			sr.Y = h - 1
			dr.Y = h - stride/2
		} else {
			sr.X = w - 1
			dr.X = w - stride/2
		}
		renderTextureTo(dst, src, &sr, &dr)
	}

	src.alpha = 255
	src.blend = blendNone
	return textureOf(dst)
}

// newLinearBlurEffect 对应 linear_blur_*。
func newLinearBlurEffect(base *effectBase, typ EffectType) Effect {
	l := &linearBlurEffect{effectImpl: &effectImpl{base: base}}
	w, h := base.dst.W, base.dst.H
	vertical := typ == EffectLinearBlurVert
	l.drawFn = func(p float32) {
		const steps = 10
		step := int(p * steps * 2)
		if step == steps*2 {
			renderTextureTo(base.frame, base.txNew, nil, nil)
			return
		}
		for i := 0; i <= step && i < steps; i++ {
			if l.blurredOld[i] != nil {
				continue
			}
			srcOld := base.txOld
			if i > 0 {
				srcOld = l.blurredOld[i-1]
			}
			srcNew := base.txNew
			if i > 0 {
				srcNew = l.blurredNew[i-1]
			}
			l.blurredOld[i] = blurTexture(w, h, vertical, srcOld, 1<<i)
			l.blurredNew[i] = blurTexture(w, h, vertical, srcNew, 1<<i)
		}
		i := step
		if step >= steps {
			i = steps*2 - 1 - step
		}
		renderTextureTo(base.frame, l.blurredOld[i], nil, nil)
		l.blurredNew[i].blend = blendBlend
		l.blurredNew[i].alpha = uint8(255 * p)
		renderTextureTo(base.frame, l.blurredNew[i], nil, nil)
		l.blurredNew[i].blend = blendNone
		l.blurredNew[i].alpha = 255
	}
	return l
}

// polygonMaskEffect 对应 struct polygon_mask_effect。
type polygonMaskEffect struct {
	*effectImpl
	tmp *effectCanvas
}

// drawPentagram 对应 draw_pentagram。
func drawPentagram(c *effectCanvas, centerX, centerY int, radius, rotate float32) {
	p := [10][2]float32{
		{1.5, 0}, {0.4635, 0.3368}, {0.4635, 1.4266}, {-0.1771, 0.5449}, {-1.2135, 0.8817},
		{-0.5729, 0}, {-1.2135, -0.8817}, {-0.1771, -0.5449}, {0.4635, -1.4266}, {0.4635, -0.3368},
	}
	var v [10][2]float32
	sinR, cosR := sin32(rotate), cos32(rotate)
	for i := range p {
		v[i][0] = radius*(p[i][0]*cosR-p[i][1]*sinR) + float32(centerX)
		v[i][1] = radius*(p[i][0]*sinR+p[i][1]*cosR) + float32(centerY)
	}
	indices := [15]int{0, 3, 7, 2, 5, 9, 4, 7, 1, 6, 9, 3, 8, 1, 5}
	for i := 0; i+2 < len(indices); i += 3 {
		a0, a1, a2 := indices[i], indices[i+1], indices[i+2]
		fillTriangle(c, v[a0][0], v[a0][1], v[a1][0], v[a1][1], v[a2][0], v[a2][1], 0)
	}
}

// drawHexagram 对应 draw_hexagram。
func drawHexagram(c *effectCanvas, centerX, centerY int, radius, rotate float32) {
	p := [6][2]float32{
		{0, -1}, {-0.866, 0.5}, {0.866, 0.5},
		{-0.866, -0.5}, {0, 1}, {0.866, -0.5},
	}
	var v [6][2]float32
	sinR, cosR := sin32(rotate), cos32(rotate)
	for i := range p {
		v[i][0] = radius*(p[i][0]*cosR-p[i][1]*sinR) + float32(centerX)
		v[i][1] = radius*(p[i][0]*sinR+p[i][1]*cosR) + float32(centerY)
	}
	// 上游 indices=NULL：SDL 按连续三个顶点画三角形。
	for i := 0; i+2 < 6; i += 3 {
		fillTriangle(c, v[i][0], v[i][1], v[i+1][0], v[i+1][1], v[i+2][0], v[i+2][1], 0)
	}
}

// drawWindmill90 对应 draw_windmill_90。
func drawWindmill90(c *effectCanvas, w, h int, theta float32) {
	cx, cy := float32(w)/2, float32(h)/2
	r := max(cx, cy) * sqrt32(2)
	rSin, rCos := r*sin32(theta), r*cos32(theta)
	v := [13][2]float32{
		{cx, cy},
		{cx, cy - r}, {cx + r, cy - r}, {cx + rSin, cy - rCos},
		{cx + r, cy}, {cx + r, cy + r}, {cx + rCos, cy + rSin},
		{cx, cy + r}, {cx - r, cy + r}, {cx - rSin, cy + rCos},
		{cx - r, cy}, {cx - r, cy - r}, {cx - rCos, cy - rSin},
	}
	var indices []int
	if theta <= pi32/4 {
		indices = []int{0, 1, 3, 0, 4, 6, 0, 7, 9, 0, 10, 12}
	} else {
		indices = []int{
			0, 1, 2, 0, 2, 3,
			0, 4, 5, 0, 5, 6,
			0, 7, 8, 0, 8, 9,
			0, 10, 11, 0, 11, 12,
		}
	}
	for i := 0; i+2 < len(indices); i += 3 {
		a0, a1, a2 := indices[i], indices[i+1], indices[i+2]
		fillTriangle(c, v[a0][0], v[a0][1], v[a1][0], v[a1][1], v[a2][0], v[a2][1], 0)
	}
}

// drawWindmill180 对应 draw_windmill_180。
func drawWindmill180(c *effectCanvas, w, h int, theta float32) {
	cx, cy := float32(w)/2, float32(h)/2
	r := max(cx, cy) * sqrt32(2)
	rSin, rCos := r*sin32(theta), r*cos32(theta)
	v := [11][2]float32{
		{cx, cy},
		{cx - r, cy - r}, {cx, cy - r}, {cx + r, cy - r}, {cx + r, cy}, {cx - rCos, cy - rSin},
		{cx + r, cy + r}, {cx, cy + r}, {cx - r, cy + r}, {cx - r, cy}, {cx + rCos, cy + rSin},
	}
	// 上游用固定 24 项数组；theta 因浮点误差略大于 π 时可能越界。
	// 这里用 slice 追加，行为不变但不会写坏内存。
	indices := make([]int, 0, 24)
	indices = append(indices, 0, 9)
	for j := 1; theta > pi32/4*float32(j); j++ {
		indices = append(indices, j, 0, j)
	}
	indices = append(indices, 5)
	indices = append(indices, 0, 4)
	for j := 1; theta > pi32/4*float32(j); j++ {
		indices = append(indices, j+5, 0, j+5)
	}
	indices = append(indices, 10)
	for i := 0; i+2 < len(indices); i += 3 {
		a0, a1, a2 := indices[i], indices[i+1], indices[i+2]
		fillTriangle(c, v[a0][0], v[a0][1], v[a1][0], v[a1][1], v[a2][0], v[a2][1], 0)
	}
}

// drawWindmill360 对应 draw_windmill_360。
func drawWindmill360(c *effectCanvas, w, h int, theta float32) {
	cx, cy := float32(w)/2, float32(h)/2
	r := max(cx, cy) * sqrt32(2)
	rSin, rCos := r*sin32(theta), r*cos32(theta)
	v := [10][2]float32{
		{cx, cy},
		{cx - r, cy - r}, {cx, cy - r}, {cx + r, cy - r}, {cx + r, cy},
		{cx + r, cy + r}, {cx, cy + r}, {cx - r, cy + r}, {cx - r, cy}, {cx - rCos, cy - rSin},
	}
	indices := make([]int, 0, 24)
	indices = append(indices, 0, 8)
	for j := 1; theta > pi32/4*float32(j); j++ {
		indices = append(indices, j, 0, j)
	}
	indices = append(indices, 9)
	for i := 0; i+2 < len(indices); i += 3 {
		a0, a1, a2 := indices[i], indices[i+1], indices[i+2]
		fillTriangle(c, v[a0][0], v[a0][1], v[a1][0], v[a1][1], v[a2][0], v[a2][1], 0)
	}
}

// newPolygonMaskEffect 对应 polygon_mask_*。
func newPolygonMaskEffect(base *effectBase, typ EffectType) Effect {
	pm := &polygonMaskEffect{effectImpl: &effectImpl{base: base}}
	pm.tmp = newEffectCanvas(base.dst.W, base.dst.H)
	pm.drawFn = func(p float32) {
		w, h := base.dst.W, base.dst.H
		renderTextureTo(pm.tmp, base.txOld, nil, nil)
		switch typ {
		case EffectPentagramInOut:
			drawPentagram(pm.tmp, w/2, h/2, float32(max(w, h))*p, pi32*p)
		case EffectPentagramOutIn:
			drawPentagram(pm.tmp, w/2, h/2, float32(max(w, h))*(1-p), pi32*p)
		case EffectHexagramInOut:
			drawHexagram(pm.tmp, w/2, h/2, float32(max(w, h))*p, pi32*p)
		case EffectHexagramOutIn:
			drawHexagram(pm.tmp, w/2, h/2, float32(max(w, h))*(1-p), pi32*p)
		case EffectWindmill:
			drawWindmill90(pm.tmp, w, h, pi32/2*p)
		case EffectWindmill180:
			drawWindmill180(pm.tmp, w, h, pi32*p)
		case EffectWindmill360:
			drawWindmill360(pm.tmp, w, h, pi32*2*p)
		}
		renderTextureTo(base.frame, base.txNew, nil, nil)
		renderCanvasTo(base.frame, pm.tmp, nil, nil, blendBlend, 255)
	}
	return pm
}

// renderRotated 对应 SDL_RenderTextureRotated：把 src 整块缩放绘制到 dst，
// 再绕 dst 中心顺时针旋转 angleDeg 度。用逆映射最近邻采样。
func renderRotated(target *effectCanvas, src *effectCanvas, dst Rect, angleDeg float32) {
	if target == nil || src == nil || src.W <= 0 || src.H <= 0 || dst.W <= 0 || dst.H <= 0 {
		return
	}
	theta := angleDeg * pi32 / 180
	cosT, sinT := cos32(theta), sin32(theta)
	cx := float32(dst.X) + float32(dst.W)/2
	cy := float32(dst.Y) + float32(dst.H)/2

	// 旋转后的包围盒。
	hw, hh := float32(dst.W)/2, float32(dst.H)/2
	minX, maxX := float32(math.Inf(1)), float32(math.Inf(-1))
	minY, maxY := minX, maxX
	for _, corner := range [4][2]float32{{-hw, -hh}, {hw, -hh}, {hw, hh}, {-hw, hh}} {
		x := corner[0]*cosT - corner[1]*sinT
		y := corner[0]*sinT + corner[1]*cosT
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	x0 := int(math.Floor(float64(cx + minX)))
	x1 := int(math.Ceil(float64(cx + maxX)))
	y0 := int(math.Floor(float64(cy + minY)))
	y1 := int(math.Ceil(float64(cy + maxY)))
	for py := max(y0, 0); py < min(y1, target.H); py++ {
		for px := max(x0, 0); px < min(x1, target.W); px++ {
			relX := float32(px) + 0.5 - cx
			relY := float32(py) + 0.5 - cy
			// 逆旋转（屏幕坐标 y 向下，正角度是顺时针）。
			ux := relX*cosT + relY*sinT
			uy := -relX*sinT + relY*cosT
			u := (ux + hw) / float32(dst.W)
			v := (uy + hh) / float32(dst.H)
			if u < 0 || u >= 1 || v < 0 || v >= 1 {
				continue
			}
			sx := int(u * float32(src.W))
			sy := int(v * float32(src.H))
			if sx < 0 || sx >= src.W || sy < 0 || sy >= src.H {
				continue
			}
			target.Pix[py*target.W+px] = src.Pix[sy*src.W+sx]
		}
	}
}

// newRotateEffect 对应 rotate_*（含 EFFECT_ZOOM_IN）。
func newRotateEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		var bg, fg *effectTexture
		angle := p * 360
		scale := p
		switch typ {
		case EffectRotateOut:
			scale = 1 - scale
			bg, fg = base.txNew, base.txOld
			angle *= -1
		case EffectRotateIn:
			bg, fg = base.txOld, base.txNew
			angle *= -1
		case EffectRotateOutCw:
			scale = 1 - scale
			bg, fg = base.txNew, base.txOld
		case EffectRotateInCw:
			bg, fg = base.txOld, base.txNew
		case EffectZoomIn:
			bg, fg = base.txOld, base.txNew
			angle = 0
		}
		r := Rect{0, 0, base.dst.W, base.dst.H}
		r.X += int((1 - scale) * float32(r.W) / 2)
		r.Y += int((1 - scale) * float32(r.H) / 2)
		r.W = int(float32(r.W) * scale)
		r.H = int(float32(r.H) * scale)
		renderTextureTo(base.frame, bg, nil, nil)
		if fg != nil {
			renderRotated(base.frame, fg.canvas, r, angle)
		}
	}
	return e
}

// newPolygonRotateEffect 对应 polygon_rotate_*：逐列做透视校正的 1D 拉伸。
func newPolygonRotateEffect(base *effectBase, typ EffectType) Effect {
	e := &effectImpl{base: base}
	e.drawFn = func(p float32) {
		vertical := typ == EffectPolygonRotateY || typ == EffectPolygonRotateYCw
		tex := base.txOld
		angle := p * pi32
		if p >= 0.5 {
			tex = base.txNew
			angle = (p - 1) * pi32
		}
		if typ == EffectPolygonRotateYCw || typ == EffectPolygonRotateXCw {
			angle *= -1
		}

		const distance = float32(2)
		cosA, sinA := cos32(angle), sin32(angle)
		lz := -0.5*sinA + distance
		rz := 0.5*sinA + distance
		lx := -0.5 * cosA / lz
		rx := 0.5 * cosA / rz

		w, h := base.dst.W, base.dst.H
		if !vertical {
			w, h = h, w
		}
		dlx := float32(w) * (lx*distance + 0.5)
		drx := float32(w) * (rx*distance + 0.5)
		if drx <= dlx {
			// 侧面朝向观察者（progress=0.5）：可见面积为零。上游会对 0 宽矩形
			// 做除法，这里直接跳过以避免除零/NaN。
			return
		}
		for x := int(dlx); float32(x) <= drx; x++ {
			if x < 0 || x >= w {
				continue
			}
			t := (float32(x) - dlx) / (drx - dlx)
			recipZ := (1-t)/lz + t/rz
			tx := t * (float32(w) / rz) / recipZ
			sr := Rect{int(tx), 0, 1, h}
			dh := float32(h) * recipZ * distance
			dr := Rect{x, int((float32(h) - dh) / 2), 1, int(dh)}
			if !vertical {
				transposeRect(&sr)
				transposeRect(&dr)
			}
			renderTextureTo(base.frame, tex, &sr, &dr)
		}
	}
	return e
}

// zigzagEffect 对应 struct zigzag_crossfade_effect。
type zigzagEffect struct {
	*effectImpl
	tmp1, tmp2 *effectCanvas
}

// waveWarpH 对应 wave_warp_h：逐行水平位移。
func waveWarpH(src *effectTexture, dst *effectCanvas, w, h int, amplitude, length, phase float32) {
	// 对应 SDL_RenderClear：默认绘制色是不透明黑。
	fillCanvasRect(dst, Rect{0, 0, w, h}, 0xff000000, blendNone, 255)
	for y := 0; y < h; y++ {
		dx := int(sin32(phase+float32(y)*(2*pi32/360*length)) * amplitude)
		renderTextureTo(dst, src, &Rect{0, y, w, 1}, &Rect{dx, y, w, 1})
	}
}

// waveWarpV 对应 wave_warp_v：逐列垂直位移。
func waveWarpV(src *effectCanvas, dst *effectCanvas, w, h int, amplitude, length, phase float32) {
	fillCanvasRect(dst, Rect{0, 0, w, h}, 0xff000000, blendNone, 255)
	for x := 0; x < w; x++ {
		dy := int(sin32(phase+float32(x)*(2*pi32/360*length)) * amplitude)
		renderCanvasTo(dst, src, &Rect{x, 0, 1, h}, &Rect{x, dy, 1, h}, blendNone, 255)
	}
}

// newZigzagEffect 对应 zigzag_crossfade_*。
func newZigzagEffect(base *effectBase) Effect {
	z := &zigzagEffect{effectImpl: &effectImpl{base: base}}
	w, h := base.dst.W, base.dst.H
	z.tmp1 = newEffectCanvas(w, h)
	z.tmp2 = newEffectCanvas(w, h)
	z.drawFn = func(p float32) {
		q := p
		if q >= 0.5 {
			q = 1 - q
		}
		amp := q * 80
		length := q * 20
		phase := p * 10

		waveWarpH(base.txOld, z.tmp1, w, h, amp, length, phase)
		waveWarpV(z.tmp1, z.tmp2, w, h, amp, length, phase)
		renderCanvasTo(base.frame, z.tmp2, nil, nil, blendNone, 255)

		waveWarpH(base.txNew, z.tmp1, w, h, amp, length, phase)
		waveWarpV(z.tmp1, z.tmp2, w, h, amp, length, phase)
		renderCanvasTo(base.frame, z.tmp2, nil, nil, blendBlend, uint8(p*255))
	}
	return z
}

// magnifyEffect 对应 struct magnify_effect。
type magnifyEffect struct {
	*effectImpl
	newRect Rect
}

// newMagnifyEffect 对应 magnify_*。
func newMagnifyEffect(base *effectBase, newRect Rect) Effect {
	m := &magnifyEffect{effectImpl: &effectImpl{base: base}, newRect: newRect}
	m.drawFn = func(p float32) {
		or := base.dst
		nr := m.newRect
		r := Rect{
			X: or.X + int(float32(nr.X-or.X)*p),
			Y: or.Y + int(float32(nr.Y-or.Y)*p),
			W: or.W + int(float32(nr.W-or.W)*p),
			H: or.H + int(float32(nr.H-or.H)*p),
		}
		renderTextureTo(base.frame, base.txOld, &r, nil)
	}
	return m
}

// newRasterBlendEffect 对应 raster_blend_*：每一行按正弦波水平错位叠加。
func newRasterBlendEffect(base *effectBase, sx, sy int) Effect {
	e := &effectImpl{base: base}
	// 上游用 gfx_dib_to_surface_with_alpha：像素颜色 + alpha 平面。
	base.txNew = &effectTexture{
		canvas: base.a.dibToCanvas(base.a.DIB, sx, sy, base.dst.W, base.dst.H, true),
		alpha:  255,
		blend:  blendBlend,
	}
	w, h := base.dst.W, base.dst.H
	e.drawFn = func(p float32) {
		for y := 0; y < h; y++ {
			t := 1 - 4*p + 3*float32(y)/float32(h)
			off := 0
			if t >= 0 {
				off = int(sin32(2*pi32*t) * 50)
			}
			renderTextureTo(base.frame, base.txNew, &Rect{0, y, w, 1}, &Rect{off, y, w, 1})
		}
	}
	return e
}

// newSactamaskEffect 对应 sactamask_*：用 8bpp mask 的灰度控制新画面的
// alpha，再把它叠到旧画面上。
func newSactamaskEffect(base *effectBase, mask *Surface) Effect {
	e := &effectImpl{base: base}
	sfNew := base.a.dibToCanvas(base.a.DIB, 0, 0, base.dst.W, base.dst.H, true)
	w, h := base.dst.W, base.dst.H
	e.drawFn = func(p float32) {
		renderTextureTo(base.frame, base.txOld, nil, nil)
		if mask == nil {
			return
		}
		val := int(255 * p)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				mi := y*mask.Width + x
				if mi >= len(mask.Pix) {
					continue
				}
				mv := int(uint8(mask.Pix[mi]))
				alpha := 255 - (mv-val)*16
				if alpha < 0 {
					alpha = 0
				} else if alpha > 255 {
					alpha = 255
				}
				i := y*base.frame.W + x
				base.frame.Pix[i] = blendARGB(sfNew.Pix[i], base.frame.Pix[i], blendBlend, uint8(alpha))
			}
		}
	}
	return e
}

// ---- 入口 ----

// newEffectBase 对应 effect_init 里创建 tx_old/tx_new 的部分。
func (a *AGS) newEffectBase(rect Rect, old *Surface, ox, oy int, newSurf *Surface, nx, ny int) *effectBase {
	if rect.W < 0 {
		rect.W = 0
	}
	if rect.H < 0 {
		rect.H = 0
	}
	if old == nil {
		old = a.DIB
	}
	if newSurf == nil {
		newSurf = a.DIB
	}
	return &effectBase{
		a:     a,
		dst:   rect,
		frame: newEffectCanvas(rect.W, rect.H),
		txOld: a.newEffectTexture(old, ox, oy, rect.W, rect.H),
		txNew: a.newEffectTexture(newSurf, nx, ny, rect.W, rect.H),
	}
}

// EffectInit 对应 effect_init：按类型构造转场。
func (a *AGS) EffectInit(rect Rect, old *Surface, ox, oy int, newSurf *Surface, nx, ny int, typ EffectType) Effect {
	return newEffectFor(a.newEffectBase(rect, old, ox, oy, newSurf, nx, ny), typ)
}

func newEffectFor(base *effectBase, typ EffectType) Effect {
	switch typ {
	case EffectCrossfade:
		return newCrossfadeEffect(base)
	case EffectCrossfadeDown, EffectCrossfadeUp, EffectCrossfadeLr, EffectCrossfadeRl,
		EffectCrossfadeLrRl, EffectCrossfadeUpDown:
		return newCrossfadeAnimationEffect(base, typ)
	case EffectMosaic, EffectCrossfadeMosaic:
		return newMosaicEffect(base, typ)
	case EffectFadeout, EffectFadeoutFromNew, EffectFadein, EffectWhiteout,
		EffectWhiteoutFromNew, EffectWhitein:
		return newBrightnessEffect(base, typ)
	case EffectDitheringFadeout, EffectDitheringFadein, EffectDitheringWhiteout, EffectDitheringWhitein:
		return newDitherEffect(base, typ)
	case EffectPanInDown, EffectPanInUp:
		return newPanInEffect(base, typ)
	case EffectSkipLineUpDown, EffectSkipLineLrRl:
		return newSkipLineEffect(base, typ)
	case EffectWipeIn, EffectWipeOut, EffectWipeLr, EffectWipeRl, EffectWipeDown, EffectWipeUp,
		EffectWipeOutV, EffectWipeInV, EffectWipeOutH, EffectWipeInH:
		return newWipeEffect(base, typ)
	case EffectCircleWipeOut, EffectCircleWipeIn:
		return newCircleWipeEffect(base, typ)
	case EffectBlindDown, EffectBlindUp, EffectBlindLr, EffectBlindRl, EffectBlindUpDown, EffectBlindDownLr:
		return newBlindEffect(base, typ)
	case EffectBlendUpDown, EffectBlendLrRl:
		return newBlendEffect(base, typ)
	case EffectZoomBlendBlur:
		return newZoomBlurEffect(base)
	case EffectLinearBlur, EffectLinearBlurVert:
		return newLinearBlurEffect(base, typ)
	case EffectPentagramInOut, EffectPentagramOutIn, EffectHexagramInOut, EffectHexagramOutIn,
		EffectWindmill, EffectWindmill180, EffectWindmill360:
		return newPolygonMaskEffect(base, typ)
	case EffectZoomIn, EffectRotateOut, EffectRotateIn, EffectRotateOutCw, EffectRotateInCw:
		return newRotateEffect(base, typ)
	case EffectPolygonRotateY, EffectPolygonRotateYCw, EffectPolygonRotateX, EffectPolygonRotateXCw:
		return newPolygonRotateEffect(base, typ)
	case EffectZigzagCrossfade:
		return newZigzagEffect(base)
	default:
		core.Logf("xsystem35: unknown effect %d; falling back to crossfade", typ)
		return newCrossfadeEffect(base)
	}
}

// SpriteEffectInit 对应 sprite_effect_init：old 是画布上的目标区域，
// new 是带色键的精灵。
func (a *AGS) SpriteEffectInit(rect Rect, dx, dy, sx, sy, col int, typ EffectType) Effect {
	base := &effectBase{
		a:     a,
		dst:   rect,
		frame: newEffectCanvas(rect.W, rect.H),
		txOld: a.newEffectTexture(a.DIB, dx, dy, rect.W, rect.H),
	}
	switch typ {
	case EffectPanInDown, EffectPanInUp:
		base.txNew = a.newColorKeyTexture(sx, sy, rect.W, rect.H, col)
		return newPanInEffect(base, typ)
	case EffectSkipLineUpDown, EffectSkipLineLrRl:
		base.txNew = a.newColorKeyTexture(sx, sy, rect.W, rect.H, col)
		return newSkipLineEffect(base, typ)
	case EffectRasterBlend:
		return newRasterBlendEffect(base, sx, sy)
	default:
		core.Logf("xsystem35: unknown sprite effect %d", typ)
		return nil
	}
}

// MagnifyEffectInit 对应 effect_magnify_init。
func (a *AGS) MagnifyEffectInit(surface *Surface, viewRect, targetRect Rect) Effect {
	if surface == nil {
		surface = a.DIB
	}
	base := &effectBase{
		a:     a,
		dst:   viewRect,
		frame: newEffectCanvas(viewRect.W, viewRect.H),
		txOld: a.newEffectTexture(surface, viewRect.X, viewRect.Y, viewRect.W, viewRect.H),
	}
	return newMagnifyEffect(base, targetRect)
}

// SactamaskEffectInit 对应 effect_sactamask_init。
func (a *AGS) SactamaskEffectInit(mask *Surface) Effect {
	if mask == nil {
		return nil
	}
	rect := Rect{0, 0, mask.Width, mask.Height}
	base := &effectBase{
		a:     a,
		dst:   rect,
		frame: newEffectCanvas(rect.W, rect.H),
		txOld: a.newEffectTexture(a.DIB, 0, 0, rect.W, rect.H),
	}
	return newSactamaskEffect(base, mask)
}
