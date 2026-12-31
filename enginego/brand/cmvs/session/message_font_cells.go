// 对应 Rust render/message/font_cells.rs（字体单元 / font-cell 文字语义）。
//
// 实现范围：编码遍历（Shift-JIS / GBK / UTF-8）、ruby 组解析、禁则折行计划、
// TextObject 的追加/放置/像素测量，以及辅助文本（AuxiliaryText）的 font-cell
// 排版、测量与分派入口。
//
// 与其它 Go 文件的边界：
//   - auxText2 定义在 message_auxiliary.go（本文件只加方法）；
//   - CVNS 窗口/消息宿主在 message_cvns.go，本文件不碰窗口表；
//   - 既有 message.go 的 glyphRun/layoutAppend 是旧 CMVS 路径，本文件用独立的
//     fontCellText/fontCellGlyph 保留 Rust 的完整字形字段（颜色对、渐变、描边、
//     逐字延迟、揭示参数），最后经 fontCellTextRuns 转成宿主 TextRun 绘制。
//
// 约定：本文件全部导出/未导出符号统一加 fontCell 前缀，避免与并行的移植文件冲突。
package session

import (
	"fmt"
	"math"
	"unicode/utf8"

	"kizuna/enginego/core"
)

// ---------------- 文本编码 ----------------

// fontCellEncoding 对应 Rust 的 TextEncoding。
type fontCellEncoding int

const (
	fontCellCP932 fontCellEncoding = iota
	fontCellGBK
	fontCellUTF8
)

// fontCellEncodingOf 复用 message.go 的 detectEnc 结果。
func fontCellEncodingOf(enc encKind) fontCellEncoding {
	switch enc {
	case encUTF8:
		return fontCellUTF8
	case encGBK:
		return fontCellGBK
	default:
		return fontCellCP932
	}
}

// fontCellDetectEncoding 与全仓 detect 相同的打分策略。
func fontCellDetectEncoding(b []byte) fontCellEncoding {
	return fontCellEncodingOf(detectEnc(b))
}

func fontCellIsSjisLead(b byte) bool {
	return (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc)
}

func fontCellIsGBKLead(b byte) bool { return b >= 0x81 && b <= 0xfe }

func fontCellIsGBKTrail(b byte) bool {
	return (b >= 0x40 && b <= 0x7e) || (b >= 0x80 && b <= 0xfe)
}

// isWideCode 判断一个 16 位字符码是否代表双字节全角字符。
// 单字节字符在 Rust 里按 i8 符号扩展到 16 位（例如 0x82 -> 0xff82），
// 所以高字节为 0xff 时一定不是全角。
func (e fontCellEncoding) isWideCode(code uint16) bool {
	switch e {
	case fontCellUTF8:
		return code >= 0x80
	case fontCellGBK:
		return fontCellIsGBKLead(byte(code >> 8))
	default:
		return fontCellIsSjisLead(byte(code >> 8))
	}
}

// usesExtendedKinsoku：Shift-JIS 沿用原版固定的 4 个禁则码，GBK/UTF-8 走扩展 CJK 规划。
func (e fontCellEncoding) usesExtendedKinsoku() bool { return e != fontCellCP932 }

// voicedMark 对应 TextEncoding::voiced_mark：Shift-JIS 的浊点 0x814a；
// GBK 仍保留这个固定立即数；UTF-8 是 U+309B。
func (e fontCellEncoding) voicedMark() uint16 {
	if e == fontCellUTF8 {
		return 0x309b
	}
	return 0x814a
}

// middleDot 对应 TextEncoding::middle_dot（比例 ruby 的居中点）。
func (e fontCellEncoding) middleDot() uint16 {
	switch e {
	case fontCellUTF8:
		return 0x30fb
	case fontCellGBK:
		return 0xa1a4
	default:
		return 0x8145
	}
}

// noBreakCodes 对应 TextEncoding::no_break_codes。
// Shift-JIS 是原版固定的四个码（、。っゃ 的 SJIS 码）；GBK 用全角标点区；
// UTF-8 由既有 kinsokuHang 的 rune 集转换。
func (e fontCellEncoding) noBreakCodes() map[uint16]bool {
	switch e {
	case fontCellCP932:
		return map[uint16]bool{0x8141: true, 0x8142: true, 0x8176: true, 0x8178: true}
	case fontCellGBK:
		out := make(map[uint16]bool, 10)
		// GBK 全角标点 0xA1A2.. 起步的一段（、。· 等）。
		for c := uint16(0xa1a2); c <= 0xa1aa; c++ {
			out[c] = true
		}
		return out
	default:
		out := make(map[uint16]bool, len(kinsokuHang))
		for r := range kinsokuHang {
			if r <= 0xffff {
				out[uint16(r)] = true
			}
		}
		return out
	}
}

// wideAt 对应 Rust 的 wide_at：返回 (code, len, wide, err)。
// wide=false 表示单字节（code 已符号扩展）。
func (e fontCellEncoding) wideAt(bytes []byte, i int, errMsg string) (code uint16, length int, wide bool, err error) {
	if i >= len(bytes) {
		return 0, 0, false, fmt.Errorf("%s", errMsg)
	}
	b := bytes[i]
	switch e {
	case fontCellUTF8:
		r, n := utf8.DecodeRune(bytes[i:])
		if r == utf8.RuneError && n <= 1 {
			return 0, 0, false, fmt.Errorf("%s", errMsg)
		}
		if r > 0xffff {
			return 0, 0, false, fmt.Errorf("%s", errMsg)
		}
		return uint16(r), n, n > 1, nil
	case fontCellGBK:
		if fontCellIsGBKLead(b) {
			if i+1 >= len(bytes) || bytes[i+1] == 0 {
				return 0, 0, false, fmt.Errorf("%s", errMsg)
			}
			return uint16(b)<<8 | uint16(bytes[i+1]), 2, true, nil
		}
		return uint16(int16(int8(b))), 1, false, nil
	default:
		if fontCellIsSjisLead(b) {
			if i+1 >= len(bytes) || bytes[i+1] == 0 {
				return 0, 0, false, fmt.Errorf("%s", errMsg)
			}
			return uint16(b)<<8 | uint16(bytes[i+1]), 2, true, nil
		}
		return uint16(int16(int8(b))), 1, false, nil
	}
}

// wideAtUnchecked 对应 unchecked_pairs=true 的扫描：不检查下一字节是否终止符。
// wide=false 表示单字节。
func (e fontCellEncoding) wideAtUnchecked(text []byte, i int) (code uint16, length int, wide bool, err error) {
	if i >= len(text) {
		return 0, 0, false, nil
	}
	b := text[i]
	switch e {
	case fontCellUTF8:
		r, n := utf8.DecodeRune(text[i:])
		if r == utf8.RuneError && n <= 1 {
			return 0, 0, false, nil
		}
		if r > 0xffff {
			return 0, 0, false, fmt.Errorf("UTF-8 character outside the BMP")
		}
		if n == 1 {
			return 0, 0, false, nil
		}
		return uint16(r), n, true, nil
	case fontCellGBK:
		if fontCellIsGBKLead(b) && i+1 < len(text) {
			return uint16(b)<<8 | uint16(text[i+1]), 2, true, nil
		}
		return 0, 0, false, nil
	default:
		if fontCellIsSjisLead(b) && i+1 < len(text) {
			return uint16(b)<<8 | uint16(text[i+1]), 2, true, nil
		}
		return 0, 0, false, nil
	}
}

// ---------------- 字形与文本对象 ----------------

// fontCellText 对应 Rust TextObject 的完整可排版字段。
// glyphs 用 fontCellGlyph 保留 RecordedGlyph 的全部字段，便于揭示动画。
type fontCellText struct {
	Face            []byte
	Bold            bool
	RevisionAlpha   bool
	ScaleBits       uint32
	LogicalSize     [2]int32
	Position        [2]int32
	Area            [4]int32
	Cursor          [2]int32
	RubyLines       [32]uint32
	LayoutScratch   [2]uint32
	Glyphs          []fontCellGlyph
	GlyphSize       int32
	Spacing         [2]int32
	Color           uint32
	DecorationColor uint32
	OutlineMode     uint32
	GlyphParameter  uint32
	Decoration      uint32
	Reveal          [2]int32
	CharDelay       int32
	Layer           int32
	Visible         bool
	Ruby            bool
	RubyEveryLine   bool
	RubySize        int32
	RubySpacing     int32
	LineBreak       *fontCellLineBreakRules
	GlyphCapacity   uint32
}

// fontCellGlyph 对应 RecordedGlyph：一个待宿主绘制的字形记录。
type fontCellGlyph struct {
	Face          []byte
	Bold          bool
	RevisionAlpha bool
	Code          uint16
	Position      [2]int32
	Size          uint32
	Colors        [2]uint32
	Gradient      uint32
	Outline       [2]uint32
	DelayMS       uint32
	ElapsedMS     uint32
	DurationMS    uint32
	Active        bool
	Shown         bool
	Opacity       uint32
	RevealMode    uint32
	RevealWidth   uint32
}

// fontCellNewText 建一个与 Rust TextObject::default 对齐的文本对象。
func fontCellNewText(defaultFace []byte, screen [2]int32) *fontCellText {
	return &fontCellText{
		Face:            append([]byte{}, defaultFace...),
		LogicalSize:     screen,
		Color:           0xffffff,
		DecorationColor: 0xffffff,
		OutlineMode:     2,
		CharDelay:       30,
		Layer:           1,
		Visible:         true,
		RubySize:        12,
		GlyphCapacity:   4096,
		ScaleBits:       float32bits(1),
	}
}

// fontCellLineBreakRules 对应 Rust LineBreakRules（主机可选的禁则规则集）。
type fontCellLineBreakRules struct {
	MaxOverflow int32
	Hanging     []byte
	Inseparable []byte
}

// ---------------- 设置与度量接口 ----------------

// fontCellSettings 对应宿主 TextOutputSettings 中排版用到的字段。
type fontCellSettings struct {
	Speed   uint32
	Outline uint32
}

// fontCellMetrics 对应 Rust GlyphMetrics trait（由宿主字体后端实现）。
type fontCellMetrics interface {
	AdvanceWidth(face []byte, code uint16, size uint32, bold bool) (uint32, error)
	StyledInkWidth(face []byte, code uint16, size uint32, bold bool) (uint32, error)
	InkWidth(face []byte, code uint16, size uint32) (uint32, error)
}

// ---------------- ruby 组解析 ----------------

// fontCellGroup 对应 output.rs 的 Group：base/ruby 均为 Option<u16> 序列，
// 这里用 -1 表示 None（单字节字符）。
type fontCellGroup struct {
	Base        []int32
	BaseOffsets []int
	Ruby        []int32
	End         int
}

func fontCellParseGroup(enc fontCellEncoding, bytes []byte, i int) (fontCellGroup, error) {
	var g fontCellGroup
	inRuby := false
	for i < len(bytes) && bytes[i] != 0 {
		b := bytes[i]
		if !inRuby && b == '/' {
			inRuby = true
			i++
			continue
		}
		if b == '}' {
			g.End = i + 1
			return g, nil
		}
		code, n, wide, err := enc.wideAtUnchecked(bytes, i)
		if err != nil {
			return g, err
		}
		if wide {
			if inRuby {
				g.Ruby = append(g.Ruby, int32(code))
			} else {
				g.Base = append(g.Base, int32(code))
				g.BaseOffsets = append(g.BaseOffsets, i)
			}
			i += n
			continue
		}
		if inRuby {
			g.Ruby = append(g.Ruby, -1)
		} else {
			g.Base = append(g.Base, -1)
			g.BaseOffsets = append(g.BaseOffsets, i)
		}
		i++
	}
	return g, fmt.Errorf("unterminated ruby group")
}

// fontCellEscapeW 解析 `\w` 选择子：'c' 立即显示、's' 恢复逐字；无选择子时长 2。
func fontCellEscapeW(bytes []byte, i int) (length int, selector *bool, err error) {
	if i+1 >= len(bytes) || bytes[i+1] != 'w' {
		return 0, nil, fmt.Errorf("text escape that does not advance in the original")
	}
	if i+2 < len(bytes) {
		switch bytes[i+2] {
		case 'c':
			v := true
			return 3, &v, nil
		case 's':
			v := false
			return 3, &v, nil
		}
	}
	return 2, nil, nil
}

// ---------------- 禁则折行计划 ----------------

// fontCellScanOptions 对应 kinsoku.rs 的 ScanOptions 中被本移植用到的字段。
type fontCellScanOptions struct {
	Encoding              fontCellEncoding
	Rules                 *fontCellLineBreakRules
	AtomicRuby            bool
	LiteralEscapes        bool
	ClearResetsX          bool
	StopOnUnknownEscape   bool
	UncheckedPairs        bool
	RejectRubyWithRules   bool
	AuxiliaryEscapeBounds bool
	UnknownEscapeErr      string
}

// fontCellBreakPlan 是预先算好的折行点集合；take 消费一个位置。
type fontCellBreakPlan struct {
	wraps map[int]bool
}

func (p *fontCellBreakPlan) take(offset int) bool {
	if p == nil {
		return false
	}
	v := p.wraps[offset]
	delete(p.wraps, offset)
	return v
}

// fontCellCoord 覆盖两套坐标口径：正文排版用 u32，辅助文本用 f32
// （与 Rust 的泛型 plan_text_breaks 对应）。
type fontCellCoord interface {
	~uint32 | ~float32
}

// fontCellPlanTextBreaks 预扫描一段文本，按编码与禁则规则标记需要在哪个
// token 前换行。advance 回调给出每个字符的步进（含字距）。
func fontCellPlanTextBreaks[T fontCellCoord](
	bytes []byte,
	opt fontCellScanOptions,
	startX, areaX, limit T,
	advance func(code uint16, isWide, inRuby bool) (T, error),
) (*fontCellBreakPlan, error) {
	plan := &fontCellBreakPlan{wraps: make(map[int]bool)}
	x := startX
	hanging := opt.Encoding.noBreakCodes()
	var rules *fontCellLineBreakRules
	if opt.Rules != nil {
		rules = opt.Rules
	}
	overflow := int32(0)
	prev := uint16(0)
	decide := func(token int, code uint16) bool {
		if x < limit {
			prev = code
			return false
		}
		if rules == nil && !hanging[code] {
			return true
		}
		if hanging[code] {
			overflow++
			max := int32(0)
			if rules != nil {
				max = rules.MaxOverflow
			}
			if overflow <= max {
				return false
			}
		}
		if rules != nil {
			kind := fontCellLineBreakKind(opt.Encoding, rules, code)
			if kind == 1 || (kind == 2 && prev == code) {
				overflow++
				if overflow <= rules.MaxOverflow {
					return false
				}
			}
		}
		plan.wraps[token] = true
		return true
	}
	reset := func() {
		x = areaX
		overflow = 0
		prev = 0
	}
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		token := i
		b := bytes[i]
		if b == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			if opt.LiteralEscapes {
				if next == 'w' && i+2 < len(bytes) {
					i += 3
				} else {
					i += 2
				}
				if opt.AuxiliaryEscapeBounds && i > len(bytes) {
					return nil, fmt.Errorf("%s", opt.UnknownEscapeErr)
				}
				continue
			}
			switch next {
			case 'n':
				x = areaX
				i += 2
			case 'c':
				if opt.ClearResetsX {
					x = areaX
				}
				i += 2
			case 'w':
				if i+2 < len(bytes) {
					i += 3
				} else {
					i += 2
				}
			default:
				if opt.StopOnUnknownEscape {
					return plan, nil
				}
				return nil, fmt.Errorf("%s", opt.UnknownEscapeErr)
			}
			continue
		}
		if b == '{' {
			if opt.RejectRubyWithRules && rules != nil {
				return nil, fmt.Errorf("ruby groups under line-break rules are not modeled")
			}
			group, err := fontCellParseGroup(opt.Encoding, bytes, i)
			if err != nil {
				return nil, err
			}
			if opt.AtomicRuby {
				if decide(token, 0) {
					reset()
				}
			}
			j := i + 1
			for _, item := range group.Base {
				if item < 0 {
					j++
					continue
				}
				if !opt.AtomicRuby {
					if decide(j, uint16(item)) {
						reset()
					}
				}
				adv, aerr := advance(uint16(item), true, false)
				if aerr != nil {
					return nil, aerr
				}
				x += adv
				j += 2
			}
			i = group.End
			continue
		}
		var code uint16
		var length int
		var wide bool
		var err error
		if opt.UncheckedPairs {
			code, length, wide, err = opt.Encoding.wideAtUnchecked(bytes, i)
		} else {
			code, length, wide, err = opt.Encoding.wideAt(bytes, i, opt.UnknownEscapeErr)
		}
		if err != nil {
			return nil, err
		}
		if !wide {
			code = uint16(int16(int8(b)))
			length = 1
		}
		if decide(token, code) {
			reset()
		}
		adv, aerr := advance(code, wide, false)
		if aerr != nil {
			return nil, aerr
		}
		x += adv
		i += length
	}
	return plan, nil
}

// ---------------- 输出辅助 ----------------

// fontCellLineEnd 对应 output.rs 的 line_end：区域右界减去一个字形步进。
func fontCellLineEnd(t *fontCellText) uint32 {
	return uint32(t.Area[0] + t.Area[2] - (t.GlyphSize + t.Spacing[0]))
}

// fontCellNewLine 对应 output.rs 的 new_line：行号 +1（32 行上限），x 回区域原点，
// y 下移一行，带 ruby 的行再预留注音高度。
func fontCellNewLine(t *fontCellText, line *uint32, x, y *uint32) error {
	*line = *line + 1
	if *line >= 32 {
		return fmt.Errorf("text exceeds the 32 cleared ruby-line flags")
	}
	*x = uint32(t.Area[0])
	*y += uint32(t.GlyphSize) + uint32(t.Spacing[1])
	if t.Ruby && (t.RubyLines[*line] != 0 || t.RubyEveryLine) {
		*y += uint32(t.RubySize)
	}
	return nil
}

// fontCellRubyLayout 数出哪些行有 ruby 组（对应 cvns 的 layout_line_count 标记部分）。
func fontCellRubyLayout(enc fontCellEncoding, t *fontCellText, bytes []byte) ([32]uint32, error) {
	var lines [32]uint32
	line := 0
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		switch bytes[i] {
		case '\\':
			if i+1 < len(bytes) && bytes[i+1] == 'n' {
				line++
				if line >= 32 {
					line = 31
				}
				i += 2
			} else if i+1 < len(bytes) && bytes[i+1] == 'w' {
				i += 3
			} else {
				i += 2
			}
		case '{':
			if line < 32 {
				lines[line] = 1
			}
			_, end, err := fontCellSkipRubyGroup(enc, bytes, i+1)
			if err != nil {
				return lines, err
			}
			i = end
		default:
			code, n, wide, err := enc.wideAtUnchecked(bytes, i)
			_ = code
			if err != nil {
				return lines, err
			}
			if !wide {
				n = 1
			}
			if n <= 0 {
				n = 1
			}
			i += n
		}
	}
	return lines, nil
}

// fontCellSkipRubyGroup 从 '{' 之后扫到组尾 '}' 之后。
func fontCellSkipRubyGroup(enc fontCellEncoding, bytes []byte, i int) (start, end int, err error) {
	start = i
	for i < len(bytes) && bytes[i] != 0 {
		if bytes[i] == '}' {
			return start, i + 1, nil
		}
		_, n, wide, err := enc.wideAtUnchecked(bytes, i)
		if err != nil {
			return start, i, err
		}
		if !wide {
			n = 1
		}
		if n <= 0 {
			n = 1
		}
		i += n
	}
	return start, i, fmt.Errorf("unterminated ruby group")
}

// fontCellLineBreakKind 对应 measure.rs 的 line_break_kind：1=可挂行尾，2=不可分。
func fontCellLineBreakKind(enc fontCellEncoding, rules *fontCellLineBreakRules, code uint16) int {
	if rules == nil {
		return 0
	}
	for _, c := range fontCellRuleCodes(enc, rules.Hanging) {
		if c == code {
			return 1
		}
	}
	for _, c := range fontCellRuleCodes(enc, rules.Inseparable) {
		if c == code {
			return 2
		}
	}
	return 0
}

// fontCellRuleCodes 把规则字节串按编码拆成字符码表。
func fontCellRuleCodes(enc fontCellEncoding, raw []byte) []uint16 {
	var out []uint16
	for i := 0; i < len(raw) && raw[i] != 0; {
		code, n, wide, err := enc.wideAtUnchecked(raw, i)
		if err != nil || n <= 0 {
			break
		}
		if wide {
			out = append(out, code)
			i += n
			continue
		}
		out = append(out, uint16(int16(int8(raw[i]))))
		i++
	}
	return out
}

// fontCellWraps 对应 output.rs 的 wraps（非计划路径）。
func fontCellWraps(enc fontCellEncoding, t *fontCellText, code uint16, x, limit uint32) (bool, error) {
	if t.LineBreak == nil {
		return x >= limit, nil
	}
	if x < limit {
		t.LayoutScratch[1] = uint32(code)
		return false, nil
	}
	kind := fontCellLineBreakKind(enc, t.LineBreak, code)
	if kind == 1 || (kind == 2 && t.LayoutScratch[1] == uint32(code)) {
		t.LayoutScratch[0]++
		return uint32(t.LineBreak.MaxOverflow) < t.LayoutScratch[0], nil
	}
	return true, nil
}

// fontCellApplyPlannedWrap 对应 output.rs 的 apply_planned_wrap。
func fontCellApplyPlannedWrap(t *fontCellText, plan *fontCellBreakPlan, offset int, code uint16, x, limit uint32) bool {
	wrapped := plan.take(offset)
	if !wrapped && t.LineBreak != nil {
		if x < limit {
			t.LayoutScratch[1] = uint32(code)
		} else {
			t.LayoutScratch[0]++
		}
	}
	return wrapped
}

// fontCellPush 追加一个字形记录，返回其下标（对应 output.rs 的 push）。
func fontCellPush(t *fontCellText, code uint16, pos [2]uint32, size, outline uint32) int {
	gradient := uint32(0)
	if t.Decoration >= 1 && t.Decoration <= 3 {
		gradient = t.Decoration
	}
	t.Glyphs = append(t.Glyphs, fontCellGlyph{
		Face:          append([]byte{}, t.Face...),
		Bold:          t.Bold,
		RevisionAlpha: t.RevisionAlpha,
		Code:          code,
		Position:      [2]int32{int32(pos[0]), int32(pos[1])},
		Size:          size,
		Colors:        [2]uint32{t.Color, t.DecorationColor},
		Gradient:      gradient,
		Outline:       [2]uint32{outline, t.DecorationColor},
	})
	return len(t.Glyphs) - 1
}

// fontCellRetime 给刚压入的字形分配揭示延迟；instant 时立即显示并清零延迟。
func fontCellRetime(t *fontCellText, last int, delay *uint32, interval uint32, instant bool, settings fontCellSettings) error {
	if last < 0 || last >= len(t.Glyphs) {
		return nil
	}
	g := &t.Glyphs[last]
	if instant {
		g.DelayMS = 0
		g.Active = false
		g.Shown = true
		g.Opacity = 255
		g.RevealWidth = g.Size + 4
		return nil
	}
	g.DelayMS = *delay
	g.Active = interval > 0
	g.Shown = g.DelayMS == 0
	g.Opacity = 255
	g.RevealWidth = g.Size + 4
	*delay = fontCellSaturatingAdd(*delay, interval)
	return nil
}

func fontCellSaturatingAdd(a, b uint32) uint32 {
	sum := a + b
	if sum < a {
		return ^uint32(0)
	}
	return sum
}

func fontCellFloat32FromBits(v uint32) float32 { return math.Float32frombits(v) }

// fontCellAdvance 推进揭示动画（对应 TextObject 的逐帧推进）。
func fontCellAdvance(t *fontCellText, delta uint32) {
	for i := range t.Glyphs {
		g := &t.Glyphs[i]
		if !g.Active {
			continue
		}
		g.ElapsedMS += delta
		if g.ElapsedMS >= g.DelayMS {
			g.Shown = true
		}
		if g.ElapsedMS >= g.DelayMS+g.DurationMS {
			g.Active = false
			g.Shown = true
			g.Opacity = 255
			g.RevealWidth = g.Size + 4
			continue
		}
		if g.DurationMS > 0 && g.ElapsedMS > g.DelayMS {
			p := g.ElapsedMS - g.DelayMS
			switch g.RevealMode {
			case 1:
				g.Opacity = p * 255 / g.DurationMS
			case 2:
				g.RevealWidth = p * (g.Size + 4) / g.DurationMS
			}
		}
	}
}

// fontCellFinishReveal 立即完成全部揭示（跳过/点击时）。
func fontCellFinishReveal(t *fontCellText) {
	for i := range t.Glyphs {
		g := &t.Glyphs[i]
		g.Active = false
		g.Shown = true
		g.DelayMS = 0
		g.Opacity = 255
		g.RevealWidth = g.Size + 4
	}
}

// fontCellOutputWidth：比例模式下必须由宿主提供度量，否则返回原版等宽步进。
func fontCellOutputWidth(t *fontCellText, code uint16, size uint32, proportional bool, metrics fontCellMetrics) (uint32, error) {
	if proportional {
		if metrics == nil {
			return 0, fmt.Errorf("proportional text requires a font metrics backend")
		}
		return metrics.AdvanceWidth(t.Face, code, size, t.Bold)
	}
	return size, nil
}

// ---------------- append（逐字输出） ----------------

func fontCellAppend(
	enc fontCellEncoding,
	t *fontCellText,
	bytes []byte,
	skip bool,
	settings fontCellSettings,
	proportional bool,
	metrics fontCellMetrics,
) error {
	x := uint32(t.Cursor[0])
	y := uint32(t.Cursor[1])
	line := uint32(0)
	size := uint32(t.GlyphSize)
	spacing := uint32(t.Spacing[0])
	limit := fontCellLineEnd(t)
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() {
		p, err := fontCellPlanTextBreaks(bytes, fontCellScanOptions{
			Encoding:   enc,
			Rules:      t.LineBreak,
			AtomicRuby: true,
		}, x, uint32(t.Area[0]), limit, func(code uint16, isWide, inRuby bool) (uint32, error) {
			var adv uint32
			if inRuby {
				a, err := fontCellOutputWidth(t, code, size, proportional, metrics)
				if err != nil {
					return 0, err
				}
				adv = a
			} else if code == enc.voicedMark() {
				adv = (size >> 1) - size/5
			} else if proportional {
				a, err := fontCellOutputWidth(t, code, size, true, metrics)
				if err != nil {
					return 0, err
				}
				adv = a
			} else if isWide {
				adv = size
			} else {
				adv = size >> 1
			}
			return adv + spacing, nil
		})
		if err != nil {
			return err
		}
		plan = p
	}
	if t.Ruby {
		lines, err := fontCellRubyLayout(enc, t, bytes)
		if err != nil {
			return err
		}
		t.RubyLines = lines
	} else {
		t.RubyLines = [32]uint32{}
	}
	if t.Ruby && (t.RubyLines[0] != 0 || t.RubyEveryLine) {
		y += uint32(t.RubySize)
	}
	t.LayoutScratch = [2]uint32{}
	interval := uint32(0)
	if !skip {
		interval = settings.Speed * uint32(t.CharDelay) / 10
	}
	delay := uint32(0)
	instant := false
	last := -1
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		tokenOffset := i
		b := bytes[i]
		if b == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			switch next {
			case 'n':
				if err := fontCellNewLine(t, &line, &x, &y); err != nil {
					return err
				}
				t.LayoutScratch = [2]uint32{}
				i += 2
			case 'c':
				t.Glyphs = t.Glyphs[:0]
				last = -1
				x = uint32(t.Area[0])
				y = uint32(t.Area[1])
				i += 2
			case 't':
				delay = 0
				i += 2
			case 'w':
				length, selector, err := fontCellEscapeW(bytes, i)
				if err != nil {
					return err
				}
				if selector != nil {
					instant = *selector
					if *selector {
						delay = 0
					}
				}
				i += length
			default:
				return fmt.Errorf("text escape that does not advance in the original")
			}
			continue
		}
		if b == '{' {
			group, err := fontCellParseGroup(enc, bytes, i+1)
			if err != nil {
				return err
			}
			if proportional {
				count := 0
				for _, item := range group.Base {
					if item >= 0 {
						count++
					}
				}
				if count > 32 {
					return fmt.Errorf("ruby base exceeds the original's 32 glyph positions")
				}
			}
			i = group.End
			var shouldWrap bool
			if plan != nil {
				shouldWrap = fontCellApplyPlannedWrap(t, plan, tokenOffset, 0, x, limit)
			} else {
				shouldWrap, err = fontCellWraps(enc, t, 0, x, limit)
				if err != nil {
					return err
				}
			}
			if shouldWrap {
				if err := fontCellNewLine(t, &line, &x, &y); err != nil {
					return err
				}
				if t.LineBreak != nil {
					t.LayoutScratch = [2]uint32{}
				}
			}
			start := x
			rubyY := y - uint32(t.RubySize)
			groupDelay := delay
			var baseCells [][2]uint32
			for _, item := range group.Base {
				if item >= 0 {
					code := uint16(item)
					last = fontCellPush(t, code, [2]uint32{x, y}, size, settings.Outline)
					width, werr := fontCellOutputWidth(t, code, size, proportional, metrics)
					if werr != nil {
						return werr
					}
					if proportional {
						baseCells = append(baseCells, [2]uint32{x, width})
					}
					x += width + spacing
				}
				if err := fontCellRetime(t, last, &delay, interval, instant, settings); err != nil {
					return err
				}
			}
			if !t.Ruby {
				continue
			}
			rubySize := uint32(t.RubySize)
			count := uint32(0)
			for _, item := range group.Ruby {
				if item >= 0 {
					count++
				}
			}
			width := (x - start) << 10
			total := count * rubySize << 10
			var rubyWidths []uint32
			if proportional {
				for _, item := range group.Ruby {
					if item < 0 {
						continue
					}
					w, werr := fontCellOutputWidth(t, uint16(item), rubySize, true, metrics)
					if werr != nil {
						return werr
					}
					rubyWidths = append(rubyWidths, w)
				}
			}
			// 比例 ruby 忽略额外注音间距；等宽点列且基字数与注音数相等时逐基字居中。
			dots := proportional && len(baseCells) == len(rubyWidths) && func() bool {
				for _, item := range group.Ruby {
					if item >= 0 && uint16(item) != enc.middleDot() {
						return false
					}
				}
				return true
			}()
			var rubyX, step uint32
			if proportional {
				sum := uint32(0)
				for _, w := range rubyWidths {
					sum += w
				}
				rubyX = (start << 10) + (width >> 1) - ((sum << 10) >> 1)
				step = 0
			} else if total <= width {
				if count == 0 {
					return fmt.Errorf("ruby annotation without double-byte characters divides by zero in the original")
				}
				gap := (width - total) / (count * 2)
				step = ((rubySize << 9) + gap) * 2
				rubyX = (start << 10) + gap
				step += uint32(t.RubySpacing)
			} else {
				rubyX = (start << 10) - ((total - width) >> 1)
				step = rubySize << 10
			}
			rubyDelay := groupDelay
			rubyIndex := 0
			for _, item := range group.Ruby {
				if item >= 0 {
					var glyphX uint32
					if dots {
						baseX := baseCells[rubyIndex][0]
						baseWidth := baseCells[rubyIndex][1]
						glyphX = baseX + (baseWidth >> 1) - (rubyWidths[rubyIndex] >> 1)
					} else {
						glyphX = rubyX >> 10
					}
					last = fontCellPush(t, uint16(item), [2]uint32{glyphX, rubyY}, rubySize, settings.Outline)
					if proportional {
						rubyX += rubyWidths[rubyIndex] << 10
					} else {
						rubyX += step
					}
					rubyIndex++
				}
				if err := fontCellRetime(t, last, &rubyDelay, interval, instant, settings); err != nil {
					return err
				}
			}
			continue
		}
		code, length, wide, err := enc.wideAt(bytes, i, "truncated double-byte message character")
		if err != nil {
			return err
		}
		var wrap bool
		if wide {
			i += length
			if plan != nil {
				wrap = fontCellApplyPlannedWrap(t, plan, tokenOffset, code, x, limit)
			} else {
				wrap, err = fontCellWraps(enc, t, code, x, limit)
				if err != nil {
					return err
				}
			}
		} else {
			code = uint16(int16(int8(b)))
			i++
			if plan != nil {
				wrap = fontCellApplyPlannedWrap(t, plan, tokenOffset, code, x, limit)
			} else if t.LineBreak != nil {
				if x < limit {
					t.LayoutScratch[1] = uint32(code)
				}
				wrap = x >= limit
			} else {
				wrap = x >= limit
			}
		}
		if wrap {
			if err := fontCellNewLine(t, &line, &x, &y); err != nil {
				return err
			}
			if t.LineBreak != nil {
				t.LayoutScratch = [2]uint32{}
			}
		}
		voiced := code == enc.voicedMark()
		gx := x
		if voiced {
			gx = x - size/5
		}
		last = fontCellPush(t, code, [2]uint32{gx, y}, size, settings.Outline)
		if err := fontCellRetime(t, last, &delay, interval, instant, settings); err != nil {
			return err
		}
		var advance uint32
		if voiced {
			advance = (size >> 1) - size/5
		} else if proportional {
			advance, err = fontCellOutputWidth(t, code, size, true, metrics)
			if err != nil {
				return err
			}
		} else if wide {
			advance = size
		} else {
			advance = size >> 1
		}
		x += advance + spacing
	}
	t.Cursor = [2]int32{int32(x), int32(y)}
	return nil
}

// ---------------- place（定位输出） ----------------

func fontCellPlace(
	enc fontCellEncoding,
	t *fontCellText,
	bytes []byte,
	metrics fontCellMetrics,
	outline *uint32,
	proportional bool,
) error {
	t.RubyLines = [32]uint32{}
	t.LayoutScratch = [2]uint32{}
	size := uint32(t.GlyphSize)
	spacing := uint32(t.Spacing[0])
	limit := fontCellLineEnd(t)
	mode := t.OutlineMode
	if outline != nil {
		mode = *outline
	}
	x := uint32(t.Cursor[0])
	y := uint32(t.Cursor[1])
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() {
		p, err := fontCellPlanTextBreaks(bytes, fontCellScanOptions{
			Encoding:            enc,
			Rules:               t.LineBreak,
			AtomicRuby:          proportional,
			RejectRubyWithRules: true,
			UnknownEscapeErr:    "direct text output escape would not advance in the original",
		}, x, uint32(t.Area[0]), limit, func(code uint16, isWide, inRuby bool) (uint32, error) {
			var adv uint32
			switch {
			case inRuby:
				a, err := fontCellOutputWidth(t, code, size, proportional, metrics)
				if err != nil {
					return 0, err
				}
				adv = a
			case isWide:
				if code == enc.voicedMark() {
					adv = (size >> 1) - size/5
				} else {
					a, err := fontCellOutputWidth(t, code, size, proportional, metrics)
					if err != nil {
						return 0, err
					}
					adv = a
				}
			default:
				if metrics == nil {
					return 0, fmt.Errorf("direct single-byte text requires a font metrics backend")
				}
				if proportional {
					a, err := metrics.AdvanceWidth(t.Face, code, size, t.Bold)
					if err != nil {
						return 0, err
					}
					adv = a
				} else {
					w, err := metrics.StyledInkWidth(t.Face, code, size, t.Bold)
					if err != nil {
						return 0, err
					}
					if half := size >> 1; w < half {
						w = half
					}
					adv = w
				}
			}
			return adv + spacing, nil
		})
		if err != nil {
			return err
		}
		plan = p
	}
	line := uint32(0)
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		tokenOffset := i
		b := bytes[i]
		if b == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			switch next {
			case 'c', 't':
				i += 2
			case 'n':
				x = uint32(t.Area[0])
				y += size + uint32(t.Spacing[1])
				i += 2
			case 'w':
				if i+2 < len(bytes) && bytes[i+2] != 0 {
					i += 3
				} else {
					return fmt.Errorf("direct text output escape would not advance in the original")
				}
			default:
				return fmt.Errorf("direct text output escape would not advance in the original")
			}
			continue
		}
		if b == '{' {
			if t.LineBreak != nil {
				return fmt.Errorf("direct ruby groups under line-break rules are not modeled")
			}
			group, err := fontCellParseGroup(enc, bytes, i+1)
			if err != nil {
				return err
			}
			if proportional {
				wrap := false
				if plan != nil {
					wrap = plan.take(tokenOffset)
				} else {
					wrap = x >= limit
				}
				if wrap {
					if err := fontCellNewLine(t, &line, &x, &y); err != nil {
						return err
					}
				}
			}
			for idx, item := range group.Base {
				if item < 0 {
					continue
				}
				code := uint16(item)
				if !proportional {
					wrap := false
					var err error
					if plan != nil {
						wrap = plan.take(group.BaseOffsets[idx])
					} else {
						wrap, err = fontCellWraps(enc, t, code, x, limit)
						if err != nil {
							return err
						}
					}
					if wrap {
						if err := fontCellNewLine(t, &line, &x, &y); err != nil {
							return err
						}
					}
				}
				fontCellPush(t, code, [2]uint32{x, y}, size, mode)
				width, err := fontCellOutputWidth(t, code, size, proportional, metrics)
				if err != nil {
					return err
				}
				x += width + spacing
			}
			i = group.End
			continue
		}
		code, length, wide, err := enc.wideAt(bytes, i, "truncated double-byte message character")
		if err != nil {
			return err
		}
		if !wide {
			if metrics == nil {
				return fmt.Errorf("direct single-byte text requires a font metrics backend")
			}
			code = uint16(int16(int8(b)))
			var width uint32
			if proportional {
				width, err = metrics.AdvanceWidth(t.Face, code, size, t.Bold)
			} else {
				width, err = metrics.StyledInkWidth(t.Face, code, size, t.Bold)
				if half := size >> 1; width < half {
					width = half
				}
			}
			if err != nil {
				return err
			}
			var wrap bool
			if plan != nil {
				wrap = fontCellApplyPlannedWrap(t, plan, tokenOffset, code, x, limit)
			} else {
				if x < limit && t.LineBreak != nil {
					t.LayoutScratch[1] = uint32(code)
				}
				wrap = x >= limit
			}
			if wrap {
				if err := fontCellNewLine(t, &line, &x, &y); err != nil {
					return err
				}
				t.LayoutScratch = [2]uint32{}
			}
			fontCellPush(t, code, [2]uint32{x, y}, size, mode)
			x += width + spacing
			i++
			continue
		}
		i += length
		var wrap bool
		if plan != nil {
			wrap = fontCellApplyPlannedWrap(t, plan, tokenOffset, code, x, limit)
		} else {
			wrap, err = fontCellWraps(enc, t, code, x, limit)
			if err != nil {
				return err
			}
		}
		if wrap {
			if err := fontCellNewLine(t, &line, &x, &y); err != nil {
				return err
			}
			if t.LineBreak != nil {
				t.LayoutScratch = [2]uint32{}
			}
		}
		var gx, advance uint32
		if code == enc.voicedMark() {
			gx = x - size/5
			advance = (size >> 1) - size/5
		} else {
			gx = x
			advance, err = fontCellOutputWidth(t, code, size, proportional, metrics)
			if err != nil {
				return err
			}
		}
		fontCellPush(t, code, [2]uint32{gx, y}, size, mode)
		x += advance + spacing
	}
	t.Cursor = [2]int32{int32(x), int32(y)}
	return nil
}

// ---------------- 像素测量 ----------------

// fontCellLayout 对应 measure.rs 的 Layout 游标。
type fontCellLayout struct {
	Encoding fontCellEncoding
	Text     *fontCellText
	X, Y     uint32
	Line     uint32
	Count    uint32
	Max      uint32
	Overflow uint32
	Previous uint32
}

func (l *fontCellLayout) limit() uint32 { return fontCellLineEnd(l.Text) }

func (l *fontCellLayout) newline(reset bool) {
	l.X = uint32(l.Text.Area[0])
	l.Line++
	l.Count = 0
	l.Overflow = 0
	l.Previous = 0
	_ = reset
}

func (l *fontCellLayout) plannedWrap(plan *fontCellBreakPlan, offset int, code uint16) error {
	if plan.take(offset) {
		l.newline(true)
		return nil
	}
	if l.Text.LineBreak != nil {
		if l.X < l.limit() {
			l.Previous = uint32(code)
		} else {
			l.Overflow++
		}
	}
	return nil
}

func (l *fontCellLayout) rubyWrap() error {
	if l.X >= l.limit() {
		l.newline(true)
	}
	return nil
}

func (l *fontCellLayout) wideWrap(code uint16) error {
	if l.X >= l.limit() && !(l.Text.LineBreak != nil && l.Text.LineBreak.MaxOverflow > 0) {
		if !l.Encoding.noBreakCodes()[code] {
			l.newline(true)
		}
	}
	return nil
}

// fontCellMeasurePixels 对应 measure_pixels：返回 ([最宽, 行数, 末行宽], [溢出, 前一字])。
func fontCellMeasurePixels(
	enc fontCellEncoding,
	t *fontCellText,
	bytes []byte,
	proportional bool,
	metrics fontCellMetrics,
) ([3]uint32, [2]uint32, error) {
	state := &fontCellLayout{Encoding: enc, Text: t, X: uint32(t.Cursor[0]), Y: uint32(t.Cursor[1])}
	advanceOf := func(code uint16) (uint32, error) {
		size := uint32(t.GlyphSize)
		var width uint32
		if proportional {
			if metrics == nil {
				return 0, fmt.Errorf("proportional text requires a font metrics backend")
			}
			w, err := metrics.AdvanceWidth(t.Face, code, size, t.Bold)
			if err != nil {
				return 0, err
			}
			width = w
		} else if enc.isWideCode(code) {
			width = size
		} else {
			if metrics == nil {
				return 0, fmt.Errorf("pixel text measurement requires a font metrics backend")
			}
			w, err := metrics.StyledInkWidth(t.Face, code, size, t.Bold)
			if err != nil {
				return 0, err
			}
			width = w
		}
		return width + uint32(t.Spacing[0]), nil
	}
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() {
		p, err := fontCellPlanTextBreaks(bytes, fontCellScanOptions{
			Encoding:         enc,
			Rules:            t.LineBreak,
			AtomicRuby:       true,
			LiteralEscapes:   true,
			UnknownEscapeErr: "pixel text measurement escape would not advance in the original",
		}, state.X, uint32(t.Area[0]), state.limit(), func(code uint16, _, _ bool) (uint32, error) {
			return advanceOf(code)
		})
		if err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		plan = p
	}
	add := func(code uint16) error {
		adv, err := advanceOf(code)
		if err != nil {
			return err
		}
		state.X += adv
		state.Count += adv
		if state.Count > state.Max {
			state.Max = state.Count
		}
		return nil
	}
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		tokenOffset := i
		b := bytes[i]
		if b == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			switch next {
			case 'n':
				state.newline(true)
			case 'c', 't':
			case 'w':
				if i+2 < len(bytes) && bytes[i+2] != 0 {
					i += 3
					continue
				}
				return [3]uint32{}, [2]uint32{}, fmt.Errorf("pixel text measurement escape would not advance in the original")
			case '"', '%', '@', '{', '}':
				ch := uint16(next)
				if next == '@' {
					ch = uint16('\\')
				}
				if plan != nil {
					if err := state.plannedWrap(plan, tokenOffset, ch); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
				} else if state.X >= state.limit() {
					state.newline(true)
				} else if t.LineBreak != nil {
					state.Previous = uint32(ch)
				}
				if err := add(ch); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			default:
				return [3]uint32{}, [2]uint32{}, fmt.Errorf("pixel text measurement escape would not advance in the original")
			}
			i += 2
			continue
		}
		if b == '{' {
			if plan != nil {
				if err := state.plannedWrap(plan, tokenOffset, 0); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			} else if err := state.rubyWrap(); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
			i++
			closed := false
			inRuby := false
			for i < len(bytes) && bytes[i] != 0 {
				if !inRuby && bytes[i] == '/' {
					inRuby = true
					i++
					continue
				}
				if inRuby && bytes[i] == '}' {
					i++
					closed = true
					break
				}
				code, n, wide, err := enc.wideAtUnchecked(bytes, i)
				if err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
				if wide {
					if !inRuby {
						if err := add(code); err != nil {
							return [3]uint32{}, [2]uint32{}, err
						}
					}
					i += n
					continue
				}
				i++
			}
			if !closed {
				return [3]uint32{}, [2]uint32{}, fmt.Errorf("unterminated measured ruby group")
			}
			continue
		}
		code, length, wide, err := enc.wideAt(bytes, i, "truncated measured text character")
		if err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		if wide {
			if plan != nil {
				if err := state.plannedWrap(plan, tokenOffset, code); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			} else if err := state.wideWrap(code); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
			if err := add(code); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
			i += length
			continue
		}
		code = uint16(int16(int8(b)))
		if plan != nil {
			if err := state.plannedWrap(plan, tokenOffset, code); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
		} else if state.X >= state.limit() {
			state.newline(true)
		} else if t.LineBreak != nil {
			state.Previous = uint32(code)
		}
		if err := add(code); err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		i++
	}
	return [3]uint32{state.Max, state.Line + 1, state.Count}, [2]uint32{state.Overflow, state.Previous}, nil
}

// fontCellTextRuns 把字形记录转成宿主 TextRun（Y 用基线，与 message.go 的口径一致）。
func fontCellTextRuns(t *fontCellText, origin [2]int32) []core.TextRun {
	var runs []core.TextRun
	for idx, g := range t.Glyphs {
		if !g.Shown {
			continue
		}
		size := int32(g.Size)
		if size <= 0 {
			size = 27
		}
		baseline := origin[1] + g.Position[1] + int32(float64(size)*0.85)
		color := 0xff000000 | (g.Colors[0] & 0x00ffffff)
		outline := 0xff000000 | (g.Outline[1] & 0x00ffffff)
		run := core.TextRun{
			Text:     fontCellCodeText(g.Code),
			X:        origin[0] + g.Position[0],
			Y:        baseline,
			Size:     size,
			Color:    color,
			Outline:  outline,
			Bold:     g.Bold,
			Alpha:    float32(g.Opacity) / 255,
			HasAlpha: true,
			Order:    t.Layer,
			Layer:    t.Layer,
			Seq:      int32(idx + 1),
			Align:    0,
		}
		if g.Gradient != 0 {
			run.Color2 = g.Colors[1] & 0x00ffffff
			run.HasColor2 = true
			run.Gradation = g.Gradient
		}
		runs = append(runs, run)
	}
	return runs
}

// fontCellCodeText 把 16 位字符码还原成显示字符串。
// 双字节码按游戏默认编码解码；单字节码是符号扩展值，取低字节。
func fontCellCodeText(code uint16) string {
	hi := byte(code >> 8)
	if hi >= 0x80 && hi != 0xff {
		raw := []byte{hi, byte(code)}
		return decodeDisplay(raw, detectEnc(raw))
	}
	raw := []byte{byte(code)}
	return decodeDisplay(raw, encCP932)
}

// ---------------- 辅助文本的 font-cell 方法 ----------------

func (a *auxText2) floatFontCells(at uint16) float32 {
	return fontCellFloat32FromBits(a.word(at))
}

func (a *auxText2) limitFontCells() float32 {
	return (a.floatFontCells(16) + a.floatFontCells(24)) -
		(float32(int32(a.wordValue(48))) + a.floatFontCells(52))
}

func (a *auxText2) atEdgeFontCells(x float32) bool { return x >= a.limitFontCells() }

func (a *auxText2) applyPlannedWrapFontCells(plan *fontCellBreakPlan, offset int, x float32, code uint16, scratch *[2]uint32) bool {
	wrapped := plan.take(offset)
	if !wrapped && a.lineBreak != nil {
		if !a.atEdgeFontCells(x) {
			scratch[1] = uint32(code)
		} else {
			scratch[0]++
		}
	}
	return wrapped
}

// wrapsFontCells 对应 auxiliary 的 0x1400321a0 折行检查。
func (a *auxText2) wrapsFontCells(enc fontCellEncoding, x float32, code uint16, simple bool, scratch *[2]uint32) (bool, error) {
	noBreak := a.wordValue(128) != 0
	if a.lineBreak == nil {
		return a.atEdgeFontCells(x) && (simple || !(noBreak && enc.noBreakCodes()[code])), nil
	}
	if !a.atEdgeFontCells(x) {
		scratch[1] = uint32(code)
		return false, nil
	}
	if !simple && noBreak {
		kind := fontCellLineBreakKind(enc, a.lineBreak, code)
		if kind == 1 || (kind == 2 && scratch[1] == uint32(code)) {
			scratch[0]++
			return uint32(a.lineBreak.MaxOverflow) < scratch[0], nil
		}
	}
	return true, nil
}

// layoutFontCells 对应 0x14002f3e0（font-cell 版的 0x238b 排版）。
func (a *auxText2) layoutFontCells(
	enc fontCellEncoding,
	text []byte,
	proportional bool,
	metrics fontCellMetrics,
) (auxTextLayout2, error) {
	byteAt := func(i int) byte {
		if i < len(text) {
			return text[i]
		}
		return 0
	}
	size := a.wordValue(48)
	sizeF := float32(int32(size))
	width := func(code uint16) (float32, error) {
		if proportional {
			if metrics == nil {
				return 0, fmt.Errorf("proportional text requires a font metrics backend")
			}
			w, err := metrics.AdvanceWidth(a.face, code, size, false)
			if err != nil {
				return 0, err
			}
			return float32(w), nil
		}
		if enc.isWideCode(code) {
			return sizeF, nil
		}
		return sizeF * 0.5, nil
	}
	gradient := uint32(0)
	if v := a.wordValue(148); v >= 1 && v <= 3 {
		gradient = v
	}
	template := auxGlyph2{
		face:          append([]byte{}, a.face...),
		revisionAlpha: a.revisionAlpha,
		size:          size,
		colors:        [2]uint32{a.wordValue(132), a.wordValue(136)},
		gradient:      gradient,
		outline:       [2]uint32{a.wordValue(140), a.wordValue(144)},
	}
	x := a.floatFontCells(176)
	y := a.floatFontCells(180)
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() && a.wordValue(128) != 0 {
		spacing := a.floatFontCells(52)
		p, err := fontCellPlanTextBreaks(text, fontCellScanOptions{
			Encoding:              enc,
			Rules:                 a.lineBreak,
			AtomicRuby:            proportional,
			LiteralEscapes:        true,
			UncheckedPairs:        true,
			AuxiliaryEscapeBounds: true,
			UnknownEscapeErr:      "unknown auxiliary text escape loops forever",
		}, x, a.floatFontCells(16), a.limitFontCells(), func(code uint16, isWide, inRuby bool) (float32, error) {
			var adv float32
			if !inRuby && isWide && code == enc.voicedMark() {
				adv = sizeF*0.5 - sizeF/5.0
			} else {
				w, err := width(code)
				if err != nil {
					return 0, err
				}
				adv = w
			}
			return adv + spacing, nil
		})
		if err != nil {
			return auxTextLayout2{}, err
		}
		plan = p
	}
	var scratch [2]uint32
	line := uint32(0)
	var glyphs []auxGlyph2
	wrap := func(x, y *float32, line *uint32, scratch *[2]uint32) error {
		*line = *line + 1
		if *line >= 32 {
			return fmt.Errorf("auxiliary text exceeds the 32 cleared ruby-line flags")
		}
		if a.wordValue(200) != 0 {
			*y += float32(int32(a.wordValue(204)))
		}
		*x = a.floatFontCells(16)
		*y += sizeF + a.floatFontCells(56)
		*scratch = [2]uint32{}
		return nil
	}
	truncate := func(v float32) int32 {
		if v >= -2147483648.0 && v < 2147483648.0 {
			return int32(v)
		}
		return -2147483648
	}
	i := 0
	for byteAt(i) != 0 {
		tokenOffset := i
		first := byteAt(i)
		if first == '\\' {
			next := byteAt(i + 1)
			if next == '"' || next == '%' || next == '@' || next == '{' || next == '}' {
				code := uint16(next)
				if next == '@' {
					code = uint16('\\')
				}
				var shouldWrap bool
				if plan != nil {
					shouldWrap = a.applyPlannedWrapFontCells(plan, tokenOffset, x, code, &scratch)
				} else {
					w, err := a.wrapsFontCells(enc, x, code, true, &scratch)
					if err != nil {
						return auxTextLayout2{}, err
					}
					shouldWrap = w
				}
				if shouldWrap {
					if err := wrap(&x, &y, &line, &scratch); err != nil {
						return auxTextLayout2{}, err
					}
				}
				w, err := width(code)
				if err != nil {
					return auxTextLayout2{}, err
				}
				glyphs = append(glyphs, auxGlyph2{
					code:     code,
					position: [2]int32{truncate(x), truncate(y)},
					face:     template.face,
					size:     template.size,
					colors:   template.colors,
					gradient: template.gradient,
					outline:  template.outline,
				})
				x += w + a.floatFontCells(52)
				i += 2
				continue
			}
			switch next {
			case 'c', 't':
				i += 2
			case 'n':
				x = a.floatFontCells(16)
				y += sizeF + a.floatFontCells(56)
				scratch = [2]uint32{}
				i += 2
			case 'w':
				i += 3
			default:
				return auxTextLayout2{}, fmt.Errorf("unknown auxiliary text escape loops forever")
			}
			if i > len(text) {
				return auxTextLayout2{}, fmt.Errorf("auxiliary text escape reads past the terminator")
			}
			continue
		}
		if first == '{' {
			// FontCells 比例路径整组折行。
			if proportional {
				var shouldWrap bool
				if plan != nil {
					shouldWrap = a.applyPlannedWrapFontCells(plan, tokenOffset, x, 0, &scratch)
				} else {
					w, err := a.wrapsFontCells(enc, x, 0, true, &scratch)
					if err != nil {
						return auxTextLayout2{}, err
					}
					shouldWrap = w
				}
				if shouldWrap {
					if err := wrap(&x, &y, &line, &scratch); err != nil {
						return auxTextLayout2{}, err
					}
				}
			}
			i++
			for {
				charOffset := i
				b := byteAt(i)
				if b == 0 {
					return auxTextLayout2{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				code, n, wide, err := enc.wideAtUnchecked(text, i)
				if err != nil {
					return auxTextLayout2{}, err
				}
				if wide {
					i += n
					if !proportional {
						var shouldWrap bool
						if plan != nil {
							shouldWrap = a.applyPlannedWrapFontCells(plan, charOffset, x, code, &scratch)
						} else {
							w, err := a.wrapsFontCells(enc, x, code, false, &scratch)
							if err != nil {
								return auxTextLayout2{}, err
							}
							shouldWrap = w
						}
						if shouldWrap {
							if err := wrap(&x, &y, &line, &scratch); err != nil {
								return auxTextLayout2{}, err
							}
						}
					}
					w, err := width(code)
					if err != nil {
						return auxTextLayout2{}, err
					}
					glyphs = append(glyphs, auxGlyph2{
						code:     code,
						position: [2]int32{truncate(x), truncate(y)},
						face:     template.face,
						size:     template.size,
						colors:   template.colors,
						gradient: template.gradient,
						outline:  template.outline,
					})
					x += w + a.floatFontCells(52)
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
					return auxTextLayout2{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				_, n, wide, err := enc.wideAtUnchecked(text, i)
				if err != nil {
					return auxTextLayout2{}, err
				}
				if wide {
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
		code, n, wide, err := enc.wideAtUnchecked(text, i)
		if err != nil {
			return auxTextLayout2{}, err
		}
		if !wide {
			code = uint16(int16(int8(first)))
			var shouldWrap bool
			if plan != nil {
				shouldWrap = a.applyPlannedWrapFontCells(plan, tokenOffset, x, code, &scratch)
			} else {
				w, err := a.wrapsFontCells(enc, x, code, true, &scratch)
				if err != nil {
					return auxTextLayout2{}, err
				}
				shouldWrap = w
			}
			if shouldWrap {
				if err := wrap(&x, &y, &line, &scratch); err != nil {
					return auxTextLayout2{}, err
				}
			}
			w, err := width(code)
			if err != nil {
				return auxTextLayout2{}, err
			}
			glyphs = append(glyphs, auxGlyph2{
				code:     code,
				position: [2]int32{truncate(x), truncate(y)},
				face:     template.face,
				size:     template.size,
				colors:   template.colors,
				gradient: template.gradient,
				outline:  template.outline,
			})
			x += w + a.floatFontCells(52)
			i++
			continue
		}
		i += n
		var shouldWrap bool
		if plan != nil {
			shouldWrap = a.applyPlannedWrapFontCells(plan, tokenOffset, x, code, &scratch)
		} else {
			w, err := a.wrapsFontCells(enc, x, code, false, &scratch)
			if err != nil {
				return auxTextLayout2{}, err
			}
			shouldWrap = w
		}
		if shouldWrap {
			if err := wrap(&x, &y, &line, &scratch); err != nil {
				return auxTextLayout2{}, err
			}
		}
		position := [2]int32{truncate(x), truncate(y)}
		if code == enc.voicedMark() {
			position[0] = int32(uint32(position[0]) - size/5)
			x += (sizeF*0.5 - sizeF/5.0) + a.floatFontCells(52)
		} else {
			w, err := width(code)
			if err != nil {
				return auxTextLayout2{}, err
			}
			x += w + a.floatFontCells(52)
		}
		glyphs = append(glyphs, auxGlyph2{
			code:     code,
			position: position,
			face:     template.face,
			size:     template.size,
			colors:   template.colors,
			gradient: template.gradient,
			outline:  template.outline,
		})
	}
	return auxTextLayout2{glyphs: glyphs, pen: [2]float32{x, y}, lineBreakScratch: scratch, hasScratch: a.lineBreak != nil}, nil
}

// ---------------- font-cell 分派宿主 ----------------

// fontCellHost 是 font_cells.rs 各分派入口所需的宿主状态聚合。
// 由调用方（dispatch 层或测试）持有；不依赖 Session 的私有字段。
type fontCellHost struct {
	Proportional       bool
	Texts              [textObjects]*fontCellText
	AuxiliaryTexts     [auxiliaryTexts]*auxText2
	AuxiliaryFontFaces [auxiliaryTexts][]byte
	DefaultFace        []byte
	OutputSettings     fontCellSettings
	GlyphMetrics       fontCellMetrics
	RecordOutput       bool
	// Messages 可选：CMVS 窗口表在 message.go 的 messageState 上，需要时由调用方传入。
	Messages *messageState
}

// fontCellSetMode 对应 set_mode（0x240f 之类的比例字开关）。
func (h *fontCellHost) fontCellSetMode(c *callCtx) (bool, error) {
	raw, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	h.Proportional = raw != 0
	return false, nil
}

// fontCellAuxiliaryFace 对应 auxiliary_face：只改持久字体对象与组当前 face。
func (h *fontCellHost) fontCellAuxiliaryFace(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if slot < 0 || slot >= auxiliaryTexts || h.AuxiliaryTexts[slot] == nil {
		return false, fmt.Errorf("font selection needs an existing auxiliary text group")
	}
	if len(bytes) >= 64 {
		return false, fmt.Errorf("auxiliary font face exceeds 63 bytes")
	}
	face := bytes
	if len(bytes) == 0 {
		face = h.DefaultFace
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	h.AuxiliaryFontFaces[slot] = append([]byte{}, face...)
	h.AuxiliaryTexts[slot].face = append([]byte{}, face...)
	return false, nil
}

// fontCellMeasureText 对应 measure_text（0x211f 的 font-cell 版）。
func (h *fontCellHost) fontCellMeasureText(c *callCtx) (bool, error) {
	indexV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	index := int(indexV)
	if index < 0 || index >= textObjects || h.Texts[index] == nil {
		return false, fmt.Errorf("pixel measurement needs an existing text object in slots 0..11")
	}
	text := h.Texts[index]
	text.RubyLines = [32]uint32{}
	counts, scratch, merr := fontCellMeasurePixels(fontCellEncodingOf(detectEnc(bytes)), text, bytes, h.Proportional, h.GlyphMetrics)
	if merr != nil {
		return false, merr
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	text.RubyLines = [32]uint32{}
	text.LayoutScratch = scratch
	for _, kv := range [][2]uint32{{0, 1}, {1, counts[0]}, {2, counts[1]}, {4, counts[2]}} {
		c.setResult(int(kv[0]), kv[1])
	}
	return false, nil
}

// fontCellDirectText 对应 direct_text：立即排版（无动画）。
func (h *fontCellHost) fontCellDirectText(c *callCtx) (bool, error) {
	if !h.RecordOutput {
		return false, nil
	}
	indexV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	index := int(indexV)
	if index < 0 || index >= textObjects || h.Texts[index] == nil {
		return false, fmt.Errorf("text object index without an object")
	}
	if err := fontCellPlace(fontCellEncodingOf(detectEnc(bytes)), h.Texts[index], bytes, h.GlyphMetrics, nil, h.Proportional); err != nil {
		return false, err
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	return false, nil
}

// fontCellDirectWindow 对应 direct_window：定位输出到窗口绑定的文本对象。
func (h *fontCellHost) fontCellDirectWindow(c *callCtx) (bool, error) {
	if !h.RecordOutput {
		return false, nil
	}
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if h.Messages == nil || slot < 0 || slot >= messageWindows || h.Messages.Windows[slot] == nil {
		return false, fmt.Errorf("missing message window")
	}
	w := h.Messages.Windows[slot]
	index := w.TextIndex
	if index < 0 || index >= textObjects || h.Texts[index] == nil {
		return false, fmt.Errorf("message window without text")
	}
	if err := fontCellPlace(fontCellEncodingOf(detectEnc(bytes)), h.Texts[index], bytes, h.GlyphMetrics, nil, h.Proportional); err != nil {
		return false, err
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	return false, nil
}

// fontCellAppendWindow 对应 append_window：带回车揭示的逐字输出。
// 返回值 true 表示宿主应 yield 一帧。
func (h *fontCellHost) fontCellAppendWindow(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if h.Messages == nil || slot < 0 || slot >= messageWindows || h.Messages.Windows[slot] == nil {
		return false, fmt.Errorf("missing message window")
	}
	w := h.Messages.Windows[slot]
	index := w.TextIndex
	if index < 0 || index >= textObjects || h.Texts[index] == nil {
		return false, fmt.Errorf("message window without text")
	}
	t := h.Texts[index]
	if c.m.RepeatCount == 0 {
		if err := fontCellAppend(fontCellEncodingOf(detectEnc(bytes)), t, bytes, false, h.OutputSettings, h.Proportional, h.GlyphMetrics); err != nil {
			return false, err
		}
	}
	active := false
	for _, g := range t.Glyphs {
		if g.Active {
			active = true
			break
		}
	}
	skip := c.m.RepeatCount > 0
	if active && !skip {
		return c.yield()
	}
	if active {
		fontCellFinishReveal(t)
	}
	// 2 个参数（slot、text）= 8 字节。
	return c.done(0xc008)
}

// fontCellPollWindow 对应 poll_window：等揭示完成的轮询。
func (h *fontCellHost) fontCellPollWindow(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if h.Messages == nil || slot < 0 || slot >= messageWindows || h.Messages.Windows[slot] == nil {
		return false, fmt.Errorf("missing message window")
	}
	w := h.Messages.Windows[slot]
	index := w.TextIndex
	if index < 0 || index >= textObjects || h.Texts[index] == nil {
		return false, nil
	}
	t := h.Texts[index]
	for _, g := range t.Glyphs {
		if g.Active {
			return c.yield()
		}
	}
	return c.done(0xc004)
}

// fontCellAuxiliaryText 对应 auxiliary_text：0x238b 的 font-cell 版。
func (h *fontCellHost) fontCellAuxiliaryText(c *callCtx) (bool, error) {
	if !h.RecordOutput {
		return false, nil
	}
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	text, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if slot < 0 || slot >= auxiliaryTexts || h.AuxiliaryTexts[slot] == nil {
		return false, fmt.Errorf("auxiliary text group does not exist or outside 0..7")
	}
	layout, lerr := h.AuxiliaryTexts[slot].layoutFontCells(fontCellEncodingOf(detectEnc(text)), text, h.Proportional, h.GlyphMetrics)
	if lerr != nil {
		return false, lerr
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	h.AuxiliaryTexts[slot].appendLayout(layout)
	return false, nil
}

// fontCellAuxiliaryLineBreak 对应 auxiliary_line_break：0x23b8。
func (h *fontCellHost) fontCellAuxiliaryLineBreak(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	hangingRaw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	insepRaw, err := c.arg(3)
	if err != nil {
		return false, err
	}
	overflowV, err := c.arg(4)
	if err != nil {
		return false, err
	}
	resolve := func(raw uint32) ([]byte, error) {
		bytes, err := c.m.ResolveString(raw)
		if err != nil {
			return nil, err
		}
		for i, b := range bytes {
			if b == 0 {
				bytes = bytes[:i]
				break
			}
		}
		if len(bytes) >= 64 {
			return nil, fmt.Errorf("auxiliary line-break set exceeds 63 bytes")
		}
		if detectEnc(bytes) == encUTF8 {
			if !fontCellValidUTF8(bytes) {
				return nil, fmt.Errorf("auxiliary line-break set is not valid UTF-8")
			}
		} else if len(bytes)%2 != 0 {
			return nil, fmt.Errorf("auxiliary line-break set has an odd length")
		}
		return bytes, nil
	}
	hanging, err := resolve(hangingRaw)
	if err != nil {
		return false, err
	}
	insep, err := resolve(insepRaw)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if slot < 0 || slot >= auxiliaryTexts || h.AuxiliaryTexts[slot] == nil {
		return false, fmt.Errorf("auxiliary text group does not exist or outside 0..7")
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	h.AuxiliaryTexts[slot].lineBreak = &fontCellLineBreakRules{MaxOverflow: int32(overflowV), Hanging: hanging, Inseparable: insep}
	h.AuxiliaryTexts[slot].lineBreakScratch = [2]uint32{}
	return false, nil
}

// fontCellAuxiliaryMeasure 对应 auxiliary_measure：0x23b9/0x23bb。
func (h *fontCellHost) fontCellAuxiliaryMeasure(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if slot < 0 || slot >= auxiliaryTexts || h.AuxiliaryTexts[slot] == nil {
		return false, fmt.Errorf("auxiliary text group does not exist or outside 0..7")
	}
	pixels := c.cmd == 0x3bb
	counts, scratch, merr := h.AuxiliaryTexts[slot].measureFontCells(fontCellEncodingOf(detectEnc(bytes)), bytes, pixels, h.Proportional, h.GlyphMetrics)
	if merr != nil {
		return false, merr
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	group := h.AuxiliaryTexts[slot]
	group.lineBreakScratch = scratch
	for at := uint16(212); at < 340; at += 4 {
		group.words[at] = 0
	}
	for _, kv := range [][2]uint32{{0, 1}, {1, counts[0]}, {2, counts[1]}, {4, counts[2]}} {
		c.setResult(int(kv[0]), kv[1])
	}
	return false, nil
}

// fontCellValidUTF8 是 utf8.Valid 的薄封装，避免调用处直接依赖 import 细节。
func fontCellValidUTF8(b []byte) bool { return utf8.Valid(b) }
