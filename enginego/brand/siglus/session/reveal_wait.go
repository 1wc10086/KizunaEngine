// SPDX-License-Identifier: MPL-2.0

package session

// 独立消息揭示等待与异步模式（对照 siglus_rs-main 的 VmWait 消息三态）。
//
// Rust 把消息等待拆成三个独立标志：
//   - message_reveal：MESSAGE_WAIT，只等逐字揭示完成；
//   - message_key_after_reveal：PP/R/PAGE 已把 MESSAGE_KEY_WAIT 压在
//     MESSAGE_WAIT 之下，揭示完成后升级为按键等待；
//   - message_key_wait：揭示完成后等实际按键。
//
// Go 的 hostBridge.waitKind 只表达"VM 是否阻塞"，无法区分"只等逐字"与
// "逐字后还要按键"。这里把该三态独立到每扇窗的 mwndTextState.revealWait，
// 由 updateReveal 在揭示打满时结算：只等逐字的等待自动解除（WAIT_MSG /
// CD_TEXT / PRINT），PP/R/PAGE 升级为按键等待继续阻塞，直到真实输入。
//
// 异步模式（SCRIPT.SET_ASYNC_MSG_MODE）与多块拼接（MWND.MULTI_MSG）按参考
// 不进入揭示等待：见 beginRevealOnlyWaitIfNeeded。

import (
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

// revealWaitPhase 是消息揭示等待的阶段。
type revealWaitPhase uint8

const (
	revealWaitNone   revealWaitPhase = iota // 无消息等待
	revealWaitReveal                        // MESSAGE_WAIT：只等逐字揭示
	revealWaitKey                           // MESSAGE_KEY_WAIT：等实际按键
)

// revealWait 是单扇消息窗的独立揭示等待状态。零值即无等待。
type revealWait struct {
	phase          revealWaitPhase
	keyAfterReveal bool // 揭示打满后升级为按键等待（PP/R/PAGE）
	clearOnAdvance bool // 按键推进后清窗（R/PAGE）
	started        time.Time
}

// begin 进入揭示等待。keyAfterReveal=false 对应 WAIT_MSG / CD_TEXT / PRINT，
// true 对应 PP/R/PAGE。
func (w *revealWait) begin(keyAfterReveal, clearOnAdvance bool) {
	w.phase = revealWaitReveal
	w.keyAfterReveal = keyAfterReveal
	w.clearOnAdvance = clearOnAdvance
	w.started = time.Now()
}

// active 报告是否处于消息等待（揭示或按键阶段）。
func (w *revealWait) active() bool { return w.phase != revealWaitNone }

// waitingKey 报告是否已揭示完、正在等实际按键。
func (w *revealWait) waitingKey() bool { return w.phase == revealWaitKey }

// revealComplete 在逐字揭示打满时调用：需要按键则升级为 key 态，否则释放。
// 返回 true 表示等待已完全释放，调用方应解除 VM 阻塞。
func (w *revealWait) revealComplete() bool {
	if w.phase != revealWaitReveal {
		return false
	}
	if w.keyAfterReveal {
		w.phase = revealWaitKey
		return false
	}
	w.finish()
	return true
}

// finish 结束等待并清空阶段（清窗/读档/重新揭示等边界）。
func (w *revealWait) finish() {
	w.phase = revealWaitNone
	w.keyAfterReveal = false
	w.clearOnAdvance = false
	w.started = time.Time{}
}

// beginRevealOnlyWait 进入当前主窗的"只等逐字揭示"等待（Rust wait_message_reveal）。
// 不封口回想缓冲、不收尾注音：那是 WAIT/R/PAGE 边界的事。
func (h *hostBridge) beginRevealOnlyWait() {
	h.beginRevealOnlyWaitFor(h.currentMwndText())
}

// beginRevealOnlyWaitFor 进入指定窗的"只等逐字揭示"等待。等待持有真实窗状态
// （h.waitMwnd），显式非主窗（EXCALL）不会在推进时重新找回主窗。
func (h *hostBridge) beginRevealOnlyWaitFor(st *mwndTextState) {
	st.revealWait.begin(false, false)
	h.waitMwnd = st
	h.waitKind = waitMessage
	h.clearMessageOnAdvance = false
	h.auto.waitStarted = time.Now()
	h.blockGen++
	h.RequestProcBoundary(vm.ProcMessageWait)
}

// beginRevealOnlyWaitIfNeeded 按参考 wait_after_mwnd_print_if_needed：
// 非异步模式且非多块拼接时，PRINT/CD_TEXT 追加文本后进入"只等逐字揭示"。
// 异步/多块期间脚本必须连续推进，否则会卡在揭示等待上。
func (h *hostBridge) beginRevealOnlyWaitIfNeeded() {
	h.beginRevealOnlyWaitIfNeededFor(h.currentMwndText())
}

// beginRevealOnlyWaitIfNeededFor 是 beginRevealOnlyWaitIfNeeded 的指定窗版本。
func (h *hostBridge) beginRevealOnlyWaitIfNeededFor(st *mwndTextState) {
	if h.script.asyncMsgMode || st.multiMsg {
		return
	}
	h.beginRevealOnlyWaitFor(st)
}

// settleRevealWait 在揭示推进后结算指定窗的揭示等待。只等逐字的等待在
// 打满时自动解除；PP/R/PAGE 升级为按键等待，继续阻塞到真实输入。
func (h *hostBridge) settleRevealWait(st *mwndTextState) {
	rw := &st.revealWait
	if rw.phase != revealWaitReveal {
		return
	}
	if st.revealLen < textRuneCount(st.text) {
		return
	}
	if rw.revealComplete() && h.waitMwnd == st {
		h.releaseRevealWait()
	}
}

// releaseRevealWait 解除"只等逐字"造成的 VM 阻塞。幂等：只在当前阻塞确为
// 消息等待时生效，避免误放 PP/R/PAGE 的按键等待。
func (h *hostBridge) releaseRevealWait() {
	if h.waitKind != waitMessage {
		return
	}
	h.waitKind = waitNone
	h.clearMessageOnAdvance = false
	h.waitMwnd = nil
	h.blockGen++
	h.scriptNeedsPump = true
}

// resetAsyncMsgModeOnce 复刻 Rust mark_mwnd_clear_ready 的一次性异步模式：
// clear 边界把 async_msg_mode_once 连同 async_msg_mode 一起清掉；持久异步
// （非 once）不受影响。
func (h *hostBridge) resetAsyncMsgModeOnce() {
	if h.script.asyncMsgModeOnce {
		h.script.asyncMsgMode = false
		h.script.asyncMsgModeOnce = false
	}
}
