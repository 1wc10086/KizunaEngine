package rt

import (
	"encoding/binary"
	"math"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 表达式字节码求值。
//
// 记录格式（引擎取证 §3.9）：`[op:u8][payload_len:u16 LE][payload:payload_len]`。
// 走查器按 `i += 3 + u16(src+i+1)` 前进，按首字节查分派表。
// 本文件复刻该记录切分，**不做文本解析**。

// RawInstr 是一条已切分的表达式记录。
type RawInstr struct {
	Offset  int
	Op      byte
	Payload []byte
}

// Slot 是求值栈上的一个槽：要么是值，要么是变量引用（引擎的平行引用栈模型）。
//
// 用**内联值 + 标记位**而不是 `*Value`：早期实现每个字面量/中间结果都 `&v`
// 堆分配一个 48 字节 Value，再 `append` 到栈上。ERIS 主循环每帧约 1.2 万条
// 命令、每条 5–20 个槽 ⇒ 每秒数百万次小对象分配，GC 把 CPU 吃在
// `duffcopy/duffzero/scanobject`（实测占 25%+）。内联后整条求值路径不分配，
// 只有字符串结果（Value.Str）仍按值持有原切片。
//
// 注意：`Kind` 的零值是 ValueInt，所以值槽必须用 HasVal 而非 Kind 判别。
type Slot struct {
	Val    Value
	Ref    VarRef
	HasVal bool
	HasRef bool
}

// ValSlot / RefSlot 构造助手。
func ValSlot(v Value) Slot  { return Slot{Val: v, HasVal: true} }
func RefSlot(r VarRef) Slot { return Slot{Ref: r, HasRef: true} }

// VarAccess 是求值期变量访问（由 VM 实现：变量域 + 系统变量 + 输入快照）。
type VarAccess interface {
	Read(varr VarRef, indices []int64) (Value, diag.Diag)
	// ReadScalarInt 是标量整数快速读取（命中返回非 nil）。
	ReadScalarInt(varr VarRef) (*int64, diag.Diag)
}

// SimpleExprKind 是预编译简单表达式的形态。
//
// 只覆盖编译器实际生成的最常见形态（常量 / 变量 / 一次整数二元运算）。
// 与参考 `yu-rt/src/expr.rs:136` 的 `SimpleExpr` 同形：这些形态在 IF 条件、
// LET 右值、WAIT 参数等热路径上占绝大多数，可直接读标量槽而不必建槽栈、
// 逐指令分派。
type SimpleExprKind int

const (
	// SimpleNone 表示该窗口不适用快速路径（走通用栈机）。
	SimpleNone SimpleExprKind = iota
	SimpleConst
	SimpleVar
	SimpleVarOpConst // var <op> const
	SimpleConstOpVar // const <op> var（非交换律算子）
	SimpleVarOpVar   // var <op> var
)

// SimpleExpr 是预编译的简单值表达式（求值顺序与通用栈机一致）。
type SimpleExpr struct {
	Kind  SimpleExprKind
	A     VarRef
	B     VarRef
	Value int64
	Op    byte
}

// simpleExprOf 尝试把已解码窗口识别为 SimpleExpr。
//
// 判定与参考 `simple_expr` 严格同形：单条必须是整数立即数或 0x48 取值；
// 三条必须是「立即数/0x48」+「立即数/0x48」+ 可折叠整数二元算子。
// 其余形态一律返回 SimpleNone，交给通用栈机（语义不变）。
func simpleExprOf(instrs []RawInstr) SimpleExpr {
	switch len(instrs) {
	case 1:
		if value, ok := intConstOf(instrs[0]); ok {
			return SimpleExpr{Kind: SimpleConst, Value: value}
		}
		if instrs[0].Op == 0x48 {
			if r, ok := varOf(instrs[0]); ok {
				return SimpleExpr{Kind: SimpleVar, A: r}
			}
		}
		return SimpleExpr{}
	case 3:
		op := instrs[2].Op
		if !isSimpleBinaryOp(op) {
			return SimpleExpr{}
		}
		var lhs, rhs SimpleExpr
		if value, ok := intConstOf(instrs[0]); ok {
			lhs = SimpleExpr{Kind: SimpleConst, Value: value}
		} else if instrs[0].Op == 0x48 {
			r, ok := varOf(instrs[0])
			if !ok {
				return SimpleExpr{}
			}
			lhs = SimpleExpr{Kind: SimpleVar, A: r}
		} else {
			return SimpleExpr{}
		}
		if value, ok := intConstOf(instrs[1]); ok {
			rhs = SimpleExpr{Kind: SimpleConst, Value: value}
		} else if instrs[1].Op == 0x48 {
			r, ok := varOf(instrs[1])
			if !ok {
				return SimpleExpr{}
			}
			rhs = SimpleExpr{Kind: SimpleVar, A: r}
		} else {
			return SimpleExpr{}
		}
		return foldSimpleExpr(op, lhs, rhs)
	}
	return SimpleExpr{}
}

func foldSimpleExpr(op byte, lhs, rhs SimpleExpr) SimpleExpr {
	switch {
	case lhs.Kind == SimpleConst && rhs.Kind == SimpleConst:
		if value, ok := foldIntPair(op, lhs.Value, rhs.Value); ok {
			return SimpleExpr{Kind: SimpleConst, Value: value}
		}
		return SimpleExpr{}
	case lhs.Kind == SimpleVar && rhs.Kind == SimpleConst:
		return SimpleExpr{Kind: SimpleVarOpConst, A: lhs.A, Op: op, Value: rhs.Value}
	case lhs.Kind == SimpleConst && rhs.Kind == SimpleVar:
		if isCommutativeOp(op) {
			return SimpleExpr{Kind: SimpleVarOpConst, A: rhs.A, Op: op, Value: lhs.Value}
		}
		return SimpleExpr{Kind: SimpleConstOpVar, A: rhs.A, Op: op, Value: lhs.Value}
	case lhs.Kind == SimpleVar && rhs.Kind == SimpleVar:
		return SimpleExpr{Kind: SimpleVarOpVar, A: lhs.A, B: rhs.A, Op: op}
	}
	return SimpleExpr{}
}

func isSimpleBinaryOp(op byte) bool {
	switch op {
	case 0x21, 0x25, 0x26, 0x2a, 0x2b, 0x2d, 0x2f, 0x3c, 0x3d, 0x3e, 0x41, 0x4f, 0x53, 0x5a, 0x5e, 0x7c:
		return true
	}
	return false
}

func isCommutativeOp(op byte) bool {
	switch op {
	case 0x2b, 0x2a, 0x26, 0x41, 0x4f, 0x5e, 0x21, 0x3d, 0x7c:
		return true
	}
	return false
}

// foldIntPair 折叠两个整数立即数；除零/取余不在此处复刻（返回 false）。
func foldIntPair(op byte, a, b int64) (int64, bool) {
	switch op {
	case 0x2b:
		return a + b, true
	case 0x2d:
		return a - b, true
	case 0x2a:
		return a * b, true
	case 0x26:
		return boolToInt(a != 0 && b != 0), true
	case 0x41:
		return a & b, true
	case 0x4f:
		return a | b, true
	case 0x5e:
		return a ^ b, true
	case 0x21:
		return boolToInt(a != b), true
	case 0x3d:
		return boolToInt(a == b), true
	case 0x3c:
		return boolToInt(a < b), true
	case 0x3e:
		return boolToInt(a > b), true
	case 0x53:
		return boolToInt(a <= b), true
	case 0x5a:
		return boolToInt(a >= b), true
	case 0x7c:
		return boolToInt(a != 0 || b != 0), true
	}
	return 0, false
}

// intConstOf 取整数立即数（0x42/0x57/0x49/0x4c）。
func intConstOf(ins RawInstr) (int64, bool) {
	switch ins.Op {
	case 0x42:
		if len(ins.Payload) == 1 {
			return int64(int8(ins.Payload[0])), true
		}
	case 0x57:
		if len(ins.Payload) == 2 {
			return int64(int16(binary.LittleEndian.Uint16(ins.Payload))), true
		}
	case 0x49:
		if len(ins.Payload) == 4 {
			return int64(int32(binary.LittleEndian.Uint32(ins.Payload))), true
		}
	case 0x4c:
		if len(ins.Payload) == 8 {
			return int64(binary.LittleEndian.Uint64(ins.Payload[:8])), true
		}
	}
	return 0, false
}

// IndexExprKind 是预编译下标表达式的形态。
type IndexExprKind int

const (
	IndexNone IndexExprKind = iota
	IndexConst
	IndexVar
	IndexVarOpConst
)

// IndexExpr 是左值的一个下标表达式。
type IndexExpr struct {
	Kind  IndexExprKind
	Var   VarRef
	Op    byte
	Value int64
}

// LValuePlan 是左值窗口的预编译计划（变量 + 各维下标表达式）。
//
// 与参考 `yu-rt/src/expr.rs:246` 的 `LValuePlan` 同形。
type LValuePlan struct {
	Var     VarRef
	Indices []IndexExpr
}

// lvaluePlanOf 尝试把已解码窗口识别为「变量引用 + 简单下标」。
//
// 判定与通用左值路径严格同形：首条必须是引用指令（0x56/0x76），末条 0x29
// 是左值标记；中间只允许常量、0x48 取值、0x2c 空操作与可折叠的整数二元
// 运算。命中即能省掉槽栈与逐指令分派；未命中仍走通用路径。
func lvaluePlanOf(instrs []RawInstr) (LValuePlan, bool) {
	if len(instrs) == 0 {
		return LValuePlan{}, false
	}
	if instrs[0].Op != 0x56 && instrs[0].Op != 0x76 {
		return LValuePlan{}, false
	}
	varr, ok := varOf(instrs[0])
	if !ok {
		return LValuePlan{}, false
	}
	rest := instrs[1:]
	body := rest
	if n := len(rest); n > 0 && rest[n-1].Op == 0x29 {
		body = rest[:n-1]
	}
	var stack []IndexExpr
	for i := range body {
		ins := body[i]
		switch ins.Op {
		case 0x2c:
		case 0x42, 0x57, 0x49, 0x4c:
			value, ok := intConstOf(ins)
			if !ok {
				return LValuePlan{}, false
			}
			stack = append(stack, IndexExpr{Kind: IndexConst, Value: value})
		case 0x48:
			r, ok := varOf(ins)
			if !ok {
				return LValuePlan{}, false
			}
			stack = append(stack, IndexExpr{Kind: IndexVar, Var: r})
		case 0x21, 0x25, 0x26, 0x2a, 0x2b, 0x2d, 0x2f, 0x3c, 0x3d, 0x3e, 0x41, 0x4f, 0x53, 0x5a, 0x5e, 0x7c:
			if len(stack) < 2 {
				return LValuePlan{}, false
			}
			rhs := stack[len(stack)-1]
			lhs := stack[len(stack)-2]
			stack = stack[:len(stack)-2]
			folded, ok := foldIndexBinop(ins.Op, lhs, rhs)
			if !ok {
				return LValuePlan{}, false
			}
			stack = append(stack, folded)
		default:
			return LValuePlan{}, false
		}
	}
	return LValuePlan{Var: varr, Indices: stack}, true
}

func foldIndexBinop(op byte, lhs, rhs IndexExpr) (IndexExpr, bool) {
	switch {
	case lhs.Kind == IndexConst && rhs.Kind == IndexConst:
		var value int64
		switch op {
		case 0x2b:
			value = lhs.Value + rhs.Value
		case 0x2d:
			value = lhs.Value - rhs.Value
		case 0x2a:
			value = lhs.Value * rhs.Value
		case 0x41:
			value = lhs.Value & rhs.Value
		case 0x4f:
			value = lhs.Value | rhs.Value
		case 0x5e:
			value = lhs.Value ^ rhs.Value
		default:
			return IndexExpr{}, false
		}
		return IndexExpr{Kind: IndexConst, Value: value}, true
	case lhs.Kind == IndexVar && rhs.Kind == IndexConst:
		switch op {
		case 0x2b, 0x2d, 0x2a, 0x41, 0x4f, 0x5e:
			return IndexExpr{Kind: IndexVarOpConst, Var: lhs.Var, Op: op, Value: rhs.Value}, true
		}
	case lhs.Kind == IndexConst && rhs.Kind == IndexVar:
		switch op {
		case 0x2b, 0x2a, 0x41, 0x4f, 0x5e:
			return IndexExpr{Kind: IndexVarOpConst, Var: rhs.Var, Op: op, Value: lhs.Value}, true
		}
	}
	return IndexExpr{}, false
}

// EvalSimple 执行预编译简单表达式（IF/LET/WAIT 热路径；语义与通用栈机一致）。
func (e *Evaluator) EvalSimple(expr SimpleExpr) (Value, diag.Diag) {
	switch expr.Kind {
	case SimpleConst:
		return IntValue(expr.Value), diag.Diag{}
	case SimpleVar:
		return e.simpleOperand(expr.A)
	case SimpleVarOpConst:
		lhs, d := e.simpleOperand(expr.A)
		if d.Code != "" {
			return Value{}, d
		}
		return evalBinary(expr.Op, lhs, IntValue(expr.Value))
	case SimpleConstOpVar:
		rhs, d := e.simpleOperand(expr.A)
		if d.Code != "" {
			return Value{}, d
		}
		return evalBinary(expr.Op, IntValue(expr.Value), rhs)
	case SimpleVarOpVar:
		lhs, d := e.simpleOperand(expr.A)
		if d.Code != "" {
			return Value{}, d
		}
		rhs, d := e.simpleOperand(expr.B)
		if d.Code != "" {
			return Value{}, d
		}
		return evalBinary(expr.Op, lhs, rhs)
	}
	return Value{}, diag.WithDetail(diag.Fatal(diag.CodeInternal, diag.BoundaryScript),
		"EvalSimple 收到空计划")
}

// EvalSimpleInt 是整数参数窗口（LOOP[SET]/WAIT[TIME]）的简单表达式求值。
//
// 与参考 `Vm::eval_window_int`(yu-rt/src/vm.rs:2959-2965) 逐字同口径：
// 命中 simple 计划时**按普通口味求值**，再对**结果**做 `to_int_param`
// （FLT → 向零截断；STR → 类型错误）。注意通用栈机路径（整数口味）是先把
// 操作数截断再运算，因此两者只在「FLT 变量参与算术」时结果不同 —— 参考
// 实现就是这种分工，这里必须同型，不能"顺手统一"。
func (e *Evaluator) EvalSimpleInt(expr SimpleExpr) (Value, diag.Diag) {
	v, d := e.EvalSimple(expr)
	if d.Code != "" {
		return Value{}, d
	}
	return v.integerOperand(), diag.Diag{}
}

// simpleOperand 是快速路径的操作数取值：标量整数直读，其余走通用读取。
func (e *Evaluator) simpleOperand(r VarRef) (Value, diag.Diag) {
	if n, d := e.access.ReadScalarInt(r); n != nil {
		return IntValue(*n), d
	} else if d.Code != "" {
		return Value{}, d
	}
	return e.access.Read(r, nil)
}

// EvalLValuePlan 执行预编译左值计划（与通用左值路径同语义）。
//
// 先求值全部下标再统一校验整数，与通用路径「表达式错误优先、下标类型错误
// 在后」的顺序一致。语料里下标最多 4 段，内联后备数组覆盖常见形状
// （与参考的 `SmallVec` 同目的，避免每次求值都从零增长切片）。
func (e *Evaluator) EvalLValuePlan(plan LValuePlan) (LValue, diag.Diag) {
	var scratch [8]int64
	indices := scratch[:0]
	for i := range plan.Indices {
		expr := plan.Indices[i]
		var value Value
		switch expr.Kind {
		case IndexConst:
			value = IntValue(expr.Value)
		case IndexVar:
			v, d := e.simpleOperand(expr.Var)
			if d.Code != "" {
				return LValue{}, d
			}
			value = v
		case IndexVarOpConst:
			lhs, d := e.simpleOperand(expr.Var)
			if d.Code != "" {
				return LValue{}, d
			}
			v, d := evalBinary(expr.Op, lhs, IntValue(expr.Value))
			if d.Code != "" {
				return LValue{}, d
			}
			value = v
		default:
			return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeInternal, diag.BoundaryScript),
				"EvalLValuePlan 收到空下标计划")
		}
		if value.Kind != ValueInt {
			return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"下标必须是整数, 得到 %s", value.TypeName())
		}
		indices = append(indices, value.Int)
	}
	if len(indices) == 0 {
		return LValue{Var: plan.Var}, diag.Diag{}
	}
	// 只有真的超过 8 个下标才用切片尾部继续扩容；≤8 时整份切片逃逸一次。
	return LValue{Var: plan.Var, Indices: indices}, diag.Diag{}
}

// Evaluator 是表达式求值器。
type Evaluator struct {
	access VarAccess
	codec  format.Codec
	tunnel *format.TunnelTable
	// stackArr 是求值栈的**定长后备数组**。
	//
	// 为什么不用 `var stack []Slot`：Slot 是 72 字节，每次求值新建切片、append
	// 扩容都要整块拷贝；实测语料的表达式栈深最多 1–2 层、指令数最多 41 条，
	// 64 槽足够全部语料，且不产生堆分配与扩容拷贝（profile 里
	// `duffcopy` 17% + `duffzero` 12% 主要来自这里）。
	// 极端情况下超过 64 槽时 append 会自行扩容，语义不变。
	stackArr [64]Slot
}

// NewEvaluator 建一个默认 CP932 的求值器。
func NewEvaluator(access VarAccess) *Evaluator {
	return &Evaluator{access: access, codec: format.CodecCp932}
}

// WithCodec 按执行层全局 codec 扫描字符串字面量。
func WithCodec(access VarAccess, codec format.Codec) *Evaluator {
	return &Evaluator{access: access, codec: codec}
}

// BuildEvaluator 把已有求值器绑定到 (access, codec)，避免每次热调用新建。
//
// 求值器只持两字段、求值过程不存状态（栈在调用方），复用安全；调用方需保证
// 不同时使用同一实例（本项目的求值全部在 VM 的单线程命令泵里串行执行）。
func BuildEvaluator(dst *Evaluator, access VarAccess, codec format.Codec) *Evaluator {
	dst.access = access
	dst.codec = codec
	return dst
}

// EvalValue 求值并取末值（LET 右值 / 条件 / 参数）。
func (e *Evaluator) EvalValue(window []byte) (Value, diag.Diag) {
	instrs, d := decodeWindow(window, false)
	if d.Code != "" {
		return Value{}, d
	}
	return e.EvalValueInstrs(instrs)
}

// EvalValueInstrs 是已解码窗口的求值入口。
func (e *Evaluator) EvalValueInstrs(instrs []RawInstr) (Value, diag.Diag) {
	return e.evalValueInstrs(instrs, false)
}

func (e *Evaluator) evalValueInstrs(instrs []RawInstr, integer bool) (Value, diag.Diag) {
	stack, d := e.evalInstrs(instrs, integer)
	if d.Code != "" {
		return Value{}, d
	}
	if len(stack) == 0 {
		return Value{}, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"表达式窗口为空")
	}
	top := stack[len(stack)-1]
	if top.HasRef {
		return Value{}, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"表达式以变量引用 %s 结尾, 此处需要值", top.Ref.Display())
	}
	return top.Val, diag.Diag{}
}

func (e *Evaluator) evalInstrs(instrs []RawInstr, integer bool) ([]Slot, diag.Diag) {
	// 从定长数组起手：不扩容就零分配、零拷贝。
	stack := e.stackArr[:0]
	for i, ins := range instrs {
		if d := e.step(ins, &stack, i+1 == len(instrs), integer); d != nil {
			return nil, *d
		}
	}
	return stack, diag.Diag{}
}

// EvalLValue 解析左值（LET 第 1 窗口 / LET 型参数槽）。
func (e *Evaluator) EvalLValue(window []byte) (LValue, diag.Diag) {
	instrs, d := decodeWindow(window, false)
	if d.Code != "" {
		return LValue{}, d
	}
	return e.EvalLValueInstrs(instrs)
}

// LValue 是左值：变量 + 下标表（空 = 标量）。
type LValue struct {
	Var     VarRef
	Indices []int64
}

// EvalLValueInstrs 是已解码窗口的左值解析。
func (e *Evaluator) EvalLValueInstrs(instrs []RawInstr) (LValue, diag.Diag) {
	if len(instrs) == 0 {
		return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"左值窗口为空")
	}
	// 单条变量指令 = 标量左值。
	if len(instrs) == 1 {
		if r, ok := varOf(instrs[0]); ok {
			return LValue{Var: r}, diag.Diag{}
		}
	}
	// 末条 0x29 是左值标记：剥掉它，其余照常执行。
	body := instrs
	if instrs[len(instrs)-1].Op == 0x29 {
		body = instrs[:len(instrs)-1]
	}
	// 与 evalInstrs 同一理由：从定长后备数组起手，不扩容就零分配。
	//
	// 左值窗口的形状是"变量引用 + 若干下标"，语料里最长 4 段；32 槽足够。
	stack := e.stackArr[:0]
	for _, ins := range body {
		if ins.Op == 0x56 || ins.Op == 0x76 {
			r, ok := varOf(ins)
			if !ok {
				return LValue{}, malformed(&ins, "变量引用载荷不是 3 字节")
			}
			stack = append(stack, RefSlot(r))
			continue
		}
		if d := e.step(ins, &stack, false, false); d != nil {
			return LValue{}, *d
		}
	}
	at := -1
	for i, s := range stack {
		if s.HasRef {
			at = i
			break
		}
	}
	if at < 0 {
		return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"左值窗口不含变量引用")
	}
	var indices []int64
	for _, s := range stack[at+1:] {
		if s.HasRef {
			return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
				"下标表混入变量引用 %s", s.Ref.Display())
		}
		if !s.HasVal || s.Val.Kind != ValueInt {
			return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"下标必须是整数, 得到 %s", typeNameOfSlot(s))
		}
		indices = append(indices, s.Val.Int)
	}
	return LValue{Var: stack[at].Ref, Indices: indices}, diag.Diag{}
}

func typeNameOfSlot(s Slot) string {
	if !s.HasVal {
		return "?"
	}
	return s.Val.TypeName()
}

// step 执行一条表达式指令。
//
// 返回 *diag.Diag 而不是 diag.Diag 是**热路径**的决定性优化：Diag 是
// 176 字节（Code/Detail 两个字符串 + Loc 里 5 个字符串 + Causes 切片），
// 按值返回会在**每条指令**的成功路径上也做一次整块栈拷贝。pprof 里
// `runtime.duffcopy` 曾占 24.7%、`duffzero` 12.1%，两者合计超过三分之一的
// CPU 时间全花在"返回一个空错误"上。改成指针后成功路径只返回一个 nil。
//
// 失败路径才分配：错误是罕见事件，一次堆分配无所谓。
func (e *Evaluator) step(ins RawInstr, stack *[]Slot, isLast, integer bool) *diag.Diag {
	s := stack
	switch ins.Op {
	case 0x42:
		if len(ins.Payload) != 1 {
			return diagPtr(malformed(&ins, "i8 载荷长度不符"))
		}
		*s = append(*s, ValSlot(IntValue(int64(int8(ins.Payload[0])))))
	case 0x57:
		if len(ins.Payload) != 2 {
			return diagPtr(malformed(&ins, "i16 载荷长度不符"))
		}
		*s = append(*s, ValSlot(IntValue(int64(int16(binary.LittleEndian.Uint16(ins.Payload))))))
	case 0x49:
		if len(ins.Payload) != 4 {
			return diagPtr(malformed(&ins, "i32 载荷长度不符"))
		}
		*s = append(*s, ValSlot(IntValue(int64(int32(binary.LittleEndian.Uint32(ins.Payload))))))
	case 0x4c:
		v, d := readI64(ins.Payload)
		if d.Code != "" {
			return diagPtr(d)
		}
		*s = append(*s, ValSlot(IntValue(v)))
	case 0x46:
		bits, d := readI64(ins.Payload)
		if d.Code != "" {
			return diagPtr(d)
		}
		value := FloatValue(math.Float64frombits(uint64(bits)))
		if integer {
			value = value.integerOperand()
		}
		*s = append(*s, ValSlot(value))
	case 0x4d:
		out, d := decodeStringLiteral(ins.Payload, e.codec, e.tunnel)
		if d.Code != "" {
			return diagPtr(d)
		}
		*s = append(*s, ValSlot(StrValue(out)))
	case 0x48, 0x56, 0x76:
		r, ok := varOf(ins)
		if !ok {
			return diagPtr(malformed(&ins, "变量引用载荷不是 3 字节"))
		}
		if ins.Op == 0x48 {
			v, d := e.access.Read(r, nil)
			if d.Code != "" {
				return diagPtr(d)
			}
			if integer {
				v = v.integerOperand()
			}
			*s = append(*s, ValSlot(v))
		} else {
			*s = append(*s, RefSlot(r))
		}
	case 0x29:
		at := -1
		for i := len(*s) - 1; i >= 0; i-- {
			if (*s)[i].HasRef {
				at = i
				break
			}
		}
		if at < 0 {
			return diagPtr(diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
				"数组取值没有变量引用"))
		}
		varr := (*s)[at].Ref
		var indices []int64
		for _, slot := range (*s)[at+1:] {
			if slot.HasRef {
				return diagPtr(diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
					"数组下标混入引用 %s", slot.Ref.Display()))
			}
			val := slot.Val
			if integer {
				val = val.integerOperand()
			}
			if !slot.HasVal || val.Kind != ValueInt {
				return diagPtr(diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
					"数组下标必须是整数, 得到 %s", typeNameOfSlot(slot)))
			}
			indices = append(indices, val.Int)
		}
		v, d := e.access.Read(varr, indices)
		if d.Code != "" {
			return diagPtr(d)
		}
		*s = (*s)[:at]
		*s = append(*s, ValSlot(v))
	case 0x2c:
		// 组分隔：空操作。
	case 0x21, 0x25, 0x26, 0x2a, 0x2b, 0x2d, 0x2f, 0x3c, 0x3d, 0x3e, 0x41, 0x4f, 0x53, 0x5a, 0x5e, 0x7c:
		// The compiler can emit a trailing binary opcode with one operand
		// when an optional argument is absent. Keep that operand as-is.
		if isLast && len(*s) < 2 {
			break
		}
		rhs, d := e.popVal(s, &ins)
		if d != nil {
			return d
		}
		lhs, d := e.popVal(s, &ins)
		if d != nil {
			return d
		}
		v, ed := evalBinaryFlavor(ins.Op, lhs, rhs, integer)
		if ed.Code != "" {
			return diagPtr(ed)
		}
		*s = append(*s, ValSlot(v))
	case 0x52:
		v, d := e.popVal(s, &ins)
		if d != nil {
			return d
		}
		if integer {
			v = v.integerOperand()
		}
		out, ed := v.Neg()
		if ed.Code != "" {
			return diagPtr(ed)
		}
		*s = append(*s, ValSlot(out))
	case 0x69:
		v, d := e.popVal(s, &ins)
		if d != nil {
			return d
		}
		out, ed := v.CastToInt()
		if ed.Code != "" {
			return diagPtr(ed)
		}
		*s = append(*s, ValSlot(out))
	case 0x73:
		v, d := e.popVal(s, &ins)
		if d != nil {
			return d
		}
		*s = append(*s, ValSlot(v.CastToStr()))
	default:
		return diagPtr(diag.WithDetail(diag.Unimplemented(diag.CodeExprUnsupported, diag.BoundaryScript),
			"表达式操作码 %#04x（窗口偏移 %d）未取证/未实现", ins.Op, ins.Offset))
	}
	return nil
}

// diagPtr 是"值 → 指针"的显式转换点，让失败路径的意图在调用处一眼可见。
func diagPtr(d diag.Diag) *diag.Diag { return &d }

// popVal 弹一个值槽；引用按旧行为取值（引擎在整数路径里会取值）。
func (e *Evaluator) popVal(s *[]Slot, ins *RawInstr) (Value, *diag.Diag) {
	if len(*s) == 0 {
		return Value{}, diagPtr(underflow(ins))
	}
	top := (*s)[len(*s)-1]
	*s = (*s)[:len(*s)-1]
	if top.HasRef {
		if v, d := e.access.Read(top.Ref, nil); d.Code != "" {
			return Value{}, diagPtr(d)
		} else {
			return v, nil
		}
	}
	if !top.HasVal {
		return IntValue(0), nil
	}
	return top.Val, nil
}

func underflow(ins *RawInstr) diag.Diag {
	return diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
		"操作数不足: op=%#04x 偏移 %d", ins.Op, ins.Offset)
}

func malformed(ins *RawInstr, what string) diag.Diag {
	return diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
		"%s（op=%#04x 偏移 %d）", what, ins.Op, ins.Offset)
}

func evalBinaryFlavor(op byte, lhs, rhs Value, integer bool) (Value, diag.Diag) {
	if integer && lhs.Kind != ValueStr && rhs.Kind != ValueStr {
		lhs, rhs = lhs.integerOperand(), rhs.integerOperand()
		// Preserve i64 precision for ordering without going through f64.
		switch op {
		case 0x3c:
			return boolValue(lhs.Int < rhs.Int), diag.Diag{}
		case 0x3e:
			return boolValue(lhs.Int > rhs.Int), diag.Diag{}
		case 0x53:
			return boolValue(lhs.Int <= rhs.Int), diag.Diag{}
		case 0x5a:
			return boolValue(lhs.Int >= rhs.Int), diag.Diag{}
		}
	}
	return evalBinary(op, lhs, rhs)
}

func evalBinary(op byte, lhs, rhs Value) (Value, diag.Diag) {
	switch op {
	case 0x21:
		v, d := lhs.Ne(rhs)
		return boolValue(v), d
	case 0x25:
		return lhs.Rem(rhs)
	case 0x26:
		return lhs.LogAnd(rhs)
	case 0x2a:
		return lhs.Mul(rhs)
	case 0x2b:
		return lhs.Add(rhs)
	case 0x2d:
		return lhs.Sub(rhs)
	case 0x2f:
		return lhs.Div(rhs)
	case 0x3c:
		v, d := lhs.Lt(rhs)
		return boolValue(v), d
	case 0x3d:
		v, d := lhs.Eq(rhs)
		return boolValue(v), d
	case 0x3e:
		v, d := lhs.Gt(rhs)
		return boolValue(v), d
	case 0x41:
		return lhs.BitAnd(rhs)
	case 0x4f:
		return lhs.BitOr(rhs)
	case 0x53:
		v, d := lhs.Le(rhs)
		return boolValue(v), d
	case 0x5a:
		v, d := lhs.Ge(rhs)
		return boolValue(v), d
	case 0x5e:
		return lhs.BitXor(rhs)
	case 0x7c:
		return lhs.LogOr(rhs)
	default:
		return Value{}, diag.WithDetail(diag.Fatal(diag.CodeInternal, diag.BoundaryScript),
			"binary() 收到未限定 opcode %#04x", op)
	}
}

func boolValue(v bool) Value {
	if v {
		return IntValue(1)
	}
	return IntValue(0)
}

// Decode 切分表达式记录流。
func Decode(window []byte) ([]RawInstr, diag.Diag) { return decodeWindow(window, true) }

func decodeWindow(window []byte, copyOperands bool) ([]RawInstr, diag.Diag) {
	var out []RawInstr
	p := 0
	for p < len(window) {
		next, ins, d := splitRecord(window, p)
		if d.Code != "" {
			return nil, d
		}
		if copyOperands {
			ins.Payload = append([]byte(nil), ins.Payload...)
		}
		out = append(out, ins)
		p = next
	}
	return out, diag.Diag{}
}

// splitRecord 切一条 `[op][len:u16][payload]` 记录。
//
// 0x4d 字符串字面量的 len 只用于走查前进，内容由终止符界定；部分 GBK 汉化
// ybn 重写文本后保留了旧 CP932 串的 len（新串更短但终止符仍在窗口内），
// 官方按指针扫到终止符就停，故这里同样放宽。其余操作码仍按越界报错。
func splitRecord(window []byte, p int) (int, RawInstr, diag.Diag) {
	var ins RawInstr
	if p == len(window) {
		return p, ins, diag.Diag{}
	}
	if len(window)-p < 3 {
		return 0, ins, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"记录头截断: 窗口偏移 %d, 剩 %d 字节", p, len(window)-p)
	}
	op := window[p]
	start := p + 3
	length := int(binary.LittleEndian.Uint16(window[p+1 : start]))
	if length > len(window)-start {
		body := window[start:]
		if op == 0x4d && len(body) >= 2 {
			// Some repackers keep an older, longer length. Only slice the
			// bytes we own here; the codec-aware evaluator decides closure.
			for _, b := range body[1:] {
				if b == body[0] {
					return len(window), RawInstr{Offset: p, Op: op, Payload: window[start:len(window):len(window)]}, diag.Diag{}
				}
			}
		}
		return 0, ins, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"操作数越界: op=%#04x 偏移 %d 声明 %d 字节, 窗口共 %d", op, p, length, len(window))
	}
	end := start + length
	return end, RawInstr{Offset: p, Op: op, Payload: window[start:end:end]}, diag.Diag{}
}

// windowLiteralUnclosed finds stale record lengths even when Decode could split
// the window. A successful split does not imply the literal contains its quote.
func windowLiteralUnclosed(window []byte, codec format.Codec, tunnel *format.TunnelTable) bool {
	for at := 0; at < len(window); {
		if len(window)-at < 3 {
			return true
		}
		start := at + 3
		length := int(binary.LittleEndian.Uint16(window[at+1 : start]))
		if length > len(window)-start {
			return true
		}
		end := start + length
		if window[at] == 0x4d {
			if close, _ := scanStringLiteralWithTunnel(window[start:end], codec, tunnel, nil); close <= 0 {
				return true
			}
		}
		at = end
	}
	return false
}

// decodeRecordDelimitedWindow recovers 5xx text rewritten with stale length
// fields. Only a literal may extend past strictLen; headers and other operands
// must be entirely inside the original window. The caller bounds data at the
// next window, and each repaired literal is still limited to a u16 length.
func decodeRecordDelimitedWindow(data []byte, strictLen int, codec format.Codec, tunnel *format.TunnelTable) ([]RawInstr, int, bool) {
	var instrs []RawInstr
	consumed := strictLen
	for at := 0; at < strictLen; {
		if strictLen-at < 3 {
			return nil, 0, false
		}
		start := at + 3
		length := int(binary.LittleEndian.Uint16(data[at+1 : start]))
		fits := length <= strictLen-start
		op := data[at]
		if op == 0x4d {
			closed := false
			if fits {
				close, _ := scanStringLiteralWithTunnel(data[start:start+length], codec, tunnel, nil)
				closed = close > 0
			}
			if !closed {
				if start == strictLen { // The opening delimiter must be in the window.
					return nil, 0, false
				}
				available := min(len(data)-start, 0xffff)
				close, _ := scanStringLiteralWithTunnel(data[start:start+available], codec, tunnel, nil)
				if close <= 0 {
					return nil, 0, false
				}
				length = close
			}
		} else if !fits {
			return nil, 0, false
		}
		end := start + length
		instrs = append(instrs, RawInstr{Offset: at, Op: op, Payload: data[start:end:end]})
		consumed = max(consumed, end)
		at = end
	}
	return instrs, consumed, true
}

// literalRewriteInput projects the evaluated record boundaries back into a
// bytecode stream. This is needed only by a translation on a repaired window.
func literalRewriteInput(payload []byte, instrs []RawInstr) []byte {
	for _, ins := range instrs {
		if int(format.U16At(payload, ins.Offset+1)) == len(ins.Payload) {
			continue
		}
		result := make([]byte, 0, len(payload))
		for _, record := range instrs {
			n := len(record.Payload)
			result = append(result, record.Op, byte(n), byte(n>>8))
			result = append(result, record.Payload...)
		}
		return result
	}
	return payload
}

// instrCanEvaluate rejects only static failures. Domain events may skip such
// windows; actual command handlers still report their evaluation errors.
func instrCanEvaluate(ins RawInstr, codec format.Codec, tunnel *format.TunnelTable) bool {
	switch ins.Op {
	case 0x42:
		return len(ins.Payload) == 1
	case 0x57:
		return len(ins.Payload) == 2
	case 0x49:
		return len(ins.Payload) == 4
	case 0x4c, 0x46:
		return len(ins.Payload) == 8
	case 0x4d:
		close, _ := scanStringLiteralWithTunnel(ins.Payload, codec, tunnel, nil)
		return close > 0
	case 0x48, 0x56, 0x76:
		return len(ins.Payload) == 3
	case 0x29, 0x2c, 0x21, 0x25, 0x26, 0x2a, 0x2b, 0x2d, 0x2f, 0x3c,
		0x3d, 0x3e, 0x41, 0x4f, 0x52, 0x53, 0x5a, 0x5e, 0x69, 0x73, 0x7c:
		return true
	default:
		return false
	}
}

// varOf 解析单条变量引用指令（0x48/0x56/0x76）。
func varOf(ins RawInstr) (VarRef, bool) {
	if len(ins.Payload) != 3 {
		return VarRef{}, false
	}
	space := SpaceAt.FromPrefix(ins.Payload[0])
	return VarRef{Space: space, ID: binary.LittleEndian.Uint16(ins.Payload[1:3])}, true
}

// DecodeStringLiteral 按默认 CP932 解码字符串字面量。
func DecodeStringLiteral(payload []byte) ([]byte, diag.Diag) {
	return DecodeStringLiteralWith(payload, format.CodecCp932)
}

// DecodeStringLiteralWith 按脚本编码解开 0x4d 字面量；结果仍是原编码字节，
// 变量和资源名查找需要保留原始字节，而不是转换成 UTF-8。
func DecodeStringLiteralWith(payload []byte, codec format.Codec) ([]byte, diag.Diag) {
	return decodeStringLiteral(payload, codec, nil)
}

func decodeStringLiteral(payload []byte, codec format.Codec, tunnel *format.TunnelTable) ([]byte, diag.Diag) {
	if len(payload) < 2 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"字符串字面量缺少界定符")
	}
	end, out := scanStringLiteralWithTunnel(payload, codec, tunnel, make([]byte, 0, len(payload)-2))
	if end > 0 {
		return out, diag.Diag{}
	}
	if end == -1 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
			"字符串字面量以反斜杠结尾")
	}
	return nil, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript),
		"字符串字面量未闭合")
}

// scanStringLiteral 同时用于求值和定位 5xx 的记录边界。out 为 nil 时只扫描；
// end 包含闭合符，0 表示未闭合，-1 表示读到没有后继字节的转义前缀。
func scanStringLiteral(payload []byte, codec format.Codec, out []byte) (int, []byte) {
	return scanStringLiteralWithTunnel(payload, codec, nil, out)
}

func scanStringLiteralWithTunnel(payload []byte, codec format.Codec, tunnel *format.TunnelTable, out []byte) (end int, decoded []byte) {
	if len(payload) < 2 {
		return 0, out
	}
	term := payload[0]
	for i := 1; i < len(payload); {
		b := payload[i]
		if b == term {
			return i + 1, out
		}
		if b == '\\' {
			if i+1 == len(payload) {
				return -1, out
			}
			next := payload[i+1]
			// 原生字节码可以在闭合符前直接写反斜杠；翻译器生成的段内
			// 转义引号后面另有闭合符。只在记录的最后一位让闭合符优先。
			switch {
			case next == term:
				if i+2 == len(payload) {
					return i + 2, appendLiteralByte(out, b)
				}
			case next == 'n':
				next = '\n'
			case next == 't':
				next = '\t'
			}
			out = appendLiteralByte(out, next)
			i += 2
			continue
		}
		width := 1
		if codec.IsLead(b) && i+1 < len(payload) {
			next := payload[i+1]
			// Only assigned CP932 tunnel pairs can override the strict trail
			// check: a carrier may contain an otherwise structural ASCII byte.
			if codec == format.CodecCp932 && tunnel != nil {
				if _, ok := tunnel.CharFor([2]byte{b, next}); ok {
					width = 2
				}
			}
			if width == 1 && codec.IsTrail(next) {
				width = codec.CharLenAt(payload, i)
			}
		}
		if out != nil {
			out = append(out, payload[i:i+width]...)
		}
		i += width
	}
	return 0, out
}

func appendLiteralByte(out []byte, b byte) []byte {
	if out != nil {
		return append(out, b)
	}
	return nil
}
