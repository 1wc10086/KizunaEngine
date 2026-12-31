package vm

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
)

// RealLive variables.
//
//	bank            scope                       size
//	intA–intF       local (saved with a game)   2000
//	intG, intZ      global (shared by saves)    2000
//	intL            per call frame (*_with)     40
//	strS            local                      2000
//	strM            global                     2000
//	strK            per call frame             3
//
// Integer banks can also be addressed as packed arrays of 1-, 2-, 4- or
// 8-bit values (intAb, intA2b, intA4b, intA8b): in bytecode the bank byte is
// bank + 26*widthCode. Strings are stored decoded; the local and global name
// tables (％Ａ, ＊Ａ) have 702 entries each (Ａ–Ｚ and ＡＡ–ＺＺ).
//
// A savepoint snapshots local memory so that saving always stores the state
// of the last savepoint rather than the current one.

const (
	// BankSize is the number of 32-bit words per variable bank.
	BankSize = 2000
	// IntLSize is the size of the per-frame intL bank.
	IntLSize = 40
	// StrKSize is the size of the per-frame strK bank.
	StrKSize = 3
	// NameCount is the size of the local/global name tables.
	NameCount = 702
)

const (
	// BankZ is the global intZ bank.
	BankZ uint8 = 7
	// BankL is the per-frame intL bank.
	BankL uint8 = 8
)

// IntRef is a decoded integer memory reference.
type IntRef struct {
	// Bank is 0–6 = A–G, 7 = Z, 8 = L.
	Bank uint8
	// Width is 0 = 32-bit, 1 = 1-bit, 2 = 2-bit, 3 = 4-bit, 4 = 8-bit.
	Width uint8
	Index int32
}

// IntRefFromBytecode decodes a bytecode bank byte.
func IntRefFromBytecode(b byte, index int32) (IntRef, bool) {
	width := b / 26
	var bank uint8
	switch base := b % 26; {
	case base <= 6:
		bank = base
	case base == format.BankIntZ:
		bank = BankZ
	case base == format.BankIntL:
		bank = BankL
	default:
		return IntRef{}, false
	}
	if width > 4 {
		return IntRef{}, false
	}
	return IntRef{Bank: bank, Width: width, Index: index}, true
}

// NamedIntRef decodes A–G, Z or L with an optional width suffix ("b",
// "2b", "4b", "8b").
func NamedIntRef(name string, index int32) (IntRef, bool) {
	if name == "" {
		return IntRef{}, false
	}
	var bank uint8
	switch c := name[0]; {
	case c >= 'A' && c <= 'G':
		bank = c - 'A'
	case c == 'Z', c == 'z':
		bank = BankZ
	case c == 'L', c == 'l':
		bank = BankL
	default:
		return IntRef{}, false
	}
	var width uint8
	switch name[1:] {
	case "":
		width = 0
	case "b", "B", "1b", "1B":
		width = 1
	case "2b", "2B":
		width = 2
	case "4b", "4B":
		width = 3
	case "8b", "8B":
		width = 4
	default:
		return IntRef{}, false
	}
	return IntRef{Bank: bank, Width: width, Index: index}, true
}

// Bytecode re-encodes the reference as a bank byte.
func (r IntRef) Bytecode() uint8 {
	base := r.Bank
	switch r.Bank {
	case BankZ:
		base = format.BankIntZ
	case BankL:
		base = format.BankIntL
	}
	return base + 26*r.Width
}

// Name renders the reference for diagnostics.
func (r IntRef) Name() string {
	bank := "L"
	switch {
	case r.Bank <= 6:
		bank = string(rune('A' + r.Bank))
	case r.Bank == BankZ:
		bank = "Z"
	}
	width := [...]string{"", "b", "2b", "4b", "8b"}[min(r.Width, 4)]
	return fmt.Sprintf("int%s%s[%d]", bank, width, r.Index)
}

// Bits is the element width.
func (r IntRef) Bits() uint32 {
	if r.Width == 0 {
		return 32
	}
	return 1 << (r.Width - 1)
}

// Capacity is the number of addressable elements in a bank of words 32-bit
// words.
func (r IntRef) Capacity(words int) int { return words * 32 / int(r.Bits()) }

// Read reads from a bank's 32-bit words.
func (r IntRef) Read(words []int32) (int32, error) {
	index := r.checkedIndex(len(words))
	if r.Width == 0 {
		return words[index], nil
	}
	bits := r.Bits()
	perWord := 32 / bits
	word := uint32(words[index/int(perWord)])
	shift := uint32(index%int(perWord)) * bits
	return int32((word >> shift) & ((1 << bits) - 1)), nil
}

// Write writes into a bank's 32-bit words.
func (r IntRef) Write(words []int32, value int32) error {
	index := r.checkedIndex(len(words))
	if r.Width == 0 {
		words[index] = value
		return nil
	}
	bits := r.Bits()
	perWord := 32 / bits
	mask := uint32(1)<<bits - 1
	shift := uint32(index%int(perWord)) * bits
	word := &words[index/int(perWord)]
	*word = int32(uint32(*word)&^(mask<<shift) | (uint32(value)&mask)<<shift)
	return nil
}

func (r IntRef) checkedIndex(words int) int {
	if r.Index < 0 || int(r.Index) >= r.Capacity(words) {
		panic(fmt.Sprintf("vm: %s is out of range", r.Name()))
	}
	return int(r.Index)
}

// LocalMemory is memory saved with a game.
type LocalMemory struct {
	// Ints are intA–intF.
	Ints       [6][]int32
	StrS       []string
	LocalNames []string
}

// NewLocalMemory allocates a zeroed local memory.
func NewLocalMemory() *LocalMemory {
	local := &LocalMemory{
		StrS:       make([]string, BankSize),
		LocalNames: make([]string, NameCount),
	}
	for i := range local.Ints {
		local.Ints[i] = make([]int32, BankSize)
	}
	return local
}

// Clone deep-copies local memory (savepoint snapshots).
func (l *LocalMemory) Clone() *LocalMemory {
	out := &LocalMemory{
		StrS:       append([]string(nil), l.StrS...),
		LocalNames: append([]string(nil), l.LocalNames...),
	}
	for i := range l.Ints {
		out.Ints[i] = append([]int32(nil), l.Ints[i]...)
	}
	return out
}

// GlobalMemory is memory shared by every save.
type GlobalMemory struct {
	IntG        []int32
	IntZ        []int32
	StrM        []string
	GlobalNames []string
	// Kidoku maps scenario number to read kidoku markers (bit set).
	Kidoku map[int32][]uint64
	// AllRead is ALLSET_READFLAG: everything counts as read.
	AllRead bool
}

// NewGlobalMemory allocates a zeroed global memory.
func NewGlobalMemory() *GlobalMemory {
	return &GlobalMemory{
		IntG:        make([]int32, BankSize),
		IntZ:        make([]int32, BankSize),
		StrM:        make([]string, BankSize),
		GlobalNames: make([]string, NameCount),
		Kidoku:      make(map[int32][]uint64),
	}
}

// FrameMemory holds per-call-frame variables.
type FrameMemory struct {
	IntL []int32
	StrK []string
}

// NewFrameMemory allocates a zeroed frame memory.
func NewFrameMemory() *FrameMemory {
	return &FrameMemory{IntL: make([]int32, IntLSize), StrK: make([]string, StrKSize)}
}

// Memory is the full variable state of a machine.
type Memory struct {
	Local  *LocalMemory
	Global *GlobalMemory
	// Savepoint is local memory at the last savepoint.
	Savepoint *LocalMemory
}

// NewMemory allocates empty memory banks.
func NewMemory() *Memory {
	return &Memory{Local: NewLocalMemory(), Global: NewGlobalMemory(), Savepoint: NewLocalMemory()}
}

func (m *Memory) words(bank uint8, frame *FrameMemory) []int32 {
	switch {
	case bank <= 5:
		return m.Local.Ints[bank]
	case bank == 6:
		return m.Global.IntG
	case bank == BankZ:
		return m.Global.IntZ
	case bank == BankL:
		return frame.IntL
	default:
		panic(fmt.Sprintf("vm: invalid integer bank %d", bank))
	}
}

// Int reads a reference from the frame's banks.
func (m *Memory) Int(reference IntRef, frame *FrameMemory) (int32, error) {
	return reference.Read(m.words(reference.Bank, frame))
}

// SetInt writes a reference into the frame's banks.
func (m *Memory) SetInt(reference IntRef, value int32, frame *FrameMemory) error {
	return reference.Write(m.words(reference.Bank, frame), value)
}

// StrTarget is a writable string location.
type StrTarget struct {
	Bank  uint8
	Index int32
}

// String reads a string bank slot.
func (m *Memory) String(bankByte uint8, index int32, frame *FrameMemory) (string, error) {
	if index < 0 || int(index) >= BankSize {
		return "", fmt.Errorf("vm: string index %d is out of range", index)
	}
	slot := int(index)
	switch bankByte {
	case format.BankStrS:
		return m.Local.StrS[slot], nil
	case format.BankStrM:
		return m.Global.StrM[slot], nil
	case format.BankStrK:
		if slot < len(frame.StrK) {
			return frame.StrK[slot], nil
		}
		return "", nil
	default:
		return "", fmt.Errorf("vm: invalid string bank 0x%02x", bankByte)
	}
}

// SetString writes a string bank slot.
func (m *Memory) SetString(bankByte uint8, index int32, value string, frame *FrameMemory) error {
	if index < 0 || int(index) >= BankSize {
		return fmt.Errorf("vm: string index %d is out of range", index)
	}
	slot := int(index)
	switch bankByte {
	case format.BankStrS:
		m.Local.StrS[slot] = value
	case format.BankStrM:
		m.Global.StrM[slot] = value
	case format.BankStrK:
		for len(frame.StrK) <= slot {
			frame.StrK = append(frame.StrK, "")
		}
		frame.StrK[slot] = value
	default:
		return fmt.Errorf("vm: invalid string bank 0x%02x", bankByte)
	}
	return nil
}

// SavepointInt is a local integer's value at the last savepoint (global and
// call frame variables have none).
func (m *Memory) SavepointInt(reference IntRef) (int32, bool) {
	if reference.Bank > 5 {
		return 0, false
	}
	value, err := reference.Read(m.Savepoint.Ints[reference.Bank])
	return value, err == nil
}

// TakeSavepoint snapshots local memory.
func (m *Memory) TakeSavepoint() { m.Savepoint = m.Local.Clone() }

// HasBeenRead reports whether a kidoku marker was read before.
func (m *Memory) HasBeenRead(scene, kidoku int32) bool {
	if m.Global.AllRead {
		return true
	}
	if kidoku < 0 {
		return false
	}
	bits := m.Global.Kidoku[scene]
	word := int(kidoku / 64)
	return word < len(bits) && bits[word]&(1<<(uint(kidoku)%64)) != 0
}

// RecordKidoku marks a kidoku marker as read.
func (m *Memory) RecordKidoku(scene, kidoku int32) {
	if kidoku < 0 {
		return
	}
	bits := m.Global.Kidoku[scene]
	word := int(kidoku / 64)
	for len(bits) <= word {
		bits = append(bits, 0)
	}
	bits[word] |= 1 << (uint(kidoku) % 64)
	m.Global.Kidoku[scene] = bits
}

// NameIndex maps Ａ..Ｚ, ＡＡ..ＺＺ to a name table slot (0-based).
func NameIndex(letters string) (int, bool) {
	var digits []int
	for _, c := range letters {
		switch {
		case c >= 'Ａ' && c <= 'Ｚ':
			digits = append(digits, int(c-'Ａ'))
		case c >= 'A' && c <= 'Z':
			digits = append(digits, int(c-'A'))
		default:
			return 0, false
		}
	}
	switch len(digits) {
	case 1:
		return digits[0], true
	case 2:
		return 26 + digits[0]*26 + digits[1], true
	default:
		return 0, false
	}
}

// Name reads a name table slot.
func (m *Memory) Name(local bool, index int) string {
	table := m.Global.GlobalNames
	if local {
		table = m.Local.LocalNames
	}
	if index < 0 || index >= len(table) {
		return ""
	}
	return table[index]
}

// SetName writes a name table slot.
func (m *Memory) SetName(local bool, index int, value string) {
	table := m.Global.GlobalNames
	if local {
		table = m.Local.LocalNames
	}
	if index >= 0 && index < len(table) {
		table[index] = value
	}
}
