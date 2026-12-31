package vm

// Value：VM 运行时参数的 tagged union（对应 Rust 的 runtime::Value）。
//
// 表示方式刻意用**扁平结构体 + 判别字段**，不做接口/装箱：VM 每一步都要弹出
// 参数，接口断言在 ARM 上是可测量的一笔开销；而 VM 只有五种值形态，扁平结构
// 足够表达。
//
// NamedArg（CD_COMMAND 的具名参数）在 Rust 里是 `NamedArg{id, value}` 的递归
// 盒子。这里用 Kind=VNamed + Name + InnerKind/Inner* 字段展开一层：Siglus 的
// 具名参数只会包住标量/元素，不会再包一层 NamedArg，所以单层展开语义等价且
// 不分配。
type ValueKind uint8

const (
	VInt ValueKind = iota
	VStr
	VElement
	VList
	VNamed
)

type Value struct {
	Kind ValueKind
	N    int64
	S    string
	Elm  []int32
	List []Value
	// Name 是 NamedArg 的 arg id（Kind==VNamed 时有效）。
	Name int32
	// InnerKind/Inner* 是 NamedArg 内部值；Kind!=VNamed 时忽略。
	InnerKind ValueKind
	InnerN    int64
	InnerS    string
	InnerElm  []int32
	InnerList []Value
}

func IntValue(v int64) Value       { return Value{Kind: VInt, N: v} }
func StrValue(s string) Value      { return Value{Kind: VStr, S: s} }
func ElementValue(e []int32) Value { return Value{Kind: VElement, Elm: e} }

// NamedArg 构造一个具名参数（包住 v）。
func NamedArg(name int32, v Value) Value {
	nv := Value{Kind: VNamed, Name: name, InnerKind: v.Kind, InnerN: v.N, InnerS: v.S, InnerElm: v.Elm, InnerList: v.List}
	if v.Kind == VNamed {
		// 防御：具名参数不嵌套；若真的来了，压平成内层。
		return NamedArg(name, v.Unwrap())
	}
	return nv
}

// Unwrap 去掉最外层 NamedArg（非 Named 原样返回）。
func (v Value) Unwrap() Value {
	if v.Kind != VNamed {
		return v
	}
	out := Value{Kind: v.InnerKind, N: v.InnerN, S: v.InnerS, Elm: v.InnerElm, List: v.InnerList}
	// 内层若还是 Named（不应发生），继续拆。
	if out.Kind == VNamed {
		return out.Unwrap()
	}
	return out
}

// AsI64 取整数：Int/Label/NamedArg 拆包后有效。
func (v Value) AsI64() (int64, bool) {
	u := v.Unwrap()
	if u.Kind == VInt {
		return u.N, true
	}
	return 0, false
}

// AsStr 取字符串。
func (v Value) AsStr() (string, bool) {
	u := v.Unwrap()
	if u.Kind == VStr {
		return u.S, true
	}
	return "", false
}

// AsElement 取元素链。
func (v Value) AsElement() ([]int32, bool) {
	u := v.Unwrap()
	if u.Kind == VElement && len(u.Elm) > 0 {
		return u.Elm, true
	}
	return nil, false
}

// AsList 取列表。
func (v Value) AsList() ([]Value, bool) {
	u := v.Unwrap()
	if u.Kind == VList {
		return u.List, true
	}
	return nil, false
}
