// SPDX-License-Identifier: MPL-2.0

package session

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/siglus/vm"
)

// mathCommand follows runtime/forms/math.rs. The bytecode overload ID selects
// padding for TOSTR and TOSTR_ZEN even when the argument slice has extra values.
func (h *hostBridge) mathCommand(op int32, overload int64, args []vm.Value) bool {
	a, b := intArg(args, 0), intArg(args, 1)
	x, y := float64(a), float64(b)
	var result int64

	switch op {
	case vm.ELM_MATH_MAX:
		result = max(a, b)
	case vm.ELM_MATH_MIN:
		result = min(a, b)
	case vm.ELM_MATH_LIMIT:
		c := intArg(args, 2)
		result = min(max(b, min(a, c)), max(a, c))
	case vm.ELM_MATH_ABS:
		result = a
		if result < 0 {
			result = -result
		}
	case vm.ELM_MATH_RAND:
		lo, hi := min(a, b), max(a, b)
		result = lo
		if lo != hi {
			r := h.random()
			span := uint64(hi) - uint64(lo) + 1
			if span != 0 {
				r %= span
			}
			result += int64(r)
		}
	case vm.ELM_MATH_SQRT:
		result = saturatingInt(math.Sqrt(max(0, x)) * y)
	case vm.ELM_MATH_LOG:
		result = saturatingInt(math.Log(max(1, x)) * y)
	case vm.ELM_MATH_LOG2:
		result = saturatingInt(math.Log2(max(1, x)) * y)
	case vm.ELM_MATH_LOG10:
		result = saturatingInt(math.Log10(max(1, x)) * y)
	case vm.ELM_MATH_SIN:
		result = saturatingInt(math.Sin(x/10*(math.Pi/180)) * y)
	case vm.ELM_MATH_COS:
		result = saturatingInt(math.Cos(x/10*(math.Pi/180)) * y)
	case vm.ELM_MATH_TAN:
		result = saturatingInt(math.Tan(x/10*(math.Pi/180)) * y)
	case vm.ELM_MATH_ARCSIN, vm.ELM_MATH_ARCCOS, vm.ELM_MATH_ARCTAN:
		if b != 0 {
			ratio := x / y
			var angle float64
			switch op {
			case vm.ELM_MATH_ARCSIN:
				angle = math.Asin(min(max(ratio, -1), 1))
			case vm.ELM_MATH_ARCCOS:
				angle = math.Acos(min(max(ratio, -1), 1))
			case vm.ELM_MATH_ARCTAN:
				angle = math.Atan(ratio)
			}
			result = saturatingInt(math.Round(angle * (180 / math.Pi) * 10))
		}
	case vm.ELM_MATH_DISTANCE, vm.ELM_MATH_ANGLE:
		dx := float64(intArg(args, 2) - a)
		dy := float64(intArg(args, 3) - b)
		if op == vm.ELM_MATH_DISTANCE {
			result = saturatingInt(math.Sqrt(dx*dx + dy*dy))
		} else {
			angle := int64(math.Round(math.Atan2(dy, dx) * (180 / math.Pi) * 10))
			result = (angle + 3600) % 3600
		}
	case vm.ELM_MATH_LINEAR:
		y1, x2, y2 := intArg(args, 2), intArg(args, 3), intArg(args, 4)
		result = y1
		if b != x2 {
			result = saturatingInt(float64(y2-y1)*float64(a-b)/float64(x2-b) + float64(y1))
		}
	case vm.ELM_MATH_TIMETABLE:
		result = timetable(args)
	case vm.ELM_MATH_TOSTR, vm.ELM_MATH_TOSTR_ZERO, vm.ELM_MATH_TOSTR_ZEN, vm.ELM_MATH_TOSTR_ZEN_ZERO:
		s := strconv.FormatInt(a, 10)
		fill := " "
		if op == vm.ELM_MATH_TOSTR_ZERO || op == vm.ELM_MATH_TOSTR_ZEN_ZERO {
			fill = "0"
		}
		if overload == 1 || fill == "0" {
			// Bound padding from damaged scripts before allocating the result.
			if padding := int(min(max(0, b), 1<<20)) - len(s); padding > 0 {
				prefix := strings.Repeat(fill, padding)
				if a < 0 {
					s = "-" + prefix + s[1:]
				} else {
					s = prefix + s
				}
			}
		}
		if op == vm.ELM_MATH_TOSTR_ZEN || op == vm.ELM_MATH_TOSTR_ZEN_ZERO {
			s = strings.Map(fullWidthASCII, s)
		}
		h.StackPush(vm.StrValue(s))
		return true
	case vm.ELM_MATH_TOSTR_BY_CODE:
		text := ""
		ch := rune(uint16(a))
		if utf8.ValidRune(ch) {
			text = string(ch)
		}
		h.StackPush(vm.StrValue(text))
		return true
	default:
		return false
	}

	h.StackPush(vm.IntValue(result))
	return true
}

func (h *hostBridge) random() uint64 {
	x := h.rngState
	if x == 0 {
		x = 0x12345678
	}
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	h.rngState = x
	return uint64(x)
}

func saturatingInt(v float64) int64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= float64(math.MaxInt64):
		return math.MaxInt64
	case v <= float64(math.MinInt64):
		return math.MinInt64
	}
	return int64(v)
}

func fullWidthASCII(ch rune) rune {
	switch {
	case ch == ' ':
		return '　'
	case ch >= '0' && ch <= '9', ch >= 'A' && ch <= 'Z', ch >= 'a' && ch <= 'z':
		return ch + 0xfee0
	}
	switch ch {
	case '-', '+', '.', ',', ':', ';', '/', '\\', '(', ')', '[', ']':
		return ch + 0xfee0
	}
	return ch
}

func timetable(args []vm.Value) int64 {
	if len(args) < 3 {
		return intArg(args, 2)
	}
	now := float64(intArg(args, 0)) - float64(intArg(args, 1))
	value := float64(intArg(args, 2))
	for _, arg := range args[3:] {
		row, ok := arg.AsList()
		if !ok || len(row) < 3 {
			continue
		}
		start, validStart := row[0].AsI64()
		end, validEnd := row[1].AsI64()
		target, validTarget := row[2].AsI64()
		if !validStart || !validEnd || !validTarget {
			continue
		}
		startTime, endTime, endValue := float64(start), float64(end), float64(target)
		if now < startTime {
			break
		}
		if now >= endTime {
			value = endValue
			continue
		}

		duration := endTime - startTime
		switch intArg(row, 3) {
		case 1:
			t := now - startTime
			value = (endValue-value)*t*t/duration/duration + value
		case 2:
			t := now - endTime
			value = -(endValue-value)*t*t/duration/duration + endValue
		default:
			value = (endValue-value)*(now-startTime)/duration + value
		}
		break
	}
	return saturatingInt(math.Round(value))
}
