package session

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"kizuna/enginego/brand/minori/engine"
	"kizuna/enginego/core"
)

var errNotOpen = errors.New("minori: session is not open")

// Session 是 core.Engine 的 Minori 适配层。
//
// 品牌逻辑全部在 engine.Runtime；本类型只做生命周期、Info 缓存和可选接口
// 转发。capi 已按 handle 串行化所有 op，所以这里不额外加锁。
type Session struct {
	runtime *engine.Runtime
	info    core.Info
	tempDir string
}

var (
	_ core.Engine                       = (*Session)(nil)
	_ core.OpenerExtras                 = (*Session)(nil)
	_ core.Closer                       = (*Session)(nil)
	_ core.StepReporter                 = (*Session)(nil)
	_ core.TextRunReporter              = (*Session)(nil)
	_ core.PlaybackFrameDriver          = (*Session)(nil)
	_ core.PlaybackMovieReporter        = (*Session)(nil)
	_ core.TitleMenuExposer             = (*Session)(nil)
	_ core.SlotPreviewer                = (*Session)(nil)
	_ core.KeyReceiver                  = (*Session)(nil)
	_ core.WheelReceiver                = (*Session)(nil)
	_ core.OptionSetter                 = (*Session)(nil)
	_ core.Checkpointer                 = (*Session)(nil)
	_ core.MovieExposer                 = (*Session)(nil)
	_ core.MovieFinisher                = (*Session)(nil)
	_ core.MovieGainExposer             = (*Session)(nil)
	_ core.GalleryComposer              = (*Session)(nil)
	_ core.GalleryUnlocker              = (*Session)(nil)
	_ core.PlaybackSurfaceMovieReporter = (*Session)(nil)
)

// New 建一个未打开的会话。
func New() *Session { return &Session{} }

// Open 实现 core.Engine；没有缓存目录时用临时目录。
func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

// OpenExtras 挂载 PAZ 并建立运行时。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	root, ok := FindGameDir(dir)
	if !ok {
		return core.Info{}, errNotOpen
	}
	if s.runtime != nil {
		_ = s.runtime.Close()
		s.runtime = nil
	}
	if cacheDir == "" {
		// 游戏目录只读：没有宿主缓存目录时落到系统临时目录，并在 Close 删除。
		temp, err := os.MkdirTemp("", "kizuna-minori-")
		if err != nil {
			return core.Info{}, err
		}
		cacheDir, s.tempDir = temp, temp
	}
	saveDir := filepath.Join(core.GameCacheDir(cacheDir, root), "minori")
	// extraDirs 属于多光盘资源根；Minori 的 PAZ 都在数据根下，override 由
	// override/ 子目录或 Config.OverrideDir 表达，这里不把额外根当覆盖层。
	runtime, err := engine.Open(engine.Config{
		Root: root, CacheDir: cacheDir, SaveDir: saveDir,
	})
	if err != nil {
		return core.Info{}, err
	}
	s.runtime = runtime
	s.info = runtime.Info()
	return s.info, nil
}

// Info 返回打开时的元数据。
func (s *Session) Info() core.Info { return s.info }

func (s *Session) Start(entry uint32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Start(entry)
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Run(budget)
}

func (s *Session) Advance() (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Advance()
}

func (s *Session) Choose(index uint32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Choose(index)
}

func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Pointer(op, x, y)
}

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	if s.runtime == nil {
		return false, errNotOpen
	}
	return s.runtime.Compose(dst, n)
}

func (s *Session) Scenes() []core.Scene {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.Scenes()
}

func (s *Session) Slots() []core.Slot {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.Slots()
}

func (s *Session) Save(slot uint32, title string) error {
	if s.runtime == nil {
		return errNotOpen
	}
	return s.runtime.Save(slot, title)
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Load(slot)
}

func (s *Session) AssetSize(path string) int {
	if s.runtime == nil {
		return 0
	}
	return s.runtime.AssetSize(path)
}

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	if s.runtime == nil {
		return 0
	}
	return s.runtime.ReadAsset(path, dst, n)
}

func (s *Session) Audio() []core.AudioEvent {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.Audio()
}

func (s *Session) Text() core.TextState {
	if s.runtime == nil {
		return core.TextState{}
	}
	return s.runtime.Text()
}

func (s *Session) Choices() []core.Choice {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.Choices()
}

func (s *Session) State() core.State {
	if s.runtime == nil {
		return core.State{}
	}
	return s.runtime.State()
}

func (s *Session) TextList() []core.TextUnit {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.TextList()
}

func (s *Session) LastError() string {
	if s.runtime == nil {
		return errNotOpen.Error()
	}
	return s.runtime.LastError()
}

// Close 落盘全局状态并释放封包。
func (s *Session) Close() error {
	if s.runtime == nil {
		return nil
	}
	err := s.runtime.Close()
	s.runtime = nil
	if s.tempDir != "" {
		_ = os.RemoveAll(s.tempDir)
		s.tempDir = ""
	}
	return err
}

// ---- 可选能力 ----

func (s *Session) CurrentStep() core.Step {
	if s.runtime == nil {
		return core.StepFaulted
	}
	return s.runtime.CurrentStep()
}

func (s *Session) TextRuns() []core.TextRun {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.TextRuns()
}

func (s *Session) RunPlaybackFrame(input core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	if s.runtime == nil {
		return core.StepFaulted, false, errNotOpen
	}
	return s.runtime.RunPlaybackFrame(input, auto, skip)
}

func (s *Session) PlaybackMovie() core.PlaybackMovie {
	if s.runtime == nil {
		return core.PlaybackMovie{}
	}
	return s.runtime.PlaybackMovie()
}

func (s *Session) UpdatePlaybackMovie(serial, positionMS, loops uint32) {
	if s.runtime != nil {
		s.runtime.UpdatePlaybackMovie(serial, positionMS, loops)
	}
}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.FinishPlaybackMovie(serial)
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.TitleMenu()
}

func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.SelectTitleItem(key)
}

func (s *Session) SetOption(option uint32, active bool) {
	if s.runtime != nil {
		s.runtime.SetOption(option, active)
	}
}

func (s *Session) PressKey(code uint32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.PressKey(code)
}

func (s *Session) Wheel(delta int32) (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.Wheel(delta)
}

func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	if s.runtime == nil {
		return core.SlotPreview{}, false
	}
	return s.runtime.PreviewSlot(slot)
}

func (s *Session) Checkpoint() error {
	if s.runtime == nil {
		return errNotOpen
	}
	return s.runtime.Checkpoint()
}

func (s *Session) PlaybackMenuOwnsPointer() bool {
	return s.runtime == nil || s.runtime.PlaybackMenuOwnsPointer()
}

func (s *Session) PlaybackTextPresentationPending() bool {
	return s.runtime != nil && s.runtime.PlaybackTextPresentationPending()
}

func (s *Session) PlaybackNativeCursorHidden() bool {
	return s.runtime != nil && s.runtime.PlaybackNativeCursorHidden()
}

func (s *Session) CurrentMovie() string {
	if s.runtime == nil {
		return ""
	}
	return s.runtime.CurrentMovie()
}

func (s *Session) MovieSerial() int {
	if s.runtime == nil {
		return 0
	}
	return s.runtime.MovieSerial()
}

func (s *Session) MovieAudioGain() float64 {
	if s.runtime == nil {
		return 1
	}
	return s.runtime.MovieAudioGain()
}

func (s *Session) FinishMovie() (core.Step, error) {
	if s.runtime == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.runtime.FinishMovie()
}

// ---- 鉴赏目录 ----

func (s *Session) CgGroups() []core.CgGroup {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.CgGroups()
}

func (s *Session) ComposeImages(names []string) (core.Frame, bool) {
	if s.runtime == nil {
		return core.Frame{}, false
	}
	return s.runtime.ComposeImages(names)
}

func (s *Session) SelectFrame(name string) (core.Frame, bool) {
	if s.runtime == nil {
		return core.Frame{}, false
	}
	return s.runtime.SelectFrame(name)
}

func (s *Session) SetPreview(frame core.Frame) {
	if s.runtime != nil {
		s.runtime.SetPreview(frame)
	}
}

func (s *Session) CgUnlockedByName(name string) bool {
	return s.runtime != nil && s.runtime.CgUnlockedByName(name)
}

func (s *Session) SceneUnlocked(index int) bool {
	return s.runtime == nil || s.runtime.SceneUnlocked(index)
}

// ---- 图层内嵌影片 ----

func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.PlaybackSurfaceMovies()
}

func (s *Session) SubmitMoviePixels(serial, position, loops uint32, width, height int, rgba []byte) bool {
	if s.runtime == nil {
		return false
	}
	return s.runtime.SubmitMoviePixels(serial, position, loops, width, height, rgba)
}


// Audio completion is forwarded to the game runtime; the serial distinguishes
// two consecutive plays of the same voice file.
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	if s.runtime != nil { s.runtime.NotifyAudioInstanceCompleted(file,voice,channel,0) }
}

func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	if s.runtime != nil { s.runtime.NotifyAudioInstanceCompleted(file,voice,channel,serial) }
}
