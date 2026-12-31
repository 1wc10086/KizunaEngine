package vm

// VariableCount 是整数变量个数。
//
// 依据：原版存档类 GameScript::CParams::CSaveParams2 的析构大小是 0x80c，
// 其中 12 字节头 + 512 个 dword = 2060；CSaveParams2::vfunc_0 也正好循环
// 0x200 次写 dword。所以脚本变量空间就是 512 个 i32。
const VariableCount = 512

// Variables 是 VM 的变量空间。
//
// 整数空间固定 512 个 i32；字符串变量另放一张按 id 索引的表（message 的
// 人名/选项就是 id），不占用整数槽位。字符串表延迟创建：绝大多数脚本
// 只跑整数指令，没必要一开始就分配 map。
type Variables struct {
	ints    [VariableCount]int32
	strings map[int32]string
}

func NewVariables() *Variables { return &Variables{} }

// Get 越界时返回 0 而不是 panic。
//
// 真实脚本里合法变量引用都 < 512（已全量核对 [SAVE] 表与 op1 的 0x28 样本）；
// 但 .scr 是外部数据，反汇编错一个位就可能给出 5113 这类值。VM 宁可拿到 0
// 继续跑，也不能让一部 galgame 因为坏脚本直接崩掉。
func (v *Variables) Get(index int32) int32 {
	if index < 0 || index >= VariableCount {
		return 0
	}
	return v.ints[index]
}

// Set 越界时忽略，理由同 Get。
func (v *Variables) Set(index int32, value int32) {
	if index < 0 || index >= VariableCount {
		return
	}
	v.ints[index] = value
}

// Ints 暴露底层 512 个 dword，存档层可以直接整块序列化。
func (v *Variables) Ints() []int32 { return v.ints[:] }

func (v *Variables) GetString(id int32) string { return v.strings[id] }

func (v *Variables) SetString(id int32, s string) {
	if v.strings == nil {
		v.strings = make(map[int32]string)
	}
	v.strings[id] = s
}

// Reset 清空全部变量（读档/重开时用）。
func (v *Variables) Reset() {
	v.ints = [VariableCount]int32{}
	v.strings = nil
}

// Resolve 解析操作数：isVar 为真时 raw 是变量下标，否则是立即数。
//
// isVar 来自 flags 位：0x02 对应第一个 u32 操作数，0x20 对应第二个
// （见 ops.go 里 opAssign/opCompare 的注释）。
func (v *Variables) Resolve(raw uint32, isVar bool) int32 {
	if !isVar {
		return int32(raw)
	}
	return v.Get(int32(raw))
}
