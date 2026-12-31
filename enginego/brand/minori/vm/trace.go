package vm

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// TraceHost 是测试用的 Host：把回调记成字符串，并保存可供 chain 使用的脚本。
//
// Go 没有 derive(Debug)，char 指令的轨迹用字段摘要代替 Rust 的结构体 Debug，
// 其余轨迹尽量与原测试宿主保持同样的文本，便于对照。
type TraceHost struct {
	HostDefaults
	Trace        []string
	Scripts      map[string]format.ScriptIR
	UnknownCount int
	MessageDone  bool
	VoiceActive  bool
	PanelMode    int64
	Edition      rune
}

// NewTraceHost 建一个默认（消息已完成、版本 e）的测试宿主。
func NewTraceHost() *TraceHost {
	return &TraceHost{
		Scripts:     map[string]format.ScriptIR{},
		MessageDone: true,
		Edition:     'e',
	}
}

// AddScript 登记一个可被 chain 加载的脚本，名字按 ASCII 小写匹配。
func (h *TraceHost) AddScript(name string, ir format.ScriptIR) {
	h.Scripts[asciiLower(name)] = ir
}

// TakeTrace 取走并清空轨迹。
func (h *TraceHost) TakeTrace() []string {
	t := h.Trace
	h.Trace = []string{}
	return t
}

// ScriptEdition 返回测试宿主的脚本版本。
func (h *TraceHost) ScriptEdition() rune { return h.Edition }

// StageFilters 记录滤镜状态。
func (h *TraceHost) StageFilters(f *StageFilters) {
	h.Trace = append(h.Trace, fmt.Sprintf("filters screen=%s overlay=%s hsv=%s",
		rustDebugStrings(f.Screen), rustDebugStrings(f.Overlay), rustDebugInts(f.Hsv)))
}

// Message 记录消息。
func (h *TraceHost) Message(m *format.Message, _ bool) {
	voice := "-"
	if m.Voice != nil {
		if len(m.Voice.Coords) == 0 {
			voice = m.Voice.Name
		} else {
			coords := make([]string, len(m.Voice.Coords))
			for i, c := range m.Voice.Coords {
				coords[i] = strconv.FormatInt(int64(c), 10)
			}
			voice = m.Voice.Name + "[" + strings.Join(coords, ",") + "]"
		}
	}
	h.Trace = append(h.Trace, fmt.Sprintf("message no=%d voice=%s body=%s", m.No, voice, strconv.Quote(m.BodyText())))
}

// MessageComplete 报告消息是否播放完。
func (h *TraceHost) MessageComplete() bool { return h.MessageDone }

// VoicePlaying 报告语音是否在播。
func (h *TraceHost) VoicePlaying() bool { return h.VoiceActive }

// Stage 记录舞台指令。
func (h *TraceHost) Stage(s *format.Stage) {
	h.Trace = append(h.Trace, fmt.Sprintf("stage layer=%s file=%s x=%s y=%s",
		s.Layer.String(), s.File.String(), s.X.String(), s.Y.String()))
}

// CharCmd 记录 .char 指令。
func (h *TraceHost) CharCmd(c *format.CharCmd) {
	h.Trace = append(h.Trace, "char "+charCmdSummary(c))
}

// Select 记录选择肢。
func (h *TraceHost) Select(s *format.Select) {
	items := make([]string, len(s.Choices))
	for i, c := range s.Choices {
		items[i] = c.Text + ":" + c.Target
	}
	h.Trace = append(h.Trace, fmt.Sprintf("select [%s]", strings.Join(items, ",")))
}

// Transition 记录转场。
func (h *TraceHost) Transition(t *format.Transition) {
	h.Trace = append(h.Trace, fmt.Sprintf("transition kind=%s mask=%s frames=%s",
		t.Kind.String(), t.Mask.String(), t.Frames.String()))
}

// ScrollVH 记录纵向/横向滚动。
func (h *TraceHost) ScrollVH(vertical bool, a, b int64) {
	direction := "h"
	if vertical {
		direction = "v"
	}
	h.Trace = append(h.Trace, fmt.Sprintf("scroll_%s a=%d b=%d", direction, a, b))
}

// Scroll 记录滚动。
func (h *TraceHost) Scroll(x, y, n int64) {
	h.Trace = append(h.Trace, fmt.Sprintf("scroll x=%d y=%d n=%d", x, y, n))
}

// ScrollXf 记录滚动特效。
func (h *TraceHost) ScrollXf(s *format.ScrollXf) {
	h.Trace = append(h.Trace, fmt.Sprintf(
		"scroll_xf bg=(%d,%d)->(%d,%d) fg=(%d,%d)->(%d,%d) dur=%d mode=%d",
		s.BgX0, s.BgY0, s.BgX1, s.BgY1, s.FgX0, s.FgY0, s.FgX1, s.FgY1, s.Duration, s.Mode))
}

// EndScroll 记录并报告没有活动滚动（测试宿主总是立即可继续）。
func (h *TraceHost) EndScroll(flag bool) bool {
	h.Trace = append(h.Trace, fmt.Sprintf("end_scroll flag=%t", flag))
	return false
}

// ShakeScreen 记录震屏。
func (h *TraceHost) ShakeScreen(mode string, a, b int64) {
	h.Trace = append(h.Trace, fmt.Sprintf("shake_screen mode=%s a=%d b=%d", mode, a, b))
}

// Effect 记录特效。
func (h *TraceHost) Effect(e *format.Effect) {
	h.Trace = append(h.Trace, fmt.Sprintf("effect name=%s name2=%s ints=[%s]",
		e.Name.String(), optionArg(e.Name2), argsText(e.Ints)))
}

// Effect2 记录第二类特效。
func (h *TraceHost) Effect2(e *format.Effect) {
	h.Trace = append(h.Trace, fmt.Sprintf("effect2 name=%s name2=%s ints=[%s]",
		e.Name.String(), optionArg(e.Name2), argsText(e.Ints)))
}

// PlayBgm 记录 BGM。
func (h *TraceHost) PlayBgm(p *format.PlayBgm) {
	h.Trace = append(h.Trace, fmt.Sprintf("play_bgm file=%s rest=[%s]", p.File.String(), argsText(p.Rest)))
}

// PlaySe 记录 SE。
func (h *TraceHost) PlaySe(p *format.PlaySe) {
	suffix := ""
	if idx := p.ChannelIndex(); idx != 0 {
		suffix = strconv.Itoa(idx + 1)
	}
	volume := "-"
	if p.Volume != nil {
		volume = strconv.FormatInt(*p.Volume, 10)
	}
	h.Trace = append(h.Trace, fmt.Sprintf("play_se%s file=%s vol=%s rest=[%s]",
		suffix, p.File.String(), volume, argsText(p.Rest)))
}

// PlayVoice 记录语音。
func (h *TraceHost) PlayVoice(name string, rest []format.Arg) {
	h.Trace = append(h.Trace, fmt.Sprintf("play_voice name=%s rest=[%s]", name, argsText(rest)))
}

// Movie 记录影片。
func (h *TraceHost) Movie(m *format.Movie) {
	line := fmt.Sprintf("movie id=%s file=%s w=%s h=%s skip=%s x=%s y=%s",
		m.ID.String(), m.File.String(),
		optionArgDefault(m.W, "1024"), optionArgDefault(m.H, "640"),
		optionArgDefault(m.Skip, "t"), optionArgDefault(m.X, "0"), optionArgDefault(m.Y, "0"))
	if m.Audio != nil {
		line += fmt.Sprintf(" audio=%s rate=%s channels=%s",
			m.Audio.File.String(), m.Audio.Rate.String(), m.Audio.Channels.String())
	}
	h.Trace = append(h.Trace, line)
}

// Panel 记录面板指令，并返回模式是否改变。
func (h *TraceHost) Panel(p *format.Panel) bool {
	h.Trace = append(h.Trace, fmt.Sprintf("panel args=[%s]", argsText(p.Args)))
	mode := int64(0)
	if len(p.Args) > 0 {
		mode = p.Args[0].ScriptInt(0)
	}
	changed := h.PanelMode != mode
	h.PanelMode = mode
	return changed
}

// Pragma 记录 pragma。
func (h *TraceHost) Pragma(name string) {
	h.Trace = append(h.Trace, "pragma "+name)
}

// End 记录脚本结束。
func (h *TraceHost) End() {
	h.Trace = append(h.Trace, "end")
}

// LoadScript 返回登记过的脚本副本。
func (h *TraceHost) LoadScript(name string) *format.ScriptIR {
	ir, ok := h.Scripts[asciiLower(name)]
	if !ok {
		return nil
	}
	return &format.ScriptIR{Nodes: append([]format.Node(nil), ir.Nodes...)}
}

// Unknown 记录未识别指令。
func (h *TraceHost) Unknown(raw *format.Raw) {
	h.UnknownCount++
	h.Trace = append(h.Trace, fmt.Sprintf("unknown tag=%s line=%s", raw.Tag, raw.Text))
}

var _ Host = (*TraceHost)(nil)

// asciiLower 只折叠 ASCII 大写，对应 Rust 的 to_ascii_lowercase。
func asciiLower(s string) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

func argsText(a []format.Arg) string {
	parts := make([]string, len(a))
	for i := range a {
		parts[i] = a[i].String()
	}
	return strings.Join(parts, ",")
}

func optionArg(a *format.Arg) string {
	if a == nil {
		return "-"
	}
	return a.String()
}

func optionArgDefault(a *format.Arg, def string) string {
	if a == nil {
		return def
	}
	return a.String()
}

// rustDebugStrings 复刻 Rust 对 [String; 3] 的 Debug 输出。
func rustDebugStrings(a [3]string) string {
	parts := make([]string, len(a))
	for i, s := range a {
		parts[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// rustDebugInts 复刻 Rust 对 [i64; 6] 的 Debug 输出。
func rustDebugInts(a [6]int64) string {
	parts := make([]string, len(a))
	for i, v := range a {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// charCmdSummary 是 CharCmd 的稳定字段摘要（Go 没有 derive(Debug)）。
func charCmdSummary(c *format.CharCmd) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tag=%d", c.Tag)
	switch c.Tag {
	case format.CharNamed:
		if c.Named != nil {
			fmt.Fprintf(&b, " named_tag=%d name=%q file=%q z=%d dx=%d dy=%d duration=%d",
				c.Named.Tag, c.Named.Name, c.Named.File, c.Named.Z, c.Named.Dx, c.Named.Dy, c.Named.Duration)
		}
		fmt.Fprintf(&b, " source=%q", c.Source)
	case format.CharLoad:
		fmt.Fprintf(&b, " id=%d file=%q position=%s", c.ID, c.File, optionPosition(c.Position))
	case format.CharPos:
		fmt.Fprintf(&b, " id=%d x=%d y=%d", c.ID, c.X, c.Y)
	case format.CharKeep, format.CharAvailable:
		fmt.Fprintf(&b, " id=%d", c.ID)
	case format.CharOrder2:
		fmt.Fprintf(&b, " id=%d z=%d", c.ID, c.Z)
	case format.CharBlendRate:
		fmt.Fprintf(&b, " target=%q rate=%d", c.Target, c.Rate)
	case format.CharVisible:
		fmt.Fprintf(&b, " target=%q visible=%t", c.Target, c.Visible)
	case format.CharMoveOfs:
		fmt.Fprintf(&b, " id=%d dx=%d dy=%d duration=%d target_alpha=%s",
			c.ID, c.Dx, c.Dy, c.Duration, optionU8(c.TargetAlpha))
	case format.CharMovie:
		fmt.Fprintf(&b, " target=%q file=%q", c.Target, c.File)
	case format.CharSeq:
		fmt.Fprintf(&b, " id=%d play=%t count=%d fps=%d reserved=%d", c.ID, c.Play, c.Count, c.FPS, c.Reserved)
	default:
		fmt.Fprintf(&b, " subcmd=%q args=[%s]", c.Subcmd, argsText(c.Args))
	}
	return b.String()
}

func optionPosition(p *[2]int32) string {
	if p == nil {
		return "None"
	}
	return fmt.Sprintf("Some([%d, %d])", p[0], p[1])
}

func optionU8(v *uint8) string {
	if v == nil {
		return "None"
	}
	return fmt.Sprintf("Some(%d)", *v)
}
