package rt

import "kizuna/enginego/brand/yuris/format"

// 文本层模型与文字域状态（对应参考 yu-gfx/src/text.rs；yu-rt/src/text.rs
// 的文本增量契约见 text_layer.go）。
//
// 布局归 Go、字形栅格归 Flutter：这里保存**样式快照**（字体名/颜色/字号/
// 粗体/描边/阴影）与已提交的绘制项，让 Flutter 用平台字体按这些参数渲染。
//
// 关键约束：引擎有 **8 套文字样式槽**，FONT[BNO=n] 切换当前槽。所以样式
// 必须按槽保存而不是单一全局值 —— 换槽后旧层的文字外观要保持不变。
//
// 证据：
//   - 手册 font/font.html：NAME/NO/COLOR/COLOR2/SX/SY/BOLD/ANTIALIASING/DRAWMODE；
//   - 手册 cg/cgact.html 例 25/26：CGACT[TEXT=1 SETSTR=$A X=30 Y=50] 在图层上绘制；
//   - ERIS 语料：Text/es_Text.yst 每字符读 $_TEXT_FLAG，'1'→SX/2、'2'→SX
//     计算步进，再以 CGACT[TEXT=1 SETSTR=<char> X=… Y=…] 绘制；即**排版由
//     脚本/引擎的逐字标志流决定**，不是字形 advance。

// TextStyleSlotCount 是引擎的文字样式槽数（FUN_00464fac 初始化循环 CMP ECX,8）。
const TextStyleSlotCount = 8

// DefaultFontSize 是引擎默认字号（FUN_00464fac：SX=SY=20）。
const DefaultFontSize int64 = 20

// TextStroke 是描边参数（模型占位；像素语义归字体/后端会话）。
type TextStroke struct {
	Color uint32 // 0xRRGGBB
	Width int64
}

// TextShadow 是阴影参数（Go 侧扩展字段；参考实现无此项，但宿主已有消费点）。
type TextShadow struct {
	OffsetX, OffsetY int64
	Color            uint32
}

// TextStyle 是一次文本绘制的样式快照（FONT 命令的累积状态）。
//
// 默认值来自 REA FUN_00464fac：SX=SY=20、COLOR=COLOR2=0xffffff、
// ANTIALIASING=1、GRADATION=1、ROTATION=0、DRAWMODE=0、BOLD=0。
type TextStyle struct {
	// Name 是 NAME（CP932 原始字节；nil = 未设置）。
	Name []byte
	// FontNo 是 NO（字体列表序号；手册 font/font.html 例 2）。
	FontNo *int64
	// Color 是 COLOR 0xRRGGBB。
	Color uint32
	// Color2 是 COLOR2（渐变终点；nil = 与 COLOR 相同）。
	Color2 *uint32
	// SizeX 是 SX（横幅；0 = 未设置）。
	SizeX int64
	// SizeY 是 SY（纵幅；0 = 未设置）。
	SizeY int64
	Bold  bool
	// Antialias 是 ANTIALIASING。
	Antialias bool
	// DrawMode 0=上書き / 1=合成。
	DrawMode int64
	// Gradation 0..=8（默认 1；方向映射未取证，DIV-FONT-003）。
	// 只保存原值；后端必须按 Unverified 处理渲染效果（纯色等价于 0/1）。
	Gradation int64
	// Rotation 0..=8（默认 0；引擎未见读取，DIV-FONT-004）。只保存原值。
	Rotation int64
	// LineSpacing 行距（nil = 字体/窗口会话决定）。
	LineSpacing *int64
	// Stroke 描边（nil = 未设置）。
	Stroke *TextStroke
	// Shadow 阴影（nil = 未设置）。
	Shadow *TextShadow
}

// DefaultTextStyle 返回引擎缺省样式（白字、AA、大小 20、无描边阴影）。
func DefaultTextStyle() TextStyle {
	c2 := uint32(0x00FFFFFF)
	return TextStyle{
		Color: 0x00FFFFFF, Color2: &c2,
		SizeX: DefaultFontSize, SizeY: DefaultFontSize,
		Antialias: true, DrawMode: 0, Gradation: 1,
	}
}

// Clamp 复刻 FONT 命令 clamp（REA 0x444428..0x444b1c）：颜色取 24 位、
// 字号 0..256、gradation/rotation 0..8、drawmode 0..1。
func (s *TextStyle) Clamp() {
	s.Color &= 0x00FFFFFF
	if s.Color2 != nil {
		c := *s.Color2 & 0x00FFFFFF
		s.Color2 = &c
	}
	s.SizeX = clampI64(s.SizeX, 0, 0x100)
	s.SizeY = clampI64(s.SizeY, 0, 0x100)
	s.Gradation = clampI64(s.Gradation, 0, 8)
	s.Rotation = clampI64(s.Rotation, 0, 8)
	s.DrawMode = clampI64(s.DrawMode, 0, 1)
}

func clampI64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// CellWidth 返回单元宽度（像素）：全角 = SX，半角 = SX/2。
//
// 证据：ERIS es_Text.yst 逐字读 _TEXT_FLAG：'1' → @TX.SX/2、'2' → @TX.SX。
// SX=0 时按引擎默认 20。
func (s TextStyle) CellWidth(full bool) int64 {
	sx := s.SizeX
	if sx == 0 {
		sx = DefaultFontSize
	}
	if full {
		return sx
	}
	return sx / 2
}

// LineHeight 返回行高（像素）。引擎行距未单独取证：使用 SY（SY=0 → 20）；
// LineSpacing 若显式设置则覆盖（Unverified，DIV-GFX-056）。
func (s TextStyle) LineHeight() int64 {
	if s.LineSpacing != nil {
		return *s.LineSpacing
	}
	if s.SizeY == 0 {
		return DefaultFontSize
	}
	return s.SizeY
}

// TextStyleSlots 保存 8 套文字样式，并跟踪「当前槽」。
type TextStyleSlots struct {
	Slots [TextStyleSlotCount]TextStyle
	// Current 是当前槽号（引擎 [0x5d1684]，缺省 0）。
	Current int
}

// NewTextStyleSlots 建 8 套缺省样式。
func NewTextStyleSlots() *TextStyleSlots {
	s := &TextStyleSlots{}
	for i := range s.Slots {
		s.Slots[i] = DefaultTextStyle()
	}
	return s
}

// Select 切换当前槽。越界槽号忽略。
func (s *TextStyleSlots) Select(slot int) {
	if slot < 0 || slot >= TextStyleSlotCount {
		return
	}
	s.Current = slot
}

// Active 返回当前槽的样式（可写引用，供 FONT 参数写入）。
func (s *TextStyleSlots) Active() *TextStyle { return &s.Slots[s.Current] }

// At 返回指定槽的样式（只读；诊断/审计用）。
func (s *TextStyleSlots) At(slot int) (TextStyle, bool) {
	if slot < 0 || slot >= TextStyleSlotCount {
		return TextStyle{}, false
	}
	return s.Slots[slot], true
}

// TextGlyphStyle 是一个已提交字形的逐字符样式（官方 WORD/_ 追加时的快照）。
//
// 映射（REA 0x458dd1..0x458e9e）：fg/bg/antialias/gradation/bold。
type TextGlyphStyle struct {
	FG        uint32
	BG        uint32
	Antialias bool
	Gradation uint8
	Bold      bool
}

// DefaultTextGlyphStyle 返回白字、开 AA、无渐变、非粗体的缺省。
func DefaultTextGlyphStyle() TextGlyphStyle {
	return TextGlyphStyle{FG: 0x00FFFFFF, BG: 0x00FFFFFF, Antialias: true}
}

// TextGlyph 是一个已排版的字符单元（后端按 Bytes 查字体栅格化）。
//
// 坐标是**文本层局部**像素：原点是文本层左上角，Y 是单元顶边。
type TextGlyph struct {
	// Bytes 是单字符字节（1 或 2 字节；控制标志不产生 glyph）。
	Bytes []byte
	// Codec 是该字形所属显示 codec。
	Codec format.Codec
	// Full 是否全角（_TEXT_FLAG == '2'）。
	Full bool
	// X/Y 是单元左上角（局部像素）。
	X, Y int64
	// Width/Height 是引擎 +0x40/+0x44（追加时快照的 SX/SY）。
	Width, Height int16
	Style         TextGlyphStyle
	// DrawMode 是绘制时刻的状态级 DRAWMODE（引擎 +0x33）。
	DrawMode uint8
	// BNO 是绘制时刻的状态级 BNO（引擎 +0x34）。
	BNO uint8
}

// TextImage 是外字链降级后的图像字形（asset 由后端在合成前解析成像素）。
type TextImage struct {
	// Asset 是 CG[FILE] 的资产键（脚本给出的原始字节）。
	Asset []byte
	// Width/Height 是 SIZE2 的目标尺寸（字形单元，像素）。
	Width, Height uint32
	// Tint 是 MEIDO SET 的颜色（0xRRGGBB；nil = 未着色）。
	//
	// 引擎 MEIDO 每通道 ×(byte/128)（0x80=100%，0xFF≈200%）。
	Tint *uint32
}

// TextDraw 是 CGACT[TEXT=1] 的一次绘制（ERIS 对话文本的真实路径）。
//
// 跨帧持久：官方把字符即时写进图层表面，画一次即常驻。内核这里保留绘制项
// 并由 Flutter 画到图层上，清除只发生在层像素被重写时（CGEND/CG(FILE)/COPY 目标）。
type TextDraw struct {
	Target LayerID
	// Bytes 是 SETSTR 原始字节。
	Bytes []byte
	// Codec 是绘制时的显示 codec。
	Codec format.Codec
	X, Y  int64
	// Style 是绘制时的 FONT 快照（同一层不同句样式可不同）。
	Style TextStyle
	// Set 原值：0 = 单次；1..=10 = 3×3 邻域 9 次；>=11 = 3 次阶梯偏移。
	Set int64
	// BNO 调试字体槽（语义未取证，原值保留）。
	BNO *int64
	// Image 非 nil = 图像字形（外字链降级；PASS 2）。非图像项不带该字段，
	// JSON 逐字节保持旧格式。
	Image *TextImage
}

// CompositeOffsets 返回 SET → 合成偏移列表（REA FUN_004056b8）。
//
// 引擎**不是**在同一位置重复画 N 次，而是对每次绘制传入不同的 X/Y 偏移：
//
//   - SET=0：1 次，偏移 (0,0)；
//   - SET=1..=10：9 次，3×3 邻域，步长 = SET（SET=1 = 外扩 1px 的轮廓/加粗）；
//   - SET>=11：3 次，偏移 (d,0)、(0,d)、(d,d)，d = SET-10。
//
// 同位置叠 9 次会把抗锯齿边缘压实成实心（字变粗变白），与官方外扩 1px
// 但保留 AA 不同 ⇒ 必须按偏移画。
func (d *TextDraw) CompositeOffsets() ([9][2]int32, int) {
	var out [9][2]int32
	if d.Set == 0 {
		return out, 1
	}
	if d.Set < 11 {
		step := d.Set
		if step < 1 {
			step = 1
		}
		n := 0
		for _, dy := range [3]int64{-step, 0, step} {
			for _, dx := range [3]int64{-step, 0, step} {
				out[n] = [2]int32{int32(dx), int32(dy)}
				n++
			}
		}
		return out, n
	}
	delta := int32(d.Set - 10)
	out[0] = [2]int32{delta, 0}
	out[1] = [2]int32{0, delta}
	out[2] = [2]int32{delta, delta}
	return out, 3
}

// ReplicateCount 返回该绘制项要重复几次（官方 SET 语义）。
func (d *TextDraw) ReplicateCount() int {
	_, n := d.CompositeOffsets()
	return n
}

// ShadowOffset 返回阴影横向偏移（旧接口保留）。
func (d *TextDraw) ShadowOffset() int64 {
	if d.Style.Shadow == nil {
		return 0
	}
	return d.Style.Shadow.OffsetX
}

// TextLayoutFrame 是一帧的已提交自动文本。
//
// 语义：每个 glyph 是已经画进层表面的一次绘制；'P' 换页会清空列表
// （PageClear），行完成/TEXT[CLEAR] **不会**清空。Target 为 nil = 不绘制
// （官方无目标层不绘制；不再有屏幕叠加）。
type TextLayoutFrame struct {
	Target    LayerID
	HasTarget bool
	// Origin 是文本层局部原点（自动布局恒为 (0,0)；保留字段兼容）。
	OriginX, OriginY int64
	// Style 是最近一次 FONT 快照（字体身份/名称来源；逐字颜色在 Glyphs[i].Style）。
	Style TextStyle
	// Glyphs 是已提交字形（按绘制顺序）。
	Glyphs     []TextGlyph
	LineHeight int64
	// Chars 是本帧可见的字节数 = Glyphs 覆盖的字符数（审计用）。
	Chars int
	// FlagsSource 是排版证据来源（仅 _TEXT_FLAG 一手证据）。
	FlagsSource string
}

// GfxTextState 是文字域的样式槽 + 每层已提交绘制。
type GfxTextState struct {
	Slots *TextStyleSlots
	// Draws 按目标图层保存已提交的文字绘制（跨帧持久）。
	Draws map[string][]TextDraw
	// dropped 是单层上限丢弃计数（单调累计；只读投影见 Dropped）。
	dropped uint64
}

// NewGfxTextState 建文字域状态。
func NewGfxTextState() *GfxTextState {
	return &GfxTextState{Slots: NewTextStyleSlots(), Draws: map[string][]TextDraw{}}
}

// MaxTextDrawsPerLayer 是单层文本绘制项上限（参考 MAX_TEXT_DRAWS_PER_LAYER）。
//
// 官方把字形像素直接写进层表面，没有"绘制项列表"；内核的列表是延迟合成的
// 载体，必须有界。超限丢最旧并计数：对话逐字路径每帧重发同集合（去重命中），
// 只有真实的新绘制会增长，因此上限只截断失控脚本/长跑会话，不改变可见结果。
const MaxTextDrawsPerLayer = 16384

// AppendDraw 追加一次绘制（同一层同一内容重复绘制要去重 —— 官方按层表面去重，
// 逐字路径每帧重发同集合时可见结果不变）。超上限时丢最旧一条。
func (t *GfxTextState) AppendDraw(d TextDraw) bool {
	key := string(d.Target)
	draws := t.Draws[key]
	for _, existing := range draws {
		if textDrawEqual(existing, d) {
			return false
		}
	}
	if len(draws) >= MaxTextDrawsPerLayer {
		copy(draws, draws[1:])
		draws = draws[:len(draws)-1]
		t.dropped++
	}
	t.Draws[key] = append(draws, d)
	return true
}

// Dropped 返回因单层上限被丢弃的绘制项总数（诊断/审计用）。
func (t *GfxTextState) Dropped() uint64 { return t.dropped }

func textDrawEqual(a, b TextDraw) bool {
	// 参考 `TextDrawKey::matches_draw` 逐字段比较含 `codec`；Go 旧版漏了
	// 它，同字节不同显示编码的两条绘制会被误去重（换显示语言后第二次不画）。
	if string(a.Target) != string(b.Target) || string(a.Bytes) != string(b.Bytes) ||
		a.Codec != b.Codec || a.X != b.X || a.Y != b.Y || a.Set != b.Set {
		return false
	}
	if (a.BNO == nil) != (b.BNO == nil) || (a.BNO != nil && *a.BNO != *b.BNO) {
		return false
	}
	if !textStyleEqual(a.Style, b.Style) {
		return false
	}
	if (a.Image == nil) != (b.Image == nil) {
		return false
	}
	if a.Image != nil {
		if string(a.Image.Asset) != string(b.Image.Asset) ||
			a.Image.Width != b.Image.Width || a.Image.Height != b.Image.Height {
			return false
		}
		if (a.Image.Tint == nil) != (b.Image.Tint == nil) ||
			(a.Image.Tint != nil && *a.Image.Tint != *b.Image.Tint) {
			return false
		}
	}
	return true
}

func textStyleEqual(a, b TextStyle) bool {
	if string(a.Name) != string(b.Name) || a.Color != b.Color ||
		a.SizeX != b.SizeX || a.SizeY != b.SizeY || a.Bold != b.Bold ||
		a.Antialias != b.Antialias || a.DrawMode != b.DrawMode ||
		a.Gradation != b.Gradation || a.Rotation != b.Rotation {
		return false
	}
	if (a.FontNo == nil) != (b.FontNo == nil) || (a.FontNo != nil && *a.FontNo != *b.FontNo) {
		return false
	}
	if (a.Color2 == nil) != (b.Color2 == nil) || (a.Color2 != nil && *a.Color2 != *b.Color2) {
		return false
	}
	if (a.LineSpacing == nil) != (b.LineSpacing == nil) ||
		(a.LineSpacing != nil && *a.LineSpacing != *b.LineSpacing) {
		return false
	}
	if (a.Stroke == nil) != (b.Stroke == nil) {
		return false
	}
	if a.Stroke != nil && *a.Stroke != *b.Stroke {
		return false
	}
	if (a.Shadow == nil) != (b.Shadow == nil) {
		return false
	}
	if a.Shadow != nil && *a.Shadow != *b.Shadow {
		return false
	}
	return true
}

// ClearLayer 清掉某层的已提交文字（层像素被重写时调用）。
func (t *GfxTextState) ClearLayer(id LayerID) {
	if len(t.Draws) == 0 {
		return
	}
	delete(t.Draws, string(id))
}

// RunsOf 汇总某层的文字段给 Flutter。
func (t *GfxTextState) RunsOf(id LayerID) []TextRun {
	var out []TextRun
	for _, d := range t.Draws[string(id)] {
		size := d.Style.SizeY
		if size <= 0 {
			size = DefaultFontSize
		}
		run := TextRun{
			Text:  d.Codec.Decode(d.Bytes),
			X:     int32(d.X),
			Y:     int32(d.Y),
			Size:  int32(size),
			Color: d.Style.Color<<8 | 0xFF,
			Bold:  d.Style.Bold,
		}
		if d.Style.Color2 != nil {
			run.Color2, run.HasColor2 = *d.Style.Color2, true
		}
		run.Gradation = uint32(clampI64(d.Style.Gradation, 0, 8))
		if d.Style.Stroke != nil && d.Style.Stroke.Width > 0 {
			run.StrokeColor = d.Style.Stroke.Color&0x00FFFFFF | 0xFF000000
			run.StrokeWidth = int32(d.Style.Stroke.Width)
			run.Outline = run.StrokeColor
		}
		if d.Style.Shadow != nil {
			run.ShadowX = int32(d.Style.Shadow.OffsetX)
			run.ShadowY = int32(d.Style.Shadow.OffsetY)
			run.ShadowColor = d.Style.Shadow.Color&0x00FFFFFF | 0xFF000000
			if d.Style.Shadow.OffsetX == d.Style.Shadow.OffsetY && d.Style.Shadow.Color == 0 {
				run.Shadow = int32(d.Style.Shadow.OffsetX)
			}
		}
		out = append(out, run)
	}
	return out
}

// SetDisplayCodec 注入显示文本编码（会话从工程探测后注入）。
func (g *GfxState) SetDisplayCodec(c format.Codec) { g.displayCodec = c }

// TextState 暴露文字域状态，让运行核能写样式槽（FONT/CGACT[TEXT]）。
func (g *GfxState) TextState() *GfxTextState { return g.text }
