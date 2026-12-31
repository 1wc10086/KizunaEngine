// SPDX-License-Identifier: MPL-2.0

package session

import (
	"math"
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

func intArg(args []vm.Value, index int) int64 {
	if index >= len(args) {
		return 0
	}
	n, _ := args[index].AsI64()
	return n
}

func stringArg(args []vm.Value, index int) string {
	if index >= len(args) {
		return ""
	}
	s, _ := args[index].AsStr()
	return s
}

// INT_LIST_FORMS / STR_LIST_FORMS 与 Rust codes.rs 的 GLOBAL_*_LIST_FORMS 一致
// （25-32,137 为 A-G/Z/X int flag 列表；34,35,106,107 为 S/M/NAMAE str 列表）。
var siglusIntListForms = map[int32]bool{
	vm.ELM_GLOBAL_A: true, vm.ELM_GLOBAL_B: true, vm.ELM_GLOBAL_C: true,
	vm.ELM_GLOBAL_D: true, vm.ELM_GLOBAL_E: true, vm.ELM_GLOBAL_F: true,
	vm.ELM_GLOBAL_G: true, vm.ELM_GLOBAL_Z: true, vm.ELM_GLOBAL_X: true,
}

var siglusStrListForms = map[int32]bool{
	vm.ELM_GLOBAL_S: true, vm.ELM_GLOBAL_M: true,
	vm.ELM_GLOBAL_NAMAE_LOCAL: true, vm.ELM_GLOBAL_NAMAE_GLOBAL: true,
}

func (h *hostBridge) DispatchForm(formID uint32, args []vm.Value) bool {
	meta := h.s.vm.CurrentCall()
	if len(meta.Element) == 0 {
		return false
	}
	chain := meta.Element
	// Global forms normally start with the root element code. Some bytecode
	// paths carry FM_GLOBAL explicitly before that same code.
	if int32(formID) == vm.FM_GLOBAL && len(chain) > 1 {
		chain = chain[1:]
	}
	// handlers 用剥离 FM_GLOBAL 后的链作 meta.Element（FOG_X_EVE 等子操作读取它）。
	meta2 := meta
	meta2.Element = chain
	if len(chain) == 0 {
		return false
	}
	if chain[0] == vm.ELM_GLOBAL_COUNTER {
		return h.counterCommand(chain, args, meta2)
	}
	if siglusIntListForms[chain[0]] {
		return h.intListCommand(chain, args, meta2)
	}
	if siglusStrListForms[chain[0]] {
		return h.strListCommand(chain, args, meta2)
	}
	// 表单根分派：chain[0] 是表单码，chain[1]（若存在）是子操作码。
	// 与 Rust dispatch_global_form 的路由顺序一致（KEYLIST 别名 24 先于 KEY）。
	returns := meta2.RetForm != int64(vm.FM_VOID)
	switch chain[0] {
	case vm.ELM_GLOBAL_SCRIPT:
		if len(chain) >= 2 {
			if h.scriptCommand(chain[1], args) {
				return true
			}
			// 未建模的 SCRIPT 操作走通用属性存取而不是 fault（见 script.rs 剩余操作）。
			h.storeOrPushProp(uint32(chain[0]), chain[1], meta2, args)
			return true
		}
	case vm.ELM_GLOBAL_MATH:
		if len(chain) >= 2 {
			return h.mathCommand(chain[1], meta2.AlID, args)
		}
	case vm.ELM_GLOBAL_MOV:
		if len(chain) >= 2 {
			return h.movieCommand(chain[1], args, returns)
		}
	case vm.ELM_GLOBAL_BGM:
		if len(chain) >= 2 {
			if h.bgmCommand(chain[1], args, returns) {
				return true
			}
			// Rust bgm.rs 的未建模 op 走 store_or_push_bgm_prop：属性表
			// 存取而不是把命令判为未处理（旧实现直接 fault/跳过）。
			h.storeOrPushProp(uint32(chain[0]), chain[1], meta2, args)
			return true
		}
	case vm.ELM_GLOBAL_SE:
		if len(chain) >= 2 {
			if h.seCommand(chain[1], args, returns) {
				return true
			}
			h.storeOrPushProp(uint32(chain[0]), chain[1], meta2, args)
			return true
		}
	case vm.ELM_GLOBAL_PCM:
		if len(chain) >= 2 {
			return h.pcmCommand(chain[1], args, meta2)
		}
	case vm.ELM_GLOBAL_PCMCH:
		return h.pcmchCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_PCMEVENT:
		return h.pcmEventCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_BGMTABLE:
		return h.bgmTableCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_CGTABLE:
		return h.cgtableCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_DATABASE:
		return h.databaseCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_G00BUF:
		return h.g00bufCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_MASK:
		return h.maskCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_EDITBOX:
		return h.editboxCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_FILE:
		return h.fileCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_STEAM:
		return h.steamCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_SYSCOM:
		return h.syscomCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_SYSTEM:
		return h.systemCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_EXCALL:
		return h.excallCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_SCREEN:
		return h.screenCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_MSGBK:
		return h.msgbkCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_KOE_ST:
		return h.koeStCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_KEY:
		if h.keylistCommand(chain, args, meta2) {
			return true
		}
		return h.keyCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_JOYPAD:
		return h.joypadCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_INPUT:
		return h.inputCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_MOUSE:
		return h.mouseCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_FRAME_ACTION:
		return h.frameActionCommand(chain, args, meta2)
	case vm.ELM_GLOBAL_FRAME_ACTION_CH:
		return h.frameActionChCommand(chain, args, meta2)
	case vm.FM_INTEVENT, vm.FM_INTEVENTLIST:
		// The bare global NL and SIZE opcodes share these form IDs.
		// An event method has a tail. An event-root assignment also carries
		// an RHS, whereas GLOBAL.NL takes no arguments.
		if len(chain) > 1 || chain[0] == vm.FM_INTEVENT && len(args) != 0 {
			return h.intEventCommand(chain, args, meta2)
		}
	case vm.FM_OBJECTEVENT, vm.FM_OBJECTEVENTLIST:
		return h.objectEventCommand(chain, args, meta2)
	}
	// 对象影片 GET_MOVIE_SEEK_TIME：会话按快照定位对象、查探测时长缓存算
	// timer%duration（见 movie.go）。舞台 totalMS 也由会话探测后经
	// SetMovieTotalMS 回传，两条路径口径一致；此处先拦是为了不依赖舞台
	// 快照里的 TimerMS 是否已被宿主帧更新。
	if h.interceptMovieSeekTime(chain) {
		return true
	}
	if h.dispatchStageCommand(chain, args, meta2) {
		return true
	}
	// 舞台对象链上的 *_EVE 事件子操作由 objectEventCommand 解析（stage 只处理标量属性）。
	if len(chain) > 1 && h.objectEventCommand(chain, args, meta2) {
		return true
	}
	if len(chain) == 1 {
		return h.globalCommand(chain[0], args, meta2)
	}
	// 根操作带子链的 GLOBAL 命令（FOG_X_EVE 等）仍走 globalMoreCommand。
	return h.globalMoreCommand(chain[0], args, meta2)
}

func (h *hostBridge) dispatchStageCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if h.s == nil {
		return false
	}
	// 按链头选舞台形态：EXCALL.STAGE 转发来的是本地链 → excall 独立舞台；
	// 其余（普通 STAGE/BACK/FRONT/NEXT）→ 主舞台（Rust current_stage_form_id）。
	rt := h.s.stageForChain(chain)
	if rt == nil {
		return false
	}
	generation := h.blockGen
	result, handled := rt.Dispatch(chain, meta, args)
	if !handled {
		return false
	}
	// Stage waits return through the wake-up callback, including when
	// invoked through EXCALL.FRONT. An immediate zero corrupts the result
	// stack and can make a menu polling for its selection read “undecided”.
	if h.blockGen != generation {
		switch h.waitKind {
		case waitGroup, waitEmote, waitMovieObject:
			return true
		case waitStage:
			if meta.RetForm == int64(vm.FM_VOID) {
				h.stageWait.Returns = false
			}
			if !h.stageWait.PushZero {
				return true
			}
		}
	}
	h.StackPush(result)
	return true
}

// CurrentObjectHasChildIndex 实现 vm 的 compactChildHost 能力（Rust
// current_object_has_child_index）：查当前紧凑对象上下文指向的舞台对象
// 是否真有第 childIdx 个子对象。探测走 stage.Dispatch 的
// CHILD.GET_SIZE 只读路径（不写状态、不碰宿主栈），先试 CurrentObjectChain
// 全链，失败再试 CurrentStageObject 构造的 OBJECT 基链（Rust 第二路）。
// 无真实子槽位时返回 false，VM 便不会把无关链误合成子对象链。
func (h *hostBridge) CurrentObjectHasChildIndex(childIdx int32) bool {
	if h == nil || h.s == nil || h.s.stage == nil || childIdx < 0 || h.globals == nil {
		return false
	}
	probe := func(prefix []int32) bool {
		if len(prefix) == 0 {
			return false
		}
		chain := make([]int32, 0, len(prefix)+2)
		chain = append(chain, prefix...)
		chain = append(chain, vm.ELM_OBJECT_CHILD, vm.ELM_OBJECTLIST_GET_SIZE)
		meta := vm.CallMeta{Element: chain, RetForm: int64(vm.FM_INT)}
		rt := h.s.stageForChain(chain)
		if rt == nil {
			return false
		}
		result, handled := rt.Dispatch(chain, meta, nil)
		if !handled {
			return false
		}
		n, ok := result.AsI64()
		return ok && int64(childIdx) < n
	}
	if probe(h.globals.CurrentObjectChain) {
		return true
	}
	if cs := h.globals.CurrentStageObject; cs[0] >= 0 && cs[1] >= 0 {
		prefix := []int32{vm.ELM_GLOBAL_STAGE, vm.ElmArray, int32(cs[0]), vm.STAGE_ELM_OBJECT, vm.ElmArray, int32(cs[1])}
		return probe(prefix)
	}
	return false
}

func (h *hostBridge) globalCommand(op int32, args []vm.Value, meta vm.CallMeta) bool {
	retForm := meta.RetForm
	switch op {
	case vm.ELM_GLOBAL_NOP:
	case vm.ELM_GLOBAL_DISP:
		h.RequestProcBoundary(vm.ProcDisp)
	case vm.ELM_GLOBAL_FRAME:
		h.RequestProcBoundary(vm.ProcFrame)
	case vm.ELM_GLOBAL_WIPE, vm.ELM_GLOBAL_WIPE_ALL, vm.ELM_GLOBAL_MASK_WIPE, vm.ELM_GLOBAL_MASK_WIPE_ALL, vm.ELM_GLOBAL_WIPE_END,
		vm.ELM_GLOBAL_WAIT_WIPE, vm.ELM_GLOBAL_CHECK_WIPE:
		return h.wipeCommand(op, args, retForm != int64(vm.FM_VOID))
	case vm.ELM_GLOBAL_TIMEWAIT, vm.ELM_GLOBAL_TIMEWAIT_KEY:
		h.startTimeWait(intArg(args, 0), op == vm.ELM_GLOBAL_TIMEWAIT_KEY, retForm != int64(vm.FM_VOID))
	case vm.ELM_GLOBAL_GET_SCENE_NAME:
		h.StackPush(vm.StrValue(h.s.vm.SceneName()))
	case vm.ELM_GLOBAL_GET_LINE_NO:
		h.StackPush(vm.IntValue(int64(h.s.vm.LineNo())))
	case vm.ELM_GLOBAL_SET_TITLE:
		h.sceneTitle = stringArg(args, 0)
	case vm.ELM_GLOBAL_GET_TITLE:
		h.StackPush(vm.StrValue(h.sceneTitle))
	case vm.ELM_GLOBAL_OPEN, vm.ELM_GLOBAL_OPEN_WAIT, vm.ELM_GLOBAL_OPEN_NOWAIT,
		vm.ELM_GLOBAL_CLOSE, vm.ELM_GLOBAL_CLOSE_WAIT, vm.ELM_GLOBAL_CLOSE_NOWAIT,
		vm.ELM_GLOBAL_END_CLOSE, vm.ELM_GLOBAL_MSG_BLOCK, vm.ELM_GLOBAL_MSG_PP_BLOCK,
		vm.ELM_GLOBAL_SIZE, vm.ELM_GLOBAL_COLOR, vm.ELM_GLOBAL_REP_POS, vm.ELM_GLOBAL_MSGBTN,
		vm.ELM_GLOBAL_SET_WAKU, vm.ELM_GLOBAL_SET_FACE, vm.ELM_GLOBAL_CLEAR_FACE,
		vm.ELM_GLOBAL_NEXT_MSG, vm.ELM_GLOBAL_MULTI_MSG:
		// Rust global_mwnd_op_from_global_op：这些 GLOBAL 命令都是当前 MWND
		// 窗口命令的别名。统一路由到舞台，窗口图/脸/位置/动画才会真正更新。
		if h.currentMwndGlobalOp(op, args) {
			return true
		}
		// 极端兜底（无舞台）：保持旧的最小行为。
		switch op {
		case vm.ELM_GLOBAL_OPEN, vm.ELM_GLOBAL_OPEN_WAIT, vm.ELM_GLOBAL_OPEN_NOWAIT:
			h.messageVisible = true
		case vm.ELM_GLOBAL_CLOSE, vm.ELM_GLOBAL_CLOSE_WAIT, vm.ELM_GLOBAL_CLOSE_NOWAIT:
			h.messageVisible = false
		}
	case vm.ELM_GLOBAL_CLEAR:
		h.flushBacklogLine()
		h.clearCurrentMwndText()
	case vm.ELM_GLOBAL_PRINT:
		h.readFlagRequested = true
		if text := stringArg(args, 0); text != "" {
			h.appendMessageText(text)
			// Rust tnm_msg_proc_print：非异步/非多块时进入"只等逐字"揭示等待。
			h.beginRevealOnlyWaitIfNeeded()
		}
	case vm.ELM_GLOBAL_NLI:
		h.appendMessageTextMode("\a", false)
	case vm.ELM_GLOBAL_NL:
		h.appendMessageTextMode("\n", false)
	case vm.ELM_GLOBAL_SET_NAMAE:
		// Rust cd_name_current_mwnd：先查 NAMAE= 映射原始名，再展旗（见 setMwndName）。
		h.setMwndName(stringArg(args, 0))
	case vm.ELM_GLOBAL_SEL, vm.ELM_GLOBAL_SEL_CANCEL, vm.ELM_GLOBAL_SELMSG, vm.ELM_GLOBAL_SELMSG_CANCEL:
		h.startMessageSelection(op, args)
	case vm.ELM_GLOBAL_GET_LAST_SEL_MSG:
		h.StackPush(vm.StrValue(h.lastChoiceText))
	case vm.ELM_GLOBAL_WAIT_MSG:
		// 只等逐字揭示完成，不需要按键（Rust MESSAGE_WAIT）。
		h.waitMessageAdvance(h.currentMwndText(), false, false)
		h.StackPush(vm.IntValue(0))
	case vm.ELM_GLOBAL_PP:
		// 揭示完成后等实际按键，不清窗。
		h.waitMessageAdvance(h.currentMwndText(), true, false)
		h.StackPush(vm.IntValue(0))
	case vm.ELM_GLOBAL_R, vm.ELM_GLOBAL_PAGE:
		// 揭示完成后等实际按键，按键推进后清窗。
		h.waitMessageAdvance(h.currentMwndText(), true, true)
		h.StackPush(vm.IntValue(0))
	default:
		if h.globalMoreCommand(op, args, meta) {
			return true
		}
		return h.voiceCommand(op, args, retForm != int64(vm.FM_VOID))
	}
	return true
}

func (h *hostBridge) startTimeWait(ms int64, key, result bool) {
	if ms <= 0 {
		if key && result {
			h.StackPush(vm.IntValue(0))
		}
		return
	}
	h.waitUntil = time.Now().Add(time.Duration(min(ms, math.MaxInt64/int64(time.Millisecond))) * time.Millisecond)
	h.keyDownSeen = false // down-up 配对必须在本等待内发生（见 pressAdvance）
	h.timeWaitKey = key
	h.timeWaitResult = key && result
	h.waitKind = waitTime
	h.blockGen++
	h.RequestProcBoundary(vm.ProcTimeWait)
}

func (h *hostBridge) endTimeWait(result int64) {
	h.waitKind = waitNone
	h.waitUntil = time.Time{}
	if h.timeWaitResult {
		h.StackPush(vm.IntValue(result))
	}
	h.timeWaitKey, h.timeWaitResult = false, false
	h.blockGen++
}

// waitMessageAdvance 进入消息揭示等待。keyAfter 区分两类语义：
//   - false：只等逐字揭示完成（WAIT_MSG），打满即自动续行，不需要按键；
//   - true ：揭示完成后等实际按键（PP/R/PAGE），clear 决定是否清窗。
//
// st 是目标窗（显式 EXCALL 可能是非主窗）；等待持有该真实状态（h.waitMwnd），
// 推进时不会重新找回主窗。
// 一句对白在 WAIT 时完结：封口回想缓冲、注音段收尾（Rust 同序）。
func (h *hostBridge) waitMessageAdvance(st *mwndTextState, keyAfter, clear bool) {
	h.finishRubySeg(st)
	if h.mwndStateIsMainCurrent(st) {
		h.flushBacklogLine()
	}
	st.revealWait.begin(keyAfter, clear)
	h.waitMwnd = st
	h.waitKind = waitMessage
	h.auto.waitStarted = time.Now()
	h.clearMessageOnAdvance = clear
	h.blockGen++
	h.RequestProcBoundary(vm.ProcMessageWait)
}
