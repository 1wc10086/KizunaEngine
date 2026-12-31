package vm

import (
	"fmt"

	"kizuna/enginego/brand/uk2/mes"
)

// Operand mirrors uk2's Operand enum: one decoded operand byte plus the
// payload implied by its class.
type Operand interface{ isOperand() }

// OperandSystemWord is class 0, indices 0..30: DS:3B62 + index * 2.
type OperandSystemWord struct{ Index uint8 }

// OperandImmediate is class 0, index 31: an inline little-endian word.
type OperandImmediate struct{ Value uint16 }

// OperandFixedString is class 1: a fixed 0x3e-byte string slot.
type OperandFixedString struct{ Index uint8 }

// OperandLocalWord is class 2: a word in the current table at base + index * 2.
type OperandLocalWord struct{ Index uint8 }

// OperandInlineString is class 3: an inline string assembled until a zero byte.
type OperandInlineString struct{ Parts []InlineStringPart }

// OperandIndexedByte is class 4: a byte table selected by the low five bits and
// indexed by a nested expression.
type OperandIndexedByte struct {
	Selector uint8
	Index    *Expression
}

// OperandIndirect is class 5: one additional selector byte indexes the
// engine's far-pointer table.
type OperandIndirect struct {
	Kind IndirectKind
	Slot uint8
}

// OperandLargeString is class 6: a 0x7d2-byte string/buffer slot.
type OperandLargeString struct{ Index uint8 }

func (OperandSystemWord) isOperand()   {}
func (OperandImmediate) isOperand()    {}
func (OperandFixedString) isOperand()  {}
func (OperandLocalWord) isOperand()    {}
func (OperandInlineString) isOperand() {}
func (OperandIndexedByte) isOperand()  {}
func (OperandIndirect) isOperand()     {}
func (OperandLargeString) isOperand()  {}

// InlineStringPart is one piece of an inline string operand.
type InlineStringPart interface{ isInlineStringPart() }

// InlineStringLiteral is literal bytes collected before a marker or the
// terminating zero.
type InlineStringLiteral struct{ Bytes []byte }

// InlineStringTable5Slot is inline marker byte 0x05 followed by a one-based
// slot number.
type InlineStringTable5Slot struct{ Slot uint8 }

// InlineStringTable6Slot is inline marker byte 0x06 followed by a one-based
// slot number.
type InlineStringTable6Slot struct{ Slot uint8 }

func (InlineStringLiteral) isInlineStringPart()    {}
func (InlineStringTable5Slot) isInlineStringPart() {}
func (InlineStringTable6Slot) isInlineStringPart() {}

// IndirectKind selects how a class-5 operand is interpreted.
type IndirectKind interface{ isIndirectKind() }

// IndirectByte is a byte-valued indirect slot.
type IndirectByte struct{}

// IndirectWord is a word-valued indirect slot.
type IndirectWord struct{}

// IndirectString is a string-valued indirect slot.
type IndirectString struct{}

// IndirectRaw is an unrecognised low-five-bit selector.
type IndirectRaw struct{ Raw uint8 }

func (IndirectByte) isIndirectKind()   {}
func (IndirectWord) isIndirectKind()   {}
func (IndirectString) isIndirectKind() {}
func (IndirectRaw) isIndirectKind()    {}

// ExpressionOp is an expression term operator.
type ExpressionOp uint8

const (
	ExpressionOpAdd ExpressionOp = iota
	ExpressionOpSubtract
	ExpressionOpMultiply
	ExpressionOpDivide
	ExpressionOpModulo
	ExpressionOpSet
)

// String renders the operator like Rust's Debug output.
func (op ExpressionOp) String() string {
	switch op {
	case ExpressionOpAdd:
		return "Add"
	case ExpressionOpSubtract:
		return "Subtract"
	case ExpressionOpMultiply:
		return "Multiply"
	case ExpressionOpDivide:
		return "Divide"
	case ExpressionOpModulo:
		return "Modulo"
	case ExpressionOpSet:
		return "Set"
	default:
		return fmt.Sprintf("ExpressionOp(%d)", uint8(op))
	}
}

// ExpressionTerm is one operator/operand pair.
type ExpressionTerm struct {
	Op      ExpressionOp
	Operand Operand
}

// Expression is a sequence of terms evaluated left to right.
type Expression struct{ Terms []ExpressionTerm }

// CompareOp is a condition comparison.
type CompareOp uint8

const (
	CompareOpLess CompareOp = iota
	CompareOpGreater
	CompareOpEqual
	CompareOpNotEqual
)

// BoolJoin joins a condition clause to the next one.
type BoolJoin uint8

const (
	BoolJoinAnd BoolJoin = iota
	BoolJoinOr
)

// ConditionClause is one comparison plus an optional connector to the next.
type ConditionClause struct {
	Left      Expression
	Compare   CompareOp
	Right     Expression
	JoinAfter *BoolJoin
}

// Condition is a conjunction/disjunction of clauses.
type Condition struct{ Clauses []ConditionClause }

// parseOperand follows UK2.EXE sub_14FFA.
func parseOperand(reader *mes.Reader) (Operand, error) {
	encoded, err := reader.Byte()
	if err != nil {
		return nil, err
	}
	class := encoded >> 5
	index := encoded & 0x1f
	switch class {
	case 0:
		if index == 0x1f {
			value, err := reader.U16()
			if err != nil {
				return nil, err
			}
			return OperandImmediate{Value: value}, nil
		}
		return OperandSystemWord{Index: index}, nil
	case 1:
		return OperandFixedString{Index: index}, nil
	case 2:
		return OperandLocalWord{Index: index}, nil
	case 3:
		return parseInlineString(reader)
	case 4:
		indexExpression, err := parseExpression(reader)
		if err != nil {
			return nil, err
		}
		if indexExpression == nil {
			return nil, fmt.Errorf("uk2: class-4 operand contains a null nested expression")
		}
		return OperandIndexedByte{Selector: index, Index: indexExpression}, nil
	case 5:
		var kind IndirectKind
		switch index {
		case 0:
			kind = IndirectByte{}
		case 1:
			kind = IndirectWord{}
		case 2:
			kind = IndirectString{}
		default:
			kind = IndirectRaw{Raw: index}
		}
		slot, err := reader.Byte()
		if err != nil {
			return nil, err
		}
		return OperandIndirect{Kind: kind, Slot: slot}, nil
	case 6:
		return OperandLargeString{Index: index}, nil
	default:
		return nil, fmt.Errorf("uk2: invalid operand class 7 at %#x", reader.Position()-1)
	}
}

func parseInlineString(reader *mes.Reader) (Operand, error) {
	var parts []InlineStringPart
	var literal []byte
	for {
		b, err := reader.Byte()
		if err != nil {
			return nil, err
		}
		switch b {
		case 0:
			pushLiteral(&parts, &literal)
			return OperandInlineString{Parts: parts}, nil
		case 5, 6:
			pushLiteral(&parts, &literal)
			slot, err := reader.Byte()
			if err != nil {
				return nil, err
			}
			if b == 5 {
				parts = append(parts, InlineStringTable5Slot{Slot: slot})
			} else {
				parts = append(parts, InlineStringTable6Slot{Slot: slot})
			}
		default:
			literal = append(literal, b)
		}
	}
}

func pushLiteral(parts *[]InlineStringPart, literal *[]byte) {
	if len(*literal) == 0 {
		return
	}
	*parts = append(*parts, InlineStringLiteral{Bytes: *literal})
	*literal = nil
}

// parseExpression follows UK2.EXE sub_15222. A nil expression means the
// encoding contained the null marker.
func parseExpression(reader *mes.Reader) (*Expression, error) {
	var terms []ExpressionTerm
	for {
		control, err := reader.Byte()
		if err != nil {
			return nil, err
		}
		last := control&0x80 != 0
		op := control & 0x7f
		if op == 0 {
			return nil, nil
		}
		var expressionOp ExpressionOp
		switch op {
		case 1:
			expressionOp = ExpressionOpAdd
		case 2:
			expressionOp = ExpressionOpSubtract
		case 3:
			expressionOp = ExpressionOpMultiply
		case 4:
			expressionOp = ExpressionOpDivide
		case 5:
			expressionOp = ExpressionOpModulo
		case 6:
			return nil, fmt.Errorf("uk2: expression operation 6 is rejected by the original VM")
		case 7:
			expressionOp = ExpressionOpSet
		default:
			return nil, fmt.Errorf("uk2: invalid expression operation %d", op)
		}
		operand, err := parseOperand(reader)
		if err != nil {
			return nil, err
		}
		terms = append(terms, ExpressionTerm{Op: expressionOp, Operand: operand})
		if last {
			return &Expression{Terms: terms}, nil
		}
	}
}

// parseRequiredExpression follows UK2.EXE sub_1542C's required form.
func parseRequiredExpression(reader *mes.Reader) (*Expression, error) {
	expression, err := parseExpression(reader)
	if err != nil {
		return nil, err
	}
	if expression == nil {
		return nil, fmt.Errorf("uk2: expected expression, found null expression marker")
	}
	return expression, nil
}

func parseExpressionList(reader *mes.Reader, max int) ([]Expression, error) {
	var expressions []Expression
	for len(expressions) < max {
		expression, err := parseExpression(reader)
		if err != nil {
			return nil, err
		}
		if expression == nil {
			break
		}
		expressions = append(expressions, *expression)
	}
	return expressions, nil
}

func parseCondition(reader *mes.Reader) (*Condition, error) {
	var clauses []ConditionClause
	for {
		left, err := parseRequiredExpression(reader)
		if err != nil {
			return nil, err
		}
		compareByte, err := reader.Byte()
		if err != nil {
			return nil, err
		}
		var compare CompareOp
		switch compareByte {
		case 1:
			compare = CompareOpLess
		case 2:
			compare = CompareOpGreater
		case 3:
			compare = CompareOpEqual
		case 4:
			compare = CompareOpNotEqual
		default:
			return nil, fmt.Errorf("uk2: invalid comparison operation %d", compareByte)
		}
		right, err := parseRequiredExpression(reader)
		if err != nil {
			return nil, err
		}
		joinByte, err := reader.Byte()
		if err != nil {
			return nil, err
		}
		var joinAfter *BoolJoin
		switch joinByte {
		case 0:
		case 1:
			join := BoolJoinAnd
			joinAfter = &join
		case 2:
			join := BoolJoinOr
			joinAfter = &join
		default:
			return nil, fmt.Errorf("uk2: invalid condition connector %d", joinByte)
		}
		done := joinAfter == nil
		clauses = append(clauses, ConditionClause{
			Left:      *left,
			Compare:   compare,
			Right:     *right,
			JoinAfter: joinAfter,
		})
		if done {
			break
		}
	}
	return &Condition{Clauses: clauses}, nil
}
