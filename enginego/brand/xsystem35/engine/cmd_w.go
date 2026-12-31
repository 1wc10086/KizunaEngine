// W 系列命令：cmdw.c 的忠实移植。
//
// 对应上游 src/cmdw.c：
//   - WW 设置世界（画布）尺寸与色深；
//   - WV 设置 view area 并整屏刷新；
//   - WZ 开关 expose 标志；sw==1 时 8bpp 下强制调色板更新并整屏刷新；
//   - WX 打开 expose 并局部刷新。
//
// gfx.AGS 负责视口变更以及独立窗口纹理的局部、整屏同步。
package engine

// commandWW 对应 cmdw.c 的 commandWW：设置世界尺寸与色深。
func (e *Engine) commandWW() {
	xSize := e.getCaliValue()
	ySize := e.getCaliValue()
	color := e.getCaliValue()

	e.AGS.SetWorldSize(xSize, ySize, color)
}

// commandWV 对应 cmdw.c 的 commandWV：设置 view area 并整屏刷新。
func (e *Engine) commandWV() {
	startX := e.getCaliValue()
	startY := e.getCaliValue()
	sizeX := e.getCaliValue()
	sizeY := e.getCaliValue()

	e.AGS.SetViewArea(startX, startY, sizeX, sizeY)
	e.AGS.UpdateFull()
}

// commandWZ 对应 cmdw.c 的 commandWZ：开关 expose。
//
// p1==0 且 sw==1 时上游额外做两件事：8bpp 下标记调色板已变（否则调色板
// 更新可能被跳过），并整屏刷新。p1==1 只改开关，不刷新。
func (e *Engine) commandWZ() {
	p1 := int(e.slGetc())
	sw := e.getCaliValue()

	switch p1 {
	case 0:
		e.AGS.SetExposeSwitch(sw != 0)
		if sw == 1 {
			if e.AGS.WorldDepth == 8 {
				e.AGS.PalChanged = true
			}
			e.AGS.UpdateFull()
		}
	case 1:
		e.AGS.SetExposeSwitch(sw != 0)
	}
}

// commandWX 对应 cmdw.c 的 commandWX：打开 expose 并局部刷新一块区域。
func (e *Engine) commandWX() {
	x0 := e.getCaliValue()
	y0 := e.getCaliValue()
	cx := e.getCaliValue()
	cy := e.getCaliValue()

	e.AGS.SetExposeSwitch(true)
	e.AGS.UpdateArea(x0, y0, cx, cy)
}
