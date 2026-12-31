package miscops

import (
	"fmt"
	"sync"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// Handles and limits that OpenShiina's window emulation keeps for scripts.
// They are the same constants as ScnVm.h so a title/control/menu handle a
// script stores compares equal to the value the original engine returned.
const (
	windowHandle    int32 = 0x00010001
	controlHandle   int32 = 0x00090001
	firstMenuHandle int32 = 0x00510000
	maxControls           = 0x100
)

// Engine globals written by the window/event settings opcodes.
const (
	globalActivate   int32 = 0x488090
	globalDeactivate int32 = 0x488094
	globalClose      int32 = 0x488098
	globalAltEnter   int32 = 0x48808C
	globalMessage    int32 = 0x4880A8
	globalTimer      int32 = 0x4880AC
	globalBackground int32 = 0x13B43D0
)

// clientWidthGlobal is the runtime's reserved stand-in for ClientWidthSet:
// Machine.ClientWidth reads 0x13B43E4+0x100 and falls back to the configured
// screen width when it is zero or negative. Machine.ClientHeight has no such
// stand-in (see doc.go).
const clientWidthGlobal int32 = 0x13B43E4 + 0x100

// timerState is 0AFA's SetTimer entry: the period in milliseconds and the
// clock value at which it next expires.
type timerState struct {
	period uint32
	next   uint32
}

// messageSlot is one 0849 registration: a window message and the slot that
// runs for it.
type messageSlot struct {
	message int32
	slot    int32
}

// repeatState mirrors runtime's unexported key-repeat state so 03EC/03EE can
// offer the same new-press/delay/speed sequence through the exported Host
// clock.
type repeatState struct {
	phase int32
	last  int32
	start uint32
	delay int32
}

// fade234State is one slot's op_0502 fade (ScnVm.Engine234.cpp Fade234): the
// clock at its first step and the from/to screen levels it interpolates.
type fade234State struct {
	start    uint32
	from, to int32
}

// polledKey identifies one PolledOld read: a slot polling one opcode.
type polledKey struct {
	slot int
	op   uint16
}

// clock234State is one slot's old-engine 03BD read record (OldClockRead in
// ScnVm.Engine234.cpp PolledOld): the frame and round of its first read and
// every PC that read the clock in that round.
type clock234State struct {
	frame uint64
	round int64
	pcs   map[uint32]bool
}

// mi4Bitmap is one decoded MI4 picture of the pre-2.40 bitmap table (0532).
type mi4Bitmap struct {
	width, height int
	bgr           []byte
}

// state is the per-Machine window, event, input and menu state that runtime
// deliberately does not own. Register creates one instance and every handler
// captures it, matching the scheduler's serial handler calls.
type state struct {
	m *runtime.Machine

	classLongs map[int32]int32
	controls   map[int32]string
	title      string

	nextMenu     int32
	clientWidth  int32
	clientHeight int32

	timers       map[int32]timerState
	messageSlots []messageSlot
	timerHook    bool

	repeats     map[int32]repeatState
	repeatDelay int32
	repeatSpeed int32

	// Old-engine and version-specific state (Engine234/233/250, OldEngines).
	fades234     map[int]fade234State
	crossfades   map[int]uint32
	polled       map[polledKey]uint64
	clocks234    map[int]*clock234State
	bitmaps      map[int32]mi4Bitmap
	counterReads int64
	loopSleep    int32
	size250      [2]int32
}

// registeredMachines guards Register against being called twice on one
// Machine: the version-range wrappers (PolledOld, the music delegates)
// capture the handler they wrap at registration time, so a second call would
// wrap the first call's wrapper. The session registers each family once.
var registeredMachines sync.Map // *runtime.Machine -> bool

// Close releases the per-Machine registration guard so a long-lived process
// opening many games does not retain every Machine pointer forever.
func Close(m *runtime.Machine) {
	if m != nil {
		registeredMachines.Delete(m)
	}
}

// Register installs the remaining ScnVm.Window.cpp, ScnVm.Events.cpp,
// ScnVm.Misc.cpp, ScnVm.Menus.cpp, ScnVm.Printf.cpp, ScnVm.Engine250.cpp,
// ScnVm.Engine234.cpp, ScnVm.Engine233.cpp and ScnVm.OldEngines.cpp handlers
// that the base runtime and the other family packages do not already provide.
//
// Each plain opcode is installed only when Machine.HasHandler reports it
// missing and the selected version's opcode table defines it. That second
// guard is how version-specific opcodes stay on their source versions:
// 0294/0295 begin at v2.44, 06CC and the v2.50 window-size queries at
// v2.49/v2.50, 0778 at v2.47, 0848-084A at v2.44, 03ED/03EE/0BCC at v2.33,
// 03EC at v2.15 and so on. The Register234 (<236) and RegisterBefore240
// (<240) families go through RegisterForVersionRange with the same layout
// gate. The exact list is in doc.go.
func Register(m *runtime.Machine) {
	if m == nil {
		return
	}
	if _, dup := registeredMachines.LoadOrStore(m, true); dup {
		return
	}
	s := &state{
		m:          m,
		classLongs: make(map[int32]int32),
		controls:   make(map[int32]string),
		nextMenu:   firstMenuHandle,
		timers:     make(map[int32]timerState),
		repeats:    make(map[int32]repeatState),
		fades234:   make(map[int]fade234State),
		crossfades: make(map[int]uint32),
		polled:     make(map[polledKey]uint64),
		clocks234:  make(map[int]*clock234State),
		bitmaps:    make(map[int32]mi4Bitmap),
	}
	s.registerWindow()
	s.registerEvents()
	s.registerMisc()
	s.registerMenus()
	s.registerPrintf()
	s.registerEngine250()
	s.registerEngine234()
	s.registerEngine233()
	s.registerOldEngines()
}

// add installs body for op when the machine has no handler and the selected
// opcode table knows the opcode. It never replaces a handler another package
// installed.
func (s *state) add(op uint16, body func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error)) bool {
	if s.m.HasHandler(op) {
		return false
	}
	if ops := s.m.Opcodes(); ops != nil && !ops.HasLayout(op) {
		return false
	}
	s.m.Register(op, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if instruction == nil {
			return runtime.StatusScriptError, fmt.Errorf("miscops: opcode %04X without an instruction", op)
		}
		return body(m, task, instruction)
	})
	return true
}

// addRange installs body for op for engine versions minVersion..maxVersion
// when the selected opcode table defines it (the Register234 /
// RegisterBefore240 forms). Unlike add it installs even when a base handler
// exists: a range rule is consulted before the base, which is exactly how a
// wrapper that captured the base handler (PolledOld, the music delegates)
// replaces it for its versions only.
func (s *state) addRange(minVersion, maxVersion int, op uint16, body func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error)) bool {
	if ops := s.m.Opcodes(); ops != nil && !ops.HasLayout(op) {
		return false
	}
	s.m.RegisterForVersionRange(minVersion, maxVersion, op, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if instruction == nil {
			return runtime.StatusScriptError, fmt.Errorf("miscops: opcode %04X without an instruction", op)
		}
		return body(m, task, instruction)
	})
	return true
}

// values evaluates n operands in order. The engine calls ScnVm::Value once per
// operand, so handlers use this instead of reading the same argument twice
// (an expression can have side effects).
func values(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, n int) ([]int32, error) {
	if len(instruction.Args) < n {
		return nil, fmt.Errorf("miscops: opcode %04X has %d operands, want %d", instruction.Op, len(instruction.Args), n)
	}
	out := make([]int32, n)
	for i := range out {
		value, err := m.Value(task, instruction.Args[i])
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

// evalAll evaluates every operand of instruction, as the handlers that only
// check and drop their arguments do.
func evalAll(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) error {
	for i := range instruction.Args {
		if _, err := m.Value(task, instruction.Args[i]); err != nil {
			return err
		}
	}
	return nil
}

// store writes value into operand index.
func store(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, index int, value int32) error {
	if index < 0 || index >= len(instruction.Args) {
		return fmt.Errorf("miscops: opcode %04X lacks argument %d", instruction.Op, index)
	}
	return m.Store(task, instruction.Args[index], value)
}

// pushStack is ScnVm::Push for the one handler that builds a call frame by
// hand (0263's gosub): SP starts at StackSize and a push moves it down.
func pushStack(m *runtime.Machine, task *vm.Task, value int32) error {
	if task.SP <= 0 {
		return fmt.Errorf("miscops: not enough stack area")
	}
	task.SP--
	return m.WriteU32(m.StackAddress(task.Slot, task.SP), uint32(value))
}

// scriptErrorf is a native "return 2": a script error at this instruction.
func scriptErrorf(format string, args ...any) (runtime.Status, error) {
	return runtime.StatusScriptError, fmt.Errorf(format, args...)
}

// finish maps an I/O error to the engine's script-error status.
func finish(err error) (runtime.Status, error) {
	if err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// setGlobal implements the SetGlobal opcodes: the first operand becomes the
// value of an engine global.
func setGlobal(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, address int32) error {
	value, err := values(m, task, instruction, 1)
	if err != nil {
		return err
	}
	m.SetEngineGlobal(address, value[0])
	return nil
}

// globalWriter returns a handler for one SetGlobal opcode.
func globalWriter(address int32) func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
	return func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(setGlobal(m, task, instruction, address))
	}
}

// now is the engine clock behind Host.Milliseconds.
func (s *state) now() uint32 {
	if host := s.m.Host(); host != nil {
		return host.Milliseconds()
	}
	return 0
}

// active reports whether the host window is in front, 03EC's gate.
func (s *state) active() bool {
	host := s.m.Host()
	return host != nil && host.Active()
}
