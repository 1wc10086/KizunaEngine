package script

import "fmt"

// OperandKind is the high nibble tag of an encoded 32-bit operand.
//
// The VM's memory model is a single flat 32-bit word space addressed through
// different banks; the tag selects how the low bits are resolved. Keeping the
// numeric tags identical to the original binary is required because scripts
// embed raw operand words.
type OperandKind uint8

const (
	OperandImmediate OperandKind = iota
	OperandUserMemoryViaVar
	OperandSystemMemoryViaVar
	OperandStackSlot
	OperandVariableSlot
	OperandTempMemoryViaVar
	OperandMemDatDirect
	OperandMemDatIndirect
	OperandArgumentStack
	OperandArgumentBase
	OperandLiteralSlot
)

// Operand is one decoded operand word.
type Operand struct {
	Raw  uint32
	Kind OperandKind
	// Lo is the low 16 bits: a variable slot, stack slot or immediate payload.
	Lo uint16
	// Bank is bits 16..27 for the memory-addressed kinds.
	Bank uint16
}

// DecodeOperand splits a raw word into its tag, bank and low half.
func DecodeOperand(raw uint32) Operand {
	lo := uint16(raw & 0xFFFF)
	bank := uint16((raw >> 16) & 0x0FFF)
	var kind OperandKind
	switch raw & 0xF000_0000 {
	case 0x0000_0000:
		kind = OperandImmediate
	case 0x1000_0000:
		kind = OperandUserMemoryViaVar
	case 0x2000_0000:
		kind = OperandSystemMemoryViaVar
	case 0x3000_0000:
		kind = OperandStackSlot
	case 0x4000_0000:
		kind = OperandVariableSlot
	case 0x5000_0000:
		kind = OperandTempMemoryViaVar
	case 0x6000_0000:
		kind = OperandMemDatDirect
	case 0x7000_0000:
		kind = OperandMemDatIndirect
	case 0x8000_0000:
		kind = OperandArgumentStack
	case 0x9000_0000:
		kind = OperandArgumentBase
	default:
		// Tags 0xA..0xF are reserved; the original treats them as plain
		// literals, and so do we.
		kind = OperandLiteralSlot
	}
	return Operand{Raw: raw, Kind: kind, Lo: lo, Bank: bank}
}

// SignedImmediate reinterprets the raw word as a signed 32-bit value.
func (o Operand) SignedImmediate() int32 { return int32(o.Raw) }

func (o Operand) String() string {
	switch o.Kind {
	case OperandImmediate:
		return fmt.Sprintf("imm(%d)", o.SignedImmediate())
	case OperandUserMemoryViaVar:
		return fmt.Sprintf("mem_user[var[%d]] raw=0x%08X", o.Lo, o.Raw)
	case OperandSystemMemoryViaVar:
		return fmt.Sprintf("mem_system[var[%d]] raw=0x%08X", o.Lo, o.Raw)
	case OperandStackSlot:
		return fmt.Sprintf("stack[%d]", o.Lo)
	case OperandVariableSlot:
		return fmt.Sprintf("var[%d]", o.Lo)
	case OperandTempMemoryViaVar:
		return fmt.Sprintf("mem_temp[var[%d]+base+%d] raw=0x%08X", o.Lo, o.Bank, o.Raw)
	case OperandMemDatDirect:
		return fmt.Sprintf("memdat[var[%d]+%d] raw=0x%08X", o.Lo, o.Bank, o.Raw)
	case OperandMemDatIndirect:
		ptr := (o.Raw >> 14) & 0x3FFC
		return fmt.Sprintf("memdat_indirect[var[%d]+ptr@0x%X] raw=0x%08X", o.Lo, ptr, o.Raw)
	case OperandArgumentStack:
		return fmt.Sprintf("arg_stack[-%d] raw=0x%08X", o.Lo, o.Raw)
	case OperandArgumentBase:
		return fmt.Sprintf("arg_base raw=0x%08X", o.Raw)
	default:
		return fmt.Sprintf("literal_slot(0x%08X)", o.Raw)
	}
}
