package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/minori/backlog"
	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/imagefx"
	"kizuna/enginego/brand/minori/save"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/state"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/brand/minori/vfs"
	"kizuna/enginego/brand/minori/vm"
	"kizuna/enginego/core"
)

// ErrClosed 表示运行时会话已经关闭。
var ErrClosed = errors.New("minori: runtime is closed")

// Config 是打开一部 Minori 作品所需的宿主参数。
type Config struct {
	Root        string
	OverrideDir string
	CacheDir    string
	SaveDir     string
	Language    string
	Profile     string
	Strict      bool
}

// Runtime 是一部正在运行的 Minori 作品。
//
// 它把参考实现的 Engine 拆成可测试的 Go 类型：VM 执行脚本，Host 把指令写进
// Stage 和音频命令，Runtime 负责时钟、标题/游戏阶段、存读档与宿主协议。
// 平台窗口、解码器和最终字形绘制不在这一层。
type Runtime struct {
	Vfs       *vfs.Vfs
	Scene     *stage.Scene
	Host      *Host
	VM        *vm.Vm[*Host]
	Settings  *state.Settings
	Global    *GlobalState
	SlotStore *save.Store

	Root     string
	CacheDir string
	SaveDir  string
	Profile  vfs.GameProfile
	Width    int
	Height   int

	Phase Phase
	step  core.Step

	surface *gfx.Surface
	shown   []byte
	frameNo uint64

	textRuns  []core.TextRun
	collector TextCollector
	font *nativeFont

	audioPending []core.AudioEvent
	audioPaths   map[string]string
	audioSerial uint32
	audioChannels map[uint32]uint32
	audioNextChannel uint32

	movie          MovieCue
	movieActive    bool
	moviePath      string
	movieAudioPath string
	movieSerial    uint32
	moviePosition  uint32
	movieLoops     uint32
	movieSubtitle *format.AssSubtitle
	movieFrame *gfx.Image
	movieFailed bool

	request       string
	requestSerial uint32

	auto     bool
	autoTicks uint32
	skip     bool
	ctrlHeld bool

	backlogOpen   bool
	backlogView   *backlog.View
	backlogDrag   bool
	messageHidden bool
	choices       []format.SelectChoice
	cursorX       int32
	cursorY       int32

	titleAssets    TitleAssets
	memoriesAssets MemoriesAssets
	titleHasOp     bool
	titleFade uint32
	titleHasClear  bool
	memoriesUnlock bool

	lastTick      time.Time
	tickAccum     uint64
	endingFlags map[string]struct{}
	returnToMemories bool
	stageAnimations map[string]*stageAnimation
	fxStore *imagefx.FxResourceStore
	animationScene *stage.Scene
	voiceSerial uint32
	voicePath string
	voicePlaying bool
	voiceTicks uint64
	voiceEnvelope []uint32
	voiceBlockTicks float64
	musicSerial uint32
	musicPath string
	musicTicks uint64
	lastErr       string
	closed        bool
	cgDirty       bool
	cachedAsset   assetCache
	nativeSlots   map[uint32]string
	preview       core.Frame
	solid         *gfx.Image
	selectHover   int
	selectPressed int

	// 图层内嵌视频：文件键 -> 已解码帧；serial 由宿主回传像素时反查文件。
	layerMovieFrames     map[string]*gfx.Image
	layerMovieSerials    map[string]uint32
	layerMovieFiles      map[uint32]string
	layerMovieNextSerial uint32

	// 多路线作品的标题路线选择：有可靠推导结果时才进入，选择肢由宿主绘制。
	routes      []ui.Route
	routeActive bool
	routeHover  int
	routePressed int
	routeUI *ui.SubdirRouteSelect
	ask *ui.SubdirAsk
	confirm *ui.SubdirConfirm

	// 游戏内右键菜单：用引擎自己画的选项条，不依赖宿主的工具栏。
	gameMenuActive bool
	gameMenuHover  int
	gameMenuItems  []GameMenuItem
	nativeGameMenu *ui.SubdirRClickMenu
	sideMenu ui.SubdirSideMenu
	nativeSideMenu bool
	nativeCornerMenu bool
	cornerMenu ui.CornerMenu
	backlogLayout *ui.SubdirBacklogLayout
	backlogRows []backlogRow
}

// GameMenuItem 是右键菜单的一项。
type GameMenuItem struct {
	Key   string
	Label string
}

// Open 挂载游戏并准备运行时；此时还停在标题，不执行游戏脚本。
func Open(cfg Config) (*Runtime, error) {
	if cfg.Root == "" {
		return nil, errors.New("minori: empty root")
	}
	v, err := vfs.OpenWithOptions(vfs.Options{
		Root: cfg.Root, OverrideDir: cfg.OverrideDir, CacheDir: cfg.CacheDir,
		Language: cfg.Language, Profile: cfg.Profile, Strict: cfg.Strict,
	})
	if err != nil {
		return nil, err
	}
	saveDir := cfg.SaveDir
	if saveDir == "" {
		base := cfg.CacheDir
		if base == "" {
			base = os.TempDir()
		}
		saveDir = filepath.Join(base, "minori")
	}
	global := LoadGlobalState(saveDir)
	scene := stage.NewScene()
	host := NewHost(v, scene, &global.Settings, global.Read, global.Cg)
	r := &Runtime{
		Vfs: v, Scene: scene, Host: host, Settings: &global.Settings,
		Global: global, SlotStore: save.New(saveDir),
		Root: cfg.Root, CacheDir: cfg.CacheDir, SaveDir: saveDir,
		Profile: v.Profile(), Phase: TitlePhase(), step: core.StepAwaitTitle,
		audioPaths:        map[string]string{},
		nativeSlots:       map[uint32]string{},
		layerMovieFrames:  map[string]*gfx.Image{},
		layerMovieSerials: map[string]uint32{},
		layerMovieFiles:   map[uint32]string{},
		selectHover:       -1, selectPressed: -1,
		lastTick: time.Now(),
	}
	host.Audio = NewAudioMixer(r.Settings)
	host.VoiceKeys = ui.DeriveVoiceKeys(v.GameExecutables(), v.EntryNames("voice"))
	r.Settings.EnsureVoiceKeys(host.VoiceKeys)
	host.Audio.voiceKeys = host.VoiceKeys
	host.Strict = cfg.Strict
	host.OnVoicePlaying = func() bool { return r.voicePlaying && host.Audio.Voice() != "" }
	host.OnMovie = r.onMovie
	host.OnCgUnlock = func(string) { r.cgDirty = true }

	canvasW, canvasH := int(r.Profile.Canvas[0]), int(r.Profile.Canvas[1])
	if detected, ok := uiDetectCanvas(v); ok {
		canvasW, canvasH = int(detected[0]), int(detected[1])
	}
	if canvasW < 320 || canvasH < 240 {
		canvasW, canvasH = 1024, 640
	}
	r.Width, r.Height = canvasW, canvasH
	stage.SetCanvas(int32(canvasW), int32(canvasH))
	r.surface = gfx.NewSurface(canvasW, canvasH)
	r.surface.Clear()

	if len(v.GameExecutables()) > 0 {
		// HSE 通道只在原程序确实带 volumeHSE 时启用；否则第 4 行音量
		// 会被误当成 H 场景音效。
		on := false
		for _, exe := range v.GameExecutables() {
			if strings.Contains(string(exe), "volumeHSE") {
				on = true
				break
			}
		}
		state.SetHSEChannel(on)
	}
	if err := r.restartVM(r.Profile.EntryScript); err != nil {
		_ = v.Close()
		return nil, err
	}
	r.nativeSlots = discoverNativeSlots(r.Root, r.SaveDir)
	r.loadNativeFont()
	r.refreshTitleAssets()
	r.nativeSideMenu = r.image("sidemenu/baseAuto.png") != nil && r.image("sidemenu/baseSkip.png") != nil
	r.nativeCornerMenu=!r.nativeSideMenu && (r.image("gameMenuBack.png")!=nil || r.image("gameMenuBackAuto.png")!=nil)
	return r, nil
}

// uiDetectCanvas 用界面整屏图的尺寸推导画布，和参考 layout.rs 相同。
func uiDetectCanvas(v *vfs.Vfs) ([2]uint32, bool) {
	return uiDetectCanvasFrom(func(name string) (uint32, uint32, bool) {
		if img := v.Image(name); img != nil {
			return uint32(img.W), uint32(img.H), true
		}
		return 0, 0, false
	})
}

// uiDetectCanvasFrom 单独出来便于测试；真正实现在 ui 包，这里只做桥接。
func uiDetectCanvasFrom(sizeOf func(string) (uint32, uint32, bool)) ([2]uint32, bool) {
	return ui.DetectCanvas(sizeOf)
}

// restartVM 以同一个 Host 重新开始一个脚本，并灌入全局进度。
func (r *Runtime) restartVM(script string) error {
	if r.Vfs == nil {
		return ErrClosed
	}
	ir := r.Vfs.Script(strings.ToLower(script))
	if ir == nil {
		return fmt.Errorf("minori: cannot load entry script %q", script)
	}
	r.VM = vm.NewVm(r.Host, strings.ToLower(script), *ir)
	r.VM.SeedGlobals(r.Global.Seed())
	r.choices = nil
	return nil
}

// Start 实现 core.Engine：标题阶段只回到标题，entry 非零时直接进入指定脚本。
func (r *Runtime) Start(entry uint32) (core.Step, error) {
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	if entry != 0 {
		if err := r.restartVM(r.scriptForEntry(entry)); err != nil {
			return core.StepFaulted, err
		}
		r.Phase = Phase{Kind: PhaseGame}
		r.step = core.StepContinue
		r.advance(0)
		return r.step, nil
	}
	r.step = core.StepAwaitTitle
	return r.step, nil
}

// scriptForEntry 把鉴赏条目编号映射到脚本名；未知编号回到入口。
func (r *Runtime) scriptForEntry(entry uint32) string {
	scenes := r.Scenes()
	for i := range scenes {
		if scenes[i].ID == entry {
			return scenes[i].Name
		}
	}
	return r.Profile.EntryScript
}

// Run 推进时钟但不注入输入。
func (r *Runtime) Run(budget uint32) (core.Step, error) {
	_ = budget
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	r.advance(0)
	return r.step, nil
}

// Advance 是确认键/点击的共享入口。
func (r *Runtime) Advance() (core.Step, error) {
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	r.handleAction(Action{Kind: ActionAdvance})
	r.advance(0)
	return r.step, nil
}

// Choose 回答当前选项。
func (r *Runtime) Choose(index uint32) (core.Step, error) {
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	if r.routeActive {
		r.chooseRoute(int(index))
		return r.step, nil
	}
	if r.VM != nil && r.VM.State().Is(vm.RunStateAwaitSelect) {
		r.VM.ChooseSelect(int(index))
		r.choices = nil
	}
	r.advance(0)
	return r.step, nil
}

// Pointer 转发宿主指针；op 语义见 core.PlaybackInput。
func (r *Runtime) Pointer(op uint32, x, y int32) (core.Step, error) {
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	r.dispatchPointer(op,x,y)
	r.advance(0)
	return r.step,nil
}

// dispatchPointer is shared by the standalone pointer operation and the combined
// playback-frame operation. Button release must reach the same state machine.
func (r *Runtime) dispatchPointer(op uint32,x,y int32) {
	r.cursorX,r.cursorY=x,y
	if r.modalPointer(op,float32(x),float32(y)) { return }
	if r.routeActive {
		r.routePointer(op,float32(x),float32(y))
		return
	}
	if r.backlogOpen {
		r.BacklogScreenPointer(op,x,y)
		return
	}
	if r.nativeMenuPointer(op,float32(x),float32(y)) || r.screenPointer(op,x,y) {
		return
	}
	for _,action:=range ActionsFromPlayback(core.PlaybackInput{Kind:core.PlaybackPointer,PointerOp:op,X:x,Y:y}) {
		r.handleAction(action)
	}
}

// screenPointer 把原始指针事件交给当前模态子页；非子页返回 false。
// 保留原始 op 而不是先归一化成 Action，是因为这些页面区分 press/release/tap。
func (r *Runtime) screenPointer(op uint32, x, y int32) bool {
	switch r.Phase.Kind {
	case PhaseCgGallery:
		return r.CgScreenPointer(op, x, y)
	case PhaseMusicMenu:
		return r.MusicScreenPointer(op, x, y)
	case PhaseFlashbackMenu:
		return r.FlashbackScreenPointer(op, x, y)
	case PhaseConfig:
		return r.ConfigScreenPointer(op, x, y)
	case PhaseSaveLoad:
		return r.SaveLoadScreenPointer(op, x, y)
	default:
		return false
	}
}

// RunPlaybackFrame 把一次显示 tick 的输入和推进合并，避免宿主排队两次 RPC。
func (r *Runtime) RunPlaybackFrame(input core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	if r.closed {
		return core.StepFaulted, false, ErrClosed
	}
	r.auto = auto
	r.skip = skip
	switch input.Kind {
	case core.PlaybackPointer:
		r.dispatchPointer(input.PointerOp,input.X,input.Y)
	case core.PlaybackWheel:
		if r.backlogOpen {
			r.BacklogScreenWheel(input.Wheel)
		} else {
			for _,action:=range ActionsFromPlayback(input) { r.handleAction(action) }
		}
	default:
		for _, action := range ActionsFromPlayback(input) { r.handleAction(action) }
	}
	r.advanceClock(0,input.Kind!=core.PlaybackNoInput)
	return r.step, true, nil
}

// PressKey 处理键盘输入；高 16 位 0x10000 表示松开。
func (r *Runtime) PressKey(code uint32) (core.Step, error) {
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	for _, action := range ActionsFromPlayback(core.PlaybackInput{Kind: core.PlaybackKey, Key: code}) {
		r.handleAction(action)
	}
	r.advance(0)
	return r.step, nil
}

// Wheel 处理滚轮；当前只在图库/回想界面用到，游戏内忽略。
func (r *Runtime) Wheel(delta int32) (core.Step, error) {
	if r.closed {
		return core.StepFaulted, ErrClosed
	}
	for _, action := range ActionsFromPlayback(core.PlaybackInput{Kind: core.PlaybackWheel, Wheel: delta}) {
		r.handleAction(action)
	}
	r.advance(0)
	return r.step, nil
}

// CurrentStep 是无副作用的当前步查询。
func (r *Runtime) CurrentStep() core.Step { return r.step }

// PhaseKind 返回当前界面，日志与测试用。
func (r *Runtime) PhaseKind() PhaseKind { return r.Phase.Kind }

// setStepFromVM 把 VM/舞台状态映射成宿主 step。
func (r *Runtime) setStepFromVM() {
	if r.routeActive || r.ask!=nil || r.confirm!=nil {
		r.step = core.StepAwaitInput
		return
	}
	if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
		r.step = core.StepAwaitTitle
		return
	}
	if r.Phase.Kind == PhaseCgGallery || r.Phase.Kind == PhaseMusicMenu ||
		r.Phase.Kind == PhaseFlashbackMenu || r.Phase.Kind == PhaseConfig ||
		r.Phase.Kind == PhaseSaveLoad {
		// 这些是引擎自绘的模态页：脚本停住，宿主只转发指针/按键。
		r.step = core.StepAwaitInput
		return
	}
	if r.movieActive {
		r.step = core.StepAwaitMovie
		return
	}
	if r.VM == nil {
		r.step = core.StepFinished
		return
	}
	st := r.VM.State()
	switch st.Tag {
	case vm.RunStateAwaitSelect:
		r.step = core.StepAwaitChoice
	case vm.RunStateAwaitInput, vm.RunStateAwaitAutoMessage:
		r.step = core.StepAwaitInput
	case vm.RunStateWaitFrames, vm.RunStateWaitShake, vm.RunStateWaitScroll:
		r.step = core.StepWait
	case vm.RunStateEnded:
		r.step = core.StepFinished
	default:
		r.step = core.StepContinue
	}
}

func (r *Runtime) scriptEnded() {
	r.snapshotProgress()
	flag := r.VM.Locals()["exitFromEvent"]
	if flag=="" { flag=r.VM.Globals()["exitFromEvent"] }
	if r.returnToMemories || (flag!="" && flag!="0") {
		r.returnToMemories=false
		r.Global.Progress.Set("exitFromEvent","0")
		r.VM.Globals()["exitFromEvent"]="0"
		r.toTitle()
		r.Phase=Phase{Kind:PhaseMemories,TitleHover:-1}
		return
	}
	r.toTitle()
}

// snapshotProgress persists account-wide flags before the VM is replaced.
func (r *Runtime) snapshotProgress() {
	if r.VM==nil || r.Global==nil { return }
	for key,value:=range r.VM.Globals() { r.Global.Progress.Set(key,value) }
}

// toTitle 清空舞台与音频，回到入口脚本。
func (r *Runtime) toTitle() {
	r.snapshotProgress()
	_ = r.Global.Save(true)
	r.returnToMemories=false
	r.closeGameMenu()
	r.sideMenu.HideNow()
	r.Host.Audio.StopAll()
	r.Scene = stage.NewScene()
	r.Host.Scene = r.Scene
	r.movieActive = false
	r.movie = MovieCue{}
	r.backlogOpen = false
	r.choices = nil
	r.Phase = TitlePhase()
	r.Phase.TitleHover = -1
	r.refreshTitleAssets()
	if err := r.restartVM(r.Profile.EntryScript); err != nil {
		r.lastErr = err.Error()
	}
	r.step = core.StepAwaitTitle
}

// startNewGame 从入口脚本开始新周目；能可靠推导出路线时先让玩家选路线。
func (r *Runtime) startNewGame() {
	routes := r.DeriveRoutes()
	if len(routes) > 0 {
		r.routes = routes
		hits:=make([][4]float32,len(routes))
		for i,route:=range routes { hits[i]=[4]float32(route.Hit) }
		r.routeUI=ui.NewSubdirRouteSelect(hits)
		r.routeActive = true
		r.routeHover = -1
		r.routePressed = -1
		r.step = core.StepAwaitInput
		return
	}
	r.startNewGameAt(r.Profile.EntryScript)
}

// startNewGameAt 重置舞台并从指定脚本开始。
func (r *Runtime) startNewGameAt(script string) {
	r.returnToMemories=false
	r.closeGameMenu()
	r.sideMenu.HideNow()
	r.routeActive = false
	r.routeUI=nil
	r.ask=nil
	r.confirm=nil
	r.routes = nil
	r.Scene = stage.NewScene()
	r.Host.Scene = r.Scene
	r.Phase = Phase{Kind: PhaseGame}
	r.movieActive = false
	r.movie = MovieCue{}
	r.backlogOpen = false
	r.choices = nil
	if err := r.restartVM(script); err != nil {
		r.lastErr = err.Error()
		r.step = core.StepFaulted
		return
	}
	r.step = core.StepContinue
}

// requestHost 记录一条宿主动作；Flutter 按 serial 去重。
func (r *Runtime) requestHost(action string) {
	r.request = action
	r.requestSerial++
}

// HostRequest 返回最近一次宿主动作。
func (r *Runtime) HostRequest() (string, uint32) { return r.request, r.requestSerial }
