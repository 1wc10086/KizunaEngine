// 对应上游 ecopy.c：带效果的扩展拷贝（ECopyArea / ESpriteCopyArea）。
//
// 与上游的差异：上游每个动画函数都是“逐帧拷贝 + sys_keywait”的阻塞循环；
// 本移植把它们展开成按毫秒排序的操作序列（timelineWait），由 engine 每帧
// 调用 Step(nowMS) 推进，不阻塞脚本执行。
//
// 时间基准：RunEffect/timelineWait 在第一次 Step 时记录起点，因为
// 创建 Wait 时还没有宿主时钟可用。
package gfx

import (
	"kizuna/enginego/core"
)

// timelineOp 是在某个时间点（相对动画起点，毫秒）执行的一次操作。
type timelineOp struct {
	at  int
	run func()
}

// timelineWait 把上游的阻塞动画循环表示成时间线。
//
// 上游循环的每一轮先累加 cnt += waitcnt，再做这一轮的绘制/更新，然后
// 等到 cnt。这里把每轮的操作挂在 (i+1)*waitcnt 上，保留顺序与总时长。
type timelineWait struct {
	ops     []timelineOp
	next    int
	totalMS int
	// cancelable 对应 ecp_cancel：不可取消时忽略按键。
	cancelable bool
	// final 是循环结束后（或被打断后）无条件执行的收尾拷贝。
	final func()

	started   bool
	start     int
	done      bool
	cancelKey int
}

func (w *timelineWait) Step(nowMS int) bool {
	if w.done {
		return false
	}
	if !w.started {
		w.started = true
		w.start = nowMS
	}
	t := nowMS - w.start
	if t < 0 {
		t = 0
	}
	for w.next < len(w.ops) && w.ops[w.next].at <= t {
		w.ops[w.next].run()
		w.next++
	}
	if t >= w.totalMS {
		w.finish()
		return false
	}
	return true
}

func (w *timelineWait) finish() {
	if w.done {
		return
	}
	w.done = true
	if w.final != nil {
		w.final()
		w.final = nil
	}
}

func (w *timelineWait) Cancel(key int) {
	if w.done || !w.cancelable || key == 0 {
		return
	}
	w.cancelKey = key
	w.finish() // 上游 break 之后仍然执行最后的整块拷贝
}

func (w *timelineWait) Done() bool     { return w.done }
func (w *timelineWait) CancelKey() int { return w.cancelKey }

// effectDuration 对应 ecopy.c 的 duration()：按效果类型和选项估算毫秒数。
// rect 可以为 nil（MAGNIFY 分支就是传 NULL 的）。
func effectDuration(effect, opt int, rect *Rect) int {
	var r Rect
	if rect != nil {
		r = *rect
	}
	optOr := func(def int) int {
		if opt != 0 {
			return opt
		}
		return def
	}
	switch effect {
	case NactEffectPanInDown, NactEffectPanInUp:
		return optOr(20) * (r.H / 24)
	case NactEffectSkipLineUpDown:
		return optOr(3) * (r.H / 2)
	case NactEffectSkipLineLrRl:
		return optOr(3) * (r.W / 2)
	case NactSpEffectRasterBlend:
		return optOr(25) * r.H
	case NactEffectZoomIn:
		if opt != 0 {
			return opt * 64
		}
		return 500
	case NactEffectBlindDown, NactEffectBlindUp:
		return optOr(40) * (r.H/16 + 16)
	case NactEffectBlindUpDown:
		return optOr(40) * (r.H/16 + 16) / 2
	case NactEffectBlindLr, NactEffectBlindRl:
		return optOr(40) * (r.W/16 + 16)
	case NactEffectWipeIn, NactEffectWipeOut:
		return optOr(40) * (r.W / 48)
	case NactEffectWipeLr, NactEffectWipeRl:
		return optOr(20) * r.W / 8
	case NactEffectWipeDown, NactEffectWipeUp:
		return optOr(20) * r.H / 8
	case NactEffectWipeOutV, NactEffectWipeInV:
		return optOr(30) * r.W / 16
	case NactEffectWipeOutH, NactEffectWipeInH:
		return optOr(30) * r.H / 16
	case NactEffectMosaic:
		return optOr(100) * 8
	case NactEffectCircleWipeOut, NactEffectCircleWipeIn:
		return int(float32(optOr(20)) * sqrt32(float32(r.W*r.W+r.H*r.H)) / 40)
	case NactEffectFadein, NactEffectWhitein, NactEffectFadeout, NactEffectWhiteout:
		if opt != 0 {
			return opt * 32
		}
		return 1700
	case NactEffectCrossfade:
		if opt != 0 {
			return opt * 256
		}
		return 2700
	case NactEffectCrossfadeMosaic:
		if opt != 0 {
			return opt * 256
		}
		return 1400
	case NactEffectCrossfadeDown, NactEffectCrossfadeUp:
		if opt != 0 {
			return opt * (r.H + 256)
		}
		return 1150
	case NactEffectCrossfadeLr, NactEffectCrossfadeRl:
		if opt != 0 {
			return opt * (r.W + 256)
		}
		return 1150
	case NactEffectBlendUpDown:
		return optOr(3) * r.H
	case NactEffectBlendLrRl:
		return optOr(3) * r.W
	case NactEffectCrossfadeLrRl:
		if opt != 0 {
			return opt * (127 + r.W/2)
		}
		return 1300
	case NactEffectCrossfadeUpDown:
		if opt != 0 {
			return opt * (127 + r.H/2)
		}
		return 1300
	case NactEffectMagnify:
		if opt != 0 {
			return opt + 300
		}
		return 2000
	case NactEffectPentagramInOut, NactEffectPentagramOutIn, NactEffectHexagramInOut,
		NactEffectHexagramOutIn, NactEffectWindmill, NactEffectWindmill180, NactEffectWindmill360:
		return optOr(1000)
	case NactEffectLinearBlur:
		return optOr(1700)
	case NactEffectPaletteShift:
		return 0
	}
	return 1000
}

// ECopyArea 对应 ags_eCopyArea。
//
// sw 是 nact_effect 编号，opt 是速度选项，cancel 表示可按键跳过。
// 返回的 Wait 由 engine 驱动；不可见的分支立即完成。
//
// 坐标：上游的 rect 是窗口坐标（dx - view_area.x），本移植没有独立窗口，
// DIB 就是显示面，所以直接用 DIB 坐标 dx/dy；old 纹理取 DIB 的 dx/dy，
// new 纹理取 DIB 的 sx/sy。
//
// 取消：上游把按键写回 nact->waitcancel_key；这里由 Wait.CancelKey() 暴露，
// engine 在 Wait 结束后读取即可。
func (a *AGS) ECopyArea(sx, sy, w, h, dx, dy, sw, opt int, cancel bool) Wait {
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return finishedWait{}
	}

	// 放大效果特殊：先播放特写，再把目标区域缩放到整个 view area。
	if sw == NactEffectMagnify {
		target := Rect{X: sx, Y: sy, W: w, H: h}
		eff := a.MagnifyEffectInit(a.DIB, a.ViewArea, target)
		return a.RunEffect(effectDuration(sw, opt, nil), cancel, func(arg any, p float32) {
			e := arg.(Effect)
			e.Draw(p)
			if p >= 1 {
				e.Finish()
				a.ScaledCopyArea(sx, sy, w, h, a.ViewArea.X, a.ViewArea.Y, a.ViewArea.W, a.ViewArea.H, 0)
				a.UpdateFull()
			}
		}, eff)
	}

	if typ := FromNactEffect(sw); typ != EffectInvalid {
		rect := Rect{X: dx, Y: dy, W: w, H: h}
		eff := a.EffectInit(rect, nil, dx, dy, a.DIB, sx, sy, typ)
		return a.RunEffect(effectDuration(sw, opt, &rect), cancel, func(arg any, p float32) {
			e := arg.(Effect)
			e.Draw(p)
			if p >= 1 {
				e.Finish()
				// 上游动画结束后才真正写入 DIB。
				switch sw {
				case NactEffectFadeout:
					a.FillRectangleRGB(dx, dy, w, h, 0, 0, 0)
					a.UpdateArea(dx, dy, w, h)
				case NactEffectWhiteout:
					a.FillRectangleRGB(dx, dy, w, h, 255, 255, 255)
					a.UpdateArea(dx, dy, w, h)
				default:
					a.CopyArea(sx, sy, w, h, dx, dy)
					a.UpdateArea(dx, dy, w, h)
				}
			}
		}, eff)
	}

	// 旧式逐块动画：6/16/17/54 先整块拷贝，再把 w/h 裁到 view area。
	switch sw {
	case 6, 16, 17, 54:
		a.CopyArea(sx, sy, w, h, dx, dy)
		if r, ok := Intersect(a.ViewArea, Rect{X: dx, Y: dy, W: w, H: h}); ok {
			w, h = r.W, r.H
		} else {
			w, h = 0, 0
		}
	}

	switch sw {
	case 5:
		return a.eCopyArea5(sx, sy, w, h, dx, dy, opt, cancel)
	case 6:
		return a.eCopyArea6(dx, dy, w, h, opt, cancel)
	case 9:
		return a.eCopyArea9(sx, sy, w, h, dx, dy, opt, cancel)
	case 16:
		return a.eCopyArea16(dx, dy, w, h, opt, cancel)
	case 17:
		return a.eCopyArea17(dx, dy, w, h, opt, cancel)
	case 22:
		return a.eCopyArea22(sx, sy, w, h, dx, dy, opt, cancel)
	case 23:
		return a.eCopyArea23(sx, sy, w, h, dx, dy, opt, cancel)
	case 1000:
		// XOR 效果上游也没有实现（直接返回输入状态）。
		if a.WorldDepth != 8 {
			return finishedWait{}
		}
		return finishedWait{}
	case 2000:
		if a.WorldDepth == 8 {
			return finishedWait{}
		}
		return a.eCopyArea2000(sx, sy, w, h, dx, dy, opt)
	case 2001:
		if a.WorldDepth == 8 {
			return finishedWait{}
		}
		return a.eCopyArea2001(sx, sy, w, h, dx, dy, opt)
	default:
		a.UpdateArea(dx, dy, w, h)
		core.Logf("xsystem35: effect %d is not presented", sw)
		return finishedWait{}
	}
}

// eCopyArea5 对应 eCopyArea5：16 轮交错 16x16 方块。
func (a *AGS) eCopyArea5(sx, sy, w, h, dx, dy, opt int, cancel bool) Wait {
	waitcnt := 20
	if opt != 0 {
		waitcnt = opt
	}
	hx := [16]int{0, 32, 16, 48, 0, 32, 16, 48, 16, 48, 0, 32, 16, 48, 0, 32}
	hy := [16]int{0, 0, 16, 16, 32, 32, 48, 48, 0, 0, 16, 16, 32, 32, 48, 48}

	tl := &timelineWait{cancelable: cancel, totalMS: 16 * waitcnt}
	at := 0
	for i := 0; i < 16; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			for y := 0; y < h-63; y += 64 {
				for x := 0; x < w-63; x += 64 {
					a.CopyArea(sx+x+hx[ii], sy+y+hy[ii], 16, 16, dx+x+hx[ii], dy+y+hy[ii])
				}
			}
			a.UpdateArea(dx, dy, w, h)
		}})
	}
	tl.final = func() {
		a.CopyArea(sx, sy, w, h, dx, dy)
		a.UpdateArea(dx, dy, w, h)
	}
	return tl
}

// eCopyArea6 对应 eCopyArea6：只有画面更新（无像素拷贝）。
func (a *AGS) eCopyArea6(dx, dy, w, h, opt int, cancel bool) Wait {
	waitcnt := 30
	if opt != 0 {
		waitcnt = opt
	}
	tl := &timelineWait{cancelable: cancel, totalMS: 7 * waitcnt}
	at := 0
	for i := 0; i < 7; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			for x := 0; x < w-63; x += 64 {
				a.UpdateArea(dx+x+ii*4, dy, 4, h)
				a.UpdateArea(dx+x+(60-ii*4), dy, 4, h)
			}
			for y := 0; y < h-63; y += 64 {
				a.UpdateArea(dx+4, dy+y+ii*4, w-8, 4)
				a.UpdateArea(dx+4, dy+y+(60-ii*4), w-8, 4)
			}
		}})
	}
	tl.final = func() { a.UpdateArea(dx, dy, w, h) }
	return tl
}

// eCopyArea9 对应 eCopyArea9：4 轮 8x8 方块。
func (a *AGS) eCopyArea9(sx, sy, w, h, dx, dy, opt int, cancel bool) Wait {
	waitcnt := 80
	if opt != 0 {
		waitcnt = opt
	}
	hintX := [4]int{0, 8, 0, 8}
	hintY := [4]int{0, 8, 8, 0}
	tl := &timelineWait{cancelable: cancel, totalMS: 4 * waitcnt}
	at := 0
	for i := 0; i < 4; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			for y := 0; y < h-15; y += 16 {
				for x := 0; x < w-7; x += 16 {
					a.CopyArea(sx+x+hintX[ii], sy+y+hintY[ii], 8, 8, dx+x+hintX[ii], dy+y+hintY[ii])
				}
			}
			a.UpdateArea(dx, dy, w, h)
		}})
	}
	tl.final = func() {
		a.CopyArea(sx, sy, w, h, dx, dy)
		a.UpdateArea(dx, dy, w, h)
	}
	return tl
}

// eCopyArea16 对应 eCopyArea16：8 轮竖向细条更新。
func (a *AGS) eCopyArea16(dx, dy, w, h, opt int, cancel bool) Wait {
	waitcnt := 30
	if opt != 0 {
		waitcnt = opt
	}
	tl := &timelineWait{cancelable: cancel, totalMS: 8 * waitcnt}
	at := 0
	for i := 0; i < 8; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			for x := 0; x < w-15; x += 16 {
				a.UpdateArea(dx+x+(7-ii), dy, 1, h)
				a.UpdateArea(dx+x+(8+ii), dy, 1, h)
			}
		}})
	}
	tl.final = func() { a.UpdateArea(dx, dy, w, h) }
	return tl
}

// eCopyArea17 对应 eCopyArea17：18 轮横向细条更新。
func (a *AGS) eCopyArea17(dx, dy, w, h, opt int, cancel bool) Wait {
	const e17x = 18
	waitcnt := 30
	if opt != 0 {
		waitcnt = opt
	}
	tl := &timelineWait{cancelable: cancel, totalMS: e17x * waitcnt}
	at := 0
	for i := 0; i < e17x; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			for y := 0; y < h-e17x+1; y += e17x {
				a.UpdateArea(dx, dy+y+ii, w, 1)
			}
		}})
	}
	tl.final = func() { a.UpdateArea(dx, dy, w, h) }
	return tl
}

// eCopyArea22 对应 eCopyArea22：2 轮 2x2 方块。
func (a *AGS) eCopyArea22(sx, sy, w, h, dx, dy, opt int, cancel bool) Wait {
	waitcnt := 80
	if opt != 0 {
		waitcnt = opt
	}
	tl := &timelineWait{cancelable: cancel, totalMS: 2 * waitcnt}
	at := 0
	for i := 0; i < 2; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			o0, o1 := 0, 2
			if ii == 1 {
				o0, o1 = 2, 0
			}
			for y := 0; y < h-3; y += 4 {
				for x := 0; x < w-3; x += 4 {
					a.CopyArea(sx+x+o0, sy+y+ii*2, 2, 2, dx+x+o0, dy+y+ii*2)
					a.CopyArea(sx+x+o1, sy+y+ii*2, 2, 2, dx+x+o1, dy+y+ii*2)
				}
			}
			a.UpdateArea(dx, dy, w, h)
		}})
	}
	tl.final = func() {
		a.CopyArea(sx, sy, w, h, dx, dy)
		a.UpdateArea(dx, dy, w, h)
	}
	return tl
}

// eCopyArea23 对应 eCopyArea23：4 轮 2x2 方块。
func (a *AGS) eCopyArea23(sx, sy, w, h, dx, dy, opt int, cancel bool) Wait {
	waitcnt := 80
	if opt != 0 {
		waitcnt = opt
	}
	hintX := [4]int{0, 2, 2, 0}
	hintY := [4]int{0, 2, 0, 2}
	tl := &timelineWait{cancelable: cancel, totalMS: 4 * waitcnt}
	at := 0
	for i := 0; i < 4; i++ {
		at += waitcnt
		ii := i
		tl.ops = append(tl.ops, timelineOp{at: at, run: func() {
			for y := 0; y < h-3; y += 4 {
				for x := 0; x < w-3; x += 4 {
					a.CopyArea(sx+x+hintX[ii], sy+y+hintY[ii], 2, 2, dx+x+hintX[ii], dy+y+hintY[ii])
				}
			}
			a.UpdateArea(dx, dy, w, h)
		}})
	}
	tl.final = func() {
		a.CopyArea(sx, sy, w, h, dx, dy)
		a.UpdateArea(dx, dy, w, h)
	}
	return tl
}

// eCopyArea2000 对应 eCopyArea2000：先填黑，再按 alpha 级贴回。
func (a *AGS) eCopyArea2000(sx, sy, w, h, dx, dy, opt int) Wait {
	a.FillRectangleRGB(dx, dy, w, h, 0, 0, 0)
	a.CopyAreaAlphaLevel(sx, sy, w, h, dx, dy, opt)
	a.UpdateArea(dx, dy, w, h)
	return finishedWait{}
}

// eCopyArea2001 对应 eCopyArea2001：直接做 alpha 混合。
func (a *AGS) eCopyArea2001(sx, sy, w, h, dx, dy, opt int) Wait {
	a.CopyAreaAlphaBlend(sx, sy, w, h, dx, dy, opt)
	a.UpdateArea(dx, dy, w, h)
	return finishedWait{}
}

// ESpriteCopyArea 对应 ags_eSpriteCopyArea：带色键的精灵效果。
func (a *AGS) ESpriteCopyArea(sx, sy, w, h, dx, dy, sw, opt int, cancel bool, spCol int) Wait {
	if a.DIB == nil || !a.CheckParam(&sx, &sy, &w, &h) || !a.CheckParam(&dx, &dy, &w, &h) {
		return finishedWait{}
	}

	if sw == NactEffectPaletteShift {
		if a.WorldDepth != 8 {
			return finishedWait{}
		}
		a.CopyPaletteShift(sx, sy, w, h, dx, dy, uint8(spCol))
		a.UpdateArea(dx, dy, w, h)
		return finishedWait{}
	}

	typ := FromNactSpriteEffect(sw)
	if typ == EffectInvalid {
		core.Logf("xsystem35: invalid effect %d", sw)
		return finishedWait{}
	}
	rect := Rect{X: dx, Y: dy, W: w, H: h}
	eff := a.SpriteEffectInit(rect, dx, dy, sx, sy, spCol, typ)
	if eff == nil {
		return finishedWait{}
	}
	return a.RunEffect(effectDuration(sw, opt, &rect), cancel, func(arg any, p float32) {
		e := arg.(Effect)
		e.Draw(p)
		if p >= 1 {
			e.Finish()
			// 上游最后才把精灵真正写进 DIB。
			if sw == NactSpEffectRasterBlend {
				a.CopyAreaShadow(sx, sy, w, h, dx, dy)
			} else {
				a.CopyAreaSP(sx, sy, w, h, dx, dy, uint32(spCol))
			}
			a.UpdateArea(dx, dy, w, h)
		}
	}, eff)
}
