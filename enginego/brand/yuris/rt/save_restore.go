package rt

import "kizuna/enginego/brand/yuris/diag"

// 存档恢复的类型面（对应参考 yu-rt/src/event.rs 的 VarSnapshot/LoadedVar/
// LoadedBlock/CapturedImage）。
//
// SAVE/LOAD 的语义不是"把内存倒回去"，而是**按块预约 + 恢复**：
//   - SAVE：脚本用 SAVE[DNO=.. SET=..] 逐个声明要存的变量 → 内核存成块；
//   - LOAD：按 DNO 取回，把每个变量的值写回运行核。
//
// 这里补齐的是 LOAD 侧的读回类型；写侧的 VarSnapshot/GroupVarSnapshot 见
// save_state.go。它们同时是 trace/golden 的可比单位（逐块比对比整份内存更可读）。

// LoadedVar 是 LOAD 时取回的一个变量。
//
// Var = nil ⇒ 写调用方（VM）的 LET 目标（块类型 0）；Var != nil ⇒ 按**块内
// var_id** 直接写回（块类型 2 的子块；官方 LOAD 处理体不读 LET/G_* 在场位，
// 子块无条件按 id 恢复）。
type LoadedVar struct {
	// Var 是恢复目标；nil = 由 VMLET 目标决定。
	Var *VarRef
	// Snapshot 是取回的值快照。
	Snapshot VarSnapshot
	// Dno 是来源块号（诊断定位用）。
	Dno uint32
	// VarID 是块内目标变量 id（与 Var.ID 一致；Var 为 nil 时也被保留，
	// 便于调用方按容器事实做诊断）。
	VarID uint16
	// Found=false 表示该变量在存档里不存在（调用方保持原值）。
	Found bool
}

// LoadedBlock 是从 .sd 读出的一个块。
type LoadedBlock struct {
	BType byte
	Dno   uint32
	// Vars 是该块的变量集合（BType 0/2）；BType 1 时只有 Image。
	Vars []LoadedVar
	// Image 是 btype 1 读回的图层画面。
	Image *CapturedImage
	// ScriptPos 非 nil 表示该块携带任务执行位。
	ScriptPos *ScriptPos
	// Wire 是识别出的 scriptpos 线格式（仅 ScriptPos 非 nil 时有意义）。
	Wire ScriptPosWire
}

// ScalarSnapshot 构建一个标量快照（最常见形态）。
func ScalarSnapshot(v Value) VarSnapshot {
	ty := ElemInt
	switch v.Kind {
	case ValueFloat:
		ty = ElemFloat
	case ValueStr:
		ty = ElemStr
	}
	return VarSnapshot{Ty: ty, Data: []Value{v}}
}

// ScalarSnapshotOf 构建一个指定类型的标量快照（类型由声明决定，不由值猜）。
// 值类型不符时按类型零值落位 —— 官方写盘就是"按声明类型铺数据"。
func ScalarSnapshotOf(ty ElemType, v Value) VarSnapshot {
	data := v
	if data.Kind != kindOf(ty) {
		data = ty.DefaultValue()
	}
	return VarSnapshot{Ty: ty, Data: []Value{data}}
}

func kindOf(t ElemType) ValueKind {
	switch t {
	case ElemFloat:
		return ValueFloat
	case ElemStr:
		return ValueStr
	default:
		return ValueInt
	}
}

// EncodeValueSnapshot 把快照编码成官方 YssdValue 载荷（btype 0/2 的块内数据）。
//
// 导出原因：宿主（session）在协议层整域存档时自己组织块体（那里 btype0 的
// var_id 必须写实际 id，不能用写盘档案的 0 策略），需要同一份值编码器。
func EncodeValueSnapshot(snap VarSnapshot) []byte { return encodeValuePayload(snap) }

// DecodeValueSnapshot 解析官方 YssdValue 载荷。
func DecodeValueSnapshot(raw []byte) (VarSnapshot, diag.Diag) {
	snap, _, d := decodeValuePayload(raw)
	return snap, d
}

// CapturedImageOf 用裸像素 + 尺寸建捕获画面，像素长度不符时返回 false。
func CapturedImageOf(width, height uint32, rgba []byte) (CapturedImage, bool) {
	img := CapturedImage{Width: width, Height: height, RGBA: rgba}
	if width == 0 || height == 0 || uint64(width)*uint64(height)*4 != uint64(len(rgba)) {
		return CapturedImage{}, false
	}
	return img, true
}
