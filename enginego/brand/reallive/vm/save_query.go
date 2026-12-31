package vm

import "kizuna/enginego/brand/reallive/format"

func querySaveSlot(m *Machine, command *format.Command) (Next, error) {
	op := command.Op.Opcode
	if op == 1421 {
		m.Store = m.LatestSave
		return NextAdvance, nil
	}
	slot, err := m.IntParam(command, 0)
	if err != nil {
		return NextAdvance, err
	}
	if op == 1414 {
		data, ok := SaveNativeSlotBytes(m, slot)
		if !ok {
			m.Store = 0
			return NextAdvance, nil
		}
		return NextAdvance, copySavedVariables(m, command, data)
	}
	header, ok := m.UIDialogReadSlot(slot)
	m.Store = objBool(ok)
	if !ok || op == 1409 {
		return NextAdvance, nil
	}
	values := header.Date[:]
	switch op {
	case 1410:
		values = values[:4]
	case 1411:
		values = values[4:]
	}
	if err := writeTargets(m, command, 1, values); err != nil {
		return NextAdvance, err
	}
	if op == 1413 && len(command.Params) > 9 {
		target, err := m.StrTargetParam(command, 9)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.WriteString(target, header.Title)
	}
	return NextAdvance, nil
}

func copySavedVariables(m *Machine, command *format.Command, data []byte) error {
	m.Store = 0
	sections, err := SaveNativeSections(data, SaveNativeSlotMagic)
	if err != nil {
		return err
	}
	for _, section := range sections {
		if section.Name != "memory" {
			continue
		}
		saved := NewMemory()
		if err := SaveNativeReadLocal(format.NewReader(section.Body), saved.Local); err != nil {
			return err
		}
		frame := NewFrameMemory()
		for _, param := range command.Params[1:] {
			expr := &param.Value
			if expr.Kind != format.ExprSpecial || len(expr.Pieces) < 3 {
				continue
			}
			source, dest := &expr.Pieces[0], &expr.Pieces[1]
			count, err := m.EvalInt(&expr.Pieces[2])
			if err != nil {
				return err
			}
			if expr.Tag == 1 {
				from, err := m.StrTarget(source)
				if err != nil {
					return err
				}
				to, err := m.StrTarget(dest)
				if err != nil {
					return err
				}
				for i := 0; i < int(count); i++ {
					target := offsetStr(from, i)
					value, _ := saved.String(target.Bank, target.Index, frame)
					if err := m.WriteString(offsetStr(to, i), value); err != nil {
						return err
					}
				}
			} else {
				from, err := m.IntTarget(source)
				if err != nil {
					return err
				}
				to, err := m.IntTarget(dest)
				if err != nil {
					return err
				}
				for i := int32(0); i < count; i++ {
					target := offsetTarget(from, i)
					var value int32
					if !target.Store && target.Mem.Bank <= 5 {
						value, _ = saved.Int(target.Mem, frame)
					} else if value, err = m.GetTarget(target); err != nil {
						return err
					}
					if err := m.SetTarget(offsetTarget(to, i), value); err != nil {
						return err
					}
				}
			}
		}
		m.Store = 1
		break
	}
	return nil
}
