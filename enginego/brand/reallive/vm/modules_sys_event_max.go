package vm

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/text"
)

const (
	sysMaxMouseActionCall uint16 = 21200
	sysMaxCCOMQuake      uint16 = 12060
	sysMaxCCOMSwitches   uint16 = 12080
	sysMaxLoadEvent      uint16 = 13000
)

// sysEventIDs resolves the original all-slots and single-slot overloads.
func sysEventIDs(m *Machine, command *format.Command, defaults, maxID int32) (int32, int32, error) {
	values, err := m.IntParamsFrom(command, 0)
	if err != nil {
		return 0, -1, err
	}
	switch len(values) {
	case 0:
		return 0, defaults - 1, nil
	default:
		id := clamp(values[0], 0, maxID)
		return id, id, nil
	}
}

func dispatchSysEventMax(m *Machine, command *format.Command) (Next, error) {
	opcode := command.Op.Opcode
	sys := m.Sys
	switch opcode {
	case 163:
		return pause(m, text.PauseKindPage), nil
	case 200:
		invoked, err := invokeCancelCall(m)
		if err != nil || invoked {
			return NextJumped, err
		}
		openContextMenu(m)
	case 201:
		_, _, enabled := cancelCall(m)
		m.Store = objBool(enabled)
	case 210:
		id, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		var area [4]int32
		copy(area[:], m.Gameexe.Ints(fmt.Sprintf("MOUSEACTIONCALL.%03d", id)))
		return NextAdvance, writeTargets(m, command, 1, area[:])
	case 211, 212, 213, 2030, 2031, 2032, 2033, 2034, 2035:
		first, last, err := sysEventIDs(m, command, 16, 99)
		if err != nil {
			return NextAdvance, err
		}
		enabled := opcode == 211 || opcode == 212 || opcode >= 2030 && opcode%2 == 0
		for id := first; id <= last; id++ {
			sys.Remembered[sysMaxMouseActionCall+uint16(id)] = objBool(enabled)
		}
	case 289:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.SyncAudioSettings()
		sys.Sound.BgmPlay(sys.Now(), name, true, 0, 0, sys.Clip(sys.Sound.BgmFile(name), format.KindBgm))
	case 320, 324, 326:
		key := "EXCALL_MOD"
		if opcode == 324 {
			key = "LOADCALL_MOD"
		} else if opcode == 326 {
			key = "EXAFTERCALL_MOD"
		}
		m.Store = m.Gameexe.IntOr(key, 0)
	case 371:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		channel, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.Sound.WavPlay(sys.Now(), name, int(max(0, channel)), false, 0, sys.Clip(name, format.KindWav))
	case 1010, 2002, 2003:
		// Backlog opens on demand and the NOW forms keep the current value.
	case 1206, 1207:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		first, last := int32(0), int32(31)
		if len(values) > 0 {
			first, last = values[0], values[0]
		}
		if len(values) > 1 {
			last = values[1]
		}
		for id := max(first, 0); id <= min(last, 99); id++ {
			sys.Remembered[sysMaxCCOMQuake+uint16(id)] = objBool(opcode == 1206)
		}
	case 1208, 1209, 1210, 1211, 1212, 1213, 1214, 1215:
		sys.Remembered[sysMaxCCOMSwitches+(opcode-1208)/2] = objBool(opcode%2 == 0)
	case 2001, 2005:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		index := int(max(0, value))
		if saved := m.Memory.Savepoint; saved != nil && index < len(saved.LocalNames) && index < len(m.Memory.Local.LocalNames) {
			m.Memory.Local.LocalNames[index] = saved.LocalNames[index]
		}
	case 2010, 2011, 2012, 2013, 2014, 2015:
		first, last, err := sysEventIDs(m, command, 8, 9)
		if err != nil {
			return NextAdvance, err
		}
		for id := first; id <= last; id++ {
			if opcode%2 == 0 {
				delete(sys.ExbtnHidden, int(id))
			} else {
				sys.ExbtnHidden[int(id)] = true
			}
		}
	case 2020, 2021, 2022:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		first, last, value := int32(0), int32(9), int32(1)
		if len(values) == 1 {
			value = values[0]
		} else if len(values) >= 2 {
			first, value = clamp(values[0], 0, 9), values[1]
			last = first
		}
		for id := first; id <= last; id++ {
			sys.Remembered[sysMaxExbtnMod+uint16(id)] = value
		}
	case 3000:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		for i, value := range values[:min(3, len(values))] {
			sys.Remembered[sysMaxLoadEvent+uint16(i)] = value
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
