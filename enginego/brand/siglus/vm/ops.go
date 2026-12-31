package vm

// 数值与字符串算子（spec 03 §6）。全部按 int32 回绕语义，与原引擎一致。
//
// Siglus 的脚本算术是 32 位有符号整数运算：加/减/乘回绕，除法除零返回 0，
// 移位量取低 5 位。Go 的 int32 运算天然回绕，但有两个坑必须显式处理：
//   - MinInt32 / -1 在 Go 会 panic（x86 上会触发除法异常），原实现是回绕；
//   - 移位量必须先 &31，否则 Go 对 >=32 的移位结果是 0（原实现也如此，
//     但只取低 5 位是显式语义）。

import (
	"math"
	"strings"
)

// calcIntInt 是两条 int 栈值的二元运算结果。
func calcIntInt(l, r int32, opr uint8) int32 {
	switch opr {
	case OpPlus:
		return l + r
	case OpMinus:
		return l - r
	case OpMultiple:
		return l * r
	case OpDivide:
		if r == 0 {
			return 0
		}
		if l == math.MinInt32 && r == -1 {
			// Go 的 int32 除法在这里 panic；C++/Rust 的 wrapping_div 得 MinInt32。
			return math.MinInt32
		}
		return l / r
	case OpAmari:
		if r == 0 {
			return 0
		}
		if l == math.MinInt32 && r == -1 {
			return 0
		}
		return l % r
	case OpEqual:
		if l == r {
			return 1
		}
		return 0
	case OpNotEqual:
		if l != r {
			return 1
		}
		return 0
	case OpGreater:
		if l > r {
			return 1
		}
		return 0
	case OpGreaterEqual:
		if l >= r {
			return 1
		}
		return 0
	case OpLess:
		if l < r {
			return 1
		}
		return 0
	case OpLessEqual:
		if l <= r {
			return 1
		}
		return 0
	case OpLogicalOr:
		if l != 0 || r != 0 {
			return 1
		}
		return 0
	case OpLogicalAnd:
		if l != 0 && r != 0 {
			return 1
		}
		return 0
	case OpOr:
		return l | r
	case OpAnd:
		return l & r
	case OpHat:
		return l ^ r
	case OpSL:
		return l << (uint32(r) & 31)
	case OpSR:
		return l >> (uint32(r) & 31) // 算术右移
	case OpSR3:
		return int32(uint32(l) >> (uint32(r) & 31)) // 逻辑右移
		// OP_NONE(0) 无对应运算：Rust calc_int_int 默认分支返回 0。
	}
	return 0
}

// calcStrInt 只对乘法有效：把字符串重复 n 次。
func calcStrInt(s string, n int32, opr uint8) string {
	if opr != OpMultiple {
		return s
	}
	if n <= 0 {
		return ""
	}
	// 上限保护：一个脚本写出 s*100000 会让整条指令复制几 MB；原引擎同样会
	// 分配，但这里加一道 1<<20 字符的上限，防止损坏脚本把进程拖死。
	if int64(n)*int64(len(s)) > 1<<20 {
		n = int32((1 << 20) / max(1, len(s)))
		if n <= 0 {
			return s
		}
	}
	return strings.Repeat(s, int(n))
}

// calcStrStr 返回 (0/1 或拼接结果, 是否为字符串)。
//
// 比较族在小写后按字节序比较（ASCII 快路径，非 ASCII 走 Unicode 小写）。
func calcStrStr(l, r string, opr uint8) (Value, bool) {
	switch opr {
	case OpPlus:
		return StrValue(l + r), true
	case OpEqual, OpNotEqual, OpGreater, OpGreaterEqual, OpLess, OpLessEqual:
		cmp := compareLowercased(l, r)
		var res bool
		switch opr {
		case OpEqual:
			res = cmp == 0
		case OpNotEqual:
			res = cmp != 0
		case OpGreater:
			res = cmp > 0
		case OpGreaterEqual:
			res = cmp >= 0
		case OpLess:
			res = cmp < 0
		case OpLessEqual:
			res = cmp <= 0
		}
		if res {
			return IntValue(1), false
		}
		return IntValue(0), false
	}
	return IntValue(0), false
}

// compareLowercased 按 Rust to_lowercase 语义比较：双 ASCII 走无分配快路径，
// 任一非 ASCII 走 strings.ToLower（Unicode 小写，与原引擎一致）。
func compareLowercased(l, r string) int {
	if isASCIIString(l) && isASCIIString(r) {
		return strings.Compare(asciiLower(l), asciiLower(r))
	}
	return strings.Compare(strings.ToLower(l), strings.ToLower(r))
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// asciiLower 只折叠 A-Z。
func asciiLower(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func asciiUpper(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'a' && s[i] <= 'z' {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	b := []byte(s)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

// asciiEqualFold 是原引擎的 eq_ignore_ascii_case（只折 A-Z）。
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// --- UTF-16 字符串语义 ------------------------------------------------------

// utf16Len 返回 UTF-16 码元数（代理对算 2）。Siglus 的 TSTR 是 UTF-16，
// 脚本里的 LEN/CNT/LEFT 等都按码元计数。
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func utf16Units(s string) []uint16 {
	n := utf16Len(s)
	if n == 0 {
		return nil
	}
	out := make([]uint16, 0, n)
	for _, r := range s {
		if r > 0xFFFF {
			v := r - 0x10000
			out = append(out, uint16(0xD800+(v>>10)), uint16(0xDC00+(v&0x3FF)))
		} else {
			out = append(out, uint16(r))
		}
	}
	return out
}

func utf16SliceUnits(s string, start, length int, hasLen bool) string {
	units := utf16Units(s)
	if start < 0 {
		start = 0
	}
	if start >= len(units) {
		return ""
	}
	end := len(units)
	if hasLen {
		end = start + length
		if end < start {
			end = start
		}
		if end > len(units) {
			end = len(units)
		}
	}
	return decodeUnits(units[start:end])
}

func decodeUnits(units []uint16) string {
	return string(unitsToRunes(units))
}

func unitsToRunes(units []uint16) []rune {
	out := make([]rune, 0, len(units))
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u <= 0xDBFF && i+1 < len(units) {
			lo := units[i+1]
			if lo >= 0xDC00 && lo <= 0xDFFF {
				out = append(out, 0x10000+int32(u-0xD800)<<10+int32(lo-0xDC00))
				i++
				continue
			}
		}
		out = append(out, rune(u))
	}
	return out
}

// displayWidth 是原引擎的半角/全角宽度规则：ASCII、¥、‾、半角片假名为 1，
// 其余为 2。这里不用 unicode 宽度表——那会让全角标点与英文混排的行宽
// 与原版对话框不一致。
func displayWidthChar(r rune) int {
	// 原引擎按 CP932 的多字节宽度分类：ASCII、¥、‾、半角片假名为 1，其余为 2。
	// 不能用 unicode 宽度表：那会让全角标点与英文混排的行宽偏离原版对话框。
	if r < 0x80 || r == 0x00A5 || r == 0x203E || (r >= 0xFF61 && r <= 0xFF9F) {
		return 1
	}
	return 2
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += displayWidthChar(r)
	}
	return w
}

// leftByDisplayWidth 按显示宽度截前 limit 列。
func leftByDisplayWidth(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	// 逐字符累加宽度，超出即截断（原实现的同一个"先判断后累加"顺序）。
	width := 0
	for i, r := range s {
		w := displayWidthChar(r)
		if width+w > limit {
			return s[:i]
		}
		width += w
	}
	return s
}

// rightByDisplayWidth 从尾部按显示宽度取 limit 列。
func rightByDisplayWidth(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	// 反向累加显示宽度：从串尾开始收字符，直到再加一个就超宽。
	units := []rune(s)
	w := 0
	start := len(units)
	for i := len(units) - 1; i >= 0; i-- {
		cw := displayWidthChar(units[i])
		if w+cw > limit {
			break
		}
		w += cw
		start = i
	}
	return string(units[start:])
}

// midByDisplayWidth 按显示列取子串（startW 是绝对列号）。
//
// 与参考实现逐行同构：先累加宽度，宽度达到 start 之后才开始收字符；带
// 长度时在"加入该字符后宽度超过 end"处停止（越界字符仍会被收进结果）。
func midByDisplayWidth(s string, startW, lenW int, hasLen bool) string {
	if startW < 0 {
		startW = 0
	}
	width := 0
	var out []rune
	endW := 0
	if hasLen {
		endW = startW + lenW
	}
	for _, r := range s {
		w := displayWidthChar(r)
		if width >= startW {
			width += w
			if hasLen && width > endW {
				break
			}
			out = append(out, r)
		} else {
			width += w
		}
	}
	return string(out)
}

// searchAsciiCI 返回 needle 在 hay 里的 UTF-16 下标（ASCII 大小写不敏感），
// 找不到返回 -1。搜索的是"ASCII 折叠后"的字节位置再换算成 UTF-16 下标：
// 折叠只影响 A-Z，UTF-16 单元数不会变。
//
// 这个函数被 strListRead 的字符串搜索路径与 call prop 的 SEARCH 共用；
// 保留导出（供表单层做菜单项搜索）。
// SearchStringOp 是字符串算子 SEARCH/SEARCH_LAST 的实现入口（VM 与表单共用）。
func SearchStringOp(hay, needle string, last bool) int32 {
	if last {
		return int32(rsearchAsciiCI(hay, needle))
	}
	return int32(searchAsciiCI(hay, needle))
}

// ASCIIEqualFold 暴露原引擎的只用 ASCII 折叠的大小写比较（用户命令名校验）。
func ASCIIEqualFold(a, b string) bool { return asciiEqualFold(a, b) }

func searchAsciiCI(hay, needle string) int {
	if needle == "" {
		return 0
	}
	lh := asciiLower(hay)
	ln := asciiLower(needle)
	byteOff := strings.Index(lh, ln)
	if byteOff < 0 {
		return -1
	}
	return utf16Len(hay[:byteOff])
}

// rsearchAsciiCI 从尾部搜索。
func rsearchAsciiCI(hay, needle string) int {
	if needle == "" {
		return utf16Len(hay)
	}
	lh := asciiLower(hay)
	ln := asciiLower(needle)
	byteOff := strings.LastIndex(lh, ln)
	if byteOff < 0 {
		return -1
	}
	return utf16Len(hay[:byteOff])
}
