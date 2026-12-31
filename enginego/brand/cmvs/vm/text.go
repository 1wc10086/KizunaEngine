// 文本工具命令：Rust vm/text.rs 的完整移植（0x20f0..0x20ff 组里已核实的几条）。
//
// 实现范围：TextEncoding（仅 text.rs 用到的 wide_len 语义）、TextCall 适配器、
// handle 分派，以及 substring/compare/strlen/format 与两个 sprintf。
// 与 evaluate.go 的边界：这里不做表达式求值，只读写字符串槽、系统结果槽与参数栈。
// 与 session 的边界：Rust 的 dispatch::Call 在 Go 里由 session 承担；TextCall 只复刻
// text.rs 用到的那部分接口（argument/complete/error），不引入对 session 的依赖。
package vm

import (
	"errors"
	"fmt"
	"strconv"
)

// TextEncoding 对齐 Rust crate::TextEncoding（host/text_encoding.rs 的三变体）。
// ShiftJis 是原版默认；Gbk/Utf8 是扩展。这里只移植 text.rs 需要的能力：
// 判断某字节是否双字节首字节及其编码长度。
type TextEncoding int

const (
	// ShiftJis：原版引擎编码。首字节 0x81..0x9f / 0xe0..0xfc，尾字节不校验。
	ShiftJis TextEncoding = iota
	// Gbk：首字节 >= 0x80 即双字节。
	Gbk
	// Utf8：扩展编码，按首字节给出 1..4 字节长度。
	Utf8
)

// 长名别名，供跨包代码在不想依赖短名时使用。
const (
	TextEncodingShiftJis = ShiftJis
	TextEncodingGbk      = Gbk
	TextEncodingUtf8     = Utf8
)

// WideLen 对齐 Rust TextEncoding::wide_len：返回以 b 开头的一个字符的编码长度；
// ok=false 表示单字节字符。Shift-JIS/GBK 故意不校验尾字节（与引擎扫描器一致）；
// UTF-8 里不能作首字节的 0x80..=0xbf、0xf8..=0xff 记为 1 字节宽字符。
func (e TextEncoding) WideLen(b byte) (length int, ok bool) {
	switch e {
	case Gbk:
		if b >= 0x80 {
			return 2, true
		}
		return 0, false
	case Utf8:
		switch {
		case b <= 0x7f:
			return 0, false
		case b >= 0xc0 && b <= 0xdf:
			return 2, true
		case b >= 0xe0 && b <= 0xef:
			return 3, true
		case b >= 0xf0 && b <= 0xf7:
			return 4, true
		default:
			return 1, true
		}
	default: // ShiftJis
		if (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc) {
			return 2, true
		}
		return 0, false
	}
}

// IsLeadByte 对齐 Rust TextEncoding::is_lead_byte。
func (e TextEncoding) IsLeadByte(b byte) bool {
	_, ok := e.WideLen(b)
	return ok
}

// incompletePairMessage 是 substring 截断在半个双字节字符上时的错误文本（按编码区分）。
func (e TextEncoding) incompletePairMessage() string {
	switch e {
	case Gbk:
		return "substring ends with an incomplete GBK pair"
	case Utf8:
		return "substring ends with an incomplete UTF-8 character"
	default:
		return "substring ends with an incomplete Shift-JIS pair"
	}
}

// TextCall 是 Rust dispatch::Call 在字符串工具命令里用到的最小面：
// 参数读取（记录已读参数位掩码）、完成（校验位掩码与返回词的清理字节数一致后
// 走 CompleteSystem）、错误构造（opcode 取未翻译源命令号 + 0x2000）。
type TextCall struct {
	VM        *Machine
	PC        int
	Command   uint16 // 运行时命令号（CommandMap 翻译后）
	arguments uint64 // 已读参数位掩码：bit(distance/4-1)
}

// Opcode 对齐 Call::opcode：0x2000 + 未翻译源命令号。
func (c *TextCall) Opcode() uint16 {
	if c.VM != nil {
		if source, ok := c.VM.PendingSourceCmd(); ok {
			return 0x2000 + source
		}
	}
	return 0x2000 + c.Command
}

// Error 对齐 Call::error。
func (c *TextCall) Error(why string) error {
	return evalErr(c.PC, c.Opcode(), why)
}

// Argument 对齐 Call::argument：distance 必须非零、4 的倍数且不超过 256；
// 读到未知栈字节时报该参数名。
func (c *TextCall) Argument(distance int, name string) (uint32, error) {
	if distance == 0 || distance%4 != 0 || distance > 256 {
		return 0, c.Error("invalid named argument distance")
	}
	value, err := c.VM.Stack.PeekU32(distance)
	if err != nil {
		return 0, c.Error(name)
	}
	c.arguments |= uint64(1) << (distance/4 - 1)
	return value, nil
}

// Complete 对齐 Call::finish：先要求已读参数与返回词低字节（清理字节数）一致，
// 再交给 Machine.CompleteSystemStep 应用清理/推进/重复计数/让出语义。
func (c *TextCall) Complete(flags uint16) error {
	bytes := CleanupBytes(flags)
	if bytes > 256 || bytes%4 != 0 {
		return c.Error("invalid command argument byte count")
	}
	words := uint32(bytes / 4)
	var expected uint64
	if words >= 64 {
		// Rust 1u64.checked_shl(words).unwrap_or(0).wrapping_sub(1)
		expected = ^uint64(0)
	} else {
		expected = (uint64(1) << words) - 1
	}
	if c.arguments != expected {
		return c.Error("named arguments disagree with command stack cleanup")
	}
	_, err := c.VM.CompleteSystemStep(flags)
	return err
}

// Handle 对齐 text.rs handle：command 是运行时命令号。
func (c *TextCall) Handle() error {
	switch c.Command {
	case 0xf1:
		return textCompare(c)
	case 0xf3:
		return textSubstring(c)
	case 0xf8:
		return textStrlen(c)
	case 0xfc, 0x4fb:
		return textFormat(c)
	default:
		return c.Error("unregistered string utility")
	}
}

// HandleTextCommand 是 text.rs handle 的包级入口（session 可直接构造调用）。
func HandleTextCommand(m *Machine, pc int, command uint16) error {
	call := &TextCall{VM: m, PC: pc, Command: command}
	return call.Handle()
}

// textSubstring 对齐 0x20f3 / 0x1400744d0：按字节偏移/数量复制完整编码对。
// 系统结果 0 记的是复制的“字符”数，不是字节数。空区间不改目标槽
// （即使源字符串恰好结束在偏移处）。
func textSubstring(call *TextCall) error {
	target, err := call.Argument(4, "destination")
	if err != nil {
		return err
	}
	source, err := call.Argument(8, "source")
	if err != nil {
		return err
	}
	startRaw, err := call.Argument(12, "byte offset")
	if err != nil {
		return err
	}
	countRaw, err := call.Argument(16, "byte count")
	if err != nil {
		return err
	}
	start := int32(startRaw)
	count := int32(countRaw)
	slot, ok := BankSlotFor(call.VM.State, target)
	if !ok {
		return evalErr(call.PC, 0x20f3, "substring destination outside the string bank is not modeled")
	}
	bytes, err := call.VM.ResolveString(source)
	if err != nil {
		return err
	}
	end := start + count // i32 回绕，与 Rust wrapping_add 一致
	position := start
	var output []byte
	var copied uint32
	for position < end {
		if position < 0 {
			return evalErr(call.PC, 0x20f3, "negative substring offset")
		}
		index := int(position)
		if index > len(bytes) {
			return evalErr(call.PC, 0x20f3, "substring offset beyond source terminator")
		}
		if index == len(bytes) {
			break // Rust bytes.get(index) 为 None
		}
		width, wide := call.VM.TextEncoding().WideLen(bytes[index])
		if !wide {
			width = 1
		}
		next := index + width
		if next > len(bytes) {
			return evalErr(call.PC, 0x20f3, call.VM.TextEncoding().incompletePairMessage())
		}
		output = append(output, bytes[index:next]...)
		if len(output) >= 1024 {
			return evalErr(call.PC, 0x20f3, "substring exceeds destination slot")
		}
		position += int32(width)
		copied++
	}
	if copied != 0 {
		if sourceSlot, ok := BankSlotFor(call.VM.State, source); ok && sourceSlot == slot {
			return evalErr(call.PC, 0x20f3, "overlapping substring source and destination is not modeled")
		}
	}
	if err := call.Complete(0x4010); err != nil {
		return err
	}
	if copied != 0 {
		if err := call.VM.State.SetString(slot, output); err != nil {
			return err
		}
	}
	return call.VM.State.SetSystemInteger(0, copied)
}

// textCompare 对齐 0x20f1 / 0x140074400：系统结果 0 = 两串在
// EqualIgnoringASCIICase 下相等时 1，否则 0；返回 0x4008。
func textCompare(call *TextCall) error {
	firstRaw, err := call.Argument(4, "first string")
	if err != nil {
		return err
	}
	secondRaw, err := call.Argument(8, "second string")
	if err != nil {
		return err
	}
	first, err := call.VM.ResolveString(firstRaw)
	if err != nil {
		return err
	}
	second, err := call.VM.ResolveString(secondRaw)
	if err != nil {
		return err
	}
	equal, err := EqualIgnoringASCIICase(call.VM.TextEncoding(), first, second)
	if err != nil {
		return call.Error(err.Error())
	}
	if err := call.Complete(0x4008); err != nil {
		return err
	}
	if equal {
		return call.VM.State.SetSystemInteger(0, 1)
	}
	return call.VM.State.SetSystemInteger(0, 0)
}

// EqualIgnoringASCIICase 对齐 0x140008140：以 first 为准逐字符走，编码首字节连
// 同下一字节精确比较，其它字节把 a-z 折成 A-Z 比较；second 必须在 first 结束处结束。
// 末尾首字节的整对若跨过 first 的终止符则报错（原版未建模该情形）。
func EqualIgnoringASCIICase(encoding TextEncoding, first, second []byte) (bool, error) {
	at := func(text []byte, i int) byte {
		if i >= 0 && i < len(text) {
			return text[i]
		}
		return 0
	}
	i := 0
	for at(first, i) != 0 {
		b := at(first, i)
		if length, wide := encoding.WideLen(b); wide {
			for j := i; j < i+length; j++ {
				if at(first, j) != at(second, j) {
					return false, nil
				}
				if j > i && at(first, j) == 0 {
					return false, errors.New("string comparison steps past a trailing lead byte")
				}
			}
			i += length
		} else {
			if !equalASCIIFold(b, at(second, i)) {
				return false, nil
			}
			i++
		}
	}
	return at(second, i) == 0, nil
}

// equalASCIIFold 等价于 u8::eq_ignore_ascii_case：只有 ASCII 字母折叠。
func equalASCIIFold(a, b byte) bool {
	fold := func(c byte) byte {
		if c >= 'a' && c <= 'z' {
			return c - ('a' - 'A')
		}
		return c
	}
	return fold(a) == fold(b)
}

// textStrlen 对齐 0x20f8 / 0x1400747c0：系统结果 0 = SP-4 字符串引用的字节长度。
func textStrlen(call *TextCall) error {
	raw, err := call.Argument(4, "string")
	if err != nil {
		return err
	}
	bytes, err := call.VM.ResolveString(raw)
	if err != nil {
		return err
	}
	length := uint32(len(bytes))
	if err := call.Complete(0x4004); err != nil {
		return err
	}
	return call.VM.State.SetSystemInteger(0, length)
}

// textFormat 对齐 0x20fc / 0x140074990 与 CVNS 0x24fb：用 SP-8 的格式串格式化
// SP-12 的唯一可变参数，写入 SP-4 字符串引用；返回 0x400c，无系统结果。
// 原版向目标无界写入；这里只建模字符串槽（1024 字节，下标越过 bank 大小按槽 0，
// 与 0x14006b850 一致），且格式串不能与目标同槽。
func textFormat(call *TextCall) error {
	op := call.Command + 0x2000
	target, err := call.Argument(4, "destination")
	if err != nil {
		return err
	}
	pattern, err := call.Argument(8, "format string")
	if err != nil {
		return err
	}
	value, err := call.Argument(12, "format value")
	if err != nil {
		return err
	}
	slot, ok := BankSlotFor(call.VM.State, target)
	if !ok {
		return evalErr(call.PC, op, "format destination outside the string bank is not modeled")
	}
	if patternSlot, ok := BankSlotFor(call.VM.State, pattern); ok && patternSlot == slot {
		return evalErr(call.PC, op, "format string overlaps its destination")
	}
	bytes, err := call.VM.ResolveString(pattern)
	if err != nil {
		return err
	}
	var output []byte
	if call.Command == 0x4fb {
		output, err = TextCvnsSprintf(bytes, value, call.VM.ResolveString)
	} else {
		output, err = TextSprintf(bytes, value)
	}
	if err != nil {
		return evalErr(call.PC, op, err.Error())
	}
	if len(output) >= 1024 {
		return evalErr(call.PC, op, "formatted string overflows its 1024-byte slot")
	}
	if err := call.Complete(0x400c); err != nil {
		return err
	}
	return call.VM.State.SetString(slot, output)
}

// BankSlotFor 对齐 text.rs bank_slot_for：字符串引用是 StringBank 时返回槽号，
// 越过 bank 大小回绕到槽 0；其它引用类型 ok=false。
func BankSlotFor(state *State, raw uint32) (uint32, bool) {
	ref := DecodeStringRef(raw)
	if ref.Kind != StringRefStringBank {
		return 0, false
	}
	if ref.Offset >= state.StringSlots() {
		return 0, true
	}
	return ref.Offset, true
}

// BankSlot 对齐 text.rs bank_slot：不依赖 State 的版本，0x14006b850 把 > 127 的
// 下标映射到槽 0。
func BankSlot(raw uint32) (uint32, bool) {
	ref := DecodeStringRef(raw)
	if ref.Kind != StringRefStringBank {
		return 0, false
	}
	if ref.Offset > 127 {
		return 0, true
	}
	return ref.Offset, true
}

// TextSprintf 对齐 0x140006ed0：只处理字面量、%% 与 %z（本作脚本只用到
// `mask%z3a.pb3`）。%z 跳过一个正负号、最多读两位宽度，按零填充从右往左填
// 10 的幂（按 u32 回绕）写数字，超出宽度的位被丢弃。其它转换、第二个参数
// （原版读未定义寄存器）和结尾单个 % 都是错误。
func TextSprintf(pattern []byte, value uint32) ([]byte, error) {
	var output []byte
	used := false
	i := 0
	for i < len(pattern) {
		b := pattern[i]
		i++
		if b != '%' {
			output = append(output, b)
			continue
		}
		if i >= len(pattern) {
			return nil, errors.New("format ends in %; the original reads past the terminator")
		}
		switch pattern[i] {
		case '%':
			output = append(output, '%')
			i++
		case 'z':
			i++
			if i < len(pattern) && (pattern[i] == '+' || pattern[i] == '-') {
				i++
			}
			width := 0
			for n := 0; n < 2; n++ {
				if i >= len(pattern) || pattern[i] < '0' || pattern[i] > '9' {
					break
				}
				width = width*10 + int(pattern[i]-'0')
				i++
			}
			if width == 0 {
				return nil, errors.New("%z without a width writes before the original buffer")
			}
			if used {
				return nil, errors.New("a second format argument reads an undefined register")
			}
			used = true
			digits := make([]byte, width)
			power := uint32(1)
			for d := width - 1; d >= 0; d-- {
				if value < power {
					digits[d] = '0'
				} else {
					if power == 0 {
						return nil, errors.New("format width reaches a zero divisor in the original")
					}
					digits[d] = '0' + byte((value/power)%10)
				}
				power *= 10
			}
			output = append(output, digits...)
		default:
			return nil, errors.New("format conversion not implemented")
		}
	}
	return output, nil
}

// TextCvnsSprintf 对齐 CVNS 的格式串（text.rs cvns_sprintf）：% 后跟转换符，
// 大写转换符表示全角输出；支持 z/d/u/x/c/s，%% 为字面量。宽度、符号与全角映射
// 与 Rust 原表一致（空格/加号/减号/数字/字母映射到 SJIS 全角区）。
func TextCvnsSprintf(pattern []byte, value uint32, resolveStr func(uint32) ([]byte, error)) ([]byte, error) {
	var output []byte
	used := false
	i := 0
	for i < len(pattern) {
		b := pattern[i]
		i++
		if b != '%' {
			output = append(output, b)
			continue
		}
		if i >= len(pattern) {
			return nil, errors.New("format ends in %; the original reads past the terminator")
		}
		spec := pattern[i]
		i++
		if spec == '%' {
			output = append(output, '%')
			continue
		}
		if used {
			return nil, errors.New("a second format argument reads an undefined register")
		}
		used = true
		fullwidth := spec >= 'A' && spec <= 'Z'
		signMode := 0
		if i < len(pattern) && (pattern[i] == '+' || pattern[i] == '-') {
			if pattern[i] == '+' {
				signMode = 1
			} else {
				signMode = 2
			}
			i++
		}
		width := 0
		for i < len(pattern) && pattern[i] >= '0' && pattern[i] <= '9' {
			width = width*10 + int(pattern[i]-'0')
			if width >= 1024 || (fullwidth && width >= 512) {
				return nil, errors.New("format width exceeds the string slot")
			}
			i++
		}
		var formatted []byte
		lower := spec
		if lower >= 'A' && lower <= 'Z' {
			lower += 'a' - 'A'
		}
		switch lower {
		case 'z':
			formatted = append(formatted, fmt.Sprintf("%0*d", width, value)...)
		case 'd':
			signed := int32(value)
			mag := uint32(signed)
			if signed < 0 {
				mag = uint32(-int64(signed)) // unsigned_abs，i32::MIN 也正确
			}
			var body string
			if width > 0 {
				body = fmt.Sprintf("%*d", width, mag)
			} else {
				body = strconv.FormatUint(uint64(mag), 10)
			}
			if signMode != 0 {
				sign := " "
				switch {
				case signed < 0:
					sign = "-"
				case signMode == 1:
					sign = "+"
				}
				pos := -1
				for k := 0; k < len(body); k++ {
					if body[k] != ' ' {
						pos = k
						break
					}
				}
				if pos > 0 {
					body = body[:pos-1] + sign + body[pos:]
				} else if signed < 0 || signMode == 1 {
					body = sign + body
				}
			} else if signed < 0 {
				body = "-" + body
			}
			formatted = append(formatted, body...)
		case 'u':
			if width > 0 {
				formatted = append(formatted, fmt.Sprintf("%*d", width, value)...)
			} else {
				formatted = append(formatted, strconv.FormatUint(uint64(value), 10)...)
			}
		case 'x':
			if fullwidth || spec == 'X' {
				formatted = append(formatted, fmt.Sprintf("%*X", width, value)...)
			} else {
				formatted = append(formatted, fmt.Sprintf("%*x", width, value)...)
			}
		case 'c':
			if byte(value) == 0 {
				return nil, errors.New("cannot store a NUL in a string slot")
			}
			formatted = append(formatted, byte(value))
		case 's':
			s, err := resolveStr(value)
			if err != nil {
				return nil, errors.New("failed to resolve %s string argument")
			}
			formatted = append(formatted, s...)
		default:
			return nil, errors.New("CVNS format conversion not implemented")
		}
		if fullwidth {
			for _, fb := range formatted {
				switch {
				case fb == ' ':
					output = append(output, 0x81, 0x40)
				case fb == '+':
					output = append(output, 0x81, 0x7b)
				case fb == '-':
					output = append(output, 0x81, 0x7c)
				case fb >= '0' && fb <= '9':
					output = append(output, 0x82, 0x4f+(fb-'0'))
				case fb >= 'A' && fb <= 'Z':
					output = append(output, 0x82, 0x60+(fb-'A'))
				case fb >= 'a' && fb <= 'z':
					output = append(output, 0x82, 0x81+(fb-'a'))
				default:
					output = append(output, fb)
				}
			}
		} else {
			output = append(output, formatted...)
		}
	}
	return output, nil
}
