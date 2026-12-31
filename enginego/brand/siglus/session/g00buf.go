// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.G00BUF 表单（对应 Rust runtime/forms/g00buf.rs）。
//
// 槽位记录供存档使用的名称，舞台为每个槽位保留相应图册。容量取
// Gameexe 的 G00BUF 索引计数，缺省 64；按访问下标扩容。

import (
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const defaultG00bufCnt = 64

func (h *hostBridge) configuredG00bufCnt() int {
	if h.s != nil && h.s.gameexe != nil {
		if n := h.s.gameexe.IndexedCount("G00BUF"); n > 0 {
			return n
		}
	}
	return defaultG00bufCnt
}

func (h *hostBridge) ensureG00bufSize(idx int) {
	want := idx + 1
	if cnt := h.configuredG00bufCnt(); cnt > want {
		want = cnt
	}
	for len(h.forms.g00bufs) < want {
		h.forms.g00bufs = append(h.forms.g00bufs, "")
	}
}

func compositeSlotOpKey(idx, op int32) int32 {
	return ((idx & 0x7fff) << 16) ^ (op & 0xffff)
}

func (h *hostBridge) loadG00BufFile(slot int, name string) bool {
	if h.s == nil || h.s.stage == nil {
		return false
	}
	if name == "" {
		h.s.stage.FreeG00Buffer(slot)
		return false
	}
	if err := h.s.stage.SetG00Buffer(slot, name); err != nil {
		core.Logf("siglus: G00BUF load %q: %v", name, err)
		return false
	}
	return true
}

func (h *hostBridge) restoreG00Buffers(names []string) {
	if h.s != nil && h.s.stage != nil {
		h.s.stage.FreeG00Buffers()
	}
	h.forms.g00bufs = append([]string(nil), names...)
	for slot, name := range names {
		if name != "" {
			h.loadG00BufFile(slot, name)
		}
	}
}

// g00bufCommand 处理 GLOBAL.G00BUF（chain[0]=ELM_GLOBAL_G00BUF）。
func (h *hostBridge) g00bufCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	formID := uint32(normalizeChainHead(chain))
	op := chain[1]

	if op == vm.ELM_G00BUFLIST_GET_SIZE {
		size := len(h.forms.g00bufs)
		if cnt := h.configuredG00bufCnt(); cnt > size {
			size = cnt
		}
		h.StackPush(vm.IntValue(int64(size)))
		return true
	}
	if op == vm.ELM_G00BUFLIST_FREE_ALL {
		if h.s != nil && h.s.stage != nil {
			h.s.stage.FreeG00Buffers()
		}
		clear(h.forms.g00bufs)
		h.StackPush(vm.IntValue(0))
		return true
	}

	if op != vm.ElmArray {
		h.storeOrPushProp(formID, op, meta, args)
		return true
	}
	if len(chain) < 4 {
		h.StackPush(vm.IntValue(0))
		return true
	}
	idx := chain[2]
	if idx < 0 {
		h.StackPush(vm.IntValue(0))
		return true
	}
	h.ensureG00bufSize(int(idx))
	bufOp := chain[3]
	switch bufOp {
	case vm.ELM_G00BUF_LOAD:
		name := stringArg(args, 0)
		if h.loadG00BufFile(int(idx), name) {
			h.forms.g00bufs[idx] = name
		} else {
			h.forms.g00bufs[idx] = ""
		}
		h.StackPush(vm.IntValue(0))
	case vm.ELM_G00BUF_FREE:
		if h.s != nil && h.s.stage != nil {
			h.s.stage.FreeG00Buffer(int(idx))
		}
		h.forms.g00bufs[idx] = ""
		h.StackPush(vm.IntValue(0))
	default:
		h.storeOrPushProp(formID, compositeSlotOpKey(idx, bufOp), meta, args)
	}
	return true
}
