package script

import (
	"fmt"
	"strconv"
	"strings"
)

// Call also serves callbacks from native UI commands. They share the same
// return-address stack and variable banks as *call; Start would lose both.
func (m *Machine) Call(target string) error {
	if m.p == nil || m.pending >= 0 {
		return fmt.Errorf("marble: cannot call %q without an active resume cursor", target)
	}
	if len(m.stack) >= maxCalls {
		return fmt.Errorf("marble: call stack limit")
	}
	p, pc, err := m.entry(target)
	if err != nil {
		return err
	}
	m.stack = append(m.stack, m.cursor())
	m.p, m.pc, m.mark = p, pc, 0
	return nil
}

// NativeCursor validates an offset from a native save and reconstructs the
// last mark for read/skip. Only a complete record boundary can be resumed.
func (m *Machine) NativeCursor(file string, offset int) (Cursor, error) {
	p, index, err := m.resolveCursor(Cursor{File: file, Offset: offset})
	if err != nil {
		return Cursor{}, err
	}
	return p.nativeCursor(index), nil
}

// NativeCursorFrom projects an original byte offset into a replacement only
// when the scenario has the same record layout and control flow. Mark numbers
// alone aren't enough: one mark can cover several calls, choices and pages.
func (m *Machine) NativeCursorFrom(file string, offset int, original []byte) (Cursor, error) {
	p, err := m.setFile(file)
	if err != nil {
		return Cursor{}, err
	}
	base, err := parse(p.name, original)
	if err != nil {
		return Cursor{}, err
	}
	index, ok := base.byOffset[offset]
	if !ok {
		return Cursor{}, fmt.Errorf("marble: invalid original cursor %s:%d", file, offset)
	}
	if len(p.code) != len(base.code) {
		return Cursor{}, fmt.Errorf("marble: %s replacement changed the number of scenario records", file)
	}
	for i, old := range base.code {
		if !sameResumeRecord(old, p.code[i]) {
			return Cursor{}, fmt.Errorf("marble: %s replacement changed scenario flow at record %d", file, i+1)
		}
	}
	return p.nativeCursor(index), nil
}

func sameResumeRecord(a, b Instruction) bool {
	if a.Name != b.Name {
		return false
	}
	switch a.Name {
	case "text", "speaker", "*title", "@title":
		return true
	case "*string", "@string":
		x, _, ok := strings.Cut(a.Args, ",")
		y, _, valid := strings.Cut(b.Args, ",")
		return ok && valid && strings.TrimSpace(x) == strings.TrimSpace(y)
	case "{":
		// An embedded label is an actual address, while choice captions may
		// be translated. A caption may not become an unconditional fallback.
		x, ax, e := conditionPrefix(a.Args)
		y, bx, f := conditionPrefix(b.Args)
		if e != nil || f != nil || x != y || (ax == "") != (bx == "") {
			return false
		}
		if strings.HasPrefix(ax, ":") || strings.HasPrefix(bx, ":") {
			return ax == bx
		}
		return true
	default:
		return a.Args == b.Args
	}
}

func (p *program) nativeCursor(index int) Cursor {
	offset, mark := p.size, 0
	if index < len(p.code) {
		offset = p.code[index].Offset
	}
	for i := index - 1; i >= 0; i-- {
		in := p.code[i]
		if in.Name == "*mark" || in.Name == "@mark" {
			mark, _ = strconv.Atoi(in.Args)
			break
		}
	}
	return Cursor{File: p.name, Offset: offset, Mark: max(0, mark)}
}

// ResetLocals mirrors the bank reset before new gameplay or REC: configuration
// registers and unlocked events survive, route selections and values do not.
func (m *Machine) ResetLocals() {
	for key := range m.vars {
		if key[0] == bankLocal || key[0] == bankValue || key[0] == bankTree {
			delete(m.vars, key)
		}
	}
}
