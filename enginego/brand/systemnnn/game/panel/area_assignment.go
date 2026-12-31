package panel

// Original panel modes. The date card is mode 50 and lives in runtime.
const (
	// SelectionMode is the AREA ASSIGNMENT map.
	SelectionMode = 51
	// ResultMode is the script-computed result screen.
	ResultMode = 52
)

// Button is one original animated button's presentation state.
//
// State 0 is idle, 1 hovered, 2 pressed; character icons use 4 while the
// dragged icon is detached. Phase is the ping-pong atlas counter, and an
// activated button (the action button only) counts up to 9*slow_pattern.
type Button struct {
	State          int
	Phase          int
	ActivatedCount int
	Activated      bool
	Ready          bool
}

// ResultRow is one character whose state changed, in ascending character order.
type ResultRow struct {
	Character int
	Base      int
	Gain      int
}

// AssignmentState mirrors AreaAssignment::State, the serializable snapshot
// used for drag/return restoration. Use NewAssignmentState to obtain the
// reference defaults; the Go zero value is not equivalent (Mode would be 0).
type AssignmentState struct {
	Mode               int
	Memory             AssignmentMemory
	Values             AssignmentValues
	Characters         [4]Button
	Areas              [9]Button
	Symbols            [9]Button
	Action             Button
	Menu               Button
	Selected           int
	PointerX, PointerY int
	Pulse              int
	AreaFrame          int
	ResultPulse        int
	ResultCount        int
	FadeIn             int
	FadeOut            int
	ExitDelay          int
	PendingSystemMode  int
	SuppressFade       bool
	Finished           bool
	SystemDispatched   bool
	Results            []ResultRow
	ResultIndex        uint
	ResultHold         bool
	ResultFlash        bool
	AreaChanged        bool
	AreaHold           bool
	ResultAreaState    [9]int
}

// NewAssignmentState returns the reference member initializers: map mode,
// hidden pointer, unstarted animation counters and the ten-frame entrance.
func NewAssignmentState() AssignmentState {
	return AssignmentState{
		Mode:        SelectionMode,
		Selected:    -1,
		PointerX:    -1,
		PointerY:    -1,
		Pulse:       -1,
		AreaFrame:   -1,
		ResultPulse: -1,
		ResultCount: -1,
		FadeIn:      10,
		FadeOut:     -1,
	}
}

// AreaAssignment is the map/result panel state machine. The host owns image
// loading, presentation, input scaling and script suspension.
type AreaAssignment struct {
	state AssignmentState
}

// Enter creates the map (SelectionMode) or result screen (ResultMode) from
// script values and a PC EXT memory image.
//
// memory is optional like the C++ default argument; only the first is used.
// The reference captures variable baselines only on a fresh entry: a resumed
// memory (PC load or menu return) keeps its saved baselines.
func Enter(mode int, values AssignmentValues, memory ...AssignmentMemory) (*AreaAssignment, bool) {
	var m AssignmentMemory
	if len(memory) != 0 {
		m = memory[0]
	}
	if (mode != SelectionMode && mode != ResultMode) || !validValues(values) || !validMemory(m) {
		return nil, false
	}
	result := &AreaAssignment{state: NewAssignmentState()}
	s := &result.state
	s.Mode = mode
	s.Values = values
	s.Memory = m
	if mode == SelectionMode {
		s.Memory.Choosing = true
	}
	if !m.Resume {
		for i := 0; i < 4; i++ {
			value := 0
			if values.CharacterVisible[i] {
				value = values.Position[i]
			}
			s.Memory.Origin[i] = int32(value)
			s.Memory.Destination[i] = int32(value)
		}
	}
	if mode == SelectionMode && !m.Resume {
		for i := 0; i < 9; i++ {
			s.Memory.PreviousAreaState[i] = 0
			if !values.AreaVisible[i] {
				continue // The PC retains a hidden area's target slot.
			}
			s.Memory.AreaTarget[i] = int32(values.AreaTarget[i])
			if s.Memory.AreaTarget[i] != 0 {
				s.Memory.PreviousAreaState[i] = int32(values.AreaState[i])
			}
		}
		for i := 5; i < 29; i++ {
			s.Memory.PreviousCharacterState[i] = int32(values.CharacterState[i])
		}
	}
	if mode == ResultMode {
		for i := 5; i < 29; i++ {
			if values.Gain[i] <= 0 {
				continue
			}
			if values.Submission[i] < 0 ||
				m.PreviousCharacterState[i] < 1 || m.PreviousCharacterState[i] > 3 ||
				values.CharacterState[i] < 1 || values.CharacterState[i] > 3 {
				return nil, false
			}
			s.Results = append(s.Results, ResultRow{Character: i, Base: values.Submission[i], Gain: values.Gain[i]})
		}
		for i := 0; i < 9; i++ {
			if values.AreaVisible[i] && m.AreaTarget[i] != 0 {
				s.ResultAreaState[i] = values.AreaState[i]
			}
		}
	}
	for i := 0; i < 9; i++ {
		if !values.AreaVisible[i] || s.Memory.AreaTarget[i] == 0 {
			continue
		}
		value := s.ResultAreaState[i]
		if mode == SelectionMode {
			value = int(s.Memory.PreviousAreaState[i])
		}
		if value < 0 || value > 6 {
			return nil, false
		}
	}
	s.SuppressFade = m.SuppressEntrance
	s.Memory.Resume = false
	s.Memory.SuppressEntrance = false
	return result, true
}

// Restore validates a snapshot and adopts it. Malformed counters, button
// phases, result rows or cross-mode fields are rejected rather than clamped,
// so a corrupt save can never drive a negative atlas coordinate.
func Restore(state AssignmentState) (*AreaAssignment, bool) {
	if !validValues(state.Values) || !validMemory(state.Memory) ||
		(state.Mode != SelectionMode && state.Mode != ResultMode) ||
		state.Selected < -1 || state.Selected > 3 || state.Selected == 2 ||
		state.Pulse < -1 || state.Pulse > 15 ||
		state.AreaFrame < -1 || state.AreaFrame >= 16*state.Values.SlowPattern ||
		state.ResultPulse < -1 || state.ResultPulse > 15 ||
		state.ResultCount < -1 || state.FadeIn < 0 || state.FadeIn > 10 ||
		state.FadeOut < -1 || state.FadeOut > 10 ||
		state.ExitDelay < 0 || state.ExitDelay > 11 || len(state.Results) > 24 ||
		state.ResultIndex > uint(len(state.Results)) ||
		(state.PendingSystemMode != 0 && state.PendingSystemMode != 5 && state.PendingSystemMode != 6 &&
			state.PendingSystemMode != 12 && state.PendingSystemMode != 13) {
		return nil, false
	}
	if (state.Mode == SelectionMode && (len(state.Results) != 0 || state.ResultIndex != 0)) ||
		(state.Mode == ResultMode && (state.Selected >= 0 || state.PendingSystemMode != 0)) ||
		(state.Selected >= 0 && !state.Values.CharacterVisible[state.Selected]) {
		return nil, false
	}
	previous := 0
	for _, row := range state.Results {
		if row.Character <= previous || row.Character < 5 || row.Character >= 29 ||
			indexOfCharacterID(row.Character) < 0 {
			return nil, false
		}
		id := row.Character
		if row.Base < 0 || row.Base != state.Values.Submission[id] || row.Gain != state.Values.Gain[id] ||
			row.Gain <= 0 ||
			state.Memory.PreviousCharacterState[id] < 1 || state.Memory.PreviousCharacterState[id] > 3 ||
			state.Values.CharacterState[id] < 1 || state.Values.CharacterState[id] > 3 {
			return nil, false
		}
		previous = row.Character
	}
	// The hold counter is bounded by the fixed original phases, not by the
	// script gain: a huge gain cannot extend the hold or flash windows.
	countLimit := 59
	if state.AreaHold {
		countLimit = 40
	}
	if int(state.ResultIndex) < len(state.Results) {
		row := state.Results[state.ResultIndex]
		if state.ResultHold && state.ResultFlash {
			return nil, false
		}
		switch {
		case state.ResultFlash:
			countLimit = 19
		case state.ResultHold:
			countLimit = 49
		default:
			countLimit = row.Gain*5 - 1
		}
		if (state.ResultFlash || state.ResultHold) && state.ResultCount < 0 {
			return nil, false
		}
	} else if state.ResultFlash {
		return nil, false
	}
	if state.ResultCount > countLimit {
		return nil, false
	}
	for _, value := range state.ResultAreaState {
		if value < 0 || value > 6 {
			return nil, false
		}
	}
	if state.Mode == SelectionMode {
		for i := 0; i < 9; i++ {
			if state.Values.AreaVisible[i] && state.Memory.AreaTarget[i] != 0 &&
				(state.Memory.PreviousAreaState[i] < 0 || state.Memory.PreviousAreaState[i] > 6) {
				return nil, false
			}
		}
	}
	buttonOK := func(b Button, frames int, action bool) bool {
		if b.State < 0 || b.State > 4 || b.Phase < 0 ||
			(frames != 0 && b.Phase >= frames*2*state.Values.SlowPattern) ||
			(frames == 0 && b.Phase != 0) {
			return false
		}
		if (frames == 8 && b.State == 3) || (frames != 8 && b.State > 2) {
			return false
		}
		if !action {
			return !b.Activated && !b.Ready && b.ActivatedCount == 0
		}
		return b.ActivatedCount >= 0 && b.ActivatedCount <= 9*state.Values.SlowPattern &&
			(!b.Ready || (b.Activated && b.ActivatedCount == 9*state.Values.SlowPattern))
	}
	for _, button := range state.Characters {
		if !buttonOK(button, 8, false) {
			return nil, false
		}
	}
	for _, button := range state.Areas {
		if !buttonOK(button, 0, false) {
			return nil, false
		}
	}
	for _, button := range state.Symbols {
		if !buttonOK(button, 0, false) {
			return nil, false
		}
	}
	if !buttonOK(state.Action, 10, true) || !buttonOK(state.Menu, 0, false) {
		return nil, false
	}
	// The C++ snapshot copies the result vector. Keep value semantics so a
	// caller mutating its original slice cannot change a restored panel.
	state.Results = append([]ResultRow(nil), state.Results...)
	return &AreaAssignment{state: state}, true
}

// State returns a snapshot of the panel state. Results shares its backing
// slice with the panel; treat it as read-only.
func (a *AreaAssignment) State() AssignmentState {
	return a.state
}

// Memory returns the current PC EXT memory image.
func (a *AreaAssignment) Memory() AssignmentMemory {
	return a.state.Memory
}

// CanOpenSystemMenu reports whether the system menu may be opened now.
func (a *AreaAssignment) CanOpenSystemMenu() bool {
	s := &a.state
	return s.Mode == SelectionMode && s.Selected < 0 && !s.Action.Activated &&
		s.FadeOut < 0 && s.PendingSystemMode == 0 && !s.Finished
}

// CanSave reports whether a PC save may be taken now. A pending system mode
// keeps the state savable even while the exit fade runs.
func (a *AreaAssignment) CanSave() bool {
	s := &a.state
	return s.Mode == SelectionMode && s.Selected < 0 && !s.Action.Activated && !s.Finished &&
		(s.FadeOut < 0 || s.PendingSystemMode != 0)
}

// indexOfCharacterID returns the portrait order index, or -1.
func indexOfCharacterID(character int) int {
	for i, id := range characterIDs {
		if id == character {
			return i
		}
	}
	return -1
}
