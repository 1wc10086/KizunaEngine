package resource

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Text 文本版式/显字状态机 (text_manager.rs TextItem/TextManager 的非栅格子集)。
// 栅格化 (fontdue/ab_glyph 轮廓、像素面、reveal 队列矩形) 全部不在本包：
// TextLine 只给版式结果 (文本/基线位置/颜色)，最终上屏由 session 的文本渲染完成。
//
// 字段映射 (Rust TextItem → 本包)：offset_x/y→OffsetX/Y，x/y→PosX/PosY，w/h→W/H，
// text_font_idx1→Style.FontIndex/FontIdx1，text_font_idx2→FontIdx2，text_size1→Style.Size/Size1，
// text_size2→Size2，outline_size1→Style.OutlineSize/OutlineSize1，outline_size2→OutlineSize2，
// shadow_distance→Style.ShadowDist，color1/2/3→Style.Color1/2/3 (0xAARRGGBB)，
// main_gap_x→Style.HorizontalSpace/MainGapX，line_gap_y→Style.VerticalSpace/LineGapY，
// line_start_x→LineStartX，wrap_reserve_right→WrapReserveRight，ruby_gap_x/ruby_extra_y→RubyGapX/RubyExtraY，
// skip_mode→Style.Skip/SkipMode，is_suspended→Suspend，speed→Style.Speed，loaded→Loaded，
// dirty/layout_dirty→Dirty/LayoutDirty，total_chars→TotalRunes/UnitCols (Rust 为像素列，
// 本包以每个 rune 的逻辑列宽折算，VisibleRunes 仍是 rune 数)，
// visible_chars→VisibleRunes/visibleCols，wait_points→WaitPoints，elapsed→ElapsedMS。
// 省略：pixel_buffer/full_buffer/reveal_queue/surface_* (栅格面)，content_items (内部 token 不外露)，
// sync_wait_thread/active (线程同步属 session)，render_scale/HiDPI (宿主缩放属 session)。

// TextStyle 是可路由的样式束 (契约字段，canonical 存储见各 Setter 的同步说明)。
type TextStyle struct {
	FontIndex       int32
	Size            int32
	Color1          uint32 // 0xAARRGGBB 主色
	Color2          uint32 // 0xAARRGGBB 描边色
	Color3          uint32 // 0xAARRGGBB 阴影色
	HorizontalSpace int32
	VerticalSpace   int32
	ShadowDist      int32
	OutlineSize     int32
	Speed           int32
	Skip            bool
}

// TextRubyRun 是 ruby(mode2) 注音的一小段版式结果：注音块排在基字上方，
// 横向在基字总宽内居中 (text_manager.rs 3006-3070)。X 为左端，Y 为注音基线。
type TextRubyRun struct {
	Text      string
	X, Y      int32
	Size      int32
	Font      int32
	BaseEnd   int // Number of base runes that must be visible on this line.
	Outline   int32
	Color     uint32
	Color2    uint32
	HasColor2 bool
}

// TextGlyph stores a positioned glyph or an atomic bitmap gaiji. BaseEnd
// shares the reveal count with the text and ruby runs on the same line.
type TextGlyph struct {
	Rune          rune
	Gaiji         string
	X, Y          int32
	BaseEnd       int
	GaijiSize     uint8
}

// TextMetrics measures a single glyph at the same effective size used by the
// rasterizer. A nil hook preserves layout for headless clients without fonts.
type TextMetrics func(fontID int32, glyph rune, size float32) (advance, ascent int32, ok bool)

// TextLine 是版式后的一行。Y 为基线 (与 engine 的 TextRun 基线约定一致)：
// 格顶从 PosY 起 (ruby 模式 2 先留注音块)，基线 = 格顶 + ascent 近似，
// 行距 = ruby 块 + 主字号 + LineGapY (Rust layout 2702-2716)。
type TextLine struct {
	Text      string
	X, Y      int32
	Size      int32
	Color     uint32
	Color2    uint32
	HasColor2 bool
	StyleFont int32
	Ruby      string        // ruby(mode2) 的注音累积，普通行为空 (兼容字段)
	Glyphs    []TextGlyph
	RubyRuns  []TextRubyRun // ruby(mode2) 的逐字版式 (位置/字号/字体/描边)
}

// WaitPoint 是 {n} 等待点 (text_manager.rs wait_points)：Pos 为全局 rune 位，MS<0 为特殊等待。
type WaitPoint struct {
	Pos int
	MS  int32
}

// TextManager 是单槽文本状态机 (Rust 的 32 槽由 session 以 [32]*TextManager 或逐槽实例承载)。
type TextManager struct {
	VisualRevision uint64
	Measure        TextMetrics
	Style        TextStyle
	PosX, PosY   int32
	W, H         int32
	ContentLines []TextLine
	VisibleRunes int
	TotalRunes   int
	Suspend      bool
	SuspendChr   string
	Format       int32

	// Rust TextItem 余字段
	OffsetX, OffsetY           int32
	FontIdx1, FontIdx2         int32
	Size1, Size2               int32
	OutlineSize1, OutlineSize2 int32
	MainGapX, LineGapY         int32
	LineStartX                 int32
	WrapReserveRight           int32
	RubyGapX, RubyExtraY       int32
	SpecialUnitMode            uint8
	RubyTextMode               uint8
	WaitControlMode            uint8
	SkipMode                   uint8
	LineHeadForbiddenChars     string
	ContentText                string // 最近一次 Print 的原始入参 (重解析用)
	LastPrintText              string // 供 session 的 Text() 读取 (同 ContentText)
	Loaded                     bool
	Dirty                      bool
	LayoutDirty                bool
	ElapsedMS                  uint32
	WaitPoints                 []WaitPoint
	NextWaitIndex              int
	PendingWaitMS              uint32
	PendingSpecialWait         bool
	RevealCarry                int64
	// GlobalSpeed 是 Speed<0 时的全局速度 (Rust global_var0 的落点)，由 session 填 (字符/秒)。
	GlobalSpeed int32
	// ReleaseSpecialWait 为真时 Tick 放行 PendingSpecialWait (Rust tick 的 release_special_wait 参数落点)。
	ReleaseSpecialWait bool
	// UnitCols 是每个可见 rune 的逻辑列宽 (与 ContentLines 的 rune 顺序一致)。
	// Rust 的显字预算按去掉透明像素后的列计 (total_chars/visible_chars)；本包不栅格化，
	// 用等宽近似的 advance 当列宽，VisibleRunes 保持 rune 计数，由 visibleCols 折算。
	UnitCols []int32
	// Gaiji 是外字表 (由 session 注入；nil 时 <...> 按内文字符测量)。
	Gaiji *GaijiManager
	// visibleCols 是已揭示的逻辑列数 (canonical 显字位置；VisibleRunes 是它的 rune 折算值)。
	visibleCols int64
}

// NewTextManager 建未装载的空文本 (需先 SetBuff 才会按 Rust 默认值就绪)。
func NewTextManager() *TextManager { return &TextManager{} }

// effectiveSpeed 解析当前显字速度 (字符/秒)：负值走 GlobalSpeed。
func (tm *TextManager) effectiveSpeed() int32 {
	s := tm.Style.Speed
	if s < 0 {
		return tm.GlobalSpeed
	}
	return s
}

// EffectiveSpeed 导出版。
func (tm *TextManager) EffectiveSpeed() int32 { return tm.effectiveSpeed() }

// SetGlobalSpeed 灌入全局显字速度 (Rust global_var0)：Speed<0 时 effectiveSpeed 取它。
// 由 session 每帧填入，资源层不自行推导。
func (tm *TextManager) SetGlobalSpeed(v int32) { tm.GlobalSpeed = v }

// SetGaijiManager 注入外字表 (Rust layout 从资源总线取 GaijiManager)：
// <...> 特殊单元命中时按图形宽度推进。
func (tm *TextManager) SetGaijiManager(gm *GaijiManager) { tm.Gaiji = gm }

// normalizeRevealSpeed 照 Rust normalize_reveal_speed_units：1..=10 是“千分之一”刻度，
// ×1000 归一到列/秒；其余原样 (0/负值保持，供全显分支判断)。
func normalizeRevealSpeed(s int32) int64 {
	if s >= 1 && s <= 10 {
		return int64(s) * 1000
	}
	return int64(s)
}

// SetBuff 装载槽并按 Rust set_text_buff 重置：字体默认 -2、Size1=16/Size2=12、其余样式归零、
// 位置归零、Speed=0、清内容与显字状态。OffsetX/Y 按 Rust 不重置。
func (tm *TextManager) SetBuff(w, h int32) {
	tm.VisualRevision++
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	tm.W, tm.H = w, h
	// Rust set_text_buff 不重置三色，保留先设的颜色。
	keepC1, keepC2, keepC3 := tm.Style.Color1, tm.Style.Color2, tm.Style.Color3
	tm.Style = TextStyle{FontIndex: -2, Size: 16, Color1: keepC1, Color2: keepC2, Color3: keepC3}
	tm.FontIdx1, tm.FontIdx2 = -2, -2
	tm.Size1, tm.Size2 = 16, 12
	tm.OutlineSize1, tm.OutlineSize2 = 0, 0
	tm.MainGapX, tm.LineGapY = 0, 0
	tm.LineStartX, tm.WrapReserveRight = 0, 0
	tm.RubyGapX, tm.RubyExtraY = 0, 0
	tm.SpecialUnitMode, tm.RubyTextMode, tm.WaitControlMode = 0, 0, 0
	tm.SkipMode = 0
	tm.Suspend = false
	tm.PosX, tm.PosY = 0, 0
	tm.LineHeadForbiddenChars = ""
	// SuspendChr 在 Rust set_text_buff 中不清；本包一并清空以免残留误判，属本包约定。
	tm.SuspendChr = ""
	tm.ContentLines = nil
	tm.ContentText = ""
	tm.LastPrintText = ""
	tm.TotalRunes, tm.VisibleRunes = 0, 0
	tm.WaitPoints = nil
	tm.NextWaitIndex = 0
	tm.PendingWaitMS = 0
	tm.PendingSpecialWait = false
	tm.RevealCarry = 0
	tm.UnitCols = nil
	tm.visibleCols = 0
	tm.ElapsedMS = 0
	tm.Loaded = true
	tm.LayoutDirty = true
	tm.Dirty = true
}

// ClearText 清空内容与显字 (Rust set_text_clear)：仅 Loaded 时生效，槽保持 Loaded。
func (tm *TextManager) ClearText() {
	tm.VisualRevision++
	if !tm.Loaded {
		return
	}
	tm.ContentLines = nil
	tm.ContentText = ""
	tm.LastPrintText = ""
	tm.TotalRunes, tm.VisibleRunes = 0, 0
	tm.WaitPoints = nil
	tm.ElapsedMS = 0
	tm.NextWaitIndex = 0
	tm.PendingWaitMS = 0
	tm.PendingSpecialWait = false
	tm.RevealCarry = 0
	tm.UnitCols = nil
	tm.visibleCols = 0
	tm.LayoutDirty = false
	tm.Dirty = true
}

// SetColor 按 0 起的槽号设色：0→Color1，1→Color2，2→Color3 (3 亦映射 Color3 兼容 1 起编号的调用方)。
func (tm *TextManager) SetColor(idx int32, c uint32) {
	switch idx {
	case 0:
		tm.Style.Color1 = c
	case 1:
		tm.Style.Color2 = c
	case 2, 3:
		tm.Style.Color3 = c
	default:
		return
	}
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetColor1/2/3 是显式版 (Rust set_text_color1/2/3)。
func (tm *TextManager) SetColor1(c uint32) {
	tm.Style.Color1 = c
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetColor2 同 SetColor1。
func (tm *TextManager) SetColor2(c uint32) {
	tm.Style.Color2 = c
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetColor3 同 SetColor1。
func (tm *TextManager) SetColor3(c uint32) {
	tm.Style.Color3 = c
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetFont 设主字体 id (同步 FontIdx1；负 id 为 FONTFACE_* 约定原样存入)。
func (tm *TextManager) SetFont(idx int32) {
	tm.Style.FontIndex = idx
	tm.FontIdx1 = idx
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetFontIdx2 设次字体 id (注音/描边用，Rust text_font_idx2)。
func (tm *TextManager) SetFontIdx2(idx int32) {
	tm.FontIdx2 = idx
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetSize 设主字号 (Style.Size 与 Size1 同步)。
func (tm *TextManager) SetSize(size int32) {
	tm.Style.Size = size
	tm.Size1 = size
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetSize2 设注音字号 (Size2)。
func (tm *TextManager) SetSize2(size int32) {
	tm.Size2 = size
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetOutlineSize 设主描边 (Style.OutlineSize 与 OutlineSize1 同步)。
func (tm *TextManager) SetOutlineSize(v int32) {
	tm.Style.OutlineSize = v
	tm.OutlineSize1 = v
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetOutlineSize2 设次描边。
func (tm *TextManager) SetOutlineSize2(v int32) {
	tm.OutlineSize2 = v
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetShadowDist 设阴影距离 (照 Rust 参与 GDI 字号与步进修正：
// effective_gdi_font_size/layout_extra_advance_px)。
func (tm *TextManager) SetShadowDist(v int32) {
	tm.Style.ShadowDist = v
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetPos 设版式起点 (PosX/PosY 为左上原点，行基线由 Print 推导)。
func (tm *TextManager) SetPos(x, y int32) {
	tm.SetPosX(x)
	tm.SetPosY(y)
}

// SetPosX 只设横向起点 (Rust set_text_pos_x)；TextPos 的 x 缺失时不能动 y。
func (tm *TextManager) SetPosX(x int32) {
	tm.PosX = x
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetPosY 只设纵向起点 (Rust set_text_pos_y)。
func (tm *TextManager) SetPosY(y int32) {
	tm.PosY = y
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetSpace 设字间距：h=主横间距 (MainGapX)，v=行纵间距 (LineGapY)，同步进 Style。
func (tm *TextManager) SetSpace(h, v int32) {
	tm.SetHorizontalSpace(h)
	tm.SetVerticalSpace(v)
}

// SetHorizontalSpace 只设主横间距 (Rust set_horizon_space)。
func (tm *TextManager) SetHorizontalSpace(h int32) {
	tm.Style.HorizontalSpace = h
	tm.MainGapX = h
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetVerticalSpace 只设行纵间距 (Rust set_vertical_space)。
func (tm *TextManager) SetVerticalSpace(v int32) {
	tm.Style.VerticalSpace = v
	tm.LineGapY = v
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetSpeed 设显字速度并按 Rust set_speed 重置显字预算：0 全显、非零从 0 起 (负值走 GlobalSpeed)。
func (tm *TextManager) SetSpeed(v int32) {
	tm.Style.Speed = v
	tm.ElapsedMS = 0
	tm.NextWaitIndex = 0
	tm.PendingWaitMS = 0
	tm.PendingSpecialWait = false
	tm.RevealCarry = 0
	if v == 0 {
		tm.VisibleRunes = tm.TotalRunes
		tm.visibleCols = tm.totalCols()
	} else {
		tm.VisibleRunes = 0
		tm.visibleCols = 0
	}
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetSkip 跳过显字 (契约语义：置真立即全显；Rust 中 skip 只解同步打印等待，Tick 仍渐进——见 Tick 说明)。
func (tm *TextManager) SetSkip(b bool) {
	tm.Style.Skip = b
	if b {
		tm.SkipMode = 1
	} else {
		tm.SkipMode = 0
	}
	if b && tm.Loaded {
		tm.VisibleRunes = tm.TotalRunes
		tm.visibleCols = tm.totalCols()
		tm.PendingWaitMS = 0
		tm.PendingSpecialWait = false
		tm.NextWaitIndex = len(tm.WaitPoints)
	}
}

// SetSkipMode 是 Rust 名版 (set_text_skip 的 u8 形态经 bool 化)。
func (tm *TextManager) SetSkipMode(b bool) { tm.SetSkip(b) }

// SetSuspend 暂停显字推进 (TextPause)。
func (tm *TextManager) SetSuspend(b bool) { tm.Suspend = b }

// SetSuspendChr 设禁则字符集。Rust quirk：set_text_suspend_chr 实际调 set_line_head_forbidden_chars，
// 两组字段在此同步 (全局约定按 Rust 的"文首禁用字"集合参与折行)。
func (tm *TextManager) SetSuspendChr(s string) {
	tm.SuspendChr = s
	tm.LineHeadForbiddenChars = s
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetLineHeadForbiddenChars 是显式版禁则设置。
func (tm *TextManager) SetLineHeadForbiddenChars(s string) {
	tm.LineHeadForbiddenChars = s
	tm.LayoutDirty = true
	tm.Dirty = true
}

// SetFormat 只存格式码 (契约 SetFormat(code))；六参版式用 ApplyFormat6。
func (tm *TextManager) SetFormat(code int32) { tm.Format = code }

// ApplyFormat6 照 TextManager::apply_text_format 施加六参版式
// (行纵距/主横距/右预留/首行起点/注音横距/注音纵距；lineStartX 大于 PosX 时抬升 PosX，照 Rust)。
func (tm *TextManager) ApplyFormat6(lineGapY, mainGapX, wrapReserveRight, lineStartX, rubyGapX, rubyExtraY int32) {
	tm.ApplyFormatPartial(&lineGapY, &mainGapX, &wrapReserveRight, &lineStartX, &rubyGapX, &rubyExtraY)
}

// ApplyFormatPartial 是 apply_text_format 的逐参版：Rust 每个参数是 Option，
// 只有非 nil 的参数才覆盖对应字段 (缺失/非法由调用方转成 nil 以保留旧值)。
// line_start_x 只在本次提供时才抬升 PosX，避免无关调用把 TextPos 设小的 x 又顶回去。
func (tm *TextManager) ApplyFormatPartial(lineGapY, mainGapX, wrapReserveRight, lineStartX, rubyGapX, rubyExtraY *int32) {
	if lineGapY != nil {
		tm.LineGapY = *lineGapY
		tm.Style.VerticalSpace = *lineGapY
	}
	if mainGapX != nil {
		tm.MainGapX = *mainGapX
		tm.Style.HorizontalSpace = *mainGapX
	}
	if wrapReserveRight != nil {
		tm.WrapReserveRight = *wrapReserveRight
	}
	if lineStartX != nil {
		tm.LineStartX = *lineStartX
		if tm.PosX < *lineStartX {
			tm.PosX = *lineStartX
		}
	}
	if rubyGapX != nil {
		tm.RubyGapX = *rubyGapX
	}
	if rubyExtraY != nil {
		tm.RubyExtraY = *rubyExtraY
	}
	tm.Dirty = true
}

// SetFormat6 是 ApplyFormat6 别名。
func (tm *TextManager) SetFormat6(lineGapY, mainGapX, wrapReserveRight, lineStartX, rubyGapX, rubyExtraY int32) {
	tm.ApplyFormat6(lineGapY, mainGapX, wrapReserveRight, lineStartX, rubyGapX, rubyExtraY)
}

// SetSpecialUnitMode 设 <...> 特殊单元模式并按 Rust 在有内容时重解析。
func (tm *TextManager) SetSpecialUnitMode(m uint8) {
	tm.SpecialUnitMode = m
	tm.reparse()
}

// SetRubyTextMode 设 [...] 注音模式 (0 不解析，1 只显基字，2+ 保留注音串) 并重解析。
func (tm *TextManager) SetRubyTextMode(m uint8) {
	tm.RubyTextMode = m
	tm.reparse()
}

// SetWaitControlMode 设 {n} 等待模式 (0 不解析，1 吞标记，2 生成等待点) 并重解析。
func (tm *TextManager) SetWaitControlMode(m uint8) {
	tm.WaitControlMode = m
	tm.reparse()
}

// SetFunctionMode 是 TextFunction(syscall) 的三模式合并入口 (special, ruby, wait)。
func (tm *TextManager) SetFunctionMode(special, ruby, wait uint8) {
	tm.SpecialUnitMode, tm.RubyTextMode, tm.WaitControlMode = special, ruby, wait
	tm.reparse()
}

func (tm *TextManager) reparse() {
	if tm.ContentText != "" {
		txt := tm.ContentText
		tm.Print(txt)
	}
}

// ShouldBlockOnPrint 是否应让脚本同步等待显字完成 (Rust should_use_sync_print_wait 的契约版)：
// 已装载、有效速度>0、非 Skip。Rust 此处不看 Suspend：TextPause 只冻结 Tick 推进，
// 打印仍要挂起等待线程，等解除暂停后才由 reveal 完成放行。
func (tm *TextManager) ShouldBlockOnPrint() bool {
	if tm == nil || !tm.Loaded {
		return false
	}
	if tm.Style.Skip {
		return false
	}
	return tm.effectiveSpeed() > 0
}

// IsRevealComplete 显字是否全部放行 (含等待点结算完毕)。
func (tm *TextManager) IsRevealComplete() bool {
	return tm.VisibleRunes >= tm.TotalRunes && tm.NextWaitIndex >= len(tm.WaitPoints) &&
		tm.PendingWaitMS == 0 && !tm.PendingSpecialWait
}

// BlocksScript 供 session 判断 TextWait：应阻塞且未完成时为真。
func (tm *TextManager) BlocksScript() bool {
	return tm.ShouldBlockOnPrint() && !tm.IsRevealComplete()
}

// --- Print 版式化 ---

type textToken struct {
	text      string // 可见文本 (已剥标记，ruby 基字已选定)
	ruby      string
	waitMS    int32
	isWait    bool
	isNL      bool
	isRuby    bool // [...] 注音项 (模式 2+，注音串可为空)
	isSpecial bool // <...> 特殊单元 (内文是外字键或普通内文)
}

// tokenizeText 照 text_manager.rs tokenize_content_text 的模式分支。
func (tm *TextManager) tokenizeText(s string) []textToken {
	chrs := []rune(s)
	var toks []textToken
	pushChar := func(c rune) {
		toks = append(toks, textToken{text: string(c)})
	}
	i := 0
	for i < len(chrs) {
		c := chrs[i]
		// [...] 注音
		if c == '[' && tm.RubyTextMode != 0 {
			bar, end := -1, -1
			for j := i + 1; j < len(chrs); j++ {
				if chrs[j] == '|' {
					bar = j
					break
				}
				if chrs[j] == ']' {
					break
				}
			}
			if bar >= 0 {
				for k := bar + 1; k < len(chrs); k++ {
					if chrs[k] == ']' {
						end = k
						break
					}
				}
			}
			if bar >= 0 && end >= 0 {
				ruby := string(chrs[i+1 : bar])
				base := string(chrs[bar+1 : end])
				if tm.RubyTextMode == 1 {
					for _, r := range base {
						pushChar(r)
					}
				} else {
					toks = append(toks, textToken{text: base, ruby: ruby, isRuby: true})
				}
				i = end + 1
				continue
			}
		}
		// {n} 等待控制
		if c == '{' && tm.WaitControlMode != 0 {
			end, digits := -1, ""
			for j := i + 1; j < len(chrs); j++ {
				if chrs[j] == '}' {
					end = j
					break
				}
				if chrs[j] < '0' || chrs[j] > '9' {
					break
				}
				digits += string(chrs[j])
			}
			// Rust：`{}`/空数字也成立，parse 失败或 0 → wait -1 (特殊等待)，非 0 饱和乘 100。
			if end >= 0 {
				if tm.WaitControlMode == 2 {
					n, err := strconv.ParseInt(digits, 10, 32)
					if err != nil {
						n = 0
					}
					ms := int32(-1)
					if n != 0 {
						if n > int64(math.MaxInt32)/100 {
							ms = math.MaxInt32
						} else {
							ms = int32(n) * 100
						}
					}
					toks = append(toks, textToken{isWait: true, waitMS: ms})
				}
				i = end + 1
				continue
			}
		}
		// <...> 特殊单元：内文是外字键；版式在 Print 中优先查 Gaiji 表取图形宽度，
		// 未命中才按普通内文字符测量 (Rust FontItem::SpecialUnit)。
		if c == '<' && tm.SpecialUnitMode != 0 {
			end := -1
			for j := i + 1; j < len(chrs); j++ {
				if chrs[j] == '>' {
					end = j
					break
				}
			}
			if end >= 0 {
				toks = append(toks, textToken{text: string(chrs[i+1 : end]), isSpecial: true})
				i = end + 1
				continue
			}
		}
		if c == '\n' {
			toks = append(toks, textToken{isNL: true})
			i++
			continue
		}
		// \r 不吞：Rust tokenize 把它当普通 Font 字形 (text_manager.rs 147)，排版照常测量。
		pushChar(c)
		i++
	}
	return toks
}

// isBuiltinProhibited 照 Rust is_builtin_line_start_prohibited 全集 (标点/小假名/踊り字类)。
func isBuiltinProhibited(c rune) bool {
	switch c {
	case ')', ']', '}', '）', '］', '｝', '〉', '》', '」', '』', '】', '〕', '〗', '〙', '〛',
		'﹂', '﹄', '｠', '»',
		'、', '。', '，', '．', '・', '：', '；', '！', '？', '!', '?',
		'ヽ', 'ヾ', 'ゝ', 'ゞ', '々', '〻', 'ー', '〜', '゠',
		'ぁ', 'ぃ', 'ぅ', 'ぇ', 'ぉ', 'っ', 'ゃ', 'ゅ', 'ょ', 'ゎ',
		'ァ', 'ィ', 'ゥ', 'ェ', 'ォ', 'ッ', 'ャ', 'ュ', 'ョ', 'ヮ', 'ヵ', 'ヶ':
		return true
	}
	return false
}

// --- 字体度量近似 (Kizuna 无字体文件) ---
//
// Rust 用 fontdue/ab_glyph 的真实 advance 与 ascent；本包只做版式、没有字体文件，
// 因此用“全角 1 em、半角 0.6 em”的等宽近似代替 advance_width，
// 但字号/描边/阴影的修正公式与步进结构完全照抄 text_manager.rs 1750-1807。

// layoutExtraAdvancePx 照 Rust layout_extra_advance_px：描边/阴影是 4× 掩码单位，
// 折算成最终步进的附加像素 ((2*outline + distance + 3) / 4)。
func layoutExtraAdvancePx(outline, distance int32) int32 {
	return (2*outline + distance + 3) / 4
}

// effectiveGDIFontSize 照 Rust effective_gdi_font_size：GDI 字号
// = 0.95*(size - outline/2 - shadow/4)，下限 1。
func effectiveGDIFontSize(size float32, outline, distance int32) float32 {
	eff := float32(0.95) * (size - float32(outline)*0.5 - float32(distance)*0.25)
	if eff < 1 {
		eff = 1
	}
	return eff
}

// monospaceAdvancePx 是无字体文件时对 fontdue advance_width 的等宽近似：
// 全角 1 em、半角 0.6 em (常见等宽字体的 advance 比例)，再照 Rust 取 ceil。
func monospaceAdvancePx(c rune, eff float32) int32 {
	em := float32(0.6)
	if isFullWidthRune(c) {
		em = 1
	}
	adv := int32(math.Ceil(float64(eff * em)))
	if adv < 1 {
		adv = 1
	}
	return adv
}

// charAdvancePx 照 Rust measure_char_advance：advance_width.ceil() + 描边/阴影附加。
func charAdvancePx(c rune, size float32, outline, distance int32) int32 {
	return monospaceAdvancePx(c, effectiveGDIFontSize(size, outline, distance)) + layoutExtraAdvancePx(outline, distance)
}

// stringAdvancePx 照 Rust measure_string_unit_advance：逐字 advance 之和。
func stringAdvancePx(s string, size float32, outline, distance int32) int32 {
	var adv int32
	for _, c := range s {
		adv += charAdvancePx(c, size, outline, distance)
	}
	return adv
}

// ascentPx 照 Rust baseline_from_cell_top：有字体度量取 ascent.ceil()，
// 无度量时回落 eff_size.ceil()；本包无字体文件，恒取后者。
func ascentPx(size float32, outline, distance int32) int32 {
	return int32(math.Ceil(float64(effectiveGDIFontSize(size, outline, distance))))
}

// slotForSize 把字号折成外字表的 size 槽 (Rust text_size1 as u8；0 → 16)。
func slotForSize(v int32) uint8 {
	if v <= 0 {
		return 16
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// isLineStartProhibited 照 Rust is_line_start_prohibited：自定义禁则 ∪ 内建禁则。
func (tm *TextManager) isLineStartProhibited(c rune) bool {
	return strings.ContainsRune(tm.LineHeadForbiddenChars, c) || isBuiltinProhibited(c)
}

// wrapLimitPx 照 Rust wrap_limit_px：W<=0 → 0 (不折行)；禁则字可放到整幅 W，
// 普通字放 W-wrap_reserve_right (下限 0)。
func (tm *TextManager) wrapLimitPx(c rune) int32 {
	w := tm.W
	if w <= 0 {
		return 0
	}
	if tm.isLineStartProhibited(c) {
		return w
	}
	limit := w - tm.WrapReserveRight
	if limit < 0 {
		limit = 0
	}
	return limit
}

// shouldWrapBeforeItem 照 Rust should_wrap_before_item：行内已有内容且本项有宽度，
// 且 pen_x+item_adv 超过上限时折行。first 缺省 (外字/空基字) 时上限取整幅 W。
func (tm *TextManager) shouldWrapBeforeItem(penX int32, lineHasAny bool, itemAdv int32, first rune, hasFirst bool) bool {
	if !lineHasAny || itemAdv <= 0 {
		return false
	}
	limit := tm.W
	if hasFirst {
		limit = tm.wrapLimitPx(first)
	}
	if limit <= 0 {
		return false
	}
	return penX+itemAdv > limit
}

// measureSpecialUnitAdvance 照 Rust measure_special_unit_advance：
// 外字命中取图形宽度 (GraphBuff::get_width)，否则按内文字符逐个测量。
func (tm *TextManager) measureSpecialUnitAdvance(s string, size float32, outline, distance int32, slot uint8) (int32, bool) {
	if tm.Gaiji != nil {
		if gb, ok := tm.Gaiji.GetTexture(s, slot); ok && gb != nil {
			return int32(gb.Width), true
		}
	}
	var advance int32
	for _, r := range s {
		advance += tm.measureAdvance(r, tm.Style.FontIndex, size, outline, distance)
	}
	return advance, false
}

func isFullWidthRune(c rune) bool {
	return (c >= 0x1100 && c <= 0x115F) || // 韩文 Jamo
		(c >= 0x2E80 && c <= 0xA4CF) || // CJK 部首/假名/汉字
		(c >= 0xAC00 && c <= 0xD7A3) || // 韩文音节
		(c >= 0xF900 && c <= 0xFAFF) ||
		(c >= 0xFE30 && c <= 0xFE6F) ||
		(c >= 0xFF00 && c <= 0xFF60) || // 全角形式
		(c >= 0xFFE0 && c <= 0xFFE6) ||
		(c >= 0x20000 && c <= 0x2FFFD) ||
		(c >= 0x30000 && c <= 0x3FFFD)
}

// EffectiveTextFontSize is shared by layout and the software text surface.
func EffectiveTextFontSize(size float32, outline, shadow int32) float32 {
	return effectiveGDIFontSize(size, outline, shadow)
}

func (tm *TextManager) measureAdvance(r rune, font int32, size float32, outline, shadow int32) int32 {
	if tm.Measure != nil {
		if advance, _, ok := tm.Measure(font, r, effectiveGDIFontSize(size, outline, shadow)); ok {
			return max(1, advance) + layoutExtraAdvancePx(outline, shadow)
		}
	}
	return charAdvancePx(r, size, outline, shadow)
}

func (tm *TextManager) measureAscent(font int32, size float32, outline, shadow int32) int32 {
	if tm.Measure != nil {
		if _, ascent, ok := tm.Measure(font, 'M', effectiveGDIFontSize(size, outline, shadow)); ok {
			return ascent
		}
	}
	return ascentPx(size, outline, shadow)
}

// Print 版式化文本并整体替换内容 (Rust parse_content_text + layout 的列预算语义)：
// 字宽/步进取 Rust 的 GDI 字号与描边/阴影修正近似 (charAdvancePx)，行高含 ruby 块，
// 折行照 wrap_limit_px (禁则字上限放宽到整幅 W)，{n} 模式2 生成等待点，
// ruby 模式2 的注音块在基字上方居中排布。显字预算以逻辑列计 (UnitCols)，
// VisibleRunes 仍是 rune 计数。
func (tm *TextManager) Print(text string) {
	tm.VisualRevision++
	toks := tm.tokenizeText(text)
	tm.ContentText = text
	tm.LastPrintText = text

	// 尺寸解析照 Rust layout (text_manager.rs 2670-2700)：主字号 0→16，
	// 注音字号 0→max(main*0.6, 8)。
	mainSize := float32(tm.Style.Size)
	if mainSize <= 0 {
		mainSize = 16
	}
	rubySize := float32(tm.Size2)
	if tm.Size2 == 0 {
		rubySize = mainSize * 0.6
		if rubySize < 8 {
			rubySize = 8
		}
	}
	outline1, outline2 := tm.Style.OutlineSize, tm.OutlineSize2
	shadow := tm.Style.ShadowDist
	// mainSlot 选外字表槽；ruby 槽只影响宿主选字体面，等宽近似不需要，注音字体已在 TextRubyRun 记录。
	mainSlot := slotForSize(tm.Style.Size)

	// Ruby 块只给 mode2 预留：行顶先是注音格，主字格顶 = 行顶 + ruby 块高，
	// 下一行 = 当前行 + ruby 块 + 主字号 + 行间距 (Rust 2702-2716)。
	rubyBlockH := int32(0)
	if tm.RubyTextMode == 2 {
		rubyBlockH = int32(math.Round(float64(rubySize))) + tm.RubyExtraY
	}
	lineH := rubyBlockH + int32(math.Round(float64(mainSize))) + tm.LineGapY

	lines := make([]TextLine, 0, 4)
	var waits []WaitPoint
	var unitCols []int32
	var cur []rune
	var curRuby string
	var curRubyRuns []TextRubyRun
	var glyphs []TextGlyph

	lineX := tm.PosX
	if lineX < tm.LineStartX {
		lineX = tm.LineStartX
	}
	penX := lineX
	penY := tm.PosY + rubyBlockH // 主字格顶
	mainAscent := tm.measureAscent(tm.Style.FontIndex, mainSize, outline1, shadow)
	rubyAscent := tm.measureAscent(tm.FontIdx2, rubySize, outline2, shadow)
	lineHasAny := false

	flush := func() {
		lines = append(lines, TextLine{
			Text: string(cur), X: lineX,
			Y:     penY + mainAscent,
			Size:  int32(mainSize),
			Color: tm.Style.Color1, Color2: tm.Style.Color2,
			HasColor2: tm.Style.Color2 != 0, StyleFont: tm.Style.FontIndex,
			Ruby: curRuby, RubyRuns: curRubyRuns, Glyphs: glyphs,
		})
		cur = cur[:0]
		curRuby = ""
		curRubyRuns = nil
		glyphs = nil
		lineHasAny = false
	}

	// 换行与折行共用：新行起点回到 LineStartX (Rust 2759/2856)。
	newLine := func() {
		flush()
		lineX = tm.LineStartX
		penX = lineX
		penY += lineH
	}

	appendRune := func(c rune, cols int32, drawGlyph bool) {
		cur = append(cur, c)
		if drawGlyph {
			glyphs = append(glyphs, TextGlyph{Rune: c, X: penX, Y: penY+mainAscent, BaseEnd: len(cur)})
		}
		// 列预算是绘制区域的宽度，永不为负 (负字间距仍推进笔位，但不倒扣预算)。
		budget := cols
		if budget < 0 {
			budget = 0
		}
		unitCols = append(unitCols, budget)
		penX += cols
		lineHasAny = true
	}

	for _, tk := range toks {
		switch {
		case tk.isWait:
			waits = append(waits, WaitPoint{Pos: len(unitCols), MS: tk.waitMS})
		case tk.isNL:
			newLine()
		case tk.isSpecial:
			adv, isGaiji := tm.measureSpecialUnitAdvance(tk.text, mainSize, outline1, shadow, mainSlot)
			if tm.shouldWrapBeforeItem(penX, lineHasAny, adv+tm.MainGapX, 0, false) {
				newLine()
			}
			runes := []rune(tk.text)
			if len(runes) == 0 {
				penX += adv + tm.MainGapX
				lineHasAny = true
				continue
			}
			if isGaiji {
				// 外字是整块图形：总列 = 图形宽 + 字间距，均摊到键文本的 rune 上。
				glyphs = append(glyphs, TextGlyph{Gaiji: tk.text, GaijiSize: mainSlot,
					X: penX, Y: penY+mainAscent, BaseEnd: len(cur)+len(runes)})
				total := int64(adv) + int64(tm.MainGapX)
				per := total / int64(len(runes))
				for i, c := range runes {
					cols := int32(per)
					if i == len(runes)-1 {
						cols += int32(total - per*int64(len(runes)))
					}
					appendRune(c, cols, false)
				}
			} else {
				for i, c := range runes {
					cols := tm.measureAdvance(c, tm.Style.FontIndex, mainSize, outline1, shadow)
					if i == len(runes)-1 {
						cols += tm.MainGapX
					}
					appendRune(c, cols, true)
				}
			}
		case tk.isRuby:
			base := []rune(tk.text)
			ruby := []rune(tk.ruby)
			baseAdv := int32(0)
			for _, c := range base {
				baseAdv += tm.measureAdvance(c, tm.Style.FontIndex, mainSize, outline1, shadow) + tm.MainGapX
			}
			rubyWidth := int32(0)
			for _, rc := range ruby {
				rubyWidth += tm.measureAdvance(rc, tm.FontIdx2, rubySize, outline2, shadow) + tm.RubyGapX
			}
			// mode2 时 item 宽取 max(基字, 注音) (Rust 1865-1895)；其它模式只算基字。
			itemAdv := baseAdv
			if tm.RubyTextMode == 2 && rubyWidth > itemAdv {
				itemAdv = rubyWidth
			}
			first, hasFirst := rune(0), len(base) > 0
			if hasFirst {
				first = base[0]
			}
			if tm.shouldWrapBeforeItem(penX, lineHasAny, itemAdv, first, hasFirst) {
				newLine()
			}
			baseStartX := penX
			baseTotal := int32(0)
			for _, c := range base {
				cols := tm.measureAdvance(c, tm.Style.FontIndex, mainSize, outline1, shadow) + tm.MainGapX
				appendRune(c, cols, true)
				baseTotal += cols
			}
			// 注音块：在基字总宽内居中，排在 ruby 格 (主字格顶上方) 的基线上 (Rust 3006-3070)。
			rubyX := baseStartX + (baseTotal-rubyWidth)/2
			rubyBaseline := penY - rubyBlockH + rubyAscent
			if tm.RubyTextMode == 2 {
				for _, rc := range ruby {
					advR := tm.measureAdvance(rc, tm.FontIdx2, rubySize, outline2, shadow)
					curRubyRuns = append(curRubyRuns, TextRubyRun{
						Text: string(rc), X: rubyX, Y: rubyBaseline,
						Size: int32(math.Round(float64(rubySize))),
						Font: tm.FontIdx2, Outline: outline2, BaseEnd: len(cur),
						Color: tm.Style.Color1, Color2: tm.Style.Color2,
						HasColor2: tm.Style.Color2 != 0,
					})
					rubyX += advR + tm.RubyGapX
				}
			}
			curRuby += tk.ruby
			// 注音更宽时把差额挂到最后一个基字列上，让列预算等于 Rust 的 item 宽。
			if surplus := itemAdv - baseTotal; surplus > 0 && len(base) > 0 && len(unitCols) > 0 {
				unitCols[len(unitCols)-1] += surplus
			}
			lineHasAny = true
		default:
			for _, c := range tk.text {
				adv := tm.measureAdvance(c, tm.Style.FontIndex, mainSize, outline1, shadow) + tm.MainGapX
				if tm.shouldWrapBeforeItem(penX, lineHasAny, adv, c, true) {
					newLine()
				}
				appendRune(c, adv, true)
			}
		}
	}
	if len(cur) > 0 || len(lines) == 0 {
		flush()
	}

	tm.ContentLines = lines
	tm.WaitPoints = waits
	tm.UnitCols = unitCols
	tm.TotalRunes = len(unitCols)
	tm.NextWaitIndex = 0
	tm.PendingWaitMS = 0
	tm.PendingSpecialWait = false
	tm.RevealCarry = 0
	tm.ElapsedMS = 0
	tm.Loaded = true
	if tm.Style.Speed == 0 || tm.Style.Skip || tm.effectiveSpeed() <= 0 {
		tm.VisibleRunes = tm.TotalRunes
		tm.visibleCols = tm.totalCols()
		if tm.effectiveSpeed() <= 0 && tm.Style.Speed != 0 && !tm.Style.Skip {
			// 负速度且全局速度亦非正：Rust eff<=0 分支全显，等待点一并放行
			tm.NextWaitIndex = len(waits)
		}
	} else {
		tm.VisibleRunes = 0
		tm.visibleCols = 0
	}
	tm.LayoutDirty = false
	tm.Dirty = true
}

// Reflow updates an already printed slot after TextFont/TextPos/TextColor
// while preserving the script's reveal and wait state.
func (tm *TextManager) Reflow() {
	if !tm.LayoutDirty || tm.ContentText == "" {
		return
	}
	visible, next, pending, special := tm.VisibleRunes, tm.NextWaitIndex, tm.PendingWaitMS, tm.PendingSpecialWait
	elapsed, carry := tm.ElapsedMS, tm.RevealCarry
	tm.Print(tm.ContentText)
	tm.VisibleRunes = min(visible, tm.TotalRunes)
	tm.visibleCols = tm.colsBeforeRune(tm.VisibleRunes)
	tm.NextWaitIndex = min(next, len(tm.WaitPoints))
	tm.PendingWaitMS, tm.PendingSpecialWait = pending, special
	tm.ElapsedMS, tm.RevealCarry = elapsed, carry
}

// ensureUnitCols 保证 UnitCols 覆盖全部 rune：旧存档没有列宽表时按 1 列/rune 补齐，
// 让 VisibleRunes ↔ visibleCols 的折算保持恒等。
func (tm *TextManager) ensureUnitCols() {
	if len(tm.UnitCols) >= tm.TotalRunes {
		return
	}
	pad := make([]int32, tm.TotalRunes-len(tm.UnitCols))
	for i := range pad {
		pad[i] = 1
	}
	tm.UnitCols = append(tm.UnitCols, pad...)
}

// totalCols 是全部可见 rune 的逻辑列宽之和 (Rust total_chars)。
func (tm *TextManager) totalCols() int64 {
	var n int64
	for _, c := range tm.UnitCols {
		n += int64(c)
	}
	return n
}

// colsBeforeRune 是第 pos 个 rune 之前的累计列宽 (等待点的列位置)。
func (tm *TextManager) colsBeforeRune(pos int) int64 {
	if pos > len(tm.UnitCols) {
		pos = len(tm.UnitCols)
	}
	var n int64
	for i := 0; i < pos; i++ {
		n += int64(tm.UnitCols[i])
	}
	return n
}

// runesForCols 把已揭示列折算成 rune 数：只显完整字形 (Rust 只画整块 reveal 矩形)，
// 余列留在 visibleCols 里由下一帧继续累积。
func (tm *TextManager) runesForCols(cols int64) int {
	var used int64
	n := 0
	for _, c := range tm.UnitCols {
		if c <= 0 {
			n++
			continue
		}
		if used+int64(c) > cols {
			break
		}
		used += int64(c)
		n++
	}
	return n
}

// Tick 推进显字 (Rust tick_reveal 的列预算语义)：
//   - Suspend 或未装载：直接返回；
//   - PendingSpecialWait：ReleaseSpecialWait 为真时放行本次起算，否则返回；
//   - PendingWaitMS：以 dt 倒扣，扣完才继续 (本帧剩余不折算，照 Rust tick_reveal)；
//   - 有效速度<=0 或 Skip：全显并放行等待点；
//   - 归一化速度 (1..=10 → ×1000) 后 carry += 1000*dt，step = carry/eff 为逻辑列数，
//     再按 UnitCols 折算成 rune (VisibleRunes)，到达等待点时钳住并挂起等待。
func (tm *TextManager) Tick(elapsedMS uint32) {
	if tm == nil || !tm.Loaded || tm.Suspend {
		return
	}
	if tm.PendingSpecialWait {
		if tm.ReleaseSpecialWait {
			tm.PendingSpecialWait = false
			tm.RevealCarry = 0
			tm.Dirty = true
		} else {
			return
		}
	}
	if tm.PendingWaitMS != 0 {
		if elapsedMS >= tm.PendingWaitMS {
			tm.PendingWaitMS = 0
			tm.RevealCarry = 0
		} else {
			tm.PendingWaitMS -= elapsedMS
			return
		}
	}
	tm.ensureUnitCols()
	// 外部直接改了 VisibleRunes (旧存档/测试) 时以 rune 位置反推列位置。
	if tm.runesForCols(tm.visibleCols) != tm.VisibleRunes {
		tm.visibleCols = tm.colsBeforeRune(tm.VisibleRunes)
	}
	// 跳过已越过的等待点 (位置 < 当前可见)，防止 {0} 在 0 位卡死 (Rust 原版逻辑在此为已知边角)。
	for tm.NextWaitIndex < len(tm.WaitPoints) && tm.WaitPoints[tm.NextWaitIndex].Pos < tm.VisibleRunes {
		tm.NextWaitIndex++
	}
	eff := normalizeRevealSpeed(tm.effectiveSpeed())
	if eff <= 0 || tm.Style.Skip {
		if tm.VisibleRunes != tm.TotalRunes {
			tm.VisibleRunes = tm.TotalRunes
			tm.Dirty = true
		}
		tm.visibleCols = tm.totalCols()
		tm.NextWaitIndex = len(tm.WaitPoints)
		tm.PendingWaitMS = 0
		tm.PendingSpecialWait = false
		return
	}
	tm.ElapsedMS += elapsedMS
	tm.RevealCarry += 1000 * int64(elapsedMS)
	step := tm.RevealCarry / eff
	tm.RevealCarry %= eff
	if step <= 0 {
		return
	}
	newCols := tm.visibleCols + step
	if total := tm.totalCols(); newCols > total {
		newCols = total
	}
	if tm.NextWaitIndex < len(tm.WaitPoints) {
		wp := tm.WaitPoints[tm.NextWaitIndex]
		wpCol := tm.colsBeforeRune(wp.Pos)
		if tm.visibleCols < wpCol && newCols >= wpCol {
			newCols = wpCol
			tm.RevealCarry = 0
			if wp.MS < 0 {
				tm.PendingSpecialWait = true
			} else if wp.MS > 0 {
				tm.PendingWaitMS = uint32(wp.MS)
			}
			tm.NextWaitIndex++
		}
	}
	tm.visibleCols = newCols
	if newVisible := tm.runesForCols(newCols); newVisible != tm.VisibleRunes {
		tm.VisibleRunes = newVisible
		tm.Dirty = true
	}
}

// TickRelease 是带显式放行参数的 Tick (Rust tick(delta, global, release_special_wait) 的直译版)，
// 内部借 ReleaseSpecialWait 字段实现，调用后恢复原字段值。
func (tm *TextManager) TickRelease(elapsedMS uint32, release bool) {
	old := tm.ReleaseSpecialWait
	tm.ReleaseSpecialWait = release
	tm.Tick(elapsedMS)
	tm.ReleaseSpecialWait = old
}

// ForceRevealAll 立即全显并放行等待 (Rust force_reveal_all_non_suspended)：Suspend 中不生效。
func (tm *TextManager) ForceRevealAll() {
	if tm == nil || !tm.Loaded || tm.Suspend {
		return
	}
	tm.VisibleRunes = tm.TotalRunes
	tm.visibleCols = tm.totalCols()
	tm.PendingWaitMS = 0
	tm.PendingSpecialWait = false
	tm.RevealCarry = 0
	tm.NextWaitIndex = len(tm.WaitPoints)
	tm.Dirty = true
}

// ForceRevealAllIncludingSuspended 是无.Suspend 门的强制版 (供复位/测试)。
func (tm *TextManager) ForceRevealAllIncludingSuspended() {
	saved := tm.Suspend
	tm.Suspend = false
	tm.ForceRevealAll()
	tm.Suspend = saved
}

// VisibleLines 返回截断到 VisibleRunes 的行序列：跨行按顺序扣减预算，
// 部分行截字，耗尽后的非空行文本清空但保留行对象，显式空行原样保留。
func (tm *TextManager) VisibleLines() []TextLine {
	if tm == nil || len(tm.ContentLines) == 0 {
		return nil
	}
	budget := tm.VisibleRunes
	out := make([]TextLine, 0, len(tm.ContentLines))
	for _, ln := range tm.ContentLines {
		count := utf8.RuneCountInString(ln.Text)
		if budget >= count {
			out = append(out, ln)
			budget -= count
			continue
		}
		cp := ln
		cp.Glyphs = nil
		for _, glyph := range ln.Glyphs {
			if glyph.BaseEnd <= budget {
				cp.Glyphs = append(cp.Glyphs, glyph)
			}
		}
		cp.RubyRuns = nil
		for _, ruby := range ln.RubyRuns {
			if ruby.BaseEnd > 0 && ruby.BaseEnd <= budget {
				cp.RubyRuns = append(cp.RubyRuns, ruby)
			}
		}
		cp.Text = visibleTextPrefix(ln.Text, budget)
		budget = 0
		out = append(out, cp)
	}
	return out
}

// CurrentText 是可见部分的全文拼接 (行间以 \n 连接)，供 session TextState 读取。
func (tm *TextManager) CurrentText() string {
	if tm == nil || len(tm.ContentLines) == 0 {
		return ""
	}
	// The accessibility state only needs text. Avoid copying glyph and ruby
	// spans on every update while the rasterizer reveals the same line.
	budget := tm.VisibleRunes
	var text strings.Builder
	for i, line := range tm.ContentLines {
		if i != 0 {
			text.WriteByte('\n')
		}
		if budget > 0 {
			prefix := visibleTextPrefix(line.Text, budget)
			text.WriteString(prefix)
			budget -= utf8.RuneCountInString(prefix)
		}
	}
	return text.String()
}

func visibleTextPrefix(text string, runes int) string {
	for i := range text {
		if runes <= 0 {
			return text[:i]
		}
		runes--
	}
	return text
}

// Text 是 CurrentText 的别名。
func (tm *TextManager) Text() string { return tm.CurrentText() }

// TextSnapshot 是文本管理器存档项 (TextItemSnapshotV1 的版式字段集)。
type TextSnapshot struct {
	Style                  TextStyle
	OffsetX, OffsetY       int32
	PosX, PosY             int32
	W, H                   int32
	ContentText            string
	LastPrintText          string
	ContentLines           []TextLine
	FontIdx2               int32
	Size2                  int32
	OutlineSize2           int32
	LineStartX             int32
	WrapReserveRight       int32
	RubyGapX               int32
	RubyExtraY             int32
	SpecialUnitMode        uint8
	RubyTextMode           uint8
	WaitControlMode        uint8
	SkipMode               uint8
	LineHeadForbiddenChars string
	Suspend                bool
	SuspendChr             string
	Format                 int32
	Loaded                 bool
	TotalRunes             int
	VisibleRunes           int
	UnitCols               []int32
	VisibleCols            int64
	WaitPoints             []WaitPoint
	NextWaitIndex          int
	PendingWaitMS          uint32
	PendingSpecialWait     bool
	ElapsedMS              uint32
}

// CaptureSnapshot 值拷贝当前版式+显字状态。
func (tm *TextManager) CaptureSnapshot() TextSnapshot {
	return TextSnapshot{
		Style: tm.Style, OffsetX: tm.OffsetX, OffsetY: tm.OffsetY,
		PosX: tm.PosX, PosY: tm.PosY, W: tm.W, H: tm.H,
		ContentText: tm.ContentText, LastPrintText: tm.LastPrintText,
		ContentLines: append([]TextLine(nil), tm.ContentLines...),
		FontIdx2:     tm.FontIdx2, Size2: tm.Size2, OutlineSize2: tm.OutlineSize2,
		LineStartX: tm.LineStartX, WrapReserveRight: tm.WrapReserveRight,
		RubyGapX: tm.RubyGapX, RubyExtraY: tm.RubyExtraY,
		SpecialUnitMode: tm.SpecialUnitMode, RubyTextMode: tm.RubyTextMode, WaitControlMode: tm.WaitControlMode,
		SkipMode: tm.SkipMode, LineHeadForbiddenChars: tm.LineHeadForbiddenChars,
		Suspend: tm.Suspend, SuspendChr: tm.SuspendChr, Format: tm.Format,
		Loaded: tm.Loaded, TotalRunes: tm.TotalRunes, VisibleRunes: tm.VisibleRunes,
		UnitCols: append([]int32(nil), tm.UnitCols...), VisibleCols: tm.visibleCols,
		WaitPoints:    append([]WaitPoint(nil), tm.WaitPoints...),
		NextWaitIndex: tm.NextWaitIndex, PendingWaitMS: tm.PendingWaitMS,
		PendingSpecialWait: tm.PendingSpecialWait, ElapsedMS: tm.ElapsedMS,
	}
}

// RestoreSnapshot 值拷贝恢复 (镜像字段由 canonical 字段重导出)。
func (tm *TextManager) RestoreSnapshot(s TextSnapshot) {
	tm.VisualRevision++
	tm.Style = s.Style
	tm.OffsetX, tm.OffsetY = s.OffsetX, s.OffsetY
	tm.PosX, tm.PosY = s.PosX, s.PosY
	tm.W, tm.H = s.W, s.H
	tm.ContentText = s.ContentText
	tm.LastPrintText = s.LastPrintText
	tm.ContentLines = append([]TextLine(nil), s.ContentLines...)
	tm.FontIdx1 = s.Style.FontIndex
	tm.FontIdx2 = s.FontIdx2
	tm.Size1 = s.Style.Size
	tm.Size2 = s.Size2
	tm.OutlineSize1 = s.Style.OutlineSize
	tm.OutlineSize2 = s.OutlineSize2
	tm.MainGapX = s.Style.HorizontalSpace
	tm.LineGapY = s.Style.VerticalSpace
	tm.LineStartX = s.LineStartX
	tm.WrapReserveRight = s.WrapReserveRight
	tm.RubyGapX = s.RubyGapX
	tm.RubyExtraY = s.RubyExtraY
	tm.SpecialUnitMode = s.SpecialUnitMode
	tm.RubyTextMode = s.RubyTextMode
	tm.WaitControlMode = s.WaitControlMode
	tm.SkipMode = s.SkipMode
	tm.LineHeadForbiddenChars = s.LineHeadForbiddenChars
	tm.Suspend = s.Suspend
	tm.SuspendChr = s.SuspendChr
	tm.Format = s.Format
	tm.Loaded = s.Loaded
	tm.TotalRunes = s.TotalRunes
	tm.VisibleRunes = s.VisibleRunes
	tm.UnitCols = append([]int32(nil), s.UnitCols...)
	tm.ensureUnitCols()
	tm.visibleCols = s.VisibleCols
	if len(s.UnitCols) == 0 {
		// 旧档没有列宽表：ensureUnitCols 按 1 列/rune 补齐后把 rune 位置换算成列位置。
		tm.visibleCols = tm.colsBeforeRune(s.VisibleRunes)
	}
	tm.WaitPoints = append([]WaitPoint(nil), s.WaitPoints...)
	tm.NextWaitIndex = s.NextWaitIndex
	tm.PendingWaitMS = s.PendingWaitMS
	tm.PendingSpecialWait = s.PendingSpecialWait
	tm.ElapsedMS = s.ElapsedMS
	tm.RevealCarry = 0
	tm.LayoutDirty = true
	tm.Dirty = true
}
