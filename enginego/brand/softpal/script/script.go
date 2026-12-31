// Package script implements the SoftPAL Sv20 script container: the bytecode
// image, the Point.dat target table, operand decoding and the audited opcode
// metadata generated from the reference implementation.
//
// The package is pure data: it never executes anything. The VM in
// brand/softpal/vm owns execution, which keeps format parsing testable without
// a runtime and lets tools (disassembler, dumps) reuse it.
package script

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ScriptMagic is the four-byte tag of every SoftPAL script image.
var ScriptMagic = [4]byte{'S', 'v', '2', '0'}

// CodeBase is the file offset where bytecode starts. The first 12 bytes are
// magic, a check value and the entry PC; every Point.dat offset is relative to
// this base, so the constant is part of the format, not an implementation
// detail.
const CodeBase uint32 = 12

// ErrScriptTooSmall reports a file shorter than the 12-byte header.
var ErrScriptTooSmall = errors.New("script: image shorter than the Sv20 header")

// BadMagicError carries the bytes that were found where the magic belongs.
type BadMagicError struct{ Got [4]byte }

func (e *BadMagicError) Error() string {
	return fmt.Sprintf("script: bad magic %q, want Sv20", string(e.Got[:]))
}

// ScriptImage is a validated view over script bytes. It does not copy: the
// caller owns the backing slice and must keep it alive.
type ScriptImage struct {
	bytes      []byte
	checkValue uint32
	entryPC    uint32
}

// Parse validates the header and returns a view over bytes.
func Parse(bytes []byte) (ScriptImage, error) {
	if len(bytes) < int(CodeBase) {
		return ScriptImage{}, ErrScriptTooSmall
	}
	if got := [4]byte{bytes[0], bytes[1], bytes[2], bytes[3]}; got != ScriptMagic {
		return ScriptImage{}, &BadMagicError{Got: got}
	}
	return ScriptImage{
		bytes:      bytes,
		checkValue: binary.LittleEndian.Uint32(bytes[4:]),
		entryPC:    binary.LittleEndian.Uint32(bytes[8:]),
	}, nil
}

// Bytes returns the raw image.
func (s ScriptImage) Bytes() []byte { return s.bytes }

// Len returns the image length.
func (s ScriptImage) Len() int { return len(s.bytes) }

// CheckValue is the engine's build identifier; SYSTEM.DAT must match it.
func (s ScriptImage) CheckValue() uint32 { return s.checkValue }

// EntryPC is the first bytecode address executed at boot.
func (s ScriptImage) EntryPC() uint32 { return s.entryPC }

// CodeBase returns the bytecode base offset.
func (s ScriptImage) CodeBase() uint32 { return CodeBase }

// Header formats the header fields for diagnostics.
func (s ScriptImage) Header() string {
	return fmt.Sprintf("# magic=Sv20 check=0x%08X code_base=0x%08X entry=0x%08X size=0x%08X",
		s.checkValue, CodeBase, s.entryPC, len(s.bytes))
}
