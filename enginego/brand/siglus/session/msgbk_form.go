// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.MSGBK 表单（对应 Rust runtime/forms/msgbk.rs）。
//
// 环形历史的写入统一走 global_more.go 的 msgbkAppend/msgbkSealCurrent
// （与 GLOBAL 根下的 CLEAR_MSGBK/INSERT_MSGBK_IMG 共用一份实现，本文件
// 不再另写环形逻辑）。debug 打开场景时具名参数 0 是场景名、1 是行号，
// 行号 <=0 时取当前行；场景解析不到（编号 <0）时不写入。

import (
	"kizuna/enginego/brand/siglus/vm"
)

func msgbkNamedStr(args []vm.Value, id int32) string {
	for _, a := range args {
		if a.Kind == vm.VNamed && a.Name == id {
			s, _ := a.Unwrap().AsStr()
			return s
		}
	}
	return ""
}

func msgbkNamedInt(args []vm.Value, id int32, fallback int64) int64 {
	for _, a := range args {
		if a.Kind == vm.VNamed && a.Name == id {
			if n, ok := a.Unwrap().AsI64(); ok {
				return n
			}
			return fallback
		}
	}
	return fallback
}

// resolveMsgbkScene 解析 debug 打开场景的 (sceneNo, lineNo)。
func (h *hostBridge) resolveMsgbkScene(args []vm.Value) (int32, int32) {
	sceneName := msgbkNamedStr(args, 0)
	sceneNo := int32(-1)
	if sceneName != "" {
		if h.s != nil && h.s.pck != nil {
			sceneNo = int32(h.s.pck.FindSceneNo(sceneName))
		}
	} else if h.s != nil && h.s.vm != nil {
		sceneNo = int32(h.s.vm.SceneNo())
	}
	lineNo := int32(msgbkNamedInt(args, 1, 0))
	if lineNo <= 0 {
		if h.s != nil && h.s.vm != nil {
			lineNo = h.s.vm.LineNo()
		}
	}
	if sceneNo < 0 {
		sceneNo = -1
	}
	return sceneNo, lineNo
}

func (h *hostBridge) getMsgbkState() *msgbkState {
	if h.forms.msgbk == nil {
		h.forms.msgbk = newMsgbkState()
	}
	return h.forms.msgbk
}

// msgbkCommand 处理 GLOBAL.MSGBK（chain[0]=ELM_GLOBAL_MSGBK）。
func (h *hostBridge) msgbkCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	st := h.getMsgbkState()
	switch chain[1] {
	case vm.ELM_MSGBK_INSERT_IMG:
		if file := stringArg(args, 0); file != "" {
			h.msgbkAppend(msgbkEntry{
				kind: 1, file: file,
				x: int32(intArg(args, 1)), y: int32(intArg(args, 2)),
			})
		}
	case vm.ELM_MSGBK_INSERT_MSG:
		msg := stringArg(args, 0)
		sceneNo, lineNo := h.resolveMsgbkScene(args)
		if sceneNo >= 0 {
			msgbkSealCurrent(st)
			if msg != "" {
				h.msgbkAppend(msgbkEntry{kind: 2, msg: msg, scnNo: sceneNo, lineNo: lineNo})
			}
		}
	case vm.ELM_MSGBK_GO_NEXT_MSG:
		msgbkSealCurrent(st)
	case vm.ELM_MSGBK_ADD_MSG:
		msg := stringArg(args, 0)
		sceneNo, lineNo := h.resolveMsgbkScene(args)
		if sceneNo >= 0 && msg != "" {
			h.msgbkAppend(msgbkEntry{kind: 2, msg: msg, scnNo: sceneNo, lineNo: lineNo})
		}
	case vm.ELM_MSGBK_ADD_KOE:
		koeNo := intArg(args, 0)
		charaNo := int64(-1)
		if len(args) > 1 {
			charaNo = intArg(args, 1)
		}
		sceneNo, lineNo := h.resolveMsgbkScene(args)
		if sceneNo >= 0 && koeNo >= 0 {
			h.msgbkAppend(msgbkEntry{kind: 3, koeNo: koeNo, charaNo: charaNo, scnNo: sceneNo, lineNo: lineNo})
		}
	case vm.ELM_MSGBK_ADD_NAMAE:
		name := stringArg(args, 0)
		sceneNo, lineNo := h.resolveMsgbkScene(args)
		if sceneNo >= 0 && name != "" {
			h.msgbkAppend(msgbkEntry{kind: 4, msg: name, scnNo: sceneNo, lineNo: lineNo})
		}
	default:
		return false
	}
	h.StackPush(vm.IntValue(0))
	return true
}
