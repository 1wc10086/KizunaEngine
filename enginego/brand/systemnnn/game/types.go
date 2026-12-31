// Package game 是 SystemNNN 游戏会话的纯 Go 移植：脚本驱动、图层状态、
// 对白/选择肢、地点选择、菜单模态和存档。
//
// 它只负责"游戏逻辑与画面状态"，不认识 KizunaEngine 的 wire 协议；
// session 包把这里的 FrameState 适配成 core.Engine。
package game

import (
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// Wait 是会话在一帧结束时停在哪里，对应参考实现的 enum Wait。
//
// 为什么单独建枚举而不是直接复用 core.Step：Wait 表达的是原版状态机
// （Modal/NativePanel/Place 等），映射到宿主协议是有损的，必须由
// session 层决定怎么投影，不能反过来让内核依赖宿主协议。
type Wait uint8

const (
	WaitRunning Wait = iota
	WaitDraw
	WaitOverlap
	WaitDialogue
	WaitChoice
	WaitEnded
	WaitError
	WaitMovie
	WaitPlace
	WaitModal
	WaitNativePanel
)

// EndReason 说明 WaitEnded 的原因（END/NEXT/EXIT/回放结束）。
type EndReason uint8

const (
	EndNone EndReason = iota
	EndEnd
	EndNext
	EndExit
	EndReplayComplete
)

// DrawMessage 描述当前帧是否以及如何画消息窗口，供宿主决定是否隐藏
// Flutter 自己的对话框。参考实现由 GameSession::draw_message 返回。
type DrawMessage uint8

const (
	DrawNone DrawMessage = iota
	DrawWindow
	DrawRetainedMessage
	DrawLongBackground
)

// TimeoutChoice 是"选择肢超时自动选择"的保留值，与参考实现的
// timeout_choice 一致（UINT32_MAX）。
const TimeoutChoice uint32 = ^uint32(0)

// ScriptClockSample 是一次本地时钟采样：YYYYMMDD 日期 + 当天毫秒数。
// 脚本可以读取它。
type ScriptClockSample struct {
	Date         int
	Milliseconds int
}

// InputState 是一帧的输入快照，字段与参考 InputState 一一对应。
//
// Choice 是 1 基的选择肢下标，0 表示继续等待；Skip 用 HasSkip 区分
// "没有指定"与"显式关闭"，否则宿主每次轮询都会把脚本设置的跳过状态覆盖掉。
type InputState struct {
	MouseX, MouseY     int
	Advance            bool
	Held               bool
	Choice             uint32
	HasSkip            bool
	Skip               bool
	PlayMovies         bool
	ExpireChoices      bool
	LegacyCalculations bool
	RecordedClock      bool
	HasClockSample     bool
	ClockSample        ScriptClockSample
}

// DefaultInput 返回参考实现的默认输入：允许选择肢超时。
func DefaultInput() InputState {
	return InputState{ExpireChoices: true}
}

// FrameTiming 区分墙钟时间与动画预算：暂停/恢复或掉帧时两者不同，
// 动画必须按后者推进，否则等待与淡入会跳帧。
type FrameTiming struct {
	ElapsedMS   uint32
	AnimationMS uint32
}

// DialogueState 是当前对白行的完整状态。
//
// RawBytes 是未修改的游戏编码字节；DisplayBytes 是套用文本替换后的显示
// 字节。两者都保留原始编码，真正的 Unicode 解码与 ruby 排版在宿主侧做。
type DialogueState struct {
	Script, Speaker string
	RawBytes        string
	DisplayBytes    string
	MessageID       uint32
	TableIndex      uint32
	Command         uint32
	LayoutCommand   uint32
	Sequence        uint64
	WindowType      int
	FontType        int
	EffectType      int
	WindowVisible   bool
}

// BacklogEntry 是回想列表的一行。Voices 保存最多四条关联语音名，
// Color 为负数表示没有颜色覆盖。
type BacklogEntry struct {
	Speaker           string
	Text              string
	Voices            [4]string
	Color             int
	ConfigurationText bool
	JumpID            uint64
}

// BacklogJump 是"从回想跳回脚本"所需的完整现场。
type BacklogJump struct {
	JournalCursor  uint32
	KeepBacklog    uint32
	RandomState    uint32
	MouseX, MouseY int
}

// AudioEvent 是脚本发出的一条音频事件。
//
// 我们不做 PCM 混音：宿主播放器负责解码与播放，事件里保留原始
// SystemEvent（操作码、参数、语音名）和脚本位置，session 层据此
// 生成 core.AudioEvent 并解析资源路径。
type AudioEvent struct {
	Script  string
	Word    uint32
	Command script.SystemEvent
}

// ScriptModalRow 是原生菜单的一行，Flags 位来自参考实现。
type ScriptModalRow struct {
	ID     int
	Flags  int
	Label  string
	Asset  string
	Detail string
}

const (
	ModalRowEnabled         = 1
	ModalRowNew             = 2
	ModalRowSelected        = 4
	ModalRowLocked          = 8
	ModalRowSoldOut         = 16
	ModalRowPurchaseEnabled = 32
)

// ScriptModal 是一个由引擎打开的原生菜单（配置、存读档、chart、状态…）。
//
// 行列表是数据而不是像素：Flutter 按 MVVM 渲染通用菜单，点击再通过
// ActModal 回传。这样新菜单不需要改协议。
type ScriptModal struct {
	Mode          nnnruntime.RuntimeMode
	HasReturnMode bool
	ReturnMode    nnnruntime.RuntimeMode
	Request       int
	Arguments     []script.Value
	Text          []string
	ByteLimits    []int
	Page, Pages   int
	Group         int
	Selection     int
	Balance       int
	Rows          []ScriptModalRow
}

// FrameState 是一帧的可见结果。它对应参考 FrameState，但去掉了
// 只服务于 Java 界面/GPU 的字段。
type FrameState struct {
	Wait              Wait
	EndReason         EndReason
	Script            string
	Error             string
	Word              uint32
	Dialogue          DialogueState
	RemainingFrames   uint32
	ChoiceLimitMS     uint32
	ChoiceRemainingMS uint32
	ChoiceTimedOut    bool
	ConfigMask        int
	DemoMode          int
	ScriptCursor      int
	ScriptMouse       int
	FilmName          string
	StoryName         string
	Movie             uint
	HasSelection      bool
	Selection         script.ScriptSelection
	HasModal          bool
	Modal             ScriptModal
}

// SessionStats 是诊断计数，对应参考的 SessionStats。
type SessionStats struct {
	CacheHits, Decodes, Evictions, CachedBytes, PackedReads, LooseReads uint64
	Draws, Overlaps, Choices, FileTransfers, AudioEvents, CGUnlocks     uint64
}

// ScriptRestrictions 是脚本请求的交互限制。
type ScriptRestrictions struct {
	AutoMessage int
	CannotClick int
	CannotSkip  int
	OptionOff   int
}
