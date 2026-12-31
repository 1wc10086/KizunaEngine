package script

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"strconv"
	"strings"
)

const (
	maxCalls = 128
	maxFlow  = 8192
)

type Loader func(name string) ([]byte, error)

type Choice struct {
	Index     int
	Label     string
	Text      string
	Available bool
}

type Cursor struct {
	File   string
	Offset int
	Mark   int
}

// State contains only portable values. Return addresses, the pending branch
// site and the next instruction point to NUL-record boundaries in the script.
type State struct {
	Cursor   Cursor
	Stack    []Cursor
	Vars     map[string]Value
	Random   uint32
	Offset   int
	Pending  int
	Choices  []Choice
	NameMode int
	Strings  [32]string
}

type Machine struct {
	load             Loader
	programs         map[string]*program
	p                *program
	pc, offset, mark int
	stack            []Cursor
	vars             map[string]Value
	random           uint32
	pending          int
	choices          []Choice
	nameMode         int
	strings          [32]string
}

func New(load Loader) *Machine {
	return &Machine{load: load, programs: make(map[string]*program), vars: make(map[string]Value), pending: -1, random: 1}
}

func (m *Machine) setFile(file string) (*program, error) {
	key := fileKey(file)
	if key == "" {
		return nil, fmt.Errorf("empty scenario name")
	}
	if p := m.programs[key]; p != nil {
		return p, nil
	}
	data, err := m.load(key)
	if err != nil {
		return nil, fmt.Errorf("scenario %s: %w", key, err)
	}
	p, err := parse(key, data)
	if err != nil {
		return nil, err
	}
	m.programs[key] = p
	return p, nil
}

func (m *Machine) entry(target string) (*program, int, error) {
	file, label, _ := strings.Cut(strings.TrimSpace(target), ":")
	p, err := m.setFile(file)
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(label) == "" {
		return p, 0, nil
	}
	pc, ok := p.labels[labelKey(label)]
	if !ok {
		return nil, 0, fmt.Errorf("unknown label %q in %s", label, p.name)
	}
	return p, pc, nil
}

func (m *Machine) Start(target string) error {
	p, pc, err := m.entry(target)
	if err != nil {
		return err
	}
	m.p, m.pc, m.offset, m.mark = p, pc, 0, 0
	m.stack, m.choices, m.pending = nil, nil, -1
	m.strings = [32]string{}
	for k := range m.vars {
		if k[0] != bankGlobal {
			delete(m.vars, k)
		}
	}
	return nil
}

func (m *Machine) File() string {
	if m.p == nil {
		return ""
	}
	return m.p.name
}
func (m *Machine) Offset() int              { return m.offset }
func (m *Machine) CurrentMark() int         { return m.mark }
func (m *Machine) SetNameMode(changed bool) { m.nameMode = int(boolean(changed)) }

// StringSlot supplies a replacement for $n in the text renderer. Slots zero
// and one are the player's names and are supplied by the session.
func (m *Machine) StringSlot(index int) string {
	if index < 0 || index >= len(m.strings) {
		return ""
	}
	return m.strings[index]
}

func cloneVars(in map[string]Value) map[string]Value {
	return maps.Clone(in)
}

func (m *Machine) cursor() Cursor {
	if m.p == nil {
		return Cursor{}
	}
	off := m.p.size
	if m.pc < len(m.p.code) {
		off = m.p.code[m.pc].Offset
	}
	return Cursor{m.p.name, off, m.mark}
}

func (m *Machine) Snapshot() State {
	pendingOff := -1
	if m.p != nil && m.pending >= 0 {
		pendingOff = m.p.code[m.pending].Offset
	}
	return State{Cursor: m.cursor(), Stack: append([]Cursor(nil), m.stack...), Vars: cloneVars(m.vars),
		Random: m.random, Offset: m.offset, Pending: pendingOff, Choices: append([]Choice(nil), m.choices...), NameMode: m.nameMode, Strings: m.strings}
}

func (m *Machine) resolveCursor(c Cursor) (*program, int, error) {
	p, err := m.setFile(c.File)
	if err != nil {
		return nil, 0, err
	}
	pc, ok := p.byOffset[c.Offset]
	if !ok || c.Mark < 0 {
		return nil, 0, fmt.Errorf("invalid cursor %s:%d", c.File, c.Offset)
	}
	return p, pc, nil
}

func (m *Machine) Restore(st State) error {
	if len(st.Stack) > maxCalls || len(st.Vars) > 13000 || st.NameMode < 0 || st.NameMode > 1 || st.Offset < 0 {
		return fmt.Errorf("marble: invalid machine state")
	}
	for _, text := range st.Strings {
		if len(text) > 1024 {
			return fmt.Errorf("marble: oversized string slot")
		}
	}
	p, pc, err := m.resolveCursor(st.Cursor)
	if err != nil {
		return err
	}
	for _, ret := range st.Stack {
		if _, _, err = m.resolveCursor(ret); err != nil {
			return err
		}
	}
	pending := -1
	if st.Pending >= 0 {
		x, ok := p.byOffset[st.Pending]
		if !ok {
			return fmt.Errorf("marble: invalid pending branch at %d", st.Pending)
		}
		b, ok := p.blocks[x]
		if !ok || len(st.Choices) != len(b.arms) {
			return fmt.Errorf("marble: invalid pending choice list")
		}
		for i, c := range st.Choices {
			if c.Index != i {
				return fmt.Errorf("marble: invalid pending choice index %d", c.Index)
			}
		}
		pending = x
	}
	m.p, m.pc, m.offset, m.mark = p, pc, st.Offset, st.Cursor.Mark
	m.stack, m.pending, m.choices = append([]Cursor(nil), st.Stack...), pending, append([]Choice(nil), st.Choices...)
	m.vars = make(map[string]Value, len(st.Vars))
	for name, v := range st.Vars {
		m.SetVar(name, v)
	}
	m.nameMode, m.random, m.strings = st.NameMode, st.Random, st.Strings
	return nil
}

func (m *Machine) Jump(name string) error {
	if m.p == nil {
		return fmt.Errorf("no active scenario")
	}
	pc, ok := m.p.labels[labelKey(name)]
	if !ok {
		return fmt.Errorf("%w %q in %s", ErrLabelNotFound, name, m.p.name)
	}
	m.pc, m.pending, m.choices = pc, -1, nil
	return nil
}

func (m *Machine) end() error {
	if len(m.stack) == 0 {
		m.pc = len(m.p.code)
		return io.EOF
	}
	ret := m.stack[len(m.stack)-1]
	p, pc, err := m.resolveCursor(ret)
	if err != nil {
		return err
	}
	m.stack = m.stack[:len(m.stack)-1]
	m.p, m.pc, m.mark = p, pc, ret.Mark
	return nil
}

func (m *Machine) Pending() ([]Choice, bool) {
	if m.pending < 0 {
		return nil, false
	}
	return append([]Choice(nil), m.choices...), true
}

func (m *Machine) Select(index int) error {
	if m.pending < 0 || index < 0 || index >= len(m.choices) || !m.choices[index].Available {
		return fmt.Errorf("marble: invalid branch selection %d", index)
	}
	m.pc = m.p.blocks[m.pending].arms[index].pc
	m.pending, m.choices = -1, nil
	return nil
}

func (m *Machine) guard(s string) (bool, error) {
	if s == "" {
		return true, nil
	}
	at, err := m.eval(s)
	return at != 0, err
}

func (m *Machine) flow(in Instruction, pc int) (Instruction, bool, error) {
	name := strings.TrimLeft(in.Name, "*@")
	switch name {
	case "call", "chain":
		p, next, err := m.entry(in.Args)
		if err != nil {
			// The executable returns failure from its archive search but the
			// caller advances when an optional entry is absent. The shipped
			// title's unused SEND fallback and LIST authoring script rely on it.
			if errors.Is(err, io.EOF) || errors.Is(err, ErrNotFound) {
				return in, false, nil
			}
			return in, false, in.errorf("%s %q: %v", name, in.Args, err)
		}
		if name == "call" {
			if len(m.stack) >= maxCalls {
				return in, false, in.errorf("call stack limit")
			}
			m.stack = append(m.stack, m.cursor())
		} else {
			m.stack = m.stack[:0]
		}
		m.p, m.pc, m.mark = p, next, 0
		return in, false, nil
	case "end":
		return in, false, m.end()
	case "go":
		if err := m.Jump(in.Args); err != nil && !errors.Is(err, ErrLabelNotFound) {
			return in, false, in.errorf("%v", err)
		}
		return in, false, nil
	case "if":
		cond, tail, err := conditionPrefix(in.Args)
		if err != nil || cond == "" || tail == "" {
			return in, false, in.errorf("invalid conditional %q", in.Args)
		}
		ok, err := m.guard(cond)
		if err != nil {
			return in, false, in.errorf("%v", err)
		}
		if !ok {
			return in, false, nil
		}
		if strings.ContainsRune("!*@", rune(tail[0])) {
			return m.flow(parseRecord(in.File, in.Offset, in.Line, tail), pc)
		}
		// Native GO/IF leave the read position alone when label lookup returns
		// -1 (L00438E1C). Some shipped menu/credit branches rely on that.
		if err = m.Jump(tail); err != nil && !errors.Is(err, ErrLabelNotFound) {
			return in, false, in.errorf("%v", err)
		}
		return in, false, nil
	case "switch", "select", "clickmap", "cjmp":
		b := m.p.blocks[pc]
		m.pc = b.after
		if name == "cjmp" {
			n := int64(m.nameMode)
			if in.Args != "" {
				var err error
				n, err = m.eval(in.Args)
				if err != nil {
					return in, false, in.errorf("%v", err)
				}
			}
			if n >= 0 && n < int64(len(b.arms)) {
				m.pc = b.arms[n].pc
			}
			return in, false, nil
		}
		var choices []Choice
		enabled := 0
		for i, a := range b.arms {
			ok, err := m.guard(a.cond)
			if err != nil {
				return in, false, in.errorf("branch %d: %v", i, err)
			}
			if name == "switch" {
				if ok && a.text == "" {
					m.pc = a.pc
					break
				}
				continue
			}
			if ok {
				enabled++
			}
			choices = append(choices, Choice{Index: i, Text: a.text, Label: a.text, Available: ok})
		}
		if name == "switch" || enabled == 0 {
			return in, false, nil
		}
		m.pending, m.choices = pc, choices
		return in, true, nil
	case "mark":
		i, err := strconv.Atoi(in.Args)
		if err != nil || i < 0 {
			return in, false, in.errorf("invalid mark %q", in.Args)
		}
		m.mark = i
	case "!", "calc", "ptset":
		if err := m.assignment(in.Args); err != nil {
			return in, false, in.errorf("%v", err)
		}
		in.Kind = KindVar
	case "string":
		lhs, text, ok := strings.Cut(in.Args, ",")
		slot, err := strconv.Atoi(strings.TrimSpace(lhs))
		if !ok || err != nil || slot < 0 || slot >= len(m.strings) || len(text) > 1024 {
			return in, false, in.errorf("invalid string slot %q", lhs)
		}
		m.strings[slot] = text
		in.Kind = KindVar
	case "gameinit":
		m.ResetLocals()
	}
	return in, true, nil
}

// ErrNotFound distinguishes an absent optional entry from a broken archive.
var ErrNotFound = errors.New("scenario not found")

// ErrLabelNotFound distinguishes the script's optional jump failure from a
// failure to restore a persisted or explicitly requested entry point.
var ErrLabelNotFound = errors.New("label not found")

func (m *Machine) Next() (Instruction, error) {
	if m.p == nil {
		return Instruction{}, fmt.Errorf("marble: no active scenario")
	}
	if m.pending >= 0 {
		return m.p.code[m.pending], nil
	}
	for executed := 0; executed < maxFlow; executed++ {
		if m.pc >= len(m.p.code) {
			if err := m.end(); err != nil {
				return Instruction{}, err
			}
			continue
		}
		pc := m.pc
		in := m.p.code[pc]
		m.pc++
		m.offset = in.Offset
		switch in.Name {
		case "", ":label", "}":
			continue
		case "{":
			m.pc = m.p.endBranch[pc]
			continue
		}
		out, emit, err := m.flow(in, pc)
		if emit || err != nil {
			return out, err
		}
	}
	return Instruction{}, fmt.Errorf("marble: too many control instructions without yielding in %s:%d", m.File(), m.Offset())
}
