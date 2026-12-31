// Package glyph 是 YU-RIS 的字形栅格化 + 样式合成子包（对应参考实现
// crates/yu-font 与 docs/font-contract.md）。
//
// 边界（与 font-contract.md §1 一致）：本包负责
//
//   - 字体发现/加载（自带字体优先、系统字体、显式缺失诊断）；
//   - 单字形栅格化（coverage）；
//   - 样式合成（颜色/渐变/描边/阴影/旋转/DRAWMODE）；
//   - 有界 glyph cache；
//   - 单行水平排版的参考便利函数（RenderRun）。
//
// 本包**不负责**：换行、对齐、ruby、逐字节奏、行距、文本层管理、最终屏幕
// 合成、命令日志。rt 的合成器/命令日志由主进程负责；本包只输出像素与度量。
//
// 依赖只用 golang.org/x/image/font/sfnt + math/fixed + vector（CPU 栅格），
// 不引入 fontdb/swash/商业字体，不打包任何字体文件。
package glyph

import (
	"image/color"
	"math"
)

// tanDeg 返回角度正切。
func tanDeg(deg float64) float64 { return math.Tan(deg * math.Pi / 180) }

// Italic 请求形态：优先真斜体面，缺失时按固定角度剪切。
//
// 0.495 引擎没有 italic 参数（font-contract.md DIV-FONT-005），此处的
// ItalicFace/ItalicSynthetic 属于参考渲染器扩展。
type Italic int

const (
	ItalicNone Italic = iota
	// ItalicFace 优先选择字体自带的 italic/oblique 面。
	ItalicFace
	// ItalicSynthetic 强制按 Degrees 剪切（正角右倾）。
	ItalicSynthetic
)

// ItalicSpec 描述一次斜体请求。
type ItalicSpec struct {
	Kind    Italic
	Degrees float64 // 仅 ItalicSynthetic 使用；超 ±45° 会钳到 ±45°。
}

// ShearTan 返回剪切正切值。
func (s ItalicSpec) ShearTan() float64 {
	switch s.Kind {
	case ItalicSynthetic:
		d := s.Degrees
		if d > 45 {
			d = 45
		}
		if d < -45 {
			d = -45
		}
		return tanDeg(d)
	default:
		return 0
	}
}

// Quantized 返回用于缓存键的量化值：0=无，-32768=真斜体面，其余=角度×100。
func (s ItalicSpec) Quantized() int16 {
	switch s.Kind {
	case ItalicNone:
		return 0
	case ItalicFace:
		return -32768
	default:
		d := s.Degrees
		if d > 45 {
			d = 45
		}
		if d < -45 {
			d = -45
		}
		q := int16(d*100 + 0.5)
		if d < 0 {
			q = int16(d*100 - 0.5)
		}
		return q
	}
}

// AAMode 是抗锯齿模式。
type AAMode int

const (
	// AAGrayscale 是 8-bit 灰度 coverage（引擎 ANTIALIASING=1，默认）。
	AAGrayscale AAMode = iota
	// AANone 是阈值 128 的 1-bit coverage（引擎 ANTIALIASING=0）。
	AANone
	// AAClearType 永远返回未实现诊断（0.495 引擎无 ClearType）。
	AAClearType
)

// DrawMode 是完成字形层的像素合成方式。
type DrawMode int

const (
	// DrawReplace 是 DRAWMODE=0：新像素替换目标（含 alpha=0）。
	DrawReplace DrawMode = iota
	// DrawBlend 是 DRAWMODE=1：source-over。
	DrawBlend
)

// StylePolicy 控制未取证效果是否放行（对应参考 StylePolicy）。
type StylePolicy int

const (
	// PolicyStrict 只接受有证据的样式；未取证效果返回 glyph.unverified。
	PolicyStrict StylePolicy = iota
	// PolicyReference 允许已实现但未取证的效果（参考渲染器用）。
	PolicyReference
)

// Validate 校验样式：引擎范围 + 策略门控。返回首个诊断。
func (s Style) Validate(policy StylePolicy) error {
	for _, d := range s.ValidateAll(policy) {
		return d
	}
	return nil
}

// ValidateAll 收集全部问题（参考 TextStyle::validate_all）。
func (s Style) ValidateAll(policy StylePolicy) []error {
	var out []error
	if s.SX > 0x100 || s.SY > 0x100 {
		out = append(out, errf(CodeStyleRange, SeverityFatal,
			"SX/SY must be 0..=256 (engine clamps); got %dx%d", s.SX, s.SY))
	}
	if s.AA == AAClearType {
		out = append(out, errf(CodeUnimplemented, SeverityUnimplemented,
			"ClearType: 0.495 imports no ClearType quality/API; no evidence"))
	}
	if s.Outline != nil {
		if s.Outline.Width < 1 || s.Outline.Width > 16 {
			out = append(out, errf(CodeStyleRange, SeverityFatal,
				"outline width must be 1..=16; got %d", s.Outline.Width))
		}
	}
	if s.Shadow != nil && s.Shadow.Blur != 0 {
		out = append(out, errf(CodeUnimplemented, SeverityUnimplemented,
			"shadow blur has no engine evidence; only blur=0 is implemented"))
	}
	if policy == PolicyReference {
		return out
	}
	if s.Italic.Kind != ItalicNone {
		out = append(out, unverified("italic", "FONT has no italic parameter in 0.495"))
	}
	if s.Outline != nil {
		out = append(out, unverified("outline", "FONT has no outline parameter in 0.495"))
	}
	if s.Shadow != nil {
		out = append(out, unverified("shadow", "FONT has no shadow parameter in 0.495"))
	}
	if s.Rotation != 0 {
		out = append(out, unverified("ROTATION", "parameter exists but no 0.495 text rendering use was observed"))
	}
	// GRADATION=0（引擎语义里的“无渐变”）即纯色，不报 unverified。
	// COLOR==COLOR2 时色标重合、渐变无可见效果，也不报。
	if s.Gradation != 0 && s.Color != s.Color2 {
		out = append(out, unverified("GRADATION/COLOR2", "gradient direction is not documented; only equal COLOR/COLOR2 is safe in strict mode"))
	}
	if s.Kerning {
		out = append(out, unverified("kerning", "engine draws per character with TextOutA; font kerning changes parity"))
	}
	return out
}

func unverified(feature, why string) error {
	return errf(CodeUnverified, SeverityUnimplemented,
		"%s: %s; use PolicyReference to render it", feature, why)
}

// GradationScope 决定渐变坐标范围。
type GradationScope int

const (
	// GradationPerGlyph 逐字形重算渐变（默认，可进缓存）。
	GradationPerGlyph GradationScope = iota
	// GradationWholeRun 整段共用一次渐变（参考路径，不缓存）。
	GradationWholeRun
)

// Outline 是描边（参考扩展；0.495 无此参数）。
type Outline struct {
	Width int    // 1..=16，半径像素
	Color uint32 // 0xRRGGBB
}

// Shadow 是阴影（参考扩展；0.495 无此参数，只实现整数偏移、无模糊）。
type Shadow struct {
	DX, DY int
	Color  uint32
	Blur   int  // 只允许 0；非 0 报未实现
	// IncludeOutline=true 时阴影取描边剪影，否则取字形本体剪影。
	IncludeOutline bool
}

// Style 是一次字形渲染的完整样式。零值不可直接渲染：用 EngineDefault 起步。
//
// 字段与参考 TextStyle 一一对应。Face 是 Source 本地句柄（见 source.go）；
// 混用不同 Source 的 Face 会返回 glyph.face 诊断。
type Style struct {
	Face Face
	SX, SY  int // 引擎像素，0..=256；0 视为未设置（用默认 20）
	Bold    bool
	Italic  ItalicSpec
	AA      AAMode
	Color   uint32 // 0xRRGGBB
	Color2  uint32 // 渐变终点；Color==Color2 即纯色
	// Gradation 0..=8（引擎默认 1；方向映射未取证，见 DIV-FONT-003）。
	Gradation int
	Scope     GradationScope
	DrawMode  DrawMode
	// Rotation 0..=8（0=不旋转；引擎存储但 0.495 未见渲染读取，DIV-FONT-004）。
	Rotation int
	Outline  *Outline
	Shadow   *Shadow
	// Kerning 只支持字体自带 kern/GPOS；引擎逐字 TextOutA，默认关闭。
	Kerning bool
}

// EngineDefault 返回引擎缺省样式（FUN_00464fac）：SX=SY=20、COLOR=COLOR2=
// 0xffffff、ANTIALIASING=1、GRADATION=1、ROTATION=0、DRAWMODE=0、BOLD=0。
func EngineDefault() Style {
	return Style{
		SX: 20, SY: 20, AA: AAGrayscale,
		Color: 0xFFFFFF, Color2: 0xFFFFFF,
		Gradation: 1, DrawMode: DrawReplace,
	}
}

// Clamp 复刻引擎 FONT clamp：颜色取 24 位（负值→0，超限→0xFFFFFF）、
// SX/SY 0..256、GRADATION/ROTATION 0..8、DRAWMODE 0..1。
// 与参考实现一致：越界是钳制不是报错（FONT 命令就是钳制）。
func (s *Style) Clamp() {
	s.Color = clampColor(s.Color)
	s.Color2 = clampColor(s.Color2)
	s.SX = clampInt(s.SX, 0, 0x100)
	s.SY = clampInt(s.SY, 0, 0x100)
	s.Gradation = clampInt(s.Gradation, 0, 8)
	s.Rotation = clampInt(s.Rotation, 0, 8)
	s.DrawMode = DrawMode(clampInt(int(s.DrawMode), 0, 1))
	if s.Outline != nil {
		s.Outline.Width = clampInt(s.Outline.Width, 1, 16)
		s.Outline.Color = clampColor(s.Outline.Color)
	}
	if s.Shadow != nil {
		s.Shadow.Color = clampColor(s.Shadow.Color)
		if s.Shadow.Blur < 0 {
			s.Shadow.Blur = 0
		}
	}
	if s.Italic.Kind == ItalicSynthetic {
		if s.Italic.Degrees > 45 {
			s.Italic.Degrees = 45
		}
		if s.Italic.Degrees < -45 {
			s.Italic.Degrees = -45
		}
	}
}

// EffectiveSX/SY 返回**排版**用的字号（0 → 引擎默认 20）。
//
// 只用于单元宽度/行高（与 yu-gfx `cell_width`/`line_height` 的 0→20 缺省
// 同口径）。栅格与步进层用 Style 的原始 SX/SY：参考
// `yu-font::Rasterizer::rasterize` / `FontSource::advance_px` 对 0 的处理是
// "不画 / 零步进"（`GlyphBitmap::empty(0)`），不是缺省 20。
func (s Style) EffectiveSX() int {
	if s.SX == 0 {
		return 20
	}
	return s.SX
}

func (s Style) EffectiveSY() int {
	if s.SY == 0 {
		return 20
	}
	return s.SY
}

// CellWidth 返回单元宽度（像素）：全角 = SX，半角 = SX/2（ERIS _TEXT_FLAG）。
func (s Style) CellWidth(full bool) int {
	sx := s.EffectiveSX()
	if full {
		return sx
	}
	w := sx / 2
	if w < 1 {
		w = 1
	}
	return w
}

// LineHeight 返回行高（像素）：SY（SY=0 → 20）。
func (s Style) LineHeight() int { return s.EffectiveSY() }

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampColor(v uint32) uint32 {
	if v < 0 {
		return 0
	}
	if v > 0xFFFFFF {
		return 0xFFFFFF
	}
	return v
}

// RGB 解码 0xRRGGBB（手册 font/font.html：COLOR=0xffff00 是黄色、
// 0x0000ff 是蓝色，脚本值是 RGB 序，不是 GDI COLORREF 的 BGR）。
func rgb(v uint32) color.RGBA {
	return color.RGBA{
		R: uint8((v >> 16) & 0xff),
		G: uint8((v >> 8) & 0xff),
		B: uint8(v & 0xff),
		A: 0xff,
	}
}

// lerpRGB 在 sRGB 字节空间插值（参考 render.rs::paint_gradient 同口径）。
func lerpRGB(a, b uint32, t float64) color.RGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	ar, ag, ab := uint8((a>>16)&0xff), uint8((a>>8)&0xff), uint8(a&0xff)
	br, bg, bb := uint8((b>>16)&0xff), uint8((b>>8)&0xff), uint8(b&0xff)
	f := func(x, y uint8) uint8 {
		v := float64(x) + (float64(y)-float64(x))*t
		if v < 0 {
			v = 0
		}
		if v > 255 {
			v = 255
		}
		return uint8(v + 0.5)
	}
	return color.RGBA{R: f(ar, br), G: f(ag, bg), B: f(ab, bb), A: 0xff}
}

// gradationT 是 GRADATION 0..=8 的方向映射（参考 render.rs::gradation_t，
// 映射本身是推断，见 DIV-FONT-003）。1 = 引擎默认（竖直上→下）。
func gradationT(gradation int, u, v float64) float64 {
	switch gradation {
	case 1:
		return v
	case 2:
		return 1 - v
	case 3:
		return u
	case 4:
		return 1 - u
	case 5:
		return (u + v) * 0.5
	case 6:
		return (u + 1 - v) * 0.5
	case 7:
		return (1 - u + v) * 0.5
	case 8:
		return (2 - u - v) * 0.5
	default:
		return 0
	}
}
