package rt

import (
	"strings"

	"kizuna/enginego/brand/yuris/format"
)

// 文本层状态（对应参考实现 yu-rt::text）。
//
// 这一层只做**引擎语义**：把 TEXT/_/WORD/RETURNCODE 写入的字节流解码成
// 逐字符标志，按内嵌字体的单元宽高做折行与禁则，并把"已提交的字形"投影
// 成宿主可绘制的文本 run。字形栅格化仍由 Flutter 完成（平台字体），
// 因此这里不加载任何 TTF，也不假设字体度量与 Windows GDI 完全一致。
//
// 真值来源（与参考实现一致）：
//   - 手册 text/text.html：TEXT 参数、_TEXT/_TEXT_FLAG、CLICK/RETURN/PAGE；
//   - 0.495 引擎 FUN_00404914（逐标志布局）、FUN_00404c60（折行/禁则）、
//     FUN_004046fc（每帧推进）；
//   - ERIS 语料：文本循环由 WAIT[FRAME=1] + RETURNCODE 驱动。
//
// 关键边界：flags/bytes 全部是**脚本原始字节**（CP932/GBK/…），本层不做
// Unicode 归一键，也不假设文本层 ID 是 UTF-8。

// 文本控制标志字节。
const (
	TextFlagHalf        byte = '1'
	TextFlagFull        byte = '2'
	TextFlagReturn      byte = 'R'
	TextFlagPage        byte = 'P'
	TextFlagClickReturn byte = 'r'
	TextFlagClickPage   byte = 'p'
	TextFlagClick       byte = 'C'
	TextFlagEnd         byte = 'E'
)

// 行末禁则（「『（），必须在换行前处理。
var kinsokuLineEnd = [][2]byte{{0x81, 0x75}, {0x81, 0x77}, {0x81, 0x69}}

// 行头禁则（悬挂进右边界，顺序照官方比较链）。
var kinsokuLineStart = [][2]byte{
	{0x82, 0x9f}, {0x82, 0xa1}, {0x82, 0xa3}, {0x82, 0xa5}, {0x82, 0xa7},
	{0x82, 0xe1}, {0x82, 0xe3}, {0x82, 0xe5}, {0x82, 0xc1},
	{0x83, 0x40}, {0x83, 0x42}, {0x83, 0x44}, {0x83, 0x46}, {0x83, 0x48},
	{0x83, 0x83}, {0x83, 0x85}, {0x83, 0x87}, {0x83, 0x62},
	{0x81, 0x42}, {0x81, 0x41}, {0x81, 0x76}, {0x81, 0x78}, {0x81, 0x6a},
}

var kinsokuPairHead = [2]byte{0x81, 0x49} // ！
var kinsokuPairTail = [2]byte{0x81, 0x48} // ？

// TextCell 是一个字符标志的样式快照（引擎 +0x40..+0x5c 的同下标项）。
type TextCell struct {
	Width     int16
	Height    int16
	Delay     int16
	FG        uint32
	BG        uint32
	Antialias byte
	Gradation byte
	Bold      byte
}

// TextFontState 是 TEXT 状态里的 FONT 子集（引擎 +0x20..+0x34）。
type TextFontState struct {
	SX        int32
	SY        int32
	Color     uint32
	Color2    uint32
	Antialias byte
	Gradation byte
	Bold      byte
	DrawMode  byte
	BNO       byte
}

// DefaultTextFontState 返回官方 FUN_0045fcb4 的初值。
func DefaultTextFontState() TextFontState {
	return TextFontState{SX: 0x14, SY: 0x14, Color: 0xFFFFFF, Color2: 0xFFFFFF, Antialias: 1, BNO: 1}
}

// TextStepKind 是文本增量步骤的种类。
type TextStepKind int

const (
	// TextStepGlyph 是一枚已提交字形。
	TextStepGlyph TextStepKind = iota
	// TextStepPageClear 表示换页（宿主必须清空该文本层）。
	TextStepPageClear
)

// TextGlyphDraw 是一枚已提交字形（引擎在 FUN_00404914 里逐字写入层表面）。
type TextGlyphDraw struct {
	Codec     format.Codec
	Bytes     []byte
	Full      bool
	X         int64
	Y         int64
	Width     int16
	Height    int16
	FG        uint32
	BG        uint32
	Antialias bool
	Gradation byte
	Bold      bool
	DrawMode  byte
	BNO       byte
}

// TextStep 是一条文本增量。
type TextStep struct {
	Kind  TextStepKind
	Glyph TextGlyphDraw
}

// TextState 是文本层状态（引擎 [0x801800] 的已取证字段）。
type TextState struct {
	Codec   format.Codec
	LayerID []byte
	// Bytes 是 $_TEXT 的待显示缓冲（行完成/清屏后清空）。
	Bytes []byte
	// Flags 是 $_TEXT_FLAG（与控制项一一对应）。
	Flags []byte
	Cells []TextCell
	Font  TextFontState

	OutputStream uint8 // TEXT[OUTPUTMODE]，0=手动，1=自动
	WaitMS       int64
	AutoReturn   int64
	AutoPage     int64
	AutoClick    int64
	// Click 表示当前停在点击等待（TEXTINFO[CLICK]）。
	Click bool
	// ClearPending 是清缓冲请求（引擎 +0x36）。
	ClearPending bool
	ClearSeq     uint64
	PageClearSeq uint64

	revealFlags  int
	revealBytes  int
	timerReset   bool
	skipMode     bool
	cursorX      int64
	cursorY      int64
	clickButtons [4]int64
	skipButtons  [4]int64
	window       [2]int64
	hasWindow    bool
	lastCharMS   uint32
	steps        []TextStep
}

// NewTextState 建文本状态。
func NewTextState(codec format.Codec) *TextState {
	return &TextState{
		Codec: codec, Font: DefaultTextFontState(),
		OutputStream: 1, AutoReturn: 1, AutoPage: 1, AutoClick: 1,
		timerReset: true,
		// 手册 text/text.html：CLICKBUTTON 默认 MOUSE_L(1)/ENTER(13)，
		// SKIPBUTTON 默认 CTRL(17)，未分配 = 0x3ff。
		clickButtons: [4]int64{1, 13, 0x3ff, 0x3ff},
		skipButtons:  [4]int64{17, 0x3ff, 0x3ff, 0x3ff},
	}
}

// SetWindow 注入目标层表面尺寸（0,0 表示没有目标层）。
func (t *TextState) SetWindow(width, height int64) {
	if width <= 0 || height <= 0 {
		t.hasWindow = false
		return
	}
	t.window = [2]int64{width, height}
	t.hasWindow = true
}

// Window 返回目标层尺寸。
func (t *TextState) Window() (int64, int64, bool) {
	return t.window[0], t.window[1], t.hasWindow
}

// OutputMode 返回 TEXTOUTPUT 模式。
func (t *TextState) OutputMode() uint8 { return t.OutputStream }

// Cursor 返回文本光标。
func (t *TextState) Cursor() (int64, int64) { return t.cursorX, t.cursorY }

// ClickWaiting 报告是否停在点击等待。
func (t *TextState) ClickWaiting() bool { return t.Click }

// SetClick 是宿主→内核的单向注入：渲染层到达/离开点击等待标志时推入。
//
// 这不是内核自算的状态。内核只在两处碰这个字段：layout 遇到脚本控制字节 'C'
// 时置位（text_layer.go 的 TextFlagClick 分支），applyAdvance 在本帧推进时
// 消费（清空）。而"玩家点击了正在逐字显示的那句"只有宿主（手势层）知道，
// 内核无从推断，因此必须有这个注入入口，否则 TEXTINFO[CLICK] 恒 0。
//
// 参考实现：yu-rt 的 Vm::set_text_click（crates/yu-rt/src/vm.rs:1545）就是
// 直接 `self.text.click = click`；消费者是 handlers.rs:5317 的 op_textinfo
// （`"CLICK" => i64::from(self.text.click)`）。Go 侧消费者为
// handlers_extra.go 的 opTextinfo（读 ClickWaiting()）。
//
// 与 layout 内部翻转的关系：两者都写同一个字段，是**覆盖**语义而非或运算——
// 与参考一致。宿主注入只表达"当前是否停在点击等待"，随后由 applyAdvance
// 在下一帧推进时清掉，不会和 'C' 标志的置位互相累积。
func (t *TextState) SetClick(click bool) { t.Click = click }

// ClearPendingFlag 报告是否需要清缓冲。
func (t *TextState) ClearPendingFlag() bool { return t.ClearPending }

// ClearSeqValue 返回清屏代数。
func (t *TextState) ClearSeqValue() uint64 { return t.ClearSeq }

// PageClearSeqValue 返回换页代数（宿主据此丢弃旧页文字）。
func (t *TextState) PageClearSeqValue() uint64 { return t.PageClearSeq }

// LineComplete 报告当前显示段是否已消费到缓冲末尾。
func (t *TextState) LineComplete() bool { return t.revealFlags >= len(t.Flags) }

// RevealComplete 是“显示段已到尾且不在点击等待”的严格判据。
//
// 注意它**不是**调度器的恢复判据：参考 `Vm::text_reveal_complete` 只在
// 自动模式读标志游标（`0x404818`：游标 >= 总数），点击状态由
// `FUN_004046fc` 的按钮分支单独处理。保留本方法供既有显式 Click API
// 测试与 TEXTINFO 诊断使用；调度器走 [TextState.RefRevealComplete]。
func (t *TextState) RevealComplete() bool { return t.LineComplete() && !t.Click }

// RefRevealComplete 是参考 `Engine::text_reveal_complete` 的调度恢复判据。
//
// `noWindowCompletes` = 5xx 商业族（0.500..=0.555）：
//   - 5xx：无目标层时官方 `FUN_00404914` 入口直接返回、不推进任何标志，
//     视同本显示段已完成（否则启动定义链在 `TEXT[ID]` 之前跑
//     `WORD`/`RETURNCODE` 会永久停住，DIV-RT-066）；
//   - 旧版（0.495 及更早）：保持原来的“无窗口任务挂起”行为，即只看标志
//     游标是否到头 —— 不能因为引入 5xx 钩子改掉旧版语义
//     （v555 isolation audit U2）。
func (t *TextState) RefRevealComplete(noWindowCompletes bool) bool {
	if noWindowCompletes && !t.hasWindow {
		return true
	}
	return t.LineComplete()
}

// HasWindow 报告是否已注入目标层表面尺寸（官方 `state+0x00` 已解析）。
func (t *TextState) HasWindow() bool { return t.hasWindow }

// RevealFlags 返回当前显示段的 `_TEXT_FLAG` 游标（引擎 `+0x6c`）。
func (t *TextState) RevealFlags() int { return t.revealFlags }

// RevealBytes 返回当前显示段已布局的字节数（引擎 `+0x68`）。
func (t *TextState) RevealBytes() int { return t.revealBytes }

// FlagCount 返回当前待显示缓冲的标志总数（引擎 `+0x64`）。
func (t *TextState) FlagCount() int { return len(t.Flags) }

// StepCount 返回当前页已提交步骤数（增量拉取游标上限）。
func (t *TextState) StepCount() int { return len(t.steps) }

// SkipMode 报告引擎 `0x801c70` 快进位（诊断/定时呈现检查点用）。
func (t *TextState) SkipMode() bool { return t.skipMode }

// AppendText 追加一段文本（按 codec 写 '1'/'2' 与逐字符快照）。
func (t *TextState) AppendText(bytes []byte) {
	if len(bytes) == 0 {
		return
	}
	t.Bytes = append(t.Bytes, bytes...)
	wait := int32(t.WaitMS)
	for i := 0; i < len(bytes); {
		lead := t.Codec.IsLead(bytes[i])
		width := 1
		if t.Codec == format.CodecUTF8 {
			width = t.Codec.CharLenAt(bytes, i)
			lead = width > 1
		} else if lead {
			width = 2
		}
		delay := wait
		if !lead {
			delay = wait / 2
		}
		if lead {
			t.Flags = append(t.Flags, TextFlagFull)
		} else {
			t.Flags = append(t.Flags, TextFlagHalf)
		}
		t.Cells = append(t.Cells, TextCell{
			Width: int16(clampInt32(t.Font.SX, 0, 0x100)), Height: int16(clampInt32(t.Font.SY, 0, 0x100)),
			Delay: int16(delay), FG: t.Font.Color, BG: t.Font.Color2,
			Antialias: t.Font.Antialias, Gradation: t.Font.Gradation, Bold: t.Font.Bold,
		})
		i += width
	}
}

// PushFlag 追加一个控制标志（不写宽高表）。
func (t *TextState) PushFlag(b byte) {
	t.Flags = append(t.Flags, b)
	t.Cells = append(t.Cells, TextCell{})
}

// PushFlagSized 追加带当前 SX/SY 的控制标志。
func (t *TextState) PushFlagSized(b byte) {
	t.Flags = append(t.Flags, b)
	t.Cells = append(t.Cells, TextCell{
		Width: int16(clampInt32(t.Font.SX, 0, 0x100)), Height: int16(clampInt32(t.Font.SY, 0, 0x100)),
	})
}

// Clear 处理 TEXT[CLEAR=1]：只清待显示缓冲与游标，不动光标/点击/已提交字形。
func (t *TextState) Clear() {
	t.resetPending()
	t.ClearPending = false
	t.ClearSeq++
}

// ConsumeClearRequest 在任务从文本等待恢复时消费清缓冲请求。
func (t *TextState) ConsumeClearRequest() {
	if t.ClearPending {
		t.resetPending()
		t.ClearPending = false
	}
}

func (t *TextState) resetPending() {
	t.Bytes = t.Bytes[:0]
	t.Flags = t.Flags[:0]
	t.Cells = t.Cells[:0]
	t.revealFlags = 0
	t.revealBytes = 0
	t.timerReset = true
}

// ResetSurfaceEpoch 切换目标层时重置已提交字形，避免把旧层字形重放进新层。
func (t *TextState) ResetSurfaceEpoch() {
	t.PageClearSeq++
	t.steps = t.steps[:0]
}

// AdvanceReveal 按官方 FUN_004046fc 推进本帧文本。
// 返回未知标志字节（0 表示正常）。
func (t *TextState) AdvanceReveal(nowMS uint32, click, skip bool) byte {
	if t.OutputStream != 1 {
		return 0
	}
	if !t.hasWindow {
		return 0
	}
	t.applyAdvance(skip)
	bad := t.layout(nowMS)
	t.applyAdvance(click || skip)
	if bad == 0 && t.LineComplete() && t.revealFlags > 0 {
		t.ClearPending = true
	}
	return bad
}

func (t *TextState) applyAdvance(advance bool) {
	if !advance {
		return
	}
	if t.Click {
		t.timerReset = true
		t.Click = false
		// 参考 `self.reveal_flags.saturating_add(1)`:即使游标已到末尾也前移
		// 一格（排到 len+1）。line_complete/layout 都用 >= 比较，结果相同；
		// 保持与参考一致的内部数值便于对拍诊断。
		t.revealFlags++
	} else if !t.LineComplete() {
		t.skipMode = true
	}
}

func (t *TextState) layout(nowMS uint32) byte {
	for {
		if t.revealFlags >= len(t.Flags) {
			t.skipMode = false
			return 0
		}
		if t.timerReset {
			t.timerReset = false
			t.lastCharMS = nowMS
		}
		idx := t.revealFlags
		switch t.Flags[idx] {
		case TextFlagHalf, TextFlagFull:
			if !t.timingGate(nowMS) {
				return 0
			}
			if t.wrapOrStop() {
				t.revealFlags++
				continue
			}
			if !t.drawCurrent() {
				return 0
			}
			t.revealFlags++
		case TextFlagClick:
			t.Click = true
			t.skipMode = false
			return 0
		case TextFlagEnd:
			t.revealFlags++
		case TextFlagPage, TextFlagClickPage:
			t.cursorX = 0
			t.cursorY = 0
			t.PageClearSeq++
			t.steps = t.steps[:0]
			t.steps = append(t.steps, TextStep{Kind: TextStepPageClear})
			t.revealFlags++
		case TextFlagReturn, TextFlagClickReturn:
			t.cursorX = 0
			t.cursorY += int64(t.cell(idx).Height)
			t.revealFlags++
		default:
			return t.Flags[idx]
		}
	}
}

func (t *TextState) timingGate(nowMS uint32) bool {
	if t.skipMode || t.revealBytes == 0 {
		return true
	}
	// 参考 `i32::from(cell.delay) as u32`:延迟先按 **i32 符号**扩展再转 u32。
	// 负延迟因此变成极大 u32（永远等不到下一字），而不是 Go 旧写的
	// uint16 截断后再转正的小值。逐字符快照来自 i16，这里经 int32 复刻。
	delay := uint32(int32(t.cell(t.revealFlags).Delay))
	if nowMS-t.lastCharMS < delay {
		return false
	}
	t.lastCharMS += delay
	return true
}

func (t *TextState) cell(idx int) TextCell {
	if idx < 0 || idx >= len(t.Cells) {
		return TextCell{}
	}
	return t.Cells[idx]
}

func (t *TextState) bytesAt(off int) [2]byte {
	var out [2]byte
	if off >= 0 && off < len(t.Bytes) {
		out[0] = t.Bytes[off]
	}
	if off+1 >= 0 && off+1 < len(t.Bytes) {
		out[1] = t.Bytes[off+1]
	}
	return out
}

// advance 是字符的显示宽度步进（全角 = SX，半角 = SX/2）。
func textAdvance(cell TextCell, full bool) int64 {
	sx := int64(cell.Width)
	if sx < 0 {
		sx = 0
	}
	if full {
		return sx
	}
	return sx / 2
}

func (t *TextState) drawSpan(length, styleIdx int) bool {
	start := t.revealBytes
	end := start + length
	if end > len(t.Bytes) || end < start {
		return false
	}
	full := length >= 2
	cell := t.cell(styleIdx)
	bytes := append([]byte(nil), t.Bytes[start:end]...)
	t.steps = append(t.steps, TextStep{Kind: TextStepGlyph, Glyph: TextGlyphDraw{
		Codec: t.Codec, Bytes: bytes, Full: full, X: t.cursorX, Y: t.cursorY,
		Width: cell.Width, Height: cell.Height, FG: cell.FG, BG: cell.BG,
		Antialias: cell.Antialias != 0, Gradation: cell.Gradation, Bold: cell.Bold != 0,
		DrawMode: t.Font.DrawMode, BNO: t.Font.BNO,
	}})
	t.cursorX += textAdvance(cell, full)
	t.revealBytes = end
	return true
}

func (t *TextState) drawCurrent() bool {
	if t.revealFlags >= len(t.Flags) {
		return false
	}
	length := 1
	if t.Codec == format.CodecUTF8 {
		length = t.Codec.CharLenAt(t.Bytes, t.revealBytes)
	} else if t.Flags[t.revealFlags] == TextFlagFull {
		length = 2
	}
	return t.drawSpan(length, t.revealFlags)
}

// wrapOrStop 实现 FUN_00404c60。返回 true = 当前字符不再由调用方绘制。
func (t *TextState) wrapOrStop() bool {
	if !t.hasWindow {
		return true
	}
	width, height := t.window[0], t.window[1]
	idx := t.revealFlags
	if t.revealBytes > len(t.Bytes) {
		t.revealBytes = len(t.Bytes)
	}
	cur := t.cell(idx)
	nextH := int64(t.cell(idx + 1).Height)
	if height <= t.cursorY+2+nextH {
		t.revealBytes = len(t.Bytes)
		return true
	}
	w := int64(cur.Width)
	legacyWrap := t.Codec != format.CodecUTF8
	if !legacyWrap {
		w = textAdvance(cur, t.Flags[idx] == TextFlagFull)
	}
	if w < 0 {
		w = 0
	}
	if t.cursorX+2+w >= width {
		return t.wrapLine(idx)
	}
	// The kinsoku tables contain raw CP932 pairs. Applying this special
	// two-byte draw to UTF-8 can cut a character in the middle.
	if !legacyWrap {
		return false
	}
	if t.cursorX+2+2*w < width {
		if width <= t.cursorX+2+4*w && t.Flags[idx] == TextFlagFull {
			if t.bytesAt(t.revealBytes) == kinsokuPairHead &&
				idx+2 < len(t.Flags) && t.Flags[idx+2] == TextFlagFull &&
				t.bytesAt(t.revealBytes+2) == kinsokuPairTail {
				t.drawSpan(2, idx)
				t.drawSpan(2, idx)
				return true
			}
			if containsPair(kinsokuLineEnd, t.bytesAt(t.revealBytes)) {
				return t.wrapLine(idx)
			}
		}
		return false
	}
	if t.Flags[idx] == TextFlagFull && containsPair(kinsokuLineStart, t.bytesAt(t.revealBytes)) {
		t.drawSpan(2, idx)
		return true
	}
	return t.wrapLine(idx)
}

func (t *TextState) wrapLine(idx int) bool {
	if !t.hasWindow {
		return true
	}
	height := t.window[1]
	t.cursorX = 0
	t.cursorY += int64(t.cell(idx).Height)
	if height <= t.cursorY+2+int64(t.cell(idx+1).Height) {
		t.revealBytes = len(t.Bytes)
		return true
	}
	return false
}

func containsPair(list [][2]byte, pair [2]byte) bool {
	for _, p := range list {
		if p == pair {
			return true
		}
	}
	return false
}

// SetOutputMode 设置 TEXT[OUTPUTMODE]（只存低字节）。
func (t *TextState) SetOutputMode(v int64) { t.OutputStream = uint8(v) }

// SetButton 处理 CLICKBUTTONn/SKIPBUTTONn：0 = 解除分配（0x3ff）。
func SetTextButton(slot *int64, v int64) {
	if v == 0 {
		*slot = 0x3ff
		return
	}
	*slot = v
}

// ClickButtons/SkipButtons 是输入层判断推进按钮的配置。
func (t *TextState) ClickButtons() [4]int64 { return t.clickButtons }
func (t *TextState) SkipButtons() [4]int64  { return t.skipButtons }

// SetClickButton 写 CLICKBUTTONn（1 基槽 1..4）。
func (t *TextState) SetClickButton(slot int, v int64) {
	if slot >= 1 && slot <= 4 {
		SetTextButton(&t.clickButtons[slot-1], v)
	}
}

// SetSkipButton 写 SKIPBUTTONn。
func (t *TextState) SetSkipButton(slot int, v int64) {
	if slot >= 1 && slot <= 4 {
		SetTextButton(&t.skipButtons[slot-1], v)
	}
}

// FontParam 读取当前 FONT 子集值（相对赋值用）。
func (t *TextState) FontParam(name string) (int64, bool) {
	switch name {
	case "SX":
		return int64(t.Font.SX), true
	case "SY":
		return int64(t.Font.SY), true
	case "COLOR":
		return int64(t.Font.Color), true
	case "COLOR2":
		return int64(t.Font.Color2), true
	case "ANTIALIASING":
		return int64(t.Font.Antialias), true
	case "GRADATION":
		return int64(t.Font.Gradation), true
	case "BOLD":
		return int64(t.Font.Bold), true
	case "DRAWMODE":
		return int64(t.Font.DrawMode), true
	case "BNO":
		return int64(t.Font.BNO), true
	}
	return 0, false
}

// ApplyFontParam 写 FONT 参数到文本状态子集。
func (t *TextState) ApplyFontParam(name string, value int64) {
	switch name {
	case "SX":
		t.Font.SX = clampInt32(int32(value), 0, 0x100)
	case "SY":
		t.Font.SY = clampInt32(int32(value), 0, 0x100)
	case "COLOR":
		t.Font.Color = uint32(value) & 0x00FFFFFF
	case "COLOR2":
		t.Font.Color2 = uint32(value) & 0x00FFFFFF
	case "ANTIALIASING":
		t.Font.Antialias = byte(value)
	case "GRADATION":
		t.Font.Gradation = byte(clampInt32(int32(value), 0, 8))
	case "BOLD":
		t.Font.Bold = byte(value)
	case "DRAWMODE":
		t.Font.DrawMode = byte(clampInt32(int32(value), 0, 1))
	case "BNO":
		t.Font.BNO = byte(value)
	}
}

// PendingText 返回 $_TEXT 的待显示缓冲文本（用于系统变量读取）。
func (t *TextState) PendingText() []byte { return t.Bytes }

// FlagsView 返回 $_TEXT_FLAG。
func (t *TextState) FlagsView() []byte { return t.Flags }

// PendingTextString returns the current $_TEXT buffer decoded as one byte stream.
// Decoding the whole buffer preserves multibyte boundaries between TEXT/WORD commands.
func (t *TextState) PendingTextString() string { return t.Codec.Decode(t.Bytes) }

// VisibleText returns committed glyph text for diagnostics; it is not $_TEXT.
func (t *TextState) VisibleText() string {
	var b strings.Builder
	for _, step := range t.steps {
		if step.Kind != TextStepGlyph {
			continue
		}
		b.WriteString(t.Codec.Decode(step.Glyph.Bytes))
	}
	return b.String()
}

// GraphicsFrame borrows the current page's paint steps. The caller consumes
// them before advancing the VM again; a new page or layer starts at step zero.
func (t *TextState) GraphicsFrame(from int, page uint64) GfxTextFrame {
	if page != t.PageClearSeq || from < 0 || from > len(t.steps) {
		from = 0
	}
	return GfxTextFrame{
		LayerID: t.LayerID, Bytes: t.Bytes, Flags: t.Flags,
		FirstStep: from, PageClearSeq: t.PageClearSeq, Steps: t.steps[from:],
	}
}

// TextRuns 把当前页已提交字形投影为宿主文本 run。
//
// 坐标保持引擎像素；Y 是基线（引擎 + 字形高）。Flutter 的字体 ascent
// 与旧内嵌字体不同，按 baseline 对齐能让整行不上下漂移。
func (t *TextState) TextRuns() []TextRun {
	if len(t.steps) == 0 {
		return nil
	}
	// 找到最近的换页点：旧页字形不能重放。
	start := 0
	for i := len(t.steps) - 1; i >= 0; i-- {
		if t.steps[i].Kind == TextStepPageClear {
			start = i + 1
			break
		}
	}
	out := make([]TextRun, 0, len(t.steps)-start)
	for i := start; i < len(t.steps); i++ {
		step := &t.steps[i]
		if step.Kind != TextStepGlyph {
			continue
		}
		g := &step.Glyph
		size := int32(g.Height)
		if size <= 0 {
			size = 16
		}
		out = append(out, TextRun{
			Text:      t.Codec.Decode(g.Bytes),
			X:         int32(g.X),
			Y:         int32(g.Y) + size,
			Size:      size,
			Color:     0xFF000000 | (g.FG & 0x00FFFFFF),
			Color2:    0xFF000000 | (g.BG & 0x00FFFFFF),
			HasColor2: true,
			Gradation: uint32(g.Gradation),
			Bold:      g.Bold,
		})
	}
	return out
}

// LayoutText 是宿主兜底用的简单折行（不属于引擎语义）。
func LayoutText(raw []byte, codec format.Codec) []TextRun {
	s := codec.Decode(raw)
	if s == "" {
		return nil
	}
	return []TextRun{{Text: s, X: 0, Y: 20, Size: 16, Color: 0xFFFFFFFF}}
}

func clampInt32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
