package vm

import (
	"strings"

	"kizuna/enginego/brand/reallive/format"
)

// String functions (module 1:10).
//
// Strings are stored decoded. Lengths and offsets that RealLive measures in
// Shift-JIS bytes (strlen, strpos, strcpy's count) are measured in half-width
// cells here, which is the same number for Japanese text and stays
// meaningful for other encodings; character counts (strcharlen, strsub)
// count characters.

// truncateCells is the prefix of text that fits in cells half-width cells.
func truncateCells(text string, cells int) string {
	var out strings.Builder
	used := 0
	for _, c := range text {
		used += format.CellWidth(c)
		if used > cells {
			break
		}
		out.WriteRune(c)
	}
	return out.String()
}

// cellsBefore is the cell offset of the character at char index chars.
func cellsBefore(text string, chars int) int {
	offset := 0
	index := 0
	for _, c := range text {
		if index >= chars {
			break
		}
		offset += format.CellWidth(c)
		index++
	}
	return offset
}

// itoa is number formatting shared by the itoa family: width pads with
// fill after the sign (as %0*d would for '0').
func itoa(number int32, width int32, fill ...byte) string {
	pad := byte('0')
	if len(fill) > 0 {
		pad = fill[0]
	}
	return itoaPad(number, width, pad)
}

func itoaPad(number, width int32, fill byte) string {
	negative := number < 0
	magnitude := uint32(number)
	if negative {
		magnitude = uint32(-int64(number))
	}
	digits := formatUint(magnitude)
	out := ""
	if negative {
		out = "-"
	}
	// std::setw applies to the magnitude only in the original.
	if width > int32(len(digits)) {
		for i := int32(0); i < width-int32(len(digits)); i++ {
			out += string(fill)
		}
	}
	return out + digits
}

func formatUint(value uint32) string {
	if value == 0 {
		return "0"
	}
	var digits [10]byte
	at := len(digits)
	for value > 0 {
		at--
		digits[at] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[at:])
}

// atoi parses leading whitespace, an optional sign and digits; 0 when none.
func atoi(text string) int32 {
	text = format.ZenToHan(text)
	trimmed := strings.TrimLeft(text, " \t\r\n")
	negative := false
	if strings.HasPrefix(trimmed, "-") {
		negative = true
		trimmed = trimmed[1:]
	} else if strings.HasPrefix(trimmed, "+") {
		trimmed = trimmed[1:]
	}
	value := int64(0)
	for i := 0; i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9'; i++ {
		value = value*10 + int64(trimmed[i]-'0')
		if value > int64(^uint32(0)) {
			value = int64(^uint32(0))
		}
	}
	if negative {
		value = -value
	}
	if value < -1<<31 {
		return -1 << 31
	}
	if value > 1<<31-1 {
		return 1<<31 - 1
	}
	return int32(value)
}

func (m *Machine) setString(target StrTarget, value string) error {
	return m.WriteString(target, value)
}

// dispatchStr executes module 1:10 string commands.
func dispatchStr(m *Machine, command *format.Command) (Next, error) {
	op := command.Op
	switch op.Opcode {
	// strcpy(dest, src[, count])
	case 0:
		dest, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if op.Overload == 1 {
			count, err := m.IntParam(command, 2)
			if err != nil {
				return NextAdvance, err
			}
			value = truncateCells(value, int(max(count, 0)))
		}
		return NextAdvance, m.setString(dest, value)
	// strclear(dest) / strclear(first, last)
	case 1:
		if op.Overload == 0 {
			dest, err := m.StrTargetParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			return NextAdvance, m.setString(dest, "")
		}
		first, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		last, err := m.StrTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if first.Bank != last.Bank {
			return NextAdvance, &vmError{"vm: strclear range spans two banks"}
		}
		for index := first.Index; index <= last.Index; index++ {
			if err := m.setString(StrTarget{Bank: first.Bank, Index: index}, ""); err != nil {
				return NextAdvance, err
			}
		}
		return NextAdvance, nil
	// strcat(dest, src)
	case 2:
		dest, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.ReadString(dest)
		if err != nil {
			return NextAdvance, err
		}
		extra, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.setString(dest, value+extra)
	// strlen(s)
	case 3:
		value, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = int32(format.TextWidth(value))
		return NextAdvance, nil
	// strcmp(a, b)
	case 4:
		left, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		right, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		leftBytes, rightBytes := m.Nls().Encode(left), m.Nls().Encode(right)
		switch strings.Compare(string(leftBytes), string(rightBytes)) {
		case -1:
			m.Store = -1
		case 0:
			m.Store = 0
		default:
			m.Store = 1
		}
		return NextAdvance, nil
	// strsub(dest, src, offset[, length]) / strrsub
	case 5, 6:
		dest, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		source, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		offset, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		length := int32(-1)
		if op.Overload == 1 {
			if length, err = m.IntParam(command, 3); err != nil {
				return NextAdvance, err
			}
		}
		chars := []rune(source)
		if op.Opcode == 6 {
			offset = int32(len(chars)) - offset
		}
		// Out of range: whatever part of the string is left (scripts run
		// past the end, e.g. LB's SEEN9515).
		start := int(max(offset, 0))
		if start > len(chars) {
			start = len(chars)
		}
		tail := chars[start:]
		take := len(tail)
		if length >= 0 && int(length) < take {
			take = int(length)
		}
		return NextAdvance, m.setString(dest, string(tail[:take]))
	// strcharlen(s)
	case 7:
		value, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = int32(len([]rune(value)))
		return NextAdvance, nil
	// strtrunc(dest, chars)
	case 8:
		dest, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		length, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.ReadString(dest)
		if err != nil {
			return NextAdvance, err
		}
		chars := []rune(value)
		if length < 0 {
			length = 0
		}
		if int(length) < len(chars) {
			chars = chars[:length]
		}
		return NextAdvance, m.setString(dest, string(chars))
	// hantozen / zentohan / Uppercase / Lowercase: (dest) or (src, dest)
	case 10, 11, 12, 13:
		var source string
		var dest StrTarget
		var err error
		if op.Overload == 0 {
			if dest, err = m.StrTargetParam(command, 0); err != nil {
				return NextAdvance, err
			}
			if source, err = m.ReadString(dest); err != nil {
				return NextAdvance, err
			}
		} else {
			if source, err = m.StrParam(command, 0); err != nil {
				return NextAdvance, err
			}
			if dest, err = m.StrTargetParam(command, 1); err != nil {
				return NextAdvance, err
			}
		}
		var value string
		switch op.Opcode {
		case 10:
			value = format.HanToZen(source)
		case 11:
			value = format.ZenToHan(source)
		case 12:
			value = strings.ToUpper(source)
		default:
			value = strings.ToLower(source)
		}
		return NextAdvance, m.setString(dest, value)
	// itoa_ws / itoa_s / itoa_w / itoa: (value, dest[, length])
	case 14, 15, 16, 17:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		dest, err := m.StrTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		length := int32(-1)
		if op.Overload == 1 {
			if length, err = m.IntParam(command, 2); err != nil {
				return NextAdvance, err
			}
		}
		fill := byte('0')
		if op.Opcode == 14 || op.Opcode == 15 {
			fill = ' '
		}
		text := itoaPad(value, length, fill)
		if op.Opcode == 14 || op.Opcode == 16 {
			text = format.HanToZen(text)
		}
		return NextAdvance, m.setString(dest, text)
	// atoi(s)
	case 18:
		value, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = atoi(value)
		return NextAdvance, nil
	// digits(n)
	case 19:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		digits := uint32(value)
		if value < 0 {
			digits = uint32(-int64(value))
		}
		m.Store = int32(len(formatUint(digits)))
		return NextAdvance, nil
	// digit(n, dest, index): the index-th digit from the right.
	case 20:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		dest, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		index, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		digits := uint32(value)
		if value < 0 {
			digits = uint32(-int64(value))
		}
		text := formatUint(digits)
		digit := int32(0)
		if index >= 1 && int(index) <= len(text) {
			digit = int32(text[len(text)-int(index)] - '0')
		}
		if err := m.SetTarget(dest, digit); err != nil {
			return NextAdvance, err
		}
		m.Store = int32(len(text))
		return NextAdvance, nil
	// strpos / strlpos
	case 30, 31:
		haystack, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		needle, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		found := -1
		if op.Opcode == 30 {
			if at := strings.Index(haystack, needle); at >= 0 {
				found = cellsBefore(haystack, len([]rune(haystack[:at])))
			}
		} else if at := strings.LastIndex(haystack, needle); at >= 0 {
			found = cellsBefore(haystack, len([]rune(haystack[:at])))
		}
		m.Store = int32(found)
		return NextAdvance, nil
	// STRFIND / STRFIND_REAL(s, first, last): the first string variable
	// (strS) holding s (ignoring case, or exactly), written to both
	// outputs; store is 1 when found. (Only the signature is known; this
	// reading is a guess.)
	case 32, 33:
		needle, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		exact := op.Opcode == 33
		found := int32(-1)
		for index := int32(0); index < BankSize; index++ {
			value, err := m.ReadString(StrTarget{Bank: format.BankStrS, Index: index})
			if err != nil {
				return NextAdvance, err
			}
			hit := strings.EqualFold(value, needle)
			if exact {
				hit = value == needle
			}
			if hit {
				found = index
				break
			}
		}
		limit := len(command.Params)
		if limit > 3 {
			limit = 3
		}
		for at := 1; at < limit; at++ {
			target, err := m.IntTargetParam(command, at)
			if err != nil {
				return NextAdvance, err
			}
			value := found
			if found < 0 {
				value = -1
			}
			if err := m.SetTarget(target, value); err != nil {
				return NextAdvance, err
			}
		}
		if found >= 0 {
			m.Store = 1
		} else {
			m.Store = 0
		}
		return NextAdvance, nil
	// STRCOPY_BUFSIZE(dest, src, size) / STRSET_BUFSIZE(buf, size): as if
	// through a C buffer of size bytes (terminator included).
	case 40, 41:
		dest, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		var text string
		var size int32
		if op.Opcode == 40 {
			if text, err = m.StrParam(command, 1); err != nil {
				return NextAdvance, err
			}
			size, err = m.IntParam(command, 2)
		} else {
			size, err = m.IntParam(command, 1)
			if err == nil {
				text, err = m.ReadString(dest)
			}
		}
		if err != nil {
			return NextAdvance, err
		}
		if size < 1 {
			size = 1
		}
		var builder strings.Builder
		bytes := int32(0)
		for _, c := range text {
			width := int32(1)
			if format.CellWidth(c) > 1 {
				width = 2
			}
			bytes += width
			if bytes >= size {
				break
			}
			builder.WriteRune(c)
		}
		return NextAdvance, m.setString(dest, builder.String())
	// strout(s) / intout(n)
	case 100:
		if op.Overload == 0 {
			value, err := m.StrParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			return NextAdvance, m.TextOut(value)
		}
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.TextOut(itoa(value, -1))
	// strused(s)
	case 200:
		target, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.ReadString(target)
		if err != nil {
			return NextAdvance, err
		}
		if value != "" {
			m.Store = 1
		} else {
			m.Store = 0
		}
		return NextAdvance, nil
	default:
		return m.Unimplemented(command)
	}
}
