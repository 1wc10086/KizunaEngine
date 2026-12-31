package session

// hostBridge 实现 vm.Host：把 VM 的请求落到会话状态上。
//
// 这是唯一定义"等待/点击/选择/时间"语义的地方。VM 只调用接口，
// 会话只被 capi 在 handle.mu 下调用，因此这里不需要锁。

import (
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// 等待类别：对应原引擎的 VmWait。
type waitKind uint8

const (
	waitNone      waitKind = iota
	waitMessage            // 等玩家点击推进对白
	waitKey                // 等任意键/点击（TIMEWAIT_KEY、WIPE 可选）
	waitTime               // 等固定毫秒
	waitSelection          // 等选择肢
	waitModal              // 等系统模态（存读档确认等）
	waitWipe
	waitMovie
	waitAudio
	waitCounter
	waitEvent // INTEVENT/MASK/SCREEN 等事件动画等待（formstate.go）
	waitGroup // OBJBTNGROUP.SEL 选择等待（groupwait.go）
	waitEmote
	waitMovieObject // OBJECT.CREATE_MOVIE_WAIT / WAIT_MOVIE(_KEY) 等待（见 movie.go）
	waitStage       // 舞台效果与震屏等待
	waitScreenQuake
	waitPCMEvent
)

type hostBridge struct {
	s *Session

	globals *vm.Globals
	forms   *formState // 表单共享状态（见 formstate.go）
	auto    autoMode
	// SCRIPT 表单共享状态与 EXCALL 独立字体状态（见 script.go）。
	script     scriptState
	excallFont excallFontState

	stack             []vm.Value
	readFlagRequested bool
	readFlagWindow    *mwndTextState
	choiceReadFlag    *pendingReadFlag

	// 时间与等待。
	waitUntil             time.Time
	timeWaitKey           bool
	timeWaitResult        bool
	wipeWaitKey           bool
	wipeWaitResult        bool
	wipeWaitStage         *stage.Runtime
	clearMessageOnAdvance bool
	// waitMwnd 是当前消息等待持有的真实窗状态（可能是显式 EXCALL 非主窗）。
	// pressAdvance/清窗按它操作，不再重新找回主窗（见 reveal_wait.go）。
	waitMwnd                       *mwndTextState
	pointerDown                    bool
	pointerStage                   *stage.Runtime
	pointerOnChoice                bool
	emotePlaying                   func() bool
	emoteWaitKey, emoteWaitReturns bool
	stageWait                      stage.StageWaitRequest
	screenQuakeWait                screenQuakeWait
	pcmEventWait                   pcmEventWait
	waitKind                       waitKind
	procGen                        uint64
	blockGen                       uint64
	// pendingButtons holds decisions that cannot run during the current wait.
	pendingButtons []stage.ButtonHit
	buttonWaits    []buttonCallerWait
	// movieObjWait 是对象影片等待（CREATE_MOVIE_WAIT/WAIT_MOVIE(_KEY)）。
	movieObjWait struct {
		stage, idx int32
		serial     uint32
		keySkip    bool
		returns    bool
		active     bool
		realTime   bool // CREATE_MOVIE 的 real_time 具名参：按墙钟到期
		loop       bool
		durationMS uint32
		startedAt  time.Time
	}
	// 上次悬停刷新时的指针与舞台修订（无变化时跳过全树命中搜索）。
	hoverX, hoverY int32
	hoverRev       uint64
	hoverRefreshed bool
	hoverStage     *stage.Runtime

	lastMouseMove    time.Time
	mouseCursorEpoch time.Time
	mouseCursor      mouseCursorSelection

	// 输入状态。
	selectedChoice int32
	hasChoice      bool
	// 键盘焦点（waitSelection/title 时箭头导航，见 inputstate.go）。
	focusIndex int
	// TIMEWAIT_KEY 的 down-up 配对：keydown 边沿置位，松开推进才算数。
	keyDownSeen bool
	// KEYLIST.WAIT_FORCE 的 skip 豁免（skip 不释放强制等待）。
	waitKeyForce bool
	// 宿主菜单等待（save/load/backlog/title 回退菜单，见 fallback_menu.go）。
	hostMenuWait *hostMenuWaitState
	// 给宿主的请求（settings/save/load/backlog/exit/url:…）+ 单调 serial。
	hostRequest       string
	hostRequestSerial uint32
	// gameEnded 在 SYSCOM.END_GAME 被确认并 Halt 后置位，区分"真结束"
	// 与"子画面 EOF 停机"：前者停在 Finished，后者回标题场景（见
	// session.go shouldAutoReturnToMenu)。读档恢复后由泵清除。
	gameEnded bool
	// TextRuns 缓存（见 textruns.go）：textRev 在文本变化时递增。
	textRev          uint64
	cachedRuns       []core.TextRun
	cachedRunsRev    [2]uint64
	cachedRunsReveal int
	cachedFontStyle  [2]int64
	cachedSnapRev    uint64
	engineWindow     bool
	// WIPE 旧场景文字快照（见 textruns.go captureWipeOldRuns）：
	// 擦除开始那一拍保存上一帧 runs 里 target 分区的一份，
	// 旧场景离屏 pass 因此能与新区做真实交叉淡化。
	wipeOldRuns       []core.TextRun
	wipeOldStoryText  []bool
	cachedStoryText   []bool
	wipeWasActive     bool

	// 消息：unreadFlag 是"当前这句在显示前是未读"，与参考实现的 MessageUnread 对应。
	unreadFlag                                          bool
	readFlags                                           map[readFlag]struct{}
	messageVisible                                      bool
	sceneTitle                                          string
	rngState                                            uint32
	audioEvents                                         []core.AudioEvent
	movie                                               movieState
	sound                                               soundState
	counters                                            []counter
	counterClock                                        time.Time
	counterWait                                         counterThreshold
	timeStop, counterTimeStop                           bool
	skipPressed, skipDisabled, skipUnread, hideMessages bool
	// skipByTrigger 是 SCRIPT.SET_SKIP_TRIGGER 的激活态（Rust
	// skip_because_skip_trigger）；armed 标志是 script.skipTrigger，由点击提升。
	skipByTrigger bool

	// 选择肢（表单实现写入）。
	choicesList         []core.Choice
	choiceCanCancel     bool
	choiceClosesMessage bool
	lastChoiceText      string

	// scriptNeedsPump 表示"宿主事件唤醒了脚本，下一帧必须继续泵"。
	// 输入、等待结束、加载完成都会置位；pumpVM 消费后清零。
	scriptNeedsPump bool
	// resumeAfterRedraw 是 ProcDisp/ProcFrame 的语义：先呈现一帧，下一帧再继续脚本。
	resumeAfterRedraw bool
	backlogView        backlogViewState
	latestBacklogCheckpoint backlogSaveID
	backlogCheckpoints map[backlogSaveID]*vm.ResumePoint
	pendingBacklogCheckpoint *backlogSaveID
	stopDecideHeld     bool
	autoSkipNeedsInput bool
	configRevision    uint64
	configSample      nativeConfigSample
	configSampleValid bool
	// revealPending 表示刚刚接受了一次"只补全逐字显示、不推进脚本"的点击。
	// 宿主据此（f143）等到补全后的收尾帧真正上屏再放行下一次推进输入；否则
	// 连续两次快速点击会把"显示整句"和"进入下一句"叠在同一拍，玩家错过台词。
	// 每拍 RunPlaybackFrame 开头复位，只有本拍确实发生补全时才置真。
	revealPending bool
}

func newHostBridge(s *Session) *hostBridge {
	return &hostBridge{
		s: s, globals: vm.NewGlobals(), forms: newFormState(), messageVisible: true,
		auto: newAutoMode(), script: newScriptState(), excallFont: newExcallFontState(),
		sound:            soundState{bgmVolume: 255, seVolume: 255, voiceVolume: 255},
		mouseCursorEpoch: time.Now(),
	}
}

// --- vm.Host -------------------------------------------------------------

func (h *hostBridge) WaitPoll() bool {
	h.restoreButtonCallerWait()
	return h.waitKind != waitNone
}

func (h *hostBridge) BlockGeneration() uint64 { return h.blockGen }
func (h *hostBridge) ProcGeneration() uint64  { return h.procGen }

func (h *hostBridge) RequestProcBoundary(kind vm.ProcKind) {
	h.procGen++
	switch kind {
	case vm.ProcDisp, vm.ProcFrame:
		// 这两类边界要求"先呈现一帧"：宿主呈现后下一帧再继续脚本。
		h.resumeAfterRedraw = true
		if kind == vm.ProcDisp && h.forms.captureForTweet {
			h.materializeTweetCapture()
		}
	case vm.ProcSelection:
		h.waitKind = waitSelection
		h.blockGen++
	}
}

func (h *hostBridge) StackPush(v vm.Value) { h.stack = append(h.stack, v) }

func (h *hostBridge) StackPop() (vm.Value, bool) {
	n := len(h.stack)
	if n == 0 {
		return vm.Value{}, false
	}
	v := h.stack[n-1]
	h.stack[n-1] = vm.Value{}
	h.stack = h.stack[:n-1]
	return v, true
}

func (h *hostBridge) StackClear() {
	clear(h.stack)
	h.stack = h.stack[:0]
}
func (h *hostBridge) StackLen() int { return len(h.stack) }

func (h *hostBridge) TakeReadFlagRequest() bool {
	requested := h.readFlagRequested
	h.readFlagRequested = false
	return requested
}

type readFlag struct {
	scene  int
	number int32
}

type pendingReadFlag struct {
	readFlag
	sceneName string
	count     int
}

func (h *hostBridge) SubmitReadFlagNo(no int32) {
	window := h.readFlagWindow
	h.readFlagWindow = nil
	if no < 0 || h.s == nil || h.s.vm == nil {
		return
	}
	flag := pendingReadFlag{
		readFlag: readFlag{scene: h.s.vm.SceneNo(), number: no},
		sceneName: h.s.vm.SceneName(), count: h.s.vm.ReadFlagCount(),
	}
	_, alreadyRead := h.readFlags[flag.readFlag]
	row := h.s.nativeSave.readRow(flag.sceneName, flag.count)
	alreadyRead = alreadyRead || int(no) < len(row) && row[no] != 0
	if h.unreadFlag == alreadyRead {
		h.unreadFlag = !alreadyRead
		h.invalidateSystemButtons()
	}
	if !alreadyRead && !h.allowsUnreadSkip() {
		h.stopReadSkip()
	}
	h.updateAutoSkip()
	if h.waitKind == waitSelection {
		h.choiceReadFlag = &flag
		return
	}
	if window == nil {
		window = h.currentMwndText()
	}
	// The flag drives the current skip gate immediately, but the scene
	// becomes read only at the message's clear/close boundary.
	window.readStock = append(window.readStock, flag)
}

func (h *hostBridge) commitReadFlag(flag pendingReadFlag) {
	if h.readFlags == nil {
		h.readFlags = make(map[readFlag]struct{})
	}
	h.readFlags[flag.readFlag] = struct{}{}
	row := h.s.nativeSave.readRow(flag.sceneName, flag.count)
	if no := int(flag.number); no < len(row) && row[no] == 0 {
		row[no] = 1
		h.s.nativeSave.readDirty = true
	}
}

func (h *hostBridge) commitWindowReadFlags(window *mwndTextState) {
	for _, flag := range window.readStock {
		h.commitReadFlag(flag)
	}
	window.readStock = window.readStock[:0]
}

func (h *hostBridge) DiscardReadFlagNoRequest() {
	// 旧 ABI 无尾随 read-flag：丢弃请求即可，绝不能提交伪造编号（Rust 同）。
	h.readFlagRequested = false
	h.readFlagWindow = nil
}

func (h *hostBridge) TakePendingSelPointResult() (int32, bool) {
	if !h.hasChoice {
		return 0, false
	}
	h.hasChoice = false
	return h.selectedChoice, true
}

func (h *hostBridge) TickFrame() {
	now := time.Now()
	h.tickSelbtn(now)
	h.tickCounters(now)
	h.tickFormEvents(now)
	h.tickGroupWait()
	h.tickFrameActions()
	h.updateReveal(now)
	h.syncMwndDecorations(now)
	h.tickPCMEvents(now)
	h.tickPCMCHResume(now)
	h.tickBGMResume(now)
	h.tickMovieObjectRealTime(now)
	h.tickMovieWait(now)
	// skip 释放：TIMEWAIT/TIMEWAIT_KEY 与非强制 KEYLIST.WAIT 立即结束（Rust wait.rs poll 同序）。
	if h.scriptSkipping() {
		if h.waitKind == waitWipe && h.wipeWaitStage != nil && h.wipeSkipEnabled() {
			h.wipeWaitStage.EndWipe()
			h.endWipeWait(0)
		} else if h.waitKind == waitTime {
			h.endTimeWait(0)
		} else if h.waitKind == waitKey && !h.waitKeyForce {
			h.endWaitKey(0)
		}
	}
	if h.waitKind == waitEmote && !h.emotePlaying() {
		h.finishEmoteWait(0)
	}
	if h.sound.bgmState == bgmFading && !now.Before(h.sound.bgmFadeUntil) {
		if h.sound.bgmPending == bgmPendingPause {
			h.finishBGMPause()
		} else {
			h.stopBGM()
		}
	}
	if h.waitKind == waitAudio && !h.sound.blocked() {
		h.endAudioWait(0)
	}
	if h.s.stage != nil {
		h.syncFrameEffects()
		// 主舞台受 TIME_STOP/STAGE_TIME_STOP 门控；EXCALL 独立舞台按原版
		// eng_frame.cpp 始终推进（Config 动画叠在故意冻结的正文场景上也要动）。
		stageStopped := h.timeStop || h.script.stageTimeStop
		skipping := h.scriptSkipping()
		h.tickStageRuntime(h.s.stage, now, !stageStopped, skipping)
		if h.s.excall != nil {
			h.tickStageRuntime(h.s.excall, now, true, skipping)
		}
		if h.waitKind == waitWipe && (h.wipeWaitStage == nil || !h.wipeWaitStage.Wiping()) {
			h.endWipeWait(0)
		}
	}
	if h.waitKind == waitTime && !now.Before(h.waitUntil) {
		h.endTimeWait(0)
	}
	h.tickStageWait()
	h.tickScreenQuakeWait()
}

// tickStageRuntime 推进一个舞台形态的时间相关状态。running=false 时 GAN
// 时钟冻结（主舞台在 TIME_STOP/STAGE_TIME_STOP 期间）；EXCALL 舞台传 true，
// 使其动画独立于正文的停止门控（原版时钟）。
func (h *hostBridge) tickStageRuntime(rt *stage.Runtime, now time.Time, running, skipping bool) {
	if rt == nil {
		return
	}
	rt.TickWipe(now)
	rt.TickGAN(now, running, skipping)
	rt.TickEmote()
	rt.TickWorlds()
	rt.TickMeshes()
	rt.TickMovies()
}

func (h *hostBridge) SyncScriptInputFromRuntime() {}
func (h *hostBridge) BeginInputFrame()            { h.beginInputFrame() }
func (h *hostBridge) InputNextFrame()             {}

func (h *hostBridge) Globals() *vm.Globals { return h.globals }

func (h *hostBridge) SetMessage(text string) {
	if text == "" {
		return
	}
	h.appendMessageText(text)
	h.readFlagWindow = h.currentMwndText()
	h.beginRevealOnlyWaitIfNeeded()
}

func (h *hostBridge) SetName(name string) {
	// 名字切换先封口回想缓冲（上一句完结），再换人（见 setMwndName）。
	h.setMwndName(name)
	h.s.revealChrkoeName(name)
}

func (h *hostBridge) MarkRuntimeLoadCompleted() {}

// --- 会话侧操作 -------------------------------------------------------------

// pressAdvance 把"玩家点击"作为一次推进：消息等待解除，脚本继续。
func (h *hostBridge) pressAdvance() {
	if !h.stopPlaybackOnDecide() {
		h.advanceWait(true)
	}
}

func (h *hostBridge) advanceWait(manual bool) {
	// 宿主回退菜单（save/load/backlog/title）被点掉即视为已选/取消，恢复脚本
	// （save agent 在桥接 Save/Load 后也走同一清理，见 afterHostSlotAction）。
	if h.hostMenuWait != nil {
		h.clearHostMenuWait()
		h.scriptNeedsPump = true
		return
	}
	if manual && h.showUserHiddenMwnd() {
		return
	}
	// SET_STOP_SKIP_BY_KEY_DISABLE：跳过进行中点击不停跳（Rust
	// stop_read_skip_by_decide_down 的 !not_stop_skip_by_click 条件）。
	if manual && h.scriptSkipping() && h.script.notStopSkipByClick &&
		(h.waitKind == waitMessage || h.waitKind == waitKey) {
		return
	}
	// SCRIPT.SET_SKIP_TRIGGER：armed 标志被本次点击提升为持续 skip（Rust
	// process_script_skip_trigger_decide 置 skip_because_skip_trigger）。
	if manual {
		if h.script.skipTrigger {
			h.skipByTrigger = true
		}
		h.script.skipTrigger = false
	}
	// 逐字揭示中先补全本句、不推进（Rust decide 先 reveal_message_now 再等下一次）；
	// skip 时两步并一步，避免跳过被逐字显示拖成两拍一句。
	// 目标取等待持有的真实窗状态（可能是显式 EXCALL 非主窗），没有则回落主窗。
	if h.waitKind == waitMessage || h.waitKind == waitKey {
		st := h.waitMwnd
		if st == nil {
			st = h.currentMwndText()
		}
		if st.revealLen < textRuneCount(st.text) {
			if manual && h.script.notSkipMsgByClick && !h.scriptSkipping() {
				return
			}
			st.revealAll()
			h.textRev++
			if !h.scriptSkipping() {
				// 本次点击只完成逐字显示：通知宿主的输入屏障等收尾帧上屏。
				// skip 时会紧接着推进脚本，不能置位（否则会白等一拍）。
				h.revealPending = true
				h.scriptNeedsPump = true
				return
			}
		}
	}
	if h.waitKind == waitMessage || h.waitKind == waitKey {
		st := h.waitMwnd
		if st == nil {
			st = h.currentMwndText()
		}
		st.revealWait.finish()
		h.waitKind = waitNone
		h.waitKeyForce = false
		h.blockGen++
		if h.clearMessageOnAdvance {
			main := h.mwndStateIsMainCurrent(st)
			if main {
				h.flushBacklogLine()
			}
			// 只有主舞台当前窗推进才镜像清 s.text/s.speaker。
			h.clearMwndTextState(st, main)
			h.clearMessageOnAdvance = false
			// Rust clear_current_mwnd_after_wait → clear_script_trigger_skip：
			// R/PAGE 清窗边界结束一次 script-trigger skip。
			h.skipByTrigger = false
		}
		h.waitMwnd = nil
	} else if h.waitKind == waitTime && h.timeWaitKey {
		// TIMEWAIT_KEY 要 down-up 配对：只有本次等待期间记过 keydown 才放行。
		if h.keyDownSeen {
			h.endTimeWait(1)
		}
	} else if h.waitKind == waitWipe && h.wipeWaitKey {
		if h.wipeWaitStage != nil {
			h.wipeWaitStage.EndWipe()
		}
		h.endWipeWait(1)
	} else if h.waitKind == waitMovie && h.movie.skip {
		h.endMovie(1)
	} else if h.waitKind == waitMovieObject && h.movieObjWait.keySkip {
		h.endObjectMovieWait(1)
	} else if h.waitKind == waitEmote && h.emoteWaitKey {
		h.finishEmoteWait(1)
	} else if h.waitKind == waitStage && h.stageWait.KeySkip && h.keyDownSeen {
		h.stageWait.Finish()
		h.finishStageWait(1)
	} else if h.waitKind == waitScreenQuake && h.screenQuakeWait.keySkip && h.keyDownSeen {
		h.finishScreenQuakeWait(true)
	} else if h.waitKind == waitPCMEvent && h.pcmEventWait.keySkip && h.keyDownSeen {
		h.finishPCMEventWait(1)
	} else if h.waitKind == waitAudio && h.sound.key {
		h.endAudioWait(1)
	} else if h.waitKind == waitCounter && h.counterWait.key {
		h.completeCounterWait(1)
	} else if h.waitKind == waitEvent && h.forms.eventWait != nil && h.forms.eventWait.keySkip {
		h.forms.eventWait.ev.endEvent()
		h.endEventWait(1)
	}
	h.scriptNeedsPump = true
}

// choose 记录选择结果（选择肢表单会在下一帧取出并建 selpoint）。
func (h *hostBridge) choose(index int32) {
	// SELBTN 走 0 起始下标协议，且要在 choicesList 清空之前启动决定/关闭
	// 动画并记录 lastChoiceText（SEL 仍是 1 起始，不进此分支）。
	selbtnChoice := h.waitKind == waitSelection && h.selbtnState().started
	if selbtnChoice {
		h.selbtnOnChoose(index)
	}
	if flag := h.choiceReadFlag; flag != nil {
		if index >= 0 {
			h.commitReadFlag(*flag)
		}
		h.choiceReadFlag = nil
	}
	h.selectedChoice = index
	h.hasChoice = true
	if !selbtnChoice {
		h.lastChoiceText = ""
		if result := int(index) - 1; result >= 0 && result < len(h.choicesList) {
			h.lastChoiceText = h.choicesList[result].Name
		}
	}
	if h.choiceClosesMessage {
		h.messageVisible = false
	}
	h.choicesList = nil
	h.waitKind = waitNone
	h.blockGen++
	h.scriptNeedsPump = true
	if selbtnChoice {
		h.selbtnSyncVisuals()
	}
}

// enterButtonCommand 保留旧入口签名（个别路径仍在调）：等价于在当前指针
// 位置做一次 tap 判定并立即执行/入队。新指针路径走 pointer() 内的三态。
func (h *hostBridge) enterButtonCommand() bool {
	if h.s == nil || h.s.stage == nil || h.s.vm == nil {
		return false
	}
	rt := h.s.activeButtonStage()
	if rt == nil {
		return false
	}
	hit, consumed := rt.TapButton(h.forms.mouseX, h.forms.mouseY)
	if !consumed {
		return false
	}
	h.queueOrExecuteButton(hit)
	return consumed
}

// queueOrExecuteButton allows message-window actions while the story is
// waiting for the reader. Animation, movie and modal waits keep their queue.
func (h *hostBridge) queueOrExecuteButton(hit stage.ButtonHit) {
	if !hit.Decided {
		return
	}
	if hit.SENo >= 0 && int(hit.SENo) < len(h.forms.buttonSeTemplates) {
		se := h.forms.buttonSeTemplates[hit.SENo].decideNo
		depth := h.StackLen()
		if se >= 0 {
			h.seCommand(vm.ELM_SE_PLAY_BY_SE_NO, []vm.Value{vm.IntValue(int64(se))}, false)
		}
		h.stack = h.stack[:depth]
	}
	if hit.SceneName == "" && hit.SysType == 0 {
		return
	}
	if h.waitKind != waitNone && !h.waitingForInput() {
		if len(h.pendingButtons) < 64 {
			h.pendingButtons = append(h.pendingButtons, hit)
		} else {
			core.Logf("siglus: button action queue full, dropping sysType=%d cmd=%q", hit.SysType, hit.CmdName)
		}
		return
	}
	h.dispatchButtonAction(hit)
}

func (h *hostBridge) dispatchButtonAction(hit stage.ButtonHit) {
	h.suspendButtonCallerWait()
	h.executeButtonHit(hit)
	h.restoreButtonCallerWait()
}

func (h *hostBridge) suspendButtonCallerWait() {
	if h.waitingForInput() && h.s != nil && h.s.vm != nil {
		caller := buttonCallerWait{
			depth: h.s.vm.CallStackLen(), kind: h.waitKind, window: h.waitMwnd,
			clear: h.clearMessageOnAdvance, force: h.waitKeyForce,
			autoStarted: h.auto.waitStarted, autoChars: h.auto.characters,
		}
		if caller.window != nil {
			wait := caller.window.revealWait
			caller.revealOnly = wait.phase == revealWaitReveal && !wait.keyAfterReveal
		}
		h.buttonWaits = append(h.buttonWaits, caller)
		h.waitKind, h.waitMwnd = waitNone, nil
		h.clearMessageOnAdvance, h.waitKeyForce = false, false
	}
}

// Let a configured CANCEL_SCENE suspend the reader's wait just like a WAKU
// callback. The active EXCALL scene owns further cancel input.
func (h *hostBridge) openCancelMenu() bool {
	if (h.waitKind != waitMessage && h.waitKind != waitNone) || h.forms.backlogActive ||
		h.cfgGetInt(vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE, 0) != 0 ||
		h.menuStageActive() {
		return false
	}
	h.stopReadSkip()
	h.useCurrentInput()
	h.suspendButtonCallerWait()
	op := vm.ELM_SYSCOM_CALL_SYSCOM_MENU
	h.syscomCommand([]int32{vm.ELM_GLOBAL_SYSCOM, op}, nil, vm.CallMeta{RetForm: int64(vm.FM_VOID)})
	h.restoreButtonCallerWait()
	h.scriptNeedsPump = true
	return true
}

type buttonCallerWait struct {
	depth        int
	kind         waitKind
	window       *mwndTextState
	clear, force bool
	revealOnly   bool
	autoStarted  time.Time
	autoChars    int64
}

// The callback or configured menu may itself wait for input. Restore the
// caller's wait at RETURN, before the VM consumes its next instruction.
func (h *hostBridge) restoreButtonCallerWait() {
	n := len(h.buttonWaits)
	if n == 0 || h.waitKind != waitNone || h.s == nil || h.s.vm == nil {
		return
	}
	saved := h.buttonWaits[n-1]
	if h.s.vm.CallStackLen() > saved.depth {
		return
	}
	h.buttonWaits = h.buttonWaits[:n-1]
	h.auto.waitStarted, h.auto.characters = saved.autoStarted, saved.autoChars
	// Revealing text continues while the menu is open. If that was the
	// caller's only wait, completion must still advance without a click.
	if saved.revealOnly && !saved.window.revealWait.active() {
		return
	}
	h.waitKind, h.waitMwnd = saved.kind, saved.window
	h.clearMessageOnAdvance, h.waitKeyForce = saved.clear, saved.force
	h.blockGen++
}

func (h *hostBridge) executeButtonHit(hit stage.ButtonHit) {
	// A toolbar callback can enter a script menu on this same frame. The
	// click that selected the button must not also select or dismiss the menu.
	h.useCurrentInput()
	h.keyDownSeen = false
	if hit.SysType == 1 || hit.SysType == 9 {
		h.prepareThumbCapture(capturePriorSave)
	}
	if hit.SceneName != "" {
		if h.s == nil || h.s.vm == nil {
			return
		}
		if err := h.s.vm.RunButtonAction(hit.SceneName, hit.CmdName, hit.ZNo); err != nil {
			core.Logf("siglus: button command %q in %q: %v", hit.CmdName, hit.SceneName, err)
			// Some WAKU templates retain a legacy cancel-menu scene name.
			// Route a missing target through the same configured scene used
			// by a right click, then fall back to the declared system action.
			if hit.SysType == 11 && h.s.pck != nil && h.s.pck.FindSceneNo(hit.SceneName) < 0 &&
				strings.EqualFold(hit.SceneName, "_cansel") {
				if name, z, ok := gameexeSceneEntry(h.s.gameexe, "CANCEL_SCENE"); ok {
					if callErr := h.s.vm.CallConfiguredScene(name, z); callErr == nil {
						h.scriptNeedsPump = true
						return
					}
				}
			}
			if hit.SysType != 0 {
				h.executeSysButton(hit)
			}
			return
		}
		h.scriptNeedsPump = true
		return
	}
	if hit.SysType != 0 {
		h.executeSysButton(hit)
	}
}

// drainPendingButtons 在泵内解除阻塞后排空动作队列（预算 64 与 Rust 一致）。
func (h *hostBridge) drainPendingButtons() {
	if len(h.pendingButtons) == 0 || h.waitKind != waitNone && !h.waitingForInput() {
		return
	}
	// Each action owns the VM until it returns or establishes its own wait.
	// Entering multiple callbacks here would reverse their execution order.
	hit := h.pendingButtons[0]
	h.pendingButtons[0] = stage.ButtonHit{}
	h.pendingButtons = h.pendingButtons[1:]
	h.dispatchButtonAction(hit)
}

// executeSysButton 把 MWND 系统按钮映射为 SYSCOM 操作直调（Rust
// run_pending_button_syscom_action 的参数表）：save=1 load=2 read_skip=3
// auto=4 return_sel=5 close_mwnd=6 msg_log=7 koe_play=8 qsave=9 qload=10
// config=11 local_switch=12 local_mode=13 global_switch=14 global_mode=15。
// SYSCOM 命令的返回值一律截掉（与 Rust dispatch 后 truncate 一致）。
func (h *hostBridge) executeSysButton(hit stage.ButtonHit) {
	var op int32
	var params []vm.Value
	iv := func(v int64) vm.Value { return vm.IntValue(v) }
	toggle := int64(0)
	if hit.Mode == 0 {
		toggle = 1
	}
	switch hit.SysType {
	case 1:
		op = vm.ELM_SYSCOM_CALL_SAVE_MENU
	case 2:
		op = vm.ELM_SYSCOM_CALL_LOAD_MENU
	case 3:
		op, params = vm.ELM_SYSCOM_SET_READ_SKIP_ONOFF_FLAG, []vm.Value{iv(toggle)}
	case 4:
		op, params = vm.ELM_SYSCOM_SET_AUTO_MODE_ONOFF_FLAG, []vm.Value{iv(toggle)}
	case 5:
		op, params = vm.ELM_SYSCOM_RETURN_TO_SEL, []vm.Value{iv(1), iv(1), iv(1)}
	case 6:
		op, params = vm.ELM_SYSCOM_SET_HIDE_MWND_ONOFF_FLAG, []vm.Value{iv(1)}
	case 7:
		op = vm.ELM_SYSCOM_OPEN_MSG_BACK
	case 8:
		op = vm.ELM_SYSCOM_REPLAY_KOE
	case 9:
		op, params = vm.ELM_SYSCOM_QUICK_SAVE, []vm.Value{iv(int64(hit.SysTypeOpt)), iv(1), iv(1)}
	case 10:
		op, params = vm.ELM_SYSCOM_QUICK_LOAD, []vm.Value{iv(int64(hit.SysTypeOpt)), iv(1), iv(1), iv(1)}
	case 11:
		op = vm.ELM_SYSCOM_CALL_CONFIG_MENU
	case 12:
		op, params = vm.ELM_SYSCOM_SET_LOCAL_EXTRA_SWITCH_ONOFF_FLAG, []vm.Value{iv(int64(hit.SysTypeOpt)), iv(toggle)}
	case 13:
		op, params = vm.ELM_SYSCOM_SET_LOCAL_EXTRA_MODE_VALUE, []vm.Value{iv(int64(hit.SysTypeOpt)), iv(int64(hit.Mode) + 1)}
	case 14:
		op, params = vm.ELM_SYSCOM_SET_GLOBAL_EXTRA_SWITCH_ONOFF, []vm.Value{iv(int64(hit.SysTypeOpt)), iv(toggle)}
	case 15:
		op, params = vm.ELM_SYSCOM_SET_GLOBAL_EXTRA_MODE_VALUE, []vm.Value{iv(int64(hit.SysTypeOpt)), iv(int64(hit.Mode) + 1)}
	default:
		return
	}
	// A void SYSCOM menu call may clear its command stack. Keep the
	// interrupted script's host values separate from this dispatch.
	stack := h.stack
	h.stack = nil
	h.syscomCommand([]int32{vm.ELM_GLOBAL_SYSCOM, op}, params, vm.CallMeta{RetForm: int64(vm.FM_VOID)})
	h.stack = stack
	h.scriptNeedsPump = true
}

// refreshHoverTick 在每帧泵中按需刷新悬停态：指针动过或舞台修订变化时
// 才做全树命中（静止画面下逐帧 collect 是纯浪费）。
func (h *hostBridge) refreshHoverTick() {
	if h.s == nil {
		return
	}
	rt := h.s.activeButtonStage()
	if rt == nil {
		h.hoverStage = nil
		return
	}
	x, y := h.forms.mouseX, h.forms.mouseY
	if !h.forms.mousePosValid {
		return
	}
	rev := rt.Revision()
	if h.hoverStage == rt && h.hoverRefreshed && h.hoverX == x && h.hoverY == y && h.hoverRev == rev {
		return
	}
	rt.RefreshHover(x, y)
	h.hoverX, h.hoverY, h.hoverRev, h.hoverRefreshed = x, y, rt.Revision(), true
	h.hoverStage = rt
}

func (h *hostBridge) pointer(op uint32) {
	if op == core.PointerCancelPress {
		h.cancelPointerPress()
		return
	}
	var rt *stage.Runtime
	if h.forms.backlogActive {
		h.pointerBacklog(op)
		return
	}
	if h.s != nil {
		rt = h.s.activeButtonStage()
	}
	choice := !h.menuStageActive() && h.selbtnActive()
	switch op {
	case 1:
		h.stopDecideHeld = false
		h.pointerStage, h.pointerOnChoice = rt, choice
	case 2:
		// An EXCALL or a selection may have opened while the finger was
		// held. The release belongs to the stage that owned the press.
		if h.pointerDown && (h.pointerStage != rt || h.pointerOnChoice != choice) {
			h.cancelPointerPress()
			return
		}
		h.pointerStage, h.pointerOnChoice = nil, false
	case 3:
		if h.pointerStage != nil {
			h.pointerStage.CancelButtonPress()
		}
		h.pointerStage, h.pointerOnChoice = nil, false
	}
	// SELBTN 模板选项自带命中矩形，优先于消息推进与舞台按钮：整段消费，
	// 避免点选项同时触发"下一句"或误中底层按钮。
	if choice {
		switch op {
		case 0:
			h.selbtnHover(h.forms.mouseX, h.forms.mouseY)
		case 1:
			h.pointerDown = true
			h.keyDownSeen = true
			h.selbtnPress(h.forms.mouseX, h.forms.mouseY)
		case 2:
			h.pointerDown = false
			h.selbtnRelease(h.forms.mouseX, h.forms.mouseY)
		case 3:
			h.pointerDown = false
			h.keyDownSeen = true
			h.selbtnTap(h.forms.mouseX, h.forms.mouseY)
		case 4:
			h.selbtnCancel()
		}
		return
	}
	switch op {
	case 0: // hover/move：只刷新悬停态，绝不决定、不推进。
		if rt != nil {
			rt.RefreshHover(h.forms.mouseX, h.forms.mouseY)
			h.hoverX, h.hoverY = h.forms.mouseX, h.forms.mouseY
			h.hoverRev = rt.Revision()
			h.hoverRefreshed = true
			h.hoverStage = rt
		}
	case 1: // press：置 pushed（决定在松开），不立即触发回调。
		h.pointerDown = true
		h.keyDownSeen = true // TIMEWAIT_KEY 的 down 半程（见 pressAdvance）
		if rt != nil && rt.PressButton(h.forms.mouseX, h.forms.mouseY) {
			// Keep the held state for visuals. The button manager owns
			// DECIDE edges through release, even when the button is disabled.
			h.consumeButtonDecide()
		} else if h.stopPlaybackOnDecide() {
			h.stopDecideHeld = true
			h.consumeButtonDecide()
		}
	case 2: // release：在同按钮上松开才 decide 并消费本次点击。
		consumed := false
		if rt != nil {
			if hit, ok := rt.ReleaseButton(h.forms.mouseX, h.forms.mouseY); ok {
				consumed = true
				h.consumeButtonDecide()
				h.queueOrExecuteButton(hit)
			}
		}
		if consumed {
			h.scriptNeedsPump = true
		} else if h.stopDecideHeld {
			h.consumeButtonDecide()
		} else if h.pointerDown {
			h.pressAdvance()
		}
		h.pointerDown = false
		h.stopDecideHeld = false
	case 3: // tap：按下+松开融合（触屏无中间帧），down-up 配对天然成立。
		h.pointerDown = false
		h.keyDownSeen = true
		if rt != nil {
			if hit, ok := rt.TapButton(h.forms.mouseX, h.forms.mouseY); ok {
				h.consumeButtonDecide()
				h.queueOrExecuteButton(hit)
				h.scriptNeedsPump = true
				return
			}
		}
		h.pressAdvance()
	case 4: // right-click
		if h.hostMenuWait != nil {
			h.clearHostMenuWait()
			h.scriptNeedsPump = true
			return
		}
		if h.showUserHiddenMwnd() {
			return
		}
		if rt != nil {
			if se, canceled := rt.CancelButtonGroup(); canceled {
				if se >= 0 {
					h.seCommand(vm.ELM_SE_PLAY_BY_SE_NO, []vm.Value{vm.IntValue(int64(se))}, false)
				}
				h.scriptNeedsPump = true
				return
			}
		}
		if h.openCancelMenu() {
			return
		}
		if h.waitKind == waitKey {
			// KEYLIST.WAIT 右键释放，结果 -1（Rust generic key wait 的 cancel 口径）。
			h.endWaitKey(-1)
			h.scriptNeedsPump = true
		} else if h.waitKind == waitEmote && h.emoteWaitKey {
			h.finishEmoteWait(-1)
		} else if h.waitKind == waitMovie && h.movie.skip {
			h.endMovie(-1)
			h.scriptNeedsPump = true
		} else if h.waitKind == waitMovieObject && h.movieObjWait.keySkip {
			h.endObjectMovieWait(-1)
			h.scriptNeedsPump = true
		} else if h.waitKind == waitSelection && h.choiceCanCancel {
			h.choose(-1)
		} else if h.waitKind == waitTime && h.timeWaitKey {
			h.endTimeWait(-1)
			h.scriptNeedsPump = true
		} else if h.waitKind == waitEvent && h.forms.eventWait != nil && h.forms.eventWait.keySkip {
			h.forms.eventWait.ev.endEvent()
			h.endEventWait(-1)
			h.scriptNeedsPump = true
		}
	}
}

func (h *hostBridge) waitingForInput() bool {
	return h.waitKind == waitMessage || h.waitKind == waitKey
}

func (h *hostBridge) blocked() bool { return h.waitKind != waitNone }

func (h *hostBridge) remainingWaitMs() uint32 {
	if h.waitKind != waitTime {
		return 0
	}
	rem := time.Until(h.waitUntil)
	if rem < 0 {
		return 0
	}
	return uint32(min(rem/time.Millisecond, time.Duration(^uint32(0))))
}

func (h *hostBridge) messageUnread() bool { return h.unreadFlag }

func (h *hostBridge) drainAudio() []core.AudioEvent {
	events := h.audioEvents
	h.audioEvents = nil
	return events
}

func (h *hostBridge) choices() []core.Choice {
	if len(h.choicesList) == 0 {
		return nil
	}
	out := make([]core.Choice, len(h.choicesList))
	copy(out, h.choicesList)
	return out
}

// startMessageSelection keeps the script's one-based results separate from
// the Flutter overlay's zero-based row indices. Color/style belong to the
// native MWND renderer and are omitted by the host overlay.
func (h *hostBridge) startMessageSelection(op int32, args []vm.Value) {
	h.choicesList = nil
	for _, arg := range args {
		text, isString := arg.AsStr()
		if !isString {
			items, ok := arg.AsList()
			if !ok || len(items) == 0 {
				continue
			}
			text = stringArg(items, 0)
			if text == "" {
				continue
			}
		}
		h.choicesList = append(h.choicesList, core.Choice{
			Name: text, Value: int32(len(h.choicesList) + 1),
		})
	}
	h.readFlagRequested = true
	h.focusIndex = 0
	h.choiceCanCancel = op == vm.ELM_GLOBAL_SEL_CANCEL || op == vm.ELM_GLOBAL_SELMSG_CANCEL
	h.choiceClosesMessage = op == vm.ELM_GLOBAL_SEL || op == vm.ELM_GLOBAL_SEL_CANCEL
	h.messageVisible = true
	h.RequestProcBoundary(vm.ProcSelection)
}

func (h *hostBridge) beginEmoteWait(playing func() bool, key, returns bool) {
	h.emotePlaying, h.emoteWaitKey, h.emoteWaitReturns = playing, key, returns
	h.waitKind = waitEmote
	h.blockGen++
	h.RequestProcBoundary(vm.ProcEventWait)
}

func (h *hostBridge) finishEmoteWait(result int64) {
	if h.emoteWaitReturns {
		h.StackPush(vm.IntValue(result))
	}
	h.emotePlaying, h.emoteWaitKey, h.emoteWaitReturns = nil, false, false
	h.waitKind = waitNone
	h.blockGen++
	h.scriptNeedsPump = true
}
