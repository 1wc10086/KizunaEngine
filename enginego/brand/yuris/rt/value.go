// Package rt 是 yuris 运行核（对应参考实现的 yu-rt）。
//
// 零硬编码不变式（A5）：命令序号、系统变量 id、标签、脚本号、屏幕尺寸、
// FPS 默认值等**全部在运行期从游戏工程数据装载**；本包内不存在内置命令表
// 或默认表。允许进代码的只有引擎算法语义（指令语义、混合公式、调度规则）。
package rt

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// VarSpace 是变量空间（源码前缀字节）。
type VarSpace int

const (
	// SpaceAt 是 `@`（0x40）数值变量。
	SpaceAt VarSpace = iota
	// SpaceDollar 是 `$`（0x24）字符串变量。
	SpaceDollar
	// SpaceLegacyStr 是 `#`（0x23）ERIS 旧式字符串变量空间（`$G(n)`/`$L(n)`）。
	SpaceLegacyStr
	// SpaceLegacyNum 是 `` ` ``（0x60）ERIS 旧式数值变量空间（`@G(n)`/`@L(n)`）。
	SpaceLegacyNum
	// SpaceOther 是其它前缀，原样保留。
	SpaceOther
)

// FromPrefix 由前缀字节解析（编译产物里就是源码字符的字节）。
func (s VarSpace) FromPrefix(b byte) VarSpace {
	switch b {
	case 0x40:
		return SpaceAt
	case 0x24:
		return SpaceDollar
	case 0x23:
		return SpaceLegacyStr
	case 0x60:
		return SpaceLegacyNum
	default:
		return SpaceOther
	}
}

// Prefix 返回前缀字节。
func (s VarSpace) Prefix() byte {
	switch s {
	case SpaceAt:
		return 0x40
	case SpaceDollar:
		return 0x24
	case SpaceLegacyStr:
		return 0x23
	case SpaceLegacyNum:
		return 0x60
	default:
		return 0
	}
}

// IsLegacy 报告该空间是否为 ERIS 旧式空间（读取时按 id 的声明类型归一化）。
func (s VarSpace) IsLegacy() bool { return s == SpaceLegacyNum || s == SpaceLegacyStr }

// VarRef 是变量引用：`[前缀][id:u16]`（编译期已把名字消解成 id）。
type VarRef struct {
	Space VarSpace
	ID    uint16
}

// Display 是 `@1234` / `$55` 形式，供事件流与诊断。
func (v VarRef) Display() string { return fmt.Sprintf("%c%d", v.Space.Prefix(), v.ID) }

// ElemType 是变量元素类型（与 YSVR 的 value_type 1/2/3 一致）。
type ElemType int

const (
	ElemInt ElemType = iota + 1
	ElemFloat
	ElemStr
)

// FromCode 由码解析（1=INT 2=FLT 3=STR）。
func (e ElemType) FromCode(code byte) (ElemType, bool) {
	switch code {
	case 1:
		return ElemInt, true
	case 2:
		return ElemFloat, true
	case 3:
		return ElemStr, true
	}
	return ElemInt, false
}

func (e ElemType) String() string {
	switch e {
	case ElemInt:
		return "INT"
	case ElemFloat:
		return "FLT"
	default:
		return "STR"
	}
}

// DefaultValue 返回该类型的零值。
func (e ElemType) DefaultValue() Value {
	switch e {
	case ElemInt:
		return Value{Kind: ValueInt, Int: 0}
	case ElemFloat:
		return Value{Kind: ValueFloat, Float: 0}
	default:
		return Value{Kind: ValueStr, Str: nil}
	}
}

// ValueKind 是值的类型标签。
type ValueKind int

const (
	ValueInt ValueKind = iota
	ValueFloat
	ValueStr
)

// Value 是运行时值。字符串保存**原始字节**（编码转换属于显示/格式边界）。
type Value struct {
	Kind  ValueKind
	Int   int64
	Float float64
	Str   []byte
}

// IntValue / FloatValue / StrValue 是构造助手。
func IntValue(v int64) Value     { return Value{Kind: ValueInt, Int: v} }
func FloatValue(v float64) Value { return Value{Kind: ValueFloat, Float: v} }
func StrValue(v []byte) Value    { return Value{Kind: ValueStr, Str: v} }

func (v Value) TypeName() string {
	switch v.Kind {
	case ValueInt:
		return "INT"
	case ValueFloat:
		return "FLT"
	default:
		return "STR"
	}
}

// AsInt 取整数；非 INT 返回 false。
func (v Value) AsInt() (int64, bool) {
	if v.Kind == ValueInt {
		return v.Int, true
	}
	return 0, false
}

// AsFloat 取浮点；INT/FLT 都可（数值提升）。
func (v Value) AsFloat() (float64, bool) {
	switch v.Kind {
	case ValueInt:
		return float64(v.Int), true
	case ValueFloat:
		return v.Float, true
	}
	return 0, false
}

// Truthy 是真值判定：数值非零为真。字符串真值语义未取证（DIV-RT-002）。
func (v Value) Truthy() (bool, diag.Diag) {
	switch v.Kind {
	case ValueInt:
		return v.Int != 0, diag.Diag{}
	case ValueFloat:
		return v.Float != 0, diag.Diag{}
	default:
		return false, diag.Unimplemented(diag.CodeUndetermined, diag.BoundaryScript)
	}
}

// EventRepr 是事件表示（稳定、可回读）。
func (v Value) EventRepr() string {
	switch v.Kind {
	case ValueInt:
		return strconv.FormatInt(v.Int, 10)
	case ValueFloat:
		return FormatFloat(v.Float)
	default:
		return string(v.Str)
	}
}

// FormatFloat 是浮点事件表示：整数值省略小数，其余用最短可回读表示。
func FormatFloat(v float64) string {
	if math.IsNaN(v) {
		return "nan"
	}
	if math.IsInf(v, 1) {
		return "inf"
	}
	if math.IsInf(v, -1) {
		return "-inf"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Add：STR+STR 拼接（手册 variable.html 例 6/7）；INT+INT i64 环绕；
// 数值混合提升 f64。
func (v Value) Add(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueStr && rhs.Kind == ValueStr {
		out := make([]byte, 0, len(v.Str)+len(rhs.Str))
		out = append(out, v.Str...)
		out = append(out, rhs.Str...)
		return StrValue(out), diag.Diag{}
	}
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return IntValue(v.Int + rhs.Int), diag.Diag{}
	}
	a, aok := v.AsFloat()
	b, bok := rhs.AsFloat()
	if aok && bok {
		return FloatValue(a + b), diag.Diag{}
	}
	return Value{}, typeMix("+", v, rhs)
}

func (v Value) Sub(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return IntValue(v.Int - rhs.Int), diag.Diag{}
	}
	a, aok := v.AsFloat()
	b, bok := rhs.AsFloat()
	if aok && bok {
		return FloatValue(a - b), diag.Diag{}
	}
	return Value{}, typeMix("-", v, rhs)
}

func (v Value) Mul(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return IntValue(v.Int * rhs.Int), diag.Diag{}
	}
	a, aok := v.AsFloat()
	b, bok := rhs.AsFloat()
	if aok && bok {
		return FloatValue(a * b), diag.Diag{}
	}
	return Value{}, typeMix("*", v, rhs)
}

// Div。官方 opcode 47 的除零分支**不是**硬件异常：整数除零写 0；
// 浮点除零保持被除数不变（既不产生 ±Inf 也不产生 NaN）。
func (v Value) Div(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		if rhs.Int == 0 {
			return IntValue(0), diag.Diag{}
		}
		return IntValue(v.Int / rhs.Int), diag.Diag{}
	}
	a, aok := v.AsFloat()
	b, bok := rhs.AsFloat()
	if aok && bok {
		if b == 0 {
			return FloatValue(a), diag.Diag{}
		}
		return FloatValue(a / b), diag.Diag{}
	}
	return Value{}, typeMix("/", v, rhs)
}

// Rem。opcode 37 与 / 同构：整数除数为 0 时直接写 0；浮点模式保持被除数。
func (v Value) Rem(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		if rhs.Int == 0 {
			return IntValue(0), diag.Diag{}
		}
		return IntValue(v.Int % rhs.Int), diag.Diag{}
	}
	a, aok := v.AsFloat()
	b, bok := rhs.AsFloat()
	if aok && bok {
		if b == 0 {
			return FloatValue(a), diag.Diag{}
		}
		return FloatValue(math.Mod(a, b)), diag.Diag{}
	}
	return Value{}, typeMix("%", v, rhs)
}

// Eq：数值比较与字符串逐字节比较。字符串与数值互比未取证 → VAR_TYPE。
func (v Value) Eq(rhs Value) (bool, diag.Diag) {
	if v.Kind == ValueStr && rhs.Kind == ValueStr {
		return string(v.Str) == string(rhs.Str), diag.Diag{}
	}
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return v.Int == rhs.Int, diag.Diag{}
	}
	if v.Kind == ValueFloat && rhs.Kind == ValueFloat {
		return v.Float == rhs.Float, diag.Diag{}
	}
	a, aok := v.AsFloat()
	b, bok := rhs.AsFloat()
	if aok && bok {
		return a == b, diag.Diag{}
	}
	return false, typeMix("==", v, rhs)
}

func (v Value) Ne(rhs Value) (bool, diag.Diag) {
	eq, d := v.Eq(rhs)
	if d.Code != "" {
		return false, d
	}
	return !eq, diag.Diag{}
}

// Ordering reads the numeric slot, which the engine clears when pushing a
// string (DIV-RT-002). Equality still keeps the distinct string comparison.
func (v Value) cmp(rhs Value) int {
	a, _ := v.AsFloat()
	b, _ := rhs.AsFloat()
	switch {
	case a < b:
		return -1
	case a > b || math.IsNaN(a) || math.IsNaN(b):
		return 1
	default:
		return 0
	}
}

func (v Value) Lt(rhs Value) (bool, diag.Diag) { return v.cmp(rhs) < 0, diag.Diag{} }
func (v Value) Le(rhs Value) (bool, diag.Diag) { return v.cmp(rhs) <= 0, diag.Diag{} }
func (v Value) Gt(rhs Value) (bool, diag.Diag) { return v.cmp(rhs) > 0, diag.Diag{} }
func (v Value) Ge(rhs Value) (bool, diag.Diag) { return v.cmp(rhs) >= 0, diag.Diag{} }

// integerOperand is used only in numeric parameter windows. Match the
// reference cast even on architectures with different out-of-range FP casts.
func (v Value) integerOperand() Value {
	if v.Kind != ValueFloat {
		return v
	}
	switch f := v.Float; {
	case math.IsNaN(f):
		return IntValue(0)
	case f >= 0x1p63:
		return IntValue(math.MaxInt64)
	case f <= -0x1p63:
		return IntValue(math.MinInt64)
	default:
		return IntValue(int64(f))
	}
}

// 位运算（仅 INT；旁线 §3.9.2：65/79/94 只有整数分支）。
func (v Value) BitAnd(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return IntValue(v.Int & rhs.Int), diag.Diag{}
	}
	return Value{}, typeMix("&", v, rhs)
}

func (v Value) BitOr(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return IntValue(v.Int | rhs.Int), diag.Diag{}
	}
	return Value{}, typeMix("|", v, rhs)
}

func (v Value) BitXor(rhs Value) (Value, diag.Diag) {
	if v.Kind == ValueInt && rhs.Kind == ValueInt {
		return IntValue(v.Int ^ rhs.Int), diag.Diag{}
	}
	return Value{}, typeMix("^", v, rhs)
}

// LogAnd / LogOr（手册 control/if.html：两侧表达式先行求值，无短路）。
func (v Value) LogAnd(rhs Value) (Value, diag.Diag) {
	a, d := v.Truthy()
	if d.Code != "" {
		return Value{}, d
	}
	b, d := rhs.Truthy()
	if d.Code != "" {
		return Value{}, d
	}
	if a && b {
		return IntValue(1), diag.Diag{}
	}
	return IntValue(0), diag.Diag{}
}

func (v Value) LogOr(rhs Value) (Value, diag.Diag) {
	a, d := v.Truthy()
	if d.Code != "" {
		return Value{}, d
	}
	b, d := rhs.Truthy()
	if d.Code != "" {
		return Value{}, d
	}
	if a || b {
		return IntValue(1), diag.Diag{}
	}
	return IntValue(0), diag.Diag{}
}

func (v Value) Neg() (Value, diag.Diag) {
	switch v.Kind {
	case ValueInt:
		return IntValue(-v.Int), diag.Diag{}
	case ValueFloat:
		return FloatValue(-v.Float), diag.Diag{}
	default:
		return Value{}, typeMix("unary -", v, v)
	}
}

// CastToStr 是 `$()`（opcode 0x73）：INT → 十进制；FLT → `%f`（六位小数）。
func (v Value) CastToStr() Value {
	switch v.Kind {
	case ValueStr:
		return v
	case ValueInt:
		return StrValue([]byte(strconv.FormatInt(v.Int, 10)))
	default:
		return StrValue([]byte(fmt.Sprintf("%.6f", v.Float)))
	}
}

// CastToInt 是 `@()`（opcode 0x69）：字符串 → 数值。
// `0x` 前缀按十六进制；否则十进制/浮点。非法输入报 Unimplemented。
func (v Value) CastToInt() (Value, diag.Diag) {
	switch v.Kind {
	case ValueInt:
		return v, diag.Diag{}
	case ValueFloat:
		return IntValue(int64(v.Float)), diag.Diag{}
	default:
		text := strings.TrimSpace(string(v.Str))
		if text == "" {
			// The scanner is already at the end of a blank argument; the
			// original @() then takes the decimal path and returns zero.
			return IntValue(0), diag.Diag{}
		}
		var parsed int64
		var err error
		if strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X") {
			parsed, err = strconv.ParseInt(text[2:], 16, 64)
		} else if strings.Contains(text, ".") {
			var f float64
			f, err = strconv.ParseFloat(text, 64)
			parsed = int64(f)
		} else {
			parsed, err = strconv.ParseInt(text, 10, 64)
		}
		if err != nil {
			return Value{}, diag.Unimplemented(diag.CodeUndetermined, diag.BoundaryScript)
		}
		return IntValue(parsed), diag.Diag{}
	}
}

func typeMix(op string, a, b Value) diag.Diag {
	return diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
		"运算符 %s 两侧类型不匹配：%s / %s", op, a.TypeName(), b.TypeName())
}

// readI64 读 8 字节小端 i64。
func readI64(payload []byte) (int64, diag.Diag) {
	if len(payload) < 8 {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"8 字节立即数载荷长度不符: %d", len(payload))
	}
	return int64(binary.LittleEndian.Uint64(payload[:8])), diag.Diag{}
}

var _ = format.CodecCp932
