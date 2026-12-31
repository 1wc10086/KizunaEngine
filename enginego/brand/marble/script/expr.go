package script

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	bankSystem = 'S'
	bankValue  = 'V'
	bankLocal  = 'F'
	bankGlobal = 'E'
	bankRandom = 'R'
	bankTree   = 'T'
)

// Values and arithmetic retain the original signed 32-bit register width.
// Missing slots are zero, not an undefined sentinel that changes conditions.
type Value struct{ Int int64 }

func IntValue(n int64) Value { return Value{Int: int64(int32(n))} }

func register(name string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(name))
	if len(s) < 2 || len(s) > 5 || !strings.ContainsRune("SVFERT", rune(s[0])) {
		return "", false
	}
	for _, c := range s[1:] {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	n, err := strconv.Atoi(s[1:])
	if err != nil {
		return "", false
	}
	// Training trees index their own 10,000-bit bank, separate from the
	// three-digit F/E flags. Reformatting a four-digit key as F loses routes.
	if s[0] == bankTree && n <= 9999 {
		return fmt.Sprintf("T%04d", n), true
	}
	if n > 999 {
		return "", false
	}
	return fmt.Sprintf("%c%03d", s[0], n), true
}

func (m *Machine) Var(name string) (Value, bool) {
	key, ok := register(name)
	if !ok {
		return Value{}, false
	}
	v, ok := m.vars[key]
	return v, ok
}

func (m *Machine) SetVar(name string, v Value) {
	if key, ok := register(name); ok && key[0] != bankRandom {
		v = IntValue(v.Int)
		if key[0] == bankLocal || key[0] == bankGlobal || key[0] == bankTree {
			v.Int = boolean(v.Int != 0)
		}
		if v.Int == 0 {
			delete(m.vars, key)
		} else {
			m.vars[key] = v
		}
	}
}

func (m *Machine) Flags() map[string]Value { return cloneVars(m.vars) }

func (m *Machine) value(name string) (int64, error) {
	key, ok := register(name)
	if !ok {
		return 0, fmt.Errorf("invalid register %q", name)
	}
	if key[0] == bankRandom {
		n, _ := strconv.Atoi(key[1:])
		if n == 0 {
			return 0, nil
		}
		// Keep random progression inside the machine so rewind and slot loads
		// do not reroll values of random operands that have already executed.
		m.random = m.random*1664525 + 1013904223
		return int64((m.random >> 8) % uint32(n)), nil
	}
	return m.vars[key].Int, nil
}

func (m *Machine) assignment(s string) error {
	lhs, rhs, ok := strings.Cut(s, "=")
	if !ok {
		// NANAKO's SYNTRAIN has a single `!V031+V031+1` record. The
		// interpreter uses the separator after the destination, not an
		// equality comparison, before evaluating the remainder.
		lhs, rhs, ok = strings.Cut(s, "+")
	}
	key, valid := register(lhs)
	if !ok || !valid || key[0] == bankRandom {
		return fmt.Errorf("invalid assignment %q", s)
	}
	v, err := m.eval(rhs)
	if err != nil {
		return err
	}
	m.SetVar(key, IntValue(v))
	return nil
}

// The expression grammar is used both by ! assignments and by branch guards.
// Keeping it independent of text/graphics lets checkpoints serialize values
// and then execute the same tests without contacting the host.
type expression struct {
	m        *Machine
	s        string
	i, depth int
}

func (m *Machine) eval(s string) (int64, error) {
	if len(s) > 2048 {
		return 0, fmt.Errorf("expression too long")
	}
	e := expression{m: m, s: s}
	v, err := e.read(1)
	e.space()
	if err != nil {
		return 0, err
	}
	if e.i != len(e.s) {
		return 0, fmt.Errorf("unexpected expression suffix %q", e.s[e.i:])
	}
	return v, nil
}

func (e *expression) space() {
	for e.i < len(e.s) && (e.s[e.i] == ' ' || e.s[e.i] == '\t') {
		e.i++
	}
}

func (e *expression) read(minLevel int) (int64, error) {
	if e.depth > 32 {
		return 0, fmt.Errorf("expression nesting limit")
	}
	e.depth++
	defer func() { e.depth-- }()
	a, err := e.operand()
	if err != nil {
		return 0, err
	}
	for {
		e.space()
		op, level := e.operator()
		if level < minLevel {
			return a, nil
		}
		e.i += len(op)
		b, err := e.read(level + 1)
		if err != nil {
			return 0, err
		}
		a, err = evaluate(op, a, b)
		if err != nil {
			return 0, err
		}
	}
}

func (e *expression) operand() (int64, error) {
	e.space()
	if e.i == len(e.s) {
		return 0, fmt.Errorf("missing operand")
	}
	c := e.s[e.i]
	switch c {
	case '(':
		e.i++
		v, err := e.read(1)
		if err != nil {
			return 0, err
		}
		e.space()
		if e.i >= len(e.s) || e.s[e.i] != ')' {
			return 0, fmt.Errorf("missing ')'")
		}
		e.i++
		return v, nil
	case '+', '-', '!':
		e.i++
		v, err := e.read(7)
		if c == '-' {
			v = int64(int32(-v))
		} else if c == '!' {
			v = boolean(v == 0)
		}
		return v, err
	}
	j := e.i
	if c == '0' && e.i+1 < len(e.s) && (e.s[e.i+1] == 'x' || e.s[e.i+1] == 'X') {
		e.i += 2
		for e.i < len(e.s) && strings.ContainsRune("0123456789abcdefABCDEF", rune(e.s[e.i])) {
			e.i++
		}
	} else {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			e.i++
		}
		for e.i < len(e.s) && e.s[e.i] >= '0' && e.s[e.i] <= '9' {
			e.i++
		}
	}
	if j == e.i {
		return 0, fmt.Errorf("unexpected operand %q", c)
	}
	s := e.s[j:e.i]
	if c >= '0' && c <= '9' {
		base := 10
		if strings.HasPrefix(strings.ToLower(s), "0x") {
			base = 16
			s = s[2:]
		}
		v, err := strconv.ParseUint(s, base, 32)
		return int64(int32(v)), err
	}
	return e.m.value(s)
}

func (e *expression) operator() (string, int) {
	s := e.s[e.i:]
	for _, o := range [...]struct {
		s string
		n int
	}{
		{"&&", 2}, {"||", 1}, {"!=", 3}, {"<=", 3}, {">=", 3}, {"==", 3}, {"<>", 3},
		{"|", 1}, {"X", 1}, {"x", 1}, {"&", 2}, {"=", 3}, {"!", 3}, {"<", 3}, {">", 3}, {"+", 4}, {"-", 4}, {"*", 5}, {"/", 5}, {"%", 5},
	} {
		if strings.HasPrefix(s, o.s) {
			return o.s, o.n
		}
	}
	return "", 0
}

func boolean(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func evaluate(op string, a, b int64) (int64, error) {
	switch op {
	case "=", "==":
		return boolean(a == b), nil
	case "!=", "<>", "!":
		return boolean(a != b), nil
	case "<":
		return boolean(a < b), nil
	case "<=":
		return boolean(a <= b), nil
	case ">":
		return boolean(a > b), nil
	case ">=":
		return boolean(a >= b), nil
	case "&", "&&":
		return boolean(a != 0 && b != 0), nil
	case "|", "||":
		return boolean(a != 0 || b != 0), nil
	case "X", "x":
		return boolean((a != 0) != (b != 0)), nil
	case "+":
		return int64(int32(a + b)), nil
	case "-":
		return int64(int32(a - b)), nil
	case "*":
		return int64(int32(a * b)), nil
	case "/", "%":
		if b == 0 {
			return 0, fmt.Errorf("division by zero")
		}
		if op == "/" {
			return int64(int32(a / b)), nil
		}
		return a % b, nil
	}
	return 0, fmt.Errorf("unknown operator %q", op)
}
