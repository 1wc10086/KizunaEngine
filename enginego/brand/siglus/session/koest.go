// SPDX-License-Identifier: MPL-2.0

package session

import (
	"kizuna/enginego/brand/siglus/vm"
)

// GLOBAL.KOE_ST（chain[0]=82）。对应 Rust forms/koe_st.rs（33 行）：
// 原版 C++ 的 tnm_command_proc_koe 是空桩——链停在 KOE_ST 本身时只把元素
// 引用作为返回值，任何子操作都按不支持处理并返回 false。语音播放走 KOE
// 其他路径，不经过这里。
func (h *hostBridge) koeStCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) == 0 || chain[0] != vm.ELM_GLOBAL_KOE_ST {
		return false
	}
	if len(chain) == 1 {
		// 无条件推引用：RetForm 为 VOID 时 dispatchCommand 会清栈，无副作用。
		h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		return true
	}
	return false
}
