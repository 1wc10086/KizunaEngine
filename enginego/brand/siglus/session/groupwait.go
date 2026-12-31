package session

import (
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

// OBJBTNGROUP.SEL/SEL_CANCEL 的阻塞等待（对应 Rust 的 wait_key 选择等待）。
//
// 语义：命令执行后 VM 停住（waitGroup），按钮命中经舞台 HitButton 写入
// 分组决定状态；宿主每帧 TickFrame 轮询 GroupDecided，决定/取消后唤醒
// VM。等待期间的 tap 走 enterButtonCommand（决定命令/分组决定），右键
// 在允许取消时置取消结果。step 映射为 StepWait（不走选择肢 overlay——
// 选择界面是脚本自己画的舞台按钮，宿主不应再弹一层）。
//
// 没有这一层时 GROUP.SEL 只置标志立即返回，脚本紧接着轮询
// GET_DECIDED_NO 会在单次 proc 内死循环（KMMC 标题菜单的真实故障：
// _01menu 75-76 行轮询，PC 在 60 条指令区间无限循环）。

type groupWaitState struct {
	runtime *stage.Runtime
	stage   int32
	idx     int32
	returns bool // SEL 命令带返回值时，唤醒需回填决定号（见下）
}

// onGroupSel 由舞台 GROUP.SEL/SEL_CANCEL 回调进入等待。
func (h *hostBridge) onGroupSel(runtime *stage.Runtime, stageIdx, idx int32, retForm int64) {
	if h == nil || h.forms == nil {
		return
	}
	h.ensureForms()
	h.forms.groupWait = &groupWaitState{runtime: runtime, stage: stageIdx, idx: idx, returns: retForm != int64(vm.FM_VOID)}
	h.waitKind = waitGroup
	h.blockGen++
}

// tickGroupWait 每帧检查分组决定状态，决定/取消后唤醒 VM。
// SEL 的返回值就是决定号（原版由输入桥在决定时压栈）：唤醒时把决定号
// 压宿主栈，VM 的延迟返回物化（materializeDelayedReturn）会取走它。
// 若 SEL 不带返回值（retForm=VOID），不压栈以免残留到下条命令。
func (h *hostBridge) tickGroupWait() {
	if h == nil || h.forms == nil || h.forms.groupWait == nil || h.waitKind != waitGroup {
		return
	}
	gw := h.forms.groupWait
	if gw.runtime.GroupDecided(gw.stage, gw.idx) {
		no, _ := gw.runtime.GroupDecidedNo(gw.stage, gw.idx)
		h.finishGroupWait(no)
	}
}

func (h *hostBridge) finishGroupWait(no int32) {
	gw := h.forms.groupWait
	if gw == nil {
		return
	}
	h.forms.groupWait = nil
	if h.waitKind != waitGroup {
		return
	}
	if gw.returns {
		h.StackPush(vm.IntValue(int64(no)))
	}
	h.waitKind = waitNone
	h.blockGen++
	h.scriptNeedsPump = true
}
