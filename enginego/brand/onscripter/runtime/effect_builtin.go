// 本文件是 ONScripter_effect_cascade.cpp 与 ONScripter_effect_trig.cpp 的移植：
// cascade.dll、trvswave.dll、whirl.dll 三个内建 DLL 效果，以及 trig 查表。
// 只保留标量参考实现，原版的 SIMD/OMP 变体都省略。
package runtime

import "math"

// 原版 trig 表常量。
const (
	fxbTrigTableSize = 256
	fxbTrigFactor    = 16384
)

// fxbBlit 对应 SDL_BlitSurface：把 src 的 srcRect 拷到 dst 的 dstRect。
// 目标越界时按 SDL 语义裁剪；原版这些 blit 都不做像素混合。
func fxbBlit(src *Surface, srcRect Rect, dst *Surface, dstRect Rect) {
	if src == nil || dst == nil {
		return
	}
	clip := Rect{X: 0, Y: 0, W: dst.W, H: dst.H}
	var clipped Rect
	if doClipping(&dstRect, clip, &clipped) != 0 {
		return
	}
	srcRect.X += clipped.X
	srcRect.Y += clipped.Y
	srcRect.W = clipped.W
	srcRect.H = clipped.H
	dst.CopyFrom(src, srcRect, dstRect.X, dstRect.Y)
}

// BuildSinTable 对应 ONScripter::buildSinTable。
func (e *Engine) BuildSinTable() {
	if e.SinTable != nil {
		return
	}
	// 整数三角表，按 TRIG_FACTOR 放大。
	e.SinTable = make([]int, fxbTrigTableSize)
	for i := 0; i < fxbTrigTableSize; i++ {
		e.SinTable[i] = int(math.Sin(float64(i)*math.Pi*2/fxbTrigTableSize) * fxbTrigFactor)
	}
}

// BuildCosTable 对应 ONScripter::buildCosTable。
func (e *Engine) BuildCosTable() {
	if e.CosTable != nil {
		return
	}
	// 整数三角表，按 TRIG_FACTOR 放大。
	e.CosTable = make([]int, fxbTrigTableSize)
	for i := 0; i < fxbTrigTableSize; i++ {
		e.CosTable[i] = int(math.Cos(float64(i)*math.Pi*2/fxbTrigTableSize) * fxbTrigFactor)
	}
}

// BuildWhirlTable 对应 ONScripter::buildWhirlTable。
func (e *Engine) BuildWhirlTable() {
	if e.WhirlTable != nil {
		return
	}
	w, h := e.ScreenWidth, e.ScreenHeight
	e.WhirlTable = make([]int, h*w)
	centerX, centerY := w/2, h/2
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			x := j - centerX
			y := i - centerY
			// 实际坐标是 x+0.5、y+0.5，故为 x^2+x+0.25 + y^2+y+0.25。
			e.WhirlTable[i*w+j] = int(math.Sqrt(float64(x*x+x+y*y+y)+0.5) * 4)
		}
	}
}

// EffectCascade 对应 ONScripter::effectCascade（cascade.dll）。
func (e *Engine) EffectCascade(params string, duration int) {
	const (
		// cascade 的常量
		cascadeDir   = 1
		cascadeLR    = 2
		cascadeUp    = 0
		cascadeDown  = 1
		cascadeLeft  = 2
		cascadeRight = 3
		cascadeCross = 4
		cascadeIn    = 8
	)

	mode := cascadeLeft
	if len(params) > 0 {
		switch params[0] {
		case 'u':
			mode = cascadeUp
		case 'd':
			mode = cascadeDown
		case 'r':
			mode = cascadeRight
		}
	}
	if len(params) > 1 {
		if params[1] == 'i' {
			mode |= cascadeIn
		} else if params[1] == 'x' {
			mode |= cascadeIn | cascadeCross
		}
	}

	var srcSurface, dstSurface *Surface
	if mode&cascadeIn != 0 {
		srcSurface = e.EffectDstSurface
	} else {
		srcSurface = e.EffectSrcSurface
	}
	if mode&cascadeCross != 0 {
		dstSurface = e.EffectTmpSurface
	} else {
		dstSurface = e.AccumulationSurface
	}

	if e.EffectCounter == 0 {
		e.EffectTmp = 0
	}

	srcRect := Rect{X: 0, Y: 0, W: e.ScreenWidth, H: e.ScreenHeight}
	dstRect := Rect{X: 0, Y: 0, W: e.ScreenWidth, H: e.ScreenHeight}
	var width, start, end int

	if mode&cascadeLR != 0 {
		// 左右移动
		width = e.ScreenWidth * e.EffectCounter / duration
		if mode&cascadeIn == 0 {
			width = e.ScreenWidth - width
		}

		srcRect.Y, dstRect.Y = 0, 0
		srcRect.H, dstRect.H = e.ScreenHeight, e.ScreenHeight
		srcRect.W, dstRect.W = 1, 1
		if mode&cascadeCross != 0 && width > 0 {
			// 需要把 src 级联出去
			if mode&cascadeDir != 0 {
				// 向右
				start, end = 0, width
				dstRect.X = end
			} else {
				// 向左
				start, end = e.ScreenWidth-width, e.ScreenWidth
				dstRect.X = start
			}
			srcRect.X = 0
			fxbBlit(e.EffectSrcSurface, dstRect, e.AccumulationSurface, srcRect)
			for i := start; i < end; i++ {
				dstRect.X = i
				fxbBlit(e.AccumulationSurface, srcRect, e.EffectSrcSurface, dstRect)
			}
		}
		if mode&cascadeDir != 0 {
			// 向右
			start, end = width, e.ScreenWidth
			srcRect.X = start
		} else {
			// 向左
			start, end = 0, e.ScreenWidth-width
			srcRect.X = end
		}
		for i := start; i < end; i++ {
			dstRect.X = i
			fxbBlit(srcSurface, srcRect, dstSurface, dstRect)
		}
		if mode&cascadeIn != 0 && width > 0 {
			if mode&cascadeDir != 0 {
				srcRect.X = e.EffectTmp
			} else {
				srcRect.X = e.ScreenWidth - width
			}
			dstRect.X = srcRect.X
			srcRect.W, dstRect.W = width-e.EffectTmp, width-e.EffectTmp
			fxbBlit(srcSurface, srcRect, dstSurface, dstRect)
			e.EffectTmp = width
		}
	} else {
		// 上下移动
		width = e.ScreenHeight * e.EffectCounter / duration
		if mode&cascadeIn == 0 {
			width = e.ScreenHeight - width
		}

		srcRect.X, dstRect.X = 0, 0
		srcRect.H, dstRect.H = 1, 1
		srcRect.W, dstRect.W = e.ScreenWidth, e.ScreenWidth
		if mode&cascadeCross != 0 && width > 0 {
			// 需要把 src 级联出去
			if mode&cascadeDir != 0 {
				// 向下
				start, end = 0, width
				dstRect.Y = end
			} else {
				// 向上
				start, end = e.ScreenHeight-width, e.ScreenHeight
				dstRect.Y = start
			}
			srcRect.Y = 0
			fxbBlit(e.EffectSrcSurface, dstRect, e.AccumulationSurface, srcRect)
			for i := start; i < end; i++ {
				dstRect.Y = i
				fxbBlit(e.AccumulationSurface, srcRect, e.EffectSrcSurface, dstRect)
			}
		}
		if mode&cascadeDir != 0 {
			// 向下
			start, end = width, e.ScreenHeight
			srcRect.Y = start
		} else {
			// 向上
			start, end = 0, e.ScreenHeight-width
			srcRect.Y = end
		}
		for i := start; i < end; i++ {
			dstRect.Y = i
			fxbBlit(srcSurface, srcRect, dstSurface, dstRect)
		}
		if mode&cascadeIn != 0 && width > 0 {
			if mode&cascadeDir != 0 {
				srcRect.Y = e.EffectTmp
			} else {
				srcRect.Y = e.ScreenHeight - width
			}
			dstRect.Y = srcRect.Y
			srcRect.H, dstRect.H = width-e.EffectTmp, width-e.EffectTmp
			fxbBlit(srcSurface, srcRect, dstSurface, dstRect)
			e.EffectTmp = width
		}
	}

	if mode&cascadeCross != 0 {
		// 交叉淡化
		width = 256 * e.EffectCounter / duration
		e.AlphaBlend(nil, AlphaBlendConst, width, &e.DirtyRect.BoundingBox, nil, dstSurface)
	}
}

// EffectTrvswave 对应 ONScripter::effectTrvswave（trvswave.dll）。
func (e *Engine) EffectTrvswave(params string, duration int) {
	const (
		// trvswave 的常量
		trvswaveAmplitude  = 9
		trvswaveWvlenEnd   = 32
		trvswaveWvlenStart = 256
	)

	srcRect := Rect{X: 0, Y: 0, W: e.ScreenWidth, H: 1}
	dstRect := Rect{X: 0, Y: 0, W: e.ScreenWidth, H: 1}
	yOffset := -e.ScreenHeight / 2
	width := 256 * e.EffectCounter / duration
	e.AlphaBlend(nil, AlphaBlendConst, width, &e.DirtyRect.BoundingBox, nil, nil, e.EffectTmpSurface)

	var ampl, wvlen int
	if e.EffectCounter*2 < duration {
		ampl = trvswaveAmplitude * 2 * e.EffectCounter / duration
		wvlen = int(int16(1.0 / (((1.0/trvswaveWvlenEnd - 1.0/trvswaveWvlenStart) * 2 * float64(e.EffectCounter) / float64(duration)) + (1.0 / trvswaveWvlenStart))))
	} else {
		ampl = trvswaveAmplitude * 2 * (duration - e.EffectCounter) / duration
		wvlen = int(int16(1.0 / (((1.0/trvswaveWvlenEnd - 1.0/trvswaveWvlenStart) * 2 * float64(duration-e.EffectCounter) / float64(duration)) + (1.0 / trvswaveWvlenStart))))
	}

	e.AccumulationSurface.Fill(0xff000000)
	for i := 0; i < e.ScreenHeight; i++ {
		theta := fxbTrigTableSize * yOffset / wvlen
		for theta < 0 {
			theta += fxbTrigTableSize
		}
		theta %= fxbTrigTableSize
		dstRect.X = int(int16(ampl * e.SinTable[theta] / fxbTrigFactor))
		fxbBlit(e.EffectTmpSurface, srcRect, e.AccumulationSurface, dstRect)
		srcRect.Y++
		dstRect.Y++
		yOffset++
	}
}

// EffectWhirl 对应 ONScripter::effectWhirl（whirl.dll）。
func (e *Engine) EffectWhirl(params string, duration int) {
	direction := 1
	if len(params) > 0 && params[0] == 'r' {
		direction = -1
	}

	t := (e.EffectCounter * (fxbTrigTableSize / 4) / duration) % fxbTrigTableSize
	radAmp := (e.SinTable[t] + e.CosTable[t] - fxbTrigFactor) * (fxbTrigTableSize / 2) / fxbTrigFactor
	radBase := ((fxbTrigFactor - e.CosTable[t]) * fxbTrigTableSize / fxbTrigFactor) + radAmp

	width := 256 * e.EffectCounter / duration
	e.AlphaBlend(nil, AlphaBlendConst, width, &e.DirtyRect.BoundingBox, nil, nil, e.EffectTmpSurface)

	srcBuffer := e.EffectTmpSurface.Pix
	dstBuffer := e.AccumulationSurface.Pix
	whirlBuffer := e.WhirlTable
	centerX, centerY := e.ScreenWidth/2, e.ScreenHeight/2

	for i := 0; i < e.ScreenHeight; i++ {
		for j := 0; j < e.ScreenWidth; j++ {
			ii, jj := i, j
			x := j - centerX
			y := i - centerY
			// 旋转因子
			theta := whirlBuffer[i*e.ScreenWidth+j]
			for theta < 0 {
				theta += fxbTrigTableSize
			}
			theta %= fxbTrigTableSize
			theta = ((radAmp * e.SinTable[theta] / fxbTrigFactor) + radBase) * direction

			// 执行旋转
			for theta < 0 {
				theta += fxbTrigTableSize
			}
			theta %= fxbTrigTableSize
			// 以 x+0.5、y+0.5 为中心，故用 (2x+1)/2。
			jj = (((x+x+1)*e.CosTable[theta]-(y+y+1)*e.SinTable[theta])/fxbTrigFactor-1)/2 + centerX
			ii = (((x+x+1)*e.SinTable[theta]+(y+y+1)*e.CosTable[theta])/fxbTrigFactor-1)/2 + centerY
			if jj < 0 {
				jj = 0
			}
			if jj >= e.ScreenWidth {
				jj = e.ScreenWidth - 1
			}
			if ii < 0 {
				ii = 0
			}
			if ii >= e.ScreenHeight {
				ii = e.ScreenHeight - 1
			}

			// 写入目标像素
			dstBuffer[i*e.ScreenWidth+j] = srcBuffer[e.ScreenWidth*ii+jj]
		}
	}
}
