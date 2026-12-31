package session

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"unsafe"

	"kizuna/enginego/brand/onscripter/runtime"
	"kizuna/enginego/core"
)

var (
	errNotOpen = errors.New("onscripter: game is not open")
)

// Session 是 ONScripter 运行时对 Kizuna 引擎契约的适配。
type Session struct {
	mu sync.Mutex

	engine   *runtime.Engine
	dir      string
	cacheDir string
	media    *mediaMaterializer

	info   core.Info
	opened bool
	step   core.Step

	lastPointerX int
	lastPointerY int
	dragY        int
}

var (
	_ core.Engine                = (*Session)(nil)
	_ core.OpenerExtras          = (*Session)(nil)
	_ core.Closer                = (*Session)(nil)
	_ core.StepReporter          = (*Session)(nil)
	_ core.TextRunReporter       = (*Session)(nil)
	_ core.AudioNotifier         = (*Session)(nil)
	_ core.MovieExposer          = (*Session)(nil)
	_ core.MovieFinisher         = (*Session)(nil)
	_ core.PlaybackMovieReporter = (*Session)(nil)
	_ core.KeyReceiver           = (*Session)(nil)
	_ core.WheelReceiver         = (*Session)(nil)
	_ core.PlaybackFrameDriver   = (*Session)(nil)
	_ core.PlaybackPointerOwner  = (*Session)(nil)
)

// New 创建一个未打开的会话。
func New() *Session { return &Session{} }

// Open 对应不带额外参数的打开。
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras 打开游戏目录并初始化 ONScripter 运行时。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened {
		s.closeLocked()
	}
	engine := runtime.NewEngine()
	if err := engine.OpenGame(dir, extraDirs, cacheDir); err != nil {
		return core.Info{}, err
	}
	s.engine = engine
	s.dir = dir
	s.cacheDir = cacheDir
	s.media = newMediaMaterializer(cacheDir, dir)
	s.info = core.Info{
		Width:      engine.Script.ScreenWidth,
		Height:     engine.Script.ScreenHeight,
		Title:      filepath.Base(filepath.Clean(dir)),
		Version:    "ONScripter",
		SceneCount: engine.Script.NumOfLabels,
		EntryCount: engine.Script.NumOfLabels,
	}
	s.opened = true
	s.step = core.StepContinue
	s.lastPointerX, s.lastPointerY, s.dragY = 0, 0, 0
	return s.info, nil
}

func (s *Session) closeLocked() {
	if s.engine != nil {
		s.engine.Shutdown()
		if s.engine.Script.Reader != nil {
			_ = s.engine.Script.Reader.Close()
		}
		s.engine = nil
	}
	s.opened = false
	s.step = core.StepFinished
}

// Close 停止解释器协程并关闭归档。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
	return nil
}

// Info 返回打开时的元信息。
func (s *Session) Info() core.Info { return s.info }

// finish 记录 step，并把引擎内部故障转成 Go error。
func (s *Session) finish(step core.Step) (core.Step, error) {
	s.step = step
	if step == core.StepFaulted {
		msg := s.engine.Bridge.Fault
		if msg == "" {
			msg = "onscripter: engine fault"
		}
		return step, errors.New(msg)
	}
	return step, nil
}

// Start 启动脚本。entry 在 ONScripter 中没有意义（脚本从头执行 define 段），
// 保留参数只是为了满足契约。
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	// 启动阶段给一个足够大的预算，避免 define 段太短时频繁来回。
	s.engine.Bridge.Budget = 20000
	return s.finish(s.engine.StartVMIfNeeded())
}

// Run 推进一帧（宿主 tick）。
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.engine.Run(int(budget)))
}

// Advance 点击继续。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.engine.Advance())
}

// Choose 选择一个选择肢（0 基）。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.engine.Choose(int(index)))
}

// pointerLocked 翻译 wire 指针事件。
func (s *Session) pointerLocked(op uint32, x, y int) core.Step {
	switch op {
	case runtime.PointerDrag:
		// 拖动只在系统界面里滚动：按纵向位移换算成滚轮方向。
		delta := s.dragY - y
		s.dragY = y
		if delta == 0 {
			return s.step
		}
		wheel := 1
		if delta < 0 {
			wheel = -1
		}
		return s.engine.Wheel(wheel)
	case runtime.PointerMove:
		s.lastPointerX, s.lastPointerY = x, y
		s.dragY = y
		return s.engine.Pointer(op, x, y)
	default:
		s.lastPointerX, s.lastPointerY = x, y
		return s.engine.Pointer(op, x, y)
	}
}

// Pointer 投递宿主指针事件。
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.pointerLocked(op, int(x), int(y)))
}

// PressKey 投递按键（code 是 Win32 VK）。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.engine.PressKey(vkToKey(int(code))))
}

// Wheel 投递滚轮。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.engine.Wheel(int(delta)))
}

// RunPlaybackFrame 是宿主输入调度的批量入口。
func (s *Session) RunPlaybackFrame(input core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, false, errNotOpen
	}
	if s.step == core.StepFinished || s.step == core.StepFaulted {
		return s.step, true, nil
	}
	var step core.Step
	switch input.Kind {
	case core.PlaybackPointer:
		step = s.pointerLocked(input.PointerOp, int(input.X), int(input.Y))
	case core.PlaybackKey:
		step = s.engine.PressKey(vkToKey(int(input.Key)))
	case core.PlaybackWheel:
		step = s.engine.Wheel(int(input.Wheel))
	case core.PlaybackAdvance:
		step = s.engine.Advance()
	case core.PlaybackReleaseAll:
		step = s.engine.HandleReleaseAll(input.PausedMS)
	default:
		if input.HasCursor && (int(input.X) != s.lastPointerX || int(input.Y) != s.lastPointerY) {
			step = s.pointerLocked(runtime.PointerMove, int(input.X), int(input.Y))
		} else {
			step = s.engine.Run(1024)
		}
	}
	st, err := s.finish(step)
	return st, true, err
}

// PlaybackMenuOwnsPointer 报告系统菜单是否接管指针。
func (s *Session) PlaybackMenuOwnsPointer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opened && s.engine.SystemMenuMode != runtime.SystemNull
}

// Compose 把当前帧写进宿主缓冲。像素已经是宿主需要的 BGRA 字节序。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return false, errNotOpen
	}
	return s.engine.ComposeFrame(dst, n)
}

// ComposeWritesBGRA 告诉 capi 不要再做一次 R/B 交换。
func (s *Session) ComposeWritesBGRA() bool { return true }

// Scenes 没有鉴赏场景表。
func (s *Session) Scenes() []core.Scene { return nil }

// Slots 枚举 ONScripter 的存档位（1..num_save_file）。
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return nil
	}
	slots := make([]core.Slot, 0, s.engine.NumSaveFile)
	for i := 1; i <= s.engine.NumSaveFile; i++ {
		var info runtime.SaveFileInfo
		s.engine.SearchSaveFile(&info, i)
		slot := core.Slot{Index: uint32(i), Exists: info.Valid}
		if info.Valid {
			slot.Title = s.engine.Script.DecodeTextString(s.engine.ReadSaveStrFromFile(i))
			slot.SavedAt = fmt.Sprintf("%02d/%02d %02d:%02d", info.Month, info.Day, info.Hour, info.Minute)
		}
		slots = append(slots, slot)
	}
	return slots
}

// Save 写入一个存档位。
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return errNotOpen
	}
	s.engine.StoreSaveFile()
	if code := s.engine.WriteSaveFile(int(slot), title); code != 0 {
		return fmt.Errorf("onscripter: save slot %d failed", slot)
	}
	return nil
}

// Load 读取一个存档位并让脚本从存档位置继续。
func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	return s.finish(s.engine.LoadSlot(int(slot)))
}

// AssetSize 返回归档/松散文件的长度。
func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.engine.Script.Reader == nil {
		return 0
	}
	if n := s.engine.Script.Reader.FileLength(path); n > 0 {
		return int(n)
	}
	return int(s.engine.Script.Reader.FileLength(string(s.engine.Script.EncodeText(path))))
}

// ReadAsset 把文件内容拷进宿主缓冲。
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	if dst == nil || n <= 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.engine.Script.Reader == nil {
		return 0
	}
	data := s.engine.Script.Reader.ReadFile(path)
	if data == nil {
		data = s.engine.Script.Reader.ReadFile(string(s.engine.Script.EncodeText(path)))
	}
	if len(data) > n {
		data = data[:n]
	}
	copy(unsafe.Slice((*byte)(dst), len(data)), data)
	return len(data)
}

// Audio 取走声音事件，并把归档里的音频物化成真实路径。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return nil
	}
	events := s.engine.Audio()
	for i := range events {
		if events[i].Path == "" {
			continue
		}
		events[i].Path = s.materialize(events[i].Path)
	}
	return events
}

// Text 返回当前对白状态。
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.TextState{}
	}
	return s.engine.TextState()
}

// Choices 返回当前选择肢。
func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return nil
	}
	return s.engine.Choices()
}

// State 返回引擎状态快照。
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.State{}
	}
	return s.engine.State()
}

// TextList 没有可翻译的文本单元（剧本由引擎直接解释）。
func (s *Session) TextList() []core.TextUnit { return nil }

// LastError 返回最近的引擎错误。
func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return ""
	}
	return s.engine.LastError()
}

// CurrentStep 报告最近一次让出状态。
func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

// TextRuns 返回最近一次合成收集的文字。
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return nil
	}
	runs := s.engine.ComposedTextRuns()
	out := make([]core.TextRun, len(runs))
	copy(out, runs)
	return out
}

// NotifyAudioCompleted 把宿主的播放完成回调转给引擎。
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return
	}
	s.engine.NotifyAudioCompleted(channel, voice)
}

// CurrentMovie 返回当前影片的真实路径。
func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.engine.MoviePath == "" {
		return ""
	}
	return s.materialize(s.engine.MoviePath)
}

// MovieSerial 返回影片请求序号。
func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return 0
	}
	return s.engine.MovieSerial
}

// FinishMovie 处理影片播完。
func (s *Session) FinishMovie() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if s.engine.MoviePath == "" {
		return s.step, nil
	}
	return s.finish(s.engine.FinishMovie())
}

// PlaybackMovie publishes the Android player's foreground movie. Yuri's
// Android player allows dismissing the film and ignores the SMPEG loop flag.
func (s *Session) PlaybackMovie() core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.engine.MoviePath == "" {
		return core.PlaybackMovie{}
	}
	return core.PlaybackMovie{
		Path:    s.materialize(s.engine.MoviePath),
		Serial:  uint32(s.engine.MovieSerial),
		Gain:    1,
		KeySkip: true,
	}
}

// Yuri's Android movie is played to completion or dismissed; script execution
// does not inspect the player's position.
func (s *Session) UpdatePlaybackMovie(_, _, _ uint32) {}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	// A late completion from a disposed video must not release the next wait.
	if s.engine.MoviePath == "" || serial != uint32(s.engine.MovieSerial) {
		return s.step, nil
	}
	return s.finish(s.engine.FinishMovie())
}

// materialize 把归档中的媒体写进缓存目录，返回真实文件路径。
// 失败时保留虚拟名，宿主会记录"无法打开"并完成该事件。
func (s *Session) materialize(name string) string {
	if s.media == nil || s.engine == nil || s.engine.Script.Reader == nil {
		return name
	}
	if cached := s.media.cachedPath(name); cached != "" {
		return cached
	}
	data := s.engine.Script.Reader.ReadFile(name)
	if data == nil {
		data = s.engine.Script.Reader.ReadFile(string(s.engine.Script.EncodeText(name)))
	}
	if data == nil {
		return name
	}
	path, err := s.media.Materialize(name, data)
	if err != nil {
		return name
	}
	return path
}
