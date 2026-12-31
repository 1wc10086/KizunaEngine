// Package session 是 TMR-Hiro 的 core.Engine 实现。
//
// 分层与其它品牌一致：本包只做“接线与状态”，pac/grd/script/vm/config/audio/
// stage/save 各自独立可测。所有方法在 capi 侧由 handle.mu 串行化，这里不额外
// 加锁（grd 缓存与 stage 的宏表确实有互斥，但那是因为它们也被合成线程读）。
//
// 与原版的对应关系：
//   - start（srp.pac 的 `start`）= 启动器；
//   - `00_00` 起是章节主脚本，`00_01` 起是章节内分段，`01_xx` 是路线分支；
//   - 标题菜单由脚本自己画（title3/title3_on + _system 的 TWB_* 坐标），
//     这里只把“可选的项目与热区”结构化交给宿主，点击仍回到脚本的标签。
package session

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unsafe"

	bishopgfx "kizuna/enginego/brand/bishop/gfx"
	"kizuna/enginego/brand/tmrhiro/audio"
	"kizuna/enginego/brand/tmrhiro/origsave"
	"kizuna/enginego/brand/tmrhiro/config"
	"kizuna/enginego/brand/tmrhiro/grd"
	"kizuna/enginego/brand/tmrhiro/pac"
	"kizuna/enginego/brand/tmrhiro/save"
	"kizuna/enginego/brand/tmrhiro/stage"
	"kizuna/enginego/brand/tmrhiro/vm"
	"kizuna/enginego/core"
)

const (
	frameWidth  = stage.FrameWidth
	frameHeight = stage.FrameHeight
	// commandBudget 与其它品牌同量级：一轮 Run 只推进有限指令。
	commandBudget = 4096
	// saveSlots 是原版 SAVE_COUNT_MAX=10 × SAVE_PAGE_MAX=10 的总槽位。
	saveSlots = 100
	// quickSlot 是 QSAVE 的固定槽（原版快捷键存档，不列在存档页里）。
	quickSlot = 900
	// entryStart 是启动脚本名（srp.pac 里的 `start`）。
	entryStart = "start"
	// titleScript 是标题脚本（`start` 的 TITLE2 标签由它驱动）。
	titleScript = "start_title"
)

var (
	errNotOpen = fmt.Errorf("tmrhiro: 引擎未打开")
	errNoSlot  = fmt.Errorf("tmrhiro: 槽位无档")
)

// Session 是单局运行态。
type Session struct {
	dir      string
	// frameW/frameH 是本作的原始画布尺寸：新世代 1280x720，旧世代
	// （MAIMIKO）800x600。不能全局写死 1280x720——800x600 的背景图只
	// 填左上角，标题与对白坐标也会整体错位。
	frameW, frameH int
	cacheDir string
	set      *pac.Set
	cache    *grd.Cache
	stage    *stage.Stage
	vm       *vm.VM
	store    *save.Store
	audio    *audio.Materializer
	textRuns []core.TextRun

	system *config.Ini
	// ui 是 _system 解析出的界面布局（消息框/工具条/存读档/设置/鉴赏）。
	// 与 system 并存：system 保留原始键值（音量默认值、字数上限等仍在用），
	// ui 只保存"已经按字段顺序解释过的结构"，避免每个绘制点重复拆字符串。
	ui        *config.UILayout
	macros    map[string][]string // fm_Z01_0001 → 部件
	charas    map[string][]string // fm_C01a_01_0_0_0_01 → 部件（立绘宏）
	cgList    []string
	sceneList []string

	title   string
	chapter string
	step    core.Step
	lastErr string

	// atTitle 表示停在标题（Start(0)）；playing 表示在剧情里。
	atTitle bool

	speaker string
	text    string
	bgm     string
	voice   string
	choices []core.Choice
	// choiceHover 是选项菜单当前悬停的行（-1 表示没有）。
	choiceHover int

	// 标题菜单：由脚本（`start` 的 0x92/0x23/0x10）与 AGRD 的 title3 贴图驱动。
	titleMenu  []core.TitleMenuItem
	titleBase  string
	titleHover string
	hoveredKey string
	// 消息框可见与未读标记（宿主用来决定是否隐藏自己的对话框）。
	messageVisible bool
	messageUnread  bool
	// 逐字显示进度：revealedText 是当前已显示的前缀，revealAt 是本句起点。
	// revealDone 表示整句已显示完（催促图标从这时才画）。
	revealedText string
	revealAt     time.Time
	revealRunes  int
	revealDone   bool
	showPrompt   bool
	// lastMessageWasRead 决定正文用 TEXT_COLOR 还是 TEXT_READ_COLOR。
	lastMessageWasRead bool
	// lastTextKey 是上一次已读判定使用的脚本#记录键；正文相同但在不同
	// 记录里的两句必须各自重新判定，否则会把上一句的黄色状态带过来。
	lastTextKey string
	// hoveredToolbar 是底部工具条当前悬停的按钮下标（-1 表示没有）。
	hoveredToolbar int
	// toolbarPressed/toolbarPressedAt 记录刚按下的按钮，画出原版图集的
	// 第 2 行（按下态）约 150ms，给玩家即时反馈。
	toolbarPressed   int
	toolbarPressedAt time.Time
	// chara 是立绘鉴赏器的运行态（角色/服装/表情/缩放）。
	chara charaView
	// screen 是脚本定义的界面（鉴赏/立绘/选择/确认），由 vm.ScreenState 同步。
	screen      *vm.Screen
	screenHover int
	// overlay 是引擎自绘的模态界面（暂停菜单/存读档/设置/回想/确认）。
	overlay overlayKind
	// overlaySaveMode 区分存/读档界面（同一套布局，动作不同）。
	overlaySaveMode bool
	// 界面内的分页与选中项。
	overlayPage  int
	overlayHover int
	// overlayHoverX/Y 是最后一次指针位置（界面悬停反馈用）。
	overlayHoverX int
	overlayHoverY int
	overlayScroll int
	// confirm 是确认框的上下文（存/读/删档/退出游戏/达成率）。
	confirm *confirmState
	// 界面里的小状态：提示条、滚轮拖动基准 y、鉴赏解锁集合、设置开关。
	notice        string
	noticeAt      time.Time
	backlogDragY  int
	unlockedCG    map[string]bool
	unlockedScene map[int]bool
	effects       bool
	autoVoiceCut  bool
	readColorOn   bool
	vulgarWord    bool
	// windowBaseDraw 是「テキストウィンドウのベースを表示する」开关：
	// 关掉时原版只留文字、不画对话框底图。
	windowBaseDraw bool
	// systemChoices 是设备类选项（右键行为、窗口模式、确认框…）的选中档位。
	// 这些在触屏移植里没有可观察行为，但设置页要能回显玩家点的位置。
	systemChoices map[string]int
	// openedAt 是本次打开游戏的时刻（存档占位日期用）。
	openedAt time.Time
	// waitMs 是脚本 `op5/0x82` 的等待（走时间而不是点击）。
	waitMs    uint32
	waitUntil time.Time

	// 名字输入（NAME）：原版的系统对话框，优先于其它界面。
	nameEntry nameEntry
	// nameEntryNoReplay 表示这次姓名输入来自旧世代 0xAA 命令：
	// 确认后不能再 Replay 当前记录，否则会重新执行 0xAA 打开对话框。
	nameEntryNoReplay bool

	// hostRequest 是引擎请求宿主执行的界面动作（settings/title/gallery/exit）。
	hostRequest       string
	hostRequestSerial uint32

	// 音频：本步 pending，宿主每次 opAudio 取走。
	pending []core.AudioEvent
	// bgmVolume/seVolume/voiceVolume 来自 SYS_DEF_SOUND_VOLUME（65/90/80/80）。
	bgmVolume, seVolume, voiceVolume float64
	// autoSpeed/textSpeed 来自 SYS_DEF_AUTOSPEED/TEXTSPEED（0..10）。
	autoSpeed, textSpeed int
	skipUnread           bool
	ceaseSkip            bool
	autoWait             int
	// autoActive 是宿主的 AUTO 状态（原版 AUTO 也加速正文与停顿）。
	autoActive bool
	// hostSkip 是宿主的 SKIP 状态（与设置里的“未読もスキップ”不同）。
	hostSkip bool
	// bgmVolumeChanged 标记本次滑杆改动是否动了 BGM 音量（见 applySystemSlide）。
	bgmVolumeChanged bool
	// vulgarWords 是 _vulgarword 的词表（见 messagewindow 的淫语着色）。
	vulgarWords []string

	// preview 是宿主传来的鉴赏预览图（core.GalleryComposer）。
	preview core.Frame

	// thumbPreview 是"下一次存档用的画面缩略图"（128x72 BGRA）。
	//
	// 原版在存档界面打开**之前**截游戏画面写进 savedata；我们的存档界面与
	// 剧情画在同一张画布上，若在 Save 时截 canvas，缩略图里就是存档界面本身
	// （整片深色，看起来像全黑）。所以在每次合成时、叠加界面层之前把画面缩成
	// 小图留一份，Save 直接用它。缩略图只有 128x72，每次采样 9216 个像素，
	// 不需要为它复制整帧。
	thumbPreview   save.Thumb
	thumbPreviewOK bool
	thumbPreviewAt time.Time
	// nameFields 是姓名输入要填的字段数（1 起）：教师这类作品的主角名是
	// "＄α＄β"（姓 + 名），脚本用 op0/0x41 的第二个字节声明额外字段数。
	nameFields int
	// galleryBGM 是 MUSIC GALLERY 里正在播放的曲目名（高亮那一行用）。
	// 鉴赏页的曲目格子是"脚本给的资源名 + 底图里画好的曲名"，点一下由引擎
	// 直接播放，不走脚本标签（脚本里没有同名的标签可跳）。
	galleryBGM string

	// backlog 是已读文本（回想界面用）。
	backlog    []core.TextUnit
	backlogSeq uint32
	// seen 是从原版全局存档继承的已读集合（目前只保留在本会话）。
	settingsPath string
	// readMarksPath / readMarks 是"既読"全局表：原版把它写在全局存档里，
	// 与槽位存档无关——二周目、换存档都靠它判断"这句话读过没有"。
	// SKIP 的默认策略是"未読で止まる"，没有这张表的话每次开新游戏都算全未读，
	// 一键 SKIP 立刻被第一句拦下（玩家看到的就是"快进没用"）。
	readMarksPath  string
	readMarks      map[string]bool
	readMarksDirty bool
	readMarksAt    time.Time
	dirty          bool
	// progressDirty 表示解锁集自上次写盘后又有变化（见 markProgressDirty）。
	progressDirty     bool
	progressFlushedAt time.Time
}

// New 建 Session。
func New() *Session { return &Session{frameW: frameWidth, frameH: frameHeight} }

// Open 打开游戏目录。
func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

// OpenExtras 打开游戏目录（额外资源根与缓存目录由宿主传入）。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	gameDir, ok := pac.FindGameDir(dir)
	if !ok {
		return core.Info{}, fmt.Errorf("tmrhiro: 找不到 srp.pac（%s）", dir)
	}
	set, err := pac.OpenSet(gameDir)
	if err != nil {
		return core.Info{}, err
	}
	if s.set != nil {
		s.set.Close()
	}
	s.dir = gameDir
	s.set = set

	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "kizuna-tmrhiro")
	}
	if abs, err := filepath.Abs(cacheDir); err == nil {
		cacheDir = abs
	}
	s.cacheDir = core.GameCacheDir(cacheDir, gameDir)
	if s.cacheDir == "" {
		s.cacheDir = filepath.Join(cacheDir, "tmrhiro")
	}
	_ = os.MkdirAll(filepath.Join(s.cacheDir, "audio"), 0o755)
	s.audio = audio.NewMaterializer(filepath.Join(s.cacheDir, "audio"))

	s.cache = grd.NewCache(func(name string) ([]byte, error) { return s.set.Entry(name) })

	s.loadConfigs()
	if s.system != nil {
		// GAME_TITLE 是原版窗口标题；没有时保留品牌名，宿主仍能显示。
		title := strings.TrimSpace(s.system.Get("GAMESYSTEM", "GAME_TITLE"))
		if title == "" {
			title = strings.TrimSpace(s.system.Get("", "GAME_TITLE"))
		}
		if title != "" {
			s.title = title
		}
	}
	// 画布尺寸在 _system 里（新世代 1280x720）；旧世代没有 _system，
	// 原 EXE 固定 800x600，GRD 头也是 800x600。这里以配置/首张标题图
	// 的虚拟屏幕为准，避免把 4:3 素材塞进 16:9 画布。
	s.frameW, s.frameH = 1280, 720
	if s.system != nil {
		if w := s.system.Int("SYSTEM", "DEF_WINDOW_WIDTH", 0); w > 0 {
			s.frameW = w
		}
		if h := s.system.Int("SYSTEM", "DEF_WINDOW_HEIGHT", 0); h > 0 {
			s.frameH = h
		}
	} else {
		s.frameW, s.frameH = 800, 600
	}
	if s.ui == nil {
		// 没有 _system 的旧世代作品（MAIMIKO）也要有对话框/选择肢布局，
		// 否则引擎会静默不画对白、点击也找不到选项。
		s.ui = config.DefaultUI(s.frameW, s.frameH)
		// 旧世代没有 SYS_DEF_*：给一套能玩的中间档默认值。
		s.bgmVolume, s.seVolume, s.voiceVolume = 0.65, 0.9, 0.8
		s.textSpeed, s.autoSpeed = 6, 6
		s.autoWait = autoWaitFromSpeed(s.autoSpeed)
		s.windowBaseDraw = false
	} else {
		s.ui.ScreenW, s.ui.ScreenH = s.frameW, s.frameH
	}
	s.stage = stage.NewStageSized(s.cache, s.frameW, s.frameH)
	s.loadMacros()

	s.vm = vm.New(func(name string) ([]byte, error) { return s.set.Entry(name) }, entryStart)
	s.vm.SetFrameSize(s.frameW, s.frameH)
	// 主角名默认值：新世代会在 sys_name_change 弹输入框，旧世代
	// （MAIMIKO）的 GAMESTART 路径不经过输入框，必须先把 ＄α 填上，
	// 否则正文里的主角名永远显示字面的“＄α”。
	s.vm.SetVar("＄α", "アーロン")
	s.vm.SetVar("＄β", "")
	s.vm.SetVar("＄γ", "")

	// 存档目录放在游戏目录下（不可写时退回缓存），与其它品牌一致。
	saveDir := gameDir
	if !dirWritable(gameDir) {
		saveDir = s.cacheDir
	}
	s.store = save.New(filepath.Join(saveDir, "kizuna-save"))
	s.settingsPath = filepath.Join(saveDir, "kizuna-settings.json")
	s.readMarksPath = filepath.Join(saveDir, "kizuna-readmarks.txt")
	// 解锁集必须先建表再读设置：loadSettings 会把文件里的解锁位填进来，
	// 顺序反了就会被后面的 make(map) 清空（玩家重开游戏后図鑑全变 NO DATA）。
	s.unlockedCG = make(map[string]bool)
	s.unlockedScene = make(map[int]bool)
	s.loadSettings()
	// 已读表要在 VM 建好之后装进去：它决定 SKIP 会不会被"未読"拦下。
	s.loadReadMarks()
	// 原版存档（save/savedata.NNN）只导入一次：全局槽提供 CG/H 场景解锁
	// 与已读位图，普通槽（MAIMIKO）转成内部 JSON。原版文件本身不改写。
	s.importOriginalProgress()

	s.openedAt = time.Now()
	s.hoveredToolbar = -1
	s.toolbarPressed = -1
	s.atTitle = true
	s.step = core.StepAwaitTitle
	if s.title == "" {
		s.title = "TMR-Hiro"
	}
	s.messageVisible = false
	s.dirty = true
	s.buildTitleMenu()

	core.Logf("tmrhiro: open %s (%d archives, %d entries)", gameDir, len(set.Archives()), set.TotalEntries())
	return core.Info{
		Width:      s.frameW,
		Height:     s.frameH,
		Title:      s.title,
		Version:    "1.0.0",
		EntryCount: set.TotalEntries(),
	}, nil
}

// Close 释放归档缓存。
func (s *Session) Close() error {
	// 解锁集/设置必须落盘：宿主切游戏或退出时不再有其它机会写。
	s.flushProgress()
	s.flushReadMarks()
	if s.set != nil {
		s.set.Close()
		s.set = nil
	}
	if s.cache != nil {
		s.cache.Purge()
	}
	return nil
}

// Info 返回静态信息。
func (s *Session) Info() core.Info {
	title := s.title
	if title == "" {
		title = "TMR-Hiro"
	}
	entries := 0
	if s.set != nil {
		entries = s.set.TotalEntries()
	}
	return core.Info{Width: s.frameW, Height: s.frameH, Title: title, Version: "1.0.0", EntryCount: entries}
}

// CurrentStep 供 OpFrame 读当前步。
func (s *Session) CurrentStep() core.Step { return s.step }

// Start 按入口启动：0=标题，1=正篇（start），2+=标题。
func (s *Session) Start(entry uint32) (core.Step, error) {
	if s.vm == nil || s.set == nil {
		return core.StepFaulted, errNotOpen
	}
	switch entry {
	case 0:
		return s.startTitle()
	case 1:
		return s.startGame()
	default:
		return s.startTitle()
	}
}

func (s *Session) startTitle() (core.Step, error) {
	s.openedAt = time.Now()
	// 注意 atTitle 先置 false：`start` 开头是品牌 logo / 警告页 / 标题淡入，
	// 中间夹着 0x82 毫秒等待。以前这里先把它当标题态，导致 Run 被 `if atTitle`
	// 提前截断，等待与淡入全被跳过。现在先按剧情路径推进，等 VM 真正停在
	// 标题菜单的 AwaitTitle 时再由 settleTitleState 切回标题态。
	s.atTitle = false
	s.step = core.StepContinue
	s.messageVisible = false
	s.text = ""
	s.speaker = ""
	s.hostRequest = ""
	s.titleMenu = nil
	s.titleBase = ""
	s.titleHover = ""
	s.hoveredKey = ""
	// 再进标题时必须丢掉上一张脚本界面：否则 mapStep 会把第一个标题
	// 停点映射成 AwaitSelect，pump 只在 AwaitTitle 时结算标题态，标题
	// 永远进不去、第一次点击推进了剧本。
	s.screen = nil
	s.screenHover = -1
	s.overlay = overlayNone
	s.confirm = nil
	// 标题菜单必须由脚本生成：`start` 前半段负责品牌页面与标题底图，
	// 随后的 0x82/0x92/0x23/0x10 才是菜单定义。不跑脚本就画不出菜单，
	// 宿主只能看到一张没有按钮的底图。
	if s.vm != nil {
		if err := s.vm.Start(entryStart); err != nil {
			s.lastErr = err.Error()
			s.step = core.StepFaulted
			return s.step, err
		}
		// pump 会跑完第一段（或停在第一个毫秒等待），并把标题曲排进音频队列。
		// 一次只推进到下一个停点，不再用一个 RPC 跑完整段开场。
		step, err := s.pump(commandBudget)
		if err != nil {
			return step, err
		}
		if step == core.StepAwaitTitle && s.atTitle {
			s.buildTitleMenu()
			// 预处理标题背景与悬停图缓存，避免第一次合成时卡住一帧。
			base, hover := s.titleBase, s.titleHover
			if base == "" {
				base, hover = "title3", "title3_on"
			}
			s.cache.Get(base)
			if hover != "" {
				s.cache.Get(hover)
			}
		}
		return s.step, nil
	}
	s.step = core.StepAwaitTitle
	s.atTitle = true
	s.buildTitleMenu()
	return s.step, nil
}

func (s *Session) startGame() (core.Step, error) {
	step, err, _ := s.startGameAt("START")
	return step, err
}

// startGameAt 从 start 脚本的某个“开始”标签进入正篇。
//
// 新世代写 START，旧世代（MAIMIKO）写 GAMESTART；同一套代码不能写死标签。
// 返回 ok=false 表示这个标题按钮不是“开始”（调用方继续按脚本内跳转处理）。
func (s *Session) startGameAt(key string) (core.Step, error, bool) {
	if s.vm == nil || s.vm.Current() == nil {
		return s.step, nil, false
	}
	labels := []string{strings.ToUpper(key), "START", "GAMESTART", "OP"}
	for _, label := range labels {
		if s.vm.Current().Label(label) < 0 {
			continue
		}
		return s.startGameFrom(label)
	}
	return s.step, nil, false
}

func (s *Session) startGameFrom(label string) (core.Step, error, bool) {
	s.atTitle = false
	s.messageVisible = false
	s.titleMenu = nil
	// 标题层的画布与悬停状态必须立刻作废：Start(0) 跑过 start 脚本后
	// vm 停在 TITLE2 的界面定义上，composeTitle 会一直画标题底图，
	// 玩家看到的仍是标题页（点 START 像没反应）。
	s.titleBase = ""
	s.titleHover = ""
	s.hoveredKey = ""
	s.screen = nil
	s.screenHover = -1
	// 标题画面的整屏图（title2/title3/sys_title*）必须从舞台上撤掉：原版进
	// 正篇时会用 bg 覆盖它，但 start 的 TITLE2 段把它当背景贴上去之后，若
	// 剧本第一句在载入新背景之前就出现，玩家看到的就是"标题底图 + 剧情文本"。
	// 这里主动把背景清黑，与打开名字输入框时原版的过渡一致。
	s.stage.SetBackground("")
	s.stage.SetCG("")
	s.stage.ClearChars()
	// 新游戏走 `start` 脚本，但必须从开始标签开始，而不是第一条记录：
	// 第一条记录往前是品牌 logo、警告页与标题菜单，玩家的“開始”按的是
	// START/GAMESTART，那一段负责姓名输入与章节初始化。
	//
	// 直接从记录 0 跑会先停在标题菜单，看起来像“按了开始又回标题”。
	if err := s.vm.StartAt(entryStart, label); err != nil {
		s.lastErr = err.Error()
		s.step = core.StepFaulted
		return s.step, err, true
	}
	step, err := s.pump(commandBudget)
	return step, err, true
}

// Run 推进脚本。
func (s *Session) Run(budget uint32) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.atTitle {
		return core.StepAwaitTitle, nil
	}
	b := int(budget)
	if b <= 0 {
		b = commandBudget
	}
	return s.pump(b)
}

// Advance 在等输入/等选择时推进。
func (s *Session) Advance() (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.atTitle {
		return core.StepAwaitTitle, nil
	}
	if s.step == core.StepAwaitChoice {
		// 选择肢是模态的：点击画面不能越过菜单。
		return s.step, nil
	}
	if s.step == core.StepAwaitMovie {
		return s.step, nil
	}
	// 模态界面/脚本界面开着时不推进剧情（原版的界面是纯模态的）。
	// 这里用 pointerScreenOwns 而不是 isScreenStep：CHARACTER SELECT 与
	// EXTRA MENU 只有按钮、没有网格单元，isScreenStep 为假，
	// 宿主一旦触发 advance（自动/跳过/定时推进）就会越过整段界面定义。
	if s.overlay != overlayNone || s.charaViewActive() ||
		(s.screen != nil && s.pointerScreenOwns()) {
		return s.step, nil
	}
	// 正文还没逐字显示完：第一次点击要"立刻全显"，而不是直接跳下一句。
	// 这是原版最基础的手感，缺了会变成"一句话被点掉一半"。
	//
	// 只有"真的在逐字"时才能拦：revealAt 为零值表示这句还没开始（刚换句、
	// 合成线程还没来得及跑），此时点击必须照常推进，否则玩家点了没反应。
	// 这个判断之前写反过，症状是"进游戏后第一句永远推不动"。
	if s.revealAt.IsZero() || s.revealDone || s.revealedText == s.text {
		// 已经显示完（或还没开始）：直接推进。
	} else {
		s.revealDone = true
		s.revealedText = s.text
		s.dirty = true
		return s.step, nil
	}
	s.advanceVM()
	return s.pump(commandBudget)
}

// Choose 处理选项点击（下标从 0 开始，与 Choices 顺序一致）。
func (s *Session) Choose(index uint32) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.step != core.StepAwaitChoice {
		return s.step, nil
	}
	s.vm.Choose(int(index))
	s.step = core.StepContinue
	return s.pump(commandBudget)
}

// Pointer 处理点击：标题点菜单，剧情里点对话框（推进）。
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	// 姓名输入（NAME）是原版的系统对话框，优先级最高：它开着时整屏点击都归它。
	if s.nameEntryActive() {
		if handled, err := s.pointerNameEntry(op, int(x), int(y)); handled {
			return s.step, err
		}
	}
	// 模态界面（确认框/暂停菜单/存读档/设置/回想）优先级最高：
	// 开着的界面必须吃掉点击，否则点格子会连带推进一句对白。
	if step, handled, err := s.pointerOverlay(op, x, y); handled {
		return step, err
	}
	// 脚本定义的界面（鉴赏/立绘/选择/确认）同样吃掉点击，点击把标签交回脚本。
	// 立绘鉴赏器（CHARACTER VIEWER）自己处理点击：列表/缩放/戻る都不走脚本标签。
	if s.charaViewActive() {
		if handled, err := s.pointerCharaView(op, int(x), int(y)); handled {
			return s.step, err
		}
	}
	// 对话框底部工具条必须优先于脚本界面吃点击：旧世代 MAIMIKO 的
	// 剧情脚本偶尔会残留 base，若先让 screen 判定，工具条点击会被吞掉。
	// 条件与 composeMessageWindow 的可见性保持一致：只有对话框真的画出来
	// （没有模态界面、没有吃掉指针的脚本界面、不是选择肢）才接受工具条点击。
	if !s.atTitle && s.overlay == overlayNone && !s.charaViewActive() &&
		s.messageVisible && s.step != core.StepAwaitChoice &&
		!(s.screen != nil && s.pointerScreenOwns()) && (op == 0 || op == 1 || op == 3) {
		if index := s.hitToolbar(int(x), int(y)); index >= 0 {
			if op == 0 {
				s.hoveredToolbar = index
				return s.step, nil
			}
			s.hoveredToolbar = -1
			s.toolbarPressed = index
			s.toolbarPressedAt = time.Now()
			if s.handleToolbarClick(index) {
				return s.step, nil
			}
		} else if op == 0 && s.hoveredToolbar >= 0 {
			s.hoveredToolbar = -1
		}
	}
	// 只有"脚本界面真的收进了格子/按钮"时才让它吃点击：标题界面本身也是
	// 一个 screen（title3 + 四个按钮），但它由标题层/标题菜单处理。
	if s.screen != nil && !s.atTitle && s.pointerScreenOwns() {
		if step, handled, err := s.pointerScreenMenu(op, int(x), int(y)); handled {
			return step, err
		}
	}
	if s.atTitle {
		// 标题上有模态界面（读档页/确认框）时，点击已经在 pointerOverlay
		// 里被吃掉；这里必须直接返回，否则读档页格子会撞上标题热区，
		// 变成"点了格子却触发了标题按钮"（任务再開卡住的表现之一）。
		if s.overlay != overlayNone {
			return s.step, nil
		}
		if op == 0 {
			s.Hover(x, y)
			return s.step, nil
		}
		// 标题态只认标题热区：没命中热区的点击一律吞掉。
		//
		// 这条判断以前是"没命中就返回"没错，但**从データ閲覧返回标题**时
		// atTitle 会被下一次 pump 改回 false（脚本界面残留），于是点击落到
		// 下面的剧情分支 → Advance()，玩家看到标题底图还在、正文却已经推进
		// 到下一句（"界面显示还是主界面，但已经出现信息框的剧情文本"）。
		// 现在标题态在 Pointer 里直接拦住：命中热区才动作，其余什么都不做。
		if key, ok := s.hitTitle(x, y); ok {
			return s.SelectTitleItem(key)
		}
		return s.step, nil
	}
	if s.step == core.StepAwaitChoice {
		// 选项菜单也由引擎自绘（sys_select 三行图）；点击命中那一行才选择，
		// 点空白处不推进对白（原版的模态性）。
		if s.step == core.StepAwaitChoice && (op == 1 || op == 3) {
			if index := s.choiceHit(int(x), int(y)); index >= 0 {
				return s.Choose(uint32(index))
			}
		}
		if op == 0 {
			s.choiceHover = s.choiceHit(int(x), int(y))
			return s.step, nil
		}
		return s.step, nil
	}
	// 右键/ESC 打开暂停菜单（原版行为），这是最常用的一条入口。
	if op == 4 {
		return s.openMenuAndReturn()
	}
	// 宿主用 KzPointer：0=move 1=press 2=release 3=tap 4=右键 5=取消 6=拖动。
	// 剧情里只有 tap/press 推进对白；move 走 Hover（标题用），拖动留给
	// 回想/滚动类界面，右键表示“打开菜单”。
	switch op {
	case 0: // move
		s.Hover(x, y)
		return s.step, nil
	case 1, 3: // press / tap
		// 启动器的 logo/警告页是“点击跳过整段开场”，不是每点一下才前进
		// 一条等待。玩家看到标题图出现前连点几次才有反应，就是这个原因。
		if s.preTitleIntro() {
			step, err := s.skipTitleIntro()
			// 跳过开场后如果这一下正好落在标题按钮上，直接选中它，
			// 避免玩家为了跳过 logo 又得再点一次。
			if s.atTitle {
				if key, ok := s.hitTitle(x, y); ok {
					return s.SelectTitleItem(key)
				}
			}
			return step, err
		}
		return s.Advance()
	case 4: // 右键
		return s.rightClick()
	}
	return s.step, nil
}

// preTitleIntro 判断当前是否还在 start 脚本的标题前演出（logo/警告页）。
//
// 只有 entryStart（start）脚本、尚未进入剧情、没有文本/界面时才算；
// open01 之后的剧情等待不能被“点击跳过整段”，否则会漏剧情。
func (s *Session) preTitleIntro() bool {
	if s == nil || s.atTitle || s.vm == nil || s.vm.Current() == nil {
		return false
	}
	if s.vm.Current().Name != entryStart || s.screen != nil || s.text != "" {
		return false
	}
	return true
}

// skipTitleIntro 一次性跑到标题菜单（或第一个真正的剧情停点）。
//
// 原版在 logo/警告页点击会直接跳过整段品牌演出；逐条 Advance 会让玩家
// 以为“主界面按钮点了没反应”。这里只在 entryStart 的标题前演出里使用。
func (s *Session) skipTitleIntro() (core.Step, error) {
	for i := 0; i < 256; i++ {
		step := s.vm.Advance()
		s.step = s.mapStep(step)
		s.absorb()
		if s.nameEntryActive() {
			s.step = core.StepAwaitName
		}
		if s.step == core.StepAwaitTitle || s.step == core.StepAwaitSelect {
			s.settleTitleState()
			if s.atTitle {
				s.step = core.StepAwaitTitle
			}
			break
		}
		if s.step != core.StepWait && s.step != core.StepContinue {
			break
		}
	}
	s.dirty = true
	return s.step, nil
}

// pump 把 VM 推进到下一个停点，并把产生的图像/音频请求落到舞台上。
// settleTitleState 按当前停点与脚本界面决定“是不是标题态”。
//
// 三处调用（pump / 标题按钮 / 脚本界面按钮）必须用同一套判据，否则回到
// 标题后 atTitle 会被某一处单独改错——症状就是"画面还是标题，点击却推进剧情"。
//   - 界面有网格单元（鉴赏/场景/BGM）：不是标题；
//   - 界面底图是 title*（start 的 TITLE2 段）：是标题，重建菜单；
//   - 其余界面（EXTRA MENU 这类）：不是标题，也不建菜单。
func (s *Session) settleTitleState() {
	if s.step != core.StepAwaitTitle && s.step != core.StepAwaitSelect {
		return
	}
	if s.screen != nil && len(s.screen.Items) > 0 {
		s.atTitle = false
		s.titleMenu = nil
		return
	}
	// CHARACTER SELECT（0xb2 + 0x43）没有 Base 也没有网格单元，但它是脚本
	// 自己开的模态界面，不是标题页：当成标题会把卡片界面的点击交给标题热区，
	// 玩家点角色等于点了“START”。判据用 screen.Chara.Base。
	if s.screen != nil && s.screen.Chara.Base != "" {
		s.atTitle = false
		s.titleMenu = nil
		return
	}
	base := ""
	if s.screen != nil {
		base = strings.ToLower(s.screen.Base)
	}
	// 标题画面的底图名不一定是 "title*"：旧世代写 title3，新世代写
	// sys_title4 / sys_title8（_system 的 TWB_* 布局）。只认 title* 会把
	// 新世代从 OMAKE/LOAD 返回标题的停点误判成"剧情界面"，于是画面还是
	// 标题图、点击却推进了剧本（用户看到的"背景停在主界面，但出现剧情文本"）。
	if s.screen == nil || isTitleScreenBase(base) || (s.titleBase != "" && base == strings.ToLower(s.titleBase)) {
		s.atTitle = true
		s.buildTitleMenu()
		return
	}
	s.atTitle = false
	s.titleMenu = nil
}

func (s *Session) pump(budget int) (core.Step, error) {
	step := s.vm.Run(budget)
	// 先把映射好的 step 写进 s.step 再 absorb：absorb 要按"这一句是停在等输入
	// 还是选项"决定对话框是否可见，用上一次的 step 会让第一句永远不可见。
	s.step = s.mapStep(step)
	s.absorb()
	// absorb 里才可能因为加载 sys_name_change 而进入姓名输入态；
	// mapStep 在 absorb 之前调用，必须再抬一次，否则宿主看到的是
	// AwaitChoice/剧情文本，姓名框和选项会叠在一起。
	if s.nameEntryActive() {
		s.step = core.StepAwaitName
	}
	if s.step == core.StepContinue {
		// Run 用尽预算仍没有停点，通常是脚本里的自跳循环（例如 FAR 的
		// 調教オンリーモード/未接的 0x4/0x05）。返回等待让宿主保持响应，
		// 不要在同一次 RPC 里无限重跑把 UI 锁死。
		s.waitMs = 16
		s.step = core.StepWait
	}
	if s.step == core.StepAwaitTitle || s.step == core.StepAwaitSelect {
		// 脚本自己弹出了地图/标题菜单（`start` 的 0x82→0x92/0x23→0x10），
		// 这时“标题态”由脚本驱动，不是宿主的 Start(0)：菜单项从 VM 取，
		// 点击也回到 VM 的标签。
		//
		// 但鉴赏/立绘界面同样以 0x82…0x10 收尾，它们的菜单项是"格子"而不是
		// 标题按钮：此时不能进标题态，否则宿主的标题层会盖在界面上、标题按钮
		// 也会被建出来（点一下等于点了标题）。
		s.settleTitleState()
		if s.atTitle {
			s.step = core.StepAwaitTitle
		}
	}
	if s.step == core.StepFaulted {
		s.lastErr = s.vm.LastError()
		return s.step, fmt.Errorf("%s", s.lastErr)
	}
	return s.step, nil
}

func (s *Session) advanceVM() {
	step := s.vm.Advance()
	s.step = s.mapStep(step)
	s.absorb()
	if s.nameEntryActive() {
		s.step = core.StepAwaitName
	}
}

// mapStep 把 VM 的停点映射成 core.Step。
//
// 等待（op5/0x82 的毫秒延时）走 StepWait：宿主按 WaitMs 定时再推进，
// 而不是把这几百毫秒当成“等玩家点击”。这一点对开场演出很关键——
// logo/警告页的时间轴全靠它。
func (s *Session) mapStep(step vm.Step) core.Step {
	// 姓名输入开着时，任何停点都先映射成 AwaitName：宿主据此弹 IME 层，
	// 其余界面（标题/对话）暂时不可交互。
	if s.nameEntryActive() {
		return core.StepAwaitName
	}
	if step == vm.StepWait || (s.waitMs > 0 && step == vm.StepContinue) {
		return core.StepWait
	}
	// 脚本定义的界面（鉴赏/立绘）由引擎自己画进帧里，宿主不该再弹自己的列表；
	// 映射成 AwaitSelect 让宿主停住"推进对白"，同时保留标题态的语义。
	if step == vm.StepAwaitTitle && s.screen != nil && !s.atTitle {
		return core.StepAwaitSelect
	}
	switch step {
	case vm.StepAwaitInput:
		return core.StepAwaitInput
	case vm.StepAwaitChoice:
		return core.StepAwaitChoice
	case vm.StepAwaitTitle:
		return core.StepAwaitTitle
	case vm.StepFinished:
		return core.StepFinished
	default:
		return core.StepContinue
	}
}

// absorb 把 VM 本步的请求翻译成舞台/音频状态。
//
// 顺序很关键：先图像后音频。原版“载图 → 播 BGM → 台词”是同一批记录，
// 若先播音频再切图，同帧会出现旧背景配新音乐的错位。
func (s *Session) absorb() {
	for _, op := range s.vm.DrainImages() {
		switch op.Kind {
		case 0:
			// 载图：fm_ 宏与整屏图都可能是背景；title2/title3/menu 这类名字
			// 走“整屏图”路径，其余当背景。
			if strings.HasPrefix(op.Name, "fm_") {
				// 立绘宏本身不带槽位与坐标：脚本随后一定会用 0xbc/0xcb
				// 给出完整信息，这里只占住槽 0（x=0、y=0、scale=1），
				// 避免出现“先设了却画到屏幕外”的中间帧。
				//
				// fm_A01_*/B*/C*/D*/E*/F* 是事件 CG（整屏），Z01/Z02 是立绘。
				// 事件 CG 也要记进鉴赏解锁集，否则玩家通关后図鑑仍是空的。
				if isEventCG(op.Name) {
					s.stage.SetCG(op.Name)
					s.unlockCG(op.Name)
					// H 场景脚本里出现事件 CG 即视为"这段回想已看"：
					// 原版把解锁位写进全局存档，MEMORY（シーン回想）页据此
					// 决定格子是否可点。以前只在 op2/0xc8（整屏 CG）里解锁，
					// 本作的 H 场景全部用 op2/0x00 + fm_B/A 宏，于是通关后
					// 回想页仍是全 NO DATA。
					if current := s.vm.Current(); current != nil {
						s.unlockScene(current.Name)
					}
				} else {
					s.stage.SetChar(0, op.Name, 0, 0, 1, false)
				}
			} else if isTitleGraphic(op.Name) {
				// 标题图必须先判：isScreenGraphic 的 sys_* 前缀会把
				// sys_title1..9 也命中。若先走界面分支，标题会变成 CG，
				// 还会被误记进鉴赏解锁集，而 titleBase 永远为空。
				s.stage.SetBackground(op.Name)
				s.stage.SetCG("")
			} else if isScreenGraphic(op.Name) {
				s.stage.SetCG(op.Name)
				s.unlockCG(op.Name)
				// 名字输入画面：原版把 sys_name_change 当整屏图贴上去之后
				// 立刻弹系统对话框。这里同样在这一刻进入姓名输入态。
				if strings.EqualFold(op.Name, "sys_name_change") {
					s.beginNameEntry()
				}
			} else {
				s.stage.SetBackground(op.Name)
				s.stage.SetCG("")
			}
		case 1:
			s.stage.ClearChars()
		case 2:
			// 脚本给的是“相对屏幕中心的偏移”，直接交给 stage 换算，
			// 不要在这里加 frameHeight/2：stage 的公式已经带了中心线。
			s.stage.SetChar(op.Slot, op.Name, op.X, op.Y, op.Scale, op.XFit)
		case 3:
			s.stage.SetCG(op.Name)
			s.unlockCG(op.Name)
			// 事件 CG 出现即解锁当前脚本对应的场景回想（原版把"这一段剧情放过"
			// 记进全局存档）。以前只有 CG 集被置位、场景集永远为空，
			// MEMORY（シーン回想）页永远是 NO DATA。
			if current := s.vm.Current(); current != nil {
				s.unlockScene(current.Name)
			}
		case 4:
			// 颜色淡入：记录成覆盖色，实际透明度由时长驱动，这里先给 0。
			s.stage.Fade(op.Color, 0)
		case 5:
			s.stage.SetFilter(op.Name)
		case 13:
			// 旧世代（MAIMIKO）的多部件立绘：0x50/51 给出一组部件名，
			// stage 按各部件 GRD 的虚拟屏幕坐标拼合。
			s.stage.SetCharParts(0, op.Names, 0, 0, 1)
		case 14:
			// 0x46 单独载入的立绘部件：原引擎先缓存，等 0x50/51 再组装。
			// 这里不做任何事，保留命令语义但不产生中间帧。
		case 6, 10:
			// 情欲导航与未知命令：只记日志，不改变画面。
		}
	}
	for _, ev := range s.vm.DrainAudio() {
		s.enqueueAudio(ev)
	}
	if speaker := s.vm.Speaker(); speaker != "" || s.vm.Text() != "" {
		text := s.vm.Text()
		// 稳定已读键（脚本名#记录号）；即使同一句在选项/自动播放的
		// 多次 absorb 里重复读取也保持不变。
		key := s.vm.TextKey()
		// 换句才重置逐字进度与已读标记：同一句在选项/自动播放的多次 absorb 里
		// 会反复读到，每次都重置会让正文永远停在第一个字；每次都重读
		// IsRead 则会在"刚标记已读"之后把同一句判成已读（整屏文字变黄）。
		if text != s.text || speaker != s.speaker || key != s.lastTextKey {
			s.lastTextKey = key
			s.revealedText = ""
			s.revealAt = time.Time{}
			s.revealRunes = 0
			s.revealDone = false
			// 原版"未読"指的是"这句在显示之前没读过"。判定必须在 MarkRead 之前，
			// 而且只在换句时做一次。优先用 script#record 的稳定键；旧版
			// kizuna-readmarks.txt 里还是 speaker/text 指纹，作为兼容回退。
			s.lastMessageWasRead = s.vm.IsReadKey(key)
			s.messageUnread = !s.lastMessageWasRead
			if s.step == core.StepAwaitInput {
				s.pushBacklog(speaker, text)
			}
		}
		s.speaker = speaker
		s.text = text
		// 语音资源名要单独记：工具条的 VOICE 按钮重播当前句用它，
		// 而 VM 的音频已经在本步 drain 掉了。
		s.voice = s.vm.Voice()
		s.messageVisible = s.step == core.StepAwaitInput || s.step == core.StepAwaitChoice
		if s.step == core.StepAwaitInput && !s.lastMessageWasRead {
			s.vm.MarkReadKey(key)
			// 同步进全局已读表：下次开新游戏/二周目，SKIP 才能越过这句。
			s.markReadKey(key)
		}
	} else if s.step != core.StepAwaitInput {
		s.messageVisible = false
	}
	if s.vm.Step() == vm.StepAwaitChoice {
		s.applyChoices(s.vm.Choices())
	} else {
		s.choices = nil
	}
	if title := s.vm.Title(); title != "" {
		s.title = title
	}
	if chapter := s.vm.Chapter(); chapter != "" {
		s.chapter = chapter
	}
	switch req := s.vm.HostRequest(); {
	case req == "title":
		s.requestHost("title")
	case req == "settings":
		s.requestHost("settings")
	case req == "gallery":
		s.requestHost("gallery")
	case req == "name":
		if !s.nameEntryActive() {
			s.beginNameEntry()
			s.nameEntryNoReplay = true
			s.vm.ClearHostRequest()
		}
	case req == "save":
		// 旧世代脚本的存档调用（0xA4）：打开引擎自绘的存读档页。
		// 用 hostRequest 去重，否则每次 pump 都会重复打开同一页。
		if s.hostRequest != "engine:save" {
			s.hostRequest = "engine:save"
			s.openSlotBoard(true)
		}
	case req == "load":
		if s.hostRequest != "engine:load" {
			s.hostRequest = "engine:load"
			s.openSlotBoard(false)
		}
	case req == "exit":
		s.requestHost("exit")
	case strings.HasPrefix(req, "url:"):
		// 官网/帮助链接：宿主按 url: 前缀拦下来交给系统浏览器，
		// 不落到界面动作分支（见 player_screen 的 hostRequest 分派）。
		s.requestHost(req)
	}
	// 脚本定义的界面（鉴赏/立绘/选择/确认）由 VM 收集；这里把它的状态
	// 同步进 session，Compose 与 Pointer 都按它工作。
	s.syncScreen()
	// MEMORY COMPLETE 的 100%/0% 请求：把解锁集全置/全清（原版就是改全局存档）。
	if percent := s.vm.TakePercent(); percent >= 0 {
		s.applyPercent(percent)
		if percent >= 100 {
			s.notice = "CG・回想の達成率を100%にしました"
		} else {
			s.notice = "CG・回想の達成率を0%にしました"
		}
	}
	s.waitMs = uint32(s.vm.WaitMs())
	if s.waitMs > 0 {
		s.waitUntil = time.Now().Add(time.Duration(s.waitMs) * time.Millisecond)
	} else {
		s.waitUntil = time.Time{}
	}
	s.dirty = true
}

// applyChoices 把 VM 选项转成宿主的 Choice 列表。
func (s *Session) applyChoices(items []vm.Choice) {
	s.choices = s.choices[:0]
	for _, item := range items {
		s.choices = append(s.choices, core.Choice{Name: item.Text, Value: int32(len(s.choices))})
	}
}

// isTitleGraphic 判断名字是不是标题画面的整屏背景（title1/title2/title3）。
//
// 与原版一致：这些是"换背景"，不是叠在场景上的 CG。start 脚本会先贴
// title2、再贴 title3，进正篇时由 bg 记录覆盖；把它们当 CG 留在 cg 层，
// 剧情里就会一直看到标题图。
func isTitleGraphic(name string) bool {
	lower := strings.ToLower(name)
	// title* 是旧世代标题图；sys_title* 是新世代标题图（配 _system 的
	// TWB_* 热区）。两者都必须走"换背景"而不是"叠 CG"的路径，否则进正篇
	// 后标题图会一直留在 cg 层。
	return strings.HasPrefix(lower, "title") || strings.HasPrefix(lower, "sys_title")
}

// isTitleScreenBase 判断脚本界面的底图是不是标题页。
//
// 只用于 atTitle 判定：鉴赏页的底图是 menu/cgmode/hsmode，不能在这里命中。
func isTitleScreenBase(lowerBase string) bool {
	return strings.HasPrefix(lowerBase, "title") || strings.HasPrefix(lowerBase, "sys_title")
}

// isScreenGraphic 判断名字是不是整屏界面图（菜单/选择底图）。
func isScreenGraphic(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.HasPrefix(lower, "menu"):
		return true
	case strings.HasPrefix(lower, "cha_select"), strings.HasPrefix(lower, "select"):
		return true
	case strings.HasPrefix(lower, "sys_"):
		return true
	}
	return false
}

// enqueueAudio 把 VM 音频请求物化成宿主事件。
//
// 音量在这里乘进事件（而不是交给宿主），因为设置页的三组滑杆直接改的是
// 引擎侧音量；宿主只按事件里的 volume 混音，两边的口径才一致。
// 「オートモード中のボイス再生」这一项是两档：ウェイト（等语音播完）与
// スキップ（跳过语音）。配置里的 SYS_DEF_AUTO_VOICE_CUT=1 对应"スキップ"，
// 所以 autoVoiceCut=true 且处于 AUTO 时，语音不排进事件队列。
func (s *Session) enqueueAudio(ev vm.Audio) {
	if ev.Kind == 2 && s.autoActive && s.autoVoiceCut {
		return
	}
	switch ev.Kind {
	case 3:
		s.bgm = ""
		s.pending = append(s.pending, core.AudioEvent{Kind: 3, Channel: ev.Channel})
		return
	case 4:
		s.pending = append(s.pending, core.AudioEvent{Kind: 4, Channel: ev.Channel})
		return
	case 5:
		s.pending = append(s.pending, core.AudioEvent{Kind: 5, Channel: ev.Channel})
		return
	}
	if ev.Name == "" {
		return
	}
	raw := s.set.EntryOrEmpty(ev.Name)
	if len(raw) == 0 {
		core.Logf("tmrhiro: 音频 %q 不存在", ev.Name)
		return
	}
	path, err := s.audio.Write(ev.Name, raw)
	if err != nil {
		core.Logf("tmrhiro: 音频 %q 物化失败: %v", ev.Name, err)
		return
	}
	kind := ev.Kind
	if kind > 2 || kind < 0 {
		kind = 1
	}
	volume := 1.0
	switch kind {
	case 0:
		s.bgm = ev.Name
		volume = s.bgmVolume
	case 1:
		volume = s.seVolume
	case 2:
		volume = s.voiceVolume
	}
	if ev.Volume > 0 && ev.Volume < 1 {
		volume *= ev.Volume
	}
	s.pending = append(s.pending, core.AudioEvent{
		Kind: uint32(kind), Path: path, Volume: volume,
		Loop: ev.Loop || kind == 0, Channel: ev.Channel,
	})
}

// pushBacklog 把一句对白记入回想。上限 200 句，避免长周目吃内存。
func (s *Session) pushBacklog(speaker, text string) {
	if text == "" {
		return
	}
	s.backlogSeq++
	name := "backlog"
	if s.vm != nil && s.vm.Current() != nil {
		name = s.vm.Current().Name
	}
	s.backlog = append(s.backlog, core.TextUnit{
		ID:   fmt.Sprintf("%d", s.backlogSeq),
		File: name,
		Text: joinSpeaker(speaker, text),
	})
	if len(s.backlog) > 200 {
		s.backlog = s.backlog[len(s.backlog)-200:]
	}
}

func joinSpeaker(speaker, text string) string {
	if speaker == "" {
		return text
	}
	return speaker + "「" + text + "」"
}

// forceHost 发一个宿主动作，且强制递增序号（用于“同一个按钮可能连点”的场景）。
func (s *Session) forceHost(action string) {
	s.hostRequest = action
	s.hostRequestSerial++
}

// requestHost 记下宿主动作请求（serial 单调递增，宿主据此判断“新请求”）。
func (s *Session) requestHost(action string) {
	if action == "" || action == s.hostRequest {
		return
	}
	s.hostRequest = action
	s.hostRequestSerial++
}

// Compose 合成一帧。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	if s.stage == nil {
		return false, errNotOpen
	}
	buf := unsafe.Slice((*byte)(dst), n)
	if len(buf) < s.frameW*s.frameH*4 {
		return false, fmt.Errorf("tmrhiro: 缓冲不足")
	}
	now := time.Now()
	// 标题底图只在"停在标题菜单"时画。脚本自己开的脚本界面（鉴赏/立绘）
	// 会先把 atTitle 置 false，但 start 脚本的 title2/title3 记录仍在舞台上，
	// 这里再兜一层：界面的 Base 不为空就直接画界面，不画标题。
	// 统一路径：先画场景/标题（都落在同一张舞台画布），再叠界面层。
	// 标题也算"一层画面"，这样从标题打开的读档页/鉴赏页才能叠在它上面。
	// CHARACTER VIEWER 也停在 StepAwaitTitle（脚本 0xe3 之后那条 0x10 是
	// 「戻る」），但不是标题页：走标题分支会让它的四行列表与立绘全部不画。
	if s.atTitle && s.screen == nil && !s.charaViewActive() {
		s.stage.Clear(0, 0, 0, 0xFF)
		s.composeTitle()
		s.refreshThumbPreview(now)
		s.composeOverlay()
		s.stage.BlitTo(buf)
	} else {
		// 舞台（背景/立绘/CG/覆盖色）先画，再叠引擎自绘的界面层。
		//
		// 界面层必须画进帧位图：原版的对话框底图是"白色渐变 + alpha"遮罩，
		// 靠 D3D 的反相混合画成深色（见 stage.InvertImage），Flutter 侧
		// 用普通 alpha 叠加只会得到一整片白。工具条、选项菜单、暂停菜单、
		// 存读档/设置/回想同样都是原版的贴图 + 原版坐标，交给宿主重画会
		// 出现"按钮图是原版、热区是另一套"的错位。
		s.stage.Compose(buf)
		if s.tickReveal(now) {
			s.dirty = true
		}
		s.tickNotice(now)
		s.composeMessageWindow()
		s.composeChoiceMenu()
		s.composeScreen()
		s.composeNameEntry()
		if s.charaViewActive() {
			s.composeCharaView()
		}
		// 界面层（暂停菜单/存读档/设置/回想）之前留一份画面缩略图：
		// 存档界面的缩略图必须是"剧情画面"，不能是存档界面自己。
		s.refreshThumbPreview(now)
		s.composeOverlay()
		// 界面层画在同一张画布上：必须再拷一次，否则宿主只能看到背景。
		s.stage.BlitTo(buf)
	}
	s.textRuns = s.stage.Canvas().TakeRuns()
	return true, nil
}

// ComposeWritesBGRA 返回 false：本引擎内部是 BGRA，交给宿主前必须换位。
//
// 协议约定（见 capi 的 opCompose / frameResponse）：wire 上的像素一律是
// RGBA8888，Dart 侧 FramePainter 用 PixelFormat.rgba8888 解码。stage 用
// bishop.BgraCanvas，内部字节序是 B,G,R,A；声明"已经写好 BGRA"会跳过 capi
// 的 R/B 换位，整帧以 BGRA 直送 rgba8888 解码器 → 红蓝互换（血红的标题
// 变青色、深蓝背景变橙褐）。所有颜色错误的根因就在这里。
func (s *Session) ComposeWritesBGRA() bool { return false }

// composeTitle 把标题底图与悬停高亮画到**舞台画布**上。
//
// 为什么不再用独立画布：标题态同样要叠引擎自绘的界面层（从标题点「任務再開」
// 打开的是读档页、点「データ閲覧」进的是鉴赏页）。若标题画在另一张画布上，
// 界面层就画不到同一块缓冲，最后整帧要么只剩标题（点了 LOAD 没反应）、
// 要么只剩界面（标题消失）。
func (s *Session) composeTitle() {
	canvas := s.stage.Canvas()
	base := s.titleBase
	if base == "" {
		base = "title3"
	}
	if img := s.cache.Get(base); img != nil {
		canvas.Blit(bishopgfx.NewBsgImage(img.Width, img.Height, 0, 0, img.Pixels), 0, 0, 255)
	}
	// 悬停高亮：title3_on 是把**所有**按钮都画成亮色的整屏图，不能整张铺开
	// （那样四个按钮会同时发亮）。原版只取悬停那一块的矩形，盖在底图上。
	if s.hoveredKey != "" {
		hover := s.titleHover
		if hover == "" {
			hover = "title3_on"
		}
		if img := s.cache.Get(hover); img != nil {
			if hotspot := s.titleHotspotByKey(s.hoveredKey); hotspot.W > 0 {
				canvas.BlitRegion(
					bishopgfx.NewBsgImage(img.Width, img.Height, 0, 0, img.Pixels),
					hotspot.X, hotspot.Y, hotspot.W, hotspot.H,
					hotspot.X, hotspot.Y, 255)
			}
		}
	}
}

// TextRuns 返回最近一次 Compose 的文字。
func (s *Session) TextRuns() []core.TextRun {
	if len(s.textRuns) == 0 {
		return nil
	}
	out := make([]core.TextRun, len(s.textRuns))
	copy(out, s.textRuns)
	return out
}

// ---- core 状态/文本 ----

// Text 返回当前停点对白。
func (s *Session) Text() core.TextState {
	aw := uint32(0)
	if s.step == core.StepAwaitInput {
		aw = 1
	}
	return core.TextState{Speaker: s.speaker, Text: s.text, Awaiting: aw}
}

// Choices 返回当前选项。
func (s *Session) Choices() []core.Choice {
	if s.step != core.StepAwaitChoice {
		return nil
	}
	return append([]core.Choice(nil), s.choices...)
}

// Audio 取走本步的音频事件。
func (s *Session) Audio() []core.AudioEvent {
	out := s.pending
	s.pending = nil
	return out
}

// State 返回宿主快照。
func (s *Session) State() core.State {
	// Animating 决定宿主是否要连续合成。停在等点击时也要为真：
	// 对话框的催促图标、逐字显示、悬停高亮都只在“重新合成”时才动，
	// 静止时不合成会让光标图标冻住、点一下才跳一格。
	// 模态界面（设置/存读档/回想/菜单）同样需要悬停反馈，一并算动画。
	animating := s.atTitle || s.messageVisible || s.overlay != overlayNone ||
		s.charaViewActive() || (s.screen != nil && s.pointerScreenOwns())
	pc := uint32(0)
	if s.vm != nil {
		pc = uint32(s.vm.PC())
	}
	return core.State{
		Bgm:                  s.bgm,
		PC:                   pc,
		Animating:            animating,
		WaitMs:               s.waitMs,
		MessageWindowVisible: s.messageVisible,
		// 姓名输入：宿主按 AwaitingName 弹 IME 层。对话框本身由引擎画
		// （EnginePrompt=true），宿主不再叠自己的 NameDialog。
		AwaitingName: s.nameEntryActive(),
		EnginePrompt: s.nameEntryActive(),
		NamePrompt:   "主人公の名前を設定してください。",
		// 对话框由引擎画进帧位图（见 composeMessageWindow）：原版的底图是
		// "白色渐变 + 反相混合"的遮罩，Flutter 用普通 alpha 叠只会得到一片白；
		// 排版（字体、行距、名字位置、工具条）也与宿主完全不同。
		EngineMessageWindow: true,
		MessageUnread:       s.messageUnread,
		CeaseSkip:           s.ceaseSkip,
		SkipUnread:          s.skipUnread,
		AutoWait:            s.autoWait,
		HostRequest:         s.hostRequest,
		HostRequestSerial:   s.hostRequestSerial,
	}
}

// TextList 返回回想。
func (s *Session) TextList() []core.TextUnit {
	return append([]core.TextUnit(nil), s.backlog...)
}

// LastError 返回最近错误。
func (s *Session) LastError() string { return s.lastErr }

// Slots 返回槽位列表（1..100 的正式槽位，不含快存槽）。
func (s *Session) Slots() []core.Slot {
	out := make([]core.Slot, 0, saveSlots)
	for slot := uint32(1); slot <= saveSlots; slot++ {
		snapshot, err := s.store.Load(slot)
		item := core.Slot{Index: slot}
		if err == nil {
			item.Exists = true
			item.Title = snapshot.Title
			item.SavedAt = snapshot.SavedAt
			item.Summary = snapshot.Summary
		}
		out = append(out, item)
	}
	return out
}

// Save 存档。
//
// 槽位 0 是“快存槽”（原版 QSAVE）：id 固定为 900，与 1..100 的正式槽位
// 分开存放，不会被读档页列出，也不会挤掉玩家点过的位置。
func (s *Session) Save(slot uint32, title string) error {
	if s.vm == nil || s.store == nil {
		return errNotOpen
	}
	if s.step == core.StepAwaitChoice {
		return fmt.Errorf("tmrhiro: 选择肢上不能存档")
	}
	if slot == 0 {
		slot = quickSlot
	}
	snap := save.Slot{
		Title:      firstNonEmpty(title, s.title),
		SavedAt:    save.FormatClock(slot, time.Now()),
		Summary:    joinSpeaker(s.speaker, s.text),
		Speaker:    s.speaker,
		Text:       s.text,
		Bgm:        s.bgm,
		Vars:       s.vm.Vars(),
		StringVars: s.vm.StrVars(),
		Seen:       s.vm.Seen(),
	}
	state := s.vm.SnapshotState()
	snap.Script = state.Script
	snap.Index = state.PC
	snap.CallStack = state.CallStack
	chars := s.stage.Chars()
	for i := range chars {
		// 旧世代（MAIMIKO）的槽位只有 Parts、没有 Name；只判 Name 会把
		// 人物从存档缩略图/恢复数据里整个丢掉，读档后立绘不见了。
		if chars[i].Name == "" && len(chars[i].Parts) == 0 {
			continue
		}
		snap.Stage.Chars = append(snap.Stage.Chars, save.CharSlot{
			Name: chars[i].Name, Parts: chars[i].Parts,
			X: chars[i].X, Y: chars[i].Y, Scale: chars[i].Scale, XFit: chars[i].XFit,
		})
	}
	snap.Stage.Background = s.stage.Background()
	snap.Stage.CG = s.stage.CG()
	snap.Stage.FadeColor, snap.Stage.FadeAlpha = s.stage.FadeState()
	if err := s.store.Save(slot, snap); err != nil {
		return err
	}
	// 存档同时也是“进度检查点”：解锁集在这里落盘，玩家读档/重启后
	// 図鑑仍然是他看过的那些。
	s.flushProgress()
	s.flushReadMarks()
	// 缩略图：原版存档界面左侧那张 128x72 的画面缩略图。优先用合成时抓的
	// "界面层之前"的画面；没有时（例如开局第一帧就快存）退回当前画布——
	// 此时画布上就是剧情画面，一样是对的。
	//
	// 不能在存档界面打开后截画布：那样缩略图里是存档界面本身（整片深色），
	// 玩家看到的就是"存档卡片左边的图片全黑"。
	if s.thumbPreviewOK {
		_ = s.store.SaveThumb(slot, s.thumbPreview)
	} else if img := s.stage.Snapshot(); img != nil {
		if thumb, ok := shrinkFrame(img, thumbWidth, thumbHeight); ok {
			_ = s.store.SaveThumb(slot, thumb)
		}
	}
	return nil
}

// Load 读档。
func (s *Session) Load(slot uint32) (core.Step, error) {
	if s.vm == nil || s.store == nil {
		return core.StepFaulted, errNotOpen
	}
	if slot == 0 {
		slot = quickSlot
	}
	snap, err := s.store.Load(slot)
	if err != nil {
		return core.StepFaulted, fmt.Errorf("%w", errNoSlot)
	}
	// 读档后彻底离开标题层与脚本界面：标题底图/悬停图/菜单项若留着，
	// 下一次 Compose 会继续按"标题态"画，玩家会看到读档后的剧情文本
	// 压在标题图上（"点任務再開卡在标题但出现剧情文本"的另一半原因）。
	s.atTitle = false
	s.titleMenu = nil
	s.titleBase = ""
	s.titleHover = ""
	s.hoveredKey = ""
	s.overlay = overlayNone
	s.screen = nil
	s.confirm = nil
	s.stage.SetCG("")
	s.stage.ClearChars()
	s.vm.SetVars(snap.Vars)
	s.vm.SetStrVars(snap.StringVars)
	// 已读集合取"存档里的"与"全局已读表"的并集：槽位存档记的是那一周目
	// 的进度，全局表记的是这台机器上所有读过的句子，两者都该参与跳过判定。
	s.vm.SetSeen(snap.Seen)
	if s.readMarks != nil {
		merged := make([]string, 0, len(s.readMarks))
		for key := range s.readMarks {
			merged = append(merged, key)
		}
		s.vm.AddSeen(merged)
	}
	s.vm.ClearScreen()
	s.screen = nil
	if err := s.vm.Restore(vm.Snapshot{
		Script:    snap.Script,
		PC:        snap.Index,
		CallStack: snap.CallStack,
	}); err != nil {
		s.lastErr = err.Error()
		return core.StepFaulted, err
	}
	s.stage.ClearChars()
	s.stage.SetBackground(snap.Stage.Background)
	s.stage.SetCG(snap.Stage.CG)
	for i, char := range snap.Stage.Chars {
		if len(char.Parts) > 0 {
			s.stage.SetCharParts(i, char.Parts, char.X, char.Y, char.Scale)
		} else {
			s.stage.SetChar(i, char.Name, char.X, char.Y, char.Scale, char.XFit)
		}
	}
	s.stage.Fade(snap.Stage.FadeColor, snap.Stage.FadeAlpha)
	s.speaker = snap.Speaker
	s.text = snap.Text
	s.bgm = snap.Bgm
	s.messageVisible = true
	s.advanceVM()
	return s.pump(commandBudget)
}

// PreviewSlot 返回槽位预览。
func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	if s.store == nil {
		return core.SlotPreview{}, false
	}
	snap, err := s.store.Load(slot)
	if err != nil {
		return core.SlotPreview{}, false
	}
	return core.SlotPreview{
		SavedAt: snap.SavedAt,
		Summary: snap.Summary,
		Speaker: snap.Speaker,
		Text:    snap.Text,
	}, true
}

// AssetSize 返回资源字节数。
func (s *Session) AssetSize(path string) int {
	if s.set == nil {
		return 0
	}
	size := s.set.Size(path)
	if size <= 0 {
		return 0
	}
	if size > 1<<30 {
		return 0
	}
	return int(size)
}

// ReadAsset 把资源字节写到 dst。
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	if s.set == nil || dst == nil || n <= 0 {
		return 0
	}
	raw, err := s.set.Entry(path)
	if err != nil {
		return 0
	}
	return copy(unsafe.Slice((*byte)(dst), n), raw)
}

// ---- 配置/宏/设置 ----

// loadConfigs 读 _system/_var/_charaview 等文本配置。
func (s *Session) loadConfigs() {
	if raw := s.set.EntryOrEmpty("_system"); len(raw) > 0 {
		if ini, err := config.ParseIni(raw); err == nil {
			s.system = ini
			s.ui = config.ParseUI(ini)
		} else {
			core.Logf("tmrhiro: _system 解析失败: %v", err)
		}
	}
	if raw := s.set.EntryOrEmpty("_charaview"); len(raw) > 0 {
		if ini, err := config.ParseIni(raw); err == nil {
			chara := config.ParseCharaView(ini)
			if s.ui == nil {
				s.ui = config.DefaultUI(s.frameW, s.frameH)
			}
			s.ui.Chara = chara
			core.Logf("tmrhiro: 立绘鉴赏器 %d 角色, %d 背景, 列表 (%d,%d)",
				len(chara.Characters), len(chara.BGList), chara.ListX, chara.ListY)
		} else {
			core.Logf("tmrhiro: _charaview 解析失败: %v", err)
		}
	}
	if raw := s.set.EntryOrEmpty("_var"); len(raw) > 0 {
		if list, err := config.ParseList(raw); err == nil {
			s.loadVarTables(list)
		}
	} else if raw := s.set.EntryOrEmpty("var"); len(raw) > 0 {
		// 旧世代（MAIMIKO）的鉴赏名字表叫 var，且不是长度前缀文本，
		// 而是普通的 Shift-JIS 文本行（[CG]/[HSC] 两节）。
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r", ""), "\n")
		s.loadVarTables(lines)
	}
	// _vulgarword 是“淫語”词表：设置里「卑語台詞時に色を変更する」打开时，
	// 正文里出现这些词的那一段改用 VULGAR_WORD_COLOR（本作 ff0000）。
	if raw := s.set.EntryOrEmpty("_vulgarword"); len(raw) > 0 {
		if list, err := config.ParseList(raw); err == nil {
			for _, line := range list {
				if word := strings.TrimSpace(line); word != "" {
					s.vulgarWords = append(s.vulgarWords, word)
				}
			}
		}
	}
	if s.system != nil {
		// 默认音量：SYS_DEF_SOUND_VOLUME=65,90,80,80（BGM/SE/Voice/BGS）。
		values := s.system.Ints("SYSTEM", "SYS_DEF_SOUND_VOLUME")
		if len(values) >= 3 {
			s.bgmVolume = clampUnit(float64(values[0]) / 100)
			s.seVolume = clampUnit(float64(values[1]) / 100)
			s.voiceVolume = clampUnit(float64(values[2]) / 100)
		} else {
			s.bgmVolume, s.seVolume, s.voiceVolume = 0.65, 0.9, 0.8
		}
		s.autoSpeed = s.system.Int("SYSTEM", "SYS_DEF_AUTOSPEED", 6)
		s.textSpeed = s.system.Int("SYSTEM", "SYS_DEF_TEXTSPEED", 6)
		// 10 档换算：SYS_DEF_AUTOSPEED 与本作滑杆的 1..10 相同（1 最慢、10 最快）。
		// 宿主把 AutoWait 当成 0..100 的“速度值”（越大越快，见 player_notifier 的
		// _autoDelayMs），所以这里要换算成 0..100：档位 1 → 0，档位 10 → 100。
		// 直接传 1..10 会被宿主当成“几乎最慢”，改滑杆几乎看不出变化。
		s.autoWait = autoWaitFromSpeed(s.autoSpeed)
		// 这五个开关在 _system 里有出厂值（SYS_DEF_*）。不读它们的话，
		// 首次进入游戏的默认状态与设定页画出来的高亮对不上，玩家会以为
		// 设置没生效：SYS_DEF_WINDOW_BASE_DRAW=1 时对话框底图必须画出来，
		// 只读到 0 就只剩文字（“信息框少了阴影”就是这一条）。
		s.windowBaseDraw = s.system.Int("SYSTEM", "SYS_DEF_WINDOW_BASE_DRAW", 1) != 0
		s.effects = s.system.Int("SYSTEM", "SYS_DEF_GRAPHIC", 0) != 0
		s.autoVoiceCut = s.system.Int("SYSTEM", "SYS_DEF_AUTO_VOICE_CUT", 0) != 0
		s.readColorOn = s.system.Int("SYSTEM", "SYS_DEF_READ_TEXT_COLOR", 0) != 0
		s.vulgarWord = s.system.Int("SYSTEM", "SYS_DEF_VULGAR_WORD", 0) != 0
		if v := s.system.Int("SYSTEM", "SYS_DEF_SKIP", 0); v > 0 {
			s.ceaseSkip = true
		}
		if v := s.system.Int("SYSTEM", "SYS_DEF_S_SKIP", 0); v > 0 {
			s.skipUnread = true
		}
	}
}

// loadVarTables 从 _var 里取鉴赏用的名字表。
//
// _var 的分节是 [HCG]（CG 名）、[HSC]（H 场景名），后面可能还有别的段。
// 只是名字列表，直接按序保存；鉴赏页面的格子布局由 op 4 的 0x64 记录给出。
func (s *Session) loadVarTables(list []string) {
	section := ""
	for _, line := range list {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToUpper(strings.Trim(line, "[]"))
			continue
		}
		switch section {
		case "HCG", "CG":
			s.cgList = append(s.cgList, line)
		case "HSC", "SCENE":
			s.sceneList = append(s.sceneList, line)
		}
	}
	core.Logf("tmrhiro: cg 目录 %d 项, 场景 %d 项", len(s.cgList), len(s.sceneList))
}

// importOriginalProgress 读原版全局/普通存档并转成引擎状态。
//
// 只在文件存在时执行；导入后的槽位是普通 kizuna-save JSON，后续
// 读写仍走我们自己的格式。原版文件保持原样，方便玩家继续用 PC 版。
func (s *Session) importOriginalProgress() {
	g, err := origsave.ReadGlobal(s.dir)
	if err == nil && g != nil {
		// 解锁表的顺序就是 _var/var 里的名字顺序（原版按同一次表初始化）。
		for i, name := range s.cgList {
			if g.UnlockedCG(i) {
				s.unlockedCG[name] = true
			}
		}
		for i := range s.sceneList {
			if g.UnlockedScene(i) {
				s.unlockedScene[i] = true
			}
		}
	}
	slots, err := origsave.ScanSlots(s.dir)
	if err != nil {
		return
	}
	for slot, data := range slots {
		if s.store.Exists(slot) || data == nil || data.Script == "" {
			continue
		}
		snap := save.Slot{
			Title:      data.Title,
			SavedAt:    save.FormatClock(slot, data.SavedAt),
			Summary:    data.Title,
			Script:     data.Script,
			Index:      data.Index,
			Bgm:        data.BGM,
			Vars:       data.BanksToTextVars(),
			StringVars: map[string]string{},
		}
		for i := 0; i < len(data.Frames)-1; i++ {
			snap.CallStack = append(snap.CallStack, fmt.Sprintf("%s:%d", data.Frames[i].Script, data.Frames[i].Record))
		}
		for i := 0; i < 12; i++ {
			name := origsave.CharName(data.Chars[i][:])
			if name == "" {
				continue
			}
			if i == 11 {
				if strings.HasPrefix(strings.ToUpper(name), "AC") || strings.HasPrefix(strings.ToUpper(name), "CG") {
					snap.Stage.CG = name
				} else {
					snap.Stage.Background = name
				}
				continue
			}
			if i >= 4 {
				continue
			}
			x := float32(0)
			y := float32(0)
			scale := float32(1)
			if len(data.Chars[i]) >= 0x3C {
				x = math.Float32frombits(binary.LittleEndian.Uint32(data.Chars[i][0x24:0x28]))
				y = math.Float32frombits(binary.LittleEndian.Uint32(data.Chars[i][0x28:0x2C]))
				scale = math.Float32frombits(binary.LittleEndian.Uint32(data.Chars[i][0x38:0x3C]))
			}
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				x = 0
			}
			if math.IsNaN(float64(y)) || math.IsInf(float64(y), 0) {
				y = 0
			}
			if scale <= 0 || math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
				scale = 1
			}
			snap.Stage.Chars = append(snap.Stage.Chars, save.CharSlot{Name: name, X: int(x), Y: int(y), Scale: float64(scale)})
		}
		if err := s.store.Save(slot, snap); err != nil {
			core.Logf("tmrhiro: 导入原版槽 %d 失败: %v", slot, err)
		}
	}
}

// loadMacros 读 _filemacro / _charafilemacro。
func (s *Session) loadMacros() {
	if raw := s.set.EntryOrEmpty("_filemacro"); len(raw) > 0 {
		if table, err := config.ParseMacro(raw); err == nil {
			s.macros = table
		}
	}
	if raw := s.set.EntryOrEmpty("_charafilemacro"); len(raw) > 0 {
		if table, err := config.ParseMacro(raw); err == nil {
			s.charas = table
		}
	}
	merged := make(map[string][]string, len(s.macros)+len(s.charas))
	for k, v := range s.macros {
		merged[k] = v
	}
	for k, v := range s.charas {
		merged[k] = v
	}
	s.stage.SetMacroTable(merged)
	core.Logf("tmrhiro: 宏表 %d 项", len(merged))
}

// loadSettings 读玩家设置（音量/速度/跳过策略）。
func (s *Session) loadSettings() {
	raw, err := os.ReadFile(s.settingsPath)
	if err != nil {
		return
	}
	var stored struct {
		Bgm        float64 `json:"bgm"`
		Se         float64 `json:"se"`
		Voice      float64 `json:"voice"`
		AutoSpeed  int     `json:"auto_speed"`
		TextSpeed  int     `json:"text_speed"`
		SkipUnread bool    `json:"skip_unread"`
		CeaseSkip  bool    `json:"cease_skip"`
		// 设置界面的其余开关：画面效果、AUTO 时语音截断、已读色、淫语着色、
		// 对话框底图，以及设备类选项的档位（system_choices）。
		Effects        bool           `json:"effects"`
		AutoVoiceCut   bool           `json:"auto_voice_cut"`
		ReadColorOn    bool           `json:"read_color_on"`
		VulgarWord     bool           `json:"vulgar_word"`
		WindowBaseDraw bool           `json:"window_base_draw"`
		SystemChoices  map[string]int `json:"system_choices"`
		// 解锁集（CG 名 / 场景下标），与设置共用一份文件。
		UnlockedCG    []string `json:"unlocked_cg"`
		UnlockedScene []int    `json:"unlocked_scene"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return
	}
	if stored.Bgm > 0 {
		s.bgmVolume = clampUnit(stored.Bgm)
	}
	if stored.Se > 0 {
		s.seVolume = clampUnit(stored.Se)
	}
	if stored.Voice > 0 {
		s.voiceVolume = clampUnit(stored.Voice)
	}
	if stored.AutoSpeed > 0 {
		s.autoSpeed = stored.AutoSpeed
	}
	if stored.TextSpeed > 0 {
		s.textSpeed = stored.TextSpeed
	}
	s.skipUnread = stored.SkipUnread
	s.ceaseSkip = stored.CeaseSkip
	s.effects = stored.Effects
	s.autoVoiceCut = stored.AutoVoiceCut
	s.readColorOn = stored.ReadColorOn
	s.vulgarWord = stored.VulgarWord
	s.windowBaseDraw = stored.WindowBaseDraw
	if stored.SystemChoices != nil {
		s.systemChoices = stored.SystemChoices
	}
	// 解锁集（MEMORY COMPLETE 与剧情里实际出现的 CG/场景）。
	// 原版把它写在全局存档里，这里与设置共用一份 JSON。
	for _, name := range stored.UnlockedCG {
		if name != "" {
			s.unlockedCG[name] = true
		}
	}
	for _, index := range stored.UnlockedScene {
		if index >= 0 && index < len(s.sceneList) {
			s.unlockedScene[index] = true
		}
	}
	s.autoWait = autoWaitFromSpeed(s.autoSpeed)
}

// loadReadMarks 读全局已读表并装进 VM。
//
// 文件格式是"一行一个指纹"（speaker + NUL + 正文）。选择这种格式而不是
// JSON：一张表在一个周目里会涨到上万条，JSON 的转义与括号会让文件翻倍，
// 而且这里只需要"读回来时一行一条"。
func (s *Session) loadReadMarks() {
	s.readMarks = make(map[string]bool)
	raw, err := os.ReadFile(s.readMarksPath)
	if err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSuffix(line, "\r")
			if line != "" {
				s.readMarks[line] = true
			}
		}
	}
	if s.vm != nil && len(s.readMarks) > 0 {
		keys := make([]string, 0, len(s.readMarks))
		for key := range s.readMarks {
			keys = append(keys, key)
		}
		s.vm.AddSeen(keys)
	}
	core.Logf("tmrhiro: 已读表 %d 条", len(s.readMarks))
}

// saveReadMarks 写全局已读表。
func (s *Session) saveReadMarks() {
	if s.readMarksPath == "" || s.readMarks == nil {
		return
	}
	keys := make([]string, 0, len(s.readMarks))
	for key := range s.readMarks {
		if key != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	_ = core.AtomicWrite(s.readMarksPath, []byte(strings.Join(keys, "\n")))
}

// markRead 记一句"已读"并入库。
//
// 与 VM 的 MarkRead 分开：VM 只管本会话的跳过判定，这里负责原版那张
// **跨存档、跨周目**的已读表。写盘节流 5 秒（一句一次全表重写太重），
// Close/Save 会强制刷一次。
func (s *Session) markRead(speaker, text string) {
	s.markReadKey(speaker + "\x00" + text)
}

// markReadKey 用稳定键（脚本名#记录号）写全局已读表。
func (s *Session) markReadKey(key string) {
	if s.readMarks == nil {
		s.readMarks = make(map[string]bool)
	}
	if key == "" {
		return
	}
	if s.readMarks[key] {
		return
	}
	s.readMarks[key] = true
	s.readMarksDirty = true
	now := time.Now()
	if now.Sub(s.readMarksAt) < 5*time.Second {
		return
	}
	s.readMarksAt = now
	s.readMarksDirty = false
	s.saveReadMarks()
}

// flushReadMarks 强制把已读表写盘（Close/Save/回标题时调用）。
func (s *Session) flushReadMarks() {
	if !s.readMarksDirty {
		return
	}
	s.readMarksDirty = false
	s.readMarksAt = time.Now()
	s.saveReadMarks()
}

// settingsSnapshot 返回玩家设置的 JSON 快照（音量/速度/开关/界面档位）。
//
// 单独抽出来是为了让 saveProgress（写 CG/场景解锁集）能"读旧文件 → 合并
// 本进程的设置 → 整体写回"，不至于把玩家的音量/开关覆盖成默认值。
func (s *Session) settingsSnapshot() map[string]any {
	return map[string]any{
		"bgm":              s.bgmVolume,
		"se":               s.seVolume,
		"voice":            s.voiceVolume,
		"auto_speed":       s.autoSpeed,
		"text_speed":       s.textSpeed,
		"skip_unread":      s.skipUnread,
		"cease_skip":       s.ceaseSkip,
		"effects":          s.effects,
		"auto_voice_cut":   s.autoVoiceCut,
		"read_color_on":    s.readColorOn,
		"vulgar_word":      s.vulgarWord,
		"window_base_draw": s.windowBaseDraw,
		"system_choices":   s.systemChoices,
		// 解锁集也放在同一份文件里（原版把解锁位写进全局存档，
		// 这里没有全局存档，就与设置共用一份 JSON）。
		"unlocked_cg":    s.unlockedCGNames(),
		"unlocked_scene": s.unlockedSceneIndexes(),
	}
}

// unlockedCGNames 返回已解锁的 CG 名（按字母序，便于比对）。
func (s *Session) unlockedCGNames() []string {
	out := make([]string, 0, len(s.unlockedCG))
	for name, on := range s.unlockedCG {
		if on {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// unlockedSceneIndexes 返回已解锁的场景下标（升序）。
func (s *Session) unlockedSceneIndexes() []int {
	out := make([]int, 0, len(s.unlockedScene))
	for index, on := range s.unlockedScene {
		if on {
			out = append(out, index)
		}
	}
	sort.Ints(out)
	return out
}

// saveSettings 写玩家设置。
func (s *Session) saveSettings() {
	raw, err := json.MarshalIndent(s.settingsSnapshot(), "", "  ")
	if err != nil {
		return
	}
	_ = core.AtomicWrite(s.settingsPath, raw)
}

// SetOption 处理宿主设置项。
//
// key 与宿主协议（KzOption）一致：
//   - 0 showMessageFrame：本作所有界面都由引擎画，忽略；
//   - 1 skipOverlay：宿主的 SKIP 状态（只加速逐字显示，不改设置里的开关）；
//   - 2 autoMode：宿主处于自动播放（只影响逐字速度与确定图标）。
//
// 这三项都不落盘：它们是“本次游玩的临时状态”，把 SKIP 写进设置会让
// 下次启动就带着跳过。配置只由设置页写。
func (s *Session) SetOption(key uint32, value bool) {
	switch key {
	case 0:
		// showMessageFrame：本品牌所有界面都由引擎画，宿主这个开关没有意义。
		return
	case 1:
		// skipOverlay：宿主的 SKIP 状态。它同时影响两项行为：
		//   - 逐字显示加速（tickReveal 读 skipUnread）；
		//   - “未読文章もスキップする”关掉时遇到未读句要停。
		// 原版设置里 S_SKIP 是“跳过时是否连未读也跳”，与宿主 SKIP 状态是
		// 两件事，不能写进同一个字段：以前这里直接覆盖 skipUnread，
		// 玩家一开 SKIP 就把设置页的开关也改掉了。
		s.hostSkip = value
		return
	case 2:
		// AUTO 状态：宿主是推进方，引擎只需要镜像（逐字速度与确定图标受它影响）。
		s.autoActive = value
		return
	}
}

// ---- 标题菜单 ----

// buildTitleMenu 从 AGRD 的 title3（底图）与 _system 的 TWB_* 生成菜单项。
//
// 本作的标题按钮不是独立图片，而是 title3 底图里已经画好的四行文字
// （任务开始/任務再開/データ閲覧/終了）与一行“公式サイトへ”。热区来自
// start 脚本的 op1/0x32：
//
//	<u16 x1> <u16 y1> <u16 w?> <u16 h?> <name>
//
// 这里按“名字 → 标签”建表，坐标按 1280x720 的固定布局给（脚本里的热区
// 用的是 480x270 的参考系，乘以 2.667 才是 1280x720）。
func (s *Session) buildTitleMenu() {
	s.titleMenu = nil
	if s.vm == nil {
		return
	}
	base, hover := s.vm.TitleBase()
	s.titleBase, s.titleHover = base, hover
	// 按钮热区是脚本给的（`start` 的 0x23 记录）；标签名（START/LOAD/…）
	// 就是点击后要跳到的标签。坐标已经是 1280x720 引擎坐标系，直接用。
	// 按钮标签来自脚本的 0x23 记录；热区取自"标题图上真实画出的高亮块"。
	// 优先用 screen.Buttons（VM 会把 0x23 收进界面），退回 titleButtons。
	buttons := s.vm.ScreenButtons()
	if len(buttons) == 0 {
		for _, button := range s.vm.TitleButtons() {
			buttons = append(buttons, vm.ScreenItem{Kind: vm.ScreenItemButton, Label: button.Label,
				X: button.X, Y: button.Y, W: button.W, H: button.H})
		}
	}
	for index, button := range buttons {
		hot := s.titleHotspot(index, vm.TitleButton{Label: button.Label, X: button.X, Y: button.Y, W: button.W, H: button.H})
		enabled := !isLoadKey(button.Label) || s.hasSave()
		s.titleMenu = append(s.titleMenu, core.TitleMenuItem{
			Key: button.Label, Label: s.titleLabel(button.Label),
			X: int32(hot.X), Y: int32(hot.Y),
			Width: uint32(hot.W), Height: uint32(hot.H),
			Enabled: enabled,
		})
	}
}

// titleHotspots 是标题四行文字与「公式サイトへ」的命中矩形。
//
// 实测来源：把 AGRD 的 title3 与 title3_on 逐像素比对，差异区域就是原版
// 画在标题图上的高亮块（本作 1280x720）：
//
//	START      988..1279 x 342..394
//	LOAD       988..1279 x 402..454
//	OMAKE      988..1279 x 462..514
//	END        988..1279 x 522..574
//	HOME_PAGE   56..350  x 640..695
//
// 这些数字写死是刻意的：标题图是固定素材，逐帧比对 3.7MB 两张全屏图会
// 让每次进标题多花几十毫秒，而结果永远不变。
var titleHotspots = []config.Rect{
	{X: 988, Y: 342, W: 292, H: 53},
	{X: 988, Y: 402, W: 292, H: 53},
	{X: 988, Y: 462, W: 292, H: 53},
	{X: 988, Y: 522, W: 292, H: 53},
	{X: 56, Y: 640, W: 295, H: 56},
}

// titleHotspotByKey 按标签取标题按钮的矩形（悬停高亮用）。
func (s *Session) titleHotspotByKey(key string) config.Rect {
	for _, item := range s.titleMenu {
		if item.Key != key {
			continue
		}
		// 命中矩形来自当前作品的 start 脚本（0x32/0x25/0x23），不能再套
		// 某一部作品的像素表：五部作品的标题按钮位置完全不同，套错时
		// 高亮会盖到别的按钮上。
		return config.Rect{X: int(item.X), Y: int(item.Y), W: int(item.Width), H: int(item.Height)}
	}
	return config.Rect{}
}

// titleHotspot 取第 index 个按钮的命中矩形。
//
// **命中**以脚本 0x23 给的为准（那是原版点击判定用的矩形，例如 START 是
// 973..1280 x 342..395）；实测像素表（988..1279）只用来裁 title3_on 的
// 高亮块，两者差约 15px，混用会让“看着按到边缘却没反应”。
func (s *Session) titleHotspot(index int, button vm.TitleButton) config.Rect {
	if button.W > 0 && button.H > 0 {
		return config.Rect{X: button.X, Y: button.Y, W: button.W, H: button.H}
	}
	if index >= 0 && index < len(titleHotspots) {
		return titleHotspots[index]
	}
	return config.Rect{}
}

// titleLabel 把脚本里的标签名翻成界面文字。
//
// 标题底图（title3）上已经画好了“任務開始／任務再開／データ閲覧／終了”
// 这些字，宿主不需要再画一遍；这里给的是无障碍/键盘导航用的文本。
func (s *Session) titleLabel(label string) string {
	switch strings.ToUpper(label) {
	case "START", "GAMESTART":
		return "任務開始"
	case "LOAD", "DATALOAD":
		return "任務再開"
	case "OMAKE", "EXTRA":
		return "データ閲覧"
	case "END", "GAMEEND":
		return "終了"
	case "HOME_PAGE":
		return "公式サイトへ"
	case "SYSTEM":
		return "システム"
	case "NAME":
		return "名前変更"
	}
	return label
}

// isStartKey 判断标题项是否进入正篇。TMR-Hiro 旧世代把开始写作
// GAMESTART，新世代写作 START；宿主传进来的 key 必须两种都认。
func isStartKey(key string) bool {
	switch strings.ToUpper(key) {
	case "START", "GAMESTART", "OP", "OPEN":
		return true
	}
	return false
}

// isLoadKey 判断标题项是否是“继续游戏”，用于决定按钮是否可用。
func isLoadKey(key string) bool {
	switch strings.ToUpper(key) {
	case "LOAD", "DATALOAD":
		return true
	}
	return false
}

func (s *Session) hasSave() bool {
	if s.store == nil {
		return false
	}
	return len(s.store.Existing()) > 0
}

// hitTitle 返回命中的菜单项 key。
func (s *Session) hitTitle(x, y int32) (string, bool) {
	for _, item := range s.titleMenu {
		if !item.Enabled {
			continue
		}
		if x >= item.X && x < item.X+int32(item.Width) && y >= item.Y && y < item.Y+int32(item.Height) {
			return item.Key, true
		}
	}
	return "", false
}

// TitleMenu 返回主界面菜单项。
func (s *Session) TitleMenu() []core.TitleMenuItem {
	// 标题上打开读档页时菜单必须暂时隐藏：宿主会把 titleMenu 画成一层
	// 透明的可点区域，盖在引擎自绘的读档页上，点击就落不到格子。
	if !s.atTitle || s.overlay != overlayNone {
		return nil
	}
	return append([]core.TitleMenuItem(nil), s.titleMenu...)
}

// SelectTitleItem 处理标题点击。
func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	// 标题按钮/脚本界面按钮共用这一个入口；只有后者会带界面（screen），
	// 前者的 key 是 START/LOAD/OMAKE/END/HOME_PAGE。
	//
	// 关键区别：LOAD 在标题上是"打开读档页"，在脚本界面里（鉴赏的 MEMORY /
	// CG 格子）是"跳到那个页面"。以前不区分，脚本界面的每一格都被当成
	// 标题的 LOAD 处理 → 点了没反应（玩家看到的就是 CHARACTER VIEWER、
	// MEMORY COMPLETE 点不动）。
	if s.screen != nil && !s.atTitle {
		if step, _, err := s.jumpScreenLabel(key); err == nil {
			return step, nil
		}
	}
	// 清空上一次的宿主动作：标题按钮可能连点，宿主靠 serial 去重，
	// 旧值留着会让“OMAKE 打开鉴赏”被误读成“仍然要打开存档列表”。
	s.hostRequest = ""
	switch strings.ToUpper(key) {
	case "START", "GAMESTART", "OP":
		// 进正篇：不是“脚本内跳转”，而是从 start 脚本重新起跑到 START 标签，
		// 这样品牌页/警告页/标题的初始化（姓名表、章节号）都会按原版顺序发生。
		//
		// 旧世代（MAIMIKO）的 START 标签可能叫 GAMESTART/OPEN；startGame
		// 找不到时会退回脚本自身的标题项跳转，不会把整个引擎判成故障。
		if step, err, ok := s.startGameAt(key); ok {
			return step, err
		}
	case "LOAD", "DATALOAD":
		// 读档界面由引擎自绘（sys_load_base + sys_load_button，与 SAVE 同一套
		// 布局）：原版的读档页就是游戏画面的一部分，交给 Flutter 会丢掉
		// 缩略图、日期与页签。
		s.openSlotBoard(false)
		return s.step, nil
	case "END", "GAMEEND", "QUIT":
		// 原版的「終了」是弹确认框再退出（不是直接关窗口）。
		s.overlay = overlayConfirm
		s.confirm = &confirmState{prompt: "ゲームを終了しますか？", action: "exit"}
		return s.step, nil
	case "SYSTEM":
		// 标题的「システム」是环境设置，不是暂停菜单。新世代有 _system
		// 布局，直接开原版设置页；旧世代（MAIMIKO）用 sys_system01/02
		// 的整屏图，也由引擎自绘，不能再甩给宿主（否则标题上点 SYSTEM
		// 要么路由失败、要么跳到一个完全不像原版的 Flutter 页面）。
		s.openConfig()
		return s.step, nil
	case "HOME_PAGE", "HOME":
		// 公式サイトへ：交给系统浏览器（宿主的 url: 分派）。
		url := "https://lune-soft.jp/game/20683"
		if s.system != nil {
			if link := s.system.Get("GAMESYSTEM", "HP_ADDRESS"); link != "" {
				url = "https://" + link
			}
		}
		s.requestHost("url:" + url)
		return s.step, nil
	}
	// 其余（START/OMAKE/…）都是脚本内跳转：交给 VM 按标签继续执行。
	// `start` 的 OMAKE 会先调 view 脚本（0x0040/0x0064 里发 gallery 请求），
	// 再回到标题——所以这里不能假设“离开标题”，要看跳转后的实际停点。
	//
	// OMAKE 的目标是鉴赏页：脚本侧只是切到 view 脚本并等输入，宿主收到
	// gallery 后自己打开鉴赏列表。为避免把玩家留在半截谐调的画面里，
	// VM 停在 AwaitInput 时我们仍然回标题态（菜单还在），
	// 画面由 view 脚本的合成结果提供。
	step := s.vm.TitleSelect(key)
	s.absorb()
	s.step = s.mapStep(step)
	if s.step == core.StepAwaitTitle || s.step == core.StepAwaitSelect {
		// 脚本自己开的界面（鉴赏/立绘）接管画面：由 settleTitleState 判断
		// 它到底是标题页还是别的界面（标题页要继续画标题层，其余都不能）。
		s.settleTitleState()
		// 界面底图与悬停图预取，避免第一次合成卡住一帧。
		if s.screen != nil {
			if s.screen.Base != "" {
				s.cache.Get(s.screen.Base)
			}
			if s.screen.BaseOn != "" {
				s.cache.Get(s.screen.BaseOn)
			}
		}
		return s.step, nil
	}
	s.atTitle = false
	s.titleMenu = nil
	return s.step, nil
}

// rightClick 打开暂停菜单（原版右键/ESC = 屏幕顶端那排「セーブ / ロード /
// システム / タイトル画面 / ゲーム終了 / 回想終了」）。
//
// 菜单由引擎自绘（sys_window_menu 底图 + sys_window_button 按钮），因为
// 原版的菜单是整个流程的中枢：存读档、设置、回标题、退出游戏都从这里进。
// 交给 Flutter 等于把玩家踢出引擎自己的状态机。
func (s *Session) rightClick() (core.Step, error) {
	if s.atTitle || s.step == core.StepAwaitChoice {
		return s.step, nil
	}
	s.openMenu()
	return s.step, nil
}

// openMenuAndReturn 是 openMenu 的 (Step, error) 包装（Pointer 用）。
func (s *Session) openMenuAndReturn() (core.Step, error) {
	s.openMenu()
	return s.step, nil
}

// Hover 记录悬停项（标题层据此切 title3_on）。
//
// 宿主每帧都会发 hover（甚至连点期间也会排队），所以这里只改一个字段、
// 不触发合成：标题图的换帧由下一次 OpFrame 的 Compose 自然带出，
// 否则每次鼠标移动都要重画一整张 1280x720 的底图。
// Hover 记录悬停项（标题层据此切 title3_on / 暂停菜单据此换高亮帧）。
//
// 两条来源：标题页的按钮热区（START/LOAD/OMAKE/END），以及画面顶端那条
// 48px 的菜单带（原版鼠标移到屏幕最上方就会浮出「セーブ / ロード / …」）。
// 以前只有标题热区，暂停菜单只能靠右键/ESC 打开，触屏玩家永远看不到 MENU。
func (s *Session) Hover(x, y int32) {
	if s.atTitle {
		if key, ok := s.hitTitle(x, y); ok {
			s.hoveredKey = key
			// composeScreen 用 screenHover 来裁 BaseOn 高亮；标题热区
			// 与 screen.Buttons 顺序一致，这里把下标同步过去，否则
			// 鼠标/触屏在标题上永远看不到高亮帧。
			s.screenHover = -1
			buttons := s.vm.ScreenButtons()
			for i, button := range buttons {
				if button.Label == key {
					s.screenHover = i
					break
				}
			}
			return
		}
		s.hoveredKey = ""
		s.screenHover = -1
		return
	}
	// 剧情里：指针停在顶栏就展开暂停菜单（与右键等价的原版入口）。
	if s.overlay == overlayNone && s.step != core.StepAwaitChoice && y >= 0 && y < 48 {
		s.openMenu()
		s.overlayHover = s.hitMenuButton(int(x), int(y))
		return
	}
	if s.overlay == overlayMenu {
		s.overlayHover = s.hitMenuButton(int(x), int(y))
	}
}

// hitMenuButton 返回暂停菜单命中的按钮下标（-1 表示没有）。
func (s *Session) hitMenuButton(x, y int) int {
	if s.ui == nil {
		return -1
	}
	for index, button := range s.ui.Menu.Buttons {
		if !button.Enabled {
			continue
		}
		rect := config.Rect{X: button.X, Y: button.Y, W: button.W, H: button.H}
		if rect.Contains(x, y) {
			return index
		}
	}
	return -1
}

// ---- 小工具 ----

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// autoWaitFromSpeed 把 SYS_DEF_AUTOSPEED 的 10 档换算成宿主的 AutoWait 值。
//
// 宿主的 AutoWait 是 0..100 的“速度值”（越大越快，见 player_notifier 的
// _autoDelayMs）。直接传 1..10 会被当成“几乎最慢”，拖滑杆几乎看不出变化。
func autoWaitFromSpeed(speed int) int {
	if speed <= 1 {
		return 0
	}
	if speed > 10 {
		speed = 10
	}
	return (speed - 1) * 100 / 9
}

// autoDelay 把 SYS_DEF_AUTOSPEED（0..10，越大越快）换算成毫秒。
//
// 原版设置页把 10 档画成一条滑杆；换算公式取“1 档 2400ms、10 档 300ms”
// 的线性插值，与 bishop 的 AutoWait 口径一致，宿主不需要再维护第二个公式。
func autoDelay(speed int) int {
	if speed <= 0 {
		speed = 1
	}
	if speed > 10 {
		speed = 10
	}
	return 2400 - (speed-1)*(2100/9)
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, "kizuna-write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

var _ = sort.Strings

// DebugStage 是诊断用：返回舞台层的一句话状态（引擎日志/单测用）。
func (s *Session) DebugStage() string {
	if s.stage == nil {
		return "no stage"
	}
	return fmt.Sprintf("atTitle=%v screen=%v overlay=%v %s", s.atTitle, s.screen != nil, s.overlay, s.stage.Describe())
}

// DebugScreen 是诊断用：返回当前脚本界面的概况（日志/单测用）。
func (s *Session) DebugScreen() string {
	if s.screen == nil {
		return "no screen"
	}
	return fmt.Sprintf("base=%q on=%q graphic=%+v buttons=%d items=%d default=%q percent=%d",
		s.screen.Base, s.screen.BaseOn, s.screen.Graphic, len(s.screen.Buttons), len(s.screen.Items), s.screen.Default, s.screen.Percent)
}

// pointerScreenOwns 报告当前脚本界面是否由引擎自己处理点击。
//
// 标题页同样以 0x82…0x10 定义，但它的按钮必须在标题层/标题菜单那边处理
// （宿主画标题层、点击回 SelectTitleItem）。用"有没有网格单元"区分：
// 鉴赏/立绘/确认框都有 0x64 收进来的单元，标题没有。
func (s *Session) pointerScreenOwns() bool {
	if s.screen == nil {
		return false
	}
	// 标题页本身不带网格单元，但它的底图是 title*，仍归标题层处理。
	// 反过来，鉴赏/立绘/确认框里的"按钮页"（EXTRA MENU、PERCENT100）底图是
	// menu/menu100，必须由引擎吃点击——以前这里用 atTitle 兜底，而
	// settleTitleState 在 EXTRA MENU 上把 atTitle 置成了 false 之前，
	// 点击会被标题分支吞掉，于是"データ閲覧点击没反应"。
	base := strings.ToLower(s.screen.Base)
	if isTitleScreenBase(base) {
		return false
	}
	// 鉴赏/立绘/确认框都有网格单元或 0xc3 的四张图；菜单类页面只有 0x23
	// 按钮（底图来自 0x92），同样归引擎处理（标题页的底图是 title*，
	// 且 atTitle 已经把它排除在外）。
	//
	// CHARACTER SELECT（op1/0xb2 + 0x43）的底图不在 screen.Base，而在
	// screen.Chara.Base；只看 Base 会让整张卡片界面没人吃点击，点角色
	// 等于点画面推进剧情（“出现 CHARACTER SELECT 后就走不下去了”）。
	if s.screen.Chara.Base != "" && len(s.screen.Buttons) > 0 {
		return true
	}
	// 衬底是 cha_select_base（0x92 也可能给出），同样归引擎。
	charaBase := strings.ToLower(s.screen.Chara.Base)
	if strings.HasPrefix(charaBase, "cha_select") {
		return true
	}
	// 任何非标题页、带按钮的脚本界面都必须由引擎吃点击。旧世代
	// （MAIMIKO）的 EXTRA MENU 底图叫 spmode01a，不带 menu/cgmode 前缀，
	// 只按底图前缀判断会把 CGMODE/MUSICMODE/SCENEMODE 三个按钮全部漏掉。
	return len(s.screen.Buttons) > 0 || len(s.screen.Items) > 0 || s.screen.Graphic.Base != "" ||
		strings.HasPrefix(s.screen.Base, "menu") ||
		strings.HasPrefix(s.screen.Base, "cgmode") ||
		strings.HasPrefix(s.screen.Base, "hsmode") ||
		strings.HasPrefix(s.screen.Base, "musmode") ||
		strings.HasPrefix(s.screen.Base, "cha_select")
}

// DebugHit / DebugButtons 是诊断用：界面点击调试（日志/单测用）。
func (s *Session) DebugHit(x, y int) string {
	index := s.hitScreenButton(x, y)
	return fmt.Sprintf("index=%d label=%q hoverOwns=%v", index, s.screenLabel(index), s.pointerScreenOwns())
}

func (s *Session) DebugButtons() string {
	if s.screen == nil {
		return "no screen"
	}
	out := ""
	for _, b := range s.screen.Buttons {
		out += fmt.Sprintf("[%s %d,%d %dx%d] ", b.Label, b.X, b.Y, b.W, b.H)
	}
	return out
}

// DebugChara 是诊断用：立绘鉴赏器的配置与当前组合（日志/单测用）。
func (s *Session) DebugChara() string {
	if s.ui == nil {
		return "no ui"
	}
	v := s.ui.Chara
	return fmt.Sprintf("list=(%d,%d %dx%d step=%d) bg=%d chars=%d entries=%d costumes=%v expr=%d macro=%q",
		v.ListX, v.ListY, v.ListW, v.ListH, v.ListStep, len(v.BGList), len(v.Characters), len(v.Entries), s.charaCostumes(), len(s.charaExpressions()), s.charaMacro())
}

// DebugUnlock 是诊断用：解锁集合的规模（日志/单测用）。
func (s *Session) DebugUnlock() string {
	return fmt.Sprintf("cg=%d scene=%d", len(s.unlockedCG), len(s.unlockedScene))
}

// DebugVarCounts 是诊断用：鉴赏目录规模（日志/单测用）。
func (s *Session) DebugVarCounts() string {
	return fmt.Sprintf("cgList=%d sceneList=%d", len(s.cgList), len(s.sceneList))
}
