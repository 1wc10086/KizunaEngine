// Package session 把 FVP 的 script VM + syscall World 适配到 core.Engine 契约。
// 结构照 reallive/session：OpenExtras 建世界、Run 推进一帧、Advance/Pointer 投递输入边沿、
// Compose 合成画面，存档读写 rfvp V1 格式并兼容旧 KZFV。
package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/fvp/layout"
	fvpres "kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/rfvpsave"
	fvpscript "kizuna/enginego/brand/fvp/script"
	fvpsys "kizuna/enginego/brand/fvp/syscall"
	"kizuna/enginego/core"
)

const (
	defaultTitle  = "FVP"
	engineVersion = "fvp-go/0.1"
)

var errNotOpen = errors.New("fvp: session is not open")

var (
	_ core.Engine          = (*Session)(nil)
	_ core.OpenerExtras    = (*Session)(nil)
	_ core.Closer          = (*Session)(nil)
	_ core.StepReporter    = (*Session)(nil)
	_ core.TextRunReporter = (*Session)(nil)
	_ core.TextRunSink     = (*Session)(nil)
	_ core.AudioNotifier   = (*Session)(nil)
	_ core.KeyReceiver     = (*Session)(nil)
	_ core.WheelReceiver   = (*Session)(nil)
)

// core 音频 Kind 约定值（与 reallive/presentation.go 的 coreAudio* 常量同值，宿主只认这组）：
// 0=BGM 1=SE 2=语音 3=停BGM 4=停语音 5=停SE 7=音量 8=淡出 10=暂停 11=恢复。
const (
	coreAudioBGM     uint32 = 0
	coreAudioSE      uint32 = 1
	coreAudioStopBGM uint32 = 3
	coreAudioStopSE  uint32 = 5
	coreAudioVolume  uint32 = 7
	coreAudioFadeOut uint32 = 8
	coreAudioPause   uint32 = 10
	coreAudioResume  uint32 = 11
	coreAudioPan     uint32 = 13
)

// 宿主音频渠道基址（与 reallive 的 0x52xx 段错开）：BGM=0xF100+通道、SE=0xF200+通道、
// 类型音量=0xF300+type。同一 (path,channel) 即可被宿主唯一识别一条声部。
const (
	hostChBGMBase  uint32 = 0xF100
	hostChSEBase   uint32 = 0xF200
	hostChTypeBase uint32 = 0xF300
)

// Session 是单个运行中的 FVP 游戏。
type Session struct {
	mu sync.Mutex

	info     core.Info
	root     string
	dataDir  string
	cacheDir string
	// gameCache 是本游戏专属缓存目录（物化音频/影片落盘处），cacheDir 为空时为空串。
	gameCache string
	saveDir   string
	slotHeaders map[uint32]rfvpsave.Header
	globalSaved     globalStamp
	globalHasSaved  bool
	globalNextCheck time.Time
	globalWrite     chan error

	cursors [4]*fvpres.ANICursor
	cursorActive bool
	lastCursor cursorPaint
	fonts *fvpFonts
	textSurfaces [32]textSurfaceStamp
	parser *fvpscript.Parser
	world  *fvpsys.World
	runner *fvpscript.Runner

	step    core.Step
	started bool
	lastErr string

	lastTick time.Time
	textRuns []core.TextRun

	// Compose 缓存：指纹未变直接返回 dirty=false（签名覆盖 prim/图/文本/溶解，见 compose.go）。
	lastSig        uint64
	framePixels    []byte
	previousPixels   []byte
	backgroundKey    backgroundKey
	backgroundPixels []byte
	maskFrame      []byte
	maskSerial     uint32
	wantsPrevFrame bool
	composeSeq     int32
	revealHold      bool
	revealPresented bool
	matCache       map[string]string
}

// New 返回未打开的 session。
func New() *Session { return &Session{} }

// Open 仅以游戏目录打开（无宿主缓存）。
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras 打开并装配世界；extraDirs（补丁目录）在 FVP 侧暂无 VFS 多根合并接口，忽略并记日志。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(extraDirs) > 0 {
		core.Logf("fvp: extra dirs ignored (%d)", len(extraDirs))
	}
	if err := s.openLocked(dir, cacheDir); err != nil {
		s.lastErr = err.Error()
		return core.Info{}, err
	}
	return s.info, nil
}

func (s *Session) openLocked(dir, cacheDir string) error {
	game, ok := layout.Find(dir)
	if !ok {
		return fmt.Errorf("fvp: no valid HCB/BCH script under %s", dir)
	}
	if game.MissingHCB != "" {
		return fmt.Errorf("fvp: config.toml: invalid or missing hcb: %s", game.MissingHCB)
	}
	// A configured script can live below the data root. Its packs, movies
	// and saves still belong to the directory containing config.toml.
	dataDir := game.DataDirectory
	data, err := os.ReadFile(game.ScriptPath)
	if err != nil {
		return fmt.Errorf("fvp: read script %q: %w", game.ScriptPath, err)
	}
	parser, err := fvpscript.Parse(data, game.NLS)
	if err != nil {
		return fmt.Errorf("fvp: parse script %q: %w", game.ScriptPath, err)
	}
	vfs, err := fvpres.OpenVFS(dataDir, game.NLS)
	if err != nil {
		return err
	}
	w, h := parser.ScreenSize()
	if w <= 0 || h <= 0 {
		w, h = 640, 480
	}
	gameCache := ""
	if cacheDir != "" {
		gameCache = core.GameCacheDir(cacheDir, dataDir)
	}
	saveDir := filepath.Join(dataDir, "savedata_rs")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		core.Logf("fvp: save dir: %v", err)
	}
	world := fvpsys.NewWorld(parser, vfs, w, h)
	_ = s.checkpointGlobalLocked(time.Now(), true)
	s.releaseResourcesLocked()
	s.fonts = openFVPFonts(dataDir, game.NLS, world.FontNameByID)
	s.textSurfaces = [32]textSurfaceStamp{}
	for _, text := range world.Texts {
		text.Measure = s.fonts.measure
	}
	title := parser.Title
	if title == "" {
		title = filepath.Base(dataDir)
	}
	s.root = dir
	s.dataDir = dataDir
	s.cacheDir = cacheDir
	s.gameCache = gameCache
	s.saveDir = saveDir
	s.parser = parser
	s.world = world
	s.runner = world.Threads
	s.matCache = make(map[string]string)
	s.info = core.Info{
		Width:      w,
		Height:     h,
		Title:      title,
		Version:    engineVersion,
		SceneCount: 0, // FVP 无场景表
		EntryCount: len(parser.Syscalls),
	}
	s.textRuns = nil
	s.framePixels = nil
	s.previousPixels = nil
	s.backgroundKey = backgroundKey{}
	s.backgroundPixels = nil
	s.maskFrame = nil
	s.wantsPrevFrame = false
	s.lastSig = 0
	s.revealHold = false
	s.started = false
	s.step = core.StepContinue
	s.lastErr = ""
	s.lastTick = time.Now()
	world.LoadSlotThumb = s.readThumbnail
	s.globalHasSaved = s.loadNativeGlobalLocked()
	if s.globalHasSaved {
		s.globalSaved = s.globalStampLocked()
	} else {
		s.loadPrivateGlobalLocked()
	}
	s.globalNextCheck = s.lastTick.Add(2 * time.Second)
	s.openCursors()
	s.refreshSlotMetaLocked()
	return nil
}

// Info 是游戏元数据。
func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// CurrentStep 返回最近一帧的步进结论（不推进脚本）。
func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

// Start 开始（或续跑）脚本：entry==0 走 Parser.EntryPoint 主入口；
// 非 0 时把 entry 当脚本地址直接 ThreadStart(0,entry)（FVP 无场景表，非 0 仅调试/稀疏跳转用，
// 照 reallive 把 entry 当场景入口的约定在此仅作地址直达）。
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil || s.runner == nil || s.runner.TM == nil {
		return core.StepFaulted, errNotOpen
	}
	if !s.started {
		if entry != 0 {
			s.runner.TM.ThreadStart(0, entry)
		} else {
			s.runner.TM.StartMain(s.parser.EntryPoint)
		}
		s.started = true
		s.world.CurrentThread = 0
	}
	s.lastTick = time.Now()
	return s.pumpLocked(0)
}

// Run 推进一帧（budget 为本帧指令预算，0 取默认 4096）。
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pumpLocked(budget)
}

// pumpLocked 推进一帧的顺序（与 reallive.pumpLocked 对齐并逐项标注 FVP 特有点）：
//  1. 时钟钳制 250ms（宿主卡顿不许一次快进数分钟）
//  2. 帧边界待办槽操作（删/拷/刷新头信息）
//  3. Runner.ProcessDeferred + TM 计时器推进（溶解完成态由 World 溶解进度给出）
//  4. 数值 timer 与输入快照在本帧 VM 之前推进（vm_runner.rs：timer 先于上下文执行，
//     InputManager.begin_frame 冻结宿主事件）
//  5. 读档请求在 VM 边界落地，本帧跳过 RunSlice；否则 RunSlice 执行脚本（syscall 只入队不直接改 TM）
//  6. 文本逐字推进（Ctrl/ControlPulse 时强制全显）；若已显示完且文本等待中（且非 revealHold）→ TextResume
//  7. Motion/Parts 推进（快进时传负 elapsed）
//  8. 存请求在本帧边界落盘
//  9. 输入边沿帧末清理（Down/Up/Repeat/Wheel 在本帧 Run 期间可读、帧末清）
func (s *Session) pumpLocked(budget uint32) (core.Step, error) {
	if s.world == nil || s.runner == nil {
		return core.StepFaulted, errNotOpen
	}
	w := s.world
	now := time.Now()
	var elapsed int64
	if !s.lastTick.IsZero() {
		elapsed = now.Sub(s.lastTick).Milliseconds()
	}
	s.lastTick = now
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > 250 {
		elapsed = 250
	}
	w.NowMS += uint64(elapsed)
	s.processPendingSlotsLocked()
	if s.runner != nil {
		s.runner.ProcessDeferred()
	}
	tm := w.Threads.TM
	if tm != nil {
		tm.AdvanceTimers(uint64(elapsed), !w.DissolveActive())
	}
	// 数值 timer 在 VM 之前推进（vm_runner.rs advance_timers_and_state 对每个上下文先于执行）。
	w.TickTimers(uint32(elapsed))
	// 输入快照在本帧 VM 之前冻结（Rust begin_frame 在 tick 开头）：宿主事件先写暂存，
	// 此处统一生成本帧 Down/Up/Repeat/State 位图，脚本执行期间读到的是同一份快照。
	if w.Input != nil {
		w.Input.BeginFrame()
	}
	// 读档请求在 VM 边界执行，本帧不再推进上下文（vm_runner.rs take_load_request 后直接返回，
	// 下一帧才恢复）。文本/motion 的后处理仍照常跑。
	loadApplied := false
	if w.LoadRequest != nil {
		slot := *w.LoadRequest
		w.LoadRequest = nil
		s.applyLoadLocked(slot)
		loadApplied = true
	}
	b := int(budget)
	if b == 0 {
		b = 4096
	}
	if !loadApplied {
		if err := s.runner.RunSlice(w, s.parser, b); err != nil {
			s.lastErr = err.Error()
			core.Logf("fvp: RunSlice: %v", err)
			// A VM fault is terminal. Return the error at the failing instruction
			// so the host can show the cause instead of repeating that opcode.
			w.Halt = true
			s.step = core.StepFaulted
			return s.step, err
		}
	}
	// ExitMode(3) 的宿主侧判定（vm_runner.rs 的 tick 尾部 + app.rs 的
	// should_exit && main_exited）：LockScripter 指定的线程真正退出后主循环才结束。
	// 普通的 should_break/让出不算退出，不能误报。
	if tm != nil && w.LockScripter && tm.Status(w.LastThread) == fvpscript.ThreadNone {
		w.MainExited = true
	}
	// 文本速度取脚本 global 0（Rust update_text_reveal 的 global_var0，见 anzu_scene.rs:157-167）。
	if w.Globals != nil {
		speed := w.Globals.GetInt(0)
		for _, t := range w.Texts {
			if t != nil {
				t.SetGlobalSpeed(speed)
			}
		}
	}
	// Ctrl/ControlPulse 快进（anzu_scene.rs:47-70）：Ctrl 按住或本帧脉冲时，Rust 向文本与
	// motion 传负 elapsed。文本侧负值等价于 force_reveal_all_non_suspended（motion_manager/mod.rs:256-275），
	// motion 侧 TickSigned 的负值分支直接写终值/跳溶解尾。
	fastForward := w.ControlPulse
	if w.Input != nil {
		if w.Input.StateBits&(1<<uint(fvpsys.KeyCtrl)) != 0 {
			fastForward = true
		}
		if w.Input.PeekControlPulse() {
			fastForward = true
		}
		// 脉冲一次性：文本/motion 都已观察到后消费（anzu_scene.rs:63-70）。
		w.Input.TakeControlPulse()
	}
	if fastForward {
		for _, t := range w.Texts {
			if t != nil {
				t.ForceRevealAll()
			}
		}
	} else {
		w.TickTexts(uint32(elapsed))
	}
	if tm != nil && !s.revealHold {
		for slot, waiter := range w.TextWaitThreads {
			if waiter == 0 {
				continue
			}
			text := w.Texts[slot]
			if text != nil && !text.IsRevealComplete() {
				continue
			}
			tid := waiter - 1
			tm.TextResume(tid)
			s.runner.CancelTextRequests(tid)
			w.TextWaitThreads[slot] = 0
		}
	}
	s.revealHold = false
	w.SyncMotionBGM()
	if w.Motion != nil {
		// Motion.Tick 内部已推进 Parts（tickAnims 后 Parts.Tick+DrawPartsToTexture），此处不重复 tick。
		signed := int32(elapsed)
		if fastForward {
			signed = -signed
		}
		w.Motion.TickSigned(signed, false)
	}
	if w.SaveRequest != nil {
		req := w.SaveRequest
		w.SaveRequest = nil
		s.applySaveLocked(req.Slot, req.Title, req.SceneTitle, req.Content)
		// SaveWrite 提交的就是 SaveCreate(3) 准备的内容：同一帧的 pending 提交
		// 已被这次写入覆盖，不能再写一遍。
		w.SavePendingSet = false
	}
	// SaveCreate(3, slot)：原版先把快照准备在内存（local_saved），主循环在帧边界
	// 把它提交到锁定槽位。以前只置旗没人消费，脚本以为存了、盘上却没有。
	if w.SavePendingSet {
		w.SavePendingSet = false
		s.applySaveLocked(w.SaveSlotPending, w.SaveTitle, w.SaveSceneTitle, w.SaveContent)
	}
	w.NoteFrameEnd()
	if tm != nil {
		w.CurrentThread = tm.CurrentID
	}
	s.step = s.stepLocked()
	_ = s.checkpointGlobalLocked(now, s.step == core.StepFinished)
	return s.step, nil
}

// mainContext 取主线程（id 0；不存在时退到当前线程）。
func (s *Session) mainContext() *fvpscript.Context {
	if s.world == nil || s.world.Threads == nil || s.world.Threads.TM == nil {
		return nil
	}
	tm := s.world.Threads.TM
	if ctx := tm.Context(0); ctx != nil {
		return ctx
	}
	return tm.Context(tm.CurrentID)
}

// stepLocked 把 VM 状态映射为宿主步进：
// LockScripter 且 MainExited、ShouldExit/Halt、全部线程退出→Finished；
// 影片播放中→AwaitMovie；任一文本等待→AwaitInput；
// 任一 DissolveWait/Wait/Sleep 计时中→Wait；其余 Continue。
// 不再只看主线程 0：FVP 剧本常起子线程后让出，只看 0 会在子线程仍在演出时
// 误报结束；反过来只有 0 退出且没有其它活线程时才算真正结束。
func (s *Session) stepLocked() core.Step {
	w := s.world
	if w == nil {
		return core.StepFaulted
	}
	if w.ShouldExit || w.Halt {
		return core.StepFinished
	}
	if !s.started {
		return core.StepContinue
	}
	if tm := w.Threads.TM; tm != nil {
		if w.LockScripter && w.MainExited {
			return core.StepFinished
		}
		alive, textWait, wait := false, false, false
		for _, c := range tm.Contexts {
			if c == nil || c.State == fvpscript.ThreadNone {
				continue
			}
			alive = true
			if c.State.Has(fvpscript.ThreadText) {
				textWait = true
			}
			if c.State.Has(fvpscript.ThreadDissolveWait) ||
				c.State.Has(fvpscript.ThreadWait) ||
				c.State.Has(fvpscript.ThreadSleep) {
				wait = true
			}
		}
		if !alive {
			return core.StepFinished
		}
		if textWait {
			return core.StepAwaitInput
		}
		if wait {
			return core.StepWait
		}
		return core.StepContinue
	}
	ctx := s.mainContext()
	if ctx == nil || ctx.State == fvpscript.ThreadNone {
		return core.StepFinished
	}
	st := ctx.State
	if st.Has(fvpscript.ThreadText) {
		return core.StepAwaitInput
	}
	if st.Has(fvpscript.ThreadDissolveWait) ||
		st.Has(fvpscript.ThreadWait) ||
		st.Has(fvpscript.ThreadSleep) {
		return core.StepWait
	}
	return core.StepContinue
}

// confirmLocked 确认点击：投左键按下边沿；若主线程文本等待中且仍在逐字显示，
// 先全显并停留一页（revealHold 抑制本帧 Resume），再次确认才下页。
func (s *Session) confirmLocked() {
	w := s.world
	w.NotePress(fvpsys.KeyMouseLeft)
	if w.Input != nil {
		w.Input.Press()
	}
	ctx := s.mainContext()
	if ctx != nil && ctx.State.Has(fvpscript.ThreadText) {
		if tmgr := w.CurrentTextManager(); tmgr != nil && tmgr.BlocksScript() {
			tmgr.ForceRevealAll()
			s.revealHold = true
		}
	}
}

// Advance 等价一次确认点击并跑一帧：一次点击是 down+up 成对边沿
// （Rust notify_mouse_down 后紧跟 notify_mouse_up），只按下会留下按住状态。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return core.StepFaulted, errNotOpen
	}
	s.tapLocked()
	return s.pumpLocked(0)
}

func (s *Session) tapLocked() {
	s.confirmLocked()
	s.world.NoteRelease(fvpsys.KeyMouseLeft)
	if s.world.Input != nil {
		s.world.Input.Release()
	}
}

// Choose 无 Kizuna 式选项列表：index 视作 prim 号，命中则以其中心点投递一次 tap；
// 未命中只跑一帧。接受接口以满足宿主统一调用面。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return core.StepFaulted, errNotOpen
	}
	w := s.world
	if p := w.Prims.Get(int32(index)); p != nil {
		ax, ay := w.PrimAbsPos(int32(index))
		cx := ax + int32(p.W)/2
		cy := ay + int32(p.H)/2
		return s.pointerLocked(3, cx, cy)
	}
	s.lastTick = time.Now()
	return s.pumpLocked(0)
}

// Pointer 投递宿主指针：op 语义照 reallive（1=左下 2=左上 3=左击(tap) 4=右击(tap) 7=取消）。
// 点击落点同时做 PickPrim 记录（LastHitPrim 仅记录不写全局——Rust PrimHit 是轮询式查询，
// 无回调写槽约定，强行写全局反而偏离原版）。
func (s *Session) Pointer(op uint32, x int32, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.pointerLocked(op, x, y)
}

func (s *Session) pointerLocked(op uint32, x int32, y int32) (core.Step, error) {
	s.recordPointerLocked(op, x, y)
	return s.pumpLocked(0)
}

func (s *Session) recordPointerLocked(op uint32, x int32, y int32) {
	w := s.world
	w.NoteMouseMove(x, y)
	w.CursorIn = x >= 0 && y >= 0 && int(x) < w.ScreenW && int(y) < w.ScreenH
	if op == 0 {
		s.cursorActive = w.CursorIn
	}
	switch op {
	case 1:
		w.NotePress(fvpsys.KeyMouseLeft)
		if w.Input != nil {
			w.Input.Press()
		}
	case 2:
		w.NoteRelease(fvpsys.KeyMouseLeft)
		if w.Input != nil {
			w.Input.Release()
		}
	case 3:
		s.tapLocked()
	case 4:
		w.NotePress(fvpsys.KeyMouseRight)
		w.NoteRelease(fvpsys.KeyMouseRight)
		if w.Input != nil {
			w.Input.PressMouseRight()
			w.Input.ReleaseMouseRight()
		}
	case 7:
		w.CancelMouse()
		if w.Input != nil {
			w.Input.ReleaseKey(fvpres.KeyMouseLeft)
			w.Input.ReleaseMouseRight()
		}
	}
}

// vkToFVP 把宿主 Win32 虚拟键码映射到 FVP 键码（input_manager.rs keymap:279-307
// 的命名键表；FVP 键码见 syscall/input.go 常量）。未列出的键 Rust 直接丢弃，故 ok=false。
func vkToFVP(vk uint32) (int32, bool) {
	switch vk {
	case 0x10: // VK_SHIFT
		return fvpsys.KeyShift, true
	case 0x11: // VK_CONTROL
		return fvpsys.KeyCtrl, true
	case 0x1B: // VK_ESCAPE
		return fvpsys.KeyEsc, true
	case 0x0D: // VK_RETURN（含小键盘回车）
		return fvpsys.KeyEnter, true
	case 0x20: // VK_SPACE
		return fvpsys.KeySpace, true
	case 0x26: // VK_UP
		return fvpsys.KeyUp, true
	case 0x28: // VK_DOWN
		return fvpsys.KeyDown, true
	case 0x25: // VK_LEFT
		return fvpsys.KeyLeft, true
	case 0x27: // VK_RIGHT
		return fvpsys.KeyRight, true
	case 0x09: // VK_TAB
		return fvpsys.KeyTab, true
	}
	if vk >= 0x70 && vk <= 0x7B { // VK_F1..VK_F12
		return fvpsys.KeyF1 + int32(vk-0x70), true
	}
	return 0, false
}

// PressKey 键盘入口。宿主送 Win32 VK；bit16 是 key-up 标志（player_chrome.dart 的
// KeyUpEvent 发 0x10000|vk）。按下/抬起都先映射成 FVP 键码再投递镜像与资源
// InputState（Rust notify_keycode_down/up），Enter/Space 按下仍走文本确认。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil {
		return core.StepFaulted, errNotOpen
	}
	s.recordKeyLocked(code)
	return s.pumpLocked(0)
}

func (s *Session) recordKeyLocked(code uint32) {
	w := s.world
	key, mapped := vkToFVP(code & 0xFFFF)
	if !mapped {
		return
	}
	if code&0x10000 != 0 {
		w.NoteRelease(key)
		w.Input.ReleaseKey(fvpres.KeyCode(key))
		return
	}
	w.NotePress(key)
	w.Input.PressKey(fvpres.KeyCode(key))
	if key == fvpsys.KeyEnter || key == fvpsys.KeySpace {
		s.confirmTextLocked()
	}
}

// confirmTextLocked 仅处理文本翻页部分（按键确认时 DownKey 已由具体键决定，不叠加鼠标边沿）。
func (s *Session) confirmTextLocked() {
	w := s.world
	ctx := s.mainContext()
	if ctx != nil && ctx.State.Has(fvpscript.ThreadText) {
		if tmgr := w.CurrentTextManager(); tmgr != nil && tmgr.BlocksScript() {
			tmgr.ForceRevealAll()
			s.revealHold = true
		}
	}
}

// Wheel 滚轮：累积到镜像并转发 InputState，跑一帧（文本翻页在 Advance 侧处理）。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return core.StepFaulted, errNotOpen
	}
	s.recordWheelLocked(delta)
	return s.pumpLocked(0)
}

func (s *Session) recordWheelLocked(delta int32) {
	s.world.WheelAccum += delta
	s.world.Input.AddWheel(delta)
}

// TextatherText 当前文本（说话者 FVP 无此字段）。
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil {
		return core.TextState{}
	}
	tmgr := w.CurrentTextManager()
	if tmgr == nil {
		return core.TextState{}
	}
	var awaiting uint32
	if ctx := s.mainContext(); ctx != nil && ctx.State.Has(fvpscript.ThreadText) {
		awaiting = 1
	}
	return core.TextState{Speaker: "", Text: tmgr.CurrentText(), Awaiting: awaiting}
}

// Audio drain 队列并转 core.AudioEvent（Kind 约定见文件头常量；渠道映射见 platform/hostCh*）。
// 物化失败的 play 事件记日志并跳过（宿主播不了包内路径，宁缺勿错播）。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil || len(w.Audio) == 0 {
		return nil
	}
	cmds := w.Audio
	w.Audio = nil
	var out []core.AudioEvent
	for _, cmd := range cmds {
		ev, ok := s.convertAudioCmdLocked(cmd)
		if ok {
			out = append(out, ev)
			if cmd.Kind == "play" && cmd.HasPan && cmd.Pan != 0.5 {
				out = append(out, fvpPanEvent(ev.Channel, ev.Serial, cmd.Pan))
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func fvpPanEvent(channel, serial uint32, pan float64) core.AudioEvent {
	// Pan has its own event kind. The wire's scalar carries the signed pan
	// value without changing the audio record layout used by other engines.
	return core.AudioEvent{Kind: coreAudioPan, Channel: channel, Serial: serial, Volume: pan*2 - 1}
}

func (s *Session) convertAudioCmdLocked(cmd fvpsys.AudioCmd) (core.AudioEvent, bool) {
	w := s.world
	// 类型音量哨兵命令（Channel<0）：转 Kind=7、渠道 0xF300+type，Path 空（宿主按渠道找类型声道）。
	if cmd.Channel < 0 {
		return core.AudioEvent{
			Kind: coreAudioVolume, Channel: hostChTypeBase + uint32(cmd.Type),
			Volume: cmd.Volume, Serial: cmd.Serial,
		}, true
	}
	channel := hostChSEBase + uint32(cmd.Channel)
	if cmd.BGM {
		channel = hostChBGMBase + uint32(cmd.Channel)
	}
	vol := cmd.Volume * w.MasterVolume
	if tv, ok := w.TypeVolumes[cmd.Type]; ok && cmd.Type != 0 {
		vol *= float64(tv) / 100.0
	} else if tv, ok := w.TypeVolumes[cmd.Type]; ok && (cmd.Kind == "play" || cmd.Kind == "volume") {
		// type=0 也可能是真实类型；仅在显式登记过时才乘，避免默认 100 被重复计入（100% 无影响）。
		vol *= float64(tv) / 100.0
	}
	switch cmd.Kind {
	case "pan":
		return fvpPanEvent(channel, cmd.Serial, cmd.Pan), true
	case "play":
		path, err := s.materialize(cmd.Path, "fvp-audio")
		if err != nil {
			core.Logf("fvp: audio materialize %s: %v", cmd.Path, err)
			return core.AudioEvent{}, false
		}
		kind := coreAudioSE
		if cmd.BGM {
			kind = coreAudioBGM
		}
		return core.AudioEvent{
			Kind: kind, Path: path, Volume: vol, Loop: cmd.Loop,
			Channel: channel, Serial: cmd.Serial, FadeInMS: cmd.FadeMS,
		}, true
	case "stop":
		path := ""
		if cmd.Path != "" {
			if abs, err := s.materialize(cmd.Path, "fvp-audio"); err == nil {
				path = abs
			} else {
				path = cmd.Path
			}
		}
		ev := core.AudioEvent{Kind: coreAudioStopSE, Path: path, Channel: channel, Serial: cmd.Serial}
		if cmd.BGM {
			ev.Kind = coreAudioStopBGM
		}
		if cmd.FadeMS > 0 {
			ev.Kind = coreAudioFadeOut
			ev.StartMS = cmd.FadeMS
			ev.Frames = uint32((uint64(cmd.FadeMS)*60 + 999) / 1000)
		}
		return ev, true
	case "volume":
		path := ""
		if cmd.Path != "" {
			if abs, err := s.materialize(cmd.Path, "fvp-audio"); err == nil {
				path = abs
			}
		}
		return core.AudioEvent{
			Kind: coreAudioVolume, Path: path, Channel: channel,
			Volume: vol, Serial: cmd.Serial, StartMS: cmd.FadeMS,
		}, true
	case "pause":
		return core.AudioEvent{Kind: coreAudioPause, Channel: channel, Serial: cmd.Serial}, true
	case "resume":
		return core.AudioEvent{Kind: coreAudioResume, Channel: channel, Serial: cmd.Serial}, true
	}
	return core.AudioEvent{}, false
}

// State 宿主状态快照（字段口径见各行注释；BGM 已物化为宿主可播路径，与 Audio 事件一致）。
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil {
		return core.State{}
	}
	st := core.State{
		HostRequest:       w.HostAction,
		HostRequestSerial: w.HostActionSerial,
		// Window artwork and dialogue share the game's primitive tree.
		EngineMessageWindow: true,
	}
	for _, t := range w.AudioState {
		if t != nil && t.IsBGM && t.Playing && !t.Finished && t.Path != "" {
			if abs, err := s.materialize(t.Path, "fvp-audio"); err == nil {
				st.Bgm = abs
			} else {
				st.Bgm = t.Path
			}
			break
		}
	}
	if st.Bgm == "" {
		if t := w.AudioState[10000]; t != nil && t.Playing && t.Path != "" {
			st.Bgm = t.Path
		}
	}
	if ctx := s.mainContext(); ctx != nil {
		st.PC = uint32(ctx.Cursor)
		st.InstructionStart = ctx.StartAddr
		st.WaitMs = uint32(ctx.WaitMS)
	}
	st.Scene = 0
	anim := w.DissolveActive() || (w.Motion != nil && w.Motion.Dissolve2.IsTransitioning())
	if tmgr := w.CurrentTextManager(); tmgr != nil && tmgr.BlocksScript() {
		anim = true
	}
	st.Animating = anim
	if tmgr := w.CurrentTextManager(); tmgr != nil {
		st.MessageWindowVisible = tmgr.VisibleRunes > 0
	}
	return st
}

// Choices FVP 无选项列表（脚本自理输入轮询）。
func (s *Session) Choices() []core.Choice { return nil }

// Scenes FVP 无场景表。
func (s *Session) Scenes() []core.Scene { return nil }

// TextList 用 HistoryManager 条目拼已读台词（ID=下标、Text=正文；File 无来源留空）。
func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil || w.History == nil {
		return nil
	}
	n := w.History.Len()
	if n == 0 {
		return nil
	}
	out := make([]core.TextUnit, 0, n)
	for i := 0; i < n; i++ {
		content, ok := w.History.GetContent(uint32(i))
		if !ok {
			continue
		}
		out = append(out, core.TextUnit{
			ID:   fmt.Sprintf("%d", i),
			File: "",
			Text: content,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// AssetSize queries only the VFS index or file metadata. Hosts normally call
// it before allocating a ReadAsset buffer, so reading the asset here doubles I/O.
func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil || s.world.VFS == nil {
		return 0
	}
	stream, size, err := s.world.VFS.OpenStream(path)
	if err != nil {
		return 0
	}
	_ = stream.Close()
	if size < 0 || uint64(size) > uint64(int(^uint(0)>>1)) {
		return 0
	}
	return int(size)
}

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil || s.world.VFS == nil || dst == nil || n <= 0 {
		return 0
	}
	stream, size, err := s.world.VFS.OpenStream(path)
	if err != nil {
		return 0
	}
	defer stream.Close()
	length := int(min(size, int64(n)))
	if length <= 0 {
		return 0
	}
	read, _ := io.ReadFull(stream, unsafe.Slice((*byte)(dst), length))
	return read
}

// LastError 最近错误串。
func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// Close persists the rfvp global state and releases every opened resource.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.checkpointGlobalLocked(time.Now(), true)
	s.releaseResourcesLocked()
	s.world = nil
	s.parser = nil
	s.runner = nil
	s.step = core.StepFinished
	return err
}

func (s *Session) releaseResourcesLocked() {
	f := s.fonts
	s.fonts = nil
	f.close()
	if s.world != nil && s.world.VFS != nil {
		_ = s.world.VFS.Close()
	}
}

// NotifyAudioCompleted 宿主播完回调：在 World 轨道表按通道标 Finished（ChrGetVol/LipSync 读此状态）。
// 文本若在等语音（TextManager 侧无等待标记 API），仅标记状态不做 TextResume（照保守口径注释）。
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil {
		return
	}
	var key int32
	switch {
	case channel >= hostChBGMBase && channel < hostChBGMBase+16:
		key = 10000 + int32(channel-hostChBGMBase)
	case channel >= hostChSEBase && channel < hostChSEBase+512:
		key = int32(channel - hostChSEBase)
	default:
		// 宿主渠道不 recognizable 时按文件名兜底匹配。
		for k, t := range w.AudioState {
			if t != nil && (file == "" || baseOf(t.Path) == baseOf(file)) {
				key = k
				break
			}
		}
	}
	if t := w.AudioState[key]; t != nil && (file == "" || baseOf(t.Path) == baseOf(file)) {
		t.Finished = true
		t.Playing = false
	}
}

func baseOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[i+1:]
		}
	}
	return p
}

// TextRuns 返回最近一次 Compose 收集的文字（core.TextRunReporter）。
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.textRuns) == 0 {
		return nil
	}
	out := make([]core.TextRun, len(s.textRuns))
	copy(out, s.textRuns)
	return out
}

// ResetTextRuns 清空收集（core.TextRunSink 兼容面；Compose 内部直接重置切片）。
func (s *Session) ResetTextRuns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.textRuns = s.textRuns[:0]
}

// AppendTextRun 追加一条（宿主/测试可经此补充，正常路径由 Compose 填充）。
func (s *Session) AppendTextRun(run core.TextRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.textRuns = append(s.textRuns, run)
}
