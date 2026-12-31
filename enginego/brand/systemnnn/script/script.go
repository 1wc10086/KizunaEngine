package script

// DecodeParameters describes the SPT word obfuscation. The reference default
// is not the Go zero value: use DefaultDecodeParameters to reproduce the
// C++ default constructor (xor key UINT32_MAX).
type DecodeParameters struct {
	XorKey        Word
	KeyStep       Word
	IncrementStep Word
}

// DefaultDecodeParameters matches the reference's default-constructed
// DecodeParameters (xor_key = UINT32_MAX, steps 0).
func DefaultDecodeParameters() DecodeParameters {
	return DecodeParameters{XorKey: NoWord}
}

// ScriptControlProfile selects whether SCRIPT/SUBSCRIPT transfers are allowed
// to take foreground ownership. A foreground scheduler owns file transfers.
type ScriptControlProfile uint8

const (
	// ScriptControlClosed is a bare VM: transfers still notify the callback,
	// but no scheduler prepares a child.
	ScriptControlClosed ScriptControlProfile = iota
	// ScriptControlForeground lets a scheduler prepare the child slot.
	ScriptControlForeground
)

// ReadResult is one reader response. DeclaredSize guards against a short but
// otherwise successful read; LoadFile converts that mismatch to ReadFailed.
type ReadResult struct {
	Status       Status
	Bytes        []byte
	DeclaredSize uint64
}

// Reader supplies script bytes for LoadFile. A nil Reader makes LoadFile read
// from the filesystem.
type Reader func(filename string) ReadResult

// SkipFlags are the host's F4/F5 skip modes, shared through the callback.
type SkipFlags struct {
	SkipF4Mode        bool
	SkipF5Mode        bool
	SkipNextCommand   bool
	SkipEffectCommand bool
	SkipToFilmEnd     bool
}

// SystemPayload classifies a SystemEvent so the host knows which fields are
// meaningful without re-decoding the opcode.
type SystemPayload uint8

const (
	// SystemPayloadNumeric is the ordinary numeric system command/function.
	SystemPayloadNumeric SystemPayload = iota
	// SystemPayloadNamed carries a string-table argument.
	SystemPayloadNamed
	// SystemPayloadDialogue is PRINT/LPRINT/APPEND with a message-table text.
	SystemPayloadDialogue
	// SystemPayloadScalar is a numeric event whose host callback expects one scalar.
	SystemPayloadScalar
	// SystemPayloadSelection is SELECT; parameters are the selection header.
	SystemPayloadSelection
	// SystemPayloadDebug is the DEBUG system function.
	SystemPayloadDebug
)

// SystemEvent is the complete decoded system command/function. Parameters is
// borrowed for the duration of the callback only (the VM reuses its buffer);
// Text/HasText distinguish "no string" from an empty string and Trailing
// distinguishes a missing trailing word from zero.
type SystemEvent struct {
	Identify    Word
	Opcode      Word
	Payload     SystemPayload
	Primary     Value
	Parameters  []Value
	Trailing    Value
	HasTrailing bool
	Text        string
	HasText     bool
}

// CallFrame is one SUB return frame.
type CallFrame struct {
	ReturnPC WordIndex
	ID       Word
}

// SavedDialogue describes a dialogue record immediately before the PC, for
// saving while the VM is parked after PRINT.
type SavedDialogue struct {
	Word       WordIndex
	Command    Word
	ID         Word
	TableIndex Word
	Text       string
	Cutin      Value
}

// SavedUserCommand describes a USER COMMAND record immediately before the PC.
type SavedUserCommand struct {
	Command       Word
	ArgumentCount Word
}

// ScriptSelection is a pending SELECT. Options and Messages are raw game bytes
// in display order.
type ScriptSelection struct {
	Options    []string
	Messages   []string
	TimeLimit  Value
	AutoSelect Value
	Special    Value
	Serial     Value
}

// ExecResult is one VM run result. ReturnCode is the control word that yielded
// (NEXT/END/PRINT/SELECT/SCRIPT/...), PC is the position after the VM updated
// it, and WorkUsed is the charged instruction budget.
type ExecResult struct {
	Status     Status
	ReturnCode Word
	PC         WordIndex
	WorkUsed   uint64
}
