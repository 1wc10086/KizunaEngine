// SPDX-License-Identifier: MPL-2.0

package format

// 原版 Siglus 本地槽位（savedata/%04d.sav）的 Current 世代载荷互操作。
//
// 本文件逐字段镜像 siglus_rs 的写入/读取顺序（vm.rs
// build_original_local_stream / parse_original_local_stream 及各
// write_cpp_* / read_cpp_* 序列化器，original_save.rs 的
// OriginalStreamReader/Writer 与 OriginalSaveHeader::to_bytes）。
// 覆盖范围：
//   - Current（4652 字节头）全量读写；
//   - Legacy（3116 字节信封头、POD 344、无字体名字符串、对象尾随 GAN
//     工作记录 19 字节、msgback check 字节需尾部探测）仅读取，写入恒为
//     Current；
//   - Early / Indexed / ShortElements（3120 拆分头世代）只读不写：探测与
//     记录变体见 vm/{early,indexed,short}_save.rs 的移植段。
//
// 其他已知与 Rust/C++ 的差异（均在 session 映射层 documented）：
//   - 对象级 FRAME_ACTION 在 Rust 写进每个对象记录内，Go 的
//     stage.Snapshot 没有对应字段，孪生写入空动作、读回丢弃；
//   - 头部 Flags[256]：Rust 的 from_slot 路径实际留零（slot.values 从未
//     填充），我们按 C++ 语义写本地 F 表前 256 项。

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf16"
)

// ErrUnsupportedLayout identifies an unrecognized save envelope header.
var ErrUnsupportedLayout = errors.New("siglus: unsupported original local save layout")

// OriginalLocalLayout 是本地流的世代（Rust NativeLocalLayout 的可观测子集）。
type OriginalLocalLayout int

const (
	LayoutUnknown OriginalLocalLayout = iota
	LayoutCurrent
	LayoutLegacy
	LayoutEarly
	LayoutIndexed
	LayoutShort
)

func (l OriginalLocalLayout) String() string {
	switch l {
	case LayoutCurrent:
		return "Current"
	case LayoutLegacy:
		return "Legacy"
	case LayoutEarly:
		return "Early"
	case LayoutIndexed:
		return "Indexed"
	case LayoutShort:
		return "ShortElements"
	default:
		return "Unknown"
	}
}

// HeaderSize 返回读头时命中的布局字节数（4652/3116/3120）。
func (h OriginalSlotHeader) HeaderSize() int { return h.headerSize }

// MainSize 返回头中 data_size（信封或拆分主块的packed长度）。
func (h OriginalSlotHeader) MainSize() int { return h.mainSize }

// FM 形态码（与 Rust runtime/forms/codes.rs 及 vm 包常量一致）。
const (
	fmInt     = 10
	fmStr     = 20
	fmIntList = 11
	fmStrList = 21
)

// --- 槽位头与信封 ------------------------------------------------------------

// EncodeOriginalSlotHeader 按 Rust OriginalSaveHeader::to_bytes 写 Current
// 4652 字节头。data_size 取头内已填的 mainSize（WriteOriginalSlotFile 会
// 先算好 packed 长度再调用本函数）。
func EncodeOriginalSlotHeader(h OriginalSlotHeader) []byte {
	const fixed = 256
	out := make([]byte, 0, originalSaveHeader)
	put := func(v int32) { out = binary.LittleEndian.AppendUint32(out, uint32(v)) }
	putFixed := func(s string) {
		units := utf16.Encode([]rune(s))
		n := min(len(units), fixed-1)
		for i := 0; i < n; i++ {
			out = binary.LittleEndian.AppendUint16(out, units[i])
		}
		for i := n; i < fixed; i++ {
			out = binary.LittleEndian.AppendUint16(out, 0)
		}
	}
	put(1)
	put(0)
	put(h.Year)
	put(h.Month)
	put(h.Day)
	put(h.Weekday)
	put(h.Hour)
	put(h.Minute)
	put(h.Second)
	put(h.MS)
	putFixed(h.AppendDir)
	putFixed(h.AppendName)
	putFixed(h.Title)
	putFixed(h.Message)
	putFixed(h.FullMessage)
	putFixed(h.Comment)
	putFixed(h.Comment2)
	for _, f := range h.Flags {
		put(f)
	}
	put(int32(h.mainSize))
	return out
}

// WriteOriginalSlotFile 组装 Current 槽位文件：4652 头 + packed(信封)。
// 信封 = saveID(7×u16，取头日期) + appendDir/appendName/title/message/
// fullMessage 五个流字符串 + len(Local) + len(Extra) + 选择存盘计数 0。
// packed 与 Rust pack_buffer 逐字节一致（不是 makeSaveFile 的 12 字节
// 版本头形态）：readPackedSave 正是按此形态解。
func WriteOriginalSlotFile(header OriginalSlotHeader, localStream, extraStream []byte) []byte {
	var env origStreamWriter
	for _, v := range [7]int32{header.Year, header.Month, header.Day, header.Hour, header.Minute, header.Second, header.MS} {
		env.u16(u16Clamp(v))
	}
	env.str(header.AppendDir)
	env.str(header.AppendName)
	env.str(header.Title)
	env.str(header.Message)
	env.str(header.FullMessage)
	env.lenBytes(localStream)
	env.lenBytes(extraStream)
	env.i32(0)
	packed := packOriginalBuffer(env)
	header.mainSize = len(packed)
	out := EncodeOriginalSlotHeader(header)
	out = append(out, packed...)
	return out
}

func u16Clamp(v int32) uint16 {
	if v < 0 {
		return 0
	}
	if v > 0xffff {
		return 0xffff
	}
	return uint16(v)
}

// packOriginalBuffer 镜像 Rust pack_buffer。
func packOriginalBuffer(src []byte) []byte {
	out := make([]byte, 0, 8+len(src)+(len(src)+7)/8)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(src)))
	for len(src) != 0 {
		n := min(8, len(src))
		var flag byte
		for i := 0; i < n; i++ {
			flag |= 1 << uint(i)
		}
		out = append(out, flag)
		out = append(out, src[:n]...)
		src = src[n:]
	}
	binary.LittleEndian.PutUint32(out, uint32(len(out)))
	XORCycleInPlace(out, originalSaveCode[:])
	return out
}

// --- 基础记录类型 ------------------------------------------------------------

// RawIntEvent 镜像 write_cpp_int_event_raw 的 11×i32 布局。
type RawIntEvent struct {
	DefValue   int32
	Value      int32
	CurTime    int32
	EndTime    int32
	DelayTime  int32
	StartValue int32
	CurValue   int32
	EndValue   int32
	LoopType   int32
	SpeedType  int32
	RealFlag   int32
}

// OriginalSaveEvent 镜像 write_cpp_save_event：先写 loop_type；非 -1 时
// 跟一份完整 Raw（HasRaw），为 -1 时只跟 Value。
type OriginalSaveEvent struct {
	LoopType int32
	Value    int32
	Raw      RawIntEvent
	HasRaw   bool
}

// ZeroSaveEvent 返回 loop=-1 的标量保存事件。
func ZeroSaveEvent(value int32) OriginalSaveEvent {
	return OriginalSaveEvent{LoopType: -1, Value: value}
}

// DefaultRawEvent 返回 Rust IntEvent::new(def) 形态的静止事件。
func DefaultRawEvent(def int32) RawIntEvent {
	return RawIntEvent{DefValue: def, Value: def, StartValue: def, CurValue: def, EndValue: def, LoopType: -1, SpeedType: -1}
}

// OriginalCounter 镜像 write_cpp_counter_param。
type OriginalCounter struct {
	Running   bool
	Real      bool
	Frame     bool
	Loop      bool
	Start     int32
	End       int32
	FrameTime int32
	CurTime   int32
}

// OriginalValueProp 镜像 write_cpp_value_prop（递归）。
type OriginalValueProp struct {
	ID       int32
	Form     int32
	IntValue int32
	StrValue string
	Element  []int32
	Items    []OriginalValueProp
	ExpCnt   int32
	IntList  []int32
	StrList  []string
}

// OriginalFrameAction 镜像 write_cpp_frame_action。
type OriginalFrameAction struct {
	EndTime int32
	ScnName string
	CmdName string
	Args    []OriginalValueProp
	Counter OriginalCounter
}

// OriginalProp 镜像 write_cpp_prop（用户属性格，递归）。
type OriginalProp struct {
	PropID    int32
	Form      int32
	IntValue  int32
	StrValue  string
	Element   []int32
	ListItems []OriginalProp
	ExpCnt    int32
	IntList   []int32
	StrList   []string
}

// OriginalCallProp 镜像 write_cpp_call_prop：ScnNo + 声明 PropID + prop 本体。
type OriginalCallProp struct {
	ScnNo  int32
	PropID int32
	Prop   OriginalProp
}

// OriginalCallFrame 镜像 write_cpp_call_frame（扁平调用栈帧）。
// ReturnSceneNo 只在 Indexed/Short 世代填（返回位置是 12 字节 blob 里的场景号）；
// ReturnSceneName 是解析器回调 SceneNameByNo 的结果，未提供时为空串。
type OriginalCallFrame struct {
	IntArgs         []int32
	StrArgs         []string
	UserProps       []OriginalCallProp
	CallType        int32
	RetForm         int32
	ReturnSceneName string
	ReturnSceneNo   int32
	ReturnLineNo    int32
	ReturnPC        int32
}

// OriginalProcRecord 镜像 write_cpp_proc_record。
type OriginalProcRecord struct {
	ProcType  int32
	Element   []int32
	ArgListID int32
	ArgList   []OriginalProp
	OptBool1  bool
	OptBool2  bool
	OptBool3  bool
	Option    int32
}

// OriginalToggleFeature 是 syscom 菜单的 (exist, enable) 对。
type OriginalToggleFeature struct {
	Exist  bool
	Enable bool
}

// OriginalExtraSwitch 是本地额外开关 (exist, enable, onoff)。
type OriginalExtraSwitch struct {
	Exist  bool
	Enable bool
	Onoff  bool
}

// OriginalExtraMode 是本地额外模式 (exist, enable, pad2, value)。
type OriginalExtraMode struct {
	Exist  bool
	Enable bool
	Value  int32
}

// OriginalSyscomMenu 镜像 write_cpp_syscom_menu（76 字节）。
// Features 顺序：ReadSkip, UnreadSkip, AutoSkip, AutoMode, HideMwnd,
// MsgBack, Save, Load, ReturnToSel, Config, Manual, Version,
// ReturnToMenu, EndGame, Cancel。
type OriginalSyscomMenu struct {
	Features      [15]OriginalToggleFeature
	ExtraSwitches [4]OriginalExtraSwitch
	ExtraModes    [4]OriginalExtraMode
}

// OriginalLocalPOD 镜像 build_cpp_local_data_pod（Current 356 / Legacy 344）。
type OriginalLocalPOD struct {
	CurKoeNo                int32
	CurChrNo                int32
	CurReadFlagScnNo        int32
	CurReadFlagFlagNo       int32
	CursorNo                int32
	SyscomMenuDisable       bool
	HideMwndDisable         bool
	MsgBackDisable          bool
	ShortcutDisable         bool
	SkipDisable             bool
	CtrlDisable             bool
	NotStopSkipByClick      bool
	NotSkipMsgByClick       bool
	SkipUnreadMessage       bool
	AutoModeFlag            bool
	AutoModeMojiWait        int32
	AutoModeMinWait         int32
	AutoModeMojiCnt         int32
	MouseCursorHideOnoff    int32
	MouseCursorHideTime     int32
	MsgBackSaveCntr         int32
	MsgSpeed                int32
	MsgNowait               bool
	AsyncMsgMode            bool
	AsyncMsgModeOnce        bool
	MultiMsgMode            bool
	SkipTrigger             bool
	KoeDontStopOnFlag       bool
	KoeDontStopOffFlag      bool
	MwndBtnDisableAll       bool
	MwndBtnTouchDisable     bool
	MwndAnimeOnFlag         bool
	MwndAnimeOffFlag        bool
	MwndDispOffFlag         bool
	MsgBackOff              bool
	MsgBackDispOff          bool
	FontBold                int32
	FontShadow              int32
	CursorDispOff           bool
	CursorMoveByKeyDisable  bool
	KeyDisable              [256]bool
	QuakeStopFlag           bool
	EmoteMouthStopFlag      bool
	CgTableOff              bool
	BgmfadeFlag             bool
	DontSetSavePoint        bool
	IgnoreRFlag             bool
	WaitDisplayVsyncOffFlag bool
	TimeStopFlag            bool
	CounterTimeStopFlag     bool
	FrameActionTimeStopFlag bool
	StageTimeStopFlag       bool
}

// OriginalFog 镜像本地流中的 fog 段。
type OriginalFog struct {
	Name   string
	XEvent RawIntEvent
	Near   int32
	Far    int32
}

// OriginalScenePropList 镜像 write_cpp_current_scene_prop_lists 的一条。
// Indexed/Short 世代没有场景名字符串，SceneNo 是列表下标（SceneName 为解析器回调结果，可空）。
type OriginalScenePropList struct {
	SceneName string
	SceneNo   int32
	Props     []OriginalProp
}

// OriginalMask 镜像 mask 列表项。
type OriginalMask struct {
	XEvent RawIntEvent
	YEvent RawIntEvent
	Name   string
}

// OriginalPcmEventLine 镜像 pcm 事件行。
type OriginalPcmEventLine struct {
	FileName    string
	MinTime     int32
	MaxTime     int32
	Probability int32
}

// OriginalPcmEvent 镜像 write_cpp_pcm_event（type 为 Loop=1/Random=2 时才有后续）。
type OriginalPcmEvent struct {
	Type           int32
	PcmBufNo       int32
	VolumeType     int32
	CharaNo        int32
	BgmFadeTarget  bool
	BgmFade2Target bool
	BgmFadeSource  bool
	RealFlag       bool
	TimeType       bool
	Lines          []OriginalPcmEventLine
}

// OriginalEditBox 镜像 write_cpp_editbox。
type OriginalEditBox struct {
	Created  bool
	RectX    int32
	RectY    int32
	RectW    int32
	RectH    int32
	MojiSize int32
}

// OriginalMsgBackEntry 镜像一条 backlog 记录（tid 原样保留以便往返）。
type OriginalMsgBackEntry struct {
	PctFlag         bool
	MsgStr          string
	OriginalName    string
	DispName        string
	PctPosX         int32
	PctPosY         int32
	KoeNoList       []int32
	ChrNoList       []int32
	KoePlayNo       int32
	DebugMsg        string
	ScnNo           int32
	LineNo          int32
	SaveID          [7]uint16
	SaveIDCheckFlag bool
}

// OriginalMsgBack 镜像 write_cpp_msg_back + 快照尾。
type OriginalMsgBack struct {
	Entries   []OriginalMsgBackEntry
	StartPos  int32
	LastPos   int32
	InsertPos int32
	NewMsg    bool
}

// OriginalGlyph 镜像 write_cpp_mwnd_glyph（8×i32 + 2 bool）。
type OriginalGlyph struct {
	MojiType      int32
	Code          int32
	Size          int32
	MojiColorNo   int32
	ShadowColorNo int32
	FuchiColorNo  int32
	X             int32
	Y             int32
	Appeared      bool
	Ruby          bool
}

// OriginalMwndMessage 镜像 write_cpp_mwnd_message。
type OriginalMwndMessage struct {
	CntX, CntY        int32
	PosX, PosY        int32
	RepX, RepY        int32
	MojiSize          int32
	SpaceX, SpaceY    int32
	MojiColor         int32
	ShadowColor       int32
	FuchiColor        int32
	RubySize          int32
	RubySpace         int32
	NameMojiSize      int32
	NameNewline       int32
	NameBracket       int32
	TalkL, TalkT      int32
	TalkR, TalkB      int32
	CharaMojiColor    int32
	CharaShadowColor  int32
	CharaFuchiColor   int32
	IndentPos         int32
	IndentMoji        uint16
	IndentCount       int32
	CurMsgType        int32
	RubyStartX        int32
	RubyStartY        int32
	DispMojiCnt       int32
	HideMojiCnt       int32
	MsgText           string
	RubyPending       string
	BtnNo             int32
	GroupNo           int32
	ActionNo          int32
	SeNo              int32
	CurMsgTypeDecided bool
	LineHead          bool
	RubyStartReady    bool
	ButtonFlag        bool
	Glyphs            []OriginalGlyph
}

// OriginalMwndWaku 镜像 write_cpp_mwnd_waku。
type OriginalMwndWaku struct {
	TemplateNo        int32
	WakuFile          string
	FilterFile        string
	Margin            [4]int32
	ColorBGRA         [4]byte
	FilterConfigColor bool
	FilterConfigTr    bool
	KeyTemplateNo     int32
	KeyMode           int32
	KeyX              int32
	KeyY              int32
	Faces             []OriginalObject
	Objects           []OriginalObject
}

// OriginalMwndName 镜像 write_cpp_mwnd_name。
type OriginalMwndName struct {
	TemplateNo  int32
	PosX, PosY  int32
	Size        int32
	SpaceX      int32
	SpaceY      int32
	Cnt         int32
	Align       int32
	Color       int32
	ShadowColor int32
	FuchiColor  int32
	Text        string
	Rect        [4]int32
	Glyphs      []OriginalGlyph
}

// OriginalMwndSelectionChoice 镜像选择项。
type OriginalMwndSelectionChoice struct {
	Kind   int32
	PosX   int32
	PosY   int32
	Text   string
	SizeX  int32
	SizeY  int32
	Glyphs []OriginalGlyph
}

// OriginalMwndSelection 镜像 write_cpp_mwnd_selection。
type OriginalMwndSelection struct {
	Template      int32
	Fields        [10]int32
	DispItemCount int32
	CancelEnable  bool
	Choices       []OriginalMwndSelectionChoice
}

// OriginalMwnd 镜像 write_cpp_mwnd。
type OriginalMwnd struct {
	Order, Layer, World                    int32
	NovelMode                              int32
	MwndExtendType                         int32
	WindowX, WindowY                       int32
	WindowW, WindowH                       int32
	MsgX, MsgY                             int32
	MarginL, MarginT                       int32
	MarginR, MarginB                       int32
	CntX, CntY                             int32
	NameDispMode                           int32
	NameBracket                            int32
	NameExtendType                         int32
	NameWindowAlign                        int32
	NameWindowPosX, NameWindowPosY         int32
	NameWindowSizeX, NameWindowSizeY       int32
	NameWindowRect                         [4]int32
	NameMessagePosX, NameMessagePosY       int32
	NameMessagePosRepX, NameMessagePosRepY int32
	NameMessageMargin                      [4]int32
	OverflowCheckSize                      int32
	FaceHideName                           int32
	OpenAnimeType                          int32
	OpenAnimeTime                          int32
	CloseAnimeType                         int32
	CloseAnimeTime                         int32

	Time                int32
	MsgBlockStarted     bool
	AutoProcReady       bool
	WindowAppear        bool
	NameAppear          bool
	ClearReady          bool
	AutoModeEndMojiCnt  int32
	TargetMsgNo         int32
	SlideMsg            bool
	SlideTime           int32
	KoeNo               int32
	KoePlayFlag         bool
	OpenAnimeType2      int32
	OpenAnimeTime2      int32
	OpenAnimeStartTime  int32
	CloseAnimeType2     int32
	CloseAnimeTime2     int32
	CloseAnimeStartTime int32

	Messages  []OriginalMwndMessage
	Waku      OriginalMwndWaku
	Name      OriginalMwndName
	NameWaku  OriginalMwndWaku
	Selection OriginalMwndSelection
}

// OriginalObjectButton 镜像对象内联按钮块（Button==nil 表示不存在标志 0）。
type OriginalObjectButton struct {
	SysType    int32
	SysTypeOpt int32
	ActionNo   int32
	SeNo       int32
	ButtonNo   int32
	Element    []int32
	PushKeep   int32
	State      int32
	Mode       int32
	CutNo      int32
	// GroupNo 只在 Short 世代的无条件 button 块里出现（wire 上是 ButtonNo 后一个 i32）。
	GroupNo int32
	// Enabled 按各世代语义从 wire 推导（Early/Indexed 看 group 元素非空，
	// Short 看 action_no>=0，Current/Legacy 的 button_exist 非零即启用）。
	Enabled          bool
	UnknownA         int32
	UnknownB         int32
	DecidedActionZNo int32
	UnknownC         int32
	AlphaTest        int32
}

// OriginalGanWork 是 Legacy 世代对象尾随的 GAN 工作记录（3×i32 + 7 bool）。
type OriginalGanWork struct {
	NowTime      int32
	AnmSetNo     int32
	NextAnmSetNo int32
	AnmStart     bool
	AnmPause     bool
	AnmLoop      bool
	AnmReal      bool
	NextAnmFlag  bool
	NextAnmLoop  bool
	NextAnmReal  bool
}

// OriginalObject 镜像 write_cpp_object 的完整记录。
type OriginalObject struct {
	Type         int32
	WipeCopy     int32
	WipeErase    int32
	ClickDisable int32

	RectLeft, RectTop, RectRight, RectBottom int32
	RectColor                                int32

	StrMojiSize, StrSpaceX, StrSpaceY, StrCnt int32
	StrColor, StrShadowColor, StrFuchiColor   int32
	StrShadowMode                             int32

	NumberValue int32
	KetaMax     int32
	DispZero    int32
	DispSign    int32
	TumeruSign  int32
	SpaceMod    int32
	Space       int32

	Weather     [21]int32
	WeatherReal bool

	ThumbSaveNo int32

	MovieLoop     bool
	MovieAutoFree bool
	MovieReal     bool
	MoviePause    bool

	EmoteWidth          int32
	EmoteHeight         int32
	EmoteOptions        [8]int32
	EmoteKoeCharaNo     int32
	EmoteKoeMouthVolume int32
	EmoteRepX           int32
	EmoteRepY           int32

	Button *OriginalObjectButton

	Disp                               int32
	PatNo                              RawIntEvent
	Order, Layer, World, ChildSortType int32

	X, Y, Z                            OriginalSaveEvent
	CenterX, CenterY, CenterZ          OriginalSaveEvent
	CenterRepX, CenterRepY, CenterRepZ OriginalSaveEvent
	ScaleX, ScaleY, ScaleZ             OriginalSaveEvent
	RotateX, RotateY, RotateZ          OriginalSaveEvent

	ClipUse                                  int32
	ClipLeft, ClipTop, ClipRight, ClipBottom OriginalSaveEvent

	SrcClipUse                                           int32
	SrcClipLeft, SrcClipTop, SrcClipRight, SrcClipBottom OriginalSaveEvent
	Tr, Mono, Reverse, Bright, Dark                      OriginalSaveEvent
	ColorR, ColorG, ColorB                               OriginalSaveEvent
	ColorRate                                            OriginalSaveEvent
	ColorAddR, ColorAddG, ColorAddB                      OriginalSaveEvent

	MaskNo      int32
	TonecurveNo int32
	LightNo     int32
	FogUse      int32
	Culling     int32
	AlphaTest   int32
	AlphaBlend  int32
	Blend       int32
	Reserved    int32

	XRep, YRep, ZRep, TrRep []RawIntEvent
	F                       []int32

	FileName       string
	StringValue    string
	DecidedScnName string
	DecidedCmdName string
	EmoteTimelines [8]string
	FrameAction    OriginalFrameAction
	FrameActionCh  []OriginalFrameAction
	GanFile        string
	GanWork        *OriginalGanWork
	Children       []OriginalObject
}

// OriginalGroup 镜像 write_cpp_group。
type OriginalGroup struct {
	Order           int32
	Layer           int32
	CancelPriority  int32
	CancelSeNo      int32
	DecidedButtonNo int32
	Result          int32
	ResultButtonNo  int32
	Started         bool
	PauseFlag       bool
	WaitFlag        bool
	CancelFlag      bool
	TargetObject    []int32
}

// OriginalWorld 镜像 write_cpp_world。
type OriginalWorld struct {
	Mode                int32
	EyeX, EyeY, EyeZ    RawIntEvent
	PintX, PintY, PintZ RawIntEvent
	UpX, UpY, UpZ       RawIntEvent
	ViewAngle           int32
	Mono                int32
	Order               int32
	Layer               int32
	WipeCopy            int32
	WipeErase           int32
}

// OriginalEffect 镜像 write_cpp_effect。
type OriginalEffect struct {
	X, Y, Z    RawIntEvent
	Mono       RawIntEvent
	Reverse    RawIntEvent
	Bright     RawIntEvent
	Dark       RawIntEvent
	ColorR     RawIntEvent
	ColorG     RawIntEvent
	ColorB     RawIntEvent
	ColorRate  RawIntEvent
	ColorAddR  RawIntEvent
	ColorAddG  RawIntEvent
	ColorAddB  RawIntEvent
	BeginOrder int32
	EndOrder   int32
	BeginLayer int32
	EndLayer   int32
	WipeCopy   int32
	WipeErase  int32
}

// OriginalQuake 镜像 write_cpp_quake（Ending 在线上是 i32 1/0）。
type OriginalQuake struct {
	Type         int32
	Vec          int32
	Power        int32
	CurTime      int32
	TotalTime    int32
	Ending       bool
	EndCurTime   int32
	EndTotalTime int32
	Cnt          int32
	EndCnt       int32
	CenterX      int32
	CenterY      int32
	BeginOrder   int32
	EndOrder     int32
}

// OriginalBtnSelectChoice 镜像 btn_select choice。
type OriginalBtnSelectChoice struct {
	ItemTemplateNo int32
	BaseFile       string
	FilterFile     string
	Text           string
	ItemType       int32
	Color          int32
	RelativeX      int32
	RelativeY      int32
	Glyphs         []OriginalGlyph
}

// OriginalBtnSelect 镜像 write_cpp_btn_select。
type OriginalBtnSelect struct {
	TemplateNo      int32
	Param           [28]int32
	AppearFlag      bool
	ProcessingFlag0 bool
	ProcessingFlag1 bool
	ProcessingFlag2 bool
	CancelEnable    bool
	CaptureFlag     bool
	SelStartCallScn string
	SelStartCallZNo int32
	Choices         []OriginalBtnSelectChoice
}

// OriginalStageState 镜像 write_cpp_stage（单个 stage：组/对象/窗口/按钮选择/世界/效果/震屏）。
type OriginalStageState struct {
	Groups    []OriginalGroup
	Objects   []OriginalObject
	Mwnds     []OriginalMwnd
	BtnSelect OriginalBtnSelect
	Worlds    []OriginalWorld
	Effects   []OriginalEffect
	Quakes    []OriginalQuake
}

// OriginalScreen 镜像 write_cpp_screen。
type OriginalScreen struct {
	Effects      []OriginalEffect
	ShakeNo      int32
	ShakeCurTime int32
	ShakeCurX    int32
	ShakeCurY    int32
	Quakes       []OriginalQuake
}

// OriginalPcmch 镜像 write_cpp_pcmch。
type OriginalPcmch struct {
	PcmName        string
	BgmName        string
	KoeNo          int32
	SeNo           int32
	VolumeType     int32
	CharaNo        int32
	Volume         int32
	DelayTime      int32
	Loop           bool
	BgmFadeTarget  bool
	BgmFade2Target bool
	BgmFadeSource  bool
	Ready          bool
}

// OriginalSound 镜像 write_cpp_sound。
type OriginalSound struct {
	BgmName      string
	BgmVolume    int32
	BgmDelayTime int32
	BgmLoop      bool
	BgmPause     bool
	KoeVolume    int32
	PcmVolume    int32
	Pcmch        []OriginalPcmch
	SeVolume     int32
	MovFileName  string
}

// OriginalLocalState 是本地流的完整格式层状态（字段顺序即线上顺序）。
type OriginalLocalState struct {
	Layout OriginalLocalLayout

	SceneName string
	// SceneNo 只在 Indexed/Short 世代填（场景号代替场景名字符串）；SceneName 是
	// SceneNameByNo 回调的解析结果，未提供回调时为空串、SceneNo 仍准确。
	SceneNo int32
	LineNo  int32
	PC      int32

	ProcFirst OriginalProcRecord
	ProcRest  []OriginalProcRecord

	CurMwnd    []int32
	CurSelMwnd []int32
	LastMwnd   []int32

	SaveTitle       string
	SaveFullMessage string
	MwndBtnDisabled []bool
	FontName        string
	POD             OriginalLocalPOD

	IntStack      []int32
	StrStack      []string
	ElementPoints []int32

	LocalRealTime int32
	LocalGameTime int32
	LocalWipeTime int32

	SyscomMenu OriginalSyscomMenu
	Fog        OriginalFog

	FlagA, FlagB, FlagC, FlagD, FlagE, FlagF, FlagX []int32
	StrS                                            []string
	FlagH                                           []int32
	FlagI                                           []int32
	FlagJ                                           []int32
	NamaeLocal                                      []string

	IncProps   []OriginalProp
	SceneProps []OriginalScenePropList

	Counters      []OriginalCounter
	FrameAction   OriginalFrameAction
	FrameActionCh []OriginalFrameAction
	G00BufNames   []string
	Masks         []OriginalMask

	Stages [2]OriginalStageState
	Screen OriginalScreen
	Sound  OriginalSound

	PcmEvents []OriginalPcmEvent
	Editboxes []OriginalEditBox

	CallStack []OriginalCallFrame
	MsgBack   OriginalMsgBack

	SelSaveStock []byte
	InnerStreams [][]byte
	SelSaveIDs   [][7]uint16
}

// OriginalLocalOptions 控制解析的外部参数。
type OriginalLocalOptions struct {
	// BtnCount 是 MWND 窗口按钮 bool 的个数（线上无计数，只能由调用方
	// 按 Gameexe WAKU.BTN.CNT（缺省 8）给出，与 Rust mwnd_waku_btn_count 同源）。
	BtnCount int
	// HeaderSize 是槽位头字节数（4652/3116/3120），0 表示仅按流探测。
	HeaderSize int
	// ObjectSlotSaved 仅 Legacy/Short 世代使用：返回该对象槽位是否落流
	// （Rust native_object_slot_saved：OBJECT.n.USE/SAVE 过滤）。nil = 全落流。
	ObjectSlotSaved func(slot int) bool
	// SceneNameByNo 把 Indexed/Short 世代存的场景号解析成场景名（调 CallFrame
	// 返回场景与 SceneProps 用）。nil 时只填 SceneNo、名字留空——解析不依赖名字表。
	SceneNameByNo func(sceneNo int32) (string, bool)
}

func (o OriginalLocalOptions) btnCount() int {
	if o.BtnCount <= 0 {
		return 8
	}
	return min(o.BtnCount, 256)
}

// --- 流读写原语 --------------------------------------------------------------

type origReader struct {
	data []byte
	pos  int
	err  error
	// elemCap 是 element 数组容量（31=现代世代，15=Short 世代）；0 表默认 31。
	elemCap int
	// procTrailer 是 proc 记录尾字节数（7=3 bool+i32，6=Short 的 2 bool+i32）；0 表默认 7。
	procTrailer int
	// layout 供嵌套记录分发（对象/mwnd/sound/msgback 变体）；构建期字符串解析路径保持 31/7。
	layout OriginalLocalLayout
}

func (r *origReader) elementCap() int {
	if r.elemCap <= 0 {
		return 31
	}
	return r.elemCap
}

func (r *origReader) trailerBytes() int {
	if r.procTrailer <= 0 {
		return 7
	}
	return r.procTrailer
}

func (r *origReader) remaining() int { return len(r.data) - r.pos }

func (r *origReader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > r.remaining() {
		r.err = errOriginalSave
		return nil
	}
	start := r.pos
	r.pos += n
	return r.data[start:r.pos]
}

func (r *origReader) skip(n int) { r.take(n) }

func (r *origReader) i32() int32 {
	if b := r.take(4); b != nil {
		return int32(binary.LittleEndian.Uint32(b))
	}
	return 0
}

func (r *origReader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *origReader) u16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *origReader) boolean() bool {
	if b := r.take(1); b != nil {
		return b[0] != 0
	}
	return false
}

func (r *origReader) str() string {
	n := int(r.i32())
	if r.err != nil {
		return ""
	}
	if n < 0 || n > r.remaining()/2 {
		r.err = errOriginalSave
		return ""
	}
	data := r.take(n * 2)
	units := make([]uint16, 0, n)
	for i := 0; i < len(data); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(data[i:]))
	}
	return string(utf16.Decode(units))
}

func (r *origReader) element() []int32 {
	capN := r.elementCap()
	codes := make([]int32, capN)
	for i := range codes {
		codes[i] = r.i32()
	}
	cnt := int(r.i32())
	if cnt < 0 {
		cnt = 0
	}
	if cnt > capN {
		cnt = capN
	}
	return append([]int32(nil), codes[:cnt]...)
}

// skipElement 跳过一个 element 的 wire 字节（探测用，不分配）。
func (r *origReader) skipElement() {
	r.skip((r.elementCap() + 1) * 4)
}

func (r *origReader) lenBytes() []byte {
	n := int(r.i32())
	if r.err != nil {
		return nil
	}
	if n < 0 {
		r.err = errOriginalSave
		return nil
	}
	b := r.take(n)
	if b == nil {
		return nil
	}
	return append([]byte(nil), b...)
}

func (r *origReader) tid() [7]uint16 {
	var out [7]uint16
	for i := range out {
		out[i] = r.u16()
	}
	return out
}

func (r *origReader) count(minBytes int) int {
	pos := r.pos
	n := int(r.i32())
	if r.err != nil {
		return 0
	}
	if n < 0 || n > r.remaining()/max(minBytes, 1) || n > 1<<20 {
		r.err = fmt.Errorf("%w: invalid count %d at byte %d", errOriginalSave, n, pos)
		return 0
	}
	return n
}

func (r *origReader) fixedBegin(minBytes int) (int32, int) {
	jump := r.i32()
	return jump, r.count(minBytes)
}

func (r *origReader) finishFixed(jump int32) {
	if r.err != nil {
		return
	}
	if jump < 0 || int(jump) > len(r.data) || r.pos > int(jump) {
		r.err = errOriginalSave
		return
	}
	r.pos = int(jump)
}

func (r *origReader) fixedInts() []int32 {
	jump, n := r.fixedBegin(4)
	out := make([]int32, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, r.i32())
	}
	r.finishFixed(jump)
	return out
}

func (r *origReader) fixedStrs() []string {
	jump, n := r.fixedBegin(4)
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, r.str())
	}
	r.finishFixed(jump)
	return out
}

type origStreamWriter []byte

func (w *origStreamWriter) i32(v int32)  { *w = binary.LittleEndian.AppendUint32(*w, uint32(v)) }
func (w *origStreamWriter) u32(v uint32) { *w = binary.LittleEndian.AppendUint32(*w, v) }
func (w *origStreamWriter) u16(v uint16) { *w = binary.LittleEndian.AppendUint16(*w, v) }
func (w *origStreamWriter) boolean(v bool) {
	if v {
		*w = append(*w, 1)
	} else {
		*w = append(*w, 0)
	}
}
func (w *origStreamWriter) raw(b []byte) { *w = append(*w, b...) }
func (w *origStreamWriter) padding(n int) {
	for i := 0; i < n; i++ {
		*w = append(*w, 0)
	}
}
func (w *origStreamWriter) str(s string) {
	units := utf16.Encode([]rune(s))
	w.i32(int32(len(units)))
	for _, u := range units {
		w.u16(u)
	}
}
func (w *origStreamWriter) element(codes []int32) {
	for i := 0; i < 31; i++ {
		var v int32
		if i < len(codes) {
			v = codes[i]
		}
		w.i32(v)
	}
	w.i32(int32(min(len(codes), 31)))
}
func (w *origStreamWriter) lenBytes(b []byte) {
	w.i32(int32(len(b)))
	w.raw(b)
}
func (w *origStreamWriter) tid(t [7]uint16) {
	for _, v := range t {
		w.u16(v)
	}
}
func (w *origStreamWriter) patchJump(start int) {
	binary.LittleEndian.PutUint32((*w)[start:], uint32(len(*w)))
}
func (w *origStreamWriter) fixedInts(vals []int32) {
	start := len(*w)
	w.i32(0)
	w.i32(int32(len(vals)))
	for _, v := range vals {
		w.i32(v)
	}
	w.patchJump(start)
}
func (w *origStreamWriter) fixedStrs(vals []string) {
	start := len(*w)
	w.i32(0)
	w.i32(int32(len(vals)))
	for _, s := range vals {
		w.str(s)
	}
	w.patchJump(start)
}
func (w *origStreamWriter) fixedItems(n int, writeOne func(*origStreamWriter, int)) {
	start := len(*w)
	w.i32(0)
	w.i32(int32(n))
	for i := 0; i < n; i++ {
		writeOne(w, i)
	}
	w.patchJump(start)
}
func (w *origStreamWriter) extendInts(vals []int32) {
	w.i32(int32(len(vals)))
	for _, v := range vals {
		w.i32(v)
	}
}
func (w *origStreamWriter) extendStrs(vals []string) {
	w.i32(int32(len(vals)))
	for _, s := range vals {
		w.str(s)
	}
}
func (w *origStreamWriter) extendItems(n int, writeOne func(*origStreamWriter, int)) {
	w.i32(int32(n))
	for i := 0; i < n; i++ {
		writeOne(w, i)
	}
}

// --- 布局探测 ----------------------------------------------------------------

// checkLocalLayoutAt 镜像 Rust check_local_layout：font? + POD + 三栈 +
// 跳过时钟/菜单 + fog + 七个固定名单的 jump 边界。
func checkLocalLayoutAt(data []byte, pos int, legacy bool, podSize int) bool {
	return checkLocalLayoutGen(data, pos, legacy, podSize, LayoutCurrent)
}

// checkLocalLayoutGen 是 layout 感知版：Short 世代没有 fog 段、只有 6 个固定
// 名单（A-F），其余世代 7 个（A-F+X）。
func checkLocalLayoutGen(data []byte, pos int, legacy bool, podSize int, layout OriginalLocalLayout) bool {
	r := &origReader{data: data, pos: pos, layout: layout}
	if !legacy {
		r.str()
	}
	r.skip(podSize)
	for _, isStr := range []bool{false, true, false} {
		cnt := int(r.i32())
		if r.err != nil || cnt < 0 || cnt > r.remaining()/4 {
			return false
		}
		if isStr {
			for i := 0; i < cnt; i++ {
				r.str()
				if r.err != nil {
					return false
				}
			}
		} else {
			r.skip(cnt * 4)
		}
		if r.err != nil {
			return false
		}
	}
	r.skip(12 + 76)
	fixedCnt := 7
	if layout == LayoutShort {
		fixedCnt = 6
	} else {
		r.str()
		r.skip(44 + 8)
	}
	if r.err != nil {
		return false
	}
	for i := 0; i < fixedCnt; i++ {
		jump := r.i32()
		cnt := int(r.i32())
		if r.err != nil || cnt < 0 || cnt > r.remaining()/4 {
			return false
		}
		r.skip(cnt * 4)
		if r.err != nil || jump < 0 || int(jump) != r.pos {
			return false
		}
	}
	return r.err == nil
}

// origPrefixPositions 解析 scene/line/pc/proc/三元素/title 前缀，返回
// title 之后（全消息串之前）与全消息+按钮之后的位置。
func origPrefixPositions(data []byte, btnCount int) (afterTitle int, afterBtns int, ok bool) {
	r := &origReader{data: data}
	r.str()
	r.i32()
	r.i32()
	readProcRecord(r, 0)
	cnt := r.count(8)
	for i := 0; i < cnt; i++ {
		readProcRecord(r, 0)
	}
	r.element()
	r.element()
	r.element()
	r.str() // save title
	if r.err != nil {
		return 0, 0, false
	}
	afterTitle = r.pos
	// Early 世代在此处没有全消息串。探测失败的话按普通路径继续读。
	probe := &origReader{data: data, pos: afterTitle + btnCount}
	if probe.pos <= len(data) && checkLocalLayoutAt(data, probe.pos, true, 332) {
		return afterTitle, -1, true // -1 调用方按 Early 处理
	}
	r.str() // full message
	r.skip(btnCount)
	if r.err != nil {
		return afterTitle, 0, false
	}
	return afterTitle, r.pos, true
}

// layoutElemCap / layoutProcTrailer / indexedSettingsBytes 是 Rust
// NativeLocalLayout 的三个容量表（element 容量、proc 尾长、indexed 设置段长）。
func layoutElemCap(l OriginalLocalLayout) int {
	if l == LayoutShort {
		return 15
	}
	return 31
}

func layoutProcTrailer(l OriginalLocalLayout) int {
	if l == LayoutShort {
		return 6
	}
	return 7
}

func indexedSettingsBytes(l OriginalLocalLayout) int {
	switch l {
	case LayoutShort:
		return 283
	case LayoutIndexed:
		return 303
	}
	return 0
}

func (l OriginalLocalLayout) isIndexedLayout() bool {
	return l == LayoutIndexed || l == LayoutShort
}

func (l OriginalLocalLayout) usesEarlyRecords() bool {
	return l == LayoutEarly || l.isIndexedLayout()
}

func newLayoutReader(data []byte, layout OriginalLocalLayout) *origReader {
	return &origReader{
		data: data, layout: layout,
		elemCap: layoutElemCap(layout), procTrailer: layoutProcTrailer(layout),
	}
}

// probeIndexedLocalLayout 镜像 Rust detect_indexed_local_layout：先 Short 后
// Indexed，任一完整探通即命中（探测只跳字节不分配，见 probeIndexedAt）。
func probeIndexedLocalLayout(data []byte, btnCount int) (OriginalLocalLayout, bool) {
	for _, layout := range []OriginalLocalLayout{LayoutShort, LayoutIndexed} {
		if probeIndexedAt(data, layout, btnCount) {
			return layout, true
		}
	}
	return LayoutUnknown, false
}

func probeIndexedAt(data []byte, layout OriginalLocalLayout, btnCount int) bool {
	r := newLayoutReader(data, layout)
	for i := 0; i < 3; i++ {
		if r.i32() < 0 || r.err != nil {
			return false
		}
	}
	skipProbeProc := func() bool {
		r.skip(4)
		r.skipElement()
		r.skip(4)
		n := r.count((layoutElemCap(layout)+1)*4 + 24)
		for i := 0; i < n && r.err == nil; i++ {
			skipProbeProp(r, 0)
		}
		r.skip(r.trailerBytes())
		return r.err == nil
	}
	if !skipProbeProc() {
		return false
	}
	elemSize := (layoutElemCap(layout) + 1) * 4
	cnt := r.i32()
	if r.err != nil || cnt < 0 || int64(cnt) > int64(r.remaining())/int64(elemSize+18) {
		return false
	}
	for i := int32(0); i < cnt; i++ {
		if !skipProbeProc() {
			return false
		}
	}
	for i := 0; i < 3; i++ {
		r.skipElement()
	}
	r.skip(16)
	r.str()
	r.skip(indexedSettingsBytes(layout) + btnCount)
	if r.err != nil {
		return false
	}
	return checkLocalLayoutGen(data, r.pos, true, 0, layout)
}

func skipProbeProp(r *origReader, depth int) {
	if depth >= 64 {
		r.err = errOriginalSave
		return
	}
	r.i32()
	form := r.i32()
	r.i32()
	r.str()
	r.skipElement()
	n := r.count((r.elementCap()+1)*4 + 24)
	for i := 0; i < n && r.err == nil; i++ {
		skipProbeProp(r, depth+1)
	}
	r.i32()
	if form == fmIntList {
		c := r.count(4)
		r.skip(c * 4)
	} else if form == fmStrList {
		c := r.count(4)
		for i := 0; i < c && r.err == nil; i++ {
			r.str()
		}
	}
}

// DetectLocalLayout classifies the decoded local stream using its stack and
// flag boundaries. The split envelope also occurs around named scenes, so its
// header size cannot distinguish Current or Legacy from Indexed.
func DetectLocalLayout(headerSize int, localStream []byte, btnCount int) (OriginalLocalLayout, error) {
	btn := btnCount
	if btn <= 0 {
		btn = 8
	}
	if layout, ok := probeIndexedLocalLayout(localStream, btn); ok {
		return layout, nil
	}
	if headerSize != 0 && headerSize != originalSaveHeader && headerSize != originalLegacySaveHeader && headerSize != originalSplitSaveHeader {
		return LayoutUnknown, fmt.Errorf("%w: header size %d", ErrUnsupportedLayout, headerSize)
	}
	_, afterBtns, ok := origPrefixPositions(localStream, btn)
	if !ok {
		return LayoutUnknown, errOriginalSave
	}
	if afterBtns < 0 {
		return LayoutEarly, nil
	}
	if checkLocalLayoutAt(localStream, afterBtns, false, 356) {
		return LayoutCurrent, nil
	}
	if checkLocalLayoutAt(localStream, afterBtns, true, 344) {
		return LayoutLegacy, nil
	}
	return LayoutUnknown, fmt.Errorf("%w: corrupt local stream at byte %d", errOriginalSave, afterBtns)
}

// --- 记录读写 ----------------------------------------------------------------

func readRawIntEvent(r *origReader) RawIntEvent {
	return RawIntEvent{
		DefValue: r.i32(), Value: r.i32(), CurTime: r.i32(), EndTime: r.i32(),
		DelayTime: r.i32(), StartValue: r.i32(), CurValue: r.i32(), EndValue: r.i32(),
		LoopType: r.i32(), SpeedType: r.i32(), RealFlag: r.i32(),
	}
}

func writeRawIntEvent(w *origStreamWriter, e RawIntEvent) {
	w.i32(e.DefValue)
	w.i32(e.Value)
	w.i32(e.CurTime)
	w.i32(e.EndTime)
	w.i32(e.DelayTime)
	w.i32(e.StartValue)
	w.i32(e.CurValue)
	w.i32(e.EndValue)
	w.i32(e.LoopType)
	w.i32(e.SpeedType)
	w.i32(e.RealFlag)
}

func readSaveEvent(r *origReader) OriginalSaveEvent {
	loop := r.i32()
	if loop != -1 {
		raw := readRawIntEvent(r)
		raw.LoopType = loop
		return OriginalSaveEvent{LoopType: loop, Raw: raw, HasRaw: true}
	}
	return OriginalSaveEvent{LoopType: -1, Value: r.i32()}
}

func writeSaveEvent(w *origStreamWriter, e OriginalSaveEvent) {
	w.i32(e.LoopType)
	if e.LoopType != -1 {
		writeRawIntEvent(w, e.Raw)
	} else {
		w.i32(e.Value)
	}
}

func readCounter(r *origReader) OriginalCounter {
	return OriginalCounter{
		Running: r.boolean(), Real: r.boolean(), Frame: r.boolean(), Loop: r.boolean(),
		Start: r.i32(), End: r.i32(), FrameTime: r.i32(), CurTime: r.i32(),
	}
}

func writeCounter(w *origStreamWriter, c OriginalCounter) {
	w.boolean(c.Running)
	w.boolean(c.Real)
	w.boolean(c.Frame)
	w.boolean(c.Loop)
	w.i32(c.Start)
	w.i32(c.End)
	w.i32(c.FrameTime)
	w.i32(c.CurTime)
}

func readValueProp(r *origReader, depth int) OriginalValueProp {
	if depth > 64 {
		r.err = errOriginalSave
		return OriginalValueProp{}
	}
	out := OriginalValueProp{ID: r.i32(), Form: r.i32(), IntValue: r.i32()}
	out.StrValue = r.str()
	out.Element = r.element()
	n := r.count(8)
	out.Items = make([]OriginalValueProp, 0, n)
	for i := 0; i < n; i++ {
		out.Items = append(out.Items, readValueProp(r, depth+1))
	}
	out.ExpCnt = r.i32()
	if out.Form == fmIntList {
		out.IntList = readExtendInts(r)
	} else if out.Form == fmStrList {
		out.StrList = readExtendStrs(r)
	}
	return out
}

func readExtendInts(r *origReader) []int32 {
	n := r.count(4)
	out := make([]int32, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, r.i32())
	}
	return out
}

func readExtendStrs(r *origReader) []string {
	n := r.count(4)
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, r.str())
	}
	return out
}

func writeValueProp(w *origStreamWriter, p OriginalValueProp) {
	w.i32(p.ID)
	w.i32(p.Form)
	w.i32(p.IntValue)
	w.str(p.StrValue)
	w.element(p.Element)
	w.extendItems(len(p.Items), func(w *origStreamWriter, i int) { writeValueProp(w, p.Items[i]) })
	w.i32(p.ExpCnt)
	if p.Form == fmIntList {
		w.extendInts(p.IntList)
	} else if p.Form == fmStrList {
		w.extendStrs(p.StrList)
	}
}

func readProp(r *origReader, depth int) OriginalProp {
	if depth > 64 {
		r.err = errOriginalSave
		return OriginalProp{}
	}
	out := OriginalProp{PropID: r.i32(), Form: r.i32(), IntValue: r.i32()}
	out.StrValue = r.str()
	out.Element = r.element()
	n := r.count(8)
	out.ListItems = make([]OriginalProp, 0, n)
	for i := 0; i < n; i++ {
		out.ListItems = append(out.ListItems, readProp(r, depth+1))
	}
	out.ExpCnt = r.i32()
	if out.Form == fmIntList {
		out.IntList = readExtendInts(r)
	} else if out.Form == fmStrList {
		out.StrList = readExtendStrs(r)
	}
	return out
}

func writeProp(w *origStreamWriter, p OriginalProp) {
	w.i32(p.PropID)
	w.i32(p.Form)
	w.i32(p.IntValue)
	w.str(p.StrValue)
	w.element(p.Element)
	w.extendItems(len(p.ListItems), func(w *origStreamWriter, i int) { writeProp(w, p.ListItems[i]) })
	exp := p.ExpCnt
	w.i32(exp)
	if p.Form == fmIntList {
		w.extendInts(p.IntList)
	} else if p.Form == fmStrList {
		w.extendStrs(p.StrList)
	}
}

func readFrameAction(r *origReader) OriginalFrameAction {
	out := OriginalFrameAction{EndTime: r.i32()}
	out.ScnName = r.str()
	out.CmdName = r.str()
	n := r.count(8)
	out.Args = make([]OriginalValueProp, 0, n)
	for i := 0; i < n; i++ {
		out.Args = append(out.Args, readValueProp(r, 0))
	}
	out.Counter = readCounter(r)
	return out
}

func writeFrameAction(w *origStreamWriter, fa OriginalFrameAction) {
	w.i32(fa.EndTime)
	w.str(fa.ScnName)
	w.str(fa.CmdName)
	w.extendItems(len(fa.Args), func(w *origStreamWriter, i int) { writeValueProp(w, fa.Args[i]) })
	writeCounter(w, fa.Counter)
}

func readProcRecord(r *origReader, depth int) OriginalProcRecord {
	out := OriginalProcRecord{ProcType: r.i32()}
	out.Element = r.element()
	out.ArgListID = r.i32()
	n := r.count(8)
	out.ArgList = make([]OriginalProp, 0, n)
	for i := 0; i < n; i++ {
		out.ArgList = append(out.ArgList, readProp(r, 0))
	}
	if r.trailerBytes() == 6 {
		// Short 世代 proc trailer 只有 2 个 bool + i32。
		out.OptBool1 = r.boolean()
		out.OptBool2 = r.boolean()
		out.Option = r.i32()
		return out
	}
	out.OptBool1 = r.boolean()
	out.OptBool2 = r.boolean()
	out.OptBool3 = r.boolean()
	out.Option = r.i32()
	return out
}

func writeProcRecord(w *origStreamWriter, rec OriginalProcRecord) {
	w.i32(rec.ProcType)
	w.element(rec.Element)
	w.i32(rec.ArgListID)
	w.extendItems(len(rec.ArgList), func(w *origStreamWriter, i int) { writeProp(w, rec.ArgList[i]) })
	w.boolean(rec.OptBool1)
	w.boolean(rec.OptBool2)
	w.boolean(rec.OptBool3)
	w.i32(rec.Option)
}

func readPOD(r *origReader, hasFont bool) OriginalLocalPOD {
	var p OriginalLocalPOD
	p.CurKoeNo = r.i32()
	p.CurChrNo = r.i32()
	p.CurReadFlagScnNo = r.i32()
	p.CurReadFlagFlagNo = r.i32()
	p.CursorNo = r.i32()
	p.SyscomMenuDisable = r.boolean()
	p.HideMwndDisable = r.boolean()
	p.MsgBackDisable = r.boolean()
	p.ShortcutDisable = r.boolean()
	p.SkipDisable = r.boolean()
	p.CtrlDisable = r.boolean()
	p.NotStopSkipByClick = r.boolean()
	p.NotSkipMsgByClick = r.boolean()
	p.SkipUnreadMessage = r.boolean()
	p.AutoModeFlag = r.boolean()
	r.skip(2)
	p.AutoModeMojiWait = r.i32()
	p.AutoModeMinWait = r.i32()
	p.AutoModeMojiCnt = r.i32()
	p.MouseCursorHideOnoff = r.i32()
	p.MouseCursorHideTime = r.i32()
	p.MsgBackSaveCntr = r.i32()
	p.MsgSpeed = r.i32()
	p.MsgNowait = r.boolean()
	p.AsyncMsgMode = r.boolean()
	p.AsyncMsgModeOnce = r.boolean()
	p.MultiMsgMode = r.boolean()
	p.SkipTrigger = r.boolean()
	p.KoeDontStopOnFlag = r.boolean()
	p.KoeDontStopOffFlag = r.boolean()
	p.MwndBtnDisableAll = r.boolean()
	p.MwndBtnTouchDisable = r.boolean()
	p.MwndAnimeOnFlag = r.boolean()
	p.MwndAnimeOffFlag = r.boolean()
	p.MwndDispOffFlag = r.boolean()
	p.MsgBackOff = r.boolean()
	p.MsgBackDispOff = r.boolean()
	if hasFont {
		r.skip(2)
		p.FontBold = r.i32()
		p.FontShadow = r.i32()
	} else {
		p.FontBold = -1
		p.FontShadow = -1
	}
	p.CursorDispOff = r.boolean()
	p.CursorMoveByKeyDisable = r.boolean()
	for i := range p.KeyDisable {
		p.KeyDisable[i] = r.boolean()
	}
	p.QuakeStopFlag = r.boolean()
	p.EmoteMouthStopFlag = r.boolean()
	p.CgTableOff = r.boolean()
	p.BgmfadeFlag = r.boolean()
	p.DontSetSavePoint = r.boolean()
	p.IgnoreRFlag = r.boolean()
	p.WaitDisplayVsyncOffFlag = r.boolean()
	p.TimeStopFlag = r.boolean()
	p.CounterTimeStopFlag = r.boolean()
	p.FrameActionTimeStopFlag = r.boolean()
	p.StageTimeStopFlag = r.boolean()
	if hasFont {
		r.skip(3)
	} else {
		r.skip(1)
	}
	return p
}

func writePOD(w *origStreamWriter, p OriginalLocalPOD) {
	// 恒写 Current 356 字节形态（hasFont=true）。
	w.i32(p.CurKoeNo)
	w.i32(p.CurChrNo)
	w.i32(p.CurReadFlagScnNo)
	w.i32(p.CurReadFlagFlagNo)
	w.i32(p.CursorNo)
	w.boolean(p.SyscomMenuDisable)
	w.boolean(p.HideMwndDisable)
	w.boolean(p.MsgBackDisable)
	w.boolean(p.ShortcutDisable)
	w.boolean(p.SkipDisable)
	w.boolean(p.CtrlDisable)
	w.boolean(p.NotStopSkipByClick)
	w.boolean(p.NotSkipMsgByClick)
	w.boolean(p.SkipUnreadMessage)
	w.boolean(p.AutoModeFlag)
	w.padding(2)
	w.i32(p.AutoModeMojiWait)
	w.i32(p.AutoModeMinWait)
	w.i32(p.AutoModeMojiCnt)
	w.i32(p.MouseCursorHideOnoff)
	w.i32(p.MouseCursorHideTime)
	w.i32(p.MsgBackSaveCntr)
	w.i32(p.MsgSpeed)
	w.boolean(p.MsgNowait)
	w.boolean(p.AsyncMsgMode)
	w.boolean(p.AsyncMsgModeOnce)
	w.boolean(p.MultiMsgMode)
	w.boolean(p.SkipTrigger)
	w.boolean(p.KoeDontStopOnFlag)
	w.boolean(p.KoeDontStopOffFlag)
	w.boolean(p.MwndBtnDisableAll)
	w.boolean(p.MwndBtnTouchDisable)
	w.boolean(p.MwndAnimeOnFlag)
	w.boolean(p.MwndAnimeOffFlag)
	w.boolean(p.MwndDispOffFlag)
	w.boolean(p.MsgBackOff)
	w.boolean(p.MsgBackDispOff)
	w.padding(2)
	w.i32(p.FontBold)
	w.i32(p.FontShadow)
	w.boolean(p.CursorDispOff)
	w.boolean(p.CursorMoveByKeyDisable)
	for _, b := range p.KeyDisable {
		w.boolean(b)
	}
	w.boolean(p.QuakeStopFlag)
	w.boolean(p.EmoteMouthStopFlag)
	w.boolean(p.CgTableOff)
	w.boolean(p.BgmfadeFlag)
	w.boolean(p.DontSetSavePoint)
	w.boolean(p.IgnoreRFlag)
	w.boolean(p.WaitDisplayVsyncOffFlag)
	w.boolean(p.TimeStopFlag)
	w.boolean(p.CounterTimeStopFlag)
	w.boolean(p.FrameActionTimeStopFlag)
	w.boolean(p.StageTimeStopFlag)
	w.padding(3)
}

func readSyscomMenu(r *origReader) OriginalSyscomMenu {
	var m OriginalSyscomMenu
	for i := range m.Features {
		m.Features[i] = OriginalToggleFeature{Exist: r.boolean(), Enable: r.boolean()}
	}
	for i := range m.ExtraSwitches {
		m.ExtraSwitches[i] = OriginalExtraSwitch{Exist: r.boolean(), Enable: r.boolean(), Onoff: r.boolean()}
	}
	r.skip(2)
	for i := range m.ExtraModes {
		m.ExtraModes[i] = OriginalExtraMode{Exist: r.boolean(), Enable: r.boolean()}
		r.skip(2)
		m.ExtraModes[i].Value = r.i32()
	}
	return m
}

func writeSyscomMenu(w *origStreamWriter, m OriginalSyscomMenu) {
	base := len(*w)
	for _, f := range m.Features {
		w.boolean(f.Exist)
		w.boolean(f.Enable)
	}
	for _, sw := range m.ExtraSwitches {
		w.boolean(sw.Exist)
		w.boolean(sw.Enable)
		w.boolean(sw.Onoff)
	}
	for len(*w)-base < 44 {
		w.boolean(false)
	}
	for _, md := range m.ExtraModes {
		w.boolean(md.Exist)
		w.boolean(md.Enable)
		w.padding(2)
		w.i32(md.Value)
	}
}

func readCallProp(r *origReader) OriginalCallProp {
	out := OriginalCallProp{ScnNo: r.i32(), PropID: r.i32()}
	out.Prop = readProp(r, 0)
	return out
}

func writeCallProp(w *origStreamWriter, p OriginalCallProp) {
	w.i32(p.ScnNo)
	w.i32(p.PropID)
	writeProp(w, p.Prop)
}

func readCallFrame(r *origReader) OriginalCallFrame {
	out := OriginalCallFrame{}
	out.IntArgs = readExtendInts(r)
	out.StrArgs = readExtendStrs(r)
	n := r.count(8)
	out.UserProps = make([]OriginalCallProp, 0, n)
	for i := 0; i < n; i++ {
		out.UserProps = append(out.UserProps, readCallProp(r))
	}
	out.CallType = r.i32()
	out.RetForm = r.i32()
	out.ReturnSceneName = r.str()
	out.ReturnLineNo = r.i32()
	out.ReturnPC = r.i32()
	return out
}

func writeCallFrame(w *origStreamWriter, f OriginalCallFrame) {
	w.extendInts(f.IntArgs)
	w.extendStrs(f.StrArgs)
	w.extendItems(len(f.UserProps), func(w *origStreamWriter, i int) { writeCallProp(w, f.UserProps[i]) })
	w.i32(f.CallType)
	w.i32(f.RetForm)
	w.str(f.ReturnSceneName)
	w.i32(f.ReturnLineNo)
	w.i32(f.ReturnPC)
}

func readGlyph(r *origReader) OriginalGlyph {
	return OriginalGlyph{
		MojiType: r.i32(), Code: r.i32(), Size: r.i32(), MojiColorNo: r.i32(),
		ShadowColorNo: r.i32(), FuchiColorNo: r.i32(), X: r.i32(), Y: r.i32(),
		Appeared: r.boolean(), Ruby: r.boolean(),
	}
}

func writeGlyph(w *origStreamWriter, g OriginalGlyph) {
	w.i32(g.MojiType)
	w.i32(g.Code)
	w.i32(g.Size)
	w.i32(g.MojiColorNo)
	w.i32(g.ShadowColorNo)
	w.i32(g.FuchiColorNo)
	w.i32(g.X)
	w.i32(g.Y)
	w.boolean(g.Appeared)
	w.boolean(g.Ruby)
}

func readGlyphs(r *origReader) []OriginalGlyph {
	n := r.count(34)
	out := make([]OriginalGlyph, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, readGlyph(r))
	}
	return out
}

func writeGlyphs(w *origStreamWriter, glyphs []OriginalGlyph) {
	w.extendItems(len(glyphs), func(w *origStreamWriter, i int) { writeGlyph(w, glyphs[i]) })
}

func readMwndMessage(r *origReader) OriginalMwndMessage {
	var m OriginalMwndMessage
	m.CntX = r.i32()
	m.CntY = r.i32()
	m.PosX = r.i32()
	m.PosY = r.i32()
	m.RepX = r.i32()
	m.RepY = r.i32()
	m.MojiSize = r.i32()
	m.SpaceX = r.i32()
	m.SpaceY = r.i32()
	m.MojiColor = r.i32()
	m.ShadowColor = r.i32()
	m.FuchiColor = r.i32()
	m.RubySize = r.i32()
	m.RubySpace = r.i32()
	m.NameMojiSize = r.i32()
	m.NameNewline = r.i32()
	m.NameBracket = r.i32()
	m.TalkL = r.i32()
	m.TalkT = r.i32()
	m.TalkR = r.i32()
	m.TalkB = r.i32()
	m.CharaMojiColor = r.i32()
	m.CharaShadowColor = r.i32()
	m.CharaFuchiColor = r.i32()
	m.IndentPos = r.i32()
	m.IndentMoji = r.u16()
	m.IndentCount = r.i32()
	m.CurMsgType = r.i32()
	m.RubyStartX = r.i32()
	m.RubyStartY = r.i32()
	m.DispMojiCnt = r.i32()
	m.HideMojiCnt = r.i32()
	m.MsgText = r.str()
	m.RubyPending = r.str()
	m.BtnNo = r.i32()
	m.GroupNo = r.i32()
	m.ActionNo = r.i32()
	m.SeNo = r.i32()
	m.CurMsgTypeDecided = r.boolean()
	m.LineHead = r.boolean()
	m.RubyStartReady = r.boolean()
	m.ButtonFlag = r.boolean()
	m.Glyphs = readGlyphs(r)
	return m
}

func writeMwndMessage(w *origStreamWriter, m OriginalMwndMessage) {
	for _, v := range []int32{
		m.CntX, m.CntY, m.PosX, m.PosY, m.RepX, m.RepY, m.MojiSize, m.SpaceX, m.SpaceY,
		m.MojiColor, m.ShadowColor, m.FuchiColor, m.RubySize, m.RubySpace, m.NameMojiSize,
		m.NameNewline, m.NameBracket, m.TalkL, m.TalkT, m.TalkR, m.TalkB,
		m.CharaMojiColor, m.CharaShadowColor, m.CharaFuchiColor, m.IndentPos,
	} {
		w.i32(v)
	}
	w.u16(m.IndentMoji)
	w.i32(m.IndentCount)
	w.i32(m.CurMsgType)
	w.i32(m.RubyStartX)
	w.i32(m.RubyStartY)
	w.i32(m.DispMojiCnt)
	w.i32(m.HideMojiCnt)
	w.str(m.MsgText)
	w.str(m.RubyPending)
	w.i32(m.BtnNo)
	w.i32(m.GroupNo)
	w.i32(m.ActionNo)
	w.i32(m.SeNo)
	w.boolean(m.CurMsgTypeDecided)
	w.boolean(m.LineHead)
	w.boolean(m.RubyStartReady)
	w.boolean(m.ButtonFlag)
	writeGlyphs(w, m.Glyphs)
}

func readMwndWaku(r *origReader, legacy bool) OriginalMwndWaku {
	var wk OriginalMwndWaku
	wk.TemplateNo = r.i32()
	wk.WakuFile = r.str()
	wk.FilterFile = r.str()
	for i := range wk.Margin {
		wk.Margin[i] = r.i32()
	}
	copy(wk.ColorBGRA[:], r.take(4))
	wk.FilterConfigColor = r.boolean()
	wk.FilterConfigTr = r.boolean()
	r.skip(2)
	wk.KeyTemplateNo = r.i32()
	wk.KeyMode = r.i32()
	wk.KeyX = r.i32()
	wk.KeyY = r.i32()
	jump, n := r.fixedBegin(1)
	wk.Faces = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		wk.Faces = append(wk.Faces, readObject(r, legacy, 0))
	}
	r.finishFixed(jump)
	jump, n = r.fixedBegin(1)
	wk.Objects = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		wk.Objects = append(wk.Objects, readObject(r, legacy, 0))
	}
	r.finishFixed(jump)
	return wk
}

func writeMwndWaku(w *origStreamWriter, wk OriginalMwndWaku) {
	w.i32(wk.TemplateNo)
	w.str(wk.WakuFile)
	w.str(wk.FilterFile)
	for _, v := range wk.Margin {
		w.i32(v)
	}
	w.raw(wk.ColorBGRA[:])
	w.boolean(wk.FilterConfigColor)
	w.boolean(wk.FilterConfigTr)
	w.padding(2)
	w.i32(wk.KeyTemplateNo)
	w.i32(wk.KeyMode)
	w.i32(wk.KeyX)
	w.i32(wk.KeyY)
	w.fixedItems(len(wk.Faces), func(w *origStreamWriter, i int) { writeObject(w, wk.Faces[i]) })
	w.fixedItems(len(wk.Objects), func(w *origStreamWriter, i int) { writeObject(w, wk.Objects[i]) })
}

func readMwndName(r *origReader) OriginalMwndName {
	var n OriginalMwndName
	n.TemplateNo = r.i32()
	n.PosX = r.i32()
	n.PosY = r.i32()
	n.Size = r.i32()
	n.SpaceX = r.i32()
	n.SpaceY = r.i32()
	n.Cnt = r.i32()
	n.Align = r.i32()
	n.Color = r.i32()
	n.ShadowColor = r.i32()
	n.FuchiColor = r.i32()
	n.Text = r.str()
	for i := range n.Rect {
		n.Rect[i] = r.i32()
	}
	n.Glyphs = readGlyphs(r)
	return n
}

func writeMwndName(w *origStreamWriter, n OriginalMwndName) {
	w.i32(n.TemplateNo)
	for _, v := range []int32{n.PosX, n.PosY, n.Size, n.SpaceX, n.SpaceY, n.Cnt, n.Align, n.Color, n.ShadowColor, n.FuchiColor} {
		w.i32(v)
	}
	w.str(n.Text)
	for _, v := range n.Rect {
		w.i32(v)
	}
	writeGlyphs(w, n.Glyphs)
}

func readMwndSelection(r *origReader) OriginalMwndSelection {
	var s OriginalMwndSelection
	s.Template = r.i32()
	for i := range s.Fields {
		s.Fields[i] = r.i32()
	}
	s.DispItemCount = r.i32()
	s.CancelEnable = r.boolean()
	n := int(r.u32())
	if r.err == nil && (n < 0 || n > r.remaining()/4 || n > 1<<20) {
		r.err = errOriginalSave
		n = 0
	}
	s.Choices = make([]OriginalMwndSelectionChoice, 0, n)
	for i := 0; i < n; i++ {
		c := OriginalMwndSelectionChoice{Kind: r.i32(), PosX: r.i32(), PosY: r.i32()}
		c.Text = r.str()
		c.SizeX = r.i32()
		c.SizeY = r.i32()
		c.Glyphs = readGlyphs(r)
		s.Choices = append(s.Choices, c)
	}
	return s
}

func writeMwndSelection(w *origStreamWriter, s OriginalMwndSelection) {
	w.i32(s.Template)
	for _, v := range s.Fields {
		w.i32(v)
	}
	w.i32(s.DispItemCount)
	w.boolean(s.CancelEnable)
	w.u32(uint32(len(s.Choices)))
	for _, c := range s.Choices {
		w.i32(c.Kind)
		w.i32(c.PosX)
		w.i32(c.PosY)
		w.str(c.Text)
		w.i32(c.SizeX)
		w.i32(c.SizeY)
		writeGlyphs(w, c.Glyphs)
	}
}

func readMwnd(r *origReader, legacy bool) OriginalMwnd {
	var m OriginalMwnd
	m.Order = r.i32()
	m.Layer = r.i32()
	m.World = r.i32()
	m.NovelMode = r.i32()
	m.MwndExtendType = r.i32()
	m.WindowX = r.i32()
	m.WindowY = r.i32()
	m.WindowW = r.i32()
	m.WindowH = r.i32()
	m.MsgX = r.i32()
	m.MsgY = r.i32()
	m.MarginL = r.i32()
	m.MarginT = r.i32()
	m.MarginR = r.i32()
	m.MarginB = r.i32()
	m.CntX = r.i32()
	m.CntY = r.i32()
	m.NameDispMode = r.i32()
	m.NameBracket = r.i32()
	m.NameExtendType = r.i32()
	m.NameWindowAlign = r.i32()
	m.NameWindowPosX = r.i32()
	m.NameWindowPosY = r.i32()
	m.NameWindowSizeX = r.i32()
	m.NameWindowSizeY = r.i32()
	for i := range m.NameWindowRect {
		m.NameWindowRect[i] = r.i32()
	}
	m.NameMessagePosX = r.i32()
	m.NameMessagePosY = r.i32()
	m.NameMessagePosRepX = r.i32()
	m.NameMessagePosRepY = r.i32()
	for i := range m.NameMessageMargin {
		m.NameMessageMargin[i] = r.i32()
	}
	m.OverflowCheckSize = r.i32()
	m.FaceHideName = r.i32()
	m.OpenAnimeType = r.i32()
	m.OpenAnimeTime = r.i32()
	m.CloseAnimeType = r.i32()
	m.CloseAnimeTime = r.i32()
	m.Time = r.i32()
	m.MsgBlockStarted = r.boolean()
	m.AutoProcReady = r.boolean()
	m.WindowAppear = r.boolean()
	m.NameAppear = r.boolean()
	m.ClearReady = r.boolean()
	m.AutoModeEndMojiCnt = r.i32()
	m.TargetMsgNo = r.i32()
	m.SlideMsg = r.boolean()
	m.SlideTime = r.i32()
	m.KoeNo = r.i32()
	m.KoePlayFlag = r.boolean()
	m.OpenAnimeType2 = r.i32()
	m.OpenAnimeTime2 = r.i32()
	m.OpenAnimeStartTime = r.i32()
	m.CloseAnimeType2 = r.i32()
	m.CloseAnimeTime2 = r.i32()
	m.CloseAnimeStartTime = r.i32()
	n := r.count(1)
	m.Messages = make([]OriginalMwndMessage, 0, n)
	for i := 0; i < n; i++ {
		m.Messages = append(m.Messages, readMwndMessage(r))
	}
	m.Waku = readMwndWaku(r, legacy)
	m.Name = readMwndName(r)
	m.NameWaku = readMwndWaku(r, legacy)
	m.Selection = readMwndSelection(r)
	return m
}

func writeMwnd(w *origStreamWriter, m OriginalMwnd) {
	for _, v := range []int32{
		m.Order, m.Layer, m.World, m.NovelMode, m.MwndExtendType,
		m.WindowX, m.WindowY, m.WindowW, m.WindowH, m.MsgX, m.MsgY,
		m.MarginL, m.MarginT, m.MarginR, m.MarginB, m.CntX, m.CntY,
		m.NameDispMode, m.NameBracket, m.NameExtendType, m.NameWindowAlign,
		m.NameWindowPosX, m.NameWindowPosY, m.NameWindowSizeX, m.NameWindowSizeY,
		m.NameWindowRect[0], m.NameWindowRect[1], m.NameWindowRect[2], m.NameWindowRect[3],
		m.NameMessagePosX, m.NameMessagePosY, m.NameMessagePosRepX, m.NameMessagePosRepY,
		m.NameMessageMargin[0], m.NameMessageMargin[1], m.NameMessageMargin[2], m.NameMessageMargin[3],
		m.OverflowCheckSize, m.FaceHideName, m.OpenAnimeType, m.OpenAnimeTime, m.CloseAnimeType, m.CloseAnimeTime,
	} {
		w.i32(v)
	}
	w.i32(m.Time)
	w.boolean(m.MsgBlockStarted)
	w.boolean(m.AutoProcReady)
	w.boolean(m.WindowAppear)
	w.boolean(m.NameAppear)
	w.boolean(m.ClearReady)
	w.i32(m.AutoModeEndMojiCnt)
	w.i32(m.TargetMsgNo)
	w.boolean(m.SlideMsg)
	w.i32(m.SlideTime)
	w.i32(m.KoeNo)
	w.boolean(m.KoePlayFlag)
	w.i32(m.OpenAnimeType2)
	w.i32(m.OpenAnimeTime2)
	w.i32(m.OpenAnimeStartTime)
	w.i32(m.CloseAnimeType2)
	w.i32(m.CloseAnimeTime2)
	w.i32(m.CloseAnimeStartTime)
	w.extendItems(len(m.Messages), func(w *origStreamWriter, i int) { writeMwndMessage(w, m.Messages[i]) })
	writeMwndWaku(w, m.Waku)
	writeMwndName(w, m.Name)
	writeMwndWaku(w, m.NameWaku)
	writeMwndSelection(w, m.Selection)
}

func readObject(r *origReader, legacy bool, depth int) OriginalObject {
	if depth > 64 {
		r.err = errOriginalSave
		return OriginalObject{}
	}
	var o OriginalObject
	o.Type = r.i32()
	o.WipeCopy = r.i32()
	o.WipeErase = r.i32()
	o.ClickDisable = r.i32()
	o.RectLeft = r.i32()
	o.RectTop = r.i32()
	o.RectRight = r.i32()
	o.RectBottom = r.i32()
	o.RectColor = r.i32()
	o.StrMojiSize = r.i32()
	o.StrSpaceX = r.i32()
	o.StrSpaceY = r.i32()
	o.StrCnt = r.i32()
	o.StrColor = r.i32()
	o.StrShadowColor = r.i32()
	o.StrFuchiColor = r.i32()
	o.StrShadowMode = r.i32()
	o.NumberValue = r.i32()
	o.KetaMax = r.i32()
	o.DispZero = r.i32()
	o.DispSign = r.i32()
	o.TumeruSign = r.i32()
	o.SpaceMod = r.i32()
	o.Space = r.i32()
	if o.Type == 4 {
		for i := range o.Weather {
			o.Weather[i] = r.i32()
		}
		o.WeatherReal = r.boolean()
		r.skip(3)
	}
	o.ThumbSaveNo = r.i32()
	o.MovieLoop = r.boolean()
	o.MovieAutoFree = r.boolean()
	o.MovieReal = r.boolean()
	o.MoviePause = r.boolean()
	if o.Type == 12 {
		o.EmoteWidth = r.i32()
		o.EmoteHeight = r.i32()
		for i := range o.EmoteOptions {
			o.EmoteOptions[i] = r.i32()
		}
		o.EmoteKoeCharaNo = r.i32()
		o.EmoteKoeMouthVolume = r.i32()
		o.EmoteRepX = r.i32()
		o.EmoteRepY = r.i32()
	}
	if r.i32() != 0 {
		b := &OriginalObjectButton{}
		b.SysType = r.i32()
		b.SysTypeOpt = r.i32()
		b.ActionNo = r.i32()
		b.SeNo = r.i32()
		b.ButtonNo = r.i32()
		b.Element = r.element()
		b.PushKeep = r.i32()
		b.State = r.i32()
		b.Mode = r.i32()
		b.CutNo = r.i32()
		b.UnknownA = r.i32()
		b.UnknownB = r.i32()
		b.DecidedActionZNo = r.i32()
		b.UnknownC = r.i32()
		b.AlphaTest = r.i32()
		b.Enabled = true // Current/Legacy：button_exist 非零即启用
		o.Button = b
	}
	o.Disp = r.i32()
	o.PatNo = readRawIntEvent(r)
	o.Order = r.i32()
	o.Layer = r.i32()
	o.World = r.i32()
	o.ChildSortType = r.i32()
	o.X = readSaveEvent(r)
	o.Y = readSaveEvent(r)
	o.Z = readSaveEvent(r)
	o.CenterX = readSaveEvent(r)
	o.CenterY = readSaveEvent(r)
	o.CenterZ = readSaveEvent(r)
	o.CenterRepX = readSaveEvent(r)
	o.CenterRepY = readSaveEvent(r)
	o.CenterRepZ = readSaveEvent(r)
	o.ScaleX = readSaveEvent(r)
	o.ScaleY = readSaveEvent(r)
	o.ScaleZ = readSaveEvent(r)
	o.RotateX = readSaveEvent(r)
	o.RotateY = readSaveEvent(r)
	o.RotateZ = readSaveEvent(r)
	o.ClipUse = r.i32()
	o.ClipLeft = readSaveEvent(r)
	o.ClipTop = readSaveEvent(r)
	o.ClipRight = readSaveEvent(r)
	o.ClipBottom = readSaveEvent(r)
	o.SrcClipUse = r.i32()
	o.SrcClipLeft = readSaveEvent(r)
	o.SrcClipTop = readSaveEvent(r)
	o.SrcClipRight = readSaveEvent(r)
	o.SrcClipBottom = readSaveEvent(r)
	o.Tr = readSaveEvent(r)
	o.Mono = readSaveEvent(r)
	o.Reverse = readSaveEvent(r)
	o.Bright = readSaveEvent(r)
	o.Dark = readSaveEvent(r)
	o.ColorR = readSaveEvent(r)
	o.ColorG = readSaveEvent(r)
	o.ColorB = readSaveEvent(r)
	o.ColorRate = readSaveEvent(r)
	o.ColorAddR = readSaveEvent(r)
	o.ColorAddG = readSaveEvent(r)
	o.ColorAddB = readSaveEvent(r)
	o.MaskNo = r.i32()
	o.TonecurveNo = r.i32()
	o.LightNo = r.i32()
	o.FogUse = r.i32()
	o.Culling = r.i32()
	o.AlphaTest = r.i32()
	o.AlphaBlend = r.i32()
	o.Blend = r.i32()
	o.Reserved = r.i32()
	o.XRep = readRawList(r)
	o.YRep = readRawList(r)
	o.ZRep = readRawList(r)
	o.TrRep = readRawList(r)
	o.F = readExtendInts(r)
	o.FileName = r.str()
	o.StringValue = r.str()
	o.DecidedScnName = r.str()
	o.DecidedCmdName = r.str()
	if o.Type == 12 {
		for i := range o.EmoteTimelines {
			o.EmoteTimelines[i] = r.str()
		}
	}
	o.FrameAction = readFrameAction(r)
	n := r.count(8)
	o.FrameActionCh = make([]OriginalFrameAction, 0, n)
	for i := 0; i < n; i++ {
		o.FrameActionCh = append(o.FrameActionCh, readFrameAction(r))
	}
	o.GanFile = r.str()
	if legacy {
		gw := &OriginalGanWork{NowTime: r.i32(), AnmSetNo: r.i32(), NextAnmSetNo: r.i32()}
		gw.AnmStart = r.boolean()
		gw.AnmPause = r.boolean()
		gw.AnmLoop = r.boolean()
		gw.AnmReal = r.boolean()
		gw.NextAnmFlag = r.boolean()
		gw.NextAnmLoop = r.boolean()
		gw.NextAnmReal = r.boolean()
		o.GanWork = gw
	}
	n = r.count(8)
	o.Children = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		o.Children = append(o.Children, readObject(r, legacy, depth+1))
	}
	return o
}

func readRawList(r *origReader) []RawIntEvent {
	n := r.count(44)
	out := make([]RawIntEvent, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, readRawIntEvent(r))
	}
	return out
}

func writeRawList(w *origStreamWriter, vals []RawIntEvent) {
	w.extendItems(len(vals), func(w *origStreamWriter, i int) { writeRawIntEvent(w, vals[i]) })
}

func writeObject(w *origStreamWriter, o OriginalObject) {
	w.i32(o.Type)
	w.i32(o.WipeCopy)
	w.i32(o.WipeErase)
	w.i32(o.ClickDisable)
	w.i32(o.RectLeft)
	w.i32(o.RectTop)
	w.i32(o.RectRight)
	w.i32(o.RectBottom)
	w.i32(o.RectColor)
	w.i32(o.StrMojiSize)
	w.i32(o.StrSpaceX)
	w.i32(o.StrSpaceY)
	w.i32(o.StrCnt)
	w.i32(o.StrColor)
	w.i32(o.StrShadowColor)
	w.i32(o.StrFuchiColor)
	w.i32(o.StrShadowMode)
	w.i32(o.NumberValue)
	w.i32(o.KetaMax)
	w.i32(o.DispZero)
	w.i32(o.DispSign)
	w.i32(o.TumeruSign)
	w.i32(o.SpaceMod)
	w.i32(o.Space)
	if o.Type == 4 {
		for _, v := range o.Weather {
			w.i32(v)
		}
		w.boolean(o.WeatherReal)
		w.padding(3)
	}
	w.i32(o.ThumbSaveNo)
	w.boolean(o.MovieLoop)
	w.boolean(o.MovieAutoFree)
	w.boolean(o.MovieReal)
	w.boolean(o.MoviePause)
	if o.Type == 12 {
		w.i32(o.EmoteWidth)
		w.i32(o.EmoteHeight)
		for _, v := range o.EmoteOptions {
			w.i32(v)
		}
		w.i32(o.EmoteKoeCharaNo)
		w.i32(o.EmoteKoeMouthVolume)
		w.i32(o.EmoteRepX)
		w.i32(o.EmoteRepY)
	}
	if o.Button != nil {
		b := o.Button
		w.i32(1)
		w.i32(b.SysType)
		w.i32(b.SysTypeOpt)
		w.i32(b.ActionNo)
		w.i32(b.SeNo)
		w.i32(b.ButtonNo)
		w.element(b.Element)
		w.i32(b.PushKeep)
		w.i32(b.State)
		w.i32(b.Mode)
		w.i32(b.CutNo)
		w.i32(b.UnknownA)
		w.i32(b.UnknownB)
		w.i32(b.DecidedActionZNo)
		w.i32(b.UnknownC)
		w.i32(b.AlphaTest)
	} else {
		w.i32(0)
	}
	w.i32(o.Disp)
	writeRawIntEvent(w, o.PatNo)
	w.i32(o.Order)
	w.i32(o.Layer)
	w.i32(o.World)
	w.i32(o.ChildSortType)
	for _, e := range []OriginalSaveEvent{
		o.X, o.Y, o.Z, o.CenterX, o.CenterY, o.CenterZ, o.CenterRepX, o.CenterRepY, o.CenterRepZ,
		o.ScaleX, o.ScaleY, o.ScaleZ, o.RotateX, o.RotateY, o.RotateZ,
	} {
		writeSaveEvent(w, e)
	}
	w.i32(o.ClipUse)
	writeSaveEvent(w, o.ClipLeft)
	writeSaveEvent(w, o.ClipTop)
	writeSaveEvent(w, o.ClipRight)
	writeSaveEvent(w, o.ClipBottom)
	w.i32(o.SrcClipUse)
	for _, e := range []OriginalSaveEvent{
		o.SrcClipLeft, o.SrcClipTop, o.SrcClipRight, o.SrcClipBottom,
		o.Tr, o.Mono, o.Reverse, o.Bright, o.Dark, o.ColorR, o.ColorG, o.ColorB,
		o.ColorRate, o.ColorAddR, o.ColorAddG, o.ColorAddB,
	} {
		writeSaveEvent(w, e)
	}
	w.i32(o.MaskNo)
	w.i32(o.TonecurveNo)
	w.i32(o.LightNo)
	w.i32(o.FogUse)
	w.i32(o.Culling)
	w.i32(o.AlphaTest)
	w.i32(o.AlphaBlend)
	w.i32(o.Blend)
	w.i32(o.Reserved)
	writeRawList(w, o.XRep)
	writeRawList(w, o.YRep)
	writeRawList(w, o.ZRep)
	writeRawList(w, o.TrRep)
	w.extendInts(o.F)
	w.str(o.FileName)
	w.str(o.StringValue)
	w.str(o.DecidedScnName)
	w.str(o.DecidedCmdName)
	if o.Type == 12 {
		for _, s := range o.EmoteTimelines {
			w.str(s)
		}
	}
	writeFrameAction(w, o.FrameAction)
	w.extendItems(len(o.FrameActionCh), func(w *origStreamWriter, i int) { writeFrameAction(w, o.FrameActionCh[i]) })
	w.str(o.GanFile)
	// GanWork 仅 Legacy 读取时存在；本写入器恒为 Current，不写。
	w.extendItems(len(o.Children), func(w *origStreamWriter, i int) { writeObject(w, o.Children[i]) })
}

func readGroup(r *origReader) OriginalGroup {
	var g OriginalGroup
	g.Order = r.i32()
	g.Layer = r.i32()
	g.CancelPriority = r.i32()
	g.CancelSeNo = r.i32()
	g.DecidedButtonNo = r.i32()
	g.Result = r.i32()
	g.ResultButtonNo = r.i32()
	g.Started = r.boolean()
	g.PauseFlag = r.boolean()
	g.WaitFlag = r.boolean()
	g.CancelFlag = r.boolean()
	g.TargetObject = r.element()
	return g
}

func writeGroup(w *origStreamWriter, g OriginalGroup) {
	w.i32(g.Order)
	w.i32(g.Layer)
	w.i32(g.CancelPriority)
	w.i32(g.CancelSeNo)
	w.i32(g.DecidedButtonNo)
	w.i32(g.Result)
	w.i32(g.ResultButtonNo)
	w.boolean(g.Started)
	w.boolean(g.PauseFlag)
	w.boolean(g.WaitFlag)
	w.boolean(g.CancelFlag)
	w.element(g.TargetObject)
}

func readWorld(r *origReader) OriginalWorld {
	var wd OriginalWorld
	wd.Mode = r.i32()
	wd.EyeX = readRawIntEvent(r)
	wd.EyeY = readRawIntEvent(r)
	wd.EyeZ = readRawIntEvent(r)
	wd.PintX = readRawIntEvent(r)
	wd.PintY = readRawIntEvent(r)
	wd.PintZ = readRawIntEvent(r)
	wd.UpX = readRawIntEvent(r)
	wd.UpY = readRawIntEvent(r)
	wd.UpZ = readRawIntEvent(r)
	wd.ViewAngle = r.i32()
	wd.Mono = r.i32()
	wd.Order = r.i32()
	wd.Layer = r.i32()
	wd.WipeCopy = r.i32()
	wd.WipeErase = r.i32()
	return wd
}

func writeWorld(w *origStreamWriter, wd OriginalWorld) {
	w.i32(wd.Mode)
	for _, e := range []RawIntEvent{wd.EyeX, wd.EyeY, wd.EyeZ, wd.PintX, wd.PintY, wd.PintZ, wd.UpX, wd.UpY, wd.UpZ} {
		writeRawIntEvent(w, e)
	}
	w.i32(wd.ViewAngle)
	w.i32(wd.Mono)
	w.i32(wd.Order)
	w.i32(wd.Layer)
	w.i32(wd.WipeCopy)
	w.i32(wd.WipeErase)
}

func readEffect(r *origReader) OriginalEffect {
	var e OriginalEffect
	e.X = readRawIntEvent(r)
	e.Y = readRawIntEvent(r)
	e.Z = readRawIntEvent(r)
	e.Mono = readRawIntEvent(r)
	e.Reverse = readRawIntEvent(r)
	e.Bright = readRawIntEvent(r)
	e.Dark = readRawIntEvent(r)
	e.ColorR = readRawIntEvent(r)
	e.ColorG = readRawIntEvent(r)
	e.ColorB = readRawIntEvent(r)
	e.ColorRate = readRawIntEvent(r)
	e.ColorAddR = readRawIntEvent(r)
	e.ColorAddG = readRawIntEvent(r)
	e.ColorAddB = readRawIntEvent(r)
	e.BeginOrder = r.i32()
	e.EndOrder = r.i32()
	e.BeginLayer = r.i32()
	e.EndLayer = r.i32()
	e.WipeCopy = r.i32()
	e.WipeErase = r.i32()
	return e
}

func writeEffect(w *origStreamWriter, e OriginalEffect) {
	for _, ev := range []RawIntEvent{e.X, e.Y, e.Z, e.Mono, e.Reverse, e.Bright, e.Dark, e.ColorR, e.ColorG, e.ColorB, e.ColorRate, e.ColorAddR, e.ColorAddG, e.ColorAddB} {
		writeRawIntEvent(w, ev)
	}
	w.i32(e.BeginOrder)
	w.i32(e.EndOrder)
	w.i32(e.BeginLayer)
	w.i32(e.EndLayer)
	w.i32(e.WipeCopy)
	w.i32(e.WipeErase)
}

func readQuake(r *origReader) OriginalQuake {
	var q OriginalQuake
	q.Type = r.i32()
	q.Vec = r.i32()
	q.Power = r.i32()
	q.CurTime = r.i32()
	q.TotalTime = r.i32()
	q.Ending = r.i32() != 0
	q.EndCurTime = r.i32()
	q.EndTotalTime = r.i32()
	q.Cnt = r.i32()
	q.EndCnt = r.i32()
	q.CenterX = r.i32()
	q.CenterY = r.i32()
	q.BeginOrder = r.i32()
	q.EndOrder = r.i32()
	return q
}

func writeQuake(w *origStreamWriter, q OriginalQuake) {
	w.i32(q.Type)
	w.i32(q.Vec)
	w.i32(q.Power)
	w.i32(q.CurTime)
	w.i32(q.TotalTime)
	if q.Ending {
		w.i32(1)
	} else {
		w.i32(0)
	}
	w.i32(q.EndCurTime)
	w.i32(q.EndTotalTime)
	w.i32(q.Cnt)
	w.i32(q.EndCnt)
	w.i32(q.CenterX)
	w.i32(q.CenterY)
	w.i32(q.BeginOrder)
	w.i32(q.EndOrder)
}

func readBtnSelect(r *origReader) OriginalBtnSelect {
	var b OriginalBtnSelect
	b.TemplateNo = r.i32()
	for i := range b.Param {
		b.Param[i] = r.i32()
	}
	b.AppearFlag = r.boolean()
	b.ProcessingFlag0 = r.boolean()
	b.ProcessingFlag1 = r.boolean()
	b.ProcessingFlag2 = r.boolean()
	b.CancelEnable = r.boolean()
	b.CaptureFlag = r.boolean()
	b.SelStartCallScn = r.str()
	b.SelStartCallZNo = r.i32()
	n := r.count(8)
	b.Choices = make([]OriginalBtnSelectChoice, 0, n)
	for i := 0; i < n; i++ {
		c := OriginalBtnSelectChoice{}
		c.ItemTemplateNo = r.i32()
		c.BaseFile = r.str()
		c.FilterFile = r.str()
		c.Text = r.str()
		c.ItemType = r.i32()
		c.Color = r.i32()
		c.RelativeX = r.i32()
		c.RelativeY = r.i32()
		c.Glyphs = readGlyphs(r)
		b.Choices = append(b.Choices, c)
	}
	return b
}

func writeBtnSelect(w *origStreamWriter, b OriginalBtnSelect) {
	w.i32(b.TemplateNo)
	for _, v := range b.Param {
		w.i32(v)
	}
	w.boolean(b.AppearFlag)
	w.boolean(b.ProcessingFlag0)
	w.boolean(b.ProcessingFlag1)
	w.boolean(b.ProcessingFlag2)
	w.boolean(b.CancelEnable)
	w.boolean(b.CaptureFlag)
	w.str(b.SelStartCallScn)
	w.i32(b.SelStartCallZNo)
	w.extendItems(len(b.Choices), func(w *origStreamWriter, i int) {
		c := b.Choices[i]
		w.i32(c.ItemTemplateNo)
		w.str(c.BaseFile)
		w.str(c.FilterFile)
		w.str(c.Text)
		w.i32(c.ItemType)
		w.i32(c.Color)
		w.i32(c.RelativeX)
		w.i32(c.RelativeY)
		writeGlyphs(w, c.Glyphs)
	})
}

func readStage(r *origReader, legacy bool, opts OriginalLocalOptions) OriginalStageState {
	var st OriginalStageState
	jump, n := r.fixedBegin(1)
	st.Groups = make([]OriginalGroup, 0, n)
	for i := 0; i < n; i++ {
		st.Groups = append(st.Groups, readGroup(r))
	}
	r.finishFixed(jump)

	jump, n = r.fixedBegin(1)
	st.Objects = make([]OriginalObject, 0, n)
	for slot := 0; slot < n; slot++ {
		if legacy && opts.ObjectSlotSaved != nil && !opts.ObjectSlotSaved(slot) {
			st.Objects = append(st.Objects, OriginalObject{})
			continue
		}
		st.Objects = append(st.Objects, readObject(r, legacy, 0))
	}
	r.finishFixed(jump)

	jump, n = r.fixedBegin(1)
	st.Mwnds = make([]OriginalMwnd, 0, n)
	for i := 0; i < n; i++ {
		st.Mwnds = append(st.Mwnds, readMwnd(r, legacy))
	}
	r.finishFixed(jump)

	st.BtnSelect = readBtnSelect(r)

	jump, n = r.fixedBegin(1)
	st.Worlds = make([]OriginalWorld, 0, n)
	for i := 0; i < n; i++ {
		st.Worlds = append(st.Worlds, readWorld(r))
	}
	r.finishFixed(jump)

	jump, n = r.fixedBegin(1)
	st.Effects = make([]OriginalEffect, 0, n)
	for i := 0; i < n; i++ {
		st.Effects = append(st.Effects, readEffect(r))
	}
	r.finishFixed(jump)

	jump, n = r.fixedBegin(1)
	st.Quakes = make([]OriginalQuake, 0, n)
	for i := 0; i < n; i++ {
		st.Quakes = append(st.Quakes, readQuake(r))
	}
	r.finishFixed(jump)
	return st
}

func writeStage(w *origStreamWriter, st OriginalStageState) {
	w.fixedItems(len(st.Groups), func(w *origStreamWriter, i int) { writeGroup(w, st.Groups[i]) })
	w.fixedItems(len(st.Objects), func(w *origStreamWriter, i int) { writeObject(w, st.Objects[i]) })
	w.fixedItems(len(st.Mwnds), func(w *origStreamWriter, i int) { writeMwnd(w, st.Mwnds[i]) })
	writeBtnSelect(w, st.BtnSelect)
	w.fixedItems(len(st.Worlds), func(w *origStreamWriter, i int) { writeWorld(w, st.Worlds[i]) })
	w.fixedItems(len(st.Effects), func(w *origStreamWriter, i int) { writeEffect(w, st.Effects[i]) })
	w.fixedItems(len(st.Quakes), func(w *origStreamWriter, i int) { writeQuake(w, st.Quakes[i]) })
}

func readScreen(r *origReader) OriginalScreen {
	var s OriginalScreen
	jump, n := r.fixedBegin(1)
	s.Effects = make([]OriginalEffect, 0, n)
	for i := 0; i < n; i++ {
		s.Effects = append(s.Effects, readEffect(r))
	}
	r.finishFixed(jump)
	s.ShakeNo = r.i32()
	s.ShakeCurTime = r.i32()
	s.ShakeCurX = r.i32()
	s.ShakeCurY = r.i32()
	jump, n = r.fixedBegin(1)
	s.Quakes = make([]OriginalQuake, 0, n)
	for i := 0; i < n; i++ {
		s.Quakes = append(s.Quakes, readQuake(r))
	}
	r.finishFixed(jump)
	return s
}

func writeScreen(w *origStreamWriter, s OriginalScreen) {
	w.fixedItems(len(s.Effects), func(w *origStreamWriter, i int) { writeEffect(w, s.Effects[i]) })
	w.i32(s.ShakeNo)
	w.i32(s.ShakeCurTime)
	w.i32(s.ShakeCurX)
	w.i32(s.ShakeCurY)
	w.fixedItems(len(s.Quakes), func(w *origStreamWriter, i int) { writeQuake(w, s.Quakes[i]) })
}

func readPcmch(r *origReader) OriginalPcmch {
	return OriginalPcmch{
		PcmName: r.str(), BgmName: r.str(), KoeNo: r.i32(), SeNo: r.i32(),
		VolumeType: r.i32(), CharaNo: r.i32(), Volume: r.i32(), DelayTime: r.i32(),
		Loop: r.boolean(), BgmFadeTarget: r.boolean(), BgmFade2Target: r.boolean(),
		BgmFadeSource: r.boolean(), Ready: r.boolean(),
	}
}

func writePcmch(w *origStreamWriter, c OriginalPcmch) {
	w.str(c.PcmName)
	w.str(c.BgmName)
	w.i32(c.KoeNo)
	w.i32(c.SeNo)
	w.i32(c.VolumeType)
	w.i32(c.CharaNo)
	w.i32(c.Volume)
	w.i32(c.DelayTime)
	w.boolean(c.Loop)
	w.boolean(c.BgmFadeTarget)
	w.boolean(c.BgmFade2Target)
	w.boolean(c.BgmFadeSource)
	w.boolean(c.Ready)
}

func readSound(r *origReader) OriginalSound {
	var s OriginalSound
	s.BgmName = r.str()
	s.BgmVolume = r.i32()
	s.BgmDelayTime = r.i32()
	s.BgmLoop = r.boolean()
	s.BgmPause = r.boolean()
	s.KoeVolume = r.i32()
	s.PcmVolume = r.i32()
	jump, n := r.fixedBegin(1)
	s.Pcmch = make([]OriginalPcmch, 0, n)
	for i := 0; i < n; i++ {
		s.Pcmch = append(s.Pcmch, readPcmch(r))
	}
	r.finishFixed(jump)
	s.SeVolume = r.i32()
	s.MovFileName = r.str()
	return s
}

func writeSound(w *origStreamWriter, s OriginalSound) {
	w.str(s.BgmName)
	w.i32(s.BgmVolume)
	w.i32(s.BgmDelayTime)
	w.boolean(s.BgmLoop)
	w.boolean(s.BgmPause)
	w.i32(s.KoeVolume)
	w.i32(s.PcmVolume)
	w.fixedItems(len(s.Pcmch), func(w *origStreamWriter, i int) { writePcmch(w, s.Pcmch[i]) })
	w.i32(s.SeVolume)
	w.str(s.MovFileName)
}

func readPcmEvent(r *origReader) OriginalPcmEvent {
	var ev OriginalPcmEvent
	ev.Type = r.i32()
	if ev.Type == 1 || ev.Type == 2 {
		ev.PcmBufNo = r.i32()
		ev.VolumeType = r.i32()
		ev.CharaNo = r.i32()
		ev.BgmFadeTarget = r.boolean()
		ev.BgmFade2Target = r.boolean()
		ev.BgmFadeSource = r.boolean()
		ev.RealFlag = r.boolean()
		ev.TimeType = r.boolean()
		n := r.count(8)
		ev.Lines = make([]OriginalPcmEventLine, 0, n)
		for i := 0; i < n; i++ {
			ev.Lines = append(ev.Lines, OriginalPcmEventLine{FileName: r.str(), MinTime: r.i32(), MaxTime: r.i32(), Probability: r.i32()})
		}
	}
	return ev
}

func writePcmEvent(w *origStreamWriter, ev OriginalPcmEvent) {
	w.i32(ev.Type)
	if ev.Type == 1 || ev.Type == 2 {
		w.i32(ev.PcmBufNo)
		w.i32(ev.VolumeType)
		w.i32(ev.CharaNo)
		w.boolean(ev.BgmFadeTarget)
		w.boolean(ev.BgmFade2Target)
		w.boolean(ev.BgmFadeSource)
		w.boolean(ev.RealFlag)
		w.boolean(ev.TimeType)
		w.extendItems(len(ev.Lines), func(w *origStreamWriter, i int) {
			w.str(ev.Lines[i].FileName)
			w.i32(ev.Lines[i].MinTime)
			w.i32(ev.Lines[i].MaxTime)
			w.i32(ev.Lines[i].Probability)
		})
	}
}

func readEditBox(r *origReader) OriginalEditBox {
	return OriginalEditBox{Created: r.boolean(), RectX: r.i32(), RectY: r.i32(), RectW: r.i32(), RectH: r.i32(), MojiSize: r.i32()}
}

func writeEditBox(w *origStreamWriter, e OriginalEditBox) {
	w.boolean(e.Created)
	w.i32(e.RectX)
	w.i32(e.RectY)
	w.i32(e.RectW)
	w.i32(e.RectH)
	w.i32(e.MojiSize)
}

func readMsgBackEntry(r *origReader, checkFlag bool) OriginalMsgBackEntry {
	var e OriginalMsgBackEntry
	e.PctFlag = r.boolean()
	e.MsgStr = r.str()
	e.OriginalName = r.str()
	e.DispName = r.str()
	e.PctPosX = r.i32()
	e.PctPosY = r.i32()
	e.KoeNoList = readExtendInts(r)
	e.ChrNoList = readExtendInts(r)
	e.KoePlayNo = r.i32()
	e.DebugMsg = r.str()
	e.ScnNo = r.i32()
	e.LineNo = r.i32()
	e.SaveID = r.tid()
	if checkFlag {
		e.SaveIDCheckFlag = r.boolean()
	}
	return e
}

func writeMsgBackEntry(w *origStreamWriter, e OriginalMsgBackEntry) {
	w.boolean(e.PctFlag)
	w.str(e.MsgStr)
	w.str(e.OriginalName)
	w.str(e.DispName)
	w.i32(e.PctPosX)
	w.i32(e.PctPosY)
	w.extendInts(e.KoeNoList)
	w.extendInts(e.ChrNoList)
	w.i32(e.KoePlayNo)
	w.str(e.DebugMsg)
	w.i32(e.ScnNo)
	w.i32(e.LineNo)
	w.tid(e.SaveID)
	w.boolean(e.SaveIDCheckFlag)
}

func readMsgBackRecords(r *origReader, checkFlag bool) OriginalMsgBack {
	minBytes := 59
	if checkFlag {
		minBytes = 60
	}
	n := r.count(minBytes)
	out := OriginalMsgBack{Entries: make([]OriginalMsgBackEntry, 0, n)}
	for i := 0; i < n; i++ {
		out.Entries = append(out.Entries, readMsgBackEntry(r, checkFlag))
	}
	out.StartPos = r.i32()
	out.LastPos = r.i32()
	out.InsertPos = r.i32()
	out.NewMsg = r.i32() != 0
	return out
}

func writeMsgBack(w *origStreamWriter, mb OriginalMsgBack) {
	w.i32(int32(len(mb.Entries)))
	for _, e := range mb.Entries {
		writeMsgBackEntry(w, e)
	}
	w.i32(mb.StartPos)
	w.i32(mb.LastPos)
	w.i32(mb.InsertPos)
	if mb.NewMsg {
		w.i32(1)
	} else {
		w.i32(0)
	}
}

// probeSnapshotTail 镜像 Rust probe_local_snapshot_tail（Legacy 探测用）。
func probeSnapshotTail(r *origReader) bool {
	stock := int(r.i32())
	if r.err != nil || stock < 0 || stock > r.remaining() {
		return false
	}
	r.skip(stock)
	inner := int(r.i32())
	if r.err != nil || inner < 0 || inner > r.remaining()/4 {
		return false
	}
	for i := 0; i < inner; i++ {
		n := int(r.i32())
		if r.err != nil || n < 0 || n > r.remaining() {
			return false
		}
		r.skip(n)
	}
	ids := int(r.i32())
	if r.err != nil || ids < 0 || ids > r.remaining()/14 {
		return false
	}
	r.skip(ids * 14)
	return r.err == nil && r.remaining() == 0
}

// --- Early / Indexed / ShortElements 世代记录（Rust vm/{early,short,indexed}_save.rs）---
//
// 这些世代与 Current 的区别集中在记录布局：对象是整表 Raw 事件（不是 SaveEvent
// 标量形态）、mwnd 消息/glyph/button 选择是早期变体、元素容量/proc 尾长不同。
// 写入端不提供这些世代（BuildOriginalLocalStream 恒 Current，与 Rust 一致），
// 这里只读、尽力填进 Current 的结构；缺失的世代字段（字体、fog 等）留零值/-1。

func origSceneNameByNo(opts OriginalLocalOptions, no int32) string {
	if opts.SceneNameByNo == nil {
		return ""
	}
	name, _ := opts.SceneNameByNo(no)
	return name
}

// readEarlyPOD 读 Early 的 332 字节 POD（无字体，MouseHide 三字段不存在）。
func readEarlyPOD(r *origReader) OriginalLocalPOD {
	var p OriginalLocalPOD
	p.CurKoeNo = r.i32()
	p.CurChrNo = r.i32()
	p.CurReadFlagScnNo = r.i32()
	p.CurReadFlagFlagNo = r.i32()
	p.CursorNo = r.i32()
	p.SyscomMenuDisable = r.boolean()
	p.HideMwndDisable = r.boolean()
	p.MsgBackDisable = r.boolean()
	p.ShortcutDisable = r.boolean()
	p.SkipDisable = r.boolean()
	p.CtrlDisable = r.boolean()
	p.NotStopSkipByClick = r.boolean()
	p.NotSkipMsgByClick = r.boolean()
	p.SkipUnreadMessage = r.boolean()
	p.AutoModeFlag = r.boolean()
	r.skip(2)
	p.AutoModeMojiWait = r.i32()
	p.AutoModeMinWait = r.i32()
	p.AutoModeMojiCnt = r.i32()
	p.MouseCursorHideOnoff = -1
	p.MouseCursorHideTime = -1
	p.MsgBackSaveCntr = 0
	p.MsgSpeed = r.i32()
	p.MsgNowait = r.boolean()
	p.AsyncMsgMode = r.boolean()
	p.AsyncMsgModeOnce = r.boolean()
	p.MultiMsgMode = r.boolean()
	p.SkipTrigger = r.boolean()
	p.KoeDontStopOnFlag = r.boolean()
	p.KoeDontStopOffFlag = r.boolean()
	p.MwndBtnDisableAll = r.boolean()
	p.MwndBtnTouchDisable = r.boolean()
	p.MwndAnimeOnFlag = r.boolean()
	p.MwndAnimeOffFlag = r.boolean()
	p.MwndDispOffFlag = r.boolean()
	p.MsgBackOff = r.boolean()
	p.MsgBackDispOff = r.boolean()
	p.FontBold = -1
	p.FontShadow = -1
	p.CursorDispOff = r.boolean()
	p.CursorMoveByKeyDisable = r.boolean()
	for i := range p.KeyDisable {
		p.KeyDisable[i] = r.boolean()
	}
	p.QuakeStopFlag = r.boolean()
	p.EmoteMouthStopFlag = r.boolean()
	p.CgTableOff = r.boolean()
	p.BgmfadeFlag = r.boolean()
	p.DontSetSavePoint = r.boolean()
	p.IgnoreRFlag = r.boolean()
	p.WaitDisplayVsyncOffFlag = r.boolean()
	p.TimeStopFlag = r.boolean()
	p.CounterTimeStopFlag = r.boolean()
	p.FrameActionTimeStopFlag = r.boolean()
	p.StageTimeStopFlag = r.boolean()
	r.skip(1)
	return p
}

func readKeyDisable256(r *origReader, out *[256]bool) {
	for i := range out {
		out[i] = r.boolean()
	}
}

// readIndexedLocalSettings 读 Indexed 世代设置段（303 字节 + btnCount，标题串在段内）。
func readIndexedLocalSettings(r *origReader, st *OriginalLocalState, opts OriginalLocalOptions) {
	p := &st.POD
	p.CurKoeNo = r.i32()
	p.CurChrNo = r.i32()
	p.CurReadFlagScnNo = r.i32()
	p.CurReadFlagFlagNo = r.i32()
	st.SaveTitle = r.str()
	p.CursorNo = r.i32()
	p.SyscomMenuDisable = r.boolean()
	p.HideMwndDisable = r.boolean()
	p.MwndBtnDisableAll = r.boolean()
	btn := opts.btnCount()
	st.MwndBtnDisabled = st.MwndBtnDisabled[:0]
	for i := 0; i < btn; i++ {
		st.MwndBtnDisabled = append(st.MwndBtnDisabled, r.boolean())
	}
	p.MwndBtnTouchDisable = r.boolean()
	p.SkipDisable = r.boolean()
	p.CtrlDisable = r.boolean()
	p.NotStopSkipByClick = r.boolean()
	p.NotSkipMsgByClick = r.boolean()
	p.SkipUnreadMessage = r.boolean()
	p.ShortcutDisable = r.boolean()
	p.MsgBackOff = r.boolean()
	p.MsgBackDispOff = r.boolean()
	p.AutoModeFlag = r.boolean()
	p.AutoModeMojiWait = r.i32()
	p.AutoModeMinWait = r.i32()
	p.MsgSpeed = r.i32()
	p.MsgNowait = r.boolean()
	p.AsyncMsgMode = r.boolean()
	p.AsyncMsgModeOnce = r.boolean()
	p.MultiMsgMode = r.boolean()
	p.SkipTrigger = r.boolean()
	p.CursorDispOff = r.boolean()
	p.CursorMoveByKeyDisable = r.boolean()
	readKeyDisable256(r, &p.KeyDisable)
	p.MwndAnimeOnFlag = r.boolean()
	p.MwndAnimeOffFlag = r.boolean()
	p.MwndDispOffFlag = r.boolean()
	p.KoeDontStopOnFlag = r.boolean()
	p.KoeDontStopOffFlag = r.boolean()
	p.QuakeStopFlag = r.boolean()
	p.CgTableOff = r.boolean()
	p.BgmfadeFlag = r.boolean()
	p.DontSetSavePoint = r.boolean()
	p.IgnoreRFlag = r.boolean()
	p.WaitDisplayVsyncOffFlag = r.boolean()
	// 本世代不存在的字段按 Rust 留默认：font 全缺（-1/-1）、MouseHide -1、计数 0。
	p.FontBold = -1
	p.FontShadow = -1
	p.MsgBackDisable = false
	p.AutoModeMojiCnt = 0
	p.MouseCursorHideOnoff = -1
	p.MouseCursorHideTime = -1
	p.MsgBackSaveCntr = 0
	p.EmoteMouthStopFlag = false
}

// readShortLocalSettings 读 ShortElements 世代设置段（283 字节 + btnCount）。
func readShortLocalSettings(r *origReader, st *OriginalLocalState, opts OriginalLocalOptions) {
	p := &st.POD
	p.CurKoeNo = r.i32()
	p.CurChrNo = r.i32()
	p.CurReadFlagScnNo = r.i32()
	p.CurReadFlagFlagNo = r.i32()
	st.SaveTitle = r.str()
	p.CursorNo = 0
	p.SyscomMenuDisable = r.boolean()
	p.HideMwndDisable = r.boolean()
	p.MwndBtnDisableAll = false
	btn := opts.btnCount()
	st.MwndBtnDisabled = st.MwndBtnDisabled[:0]
	for i := 0; i < btn; i++ {
		st.MwndBtnDisabled = append(st.MwndBtnDisabled, r.boolean())
	}
	p.MwndBtnTouchDisable = r.boolean()
	p.SkipDisable = r.boolean()
	p.CtrlDisable = r.boolean()
	p.NotStopSkipByClick = r.boolean()
	p.NotSkipMsgByClick = r.boolean()
	p.SkipUnreadMessage = r.boolean()
	p.ShortcutDisable = r.boolean()
	p.MsgBackOff = false
	p.MsgBackDispOff = false
	p.AutoModeFlag = r.boolean()
	p.AutoModeMojiWait = -1
	p.AutoModeMinWait = -1
	p.MsgSpeed = r.i32()
	p.MsgNowait = r.boolean()
	p.AsyncMsgMode = r.boolean()
	p.AsyncMsgModeOnce = r.boolean()
	p.MultiMsgMode = false
	p.SkipTrigger = false
	p.CursorDispOff = r.boolean()
	p.CursorMoveByKeyDisable = r.boolean()
	readKeyDisable256(r, &p.KeyDisable)
	p.MwndAnimeOnFlag = r.boolean()
	p.MwndAnimeOffFlag = r.boolean()
	p.MwndDispOffFlag = r.boolean()
	p.KoeDontStopOnFlag = r.boolean()
	p.KoeDontStopOffFlag = r.boolean()
	p.QuakeStopFlag = r.boolean()
	p.CgTableOff = r.boolean()
	p.BgmfadeFlag = r.boolean()
	p.DontSetSavePoint = false
	p.IgnoreRFlag = false
	p.WaitDisplayVsyncOffFlag = false
	p.FontBold = -1
	p.FontShadow = -1
	p.MsgBackDisable = false
	p.AutoModeMojiCnt = 0
	p.MouseCursorHideOnoff = -1
	p.MouseCursorHideTime = -1
	p.MsgBackSaveCntr = 0
	p.EmoteMouthStopFlag = false
}

func saveEventFromRaw(raw RawIntEvent) OriginalSaveEvent {
	return OriginalSaveEvent{LoopType: raw.LoopType, Value: raw.Value, Raw: raw, HasRaw: true}
}

func readRawEventListInto(r *origReader, dsts []*OriginalSaveEvent) {
	for _, d := range dsts {
		*d = saveEventFromRaw(readRawIntEvent(r))
	}
}

// readEarlyObject 读 Early/Indexed 对象（整表 Raw 事件 + 无条件 button/weather）。
// indexed=true 时没有 decided 回调名两串，且 GAN work 后多跳 1 字节。
func readEarlyObject(r *origReader, depth int, indexed bool) OriginalObject {
	if depth > 64 {
		r.err = errOriginalSave
		return OriginalObject{}
	}
	var o OriginalObject
	o.Type = r.i32()
	o.WipeCopy = r.i32()
	o.WipeErase = r.i32()
	o.ClickDisable = r.i32()
	o.RectLeft = r.i32()
	o.RectTop = r.i32()
	o.RectRight = r.i32()
	o.RectBottom = r.i32()
	o.RectColor = r.i32()
	o.StrMojiSize = r.i32()
	o.StrSpaceX = r.i32()
	o.StrSpaceY = r.i32()
	o.StrCnt = r.i32()
	o.StrColor = r.i32()
	o.StrShadowColor = r.i32()
	o.StrFuchiColor = -1
	o.StrShadowMode = r.i32()
	o.NumberValue = r.i32()
	o.KetaMax = r.i32()
	o.DispZero = r.i32()
	o.DispSign = r.i32()
	o.TumeruSign = r.i32()
	o.Space = r.i32()
	// weather 对每种对象类型都落流（21×i32 + real bool + 3 pad）。
	for i := range o.Weather {
		o.Weather[i] = r.i32()
	}
	o.WeatherReal = r.boolean()
	r.skip(3)
	o.ThumbSaveNo = r.i32()
	o.MovieLoop = r.boolean()
	o.MovieAutoFree = r.boolean()
	o.MovieReal = r.boolean()
	o.MoviePause = r.boolean()
	{
		b := &OriginalObjectButton{}
		b.SysType = r.i32()
		b.SysTypeOpt = r.i32()
		b.ActionNo = r.i32()
		b.SeNo = r.i32()
		b.ButtonNo = r.i32()
		b.Element = r.element()
		if r.i32() != 0 {
			b.PushKeep = 1
		}
		b.State = r.i32()
		b.Mode = r.i32()
		b.CutNo = r.i32()
		b.UnknownA = r.i32()
		b.UnknownB = r.i32()
		b.DecidedActionZNo = r.i32()
		if r.i32() != 0 {
			b.AlphaTest = 1
		}
		b.Enabled = len(b.Element) > 0 // Early/Indexed：group 元素非空才启用
		o.Button = b
	}
	o.Disp = r.i32()
	o.PatNo = readRawIntEvent(r)
	o.Order = r.i32()
	o.Layer = r.i32()
	o.World = r.i32()
	o.ChildSortType = r.i32()
	readRawEventListInto(r, []*OriginalSaveEvent{
		&o.X, &o.Y, &o.Z, &o.CenterX, &o.CenterY, &o.CenterZ,
		&o.CenterRepX, &o.CenterRepY, &o.CenterRepZ,
		&o.ScaleX, &o.ScaleY, &o.ScaleZ, &o.RotateX, &o.RotateY, &o.RotateZ,
	})
	o.ClipUse = r.i32()
	readRawEventListInto(r, []*OriginalSaveEvent{&o.ClipLeft, &o.ClipTop, &o.ClipRight, &o.ClipBottom})
	o.SrcClipUse = r.i32()
	readRawEventListInto(r, []*OriginalSaveEvent{&o.SrcClipLeft, &o.SrcClipTop, &o.SrcClipRight, &o.SrcClipBottom})
	readRawEventListInto(r, []*OriginalSaveEvent{
		&o.Tr, &o.Mono, &o.Reverse, &o.Bright, &o.Dark,
		&o.ColorR, &o.ColorG, &o.ColorB, &o.ColorRate,
		&o.ColorAddR, &o.ColorAddG, &o.ColorAddB,
	})
	o.MaskNo = r.i32()
	o.TonecurveNo = r.i32()
	o.LightNo = r.i32()
	o.FogUse = r.i32()
	o.Culling = r.i32()
	o.AlphaTest = r.i32()
	o.AlphaBlend = r.i32()
	o.Blend = r.i32()
	o.Reserved = r.i32()
	o.XRep = readRawList(r)
	o.YRep = readRawList(r)
	o.ZRep = readRawList(r)
	o.TrRep = readRawList(r)
	o.F = readExtendInts(r)
	o.FileName = r.str()
	o.StringValue = r.str()
	if !indexed {
		o.DecidedScnName = r.str()
		o.DecidedCmdName = r.str()
	}
	o.FrameAction = readFrameAction(r)
	n := r.count(8)
	o.FrameActionCh = make([]OriginalFrameAction, 0, n)
	for i := 0; i < n; i++ {
		o.FrameActionCh = append(o.FrameActionCh, readFrameAction(r))
	}
	o.GanFile = r.str()
	gw := &OriginalGanWork{NowTime: r.i32(), AnmSetNo: r.i32(), NextAnmSetNo: r.i32()}
	gw.AnmStart = r.boolean()
	gw.AnmPause = r.boolean()
	gw.AnmLoop = r.boolean()
	gw.AnmReal = r.boolean()
	gw.NextAnmFlag = r.boolean()
	gw.NextAnmLoop = r.boolean()
	gw.NextAnmReal = r.boolean()
	o.GanWork = gw
	if indexed {
		r.skip(1) // 本世代 GAN work 按 20 字节结构体对齐（19 + 1 pad）
	}
	n = r.count(8)
	o.Children = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		o.Children = append(o.Children, readEarlyObject(r, depth+1, indexed))
	}
	return o
}

func readShortObject(r *origReader, depth int) OriginalObject {
	if depth > 64 {
		r.err = errOriginalSave
		return OriginalObject{}
	}
	var o OriginalObject
	o.Type = r.i32()
	o.WipeCopy = r.i32()
	o.WipeErase = r.i32()
	// Short 世代没有 ClickDisable。
	o.RectLeft = r.i32()
	o.RectTop = r.i32()
	o.RectRight = r.i32()
	o.RectBottom = r.i32()
	o.RectColor = r.i32()
	o.StrMojiSize = r.i32()
	o.StrSpaceX = r.i32()
	o.StrSpaceY = r.i32()
	o.StrCnt = r.i32()
	o.StrColor = r.i32()
	o.StrShadowColor = r.i32()
	o.StrFuchiColor = -1
	o.StrShadowMode = r.i32()
	o.NumberValue = r.i32()
	o.KetaMax = r.i32()
	o.DispZero = r.i32()
	o.DispSign = r.i32()
	o.TumeruSign = r.i32()
	o.SpaceMod = r.i32()
	o.Space = r.i32()
	if o.Type == 4 {
		r.err = errOriginalSave // Rust bail：weather 对象在 Short 世代不支持
		return o
	}
	r.skip(72) // weather 工作区占位（不支持的对象类型一律跳过）
	o.ThumbSaveNo = r.i32()
	o.MovieLoop = r.boolean()
	o.MovieAutoFree = r.boolean()
	o.MovieReal = r.boolean()
	o.MoviePause = r.boolean()
	{
		// Short button：无条件块，但没有 Element 数组与 AlphaTest 尾。
		b := &OriginalObjectButton{}
		b.SysType = r.i32()
		b.SysTypeOpt = r.i32()
		b.ActionNo = r.i32()
		b.SeNo = r.i32()
		b.ButtonNo = r.i32()
		b.GroupNo = r.i32()
		if r.i32() != 0 {
			b.PushKeep = 1
		}
		b.State = r.i32()
		b.Mode = r.i32()
		b.CutNo = r.i32()
		b.UnknownA = r.i32()
		b.UnknownB = r.i32()
		b.DecidedActionZNo = r.i32()
		b.Enabled = b.ActionNo >= 0 // Short：action_no>=0 才启用
		o.Button = b
	}
	o.Disp = r.i32()
	o.PatNo = readRawIntEvent(r)
	o.Order = r.i32()
	o.Layer = r.i32()
	o.World = r.i32()
	// Short 世代没有 ChildSortType。
	readRawEventListInto(r, []*OriginalSaveEvent{
		&o.X, &o.Y, &o.Z, &o.CenterX, &o.CenterY, &o.CenterZ,
		&o.CenterRepX, &o.CenterRepY, &o.CenterRepZ,
		&o.ScaleX, &o.ScaleY, &o.ScaleZ, &o.RotateX, &o.RotateY, &o.RotateZ,
	})
	o.ClipUse = r.i32()
	readRawEventListInto(r, []*OriginalSaveEvent{&o.ClipLeft, &o.ClipTop, &o.ClipRight, &o.ClipBottom})
	o.SrcClipUse = r.i32()
	// src clip 四项在本世代是标量 IntEvent::new(i32)，不是整表 Raw。
	o.SrcClipLeft = ZeroSaveEvent(r.i32())
	o.SrcClipTop = ZeroSaveEvent(r.i32())
	o.SrcClipRight = ZeroSaveEvent(r.i32())
	o.SrcClipBottom = ZeroSaveEvent(r.i32())
	readRawEventListInto(r, []*OriginalSaveEvent{
		&o.Tr, &o.Mono, &o.Reverse, &o.Bright, &o.Dark,
		&o.ColorR, &o.ColorG, &o.ColorB, &o.ColorRate,
		&o.ColorAddR, &o.ColorAddG, &o.ColorAddB,
	})
	o.LightNo = r.i32()
	o.Blend = r.i32()
	o.XRep = readRawList(r)
	o.YRep = readRawList(r)
	o.TrRep = readRawList(r)
	o.F = readExtendInts(r)
	o.FileName = r.str()
	o.StringValue = r.str()
	o.DecidedScnName = r.str()
	o.DecidedCmdName = r.str()
	o.FrameAction = readFrameAction(r)
	n := r.count(8)
	o.FrameActionCh = make([]OriginalFrameAction, 0, n)
	for i := 0; i < n; i++ {
		o.FrameActionCh = append(o.FrameActionCh, readFrameAction(r))
	}
	o.GanFile = r.str()
	// Short GAN work：now, start, pause, set_no, loop, real（交错顺序不同）。
	gw := &OriginalGanWork{NowTime: r.i32()}
	gw.AnmStart = r.boolean()
	gw.AnmPause = r.boolean()
	gw.AnmSetNo = r.i32()
	gw.AnmLoop = r.boolean()
	gw.AnmReal = r.boolean()
	o.GanWork = gw
	n = r.count(8)
	o.Children = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		o.Children = append(o.Children, readShortObject(r, depth+1))
	}
	return o
}

func readObjectForLayout(r *origReader, layout OriginalLocalLayout, depth int) OriginalObject {
	switch layout {
	case LayoutShort:
		return readShortObject(r, depth)
	case LayoutEarly:
		return readEarlyObject(r, depth, false)
	case LayoutIndexed:
		return readEarlyObject(r, depth, true)
	case LayoutLegacy:
		return readObject(r, true, depth)
	default:
		return readObject(r, false, depth)
	}
}

func readEarlyGlyph(r *origReader) OriginalGlyph {
	return OriginalGlyph{
		MojiType: r.i32(), Code: r.i32(), Size: r.i32(), MojiColorNo: r.i32(),
		ShadowColorNo: r.i32(), FuchiColorNo: -1, X: r.i32(), Y: r.i32(),
		Appeared: r.boolean(), Ruby: r.boolean(),
	}
}

func readEarlyGlyphs(r *origReader) []OriginalGlyph {
	n := r.count(30)
	out := make([]OriginalGlyph, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, readEarlyGlyph(r))
	}
	return out
}

// readEarlyMwndMessage 读 Early/Short 共用的消息页变体。
func readEarlyMwndMessage(r *origReader) OriginalMwndMessage {
	var m OriginalMwndMessage
	m.CntX = r.i32()
	m.CntY = r.i32()
	m.PosX = r.i32()
	m.PosY = r.i32()
	m.RepX = r.i32()
	m.RepY = r.i32()
	m.MojiSize = r.i32()
	m.SpaceX = r.i32()
	m.SpaceY = r.i32()
	m.MojiColor = r.i32()
	m.ShadowColor = r.i32()
	m.FuchiColor = -1
	m.RubySize = r.i32()
	m.RubySpace = r.i32()
	m.NameMojiSize = r.i32()
	m.NameNewline = r.i32()
	m.NameBracket = r.i32()
	m.TalkL = r.i32()
	m.TalkT = r.i32()
	m.TalkR = r.i32()
	m.TalkB = r.i32()
	m.CharaMojiColor = r.i32()
	m.CharaShadowColor = r.i32()
	m.CharaFuchiColor = -1
	m.IndentPos = r.i32()
	m.IndentMoji = r.u16()
	m.IndentCount = r.i32()
	m.CurMsgType = r.i32()
	m.CurMsgTypeDecided = r.boolean()
	m.LineHead = r.boolean()
	m.RubyStartX = r.i32()
	m.RubyStartY = r.i32()
	m.RubyStartReady = r.boolean()
	m.DispMojiCnt = r.i32()
	m.HideMojiCnt = r.i32()
	debugMsg := r.str()
	m.RubyPending = r.str()
	m.Glyphs = readEarlyGlyphs(r)
	if debugMsg != "" {
		m.MsgText = debugMsg
	} else {
		// Rust：debug 串为空时正文从 glyph code 单元重建（仅 moji_type=0 非 ruby）。
		units := make([]uint16, 0, len(m.Glyphs))
		for _, g := range m.Glyphs {
			if g.MojiType == 0 && !g.Ruby {
				units = append(units, uint16(g.Code))
			}
		}
		m.MsgText = string(utf16.Decode(units))
	}
	return m
}

func readEarlyMwndName(r *origReader) OriginalMwndName {
	var n OriginalMwndName
	n.TemplateNo = r.i32()
	n.PosX = r.i32()
	n.PosY = r.i32()
	n.Size = r.i32()
	n.SpaceX = r.i32()
	n.SpaceY = r.i32()
	n.Cnt = r.i32()
	n.Align = r.i32()
	n.Color = r.i32()
	n.ShadowColor = r.i32()
	n.FuchiColor = -1
	n.Text = r.str()
	for i := range n.Rect {
		n.Rect[i] = r.i32()
	}
	n.Glyphs = readEarlyGlyphs(r)
	return n
}

func readEarlyMwndSelection(r *origReader) OriginalMwndSelection {
	var s OriginalMwndSelection
	s.Template = r.i32()
	for i := 0; i < 9; i++ {
		s.Fields[i] = r.i32()
	}
	if cnt := r.i32(); cnt > 0 {
		s.DispItemCount = cnt
	}
	s.CancelEnable = r.boolean()
	n := r.count(20)
	s.Choices = make([]OriginalMwndSelectionChoice, 0, n)
	for i := 0; i < n; i++ {
		c := OriginalMwndSelectionChoice{Kind: r.i32(), PosX: r.i32(), PosY: r.i32()}
		c.Text = r.str()
		c.SizeX = r.i32()
		c.SizeY = r.i32()
		c.Glyphs = readEarlyGlyphs(r)
		s.Choices = append(s.Choices, c)
	}
	return s
}

// readMwndWakuForLayout 按世代读 waku：Short 没有文件名字符串且对象用短变体；
// 其余世代与 Current 同构、对象按世代分发。
func readMwndWakuForLayout(r *origReader, layout OriginalLocalLayout) OriginalMwndWaku {
	if layout == LayoutShort {
		var wk OriginalMwndWaku
		wk.TemplateNo = r.i32()
		for i := range wk.Margin {
			wk.Margin[i] = r.i32()
		}
		copy(wk.ColorBGRA[:], r.take(4))
		wk.FilterConfigColor = r.boolean()
		wk.FilterConfigTr = r.boolean()
		r.skip(2)
		wk.KeyTemplateNo = r.i32()
		wk.KeyMode = r.i32()
		wk.KeyX = r.i32()
		wk.KeyY = r.i32()
		jump, n := r.fixedBegin(1)
		wk.Faces = make([]OriginalObject, 0, n)
		for i := 0; i < n; i++ {
			wk.Faces = append(wk.Faces, readShortObject(r, 0))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		wk.Objects = make([]OriginalObject, 0, n)
		for i := 0; i < n; i++ {
			wk.Objects = append(wk.Objects, readShortObject(r, 0))
		}
		r.finishFixed(jump)
		return wk
	}
	var wk OriginalMwndWaku
	wk.TemplateNo = r.i32()
	wk.WakuFile = r.str()
	wk.FilterFile = r.str()
	for i := range wk.Margin {
		wk.Margin[i] = r.i32()
	}
	copy(wk.ColorBGRA[:], r.take(4))
	wk.FilterConfigColor = r.boolean()
	wk.FilterConfigTr = r.boolean()
	r.skip(2)
	wk.KeyTemplateNo = r.i32()
	wk.KeyMode = r.i32()
	wk.KeyX = r.i32()
	wk.KeyY = r.i32()
	jump, n := r.fixedBegin(1)
	wk.Faces = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		wk.Faces = append(wk.Faces, readObjectForLayout(r, layout, 0))
	}
	r.finishFixed(jump)
	jump, n = r.fixedBegin(1)
	wk.Objects = make([]OriginalObject, 0, n)
	for i := 0; i < n; i++ {
		wk.Objects = append(wk.Objects, readObjectForLayout(r, layout, 0))
	}
	r.finishFixed(jump)
	return wk
}

// readEarlyMwnd 读 Early/Indexed 的窗口（头与 Current 同序，子记录走早期变体）。
func readEarlyMwnd(r *origReader, layout OriginalLocalLayout) OriginalMwnd {
	var m OriginalMwnd
	m.Order = r.i32()
	m.Layer = r.i32()
	m.World = r.i32()
	m.NovelMode = r.i32()
	m.MwndExtendType = r.i32()
	m.WindowX = r.i32()
	m.WindowY = r.i32()
	m.WindowW = r.i32()
	m.WindowH = r.i32()
	m.MsgX = r.i32()
	m.MsgY = r.i32()
	m.MarginL = r.i32()
	m.MarginT = r.i32()
	m.MarginR = r.i32()
	m.MarginB = r.i32()
	m.CntX = r.i32()
	m.CntY = r.i32()
	m.NameDispMode = r.i32()
	m.NameBracket = r.i32()
	m.NameExtendType = r.i32()
	m.NameWindowAlign = r.i32()
	m.NameWindowPosX = r.i32()
	m.NameWindowPosY = r.i32()
	m.NameWindowSizeX = r.i32()
	m.NameWindowSizeY = r.i32()
	for i := range m.NameWindowRect {
		m.NameWindowRect[i] = r.i32()
	}
	m.NameMessagePosX = r.i32()
	m.NameMessagePosY = r.i32()
	m.NameMessagePosRepX = r.i32()
	m.NameMessagePosRepY = r.i32()
	for i := range m.NameMessageMargin {
		m.NameMessageMargin[i] = r.i32()
	}
	m.OverflowCheckSize = r.i32()
	m.FaceHideName = r.i32()
	m.OpenAnimeType = r.i32()
	m.OpenAnimeTime = r.i32()
	m.CloseAnimeType = r.i32()
	m.CloseAnimeTime = r.i32()
	m.Time = r.i32()
	m.MsgBlockStarted = r.boolean()
	m.AutoProcReady = r.boolean()
	m.WindowAppear = r.boolean()
	m.NameAppear = r.boolean()
	m.ClearReady = r.boolean()
	m.AutoModeEndMojiCnt = r.i32()
	m.TargetMsgNo = r.i32()
	m.SlideMsg = r.boolean()
	m.SlideTime = r.i32()
	m.KoeNo = r.i32()
	m.KoePlayFlag = r.boolean()
	m.OpenAnimeType2 = r.i32()
	m.OpenAnimeTime2 = r.i32()
	m.OpenAnimeStartTime = r.i32()
	m.CloseAnimeType2 = r.i32()
	m.CloseAnimeTime2 = r.i32()
	m.CloseAnimeStartTime = r.i32()
	n := r.count(4)
	m.Messages = make([]OriginalMwndMessage, 0, n)
	for i := 0; i < n; i++ {
		m.Messages = append(m.Messages, readEarlyMwndMessage(r))
	}
	m.Waku = readMwndWakuForLayout(r, layout)
	m.Name = readEarlyMwndName(r)
	m.NameWaku = readMwndWakuForLayout(r, layout)
	m.Selection = readEarlyMwndSelection(r)
	return m
}

// readShortMwnd 读 Short 世代窗口：头里没有 NameWindowAlign/FaceHideName/AutoProcReady。
func readShortMwnd(r *origReader) OriginalMwnd {
	var m OriginalMwnd
	m.Order = r.i32()
	m.Layer = r.i32()
	m.World = r.i32()
	m.NovelMode = r.i32()
	m.MwndExtendType = r.i32()
	m.WindowX = r.i32()
	m.WindowY = r.i32()
	m.WindowW = r.i32()
	m.WindowH = r.i32()
	m.MsgX = r.i32()
	m.MsgY = r.i32()
	m.MarginL = r.i32()
	m.MarginT = r.i32()
	m.MarginR = r.i32()
	m.MarginB = r.i32()
	// Short 的 38 槽 param 块没有 cnt_x/cnt_y（它们只来自消息页，见 §9.5）；
	// 旧实现多读这两个 i32 会让后续字段整体错位。
	m.NameDispMode = r.i32()
	m.NameBracket = r.i32()
	m.NameExtendType = r.i32()
	m.NameWindowPosX = r.i32()
	m.NameWindowPosY = r.i32()
	m.NameWindowSizeX = r.i32()
	m.NameWindowSizeY = r.i32()
	for i := range m.NameWindowRect {
		m.NameWindowRect[i] = r.i32()
	}
	m.NameMessagePosX = r.i32()
	m.NameMessagePosY = r.i32()
	for i := range m.NameMessageMargin {
		m.NameMessageMargin[i] = r.i32()
	}
	m.OverflowCheckSize = r.i32()
	m.OpenAnimeType = r.i32()
	m.OpenAnimeTime = r.i32()
	m.CloseAnimeType = r.i32()
	m.CloseAnimeTime = r.i32()
	m.Time = r.i32()
	m.MsgBlockStarted = r.boolean()
	m.WindowAppear = r.boolean()
	m.NameAppear = r.boolean()
	m.ClearReady = r.boolean()
	m.AutoModeEndMojiCnt = r.i32()
	m.TargetMsgNo = r.i32()
	m.SlideMsg = r.boolean()
	m.SlideTime = r.i32()
	m.KoeNo = r.i32()
	m.KoePlayFlag = r.boolean()
	m.OpenAnimeType2 = r.i32()
	m.OpenAnimeTime2 = r.i32()
	m.OpenAnimeStartTime = r.i32()
	m.CloseAnimeType2 = r.i32()
	m.CloseAnimeTime2 = r.i32()
	m.CloseAnimeStartTime = r.i32()
	n := r.count(4)
	m.Messages = make([]OriginalMwndMessage, 0, n)
	for i := 0; i < n; i++ {
		m.Messages = append(m.Messages, readEarlyMwndMessage(r))
	}
	// Short 的窗口 param 块没有 cnt/pos/margin，这些值只存在于消息页；
	// 按 TargetMsgNo 取活动页回填（Rust read_short_mwnd 同语义）。
	if len(m.Messages) > 0 {
		ai := int(m.TargetMsgNo)
		if ai < 0 || ai >= len(m.Messages) {
			ai = len(m.Messages) - 1
		}
		page := m.Messages[ai]
		m.CntX, m.CntY = page.CntX, page.CntY
		m.MsgX, m.MsgY = page.PosX, page.PosY
		m.MarginL, m.MarginT, m.MarginR, m.MarginB = page.TalkL, page.TalkT, page.TalkR, page.TalkB
	}
	m.Waku = readMwndWakuForLayout(r, LayoutShort)
	m.Name = readEarlyMwndName(r)
	m.NameWaku = readMwndWakuForLayout(r, LayoutShort)
	m.Selection = readEarlyMwndSelection(r)
	return m
}

func readWorldForLayout(r *origReader, layout OriginalLocalLayout) OriginalWorld {
	var wd OriginalWorld
	if layout == LayoutShort {
		wd.Mode = r.i32()
		wd.EyeX = DefaultRawEvent(r.i32())
		wd.EyeY = DefaultRawEvent(r.i32())
		wd.EyeZ = DefaultRawEvent(r.i32())
		wd.PintX = DefaultRawEvent(r.i32())
		wd.PintY = DefaultRawEvent(r.i32())
		wd.PintZ = DefaultRawEvent(r.i32())
		wd.UpX = DefaultRawEvent(r.i32())
		wd.UpY = DefaultRawEvent(r.i32())
		wd.UpZ = DefaultRawEvent(r.i32())
		wd.ViewAngle = r.i32()
		wd.Mono = r.i32()
		return wd
	}
	if layout.usesEarlyRecords() {
		wd.Mode = r.i32()
		wd.EyeX = readRawIntEvent(r)
		wd.EyeY = readRawIntEvent(r)
		wd.EyeZ = readRawIntEvent(r)
		wd.PintX = readRawIntEvent(r)
		wd.PintY = readRawIntEvent(r)
		wd.PintZ = readRawIntEvent(r)
		wd.UpX = readRawIntEvent(r)
		wd.UpY = readRawIntEvent(r)
		wd.UpZ = readRawIntEvent(r)
		wd.ViewAngle = r.i32()
		wd.Mono = r.i32()
		r.skip(20) // 旧 world POD 尾部多一个 camera-eye XZ 事件占位
		return wd
	}
	return readWorld(r)
}

func readShortEffect(r *origReader) OriginalEffect {
	var e OriginalEffect
	e.X = readRawIntEvent(r)
	e.Y = readRawIntEvent(r)
	e.Z = readRawIntEvent(r)
	e.Mono = readRawIntEvent(r)
	e.Reverse = readRawIntEvent(r)
	e.Bright = readRawIntEvent(r)
	e.Dark = readRawIntEvent(r)
	e.ColorR = readRawIntEvent(r)
	e.ColorG = readRawIntEvent(r)
	e.ColorB = readRawIntEvent(r)
	e.ColorRate = readRawIntEvent(r)
	e.ColorAddR = readRawIntEvent(r)
	e.ColorAddG = readRawIntEvent(r)
	e.ColorAddB = readRawIntEvent(r)
	e.BeginOrder = r.i32()
	e.EndOrder = r.i32()
	e.BeginLayer = r.i32()
	e.EndLayer = r.i32()
	return e
}

func readEffectForLayout(r *origReader, layout OriginalLocalLayout) OriginalEffect {
	if layout == LayoutShort {
		return readShortEffect(r)
	}
	return readEffect(r)
}

func readEarlyBtnSelect(r *origReader) OriginalBtnSelect {
	var b OriginalBtnSelect
	b.TemplateNo = r.i32()
	for i := range b.Param {
		if i == 19 {
			b.Param[i] = -1 // 第 20 项不落流（Rust 同样跳过读、填 -1）
			continue
		}
		b.Param[i] = r.i32()
	}
	b.AppearFlag = r.boolean()
	b.ProcessingFlag0 = r.boolean()
	b.ProcessingFlag1 = r.boolean()
	b.ProcessingFlag2 = r.boolean()
	b.CancelEnable = r.boolean()
	b.CaptureFlag = r.boolean()
	b.SelStartCallScn = r.str()
	b.SelStartCallZNo = r.i32()
	n := r.count(8)
	b.Choices = make([]OriginalBtnSelectChoice, 0, n)
	for i := 0; i < n; i++ {
		c := OriginalBtnSelectChoice{}
		c.ItemTemplateNo = r.i32()
		c.BaseFile = r.str()
		c.FilterFile = r.str()
		c.Text = r.str()
		c.ItemType = r.i32()
		c.Color = r.i32()
		c.RelativeX = r.i32()
		c.RelativeY = r.i32()
		c.Glyphs = readEarlyGlyphs(r)
		b.Choices = append(b.Choices, c)
	}
	return b
}

func readShortBtnSelect(r *origReader) OriginalBtnSelect {
	var b OriginalBtnSelect
	b.TemplateNo = r.i32()
	r.skip(26 * 4)
	b.AppearFlag = r.boolean()
	b.ProcessingFlag0 = r.boolean()
	b.ProcessingFlag1 = r.boolean()
	if cnt := r.i32(); cnt != 0 {
		r.err = errOriginalSave // 活跃的 short 选择保存 Rust 也不支持
	}
	return b
}

func readShortGroup(r *origReader) OriginalGroup {
	var g OriginalGroup
	g.Order = r.i32()
	g.Layer = r.i32()
	g.CancelSeNo = r.i32()
	g.DecidedButtonNo = r.i32()
	g.Started = r.boolean()
	g.WaitFlag = r.boolean()
	g.CancelFlag = r.boolean()
	r.skip(1)
	return g
}

// readStageForLayout 按世代读 stage；Early/Short 的 worlds 在 stage 之前由
// 全局列表给出（调用方填），这里不读。
func readStageForLayout(r *origReader, layout OriginalLocalLayout, opts OriginalLocalOptions) OriginalStageState {
	switch layout {
	case LayoutShort:
		var st OriginalStageState
		jump, n := r.fixedBegin(1)
		st.Groups = make([]OriginalGroup, 0, n)
		for i := 0; i < n; i++ {
			st.Groups = append(st.Groups, readShortGroup(r))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		st.Objects = make([]OriginalObject, 0, n)
		for slot := 0; slot < n; slot++ {
			if opts.ObjectSlotSaved != nil && !opts.ObjectSlotSaved(slot) {
				st.Objects = append(st.Objects, OriginalObject{})
				continue
			}
			st.Objects = append(st.Objects, readShortObject(r, 0))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		st.Mwnds = make([]OriginalMwnd, 0, n)
		for i := 0; i < n; i++ {
			st.Mwnds = append(st.Mwnds, readShortMwnd(r))
		}
		r.finishFixed(jump)
		st.BtnSelect = readShortBtnSelect(r)
		jump, n = r.fixedBegin(1)
		st.Effects = make([]OriginalEffect, 0, n)
		for i := 0; i < n; i++ {
			st.Effects = append(st.Effects, readShortEffect(r))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		st.Quakes = make([]OriginalQuake, 0, n)
		for i := 0; i < n; i++ {
			st.Quakes = append(st.Quakes, readQuake(r))
		}
		r.finishFixed(jump)
		return st
	case LayoutEarly, LayoutIndexed:
		var st OriginalStageState
		jump, n := r.fixedBegin(1)
		st.Groups = make([]OriginalGroup, 0, n)
		for i := 0; i < n; i++ {
			st.Groups = append(st.Groups, readGroup(r))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		st.Objects = make([]OriginalObject, 0, n)
		for i := 0; i < n; i++ {
			st.Objects = append(st.Objects, readObjectForLayout(r, layout, 0))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		st.Mwnds = make([]OriginalMwnd, 0, n)
		for i := 0; i < n; i++ {
			st.Mwnds = append(st.Mwnds, readEarlyMwnd(r, layout))
		}
		r.finishFixed(jump)
		st.BtnSelect = readEarlyBtnSelect(r)
		jump, n = r.fixedBegin(1)
		st.Effects = make([]OriginalEffect, 0, n)
		for i := 0; i < n; i++ {
			st.Effects = append(st.Effects, readEffect(r))
		}
		r.finishFixed(jump)
		jump, n = r.fixedBegin(1)
		st.Quakes = make([]OriginalQuake, 0, n)
		for i := 0; i < n; i++ {
			st.Quakes = append(st.Quakes, readQuake(r))
		}
		r.finishFixed(jump)
		return st
	default:
		return readStage(r, layout == LayoutLegacy, opts)
	}
}

func readScreenForLayout(r *origReader, layout OriginalLocalLayout) OriginalScreen {
	var s OriginalScreen
	jump, n := r.fixedBegin(1)
	s.Effects = make([]OriginalEffect, 0, n)
	for i := 0; i < n; i++ {
		s.Effects = append(s.Effects, readEffectForLayout(r, layout))
	}
	r.finishFixed(jump)
	s.ShakeNo = r.i32()
	s.ShakeCurTime = r.i32()
	s.ShakeCurX = r.i32()
	s.ShakeCurY = r.i32()
	jump, n = r.fixedBegin(1)
	s.Quakes = make([]OriginalQuake, 0, n)
	for i := 0; i < n; i++ {
		s.Quakes = append(s.Quakes, readQuake(r))
	}
	r.finishFixed(jump)
	return s
}

func readShortPcmch(r *origReader) OriginalPcmch {
	var c OriginalPcmch
	c.PcmName = r.str()
	c.KoeNo = r.i32()
	c.SeNo = r.i32()
	c.VolumeType = r.i32()
	c.CharaNo = r.i32()
	c.Volume = r.i32()
	c.Loop = r.boolean()
	c.BgmFadeTarget = r.boolean()
	c.BgmFade2Target = r.boolean()
	c.BgmFadeSource = r.boolean()
	return c
}

func readSoundForLayout(r *origReader, layout OriginalLocalLayout) OriginalSound {
	if layout != LayoutShort {
		return readSound(r)
	}
	var s OriginalSound
	s.BgmName = r.str()
	s.BgmVolume = r.i32()
	s.BgmLoop = r.boolean()
	s.KoeVolume = r.i32()
	s.PcmVolume = r.i32()
	jump, n := r.fixedBegin(1)
	s.Pcmch = make([]OriginalPcmch, 0, n)
	for i := 0; i < n; i++ {
		s.Pcmch = append(s.Pcmch, readShortPcmch(r))
	}
	r.finishFixed(jump)
	s.SeVolume = r.i32()
	s.MovFileName = r.str()
	return s
}

// readMsgBackForLayout 读 Early/Short 的 backlog：没有 tid/check 尾，位置计数
// 是单字节 bool 形态的 NewMsg。Short 只有一个名字串（DispName 复用原文名）。
func readMsgBackForLayout(r *origReader, layout OriginalLocalLayout) OriginalMsgBack {
	short := layout == LayoutShort
	minBytes := 45
	if short {
		minBytes = 41
	}
	n := r.count(minBytes)
	out := OriginalMsgBack{Entries: make([]OriginalMsgBackEntry, 0, n)}
	for i := 0; i < n; i++ {
		var e OriginalMsgBackEntry
		e.PctFlag = r.boolean()
		e.MsgStr = r.str()
		e.OriginalName = r.str()
		if short {
			e.DispName = e.OriginalName
		} else {
			e.DispName = r.str()
		}
		e.PctPosX = r.i32()
		e.PctPosY = r.i32()
		e.KoeNoList = readExtendInts(r)
		e.ChrNoList = readExtendInts(r)
		e.KoePlayNo = r.i32()
		e.DebugMsg = r.str()
		e.ScnNo = r.i32()
		e.LineNo = r.i32()
		out.Entries = append(out.Entries, e)
	}
	if v := r.i32(); v > 0 {
		out.StartPos = v
	}
	if v := r.i32(); v > 0 {
		out.LastPos = v
	}
	if v := r.i32(); v > 0 {
		out.InsertPos = v
	}
	out.NewMsg = r.boolean()
	return out
}

// readCallFrameForLayout 读调用帧；Indexed/Short 的返回位置是 12 字节 blob。
func readCallFrameForLayout(r *origReader, layout OriginalLocalLayout, opts OriginalLocalOptions) OriginalCallFrame {
	if !layout.isIndexedLayout() {
		return readCallFrame(r)
	}
	var f OriginalCallFrame
	f.IntArgs = readExtendInts(r)
	f.StrArgs = readExtendStrs(r)
	n := r.count(8)
	f.UserProps = make([]OriginalCallProp, 0, n)
	for i := 0; i < n; i++ {
		f.UserProps = append(f.UserProps, readCallProp(r))
	}
	f.CallType = r.i32()
	f.RetForm = r.i32()
	blob := r.lenBytes()
	if r.err == nil && len(blob) != 12 {
		r.err = errOriginalSave
		return f
	}
	sub := &origReader{data: blob}
	f.ReturnSceneNo = sub.i32()
	f.ReturnSceneName = origSceneNameByNo(opts, f.ReturnSceneNo)
	f.ReturnLineNo = sub.i32()
	if pc := sub.i32(); pc > 0 {
		f.ReturnPC = pc
	}
	return f
}

// --- 本地流整体读写 ----------------------------------------------------------

// ReadOriginalLocalStream 解析本地流（Current/Legacy/Early/Indexed/ShortElements
// 五世代按 Rust parse_original_local_stream 的探测顺序读；写入仍恒 Current）。
// btnCount/flag 提示见 OriginalLocalOptions。
func ReadOriginalLocalStream(data []byte, opts OriginalLocalOptions) (*OriginalLocalState, error) {
	btnCount := opts.btnCount()
	st := &OriginalLocalState{}
	// Rust probes the numbered layouts first, then the named layouts.
	indexedLayout, isIndexed := probeIndexedLocalLayout(data, btnCount)
	var r *origReader
	var legacy bool
	if isIndexed {
		st.Layout = indexedLayout
		r = newLayoutReader(data, indexedLayout)
		st.SceneNo = r.i32()
		st.SceneName = origSceneNameByNo(opts, st.SceneNo)
		st.LineNo = r.i32()
		st.PC = r.i32()
		st.ProcFirst = readProcRecord(r, 0)
		rest := r.count(8)
		st.ProcRest = make([]OriginalProcRecord, 0, rest)
		for i := 0; i < rest; i++ {
			st.ProcRest = append(st.ProcRest, readProcRecord(r, 0))
		}
		st.CurMwnd = r.element()
		st.CurSelMwnd = r.element()
		st.LastMwnd = r.element()
		if indexedLayout == LayoutShort {
			readShortLocalSettings(r, st, opts)
		} else {
			readIndexedLocalSettings(r, st, opts)
		}
		if r.err != nil {
			return nil, r.err
		}
	} else {
		r = &origReader{data: data}
		st.SceneName = r.str()
		st.LineNo = r.i32()
		st.PC = r.i32()
		st.ProcFirst = readProcRecord(r, 0)
		rest := r.count(8)
		st.ProcRest = make([]OriginalProcRecord, 0, rest)
		for i := 0; i < rest; i++ {
			st.ProcRest = append(st.ProcRest, readProcRecord(r, 0))
		}
		st.CurMwnd = r.element()
		st.CurSelMwnd = r.element()
		st.LastMwnd = r.element()
		st.SaveTitle = r.str()

		// Early 探测（Rust 在全消息串之前做）：按钮后接 POD332 且无全消息串。
		if r.pos+btnCount <= len(data) && checkLocalLayoutAt(data, r.pos+btnCount, true, 332) {
			st.Layout = LayoutEarly
			r.layout = LayoutEarly
			st.MwndBtnDisabled = make([]bool, 0, btnCount)
			for i := 0; i < btnCount; i++ {
				st.MwndBtnDisabled = append(st.MwndBtnDisabled, r.boolean())
			}
			if r.err != nil {
				return nil, r.err
			}
			st.POD = readEarlyPOD(r)
		} else {
			st.SaveFullMessage = r.str()
			st.MwndBtnDisabled = make([]bool, 0, btnCount)
			for i := 0; i < btnCount; i++ {
				st.MwndBtnDisabled = append(st.MwndBtnDisabled, r.boolean())
			}
			if r.err != nil {
				return nil, r.err
			}

			// 世代探测（Rust detect_local_layout 同序：Current 先）。
			switch {
			case checkLocalLayoutAt(data, r.pos, false, 356):
				st.Layout = LayoutCurrent
			case checkLocalLayoutAt(data, r.pos, true, 344):
				st.Layout = LayoutLegacy
			default:
				return nil, fmt.Errorf("%w: unsupported or corrupt local save layout at byte %d", errOriginalSave, r.pos)
			}
			legacy = st.Layout == LayoutLegacy
			r.layout = st.Layout
			if !legacy {
				st.FontName = r.str()
			}
			st.POD = readPOD(r, !legacy)
		}
	}

	nInt := r.count(4)
	st.IntStack = make([]int32, 0, nInt)
	for i := 0; i < nInt; i++ {
		st.IntStack = append(st.IntStack, r.i32())
	}
	nStr := r.count(4)
	st.StrStack = make([]string, 0, nStr)
	for i := 0; i < nStr; i++ {
		st.StrStack = append(st.StrStack, r.str())
	}
	nEp := r.count(4)
	st.ElementPoints = make([]int32, 0, nEp)
	for i := 0; i < nEp; i++ {
		st.ElementPoints = append(st.ElementPoints, r.i32())
	}

	st.LocalRealTime = r.i32()
	st.LocalGameTime = r.i32()
	st.LocalWipeTime = r.i32()
	st.SyscomMenu = readSyscomMenu(r)

	if st.Layout != LayoutShort {
		st.Fog = OriginalFog{Name: r.str(), XEvent: readRawIntEvent(r), Near: r.i32(), Far: r.i32()}
	}

	st.FlagA = r.fixedInts()
	st.FlagB = r.fixedInts()
	st.FlagC = r.fixedInts()
	st.FlagD = r.fixedInts()
	st.FlagE = r.fixedInts()
	st.FlagF = r.fixedInts()
	if st.Layout != LayoutShort {
		st.FlagX = r.fixedInts()
	}
	st.StrS = r.fixedStrs()
	st.FlagH = readExtendInts(r)
	st.FlagI = readExtendInts(r)
	st.FlagJ = readExtendInts(r)
	st.NamaeLocal = r.fixedStrs()

	// inc props（固定列表）
	jump, n := r.fixedBegin(1)
	st.IncProps = make([]OriginalProp, 0, n)
	for i := 0; i < n; i++ {
		st.IncProps = append(st.IncProps, readProp(r, 0))
	}
	r.finishFixed(jump)

	// current-scene prop lists（Indexed/Short 世代是"固定列表的固定列表"，按下标对应场景）
	if st.Layout.isIndexedLayout() {
		jump, nScenes := r.fixedBegin(1)
		st.SceneProps = make([]OriginalScenePropList, 0, nScenes)
		for si := 0; si < nScenes; si++ {
			jump2, n := r.fixedBegin(1)
			props := make([]OriginalProp, 0, n)
			for j := 0; j < n; j++ {
				props = append(props, readProp(r, 0))
			}
			r.finishFixed(jump2)
			st.SceneProps = append(st.SceneProps, OriginalScenePropList{
				SceneName: origSceneNameByNo(opts, int32(si)),
				SceneNo:   int32(si),
				Props:     props,
			})
		}
		r.finishFixed(jump)
	} else {
		sceneCnt := r.count(4)
		st.SceneProps = make([]OriginalScenePropList, 0, sceneCnt)
		for i := 0; i < sceneCnt; i++ {
			name := r.str()
			jump, n := r.fixedBegin(1)
			props := make([]OriginalProp, 0, n)
			for j := 0; j < n; j++ {
				props = append(props, readProp(r, 0))
			}
			r.finishFixed(jump)
			st.SceneProps = append(st.SceneProps, OriginalScenePropList{SceneName: name, SceneNo: -1, Props: props})
		}
	}

	// counters（固定列表）
	jump, n = r.fixedBegin(1)
	st.Counters = make([]OriginalCounter, 0, n)
	for i := 0; i < n; i++ {
		st.Counters = append(st.Counters, readCounter(r))
	}
	r.finishFixed(jump)

	st.FrameAction = readFrameAction(r)

	jump, n = r.fixedBegin(1)
	st.FrameActionCh = make([]OriginalFrameAction, 0, n)
	for i := 0; i < n; i++ {
		st.FrameActionCh = append(st.FrameActionCh, readFrameAction(r))
	}
	r.finishFixed(jump)

	// g00buf 名字（固定列表，每项一个字符串）
	jump, n = r.fixedBegin(4)
	st.G00BufNames = make([]string, 0, n)
	for i := 0; i < n; i++ {
		st.G00BufNames = append(st.G00BufNames, r.str())
	}
	r.finishFixed(jump)

	// masks（固定列表；Short 世代没有 mask 列表）
	if st.Layout != LayoutShort {
		jump, n = r.fixedBegin(1)
		st.Masks = make([]OriginalMask, 0, n)
		for i := 0; i < n; i++ {
			st.Masks = append(st.Masks, OriginalMask{XEvent: readRawIntEvent(r), YEvent: readRawIntEvent(r), Name: r.str()})
		}
		r.finishFixed(jump)
	}

	// 早期世代在两个 stage 之前有一份全局 world 列表，两 stage 共用同一份。
	var globalWorlds []OriginalWorld
	if st.Layout.usesEarlyRecords() {
		jump, n = r.fixedBegin(1)
		globalWorlds = make([]OriginalWorld, 0, n)
		for i := 0; i < n; i++ {
			globalWorlds = append(globalWorlds, readWorldForLayout(r, st.Layout))
		}
		r.finishFixed(jump)
	}
	for i := range st.Stages {
		st.Stages[i] = readStageForLayout(r, st.Layout, opts)
	}
	if st.Layout.usesEarlyRecords() {
		st.Stages[0].Worlds = append([]OriginalWorld(nil), globalWorlds...)
		st.Stages[1].Worlds = append([]OriginalWorld(nil), globalWorlds...)
	}
	st.Screen = readScreenForLayout(r, st.Layout)
	st.Sound = readSoundForLayout(r, st.Layout)

	jump, n = r.fixedBegin(1)
	st.PcmEvents = make([]OriginalPcmEvent, 0, n)
	for i := 0; i < n; i++ {
		st.PcmEvents = append(st.PcmEvents, readPcmEvent(r))
	}
	r.finishFixed(jump)

	jump, n = r.fixedBegin(1)
	st.Editboxes = make([]OriginalEditBox, 0, n)
	for i := 0; i < n; i++ {
		st.Editboxes = append(st.Editboxes, readEditBox(r))
	}
	r.finishFixed(jump)

	// 扁平调用栈（普通计数，不是固定列表）
	calls := r.count(4)
	st.CallStack = make([]OriginalCallFrame, 0, calls)
	for i := 0; i < calls; i++ {
		st.CallStack = append(st.CallStack, readCallFrameForLayout(r, st.Layout, opts))
	}
	if st.Layout == LayoutShort {
		// Short 世代把 ret_form 写在 callee 帧上：左移一帧归位，末帧恒 FM_VOID(0)。
		for i := 1; i < len(st.CallStack); i++ {
			st.CallStack[i-1].RetForm = st.CallStack[i].RetForm
		}
		if len(st.CallStack) > 0 {
			st.CallStack[len(st.CallStack)-1].RetForm = 0
		}
	}

	// msgback（Legacy 时由尾部结构探测 check 字节）
	switch {
	case legacy:
		st.MsgBack = readLegacyMsgBack(r)
	case st.Layout.usesEarlyRecords():
		st.MsgBack = readMsgBackForLayout(r, st.Layout)
	default:
		st.MsgBack = readMsgBackRecords(r, true)
	}

	if st.Layout == LayoutShort {
		// 最老世代的流到 backlog 为止，后面的选存快照尾不存在。
		if r.pos != len(data) {
			r.err = errOriginalSave
		}
	} else {
		st.SelSaveStock = r.lenBytes()
		innerCnt := r.count(4)
		st.InnerStreams = make([][]byte, 0, innerCnt)
		for i := 0; i < innerCnt; i++ {
			st.InnerStreams = append(st.InnerStreams, r.lenBytes())
		}
		if st.Layout.isIndexedLayout() {
			// Indexed 世代的 SelSaveIDs 不落流（Rust sel_save_cnt=0 分支）。
		} else {
			idCnt := r.count(14)
			st.SelSaveIDs = make([][7]uint16, 0, idCnt)
			for i := 0; i < idCnt; i++ {
				st.SelSaveIDs = append(st.SelSaveIDs, r.tid())
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return st, nil
}

// readLegacyMsgBack 处理 Legacy 世代：check 字节存在与否由快照尾结构决定。
// 成功时 reader 停在快照尾之前（外层继续读 stock/inner/ids）。
func readLegacyMsgBack(r *origReader) OriginalMsgBack {
	start := r.pos
	for _, checkFlag := range []bool{true, false} {
		probe := &origReader{data: r.data, pos: start}
		mb := readMsgBackRecords(probe, checkFlag)
		if probe.err != nil {
			continue
		}
		tail := &origReader{data: r.data, pos: probe.pos}
		if probeSnapshotTail(tail) {
			r.pos = probe.pos
			return mb
		}
	}
	r.err = errOriginalSave
	return OriginalMsgBack{}
}

// BuildOriginalLocalStream 按 Current 世代写出本地流（与
// build_original_local_stream 逐字段同序）。POD 恒 356、字体名串、
// msgback check 字节恒写。Legacy 读入的 GanWork 不写（写入恒 Current）。
func BuildOriginalLocalStream(state *OriginalLocalState) []byte {
	var w origStreamWriter
	w.str(state.SceneName)
	w.i32(state.LineNo)
	w.i32(state.PC)
	writeProcRecord(&w, state.ProcFirst)
	w.extendItems(len(state.ProcRest), func(w *origStreamWriter, i int) { writeProcRecord(w, state.ProcRest[i]) })
	w.element(state.CurMwnd)
	w.element(state.CurSelMwnd)
	w.element(state.LastMwnd)
	w.str(state.SaveTitle)
	w.str(state.SaveFullMessage)
	for _, b := range state.MwndBtnDisabled {
		w.boolean(b)
	}
	w.str(state.FontName)
	writePOD(&w, state.POD)

	w.extendInts(state.IntStack)
	w.extendStrs(state.StrStack)
	// element points 是普通 i32 计数列（extend 形态）
	w.i32(int32(len(state.ElementPoints)))
	for _, v := range state.ElementPoints {
		w.i32(v)
	}

	w.i32(state.LocalRealTime)
	w.i32(state.LocalGameTime)
	w.i32(state.LocalWipeTime)
	writeSyscomMenu(&w, state.SyscomMenu)

	w.str(state.Fog.Name)
	writeRawIntEvent(&w, state.Fog.XEvent)
	w.i32(state.Fog.Near)
	w.i32(state.Fog.Far)

	w.fixedInts(state.FlagA)
	w.fixedInts(state.FlagB)
	w.fixedInts(state.FlagC)
	w.fixedInts(state.FlagD)
	w.fixedInts(state.FlagE)
	w.fixedInts(state.FlagF)
	w.fixedInts(state.FlagX)
	w.fixedStrs(state.StrS)
	w.extendInts(state.FlagH)
	w.extendInts(state.FlagI)
	w.extendInts(state.FlagJ)
	w.fixedStrs(state.NamaeLocal)

	w.fixedItems(len(state.IncProps), func(w *origStreamWriter, i int) { writeProp(w, state.IncProps[i]) })

	w.i32(int32(len(state.SceneProps)))
	for _, sp := range state.SceneProps {
		w.str(sp.SceneName)
		w.fixedItems(len(sp.Props), func(w *origStreamWriter, i int) { writeProp(w, sp.Props[i]) })
	}

	w.fixedItems(len(state.Counters), func(w *origStreamWriter, i int) { writeCounter(w, state.Counters[i]) })
	writeFrameAction(&w, state.FrameAction)
	w.fixedItems(len(state.FrameActionCh), func(w *origStreamWriter, i int) { writeFrameAction(w, state.FrameActionCh[i]) })
	w.fixedItems(len(state.G00BufNames), func(w *origStreamWriter, i int) { w.str(state.G00BufNames[i]) })

	w.fixedItems(len(state.Masks), func(w *origStreamWriter, i int) {
		writeRawIntEvent(w, state.Masks[i].XEvent)
		writeRawIntEvent(w, state.Masks[i].YEvent)
		w.str(state.Masks[i].Name)
	})

	writeStage(&w, state.Stages[0])
	writeStage(&w, state.Stages[1])
	writeScreen(&w, state.Screen)
	writeSound(&w, state.Sound)

	w.fixedItems(len(state.PcmEvents), func(w *origStreamWriter, i int) { writePcmEvent(w, state.PcmEvents[i]) })
	w.fixedItems(len(state.Editboxes), func(w *origStreamWriter, i int) { writeEditBox(w, state.Editboxes[i]) })

	w.i32(int32(len(state.CallStack)))
	for _, f := range state.CallStack {
		writeCallFrame(&w, f)
	}
	writeMsgBack(&w, state.MsgBack)

	w.lenBytes(state.SelSaveStock)
	w.i32(int32(len(state.InnerStreams)))
	for _, s := range state.InnerStreams {
		w.lenBytes(s)
	}
	w.i32(int32(len(state.SelSaveIDs)))
	for _, id := range state.SelSaveIDs {
		w.tid(id)
	}
	return w
}

// --- ex 流（44 字节） ----------------------------------------------------------

// BuildOriginalLocalExStream 镜像 build_original_local_ex_stream。
func BuildOriginalLocalExStream(switches [4]OriginalExtraSwitch, modes [4]OriginalExtraMode) []byte {
	var w origStreamWriter
	for _, sw := range switches {
		w.boolean(sw.Exist)
		w.boolean(sw.Enable)
		w.boolean(sw.Onoff)
	}
	for _, md := range modes {
		w.boolean(md.Exist)
		w.boolean(md.Enable)
		w.padding(2)
		w.i32(md.Value)
	}
	return w
}

// ReadOriginalLocalExStream 镜像 parse_original_local_ex_stream：
// 不足 44 字节时原样返回零值无错（Rust 同语义）。
func ReadOriginalLocalExStream(data []byte) ([4]OriginalExtraSwitch, [4]OriginalExtraMode, error) {
	var switches [4]OriginalExtraSwitch
	var modes [4]OriginalExtraMode
	if len(data) < 44 {
		return switches, modes, nil
	}
	r := &origReader{data: data}
	for i := range switches {
		switches[i] = OriginalExtraSwitch{Exist: r.boolean(), Enable: r.boolean(), Onoff: r.boolean()}
	}
	for i := range modes {
		modes[i] = OriginalExtraMode{Exist: r.boolean(), Enable: r.boolean()}
		r.skip(2)
		modes[i].Value = r.i32()
	}
	if r.err != nil {
		return switches, modes, r.err
	}
	return switches, modes, nil
}
