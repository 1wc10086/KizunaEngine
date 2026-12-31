package miscops

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerPrintf ports ScnVm.Printf.cpp: 02DB (dest, format, args...) is
// wsprintfA over the operands as they are; 02DA (dest, format, list) is
// wvsprintfA over the dwords at list. The format engine below is native
// Wvsprintf byte for byte: flags - 0 #, width, precision, one h/l, at most
// 1024 output bytes, integers and strings only.
func (s *state) registerPrintf() {
	// 02DB dest, format, args...: every operand is evaluated in order first
	// (the VARGS layout), then the tail feeds the format.
	s.add(0x02DB, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 2 {
			return scriptErrorf("miscops: 02DB has %d operands, want at least 2", len(instruction.Args))
		}
		values := make([]int32, len(instruction.Args))
		for i := range instruction.Args {
			value, err := m.Value(task, instruction.Args[i])
			if err != nil {
				return runtime.StatusScriptError, err
			}
			values[i] = value
		}
		next := 2
		_, err := s.wsprintf(m, values[0], values[1], func() (int32, error) {
			if next >= len(values) {
				return 0, nil
			}
			value := values[next]
			next++
			return value, nil
		})
		return finish(err)
	})

	// 02DA dest, format, list: the arguments are the dwords at list, four
	// bytes at a time. Before v2.10 a non-address operand gives its address
	// (GetVarAdr: Calendar Girl's "_w%i" passes l[0] itself as the list).
	s.add(0x02DA, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 3 {
			return scriptErrorf("miscops: 02DA has %d operands, want 3", len(instruction.Args))
		}
		head, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		var list int32
		if m.Version() < 210 && !instruction.Args[2].AddressOf {
			address, err := m.AddressOf(task, instruction.Args[2])
			if err != nil {
				return runtime.StatusScriptError, err
			}
			list = int32(address)
		} else {
			value, err := m.Value(task, instruction.Args[2])
			if err != nil {
				return runtime.StatusScriptError, err
			}
			list = value
		}
		_, err = s.wsprintf(m, head[0], head[1], func() (int32, error) {
			value, err := m.ReadI32(uint32(list))
			list = int32(vm.Add32(uint32(list), 4))
			return value, err
		})
		return finish(err)
	})
}

// wsprintf is native Wvsprintf: it formats the CP932 bytes at format,
// pulling one argument per conversion from arg (0 past the end), writes the
// result and its NUL to dest, and returns the byte count. A wide %ls is a
// script error, as the native throw is.
func (s *state) wsprintf(m *runtime.Machine, dest, format int32, arg func() (int32, error)) (int, error) {
	read := func(at int32) (byte, error) { return m.ReadByte(uint32(at)) }
	next := func(at int32) int32 { return int32(vm.Add32(uint32(at), 1)) }

	var output []byte
	p := format
	for len(output) < 1024 {
		b, err := read(p)
		p = next(p)
		if err != nil {
			return 0, err
		}
		if b == 0 {
			break
		}
		if b != '%' {
			output = append(output, b)
			continue
		}
		left, zero, alternate := false, false, false
		for {
			f, err := read(p)
			if err != nil {
				return 0, err
			}
			if f == '-' {
				left = true
			} else if f == '0' {
				zero = true
			} else if f == '#' {
				alternate = true
			} else {
				break
			}
			p = next(p)
		}
		width := 0
		for {
			c, err := read(p)
			if err != nil {
				return 0, err
			}
			if c < '0' || c > '9' {
				break
			}
			width = width*10 + int(c-'0')
			p = next(p)
		}
		precision := -1
		if c, err := read(p); err != nil {
			return 0, err
		} else if c == '.' {
			p = next(p)
			precision = 0
			for {
				c, err := read(p)
				if err != nil {
					return 0, err
				}
				if c < '0' || c > '9' {
					break
				}
				precision = precision*10 + int(c-'0')
				p = next(p)
			}
		}
		wide, small := false, false
		length, err := read(p)
		if err != nil {
			return 0, err
		}
		if length == 'l' || length == 'L' {
			wide = true
			p = next(p)
		} else if length == 'h' || length == 'H' {
			small = true
			p = next(p)
		}
		typ, err := read(p)
		p = next(p)
		if err != nil {
			return 0, err
		}

		var body, prefix []byte
		ended := false
		switch typ {
		case 'd', 'i':
			v, err := arg()
			if err != nil {
				return 0, err
			}
			if small {
				v = int32(int16(v))
			}
			magnitude := uint64(v)
			if v < 0 {
				magnitude = uint64(-int64(v))
				prefix = []byte("-")
			}
			body = []byte(strconv.FormatUint(magnitude, 10))
			if precision >= 0 {
				body = padLeftZeros(body, precision)
			}
		case 'u':
			v, err := arg()
			if err != nil {
				return 0, err
			}
			u := uint32(v)
			if small {
				u = uint32(uint16(v))
			}
			body = []byte(strconv.FormatUint(uint64(u), 10))
			if precision >= 0 {
				body = padLeftZeros(body, precision)
			}
		case 'x', 'X':
			v, err := arg()
			if err != nil {
				return 0, err
			}
			u := uint32(v)
			if small {
				u = uint32(uint16(v))
			}
			text := strconv.FormatUint(uint64(u), 16)
			if typ == 'X' {
				text = strings.ToUpper(text)
			}
			body = []byte(text)
			if precision >= 0 {
				body = padLeftZeros(body, precision)
			}
			if alternate && u != 0 {
				if typ == 'x' {
					prefix = []byte("0x")
				} else {
					prefix = []byte("0X")
				}
			}
		case 'c', 'C':
			v, err := arg()
			if err != nil {
				return 0, err
			}
			body = []byte{byte(v)}
		case 's', 'S':
			str, err := arg()
			if err != nil {
				return 0, err
			}
			if wide {
				return 0, fmt.Errorf("miscops: wsprintfA %%ls is not supported")
			}
			if str == 0 {
				body = []byte("(null)")
				break
			}
			for q := str; precision < 0 || len(body) < precision; q = next(q) {
				c, err := read(q)
				if err != nil {
					return 0, err
				}
				if c == 0 {
					break
				}
				body = append(body, c)
			}
		case 0:
			// "%" at the string's end: the native code steps p back onto
			// the NUL, still applies this conversion's padding, and the
			// outer loop then stops on that NUL.
			p--
			ended = true
		default:
			// An unknown type is copied as it is (and takes no argument).
			body = []byte{typ}
		}
		pad := width - len(body) - len(prefix)
		if !left && !zero {
			for k := 0; k < pad; k++ {
				output = append(output, ' ')
			}
		}
		output = append(output, prefix...)
		if !left && zero {
			for k := 0; k < pad; k++ {
				output = append(output, '0')
			}
		}
		output = append(output, body...)
		if left {
			for k := 0; k < pad; k++ {
				output = append(output, ' ')
			}
		}
		if ended {
			break
		}
	}
	if len(output) > 1024 {
		output = output[:1024]
	}
	if err := m.WriteString(uint32(dest), output); err != nil {
		return 0, err
	}
	return len(output), nil
}

// padLeftZeros is native PadLeft with '0' (a precision is a minimum digit
// count, sign and 0x prefix excluded).
func padLeftZeros(body []byte, precision int) []byte {
	if len(body) >= precision {
		return body
	}
	out := make([]byte, 0, precision)
	for k := len(body); k < precision; k++ {
		out = append(out, '0')
	}
	return append(out, body...)
}
