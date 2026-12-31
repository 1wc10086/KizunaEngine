package session

// 场景重启的本地状态重置（对应 Rust runtime 的 reset_for_scene_restart）。
//
// 语义边界要分清：
//   - 本地状态（A-F/X/S 标志、NAMAE_LOCAL、计数器、帧动作、事件、
//     编辑框、遮罩、舞台对象、音频引擎）每次重启场景都清零重建；
//   - 全局状态（G/Z/M、NAMAE_GLOBAL、已读标记、鉴赏解锁、配置）
//  必须保留，否则回标题一次就等于丢掉全部进度与设置。
//
// VM 侧的栈/调用帧/用户属性已由 vm.StartScene 清理，这里只补会话与
// 表单层（hostBridge/formState/stage/音频）的对应部分。

import (
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// applyGameexeFlagDefaults 按 Gameexe 在启动期把定长标志表建好
// （对应 Rust apply_gameexe_runtime_defaults 的标志表部分）。
// INT/STRLIST 的访问本身也会懒建，双保险的意义是让脚本在首帧探查
// CNT 时就拿到与原版一致的逻辑长度，而不是等第一次写入才长出来。
func (h *hostBridge) applyGameexeFlagDefaults() {
	if h == nil || h.s == nil {
		return
	}
	h.ensureForms()
	localN, _ := h.flagCountInfo(false)
	globalN, _ := h.flagCountInfo(true)
	for _, form := range []uint32{
		uint32(vm.ELM_GLOBAL_A), uint32(vm.ELM_GLOBAL_B), uint32(vm.ELM_GLOBAL_C),
		uint32(vm.ELM_GLOBAL_D), uint32(vm.ELM_GLOBAL_E), uint32(vm.ELM_GLOBAL_F),
		uint32(vm.ELM_GLOBAL_X),
	} {
		if _, ok := h.forms.intLists[form]; !ok {
			h.forms.intLists[form] = make([]int32, localN)
		}
	}
	for _, form := range []uint32{uint32(vm.ELM_GLOBAL_G), uint32(vm.ELM_GLOBAL_Z)} {
		if _, ok := h.forms.intLists[form]; !ok {
			h.forms.intLists[form] = make([]int32, globalN)
		}
	}
	if _, ok := h.forms.strLists[uint32(vm.ELM_GLOBAL_S)]; !ok {
		h.forms.strLists[uint32(vm.ELM_GLOBAL_S)] = make([]string, localN)
	}
	if _, ok := h.forms.strLists[uint32(vm.ELM_GLOBAL_M)]; !ok {
		h.forms.strLists[uint32(vm.ELM_GLOBAL_M)] = make([]string, globalN)
	}
	// NAMAE 两表定长 702（26 + 26*26），与 Rust fixed_count 一致。
	for _, form := range []uint32{uint32(vm.ELM_GLOBAL_NAMAE_LOCAL), uint32(vm.ELM_GLOBAL_NAMAE_GLOBAL)} {
		if _, ok := h.forms.strLists[form]; !ok {
			h.forms.strLists[form] = make([]string, 702)
		}
	}
}

// resetLocalRuntime 清理一次场景重启涉及的全部本地状态。
// 调用方持有 s.mu（与其它会话方法一致）。
func (s *Session) resetLocalRuntime() {
	s.clearLocalSaveSnapshot()
	s.curSaveMsg, s.curSaveFullMsg = "", ""
	if s.stage != nil {
		s.stage.Reset()
		s.stage.FreeG00Buffers()
	}
	h := s.host
	if h == nil {
		return
	}
	h.releaseExcallStage()
	// 等待与选择：重启即放弃当前等待/选择肢，脚本从头执行。
	h.waitKind = waitNone
	h.finishStageWait(0)
	h.wipeWaitStage = nil
	// A script can leave transitions frozen when it requests RETURNMENU.
	// The restarted scene uses fresh clocks, with no inherited stop flags.
	h.timeStop, h.counterTimeStop = false, false
	h.script.stageTimeStop, h.script.frameActionTimeStop = false, false
	h.script.cursorNo = s.defaultMouseCursorNo()
	h.script.cursorDispOff = false
	h.script.mouseCursorHideOnoff, h.script.mouseCursorHideTime = -1, -1
	h.mouseCursorEpoch = time.Now()
	h.emotePlaying, h.emoteWaitKey, h.emoteWaitReturns = nil, false, false
	h.waitUntil = h.waitUntil.Truncate(0)
	h.blockGen++
	h.procGen++
	h.resumeAfterRedraw = false
	h.scriptNeedsPump = true
	h.choicesList = nil
	h.choiceCanCancel = false
	h.choiceClosesMessage = false
	h.choiceReadFlag, h.readFlagWindow = nil, nil
	h.hasChoice = false
	h.selectedChoice = 0
	h.lastChoiceText = ""
	h.pointerDown = false
	h.pointerStage, h.pointerOnChoice, h.hoverStage = nil, false, nil
	h.auto = newAutoMode()
	h.latestBacklogCheckpoint = backlogSaveID{}
	h.backlogCheckpoints = nil
	h.pendingBacklogCheckpoint = nil
	// 计数器与音频引擎重建：先停掉宿主侧在播内容（原版重建 AudioHub 时
	// 旧混合器会先收到停止命令），再把槽位状态清零；音量保留当前值，
	// 不回退到默认值——玩家在设置里调过的音量不该因回标题而跳变。
	h.counters = nil
	h.counterWait = counterThreshold{}
	h.soundEvent(soundStopAll, soundNoGroup, core.AudioEvent{})
	h.movie = movieState{}
	volumes := soundState{bgmVolume: h.sound.bgmVolume, seVolume: h.sound.seVolume, voiceVolume: h.sound.voiceVolume}
	volumes.nextSerial = h.sound.nextSerial
	h.sound = volumes
	// 文本显示清空（窗文本状态一并清；回想条目是播放历史，保留）。
	s.text, s.speaker = "", ""
	h.clearMessageOnAdvance = false
	h.waitMwnd = nil
	h.buttonWaits = nil
	h.hostMenuWait = nil
	h.focusIndex = 0
	h.keyDownSeen = false
	h.waitKeyForce = false
	h.engineWindow = false
	h.cachedRuns = nil
	if h.forms != nil {
		h.forms.mwndTexts = make(map[int64]*mwndTextState, 4)
		h.forms.backlogPending = backlogUnit{}
	} else {
		h.forms = newFormState()
	}

	f := h.forms
	if f == nil {
		return
	}
	// 本地标志清零（G/Z/M 与 NAMAE_GLOBAL 不动）。
	localN, _ := h.flagCountInfo(false)
	for _, form := range []uint32{
		uint32(vm.ELM_GLOBAL_A), uint32(vm.ELM_GLOBAL_B), uint32(vm.ELM_GLOBAL_C),
		uint32(vm.ELM_GLOBAL_D), uint32(vm.ELM_GLOBAL_E), uint32(vm.ELM_GLOBAL_F),
		uint32(vm.ELM_GLOBAL_X),
	} {
		f.intLists[form] = make([]int32, localN)
	}
	f.strLists[uint32(vm.ELM_GLOBAL_S)] = make([]string, localN)
	f.strLists[uint32(vm.ELM_GLOBAL_NAMAE_LOCAL)] = make([]string, 702)
	// 本地事件/计数类运行时对象清掉。
	f.events = nil
	f.groupWait = nil
	f.intEventRoots = make(map[uint32]*intEventState, 4)
	f.intEventLists = make(map[uint32][]*intEventState, 4)
	f.eventWait = nil
	f.editboxes = nil
	f.masks = nil
	f.frameActions = make(map[uint32]*frameActionReg, 4)
	f.frameActionLists = make(map[uint32][]*frameActionReg, 4)
	f.g00bufs = nil
	f.effects = nil
	f.quakes = nil
	f.syscomPending = syscomNone
	f.pendingScene = ""
	f.pendingSceneZ = 0
	f.prompt = promptState{}
	f.capturePending = false
	f.captureForTweet, f.tweetImage = false, nil
	f.curMwndNo, f.curMwndStage = -1, 1
	f.curSelMwndNo, f.curSelMwndStage = 1, 1
	f.curMwndElm = []int32{vm.ELM_GLOBAL_FRONT, vm.ELM_STAGE_MWND, vm.ElmArray, 0}
	f.fogName = ""
	f.fogXEv, f.fogYEv = nil, nil
	// extra 里挂着 PCMCH/PCMEVENT 等通道表（reset 清 persistent）：
	// 整表重建比逐键删更不容易漏，表单访问都经 ensureExtra 懒建。
	f.extra = make(map[string]any, 4)
	// 雾状态随表单重置（Rust reset 里 fog_global = Default::default()），
	// 立即镜像到舞台，避免重启首帧仍画上一场景的雾。
	h.syncFogToStage()
	// VM 全局侧的帧动作/擦除/当前对象上下文同步清空。
	if g := h.globals; g != nil {
		g.FrameActions = make(map[uint32]*vm.FrameActionState, 4)
		g.Wipe = vm.WipeState{}
		g.CurrentObjectChain = nil
		g.CurrentStageObject = [2]int{-1, -1}
	}
}

// shouldReturnToMenuOnHalt 对应 Rust host 的 ReturnToMenu 条件：启动
// 场景停机（EOF/END）且尚未到过标题页时，自动进入标题场景而不是结束
// 会话。多数作品的 _start 只是跳板（自己 JUMP 到 _menu），但也有作品
// 的 _start 跑完即 EOF——那种布局下没有这条路就永远看不到标题。
func (s *Session) shouldReturnToMenuOnHalt() bool {
	if s.bootedMenu || s.pck == nil || s.vm.SceneName() != s.startScene {
		return false
	}
	return s.pck.FindSceneNo(s.menuScene) >= 0
}

// returnToMenuScene 重置本地状态并从标题场景重启（RETURNMENU 的条件
// 已经由调用方完成确认/参数分流，这里只做执行）。
func (s *Session) returnToMenuScene() {
	initial := resource.SelectIniEntry{}
	if len(s.appendEntries) > 0 {
		initial = s.appendEntries[0]
	}
	if strings.ReplaceAll(initial.Dir, "\\", "/") != s.appendDir || initial.Name != s.appendName {
		// MENU_SCENE is resolved only after returning to the initial package.
		// A named RETURNMENU restart still stays in the active append.
		_, install, err := s.prepareSceneRestoreLocked(initial.Dir, initial.Name, s.menuScene, -1, 0)
		if err != nil {
			core.Logf("siglus: restore initial append for title: %v", err)
			return
		}
		install()
	}
	s.bootedMenu = true
	// resetLocalRuntime 由 startSceneLogged 统一前置，这里不重复。
	s.startSceneLogged(s.menuScene, s.menuZ)
}
