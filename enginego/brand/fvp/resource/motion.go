package resource

import (
	"fmt"
	"math/rand/v2"
	"sort"
)

// Motion 子系统 (motion_manager/ 各子文件)。统一 Tick 语义：
//   - flag=false (常态)：自身或任一祖先 Paused 则跳过本帧推进 (运动保持)。
//   - flag=true (should_break/自定义根遍历模式)：祖先链须经过 CustomRootID 才推进。
//   - elapsed<0 (快进脉冲) 或 elapsed 累计 >= duration：直接写终值并结束；reverse 时负步长取正。
// 每类运动写回 Prim 并置 Attr 0x40 (脏位)。
//
// 缓动公式 (normal_move.rs / rotation_move.rs / s2_move.rs / z_move.rs / v3d.rs 同构，i64 整数除法)：
//   Linear:     src + delta*e/d
//   Accelerate: src + delta*e*e/(d*d)
//   Decelerate: dst - delta*(d-e)^2/(d*d)
//   Rebound:    前半 e<=d/2: src + (delta/2)*e^2/(d/2)^2；后半: dst - (delta-delta/2)*(d-e)^2/(d-d/2)^2
//   Bounce:     前半: src + delta/2 - (delta/2)*(d/2-e)^2/(d/2)^2
//               后半: src + delta/2 + (delta-delta/2)*(e-d/2)^2/(d-d/2)^2

// AlphaMotionType (alpha.rs)：0 Linear, 1 Immediate (每 tick 写 src_alpha，怪异但照原文)。
type AlphaMotionType int32

const (
	AlphaLinear    AlphaMotionType = 0
	AlphaImmediate AlphaMotionType = 1
)

// MoveMotionType (normal_move.rs)：0 None，1 Linear，2 Accelerate，3 Decelerate，4 Rebound，5 Bounce。
type MoveMotionType int32

const (
	MoveNone       MoveMotionType = 0
	MoveLinear     MoveMotionType = 1
	MoveAccelerate MoveMotionType = 2
	MoveDecelerate MoveMotionType = 3
	MoveRebound    MoveMotionType = 4
	MoveBounce     MoveMotionType = 5
)

// RotationMotionType (rotation_move.rs)：数值同 MoveMotionType。
type RotationMotionType int32

const (
	RotationNone       RotationMotionType = 0
	RotationLinear     RotationMotionType = 1
	RotationAccelerate RotationMotionType = 2
	RotationDecelerate RotationMotionType = 3
	RotationRebound    RotationMotionType = 4
	RotationBounce     RotationMotionType = 5
)

// ScaleMotionType (s2_move.rs)：数值同 MoveMotionType，作用于 FactorX/Y (1000=1.0)。
type ScaleMotionType int32

const (
	ScaleNone       ScaleMotionType = 0
	ScaleLinear     ScaleMotionType = 1
	ScaleAccelerate ScaleMotionType = 2
	ScaleDecelerate ScaleMotionType = 3
	ScaleRebound    ScaleMotionType = 4
	ScaleBounce     ScaleMotionType = 5
)

// ZMotionType (z_move.rs)：数值同 MoveMotionType，作用于 Prim.Z。
type ZMotionType int32

const (
	ZNone       ZMotionType = 0
	ZLinear     ZMotionType = 1
	ZAccelerate ZMotionType = 2
	ZDecelerate ZMotionType = 3
	ZRebound    ZMotionType = 4
	ZBounce     ZMotionType = 5
)

// V3dMotionType (v3d.rs)：数值同 MoveMotionType，作用于容器当前 (x,y,z) 而非单个 Prim。
type V3dMotionType int32

const (
	V3dNone       V3dMotionType = 0
	V3dLinear     V3dMotionType = 1
	V3dAccelerate V3dMotionType = 2
	V3dDecelerate V3dMotionType = 3
	V3dRebound    V3dMotionType = 4
	V3dBounce     V3dMotionType = 5
)

// DissolveType (motion_manager/mod.rs)：0 None,1 Static,2 ColoredFadeIn,3 ColoredFadeOut,
// 4 MaskFadeIn,5 MaskFadeInOut,6 MaskFadeOut。
type DissolveType int32

const (
	DissolveNone           DissolveType = 0
	DissolveStatic         DissolveType = 1
	DissolveColoredFadeIn  DissolveType = 2
	DissolveColoredFadeOut DissolveType = 3
	DissolveMaskFadeIn     DissolveType = 4
	DissolveMaskFadeInOut  DissolveType = 5
	DissolveMaskFadeOut    DissolveType = 6
)

// AlphaMotion 是 alpha 运动槽 (alpha.rs AlphaMotion)。
type AlphaMotion struct {
	ID       uint16
	PrimID   int32
	Running  bool
	Reverse  bool
	SrcAlpha uint8
	DstAlpha uint8
	Duration int32
	Elapsed  int32
	Type     AlphaMotionType
}

// MoveMotion 是位移运动槽 (normal_move.rs)。
type MoveMotion struct {
	ID         uint16
	PrimID     int32
	Running    bool
	Reverse    bool
	SrcX, SrcY int32
	DstX, DstY int32
	Duration   int32
	Elapsed    int32
	Type       MoveMotionType
}

// RotationMotion 是旋转运动槽 (rotation_move.rs)。
type RotationMotion struct {
	ID       uint16
	PrimID   int32
	Running  bool
	Reverse  bool
	SrcAngle int16
	DstAngle int16
	Duration int32
	Elapsed  int32
	Type     RotationMotionType
}

// ScaleMotion 是缩放运动槽 (s2_move.rs，写 FactorX/Y)。
type ScaleMotion struct {
	ID           uint16
	PrimID       int32
	Running      bool
	Reverse      bool
	SrcFX, SrcFY int16
	DstFX, DstFY int16
	Duration     int32
	Elapsed      int32
	Type         ScaleMotionType
}

// ZMotion 是深度运动槽 (z_move.rs，写 Prim.Z)。
type ZMotion struct {
	ID         uint16
	PrimID     int32
	Running    bool
	Reverse    bool
	SrcZ, DstZ int16
	Duration   int32
	Elapsed    int32
	Type       ZMotionType
}

// V3DMotion 是全局三维偏移运动 (v3d.rs)，单例非池。
type V3DMotion struct {
	Reverse    bool
	SrcX, DstX int32
	SrcY, DstY int32
	SrcZ, DstZ int32
	Duration   int32
	Elapsed    int32
	Type       V3dMotionType
	Paused     bool
}

// AnimStep 是精灵帧动画的一步：把 prim.Sprt 设为该 sprt prim，显示 TimeMS 毫秒 (anim.rs)。
type AnimStep struct {
	SprtPrimID int32
	TimeMS     int32
}

// AnimMotion 是精灵帧动画序列 (anim.rs SpriteAnim)：Once 放完停末帧，Loop 回绕。
type AnimMotion struct {
	PrimID     int32
	Loop       bool
	Steps      []AnimStep
	Current    int
	TimeLeftMS int32
	Running    bool
}

// DissolveState 是第一套溶解 (脚本 Dissolve) 的状态 (motion_manager/mod.rs 字段子集)。
// Active = Type 不在 {None,Static} (过渡中)。
type DissolveState struct {
	Active     bool
	Type       int
	Serial     uint32
	ColorID    int32
	MaskGraph  int32
	Alpha      float32
	DurationMS uint32
	ElapsedMS  uint32
}

// DissolveSnapshot 是溶解存档项 (Dissolve1SnapshotV1 的标量部分)。
type DissolveSnapshot struct {
	Type       int
	ColorID    int32
	MaskGraph  int32
	Serial     uint32
	DurationMS uint32
	ElapsedMS  uint32
	Alpha      float32
}

// Dissolve2State 是第二套溶解 (引擎内遮罩淡入淡出)：模式 0=off,1=hold,2=fade-out,3=fade-in。
type Dissolve2State struct {
	Mode           uint8
	ColorID        uint32
	DurationMS     uint32
	ElapsedMS      uint32
	Alpha          float32
	PendingFadeOut bool
}

// StartHold 进入不透明保持。
func (d *Dissolve2State) StartHold(colorID uint32) {
	d.Mode, d.ColorID, d.DurationMS, d.ElapsedMS, d.Alpha, d.PendingFadeOut = 1, colorID, 1, 0, 1.0, false
}

// StartFadeIn 透明→不透明 (模式3)。
func (d *Dissolve2State) StartFadeIn(colorID, durationMS uint32) {
	d.Mode, d.ColorID, d.DurationMS, d.ElapsedMS, d.Alpha, d.PendingFadeOut = 3, colorID, maxU32(durationMS, 1), 0, 0, false
}

// StartFadeOut 不透明→透明 (模式2)，保留当前 ColorID。
func (d *Dissolve2State) StartFadeOut(durationMS uint32) {
	d.Mode, d.DurationMS, d.ElapsedMS, d.Alpha, d.PendingFadeOut = 2, maxU32(durationMS, 1), 0, 1.0, false
}

// StartInOut 先淡入到不透明再自动转淡出 (读档黑场揭开惯用法)。
func (d *Dissolve2State) StartInOut(colorID, durationMS uint32) {
	d.StartFadeIn(colorID, durationMS)
	d.PendingFadeOut = true
}

// Tick 是 TickDissolve2Node 的短名别名 (推进溶解2，逻辑照 dissolve2.rs tick)。
func (d *Dissolve2State) Tick(elapsedMS uint32) { d.TickDissolve2Node(elapsedMS) }

// TickDissolve2Node 推进溶解2 (逻辑照 dissolve2.rs tick)。
func (d *Dissolve2State) TickDissolve2Node(elapsedMS uint32) {
	if d.Mode == 0 {
		d.Alpha, d.PendingFadeOut = 0, false
		return
	}
	if d.Mode == 1 {
		d.Alpha, d.PendingFadeOut = 1.0, false
		return
	}
	if elapsedMS == 0xFFFFFFFF {
		d.ElapsedMS = d.DurationMS
	} else {
		d.ElapsedMS = saturatingAddU32(d.ElapsedMS, elapsedMS)
	}
	dur := maxU32(d.DurationMS, 1)
	t := clamp01(float32(d.ElapsedMS) / float32(dur))
	switch d.Mode {
	case 3:
		d.Alpha = t
		if d.ElapsedMS >= dur {
			d.Alpha = 1.0
			if d.PendingFadeOut {
				d.PendingFadeOut = false
				d.Mode, d.ElapsedMS = 2, 0
			} else {
				d.Mode = 1
			}
		}
	case 2:
		d.Alpha = 1.0 - t
		if d.ElapsedMS >= dur {
			d.Mode, d.Alpha, d.PendingFadeOut = 0, 0, false
		}
	default:
		d.Mode, d.Alpha, d.PendingFadeOut = 0, 0, false
	}
}

// IsTransitioning 溶解2 是否在过渡 (模式2/3)。
func (d *Dissolve2State) IsTransitioning() bool { return d.Mode == 2 || d.Mode == 3 }

// SnowFlake 是单片雪粒子状态 (snow.rs SnowFlake)：周期/位置/-variant。
type SnowFlake struct {
	VariantIdx uint32
	Period     float32
	X, Y       float32
}

// SnowMotion 是单套雪的控制+粒子状态 (snow.rs SnowMotion)；只存状态不绘制，绘制由 session 按 Flakes/FilePtrs 做。
type SnowMotion struct {
	Revision uint64
	Flakes                 []SnowFlake
	FlakePtrs              []int
	Enabled                bool
	GameW                  int32 // game_w_override，0=用屏幕宽
	GameH                  int32
	TextureID              int32
	FlakeW                 int32
	FlakeH                 int32
	VariantCount           int32
	PeriodMin              int32
	PeriodMax              int32
	TimeOverride           int32
	FlakeCount             int32
	BaseYPerPeriod         int32
	BaseXPerPeriod         int32
	AccelParam             int32
	JitterAmplitude        int32
	ColorR, ColorG, ColorB int32
	rngState               uint32 // Kept across Kizuna saves so the animation can resume.
}

// NewSnowMotion 建一套雪 (延迟初始化粒子数组，SetSnowMotion 时按参数播种)。
func NewSnowMotion() *SnowMotion {
	return &SnowMotion{
		Flakes: make([]SnowFlake, 1024), FlakePtrs: make([]int, 1024),
		VariantCount: 1, PeriodMin: 1, PeriodMax: 1,
		ColorR: 255, ColorG: 255, ColorB: 255, rngState: rand.Uint32() | 1,
	}
}

// LipFrame 是口型动画的一帧 (图 id + 时长 ms)。
type LipFrame struct {
	GraphID int32
	DurMS   uint32
}

// LipSlot 是口型槽 (lip.rs LipSlot)：kind 0=空 1=已配 2=lipsync 激活中。
type LipSlot struct {
	PrimID   int32
	BGMSlot  int32 // bgm_slot (0..3)
	Kind     uint8
	Frames   [4]LipFrame
	CurFrame uint8
	AccMS    uint32
	Running  uint8
}

// MotionManager 聚合全部运动容器与 Prim/Graph/Parts 指针 (session 传 prims/graphs，nil 时自建 4096)。
type MotionManager struct {
	Prims  *PrimManager
	Graphs *GraphSlots
	Parts  *PartsManager
	Text   *TextManager
	Colors *ColorManager
	Gaiji  *GaijiManager

	// BGMPlaying (4 槽) 供口型 Tick；ScreenWidth/Height 供雪更新 (0 时雪用其 override 或 800x600)。
	BGMPlaying                []bool
	ScreenWidth, ScreenHeight int32
	// LipFreeze 为真时口型不推进。
	LipFreeze bool

	alphas    []AlphaMotion
	moves     []MoveMotion
	rots      []RotationMotion
	scales    []ScaleMotion
	zs        []ZMotion
	anims     []AnimMotion
	lips      [4]LipSlot
	snows     [2]*SnowMotion
	v3d       V3DMotion
	v3dCur    [3]int32
	Dissolve     DissolveState
	DissolveMask *GraphBuff
	Dissolve2    Dissolve2State
	MaskPrim     *Prim
}

// NewMotionManager 按 Rust MotionManager::new 的容器容量建池：alpha 256、move/rot/scale/z 各 512、
// anim 变长、lip 4 槽、snow 2 套、图槽当 graphs 为 nil 时 4096 (由 GraphSlots 自理)。
func NewMotionManager(prims *PrimManager, graphs *GraphSlots) *MotionManager {
	if prims == nil {
		prims = NewPrimManager()
	}
	if graphs == nil {
		graphs = NewGraphSlots(4096)
	}
	mm := &MotionManager{
		Prims: prims, Graphs: graphs, Parts: NewPartsManager(),
		Text: NewTextManager(), Colors: NewColorManager(), Gaiji: NewGaijiManager(),
		alphas: make([]AlphaMotion, 256), moves: make([]MoveMotion, 512),
		rots: make([]RotationMotion, 512), scales: make([]ScaleMotion, 512),
		zs:       make([]ZMotion, 512),
		MaskPrim: NewPrim(),
	}
	for i := 0; i < 2; i++ {
		mm.snows[i] = NewSnowMotion()
	}
	for i := range mm.lips {
		mm.lips[i].PrimID = -1
	}
	mm.Dissolve2.DurationMS = 1
	return mm
}

func saturatingAddU32(a, b uint32) uint32 {
	s := a + b
	if s < a {
		return 0xFFFFFFFF
	}
	return s
}

func maxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// shouldSkipUpdate 是各容器 update 前置门控 (normal_move.rs should_skip_update 同构实现)。
func (mm *MotionManager) shouldSkipUpdate(primID int32, flag bool) bool {
	pm := mm.Prims
	if pm == nil || pm.Get(primID) == nil {
		return true
	}
	if flag {
		root := pm.CustomRootID
		if root == 0 {
			return true
		}
		parent := pm.Get(primID).Parent
		if parent == InvalidPrimHandle {
			return true
		}
		for cur := parent; cur != InvalidPrimHandle; {
			if cur == root {
				return false
			}
			p := pm.Get(int32(cur))
			if p == nil {
				return true
			}
			cur = p.Parent
		}
		return true
	}
	for cur := primID; ; {
		p := pm.Get(cur)
		if p == nil || p.Paused {
			return true
		}
		if p.Parent == InvalidPrimHandle {
			return false
		}
		cur = int32(p.Parent)
	}
}

func isPausedByAncestors(pm *PrimManager, primID int32) bool {
	for cur := primID; ; {
		p := pm.Get(cur)
		if p == nil || p.Paused {
			return true
		}
		if p.Parent == InvalidPrimHandle {
			return false
		}
		cur = int32(p.Parent)
	}
}

// interpEased 按文件头公式在 src→dst 间以 e/d 插值 (typ 1..5，None 回 dst)。
func interpEased(src, dst, e, d int64, typ int32) int64 {
	if d <= 0 {
		return dst
	}
	delta := dst - src
	switch typ {
	case 1: // Linear
		return src + delta*e/d
	case 2: // Accelerate
		return src + delta*e*e/(d*d)
	case 3: // Decelerate
		return dst - delta*(d-e)*(d-e)/(d*d)
	case 4: // Rebound
		halfDelta := delta / 2
		halfDur := d / 2
		if e > halfDur {
			denom := (d - halfDur) * (d - halfDur)
			if denom == 0 {
				return dst
			}
			t := (d - e) * (d - e)
			return dst - (delta-halfDelta)*t/denom
		}
		if halfDur == 0 {
			return src
		}
		return src + halfDelta*e*e/(halfDur*halfDur)
	case 5: // Bounce
		halfDelta := delta / 2
		halfDur := d / 2
		if e > halfDur {
			denom := (d - halfDur) * (d - halfDur)
			if denom == 0 {
				return dst
			}
			t := (e - halfDur) * (e - halfDur)
			return halfDelta + src + (delta-halfDelta)*t/denom
		}
		if halfDur == 0 {
			return src + halfDelta
		}
		t := (halfDur - e) * (halfDur - e)
		return halfDelta + src - halfDelta*t/(halfDur*halfDur)
	default:
		return dst
	}
}

// motionExtra 解析 Set*Motion 的可选尾参：[type, reverse]，类型可为各枚举/整数，
// 缺省 Linear+不反转。Rust 签名分别为 (…, anm_type, reverse)；契约简写 (from,to,dur) 时即缺省。
func motionExtra(extra []interface{}, defType int32) (int32, bool) {
	typ := defType
	reverse := false
	if len(extra) > 0 {
		typ = anyToInt32(extra[0])
	}
	if len(extra) > 1 {
		if b, ok := extra[1].(bool); ok {
			reverse = b
		} else {
			reverse = anyToInt32(extra[1]) != 0
		}
	}
	return typ, reverse
}

func anyToInt32(v interface{}) int32 {
	switch n := v.(type) {
	case int32:
		return n
	case int:
		return int32(n)
	case int64:
		return int32(n)
	case uint32:
		return int32(n)
	case uint8:
		return int32(n)
	case int16:
		return int32(n)
	case AlphaMotionType:
		return int32(n)
	case MoveMotionType:
		return int32(n)
	case RotationMotionType:
		return int32(n)
	case ScaleMotionType:
		return int32(n)
	case ZMotionType:
		return int32(n)
	case V3dMotionType:
		return int32(n)
	case bool:
		if n {
			return 1
		}
		return 0
	default:
		return 0
	}
}

// --- Alpha (alpha.rs container 256，同 prim 复用槽) ---

// SetAlphaMotion 登记 alpha 运动。Rust 签名 (prim_id, src_alpha, dst_alpha, duration, anm_type, reverse)：
// 尾参 type/reverse 可选给 (AlphaMotionType, bool)，缺省 Linear。
func (mm *MotionManager) SetAlphaMotion(primID int32, from, to, dur int32, extra ...interface{}) error {
	typ, reverse := motionExtra(extra, int32(AlphaLinear))
	// 同 prim 已有在跑 alpha 时先停并复用 (next_free_id 语义)。
	for i := range mm.alphas {
		if mm.alphas[i].Running && mm.alphas[i].PrimID == primID {
			mm.alphas[i].Running = false
			break
		}
	}
	for i := range mm.alphas {
		if !mm.alphas[i].Running {
			mm.alphas[i] = AlphaMotion{
				ID: uint16(i), PrimID: primID, Running: true, Reverse: reverse,
				SrcAlpha: uint8(from), DstAlpha: uint8(to), Duration: dur, Type: AlphaMotionType(typ),
			}
			return nil
		}
	}
	return fmt.Errorf("resource: alpha motion pool exhausted")
}

// StopAlphaMotion 停掉 prim 的 alpha 运动。
func (mm *MotionManager) StopAlphaMotion(primID int32) error {
	for i := range mm.alphas {
		if mm.alphas[i].Running && mm.alphas[i].PrimID == primID {
			mm.alphas[i].Running = false
			break
		}
	}
	return nil
}

// TestAlphaMotion prim 的 alpha 运动是否在跑。
func (mm *MotionManager) TestAlphaMotion(primID int32) bool {
	for i := range mm.alphas {
		if mm.alphas[i].Running && mm.alphas[i].PrimID == primID {
			return true
		}
	}
	return false
}

func (mm *MotionManager) tickAlphas(elapsed int32, flag bool) {
	for i := range mm.alphas {
		m := &mm.alphas[i]
		if !m.Running {
			continue
		}
		if m.PrimID == int32(InvalidPrimHandle) || mm.shouldSkipUpdate(m.PrimID, flag) {
			continue
		}
		p := mm.Prims.Get(m.PrimID)
		if p == nil {
			continue
		}
		p.ApplyAttr(0x40)
		step := elapsed
		if m.Reverse && step < 0 {
			step = -step
		}
		m.Elapsed += step
		if step < 0 || m.Elapsed >= m.Duration {
			p.Alpha = m.DstAlpha
			m.Running = false
			continue
		}
		if m.Type == AlphaImmediate {
			p.Alpha = m.SrcAlpha // Rust 非 Linear 分支原样：写 src
		} else if m.Duration > 0 {
			alpha := int32(m.SrcAlpha) + (int32(m.DstAlpha)-int32(m.SrcAlpha))*m.Elapsed/m.Duration
			p.Alpha = uint8(alpha)
		} else {
			p.Alpha = m.DstAlpha
		}
	}
}

// --- Move (normal_move.rs container 512) ---

// SetMoveMotion 登记位移。Rust 签名 (prim_id, src_x, src_y, dst_x, dst_y, duration, anm_type, reverse)，
// 尾参 (MoveMotionType, bool) 可选，缺省 Linear。
func (mm *MotionManager) SetMoveMotion(primID, srcX, srcY, dstX, dstY, dur int32, extra ...interface{}) error {
	typ, reverse := motionExtra(extra, int32(MoveLinear))
	_ = mm.StopMoveMotion(primID)
	for i := range mm.moves {
		if !mm.moves[i].Running {
			mm.moves[i] = MoveMotion{
				ID: uint16(i), PrimID: primID, Running: true, Reverse: reverse,
				SrcX: srcX, SrcY: srcY, DstX: dstX, DstY: dstY, Duration: dur, Type: MoveMotionType(typ),
			}
			return nil
		}
	}
	return nil // Rust 池满静默返回 (free_ids.pop 为 None 时 Ok)
}

// StopMoveMotion 停位移 (并复位槽 Type=None，id 归还)。
func (mm *MotionManager) StopMoveMotion(primID int32) error {
	for i := range mm.moves {
		if mm.moves[i].isRunningFor(primID) {
			id := mm.moves[i].ID
			mm.moves[i] = MoveMotion{ID: id}
			break
		}
	}
	return nil
}

func (m *MoveMotion) isRunningFor(primID int32) bool {
	return m.Running && m.PrimID == primID && m.Type != MoveNone
}

// TestMoveMotion 位移是否在跑 (Type!=None 才算)。
func (mm *MotionManager) TestMoveMotion(primID int32) bool {
	for i := range mm.moves {
		if mm.moves[i].isRunningFor(primID) {
			return true
		}
	}
	return false
}

func (mm *MotionManager) tickMoves(elapsed int32, flag bool) {
	for i := range mm.moves {
		m := &mm.moves[i]
		if !m.Running || m.Type == MoveNone || m.PrimID == int32(InvalidPrimHandle) {
			continue
		}
		if mm.shouldSkipUpdate(m.PrimID, flag) {
			continue
		}
		dt := elapsed
		if m.Reverse && dt < 0 {
			dt = -dt
		}
		m.Elapsed += dt
		p := mm.Prims.Get(m.PrimID)
		if p == nil {
			continue
		}
		if dt < 0 || m.Elapsed >= m.Duration {
			p.ApplyAttr(0x40)
			p.X, p.Y = int16(m.DstX), int16(m.DstY)
			id := m.ID
			*m = MoveMotion{ID: id}
			continue
		}
		e, d := int64(m.Elapsed), int64(m.Duration)
		x := interpEased(int64(m.SrcX), int64(m.DstX), e, d, int32(m.Type))
		y := interpEased(int64(m.SrcY), int64(m.DstY), e, d, int32(m.Type))
		p.ApplyAttr(0x40)
		p.X, p.Y = int16(x), int16(y)
	}
}

// --- Rotation (rotation_move.rs，写 Rotation) ---

// SetRotationMotion 登记旋转。Rust (prim_id, src_angle i16, dest_angle i16, duration, typ, reverse)。
func (mm *MotionManager) SetRotationMotion(primID, from, to, dur int32, extra ...interface{}) error {
	typ, reverse := motionExtra(extra, int32(RotationLinear))
	_ = mm.StopRotationMotion(primID)
	for i := range mm.rots {
		if !mm.rots[i].Running {
			mm.rots[i] = RotationMotion{
				ID: uint16(i), PrimID: primID, Running: true, Reverse: reverse,
				SrcAngle: int16(from), DstAngle: int16(to), Duration: dur, Type: RotationMotionType(typ),
			}
			return nil
		}
	}
	return nil
}

// StopRotationMotion 停旋转。
func (mm *MotionManager) StopRotationMotion(primID int32) error {
	for i := range mm.rots {
		m := &mm.rots[i]
		if m.Running && m.PrimID == primID && m.Type != RotationNone {
			id := m.ID
			*m = RotationMotion{ID: id}
			break
		}
	}
	return nil
}

// TestRotationMotion 旋转是否在跑。
func (mm *MotionManager) TestRotationMotion(primID int32) bool {
	for i := range mm.rots {
		m := &mm.rots[i]
		if m.Running && m.PrimID == primID && m.Type != RotationNone {
			return true
		}
	}
	return false
}

func (mm *MotionManager) tickRotations(elapsed int32, flag bool) {
	for i := range mm.rots {
		m := &mm.rots[i]
		if !m.Running || m.Type == RotationNone || m.PrimID == int32(InvalidPrimHandle) {
			continue
		}
		if mm.shouldSkipUpdate(m.PrimID, flag) {
			continue
		}
		dt := elapsed
		if m.Reverse && dt < 0 {
			dt = -dt
		}
		m.Elapsed += dt
		p := mm.Prims.Get(m.PrimID)
		if p == nil {
			continue
		}
		if dt < 0 || m.Elapsed >= m.Duration {
			p.ApplyAttr(0x40)
			p.Rotation = m.DstAngle
			id := m.ID
			*m = RotationMotion{ID: id}
			continue
		}
		r := interpEased(int64(m.SrcAngle), int64(m.DstAngle), int64(m.Elapsed), int64(m.Duration), int32(m.Type))
		p.ApplyAttr(0x40)
		p.Rotation = int16(r)
	}
}

// --- Scale/S2 (s2_move.rs，写 FactorX/Y) ---

// SetScaleMotion 登记缩放。Rust (prim_id, src_w, src_h, dst_w, dst_h, duration, typ, reverse)，因子原为 i32 转 i16。
func (mm *MotionManager) SetScaleMotion(primID, srcFX, srcFY, dstFX, dstFY, dur int32, extra ...interface{}) error {
	typ, reverse := motionExtra(extra, int32(ScaleLinear))
	_ = mm.StopScaleMotion(primID)
	for i := range mm.scales {
		if !mm.scales[i].Running {
			mm.scales[i] = ScaleMotion{
				ID: uint16(i), PrimID: primID, Running: true, Reverse: reverse,
				SrcFX: int16(srcFX), SrcFY: int16(srcFY), DstFX: int16(dstFX), DstFY: int16(dstFY),
				Duration: dur, Type: ScaleMotionType(typ),
			}
			return nil
		}
	}
	return nil
}

// StopScaleMotion 停缩放。
func (mm *MotionManager) StopScaleMotion(primID int32) error {
	for i := range mm.scales {
		m := &mm.scales[i]
		if m.Running && m.PrimID == primID && m.Type != ScaleNone {
			id := m.ID
			*m = ScaleMotion{ID: id}
			break
		}
	}
	return nil
}

// TestScaleMotion 缩放是否在跑。
func (mm *MotionManager) TestScaleMotion(primID int32) bool {
	for i := range mm.scales {
		m := &mm.scales[i]
		if m.Running && m.PrimID == primID && m.Type != ScaleNone {
			return true
		}
	}
	return false
}

func (mm *MotionManager) tickScales(elapsed int32, flag bool) {
	for i := range mm.scales {
		m := &mm.scales[i]
		if !m.Running || m.Type == ScaleNone || m.PrimID == int32(InvalidPrimHandle) {
			continue
		}
		if mm.shouldSkipUpdate(m.PrimID, flag) {
			continue
		}
		dt := elapsed
		if m.Reverse && dt < 0 {
			dt = -dt
		}
		m.Elapsed += dt
		p := mm.Prims.Get(m.PrimID)
		if p == nil {
			continue
		}
		if dt < 0 || m.Elapsed >= m.Duration {
			p.ApplyAttr(0x40)
			p.FactorX, p.FactorY = m.DstFX, m.DstFY
			id := m.ID
			*m = ScaleMotion{ID: id}
			continue
		}
		e, d := int64(m.Elapsed), int64(m.Duration)
		fx := interpEased(int64(m.SrcFX), int64(m.DstFX), e, d, int32(m.Type))
		fy := interpEased(int64(m.SrcFY), int64(m.DstFY), e, d, int32(m.Type))
		p.ApplyAttr(0x40)
		p.FactorX, p.FactorY = int16(fx), int16(fy)
	}
}

// --- Z (z_move.rs，写 Prim.Z) ---

// SetZMotion 登记深度。Rust (prim_id, src_z i16, dst_z i16, duration, typ, reverse)。
func (mm *MotionManager) SetZMotion(primID, srcZ, dstZ, dur int32, extra ...interface{}) error {
	typ, reverse := motionExtra(extra, int32(ZLinear))
	_ = mm.StopZMotion(primID)
	for i := range mm.zs {
		if !mm.zs[i].Running {
			mm.zs[i] = ZMotion{
				ID: uint16(i), PrimID: primID, Running: true, Reverse: reverse,
				SrcZ: int16(srcZ), DstZ: int16(dstZ), Duration: dur, Type: ZMotionType(typ),
			}
			return nil
		}
	}
	return nil
}

// StopZMotion 停深度运动。
func (mm *MotionManager) StopZMotion(primID int32) error {
	for i := range mm.zs {
		m := &mm.zs[i]
		if m.Running && m.PrimID == primID && m.Type != ZNone {
			id := m.ID
			*m = ZMotion{ID: id}
			break
		}
	}
	return nil
}

// TestZMotion 深度运动是否在跑。
func (mm *MotionManager) TestZMotion(primID int32) bool {
	for i := range mm.zs {
		m := &mm.zs[i]
		if m.Running && m.PrimID == primID && m.Type != ZNone {
			return true
		}
	}
	return false
}

func (mm *MotionManager) tickZs(elapsed int32, flag bool) {
	for i := range mm.zs {
		m := &mm.zs[i]
		if !m.Running || m.Type == ZNone || m.PrimID == int32(InvalidPrimHandle) {
			continue
		}
		if mm.shouldSkipUpdate(m.PrimID, flag) {
			continue
		}
		dt := elapsed
		if m.Reverse && dt < 0 {
			dt = -dt
		}
		m.Elapsed += dt
		p := mm.Prims.Get(m.PrimID)
		if p == nil {
			continue
		}
		if dt < 0 || m.Elapsed >= m.Duration {
			p.ApplyAttr(0x40)
			p.Z = m.DstZ
			id := m.ID
			*m = ZMotion{ID: id}
			continue
		}
		z := interpEased(int64(m.SrcZ), int64(m.DstZ), int64(m.Elapsed), int64(m.Duration), int32(m.Type))
		p.ApplyAttr(0x40)
		p.Z = int16(z)
	}
}

// --- V3D (v3d.rs，单例运动 + 当前值存储) ---

// SetV3DMotion 登记三维运动。Rust (dest_x,dest_y,dest_z,duration,typ,reverse)：
// 已在跑时先 snap 到旧终点 (stop_motion 的跳变语义)，src 取当前值。尾参可缺省 (Linear)。
func (mm *MotionManager) SetV3DMotion(dstX, dstY, dstZ, dur int32, extra ...interface{}) error {
	typ, reverse := motionExtra(extra, int32(V3dLinear))
	if mm.v3d.Type != V3dNone {
		mm.v3d.Type = V3dNone
		mm.v3dCur = [3]int32{mm.v3d.DstX, mm.v3d.DstY, mm.v3d.DstZ}
	}
	mm.v3d.SrcX, mm.v3d.SrcY, mm.v3d.SrcZ = mm.v3dCur[0], mm.v3dCur[1], mm.v3dCur[2]
	mm.v3d.DstX, mm.v3d.DstY, mm.v3d.DstZ = dstX, dstY, dstZ
	mm.v3d.Duration, mm.v3d.Type, mm.v3d.Reverse, mm.v3d.Elapsed = dur, V3dMotionType(typ), reverse, 0
	return nil
}

// StopV3DMotion 停止并 snap 当前值到终点。
func (mm *MotionManager) StopV3DMotion() error {
	if mm.v3d.Type != V3dNone {
		mm.v3d.Type = V3dNone
		mm.v3dCur = [3]int32{mm.v3d.DstX, mm.v3d.DstY, mm.v3d.DstZ}
	}
	return nil
}

// TestV3DMotion 是否在跑。
func (mm *MotionManager) TestV3DMotion() bool { return mm.v3d.Type != V3dNone }

// SetV3D 直接设当前三维值 (不启运动，Rust set_v3d)。
func (mm *MotionManager) SetV3D(x, y, z int32) { mm.v3dCur = [3]int32{x, y, z} }

// GetV3DX 取当前 x (Rust get_v3d_x)。
func (mm *MotionManager) GetV3DX() int32 { return mm.v3dCur[0] }

// GetV3DY 取当前 y。
func (mm *MotionManager) GetV3DY() int32 { return mm.v3dCur[1] }

// GetV3DZ 取当前 z。
func (mm *MotionManager) GetV3DZ() int32 { return mm.v3dCur[2] }

// SetV3DMotionPaused 暂停/恢复三维运动。
func (mm *MotionManager) SetV3DMotionPaused(pause bool) { mm.v3d.Paused = pause }

// GetV3DMotionPaused 查暂停态。
func (mm *MotionManager) GetV3DMotionPaused() bool { return mm.v3d.Paused }

func (mm *MotionManager) tickV3D(elapsed int32, flag bool) {
	if mm.v3d.Type == V3dNone || mm.v3d.Paused || flag {
		return
	}
	// Rust: 先把所有 attr&4 的 prim 置 0x40 (V3D 启用者本帧重算)。
	// 0 号 prim 是保留根，Rust 的 for_each_prim 明确跳过 idx==0，这里同样跳过。
	if mm.Prims != nil {
		for i, p := range mm.Prims.Prims {
			if i == 0 {
				continue
			}
			if p != nil && p.Attr&4 != 0 {
				p.Attr |= 0x40
			}
		}
	}
	e := elapsed
	if mm.v3d.Reverse && e < 0 {
		e = -e
	}
	mm.v3d.Elapsed += e
	if e < 0 || mm.v3d.Elapsed >= mm.v3d.Duration {
		_ = mm.StopV3DMotion()
		return
	}
	el, du := int64(mm.v3d.Elapsed), int64(mm.v3d.Duration)
	mm.v3dCur[0] = int32(interpEased(int64(mm.v3d.SrcX), int64(mm.v3d.DstX), el, du, int32(mm.v3d.Type)))
	mm.v3dCur[1] = int32(interpEased(int64(mm.v3d.SrcY), int64(mm.v3d.DstY), el, du, int32(mm.v3d.Type)))
	mm.v3dCur[2] = int32(interpEased(int64(mm.v3d.SrcZ), int64(mm.v3d.DstZ), el, du, int32(mm.v3d.Type)))
}

// --- Anim (anim.rs) ---

// SetAnimMotion 登记帧动画。Rust (prim_id, sprt_prim_id, time_ms, typ)：typ==1 Loop 其余 Once；
// prim_id==-1 静默无操作；范围 prim/sprt 1..4095、time 1..300000 外报错。
func (mm *MotionManager) SetAnimMotion(primID, sprtPrimID, timeMS, typ int32) error {
	if primID == int32(InvalidPrimHandle) {
		return nil
	}
	if primID < 1 || primID > 4095 {
		return fmt.Errorf("resource: MotionAnim: invalid prim_id %d", primID)
	}
	if sprtPrimID < 1 || sprtPrimID > 4095 {
		return fmt.Errorf("resource: MotionAnim: invalid sprt prim id %d", sprtPrimID)
	}
	if timeMS < 1 || timeMS > 300000 {
		return fmt.Errorf("resource: MotionAnim: invalid time %d", timeMS)
	}
	kept := mm.anims[:0]
	for _, a := range mm.anims {
		if a.PrimID != primID {
			kept = append(kept, a)
		}
	}
	mm.anims = kept
	mm.anims = append(mm.anims, AnimMotion{
		PrimID: primID, Loop: typ == 1,
		Steps:      []AnimStep{{SprtPrimID: sprtPrimID, TimeMS: timeMS}},
		TimeLeftMS: timeMS, Running: true,
	})
	return nil
}

// AppendAnimMotion 追加一步 (仅当该 prim 有在跑动画时)。
func (mm *MotionManager) AppendAnimMotion(primID, sprtPrimID, timeMS int32) error {
	if primID < 1 || primID > 4095 {
		return fmt.Errorf("resource: MotionAnim: invalid prim_id %d", primID)
	}
	if sprtPrimID < 1 || sprtPrimID > 4095 {
		return fmt.Errorf("resource: MotionAnim: invalid sprt prim id %d", sprtPrimID)
	}
	if timeMS < 1 || timeMS > 300000 {
		return fmt.Errorf("resource: MotionAnim: invalid time %d", timeMS)
	}
	for i := range mm.anims {
		if mm.anims[i].PrimID == primID && mm.anims[i].Running {
			mm.anims[i].Steps = append(mm.anims[i].Steps, AnimStep{SprtPrimID: sprtPrimID, TimeMS: timeMS})
			break
		}
	}
	return nil
}

// StopAnimMotion 删除 prim 的动画。
func (mm *MotionManager) StopAnimMotion(primID int32) error {
	kept := mm.anims[:0]
	for _, a := range mm.anims {
		if a.PrimID != primID {
			kept = append(kept, a)
		}
	}
	mm.anims = kept
	return nil
}

// TestAnimMotion 动画是否在跑。
func (mm *MotionManager) TestAnimMotion(primID int32) bool {
	for _, a := range mm.anims {
		if a.PrimID == primID && a.Running {
			return true
		}
	}
	return false
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (mm *MotionManager) tickAnims(elapsedMS int32) {
	if elapsedMS == 0 {
		return
	}
	delta := abs32(elapsedMS)
	var finished []int32
	for i := range mm.anims {
		a := &mm.anims[i]
		if !a.Running || len(a.Steps) == 0 {
			continue
		}
		if isPausedByAncestors(mm.Prims, a.PrimID) {
			continue
		}
		p := mm.Prims.Get(a.PrimID)
		if p == nil {
			continue
		}
		p.ApplyAttr(0x40)
		remaining := delta
		for remaining >= a.TimeLeftMS {
			remaining -= a.TimeLeftMS
			next := a.Current + 1
			if next < len(a.Steps) {
				a.Current = next
				a.TimeLeftMS = a.Steps[a.Current].TimeMS
			} else if a.Loop {
				a.Current = 0
				a.TimeLeftMS = a.Steps[0].TimeMS
			} else {
				p.Sprt = int16(a.Steps[len(a.Steps)-1].SprtPrimID)
				a.Running = false
				finished = append(finished, a.PrimID)
				break
			}
		}
		if !a.Running {
			continue
		}
		a.TimeLeftMS -= remaining
		p.Sprt = int16(a.Steps[a.Current].SprtPrimID)
	}
	if len(finished) > 0 {
		kept := mm.anims[:0]
		for _, a := range mm.anims {
			skip := false
			for _, f := range finished {
				if a.PrimID == f {
					skip = true
				}
			}
			if !skip {
				kept = append(kept, a)
			}
		}
		mm.anims = kept
	}
}

// --- Lip (lip.rs，4 槽，绑 BGM 槽 0..3) ---

// SetLipMotion 登记口型帧。Rust (prim_id, bgm_slot, id2,t2, id3,t3, id4,t4)，
// 帧序为 [id2, id3, id3, id4]、时长 [t2,t3,t3,t4]，id4<=0 时复用 id2。
func (mm *MotionManager) SetLipMotion(primID int32, bgmSlot, id2, t2, id3, t3, id4, t4 int32) error {
	idx := -1
	if primID >= 0 {
		for i := range mm.lips {
			if mm.lips[i].PrimID == primID {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		for i := range mm.lips {
			if mm.lips[i].PrimID < 0 || mm.lips[i].Kind == 0 {
				idx = i
				break
			}
		}
	}
	if idx < 0 || primID < 0 {
		return nil
	}
	id4eff := id4
	if id4eff <= 0 {
		id4eff = id2
	}
	mm.lips[idx] = LipSlot{
		PrimID: primID, BGMSlot: bgmSlot, Kind: 1,
		Frames: [4]LipFrame{
			{GraphID: id2, DurMS: uint32(t2)},
			{GraphID: id3, DurMS: uint32(t3)},
			{GraphID: id3, DurMS: uint32(t3)},
			{GraphID: id4eff, DurMS: uint32(t4)},
		},
	}
	return nil
}

// SetLipSync 开/关 lipsync (kind 2/1 并重置帧游标)。
func (mm *MotionManager) SetLipSync(primID int32, enable bool) {
	for i := range mm.lips {
		if mm.lips[i].PrimID == primID {
			if enable {
				mm.lips[i].Kind = 2
			} else {
				mm.lips[i].Kind = 1
			}
			mm.lips[i].CurFrame, mm.lips[i].AccMS, mm.lips[i].Running = 0, 0, 0
			return
		}
	}
}

// StopLipMotion 清槽 (prim 脱离口型)。
func (mm *MotionManager) StopLipMotion(primID int32) {
	for i := range mm.lips {
		if mm.lips[i].PrimID == primID {
			mm.lips[i] = LipSlot{PrimID: -1}
		}
	}
}

// TestLipMotion 该 prim 是否有口型配置 (kind!=0)。
func (mm *MotionManager) TestLipMotion(primID int32) bool {
	for i := range mm.lips {
		if mm.lips[i].PrimID == primID && mm.lips[i].Kind != 0 {
			return true
		}
	}
	return false
}

func (mm *MotionManager) tickLips(elapsedMS int32, freeze bool) {
	if freeze || elapsedMS == 0 {
		return
	}
	if elapsedMS < 0 {
		for i := range mm.lips {
			s := &mm.lips[i]
			if s.PrimID < 0 || s.Kind == 0 {
				continue
			}
			s.CurFrame, s.AccMS, s.Running = 0, 0, 0
			mm.Prims.SetTextureID(s.PrimID, s.Frames[0].GraphID)
		}
		return
	}
	dt := uint32(elapsedMS)
	for i := range mm.lips {
		s := &mm.lips[i]
		if s.PrimID < 0 || s.Kind != 2 {
			continue
		}
		playing := false
		if int(s.BGMSlot) >= 0 && int(s.BGMSlot) < len(mm.BGMPlaying) {
			playing = mm.BGMPlaying[s.BGMSlot]
		}
		if !playing {
			if s.Running != 0 {
				s.Running, s.CurFrame, s.AccMS = 0, 0, 0
				mm.Prims.SetTextureID(s.PrimID, s.Frames[0].GraphID)
			}
			continue
		}
		if s.Running == 0 {
			s.Running = 1
			s.CurFrame, s.AccMS = 0, 0
			mm.Prims.SetTextureID(s.PrimID, s.Frames[0].GraphID)
		}
		s.AccMS = saturatingAddU32(s.AccMS, dt)
		for k := 0; k < 8; k++ {
			dur := s.Frames[s.CurFrame].DurMS
			if dur < 1 {
				dur = 1
			}
			if s.AccMS < dur {
				break
			}
			s.AccMS -= dur
			s.CurFrame = (s.CurFrame + 1) & 3
			mm.Prims.SetTextureID(s.PrimID, s.Frames[s.CurFrame].GraphID)
		}
	}
}

// --- Snow (snow.rs) 参数顺序与 set_snow 原文一致：a2..a18 ---
// a2 gameW, a3 gameH, a4 texture, a5 flakeW, a6 flakeH, a7 variants, a8 periodMin, a9 periodMax,
// a10 count, a11 baseY, a12 baseX, a13 accel, a14 jitter, a15 colorR, a16 colorG, a17 timeOverride, a18 colorB。

// SetSnowMotion 装配一套雪参数并播种粒子 (enabled 置假，照 set_snow 尾)。
func (mm *MotionManager) SetSnowMotion(id uint32, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14, a15, a16, a17, a18, screenW, screenH int32) {
	if int(id) >= len(mm.snows) {
		return
	}
	s := mm.snows[id]
	s.GameW, s.GameH = a2, a3
	s.TextureID, s.FlakeW, s.FlakeH = a4, a5, a6
	s.VariantCount, s.PeriodMin, s.PeriodMax = a7, a8, a9
	s.FlakeCount = a10
	s.BaseYPerPeriod, s.BaseXPerPeriod = a11, a12
	s.AccelParam, s.JitterAmplitude = a13, a14
	s.ColorR, s.ColorG, s.ColorB = a15, a16, a18
	s.TimeOverride = a17
	s.initFlakes(screenW, screenH)
	s.Enabled = false
}

// StartSnowMotion 开启一套雪。
func (mm *MotionManager) StartSnowMotion(id uint32) {
	if int(id) < len(mm.snows) {
		mm.snows[id].Enabled = true
	}
}

// StopSnowMotion 关闭一套雪。
func (mm *MotionManager) StopSnowMotion(id uint32) {
	if int(id) < len(mm.snows) {
		mm.snows[id].Enabled = false
	}
}

// TestSnowMotion 雪是否 enabled。
func (mm *MotionManager) TestSnowMotion(id uint32) bool {
	return int(id) < len(mm.snows) && mm.snows[id].Enabled
}

// SnowMotions 返回雪状态数组 (只读引用，供 session 绘制)。
func (mm *MotionManager) SnowMotions() []*SnowMotion { return mm.snows[:] }

// SnowMotionAt 取第 id 套雪 (越界 nil)。
func (mm *MotionManager) SnowMotionAt(id uint32) *SnowMotion {
	if int(id) < len(mm.snows) {
		return mm.snows[id]
	}
	return nil
}

func (s *SnowMotion) nextRand() uint32 {
	// xorshift32：只为播种/抖动提供确定性伪随机。
	x := s.rngState
	if x == 0 {
		x = 0x9E3779B9
	}
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	s.rngState = x
	return x
}

func (s *SnowMotion) rangeI32(lo, hi int32) int32 {
	if hi <= lo {
		return lo
	}
	return lo + int32(s.nextRand()%uint32(hi-lo))
}

func (s *SnowMotion) screenDims(sw, sh int32) (int32, int32) {
	gw, gh := s.GameW, s.GameH
	if gw == 0 {
		gw = sw
	}
	if gh == 0 {
		gh = sh
	}
	if gw == 0 {
		gw = 800
	}
	if gh == 0 {
		gh = 600
	}
	return gw, gh
}

func (s *SnowMotion) initFlakes(sw, sh int32) {
	for i := range s.FlakePtrs {
		s.FlakePtrs[i] = i
	}
	gw, gh := s.screenDims(sw, sh)
	n := s.FlakeCount
	if n > 1024 {
		n = 1024
	}
	for i := int32(0); i < n; i++ {
		s.setFlake(int(i), gw, gh)
	}
	if s.Enabled && n > 0 {
		s.sortPtrsByY(int(n))
	}
}

func (s *SnowMotion) setFlake(idx int, gw, gh int32) {
	if idx < 0 || idx >= len(s.Flakes) {
		return
	}
	period := float32(s.PeriodMin)
	if span := s.PeriodMax - s.PeriodMin; span != 0 {
		frac := float32(s.rangeI32(0, 256)) * 0.00390625
		period = float32(s.PeriodMin+s.rangeI32(0, span)) + frac
	}
	if period == 0 {
		period = 1
	}
	invP := 1000.0 / period
	marginX := float32(s.FlakeW) * 0.5 * invP
	marginY := float32(s.FlakeH) * 0.5 * invP
	left, right := -marginX, float32(gw)+marginX
	top, bottom := -marginY, float32(gh)+marginY
	vc := s.VariantCount
	if vc < 1 {
		vc = 1
	}
	variant := s.nextRand() % uint32(vc)
	s.Flakes[idx] = SnowFlake{
		VariantIdx: variant,
		Period:     period,
		X:          fmodPos(float32(s.nextRand()%65536), right-left) + left,
		Y:          fmodPos(float32(s.nextRand()%65536), bottom-top) + top,
	}
}

func fmodPos(a, b float32) float32 {
	if b == 0 {
		return 0
	}
	r := a - float32(int32(a/b))*b
	if r < 0 {
		r += b
	}
	return r
}

// adjustAccel 照 snow.rs adjust_flake_accel：period += a3，并以新旧 1000/period 之比
// 把 (x,y) 相对屏幕中心缩放 (period 变慢则粒子贴近中心)。
func (s *SnowMotion) adjustAccel(idx int, a3 float32, gw, gh int32) {
	if idx < 0 || idx >= len(s.Flakes) || a3 == 0 {
		return
	}
	f := &s.Flakes[idx]
	if f.Period == 0 {
		return
	}
	oldInv := 1000.0 / f.Period
	f.Period += a3
	if f.Period == 0 {
		f.Period = oldInv
		return
	}
	ratio := (1000.0 / f.Period) / oldInv
	halfW, halfH := float32(gw)*0.5, float32(gh)*0.5
	f.X = halfW + (f.X-halfW)*ratio
	f.Y = halfH + (f.Y-halfH)*ratio
}

// rfvp backs a recycled flake up by 13ms and rechecks the screen bounds
// before applying a second acceleration correction.
func (s *SnowMotion) adjustAfterReset(idx int, gw, gh int32) {
	if s.BaseXPerPeriod == 0 && s.BaseYPerPeriod == 0 && s.AccelParam == 0 {
		return
	}
	accel := -float32(s.AccelParam)*13/1000
	s.adjustAccel(idx, accel, gw, gh)
	f := &s.Flakes[idx]
	if f.Period <= 0 {
		return
	}
	f.X -= float32(s.BaseXPerPeriod)*13/f.Period
	f.Y -= float32(s.BaseYPerPeriod)*13/f.Period
	x := 500*float32(s.FlakeW)/f.Period
	y := 500*float32(s.FlakeH)/f.Period
	if f.X >= -x && f.X <= float32(gw)+x && f.Y >= -y && f.Y <= float32(gh)+y &&
		f.Period >= float32(s.PeriodMin) && f.Period <= float32(s.PeriodMax) {
		s.adjustAccel(idx, accel, gw, gh)
	}
}

func (s *SnowMotion) update(elapsed int32, sw, sh int32) {
	if !s.Enabled || elapsed == 0 {
		return
	}
	s.Revision++
	gw, gh := s.screenDims(sw, sh)
	elapsedAbs := elapsed
	if elapsedAbs < 0 {
		elapsedAbs = -elapsedAbs
	}
	elapsedF := float32(elapsedAbs)
	count := s.FlakeCount
	if count > 1024 {
		count = 1024
	}
	if count < 0 {
		count = 0
	}
	for i := int32(0); i < count; i++ {
		idx := int(i)
		oldPeriod := s.Flakes[idx].Period
		if oldPeriod == 0 {
			continue
		}
		// accel 对 period 的每秒增量
		s.adjustAccel(idx, float32(s.AccelParam)*elapsedF/1000.0, gw, gh)
		f := &s.Flakes[idx]
		if f.Period == 0 {
			continue
		}
		baseX := float32(s.BaseXPerPeriod)
		baseY := float32(s.BaseYPerPeriod)
		if s.JitterAmplitude > 0 {
			baseX += float32(s.rangeI32(-s.JitterAmplitude, s.JitterAmplitude+1))
			baseY += float32(s.rangeI32(-s.JitterAmplitude, s.JitterAmplitude+1))
		}
		// v8 = elapsed/period (1000 抵消)
		v8 := elapsedF / f.Period
		oldX, oldY := f.X, f.Y
		f.X += baseX * v8
		f.Y += baseY * v8
		invP := 1000.0 / f.Period
		halfW := float32(s.FlakeW) * 0.5
		halfH := float32(s.FlakeH) * 0.5
		triggered := oldPeriod != f.Period &&
			((float32(s.PeriodMin) > f.Period && f.Period < oldPeriod) || (float32(s.PeriodMax) < f.Period && f.Period > oldPeriod))
		_ = oldPeriod
		if f.X < oldX && -halfW*invP > f.X {
			triggered = true
		} else if f.X > oldX && invP*halfW+float32(gw) < f.X {
			triggered = true
		} else if f.Y < oldY && -halfH*invP > f.Y {
			triggered = true
		} else if f.Y > oldY && invP*halfH+float32(gh) < f.Y {
			triggered = true
		}
		if triggered {
			s.setFlake(idx, gw, gh)
			s.adjustAfterReset(idx, gw, gh)
		}
	}
	if count > 0 {
		for i := int32(0); i < count; i++ {
			s.FlakePtrs[i] = int(i)
		}
		s.sortPtrsByPeriod(int(count))
	}
}

func (s *SnowMotion) sortPtrsByY(n int) {
	sort.Slice(s.FlakePtrs[:n], func(a, b int) bool {
		return s.Flakes[s.FlakePtrs[a]].Y < s.Flakes[s.FlakePtrs[b]].Y
	})
}

func (s *SnowMotion) sortPtrsByPeriod(n int) {
	sort.Slice(s.FlakePtrs[:n], func(a, b int) bool {
		return s.Flakes[s.FlakePtrs[a]].Period < s.Flakes[s.FlakePtrs[b]].Period
	})
}

// --- Parts 委托 (parts_manager 经 MotionManager 调用，含完成叠加) ---

// SetPartsMotion 登记部件帧运动 (委托 Parts 池)。
func (mm *MotionManager) SetPartsMotion(partsID, entryID uint8, durMS uint32) error {
	return mm.Parts.SetMotion(partsID, entryID, durMS)
}

// StopPartsMotion 停部件运动。
func (mm *MotionManager) StopPartsMotion(partsID uint8) error {
	return mm.Parts.StopMotion(partsID)
}

// TestPartsMotion 部件运动是否在跑。
func (mm *MotionManager) TestPartsMotion(partsID uint8) bool {
	return mm.Parts.TestMotion(partsID)
}

// DrawPartsToTexture 把已完成帧叠加到部件绑定的图槽上 (Rust draw_parts_to_texture：
// 目标图 = 部件 PrimID 号槽，未就绪/越界时静默跳过)。
func (mm *MotionManager) DrawPartsToTexture(partsID uint8, entryID uint32) {
	it := mm.Parts.Get(partsID)
	if it == nil {
		return
	}
	dst := mm.Graphs.Get(int(it.PrimID))
	if dst == nil {
		return
	}
	mm.Parts.ApplyToGraph(partsID, uint8(entryID), dst)
}

// --- Dissolve 1 (mod.rs tick_dissolve) ---

// StartDissolve 启动溶解1 (契约简写签名)：时长取当前 Dissolve.DurationMS (0 按 1ms)。
// Serial 必 +1；Mask 类初始 Alpha=1，其余 0 (对齐被擦帧)。
func (mm *MotionManager) StartDissolve(typ int32, colorID, maskGraph int32) {
	mm.StartDissolveDur(mm.Dissolve.DurationMS, typ, colorID, maskGraph)
}

// StartDissolveDur 是带时长的显式版 (Rust start_dissolve(duration_ms, typ))。
func (mm *MotionManager) StartDissolveDur(durationMS uint32, typ int32, colorID, maskGraph int32) {
	d := &mm.Dissolve
	d.DurationMS = maxU32(durationMS, 1)
	d.ElapsedMS = 0
	d.Type = int(typ)
	d.ColorID = colorID
	d.MaskGraph = maskGraph
	d.Serial++
	if typ == int32(DissolveMaskFadeIn) || typ == int32(DissolveMaskFadeInOut) {
		d.Alpha = 1.0
	} else {
		d.Alpha = 0.0
	}
	d.Active = typ != int32(DissolveNone) && typ != int32(DissolveStatic)
}

// TickDissolve 推进溶解1；None/Static 不推进只定 Alpha；完成时 ColoredFadeOut 落为 Static，其余落 None。
func (mm *MotionManager) TickDissolve(elapsedMS uint32) {
	d := &mm.Dissolve
	typ := DissolveType(d.Type)
	if typ == DissolveNone || typ == DissolveStatic {
		if typ == DissolveStatic {
			d.Alpha = 1.0
		} else {
			d.Alpha = 0.0
		}
		d.Active = false
		return
	}
	d.ElapsedMS = saturatingAddU32(d.ElapsedMS, elapsedMS)
	dur := maxU32(d.DurationMS, 1)
	t := clamp01(float32(d.ElapsedMS) / float32(dur))
	switch typ {
	case DissolveColoredFadeIn, DissolveMaskFadeIn, DissolveMaskFadeInOut:
		d.Alpha = 1.0 - t
	case DissolveColoredFadeOut, DissolveMaskFadeOut:
		d.Alpha = t
	default:
		d.Alpha = t
	}
	if d.ElapsedMS < dur {
		d.Active = true
		return
	}
	if typ == DissolveColoredFadeOut {
		d.Type = int(DissolveStatic)
		d.Alpha = 1.0
	} else {
		d.Type = int(DissolveNone)
		d.Alpha = 0.0
	}
	d.Active = false
}

// IsDissolveDone None/Static 视为完成 (vm_runner 条件)。
func (mm *MotionManager) IsDissolveDone() bool {
	t := DissolveType(mm.Dissolve.Type)
	return t == DissolveNone || t == DissolveStatic
}

// CaptureDissolve 值拷贝溶解1标量状态。
func (mm *MotionManager) CaptureDissolve() DissolveSnapshot {
	d := mm.Dissolve
	return DissolveSnapshot{
		Type: d.Type, ColorID: d.ColorID, MaskGraph: d.MaskGraph, Serial: d.Serial,
		DurationMS: d.DurationMS, ElapsedMS: d.ElapsedMS, Alpha: d.Alpha,
	}
}

// RestoreDissolve 恢复溶解1标量状态 (Active 由 Type 推导)。
func (mm *MotionManager) RestoreDissolve(snap DissolveSnapshot) {
	mm.Dissolve = DissolveState{
		Type: snap.Type, ColorID: snap.ColorID, MaskGraph: snap.MaskGraph, Serial: snap.Serial,
		DurationMS: snap.DurationMS, ElapsedMS: snap.ElapsedMS, Alpha: snap.Alpha,
		Active: snap.Type != int(DissolveNone) && snap.Type != int(DissolveStatic),
	}
}

// --- Dissolve2 管理器委托 ---

// StartDissolve2Hold 启动溶解2保持。
func (mm *MotionManager) StartDissolve2Hold(colorID uint32) { mm.Dissolve2.StartHold(colorID) }

// StartDissolve2FadeIn 启动溶解2淡入。
func (mm *MotionManager) StartDissolve2FadeIn(colorID, durationMS uint32) {
	mm.Dissolve2.StartFadeIn(colorID, durationMS)
}

// StartDissolve2FadeOut 启动溶解2淡出。
func (mm *MotionManager) StartDissolve2FadeOut(durationMS uint32) {
	mm.Dissolve2.StartFadeOut(durationMS)
}

// StartDissolve2InOut 启动溶解2淡入后自动淡出。
func (mm *MotionManager) StartDissolve2InOut(colorID, durationMS uint32) {
	mm.Dissolve2.StartInOut(colorID, durationMS)
}

// TickDissolve2 推进溶解2。
func (mm *MotionManager) TickDissolve2(elapsedMS uint32) { mm.Dissolve2.TickDissolve2Node(elapsedMS) }

// --- 存档快照辅助 (MotionManagerSnapshotV1 的容器/雪/计时器扩展) ---

// V3DSnapshot 是 v3d 单例运动 + 当前值的镜像。Type=None 时 v3dCur 仍要恢复
// (GetV3DX 直接读它)，所以不能只存运动字段。
type V3DSnapshot struct {
	Motion V3DMotion
	Cur    [3]int32
}

// MotionContainersSnapshot 是 alpha/move/rotation/scale/z/v3d 运行中条目的镜像。
// Rust 的 MotionManagerSnapshotV1 不存这些容器（apply 时整体重建以停掉在途运动），
// 本侧把 Running 条目一并入档：读档后能接着走而不是跳变。非 Running 槽本就是默认值，
// 恢复时先把容器清零再按 ID 放回，等价于 Rust 的“重建”。
type MotionContainersSnapshot struct {
	Alphas    []AlphaMotion
	Moves     []MoveMotion
	Rotations []RotationMotion
	Scales    []ScaleMotion
	Zs        []ZMotion
	// V3D 为 nil 表示旧档没有该段：保留当前单例状态不动。
	V3D *V3DSnapshot
}

// CaptureContainers 采集运行中的运动条目 (V3D 单例总是带上，含当前值)。
func (mm *MotionManager) CaptureContainers() MotionContainersSnapshot {
	snap := MotionContainersSnapshot{}
	for _, m := range mm.alphas {
		if m.Running {
			snap.Alphas = append(snap.Alphas, m)
		}
	}
	for _, m := range mm.moves {
		if m.Running && m.Type != MoveNone {
			snap.Moves = append(snap.Moves, m)
		}
	}
	for _, m := range mm.rots {
		if m.Running && m.Type != RotationNone {
			snap.Rotations = append(snap.Rotations, m)
		}
	}
	for _, m := range mm.scales {
		if m.Running && m.Type != ScaleNone {
			snap.Scales = append(snap.Scales, m)
		}
	}
	for _, m := range mm.zs {
		if m.Running && m.Type != ZNone {
			snap.Zs = append(snap.Zs, m)
		}
	}
	snap.V3D = &V3DSnapshot{Motion: mm.v3d, Cur: mm.v3dCur}
	return snap
}

// ApplyContainers 先清空容器再按 ID 放回快照条目；越界 ID 忽略 (池容量由当前引擎决定)。
func (mm *MotionManager) ApplyContainers(snap MotionContainersSnapshot) {
	for i := range mm.alphas {
		mm.alphas[i] = AlphaMotion{ID: uint16(i)}
	}
	for _, m := range snap.Alphas {
		if int(m.ID) < len(mm.alphas) {
			mm.alphas[m.ID] = m
		}
	}
	for i := range mm.moves {
		mm.moves[i] = MoveMotion{ID: uint16(i)}
	}
	for _, m := range snap.Moves {
		if int(m.ID) < len(mm.moves) {
			mm.moves[m.ID] = m
		}
	}
	for i := range mm.rots {
		mm.rots[i] = RotationMotion{ID: uint16(i)}
	}
	for _, m := range snap.Rotations {
		if int(m.ID) < len(mm.rots) {
			mm.rots[m.ID] = m
		}
	}
	for i := range mm.scales {
		mm.scales[i] = ScaleMotion{ID: uint16(i)}
	}
	for _, m := range snap.Scales {
		if int(m.ID) < len(mm.scales) {
			mm.scales[m.ID] = m
		}
	}
	for i := range mm.zs {
		mm.zs[i] = ZMotion{ID: uint16(i)}
	}
	for _, m := range snap.Zs {
		if int(m.ID) < len(mm.zs) {
			mm.zs[m.ID] = m
		}
	}
	if snap.V3D != nil {
		mm.v3d = snap.V3D.Motion
		mm.v3dCur = snap.V3D.Cur
	}
}

// SnowMotionSnapshot 是单套雪的完整镜像 (含粒子/指针数组与 RNG 状态)。
// Rust 读档时重建 SnowMotionContainer (不存雪)，本侧为让飘雪位置不跳变而整体入档；
// RngState 也存，避免恢复后随机序列从头开始。
type SnowMotionSnapshot struct {
	Flakes                 []SnowFlake
	FlakePtrs              []int
	Enabled                bool
	GameW                  int32
	GameH                  int32
	TextureID              int32
	FlakeW                 int32
	FlakeH                 int32
	VariantCount           int32
	PeriodMin              int32
	PeriodMax              int32
	TimeOverride           int32
	FlakeCount             int32
	BaseYPerPeriod         int32
	BaseXPerPeriod         int32
	AccelParam             int32
	JitterAmplitude        int32
	ColorR, ColorG, ColorB int32
	RngState               uint32
}

// SnowSnapshot 按 id 定位一套雪。
type SnowSnapshot struct {
	ID     int
	Motion SnowMotionSnapshot
}

// CaptureSnapshot 值拷贝一套雪 (切片深拷贝)。
func (s *SnowMotion) CaptureSnapshot() SnowMotionSnapshot {
	if s == nil {
		return SnowMotionSnapshot{}
	}
	return SnowMotionSnapshot{
		Flakes: append([]SnowFlake(nil), s.Flakes...), FlakePtrs: append([]int(nil), s.FlakePtrs...),
		Enabled: s.Enabled, GameW: s.GameW, GameH: s.GameH, TextureID: s.TextureID,
		FlakeW: s.FlakeW, FlakeH: s.FlakeH, VariantCount: s.VariantCount,
		PeriodMin: s.PeriodMin, PeriodMax: s.PeriodMax, TimeOverride: s.TimeOverride,
		FlakeCount: s.FlakeCount, BaseYPerPeriod: s.BaseYPerPeriod, BaseXPerPeriod: s.BaseXPerPeriod,
		AccelParam: s.AccelParam, JitterAmplitude: s.JitterAmplitude,
		ColorR: s.ColorR, ColorG: s.ColorG, ColorB: s.ColorB, RngState: s.rngState,
	}
}

// ApplySnapshot 恢复一套雪 (切片深拷贝，避免与存档 DTO 共享底层数组)。
func (s *SnowMotion) ApplySnapshot(snap SnowMotionSnapshot) {
	if s == nil {
		return
	}
	s.Flakes = append([]SnowFlake(nil), snap.Flakes...)
	s.FlakePtrs = append([]int(nil), snap.FlakePtrs...)
	s.Enabled = snap.Enabled
	s.GameW, s.GameH = snap.GameW, snap.GameH
	s.TextureID, s.FlakeW, s.FlakeH = snap.TextureID, snap.FlakeW, snap.FlakeH
	s.VariantCount, s.PeriodMin, s.PeriodMax = snap.VariantCount, snap.PeriodMin, snap.PeriodMax
	s.TimeOverride, s.FlakeCount = snap.TimeOverride, snap.FlakeCount
	s.BaseYPerPeriod, s.BaseXPerPeriod = snap.BaseYPerPeriod, snap.BaseXPerPeriod
	s.AccelParam, s.JitterAmplitude = snap.AccelParam, snap.JitterAmplitude
	s.ColorR, s.ColorG, s.ColorB = snap.ColorR, snap.ColorG, snap.ColorB
	s.rngState = snap.RngState
}

// CaptureSnows 采集全部雪槽 (Rust snow_motion_container 的两槽)。
func (mm *MotionManager) CaptureSnows() []SnowSnapshot {
	out := make([]SnowSnapshot, 0, len(mm.snows))
	for i, s := range mm.snows {
		if s == nil {
			continue
		}
		out = append(out, SnowSnapshot{ID: i, Motion: s.CaptureSnapshot()})
	}
	return out
}

// ApplySnows 按 id 恢复雪；空切片表示旧档没有该段，保持现状。
func (mm *MotionManager) ApplySnows(snaps []SnowSnapshot) {
	for _, sn := range snaps {
		if sn.ID < 0 || sn.ID >= len(mm.snows) {
			continue
		}
		mm.snows[sn.ID].ApplySnapshot(sn.Motion)
	}
}

// Dissolve2Snapshot 是溶解2的存档镜像 (Rust Dissolve2SnapshotV1)。
type Dissolve2Snapshot struct {
	Mode           uint8
	ColorID        uint32
	DurationMS     uint32
	ElapsedMS      uint32
	Alpha          float32
	PendingFadeOut bool
}

// CaptureDissolve2 值拷贝溶解2状态。
func (mm *MotionManager) CaptureDissolve2() Dissolve2Snapshot {
	d := mm.Dissolve2
	return Dissolve2Snapshot{
		Mode: d.Mode, ColorID: d.ColorID, DurationMS: d.DurationMS,
		ElapsedMS: d.ElapsedMS, Alpha: d.Alpha, PendingFadeOut: d.PendingFadeOut,
	}
}

// RestoreDissolve2 恢复溶解2 (duration 照 Rust apply_snapshot_v1 钳到 >=1)。
func (mm *MotionManager) RestoreDissolve2(snap Dissolve2Snapshot) {
	dur := snap.DurationMS
	if dur == 0 {
		dur = 1
	}
	mm.Dissolve2 = Dissolve2State{
		Mode: snap.Mode, ColorID: snap.ColorID, DurationMS: dur,
		ElapsedMS: snap.ElapsedMS, Alpha: snap.Alpha, PendingFadeOut: snap.PendingFadeOut,
	}
}

// TimerSnapshot 是单个命名计时器的完整镜像。Timer 的 running/cycles 是私有字段，
// session 包不可见，所以快照与恢复都放在本包。
type TimerSnapshot struct {
	Name    string
	Elapsed float32
	Total   float32
	Cycle   bool
	Ended   bool
	Running bool
	Cycles  int
}

// CaptureSnapshot 按名字排序导出全部计时器 (gob 输出稳定)。
func (tm *TimerManager) CaptureSnapshot() []TimerSnapshot {
	if tm == nil {
		return nil
	}
	names := make([]string, 0, len(tm.Timers))
	for name := range tm.Timers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]TimerSnapshot, 0, len(names))
	for _, name := range names {
		t := tm.Timers[name]
		if t == nil {
			continue
		}
		out = append(out, TimerSnapshot{
			Name: name, Elapsed: t.Elapsed, Total: t.Total, Cycle: t.Cycle,
			Ended: t.Ended, Running: t.running, Cycles: t.cycles,
		})
	}
	return out
}

// ApplySnapshot 清表重建；空切片表示旧档没有该段，不动当前计时器。
func (tm *TimerManager) ApplySnapshot(snaps []TimerSnapshot) {
	if tm == nil || len(snaps) == 0 {
		return
	}
	tm.Timers = make(map[string]*Timer, len(snaps))
	for _, s := range snaps {
		tm.Timers[s.Name] = &Timer{
			Elapsed: s.Elapsed, Total: s.Total, Cycle: s.Cycle,
			Ended: s.Ended, running: s.Running, cycles: s.Cycles,
		}
	}
}

// --- 总 Tick ---

// Tick 推进全部运动 (alpha/move/rot/scale/z/v3d/anim/lip/snow/parts/dissolve+dissolve2)。
// elapsedMS 为无符号毫秒 (0 仍会结算 duration=0 的运动，与 Rust 每帧 exec 同义)；
// 快进语义由 TickSigned 提供。
func (mm *MotionManager) Tick(elapsedMS uint32) {
	mm.TickSigned(int32(elapsedMS), false)
}

// TickSigned 是带符号版：elapsed<0 为快进 (直接写终值，parts 以 u32MAX 到期、文本由 session 走 ForceReveal)，
// flag=true 时各容器走自定义根门控而非暂停门控。
func (mm *MotionManager) TickSigned(elapsedMS int32, flag bool) {
	if mm.Parts == nil {
		mm.Parts = NewPartsManager()
	}
	mm.tickAlphas(elapsedMS, flag)
	mm.tickMoves(elapsedMS, flag)
	mm.tickScales(elapsedMS, flag)
	mm.tickRotations(elapsedMS, flag)
	mm.tickZs(elapsedMS, flag)
	mm.tickV3D(elapsedMS, flag)
	mm.tickAnims(elapsedMS)
	mm.tickLips(elapsedMS, mm.LipFreeze)
	sw, sh := mm.ScreenWidth, mm.ScreenHeight
	for _, s := range mm.snows {
		s.update(elapsedMS, sw, sh)
	}
	// Parts: 负 elapsed 转 u32MAX 实现即时到期 (Rust update_parts_motions)。
	var pElapsed uint32
	if elapsedMS < 0 {
		pElapsed = 0xFFFFFFFF
	} else {
		pElapsed = uint32(elapsedMS)
	}
	for _, done := range mm.Parts.Tick(pElapsed) {
		mm.DrawPartsToTexture(done.PartsID, uint32(done.EntryID))
	}
	if elapsedMS >= 0 {
		mm.TickDissolve(uint32(elapsedMS))
		mm.TickDissolve2(uint32(elapsedMS))
	} else {
		// 快进: 溶解直接跳尾
		mm.TickDissolve(0xFFFFFFFF)
		mm.TickDissolve2(0xFFFFFFFF)
	}
}
