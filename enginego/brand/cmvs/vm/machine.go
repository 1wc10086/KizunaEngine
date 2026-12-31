package vm

import (
	"bytes"

	"kizuna/enginego/brand/cmvs/format"
)

// 调用深度 63（frame 表 64 项，0 项是 base）；字符串累加/槽上限 1023（1024 含 NUL）。
const MaxCallDepth = 63
const StringCapacity = 1023

const maxCallDepth = 63
const stringCapacity = 1023

type StepKind int

const (
	StepContinue StepKind = iota
	StepYield
	StepSystem
	StepDone
)

// Machine：单脚本 VM（表达式/跳转/栈/System 挂起）。系统命令分派不在此，由上层做。
//
// PC 选型：导出字段 PC uint32（code 段字节偏移）。栈上限 65536。
// 跳转三法最终名：JumpTo / CallTo / ReturnFrom（Jump/Call/Return 为同义别名）。
type Machine struct {
	State  *State
	Stack  *ParameterStack
	PC     uint32
	Data   []byte // 脚本 Data 的可变副本（表达式写直接落这里）
	Labels []uint32

	// ResolveString 的外置来源：StringBank 非 nil 时 StringBank 类按其字节偏移取 C 串；
	// Frame 类按下标取 FrameStrings[offset]。二者都为 nil 时 StringBank 回退到 State 字符串槽（Rust 语义）。
	StringBank   []byte
	FrameStrings [][]byte

	CommandMap  *CommandMap // 非 nil 时 System 命令号按 CVNS 表翻译（挂起时即翻译后号）
	RepeatCount uint32

	script       *format.Script
	instructions []Instruction
	pcIndex      map[uint32]int
	frames       []int
	decodeErr    error
	codeLen      int

	pendingHas    bool
	pendingPC     uint32
	pendingCmd    uint16
	pendingSource uint16 // 未翻译的源命令号
	pendingHint   int

	stringScratch []byte

	// textEncoding 对齐 Rust Machine::text_encoding（host/text_encoding.rs）。
	// 默认 ShiftJis；字符串工具命令（text.go）按它判断双字节宽度。
	textEncoding TextEncoding
}

func NewMachine(s *format.Script) *Machine {
	return NewMachineWithEncoding(s, ShiftJis)
}

// NewMachineWithEncoding 对齐 Rust Machine::new_with_encoding：入口取 header，
// 文本编码由调用方指定（资源名/键仍保持资源自己的编码）。
func NewMachineWithEncoding(s *format.Script, encoding TextEncoding) *Machine {
	if s == nil {
		return NewMachineAtWithEncoding(nil, 0, encoding)
	}
	return NewMachineAtWithEncoding(s, s.Header.EntryPC, encoding)
}

// NewMachineAt 对齐 Rust Machine::at：从 code 段任意字节偏移开始，
// 不恢复该入口原本应有的状态。
func NewMachineAt(s *format.Script, entry uint32) *Machine {
	return NewMachineAtWithEncoding(s, entry, ShiftJis)
}

// NewMachineAtWithEncoding 是构造的公共实现。解码失败时不返回错误而是记在
// decodeErr 里（Go 侧约定：NewMachine 只返回 *Machine，Step 时再报）。
func NewMachineAtWithEncoding(s *format.Script, entry uint32, encoding TextEncoding) *Machine {
	m := &Machine{
		State:        NewState(),
		Stack:        NewParameterStack(65536),
		pcIndex:      make(map[uint32]int),
		textEncoding: encoding,
	}
	if s == nil {
		m.decodeErr = decodeErr(0, 0, false, "nil script")
		return m
	}
	m.script = s
	m.Labels = append([]uint32(nil), s.Labels...)
	m.Data = append([]byte(nil), s.Data...)
	m.PC = entry
	m.codeLen = len(s.Code)
	ins, err := DecodeLayout(s.Code, entry, s.Labels)
	if err != nil {
		m.decodeErr = err
		return m
	}
	m.instructions = ins
	for i, in := range ins {
		m.pcIndex[uint32(in.Pc)] = i
	}
	return m
}

// TextEncoding 返回本机文本编码（Rust text_encoding()）。
func (m *Machine) TextEncoding() TextEncoding { return m.textEncoding }

// SetTextEncoding 换文本编码（Rust 只在构造时设定，这里保留运行时入口）。
func (m *Machine) SetTextEncoding(encoding TextEncoding) { m.textEncoding = encoding }

// Script 返回构造用的脚本（Text 等只读段取它）。
func (m *Machine) Script() *format.Script { return m.script }

// ScriptData 返回当前可变 Data 段。
func (m *Machine) ScriptData() []byte { return m.Data }

func (m *Machine) instructionIndex(pc uint32) (int, bool) {
	idx, ok := m.pcIndex[pc]
	return idx, ok
}

func (m *Machine) IsBoundary(pc uint32) bool {
	_, ok := m.pcIndex[pc]
	return ok
}

func (m *Machine) PendingSystem() (uint32, uint16, bool) {
	if !m.pendingHas {
		return 0, 0, false
	}
	return m.pendingPC, m.pendingCmd, true
}

// PendingSourceCmd 未翻译源命令号（无挂起时 ok=false）。
func (m *Machine) PendingSourceCmd() (uint16, bool) {
	if !m.pendingHas {
		return 0, false
	}
	return m.pendingSource, true
}

func (m *Machine) FrameDepth() int { return len(m.frames) }

func (m *Machine) frameBase() int {
	if len(m.frames) == 0 {
		return 0
	}
	return m.frames[len(m.frames)-1]
}

// Argument 读参数栈第 distance 字节处词：distance=4 是栈顶最近参数（Rust Call::argument）。
// 与 Rust 相同：distance 必须是 4..=256 的 4 的倍数，否则报参数距离错误。
func (m *Machine) Argument(distance int) (uint32, error) {
	if distance == 0 || distance%4 != 0 || distance > 256 {
		var opcode uint16
		if m.pendingHas {
			opcode = 0x2000 + m.pendingSource
		}
		return 0, evalErr(int(m.PC), opcode, "invalid named argument distance")
	}
	return m.Stack.PeekU32(distance)
}

func cStringAt(seg []byte, offset uint32, pc int, tag uint16) ([]byte, error) {
	if int64(offset) > int64(len(seg)) {
		return nil, evalErr(pc, tag, "string reference out of bounds")
	}
	tail := seg[offset:]
	end := bytes.IndexByte(tail, 0)
	if end < 0 {
		return nil, evalErr(pc, tag, "unterminated string reference")
	}
	return tail[:end], nil
}

// ResolveString 按 StringRef 四来源解析（Text/ScriptData/StringBank/Frame）。
// StringBank：m.StringBank 非 nil 按字节偏移取 C 串；否则 Rust 语义走 State 槽（越界下标钳 0）。
// Frame：m.FrameStrings[offset]；没有则报错（Rust 原版即未实现）。
func (m *Machine) ResolveString(raw uint32) ([]byte, error) {
	ref := DecodeStringRef(raw)
	pc := int(m.PC)
	switch ref.Kind {
	case StringRefText:
		if m.script == nil {
			return nil, evalErr(pc, 0x201, "string reference out of bounds")
		}
		b, err := cStringAt(m.script.Text, ref.Offset, pc, 0x201)
		if err != nil {
			return nil, err
		}
		return append([]byte(nil), b...), nil
	case StringRefScriptData:
		b, err := cStringAt(m.Data, ref.Offset, pc, 0x201)
		if err != nil {
			return nil, err
		}
		return append([]byte(nil), b...), nil
	case StringRefStringBank:
		if m.StringBank != nil {
			b, err := cStringAt(m.StringBank, ref.Offset, pc, 0x201)
			if err != nil {
				return nil, err
			}
			return append([]byte(nil), b...), nil
		}
		idx := ref.Offset
		if idx >= m.State.StringSlots() {
			idx = 0
		}
		b, ok := m.State.String(idx)
		if !ok {
			return nil, evalErr(pc, 0x201, "read of unknown string slot")
		}
		return b, nil
	case StringRefFrame:
		if m.FrameStrings != nil && int64(ref.Offset) < int64(len(m.FrameStrings)) && m.FrameStrings[ref.Offset] != nil {
			return append([]byte(nil), m.FrameStrings[ref.Offset]...), nil
		}
		return nil, evalErr(pc, 0x201, "frame string resolution not implemented")
	}
	return nil, evalErr(pc, 0x201, "unsupported string reference")
}

// ---- 外置转移三法（供 dispatch 实现脚本跳转/调用/返回） ----

func (m *Machine) clearPending() {
	m.pendingHas = false
	m.pendingCmd = 0
	m.pendingSource = 0
}

// JumpTo：无栈变化地跳到指令边界，清除挂起。
func (m *Machine) JumpTo(target uint32) error {
	if !m.IsBoundary(target) {
		return evalErr(int(m.PC), 0, "jump target is not an instruction boundary")
	}
	m.PC = target
	m.clearPending()
	return nil
}

func (m *Machine) Jump(target uint32) error { return m.JumpTo(target) }

// CallTo：按 0x410 语义压入返回地址并记录新 frame base。
// 有挂起系统命令时返回地址取 PC+2（系统指令之后），否则取当前 PC。
func (m *Machine) CallTo(target uint32) error {
	if !m.IsBoundary(target) {
		return evalErr(int(m.PC), 0, "call target is not an instruction boundary")
	}
	if len(m.frames) >= maxCallDepth {
		return evalErr(int(m.PC), 0, "call frame table holds 63 nested calls")
	}
	ret := m.PC
	if m.pendingHas {
		ret = m.PC + 2
	}
	if err := m.Stack.PushU32(ret); err != nil {
		return evalErr(int(m.PC), 0, err.Error())
	}
	m.frames = append(m.frames, m.Stack.LenBytes())
	m.PC = target
	m.clearPending()
	return nil
}

func (m *Machine) Call(target uint32) error { return m.CallTo(target) }

// ReturnFrom：按 0x411（丢 0 参数字节）语义返回。
func (m *Machine) ReturnFrom() error {
	return m.returnWithDiscard(0)
}

func (m *Machine) Return() error { return m.ReturnFrom() }

func (m *Machine) returnWithDiscard(discardArgs int) error {
	if len(m.frames) == 0 {
		return evalErr(int(m.PC), 0, "return without a caller")
	}
	v, err := m.Stack.PeekU32(4)
	if err != nil {
		return evalErr(int(m.PC), 0, err.Error())
	}
	if !m.IsBoundary(v) {
		return evalErr(int(m.PC), 0, "invalid return address")
	}
	if err := m.Stack.Discard(4 + discardArgs); err != nil {
		return evalErr(int(m.PC), 0, err.Error())
	}
	m.frames = m.frames[:len(m.frames)-1]
	m.PC = v
	m.clearPending()
	return nil
}

// ---- 表达式上下文 ----

type stringEntry struct {
	tag   uint16
	value uint32
	pc    int
}

type evalCtx struct {
	m       *Machine
	j       *journal
	env     *evalEnv
	entries []stringEntry
}

func (m *Machine) newEnv() *evalEnv {
	return &evalEnv{
		labels:    m.Labels,
		stack:     m.Stack,
		hasFrame:  true,
		frameBase: m.frameBase(),
		data:      m.Data,
	}
}

func (c *evalCtx) frameWord(distance uint32, pc int, tag uint16) (uint32, error) {
	off, ok := frameOffset(c.m.frameBase(), distance, true)
	if !ok {
		return 0, evalErr(pc, tag, "frame operand below stack base")
	}
	v, err := c.m.Stack.ReadU32At(off)
	if err != nil {
		return 0, evalErr(pc, tag, err.Error())
	}
	return v, nil
}

func appendChecked(buffer *[]byte, b []byte, pc int, tag uint16) error {
	if len(*buffer)+len(b) > stringCapacity {
		return evalErr(pc, tag, "string accumulator exceeds 1023 bytes")
	}
	*buffer = append(*buffer, b...)
	return nil
}

func appendSlot(state *State, buffer *[]byte, index uint32, pc int, tag uint16) error {
	if index >= state.StringSlots() {
		return nil // 槽号越过 bank 大小：累加器不变（Rust append_slot）
	}
	b, ok := state.String(index)
	if !ok {
		return evalErr(pc, tag, "read of unknown string slot")
	}
	return appendChecked(buffer, b, pc, tag)
}

func (c *evalCtx) appendOperand(buffer *[]byte, e stringEntry) error {
	scriptText := []byte(nil)
	if c.m.script != nil {
		scriptText = c.m.script.Text
	}
	switch e.tag {
	case 0:
		return nil // 前操作符留下的占位：原版读出空串
	case 0x120:
		b, err := cStringAt(scriptText, e.value, e.pc, e.tag)
		if err != nil {
			return err
		}
		return appendChecked(buffer, b, e.pc, e.tag)
	case 0x125:
		b, err := cStringAt(c.m.Data, e.value, e.pc, e.tag)
		if err != nil {
			return err
		}
		return appendChecked(buffer, b, e.pc, e.tag)
	case 0x121:
		return appendSlot(c.m.State, buffer, e.value&0x3fff_ffff, e.pc, e.tag)
	case 0x122:
		raw, err := c.frameWord(e.value, e.pc, e.tag)
		if err != nil {
			return err
		}
		ref := DecodeStringRef(raw)
		switch ref.Kind {
		case StringRefText:
			b, err := cStringAt(scriptText, ref.Offset, e.pc, e.tag)
			if err != nil {
				return err
			}
			return appendChecked(buffer, b, e.pc, e.tag)
		case StringRefScriptData:
			b, err := cStringAt(c.m.Data, ref.Offset, e.pc, e.tag)
			if err != nil {
				return err
			}
			return appendChecked(buffer, b, e.pc, e.tag)
		case StringRefStringBank:
			if c.m.StringBank != nil {
				b, err := cStringAt(c.m.StringBank, ref.Offset, e.pc, e.tag)
				if err != nil {
					return err
				}
				return appendChecked(buffer, b, e.pc, e.tag)
			}
			return appendSlot(c.m.State, buffer, ref.Offset, e.pc, e.tag)
		case StringRefFrame:
			if c.m.FrameStrings != nil && int64(ref.Offset) < int64(len(c.m.FrameStrings)) && c.m.FrameStrings[ref.Offset] != nil {
				return appendChecked(buffer, c.m.FrameStrings[ref.Offset], e.pc, e.tag)
			}
			return evalErr(e.pc, e.tag, "frame-local string not implemented")
		}
		return evalErr(e.pc, e.tag, "string operand type not implemented")
	default:
		return evalErr(e.pc, e.tag, "string operand type not implemented")
	}
}

func (c *evalCtx) expression(expr *Expression) error {
	switch expr.Kind {
	case 0x200:
		_, err := c.m.State.evaluateIntDepth(expr, 0, c.env, c.j)
		if err != nil {
			c.m.State.rollback(c.j, c.m.Stack, c.m.Data)
			return err
		}
		return nil
	case 0x201:
		return c.stringExpression(expr)
	case 0x202:
		_, err := c.m.State.evaluateFloatIn(expr, c.env, c.j)
		if err != nil {
			c.m.State.rollback(c.j, c.m.Stack, c.m.Data)
			return err
		}
		return nil
	default:
		return evalErr(expr.Pc, expr.Kind, "expression type/operation not implemented")
	}
}

// stringExpression：每次先清空累加器（State.StringBuffer），按操作符边读边拼，
// 结果寄存器只由底部条目标签决定；失败整体回滚（对齐 Rust EvalContext::string_expression）。
func (c *evalCtx) stringExpression(expr *Expression) error {
	c.entries = c.entries[:0]
	buffer := make([]byte, 0, 64)
	err := c.stringIn(expr, &buffer)
	if err != nil {
		c.m.State.rollback(c.j, c.m.Stack, c.m.Data)
		return err
	}
	return nil
}

func (c *evalCtx) stringIn(expr *Expression, buffer *[]byte) error {
	for ti := range expr.Terms {
		term := &expr.Terms[ti]
		switch term.Kind {
		case TermNested:
			if term.Tag != 0x121 {
				return evalErr(term.Pc, term.Tag, "string expression term not implemented")
			}
			// 嵌套整数子式与顶层相同走 depth 0（evaluate_in），且会更新 result/condition/int[4096]。
			env := c.m.newEnv()
			idx, err := c.m.State.evaluateIntDepth(term.Expr, 0, env, c.j)
			if err != nil {
				return err
			}
			c.entries = append(c.entries, stringEntry{tag: 0x121, value: uint32(idx) | 0x8000_0000, pc: term.Pc})
		case TermScalar:
			c.entries = append(c.entries, stringEntry{tag: term.Tag, value: term.Raw, pc: term.Pc})
		case TermOperator:
			op := term.Opcode
			if op < 0x160 || op > 0x172 {
				return evalErr(term.Pc, op, "string expression term not implemented")
			}
			if len(c.entries) == 0 {
				return evalErr(term.Pc, op, "expression stack underflow")
			}
			top := c.entries[len(c.entries)-1]
			c.entries = c.entries[:len(c.entries)-1]
			if len(c.entries) == 0 {
				return evalErr(term.Pc, op, "expression stack underflow")
			}
			second := c.entries[len(c.entries)-1]
			if op == 0x170 {
				if err := c.appendOperand(buffer, top); err != nil {
					return err
				}
				if second.tag == 0x121 && (second.value&0x3fff_ffff) < c.m.State.StringSlots() {
					if err := c.m.State.setStringJournaled(second.value&0x3fff_ffff, *buffer, c.j); err != nil {
						return evalErr(second.pc, 0x121, err.Error())
					}
				} else if second.tag == 0x121 {
					// 目标槽号越过 bank：原版不写（0x140085ea0 只拷 bank 内槽）。
				} else {
					return evalErr(second.pc, second.tag, "string assignment target not implemented")
				}
			} else {
				// 非赋值算子只读双操作数，结果拼串长度相加。
				if err := c.appendOperand(buffer, second); err != nil {
					return err
				}
				if err := c.appendOperand(buffer, top); err != nil {
					return err
				}
			}
			c.entries[len(c.entries)-1] = stringEntry{tag: 0, value: 0, pc: term.Pc}
		default:
			tag := term.Tag
			if term.Kind == TermOperator {
				tag = term.Opcode
			}
			return evalErr(term.Pc, tag, "string expression term not implemented")
		}
	}
	if len(c.entries) == 0 {
		return evalErr(expr.Pc, expr.Kind, "empty string expression")
	}
	first := c.entries[0]
	scriptText := []byte(nil)
	if c.m.script != nil {
		scriptText = c.m.script.Text
	}
	var result uint32
	var has bool
	switch first.tag {
	case 0x120:
		if _, err := cStringAt(scriptText, first.value, first.pc, first.tag); err != nil {
			return err
		}
		result, has = first.value, true
	case 0x121:
		result, has = first.value, true
	case 0x122:
		v, err := c.frameWord(first.value, first.pc, first.tag)
		if err != nil {
			return err
		}
		result, has = v, true
	case 0x125:
		result, has = first.value|0x4000_0000, true
	case 0x127:
		result, has = first.value|0xc000_0000, true
	default:
		// 占位 0 等：原版不动 result 寄存器。
	}
	if has {
		c.m.State.setResultJournaled(result, c.j)
	}
	// 累加器内容落 State.StringBuffer（即字符串表达式的载荷）。
	bufCopy := make([]byte, len(*buffer))
	copy(bufCopy, *buffer)
	c.m.State.setStringBufferJournaled(bufCopy, c.j)
	return nil
}

// ---- 单步执行 ----

// Step 执行一条指令。StepSystem 时第二返回值是已剥 0x2000 的命令号（有 CommandMap 时为翻译后号）。
// PC 落到 code 末尾（==len）返回 StepDone；PC 不在指令边界内层返回错误（对齐 Rust）。
func (m *Machine) Step() (StepKind, uint16, error) {
	if m.decodeErr != nil {
		return StepContinue, 0, m.decodeErr
	}
	if m.pendingHas {
		return StepSystem, m.pendingCmd, nil
	}
	if int64(m.PC) >= int64(m.codeLen) {
		return StepDone, 0, nil
	}
	idx, ok := m.instructionIndex(m.PC)
	if !ok {
		return StepContinue, 0, evalErr(int(m.PC), 0, "PC outside decoded instruction boundaries")
	}
	ins := m.instructions[idx]
	op := ins.Opcode
	nextPC := uint32(ins.End)
	fail := func(err error) (StepKind, uint16, error) {
		return StepContinue, 0, err
	}
	switch ins.Kind.Kind {
	case InstrExpression:
		ctx := &evalCtx{m: m, j: &journal{}, env: m.newEnv()}
		if err := ctx.expression(ins.Kind.Expr); err != nil {
			return fail(err)
		}
		m.PC = nextPC
		return StepContinue, 0, nil

	case InstrJump, InstrLongJump:
		m.PC = ins.Kind.Target
		return StepContinue, 0, nil

	case InstrConditionalJump:
		if !m.State.ConditionKnown {
			return fail(evalErr(ins.Pc, op, "condition flag is unknown"))
		}
		if (op == 0x401 && !m.State.Condition) || (op == 0x402 && m.State.Condition) {
			m.PC = ins.Kind.Target
		} else {
			m.PC = nextPC
		}
		return StepContinue, 0, nil

	case InstrCompareJump:
		if !m.State.ResultKnown {
			return fail(evalErr(ins.Pc, op, "result register is unknown"))
		}
		if m.State.Result == ins.Kind.Value {
			m.PC = ins.Kind.Target
		} else {
			m.PC = nextPC
		}
		return StepContinue, 0, nil

	case InstrLabel:
		target := m.Labels[ins.Kind.Index]
		if op == 0x410 {
			if len(m.frames) >= maxCallDepth {
				return fail(evalErr(ins.Pc, op, "call frame table holds 63 nested calls"))
			}
			if err := m.Stack.PushU32(uint32(ins.End)); err != nil {
				return fail(evalErr(ins.Pc, op, err.Error()))
			}
			m.frames = append(m.frames, m.Stack.LenBytes())
		}
		m.PC = target
		return StepContinue, 0, nil

	case InstrStackAdjust:
		if op == 0x412 {
			if err := m.Stack.Discard(int(ins.Kind.Bytes)); err != nil {
				return fail(evalErr(ins.Pc, op, err.Error()))
			}
			m.PC = nextPC
			return StepContinue, 0, nil
		}
		// 0x411 按 Bytes 丢参数返回；0x413 丢 (u16)result*4 个参数字节（都含 4 字节返回址）。
		var discardArgs int
		if op == 0x411 {
			discardArgs = int(ins.Kind.Bytes)
		} else {
			if !m.State.ResultKnown {
				return fail(evalErr(ins.Pc, op, "result register is unknown"))
			}
			discardArgs = int(uint16(m.State.Result) * 4)
		}
		// 复用 returnWithDiscard 的次序（先验边界再丢栈），但错误 pc/opcode 按本条。
		if len(m.frames) == 0 {
			return fail(evalErr(ins.Pc, op, "return without a caller"))
		}
		retv, err := m.Stack.PeekU32(4)
		if err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		if !m.IsBoundary(retv) {
			return fail(evalErr(ins.Pc, op, "invalid return address"))
		}
		if err := m.Stack.Discard(4 + discardArgs); err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		m.frames = m.frames[:len(m.frames)-1]
		m.PC = retv
		return StepContinue, 0, nil

	case InstrSimple:
		if op == 0x430 {
			if !m.State.ResultKnown {
				return fail(evalErr(ins.Pc, op, "result register is unknown"))
			}
			if err := m.Stack.PushU32(m.State.Result); err != nil {
				return fail(evalErr(ins.Pc, op, err.Error()))
			}
			m.PC = nextPC
			return StepContinue, 0, nil
		}
		// 0x416 Simple 在 Rust machine 无分支，落 default 报未实现，照抄。
		return fail(evalErr(ins.Pc, op, "instruction execution is not implemented"))

	case InstrStackImmediate:
		if err := m.Stack.Reserve(ins.Kind.Raw, int(ins.Kind.Bytes)); err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		m.PC = nextPC
		return StepContinue, 0, nil

	case InstrScriptReturn:
		slotv, err := m.Stack.PeekU32(4)
		if err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		nextv, err := m.Stack.PeekU32(8)
		if err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		repeatv, err := m.Stack.PeekU32(12)
		if err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		// 单脚本模型：只有 slot 0 的边界可达；多脚本跨栈返回见未移植清单。
		if slotv > 0 || !m.IsBoundary(nextv) {
			return fail(evalErr(ins.Pc, op, "invalid cross-script return context"))
		}
		if err := m.Stack.Discard(12); err != nil {
			return fail(evalErr(ins.Pc, op, err.Error()))
		}
		m.RepeatCount = repeatv
		m.PC = nextv
		return StepContinue, 0, nil

	case InstrSystem:
		cmd := ins.Kind.Command
		if cmd == 0 {
			m.PC = nextPC
			m.RepeatCount = 0
			return StepYield, 0, nil
		}
		runtime := cmd
		if m.CommandMap != nil {
			runtime = m.CommandMap.Runtime(cmd)
		}
		m.pendingHas = true
		m.pendingPC = uint32(ins.Pc)
		m.pendingCmd = runtime
		m.pendingSource = cmd
		m.pendingHint = idx
		// PC 留在系统指令上，CompleteSystem 成功后才前进到 PC+2。
		return StepSystem, runtime, nil
	}
	return fail(evalErr(ins.Pc, op, "instruction execution is not implemented"))
}

// CompleteSystem 应用 cleanup 语义完成挂起的普通系统命令（对齐 Rust complete_system）。
// 返回词 bit14 未置（不前进）或命令是 0x80/0x81/0x412（需专用转移）时报错且不清除挂起。
func (m *Machine) CompleteSystem(result uint16) error {
	_, err := m.CompleteSystemStep(result)
	return err
}

func (m *Machine) CompleteSystemStep(result uint16) (StepKind, error) {
	if !m.pendingHas {
		return StepContinue, evalErr(int(m.PC), 0, "no pending system command")
	}
	pc := m.pendingPC
	cmd := m.pendingCmd
	if !ResultAdvancesPC(result) || cmd == 0x80 || cmd == 0x81 || cmd == 0x412 {
		return StepContinue, evalErr(int(pc), cmd+0x2000, "script transfer/retry needs a dedicated host implementation")
	}
	if err := m.Stack.ApplyCleanup(result); err != nil {
		return StepContinue, evalErr(int(pc), cmd+0x2000, err.Error())
	}
	m.PC = pc + 2
	m.clearPending()
	if ResultIncrementsRepeat(result) {
		m.RepeatCount++
	} else {
		m.RepeatCount = 0
	}
	if ResultYields(result) {
		return StepYield, nil
	}
	return StepContinue, nil
}

// YieldPendingSystem：挂起命令以 0xa000 式等待语义让出（重复计数+1，不动 PC/SP，命令仍挂起）。
func (m *Machine) YieldPendingSystem() (StepKind, error) {
	if !m.pendingHas {
		return StepContinue, evalErr(int(m.PC), 0, "no pending system command")
	}
	m.RepeatCount++
	return StepYield, nil
}

// StepBatch 对齐 Rust Machine::step_continue_batch：在一个循环里连续执行至多
// maxSteps 条 Continue 指令，遇到 Yield/System/Done/错误立即停止。返回已完成的
// Continue 条数（不含终止的 Yield/System 指令本身）与终止种类。
func (m *Machine) StepBatch(maxSteps uint64) (uint64, StepKind, error) {
	return m.StepBatchObserved(maxSteps, nil)
}

// StepBatchObserved 同 StepBatch，并在每条指令执行前回调当前 PC
// （对应 Rust step_continue_batch_observed 的 observe；Go 单脚本模型没有 image name）。
func (m *Machine) StepBatchObserved(maxSteps uint64, observe func(pc uint32)) (uint64, StepKind, error) {
	if m.pendingHas {
		if observe != nil {
			observe(m.PC)
		}
		return 0, StepSystem, nil
	}
	if maxSteps == 0 {
		return 0, StepContinue, nil
	}
	var executed uint64
	for executed < maxSteps {
		if observe != nil {
			observe(m.PC)
		}
		kind, _, err := m.Step()
		if err != nil {
			return executed, StepContinue, err
		}
		switch kind {
		case StepContinue:
			executed++
		case StepYield, StepSystem, StepDone:
			return executed, kind, nil
		}
	}
	return executed, StepContinue, nil
}
