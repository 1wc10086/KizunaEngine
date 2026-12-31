// B 系列命令：cmdb.c 的忠实移植。
//
// 对应上游 src/cmdb.c，实现 B0/B1/B2/B3/B4、B10..B14、B21..B24、B31..B34。
// 窗口状态直接读写 Engine.Msg / Engine.Sel（对应 nact->msg / nact->sel）；
// 上游的 nact->xxx.win 指针由 WinNo 派生（msgWin/selWin），不单独保存。
//
// 注意事项：
//   - 参数读取顺序严格按上游：先 getCaliValue，再 getCaliVariable，
//     剧本游标推进量是存档兼容的一部分。
//   - vmvar_t 是 uint16，写回变量时显式截断成 VMVar（Go 不会自动截断）。
//   - B31..B34 上游用剧本给的窗口号直接索引窗口数组，越界是未定义行为；
//     这里补一个范围检查并告警，避免 Go 数组越界 panic。
//
// TRACE() 只是上游调试构建的日志，不影响命令语义，本移植省略。
package engine

// commandB0 对应 cmdb.c 的 commandB0：清空消息窗口。
func (e *Engine) commandB0() {
	num := e.getCaliValue()

	switch num {
	case 0:
		e.msgNextPage(true)
	case 1:
		e.msgNextPage(false)
	default:
		// 上游 default 分支什么也不做。
	}
}

// commandB1 对应 cmdb.c 的 commandB1：设置选择肢窗口的几何与是否保存背景。
func (e *Engine) commandB1() {
	num := e.getCaliValue()
	x1 := e.getCaliValue()
	y1 := e.getCaliValue()
	x2 := e.getCaliValue()
	y2 := e.getCaliValue()
	v := e.getCaliValue()

	if num < 0 || num >= selWinMax {
		e.logWarning("commandB1(): Window number is out of range %d", num)
		return
	}
	win := &e.Sel.WinInfo[num]
	win.X = x1
	win.Y = y1
	win.Width = x2
	win.Height = y2
	win.Save = v != 0
}

// commandB2 对应 cmdb.c 的 commandB2：切换当前选择肢窗口并设置边框样式。
func (e *Engine) commandB2() {
	num := e.getCaliValue()
	w := e.getCaliValue()
	c1 := e.getCaliValue()
	c2 := e.getCaliValue()
	c3 := e.getCaliValue()
	dot := e.getCaliValue()

	if num < 0 || num >= selWinMax {
		e.logWarning("commandB2(): Window number is out of range %d", num)
		return
	}

	e.Sel.WinNo = num
	e.Sel.WindowFrameType = w
	e.Sel.FrameCgNoTop = c1
	e.Sel.FrameCgNoMid = c2
	e.Sel.FrameCgNoBot = c3
	// 上游三元表达式：无边框/线框用固定值，CG 边框用剧本给的 dot。
	switch w {
	case 0:
		e.Sel.FrameDot = 0
	case 1:
		e.Sel.FrameDot = 8
	default:
		e.Sel.FrameDot = dot
	}
}

// commandB3 对应 cmdb.c 的 commandB3：设置消息窗口的几何与是否保存背景。
func (e *Engine) commandB3() {
	num := e.getCaliValue()
	x1 := e.getCaliValue()
	y1 := e.getCaliValue()
	x2 := e.getCaliValue()
	y2 := e.getCaliValue()
	v := e.getCaliValue()

	if num < 0 || num >= msgWinMax {
		e.logWarning("commandB3(): Window number is out of range %d", num)
		return
	}
	win := &e.Msg.WinInfo[num]
	win.X = x1
	win.Y = y1
	win.Width = x2
	win.Height = y2
	win.Save = v != 0
}

// commandB4 对应 cmdb.c 的 commandB4：切换当前消息窗口并打开它。
func (e *Engine) commandB4() {
	num := e.getCaliValue()
	w := e.getCaliValue()
	c1 := e.getCaliValue()
	c2 := e.getCaliValue()
	n := e.getCaliValue()
	m := e.getCaliValue()

	if num < 0 || num >= msgWinMax {
		e.logWarning("commandB4(): Window number is out of range %d", num)
		return
	}

	e.Msg.WinNo = num
	e.msgOpenWindow(w, c1, c2, n, m)
}

// commandB10 对应 cmdb.c 的 commandB10：把消息输出位置写进两个变量。
func (e *Engine) commandB10() {
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	x, y := e.msgGetMessageLocation()
	if xVar != nil {
		*xVar = VMVar(x)
	}
	if yVar != nil {
		*yVar = VMVar(y)
	}
}

// commandB11 对应 cmdb.c 的 commandB11：取当前选择肢/消息窗口号。
func (e *Engine) commandB11() {
	selNoVar := e.getCaliVariable()
	msgNoVar := e.getCaliVariable()

	if selNoVar != nil {
		*selNoVar = VMVar(e.Sel.WinNo)
	}
	if msgNoVar != nil {
		*msgNoVar = VMVar(e.Msg.WinNo)
	}
}

// commandB12 对应 cmdb.c 的 commandB12：已登记的选择肢元素数量。
func (e *Engine) commandB12() {
	v := e.getCaliVariable()

	if v != nil {
		*v = VMVar(e.selGetRegisteredElementNumber())
	}
}

// commandB13 对应 cmdb.c 的 commandB13：已登记元素的最大宽度。
func (e *Engine) commandB13() {
	v := e.getCaliVariable()

	if v != nil {
		*v = VMVar(e.selGetRegisteredElementWidth())
	}
}

// commandB14 对应 cmdb.c 的 commandB14：已登记元素的字符串长度（字节）。
func (e *Engine) commandB14() {
	v := e.getCaliVariable()

	if v != nil {
		*v = VMVar(e.selGetRegisteredElementStrLen())
	}
}

// commandB21 对应 cmdb.c 的 commandB21：当前选择肢窗口的左上角。
func (e *Engine) commandB21() {
	e.getCaliValue() // no：上游只用于 TRACE，但必须消费剧本字节
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	win := e.selWin()
	if xVar != nil {
		*xVar = VMVar(win.X)
	}
	if yVar != nil {
		*yVar = VMVar(win.Y)
	}
}

// commandB22 对应 cmdb.c 的 commandB22：当前选择肢窗口的宽高。
func (e *Engine) commandB22() {
	e.getCaliValue() // no：只用于 TRACE
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	win := e.selWin()
	if xVar != nil {
		*xVar = VMVar(win.Width)
	}
	if yVar != nil {
		*yVar = VMVar(win.Height)
	}
}

// commandB23 对应 cmdb.c 的 commandB23：当前消息窗口的左上角。
func (e *Engine) commandB23() {
	e.getCaliValue() // no：只用于 TRACE
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	win := e.msgWin()
	if xVar != nil {
		*xVar = VMVar(win.X)
	}
	if yVar != nil {
		*yVar = VMVar(win.Y)
	}
}

// commandB24 对应 cmdb.c 的 commandB24：当前消息窗口的宽高。
func (e *Engine) commandB24() {
	e.getCaliValue() // no：只用于 TRACE
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	win := e.msgWin()
	if xVar != nil {
		*xVar = VMVar(win.Width)
	}
	if yVar != nil {
		*yVar = VMVar(win.Height)
	}
}

// commandB31 对应 cmdb.c 的 commandB31：指定选择肢窗口的左上角。
func (e *Engine) commandB31() {
	no := e.getCaliValue()
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	if no < 0 || no >= selWinMax {
		e.logWarning("commandB31(): Window number is out of range %d", no)
		return
	}
	win := &e.Sel.WinInfo[no]
	if xVar != nil {
		*xVar = VMVar(win.X)
	}
	if yVar != nil {
		*yVar = VMVar(win.Y)
	}
}

// commandB32 对应 cmdb.c 的 commandB32：指定选择肢窗口的宽高。
func (e *Engine) commandB32() {
	no := e.getCaliValue()
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	if no < 0 || no >= selWinMax {
		e.logWarning("commandB32(): Window number is out of range %d", no)
		return
	}
	win := &e.Sel.WinInfo[no]
	if xVar != nil {
		*xVar = VMVar(win.Width)
	}
	if yVar != nil {
		*yVar = VMVar(win.Height)
	}
}

// commandB33 对应 cmdb.c 的 commandB33：指定消息窗口的左上角。
func (e *Engine) commandB33() {
	no := e.getCaliValue()
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	if no < 0 || no >= msgWinMax {
		e.logWarning("commandB33(): Window number is out of range %d", no)
		return
	}
	win := &e.Msg.WinInfo[no]
	if xVar != nil {
		*xVar = VMVar(win.X)
	}
	if yVar != nil {
		*yVar = VMVar(win.Y)
	}
}

// commandB34 对应 cmdb.c 的 commandB34：指定消息窗口的宽高。
func (e *Engine) commandB34() {
	no := e.getCaliValue()
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	if no < 0 || no >= msgWinMax {
		e.logWarning("commandB34(): Window number is out of range %d", no)
		return
	}
	win := &e.Msg.WinInfo[no]
	if xVar != nil {
		*xVar = VMVar(win.Width)
	}
	if yVar != nil {
		*yVar = VMVar(win.Height)
	}
}
