package vm

import (
	"fmt"

	"kizuna/enginego/brand/softpal/script"
)

// readVar returns a general variable slot. A bad slot is a script bug that the
// original binary would read out of bounds of its bank; we report it so the
// fault is visible instead of silently returning garbage.
func (m *Machine) readVar(slot uint32) (int32, error) {
	if uint64(slot) >= uint64(len(m.Vars)) {
		return 0, fmt.Errorf("variable slot %d out of range", slot)
	}
	return m.Vars[slot], nil
}

func (m *Machine) writeVar(slot uint32, value int32) error {
	if uint64(slot) >= uint64(len(m.Vars)) {
		return fmt.Errorf("variable slot %d out of range", slot)
	}
	m.Vars[slot] = value
	return nil
}

// checkedMemIndex guards the user/system banks: the native code bounds the
// index and scripts rely on out-of-range accesses being harmless no-ops.
func checkedMemIndex(signed int32, length int) (int, bool) {
	if signed < 0 || int(signed) >= length {
		return 0, false
	}
	return int(signed), true
}

// evalOperand resolves an operand to a value.
func (m *Machine) evalOperand(op script.Operand) (int32, error) {
	switch op.Kind {
	case script.OperandImmediate, script.OperandLiteralSlot:
		return int32(op.Raw), nil
	case script.OperandVariableSlot:
		return m.readVar(uint32(op.Lo))
	case script.OperandStackSlot:
		if int(op.Lo) >= len(m.Stack) {
			return 0, fmt.Errorf("stack slot %d out of range (depth %d)", op.Lo, len(m.Stack))
		}
		return m.Stack[op.Lo], nil
	case script.OperandArgumentStack:
		depth := len(m.ArgumentStack)
		if op.Lo == 0 || int(op.Lo) > depth {
			return 0, fmt.Errorf("argument slot %d out of range (depth %d)", op.Lo, depth)
		}
		return m.ArgumentStack[depth-int(op.Lo)], nil
	case script.OperandArgumentBase:
		return m.ArgumentBase, nil
	case script.OperandUserMemoryViaVar:
		idx, err := m.readVar(uint32(op.Lo))
		if err != nil {
			return 0, err
		}
		if i, ok := checkedMemIndex(idx, len(m.UserMem)); ok {
			return m.UserMem[i], nil
		}
		return 0, nil
	case script.OperandSystemMemoryViaVar:
		idx, err := m.readVar(uint32(op.Lo))
		if err != nil {
			return 0, err
		}
		if i, ok := checkedMemIndex(idx, len(m.SystemMem)); ok {
			return m.SystemMem[i], nil
		}
		return 0, nil
	case script.OperandTempMemoryViaVar:
		base := int32(0)
		if op.Bank != 0 {
			base = int32(op.Bank) + m.ArgumentBase
		}
		value, err := m.readVar(uint32(op.Lo))
		if err != nil {
			return 0, err
		}
		idx := base + value
		if i, ok := checkedMemIndex(idx, len(m.TempMem)); ok {
			return m.TempMem[i], nil
		}
		return 0, nil
	case script.OperandMemDatDirect:
		return m.readMemDatWord(m.memDatWordIndex(int32(op.Bank), op.Lo)), nil
	case script.OperandMemDatIndirect:
		// Game.exe 0x42116b: mem[bank+4] holds a word whose bank bits select
		// the real bank; the variable slot stays the script's.
		header := int32(op.Bank) + 4
		if header < 0 {
			return 0, fmt.Errorf("memdat indirect bank %d out of range", op.Bank)
		}
		var loaded uint32
		if int(header) < len(m.MemDatWords) {
			loaded = uint32(m.MemDatWords[header])
		}
		return m.readMemDatWord(m.memDatWordIndex(int32((loaded>>16)&0x0FFF), op.Lo)), nil
	default:
		return 0, fmt.Errorf("unsupported operand read kind %d", op.Kind)
	}
}

// writeOperand stores a value through an operand.
func (m *Machine) writeOperand(op script.Operand, value int32) error {
	switch op.Kind {
	case script.OperandVariableSlot:
		return m.writeVar(uint32(op.Lo), value)
	case script.OperandStackSlot:
		if int(op.Lo) >= len(m.Stack) {
			return fmt.Errorf("stack slot %d out of range (depth %d)", op.Lo, len(m.Stack))
		}
		m.Stack[op.Lo] = value
		return nil
	case script.OperandArgumentBase:
		m.ArgumentBase = value
		return nil
	case script.OperandUserMemoryViaVar:
		idx, err := m.readVar(uint32(op.Lo))
		if err != nil {
			return err
		}
		if i, ok := checkedMemIndex(idx, len(m.UserMem)); ok {
			m.UserMem[i] = value
		}
		return nil
	case script.OperandSystemMemoryViaVar:
		idx, err := m.readVar(uint32(op.Lo))
		if err != nil {
			return err
		}
		if i, ok := checkedMemIndex(idx, len(m.SystemMem)); ok {
			m.SystemMem[i] = value
		}
		return nil
	case script.OperandTempMemoryViaVar:
		base := int32(0)
		if op.Bank != 0 {
			base = int32(op.Bank) + m.ArgumentBase
		}
		value2, err := m.readVar(uint32(op.Lo))
		if err != nil {
			return err
		}
		idx := base + value2
		if idx < 0 {
			return nil
		}
		// The native work bank is one flat region; large frames legally
		// address past the default size, so grow instead of dropping.
		if int(idx) >= len(m.TempMem) {
			grown := make([]int32, idx+1)
			copy(grown, m.TempMem)
			m.TempMem = grown
		}
		m.TempMem[idx] = value
		return nil
	case script.OperandMemDatDirect:
		m.writeMemDatWord(m.memDatWordIndex(int32(op.Bank), op.Lo), value)
		return nil
	case script.OperandMemDatIndirect:
		header := int32(op.Bank) + 4
		if header < 0 {
			return fmt.Errorf("memdat indirect bank %d out of range", op.Bank)
		}
		var loaded uint32
		if int(header) < len(m.MemDatWords) {
			loaded = uint32(m.MemDatWords[header])
		}
		m.writeMemDatWord(m.memDatWordIndex(int32((loaded>>16)&0x0FFF), op.Lo), value)
		return nil
	case script.OperandArgumentStack:
		depth := len(m.ArgumentStack)
		if op.Lo == 0 || int(op.Lo) > depth {
			return fmt.Errorf("argument slot %d out of range (depth %d)", op.Lo, depth)
		}
		m.ArgumentStack[depth-int(op.Lo)] = value
		return nil
	case script.OperandImmediate, script.OperandLiteralSlot:
		// Writing an immediate goes to a scratch slot in the original; the
		// value is discarded, so doing nothing is exact.
		return nil
	default:
		return fmt.Errorf("unsupported operand write kind %d", op.Kind)
	}
}

// memDatWordIndex mirrors mem_dat_word_index_parts: the pointer is
// 4*(bank + vars[lo]) + 16, and the "+4 words" skips the 16-byte header.
func (m *Machine) memDatWordIndex(bank int32, varSlot uint16) int {
	varValue, _ := m.readVar(uint32(varSlot))
	signed := bank + varValue + 4
	if signed < 0 {
		return 0
	}
	return int(signed)
}

func (m *Machine) readMemDatWord(index int) int32 {
	if index < 0 || index >= len(m.MemDatWords) {
		return 0
	}
	return m.MemDatWords[index]
}

// writeMemDatWord grows the shadow like the original writable mapping.
func (m *Machine) writeMemDatWord(index int, value int32) {
	if index < 0 {
		return
	}
	if index >= len(m.MemDatWords) {
		grown := make([]int32, index+1)
		copy(grown, m.MemDatWords)
		m.MemDatWords = grown
	}
	m.MemDatWords[index] = value
}
