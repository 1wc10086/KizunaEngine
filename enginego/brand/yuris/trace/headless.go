package trace

// Headless 录制/回放:同一虚拟数据、同一显式时钟序列、同一输入时间线跑 VM,
// 逐 tick 拉事件入流,并把重跑结果与首轮逐行比较。
//
// 为什么要有这一层而不是让宿主自己拼:会话(session.Session)为游玩服务,
// 它的时钟来自墙钟、输入来自设备、图形宿主接管事件;对拍需要的是**没有
// 设备、没有墙钟、事件全量可拉取**的另一条路径。两者共享同一条运行核,
// 因此这里的驱动只用公开 API(`TickAt` / `TakeEvents` / `TakeDiags`),
// 不在 rt 内加埋点。
//
// 时钟语义(与上游 replay.rs 的「已知限制」同型):
//   - 每个 tick 的 nowMS 由**调用方显式给出**,本层不自造固定间隔 ——
//     `FPS[SET]` 改写帧率后逻辑步长会变,只有显式时间序列才能跨运行对齐;
//   - 录制头部声明的时钟模式是 "logical"(不读墙钟),重跑时必须提供**逐项
//     相同的**时间序列,否则 `CompareReplay` 直接判 clock 分歧(不做
//     "时间差不多"的容差)。
//
// 输入语义:
//   - `Step(nowMS, nil)` = **不改变** VM 当前的输入绑定(保持上一次安装的
//     时间线,或 VM 自己的 live 输入),而不是"安装一条空时间线"。这样
//     「先装时间线、后续帧沿用」不需要每帧重复传参;
//   - 传非 nil 时间线 = 安装它。同一时间线可以在多个 tick 上重复传入,
//     运行核按逻辑帧号只采样一次(`InputState.AdvanceFrame`)。
//
// 事件完整性:
//   - 录制路径不丢事件:容量只是丢弃阈值(`SetEventCapacity` 不预分配),
//     这里按 `HeadlessEventCapacity` 放宽,远大于默认 65536;
//   - 若仍发生丢弃,本层**立刻记一条 diag**并累计计数,`Finish` 返回错误
//     —— 一份带空洞的录制不能冒充完整录制。

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/brand/yuris/vfs"
)

// HeadlessEventCapacity 是 headless 录制的事件队列丢弃阈值。
//
// 取值只影响"队满时丢最旧"的触发点,不预分配内存;上游 trace 用 usize::MAX
// (录制路径必须完整),这里取 1<<20 覆盖单 tick 百万级事件的同时保持
// 32 位目标可表示。
const HeadlessEventCapacity = 1 << 20

// Runner 是 headless 驱动所需的运行核最小面。
//
// 刻意比 *rt.Vm 窄:测试可以注入固定事件/时钟的 fake,不必造完整工程数据;
// 生产路径用 `ProductionRunner` 适配真实的 *rt.Vm。
type Runner interface {
	// TickAt 在显式时间戳上推进一个 vsync 链。
	TickAt(nowMS uint32) rt.ChainReport
	// TakeEvents 取走(并清空)事件流。
	TakeEvents() []rt.VmEvent
	// TakeDiags 取走(并清空)诊断流。
	TakeDiags() []diag.Diag
	// Frame 返回当前逻辑帧号。
	Frame() uint64
	// SetInputTimeline 安装确定性输入时间线(nil = live 输入)。
	SetInputTimeline(timeline *rt.InputTimeline)
	// EventsDropped 返回因容量上限丢弃的事件数。
	EventsDropped() uint64
}

// ProductionRunner 把 *rt.Vm 适配成 Runner。
//
// 只有 Frame 需要适配:`rt.Vm` 的帧号在调度器上(`Scheduler().Frame()`),
// 其余方法签名一致。
type ProductionRunner struct{ VM *rt.Vm }

func (r ProductionRunner) TickAt(nowMS uint32) rt.ChainReport { return r.VM.TickAt(nowMS) }
func (r ProductionRunner) TakeEvents() []rt.VmEvent          { return r.VM.TakeEvents() }
func (r ProductionRunner) TakeDiags() []diag.Diag            { return r.VM.TakeDiags() }
func (r ProductionRunner) Frame() uint64                     { return r.VM.Scheduler().Frame() }
func (r ProductionRunner) SetInputTimeline(tl *rt.InputTimeline) {
	r.VM.SetInputTimeline(tl)
}
func (r ProductionRunner) EventsDropped() uint64 { return r.VM.EventsDropped() }

// HeadlessSession 是一个 headless 录制会话。
//
// 生命周期:`NewHeadless` → 若干 `Step` → `Finish`。所有记录经共享的
// `*Recorder` 落到调用方给的 `RecordSink`,与游玩路径用的是同一套记录器
// 与序列化,因此产物可以直接被 `ReadJSONL` / `DiffLines` / `DiffAligned` 消费。
type HeadlessSession struct {
	runner   Runner
	recorder *Recorder
	clock    []uint32
	frames   uint64
	events   uint64
	diags    uint64
	dropped  uint64
	// mainFinished 跨 tick 粘住:主任务的 RETURN 只在它发生的那一帧可见,
	// 而子任务可能再活很久(见 RunTicks 的说明)。
	mainFinished bool
	err          error
}

// NewHeadless 用调用方给的 Runner 与出口建会话。
//
// 不会自动写头部:头部在第一条记录前(或 `Finish`)写出,理由与
// `Recorder.WriteHeader` 相同 —— 空跑也要留下一份合法头部。
func NewHeadless(runner Runner, sink RecordSink, head HeaderPayload) *HeadlessSession {
	return &HeadlessSession{runner: runner, recorder: NewRecorder(sink, head)}
}

// NewBootedHeadless 是生产入口:用 `rt.Boot` 起运行核,再包成会话。
//
// 调用方必须提供完整的编译产物数据源(ysbin/*.ybn);本层不做表装载
// 兜底,也不读游戏目录 —— 缺表由 `rt.Boot` 的稳定诊断报出。
// 事件容量放宽到 `HeadlessEventCapacity`,理由见文件头。
func NewBootedHeadless(src vfs.DataSource, cfg rt.BootConfig, sink RecordSink, head HeaderPayload) (*HeadlessSession, diag.Diag) {
	// RecordEvents 默认 false(生产路径不为事件求值参数)。录制必须在 Boot
	// 之前打开:事件的产生开关在启动期就定了,启动链(表装载期的事件)
	// 否则会整段缺失,重跑也无法复现前缀。
	cfg.RecordEvents = true
	vm, d := rt.Boot(src, cfg)
	if d.Code != "" {
		return nil, d
	}
	vm.SetEventCapacity(HeadlessEventCapacity)
	return NewHeadless(ProductionRunner{VM: vm}, sink, head), diag.Diag{}
}

// Step 在显式时间戳上推进一个 vsync 链,并把该 tick 产生的事件与诊断入流。
//
// timeline 非 nil 时先安装它;nil 表示"沿用当前绑定"(见文件头的输入语义)。
// 返回的 ChainReport 原样透传,调用方据此决定何时收工。
func (s *HeadlessSession) Step(nowMS uint32, timeline *rt.InputTimeline) (rt.ChainReport, error) {
	if s.err != nil {
		return rt.ChainReport{}, s.err
	}
	if timeline != nil {
		s.runner.SetInputTimeline(timeline)
	}
	before := s.runner.EventsDropped()
	report := s.runner.TickAt(nowMS)
	frame := s.runner.Frame()
	events := s.runner.TakeEvents()
	s.events += uint64(len(events))
	s.recorder.RecordEvents(events, nowMS)
	// 同一 tick 内的丢弃要当场记账:事后再发现就无法重建事件顺序了。
	if dropped := s.runner.EventsDropped() - before; dropped != 0 {
		s.dropped += dropped
		s.recorder.RecordDiag(frame, diag.WithDetail(
			diag.Recoverable(diag.CodeTraceReplay, diag.BoundaryScript),
			"headless: 丢弃了 %d 条 VM 事件,本 tick 的录制不完整", dropped))
	}
	diags := s.runner.TakeDiags()
	s.diags += uint64(len(diags))
	for _, d := range diags {
		s.recorder.RecordDiag(frame, d)
	}
	s.clock = append(s.clock, nowMS)
	s.frames += uint64(report.LogicalFrames)
	if err := s.sinkErr(); err != nil {
		s.err = err
		return report, err
	}
	return report, nil
}

// RunTicks 按给定的显式时间序列连续推进。
//
// 遇到程序退出(END)或任务链耗尽(mainFinished 且无存活任务)时提前停止:
// 再推进只会反复触发同一条空链,却会在录制里制造无意义的帧。
// 返回实际消费的时间序列前缀长度。
//
// Why mainFinished is latched: the main task reaching ITS RETURN is reported
// by `ChainReport.MainFinished` only in the frame where it happens. The
// scene/title child keeps running for many frames afterwards, during which
// `MainFinished` is false again. Checking only the current report would never
// see "main ended AND chain drained", so the run would grind to the tick
// budget instead of stopping at the real drain point.
func (s *HeadlessSession) RunTicks(times []uint32, timeline *rt.InputTimeline) (int, error) {
	consumed := 0
	for _, nowMS := range times {
		report, err := s.Step(nowMS, timeline)
		consumed++
		if err != nil {
			return consumed, err
		}
		s.mainFinished = s.mainFinished || report.MainFinished
		if report.ProgramExit != nil || s.mainFinished && report.LiveTasks == 0 {
			break
		}
	}
	return consumed, nil
}

// Done 报告一次 vsync 链之后是否已经没有可运行的工作。
func Done(report rt.ChainReport) bool {
	return report.ProgramExit != nil || report.MainFinished && report.LiveTasks == 0
}

// Finish 收尾:补写头部(空跑时是唯一记录),并把出口错误与丢弃计数上浮。
//
// 丢弃事件是**录制不完整**的硬事实,不能只留在 diag 里:调用方把它当
// 成功继续跑,后面的 diff 会得到"录制缺一段"的假分歧。
func (s *HeadlessSession) Finish() error {
	s.recorder.WriteHeader()
	if err := s.sinkErr(); err != nil {
		if s.err == nil {
			s.err = err
		}
		return s.err
	}
	if s.dropped != 0 {
		s.err = fmt.Errorf("trace: headless run dropped %d VM events; the recording is incomplete", s.dropped)
	}
	return s.err
}

// Stats 是本次会话的量化摘要(诊断/报告用)。
type HeadlessStats struct {
	Frames  uint64
	Events  uint64
	Diags   uint64
	Dropped uint64
	// Clock 是实际消费的逐 tick 显式时间序列。
	Clock []uint32
}

func (s *HeadlessSession) Stats() HeadlessStats {
	return HeadlessStats{
		Frames: s.frames, Events: s.events, Diags: s.diags, Dropped: s.dropped,
		Clock: append([]uint32(nil), s.clock...),
	}
}

// sinkErr 取出口错误(同包内可直接读 recorder 的出口)。
func (s *HeadlessSession) sinkErr() error {
	type errorSink interface{ Err() error }
	if errSink, ok := s.recorder.sink.(errorSink); ok {
		return errSink.Err()
	}
	return nil
}

// HeadlessResult 是一次完整 headless 运行的可比产物。
type HeadlessResult struct {
	Stats HeadlessStats
	// JSONL 是本次运行产出的完整录制文本(按记录顺序,行尾带 \n)。
	JSONL string
}

// RecordRun 跑一次 headless 录制并返回完整 JSONL。
//
// 出口固定为内存缓冲:调用方要落盘时自己把 JSONL 交给 `NewJSONLSink`。
// 返回的 JSONL 可以直接再喂给 `ReadJSONL`,或用 `CompareReplay` 与另一次
// 运行逐行比较 —— 这正是"同一虚拟数据重跑并比对"的最小闭环。
func RecordRun(runner Runner, head HeaderPayload, times []uint32, timeline *rt.InputTimeline) (HeadlessResult, error) {
	buf := &textBuffer{}
	sink := NewJSONLSink(buf)
	session := NewHeadless(runner, sink, head)
	if _, err := session.RunTicks(times, timeline); err != nil {
		return HeadlessResult{}, err
	}
	if err := session.Finish(); err != nil {
		return HeadlessResult{}, err
	}
	return HeadlessResult{Stats: session.Stats(), JSONL: buf.String()}, nil
}

// CompareReplay 判定"重跑是否与首轮一致"。
//
// 顺序:先比**显式时钟序列**(长度 + 逐项;FPS 改写导致步长变化时,只有
// 同一序列才是可比的运行),再按原始字节逐行比较录制文本(键序、数字写法
// 的差异都算分歧 —— 那正是要抓的漂移)。无分歧返回零值诊断。
//
// 失败一律是 `trace.replay` Fatal,与上游 replay 的失败码同型。
func CompareReplay(expected, actual HeadlessResult) diag.Diag {
	if len(expected.Stats.Clock) != len(actual.Stats.Clock) {
		return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryFormat),
			"clock mismatch: 首轮 %d 个 tick, 重跑 %d 个", len(expected.Stats.Clock), len(actual.Stats.Clock))
	}
	for i := range expected.Stats.Clock {
		if expected.Stats.Clock[i] != actual.Stats.Clock[i] {
			return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryFormat),
				"clock mismatch: tick %d 首轮 now_ms=%d, 重跑 now_ms=%d",
				i, expected.Stats.Clock[i], actual.Stats.Clock[i])
		}
	}
	if report := CompareJSONL(expected.JSONL, actual.JSONL); report != nil {
		return report.ToDiag()
	}
	return diag.Diag{}
}

// CompareJSONL 是严格逐行比较(委托 `DiffLines`,保留其字段定位能力)。
func CompareJSONL(expected, actual string) *DiffReport { return DiffLines(expected, actual) }

// CompareJSONLSemantic 是逻辑对齐比较:两份录制之间插入了无关记录时,
// 逐行比较会把后续全部错位;按 (sub,kind,frame,ordinal) 对齐后仍能定位
// 真正的语义分歧。解析失败(任一侧不是合法录制)返回 nil 并让调用方
// 退回严格比较的结果。
func CompareJSONLSemantic(expected, actual string) *AlignedDiffReport {
	var exp, act []Record
	if err := readAll(expected, &exp); err != nil {
		return nil
	}
	if err := readAll(actual, &act); err != nil {
		return nil
	}
	return DiffAligned(exp, act)
}

func readAll(text string, out *[]Record) error {
	return ReadJSONL(strings.NewReader(text), func(rec Record) error {
		*out = append(*out, rec)
		return nil
	})
}

// textBuffer 是极简内存出口(避免为一处用法引入额外依赖)。
type textBuffer struct{ data []byte }

func (b *textBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, p...)
	return len(p), nil
}

func (b *textBuffer) String() string { return string(b.data) }
