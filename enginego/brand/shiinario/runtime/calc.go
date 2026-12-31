package runtime

import (
	"fmt"
	"math"
	"strings"

	"kizuna/enginego/brand/shiinario/vm"
)

// The script expression calculator. OpenShiina's ScnVm.Calc is ~20 KB of C++
// and supports assignments, letter-register dim(), peek and every CRT math
// function. This port keeps the same grammar and the parts that scripts use to
// boot and calculate ordinary values:
//
//   - comma-separated expressions, the last value wins;
//   - '+' and '-' bind loosest, every other binary operator is left-to-right
//     (deliberately unlike normal precedence, because the engine's Calc.cpp
//     works that way);
//   - decimal/hex/fraction numbers, _Xnnn memory variables with f/i/o suffix,
//     {name} named variables, letter registers A-Z/a-z with [index];
//   - parentheses, unary ! ~ + -, ?:, || &&;
//   - sin/asin/cos/acos/tan/atan/atan2/sqrt/int/rnd/rand/pow/fabs/abs/log/
//     ceil/floor/shl/shr/sar/RGB/min/max/peekb/peekw/peek/dim.
//
// Assignments (=, +=, -=, *=, /=, %=, &=, |=, ^=) store into the variable
// read last, exactly as ScnVm.Calc.cpp's Calculator::Assign does: the target
// is captured before the right-hand side runs, so chained assignments and an
// assignment inside an index or argument nest the way the executable's do.
// An assignment with nothing read (a number, say) is an error, as there.
func (m *Machine) calculate(task *vm.Task, text []byte, integer bool) (int32, error) {
	value, err := m.calculateDouble(task, text)
	if err != nil {
		return 0, err
	}
	return toEngineInt(value), nil
}

func (m *Machine) calculateDouble(task *vm.Task, text []byte) (float64, error) {
	if task == nil {
		return 0, fmt.Errorf("runtime: expression without a task")
	}
	parser := &expressionParser{m: m, task: task, text: text}
	value, err := parser.run()
	if err != nil {
		return 0, err
	}
	// Native Calculator::Run stops at the first non-comma after a sum and
	// ignores whatever trails it; expressions with trailing bytes evaluate
	// to the last sum instead of erroring.
	return value, nil
}

// toEngineInt is the engine's __ftol: NaN/Inf become 0, otherwise truncate
// toward zero, saturate to int64 and wrap to 32 bits like a C cast.
func toEngineInt(value float64) int32 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	truncated := math.Trunc(value)
	if truncated >= float64(math.MaxInt64) {
		// int32(int64(math.MaxInt64)) is -1 in C's truncating cast.
		return -1
	}
	if truncated <= float64(math.MinInt64) {
		// int32(int64(math.MinInt64)) is 0 in C's truncating cast.
		return 0
	}
	return int32(int64(truncated))
}

// toFloatBits and fromFloatBits implement the engine's bit-cast float form.
func toFloatBits(value float64) int32 {
	return int32(math.Float32bits(float32(value)))
}

func fromFloatBits(bits int32) float64 {
	return float64(math.Float32frombits(uint32(bits)))
}

// calcTarget is Calculator::Target: the variable Variable() read last, kept
// as the store destination of a following assignment operator. suffix is the
// _Xnnn/{name} suffix ('f', 'i', or 0 for plain/'o') and decides how a memory
// store normalises its result, as Assign does.
type calcTarget struct {
	kind    calcTargetKind
	address uint32
	suffix  byte
	letter  byte
	index   int
}

type calcTargetKind uint8

const (
	calcTargetNone calcTargetKind = iota
	calcTargetMemory
	calcTargetRegister
)

type expressionParser struct {
	m      *Machine
	task   *vm.Task
	text   []byte
	at     int
	target calcTarget
}

func (p *expressionParser) skip() {
	for p.at < len(p.text) && (p.text[p.at] == ' ' || p.text[p.at] == '\t') {
		p.at++
	}
}

func (p *expressionParser) peek() byte {
	if p.at >= len(p.text) {
		return 0
	}
	return p.text[p.at]
}

func (p *expressionParser) peekAt(offset int) byte {
	if p.at+offset >= len(p.text) {
		return 0
	}
	return p.text[p.at+offset]
}

func (p *expressionParser) expect(value byte) error {
	p.skip()
	if p.peek() != value {
		return fmt.Errorf("runtime: %q expected at %d in %q", value, p.at, string(p.text))
	}
	p.at++
	return nil
}

func (p *expressionParser) bad(message string) error {
	return fmt.Errorf("runtime: expression: %s at %d in %q", message, p.at, string(p.text))
}

// run evaluates comma-separated expressions and returns the last one.
func (p *expressionParser) run() (float64, error) {
	for {
		value, err := p.sum()
		if err != nil {
			return 0, err
		}
		p.skip()
		if p.peek() != ',' {
			return value, nil
		}
		p.at++
	}
}

// sum joins terms with + and -. "+="/"-=" store the combined value into the
// variable read last (captured before the right-hand term runs, as Calc.cpp).
func (p *expressionParser) sum() (float64, error) {
	value, err := p.term()
	if err != nil {
		return 0, err
	}
	for {
		p.skip()
		op := p.peek()
		if op != '+' && op != '-' {
			return value, nil
		}
		p.at++
		if p.peek() == '=' {
			p.at++
			target := p.target
			right, err := p.term()
			if err != nil {
				return 0, err
			}
			if op == '+' {
				value += right
			} else {
				value -= right
			}
			value, err = p.assign(target, value)
			if err != nil {
				return 0, err
			}
			continue
		}
		right, err := p.term()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			value += right
		} else {
			value -= right
		}
	}
}

// term joins primaries left-to-right with the engine's remaining operators.
func (p *expressionParser) term() (float64, error) {
	value, err := p.primary()
	if err != nil {
		return 0, err
	}
	for {
		p.skip()
		op, next := p.peek(), p.peekAt(1)
		switch {
		case op == '!' && next == '=':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			if value != right {
				value = 1
			} else {
				value = 0
			}
		case op == '=' && next == '=':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			if value == right {
				value = 1
			} else {
				value = 0
			}
		case op == '=':
			p.at++
			target := p.target
			right, err := p.sum()
			if err != nil {
				return 0, err
			}
			value, err = p.assign(target, right)
			if err != nil {
				return 0, err
			}
		case op == '<' && next == '<':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = float64(int32(uint32(toEngineInt(value)) << (toEngineInt(right) & 31)))
		case op == '<' && next == '=':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = boolFloat(value <= right)
		case op == '<':
			p.at++
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = boolFloat(value < right)
		case op == '>' && next == '>':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = float64(toEngineInt(value) >> (toEngineInt(right) & 31))
		case op == '>' && next == '=':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = boolFloat(value >= right)
		case op == '>':
			p.at++
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = boolFloat(value > right)
		case op == '&' && next == '&':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = boolFloat(value != 0 && right != 0)
		case op == '|' && next == '|':
			p.at += 2
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			value = boolFloat(value != 0 || right != 0)
		case op == '*' || op == '/' || op == '%' || op == '&' || op == '|' || op == '^':
			p.at++
			assignOp := p.peek() == '='
			if assignOp {
				p.at++
			}
			target := p.target
			right, err := p.primary()
			if err != nil {
				return 0, err
			}
			var result float64
			switch op {
			case '*':
				result = value * right
			case '/':
				if right == 0 {
					result = 0
				} else {
					result = value / right
				}
			case '%':
				divisor := toEngineInt(right)
				if divisor == 0 {
					result = 0
				} else if toEngineInt(value) == math.MinInt32 && divisor == -1 {
					return 0, p.bad("arithmetic overflow")
				} else {
					result = float64(toEngineInt(value) % divisor)
				}
			case '&':
				result = float64(toEngineInt(value) & toEngineInt(right))
			case '|':
				result = float64(toEngineInt(value) | toEngineInt(right))
			case '^':
				result = float64(toEngineInt(value) ^ toEngineInt(right))
			}
			if assignOp {
				value, err = p.assign(target, result)
				if err != nil {
					return 0, err
				}
			} else {
				value = result
			}
		case op == '?':
			p.at++
			yes, err := p.primary()
			if err != nil {
				return 0, err
			}
			if err := p.expect(':'); err != nil {
				return 0, err
			}
			no, err := p.primary()
			if err != nil {
				return 0, err
			}
			if value != 0 {
				value = yes
			} else {
				value = no
			}
		default:
			return value, nil
		}
	}
}

// assign is Calculator::Assign: a memory target stores the float bits ('f'),
// the signed int ('i') or the unsigned int (plain/'o') and yields that stored
// form back; a register target stores the double itself, silently dropping
// an out-of-range index; no target is an error.
func (p *expressionParser) assign(target calcTarget, value float64) (float64, error) {
	switch target.kind {
	case calcTargetMemory:
		if target.suffix == 'f' {
			if err := p.m.WriteU32(target.address, uint32(toFloatBits(value))); err != nil {
				return 0, err
			}
			return value, nil
		}
		n := toEngineInt(value)
		if err := p.m.WriteU32(target.address, uint32(n)); err != nil {
			return 0, err
		}
		if target.suffix == 'i' {
			return float64(n), nil
		}
		return float64(uint32(n)), nil
	case calcTargetRegister:
		array := p.m.calcRegister(target.letter)
		if target.index >= 0 && target.index < len(array) {
			array[target.index] = value
		}
		return value, nil
	default:
		return 0, p.bad("nothing to assign to")
	}
}

func (p *expressionParser) primary() (float64, error) {
	p.skip()
	if p.peek() == '~' {
		p.at++
		value, err := p.primary()
		if err != nil {
			return 0, err
		}
		return float64(^toEngineInt(value)), nil
	}
	if p.peek() == '(' {
		p.at++
		value, err := p.sum()
		if err != nil {
			return 0, err
		}
		if err := p.expect(')'); err != nil {
			return 0, err
		}
		return p.suffixed(value), nil
	}
	if value, ok, err := p.function(); ok || err != nil {
		return value, err
	}
	return p.variable()
}

func (p *expressionParser) suffixed(value float64) float64 {
	if p.peek() == 'i' {
		p.at++
		return float64(toEngineInt(value))
	}
	if p.peek() == 'f' {
		p.at++
	}
	return value
}

func boolFloat(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

// function recognises the engine's calculator functions. The list is matched
// longest-name-first so "atan2(" wins over "atan(".
func (p *expressionParser) function() (float64, bool, error) {
	p.skip()
	names := []string{
		"atan2(", "asin(", "acos(", "sqrt(", "rand(", "fabs(", "ceil(", "floor(", "peekb(", "peekw(", "peek(",
		"atan(", "sin(", "cos(", "tan(", "int(", "rnd(", "pow(", "abs(", "log(", "shl(", "shr(", "sar(",
		"RGB(", "min(", "max(", "dim(", "-(", "!(", "~(",
	}
	var name string
	for _, candidate := range names {
		if p.at+len(candidate) <= len(p.text) && string(p.text[p.at:p.at+len(candidate)]) == candidate {
			name = candidate[:len(candidate)-1]
			break
		}
	}
	if name == "" {
		return 0, false, nil
	}
	p.at += len(name) + 1
	arg := func() (float64, error) { return p.sum() }
	comma := func() error { return p.expect(',') }
	var result float64
	switch name {
	case "sin":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Sin(v)
	case "asin":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Asin(v)
	case "cos":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Cos(v)
	case "acos":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Acos(v)
	case "tan":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Tan(v)
	case "atan":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Atan(v)
	case "atan2":
		y, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		x, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Atan2(y, x)
	case "sqrt":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Sqrt(v)
	case "int":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = float64(toEngineInt(v))
	case "rnd":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		n := toEngineInt(v)
		r := p.m.rand()
		if n == 0 {
			result = 0
		} else if n == -1 && r == math.MinInt32 {
			return 0, true, p.bad("arithmetic overflow")
		} else {
			result = float64(int32(r) % n)
		}
	case "rand":
		result = float64(p.m.rand())
	case "pow":
		x, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		y, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Pow(x, y)
	case "fabs":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Abs(v)
	case "abs":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		n := toEngineInt(v)
		if n == math.MinInt32 {
			return 0, true, p.bad("arithmetic overflow")
		}
		if n < 0 {
			n = -n
		}
		result = float64(n)
	case "log":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Log(v)
	case "ceil":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Ceil(v)
	case "floor":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = math.Floor(v)
	case "shl", "shr", "sar":
		x, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		y, err := arg()
		if err != nil {
			return 0, true, err
		}
		shift := toEngineInt(y) & 31
		switch name {
		case "shl":
			// Native: uint32_t(x) << n, widened to double — the result is
			// never negative, unlike an int32 cast (bit 31 stays in the
			// double's positive range and letter registers keep it so).
			result = float64(uint32(toEngineInt(x)) << shift)
		case "shr":
			result = float64(uint32(toEngineInt(x)) >> shift)
		default:
			result = float64(toEngineInt(x) >> shift)
		}
	case "RGB":
		r, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		g, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		b, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = float64(uint32((toEngineInt(r)&0xFF)<<16 | (toEngineInt(g)&0xFF)<<8 | (toEngineInt(b) & 0xFF)))
	case "min":
		x, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		y, err := arg()
		if err != nil {
			return 0, true, err
		}
		// The engine propagates NaN even when the other operand is -Inf.
		result = min(x, y)
	case "max":
		x, err := arg()
		if err != nil {
			return 0, true, err
		}
		if err := comma(); err != nil {
			return 0, true, err
		}
		y, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = max(x, y)
	case "peekb":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		value, err := p.m.ReadByte(uint32(toEngineInt(v)))
		if err != nil {
			return 0, true, err
		}
		result = float64(value)
	case "peekw":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		value, err := p.m.ReadU16(uint32(toEngineInt(v)))
		if err != nil {
			return 0, true, err
		}
		result = float64(value)
	case "peek":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		value, err := p.m.ReadU32(uint32(toEngineInt(v)))
		if err != nil {
			return 0, true, err
		}
		result = float64(value)
	case "dim":
		for {
			p.skip()
			letter := p.peek()
			if letter == 0 {
				return 0, true, p.bad("register expected after dim")
			}
			p.at++
			if err := p.expect('['); err != nil {
				return 0, true, err
			}
			sizeValue, err := p.sum()
			if err != nil {
				return 0, true, err
			}
			if err := p.expect(']'); err != nil {
				return 0, true, err
			}
			size := toEngineInt(sizeValue)
			if size < 1 {
				size = 1
			}
			p.m.calcRegisters[letter] = make([]float64, size)
			p.skip()
			if p.peek() != ',' {
				break
			}
			p.at++
		}
		result = 0
	case "-":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = -v
	case "!":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = boolFloat(v == 0)
	case "~":
		v, err := arg()
		if err != nil {
			return 0, true, err
		}
		result = float64(^toEngineInt(v))
	default:
		return 0, true, p.bad(name + "() is not supported")
	}
	if err := p.expect(')'); err != nil {
		return 0, true, err
	}
	result = p.suffixed(result)
	return result, true, nil
}

func (p *expressionParser) variable() (float64, error) {
	p.skip()
	notFlag, invert, negate := false, false, false
	if p.peek() == '!' {
		notFlag = true
		p.at++
		p.skip()
	}
	if p.peek() == '~' {
		invert = true
		p.at++
		p.skip()
	}
	if p.peek() == '+' || p.peek() == '-' {
		negate = p.peek() == '-'
		p.at++
		p.skip()
	}
	c := p.peek()
	var value float64
	// A number (or anything else) leaves nothing to assign to; only the
	// register and memory forms below set a target, as Variable() does.
	p.target = calcTarget{}
	switch {
	case (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z'):
		p.at++
		index := 0
		if p.peek() == '[' {
			p.at++
			indexValue, err := p.sum()
			if err != nil {
				return 0, err
			}
			if err := p.expect(']'); err != nil {
				return 0, err
			}
			index = int(toEngineInt(indexValue))
		}
		p.target = calcTarget{kind: calcTargetRegister, letter: c, index: index}
		register := p.m.calcRegister(c)
		if index >= 0 && index < len(register) {
			value = register[index]
		}
	case c == '_' || c == '{':
		var address uint32
		if c == '_' {
			space := p.peekAt(1)
			if space >= 'a' && space <= 'z' {
				space -= 'a' - 'A'
			}
			if p.at+5 > len(p.text) {
				return 0, p.bad("bad variable")
			}
			number, ok := netTryParseInt(p.text[p.at+2 : p.at+5])
			if !ok {
				return 0, p.bad("bad variable index")
			}
			p.at += 5
			switch space {
			case 'D':
				address = aAddress(number)
			case 'L':
				address = fAddress(p.task.Slot, number)
			case 'M':
				address = gAddress(number)
			case 'S':
				address = bAddress(number)
			case 'Z':
				address = stackAddress(p.task.Slot, p.task.SP+number)
			default:
				return 0, p.bad(fmt.Sprintf("variable _%c", space))
			}
		} else {
			end := sjisFindByte(p.text, '}', p.at+1)
			if end < 0 {
				return 0, p.bad("'}' missing")
			}
			var err error
			address, err = p.m.NamedAddress(p.task, p.text[p.at+1:end])
			if err != nil {
				return 0, err
			}
			p.at = end + 1
		}
		p.target = calcTarget{kind: calcTargetMemory, address: address}
		raw, err := p.m.ReadI32(address)
		if err != nil {
			return 0, err
		}
		switch p.peek() {
		case 'f':
			p.at++
			p.target.suffix = 'f'
			value = fromFloatBits(raw)
		case 'i':
			p.at++
			p.target.suffix = 'i'
			value = float64(raw)
		default:
			if p.peek() == 'o' {
				p.at++
				raw += int32(p.task.CodeBase)
			}
			value = float64(uint32(raw))
		}
	case c >= '0' && c <= '9':
		number, err := p.number()
		if err != nil {
			return 0, err
		}
		value = number
	default:
		return 0, p.bad(fmt.Sprintf("unexpected %q", c))
	}
	if negate {
		value = -value
	}
	if invert {
		value = float64(^toEngineInt(value))
	}
	if notFlag {
		value = boolFloat(value == 0)
	}
	return value, nil
}

func (p *expressionParser) number() (float64, error) {
	var value float64
	if p.peek() == '0' && p.peekAt(1) == 'x' {
		p.at += 2
		for {
			h := p.peek()
			d := -1
			switch {
			case h >= '0' && h <= '9':
				d = int(h - '0')
			case h >= 'a' && h <= 'f':
				d = int(h-'a') + 10
			case h >= 'A' && h <= 'F':
				d = int(h-'A') + 10
			}
			if d < 0 {
				return value, nil
			}
			value = value*16 + float64(d)
			p.at++
		}
	}
	for p.peek() >= '0' && p.peek() <= '9' {
		value = value*10 + float64(p.peek()-'0')
		p.at++
	}
	if p.peek() == '.' {
		p.at++
		scale := 0.1
		for p.peek() >= '0' && p.peek() <= '9' {
			value += float64(p.peek()-'0') * scale
			scale *= 0.1
			p.at++
		}
	}
	return value, nil
}

// calcRegister returns the letter register array, creating a one-element array
// on first use like ScnVm::RegisterArray.
func (m *Machine) calcRegister(letter byte) []float64 {
	array, ok := m.calcRegisters[letter]
	if !ok || len(array) == 0 {
		array = make([]float64, 1)
		m.calcRegisters[letter] = array
	}
	return array
}

// rand is the Microsoft C runtime rand() the engine uses.
func (m *Machine) rand() int32 {
	m.randSeed = m.randSeed*214013 + 2531011
	return int32((m.randSeed >> 16) & 0x7FFF)
}

// ExpressionText makes expression bytes displayable in errors without pulling
// the game's encoding into this package.
func ExpressionText(text []byte) string { return strings.TrimSpace(string(text)) }
