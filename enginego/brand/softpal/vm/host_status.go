package vm

func (m *Machine) registeredHostStatus(index uint16, a *Assets) Outcome {
	var args []int32
	switch index {
	case 97, 98:
		args = m.popArgs(2)
		if len(args) != 2 {
			return blockOutcome()
		}
	case 99:
		args = m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome()
		}
	}
	var selector int32
	if len(args) != 0 {
		selector = args[0]
	}
	var value uint64
	if a.HostStatus != nil {
		value = a.HostStatus(index, selector)
	}
	if index == 97 || index == 98 {
		// Game.exe shifts the complete counter to MiB before splitting
		// it into the result register and the optional high-word slot.
		value >>= 20
		if slot := args[1]; slot >= 0 && int(slot) < len(m.TempMem) {
			m.TempMem[slot] = int32(value >> 32)
		}
	}
	return valueOutcome(int32(value))
}
