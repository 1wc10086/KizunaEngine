package text

import (
	"math"
	"strings"
)

const (
	// ShadowAlpha 是阴影的透明度。
	ShadowAlpha float32 = 0xBF / 255.0
	// ShadowOffset 是阴影相对正文的偏移。
	ShadowOffset float32 = 2
	// TextShadow 表示正文默认带阴影。
	TextShadow = true
)

// TextBox 是文本区域的偏移与矩形（左、上、右、下）。
type TextBox struct {
	OX   float32
	OY   float32
	Rect [4]float32
}

var (
	// MSG_BOX_PANEL1 是面板 1 的消息框。
	MSG_BOX_PANEL1 = TextBox{0, 457, [4]float32{104, 39, 918, 183}}
	// NAME_BOX_PANEL1 是面板 1 的姓名框。
	NAME_BOX_PANEL1 = TextBox{0, 457, [4]float32{104, 39, 918, 167}}
	// MSG_BOX_BAR 是字幕条的消息框。
	MSG_BOX_BAR = TextBox{0, 565, [4]float32{116, 5, 996, 85}}
	// NAME_BOX_BAR 是字幕条的姓名框。
	NAME_BOX_BAR = TextBox{0, 565, [4]float32{28, 5, 116, 85}}
	// MSG_BOX_FULL 是全屏消息框。
	MSG_BOX_FULL = TextBox{0, 0, [4]float32{182, 32, 930, 608}}
	// NAME_BOX_FULL 是全屏姓名框。
	NAME_BOX_FULL = TextBox{0, 0, [4]float32{94, 32, 182, 608}}
	// MSG_BOX_FULL2 是第二种全屏消息框。
	MSG_BOX_FULL2 = TextBox{0, 0, [4]float32{138, 32, 886, 608}}
	// MSG_BOX_HD 是高清面板的消息框。
	MSG_BOX_HD = TextBox{0, 478, [4]float32{116, 72, 1164, 232}}
	// NAME_BOX_HD 是高清面板的姓名框。
	NAME_BOX_HD = TextBox{0, 478, [4]float32{116, 24, 1164, 68}}
	// MSG_BOX_HD_FULL 是高清全屏消息框。
	MSG_BOX_HD_FULL = TextBox{0, 0, [4]float32{160, 48, 1120, 672}}
	// NAME_BOX_HD_FULL 是高清全屏姓名框。
	NAME_BOX_HD_FULL = TextBox{0, 0, [4]float32{60, 48, 160, 672}}
)

// Metrics 提供排版所需的字形度量，真正的字形绘制由 Flutter 完成。
type Metrics interface {
	// Advance 返回字符 r 在给定字号下的水平步进。
	Advance(r rune, size float32) float32
	// Ascent 返回给定字号下基线以上的高度。
	Ascent(size float32) float32
}

// Color 是 RGBA 颜色，分量范围 0..1。
type Color [4]float32

// Run 是一段已排版的文本。
//
// X 是片段左端的笔位，Y 是基线，Size 是字号。Ruby 是基元上的注音文本；
// 注音字形以独立 Run 输出（Size 为注音字号，Ruby 为空）。Color 非空时是
// 该片段的颜色。
type Run struct {
	Text  string
	X     float32
	Y     float32
	Size  float32
	Ruby  string
	Color *Color
}

// LayoutOptions 配置 Layout。
//
// Wrap 为假时只在显式换行处断行（姓名框）；Reveal 非空时最多显示这么多个
// 可见字符。
type LayoutOptions struct {
	Size      float32
	RubySize  float32
	Color     Color
	Shadow    bool
	FirstLine int
	Reveal    *int
	Wrap      bool
}

// lineBreaker 创建断行器；不折行时右边界取无穷远，整段排在一行。
func lineBreaker(box TextBox, size float32, shadow, wrap bool) *LineBreaker {
	right := box.Rect[2]
	if !wrap {
		right = float32(math.Inf(1))
	}
	return NewLineBreaker(box.Rect[0], right, size, shadow, true)
}

// Layout 按文本盒排版正文，返回按绘制顺序排列的文本片段。
//
// 它复刻原 layout_inner 的折行、基线、注音位置、首行偏移、逐字显示截断和
// 阴影步进；不含字形栅格化与纹理坐标。
func Layout(m Metrics, text string, box TextBox, opts LayoutOptions) []Run {
	segments := BodyTokens(text)
	top := box.Rect[1]
	right := box.Rect[2]
	widthMap := make(map[rune]float32)
	for _, seg := range segments {
		for _, t := range seg {
			if _, ok := widthMap[t.C]; !ok {
				widthMap[t.C] = m.Advance(t.C, opts.Size)
			}
		}
	}
	breaker := lineBreaker(box, opts.Size, opts.Shadow, opts.Wrap)
	for si, seg := range segments {
		if si > 0 {
			breaker.PushBreak()
		}
		for _, t := range seg {
			breaker.PushChar(t.C, widthMap[t.C])
		}
	}
	lines := breaker.Finish()
	ascent := float32(math.Round(float64(m.Ascent(opts.Size))))
	rubyAscent := float32(math.Round(float64(m.Ascent(opts.RubySize))))
	lineHeight := opts.Size + opts.RubySize - 1
	rubySpan := float32(math.Floor(float64((opts.Size+3)/4))) * 4
	var flat []BaseToken
	for _, seg := range segments {
		flat = append(flat, seg...)
	}
	tokIndex := 0
	color := opts.Color
	var runs []Run
	drawn := 0
outer:
	for li, line := range lines {
		lineTop := box.OY + top + float32(li+opts.FirstLine)*lineHeight
		baseline := lineTop + opts.RubySize + ascent
		pen := box.OX + line.StartX
		for _, c := range line.Text {
			var ruby string
			if tokIndex < len(flat) {
				t := flat[tokIndex]
				tokIndex++
				// 正常路径下断行器的字符序列就是基元序列。原程序在
				// debug 构建里断言相等、release 构建继续运行；这里不能
				// panic（C API 会把整个引擎帧变成错误），只在相等时取注音。
				if t.C == c {
					ruby = t.Ruby
				}
			}
			adv := m.Advance(c, opts.Size)
			if adv <= 0 {
				if c < 0x80 {
					adv = opts.Size * 0.5
				} else {
					adv = opts.Size
				}
			}
			extra := float32(0)
			if opts.Shadow && c != '￥' && c != '№' {
				extra = ShadowOffset
			}
			if opts.Reveal != nil && drawn >= *opts.Reveal {
				continue
			}
			runs = append(runs, Run{Text: string(c), X: pen, Y: baseline, Size: opts.Size, Ruby: ruby, Color: &color})
			if ruby != "" {
				est := float32(0)
				for _, rc := range ruby {
					if rc < 0x80 {
						est += 0.5
					} else {
						est++
					}
				}
				est *= opts.RubySize
				localX := pen - box.OX
				off := (rubySpan - est) * 0.5
				if localX+off < 0 {
					off = 0
				}
				limit := right - est - localX
				if off > limit {
					off = limit
				}
				rbaseline := lineTop + rubyAscent
				rpen := localX + off + box.OX
				for _, rc := range ruby {
					runs = append(runs, Run{Text: string(rc), X: rpen, Y: rbaseline, Size: opts.RubySize, Color: &color})
					if rc < 0x80 {
						rpen += opts.RubySize * 0.5
					} else {
						rpen += opts.RubySize
					}
				}
			}
			drawn++
			if opts.Reveal != nil && drawn >= *opts.Reveal {
				break outer
			}
			pen += adv + extra
		}
	}
	return runs
}

// LayoutText 是正文排版：带阴影、按框宽自动折行。
func LayoutText(m Metrics, text string, box TextBox, size, rubySize float32, color Color) []Run {
	return Layout(m, text, box, LayoutOptions{
		Size: size, RubySize: rubySize, Color: color, Shadow: TextShadow, Wrap: true,
	})
}

// LayoutName 是姓名框排版：只排一行，不按框宽自动折行。
//
// 窄的姓名框（字幕条、竖排模式）按正文的折行余量只放得下两个字，
// 三个字的名字（含全角空格对齐的“優　子”）会被拆成两行。
func LayoutName(m Metrics, text string, box TextBox, size, rubySize float32, color Color, shadow bool) []Run {
	return Layout(m, text, box, LayoutOptions{
		Size: size, RubySize: rubySize, Color: color, Shadow: shadow,
	})
}

// SpeakerDisplayForPanel 返回面板模式下显示的说话人名字，第二个返回值
// 为 false 表示不显示。
//
// panelMode 为 4 时不显示；以 '@' 开头的名字显示为问号；以 '#' 开头或空
// 名字不显示；panelMode 为 1 时用【】括起。
func SpeakerDisplayForPanel(speaker string, panelMode int64) (string, bool) {
	if panelMode == 4 {
		return "", false
	}
	if strings.HasPrefix(speaker, "@") {
		if panelMode == 1 {
			return "【？？？】", true
		}
		return "？？？", true
	}
	if strings.HasPrefix(speaker, "#") || speaker == "" {
		return "", false
	}
	if panelMode == 1 {
		return "【" + speaker + "】", true
	}
	return speaker, true
}

// SpeakerDisplay 是消息框（panel 1）的说话人显示。
func SpeakerDisplay(speaker string) (string, bool) {
	return SpeakerDisplayForPanel(speaker, 1)
}
