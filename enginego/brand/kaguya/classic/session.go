package classic

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

type scenario struct {
	file       string
	code, rows []byte
	pc, stride int
}

type Session struct {
	expedition *expedition
	world                    *storyMap
	dungeon                  *dungeonFloor
	train                    *trainRound
	returnTarget             uint8
	academyScratch           int32
	voiceLabel               string
	rail2                    *railway2Game
	gunVisited               uint8
	town                     *clinicMap
	menuDrag                 menuGesture
	stageColor               uint32
	transition               stageEffect
	spare                    *gfx.Surface
	wipeName                 string
	voiceEnd                 time.Time
	voiceSerial              uint32
	voicePath                string
	voiceWindow              bool
	loopEffect               string
	protagonists             *protagonistArt
	review                   reviewLog
	auto                     bool
	request, clip            string
	requestSerial            uint32
	focusRound               focusGame
	textBegin                time.Time
	visibleRunes, totalRunes int
	focus                    string
	down, pendingLine        bool
	voiceName                string
	gauge                    roundGauge
	backdrop                 *gfx.Surface
	unread                   bool
	parent                   *Session
	logIndex, logText        []byte
	linkNames                []string
	gameHeld, discardGameUp  bool
	camera                   cameraGame
	clinic                   clinicGame
	campus                   campusPage
	profile
	panel     controls
	lastDragY int32
	nativeStore
	resume            int
	// resumeFile 记录 s.resume 所在剧本（op7 对白行）。職員室等在原版子窗口中
	// 存盘时 s.file 已切到窗口脚本，但快照必须回到最近一次对白所在文件。
	resumeFile        string
	history, original []byte
	rpgOriginal []byte
	skip, voice       bool
	stage             *gfx.Surface
	stageChanged      bool
	opening, movie    string
	external          [256]int32
	seen              map[string]bool
	completedWFL      map[string]bool
	bottleArt         map[string]*format.Image
	routes            []destination
	ui                plates
	assets
	scenario
	entry         string
	info          core.Info
	step          core.Step
	last          string
	stack         []scenario
	vars          map[int]int32
	line          core.TextState
	options       []core.Choice
	dest          int
	sounds        []sound
	bgm           string
	title, frame  *gfx.Surface
	layers        [16]layer
	dirty, hidden bool
	idle          int
	next          time.Time
	// 以下字段按原程序 ADV / LINK3 解释器的独立状态补齐，避免借用转场或 external。
	modeByte               int8
	waitUntil              time.Time
	linkTitle              string
	scriptMenu             bool
	aliases                [64]string
	aliasVar               [64]int16
	voiceAlias             string
	selectorBank           [256]int32
	selFields, selAux      [32]int32
	selSub                 [8]int32
	selArr                 [64]int32
	selExtra               [16]int32
	selG12, selG17, selIdx int
	hEvent                 bool
	scrollX, scrollY       int
	sceneMode              int32
	clock                  func() time.Time
}

func (s *Session) clockNow() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

func (s *Session) Info() core.Info        { return s.info }
func (s *Session) LastError() string      { return s.last }
func (s *Session) CurrentStep() core.Step { return s.step }
func (s *Session) Text() core.TextState   { return s.line }

// Choices 返回当前待选选项供 CAPI 自动化与无障碍读取。画面中的选项条由引擎
// 自绘，State.EngineMessageWindow 恒为 true，Flutter 的 ChoicesLayer 因此不会显示。
func (s *Session) Choices() []core.Choice { return s.options }

func (s *Session) AssetSize(string) int                      { return 0 }
func (s *Session) ReadAsset(string, unsafe.Pointer, int) int { return 0 }

var noSave = errors.New("kaguya: classic native save layout is not supported")

// TextList 返回回溯窗口正在展示的历史对白（最新在前），而不是当前这一句。
// 宿主如果提供系统级历史查询（无障碍/测试），拿到的是与画面一致的内容。
func (s *Session) TextList() []core.TextUnit {
	if s.panel.page == "backlog" {
		out := make([]core.TextUnit, 0, len(s.review.rows))
		for i := range len(s.review.rows) {
			v := s.review.line(i)
			out = append(out, core.TextUnit{File: s.file, ID: fmt.Sprint(len(s.review.rows) - i), Text: v.text})
		}
		return out
	}
	if s.line.Text == "" {
		return nil
	}
	return []core.TextUnit{{File: s.file, ID: fmt.Sprint(s.pc), Text: s.line.Text}}
}

// Wheel 实现原版滚轮行为：剧情中向上滚打开历史记录、向下滚推进一句；
// 历史窗口里向上/下滚按行翻阅；存读档与鉴赏页按页滚动。
// 宿主触屏的纵向滑动也走 drag(op=6)，见 Pointer 中的分支。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	if delta == 0 {
		return s.step, nil
	}
	if s.step == core.StepAwaitMovie || s.focusRound.active || s.railway2Active() {
		return s.step, nil
	}
	if s.campusModalActive() && s.panel.page == "" {
		// 模态原版窗口打开时滚轮不推进对白或翻动背后的列表。
		return s.step, nil
	}
	s.dirty = true
	switch s.panel.page {
	case "backlog":
		p := &s.panel
		p.offset = min(s.reviewMaxOffset(), max(0, p.offset-int(delta)))
		return s.step, nil
	}
	if s.panel.page == "save" || s.panel.page == "load" || s.panel.page == "gallery" || s.panel.page == "replay" || s.panel.page == "clinic" {
		if delta > 0 {
			s.panelAction("next")
		} else {
			s.panelAction("prev")
		}
		return s.step, nil
	}
	if s.step != core.StepAwaitInput {
		return s.step, nil
	}
	if delta < 0 {
		s.openPanel("backlog")
		return s.step, nil
	}
	return s.Advance()
}

func (s *Session) holding() bool { return s.pendingLine && s.step == core.StepContinue }
func (s *Session) showLine() bool {
	return (s.step == core.StepAwaitInput || s.holding()) && !s.hidden && !s.voiceWindow
}
func (s *Session) State() core.State {
	var wait uint32
	if !s.next.IsZero() {
		wait = uint32(max(1, time.Until(s.next).Milliseconds()))
	}
	animating := s.textPending() || s.voiceWindow || wait > 0
	if s.camera.active || s.clinic.active || s.trainRunning() || s.railway2Active() {
		// 绘制可能已取到最后一帧，仍须唤醒解释器提交判定。
		animating = true
		wait = 16
	}
	if s.campusWindowAnimating() && s.panel.page == "" {
		// CG 淡入/停留、窃盗 HUD 计时与 60 帧倒计时都按 60Hz 推进。
		animating = true
		wait = 16
	}
	if s.textPending() {
		// 宿主用 WaitMs 设定下一次自动翻页，不可把 60 Hz 的绘制间隔当成翻页延时。
		wait = uint32((s.totalRunes-s.visibleRunes)*s.textRate*1000/60 + 500 + (100-s.speed)*25)
	}
	if s.step == core.StepWait && !s.transition.start.IsZero() {
		animating = s.transition.from != nil
		wait = uint32(max(1, (s.transition.duration()-time.Since(s.transition.start)+time.Millisecond-1)/time.Millisecond))
	}
	if s.step == core.StepAwaitInput && s.panel.page == "" && s.auto && !s.skip {
		// 动画的下一帧时间不应成为自动翻页时间，尤其是 60Hz 的立绘动画。
		if !s.textPending() {
			wait = uint32(500 + (100-s.speed)*25)
		}
		if (s.waitVoice || s.voiceWindow) && !s.voiceEnd.IsZero() {
			wait = max(wait, uint32(max(0, time.Until(s.voiceEnd).Milliseconds())))
		}
	}
	if s.step == core.StepWait && !s.waitUntil.IsZero() {
		animating = true
		wait = uint32(max(1, time.Until(s.waitUntil).Milliseconds()))
	}
	if s.scriptMenu {
		animating = false
		wait = 0
	}
	var modes uint32
	if s.auto {
		modes |= core.PlaybackModeAuto
	}
	if s.skip {
		modes |= core.PlaybackModeSkip
	}
	return core.State{BackLogActive: s.panel.page == "backlog", PlaybackModes: modes, HostRequest: s.request, HostRequestSerial: s.requestSerial, ReplayActive: s.parent != nil, Animating: animating, WaitMs: wait, PC: uint32(s.pc), EngineMessageWindow: true, MessageWindowVisible: s.panel.page == "" && s.showLine(), SkipUnread: !s.readOnly, AutoWait: s.speed, CeaseSkip: s.stopSkipHere(), MessageUnread: s.unread && s.step == core.StepAwaitInput}
}

func (s *Session) Start(uint32) (core.Step, error) {
	wflSpec := s.wflSpec
	wflBook := s.wflBook
	envPath, dirPath := s.env, s.dir
	*s = Session{requestSerial: s.requestSerial, profile: s.profile, nativeStore: s.nativeStore, opening: s.opening, ui: s.ui, seen: make(map[string]bool), assets: s.assets, entry: s.entry, info: s.info, title: s.title, step: core.StepAwaitTitle, dirty: true, vars: make(map[int]int32), sceneMode: 1, clock: s.clock}
	s.wflSpec, s.wflBook, s.env, s.dir = wflSpec, wflBook, envPath, dirPath
	s.rpgContFile, s.rpgContPC, s.rpgContPending = "", 0, false
	if s.wflSpec != nil && s.wflSpec.globals && envPath != "" {
		if b, err := os.ReadFile(envPath); err == nil && len(b) == s.wflSpec.size {
			s.loadGlobalsFromBytes(b)
		}
	}
	if c := s.book; c != nil && c.cg == 0x42da48 {
		copy(s.selectorBank[7:27], c.onnaGlobals[:])
	}
	if s.opening != "" && !s.blockMovie {
		s.movie = s.opening
		s.step = core.StepAwaitMovie
	}
	return s.step, nil
}

func (s *Session) enter(name string, call bool) error {
	name = strings.ToLower(name)
	if !strings.HasSuffix(name, ".scr") {
		name += ".scr"
	}
	if name == ".scr" || len(s.stack) >= 64 {
		return bad
	}
	b, err := s.read("scr", name)
	if err != nil {
		return fmt.Errorf("scenario %q: %w", name, err)
	}
	if len(b) < 12 {
		return bad
	}
	next := scenario{file: name, code: b, pc: 12}
	if s.vfs != nil {
		if err = next.linkHeader(b); err != nil {
			return err
		}
	} else if string(b[:8]) != "[SCRIPT]" && string(b[:8]) != "\x01\x0c\x0d\x0a\x0c\x3b\x03\x05" {
		return fmt.Errorf("%w: ADV header %x", bad, b[:8])
	}
	if call {
		s.stack = append(s.stack, s.scenario)
	}
	if s.linkAlbum!=nil && s.linkAlbum.files[name] && s.parent==nil && s.finishedScenes!=nil {
		s.finishedScenes[name]=true
	}
	if s.seen != nil {
		s.seen[name] = true
	}
	if name == "汁初期設定.scr" || (!call && len(s.stack) == 0) {
		s.gauge = roundGauge{}
	}
	s.scenario = next
	// 连续剧情可直接跳入本迷宫的 CLEAR，不一定经过地图出口。
	// 必须等脚本成功载入后才允许开放下一张地图。
	if e := s.expedition; e != nil && e.sequel && s.parent == nil &&
		strings.HasPrefix(name, "clear_d_") && name == fmt.Sprintf("clear_d_%03d.scr", e.number) {
		e.highest = max(e.highest, min(len(e.maps), e.number+1))
	}
	return nil
}

// 这些版本的顶层脚本由标题页启动；片尾返回上层窗口。显式退出仍由
// controls 发送 StepFinished。未识别的脚本和独立解释器保留原来的终止行为。
func (s *Session) hasStoryTitle() bool {
	if s.wflSlots || s.records != nil || s.info.Version == "Kaguya WFL1" && s.layout.size == 0 || s.info.Version == "Kaguya FL03" {
		return true
	}
	if s.entry == "" || s.book == nil {
		return false
	}
	switch s.book.cg {
	case adv01Table, adv02Table, adv03Table,
		0x4e65f8, 0x51a3e0, 0x49ed18, 0x4cc410, 0x4d7b50,
		0x46c0a0, 0x49aa80, 0x4a9618:
		return true
	}
	return false
}

func (s *Session) leave() {
	if s.resumeRPGContinuation() {
		return
	}
	if n := len(s.stack); n > 0 {
		s.scenario = s.stack[n-1]
		s.stack[n-1] = scenario{}
		s.stack = s.stack[:n-1]
	} else if s.rpgNative != nil && s.dungeon != nil {
		// RPG 地牢中的独立事件脚本以 0x27 收尾且没有待恢复续点时，回到探索地图而不是退出游戏。
		s.showDungeon()
	} else if s.parent != nil {
		s.endReplay()
	} else if s.hasStoryTitle() {
		s.returnToTitle()
	} else if s.returnTarget == 1 && s.book != nil && s.book.cg == 0x42da48 {
		// 标题入口附加剧本（gun_op）异常走到 0x27 时同样回标题而非终止整个游戏。
		s.returnToTitle()
	} else if s.book != nil && s.book.story != nil && s.book.story.first != nil {
		// SCD1 的剧情日循环（day_chk.scr）用 0x0c 无栈链式切到各 dayXX 子脚本，栈底为空时
		// 子脚本末尾 0x27 不能走 StepFinished（Flutter 宿主将 5 视为整个游戏会话终止）。
		// 实测所有普通日事件均以 0x40（回车站地图 firstRailMap）或 0x0c（回 day_chk/my_roomn）收尾，
		// 唯一裸 0x27 收尾的是 day21.scr（バッドエンド，vars[12]=102），结束后应回标题而非退出游戏。
		s.returnToTitle()
	} else {
		s.step = core.StepFinished
		s.dirty = true
	}
}

func (s *Session) fail(err error) (core.Step, error) {
	s.step = core.StepFaulted
	s.last = fmt.Sprintf("kaguya: %s +%#x: %v", s.file, s.pc, err)
	return s.step, errors.New(s.last)
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	if s.scriptMenu {
		// 脚本触发的系统窗口是模态的：窗口未关回舞台前不执行下一条指令，
		// 关回舞台后从原 PC 继续（例如 title.scr 回到选项循环）。
		if s.panel.page != "" {
			return core.StepWait, nil
		}
		s.scriptMenu = false
		s.step = core.StepContinue
	}
	if s.step == core.StepWait && !s.waitUntil.IsZero() {
		if !s.skip && time.Now().Before(s.waitUntil) {
			return s.step, nil
		}
		s.waitUntil = time.Time{}
		s.step = core.StepContinue
	}
	if s.tickTimedGame() && s.step == core.StepWait {
		return s.step, nil
	}
	if s.step == core.StepWait && !s.transition.start.IsZero() {
		if !s.skip && time.Since(s.transition.start) < s.transition.duration() {
			return s.step, nil
		}
		s.finishEffect()
	}
	if budget == 0 {
		budget = 4096
	}
	for ; budget > 0 && s.step == core.StepContinue; budget-- {
		// Count across host calls so a corrupt back-edge cannot busy-loop
		// indefinitely by exhausting a single dispatch budget each tick.
		s.idle++
		if s.idle > 100000 {
			return s.fail(errors.New("scenario loop without input"))
		}
		if s.pc == len(s.code) {
			// SCD2 mode 9 的 tcom/nakPlug 子脚本直接读完字节时，也按子脚本返回小游戏处理。
			if s.leaveRailway2Script() {
				continue
			}
			// 电车小游戏内部响应脚本若直接结束字节而未显式执行 0x27，
			// 同样返回小游戏回合结算，避免 s.leave() 把主 Session 置为 Finished。
			if s.leaveTrainResponseScript() {
				continue
			}
			s.leave()
			continue
		}
		if s.pc < 0 || s.pc > len(s.code)-4 {
			return s.fail(bad)
		}
		var err error
		if s.vfs == nil {
			err = s.adv()
		} else {
			err = s.link()
		}
		if err != nil {
			if s.parent != nil {
				s.endReplay()
				return s.step, err
			}
			return s.fail(err)
		}
	}
	if s.step == core.StepAwaitTitle && s.hasStoryTitle() {
		// 结局解锁应在显示标题时已经落盘，不能依赖玩家再打开菜单或正常退出。
		if err := s.flushProgress(); err != nil {
			return s.step, err
		}
	}
	if s.step != core.StepContinue {
		s.idle = 0
		if s.pendingLine {
			s.pendingLine = false
			if s.step != core.StepAwaitInput {
				s.line = core.TextState{}
			}
			s.dirty = true
		}
	}
	return s.step, nil
}

func (s *Session) message(speaker, text string) {
	if text == "" {
		return
	}
	// 同一句再次出现时才算已读，回想与读档预览不应污染正式剧情的已读记录。
	if s.readLines != nil {
		key := position{s.file, s.pc}
		s.unread = !s.readLines[key]
		if s.parent == nil {
			s.readLines[key] = true
		}
	}
	s.line = core.TextState{Speaker: speaker, Text: strings.ReplaceAll(text, "\r\n", "\n"), Awaiting: 1}
	s.review.append(reviewLine{speaker, s.line.Text, s.clip})
	s.startText()
	s.step = core.StepAwaitInput
	s.dirty = true
}

// The host requests option 1 during skip. Avoid extracting clips that
// the player would discard before its next frame.
func (s *Session) SetOption(key uint32, enabled bool) {
	switch key {
	case 0:
		// 原版 SetOption(0) 切换消息窗显隐（单元测试直接依赖 hidden 语义）；
		// Flutter 侧的 showMessageFrame 同步在桥接层按子引擎隔离，不再误调到这里。
		s.pauseText()
		s.hidden = !enabled
		s.dirty = true
	case 3:
		// Flutter 退出系统历史页时通知引擎同步关闭自绘履历窗。
		if s.panel.page == "backlog" {
			s.openPanel("")
		}
		return
	case 2:
		s.auto = enabled
		if enabled && s.voice && s.voiceEnd.IsZero() {
			s.timeVoice(s.clip)
		}
		s.dirty = true
	case 1:
		s.dirty = true
		s.skip = enabled
		if enabled && (s.nativeOptions.flags == 0 || s.muteSkipVoice) {
			s.queue(4, "")
		}
	}
}

func (s *Session) CurrentMovie() string { return s.movie }

// EngineVariant 区分 brand=kaguya 下的 classic 与 gamesys/VRM 子引擎，供宿主隔离交互策略。
func (s *Session) EngineVariant() string { return "kaguya-classic" }

// HandleBack 处理 Android 返回手势：先关引擎面板/历史，其次退回想或地点，剧情中打开
// 系统菜单；已在标题顶层时返回未消费交由宿主确认退出，避免误退整个游戏。
func (s *Session) HandleBack() (bool, core.Step, error) {
	if s.panel.page == "" && s.world != nil && s.world.dungeon && s.expedition != nil {
		st, err := s.dungeonBack()
		return true, st, err
	}
	if s.panel.page != "" || s.parent != nil || (s.town != nil && s.town.place >= 0) || s.camera.active || s.clinic.active || s.railway2Active() || s.campus.active && s.campus.mode != "" && s.campus.mode != "map" {
		st, err := s.PressKey(27)
		return true, st, err
	}
	if s.step == core.StepAwaitInput {
		if s.hidden {
			s.hidden = false
			s.dirty = true
			return true, s.step, nil
		}
		st, err := s.PressKey(27)
		return true, st, err
	}
	if s.step == core.StepAwaitChoice {
		return true, s.step, nil
	}
	return false, s.step, nil
}
func (s *Session) FinishMovie() (core.Step, error) {
	if s.movie != "" {
		s.movie = ""
		s.step = core.StepAwaitTitle
		s.dirty = true
	}
	return s.step, nil
}

func (s *Session) Advance() (core.Step, error) {
	if s.step == core.StepWait && !s.waitUntil.IsZero() {
		s.waitUntil = time.Time{}
		s.step = core.StepContinue
		s.dirty = true
		return s.step, nil
	}
	if s.tickTimedGame() {
		return s.step, nil
	}
	if s.step == core.StepWait && !s.transition.start.IsZero() {
		if !s.blockEffectSkip || s.skip { s.finishEffect() }
		return s.step, nil
	}
	if s.panel.page != "" {
		return s.step, nil
	}
	if s.step == core.StepAwaitMovie {
		return s.FinishMovie()
	}
	if s.hidden {
		s.hidden = false
		s.dirty = true
		return s.step, nil
	}
	if s.railway2Active() {
		s.tickRailway2(time.Now())
		return s.step, nil
	}
	if s.step == core.StepAwaitInput {
		if !s.keepVoice || s.effectOptions.repeatVoice {
			s.queue(4, "")
		}
		s.revealVoiceWindow()
		s.clip = ""
		s.pendingLine = true
		s.step = core.StepContinue
	}
	return s.step, nil
}

func (s *Session) Choose(i uint32) (core.Step, error) {
	if s.campusModalActive() && s.panel.page == "" {
		// 窃盗等模态窗口用专用点击协议，不消费普通对话选项也不报错。
		return s.step, nil
	}
	if s.step != core.StepAwaitChoice || uint64(i) >= uint64(len(s.options)) || s.options[i].Disabled {
		return s.step, errors.New("kaguya: invalid choice")
	}
	if s.rpgNative != nil {
		// 原生 0x0b 选项确认才写 SELSAVE.DAT；迷宫/战斗界面按钮不触发选择返回档。
		if s.world == nil || !s.world.dungeon {
			s.writeRPGSelectionSnapshot()
		}
	}
	if s.world != nil {
		return s.chooseWorld(int(i))
	}
	if s.town != nil {
		return s.chooseClinicPlace(int(i))
	}
	if s.focusRound.active {
		s.focusPointer(3)
		return s.step, nil
	}
	if len(s.routes) > 0 {
		return s.travel(i)
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	s.vars[s.dest] = s.options[i].Value
	s.options = nil
	s.step = core.StepContinue
	s.dirty = true
	return s.step, nil
}

func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	if s.railway2Active() && s.panel.page == "" {
		if s.railway2Pointer(op, x, y) {
			return s.step, nil
		}
	}
	// 倒计时可以在手指松开前结束。旧手势的 tap 不能落到下一句对白或下一局。
	if s.discardGameUp {
		switch op {
		case 1:
			s.discardGameUp = false
		case 2, 3, 7:
			s.discardGameUp = false
			return s.step, nil
		case 6:
			return s.step, nil
		}
	}
	// 窃盗/職員室/角色信息/结局 CG 原版窗口全屏接管输入（存读档面板打开时除外）。
	if s.campusModalActive() && s.panel.page == "" {
		return s.campusWindowPointer(op, x, y)
	}
	if s.panel.page == "" && s.train != nil && (s.trainRunning() || op == 4 && s.world != nil) {
		return s.trainPointer(op, y)
	}
	if s.panel.page == "" && s.world != nil && s.world.places != nil {
		return s.placePointer(op, x, y)
	}
	if op == 4 && s.panel.page == "" && s.world != nil && s.world.stationOpen {
		return s.PressKey(27)
	}
	if s.town != nil && s.panel.page == "" {
		return s.clinicMapPointer(op, x, y)
	}
	if s.menuGesture(op, x, y) {
		return s.PressKey(27)
	}
	if s.focusRound.active {
		if op == 4 && s.parent != nil {
			s.endReplay()
			return s.step, nil
		}
		s.focusPointer(op)
		return s.step, nil
	}
	if op == 7 {
		if s.down || s.focus != "" || s.gameHeld {
			s.down, s.focus, s.gameHeld = false, "", false
			s.dirty = true
		}
		// 系统取消不会再发松开事件。限时玩法还持有自己的按下状态，
		// 必须让它们收到取消，否则下一次按下会沿用上次的拖动起点。
		if s.panel.page != "" || (!s.camera.active && !s.clinic.active) {
			return s.step, nil
		}
	}
	if s.panel.page == "settings" && s.dialogPointer(op, x, y) {
		return s.step, nil
	}
	if s.panel.page == "" && (s.camera.active || s.clinic.active) {
		switch op {
		case 1:
			s.gameHeld = true
		case 2, 3, 7:
			s.gameHeld = false
		}
		if op == 4 {
			if s.parent != nil {
				held := s.gameHeld
				s.endReplay()
				s.discardGameUp = held
			} else if s.camera.active {
				s.finishCamera()
			} else {
				s.playClinic()
			}
		} else if s.camera.active {
			s.cameraPointer(op)
		} else {
			s.clinicPointer(op, int(x), int(y))
		}
		return s.step, nil
	}
	// op 6 是触屏/触控板拖动。在回溯、存读档、鉴赏页里按位移增量翻页，
	// 并清除按钮按下态，避免松手时误触拖动起点处的按钮。
	if op == 6 {
		switch s.panel.page {
		case "backlog":
			dy := y - s.lastDragY
			s.down, s.focus = false, ""
			maxOff := s.reviewMaxOffset()
			unit := max(1, s.info.Height/12)
			steps := int(dy) / unit
			if steps != 0 {
				s.lastDragY += int32(steps * unit)
				p := &s.panel
				p.offset = min(max(0, maxOff), max(0, p.offset+steps))
				s.dirty = true
			}
			return s.step, nil
		case "save", "load", "gallery", "replay", "clinic":
			dy := y - s.lastDragY
			s.lastDragY = y
			s.down, s.focus = false, ""
			if int(dy) < -s.info.Height/6 {
				s.panelAction("next")
			} else if int(dy) > s.info.Height/6 {
				s.panelAction("prev")
			}
			return s.step, nil
		}
	}
	if op == 1 {
		s.lastDragY = y
	}
	if op == 0 || op == 1 || op == 2 || op == 3 || op == 4 {
		key := ""
		if op == 0 || op == 1 {
			for _, r := range s.TitleMenu() {
				if r.Enabled && x >= r.X && y >= r.Y && uint32(x-r.X) < r.Width && uint32(y-r.Y) < r.Height {
					key = r.Key
					break
				}
			}
		}
		down := op == 1
		if s.focus != key || s.down != down {
			s.focus, s.down = key, down
			s.dirty = true
		}
	}
	if op == 4 && s.panel.page == "settings" && s.panel.deleteConfirm != "" {
		_ = s.panelAction("delete:cancel")
		return s.step, nil
	}
	if op == 4 && s.panel.page == "extras" {
		s.openPanel("")
		return s.step, nil
	}
	if op == 4 && s.panel.page != "" {
		page := s.panel.page
		st, err := s.SelectTitleItem("back")
		if s.panel.page == page {
			return s.ClosePanel()
		}
		return st, err
	}
	if op == 4 && s.parent != nil {
		s.endReplay()
		return s.step, nil
	}
	if op == 4 && s.step == core.StepAwaitTitle {
		return s.PressKey(27)
	}
	if op == 4 && s.step == core.StepAwaitInput {
		s.pauseText()
		s.hidden = !s.hidden
		s.dirty = true
	}
	if op != 3 {
		return s.step, nil
	}
	// 命中禁用项（未解锁缩略图、空存档位等）时也要吞掉点击，不能穿透成 Advance。
	for _, r := range s.TitleMenu() {
		if x >= r.X && y >= r.Y && uint32(x-r.X) < r.Width && uint32(y-r.Y) < r.Height {
			return s.SelectTitleItem(r.Key)
		}
	}
	return s.advanceFromInput()
}

// advanceFromInput 处理玩家的一次剧情推进点击/按键：文字仍在逐字显示时先补全当前行并留在
// StepAwaitInput，避免第一下点击直接跳句漏看后半句。Advance() 保留直接推进语义，
// 解释器内部与既有单测（依赖立即进入 StepContinue）不受影响。
func (s *Session) advanceFromInput() (core.Step, error) {
	if s.textPending() {
		s.visibleRunes = s.totalRunes
		s.pauseText()
		s.dirty = true
		return s.step, nil
	}
	return s.Advance()
}

func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	if s.focus != "" {
		s.focus = ""
		s.down = false
		s.dirty = true
	}
	if s.parent != nil && key == "endReplay" {
		s.endReplay()
		return s.step, nil
	}
	if key == "menu" && s.panel.page == "" && s.parent == nil && s.systemMenuAvailable() {
		err := s.panelAction(key)
		return s.step, err
	}
	if strings.HasPrefix(key, "msg.") || s.panel.page != "" || s.step == core.StepAwaitTitle && key != "start" {
		// CAPI 可直接传入字符串。先在当前页核对范围及可用状态，禁止跨页触发隐藏命令。
		for _, item := range s.TitleMenu() {
			if item.Key == key && item.Enabled {
				if strings.HasPrefix(key, "msg.") {
					err := s.toolAction(key[4:])
					return s.step, err
				}
				err := s.panelAction(key)
				return s.step, err
			}
		}
		return s.step, nil
	}
	if s.step == core.StepAwaitTitle && key == "start" {
		if s.book != nil && s.book.cg == 0x49aa80 && s.book.story != nil {
			s.chooseProtagonist("bgselect")
			if s.protagonists != nil {
				s.offer("祐一郎", "init", 23, 0)
				s.offer("浩巳", "init", 23, 1)
				s.showMap("bg_", "bgselect")
				return s.step, nil
			}
		}
		if s.book != nil && s.book.cg == 0x42da48 && s.book.story != nil {
			s.chooseProtagonist("select")
			if s.protagonists != nil {
				s.offer("悠", "init", 3, 0)
				s.offer("浩巳", "init", 3, 1)
				s.showMap("bg_", "select")
				return s.step, nil
			}
		}
		if s.book != nil && s.book.prologue {
			if reg, _, _ := s.book.linkPrologue(); reg != 0 {
				s.vars[reg] = 1
			}
		}
		if err := s.enter(s.entry, false); err != nil {
			return s.fail(err)
		}
		s.dirty = true
		s.step = core.StepContinue
		return s.step, nil
	}
	if s.step == core.StepAwaitChoice {
		// key 形如 choice:N，其中 N 才是选项序号。不能拿 TitleMenu() 切片的
		// 下标 i 当选项序号：当标题菜单同时暴露 msg.* 工具按钮或地图按钮时，
		// 切片下标和选项下标会错位，点第一个选项却选了后面第 N 项。
		for _, r := range s.TitleMenu() {
			if key != r.Key || !r.Enabled {
				continue
			}
			if !strings.HasPrefix(r.Key, "choice:") {
				continue
			}
			n, err := strconv.Atoi(r.Key[len("choice:"):])
			if err != nil || n < 0 || n >= len(s.options) {
				return s.step, nil
			}
			return s.Choose(uint32(n))
		}
	}
	return s.step, nil
}

// OpenBacklog 由宿主历史入口（工具栏或宿主请求 "backlog"）调用，打开引擎自己
// 绘制的历史面板，而不是让 Flutter 再叠一层通用历史列表。
func (s *Session) OpenBacklog() {
	if s.parent != nil || s.step == core.StepAwaitMovie {
		return
	}
	if s.panel.page != "backlog" {
		s.openPanel("backlog")
	}
}

// ClosePanel 关闭当前游戏内面板并返回进入前的画面。只关闭非模态面板，
// 不给回想会话或小游戏触发取消副作用。
func (s *Session) ClosePanel() (core.Step, error) {
	if s.panel.page == "" {
		return s.step, nil
	}
	if s.panel.partsAlbum != nil || s.panel.page == "advanced" || s.panel.page == "speakers" {
		// 设置子页返回上级设置页，与界面上的“返回”按钮一致。
		return s.SelectTitleItem("back")
	}
	s.openPanel("")
	return s.step, nil
}
