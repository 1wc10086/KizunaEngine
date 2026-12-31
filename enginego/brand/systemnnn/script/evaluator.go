package script

// operand is one RPN stack cell. Token is kept until the cell is consumed so
// assignment can distinguish a writable variable from a computed value.
type operand struct {
	token    Word
	value    Value
	computed bool
}

// Evaluator executes SPT RPN expressions. The operand stack is reused across
// expressions and Exec calls; the VM owns one Evaluator.
type Evaluator struct {
	program *program
	host    CallBack
	stack   []operand
}

func boolValue(b bool) Value {
	if b {
		return 1
	}
	return 0
}

// arithmetic performs the reference's 32-bit wrapping operations. Division
// and modulo by zero produce 0 instead of trapping.
func arithmetic(op Word, a Value, b Value, pc WordIndex) (Value, Status) {
	left := Word(a)
	right := Word(b)
	switch op {
	case '+':
		return ValueFromWord(left + right), OKStatus()
	case '-':
		return ValueFromWord(left - right), OKStatus()
	case '*':
		return ValueFromWord(left * right), OKStatus()
	case '/':
		if b != 0 {
			return ValueFromWord(Word(int64(a) / int64(b))), OKStatus()
		}
		return 0, OKStatus()
	case '%':
		if b != 0 {
			return Value(int64(a) % int64(b)), OKStatus()
		}
		return 0, OKStatus()
	case '&':
		return ValueFromWord(left & right), OKStatus()
	case '|':
		return ValueFromWord(left | right), OKStatus()
	case '^':
		return ValueFromWord(left ^ right), OKStatus()
	default:
		return 0, failure(ErrorInvalidFormat, pc, "Unknown arithmetic operator")
	}
}

// operand resolves one stack cell. single is true for a bare expression word
// (not an RPN sequence): the reference then always reads the calculated
// variable space, even for ids >= 100.
func (e *Evaluator) operand(v operand, pc WordIndex, single bool) (Value, Status) {
	if v.computed {
		return v.value, OKStatus()
	}
	tag := v.token & 0xffff0000
	id := v.token & 0xffff
	if tag == tokenVar {
		// Bit 15 marks an immediate variable-number literal.
		if !single && id&0x8000 != 0 {
			return Value(id & 0x7fff), OKStatus()
		}
		if single || id < 100 {
			return e.host.GetCalcuVarData(id), OKStatus()
		}
		return e.host.GetVarData(id), OKStatus()
	}
	if tag == tokenNumber {
		return ShortValue(v.token), OKStatus()
	}
	if tag == tokenNumber32 {
		if uint64(id) >= uint64(len(e.program.constants)) {
			return 0, failure(ErrorInvalidFormat, pc, "INT32 index outside table")
		}
		return e.program.constants[id], OKStatus()
	}
	if tag>>28 == 12 || tag>>28 == 13 {
		return ValueFromWord(v.token), OKStatus()
	}
	return 0, failure(ErrorInvalidFormat, pc, "Invalid expression operand")
}

func (e *Evaluator) assign(destination operand, value Value, pc WordIndex) Status {
	if destination.computed || destination.token&0xffff0000 != tokenVar {
		return failure(ErrorInvalidFormat, pc, "Assignment requires a variable")
	}
	id := destination.token & 0xffff
	if id < 100 {
		setCalcuVarData(e.host, id, value)
	} else if id < 32768 {
		e.host.SetVarData(id, value)
	} else {
		return failure(ErrorInvalidFormat, pc, "Assignment to a variable-number literal")
	}
	return OKStatus()
}

// Read evaluates one expression starting at cursor and leaves cursor after it.
// end bounds the enclosing record.
func (e *Evaluator) Read(cursor *WordIndex, end WordIndex) (Value, Status) {
	words := e.program.words
	if *cursor >= end {
		return 0, failure(ErrorInvalidFormat, *cursor, "Missing expression")
	}
	first := words[*cursor]
	*cursor++
	if first != tokenExpression {
		return e.operand(operand{token: first}, *cursor-1, true)
	}
	if *cursor >= end {
		return 0, failure(ErrorInvalidFormat, *cursor, "Missing RPN length")
	}
	count := words[*cursor]
	*cursor++
	if count == 0 || count > end-*cursor {
		return 0, failure(ErrorInvalidFormat, *cursor-1, "Invalid RPN extent")
	}
	limit := *cursor + count
	e.stack = e.stack[:0]
	for *cursor < limit {
		pc := *cursor
		*cursor++
		token := words[pc]
		kind := token & 0xffff0000
		op := token & 0xffff
		if token>>28 != 10 {
			e.stack = append(e.stack, operand{token: token})
			continue
		}
		if kind == 0xa0000000 && op == '!' {
			if len(e.stack) == 0 {
				return 0, failure(ErrorInvalidFormat, pc, "Missing unary operand")
			}
			v := &e.stack[len(e.stack)-1]
			value, status := e.operand(*v, pc, false)
			if !status.OK() {
				return 0, status
			}
			result := boolValue(value == 0)
			if !v.computed && v.token&0xffff0000 == tokenVar {
				if status := e.assign(*v, result, pc); !status.OK() {
					return 0, status
				}
			} else {
				*v = operand{value: result, computed: true}
			}
			continue
		}
		if len(e.stack) < 2 {
			return 0, failure(ErrorInvalidFormat, pc, "Missing binary operand")
		}
		right := e.stack[len(e.stack)-1]
		e.stack = e.stack[:len(e.stack)-1]
		left := &e.stack[len(e.stack)-1]
		if kind == 0xa0000000 && op == '=' {
			value, status := e.operand(right, pc, false)
			if !status.OK() {
				return 0, status
			}
			if status := e.assign(*left, value, pc); !status.OK() {
				return 0, status
			}
			continue
		}
		a, status := e.operand(*left, pc, false)
		if !status.OK() {
			return 0, status
		}
		b, status := e.operand(right, pc, false)
		if !status.OK() {
			return 0, status
		}
		var value Value
		switch kind {
		case 0xa0000000:
			value, status = arithmetic(op, a, b, pc)
			if !status.OK() {
				return 0, status
			}
		case 0xa2000000:
			if op == '=' {
				value = boolValue(a == b)
			} else {
				var assigned Value
				if op == '!' {
					assigned = boolValue(b == 0)
				} else {
					assigned, status = arithmetic(op, a, b, pc)
					if !status.OK() {
						return 0, status
					}
				}
				if status := e.assign(*left, assigned, pc); !status.OK() {
					return 0, status
				}
				continue
			}
		case 0xa3000000:
			switch op {
			case '=':
				value = boolValue(a == b)
			case '&':
				value = boolValue(a != 0 && b != 0)
			case '|':
				value = boolValue(a != 0 || b != 0)
			case '^':
				value = boolValue((a != 0) != (b != 0))
			default:
				return 0, failure(ErrorInvalidFormat, pc, "Unknown logical operator")
			}
		case 0xa4000000:
			switch op {
			case '<':
				value = boolValue(a < b)
			case '>':
				value = boolValue(a > b)
			default:
				return 0, failure(ErrorInvalidFormat, pc, "Unknown comparison")
			}
		case 0xa5000000:
			switch op {
			case '<':
				value = boolValue(a <= b)
			case '>':
				value = boolValue(a >= b)
			case '=':
				value = boolValue(a == b)
			case '!':
				value = boolValue(a != b)
			default:
				return 0, failure(ErrorInvalidFormat, pc, "Unknown comparison")
			}
		default:
			return 0, failure(ErrorInvalidFormat, pc, "Unknown RPN operator class")
		}
		*left = operand{value: value, computed: true}
	}
	if len(e.stack) != 1 {
		return 0, failure(ErrorInvalidFormat, *cursor, "RPN did not produce one result")
	}
	return e.operand(e.stack[0], *cursor-1, false)
}
