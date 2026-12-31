package vm

import (
	"kizuna/enginego/brand/softpal/script"
)

// step executes exactly one instruction. It returns a wait when the
// instruction parked the script on a host-owned condition.
func (m *Machine) step(a *Assets) (StepResult, Wait) {
	if !m.inThread && m.finishHistoryReplay(a) {
		return StepContinue, Wait{}
	}
	insnPC := m.PC
	word, err := m.fetchU32(a)
	if err != nil {
		m.Faultf("%v", err)
		return StepBlocked, Wait{}
	}
	opcode := uint16(word & 0xFFFF)
	// Every valid instruction word carries 0x0001 in its high half; the VM
	// rejects anything else rather than guessing an instruction length.
	if uint16(word>>16) != 1 {
		m.Faultf("invalid instruction word 0x%08X at pc=0x%08X", word, insnPC)
		return StepBlocked, Wait{}
	}

	switch {
	case opcode == 1: // mov
		dst, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		src, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		value, err := m.evalOperand(src)
		if err != nil {
			return m.fault(err)
		}
		if err := m.writeOperand(dst, value); err != nil {
			return m.fault(err)
		}

	case opcode >= 2 && opcode <= 8, opcode >= 12 && opcode <= 19, opcode == 26, opcode == 27, opcode == 28:
		dst, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		src, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		lhs, err := m.evalOperand(dst)
		if err != nil {
			return m.fault(err)
		}
		rhs, err := m.evalOperand(src)
		if err != nil {
			return m.fault(err)
		}
		value, err := evalBinary(opcode, lhs, rhs)
		if err != nil {
			return m.fault(err)
		}
		if err := m.writeOperand(dst, value); err != nil {
			return m.fault(err)
		}

	case opcode == 9: // jmp_point
		op, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		pointID, err := m.evalOperand(op)
		if err != nil {
			return m.fault(err)
		}
		if err := m.jumpPoint(a, uint32(pointID)); err != nil {
			return m.fault(err)
		}

	case opcode == 10: // jf_point
		pointID, err := m.fetchU32(a)
		if err != nil {
			return m.fault(err)
		}
		cond, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		value, err := m.evalOperand(cond)
		if err != nil {
			return m.fault(err)
		}
		if value == 0 {
			if err := m.jumpPoint(a, pointID); err != nil {
				return m.fault(err)
			}
		}

	case opcode == 11: // gosub_point
		var pointID uint32
		if m.Registered {
			op, err := m.fetchOperand(a)
			if err != nil {
				return m.fault(err)
			}
			value, err := m.evalOperand(op)
			if err != nil {
				return m.fault(err)
			}
			pointID = uint32(value)
		} else {
			pointID, err = m.fetchU32(a)
			if err != nil {
				return m.fault(err)
			}
		}
		m.CallStack = append(m.CallStack, m.PC)
		if err := m.jumpPoint(a, pointID); err != nil {
			return m.fault(err)
		}

	case opcode == 20: // lnot_slot
		raw, err := m.fetchU32(a)
		if err != nil {
			return m.fault(err)
		}
		slot := raw & 0xFFFF
		value, err := m.readVar(slot)
		if err != nil {
			return m.fault(err)
		}
		next := int32(1)
		if value != 0 {
			next = 0
		}
		if err := m.writeVar(slot, next); err != nil {
			return m.fault(err)
		}

	case opcode == 21: // end
		m.Status = Status{Kind: StatusHalted, PC: m.PC}
		return StepBlocked, Wait{}

	case opcode == 22: // nop

	case opcode == 23, m.primaryExtcall(opcode) != nil:
		var raw, dstSlotRaw uint32
		if opcode == 23 {
			raw, err = m.fetchU32(a)
			if err != nil {
				return m.fault(err)
			}
			dstSlotRaw, err = m.fetchU32(a)
			if err != nil {
				return m.fault(err)
			}
			m.ExtcallInstrSize = 12
		} else {
			key := m.primaryExtcall(opcode)
			raw = uint32(key.category)<<16 | uint32(key.index)
			m.ExtcallInstrSize = 4
		}
		key := extKey{category: uint16(raw >> 16), index: uint16(raw)}
		writesDestination := opcode == 23 && scriptExtName(key) != "msp_wait"
		name := scriptExtName(key)
		pop, hasPop := script.ExtPopCount(key.category, key.index)
		if a.Registered || script.SharedExtension(key.category, key.index) {
			if sig, exists := script.RegisteredExtSignature(key.category, key.index); exists {
				name, pop, hasPop = sig.Name, sig.PopCount, true
				writesDestination = writesDestination && !sig.Void
			}
		}
		m.ExtcallDstRaw = dstSlotRaw
		if key.category == 2 && key.index == 2 {
			// Every ADV text command checkpoints the save resume PC; the
			// session layer reads this through LastTextPC.
			m.Text.LastTextPC = insnPC
		}
		out := m.dispatchExt(key, a)
		switch out.kind {
		case outContinue:
		case outYield:
			if writesDestination && out.hasValue {
				_ = m.writeVar(dstSlotRaw, out.value)
			}
			return StepBlocked, Wait{}
		case outValue:
			if writesDestination {
				_ = m.writeVar(dstSlotRaw, out.value)
			}
		case outWait:
			m.advWait = key.category == 2 && key.index == 2 && out.wait.IsClickWait()
			if writesDestination {
				_ = m.writeVar(dstSlotRaw, out.value)
			}
			m.Status = Status{Kind: out.wait.IsClickWaitStatus(), PC: m.PC}
			m.pushEvent(FrameEvent{Kind: EventWaitEmitted, PC: insnPC, Wait: out.wait})
			return StepBlockedWithWait, out.wait
		case outSkip:
			if hasPop {
				m.popArgs(int(pop))
			}
			m.pushEvent(FrameEvent{Kind: EventExtCallSkipped, PC: insnPC, Category: key.category, Index: key.index, Name: name})
			if writesDestination {
				_ = m.writeVar(dstSlotRaw, 0)
			}
		case outBlock:
			m.pushEvent(FrameEvent{Kind: EventUnsupportedExt, PC: insnPC, Category: key.category, Index: key.index, Name: name})
			m.Status = Status{
				Kind: StatusUnsupportedExtCall, PC: insnPC,
				Category: key.category, Index: key.index, Name: name, DstSlot: dstSlotRaw,
			}
			return StepBlocked, Wait{}
		}

	case opcode == 24: // ret
		if len(m.CallStack) == 0 {
			if m.inThread {
				m.Status = Status{Kind: StatusHalted, PC: insnPC}
			} else {
				m.Faultf("return stack underflow at pc=0x%08X", insnPC)
			}
			return StepBlocked, Wait{}
		}
		m.PC = m.CallStack[len(m.CallStack)-1]
		m.CallStack = m.CallStack[:len(m.CallStack)-1]

	case opcode == 25: // reset_adv
		m.resetAdv()

	case opcode == 29: // neg_slot
		raw, err := m.fetchU32(a)
		if err != nil {
			return m.fault(err)
		}
		slot := raw & 0xFFFF
		value, err := m.readVar(slot)
		if err != nil {
			return m.fault(err)
		}
		if err := m.writeVar(slot, -value); err != nil {
			return m.fault(err)
		}

	case opcode == 30: // pop
		dst, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		if len(m.Stack) == 0 {
			m.Faultf("stack underflow at pc=0x%08X", insnPC)
			return StepBlocked, Wait{}
		}
		value := m.Stack[len(m.Stack)-1]
		m.Stack = m.Stack[:len(m.Stack)-1]
		if err := m.writeOperand(dst, value); err != nil {
			return m.fault(err)
		}

	case opcode == 31: // push
		src, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		value, err := m.evalOperand(src)
		if err != nil {
			return m.fault(err)
		}
		if err := m.pushStack(value, insnPC); err != nil {
			return m.fault(err)
		}

	case opcode == 32: // pack_args
		countOp, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		count, err := m.evalOperand(countOp)
		if err != nil {
			return m.fault(err)
		}
		if err := m.packArgs(count, insnPC); err != nil {
			return m.fault(err)
		}

	case opcode == 33: // drop_args
		countOp, err := m.fetchOperand(a)
		if err != nil {
			return m.fault(err)
		}
		count, err := m.evalOperand(countOp)
		if err != nil {
			return m.fault(err)
		}
		if err := m.dropArgs(count, insnPC); err != nil {
			return m.fault(err)
		}


	default:
		name := ""
		if meta, ok := script.PrimaryOpcodeMeta(opcode); ok {
			name = meta.Name
		}
		m.pushEvent(FrameEvent{Kind: EventUnsupportedCmd, PC: insnPC, Opcode: opcode, Name: name})
		m.Status = Status{Kind: StatusUnsupportedCommand, PC: insnPC, Opcode: opcode, Name: name}
		return StepBlocked, Wait{}
	}

	m.Status = Status{Kind: StatusRunning, PC: m.PC}
	if m.Save.DropCheckpoint || m.Save.CaptureCheckpoint {
		drop := m.Save.DropCheckpoint
		m.Save.DropCheckpoint, m.Save.CaptureCheckpoint = false, false
		if a.SaveCheckpoint != nil {
			a.SaveCheckpoint(m, drop)
		}
	}

	return StepContinue, Wait{}
}

// fault turns a Go error into a faulted status.
func (m *Machine) fault(err error) (StepResult, Wait) {
	m.Faultf("%v", err)
	return StepBlocked, Wait{}
}

// primaryExtcall resolves the profile-specific alias table.
func (m *Machine) primaryExtcall(opcode uint16) *extKey {
	table := primaryAlias
	if m.Registered {
		table = registeredPrimaryAlias
	}
	if key, ok := table[opcode]; ok {
		return &key
	}
	return nil
}

// fetchU32 reads one little-endian word and advances the PC.
func (m *Machine) fetchU32(a *Assets) (uint32, error) {
	bytes := a.Script.Bytes()
	if uint64(m.PC)+4 > uint64(len(bytes)) {
		return 0, errReadOutOfBounds(m.PC, len(bytes))
	}
	pc := int(m.PC)
	value := uint32(bytes[pc]) | uint32(bytes[pc+1])<<8 | uint32(bytes[pc+2])<<16 | uint32(bytes[pc+3])<<24
	m.PC += 4
	return value, nil
}

// fetchOperand reads and decodes one operand word.
func (m *Machine) fetchOperand(a *Assets) (script.Operand, error) {
	raw, err := m.fetchU32(a)
	if err != nil {
		return script.Operand{}, err
	}
	return script.DecodeOperand(raw), nil
}

// jumpPoint resolves a point id and moves the PC.
func (m *Machine) jumpPoint(a *Assets, pointID uint32) error {
	pc, ok, err := a.Points.ResolveTargetPC(pointID)
	if err != nil {
		return err
	}
	if ok {
		m.PC = pc
	}
	return nil
}

// evalBinary applies one arithmetic/logic opcode.
func evalBinary(opcode uint16, lhs, rhs int32) (int32, error) {
	switch opcode {
	case 2:
		return lhs + rhs, nil
	case 3:
		return lhs - rhs, nil
	case 4:
		return lhs * rhs, nil
	case 5:
		if rhs == 0 {
			return 0, errDivideByZero()
		}
		return lhs / rhs, nil
	case 6:
		return lhs & rhs, nil
	case 7:
		return lhs | rhs, nil
	case 8:
		return lhs ^ rhs, nil
	case 12:
		return boolToI32(lhs == rhs), nil
	case 13:
		return boolToI32(lhs != rhs), nil
	case 14:
		return boolToI32(lhs <= rhs), nil
	case 15:
		return boolToI32(lhs >= rhs), nil
	case 16:
		return boolToI32(lhs < rhs), nil
	case 17:
		return boolToI32(lhs > rhs), nil
	case 18:
		return boolToI32(lhs != 0 || rhs != 0), nil
	case 19:
		return boolToI32(lhs != 0 && rhs != 0), nil
	case 26:
		if rhs == 0 {
			return 0, errDivideByZero()
		}
		return lhs % rhs, nil
	case 27:
		return lhs << (uint32(rhs) & 31), nil
	case 28:
		return int32(uint32(lhs) >> (uint32(rhs) & 31)), nil
	default:
		return 0, errUnsupportedInternalOpcode(opcode)
	}
}

func boolToI32(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// pushStack pushes a value with the native stack limit.
func (m *Machine) pushStack(value int32, pc uint32) error {
	if len(m.Stack) >= defaultStackLimit {
		return errStackOverflow(pc, defaultStackLimit)
	}
	m.Stack = append(m.Stack, value)
	return nil
}

// packArgs ports VmOpc_PackArgs: pop count values top-first into the argument
// array, then push the new argument top. arg_stack[-1] therefore addresses the
// first source argument.
func (m *Machine) packArgs(count int32, pc uint32) error {
	if count < 0 {
		return errNegativeCount(pc, count)
	}
	if int(count) > len(m.Stack) {
		return errStackUnderflow(pc)
	}
	packed := make([]int32, 0, count)
	for i := int32(0); i < count; i++ {
		value := m.Stack[len(m.Stack)-1]
		m.Stack = m.Stack[:len(m.Stack)-1]
		packed = append(packed, value)
	}
	newTop := len(m.ArgumentStack) + len(packed)
	m.ArgumentStack = append(m.ArgumentStack, packed...)
	return m.pushStack(int32(newTop), pc)
}

// dropArgs ports VmOpc_DropArgs, including the value-stack marker pop that
// keeps nested helper frames from leaking.
func (m *Machine) dropArgs(count int32, pc uint32) error {
	if count < 0 {
		return errNegativeCount(pc, count)
	}
	if int(count) > len(m.ArgumentStack) {
		return errArgumentStackUnderflow(pc)
	}
	m.ArgumentStack = m.ArgumentStack[:len(m.ArgumentStack)-int(count)]
	if len(m.Stack) == 0 {
		return errStackUnderflow(pc)
	}
	m.Stack = m.Stack[:len(m.Stack)-1]
	return nil
}
