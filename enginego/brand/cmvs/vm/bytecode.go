package vm

import (
	"encoding/binary"
	"fmt"
)

// DecodeError 对齐 Rust bytecode::DecodeError。
// 无 opcode 时 HasOpcode=false，Error() 不打印 opcode 段。
type DecodeError struct {
	Pc        int
	Opcode    int
	HasOpcode bool
	Reason    string
}

func (e *DecodeError) Error() string {
	if e.HasOpcode {
		return fmt.Sprintf("code+0x%x opcode=0x%04x: %s", e.Pc, e.Opcode, e.Reason)
	}
	return fmt.Sprintf("code+0x%x: %s", e.Pc, e.Reason)
}

func decodeErr(pc int, opcode int, has bool, reason string) *DecodeError {
	return &DecodeError{Pc: pc, Opcode: opcode, HasOpcode: has, Reason: reason}
}

// TermKind：统一结构体四种形态，对齐 Rust Term 枚举四变体。
type TermKind int

const (
	TermScalar TermKind = iota
	TermNested
	TermIndexed
	TermOperator
)

type Term struct {
	Kind    TermKind
	Pc      int
	Tag     uint16 // Scalar/Nested/Indexed 的 tag；Operator 时与 Opcode 相同
	Raw     uint32 // Scalar
	Opcode  uint16 // Operator
	Base    uint32 // Indexed
	Stride  uint16 // Indexed
	Expr    *Expression
	Indices []*Expression
}

type Expression struct {
	Pc    int
	Kind  uint16 // 0x0200 整数 / 0x0201 字符串 / 0x0202 浮点
	End   int
	Terms []Term
}

type InstructionKindType int

const (
	InstrExpression InstructionKindType = iota
	InstrJump
	InstrConditionalJump
	InstrCompareJump
	InstrLongJump
	InstrLabel
	InstrStackAdjust
	InstrStackImmediate
	InstrScriptReturn
	InstrSimple
	InstrSystem
)

// InstructionKind 用 struct+枚举（按任务指定选型）。
// Raw 供 StackImmediate 用（同时 Value 也填 Raw）；Command 供 System 用（已剥 0x2000）。
type InstructionKind struct {
	Kind     InstructionKindType
	Target   uint32
	Value    uint32
	Reserved uint32
	Raw      uint32
	Index    uint16
	Bytes    uint16
	Command  uint16
	Expr     *Expression
}

type Instruction struct {
	Pc     int
	End    int
	Opcode uint16
	Kind   InstructionKind
}

type codeReader struct {
	code []byte
	pos  int
}

func (r *codeReader) word() (uint16, error) {
	if r.pos < 0 || r.pos+2 > len(r.code) {
		return 0, decodeErr(r.pos, 0, false, "truncated 16-bit operand")
	}
	v := binary.LittleEndian.Uint16(r.code[r.pos:])
	r.pos += 2
	return v, nil
}

func (r *codeReader) dword() (uint32, error) {
	if r.pos < 0 || r.pos+4 > len(r.code) {
		return 0, decodeErr(r.pos, 0, false, "truncated 32-bit operand")
	}
	v := binary.LittleEndian.Uint32(r.code[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *codeReader) expression(depth int) (*Expression, error) {
	pc := r.pos
	if depth >= 64 {
		return nil, decodeErr(pc, 0, false, "expression nesting limit")
	}
	kind, err := r.word()
	if err != nil {
		return nil, err
	}
	if kind < 0x200 || kind > 0x202 {
		return nil, decodeErr(pc, int(kind), true, "expected expression prefix")
	}
	var terms []Term
	for {
		at := r.pos
		tag, err := r.word()
		if err != nil {
			return nil, err
		}
		if tag == 0x20f {
			if len(terms) == 0 && !(kind == 0x200 && depth == 0) {
				return nil, decodeErr(at, int(tag), true, "empty expression")
			}
			return &Expression{Pc: pc, Kind: kind, End: r.pos, Terms: terms}, nil
		}
		if len(terms) >= 128 {
			return nil, decodeErr(at, int(tag), true, "expression term limit")
		}
		var term Term
		switch {
		case tag == 0x200 && kind != 0x201:
			r.pos = at
			sub, err := r.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			term = Term{Kind: TermNested, Pc: at, Tag: tag, Expr: sub}
		case (tag == 0x101 || tag == 0x102 || tag == 0x12b) && kind != 0x201:
			sub, err := r.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			if sub.Kind != 0x200 {
				return nil, decodeErr(at, int(tag), true, "index must be integer expression")
			}
			term = Term{Kind: TermNested, Pc: at, Tag: tag, Expr: sub}
		case tag == 0x121 && kind == 0x201:
			sub, err := r.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			if sub.Kind != 0x200 {
				return nil, decodeErr(at, int(tag), true, "string index must be integer")
			}
			term = Term{Kind: TermNested, Pc: at, Tag: tag, Expr: sub}
		case (tag == 0x105 || tag == 0x109 || tag == 0x110 || tag == 0x112 || tag == 0x12d || tag == 0x12f) && kind != 0x201:
			base, err := r.dword()
			if err != nil {
				return nil, err
			}
			sub, err := r.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			if sub.Kind != 0x200 {
				return nil, decodeErr(at, int(tag), true, "index must be integer expression")
			}
			term = Term{Kind: TermIndexed, Pc: at, Tag: tag, Base: base, Stride: 4, Indices: []*Expression{sub}}
		case (tag == 0x107 || tag == 0x10b || tag == 0x111 || tag == 0x113) && kind != 0x201:
			base, err := r.dword()
			if err != nil {
				return nil, err
			}
			stride, err := r.word()
			if err != nil {
				return nil, err
			}
			first, err := r.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			indices := []*Expression{first}
			if tag == 0x111 || tag == 0x113 {
				second, err := r.expression(depth + 1)
				if err != nil {
					return nil, err
				}
				indices = append(indices, second)
			}
			for _, e := range indices {
				if e.Kind != 0x200 {
					return nil, decodeErr(at, int(tag), true, "index must be integer expression")
				}
			}
			term = Term{Kind: TermIndexed, Pc: at, Tag: tag, Base: base, Stride: stride, Indices: indices}
		case tag >= 0x160 && tag <= 0x17e && (kind != 0x201 || tag <= 0x172):
			term = Term{Kind: TermOperator, Pc: at, Tag: tag, Opcode: tag}
		case (tag == 0x120 || tag == 0x122 || tag == 0x125 || tag == 0x127) && kind == 0x201:
			raw, err := r.dword()
			if err != nil {
				return nil, err
			}
			term = Term{Kind: TermScalar, Pc: at, Tag: tag, Raw: raw}
		case (tag == 0x100 || tag == 0x103 || tag == 0x104 || tag == 0x106 || tag == 0x108 || tag == 0x10a || tag == 0x10e || tag == 0x10f || tag == 0x129 || tag == 0x12a || tag == 0x12c || tag == 0x12e) && kind != 0x201:
			raw, err := r.dword()
			if err != nil {
				return nil, err
			}
			term = Term{Kind: TermScalar, Pc: at, Tag: tag, Raw: raw}
		default:
			return nil, decodeErr(at, int(tag), true, "unsupported expression token")
		}
		terms = append(terms, term)
	}
}

// DecodeAt 对齐 Rust decode_at：pc 必须是 code 内偏移（字节）。
func DecodeAt(code []byte, pc int) (Instruction, error) {
	if pc < 0 || pc >= len(code) {
		return Instruction{}, decodeErr(pc, 0, false, "PC outside code")
	}
	r := &codeReader{code: code, pos: pc}
	opcode, err := r.word()
	if err != nil {
		return Instruction{}, err
	}
	var kind InstructionKind
	switch {
	case opcode >= 0x200 && opcode <= 0x202:
		r.pos = pc
		expr, err := r.expression(0)
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrExpression, Expr: expr}
	case opcode == 0x400:
		v, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrJump, Target: v}
	case opcode == 0x401 || opcode == 0x402:
		v, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrConditionalJump, Target: v}
	case opcode == 0x403:
		v, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		t, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrCompareJump, Value: v, Target: t}
	case opcode == 0x407:
		res, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		t, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrLongJump, Reserved: res, Target: t}
	case opcode == 0x405 || opcode == 0x410:
		idx, err := r.word()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrLabel, Index: idx}
	case opcode >= 0x411 && opcode <= 0x413:
		b, err := r.word()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrStackAdjust, Bytes: b}
	case opcode == 0x414:
		res, err := r.word()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrScriptReturn, Reserved: uint32(res), Index: res}
	case opcode == 0x416 || opcode == 0x430:
		kind = InstructionKind{Kind: InstrSimple}
	case opcode == 0x440 || opcode == 0x442:
		b, err := r.word()
		if err != nil {
			return Instruction{}, err
		}
		raw, err := r.dword()
		if err != nil {
			return Instruction{}, err
		}
		kind = InstructionKind{Kind: InstrStackImmediate, Bytes: b, Raw: raw, Value: raw}
	case opcode >= 0x2000 && opcode <= 0x27ff:
		kind = InstructionKind{Kind: InstrSystem, Command: opcode & 0x7ff}
	default:
		return Instruction{}, decodeErr(pc, int(opcode), true, "unsupported instruction")
	}
	return Instruction{Pc: pc, End: r.pos, Opcode: opcode, Kind: kind}, nil
}

// DecodeLayout 线性解码全段并校验 entry/label/分支目标是指令边界（对齐 Rust decode_layout）。
func DecodeLayout(code []byte, entry uint32, labels []uint32) ([]Instruction, error) {
	var instructions []Instruction
	pc := 0
	for pc < len(code) {
		ins, err := DecodeAt(code, pc)
		if err != nil {
			return nil, err
		}
		pc = ins.End
		instructions = append(instructions, ins)
	}
	starts := make(map[int]bool, len(instructions))
	for _, i := range instructions {
		starts[i.Pc] = true
	}
	check := func(source int, op int, has bool, target uint32) error {
		if starts[int(target)] {
			return nil
		}
		_ = source
		_ = op
		_ = has
		return decodeErr(source, op, has, "target is not an instruction boundary")
	}
	if err := check(int(entry), 0, false, entry); err != nil {
		return nil, err
	}
	for _, lb := range labels {
		if err := check(int(lb), 0, false, lb); err != nil {
			return nil, err
		}
	}
	for _, ins := range instructions {
		switch ins.Kind.Kind {
		case InstrJump, InstrConditionalJump, InstrCompareJump, InstrLongJump:
			if err := check(ins.Pc, int(ins.Opcode), true, ins.Kind.Target); err != nil {
				return nil, err
			}
		case InstrLabel:
			if int(ins.Kind.Index) >= len(labels) {
				return nil, decodeErr(ins.Pc, int(ins.Opcode), true, "label index outside table")
			}
		}
	}
	return instructions, nil
}

// EvalConstant 只求常量整数表达式（对齐 Rust eval_constant）：引用/可变操作符一律报错。
func EvalConstant(e *Expression) (int32, error) {
	if e.Kind != 0x200 {
		return 0, decodeErr(e.Pc, int(e.Kind), true, "not an integer expression")
	}
	if len(e.Terms) == 0 {
		return 0, nil
	}
	var values []int32
	for i := range e.Terms {
		term := &e.Terms[i]
		switch term.Kind {
		case TermScalar:
			if term.Tag == 0x100 {
				values = append(values, int32(term.Raw))
				continue
			}
			return 0, decodeErr(term.Pc, int(term.Tag), true, "operand needs VM state or another value type")
		case TermNested:
			if term.Tag == 0x200 {
				v, err := EvalConstant(term.Expr)
				if err != nil {
					return 0, err
				}
				values = append(values, v)
				continue
			}
			return 0, decodeErr(term.Pc, int(term.Tag), true, "operand needs VM state or another value type")
		case TermIndexed:
			return 0, decodeErr(term.Pc, int(term.Tag), true, "operand needs VM state or another value type")
		case TermOperator:
			op := term.Opcode
			if (op >= 0x160 && op <= 0x16f) || op == 0x171 || op == 0x172 {
				if len(values) < 1 {
					return 0, decodeErr(term.Pc, int(op), true, "expression stack underflow")
				}
				right := values[len(values)-1]
				values = values[:len(values)-1]
				if len(values) < 1 {
					return 0, decodeErr(term.Pc, int(op), true, "expression stack underflow")
				}
				left := values[len(values)-1]
				values = values[:len(values)-1]
				res, err := BinaryValue(term.Pc, op, left, right)
				if err != nil {
					return 0, err
				}
				values = append(values, res)
				continue
			}
			return 0, decodeErr(term.Pc, int(op), true, "operator needs mutable VM state")
		}
	}
	if len(values) != 1 {
		return 0, decodeErr(e.Pc, int(e.Kind), true, "expression does not produce exactly one value")
	}
	return values[0], nil
}
