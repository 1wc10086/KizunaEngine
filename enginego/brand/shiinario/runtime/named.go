package runtime

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/vm"
)

// namedVar is one named variable: its address and its element count. Named
// variables are dwords; "name[i]" indexes from the stored address.
type namedVar struct {
	Address uint32
	Count   int32
}

type namedScope struct {
	vars map[string]namedVar
}

func newNamedScope() *namedScope {
	return &namedScope{vars: make(map[string]namedVar)}
}

// AllocateNamed carves a zeroed block of count dwords from the named-variable
// region. Freed blocks of the same size are reused LIFO, exactly as
// ScnVm::AllocateNamed's m_namedFree does.
func (m *Machine) AllocateNamed(count int32) (uint32, error) {
	if count < 1 {
		count = 1
	}
	size := count * 4
	if freed := m.namedFree[size]; len(freed) > 0 {
		block := freed[len(freed)-1]
		m.namedFree[size] = freed[:len(freed)-1]
		if err := m.FillMemory(block, size, 0); err != nil {
			return 0, err
		}
		return block, nil
	}
	if uint64(m.namedTop)+uint64(size) > uint64(namedRegion)+uint64(namedLimit) {
		return 0, fmt.Errorf("runtime: named variables fill their memory")
	}
	at := m.namedTop
	m.namedTop = vm.Add32(m.namedTop, uint32(size))
	m.space.Discard(at, int64(size))
	return at, nil
}

// releaseScope returns every block of a scope to the size-keyed free lists.
func (m *Machine) releaseScope(scope *namedScope) {
	if scope == nil {
		return
	}
	for _, variable := range scope.vars {
		size := variable.Count * 4
		if size < 4 {
			size = 4
		}
		m.namedFree[size] = append(m.namedFree[size], variable.Address)
	}
}

// LeaveScopes drops the innermost n scopes of slot. n <= 0 (the engine's -1)
// drops all scopes. Released scope objects are reused by later declarations,
// matching ScnVm's m_freeScopes pool.
func (m *Machine) LeaveScopes(slot int, n int32) {
	if slot < 0 || slot >= vm.SlotCount {
		return
	}
	scopes := m.scopes[slot]
	drop := len(scopes)
	if n > 0 && int(n) < drop {
		drop = int(n)
	}
	for k := 0; k < drop; k++ {
		scope := scopes[len(scopes)-1]
		scopes = scopes[:len(scopes)-1]
		m.releaseScope(scope)
		clear(scope.vars)
		m.freeScopes = append(m.freeScopes, scope)
	}
	m.scopes[slot] = scopes
}

// Declared splits a declaration like "name[3]" into its name and element
// count. The bracketed size is evaluated as an expression when it is not a
// plain integer; a malformed size becomes 1, as ScnVm::Declared's max(1,n).
func (m *Machine) Declared(task *vm.Task, text []byte) (string, int32, error) {
	open := sjisFindByte(text, '[', 0)
	if open < 0 {
		return sjisTrim(text), 1, nil
	}
	close := sjisFindLastByte(text, ']')
	sizeText := text[open+1:]
	if close >= 0 && close > open {
		sizeText = text[open+1 : close]
	}
	count, ok := netTryParseInt(sizeText)
	if !ok {
		value, err := m.calculate(task, sizeText, true)
		if err != nil {
			return "", 0, err
		}
		count = value
	}
	if count < 1 {
		count = 1
	}
	return sjisTrim(text[:open]), count, nil
}

// NamedAddress resolves "name" or "name[index]" to an address: innermost local
// scope first, then the shared globals (created on first use). This is the
// engine's FUN_00434F60 as ScnVm::NamedAddress ports it.
func (m *Machine) NamedAddress(task *vm.Task, text []byte) (uint32, error) {
	name := text
	var index int32
	if open := sjisFindByte(text, '[', 0); open >= 0 {
		name = []byte(sjisTrim(text[:open]))
		close := sjisFindLastByte(text, ']')
		end := len(text)
		if close >= 0 && close > open {
			end = close
		}
		value, err := m.calculate(task, text[open+1:end], true)
		if err != nil {
			return 0, err
		}
		index = value
	} else {
		name = []byte(sjisTrim(text))
	}
	key := string(name)
	if task != nil && task.Slot >= 0 && task.Slot < vm.SlotCount {
		scopes := m.scopes[task.Slot]
		for i := len(scopes) - 1; i >= 0; i-- {
			if local, ok := scopes[i].vars[key]; ok {
				return vm.Add32(local.Address, uint32(index)*4), nil
			}
		}
	}
	global, ok := m.globals[key]
	if !ok {
		address, err := m.AllocateNamed(1)
		if err != nil {
			return 0, err
		}
		global = namedVar{Address: address, Count: 1}
		m.globals[key] = global
	}
	return vm.Add32(global.Address, uint32(index)*4), nil
}

// GlobalAddress resolves a global by name for the host, creating it when
// missing. This is ScnVm::GlobalAddress.
func (m *Machine) GlobalAddress(name string) (uint32, error) {
	return m.NamedAddress(m.tasks.Slot(0), []byte(name))
}

// sjisFindByte finds target at or after from, skipping two-byte Shift-JIS
// characters so a trail byte that happens to equal target is not matched.
func sjisFindByte(text []byte, target byte, from int) int {
	for at := 0; at < len(text); {
		if at >= from && text[at] == target {
			return at
		}
		step := 1
		if isSjisLead(text[at]) && at+1 < len(text) {
			step = 2
		}
		at += step
	}
	return -1
}

// sjisFindLastByte is sjisFindByte for the last occurrence.
func sjisFindLastByte(text []byte, target byte) int {
	found := -1
	for at := 0; at < len(text); {
		if text[at] == target {
			found = at
		}
		step := 1
		if isSjisLead(text[at]) && at+1 < len(text) {
			step = 2
		}
		at += step
	}
	return found
}

func isSjisLead(value byte) bool {
	return (value >= 0x81 && value <= 0x9F) || (value >= 0xE0 && value <= 0xFC)
}

// sjisTrim removes leading and trailing engine whitespace: ASCII spaces, tab
// through CR, and the full-width space 0x81 0x40 that the C++ trim treats as
// white. Trail bytes can look like spaces, so trailing removal walks whole
// characters rather than bytes.
func sjisTrim(text []byte) string {
	white := func(at int) (int, bool) {
		if at >= len(text) {
			return 0, false
		}
		if text[at] == ' ' || (text[at] >= 0x09 && text[at] <= 0x0D) {
			return 1, true
		}
		if text[at] == 0x81 && at+1 < len(text) && text[at+1] == 0x40 {
			return 2, true
		}
		return 0, false
	}
	start := 0
	for start < len(text) {
		n, ok := white(start)
		if !ok {
			break
		}
		start += n
	}
	end := start
	for at := start; at < len(text); {
		step := 1
		if isSjisLead(text[at]) && at+1 < len(text) {
			step = 2
		}
		if _, ok := white(at); !ok {
			end = at + step
		}
		at += step
	}
	if end < start {
		end = start
	}
	return string(text[start:end])
}

// netTryParseInt parses an ASCII integer with optional signing and surrounding
// whitespace, rejecting values outside the engine's 32-bit range and accepting
// 0x80000000 as a negative value. It mirrors ScnVm.cpp's NetTryParseInt.
func netTryParseInt(text []byte) (int32, bool) {
	start, end := 0, len(text)
	for start < end && isASCIISpace(text[start]) {
		start++
	}
	for end > start && isASCIISpace(text[end-1]) {
		end--
	}
	negative := false
	if start < end && (text[start] == '-' || text[start] == '+') {
		negative = text[start] == '-'
		start++
	}
	if start == end {
		return 0, false
	}
	var value int64
	for ; start < end; start++ {
		if text[start] < '0' || text[start] > '9' {
			return 0, false
		}
		value = value*10 + int64(text[start]-'0')
		if value > 0x80000000 {
			return 0, false
		}
	}
	if negative {
		value = -value
	}
	if value > 0x7FFFFFFF || value < -0x80000000 {
		return 0, false
	}
	return int32(value), true
}

func isASCIISpace(value byte) bool {
	return value == ' ' || (value >= 0x09 && value <= 0x0D)
}
