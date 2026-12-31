// Package engine 是 System3.x/4.x（Alice Soft）虚拟机的 Go 移植。
//
// 对应上游 src/ 下的 nact.c、variable.c、scenario.c、cali.c、cmd_check.c、
// cmd*.c、message.c、selection.c、savedata.c、input*.c、event.c、scheduler.c、
// msgskip.c 以及 modules/ 下的全部模块。
//
// 设计边界：VM 状态（变量、剧本页、调用栈、消息窗、选择肢）都在 Engine 上，
// 与上游的全局变量一一对应；命令实现是 Engine 的方法，直接读写这些字段。
// 图形/音频通过 gfx.AGS 与 MusicEngine 两个外部对象完成，不把宿主协议混进 VM。
package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// 常用常量（与上游一致）。
const (
	// saveMaxNumber 对应 SAVE_MAXNUMBER：.asd 槽位数。
	saveMaxNumber = 26
	// commandBudget 是单次 Run 的默认命令预算，防止死循环占满 UI isolate。
	commandBudget = 10000
)

// MusicEngine 是 xsystem35 音频控制层的接口（上游 music.h + ShSound 的宿主面）。
//
// 为什么用接口而不是直接依赖 sound 包：VM 只需要“播放/停止/等待/淡出”的语义，
// 具体解码（WAV/MIDI/PMS）和物化路径属于音频层。session 负责把 sound.Manager
// 装进来，模块测试可以用空实现。
type MusicEngine interface {
	Init(cacheDir string, load func(kind int, no int) []byte) error
	Exit()
	Reset()

	LoadWAI(data []byte) bool
	LoadBGI(data []byte)
	BGMSource(kind, base int)
	BGMPlay(no, fadeTime, volume, loop int) bool
	BGMPlayFile(path string, loop int) bool
	BGMStop(no, fadeTime int)
	BGMFade(no, volume int)
	BGMPosition(no int) int
	BGMPlaying(no int) bool
	BGMMetadata(no int) (length, loop int)
	CompleteBGM(path string, channel, serial uint32)
	WavLoadBGM(ch, no int) bool

	MidiStart(no, loop int) bool
	MidiStop()
	MidiPause()
	MidiUnpause()
	MidiGetPlayPosition(state *MidiPlayState)
	MidiSetFlag(mode, index, val int) bool
	MidiGetFlag(mode, index int) int
	MidiGetState() bool

	PCMStart(no, loop int) bool
	PCMMix(noL, noR int, loop bool)
	PCMStop(msec int)
	PCMLoad(no int) bool
	PCMGetPlayPosition(pos *VMVar) bool
	PCMGetState() bool

	MixerFadeoutStart(device, ms, volume, stop int) bool
	MixerFadeoutGetState(device int) bool
	MixerFadeoutStop(device int)
	MixerGetLevel(device int) int
	MixerSetLevel(device, level int) bool

	WavLoad(ch, num int) bool
	WavLoadData(ch int, buf []byte) bool
	WavUnload(ch int)
	WavPlay(ch, loop int) bool
	WavStop(ch int)
	WavGetPlayPosition(ch int) int
	WavFadeoutStart(ch, ms, volume, stop int) bool
	WavFadeoutStop(ch int)
	WavFadeoutGetState(ch int) bool
	WavWaitEnd(ch int)
	WavWaitTime(ch, ms int)
	WavWavTime(ch int) int
	WavLoadLRSW(ch, num int) bool

	VolSetValance(vols []int) bool

	// DrainEvents 取走自上次调用以来的播放事件，由 session 转成
	// core.AudioEvent。事件只描述“该播什么”，真正的解码/播放由 Flutter 负责。
	DrainEvents() []MusicEvent
	// Tick 推进音频层时钟（毫秒增量），用于淡出/等待状态机。
	Tick(ms int64)
}

// MusicEvent 是音频层交给宿主的播放指令。
type MusicEvent struct {
	// Kind 使用宿主音频协议编号。
	Kind    uint32
	Channel uint32
	Path    string
	Volume  float64
	Loop    bool
	FadeMS uint32
	Frames uint32
	LoopStartMS uint32
	LoopEndMS uint32
	Serial uint32
}

// MidiPlayState 对应上游 midi.h 的 midiplaystate。
type MidiPlayState struct {
	Current int
	Time    int
	Total   int
}

// 窗口数量上限（windowframe.h）。
const (
	selWinMax = 128
	msgWinMax = 128
)

// WindowInfo 对应 windowframe.h 的 Bcom_WindowInfo。
type WindowInfo struct {
	X, Y, Width, Height int
	Save                bool
	SavedImg            *gfx.Region
}

// Engine 是整台 System35 虚拟机。
type Engine struct {
	// ---- 资源 ----
	Files ald.GameResource
	DRI   *ald.Manager
	AGS   *gfx.AGS
	Music MusicEngine

	// ---- 变量（variable.c）----
	SysVar     []VMVar
	VarPage    [pageMax]VarPage
	Attributes []VarAttributes
	LongVar    [sysvarLongMax]float64
	StrVar     []string
	VarNames   []string
	Encoding   CharacterEncoding
	legacyEncoding CharacterEncoding

	// ---- 剧本（scenario.c）----
	SCO           []byte
	Page          int
	Index         int
	Stack         []byte
	IsS380        bool
	ScoFile       *ald.Data
	DataTableFile *ald.Data
	// DataTableAddr 是 # 命令指向的数据表切片（对应上游 nact->datatbl_addr）。
	DataTableAddr []byte
	// stackFrameScratch 是 slNextStackFrame 复用的遍历游标（对应上游 static）。
	stackFrameScratch StackFrameInfo

	// ---- 运行状态（nact.c）----
	AIN            AIN
	CurrentPage    int
	CurrentAddr    int
	FncReturnValue int
	IsQuit         bool
	Restart        bool
	// Step 是 VM 当前让出状态，语义与 core.Step 一致。
	Step core.Step

	// ---- 消息/选择 ----
	Msg            Message
	Sel            Selection
	MsgHankakuMode int
	IsMsgOut       bool
	// ---- 输入（input.c/event.c）----
	rawKey       [numKeycodes]bool
	shPortKeymap [shPortKeymapMax][]byte
	cursorType   int // IC 返回的上一个脚本光标号
	// mouseButton 保存按住的按钮，mousePulse 保存触屏点击产生的瞬时按下。
	// 原版同时支持鼠标轮询和按键等待，两条路径都需要观察到这次点击。
	mouseButton    int
	mousePulse     int
	mousePulseRead bool
	inputPulse     int
	inputPulseRead bool
	mouseX      int
	mouseY      int
	wheelFwd    int
	wheelBack   int
	// pendingChoice 由 Choose 设置：选择循环在下次唤醒时消费它。
	pendingChoice int

	// ---- VM 协程 ----
	// reqCh/respCh 把“继续执行”与“让出”变成一次同步握手：宿主调用
	// Run/Advance/... 时发请求并等响应；VM 在阻塞命令内部发响应后等下一个
	// 请求。这样命令代码可以保持上游的阻塞写法（keywait/选择循环），
	// 不需要把每个命令拆成状态机。
	reqCh     chan vmRequest
	respCh    chan vmResponse
	sched vmScheduler
	cmdBudget int
	vmStarted bool

	// ---- 时间与等待 ----
	// nowMS 是 VM 时钟（毫秒），由宿主每次 tick 更新；不直接读系统时间，
	// 这样读档后可以接着存档里的时间走，测试也可以注入时钟。
	nowMS int64
	// hostNowMS 是宿主最近一次调用带入的墙钟毫秒，submit 时写进请求。
	hostNowMS int64
	// waitMS 是当前让出状态下建议宿主等待的毫秒数（core.State.WaitMs）。
	waitMS int

	// 消息等待（nact->messagewait_*）。
	messageWaitEnable    bool
	messageWaitTime      int
	messageWaitCancelled bool
	messageWaitCancel    bool
	// msgState 是 message.c 的私有状态。
	msgState messageState

	// ---- 消息跳过（msgskip.c）----
	MsgSkip MsgSkip

	// ---- 文本捕获（texthook.go）----
	textLog textLog

	// ---- CG（cg.go）----
	cg  cgState
	gpx gpxState

	// ---- 错误 ----
	LastErr string

	// ---- 宿主交互 ----
	// hostRequest 是引擎请求宿主执行的界面动作（打开设置、退出等），
	// hostSerial 单调递增让宿主识别“新请求”。
	hostRequest string
	hostSerial  uint32
	// lastMessage 是最近一条完整对白，供 core.TextState 使用。
	lastMessage string
	gameTitle string
	promptMu sync.Mutex
	prompt mTextInputState
	promptSerial uint32
	// startTime 是 VM 时钟零点；hostNowMS 由 submit 按单调时钟写入。
	startTime time.Time
	vmQuit    bool
	// lastMusicTick 记录上次推进音频时钟的时刻，避免每帧重复推进同一段时间。
	lastMusicTick int64
	cdTrack, cdNextLoop int
	cdMaxTrack int
	cdUsesArchive bool
	cdPlaylist map[int]string
	s3xMusicCurrentNo int

	// ---- 图形缓存/音频物化目录 ----
	CacheDir string
	GameDir  string
	// SavePath 是原版存档目录（.gr 的 Save 行或 savedir）。
	SavePath string
}

// pageMax/sysvarLongMax 与 variable.go 的常量保持一致（Go 不允许数组长度用其它包的常量，
// 这里同包，直接复用）。
const (
	pageMax       = PAGE_MAX
	sysvarLongMax = SYSVARLONG_MAX
)

// New 建立未打开的引擎。变量页 0 与字符串表在 Open 时再按 .ain 重置。
func New() *Engine {
	e := &Engine{
		AGS:        gfx.NewAGS(),
		Encoding:   ShiftJIS,
		Step:       core.StepContinue,
		cursorType: 1,
	}
	e.SysVar = make([]VMVar, SYSVAR_MAX)
	e.Attributes = make([]VarAttributes, SYSVAR_MAX)
	e.initVariables()
	return e
}

// fatal 对应上游 SYSERROR：记录错误并中断当前命令。
//
// Go 没有“进程退出”以外的中断方式；用 panic 把控制权交回 Run 的 recover，
// 由它转成 StepFaulted。这样命令代码可以保持上游的“出错即停”结构。
type fatalError struct{ msg string }

func (f fatalError) Error() string { return f.msg }

func (e *Engine) fatal(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	e.LastErr = msg
	panic(fatalError{msg: msg})
}

// logWarning 对应上游 WARNING 宏。
func (e *Engine) logWarning(format string, args ...any) {
	core.Logf("xsystem35: [WARNING] "+format, args...)
}

// logInfo 对应上游 NOTICE 宏。
func (e *Engine) logInfo(format string, args ...any) {
	core.Logf("xsystem35: [INFO] "+format, args...)
}

// slGetPage 对应 sl_getPage。
func (e *Engine) slGetPage() int { return e.Page }

// slGetIndex 对应 sl_getIndex。
func (e *Engine) slGetIndex() int { return e.Index }

// vName 对应 v_name：变量名来自 System39.ain 的 VARI 表。
func (e *Engine) vName(v int) string {
	if v >= 0 && v < len(e.VarNames) {
		return e.VarNames[v]
	}
	return fmt.Sprintf("VAR%d", v)
}

// codeconv 对应 utfsjis.c 的 codeconv：同编码复制，SJIS<->UTF8 转换。
func (e *Engine) codeconv(to, from CharacterEncoding, str string) string {
	if to == from {
		return str
	}
	if from == GBK {
		return e.codeconv(to, UTF8, textcodec.DecodeGBK([]byte(str)))
	}
	if to == GBK {
		encoded, err := textcodec.EncodeGBK(e.codeconv(UTF8, from, str))
		if err != nil {
			return str
		}
		return string(encoded)
	}
	if to == UTF8 && from == ShiftJIS {
		return textcodec.DecodeCP932([]byte(str))
	}
	if to == ShiftJIS && from == UTF8 {
		out, err := textcodec.EncodeCP932(str)
		if err != nil {
			return str
		}
		return string(out)
	}
	return ""
}

// toUTF8/toSJIS/fromUTF8/fromSJIS 对应 nact.h 的宏。
func (e *Engine) toUTF8(s string) string   { return e.codeconv(UTF8, e.Encoding, s) }
func (e *Engine) toSJIS(s string) string   { return e.codeconv(ShiftJIS, e.Encoding, s) }
func (e *Engine) fromUTF8(s string) string { return e.codeconv(e.Encoding, UTF8, s) }
func (e *Engine) fromSJIS(s string) string { return e.codeconv(e.Encoding, ShiftJIS, s) }

// ---- 等待/让出 ----

// SetClock 由宿主每帧调用，推进 VM 时钟（毫秒）。
func (e *Engine) SetClock(ms int64) {
	if ms > e.nowMS {
		e.nowMS = ms
	}
}

// ---- 调试辅助 ----

// DebugStack 返回当前调用栈的摘要（日志/测试用）。
func (e *Engine) DebugStack() string {
	return fmt.Sprintf("page=%d index=0x%x stack=%d", e.Page, e.Index, len(e.Stack))
}

// panicError 把命令里的 panic 转成错误文本；debug.Stack 只在日志里输出。
func panicError(v any) string {
	switch t := v.(type) {
	case fatalError:
		return t.msg
	case error:
		return t.Error()
	default:
		return fmt.Sprint(t)
	}
}

// logPanic 记录 panic 的完整堆栈（只进日志，不进协议）。
func logPanic(v any) {
	core.Logf("xsystem35: panic: %v\n%s", v, debug.Stack())
}

// gameDirPath 返回规范化后的游戏目录。
func gameDirPath(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// ensureDir 创建目录（失败返回错误，由调用方决定是否致命）。
func ensureDir(path string) error { return os.MkdirAll(path, 0o755) }
