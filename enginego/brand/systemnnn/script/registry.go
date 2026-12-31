package script

// FunctionRegistry is the parsed user-function name list. The zero value is
// invalid; only ParseFunctionRegistry produces a valid registry.
type FunctionRegistry struct {
	names    []string
	stopF5ID Word
	valid    bool
}

// IsValid reports whether the registry was successfully parsed.
func (r *FunctionRegistry) IsValid() bool { return r != nil && r.valid }

// Size is the number of named user functions.
func (r *FunctionRegistry) Size() int {
	if r == nil {
		return 0
	}
	return len(r.names)
}

// GetName returns the function name for an id. A failed lookup leaves the
// caller's value untouched in the reference; here the bool is false.
func (r *FunctionRegistry) GetName(id int) (string, bool) {
	if !r.IsValid() || id < 0 || id >= len(r.names) {
		return "", false
	}
	return r.names[id], true
}

// StopF5ID is the id of the case-insensitive "stopf5" function, or NoWord.
func (r *FunctionRegistry) StopF5ID() Word {
	if !r.IsValid() {
		return NoWord
	}
	return r.stopF5ID
}

func registryWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func stopF5Name(name string) bool {
	const target = "stopf5"
	if len(name) != len(target) {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != target[i] {
			return false
		}
	}
	return true
}

// ParseFunctionRegistry parses the bounded CNameList configuration: names are
// the even tokens, separated by exactly one optional comma followed by
// whitespace. A comma after whitespace starts an empty token, matching the
// original parser.
func ParseFunctionRegistry(bytes []byte) (FunctionRegistry, Status) {
	failure := func(code ErrorCode, detail string) (FunctionRegistry, Status) {
		return FunctionRegistry{}, Status{Code: code, Word: NoWord, Detail: detail}
	}
	if len(bytes) > MaxFunctionConfigBytes {
		return failure(ErrorUnsupportedFormat, "Function configuration exceeds byte limit")
	}
	for _, b := range bytes {
		if b == 0 {
			return failure(ErrorInvalidFormat, "NUL in function configuration")
		}
	}
	var candidate FunctionRegistry
	candidate.stopF5ID = NoWord
	cursor := 0
	tokens := 0
	for cursor < len(bytes) {
		if bytes[cursor] == ',' {
			cursor++
		}
		for cursor < len(bytes) && registryWhitespace(bytes[cursor]) {
			cursor++
		}
		if cursor == len(bytes) {
			break
		}
		begin := cursor
		for cursor < len(bytes) && !registryWhitespace(bytes[cursor]) && bytes[cursor] != ',' {
			cursor++
		}
		length := cursor - begin
		if length > MaxFunctionTokenBytes || tokens >= MaxFunctionRegistryEntries*2 {
			return failure(ErrorUnsupportedFormat, "Function configuration exceeds token limits")
		}
		if tokens%2 == 0 {
			name := string(bytes[begin:cursor])
			candidate.names = append(candidate.names, name)
			if candidate.stopF5ID == NoWord && stopF5Name(name) {
				candidate.stopF5ID = Word(len(candidate.names) - 1)
			}
		}
		tokens++
	}
	if tokens%2 != 0 {
		return failure(ErrorInvalidFormat, "Function configuration has an unpaired token")
	}
	candidate.valid = true
	return candidate, OKStatus()
}
