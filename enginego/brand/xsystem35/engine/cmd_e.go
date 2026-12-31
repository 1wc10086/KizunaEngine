// E 系列命令：cmde.c 的忠实移植。
//
// 对应上游 src/cmde.c，实现 ES/EC/EG/EM/EN：
//   - ES 记录编号区域的矩形与调色板号（Ecomtbl tbl[100]）；
//   - EC 用记录的颜色填充矩形，num==0 时填充整个 view area；
//   - EG 把记录的几何写回四个变量；
//   - EM 判断一个点是否落在某记录内并写 0/1；
//   - EN 在 [min,max] 记录里找包含该点的最大编号。
//
// 与上游的差别：
//   - SDL_Rect/SDL_Point 用 gfx.Rect 与两个 int 表示；SDL_PointInRect 的
//     半开区间语义（x < r.x+r.w && y < r.y+r.h）原样保留。
//   - ags_* 调用走 gfx.AGS 的同名方法；TRACE() 只是调试构建日志，省略。
//   - 上游直接写 tbl[num-1]，num 越界是未定义行为。这里在读完参数之后
//     才做范围检查并告警，保证剧本游标推进量与上游完全一致。
//
// patch_ec / patch_emen 是 nact 的补丁开关，engine.go 没有对应字段，按移植
// 契约在本文件定义包级状态；cmd2F.c、cmdy.c、hacks.c 的移植可直接复用
// 同名变量。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// ecomTable 对应 cmde.c 的 Ecomtbl：一块矩形区域及其调色板号。
type ecomTable struct {
	r   gfx.Rect
	pal int
}

// ecTable 对应 cmde.c 的 static Ecomtbl tbl[100]。
var ecTable [100]ecomTable

// patchEC / patchEmen 对应 nact->patch_ec / nact->patch_emen。
//
// 默认值与 nact.c 的 nact_init 一致：patch_ec = !sl_is_s380，patch_emen = false。
// patch_ec 的默认值依赖当前剧本是否为 S380，而包级 var 初始化时还没有
// Engine，所以延迟到第一次使用 EC 时按 e.IsS380 求值；之后命令 2F/Y 可以
// 覆盖 patchEC，hacks 也可以置 patchEmen。
var (
	patchEC       bool
	patchECInited bool
	patchEmen     bool
)

// effectivePatchEC 返回 patch_ec 的当前值，首次调用时按上游 nact_init 求默认值。
func (e *Engine) effectivePatchEC() bool {
	if !patchECInited {
		patchEC = !e.IsS380
		patchECInited = true
	}
	return patchEC
}

// setPatchEC / setPatchEmen 供命令 2F、Y 与 hacks 的移植修改开关，
// 对应上游直接写 nact->patch_ec / nact->patch_emen。
func setPatchEC(on bool) {
	patchEC = on
	patchECInited = true
}

func setPatchEmen(on bool) {
	patchEmen = on
}

// pointInRect 对应 SDL_PointInRect：右/下边界是开区间。
func pointInRect(x, y int, r gfx.Rect) bool {
	return r.W > 0 && r.H > 0 &&
		x >= r.X && x < r.X+r.W &&
		y >= r.Y && y < r.Y+r.H
}

// commandES 对应 cmde.c 的 commandES：登记第 num 号区域的几何与调色板。
func (e *Engine) commandES() {
	num := e.getCaliValue()
	pal := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()

	if num < 1 || num > len(ecTable) {
		e.logWarning("ES: number out of range %d", num)
		return
	}
	ecTable[num-1] = ecomTable{
		r:   gfx.Rect{X: x, Y: y, W: width, H: height},
		pal: pal,
	}
}

// commandEC 对应 cmde.c 的 commandEC：用记录的颜色填充区域。
//
// patch_ec 为假时宽高各减 1（对应上游 System3.8 的 EC bug）；num==0 表示
// 整个 view area，颜色固定为 0。
func (e *Engine) commandEC() {
	num := e.getCaliValue()

	adj := -1
	if e.effectivePatchEC() {
		adj = 0
	}

	if num == 0 {
		r := e.AGS.ViewArea
		e.AGS.FillRectangle(r.X, r.Y, r.W+adj, r.H+adj, 0)
		e.AGS.UpdateArea(r.X, r.Y, r.W+adj, r.H+adj)
		return
	}
	if num < 1 || num > len(ecTable) {
		e.logWarning("EC: number out of range %d", num)
		return
	}
	t := &ecTable[num-1]
	e.AGS.FillRectangle(t.r.X, t.r.Y, t.r.W+adj, t.r.H+adj, e.AGS.PalettePixel(uint32(t.pal)))
	e.AGS.UpdateArea(t.r.X, t.r.Y, t.r.W+adj, t.r.H+adj)
}

// commandEG 对应 cmde.c 的 commandEG：把记录区域的 x/y/w/h 写进四个变量。
func (e *Engine) commandEG() {
	num := e.getCaliValue()
	x := e.getCaliVariable()
	y := e.getCaliVariable()
	width := e.getCaliVariable()
	height := e.getCaliVariable()

	if num < 1 || num > len(ecTable) {
		e.logWarning("EG: number out of range %d", num)
		return
	}
	t := &ecTable[num-1]
	// vmvar_t 是 uint16，写回时显式截断（Go 不会自动截断）。
	if x != nil {
		*x = VMVar(t.r.X)
	}
	if y != nil {
		*y = VMVar(t.r.Y)
	}
	if width != nil {
		*width = VMVar(t.r.W)
	}
	if height != nil {
		*height = VMVar(t.r.H)
	}
}

// commandEM 对应 cmde.c 的 commandEM：判断点是否在记录区域内。
func (e *Engine) commandEM() {
	num := e.getCaliValue()
	v := e.getCaliVariable()
	x := e.getCaliValue()
	y := e.getCaliValue()

	if num < 1 || num > len(ecTable) {
		e.logWarning("EM: number out of range %d", num)
		return
	}
	r := ecTable[num-1].r
	if !patchEmen {
		r.W--
		r.H--
	}
	result := 0
	if pointInRect(x, y, r) {
		result = 1
	}
	if v != nil {
		*v = VMVar(result)
	}
}

// commandEN 对应 cmde.c 的 commandEN：在 [min,max] 记录里找包含点的最大编号，
// 找不到写 0。上游循环升序且后写覆盖先写，所以最终保留的是最大匹配。
func (e *Engine) commandEN() {
	v := e.getCaliVariable()
	minNum := e.getCaliValue()
	maxNum := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()

	val := 0
	for i := minNum; i <= maxNum; i++ {
		// 上游越界读 tbl[i-1] 是未定义行为；跳过不存在的记录，保留其余语义。
		if i < 1 || i > len(ecTable) {
			continue
		}
		r := ecTable[i-1].r
		if !patchEmen {
			r.W--
			r.H--
		}
		if pointInRect(x, y, r) {
			val = i
		}
	}
	if v != nil {
		*v = VMVar(val)
	}
}
