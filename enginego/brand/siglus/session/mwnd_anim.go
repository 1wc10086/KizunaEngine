// SPDX-License-Identifier: MPL-2.0

package session

// MWND 窗口生命周期与会话侧衔接（对应 Rust host/ctx 对 ui.begin_mwnd_open/
// close 与 wait_mwnd_animation 的处理）。
//
// 舞台负责窗口对象树与动画变换；会话负责两件舞台不知道的事：
//  1) 脚本阻塞：OPEN/CLOSE（以及各自的 _WAIT）在动画时长 >0 时进入定时等待，
//     跳过模式由 host.TickFrame 统一提前释放；
//  2) 消息层状态：窗口开显示消息、关隐藏消息。CLOSE 按 Rust 语义保留正文
//     状态（清理由 CLEAR/R/PAGE 负责），因此这里不清文本缓冲。

import (
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

func (h *hostBridge) mwndHidden() bool {
	return h.hideMessages || h.cfgGetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0) != 0 ||
		(h.forms != nil && h.forms.backlogActive)
}

func (h *hostBridge) syncMwndVisibility() {
	if h.s == nil {
		return
	}
	hidden := h.mwndHidden()
	if h.s.stage != nil {
		h.s.stage.SetMwndHidden(hidden || h.menuStageActive())
	}
	if h.s.excall != nil {
		h.s.excall.SetMwndHidden(hidden)
	}
}

// Restore a window hidden by the player without spending the click on
// the story. SCRIPT.MWND_DISP_OFF remains under the game's control.
func (h *hostBridge) showUserHiddenMwnd() bool {
	if !h.userMwndHidden() {
		return false
	}
	h.cfgSetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0)
	h.syncMwndVisibility()
	h.scriptNeedsPump = true
	return true
}

// onMwndEvent 由 stage.emitMwndEvent 调用（会话锁内）。excall 标记事件来自
// EXCALL 独立舞台，关闭收尾时清对应命名空间的窗状态。
func (h *hostBridge) onMwndEvent(excall bool, ev stage.MwndEvent) {
	if h == nil {
		return
	}
	// 关闭动画收尾：Rust clear_text_on_close_end 生效，清掉该窗正文/名字。
	// 必须在 Wait 阻塞之前做，否则等待期间画面仍挂着旧正文。
	if ev.CloseDone && ev.Index >= 0 {
		h.clearMwndTextAt(excall, ev.Stage, ev.Index)
	}
	if ev.List {
		// 列表级关闭（数值与单窗 OPEN/CLOSE 重叠，必须靠 List 区分）。
		switch ev.Op {
		case vm.ELM_MWNDLIST_CLOSE, vm.ELM_MWNDLIST_CLOSE_WAIT, vm.ELM_MWNDLIST_CLOSE_NOWAIT:
			stageIdx, _ := h.currentMwndStageIdx()
			if !excall && ev.Stage == stageIdx {
				h.messageVisible = false
			}
		default:
			return
		}
	} else {
		switch ev.Op {
		case vm.ELM_MWND_OPEN, vm.ELM_MWND_OPEN_WAIT, vm.ELM_MWND_OPEN_NOWAIT:
			if h.mwndTargetIsMainCurrent(excall, ev.Stage, ev.Index) {
				h.messageVisible = true
			}
		case vm.ELM_MWND_CLOSE, vm.ELM_MWND_CLOSE_WAIT, vm.ELM_MWND_CLOSE_NOWAIT:
			if h.mwndTargetIsMainCurrent(excall, ev.Stage, ev.Index) {
				h.messageVisible = false
			}
		default:
			return
		}
	}
	if ev.Wait && ev.AnimeTimeMS > 0 {
		// 脚本等动画结束；结果值已由本命令的 0 返回立即上栈（Rust push_ok
		// 同样在阻塞前推），等待结束时不再补推。
		ms := ev.AnimeTimeMS
		if ms < 0 {
			ms = 0
		}
		h.waitUntil = time.Now().Add(time.Duration(min(ms, int32(1<<30))) * time.Millisecond)
		h.timeWaitKey = false
		h.timeWaitResult = false
		h.waitKind = waitTime
		h.blockGen++
		h.RequestProcBoundary(vm.ProcTimeWait)
	}
}

// globalToMwndOp 复刻 Rust global_mwnd_op_from_global_op 中舞台能处理的子集。
func globalToMwndOp(op int32) (int32, bool) {
	switch op {
	case vm.ELM_GLOBAL_OPEN:
		return vm.ELM_MWND_OPEN, true
	case vm.ELM_GLOBAL_OPEN_WAIT:
		return vm.ELM_MWND_OPEN_WAIT, true
	case vm.ELM_GLOBAL_OPEN_NOWAIT:
		return vm.ELM_MWND_OPEN_NOWAIT, true
	case vm.ELM_GLOBAL_CLOSE:
		return vm.ELM_MWND_CLOSE, true
	case vm.ELM_GLOBAL_CLOSE_WAIT:
		return vm.ELM_MWND_CLOSE_WAIT, true
	case vm.ELM_GLOBAL_CLOSE_NOWAIT:
		return vm.ELM_MWND_CLOSE_NOWAIT, true
	case vm.ELM_GLOBAL_END_CLOSE:
		return vm.ELM_MWND_END_CLOSE, true
	case vm.ELM_GLOBAL_MSG_BLOCK:
		return vm.ELM_MWND_MSG_BLOCK, true
	case vm.ELM_GLOBAL_MSG_PP_BLOCK:
		return vm.ELM_MWND_MSG_PP_BLOCK, true
	case vm.ELM_GLOBAL_SIZE:
		return vm.ELM_MWND_SIZE, true
	case vm.ELM_GLOBAL_COLOR:
		return vm.ELM_MWND_COLOR, true
	case vm.ELM_GLOBAL_REP_POS:
		return vm.ELM_MWND_REP_POS, true
	case vm.ELM_GLOBAL_MSGBTN:
		return vm.ELM_MWND_MSGBTN, true
	case vm.ELM_GLOBAL_SET_WAKU:
		return vm.ELM_MWND_SET_WAKU, true
	case vm.ELM_GLOBAL_SET_FACE:
		return vm.ELM_MWND_SET_FACE, true
	case vm.ELM_GLOBAL_CLEAR_FACE:
		return vm.ELM_MWND_CLEAR_FACE, true
	case vm.ELM_GLOBAL_NEXT_MSG:
		return vm.ELM_MWND_NEXT_MSG, true
	case vm.ELM_GLOBAL_MULTI_MSG:
		return vm.ELM_MWND_MULTI_MSG, true
	}
	return 0, false
}

// currentMwndGlobalOp 把 GLOBAL 别名命令转发到当前 MWND 窗口。
// 返回 false 表示该 op 不在支持集合（调用方走旧兜底）。
func (h *hostBridge) currentMwndGlobalOp(op int32, args []vm.Value) bool {
	mwndOp, ok := globalToMwndOp(op)
	if !ok {
		return false
	}
	if h.s != nil && h.s.stage != nil {
		stageIdx, idx := h.currentMwndStageIdx()
		if _, handled := h.s.stage.DispatchMwndDirect(stageIdx, idx, mwndOp, args); handled {
			return true
		}
	}
	// 无舞台兜底：只处理开关类。
	switch mwndOp {
	case vm.ELM_MWND_OPEN, vm.ELM_MWND_OPEN_WAIT, vm.ELM_MWND_OPEN_NOWAIT:
		h.messageVisible = true
		return true
	case vm.ELM_MWND_CLOSE, vm.ELM_MWND_CLOSE_WAIT, vm.ELM_MWND_CLOSE_NOWAIT:
		h.messageVisible = false
		return true
	}
	return false
}

// globalMwndOpenClose 把 GLOBAL.OPEN/CLOSE 家族映射到当前 MWND 窗口
// （Rust global_mwnd_op_from_global_op → dispatch_current_mwnd_global_op）。
// 找不到当前窗口时退回只切换 messageVisible（旧行为），绝不让命令失败。
func (h *hostBridge) globalMwndOpenClose(op int32) {
	var mwndOp int32
	switch op {
	case vm.ELM_GLOBAL_OPEN:
		mwndOp = vm.ELM_MWND_OPEN
	case vm.ELM_GLOBAL_OPEN_WAIT:
		mwndOp = vm.ELM_MWND_OPEN_WAIT
	case vm.ELM_GLOBAL_OPEN_NOWAIT:
		mwndOp = vm.ELM_MWND_OPEN_NOWAIT
	case vm.ELM_GLOBAL_CLOSE:
		mwndOp = vm.ELM_MWND_CLOSE
	case vm.ELM_GLOBAL_CLOSE_WAIT:
		mwndOp = vm.ELM_MWND_CLOSE_WAIT
	case vm.ELM_GLOBAL_CLOSE_NOWAIT:
		mwndOp = vm.ELM_MWND_CLOSE_NOWAIT
	default:
		return
	}
	if h.s != nil && h.s.stage != nil {
		stageIdx, idx := h.currentMwndStageIdx()
		if _, handled := h.s.stage.DispatchMwndDirect(stageIdx, idx, mwndOp, nil); handled {
			return
		}
	}
	h.messageVisible = mwndOp == vm.ELM_MWND_OPEN || mwndOp == vm.ELM_MWND_OPEN_WAIT || mwndOp == vm.ELM_MWND_OPEN_NOWAIT
}
