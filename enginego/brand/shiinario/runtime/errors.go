package runtime

import (
	"errors"
	"fmt"

	"kizuna/enginego/brand/shiinario/vm"
)

// Status is what a handler tells the scheduler after it has run an
// instruction. It is the Go form of ScnVm::Run's result codes.
type Status uint8

const (
	// StatusOK continues the same task with the next instruction.
	StatusOK Status = iota
	// StatusYieldRound stops this task for the current round. The task resumes
	// at its PC in the next round; the frame does not end by itself.
	StatusYieldRound
	// StatusWait stops this task until the next frame. The machine rewinds PC
	// to Current, so the waiting instruction runs again when the task resumes,
	// and marks the frame as presented.
	StatusWait
	// StatusQuit stops the whole game.
	StatusQuit
	// StatusScriptError is a recoverable script error. When 078B enabled
	// reports the machine turns it into a Fault; otherwise the task yields and
	// resumes at the next instruction, exactly as ScnVm::Run does.
	StatusScriptError
)

// StatusYieldFrame is the historical spelling of StatusWait. Handlers may
// return either name; the scheduler treats them identically.
const StatusYieldFrame = StatusWait

// String names a status for diagnostics.
func (s Status) String() string {
	switch s {
	case StatusOK:
		return "ok"
	case StatusYieldRound:
		return "yield-round"
	case StatusWait:
		return "wait-frame"
	case StatusQuit:
		return "quit"
	case StatusScriptError:
		return "script-error"
	default:
		return fmt.Sprintf("Status(%d)", uint8(s))
	}
}

// Handler executes one instruction. task is the slot being run, instruction is
// the decoded instruction, and m owns memory, operands, the clock and host
// callbacks. A non-nil error is treated as a script error (see
// StatusScriptError).
type Handler func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error)

// ErrNoHandler marks an opcode for which no package registered a handler.
var ErrNoHandler = errors.New("runtime: no handler for opcode")

// ErrFatal marks a handler failure the native engine throws (ScnException)
// rather than reporting as a return-2 script error: loadmod of a missing
// module, an unsupported DllCall, an unknown embedded-x86 routine. The
// scheduler surfaces these as faults instead of passing over them, exactly
// as native stops the game; a passed-over boot failure otherwise leaves the
// result variable unset and the script branches to its error end on a
// black screen with nothing in the log.
var ErrFatal = errors.New("runtime: fatal script error")

// ErrFaulted marks a Fault created by this package. Fault implements Unwrap so
// errors.Is can see the original cause.
var ErrFaulted = errors.New("runtime: script fault")

// Fault is a script-level failure carrying everything needed to locate it:
// the slot, the script address, the opcode, and (when available) the loaded
// module and its offset. It is deliberately a value type so handlers can return
// it without depending on machine internals.
type Fault struct {
	Message   string
	Slot      int
	Address   uint32
	Opcode    uint16
	HasOpcode bool
	Base      uint32
	Module    string
	Offset    uint32
	Status    Status
	Cause     error
}

// Error renders a C++-style location: "message (slot 3, 0012 in its module)".
func (f *Fault) Error() string {
	if f == nil {
		return "<nil fault>"
	}
	location := fmt.Sprintf("slot %d, %08X", f.Slot, f.Address)
	if f.Module != "" {
		location = fmt.Sprintf("slot %d, %s+%05X", f.Slot, f.Module, f.Offset)
	}
	if f.HasOpcode {
		location += fmt.Sprintf(", opcode %04X", f.Opcode)
	}
	message := f.Message
	if message == "" {
		message = "script fault"
	}
	return fmt.Sprintf("%s (%s)", message, location)
}

// Unwrap returns the underlying cause, when there is one.
func (f *Fault) Unwrap() error { return f.Cause }

// Is reports whether target is ErrFaulted, making errors.Is(err, ErrFaulted)
// work even though Fault is a value type.
func (f *Fault) Is(target error) bool { return target == ErrFaulted }

// AsFault extracts a Fault from an error chain.
func AsFault(err error) (*Fault, bool) {
	var fault *Fault
	if errors.As(err, &fault) {
		return fault, true
	}
	return nil, false
}
