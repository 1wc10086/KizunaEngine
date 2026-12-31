package runtime

import (
	"bytes"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"time"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
)

// push pushes one dword onto the slot's 1000-dword stack. SP starts at 1000
// and a push moves it down, exactly as ScnVm::Push.
func (m *Machine) push(task *vm.Task, value int32) error {
	if task.SP <= 0 {
		return fmt.Errorf("runtime: not enough stack area")
	}
	task.SP--
	return m.WriteU32(stackAddress(task.Slot, task.SP), uint32(value))
}

// pop pops one dword. SP may not exceed StackSize.
func (m *Machine) pop(task *vm.Task) (int32, error) {
	if task.SP >= vm.StackSize {
		return 0, fmt.Errorf("runtime: not stack data")
	}
	value, err := m.ReadI32(stackAddress(task.Slot, task.SP))
	if err != nil {
		return 0, err
	}
	task.SP++
	return value, nil
}

func (m *Machine) registerCore() {
	// ---- Tasks and modules ----

	// 0000 end v: stop the task; a non-zero value quits the game.
	m.handlers.registerBase(0x0000, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		task.Flags = 0
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		task.ExitCode = value
		if value != 0 {
			return StatusQuit, nil
		}
		return StatusOK, nil
	})
	// 0001 loadmod slot, file: load and run.
	m.handlers.registerBase(0x0001, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		fileAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		file, err := m.ReadString(uint32(fileAddress))
		if err != nil {
			return StatusScriptError, err
		}
		slot := int(slotValue)
		if slot < 0 || slot >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("%w: loadmod slot %d is outside [0,%d)", ErrFatal, slot, vm.SlotCount)
		}
		if err := m.LoadModule(slot, file, true); err != nil {
			// Native throws on a failed load (ScnVm.Core 0001); surfacing
			// it beats passing over with the slot unleaded.
			return StatusScriptError, fmt.Errorf("%w: %w", ErrFatal, err)
		}
		m.LeaveScopes(slot, -1)
		return StatusOK, nil
	})
	// 0002 slot, file: load without running.
	m.handlers.registerBase(0x0002, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		fileAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		file, err := m.ReadString(uint32(fileAddress))
		if err != nil {
			return StatusScriptError, err
		}
		slot := int(slotValue)
		if slot < 0 || slot >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("%w: load slot %d is outside [0,%d)", ErrFatal, slot, vm.SlotCount)
		}
		if err := m.LoadModule(slot, file, false); err != nil {
			return StatusScriptError, fmt.Errorf("%w: %w", ErrFatal, err)
		}
		return StatusOK, nil
	})
	// 0009 slot: reset the slot's stack and named variables.
	m.handlers.registerBase(0x0009, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slot, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slot >= 0 && slot < vm.SlotCount {
			m.tasks.Slots[slot].SP = vm.StackSize
			m.LeaveScopes(int(slot), -1)
		}
		return StatusOK, nil
	})
	// 000C id, label: slot id runs the label of this module. A negative id
	// marks an absolute address and makes the slot an independent module.
	m.handlers.registerBase(0x000C, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		raw, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		target, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		id := raw & 0x7FFFFFFF
		if id < 0 || id >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 000C slot %d is outside [0,%d)", id, vm.SlotCount)
		}
		slot := &m.tasks.Slots[id]
		slot.Loaded = raw < 0
		slot.SP = vm.StackSize
		slot.Flags = 0
		slot.Entry = uint32(target)
		slot.PC = uint32(target)
		if raw < 0 {
			slot.CodeBase = uint32(target)
			slot.Base = uint32(target)
			slot.Parent = -1
		} else {
			slot.CodeBase = task.Base
			slot.Base = task.Base
			slot.Parent = int32(task.Slot)
		}
		return StatusOK, nil
	})
	// 000D slot: start the slot as a task from its entry.
	m.handlers.registerBase(0x000D, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 000D slot %d", slotValue)
		}
		slot := &m.tasks.Slots[slotValue]
		slot.PC = slot.Entry
		slot.SP = vm.StackSize
		slot.Flags = vm.FlagRunning
		return StatusOK, nil
	})
	// 0016 thread, slot, priority: here a task like the others, because the
	// scripts synchronise it with 0012.
	m.handlers.registerBase(0x0016, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if _, err := m.argValue(task, instruction, 0); err != nil {
			return StatusScriptError, err
		}
		slotValue, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		if _, err := m.argValue(task, instruction, 2); err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 0016 slot %d", slotValue)
		}
		slot := &m.tasks.Slots[slotValue]
		slot.PC = slot.Entry
		slot.SP = vm.StackSize
		slot.Flags = vm.FlagRunning
		return StatusOK, nil
	})
	// 0012 slot, v: v = the slot's flags.
	m.handlers.registerBase(0x0012, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 0012 slot %d", slotValue)
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(m.tasks.Slots[slotValue].Flags)))
	})
	// 000F slot: stop the task and let the module go.
	m.handlers.registerBase(0x000F, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 000F slot %d", slotValue)
		}
		slot := &m.tasks.Slots[slotValue]
		slot.Flags = 0
		slot.Loaded = false
		return StatusOK, nil
	})
	// 000E slot: stop the slot at its current PC.
	m.handlers.registerBase(0x000E, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue > 256 {
			return StatusScriptError, fmt.Errorf("runtime: 000E slot %d", slotValue)
		}
		m.tasks.Slots[slotValue].Flags = 0
		return StatusOK, nil
	})
	// 0011 slot (v2.37): let a stopped slot go on from its PC.
	m.handlers.registerBase(0x0011, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue > 256 {
			return StatusScriptError, fmt.Errorf("runtime: 0011 slot %d", slotValue)
		}
		slot := &m.tasks.Slots[slotValue]
		if slot.CodeBase == 0 {
			return StatusScriptError, fmt.Errorf("runtime: 0011 slot %d has no code", slotValue)
		}
		slot.Flags = vm.FlagRunning
		return StatusOK, nil
	})
	// 001E / 001F: set / clear task flag 4.
	m.handlers.registerBase(0x001E, func(m *Machine, task *vm.Task, _ *vm.Instruction) (Status, error) {
		task.Flags |= 4
		return StatusOK, nil
	})
	m.handlers.registerBase(0x001F, func(m *Machine, task *vm.Task, _ *vm.Instruction) (Status, error) {
		task.Flags &^= 4
		return StatusOK, nil
	})
	// 000A n: the engine's task limit, which scripts do not read back.
	m.handlers.registerBase(0x000A, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		_, err := m.argValue(task, instruction, 0)
		return statusFromError(err)
	})
	// D382 / AA82: engine switches set to their own opcode number.
	m.handlers.registerBase(0xD382, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.switchD382 = 0xD382
		return StatusOK, nil
	})
	m.handlers.registerBase(0xAA82, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.fileWritesEnabled = true
		return StatusOK, nil
	})
	// 078B v: script errors reported (v != 0) or passed over.
	m.handlers.registerBase(0x078B, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.scriptErrorReports = value
		return StatusOK, nil
	})
	// 0048: two engine globals take the opcode number.
	m.handlers.registerBase(0x0048, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.global13B5198 = 0x48
		m.global13B519C = 0x48
		return StatusOK, nil
	})
	// 0034: yield for the next round/frame.
	m.handlers.registerBase(0x0034, func(*Machine, *vm.Task, *vm.Instruction) (Status, error) {
		return StatusOK, nil
	})
	// 0032 / 0033: stop / start yielding after every instruction.
	m.handlers.registerBase(0x0032, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.yieldEvery = false
		return StatusOK, nil
	})
	m.handlers.registerBase(0x0033, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.yieldEvery = true
		return StatusOK, nil
	})
	// 02EE mode: push a flag (task flag 4, the yield flag, or 0).
	m.handlers.registerBase(0x02EE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		mode, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		var value int32
		switch mode {
		case 0:
			value = int32(task.Flags & 4)
		case 1:
			if m.yieldEvery {
				value = 1
			}
		}
		return statusFromError(m.push(task, value))
	})
	// 02EF mode: pop what 02EE pushed and restore it.
	m.handlers.registerBase(0x02EF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		saved, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		mode, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		switch mode {
		case 0:
			task.Flags |= vm.TaskFlags(uint32(saved) & 0xFFFFFFFF)
		case 1:
			m.yieldEvery = saved != 0
		}
		return StatusOK, nil
	})

	// ---- Branches ----

	// 01F4 / 01FE / 01FF: unsigned / signed / float conditional branch.
	m.handlers.registerBase(0x01F4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.evalIf(task, instruction, 0))
	})
	m.handlers.registerBase(0x01FE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.evalIf(task, instruction, 1))
	})
	m.handlers.registerBase(0x01FF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.evalIf(task, instruction, 2))
	})
	// 0258 label: absolute jump.
	m.handlers.registerBase(0x0258, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		target, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		task.PC = uint32(target)
		return StatusOK, nil
	})
	// 0259 index: switch table jump, falling back to the first raw value.
	m.handlers.registerBase(0x0259, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if index >= 0 && int(index) < len(instruction.Targets) {
			task.PC = vm.Add32(task.Base, instruction.Targets[index])
			return StatusOK, nil
		}
		if len(instruction.Raw) == 0 {
			return StatusScriptError, fmt.Errorf("runtime: 0259 has no fallback target")
		}
		task.PC = vm.Add32(task.Base, uint32(instruction.Raw[0]))
		return StatusOK, nil
	})
	// 0208 v: remember the case value.
	m.handlers.registerBase(0x0208, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.caseValue = value
		return StatusOK, nil
	})
	// 0209: jump to the case target when the remembered value is in the table.
	m.handlers.registerBase(0x0209, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Raw) < 2 {
			return StatusScriptError, fmt.Errorf("runtime: 0209 lacks targets")
		}
		hit := false
		for _, candidate := range instruction.CaseValues {
			if candidate == m.caseValue {
				hit = true
				break
			}
		}
		target := instruction.Raw[1]
		if hit {
			target = instruction.Raw[0]
		}
		task.PC = vm.Add32(task.Base, uint32(target))
		return StatusOK, nil
	})
	// 0212 offset, n: the loop counter at module + offset - 8 = n.
	m.handlers.registerBase(0x0212, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Raw) < 1 {
			return StatusScriptError, fmt.Errorf("runtime: 0212 lacks offset")
		}
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		address := vm.Add32(task.Base, uint32(instruction.Raw[0])-8)
		return statusFromError(m.WriteU32(address, uint32(value)))
	})
	// 0213 counter, target: decrement at Address+2 and jump back while non-zero.
	m.handlers.registerBase(0x0213, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		counter := vm.Add32(instruction.Address, 2)
		value, err := m.ReadI32(counter)
		if err != nil {
			return StatusScriptError, err
		}
		value--
		if err := m.WriteU32(counter, uint32(value)); err != nil {
			return StatusScriptError, err
		}
		if value != 0 {
			target, err := m.ReadU32(vm.Add32(counter, 4))
			if err != nil {
				return StatusScriptError, err
			}
			task.PC = vm.Add32(task.Base, target)
		}
		return StatusOK, nil
	})

	// ---- Calls ----

	// 0262 label: call a label of this module.
	m.handlers.registerBase(0x0262, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		target, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if err := m.push(task, int32(task.Base)); err != nil {
			return StatusScriptError, err
		}
		if err := m.push(task, int32(task.PC)); err != nil {
			return StatusScriptError, err
		}
		task.PC = uint32(target)
		return StatusOK, nil
	})
	// 0267 slot: gosub to a slot's code.
	m.handlers.registerBase(0x0267, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue < 0 || slotValue >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 0267 slot %d", slotValue)
		}
		slot := &m.tasks.Slots[slotValue]
		if slot.CodeBase == 0 {
			return StatusScriptError, fmt.Errorf("runtime: 0267 slot %d has no code", slotValue)
		}
		if err := m.push(task, int32(task.Base)); err != nil {
			return StatusScriptError, err
		}
		if err := m.push(task, int32(task.PC)); err != nil {
			return StatusScriptError, err
		}
		task.Base = slot.CodeBase
		task.PC = slot.Entry
		return StatusOK, nil
	})
	// 026C: return.
	m.handlers.registerBase(0x026C, func(m *Machine, task *vm.Task, _ *vm.Instruction) (Status, error) {
		pc, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		base, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		task.PC = uint32(pc)
		task.Base = uint32(base)
		return StatusOK, nil
	})
	// 026D n: return and drop n stack values.
	m.handlers.registerBase(0x026D, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		pc, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		base, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		drop, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		task.SP += drop
		task.PC = uint32(pc)
		task.Base = uint32(base)
		return StatusOK, nil
	})
	// 0283 result, slot, #n args / 0281 result, label, #n args.
	m.handlers.registerBase(0x0283, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.callWithArguments(task, instruction, true))
	})
	m.handlers.registerBase(0x0281, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.callWithArguments(task, instruction, false))
	})
	// 0280 #n vars: the called code takes its arguments from the frame.
	m.handlers.registerBase(0x0280, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		for k := 0; k < len(instruction.Args); k++ {
			index := task.FrameTop - int32(k) - 2
			if index < 0 || index >= int32(len(task.Frames)) {
				return StatusScriptError, fmt.Errorf("runtime: callmod frame underflow")
			}
			value := task.Frames[index]
			if err := m.Store(task, instruction.Args[k], int32(value)); err != nil {
				return StatusScriptError, err
			}
		}
		return StatusOK, nil
	})
	// 0285 v: return v to the caller's result variable.
	m.handlers.registerBase(0x0285, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		var count int32
		if task.FrameTop > 0 {
			count = int32(task.Frames[task.FrameTop-1])
		}
		task.FrameTop -= count + 2
		if task.FrameTop < 0 {
			task.FrameTop = 0
		}
		result := task.Frames[task.FrameTop]
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if result != 0 {
			if err := m.WriteU32(uint32(result), uint32(value)); err != nil {
				return StatusScriptError, err
			}
		}
		pc, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		base, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		task.PC = uint32(pc)
		task.Base = uint32(base)
		return StatusOK, nil
	})

	// ---- Stack and declarations ----

	m.handlers.registerBase(0x02F8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.push(task, value))
	})
	m.handlers.registerBase(0x02F9, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.pop(task)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, value))
	})
	m.handlers.registerBase(0x0316, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		task.SP -= value
		return StatusOK, nil
	})
	m.handlers.registerBase(0x0317, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		task.SP += value
		return StatusOK, nil
	})
	// 03CF local #n names: push a scope; #0 leaves the innermost one.
	m.handlers.registerBase(0x03CF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) == 0 {
			m.LeaveScopes(task.Slot, 1)
			return StatusOK, nil
		}
		var scope *namedScope
		if len(m.freeScopes) > 0 {
			scope = m.freeScopes[len(m.freeScopes)-1]
			m.freeScopes = m.freeScopes[:len(m.freeScopes)-1]
		} else {
			scope = newNamedScope()
		}
		for _, operand := range instruction.Args {
			name, count, err := m.Declared(task, operand.Text)
			if err != nil {
				return StatusScriptError, err
			}
			address, err := m.AllocateNamed(count)
			if err != nil {
				return StatusScriptError, err
			}
			scope.vars[name] = namedVar{Address: address, Count: count}
		}
		m.scopes[task.Slot] = append(m.scopes[task.Slot], scope)
		return StatusOK, nil
	})
	// 03CE global #n names.
	m.handlers.registerBase(0x03CE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		for _, operand := range instruction.Args {
			name, count, err := m.Declared(task, operand.Text)
			if err != nil {
				return StatusScriptError, err
			}
			if _, ok := m.globals[name]; !ok {
				address, err := m.AllocateNamed(count)
				if err != nil {
					return StatusScriptError, err
				}
				m.globals[name] = namedVar{Address: address, Count: count}
			}
		}
		return StatusOK, nil
	})
	// 03D0 slot, n: leave n scopes (-1 all) of a slot (-1 every slot).
	m.handlers.registerBase(0x03D0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		count, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		if slotValue == -1 {
			for slot := 0; slot < vm.SlotCount; slot++ {
				m.LeaveScopes(slot, count)
			}
			return StatusOK, nil
		}
		if slotValue < 0 || slotValue >= vm.SlotCount {
			return StatusScriptError, fmt.Errorf("runtime: 03D0 slot %d", slotValue)
		}
		m.LeaveScopes(int(slotValue), count)
		return StatusOK, nil
	})

	// ---- Arithmetic (second operand is the destination) ----

	m.handlers.registerBase(0x038E, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, value))
	})
	m.handlers.registerBase(0x038F, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argAddress(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(address)))
	})
	m.handlers.registerBase(0x0391, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, value+1))
	})
	m.handlers.registerBase(0x0392, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, value-1))
	})
	m.handlers.registerBase(0x0393, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) { return b + a, nil }))
	})
	m.handlers.registerBase(0x0394, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) { return b - a, nil }))
	})
	m.handlers.registerBase(0x0396, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) { return b & a, nil }))
	})
	m.handlers.registerBase(0x0397, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) { return b | a, nil }))
	})
	m.handlers.registerBase(0x0398, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) { return b ^ a, nil }))
	})
	m.handlers.registerBase(0x039A, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) {
			return int32(uint32(b) >> (uint32(a) & 31)), nil
		}))
	})
	m.handlers.registerBase(0x039B, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) {
			return int32(uint32(b) << (uint32(a) & 31)), nil
		}))
	})
	m.handlers.registerBase(0x039D, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) {
			return int32(bits.RotateLeft32(uint32(b), int(a)&31)), nil
		}))
	})
	m.handlers.registerBase(0x039C, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) {
			return int32(bits.RotateLeft32(uint32(b), -int(a)&31)), nil
		}))
	})
	m.handlers.registerBase(0x039E, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.binary(task, instruction, func(a, b int32) (int32, error) {
			return int32(uint32(b) * uint32(a)), nil
		}))
	})
	m.handlers.registerBase(0x0399, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, int32(0-uint32(value))))
	})
	// 03A0 divisor, value, remainder.
	m.handlers.registerBase(0x03A0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		divisor, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		var quotient, remainder int32
		if divisor == 0 {
			quotient, remainder = 0, 0
		} else {
			if value == math.MinInt32 && divisor == -1 {
				return StatusScriptError, fmt.Errorf("runtime: arithmetic overflow")
			}
			quotient = value / divisor
			remainder = value % divisor
		}
		if err := m.argStore(task, instruction, 1, quotient); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 2, remainder))
	})
	// 03DE expression, mode, result: int, or float bits when mode == 1.
	m.handlers.registerBase(0x03DE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadString(uint32(address))
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.calculateDouble(task, []byte(text))
		if err != nil {
			return StatusScriptError, err
		}
		mode := int32(0)
		if len(instruction.Raw) > 0 {
			mode = instruction.Raw[0]
		}
		if mode == 1 {
			return statusFromError(m.argStore(task, instruction, 1, toFloatBits(value)))
		}
		return statusFromError(m.argStore(task, instruction, 1, toEngineInt(value)))
	})
	// 03DF: truncate a float bit pattern to an int.
	m.handlers.registerBase(0x03DF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, toEngineInt(fromFloatBits(value))))
	})
	// 03E0: an int made a float bit pattern.
	m.handlers.registerBase(0x03E0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, toFloatBits(float64(value))))
	})
	// 03AC n -> v: rand() % n.
	m.handlers.registerBase(0x03AC, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		n, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		var value int32
		if n != 0 {
			value = int32(uint32(m.rand()) % uint32(n))
		}
		return statusFromError(m.argStore(task, instruction, 1, value))
	})
	// 03AE seed / 03AD v.
	m.handlers.registerBase(0x03AE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		seed, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.seedGiven = seed
		m.randSeed = uint32(seed)
		return StatusOK, nil
	})
	m.handlers.registerBase(0x03AD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, m.seedGiven))
	})
	// 03A2 v: v = |v|.
	m.handlers.registerBase(0x03A2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if value == math.MinInt32 {
			return StatusScriptError, fmt.Errorf("runtime: arithmetic overflow")
		}
		if value < 0 {
			value = -value
		}
		return statusFromError(m.argStore(task, instruction, 0, value))
	})
	// 03A3 s, v: atoi.
	m.handlers.registerBase(0x03A3, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadString(uint32(address))
		if err != nil {
			return StatusScriptError, err
		}
		start := 0
		for start < len(text) && isASCIISpace(text[start]) {
			start++
		}
		sign := int32(1)
		if start < len(text) && (text[start] == '-' || text[start] == '+') {
			if text[start] == '-' {
				sign = -1
			}
			start++
		}
		var value uint32
		for ; start < len(text) && text[start] >= '0' && text[start] <= '9'; start++ {
			value = value*10 + uint32(text[start]-'0')
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(value*uint32(sign))))
	})
	// 03A4 n, s: wsprintf("%d").
	m.handlers.registerBase(0x03A4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		address, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteString(uint32(address), []byte(strconv.FormatInt(int64(value), 10))))
	})
	// 03A5 v: v = v - the task's module base.
	m.handlers.registerBase(0x03A5, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 0, int32(vm.Sub32(uint32(value), task.Base))))
	})
	// 03BD v: the clock; a repeated read in the same frame waits for the next.
	m.handlers.registerBase(0x03BD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		paints := m.taskPaints[task.Slot]
		if read, ok := m.clockReads[task.Slot]; ok &&
			read.Frame == m.frameNumber &&
			(read.Paints != paints || read.PC == task.Current) {
			m.SetWaitReason(WaitTime)
			// The scheduler rewinds PC to Current for StatusWait.
			return StatusWait, nil
		}
		m.clockReads[task.Slot] = clockRead{Frame: m.frameNumber, Paints: paints, PC: task.Current}
		return statusFromError(m.argStore(task, instruction, 0, int32(m.clock())))
	})
	// 03B6 v: timeGetTime; before 2.40 a repeated same-PC read waits.
	m.handlers.registerBase(0x03B6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if m.version < 240 {
			if read, ok := m.timeReads[task.Slot]; ok && read.Frame == m.frameNumber && read.PC == task.Current {
				m.SetWaitReason(WaitTime)
				return StatusWait, nil
			}
			m.timeReads[task.Slot] = timeRead{Frame: m.frameNumber, PC: task.Current}
		}
		return statusFromError(m.argStore(task, instruction, 0, int32(m.clock())))
	})
	// 03B7 year, month, day, weekday (local time).
	m.handlers.registerBase(0x03B7, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 4 {
			return StatusScriptError, fmt.Errorf("runtime: 03B7 lacks arguments")
		}
		now := time.Now()
		values := []int32{int32(now.Year()), int32(int(now.Month())), int32(now.Day()), int32(int(now.Weekday()))}
		for i, value := range values {
			if err := m.argStore(task, instruction, i, value); err != nil {
				return StatusScriptError, err
			}
		}
		return StatusOK, nil
	})
	// 03B8 hour, minute, second, millisecond.
	m.handlers.registerBase(0x03B8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 4 {
			return StatusScriptError, fmt.Errorf("runtime: 03B8 lacks arguments")
		}
		now := time.Now()
		values := []int32{int32(now.Hour()), int32(now.Minute()), int32(now.Second()), int32(now.Nanosecond() / 1e6)}
		for i, value := range values {
			if err := m.argStore(task, instruction, i, value); err != nil {
				return StatusScriptError, err
			}
		}
		return StatusOK, nil
	})
	// 0320 n, ms: timer period (0 becomes 1). 0321 n, v: start timer n.
	m.handlers.registerBase(0x0320, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		id, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		period, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		if period == 0 {
			period = 1
		}
		timer := m.engineTimers[int(id)]
		timer.Period = period
		m.engineTimers[int(id)] = timer
		return StatusOK, nil
	})
	m.handlers.registerBase(0x0321, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		id, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		timer := m.engineTimers[int(id)]
		timer.Value = value
		timer.Count = 0
		timer.Start = m.clock()
		m.engineTimers[int(id)] = timer
		return StatusOK, nil
	})
	// 07BF ms: wait for time to elapse (or, in the event family, input).
	m.handlers.registerBase(0x07BF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		ms, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		start, ok := m.inputWaits[task.Slot]
		if !ok {
			start = m.clock()
			m.inputWaits[task.Slot] = start
		}
		if ms > 0 && m.clock()-start < uint32(ms) {
			m.SetWaitReason(WaitInput)
			return StatusWait, nil
		}
		delete(m.inputWaits, task.Slot)
		return StatusOK, nil
	})

	// ---- Memory ----

	m.handlers.registerBase(0x0302, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.ReadI32(uint32(address))
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, value))
	})
	m.handlers.registerBase(0x0303, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteU32(uint32(address), uint32(value)))
	})
	m.handlers.registerBase(0x0304, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.ReadByte(uint32(address))
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(value)))
	})
	m.handlers.registerBase(0x0305, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteByte(uint32(address), byte(value)))
	})
	m.handlers.registerBase(0x0306, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.ReadU16(uint32(address))
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(value)))
	})
	m.handlers.registerBase(0x0307, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteU16(uint32(address), uint16(value)))
	})
	// 0308..030B: base + index addressing.
	m.handlers.registerBase(0x0308, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		base, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		index, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.ReadI32(uint32(base + index))
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 2, value))
	})
	m.handlers.registerBase(0x0309, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		base, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		index, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteU32(uint32(base+index), uint32(value)))
	})
	m.handlers.registerBase(0x030A, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		base, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		index, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.ReadByte(uint32(base + index))
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 2, int32(value)))
	})
	m.handlers.registerBase(0x030B, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		base, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		index, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteByte(uint32(base+index), byte(value)))
	})
	// 02C6 dst, src, n: memmove.
	m.handlers.registerBase(0x02C6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		dst, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		src, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.MoveMemory(uint32(dst), uint32(src), n))
	})
	// 02C7 dst, n, byte: memset.
	m.handlers.registerBase(0x02C7, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		dst, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		value, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.FillMemory(uint32(dst), n, byte(value)))
	})
	// 02CB a, b, n, v: compare dwords then trailing bytes.
	m.handlers.registerBase(0x02CB, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		a, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		b, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		left := int32(uint32(n) >> 2)
		addressA, addressB := uint32(a), uint32(b)
		for left > 0 {
			x, err := m.ReadU32(addressA)
			if err != nil {
				return StatusScriptError, err
			}
			y, err := m.ReadU32(addressB)
			if err != nil {
				return StatusScriptError, err
			}
			if x != y {
				break
			}
			left--
			addressA += 4
			addressB += 4
		}
		if left == 0 {
			left = n & 3
			for left > 0 {
				x, err := m.ReadByte(addressA)
				if err != nil {
					return StatusScriptError, err
				}
				y, err := m.ReadByte(addressB)
				if err != nil {
					return StatusScriptError, err
				}
				if x != y {
					break
				}
				left--
				addressA++
				addressB++
			}
		}
		return statusFromError(m.argStore(task, instruction, 3, left))
	})
	// 02E4/02E5/02E8/02E9 and 2.31's 02E6/02E7: the sequential data reader.
	m.handlers.registerBase(0x02E4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		task.DataPointer = uint32(value)
		return StatusOK, nil
	})
	m.handlers.registerBase(0x02E5, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.ReadI32(task.DataPointer)
		if err != nil {
			return StatusScriptError, err
		}
		task.DataPointer = vm.Add32(task.DataPointer, 4)
		return statusFromError(m.argStore(task, instruction, 0, value))
	})
	m.handlers.registerBase(0x02E8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, int32(vm.Sub32(task.DataPointer, task.Base))))
	})
	m.handlers.registerBase(0x02E9, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, int32(task.DataPointer)))
	})
	m.handlers.registerBase(0x02E6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.ReadByte(task.DataPointer)
		if err != nil {
			return StatusScriptError, err
		}
		task.DataPointer = vm.Add32(task.DataPointer, 1)
		return statusFromError(m.argStore(task, instruction, 0, int32(value)))
	})
	m.handlers.registerBase(0x02E7, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.ReadU16(task.DataPointer)
		if err != nil {
			return StatusScriptError, err
		}
		task.DataPointer = vm.Add32(task.DataPointer, 2)
		return statusFromError(m.argStore(task, instruction, 0, int32(value)))
	})

	// ---- Strings ----

	m.handlers.registerBase(0x02D5, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		value := int32(address)
		if instruction.Args[1].Relative {
			value = int32(vm.Sub32(uint32(address), task.Base))
		}
		return statusFromError(m.argStore(task, instruction, 1, value))
	})
	m.handlers.registerBase(0x02D0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		address, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		length, err := m.StringLength(uint32(address))
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, length))
	})
	m.handlers.registerBase(0x02D1, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		dst, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		src, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.StringLength(uint32(src))
		if err != nil {
			return StatusScriptError, err
		}
		data, err := m.ReadBytes(uint32(src), n+1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteBytes(uint32(dst), data))
	})
	m.handlers.registerBase(0x02D3, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		dst, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		src, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.StringLength(uint32(src))
		if err != nil {
			return StatusScriptError, err
		}
		at, err := m.StringLength(uint32(dst))
		if err != nil {
			return StatusScriptError, err
		}
		data, err := m.ReadBytes(uint32(src), n+1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteBytes(vm.Add32(uint32(dst), uint32(at)), data))
	})
	m.handlers.registerBase(0x02D4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.compareStringsOp(task, instruction, false))
	})
	m.handlers.registerBase(0x02D6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.compareStringsOp(task, instruction, true))
	})
	m.handlers.registerBase(0x0BCF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		a, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		b, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		var result int32
		for k := uint32(0); k < uint32(n); k++ {
			x, err := m.ReadByte(vm.Add32(uint32(a), k))
			if err != nil {
				return StatusScriptError, err
			}
			y, err := m.ReadByte(vm.Add32(uint32(b), k))
			if err != nil {
				return StatusScriptError, err
			}
			if x != y || x == 0 {
				result = int32(x) - int32(y)
				break
			}
		}
		return statusFromError(m.argStore(task, instruction, 3, result))
	})
	m.handlers.registerBase(0x0BD0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		dst, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		src, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		n, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		if n <= 0 {
			return StatusOK, nil
		}
		data := make([]byte, int(n))
		for k := int32(0); k < n; k++ {
			value, err := m.ReadByte(vm.Add32(uint32(src), uint32(k)))
			if err != nil {
				return StatusScriptError, err
			}
			data[k] = value
			if value == 0 {
				break
			}
		}
		return statusFromError(m.WriteBytes(uint32(dst), data))
	})
	// 0BD4 text, part, result: strstr.
	m.handlers.registerBase(0x0BD4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		textAddress, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		partAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		textLength, err := m.StringLength(uint32(textAddress))
		if err != nil {
			return StatusScriptError, err
		}
		partLength, err := m.StringLength(uint32(partAddress))
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadBytes(uint32(textAddress), textLength)
		if err != nil {
			return StatusScriptError, err
		}
		part, err := m.ReadBytes(uint32(partAddress), partLength)
		if err != nil {
			return StatusScriptError, err
		}
		result := int32(textAddress)
		if len(part) > 0 {
			index := bytes.Index(text, part)
			if index < 0 {
				result = 0
			} else {
				result = int32(uint32(textAddress) + uint32(index))
			}
		}
		return statusFromError(m.argStore(task, instruction, 2, result))
	})

	// ---- Waits, presentation and the engine clock ----

	// 0028 ms: every version's frame-at-a-time sleep. The start is kept per
	// slot because the instruction re-runs when the frame ends.
	sleepOld := func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		ms, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		start, ok := m.sleepStarts[task.Slot]
		if !ok {
			start = m.clock()
			m.sleepStarts[task.Slot] = start
		}
		if ms > 0 && m.clock()-start < uint32(ms) {
			m.SetWaitReason(WaitTime)
			return StatusWait, nil
		}
		delete(m.sleepStarts, task.Slot)
		return StatusOK, nil
	}
	m.handlers.registerBase(0x0028, sleepOld)
	m.handlers.registerRange(202, 235, 0x0029, sleepOld)
	// 03BB / 03BC / 03BE: stopwatch start, elapsed ms, wait until elapsed >= ms.
	m.handlers.registerBase(0x03BB, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.stopwatch = m.clock()
		return StatusOK, nil
	})
	m.handlers.registerBase(0x03BC, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, int32(m.clock()-m.stopwatch)))
	})
	m.handlers.registerBase(0x03BE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		ms, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if ms > 0 && m.clock()-m.stopwatch < uint32(ms) {
			m.SetWaitReason(WaitTime)
			return StatusWait, nil
		}
		return StatusOK, nil
	})
	// 002A ms: Sleep; the frame ends and the host may wait that long.
	m.handlers.registerBase(0x002A, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		ms, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if ms > m.sleepRequested {
			m.sleepRequested = ms
		}
		m.SetWaitReason(WaitTime)
		m.ShowFrame()
		return StatusOK, nil
	})
	// 07D0 l, t, r, b: InvalidateRect of the picture; the frame ends.
	m.handlers.registerBase(0x07D0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 4 {
			return StatusScriptError, fmt.Errorf("runtime: 07D0 lacks arguments")
		}
		var v [4]int32
		for index := range v {
			value, err := m.argValue(task, instruction, index)
			if err != nil {
				return StatusScriptError, err
			}
			v[index] = value
		}
		m.InvalidateRect(render.Rect{L: int(v[0]), T: int(v[1]), R: int(v[2]), B: int(v[3])})
		cw, ch := int64(m.ClientWidth()), int64(m.ClientHeight())
		sw, sh := int64(m.cfg.ScreenWidth), int64(m.cfg.ScreenHeight)
		if cw != sw || ch != sh {
			m.InvalidateRect(render.Rect{
				L: int(int64(v[0]) * sw / cw), T: int(int64(v[1]) * sh / ch),
				R: int((int64(v[2])*sw + cw - 1) / cw), B: int((int64(v[3])*sh + ch - 1) / ch),
			})
		}
		m.ShowFrame()
		return StatusOK, nil
	})
}

// evalIf implements the 01F4/01FE/01FF conditional branches. mode 0 is
// unsigned, 1 signed, 2 float (bit-cast).
func (m *Machine) evalIf(task *vm.Task, instruction *vm.Instruction, mode int) error {
	if len(instruction.Raw) < 2 || len(instruction.Args) < 2 {
		return fmt.Errorf("runtime: conditional opcode %04X lacks operands", instruction.Op)
	}
	x, err := m.Value(task, instruction.Args[0])
	if err != nil {
		return err
	}
	y, err := m.Value(task, instruction.Args[1])
	if err != nil {
		return err
	}
	cmp := instruction.Raw[0]
	holds := false
	switch mode {
	case 0:
		switch cmp {
		case 0:
			holds = x == y
		case 1:
			holds = x != y
		case 2:
			holds = uint32(x) >= uint32(y)
		case 3:
			holds = uint32(x) > uint32(y)
		case 4:
			holds = uint32(x) <= uint32(y)
		case 5:
			holds = uint32(x) < uint32(y)
		case 6:
			holds = (x & y) != 0
		default:
			holds = (x | y) != 0
		}
	case 1:
		switch cmp {
		case 0:
			holds = x == y
		case 1:
			holds = x != y
		case 2:
			holds = x >= y
		case 3:
			holds = x > y
		case 4:
			holds = x <= y
		default:
			holds = x < y
		}
	default:
		a, b := fromFloatBits(x), fromFloatBits(y)
		switch cmp {
		case 0:
			holds = a == b
		case 1:
			holds = a != b
		case 2:
			holds = a >= b
		case 3:
			holds = a > b
		case 4:
			holds = a <= b
		default:
			holds = a < b
		}
	}
	if !holds {
		task.PC = vm.Add32(task.Base, uint32(instruction.Raw[1]))
	}
	return nil
}

// binary implements the two-operand arithmetic form: arguments[1] =
// f(arguments[0], arguments[1]).
func (m *Machine) binary(task *vm.Task, instruction *vm.Instruction, action func(a, b int32) (int32, error)) error {
	a, err := m.argValue(task, instruction, 0)
	if err != nil {
		return err
	}
	b, err := m.argValue(task, instruction, 1)
	if err != nil {
		return err
	}
	result, err := action(a, b)
	if err != nil {
		return err
	}
	return m.argStore(task, instruction, 1, result)
}

// compareStringsOp implements 02D4 / 02D6.
func (m *Machine) compareStringsOp(task *vm.Task, instruction *vm.Instruction, ignoreCase bool) error {
	a, err := m.argValue(task, instruction, 0)
	if err != nil {
		return err
	}
	b, err := m.argValue(task, instruction, 1)
	if err != nil {
		return err
	}
	difference, err := m.CompareStrings(uint32(a), uint32(b), ignoreCase)
	if err != nil {
		return err
	}
	if difference < 0 {
		difference = -1
	} else if difference > 0 {
		difference = 1
	}
	return m.argStore(task, instruction, 2, difference)
}

// callWithArguments implements 0281 / 0283: a result address, target slot or
// label, and a counted argument list stored in Task.Frames.
func (m *Machine) callWithArguments(task *vm.Task, instruction *vm.Instruction, toSlot bool) error {
	if len(instruction.Args) < 2 || len(instruction.Raw) < 1 {
		return fmt.Errorf("runtime: opcode %04X lacks call arguments", instruction.Op)
	}
	first := instruction.Args[0]
	var result uint32
	if !(first.Kind == vm.OperandKindCode && first.Value == 0 && !first.Relative) {
		address, err := m.addressOfResult(task, first)
		if err != nil {
			return err
		}
		result = address
	}
	targetValue, err := m.argValue(task, instruction, 1)
	if err != nil {
		return err
	}
	n := instruction.Raw[0]
	if n < 0 {
		return fmt.Errorf("runtime: negative argument count %d", n)
	}
	top := task.FrameTop
	if top+n+2 > int32(len(task.Frames)) {
		return fmt.Errorf("runtime: callmod frames overflow")
	}
	task.Frames[top] = result
	task.Frames[top+n+1] = uint32(n)
	for k := n; k >= 1; k-- {
		index := 2 + int(n-k)
		if index >= len(instruction.Args) {
			return fmt.Errorf("runtime: opcode %04X lacks argument %d", instruction.Op, index)
		}
		value, err := m.Value(task, instruction.Args[index])
		if err != nil {
			return err
		}
		task.Frames[top+k] = uint32(value)
	}
	task.FrameTop = top + n + 2
	if err := m.push(task, int32(task.Base)); err != nil {
		return err
	}
	if err := m.push(task, int32(task.PC)); err != nil {
		return err
	}
	if toSlot {
		s := int(targetValue)
		if s < 0 || s >= vm.SlotCount {
			return fmt.Errorf("runtime: callmod slot %d", s)
		}
		slot := &m.tasks.Slots[s]
		if slot.CodeBase == 0 {
			return fmt.Errorf("runtime: callmod slot %d has no code", s)
		}
		task.Base = slot.CodeBase
		task.PC = slot.Entry
	} else {
		task.PC = uint32(targetValue)
	}
	return nil
}

// statusFromError converts an error-only helper result to a handler result:
// StatusScriptError when there is an error, StatusOK otherwise.
func statusFromError(err error) (Status, error) {
	if err != nil {
		return StatusScriptError, err
	}
	return StatusOK, nil
}
