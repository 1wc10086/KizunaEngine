// Package session 把 SystemNNN 游戏会话适配成 KizunaEngine 的 core.Engine。
//
// 分层：
//   - game：脚本状态机、图层、对白、菜单、存档（不依赖宿主协议）；
//   - session：本包。把 FrameState 投影成 core.Step/State/Text/Choice，
//     把音频命令物化成宿主可播放的文件，并把指针/按键输入转成引擎输入。
//
// Flutter 负责最终的 UI 与音视频解码；Go 只产出帧位图、文字数据和事件。
package session

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/layout"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
	nnntext "kizuna/enginego/brand/systemnnn/text"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

var (
	errNotOpen = errors.New("systemnnn: engine not open")
	errClosed  = errors.New("systemnnn: engine closed")
)

// 指针事件码，与 core 协议 KzPointerOp 对齐。
const (
	pointerMove       = uint32(0)
	pointerPress      = uint32(1)
	pointerRelease    = uint32(2)
	pointerTap        = uint32(3)
	pointerRightClick = uint32(4)
	pointerDrag       = uint32(6)
)

// Session 实现 core.Engine。
type Session struct {
	mu sync.Mutex

	dir       string
	dataRoot  string
	extraDirs []string
	cacheDir  string

	engine   *game.Session
	info     core.Info
	opened   bool
	disposed bool
	started  bool

	lastErr string
	step    core.Step
	input   game.InputState

	// lastTick 用于把宿主墙钟换算成引擎的动画预算；首帧为 0，
	// 与参考实现 step(0) 的启动语义一致。
	lastTick      time.Time
	tickRemainder time.Duration
	haveTick      bool

	audio       *audioMaterializer
	audioEvents []core.AudioEvent
	textRuns    []core.TextRun
	// textDecoder 处理 CP932 + sjis_ext 隧道与 UIF 替换；没有表时为 nil。
	textDecoder *nnntext.Decoder

	// 上一次真正写入宿主的帧身份。画面静止时 Revision 不变，
	// 就可以跳过整帧拷贝与纹理上传。
	lastRasterKey    rasterKey
	lastComposeValid bool
	lastComposeAddr  uintptr
	lastComposeLen   int

	panel                                 *gamePanel
	choiceUI                              *choicePlane
	statusViews                           [2]*statusOverlay
	statusActive                          []*statusOverlay
	statusText                            []core.TextRun
	statusRevision                        uint64
	panelReturn                           core.Step
	settingsPage                          int
	settingGainDirty                      bool
	panelPixels, panelTarget, panelWipe   render.Surface
	panelText                             []core.TextRun
	lastPresented                         *render.Surface
	panelPrevious                         *render.Surface
	gallery                               *galleryState
	galleryModal                          bool
	mini                                  *miniState
	replayStory                           *game.Session
	replayGalleryGroup, replayGalleryPage int
	uiAudio                               []core.AudioEvent
	audioGains                            map[uint32]float64
	title                                 *titleScreen
	startup                               startupSequence
	titleTextRuns                         []core.TextRun
	stopTitleBGM                          bool
	hostRequest                           string
	hostMenu                              bool
	controls                              storyControls
	slotState                             *slotUIState
	cursorSetup                           map[string]string
	cursorMode                            int
	cursorSince, cursorSequence           uint64
	visualMS                              uint64
	hostRequestSerial                     uint32
	message                               messagePlane
	dialogue                              messageText
	messageHidden                         bool
	showMessageArt                        bool
	lastMessageRuns                       messageRunKey
	plate                                 render.Surface
	haveReveal                            bool

	// 逐字显示：revealSequence 是已设置过文本长度的消息序号，
	// revealLength 是该行（清理标记后的）字符总数。
	revealSequence uint64
	revealLength   uint32

	// 影片请求周期与 movielist 缓存。
	movie     movieCycle
	movieList []string
}

var _ core.Engine = (*Session)(nil)

var (
	_ core.OpenerExtras      = (*Session)(nil)
	_ core.Closer            = (*Session)(nil)
	_ core.StepReporter      = (*Session)(nil)
	_ core.TextRunReporter   = (*Session)(nil)
	_ core.KeyReceiver       = (*Session)(nil)
	_ core.WheelReceiver     = (*Session)(nil)
	_ core.SelectItemExposer = (*Session)(nil)
	_ core.NamePrompter      = (*Session)(nil)
	_ core.YesNoPrompter     = (*Session)(nil)
	_ core.SlotPreviewer     = (*Session)(nil)
	_ core.MovieExposer      = (*Session)(nil)
	_ core.MovieFinisher     = (*Session)(nil)
	_ core.MovieGainExposer  = (*Session)(nil)
)

// New 创建一个未打开的会话。
func New() *Session { return &Session{} }

// Open 实现 core.Engine。
func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

// OpenExtras 打开游戏目录。extraDirs 是多光盘/多目录安装的附属资源根，
// cacheDir 用于物化音频文件。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	if dir == "" {
		return core.Info{}, errNotOpen
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return core.Info{}, errNotOpen
	}
	dataRoot, ok := layout.FindDataRoot(dir)
	if !ok {
		return core.Info{}, errors.New("systemnnn: spt/sys.spt 不存在")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened {
		s.closeLocked()
	}
	s.dir = dir
	s.dataRoot = dataRoot
	s.extraDirs = append([]string(nil), extraDirs...)
	s.cacheDir = cacheDir
	s.disposed = false
	s.started = false
	s.lastErr = ""
	s.step = core.StepContinue
	s.input = game.DefaultInput()
	s.haveTick = false
	s.lastTick = time.Time{}
	s.tickRemainder = 0
	s.lastComposeValid = false
	s.movie = movieCycle{}
	s.movieList = nil
	s.hostRequest, s.hostRequestSerial = "", 0
	s.hostMenu = false
	s.stopTitleBGM = false
	s.messageHidden = false
	s.showMessageArt = true
	s.haveReveal = false
	s.lastMessageRuns = messageRunKey{}
	s.textDecoder = nil
	s.audio = newAudioMaterializer(dataRoot, cacheDir)
	// 隧道表是可选的：没有 sjis_ext.bin/uif_config.json 时保持 nil，
	// 解码退回通用 CP932/UTF-8 判定。
	if decoder, err := nnntext.Load(dataRoot); err == nil {
		s.textDecoder = decoder
	} else {
		core.Logf("systemnnn: text decoder unavailable: %v", err)
	}

	engine, err := game.NewSession(dataRoot, game.Options{
		FrameMS:           0,
		CacheBytes:        96 << 20,
		Entry:             "sys.spt",
		ExtraDirs:         s.extraDirs,
		CacheDir:          cacheDir,
		LocalClock:        game.LocalClockNow,
		AnalyzeExecutable: true,
	})
	if err != nil {
		return core.Info{}, err
	}
	s.engine = engine
	width, height := engine.CanvasSize()
	s.info = core.Info{
		Width:   width,
		Height:  height,
		Title:   filepath.Base(filepath.Clean(dir)),
		Version: "SystemNNN",
	}
	s.restoreEmberfallProgress()
	s.restoreSettings()
	s.restoreRewards()
	s.configureMessagePlane()
	s.visualMS, s.cursorMode = 0, -1
	s.cursorSetup = nil
	gameFields := uiConfig(engine.UIConfig("game"))
	if textlayout.Number(gameFields, "messageCursorCreateFlag", 1) != 0 {
		s.cursorSetup = uiConfig(engine.UIConfig("messageCursor"))
	}
	s.configureStoryControls()
	s.opened = true
	return s.info, nil
}

// Info 返回已解析的引擎信息。
func (s *Session) Info() core.Info { return s.info }

// Start 运行第一帧。entry 不用于 SystemNNN：入口固定是 spt/sys.spt。
func (s *Session) Start(entry uint32) (core.Step, error) {
	_ = entry
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.started = true
	s.lastTick = time.Now()
	s.haveTick = true
	s.openTitle()
	if s.title != nil {
		s.beginStartup()
		return s.step, nil
	}
	return s.stepLocked(game.InputState{ExpireChoices: true}), nil
}

// Run 推进一个引擎帧。
//
// budget 是脚本步数上限；SystemNNN 的每帧预算在 Step 内部固定为 250000，
// 与参考实现相同，因此宿主预算不参与（保留参数是为了满足接口）。
func (s *Session) Run(budget uint32) (core.Step, error) {
	_ = budget
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	// 影片播放期间脚本必须冻结：宿主的 ticker 仍每 16ms 调 Run，
	// 若继续推进会立刻走 resumeMovie 分支，把还没播完的影片跳过去。
	if s.step == core.StepAwaitMovie || s.hostMenu && s.panel == nil {
		return s.step, nil
	}
	return s.stepLocked(s.input), nil
}

// Advance 表示一次"点击推进"：只在当前帧给 advance 边沿，随后清除。
//
// 原版第一次点击先把逐字显示补完，第二次才推进脚本；这里保持同样的两段式，
// 否则玩家会在文字还没显示完时被直接带到下一句。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	if s.panel != nil || s.onTitle() || s.hostMenu || s.step == core.StepAwaitMovie {
		return s.step, nil
	}
	return s.advanceLocked(), nil
}

// Choose 选择一个 0 基下标的选择肢。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	if s.hostMenu {
		return s.chooseHostMenu(int(index)), nil
	}
	// 原生菜单的行没有脚本选择肢编号：按暴露给宿主的行顺序换算成行 id。
	if frame := s.engine.State(); frame.HasModal {
		if index < uint32(len(frame.Modal.Rows)) {
			return s.actModal(game.ModalChoose, frame.Modal.Rows[index].ID), nil
		}
		return s.step, nil
	}
	input := s.input
	input.Choice = index + 1
	step := s.stepLocked(input)
	// Choice 是一次性输入：留着会在下一帧把同一个选项再提交一次。
	s.input.Choice = 0
	return step, nil
}

// Pointer 处理指针事件。op 与 Dart 的 KzPointerOp 一致。
func (s *Session) Pointer(op uint32, x int32, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.input.MouseX, s.input.MouseY = int(x), int(y)
	if s.panel != nil {
		s.panelPointer(op, int(x), int(y))
		return s.step, nil
	}
	if s.startup.stage != 0 {
		if s.step != core.StepAwaitMovie && (op == pointerTap || op == pointerPress) {
			return s.advanceLocked(), nil
		}
		return s.step, nil
	}
	if s.onTitle() {
		return s.titlePointer(op, x, y)
	}
	if s.hostMenu {
		if op == pointerRightClick {
			return s.closeHostMenu(), nil
		}
		if op == pointerTap || op == pointerPress {
			for i, item := range s.hostMenuItems() {
				if x >= item.X && y >= item.Y && x < item.X+int32(item.Width) && y < item.Y+int32(item.Height) {
					return s.chooseHostMenu(i), nil
				}
			}
		}
		return s.step, nil
	}
	// 原生菜单打开时，指针只用于菜单命中：继续喂给脚本会让底下的
	// 剧情按钮也收到点击（原版此时冻结剧情输入）。
	if s.engine.State().HasModal {
		switch op {
		case pointerTap, pointerPress:
			if id, ok := s.modalHit(x, y); ok {
				return s.actModal(game.ModalChoose, id), nil
			}
		case pointerRightClick:
			return s.actModal(game.ModalBack, 0), nil
		}
		return s.step, nil
	}
	if step, handled, err := s.storyControlPointer(op, x, y); handled {
		return step, err
	}
	if s.choiceUI != nil && s.choicePointer(op, int(x), int(y)) {
		return s.step, nil
	}
	// 地点选择同样是"原生列表"：点击列表项换算回脚本的 1 基编号。
	if s.engine.State().Wait == game.WaitPlace {
		switch op {
		case pointerTap, pointerPress:
			if choice, ok := s.placeHit(x, y); ok {
				input := s.input
				input.Choice = choice
				step := s.stepLocked(input)
				s.input.Choice = 0
				return step, nil
			}
		}
		return s.step, nil
	}
	switch op {
	case pointerMove, pointerDrag:
		// 只更新光标：脚本在下一帧读取坐标，不应因此推进逻辑。
		return s.step, nil
	case pointerPress:
		s.input.Held = true
		return s.advanceLocked(), nil
	case pointerRelease:
		s.input.Held = false
		return s.stepLocked(s.input), nil
	case pointerTap:
		return s.advanceLocked(), nil
	case pointerRightClick:
		s.openSystemMenu()
		return s.step, nil
	default:
		return s.step, nil
	}
}

// PressKey 把宿主按键映射成一次推进/保持。
//
// SystemNNN 的按键语义在游戏脚本里（VK 变量），而 core.InputState 只有
// advance/held 两个通用位；回车/空格是原版最通用的推进键，其余按键
// 仍交给脚本自己的鼠标界面处理。
func (s *Session) PressKey(code uint32) (core.Step, error) {

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	if s.panel != nil {
		if code == 27 || code == 8 {
			s.panelBack()
		}
		if s.panel != nil && !s.panel.inputLocked && s.panel.wheel != nil {
			if code == 37 || code == 38 {
				s.panel.wheel(-1)
			}
			if code == 39 || code == 40 {
				s.panel.wheel(1)
			}
		}
		return s.step, nil
	}
	if s.hostMenu && code == 27 {
		return s.closeHostMenu(), nil
	}
	if s.engine.State().HasModal && (code == 27 || code == 8) {
		return s.actModal(game.ModalBack, 0), nil
	}
	if s.onTitle() {
		if code == 13 {
			for _, button := range s.title.buttons {
				if button.item.Key == "start" && button.item.Enabled {
					return s.selectTitle(button)
				}
			}
		}
		return s.step, nil
	}
	if c := s.choiceUI; c != nil {
		switch code {
		case 13, 32:
			s.confirmPlaneChoice(c.focus)
		case 27:
			s.choicePointer(pointerRightClick, 0, 0)
		case 37, 38:
			c.move(s.engine.State(), -1)
		case 39, 40:
			c.move(s.engine.State(), 1)
		}
		return s.step, nil
	}
	if code >= 'A' && code <= 'Z' && s.showStoryControls() {
		key := string(rune(code + 'a' - 'A'))
		for _, control := range s.controls.buttons {
			if control.key == key && s.controlEnabled(control) {
				return s.actStoryControl(control)
			}
		}
	}
	switch code {
	case 13, 32:
		return s.advanceLocked(), nil
	case 27:
		s.openSystemMenu()
	}
	return s.step, nil
}

// Wheel 处理滚轮：菜单里翻页，剧情里等价于一次推进。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	if delta == 0 {
		return s.step, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	if p := s.panel; p != nil {
		if p.wheel != nil && !p.inputLocked && p.fade.duration == 0 && p.reveal.ready(s.panelRevealFrame(p)) {
			p.wheel(int(delta))
		}
		return s.step, nil
	}
	if c := s.choiceUI; c != nil {
		if c.pending < 0 {
			if delta < 0 {
				c.move(s.engine.State(), -1)
			} else {
				c.move(s.engine.State(), 1)
			}
		}
		return s.step, nil
	}
	if frame := s.engine.State(); frame.HasModal && frame.Modal.Pages > 1 {
		page := frame.Modal.Page
		if delta < 0 {
			page++
		} else {
			page--
		}
		if page >= 0 && page < frame.Modal.Pages {
			return s.actModal(game.ModalPage, page), nil
		}
		return s.step, nil
	}
	input := s.input
	input.Advance = true
	return s.stepLocked(input), nil
}

// Compose 把当前图层帧写进宿主缓冲（BGRA）。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.composeLocked(dst, n, false)
}

// ComposeWritesBGRA 告诉 capi 不要再做一次 R/B 交换。
func (s *Session) ComposeWritesBGRA() bool { return true }

// Scenes 返回鉴赏场景。SystemNNN 的鉴赏目录由全局存档驱动，
// 首版先不暴露（空列表等于宿主不显示鉴赏页）。
func (s *Session) Scenes() []core.Scene { return nil }

// Slots 返回原生存档槽位。
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	slots := s.pcSlots(s.engine.Slots())
	out := make([]core.Slot, 0, len(slots))
	for _, slot := range slots {
		savedAt := ""
		if slot.SavedAt > 0 {
			savedAt = time.Unix(slot.SavedAt, 0).Format("2006-01-02 15:04")
		}
		out = append(out, core.Slot{
			Index:   slot.Index,
			Title:   slot.Title,
			SavedAt: savedAt,
			Summary: slot.Summary,
			Exists:  slot.Exists,
		})
	}
	return out
}

// Save 写一个原生存档槽。
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(slot, title)
}

func (s *Session) saveLocked(slot uint32, title string) error {
	return s.saveSlotLocked(slot, title, false, nil)
}

func (s *Session) saveSlotLocked(slot uint32, title string, quick bool, picture *render.Surface) error {
	if s.engine == nil {
		return errNotOpen
	}
	if err := s.engine.Save(slot, title); err != nil {
		s.lastErr = err.Error()
		return err
	}
	if picture == nil {
		picture = s.engine.Surface()
	}
	s.writeSlotThumbnail(slot, picture)
	s.noteSlotWrite(slot, quick)
	if slot == s.controls.quickSlot {
		s.controls.quickExists = true
	}
	return nil
}

// Load 读一个原生存档槽并恢复运行。
func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(slot)
}

func (s *Session) loadLocked(slot uint32) (core.Step, error) {
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	wait, err := s.loadSlot(slot)
	if err != nil {
		s.lastErr = err.Error()
		return s.step, err
	}
	s.rememberSlot(slot)
	s.releasePanel()
	s.mini = nil
	s.retireTitle()
	s.hostMenu = false
	s.haveReveal = false
	s.lastMessageRuns = messageRunKey{}
	s.step = mapWait(wait)
	s.input = game.DefaultInput()
	// 读档会整体换掉画面：下一帧必须重新写宿主缓冲。
	s.lastComposeValid = false
	s.movie.active = false
	s.movie.path = ""
	s.cursorMode = -1
	s.choiceUI = nil
	s.syncChoicePlane(s.engine.State())
	s.updateReveal(s.engine.State(), 0)
	s.syncStatusOverlays(nnnruntime.RuntimeMode(s.engine.Mode()), false)
	s.presentOriginalView()
	return s.step, nil
}

// AssetSize 报告宿主可读资源的字节数。
//
// 音频由 audioMaterializer 直接物化成真实文件并通过 AudioEvent.Path
// 交给宿主，所以这里不需要再复制一份资产通道；只有未来鉴赏/影片导出
// 需要时才接入 game.Assets。
func (s *Session) AssetSize(path string) int { return 0 }

// ReadAsset 读取宿主资源；当前没有需要走该通道的资源。
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int { return 0 }

// Audio 取走本帧产生的音频事件并物化成可播放路径。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	source := s.engine
	if s.title != nil {
		source = s.title.background
	}
	if s.panel != nil && s.panel.layer != nil {
		source = s.panel.layer
	}
	events := source.AudioEvents()
	if s.panel != nil && source != s.engine && (s.engine.State().HasModal || s.engine.State().Wait == game.WaitPlace) {
		events = append(events, s.engine.AudioEvents()...)
	}
	out := s.audioEvents[:0]
	if s.stopTitleBGM {
		out = append(out, core.AudioEvent{Kind: audioKzStopBGM, Channel: 0})
		s.stopTitleBGM = false
	}
	if s.controls.pendingSE != 0 && s.audio != nil {
		if path, ok := s.audio.sePath(s.controls.pendingSE-1, true); ok {
			out = append(out, core.AudioEvent{Kind: audioKzSE, Channel: uiSoundChannel, Path: path, Volume: 1})
		}
		s.controls.pendingSE = 0
	}
	out = append(out, s.uiAudio...)
	s.uiAudio = s.uiAudio[:0]
	for i := range events {
		if s.audio == nil {
			break
		}
		event, ok := s.audio.event(&events[i].Command)
		if !ok {
			continue
		}
		out = append(out, event)
	}
	s.audioEvents = s.applyAudioSettings(out)
	return s.audioEvents
}

// Text 返回当前对白的说话人与正文。
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil || s.panel != nil || (s.title != nil && s.onTitle()) || s.hostMenu {
		return core.TextState{}
	}
	frame := s.engine.State()
	if frame.HasModal {
		if description := modalText(frame.Modal); description != "" {
			return core.TextState{Text: s.decodeGameText(description)}
		}
	}
	if _, visible := s.messageVisibility(); !visible {
		return core.TextState{}
	}
	return s.textState(s.engine.Text(), s.step)
}

// Choices 返回当前选择肢。引擎自绘选择肢时宿主不应再叠一层，
// 但 SystemNNN 的选择肢窗口是脚本图层，Flutter 覆盖层负责点击，
// 所以这里返回完整列表。
func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil || s.step != core.StepAwaitChoice || s.choiceUI != nil {
		return nil
	}
	selection, ok := s.engine.Choices()
	if !ok {
		return nil
	}
	out := make([]core.Choice, 0, len(selection.Options))
	for i, option := range selection.Options {
		// 选项同样带 # 标记（颜色/ruby），先清理再交给宿主。
		name := textlayout.ParseMarkup(s.decodeGameText(option), s.engine.OneByteText(), false).Text
		out = append(out, core.Choice{Name: name, Value: int32(i + 1)})
	}
	return out
}

// State 返回宿主可见状态。
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.State{}
	}
	frame := s.engine.State()
	out := core.State{
		PC:                   frame.Word,
		Scene:                uint32(max(s.engine.Mode(), 0)),
		Bgm:                  "",
		MessageWindowVisible: s.showMessageArt && !s.messageHidden && frame.Dialogue.WindowVisible,
		EngineMessageWindow:  s.message.configured && !s.hostMenu && frame.Wait == game.WaitDialogue,
		MessageUnread:        frame.Wait == game.WaitDialogue && !s.engine.Runtime().IsRead(frame.Dialogue.MessageID),
		HostRequest:          s.hostRequest,
		HostRequestSerial:    s.hostRequestSerial,
	}
	switch frame.Wait {
	case game.WaitDraw, game.WaitOverlap:
		out.Animating = true
		out.WaitMs = frame.RemainingFrames * s.frameMSLocked()
	case game.WaitChoice:
		if s.choiceUI != nil && s.panel == nil && !s.hostMenu {
			out.EngineMessageWindow, out.Animating = true, true
		}
	}
	out.ReplayActive = s.engine.ReplayActive()
	if p := s.panel; p != nil {
		out.Scene = uint32(p.mode)
		// The host reduces sampling while a menu is idle. Keep normal display
		// cadence for reveals, moving art, and boards with pending animation.
		out.Animating = p.script != "" || p.fade.duration != 0 || p.animate || p.commit != nil ||
			!p.reveal.ready(s.panelRevealFrame(p)) || p.animatedControls()
		if m := s.mini; p.mode == nnnruntime.ModeMinigame && m != nil && m.page >= len(m.instructions) {
			out.Animating = out.Animating || m.board.AnimationRunning() || m.board.Cleared && m.congrats != nil
		}
	}
	if s.onTitle() {
		out.Scene = uint32(nnnruntime.ModeTitle)
		t := s.title
		out.Animating = t.script != "" || !t.controlsReady()
		if !out.Animating {
			for _, b := range t.buttons {
				if b.texture != nil && b.animated() {
					out.Animating = true
					break
				}
			}
		}
	}
	if s.panel == nil {
		out.Animating = out.Animating || s.statusOverlayAnimating()
	}
	if frame.HasModal {
		mode := frame.Modal.Mode
		out.AwaitingName = mode == nnnruntime.ModeNameInput || mode == nnnruntime.ModeKanjiInput
		out.EnginePrompt = false
		if out.AwaitingName {
			out.NamePrompt = "名前"
			if mode == nnnruntime.ModeKanjiInput {
				out.NamePrompt = "漢字"
			}
		}
		if len(frame.Modal.ByteLimits) > 0 {
			out.PromptMaxLength = uint32(max(frame.Modal.ByteLimits[0], 0))
		}
	}
	out.BackLogActive = s.engine.Mode() == int32(nnnruntime.ModeBacklog)
	// 宿主用这几个字段画 AUTO/SKIP 图标并决定跳过是否停在未读文本。
	// 它们来自原版设置参数，不能由宿主自己猜。
	if runtime := s.engine.Runtime(); runtime != nil {
		skipMode := runtime.GetSystemParameter(nnnruntime.ParamSkipMode)
		// SkipMode 0=普通（未读即停），1=全部跳过。
		out.SkipUnread = skipMode == 1
		out.CeaseSkip = runtime.GetSystemParameter(nnnruntime.ParamAutoSkipSwitch) != 0
		out.AutoWait = int(runtime.GetSystemParameter(nnnruntime.ParamAutoSpeedSlider))
		if runtime.GetSystemParameter(nnnruntime.ParamAutoMode) != 0 {
			out.PlaybackModes |= core.PlaybackModeAuto
		}
		if runtime.SkipActive() {
			out.PlaybackModes |= core.PlaybackModeSkip
		}
	}
	return out
}

// TextList 把回想列表投影给宿主回看界面。
func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	backlog := s.engine.Backlog()
	if len(backlog) == 0 {
		return nil
	}
	out := make([]core.TextUnit, 0, len(backlog))
	for i, line := range backlog {
		text := line.Text
		if line.Speaker != "" {
			text = line.Speaker + "\r\n" + text
		}
		// 回想允许 PC 的颜色与装饰命令，用 backlog 变体清理。
		text = textlayout.ParseMarkupBacklog(s.decodeGameText(text), s.engine.OneByteText(), false).Text
		out = append(out, core.TextUnit{
			ID:   strconv.Itoa(i),
			File: "backlog",
			Text: text,
		})
	}
	return out
}

// LastError 返回最近一次错误文本。
func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

// CurrentStep 实现 core.StepReporter。
func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

// TextRuns 实现 core.TextRunReporter。首版由 Flutter 的消息框绘制正文，
// 引擎菜单文字后续按 textlayout 坐标补进来。
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return nil
	}
	if s.panel != nil {
		return s.panelRuns()
	}
	if s.onTitle() {
		return s.appendStatusRuns(s.titleRuns())
	}
	if s.choiceUI != nil && s.step == core.StepAwaitChoice {
		return s.appendStatusRuns(s.choiceRuns())
	}
	return s.appendStatusRuns(s.messageRuns())
}

// SetOption 实现 core.OptionSetter。宿主工具栏的 AUTO/SKIP 开关必须写回
// 引擎状态，否则脚本读到的模式变量不会变，图标也不会亮。
//
// 数值与 Dart 的 KzOption 一致：0 消息框、1 跳过、2 自动、3 关闭回想。
func (s *Session) SetOption(key uint32, value bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return
	}
	switch key {
	case 0:
		s.showMessageArt = value
	case 1:
		s.engine.SetSkipActive(value)
	case 2:
		flag := script.Value(0)
		if value {
			flag = 1
		}
		s.engine.Runtime().SetSystemParameter(nnnruntime.ParamAutoMode, flag)
	case 3:
		// 回想是宿主自己的覆盖层；引擎只需要知道不再暂停脚本。
	}
}

// Close 释放会话。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
	return nil
}

func (s *Session) closeLocked() {
	s.disposed = true
	if s.panel != nil && s.panel.mode == nnnruntime.ModeConfig {
		s.persistSettings()
	}
	s.releasePanel()
	s.choiceUI = nil
	s.statusViews, s.statusActive, s.statusText = [2]*statusOverlay{}, nil, nil
	if s.replayStory != nil {
		_ = s.replayStory.Close()
		s.replayStory = nil
	}
	s.gallery, s.mini, s.lastPresented = nil, nil, nil
	s.galleryModal = false
	s.slotState = nil
	s.uiAudio = nil
	s.audioGains = nil
	s.panelPixels, s.panelTarget, s.panelWipe = render.Surface{}, render.Surface{}, render.Surface{}
	s.retireTitle()
	s.plate = render.Surface{}
	s.message = messagePlane{}
	s.dialogue = messageText{}
	if s.engine != nil {
		_ = s.engine.Close()
	}
	s.engine = nil
	s.opened = false
	s.started = false
	s.audioEvents = nil
	s.textRuns = nil
	s.audio = nil
	s.movie = movieCycle{}
	s.movieList = nil
}

func (s *Session) ensureOpen() error {
	if s.disposed {
		return errClosed
	}
	if !s.opened || s.engine == nil {
		return errNotOpen
	}
	return nil
}

func (s *Session) frameMSLocked() uint32 {
	if s.engine == nil {
		return 20
	}
	return s.engine.FrameMS()
}

// stepLocked 推进一帧，带上自上次调用以来的墙钟时间。
//
// 时间必须来自真实时钟：Draw/Overlap 等待与立绘动画都按毫秒推进，
// 固定步长会在慢帧或暂停后与脚本时钟漂移。夹到 1 秒是为了防止
// 应用切后台再回来时一次补上几分钟的动画。
func (s *Session) stepLocked(input game.InputState) core.Step {
	now := time.Now()
	elapsed := uint32(0)
	if s.haveTick {
		delta := now.Sub(s.lastTick) + s.tickRemainder
		if delta > time.Second {
			// App resume gets a normal engine tick. Paying off a pause as
			// animation debt would keep the scene running fast after resume.
			delta = time.Duration(s.frameMSLocked()) * time.Millisecond
		}
		if delta > 0 {
			elapsed = uint32(delta / time.Millisecond)
			s.tickRemainder = delta % time.Millisecond
		}
	}
	s.lastTick = now
	s.haveTick = true
	s.visualMS += uint64(elapsed)
	s.input = input
	s.input.Advance = false
	// 影片交给宿主播放；没有路径时 settleMovie 会立刻跳过。
	input.PlayMovies = true
	input.ExpireChoices = true
	if s.panel != nil {
		return s.tickPanel(input, elapsed)
	}
	if s.startup.stage != 0 {
		return s.tickStartup(elapsed, input)
	}
	if s.onTitle() {
		return s.advanceTitle(elapsed, input)
	}
	return s.stepStory(input, elapsed)
}

// updateReveal 按引擎的文字速度推进逐字显示。
//
// 文本长度只在每条新消息上设置一次：PlayerBehavior 的计数单位是宿主给的
// "字符数"，这里用清理标记后的 rune 数，与 textState 的裁剪口径完全一致。
// 每帧都调用 TextCharacters，等待与自动模式才和原版一样按时间走。
func (s *Session) updateReveal(frame game.FrameState, elapsed uint32) {
	if frame.Wait != game.WaitDialogue {
		return
	}
	if !s.haveReveal || frame.Dialogue.Sequence != s.revealSequence {
		s.haveReveal = true
		s.revealSequence = frame.Dialogue.Sequence
		m := s.prepareMessage(frame.Dialogue)
		s.revealLength = uint32(m.body.GlyphCount)
		var visible *uint32
		if prefix := s.engine.MessageAppendPrefix(); prefix > 0 && prefix <= len(frame.Dialogue.DisplayBytes) {
			old := frame.Dialogue
			old.DisplayBytes = old.DisplayBytes[:prefix]
			count := uint32(s.prepareMessage(old).body.GlyphCount)
			s.prepareMessage(frame.Dialogue)
			visible = &count
		}
		s.engine.SetTextLength(s.revealLength, visible)
	}
	s.engine.TextCharacters(elapsed)
}

// Advance first completes the current reveal, then releases the script's wait.
func (s *Session) advanceLocked() core.Step {
	if s.messageHidden {
		s.messageHidden = false
		return s.step
	}
	input := s.input
	if s.engine.State().Wait == game.WaitDialogue && !s.engine.RequestAdvance() {
		return s.step
	}
	input.Advance = true
	return s.stepLocked(input)
}

func (s *Session) openSystemMenu() {
	if !s.engine.OptionsEnabled() {
		return
	}
	if frame := s.engine.State(); frame.HasModal {
		switch frame.Modal.Mode {
		case nnnruntime.ModeSelectChart, nnnruntime.ModeSelectPlace2, nnnruntime.ModeSelectHeroin, nnnruntime.ModeSelectObject:
		default:
			s.actModal(game.ModalBack, 0)
			return
		}
	}
	if fields := s.uiFields("systemmenu"); textlayout.Value(fields, "Menu1Button1FileName", "") != "" {
		s.openOriginalSystemMenu(fields)
		return
	}
	s.hostMenu = true
	s.step = core.StepAwaitSelect
}

// mapWait 把引擎等待状态投影成宿主步骤。
//
// 有损映射是刻意的：Modal/NativePanel/Place 都表示"等玩家在菜单里操作"，
// 宿主只需要一个 Select 界面；具体页面数据由 SelectItems 提供。
func mapWait(wait game.Wait) core.Step {
	switch wait {
	case game.WaitRunning:
		return core.StepContinue
	case game.WaitDraw, game.WaitOverlap:
		return core.StepWait
	case game.WaitDialogue:
		return core.StepAwaitInput
	case game.WaitChoice:
		return core.StepAwaitChoice
	case game.WaitPlace, game.WaitModal, game.WaitNativePanel:
		return core.StepAwaitSelect
	case game.WaitMovie:
		return core.StepAwaitMovie
	case game.WaitEnded:
		return core.StepFinished
	case game.WaitError:
		return core.StepFaulted
	default:
		return core.StepContinue
	}
}
