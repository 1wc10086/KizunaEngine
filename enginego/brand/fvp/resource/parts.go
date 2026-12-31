package resource

import "fmt"

// Parts 子系统 (parts_manager.rs)：64 个 PartsItem 槽、8 个 PartsMotion 槽、
// slot 分配池。贴图必须是 Multi32Bit NVSG，帧数即 EntryCount。
//
// PartsItem 是单个部件图。Running 在 Rust 中双义：装载时清零，PartsMotionPause 以之
// 作暂停开关 (tick 时 Running=true 的部件运动不推进)；字段保留原名与原义，
// 由 session 的 PartsMotionPause syscall 负责翻转 (见 Manager.SetPaused)。

// PartsItem 是单个部件 (Rust PartsItem)。
type PartsItem struct {
	PrimID           uint16
	R, G, B          uint8
	Running          bool
	TextureName      string
	Loaded           bool
	Textures         []*Image
	Width, Height    uint16
	OffsetX, OffsetY uint16
	Typ              TextureType
	EntryCount       uint32
}

// NewPartsItem 返回空部件。
func NewPartsItem() *PartsItem { return &PartsItem{} }

// Count 返回已解帧数。
func (it *PartsItem) Count() int {
	if it == nil {
		return 0
	}
	return len(it.Textures)
}

// LoadTexture 解 Multi32Bit NVSG (只能是该类型，照 load_texture 的回调判定)，
// 装载后色调回到 100 且 Running 清零 (PartsLoad 重置暂停标志)。
func (it *PartsItem) LoadTexture(fileName string, buff []byte) error {
	nt, err := parseNVSG(fileName, buff)
	if err != nil {
		return err
	}
	if nt.Typ != TextureMulti32Bit {
		return fmt.Errorf("resource: %q: parts texture must be Multi32Bit, got type %d", fileName, uint16(nt.Typ))
	}
	frames := make([]*Image, 0, len(nt.Slices))
	for i := range nt.Slices {
		im, err := nt.GetTexture(i)
		if err != nil {
			return err
		}
		frames = append(frames, im)
	}
	it.Textures = frames
	it.TextureName = fileName
	it.Width, it.Height = nt.Width, nt.Height
	it.OffsetX, it.OffsetY = nt.OffsetX, nt.OffsetY
	it.Typ = nt.Typ
	it.EntryCount = nt.EntryCount
	it.R, it.G, it.B = 100, 100, 100
	it.Running = false
	it.Loaded = true
	return nil
}

// UnloadKeepName 只清帧像素、Loaded/Running 置假，保留名与头部尺寸 (PartsLoad(id,nil) 语义)。
func (it *PartsItem) UnloadKeepName() {
	if it == nil {
		return
	}
	it.Textures = nil
	it.Loaded = false
	it.Running = false
}

// SetColorTone 未装载时直接返回；装载时对每一帧套直通色调并存原值 (Rust set_color_tone)。
func (it *PartsItem) SetColorTone(r, g, b uint8) {
	if it == nil || !it.Loaded {
		return
	}
	// 脚本契约是 0..=200 (parts_manager 套色前经 texture 钳位)，存值也用钳后值。
	cr, cg, cb := clampTone(int32(r)), clampTone(int32(g)), clampTone(int32(b))
	for _, im := range it.Textures {
		applyToneStraight(im, cr, cg, cb)
	}
	it.R, it.G, it.B = uint8(cr), uint8(cg), uint8(cb)
}

// GetTexture 取第 index 帧，越界报错 (Rust get_texture)。
func (it *PartsItem) GetTexture(index int) (*Image, error) {
	if it == nil || index < 0 || index >= len(it.Textures) {
		return nil, fmt.Errorf("resource: parts %q: invalid texture index %d", it.TextureName, index)
	}
	return it.Textures[index], nil
}

// OffsetXSigned/OffsetYSigned 把头部偏移按 i16 解释 (部件允许负偏移部分出界，靠裁剪拷贝)。
func (it *PartsItem) OffsetXSigned() int { return int(int16(it.OffsetX)) }

// OffsetYSigned 同上。
func (it *PartsItem) OffsetYSigned() int { return int(int16(it.OffsetY)) }

// PartsMotion 是部件帧运动槽 (Rust PartsMotion)：elapsed 到 duration 时回调完成。
type PartsMotion struct {
	Running  bool
	PartsID  uint8
	EntryID  uint8
	ID       uint8
	Elapsed  uint32
	Duration uint32
}

// PartsCompleted 是 Tick 返回的完成项 (parts_id, entry_id)：该帧应被叠加到部件 prim 的图上。
type PartsCompleted struct {
	PartsID uint8
	EntryID uint8
}

// PartsManager 持有 64 部件 + 8 运动槽 + 分配池 (Rust new：parts 64、motions 8、pool 0..8)。
type PartsManager struct {
	Items     []*PartsItem
	Motions   []*PartsMotion
	pool      []uint8
	CurrentID uint8
}

// NewPartsManager 建默认 64/8 模型。
func NewPartsManager() *PartsManager {
	pm := &PartsManager{
		Items:   make([]*PartsItem, 64),
		Motions: make([]*PartsMotion, 8),
		pool:    []uint8{0, 1, 2, 3, 4, 5, 6, 7},
	}
	for i := range pm.Items {
		pm.Items[i] = NewPartsItem()
	}
	for i := range pm.Motions {
		pm.Motions[i] = &PartsMotion{ID: uint8(i)}
	}
	return pm
}

// Load 从 VFS 读 name 装入 id 号部件。
func (pm *PartsManager) Load(id uint16, name string, vfs *VFS) error {
	if int(id) >= len(pm.Items) {
		return fmt.Errorf("resource: parts id %d out of range", id)
	}
	buff, err := vfs.ReadFile(name)
	if err != nil {
		return err
	}
	return pm.Items[id].LoadTexture(name, buff)
}

// Get 取部件，越界 nil。
func (pm *PartsManager) Get(id uint8) *PartsItem {
	if pm == nil || int(id) >= len(pm.Items) {
		return nil
	}
	return pm.Items[id]
}

// SetRGB 对部件套色调 (未装载时内部无操作)。
func (pm *PartsManager) SetRGB(id uint16, r, g, b uint8) {
	if int(id) < len(pm.Items) {
		pm.Items[id].SetColorTone(r, g, b)
	}
}

// UnloadKeepName 释放 id 的像素但保留名 (见 PartsItem.UnloadKeepName)。
func (pm *PartsManager) UnloadKeepName(id uint8) {
	if it := pm.Get(id); it != nil {
		it.UnloadKeepName()
	}
}

// SetPaused 翻转部件 Running (PartsMotionPause 的落点：暂停时该部件运动不推进)。
func (pm *PartsManager) SetPaused(partsID uint8, paused bool) {
	if it := pm.Get(partsID); it != nil {
		it.Running = paused
	}
}

// NextFreeID 照 Rust next_free_id(parts_id)：回收该部件的运动槽，恒返回空
// (Option::None)。名字有误导性，它不是“找空闲部件槽”；需要找槽请直接遍历 Items。
// 保留 (uint8,bool) 签名只是为了兼容既有调用方 syscall/parts.go。
func (pm *PartsManager) NextFreeID(partsID uint8) (uint8, bool) {
	pm.FreeMotionForParts(partsID)
	return 0, false
}

// FreeMotionForParts 停掉并回收 partsID 正在跑的运动槽 (Rust unload_motion_for_parts，仅停第一个)。
func (pm *PartsManager) FreeMotionForParts(partsID uint8) {
	for _, m := range pm.Motions {
		if m.Running && m.PartsID == partsID {
			slotID := m.ID
			m.Running = false
			if pm.CurrentID > 0 {
				pm.CurrentID--
				pm.pool[pm.CurrentID] = slotID
			}
			return
		}
	}
}

// SetMotion 给部件登记帧运动 (同部件仅一个，旧运动先停)；池满时 Rust 静默无操作，这里同样返回 nil。
func (pm *PartsManager) SetMotion(partsID, entryID uint8, durMS uint32) error {
	pm.FreeMotionForParts(partsID)
	if int(pm.CurrentID) >= len(pm.pool) {
		return nil
	}
	slotID := pm.pool[pm.CurrentID]
	pm.CurrentID++
	m := pm.Motions[slotID]
	m.ID = slotID
	m.Running = true
	m.PartsID = partsID
	m.EntryID = entryID
	m.Duration = durMS
	m.Elapsed = 0
	return nil
}

// TestMotion 部件是否有运动在跑。
func (pm *PartsManager) TestMotion(partsID uint8) bool {
	for _, m := range pm.Motions {
		if m.Running && m.PartsID == partsID {
			return true
		}
	}
	return false
}

// StopMotion 停掉部件运动并回收槽。
func (pm *PartsManager) StopMotion(partsID uint8) error {
	pm.FreeMotionForParts(partsID)
	return nil
}

// Tick 推进全部运动；duration 非零且 elapsed 到期者回收槽并列入完成表。
// elapsedMS 传 0xFFFFFFFF 即 Rust 的负 elapsed 快进义 (立即完成全部)：由 saturating_add 自然达成
// (除非 duration 恰为 0xFFFFFFFF)。部件 Running=true (暂停) 时跳过推进。
func (pm *PartsManager) Tick(elapsedMS uint32) []PartsCompleted {
	if elapsedMS == 0 {
		return nil
	}
	var completed []PartsCompleted
	for _, m := range pm.Motions {
		if !m.Running {
			continue
		}
		it := pm.Get(m.PartsID)
		if it != nil && it.Running {
			continue
		}
		m.Elapsed = saturatingAddU32(m.Elapsed, elapsedMS)
		if m.Duration != 0 && m.Elapsed >= m.Duration {
			completed = append(completed, PartsCompleted{PartsID: m.PartsID, EntryID: m.EntryID})
			slotID := m.ID
			m.Running = false
			if pm.CurrentID > 0 {
				pm.CurrentID--
				pm.pool[pm.CurrentID] = slotID
			}
		}
	}
	return completed
}

// AssignPrimID 把部件绑定的目标图槽 (prim_id 在 Rust 中直接作图 id 用) 写入部件。
func (pm *PartsManager) AssignPrimID(partsID uint8, primID uint16) {
	if it := pm.Get(partsID); it != nil {
		it.PrimID = primID
	}
}

// ApplyToGraph 把部件 entryID 帧覆盖拷进 dst (Rust draw_parts_to_texture 的图像部分)：
// 未装载/帧越界/dst 未就绪/部件右下溢出 dst 时静默无操作；
// 负偏移经 CopyRect 裁剪。成功后 dst 标记脏 (像素已过叠层，session 不得据原文件重建)。
func (pm *PartsManager) ApplyToGraph(partsID, entryID uint8, dst *GraphBuff) bool {
	it := pm.Get(partsID)
	if it == nil || !it.Loaded || dst == nil || !dst.Ready || dst.Image == nil {
		return false
	}
	if int(entryID) >= len(it.Textures) {
		return false
	}
	dx, dy := it.OffsetXSigned(), it.OffsetYSigned()
	// Rust: 右/下溢出时整帧放弃 (负偏移仍可，只要终点不越界)。
	if dx+int(it.Width) > dst.Image.Width || dy+int(it.Height) > dst.Image.Height {
		return false
	}
	src := &GraphBuff{Image: it.Textures[entryID]}
	src.CopyRect(dst, 0, 0, int(it.Width), int(it.Height), dx, dy)
	return true
}

// PartsItemSnapshot 是单部件存档项 (parts_manager.rs PartsItemSnapshotV1)。
type PartsItemSnapshot struct {
	PrimID      uint16
	R, G, B     uint8
	Running     bool
	TextureName string
	Loaded      bool
}

// PartsMotionSnapshot 是运动槽存档项。
type PartsMotionSnapshot struct {
	Running  bool
	PartsID  uint8
	EntryID  uint8
	ID       uint8
	Elapsed  uint32
	Duration uint32
}

// PartsManagerSnapshot 是整管理器存档项。
type PartsManagerSnapshot struct {
	Items     []PartsItemSnapshot
	Motions   []PartsMotionSnapshot
	Pool      []uint8
	CurrentID uint8
}

// CaptureSnapshot 值拷贝状态 (不含像素)。
func (pm *PartsManager) CaptureSnapshot() PartsManagerSnapshot {
	snap := PartsManagerSnapshot{CurrentID: pm.CurrentID}
	for _, it := range pm.Items {
		snap.Items = append(snap.Items, PartsItemSnapshot{
			PrimID: it.PrimID, R: it.R, G: it.G, B: it.B, Running: it.Running,
			TextureName: it.TextureName, Loaded: it.Loaded,
		})
	}
	for _, m := range pm.Motions {
		snap.Motions = append(snap.Motions, PartsMotionSnapshot{
			Running: m.Running, PartsID: m.PartsID, EntryID: m.EntryID, ID: m.ID,
			Elapsed: m.Elapsed, Duration: m.Duration,
		})
	}
	snap.Pool = append([]uint8(nil), pm.pool...)
	return snap
}

// ApplySnapshot 恢复状态并按 TextureName 经 VFS 重载已装载部件的像素、重放色调 (照 Rust apply_snapshot_v1)；
// 任一重载失败即返回错误 (已恢复部分保留)。
func (pm *PartsManager) ApplySnapshot(snap PartsManagerSnapshot, vfs *VFS) error {
	n := minInt(len(pm.Items), len(snap.Items))
	for i := 0; i < n; i++ {
		s := snap.Items[i]
		it := pm.Items[i]
		it.PrimID, it.R, it.G, it.B, it.Running = s.PrimID, s.R, s.G, s.B, s.Running
		it.TextureName = s.TextureName
		it.Textures = nil
		it.Loaded = false
		if s.Loaded && s.TextureName != "" {
			if err := pm.Load(uint16(i), s.TextureName, vfs); err != nil {
				return err
			}
			it.SetColorTone(s.R, s.G, s.B)
		}
		it.Loaded = s.Loaded
		it.Running = s.Running
	}
	mn := minInt(len(pm.Motions), len(snap.Motions))
	for i := 0; i < mn; i++ {
		*pm.Motions[i] = PartsMotion(snap.Motions[i])
	}
	if len(snap.Pool) > 0 {
		pm.pool = append([]uint8(nil), snap.Pool...)
	}
	pm.CurrentID = snap.CurrentID
	return nil
}
