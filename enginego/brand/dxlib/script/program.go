// Package script decodes the two Lune-family MDE0 visual-novel script
// archives and models the native VM state used by their save files.
package script

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"kizuna/enginego/core/textcodec"
)

var (
	ErrInvalidProgram = errors.New("dxlib script: invalid program")
	ErrInvalidBranch  = errors.New("dxlib script: invalid branch target")
)

const maximumProgram = 32 << 20

// Instr is one native command. Off is the byte PC at the u16 source line.
type Instr struct {
	Name string
	Off  int
	Line int
	Len  int
	Span int
	Op   byte
	Args []byte
}

// Program is the plaintext body of one script record, plus its string/label pools.
type Program struct {
	Name        string
	Key         []byte
	Code        []byte
	Cmds        []Instr
	Text        []string
	Size, Lines int
	Labels      map[string]int
	LineIDs     []int
	// Pool holds the full CP932 pool in native index order: operands first,
	// then label names. Text is the operand-only prefix of Pool, and
	// OperandCount is its length. Branch operands index Pool directly.
	Pool         []string
	OperandCount int
}

func Parse(raw, key []byte) (*Program, error) {
	decoded, err := Decode(raw, key)
	if err != nil {
		return nil, err
	}
	if len(decoded) < 0x10 {
		return nil, fmt.Errorf("%w: record smaller than header", ErrInvalidProgram)
	}
	body, cmdSize := int(binary.LittleEndian.Uint32(decoded)), int(binary.LittleEndian.Uint32(decoded[4:]))
	stringCount := int(binary.LittleEndian.Uint16(decoded[8:]))
	labelCount := int(binary.LittleEndian.Uint16(decoded[10:]))
	lineCount := int(binary.LittleEndian.Uint32(decoded[12:]))
	if body != len(decoded)-0x10 || cmdSize > body || stringCount > 1<<16 || labelCount > 2048 || lineCount > 1<<20 {
		return nil, fmt.Errorf("%w: header body=%d cmd=%d strings=%d labels=%d lines=%d", ErrInvalidProgram, body, cmdSize, stringCount, labelCount, lineCount)
	}
	tableEnd := 0x10 + cmdSize + labelCount*2
	if tableEnd > len(decoded) {
		return nil, fmt.Errorf("%w: offset table overruns record", ErrInvalidProgram)
	}
	p := &Program{Key: append([]byte(nil), key...), Code: append([]byte(nil), decoded[0x10:0x10+cmdSize]...), Size: cmdSize, Lines: lineCount, Labels: make(map[string]int), LineIDs: make([]int, 0, labelCount)}
	if err := p.parseCommands(); err != nil {
		return nil, err
	}
	pool := decoded[tableEnd:]
	if len(pool) != 0 && pool[len(pool)-1] != 0 {
		return nil, fmt.Errorf("%w: unterminated string pool", ErrInvalidProgram)
	}
	for at := 0; at < len(pool); {
		end := bytesIndexByte(pool, 0, at)
		if end < at {
			return nil, fmt.Errorf("%w: missing string terminator", ErrInvalidProgram)
		}
		p.Text = append(p.Text, textcodec.DecodeCP932(pool[at:end]))
		at = end + 1
	}
	if len(p.Text) < stringCount+labelCount {
		return nil, fmt.Errorf("%w: truncated string/label pools (%d < %d+%d)", ErrInvalidProgram, len(p.Text), stringCount, labelCount)
	}
	// Keep the raw pool so command operands that reference label names
	// (0x1c JumpLabel uses a pool index, and some compilers emit an index in
	// the label half) resolve against the same numbering the native loader
	// built. Text stays limited to the operand half for presentation strings.
	p.Pool = append([]string(nil), p.Text...)
	p.OperandCount = stringCount
	for i := 0; i < labelCount; i++ {
		label := strings.ToUpper(strings.TrimSpace(p.Text[stringCount+i]))
		off := int(binary.LittleEndian.Uint16(decoded[0x10+cmdSize+2*i:]))
		if label == "" || off < 0 || off >= cmdSize || p.instruction(off) == nil {
			return nil, fmt.Errorf("%w: invalid label %d %q at %#x", ErrInvalidProgram, i, label, off)
		}
		p.LineIDs = append(p.LineIDs, off)
		p.Labels[label] = off
		p.Labels[fmt.Sprintf("#%d", i)] = off
	}
	// Native label names live in the last labelCount strings. Drop them from
	// the command operand pool after indexing so command string references match.
	p.Text = p.Text[:stringCount]
	return p, nil
}

func Decode(raw, key []byte) ([]byte, error) {
	if len(raw) < 0x10 || len(raw) > maximumProgram || len(key) == 0 || len(key) > 64 {
		return nil, fmt.Errorf("%w: invalid entry size or cipher", ErrInvalidProgram)
	}
	if int(binary.LittleEndian.Uint32(raw)) != len(raw)-0x10 {
		return nil, fmt.Errorf("%w: MDE0 envelope length", ErrInvalidProgram)
	}
	out := append([]byte(nil), raw...)
	for i := 0x10; i < len(out); i++ {
		out[i] += key[i%len(key)]
	}
	return out, nil
}

func isExprOp(op byte) bool { return op == 0x06 || op == 0x1d || op == 0x29 }

// exprSpan follows the original token terminator even when the stored length
// byte is stale; the interpreter scans 0x06/1d/29 until 0xff.
func exprSpan(code []byte, at int) (int, error) {
	for steps := 0; steps < 4096; steps++ {
		if at >= len(code) {
			return 0, fmt.Errorf("unterminated expression")
		}
		t := code[at]
		at++
		switch {
		case t < 0xeb:
			at++
		case t == 0xeb:
			at++
		case t == 0xec:
			at += 2
		case t == 0xed:
			at += 4
		case t == 0xff:
			return at, nil
		}
		if at > len(code) {
			return 0, fmt.Errorf("expression overruns command stream")
		}
	}
	return 0, fmt.Errorf("expression exceeds token limit")
}

func (p *Program) parseCommands() error {
	for at := 0; at < len(p.Code); {
		// Every real command stream ends with a single zero byte after the
		// final marker; it is a terminator, not an instruction prefix.
		if at == len(p.Code)-1 && p.Code[at] == 0 {
			return nil
		}
		if len(p.Code)-at < 3 {
			return fmt.Errorf("%w: truncated command header at %#x", ErrInvalidProgram, at)
		}
		line, length := int(binary.LittleEndian.Uint16(p.Code[at:])), int(p.Code[at+2])
		if length == 0 {
			// A zero length marker is normally a three-byte source annotation.
			// SORETUMA also emits zero-length expression statements; when the
			// next byte is an expression opcode the token stream follows the
			// prefix and the record stays in sync only if it is scanned.
			if at+4 <= len(p.Code) && isExprOp(p.Code[at+3]) {
				exprEnd, err := exprSpan(p.Code, at+4)
				if err == nil && exprEnd <= len(p.Code) {
					p.Cmds = append(p.Cmds, Instr{Name: p.Name, Off: at, Line: line, Span: exprEnd - at, Op: p.Code[at+3], Args: append([]byte(nil), p.Code[at+4:exprEnd]...)})
					at = exprEnd
					continue
				}
			}
			p.Cmds = append(p.Cmds, Instr{Off: at, Line: line, Span: 3, Op: 0xff})
			at += 3
			continue
		}
		if at+4 > len(p.Code) {
			return fmt.Errorf("%w: missing opcode at %#x", ErrInvalidProgram, at)
		}
		op := p.Code[at+3]
		span := 3 + length
		end := at + span
		if isExprOp(op) {
			exprEnd, err := exprSpan(p.Code, at+4)
			if err != nil {
				return fmt.Errorf("%w: expr at %#x: %v", ErrInvalidProgram, at, err)
			}
			end = exprEnd
			span = end - at
		}
		if end > len(p.Code) {
			return fmt.Errorf("%w: command at %#x exceeds program", ErrInvalidProgram, at)
		}
		p.Cmds = append(p.Cmds, Instr{Name: p.Name, Off: at, Line: line, Len: length, Span: span, Op: op, Args: append([]byte(nil), p.Code[at+4:end]...)})
		at = end
	}
	return nil
}

func bytesIndexByte(b []byte, c byte, start int) int {
	for i := start; i < len(b); i++ {
		if b[i] == c {
			return i
		}
	}
	return -1
}

type Value struct{ N int32 }

func IntValue(v int64) Value { return Value{N: int32(v)} }
func (v Value) Int() int64   { return int64(v.N) }

type ReturnPoint struct {
	FileName string
	PC       int
	Blocks   []int
}
type State struct {
	FileName                string
	PC                      int
	Depth, BlockDepth, Wait int32
	Skip                    int8
	Calls                   []string
	ReturnPCs               []int
	Blocks                  []int
	ReturnBlocks            [][]int
	// Variables is the field the session save/load path writes. Vars is the
	// older spelling kept as an alias; Snapshot fills both and Restore prefers
	// Variables when present.
	Variables map[string]Value
	Vars      map[string]Value
}
type Loader func(name string) ([]byte, error)
type Machine struct {
	load                  Loader
	key                   []byte
	programs              map[string]*Program
	current               *Program
	pc                    int
	depth, block, pending int32
	skipDepth             int8
	evalMode              byte
	lineBase              int
	vars                  map[string]Value
	textSlots             map[string]int32
	calls                 []ReturnPoint
	blocks                []int
	readScene             func(int) bool
	unlockScene           func(int)
}

func NewVM(load Loader, key []byte) *Machine {
	return &Machine{load: load, key: append([]byte(nil), key...), programs: make(map[string]*Program), vars: make(map[string]Value), textSlots: make(map[string]int32)}
}

// BindSceneFlags keeps the VM's persistent scene bit bank shared with save00.
func (m *Machine) BindSceneFlags(read func(int) bool, unlock func(int)) {
	m.readScene, m.unlockScene = read, unlock
}

func (m *Machine) CallDepth() int    { return len(m.calls) }
func (m *Machine) Program() *Program { return m.current }
func (m *Machine) Position() int     { return m.pc }
func (m *Machine) CurrentFile() string {
	if m.current == nil {
		return ""
	}
	return m.current.Name
}
func (m *Machine) Variables() map[string]Value {
	out := make(map[string]Value, len(m.vars))
	for k, v := range m.vars {
		out[k] = v
	}
	return out
}
func (m *Machine) Calls() []string {
	out := make([]string, len(m.calls))
	for i, v := range m.calls {
		out[i] = v.FileName
	}
	return out
}
func (m *Machine) SetVar(id int, v int32)          { _ = m.setVariable(id, v) }
func (m *Machine) Var(id int) (int32, bool)        { v, err := m.readVariable(id); return v, err == nil }
func (m *Machine) VarNumber(id int) (int32, error) { return m.readVariable(id) }

func (m *Machine) program(name string) (*Program, error) {
	key := strings.ToUpper(strings.TrimSpace(strings.SplitN(name, ":", 2)[0]))
	if p := m.programs[key]; p != nil {
		return p, nil
	}
	if m.load == nil {
		return nil, fmt.Errorf("dxlib script: no resource loader")
	}
	raw, err := m.load(key)
	if err != nil {
		return nil, err
	}
	p, err := Parse(raw, m.key)
	if err != nil {
		return nil, fmt.Errorf("dxlib script %s: %w", key, err)
	}
	p.Name = key
	for i := range p.Cmds {
		p.Cmds[i].Name = key
	}
	m.programs[key] = p
	return p, nil
}
func (m *Machine) target(name string) (*Program, int, error) {
	p, err := m.program(name)
	if err != nil {
		return nil, 0, err
	}
	if _, label, labelled := strings.Cut(name, ":"); labelled {
		off, ok := p.Labels[strings.ToUpper(strings.TrimSpace(label))]
		if !ok {
			return nil, 0, fmt.Errorf("dxlib script: label %q missing from %s", label, p.Name)
		}
		return p, off, nil
	}
	return p, 0, nil
}

func (m *Machine) Start(name string) error {
	if err := m.Transfer(name); err != nil {
		return err
	}
	m.vars = make(map[string]Value)
	m.textSlots = make(map[string]int32)
	m.pending, m.evalMode, m.lineBase = 0, 0, 0
	return nil
}

// Transfer implements 0x1a. It changes the root scenario and leaves the
// game's variables intact. 0x1b saves exactly one return point instead.
func (m *Machine) Transfer(name string) error {
	p, pc, err := m.target(name)
	if err != nil {
		return err
	}
	m.current, m.pc = p, pc
	m.calls, m.blocks = nil, nil
	m.depth, m.block, m.skipDepth = 0, 0, 0
	return nil
}

func (m *Machine) Call(name string) error {
	p, pc, err := m.target(name)
	if err != nil {
		return err
	}
	if m.current != nil {
		if len(m.calls) >= 10 {
			return fmt.Errorf("dxlib script: call depth overflow")
		}
		m.calls = append(m.calls, ReturnPoint{FileName: m.current.Name, PC: m.pc, Blocks: append([]int(nil), m.blocks...)})
	}
	m.current, m.pc = p, pc
	m.depth, m.skipDepth = int32(len(m.calls)), 0
	// In the original the nested scenario starts at its caller's block depth.
	// Its own frames are stacked above that boundary and discarded on return.
	return nil
}

// transferOrSkip and callOrSkip mirror the native dispatcher's handling of an
// unresolvable target. The shipped SORETUMA script archive omits TXSP02A and
// TXSP06A although LIST calls them, and the original engine only logs a load
// failure and continues; faulting would strand that branch.
func (m *Machine) transferOrSkip(name string) error {
	err := m.Transfer(name)
	if err != nil && m.missingTarget(name, err) {
		return nil
	}
	return err
}

func (m *Machine) callOrSkip(name string) error {
	err := m.Call(name)
	if err != nil && m.missingTarget(name, err) {
		return nil
	}
	return err
}

func (m *Machine) jumpLabelOrSkip(name string) error {
	err := m.JumpLabel(name)
	if err != nil && m.missingTarget(name, err) {
		return nil
	}
	return err
}

// missingTarget reports whether the failure is a missing file or label rather
// than a malformed program. Corrupt data must still stop playback.
func (m *Machine) missingTarget(name string, err error) bool {
	if errors.Is(err, ErrInvalidProgram) || errors.Is(err, ErrInvalidBranch) {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "not found") ||
		strings.Contains(msg, "no such file") ||
		strings.Contains(msg, "label") && strings.Contains(msg, "missing")
}

func (m *Machine) JumpLabel(name string) error {
	if m.current == nil {
		return fmt.Errorf("dxlib script: no current program")
	}
	off, ok := m.current.Labels[strings.ToUpper(strings.TrimSpace(name))]
	if !ok {
		return fmt.Errorf("dxlib script: label %q missing from %s", name, m.current.Name)
	}
	if err := m.JumpOffset(off); err != nil {
		return err
	}
	base := 0
	if len(m.calls) != 0 {
		base = len(m.calls[len(m.calls)-1].Blocks)
	}
	m.blocks = m.blocks[:min(base, len(m.blocks))]
	m.block, m.skipDepth = int32(len(m.blocks)), 0
	return nil
}

func (m *Machine) Return() error {
	if len(m.calls) == 0 {
		m.current, m.pc, m.blocks, m.block = nil, 0, nil, 0
		return nil
	}
	r := m.calls[len(m.calls)-1]
	p, err := m.program(r.FileName)
	if err != nil {
		return err
	}
	m.calls = m.calls[:len(m.calls)-1]
	m.current, m.pc, m.blocks = p, r.PC, r.Blocks
	m.depth, m.block, m.skipDepth = int32(len(m.calls)), int32(len(m.blocks)), 0
	return nil
}

// BeginChoice records the common exit PC before dispatching a case. The
// selected case can run through calls and ordinary conditionals first.
func (m *Machine) BeginChoice(end int) error {
	if m.current == nil || !m.current.validPC(end) {
		return fmt.Errorf("%w: choice end %#x", ErrInvalidBranch, end)
	}
	return m.pushBlock(end)
}

func (m *Machine) pushBlock(end int) error {
	if len(m.blocks) >= 10 {
		return fmt.Errorf("dxlib script: block depth overflow")
	}
	m.blocks = append(m.blocks, end)
	m.block = int32(len(m.blocks))
	return nil
}

func (m *Machine) popBlock() {
	if len(m.blocks) != 0 {
		m.blocks = m.blocks[:len(m.blocks)-1]
		m.block = int32(len(m.blocks))
	}
}

func (m *Machine) JumpOffset(off int) error {
	if m.current == nil {
		return fmt.Errorf("dxlib script: no current program")
	}
	if !m.current.validPC(off) {
		return fmt.Errorf("%w: %s %#x", ErrInvalidBranch, m.current.Name, off)
	}
	m.pc = off
	return nil
}

func (p *Program) atEnd(off int) bool {
	return off == p.Size || off == p.Size-1 && len(p.Code) == p.Size && p.Code[off] == 0
}

func (p *Program) validPC(off int) bool {
	return off >= 0 && off <= p.Size && (p.atEnd(off) || p.instruction(off) != nil)
}

func (m *Machine) Next() (Instr, bool, error) {
	for m.current != nil {
		if m.current.atEnd(m.pc) {
			if len(m.calls) == 0 {
				break
			}
			if err := m.Return(); err != nil {
				return Instr{}, false, err
			}
			continue
		}
		ins := m.current.instruction(m.pc)
		if ins == nil {
			return Instr{}, false, fmt.Errorf("%w: pc %#x in %s", ErrInvalidProgram, m.pc, m.current.Name)
		}
		m.pc = ins.Off + ins.Span
		rejected := m.skipDepth == 1
		m.skipDepth = 0
		if !rejected || ins.Op == 0x08 {
			if rejected {
				m.skipDepth = 1
			}
			return *ins, false, nil
		}
		// The dispatcher consumes the false flag on the next instruction.
		// An opener instead uses that flag to take the compiled offset.
	}
	return Instr{}, true, nil
}
func (p *Program) instruction(off int) *Instr {
	i, j := 0, len(p.Cmds)
	for i < j {
		mid := i + (j-i)/2
		if p.Cmds[mid].Off < off {
			i = mid + 1
		} else {
			j = mid
		}
	}
	if i < len(p.Cmds) && p.Cmds[i].Off == off {
		return &p.Cmds[i]
	}
	return nil
}
func (m *Machine) Snapshot() State {
	f := ""
	if m.current != nil {
		f = m.current.Name
	}
	vars := m.Variables()
	st := State{FileName: f, PC: m.pc, Depth: m.depth, BlockDepth: m.block, Wait: m.pending, Skip: m.skipDepth, Variables: vars, Vars: vars,
		Blocks: append([]int(nil), m.blocks...)}
	for _, r := range m.calls {
		st.Calls = append(st.Calls, r.FileName)
		st.ReturnPCs = append(st.ReturnPCs, r.PC)
		st.ReturnBlocks = append(st.ReturnBlocks, append([]int(nil), r.Blocks...))
	}
	return st
}
func (m *Machine) Restore(st State) error {
	if len(st.Calls) != len(st.ReturnPCs) || len(st.Calls) > 10 || len(st.Blocks) > 10 ||
		len(st.ReturnBlocks) != 0 && len(st.ReturnBlocks) != len(st.Calls) {
		return fmt.Errorf("dxlib script: bad call state")
	}
	// Restoring a state from the same program must not depend on the loader
	// being callable again (the caller may have restored from a native slot).
	p := m.current
	if p == nil || st.FileName != "" && st.FileName != p.Name {
		var err error
		p, err = m.program(st.FileName)
		if err != nil {
			return err
		}
	}
	if !p.validPC(st.PC) {
		return fmt.Errorf("dxlib script: bad saved pc")
	}
	calls := make([]ReturnPoint, len(st.Calls))
	for i, name := range st.Calls {
		par, e := m.program(name)
		if e != nil {
			return e
		}
		pc := st.ReturnPCs[i]
		if !par.validPC(pc) {
			return fmt.Errorf("dxlib script: bad return pc")
		}
		calls[i] = ReturnPoint{FileName: par.Name, PC: pc}
		if len(st.ReturnBlocks) != 0 {
			if len(st.ReturnBlocks[i]) > 10 {
				return fmt.Errorf("dxlib script: bad saved block depth")
			}
			calls[i].Blocks = append([]int(nil), st.ReturnBlocks[i]...)
		}
	}
	vars := st.Variables
	if vars == nil {
		vars = st.Vars
	}
	m.current = p
	m.pc = st.PC
	m.depth = st.Depth
	m.block = st.BlockDepth
	m.pending = st.Wait
	m.skipDepth = st.Skip
	m.vars = make(map[string]Value, len(vars))
	for k, v := range vars {
		m.vars[k] = v
	}
	m.calls = calls
	m.blocks = append([]int(nil), st.Blocks...)
	return nil
}
