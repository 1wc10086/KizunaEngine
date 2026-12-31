package vm

type scriptMessage struct {
	Active bool
	PC     int32
}

// messageExt tracks the eight Game.exe message slots used as point
// parameters. Consuming a message clears its active bit but leaves its
// parameter accessible to get_message_param.
func (m *Machine) messageExt(index uint16, a *Assets) Outcome {
	switch index {
	case 0:
		args := m.popArgs(1)
		var point int32
		if len(args) != 0 {
			point = args[0]
		}
		target, _, _ := a.Points.ResolveTargetPC(uint32(point))
		m.Messages = [8]scriptMessage{}
		m.Messages[clampI32(point, 0, 7)] = scriptMessage{Active: true, PC: int32(target)}
		return valueOutcome(1)
	case 1:
		for i := range m.Messages {
			if m.Messages[i].Active {
				m.Messages[i].Active = false
				return valueOutcome(int32(i))
			}
		}
		return valueOutcome(-1)
	case 2:
		args := m.popArgs(1)
		if len(args) != 0 && args[0] >= 0 && args[0] < int32(len(m.Messages)) {
			return valueOutcome(m.Messages[args[0]].PC)
		}
		return valueOutcome(0)
	}
	return skipOutcome()
}
