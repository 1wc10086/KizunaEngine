// 对应 Rust render/message/kinsoku.rs（整文件），并补上 host/text_encoding.rs 中
// 排版/禁则需要的编码分类表。字符码统一为 u16：Shift-JIS/GBK 是大端双字节对，
// UTF-8 是 BMP 内的 Unicode 标量（与 Rust TextEncoding 一致）。
//
// 分工：本文件只计算“自动换行发生在哪个字节偏移”，不产生字形、不改文本状态。
// message.go 的 layoutAppend/layoutPlace 与 message_measure.go 的测量共用同一份
// 换行计划，保证测量命令与输出命令严格对齐（Rust 0x2112/0x211f 与 0x2152/0x210b）。
//
// Shift-JIS 不走扩展禁则（保持原版 CMVS 语义，只有固定 4 个不断行码）；
// GBK/UTF-8 走扩展 CJK 禁则：行尾禁则、可悬挂收尾标点、连续收尾标点的推出换行。
package session

import (
	"fmt"
	"unicode/utf8"
)

// Unicode「、。」』」：Shift-JIS 固定不断行码在 UTF-8 下的对应字符。
var kinsokuUTF8NoBreak = [4]uint16{0x3001, 0x3002, 0x300d, 0x300f}

// GBK「、。」』」。
var kinsokuGBKNoBreak = [4]uint16{0xa1a2, 0xa1a3, 0xa1b9, 0xa1bb}

// 原版 Shift-JIS 固定不断行码「、。」』」。
var kinsokuLegacyNoBreak = [4]uint16{0x8141, 0x8142, 0x8176, 0x8178}

// UTF-8 行首禁则：·—―’”…、。〉》」』】〕〗〜・ー！），．：；？］｝～
var kinsokuUTF8LineStartForbidden = []uint16{
	0x00b7, 0x2014, 0x2015, 0x2019, 0x201d, 0x2026,
	0x3001, 0x3002, 0x3009, 0x300b, 0x300d, 0x300f,
	0x3011, 0x3015, 0x3017, 0x301c, 0x30fb, 0x30fc,
	0xff01, 0xff09, 0xff0c, 0xff0e, 0xff1a, 0xff1b,
	0xff1f, 0xff3d, 0xff5d, 0xff5e,
}

// GBK 行首禁则：、。·—～…’”〕〉》」』〗】！），．：；？］｝―ー
var kinsokuGBKLineStartForbidden = []uint16{
	0xa1a2, 0xa1a3, 0xa1a4, 0xa1aa, 0xa1ab, 0xa1ad,
	0xa1af, 0xa1b1, 0xa1b3, 0xa1b5, 0xa1b7, 0xa1b9,
	0xa1bb, 0xa1bd, 0xa1bf, 0xa3a1, 0xa3a9, 0xa3ac,
	0xa3ae, 0xa3ba, 0xa3bb, 0xa3bf, 0xa3dd, 0xa3fd,
	0xa844, 0xa960,
}

// UTF-8 行尾禁则：‘“〈《「『【〔〖（［｛
var kinsokuUTF8LineEndForbidden = []uint16{
	0x2018, 0x201c, 0x3008, 0x300a, 0x300c, 0x300e,
	0x3010, 0x3014, 0x3016, 0xff08, 0xff3b, 0xff5b,
}

// GBK 行尾禁则：‘“〔〈《「『〖【（［｛
var kinsokuGBKLineEndForbidden = []uint16{
	0xa1ae, 0xa1b0, 0xa1b2, 0xa1b4, 0xa1b6, 0xa1b8,
	0xa1ba, 0xa1bc, 0xa1be, 0xa3a8, 0xa3db, 0xa3fb,
}

// kinsokuSortedContains 是原版 const fn contains_sorted_u16 的二分查找。
func kinsokuSortedContains(set []uint16, target uint16) bool {
	lo, hi := 0, len(set)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if set[mid] == target {
			return true
		}
		if set[mid] < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return false
}

func kinsokuNoBreakCodes(enc encKind) [4]uint16 {
	switch enc {
	case encGBK:
		return kinsokuGBKNoBreak
	case encUTF8:
		return kinsokuUTF8NoBreak
	default:
		return kinsokuLegacyNoBreak
	}
}

// kinsokuNoBreakContains 对应 encoding.no_break_codes().contains(&code)。
func kinsokuNoBreakContains(enc encKind, code uint16) bool {
	set := kinsokuNoBreakCodes(enc)
	for _, c := range set {
		if c == code {
			return true
		}
	}
	return false
}

// kinsokuUsesExtended 对应 TextEncoding::uses_extended_kinsoku：只有 GBK/UTF-8。
func kinsokuUsesExtended(enc encKind) bool {
	return enc == encGBK || enc == encUTF8
}

func kinsokuIsLineStartForbidden(enc encKind, code uint16) bool {
	switch enc {
	case encGBK:
		return kinsokuSortedContains(kinsokuGBKLineStartForbidden, code)
	case encUTF8:
		return kinsokuSortedContains(kinsokuUTF8LineStartForbidden, code)
	default:
		// 原版 Shift-JIS 的立即数：0x8141/0x8142/0x8176/0x8178。
		return code == 0x8141 || code == 0x8142 || code == 0x8176 || code == 0x8178
	}
}

func kinsokuIsLineEndForbidden(enc encKind, code uint16) bool {
	switch enc {
	case encGBK:
		return kinsokuSortedContains(kinsokuGBKLineEndForbidden, code)
	case encUTF8:
		return kinsokuSortedContains(kinsokuUTF8LineEndForbidden, code)
	default:
		return false
	}
}

// kinsokuVoicedMark 是゛：Shift-JIS/GBK 固定 0x814a，UTF-8 为 U+309B。
func kinsokuVoicedMark(enc encKind) uint16 {
	if enc == encUTF8 {
		return 0x309b
	}
	return 0x814a
}

// kinsokuMiddleDot 是・，ruby 居中的比例点。
func kinsokuMiddleDot(enc encKind) uint16 {
	if enc == encUTF8 {
		return 0x30fb
	}
	return 0x8145
}

// kinsokuWideLen 对应 TextEncoding::wide_len：宽字符的编码长度，0 表示单字节。
// Shift-JIS/GBK 不校验后续字节（与原版扫描器一致），UTF-8 的非法首字节算 1 字节宽字符，
// 由 kinsokuWideCode 再拒绝。
func kinsokuWideLen(enc encKind, b byte) int {
	switch enc {
	case encGBK:
		if b >= 0x80 {
			return 2
		}
		return 0
	case encUTF8:
		switch {
		case b <= 0x7f:
			return 0
		case b >= 0xc0 && b <= 0xdf:
			return 2
		case b >= 0xe0 && b <= 0xef:
			return 3
		case b >= 0xf0 && b <= 0xf7:
			return 4
		default:
			return 1
		}
	default: // CP932
		if (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc) {
			return 2
		}
		return 0
	}
}

// kinsokuWideCode 对应 TextEncoding::wide_code。
func kinsokuWideCode(enc encKind, bytes []byte) (uint16, error) {
	switch enc {
	case encGBK, encCP932:
		if len(bytes) != 2 {
			return 0, fmt.Errorf("double-byte character must be two bytes")
		}
		return uint16(bytes[0])<<8 | uint16(bytes[1]), nil
	default: // UTF-8
		s := string(bytes)
		if !utf8.ValidString(s) {
			return 0, fmt.Errorf("invalid UTF-8 character")
		}
		r, size := utf8.DecodeRuneInString(s)
		if size != len(s) {
			return 0, fmt.Errorf("invalid UTF-8 character")
		}
		if r > 0xffff {
			return 0, fmt.Errorf("UTF-8 character outside the Basic Multilingual Plane")
		}
		return uint16(r), nil
	}
}

// kinsokuWideAt 对应 wide_at：返回 (码, 长度, 是否宽字符)。截断或序列中含 NUL 时报错。
func kinsokuWideAt(enc encKind, bytes []byte, i int, truncated string) (uint16, int, bool, error) {
	if i >= len(bytes) {
		return 0, 0, false, nil
	}
	n := kinsokuWideLen(enc, bytes[i])
	if n == 0 {
		return 0, 0, false, nil
	}
	if i+n > len(bytes) {
		return 0, 0, false, fmt.Errorf("%s", truncated)
	}
	pair := bytes[i : i+n]
	for _, b := range pair[1:] {
		if b == 0 {
			return 0, 0, false, fmt.Errorf("%s", truncated)
		}
	}
	code, err := kinsokuWideCode(enc, pair)
	if err != nil {
		return 0, 0, false, err
	}
	return code, n, true, nil
}

// kinsokuWideAtUnchecked 对应 wide_at_unchecked：Shift-JIS/GBK 把终止符之后当 0 读，
// UTF-8 仍要求完整序列。
func kinsokuWideAtUnchecked(enc encKind, bytes []byte, i int) (uint16, int, bool, error) {
	at := func(k int) byte {
		if k < len(bytes) {
			return bytes[k]
		}
		return 0
	}
	if i >= len(bytes) {
		return 0, 0, false, nil
	}
	n := kinsokuWideLen(enc, at(i))
	if n == 0 {
		return 0, 0, false, nil
	}
	if n == 2 && enc != encUTF8 {
		return uint16(at(i))<<8 | uint16(at(i+1)), 2, true, nil
	}
	if i+n > len(bytes) {
		return 0, 0, false, fmt.Errorf("truncated UTF-8 character")
	}
	code, err := kinsokuWideCode(enc, bytes[i:i+n])
	if err != nil {
		return 0, 0, false, err
	}
	return code, n, true, nil
}

// kinsokuCursor 是 Rust CursorPos trait 的 Go 泛型约束：整数排版（TextObject）
// 与浮点排版（AuxiliaryText）共用同一套计划算法。
type kinsokuCursor[C any] interface {
	KinsokuZero() C
	KinsokuAdd(C) C
	KinsokuGt(C) bool
	KinsokuAtLimit(C) bool
	KinsokuReachesLimit(step C, limit C) bool
}

type kinsokuU32 uint32

func (c kinsokuU32) KinsokuZero() kinsokuU32              { return 0 }
func (c kinsokuU32) KinsokuAdd(o kinsokuU32) kinsokuU32   { return c + o }
func (c kinsokuU32) KinsokuGt(o kinsokuU32) bool          { return c > o }
func (c kinsokuU32) KinsokuAtLimit(limit kinsokuU32) bool { return c >= limit }
func (c kinsokuU32) KinsokuReachesLimit(step, limit kinsokuU32) bool {
	return uint64(c)+uint64(step) >= uint64(limit)
}

type kinsokuF32 float32

func (c kinsokuF32) KinsokuZero() kinsokuF32              { return 0 }
func (c kinsokuF32) KinsokuAdd(o kinsokuF32) kinsokuF32   { return c + o }
func (c kinsokuF32) KinsokuGt(o kinsokuF32) bool          { return c > o }
func (c kinsokuF32) KinsokuAtLimit(limit kinsokuF32) bool { return c >= limit }
func (c kinsokuF32) KinsokuReachesLimit(step, limit kinsokuF32) bool {
	return c+step >= limit
}

// kinsokuUnitKind 对应 UnitKind。
type kinsokuUnitKind uint8

const (
	kinsokuNormal kinsokuUnitKind = iota
	kinsokuStartForbidden
	kinsokuEndForbidden
	kinsokuHardReset
)

// kinsokuUnit 是排版流里的一个字符单元。
type kinsokuUnit[C any] struct {
	Offset  int
	Advance C
	Kind    kinsokuUnitKind
}

// kinsokuBreakPlan 记录必须在该字节偏移之前自动换行的位置（有序，按扫描顺序消费）。
type kinsokuBreakPlan struct {
	offsets []int
	cursor  int
}

// take 若 offset 正好是下一个计划换行点则消费并返回 true。
func (p *kinsokuBreakPlan) take(offset int) bool {
	if p.cursor < len(p.offsets) && p.offsets[p.cursor] == offset {
		p.cursor++
		return true
	}
	return false
}

func kinsokuSaturatingAdd(a, b uint32) uint32 {
	if a > ^uint32(0)-b {
		return ^uint32(0)
	}
	return a + b
}

// kinsokuPlanBreaks 是 plan_breaks 的逐行移植。
func kinsokuPlanBreaks[C kinsokuCursor[C]](units []kinsokuUnit[C], startX, areaX, limit C, maxHang uint32) kinsokuBreakPlan {
	var offsets []int
	x := startX
	var line []kinsokuUnit[C]
	lineHasPrior := startX.KinsokuGt(areaX)
	var hung uint32
	i := 0
	for i < len(units) {
		unit := units[i]
		if unit.Kind == kinsokuHardReset {
			x = areaX
			line = line[:0]
			lineHasPrior = false
			hung = 0
			i++
			continue
		}

		// 1. 行尾禁则：本行已有非开头内容且仍未到 limit 时，若连续的开引号/括号
		//    会让下一个单元到达或越过 limit，则整串开括号一起换到下一行。
		if unit.Kind == kinsokuEndForbidden &&
			(lineHasPrior || kinsokuLineHasNonEnd(line)) &&
			!x.KinsokuAtLimit(limit) {
			j := i
			endX := x
			reaches := false
			for j < len(units) && units[j].Kind == kinsokuEndForbidden {
				if endX.KinsokuReachesLimit(units[j].Advance, limit) {
					reaches = true
				}
				endX = endX.KinsokuAdd(units[j].Advance)
				j++
			}
			if reaches && j < len(units) && units[j].Kind != kinsokuHardReset {
				offsets = append(offsets, unit.Offset)
				x = areaX
				line = line[:0]
				lineHasPrior = false
				hung = 0
			}
		}

		// 2. 到达/越过 limit：悬挂、推出换行或普通换行。
		if x.KinsokuAtLimit(limit) {
			if unit.Kind == kinsokuStartForbidden {
				runLen := uint32(0)
				for i+int(runLen) < len(units) && units[i+int(runLen)].Kind == kinsokuStartForbidden {
					runLen++
				}
				if kinsokuSaturatingAdd(hung, runLen) <= maxHang {
					hung++
					line = append(line, unit)
					x = x.KinsokuAdd(unit.Advance)
					i++
					continue
				}
				// 连续收尾标点超过悬挂上限：把锚点单元连同两侧标点推到下一行。
				cut := len(line)
				for cut > 0 && line[cut-1].Kind == kinsokuStartForbidden {
					cut--
				}
				hasAnchor := cut > 0
				if hasAnchor {
					cut--
					for cut > 0 && line[cut-1].Kind == kinsokuEndForbidden {
						cut--
					}
				}
				if hasAnchor && (cut > 0 || lineHasPrior) {
					pushed := append([]kinsokuUnit[C](nil), line[cut:]...)
					offsets = append(offsets, pushed[0].Offset)
					line = pushed
					lineHasPrior = false
					x = areaX
					for _, item := range line {
						x = x.KinsokuAdd(item.Advance)
					}
					hung = 0
					// 在新行上重新评估 unit：lineHasPrior 为 false 且 line 形如
					// EndForbidden* Anchor StartForbidden*，不会无限循环。
					continue
				}
			}
			offsets = append(offsets, unit.Offset)
			x = areaX
			line = line[:0]
			lineHasPrior = false
			hung = 0
		}

		line = append(line, unit)
		x = x.KinsokuAdd(unit.Advance)
		i++
	}
	return kinsokuBreakPlan{offsets: offsets}
}

func kinsokuLineHasNonEnd[C any](line []kinsokuUnit[C]) bool {
	for _, u := range line {
		if u.Kind != kinsokuEndForbidden {
			return true
		}
	}
	return false
}

// kinsokuScanOptions 对应 kinsoku::ScanOptions。
type kinsokuScanOptions struct {
	Encoding              encKind
	Rules                 *LineBreakRules
	AtomicRuby            bool
	LiteralEscapes        bool
	ClearResetsX          bool
	StopOnUnknownEscape   bool
	UncheckedPairs        bool
	RejectRubyWithRules   bool
	AuxiliaryEscapeBounds bool
	UnknownEscapeErr      string
}

// kinsokuClassifyWide 对应 classify_wide：把宽字符归入普通/行首禁/行尾禁。
func kinsokuClassifyWide(enc encKind, rules *LineBreakRules, code uint16, prev *uint16) (kinsokuUnitKind, error) {
	ruleKind := uint8(0)
	if rules != nil {
		k, err := measureLineBreakKind(enc, rules, code)
		if err != nil {
			return kinsokuNormal, err
		}
		ruleKind = k
	}
	if kinsokuIsLineStartForbidden(enc, code) ||
		ruleKind == 1 ||
		(ruleKind == 2 && prev != nil && *prev == code) {
		return kinsokuStartForbidden, nil
	}
	if kinsokuIsLineEndForbidden(enc, code) {
		return kinsokuEndForbidden, nil
	}
	return kinsokuNormal, nil
}

// kinsokuPlanTextBreaks 是 plan_text_breaks 的逐行移植：扫描编码文本，生成换行计划。
// advance 返回一个字形在水平方向上的步进。
func kinsokuPlanTextBreaks[C kinsokuCursor[C]](bytes []byte, options kinsokuScanOptions, startX, areaX, limit C, advance func(code uint16, isWide, inRuby bool) (C, error)) (kinsokuBreakPlan, error) {
	encoding := options.Encoding
	var units []kinsokuUnit[C]
	var prev *uint16
	i := 0
scan:
	for i < len(bytes) && bytes[i] != 0 {
		first := bytes[i]
		if first == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			if options.LiteralEscapes && (next == '"' || next == '%' || next == '@' || next == '{' || next == '}') {
				code := uint16(next)
				if next == '@' {
					code = '\\'
				}
				step, err := advance(code, false, false)
				if err != nil {
					return kinsokuBreakPlan{}, err
				}
				units = append(units, kinsokuUnit[C]{Offset: i, Advance: step, Kind: kinsokuNormal})
				c := code
				prev = &c
				i += 2
				continue
			}
			switch next {
			case 'n':
				if options.AuxiliaryEscapeBounds && i+2 > len(bytes) {
					return kinsokuBreakPlan{}, fmt.Errorf("auxiliary text escape reads past the terminator")
				}
				units = append(units, kinsokuUnit[C]{Offset: i, Kind: kinsokuHardReset})
				prev = nil
				i += 2
			case 'c':
				if options.AuxiliaryEscapeBounds && i+2 > len(bytes) {
					return kinsokuBreakPlan{}, fmt.Errorf("auxiliary text escape reads past the terminator")
				}
				if options.ClearResetsX {
					units = append(units, kinsokuUnit[C]{Offset: i, Kind: kinsokuHardReset})
					prev = nil
				}
				i += 2
			case 't':
				if options.AuxiliaryEscapeBounds && i+2 > len(bytes) {
					return kinsokuBreakPlan{}, fmt.Errorf("auxiliary text escape reads past the terminator")
				}
				i += 2
			case 'w':
				if options.AuxiliaryEscapeBounds {
					if i+3 > len(bytes) {
						return kinsokuBreakPlan{}, fmt.Errorf("auxiliary text escape reads past the terminator")
					}
					i += 3
				} else {
					n, _, err := msgEscapeW(bytes, i)
					if err != nil {
						return kinsokuBreakPlan{}, err
					}
					i += n
				}
			default:
				if options.StopOnUnknownEscape {
					break scan
				}
				return kinsokuBreakPlan{}, fmt.Errorf("%s", options.UnknownEscapeErr)
			}
			continue
		}

		if first == '{' {
			if options.RejectRubyWithRules && options.Rules != nil {
				return kinsokuBreakPlan{}, fmt.Errorf("direct ruby groups under line-break rules are not modeled")
			}
			groupOffset := i
			if options.AtomicRuby {
				group, err := msgParseGroup(encoding, bytes, i+1)
				if err != nil {
					return kinsokuBreakPlan{}, err
				}
				var zero C
				total := zero.KinsokuZero()
				for _, item := range group.Base {
					if item < 0 {
						continue
					}
					step, err := advance(uint16(item), true, true)
					if err != nil {
						return kinsokuBreakPlan{}, err
					}
					total = total.KinsokuAdd(step)
				}
				units = append(units, kinsokuUnit[C]{Offset: groupOffset, Advance: total, Kind: kinsokuNormal})
				c := uint16(0)
				prev = &c
				i = group.End
			} else {
				// 逐宽基字折行（place / AuxiliaryText::layout）。
				i++
				for {
					b := byte(0)
					if i < len(bytes) {
						b = bytes[i]
					}
					if b == 0 {
						return kinsokuBreakPlan{}, fmt.Errorf("ruby base is missing its slash")
					}
					var code uint16
					var n int
					var ok bool
					var err error
					if options.UncheckedPairs {
						code, n, ok, err = kinsokuWideAtUnchecked(encoding, bytes, i)
					} else {
						code, n, ok, err = kinsokuWideAt(encoding, bytes, i, "truncated double-byte message character")
					}
					if err != nil {
						return kinsokuBreakPlan{}, err
					}
					if ok {
						kind, err := kinsokuClassifyWide(encoding, options.Rules, code, prev)
						if err != nil {
							return kinsokuBreakPlan{}, err
						}
						step, err := advance(code, true, true)
						if err != nil {
							return kinsokuBreakPlan{}, err
						}
						units = append(units, kinsokuUnit[C]{Offset: i, Advance: step, Kind: kind})
						c := code
						prev = &c
						i += n
					} else {
						i++
						if b == '/' {
							break
						}
					}
				}
				for {
					b := byte(0)
					if i < len(bytes) {
						b = bytes[i]
					}
					if b == 0 {
						return kinsokuBreakPlan{}, fmt.Errorf("ruby annotation is missing its closing brace")
					}
					var n int
					var ok bool
					var err error
					if options.UncheckedPairs {
						_, n, ok, err = kinsokuWideAtUnchecked(encoding, bytes, i)
					} else {
						_, n, ok, err = kinsokuWideAt(encoding, bytes, i, "truncated double-byte message character")
					}
					if err != nil {
						return kinsokuBreakPlan{}, err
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
			}
			continue
		}

		// 普通字符。
		var code uint16
		var n int
		var ok bool
		var err error
		if options.UncheckedPairs {
			code, n, ok, err = kinsokuWideAtUnchecked(encoding, bytes, i)
		} else {
			code, n, ok, err = kinsokuWideAt(encoding, bytes, i, "truncated double-byte message character")
		}
		if err != nil {
			return kinsokuBreakPlan{}, err
		}
		if ok {
			kind, err := kinsokuClassifyWide(encoding, options.Rules, code, prev)
			if err != nil {
				return kinsokuBreakPlan{}, err
			}
			step, err := advance(code, true, false)
			if err != nil {
				return kinsokuBreakPlan{}, err
			}
			units = append(units, kinsokuUnit[C]{Offset: i, Advance: step, Kind: kind})
			c := code
			prev = &c
			i += n
		} else {
			code = uint16(int16(int8(first)))
			step, err := advance(code, false, false)
			if err != nil {
				return kinsokuBreakPlan{}, err
			}
			units = append(units, kinsokuUnit[C]{Offset: i, Advance: step, Kind: kinsokuNormal})
			c := code
			prev = &c
			i++
		}
	}

	maxHang := uint32(1)
	if options.Rules != nil {
		maxHang = uint32(options.Rules.MaxOverflow)
	}
	return kinsokuPlanBreaks[C](units, startX, areaX, limit, maxHang), nil
}

// kinsokuHang 是"可悬挂的行首禁则标点"的 UTF-8 rune 投影：Rust 在
// classify_wide 里按编码逐码位判定 StartForbidden，font_cells 的 UTF-8 路径需要
// 一个可查的 rune 集（GBK/CP932 由各自的码表判定，不用这个集）。悬挂语义见
// plan_breaks：行尾最多挂 max_hang 个，超出则把前一个锚点一起推到下一行。
var kinsokuHang = map[rune]bool{
	'、': true, '。': true, '，': true, '．': true, '・': true, '：': true, '；': true,
	'？': true, '！': true, '゛': true, '゜': true, 'ヽ': true, 'ヾ': true, 'ゝ': true, 'ゞ': true,
	'々': true, 'ー': true, '〜': true, '…': true, '‥': true, '―': true, '‐': true, '–': true,
	'）': true, '］': true, '｝': true, '〕': true, '〉': true, '》': true, '」': true, '』': true,
	'】': true, '〙': true, '〗': true, '〟': true, '”': true, '’': true, '｠': true, '»': true,
	'ぁ': true, 'ぃ': true, 'ぅ': true, 'ぇ': true, 'ぉ': true, 'っ': true, 'ゃ': true, 'ゅ': true,
	'ょ': true, 'ゎ': true, 'ァ': true, 'ィ': true, 'ゥ': true, 'ェ': true, 'ォ': true, 'ッ': true,
	'ャ': true, 'ュ': true, 'ョ': true, 'ヵ': true, 'ヶ': true,
	')': true, ']': true, '}': true, '>': true, ',': true, '.': true, ':': true, ';': true,
	'!': true, '?': true, '"': true, '\'': true,
}
