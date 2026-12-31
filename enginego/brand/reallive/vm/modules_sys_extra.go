package vm

// Helpers for the system module (modules_sys.go): the parts of sys.rs that
// need more than one switch arm -- tone curves, TIMETABLE/index series, CG
// queries, the save/load slot menus, quick slots, name entry, the
// ReturnPrevSelect snapshot -- plus write_syscom.
//
// Package-level identifiers are prefixed sysExtra so this file cannot collide
// with the other VM modules.

import (
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
)

// Keys into Sys.Remembered for state this VM has no dedicated field for.
// Remembered is the established place for such switches (see
// modules_sys_max.go); these ranges stay clear of its opcode-numbered keys.
const (
	// Tone curve table numbers of each target (absent when off).
	sysExtraBackgroundToneKey uint16 = 32200
	sysExtraForegroundToneKey uint16 = 32201
	sysExtraFaceToneKey       uint16 = 32202
	sysExtraAllObjectsToneKey uint16 = 32203
	// Object tone curves live at sysExtraObjectToneBase+buffer.
	sysExtraObjectToneBase uint16 = 34000

)

const (
	// sysExtraObjectToneMax bounds the buffer numbers the object tone keys
	// can represent.
	sysExtraObjectToneMax int32 = 1999
)

// sysExtraRemembered returns Sys.Remembered, allocating it for machines that
// were built without NewSys (tests).
func sysExtraRemembered(m *Machine) map[uint16]int32 {
	if m.Sys.Remembered == nil {
		m.Sys.Remembered = make(map[uint16]int32)
	}
	return m.Sys.Remembered
}

// sysExtraRequest queues a host request, tolerating a machine without UI.
func sysExtraRequest(m *Machine, request sysenv.Request) {
	if m.Sys.UI != nil {
		m.Sys.UI.Request(request)
	}
}

// sysExtraFlagValue is the value of an intZ CG flag (0 when unreadable, like
// cgtable.rs's unwrap_or(0)).
func sysExtraFlagValue(m *Machine, flag int32) int32 {
	value, err := m.ReadInt(IntRef{Bank: BankZ, Index: flag})
	if err != nil {
		return 0
	}
	return value
}

// ---- tone curves --------------------------------------------------------

// sysExtraObjectToneKey is the Remembered key of one object's tone curve.
func sysExtraObjectToneKey(buffer int32) (uint16, bool) {
	if buffer < 0 || buffer > sysExtraObjectToneMax {
		return 0, false
	}
	return sysExtraObjectToneBase + uint16(buffer), true
}

// message and object rendering share the parsed TCC tables. The game
// configuration is fixed for the lifetime of a Sys.
func (s *Sys) getToneCurves() *ToneCurves {
	if s.toneCurves == nil {
		name := s.Gameexe.StrOr("TONECURVE_FILENAME", "")
		var data []byte
		if name != "" {
			data, _ = s.Resources.Read(format.KindData, name)
		}
		s.toneCurves = ParseToneCurves(data)
	}
	return s.toneCurves
}

func (s *Sys) toneImage(image format.Image, key uint16) format.Image {
	if number, active := s.Remembered[key]; active {
		curves := s.getToneCurves()
		if table, ok := curves.Table(number); ok {
			return curves.Apply(image, table)
		}
	}
	return image
}

func (s *Sys) ApplyLayerTone(surface *gfx.Surface, foreground bool) {
	key := sysExtraBackgroundToneKey
	if foreground {
		key = sysExtraForegroundToneKey
	}
	if number, active := s.Remembered[key]; active {
		curves := s.getToneCurves()
		if table, ok := curves.Table(number); ok {
			curves.ApplyToSurface(surface, table)
		}
	}
}

func (s *Sys) ObjectTone(buffer int, image format.Image) format.Image {
	if key, ok := sysExtraObjectToneKey(int32(buffer)); ok {
		if _, active := s.Remembered[key]; active {
			return s.toneImage(image, key)
		}
	}
	return s.toneImage(image, sysExtraAllObjectsToneKey)
}

// sysExtraToneCurve handles TONECURVE_* (700..713): it records which curve
// table each target uses. Applying the tables is the presentation layer's job
// (ScreenState carries the tone functions), so the VM only keeps the numbers
// in Sys.Remembered, where the session can read them.
func sysExtraToneCurve(m *Machine, command *format.Command) error {
	opcode := command.Op.Opcode
	on := opcode%2 == 0
	// curveAt resolves a curve parameter: a missing parameter or a file name
	// means the first table, like the reference's `table(0)`. The second
	// result is false when the table does not exist (the target stays off).
	curveAt := func(index int) (int32, bool, error) {
		number := int32(0)
		if index < len(command.Params) && !command.Params[index].Value.IsString() {
			var err error
			if number, err = m.IntParam(command, index); err != nil {
				return 0, false, err
			}
		}
		_, ok := m.Sys.getToneCurves().Table(number)
		return number, ok, nil
	}
	remembered := sysExtraRemembered(m)
	switch {
	case opcode >= 700 && opcode <= 707 || opcode == 712 || opcode == 713:
		key := sysExtraAllObjectsToneKey
		switch opcode {
		case 700, 701:
			key = sysExtraBackgroundToneKey
		case 702, 703:
			key = sysExtraForegroundToneKey
		case 712, 713:
			key = sysExtraFaceToneKey
		}
		curve := int32(0)
		exists := false
		if on {
			var err error
			if curve, exists, err = curveAt(0); err != nil {
				return err
			}
		}
		if on && exists {
			remembered[key] = curve
		} else {
			delete(remembered, key)
		}
	case opcode >= 708 && opcode <= 711:
		first, err := m.IntParam(command, 0)
		if err != nil {
			return err
		}
		last := first
		curveIndex := 1
		if opcode >= 710 {
			if last, err = m.IntParam(command, 1); err != nil {
				return err
			}
			curveIndex = 2
		}
		first = clamp(first, 0, sysExtraObjectToneMax)
		last = clamp(last, 0, sysExtraObjectToneMax)
		curve := int32(0)
		exists := false
		if on {
			if curve, exists, err = curveAt(curveIndex); err != nil {
				return err
			}
		}
		for buffer := first; buffer <= last; buffer++ {
			key, ok := sysExtraObjectToneKey(buffer)
			if !ok {
				continue
			}
			if on && exists {
				remembered[key] = curve
			} else {
				delete(remembered, key)
			}
		}
	}
	if m.Sys.Gfx != nil {
		m.Sys.Gfx.Dirty = true
	}
	return nil
}

// ---- index series and timetable ----------------------------------------

// sysExtraIndexSeries is IndexSeries (800) and TIMETABLELEN (801): a value
// animated by tagged segments. Each segment is `n<tag> start, end, value[, mode]`;
// with lengths its start/end are durations from the previous segment's end.
func sysExtraIndexSeries(m *Machine, command *format.Command, lengths bool) (int32, error) {
	index, err := m.IntParam(command, 0)
	if err != nil {
		return 0, err
	}
	offset, err := m.IntParam(command, 1)
	if err != nil {
		return 0, err
	}
	init, err := m.IntParam(command, 2)
	if err != nil {
		return 0, err
	}
	value := init
	previousFinished := false
	// TIMETABLELEN: each segment counts from the previous one's end.
	elapsed := int32(0)
	for position := 3; position < len(command.Params); position++ {
		param := &command.Params[position]
		if param.Value.Kind != format.ExprSpecial {
			continue
		}
		tag := param.Value.Tag
		values := make([]int32, 0, len(param.Value.Pieces))
		for i := range param.Value.Pieces {
			piece, err := m.EvalInt(&param.Value.Pieces[i])
			if err != nil {
				return 0, err
			}
			values = append(values, piece)
		}
		switch {
		case tag == 0 && len(values) >= 1:
			if previousFinished {
				value = values[0]
				init = values[0]
			}
		case (tag == 1 || tag == 2) && len(values) >= 3:
			start, end, endValue := values[0], values[1], values[2]
			mode := int32(0)
			if len(values) > 3 {
				mode = values[3]
			}
			if lengths {
				start = elapsed + start
				elapsed = start + end
				end = elapsed
			}
			start += offset
			end += offset
			if index > start && index < end {
				value += interpolate(start, index, end, endValue-init, mode)
				previousFinished = false
			} else if index >= end {
				value = endValue
				init = endValue
				previousFinished = true
			}
		}
	}
	return value, nil
}

// sysExtraTimetable2 is TIMETABLE2 (810) and TIMETABLELEN2 (811): the value at
// nowTime+repTime of a piecewise animation starting at startNum at startTime.
func sysExtraTimetable2(m *Machine, command *format.Command, lengths bool) (int32, error) {
	clock, err := m.IntParam(command, 0)
	if err != nil {
		return 0, err
	}
	repeat, err := m.IntParam(command, 1)
	if err != nil {
		return 0, err
	}
	now := clock + repeat
	start, err := m.IntParam(command, 2)
	if err != nil {
		return 0, err
	}
	value, err := m.IntParam(command, 3)
	if err != nil {
		return 0, err
	}
	type segment struct {
		kind     int32
		overload int32
		values   []int32
	}
	var segments []segment
	total := start
	for position := 4; position < len(command.Params); position++ {
		param := &command.Params[position]
		if param.Value.Kind != format.ExprSpecial {
			continue
		}
		tag := param.Value.Tag
		values := make([]int32, 0, len(param.Value.Pieces))
		for i := range param.Value.Pieces {
			piece, err := m.EvalInt(&param.Value.Pieces[i])
			if err != nil {
				return 0, err
			}
			values = append(values, piece)
		}
		kind := tag & 0xffff
		// _SET has no time; the others start with one.
		if lengths && kind != 49 && len(values) > 0 {
			total += values[0]
			values[0] = total
		}
		segments = append(segments, segment{kind: kind, overload: tag >> 16, values: values})
	}
	if start > now {
		return value, nil
	}
	arg := func(values []int32, index int) int32 {
		if index < len(values) {
			return values[index]
		}
		return 0
	}
	for _, seg := range segments {
		end, target := arg(seg.values, 0), arg(seg.values, 1)
		inside := now > start && now <= end
		switch seg.kind {
		// _MOVE(endTime, endNum[, mod])
		case 48:
			mode := int32(0)
			if seg.overload == 1 {
				mode = arg(seg.values, 2)
			}
			if inside {
				return value + interpolate(start, now, end, target-value, mode), nil
			}
			value = target
			start = end
		// _SET(endNum)
		case 49:
			value = arg(seg.values, 0)
		// _WAIT(endTime)
		case 50:
			if inside {
				return value, nil
			}
			start = end
		// _TURN / _TURNUP / _LOOP / _JUMP(endTime, endNum, count)
		case 51, 52, 53, 54:
			count := max(arg(seg.values, 2), 1)
			if inside {
				cycle := max((end-start)/count, 1)
				p := float64((now-start)%cycle) / float64(cycle)
				var shape float64
				switch seg.kind {
				case 51: // there and back
					shape = 1 - sysExtraAbs(p*2-1)
				case 52, 53: // up, then straight back
					shape = p
				default: // a parabola, as rlvm does
					shape = 1 - (p*2-1)*(p*2-1)
				}
				return value + int32(float64(target-value)*shape), nil
			}
			if seg.kind != 51 {
				value = target
			}
			start = end
		// _WAITSET(endTime, endNum)
		case 55:
			if inside {
				return value, nil
			}
			value = target
			start = end
		}
	}
	return value, nil
}

// sysExtraAbs avoids importing math for one call.
func sysExtraAbs(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}

// ---- CG table -----------------------------------------------------------

// sysExtraCgQuery is cgtable.rs's sys_query: cgGetTotal (1500),
// cgGetViewed (1501), cgGetViewedPcnt (1502), cgGetFlag (1503) and
// cgStatus (1504).
func sysExtraCgQuery(m *Machine, command *format.Command) (Next, error) {
	table := m.Sys.CgTable
	if table == nil {
		// No CG table loaded: answer like the reference's zero-value table.
		table = &format.CgTable{}
	}
	viewed := func() int32 {
		count := int32(0)
		for _, flag := range table.Flags() {
			if sysExtraFlagValue(m, flag) != 0 {
				count++
			}
		}
		return count
	}
	switch command.Op.Opcode {
	case 1500:
		m.Store = table.Total()
	case 1501:
		m.Store = viewed()
	case 1502:
		total := table.Total()
		if total == 0 {
			m.Store = 0
		} else {
			m.Store = int32(float64(viewed()) / float64(total) * 100)
		}
	default:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		flag, ok := table.Flag(name)
		switch {
		case !ok:
			m.Store = -1
		case command.Op.Opcode == 1503:
			m.Store = flag
		case sysExtraFlagValue(m, flag) != 0:
			m.Store = 1
		default:
			m.Store = 0
		}
	}
	return NextAdvance, nil
}

// sysExtraNameEntry handles nwSingle/nwMulti and their Local variants.
func sysExtraNameEntry(m *Machine, command *format.Command, local bool) error {
	var fields []UIDialogNameField
	switch command.Op.Opcode {
	case 1302, 1312:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return err
		}
		label, err := m.StrParam(command, 1)
		if err != nil {
			return err
		}
		fields = append(fields, UIDialogNameField{Index: slot, Label: label})
	default:
		for index := 0; index < len(command.Params); index++ {
			pieces, err := m.ComplexParam(command, index)
			if err != nil {
				return err
			}
			if len(pieces) < 2 {
				continue
			}
			slot, err := m.EvalInt(&pieces[0])
			if err != nil {
				return err
			}
			label, err := m.EvalStr(&pieces[1])
			if err != nil {
				return err
			}
			fields = append(fields, UIDialogNameField{Index: slot, Label: label})
		}
	}
	m.PushLongOp(UIDialogNewNameEntry(m, local, fields))
	return nil
}

// ---- write_syscom -------------------------------------------------------

// sysExtraWriteSyscom applies a value to the setting behind a system command
// (write_syscom in sys.rs).
func sysExtraWriteSyscom(m *Machine, index, value int32) {
	s := &m.Sys.Settings
	switch index {
	case sysenv.SyscomMessageSpeed:
		s.MessageSpeed = value
	case sysenv.SyscomDisplayMode:
		s.ScreenMode = value
	case sysenv.SyscomVoiceSettings:
		s.KoeMode = value
	case sysenv.SyscomBgmFade:
		s.BgmKoeFade = value != 0
	case sysenv.SyscomWindowDecorationStyle:
		s.WakuAll = value
	case sysenv.SyscomShowWeather:
		s.ShowWeather = value != 0
	case sysenv.SyscomShowObject1:
		s.ShowObject[0] = value != 0
	case sysenv.SyscomShowObject2:
		s.ShowObject[1] = value != 0
	case sysenv.SyscomClassifyText:
		s.ClassifyText = value != 0
	case sysenv.SyscomGeneric1:
		s.Generic[0] = value
	case sysenv.SyscomGeneric2:
		s.Generic[1] = value
	case sysenv.SyscomSetSkipMode:
		m.Sys.Syscom.SkipMode = value != 0
	case sysenv.SyscomAutoMode:
		s.AutoMode = value != 0
	}
}

// ---- ReturnPrevSelect ---------------------------------------------------

// sysExtraRememberSelection uses the same snapshot as a saved game. Keep
// it in memory so SELPOINT can restore system state without writing a slot.
func sysExtraRememberSelection(m *Machine) {
	m.PreviousSelection = m.serializeSavepoint(m.Sys.SaveThumbnail, "")
}

func sysExtraReturnToPreviousSelection(m *Machine) (bool, error) {
	if len(m.PreviousSelection) == 0 {
		return false, nil
	}
	// Restore the savepoint's local data and call frames without changing
	// the script's current results register, which SELPOINT never saves.
	store := m.Store
	if err := m.LoadNativeSlot(m.PreviousSelection); err != nil {
		return false, err
	}
	m.Store = store
	return true, nil
}
