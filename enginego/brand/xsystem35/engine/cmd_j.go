// J 系列命令：cmdj.c 的忠实移植。
//
// 对应上游 src/cmdj.c，实现 J0..J4：设置 CG 的显示位置策略。
// CG 的加载、缓存与绘制属于图形层（cg.c 的移植在 gfx 包），位置策略状态也由
// gfx.CGSetDisplayLocation 统一保存；本文件只按上游顺序读出剧本参数并转发，
// 不另存一份状态，避免与真正的绘制代码各看各的副本。
//
// 策略值对应 cg.h 的 CG_WHERETODISP：
//
//	OFFSET_NOMOVE     = 0  使用 CG 数据自带的位置
//	OFFSET_ABSOLUTE_GC= 1  绝对位置，只作用一次
//	OFFSET_ABSOLUTE_JC= 2  绝对位置，持续到 J4
//	OFFSET_RELATIVE_GC= 3  相对位置，只作用一次
//	OFFSET_RELATIVE_JC= 4  相对位置，持续到 J4
//
// 数值与上游枚举顺序一致，是剧本兼容的一部分。
package engine

// commandJ0 对应 cmdj.c 的 commandJ0：绝对位置，只作用一次。
func (e *Engine) commandJ0() {
	x := e.getCaliValue()
	y := e.getCaliValue()

	e.cgSetDisplayLocation(x, y, cgOffsetAbsoluteGC)
}

// commandJ1 对应 cmdj.c 的 commandJ1：相对位置，只作用一次。
func (e *Engine) commandJ1() {
	x := e.getCaliValue()
	y := e.getCaliValue()

	e.cgSetDisplayLocation(x, y, cgOffsetRelativeGC)
}

// commandJ2 对应 cmdj.c 的 commandJ2：绝对位置，持续到 J4。
func (e *Engine) commandJ2() {
	x := e.getCaliValue()
	y := e.getCaliValue()

	e.cgSetDisplayLocation(x, y, cgOffsetAbsoluteJC)
}

// commandJ3 对应 cmdj.c 的 commandJ3：相对位置，持续到 J4。
func (e *Engine) commandJ3() {
	x := e.getCaliValue()
	y := e.getCaliValue()

	e.cgSetDisplayLocation(x, y, cgOffsetRelativeJC)
}

// commandJ4 对应 cmdj.c 的 commandJ4：取消位置策略，回到 CG 数据自带的位置。
func (e *Engine) commandJ4() {
	e.cgSetDisplayLocation(0, 0, cgOffsetNoMove)
}
