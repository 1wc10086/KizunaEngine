// 本文件是 ONScripter_effect.cpp 与 ONScripter_effect_breakup.cpp 的移植。
// 只保留标量路径：原版的 SIMD/OpenMP 等并行实现都省略，标量代码就是参考语义。
package runtime

import (
	"math"
	"math/rand"
	"strings"

	"kizuna/enginego/core"
)

// breakup 效果的常量（原版的宏）。
const (
	fxBreakupCellWidth  = 24
	fxBreakupCellForms  = 16
	fxBreakupDirections = 8
	fxBreakupMoveFrames = 40
	fxBreakupStillState = fxBreakupCellForms - fxBreakupCellWidth/2

	fxBreakupModeLower  = 1
	fxBreakupModeLeft   = 2
	fxBreakupModePileup = 4
	fxBreakupModeJumble = 8
)

// 原版 breakup 的位移表。
var (
	fxBreakupDispX = [fxBreakupDirections]int{-7, -7, -5, -4, -2, 1, 3, 5}
	fxBreakupDispY = [fxBreakupDirections]int{0, 2, 4, 6, 7, 7, 6, 5}
)

// 原版 breakup 的状态是文件级全局变量；这里保持同样的语义（单引擎实例）。
var (
	fxBreakupMode      int
	fxBreakupWindow    Rect
	fxBreakupNumCells  int
	fxBreakupTotFrames int
	fxBreakupLastFrame int
)

// UpdateEffectDst 对应 ONScripter::updateEffectDst。
func (e *Engine) UpdateEffectDst() {
	e.UpdateEffectDstFlag = true
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
}

// GenerateEffectDst 对应 ONScripter::generateEffectDst。
func (e *Engine) GenerateEffectDst(effectNo int) {
	refreshMode := e.RefreshMode()
	if effectNo == 1 {
		e.RefreshSurface(e.EffectDstSurface, &e.DirtyRect.BoundingBox, refreshMode)
	} else {
		e.RefreshSurface(e.EffectDstSurface, nil, refreshMode)
	}
}

// SetEffect 对应 ONScripter::setEffect：准备一次效果。
func (e *Engine) SetEffect(effect *EffectLink) bool {
	if effect.Effect == 0 {
		return true
	}

	effectNo := effect.Effect
	if e.EffectCutFlag && (e.SkipMode&SkipNormal != 0 || e.CtrlPressedStatus != 0) {
		effectNo = 1
	}

	// accumulation -> effect_src
	e.EffectSrcSurface.CopyFrom(e.AccumulationSurface,
		Rect{X: 0, Y: 0, W: e.AccumulationSurface.W, H: e.AccumulationSurface.H}, 0, 0)

	e.GenerateEffectDst(effectNo)
	e.UpdateEffectDstFlag = false

	// 载入遮罩图片
	if effectNo == 15 || effectNo == 18 {
		if effect.Anim.ImageSurface == nil {
			e.ParseTaggedString(&effect.Anim)
			e.SetupAnimationInfo(&effect.Anim, nil)
		}
	}
	if effectNo == 11 || effectNo == 12 || effectNo == 13 || effectNo == 14 ||
		effectNo == 16 || effectNo == 17 {
		e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	}

	if effectNo == 99 { // dll 效果
		if effect.Anim.ImageName != "" {
			core.Logf("dll effect: Got dll '%s'", effect.Anim.ImageName)
			if strings.HasPrefix(effect.Anim.ImageName, "breakup.dll") {
				e.InitBreakup(effect.Anim.ImageName)
			} else if strings.HasPrefix(effect.Anim.ImageName, "cascade.dll") {
			} else if strings.HasPrefix(effect.Anim.ImageName, "whirl.dll") {
				e.BuildSinTable()
				e.BuildCosTable()
				e.BuildWhirlTable()
			} else if strings.HasPrefix(effect.Anim.ImageName, "trvswave.dll") {
				e.BuildSinTable()
			}
			e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
		}
	}

	e.EffectCounter = 0

	e.EffectDuration = effect.Duration
	if e.SkipMode&SkipNormal != 0 || e.CtrlPressedStatus != 0 {
		// 跳过时缩短效果时长
		if e.EffectCutFlag {
			e.EffectDuration = 0
		} else if e.EffectDuration > 100 {
			e.EffectDuration = e.EffectDuration / 10
		} else if e.EffectDuration > 10 {
			e.EffectDuration = 10
		} else {
			e.EffectDuration = 1
		}
	}

	return false
}

// DoEffect 对应 ONScripter::doEffect：执行一帧效果，返回是否还要继续。
func (e *Engine) DoEffect(effect *EffectLink, clearDirtyRegion bool) bool {
	e.EffectStartTime = e.Now()
	if e.EffectCounter == 0 {
		e.EffectStartTimeOld = e.EffectStartTime - 1
	}
	e.EffectTimerResolution = e.EffectStartTime - e.EffectStartTimeOld
	e.EffectStartTimeOld = e.EffectStartTime

	effectNo := effect.Effect
	if e.EffectDuration <= 0 || (e.EffectCutFlag && (e.SkipMode&SkipNormal != 0 || e.CtrlPressedStatus != 0)) {
		effectNo = 1
	}

	if e.UpdateEffectDstFlag {
		e.GenerateEffectDst(effectNo)
		e.UpdateEffectDstFlag = false
	}

	// 原版宏：条纹/窗帘宽度与震动幅度按屏幕缩放比换算。
	stripeWidth := 16 * e.ScreenRatio1 / e.ScreenRatio2
	curtainWidth := 24 * e.ScreenRatio1 / e.ScreenRatio2
	quakeAmp := 12 * e.ScreenRatio1 / e.ScreenRatio2

	srcRect := e.ScreenRect
	dstRect := e.ScreenRect
	quakeRect := e.ScreenRect

	notImplemented := false
	switch effectNo {
	case 0, 1: // 立即显示
		//drawEffect( &src_rect, &src_rect, effect_dst_surface );

	case 2: // 左百叶窗
		width := stripeWidth * e.EffectCounter / e.EffectDuration
		for i := 0; i < e.ScreenWidth/stripeWidth; i++ {
			srcRect.X = i * stripeWidth
			srcRect.Y = 0
			srcRect.W = width
			srcRect.H = e.ScreenHeight
			e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
		}

	case 3: // 右百叶窗
		width := stripeWidth * e.EffectCounter / e.EffectDuration
		for i := 1; i <= e.ScreenWidth/stripeWidth; i++ {
			srcRect.X = i*stripeWidth - width - 1
			srcRect.Y = 0
			srcRect.W = width
			srcRect.H = e.ScreenHeight
			e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
		}

	case 4: // 上百叶窗
		height := stripeWidth * e.EffectCounter / e.EffectDuration
		for i := 0; i < e.ScreenHeight/stripeWidth; i++ {
			srcRect.X = 0
			srcRect.Y = i * stripeWidth
			srcRect.W = e.ScreenWidth
			srcRect.H = height
			e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
		}

	case 5: // 下百叶窗
		height := stripeWidth * e.EffectCounter / e.EffectDuration
		for i := 1; i <= e.ScreenHeight/stripeWidth; i++ {
			srcRect.X = 0
			srcRect.Y = i*stripeWidth - height - 1
			srcRect.W = e.ScreenWidth
			srcRect.H = height
			e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
		}

	case 6: // 左窗帘
		width := curtainWidth * e.EffectCounter * 2 / e.EffectDuration
		for i := 0; i <= e.ScreenWidth/curtainWidth; i++ {
			width2 := width - curtainWidth*curtainWidth*i/e.ScreenWidth
			if width2 >= 0 {
				srcRect.X = i * curtainWidth
				srcRect.Y = 0
				srcRect.W = width2
				srcRect.H = e.ScreenHeight
				e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
			}
		}

	case 7: // 右窗帘
		width := curtainWidth * e.EffectCounter * 2 / e.EffectDuration
		for i := 0; i <= e.ScreenWidth/curtainWidth; i++ {
			width2 := width - curtainWidth*curtainWidth*i/e.ScreenWidth
			if width2 >= 0 {
				if width2 > curtainWidth {
					width2 = curtainWidth
				}
				srcRect.X = e.ScreenWidth - i*curtainWidth - width2
				srcRect.Y = 0
				srcRect.W = width2
				srcRect.H = e.ScreenHeight
				e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
			}
		}

	case 8: // 上窗帘
		height := curtainWidth * e.EffectCounter * 2 / e.EffectDuration
		for i := 0; i <= e.ScreenHeight/curtainWidth; i++ {
			height2 := height - curtainWidth*curtainWidth*i/e.ScreenHeight
			if height2 >= 0 {
				srcRect.X = 0
				srcRect.Y = i * curtainWidth
				srcRect.W = e.ScreenWidth
				srcRect.H = height2
				e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
			}
		}

	case 9: // 下窗帘
		height := curtainWidth * e.EffectCounter * 2 / e.EffectDuration
		for i := 0; i <= e.ScreenHeight/curtainWidth; i++ {
			height2 := height - curtainWidth*curtainWidth*i/e.ScreenHeight
			if height2 >= 0 {
				srcRect.X = 0
				srcRect.Y = e.ScreenHeight - i*curtainWidth - height2
				srcRect.W = e.ScreenWidth
				srcRect.H = height2
				e.DrawEffect(&srcRect, &srcRect, e.EffectDstSurface)
			}
		}

	default:
		notImplemented = true
		fallthrough

	case 10: // 交叉淡入淡出
		height := 256 * e.EffectCounter / e.EffectDuration
		e.AlphaBlend(nil, AlphaBlendConst, height, &e.DirtyRect.BoundingBox)

	case 11: // 左滚动
		width := e.ScreenWidth * e.EffectCounter / e.EffectDuration
		srcRect.X = 0
		dstRect.X = width
		srcRect.Y, dstRect.Y = 0, 0
		srcRect.W, dstRect.W = e.ScreenWidth-width, e.ScreenWidth-width
		srcRect.H, dstRect.H = e.ScreenHeight, e.ScreenHeight
		e.DrawEffect(&dstRect, &srcRect, e.EffectSrcSurface)

		srcRect.X = e.ScreenWidth - width - 1
		dstRect.X = 0
		srcRect.Y, dstRect.Y = 0, 0
		srcRect.W, dstRect.W = width, width
		srcRect.H, dstRect.H = e.ScreenHeight, e.ScreenHeight
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

	case 12: // 右滚动
		width := e.ScreenWidth * e.EffectCounter / e.EffectDuration
		srcRect.X = width
		dstRect.X = 0
		srcRect.Y, dstRect.Y = 0, 0
		srcRect.W, dstRect.W = e.ScreenWidth-width, e.ScreenWidth-width
		srcRect.H, dstRect.H = e.ScreenHeight, e.ScreenHeight
		e.DrawEffect(&dstRect, &srcRect, e.EffectSrcSurface)

		srcRect.X = 0
		dstRect.X = e.ScreenWidth - width - 1
		srcRect.Y, dstRect.Y = 0, 0
		srcRect.W, dstRect.W = width, width
		srcRect.H, dstRect.H = e.ScreenHeight, e.ScreenHeight
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

	case 13: // 上滚动
		width := e.ScreenHeight * e.EffectCounter / e.EffectDuration
		srcRect.X, dstRect.X = 0, 0
		srcRect.Y = 0
		dstRect.Y = width
		srcRect.W, dstRect.W = e.ScreenWidth, e.ScreenWidth
		srcRect.H, dstRect.H = e.ScreenHeight-width, e.ScreenHeight-width
		e.DrawEffect(&dstRect, &srcRect, e.EffectSrcSurface)

		srcRect.X, dstRect.X = 0, 0
		srcRect.Y = e.ScreenHeight - width - 1
		dstRect.Y = 0
		srcRect.W, dstRect.W = e.ScreenWidth, e.ScreenWidth
		srcRect.H, dstRect.H = width, width
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

	case 14: // 下滚动
		width := e.ScreenHeight * e.EffectCounter / e.EffectDuration
		srcRect.X, dstRect.X = 0, 0
		srcRect.Y = width
		dstRect.Y = 0
		srcRect.W, dstRect.W = e.ScreenWidth, e.ScreenWidth
		srcRect.H, dstRect.H = e.ScreenHeight-width, e.ScreenHeight-width
		e.DrawEffect(&dstRect, &srcRect, e.EffectSrcSurface)

		srcRect.X, dstRect.X = 0, 0
		srcRect.Y = 0
		dstRect.Y = e.ScreenHeight - width - 1
		srcRect.W, dstRect.W = e.ScreenWidth, e.ScreenWidth
		srcRect.H, dstRect.H = width, width
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

	case 15: // 带遮罩的淡入淡出
		e.AlphaBlend(effect.Anim.ImageSurface, AlphaBlendFadeMask,
			256*e.EffectCounter/e.EffectDuration, &e.DirtyRect.BoundingBox)

	case 16: // 马赛克淡出
		e.GenerateMosaic(e.EffectSrcSurface, 5-6*e.EffectCounter/e.EffectDuration)

	case 17: // 马赛克淡入
		e.GenerateMosaic(e.EffectDstSurface, 6*e.EffectCounter/e.EffectDuration)

	case 18: // 带遮罩的交叉淡入淡出
		e.AlphaBlend(effect.Anim.ImageSurface, AlphaBlendCrossfadeMask,
			256*e.EffectCounter*2/e.EffectDuration, &e.DirtyRect.BoundingBox)

	case MaxEffectNum + 0: // quakey（纵向震动）
		if e.EffectTimerResolution > e.EffectDuration/4/effect.No {
			e.EffectTimerResolution = e.EffectDuration / 4 / effect.No
		}
		amp := int(int16(math.Sin(math.Pi*2.0*float64(effect.No)*float64(e.EffectCounter)/float64(e.EffectDuration)) *
			float64(quakeAmp) * float64(effect.No) * float64(e.EffectDuration-e.EffectCounter) / float64(e.EffectDuration)))
		dstRect.X = 0
		dstRect.Y = amp
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

		if amp >= 0 {
			quakeRect.Y = 0
			quakeRect.H = amp
		} else {
			quakeRect.Y = e.ScreenHeight + amp
			quakeRect.H = -amp
		}
		e.AccumulationSurface.FillRect(quakeRect, 0xff000000)

	case MaxEffectNum + 1: // quakex（横向震动）
		if e.EffectTimerResolution > e.EffectDuration/4/effect.No {
			e.EffectTimerResolution = e.EffectDuration / 4 / effect.No
		}
		amp := int(int16(math.Sin(math.Pi*2.0*float64(effect.No)*float64(e.EffectCounter)/float64(e.EffectDuration)) *
			float64(quakeAmp) * float64(effect.No) * float64(e.EffectDuration-e.EffectCounter) / float64(e.EffectDuration)))
		dstRect.X = amp
		dstRect.Y = 0
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

		if amp >= 0 {
			quakeRect.X = 0
			quakeRect.W = amp
		} else {
			quakeRect.X = e.ScreenWidth + amp
			quakeRect.W = -amp
		}
		e.AccumulationSurface.FillRect(quakeRect, 0xff000000)

	case MaxEffectNum + 2: // quake（随机抖动）
		// C++ 的 int(3.0*rand()/(RAND_MAX+1.0)) 等价于均匀取 0..2。
		dstRect.X = effect.No * (rand.Intn(3) - 1) * 2
		dstRect.Y = effect.No * (rand.Intn(3) - 1) * 2
		e.AccumulationSurface.Fill(0xff000000)
		e.DrawEffect(&dstRect, &srcRect, e.EffectDstSurface)

	case MaxEffectNum + 3: // flushout
		if e.EffectCounter > 0 {
			width := 30 * e.EffectCounter / e.EffectDuration
			height := 30 * (e.EffectCounter + e.EffectTimerResolution) / e.EffectDuration
			if height > width {
				totalWidth := e.AccumulationSurface.W
				srcBuffer := e.EffectSrcSurface.Pix
				dstBuffer := e.AccumulationSurface.Pix
				const factor = 32
				const maxLevel = 30
				height += factor - maxLevel
				yOffset := e.ScreenHeight * height / factor / 2
				xOffset := e.ScreenWidth * height / factor / 2
				di := 0
				for i := 0; i < e.ScreenHeight; i++ {
					ii := i*(factor-height)/factor + yOffset
					for j := 0; j < e.ScreenWidth; j++ {
						jj := j*(factor-height)/factor + xOffset
						// 原版不做边界检查（越界即未定义行为）；Go 里跳过越界读写以免 panic。
						idx := ii*totalWidth + jj
						if idx >= 0 && idx < len(srcBuffer) && di < len(dstBuffer) {
							dstBuffer[di] = srcBuffer[idx]
						}
						di++
					}
				}
				e.AlphaBlend(nil, AlphaBlendConst, 64, &e.DirtyRect.BoundingBox,
					e.EffectTmpSurface, e.AccumulationSurface, e.EffectTmpSurface)
				e.AlphaBlend(nil, AlphaBlendConst, e.EffectCounter*256/e.EffectDuration,
					&e.DirtyRect.BoundingBox, e.EffectTmpSurface)
			}
		}

	case 99: // dll 效果
		if effect.Anim.ImageName != "" {
			if strings.HasPrefix(effect.Anim.ImageName, "breakup.dll") {
				e.EffectBreakup(effect.Anim.ImageName, e.EffectDuration)
			} else if strings.HasPrefix(effect.Anim.ImageName, "cascade.dll") {
				e.EffectCascade(effect.Anim.ImageName, e.EffectDuration)
			} else if strings.HasPrefix(effect.Anim.ImageName, "whirl.dll") {
				e.EffectWhirl(effect.Anim.ImageName, e.EffectDuration)
			} else if strings.HasPrefix(effect.Anim.ImageName, "trvswave.dll") {
				e.EffectTrvswave(effect.Anim.ImageName, e.EffectDuration)
			} else {
				// 退化为交叉淡入淡出
				height := 256 * e.EffectCounter / e.EffectDuration
				e.AlphaBlend(nil, AlphaBlendConst, height, &e.DirtyRect.BoundingBox)
				notImplemented = true
			}
		} else { // 没给 dll 时
			height := 256 * e.EffectCounter / e.EffectDuration
			e.AlphaBlend(nil, AlphaBlendConst, height, &e.DirtyRect.BoundingBox)
			notImplemented = true
		}
	}

	if e.EffectCounter == 0 && notImplemented {
		core.Logf("effect No. %d not implemented; substituting crossfade", effectNo)
	}

	e.EffectCounter += e.EffectTimerResolution

	if e.EffectCounter < e.EffectDuration && effectNo != 1 {
		if effectNo != 0 {
			e.Flush(RefreshNoneMode, nil, false, false)
		}
		// SDL's clock advances between calls to doEffect. The Go runtime's
		// clock advances on host ticks, so a zero wait here would spin forever.
		e.EventMode = WaitInputMode
		e.WaitEvent(1)
		if e.EffectSkipFlag == 0 || e.AutomodeFlag || e.AutoclickTime > 0 ||
			(e.UsewheelFlag && e.CurrentButtonState.Button == -5) ||
			(!e.UsewheelFlag && e.CurrentButtonState.Button == -2) {
			return true
		}
		e.EffectCounter = e.EffectDuration
	}

	bb := e.DirtyRect.BoundingBox
	e.AccumulationSurface.CopyFrom(e.EffectDstSurface, bb, bb.X, bb.Y)

	if effectNo != 0 {
		e.Flush(RefreshNoneMode, nil, clearDirtyRegion, false)
	}
	if effectNo == 1 {
		e.EffectCounter = 0
	}
	e.SkipMode &^= SkipToEol

	e.EventMode = IdleEventMode
	if e.EffectBlank != 0 && e.EffectCounter != 0 {
		e.WaitEvent(e.EffectBlank)
	}

	return false
}

// DrawEffect 对应 ONScripter::drawEffect。
func (e *Engine) DrawEffect(dstRect, srcRect *Rect, surface *Surface) {
	clippedRect := Rect{}
	if doClipping(dstRect, e.DirtyRect.BoundingBox, &clippedRect) != 0 {
		return
	}
	if srcRect != dstRect {
		srcRect.X += clippedRect.X
		srcRect.Y += clippedRect.Y
		srcRect.W = clippedRect.W
		srcRect.H = clippedRect.H
	}

	e.AccumulationSurface.CopyFrom(surface, *srcRect, dstRect.X, dstRect.Y)
}

// GenerateMosaic 对应 ONScripter::generateMosaic。
func (e *Engine) GenerateMosaic(srcSurface *Surface, level int) {
	width := 160
	for i := 0; i < level; i++ {
		width >>= 1
	}

	totalWidth := e.AccumulationSurface.W
	srcBuffer := srcSurface.Pix
	dstBuffer := e.AccumulationSurface.Pix

	for i := e.ScreenHeight - 1; i >= 0; i -= width {
		for j := 0; j < e.ScreenWidth; j += width {
			p := srcBuffer[i*totalWidth+j]
			di := i*totalWidth + j

			height2 := width
			if i+1-width < 0 {
				height2 = i + 1
			}
			width2 := width
			if j+width > e.ScreenWidth {
				width2 = e.ScreenWidth - j
			}
			for ii := height2; ii != 0; ii-- {
				for jj := width2; jj != 0; jj-- {
					dstBuffer[di] = p
					di++
				}
				di -= totalWidth + width2
			}
		}
	}
}

// BuildBreakupCellforms 对应 ONScripter::buildBreakupCellforms。
func (e *Engine) BuildBreakupCellforms() {
	if e.BreakupCellforms != nil {
		return
	}

	w := fxBreakupCellWidth * fxBreakupCellForms
	h := fxBreakupCellWidth
	e.BreakupCellforms = make([]bool, w*h)

	rad2 := 1
	for n := 0; n < fxBreakupCellForms; n++ {
		xd := -fxBreakupCellWidth / 2
		for x := 0; x < fxBreakupCellWidth; x++ {
			yd := -fxBreakupCellWidth / 2
			for y := 0; y < fxBreakupCellWidth; y++ {
				if ((xd*xd+xd+yd*yd+yd)*2 + 1) < 2*rad2 {
					e.BreakupCellforms[y*w+n*fxBreakupCellWidth+x] = true
				} else {
					e.BreakupCellforms[y*w+n*fxBreakupCellWidth+x] = false
				}
				yd++
			}
			xd++
		}
		rad2 = (n + 1) * (n + 1)
	}
}

// BuildBreakupMask 对应 ONScripter::buildBreakupMask。
func (e *Engine) BuildBreakupMask() {
	w := fxBreakupCellWidth * ((e.ScreenWidth + fxBreakupCellWidth - 1) / fxBreakupCellWidth)
	h := fxBreakupCellWidth * ((e.ScreenHeight + fxBreakupCellWidth - 1) / fxBreakupCellWidth)
	if e.BreakupMask == nil {
		e.BreakupMask = make([]bool, w*h)
	}

	buffer1 := e.EffectSrcSurface.Pix
	buffer2 := e.EffectDstSurface.Pix
	surfW := e.EffectSrcSurface.W
	surfH := e.EffectSrcSurface.H

	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}

	x1, y1, x2, y2 := w, -1, 0, 0
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			if j >= surfW || i >= surfH {
				e.BreakupMask[i*w+j] = false
				continue
			}
			pix1 := buffer1[i*surfW+j]
			pix2 := buffer2[i*surfW+j]
			e.BreakupMask[i*w+j] = true
			// 依次比较 B、G、R、A 四个通道（与 ARGB8888 的掩码顺序一致）。
			if abs(int(pix1&0xff)-int(pix2&0xff)) > 8 {
				if y1 < 0 {
					y1 = i
				}
				if j < x1 {
					x1 = j
				}
				if j > x2 {
					x2 = j
				}
				y2 = i
				continue
			}
			if abs(int((pix1>>8)&0xff)-int((pix2>>8)&0xff)) > 8 {
				if y1 < 0 {
					y1 = i
				}
				if j < x1 {
					x1 = j
				}
				if j > x2 {
					x2 = j
				}
				y2 = i
				continue
			}
			if abs(int((pix1>>16)&0xff)-int((pix2>>16)&0xff)) > 8 {
				if y1 < 0 {
					y1 = i
				}
				if j < x1 {
					x1 = j
				}
				if j > x2 {
					x2 = j
				}
				y2 = i
				continue
			}
			if abs(int(pix1>>24)-int(pix2>>24)) > 8 {
				if y1 < 0 {
					y1 = i
				}
				if j < x1 {
					x1 = j
				}
				if j > x2 {
					x2 = j
				}
				y2 = i
				continue
			}
			e.BreakupMask[i*w+j] = false
		}
	}
	if fxBreakupMode&fxBreakupModeLeft != 0 {
		x1 = 0
	} else {
		x2 = surfW - 1
	}
	if fxBreakupMode&fxBreakupModeLower != 0 {
		y2 = surfH - 1
	} else {
		y1 = 0
	}
	fxBreakupWindow.X = x1 / fxBreakupCellWidth
	fxBreakupWindow.Y = y1 / fxBreakupCellWidth
	fxBreakupWindow.W = x2/fxBreakupCellWidth - fxBreakupWindow.X + 1
	fxBreakupWindow.H = y2/fxBreakupCellWidth - fxBreakupWindow.Y + 1
}

// InitBreakup 对应 ONScripter::initBreakup。
func (e *Engine) InitBreakup(params string) {
	for len(params) > 0 && params[0] != '/' {
		params = params[1:]
	}
	if len(params) > 0 && params[0] == '/' {
		params = params[1:]
	}

	e.BuildBreakupCellforms()

	fxBreakupMode = 0
	if len(params) > 0 && params[0] == 'l' {
		fxBreakupMode |= fxBreakupModeLower
	}
	if len(params) > 1 && params[1] == 'l' {
		fxBreakupMode |= fxBreakupModeLeft
	}
	if len(params) > 2 && params[2] >= 'A' && params[2] <= 'Z' {
		fxBreakupMode |= fxBreakupModeJumble
	}
	if len(params) > 2 && (params[2] == 'p' || params[2] == 'P') {
		fxBreakupMode |= fxBreakupModePileup
	}

	maxCells := ((e.ScreenWidth + fxBreakupCellWidth - 1) / fxBreakupCellWidth) *
		((e.ScreenHeight + fxBreakupCellWidth - 1) / fxBreakupCellWidth)
	if len(e.BreakupCells) < maxCells {
		e.BreakupCells = make([]BreakupCell, maxCells)
	}
	e.BuildBreakupMask()

	nCellX := fxBreakupWindow.W
	nCellY := fxBreakupWindow.H
	nCellDiags := nCellX + nCellY
	fxBreakupNumCells = nCellX * nCellY
	fxBreakupTotFrames = fxBreakupMoveFrames + nCellDiags + fxBreakupCellForms - fxBreakupCellWidth/2 + 1
	fxBreakupLastFrame = 0

	n, dir, diagN := 0, 1, 0
	for i := 0; i < nCellX; i++ {
		state := fxBreakupMoveFrames + fxBreakupStillState + diagN
		if fxBreakupMode&fxBreakupModePileup != 0 {
			state = 0 - diagN
		}
		for j, k := i, 0; j >= 0 && k < nCellY; j, k = j-1, k+1 {
			e.BreakupCells[n].CellX = j + fxBreakupWindow.X
			e.BreakupCells[n].CellY = k + fxBreakupWindow.Y
			if fxBreakupMode&fxBreakupModeLeft == 0 {
				e.BreakupCells[n].CellX = fxBreakupWindow.X + fxBreakupWindow.W - j - 1
			}
			if fxBreakupMode&fxBreakupModeLower != 0 {
				e.BreakupCells[n].CellY = fxBreakupWindow.Y + fxBreakupWindow.H - k - 1
			}
			e.BreakupCells[n].Dir = dir
			e.BreakupCells[n].State = state
			e.BreakupCells[n].Radius = 0
			dir = (dir + 1) & (fxBreakupDirections - 1)
			n++
		}
		diagN++
	}
	for i := 1; i < nCellY; i++ {
		state := fxBreakupMoveFrames + fxBreakupStillState + diagN
		if fxBreakupMode&fxBreakupModePileup != 0 {
			state = 0 - diagN
		}
		for j, k := nCellX-1, i; k < nCellY && j >= 0; j, k = j-1, k+1 {
			e.BreakupCells[n].CellX = j + fxBreakupWindow.X
			e.BreakupCells[n].CellY = k + fxBreakupWindow.Y
			if fxBreakupMode&fxBreakupModeLeft == 0 {
				e.BreakupCells[n].CellX = fxBreakupWindow.X + nCellX - j - 1
			}
			if fxBreakupMode&fxBreakupModeLower != 0 {
				e.BreakupCells[n].CellY = fxBreakupWindow.Y + nCellY - k - 1
			}
			e.BreakupCells[n].Dir = dir
			e.BreakupCells[n].State = state
			e.BreakupCells[n].Radius = 0
			dir = (dir + 1) & (fxBreakupDirections - 1)
			n++
		}
		diagN++
	}
}

// EffectBreakup 对应 ONScripter::effectBreakup。
func (e *Engine) EffectBreakup(params string, duration int) {
	for len(params) > 0 && params[0] != '/' {
		params = params[1:]
	}
	if len(params) > 0 && params[0] == '/' {
		params = params[1:]
	}

	xDir := -1
	yDir := -1

	frame := fxBreakupTotFrames * e.EffectCounter / duration
	frameDiff := frame - fxBreakupLastFrame
	if frameDiff == 0 {
		return
	}

	bg := e.EffectDstSurface
	chr := e.EffectSrcSurface
	fxBreakupLastFrame += frameDiff
	frameDiff = -frameDiff
	if fxBreakupMode&fxBreakupModePileup != 0 {
		bg = e.EffectSrcSurface
		chr = e.EffectDstSurface
		frameDiff = -frameDiff
		xDir = -xDir
		yDir = -yDir
	}
	e.AccumulationSurface.CopyFrom(bg, Rect{X: 0, Y: 0, W: bg.W, H: bg.H}, 0, 0)
	dst := e.AccumulationSurface

	if fxBreakupMode&fxBreakupModeJumble != 0 {
		xDir = -xDir
		yDir = -yDir
	}
	if fxBreakupMode&fxBreakupModeLeft == 0 {
		xDir = -xDir
	}
	if fxBreakupMode&fxBreakupModeLower != 0 {
		yDir = -yDir
	}

	chrBuf := chr.Pix
	buffer := dst.Pix
	mskBuf := e.BreakupCellforms
	maxCellX := (e.ScreenWidth + fxBreakupCellWidth - 1) / fxBreakupCellWidth

	for n := 0; n < fxBreakupNumCells; n++ {
		cell := &e.BreakupCells[n]
		rect := Rect{
			X: cell.CellX * fxBreakupCellWidth,
			Y: cell.CellY * fxBreakupCellWidth,
			W: fxBreakupCellWidth,
			H: fxBreakupCellWidth,
		}
		cell.State += frameDiff
		if cell.State >= fxBreakupMoveFrames+fxBreakupStillState {
			for i := 0; i < fxBreakupCellWidth; i++ {
				for j := 0; j < fxBreakupCellWidth; j++ {
					x := rect.X + j
					y := rect.Y + i
					if x < 0 || x >= dst.W || x >= chr.W ||
						y < 0 || y >= dst.H || y >= chr.H {
						continue
					}
					if e.BreakupMask[y*fxBreakupCellWidth*maxCellX+x] {
						buffer[y*dst.W+x] = chrBuf[y*chr.W+x]
					}
				}
			}
		} else if cell.State >= fxBreakupMoveFrames {
			cell.Radius = cell.State - (fxBreakupMoveFrames * 3 / 4) + 1
			for i := 0; i < fxBreakupCellWidth; i++ {
				for j := 0; j < fxBreakupCellWidth; j++ {
					x := rect.X + j
					y := rect.Y + i
					if x < 0 || x >= dst.W || x >= chr.W ||
						y < 0 || y >= dst.H || y >= chr.H {
						continue
					}
					mskOff := fxBreakupCellWidth * cell.Radius
					if mskBuf[fxBreakupCellWidth*fxBreakupCellForms*i+mskOff+j] &&
						e.BreakupMask[y*fxBreakupCellWidth*maxCellX+x] {
						buffer[y*dst.W+x] = chrBuf[y*chr.W+x]
					}
				}
			}
		} else if cell.State >= 0 {
			state := cell.State
			dispX := xDir * fxBreakupDispX[cell.Dir] * (state - fxBreakupMoveFrames)
			dispY := yDir * fxBreakupDispY[cell.Dir] * (fxBreakupMoveFrames - state)

			cell.Radius = 0
			if cell.State >= fxBreakupMoveFrames/2 {
				cell.Radius = (cell.State / 2) - (fxBreakupMoveFrames / 4) + 1
			}
			for i := 0; i < fxBreakupCellWidth; i++ {
				for j := 0; j < fxBreakupCellWidth; j++ {
					x := dispX + rect.X + j
					y := dispY + rect.Y + i
					if x < 0 || x >= dst.W ||
						y < 0 || y >= dst.H {
						continue
					}
					if (rect.X+j) < 0 || (rect.X+j) >= chr.W ||
						(rect.Y+i) < 0 || (rect.Y+i) >= chr.H {
						continue
					}
					mskOff := fxBreakupCellWidth * cell.Radius
					if mskBuf[fxBreakupCellWidth*fxBreakupCellForms*i+mskOff+j] &&
						e.BreakupMask[(rect.Y+i)*fxBreakupCellWidth*maxCellX+rect.X+j] {
						buffer[y*dst.W+x] = chrBuf[(rect.Y+i)*chr.W+rect.X+j]
					}
				}
			}
		}
	}
}
