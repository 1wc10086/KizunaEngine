package format

// Minori 脚本 IR：把 .sc/.inc 文本解析成节点，再序列化回文本。
//
// 解析规则来自原程序的命令表：已登记的命令变成结构化节点，参数不对的已登记
// 命令与未知命令保留为 Raw，行首词查不到的整行变成 NoOp（原程序加载时直接
// 丢弃）。行首 [e]/[j] 版本前缀记录在节点上，不参与命令分发。

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxSEChannels 是 playSE 系列的最大声道数。
const MaxSEChannels = 16

// SEChannelNames 是各声道的状态名。
var SEChannelNames = [MaxSEChannels]string{
	"se1", "se2", "se3", "se4", "se5", "se6", "se7", "se8",
	"se9", "se10", "se11", "se12", "se13", "se14", "se15", "se16",
}

// seCommandTags 是各声道对应的脚本命令名。
var seCommandTags = [MaxSEChannels]string{
	"playSE", "playSE2", "playSE3", "playSE4", "playSE5", "playSE6", "playSE7", "playSE8",
	"playSE9", "playSE10", "playSE11", "playSE12", "playSE13", "playSE14", "playSE15", "playSE16",
}

// KnownTags 是覆盖统计里算作“已支持”的标签。
var KnownTags = []string{
	"setGlobal", "set", "if", "label", "chain", "end", "stage", "char", "select",
	"transition", "wait", "message", "playBGM", "playBGM2", "playSE", "playSE2",
	"playSE3", "panel", "pragma", "goto", "endScroll", "vscroll", "hscroll",
	"scroll", "scrollXF", "playVoice", "shakeScreen", "effect", "effect2",
	"movie", "movie2",
}

// ScriptIR 是一份脚本的节点序列。
type ScriptIR struct {
	Nodes []Node `json:"nodes"`
}

// Node 是一个脚本节点；Edition 为 0 表示没有 [e]/[j] 前缀。
//
// Rust 用 Option<char>；Go 用 rune 的零值表示缺失，因为合法的前缀只有
// 'e'/'j'，不可能是 NUL。
type Node struct {
	Line    uint32   `json:"line"`
	Edition rune     `json:"edition,omitempty"`
	Kind    NodeKind `json:"kind"`
}

// HasEdition 报告节点是否带版本前缀。
func (n *Node) HasEdition() bool { return n.Edition != 0 }

// NodeKindTag 是 NodeKind 的判别标签。
type NodeKindTag uint8

const (
	NodeKindNoOp NodeKindTag = iota
	NodeKindMessage
	NodeKindSetGlobal
	NodeKindSet
	NodeKindIf
	NodeKindLabel
	NodeKindChain
	NodeKindEnd
	NodeKindStage
	NodeKindChar
	NodeKindSelect
	NodeKindTransition
	NodeKindWait
	NodeKindPlayBgm
	NodeKindPlaySe
	NodeKindPanel
	NodeKindPragma
	NodeKindGoto
	NodeKindEndScroll
	NodeKindVscroll
	NodeKindHscroll
	NodeKindScroll
	NodeKindScrollXf
	NodeKindPlayVoice
	NodeKindShakeScreen
	NodeKindEffect
	NodeKindEffect2
	NodeKindMovie
	NodeKindScreen
	NodeKindOverlay
	NodeKindHsvFilter
	NodeKindFrame
	NodeKindCutin
	NodeKindRotateFg
	NodeKindRaw
)

// NodeKind 是一个带标签的联合体：Tag 决定哪个字段有效。
//
// Rust 的 enum 变体在这里用 Tag + 可选负载字段表达；调用方先看 Tag，
// 再取对应字段。所有负载都是指针，避免大结构被复制。
type NodeKind struct {
	Tag         NodeKindTag
	NoOp        *NoOp
	Message     *Message
	SetGlobal   *Assign
	Set         *Assign
	If          *If
	Label       *Label
	Chain       *Chain
	Stage       *Stage
	Char        *CharCmd
	Select      *Select
	Transition  *Transition
	Wait        *Wait
	PlayBgm     *PlayBgm
	PlaySe      *PlaySe
	Panel       *Panel
	Pragma      *Pragma
	Goto        *Goto
	EndScroll   *EndScroll
	Vscroll     *Scroll2
	Hscroll     *Scroll2
	Scroll      *Scroll3
	ScrollXf    *ScrollXf
	PlayVoice   *PlayVoice
	ShakeScreen *ShakeScreen
	Effect      *Effect
	Effect2     *Effect
	Movie       *Movie
	Screen      *ScreenFilter
	Overlay     *ScreenFilter
	HsvFilter   *HsvFilter
	Frame       *Frame
	Cutin       *Cutin
	RotateFg    *Rotate
	Raw         *Raw
}

// NoOp 是无操作行。
type NoOp struct {
	Kind NoOpKind `json:"kind"`
}

// NoOpKindTag 是 NoOpKind 的判别标签。
type NoOpKindTag uint8

const (
	NoOpComment NoOpKindTag = iota
	NoOpBlank
	NoOpUnregistered
)

// NoOpKind 区分注释、空行与未登记行。
type NoOpKind struct {
	Tag  NoOpKindTag `json:"tag"`
	Text string      `json:"text,omitempty"`
}

// ArgTag 是 Arg 的判别标签。
type ArgTag uint8

const (
	ArgStar ArgTag = iota
	ArgInt
	ArgWord
)

// Arg 是一个脚本参数：`*`、整数或普通词。
type Arg struct {
	Tag  ArgTag
	Int  int64
	Word string
}

func starArg() Arg         { return Arg{Tag: ArgStar} }
func intArg(v int64) Arg   { return Arg{Tag: ArgInt, Int: v} }
func wordArg(s string) Arg { return Arg{Tag: ArgWord, Word: s} }

// ParseArg 对应 Rust 的 Arg::parse：只有能原样往返的十进制才是整数。
func ParseArg(s string) Arg {
	if s == "*" {
		return starArg()
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		if strconv.FormatInt(v, 10) == s {
			return intArg(v)
		}
	}
	return wordArg(s)
}

// String 返回参数的脚本文本形式。
func (a Arg) String() string {
	switch a.Tag {
	case ArgStar:
		return "*"
	case ArgInt:
		return strconv.FormatInt(a.Int, 10)
	default:
		return a.Word
	}
}

// AsI64 只在参数是整数时返回值。
func (a Arg) AsI64() (int64, bool) {
	if a.Tag == ArgInt {
		return a.Int, true
	}
	return 0, false
}

// AsFlag 把词首字符解释成开关：1-9/t/T 为真，0/f/F 为假。
func (a Arg) AsFlag() (bool, bool) {
	if a.Tag != ArgWord || a.Word == "" {
		return false, false
	}
	c, _ := utf8.DecodeRuneInString(a.Word)
	switch {
	case c >= '1' && c <= '9' || c == 't' || c == 'T':
		return true, true
	case c == '0' || c == 'f' || c == 'F':
		return false, true
	default:
		return false, false
	}
}

// ScriptInt 把参数转成整数：整数原样，词取前导整数，失败用 default。
func (a Arg) ScriptInt(defaultValue int64) int64 {
	switch a.Tag {
	case ArgInt:
		return a.Int
	case ArgWord:
		if v, ok := scanIntPrefix(a.Word); ok {
			return v
		}
		return defaultValue
	default:
		return defaultValue
	}
}

// scanIntPrefix 取开头可选符号加 ASCII 数字组成的整数。
func scanIntPrefix(s string) (int64, bool) {
	s = strings.TrimLeftFunc(s, isRustSpace)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i <= digits {
		return 0, false
	}
	v, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// Message 是一条 .message 指令。
type Message struct {
	No      uint32      `json:"no"`
	Voice   *VoiceRef   `json:"voice,omitempty"`
	Speaker *Speaker    `json:"speaker,omitempty"`
	Body    []BodyToken `json:"body"`
}

// VoiceRef 是语音引用：名字加可选的坐标列表。
type VoiceRef struct {
	Name   string  `json:"name"`
	Coords []int32 `json:"coords"`
}

// Speaker 是说话人；Sep 为 nil 表示原文没有 @/# 前缀。
type Speaker struct {
	Sep  *SpeakerSep `json:"sep,omitempty"`
	Text string      `json:"text"`
}

// Token 返回带分隔符的原始说话人 token。
func (s *Speaker) Token() string {
	if s.Sep != nil {
		return string(s.Sep.Ch()) + s.Text
	}
	return s.Text
}

// SpeakerSep 是说话人分隔符。
type SpeakerSep uint8

const (
	SpeakerSepAt SpeakerSep = iota
	SpeakerSepHash
)

// Ch 返回分隔符字符。
func (s SpeakerSep) Ch() rune {
	if s == SpeakerSepHash {
		return '#'
	}
	return '@'
}

// BodyTokenTag 是 BodyToken 的判别标签。
type BodyTokenTag uint8

const (
	BodyText BodyTokenTag = iota
	BodyCtrl
)

// BodyToken 是正文的一段：普通文本或 `\x` 控制符。
type BodyToken struct {
	Tag  BodyTokenTag
	Text string
}

// BodyText 把正文各段拼回字符串（含控制符）。
func (m *Message) BodyText() string {
	var b strings.Builder
	for _, token := range m.Body {
		b.WriteString(token.Text)
	}
	return b.String()
}

// Assign 是 set/setGlobal 的赋值。
type Assign struct {
	Var   string      `json:"var"`
	Value AssignValue `json:"value"`
}

// AssignValueTag 是 AssignValue 的判别标签。
type AssignValueTag uint8

const (
	AssignSimple AssignValueTag = iota
	AssignBinary
)

// AssignValue 是简单值或二元表达式。
type AssignValue struct {
	Tag    AssignValueTag
	Simple Arg
	Lhs    Arg
	Op     BinOp
	Rhs    Arg
}

// String 返回赋值表达式的文本形式。
func (v AssignValue) String() string {
	if v.Tag == AssignSimple {
		return v.Simple.String()
	}
	return fmt.Sprintf("%s %s %s", v.Lhs.String(), v.Op.String(), v.Rhs.String())
}

// BinOp 是二元运算符。
type BinOp uint8

const (
	BinOpOr BinOp = iota
	BinOpAnd
	BinOpAdd
	BinOpSub
	BinOpMul
	BinOpDiv
	BinOpMod
)

// ParseBinOp 从脚本文本解析运算符。
func ParseBinOp(s string) (BinOp, bool) {
	switch s {
	case "|":
		return BinOpOr, true
	case "&":
		return BinOpAnd, true
	case "+":
		return BinOpAdd, true
	case "-":
		return BinOpSub, true
	case "*":
		return BinOpMul, true
	case "/":
		return BinOpDiv, true
	case "%":
		return BinOpMod, true
	}
	return 0, false
}

// String 返回运算符文本。
func (o BinOp) String() string {
	switch o {
	case BinOpOr:
		return "|"
	case BinOpAnd:
		return "&"
	case BinOpAdd:
		return "+"
	case BinOpSub:
		return "-"
	case BinOpMul:
		return "*"
	case BinOpDiv:
		return "/"
	default:
		return "%"
	}
}

// If 是条件跳转。
type If struct {
	Var    string `json:"var"`
	Op     CmpOp  `json:"op"`
	Value  Arg    `json:"value"`
	Target string `json:"target"`
}

// CmpOp 是比较运算符。
type CmpOp uint8

const (
	CmpEq CmpOp = iota
	CmpNe
	CmpLe
	CmpGe
	CmpLt
	CmpGt
)

// ParseCmpOp 从脚本文本解析比较运算符。
func ParseCmpOp(s string) (CmpOp, bool) {
	switch s {
	case "==":
		return CmpEq, true
	case "!=":
		return CmpNe, true
	case "<=":
		return CmpLe, true
	case ">=":
		return CmpGe, true
	case "<":
		return CmpLt, true
	case ">":
		return CmpGt, true
	}
	return 0, false
}

// String 返回比较运算符文本。
func (o CmpOp) String() string {
	switch o {
	case CmpEq:
		return "=="
	case CmpNe:
		return "!="
	case CmpLe:
		return "<="
	case CmpGe:
		return ">="
	case CmpLt:
		return "<"
	default:
		return ">"
	}
}

// Label 是跳转标签。
type Label struct {
	Name string `json:"name"`
}

// Chain 是链式脚本调用。
type Chain struct {
	Script string `json:"script"`
}

// Stage 是 .stage 指令。
type Stage struct {
	Layer   Arg          `json:"layer"`
	File    Arg          `json:"file"`
	X       Arg          `json:"x"`
	Y       Arg          `json:"y"`
	RawArgs []Arg        `json:"raw_args,omitempty"`
	Native  *NativeStage `json:"native,omitempty"`
}

// NamedLayerCommandTag 是 NamedLayerCommand 的判别标签。
type NamedLayerCommandTag uint8

const (
	NamedDefine NamedLayerCommandTag = iota
	NamedLoad
	NamedMoveOfs
	NamedFinish
	NamedFinishAll
	NamedUpdate
)

// NamedLayerCommand 是 @define/@load/@moveofs 等命名图层指令。
type NamedLayerCommand struct {
	Tag         NamedLayerCommandTag
	Name        string
	Z           int64
	Position    *[2]int32
	KeepX       bool
	File        string
	Dx          int32
	Dy          int32
	Duration    uint32
	TargetAlpha *uint8
}

// CharCmdTag 是 CharCmd 的判别标签。
type CharCmdTag uint8

const (
	CharNamed CharCmdTag = iota
	CharLoad
	CharPos
	CharKeep
	CharOrder2
	CharAvailable
	CharBlendRate
	CharVisible
	CharMoveOfs
	CharMovie
	CharSeq
	CharOther
)

// CharCmd 是 .char 指令的各种形态。
type CharCmd struct {
	Tag         CharCmdTag
	Named       *NamedLayerCommand
	Source      string
	ID          int64
	File        string
	Position    *[2]int32
	X           int64
	Y           int64
	Z           int64
	Target      string
	Rate        uint8
	Visible     bool
	Dx          int32
	Dy          int32
	Duration    uint32
	TargetAlpha *uint8
	Play        bool
	Count       int64
	FPS         int64
	Reserved    int64
	Subcmd      string
	Args        []Arg
}

// SelectChoice 是一个选项。
type SelectChoice struct {
	Text   string `json:"text"`
	Target string `json:"target"`
}

// Select 是 .select 指令。
type Select struct {
	Choices []SelectChoice `json:"choices"`
}

// ScrollXf 是 .scrollXF 的 10 个整数参数。
type ScrollXf struct {
	BgX0, BgY0, BgX1, BgY1 int64
	FgX0, FgY0, FgX1, FgY1 int64
	Duration               int64
	Mode                   int64
}

// Transition 是转场指令。
type Transition struct {
	Kind   Arg `json:"kind"`
	Mask   Arg `json:"mask"`
	Frames Arg `json:"frames"`
}

// Wait 是等待指令。
type Wait struct {
	Frames Arg `json:"frames"`
}

// PlayBgm 是 playBGM / playBGM2。
type PlayBgm struct {
	Secondary bool  `json:"secondary"`
	File      Arg   `json:"file"`
	Rest      []Arg `json:"rest"`
}

// CommandTag 返回实际命令名。
func (p *PlayBgm) CommandTag() string {
	if p.Secondary {
		return "playBGM2"
	}
	return "playBGM"
}

// StatePrefix 返回状态键前缀。
func (p *PlayBgm) StatePrefix() string {
	if p.Secondary {
		return "bgm2"
	}
	return "bgm"
}

// FadeIn 返回淡入时长（缺省 1，参数缺省 2）。
func (p *PlayBgm) FadeIn() int64 {
	if len(p.Rest) == 0 {
		return 1
	}
	return p.Rest[0].ScriptInt(2)
}

// FadeOut 返回淡出时长。
func (p *PlayBgm) FadeOut() int64 {
	if len(p.Rest) < 2 {
		return 1
	}
	return p.Rest[1].ScriptInt(2)
}

// Volume 返回音量（缺省 100）。
func (p *PlayBgm) Volume() int64 {
	if len(p.Rest) < 3 {
		return 100
	}
	return p.Rest[2].ScriptInt(100)
}

// PlaySe 是 playSE 系列。
type PlaySe struct {
	Se2     bool   `json:"se2"`
	Channel int    `json:"channel"`
	File    Arg    `json:"file"`
	Volume  *int64 `json:"volume,omitempty"`
	Rest    []Arg  `json:"rest"`
}

// ChannelIndex 返回有效声道：老式 playSE2 的 channel 是 0 但 se2 为真。
func (p *PlaySe) ChannelIndex() int {
	if p.Channel == 0 && p.Se2 {
		return 1
	}
	return p.Channel
}

// CommandTag 返回实际命令名。
func (p *PlaySe) CommandTag() string {
	index := p.ChannelIndex()
	if index >= 0 && index < len(seCommandTags) {
		return seCommandTags[index]
	}
	return "playSE?"
}

// Looping 报告第一个剩余参数是否以 't' 开头。
func (p *PlaySe) Looping() bool {
	return len(p.Rest) > 0 && p.Rest[0].Tag == ArgWord &&
		len(p.Rest[0].Word) > 0 && p.Rest[0].Word[0] == 't'
}

// FadeIn 返回淡入时长（缺省 2）。
func (p *PlaySe) FadeIn() int64 {
	if len(p.Rest) < 2 {
		return 2
	}
	return p.Rest[1].ScriptInt(2)
}

// FadeOut 返回淡出时长（缺省 2）。
func (p *PlaySe) FadeOut() int64 {
	if len(p.Rest) < 3 {
		return 2
	}
	return p.Rest[2].ScriptInt(2)
}

// Panel 是 .panel 指令（参数可空）。
type Panel struct {
	Args []Arg `json:"args"`
}

// Pragma 是 .pragma 指令。
type Pragma struct {
	Name string `json:"name"`
}

// Raw 是未结构化但保留原文的指令。
type Raw struct {
	Tag  string `json:"tag"`
	Text string `json:"text"`
}

// Goto 是 .goto 指令。
type Goto struct {
	Target string `json:"target"`
}

// EndScroll 是 .endScroll 指令。
type EndScroll struct {
	Flag Arg   `json:"flag"`
	Rest []Arg `json:"rest"`
}

// Scroll2 是 .vscroll/.hscroll 的参数。
type Scroll2 struct {
	A Arg  `json:"a"`
	B *Arg `json:"b,omitempty"`
}

// Scroll3 是 .scroll 的参数。
type Scroll3 struct {
	X    Arg  `json:"x"`
	Y    *Arg `json:"y,omitempty"`
	N    *Arg `json:"n,omitempty"`
	Flag *Arg `json:"flag,omitempty"`
}

// PlayVoice 是 .playVoice 指令。
type PlayVoice struct {
	Name Arg   `json:"name"`
	Rest []Arg `json:"rest"`
}

// ScreenFilter 是 .screen/.overlay：两个参数是“背景 立绘”，三个参数是
// “前景 背景 立绘”；`*` 清空。两参数时前景保持原值（Fg 为 nil）。
type ScreenFilter struct {
	Fg *string `json:"fg,omitempty"`
	Bg string  `json:"bg"`
	St string  `json:"st"`
}

// HsvFilter 是 .HSVfilter 的 6 个整数。
type HsvFilter struct {
	Values [6]int64 `json:"values"`
}

// Frame 是 .frame <图>；`*` 清除（File 为空）。
type Frame struct {
	File string `json:"file"`
}

// CutinTag 是 Cutin 的判别标签。
type CutinTag uint8

const (
	CutinLoad CutinTag = iota
	CutinPresent
	CutinRelease
	CutinReleaseAll
)

// Cutin 是 .cutin load|present|release <图> 与 .cutin releaseall。
type Cutin struct {
	Tag  CutinTag
	Name string
}

// Rotate 是 .rotateFG start|wait|set|end ...。
type Rotate struct {
	Sub  string `json:"sub"`
	Args []Arg  `json:"args"`
}

// ShakeScreen 是 .shakeScreen 的三个参数。
type ShakeScreen struct {
	Mode Arg `json:"mode"`
	A    Arg `json:"a"`
	B    Arg `json:"b"`
}

// Effect 是 .effect/.effect2 的参数。
type Effect struct {
	Name  Arg   `json:"name"`
	Name2 *Arg  `json:"name2,omitempty"`
	Ints  []Arg `json:"ints"`
}

// Movie 是 .movie/.movie2。
type Movie struct {
	// ID 是 .movie 的编号；.movie2 没有编号，固定为 *。
	ID   Arg  `json:"id"`
	File Arg  `json:"file"`
	W    *Arg `json:"w,omitempty"`
	H    *Arg `json:"h,omitempty"`
	Skip *Arg `json:"skip,omitempty"`
	X    *Arg `json:"x,omitempty"`
	Y    *Arg `json:"y,omitempty"`
	// Audio 是 .movie2 的独立音轨；有值时这条指令按 .movie2 序列化。
	Audio *MovieAudio `json:"audio,omitempty"`
}

// MovieAudio 是 .movie2 的音轨部分。
type MovieAudio struct {
	File     Arg `json:"file"`
	Rate     Arg `json:"rate"`
	Channels Arg `json:"channels"`
}

// SplitEdition 拆出行首 [e]/[j] 版本前缀（第 3 个字符是 `]`）。
//
// 第一个返回值 0 表示没有前缀。前缀之后的内容照常解析：`[e].wait 20` 是带
// e 前缀的 .wait 20；`[j]:.wait 200` 去掉前缀后首词是 `:.wait`，原程序命令表
// 里没有这个词，整行在加载时就被丢弃。
func SplitEdition(line string) (rune, string) {
	if len(line) >= 3 && line[0] == '[' && line[2] == ']' && (line[1] == 'e' || line[1] == 'j') {
		return rune(line[1]), line[3:]
	}
	return 0, line
}

// GB2312PairStats 统计 GB2312 双字节字数与其它非 ASCII 字节数。
//
// 日文 CP932 文本里假名与多数汉字的尾字节会落到 GB2312 范围之外，很难全是
// GB2312 双字节，因此这个比例可用于判断原生简体中文版的脚本编码。
func GB2312PairStats(bytes []byte) (pairs, other int) {
	i := 0
	for i < len(bytes) {
		b := bytes[i]
		if b < 0x80 {
			i++
		} else if b >= 0xa1 && b <= 0xfe && i+1 < len(bytes) && bytes[i+1] >= 0xa1 && bytes[i+1] <= 0xfe {
			pairs++
			i += 2
		} else {
			other++
			i++
		}
	}
	return pairs, other
}

// isPureGB2312OrASCII 报告字节是否只由 ASCII 与 GB2312 双字节组成，
// 且至少有一个非 ASCII 字节。
func isPureGB2312OrASCII(bytes []byte) bool {
	i := 0
	hasNonASCII := false
	for i < len(bytes) {
		b := bytes[i]
		if b < 0x80 {
			i++
		} else if b >= 0xa1 && b <= 0xfe {
			if i+1 >= len(bytes) {
				return false
			}
			if trail := bytes[i+1]; trail < 0xa1 || trail > 0xfe {
				return false
			}
			hasNonASCII = true
			i += 2
		} else {
			return false
		}
	}
	return hasNonASCII
}

// decodeLocalizedSpeaker 解码说话人：纯 ASCII 原样，纯 GB2312 按 GBK，
// 其余按 CP932。
func decodeLocalizedSpeaker(bytes []byte) string {
	if isASCIIBytes(bytes) {
		return string(bytes)
	}
	if isPureGB2312OrASCII(bytes) {
		if text, hadErrors := decodeWithErrors(gbkDecoder(), bytes); !hadErrors {
			return text
		}
	}
	return CP932ToString(bytes)
}

// isASCIIBytes 报告字节是否全为 ASCII。
func isASCIIBytes(bytes []byte) bool {
	for _, b := range bytes {
		if b >= 0x80 {
			return false
		}
	}
	return true
}

// TryParseChineseBytes 解析汉化脚本；GBK 正文非法时返回错误。
func (s *ScriptIR) TryParseChineseBytes(bytes []byte) (*ScriptIR, error) {
	return parseChineseBytesInner(bytes, true)
}

// ParseChineseBytes 解析汉化脚本，非严格模式不会失败。
func (s *ScriptIR) ParseChineseBytes(bytes []byte) *ScriptIR {
	ir, _ := parseChineseBytesInner(bytes, false)
	return ir
}

// ErrGBKInvalid 是汉化脚本里 GBK 字节非法的错误。
var ErrGBKInvalid = fmt.Errorf("GBK 编码无效")

// parseChineseBytesInner 逐行解码汉化脚本：.message 的正文与 .select 用 GBK，
// 其余字段先 CP932 再 GBK，命令元数据保持 CP932。
func parseChineseBytesInner(bytes []byte, strict bool) (*ScriptIR, error) {
	if utf8.Valid(bytes) {
		text := strings.TrimLeft(string(bytes), "\uFEFF")
		text = strings.ReplaceAll(text, "\t", " ")
		ir := ParseScript(text)
		return ir, nil
	}
	var text strings.Builder
	for _, line := range splitByteLines(bytes) {
		line = bytesTrimSuffix(line, '\r')
		// 先拆版本标记，避免带标记的台词退回整行 CP932 解码。
		if len(line) >= 3 && (string(line[:3]) == "[e]" || string(line[:3]) == "[j]") {
			text.Write(line[:3])
			line = line[3:]
		}
		delimiter := byte(' ')
		if hasPrefixBytes(line, []byte(".message\t")) {
			delimiter = '\t'
		}
		fields := splitNBytes(line, delimiter, 5)
		if len(fields) == 5 && string(fields[0]) == ".message" {
			for _, field := range fields[:3] {
				text.WriteString(CP932OrGBKToString(field))
				text.WriteByte(' ')
			}
			text.WriteString(decodeLocalizedSpeaker(fields[3]))
			text.WriteByte(' ')
			body, hadErrors := decodeWithErrors(gbkDecoder(), fields[4])
			if hadErrors && strict {
				return nil, ErrGBKInvalid
			}
			text.WriteString(strings.ReplaceAll(body, "\t", " "))
		} else if hasPrefixBytes(line, []byte(".select ")) || hasPrefixBytes(line, []byte(".select\t")) {
			decoded, hadErrors := decodeWithErrors(gbkDecoder(), line)
			if hadErrors && strict {
				return nil, ErrGBKInvalid
			}
			text.WriteString(strings.ReplaceAll(decoded, "\t", " "))
		} else {
			text.WriteString(strings.ReplaceAll(CP932OrGBKToString(line), "\t", " "))
		}
		text.WriteByte('\n')
	}
	return ParseScript(text.String()), nil
}

// splitByteLines 按 '\n' 切分，保留最后一段（Rust split 语义）。
func splitByteLines(bytes []byte) [][]byte {
	lines := make([][]byte, 0, 16)
	start := 0
	for i, b := range bytes {
		if b == '\n' {
			lines = append(lines, bytes[start:i])
			start = i + 1
		}
	}
	lines = append(lines, bytes[start:])
	return lines
}

// bytesTrimSuffix 去掉一个字节后缀。
func bytesTrimSuffix(bytes []byte, suffix byte) []byte {
	if len(bytes) > 0 && bytes[len(bytes)-1] == suffix {
		return bytes[:len(bytes)-1]
	}
	return bytes
}

// hasPrefixBytes 报告字节串是否以 prefix 开头。
func hasPrefixBytes(bytes, prefix []byte) bool {
	if len(bytes) < len(prefix) {
		return false
	}
	for i := range prefix {
		if bytes[i] != prefix[i] {
			return false
		}
	}
	return true
}

// splitNBytes 是按字节分隔符的 splitn：最多 n 段，最后一段保留剩余内容。
func splitNBytes(bytes []byte, delimiter byte, n int) [][]byte {
	if n < 1 {
		n = 1
	}
	fields := make([][]byte, 0, n)
	start := 0
	for i := 0; i < len(bytes) && len(fields) < n-1; i++ {
		if bytes[i] == delimiter {
			fields = append(fields, bytes[start:i])
			start = i + 1
		}
	}
	fields = append(fields, bytes[start:])
	return fields
}

// ParseScriptBytes 按 CP932 解码后解析脚本。
func (s *ScriptIR) ParseScriptBytes(bytes []byte) *ScriptIR {
	return ParseScript(CP932ToString(bytes))
}

// ParseScript 逐行解析脚本，行号从 1 开始，保留 [e]/[j] 前缀。
func ParseScript(text string) *ScriptIR {
	lines := rustLines(text)
	nodes := make([]Node, 0, len(lines))
	for i, line := range lines {
		edition, body := SplitEdition(line)
		nodes = append(nodes, Node{Line: uint32(i + 1), Edition: edition, Kind: parseScriptLine(body)})
	}
	return &ScriptIR{Nodes: nodes}
}

// Serialize 把 IR 写回文本：每行以 CRLF 结尾，保留版本前缀。
func (s *ScriptIR) Serialize() string {
	var b strings.Builder
	for i := range s.Nodes {
		node := &s.Nodes[i]
		if node.Edition != 0 {
			b.WriteByte('[')
			b.WriteRune(node.Edition)
			b.WriteByte(']')
		}
		b.WriteString(node.Kind.ToLine())
		b.WriteString("\r\n")
	}
	return b.String()
}

// ScriptStats 是脚本覆盖统计。
type ScriptStats struct {
	Lines              int            `json:"lines"`
	CommandLines       int            `json:"command_lines"`
	Structured         int            `json:"structured"`
	Raw                int            `json:"raw"`
	KnownTagLines      int            `json:"known_tag_lines"`
	KnownTagStructured int            `json:"known_tag_structured"`
	RawByTag           map[string]int `json:"raw_by_tag"`
}

// KnownStructuredRate 返回已支持标签里结构化的比例；没有样本时返回
// (0, false)。
func (s *ScriptStats) KnownStructuredRate() (float64, bool) {
	if s.KnownTagLines == 0 {
		return 0, false
	}
	return float64(s.KnownTagStructured) / float64(s.KnownTagLines), true
}

// Merge 把另一份统计累加进来。
func (s *ScriptStats) Merge(other *ScriptStats) {
	s.Lines += other.Lines
	s.CommandLines += other.CommandLines
	s.Structured += other.Structured
	s.Raw += other.Raw
	s.KnownTagLines += other.KnownTagLines
	s.KnownTagStructured += other.KnownTagStructured
	if s.RawByTag == nil {
		s.RawByTag = make(map[string]int)
	}
	for tag, count := range other.RawByTag {
		s.RawByTag[tag] += count
	}
}

// Stats 统计节点覆盖情况。
func (s *ScriptIR) Stats() ScriptStats {
	st := ScriptStats{RawByTag: make(map[string]int)}
	known := make(map[string]struct{}, len(KnownTags))
	for _, tag := range KnownTags {
		known[tag] = struct{}{}
	}
	for i := range s.Nodes {
		node := &s.Nodes[i]
		st.Lines++
		kind := &node.Kind
		switch kind.Tag {
		case NodeKindNoOp:
			continue
		case NodeKindRaw:
			st.CommandLines++
			st.Raw++
			tag := kind.Raw.Tag
			st.RawByTag[tag]++
			if _, ok := known[tag]; ok {
				st.KnownTagLines++
			}
		default:
			st.CommandLines++
			st.Structured++
			tag := kind.TagString()
			if _, ok := known[tag]; ok {
				st.KnownTagLines++
				st.KnownTagStructured++
			}
		}
	}
	return st
}

// TagString 返回节点类别对应的脚本标签（对应 Rust NodeKind::tag）。
func (k *NodeKind) TagString() string {
	switch k.Tag {
	case NodeKindNoOp:
		return ""
	case NodeKindMessage:
		return "message"
	case NodeKindSetGlobal:
		return "setGlobal"
	case NodeKindSet:
		return "set"
	case NodeKindIf:
		return "if"
	case NodeKindLabel:
		return "label"
	case NodeKindChain:
		return "chain"
	case NodeKindEnd:
		return "end"
	case NodeKindStage:
		return "stage"
	case NodeKindChar:
		return "char"
	case NodeKindSelect:
		return "select"
	case NodeKindTransition:
		return "transition"
	case NodeKindWait:
		return "wait"
	case NodeKindPlayBgm:
		if k.PlayBgm != nil {
			return k.PlayBgm.CommandTag()
		}
		return "playBGM"
	case NodeKindPlaySe:
		if k.PlaySe != nil {
			return k.PlaySe.CommandTag()
		}
		return "playSE"
	case NodeKindPanel:
		return "panel"
	case NodeKindPragma:
		return "pragma"
	case NodeKindGoto:
		return "goto"
	case NodeKindEndScroll:
		return "endScroll"
	case NodeKindVscroll:
		return "vscroll"
	case NodeKindHscroll:
		return "hscroll"
	case NodeKindScroll:
		return "scroll"
	case NodeKindScrollXf:
		return "scrollXF"
	case NodeKindPlayVoice:
		return "playVoice"
	case NodeKindShakeScreen:
		return "shakeScreen"
	case NodeKindEffect:
		return "effect"
	case NodeKindEffect2:
		return "effect2"
	case NodeKindMovie:
		if k.Movie != nil && k.Movie.Audio != nil {
			return "movie2"
		}
		return "movie"
	case NodeKindScreen:
		return "screen"
	case NodeKindOverlay:
		return "overlay"
	case NodeKindHsvFilter:
		return "HSVfilter"
	case NodeKindFrame:
		return "frame"
	case NodeKindCutin:
		return "cutin"
	case NodeKindRotateFg:
		return "rotateFG"
	case NodeKindRaw:
		if k.Raw != nil {
			return k.Raw.Tag
		}
		return ""
	default:
		return ""
	}
}

// ToLine 把节点写回一行脚本文本。
func (k *NodeKind) ToLine() string {
	join := func(tag string, parts []string) string {
		var b strings.Builder
		b.WriteString(tag)
		for _, part := range parts {
			b.WriteByte(' ')
			b.WriteString(part)
		}
		return b.String()
	}
	argStrings := func(args []Arg) []string {
		out := make([]string, len(args))
		for i, a := range args {
			out[i] = a.String()
		}
		return out
	}
	switch k.Tag {
	case NodeKindNoOp:
		switch k.NoOp.Kind.Tag {
		case NoOpComment:
			return ";" + k.NoOp.Kind.Text
		case NoOpBlank:
			return ""
		default:
			return k.NoOp.Kind.Text
		}
	case NodeKindMessage:
		m := k.Message
		var b strings.Builder
		fmt.Fprintf(&b, ".message %d", m.No)
		b.WriteByte(' ')
		if m.Voice != nil {
			b.WriteString(m.Voice.Name)
			if len(m.Voice.Coords) > 0 {
				coords := make([]string, len(m.Voice.Coords))
				for i, c := range m.Voice.Coords {
					coords[i] = strconv.FormatInt(int64(c), 10)
				}
				b.WriteByte('[')
				b.WriteString(strings.Join(coords, ","))
				b.WriteByte(']')
			}
		}
		b.WriteByte(' ')
		if m.Speaker != nil {
			b.WriteString(m.Speaker.Token())
		}
		b.WriteByte(' ')
		b.WriteString(m.BodyText())
		return b.String()
	case NodeKindSetGlobal:
		return join(".setGlobal", []string{k.SetGlobal.Var, "=", k.SetGlobal.Value.String()})
	case NodeKindSet:
		return join(".set", []string{k.Set.Var, "=", k.Set.Value.String()})
	case NodeKindIf:
		return join(".if", []string{k.If.Var, k.If.Op.String(), k.If.Value.String(), k.If.Target})
	case NodeKindLabel:
		return join(".label", []string{k.Label.Name})
	case NodeKindChain:
		return join(".chain", []string{k.Chain.Script})
	case NodeKindEnd:
		return ".end"
	case NodeKindStage:
		t := k.Stage
		if len(t.RawArgs) > 0 {
			return join(".stage", argStrings(t.RawArgs))
		}
		return join(".stage", []string{t.Layer.String(), t.File.String(), t.X.String(), t.Y.String()})
	case NodeKindChar:
		return charCmdLine(k.Char)
	case NodeKindSelect:
		parts := make([]string, len(k.Select.Choices))
		for i, choice := range k.Select.Choices {
			parts[i] = choice.Text + ":" + choice.Target
		}
		return join(".select", parts)
	case NodeKindTransition:
		return join(".transition", []string{k.Transition.Kind.String(), k.Transition.Mask.String(), k.Transition.Frames.String()})
	case NodeKindWait:
		return join(".wait", []string{k.Wait.Frames.String()})
	case NodeKindPlayBgm:
		parts := []string{k.PlayBgm.File.String()}
		parts = append(parts, argStrings(k.PlayBgm.Rest)...)
		return join("."+k.PlayBgm.CommandTag(), parts)
	case NodeKindPlaySe:
		parts := []string{k.PlaySe.File.String()}
		parts = append(parts, argStrings(k.PlaySe.Rest)...)
		return join("."+k.PlaySe.CommandTag(), parts)
	case NodeKindPanel:
		return join(".panel", argStrings(k.Panel.Args))
	case NodeKindPragma:
		return join(".pragma", []string{k.Pragma.Name})
	case NodeKindGoto:
		return join(".goto", []string{k.Goto.Target})
	case NodeKindEndScroll:
		parts := []string{k.EndScroll.Flag.String()}
		parts = append(parts, argStrings(k.EndScroll.Rest)...)
		return join(".endScroll", parts)
	case NodeKindVscroll:
		parts := []string{k.Vscroll.A.String()}
		if k.Vscroll.B != nil {
			parts = append(parts, k.Vscroll.B.String())
		}
		return join(".vscroll", parts)
	case NodeKindHscroll:
		parts := []string{k.Hscroll.A.String()}
		if k.Hscroll.B != nil {
			parts = append(parts, k.Hscroll.B.String())
		}
		return join(".hscroll", parts)
	case NodeKindScroll:
		parts := []string{k.Scroll.X.String()}
		for _, a := range []*Arg{k.Scroll.Y, k.Scroll.N, k.Scroll.Flag} {
			if a != nil {
				parts = append(parts, a.String())
			}
		}
		return join(".scroll", parts)
	case NodeKindScrollXf:
		s := k.ScrollXf
		return join(".scrollXF", []string{
			strconv.FormatInt(s.BgX0, 10), strconv.FormatInt(s.BgY0, 10),
			strconv.FormatInt(s.BgX1, 10), strconv.FormatInt(s.BgY1, 10),
			strconv.FormatInt(s.FgX0, 10), strconv.FormatInt(s.FgY0, 10),
			strconv.FormatInt(s.FgX1, 10), strconv.FormatInt(s.FgY1, 10),
			strconv.FormatInt(s.Duration, 10), strconv.FormatInt(s.Mode, 10),
		})
	case NodeKindPlayVoice:
		parts := []string{k.PlayVoice.Name.String()}
		parts = append(parts, argStrings(k.PlayVoice.Rest)...)
		return join(".playVoice", parts)
	case NodeKindShakeScreen:
		return join(".shakeScreen", []string{k.ShakeScreen.Mode.String(), k.ShakeScreen.A.String(), k.ShakeScreen.B.String()})
	case NodeKindEffect:
		return effectLine(".effect", k.Effect)
	case NodeKindEffect2:
		return effectLine(".effect2", k.Effect2)
	case NodeKindMovie:
		m := k.Movie
		if m.Audio != nil {
			parts := []string{m.File.String()}
			for _, a := range []*Arg{m.W, m.H} {
				if a != nil {
					parts = append(parts, a.String())
				}
			}
			parts = append(parts, m.Audio.File.String(), m.Audio.Rate.String(), m.Audio.Channels.String())
			for _, a := range []*Arg{m.Skip, m.X, m.Y} {
				if a != nil {
					parts = append(parts, a.String())
				}
			}
			return join(".movie2", parts)
		}
		parts := []string{m.ID.String(), m.File.String()}
		for _, a := range []*Arg{m.W, m.H, m.Skip, m.X, m.Y} {
			if a != nil {
				parts = append(parts, a.String())
			}
		}
		return join(".movie", parts)
	case NodeKindScreen, NodeKindOverlay:
		f := k.Screen
		if k.Tag == NodeKindOverlay {
			f = k.Overlay
		}
		star := func(v string) string {
			if v == "" {
				return "*"
			}
			return v
		}
		parts := []string{}
		if f.Fg != nil {
			parts = append(parts, star(*f.Fg))
		}
		parts = append(parts, star(f.Bg), star(f.St))
		return join("."+k.TagString(), parts)
	case NodeKindHsvFilter:
		parts := make([]string, len(k.HsvFilter.Values))
		for i, v := range k.HsvFilter.Values {
			parts[i] = strconv.FormatInt(v, 10)
		}
		return join(".HSVfilter", parts)
	case NodeKindFrame:
		file := k.Frame.File
		if file == "" {
			file = "*"
		}
		return join(".frame", []string{file})
	case NodeKindCutin:
		switch k.Cutin.Tag {
		case CutinLoad:
			return join(".cutin", []string{"load", k.Cutin.Name})
		case CutinPresent:
			return join(".cutin", []string{"present", k.Cutin.Name})
		case CutinRelease:
			return join(".cutin", []string{"release", k.Cutin.Name})
		default:
			return ".cutin releaseall"
		}
	case NodeKindRotateFg:
		parts := []string{k.RotateFg.Sub}
		parts = append(parts, argStrings(k.RotateFg.Args)...)
		return join(".rotateFG", parts)
	case NodeKindRaw:
		return k.Raw.Text
	default:
		return ""
	}
}

// effectLine 序列化 .effect/.effect2。
func effectLine(tag string, e *Effect) string {
	parts := []string{e.Name.String()}
	if e.Name2 != nil {
		parts = append(parts, e.Name2.String())
	}
	for _, a := range e.Ints {
		parts = append(parts, a.String())
	}
	return tag + " " + strings.Join(parts, " ")
}

// charCmdLine 序列化 .char 指令。
func charCmdLine(c *CharCmd) string {
	join := func(parts ...string) string { return ".char " + strings.Join(parts, " ") }
	switch c.Tag {
	case CharNamed:
		return c.Source
	case CharLoad:
		parts := []string{"load", strconv.FormatInt(c.ID, 10), c.File}
		if c.Position != nil {
			parts = append(parts, strconv.FormatInt(int64(c.Position[0]), 10), strconv.FormatInt(int64(c.Position[1]), 10))
		}
		return join(parts...)
	case CharPos:
		return join("pos", strconv.FormatInt(c.ID, 10), strconv.FormatInt(c.X, 10), strconv.FormatInt(c.Y, 10))
	case CharKeep:
		return join("keep", strconv.FormatInt(c.ID, 10))
	case CharOrder2:
		return join("order2", strconv.FormatInt(c.ID, 10), strconv.FormatInt(c.Z, 10))
	case CharAvailable:
		return join("available", strconv.FormatInt(c.ID, 10))
	case CharBlendRate:
		return join("blendrate", c.Target, strconv.Itoa(int(c.Rate)))
	case CharVisible:
		value := "off"
		if c.Visible {
			value = "on"
		}
		return join("visible", c.Target, value)
	case CharMoveOfs:
		parts := []string{"moveofs", strconv.FormatInt(c.ID, 10), strconv.FormatInt(int64(c.Dx), 10),
			strconv.FormatInt(int64(c.Dy), 10), "0", "0", strconv.FormatUint(uint64(c.Duration), 10), "on"}
		if c.TargetAlpha != nil {
			parts = append(parts, strconv.Itoa(int(*c.TargetAlpha)))
		}
		return join(parts...)
	case CharMovie:
		return join("movie", c.Target, c.File)
	case CharSeq:
		play := "f"
		if c.Play {
			play = "t"
		}
		return join("seq", strconv.FormatInt(c.ID, 10), play, strconv.FormatInt(c.Count, 10),
			strconv.FormatInt(c.FPS, 10), strconv.FormatInt(c.Reserved, 10))
	default:
		parts := []string{c.Subcmd}
		for _, a := range c.Args {
			parts = append(parts, a.String())
		}
		return join(parts...)
	}
}

// parseScriptLine 分发一行脚本。
func parseScriptLine(line string) NodeKind {
	if strings.Trim(line, " \t\r") == "" {
		return nodeNoOp(NoOp{Kind: NoOpKind{Tag: NoOpBlank}})
	}
	if rest, ok := strings.CutPrefix(line, ";"); ok {
		return nodeNoOp(NoOp{Kind: NoOpKind{Tag: NoOpComment, Text: rest}})
	}
	if args, ok := strings.CutPrefix(line, "@stage "); ok {
		if stage := parseCommand("stage", args); stage != nil {
			return *stage
		}
	}
	if named := parseNamedLayer(line); named != nil {
		return NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharNamed, Named: named, Source: line}}
	}
	if rest, ok := strings.CutPrefix(line, "."); ok {
		// 部分作品（如 ef - the latter tale）的指令行用 Tab 分隔参数，与空格同义。
		if strings.ContainsRune(rest, '\t') {
			rest = strings.ReplaceAll(rest, "\t", " ")
		}
		tag := rest
		argsStr := ""
		if i := strings.IndexByte(rest, ' '); i >= 0 {
			tag, argsStr = rest[:i], rest[i+1:]
		}
		if kind := parseCommand(tag, argsStr); kind != nil {
			return *kind
		}
		// 两个已核实的错词未登记，查表失败。保留其它未知命令供严格模式和覆盖报告诊断。
		if tag == ".message" || tag == "pwanel" {
			return nodeNoOp(NoOp{Kind: NoOpKind{Tag: NoOpUnregistered, Text: line}})
		}
		// 不带参数的 .playSE：原程序的参数解析见到 0 个参数直接返回失败，
		// 加载循环不检查返回值，这一行等于不存在。
		if strings.HasPrefix(tag, "playSE") && strings.TrimSpace(argsStr) == "" {
			return nodeNoOp(NoOp{Kind: NoOpKind{Tag: NoOpUnregistered, Text: line}})
		}
		return NodeKind{Tag: NodeKindRaw, Raw: &Raw{Tag: tag, Text: line}}
	}
	trimmed := strings.TrimLeftFunc(line, isRustSpace)
	if !strings.HasPrefix(line, ":.") && len(trimmed) > 0 && trimmed[0] < 0x80 {
		fields := strings.FieldsFunc(line, isRustSpace)
		tag := ""
		if len(fields) > 0 {
			tag = fields[0]
		}
		return NodeKind{Tag: NodeKindRaw, Raw: &Raw{Tag: tag, Text: line}}
	}
	// 不以 `.` 开头的正文、`:.wait` 之类：原程序查不到首词，整行丢弃。
	return nodeNoOp(NoOp{Kind: NoOpKind{Tag: NoOpUnregistered, Text: line}})
}

// parseNamedLayer 解析 @define/@load/@moveofs/@finish 等命名图层指令。
func parseNamedLayer(line string) *NamedLayerCommand {
	tag := line
	argsText := ""
	if i := strings.IndexFunc(line, isRustSpace); i >= 0 {
		_, size := utf8.DecodeRuneInString(line[i:])
		tag = line[:i]
		argsText = line[i+size:]
	}
	args := splitASCIIWhitespace(argsText)
	parseI32 := func(s string) (int32, bool) {
		v, ok := scanIntPrefix(s)
		if !ok || v < -1<<31 || v > 1<<31-1 {
			return 0, false
		}
		return int32(v), true
	}
	position := func(x, y string) *[2]int32 {
		px, ok := parseI32(x)
		if !ok {
			return nil
		}
		py, ok := parseI32(y)
		if !ok {
			return nil
		}
		return &[2]int32{px, py}
	}
	switch {
	case tag == "@define" && len(args) == 4:
		z, ok := scanIntPrefix(args[1])
		pos := position(args[2], args[3])
		if !ok || pos == nil {
			return nil
		}
		return &NamedLayerCommand{Tag: NamedDefine, Name: args[0], Z: z, Position: pos}
	case tag == "@define" && len(args) == 3:
		z, ok := scanIntPrefix(args[1])
		y, okY := parseI32(args[2])
		if !ok || !okY {
			return nil
		}
		return &NamedLayerCommand{Tag: NamedDefine, Name: args[0], Z: z, Position: &[2]int32{0, y}, KeepX: true}
	case tag == "@load" && len(args) == 4:
		pos := position(args[2], args[3])
		if pos == nil {
			return nil
		}
		return &NamedLayerCommand{Tag: NamedLoad, Name: args[0], File: args[1], Position: pos}
	case (tag == "@load" || tag == ".load") && len(args) == 2:
		return &NamedLayerCommand{Tag: NamedLoad, Name: args[0], File: args[1]}
	case tag == "@moveofs" && len(args) >= 6:
		dx, _ := parseI32(args[1])
		dy, _ := parseI32(args[2])
		duration, _ := scanIntPrefix(args[5])
		if duration < 0 {
			duration = 0
		}
		var targetAlpha *uint8
		if last := args[len(args)-1]; true {
			if v, ok := scanIntPrefix(last); ok {
				clamped := uint8(0)
				switch {
				case v < 0:
				case v > 255:
					clamped = 255
				default:
					clamped = uint8(v)
				}
				targetAlpha = &clamped
			}
		}
		return &NamedLayerCommand{Tag: NamedMoveOfs, Name: args[0], Dx: dx, Dy: dy,
			Duration: uint32(duration), TargetAlpha: targetAlpha}
	case tag == "@finish" && len(args) == 1:
		return &NamedLayerCommand{Tag: NamedFinish, Name: args[0]}
	case tag == "@finish_all" && len(args) == 0:
		return &NamedLayerCommand{Tag: NamedFinishAll}
	case tag == "@update" && len(args) == 0:
		return &NamedLayerCommand{Tag: NamedUpdate}
	}
	return nil
}

// splitASCIIWhitespace 复刻 Rust split_ascii_whitespace。
func splitASCIIWhitespace(s string) []string {
	isSpace := func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '\x0c':
			return true
		}
		return false
	}
	fields := make([]string, 0, 8)
	start := -1
	for i, r := range s {
		if isSpace(r) {
			if start >= 0 {
				fields = append(fields, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		fields = append(fields, s[start:])
	}
	return fields
}

// parseCommand 解析 `.命令 参数`；未知或参数不合法返回 nil。
func parseCommand(tag, argsStr string) *NodeKind {
	if tag == "message" {
		if message := parseMessage(argsStr); message != nil {
			return &NodeKind{Tag: NodeKindMessage, Message: message}
		}
		return nil
	}
	var args []Arg
	if argsStr != "" {
		trimmed := strings.TrimRight(argsStr, " \t")
		for _, part := range strings.Split(trimmed, " ") {
			args = append(args, ParseArg(part))
		}
	}
	word := func(a Arg) string {
		if a.Tag == ArgWord {
			return a.Word
		}
		return a.String()
	}
	switch tag {
	case "setGlobal", "set":
		var value AssignValue
		if len(args) == 3 && args[1].Tag == ArgWord && args[1].Word == "=" {
			value = AssignValue{Tag: AssignSimple, Simple: args[2]}
		} else if len(args) == 5 && args[1].Tag == ArgWord && args[1].Word == "=" {
			op, ok := ParseBinOp(args[3].String())
			if !ok {
				return nil
			}
			value = AssignValue{Tag: AssignBinary, Lhs: args[2], Op: op, Rhs: args[4]}
		} else {
			return nil
		}
		assign := &Assign{Var: word(args[0]), Value: value}
		if tag == "setGlobal" {
			return &NodeKind{Tag: NodeKindSetGlobal, SetGlobal: assign}
		}
		return &NodeKind{Tag: NodeKindSet, Set: assign}
	case "if":
		if len(args) != 4 {
			return nil
		}
		op, ok := ParseCmpOp(args[1].String())
		if !ok {
			return nil
		}
		return &NodeKind{Tag: NodeKindIf, If: &If{Var: word(args[0]), Op: op, Value: args[2], Target: word(args[3])}}
	case "label":
		if len(args) == 1 {
			return &NodeKind{Tag: NodeKindLabel, Label: &Label{Name: word(args[0])}}
		}
	case "chain":
		if len(args) == 1 {
			return &NodeKind{Tag: NodeKindChain, Chain: &Chain{Script: word(args[0])}}
		}
	case "end":
		if len(args) == 0 {
			return &NodeKind{Tag: NodeKindEnd}
		}
	case "stage", "@stage":
		tokens := make([]string, len(args))
		for i, a := range args {
			tokens[i] = a.String()
		}
		if native, err := ParseNativeStage(tokens); err == nil {
			file, x, y := starArg(), intArg(0), intArg(0)
			if native.Background != nil {
				bg := native.Background
				file, x, y = wordArg(bg.Resource), intArg(int64(bg.X)), intArg(int64(bg.Y))
			}
			return &NodeKind{Tag: NodeKindStage, Stage: &Stage{
				Layer: args[0], File: file, X: x, Y: y, RawArgs: args, Native: native}}
		}
		if len(args) == 4 {
			return &NodeKind{Tag: NodeKindStage, Stage: &Stage{
				Layer: args[0], File: args[1], X: args[2], Y: args[3], RawArgs: args}}
		}
	case "char":
		if len(args) == 0 {
			return nil
		}
		subcmd := word(args[0])
		switch {
		case subcmd == "load" && len(args) == 3:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharLoad, ID: args[1].ScriptInt(0), File: word(args[2])}}
		case subcmd == "load" && len(args) == 5:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharLoad, ID: args[1].ScriptInt(0), File: word(args[2]),
				Position: &[2]int32{int32(args[3].ScriptInt(0)), int32(args[4].ScriptInt(0))}}}
		case subcmd == "load" && len(args) == 4:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharLoad, ID: args[1].ScriptInt(0), File: word(args[2])}}
		// 原程序按位置取前三个参数、数字取前导整数，多余的词丢弃。
		case subcmd == "pos" && len(args) >= 4:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharPos, ID: args[1].ScriptInt(0),
				X: args[2].ScriptInt(0), Y: args[3].ScriptInt(0)}}
		case subcmd == "keep" && len(args) == 2:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharKeep, ID: args[1].ScriptInt(0)}}
		case subcmd == "order2" && len(args) == 3:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharOrder2, ID: args[1].ScriptInt(0), Z: args[2].ScriptInt(0)}}
		case subcmd == "available" && len(args) == 2:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharAvailable, ID: args[1].ScriptInt(0)}}
		case subcmd == "blendrate" && len(args) == 3:
			rate := args[2].ScriptInt(255)
			if rate < 0 {
				rate = 0
			} else if rate > 255 {
				rate = 255
			}
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharBlendRate, Target: word(args[1]), Rate: uint8(rate)}}
		case subcmd == "visible" && len(args) == 3:
			v := strings.ToLower(word(args[2]))
			visible := v == "on" || v == "true" || v == "t" || v == "1"
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharVisible, Target: word(args[1]), Visible: visible}}
		case subcmd == "moveofs" && len(args) >= 7:
			duration := args[6].ScriptInt(0)
			if duration < 0 {
				duration = 0
			}
			var targetAlpha *uint8
			if len(args) > 8 {
				if v, ok := scanIntPrefix(args[8].String()); ok {
					clamped := uint8(0)
					switch {
					case v < 0:
					case v > 255:
						clamped = 255
					default:
						clamped = uint8(v)
					}
					targetAlpha = &clamped
				}
			}
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharMoveOfs, ID: args[1].ScriptInt(0),
				Dx: int32(args[2].ScriptInt(0)), Dy: int32(args[3].ScriptInt(0)),
				Duration: uint32(duration), TargetAlpha: targetAlpha}}
		case subcmd == "seq" && len(args) >= 3:
			playWord := word(args[2])
			play := len(playWord) > 0 && (playWord[0] == 't' || playWord[0] == 'T')
			count := int64(1)
			if len(args) > 3 {
				count = args[3].ScriptInt(1)
			}
			if count < 1 {
				count = 1
			}
			fps := int64(1)
			if len(args) > 4 {
				fps = args[4].ScriptInt(1)
			}
			if fps < 1 {
				fps = 1
			}
			reserved := int64(0)
			if len(args) > 5 {
				reserved = args[5].ScriptInt(0)
			}
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharSeq, ID: args[1].ScriptInt(0), Play: play,
				Count: count, FPS: fps, Reserved: reserved}}
		case subcmd == "movie" && len(args) == 3:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharMovie, Target: word(args[1]), File: word(args[2])}}
		default:
			return &NodeKind{Tag: NodeKindChar, Char: &CharCmd{Tag: CharOther, Subcmd: subcmd, Args: args[1:]}}
		}
	case "select":
		if len(args) == 0 {
			return nil
		}
		choices := make([]SelectChoice, 0, len(args))
		for _, a := range args {
			raw := a.String()
			i := strings.LastIndex(raw, ":")
			if i < 0 {
				return nil
			}
			text, target := raw[:i], raw[i+1:]
			if text == "" || target == "" {
				return nil
			}
			choices = append(choices, SelectChoice{Text: text, Target: target})
		}
		return &NodeKind{Tag: NodeKindSelect, Select: &Select{Choices: choices}}
	case "transition":
		if len(args) == 3 {
			return &NodeKind{Tag: NodeKindTransition, Transition: &Transition{Kind: args[0], Mask: args[1], Frames: args[2]}}
		}
	case "wait":
		// 原程序只取第一个参数的前导整数，后面的词丢弃。
		switch {
		case len(args) == 1:
			return &NodeKind{Tag: NodeKindWait, Wait: &Wait{Frames: args[0]}}
		case len(args) > 1:
			return &NodeKind{Tag: NodeKindWait, Wait: &Wait{Frames: intArg(args[0].ScriptInt(0))}}
		}
	case "playBGM", "playBGM2":
		if len(args) != 0 {
			return &NodeKind{Tag: NodeKindPlayBgm, PlayBgm: &PlayBgm{Secondary: tag == "playBGM2", File: args[0], Rest: args[1:]}}
		}
	default:
		if strings.HasPrefix(tag, "playSE") {
			suffix := tag[6:]
			channel := 0
			if suffix != "" {
				v, err := strconv.ParseUint(suffix, 10, 64)
				if err != nil || v == 0 {
					return nil
				}
				channel = int(v - 1)
			}
			if channel >= MaxSEChannels {
				return nil
			}
			if se := parsePlaySe(channel, args); se != nil {
				return &NodeKind{Tag: NodeKindPlaySe, PlaySe: se}
			}
			return nil
		}
		switch tag {
		case "panel":
			return &NodeKind{Tag: NodeKindPanel, Panel: &Panel{Args: args}}
		case "pragma":
			if len(args) == 1 {
				return &NodeKind{Tag: NodeKindPragma, Pragma: &Pragma{Name: word(args[0])}}
			}
		case "goto":
			if len(args) == 1 {
				return &NodeKind{Tag: NodeKindGoto, Goto: &Goto{Target: word(args[0])}}
			}
		case "endScroll":
			if len(args) != 0 {
				return &NodeKind{Tag: NodeKindEndScroll, EndScroll: &EndScroll{Flag: args[0], Rest: args[1:]}}
			}
		case "vscroll", "hscroll":
			if len(args) >= 1 && len(args) <= 2 {
				scroll := &Scroll2{A: args[0]}
				if len(args) == 2 {
					b := args[1]
					scroll.B = &b
				}
				if tag == "vscroll" {
					return &NodeKind{Tag: NodeKindVscroll, Vscroll: scroll}
				}
				return &NodeKind{Tag: NodeKindHscroll, Hscroll: scroll}
			}
		case "scroll":
			allowed := (len(args) >= 1 && len(args) <= 3)
			if len(args) == 4 {
				if flag, ok := args[3].AsFlag(); ok && !flag {
					allowed = true
				}
			}
			if allowed {
				scroll := &Scroll3{X: args[0]}
				if len(args) > 1 {
					scroll.Y = &args[1]
				}
				if len(args) > 2 {
					scroll.N = &args[2]
				}
				if len(args) > 3 {
					scroll.Flag = &args[3]
				}
				return &NodeKind{Tag: NodeKindScroll, Scroll: scroll}
			}
		case "scrollXF":
			if len(args) == 10 {
				return &NodeKind{Tag: NodeKindScrollXf, ScrollXf: &ScrollXf{
					BgX0: args[0].ScriptInt(0), BgY0: args[1].ScriptInt(0),
					BgX1: args[2].ScriptInt(0), BgY1: args[3].ScriptInt(0),
					FgX0: args[4].ScriptInt(0), FgY0: args[5].ScriptInt(0),
					FgX1: args[6].ScriptInt(0), FgY1: args[7].ScriptInt(0),
					Duration: args[8].ScriptInt(0), Mode: args[9].ScriptInt(0),
				}}
			}
		case "playVoice":
			if len(args) != 0 {
				return &NodeKind{Tag: NodeKindPlayVoice, PlayVoice: &PlayVoice{Name: args[0], Rest: args[1:]}}
			}
		case "shakeScreen":
			if len(args) == 3 {
				return &NodeKind{Tag: NodeKindShakeScreen, ShakeScreen: &ShakeScreen{Mode: args[0], A: args[1], B: args[2]}}
			}
		case "effect", "effect2":
			if len(args) >= 1 && len(args) <= 5 {
				effect := &Effect{Name: args[0]}
				if len(args) > 1 {
					name2 := args[1]
					effect.Name2 = &name2
				}
				if len(args) > 2 {
					effect.Ints = args[2:]
				}
				if tag == "effect2" {
					return &NodeKind{Tag: NodeKindEffect2, Effect2: effect}
				}
				return &NodeKind{Tag: NodeKindEffect, Effect: effect}
			}
		case "movie":
			if len(args) >= 4 && len(args) <= 7 {
				m := &Movie{ID: args[0], File: args[1]}
				if len(args) > 2 {
					m.W = &args[2]
				}
				if len(args) > 3 {
					m.H = &args[3]
				}
				if len(args) > 4 {
					m.Skip = &args[4]
				}
				if len(args) > 5 {
					m.X = &args[5]
				}
				if len(args) > 6 {
					m.Y = &args[6]
				}
				return &NodeKind{Tag: NodeKindMovie, Movie: m}
			}
		case "movie2":
			// 参数顺序：视频、宽、高、音轨、采样率、声道、可跳过、x、y。
			// 原程序少于 6 个参数时整条忽略；这里同样只接受 6..=9 个。
			if len(args) >= 6 && len(args) <= 9 {
				m := &Movie{ID: starArg(), File: args[0], W: &args[1], H: &args[2],
					Audio: &MovieAudio{File: args[3], Rate: args[4], Channels: args[5]}}
				if len(args) > 6 {
					m.Skip = &args[6]
				}
				if len(args) > 7 {
					m.X = &args[7]
				}
				if len(args) > 8 {
					m.Y = &args[8]
				}
				return &NodeKind{Tag: NodeKindMovie, Movie: m}
			}
		case "screen", "overlay":
			name := func(a Arg) string {
				if a.Tag == ArgStar {
					return ""
				}
				return a.String()
			}
			var filter *ScreenFilter
			switch len(args) {
			case 2:
				filter = &ScreenFilter{Bg: name(args[0]), St: name(args[1])}
			case 3:
				fg := name(args[0])
				filter = &ScreenFilter{Fg: &fg, Bg: name(args[1]), St: name(args[2])}
			default:
				return nil
			}
			if tag == "screen" {
				return &NodeKind{Tag: NodeKindScreen, Screen: filter}
			}
			return &NodeKind{Tag: NodeKindOverlay, Overlay: filter}
		case "HSVfilter":
			if len(args) == 6 {
				var values [6]int64
				for i := range values {
					values[i] = args[i].ScriptInt(0)
				}
				return &NodeKind{Tag: NodeKindHsvFilter, HsvFilter: &HsvFilter{Values: values}}
			}
		case "frame":
			// 原程序只取第一个参数。
			if len(args) != 0 {
				file := ""
				if args[0].Tag != ArgStar {
					file = args[0].String()
				}
				return &NodeKind{Tag: NodeKindFrame, Frame: &Frame{File: file}}
			}
		case "cutin":
			if len(args) == 0 {
				return nil
			}
			sub := word(args[0])
			name := ""
			hasName := len(args) > 1
			if hasName {
				name = word(args[1])
			}
			switch sub {
			case "load":
				if hasName {
					return &NodeKind{Tag: NodeKindCutin, Cutin: &Cutin{Tag: CutinLoad, Name: name}}
				}
			case "present":
				if hasName {
					return &NodeKind{Tag: NodeKindCutin, Cutin: &Cutin{Tag: CutinPresent, Name: name}}
				}
			case "release":
				if hasName {
					return &NodeKind{Tag: NodeKindCutin, Cutin: &Cutin{Tag: CutinRelease, Name: name}}
				}
			case "releaseall":
				return &NodeKind{Tag: NodeKindCutin, Cutin: &Cutin{Tag: CutinReleaseAll}}
			}
		case "rotateFG":
			if len(args) == 0 {
				return nil
			}
			return &NodeKind{Tag: NodeKindRotateFg, RotateFg: &Rotate{Sub: word(args[0]), Args: args[1:]}}
		}
	}
	return nil
}

// parseMessage 解析 .message 的参数：编号、语音、说话人、正文。
func parseMessage(argsStr string) *Message {
	digits := 0
	for digits < len(argsStr) && argsStr[digits] >= '0' && argsStr[digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return nil
	}
	no, err := strconv.ParseUint(argsStr[:digits], 10, 32)
	if err != nil {
		return nil
	}
	if digits >= len(argsStr) || argsStr[digits] != ' ' {
		return nil
	}
	rest := argsStr[digits+1:]
	fields := strings.SplitN(rest, " ", 3)
	voiceTok := fields[0]
	speakerTok := ""
	if len(fields) > 1 {
		speakerTok = fields[1]
	}
	bodyStr := ""
	if len(fields) > 2 {
		bodyStr = fields[2]
	}
	var voice *VoiceRef
	if voiceTok != "" {
		v := parseVoice(voiceTok)
		voice = &v
	}
	message := &Message{No: uint32(no), Voice: voice, Speaker: parseSpeaker(speakerTok), Body: splitBody(bodyStr)}
	return message
}

// parseSpeaker 解析说话人 token 的 @/# 前缀。
func parseSpeaker(tok string) *Speaker {
	if tok == "" {
		return nil
	}
	r, size := utf8.DecodeRuneInString(tok)
	switch r {
	case '@':
		sep := SpeakerSepAt
		return &Speaker{Sep: &sep, Text: tok[size:]}
	case '#':
		sep := SpeakerSepHash
		return &Speaker{Sep: &sep, Text: tok[size:]}
	default:
		return &Speaker{Text: tok}
	}
}

// parseVoice 解析 `名字[c1,c2,...]`；坐标不合法时整体退回普通名字。
func parseVoice(tok string) VoiceRef {
	if i := strings.IndexByte(tok, '['); i >= 0 {
		if c, ok := strings.CutSuffix(tok[i+1:], "]"); ok {
			parts := strings.Split(c, ",")
			coords := make([]int32, 0, len(parts))
			valid := true
			for _, part := range parts {
				v, err := strconv.ParseInt(part, 10, 32)
				if err != nil {
					valid = false
					break
				}
				coords = append(coords, int32(v))
			}
			if valid {
				return VoiceRef{Name: tok[:i], Coords: coords}
			}
		}
	}
	return VoiceRef{Name: tok, Coords: []int32{}}
}

// splitBody 把正文切成文本段与控制符段（`\` 加一个字符）。
func splitBody(s string) []BodyToken {
	out := make([]BodyToken, 0, 8)
	var text strings.Builder
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\\' && i+size < len(s) {
			_, nextSize := utf8.DecodeRuneInString(s[i+size:])
			if text.Len() > 0 {
				out = append(out, BodyToken{Tag: BodyText, Text: text.String()})
				text.Reset()
			}
			out = append(out, BodyToken{Tag: BodyCtrl, Text: s[i : i+size+nextSize]})
			i += size + nextSize
			continue
		}
		text.WriteString(s[i : i+size])
		i += size
	}
	if text.Len() > 0 {
		out = append(out, BodyToken{Tag: BodyText, Text: text.String()})
	}
	return out
}

// parsePlaySe 构造 playSE 节点；没有文件参数时返回 nil。
func parsePlaySe(channel int, args []Arg) *PlaySe {
	if len(args) == 0 {
		return nil
	}
	return &PlaySe{Se2: channel == 1, Channel: channel, File: args[0], Rest: args[1:]}
}

// nodeNoOp 构造 NoOp 节点。
func nodeNoOp(n NoOp) NodeKind {
	return NodeKind{Tag: NodeKindNoOp, NoOp: &n}
}
