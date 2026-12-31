package vm

import (
	"fmt"
)

// Layout constants used by the task model and module loader. They match the
// regions of ScnVm.h: scripts are loaded upward from CodeRegion, and a large
// address aware game's code must stop below HighHeapRegion.
const (
	// SlotCount is the number of slots, each both a module and a task.
	SlotCount = 1000
	// StackSize is the number of dwords in each slot's stack.
	StackSize = 1000
	// FrameCount is the capacity of Task.Frames.
	FrameCount = 0x3F0
	// CodeRegion is where loaded module code begins.
	CodeRegion uint32 = 0x70000000
	// HighHeapRegion is where large-address-aware module code must stop.
	HighHeapRegion uint32 = 0x90000000
)

// TaskFlags are the scheduler bits of a Task. It is an alias for uint32 so a
// session can assign raw flag words directly.
type TaskFlags = uint32

const (
	// FlagRunning marks a task the scheduler runs.
	FlagRunning TaskFlags = 1
	// FlagPaused marks a task the scheduler skips (ScnVm::RunRound's bit 2).
	FlagPaused TaskFlags = 2
	// FlagTextWait marks a task stepping its 0083 text (bit 8).
	FlagTextWait TaskFlags = 8
)

// Task is one engine slot: its module and the task running in it. It mirrors
// ScnContext from ScnTypes.h. All script addresses are 32-bit and wrap.
type Task struct {
	Slot int

	// Base is the base of the code being run now (changes with gosub and
	// callmod); relative operand values are relative to it.
	Base uint32
	// CodeBase and CodeSize describe the slot's own module.
	CodeBase uint32
	CodeSize uint32
	Entry    uint32
	PC       uint32
	// Current is the address of the instruction being run.
	Current uint32
	Flags   TaskFlags
	Loaded  bool
	// Parent is the slot that registered this one with op_000C, or -1.
	Parent int32
	// SP is the stack index: StackSize means empty and a push goes below.
	SP int32
	// Frames holds callmod frame markers (result address, arguments, count).
	Frames   [FrameCount]uint32
	FrameTop int32
	// DataPointer is the sequential data reader (op_02E4 / 02E5).
	DataPointer uint32
	// ExitCode is the value of the "end" that stopped the task.
	ExitCode int32
	// TextSurface is op_0083's surface; TextRecord is op_0096's text record.
	TextSurface uint32
	TextRecord  uint32
}

// Running reports whether the scheduler runs this task.
func (t *Task) Running() bool { return t != nil && t.Flags&FlagRunning != 0 }

// ResetStack empties the task's stack and frame stack. It does not change the
// slot's module fields.
func (t *Task) ResetStack() {
	t.SP = StackSize
	t.FrameTop = 0
	t.DataPointer = 0
}

// TaskSet is the engine's fixed array of 1000 slots. Slot identity is the
// array index; the scheduler's active count is the highest running slot plus
// one, as ScnVm::ActiveCount computes it.
//
// Tasks may be edited through Slot; ActiveCount is recomputed each call rather
// than cached, so TasksChanged exists only for API parity and is a no-op.
type TaskSet struct {
	Slots [SlotCount]Task

	// Space is the memory module code is written into. NewTaskSetWithSpace
	// lets a session share the session's address space.
	Space *AddressSpace
	// CodeTop is the next free address in the module code region.
	CodeTop uint32
	// LargeAddressAware lets module code use the high heap up to
	// HighHeapRegion, as the C++ loader does for such games.
	LargeAddressAware bool
}

// NewTaskSet returns a task set with its own address space.
func NewTaskSet() *TaskSet { return NewTaskSetWithSpace(NewAddressSpace()) }

// NewTaskSetWithSpace returns a task set that loads module code into space.
func NewTaskSetWithSpace(space *AddressSpace) *TaskSet {
	tasks := &TaskSet{Space: space, CodeTop: CodeRegion}
	for i := range tasks.Slots {
		tasks.Slots[i].Slot = i
		tasks.Slots[i].Parent = -1
		tasks.Slots[i].SP = StackSize
	}
	return tasks
}

// Slot returns the task at index, or nil when index is outside [0, SlotCount).
func (t *TaskSet) Slot(index int) *Task {
	if t == nil || index < 0 || index >= SlotCount {
		return nil
	}
	return &t.Slots[index]
}

// ActiveCount returns the number of slots up to the last running one. This is
// the C++ scheduler's active slot count, not the number of running tasks.
func (t *TaskSet) ActiveCount() int {
	if t == nil {
		return 0
	}
	last := -1
	for i := range t.Slots {
		if t.Slots[i].Running() {
			last = i
		}
	}
	return last + 1
}

// TasksChanged is kept for parity with ScnVm::TasksChanged. ActiveCount has no
// cached value here, so it does nothing.
func (t *TaskSet) TasksChanged() {}

// LoadModule writes code into the next free spot of the module region, points
// slot at it and optionally marks the task running. It returns the updated
// task. code must fit in the module region; its bytes are copied, so the caller
// may reuse the slice.
//
// This ports the state changes of ScnVm::LoadModule but not file lookup or the
// decoded-instruction cache invalidation, both of which belong to the session.
func (t *TaskSet) LoadModule(slot int, code []byte, start bool) (*Task, error) {
	if t == nil || t.Space == nil {
		return nil, fmt.Errorf("%w: no address space", ErrMalformed)
	}
	task := t.Slot(slot)
	if task == nil {
		return nil, fmt.Errorf("%w: %d", ErrInvalidSlot, slot)
	}
	if uint64(len(code)) > Size {
		return nil, fmt.Errorf("%w: module of %d bytes", ErrOutOfModuleMemory, len(code))
	}
	// ScnVm::LoadModule: (size + 0xFFF + 16) & ~0xFFF, i.e. the code plus a 16
	// byte tail rounded up to a page.
	size := AlignUp(uint64(len(code))+16, 0x1000)
	end := uint64(t.CodeTop) + size
	if end >= Size {
		return nil, fmt.Errorf("%w: %d bytes at %08X", ErrOutOfModuleMemory, size, t.CodeTop)
	}
	if t.LargeAddressAware && end > uint64(HighHeapRegion) {
		return nil, fmt.Errorf("%w: %d bytes at %08X", ErrOutOfModuleMemory, size, t.CodeTop)
	}
	address := t.CodeTop
	if err := t.Space.Write(address, code); err != nil {
		return nil, err
	}
	t.CodeTop = uint32(end)

	task.CodeBase = address
	task.Base = address
	task.Entry = address
	task.PC = address
	task.CodeSize = uint32(len(code))
	task.Loaded = true
	task.Parent = -1
	task.SP = StackSize
	task.FrameTop = 0
	task.Flags = 0
	if start {
		task.Flags = FlagRunning
	}
	return task, nil
}
