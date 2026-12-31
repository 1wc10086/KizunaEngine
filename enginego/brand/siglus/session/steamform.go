// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.STEAM 表单（对应 Rust runtime/forms/steam.rs）。
//
// 这里没有真的 Steam 客户端：SET_ACHIEVEMENT 只把名称记进字符串属性、
// 把标志记进整数属性（与 Rust 的 globals 记账一致，方便脚本回读），
// RESET_ALL_STATUS 清掉这两张表。移动端不接 Steamworks。

import (
	"kizuna/enginego/brand/siglus/vm"
)

// steamCommand 处理 GLOBAL.STEAM（chain[0]=ELM_GLOBAL_STEAM）。
func (h *hostBridge) steamCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	formID := uint32(vm.ELM_GLOBAL_STEAM)
	op := chain[1]
	switch op {
	case vm.ELM_STEAM_SET_ACHIEVEMENT:
		if name := stringArg(args, 0); name != "" {
			m := h.forms.strProps[formID]
			if m == nil {
				m = make(map[int32]string, 4)
				h.forms.strProps[formID] = m
			}
			m[op] = name
			im := h.forms.intProps[formID]
			if im == nil {
				im = make(map[int32]int64, 4)
				h.forms.intProps[formID] = im
			}
			im[op] = 1
		}
		h.StackPush(vm.IntValue(0))
	case vm.ELM_STEAM_RESET_ALL_STATUS:
		delete(h.forms.intProps, formID)
		delete(h.forms.strProps, formID)
		h.StackPush(vm.IntValue(0))
	default:
		h.storeOrPushProp(formID, op, meta, args)
	}
	return true
}
