package script

import (
	"encoding/binary"
	"fmt"
)

// Each variable family has its own element width. In particular, the byte
// bank starts after the signed-word bank and scene flags are monotonic.
func (m *Machine) readVariable(id int) (int32, error) {
	if id < 0 || id >= 0xfe4c {
		return 0, fmt.Errorf("dxlib script: variable %d outside native range", id)
	}
	read := func(key string) int32 { return m.vars[key].N }
	switch {
	case id < 0x2710:
		return int32(int16(read(fmt.Sprintf("E%d", id)))), nil
	case id < 0x9c40:
		return int32(byte(read(fmt.Sprintf("U%d", id-0x2710)))), nil
	case id < 0xc350:
		return read(fmt.Sprintf("C%d", id-0x9c40)), nil
	case id < 0xc738:
		if m.readScene != nil {
			if m.readScene(id - 0xc350) {
				return 1, nil
			}
			return 0, nil
		}
		return read(fmt.Sprintf("D%d", id-0xc350)), nil
	case id < 0xcb20:
		return read(fmt.Sprintf("A%d", id-0xc738)), nil
	case id < 0xcf08:
		return read(fmt.Sprintf("A%d", 1000+id-0xcb20)), nil
	case id < 0xd2f0:
		return read(fmt.Sprintf("B%d", id-0xcf08)), nil
	case id < 0xd6d8:
		off := id - 0xd2f0
		row, col := off/100, off%100
		return int32(int16(read(fmt.Sprintf("M%d", row*100+col)))), nil
	case id < 0xd73c:
		return read(fmt.Sprintf("G%d", id-0xd6d8)), nil
	default:
		// 0x413d4c: ids above 0xd73c have no storage. The getter returns
		// `id-0xd73c`, so the compiler stores small integer literals as fake
		// variable ids. Overlay positions (0x3d) rely on this: the operands
		// 0xda4c/0xd7e5 mean the constants 784/169, not variables.
		return int32(id - 0xd73c), nil
	}
}

func (m *Machine) setVariable(id int, value int32) error {
	if id < 0 || id >= 0xfe4c {
		return fmt.Errorf("dxlib script: variable %d outside native range", id)
	}
	switch {
	case id < 0x2710:
		m.vars[fmt.Sprintf("E%d", id)] = Value{N: int32(int16(value))}
	case id < 0x9c40:
		// This family is loadable from number saves and read-only in scripts.
		return nil
	case id < 0xc350:
		m.vars[fmt.Sprintf("C%d", id-0x9c40)] = Value{N: int32Bool(value != 0)}
	case id < 0xc738:
		if value != 0 {
			if m.unlockScene != nil {
				m.unlockScene(id - 0xc350)
			} else {
				m.vars[fmt.Sprintf("D%d", id-0xc350)] = Value{N: 1}
			}
		}
	case id < 0xcb20:
		m.vars[fmt.Sprintf("A%d", id-0xc738)] = Value{N: value}
	case id < 0xcf08:
		m.vars[fmt.Sprintf("A%d", 1000+id-0xcb20)] = Value{N: value}
	case id < 0xd2f0:
		m.vars[fmt.Sprintf("B%d", id-0xcf08)] = Value{N: value}
	case id < 0xd6d8:
		off := id - 0xd2f0
		row, col := off/100, off%100
		m.vars[fmt.Sprintf("M%d", row*100+col)] = Value{N: int32(int16(value))}
	case id < 0xd73c:
		m.vars[fmt.Sprintf("G%d", id-0xd6d8)] = Value{N: value}
	default:
		// 0x41418b rejects stores above 0xd73c. Keep playback alive on a
		// malformed script, but do not invent a variable that reads back.
		return nil
	}
	return nil
}

func int32Bool(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// Expression token values, from the 2011 evaluator (exe.dat 0x4142fc) and its
// jump tables. 0xee..0xf4 are arithmetic, 0xf5..0xfa comparisons, 0xfb/0xfc
// are the AND/OR connectors, 0xfd/0xfe group, and 0xff ends the expression.
//
// Comparisons map as: 0xf5 "=", 0xf6 "<>", 0xf7 ">", 0xf8 ">=", 0xf9 "<",
// 0xfa "<=". 0xf5 is also the store operator for opcode 0x06.
const (
	tokAdd    = 0xee
	tokSub    = 0xef
	tokMul    = 0xf0
	tokDiv    = 0xf1
	tokBitAnd = 0xf2
	tokBitOr  = 0xf3
	tokMod    = 0xf4
	tokStore  = 0xf5 // "=" store operator in opcode 0x06
	tokEq     = 0xf5 // "==" (comparator ID 1)
	tokNe     = 0xf6 // "<>" (comparator ID 2)
	tokGT     = 0xf7 // ">"
	tokGE     = 0xf8 // ">="
	tokLT     = 0xf9 // "<"
	tokLE     = 0xfa // "<="
	tokLAnd   = 0xfb
	tokLOr    = 0xfc
	tokOpen   = 0xfd
	tokClose  = 0xfe
	tokEnd    = 0xff
)

// Evaluate returns the truth of a condition expression. Malformed tokens are
// errors rather than a silent false branch.
func (m *Machine) Eval(expr []byte) (bool, error) {
	v, err := m.evaluate(expr)
	if err != nil {
		return false, err
	}
	return v != 0, nil
}

// The native evaluator (0x4142fc) folds tokens into a value accumulator as
// they arrive. The shipped scripts only mix operator classes in ways where a
// precedence parse and the native order agree, so this parser keeps the
// conventional precedence below; the tests pin the one real mixed expression
// (SORETUMA SCAL line 25) to keep that agreement honest.
func (m *Machine) evaluate(expr []byte) (int32, error) {
	v, next, err := m.parseComparison(expr, 0)
	if err != nil {
		return 0, err
	}
	for next < len(expr) && expr[next] == 0 {
		next++
	}
	if next < len(expr) && expr[next] != tokEnd {
		return 0, fmt.Errorf("dxlib script: unexpected expression tail %#02x", expr[next])
	}
	return v, nil
}

// parseComparison handles "&&" and "||" as right operands of a flat chain.
// Real scripts never mix the two connectors, but the native fold treats them
// identically to arithmetic operators, so one loop keeps the semantics.
func (m *Machine) parseComparison(expr []byte, pos int) (int32, int, error) {
	left, pos, err := m.parseAnd(expr, pos)
	if err != nil {
		return 0, pos, err
	}
	for pos < len(expr) && expr[pos] == tokLOr {
		right, next, err := m.parseAnd(expr, pos+1)
		if err != nil {
			return 0, pos, err
		}
		if left == 0 && right != 0 {
			left = 1
		}
		pos = next
	}
	return left, pos, nil
}

// parseAnd handles the 0xfb AND connector.
func (m *Machine) parseAnd(expr []byte, pos int) (int32, int, error) {
	left, pos, err := m.parseClause(expr, pos)
	if err != nil {
		return 0, pos, err
	}
	for pos < len(expr) && expr[pos] == tokLAnd {
		right, next, err := m.parseClause(expr, pos+1)
		if err != nil {
			return 0, pos, err
		}
		if left == 0 || right == 0 {
			left = 0
		}
		pos = next
	}
	return left, pos, nil
}

// parseClause parses one arithmetic term and its optional comparison. The
// native accumulator starts at 0, so a value that begins with a comparator
// (PURE_GODDESS EVKSH_07 `A99 = == 1`) means 0 <op> term, which is what this
// does when the leading operand is absent.
func (m *Machine) parseClause(expr []byte, pos int) (int32, int, error) {
	if pos < len(expr) && expr[pos] >= tokEq && expr[pos] <= tokLE {
		return m.compare(0, expr, pos)
	}
	left, pos, err := m.parseArith(expr, pos)
	if err != nil {
		return 0, pos, err
	}
	if pos >= len(expr) || expr[pos] < tokEq || expr[pos] > tokLE {
		return left, pos, nil
	}
	return m.compare(left, expr, pos)
}

// compare applies one comparison token at pos to left and reads the right term.
func (m *Machine) compare(left int32, expr []byte, pos int) (int32, int, error) {
	op := expr[pos]
	right, next, err := m.parseArith(expr, pos+1)
	if err != nil {
		return 0, pos, err
	}
	result := int32(0)
	switch op {
	case tokEq:
		if left == right {
			result = 1
		}
	case tokNe:
		if left != right {
			result = 1
		}
	case tokGT:
		if left > right {
			result = 1
		}
	case tokGE:
		if left >= right {
			result = 1
		}
	case tokLT:
		if left < right {
			result = 1
		}
	case tokLE:
		if left <= right {
			result = 1
		}
	}
	return result, next, nil
}

// parseArith applies the native arithmetic levels: +,- bind looser than
// *,/,%,&,| (evaluator tables 0x414677/0x414700). Native arithmetic is signed
// 32-bit.
func (m *Machine) parseArith(expr []byte, pos int) (int32, int, error) {
	left, pos, err := m.parseOperand(expr, pos)
	if err != nil {
		return 0, pos, err
	}
	for pos < len(expr) {
		op := expr[pos]
		if op < tokAdd || op > tokMod {
			break
		}
		right, next, err := m.parseOperand(expr, pos+1)
		if err != nil {
			return 0, pos, err
		}
		switch op {
		case tokAdd:
			left += right
		case tokSub:
			left -= right
		case tokMul:
			left *= right
		case tokDiv:
			if right == 0 {
				return 0, pos, fmt.Errorf("dxlib script: divide by zero")
			}
			left /= right
		case tokBitAnd:
			left &= right
		case tokBitOr:
			left |= right
		case tokMod:
			if right == 0 {
				return 0, pos, fmt.Errorf("dxlib script: divide by zero")
			}
			left %= right
		}
		pos = next
	}
	return left, pos, nil
}

// parseOperand reads one variable, literal, or parenthesized expression.
func (m *Machine) parseOperand(expr []byte, pos int) (int32, int, error) {
	if pos >= len(expr) {
		return 0, pos, fmt.Errorf("dxlib script: operand missing")
	}
	t := expr[pos]
	// A leading minus negates the next operand. SORETUMA SCAL line 15 encodes
	// `M3 = -1` as ef eb01, so the evaluator must accept a unary operator.
	if t == tokSub {
		v, next, err := m.parseOperand(expr, pos+1)
		if err != nil {
			return 0, pos, err
		}
		return -v, next, nil
	}
	if t < 0xeb {
		return m.readVariableToken(expr, pos)
	}
	switch t {
	case 0xeb:
		if pos+1 >= len(expr) {
			return 0, pos, fmt.Errorf("dxlib script: short imm8")
		}
		// The native loader zero-extends an imm8 rather than sign-extending.
		return int32(expr[pos+1]), pos + 2, nil
	case 0xec:
		if pos+2 >= len(expr) {
			return 0, pos, fmt.Errorf("dxlib script: short imm16")
		}
		return int32(int16(binary.LittleEndian.Uint16(expr[pos+1:]))), pos + 3, nil
	case 0xed:
		if pos+4 >= len(expr) {
			return 0, pos, fmt.Errorf("dxlib script: short imm32")
		}
		return int32(binary.LittleEndian.Uint32(expr[pos+1:])), pos + 5, nil
	case tokOpen:
		v, next, err := m.parseComparison(expr, pos+1)
		if err != nil {
			return 0, pos, err
		}
		if next >= len(expr) || expr[next] != tokClose {
			return 0, pos, fmt.Errorf("dxlib script: unmatched parentheses")
		}
		return v, next + 1, nil
	}
	return 0, pos, fmt.Errorf("dxlib script: expected operand, got %#02x", t)
}

// readVariableToken decodes a two-byte variable id and an optional bracket
// index. 0x41439f/0x41462b fold the index value into the id (`dest += val`),
// so `E0[M0]` reads E<M0>; it is not a byte concatenation of family and index.
func (m *Machine) readVariableToken(expr []byte, pos int) (int32, int, error) {
	base, next, err := variableID(expr, pos, m)
	if err != nil {
		return 0, pos, err
	}
	v, err := m.readVariable(base)
	return v, next, err
}

// variableID parses the id (and index) of a variable token without reading it,
// which is what an assignment destination needs.
func variableID(expr []byte, pos int, m *Machine) (int, int, error) {
	if pos >= len(expr) || expr[pos] >= 0xeb || pos+1 >= len(expr) {
		return 0, pos, fmt.Errorf("dxlib script: expected variable")
	}
	id, next := int(expr[pos])<<8|int(expr[pos+1]), pos+2
	if next < len(expr) && expr[next] == tokOpen {
		index, end, err := m.parseOperand(expr, next)
		if err != nil {
			return 0, pos, err
		}
		id, next = id+int(index), end
	}
	return id, next, nil
}

// executeAssign implements opcode 0x06: a destination variable id, the store
// operator, then the value expression.
func (m *Machine) executeAssign(args []byte) error {
	if len(args) < 3 {
		return fmt.Errorf("dxlib script: short assignment")
	}
	id, at, err := variableID(args, 0, m)
	if err != nil {
		return err
	}
	if at >= len(args) || args[at] != tokStore {
		return fmt.Errorf("dxlib script: missing assignment operator")
	}
	v, err := m.evaluate(args[at+1:])
	if err != nil {
		return err
	}
	return m.setVariable(id, v)
}

// stringOperand reads the u16 pool index carried by call/jump ops. The native
// loader numbers operands first and label names after them, and 0x1c carries a
// label index, so resolution must use the full pool, not just Text.
func (m *Machine) stringOperand(args []byte) (string, error) {
	if m.current == nil || len(args) < 2 {
		return "", fmt.Errorf("dxlib script: missing string operand")
	}
	idx := int(binary.LittleEndian.Uint16(args))
	pool := m.current.Pool
	if len(pool) == 0 {
		pool = m.current.Text
	}
	if idx < 0 || idx >= len(pool) {
		return "", fmt.Errorf("dxlib script: string index %d out of range", idx)
	}
	return pool[idx], nil
}

// Execute runs interpreter-owned instructions and returns handled=false for
// presentation opcodes the session command switch implements.
func (m *Machine) Execute(ins Instr) (bool, error) {
	if ins.Op == 0xff {
		return true, nil
	}
	switch ins.Op {
	case 0x06:
		return true, m.executeAssign(ins.Args)
	case 0x1d, 0x29:
		v, err := m.evaluate(ins.Args)
		if err != nil {
			return true, err
		}
		if v == 0 {
			m.skipDepth = 1
		} else {
			m.skipDepth = 0
		}
		return true, nil
	case 0x08:
		if len(ins.Args) != 3 {
			return true, fmt.Errorf("dxlib script: short block target")
		}
		off := int(binary.LittleEndian.Uint16(ins.Args[1:]))
		if m.skipDepth == 1 {
			m.skipDepth = 0
			return true, m.JumpOffset(off)
		}
		return true, m.pushBlock(-1)
	case 0x09:
		if len(ins.Args) != 3 {
			return true, fmt.Errorf("dxlib script: short block terminator")
		}
		m.popBlock()
		if ins.Args[0] == 2 {
			return true, m.JumpOffset(int(binary.LittleEndian.Uint16(ins.Args[1:])))
		}
		return true, nil
	case 0x0a:
		for i := len(m.blocks) - 1; i >= 0; i-- {
			if end := m.blocks[i]; end >= 0 {
				m.blocks = m.blocks[:i+1]
				m.block = int32(len(m.blocks))
				return true, m.JumpOffset(end)
			}
		}
		return true, fmt.Errorf("dxlib script: case outside a selection block")
	case 0x1a, 0x1b:
		name, err := m.stringOperand(ins.Args)
		if err != nil {
			return true, err
		}
		if ins.Op == 0x1a {
			return true, m.transferOrSkip(name)
		}
		return true, m.callOrSkip(name)
	case 0x1f:
		return true, m.Return()
	case 0x1c:
		name, err := m.stringOperand(ins.Args)
		if err != nil {
			return true, err
		}
		return true, m.jumpLabelOrSkip(name)
	case 0x07:
		if len(ins.Args) == 0 {
			return true, fmt.Errorf("dxlib script: short expression mode")
		}
		m.evalMode = ins.Args[0]
		return true, nil
	case 0x28:
		// Native 0x405120 zeroes all four numeric banks. Scripts use it at the
		// start of a new game to reset flags before branching on them.
		m.vars = make(map[string]Value)
		m.block = 0
		m.pending = 0
		return true, nil
	default:
		return false, nil
	}
}

func (m *Machine) Assign(id uint16, v int32) { _ = m.setVariable(int(id), v) }
func (m *Machine) SetNameMode(value bool) {
	if value {
		m.textSlots["__NAME_MODE"] = 1
	} else {
		m.textSlots["__NAME_MODE"] = 0
	}
}
func (m *Machine) NameMode() bool      { return m.textSlots["__NAME_MODE"] != 0 }
func (m *Machine) MarkRead(offset int) { m.lineBase = offset }
