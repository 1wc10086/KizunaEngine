package game

// Session 是 SystemNNN 游戏会话的 Go 移植：脚本调度、变量、对白、地点选择、
// 菜单模态与存档。
//
// 它对应参考实现的 GameSession::Impl，但只保留"游戏逻辑与画面状态"。
// Java/Android 界面、GPU 呈现、PCM 混音、影片解码、触摸/输入法与文字栅格化
// 都由宿主负责；这里输出数据（FrameState、AudioEvent、DialogueState），
// 不实现显示层。
//
// 设计要点：
//   - 脚本值是 int32，所有运算保持 PC 的有符号 32 位回绕语义；
//   - 变量访问是数组下标，热路径不建立 map、不格式化字符串；
//   - 系统变量段 200..systemVariableEnd 由 RuntimeContext 持有，
//     会话只在 Get/SetVarData 边界转发；
//   - 配置缺失时回退到 PC 默认值并记录 warn，不 panic。

import (
	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// Options 是 NewSession 的启动参数，对应参考的 SessionOptions 的宿主子集。
type Options struct {
	// Width/Height 为 0 时使用 exesetup/mainControl 配置，再回退 800x600。
	Width, Height int
	// FrameMS 为 0 时使用游戏的 frameTime。
	FrameMS uint32
	// CacheBytes 是解码纹理缓存上限；0 使用 96 MiB。
	CacheBytes int
	// Entry 是入口脚本名，空值为 sys.spt。
	Entry string
	// StandaloneScript 表示单脚本检查模式：END 直接结束而不重启控制脚本。
	StandaloneScript bool
	// ExtraDirs 是 spt 目录之外的脚本搜索目录（按顺序）。
	ExtraDirs []string
	// CacheDir 由宿主用于持久缓存；会话本身不使用。
	CacheDir string
	// RandomSeed 省略时使用 mainControl 的 initRandomSeed 策略。
	RandomSeed *uint32
	// LocalClock 覆盖本地时钟采样（测试/回放）。
	LocalClock func() ScriptClockSample
	// ReplayFilms 是按播放顺序排列的零基影片标签；非空时会话进入影片回放：
	// 构造时逆序校验每条标签并 SeekFilm 到第一部，END_FILM 时推进到下一部，
	// 全部播完返回 EndReplayComplete。回放期间禁止存档/读档/打开模态等。
	ReplayFilms []uint32
	// ReplayHiddenLayers 是回放开始时隐藏的图层位图。
	ReplayHiddenLayers uint32
	// FilenameEncoder 把 UTF-8 文件名编码成游戏目录里的原始字节名。
	FilenameEncoder resource.FilenameEncoder
	// AnalyzeExecutable 允许存档布局探测 EXE；本移植的槽位是本地快照格式，
	// 该选项保留给后续 PC 存档布局适配层。
	AnalyzeExecutable bool
}

// AudioSaveState 是 PC 存档需要的简化音频状态。
//
// 它不保存 PCM，只记录"哪首 BGM、哪条语音、哪些循环音效通道"，
// 供存档摘要与恢复时重新提交脚本事件。
type AudioSaveState struct {
	BGMNumber int32
	BGMPlays  int32
	BGMVolume int32
	Sound     [4]script.Value
	Voice     [4]script.Value
	VoiceName [4]string
	VoiceSeen [4]uint32
}

// Session 是一个游戏会话。
//
// 与参考实现一样，Step/命令回调/存档必须在同一线程串行调用；
// RuntimeContext 自身有锁，但 VM、帧状态和图层状态不是并发安全的。
type Session struct {
	script.CallBackBase

	root    string
	options Options

	assets      *Assets
	runtime     *nnnruntime.Context
	saveLayout  *save.DirectorySaveLayout
	parameters  nnnruntime.RuntimeParameters
	behavior    *nnnruntime.PlayerBehavior
	registry    script.FunctionRegistry
	hasRegistry bool
	vm          *script.ScriptScheduler
	renderer    *render.Layers

	frame       FrameState
	counters    SessionStats
	audioEvents []AudioEvent
	messages    []string
	reported    map[string]struct{}

	vars                  [VariableCount]script.Value
	systemVariableEnd     int
	extendedVariables     map[script.Word]script.Word
	layerVisibility       map[script.Word]uint32
	layerVariables        [32]script.Value
	renameLayers          uint32
	renameVariable        script.Word
	renameTags            []string
	requireVariantGraphic bool

	ids              map[string]script.Word
	scriptIDs        map[string]script.Word
	projectScripts   []string
	speakerNames     map[string]struct{}
	replacements     []string
	answerStrings    []string
	compareResultVar script.Word
	getResultVar     script.Word
	resultEnabled    bool
	sceneListEnabled bool
	autoResultNotice int
	surname          string
	givenName        string
	oneByteText      bool
	standaloneScript bool
	appendSkipName   bool
	printName        bool
	autoNameWindow   bool

	layoutWidth, layoutHeight int
	windowMessageMax          int
	fullMessageMax            int
	messageFontSize           int
	printX, printY            int
	nextX, nextY              int
	lprintX, lprintY          int
	lnextX, lnextY            int
	titleBGMNumber            int

	windowType             int
	fontType               int
	nextWindow             int
	nextMessageType        int
	nextMessageSpeed       int
	nextMessageEffect      int
	optionOff              int
	appendPrefixBytes      int
	drawWindowWithMessage  bool
	overlapMessageWindow   bool
	longBackgroundMode     int
	overlapWindowConfig    string
	longBackgroundConfig   string
	longImageName          string
	longImageOffWithWindow bool
	animationOff           bool
	autoMessage            int
	cannotClick            int
	cannotSkip             int
	autoMessageKillShift   bool
	cannotSkipKillShift    bool
	effectGate             bool
	ctrlSkip               bool
	pendingVoice           bool
	pendingVoiceMessage    script.Word
	backgroundUnlocks      bool
	skipCG                 bool
	skipFilm               bool
	skipMusic              bool
	skipVoiceRoles         bool
	ignoreHiddenCG         bool
	filmSkipButton         bool
	filmSkipEnabled        bool
	markSkippedMessages    bool
	messageHasVoice        bool
	messageVoiceMS         uint32
	speakingMS             uint32
	backlogVoices          [4]string
	backlog                []BacklogEntry
	choiceHeading          string
	choiceTimeup           string
	choiceSeparator        []string
	choiceHeadingColor     int
	choiceColor            int
	choiceDotColor         int
	choiceTimeupColor      int
	choiceAppearFrames     uint32
	choiceAppearRemaining  uint32
	choiceDrawsScene       bool
	choiceSequence         uint32

	faces        Faces
	cutins       Cutins
	omake        *save.OmakeWords
	pcExtensions PcExtensions

	selectPlace           PlaceConfig
	selectPlace2          PlaceConfig
	modalCommands         map[script.Word]nnnruntime.RuntimeMode
	nativePanelCommands   map[script.Word]int
	assignmentAvailable   bool
	assignmentSlowPattern int
	heroineConfig         string
	objectConfig          string
	heroinePictures       []string
	objectPreviews        [32]string
	lastHeroine           int
	heroineResult         script.Word
	objectResult          script.Word
	objectAddResult       script.Word
	objectType            script.Word
	objectHover           script.Word
	jumpEnabled           bool
	appendJump            bool
	jumpVoiceMask         uint32
	jumpFinishFades       bool
	jumps                 []jumpPoint
	nextJumpID            uint64
	jumpBytes             int
	jumpPending           bool

	// 已呈现画面的缩略图缓存：位置键匹配时 PC 存档直接复用像素。
	presentedPCThumbnail         []uint32
	presentedPCThumbnailPosition thumbnailPosition
	hasPresentedPCThumbnail      bool

	nameInput            NameInput
	kanjiInput           KanjiInput
	nameInputAvailable   bool
	kanjiInputAvailable  bool
	hints                *nnnruntime.Hints
	zukan                *nnnruntime.Zukan
	hintPicturePresence  map[string]bool
	zukanFunction        script.Word
	hasZukanFunction     bool
	selectHintAvailable  bool
	printHintAvailable   bool
	zukanAvailable       bool
	hintGroup            int
	termAvailable        bool
	termCatalog          *nnnruntime.TermCatalog
	termBodyState        [nnnruntime.TermCount]int8
	termGroup            int
	termMusic            ModalMusic
	usableTerms          bool
	voiceAvailable       bool
	voiceCatalog         *nnnruntime.VoiceCatalog
	voiceMusic           ModalMusic
	usableVoices         bool
	voiceSources         map[string]bool
	voiceAssets          *nnnruntime.AudioAssets
	voiceAssetsFailed    bool
	achievementAvailable bool
	achievementCatalog   *nnnruntime.AchievementCatalog
	achievementMusic     ModalMusic
	resultAvailable      bool
	resultCatalog        *nnnruntime.ResultCatalog
	resultVisit          *nnnruntime.ResultVisit
	resultMusic          ModalMusic
	itemAvailable        bool
	itemCatalog          *nnnruntime.ItemCatalog
	itemMusic            ModalMusic
	shopAvailable        bool
	shopCatalog          *nnnruntime.ShopCatalog
	shopVisit            *nnnruntime.ShopVisit
	shopMusic            ModalMusic
	statusAvailable      [2]bool
	statusCatalogs       [2]*nnnruntime.StatusCatalog
	statusVisit          *nnnruntime.StatusVisit
	attachedStatus       [2]*nnnruntime.StatusVisit
	statusMusic          [2]ModalMusic
	chartAvailable       bool
	chartFailed          bool
	legacyChartActive    bool
	chartGraph           *nnnruntime.Graph
	chartRun             *nnnruntime.ChartRunState
	chartStore           *save.ChartNodeStore
	chartVisit           *ChartInteraction
	chartLegacyProgress  *nnnruntime.ChartProgress
	chartTitleStory      *nnnruntime.PreviewStoryState
	chartFunctions       map[script.Word]nnnruntime.ChartFunction
	chartViewModel       ChartViewModel
	chartMusic           ModalMusic
	chartPrivateRoot     string
	chartScroll          int

	nextModalRequest int
	modeBeforeModal  script.Value
	waitBeforeModal  Wait
	modalCaller      *nnnruntime.RuntimeMode
	suspendedModal   *SuspendedModal

	menuExtensionVars [256]script.Word

	modeID, xID, yID, triggerID, clickID        script.Word
	randomID, dateID, yearID, weekID, holidayID script.Word
	initialCalendar                             bool
	direct3dID                                  script.Word
	pixelShaderID                               script.Word
	vertexShaderID                              script.Word
	cgPercentID                                 script.Word
	scenePercentID                              script.Word
	clockIDs                                    [8]script.Word
	holidays                                    [][3]int
	clockSource                                 func() ScriptClockSample
	filenameEncoder                             resource.FilenameEncoder
	sampledClock                                *ScriptClockSample
	randomState                                 uint32
	legacyRandomState                           uint32
	seedFromClock                               bool
	movieFillExitScreen                         bool
	movieExitRGB                                [3]byte

	cgCounts                []int
	cgCountsLoaded          bool
	sceneRequirements       [][]script.Word
	sceneRequirementsLoaded bool
	cgRevision              uint64
	sceneRevision           uint64
	cgHasRevision           bool
	sceneHasRevision        bool
	cgPercent               int
	scenePercent            int

	movieCount      int
	movieCommand    script.Word
	hasMovieCommand bool

	// 影片回放：replayFilms 非空时，step 的 END_FILM 按 replayFilm 推进。
	replayFilms []script.Word
	replayFilm  int

	period        uint32
	defaultPeriod uint32
	remainder     uint32
	pacing        *nnnruntime.FrameDebt
	drawRemaining uint32

	audio AudioSaveState

	nativePanel NativePanelRun
	panelSounds []int

	pcSaveHeader                      string
	gameVersion                       uint32
	layerLimit                        uint32
	renderLayerCount                  uint32
	clearAutoAfterLoad                bool
	pcLogVoices                       int
	pcSaveLog                         bool
	pcLogLayout                       save.PCLogLayout
	pcThumbnailWidth                  int
	pcThumbnailHeight                 int
	pcDialogueThumbnailWithoutMessage bool
	pcChoiceThumbnailWithoutMessage   bool
	saveSlotArtVar                    script.Word
	pcSaveSlotArt                     script.Value
	loadedSaveMessageWidth            int
	loadedPCPreview                   [4]string
	inactivePCLayers                  [save.PCLayerCount]inactivePCLayer
	adjustLoadBGMEnabled              bool
	adjustLoadBGMVar                  script.Word
	adjustLoadBGMTable                []int
	legacySystemSeed                  nnnruntime.SystemVariables

	systemSaveRequested bool
	scriptNotices       bool
	pendingNotice       uint32

	lastInput InputState
	closed    bool

	// 装饰性 UI 预览状态。菜单脚本在自己的 VM 里运行（uiMode/uiScript），
	// 与主剧情会话隔离；runtime 是主会话 RuntimeContext 的 fork，
	// vars 从主会话发布的 PreviewStoryState 播种，绝不写回主会话。
	decorativePreview   bool
	uiMode              script.Value
	hasUIMode           bool
	uiClickX, uiClickY  int
	hasUIClick          bool
	uiScript            string
	uiInitialVars       [VariableCount]script.Value
	previewStoryDirty   bool
	maxBackgroundFrames uint32
}

// 编译期接口断言：VM 通过这些可选接口发现会话能力。
var (
	_ script.CallBack                     = (*Session)(nil)
	_ script.SystemEventReceiver          = (*Session)(nil)
	_ script.UnhandledInstructionReceiver = (*Session)(nil)
	_ script.SkipFlagHolder               = (*Session)(nil)
	_ script.CalcuVarSetter               = (*Session)(nil)
)

// NewSession 打开游戏目录并装载入口脚本。
//
// 只有无法继续的情况才返回 error：spt 目录缺失、入口脚本装载失败。
// 其它配置缺失都会回退到 PC 默认值并记录警告。
func NewSession(root string, options Options) (*Session, error) {
	return newSession(root, options, false, nil)
}

// newSession 是普通剧情会话与装饰性 UI 预览共用的构造器。
//
// decorative 会话共享同一套配置解析，但像参考实现一样不装载入口脚本、
// 不建立回想/立绘/cutin，也不解锁开场影片；它的 VM 由
// StartUIBackground/ResetUIBackground 按菜单脚本装载。assets 非 nil 时
// 直接复用（UI 预览之间的共享资源缓存，调用方负责串行访问）。
func newSession(root string, options Options, decorative bool, assets *Assets) (*Session, error) {
	encode := options.FilenameEncoder
	cache := options.CacheBytes
	if cache <= 0 {
		cache = 96 * 1024 * 1024
	}
	if assets == nil {
		opened, err := NewAssets(root, cache, encode)
		if err != nil {
			return nil, err
		}
		assets = opened
	}
	defaults := nnnruntime.DefaultsOptions{}
	var resolvedLayout *save.DirectorySaveLayout
	// 参考在回放会话里不解析存档布局/运行时默认值（replay_films 非空时跳过），
	// 因为回放不允许存档，布局只服务存档与菜单。
	if len(options.ReplayFilms) == 0 {
		if layout, layoutErr := save.ResolveDirectorySaveLayout(root, options.AnalyzeExecutable, save.DefaultFileSaveLayout); layoutErr == nil {
			resolvedLayout = &layout
			version := layout.System.Version
			if version < 0 || version > 3 {
				version = 0
			}
			defaults.Version = nnnruntime.SystemFileVersion(version)
			defaults.Edition = nnnruntime.SystemEditionFull
			if layout.System.Trial {
				defaults.Edition = nnnruntime.SystemEditionTrialOrNetwork
			}
		}
	}
	runtimeContext := nnnruntime.NewContext(root, defaults)
	s := &Session{
		root:                root,
		options:             options,
		assets:              assets,
		runtime:             runtimeContext,
		saveLayout:          resolvedLayout,
		filenameEncoder:     encode,
		decorativePreview:   decorative,
		previewStoryDirty:   true,
		maxBackgroundFrames: 2,
		reported:            make(map[string]struct{}),
		ids:                 make(map[string]script.Word),
		scriptIDs:           make(map[string]script.Word),
		speakerNames:        make(map[string]struct{}),
		extendedVariables:   make(map[script.Word]script.Word),
		layerVisibility:     make(map[script.Word]uint32),
		modalCommands:       make(map[script.Word]nnnruntime.RuntimeMode),
		nativePanelCommands: make(map[script.Word]int),
		hintPicturePresence: make(map[string]bool),
		voiceSources:        make(map[string]bool),
		clockSource:         options.LocalClock,
		standaloneScript:    options.StandaloneScript,
		backlog:             make([]BacklogEntry, 0, BacklogCapacity),
		nextJumpID:          1,
		pcLogLayout:         save.PCLogLayoutLegacy,
		pcLogVoices:         1,
		pcThumbnailWidth:    182,
		pcThumbnailHeight:   102,
		pcSaveHeader:        "SAVEDATA",
		gameVersion:         0,
		layerLimit:          16,
		renderLayerCount:    32,
		nextMessageType:     DefaultNextMessageType,
		nextWindow:          -1,
		initialCalendar:     true,
		randomState:         1,
		legacyRandomState:   1,
		pcSaveSlotArt:       30,
		saveSlotArtVar:      script.Word(VariableCount),
		adjustLoadBGMVar:    script.Word(VariableCount),
		compareResultVar:    script.Word(VariableCount),
		getResultVar:        script.Word(VariableCount),
		renameVariable:      script.Word(VariableCount),
		modeID:              script.Word(VariableCount),
		xID:                 script.Word(VariableCount),
		yID:                 script.Word(VariableCount),
		triggerID:           script.Word(VariableCount),
		clickID:             script.Word(VariableCount),
		randomID:            script.Word(VariableCount),
		dateID:              script.Word(VariableCount),
		yearID:              script.Word(VariableCount),
		weekID:              script.Word(VariableCount),
		holidayID:           script.Word(VariableCount),
		direct3dID:          script.Word(VariableCount),
		pixelShaderID:       script.Word(VariableCount),
		vertexShaderID:      script.Word(VariableCount),
		cgPercentID:         script.Word(VariableCount),
		scenePercentID:      script.Word(VariableCount),
		hintGroup:           1,
		pacing:              nnnruntime.NewFrameDebt(),
		modeBeforeModal:     script.Value(nnnruntime.ModeNothing),
	}
	for _, film := range options.ReplayFilms {
		s.replayFilms = append(s.replayFilms, script.Word(film))
	}
	for i := range s.clockIDs {
		s.clockIDs[i] = script.Word(VariableCount)
	}
	s.parameters = nnnruntime.NewRuntimeParameters()
	if behavior, err := nnnruntime.NewPlayerBehavior(&s.parameters, root, s.runtime.LegacyVolumeDefaults()); err == nil {
		s.behavior = behavior
	}
	s.heroineResult = script.Word(VariableCount)
	s.objectResult = script.Word(VariableCount)
	s.objectAddResult = script.Word(VariableCount)
	s.objectType = script.Word(VariableCount)
	s.objectHover = script.Word(VariableCount)
	if err := s.configure(); err != nil {
		return nil, err
	}
	if s.behavior == nil {
		s.warn("Player text behaviour is unavailable; message reveal uses defaults")
	}
	return s, nil
}

// Close 释放会话。资源缓存由 GC 回收，这里只标记关闭。
func (s *Session) Close() error {
	s.closed = true
	return nil
}

// State 返回最近一帧的状态。
func (s *Session) State() FrameState { return s.frame }

// Surface 返回当前合成画面；调用方只读。
//
// 原生面板等待时画面来自面板（参考 GameSession::surface）：按需重画，
// 并把最近一帧记为已呈现。
func (s *Session) Surface() *render.Surface {
	if s.frame.Wait == WaitNativePanel {
		s.paintNativePanel(&s.nativePanel)
		s.nativePanel.Presented = s.nativePanel.Surface
		s.nativePanel.NeedsPresent = false
		s.recordPresentedPosition()
		return &s.nativePanel.Surface
	}
	surface := s.renderer.Surface()
	// 宿主取走画面即视为呈现：缓存缩略图位置（可复用时不重新采样）。
	s.finishPresentMetadata()
	return surface
}

// FrameMS 返回当前帧周期。
func (s *Session) FrameMS() uint32 { return s.period }

// Mode 返回当前运行时模式；装饰性 UI 预览返回自己的 ui_mode。
func (s *Session) Mode() int32 {
	if s.hasUIMode {
		return int32(s.uiMode)
	}
	return int32(s.runtime.Mode())
}

// Text 返回当前对白状态。
func (s *Session) Text() DialogueState { return s.frame.Dialogue }

// Choices 返回待选择肢。
func (s *Session) Choices() (script.ScriptSelection, bool) {
	if !s.frame.HasSelection {
		return script.ScriptSelection{}, false
	}
	return s.frame.Selection, true
}

// Places 返回当前地点列表状态：0 隐藏、1 禁用、2 可选。
func (s *Session) Places() []int {
	var out []int
	if setup := s.placeConfig(s.runtime.Mode()); setup != nil {
		out = make([]int, 0, len(setup.Choices))
		for _, place := range setup.Choices {
			out = append(out, s.placeState(setup, place))
		}
	}
	return out
}

// PlaceCharacters 返回与 Places 对齐的角色立绘号；0 表示没有角色图。
func (s *Session) PlaceCharacters() []int {
	var out []int
	if setup := s.placeConfig(s.runtime.Mode()); setup != nil {
		out = make([]int, 0, len(setup.Choices))
		for _, place := range setup.Choices {
			value := 0
			if setup.HasCharacter && s.placeState(setup, place) == 2 {
				value = max(0, int(s.GetVarData(place.Character)))
			}
			out = append(out, value)
		}
	}
	return out
}

// PlaceMode 返回待选择地点模式；没有待选时是 Nothing。
func (s *Session) PlaceMode() nnnruntime.RuntimeMode {
	if s.externalPlace() {
		return nnnruntime.ModeSelectPlace2
	}
	if s.frame.Wait != WaitPlace {
		return nnnruntime.ModeNothing
	}
	return nnnruntime.RuntimeMode(s.runtime.Mode())
}

// AudioEvents 取走本帧累计的音频事件。
func (s *Session) AudioEvents() []AudioEvent {
	if len(s.audioEvents) == 0 {
		return nil
	}
	out := s.audioEvents
	s.audioEvents = nil
	return out
}

// TakeSaveRequest 取走并清除系统存档请求。
func (s *Session) TakeSaveRequest() bool {
	requested := s.systemSaveRequested
	s.systemSaveRequested = false
	return requested
}

// TakeNotice 取走并清除脚本通知号。
func (s *Session) TakeNotice() uint32 {
	notice := s.pendingNotice
	s.pendingNotice = 0
	return notice
}

// Backlog 返回当前回想列表的副本。
func (s *Session) Backlog() []BacklogEntry {
	out := make([]BacklogEntry, len(s.backlog))
	copy(out, s.backlog)
	return out
}

// Stats 返回合并资源层计数后的诊断统计。
func (s *Session) Stats() SessionStats {
	out := s.counters
	assets := s.assets.Stats()
	out.CacheHits = assets.Hits
	out.CachedBytes = assets.CachedBytes
	out.Decodes = assets.Decodes
	out.Evictions = assets.Evictions
	out.PackedReads = assets.PackedReads
	out.LooseReads = assets.LooseReads
	return out
}

// Warnings 返回去重后的警告。
func (s *Session) Warnings() []string {
	out := make([]string, len(s.messages))
	copy(out, s.messages)
	return out
}

// Runtime 返回共享运行时上下文。
func (s *Session) Runtime() *nnnruntime.Context { return s.runtime }

// SaveLayout 返回解析出的 PC 存档布局；解析失败时为 nil。
func (s *Session) SaveLayout() *save.DirectorySaveLayout { return s.saveLayout }

// Input 返回最近一次 Step 的输入快照。
func (s *Session) Input() InputState { return s.lastInput }

// warn 记录一条去重警告。
func (s *Session) warn(message string) {
	if _, exists := s.reported[message]; exists {
		return
	}
	s.reported[message] = struct{}{}
	s.messages = append(s.messages, message)
}

// ReplayActive 报告当前会话是否是影片回放。
func (s *Session) ReplayActive() bool { return s.replayActive() }

func (s *Session) replayActive() bool { return len(s.replayFilms) != 0 }
