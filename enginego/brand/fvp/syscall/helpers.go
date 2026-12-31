// 参数取值助手：照 Rust syscalls/mod.rs 的 get_var! 语义——越界下标取 Nil，
// 类型不符当 0/""，绝不 panic（脚本参数个数对不上时原版也是静默取默认值）。
package syscall

import (
	"sort"

	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
)

// argAt 越界返回 Nil（对应 Rust get_var!）。
func argAt(args []script.Value, i int) script.Value {
	if i < 0 || i >= len(args) {
		return script.NilValue()
	}
	return args[i]
}

// argInt 取整型参数；非 Int 返回 (0,false)，供需要区分"缺省/保持原值"的 handler 用。
func argInt(args []script.Value, i int) (int32, bool) {
	return argAt(args, i).AsInt()
}

// argIntOr 取整型参数，缺省/类型不符返回 def。
func argIntOr(args []script.Value, i int, def int32) int32 {
	if v, ok := argInt(args, i); ok {
		return v
	}
	return def
}

// argStr 取字符串参数（String 与 ConstString 都算，AsString 已涵盖）；否则 ""。
func argStr(args []script.Value, i int) string {
	if s, ok := argAt(args, i).AsString(); ok {
		return s
	}
	return ""
}

// argIsNil 第 i 个参数是否为 Nil（DissolveWait/CursorShow 等按"类型"判定的 syscall 用）。
func argIsNil(args []script.Value, i int) bool {
	return argAt(args, i).IsNil()
}

// argNonNil 第 i 个参数类型是否非 Nil（Rust 的 Type!=Nil 判定，不看数值真假）。
func argNonNil(args []script.Value, i int) bool {
	return !argIsNil(args, i)
}

// trueOrNil 布尔条件转 FVP 返回值：成立 True，否则 Nil（原版 syscall 的统一布尔约定）。
func trueOrNil(b bool) script.Value {
	if b {
		return script.TrueValue()
	}
	return script.NilValue()
}

func clamp32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// validPrimID 原版 prim 序号区间 1..4095（多处 handler 共用）。
func validPrimID(id int32) bool { return id >= 1 && id <= 4095 }

// primOf 取 prim 指针；管理器缺失或序号无效返回 nil。handlers 直接改字段（Prim 字段全导出），
// 避免依赖各 setter 的参数形态；结构性操作（分组/解链/初始化）仍走 PrimManager 方法。
func (w *World) primOf(id int32) *resource.Prim {
	if w.Prims == nil {
		return nil
	}
	return w.Prims.Get(id)
}

// packColor 把 ColorItem 打成 0xAARRGGBB（宿主 TextRun.Color 的口径）。
func packColor(c resource.ColorItem) uint32 {
	return uint32(c.A)<<24 | uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

// nextRandFloat xorshift32 伪随机（种子见 NewWorld）。Rust 原版 Rand 走平台随机源、
// 无种子概念；Go 侧用确定性序列便于复现调度问题，返回值域 [0,1) 的 Float。
func (w *World) nextRandFloat() float32 {
	s := w.RandState
	if s == 0 {
		s = 0x9E3779B9
	}
	s ^= s << 13
	s ^= s >> 17
	s ^= s << 5
	w.RandState = s
	return float32(s>>8) / 16777216.0 // 取高 24 位 / 2^24
}

// sortedKeys 供集合类字段遍历时保证确定性顺序（去重日志、图槽同步等）。
func sortedKeys[V any](m map[int32]V) []int32 {
	keys := make([]int32, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}
