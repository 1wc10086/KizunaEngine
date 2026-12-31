// Package vm ports UK2's operand encoding, opcode tables, bytecode decoder and
// the deterministic core of the MES interpreter.
package vm

import (
	"bytes"
	"fmt"
	"time"

	"kizuna/enginego/brand/uk2/mes"
)

const (
	fixedStringMaxLen = 0x3e
	largeStringMaxLen = 0x7d2
	textSlotMaxLen    = 0x15
	tickNanos         = 16_666_667
)

// NumericWidth is the truncation width carried by numeric runtime values.
type NumericWidth uint8

const (
	NumericWidthByte NumericWidth = iota
	NumericWidthWord
)

// RuntimeValue is a UK2 operand value: a number with a width or a string.
type RuntimeValue interface {
	isRuntimeValue()
	Number() (uint16, error)
	String() ([]byte, error)
}

// RuntimeNumber is a numeric value plus the width it was read with.
type RuntimeNumber struct {
	Value uint16
	Width NumericWidth
}

func (RuntimeNumber) isRuntimeValue() {}

// Number returns the numeric payload.
func (v RuntimeNumber) Number() (uint16, error) { return v.Value, nil }

// String rejects a numeric value where a string is required.
func (v RuntimeNumber) String() ([]byte, error) {
	return nil, fmt.Errorf("uk2: expected string value, found number")
}

// RuntimeString is a byte-string value.
type RuntimeString struct{ Bytes []byte }

func (RuntimeString) isRuntimeValue() {}

// Number rejects a string where a number is required.
func (v RuntimeString) Number() (uint16, error) {
	return 0, fmt.Errorf("uk2: expected numeric value, found string")
}

// String returns the byte-string payload.
func (v RuntimeString) String() ([]byte, error) { return v.Bytes, nil }

// Uk2Memory is the interpreter's variable and string storage.
type Uk2Memory struct {
	systemWords        [31]uint16
	fixedStrings       [32][]byte
	localWords         [32]uint16
	indexed5           [257]byte
	indexed8           [257]byte
	indirectBytes      map[byte]byte
	indirectWords      map[byte]uint16
	timer16Deadline    *time.Time
	timer16FastForward bool
	mouseEventDeadline *time.Time
	mouseEventTicks    uint16
	indirectStrings    map[byte][]byte
	largeStrings       [32][]byte
	table5Slots        map[byte][]byte
	table6Slots        map[byte][]byte
}

// NewUk2Memory is the equivalent of Rust's Default for Uk2Memory.
func NewUk2Memory() *Uk2Memory {
	return &Uk2Memory{
		indirectBytes:   map[byte]byte{},
		indirectWords:   map[byte]uint16{},
		indirectStrings: map[byte][]byte{},
		table5Slots:     map[byte][]byte{},
		table6Slots:     map[byte][]byte{},
	}
}

// SetTimer16FastForward advances the PC-98 IRQ countdown immediately on each
// read. This is used by offline probes that have no audio interrupt clock.
func (m *Uk2Memory) SetTimer16FastForward(enabled bool) {
	m.timer16FastForward = enabled
}

// RegisterMousePress mirrors the mouse IRQ, which increments the left/right
// event counter and clears both after word_29256 reaches zero. The game's
// default debounce period is ten timer ticks.
func (m *Uk2Memory) RegisterMousePress(slot byte) error {
	if slot != 1 && slot != 3 {
		return fmt.Errorf("uk2: mouse event slot must be 1 or 3, got %d", slot)
	}
	count := m.indirectWords[slot]
	count++
	m.indirectWords[slot] = count
	if m.mouseEventTicks == 0 {
		m.mouseEventTicks = 10
		deadline := time.Now().Add(time.Duration(tickNanos) * time.Duration(m.mouseEventTicks))
		m.mouseEventDeadline = &deadline
	}
	return nil
}

// ClearMouseEvents resets the mouse event counters and timer.
func (m *Uk2Memory) ClearMouseEvents() {
	m.indirectWords[1] = 0
	m.indirectWords[3] = 0
	m.mouseEventTicks = 0
	m.mouseEventDeadline = nil
}

func (m *Uk2Memory) advanceMouseEventTimer() {
	if m.mouseEventTicks == 0 {
		return
	}
	if m.timer16FastForward {
		m.mouseEventTicks--
	} else if m.mouseEventDeadline != nil && !time.Now().Before(*m.mouseEventDeadline) {
		m.mouseEventTicks = 0
	}
	if m.mouseEventTicks == 0 {
		m.ClearMouseEvents()
	}
}

func (m *Uk2Memory) readIndirectWord(slot byte) uint16 {
	if slot == 1 || slot == 3 {
		m.advanceMouseEventTimer()
	}
	value := m.indirectWords[slot]
	if slot != 16 || value == 0 {
		return value
	}
	if m.timer16FastForward {
		value--
		m.indirectWords[slot] = value
		return value
	}
	deadline := m.timer16Deadline
	if deadline == nil {
		return value
	}
	remaining := deadline.Sub(time.Now())
	if remaining < 0 {
		remaining = 0
	}
	ticks := uint16((uint64(remaining.Nanoseconds()) + tickNanos - 1) / tickNanos)
	if ticks == value && ticks != 0 {
		time.Sleep(time.Millisecond)
		remaining = deadline.Sub(time.Now())
		if remaining < 0 {
			remaining = 0
		}
		ticks = uint16((uint64(remaining.Nanoseconds()) + tickNanos - 1) / tickNanos)
	}
	if ticks == 0 {
		m.timer16Deadline = nil
	}
	m.indirectWords[slot] = ticks
	return ticks
}

// SystemWord reads one of the 31 system words.
func (m *Uk2Memory) SystemWord(index int) (uint16, bool) {
	if index < 0 || index >= len(m.systemWords) {
		return 0, false
	}
	return m.systemWords[index], true
}

// SetSystemWord writes one of the 31 system words.
func (m *Uk2Memory) SetSystemWord(index int, value uint16) error {
	if index < 0 || index >= len(m.systemWords) {
		return fmt.Errorf("uk2: system word index %d is out of range", index)
	}
	m.systemWords[index] = value
	return nil
}

// LocalWord reads one of the 32 local words.
func (m *Uk2Memory) LocalWord(index int) (uint16, bool) {
	if index < 0 || index >= len(m.localWords) {
		return 0, false
	}
	return m.localWords[index], true
}

// SetLocalWord writes one of the 32 local words.
func (m *Uk2Memory) SetLocalWord(index int, value uint16) error {
	if index < 0 || index >= len(m.localWords) {
		return fmt.Errorf("uk2: local word index %d is out of range", index)
	}
	m.localWords[index] = value
	return nil
}

// SetTable5Slot stores a current-text slot.
func (m *Uk2Memory) SetTable5Slot(index byte, value []byte) {
	m.table5Slots[index] = value
}

// SetTable6Slot stores a saved-text slot.
func (m *Uk2Memory) SetTable6Slot(index byte, value []byte) {
	m.table6Slots[index] = value
}

// ReadOperand reads one decoded operand from memory.
func (m *Uk2Memory) ReadOperand(operand Operand) (RuntimeValue, error) {
	switch o := operand.(type) {
	case OperandSystemWord:
		return RuntimeNumber{Value: m.systemWords[o.Index], Width: NumericWidthWord}, nil
	case OperandImmediate:
		return RuntimeNumber{Value: o.Value, Width: NumericWidthWord}, nil
	case OperandFixedString:
		return RuntimeString{Bytes: cloneBytes(m.fixedStrings[o.Index])}, nil
	case OperandLocalWord:
		return RuntimeNumber{Value: m.localWords[o.Index], Width: NumericWidthWord}, nil
	case OperandInlineString:
		var output []byte
		for _, part := range o.Parts {
			switch p := part.(type) {
			case InlineStringLiteral:
				output = append(output, p.Bytes...)
			case InlineStringTable5Slot:
				index, err := oneBasedSlot(p.Slot)
				if err != nil {
					return nil, err
				}
				if stored, ok := m.table5Slots[index]; ok {
					output = append(output, stored...)
				}
			case InlineStringTable6Slot:
				index, err := oneBasedSlot(p.Slot)
				if err != nil {
					return nil, err
				}
				if stored, ok := m.table6Slots[index]; ok {
					output = append(output, stored...)
				}
			}
			if len(output) > largeStringMaxLen {
				return nil, fmt.Errorf("uk2: inline string length %d exceeds destination limit %d", len(output), largeStringMaxLen)
			}
		}
		return RuntimeString{Bytes: output}, nil
	case OperandIndexedByte:
		indexValue, err := m.EvalExpression(o.Index)
		if err != nil {
			return nil, err
		}
		number, err := indexValue.Number()
		if err != nil {
			return nil, err
		}
		index := int(number)
		if index > 0x100 {
			return nil, fmt.Errorf("uk2: indexed-byte operand index %#x exceeds 0x100", index)
		}
		var value byte
		switch o.Selector {
		case 5:
			value = m.indexed5[index]
		case 8:
			value = m.indexed8[index]
		default:
			return nil, fmt.Errorf("uk2: class-4 selector %d has no reference pointer", o.Selector)
		}
		return RuntimeNumber{Value: uint16(value), Width: NumericWidthByte}, nil
	case OperandIndirect:
		switch kind := o.Kind.(type) {
		case IndirectByte:
			return RuntimeNumber{Value: uint16(m.indirectBytes[o.Slot]), Width: NumericWidthByte}, nil
		case IndirectWord:
			return RuntimeNumber{Value: m.readIndirectWord(o.Slot), Width: NumericWidthWord}, nil
		case IndirectString:
			return RuntimeString{Bytes: cloneBytes(m.indirectStrings[o.Slot])}, nil
		case IndirectRaw:
			return nil, fmt.Errorf("uk2: class-5 operand uses unknown kind %d", kind.Raw)
		}
		return nil, fmt.Errorf("uk2: class-5 operand uses an unknown kind")
	case OperandLargeString:
		return RuntimeString{Bytes: cloneBytes(m.largeStrings[o.Index])}, nil
	}
	return nil, fmt.Errorf("uk2: unknown operand")
}

// WriteOperand writes one runtime value into a writable operand.
func (m *Uk2Memory) WriteOperand(operand Operand, value RuntimeValue) error {
	switch o := operand.(type) {
	case OperandSystemWord:
		numeric, err := numericForWidth(value, NumericWidthWord)
		if err != nil {
			return err
		}
		m.systemWords[o.Index] = numeric
	case OperandImmediate, OperandInlineString:
		return fmt.Errorf("uk2: operand is not writable")
	case OperandFixedString:
		text, err := checkedString(value, fixedStringMaxLen)
		if err != nil {
			return err
		}
		m.fixedStrings[o.Index] = text
	case OperandLocalWord:
		numeric, err := numericForWidth(value, NumericWidthWord)
		if err != nil {
			return err
		}
		m.localWords[o.Index] = numeric
	case OperandIndexedByte:
		indexValue, err := m.EvalExpression(o.Index)
		if err != nil {
			return err
		}
		number, err := indexValue.Number()
		if err != nil {
			return err
		}
		index := int(number)
		if index > 0x100 {
			return fmt.Errorf("uk2: indexed-byte destination %#x exceeds 0x100", index)
		}
		numeric, err := numericForWidth(value, NumericWidthByte)
		if err != nil {
			return err
		}
		switch o.Selector {
		case 5:
			m.indexed5[index] = byte(numeric)
		case 8:
			m.indexed8[index] = byte(numeric)
		default:
			return fmt.Errorf("uk2: class-4 selector %d has no reference pointer", o.Selector)
		}
	case OperandIndirect:
		switch kind := o.Kind.(type) {
		case IndirectByte:
			numeric, err := numericForWidth(value, NumericWidthByte)
			if err != nil {
				return err
			}
			m.indirectBytes[o.Slot] = byte(numeric)
		case IndirectWord:
			numeric, err := numericForWidth(value, NumericWidthWord)
			if err != nil {
				return err
			}
			m.indirectWords[o.Slot] = numeric
			if o.Slot == 16 {
				deadline := time.Now().Add(time.Duration(tickNanos) * time.Duration(numeric))
				m.timer16Deadline = &deadline
			}
		case IndirectString:
			text, err := value.String()
			if err != nil {
				return err
			}
			m.indirectStrings[o.Slot] = cloneBytes(text)
		case IndirectRaw:
			return fmt.Errorf("uk2: class-5 destination uses unknown kind %d", kind.Raw)
		}
	case OperandLargeString:
		text, err := checkedString(value, largeStringMaxLen)
		if err != nil {
			return err
		}
		m.largeStrings[o.Index] = text
	}
	return nil
}

// EvalExpression evaluates an expression left to right.
func (m *Uk2Memory) EvalExpression(expression *Expression) (RuntimeValue, error) {
	var number int64
	var str []byte
	var lastKind RuntimeValue = RuntimeNumber{Value: 0, Width: NumericWidthWord}

	for i := range expression.Terms {
		term := &expression.Terms[i]
		operand, err := m.ReadOperand(term.Operand)
		if err != nil {
			return nil, err
		}
		switch term.Op {
		case ExpressionOpSet:
			switch v := operand.(type) {
			case RuntimeNumber:
				number = int64(v.Value)
			case RuntimeString:
				str = str[:0]
				str = append(str, v.Bytes...)
			}
		case ExpressionOpAdd:
			switch v := operand.(type) {
			case RuntimeNumber:
				number += int64(v.Value)
			case RuntimeString:
				str = append(str, v.Bytes...)
			}
		case ExpressionOpSubtract:
			v, ok := operand.(RuntimeNumber)
			if !ok {
				return nil, fmt.Errorf("uk2: %s is not defined for a string operand", term.Op)
			}
			number -= int64(v.Value)
		case ExpressionOpMultiply:
			v, ok := operand.(RuntimeNumber)
			if !ok {
				return nil, fmt.Errorf("uk2: %s is not defined for a string operand", term.Op)
			}
			number *= int64(v.Value)
		case ExpressionOpDivide:
			v, ok := operand.(RuntimeNumber)
			if !ok {
				return nil, fmt.Errorf("uk2: %s is not defined for a string operand", term.Op)
			}
			if v.Value == 0 {
				return nil, fmt.Errorf("uk2: division by zero")
			}
			number /= int64(v.Value)
		case ExpressionOpModulo:
			v, ok := operand.(RuntimeNumber)
			if !ok {
				return nil, fmt.Errorf("uk2: %s is not defined for a string operand", term.Op)
			}
			if v.Value == 0 {
				return nil, fmt.Errorf("uk2: modulo by zero")
			}
			number %= int64(v.Value)
		}
		lastKind = operand
	}

	switch v := lastKind.(type) {
	case RuntimeString:
		return RuntimeString{Bytes: str}, nil
	case RuntimeNumber:
		max := int64(0xffff)
		if v.Width == NumericWidthByte {
			max = 0xff
		}
		if number < 0 {
			number = 0
		} else if number > max {
			number = max
		}
		return RuntimeNumber{Value: uint16(number), Width: v.Width}, nil
	}
	return nil, fmt.Errorf("uk2: empty expression")
}

// EvalCondition evaluates a condition's clauses with the join that preceded
// each clause.
func (m *Uk2Memory) EvalCondition(condition *Condition) (bool, error) {
	result := false
	joinBefore := BoolJoinOr
	for i := range condition.Clauses {
		clause := &condition.Clauses[i]
		left, err := m.EvalExpression(&clause.Left)
		if err != nil {
			return false, err
		}
		right, err := m.EvalExpression(&clause.Right)
		if err != nil {
			return false, err
		}
		clauseResult, err := compareValues(left, clause.Compare, right)
		if err != nil {
			return false, err
		}
		switch joinBefore {
		case BoolJoinAnd:
			result = result && clauseResult
		case BoolJoinOr:
			result = result || clauseResult
		}
		if clause.JoinAfter != nil {
			joinBefore = *clause.JoinAfter
		}
	}
	return result, nil
}

type externalLocals struct {
	words [32]uint16
	slots map[byte][]byte
}

func (m *Uk2Memory) resetExternalLocals() externalLocals {
	saved := externalLocals{words: m.localWords, slots: m.table5Slots}
	m.localWords = [32]uint16{}
	m.table5Slots = map[byte][]byte{}
	return saved
}

func (m *Uk2Memory) restoreExternalLocals(saved externalLocals) {
	m.localWords = saved.words
	m.table5Slots = saved.slots
}

func oneBasedSlot(slot byte) (byte, error) {
	if slot == 0 {
		return 0, fmt.Errorf("uk2: inline string slot 0 underflows one-based index")
	}
	return slot - 1, nil
}

func numericForWidth(value RuntimeValue, width NumericWidth) (uint16, error) {
	number, err := value.Number()
	if err != nil {
		return 0, err
	}
	if width == NumericWidthByte && number > 0xff {
		return 0xff, nil
	}
	return number, nil
}

func checkedString(value RuntimeValue, maxLen int) ([]byte, error) {
	text, err := value.String()
	if err != nil {
		return nil, err
	}
	text = cloneBytes(text)
	if len(text) > maxLen {
		return nil, fmt.Errorf("uk2: string length %d exceeds destination limit %d", len(text), maxLen)
	}
	return text, nil
}

func compareValues(left RuntimeValue, op CompareOp, right RuntimeValue) (bool, error) {
	leftNumber, leftIsNumber := left.(RuntimeNumber)
	rightNumber, rightIsNumber := right.(RuntimeNumber)
	if leftIsNumber && rightIsNumber {
		switch op {
		case CompareOpLess:
			return leftNumber.Value < rightNumber.Value, nil
		case CompareOpGreater:
			return leftNumber.Value > rightNumber.Value, nil
		case CompareOpEqual:
			return leftNumber.Value == rightNumber.Value, nil
		case CompareOpNotEqual:
			return leftNumber.Value != rightNumber.Value, nil
		}
	}
	leftString, leftIsString := left.(RuntimeString)
	rightString, rightIsString := right.(RuntimeString)
	if leftIsString && rightIsString {
		ordering := bytes.Compare(leftString.Bytes, rightString.Bytes)
		switch op {
		case CompareOpLess:
			return ordering < 0, nil
		case CompareOpGreater:
			return ordering > 0, nil
		case CompareOpEqual:
			return ordering == 0, nil
		case CompareOpNotEqual:
			return ordering != 0, nil
		}
	}
	return false, fmt.Errorf("uk2: condition compares a string with a number")
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value...)
}

// ResolvedResource is one resource expression with its evaluated arguments.
type ResolvedResource struct {
	Resource  RuntimeValue
	Arguments []RuntimeValue
}

// ResolvedArg is a service command argument after evaluation.
type ResolvedArg interface{ isResolvedArg() }

// ResolvedDirect keeps both the original operand and its value.
type ResolvedDirect struct {
	Operand Operand
	Value   RuntimeValue
}

// ResolvedValue is one evaluated expression.
type ResolvedValue struct{ Value RuntimeValue }

// ResolvedValues is an evaluated expression list.
type ResolvedValues struct{ Values []RuntimeValue }

// ResolvedOffset is a raw control-flow target.
type ResolvedOffset struct{ Offset uint16 }

// ResolvedResources is an evaluated RESOURCE_LIST.
type ResolvedResources struct{ Resources []ResolvedResource }

func (ResolvedDirect) isResolvedArg()    {}
func (ResolvedValue) isResolvedArg()     {}
func (ResolvedValues) isResolvedArg()    {}
func (ResolvedOffset) isResolvedArg()    {}
func (ResolvedResources) isResolvedArg() {}

// ServiceCommand is a non-core command handed to the host.
type ServiceCommand struct {
	Offset    int
	Opcode    TwoOpcode
	Arguments []ResolvedArg
}

// Uk2Host supplies the platform-dependent half of the interpreter.
type Uk2Host interface {
	// LoadMes loads the MES named by UK2 bytecode (normally a virtual .mes1
	// name).
	LoadMes(name []byte) (*mes.Program, error)
	// Command executes a non-core UK2 engine service and returns the
	// interpreter status the original handler would place in DI.
	Command(command *ServiceCommand, memory *Uk2Memory) (uint16, error)
}

// Uk2Poller is optionally implemented by a Uk2Host to pump asynchronous
// device state before each instruction. It is the Go form of Rust's default
// Uk2Host::poll method.
type Uk2Poller interface {
	Poll(memory *Uk2Memory) error
}

type coreOutcome struct {
	returning bool
	status    uint16
}

func coreContinue() coreOutcome { return coreOutcome{} }

func coreReturn(status uint16) coreOutcome {
	return coreOutcome{returning: true, status: status}
}

func statusOutcome(status uint16) coreOutcome {
	if status == 0 {
		return coreContinue()
	}
	return coreReturn(status)
}

// Uk2Vm is the MES interpreter state.
type Uk2Vm struct {
	program              *mes.Program
	pc                   int
	memory               Uk2Memory
	conditionFlag        bool
	lastJ3Name           []byte
	hasLastJ3Name        bool
	instructionLimit     int
	instructionsExecuted int
}

// NewUk2Vm creates an interpreter positioned at the MES entry point.
func NewUk2Vm(program *mes.Program) *Uk2Vm {
	return &Uk2Vm{
		program:          program,
		pc:               mes.CodeOffset,
		memory:           *NewUk2Memory(),
		instructionLimit: -1,
	}
}

// Memory returns the interpreter's memory.
func (vm *Uk2Vm) Memory() *Uk2Memory { return &vm.memory }

// MemoryMut returns the interpreter's memory for mutation.
func (vm *Uk2Vm) MemoryMut() *Uk2Memory { return &vm.memory }

// Pc returns the current program counter.
func (vm *Uk2Vm) Pc() int { return vm.pc }

// LastJ3Name returns the most recent J3 target name, if any.
func (vm *Uk2Vm) LastJ3Name() ([]byte, bool) { return vm.lastJ3Name, vm.hasLastJ3Name }

// Run executes until the MES returns.
func (vm *Uk2Vm) Run(host Uk2Host) (uint16, error) {
	return vm.executeBlock(host)
}

// SetInstructionLimit bounds VM execution for offline probes that cannot
// provide live input.
func (vm *Uk2Vm) SetInstructionLimit(limit int) {
	vm.instructionLimit = limit
}

func (vm *Uk2Vm) executeBlock(host Uk2Host) (uint16, error) {
	for {
		if poller, ok := host.(Uk2Poller); ok {
			if err := poller.Poll(&vm.memory); err != nil {
				return 0, err
			}
		}
		if vm.instructionLimit >= 0 && vm.instructionsExecuted >= vm.instructionLimit {
			return 0, fmt.Errorf("uk2: instruction limit reached after %d instructions at pc %#x", vm.instructionsExecuted, vm.pc)
		}
		vm.instructionsExecuted++
		instruction, err := DecodeInstruction(vm.program, vm.pc)
		if err != nil {
			return 0, fmt.Errorf("uk2: decode failed at pc %#x: %w", vm.pc, err)
		}
		vm.pc = instruction.EndOffset
		switch kind := instruction.Kind.(type) {
		case InstructionEnd:
			return 0, nil
		case InstructionReturn:
			if kind.Status < 0 || kind.Status > 7 {
				return 0, fmt.Errorf("uk2: return status %d is outside the interpreter range 0..7", kind.Status)
			}
			return uint16(kind.Status), nil
		case InstructionAssign:
			value, err := vm.memory.EvalExpression(&kind.Value)
			if err != nil {
				return 0, err
			}
			if err := vm.memory.WriteOperand(kind.Destination, value); err != nil {
				return 0, err
			}
		case InstructionDecrement:
			if err := vm.adjustNumeric(kind.Operand, -1); err != nil {
				return 0, err
			}
		case InstructionIncrement:
			if err := vm.adjustNumeric(kind.Operand, 1); err != nil {
				return 0, err
			}
		case InstructionBlockCall:
			savedCondition := vm.conditionFlag
			status, err := vm.executeBlock(host)
			if err != nil {
				return 0, err
			}
			vm.conditionFlag = savedCondition
			if err := vm.setPc(kind.Target); err != nil {
				return 0, err
			}
			if status != 0 {
				return status, nil
			}
		case InstructionCommand:
			outcome, err := vm.executeCoreCommand(host, instruction.Offset, kind.Opcode, kind.Arguments)
			if err != nil {
				return 0, err
			}
			if outcome.returning {
				return outcome.status, nil
			}
		}
	}
}

func (vm *Uk2Vm) executeCoreCommand(host Uk2Host, offset int, opcode TwoOpcode, arguments []InstructionArg) (coreOutcome, error) {
	switch opcode {
	case TwoOpcodeJ0:
		target, err := requireOffset(arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		if err := vm.setPc(target); err != nil {
			return coreOutcome{}, err
		}
		return coreContinue(), nil
	case TwoOpcodeJ1:
		returnPc := vm.pc
		target, err := requireOffset(arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		if err := vm.setPc(target); err != nil {
			return coreOutcome{}, err
		}
		status, err := vm.executeBlock(host)
		if err != nil {
			return coreOutcome{}, err
		}
		vm.pc = returnPc
		if status < 2 {
			return coreOutcome{}, fmt.Errorf("uk2: J1 callee returned %d, expected status >= 2", status)
		}
		if status == 2 {
			return coreContinue(), nil
		}
		return coreReturn(status), nil
	case TwoOpcodeJ2:
		name, err := vm.directString(arguments, 0)
		if err != nil {
			return coreOutcome{}, err
		}
		status, err := vm.callExternal(host, name)
		if err != nil {
			return coreOutcome{}, err
		}
		if status < 3 {
			return coreOutcome{}, fmt.Errorf("uk2: J2 callee returned %d, expected status >= 3", status)
		}
		if status == 3 {
			return coreContinue(), nil
		}
		return coreReturn(status), nil
	case TwoOpcodeJ3:
		name, err := vm.directString(arguments, 0)
		if err != nil {
			return coreOutcome{}, err
		}
		vm.lastJ3Name = name
		vm.hasLastJ3Name = true
		return coreReturn(5), nil
	case TwoOpcodeL0:
		status, err := vm.executeL0(host, arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		return statusOutcome(status), nil
	case TwoOpcodeL1:
		status, err := vm.executeL1(host, arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		return statusOutcome(status), nil
	case TwoOpcodeL2:
		status, err := vm.executeL2(host, arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		return statusOutcome(status), nil
	case TwoOpcodeL3:
		status, err := vm.executeL3(host, arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		return statusOutcome(status), nil
	case TwoOpcodeL4:
		condition, err := requireCondition(arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		target, err := requireOffset(arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		matched, err := vm.memory.EvalCondition(condition)
		if err != nil {
			return coreOutcome{}, err
		}
		if !matched {
			vm.conditionFlag = false
			if err := vm.setPc(target); err != nil {
				return coreOutcome{}, err
			}
			return coreContinue(), nil
		}
		vm.conditionFlag = true
		status, err := vm.executeBlock(host)
		if err != nil {
			return coreOutcome{}, err
		}
		if status <= 1 {
			status = 0
		}
		return coreReturn(status), nil
	case TwoOpcodeL5:
		status, err := vm.executeL5(host, arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		return statusOutcome(status), nil
	case TwoOpcodeT0:
		if err := vm.storeTextSlots(arguments, true); err != nil {
			return coreOutcome{}, err
		}
		return coreContinue(), nil
	case TwoOpcodeT1:
		if err := vm.storeTextSlots(arguments, false); err != nil {
			return coreOutcome{}, err
		}
		return coreContinue(), nil
	case TwoOpcodeM3:
		return coreContinue(), nil
	default:
		command, err := vm.resolveService(offset, opcode, arguments)
		if err != nil {
			return coreOutcome{}, err
		}
		status, err := host.Command(&command, &vm.memory)
		if err != nil {
			return coreOutcome{}, err
		}
		return statusOutcome(status), nil
	}
}

func (vm *Uk2Vm) executeL0(host Uk2Host, arguments []InstructionArg) (uint16, error) {
	condition, err := requireCondition(arguments)
	if err != nil {
		return 0, err
	}
	target, err := requireOffset(arguments)
	if err != nil {
		return 0, err
	}
	body := vm.pc
	active := true
	var status uint16
	for active {
		matched, err := vm.memory.EvalCondition(condition)
		if err != nil {
			return 0, err
		}
		if !matched {
			break
		}
		vm.pc = body
		status, err = vm.executeBlock(host)
		if err != nil {
			return 0, err
		}
		if status != 0 {
			active = false
		}
		if status == 1 {
			status = 0
		}
		if status == 6 {
			active = true
			status = 0
		}
	}
	if err := vm.setPc(target); err != nil {
		return 0, err
	}
	return status, nil
}

func (vm *Uk2Vm) executeL1(host Uk2Host, arguments []InstructionArg) (uint16, error) {
	condition, err := requireCondition(arguments)
	if err != nil {
		return 0, err
	}
	target, err := requireOffset(arguments)
	if err != nil {
		return 0, err
	}
	matched, err := vm.memory.EvalCondition(condition)
	if err != nil {
		return 0, err
	}
	if matched {
		vm.conditionFlag = true
		return vm.executeBlock(host)
	}
	vm.conditionFlag = false
	if err := vm.setPc(target); err != nil {
		return 0, err
	}
	return 0, nil
}

func (vm *Uk2Vm) executeL2(host Uk2Host, arguments []InstructionArg) (uint16, error) {
	target, err := requireOffset(arguments)
	if err != nil {
		return 0, err
	}
	if vm.conditionFlag {
		if err := vm.setPc(target); err != nil {
			return 0, err
		}
		return 0, nil
	}
	status, err := vm.executeBlock(host)
	if err != nil {
		return 0, err
	}
	vm.conditionFlag = false
	return status, nil
}

func (vm *Uk2Vm) executeL3(host Uk2Host, arguments []InstructionArg) (uint16, error) {
	destination, err := requireDirect(arguments, 0)
	if err != nil {
		return 0, err
	}
	startExpression, err := requireExpression(arguments, 1)
	if err != nil {
		return 0, err
	}
	startValue, err := vm.memory.EvalExpression(startExpression)
	if err != nil {
		return 0, err
	}
	start, err := startValue.Number()
	if err != nil {
		return 0, err
	}
	endExpression, err := requireExpression(arguments, 2)
	if err != nil {
		return 0, err
	}
	endValue, err := vm.memory.EvalExpression(endExpression)
	if err != nil {
		return 0, err
	}
	end, err := endValue.Number()
	if err != nil {
		return 0, err
	}
	stepExpression, err := requireExpression(arguments, 3)
	if err != nil {
		return 0, err
	}
	stepValue, err := vm.memory.EvalExpression(stepExpression)
	if err != nil {
		return 0, err
	}
	step, err := stepValue.Number()
	if err != nil {
		return 0, err
	}
	target, err := requireOffset(arguments)
	if err != nil {
		return 0, err
	}
	body := vm.pc
	current := start
	var status uint16
	for current <= end {
		if err := vm.memory.WriteOperand(destination, RuntimeNumber{Value: current, Width: NumericWidthWord}); err != nil {
			return 0, err
		}
		vm.pc = body
		status, err = vm.executeBlock(host)
		if err != nil {
			return 0, err
		}
		if status == 0 || status == 6 {
			current += step
			continue
		}
		if status == 1 {
			status = 0
		}
		break
	}
	if err := vm.setPc(target); err != nil {
		return 0, err
	}
	return status, nil
}

func (vm *Uk2Vm) executeL5(host Uk2Host, arguments []InstructionArg) (uint16, error) {
	condition, err := requireCondition(arguments)
	if err != nil {
		return 0, err
	}
	target, err := requireOffset(arguments)
	if err != nil {
		return 0, err
	}
	if !vm.conditionFlag {
		return vm.executeL1(host, arguments)
	}
	// The original still evaluates the condition before skipping this else-if
	// arm, so preserve any operand reads/errors.
	if _, err := vm.memory.EvalCondition(condition); err != nil {
		return 0, err
	}
	if err := vm.setPc(target); err != nil {
		return 0, err
	}
	vm.conditionFlag = true
	return 0, nil
}

func (vm *Uk2Vm) callExternal(host Uk2Host, name []byte) (uint16, error) {
	callee, err := host.LoadMes(name)
	if err != nil {
		return 0, err
	}
	caller := vm.program
	vm.program = callee
	callerPc := vm.pc
	savedLocals := vm.memory.resetExternalLocals()
	vm.pc = mes.CodeOffset
	result, resultErr := vm.executeBlock(host)
	vm.program = caller
	vm.pc = callerPc
	vm.memory.restoreExternalLocals(savedLocals)
	return result, resultErr
}

func (vm *Uk2Vm) storeTextSlots(arguments []InstructionArg, current bool) error {
	var expressions []Expression
	found := false
	for _, argument := range arguments {
		if list, ok := argument.(ExpressionListArg); ok {
			expressions = list.Expressions
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("uk2: T opcode has no expression list")
	}
	for index := range expressions {
		value, err := vm.memory.EvalExpression(&expressions[index])
		if err != nil {
			return err
		}
		bytesValue, err := checkedString(value, textSlotMaxLen)
		if err != nil {
			return err
		}
		if index > 0xff {
			return fmt.Errorf("uk2: text slot index exceeds u8")
		}
		if current {
			vm.memory.SetTable5Slot(byte(index), bytesValue)
		} else {
			vm.memory.SetTable6Slot(byte(index), bytesValue)
		}
	}
	return nil
}

func (vm *Uk2Vm) resolveService(offset int, opcode TwoOpcode, arguments []InstructionArg) (ServiceCommand, error) {
	resolved := make([]ResolvedArg, 0, len(arguments))
	for _, argument := range arguments {
		switch arg := argument.(type) {
		case DirectArg:
			value, err := vm.memory.ReadOperand(arg.Operand)
			if err != nil {
				return ServiceCommand{}, err
			}
			resolved = append(resolved, ResolvedDirect{Operand: arg.Operand, Value: value})
		case ExpressionArg:
			value, err := vm.memory.EvalExpression(&arg.Expression)
			if err != nil {
				return ServiceCommand{}, err
			}
			resolved = append(resolved, ResolvedValue{Value: value})
		case ExpressionListArg:
			values := make([]RuntimeValue, 0, len(arg.Expressions))
			for i := range arg.Expressions {
				value, err := vm.memory.EvalExpression(&arg.Expressions[i])
				if err != nil {
					return ServiceCommand{}, err
				}
				values = append(values, value)
			}
			resolved = append(resolved, ResolvedValues{Values: values})
		case OffsetArg:
			resolved = append(resolved, ResolvedOffset{Offset: arg.Offset})
		case ResourceListArg:
			resources, err := vm.resolveResources(arg.Resources)
			if err != nil {
				return ServiceCommand{}, err
			}
			resolved = append(resolved, ResolvedResources{Resources: resources})
		case ConditionArg:
			return ServiceCommand{}, fmt.Errorf("uk2: condition argument unexpectedly reached service opcode %s", opcode)
		}
	}
	return ServiceCommand{Offset: offset, Opcode: opcode, Arguments: resolved}, nil
}

func (vm *Uk2Vm) resolveResources(resources []ResourceArgument) ([]ResolvedResource, error) {
	resolved := make([]ResolvedResource, 0, len(resources))
	for i := range resources {
		resource := &resources[i]
		resourceValue, err := vm.memory.EvalExpression(&resource.Resource)
		if err != nil {
			return nil, err
		}
		arguments := make([]RuntimeValue, 0, len(resource.Arguments))
		for j := range resource.Arguments {
			value, err := vm.memory.EvalExpression(&resource.Arguments[j])
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, value)
		}
		resolved = append(resolved, ResolvedResource{Resource: resourceValue, Arguments: arguments})
	}
	return resolved, nil
}

func (vm *Uk2Vm) directString(arguments []InstructionArg, index int) ([]byte, error) {
	operand, err := requireDirect(arguments, index)
	if err != nil {
		return nil, err
	}
	value, err := vm.memory.ReadOperand(operand)
	if err != nil {
		return nil, err
	}
	text, err := value.String()
	if err != nil {
		return nil, err
	}
	text = cloneBytes(text)
	if len(text) > 13 {
		text = text[:13]
	}
	return text, nil
}

func (vm *Uk2Vm) adjustNumeric(operand Operand, delta int32) error {
	value, err := vm.memory.ReadOperand(operand)
	if err != nil {
		return err
	}
	number, ok := value.(RuntimeNumber)
	if !ok {
		return fmt.Errorf("uk2: increment/decrement destination is not numeric")
	}
	max := int32(0xffff)
	if number.Width == NumericWidthByte {
		max = 0xff
	}
	adjusted := int32(number.Value) + delta
	if adjusted < 0 {
		adjusted = 0
	} else if adjusted > max {
		adjusted = max
	}
	return vm.memory.WriteOperand(operand, RuntimeNumber{Value: uint16(adjusted), Width: number.Width})
}

func (vm *Uk2Vm) setPc(target uint16) error {
	targetPc := int(target)
	if targetPc < mes.CodeOffset || targetPc >= vm.program.Len() {
		return fmt.Errorf("uk2: jump target %#x is outside MES %#x", targetPc, vm.program.Len())
	}
	vm.pc = targetPc
	return nil
}

func requireOffset(arguments []InstructionArg) (uint16, error) {
	for i := len(arguments) - 1; i >= 0; i-- {
		if offset, ok := arguments[i].(OffsetArg); ok {
			return offset.Offset, nil
		}
	}
	return 0, fmt.Errorf("uk2: command has no O16 target")
}

func requireCondition(arguments []InstructionArg) (*Condition, error) {
	for i := range arguments {
		if condition, ok := arguments[i].(ConditionArg); ok {
			return &condition.Condition, nil
		}
	}
	return nil, fmt.Errorf("uk2: command has no condition")
}

func requireDirect(arguments []InstructionArg, index int) (Operand, error) {
	seen := 0
	for _, argument := range arguments {
		if direct, ok := argument.(DirectArg); ok {
			if seen == index {
				return direct.Operand, nil
			}
			seen++
		}
	}
	return nil, fmt.Errorf("uk2: command has no direct operand #%d", index)
}

func requireExpression(arguments []InstructionArg, index int) (*Expression, error) {
	if index < len(arguments) {
		if expression, ok := arguments[index].(ExpressionArg); ok {
			return &expression.Expression, nil
		}
	}
	return nil, fmt.Errorf("uk2: command argument #%d is not an expression", index)
}
