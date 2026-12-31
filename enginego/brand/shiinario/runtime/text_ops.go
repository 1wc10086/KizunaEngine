package runtime

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core"
)

// currentTextRecord maps a task's TextRecord to a valid record index, defaulting
// to 0 like the engine's record 0.
func (m *Machine) currentTextRecord(task *vm.Task) int {
	record := int(task.TextRecord)
	if record < 0 || record >= m.textRecords {
		return 0
	}
	return record
}

// textOrigin returns the layout origin of a record.
func (m *Machine) textOrigin(record int) textPosition {
	return m.textPos[record]
}

// displaySurface is the engine global that names the surface 0084 presents.
func (m *Machine) displaySurface() int32 { return m.EngineGlobal(0x13B43E4) }

func (m *Machine) registerText() {
	// 0096 n: the task's text record.
	m.handlers.registerBase(0x0096, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		record, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if record < 0 || int(record) >= m.textRecords {
			return StatusScriptError, fmt.Errorf("runtime: text record %d", record)
		}
		task.TextRecord = uint32(record)
		return StatusOK, nil
	})
	// 0078 x, y: the text position and left margin.
	m.handlers.registerBase(0x0078, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		x, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		y, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		m.textPos[m.currentTextRecord(task)] = textPosition{X: int(x), Y: int(y), Left: int(x)}
		return StatusOK, nil
	})
	// 0079 x, y: where the record's text is.
	m.handlers.registerBase(0x0079, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		origin := m.textOrigin(m.currentTextRecord(task))
		if err := m.argStore(task, instruction, 0, int32(origin.X)); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(origin.Y)))
	})
	// 0084 surface, text: lay out and draw the whole text now. This machine
	// emits the semantic run immediately and presents when the surface is the
	// display surface; glyph layout stays with the host overlay.
	m.handlers.registerBase(0x0084, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		surface, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		textAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadString(uint32(textAddress))
		if err != nil {
			return StatusScriptError, err
		}
		record := m.currentTextRecord(task)
		origin := m.textOrigin(record)
		task.TextSurface = uint32(surface)
		m.textPending[task.Slot] = pendingText{
			Text:      []byte(text),
			Record:    record,
			Surface:   int(surface),
			X:         origin.X,
			Y:         origin.Y,
			Left:      origin.Left,
			Immediate: true,
		}
		pending := m.textPending[task.Slot]
		delete(m.textPending, task.Slot)
		m.EmitText([]core.TextRun{m.textRun(pending)})
		if surface == m.displaySurface() {
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	// 0083 surface, text: draw the text over the next rounds. The task waits
	// on FlagTextWait; StepTaskText sends one semantic run per scheduler step.
	m.handlers.registerBase(0x0083, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		surface, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		textAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadString(uint32(textAddress))
		if err != nil {
			return StatusScriptError, err
		}
		record := m.currentTextRecord(task)
		origin := m.textOrigin(record)
		task.TextSurface = uint32(surface)
		task.TextRecord = uint32(record)
		m.textPending[task.Slot] = pendingText{
			Text:    []byte(text),
			Record:  record,
			Surface: int(surface),
			X:       origin.X,
			Y:       origin.Y,
			Left:    origin.Left,
		}
		task.Flags |= vm.FlagTextWait
		// Text started is text progressing: the frame does not end before its
		// first step (ScnVm sets m_textWentOn here).
		m.textWentOn = true
		return StatusOK, nil
	})
	// 00A0 text: set the text without starting a timed draw. The base machine
	// records it as an immediate semantic run; a text family package can
	// implement record snapshots.
	m.handlers.registerBase(0x00A0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		textAddress, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadString(uint32(textAddress))
		if err != nil {
			return StatusScriptError, err
		}
		origin := m.textOrigin(m.currentTextRecord(task))
		pending := pendingText{
			Text:   []byte(text),
			Record: m.currentTextRecord(task),
			X:      origin.X,
			Y:      origin.Y,
			Left:   origin.Left,
		}
		m.EmitText([]core.TextRun{m.textRun(pending)})
		return StatusOK, nil
	})
}
