package script

import "math"

const (
	minInt32  int32  = -2147483648
	maxUint32 uint32 = ^uint32(0)
)

// ValueKind 对应 Rust script/mod.rs 的 Variant 变体。数值顺序与 Rust 声明顺序一致。
type ValueKind int

const (
	// KindNil 是假值（本 VM 没有独立 False，Nil 即假）。
	KindNil ValueKind = iota
	// KindTrue 是真值。
	KindTrue
	// KindInt 是 i32 值。
	KindInt
	// KindFloat 是 f32 值。
	KindFloat
	// KindString 是运行时字符串（拼接结果等）。
	KindString
	// KindConstString 是脚本缓冲中的常量字符串，ConstAddr 存其 payload 偏移。
	KindConstString
	// KindTable 是具有值复制语义的表。
	KindTable
	// KindSavedFrame 是调用帧标记，仅 VM 内部使用。
	KindSavedFrame
)

// Table 是脚本表：u32 键的映射，另维护元素数与下一个 append 下标。
// 对应 Rust Table 的 push/insert 语义（count 只在新键时递增，next_index 单调）。
type Table struct {
	Entries   map[uint32]Value
	Count     uint32
	NextIndex uint32
}

// NewTable 创建空表。
func NewTable() *Table {
	return &Table{Entries: make(map[uint32]Value)}
}

// Push 以 NextIndex 为键 append 一个值（数组式追加）。
func (t *Table) Push(v Value) {
	if t.Entries == nil {
		t.Entries = make(map[uint32]Value)
	}
	key := t.NextIndex
	if _, existed := t.Entries[key]; !existed {
		t.Count++
	}
	t.Entries[key] = v
	if t.NextIndex != maxUint32 {
		t.NextIndex++
	}
}

// Insert 以指定键写入（映射式）；覆盖已有键不增加 Count，并把 NextIndex 推过该键。
func (t *Table) Insert(key uint32, v Value) {
	if t.Entries == nil {
		t.Entries = make(map[uint32]Value)
	}
	if _, existed := t.Entries[key]; !existed {
		t.Count++
	}
	t.Entries[key] = v
	if key >= t.NextIndex {
		if key == maxUint32 {
			t.NextIndex = key
		} else {
			t.NextIndex = key + 1
		}
	}
}

// Get 按键取表项；不存在返回 Nil 与 false。
func (t *Table) Get(key uint32) (Value, bool) {
	if t == nil {
		return NilValue(), false
	}
	v, ok := t.Entries[key]
	return v, ok
}

// SavedFrame 是 call 时压入栈的返回帧。ReturnAddr 为哨兵 maxInt 表示顶层帧
// （Rust usize::MAX），ret 到此即退出当前线程。
type SavedFrame struct {
	StackBase  int
	StackPos   int
	ReturnAddr int
	Args       int
}

// Value 是 VM 的通用值。零值即 Nil。
type Value struct {
	Kind      ValueKind
	Int       int32
	Float     float32
	Str       string
	ConstAddr uint32
	Table     *Table
	Frame     *SavedFrame
}

// NilValue 构造 Nil（假值）。
func NilValue() Value { return Value{Kind: KindNil} }

// TrueValue 构造 True（真值）。
func TrueValue() Value { return Value{Kind: KindTrue} }

// IntValue 构造 Int 值。
func IntValue(i int32) Value { return Value{Kind: KindInt, Int: i} }

// FloatValue 构造 Float 值。
func FloatValue(f float32) Value { return Value{Kind: KindFloat, Float: f} }

// StringValue 构造运行时字符串值。
func StringValue(s string) Value { return Value{Kind: KindString, Str: s} }

// ConstStringValue 构造常量字符串值；addr 是字符串 payload 在脚本缓冲中的偏移，
// syscall 会靠它判型与取文本，push_string 必须保留。
func ConstStringValue(s string, addr uint32) Value {
	return Value{Kind: KindConstString, Str: s, ConstAddr: addr}
}

// TableValue 构造表值。
func TableValue(t *Table) Value { return Value{Kind: KindTable, Table: t} }

// IsNil 判断是否为 Nil。
func (v Value) IsNil() bool { return v.Kind == KindNil }

// CanBeTrue 与 Rust canbe_true 一致：非 Nil 即真（Int(0)、空串都算真）。
func (v Value) CanBeTrue() bool { return v.Kind != KindNil }

// AsInt 仅 Int 值返回 (值, true)。
func (v Value) AsInt() (int32, bool) {
	if v.Kind != KindInt {
		return 0, false
	}
	return v.Int, true
}

// AsFloat 仅 Float 值返回 (值, true)。
func (v Value) AsFloat() (float32, bool) {
	if v.Kind != KindFloat {
		return 0, false
	}
	return v.Float, true
}

// AsString 对 String 与 ConstString 都返回 (文本, true)。
func (v Value) AsString() (string, bool) {
	if v.Kind == KindString || v.Kind == KindConstString {
		return v.Str, true
	}
	return "", false
}

// IsTable 判断是否为表值。
func (v Value) IsTable() bool { return v.Kind == KindTable }

// Clone copies a VM value across stack, global and save boundaries. rfvp
// table assignment creates an independent table, including nested values.
func (v Value) Clone() Value {
	out := v
	if v.Table != nil {
		table := &Table{
			Entries:   make(map[uint32]Value, len(v.Table.Entries)),
			Count:     v.Table.Count,
			NextIndex: v.Table.NextIndex,
		}
		for key, entry := range v.Table.Entries {
			table.Entries[key] = entry.Clone()
		}
		out.Table = table
	}
	if v.Frame != nil {
		frame := *v.Frame
		out.Frame = &frame
	}
	return out
}

// Neg 取负：Int 环绕取负（MinInt 取负仍是 MinInt）、Float 变号，其余类型原样返回。
func (v Value) Neg() Value {
	out := v.Clone()
	switch v.Kind {
	case KindInt:
		out.Int = -v.Int
	case KindFloat:
		out.Float = -v.Float
	}
	return out
}

func isStringKind(v Value) bool { return v.Kind == KindString || v.Kind == KindConstString }

func boolValue(b bool) Value {
	if b {
		return TrueValue()
	}
	return NilValue()
}

// numericFloat64 把 Int/Float 精确转 f64（f32 与 i32 都能无损进 f64）。
func numericFloat64(v Value) (float64, bool) {
	switch v.Kind {
	case KindInt:
		return float64(v.Int), true
	case KindFloat:
		return float64(v.Float), true
	}
	return 0, false
}

// VMAdd 对应 Rust vm_add：整数环绕加、数值混合转 Float、字符串拼接（结果是 String，
// 不是 ConstString）；其余组合为 Nil。
// 注意保留 Rust 的原 bug：Float+Int 分支把 Int 先转 f32 再算（TwoFloat::from(b as f32)），
// 大整数会丢精度；其余混合分支（sub/mul/div）直接用 i32 的精确值。
func VMAdd(a, b Value) Value {
	switch {
	case a.Kind == KindInt && b.Kind == KindInt:
		return IntValue(a.Int + b.Int)
	case a.Kind == KindFloat && b.Kind == KindFloat:
		return FloatValue(float32(float64(a.Float) + float64(b.Float)))
	case a.Kind == KindInt && b.Kind == KindFloat:
		return FloatValue(float32(float64(a.Int) + float64(b.Float)))
	case a.Kind == KindFloat && b.Kind == KindInt:
		// Rust vm_add 独有：Int 操作数经 f32 中转（精度损失按原文保留）。
		return FloatValue(float32(float64(a.Float) + float64(float32(b.Int))))
	case isStringKind(a) && isStringKind(b):
		return StringValue(a.Str + b.Str)
	}
	return NilValue()
}

// VMSub 对应 Rust vm_sub：仅数值组合，字符串相减为 Nil。
func VMSub(a, b Value) Value {
	switch {
	case a.Kind == KindInt && b.Kind == KindInt:
		return IntValue(a.Int - b.Int)
	case a.Kind == KindFloat && b.Kind == KindFloat:
		return FloatValue(float32(float64(a.Float) - float64(b.Float)))
	case a.Kind == KindInt && b.Kind == KindFloat:
		return FloatValue(float32(float64(a.Int) - float64(b.Float)))
	case a.Kind == KindFloat && b.Kind == KindInt:
		return FloatValue(float32(float64(a.Float) - float64(b.Int)))
	}
	return NilValue()
}

// VMMul 对应 Rust vm_mul：仅数值组合。
func VMMul(a, b Value) Value {
	switch {
	case a.Kind == KindInt && b.Kind == KindInt:
		return IntValue(a.Int * b.Int)
	case a.Kind == KindFloat && b.Kind == KindFloat:
		return FloatValue(float32(float64(a.Float) * float64(b.Float)))
	case a.Kind == KindInt && b.Kind == KindFloat:
		return FloatValue(float32(float64(a.Int) * float64(b.Float)))
	case a.Kind == KindFloat && b.Kind == KindInt:
		return FloatValue(float32(float64(a.Float) * float64(b.Int)))
	}
	return NilValue()
}

// VMDiv 对应 Rust vm_div：Int/Int 除零与 MinInt/-1 为 Nil；Float 参与时除数为零为 Nil，
// 结果 NaN（TwoFloat invalid）为 Nil，溢出到 Inf 则保留 Float(Inf)（Rust 只查 is_valid）。
func VMDiv(a, b Value) Value {
	switch {
	case a.Kind == KindInt && b.Kind == KindInt:
		if b.Int == 0 || (a.Int == minInt32 && b.Int == -1) {
			return NilValue()
		}
		return IntValue(a.Int / b.Int)
	case a.Kind == KindFloat && b.Kind == KindFloat:
		if b.Float == 0 {
			return NilValue()
		}
		q := float64(a.Float) / float64(b.Float)
		if math.IsNaN(q) {
			return NilValue()
		}
		return FloatValue(float32(q))
	case a.Kind == KindInt && b.Kind == KindFloat:
		if b.Float == 0 {
			return NilValue()
		}
		q := float64(a.Int) / float64(b.Float)
		if math.IsNaN(q) {
			return NilValue()
		}
		return FloatValue(float32(q))
	case a.Kind == KindFloat && b.Kind == KindInt:
		if b.Int == 0 {
			return NilValue()
		}
		q := float64(a.Float) / float64(b.Int)
		if math.IsNaN(q) {
			return NilValue()
		}
		return FloatValue(float32(q))
	}
	return NilValue()
}

// VMMod 对应 Rust vm_mod：仅 Int/Int；除零与 MinInt%-1 为 Nil，
// 结果符号与被除数同号（Go % 与 Rust % 一致）。
func VMMod(a, b Value) Value {
	if a.Kind == KindInt && b.Kind == KindInt {
		if b.Int == 0 || (a.Int == minInt32 && b.Int == -1) {
			return NilValue()
		}
		return IntValue(a.Int % b.Int)
	}
	return NilValue()
}

// EqualValue 对应 Rust equal：True 表示相等，Nil 表示不相等。
// 跨类型数值（如 Int(1) 与 Float(1)）不相等（Nil）；字符串在 String/ConstString 间互比文本；
// 表按指针身份比（同一 *Table 才相等）。
func EqualValue(a, b Value) Value {
	switch {
	case a.Kind == KindNil && b.Kind == KindNil:
		return TrueValue()
	case a.Kind == KindTrue && b.Kind == KindTrue:
		return TrueValue()
	case a.Kind == KindInt && b.Kind == KindInt:
		return boolValue(a.Int == b.Int)
	case a.Kind == KindFloat && b.Kind == KindFloat:
		return boolValue(a.Float == b.Float)
	case isStringKind(a) && isStringKind(b):
		return boolValue(a.Str == b.Str)
	case a.Kind == KindTable && b.Kind == KindTable:
		return boolValue(a.Table == b.Table)
	}
	return NilValue()
}

// NotEqualValue 对应 Rust not_equal：equal 的简单取反（不可比类型也为 True）。
func NotEqualValue(a, b Value) Value {
	return boolValue(EqualValue(a, b).IsNil())
}

// compareNumeric 精确比较 Int/Float 组合：纯 Int 走 i32 比较，混 Float 走 f64
// （f32 与 i32 在 f64 里都精确，与 Rust 的 TwoFloat 比较等价）。NaN 返回 ok=false。
func compareNumeric(a, b Value) (int, bool) {
	if a.Kind == KindInt && b.Kind == KindInt {
		switch {
		case a.Int > b.Int:
			return 1, true
		case a.Int < b.Int:
			return -1, true
		default:
			return 0, true
		}
	}
	af, aOK := numericFloat64(a)
	bf, bOK := numericFloat64(b)
	if !aOK || !bOK {
		return 0, false
	}
	switch {
	case af > bf:
		return 1, true
	case af < bf:
		return -1, true
	case af == bf:
		return 0, true
	}
	return 0, false // NaN
}

// GreaterValue 对应 Rust greater：数值（混 Int/Float 精确比较）与字符串（Go 字符串序，
// Rust 用普通 String 比较而非 lstrcmpA）可比，其余为 Nil。
func GreaterValue(a, b Value) Value {
	if isStringKind(a) && isStringKind(b) {
		return boolValue(a.Str > b.Str)
	}
	if cmp, ok := compareNumeric(a, b); ok {
		return boolValue(cmp > 0)
	}
	return NilValue()
}

// LessValue 对应 Rust less：语义同 GreaterValue 的镜像。
func LessValue(a, b Value) Value {
	if isStringKind(a) && isStringKind(b) {
		return boolValue(a.Str < b.Str)
	}
	if cmp, ok := compareNumeric(a, b); ok {
		return boolValue(cmp < 0)
	}
	return NilValue()
}

// GreaterEqualValue 对应 Rust greater_equal：实现为 !(lhs < rhs) 的取反。
// 因此不可比类型（less 为 Nil）结果为 True——这是 Rust 的原文行为，保留。
func GreaterEqualValue(a, b Value) Value {
	return boolValue(LessValue(a, b).IsNil())
}

// LessEqualValue 对应 Rust less_equal：实现为 !(lhs > rhs) 的取反。
// 同样，不可比类型结果为 True（Rust 原文怪癖，保留）。
func LessEqualValue(a, b Value) Value {
	return boolValue(GreaterValue(a, b).IsNil())
}

// AndValue 对应 Rust and：任一为 Nil 则 Nil，否则 True。
func AndValue(a, b Value) Value {
	if a.IsNil() || b.IsNil() {
		return NilValue()
	}
	return TrueValue()
}

// OrValue 对应 Rust or：两者皆 Nil 则 Nil，否则 True。
func OrValue(a, b Value) Value {
	if a.IsNil() && b.IsNil() {
		return NilValue()
	}
	return TrueValue()
}
