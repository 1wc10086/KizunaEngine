package rt

import (
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// 启动配置。
type BootConfig struct {
	// EntryLabel 是入口标签名（默认 SYSTEM_START）。
	EntryLabel string
	// FPS 是帧率初值（脚本 FPS[SET=…] 可覆盖）。
	FPS uint32
	// StartMS 是注入时钟起点（毫秒）。
	StartMS uint32
	// FrameMS 是每逻辑帧毫秒（WAIT[TIME] 与 @_TIME 同源）。
	FrameMS uint32
	// ScriptKey 是脚本 XOR 密钥（默认 CRC32("Yu-ris")）。
	ScriptKey [4]byte
	// DebugMode 是 @_DEBUGMODE 真值（来自工程 projectconfig.txt）。
	DebugMode bool
	// ScreenColor 是 @_SCREEN_COLOR = 当前色深（bpp）。宿主显示层注入。
	ScreenColor uint32
	// MediaReadonly 是 @_MEDIA_READONLY（宿主判定数据盘是否可写）。
	MediaReadonly bool
	// OSSound 是 @_OS_SOUND（宿主音频层注入）。
	OSSound bool
	// DXMode 是 @_DXMODE（宿主显示能力注入）。
	DXMode uint32
	// WindowInitPos 是 @_WINDOW_INIT_POS（yscfg.dat 第 10 个 int）。
	WindowInitPos int64
	// SavePathType 是 @_SAVE_PATH_TYPE（宿主从 yssfs.dat 读入）。
	SavePathType int64
	// RNGSeed 是 MATH[RND] 的 MT19937 种子（缺省 5489 保证确定性）。
	RNGSeed uint32
	// RecordEvents 决定是否把逐命令事件（Command/Jump/Wait/…）入队。
	//
	// 为什么要有这个开关：事件流是**对拍/取证**设施（golden 逐条比对），
	// 生产运行里没人读 Command 事件。参考实现（yu-rt 的 record_events）
	// 在 false 时直接跳过整条命令的参数求值——那是热路径最大开销：
	// 每条命令都要把全部窗口求值一遍（12.5k 命令/帧 × ~15µs = 183ms/帧，
	// 逻辑时钟每帧只有 16ms，游戏时间因此慢 11 倍，表现为"加载/黑屏几分钟"）。
	//
	// false 时：图形/窗口/影片域事件仍**同步**喂给图形宿主（同 tick 的
	// CGINFO 必须读到最新图层），其余事件不入队；频度统计不受影响。
	RecordEvents bool
	// Codec is also the default for text and names in callers without a patch profile.
	Codec format.Codec
	// Codecs separates execution, presentation and resource names for translated games.
	Codecs *format.CodecConfig
	// Tunnel maps display-only CP932 carrier pairs. Script comparisons still use raw bytes.
	Tunnel *format.TunnelTable
	// Translation is an optional pre-encoded runtime overlay owned by this VM.
	Translation *TranslationTable
	// DiskFreeBytes is an optional platform snapshot for PRODUCT[COM=34].
	DiskFreeBytes uint64
	// Paths 是宿主注入的路径系统变量。
	Paths HostPaths
	// SystemPath/SavePath 等（HostPaths 的便捷字段）。
	// Argv 是 @_ARGV 的命令行参数（宿主注入；缺省空）。
	Argv [][]byte
	// LocalTime 是 @_TIME 的宿主本地时间基准（nil = 用注入毫秒的 UTC 回退）。
	LocalTime *HostLocalTime
}

// HostLocalTime 是宿主注入的**本地**日期时间（@_TIME 的手册语义）。
//
// 内核不读墙钟（A3）：宿主启动时读一次系统本地时间注入；@_TIME(0,k) 在其上
// 叠加游戏逻辑流逝，@_TIME(1,k) 返回注入值本身。
type HostLocalTime struct {
	Year, Month, Day            int64
	Hour, Minute, Second, Milli int64
}

// NewHostLocalTime 校验并构造；字段越界返回 nil（宿主必须给合法本地时间）。
func NewHostLocalTime(year, month, day, hour, minute, second, milli int64) *HostLocalTime {
	if month < 1 || month > 12 || day < 1 || day > 31 ||
		hour < 0 || hour > 23 || minute < 0 || minute > 59 ||
		second < 0 || second > 59 || milli < 0 || milli > 999 {
		return nil
	}
	return &HostLocalTime{Year: year, Month: month, Day: day, Hour: hour, Minute: minute, Second: second, Milli: milli}
}

// HostPaths 是宿主注入的路径系统变量（basic/svariable.html）。
type HostPaths struct {
	SystemPath   []byte
	SavePath     []byte
	AppDataPath  []byte
	PersonalPath []byte
	ProjectPath  []byte
	// Disk I/O must use the original paths; their script projections may
	// have replaced characters not representable by the game's code page.
	systemRoot   string
	saveRoot     string
	appDataRoot  string
	personalRoot string
}

// DefaultBootConfig 返回默认启动配置。
func DefaultBootConfig() BootConfig {
	return BootConfig{
		EntryLabel:   "SYSTEM_START",
		FPS:          60,
		FrameMS:      16,
		ScriptKey:    format.DefaultKey,
		ScreenColor:  32,
		OSSound:      true,
		RNGSeed:      5489,
		Codec:        format.CodecCp932,
		SavePathType: 0,
	}
}

// DefaultEventCapacity 是事件流默认容量上限（超过即丢最旧并记账）。
// 参考实现 DEFAULT_EVENT_CAPACITY = 1<<20（crates/yu-rt/src/vm.rs:53）；
// 本移植取 65536，够覆盖一次 golden 对拍的窗口且内存有界。
const DefaultEventCapacity = 65536

// GosubFrame 是 GOSUB 一层。
type GosubFrame struct {
	ReturnScript uint32
	ReturnPC     uint32
	BaseA        byte
	args         callParameters
	returns      callParameters
	IfDepth      int
	LoopDepth    int
}

// NewGosubFrame 建 GOSUB 帧。
func NewGosubFrame(returnScript, returnPC uint32, baseA byte) *GosubFrame {
	return &GosubFrame{ReturnScript: returnScript, ReturnPC: returnPC, BaseA: baseA}
}

// IfFrame 是 IF 块帧。
type IfFrame struct {
	EntryPC   uint32
	EndPC     uint32
	BaseA     byte
	LoopDepth int
}

// LoopFrame 是 LOOP 帧。
type LoopFrame struct {
	BodyPC  uint32
	EndPC   uint32
	Limit   int64
	Counter int64
	IfDepth int
	BaseA   byte
}

// ExecState 是一个任务的执行位。
type ExecState struct {
	ScriptID   uint32
	PC         uint32
	BaseA      byte
	TextLine   int64
	NextVoice  int64
	Frames     []*GosubFrame
	IfStack    []IfFrame
	Loops      []LoopFrame
	TaskInts   [16]int64
	TaskFloats [16]float64
	TaskStrs   [16][]byte
}

// NewExecState 建执行位（基帧 = 自身脚本/pc）。
func NewExecState(scriptID, pc uint32) *ExecState {
	return &ExecState{
		ScriptID: scriptID,
		PC:       pc,
		Frames:   []*GosubFrame{NewGosubFrame(scriptID, pc, 0)},
		// IF/LOOP 栈按嵌套上限一次预分配：ERIS 每帧上万条命令，主循环里
		// IF/LOOPEND 反复 `append` 扩容是 profile 里 opIf(11.5%) 与
		// opLoopend(8%) 分配的全部来源。上限 64 已在 opIf/opLoop 处强制，
		// 预分配后全程零扩容。
		IfStack: make([]IfFrame, 0, nestLimit),
		Loops:   make([]LoopFrame, 0, nestLimit),
	}
}

// CmdWindow 是一个窗口 + 其载荷。
type CmdWindow struct {
	Rec       WindowRec
	Payload   []byte
	Instrs    []RawInstr
	HasInstrs bool
	Const     *Value
	// SingleVar is a lone 0x48 value load. A standalone 0x56/0x76 is an
	// lvalue reference, not a value; do not bypass the evaluator's type check.
	SingleVar *VarRef
	EvalFails bool
	// Simple 是 IF/LET/WAIT 等热路径的预编译简单表达式（常量/变量/一次
	// 整数二元运算）。Simple.Kind == SimpleNone 表示回退通用栈机。
	//
	// 与参考 `yu-rt/src/expr.rs` 的 `CmdWindow.simple` 同构：按站点建一次，
	// 之后每次执行省掉槽栈构造和逐指令分派。
	Simple SimpleExpr
	// lvaluePlan 是 LET 左值窗口的预编译计划（lvaluePlanOK 为真才有效）。
	lvaluePlan   LValuePlan
	lvaluePlanOK bool
}

// IsEmpty 报告窗口载荷是否为空。
func (w *CmdWindow) IsEmpty() bool { return len(w.Payload) == 0 }

// Cmd 是一条命令的视图（已从脚本里取出）。
type Cmd struct {
	Opcode     byte
	Name       string
	PC         uint32
	Windows    []CmdWindow
	ParamNames []string
	// varact 是该命令的 VARACT 参数计划（惰性建一次，之后永久复用）。
	//
	// 参数名表来自工程 ysc，是静态的；旧实现在**每条命令执行时**都用
	// `strings.HasPrefix` 扫一遍全部参数名重建计划（profile 里 `buildVaractPlan`
	// 占 START 期 CPU 的 15%），纯属重复劳动。
	varact      varactPlan
	varactReady bool
}

// Vm 是运行核。
type Vm struct {
	src    vfs.DataSource
	tables TableSet
	sched  *Scheduler
	store  *VariableStore
	exec   map[TaskID]*ExecState
	// 当前泵任务的执行位缓存（同一任务连续推进时不碰 map）。
	execSlot    *ExecState
	execSlotID  TaskID
	execSlotSeq uint64

	events []VmEvent
	diags  []diag.Diag
	// recordEvents 见 BootConfig.RecordEvents。false = 生产路径。
	recordEvents bool
	// Only script/PC/opcode are retained for default terminal diagnostics;
	// full argument events are still opt-in.
	recentCommands [recentCommandLimit]CommandSite
	commandsSeen   uint64
	// countCommands 打开时在 StepCommand 里累计命令名分布（诊断用，默认关）。
	countCommands bool
	cmdCounts     map[string]uint64
	// eventCapacity 是事件流的容量上限（recordEvents=true 时生效）。
	// 参考 DEFAULT_EVENT_CAPACITY = 1<<20（crates/yu-rt/src/vm.rs:53），
	// 本移植取更小的默认值 65536：Go 侧 VmEvent 更大且通常每帧 drain。
	eventCapacity int
	// eventsDropped 是因容量上限被丢弃的**最旧**事件数（访问器 EventsDropped）。
	eventsDropped uint64
	// assetSizeCache 是资产像素尺寸探测缓存（键 = CG[FILE] 原始字节；
	// nil 值表示"探测过但不存在"，避免按钮系统重复触发 IO）。
	assetSizeCache assetSizeCache
	effects        []Effect
	scriptErrs     []string

	frame uint64
	nowMS uint32
	// liveNow 只供命令在长帧中查询；调度、输入和文字使用帧起点。
	liveNow func() uint32
	startMS uint32
	frameMS uint32
	fps     uint32
	skip    bool
	// playbackAdvance/playbackSkip 是宿主“逐显示 tick”播放推进位。
	//
	// 只被 `TickAt` 的自动文本揭示路径消费：它们**不会**写任何输入计数器，
	// 因此脚本可见的 `_KEY_*`/`_MOUSE_*` 状态、按钮脚本与菜单命中都不受
	// 影响（宿主只是想推进引擎自管的自动文本行时用）。
	//   - playbackSkip 并入 pre-layout skip（等价按住 SKIPBUTTON，按脚本配置）；
	//   - playbackAdvance 并入 post-layout click（等价本帧点击一次）。
	playbackAdvance bool
	playbackSkip    bool
	// An ordinary click requests fast reveal after layout has already run.
	// The display host must not present that request as the completed line.
	textPresentationPending bool
	textTotal               int64
	screen                  [2]uint32

	debugMode     bool
	screenColor   uint32
	paths         HostPaths
	mediaReadonly bool
	osSound       bool
	dxMode        uint32
	windowInitPos int64
	savePathType  int64
	diskFreeBytes uint64
	codec         format.Codec
	// A nil name codec keeps legacy callers' single-codec behaviour, including
	// the small VMs constructed directly by tests.
	nameCodec   *format.Codec
	textTunnel  *format.TunnelTable
	translation *TranslationTable
	// eval is reused by the single-threaded command pump so ordinary expressions
	// use its fixed-size stack rather than allocating one per window.
	eval *Evaluator

	rng       *MT19937
	handlerOf []HandlerKind
	// paramPlans 是 (opcode, 参数槽) → (1 基编号, 目标类型)。
	paramPlans [][]ParamPlan
	// cmdCache 按脚本号 → pc 直接下标。
	cmdCache [][]*Cmd
	// scriptSlot 是最近一次 ensureScript 命中的脚本。
	//
	// StepCommand 每条命令先 ensureScript（tables.Scripts[scriptID]）再
	// fillCmd（同样的查表），两次 map 探测是纯重复。缓存 (scriptID, *ScriptFile)
	// 后命中只需一次整数比较；ScriptFile 一经装载就常驻（本包内没有删除路径），
	// 因此指针天然稳定。SetCodec/SetTranslation 会清空命令视图，一并失效。
	scriptSlot   *ScriptFile
	scriptSlotID uint32
	// text 是文本层状态（TEXT/_/WORD/RETURNCODE 的系统侧语义）。
	text *TextState
	// input 是输入状态机（键计数器 + 光标）。
	input *InputState
	// sysvars 是系统变量 ABI 表（id → 名字/类型/维数）。
	sysvars SysVarTable
	// PRODUCT fills this only for the commercial scenario runtime.
	dropFiles             []string
	lastScenarioLines     int
	scenarioLexer         format.ScenarioLexState
	scenarioMissingArrays bool
	productReported       map[int64]struct{}
	// binding 是输入系统变量 id ↔ 按钮名 ↔ 引擎码映射（启动期由 sysvars 建好）。
	binding *InputBinding
	// dialogs 是挂起的 DIALOG 回答（模态）。
	dialogs []pendingDialog
	// dialogSeq 是 DIALOG 请求的 ID 分配器。
	dialogSeq uint64
	// saveHost 是存档宿主（session 实现；nil = 数据盘只读）。
	saveHost SaveHost
	// gfxCapture 是图层像素捕获（session 实现 SAVE[ID] 时注入；nil = 不支持）。
	gfxCapture   func(id []byte) ([]byte, bool)
	layerCapture func(id []byte) (CapturedImage, bool)
	// layerRestorer 是 LOAD[ID] 的图层像素回写钩子（session 注入；nil = 不支持）。
	// gfx 只提供捕获（Capture），不提供恢复，恢复要走捕获状态机的 Restore。
	layerRestorer func(id []byte, img CapturedImage) (bool, diag.Diag)
	// sound 是声音域状态机（SOUND/SOUNDEND 的节点表）。
	sound *SoundState
	// scriptposWire 是 SAVE/LOAD 的脚本位标编码格式。
	scriptposWire int
	// frameNumber 是当前逻辑帧号（事件流用）。
	logicalFrame uint64
	// 文本状态（最近一次 RETURNCODE 的文本行）。
	textLine  int64
	nextVoice int64
	// 任务链投影（TASKINFO 数据源）。
	taskView []TaskView
	// 影片状态。
	movieFile    []byte
	moviePlaying bool
	movieVolume  int64
	// 宿主请求的退出/重启。
	restart bool
	// programRestart 是 END 的 restart 位（传给 ProgramExit 载荷）。
	programRestart bool
	// 已装载脚本的初值应用标记。
	globalsApplied bool
	// currentText 是当前文本缓冲（宿主显示用）。
	currentText string
	// audioEvents 是待消费的音频事件。
	audioEvents []AudioEvent
	// clipboard 是 CLIPACT 写、CLIPINFO 读的内核剪贴板。
	// 放在内核而不是宿主:两端都在同一次运行里,跨层往返只会引入时序歧义。
	clipboard []byte
	// commandEnable 是 ERROR[COM_*] 写的逐命令启用表(128 槽,初值全 1)。
	// 官方表的消费者尚未定位,这里保存但不据此改变分派。
	commandEnable []byte
	// registryHost 是 REGINFO 的注册表读取宿主(session 注入;nil = 不支持,
	// 此时按官方失败分支写默认值)。
	registryHost RegistryHost
	// gfxHost 是图形状态查询宿主(session 注入)。CGINFO/WINDOWINFO 这类
	// INFO 命令必须在脚本执行期读到图层状态,而 GfxState 由会话持有 ——
	// 通过接口注入,保持 rt 不反向依赖 session。
	gfxHost GraphicsHost
	// movieInfo 是影片容器元信息的会话内缓存(同一资产只解一次头)。
	movieInfo *movieInfoCache

	// sysCount 是系统变量数量（id < sysCount = 系统变量区）。
	// 取自 ABI 表长度，不是代码常量（引擎 §3.10 的 id 判据）。
	sysCount uint16
	// argv 是 @_ARGV 的命令行参数。
	argv [][]byte
	// localTime 是 @_TIME 的宿主本地时间基准（nil = UTC 回退）。
	localTime *HostLocalTime
	// menuCode 是 @_MENUCODE（菜单域宿主选中项推入/脚本写入）。
	menuCode int64
	// windowExec 是 @_WINDOW_EXEC_MAX/MIN/CLOSE/CAPTION 的有符号字节状态。
	windowExec [4]int64
	// movieGeometry 是 MOVIE 的画面几何（X/Y/SX/SY，0 = 铺满）。
	movieGeometry MovieGeometryXY
	// movieHost 是 MOVIE 播放后端（宿主注入；nil = 无播放器，只持播放意图）。
	movieHost MovieBackendHost
	// textLayerProbe 是 TEXT[ID] 的图层尺寸探针（session 注入；nil = 无条件接受）。
	textLayerProbe func(id []byte) (int64, int64, bool)
	// scriptErrorReported 标记默认槽脚本错误已上报一次（引擎 [0x5e4f84]）。
	scriptErrorReported bool
	// scriptErrorSlots 是按 opcode 去重的默认槽诊断表。
	scriptErrorSlots map[byte]bool
	// varSnapshots 是 SAVE 的整组快照缓存（诊断/测试用；见 GlobalsOfGroup）。
	globalRestore []GlobalRestore
	// lastGlobalRestore 是 VARACT[INIT] 的掩码→generation 记忆化表。
	lastGlobalRestore map[int]uint64
	// taskinfoTypeReported 是 TASKINFO 类型不符诊断的去重表。
	taskinfoTypeReported map[string]bool
	// fontFamilies 是已安装字体族清单（FONTINFO[NO]/NUM 的数据源，宿主注入）。
	fontFamilies      [][]byte
	fontCatalogLoaded bool
	// fontEngineFamilies 是**引擎内置默认** family 名集合：脚本 FONT[NAME=…]
	// 写这些名字时实际渲染的仍是宿主默认字体，所以 FONTINFO[NAME] 要回落
	// 到 fontDefaultName（参考 state.rs:2719-2737 的同款判据）。
	fontEngineFamilies [][]byte
	// fontDefaultName 是宿主默认字体名（FONTINFO[NAME] 未设置时的回答）。
	fontDefaultName []byte
}

// MovieGeometryXY 是 MOVIE 命令的画面几何（窗口坐标系浮点）。
//
// SX/SY = 0 表示"未指定"：官方缺省按影片原尺寸铺满窗口，内核用 0 交给宿主
// 按同一规则换算（不做解码，不猜尺寸）。
type MovieGeometryXY struct {
	X, Y, SX, SY float64
}

// GlobalRestore 是 VARACT[INIT] 可恢复的一条全局变量（启动期投影）。
type GlobalRestore struct {
	Var    VarRef
	Ty     ElemType
	Dims   []int
	Init   Value
	Group  byte
	Family int // 0 INT / 1 FLT / 2 STR
}

// RegistryHost 由宿主实现:读取一个注册表值。返回 (值, 是否成功)。
// 值可以是 string(字符串值)或 int64(DWORD,按 4 字节原始值语义处理)。
type RegistryHost interface {
	ReadValue(hive, subkey string, name []byte) (any, bool)
}

// GraphicsHost 是图形状态的只读查询面(INFO 类命令用)。
// 由会话用 GfxState 实现并注入,让运行核能在脚本执行期读到"当前画面状态"。
type GraphicsHost interface {
	QueryCGInfo(id []byte, flags []string) (Value, diag.Diag)
	QueryWindowInfo(flags []string) (Value, diag.Diag)
}

// ParamPlan 是 GOSUB/RETURN 的参数计划项。
type ParamPlan struct {
	Number int
	Type   ParamKind
}

// MT19937 是 MATH[RND] 的确定性随机数（DIV-RT-014）。
type MT19937 struct {
	state [624]uint32
	index int
}

// NewMT19937 建种子化的 MT19937。
func NewMT19937(seed uint32) *MT19937 {
	m := &MT19937{index: 624}
	m.state[0] = seed
	for i := 1; i < 624; i++ {
		m.state[i] = 1812433253*(m.state[i-1]^(m.state[i-1]>>30)) + uint32(i)
	}
	return m
}

// Next 产出下一个随机数。
func (m *MT19937) Next() uint32 {
	if m.index >= 624 {
		for i := 0; i < 624; i++ {
			y := (m.state[i] & 0x80000000) | (m.state[(i+1)%624] & 0x7FFFFFFF)
			m.state[i] = m.state[(i+397)%624] ^ (y >> 1)
			if y&1 != 0 {
				m.state[i] ^= 0x9908B0DF
			}
		}
		m.index = 0
	}
	y := m.state[m.index]
	m.index++
	y ^= y >> 11
	y ^= (y << 7) & 0x9D2C5680
	y ^= (y << 15) & 0xEFC60000
	y ^= y >> 18
	return y
}

// Boot 启动运行核（单根）。
func Boot(src vfs.DataSource, cfg BootConfig) (*Vm, diag.Diag) {
	commands, d := LoadCommandTable(src)
	if d.Code != "" {
		return nil, d
	}
	return BootWithCommandTable(src, cfg, commands)
}

// BootWithCommandTable 复用宿主已读取的命令表；其他表和入口仍正常校验。
func BootWithCommandTable(src vfs.DataSource, cfg BootConfig, commands format.CommandTable) (*Vm, diag.Diag) {
	return BootWithAux(src, nil, cfg, commands)
}

// BootWithAux 是双根启动：编译产物在 `src`，编译器表（`YSCom.ycd`）可回退到
// `aux`（工程根 / SDK 目录）。系统变量表优先取工程 ycd，缺失才按 ysv 指纹
// 选内嵌 ABI 族（与参考 `yu-engine/src/engine.rs:3137/3184` 的 aux 接线一致）。
func BootWithAux(src, aux vfs.DataSource, cfg BootConfig, commands format.CommandTable) (*Vm, diag.Diag) {
	tables, d := loadTablesWithCommands(src, aux, cfg.ScriptKey, commands)
	if d.Code != "" {
		return nil, d
	}
	codecs := format.DefaultCodecConfig().All(cfg.Codec)
	if cfg.Codecs != nil {
		codecs = *cfg.Codecs
	}
	handlerOf := BuildHandlerTable(&tables.Boot.Yscm)
	paramPlans := BuildParamPlans(&tables.Boot.Yscm)
	// 系统变量表已在表装载期定型（ycd 一手 → 内嵌 ABI 族指纹选表），
	// 两条来源都用工程 ysv 逐项校验过（DIV-RT-016）。
	sysvars := tables.Boot.SysVars
	if sysvars.Len() == 0 {
		var sd diag.Diag
		sysvars, sd = LoadSysVarABI(&tables.Boot.Vars)
		if sd.Code != "" {
			return nil, sd
		}
	}

	// 入口标签（引擎按名字查 ysl；字节级 strcmp）。
	entryName, derr := codecs.Script.Encode(cfg.EntryLabel)
	if derr.Code != "" {
		entryName = []byte(cfg.EntryLabel)
	}
	label := tables.Boot.Labels.GetBytes(entryName)
	if label == nil {
		return nil, diag.AtTable(diag.Fatal(diag.CodeLabel, diag.BoundaryScript), "ysl.ybn")
	}
	scriptID := uint32(label.ScriptID)
	pc := label.PC
	if sf := tables.Script(scriptID); sf != nil {
		if int(pc) >= sf.GroupCount() {
			return nil, diag.AtTable(diag.Fatal(diag.CodeLabel, diag.BoundaryScript), "ysl.ybn")
		}
	} else {
		if _, derr := tables.LoadScript(src, scriptID); derr.Code != "" {
			return nil, derr
		}
	}

	var textTotal int64
	for _, e := range tables.Boot.Scripts.Entries {
		if e.TextCount != 0xFFFFFFFF {
			textTotal += int64(e.TextCount)
		}
	}
	if textTotal > 0x7FFFFFFFFFFFFFFF {
		textTotal = 0x7FFFFFFFFFFFFFFF
	}

	vm := &Vm{
		src: src, tables: tables, sched: NewScheduler(), store: NewVariableStore(),
		exec: map[TaskID]*ExecState{}, events: nil, diags: nil, effects: nil,
		nowMS: cfg.StartMS, startMS: cfg.StartMS, frameMS: cfg.FrameMS, fps: cfg.FPS,
		textTotal: textTotal, screen: [2]uint32{cfgCode(&tables), cfgCode2(&tables)},
		debugMode: cfg.DebugMode, screenColor: cfg.ScreenColor, paths: cfg.Paths,
		mediaReadonly: cfg.MediaReadonly, osSound: cfg.OSSound, dxMode: cfg.DXMode,
		windowInitPos: cfg.WindowInitPos, savePathType: cfg.SavePathType,
		diskFreeBytes:  cfg.DiskFreeBytes,
		translation:    cfg.Translation,
		recordEvents:   cfg.RecordEvents,
		eventCapacity:  DefaultEventCapacity,
		assetSizeCache: map[string]*SizeU32{},
		codec:          codecs.Script, handlerOf: handlerOf, paramPlans: paramPlans,
		rng: NewMT19937(cfg.RNGSeed),

		movieVolume: 256,
		text:        NewTextState(codecs.Text),
		input:       NewInputState(),
		sysvars:     sysvars,
		// 输入绑定由系统变量表建一次（参考 vm.rs:828 `InputBinding::from_sysvars`）：
		// 之后 `_KEY_*`/`_MOUSE_*`/`_KEYNUM_*`/`_CODE_*` 的 id→码查询直接命中，
		// 不再每次做名字前缀判断 + ABI 表线性扫描。
		binding: InputBindingFromTable(&sysvars),
		sound:   NewSoundState(),
		// 系统变量区上界 = ABI 表长度（Rust sys_count）；id 判据用它而不是名字匹配。
		sysCount:  uint16(sysvars.Len()),
		argv:      cfg.Argv,
		localTime: cfg.LocalTime,
	}

	vm.store.partialIndex = vm.isCommercial5xx()
	if cfg.Codecs != nil {
		vm.nameCodec = &codecs.Name
	}
	vm.textTunnel = cfg.Tunnel

	// 文本层默认窗口 = 全屏（TEXT[ID] 指定图层时由会话侧按图层尺寸注入）。
	vm.text.SetWindow(int64(vm.screen[0]), int64(vm.screen[1]))
	vm.applyGlobalInitialValues()
	// VARACT[INIT] 需要的全局变量投影在启动期一次建好（ysv 在本进程不变）。
	vm.globalRestore = vm.buildGlobalsRestore()
	vm.lastGlobalRestore = map[int]uint64{}
	if _, d := vm.ensureScript(scriptID); d.Code != "" {
		return nil, d
	}
	vm.exec[MainTaskID] = NewExecState(scriptID, pc)
	vm.sched.Spawn(MainTaskSeed(scriptID, pc))
	vm.emit(&VmEvent{Kind: EventTaskSpawn, Frame: 0, TaskID: string(MainTaskID), ScriptID: scriptID, PC: pc, Enabled: true, Main: true})
	// 运行核语义依赖的命令名必须能在工程表解析（缺任一 ⇒ 拒绝启动）。
	if d := RequiredCommandsOK(&tables.Boot.Yscm); d.Code != "" {
		return nil, d
	}
	// 系统变量表来源留痕（非 Fatal，进诊断汇不进事件流）：商业发行版不带
	// 编译器定义时说明是按 ysv 指纹选的内嵌 ABI 族，且前缀已逐项校验通过
	// （参考 yu-rt/src/vm.rs:971-983）。
	if tables.Boot.Ycd == nil {
		vmdiag := diag.AtTable(diag.Info(diag.CodeTableFallback, diag.BoundaryTable), "YSCom.ycd",
			"工程无 system/YSCom/YSCom.ycd（商业发行版常态）：按工程 ysv.ybn 指纹选择系统变量 ABI 族 %s（前缀已逐项校验通过，DIV-RT-016；表来自 YU-RIS SDK 官方 ycd）。命令表/参数名来自 ysc.ybn，无版本兜底。",
			sysvars.Source.Describe())
		vm.emitDiag(vmdiag)
	}
	return vm, diag.Diag{}
}

func cfgCode(t *TableSet) uint32  { return t.Boot.Config.Width }
func cfgCode2(t *TableSet) uint32 { return t.Boot.Config.Height }

// --- 宿主接口 ---

// Tables 返回表集合。
func (v *Vm) Tables() *TableSet { return &v.tables }

// Store 返回变量域。
func (v *Vm) Store() *VariableStore { return v.store }

// Events 返回事件流。
func (v *Vm) Events() []VmEvent { return v.events }

// TakeEvents 取走事件流。
func (v *Vm) TakeEvents() []VmEvent {
	out := v.events
	v.events = nil
	return out
}

// Diags 返回诊断。
func (v *Vm) Diags() []diag.Diag { return v.diags }

// TakeDiags 取走诊断。
func (v *Vm) TakeDiags() []diag.Diag {
	out := v.diags
	v.diags = nil
	return out
}

// FPS 返回当前帧率。
func (v *Vm) FPS() uint32 { return v.fps }

// Skip 返回跳过状态。
func (v *Vm) Skip() bool { return v.skip }

// NowMS 返回命令执行时刻；确定性调用只看 TickAt 注入的固定时间。
func (v *Vm) NowMS() uint32 {
	if v.liveNow != nil {
		return v.liveNow()
	}
	return v.nowMS
}

// SetRealtimeClock 注入宿主的单调时钟。nil 恢复确定性查询。
func (v *Vm) SetRealtimeClock(now func() uint32) { v.liveNow = now }

// SetLiveClock 设置无实时宿主时使用的逻辑毫秒。
func (v *Vm) SetLiveClock(ms uint32) { v.nowMS = ms }

// TickNowMS 返回当前 tick 的逻辑毫秒。
func (v *Vm) TickNowMS() uint32 { return v.nowMS }

// StartMS 返回启动毫秒。
func (v *Vm) StartMS() uint32 { return v.startMS }

// Screen 返回屏幕尺寸。
func (v *Vm) Screen() (uint32, uint32) { return v.screen[0], v.screen[1] }

// ScreenWidth / ScreenHeight 是屏幕尺寸的便捷读取。
func (v *Vm) ScreenWidth() uint32  { return v.screen[0] }
func (v *Vm) ScreenHeight() uint32 { return v.screen[1] }

// Title 返回工程标题（yscfg 的标题字段，CP932 解码）。
func (v *Vm) Title() string { return format.DecodeText(v.tables.Boot.Config.Title) }

// Version 返回引擎版本（yscfg 版本字段）。
func (v *Vm) Version() string { return itoaU32(v.tables.Boot.Config.Version) }

func itoaU32(v uint32) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// ScreenColor 返回色深。
func (v *Vm) ScreenColor() uint32 { return v.screenColor }

// TextTotal 返回工程文本总数。
func (v *Vm) TextTotal() int64 { return v.textTotal }

// EngineVersion 返回引擎版本（yscfg 版本字段）。
func (v *Vm) EngineVersion() uint32 { return v.tables.Boot.Config.Version }

// MoviePlaying 报告影片是否在播。
func (v *Vm) MoviePlaying() bool { return v.moviePlaying }

// MovieFile 返回已装载的影片路径。
func (v *Vm) MovieFile() []byte { return v.movieFile }

// Restart 报告是否请求重启。
func (v *Vm) Restart() bool { return v.restart }

// ProgramRestart 返回 END 的 restart 位（StepExitProgram 的载荷来源）。
func (v *Vm) ProgramRestart() bool { return v.programRestart }

// SetSkip 设置跳过状态。
func (v *Vm) SetSkip(skip bool) { v.skip = skip }

// TextLine 返回最近一次 RETURNCODE 的文本行信息。
func (v *Vm) TextLine() int64 { return v.textLine }

// NextVoice 返回最近一次 RETURNCODE 的 voice 值。
func (v *Vm) NextVoice() int64 { return v.nextVoice }

// TaskView 返回任务链投影。
func (v *Vm) TaskView() []TaskView { return v.taskView }

// Scheduler 返回调度器（诊断）。
func (v *Vm) Scheduler() *Scheduler { return v.sched }

// --- 执行 ---

// Tick 推进一个逻辑帧链。
//
// 帧时长按 fps 推导（1000/fps；fps=0 退回配置的 frameMS，引擎除零守护）。
// 早期移植固定用 frameMS，`FPS[SET=n]` 改写后逻辑时钟与官方脱节。
//
// **不推进自动文本揭示**：这是确定性/无宿主路径，参考 `Vm::tick` 的
// `tick_frame` 也不做 reveal（只有 `tick_at` 在调度前调 `advance_reveal`）。
// 需要逐字揭示时用 [Vm.TickAt]。
func (v *Vm) Tick() ChainReport {
	report := v.tickCore(v.nowMS, false)
	v.nowMS += v.frameStepMS()
	return report
}

// SetInputTimeline gives replay ownership of input for subsequent host ticks.
// nil selects the normal live input path. Additional TASK frames within one
// host tick must share the first frame's input, including its key edges.
func (v *Vm) SetInputTimeline(timeline *InputTimeline) { v.input.SetTimeline(timeline) }

func (v *Vm) beginInputFrame() {
	v.logicalFrame = v.sched.Frame() + 1
	v.input.AdvanceFrame(v.logicalFrame)
	v.syncPointer()
}

// frameStepMS 是本 vsync 的逻辑步长（毫秒）。
func (v *Vm) frameStepMS() uint32 {
	if v.fps != 0 {
		return 1000 / v.fps
	}
	return v.frameMS
}

// TickAt advances one host frame at a monotonic timestamp. Input and sound
// are updated before revealing text and running tasks, so queries within the
// same frame share the new state.
func (v *Vm) TickAt(nowMS uint32) ChainReport {
	v.nowMS = nowMS
	return v.tickCore(nowMS, true)
}

// tickCore 是 Tick/TickAt 的共享实现。
//
// 顺序与参考 `Vm::tick_at` 逐行一致：输入采样 → 声音推进 → 自动文本揭示
// （仅 reveal=true）→ 逻辑帧泵。`reveal` 是唯一的差异开关，见 [Vm.Tick]。
func (v *Vm) tickCore(nowMS uint32, reveal bool) ChainReport {
	v.textPresentationPending = false
	v.beginInputFrame()
	v.AdvanceSound(nowMS)
	if reveal && v.sched.TextWaiting() {
		click, skip := v.textAdvanceButtons()
		// 宿主逐显示 tick 的播放位只并入引擎自管的自动文本推进，不写输入表：
		// 菜单/按钮脚本看到的仍是真实输入。
		skip = skip || v.playbackSkip
		click = click || v.playbackAdvance
		if bad := v.text.AdvanceReveal(nowMS, click, skip); bad != 0 {
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeTextFlag, diag.BoundaryScript),
				"_TEXT_FLAG 含未知控制字节 0x%02x；官方报错误 0xdbbaa 并停止布局", bad))
		} else if click && !skip && v.text.OutputMode() == 1 && v.text.HasWindow() {
			// A click that released 'C' has already done its job. Only the
			// post-layout click that armed fast reveal needs another frame.
			v.textPresentationPending = v.text.SkipMode()
		}
	}
	report := v.sched.TickFrame(v, nowMS)
	v.logicalFrame = v.sched.Frame()
	v.frame = v.logicalFrame
	return report
}

// textAdvanceButtons 是官方 `FUN_004046fc` 的按钮拆分：pre-layout 只用
// skip，post-layout 用 click|skip（两次检查不能合并）。
func (v *Vm) textAdvanceButtons() (click, skip bool) {
	return v.input.TextClickRequested(v.text.ClickButtons()),
		v.input.TextSkipRequested(v.text.SkipButtons())
}

// syncPointer 把光标位置推给图形宿主（ONMOUSE* 的缺省查询点）。
//
// 图形宿主的指针注入是可选能力（session 未实现时跳过）：gfx 的 SetPointer
// 只在 ONMOUSE* 查询里被读取，没有它只是命中点停留在旧值，不影响其它命令。
func (v *Vm) syncPointer() {
	if v.gfxHost == nil {
		return
	}
	h, ok := v.gfxHost.(interface{ SetPointer(x, y int64) })
	if !ok {
		return
	}
	x, y := v.input.Cursor()
	h.SetPointer(x, y)
}

func (v *Vm) BeginLogicalFrame(frame uint64) {
	v.frame = frame
	v.syncPointer()
	v.emit(&VmEvent{Kind: EventFrameStart, Frame: frame})
}

func (v *Vm) EndLogicalFrame(frame uint64) {
	v.emit(&VmEvent{Kind: EventFrameEnd, Frame: frame})
}

func (v *Vm) SyncTaskView(view []TaskView) { v.taskView = view }

func (v *Vm) DrainEffects() []Effect {
	out := v.effects
	v.effects = nil
	return out
}

func (v *Vm) TaskRemoved(id TaskID) {
	// A new TASK may reuse the same name. It must not inherit the removed
	// task's call stack, reveal wait, or cached execution slot.
	delete(v.exec, id)
	if v.execSlot != nil && v.execSlotID == id {
		v.execSlot = nil
		v.execSlotID = ""
	}
	v.emit(&VmEvent{Kind: EventTaskFinish, Frame: v.frame, TaskID: string(id)})
}

// TextAdvanceRequested 报告本帧是否出现推进输入（点击/跳过按钮）。
func (v *Vm) TextAdvanceRequested() bool {
	click, skip := v.textAdvanceButtons()
	return click || skip
}

// SetPlaybackSkip 打开/关闭宿主逐显示 tick 的“播放跳过”位。
//
// 它只是在 `TickAt` 的自动文本揭示里并入 pre-layout skip（脚本配置的
// SKIPBUTTON 语义不变），**不写任何输入计数器**：`_KEY_*`/`_MOUSE_*`、
// 按钮菜单与其它任务都看不到合成按键。调用方应围绕一个自动播放 tick
// 设置/复位（见 session 的 playback 路径）。
func (v *Vm) SetPlaybackSkip(skip bool) { v.playbackSkip = skip }

// SetPlaybackAdvance 打开/关闭宿主逐显示 tick 的“播放推进”位。
//
// 它并入 post-layout click（等价本帧点击一次），同样不写输入表；用于
// 宿主定时自动推进引擎自管的自动文本行，而不必向背景/按钮脚本注入
// MOUSE_L。真实玩家点击仍走正常输入路径。
func (v *Vm) SetPlaybackAdvance(advance bool) { v.playbackAdvance = advance }

// TextPresentationPending is set only when the most recent tick left an
// ordinary click waiting for the next layout pass. It isn't a VM wait state.
func (v *Vm) TextPresentationPending() bool { return v.textPresentationPending }

// TextAutoMode 报告文本输出模式是否为自动（TEXT[OUTPUTMODE=1]）。
func (v *Vm) TextAutoMode() bool { return v.text.OutputMode() == 1 }

// ConsumeTextClearRequest 在任务从文本等待恢复时消费清缓冲请求。
func (v *Vm) ConsumeTextClearRequest() { v.text.ConsumeClearRequest() }

// TextRevealComplete 是调度器的恢复判据（参考 `Vm::text_reveal_complete`）。
//
// 自动模式下只读标志游标（`0x404818`）；5xx 商业族把“无目标层”视为
// 已完成（官方 `FUN_00404914` 入口直接返回），旧版保持原挂起语义。
func (v *Vm) TextRevealComplete() bool { return v.text.RefRevealComplete(v.isCommercial5xx()) }

// TextRevealPending 报告“参考恢复判据仍未满足”的自动文本等待。
//
// 即：有任务停在 TextRest、文本为自动模式、且 [Vm.TextRevealComplete] 为假。
// 语义严格等于参考 `text_auto_mode() && !text_reveal_complete()`：它**不**
// 额外判断窗口是否可推进。对 5xx，无窗口已被 [Vm.TextRevealComplete] 算作
// 完成，故不会 pending；对旧版，无窗口仍是“未完成”（保持原挂起语义），
// 本谓词如实报告 true —— 是否真的能出字由调用方结合 `Text().HasWindow()`
// 判断（session 已有 `waitingForTextClick`/TEXT 模式门控，不依赖这里）。
func (v *Vm) TextRevealPending() bool {
	return v.sched.TextWaiting() && v.TextAutoMode() && !v.TextRevealComplete()
}

// TextCanAdvance 报告当前自动文本是否“宿主还能推进一帧”。
//
// 在 [Vm.TextRevealPending] 基础上额外要求目标层窗口在位：旧版无窗口时
// `AdvanceReveal` 是 no-op，Auto/Skip/PlaybackAdvance 都不能推进。会话的
// playback 路径用它门控 auto/skip/播放位；两者都不写输入表。
func (v *Vm) TextCanAdvance() bool {
	return v.TextRevealPending() && v.text.HasWindow()
}

// textCheckpoint 是自动文本呈现的紧凑检查点（诊断/测试；非宿主契约）。
type textCheckpoint struct {
	// WaitRest = 有任务停在文本让出（task+9）。
	WaitRest bool
	// AutoMode = TEXT[OUTPUTMODE] == 1。
	AutoMode bool
	// RevealPending = 参考恢复判据未满足（见 [Vm.TextRevealPending]）。
	RevealPending bool
	// ClickWait = 当前停在 'C' 点击等待。
	ClickWait bool
	// LineComplete = 标志游标已到缓冲末尾。
	LineComplete bool
	// RevealFlags / RevealBytes / FlagCount 是双游标与标志总数。
	RevealFlags int
	RevealBytes int
	FlagCount   int
	// StepCount 是当前页已提交字形步骤数（本帧画了几个字）。
	StepCount int
	// PageClearSeq 是换页代数（'P'/'p' 或换层时变化）。
	PageClearSeq uint64
	// ClearPending = 行完成请求的缓冲清理待消费。
	ClearPending bool
	// CursorX / CursorY 是文本光标（TEXTINFO[CX/CY]）。
	CursorX int64
	CursorY int64
}

// textCheckpoint 返回当前自动文本呈现检查点（只读投影）。
func (v *Vm) textCheckpoint() textCheckpoint {
	cx, cy := v.text.Cursor()
	return textCheckpoint{
		WaitRest:      v.sched.TextWaiting(),
		AutoMode:      v.TextAutoMode(),
		RevealPending: v.TextRevealPending(),
		ClickWait:     v.text.ClickWaiting(),
		LineComplete:  v.text.LineComplete(),
		RevealFlags:   v.text.RevealFlags(),
		RevealBytes:   v.text.RevealBytes(),
		FlagCount:     v.text.FlagCount(),
		StepCount:     v.text.StepCount(),
		PageClearSeq:  v.text.PageClearSeqValue(),
		ClearPending:  v.text.ClearPendingFlag(),
		CursorX:       cx,
		CursorY:       cy,
	}
}

// SetTextClick 把宿主渲染层观察到的"玩家点击了正在逐字显示的那句"注入内核。
//
// 这是宿主→内核的单向注入，不是内核自算：内核只在 layout 遇到脚本控制字节
// 'C' 时置位、applyAdvance 在帧推进时消费，无法自行知道玩家的点击手势。
// 没有这个入口时 TEXTINFO[CLICK] 恒 0（消费者 handlers_extra.go 的 opTextinfo
// 读 ClickWaiting()，即 TextState.Click）。
//
// 参考实现：yu-rt 的 Vm::set_text_click（crates/yu-rt/src/vm.rs:1545），
// 语义是**覆盖**而非或运算；与 layout 内部的 'C' 翻转写同一字段，不冲突。
func (v *Vm) SetTextClick(click bool) { v.text.SetClick(click) }

// TextState 返回文本层状态（会话侧只读投影）。
func (v *Vm) Text() *TextState { return v.text }

// InputState 返回输入状态（会话侧注入用）。
func (v *Vm) Input() *InputState { return v.input }

// SysVars 返回系统变量 ABI 表。
func (v *Vm) SysVars() *SysVarTable { return &v.sysvars }

// inputBinding 返回输入绑定（nil 安全）：未接线时返回空绑定，所有查询未命中，
// 行为退化为原来的「名字前缀 + ABI 表线性扫描」。
func (v *Vm) inputBinding() *InputBinding {
	if v.binding == nil {
		return emptyInputBinding
	}
	return v.binding
}

// Codec returns the execution codec for script expressions and writebacks.
func (v *Vm) Codec() format.Codec { return v.codec }

func (v *Vm) NameCodec() format.Codec {
	if v.nameCodec != nil {
		return *v.nameCodec
	}
	return v.codec
}

func (v *Vm) TextCodec() format.Codec {
	if v.text != nil {
		return v.text.Codec
	}
	return v.codec
}

func (v *Vm) DecodeText(raw []byte) string {
	codec := v.TextCodec()
	if v.textTunnel == nil {
		return codec.Decode(raw)
	}
	return format.NewTextCodecWithTunnel(codec, v.textTunnel).DecodeLossyString(raw)
}

// SetTranslation replaces the optional runtime overlay between ticks. The
// command views contain translated literal bytes, so they must be rebuilt.
func (v *Vm) SetTranslation(table *TranslationTable) {
	if v.translation != table {
		v.translation = table
		v.cmdCache = nil
		// 命令视图里的字面量来自译文；脚本本身没变，但缓存槽的代价只有
		// 一次 map 探测，统一失效最省心。
		v.scriptSlot, v.scriptSlotID = nil, 0
	}
}

func (v *Vm) TranslationStats() TranslationStats {
	if v.translation == nil {
		return TranslationStats{}
	}
	return v.translation.Stats()
}

// Source 返回脚本数据源（会话的编码探测需要按脚本 id 主动装载剧本）。
func (v *Vm) Source() vfs.DataSource { return v.src }

// SetCodec 设置显示编码（Boot 后按剧本正文重判汉化补丁时调用）。
// 只影响后续字符串解码，不重建已解析的表结构。
func (v *Vm) SetCodec(c format.Codec) {
	if c != v.codec {
		// Cached string literals used the old lead-byte table. The script's
		// groups and variable IDs are unchanged; only rebuild command views.
		v.cmdCache = nil
		v.scriptSlot, v.scriptSlotID = nil, 0
	}
	v.codec = c
	// 最小 VM（只跑变量域/对话框的测试与壳）没有文本层：此时跳过，
	// 否则一次编码重判会在没有文本层的会话上直接空指针。
	if v.text != nil {
		v.text.Codec = c
	}
	v.fontCatalogLoaded = false
	// 求值器缓存了 codec（字符串字面量按它解码）。换编码必须同步重建，
	// 否则汉化补丁的正文会按 Boot 前的 CP932 解成乱码。
	if v.eval != nil {
		v.eval.codec = c
	}
}

// --- 变量访问（表达式层） ---

// Read 实现 VarAccess：变量域 + 系统变量。
func (v *Vm) Read(varr VarRef, indices []int64) (Value, diag.Diag) {
	// 系统变量：id 在系统变量区内且空间为数值域时按 @_ 语义处理。
	if val, handled, d := v.readSysVar(varr, indices); handled {
		return val, d
	}
	return v.store.Read(varr, indices)
}

// ReadScalarInt 实现 VarAccess 的快速路径。
func (v *Vm) ReadScalarInt(varr VarRef) (*int64, diag.Diag) {
	if val, handled, _ := v.readSysVarScalar(varr); handled {
		return val, diag.Diag{}
	}
	return v.store.ScalarInt(varr), diag.Diag{}
}

// --- 事件 ---

// CommandCounts 返回本次运行的命令名计数（诊断/性能分析用）。
//
// 为什么常驻一个计数器而不是靠 recordEvents：录制路径要给每条命令求值全部
// 参数窗口（那是 183ms/帧的元凶），拿来统计命令分布反而失真。这里只加一个
// map 自增——代价约 3ns/命令，默认关闭时零开销（见 countCommands）。
func (v *Vm) CommandCounts() map[string]uint64 {
	out := make(map[string]uint64, len(v.cmdCounts))
	for k, n := range v.cmdCounts {
		out[k] = n
	}
	return out
}

// SetCountCommands 打开/关闭命令计数（只在性能诊断时开）。
func (v *Vm) SetCountCommands(on bool) {
	v.countCommands = on
	if on && v.cmdCounts == nil {
		v.cmdCounts = make(map[string]uint64, 256)
	}
}

// emitJump 是 Jump 事件的**免分配**入口。
//
// 为什么需要单独一条：`v.emit(&VmEvent{...})` 会让整个 VmEvent（约 200 字节，
// 含 Args/Diag 等切片与字符串头）逃逸到堆。ERIS 的按钮轮询循环每帧执行
// 1.8 万条命令，其中 IF/ELSE/LOOPEND 的跳转占大头——堆 profile 里
// `opIf` 30.7% + `opLoopend` 21.9% + `jumpTo` 4.9% 全是这一处构造引起的
// 分配，每帧 ~3MB 垃圾，GC 直接把 15ms 的逻辑帧烧掉。
//
// 生产路径（recordEvents=false）根本没有人读 Jump 事件（图形宿主只消费
// FrameStart/FrameEnd/Text/DomainCall），所以这里直接返回、完全不构造结构体。
// recordEvents=true（录制/对拍）时才走原来那条完整路径，语义不变。
func (v *Vm) emitJump(fromScript, fromPC, toScript, toPC uint32, kind JumpKind) {
	if !v.recordEvents {
		return
	}
	v.emit(&VmEvent{Kind: EventJump, Frame: v.frame, ScriptID: fromScript, PC: fromPC,
		ToPC: toPC, ToScript: toScript, Jump: kind})
}

func (v *Vm) emit(ev *VmEvent) {
	// 图形/窗口/影片域事件**在命令时刻**同步喂给图形宿主。
	//
	// 这不是性能优化而是语义要求：同一 tick 里 `CG[...]` 之后的 `CGINFO`
	// 必须读到刚写的图层（官方 REA 0x45934c 就是命令内即写层表面）。
	// 旧实现把事件攒到帧末再回放，CGINFO 读到的是上一帧状态，脚本随后按
	// 错误尺寸/存在性分支走飞（按钮热区、文本窗口尺寸全错）。
	consumedByHost := false
	if v.gfxHost != nil {
		switch ev.Kind {
		case EventFrameStart, EventFrameEnd, EventText:
			if applier, ok := v.gfxHost.(eventApplier); ok {
				applier.ApplyHostEvent(ev)
				consumedByHost = true
			}
		case EventDomainCall:
			// 这里原先用立即执行的闭包做类型断言。闭包捕获 ev 会逃逸到堆，
			// 而 ERIS 每帧上万条域命令 ⇒ 每帧上万次小分配（profile 里
			// emit 占分配 18%）。直接断言语义相同、零分配。
			if graphicsLikeDomain(ev.Domain) {
				if applier, ok := v.gfxHost.(eventApplier); ok {
					applier.ApplyHostEvent(ev)
					consumedByHost = true
				}
			}
		}
	}
	// 生产路径（recordEvents=false）：宿主已消费的图形事件不再入队；
	// Command 事件不产生（见 recordCommand），Jump/Wait 等归零成本丢弃。
	if !v.recordEvents {
		if consumedByHost {
			return
		}
		// 事件流消费者（录制/对拍）不存在时，剩下的类别没人读：
		// FrameStart/FrameEnd/Text/Wait/Fps/ReturnCode/TaskSpawn/TaskFinish
		// 都只在事件流里可见。保留 Command 之外的少数组以免破坏
		// recorder 语义（recorder 只在 recordEvents=true 时注入）。
		return
	}
	if v.events == nil {
		v.events = make([]VmEvent, 0, 64)
	}
	// 事件流必须有界（任务书 E R10）：recordEvents=true 时无人 drain 的极端
	// 长跑会无界增长直到 OOM。参考 yu-rt 的 emit（crates/yu-rt/src/vm.rs:2150）
	// 在队满时**丢最旧的四分之一**并记账；这里按更小的默认容量同策略处理：
	//   - 丢最旧而不是最新：对拍/取证需要的是"从头开始的连续前缀"，最新事件若
	//     先丢会破坏 golden 逐条比对的起点语义；
	//   - 批量 drain 而非逐条 remove(0)：后者是 O(len)，队满后每条都搬移会退化成
	//     O(n²)（参考实测首帧百万级事件卡死），批量 drain 把成本摊还到每次推入。
	if len(v.events) >= v.eventCapacity {
		batch := (v.eventCapacity / 4)
		if batch < 1 {
			batch = 1
		}
		n := batch
		if n > len(v.events) {
			n = len(v.events)
		}
		v.events = v.events[n:]
		v.eventsDropped += uint64(n)
	}
	v.events = append(v.events, *ev)
}

// EventsDropped 返回因容量上限被丢弃的最旧事件数（诊断/对拍完整性用）。
func (v *Vm) EventsDropped() uint64 { return v.eventsDropped }

// SetEventCapacity 调整事件流容量上限（0 = 按 1 处理，即几乎每条都丢）。
// 与参考 Vm::with_event_capacity（crates/yu-rt/src/vm.rs:1150）同口径。
func (v *Vm) SetEventCapacity(cap int) {
	if cap < 1 {
		cap = 1
	}
	v.eventCapacity = cap
	if len(v.events) > cap {
		drop := len(v.events) - cap
		v.events = v.events[drop:]
		v.eventsDropped += uint64(drop)
	}
}

// eventApplier 是图形宿主的同步事件入口（GfxState / session 实现）。
//
// 为什么用接口而不是直接调 gfx.ApplyEvent：rt 不允许反向依赖 session，
// 而 gfxHost 既可能是裸 GfxState（测试/headless），也可能是会话包装。
type eventApplier interface {
	ApplyHostEvent(ev *VmEvent)
}

// graphicsLikeDomain 报告该域改的是**图层画面**，必须同步落图。
// graphicsLikeDomain 报告某事件域是否由图形状态机消费（emit 的同步直通门）。
//
// MENU 必须在这里：`MENU`/`MENUEND` 是**菜单状态机**，与 BUTTON 一样由 gfx 维护
// 选中项/光标，`MENUINFO` 再从 gfx 读回。旧实现只列了 Graphics/Window/Movie，
// DomainMenu 事件因此永远到不了 GfxState.applyDomain —— 引擎自绘菜单的
// 选中态/移动光标全部失效（参考实现经 yu-gfx/host.rs 的 apply_domain 分派到
// state.rs 的 dispatch_menu）。
func graphicsLikeDomain(d Domain) bool {
	switch d {
	case DomainGraphics, DomainWindow, DomainMovie, DomainMenu:
		return true
	}
	return false
}

// SetFontSelectionMeta 注入字体选择元数据（宿主在 Boot 后调用）。
//
// engineFamilies = 引擎内置默认 family 名（这些名字代表"没换字体"），
// defaultName = 宿主实际默认字体名。FONTINFO[NAME] 据此回答"当前显示字体"。
func (v *Vm) SetFontSelectionMeta(engineFamilies [][]byte, defaultName []byte) {
	v.fontEngineFamilies = engineFamilies
	v.fontDefaultName = append([]byte(nil), defaultName...)
}

func (v *Vm) emitDiag(d diag.Diag) { v.diags = append(v.diags, d) }

// --- 初值 ---

func (v *Vm) applyGlobalInitialValues() {
	for _, r := range v.tables.Boot.Vars.Records {
		if r.Kind != 1 && r.Kind != 3 {
			continue
		}
		// 前 sysCount 条 kind=1 是系统变量的镜像声明（0.495 实测 548/548）；
		// 系统变量由运行核按语义计算，不能进变量域（否则读路径会被域槽挡在
		// 系统变量分支之前，或反之把系统变量当普通变量写坏）。
		if v.isSysVarID(r.VarID) {
			continue
		}
		v.applyRecordInitial(r, 0)
	}
	v.globalsApplied = true
}

// applyScriptLocalsIfAbsent brings YSVR's declarations into scope before
// execution. A DECLARE command or a restored save can already own a slot;
// entering a different script must not reset it to the compiled default.
func (v *Vm) applyScriptLocalsIfAbsent(scriptID uint32) {
	for _, r := range v.tables.Boot.Vars.Records {
		if r.Kind != 2 || uint32(r.ScriptID) != scriptID {
			continue
		}
		ty, ok := r.ElemType()
		if !ok {
			continue
		}
		varr := VarRef{Space: elemSpaceFor(ty, r), ID: r.VarID}
		if v.store.IsDeclared(varr) {
			continue
		}
		dims := make([]int, len(r.Dims))
		for i, d := range r.Dims {
			dims[i] = int(d)
		}
		v.store.Declare(varr, ty, dims, v.recordInitialValue(r, ty, scriptID))
	}
}

// buildGlobalsRestore 启动期投影 VARACT[INIT] 需要的全局记录。
//
// 过滤条件与 restoreGlobals 的可观察条件一致：kind == 1、非系统变量镜像、
// 类型可解析。初值在这里解码一次，之后每次恢复只按 ty/dims/init 重置槽位。
func (v *Vm) buildGlobalsRestore() []GlobalRestore {
	out := make([]GlobalRestore, 0)
	for i := range v.tables.Boot.Vars.Records {
		r := &v.tables.Boot.Vars.Records[i]
		if r.Kind != 1 || v.isSysVarID(r.VarID) {
			continue
		}
		ty, ok := r.ElemType()
		if !ok {
			continue
		}
		init := v.recordInitialValue(*r, ty, 0)
		family := 0
		switch r.ValueType {
		case 2:
			family = 1
		case 3:
			family = 2
		}
		dims := make([]int, len(r.Dims))
		for j, d := range r.Dims {
			dims[j] = int(d)
		}
		out = append(out, GlobalRestore{
			Var: VarRef{Space: elemSpaceFor(ty, *r), ID: r.VarID},
			Ty:  ty, Dims: dims, Init: init, Group: r.Group, Family: family,
		})
	}
	return out
}

// recordInitialValue 求一条 ysv 记录的初值（不求值域写入）。
func (v *Vm) recordInitialValue(r VarRecord, ty ElemType, scriptID uint32) Value {
	if r.Init.Kind == 3 && r.StrInitNeedsEval() {
		// 串初值是 YSTB 参数数据，必须求值（官方 FUN_00456e50 的调用点）。
		if evaluated, d := v.evalInitExpr(r.Init.Str, scriptID); d.Code == "" {
			return StrValue(evaluated.CastToStr().Str)
		} else {
			v.emitDiag(d)
			return StrValue(nil)
		}
	}
	if initial, ok := r.InitValue(); ok {
		return initial
	}
	return ty.DefaultValue()
}

// applyRecordInitial 应用一条 ysv 记录的初值。
//
// 串初值是 YSTB 参数数据，要在装载时求值（官方 FUN_00456e50 的调用点）。
func (v *Vm) applyRecordInitial(r VarRecord, scriptID uint32) {
	ty, ok := r.ElemType()
	if !ok {
		// value_type == 0：仅声明，无初值（官方对无类型记录直接跳过）。
		return
	}
	init := v.recordInitialValue(r, ty, scriptID)
	dims := make([]int, len(r.Dims))
	for i, d := range r.Dims {
		dims[i] = int(d)
	}
	varr := VarRef{Space: elemSpaceFor(ty, r), ID: r.VarID}
	if v.store.IsDeclared(varr) {
		v.store.ResetDeclared(varr, ty, dims, init)
	} else {
		v.store.Declare(varr, ty, dims, init)
	}
}

func elemSpaceFor(ty ElemType, r VarRecord) VarSpace {
	if ty == ElemStr {
		return SpaceDollar
	}
	return SpaceAt
}

// evalInitExpr 求值 ysv 串初值（表达式形态）。
func (v *Vm) evalInitExpr(raw []byte, scriptID uint32) (Value, diag.Diag) {
	eval := &Evaluator{access: v, codec: v.codec, tunnel: v.textTunnel}
	return eval.EvalValue(raw)
}

// --- 命令视图 ---

// fillCmd 取一条命令的视图（含窗口载荷与预解码）。
func (v *Vm) fillCmd(scriptID, pc uint32) (*Cmd, diag.Diag) {
	sf := v.tables.Script(scriptID)
	return v.fillCmdIn(sf, scriptID, pc)
}

// fillCmdIn 是 fillCmd 的已持有脚本视图版本：调用方（StepCommand）刚经
// ensureScript 拿到同一份 *ScriptFile，再查一次 map 纯属重复。sf == nil
// 保留旧行为（返回空视图、零诊断，由调用方决定如何报）。
func (v *Vm) fillCmdIn(sf *ScriptFile, scriptID, pc uint32) (*Cmd, diag.Diag) {
	// Cap the dense pointer cache, not the number of valid script commands.
	// A sparse, very high PC should not reserve a giant row on Android.
	const maxCachedScripts, maxCachedPC = 1 << 16, 1 << 20
	cacheable := scriptID < maxCachedScripts && pc < maxCachedPC
	if cacheable && int(scriptID) < len(v.cmdCache) {
		if row := v.cmdCache[scriptID]; int(pc) < len(row) && row[pc] != nil {
			return row[pc], diag.Diag{}
		}
	}
	if sf == nil {
		return nil, diag.Diag{}
	}
	g := sf.Group(int(pc))
	if g == nil {
		return nil, diag.Diag{}
	}
	cmd := &Cmd{Opcode: g.Opcode, PC: pc}
	if decl := v.tables.Boot.Yscm.Command(int(g.Opcode)); decl != nil {
		cmd.Name = decl.Name
		cmd.ParamNames = decl.paramNames
		if cmd.ParamNames == nil && len(decl.Params) != 0 {
			// 手工构造的表（例如测试夹具）未经过 FromCommandTable。
			decl.paramNames = make([]string, len(decl.Params))
			for i, p := range decl.Params {
				decl.paramNames[i] = p.Name
			}
			cmd.ParamNames = decl.paramNames
		}
	} else {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCmdUnknown, diag.BoundaryScript),
			"opcode %d 不在工程 ysc.ybn（共 %d 条命令）", g.Opcode, len(v.tables.Boot.Yscm.Commands))
	}
	windows := sf.GroupWindows(int(pc))
	if len(windows) > 0 {
		cmd.Windows = make([]CmdWindow, 0, len(windows))
	}
	for windowIndex, w := range windows {
		payload := sf.WindowPayload(&w)
		if payload == nil && w.Length != 0 && w.Slot != 0 {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeYbnArgs, diag.BoundaryFormat),
				"参数 %d 的窗口载荷 %d+%d 超出共享池", w.Kind, w.Offset, w.Length)
		}
		// These views borrow the immutable script pool for the life of the
		// command cache; only translated windows own replacement bytecode.
		cw := CmdWindow{Rec: w}
		if payload != nil {
			cw.Payload = payload
			instrs, decErr := decodeWindow(payload, false)
			if v.isCommercial5xx() && len(payload) != 0 && payload[0] == 0x4d &&
				(decErr.Code != "" || windowLiteralUnclosed(payload, v.codec, v.textTunnel)) {
				full := sf.windowWithTail(w, payload)
				if records, consumed, ok := decodeRecordDelimitedWindow(full, len(payload), v.codec, v.textTunnel); ok {
					cw.Payload = full[:consumed:consumed]
					instrs = records
					decErr = diag.Diag{}
				}
			}
			if segments := v.translation.LookupLiterals(scriptID, pc, uint16(windowIndex)); len(segments) > 0 {
				// The record view can include bytes beyond a stale length field.
				// Rebuild that header only for translated windows, never in the
				// shared script pool or on the normal command-cache path.
				toRewrite := cw.Payload
				if decErr.Code == "" {
					toRewrite = literalRewriteInput(toRewrite, instrs)
				}
				result, err := format.RewriteLiteralPayloadWithTunnel(v.codec, toRewrite, v.textTunnel, segments)
				if err != nil {
					v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryScript),
						"s%d pc%d window %d: 译文字面量未应用: %v", scriptID, pc, windowIndex, err))
				} else {
					v.translation.NoteLiteralRewrite(result.Applied, result.Missing)
					if result.Payload != nil {
						cw.Payload = result.Payload
						instrs, decErr = decodeWindow(cw.Payload, false)
					}
				}
			}
			if decErr.Code == "" {
				cw.Instrs = instrs
				cw.HasInstrs = true
				if len(instrs) == 1 {
					if c := constValueOf(instrs[0], v.codec, v.textTunnel); c != nil {
						cw.Const = c
					} else if instrs[0].Op == 0x48 {
						if r, ok := varOf(instrs[0]); ok {
							cw.SingleVar = &r
						}
					}
				}
				// 站点级预编译（每个 (script,pc,window) 只算一次）：
				// 简单值表达式与左值计划都只依赖字节码形状，与运行状态无关。
				if cw.Const == nil {
					cw.Simple = simpleExprOf(instrs)
				}
				cw.lvaluePlan, cw.lvaluePlanOK = lvaluePlanOf(instrs)
				if cw.Const == nil && cw.SingleVar == nil {
					for _, ins := range instrs {
						if !instrCanEvaluate(ins, v.codec, v.textTunnel) {
							cw.EvalFails = true
							break
						}
					}
				}
			} else {
				cw.EvalFails = true
			}
		}
		cmd.Windows = append(cmd.Windows, cw)
	}
	if cacheable {
		if missing := int(scriptID) + 1 - len(v.cmdCache); missing > 0 {
			v.cmdCache = append(v.cmdCache, make([][]*Cmd, missing)...)
		}
		row := v.cmdCache[scriptID]
		if missing := int(pc) + 1 - len(row); missing > 0 {
			row = append(row, make([]*Cmd, missing)...)
		}
		row[pc] = cmd
		v.cmdCache[scriptID] = row
	}
	return cmd, diag.Diag{}
}

func constValueOf(ins RawInstr, codec format.Codec, tunnel *format.TunnelTable) *Value {
	var out Value
	switch ins.Op {
	case 0x42:
		if len(ins.Payload) != 1 {
			return nil
		}
		out = IntValue(int64(int8(ins.Payload[0])))
	case 0x57:
		if len(ins.Payload) != 2 {
			return nil
		}
		out = IntValue(int64(int16(format.U16At(ins.Payload, 0))))
	case 0x49:
		if len(ins.Payload) != 4 {
			return nil
		}
		out = IntValue(int64(int32(format.U32At(ins.Payload, 0))))
	case 0x4c:
		if len(ins.Payload) != 8 {
			return nil
		}
		out = IntValue(int64(format.U32At(ins.Payload, 0)) | int64(format.U32At(ins.Payload, 4))<<32)
	case 0x4d:
		decoded, d := decodeStringLiteral(ins.Payload, codec, tunnel)
		if d.Code != "" {
			return nil
		}
		out = StrValue(decoded)
	default:
		return nil
	}
	return &out
}

var _ = fmt.Sprintf
