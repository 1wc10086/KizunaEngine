// 消息窗口与文本对象：对应 Rust render/message.rs 与 render/message/output.rs 的
// 数据模型和文本排版（append / place / push / retime / 换行 / ruby），以及
// auxiliary_layout.rs 的 0x238b 辅助文本排版。
//
// 分工：字形栅格化交给 Flutter（TextRun），Go 只产出排版坐标、揭示计时与状态。
// Rust 里与 GlyphMetrics 字体度量耦合的地方保留接口与算法，单字节宽度用约定近似：
// 全角 = 字号，半角 = 字号/2。宿主换系统字体后逐字精确度量本来就不稳定，约定宽反而
// 稳定；Ruby 的下标里凡是 metrics.styled_ink_width(...).max(size >> 1) 的地方都取
// size >> 1。
//
// 多字节遍历按游戏编码走：脚本原版是 CP932，汉化补丁可能是 GBK/UTF-8，
// 用 textcodec 与全仓 detect 同一套打分选编码，避免日文假名按 GBK 解成乱码。
//
// 本文件边界：结构体与文本排版在 message.go；0x211f/0x2112/0x2119 的测量在
// message_measure.go；GBK/UTF-8 扩展禁则计划在 message_kinsoku.go；0x2153/0x2158
// 的等待条件在 message_wait.go。命令分派仍在 dispatch_text.go。
package session

import (
	"fmt"
	"math"
	"strings"

	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

const (
	messageWindows = 8
	textObjects    = 12
	auxiliaryTexts = 8
	// windowButtons 对应 Rust WINDOW_BUTTONS = 32（按钮 i 使用场景子对象 i+16）。
	windowButtons = 32
)

// LineBreakRules 对应 Rust LineBreakRules（0x211e 设置，+328/+332/+336/+400）。
type LineBreakRules struct {
	// MaxOverflow 是允许连续越过行尾的最大字符数。
	MaxOverflow int32
	// Hanging 是可挂在行尾的编码字符集（不擅自解码，保持原始字节）。
	Hanging []byte
	// Inseparable 是重复前一字符时保留在当前行的编码字符集。
	Inseparable []byte
}

// glyphRun 是排版后的一个字形（对应 Rust RecordedGlyph 的文本侧字段），
// 同时保留 TextRun 出口与旧存档需要的字段。
type glyphRun struct {
	// Rust RecordedGlyph：字形码、字体与揭示状态。
	Code          uint16
	Face          []byte
	Bold          bool
	RevisionAlpha bool
	Position      [2]int32
	Size          int32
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

	// TextRun 出口与旧存档兼容字段。
	Rune    rune
	Text    string // 解码后的字形字符串（一个字符）
	X, Y    int32  // 相对文本对象原点的笔位置（Y 为行顶）
	Color   uint32 // 0xRRGGBB
	Deco    uint32 // 描边/装饰色
	Ruby    bool
	ShownAt uint32 // 揭示开始时刻（会话时钟毫秒）
	Line    int
}

// textObj 对应 Rust TextObject 的脚本可控字段。
type textObj struct {
	FontFace      []byte
	Face          []byte
	Bold          bool
	RevisionAlpha bool
	ScaleBits     uint32
	Position      [2]int32
	Area          [4]int32 // x,y,w,h（相对原点）
	Cursor        [2]int32
	GlyphSize     int32
	Spacing       [2]int32 // 字距、行距
	Color         uint32
	DecoColor     uint32
	OutlineMode   uint32
	GlyphParam    uint32
	Decoration    int32
	Reveal        [2]int32 // 模式、时长
	CharDelay     int32
	Layer         int32
	Visible       bool
	Ruby          bool
	RubyEvery     bool
	RubySize      int32
	RubySpacing   int32
	LogicalSize   [2]int32
	Glyphs        []glyphRun
	LineBreak     *LineBreakRules
	GlyphCapacity uint32
	// batchStart/batchNow/batchDelay 记录本批输出的揭示基线（旧字段，保留给存档与调试）。
	batchStart int
	batchNow   uint32
	batchDelay uint32
	// lineFlags 标记哪些行有 ruby（32 行上限与 Rust 一致，超出后新行按无 ruby 处理）。
	LineFlags [32]uint32
	// layoutScratch 是 0x211f 测量命令的暂存（溢出数、前一字符码）。
	LayoutScratch [2]uint32
}

func (t *textObj) clearGlyphs() {
	t.Glyphs = nil
	t.Cursor = [2]int32{t.Area[0], t.Area[1]}
	t.LineFlags = [32]uint32{}
}

// windowButton preserves all six words of each native button state. The draw
// command uses four words as the crop, while saves retain the complete record.
type windowButton struct {
	Enabled   bool
	Hit       [4]int32
	StateWord uint32
	States    [5][6]uint16
}

// msgWindow 对应 Rust MessageWindow 的可控字段；Object 复用 sceneObject。
type msgWindow struct {
	TextIndex      int
	Visible        bool
	Hidden         bool
	Position       [2]int32
	SwitchPos      [2][2]int32
	Size           [2]int32
	CursorMode     uint16
	CursorOffset   [2]int16
	PositionSwitch bool
	SwitchState    uint32
	Object         *sceneObject
	Buttons        [windowButtons]windowButton
	PressedButton  int32
}

type auxText struct {
	Created   bool
	Size      int32
	Color     uint32
	DecoColor uint32
	Outline   uint32
	Field140  uint32
	Field144  uint32
	Field148  uint32
	Layer     int32
	Position  [2]int32
	Pen       [2]int32
	Area      [4]int32 // x,y,w,h：布局盒（0x2385 的 args[1..5]）
	Bounds    [4]int32
	PosBounds [4]int32
	Glyphs    []glyphRun
	Moving    bool
	// motion 是辅助文本滑动的简化状态（0x239c/0x239f 设定目标与持续时间）。
	MotionTarget   [2]int32
	MotionDuration uint32
	MotionElapsed  uint32
	MotionFrom     [2]int32
	Face           []byte
	// 以下对应 Rust AuxiliaryText 的字距/行距/不断行/ruby 字段。
	CharSpacing int32
	LineSpacing int32
	RubyEvery   bool
	RubySize    int32
}

type messageState struct {
	Texts   [textObjects]*textObj
	Windows [messageWindows]*msgWindow
	Aux     [auxiliaryTexts]*auxText

	backlogShown bool
	// lastText/lastSpeaker 供 core.TextState 与存档预览。
	lastText    string
	lastSpeaker string
	// autoElapsed/timedElapsed 对应 MessageHost 的全局等待计时（0x2153/0x2158），
	// 与 Rust 一样不随文本对象入存档。
	autoElapsed  uint32
	timedElapsed uint32
}

func newMessageState() *messageState {
	return &messageState{}
}

func (m *messageState) text(i int) *textObj {
	if i < 0 || i >= textObjects {
		return nil
	}
	return m.Texts[i]
}

func (m *messageState) window(i int) *msgWindow {
	if i < 0 || i >= messageWindows {
		return nil
	}
	return m.Windows[i]
}

// windowVisibleLocked 任一窗口可见且未隐藏时为真（宿主据此决定是否画 MessageBox 兜底）。
func (m *messageState) windowVisibleLocked() bool {
	for _, w := range m.Windows {
		if w != nil && w.Visible && !w.Hidden {
			if t := m.Texts[w.TextIndex]; t != nil && t.Visible {
				return true
			}
		}
	}
	return false
}

func (s *Session) visibleTextLockedTextObj() *textObj {
	// 取最近输出过的可见文本对象：优先窗口绑定的，最后是独立直写（0x210b）的对象。
	for i := messageWindows - 1; i >= 0; i-- {
		w := s.message.Windows[i]
		if w == nil || !w.Visible || w.Hidden {
			continue
		}
		if t := s.message.Texts[w.TextIndex]; t != nil && t.Visible && len(t.Glyphs) > 0 {
			return t
		}
	}
	for i := textObjects - 1; i >= 0; i-- {
		if t := s.message.Texts[i]; t != nil && t.Visible && len(t.Glyphs) > 0 {
			return t
		}
	}
	return nil
}

func (s *Session) visibleTextLocked() core.TextState {
	t := s.visibleTextLockedTextObj()
	if t == nil {
		return core.TextState{Text: s.message.lastText}
	}
	var b strings.Builder
	for _, g := range t.Glyphs {
		if g.Shown {
			b.WriteString(g.Text)
		}
	}
	txt := b.String()
	if txt == "" {
		txt = s.message.lastText
	}
	return core.TextState{Speaker: s.message.lastSpeaker, Text: txt}
}

// ---------------- 编码遍历 ----------------

type encKind int

const (
	encCP932 encKind = iota
	encGBK
	encUTF8
)

func detectEnc(b []byte) encKind {
	if textcodec.IsStrictUtf8(b) {
		return encUTF8
	}
	if textcodec.ScoreGBK(b) > textcodec.ScoreCP932(b) {
		return encGBK
	}
	return encCP932
}

// nextCharAt 按编码返回一个字符的字节数与宽度类（宽/窄）。
// 这是给命令分派层用的近似遍历；排版与测量走 kinsokuWideAt，语义与 Rust 完全一致。
func nextCharAt(b []byte, i int, enc encKind) (n int, wide bool) {
	if i >= len(b) {
		return 0, false
	}
	c := b[i]
	switch enc {
	case encUTF8:
		switch {
		case c < 0x80:
			return 1, false
		case c >= 0xc0 && c < 0xe0:
			return 2, true
		case c >= 0xe0 && c < 0xf0:
			return 3, true
		case c >= 0xf0:
			return 4, true
		}
		return 1, false
	case encGBK:
		if textcodec.IsGBKLead(c) && i+1 < len(b) && textcodec.IsGBKTrail(b[i+1]) {
			return 2, true
		}
		return 1, c >= 0x80
	default: // CP932
		if textcodec.IsCP932Lead(c) && i+1 < len(b) {
			return 2, true
		}
		if c == 0x80 || c >= 0xa1 && c <= 0xdf {
			// 半角片假名单字节：宽按全角的一半由调用方处理，这里算窄。
			return 1, false
		}
		return 1, c >= 0x80
	}
}

func decodeCharBytes(bs []byte, enc encKind) rune {
	switch enc {
	case encUTF8:
		r := []rune(string(bs))
		if len(r) > 0 {
			return r[0]
		}
		return rune(bs[0])
	case encGBK:
		s := textcodec.DecodeGBK(bs)
		r := []rune(s)
		if len(r) > 0 {
			return r[0]
		}
		return rune(bs[0])
	default:
		s := textcodec.DecodeCP932(bs)
		r := []rune(s)
		if len(r) > 0 {
			return r[0]
		}
		return rune(bs[0])
	}
}

// ---------------- 文本排版公共部分 ----------------

// msgOutputSettings 对应 host::settings::TextOutputSettings 的排版相关字段。
type msgOutputSettings struct {
	Bold           bool
	RevisionAlpha  bool
	Speed          uint32
	Outline        uint32
	RevealMode     uint32
	RevealDuration uint32
}

// defaultMsgOutputSettings 对应 TextOutputSettings::default（speed 4、outline 1、
// reveal 1/2）。
func defaultMsgOutputSettings() msgOutputSettings {
	return msgOutputSettings{Speed: 4, Outline: 1, RevealMode: 1, RevealDuration: 2}
}

func (s *Session) msgOutputSettings() msgOutputSettings {
	o := defaultMsgOutputSettings()
	o.Bold = s.textBoldDefault
	o.Outline = s.textOutlineDefault
	o.RevisionAlpha = s.textRevisionAlpha
	o.Speed = s.textSpeed
	o.RevealMode = s.revealMode
	o.RevealDuration = s.revealDur
	return o
}

// msgLineEnd 对应 output::line_end：区域左 + 宽 − 字距 − 字号（无符号回绕）。
func msgLineEnd(t *textObj) uint32 {
	return uint32(t.Area[0]) +
		uint32(t.Area[2]) -
		uint32(t.Spacing[0]) -
		uint32(t.GlyphSize)
}

// msgNewLine 对应 output::new_line（0x14005bc90 / 0x14005b120 的换行）。
// 原版从第 32 行起读越界，这里按 Rust 的建模报错。
func msgNewLine(t *textObj, line *uint32, x, y *uint32) error {
	*line = *line + 1
	if *line >= 32 {
		return fmt.Errorf("message output exceeds the 32 ruby-line flags")
	}
	if t.LineFlags[*line] != 0 || t.RubyEvery {
		*y += uint32(t.RubySize)
	}
	*x = uint32(t.Area[0])
	*y += uint32(t.GlyphSize) + uint32(t.Spacing[1])
	return nil
}

// msgEscapeW 对应 output::escape_w：\w 及其选择符跳三字节。
// 返回长度，selector 非 nil 表示 \wc（true）或 \ws（false）。
func msgEscapeW(bytes []byte, i int) (int, *bool, error) {
	if i+2 < len(bytes) {
		switch bytes[i+2] {
		case 'c':
			v := true
			return 3, &v, nil
		case 's':
			v := false
			return 3, &v, nil
		default:
			if bytes[i+2] != 0 {
				return 3, nil, nil
			}
		}
	}
	return 0, nil, fmt.Errorf("text escape \\w without a selector runs past the terminator")
}

// msgGroup 对应 output::Group：每个循环项是双字节字符（>=0）或单字节（-1），
// 包含结尾的 '/' 或 '}'。
type msgGroup struct {
	Base        []int
	BaseOffsets []int
	Ruby        []int
	End         int
}

// msgParseGroup 对应 output::parse_group：解析 '{' 之后的组。
// 原版越过终止符继续读，所以缺少 '/' 或 '}' 都报错。
func msgParseGroup(enc encKind, bytes []byte, start int) (msgGroup, error) {
	part := func(i *int, close byte, missing string) ([]int, []int, error) {
		var items []int
		var offsets []int
		for {
			if *i >= len(bytes) || bytes[*i] == 0 {
				return nil, nil, fmt.Errorf("%s", missing)
			}
			code, n, ok, err := kinsokuWideAt(enc, bytes, *i, "truncated double-byte message character")
			if err != nil {
				return nil, nil, err
			}
			if ok {
				offsets = append(offsets, *i)
				*i += n
				items = append(items, int(code))
			} else {
				b := bytes[*i]
				*i++
				items = append(items, -1)
				if b == close {
					return items, offsets, nil
				}
			}
		}
	}
	i := start
	base, baseOffsets, err := part(&i, '/', "ruby base is missing its slash")
	if err != nil {
		return msgGroup{}, err
	}
	ruby, _, err := part(&i, '}', "ruby annotation is missing its closing brace")
	if err != nil {
		return msgGroup{}, err
	}
	return msgGroup{Base: base, BaseOffsets: baseOffsets, Ruby: ruby, End: i}, nil
}

// msgCodeBytes 把 u16 字形码还原成编码字节：Shift-JIS/GBK 是双字节大端对，
// 单字节（含符号扩展成 0xff80+ 的）取低字节；UTF-8 是 Unicode 标量。
func msgCodeBytes(enc encKind, code uint16) []byte {
	if enc == encUTF8 {
		return []byte(string(rune(code)))
	}
	if code >= 0xff80 || code <= 0xff {
		return []byte{byte(code)}
	}
	return []byte{byte(code >> 8), byte(code)}
}

// msgCodeDisplay 把字形码解成宿主可直接绘制的 UTF-8 字符串。
func msgCodeDisplay(enc encKind, code uint16) string {
	return decodeDisplay(msgCodeBytes(enc, code), enc)
}

func msgCodeRune(enc encKind, code uint16) rune {
	for _, r := range msgCodeDisplay(enc, code) {
		return r
	}
	return rune(code)
}

// msgGradient 对应 RecordedGlyph 的 gradient：文本 +132 的 1..=3 原样，其它为 0。
func msgGradient(decoration int32) uint32 {
	if decoration >= 1 && decoration <= 3 {
		return uint32(decoration)
	}
	return 0
}

// msgPush 对应 output::push（0x14005a830）：在笔处记录一个立即显示的字形。
// base 是会话时钟，供 retime 设置揭示时刻。
func msgPush(t *textObj, enc encKind, code uint16, x, y, size, outlineMode uint32, base uint32) (int, error) {
	if len(t.Glyphs) >= 4096 {
		return 0, fmt.Errorf("recorded message glyph limit exceeded")
	}
	g := glyphRun{
		Code:          code,
		Face:          append([]byte{}, t.Face...),
		Bold:          t.Bold,
		RevisionAlpha: t.RevisionAlpha,
		Position:      [2]int32{int32(x), int32(y)},
		Size:          int32(size),
		Colors:        [2]uint32{t.Color, t.DecoColor},
		Gradient:      msgGradient(t.Decoration),
		Outline:       [2]uint32{outlineMode, t.GlyphParam},
		DurationMS:    350,
		Shown:         true,
		Opacity:       255,
		RevealWidth:   size + 4,
		Rune:          msgCodeRune(enc, code),
		Text:          msgCodeDisplay(enc, code),
		X:             int32(x),
		Y:             int32(y),
		Color:         t.Color,
		Deco:          t.DecoColor,
		ShownAt:       base,
	}
	t.Glyphs = append(t.Glyphs, g)
	return len(t.Glyphs) - 1, nil
}

// msgRetime 对应 output::retime（0x14005b5a0）：设置揭示延迟与动画参数。
// 返回下一个字形要用的延迟。instant 对应 \wc 之后的“立即显示”。
func msgRetime(t *textObj, glyph int, delay, interval uint32, instant bool, settings msgOutputSettings, base uint32) (uint32, error) {
	if instant {
		return 0, nil
	}
	if interval == 0 {
		return delay, nil
	}
	if glyph < 0 || glyph >= len(t.Glyphs) {
		return 0, fmt.Errorf("ruby markup before any glyph re-times the original's uninitialized glyph pointer")
	}
	g := &t.Glyphs[glyph]
	g.DelayMS = delay
	g.ElapsedMS = 0
	g.Active = true
	g.Shown = false
	g.ShownAt = base + delay
	g.RevealMode = settings.RevealMode
	var duration uint32
	switch settings.RevealDuration {
	case 0:
		duration = 50
	case 1:
		duration = 200
	case 2:
		duration = 350
	case 3:
		duration = 500
	case 4:
		duration = 650
	default:
		return 0, fmt.Errorf("unknown configured text reveal duration")
	}
	g.DurationMS = duration
	if settings.RevealMode == 1 {
		g.Opacity = 0
	} else {
		g.Opacity = 255
	}
	if settings.RevealMode == 2 {
		g.RevealWidth = 0
	} else {
		g.RevealWidth = uint32(g.Size) + 4
	}
	return delay + interval, nil
}

// msgWraps 对应 output::wraps：双字节字符（ruby 组传 0）的换行判断。
func msgWraps(enc encKind, t *textObj, code uint16, x, limit uint32) (bool, error) {
	if t.LineBreak == nil {
		return x >= limit && !kinsokuNoBreakContains(enc, code), nil
	}
	if x < limit {
		t.LayoutScratch[1] = uint32(code)
		return false, nil
	}
	rules := t.LineBreak
	kind, err := measureLineBreakKind(enc, rules, code)
	if err != nil {
		return false, err
	}
	overflow := kind == 1 || (kind == 2 && t.LayoutScratch[1] == uint32(code))
	if overflow {
		t.LayoutScratch[0]++
	}
	return !overflow || uint32(rules.MaxOverflow) < t.LayoutScratch[0], nil
}

// msgApplyPlannedWrap 对应 output::apply_planned_wrap：应用预计算计划并维护 scratch。
func msgApplyPlannedWrap(t *textObj, plan *kinsokuBreakPlan, offset int, code uint16, x, limit uint32) bool {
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

// ---------------- 0x2152/0x2157 追加输出（append） ----------------

// layoutAppend 把一段编码字节按文本对象的笔规约排入 glyphs（0x2152/0x2157 的
// 0x14005bc90）。错误没有返回通道（dispatch_text.go 的调用点只关心字形），
// 记到会话错误后停止本次排版。
// layoutAppendSkip 是 output::append 的完整移植（skip 为真时揭示间隔为 0）。
func (s *Session) layoutAppendSkip(t *textObj, bytes []byte, skip bool) error {
	enc := detectEnc(bytes)
	x := uint32(t.Cursor[0])
	y := uint32(t.Cursor[1])
	line := uint32(0)
	size := uint32(t.GlyphSize)
	spacing := uint32(t.Spacing[0])
	limit := msgLineEnd(t)
	settings := s.msgOutputSettings()
	base := s.clockMS

	var plan *kinsokuBreakPlan
	if kinsokuUsesExtended(enc) {
		p, err := kinsokuPlanTextBreaks[kinsokuU32](bytes, kinsokuScanOptions{
			Encoding:              enc,
			Rules:                 t.LineBreak,
			AtomicRuby:            true,
			LiteralEscapes:        false,
			ClearResetsX:          true,
			StopOnUnknownEscape:   false,
			UncheckedPairs:        false,
			RejectRubyWithRules:   false,
			AuxiliaryEscapeBounds: false,
			UnknownEscapeErr:      "text escape that does not advance in the original",
		}, kinsokuU32(x), kinsokuU32(uint32(t.Area[0])), kinsokuU32(limit),
			func(code uint16, isWide, inRuby bool) (kinsokuU32, error) {
				adv := size >> 1
				switch {
				case !inRuby && code == kinsokuVoicedMark(enc):
					adv = (size >> 1) - size/5
				case isWide || inRuby:
					adv = size
				}
				return kinsokuU32(adv + spacing), nil
			})
		if err != nil {
			return err
		}
		plan = &p
	}

	if t.Ruby {
		flags, _, err := measureRubyLayout(enc, t, bytes)
		if err != nil {
			return err
		}
		t.LineFlags = flags
	} else {
		t.LineFlags = [32]uint32{}
	}
	if t.Ruby && (t.LineFlags[0] != 0 || t.RubyEvery) {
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
	t.batchStart = len(t.Glyphs)
	t.batchNow = base
	t.batchDelay = interval

	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		tokenOffset := i
		b := bytes[i]
		if b == '\\' {
			if i+1 >= len(bytes) {
				return fmt.Errorf("text escape that does not advance in the original")
			}
			switch bytes[i+1] {
			case 'n':
				// 换行不产生字形，也不重置揭示间隔。
				if err := msgNewLine(t, &line, &x, &y); err != nil {
					return err
				}
				t.LayoutScratch = [2]uint32{}
				i += 2
			case 'c':
				// 0x14005ad50：清字形、笔回到区域原点；行计数与 ruby 标志保留。
				t.Glyphs = nil
				last = -1
				x = uint32(t.Area[0])
				y = uint32(t.Area[1])
				i += 2
			case 't':
				delay = 0
				i += 2
			case 'w':
				n, selector, err := msgEscapeW(bytes, i)
				if err != nil {
					return err
				}
				if selector != nil {
					instant = *selector
					if *selector {
						delay = 0
					}
				}
				i += n
			default:
				return fmt.Errorf("text escape that does not advance in the original")
			}
			continue
		}
		if b == '{' {
			group, err := msgParseGroup(enc, bytes, i+1)
			if err != nil {
				return err
			}
			i = group.End
			var shouldWrap bool
			if plan != nil {
				shouldWrap = msgApplyPlannedWrap(t, plan, tokenOffset, 0, x, limit)
			} else {
				shouldWrap, err = msgWraps(enc, t, 0, x, limit)
				if err != nil {
					return err
				}
			}
			if shouldWrap {
				if err := msgNewLine(t, &line, &x, &y); err != nil {
					return err
				}
				if t.LineBreak != nil {
					t.LayoutScratch = [2]uint32{}
				}
			}
			start := x
			rubyY := y - uint32(t.RubySize)
			groupDelay := delay
			for _, item := range group.Base {
				if item >= 0 {
					idx, err := msgPush(t, enc, uint16(item), x, y, size, settings.Outline, base)
					if err != nil {
						return err
					}
					last = idx
					x += size + uint32(t.Spacing[0])
				}
				delay, err = msgRetime(t, last, delay, interval, instant, settings, base)
				if err != nil {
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
			var rubyX, step uint32
			if total <= width {
				divisor := count * 2
				if divisor == 0 {
					return fmt.Errorf("ruby annotation without double-byte characters divides by zero in the original")
				}
				gap := (width - total) / divisor
				step = ((rubySize << 9) + gap) * 2
				rubyX = (start << 10) + gap
				step += uint32(t.RubySpacing)
			} else {
				rubyX = (start << 10) - ((total - width) >> 1)
				step = rubySize << 10
			}
			rubyDelay := groupDelay
			for _, item := range group.Ruby {
				if item >= 0 {
					idx, err := msgPush(t, enc, uint16(item), rubyX>>10, rubyY, rubySize, settings.Outline, base)
					if err != nil {
						return err
					}
					last = idx
					rubyX += step
				}
				rubyDelay, err = msgRetime(t, last, rubyDelay, interval, instant, settings, base)
				if err != nil {
					return err
				}
			}
			continue
		}

		// 普通字符：宽字符走编码表，单字节符号扩展成 16 位字。
		var code uint16
		var n int
		var wide bool
		if l := kinsokuWideLen(enc, b); l > 0 {
			c, nn, _, err := kinsokuWideAt(enc, bytes, i, "truncated double-byte message character")
			if err != nil {
				return err
			}
			code, n, wide = c, nn, true
		} else {
			code, n = uint16(int16(int8(b))), 1
		}
		var shouldWrap bool
		if plan != nil {
			shouldWrap = msgApplyPlannedWrap(t, plan, tokenOffset, code, x, limit)
		} else {
			sw, wrapErr := msgWraps(enc, t, code, x, limit)
			if wrapErr != nil {
				return wrapErr
			}
			shouldWrap = sw
		}
		if shouldWrap {
			if err := msgNewLine(t, &line, &x, &y); err != nil {
				return err
			}
			if t.LineBreak != nil {
				t.LayoutScratch = [2]uint32{}
			}
		}
		i += n
		voiced := code == kinsokuVoicedMark(enc)
		gx := x
		if voiced {
			gx = x - size/5
		}
		idx, err := msgPush(t, enc, code, gx, y, size, settings.Outline, base)
		if err != nil {
			return err
		}
		last = idx
		newDelay, err := msgRetime(t, last, delay, interval, instant, settings, base)
		if err != nil {
			return err
		}
		delay = newDelay
		advance := size >> 1
		if voiced {
			advance = (size >> 1) - size/5
		} else if wide {
			advance = size
		}
		x += advance + uint32(t.Spacing[0])
	}
	t.Cursor = [2]int32{int32(x), int32(y)}
	return nil
}

// ---------------- 0x210b 直写输出（place） ----------------

// layoutPlace 对应 output::place（0x14005b6b0，a3 = 0）：无揭示计时，
// 使用 text.OutlineMode 作为描边模式；outline 非 nil 时用全局设置（0x2154）。
// 它清 ruby 行标志与 +528/+532，且从不标记行，所以折行时只有 RubyEvery 预留高度。
func (s *Session) layoutPlace(t *textObj, bytes []byte, outline *uint32) error {
	if t == nil {
		return fmt.Errorf("text object index without an object")
	}
	enc := detectEnc(bytes)
	t.LineFlags = [32]uint32{}
	t.LayoutScratch = [2]uint32{}
	size := uint32(t.GlyphSize)
	spacing := uint32(t.Spacing[0])
	limit := msgLineEnd(t)
	mode := t.OutlineMode
	if outline != nil {
		mode = *outline
	}
	x := uint32(t.Cursor[0])
	y := uint32(t.Cursor[1])
	line := uint32(0)
	base := s.clockMS

	var plan *kinsokuBreakPlan
	if kinsokuUsesExtended(enc) {
		p, err := kinsokuPlanTextBreaks[kinsokuU32](bytes, kinsokuScanOptions{
			Encoding:              enc,
			Rules:                 t.LineBreak,
			AtomicRuby:            false,
			LiteralEscapes:        false,
			ClearResetsX:          false,
			StopOnUnknownEscape:   false,
			UncheckedPairs:        false,
			RejectRubyWithRules:   true,
			AuxiliaryEscapeBounds: false,
			UnknownEscapeErr:      "direct text output escape would not advance in the original",
		}, kinsokuU32(x), kinsokuU32(uint32(t.Area[0])), kinsokuU32(limit),
			func(code uint16, isWide, inRuby bool) (kinsokuU32, error) {
				adv := size >> 1
				switch {
				case inRuby:
					adv = size
				case isWide:
					if code == kinsokuVoicedMark(enc) {
						adv = (size >> 1) - size/5
					} else {
						adv = size
					}
				}
				return kinsokuU32(adv + spacing), nil
			})
		if err != nil {
			return err
		}
		plan = &p
	}

	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		tokenOffset := i
		b := bytes[i]
		if b == '\\' {
			if i+1 >= len(bytes) {
				return fmt.Errorf("direct text output escape would not advance in the original")
			}
			switch bytes[i+1] {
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
			group, err := msgParseGroup(enc, bytes, i+1)
			if err != nil {
				return err
			}
			for k, item := range group.Base {
				if item < 0 {
					continue
				}
				charOffset := group.BaseOffsets[k]
				var shouldWrap bool
				if plan != nil {
					shouldWrap = plan.take(charOffset)
				} else {
					shouldWrap, err = msgWraps(enc, t, uint16(item), x, limit)
					if err != nil {
						return err
					}
				}
				if shouldWrap {
					if err := msgNewLine(t, &line, &x, &y); err != nil {
						return err
					}
				}
				if _, err := msgPush(t, enc, uint16(item), x, y, size, mode, base); err != nil {
					return err
				}
				x += size + uint32(t.Spacing[0])
			}
			i = group.End
			continue
		}
		code, n, wide, err := kinsokuWideAt(enc, bytes, i, "truncated double-byte message character")
		if err != nil {
			return err
		}
		var shouldWrap bool
		if !wide {
			// 单字节：Rust 需要 GlyphMetrics；这里按半角约定取 size/2。
			code, n = uint16(int16(int8(b))), 1
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
				if !shouldWrap && t.LineBreak != nil {
					if x < limit {
						t.LayoutScratch[1] = uint32(code)
					} else {
						t.LayoutScratch[0]++
					}
				}
			} else {
				if x < limit && t.LineBreak != nil {
					t.LayoutScratch[1] = uint32(code)
				}
				shouldWrap = x >= limit
			}
			if shouldWrap {
				if err := msgNewLine(t, &line, &x, &y); err != nil {
					return err
				}
				t.LayoutScratch = [2]uint32{}
			}
			if _, err := msgPush(t, enc, code, x, y, size, mode, base); err != nil {
				return err
			}
			x += size>>1 + uint32(t.Spacing[0])
			i++
			continue
		}
		if plan != nil {
			shouldWrap = plan.take(tokenOffset)
			if !shouldWrap && t.LineBreak != nil {
				if x < limit {
					t.LayoutScratch[1] = uint32(code)
				} else {
					t.LayoutScratch[0]++
				}
			}
		} else {
			shouldWrap, err = msgWraps(enc, t, code, x, limit)
			if err != nil {
				return err
			}
		}
		i += n
		if shouldWrap {
			if err := msgNewLine(t, &line, &x, &y); err != nil {
				return err
			}
			if t.LineBreak != nil {
				t.LayoutScratch = [2]uint32{}
			}
		}
		gx := x
		advance := size
		if code == kinsokuVoicedMark(enc) {
			gx = x - size/5
			advance = (size >> 1) - size/5
		}
		if _, err := msgPush(t, enc, code, gx, y, size, mode, base); err != nil {
			return err
		}
		x += advance + uint32(t.Spacing[0])
	}
	t.Cursor = [2]int32{int32(x), int32(y)}
	return nil
}

// revealDelayPerChar 返回逐字揭示间隔（毫秒）：settings.speed * char_delay / 10。
func (s *Session) revealDelayPerChar(t *textObj) uint32 {
	return s.msgOutputSettings().Speed * uint32(t.CharDelay) / 10
}

// touchTextRuns 在文字内容变化时递增序号，让宿主的 TextRun 签名一定变化。
func (s *Session) touchTextRuns() {
	s.textSeq++
	s.dirty = true
}

// finishTextReveal 把指定文本对象全部字形置为已揭示（跳过/推进时调用）。
func (s *Session) finishTextReveal(t *textObj) {
	if t == nil {
		return
	}
	for i := range t.Glyphs {
		t.Glyphs[i].ShownAt = s.clockMS
		t.Glyphs[i].finish()
	}
}

// ---------------- TextRuns 出口 ----------------

// Text positions are produced in Go; the host only rasterizes the requested face.
func (m *messageState) textRunsLocked(s *Session) []core.TextRun {
	var runs []core.TextRun
	emit := func(t *textObj) {
		scale := math.Float32frombits(t.ScaleBits)
		if scale <= 0 || math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
			return
		}
		logical := float32(1)
		if t.LogicalSize[0] > 0 {
			logical = float32(s.screenW) / float32(t.LogicalSize[0])
		}
		glyphScale := scale * logical
		fonts := make(map[string]string)
		for idx := range t.Glyphs {
			g := &t.Glyphs[idx]
			if !g.Shown || g.Opacity == 0 || g.RevealWidth == 0 {
				continue
			}
			alpha := float32(min(g.Opacity, 255)) / 255
			size := max(1, int32(glyphScale*float32(g.Size)))
			faceKey := string(g.Face)
			face, decoded := fonts[faceKey]
			if !decoded {
				face = decodeText(g.Face)
				fonts[faceKey] = face
			}
			run := core.TextRun{
				Text: g.Text, FontFamily: face,
				X:    int32(float32(t.Position[0])*logical + float32(g.Position[0])*glyphScale),
				Y:    int32(float32(t.Position[1])*logical + float32(g.Position[1])*glyphScale),
				Size: size, Align: core.TextRunTopAligned,
				Color: 0xff000000 | (g.Colors[0] & 0x00ffffff),
				Bold:  g.Bold, Alpha: alpha, HasAlpha: true,
				Order: t.Layer, Layer: t.Layer, Seq: int32(idx + 1),
			}
			if g.RevealMode == 2 && g.Active {
				run.ClipWidth = max(1, int32(float32(g.RevealWidth)*glyphScale))
			}
			if g.Gradient != 0 {
				run.HasColor2, run.Color2, run.Gradation = true, 0xff000000|g.Colors[1], g.Gradient
			}
			if g.Outline[0] != 0 {
				run.Outline = 0xff000000 | (g.Deco & 0x00ffffff)
			}
			runs = append(runs, run)
		}
	}

	// 窗口文本：原点 = 文本对象位置（窗口创建时与窗口位置同步），超出 Area 的行照样发，
	// 宿主会按窗口裁剪。
	for _, w := range m.Windows {
		if w == nil || !w.Visible || w.Hidden {
			continue
		}
		t := m.Texts[w.TextIndex]
		if t == nil || !t.Visible {
			continue
		}
		emit(t)
	}
	// 直写文本对象（不在任何可见窗口里）同样发出：老式脚本直接 0x210b 写字到画面。
	inWindow := [textObjects]bool{}
	for _, w := range m.Windows {
		if w != nil && w.TextIndex >= 0 && w.TextIndex < textObjects {
			inWindow[w.TextIndex] = true
		}
	}
	for i, t := range m.Texts {
		if t == nil || inWindow[i] || !t.Visible {
			continue
		}
		emit(t)
	}
	// 辅助文本组。
	for _, a := range m.Aux {
		if a == nil || !a.Created {
			continue
		}
		for idx := range a.Glyphs {
			g := &a.Glyphs[idx]
			size := g.Size
			if size <= 0 {
				size = a.Size
			}
			runs = append(runs, core.TextRun{
				Text:    g.Text,
				X:       a.Position[0] + g.X,
				Y:       a.Position[1] + g.Y + int32(float64(size)*0.85),
				Size:    size,
				Color:   0xff000000 | (g.Color & 0x00ffffff),
				Outline: 0xff000000 | (g.Deco & 0x00ffffff),
				Alpha:   1, HasAlpha: true,
				Order: a.Layer, Layer: a.Layer, Seq: int32(idx + 1),
			})
		}
	}
	return runs
}

// glyphDisplayText 保留字形在排版时已解码的 UTF-8 文本。
func glyphDisplayText(g glyphRun, _ encKind) string {
	return g.Text
}

func alphaForNext(s *Session, g glyphRun) float32 {
	if g.ShownAt <= s.clockMS {
		return 1
	}
	return 0.5
}

// encForRun 只为签名兼容保留：排版时已解码为 UTF-8 存入 glyphRun.Text。
var encForRun = encCP932

// windowDrawItemsLocked 收集窗口对象（含子对象）的绘制项。
func (m *messageState) windowDrawItemsLocked() []drawItem {
	var items []drawItem
	seq := 0
	for _, w := range m.Windows {
		if w == nil || !w.Visible || w.Hidden {
			continue
		}
		if w.Object != nil {
			collectObject(w.Object, 0, &seq, &items)
		}
	}
	return items
}

// ---------------- 辅助文本输出（0x238b） ----------------

// auxAppend 把一段字节追加到辅助组并排版（0x238b / 0x14002f3e0）。
// 只处理宽基字，ruby 标注跳过；行数超过 32 个 ruby 行标志时报错。
// 行距优先用 LineSpacing，旧的 Area[3] 作为兼容回退（0x2385 的 h 曾被兼作行距）。
func (s *Session) auxAppend(a *auxText, bytes []byte) {
	if a == nil {
		return
	}
	enc := detectEnc(bytes)
	size := a.Size
	if size <= 0 {
		size = 27
	}
	sizeF := float32(size)
	charSpacing := float32(a.CharSpacing)
	lineSpacing := a.LineSpacing
	if lineSpacing == 0 {
		lineSpacing = a.Area[3]
	}
	areaX := float32(a.Area[0])
	limit := areaX + float32(a.Area[2]) - (sizeF + charSpacing)
	if a.Area[2] <= 0 {
		// 未设置布局盒时不折行：原版构造时盒宽来自屏幕，本移植在 0x2385 之前为 0，
		// 若照样按 0 宽折行会把每个字都挤到新行。
		limit = float32(3.4028235e38)
	}
	// Rust +128 构造为 1（启用不断行标点），本移植没有修改它的命令。
	noBreak := true

	x := float32(a.Pen[0])
	y := float32(a.Pen[1])
	var plan *kinsokuBreakPlan
	if kinsokuUsesExtended(enc) && noBreak {
		p, err := kinsokuPlanTextBreaks[kinsokuF32](bytes, kinsokuScanOptions{
			Encoding:              enc,
			AtomicRuby:            false,
			UncheckedPairs:        true,
			AuxiliaryEscapeBounds: true,
			UnknownEscapeErr:      "unknown auxiliary text escape loops forever",
		}, kinsokuF32(x), kinsokuF32(areaX), kinsokuF32(limit),
			func(code uint16, isWide, inRuby bool) (kinsokuF32, error) {
				adv := sizeF * 0.5
				switch {
				case inRuby:
					adv = sizeF
				case isWide:
					if code == kinsokuVoicedMark(enc) {
						adv = sizeF*0.5 - sizeF/5
					} else {
						adv = sizeF
					}
				}
				return kinsokuF32(adv + charSpacing), nil
			})
		if err != nil {
			s.lastErr = err.Error()
			return
		}
		plan = &p
	}

	line := uint32(0)
	wrap := func() error {
		line++
		if line >= 32 {
			return fmt.Errorf("auxiliary text exceeds the 32 cleared ruby-line flags")
		}
		if a.RubyEvery {
			y += float32(a.RubySize)
		}
		x = areaX
		y += sizeF + float32(lineSpacing)
		return nil
	}
	byteAt := func(i int) byte {
		if i < len(bytes) {
			return bytes[i]
		}
		return 0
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
			switch byteAt(i + 1) {
			case 'c', 't':
				i += 2
			case 'n':
				// 直接复制 +16：行计数与 ruby 高度都不动。
				x = areaX
				y += sizeF + float32(lineSpacing)
				i += 2
			case 'w':
				i += 3
			default:
				s.lastErr = "unknown auxiliary text escape loops forever"
				return
			}
			if i > len(bytes) {
				s.lastErr = "auxiliary text escape reads past the terminator"
				return
			}
			continue
		}
		if first == '{' {
			i++
			for {
				charOffset := i
				b := byteAt(i)
				if b == 0 {
					s.lastErr = "unterminated auxiliary ruby group"
					return
				}
				code, n, ok, err := kinsokuWideAtUnchecked(enc, bytes, i)
				if err != nil {
					s.lastErr = err.Error()
					return
				}
				if ok {
					i += n
					shouldWrap := false
					if plan != nil {
						shouldWrap = plan.take(charOffset)
					} else {
						shouldWrap = x >= limit && !(noBreak && kinsokuNoBreakContains(enc, code))
					}
					if shouldWrap {
						if err := wrap(); err != nil {
							s.lastErr = err.Error()
							return
						}
					}
					a.Glyphs = append(a.Glyphs, glyphRun{
						Code: code, Rune: msgCodeRune(enc, code), Text: msgCodeDisplay(enc, code),
						X: truncate(x), Y: truncate(y), Position: [2]int32{truncate(x), truncate(y)},
						Size: size, Color: a.Color, Deco: a.DecoColor,
						Shown: true, Opacity: 255, ShownAt: s.clockMS,
					})
					x += sizeF + charSpacing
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
					s.lastErr = "unterminated auxiliary ruby group"
					return
				}
				_, n, ok, err := kinsokuWideAtUnchecked(enc, bytes, i)
				if err != nil {
					s.lastErr = err.Error()
					return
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
			s.lastErr = err.Error()
			return
		}
		if !ok {
			code = uint16(int16(int8(first)))
			n = 1
		}
		i += n
		shouldWrap := false
		if plan != nil {
			shouldWrap = plan.take(tokenOffset)
		} else {
			shouldWrap = x >= limit && !(noBreak && kinsokuNoBreakContains(enc, code))
		}
		if shouldWrap {
			if err := wrap(); err != nil {
				s.lastErr = err.Error()
				return
			}
		}
		posX := x
		if ok && code == kinsokuVoicedMark(enc) {
			posX = x - sizeF/5
			x += sizeF*0.5 - sizeF/5 + charSpacing
		} else if !ok {
			x += sizeF*0.5 + charSpacing
		} else {
			x += sizeF + charSpacing
		}
		a.Glyphs = append(a.Glyphs, glyphRun{
			Code: code, Rune: msgCodeRune(enc, code), Text: msgCodeDisplay(enc, code),
			X: truncate(posX), Y: truncate(y), Position: [2]int32{truncate(posX), truncate(y)},
			Size: size, Color: a.Color, Deco: a.DecoColor,
			Shown: true, Opacity: 255, ShownAt: s.clockMS,
		})
	}
	a.Pen = [2]int32{truncate(x), truncate(y)}
}

// decodeDisplay 把单字原始字节解成显示用 UTF-8 字符串（TextRun 的 Text 必须是 UTF-8）。
func decodeDisplay(raw []byte, enc encKind) string {
	switch enc {
	case encUTF8:
		return string(raw)
	case encGBK:
		return textcodec.DecodeGBK(raw)
	default:
		return textcodec.DecodeCP932(raw)
	}
}
