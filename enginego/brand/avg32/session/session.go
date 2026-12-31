// Package session 是 AVG32 品牌对 core.Engine 的适配层。
//
// 分层:
//   - runtime:解释器 + 系统服务 + 消息窗/菜单(对应 Rust avg32 的 engine.rs);
//   - 本包:打开流程、每帧泵、状态快照、存读档、与 Flutter 的协议搬运;
//   - Flutter:画面呈现、平台字体画文字、平台音频/影片解码。
package session

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"

	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/runtime"
	"kizuna/enginego/core"
)

var errNotOpen = errors.New("avg32: no game is open")

// 指针操作编号与 core 的指针协议一致(见 capabilities.go / dxlib)。
const (
	pointerMove uint32 = iota
	pointerPress
	pointerRelease
	pointerTap
	pointerRight
	pointerCancel
	pointerDrag
)

// noAudioTarget 是"没有具体通道"的哨兵值,与其它品牌一致。
const noAudioTarget uint32 = 0xFFFFFFFF

// Session 实现 core.Engine 及其可选能力。
type Session struct {
	mu sync.Mutex

	engine   *runtime.Engine
	info     core.Info
	step     core.Step
	err      error
	gameDir  string
	cacheDir string
	// mediaDir 是解出的音频/影片写到哪(会话私有缓存)。
	mediaDir string
	opened   bool
	// hostRequest/hostRequestSerial 是引擎请求宿主做的界面动作,
	// 放进 State 由宿主路由;Serial 防重复处理同一条请求。
	hostRequest       string
	hostRequestSerial uint32
}

// New 建会话。
func New() *Session { return &Session{step: core.StepContinue} }

var (
	_ core.Engine                = (*Session)(nil)
	_ core.OpenerExtras          = (*Session)(nil)
	_ core.Closer                = (*Session)(nil)
	_ core.StepReporter          = (*Session)(nil)
	_ core.NamePrompter          = (*Session)(nil)
	_ core.AudioNotifier         = (*Session)(nil)
	_ core.KeyReceiver           = (*Session)(nil)
	_ core.WheelReceiver         = (*Session)(nil)
	_ core.PromptTextSetter      = (*Session)(nil)
	_ core.PlaybackMovieReporter = (*Session)(nil)
	_ core.MovieExposer          = (*Session)(nil)
)

// Open 实现 core.Engine。
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras 打开作品目录。
//
// extraDirs 在 AVG32 里不需要(GAMEEXE.INI 的 #DIRC 已经把资源分布描述全了),
// cacheDir 用来放解出的音频/影片临时文件。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = extraDirs
	if dir == "" {
		return core.Info{}, errNotOpen
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return core.Info{}, fmt.Errorf("avg32: %s is not a directory", dir)
	}
	s.closeLocked()
	engine, err := runtime.Open(dir, runtime.EngineOptions{
		Audio:        true,
		Persist:      true,
		AutoEncoding: true,
	})
	if err != nil {
		return core.Info{}, err
	}
	resolved := engine.Sys.Game.Root
	privateCache := ""
	if cacheDir != "" {
		cache := core.GameCacheDir(cacheDir, resolved)
		if cache != "" && core.EnsureDir(cache) {
			if made, err := os.MkdirTemp(cache, "kizuna-avg32-"); err == nil {
				privateCache = made
			}
		}
	}
	engine.Sys.MediaDir = privateCache
	engine.Sys.Sound.SetMediaDir(privateCache)
	s.engine = engine
	s.gameDir = resolved
	s.cacheDir = privateCache
	s.mediaDir = privateCache
	s.opened = true
	s.err = nil
	s.step = core.StepContinue
	title := engine.Sys.Ini().Caption
	if title == "" {
		title = "AVG32"
	}
	scenes := engine.Sys.Game.SceneNames()
	s.info = core.Info{
		Width:      640,
		Height:     480,
		Title:      title,
		Version:    "AVG32",
		SceneCount: len(scenes),
		EntryCount: 1,
	}
	core.Logf("avg32: opened %s (version %d, %s, %d scenes)", resolved, engine.Sys.Version, nls.Current().Name(), len(scenes))
	return s.info, nil
}

// Close 实现 core.Closer。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	if s.engine != nil {
		s.engine.Shutdown()
	}
	var closeErr error
	if s.cacheDir != "" {
		closeErr = os.RemoveAll(s.cacheDir)
	}
	s.engine = nil
	s.gameDir = ""
	s.cacheDir = ""
	s.mediaDir = ""
	s.opened = false
	return closeErr
}

// Info 返回作品信息。
func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// Start 启动剧本:entry 非 0 时直接跳到该场景(调试/场景选择)。
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry != 0 {
		s.engine.JumpToScene(int32(entry))
	} else {
		s.engine.Restart()
	}
	s.step = s.runLocked()
	return s.step, s.err
}

// Run 执行一帧引擎循环。AVG32 是连续帧引擎:除了选择肢/改名/影片/菜单,
// 其余状态都保持 StepContinue,让宿主按 60fps 继续驱动计时器与过渡。
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	_ = budget
	s.step = s.runLocked()
	return s.step, s.err
}

// Advance 是"点击/回车推进"。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	s.engine.Sys.MouseUp(false)
	s.step = s.runLocked()
	return s.step, s.err
}

// Choose 选择第 index 个选择肢(0 起)。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	s.engine.Choose(int32(index))
	s.step = s.runLocked()
	return s.step, s.err
}

// Pointer 处理指针操作。
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	sys := s.engine.Sys
	switch op {
	case pointerMove, pointerDrag, pointerPress:
		// 原版在松开时决定点击;按下只更新位置。
		sys.MouseMove(x, y)
	case pointerRelease, pointerTap:
		sys.MouseMove(x, y)
		sys.MouseUp(false)
	case pointerRight:
		sys.MouseMove(x, y)
		sys.MouseUp(true)
	case pointerCancel:
		sys.Mouse.Flush()
	}
	s.step = s.runLocked()
	return s.step, s.err
}

// runLocked 推进一帧并汇总当前步。
func (s *Session) runLocked() core.Step {
	if s.engine == nil {
		return core.StepFaulted
	}
	s.engine.Tick()
	s.err = nil
	if warnings := s.engine.Sys.Warnings; len(warnings) > 0 {
		core.Logf("avg32: %s", strings.Join(warnings, "; "))
		s.engine.Sys.Warnings = nil
	}
	for s.engine.HasHostRequest() {
		request := s.engine.HostRequest()
		switch {
		case request.Quit:
			s.hostRequest = "exit"
			s.hostRequestSerial++
		case request.IsToggle:
			// Android 宿主天然全屏;仍把请求透传,让桌面/调试宿主处理。
			s.hostRequest = "fullscreen"
			s.hostRequestSerial++
		}
	}
	switch {
	case !s.engine.Running():
		return core.StepFinished
	case s.engine.MovieWaiting():
		return core.StepAwaitMovie
	case s.engine.SelectionActive():
		return core.StepAwaitChoice
	case s.engine.Sys.NameInput != nil:
		return core.StepAwaitName
	case s.engine.Sys.Menu != nil || s.engine.Sys.BacklogView != nil:
		return core.StepAwaitInput
	default:
		return core.StepContinue
	}
}

// CurrentStep 实现 core.StepReporter。
func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

// Compose 把当前帧写进宿主缓冲(RGBA8;capi 会按协议换成 BGRA)。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return false, errNotOpen
	}
	frame := s.engine.FrameRGBA()
	size := len(frame)
	if dst == nil || n < size {
		return false, nil
	}
	out := unsafe.Slice((*byte)(dst), n)
	copy(out[:size], frame)
	return true, nil
}

// Audio 取走自上次调用以来的音频事件。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	events := s.engine.Sys.SoundEvents()
	out := make([]core.AudioEvent, 0, len(events))
	for _, event := range events {
		coreEvent := core.AudioEvent{
			Kind:     uint32(event.Kind),
			Path:     event.Path,
			Volume:   event.Volume,
			Loop:     event.Loop,
			Channel:  noAudioTarget,
			Serial:   event.Serial,
			FadeInMS: event.FadeMS,
		}
		if event.LoopEndMS > event.LoopStartMS {
			coreEvent.HasLoopRegion = true
			coreEvent.LoopStartMS = event.LoopStartMS
			coreEvent.LoopEndMS = event.LoopEndMS
		}
		if event.Channel >= 0 {
			coreEvent.Channel = uint32(event.Channel)
		}
		if event.Kind == 8 {
			coreEvent.Frames = event.FadeMS
		}
		out = append(out, coreEvent)
	}
	return out
}

// NotifyAudioCompleted 实现 core.AudioNotifier。
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return
	}
	s.engine.Sys.Sound.NotifyCompleted(file, voice, channel, 0)
}

// SubmitName 实现 core.NamePrompter。
func (s *Session) SubmitName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return false
	}
	return s.engine.Sys.SubmitName(name)
}

// SetPromptText 实现 core.PromptTextSetter:宿主 IME 的编辑文字直接进引擎
// 自绘的输入框。
func (s *Session) SetPromptText(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return
	}
	s.engine.Sys.SetNameInputText(text)
}

// Text 返回当前消息文本(引擎自绘窗口时只用于日志/回想)。
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.TextState{}
	}
	return core.TextState{Text: s.engine.VisibleMessageText()}
}

// Choices 返回当前选择肢。
func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	items := s.engine.ChoiceItems()
	out := make([]core.Choice, 0, len(items))
	for _, item := range items {
		out = append(out, core.Choice{
			Name:     nls.Decode(item.Text),
			Value:    item.ID,
			Disabled: item.Enable == 0,
		})
	}
	return out
}

// State 汇总宿主关心的状态。
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.State{}
	}
	sys := s.engine.Sys
	visible, backlog, replay, awaitingName, namePrompt := sys.StepState()
	state := core.State{
		Bgm:                  sys.BgmName(),
		PC:                   uint32(s.engine.Scenario().Pos),
		Scene:                uint32(s.engine.Scenario().Seen),
		MessageWindowVisible: visible,
		// AVG32 自己画消息窗(PDT 边框 + 文字 run),宿主不要再叠 Flutter 的
		// MessageBox/Choices 覆盖层;交互仍走 Pointer。
		EngineMessageWindow: true,
		AwaitingName:        awaitingName,
		NamePrompt:          namePrompt,
		BackLogActive:       backlog,
		ReplayActive:        replay,
		// 改名框由引擎自己画进帧(menu.go 的覆盖层),宿主只保留透明 IME 层,
		// 否则 Flutter 的 NameDialog 会和引擎画的框叠成两层。
		EnginePrompt: awaitingName,
	}
	if sys.SkipMode {
		state.PlaybackModes |= core.PlaybackModeSkip
	}
	state.HostRequest = s.hostRequest
	state.HostRequestSerial = s.hostRequestSerial
	return state
}

// Slots 返回存档槽位摘要。
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	slots := s.engine.Sys.Slots
	out := make([]core.Slot, 0, len(slots))
	for index, slot := range slots {
		entry := core.Slot{Index: uint32(index), Exists: slot.Valid}
		if slot.Valid {
			entry.Title = nls.Decode(slot.Title)
			entry.SavedAt = fmt.Sprintf("%02d/%02d %02d:%02d", slot.Month, slot.Day, slot.Hour, slot.Minute)
		}
		out = append(out, entry)
	}
	return out
}

// Save 存到槽位。
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return errNotOpen
	}
	_ = title
	scn := s.engine.Scenario()
	s.engine.Sys.Save(int32(slot), scn.LastSaveSeen, scn.LastSavePos)
	return nil
}

// Load 读档。
func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	if !s.engine.LoadSlot(int32(slot)) {
		return s.step, fmt.Errorf("avg32: slot %d is empty", slot)
	}
	s.step = s.runLocked()
	return s.step, s.err
}

// Scenes 返回可鉴赏场景。AVG32 没有统一的鉴赏目录,返回空表。
func (s *Session) Scenes() []core.Scene { return nil }

// TextList 返回附带文本单元(AVG32 没有)。
func (s *Session) TextList() []core.TextUnit { return nil }

// AssetSize 返回资源大小。AVG32 的帧走位图协议,不需要纹理资源。
func (s *Session) AssetSize(path string) int { return 0 }

// ReadAsset 读取资源。AVG32 的帧走位图协议,不需要纹理资源。
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int { return 0 }

// LastError 返回最近一次错误。
func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err.Error()
	}
	return ""
}

// KeyReceiver:把宿主的键码映射成 AVG32 的按键。
//
// 键码沿用 PC 扫描码语义(与 dxlib 同一套):0x0d 回车、0x1b ESC、0x20 空格、
// 0x08 退格、0x21/0x22 PageUp/PageDown、0x25..0x28 方向键。第 16 位是抬起标志,
// AVG32 的按键是离散动作,只处理按下沿。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	const keyUpFlag = 1 << 16
	if code&keyUpFlag == 0 {
		key, ok := mapKey(code)
		if ok {
			s.engine.Sys.KeyDown(key)
		}
	}
	s.step = s.runLocked()
	return s.step, s.err
}

// mapKey 把宿主键码映射成 AVG32 的 Key。
func mapKey(code uint32) (runtime.Key, bool) {
	switch code & 0xffff {
	case 0x0d:
		return runtime.KeyEnter, true
	case 0x1b:
		return runtime.KeyEscape, true
	case 0x20:
		return runtime.KeySpace, true
	case 0x08:
		return runtime.KeyBackspace, true
	case 0x21:
		return runtime.KeyPageUp, true
	case 0x22:
		return runtime.KeyPageDown, true
	case 0x25:
		return runtime.KeyLeft, true
	case 0x26:
		return runtime.KeyUp, true
	case 0x27:
		return runtime.KeyRight, true
	case 0x28:
		return runtime.KeyDown, true
	}
	return 0, false
}

// WheelReceiver:滚轮。正 delta 是向下(与 dxlib 一致),AVG32 的 up 表示向上。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	s.engine.Sys.Wheel(delta < 0)
	s.step = s.runLocked()
	return s.step, s.err
}

// PlaybackMovie 实现 core.PlaybackMovieReporter:把脚本请求的影片交给宿主解码。
func (s *Session) PlaybackMovie() core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.PlaybackMovie{}
	}
	path, rect, looped, serial, ok := s.engine.CurrentMovie()
	if !ok {
		return core.PlaybackMovie{}
	}
	return core.PlaybackMovie{
		Path:    path,
		Serial:  uint32(serial),
		Gain:    1,
		Loop:    looped,
		X:       rect.X1,
		Y:       rect.Y1,
		W:       rect.X2 - rect.X1 + 1,
		H:       rect.Y2 - rect.Y1 + 1,
		KeySkip: s.engine.Scenario().MovieKeySkip(),
	}
}

// UpdatePlaybackMovie 记录宿主播放进度(AVG32 不依赖进度,留空)。
func (s *Session) UpdatePlaybackMovie(serial, positionMS, loops uint32) {}

// FinishPlaybackMovie 在宿主播完影片后继续脚本。
func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	// A decoder can report completion after the script has already replaced
	// its movie. Only the movie that issued this serial can resume the script.
	_, _, _, current, active := s.engine.CurrentMovie()
	if !active || uint32(current) != serial {
		return s.step, nil
	}
	s.engine.FinishMovie()
	s.step = s.runLocked()
	return s.step, s.err
}

// MovieSerial 返回当前影片请求序号(宿主判断"是不是新的一条")。
func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return 0
	}
	_, _, _, serial, ok := s.engine.CurrentMovie()
	if !ok {
		return 0
	}
	return int(serial)
}

// CurrentMovie 返回待播影片的绝对路径(空串表示当前没有影片)。
func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return ""
	}
	path, _, _, _, ok := s.engine.CurrentMovie()
	if !ok {
		return ""
	}
	return path
}
