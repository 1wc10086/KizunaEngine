package runtime

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/vm"
)

// AddressOf returns the address an operand denotes (the engine's GetVarAdr).
// The operand's indirection bit is removed by BaseKind, so the same switch
// serves both the plain and indirect forms.
func (m *Machine) AddressOf(task *vm.Task, operand vm.Operand) (uint32, error) {
	if task == nil {
		return 0, fmt.Errorf("runtime: operand without a task")
	}
	switch operand.BaseKind() {
	case vm.OperandKindG:
		return gAddress(operand.Value), nil
	case vm.OperandKindCode:
		return vm.Add32(task.Base, uint32(operand.Value)), nil
	case vm.OperandKindS:
		return sAddress(operand.Value), nil
	case vm.OperandKindStack:
		return stackAddress(task.Slot, task.SP+operand.Value), nil
	case vm.OperandKindA:
		return aAddress(operand.Value), nil
	case vm.OperandKindF:
		return fAddress(task.Slot, operand.Value), nil
	case vm.OperandKindB:
		return bAddress(operand.Value), nil
	case vm.OperandKindName:
		return m.NamedAddress(task, operand.Text)
	default:
		return 0, fmt.Errorf("runtime: operand type %02X has no address", uint8(operand.Kind))
	}
}

// Value evaluates an operand (the engine's GetVar). Expression text is
// evaluated by calculate; a failure carries no address here and the scheduler
// attaches the instruction location when it wraps the error in a Fault.
func (m *Machine) Value(task *vm.Task, operand vm.Operand) (int32, error) {
	if operand.AddressOf {
		return int32(mustAddress(m.AddressOf(task, operand))), nil
	}
	var rel uint32
	if operand.Relative {
		rel = task.Base
	}
	switch operand.Kind {
	case vm.OperandKindCode: // 4: constant
		return int32(vm.Add32(uint32(operand.Value), rel)), nil
	case vm.OperandKindCode + 1: // 5: dword constant/address
		return m.ReadI32(vm.Add32(uint32(operand.Value), rel))
	case vm.OperandKindS: // 6: s byte
		value, err := m.space.ReadByte(sAddress(operand.Value))
		if err != nil {
			return 0, err
		}
		return int32(vm.Add32(uint32(value), rel)), nil
	case vm.OperandKindS + 1: // 7: byte through s
		pointer, err := m.space.ReadByte(sAddress(operand.Value))
		if err != nil {
			return 0, err
		}
		value, err := m.space.ReadByte(vm.Add32(uint32(pointer), rel))
		if err != nil {
			return 0, err
		}
		return int32(value), nil
	case vm.OperandKindString: // 0x10: a string's address
		return operand.Value, nil
	case vm.OperandKindExpression: // 0x11: expression text
		return m.calculate(task, operand.Text, operand.Value == 1)
	case vm.OperandKindName: // 0x12: named variable
		address, err := m.NamedAddress(task, operand.Text)
		if err != nil {
			return 0, err
		}
		// SCN tables can store a module offset in a named variable. Read that
		// variable first, then relocate its value (operand type 0x92).
		value, err := m.ReadI32(address)
		return value + int32(rel), err
	case vm.OperandKindNameIndirect: // 0x13: pointer in a named variable
		address, err := m.NamedAddress(task, operand.Text)
		if err != nil {
			return 0, err
		}
		pointer, err := m.ReadI32(address)
		if err != nil {
			return 0, err
		}
		return m.ReadI32(vm.Add32(uint32(pointer), rel))
	}
	address, err := m.AddressOf(task, operand)
	if err != nil {
		return 0, err
	}
	value, err := m.ReadI32(address)
	if err != nil {
		return 0, err
	}
	if operand.Kind&1 == 0 {
		return int32(vm.Add32(uint32(value), rel)), nil
	}
	return m.ReadI32(vm.Add32(uint32(value), rel))
}

// Store writes a value into an operand (the engine's SetVar). Constants and
// expression operands take nothing, exactly as ScnVm::Store.
func (m *Machine) Store(task *vm.Task, operand vm.Operand, value int32) error {
	var rel uint32
	if operand.Relative {
		rel = task.Base
	}
	switch operand.Kind {
	case vm.OperandKindCode, vm.OperandKindString, vm.OperandKindExpression:
		return nil
	case vm.OperandKindCode + 1: // 5
		return m.WriteU32(vm.Add32(uint32(operand.Value), rel), uint32(value))
	case vm.OperandKindS: // 6
		return m.space.WriteByte(sAddress(operand.Value), byte(value&1))
	case vm.OperandKindS + 1: // 7
		pointer, err := m.space.ReadByte(sAddress(operand.Value))
		if err != nil {
			return err
		}
		return m.space.WriteByte(vm.Add32(uint32(pointer), rel), byte(value&1))
	case vm.OperandKindName: // 0x12
		address, err := m.NamedAddress(task, operand.Text)
		if err != nil {
			return err
		}
		return m.WriteU32(address, uint32(value))
	case vm.OperandKindNameIndirect: // 0x13
		address, err := m.NamedAddress(task, operand.Text)
		if err != nil {
			return err
		}
		pointer, err := m.ReadI32(address)
		if err != nil {
			return err
		}
		return m.WriteU32(vm.Add32(uint32(pointer), rel), uint32(value))
	}
	address, err := m.AddressOf(task, operand)
	if err != nil {
		return err
	}
	if operand.Kind&1 == 0 {
		return m.WriteU32(address, uint32(value))
	}
	pointer, err := m.ReadI32(address)
	if err != nil {
		return err
	}
	return m.WriteU32(vm.Add32(uint32(pointer), rel), uint32(value))
}

// addressOfResult is Fun_00414E30's result form used by callmod: constants and
// dword operands give their value, other operands their address.
func (m *Machine) addressOfResult(task *vm.Task, operand vm.Operand) (uint32, error) {
	if operand.Kind == vm.OperandKindCode || operand.Kind == vm.OperandKindCode+1 {
		value, err := m.Value(task, operand)
		return uint32(value), err
	}
	return m.AddressOf(task, operand)
}

// mustAddress is deliberately narrow: callers that already checked the error
// use it where the operand form cannot fail (the address-of path).
func mustAddress(address uint32, err error) uint32 {
	if err != nil {
		return 0
	}
	return address
}

// argValue evaluates instruction argument index.
func (m *Machine) argValue(task *vm.Task, instruction *vm.Instruction, index int) (int32, error) {
	if index < 0 || index >= len(instruction.Args) {
		return 0, fmt.Errorf("runtime: opcode %04X lacks argument %d", instruction.Op, index)
	}
	return m.Value(task, instruction.Args[index])
}

// argStore stores into instruction argument index.
func (m *Machine) argStore(task *vm.Task, instruction *vm.Instruction, index int, value int32) error {
	if index < 0 || index >= len(instruction.Args) {
		return fmt.Errorf("runtime: opcode %04X lacks argument %d", instruction.Op, index)
	}
	return m.Store(task, instruction.Args[index], value)
}

// argAddress resolves instruction argument index as an address.
func (m *Machine) argAddress(task *vm.Task, instruction *vm.Instruction, index int) (uint32, error) {
	if index < 0 || index >= len(instruction.Args) {
		return 0, fmt.Errorf("runtime: opcode %04X lacks argument %d", instruction.Op, index)
	}
	return m.AddressOf(task, instruction.Args[index])
}
