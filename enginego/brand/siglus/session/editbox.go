// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.EDITBOX 表单（对应 Rust runtime/forms/editbox.rs）。
//
// 编辑框个数取 Gameexe 的 EDITBOX.CNT（缺省 4、上限 256；没有声明时按
// 索引计数兜底）——原引擎在没有 #EDITBOX 的作品里也建 4 个，只靠脚本
// CREATE，所以不能以 0 起步。Go 侧没有内联编辑框渲染：SET_FOCUS 在已
// 创建时打开模态名字输入（promptName），提交后把文本写回框并把
// actionFlag 置为已决定，CHECK_DECIDED/CANCELED 读它。

import (
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const (
	editboxDefaultCnt = 4
	editboxMaxCnt     = 256

	editboxActionNotDecided = 0
	editboxActionDecided    = 1
	editboxActionCanceled   = -1
)

func (h *hostBridge) editboxCnt() int {
	if h.s == nil || h.s.gameexe == nil {
		return editboxDefaultCnt
	}
	if n, ok := h.s.gameexe.GetI64("EDITBOX.CNT"); ok && n >= 0 {
		return min(int(n), editboxMaxCnt)
	}
	if n := h.s.gameexe.IndexedCount("EDITBOX"); n > 0 {
		return min(n, editboxMaxCnt)
	}
	return editboxDefaultCnt
}

// ensureEditboxSize 把编辑框表扩到 n 个（建表时至少有配置个数）。
func (h *hostBridge) ensureEditboxSize(n int) {
	for len(h.forms.editboxes) < n {
		h.forms.editboxes = append(h.forms.editboxes, &editBoxState{actionFlag: editboxActionNotDecided})
	}
}

func editboxCreateLike(eb *editBoxState, x, y, w, hgt, mojiSize int32) {
	eb.created = true
	eb.visible = false
	eb.text = ""
	eb.cursor = 0
	eb.anchor = 0
	eb.hasAnchor = false
	eb.actionFlag = editboxActionNotDecided
	eb.x, eb.y, eb.w, eb.h = x, y, w, hgt
	eb.mojiSize = mojiSize
	eb.maxLen = 0
	eb.color = 0
	eb.password = false
	eb.focused = false
	// 对应 Rust 的 frame(0)：已创建即可见。
	eb.visible = eb.created
}

// beginEditPrompt 打开名字输入模态并登记完成回调（beginPrompt 定义在
// syscom.go，负责 waitKind/blockGen；收尾压栈按其约定由 onDone 做）。
func (h *hostBridge) beginEditPrompt(eb *editBoxState, returns bool) {
	box := eb
	h.beginPrompt(promptState{
		kind:       promptName,
		text:       eb.text,
		edit:       eb.text,
		returns:    returns,
		editTarget: eb,
	}, promptWaiter{
		kind:    promptName,
		returns: returns,
		onDone: func(result int64) {
			// 文本已由 SubmitName 写进 editTarget（finishPrompt 在回调前
			// 清掉 prompt，回调里读不到 prompt.edit）；这里只收尾并按
			// returns 压栈（beginPrompt 约定 onDone 负责压栈）。
			// result=-1 是空提交（取消，见 SubmitName）：保留原文本。
			if result == -1 {
				box.actionFlag = editboxActionCanceled
			} else {
				box.cursor = len(box.text)
				box.anchor = 0
				box.hasAnchor = false
				box.actionFlag = editboxActionDecided
			}
			if returns {
				h.StackPush(vm.IntValue(result))
			}
		},
	})
}

// SubmitName 实现 core.NamePrompter：名字输入对话框提交时把文本记入
// 当前 prompt 并直接写进 editTarget（收尾、置决定标志与压栈由
// beginEditPrompt 注册的 onDone 在下一泵完成）。
//
// Flutter 的 NameDialog 取消键提交空字符串（全应用约定：取消与空提交
// 同通道，Emon 等品牌同样如此），无法与"清空后确认"区分。原引擎取消
// 语义是保留文本并置 CHECK_CANCELED，故空提交一律按取消处理：不覆盖
// editTarget 文本，结果记 -1 由 onDone 置取消标志。
func (s *Session) SubmitName(name string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.host.forms == nil {
		return false
	}
	prompt := &s.host.forms.prompt
	if prompt.kind != promptName || prompt.hasResult {
		return false
	}
	prompt.edit = name
	prompt.hasResult = true
	if name == "" {
		prompt.result = -1
		return true
	}
	prompt.result = 0
	if prompt.editTarget != nil {
		prompt.editTarget.text = truncateRunes(name, prompt.editTarget.maxLen)
	}
	return true
}

// truncateRunes 按 rune 数裁文本（maxLen<=0 不限）；EDITBOX 的长度口径是字符数。
func truncateRunes(s string, maxLen int64) string {
	if maxLen <= 0 {
		return s
	}
	n := 0
	for i := range s {
		if int64(n) >= maxLen {
			return s[:i]
		}
		n++
	}
	return s
}

var _ core.NamePrompter = (*Session)(nil)

// editboxCommand 处理 GLOBAL.EDITBOX（chain[0]=ELM_GLOBAL_EDITBOX）。
func (h *hostBridge) editboxCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		return false
	}
	retForm := meta.RetForm
	isAssign := meta.AlID == 1

	// 列表形态：[form, EDITBOXLIST_CLEAR_INPUT] 或取长度。
	if len(chain) == 2 && chain[1] != vm.ElmArray {
		h.ensureEditboxSize(h.editboxCnt())
		if chain[1] == vm.ELM_EDITBOXLIST_CLEAR_INPUT && retForm == 0 {
			for _, eb := range h.forms.editboxes {
				eb.actionFlag = editboxActionNotDecided
			}
			return true
		}
		if retForm != 0 {
			h.StackPush(vm.IntValue(int64(len(h.forms.editboxes))))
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
	h.ensureEditboxSize(h.editboxCnt())
	if idx >= len(h.forms.editboxes) {
		// 下标超出配置个数：与 Rust 一样不建框，只给默认值。
		if retForm != 0 && !isAssign {
			h.pushDefault(retForm)
		}
		return true
	}
	eb := h.forms.editboxes[idx]
	op := chain[3]

	switch op {
	case vm.ELM_EDITBOX_CREATE:
		editboxCreateLike(eb, int32(intArg(args, 0)), int32(intArg(args, 1)),
			int32(intArg(args, 2)), int32(intArg(args, 3)), int32(intArg(args, 4)))
		// 扩展参（maxLen, moji color, password）：位置参 5/6/7 或按出现序的具名 int。
		eb.maxLen = positionalSoundInt(args, 5, 0)
		eb.color = int32(positionalSoundInt(args, 6, 0))
		eb.password = positionalSoundInt(args, 7, 0) != 0
		var namedInts []int64
		for _, a := range args {
			if a.Kind == vm.VNamed {
				if n, ok := a.Unwrap().AsI64(); ok {
					namedInts = append(namedInts, n)
				}
			}
		}
		if eb.maxLen == 0 && len(namedInts) > 0 {
			eb.maxLen = namedInts[0]
		}
		if eb.color == 0 && len(namedInts) > 1 {
			eb.color = int32(namedInts[1])
		}
		if !eb.password && len(namedInts) > 2 {
			eb.password = namedInts[2] != 0
		}
		eb.focused = true
	case vm.ELM_EDITBOX_DESTROY:
		*eb = editBoxState{actionFlag: editboxActionNotDecided}
	case vm.ELM_EDITBOX_SET_TEXT:
		text := ""
		for _, arg := range args {
			if s, ok := arg.AsStr(); ok {
				text = s
				break
			}
		}
		eb.text = truncateRunes(text, eb.maxLen)
		eb.cursor = len(eb.text)
		eb.anchor = 0
		eb.hasAnchor = false
	case vm.ELM_EDITBOX_GET_TEXT:
		if !isAssign {
			h.StackPush(vm.StrValue(eb.text))
		}
	case vm.ELM_EDITBOX_SET_FOCUS:
		if eb.created {
			eb.focused = true
			h.beginEditPrompt(eb, retForm != int64(vm.FM_VOID))
			return true // 等待开始，不推栈
		}
	case vm.ELM_EDITBOX_CLEAR_INPUT:
		eb.actionFlag = editboxActionNotDecided
	case vm.ELM_EDITBOX_CHECK_DECIDED:
		if !isAssign {
			h.StackPush(vm.IntValue(boolInt64(eb.actionFlag == editboxActionDecided)))
		}
	case vm.ELM_EDITBOX_CHECK_CANCELED:
		if !isAssign {
			h.StackPush(vm.IntValue(boolInt64(eb.actionFlag == editboxActionCanceled)))
		}
	default:
		if retForm != 0 && !isAssign {
			h.pushDefault(retForm)
		}
	}
	return true
}
