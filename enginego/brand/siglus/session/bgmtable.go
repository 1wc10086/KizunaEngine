// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.BGMTABLE 表单（对应 Rust runtime/forms/bgm_table.rs）。
//
// BGM 条目来自 Gameexe 的 #BGM.nnn = "REGIST_NAME","file",start...，
// 听过标记保存在表单的 bgmFlags（布尔表）里，并以 all_flag 作缺省值：
// 声明条数之外的位置读到的就是 all_flag，所以 SET_ALL_FLAG 必须先改
// all_flag 再扩容填充，否则新扩出来的槽会带旧缺省值。

import (
	"strings"

	"kizuna/enginego/brand/siglus/vm"
)

// bgmDeclaredCount 返回 Gameexe 声明的 BGM 条数（无 Gameexe 时为 0）。
func (h *hostBridge) bgmDeclaredCount() int {
	if h.s == nil || h.s.gameexe == nil {
		return 0
	}
	if n, ok := h.s.gameexe.GetI64("BGM.CNT"); ok && n >= 0 {
		return int(n)
	}
	return h.s.gameexe.IndexedCount("BGM")
}

// bgmCountTotal 与 Rust bgm_count 一致：声明数、已分配标记数、已听名字数取最大。
func (h *hostBridge) bgmCountTotal() int {
	n := h.bgmDeclaredCount()
	if len(h.forms.bgmFlags) > n {
		n = len(h.forms.bgmFlags)
	}
	if len(h.forms.bgmListened) > n {
		n = len(h.forms.bgmListened)
	}
	return n
}

// ensureBgmFlagsSize 把标记表扩到声明条数，新增槽取当前 all_flag。
func (h *hostBridge) ensureBgmFlagsSize() {
	count := h.bgmDeclaredCount()
	for len(h.forms.bgmFlags) < count {
		h.forms.bgmFlags = append(h.forms.bgmFlags, h.forms.bgmAllFlag)
	}
}

func normalizeBgmName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// bgmRegistName 取第 i 条的注册名：元组第 0 项优先，其次 REGIST_NAME 字段。
func (h *hostBridge) bgmRegistName(index int) (string, bool) {
	if h.s == nil || h.s.gameexe == nil {
		return "", false
	}
	cfg := h.s.gameexe
	if entry, ok := cfg.GetIndexedEntry("BGM", index); ok && len(entry.ValueItems) > 0 {
		return trimQuotes(entry.ValueItems[0]), true
	}
	if v, ok := cfg.GetIndexedFieldUnquoted("BGM", index, "REGIST_NAME"); ok {
		return v, true
	}
	if v, ok := cfg.GetIndexedUnquoted("BGM", index); ok {
		return v, true
	}
	return "", false
}

func (h *hostBridge) bgmNoByRegistName(name string) (int, bool) {
	needle := normalizeBgmName(name)
	count := h.bgmDeclaredCount()
	for i := 0; i < count; i++ {
		regist, ok := h.bgmRegistName(i)
		if !ok {
			continue
		}
		if normalizeBgmName(regist) == needle {
			return i, true
		}
	}
	return 0, false
}

// markListenedByName 标记某注册名是否听过；找不到条目时返回 false 不改状态。
func (h *hostBridge) markListenedByName(name string, listened bool) bool {
	h.ensureBgmFlagsSize()
	index, ok := h.bgmNoByRegistName(name)
	if !ok {
		return false
	}
	for len(h.forms.bgmFlags) <= index {
		h.forms.bgmFlags = append(h.forms.bgmFlags, h.forms.bgmAllFlag)
	}
	h.forms.bgmFlags[index] = listened
	if h.forms.bgmListened == nil {
		h.forms.bgmListened = make(map[string]bool, 4)
	}
	h.forms.bgmListened[normalizeBgmName(name)] = listened
	return true
}

// bgmTableCommand 处理 GLOBAL.BGMTABLE（chain[0]=ELM_GLOBAL_BGMTABLE）。
func (h *hostBridge) bgmTableCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	switch chain[1] {
	case vm.ELM_BGMTABLE_GET_BGM_CNT:
		h.StackPush(vm.IntValue(int64(h.bgmCountTotal())))
	case vm.ELM_BGMTABLE_GET_LISTEN_BY_NAME:
		name, isStr := "", false
		if len(args) > 0 {
			name, isStr = args[0].AsStr()
		}
		if !isStr {
			h.StackPush(vm.IntValue(-1))
			return true
		}
		h.ensureBgmFlagsSize()
		result := int64(-1)
		if index, ok := h.bgmNoByRegistName(name); ok {
			v := h.forms.bgmAllFlag
			if index < len(h.forms.bgmFlags) {
				v = h.forms.bgmFlags[index]
			}
			result = boolInt64(v)
		}
		h.StackPush(vm.IntValue(result))
	case vm.ELM_BGMTABLE_SET_LISTEN_BY_NAME:
		name, isStr := "", false
		if len(args) > 0 {
			name, isStr = args[0].AsStr()
		}
		if !isStr {
			return true
		}
		h.markListenedByName(name, intArg(args, 1) != 0)
		// Rust 在 SET 路径不压栈（调用方按 VOID 取值），不要补推 0。
	case vm.ELM_BGMTABLE_SET_ALL_FLAG:
		listened := intArg(args, 0) != 0
		h.forms.bgmAllFlag = listened
		h.ensureBgmFlagsSize()
		for i := range h.forms.bgmFlags {
			h.forms.bgmFlags[i] = listened
		}
		for key := range h.forms.bgmListened {
			h.forms.bgmListened[key] = listened
		}
	default:
		return false
	}
	return true
}
