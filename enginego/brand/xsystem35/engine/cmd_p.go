// P 系列命令：cmdp.c 的忠实移植。
//
// 对应上游 src/cmdp.c，实现 PN/PF/PW/PS/PG/PP/PC/PD/PT0/PT1/PT2。
//
// CG 的载入策略状态在 cg.go 的 cgState 里（e.cg.fflg / e.cg.bright）：
// PC/PD 直接改它，CGLoad 读同一份，避免两个副本各看各的。
//
// 图形调用走 e.AGS（gfx 包）：FadeIn/FadeOut/WhiteIn/WhiteOut/SetPalette/
// SetPaletteToSystem/GetPixel。上游 ags_getPixel 填充 PixelColor{r,g,b,index}；
// 本移植的 gfx.GetPixel 返回原始像素值，这里按上游规则展开：8bpp 只填 index，
// 其余深度用 gfx.RGB 填 r/g/b。
//
// PF/PW 的可取消等待由 gfx 的 fade 循环完成；本移植的绘制是同步的，所以
// nact->waitcancel_key 保持 0（与 cmd_c.go 的 CE/CD 处理一致）。
//
// TRACE() 调试日志省略；PN 在上游就是 “absolete” 的空实现，这里只消费参数
// 并记录日志。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// commandPN 对应 cmdp.c 的 commandPN：上游已废弃，只读取一个参数。
func (e *Engine) commandPN() {
	num := e.getCaliValue()

	e.logInfo("PN unimplemented: %d", num)
}

// commandPF 对应 cmdp.c 的 commandPF：黑场淡入/淡出。
//
// p1：0=淡入，1=淡出，2=淡入后等待，3=淡出后等待。等待时把取消键码写进
// 系统变量 0（上游 nact->waitcancel_key）。
func (e *Engine) commandPF() {
	p1 := int(e.slGetc())
	num := e.getCaliValue()

	cancelEnabled := false
	if p1 == 2 || p1 == 3 {
		cancelEnabled = e.getCaliValue() != 0
	}
	switch p1 {
	case 0:
		e.runGfxWait(e.AGS.FadeIn(num, cancelEnabled))
	case 2:
		e.runGfxWait(e.AGS.FadeIn(num, cancelEnabled))
		e.SysVar[0] = VMVar(waitcancelKey)
	case 1:
		e.runGfxWait(e.AGS.FadeOut(num, cancelEnabled))
	case 3:
		e.runGfxWait(e.AGS.FadeOut(num, cancelEnabled))
		e.SysVar[0] = VMVar(waitcancelKey)
	}
}

// commandPW 对应 cmdp.c 的 commandPW：白场淡入/淡出，参数语义同 PF。
func (e *Engine) commandPW() {
	p1 := int(e.slGetc())
	num := e.getCaliValue()

	cancelEnabled := false
	if p1 == 2 || p1 == 3 {
		cancelEnabled = e.getCaliValue() != 0
	}
	switch p1 {
	case 0:
		e.runGfxWait(e.AGS.WhiteIn(num, cancelEnabled))
	case 2:
		e.runGfxWait(e.AGS.WhiteIn(num, cancelEnabled))
		e.SysVar[0] = VMVar(waitcancelKey)
	case 1:
		e.runGfxWait(e.AGS.WhiteOut(num, cancelEnabled))
	case 3:
		e.runGfxWait(e.AGS.WhiteOut(num, cancelEnabled))
		e.SysVar[0] = VMVar(waitcancelKey)
	}
}

// commandPS 对应 cmdp.c 的 commandPS：设置一个调色板项并立即应用到系统。
func (e *Engine) commandPS() {
	plane := e.getCaliValue()
	red := e.getCaliValue()
	green := e.getCaliValue()
	blue := e.getCaliValue()

	e.AGS.SetPalette(plane, red, green, blue)
	e.AGS.SetPaletteToSystem(plane, 1)
}

// commandPG 对应 cmdp.c 的 commandPG：把调色板 num1 起的 num2 项
// （每项 r,g,b 三个变量）写进变量数组。
func (e *Engine) commandPG() {
	var ref VarRef
	e.getCaliArray(&ref)
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for i := 0; i < num2; i++ {
		if v == nil {
			e.logWarning("PG: variable is NULL")
			break
		}
		var c gfx.Color
		if idx := num1 + i; idx >= 0 && idx < len(e.AGS.Pal) {
			c = e.AGS.Pal[idx]
		}
		// 上游越界读调色板是未定义行为；这里越界项按黑色写出，
		// 变量序列照常推进。
		*v = VMVar(c.R)
		v = e.cmdNStep(&ref)
		if v == nil {
			break
		}
		*v = VMVar(c.G)
		v = e.cmdNStep(&ref)
		if v == nil {
			break
		}
		*v = VMVar(c.B)
		v = e.cmdNStep(&ref)
	}
}

// commandPP 对应 cmdp.c 的 commandPP：从变量数组读 num2 组 r,g,b 写进
// 调色板 num1 起的 num2 项，然后整体应用到系统。
func (e *Engine) commandPP() {
	var ref VarRef
	e.getCaliArray(&ref)
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for i := 0; i < num2; i++ {
		if v == nil {
			e.logWarning("PP: variable is NULL")
			break
		}
		r := int(*v)
		v = e.cmdNStep(&ref)
		g := 0
		if v != nil {
			g = int(*v)
			v = e.cmdNStep(&ref)
		}
		b := 0
		if v != nil {
			b = int(*v)
			v = e.cmdNStep(&ref)
		}
		e.AGS.SetPalette(num1+i, r, g, b)
	}
	e.AGS.SetPaletteToSystem(num1, num2)
}

// commandPC 对应 cmdp.c 的 commandPC：设置 CG 处理开关位。
func (e *Engine) commandPC() {
	num := e.getCaliValue()

	e.cg.fflg = num
}

// commandPD 对应 cmdp.c 的 commandPD：设置 CG 展开明度。
func (e *Engine) commandPD() {
	num := e.getCaliValue()

	e.cg.bright = num
}

// commandPT0 对应 cmdp.c 的 commandPT0：读取 (x,y) 的调色板下标。
//
// 上游 PixelColor.index 只在 8bpp 表面被填充；其它深度读的是未初始化的
// 栈值（未定义行为），这里确定为 0。
func (e *Engine) commandPT0() {
	v := e.getCaliVariable()
	x := e.getCaliValue()
	y := e.getCaliValue()

	pixel := e.AGS.GetPixel(x, y)
	index := 0
	if e.AGS.WorldDepth == 8 {
		index = int(pixel)
	}
	if v != nil {
		*v = VMVar(index)
	} else {
		e.logWarning("PT0: variable is NULL")
	}
}

// commandPT1 对应 cmdp.c 的 commandPT1：读取 (x,y) 的 r,g,b 分量。
//
// 与上游一样，8bpp 时 ags_getPixel 不填 r/g/b（未定义行为），这里写 0。
func (e *Engine) commandPT1() {
	rVar := e.getCaliVariable()
	gVar := e.getCaliVariable()
	bVar := e.getCaliVariable()
	x := e.getCaliValue()
	y := e.getCaliValue()

	pixel := e.AGS.GetPixel(x, y)
	var r, g, b uint8
	if e.AGS.WorldDepth != 8 {
		r, g, b = gfx.RGB(pixel, e.AGS.WorldDepth, &e.AGS.Pal)
	}
	if rVar != nil {
		*rVar = VMVar(r)
	}
	if gVar != nil {
		*gVar = VMVar(g)
	}
	if bVar != nil {
		*bVar = VMVar(b)
	}
}

// commandPT2 对应 cmdp.c 的 commandPT2：把 (x,y) 的颜色打包成 15/16 位
// 高低两字节写进两个变量。
func (e *Engine) commandPT2() {
	hiVar := e.getCaliVariable()
	lowVar := e.getCaliVariable()
	x := e.getCaliValue()
	y := e.getCaliValue()

	pixel := e.AGS.GetPixel(x, y)
	r := 0
	if e.AGS.WorldDepth != 8 {
		cr, _, _ := gfx.RGB(pixel, e.AGS.WorldDepth, &e.AGS.Pal)
		r = int(cr)
	}
	// 上游原样的 bug：r = cell.r; g = cell.r; b = cell.r;（三个都用 r）。
	// 必须保留，否则打包出的颜色与原版不同。
	g := r
	b := r

	pic := (r & 0xf8) | ((g & 0xfc) << 3) | (b >> 3)

	if hiVar != nil {
		*hiVar = VMVar(pic >> 8)
	}
	if lowVar != nil {
		*lowVar = VMVar(pic & 0xff)
	}
}
