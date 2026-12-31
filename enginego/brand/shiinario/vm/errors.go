package vm

import "errors"

// Errors returned by this package. They are sentinels: callers should test
// them with errors.Is and may wrap them with context.
var (
	// ErrBeyondMemory reports an address range that extends past the end of
	// the 4 GiB address space plus its guard.
	ErrBeyondMemory = errors.New("vm: address range beyond script memory")
	// ErrPartBoundary reports a request for one contiguous []byte that spans
	// more than one 1 MiB commit part. Reads and writes that may span parts
	// must use Read/Write, which copy across parts and wrap at 4 GiB.
	ErrPartBoundary = errors.New("vm: range crosses a memory part")
	// ErrUnknownOpcode reports an opcode absent from the selected table.
	ErrUnknownOpcode = errors.New("vm: unknown opcode")
	// ErrUnsupportedOperand reports an operand type byte the engine does not
	// define.
	ErrUnsupportedOperand = errors.New("vm: unsupported operand type")
	// ErrDynamicOperand reports an operand whose layout effect depends on a
	// runtime value when no ValueResolver was supplied (SPRITE234 / GLYPH250).
	ErrDynamicOperand = errors.New("vm: operand layout depends on a runtime value")
	// ErrMalformed reports a structurally impossible instruction or table:
	// a scan without its terminator, an impossible length, an unparsable
	// layout item, and similar corruption.
	ErrMalformed = errors.New("vm: malformed script or opcode table")
	// ErrTableMissing reports that the embedded table for a version is absent.
	ErrTableMissing = errors.New("vm: opcode table missing")
	// ErrOutOfModuleMemory reports that a module does not fit in the code
	// region.
	ErrOutOfModuleMemory = errors.New("vm: out of module memory")
	// ErrInvalidSlot reports a slot index outside [0, Slots).
	ErrInvalidSlot = errors.New("vm: invalid slot")
)
