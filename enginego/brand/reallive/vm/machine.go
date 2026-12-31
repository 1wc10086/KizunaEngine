// Package vm is the RealLive virtual machine: call stack, instruction
// dispatch and expression evaluation, ported from siglus_rs (MPL-2.0).
//
// Execution is cooperative. Machine.Run executes instructions until a long
// operation (text output waiting for a click, a timed wait, a transition, a
// selection, ...) reports that it needs another frame. Long operations live
// on their own stack above the call stack; they are popped when they finish.
package vm

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	siglusformat "kizuna/enginego/brand/siglus/format"
)

// FrameKind is the reason a call frame was pushed.
type FrameKind uint8

const (
	// FrameRoot is the initial frame.
	FrameRoot FrameKind = iota
	// FrameGosub is a gosub-with frame.
	FrameGosub
	// FrameFarcall is a cross-scene call.
	FrameFarcall
)

// Frame is one call-stack entry.
type Frame struct {
	Scenario *format.Scenario
	IP       int
	Kind     FrameKind
	Vars     *FrameMemory
}

// NewFrame builds a frame at an element index.
func NewFrame(scenario *format.Scenario, ip int, kind FrameKind) *Frame {
	return &Frame{Scenario: scenario, IP: ip, Kind: kind, Vars: NewFrameMemory()}
}

// LongOp is an operation that spans several frames.
type LongOp interface {
	// Step advances the operation; true when it has finished.
	Step(machine *Machine) (bool, error)
	// Name identifies the operation in diagnostics.
	Name() string
}

type longOpEntry struct {
	started int
	op      LongOp
}

// Next is what an opcode did to the instruction pointer.
type Next uint8

const (
	// NextAdvance continues with the following instruction.
	NextAdvance Next = iota
	// NextJumped means the opcode moved the instruction pointer itself.
	NextJumped
)

// IntTarget is a writable integer location: memory or the store register.
type IntTarget struct {
	Store bool
	Mem   IntRef
}

// Diagnostics records runtime problems without aborting play.
type Diagnostics struct {
	// Unimplemented counts unimplemented opcodes by name.
	Unimplemented map[string]int
	// Errors are runtime errors with their location.
	Errors []string
}

// Machine executes one RealLive scenario thread.
type Machine struct {
	Archive     *format.Archive
	Gameexe     *format.Gameexe
	Memory      *Memory
	Stack       []*Frame
	LongOps     []longOpEntry
	Store       int32
	Halted      bool
	Line        int32
	Sys         *Sys
	Diagnostics Diagnostics
	Instructions uint64
	databases map[int32]*siglusformat.DBSDatabase
	dlls Dlls

	// SavepointStack is the call stack at the last savepoint.
	SavepointStack []*Frame
	MarkSavepoints bool
	// YieldFrame is set by opcodes that must end the current frame
	// (e.g. refresh).
	YieldFrame bool
	// HaltOnError stops on the first runtime error instead of skipping the
	// instruction.
	HaltOnError bool
	// Interrupt is SetInterrupt(scenario, entrypoint): called once per frame.
	Interrupt          *[2]int32
	InInterrupt        bool
	InterruptSuspended bool
	// SavedInMemory holds slot saves when persistence is disabled.
	SavedInMemory map[int32][]byte
	// LatestSave is the slot most recently saved to, or -1.
	LatestSave int32
	// PreviousSelection is state at the last selection (ReturnPrevSelect).
	PreviousSelection []byte
	// SelpointAuto is SET_SELPOINTMOD_* (#INIT_SELPOINT_USE).
	SelpointAuto bool
	// JustLoaded is CHECK_JUST_AFTER_LOAD.
	JustLoaded bool
}

// instructionBudget bounds one Run call so a script stuck in a tight loop
// cannot block the frame forever.
const instructionBudget = 200_000

// NewMachine builds the VM for an archive. It starts at #SEEN_START (when
// present) or the first scenario.
func NewMachine(archive *format.Archive, gameexe *format.Gameexe, sys *Sys) (*Machine, error) {
	start, ok := int32(0), false
	if scene, found := gameexe.Int("SEEN_START"); found && archive.Contains(scene) {
		start, ok = scene, true
	}
	if !ok {
		start, ok = archive.First()
	}
	if !ok {
		return nil, fmt.Errorf("vm: the archive has no scenarios")
	}
	scenario, err := archive.Scenario(start)
	if err != nil {
		return nil, err
	}
	selpointAuto := gameexe.IntOr("INIT_SELPOINT_USE", 1) != 0
	machine := &Machine{
		Archive:        archive,
		Gameexe:        gameexe,
		Memory:         NewMemory(),
		Stack:          []*Frame{NewFrame(scenario, 0, FrameRoot)},
		MarkSavepoints: true,
		LatestSave:     -1,
		SelpointAuto:   selpointAuto,
		Sys:            sys,
		Diagnostics:    Diagnostics{Unimplemented: make(map[string]int)},
	}
	for _, entry := range gameexe.Filter("DLL.") {
		slot, validSlot := entry.KeyNumber(1)
		name, validName := entry.Str(0)
		if validSlot && validName {
			machine.dlls.DllLoad(slot, name)
		}
	}
	machine.initLocalMemory()
	machine.initGlobalMemory()
	machine.MarkSavepoint()
	return machine, nil
}

// InitLocalMemory applies #A[...], #S[...] and #LOCALNAME.x initial values.
func (m *Machine) InitLocalMemory() { m.applyMemoryInitializers(true) }

// InitGlobalMemory applies #G[...], #Z[...], #M[...] and #NAME.x initial
// values (overwritten by the global save when one exists).
func (m *Machine) InitGlobalMemory() { m.applyMemoryInitializers(false) }

func (m *Machine) initLocalMemory()  { m.InitLocalMemory() }
func (m *Machine) initGlobalMemory() { m.InitGlobalMemory() }

func (m *Machine) applyMemoryInitializers(local bool) {
	for i := range m.Gameexe.Entries() {
		entry := &m.Gameexe.Entries()[i]
		key := entry.Key
		prefix := "NAME."
		if local {
			prefix = "LOCALNAME."
		}
		if strings.HasPrefix(key, prefix) {
			letters := key[len(prefix):]
			if index, ok := NameIndex(letters); ok {
				if value, ok := entry.Str(0); ok {
					m.Memory.SetName(local, index, value)
				}
			}
			continue
		}
		open := strings.IndexByte(key, '[')
		if open < 0 || !strings.HasSuffix(key, "]") {
			continue
		}
		bank := key[:open]
		indexText := strings.TrimSpace(key[open+1 : len(key)-1])
		var index int32
		if _, err := fmt.Sscanf(indexText, "%d", &index); err != nil {
			continue
		}
		switch bank {
		case "S", "M":
			if (bank == "S") != local {
				continue
			}
			bankByte := format.BankStrS
			if bank == "M" {
				bankByte = format.BankStrM
			}
			value, _ := entry.Str(0)
			if err := m.Memory.SetString(bankByte, index, value, NewFrameMemory()); err != nil {
				m.Report(fmt.Sprintf("Gameexe #%s: %v", key, err))
			}
		default:
			// `A`, `AB`, `A2B`, `A4B`, `A8B` (keys are upper-cased).
			if bank == "" {
				continue
			}
			name := string(bank[0]) + strings.ToLower(bank[1:])
			reference, ok := NamedIntRef(name, index)
			if !ok {
				continue
			}
			isLocal := reference.Bank <= 5
			if isLocal != local || reference.Bank == BankL {
				continue
			}
			value, _ := entry.Int(0)
			if err := m.Memory.SetInt(reference, value, NewFrameMemory()); err != nil {
				m.Report(fmt.Sprintf("Gameexe #%s: %v", key, err))
			}
		}
	}
}

// Frame is the current call frame.
func (m *Machine) Frame() *Frame { return m.Stack[len(m.Stack)-1] }

// Scenario is the running scenario.
func (m *Machine) Scenario() *format.Scenario { return m.Frame().Scenario }

// SceneNumber is the running scenario number (-1 without frames).
func (m *Machine) SceneNumber() int32 {
	if len(m.Stack) == 0 {
		return -1
	}
	return m.Frame().Scenario.Number
}

// Nls is the encoding of the running scenario's text.
func (m *Machine) Nls() format.Nls {
	if len(m.Stack) == 0 {
		return m.Archive.Nls
	}
	return m.Frame().Scenario.Nls
}

// PushLongOp starts a long operation above the current frame.
func (m *Machine) PushLongOp(op LongOp) {
	m.LongOps = append(m.LongOps, longOpEntry{started: len(m.Stack), op: op})
}

// CurrentLongOp is the running long operation, if one is on top.
func (m *Machine) CurrentLongOp() LongOp {
	if len(m.LongOps) == 0 {
		return nil
	}
	entry := m.LongOps[len(m.LongOps)-1]
	if entry.started != len(m.Stack) {
		return nil
	}
	return entry.op
}

// ClearLongOps drops every pending long operation (menus, load).
func (m *Machine) ClearLongOps() { m.LongOps = nil }

// Halt stops the machine.
func (m *Machine) Halt() { m.Halted = true }

// Advance moves to the next element, halting at the end of the script.
func (m *Machine) Advance() {
	frame := m.Frame()
	frame.IP++
	if frame.IP >= len(frame.Scenario.Script.Elements) {
		m.Halted = true
	}
}

// Goto moves the instruction pointer.
func (m *Machine) Goto(index int) {
	frame := m.Frame()
	frame.IP = index
	if index >= len(frame.Scenario.Script.Elements) {
		m.Halted = true
	}
}

// Gosub calls an element index, resuming the caller after the call.
func (m *Machine) Gosub(index int) {
	m.Frame().IP++
	scenario := m.Scenario()
	m.Stack = append(m.Stack, NewFrame(scenario, index, FrameGosub))
}

// ReturnFromGosub pops a gosub frame.
func (m *Machine) ReturnFromGosub() error {
	if m.Frame().Kind != FrameGosub {
		return fmt.Errorf("vm: ret without a matching gosub")
	}
	m.Stack = m.Stack[:len(m.Stack)-1]
	return nil
}

func (m *Machine) resolveEntrypoint(scene, entrypoint int32) (*format.Scenario, int, error) {
	scenario, err := m.Archive.Scenario(scene)
	if err != nil {
		return nil, 0, fmt.Errorf("jump to SEEN%04d: %w", scene, err)
	}
	ip, ok := scenario.Entrypoint(entrypoint)
	if !ok {
		return nil, 0, fmt.Errorf("vm: SEEN%04d has no entrypoint %d", scene, entrypoint)
	}
	return scenario, ip, nil
}

// Jump replaces the current frame's scenario and instruction pointer.
func (m *Machine) Jump(scene, entrypoint int32) error {
	scenario, ip, err := m.resolveEntrypoint(scene, entrypoint)
	if err != nil {
		return err
	}
	frame := m.Frame()
	frame.Scenario = scenario
	frame.IP = ip
	return nil
}

// Farcall pushes a cross-scene call frame.
func (m *Machine) Farcall(scene, entrypoint int32) error {
	scenario, ip, err := m.resolveEntrypoint(scene, entrypoint)
	if err != nil {
		return err
	}
	m.Frame().IP++
	if entrypoint == 0 && m.ShouldSetSavepoint(SavepointSeenTop) {
		m.MarkSavepoint()
	}
	m.Stack = append(m.Stack, NewFrame(scenario, ip, FrameFarcall))
	return nil
}

// ReturnFromFarcall pops a farcall frame.
func (m *Machine) ReturnFromFarcall() error {
	if m.Frame().Kind != FrameFarcall {
		return fmt.Errorf("vm: rtl without a matching farcall")
	}
	m.Stack = m.Stack[:len(m.Stack)-1]
	return nil
}

// WriteWithArguments writes *_with arguments into the (new) current frame.
func (m *Machine) WriteWithArguments(integers []int32, strings []string) {
	vars := m.Frame().Vars
	for i := range vars.IntL {
		if i < len(integers) {
			vars.IntL[i] = integers[i]
		}
	}
	for index, value := range strings {
		for len(vars.StrK) <= index {
			vars.StrK = append(vars.StrK, "")
		}
		vars.StrK[index] = value
	}
}

// PushStringValueUp sets strK[index] of the calling frame.
func (m *Machine) PushStringValueUp(index int32, value string) error {
	if index < 0 || index > 2 {
		return fmt.Errorf("vm: invalid index %d in pushStringValueUp", index)
	}
	if depth := len(m.Stack); depth >= 2 {
		vars := m.Stack[depth-2].Vars
		for len(vars.StrK) <= int(index) {
			vars.StrK = append(vars.StrK, "")
		}
		vars.StrK[index] = value
	}
	return nil
}

// PushIntValueUp is RETURN_L_FLAG_SET: it sets the caller's intL[index].
func (m *Machine) PushIntValueUp(index, value int32) error {
	if depth := len(m.Stack); depth >= 2 {
		vars := m.Stack[depth-2].Vars
		if index < 0 || int(index) >= len(vars.IntL) {
			return fmt.Errorf("vm: invalid index %d in RETURN_L_FLAG_SET", index)
		}
		vars.IntL[index] = value
	}
	return nil
}

// SavepointKind selects which savepoint policy applies.
type SavepointKind uint8

const (
	SavepointMessage SavepointKind = iota
	SavepointSelcom
	SavepointSeenTop
)

// MarkSavepoint snapshots the stack and every subsystem's saveable state.
func (m *Machine) MarkSavepoint() {
	m.SavepointStack = make([]*Frame, len(m.Stack))
	for i, live := range m.Stack {
		frame := *live
		vars := *live.Vars
		vars.IntL = append([]int32(nil), live.Vars.IntL...)
		vars.StrK = append([]string(nil), live.Vars.StrK...)
		frame.Vars = &vars
		m.SavepointStack[i] = &frame
	}
	m.Memory.TakeSavepoint()
	if m.Sys != nil {
		m.Sys.TakeSavepoint()
	}
}

// ShouldSetSavepoint applies the scenario header attribute first, then the
// Gameexe switch.
func (m *Machine) ShouldSetSavepoint(kind SavepointKind) bool {
	if !m.MarkSavepoints {
		return false
	}
	header := &m.Frame().Scenario.Header
	var attribute int32
	var key string
	switch kind {
	case SavepointMessage:
		attribute, key = header.SavepointMessage, "SAVEPOINT_MESSAGE"
	case SavepointSelcom:
		attribute, key = header.SavepointSelcom, "SAVEPOINT_SELCOM"
	default:
		attribute, key = header.SavepointSeentop, "SAVEPOINT_SEENTOP"
	}
	switch attribute {
	case 1:
		return true
	case 2:
		return false
	default:
		value, ok := m.Gameexe.Int(key)
		return !ok || value != 0
	}
}

// RunFrame delivers frame input and the script interrupt before resuming the
// current instruction. An interrupt frame must leave the interrupted IP intact.
func (m *Machine) RunFrame() {
	m.RunFrameBudget(instructionBudget)
}

func (m *Machine) RunFrameBudget(budget int) {
	sys := m.Sys
	if area := sys.MouseArea; area != nil {
		mouse := sys.Input.Mouse
		clamped := [2]int32{
			clamp(mouse[0], area[0], max(area[0], area[2])),
			clamp(mouse[1], area[1], max(area[1], area[3])),
		}
		if clamped != mouse {
			sys.Input.Mouse = clamped
			sys.WarpCursor = &clamped
		}
	}
	if polled := sys.PolledButtons; polled != nil {
		polled.Update(sys)
	}
	if interrupt := m.Interrupt; interrupt != nil && !m.InInterrupt && !m.InterruptSuspended && !m.Halted {
		scenario, err := m.Archive.Scenario(interrupt[0])
		if err != nil {
			m.Report(fmt.Sprintf("interrupt handler: %v", err))
			m.Interrupt = nil
		} else {
			ip, _ := scenario.Script.Entrypoint(interrupt[1])
			m.Stack = append(m.Stack, NewFrame(scenario, ip, FrameFarcall))
			m.InInterrupt = true
		}
	}
	m.runBudget(budget)
}

// Run executes until a long operation needs another frame, the machine
// halts, or the instruction budget is spent.
func (m *Machine) Run() { m.runBudget(instructionBudget) }

func (m *Machine) runBudget(budget int) {
	m.YieldFrame = false
	for i := 0; i < min(budget, instructionBudget); i++ {
		if m.Halted || m.YieldFrame {
			return
		}
		depth := len(m.Stack)
		if len(m.LongOps) > 0 && m.LongOps[len(m.LongOps)-1].started >= depth {
			slot := len(m.LongOps) - 1
			entry := m.LongOps[slot]
			m.LongOps = m.LongOps[:slot]
			if entry.started > depth {
				// Its frame has been popped (e.g. by a menu that cleared
				// the call stack).
				continue
			}
			done, err := entry.op.Step(m)
			if err != nil {
				m.Report(fmt.Sprintf("[%s] %v", entry.op.Name(), err))
			} else if !done {
				// Operations pushed while stepping stay above it.
				m.LongOps = append(m.LongOps, longOpEntry{})
				copy(m.LongOps[slot+1:], m.LongOps[slot:])
				m.LongOps[slot] = entry
				if len(m.Stack) == depth {
					return
				}
			}
			continue
		}
		m.Step()
	}
}

// Step executes one instruction.
func (m *Machine) Step() {
	if m.Halted {
		return
	}
	frame := m.Frame()
	if frame.IP < 0 || frame.IP >= len(frame.Scenario.Script.Elements) {
		m.Halted = true
		return
	}
	m.Instructions++
	element := &frame.Scenario.Script.Elements[frame.IP]
	next, err := m.execute(element)
	if err != nil {
		location := fmt.Sprintf("SEEN%04d line %d", m.SceneNumber(), m.Line)
		m.Report(fmt.Sprintf("%s: %v", location, err))
		if m.HaltOnError {
			m.Halted = true
		} else {
			m.Advance()
		}
		return
	}
	if next == NextAdvance {
		m.Advance()
	}
}

// Report records a runtime message.
func (m *Machine) Report(message string) {
	if len(m.Diagnostics.Errors) < 10_000 {
		m.Diagnostics.Errors = append(m.Diagnostics.Errors, message)
	}
}

func (m *Machine) execute(element *format.Element) (Next, error) {
	switch element.Kind {
	case format.ElementComma, format.ElementEntrypoint:
		return NextAdvance, nil
	case format.ElementLine:
		m.Line = element.Line
		return NextAdvance, nil
	case format.ElementKidoku:
		m.onKidoku(element.Kidoku)
		return NextAdvance, nil
	case format.ElementExpression:
		_, err := m.EvalInt(&element.Expr)
		return NextAdvance, err
	case format.ElementTextout:
		nls := m.Nls()
		textBytes := format.ElementText(element.Raw, nls)
		if strings.HasPrefix(string(textBytes), string(nls.Encode("ＳｅｅｎＥｎｄ"))) {
			m.Halted = true
			return NextJumped, nil
		}
		return NextAdvance, m.TextOut(nls.Decode(textBytes))
	case format.ElementCommand:
		return m.executeCommand(&element.Command)
	default:
		return NextAdvance, nil
	}
}

func (m *Machine) onKidoku(kidoku int32) {
	if m.ShouldSetSavepoint(SavepointMessage) && m.Sys.Text.PageIsEmpty() {
		m.MarkSavepoint()
	}
	scene := m.SceneNumber()
	read := m.Memory.HasBeenRead(scene, kidoku)
	m.Sys.Text.SetKidokuRead(read)
	// Skip mode stops at text not read before.
	if !read {
		m.Sys.Syscom.SkipMode = false
	}
	m.Memory.RecordKidoku(scene, kidoku)
}

func (m *Machine) executeCommand(command *format.Command) (Next, error) {
	switch command.Kind {
	case format.CommandPlain:
		return dispatch(m, command)
	default:
		return flow(m, command)
	}
}

// Unimplemented records an opcode the engine does not provide and moves on.
func (m *Machine) Unimplemented(command *format.Command) (Next, error) {
	name := OpcodeName(command.Op)
	if name == "" {
		name = command.Op.String()
	} else {
		name = name + " " + command.Op.String()
	}
	m.NoteUnimplemented(name)
	return NextAdvance, nil
}

// NoteUnimplemented records a missing feature.
func (m *Machine) NoteUnimplemented(what string) {
	m.Diagnostics.Unimplemented[what]++
}

// IntRef evaluates an index and decodes a bank byte.
func (m *Machine) IntRef(bankByte uint8, index *format.Expr) (IntRef, error) {
	value, err := m.EvalInt(index)
	if err != nil {
		return IntRef{}, err
	}
	reference, ok := IntRefFromBytecode(bankByte, value)
	if !ok {
		return IntRef{}, fmt.Errorf("vm: invalid integer bank 0x%02x", bankByte)
	}
	return reference, nil
}

// ReadInt reads a memory reference.
func (m *Machine) ReadInt(reference IntRef) (int32, error) {
	return m.Memory.Int(reference, m.Frame().Vars)
}

// WriteInt writes a memory reference.
func (m *Machine) WriteInt(reference IntRef, value int32) error {
	return m.Memory.SetInt(reference, value, m.Frame().Vars)
}

// ReadString reads a string target.
func (m *Machine) ReadString(target StrTarget) (string, error) {
	return m.Memory.String(target.Bank, target.Index, m.Frame().Vars)
}

// WriteString writes a string target.
func (m *Machine) WriteString(target StrTarget, value string) error {
	return m.Memory.SetString(target.Bank, target.Index, value, m.Frame().Vars)
}

// EvalInt evaluates an integer expression.
func (m *Machine) EvalInt(expression *format.Expr) (int32, error) {
	switch expression.Kind {
	case format.ExprInt:
		return expression.Int, nil
	case format.ExprStoreRegister:
		return m.Store, nil
	case format.ExprMem:
		if format.IsStringBank(expression.Bank) {
			return 0, fmt.Errorf("vm: a string was used as an integer")
		}
		reference, err := m.IntRef(expression.Bank, expression.Index)
		if err != nil {
			return 0, err
		}
		return m.ReadInt(reference)
	case format.ExprUnary:
		value, err := m.EvalInt(expression.Left)
		if err != nil {
			return 0, err
		}
		if expression.Op == 0x01 {
			return -value, nil
		}
		return value, nil
	case format.ExprBinary:
		operation := expression.Op
		if operation == format.OpAssign {
			value, err := m.EvalInt(expression.Right)
			if err != nil {
				return 0, err
			}
			if err := m.assignInt(expression.Left, value); err != nil {
				return 0, err
			}
			return value, nil
		}
		if operation >= format.OpAssignBase && operation < format.OpAssign {
			target, err := m.IntTarget(expression.Left)
			if err != nil {
				return 0, err
			}
			current, err := m.GetTarget(target)
			if err != nil {
				return 0, err
			}
			rhs, err := m.EvalInt(expression.Right)
			if err != nil {
				return 0, err
			}
			value, ok := format.BinaryOp(operation, current, rhs)
			if !ok {
				value = current
			}
			if err := m.SetTarget(target, value); err != nil {
				return 0, err
			}
			return value, nil
		}
		lhs, err := m.EvalInt(expression.Left)
		if err != nil {
			return 0, err
		}
		rhs, err := m.EvalInt(expression.Right)
		if err != nil {
			return 0, err
		}
		value, ok := format.BinaryOp(operation, lhs, rhs)
		if !ok {
			return 0, fmt.Errorf("vm: unknown operator 0x%02x", operation)
		}
		return value, nil
	case format.ExprStr, format.ExprPrint:
		return 0, fmt.Errorf("vm: a string was used as an integer")
	case format.ExprComplex, format.ExprSpecial:
		if len(expression.Pieces) > 0 {
			return m.EvalInt(&expression.Pieces[0])
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("vm: unsupported expression")
	}
}

func (m *Machine) assignInt(target *format.Expr, value int32) error {
	if target.Kind == format.ExprMem && format.IsStringBank(target.Bank) {
		return fmt.Errorf("vm: an integer was assigned to a string")
	}
	location, err := m.IntTarget(target)
	if err != nil {
		return err
	}
	return m.SetTarget(location, value)
}

// IntTarget is the writable location an expression names.
func (m *Machine) IntTarget(expression *format.Expr) (IntTarget, error) {
	switch expression.Kind {
	case format.ExprStoreRegister:
		return IntTarget{Store: true}, nil
	case format.ExprMem:
		if format.IsStringBank(expression.Bank) {
			break
		}
		reference, err := m.IntRef(expression.Bank, expression.Index)
		if err != nil {
			return IntTarget{}, err
		}
		return IntTarget{Mem: reference}, nil
	}
	return IntTarget{}, fmt.Errorf("vm: %s is not an integer variable", expression.String())
}

// GetTarget reads an integer target.
func (m *Machine) GetTarget(target IntTarget) (int32, error) {
	if target.Store {
		return m.Store, nil
	}
	return m.ReadInt(target.Mem)
}

// SetTarget writes an integer target.
func (m *Machine) SetTarget(target IntTarget, value int32) error {
	if target.Store {
		m.Store = value
		return nil
	}
	return m.WriteInt(target.Mem, value)
}

// StrTarget is the writable string location an expression names.
func (m *Machine) StrTarget(expression *format.Expr) (StrTarget, error) {
	if expression.Kind == format.ExprMem && format.IsStringBank(expression.Bank) {
		index, err := m.EvalInt(expression.Index)
		if err != nil {
			return StrTarget{}, err
		}
		return StrTarget{Bank: expression.Bank, Index: index}, nil
	}
	return StrTarget{}, fmt.Errorf("vm: %s is not a string variable", expression.String())
}

// EvalStr evaluates a string expression.
func (m *Machine) EvalStr(expression *format.Expr) (string, error) {
	switch expression.Kind {
	case format.ExprStr:
		return m.Nls().Decode(expression.Str), nil
	case format.ExprPrint:
		return m.EvalStr(expression.Left)
	case format.ExprMem:
		if format.IsStringBank(expression.Bank) {
			target, err := m.StrTarget(expression)
			if err != nil {
				return "", err
			}
			return m.ReadString(target)
		}
		fallthrough
	case format.ExprComplex, format.ExprSpecial:
		if len(expression.Pieces) > 0 {
			return m.EvalStr(&expression.Pieces[0])
		}
		return "", nil
	default:
		// Numbers print as themselves (###PRINT(intA[0])).
		value, err := m.EvalInt(expression)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", value), nil
	}
}

func (m *Machine) param(command *format.Command, index int) (*format.Param, error) {
	if index >= len(command.Params) {
		return nil, fmt.Errorf("vm: %s expects parameter %d but has %d", command.Op, index+1, len(command.Params))
	}
	return &command.Params[index], nil
}

// IntParam evaluates parameter index as an integer.
func (m *Machine) IntParam(command *format.Command, index int) (int32, error) {
	param, err := m.param(command, index)
	if err != nil {
		return 0, err
	}
	return m.EvalInt(&param.Value)
}

// IntParamOr is IntParam with a default when the parameter is absent.
func (m *Machine) IntParamOr(command *format.Command, index int, fallback int32) (int32, error) {
	if index >= len(command.Params) {
		return fallback, nil
	}
	return m.EvalInt(&command.Params[index].Value)
}

// StrParam evaluates parameter index as a string.
func (m *Machine) StrParam(command *format.Command, index int) (string, error) {
	param, err := m.param(command, index)
	if err != nil {
		return "", err
	}
	return m.EvalStr(&param.Value)
}

// StrParamOr is StrParam with a default when the parameter is absent.
func (m *Machine) StrParamOr(command *format.Command, index int, fallback string) (string, error) {
	if index >= len(command.Params) {
		return fallback, nil
	}
	return m.EvalStr(&command.Params[index].Value)
}

// IntTargetParam evaluates parameter index as a writable integer target.
func (m *Machine) IntTargetParam(command *format.Command, index int) (IntTarget, error) {
	param, err := m.param(command, index)
	if err != nil {
		return IntTarget{}, err
	}
	return m.IntTarget(&param.Value)
}

// StrTargetParam evaluates parameter index as a writable string target.
func (m *Machine) StrTargetParam(command *format.Command, index int) (StrTarget, error) {
	param, err := m.param(command, index)
	if err != nil {
		return StrTarget{}, err
	}
	return m.StrTarget(&param.Value)
}

// ComplexParam re-reads parameter index as a tuple.
func (m *Machine) ComplexParam(command *format.Command, index int) ([]format.Expr, error) {
	param, err := m.param(command, index)
	if err != nil {
		return nil, err
	}
	value, err := param.Complex(m.Nls())
	if err != nil {
		return nil, err
	}
	return value.ExprPieces(), nil
}

// IntParamsFrom evaluates every parameter from index on as integers.
func (m *Machine) IntParamsFrom(command *format.Command, from int) ([]int32, error) {
	out := make([]int32, 0, len(command.Params)-from)
	for index := from; index < len(command.Params); index++ {
		value, err := m.IntParam(command, index)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

// IntRange is count consecutive locations starting at first (same bank).
func IntRange(first IntTarget, count int) []IntTarget {
	if first.Store {
		if count < 1 {
			return nil
		}
		return []IntTarget{first}
	}
	out := make([]IntTarget, 0, count)
	for offset := 0; offset < count; offset++ {
		reference := first.Mem
		reference.Index += int32(offset)
		out = append(out, IntTarget{Mem: reference})
	}
	return out
}

// IntSpan is the locations from first to last inclusive.
func IntSpan(first, last IntTarget) ([]IntTarget, error) {
	if !first.Store && !last.Store && first.Mem.Bank == last.Mem.Bank && first.Mem.Width == last.Mem.Width {
		if last.Mem.Index < first.Mem.Index {
			return nil, nil
		}
		return IntRange(first, int(last.Mem.Index-first.Mem.Index+1)), nil
	}
	if first.Store && last.Store {
		return []IntTarget{first}, nil
	}
	return nil, fmt.Errorf("vm: a memory range spans two banks")
}
