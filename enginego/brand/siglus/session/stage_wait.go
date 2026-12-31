// SPDX-License-Identifier: MPL-2.0

package session

import (
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

func (h *hostBridge) onStageWait(req stage.StageWaitRequest) {
	if !req.Active() {
		return
	}
	h.stageWait = req
	h.keyDownSeen = false
	h.waitKind = waitStage
	h.blockGen++
	h.RequestProcBoundary(vm.ProcTimeWait)
}

func (h *hostBridge) finishStageWait(result int64) {
	req := h.stageWait
	h.stageWait = stage.StageWaitRequest{}
	if h.waitKind != waitStage {
		return
	}
	if req.Returns {
		h.StackPush(vm.IntValue(result))
	}
	h.waitKind = waitNone
	h.blockGen++
	h.scriptNeedsPump = true
}

func (h *hostBridge) tickStageWait() {
	if h.waitKind != waitStage {
		return
	}
	if !h.stageWait.Active() {
		h.finishStageWait(0)
	} else if h.stageWait.Kind == stage.StageWaitQuake && h.scriptSkipping() {
		h.stageWait.Finish()
		h.finishStageWait(0)
	}
}
