package resource

// Prim 场景图节点与链表管理器，逐字移植 prim.rs。
//
// PrimType 数值表 (prim.rs From<u8>，注意缺 3、6)：0=None, 1=Group, 2=Tile,
// 4=Sprt, 5=Text, 7=Snow，其余值一律回落 None。
// 链表不变量：每节点 Parent/PrevSibling/NextSibling 构成父子兄弟双向链，
// 父节点的 FirstChild/LastChild 指向链头尾，-1 (InvalidPrimHandle) 表示无。
// attr 位：0x40 是通用 dirty 位 (几乎所有 prim 变更都置位)，0x02 = Sprt 启用 OP 支点，
// 0x01 = Sprt 使用 U/V/W/H 矩形 (见 motion/渲染侧)，0x04 = V3D 启用。

// InvalidPrimHandle 是无效句柄 (Rust INVAILD_PRIM_HANDLE，原拼写如此)。
const InvalidPrimHandle int16 = -1

// InvaildPrimHandle 是 Rust 常量原拼写别名 (INVAILD_PRIM_HANDLE)。
const InvaildPrimHandle = InvalidPrimHandle

// PrimType 是节点类型 (uint8，值见文件头数值表)。
type PrimType uint8

const (
	PrimTypeNone  PrimType = 0
	PrimTypeGroup PrimType = 1
	PrimTypeTile  PrimType = 2
	PrimTypeSprt  PrimType = 4
	PrimTypeText  PrimType = 5
	PrimTypeSnow  PrimType = 7
)

// PrimTypeFromU8 照 Rust From<u8>：1/2/4/5/7 直通，其余为 None。
func PrimTypeFromU8(v uint8) PrimType {
	switch v {
	case 1:
		return PrimTypeGroup
	case 2:
		return PrimTypeTile
	case 4:
		return PrimTypeSprt
	case 5:
		return PrimTypeText
	case 7:
		return PrimTypeSnow
	default:
		return PrimTypeNone
	}
}

// Prim 是单个图元，字段与 Rust Prim 一一对应。
type Prim struct {
	Type                       PrimType
	Draw                       bool
	Alpha                      uint8
	Blend                      bool
	Paused                     bool
	Parent                     int16
	PrevSibling                int16
	NextSibling                int16
	FirstChild                 int16
	LastChild                  int16
	Z, X, Y, W, H, U, V        int16
	OpX, OpY                   int16
	Rotation, FactorX, FactorY int16
	TextureID, Tile, TextIndex int16
	Attr                       uint32
	Sprt                       int16
	// ClipX/Y/W/H 是扩展裁剪矩形：Rust Prim 无此字段，legacy PrimSetClip 实际映射为
	// UV=(0,0)+WH=全屏 (legacy.rs prim_set_clip_legacy)。session 如需真矩形裁剪用此组字段，
	// HasClip 为 false 时渲染侧应忽略。
	ClipX, ClipY, ClipW, ClipH int16
	HasClip                    bool
}

// NewPrim 返回 Rust Prim::new() 的默认节点：Factor=1000/1000，链字段全 -1，其余零值。
func NewPrim() *Prim {
	p := &Prim{}
	p.Reset()
	return p
}

// Reset 把节点回到 Prim::new() 默认值 (Factor 1000)。
func (p *Prim) Reset() {
	*p = Prim{
		Parent: InvalidPrimHandle, Sprt: InvalidPrimHandle,
		PrevSibling: InvalidPrimHandle, NextSibling: InvalidPrimHandle,
		FirstChild: InvalidPrimHandle, LastChild: InvalidPrimHandle,
		FactorX: 1000, FactorY: 1000,
	}
}

// ApplyAttr 照 Rust apply_attr：Attr |= mask。
func (p *Prim) ApplyAttr(mask uint32) { p.Attr |= mask }

// SetAttrVal 照 Rust set_attr：Attr = v (全覆盖)。
func (p *Prim) SetAttrVal(v uint32) { p.Attr = v }

// ClearAttrBits 是直觉的清位 (Attr &^= mask)；注意它与 Manager.RemoveAttr 的 Rust 语义不同 (见彼处)。
func (p *Prim) ClearAttrBits(mask uint32) { p.Attr &^= mask }

// SnowState 是挂在 PrimManager 侧的雪效果状态 (Rust Prim 无字段，PrimSetSnow 只存模式于引擎别处)。
type SnowState struct {
	Mode int32
	X, Y int32
}

// PrimManager 持有 4096 个 Prim 池 (prim.rs new) 与自定义根 id。
type PrimManager struct {
	Prims        []*Prim
	CustomRootID int16
	SnowStates   map[int32]SnowState
}

// NewPrimManager 建 4096 池，prim 0 初始化为 Group 且 Alpha=255 (prim.rs new)。
func NewPrimManager() *PrimManager {
	pm := &PrimManager{CustomRootID: 0, SnowStates: make(map[int32]SnowState)}
	pm.Prims = make([]*Prim, 4096)
	prims := make([]Prim, len(pm.Prims))
	for i := range prims {
		prims[i].Reset()
		pm.Prims[i] = &prims[i]
	}
	pm.InitWithType(0, PrimTypeGroup)
	pm.Prims[0].Alpha = 255
	return pm
}

// Len 返回池容量。
func (pm *PrimManager) Len() int {
	if pm == nil {
		return 0
	}
	return len(pm.Prims)
}

// Get 返回 id 的 Prim，越界返回 nil (Rust 会索引 panic，Go 侧约定 nil)。
func (pm *PrimManager) Get(id int32) *Prim {
	if pm == nil || id < 0 || int(id) >= len(pm.Prims) {
		return nil
	}
	return pm.Prims[id]
}

// SetCustomRootPrimID 设置渲染遍历根 (Rust set_custom_root_prim_id，范围 [0,4095] 外钳位)。
func (pm *PrimManager) SetCustomRootPrimID(id int32) {
	if id < 0 {
		id = 0
	}
	if int(id) >= pm.Len() {
		id = int32(pm.Len() - 1)
	}
	pm.CustomRootID = int16(id)
}

// InitWithType 照 prim_init_with_type：类型相同时不重置 (不清子链、不重设 Draw)；
// 类型由 Group 变化时先逐个 Unlink 旧子节点；变为 Group 时清链头尾并归零 X/Y。
// 之后恒 ApplyAttr(0x40) 且 Sprt=-1。
func (pm *PrimManager) InitWithType(id int32, typ PrimType) {
	p := pm.Get(id)
	if p == nil {
		return
	}
	if p.Type != typ {
		if p.Type == PrimTypeGroup {
			child := p.FirstChild
			for child != InvalidPrimHandle {
				next := pm.Get(int32(child))
				if next == nil {
					break
				}
				nextID := next.NextSibling
				pm.Unlink(int32(child))
				child = nextID
			}
		}
		p.Type = typ
		p.Draw = true
		if typ == PrimTypeGroup {
			p.FirstChild = InvalidPrimHandle
			p.LastChild = InvalidPrimHandle
			p.X, p.Y = 0, 0
		}
	}
	p.ApplyAttr(0x40)
	p.Sprt = -1
}

// Unlink 照 unlink_prim 把节点从父/兄弟链摘除：无父时仅清兄弟链 (不清 0x40)。
func (pm *PrimManager) Unlink(id int32) {
	p := pm.Get(id)
	if p == nil {
		return
	}
	parent := p.Parent
	if parent == InvalidPrimHandle {
		p.PrevSibling = InvalidPrimHandle
		p.NextSibling = InvalidPrimHandle
		return
	}
	prev, next := p.PrevSibling, p.NextSibling
	if prev == InvalidPrimHandle {
		if par := pm.Get(int32(parent)); par != nil {
			par.FirstChild = next
		}
	} else if pv := pm.Get(int32(prev)); pv != nil {
		pv.NextSibling = next
	}
	if next == InvalidPrimHandle {
		if par := pm.Get(int32(parent)); par != nil {
			par.LastChild = prev
		}
	} else if nx := pm.Get(int32(next)); nx != nil {
		nx.PrevSibling = prev
	}
	p.Parent = InvalidPrimHandle
	p.PrevSibling = InvalidPrimHandle
	p.NextSibling = InvalidPrimHandle
	p.ApplyAttr(0x40)
}

// Move 照 prim_move：先 Unlink(id)，再把 id 插入 newRoot 之后、成为 newRoot 的下一个兄弟
// (父 = newRoot 的父)。newRoot 无父 (根) 时 id 只被摘链不再挂接。
func (pm *PrimManager) Move(newRoot, id int32) {
	pm.Unlink(id)
	nr := pm.Get(newRoot)
	p := pm.Get(id)
	if nr == nil || p == nil {
		return
	}
	parent := nr.Parent
	if parent == InvalidPrimHandle {
		return
	}
	next := nr.NextSibling
	p.Parent = parent
	p.PrevSibling = int16(newRoot)
	p.NextSibling = next
	nr.NextSibling = int16(id)
	if next != InvalidPrimHandle {
		if nx := pm.Get(int32(next)); nx != nil {
			nx.PrevSibling = int16(id)
		}
	} else if par := pm.Get(int32(parent)); par != nil {
		par.LastChild = int16(id)
	}
	p.ApplyAttr(0x40)
}

// GroupIn 照 set_prim_group_in：newRoot 先自愈为 Group，id 摘链后追加为 newRoot 的最后一个子节点。
func (pm *PrimManager) GroupIn(newRoot, id int32) {
	pm.InitWithType(newRoot, PrimTypeGroup)
	pm.Unlink(id)
	root := pm.Get(newRoot)
	p := pm.Get(id)
	if root == nil || p == nil {
		return
	}
	p.Parent = int16(newRoot)
	p.NextSibling = InvalidPrimHandle
	first := root.FirstChild
	if first == InvalidPrimHandle {
		p.PrevSibling = InvalidPrimHandle
		root.FirstChild = int16(id)
		root.LastChild = int16(id)
	} else {
		last := root.LastChild
		if last == InvalidPrimHandle {
			// Rust 防御性重算：从 first 走链找尾 (上限 4096 步)。
			cur := first
			for steps := 0; steps < 4096; steps++ {
				c := pm.Get(int32(cur))
				if c == nil {
					break
				}
				nx := c.NextSibling
				if nx == InvalidPrimHandle || nx == cur || nx < 0 {
					last = cur
					break
				}
				cur = nx
			}
			root.LastChild = last
		}
		if last == InvalidPrimHandle {
			p.PrevSibling = InvalidPrimHandle
			root.FirstChild = int16(id)
			root.LastChild = int16(id)
		} else {
			p.PrevSibling = last
			if lp := pm.Get(int32(last)); lp != nil {
				lp.NextSibling = int16(id)
			}
			root.LastChild = int16(id)
		}
	}
	p.ApplyAttr(0x40)
}

// GroupOut 照 syscall PrimGroupOut：即 Unlink (PrimGroupOut 调 unlink_prim)。
func (pm *PrimManager) GroupOut(id int32) { pm.Unlink(id) }

// Children 按兄弟链返回 id 的子节点 id 序列 (带环路保护，上限池长)。
func (pm *PrimManager) Children(id int32) []int32 {
	p := pm.Get(id)
	if p == nil {
		return nil
	}
	var out []int32
	seen := make(map[int16]bool)
	for cur := p.FirstChild; cur != InvalidPrimHandle && len(out) < pm.Len(); {
		if seen[cur] {
			break
		}
		seen[cur] = true
		out = append(out, int32(cur))
		c := pm.Get(int32(cur))
		if c == nil {
			break
		}
		cur = c.NextSibling
	}
	return out
}

// Roots 返回 Parent<0 且类型非 None 的节点 id，按 handle 升序 (含 prim 0)。
func (pm *PrimManager) Roots() []int32 {
	var out []int32
	for i, p := range pm.Prims {
		if p != nil && p.Parent == InvalidPrimHandle && p.Type != PrimTypeNone {
			out = append(out, int32(i))
		}
	}
	return out
}

// FromRoot 深度优先遍历：自身 → FirstChild 链逐子递归 (子在父后，渲染树习惯顺序)。
func (pm *PrimManager) FromRoot(root int32, fn func(id int32, p *Prim)) {
	if fn == nil {
		return
	}
	seen := make(map[int32]bool)
	var walk func(id int32)
	walk = func(id int32) {
		if seen[id] {
			return
		}
		seen[id] = true
		p := pm.Get(id)
		if p == nil {
			return
		}
		fn(id, p)
		for _, ch := range pm.Children(id) {
			walk(ch)
		}
	}
	if pm.Get(root) != nil {
		walk(root)
	}
}

// --- PrimSet* (照 prim.rs 对应 manager 方法，plain 赋值，不额外置 0x40，
// 0x40 由调用它的 syscall 层按 Rust syscalls 习惯另行 AddAttr) ---

// SetOP 设置支点；Type==Sprt 时额外 ApplyAttr(0x02) (prim_set_op)。
func (pm *PrimManager) SetOP(id, opx, opy int32) {
	if p := pm.Get(id); p != nil {
		p.OpX, p.OpY = int16(opx), int16(opy)
		if p.Type == PrimTypeSprt {
			p.ApplyAttr(0x02)
		}
	}
}

// SetOPPartial 照 prim_set_op_partial：仅 Sprt；给了任一坐标才置 0x02；Sprt 时恒置 0x40。
func (pm *PrimManager) SetOPPartial(id int32, opx, opy *int32) {
	p := pm.Get(id)
	if p == nil || p.Type != PrimTypeSprt {
		return
	}
	any := false
	if opx != nil {
		p.OpX = int16(*opx)
		any = true
	}
	if opy != nil {
		p.OpY = int16(*opy)
		any = true
	}
	if any {
		p.ApplyAttr(0x02)
	}
	p.ApplyAttr(0x40)
}

// SetAlpha 设置不透明度 (截断为 uint8，照 Rust as u8)。
func (pm *PrimManager) SetAlpha(id, alpha int32) {
	if p := pm.Get(id); p != nil {
		p.Alpha = uint8(alpha)
	}
}

// SetBlend 设置混合标志 (非零为真)。
func (pm *PrimManager) SetBlend(id, blend int32) {
	if p := pm.Get(id); p != nil {
		p.Blend = blend != 0
	}
}

// SetDraw 设置绘制标志。
func (pm *PrimManager) SetDraw(id, draw int32) {
	if p := pm.Get(id); p != nil {
		p.Draw = draw != 0
	}
}

// SetPaused 设置暂停标志 (MotionPause 的落点；自身或祖先 Paused 时运动跳过推进)。
func (pm *PrimManager) SetPaused(id int32, paused bool) {
	if p := pm.Get(id); p != nil {
		p.Paused = paused
	}
}

// SetRotation 设置旋转角 (i16，引擎角度单位)。
func (pm *PrimManager) SetRotation(id, rotation int32) {
	if p := pm.Get(id); p != nil {
		p.Rotation = int16(rotation)
	}
}

// SetScale 设置缩放因子 (1000 = 1.0)。
func (pm *PrimManager) SetScale(id, factorX, factorY int32) {
	if p := pm.Get(id); p != nil {
		p.FactorX, p.FactorY = int16(factorX), int16(factorY)
	}
}

// SetUV 设置纹理矩形起点。
func (pm *PrimManager) SetUV(id, u, v int32) {
	if p := pm.Get(id); p != nil {
		p.U, p.V = int16(u), int16(v)
	}
}

// SetSize 设置矩形宽高。
func (pm *PrimManager) SetSize(id, w, h int32) {
	if p := pm.Get(id); p != nil {
		p.W, p.H = int16(w), int16(h)
	}
}

// SetPos 设置位置。
func (pm *PrimManager) SetPos(id, x, y int32) {
	if p := pm.Get(id); p != nil {
		p.X, p.Y = int16(x), int16(y)
	}
}

// SetSprt 设置 anim 当前帧的 sprt prim id。
func (pm *PrimManager) SetSprt(id, sprt int32) {
	if p := pm.Get(id); p != nil {
		p.Sprt = int16(sprt)
	}
}

// SetTextureID 设置纹理 (graph) id。
func (pm *PrimManager) SetTextureID(id, textureID int32) {
	if p := pm.Get(id); p != nil {
		p.TextureID = int16(textureID)
	}
}

// SetText 设置文本槽索引。
func (pm *PrimManager) SetText(id, textIndex int32) {
	if p := pm.Get(id); p != nil {
		p.TextIndex = int16(textIndex)
	}
}

// SetTile 设置 tile id (-1 为全局色直绘，见 ColorManager.TileColor)。
func (pm *PrimManager) SetTile(id, tile int32) {
	if p := pm.Get(id); p != nil {
		p.Tile = int16(tile)
	}
}

// SetZ 设置深度。
func (pm *PrimManager) SetZ(id, z int32) {
	if p := pm.Get(id); p != nil {
		p.Z = int16(z)
	}
}

// AddAttr 照 prim_add_attr：Attr |= mask。
func (pm *PrimManager) AddAttr(id int32, mask uint32) {
	if p := pm.Get(id); p != nil {
		p.Attr |= mask
	}
}

// RemoveAttr 照 Rust prim_remove_attr 的实际行为 Attr &= mask (保留 mask 内位)，
// 不是直觉的 &^=：PrimSetText 依赖它以 0xFE 清掉 bit0 而保留 0x40 dirty 位。
// 需真正清位时用 Prim.ClearAttrBits 或 SetAttrVal。
func (pm *PrimManager) RemoveAttr(id int32, mask uint32) {
	if p := pm.Get(id); p != nil {
		p.Attr &= mask
	}
}

// SetAttrVal 照 prim_set_attr：Attr = attr (全覆盖)。
func (pm *PrimManager) SetAttrVal(id, attr int32) {
	if p := pm.Get(id); p != nil {
		p.Attr = uint32(attr)
	}
}

// SetClip 设置扩展裁剪矩形并置 0x40 (Rust Prim 无此字段；legacy PrimSetClip 置 0x40，见文件头)。
func (pm *PrimManager) SetClip(id, x, y, w, h int32) {
	if p := pm.Get(id); p != nil {
		p.ClipX, p.ClipY, p.ClipW, p.ClipH = int16(x), int16(y), int16(w), int16(h)
		p.HasClip = true
		p.ApplyAttr(0x40)
	}
}

// ClearClip 清除扩展裁剪标记。
func (pm *PrimManager) ClearClip(id int32) {
	if p := pm.Get(id); p != nil {
		p.HasClip = false
		p.ClipX, p.ClipY, p.ClipW, p.ClipH = 0, 0, 0, 0
		p.ApplyAttr(0x40)
	}
}

// Clip 返回扩展裁剪矩形与是否有效。
func (pm *PrimManager) Clip(id int32) (x, y, w, h int16, ok bool) {
	if p := pm.Get(id); p != nil && p.HasClip {
		return p.ClipX, p.ClipY, p.ClipW, p.ClipH, true
	}
	return 0, 0, 0, 0, false
}

// SetSnow 照 syscall prim_set_snow 把节点初始化为雪 prim (模式 mode 在 Rust 中只校验 0..1 后丢弃，
// 这里存入管理器侧 SnowStates 供 session 绘制参考)，且 Attr 全清零。
func (pm *PrimManager) SetSnow(id, mode, x, y int32) {
	pm.InitWithType(id, PrimTypeSnow)
	pm.SetOP(id, 0, 0)
	pm.SetAlpha(id, 255)
	pm.SetBlend(id, 0)
	pm.SetRotation(id, 0)
	pm.SetScale(id, 1000, 1000)
	pm.SetUV(id, 0, 0)
	pm.SetSize(id, 0, 0)
	pm.SetPos(id, x, y)
	pm.SetZ(id, 1000)
	pm.SetAttrVal(id, 0)
	if pm.SnowStates == nil {
		pm.SnowStates = make(map[int32]SnowState)
	}
	pm.SnowStates[id] = SnowState{Mode: mode, X: x, Y: y}
}

// GetSnowState 取管理器侧雪状态。
func (pm *PrimManager) GetSnowState(id int32) (SnowState, bool) {
	if pm == nil || pm.SnowStates == nil {
		return SnowState{}, false
	}
	s, ok := pm.SnowStates[id]
	return s, ok
}

// PrimSnapshot 是整池值快照 (供存档)；类型数值以 uint8 照 PrimTypeFromU8 还原会丢失 clip 扩展，
// 故 Prims 保存完整 Prim 值拷贝 (含 clip)。
type PrimSnapshot struct {
	Prims        []Prim
	CustomRootID int16
}

// CaptureSnapshot 值拷贝当前池与自定义根。
func (pm *PrimManager) CaptureSnapshot() PrimSnapshot {
	snap := PrimSnapshot{CustomRootID: pm.CustomRootID, Prims: make([]Prim, len(pm.Prims))}
	for i, p := range pm.Prims {
		if p != nil {
			snap.Prims[i] = *p
		}
	}
	return snap
}

// ApplySnapshot 以值拷贝整池替换 (长度不一致时按快照长度重建池)。
func (pm *PrimManager) ApplySnapshot(snap PrimSnapshot) {
	pm.CustomRootID = snap.CustomRootID
	pm.Prims = make([]*Prim, len(snap.Prims))
	for i := range snap.Prims {
		cp := snap.Prims[i]
		pm.Prims[i] = &cp
	}
}
