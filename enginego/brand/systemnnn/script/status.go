// Package script is the Go port of the SystemNNN SPT script VM: SPT loading
// and validation, the word-code interpreter, the four-slot foreground
// scheduler and the user-function registry.
//
// The VM is deliberately word oriented. All script values are int32 and all
// arithmetic wraps modulo 2^32 exactly like the original C++17 engine. Callers
// should treat every Status failure as a normal script/runtime error; no
// boundary check panics.
package script

// Word is one raw SPT script word.
type Word = uint32

// Value is a signed script value. The VM performs arithmetic on the unsigned
// Word representation and converts back, so overflow wraps instead of
// trapping.
type Value = int32

// WordIndex is an index into a script's word array.
type WordIndex = uint32

// NoWord is the invalid word index sentinel (UINT32_MAX in the reference).
const NoWord WordIndex = ^WordIndex(0)

// Resource limits mirrored from the reference implementation.
const (
	// MaxScriptBytes bounds diagnostic-bridge script input.
	MaxScriptBytes = 4 * 1024 * 1024
	// MaxCallDepth is the SUB/RETURN stack capacity.
	MaxCallDepth = 249
	// MaxNumericEventParameters bounds a numeric system event payload.
	MaxNumericEventParameters = 258
	// MaxFunctionConfigBytes bounds a parsed function registry file.
	MaxFunctionConfigBytes = 64 * 1024
	// MaxFunctionRegistryEntries is the maximum number of function names.
	MaxFunctionRegistryEntries = 256
	// MaxFunctionTokenBytes is the maximum length of one registry token.
	MaxFunctionTokenBytes = 127
)

// ErrorCode classifies a Status. The set matches the reference engine.
type ErrorCode uint8

const (
	ErrorOK ErrorCode = iota
	ErrorNotFound
	ErrorReadFailed
	ErrorUnsupportedFormat
	ErrorInvalidFormat
	ErrorUnsupportedInstruction
	ErrorUnsupportedExpression
	ErrorNotLoaded
	ErrorBudgetExhausted
	ErrorCallbackFailed
	ErrorBusy
	ErrorCallStackUnderflow
	ErrorCallStackOverflow
	ErrorHostRejected
)

var errorNames = [...]string{
	"Ok",
	"NotFound",
	"ReadFailed",
	"UnsupportedFormat",
	"InvalidFormat",
	"UnsupportedInstruction",
	"UnsupportedExpression",
	"NotLoaded",
	"BudgetExhausted",
	"CallbackFailed",
	"Busy",
	"CallStackUnderflow",
	"CallStackOverflow",
	"HostRejected",
}

// ErrorName returns the stable name of an error code ("Ok" for success).
func ErrorName(code ErrorCode) string {
	if int(code) < len(errorNames) {
		return errorNames[code]
	}
	return "UnknownError"
}

func (c ErrorCode) String() string { return ErrorName(c) }

// Status is the VM's error/result type: an error code, the script word that
// caused it (NoWord when the failure has no position) and a human-readable
// detail. The zero value is a success with word 0; use OKStatus when the
// reference's default NoWord position matters.
type Status struct {
	Code   ErrorCode
	Word   WordIndex
	Detail string
}

// OK reports whether the status is a success.
func (s Status) OK() bool { return s.Code == ErrorOK }

// Error implements the error interface so a Status can be returned directly.
func (s Status) Error() string {
	if s.Code == ErrorOK {
		return "Ok"
	}
	if s.Word == NoWord {
		return ErrorName(s.Code) + ": " + s.Detail
	}
	return ErrorName(s.Code) + ": " + s.Detail
}

// OKStatus is the reference's default success value: code Ok, word NoWord.
func OKStatus() Status { return Status{Code: ErrorOK, Word: NoWord} }

// ValueFromWord converts a raw word to a signed value without relying on
// implementation-defined unsigned-to-signed conversion.
func ValueFromWord(word Word) Value {
	if word <= 0x7fffffff {
		return Value(word)
	}
	return -1 - Value(^word)
}

// ShortValue sign-extends the low 16 bits of a token.
func ShortValue(token Word) Value {
	value := token & 0xffff
	if value < 0x8000 {
		return Value(value)
	}
	return Value(value) - 0x10000
}
