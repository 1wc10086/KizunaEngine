// SPDX-License-Identifier: MPL-2.0

package session

// FM_INTEVENT / FM_INTEVENTLIST 表单（对应 Rust runtime/forms/int_event.rs）。
//
// 根形态持有一个按 formID 索引的 IntEvent，列表形态持有按下标索引的
// 一组 IntEvent。SET/LOOP/TURN/END 完成后按 retForm 推默认值，WAIT/
// WAIT_KEY 进入事件等待（不推栈，等结束时由事件等待机制按 returns 补），
// CHECK 推当前是否在动。SET 前的具名参数 0 是初始值（原地重置事件，
// 不替换结构体——被跟踪的指针身份是等待续跑的前提）。

import (
	"kizuna/enginego/brand/siglus/vm"
)

func (h *hostBridge) intEventRoot(formID uint32) *intEventState {
	if h.forms.intEventRoots == nil {
		h.forms.intEventRoots = make(map[uint32]*intEventState, 4)
	}
	if ev, ok := h.forms.intEventRoots[formID]; ok && ev != nil {
		return ev
	}
	ev := h.newTrackedEvent(0)
	h.forms.intEventRoots[formID] = ev
	return ev
}

func (h *hostBridge) intEventListResize(formID uint32, n int) []*intEventState {
	if h.forms.intEventLists == nil {
		h.forms.intEventLists = make(map[uint32][]*intEventState, 4)
	}
	list := h.forms.intEventLists[formID]
	for len(list) < n {
		list = append(list, h.newTrackedEvent(0))
	}
	if len(list) > n {
		list = list[:n]
	}
	h.forms.intEventLists[formID] = list
	return list
}

// applyIntEventNamedInit 处理 SET 的具名初始化（id==0 的整数参数）。
func applyIntEventNamedInit(ev *intEventState, args []vm.Value) {
	for _, arg := range args {
		if arg.Kind != vm.VNamed || arg.Name != 0 {
			continue
		}
		if v, ok := arg.Unwrap().AsI64(); ok {
			ev.defValue = int32(v)
			ev.reinit()
		}
	}
}

// runIntEventFormOp 在一个 IntEvent 上执行子操作并提交相应的栈/等待效果。
// 返回 false 表示子操作未识别（调用方应走未处理路径）。
func (h *hostBridge) runIntEventFormOp(ev *intEventState, op int32, args []vm.Value, meta vm.CallMeta) bool {
	if op == vm.ELM_INTEVENT_SET || op == vm.ELM_INTEVENT_SET_REAL {
		applyIntEventNamedInit(ev, args)
	}
	waitKey, isWait, ok := runIntEventOp(ev, op, args)
	if !ok {
		return false
	}
	if isWait {
		h.startEventWait(ev, waitKey, meta.RetForm != int64(vm.FM_VOID))
		return true
	}
	if op == vm.ELM_INTEVENT_CHECK {
		h.StackPush(vm.IntValue(boolInt64(ev.checkEvent())))
		return true
	}
	h.pushDefault(meta.RetForm)
	return true
}

// intEventCommand 处理 FM_INTEVENT（15）与 FM_INTEVENTLIST（16）两种形态，
// formID 取链头的规范码（与 normalizeChainHead 一致）。
func (h *hostBridge) intEventCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		return false
	}
	formID := uint32(normalizeChainHead(chain))

	if formID == uint32(vm.FM_INTEVENTLIST) {
		if len(chain) >= 4 && chain[1] == vm.ElmArray {
			idx := int(max(int64(chain[2]), 0))
			list := h.intEventListResize(formID, idx+1)
			return h.runIntEventFormOp(list[idx], chain[3], args, meta)
		}
		if len(chain) >= 2 && chain[1] == vm.ELM_INTEVENTLIST_RESIZE {
			n := int(max(intArg(args, 0), 0))
			h.intEventListResize(formID, n)
			h.pushDefault(meta.RetForm)
			return true
		}
		return false
	}

	// 根形态：INTEVENT 本体上的子操作（chain[1]），赋值形态用 RHS 重置。
	ev := h.intEventRoot(formID)
	if meta.AlID == 1 && len(args) > 0 {
		if u := args[0].Unwrap(); u.Kind == vm.VInt {
			ev.defValue = int32(u.N)
			ev.reinit()
			h.pushDefault(meta.RetForm)
			return true
		}
	}
	op := int32(0)
	if len(chain) >= 2 {
		op = chain[1]
	}
	return h.runIntEventFormOp(ev, op, args, meta)
}
