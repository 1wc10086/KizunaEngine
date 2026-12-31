package vm

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/uk2/mes"
)

// ResourceArgument is one resource expression plus up to two argument
// expressions used by RESOURCE_LIST signatures.
type ResourceArgument struct {
	Resource  Expression
	Arguments []Expression
}

// InstructionArg is one decoded command argument.
type InstructionArg interface{ isInstructionArg() }

// DirectArg is a directly encoded operand.
type DirectArg struct{ Operand Operand }

// ExpressionArg is a single required expression.
type ExpressionArg struct{ Expression Expression }

// ExpressionListArg is a null-terminated or bounded expression list.
type ExpressionListArg struct{ Expressions []Expression }

// ConditionArg is a decoded condition.
type ConditionArg struct{ Condition Condition }

// OffsetArg is a raw little-endian file offset.
type OffsetArg struct{ Offset uint16 }

// ResourceListArg is a decoded RESOURCE_LIST payload.
type ResourceListArg struct{ Resources []ResourceArgument }

func (DirectArg) isInstructionArg()         {}
func (ExpressionArg) isInstructionArg()     {}
func (ExpressionListArg) isInstructionArg() {}
func (ConditionArg) isInstructionArg()      {}
func (OffsetArg) isInstructionArg()         {}
func (ResourceListArg) isInstructionArg()   {}

// InstructionKind is the decoded shape of one instruction.
type InstructionKind interface{ isInstructionKind() }

// InstructionEnd terminates the current block.
type InstructionEnd struct{}

// InstructionAssign writes an expression into an operand.
type InstructionAssign struct {
	Destination Operand
	Value       Expression
}

// InstructionBlockCall is a recursive block call at a fixed target.
type InstructionBlockCall struct{ Target uint16 }

// InstructionDecrement decrements a numeric operand.
type InstructionDecrement struct{ Operand Operand }

// InstructionIncrement increments a numeric operand.
type InstructionIncrement struct{ Operand Operand }

// InstructionReturn returns a raw status byte and its interpreted status.
type InstructionReturn struct {
	Raw    uint8
	Status int16
}

// InstructionCommand is a two-character opcode with its arguments.
type InstructionCommand struct {
	Opcode    TwoOpcode
	Arguments []InstructionArg
}

func (InstructionEnd) isInstructionKind()       {}
func (InstructionAssign) isInstructionKind()    {}
func (InstructionBlockCall) isInstructionKind() {}
func (InstructionDecrement) isInstructionKind() {}
func (InstructionIncrement) isInstructionKind() {}
func (InstructionReturn) isInstructionKind()    {}
func (InstructionCommand) isInstructionKind()   {}

// Instruction is one decoded instruction with its file offsets.
type Instruction struct {
	Offset    int
	EndOffset int
	Kind      InstructionKind
}

// Len is the encoded length in bytes.
func (i Instruction) Len() int { return i.EndOffset - i.Offset }

// IsEmpty reports a zero-length instruction.
func (i Instruction) IsEmpty() bool { return i.Len() == 0 }

// DecodeInstruction decodes one instruction at a file offset.
func DecodeInstruction(program *mes.Program, offset int) (Instruction, error) {
	if offset < mes.CodeOffset {
		return Instruction{}, fmt.Errorf("uk2: instruction offset %#x lies inside the MES header", offset)
	}
	reader, err := program.ReaderAt(offset)
	if err != nil {
		return Instruction{}, err
	}
	first, err := reader.Byte()
	if err != nil {
		return Instruction{}, err
	}
	var kind InstructionKind
	if single, ok := SingleOpcodeFromByte(first); ok {
		switch single {
		case SingleOpcodeEnd:
			kind = InstructionEnd{}
		case SingleOpcodeAssign:
			destination, err := parseOperand(reader)
			if err != nil {
				return Instruction{}, err
			}
			value, err := parseRequiredExpression(reader)
			if err != nil {
				return Instruction{}, err
			}
			kind = InstructionAssign{Destination: destination, Value: *value}
		case SingleOpcodeBlockCall:
			target, err := reader.U16()
			if err != nil {
				return Instruction{}, err
			}
			kind = InstructionBlockCall{Target: target}
		case SingleOpcodeDecrement:
			operand, err := parseOperand(reader)
			if err != nil {
				return Instruction{}, err
			}
			kind = InstructionDecrement{Operand: operand}
		case SingleOpcodeIncrement:
			operand, err := parseOperand(reader)
			if err != nil {
				return Instruction{}, err
			}
			kind = InstructionIncrement{Operand: operand}
		case SingleOpcodeReturn:
			raw, err := reader.Byte()
			if err != nil {
				return Instruction{}, err
			}
			kind = InstructionReturn{Raw: raw, Status: int16(raw) - int16('0')}
		}
	} else {
		second, err := reader.Byte()
		if err != nil {
			return Instruction{}, err
		}
		opcode, ok := TwoOpcodeFromPair(first, second)
		if !ok {
			return Instruction{}, fmt.Errorf("uk2: unknown opcode bytes %#04x %#04x at %#x", first, second, offset)
		}
		arguments, err := parseSignature(opcode, reader)
		if err != nil {
			return Instruction{}, fmt.Errorf("uk2: failed to decode %s at %#x: %w", opcode, offset, err)
		}
		kind = InstructionCommand{Opcode: opcode, Arguments: arguments}
	}
	return Instruction{Offset: offset, EndOffset: reader.Position(), Kind: kind}, nil
}

func parseSignature(opcode TwoOpcode, reader *mes.Reader) ([]InstructionArg, error) {
	var arguments []InstructionArg
	for _, token := range strings.Fields(opcode.Signature()) {
		switch token {
		case "D":
			operand, err := parseOperand(reader)
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, DirectArg{Operand: operand})
		case "E":
			expression, err := parseRequiredExpression(reader)
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, ExpressionArg{Expression: *expression})
		case "C":
			condition, err := parseCondition(reader)
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, ConditionArg{Condition: *condition})
		case "O16":
			offset, err := reader.U16()
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, OffsetArg{Offset: offset})
		case "X*":
			var expressions []Expression
			for {
				expression, err := parseExpression(reader)
				if err != nil {
					return nil, err
				}
				if expression == nil {
					break
				}
				expressions = append(expressions, *expression)
			}
			arguments = append(arguments, ExpressionListArg{Expressions: expressions})
		case "RESOURCE_LIST":
			var resources []ResourceArgument
			for {
				resource, err := parseExpression(reader)
				if err != nil {
					return nil, err
				}
				if resource == nil {
					break
				}
				arguments, err := parseExpressionList(reader, 2)
				if err != nil {
					return nil, err
				}
				resources = append(resources, ResourceArgument{Resource: *resource, Arguments: arguments})
			}
			arguments = append(arguments, ResourceListArg{Resources: resources})
		default:
			if strings.HasPrefix(token, "X<=") {
				max, err := strconv.Atoi(token[3:])
				if err != nil {
					return nil, fmt.Errorf("uk2: invalid opcode signature token %s", token)
				}
				expressions, err := parseExpressionList(reader, max)
				if err != nil {
					return nil, err
				}
				arguments = append(arguments, ExpressionListArg{Expressions: expressions})
				continue
			}
			return nil, fmt.Errorf("uk2: unsupported opcode signature token %s", token)
		}
	}
	return arguments, nil
}

// DisassembleReachable decodes instructions reachable from the MES entry point
// using the control flow encoded by UK2's own recursive interpreter. Data that
// follows an unreachable block terminator is not misidentified as bytecode.
func DisassembleReachable(program *mes.Program) (map[int]Instruction, error) {
	pending := []int{mes.CodeOffset}
	instructions := map[int]Instruction{}

	for len(pending) > 0 {
		offset := pending[0]
		pending = pending[1:]
		if _, ok := instructions[offset]; ok {
			continue
		}
		if offset < mes.CodeOffset || offset >= program.Len() {
			return nil, fmt.Errorf("uk2: control-flow edge points outside MES: %#x / %#x", offset, program.Len())
		}
		instruction, err := DecodeInstruction(program, offset)
		if err != nil {
			return nil, err
		}
		fallthroughOffset := instruction.EndOffset
		pushFallthrough := true

		switch kind := instruction.Kind.(type) {
		case InstructionEnd:
			pushFallthrough = false
		case InstructionReturn:
			pushFallthrough = false
		case InstructionBlockCall:
			if err := pushTarget(program, &pending, int(kind.Target)); err != nil {
				return nil, err
			}
		case InstructionCommand:
			switch kind.Opcode {
			case TwoOpcodeJ0:
				target, err := argumentOffset(kind.Arguments)
				if err != nil {
					return nil, err
				}
				if err := pushTarget(program, &pending, target); err != nil {
					return nil, err
				}
				pushFallthrough = false
			case TwoOpcodeJ1:
				target, err := argumentOffset(kind.Arguments)
				if err != nil {
					return nil, err
				}
				if err := pushTarget(program, &pending, target); err != nil {
					return nil, err
				}
			case TwoOpcodeJ3:
				// The reference handler returns interpreter status 5.
				pushFallthrough = false
			case TwoOpcodeL0, TwoOpcodeL1, TwoOpcodeL2, TwoOpcodeL3, TwoOpcodeL4, TwoOpcodeL5:
				target, err := argumentOffset(kind.Arguments)
				if err != nil {
					return nil, err
				}
				if err := pushTarget(program, &pending, target); err != nil {
					return nil, err
				}
			}
		}
		if pushFallthrough && fallthroughOffset < program.Len() {
			pending = append(pending, fallthroughOffset)
		}
		instructions[offset] = instruction
	}
	return instructions, nil
}

func argumentOffset(arguments []InstructionArg) (int, error) {
	for i := len(arguments) - 1; i >= 0; i-- {
		if offset, ok := arguments[i].(OffsetArg); ok {
			return int(offset.Offset), nil
		}
	}
	return 0, fmt.Errorf("uk2: control-flow instruction has no O16 argument")
}

func pushTarget(program *mes.Program, pending *[]int, target int) error {
	if target < mes.CodeOffset || target >= program.Len() {
		return fmt.Errorf("uk2: branch target %#x is outside MES %#x", target, program.Len())
	}
	*pending = append(*pending, target)
	return nil
}
