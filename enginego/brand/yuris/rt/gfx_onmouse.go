package rt

import "kizuna/enginego/brand/yuris/diag"

// CGINFO[ONMOUSE/ONMOUSE2/ONMOUSE3/COLOR] 的像素采样实现。
//
// 语义（REA 0.495 `0x43de01/0x43dec8/0x43df7f`，参考 yu-gfx::query_onmouse）：
// 引擎只把**已加载表面**的部件矩形与鼠标坐标比较，命中就按行跨读该像素：
//
//	ONMOUSE  → r | g<<8 | b<<16   （0..0xFFFFFF）
//	ONMOUSE2 → a                  （0..255）
//	ONMOUSE3 → r | g<<8 | b<<16 | a<<24
//	COLOR    → 同 ONMOUSE，但坐标取 SET/SET2（显式，缺省 0,0）
//	未命中 / 越界 → -1
//
// 为什么必须由内核做：ERIS 的按钮系统把 `CGINFO[ONMOUSE3]` 当作**命中测试**
// （`es_Button.yst` 每帧对每个按钮查一次掩码像素）。旧实现恒返回 -1 + 一条
// "归 Flutter 宿主"的诊断，而宿主根本没有像素采样能力 ⇒ 所有按钮永远不命中，
// 表现就是"界面显示了但点不动、剧情推不下去"。
//
// 采样器经接口注入（rt 不反向依赖 session）：会话用合成器的资产/快照表面
// 服务它，测试可直接给内存图。

// PixelSampler 是像素采样端口。
//
// Texture 是引擎的纹理引用（Asset 带 key、Snapshot 带 CopyID）；返回
// 「该纹理在 (x,y) 的 RGBA」，越界或不可解返回 ok=false。
type PixelSampler interface {
	SamplePixel(tex TextureRef, x, y int64) (r, g, b, a uint8, ok bool)
	// TextureSize 返回纹理像素尺寸（供显示尺寸缺失时兜底）。
	TextureSize(tex TextureRef) (w, h int64, ok bool)
}

// SetPixelSampler 注入像素采样器（session 在 Open 时注入合成器）。
func (g *GfxState) SetPixelSampler(s PixelSampler) { g.sampler = s }

// QueryOnMouse 实现 CGINFO 的像素探测族。
//
// set/set2 是显式坐标（COLOR 用；其他 flag 缺省取光标）。返回的 ok=false 表示
// 「采样器不可用/尺寸未知」，调用方据此走 VM 资产头回填后重试。
func (g *GfxState) QueryOnMouse(layer *Layer, flag string, set, set2 *int64) (Value, bool, diag.Diag) {
	if layer == nil || layer.IsGroup() {
		// 组没有单一表面（官方同族未取证）⇒ 按未命中。
		return IntValue(-1), true, diag.Diag{}
	}
	// 命令时刻提交的表面（COPY/COPY2、图像加工、CGACT[TEXT] 的结果）优先。
	//
	// 为什么必须优先：按钮系统把 `BT.OFF=…` 缓存成 COPY 快照后，同 tick 内
	// 继续 `CGINFO[ONMOUSE3]` 查命中；若读当前帧重放表面，同帧稍后 CGEND 掉
	// 源层/改写目标层时像素会漂移。committed 表面在命令执行时冻结，与官方
	// 「命令时刻取像素」一致（参考 state.rs:2329 起用 sampler 读已复制表面）。
	g.flushLayerText(layer)
	if cs := layer.committedSurface(); cs != nil {
		return g.queryCommitted(layer, cs, flag, set, set2)
	}
	if g.sampler == nil {
		return IntValue(0), false, diag.Diag{}
	}
	// 快照层按源资产采样：按钮系统正是把 `BT.OFF=…` 缓存成 COPY 快照后继续
	// 查询命中（引擎读的是复制表面，像素同源）。
	tex := layer.Texture
	var snapID CopyID
	var snapFile []byte
	if tex.Kind == TextureKindSnapshot {
		snapID = tex.CopyID
		if f, ok := g.snapshotFiles[snapID]; ok {
			snapFile = f
		}
		if len(snapFile) > 0 {
			tex = TextureAssetRef(snapFile)
		}
	}
	// 显示尺寸优先级：图层显式尺寸 → 快照矩形 → 采样器实测 → 资产尺寸表。
	var (
		dw, dh   int64
		haveDims bool
	)
	if s := layer.ImageSize(); s != nil && s.Width > 0 && s.Height > 0 {
		dw, dh, haveDims = int64(s.Width), int64(s.Height), true
	} else if layer.DisplayRect != nil {
		if size, ok := g.snapshotDisplaySize(*layer.DisplayRect); ok && size.Width > 0 && size.Height > 0 {
			dw, dh, haveDims = int64(size.Width), int64(size.Height), true
		}
	}
	if !haveDims {
		if w, h, ok := g.sampler.TextureSize(tex); ok && w > 0 && h > 0 {
			dw, dh, haveDims = w, h, true
		}
	}
	if !haveDims {
		if size, ok := g.assetSizes[string(tex.Asset)]; ok && size.Width > 0 && size.Height > 0 {
			dw, dh, haveDims = int64(size.Width), int64(size.Height), true
		}
	}
	if !haveDims {
		// 尺寸未知 ⇒ 让调用方走资产头回填（DIV-GFX-024 的回退链）。
		return IntValue(0), false, diag.Diag{}
	}
	mx, my := g.pointer[0], g.pointer[1]
	if flag == "COLOR" {
		// COLOR 是显式坐标查询：缺省 (0,0)，不继承鼠标位置。
		mx, my = 0, 0
		if set != nil {
			mx = *set
		}
		if set2 != nil {
			my = *set2
		}
	} else {
		if set != nil {
			mx = *set
		}
		if set2 != nil {
			my = *set2
		}
	}
	// 命中测试按像素包含：左上角浮点位置覆盖 [floor(x), floor(x)+w)。
	//
	// 坐标先过坐标夹具（NaN/±Inf/超界夹到 ±2^40），再做减法：
	// 官方层坐标是 float，脚本可能算出 Inf/NaN（除法、指数运算），旧写法
	// `int64(floorF(x))` 与 `mx-x0` 在异常值上会得到实现相关的 int64 或
	// 溢出成反号，从而把越界误判成命中。夹具对正常值完全等价（层坐标实测
	// 百像素量级），异常值则必然落到越界 -1。
	x0 := coordFloor(layer.Transform.X)
	y0 := coordFloor(layer.Transform.Y)
	lx, okLx := hitOffset(mx, x0, dw)
	ly, okLy := hitOffset(my, y0, dh)
	if !okLx || !okLy {
		return IntValue(-1), true, diag.Diag{}
	}
	// 显示尺寸 → 纹理坐标（最近邻，与后端采样同口径）。
	var tx, ty int64
	if snapID != 0 && len(snapFile) > 0 {
		// 区域尺寸/原点按**链**解析（snapshotDisplaySize 递归 snapshotSources），
		// 而不是只读本层 snapshotSizes：派生快照（COPY2 of COPY2）的源尺寸
		// 要沿链换算，直接读单层表会拿到 0×0 并退回显示尺寸。
		region, haveRegion := g.snapshotDisplaySize(snapID)
		if !haveRegion || region.Width == 0 || region.Height == 0 {
			region = SizeU32{Width: uint32(dw), Height: uint32(dh)}
		}
		ox, oy := g.snapshotOrigins[snapID][0], g.snapshotOrigins[snapID][1]
		tx = addCoord(ox, mapCoord(lx, int64(region.Width), dw))
		ty = addCoord(oy, mapCoord(ly, int64(region.Height), dh))
	} else if tw, th, ok := g.sampler.TextureSize(tex); ok && tw > 0 && th > 0 {
		tx = mapCoord(lx, tw, dw)
		ty = mapCoord(ly, th, dh)
	} else {
		tx, ty = lx, ly
	}
	r, gg, b, a, ok := g.sampler.SamplePixel(tex, tx, ty)
	if !ok {
		return IntValue(-1), true, diag.Diag{}
	}
	// 隐形层（E=0）全透明像素 → 穿透到下方可见内容（DIV-GFX-090）。
	//
	// COLOR 有语料钉值（es_Button pc2020 `0x00808080`），参考实现明确不走
	// 穿透；这里保持同一条件：只有 ONMOUSE/ONMOUSE2/ONMOUSE3 且
	// 「!visible + 采样到 (0,0,0,0)」才触发。
	if r == 0 && gg == 0 && b == 0 && a == 0 && !layer.Visible && flag != "COLOR" {
		if pr, pg, pb, pa, found := g.sampleBeneath(layer, mx, my); found {
			r, gg, b, a = pr, pg, pb, pa
		}
	}
	rgb := int64(r) | int64(gg)<<8 | int64(b)<<16
	switch flag {
	case "ONMOUSE2":
		return IntValue(int64(a)), true, diag.Diag{}
	case "ONMOUSE3":
		return IntValue(int64(int32(uint32(rgb) | uint32(a)<<24))), true, diag.Diag{}
	default:
		return IntValue(rgb), true, diag.Diag{}
	}
}

func floorF(v float64) float64 {
	i := int64(v)
	if v < 0 && float64(i) != v {
		i--
	}
	return float64(i)
}

// committedSurface 返回命令时刻提交到层的像素表面（COPY/COPY2/图像加工/
// CGACT[TEXT] 的结果），没有则 nil。
//
// 该字段由合成器在命令执行时写入（frame_render 的命令钩子），是 ONMOUSE
// 命中测试的**首选**来源：同 tick 的「先 COPY2 再 CGINFO」读到的是冻结像素，
// 而不是帧末重放可能被后续命令改写的表面。
func (l *Layer) committedSurface() *rsSurface { return l.surface.dense() }

// queryCommitted 从命令时刻提交表面采样（与主路径同一坐标/打包口径）。
//
// 尺寸优先级：提交表面自然尺寸 → 图层显式尺寸 → DisplayRect 快照矩形。
// 越界仍 -1；全透明隐形层的穿透仍走 sampleBeneath（它会优先同一提交表面）。
func (g *GfxState) queryCommitted(layer *Layer, cs *rsSurface, flag string, set, set2 *int64) (Value, bool, diag.Diag) {
	dw, dh := int64(cs.w), int64(cs.h)
	// 提交表面的坐标空间。Layer 源局部 COPY2 的提交表面保持**源整幅尺寸**，
	// 复制块在 (0,0)（DIV-GFX-077）；显示/命中矩形是区域尺寸。此时采样坐标
	// 就是**块内坐标**（区域尺寸 → 区域尺寸，1:1），不能拿整幅表面宽去拉伸
	// 映射，否则命中点在区域内却采到块外透明像素。
	blockLocal := false
	if s := layer.ImageSize(); s != nil && s.Width > 0 && s.Height > 0 {
		// 显式尺寸是**显示矩形**：提交表面可能比它小（局部 COPY2），此时按
		// 显示尺寸映射回表面坐标（最近邻），与绘制期拉伸同口径。
		dw, dh = int64(s.Width), int64(s.Height)
	} else if layer.DisplayRect != nil {
		if size, ok := g.snapshotDisplaySize(*layer.DisplayRect); ok && size.Width > 0 && size.Height > 0 {
			dw, dh = int64(size.Width), int64(size.Height)
			blockLocal = true
		}
	}
	mx, my := g.pointer[0], g.pointer[1]
	if flag == "COLOR" {
		mx, my = 0, 0
		if set != nil {
			mx = *set
		}
		if set2 != nil {
			my = *set2
		}
	} else {
		if set != nil {
			mx = *set
		}
		if set2 != nil {
			my = *set2
		}
	}
	x0 := coordFloor(layer.Transform.X)
	y0 := coordFloor(layer.Transform.Y)
	lx, okLx := hitOffset(mx, x0, dw)
	ly, okLy := hitOffset(my, y0, dh)
	if !okLx || !okLy {
		return IntValue(-1), true, diag.Diag{}
	}
	var tx, ty int64
	if blockLocal {
		// 块在 (0,0)：块内坐标即表面坐标。
		tx, ty = lx, ly
	} else {
		tx = mapCoord(lx, int64(cs.w), dw)
		ty = mapCoord(ly, int64(cs.h), dh)
	}
	if tx < 0 || ty < 0 || tx >= int64(cs.w) || ty >= int64(cs.h) {
		return IntValue(-1), true, diag.Diag{}
	}
	i := (ty*int64(cs.w) + tx) * 4
	r, gg, b, a := cs.pix[i], cs.pix[i+1], cs.pix[i+2], cs.pix[i+3]
	if r == 0 && gg == 0 && b == 0 && a == 0 && !layer.Visible && flag != "COLOR" {
		if pr, pg, pb, pa, found := g.sampleBeneath(layer, mx, my); found {
			r, gg, b, a = pr, pg, pb, pa
		}
	}
	rgb := int64(r) | int64(gg)<<8 | int64(b)<<16
	switch flag {
	case "ONMOUSE2":
		return IntValue(int64(a)), true, diag.Diag{}
	case "ONMOUSE3":
		return IntValue(int64(int32(uint32(rgb) | uint32(a)<<24))), true, diag.Diag{}
	default:
		return IntValue(rgb), true, diag.Diag{}
	}
}

// sampleCommittedAt 在穿透采样里读某层的提交表面（坐标=层矩形内偏移）。
//
// blockLocal 表示提交表面保持源整幅尺寸、复制块在 (0,0)（Layer 源局部
// COPY2，DIV-GFX-077）：此时块内坐标就是表面坐标，不做拉伸映射。
func (g *GfxState) sampleCommittedAt(cs *rsSurface, l *Layer, mx, my, dw, dh int64, blockLocal bool) (r, gg, b, a uint8, ok bool) {
	x0, y0 := coordFloor(l.Transform.X), coordFloor(l.Transform.Y)
	lx, ok := hitOffset(mx, x0, dw)
	if !ok {
		return 0, 0, 0, 0, false
	}
	ly, ok := hitOffset(my, y0, dh)
	if !ok {
		return 0, 0, 0, 0, false
	}
	var tx, ty int64
	if blockLocal {
		tx, ty = lx, ly
	} else {
		tx = mapCoord(lx, int64(cs.w), dw)
		ty = mapCoord(ly, int64(cs.h), dh)
	}
	if tx < 0 || ty < 0 || tx >= int64(cs.w) || ty >= int64(cs.h) {
		return 0, 0, 0, 0, false
	}
	i := (ty*int64(cs.w) + tx) * 4
	return cs.pix[i], cs.pix[i+1], cs.pix[i+2], cs.pix[i+3], true
}

// ---------------------------------------------------------------------------
// DIV-GFX-090：隐形层（E=0）全透明像素的穿透采样
// ---------------------------------------------------------------------------
//
// 参考实现 crates/yu-gfx/src/state.rs::sample_beneath（2026-11-20 修复）：
// 0.479 商业样本的按钮掩码 `cgsys/saveload/btn_plate*_mask` 是 100% 全透明
// 占位图，脚本仍把它当按钮掩码查询（`hover = ONMOUSE >= 1`）。官方对该隐形
// 层读到的是它**下方合成出的可见内容**。内核没有整屏采样面，故按「逐层近似」
// 实现：取绘制序严格在查询层之下、与查询点重叠的可见图像层，按 (z, seq)
// 降序取第一个非零像素。
//
// 复杂度约束（本仓库硬要求）：只对已有图像表面做**单点读取**；不复制/缓存
// 整帧；不新增长期缓存；不做递归。因此这里**不**照搬参考的 collect+sort。
// 等价性：对候选集做 (z, seq) 降序排序后取「第一个非零像素」，其值等于
// 「候选集中 (z, seq) 最大、且在该点采样为非零的层」的像素（因为排序只会
// 把同一个「最上非零者」排到所有全透明候选之前）。于是无需排序，也无需
// 收集候选：单次遍历 g.nodes，用 O(1) 变量维护「当前最上的非零候选」即可。
//
// 边界与参考一致：
//   - 只对 ONMOUSE/ONMOUSE2/ONMOUSE3 生效（COLOR 有语料钉值 0x00808080，
//     参考明确不穿透）——触发条件在 QueryOnMouse 里；
//   - `RECTPAINT` 实色层（Fill）：命中矩形内且非全零才返回实色，否则跳过
//     （零填色不遮挡下层）；
//   - 尺寸未知/越界的候选层跳过（不是整次查询失败），查询层自身越界仍 -1；
//   - 快照层按源资产采样，坐标加回 snapshotOrigins（与主路径同口径）；
//   - 无候选命中时保持查询层自身像素（参考「残余」：穿透目标无层可命中时
//     保持原值 0）。
//
// 已知与参考的差异（静态核对，未实机验证）：
//   - 同 (z, seq) 并列时参考的 sort 是稳定排序但输入来自哈希表遍历，本身
//     不确定；这里取「严格更大才替换」，并列时保留先遇到者，同样不影响
//     「是否非零」的判定结论。
//   - 参考采样器能把 Movie 帧与 SolidBlack1x1 解析成像素；本仓库的
//     PixelSampler（FrameComposer）只解析 Asset/Snapshot。SolidBlack1x1
//     按参考口径（sampler 解析为 SOLID_BLACK_PX = 不透明黑）在此本地处理；
//     Movie 层跳过（资产管线不在此文件内，避免越界改动）。

// coordFloor 是 sampleBeneath 用的浮点→整数坐标量化（向下取整）。
//
// 与 floorF 的区别只在边界安全：NaN/±Inf/超界值夹到 ±2^40，保证后续
// 减法与乘法不会溢出（层坐标实测是百像素量级，夹具不改变正常行为）。
func coordFloor(v float64) int64 {
	const limit = 1 << 40
	if v != v { // NaN
		return 0
	}
	if v > limit {
		return limit
	}
	if v < -limit {
		return -limit
	}
	i := int64(v)
	if v < 0 && float64(i) != v {
		i--
	}
	return i
}

// hitOffset 返回查询点在层矩形内的局内偏移，越界/尺寸非正 → ok=false。
//
// 先比较再做差，并对「origin 为负且 m 极大」的减法溢出做前置拦截。
func hitOffset(m, origin, size int64) (int64, bool) {
	if size <= 0 || m < origin {
		return 0, false
	}
	if origin < 0 && m > int64(^uint64(0)>>1)+origin {
		// m - origin 超过 MaxInt64：必然远大于任何矩形尺寸。
		return 0, false
	}
	d := m - origin
	if d >= size {
		return 0, false
	}
	return d, true
}

// mapCoord 把「局内坐标 l / 显示尺寸 display」映射到纹理坐标（最近邻）。
//
// 参考写法是 `l * src / display`（src = 纹理或快照区域尺寸）。这里用 uint64
// 暂存中间乘积并做溢出检查，保证 4×10^9 级尺寸下也不溢出（参考在极端尺寸
// 下会溢出）。l 恒 ≥ 0（由 hitOffset 保证）；src==0 时结果按公式为 0，
// display 为 0 不会进来（调用方已确保 >0）。
func mapCoord(l, src, display int64) int64 {
	if l <= 0 || src <= 0 || display <= 0 {
		return 0
	}
	if uint64(l) <= ^uint64(0)/uint64(src) {
		return int64(uint64(l) * uint64(src) / uint64(display))
	}
	// 极端尺寸（乘积超 uint64）：退回浮点近似，仍然只做单点采样。
	return int64(float64(l) * float64(src) / float64(display))
}

// addCoord adds a non-negative texture offset without wrapping into another pixel.
func addCoord(origin, offset int64) int64 {
	const max = int64(^uint64(0) >> 1)
	if origin > max-offset {
		return max
	}
	return origin + offset
}

// sameLayerID 按字节比较路径（避免 string 转换分配）。
func sameLayerID(a, b LayerID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// sampleBeneath 返回查询点下方最近可见层的非零像素（DIV-GFX-090 穿透）。
//
// top 是查询层（调用方已确认 `!top.Visible`）；mx/my 是逻辑光标坐标。
// 返回 found=false 表示没有可见的下层内容（调用方保留原像素）。
func (g *GfxState) sampleBeneath(top *Layer, mx, my int64) (r, gg, b, a uint8, found bool) {
	if g.sampler == nil || top == nil {
		return 0, 0, 0, 0, false
	}
	var (
		have           bool
		bestZ          int64
		bestSeq        uint64
		br, bg, bb, ba uint8
	)
	// 唯一一次线性扫描：g.nodes 遍历顺序不确定，语义不依赖它 —— 用显式
	// (z, seq) 比较选「最上面的非零候选」，等价于参考降序排序后取首个非零。
	for _, node := range g.nodes {
		if node == nil {
			continue
		}
		l := node.layer
		if l == nil || !l.Visible || l.IsGroup() {
			continue
		}
		if sameLayerID(l.ID, top.ID) {
			continue
		}
		// 严格在查询层之下（绘制序更早）。
		if !(l.Z < top.Z || (l.Z == top.Z && l.Seq < top.Seq)) {
			continue
		}
		// RECTPAINT 实色层：只看 image_size 矩形，零填色不遮挡下层。
		g.flushLayerText(l)
		if l.Fill != nil && l.surface == nil {
			f := *l.Fill
			if f[0] == 0 && f[1] == 0 && f[2] == 0 && f[3] == 0 {
				continue
			}
			s := l.ImageSize()
			if s == nil {
				continue
			}
			x0, y0 := coordFloor(l.Transform.X), coordFloor(l.Transform.Y)
			if _, ok := hitOffset(mx, x0, int64(s.Width)); !ok {
				continue
			}
			if _, ok := hitOffset(my, y0, int64(s.Height)); !ok {
				continue
			}
			if have && !(l.Z > bestZ || (l.Z == bestZ && l.Seq > bestSeq)) {
				continue
			}
			br, bg, bb, ba = f[0], f[1], f[2], f[3]
			bestZ, bestSeq, have = l.Z, l.Seq, true
			continue
		}
		// 快照层按源资产采样（与主路径同口径）。
		tex := l.Texture
		var snapID CopyID
		var snapFile []byte
		isSnapAsset := false
		if cs := l.committedSurface(); cs != nil {
			// 命令时刻提交表面优先（与主路径同口径）。显示尺寸取显式尺寸/
			// DisplayRect/提交表面自然尺寸，映射回表面坐标后采样。
			cdw, cdh := int64(cs.w), int64(cs.h)
			blockLocal := false
			if s := l.ImageSize(); s != nil && s.Width > 0 && s.Height > 0 {
				cdw, cdh = int64(s.Width), int64(s.Height)
			} else if l.DisplayRect != nil {
				if size, ok := g.snapshotDisplaySize(*l.DisplayRect); ok && size.Width > 0 && size.Height > 0 {
					cdw, cdh = int64(size.Width), int64(size.Height)
					blockLocal = true
				}
			}
			pr, pg, pb, pa, got := g.sampleCommittedAt(cs, l, mx, my, cdw, cdh, blockLocal)
			if !got || (pr == 0 && pg == 0 && pb == 0 && pa == 0) {
				continue
			}
			if have && !(l.Z > bestZ || (l.Z == bestZ && l.Seq > bestSeq)) {
				continue
			}
			br, bg, bb, ba = pr, pg, pb, pa
			bestZ, bestSeq, have = l.Z, l.Seq, true
			continue
		}
		if tex.Kind == TextureKindSnapshot {
			snapID = tex.CopyID
			if f, ok := g.snapshotFiles[snapID]; ok && len(f) > 0 {
				snapFile = f
				tex = TextureAssetRef(snapFile)
				isSnapAsset = true
			}
		}
		// 显示尺寸优先级严格按参考 `or_else` 链：DisplayRect → 显式尺寸 →
		// 采样器实测 → 资产尺寸表。**先出现的来源即使给出 0×0 也算权威**
		// （参考随后 `display.width == 0 || height == 0` 时跳过该候选），不能
		// 因为 0 而落到下一来源。
		var (
			dw, dh     int64
			texW, texH int64
			haveTex    bool
			haveDims   bool
		)
		if l.DisplayRect != nil {
			if size, ok := g.snapshotDisplaySize(*l.DisplayRect); ok {
				dw, dh, haveDims = int64(size.Width), int64(size.Height), true
			}
		}
		if !haveDims {
			if s := l.ImageSize(); s != nil {
				dw, dh, haveDims = int64(s.Width), int64(s.Height), true
			}
		}
		if w, h, ok := g.sampler.TextureSize(tex); ok {
			texW, texH, haveTex = w, h, true
		}
		if !haveDims && haveTex {
			dw, dh, haveDims = texW, texH, true
		}
		if !haveDims {
			if size, ok := g.assetSizes[string(tex.Asset)]; ok {
				dw, dh, haveDims = int64(size.Width), int64(size.Height), true
			}
		}
		if !haveDims || dw <= 0 || dh <= 0 {
			// 尺寸未知/为零：跳过该候选（参考 `let Some(display) = display
			// else { continue }` 与随后的零尺寸 continue）。
			continue
		}
		x0, y0 := coordFloor(l.Transform.X), coordFloor(l.Transform.Y)
		lx, ok := hitOffset(mx, x0, dw)
		if !ok {
			continue
		}
		ly, ok := hitOffset(my, y0, dh)
		if !ok {
			continue
		}
		// `CG[FILE=""]` 的 1×1 符号面：参考采样器解析成不透明黑
		// (SOLID_BLACK_PX)；本仓库的合成器不加解析该符号，故本地按同口径取值。
		var (
			pr, pg, pb, pa uint8
			got            bool
		)
		if tex.Kind == TextureKindSolidBlack1x1 {
			pr, pg, pb, pa, got = 0, 0, 0, 255, true
		} else {
			var tx, ty int64
			if isSnapAsset {
				// 参考：`region = snapshot_sizes.get(id).copied().unwrap_or(display)`
				// —— 用**整块**尺寸的存在性决定，而不是逐轴回退（0×0 也是权威值）。
				// 派生快照沿 snapshotSources 链递归解析（snapshotDisplaySize），
				// 与主路径同口径。
				regionW, regionH := dw, dh
				if size, ok := g.snapshotDisplaySize(snapID); ok {
					regionW, regionH = int64(size.Width), int64(size.Height)
				} else if size, ok := g.snapshotSizes[snapID]; ok {
					regionW, regionH = int64(size.Width), int64(size.Height)
				}
				ox, oy := g.snapshotOrigins[snapID][0], g.snapshotOrigins[snapID][1]
				tx = addCoord(ox, mapCoord(lx, regionW, dw))
				ty = addCoord(oy, mapCoord(ly, regionH, dh))
			} else if haveTex {
				tx = mapCoord(lx, texW, dw)
				ty = mapCoord(ly, texH, dh)
			} else {
				tx, ty = lx, ly
			}
			pr, pg, pb, pa, got = g.sampler.SamplePixel(tex, tx, ty)
		}
		if !got {
			continue
		}
		if pr == 0 && pg == 0 && pb == 0 && pa == 0 {
			// 全透明候选不遮挡：继续往更下层找（参考逐层跳过）。
			continue
		}
		if have && !(l.Z > bestZ || (l.Z == bestZ && l.Seq > bestSeq)) {
			continue
		}
		br, bg, bb, ba = pr, pg, pb, pa
		bestZ, bestSeq, have = l.Z, l.Seq, true
	}
	if !have {
		return 0, 0, 0, 0, false
	}
	return br, bg, bb, ba, true
}
