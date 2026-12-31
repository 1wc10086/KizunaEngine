package vm

import (
	"kizuna/enginego/brand/reallive/format"
)

// Flow control: goto/gosub families (modules 0:1, 0:5 and 0:6),
// jump/farcall, returns and the *_with argument-passing calls.

// isGosub reports whether a flow opcode is a gosub (as opposed to a goto).
func isGosub(command *format.Command) bool {
	opcode := command.Op.Opcode
	return opcode >= 5 && opcode <= 9 || opcode == 16
}

func transfer(m *Machine, command *format.Command, target int) Next {
	if isGosub(command) {
		m.Gosub(target)
	} else {
		m.Goto(target)
	}
	return NextJumped
}

// flow executes commands with pointer operands.
func flow(m *Machine, command *format.Command) (Next, error) {
	switch command.Kind {
	case format.CommandGoto:
		return transfer(m, command, command.Target), nil
	case format.CommandGotoIf:
		value := int32(1)
		if command.Condition != nil {
			evaluated, err := m.EvalInt(command.Condition)
			if err != nil {
				return NextAdvance, err
			}
			value = evaluated
		}
		// `_if` opcodes are 1 and 6 in module 1, `_unless` 2 and 7;
		// module 6 numbers its `goto_if` 0.
		unless := command.Op.Opcode == 2 || command.Op.Opcode == 7
		if (value != 0) != unless {
			return transfer(m, command, command.Target), nil
		}
		return NextAdvance, nil
	case format.CommandGotoOn:
		value, err := m.EvalInt(&command.Value)
		if err != nil {
			return NextAdvance, err
		}
		if value >= 0 && int(value) < len(command.Targets) {
			return transfer(m, command, command.Targets[value]), nil
		}
		return NextAdvance, nil
	case format.CommandGotoCase:
		value, err := m.EvalInt(&command.Value)
		if err != nil {
			return NextAdvance, err
		}
		for i, target := range command.Targets {
			matched := command.Cases[i] == nil
			if !matched {
				caseValue, err := m.EvalInt(command.Cases[i])
				if err != nil {
					return NextAdvance, err
				}
				matched = caseValue == value
			}
			if matched {
				return transfer(m, command, target), nil
			}
		}
		return NextAdvance, errGotoCaseNoMatch
	case format.CommandGosubWith:
		integers, strings, err := withArguments(m, command.Params)
		if err != nil {
			return NextAdvance, err
		}
		m.Gosub(command.Target)
		m.WriteWithArguments(integers, strings)
		return NextJumped, nil
	case format.CommandSelect:
		return selectCommand(m, command)
	default:
		return dispatchPlainFlow(m, command)
	}
}

var errGotoCaseNoMatch = &vmError{"vm: goto_case without a matching or default case"}

type vmError struct{ message string }

func (e *vmError) Error() string { return e.message }

// withArguments reads *_with arguments: `a\x00 int` or `a\x01 str`
// specials (plain values are accepted too).
func withArguments(m *Machine, params []format.Param) ([]int32, []string, error) {
	var integers []int32
	var stringsOut []string
	for i := range params {
		value := &params[i].Value
		if value.Kind == format.ExprSpecial && value.Tag == 1 {
			text := ""
			if len(value.Pieces) > 0 {
				evaluated, err := m.EvalStr(&value.Pieces[0])
				if err != nil {
					return nil, nil, err
				}
				text = evaluated
			}
			stringsOut = append(stringsOut, text)
			continue
		}
		if value.Kind == format.ExprSpecial {
			number := int32(0)
			if len(value.Pieces) > 0 {
				evaluated, err := m.EvalInt(&value.Pieces[0])
				if err != nil {
					return nil, nil, err
				}
				number = evaluated
			}
			integers = append(integers, number)
			continue
		}
		if value.IsString() {
			text, err := m.EvalStr(value)
			if err != nil {
				return nil, nil, err
			}
			stringsOut = append(stringsOut, text)
		} else {
			number, err := m.EvalInt(value)
			if err != nil {
				return nil, nil, err
			}
			integers = append(integers, number)
		}
	}
	return integers, stringsOut, nil
}

// dispatchPlainFlow executes plain-encoded commands of the flow modules.
func dispatchPlainFlow(m *Machine, command *format.Command) (Next, error) {
	op := command.Op
	switch op.Opcode {
	// ret / ret_with
	case 10:
		return NextJumped, m.ReturnFromGosub()
	case 17:
		if op.Module != 6 && op.Overload == 0 && len(command.Params) > 0 {
			value, err := m.EvalInt(&command.Params[0].Value)
			if err != nil {
				return NextAdvance, err
			}
			m.Store = value
		}
		return NextJumped, m.ReturnFromGosub()
	// jump
	case 11:
		scene, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		entrypoint, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		return NextJumped, m.Jump(scene, entrypoint)
	// farcall
	case 12:
		scene, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		entrypoint, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		return NextJumped, m.Farcall(scene, entrypoint)
	// rtl / rtl_with
	case 13:
		return NextJumped, m.ReturnFromFarcall()
	case 19:
		if op.Module != 6 && op.Overload == 0 && len(command.Params) > 0 {
			value, err := m.EvalInt(&command.Params[0].Value)
			if err != nil {
				return NextAdvance, err
			}
			m.Store = value
		}
		return NextJumped, m.ReturnFromFarcall()
	// farcall_with
	case 18:
		scene, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		entrypoint, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if len(command.Params) < 2 {
			return NextAdvance, &vmError{"vm: farcall_with needs a target"}
		}
		integers, stringsOut, err := withArguments(m, command.Params[2:])
		if err != nil {
			return NextAdvance, err
		}
		if err := m.Farcall(scene, entrypoint); err != nil {
			return NextAdvance, err
		}
		m.WriteWithArguments(integers, stringsOut)
		return NextJumped, nil
	// RETURN_L_FLAG_SET(index, value)
	case 100:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.PushIntValueUp(index, value)
	// RETURN_L_FLAG_SETS((index, value)...), RETURN_K_FLAG_SETS((index,
	// string)... or (index, value)...)
	case 102, 103:
		for at := 0; at < len(command.Params); at++ {
			pieces, err := m.ComplexParam(command, at)
			if err != nil {
				return NextAdvance, err
			}
			if len(pieces) < 2 {
				continue
			}
			index, err := m.EvalInt(&pieces[0])
			if err != nil {
				return NextAdvance, err
			}
			if op.Opcode == 103 && pieces[1].IsString() {
				value, err := m.EvalStr(&pieces[1])
				if err != nil {
					return NextAdvance, err
				}
				if err := m.PushStringValueUp(index, value); err != nil {
					return NextAdvance, err
				}
			} else if op.Opcode == 103 {
				value, err := m.EvalInt(&pieces[1])
				if err != nil {
					return NextAdvance, err
				}
				if err := m.PushStringValueUp(index, itoa(value, -1)); err != nil {
					return NextAdvance, err
				}
			} else {
				value, err := m.EvalInt(&pieces[1])
				if err != nil {
					return NextAdvance, err
				}
				if err := m.PushIntValueUp(index, value); err != nil {
					return NextAdvance, err
				}
			}
		}
		return NextAdvance, nil
	// pushStringValueUp
	case 101:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.PushStringValueUp(index, value)
	default:
		return m.Unimplemented(command)
	}
}
