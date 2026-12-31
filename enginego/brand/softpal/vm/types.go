// Package vm is the SoftPAL virtual machine: the Sv20 interpreter, its memory
// banks and the extcall surface. It is intentionally free of Flutter/host
// concepts: presentation is pushed into the Text, Sprite and Audio state which
// the session package translates into Kizuna protocol events.
//
// The VM follows the original Game.exe/PAL.dll split recovered by softpal-rs:
// the script bytecode is a tiny register-less stack machine, while almost all
// behaviour lives in numbered extcalls (category, index). Porting is therefore
// organised by extcall category, one file per subsystem.
package vm

import "fmt"

// StatusKind is the execution state of the machine.
type StatusKind uint8

const (
	// StatusRunning means the machine can execute more instructions.
	StatusRunning StatusKind = iota
	// StatusWaitFrame blocks until a frame/time wait completes.
	StatusWaitFrame
	// StatusWaitClick blocks until the host delivers an input push.
	StatusWaitClick
	// StatusHalted means the script executed its end opcode.
	StatusHalted
	// StatusUnsupportedCommand means an unknown primary opcode was hit. The
	// reference binary blocks here instead of skipping, because the
	// instruction length is unknown and the PC cannot be trusted.
	StatusUnsupportedCommand
	// StatusUnsupportedExtCall means an extcall was recognised but a handler
	// refused to continue. Most unknown extcalls skip with 0 instead.
	StatusUnsupportedExtCall
	// StatusFaulted means a VM invariant broke (bad PC, stack overflow, ...).
	StatusFaulted
)

// Status is a snapshot of the machine state, safe to copy.
type Status struct {
	Kind     StatusKind
	PC       uint32
	Opcode   uint16
	Category uint16
	Index    uint16
	Name     string
	DstSlot  uint32
	Message  string
}

// WaitKind names the blocking condition an instruction requested.
type WaitKind uint8

const (
	WaitNone WaitKind = iota
	// WaitFrame blocks for N engine frames; -1 means forever.
	WaitFrame
	// WaitTime blocks for N milliseconds of PAL time.
	WaitTime
	// WaitClick blocks for any key/mouse push.
	WaitClick
	// WaitClickOrTime unblocks on input or after N ms.
	WaitClickOrTime
	// WaitAutoClickOrTime unblocks on input, or after N ms once the voice
	// channel is idle. The host decides voice idleness; the VM only forwards
	// the longer deadline.
	WaitAutoClickOrTime
	// WaitTextReveal blocks until the ADV typewriter finished.
	WaitTextReveal
	// WaitSpriteFx blocks until a sprite effect ends or input cancels it.
	WaitSpriteFx
	// WaitSpriteMovie blocks on the decoder state of a movie sprite slot.
	WaitSpriteMovie
	WaitSoundEffect
)

// Wait is a blocking request emitted by a step.
type Wait struct {
	Kind WaitKind
	// N is frame count, milliseconds or sprite handle depending on Kind.
	N int32
}

func (w Wait) String() string {
	switch w.Kind {
	case WaitFrame:
		return fmt.Sprintf("frame(%d)", w.N)
	case WaitTime:
		return fmt.Sprintf("time(%dms)", w.N)
	case WaitClick:
		return "click"
	case WaitClickOrTime:
		return fmt.Sprintf("click_or_time(%dms)", w.N)
	case WaitAutoClickOrTime:
		return fmt.Sprintf("auto_click_or_time(%dms)", w.N)
	case WaitTextReveal:
		return fmt.Sprintf("text_reveal(%dms)", w.N)
	case WaitSpriteFx:
		return fmt.Sprintf("sprite_fx(%d)", w.N)
	case WaitSoundEffect:
		return fmt.Sprintf("sound_effect(%d)", w.N)
	case WaitSpriteMovie:
		return fmt.Sprintf("sprite_movie(%d)", w.N)
	default:
		return "none"
	}
}

// IsClickWait reports whether the wait is satisfied by an input push.
func (w Wait) IsClickWait() bool {
	return w.Kind == WaitClick || w.Kind == WaitClickOrTime || w.Kind == WaitAutoClickOrTime
}

// FrameEventKind classifies diagnostic events collected during a frame. They
// are not fatal: the engine records them for logging and compatibility stats.
type FrameEventKind uint8

const (
	EventExtCallSkipped FrameEventKind = iota
	EventWaitEmitted
	EventUnsupportedCmd
	EventUnsupportedExt
)

// FrameEvent is one diagnostic record.
type FrameEvent struct {
	Kind     FrameEventKind
	PC       uint32
	Category uint16
	Index    uint16
	Opcode   uint16
	Name     string
	Wait     Wait
}

// StepResult is the outcome of a single instruction.
type StepResult uint8

const (
	// StepContinue means the PC advanced and execution may continue.
	StepContinue StepResult = iota
	// StepBlocked means the machine cannot continue this frame without a
	// wait (halt, unsupported instruction, fault).
	StepBlocked
	// StepBlockedWithWait means the machine parked on a wait the host owns.
	StepBlockedWithWait
)

// Input is the per-frame host input edge set, already in logical coordinates.
//
// Press, held and release masks are separate because the native key-on
// export excludes the first sample of a press.
type Input struct {
	MouseX, MouseY int32
	// ClickPush is true on the frame a mouse/key press edge arrived.
	ClickPush bool
	// KeyPush is a bitmask of pushed keys (the input handler interprets bits).
	KeyPush uint32
	KeyOn uint32
	KeyPull uint32
	// Wheel is the wheel delta for this frame.
	Wheel float32
	// CancelPush is the escape/right-click edge.
	CancelPush bool
}

// Tick is what one RunFrame produced.
type Tick struct {
	Executed int
	Status   Status
	Wait     Wait
	HasWait  bool
	AdvWait  bool
	ModalReturned bool
	Events   []FrameEvent
}

// Volume is a PAL volume: 0..100 percent plus a mute latch.
type Volume struct {
	Percent int32
	Muted   bool
}

// Effective returns the percent the host should apply.
func (v Volume) Effective() int32 {
	if v.Muted {
		return 0
	}
	return v.Percent
}
