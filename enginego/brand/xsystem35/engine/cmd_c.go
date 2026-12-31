// C 系列命令：cmdc.c 的忠实移植。
//
// 对应上游 src/cmdc.c，实现 CC/CS/CX/CM/CE/CD/CK/CL/CB/CF/CP/CT/CU/CV/CY/CZ。
// 绘制全部通过 e.AGS（gfx.AGS）完成；坐标、裁剪与特效参数原样传给图形层，
// 与上游 SDL 版本的调用顺序一致（先绘制，再 ags_updateArea）。
//
// 上游的 SDL_Rect 在这里是 gfx.Rect；SDL_RectEmpty 对应 Rect.Empty。
// TRACE() 调试日志省略；TRACE_UNIMPLEMENTED() 保留为 e.logInfo，因为它标记
// 的是上游自己也没有实现的特效分支，运行时能看出脚本用了什么。
//
// 两个上游全局变量在 engine.go 里没有对应字段，按 PORTING.md 的约定在本文件
// 声明（它们不是 cmdc.c 私有的，而是与 hacks.c/ecopy.c 共享）：
//   - waitcancelKey：对应 nact->waitcancel_key（取消图形等待的按键码）。
//   - daiakujiCxHack：对应 hacks.c 的 daiakuji_cx_hack（大恶司 CX 混合误差规避）。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// alpha 平面拷贝方向，对应 ags.h 的 ALPHA_DIB_COPY_TYPE。
// 数值就是上游枚举顺序，传给 gfx.AGS 的 CopyFromAlpha/CopyToAlpha。
const (
	alphaFrom16H = iota
	alphaFrom16L
	alphaFrom24R
	alphaFrom24G
	alphaFrom24B
	alphaTo16H
	alphaTo16L
	alphaTo24R
	alphaTo24G
	alphaTo24B
)

// waitcancelKey 对应 nact->waitcancel_key：可取消的图形等待被按键打断时，
// CE/CD 把该键码写进系统变量 0。上游在 ags.c/ecopy.c 的等待循环里设置它；
// 本移植的图形绘制是同步完成的，没有阻塞等待，因此它保持 0（未取消）。
var waitcancelKey int

// daiakujiCxHack 对应 hacks.c 的全局 daiakuji_cx_hack：大恶司的 CX mode 0
// 用 254 的 alpha 率强制走 SDL 的精确慢路径，避免混合结果与 CX mode 1 的
// colorkey 对不上。由 hacks 模块按游戏 ID 打开，CX 执行后清除。
var daiakujiCxHack bool

// commandCC 对应 cmdc.c 的 commandCC：画布内区间拷贝。
func (e *Engine) commandCC() {
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()

	e.AGS.CopyArea(srcX, srcY, width, height, dstX, dstY)
	e.AGS.UpdateArea(dstX, dstY, width, height)
}

// commandCS 对应 cmdc.c 的 commandCS：带 sprite 色的区间拷贝。
func (e *Engine) commandCS() {
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	sprite := e.getCaliValue()

	e.AGS.CopyAreaSP(srcX, srcY, width, height, dstX, dstY, uint32(sprite))
	e.AGS.UpdateArea(dstX, dstY, width, height)
}

// commandCX 对应 cmdc.c 的 commandCX：带特效/alpha 的区间拷贝。
func (e *Engine) commandCX() {
	mode := e.getCaliValue()
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	col := e.getCaliValue()

	switch mode {
	case 0:
		// 大恶司补丁：用 254 的 alpha 率避开 SDL SIMD 混合误差（见文件头全局变量说明）。
		if daiakujiCxHack {
			e.AGS.CopyAreaShadowWithRate(srcX, srcY, width, height, dstX, dstY, 254)
		} else {
			e.AGS.CopyAreaShadow(srcX, srcY, width, height, dstX, dstY)
		}
		e.AGS.UpdateArea(dstX, dstY, width, height)
	case 1:
		e.AGS.CopyAreaTransparent(srcX, srcY, width, height, dstX, dstY, col)
		e.AGS.UpdateArea(dstX, dstY, width, height)
	case 2:
		// col==1 取 alpha 低位，否则取高位（ags.h 枚举，见本文件常量）。
		flag := alphaTo16H
		if col == 1 {
			flag = alphaTo16L
		}
		e.AGS.CopyFromAlpha(srcX, srcY, width, height, dstX, dstY, gfx.AlphaCopyType(flag))
		e.AGS.UpdateArea(dstX, dstY, width, height)
	case 3:
		flag := alphaFrom16H
		if col == 1 {
			flag = alphaFrom16L
		}
		e.AGS.CopyToAlpha(srcX, srcY, width, height, dstX, dstY, gfx.AlphaCopyType(flag))
	case 4:
		flag := alphaTo24B
		switch col {
		case 1:
			flag = alphaTo24R
		case 2:
			flag = alphaTo24G
		}
		e.AGS.CopyFromAlpha(srcX, srcY, width, height, dstX, dstY, gfx.AlphaCopyType(flag))
		e.AGS.UpdateArea(dstX, dstY, width, height)
	case 5:
		flag := alphaFrom24B
		switch col {
		case 1:
			flag = alphaFrom24R
		case 2:
			flag = alphaFrom24G
		}
		e.AGS.CopyToAlpha(srcX, srcY, width, height, dstX, dstY, gfx.AlphaCopyType(flag))
	case 6:
		e.logInfo("CX unimplemented: mode=%d,%d,%d,%d,%d,%d,%d,%d",
			mode, srcX, srcY, width, height, dstX, dstY, col)
	}
	daiakujiCxHack = false
}

// commandCM 对应 cmdc.c 的 commandCM：缩放拷贝（可镜像）。
func (e *Engine) commandCM() {
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	srcWidth := e.getCaliValue()
	srcHeight := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	dstWidth := e.getCaliValue()
	dstHeight := e.getCaliValue()
	mirrorSw := e.getCaliValue()

	e.AGS.ScaledCopyArea(srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight, mirrorSw)
	e.AGS.UpdateArea(dstX, dstY, dstWidth, dstHeight)
}

// commandCE 对应 cmdc.c 的 commandCE：带特效的拷贝（不含 sprite 色）。
func (e *Engine) commandCE() {
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	effectSw := e.getCaliValue()
	option := e.getCaliValue()
	waitFlag := e.getCaliValue()

	// C 的 bool 形参：非 0 即可取消。
	e.runGfxWait(e.AGS.ECopyArea(srcX, srcY, width, height, dstX, dstY, effectSw, option, waitFlag != 0))

	if waitFlag == 1 {
		e.SysVar[0] = VMVar(waitcancelKey)
	}

	switch effectSw {
	case 53, 54, 1000, 1001:
		e.logInfo("CE unimplemented: %d,%d,%d,%d,%d,%d,%d,%d,%d",
			srcX, srcY, width, height, dstX, dstY, effectSw, option, waitFlag)
	}
}

// commandCD 对应 cmdc.c 的 commandCD：带特效与 sprite 色的拷贝。
func (e *Engine) commandCD() {
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	effectSw := e.getCaliValue()
	option := e.getCaliValue()
	waitFlag := e.getCaliValue()
	color := e.getCaliValue()

	e.runGfxWait(e.AGS.ESpriteCopyArea(srcX, srcY, width, height, dstX, dstY, effectSw, option, waitFlag != 0, color))

	if waitFlag == 1 {
		e.SysVar[0] = VMVar(waitcancelKey)
	}

	switch effectSw {
	case 6, 7, 8, 9, 24, 25, 26, 27, 28, 29, 30, 31, 1000, 2000, 2001:
		e.logInfo("CD unimplemented: %d,%d,%d,%d,%d,%d,%d,%d,%d,%d",
			srcX, srcY, width, height, dstX, dstY, effectSw, option, waitFlag, color)
	}
}

// commandCK 对应 cmdc.c 的 commandCK：调色板/颜色区域操作。
// 注意第一个参数是原始字节 sl_getc，不是 cali 表达式。
func (e *Engine) commandCK() {
	no := int(e.slGetc())
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	d1 := e.getCaliValue()
	d2 := e.getCaliValue()
	d3 := e.getCaliValue()
	d4 := e.getCaliValue()

	switch no {
	case 1:
		e.AGS.WrapColor(x, y, width, height, d1, d2)
	case 2:
		e.logInfo("CK unimplemented: %d,%d,%d,%d,%d,%d,%d,%d,%d",
			no, x, y, width, height, d1, d2, d3, d4)
	case 3: // 来自 T2
		e.AGS.ChangeColorArea(x, y, width, height, d1, d2, d3)
	default:
		e.logWarning("Unknown CK Command %d", no)
	}
	e.AGS.UpdateArea(x, y, width, height)
}

// commandCL 对应 cmdc.c 的 commandCL：画线段。
func (e *Engine) commandCL() {
	x0 := e.getCaliValue()
	y0 := e.getCaliValue()
	x1 := e.getCaliValue()
	y1 := e.getCaliValue()
	color := e.getCaliValue()

	e.AGS.DrawLine(x0, y0, x1, y1, e.AGS.PalettePixel(uint32(color)))

	// 更新区域是线段的外接矩形；abs 手写展开以免引入包级辅助函数。
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	e.AGS.UpdateArea(min(x0, x1), min(y0, y1), dx+1, dy+1)
}

// commandCB 对应 cmdc.c 的 commandCB：画矩形边框。
func (e *Engine) commandCB() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	color := e.getCaliValue()

	e.AGS.DrawRectangle(x, y, width, height, e.AGS.PalettePixel(uint32(color)))
	e.AGS.UpdateArea(x, y, width, height)
}

// commandCF 对应 cmdc.c 的 commandCF：填充矩形。
func (e *Engine) commandCF() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	color := e.getCaliValue()

	e.AGS.FillRectangle(x, y, width, height, e.AGS.PalettePixel(uint32(color)))
	e.AGS.UpdateArea(x, y, width, height)
}

// commandCP 对应 cmdc.c 的 commandCP：种子填充并刷新被填充的外接矩形。
func (e *Engine) commandCP() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	color := e.getCaliValue()

	rec := e.AGS.FloodFill(x, y, color)
	if !rec.Empty() {
		e.AGS.UpdateArea(rec.X, rec.Y, rec.W, rec.H)
	}
}

// commandCT 对应 cmdc.c 的 commandCT：读取 (x,y) 的 alpha 值到变量。
func (e *Engine) commandCT() {
	v := e.getCaliVariable()
	x := e.getCaliValue()
	y := e.getCaliValue()

	if v == nil {
		e.logWarning("commandCT(): variable is NULL")
		return
	}
	*v = e.AGS.AlphaGetPixel(x, y)
}

// commandCU 对应 cmdc.c 的 commandCU：矩形内 alpha 低于 border 的改成 set。
func (e *Engine) commandCU() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	border := e.getCaliValue()
	set := e.getCaliValue()

	e.AGS.AlphaLowercut(x, y, width, height, border, set)
}

// commandCV 对应 cmdc.c 的 commandCV：矩形内 alpha 高于 border 的改成 set。
func (e *Engine) commandCV() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	border := e.getCaliValue()
	set := e.getCaliValue()

	e.AGS.AlphaUppercut(x, y, width, height, border, set)
}

// commandCY 对应 cmdc.c 的 commandCY：把矩形内 alpha 全部设为 lv。
func (e *Engine) commandCY() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	lv := e.getCaliValue()

	e.AGS.AlphaSetLevel(x, y, w, h, lv)
}

// commandCZ 对应 cmdc.c 的 commandCZ：alpha 平面的区间拷贝。
func (e *Engine) commandCZ() {
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	e.getCaliValue() // op：上游只用于 TRACE，但必须消费剧本字节

	e.AGS.AlphaCopyArea(sx, sy, w, h, dx, dy)
}
