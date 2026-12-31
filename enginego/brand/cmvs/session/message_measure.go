// 对应 Rust render/message/measure.rs（整文件）以及 output.rs 里的三个测量函数：
// encoded_length（0x2119）、ruby_layout（0x2112）与 0x211f 的 measure。
//
// 分工：只做只读测量（按 TextObject 当前的笔、区域、字号、字距、行距、ruby 标志与
// 0x211e 规则计算行数/最大字节数/末行字节数），不改字形、不推进笔；唯一的副作用是
// 0x211f 把 layout_scratch（+528/+532）写回文本对象，与 Rust 一致。
//
// 字宽约定：全角 = 字号，半角 = 字号/2（宿主换系统字体后逐字度量不稳定，见
// message.go 文件头）。Rust 里依赖 GlyphMetrics 的单字节宽度也用这个约定近似。
package session

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

// measureLineBreakKind 对应 0x14005b050：1 = 可悬挂收尾集（+336），2 = 不可分集（+400）。
// UTF-8 下集合里存的是 UTF-8 字符，按码点比较；Shift-JIS/GBK 按两字节大端码比较。
func measureLineBreakKind(enc encKind, rules *LineBreakRules, code uint16) (uint8, error) {
	if rules == nil {
		return 0, nil
	}
	if enc == encUTF8 {
		for _, entry := range []struct {
			kind uint8
			set  []byte
		}{{1, rules.Hanging}, {2, rules.Inseparable}} {
			if !utf8.Valid(entry.set) {
				return 0, fmt.Errorf("line-break set is not valid UTF-8")
			}
			for _, ch := range string(entry.set) {
				if uint32(ch) == uint32(code) {
					return entry.kind, nil
				}
			}
		}
		return 0, nil
	}
	for _, entry := range []struct {
		kind uint8
		set  []byte
	}{{1, rules.Hanging}, {2, rules.Inseparable}} {
		// 0x14005b050 每次走两字节；末尾落单的字节以 NUL 作第二字节，
		// 下一次迭代就会越过终止符，所以原版在这里没有上界。
		for i := 0; i+1 < len(entry.set); i += 2 {
			if binary.BigEndian.Uint16(entry.set[i:i+2]) == code {
				return entry.kind, nil
			}
		}
		if len(entry.set)%2 != 0 {
			return 0, fmt.Errorf("odd-length line-break set has an unbounded original scan")
		}
	}
	return 0, nil
}

// measureLayout 对应 measure::Layout：0x14005ca80 的游标与计数状态。
type measureLayout struct {
	encoding encKind
	text     *textObj
	x, y     uint32
	line     uint32
	count    uint32
	max      uint32
	overflow uint32
	previous uint16
}

// limit 是行尾：area.x + area.w − 字距 − 字号（无符号回绕，同原版）。
func (m *measureLayout) limit() uint32 {
	return uint32(m.text.Area[0]) +
		uint32(m.text.Area[2]) -
		uint32(m.text.Spacing[0]) -
		uint32(m.text.GlyphSize)
}

// newline 对应 Layout::newline：换行并按 ruby 行标志预留高度。
func (m *measureLayout) newline(reset, ruby bool) error {
	m.line++
	if ruby {
		// 原版即使 every-line 也索引 32 字 ruby 行标志数组。
		if m.line >= 32 {
			return fmt.Errorf("text measurement exceeds the 32 ruby-line flags")
		}
		if m.text.LineFlags[m.line] != 0 || m.text.RubyEvery {
			m.y += uint32(m.text.RubySize)
		}
	}
	m.x = uint32(m.text.Area[0])
	m.y += uint32(m.text.GlyphSize) + uint32(m.text.Spacing[1])
	if reset {
		m.count = 0
		m.overflow = 0
		m.previous = 0
	}
	return nil
}

func (m *measureLayout) classify(code uint16) (uint8, error) {
	if m.text.LineBreak == nil {
		return 0, nil
	}
	return measureLineBreakKind(m.encoding, m.text.LineBreak, code)
}

// wideWrap 对应 Layout::wide_wrap。
func (m *measureLayout) wideWrap(code uint16) error {
	if m.text.LineBreak != nil {
		if m.x < m.limit() {
			m.previous = code
			return nil
		}
		kind, err := m.classify(code)
		if err != nil {
			return err
		}
		allowed := kind == 1 || (kind == 2 && m.previous == code)
		if allowed {
			m.overflow++
			if uint32(m.text.LineBreak.MaxOverflow) >= m.overflow {
				return nil
			}
		}
		return m.newline(true, true)
	}
	if m.x >= m.limit() && !kinsokuNoBreakContains(m.encoding, code) {
		// 例外码是编码固定的标点（见 kinsokuNoBreakCodes）。这个分支只换行、
		// 不重置字节计数，与原版一致。
		return m.newline(false, true)
	}
	return nil
}

func (m *measureLayout) add(wide bool) {
	if wide {
		m.count += 2
		m.x += uint32(m.text.GlyphSize)
	} else {
		m.count++
		m.x += uint32(m.text.GlyphSize) >> 1
	}
	m.x += uint32(m.text.Spacing[0])
	if m.count > m.max {
		m.max = m.count
	}
}

// plannedWrap 对应 Layout::planned_wrap：应用预计算的换行计划，并维护 +528/+532。
func (m *measureLayout) plannedWrap(plan *kinsokuBreakPlan, offset int, code uint16) error {
	if plan.take(offset) {
		return m.newline(m.text.LineBreak != nil, true)
	}
	if m.text.LineBreak != nil {
		if m.x < m.limit() {
			m.previous = code
		} else {
			m.overflow++
		}
	}
	return nil
}

// rubyWrap 对应 Layout::ruby_wrap：ruby 组整体作为一个单元。
func (m *measureLayout) rubyWrap() error {
	if m.x < m.limit() {
		if m.text.LineBreak != nil {
			m.previous = 0
		}
		return nil
	}
	if m.text.LineBreak != nil {
		kind, err := m.classify(0)
		if err != nil {
			return err
		}
		if kind == 1 || (kind == 2 && m.previous == 0) {
			m.overflow++
			if uint32(m.text.LineBreak.MaxOverflow) >= m.overflow {
				return nil
			}
		}
		return m.newline(true, true)
	}
	return m.newline(false, true)
}

// measureWide 读取位置 i 的宽字符码；字节已按终止符截断，只检查长度。
func measureWide(enc encKind, bytes []byte, i, n int, truncated string) (uint16, error) {
	if i+n > len(bytes) {
		return 0, fmt.Errorf("%s", truncated)
	}
	return kinsokuWideCode(enc, bytes[i:i+n])
}

// measureTextLayout 对应 0x211f / 0x14005ca80：从当前笔开始测量一段文本。
// 返回 [最大字节数, 行数, 末行字节数] 与写回 +528/+532 的 scratch [溢出数, 前一字符码]。
func measureTextLayout(enc encKind, text *textObj, bytes []byte) ([3]uint32, [2]uint32, error) {
	if j := measureIndexByte(bytes, 0); j >= 0 {
		bytes = bytes[:j]
	}
	if text == nil {
		return [3]uint32{}, [2]uint32{}, fmt.Errorf("text layout needs an existing text object")
	}
	state := measureLayout{
		encoding: enc,
		text:     text,
		x:        uint32(text.Cursor[0]),
		y:        uint32(text.Cursor[1]),
	}

	var plan *kinsokuBreakPlan
	if kinsokuUsesExtended(enc) {
		size := uint32(text.GlyphSize)
		spacing := uint32(text.Spacing[0])
		p, err := kinsokuPlanTextBreaks[kinsokuU32](bytes, kinsokuScanOptions{
			Encoding:              enc,
			Rules:                 text.LineBreak,
			AtomicRuby:            true,
			LiteralEscapes:        false,
			ClearResetsX:          false,
			StopOnUnknownEscape:   false,
			UncheckedPairs:        false,
			RejectRubyWithRules:   false,
			AuxiliaryEscapeBounds: false,
			UnknownEscapeErr:      "unknown text escape would leave the original scan stuck",
		}, kinsokuU32(state.x), kinsokuU32(uint32(text.Area[0])), kinsokuU32(state.limit()),
			func(_ uint16, isWide, inRuby bool) (kinsokuU32, error) {
				adv := size >> 1
				if isWide || inRuby {
					adv = size
				}
				return kinsokuU32(adv + spacing), nil
			})
		if err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		plan = &p
	}

	i := 0
	for i < len(bytes) {
		tokenOffset := i
		switch bytes[i] {
		case '\\':
			if i+1 >= len(bytes) {
				return [3]uint32{}, [2]uint32{}, fmt.Errorf("truncated text escape")
			}
			control := bytes[i+1]
			switch control {
			case 'n':
				if err := state.newline(true, false); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			case 'c', 't':
			case 'w':
				if i+2 >= len(bytes) {
					return [3]uint32{}, [2]uint32{}, fmt.Errorf("truncated text wait escape")
				}
			default:
				return [3]uint32{}, [2]uint32{}, fmt.Errorf("unknown text escape would leave the original scan stuck")
			}
			if control == 'w' {
				i += 3
			} else {
				i += 2
			}
		case '{':
			if plan != nil {
				if err := state.plannedWrap(plan, tokenOffset, 0); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			} else if err := state.rubyWrap(); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
			i++
			// 只有双字节基字推进原版的计数器。
			for {
				if i >= len(bytes) {
					return [3]uint32{}, [2]uint32{}, fmt.Errorf("ruby base is missing its slash")
				}
				b := bytes[i]
				if n := kinsokuWideLen(enc, b); n > 0 {
					if _, err := measureWide(enc, bytes, i, n, "truncated double-byte ruby character"); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
					i += n
					state.add(true)
					continue
				}
				i++
				if b == '/' {
					break
				}
			}
			for {
				if i >= len(bytes) {
					return [3]uint32{}, [2]uint32{}, fmt.Errorf("ruby annotation is missing its closing brace")
				}
				b := bytes[i]
				if n := kinsokuWideLen(enc, b); n > 0 {
					if _, err := measureWide(enc, bytes, i, n, "truncated double-byte ruby annotation"); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
					i += n
					continue
				}
				i++
				if b == '}' {
					break
				}
			}
		default:
			if n := kinsokuWideLen(enc, bytes[i]); n > 0 {
				code, err := measureWide(enc, bytes, i, n, "truncated double-byte text character")
				if err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
				if plan != nil {
					if err := state.plannedWrap(plan, tokenOffset, code); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
				} else if err := state.wideWrap(code); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
				state.add(true)
				i += n
			} else {
				code := uint16(int16(int8(bytes[i])))
				if plan != nil {
					if err := state.plannedWrap(plan, tokenOffset, code); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
				} else if state.x >= state.limit() {
					if err := state.newline(text.LineBreak != nil, true); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
				} else if text.LineBreak != nil {
					// 原版把单字节字符符号扩展成 16 位字。
					state.previous = code
				}
				state.add(false)
				i++
			}
		}
	}
	return [3]uint32{state.max, state.line + 1, state.count},
		[2]uint32{state.overflow, uint32(state.previous)}, nil
}

// measureEncodedLength 对应 0x2119 / output::encoded_length：显示字节数，
// 跳过转义与 ruby 标注；ruby 基字只数双字节对。
func measureEncodedLength(enc encKind, bytes []byte) (uint32, error) {
	const escapes = "text escape that does not advance in the original"
	var i int
	var count uint32
	for i < len(bytes) && bytes[i] != 0 {
		switch bytes[i] {
		case '\\':
			if i+1 >= len(bytes) {
				return 0, fmt.Errorf("%s", escapes)
			}
			switch bytes[i+1] {
			case 'c', 'n', 't':
				i += 2
			case 'w':
				n, _, err := msgEscapeW(bytes, i)
				if err != nil {
					return 0, err
				}
				i += n
			default:
				return 0, fmt.Errorf("%s", escapes)
			}
		case '{':
			group, err := msgParseGroup(enc, bytes, i+1)
			if err != nil {
				return 0, err
			}
			for _, item := range group.Base {
				if item >= 0 {
					count += 2
				}
			}
			i = group.End
		default:
			// 宽字符无论编码长度都算两个单元。
			code, n, ok, err := kinsokuWideAt(enc, bytes, i, "truncated double-byte message character")
			_ = code
			if err != nil {
				return 0, err
			}
			if ok {
				count += 2
				i += n
			} else {
				count++
				i++
			}
		}
	}
	return count, nil
}

// measureRubyLayout 对应 0x2112 / output::ruby_layout：从笔开始标记 ruby 行，
// 返回 [行数, 单行最大字节数, 末行字节数]。Shift-JIS 下它自己的折行忽略 0x211e
// 规则但保留 +112 标点例外；GBK/UTF-8 与输出共用扩展禁则计划。
func measureRubyLayout(enc encKind, text *textObj, bytes []byte) ([32]uint32, [3]uint32, error) {
	const escapes = "text escape that does not advance in the original"
	if text == nil {
		return [32]uint32{}, [3]uint32{}, fmt.Errorf("text layout needs an existing text object")
	}
	limit := msgLineEnd(text)
	size := uint32(text.GlyphSize)
	spacing := uint32(text.Spacing[0])

	var plan *kinsokuBreakPlan
	if kinsokuUsesExtended(enc) {
		p, err := kinsokuPlanTextBreaks[kinsokuU32](bytes, kinsokuScanOptions{
			Encoding:              enc,
			Rules:                 text.LineBreak,
			AtomicRuby:            true,
			LiteralEscapes:        false,
			ClearResetsX:          false,
			StopOnUnknownEscape:   false,
			UncheckedPairs:        false,
			RejectRubyWithRules:   false,
			AuxiliaryEscapeBounds: false,
			UnknownEscapeErr:      escapes,
		}, kinsokuU32(uint32(text.Cursor[0])), kinsokuU32(uint32(text.Area[0])), kinsokuU32(limit),
			func(_ uint16, isWide, inRuby bool) (kinsokuU32, error) {
				adv := size >> 1
				if isWide || inRuby {
					adv = size
				}
				return kinsokuU32(adv + spacing), nil
			})
		if err != nil {
			return [32]uint32{}, [3]uint32{}, err
		}
		plan = &p
	}

	var lines [32]uint32
	x := uint32(text.Cursor[0])
	line := 0
	var count, max uint32
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		tokenOffset := i
		first := bytes[i]
		if first == '\\' {
			if i+1 >= len(bytes) {
				return [32]uint32{}, [3]uint32{}, fmt.Errorf("%s", escapes)
			}
			switch bytes[i+1] {
			case 'n':
				// 0x14005b547..：显式换行，不推进字形。
				x = uint32(text.Area[0])
				line++
				count = 0
				i += 2
			case 'c', 't':
				i += 2
			case 'w':
				n, _, err := msgEscapeW(bytes, i)
				if err != nil {
					return [32]uint32{}, [3]uint32{}, err
				}
				i += n
			default:
				return [32]uint32{}, [3]uint32{}, fmt.Errorf("%s", escapes)
			}
			continue
		}
		var advance uint32
		var wrap bool
		if first == '{' {
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = x >= limit
			}
			if shouldWrap {
				x = uint32(text.Area[0])
				line++
				count = 0
			}
			// 原版在 line >= 32 时写越界。
			if line >= 32 {
				return [32]uint32{}, [3]uint32{}, fmt.Errorf("ruby group beyond the 32 ruby-line flags")
			}
			lines[line] = 1
			group, err := msgParseGroup(enc, bytes, i+1)
			if err != nil {
				return [32]uint32{}, [3]uint32{}, err
			}
			for _, item := range group.Base {
				if item < 0 {
					continue
				}
				x += size + spacing
				count += 2
				if count > max {
					max = count
				}
			}
			i = group.End
			continue
		} else if code, n, ok, err := kinsokuWideAt(enc, bytes, i, "truncated double-byte message character"); err != nil {
			return [32]uint32{}, [3]uint32{}, err
		} else if ok {
			i += n
			advance = size
			// 编码固定的不可断行标点（见 kinsokuNoBreakCodes）。
			wrap = !kinsokuNoBreakContains(enc, code)
		} else {
			i++
			advance = size >> 1
			wrap = true
		}
		shouldWrap := false
		if plan != nil {
			shouldWrap = plan.take(tokenOffset)
		} else {
			shouldWrap = wrap && x >= limit
		}
		if shouldWrap {
			x = uint32(text.Area[0])
			line++
			count = 0
		}
		x += advance + spacing
		if kinsokuWideLen(enc, first) > 0 {
			count += 2
		} else {
			count++
		}
		if count > max {
			max = count
		}
	}
	return lines, [3]uint32{uint32(line) + 1, max, count}, nil
}

// measureTextCommand 是 0x211f 的完整语义：测量并把 scratch 写回 +528/+532。
func measureTextCommand(enc encKind, t *textObj, bytes []byte) ([3]uint32, error) {
	counts, scratch, err := measureTextLayout(enc, t, bytes)
	if err != nil {
		return counts, err
	}
	t.LayoutScratch = scratch
	return counts, nil
}

// measureRubyLayoutCommand 是 0x2112 的包装：0x140072ed0 传 64 字节栈缓冲，
// 后面是 /GS cookie，第 16 行之后的 ruby 标记会覆盖 cookie。
func measureRubyLayoutCommand(enc encKind, t *textObj, bytes []byte) ([3]uint32, error) {
	flags, counts, err := measureRubyLayout(enc, t, bytes)
	if err != nil {
		return counts, err
	}
	for _, marked := range flags[16:] {
		if marked != 0 {
			return counts, fmt.Errorf("text layout ruby group overwrites the caller's stack cookie")
		}
	}
	return counts, nil
}

// measureAuxText 对应辅助文本测量 0x2390 / 0x14002f120：
// 从辅助组当前笔开始，返回 [行数, 最宽行, 末行]（宽按编码字节计，双字节算 2）。
// 未知转义结束测量。
func measureAuxText(a *auxText, bytes []byte) ([3]uint32, error) {
	if a == nil {
		return [3]uint32{}, fmt.Errorf("auxiliary text group does not exist")
	}
	byteAt := func(i int) byte {
		if i < len(bytes) {
			return bytes[i]
		}
		return 0
	}
	enc := detectEnc(bytes)
	size := a.Size
	if size <= 0 {
		size = 27
	}
	sizeF := float32(size)
	spacing := float32(a.CharSpacing)
	areaX := float32(a.Area[0])
	limit := areaX + float32(a.Area[2]) - (sizeF + spacing)
	if a.Area[2] <= 0 {
		// 与 auxAppend 相同：未设置布局盒时不折行。
		limit = float32(3.4028235e38)
	}
	// Rust +128 构造为 1（启用不断行标点）。
	noBreak := true

	x := float32(a.Pen[0])
	var plan *kinsokuBreakPlan
	if kinsokuUsesExtended(enc) && noBreak {
		p, err := kinsokuPlanTextBreaks[kinsokuF32](bytes, kinsokuScanOptions{
			Encoding:              enc,
			AtomicRuby:            true,
			UncheckedPairs:        true,
			AuxiliaryEscapeBounds: true,
			UnknownEscapeErr:      "unknown auxiliary text escape",
		}, kinsokuF32(x), kinsokuF32(areaX), kinsokuF32(limit),
			func(_ uint16, isWide, inRuby bool) (kinsokuF32, error) {
				adv := sizeF * 0.5
				if isWide || inRuby {
					adv = sizeF
				}
				return kinsokuF32(adv + spacing), nil
			})
		if err != nil {
			return [3]uint32{}, err
		}
		plan = &p
	}

	var columns, lines, widest uint32
	i := 0
	for byteAt(i) != 0 {
		tokenOffset := i
		first := byteAt(i)
		if first == '\\' {
			switch byteAt(i + 1) {
			case 'c', 't':
				i += 2
			case 'n':
				x = areaX
				i += 2
				columns = 0
				lines++
			case 'w':
				i += 3
			default:
				i = len(bytes)
				continue
			}
			if i > len(bytes) {
				return [3]uint32{}, fmt.Errorf("auxiliary text escape reads past the terminator")
			}
			continue
		}
		if first == '{' {
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = x >= limit
			}
			if shouldWrap {
				x = areaX
				lines++
				columns = 0
			}
			if lines >= 22 {
				return [3]uint32{}, fmt.Errorf("measured ruby line overwrites the caller's stack frame")
			}
			i++
			for {
				b := byteAt(i)
				if b == 0 {
					return [3]uint32{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				_, n, ok, err := kinsokuWideAtUnchecked(enc, bytes, i)
				if err != nil {
					return [3]uint32{}, err
				}
				if ok {
					columns += 2
					i += n
					x += sizeF + spacing
					if columns > widest {
						widest = columns
					}
				} else {
					i++
					if b == '/' {
						break
					}
				}
			}
			for {
				b := byteAt(i)
				if b == 0 {
					return [3]uint32{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				_, n, ok, err := kinsokuWideAtUnchecked(enc, bytes, i)
				if err != nil {
					return [3]uint32{}, err
				}
				if ok {
					i += n
				} else {
					i++
					if b == '}' {
						break
					}
				}
			}
			continue
		}
		code, n, ok, err := kinsokuWideAtUnchecked(enc, bytes, i)
		if err != nil {
			return [3]uint32{}, err
		}
		if ok {
			i += n
			advance := sizeF + spacing
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = x >= (areaX+float32(a.Area[2]))-advance &&
					!(noBreak && kinsokuNoBreakContains(enc, code))
			}
			if shouldWrap {
				columns = 0
				lines++
				x = areaX
			}
			columns += 2
			x += advance
		} else {
			i++
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = x >= (areaX+float32(a.Area[2]))-(spacing+sizeF)
			}
			if shouldWrap {
				x = areaX
				lines++
				columns = 0
			}
			columns++
			x += sizeF*0.5 + spacing
		}
		if columns > widest {
			widest = columns
		}
	}
	return [3]uint32{lines + 1, widest, columns}, nil
}

// indexByte 在 b 中找 c，等价于 bytes.IndexByte 但不引入额外 import 语义差异。
func measureIndexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}
