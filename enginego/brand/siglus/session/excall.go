// SPDX-License-Identifier: MPL-2.0

package session

// EXCALL 表单（chain[0]=ELM_GLOBAL_EXCALL=65），对应 Rust
// runtime/forms/excall.rs。链形态：
//   [65, ELM_EXCALL_*op, tail...]           （selector 缺省为 1）
//   [65, ElmArray, selector(0|1), op, tail...]
//
// EXCALL[1] 是系统界面场景（配置/存读档菜单场景）私有的对象空间：它有独立的
// 标志表（F）、计数器表、帧动作表与舞台列表。Go 侧的隔离方式：
//   - 标志表与帧动作走“合成表单键”（synthExcallKey，与 Rust 的
//     synth_form_key 同式），handler 按链头取键即可天然隔离；
//   - 计数器走 extra 里的私有列表，转发时临时交换 h.counters（counterCommand
//     只认全局列表，见 counter.go），调用后换回。
//
// 子操作在 ALLOC 前访问（selector=1 且 op 属于 child_requires_ready 集合）
// 时只推默认值并记日志，与 Rust 一致。

import (
	"slices"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// synthExcallKey 与 Rust synth_form_key 同式：(base<<8) ^ (selector&0xf)<<4 ^ (op&0xf)。
func synthExcallKey(selector, op int32) uint32 {
	return (uint32(vm.ELM_GLOBAL_EXCALL) << 8) ^ ((uint32(selector) & 0xf) << 4) ^ (uint32(op) & 0xf)
}

func (h *hostBridge) excallLocalFKey() uint32 {
	return synthExcallKey(1, vm.ELM_EXCALL_F)
}

// excallCounters 取 selector 私有的计数器列表指针（存 extra）。
func (h *hostBridge) excallCounters(selector int32) *[]counter {
	h.ensureExtra()
	key := "excallCounters1"
	if selector == 0 {
		key = "excallCounters0"
	}
	return formExtra[*[]counter](h, key, func() *[]counter {
		l := make([]counter, 0)
		return &l
	})
}

func (h *hostBridge) excallGameexeCount(keys []string, def, max int) int {
	if h.s != nil && h.s.gameexe != nil {
		for _, k := range keys {
			if v, ok := h.s.gameexe.GetI64(k); ok && v >= 0 {
				return int(min(v, int64(max)))
			}
		}
	}
	return def
}

func excallStageIndex(op int32) (int32, bool) {
	// EXCALL 的 FRONT/BACK/NEXT 码不是舞台下标；原引擎映射为 BACK=0 FRONT=1 NEXT=2。
	switch op {
	case vm.ELM_EXCALL_FRONT:
		return 1, true
	case vm.ELM_EXCALL_BACK:
		return 0, true
	case vm.ELM_EXCALL_NEXT:
		return 2, true
	}
	return 0, false
}

func excallChildRequiresReady(op int32) bool {
	switch op {
	case vm.ELM_EXCALL_STAGE, vm.ELM_EXCALL_FRONT, vm.ELM_EXCALL_BACK, vm.ELM_EXCALL_NEXT,
		vm.ELM_EXCALL_COUNTER, vm.ELM_EXCALL_F, vm.ELM_EXCALL_FRAME_ACTION,
		vm.ELM_EXCALL_FRAME_ACTION_CH, vm.ELM_EXCALL_SCRIPT:
		return true
	}
	return false
}

func (h *hostBridge) excallEnsureMaps() {
	if h.forms.intLists == nil {
		h.forms.intLists = make(map[uint32][]int32, 8)
	}
	if h.forms.frameActions == nil {
		h.forms.frameActions = make(map[uint32]*frameActionReg, 4)
	}
	if h.forms.frameActionLists == nil {
		h.forms.frameActionLists = make(map[uint32][]*frameActionReg, 4)
	}
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
}

// excallAlloc 对应 OP_4：分配 EXCALL[1] 的私有表并置 ready。
func (h *hostBridge) excallAlloc() {
	// EXCALL[1] 是独立舞台形态（Rust stage_forms[normal^0x4000]）：对象/
	// MWND/分组/效果各自一份，与主舞台互不覆盖。首次 ALLOC 时建立，
	// 与主舞台共用图片仓库（纹理 ID 不撞车）。
	if h.s == nil || h.s.stage == nil {
		return
	}
	if h.s.excall == nil {
		h.s.excall = h.s.stage.NewExcallStage()
		h.s.configureStage(h.s.excall)
		h.s.excall.EnsureGameexeLists()
	}
	h.excallEnsureMaps()
	fKey := h.excallLocalFKey()
	fCount := h.excallGameexeCount([]string{"#FLAG.CNT", "FLAG.CNT"}, 1000, 10000)
	l := h.forms.intLists[fKey]
	for len(l) < fCount {
		l = append(l, 0)
	}
	h.forms.intLists[fKey] = l[:fCount]

	counterCount := h.excallGameexeCount([]string{"#COUNTER.CNT", "COUNTER.CNT"}, 16, 256)
	cl := h.excallCounters(1)
	for len(*cl) < counterCount {
		*cl = append(*cl, counter{})
	}

	faKey := synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION)
	if _, ok := h.forms.frameActions[faKey]; !ok {
		h.forms.frameActions[faKey] = &frameActionReg{formChain: []int32{int32(faKey)}}
	}

	chKey := synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION_CH)
	chCount := h.excallGameexeCount([]string{"#FRAME_ACTION_CH.CNT", "FRAME_ACTION_CH.CNT"}, 4, 256)
	chList := h.forms.frameActionLists[chKey]
	for len(chList) < chCount {
		chList = append(chList, nil)
	}
	h.forms.frameActionLists[chKey] = chList[:chCount]

	// 独立舞台的对象列表在 NewExcallStage/EnsureGameexeLists 里已按 OBJECT.CNT
	// 与 Gameexe 计数铺好（EXCALL 对象槽全可用，不继承 #OBJECT.*.USE）。
	h.forms.excallReady = true
}

// releaseExcallStage 释放 EXCALL 独立舞台（场景重启/关闭/ALLOC 重建时调用）。
// 不排队 finish：这些路径是整体丢弃，系统场景自己的 FREE 才需要回调。
func (h *hostBridge) releaseExcallStage() {
	if h == nil || h.s == nil {
		return
	}
	if h.s.excall != nil {
		if h.pointerStage == h.s.excall {
			h.cancelPointerPress()
		}
		if h.hoverStage == h.s.excall {
			h.hoverStage = nil
		}
		if gw := h.forms.groupWait; gw != nil && gw.runtime == h.s.excall {
			h.finishGroupWait(-1)
		}
		if h.stageWait.Runtime == h.s.excall {
			h.finishStageWait(0)
		}
		if h.wipeWaitStage == h.s.excall {
			if h.waitKind == waitWipe {
				h.endWipeWait(0)
			}
			h.wipeWaitStage = nil
		}
		h.releaseExcallMwndText()
		if h.s.stage != nil {
			h.s.stage.InvalidateExcallComposition()
		}
	}
	h.s.excall = nil
	if h.forms != nil {
		h.forms.excallReady = false
		h.forms.excallFreePending = false
	}
}

// excallBeginFree queues the original finish order. The VM drains the
// callbacks at the command boundary while their EXCALL objects remain valid.
func (h *hostBridge) excallBeginFree() {
	h.excallEnsureMaps()
	if h.forms.excallFreePending {
		return
	}
	faKey := synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION)
	chKey := synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION_CH)

	if reg, ok := h.forms.frameActions[faKey]; ok && reg != nil {
		h.queueFrameActionFinish(reg, []int32{int32(faKey)}, nil, false)
	}
	for idx, reg := range h.forms.frameActionLists[chKey] {
		if reg != nil {
			h.queueFrameActionFinish(reg, []int32{int32(chKey), vm.ElmArray, int32(idx)}, nil, false)
		}
	}
	// 对象级 FRAME_ACTION(_CH)：EXCALL 舞台上的对象被释放前同样要排队 finish
	// （Rust queue_stage_form_finishes 遍历对象/MWND/BTNSELITEM）。
	if h.s != nil {
		h.queueObjectFrameFinishesForForm(h.s.excallStageFormID())
	}
	h.forms.excallFreePending = true
	if len(h.frameActionPendingQueue()) == 0 {
		h.finishExcallFree()
	} else {
		h.RequestProcBoundary(vm.ProcScript)
	}
}

func (h *hostBridge) finishExcallFree() {
	if !h.forms.excallFreePending {
		return
	}
	for batch := 0; batch < 64; batch++ {
		pending := h.frameActionPendingQueue()
		if len(pending) == 0 {
			break
		}
		delete(h.forms.extra, "faPendingFinishes")
		for _, item := range pending {
			h.runInlineFrameActionFinish(item)
		}
	}
	if len(h.frameActionPendingQueue()) != 0 {
		core.Logf("siglus: EXCALL.FREE frame action finish queue did not drain")
		delete(h.forms.extra, "faPendingFinishes")
	}
	delete(h.forms.intLists, h.excallLocalFKey())
	delete(h.forms.extra, "excallCounters1")
	delete(h.forms.frameActions, synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION))
	delete(h.forms.frameActionLists, synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION_CH))
	for key := range h.forms.objectFrameActions {
		if key.form == excallStageChainHead() {
			delete(h.forms.objectFrameActions, key)
		}
	}
	if events, ok := h.forms.extra["objectEvents"].(map[objectEventKey]*intEventState); ok {
		removed := make(map[*intEventState]bool)
		for key, event := range events {
			if key.form == 1 {
				if event != nil {
					event.endEvent()
					removed[event] = true
				}
				delete(events, key)
			}
		}
		h.forms.events = slices.DeleteFunc(h.forms.events, func(event *intEventState) bool {
			return removed[event]
		})
	}
	h.excallFont.fontName = ""
	h.releaseExcallStage()
}

// excallStageChainHead 是 EXCALL[1] 私有舞台形态的链头码（session 内共用）。
func excallStageChainHead() int32 { return int32(vm.ELM_GLOBAL_STAGE) ^ 0x4000 }

// stageFormIDForSelector 对应 Rust excall_stage_form_key：selector=0 → 主舞台，
// selector=1 → EXCALL 本地舞台（normal^0x4000）。EXCALL[0]/[1] 的 STAGE 与
// FRONT/BACK/NEXT 分别落在这两个形态上。
func (h *hostBridge) stageFormIDForSelector(selector int32) uint32 {
	if selector == 0 {
		return uint32(vm.ELM_GLOBAL_STAGE)
	}
	return uint32(vm.ELM_GLOBAL_STAGE) ^ 0x4000
}

// excallForwardStage 把舞台类子操作翻译成舞台链并转发给 stage.Dispatch。
func (h *hostBridge) excallForwardStage(translated []int32, args []vm.Value, meta vm.CallMeta) bool {
	meta.Element = translated
	if h.interceptMovieSeekTime(translated) || h.dispatchStageCommand(translated, args, meta) ||
		h.objectEventCommand(translated, args, meta) {
		return true
	}
	h.pushDefault(meta.RetForm)
	return true
}

func (h *hostBridge) excallCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if h == nil || h.forms == nil || len(chain) < 2 {
		return false
	}
	selector := int32(1)
	opPos := 1
	if len(chain) >= 3 && chain[1] == vm.ElmArray && (chain[2] == 0 || chain[2] == 1) {
		selector = chain[2]
		opPos = 3
	}
	if opPos >= len(chain) {
		h.pushDefault(meta.RetForm)
		return true
	}
	op := chain[opPos]
	tail := append([]int32(nil), chain[opPos+1:]...)

	switch op {
	case vm.ELM_EXCALL_ALLOC:
		if selector != 1 {
			core.Logf("siglus: EXCALL.ALLOC requires EXCALL[1], selector=%d", selector)
			h.pushDefault(meta.RetForm)
			return true
		}
		h.excallAlloc()
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_EXCALL_FREE:
		if selector != 1 {
			core.Logf("siglus: EXCALL.FREE requires EXCALL[1], selector=%d", selector)
			h.pushDefault(meta.RetForm)
			return true
		}
		h.excallBeginFree()
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_EXCALL_CHECK_ALLOC:
		h.StackPush(vm.IntValue(boolInt64(selector == 1 && h.forms.excallReady)))
		return true
	case vm.ELM_EXCALL_IS_EXCALL:
		v := false
		if h.globals != nil {
			v = h.globals.ExcallState.ExCallFlag
		}
		h.StackPush(vm.IntValue(boolInt64(v)))
		return true
	}

	if selector == 1 && excallChildRequiresReady(op) && !h.forms.excallReady {
		core.Logf("siglus: EXCALL child accessed before ALLOC: op=%d chain=%v", op, chain)
		h.pushDefault(meta.RetForm)
		return true
	}

	switch op {
	case vm.ELM_EXCALL_STAGE:
		translated := append([]int32{int32(h.stageFormIDForSelector(selector))}, tail...)
		return h.excallForwardStage(translated, args, meta)
	case vm.ELM_EXCALL_FRONT, vm.ELM_EXCALL_BACK, vm.ELM_EXCALL_NEXT:
		idx, _ := excallStageIndex(op)
		translated := []int32{int32(h.stageFormIDForSelector(selector)), vm.ElmArray, idx}
		translated = append(translated, tail...)
		return h.excallForwardStage(translated, args, meta)
	case vm.ELM_EXCALL_COUNTER:
		// counterCommand 只认全局计数器列表；临时交换为 selector 私有列表后转发。
		// WAIT 在本地列表上登记（counterWait.list），tickCounters 同钟推进
		// 本地列表并按该指针判完成——旧实现直接拒绝 WAIT 导致脚本假推进。
		cl := h.excallCounters(selector)
		saved := h.counters
		h.counters = *cl
		translated := append([]int32{vm.ELM_GLOBAL_COUNTER}, tail...)
		handled := h.counterCommand(translated, args, meta)
		*cl = h.counters
		h.counters = saved
		if h.waitKind == waitCounter {
			h.counterWait.list = cl
		}
		if !handled {
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_EXCALL_F:
		// selector=0 用全局 F 表（ELM_GLOBAL_F），selector=1 用 ALLOC 时的合成键表。
		key := synthExcallKey(selector, op)
		if selector == 0 {
			key = uint32(vm.ELM_GLOBAL_F)
		}
		translated := append([]int32{int32(key)}, tail...)
		fwd := vm.CallMeta{Element: translated, AlID: meta.AlID, RetForm: meta.RetForm}
		if !h.intListCommand(translated, args, fwd) {
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_EXCALL_FRAME_ACTION:
		key := synthExcallKey(selector, op)
		translated := append([]int32{int32(key)}, tail...)
		fwd := vm.CallMeta{Element: translated, AlID: meta.AlID, RetForm: meta.RetForm}
		if !h.frameActionCommand(translated, args, fwd) {
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_EXCALL_FRAME_ACTION_CH:
		key := synthExcallKey(selector, op)
		translated := append([]int32{int32(key)}, tail...)
		fwd := vm.CallMeta{Element: translated, AlID: meta.AlID, RetForm: meta.RetForm}
		if !h.frameActionChCommand(translated, args, fwd) {
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_EXCALL_SCRIPT:
		if len(tail) == 0 {
			h.pushDefault(meta.RetForm)
			return true
		}
		// EXCALL.SCRIPT 有独立状态（字体三项+手柄覆盖），不能复用全局 SCRIPT。
		if !h.excallScriptCommand(tail[0], args) {
			core.Logf("siglus: unsupported EXCALL.SCRIPT operation: selector=%d op=%d", selector, tail[0])
			h.pushDefault(meta.RetForm)
		}
		return true
	}

	core.Logf("siglus: unsupported EXCALL operation: selector=%d op=%d", selector, op)
	h.pushDefault(meta.RetForm)
	return true
}
