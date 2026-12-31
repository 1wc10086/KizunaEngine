// G 系列命令：cmdg.c 的忠实移植。
//
// 对应上游 src/cmdg.c，实现 G0/G1/GS/GX。CG 的载入、显示、尺寸查询与
// 显示位置清理属于 cg.c 的职责，由 gfx 包提供：
//
//	e.cgLoad(no, sprite)        // cg_load
//	e.cgGetInfo(no, &r)         // cg_get_info
//	e.cgLoadWithAlpha(cg, sh)   // cg_load_with_alpha
//	e.cgClearDisplayLoc()       // cg_clear_display_loc
//
// 本文件只保留命令的参数读取顺序与错误语义：
//   - G0/G1 的 num==0 在上游是 WARNING + 清显示位置；
//   - GX 的 shadow_num==0 是 WARNING + 直接返回；
//   - GX 的 cg_num==0 会传 -1（只画 alpha），这是 cg_load_with_alpha
//     支持的语义，不能当错误。
//
// TRACE() 只是调试构建的日志，本移植省略。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// commandG0 对应 cmdg.c 的 commandG0：显示第 num 号 CG（不指定 sprite 色）。
// 上游 cg_load(num-1, -1)。
func (e *Engine) commandG0() {
	num := e.getCaliValue()

	if num == 0 {
		e.logWarning("G0 num: num = 0!!")
		e.cgClearDisplayLoc()
		return
	}
	e.cgLoad(num-1, -1)
}

// commandG1 对应 cmdg.c 的 commandG1：用 sprite 色显示第 num 号 CG。
func (e *Engine) commandG1() {
	num := e.getCaliValue()
	sprite := e.getCaliValue()

	if num == 0 {
		e.logWarning("G1 num: num = 0!!")
		e.cgClearDisplayLoc()
		return
	}
	e.cgLoad(num-1, sprite)
}

// commandGS 对应 cmdg.c 的 commandGS：取第 num 号 CG 的显示坐标与尺寸，
// 连续写进 var[0..3]（x, y, w, h）。
func (e *Engine) commandGS() {
	num := e.getCaliValue()

	// 上游是 vmvar_t *var，之后做 var[0..3] 的指针下标；
	// 这里用 VarRef 保留起始位置，逐格解析后再写。
	var ref VarRef
	ok := e.getCaliArray(&ref)

	if num == 0 {
		e.logWarning("GS num: num = 0!!")
		return
	}

	var r gfx.Rect
	e.cgGetInfo(num-1, &r)

	if !ok {
		// 上游对 NULL 做 var[i] 写，会崩溃；这里只保留 cg_get_info 的调用。
		e.logWarning("GS: invalid variable reference")
		return
	}
	vals := [4]int{r.X, r.Y, r.W, r.H}
	for i, v := range vals {
		rr := ref
		rr.Index += i
		if p := e.vResolveRef(&rr); p != nil {
			*p = VMVar(v)
		}
	}
}

// commandGX 对应 cmdg.c 的 commandGX：用 shadow 图做 alpha 合成显示 CG。
func (e *Engine) commandGX() {
	cgNum := e.getCaliValue()
	shadowNum := e.getCaliValue()

	if shadowNum == 0 {
		e.logWarning("GX shadow_now = 0!!")
		return
	}
	// cgNum-1 可能是 -1（cgNum==0）：cg_load_with_alpha 把它解释为“只画 alpha”。
	e.cgLoadWithAlpha(cgNum-1, shadowNum-1)
}
