package vm

// StringSystem owns the dynamic string slots written by sz_buf/wsprint and
// referenced by the 0x0FFFFFFF+index operand convention.
type StringSystem struct {
	slots  []string
	cursor int
}

func newStringSystem() StringSystem { return StringSystem{} }

// Alloc stores a string and returns its slot index.
func (s *StringSystem) Alloc(value string) int {
	idx := len(s.slots)
	s.slots = append(s.slots, value)
	return idx
}

// Get returns a slot, or "" when it is out of range.
func (s *StringSystem) Get(index int) string {
	if index < 0 || index >= len(s.slots) {
		return ""
	}
	return s.slots[index]
}

// Set stores value at index, growing the slot table so a handle minted by
// string_alloc or a script-written handle always addresses a real buffer.
func (s *StringSystem) Set(index int, value string) {
	if index < 0 {
		return
	}
	for len(s.slots) <= index {
		s.slots = append(s.slots, "")
	}
	s.slots[index] = value
}
