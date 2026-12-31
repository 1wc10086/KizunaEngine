// Package vm 是 SiglusEngine 的剧本虚拟机（crates/siglus_scene_vm/src/vm.rs
// 的 Go 移植）。SCN 字节流 → 指令 → VM 栈/调用帧/属性解析 → 命令分派，
// 全部在这里闭环；宿主（Flutter）只看到十几条 core.Engine 能力。
//
// 这个包刻意不依赖 cgo、图像与音频：它是纯计算层，能在 CI 里用普通
// `go test` 跑合成场景的字节码测试。
package vm

// 命令码 CD_*（与 constants.rs 的 cd 模块逐值一致）。
const (
	CDNone          uint8 = 0x00
	CDNL            uint8 = 0x01
	CDPush          uint8 = 0x02
	CDPop           uint8 = 0x03
	CDCopy          uint8 = 0x04
	CDProperty      uint8 = 0x05
	CDCopyElm       uint8 = 0x06
	CDDecProp       uint8 = 0x07
	CDElmPoint      uint8 = 0x08
	CDArg           uint8 = 0x09
	CDGoto          uint8 = 0x10
	CDGotoTrue      uint8 = 0x11
	CDGotoFalse     uint8 = 0x12
	CDGosub         uint8 = 0x13
	CDGosubStr      uint8 = 0x14
	CDReturn        uint8 = 0x15
	CDEOF           uint8 = 0x16
	CDAssign        uint8 = 0x20
	CDOperate1      uint8 = 0x21
	CDOperate2      uint8 = 0x22
	CDCommand       uint8 = 0x30
	CDText          uint8 = 0x31
	CDName          uint8 = 0x32
	CDSelBlockStart uint8 = 0x33
	CDSelBlockEnd   uint8 = 0x34
)

// 算子码 OP_*。
const (
	OpNone         uint8 = 0x00
	OpPlus         uint8 = 0x01
	OpMinus        uint8 = 0x02
	OpMultiple     uint8 = 0x03
	OpDivide       uint8 = 0x04
	OpAmari        uint8 = 0x05
	OpEqual        uint8 = 0x10
	OpNotEqual     uint8 = 0x11
	OpGreater      uint8 = 0x12
	OpGreaterEqual uint8 = 0x13
	OpLess         uint8 = 0x14
	OpLessEqual    uint8 = 0x15
	OpLogicalAnd   uint8 = 0x20
	OpLogicalOr    uint8 = 0x21
	OpTilde        uint8 = 0x30
	OpAnd          uint8 = 0x31
	OpOr           uint8 = 0x32
	OpHat          uint8 = 0x33
	OpSL           uint8 = 0x34
	OpSR           uint8 = 0x35
	OpSR3          uint8 = 0x36
)

// 元素 owner（打包在元素 id 高 8 位）。
const (
	OwnerForm     int32 = 0
	OwnerFunction int32 = 123
	OwnerCallCmd  int32 = 124
	OwnerCallProp int32 = 125
	OwnerUserCmd  int32 = 126
	OwnerUserProp int32 = 127
)

// 元素 id 打包：owner|group|code 三个 8/8/16 位段。
//
// 这是整个 VM 的属性寻址基础：每个对象（stage/object/mwnd/用户属性）都以
// 一个 int32 码表示自己，链式属性是若干码的序列。算术右移与掩码必须和
// 原实现一致（负数 owner 会符号扩展，但 owner 只会是 0..127）。
func ElementCreate(owner, group, code int32) int32 {
	return ((owner & 0xFF) << 24) + ((group & 0xFF) << 16) + (code & 0xFFFF)
}

// ElementOwner 取 owner 段。必须用**逻辑**右移（uint32 转换）：链头的负 token
// （ELM_ARRAY=-1）如果走算术右移会得到 -1，与"owner=0 的普通码"混淆。
func ElementOwner(code int32) int32 { return int32(uint32(code) >> 24) }

func ElementGroup(code int32) int32 { return int32((uint32(code) >> 16) & 0xFF) }
func ElementCode(code int32) int32  { return code & 0xFFFF }

// IsPackedElement 判断该 int32 是否是"带 owner"的元素码（高字节非零）。
func IsPackedElement(code int32) bool { return (uint32(code) >> 24) != 0 }

// 特殊 token。
const (
	ElmArray   int32 = -1
	ElmSet     int32 = -2
	ElmTrans   int32 = -3
	ElmCurrent int32 = -4
	ElmUp      int32 = -5
)

// LegacyGlobalWorldElement 是早期元素表里 GLOBAL.WORLD 的槽位。
// 后期作品复用它为 GLOBAL.MSGBTN，所以只能按结构识别（见 tryLegacyWorldChain）。
const LegacyGlobalWorldElement int32 = 47

// DefaultCallFlagCount 是 CALL_FLAG.CNT 缺省值；上限保护来自 C++ 的固定槽位。
const (
	DefaultCallFlagCount = 50
	MaxCallFlagCount     = 256
)
