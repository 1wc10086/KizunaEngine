package vm

import (
	"kizuna/enginego/brand/reallive/format"
)

// Selections: options listed in a text window (select, select_w),
// #SELBTN buttons (select_s) and button objects (select_objbtn).
//
// All five option effects are honoured: colour(n), title (shown but not
// selectable), hide, blank (an empty unselectable slot) and cursor (initial
// highlight). Each applies when its condition is absent or true. The store
// register receives the option's position in the source, hidden options
// included.

// Choice is an option after its conditions were evaluated.
type Choice struct {
	// Index is the position in the source (the value stored on selection).
	Index int
	Text  string
	// Enabled is false for title and blank options.
	Enabled bool
	// Blank occupies a slot without text.
	Blank  bool
	Colour *int32
}

// evaluateSelect evaluates options; it returns the visible ones and the
// initial cursor.
func evaluateSelect(m *Machine, sel *format.Select) ([]Choice, *int, error) {
	var choices []Choice
	var cursor *int
	for index := range sel.Options {
		option := &sel.Options[index]
		value, err := m.EvalStr(&option.Text)
		if err != nil {
			return nil, nil, err
		}
		choice := Choice{Index: index, Text: value, Enabled: true}
		hidden := false
		for i := range option.Conditions {
			condition := &option.Conditions[i]
			applies := true
			if condition.Condition != nil {
				evaluated, err := m.EvalInt(condition.Condition)
				if err != nil {
					return nil, nil, err
				}
				applies = evaluated != 0
			}
			if !applies {
				continue
			}
			var argument *int32
			if condition.Argument != nil {
				evaluated, err := m.EvalInt(condition.Argument)
				if err != nil {
					return nil, nil, err
				}
				argument = &evaluated
			}
			switch condition.Effect {
			case format.SelectEffectColour:
				colour := int32(0)
				if argument != nil {
					colour = *argument
				}
				choice.Colour = &colour
			case format.SelectEffectTitle:
				choice.Enabled = false
				if argument != nil {
					choice.Colour = argument
				}
			case format.SelectEffectHide:
				hidden = true
			case format.SelectEffectBlank:
				choice.Blank = true
				choice.Enabled = false
			case format.SelectEffectCursor:
				position := len(choices)
				cursor = &position
			default:
				m.NoteUnimplemented("select effect")
			}
		}
		if !hidden {
			choices = append(choices, choice)
		}
	}
	return choices, cursor, nil
}

// Selection is what the host renders while a selection runs.
type Selection struct {
	Choices []Choice
	// Highlighted is the hovered/initial option, -1 for none.
	Highlighted int
	Pressed     bool
	// Result is the chosen source index, or -1 while waiting. The host
	// writes it through Machine.Choose; the running SelectOp reads it.
	Result int
	// Window is the message window the options are laid out in (-1 for the
	// standalone #SELBTN layout).
	Window int
}

// selectCommand is the flow-encoded select element.
func selectCommand(m *Machine, command *format.Command) (Next, error) {
	savepoint := func() {
		if m.ShouldSetSavepoint(SavepointSelcom) {
			m.MarkSavepoint()
		}
	}
	savepoint()
	switch command.Op.Opcode {
	case 0, 1:
		return NextAdvance, SelWindowSelect(m, &command.Select, command.Op.Opcode == 0)
	case 2, 3:
		return NextAdvance, SelButtonSelect(m, &command.Select)
	default:
		m.NoteUnimplemented("select variant")
		return NextAdvance, SelWindowSelect(m, &command.Select, false)
	}
}

// dispatchSel executes module 0:2 commands.
func dispatchSel(m *Machine, command *format.Command) (Next, error) {
	if command.Kind == format.CommandSelect {
		return selectCommand(m, command)
	}
	switch command.Op.Opcode {
	case 4, 14:
		if m.ShouldSetSavepoint(SavepointSelcom) {
			m.MarkSavepoint()
		}
		group, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.PushLongOp(SelNewObjectButtonSelect(group, command.Op.Opcode == 14))
	case 20:
		// objbtn_init has no state to prepare.
	case 21, 23:
		m.Sys.finishPolledButtons()
	case 22, 122:
		group, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.finishPolledButtons()
		polled := SelNewPolledButtons(group)
		polled.RightClick = command.Op.Opcode == 122
		polled.Update(m.Sys)
		m.Sys.PolledButtons = polled
	case 30, 31, 32, 33, 34, 35, 36:
		m.Store = -1
		if polled := m.Sys.PolledButtons; polled != nil {
			opcode := command.Op.Opcode
			var right *bool
			if opcode >= 33 {
				rightClick := opcode >= 35
				right = &rightClick
			}
			switch {
			case opcode == 30:
				m.Store = polled.Hovered()
			case opcode%2 == 1:
				m.Store = polled.Pushed(right)
			default:
				m.Store = polled.TakeDecided(right)
			}
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// Choose records the player's decision. The host calls it from core.Engine.
// Choose; the next Run consumes it.
func (m *Machine) Choose(index uint32) {
	if m.Sys.Selection == nil {
		return
	}
	if int(index) < len(m.Sys.Selection.Choices) {
		m.Sys.Selection.Result = m.Sys.Selection.Choices[index].Index
	} else {
		m.Sys.Selection.Result = int(index)
	}
}
