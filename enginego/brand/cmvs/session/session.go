// Session 是 CMVS/CVNS 品牌对 core.Engine 的适配层。
//
// 分工（与全仓一致）：本包只做"读脚本、跑 VM、投影画面数据"；音频由 Flutter
// 经 fvp/SoLoud 播，影片路径交给 Flutter，文字用 TextRun 交给 Flutter 按平台
// 字体绘制，引擎不栅格化字形。帧走 Compose 位图路径（软件合成图层），不走
// DrawList：CMVS 的图层有任意缩放/旋转/混合，软件合成逐像素正确且简单，
// 性能瓶颈由"只在画面变化时才重合成"（见 markDirty/Compose 的脏标记）控制。
package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/brand/cmvs/vm"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

var errNotOpen = errors.New("cmvs: no game is open")

// 指针操作编号与全仓协议一致（见 brand/avg32/session）。
const (
	pointerMove uint32 = iota
	pointerPress
	pointerRelease
	pointerTap
	pointerRight
	pointerCancel
	pointerDrag
)

// 动作编号约定（Rust host/input.rs 的 ActionInput）：0=左键决定，1=右键，
// 7=跳过键（Ctrl 位），8=Shift 位，20=回车/空格推进，22/23=滚轮上下。
const (
	actionLeft    = 0
	actionRight   = 1
	actionSkipKey = 7
	actionShift   = 8
	actionEnter   = 20
	actionWheelUp = 22
	actionWheelDn = 23
	actionCount   = 24
)

const noTarget uint32 = 0xFFFFFFFF

// Session 实现 core.Engine 及其可选能力。全部字段都在 mu 下，非并发安全设计。
type commandTraceEntry struct {
	pc, stack uint32
	opcode    uint16
	slot      uint8
}

type Session struct {
	recentCommands [12]commandTraceEntry
	nextTrace      int
	mu             sync.Mutex

	root     string
	layout   format.GameLayout
	cacheDir string
	mediaDir string
	info     core.Info
	opened   bool
	disposed bool

	// 屏幕（逻辑）尺寸：cmvs.cfg 能读到时用 cfg 的，否则默认 1280x720
	// （Rust 研究宿主的默认值；正式宿主从 cfg 读）。脚本用 0x2126 查它，
	// 若与游戏预期不符，窗口坐标换算会整体缩放错位，所以 cfg 优先。
	screenW int
	screenH int

	// VM 与多脚本槽：0=主脚本，1..3=common 脚本。与 Rust Machine 的
	// images[4] 一一对应；State 与 Stack 按 transfer_stack 的规则在槽间转移，
	// 见 transferTo 之类的方法。
	machines           [4]*vm.Machine
	machineName        [4][]byte
	curSlot            int
	crossCalls         []int
	state              *vm.State
	profile            *EngineProfile
	nativeLayoutCached bool
	nativeLayout       format.SnapshotLayout
	nativeLayoutErr    error
	family             int // 0=CMVS，1=CVNS
	cmdMap             *vm.CommandMap

	// bootstrap 登记表与档案缓存。
	bootPaths    map[slotKey][]byte
	bootParams   map[slotKey]format.Cpz7Params
	bootSettings map[uint16]uint32
	archives     map[string]*format.Archive
	looseIndex   map[string]string
	imageCache   *imageResourceCache

	fallbackScriptArchive string
	mainScriptName        []byte

	// 输入（每帧边的沿由 pump 消费后清空）。
	pressedAct   [actionCount]bool
	heldAct      [actionCount]bool
	releasedAct  [actionCount]bool
	gesture      pointerGesture
	pointerX     int32
	pointerY     int32
	pointerMoved bool
	wheelAcc     int32
	cvnsWheel    int32
	cvnsEdges    uint32
	funcKeysOn   bool
	funcKey      uint32
	hitRects     [][4]int32

	// 计时与帧推进。
	lastPump    time.Time
	clockMS     uint32
	deltaMS     uint32
	timers      [10]uint32
	markedAt    uint32
	autoElapsed uint32

	// 画面与消息状态在 dispatch_* 文件里拆分维护，这里只放共享引用。
	scene        *sceneState
	message      *messageState
	auxiliary    auxTextHost2
	effects      *effPool
	effectView   camDeviceView
	effectSounds map[uint8]string
	// cvns 是 CVNS 专有场景模型（scene_cvns.go），首次使用时创建；
	// 放在结构体里而不是包级 side table，避免按指针查表与并发访问。
	cvns         *cvnsSceneState
	cvnsMessages cvnsMsgHost
	cvnsTexts    [textObjects]*fontCellText

	// 音频事件队列（Audio() 取走）。
	audioEvents    []core.AudioEvent
	bgmName        string
	bgmNames       [2][]byte
	nativeSE       [48]nativeSE
	voicePlaying   [4]bool
	voiceStartedAt [4]uint32
	voiceSerial    uint32
	audioSerial    uint32
	seGainMul      [48]uint32
	sePlaying      [48]bool
	seStartedAt    [48]uint32
	movieSerial    uint32
	movieStartedAt uint32
	nativeMovie    *nativeMovie
	nativeScenes   [3]*nativeMovie
	settings       audioSettings
	ducking        duckingSettings

	buttonsMergedStates bool
	// 按钮/列表（选择肢）与窗口按钮在 message/dispatch 里维护。
	buttons          *buttonState
	history          []historyEntry
	flags            messageFlags
	seqState         *sequenceState
	pendingMovie     *pendingMovie
	quit             bool
	finished         bool
	step             core.Step
	lastErr          string
	dirty            bool
	composedAt       uintptr
	composedSize     [2]int
	captureRequested bool
	screenCapture    *format.Image
	// textDirty 表示文字跑与位图帧签名之外有变化，宿主靠 TextRuns 的签名判断。
	textSeq uint64

	// 回调（脚本控制 0x2088~0x208c）。
	callbacks [64]*callbackRec
	cbAutoOn  bool
	cbSuspend bool
	armed     [64]bool

	// 系统存档小参数（0x201d 的 game_id 等）与启动设置。
	gameID          uint32
	popupConfirm    [2]bool
	effectsOn       bool
	textSpeed       uint32
	revealMode      uint32
	revealDur       uint32
	autoBase        int32
	autoPerGlyph    int32
	autoSyncVoice   bool
	readSkipOn      bool
	cursorAutoClear uint32
	frameIntervalMS uint32
	fixedTiming     bool
	syncRedraw      bool

	randState        uint32
	saveDirOverride  []byte
	videoDirOverride []byte
	// cursorNamesVec 是 0x98 register cursor 的登记表（序号即返回值）。
	cursorNamesVec [][]byte

	// 名字输入（宿主 NameDialog 经 SubmitName 落到系统整数/字符串槽的等待）。
	// 宿主请求通道（对话框等需要宿主执行界面动作时）。
	hostRequest        string
	hostRequestSerial  uint32
	fontFaceName       []byte
	settingsActiveDraw bool
	textBoldDefault    bool
	textRevisionAlpha  bool
	autoAcceleration   uint32
	textOutlineDefault uint32
	autoBaseU          uint32
	autoPerGlyphU      uint32
	autoVoiceWaitU     uint32
	popupEnabled       bool
	saveMenu           *saveMenuState
	secondSaveGroup    bool
	saveHeaderWords    [3]uint32
	thumbnailConfig    *saveThumbnailConfig
	saveThumbnail      *format.Image
	scriptCheckpoint   *scriptCheckpoint
	slotEdit           *nativeSlotEdit
	systemSave         *format.SystemSaveHost
	systemOutput       *format.ProfileSystemSave
	systemSaveReady    bool
	preferencesRaw     string
	preferencesFont    string
	preferencesValues  []uint32
	preferencesDirty   bool
	cvnsMenuTriggered  bool
	saveTitleText      string
	sceneTitle         []byte

	namePending *namePromptState
	// 文本对话框（0x5b2 等）等待宿主完成的请求。
	dialogPending *dialogRequest
	// 标题/菜单不单独实现：原版标题是启动脚本画的普通场景，一切走脚本本身。
}

type audioSettings struct {
	master  uint32 // 0..256
	bgm     uint32
	se      uint32
	voice   uint32
	movie   uint32
	bgmOn   bool
	seOn    bool
	voiceOn bool
	// CVNS 百分比音量表（master/bgm/se/voice 0..100）。
	cvnsVol [5]uint32
}

type duckingSettings struct {
	percent       int32
	fadeMS        uint32
	waitMS        uint32
	includeFading bool
}

type messageFlags struct {
	skip        bool
	auto        bool
	bypass      bool
	mode1548    uint32
	cvnsReading bool
}

type callbackRec struct {
	scriptSlot int
	target     uint32
	params     [3]uint32
	enabled    bool
	tick       uint64
}

type namePromptState struct {
	maxLen     uint32
	slot       uint32 // StringBank 槽（系统整数请求时为 0 并配 resultMode）
	resultMode bool   // GetYesNoMessage：落系统整数 0/1 而非字符串
	done       bool
	answer     string
	yes        bool
}

type dialogRequest struct {
	title    string
	prompt   string
	initial  string
	maxBytes uint32
	outSlot  uint32
	accepted bool
	done     bool
	text     string
}

type pendingMovie struct {
	path       string
	serial     uint32
	loop       bool
	splitAudio bool
}

type historyEntry struct {
	strings [4][]byte
	words   [6]uint32
}

// New 建会话（尚未 Open）。
func New() *Session {
	return &Session{
		scene:        newSceneState(),
		message:      newMessageState(),
		buttons:      newButtonState(),
		seqState:     newSequenceState(),
		bootPaths:    make(map[slotKey][]byte),
		bootParams:   make(map[slotKey]format.Cpz7Params),
		bootSettings: make(map[uint16]uint32),
		step:         core.StepContinue,
		dirty:        true,
		effectsOn:    true,
		popupEnabled: true,
		randState:    uint32(time.Now().UnixNano()) | 1,
	}
}

// decodeText 把游戏编码（默认 CP932）字节解成 UTF-8 字符串。脚本文本段不带
// 编码标记，原版引擎用系统区域设置；中文补丁可能用 GBK。策略：先看是否合法
// UTF-8，再按 CP932/GBK 打分取高者，与 translation 侧的 detect 一致。
func decodeText(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if textcodec.IsStrictUtf8(b) {
		return string(b)
	}
	if textcodec.ScoreGBK(b) > textcodec.ScoreCP932(b) {
		return textcodec.DecodeGBK(b)
	}
	return textcodec.DecodeCP932(b)
}

// ---------------- Open / Close ----------------

// Open 实现 core.Engine。
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras 打开游戏目录（或其外层目录）。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dir == "" {
		return core.Info{}, errNotOpen
	}
	layout, ok := format.FindGameDir(dir)
	if !ok {
		return core.Info{}, fmt.Errorf("cmvs: %s is not a CMVS/CVNS game directory", dir)
	}
	if err := s.closeLocked(); err != nil {
		return core.Info{}, err
	}
	s.root = layout.Root
	s.recentCommands, s.nextTrace = [12]commandTraceEntry{}, 0
	s.dirty = true
	s.profile, _ = selectNativeProfile(s.root)
	s.nativeLayoutCached = false
	s.nativeLayoutErr = nil
	s.layout = layout
	s.family = layout.Family
	s.systemSave = format.NewSystemSaveHost(s.family)
	s.screenW, s.screenH = 1280, 720
	if layout.ConfigFile != "" {
		if w, h, found := parseConfigScreenSize(layout.ConfigFile); found {
			s.screenW, s.screenH = w, h
		}
	}
	s.gameID = format.SystemSaveGameID(layout.DataDir)
	if s.gameID == 0 {
		s.gameID = format.SystemSaveGameID(layout.Root)
	}

	// 会话私有缓存：物化音频/影片落这里（cacheDir 为空时退回根目录下临时）。
	s.cacheDir = cacheDir
	s.mediaDir = ""
	if cacheDir != "" {
		gameCache := core.GameCacheDir(cacheDir, s.root)
		if gameCache != "" && core.EnsureDir(gameCache) {
			if made, err := os.MkdirTemp(gameCache, "kizuna-cmvs-"); err == nil {
				s.mediaDir = made
				s.cacheDir = made
			}
		}
	}
	if s.mediaDir == "" && cacheDir == "" {
		if made, err := os.MkdirTemp("", "kizuna-cmvs-"); err == nil {
			s.mediaDir = made
		}
	}

	// 启动脚本：优先散放的 start.*，其次 script.cpz 里的 start.*。
	scriptArchive := layout.ScriptArchive
	if scriptArchive == "" {
		// 退化再找：DataDir/pack/script.cpz 等发现没扫到的位置。
		for _, cand := range []string{
			filepath.Join(layout.DataDir, "pack", "script.cpz"),
			filepath.Join(layout.Root, "pack", "script.cpz"),
			filepath.Join(layout.DataDir, "script.cpz"),
		} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				scriptArchive = cand
				break
			}
		}
	}
	s.fallbackScriptArchive = scriptArchive

	var startScript *format.Script
	var startName []byte
	if layout.StartScript != "" {
		if data, err := readLooseFile(layout.StartScript); err == nil {
			startScript, err = decodeScriptResource(data, []byte(filepath.Base(layout.StartScript)), layout.StartScript)
			if err != nil {
				return core.Info{}, err
			}
			startName = []byte(filepath.Base(layout.StartScript))
		}
	}
	if startScript == nil && scriptArchive != "" {
		arch, err := s.openArchive(scriptArchive, format.Cpz7Params{})
		if err != nil {
			return core.Info{}, err
		}
		for _, cand := range []string{"start.ps3", "start.ps2", "start.pss"} {
			if entry, ok := arch.Lookup([]byte(cand)); ok {
				data, err := arch.ReadEntry(entry)
				if err != nil {
					return core.Info{}, err
				}
				startScript, err = decodeScriptResource(data, []byte(cand), scriptArchive)
				if err != nil {
					return core.Info{}, err
				}
				startName = []byte(cand)
				break
			}
		}
	}
	if startScript == nil {
		return core.Info{}, errors.New("cmvs: startup script (start.ps3/ps2/pss) not found")
	}
	s.mainScriptName = startName

	// VM 状态：字符串槽数 CVNS 256 / CMVS 128（Rust profile.string_slots）。
	st := vm.NewState()
	if s.family == 1 {
		st.SetStringSlots(256)
	} else {
		st.SetStringSlots(128)
	}
	if s.profile != nil {
		if banks, ok := s.profile.InitialGlobals(); ok {
			// 原版启动时将这些槽标为已知的零值。脚本在系统档存在前也会读取它们。
			for _, err := range []error{
				st.FillIntegers(0, banks[0], 0),
				st.FillBits(0, banks[1], false),
				st.FillFloats(0, banks[2], 0),
				st.FillStrings(0, banks[3], nil),
			} {
				if err != nil {
					return core.Info{}, err
				}
			}
		}
	}
	s.state = st
	s.settings = audioSettings{}
	s.frameIntervalMS = 16
	if err := s.loadPreferences(); err != nil {
		s.closeLocked()
		return core.Info{}, err
	}

	m := s.newMachineForScript(startScript)
	s.machines[0] = m
	s.machineName[0] = append([]byte{}, startName...)
	s.curSlot = 0
	if s.family == 1 {
		if s.profile != nil && s.profile.IsCvns() {
			s.cmdMap = s.profile.CommandMap()
		} else {
			s.cmdMap = cvnsCommandMapFor(layout)
		}
		m.CommandMap = s.cmdMap
	}
	s.opened = true
	s.disposed = false
	s.lastPump = time.Now()
	s.info = core.Info{
		Width:      s.screenW,
		Height:     s.screenH,
		Title:      layoutTitle(layout),
		Version:    "CMVS",
		SceneCount: 0,
		EntryCount: 1,
	}
	if layout.Family == 1 {
		s.info.Version = "CVNS"
	}
	core.Logf("cmvs: opened %s (family %d, %dx%d)", s.root, s.family, s.screenW, s.screenH)
	return s.info, nil
}

func layoutTitle(layout format.GameLayout) string {
	// 标题最终由脚本的窗口标题命令（0x2160）设置；打开时先用目录名占位，
	// 避免宿主列表标题为空。真正的标题在 State 轮询里会被脚本改名（见 platform 命令）。
	base := filepath.Base(layout.Root)
	if base == "" || base == "." || base == "/" {
		return "CMVS"
	}
	return base
}

// parseConfigScreenSize 从 cmvs.cfg/cvns.cfg 里粗读窗口宽高。原版由宿主在
// 启动时读 cfg 设置设备尺寸，键名各版本不一，这里只认明确的 WIDTH/HEIGHT
// （含 WINDOW_WIDTH/WINDOW_HEIGHT 形式），读不到就用调用方默认，不猜其它键。
func parseConfigScreenSize(path string) (int, int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	w, h := 0, 0
	for _, line := range strings.Split(string(data), "\n") {
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(kv[0]))
		val := strings.TrimSpace(kv[1])
		var n int
		fmt.Sscanf(val, "%d", &n)
		switch {
		case strings.HasSuffix(key, "WIDTH") || key == "WINDOWW" || key == "SCREENW":
			if n > 0 {
				w = n
			}
		case strings.HasSuffix(key, "HEIGHT") || key == "WINDOWH" || key == "SCREENH":
			if n > 0 {
				h = n
			}
		}
	}
	if w > 0 && h > 0 && w <= 8192 && h <= 8192 {
		return w, h, true
	}
	return 0, 0, false
}

// newMachineForScript 用共享 State 建一台单脚本 Machine。
// 注意 State 必须所有槽共用同一实例：脚本变量是引擎全局的，换脚本不换变量表。
func (s *Session) newMachineForScript(sc *format.Script) *vm.Machine {
	m := vm.NewMachine(sc)
	m.State = s.state
	if s.family == 1 {
		m.CommandMap = s.cmdMap
	}
	return m
}

func (s *Session) cur() *vm.Machine { return s.machines[s.curSlot] }

// Close 实现 core.Closer。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	err := s.savePreferences()
	// Games also keep menu preferences in persistent script variables.
	// Follow the native exit path once system-save initialization completed.
	if err == nil && !s.quit && s.systemSaveReady {
		err = s.writeSystemSave()
	}
	if s.mediaDir != "" {
		_ = os.RemoveAll(s.mediaDir)
	}
	s.machines = [4]*vm.Machine{}
	s.machineName = [4][]byte{}
	s.crossCalls = nil
	s.callbacks, s.armed = [64]*callbackRec{}, [64]bool{}
	s.cbAutoOn, s.cbSuspend = false, false
	s.state = nil
	s.bootPaths = make(map[slotKey][]byte)
	s.bootParams = make(map[slotKey]format.Cpz7Params)
	s.bootSettings = make(map[uint16]uint32)
	s.archives = nil
	s.looseIndex = nil
	s.imageCache = nil
	s.audioEvents = nil
	s.pendingMovie = nil
	s.nativeMovie = nil
	s.nativeScenes = [3]*nativeMovie{}
	s.namePending = nil
	s.dialogPending = nil
	s.opened = false
	s.disposed = true
	s.quit = false
	s.finished = false
	s.scene = newSceneState()
	s.captureRequested, s.screenCapture = false, nil
	s.gesture = newPointerGesture()
	s.cvns = nil
	s.message = newMessageState()
	s.auxiliary = auxTextHost2{}
	s.cvnsMessages = cvnsMsgHost{}
	s.cvnsTexts = [textObjects]*fontCellText{}
	s.effects = nil
	s.effectView = camNewDeviceView(0)
	s.buttons = newButtonState()
	s.seqState = newSequenceState()
	s.history = nil
	s.saveMenu = nil
	s.secondSaveGroup = false
	s.popupEnabled = true
	s.popupConfirm = [2]bool{}
	s.cvnsMenuTriggered = false
	s.saveTitleText = ""
	s.sceneTitle = nil
	s.saveHeaderWords = [3]uint32{}
	s.thumbnailConfig = nil
	s.saveThumbnail = nil
	s.scriptCheckpoint = nil
	s.slotEdit = nil
	if s.systemOutput != nil {
		s.systemOutput.Close()
		s.systemOutput = nil
	}
	s.systemSave = nil
	s.systemSaveReady = false
	s.preferencesRaw, s.preferencesFont = "", ""
	s.preferencesValues = nil
	s.preferencesDirty = false
	return err
}

// Checkpoint 在脚本完成系统存档初始化后保存持久变量，不推进脚本。
func (s *Session) Checkpoint() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return errNotOpen
	}
	if err := s.savePreferences(); err != nil {
		return err
	}
	if !s.systemSaveReady {
		return nil
	}
	return s.writeSystemSave()
}

func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// ---------------- 宿主驱动：Start/Run/Advance/Choose/Pointer/Key/Wheel ----------------

func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry != 0 {
		// entry 是调试跳场景号；CMVS 无统一场景表，能做的只有当作标签序号跳。
		// 标签跳转需要脚本的 Labels 表，超出范围时 JumpTo 会在边界校验报错并保留原位。
		if err := s.cur().JumpTo(entry); err != nil {
			s.lastErr = err.Error()
			return core.StepContinue, nil
		}
	}
	s.step = s.pumpLocked(0)
	return s.step, s.lastErrToError()
}

func (s *Session) lastErrToError() error {
	if s.lastErr == "" {
		return nil
	}
	return errors.New(s.lastErr)
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	_ = budget
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

// Advance 是宿主的"点击推进"。它不是直接改 VM 的 PC，而是给本帧补一个
// 左键的按下+松开沿，让正在等点击的消息等命令（0x2153 等）自己判断。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	s.edgePressed(actionLeft)
	s.edgeReleased(actionLeft)
	s.edgePressed(actionEnter)
	s.edgeReleased(actionEnter)
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

// Choose 选择第 index 个选择肢。选择肢的落点（写哪个变量）由等待中的
// 列表按钮输入命令自己读，见 dispatch 的 listInput 相关处理。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	s.buttons.chooseIndex = int32(index)
	s.buttons.choosePending = true
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

func (s *Session) Pointer(op uint32, x int32, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	if x != s.pointerX || y != s.pointerY {
		s.pointerMoved = true
	}
	s.pointerX, s.pointerY = x, y
	switch op {
	case pointerMove, pointerDrag:
		// 只更新位置。
	case pointerPress:
		s.edgePressed(actionLeft)
		s.heldAct[actionLeft] = true
	case pointerRelease:
		s.edgeReleased(actionLeft)
		s.heldAct[actionLeft] = false
		s.edgePressed(actionEnter)
		s.edgeReleased(actionEnter)
	case pointerTap:
		s.edgePressed(actionLeft)
		s.edgeReleased(actionLeft)
		s.edgePressed(actionEnter)
		s.edgeReleased(actionEnter)
	case pointerRight:
		s.edgePressed(actionRight)
		s.edgeReleased(actionRight)
	case pointerCancel:
		s.heldAct[actionLeft] = false
		s.heldAct[actionRight] = false
	}
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

func (s *Session) edgePressed(a int) {
	if a >= 0 && a < actionCount {
		s.pressedAct[a] = true
	}
}
func (s *Session) edgeReleased(a int) {
	if a >= 0 && a < actionCount {
		s.releasedAct[a] = true
	}
}

// PressKey 实现 core.KeyReceiver。键码沿用全仓约定（PC 扫描码风格）：
// 回车 0x0d、空格 0x20、Esc 0x1b、方向键 0x25..0x28、F1.. 0x70..；
// 第 16 位为抬起标志，只处理按下沿（与其它品牌一致）。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	const keyUpFlag = 1 << 16
	down := code&keyUpFlag == 0
	switch code & 0xffff {
	case 0x0d, 0x20: // 回车/空格：推进键
		if down {
			s.edgePressed(actionEnter)
			s.edgeReleased(actionEnter)
		}
	case 0x1b: // Esc：跳过键
		s.heldAct[actionSkipKey] = down
		if down {
			s.edgePressed(actionSkipKey)
		}
	case 0x11: // Ctrl 风格：用 action8（Shift 位）近似，原版由 key.cfg 绑定
		s.heldAct[actionShift] = down
	case 0x21:
		s.cvnsEdges |= 1 << 4 // PgUp
	case 0x22:
		s.cvnsEdges |= 1 << 5 // PgDn
	case 0x25:
		s.cvnsEdges |= 1 << 10
	case 0x26:
		s.cvnsEdges |= 1 << 11
	case 0x27:
		s.cvnsEdges |= 1 << 12
	case 0x28:
		s.cvnsEdges |= 1 << 13
	}
	if code&0xffff >= 0x70 && code&0xffff <= 0x7b && down {
		// F1..F12：功能键上报（0x234e 查、0x234f 清）。原版按 key.cfg 的键码表，
		// 这里按全仓键码直接换算，够脚本功能键菜单用。
		s.funcKey = (code & 0xffff) - 0x70 + 1
	}
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

// Wheel 实现 core.WheelReceiver：正 delta 向下滚动。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return core.StepFaulted, errNotOpen
	}
	if delta > 0 {
		s.cvnsWheel -= delta
		s.wheelAcc += delta
		s.edgePressed(actionWheelDn)
	} else if delta < 0 {
		s.cvnsWheel += -delta
		s.wheelAcc += delta
		s.edgePressed(actionWheelUp)
	}
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

// SubmitName 实现 core.NamePrompter 与 YesNoPrompter 的字符串半边。
func (s *Session) SubmitName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.namePending == nil || s.namePending.done {
		return false
	}
	s.namePending.answer = name
	s.namePending.done = true
	return true
}

// SubmitYesNo 实现 core.YesNoPrompter。
func (s *Session) SubmitYesNo(yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.namePending == nil || s.namePending.done || !s.namePending.resultMode {
		return false
	}
	s.namePending.yes = yes
	s.namePending.done = true
	return true
}

// NotifyAudioCompleted 实现 core.AudioNotifier。
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markAudioDone(file, voice, channel, 0)
}

// NotifyAudioInstanceCompleted 实现 core.SerialAudioNotifier。
func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markAudioDone(file, voice, channel, serial)
}

func (s *Session) markAudioDone(file string, voice bool, channel, serial uint32) {
	if m := s.nativeMovie; m != nil && channel == nativeMovieChannel && m.audioSerial != 0 && (serial == 0 || serial == m.audioSerial) {
		m.audioDone = true
	}
	if !voice && channel < uint32(len(s.nativeSE)) && s.nativeSE[channel].serial != 0 && (serial == 0 || serial == s.nativeSE[channel].serial) {
		s.sePlaying[channel] = false
	}
	if voice && int(channel) < len(s.voicePlaying) {
		s.voicePlaying[channel] = false
	}
	// 玩家级完成只影响"等待语音播完"的标志；播放位置查询用近似值，见 media.go。
}

// ---------------- VM 泵 ----------------

// pumpLocked 推进一帧 VM 并汇总 Step。
//
// 循环结构与 Rust Runtime::tick 一致：每帧先做帧首记账（计时器、回调），
// 再在预算内连续执行指令，遇系统命令分派；分派返回 Yield（等待输入/时间）
// 或魔法步（AwaitChoice/AwaitName/AwaitMovie）时停下本帧。
// deltaMS 由真实时间差算（下限 0、上限 250）而不是假设 60fps：低帧率设备上
// 假设固定步长会让动画/淡入整体变慢一倍。
func (s *Session) pumpLocked(hintDelta uint32) (step core.Step) {
	if !s.opened || s.cur() == nil {
		return core.StepFaulted
	}
	defer func() {
		if s.preferencesDirty {
			if err := s.savePreferences(); err != nil {
				s.lastErr = err.Error()
				s.finished = true
				step = core.StepFaulted
			}
		}
	}()
	// A deferred screenshot belongs to the previous completed VM frame.
	// Take it before advancing animations or replacing scene objects.
	if s.captureRequested {
		s.finishScreenCapture()
	}
	now := time.Now()
	delta := hintDelta
	if delta == 0 {
		delta = 16
	}
	if !s.lastPump.IsZero() {
		real := uint32(now.Sub(s.lastPump).Milliseconds())
		if real > 0 && real <= 250 {
			delta = real
		} else if real > 250 {
			delta = 250
		}
	}
	s.lastPump = now
	s.deltaMS = delta
	s.clockMS = s.clockMS + delta
	if err := s.gesture.frame(s); err != nil {
		s.lastErr = err.Error()
		s.finished = true
		return core.StepFaulted
	}
	for i := range s.timers {
		s.timers[i] += delta
	}
	if err := s.advanceNativeMovies(delta); err != nil {
		s.lastErr = err.Error()
		s.finished = true
		return core.StepFaulted
	}
	if s.nativeMovie != nil && s.nativeMovie.modal {
		return core.StepContinue
	}
	// 场景轨道/动画/淡变/条纹/遮罩/地震每帧先推进，再执行脚本：等待命令
	// （0x22b 等）依赖推进后的状态查询是否结束，顺序与 Rust advance_frame 一致。
	if s.scene != nil && s.scene.advanceFrame(delta) {
		s.dirty = true
	}
	for _, text := range s.message.Texts {
		text.advanceGlyphs(delta)
	}
	for _, window := range s.message.Windows {
		if window != nil && advanceObject(window.Object, delta) {
			s.dirty = true
		}
	}
	if s.family == format.SaveFamilyCVNS {
		s.cvnsSceneAdvance(delta)
		s.cvnsMessages.advanceFrame(delta, &s.cvnsTexts, s.fontFaceName)
	}
	auxChanged, err := s.auxiliaryHost().advanceAuxiliaryMotion(delta)
	if err != nil {
		s.lastErr = err.Error()
		s.finished = true
		return core.StepFaulted
	}
	s.dirty = s.dirty || auxChanged
	if err := s.advanceSequence(delta); err != nil {
		s.lastErr = err.Error()
		s.finished = true
		return core.StepFaulted
	}
	if s.scene.Cameras[0].words[camWordMoving] != 0 || s.scene.Cameras[1].words[camWordMoving] != 0 || s.effectView.Motion != nil {
		s.beatDirty()
	}
	camAdvanceCameras(&s.scene.Cameras, delta, true)
	if m := s.effectView.Motion; m != nil && !m.camAdvance(delta, &s.effectView.Words) {
		s.effectView.Motion = nil
	}
	if err := s.advanceParticles(delta); err != nil {
		s.lastErr = err.Error()
		s.finished = true
		return core.StepFaulted
	}
	s.autoElapsed += 0 // 自动推进计时在消息等待命令里累加（见 wait 处理）

	if s.quit {
		s.step = core.StepFinished
		return s.step
	}
	if s.finished {
		s.step = core.StepFinished
		return s.step
	}

	// 回调分派：自动回调在帧首执行已 armed 且启用的槽（Rust lifecycle 的
	// dispatch_callbacks），有则跑一小片并保持本帧继续。
	if err := s.dispatchFrameCallbacks(); err != nil {
		s.lastErr = err.Error()
		s.finished = true
		return core.StepFaulted
	}

	budget := 200000 // 单帧指令预算：足够跑完一页文本的脚本，又不会无限循环卡死宿主
	for i := 0; i < budget; i++ {
		m := s.cur()
		// 跨脚本返回必须在 Step 之前拦截：Go Machine 的 ScriptReturn 只认
		// slot==0 同脚本返回，common 脚本的返回要切回调用方机器（见 preScriptReturn）。
		handled, err := s.preScriptReturn()
		if err != nil {
			s.lastErr = err.Error()
			core.Logf("%s. Recent commands (PC, stack, op, slot), offset %d: %#v", s.lastErr, s.nextTrace, s.recentCommands)
			s.finished = true
			return core.StepFaulted
		}
		if handled {
			continue
		}
		kind, cmd, err := m.Step()
		if err != nil {
			s.lastErr = fmt.Sprintf("cmvs: %s (script slot %d): %v", decodeText(s.machineName[s.curSlot]), s.curSlot, err)
			core.Logf("%s", s.lastErr)
			// 出错后不要反复重试同一条：停在原地并报告 Faulted，宿主会显示错误。
			// 但保持 StepContinue 的宿主轮询会不停调用 Run——用 finished 锁住避免刷屏。
			s.finished = true
			return core.StepFaulted
		}
		switch kind {
		case vm.StepContinue:
			continue
		case vm.StepDone:
			s.finished = true
			return core.StepFinished
		case vm.StepYield:
			// 系统命令 0（空命令）让出本帧，相当于原版的帧同步。
			return s.currentStepLocked()
		case vm.StepSystem:
			s.recentCommands[s.nextTrace] = commandTraceEntry{m.PC, uint32(m.Stack.LenBytes()), 0x2000 + cmd, uint8(s.curSlot)}
			s.nextTrace = (s.nextTrace + 1) % len(s.recentCommands)
			step, stop, derr := s.dispatch(cmd)
			if derr != nil {
				s.lastErr = fmt.Sprintf("cmvs: %s code+0x%x command 0x%x: %v", decodeText(s.machineName[s.curSlot]), m.PC, 0x2000+cmd, derr)
				core.Logf("%s", s.lastErr)
				s.finished = true
				return core.StepFaulted
			}
			if stop {
				return s.currentStepLocked()
			}
			_ = step
		}
	}
	// 预算耗尽：本帧还没停，继续下一帧（脚本在忙循环或等待动画）。
	return core.StepContinue
}

func (s *Session) currentStepLocked() core.Step {
	switch {
	case s.quit, s.finished:
		return core.StepFinished
	case s.pendingMovie != nil:
		return core.StepAwaitMovie
	case s.namePending != nil && !s.namePending.done:
		return core.StepAwaitName
	case s.dialogPending != nil && !s.dialogPending.done:
		return core.StepAwaitName
	case s.buttons.awaitingChoiceLocked():
		return core.StepAwaitChoice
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

// The VM uses one stack and call-frame table across all loaded script images.
func (s *Session) preScriptReturn() (bool, error) {
	m := s.cur()
	script := m.Script()
	if script == nil {
		return false, nil
	}
	code := script.Code
	pc := int(m.PC)
	if pc < 0 || pc+2 > len(code) || code[pc] != 0x14 || code[pc+1] != 0x04 {
		return false, nil
	}
	slot, err := m.Stack.PeekU32(4)
	if err != nil {
		return false, err
	}
	next, err := m.Stack.PeekU32(8)
	if err != nil {
		return false, err
	}
	repeat, err := m.Stack.PeekU32(12)
	if err != nil {
		return false, err
	}
	n := len(s.crossCalls)
	if slot > 3 || s.machines[slot] == nil || !s.machines[slot].IsBoundary(next) ||
		n != 0 && s.crossCalls[n-1] != int(slot) {
		return false, fmt.Errorf("cmvs: %s code+0x%x invalid script return (slot %d to %d at %#x, repeat %d, callers %v, stack %d)",
			decodeText(s.machineName[s.curSlot]), pc, s.curSlot, slot, next, repeat, s.crossCalls, m.Stack.LenBytes())
	}
	if err := m.Stack.Discard(12); err != nil {
		return false, err
	}
	target := s.machines[slot]
	target.Stack = m.Stack
	if target != m {
		target.ImportFrames(m.ExportFrames())
	}
	if err := target.JumpTo(next); err != nil {
		return false, err
	}
	target.RepeatCount = repeat
	s.curSlot = int(slot)
	if n != 0 {
		s.crossCalls = s.crossCalls[:n-1]
	}
	return true, nil
}

// transferStack 复刻 Rust 的 transfer_stack：复制栈、丢掉参数字节、
// 逆序压入 (repeat, 返回PC, 当前槽)，供 enter_common/call_script 切槽后使用。
func (s *Session) transferStack(m *vm.Machine, argBytes int) (*vm.ParameterStack, bool) {
	pendingPC, _, ok := m.PendingSystem()
	if !ok || len(s.crossCalls) >= 256 {
		return nil, false
	}
	ret := pendingPC + 2
	if !m.IsBoundary(ret) {
		return nil, false
	}
	st := m.Stack.Clone()
	if err := st.Discard(argBytes); err != nil {
		return nil, false
	}
	for _, v := range []uint32{m.RepeatCount, ret, uint32(s.curSlot)} {
		if err := st.PushU32(v); err != nil {
			return nil, false
		}
	}
	// 清掉源机器的挂起（JumpTo 到返回点），否则回到源槽时会重复分派同一条命令。
	_ = m.JumpTo(ret)
	return st, true
}

// enterCommonScript 处理 0x2081/0x2412：切到 common 槽并执行其入口。
// 返回的机器与源机器共用 State，Stack 换成转移后的栈——这与 Rust 一致，
// 因为跨脚本返回（0x414）就是从这个栈里读 (slot,next,repeat) 的。
func (s *Session) enterCommonScript(slot int, name []byte, script *format.Script, argBytes int) error {
	if slot < 0 || slot > 2 {
		return fmt.Errorf("cmvs: common slot must be 0..2")
	}
	dst := slot + 1
	if s.curSlot == dst {
		return fmt.Errorf("cmvs: cannot replace an active common script")
	}
	for _, c := range s.crossCalls {
		if c == dst {
			return fmt.Errorf("cmvs: cannot replace an active common script")
		}
	}
	src := s.cur()
	st, ok := s.transferStack(src, argBytes)
	if !ok {
		return fmt.Errorf("cmvs: common-script transfer stack failed")
	}
	nm := s.newMachineForScript(script)
	nm.Stack = st
	nm.ImportFrames(src.ExportFrames())
	s.machines[dst] = nm
	s.machineName[dst] = append([]byte{}, name...)
	s.crossCalls = append(s.crossCalls, s.curSlot)
	s.curSlot = dst
	return nil
}

// switchMainScript 处理 0x2080：替换主脚本、清栈与跨槽调用链（Rust replace_main）。
func (s *Session) switchMainScript(name []byte, script *format.Script) {
	nm := s.newMachineForScript(script)
	s.machines[0] = nm
	s.machineName[0] = append([]byte{}, name...)
	for i, callback := range s.callbacks {
		if callback != nil && callback.scriptSlot == 0 {
			s.callbacks[i] = nil
			s.armed[i] = false
		}
	}
	s.crossCalls = nil
	s.curSlot = 0
	s.beatDirty()
}

// callOtherScript 处理 0x208a 回调调用：切到登记槽并跳目标 PC（栈转移规则同 enter_common）。
func (s *Session) callOtherScript(dstSlot int, target uint32) error {
	if dstSlot < 0 || dstSlot > 3 || s.machines[dstSlot] == nil {
		return fmt.Errorf("cmvs: callback script slot unavailable")
	}
	src := s.cur()
	dst := s.machines[dstSlot]
	if !dst.IsBoundary(target) {
		return fmt.Errorf("cmvs: callback target is not an instruction boundary")
	}
	st, ok := s.transferStack(src, 4)
	if !ok {
		return fmt.Errorf("cmvs: callback transfer stack failed")
	}
	dst.Stack = st
	if dst != src {
		dst.ImportFrames(src.ExportFrames())
	}
	dst.PC = target
	dst.RepeatCount = 0
	_ = dst.JumpTo(target)
	s.crossCalls = append(s.crossCalls, s.curSlot)
	s.curSlot = dstSlot
	return nil
}

func (s *Session) beatDirty() {
	s.dirty = true
	s.textSeq++
}

// Automatic callbacks share the VM stack. Push the interrupted context and
// intermediate callbacks in registration-slot order so the last one runs first.
func (s *Session) dispatchFrameCallbacks() error {
	if s.family == format.SaveFamilyCMVS && s.cbSuspend {
		return nil
	}
	var due [64]*callbackRec
	n := 0
	armed := s.armed
	s.armed = [64]bool{}
	for index, cb := range s.callbacks {
		if cb == nil || !cb.enabled {
			continue
		}
		eligible := index == 28
		if s.cbAutoOn {
			if s.family == format.SaveFamilyCVNS {
				switch {
				case index >= 3 && index <= 5:
					eligible = true
				case index >= 10 && index <= 13:
					message := s.cvnsMessages.Messages[index-10]
					eligible = message != nil && message.Visible
				case index >= 32:
					eligible = armed[index]
				}
			} else {
				switch {
				case index >= 3 && index <= 6:
					eligible = true
				case index >= 10 && index <= 17:
					window := s.message.Windows[index-10]
					eligible = window != nil && window.Visible
				}
			}
		}
		if eligible {
			if cb.scriptSlot < 0 || cb.scriptSlot >= len(s.machines) {
				return fmt.Errorf("cmvs: automatic callback %d refers to an invalid script slot", index)
			}
			machine := s.machines[cb.scriptSlot]
			if machine == nil || !machine.IsBoundary(cb.target) {
				return fmt.Errorf("cmvs: automatic callback %d target is invalid", index)
			}
			due[n], n = cb, n+1
		}
	}
	if n == 0 {
		return nil
	}
	src := s.cur()
	stack := src.Stack.Clone()
	var callers [64]int
	slot, pc, repeat := s.curSlot, src.PC, src.RepeatCount
	for i, callback := range due[:n] {
		for _, word := range [...]uint32{repeat, pc, uint32(slot)} {
			if err := stack.PushU32(word); err != nil {
				return err
			}
		}
		callers[i] = slot
		slot, pc, repeat = callback.scriptSlot, callback.target, 0
	}
	dst := s.machines[slot]
	if err := dst.JumpTo(pc); err != nil {
		return err
	}
	dst.Stack, dst.RepeatCount = stack, repeat
	if dst != src {
		dst.ImportFrames(src.ExportFrames())
	}
	s.crossCalls = append(s.crossCalls, callers[:n]...)
	s.curSlot = slot
	return nil
}

// ---------------- Compose / 宿主数据出口 ----------------

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return false, errNotOpen
	}
	need := s.screenW * s.screenH * 4
	if dst == nil || n < need {
		return false, nil
	}
	if s.captureRequested {
		s.finishScreenCapture()
	}
	size := [2]int{s.screenW, s.screenH}
	if s.family == format.SaveFamilyCMVS && !s.dirty && s.composedAt == uintptr(dst) && s.composedSize == size {
		return false, nil
	}
	// A new host buffer needs a complete image even when the scene has not changed.
	s.composeFrameLocked(unsafe.Slice((*byte)(dst), need))
	s.composedAt, s.composedSize, s.dirty = uintptr(dst), size, false
	return true, nil
}

// Audio 取走自上次调用以来的音频事件。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.audioEvents
	s.audioEvents = nil
	return out
}

func (s *Session) pushAudio(ev core.AudioEvent) {
	s.audioEvents = append(s.audioEvents, ev)
}

func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visibleTextLocked()
}

func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buttons.choicesLocked()
}

func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := core.State{
		Bgm:                  s.bgmName,
		MessageWindowVisible: s.message.windowVisibleLocked(),
		EngineMessageWindow:  s.message.windowVisibleLocked(),
		BackLogActive:        s.message.backlogShown,
		HostRequest:          s.messageTextHint(),
	}
	if s.machines[0] != nil {
		st.PC = s.machines[0].PC
		st.Scene = uint32(s.curSlot)
	}
	if s.flags.auto {
		st.PlaybackModes |= core.PlaybackModeAuto
	}
	if s.flags.skip {
		st.PlaybackModes |= core.PlaybackModeSkip
	}
	if s.namePending != nil && !s.namePending.done {
		st.AwaitingName = true
		st.EnginePrompt = true
		st.PromptIsYesNo = s.namePending.resultMode
	}
	st.AutoWait = int(s.autoBase)
	return st
}

// messageTextHint 返回待宿主执行的界面请求（无请求时为空串）。
func (s *Session) messageTextHint() string { return s.hostRequest }

func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.family == format.SaveFamilyCVNS {
		return s.cvnsMessages.cvnsMsgTextRuns(&s.cvnsTexts)
	}
	return append(s.message.textRunsLocked(s), s.auxiliaryTextRuns()...)
}

func (s *Session) Scenes() []core.Scene { return nil }

func (s *Session) TextList() []core.TextUnit { return nil }

func (s *Session) AssetSize(path string) int { return 0 }

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int { return 0 }

func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// PlaybackMovie 实现 core.PlaybackMovieReporter。
func (s *Session) PlaybackMovie() core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingMovie == nil {
		return core.PlaybackMovie{}
	}
	return core.PlaybackMovie{
		Path:    s.pendingMovie.path,
		Serial:  s.pendingMovie.serial,
		Loop:    s.pendingMovie.loop,
		Gain:    s.volumeGain(s.settings.movie),
		KeySkip: true,
	}
}

func (s *Session) UpdatePlaybackMovie(serial, positionMS, loops uint32) {}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if s.pendingMovie != nil && (serial == 0 || s.pendingMovie.serial == serial) {
		s.stopHostMovie()
	}
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

// CurrentMovie 实现 core.MovieExposer。
func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingMovie == nil {
		return ""
	}
	return s.pendingMovie.path
}

// MovieSerial 实现 core.MovieExposer。
func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingMovie == nil {
		return 0
	}
	return int(s.pendingMovie.serial)
}

// FinishMovie 实现 core.MovieFinisher。
func (s *Session) FinishMovie() (core.Step, error) {
	return s.FinishPlaybackMovie(0)
}

// volumeGain 把 0..256 的原版音量换算成宿主的 0..1（与全仓 MovieGainExposer 约定一致）。
func (s *Session) volumeGain(v uint32) float64 {
	if v > 256 {
		v = 256
	}
	return float64(v) / 256.0
}

// sortedKeys 帮助需要稳定遍历顺序的调试/存档代码。
func sortedKeys[V any](m map[uint32]V) []uint32 {
	keys := make([]uint32, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}
