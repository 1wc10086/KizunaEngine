package core

import "unsafe"

// RasterFrameComposer supports one scheduled VM tick and a retained raster
// sample. An unchanged sample leaves dst untouched and keeps the host bitmap.
type RasterFrameComposer interface {
	ComposeFrame(dst unsafe.Pointer, n int) (dirty bool, err error)
}

type OpenerExtras interface {
	OpenExtras(dir string, extraDirs []string, cacheDir string) (Info, error)
}

// DirectoryEngineFactory chooses a runtime when one registered brand ships
// distinct VM formats. The public brand ID remains stable for library entries.
type DirectoryEngineFactory interface {
	NewForDirectory(dir string) Engine
}

// YurisLaunchOptions carries optional host preferences, not in-game save data.
// Zero values keep the game's automatic codec/font selection and engine FPS.
type YurisLaunchOptions struct {
	Patch             string
	DefaultFontFamily string
	InitialFPS        uint32
}

type YurisLaunchOpener interface {
	OpenWithYurisOptions(dir string, extraDirs []string, cacheDir string, options YurisLaunchOptions) (Info, error)
}

type PlaybackInputKind uint32

// PointerCancelPress clears a captured Siglus press without delivering a
// decide edge to the script. The Android view sends it on pointer cancellation.
const PointerCancelPress uint32 = 7

const (
	PlaybackNoInput PlaybackInputKind = iota
	PlaybackPointer
	PlaybackKey
	PlaybackWheel
	PlaybackAdvance
	PlaybackReleaseAll
)

// PlaybackInput carries at most one discrete action. Cursor motion may be
// coalesced; buttons must be sampled in order, not collapsed into a final state.
type PlaybackInput struct {
	Kind      PlaybackInputKind
	PointerOp uint32
	HasCursor bool
	X, Y      int32
	Key       uint32
	Wheel     int32
	// PausedMS is the elapsed foreground pause reported on ReleaseAll only.
	PausedMS uint32
	// GPUDrawList reports that the host requested a GPU command list.
	GPUDrawList bool
}

// PlaybackFrameDriver is optional. A false acceptance asks the host to keep
// the same action for the next display tick, e.g. while sampling a release.
type PlaybackFrameDriver interface {
	RunPlaybackFrame(input PlaybackInput, auto, skip bool) (step Step, accepted bool, err error)
}

// PlaybackPointerOwner reports when the engine's menu owns pointer delivery.
type PlaybackPointerOwner interface {
	PlaybackMenuOwnsPointer() bool
}

// PlaybackTextPresenter distinguishes an accepted fast-reveal request from the
// frame that actually paints its ending. It never changes script input state.
type PlaybackTextPresenter interface {
	PlaybackTextPresentationPending() bool
}

// PlaybackCursorPresenter lets an engine hide the platform cursor when it
// draws its own or when a game script has disabled it.
type PlaybackCursorPresenter interface {
	PlaybackNativeCursorHidden() bool
}

type NamePrompter interface {
	SubmitName(name string) bool
}

// YesNoPrompter 处理原引擎的 GetYesNoMessage。必须和 NamePrompter 分开：
// SubmitName 传任意字符串，而 yes/no 只能落成 1/0，混用会把确认框的
// 回答写进变量成 "はい" 之类的字符串，脚本的 ==0 判断就不可靠了。
type YesNoPrompter interface {
	SubmitYesNo(yes bool) bool
}

type AudioNotifier interface {
	NotifyAudioCompleted(file string, voice bool, channel uint32)
}

type MapButton struct {
	Index  uint32
	Image  string
	X      int32
	Y      int32
	Width  uint32
	Height uint32
	Value  int32
	Label  string
}

type MapExposer interface {
	MapButtons() []MapButton
	MapMask() (bool, int, int)
}

type SelectItem struct {
	Index        uint32
	Text         string
	Frame        string
	X            int32
	Y            int32
	Width        uint32
	Height       uint32
	TextX        int32
	TextY        int32
	Alignment    uint32
	DefaultColor uint32
	SelectColor  uint32
}

type SelectItemExposer interface {
	SelectItems() []SelectItem
}

type CgGroup struct {
	Name     string
	Variants [][]string
}

type SlotPreview struct {
	SavedAt string
	Summary string
	Speaker string
	Text    string
	Thumb   Frame
}

type GalleryComposer interface {
	ComposeImages(names []string) (Frame, bool)
	SetPreview(f Frame)
	SelectFrame(name string) (Frame, bool)
	CgGroups() []CgGroup
}

// GalleryUnlocker 暴露"鉴赏条目是否已解锁"。
//
// 解锁状态来自原引擎的全局存档（common.dat），不是我们自己的槽位存档；
// 因此单独一个接口，而不是塞进 CgGroup：布局（分组/变体）和解锁状态
// 来自两份完全不同的数据源，混在一起会让任何一方变化都要动同一个结构。
type GalleryUnlocker interface {
	// CgUnlockedByName 按图片名查询（cg.dat 名字表里的名字）。
	// 用名字而不是下标：宿主拿到的变体就是名字列表，让它去关心名字表下标
	// 只会把引擎内部的目录布局泄漏到协议层。
	CgUnlockedByName(name string) bool
	// SceneUnlocked 按 scene.dat 行序查询。
	SceneUnlocked(index int) bool
}

type SlotPreviewer interface {
	PreviewSlot(slot uint32) (SlotPreview, bool)
}

type OptionSetter interface {
	SetOption(key uint32, value bool)
}

// TitleMenu 是"主界面（标题菜单）"的抽象。Flutter 侧不关心品牌怎么实现，
// 只按项数画按钮、把点击回传给引擎。
type TitleMenuItem struct {
	Key    string
	Label  string
	X      int32
	Y      int32
	Width  uint32
	Height uint32
	// Enabled=false 表示这一项当前不可用（例如没有存档时的"继续游戏"）。
	Enabled bool
}

// MovieExposer 暴露"当前该播的影片文件"给宿主。
//
// 影片解码必须交给平台能力（Android 上是 fvp/libmdk 的 MediaCodec 通路），
// 引擎侧的 Go 代码不该自己解 MPEG-1；所以只把绝对路径交出去，
// 播完由宿主回调 Advance 继续脚本。
type MovieExposer interface {
	// CurrentMovie 返回待播影片的绝对路径；空串表示当前没有影片。
	CurrentMovie() string
	// MovieSerial 返回影片请求序号，宿主据此判断"是不是新的一条"。
	MovieSerial() int
}

// MovieFinisher 处理"影片播完"的后续。引擎区分标题 OP（回主界面）
// 与剧本影片（继续脚本），宿主不必知道这个差别。
type MovieFinisher interface {
	FinishMovie() (Step, error)
}

// MovieGainExposer 由能给出影片音轨增益的引擎实现（可选能力）。
//
// 宿主播放器（fvp/fvp 的 VideoPlayerController）的 setVolume 接受 0..1，
// 而原引擎的 `MOVIE[VOLUME]` 是 0..256 原值。不做换算就等于把 128 当成
// 128 倍音量。没有实现此接口的品牌（老品牌用固定增益）继续按 1.0 处理，
// 因此这是一个纯增量的可选接口，不改变既有行为。
type MovieGainExposer interface {
	// MovieAudioGain 返回当前影片音轨增益（0..1）；无影片时返回 1.0。
	MovieAudioGain() float64
}

// PlaybackMovie carries controls for a movie whose script keeps ticking.
// Serial identifies each playback, including a restart of the same file.
type PlaybackMovie struct {
	Path    string
	Serial  uint32
	StartMS uint32
	Gain    float64
	Paused  bool
	Loop    bool
	// X/Y/W/H 是影片在引擎坐标系中的矩形（Siglus 全局 MOV.PLAY 的
	// x,y,w,h）。W/H<=0 表示旧行为：全屏居中。对象电影矩形已由舞台
	// 仿射表达，不填这里。
	X, Y, W, H int32
	// KeySkip 为真才允许玩家点击跳过（PLAY_WAIT 不可跳、PLAY_WAIT_KEY
	// 可跳）。宿主据此决定是否显示跳过按钮。
	KeySkip bool
	// PicH/CodedH 是 OMV 的显示高/编码高（编码含底部 alpha 行）。
	// CodedH>PicH 时宿主应裁掉底部 alpha 条带，只显示 PicH 行。
	PicH, CodedH int32
}

type PlaybackMovieReporter interface {
	PlaybackMovie() PlaybackMovie
	UpdatePlaybackMovie(serial, positionMS, loops uint32)
	FinishPlaybackMovie(serial uint32) (Step, error)
}

type TitleMenuExposer interface {
	// TitleMenu 返回当前主界面菜单项；空切片表示当前不在主界面。
	TitleMenu() []TitleMenuItem
	// SelectTitleItem 处理主界面点击，key 取自 TitleMenuItem.Key。
	SelectTitleItem(key string) (Step, error)
}

type KeyReceiver interface {
	PressKey(code uint32) (Step, error)
}

type WheelReceiver interface {
	Wheel(delta int32) (Step, error)
}

type Closer interface {
	Close() error
}

// Checkpointer persists engine settings without advancing or closing a game.
type Checkpointer interface {
	Checkpoint() error
}

// StepReporter 暴露引擎"当前步"而不推进脚本。OpFrame 用它和 text/state/audio 一起在
// 一次 RPC 里返回；未实现的品牌该字段写 StepContinue。
type StepReporter interface {
	CurrentStep() Step
}

// TextRunReporter 暴露最后一次 Compose 收集到的文字。文字在合成阶段产生
// （对话框、菜单、幻灯片都按帧布局），因此不能在 OpFrame 里临时重算：
// 宿主拿到的是与刚发布的那一帧严格对应的文字列表。
type TextRunReporter interface {
	TextRuns() []TextRun
}

// TextRunSink 由支持文字覆盖的引擎实现。Compose 开始时清空，绘制文字时
// 追加；引擎内部按帧保存，宿主每帧取一次。
type TextRunSink interface {
	ResetTextRuns()
	AppendTextRun(run TextRun)
}

// PlaybackSurfaceMovieReporter exposes concurrent decoder requests for
// engines that use video as a source texture in their own compositing.
type PlaybackSurfaceMovieReporter interface {
	PlaybackSurfaceMovies() []PlaybackMovie
	SubmitMoviePixels(serial, position, loops uint32, width, height int, rgba []byte) bool
}

// AudioPosition reports the position of a specific decoder instance at save time.
type AudioPosition struct {
	Channel, Serial, PositionMS uint32
}

type SlotMediaSaver interface {
	SaveWithMedia(slot uint32, title string, audio []AudioPosition, movies []PlaybackMoviePosition) error
}

type PlaybackMoviePosition struct {
	Serial, PositionMS, Loops uint32
}

type SerialAudioNotifier interface {
	NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32)
}
