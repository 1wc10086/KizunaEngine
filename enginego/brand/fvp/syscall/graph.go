// graph.rs 全套：Prim* 直译 PrimManager + GraphLoad/GraphRGB/GaijiLoad。
// PrimType 数值照 prim.rs：None=0 Group=1 Tile=2 Sprt=4 Text=5 Snow=7
// （用裸数值转 PrimType，避免依赖常量名）。
// 空 prim 的字段写入经 Get 指针直接改（校验区间照 Rust 逐个 handler，见各函数注释）。
package syscall

import (
	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
)

// primTypeNone/Tile/Sprt/Text/Snow 数值常量（prim.rs）。
const (
	ptNone  resource.PrimType = 0
	ptGroup resource.PrimType = 1
	ptTile  resource.PrimType = 2
	ptSprt  resource.PrimType = 4
	ptText  resource.PrimType = 5
	ptSnow  resource.PrimType = 7
)

// validPrimArg 取已校验的 prim 号参数（1..4095）；非法返回 (0,false)。
func validPrimArg(args []script.Value, i int) (int32, bool) {
	id, ok := argInt(args, i)
	if !ok || !validPrimID(id) {
		return 0, false
	}
	return id, true
}

// PrimExitGroup(id)：id∈[0,4095] 时设自定义渲染根（World 镜像；Compose 从此根遍历）。
// 还必须同步 PrimManager.CustomRootID：Rust graph.rs:22-43 同时写 prim_root 与
// prim_manager.set_custom_root_prim_id（prim.rs:141-149），只写镜像会让遍历/拾取看到旧根。
func PrimExitGroup(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id > 4095 {
		return script.NilValue()
	}
	w.CustomRootID = id
	w.HasCustomRoot = true
	if w.Prims != nil {
		w.Prims.SetCustomRootPrimID(id)
	}
	return script.NilValue()
}

// PrimGroupIn(child, parent)：child∈[1,4095]、parent∈[0,4095]。
// 资源 GroupIn(newRoot,id) 新根在前，故转发 (parent,child)（Rust set_prim_group_in(parent,child) 同序）。
func PrimGroupIn(w *World, args []script.Value) script.Value {
	child, ok1 := argInt(args, 0)
	parent, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || child < 1 || child > 4095 || parent < 0 || parent > 4095 || w.Prims == nil {
		return script.NilValue()
	}
	w.Prims.GroupIn(parent, child)
	return script.NilValue()
}

// PrimGroupMove(id, ref)：双方∈[1,4095]。Rust 是 prim_move(id2, id)（graph.rs:65-80 →
// prim.rs:526）：id2/ref 是新根，id 才是被移动的节点；Go 的 Move 签名同为 (newRoot, id)，
// 所以这里必须对调参数，否则移动方向正好反了。
func PrimGroupMove(w *World, args []script.Value) script.Value {
	id, ok1 := argInt(args, 0)
	ref, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || id < 1 || id > 4095 || ref < 1 || ref > 4095 || w.Prims == nil {
		return script.NilValue()
	}
	w.Prims.Move(ref, id)
	return script.NilValue()
}

// PrimGroupOut(id)：Unlink 解链（Rust unlink_prim）。
func PrimGroupOut(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Prims == nil {
		return script.NilValue()
	}
	w.Prims.Unlink(id)
	return script.NilValue()
}

// PrimSetNull(id)：以 None 类型重初始化 prim。
func PrimSetNull(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Prims == nil {
		return script.NilValue()
	}
	w.Prims.InitWithType(id, ptNone)
	return script.NilValue()
}

// initTyped 以指定类型初始化 prim 并回填公共默认值（Rust 各 PrimSet* 的重复段）。
func (w *World) initTyped(id int32, typ resource.PrimType) *resource.Prim {
	if w.Prims == nil {
		return nil
	}
	w.Prims.InitWithType(id, typ)
	return w.Prims.Get(id)
}

// PrimSetAlpha(id, alpha∈[0,255])。
func PrimSetAlpha(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	alpha, ok2 := argInt(args, 1)
	if !ok || !ok2 || alpha < 0 || alpha > 255 {
		return script.NilValue()
	}
	if p := w.primOf(id); p != nil {
		p.Alpha = uint8(alpha)
	}
	return script.NilValue()
}

// PrimSetBlend(id, blend∈[0,1])：id 允许 0（Rust 区间 0..4095，与其余不同）。
func PrimSetBlend(w *World, args []script.Value) script.Value {
	id, ok1 := argInt(args, 0)
	blend, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || id < 0 || id > 4095 || blend < 0 || blend > 1 {
		return script.NilValue()
	}
	if p := w.primOf(id); p != nil {
		p.Blend = blend != 0
	}
	return script.NilValue()
}

// PrimSetDraw(id, draw∈[0,1])。
func PrimSetDraw(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	draw, ok2 := argInt(args, 1)
	if !ok || !ok2 || draw < 0 || draw > 1 {
		return script.NilValue()
	}
	if p := w.primOf(id); p != nil {
		p.Draw = draw != 0
	}
	return script.NilValue()
}

// PrimSetOP(id, opx, opy)：仅 Sprt 型生效；各分量须 Int 才覆盖；触碰任一置 attr 0x02，
// 调用即置脏位 0x40（Rust prim_set_op_partial 语义）。
func PrimSetOP(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil || p.Type != ptSprt {
		return script.NilValue()
	}
	touched := false
	if v, ok := argInt(args, 1); ok {
		p.OpX = int16(v)
		touched = true
	}
	if v, ok := argInt(args, 2); ok {
		p.OpY = int16(v)
		touched = true
	}
	if touched {
		p.Attr |= 0x02
	}
	p.Attr |= 0x40
	return script.NilValue()
}

// rotNorm 角度归一：%3600 并扶正到 [0,3600)（单位 0.1°，PrimSetRS 原义）。
func rotNorm(r int32) int32 {
	r %= 3600
	if r < 0 {
		r += 3600
	}
	return r
}

// PrimSetRS(id, rotation, scale)：Nil 保持现值；scale Int 钳 [100,10000] 双轴；置脏 0x40。
func PrimSetRS(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok {
		p.Rotation = int16(rotNorm(v))
	}
	if v, ok := argInt(args, 2); ok {
		s := clamp32(v, 100, 10000)
		p.FactorX = int16(s)
		p.FactorY = int16(s)
	}
	p.Attr |= 0x40
	return script.NilValue()
}

// PrimSetRS2(id, rotation, scaleX, scaleY)：同上但双轴独立。
func PrimSetRS2(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok {
		p.Rotation = int16(rotNorm(v))
	}
	if v, ok := argInt(args, 2); ok {
		p.FactorX = int16(clamp32(v, 100, 10000))
	}
	if v, ok := argInt(args, 3); ok {
		p.FactorY = int16(clamp32(v, 100, 10000))
	}
	p.Attr |= 0x40
	return script.NilValue()
}

// PrimSetSnow(id, mode, x, y)：mode∈[0,1] 校验后按 Rust 建 Snow prim 并回填默认值
// （alpha255/Z1000/Factor1000/UV0/WH0/Attr0）。
func PrimSetSnow(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	mode, ok2 := argInt(args, 1)
	if !ok || !ok2 || mode < 0 || mode > 1 {
		return script.NilValue()
	}
	p := w.initTyped(id, ptSnow)
	if p == nil {
		return script.NilValue()
	}
	p.OpX, p.OpY = 0, 0
	p.Alpha = 255
	p.Blend = false
	p.Rotation = 0
	p.FactorX, p.FactorY = 1000, 1000
	p.U, p.V = 0, 0
	p.W, p.H = 0, 0
	p.X = int16(argIntOr(args, 2, 0))
	p.Y = int16(argIntOr(args, 3, 0))
	p.Z = 1000
	p.Attr = 0
	return script.NilValue()
}

// PrimSetSprt(id, srcID, x, y)：srcID∈[-2,4095] 为贴图槽（-1/-2 特殊槽照 Rust 透传）；
// 建 Sprt prim 并绑 TextureID，其余默认同 PrimSetSnow。
func PrimSetSprt(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	src, ok2 := argInt(args, 1)
	if !ok || !ok2 || src < -2 || src > 4095 {
		return script.NilValue()
	}
	p := w.initTyped(id, ptSprt)
	if p == nil {
		return script.NilValue()
	}
	p.OpX, p.OpY = 0, 0
	p.Alpha = 255
	p.Blend = false
	p.Rotation = 0
	p.FactorX, p.FactorY = 1000, 1000
	p.U, p.V = 0, 0
	p.W, p.H = 0, 0
	p.X = int16(argIntOr(args, 2, 0))
	p.Y = int16(argIntOr(args, 3, 0))
	p.Z = 1000
	p.TextureID = int16(src)
	p.Attr = 0
	return script.NilValue()
}

// PrimSetText(id, textID∈[0,31], x, y)：建 Text prim；清 attr 0xFE（Rust prim_remove_attr(0xFE)）。
func PrimSetText(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	tid, ok2 := argInt(args, 1)
	if !ok || !ok2 || tid < 0 || tid > 31 {
		return script.NilValue()
	}
	p := w.initTyped(id, ptText)
	if p == nil {
		return script.NilValue()
	}
	p.Alpha = 255
	p.Blend = false
	p.X = int16(argIntOr(args, 2, 0))
	p.Y = int16(argIntOr(args, 3, 0))
	p.TextIndex = int16(tid)
	p.Attr &^= 0xFE
	return script.NilValue()
}

// PrimSetTile(id, tileID, x, y, w, h)：建 Tile prim；tile 默认 255，Int∈[-1,255] 覆盖；
// -1 表示取全局色（ColorManager.TileColor，Compose 处理）。
func PrimSetTile(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.initTyped(id, ptTile)
	if p == nil {
		return script.NilValue()
	}
	p.Alpha = 255
	p.Blend = false
	p.X = int16(argIntOr(args, 2, 0))
	p.Y = int16(argIntOr(args, 3, 0))
	p.W = int16(argIntOr(args, 4, 0))
	p.H = int16(argIntOr(args, 5, 0))
	p.Tile = 255
	if v, ok := argInt(args, 1); ok && v >= -1 && v <= 255 {
		p.Tile = int16(v)
	}
	return script.NilValue()
}

// PrimSetUV(id, u, v)：置 Attr 位 0x01（用 prim W/H）与脏位 0x40。
func PrimSetUV(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	u, ok1 := argInt(args, 1)
	v, ok2 := argInt(args, 2)
	if !ok || !ok1 || !ok2 {
		return script.NilValue()
	}
	if p := w.primOf(id); p != nil {
		p.U = int16(u)
		p.V = int16(v)
		p.Attr |= 0x01 | 0x40
	}
	return script.NilValue()
}

// PrimSetXY(id, x, y)：Nil 分量保持现值（读 prim 当前值），置脏 0x40。
// 非 Nil 且非 Int 的分量使整次调用作废：Rust graph.rs:735-778 对 x/y 各自 match，
// 任一失败直接 return Nil，另一个分量也不会被写入，attr 也不动。
func PrimSetXY(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	x, y := p.X, p.Y
	if !argIsNil(args, 1) {
		v, ok := argInt(args, 1)
		if !ok {
			return script.NilValue()
		}
		x = int16(v)
	}
	if !argIsNil(args, 2) {
		v, ok := argInt(args, 2)
		if !ok {
			return script.NilValue()
		}
		y = int16(v)
	}
	p.X, p.Y = x, y
	p.Attr |= 0x40
	return script.NilValue()
}

// PrimSetWH(id, w, h)：Nil 保持；解析全成功后才置脏 0x40 与 UV 位 0x01。
// 非 Nil 非 Int 同样整体放弃（Rust graph.rs:799-846）。
func PrimSetWH(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	pw, ph := p.W, p.H
	if !argIsNil(args, 1) {
		v, ok := argInt(args, 1)
		if !ok {
			return script.NilValue()
		}
		pw = int16(v)
	}
	if !argIsNil(args, 2) {
		v, ok := argInt(args, 2)
		if !ok {
			return script.NilValue()
		}
		ph = int16(v)
	}
	p.W, p.H = pw, ph
	p.Attr |= 0x40 | 0x01
	return script.NilValue()
}

// PrimSetZ(id, z)：Int→Z 钳 [100,10000] 且置 attr 0x04；True→仅置 0x04 不改 Z；
// 其余→清 0x04。恒置脏 0x40（Rust 语义，不在此重排树）。
func PrimSetZ(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok {
		p.Z = int16(clamp32(v, 100, 10000))
		p.Attr |= 0x04 | 0x40
		return script.NilValue()
	}
	if argAt(args, 1).Kind == script.KindTrue {
		p.Attr |= 0x04 | 0x40
		return script.NilValue()
	}
	p.Attr &^= 0x04
	p.Attr |= 0x40
	return script.NilValue()
}

// PrimAbsPos 从 id 自身起沿父链累加 X/Y 得到绝对原点（图层偏移由调用方处理）。
// 与 Rust prim_hit 的父链遍历（motion_manager/mod.rs:742-757）对照：
//   - custom root 自身的 X/Y 也要计入：旧实现在 parent==CustomRootID 时直接 break，
//     丢掉 custom root 这一段偏移；Rust 只是把 found 置真，仍继续累加；
//   - Rust 在累加前先查祖先 Draw，遇非 Draw 祖先即停止（该祖先的偏移也不计）；
//   - 父链超过 64 层截断防环。
func (w *World) PrimAbsPos(id int32) (int32, int32) {
	x, y := int32(0), int32(0)
	cur := id
	for hops := 0; cur >= 0 && hops < 64; hops++ {
		p := w.primOf(cur)
		if p == nil {
			break
		}
		x += int32(p.X)
		y += int32(p.Y)
		parent := int32(p.Parent)
		if parent < 0 {
			break
		}
		pp := w.primOf(parent)
		if pp == nil || !pp.Draw {
			break
		}
		cur = parent
	}
	return x, y
}

// PrimHit(id, flag) → True/Nil：flag 按类型非 Nil=启用（启用时忽略 prim 自身 Draw，照 Rust）；
// 命中测试用当前鼠标镜像（坐标来源是 Input 而非参数，原文如此）。
func PrimHit(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	enabled := argNonNil(args, 1)
	return trueOrNil(w.HitTestPrim(id, enabled, w.CursorIn, w.MouseX, w.MouseY))
}

// HitTestPrim 命中测试（prim_hit_priv 的 Go 等价，简化旋转/缩放命中盒）：
// Group 递归子孙；Tile 矩形含点（alpha!=0）；Sprt 沿 sprt 链到叶子后按
// 纹理偏移+U/V/W/H 求边并查像素 alpha!=0。缩放/旋转不参与命中盒（原版亦按轴对齐盒判定）。
func (w *World) HitTestPrim(id int32, enabled bool, cursorIn bool, cx, cy int32) bool {
	if !cursorIn {
		return false
	}
	p := w.primOf(id)
	if p == nil {
		return false
	}
	if !enabled && !p.Draw {
		return false
	}
	ax, ay := w.PrimAbsPos(id)
	// Sprt 链上溯到实际绘制节点（Rust sprite.get_sprt() 链）。
	// 坑：命中位置是链尾自身的 X/Y 加祖先偏移（prim_hit_priv 里的 sprite.get_x()），
	// 因此每次跟随都要用“新 leaf 的 id”调 PrimAbsPos。旧代码把 leaf.Sprt（下一跳）
	// 当 leafID，单跳链就变成 PrimAbsPos(-1)=(0,0)，叶子坐标整个丢失。
	leaf := p
	leafID := id
	for hops := 0; leaf != nil && leaf.Sprt >= 0 && hops < 64; hops++ {
		nextID := int32(leaf.Sprt)
		next := w.primOf(nextID)
		if next == nil {
			break
		}
		leaf = next
		leafID = nextID
		ax, ay = w.PrimAbsPos(leafID)
	}
	switch leaf.Type {
	case ptGroup:
		if w.Prims == nil {
			return false
		}
		for _, child := range w.Prims.Children(leafID) {
			if w.HitTestPrim(child, enabled, cursorIn, cx, cy) {
				return true
			}
		}
		return false
	case ptTile:
		if leaf.Alpha == 0 {
			return false
		}
		return cx >= ax && cx < ax+int32(leaf.W) && cy >= ay && cy < ay+int32(leaf.H)
	case ptSprt:
		g := w.graphOf(int32(leaf.TextureID))
		if g == nil || g.Image == nil {
			return false
		}
		tx := ax + int32(g.OffsetX)
		ty := ay + int32(g.OffsetY)
		wPix, hPix := int32(g.Image.Width), int32(g.Image.Height)
		if gw := int32(g.Width); gw > 0 {
			wPix = gw
		}
		if gh := int32(g.Height); gh > 0 {
			hPix = gh
		}
		edgeX, edgeY := tx+wPix, ty+hPix
		u, v := int32(0), int32(0)
		if leaf.Attr&1 != 0 {
			sw := int32(leaf.W)
			if sw > wPix {
				sw = wPix
			}
			sh := int32(leaf.H)
			if sh > hPix {
				sh = hPix
			}
			edgeX, edgeY = tx+sw, ty+sh
			u, v = int32(leaf.U), int32(leaf.V)
		}
		if cx < tx || cx >= edgeX || cy < ty || cy >= edgeY {
			return false
		}
		px, py := cx+u-tx, cy+v-ty
		if px < 0 || py < 0 || px >= int32(g.Image.Width) || py >= int32(g.Image.Height) {
			return false
		}
		idx := (int(py)*g.Image.Width + int(px)) * 4
		if idx+3 < len(g.Image.RGBA) {
			return g.Image.RGBA[idx+3] != 0
		}
		return true
	}
	return false
}

// PickPrim 供 session Pointer 拾取：按 Roots 深度优先序逆序（上层在后画、后命中）
// 找首个 Draw 且含点的 Sprt/Tile prim，返回其 id；无则 -1。
func (w *World) PickPrim(cx, cy int32) int32 {
	if w.Prims == nil {
		return -1
	}
	roots := w.Prims.Roots()
	if w.HasCustomRoot {
		roots = []int32{w.CustomRootID}
	}
	// 收集 DFS 序后逆序试探（子在父后、同级后者在上）。
	var order []int32
	var walk func(id int32, depth int)
	walk = func(id int32, depth int) {
		if depth > 64 {
			return
		}
		p := w.primOf(id)
		if p == nil || p.Paused {
			return
		}
		order = append(order, id)
		for _, ch := range w.Prims.Children(id) {
			walk(ch, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		p := w.primOf(id)
		if p == nil || !p.Draw {
			continue
		}
		if p.Type != ptSprt && p.Type != ptTile {
			continue
		}
		if w.HitTestPrim(id, false, true, cx, cy) {
			return id
		}
	}
	return -1
}

// graphOf 图槽取用（id<0 或超界返回 nil）。
func (w *World) graphOf(id int32) *resource.GraphBuff {
	if w.Graphs == nil || id < 0 {
		return nil
	}
	return w.Graphs.Get(int(id))
}

// GraphLoad(id, path)：id∈[0,4096)；字符串路径装入图槽并按 Rust refresh_prims
// 标记引用该图的 prim 脏（只置 attr 0x40，不改 W/H）：Sprt 按 TextureID 匹配；
// Text 的 TextIndex 是槽位，映射到图号 4064+slot（motion_manager/mod.rs:911-937）。
// Nil 卸载图槽。
// 加载失败只记日志返回 Nil（Rust `?` 会上抛错误而终止本帧——Go 侧软失败不中断脚本，注释偏离）。
func GraphLoad(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id >= 4096 || w.Graphs == nil {
		return script.NilValue()
	}
	g := w.Graphs.Get(int(id))
	if g == nil {
		return script.NilValue()
	}
	if argIsNil(args, 1) {
		g.Unload()
		return script.NilValue()
	}
	path, ok := argAt(args, 1).AsString()
	if !ok {
		return script.NilValue()
	}
	if err := g.LoadFromVFS(w.VFS, path); err != nil {
		w.logOnce("graphload:"+path, "fvp: GraphLoad %s: %v", path, err)
		return script.NilValue()
	}
	// refresh_prims：遍历 prim 表（4096 上限内逐个查，量小可接受）。
	if w.Prims != nil {
		for pid := int32(1); pid <= 4095; pid++ {
			p := w.Prims.Get(pid)
			if p == nil {
				continue
			}
			switch p.Type {
			case ptSprt:
				if int32(p.TextureID) == id {
					p.Attr |= 0x40
				}
			case ptText:
				slot := int32(p.TextIndex)
				if slot >= 0 && slot < 32 && 4064+slot == id {
					p.Attr |= 0x40
				}
			}
		}
	}
	return script.NilValue()
}

// GraphRGB(id, r, g, b)：各通道须 Int；越界（不在 0..200）钳回默认 100；非 Int 直接 Nil 返回。
func GraphRGB(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id >= 4096 || w.Graphs == nil {
		return script.NilValue()
	}
	var rgb [3]int32
	for i := 0; i < 3; i++ {
		v, ok := argInt(args, i+1)
		if !ok {
			return script.NilValue()
		}
		if v < 0 || v > 200 {
			v = 100
		}
		rgb[i] = v
	}
	if g := w.Graphs.Get(int(id)); g != nil {
		g.SetColorTone(rgb[0], rgb[1], rgb[2])
	}
	return script.NilValue()
}

// GaijiLoad(code, size, fname)：code 非空字符串、size∈[12,64]、fname 字符串；
// 从 VFS 装图后存入 GaijiManager（字形渲染归 TextManager/宿主，见 session runs）。
func GaijiLoad(w *World, args []script.Value) script.Value {
	fname, ok1 := argAt(args, 2).AsString()
	size, ok2 := argInt(args, 1)
	code, ok3 := argAt(args, 0).AsString()
	if !ok1 || !ok2 || !ok3 || code == "" || size < 12 || size > 64 || w.Gaiji == nil {
		return script.NilValue()
	}
	gb := resource.NewGraphBuff()
	if err := gb.LoadFromVFS(w.VFS, fname); err != nil {
		w.logOnce("gaiji:"+fname, "fvp: GaijiLoad %s: %v", fname, err)
		return script.NilValue()
	}
	w.Gaiji.SetGaiji(code, uint8(size), gb)
	return script.NilValue()
}
