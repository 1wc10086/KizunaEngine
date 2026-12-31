// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.MASK 表单（对应 Rust runtime/forms/mask.rs）。
//
// 每个遮罩持有一对 X/Y IntEvent（创建时即登记跟踪，tick 时统一推进）。
// 标量 X/Y 的读是 total_value（curValue），写是 set_value + frame；
// X_EVE/Y_EVE 的子操作走公共的 runIntEventOp，WAIT 变体进入事件等待。

import (
	"kizuna/enginego/brand/siglus/vm"
)

func (h *hostBridge) maskCnt() int {
	if h.s == nil || h.s.gameexe == nil {
		return 0
	}
	return h.s.gameexe.IndexedCount("MASK")
}

// ensureMaskSize 把遮罩表扩到 n 个；新元素即登记其 X/Y 事件以便 tick。
func (h *hostBridge) ensureMaskSize(n int) {
	for len(h.forms.masks) < n {
		mask := newMaskState()
		h.trackEvent(mask.xEv)
		h.trackEvent(mask.yEv)
		h.forms.masks = append(h.forms.masks, mask)
	}
}

// maskCommand 处理 GLOBAL.MASK（chain[0]=ELM_GLOBAL_MASK）。
func (h *hostBridge) maskCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		return false
	}
	retForm := meta.RetForm

	// 列表形态的 GET_SIZE：[form, MASKLIST_GET_SIZE]。
	if len(chain) == 2 && chain[1] != vm.ElmArray {
		if chain[1] == vm.ELM_MASKLIST_GET_SIZE {
			if cnt := h.maskCnt(); cnt > 0 {
				h.ensureMaskSize(cnt)
			}
			if retForm != 0 {
				h.StackPush(vm.IntValue(int64(len(h.forms.masks))))
			}
		}
		return true
	}
	if len(chain) < 4 || chain[1] != vm.ElmArray {
		if retForm != 0 {
			h.pushDefault(retForm)
		}
		return true
	}

	idx := int(max(int64(chain[2]), 0))
	want := idx + 1
	if cnt := h.maskCnt(); cnt > want {
		want = cnt
	}
	h.ensureMaskSize(want)
	mask := h.forms.masks[idx]
	op := chain[3]

	// 事件子形态：[form, ARRAY, idx, X_EVE|Y_EVE, subOp]。
	if len(chain) >= 5 {
		var ev *intEventState
		switch op {
		case vm.ELM_MASK_X_EVE:
			ev = mask.xEv
		case vm.ELM_MASK_Y_EVE:
			ev = mask.yEv
		default:
			return true
		}
		subOp := chain[4]
		waitKey, isWait, ok := runIntEventOp(ev, subOp, args)
		if !ok {
			return true
		}
		if isWait {
			h.startEventWait(ev, waitKey, retForm != int64(vm.FM_VOID))
			return true
		}
		if subOp == vm.ELM_INTEVENT_CHECK {
			result := int64(0)
			if retForm != 0 && ev.checkEvent() {
				result = 1
			}
			h.StackPush(vm.IntValue(result))
		}
		return true
	}

	switch op {
	case vm.ELM_MASK_INIT:
		mask.reinit()
	case vm.ELM_MASK_CREATE:
		name, hasName := "", false
		if len(args) > 0 {
			name, hasName = args[0].AsStr()
		}
		mask.reinit()
		mask.name = name
		mask.hasName = hasName
	case vm.ELM_MASK_X:
		switch meta.AlID {
		case 0:
			if retForm != 0 {
				h.StackPush(vm.IntValue(int64(mask.xEv.totalValue())))
			}
		case 1:
			mask.xEv.setValue(int32(intArg(args, 0)))
			mask.xEv.frame()
		}
	case vm.ELM_MASK_Y:
		switch meta.AlID {
		case 0:
			if retForm != 0 {
				h.StackPush(vm.IntValue(int64(mask.yEv.totalValue())))
			}
		case 1:
			mask.yEv.setValue(int32(intArg(args, 0)))
			mask.yEv.frame()
		}
	default:
		if retForm != 0 {
			h.pushDefault(retForm)
		}
	}
	return true
}
