// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.CGTABLE 表单（对应 Rust runtime/forms/cgtable.rs）。
//
// CG 目录表文件由 Gameexe 的 CGTABLE_FILE 指定（Rust tables.rs 的
// resolve_table_path 以 "cgm" 为缺省扩展名、在 dat/ 下解析）；这里懒加载
// 一次并缓存在表单状态里。FLAG 是完整的 i32 而不是布尔：只有恰好等于 1
// 才算"看过"（GET_LOOK_CNT 的口径），SET_LOOK_BY_NAME 写入任意值时照存。

import (
	"os"
	"path"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// ensureCgTableLoaded 懒加载 CG 目录表（只尝试一次，失败后不再重试）。
func (h *hostBridge) ensureCgTableLoaded() {
	if h.forms.cgTableLoaded {
		return
	}
	h.forms.cgTableLoaded = true
	h.forms.cgTable = nil
	if h.s == nil || h.s.gameexe == nil {
		return
	}
	name, ok := h.s.gameexe.GetUnquoted("CGTABLE_FILE")
	if !ok || strings.TrimSpace(name) == "" {
		return
	}
	rel := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if path.Ext(rel) == "" {
		rel += ".cgm"
	}
	filePath := h.s.findLooseFile(rel)
	if filePath == "" {
		filePath = h.s.findLooseFile("dat/" + path.Base(rel))
	}
	if filePath == "" {
		core.Logf("siglus: CGTABLE file %q not found", name)
		return
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		core.Logf("siglus: CGTABLE read %s: %v", filePath, err)
		return
	}
	table, err := format.CgTableFromBytes(raw)
	if err != nil {
		core.Logf("siglus: CGTABLE parse %s: %v", filePath, err)
		return
	}
	h.forms.cgTable = table
}

// cgFlagCountCap 返回 Gameexe 声明的 FLAG 容量下限（CGTABLE_FLAG_CNT）。
func (h *hostBridge) cgFlagCountCap() int {
	if h.s == nil || h.s.gameexe == nil {
		return 0
	}
	if n, ok := h.s.gameexe.GetI64("CGTABLE_FLAG_CNT"); ok && n > 0 {
		return int(n)
	}
	return 0
}

// ensureCgFlagsSize 扩容标记表（至少 size 或声明容量，新增槽为 0）。
func (h *hostBridge) ensureCgFlagsSize(size int) {
	want := size
	if cap := h.cgFlagCountCap(); cap > want {
		want = cap
	}
	for len(h.forms.cgFlags) < want {
		h.forms.cgFlags = append(h.forms.cgFlags, 0)
	}
}

func (h *hostBridge) getCgFlag(flagNo int32) int64 {
	if flagNo < 0 || int(flagNo) >= len(h.forms.cgFlags) {
		return 0
	}
	return int64(h.forms.cgFlags[flagNo])
}

func (h *hostBridge) setCgFlag(flagNo int32, value int64) {
	if flagNo < 0 {
		return
	}
	idx := int(flagNo)
	h.ensureCgFlagsSize(idx + 1)
	h.forms.cgFlags[idx] = int32(value)
}

func (h *hostBridge) markPictureSeen(name string) {
	if h.forms == nil || h.forms.cgTableOff {
		return
	}
	h.ensureCgTableLoaded()
	if h.forms.cgTable == nil {
		return
	}
	if entry, ok := h.forms.cgTable.FindByName(name); ok {
		h.setCgFlag(entry.FlagNo, 1)
	}
}

// cgtableLookCnt 数"看过"的条目数（标记恰好为 1 才算，与 Rust 一致）。
func (h *hostBridge) cgtableLookCnt() int64 {
	h.ensureCgTableLoaded()
	if h.forms.cgTable == nil {
		return 0
	}
	var cnt int64
	for i := range h.forms.cgTable.Entries {
		e := &h.forms.cgTable.Entries[i]
		if e.FlagNo >= 0 && h.getCgFlag(e.FlagNo) == 1 {
			cnt++
		}
	}
	return cnt
}

func (h *hostBridge) cgTableCnt() int64 {
	h.ensureCgTableLoaded()
	if h.forms.cgTable == nil {
		return 0
	}
	return int64(len(h.forms.cgTable.Entries))
}

// cgtableCommand 处理 GLOBAL.CGTABLE（chain[0]=ELM_GLOBAL_CGTABLE）。
func (h *hostBridge) cgtableCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	formID := uint32(normalizeChainHead(chain))
	op := chain[1]

	// FLAG 数组形态：[form, FLAG, ARRAY, idx]，整值读写。
	if op == vm.ELM_CGTABLE_FLAG {
		if len(chain) >= 4 && chain[2] == vm.ElmArray {
			idx := chain[3]
			if idx < 0 {
				h.StackPush(vm.IntValue(0))
				return true
			}
			h.ensureCgFlagsSize(int(idx) + 1)
			if meta.AlID == 1 {
				h.forms.cgFlags[idx] = int32(intArg(args, 0))
				h.StackPush(vm.IntValue(0))
			} else {
				h.StackPush(vm.IntValue(int64(h.forms.cgFlags[idx])))
			}
		} else {
			h.StackPush(vm.IntValue(0))
		}
		return true
	}

	switch op {
	case vm.ELM_CGTABLE_SET_DISABLE:
		h.forms.cgTableOff = true
		h.StackPush(vm.IntValue(0))
	case vm.ELM_CGTABLE_SET_ENABLE:
		h.forms.cgTableOff = false
		h.StackPush(vm.IntValue(0))
	case vm.ELM_CGTABLE_SET_ALL_FLAG:
		v := intArg(args, 0)
		h.ensureCgTableLoaded()
		if h.forms.cgTable != nil {
			for i := range h.forms.cgTable.Entries {
				h.setCgFlag(h.forms.cgTable.Entries[i].FlagNo, v)
			}
		}
		h.StackPush(vm.IntValue(0))
	case vm.ELM_CGTABLE_GET_CG_CNT:
		h.StackPush(vm.IntValue(h.cgTableCnt()))
	case vm.ELM_CGTABLE_GET_LOOK_CNT:
		h.StackPush(vm.IntValue(h.cgtableLookCnt()))
	case vm.ELM_CGTABLE_GET_LOOK_PERCENT:
		total := h.cgTableCnt()
		looked := h.cgtableLookCnt()
		percent := int64(0)
		if total > 0 && looked > 0 {
			if raw := looked * 100 / total; raw <= 0 {
				percent = 1
			} else {
				percent = raw
			}
		}
		h.StackPush(vm.IntValue(percent))
	case vm.ELM_CGTABLE_GET_FLAG_NO_BY_NAME:
		h.ensureCgTableLoaded()
		result := int64(-1)
		if h.forms.cgTable != nil {
			if e, ok := h.forms.cgTable.FindByName(stringArg(args, 0)); ok {
				result = int64(e.FlagNo)
			}
		}
		h.StackPush(vm.IntValue(result))
	case vm.ELM_CGTABLE_GET_LOOK_BY_NAME:
		h.ensureCgTableLoaded()
		result := int64(-1)
		if h.forms.cgTable != nil {
			if e, ok := h.forms.cgTable.FindByName(stringArg(args, 0)); ok {
				result = h.getCgFlag(e.FlagNo)
			}
		}
		h.StackPush(vm.IntValue(result))
	case vm.ELM_CGTABLE_SET_LOOK_BY_NAME:
		h.ensureCgTableLoaded()
		if h.forms.cgTable != nil {
			if e, ok := h.forms.cgTable.FindByName(stringArg(args, 0)); ok {
				h.setCgFlag(e.FlagNo, intArg(args, 1))
			}
		}
		h.StackPush(vm.IntValue(0))
	case vm.ELM_CGTABLE_GET_NAME_BY_FLAG_NO:
		h.ensureCgTableLoaded()
		name := ""
		if h.forms.cgTable != nil {
			if e, ok := h.forms.cgTable.FindByFlag(int32(intArg(args, 0))); ok {
				name = e.Name
			}
		}
		h.StackPush(vm.StrValue(name))
	default:
		h.storeOrPushProp(formID, op, meta, args)
	}
	return true
}
