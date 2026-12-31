// World 是 FVP 引擎的世界状态：对应 Rust world.rs 的 GameData 子集，
// 只保留 Go 侧 syscall/session 需要的字段；manager 全部由 resource 包提供。
//
// 关键约定：syscall handler 只向 Runner 入队线程状态变更请求（ThreadStart/
// Wait/Sleep/TextWait/DissolveWait 等），不直接改 ThreadManager——因为 syscall 在
// RunSlice 执行一条指令时被调用，此刻直接增删 context 会破坏 VM 的遍历；
// 原版 ThreadWrapper 同样是"syscall 记意图、每指令后 drain 请求"（见 thread_wrapper.rs）。
// 同理落盘类操作（存/读档、删槽、拷槽）只记请求，由 session 在帧边界执行。
package syscall

import (
	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
	"kizuna/enginego/core"
)

// AudioCmd 是 syscall 层排队的音频指令（session 转成 core.AudioEvent 后 drain）。
// Kind 取值："play"/"stop"/"pause"/"resume"/"volume"/"pan"/"state_query"。
type AudioCmd struct {
	Kind    string
	Path    string
	Channel int32
	Type    int32
	Volume  float64
	Loop    bool
	Serial  uint32
	// BGM 标记该命令属于 Audio*（BGM 通道）而非 Sound*（SE 通道），session 据此选 core 音频 Kind。
	BGM bool
	// FadeMS 淡入/淡出/交叉淡化毫秒（SoundPlay 第3参、Stop 第2参、Vol 第3参）。
	FadeMS uint32
	// Pan 用游戏的 0..1 范围，HasPan 区分播放命令的缺省值和最左端。
	Pan    float64
	HasPan bool
}

// AudioTrackState 是单个音频通道的逻辑状态（对应 Rust BgmPlayer/SePlayer 的通道表项）。
type AudioTrackState struct {
	Path     string
	Playing  bool
	PausedAt uint64
	Volume   float64
	Type     int32
	Serial   uint32
	Finished bool
	IsBGM    bool
	Pan      float64
	HasPan   bool
	Loop     bool
	Muted    bool
}

// saveRequest 是 SaveWrite/SaveQuick 在帧边界要落盘的请求（slot 已校验 0..999）。
type saveRequest struct {
	Slot       uint32
	Title      string
	SceneTitle string
	Content    string
}

// SlotMeta 是单个存档槽的头信息镜像，供 SaveData(fnid) 查询与 session Slots() 列表。
// 由 session 从 KZFV 私有文件头刷新；原版 rfvp_s*.bin 只读兼容见 session/save.go。
type SlotMeta struct {
	Exists     bool
	Title      string
	SceneTitle string
	Content    string
	Year       int32
	Month      int32
	Day        int32
	Weekday    int32
	Hour       int32
	Minute     int32
}

// lipRec LipAnim 配置（other_anm.rs lip_anim）：四帧 prim 与各自时长，bgmSlot 选 BGM 通道。
type lipRec struct {
	BgmSlot          int32
	FramePrims       [3]int32 // id2 / id3 / id4（id4 可为 0=无）
	FrameDurationsMS [3]int32
}

// （计时器状态归 resource.SlotTimerManager，见 timer.go——数值槽语义与 Rust timer_manager 一致。）

// chrEntry legacy.rs 的 LegacyChrEntry（ChrAdd 表项，上限 32）。
type chrEntry struct {
	Name        string
	ColorSlot   uint8
	RGBA        [4]uint8
	Volume      int32
	VoicePrefix string
}

// legacyTextEntry/State 对应 legacy.rs 的 LegacyTextState（TextHistory/TextData* 用）。
type legacyTextEntry struct {
	Slot0 script.Value
	Slot1 script.Value
}

type legacyTextState struct {
	Enabled  bool
	PrimA    int32
	PrimB    int32
	HasPrimA bool
	HasPrimB bool
	Pending0 script.Value
	Pending1 script.Value
	History  []legacyTextEntry
}

type inputEvent struct {
	Code int32
	X    int32
	Y    int32
}

// World 见文件头注释。
type World struct {
	Parser  *script.Parser
	Globals *script.GlobalStore
	// Threads 是 Runner（TM + 请求队列）；syscall 只 Enqueue，不直接改 TM（理由见文件头）。
	Threads *script.Runner
	VFS     *resource.VFS
	Prims   *resource.PrimManager
	Graphs  *resource.GraphSlots
	Parts   *resource.PartsManager
	Motion  *resource.MotionManager
	Text    *resource.TextManager
	Flags   *resource.FlagManager
	Colors  *resource.ColorManager
	History *resource.HistoryManager
	Gaiji   *resource.GaijiManager
	Timers  *resource.TimerManager
	Input   *resource.InputState
	Window  *resource.WindowState

	ScreenW int
	ScreenH int

	// 音频状态：通道键——Sound* 用通道号本身（0..255），Audio* 用 10000+通道号（0..3），避免 BGM/SE 撞键。
	Audio       []AudioCmd
	AudioState  map[int32]*AudioTrackState
	AudioSerial uint32
	// MasterVolume 由 SoundMasterVol 写（0..1），session drain 播放事件时乘入。
	MasterVolume float64
	// TypeVolumes 由 SoundTypeVol 写（type→0..100 原值），session 转发给宿主。
	TypeVolumes map[int32]int32

	// 影片状态（movie.rs）。
	CurrentMoviePath string
	MovieSerial      uint32
	MoviePlaying     bool
	MovieLoaded      bool
	MovieWithAudio   bool

	// 生命周期（world.rs GameData 的 window/lifecycle 字段子集）。
	Halt           bool
	ShouldExit     bool
	LockScripter   bool
	MainExited     bool
	LastThread     uint32
	CurrentThread  uint32
	CloseImmediate bool
	ClosePending   bool
	RenderFlag     int32
	CanFullscreen  bool
	IsFirstFrame   bool

	// PrimExitGroup 的自定义渲染根（world.rs root_prim / prim_manager custom root）。
	CustomRootID  int32
	HasCustomRoot bool
	CursorIndex   int32
	FontCurrentID int32
	FontNames     []string

	Config   map[string]int32
	SaveData map[uint32]script.Value

	// 存档请求通道（session 帧边界执行，syscall 不直接落盘）。
	LoadRequest         *uint32
	SaveRequest         *saveRequest
	SlotMeta            map[uint32]SlotMeta
	LoadSlotThumb func(slot uint32) *resource.Image
	SlotsDirty          bool
	PendingDelete       []uint32
	PendingCopy         [][2]uint32
	ThumbW              int32
	ThumbH              int32
	SaveTitle           string
	SaveSceneTitle      string
	SaveContent         string
	SavePrepared        bool
	SaveSlotPending     uint32
	SavePendingSet      bool
	SaveLoadMenuVisible bool

	// 宿主动作（TitleMenu/ExitDialog/LoadFile 等）：session.State().HostRequest 直接转发。
	HostAction       string
	HostActionSerial uint32

	NowMS     uint64
	RandState uint32

	// 输入镜像：边沿/状态由 session 的 Pointer/PressKey/Wheel 通过 Note* 写入，
	// InputGet* 从这里读（resource.InputState 只做宿主输入的原始持有）。
	MouseX        int32
	MouseY        int32
	CursorIn      bool
	DownKey       int32
	UpKey         int32
	RepeatKey     int32
	StateMask     int32
	WheelAccum    int32
	ClickSim      bool
	ControlMasked bool
	ControlPulse  bool
	pressedCodes  map[int32]bool
	eventQueue    []inputEvent

	// 文本只读位图（TextTest/TextPrint 首读判定）：ConstString 地址 → 已读。
	ReadedText      map[uint32]bool
	TextSuspended   map[int32]bool
	TextFormats     map[int32][6]int32
	TextFunctions   map[int32][3]int32
	TextOutSizes    map[int32][2]int32
	TextSuspendChrs map[int32]string
	TextBuffs       map[int32][2]int32

	// Lip/Snow/V3D/Parts 的本地镜像（resource MotionManager 无对应细粒度接口时在此持有，
	// Tick 仍由 MotionManager 驱动 prim 动画；这里只存配置与开关）。
	Lips        map[int32]lipRec
	LipSyncOn   map[int32]bool
	SnowActive  map[int32]bool
	SnowParams  map[int32][]int32
	V3DX        int32
	V3DY        int32
	V3DZ        int32
	V3DActive   bool
	V3DPaused   bool
	V3DDestX    int32
	V3DDestY    int32
	V3DDestZ    int32
	PartsPaused map[uint8]bool
	PartsLast   map[uint8][2]uint32 // id → {entry, duration}

	// legacy 子系统状态（legacy.rs 的模块级静态表本地化到 World）。
	ChrTable            []chrEntry
	ConfigDisplayVals   [9]int32
	ConfigEtcVals       [3]int32
	ConfigSoundVals     [5]int32
	ConfigApplied       bool
	LegacyText          map[int32]*legacyTextState
	LegacySaveNameLeft  string
	LegacySaveNameRight string

	// 文本槽：Rust 32 槽由 [32]*TextManager 承载（resource 设计口径）；Text 别名指向 0 号槽，
	// CurrentTextSlot 指向最近 TextPrint 的槽（session 的 Text()/版式取此槽）。
	Texts           [32]*resource.TextManager
	TextWaitThreads [32]uint32 // Thread ID plus one, zero means no waiter.
	CurrentTextSlot int32

	// 数值计时器槽组（TimerSet/Get 的状态源，session 每帧 TickTimers 推进）。
	slotTimers *resource.SlotTimerManager

	stubLogged map[string]bool
}

// handler 是单个 syscall 的实现签名。
type handler func(w *World, args []script.Value) script.Value

// NewWorld 组装全部 manager。GraphSlots 数量照 Rust 原值 4096（graph_buff.rs）。
func NewWorld(parser *script.Parser, vfs *resource.VFS, screenW, screenH int) *World {
	var nv, vol uint16
	if parser != nil {
		nv = parser.NonVolatileCount
		vol = parser.VolatileCount
	}
	globals := script.NewGlobalStore(nv, vol)
	prims := resource.NewPrimManager()
	graphs := resource.NewGraphSlots(4096)
	// MotionManager 内部持有 Parts/Text/Colors/Gaiji 实例（Rust 单实例架构）；
	// World 与之共享同一批指针，syscall 写入口与 Tick 推进口才落在同一份状态上。
	motion := resource.NewMotionManager(prims, graphs)
	motion.ScreenWidth = int32(screenW)
	motion.ScreenHeight = int32(screenH)
	var texts [32]*resource.TextManager
	for i := range texts {
		texts[i] = resource.NewTextManager()
		// 0 号槽与 Motion.Text 同实例（Text 别名口径），其余槽为 TextPrint 的逐槽承载。
		if i == 0 {
			texts[i] = motion.Text
		}
		// 文本里的 <...> 特殊单位要查同一份外字表（Rust 单实例架构），
		// 不接进来的话外字会退化成逐字测量、位置与宽度都对不上。
		texts[i].SetGaijiManager(motion.Gaiji)
	}
	w := &World{
		Parser:          parser,
		Globals:         globals,
		Threads:         &script.Runner{TM: script.NewThreadManager(globals)},
		VFS:             vfs,
		Prims:           prims,
		Graphs:          graphs,
		Parts:           motion.Parts,
		Motion:          motion,
		Text:            texts[0],
		Texts:           texts,
		Flags:           resource.NewFlagManager(),
		Colors:          motion.Colors,
		History:         resource.NewHistoryManager(),
		Gaiji:           motion.Gaiji,
		Timers:          resource.NewTimerManager(),
		Input:           resource.NewInputState(),
		Window:          resource.NewWindowState(screenW, screenH),
		ScreenW:         screenW,
		ScreenH:         screenH,
		MasterVolume:    1.0,
		TypeVolumes:     make(map[int32]int32),
		AudioState:      make(map[int32]*AudioTrackState),
		CloseImmediate:  true,
		IsFirstFrame:    true,
		FontCurrentID:   -2,
		FontNames:       []string{"MS Gothic", "MS Mincho", "MS PGothic", "MS PMincho"},
		Config:          make(map[string]int32),
		SaveData:        make(map[uint32]script.Value),
		SlotMeta:        make(map[uint32]SlotMeta),
		ThumbW:          96,
		ThumbH:          72,
		RandState:       0x9E3779B9,
		pressedCodes:    make(map[int32]bool),
		ReadedText:      make(map[uint32]bool),
		TextSuspended:   make(map[int32]bool),
		TextFormats:     make(map[int32][6]int32),
		TextFunctions:   make(map[int32][3]int32),
		TextOutSizes:    make(map[int32][2]int32),
		TextSuspendChrs: make(map[int32]string),
		TextBuffs:       make(map[int32][2]int32),
		Lips:            make(map[int32]lipRec),
		LipSyncOn:       make(map[int32]bool),
		SnowActive:      make(map[int32]bool),
		SnowParams:      make(map[int32][]int32),
		PartsPaused:     make(map[uint8]bool),
		PartsLast:       make(map[uint8][2]uint32),
		LegacyText:      make(map[int32]*legacyTextState),
		slotTimers:      resource.NewSlotTimerManager(),
		stubLogged:      make(map[string]bool),
	}
	w.Colors.Var = func(index int32) int32 {
		return w.Globals.GetInt(uint16(index))
	}
	return w
}

// DoSyscall 满足 script.Syscaller。未知名单外名字返回 Nil 并仅首次记日志（对齐 Rust 非
// host-session 的软失败：不中断脚本）。命中 StubNames 但无 handler 同样走桩。
func (w *World) DoSyscall(name string, args []script.Value) script.Value {
	if h, ok := handlers[name]; ok {
		return h(w, args)
	}
	if !w.stubLogged[name] {
		w.stubLogged[name] = true
		if stubSet[name] {
			core.Logf("fvp: unimplemented syscall %s (stub)", name)
		} else {
			core.Logf("fvp: unknown syscall %s", name)
		}
	}
	return script.NilValue()
}

// logOnce 供 handler 内部对单次异常计数记日志时复用（key 自取）。
func (w *World) logOnce(key, format string, args ...any) {
	if w.stubLogged == nil {
		w.stubLogged = make(map[string]bool)
	}
	if w.stubLogged[key] {
		return
	}
	w.stubLogged[key] = true
	core.Logf(format, args...)
}

// SetHostAction 设定宿主动作并递增序号（session.State().HostRequest 转发）。
func (w *World) SetHostAction(action string) {
	w.HostAction = action
	w.HostActionSerial++
}

// enqueue 把线程请求入队（Runner 每指令后 drain）。Threads 为 nil 时静默忽略。
func (w *World) enqueue(req script.ThreadRequest) {
	if w.Threads != nil {
		w.Threads.Enqueue(req)
	}
}

// CurrentThreadID 当前执行线程：优先 Runner 的 TM.CurrentID，其次 World 镜像。
func (w *World) CurrentThreadID() uint32 {
	if w.Threads != nil && w.Threads.TM != nil {
		return w.Threads.TM.CurrentID
	}
	return w.CurrentThread
}

// breakAll 触发 Runner 的 should_break 语义（ExitMode(3)/SaveCreate(3)/ExitDialog 等）。
func (w *World) breakAll() {
	if w.Threads != nil && w.Threads.TM != nil {
		w.Threads.TM.BreakAll = true
	}
}

// markReadedText 首读标记：地址首次出现返回 true（TextTest/TextPrint 共用位图语义）。
func (w *World) markReadedText(addr uint32) bool {
	if w.ReadedText == nil {
		w.ReadedText = make(map[uint32]bool)
	}
	if w.ReadedText[addr] {
		return false
	}
	w.ReadedText[addr] = true
	return true
}

// FontNameByID 字体名查询：-1 当前字体、-2..-5 内置日文字体、>=0 World.FontNames 表。
// 越界返回 ("",false)，handler 转 Nil（对齐 Rust Option<String>）。
func (w *World) FontNameByID(id int32) (string, bool) {
	switch id {
	case -1:
		// Rust get_font_name(FONTFACE_CURRENT) 解析当前字体名；当前 id 若仍是 -1
		// （旧存档/未初始化）则按默认系统字体 -2 解析，绝不带着 -1 再进本函数（会栈溢出）。
		cur := w.FontCurrentID
		if cur == -1 {
			cur = -2
		}
		return w.FontNameByID(cur)
	case -2:
		return "MS Gothic", true
	case -3:
		return "MS Mincho", true
	case -4:
		return "MS PGothic", true
	case -5:
		return "MS PMincho", true
	}
	if id >= 0 && int(id) < len(w.FontNames) {
		return w.FontNames[id], true
	}
	return "", false
}

// textOf 取文本槽管理器（越界或未建返回 0 号槽，绝不返回 nil）。
func (w *World) textOf(id int32) *resource.TextManager {
	if id >= 0 && int(id) < len(w.Texts) && w.Texts[id] != nil {
		return w.Texts[id]
	}
	if w.Text != nil {
		return w.Text
	}
	return resource.NewTextManager()
}

// CurrentTextManager 最近 TextPrint 槽的文本管理器（session Text()/版式以此为准）。
func (w *World) CurrentTextManager() *resource.TextManager {
	return w.textOf(w.CurrentTextSlot)
}

// TickTexts 推进全部文本槽的逐字显字（session 每帧调用）。
func (w *World) TickTexts(elapsedMS uint32) {
	for i := range w.Texts {
		if w.Texts[i] != nil {
			w.Texts[i].Tick(elapsedMS)
		}
	}
}

// TickTimers 推进数值计时器与字符串计时器（session 每帧调用）。
func (w *World) TickTimers(elapsedMS uint32) {
	if w.slotTimers != nil {
		w.slotTimers.Tick(elapsedMS)
	}
	if w.Timers != nil {
		w.Timers.Tick(elapsedMS)
	}
}

// SyncMotionBGM 把 Audio 轨道的 BGM 在播态同步进 MotionManager.BGMPlaying（口型 Tick 用）。
func (w *World) SyncMotionBGM() {
	if w.Motion == nil {
		return
	}
	if len(w.Motion.BGMPlaying) < 4 {
		w.Motion.BGMPlaying = make([]bool, 4)
	}
	for i := int32(0); i < 4; i++ {
		w.Motion.BGMPlaying[i] = w.bgmSlotPlaying(i)
	}
}

// fontIDValid TextFont/TextFontSet 的合法性判定（Rust is_valid_fontface_id）。
func (w *World) fontIDValid(id int32) bool {
	_, ok := w.FontNameByID(id)
	return ok
}
