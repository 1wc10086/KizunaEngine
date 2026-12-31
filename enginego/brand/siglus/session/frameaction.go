// SPDX-License-Identifier: MPL-2.0

package session

// FRAME_ACTION(79) 与 FRAME_ACTION_CH(53) 表单（对应 Rust
// runtime/forms/frame_action.rs、frame_action_ch.rs 与 vm.rs 的
// tick_frame frame_action_proc）。
//
// Rust 语义要点:
//   - START(endTime, cmdName, args...)：先把旧动作排队为延迟 finish
//     （快照），再安装新动作（计数器从 0 重新计，游戏或真实时间）。
//   - END：把当前动作排队为延迟 finish（reinitAfter=true），并立即
//     reinitWithoutFinish（保留 endTime，清掉其余）。
//   - 每帧 tick：先推进计数器，然后对每个 cmdName 非空的动作先调用
//     do_action（per-frame 回调），再检查 counter>=endTime：是则进入
//     finish（计数器置为 endTime、清 scn/cmd、endFlag=true 后以同一
//     回调再调用一次），最后 reinitWithoutFinish。
//   - 回调参数 = [Element(frameActionChain)?, Element(objectChain)?,
//     ...注册时 args]，finish 与 per-frame 同构。

import (
	"sort"
	"strconv"
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// pendingFrameActionFinish 是 START 被替换 / END 时排队的延迟 finish 快照。
type pendingFrameActionFinish struct {
	snapshot    frameActionReg
	live        *frameActionReg
	reinitAfter bool
	formChain   []int32
	objectChain []int32
}

func cloneFrameActionArgs(args []vm.Value) []vm.Value {
	if len(args) == 0 {
		return nil
	}
	out := make([]vm.Value, len(args))
	copy(out, args)
	return out
}

func cloneInt32s(in []int32) []int32 {
	if len(in) == 0 {
		return nil
	}
	out := make([]int32, len(in))
	copy(out, in)
	return out
}

func (h *hostBridge) frameActionPendingQueue() []*pendingFrameActionFinish {
	if v, ok := h.forms.extra["faPendingFinishes"]; ok {
		if q, ok := v.([]*pendingFrameActionFinish); ok {
			return q
		}
	}
	q := make([]*pendingFrameActionFinish, 0, 4)
	h.forms.extra["faPendingFinishes"] = q
	return q
}

func (h *hostBridge) queueFrameActionFinish(reg *frameActionReg, formChain, objectChain []int32, reinitAfter bool) {
	if h == nil || reg == nil || reg.cmdName == "" {
		return
	}
	snap := *reg
	snap.args = cloneFrameActionArgs(reg.args)
	snap.objectChain = cloneInt32s(reg.objectChain)
	snap.formChain = cloneInt32s(reg.formChain)
	pending := &pendingFrameActionFinish{
		snapshot:    snap,
		live:        reg,
		reinitAfter: reinitAfter,
		formChain:   cloneInt32s(formChain),
		objectChain: cloneInt32s(objectChain),
	}
	q := append(h.frameActionPendingQueue(), pending)
	h.forms.extra["faPendingFinishes"] = q
}

func (h *hostBridge) popFrameActionFinish() *pendingFrameActionFinish {
	q := h.frameActionPendingQueue()
	if len(q) == 0 {
		return nil
	}
	front := q[0]
	rest := make([]*pendingFrameActionFinish, len(q)-1)
	copy(rest, q[1:])
	h.forms.extra["faPendingFinishes"] = rest
	return front
}

// reinitFrameActionReg 对应 reinit_without_finish：保留 endTime 与定位链
// （formChain/objectChain 是定位信息而非动作状态），其余清零。
func reinitFrameActionReg(reg *frameActionReg) {
	if reg == nil {
		return
	}
	endTime := reg.endTime
	formChain := reg.formChain
	objectChain := reg.objectChain
	*reg = frameActionReg{endTime: endTime, formChain: formChain, objectChain: objectChain}
}

func (h *hostBridge) frameActionRegFor(formID uint32) *frameActionReg {
	if r, ok := h.forms.frameActions[formID]; ok && r != nil {
		return r
	}
	r := &frameActionReg{formChain: []int32{int32(formID)}}
	h.forms.frameActions[formID] = r
	return r
}

func (h *hostBridge) frameActionListRegFor(formID uint32, idx int32) *frameActionReg {
	if idx < 0 {
		idx = 0
	}
	if idx > 1000000 {
		return nil
	}
	list := h.forms.frameActionLists[formID]
	for int32(len(list)) <= idx {
		i := int32(len(list))
		list = append(list, &frameActionReg{formChain: []int32{int32(formID), vm.ElmArray, i}})
	}
	h.forms.frameActionLists[formID] = list
	return list[idx]
}

// --- OBJECT.FRAME_ACTION(_CH)（舞台链定位转交） ---

type objectFrameActionKey struct {
	form     int32 // 舞台形态链头（EXCALL 本地链为 normal^0x4000）
	stage    int32
	kind     int32
	idx      int32
	selector int32
	objIdx   int32
	child    string
	channel  int32 // -1 is the object's standalone FRAME_ACTION
}

// objectFrameActionRegFor 取/建对象帧动作注册（按完整定位键）。
func (h *hostBridge) objectFrameActionRegFor(key objectFrameActionKey, loc stage.FrameActionLocator) *frameActionReg {
	if h.forms.objectFrameActions == nil {
		h.forms.objectFrameActions = make(map[objectFrameActionKey]*frameActionReg)
	}
	if r, ok := h.forms.objectFrameActions[key]; ok && r != nil {
		return r
	}
	r := &frameActionReg{
		formChain:   cloneInt32s(loc.FrameChain),
		objectChain: cloneInt32s(loc.ObjectChain),
	}
	h.forms.objectFrameActions[key] = r
	return r
}

// queueObjectFrameFinishesForForm keeps the normal object traversal order.
func (h *hostBridge) queueObjectFrameFinishesForForm(form uint32) {
	if h == nil || h.forms == nil {
		return
	}
	for _, reg := range h.allFrameActionRegsInOrder() {
		if reg == nil || len(reg.objectChain) == 0 || reg.objectChain[0] != int32(form) {
			continue
		}
		h.queueFrameActionFinish(reg, reg.formChain, reg.objectChain, false)
	}
}

func childPathKey(path []int32) string {
	if len(path) == 0 {
		return ""
	}
	var b []byte
	for _, p := range path {
		b = strconv.AppendInt(b, int64(p), 10)
		b = append(b, ',')
	}
	return string(b)
}

// objectFrameActionHook 是舞台 OBJECT.FRAME_ACTION(_CH) 链的会话处理器：
// 注册表按定位键存，回调链用舞台给出的完整 ObjectChain/FrameChain。
func (h *hostBridge) objectFrameActionHook(loc stage.FrameActionLocator, faOp int32, subTail []int32, args []vm.Value, meta vm.CallMeta) (vm.Value, bool) {
	if !h.ensureForms() {
		return vm.Value{}, false
	}
	var form int32
	if len(loc.FrameChain) > 0 {
		form = loc.FrameChain[0]
	}
	key := objectFrameActionKey{
		form: form, stage: loc.Stage, kind: loc.Kind, idx: loc.Idx,
		selector: loc.Selector, objIdx: loc.ObjIdx,
		child: childPathKey(loc.ChildPath), channel: -1,
	}
	if faOp == vm.ELM_OBJECT_FRAME_ACTION_CH {
		if len(subTail) < 2 || !isListArrayMarker(subTail[0]) {
			return h.objectFrameActionList(key, subTail, args, meta)
		}
		key.channel = max(0, subTail[1])
		if key.channel >= maxObjectActionChannels {
			return vm.IntValue(0), true
		}
		// The callback receives a reference to the individual channel.
		// Passing the list reference makes its COUNTER and END_FLAG reads fail.
		loc.FrameChain = append(loc.FrameChain, vm.ElmArray, key.channel)
		subTail = subTail[2:]
	}
	if len(subTail) == 0 && meta.RetForm == int64(vm.FM_FRAMEACTION) {
		return vm.ElementValue(loc.FrameChain), true
	}
	reg := h.objectFrameActionRegFor(key, loc)
	// dispatchFrameActionOne 假定返回值经 StackPush/OK 语义：这里捕获其栈效果。
	before := h.StackLen()
	handled := h.dispatchFrameActionOne(reg, loc.FrameChain, subTail, args, meta, h.frameActionSceneName(), loc.ObjectChain)
	if !handled {
		h.stack = h.stack[:before]
		return vm.Value{}, false
	}
	if h.StackLen() > before {
		top := h.stack[h.StackLen()-1]
		h.stack = h.stack[:before]
		return top, true
	}
	return vm.IntValue(0), true
}

const maxObjectActionChannels = 4096

func (h *hostBridge) objectFrameActionList(object objectFrameActionKey, tail []int32, args []vm.Value, meta vm.CallMeta) (vm.Value, bool) {
	if len(tail) == 0 && meta.RetForm == int64(vm.FM_FRAMEACTIONLIST) {
		return vm.ElementValue(cloneInt32s(meta.Element)), true
	}
	if len(tail) != 1 {
		return vm.Value{}, false
	}
	switch tail[0] {
	case vm.ELM_FRAMEACTIONLIST_GET_SIZE:
		var size int32
		for key := range h.forms.objectFrameActions {
			base := key
			base.channel = -1
			if base == object {
				size = max(size, key.channel+1)
			}
		}
		return vm.IntValue(int64(size)), true
	case vm.ELM_FRAMEACTIONLIST_RESIZE:
		size := int32(clampInt64(intArg(args, 0), 0, maxObjectActionChannels))
		for key := range h.forms.objectFrameActions {
			base := key
			base.channel = -1
			if base == object && key.channel >= size {
				delete(h.forms.objectFrameActions, key)
			}
		}
		// An empty slot is sufficient to retain the vector's logical size.
		if size > 0 {
			object.channel = size - 1
			h.objectFrameActionRegFor(object, stage.FrameActionLocator{})
		}
		return vm.IntValue(0), true
	}
	return vm.Value{}, false
}

func (h *hostBridge) frameActionSceneName() string {
	if h == nil || h.s == nil || h.s.vm == nil {
		return ""
	}
	return h.s.vm.SceneName()
}

// pushFrameActionOK 对应 Rust push_ok：STR 返回形式推空串，其余推 0。
func (h *hostBridge) pushFrameActionOK(meta vm.CallMeta) {
	h.pushDefault(meta.RetForm)
}

// applyFrameActionStart 安装新动作（对应 apply_set_from_parts）。
func applyFrameActionStart(reg *frameActionReg, sceneName string, args []vm.Value, realTime bool, formChain, objectChain []int32) {
	reg.endTime = intArg(args, 0)
	reg.cmdName = stringArg(args, 1)
	reg.scnName = sceneName
	reg.realTime = realTime
	reg.endFlag = false
	reg.counter = counter{running: true, real: realTime}
	if len(args) > 2 {
		reg.args = cloneFrameActionArgs(args[2:])
	} else {
		reg.args = nil
	}
	if len(formChain) > 0 {
		reg.formChain = cloneInt32s(formChain)
	}
	reg.objectChain = cloneInt32s(objectChain)
}

// dispatchFrameActionOne 是 [79] 与 [53] 共用的单项分派（Rust 中全局版在
// COUNTER 下多了子操作分派，_ch 版只有裸 COUNTER 的 get/set；这里取并集，
// _ch 上多出的子操作按与全局版相同语义处理）。
func (h *hostBridge) dispatchFrameActionOne(reg *frameActionReg, frameChain []int32, tail []int32, args []vm.Value, meta vm.CallMeta, sceneName string, objectChain []int32) bool {
	if reg == nil {
		return false
	}
	if len(tail) == 0 {
		h.pushFrameActionOK(meta)
		return true
	}
	switch tail[0] {
	case vm.ELM_FRAMEACTION_COUNTER:
		if len(tail) == 1 {
			if meta.AlID == 1 && len(args) > 0 {
				reg.counter.set(intArg(args, 0))
				h.pushFrameActionOK(meta)
			} else {
				h.StackPush(vm.IntValue(reg.counter.value()))
			}
			return true
		}
		switch tail[1] {
		case vm.ELM_COUNTER_SET:
			reg.counter.set(intArg(args, 0))
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_GET:
			h.StackPush(vm.IntValue(reg.counter.value()))
		case vm.ELM_COUNTER_RESET:
			reg.counter = counter{}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_START:
			reg.counter = counter{running: true}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_START_REAL:
			reg.counter = counter{running: true, real: true}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_START_FRAME:
			reg.counter = counter{start: intArg(args, 0), end: intArg(args, 1), duration: intArg(args, 2), running: true, frame: true}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_START_FRAME_REAL:
			reg.counter = counter{start: intArg(args, 0), end: intArg(args, 1), duration: intArg(args, 2), running: true, frame: true, real: true}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_START_FRAME_LOOP:
			reg.counter = counter{start: intArg(args, 0), end: intArg(args, 1), duration: intArg(args, 2), running: true, frame: true, loop: true}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_START_FRAME_LOOP_REAL:
			reg.counter = counter{start: intArg(args, 0), end: intArg(args, 1), duration: intArg(args, 2), running: true, frame: true, loop: true, real: true}
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_STOP:
			reg.counter.running = false
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_RESUME:
			reg.counter.running = true
			h.pushFrameActionOK(meta)
		case vm.ELM_COUNTER_CHECK_VALUE:
			h.StackPush(vm.IntValue(boolInt(reg.counter.value() >= intArg(args, 0))))
		case vm.ELM_COUNTER_CHECK_ACTIVE:
			h.StackPush(vm.IntValue(boolInt(reg.counter.running)))
		case vm.ELM_COUNTER_WAIT, vm.ELM_COUNTER_WAIT_KEY:
			// Rust frame_action 的 COUNTER_WAIT 返回未处理（Ok(false))。
			return false
		default:
			return false
		}
		return true
	case vm.ELM_FRAMEACTION_START:
		h.queueFrameActionFinish(reg, frameChain, objectChain, false)
		applyFrameActionStart(reg, sceneName, args, false, frameChain, objectChain)
		h.pushFrameActionOK(meta)
		return true
	case vm.ELM_FRAMEACTION_START_REAL:
		h.queueFrameActionFinish(reg, frameChain, objectChain, false)
		applyFrameActionStart(reg, sceneName, args, true, frameChain, objectChain)
		h.pushFrameActionOK(meta)
		return true
	case vm.ELM_FRAMEACTION_END:
		h.queueFrameActionFinish(reg, frameChain, objectChain, true)
		reinitFrameActionReg(reg)
		h.pushFrameActionOK(meta)
		return true
	case vm.ELM_FRAMEACTION_IS_END_ACTION:
		h.StackPush(vm.IntValue(boolInt(reg.endFlag)))
		return true
	default:
		return false
	}
}

// frameActionCommand 处理全局 FRAME_ACTION 链：[79, tail...]。
func (h *hostBridge) frameActionCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		return false
	}
	formID := uint32(normalizeChainHead(chain))
	reg := h.frameActionRegFor(formID)
	if len(chain) == 1 {
		h.pushFrameActionOK(meta)
		return true
	}
	return h.dispatchFrameActionOne(reg, cloneInt32s(chain[:1]), chain[1:], args, meta, h.frameActionSceneName(), nil)
}

// frameActionChCommand 处理 FRAME_ACTION_CH 链：[53, ARRAY, idx, tail...]，
// 以及列表级的 RESIZE/GET_SIZE（[53, op]）。
func (h *hostBridge) frameActionChCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		return false
	}
	formID := uint32(normalizeChainHead(chain))
	tail := chain[1:]
	if len(tail) == 0 {
		h.pushFrameActionOK(meta)
		return true
	}

	if isListArrayMarker(tail[0]) {
		idx := int32(0)
		if len(tail) > 1 {
			idx = tail[1]
		}
		if idx < 0 {
			idx = 0
		}
		reg := h.frameActionListRegFor(formID, idx)
		if reg == nil {
			return false
		}
		frameChain := cloneInt32s(chain[:min(3, len(chain))])
		var subTail []int32
		if len(tail) > 2 {
			subTail = tail[2:]
		}
		return h.dispatchFrameActionOne(reg, frameChain, subTail, args, meta, h.frameActionSceneName(), nil)
	}

	switch tail[0] {
	case vm.ELM_FRAMEACTIONLIST_RESIZE:
		n := intArg(args, 0)
		if n < 0 {
			n = 0
		}
		if n > 1000000 {
			core.Logf("siglus: FRAMEACTIONLIST.RESIZE request too large form=%d requested=%d", formID, n)
			h.pushFrameActionOK(meta)
			return true
		}
		list := h.forms.frameActionLists[formID]
		if int64(len(list)) > n {
			list = list[:n]
		} else {
			for int64(len(list)) < n {
				i := int32(len(list))
				list = append(list, &frameActionReg{formChain: []int32{int32(formID), vm.ElmArray, i}})
			}
		}
		h.forms.frameActionLists[formID] = list
		h.pushFrameActionOK(meta)
		return true
	case vm.ELM_FRAMEACTIONLIST_GET_SIZE:
		h.StackPush(vm.IntValue(int64(len(h.forms.frameActionLists[formID]))))
		return true
	default:
		return false
	}
}

// --- tick ------------------------------------------------------------------

func (h *hostBridge) frameActionDelta(now time.Time) (game, real int64) {
	game, real, _, _ = h.frameActionDeltaBoth(now)
	return game, real
}

// frameActionDeltaBoth 同时给出受门控与不受门控的两组增量。EXCALL 的帧动作
// 按原版 eng_frame.cpp 不受 TIME_STOP/FRAME_ACTION_TIME_STOP 影响（配置菜单
// 叠在故意冻结的正文场景上也要动），故需要未门控的 game/real。
func (h *hostBridge) frameActionDeltaBoth(now time.Time) (game, real, ugame, ureal int64) {
	var last time.Time
	if v, ok := h.forms.extra["faLastTime"]; ok {
		if tp, ok := v.(*time.Time); ok && tp != nil {
			last = *tp
		}
	}
	if last.IsZero() {
		t := now
		h.forms.extra["faLastTime"] = &t
		return 0, 0, 0, 0
	}
	ureal = now.Sub(last).Milliseconds()
	if ureal <= 0 {
		return 0, 0, 0, 0
	}
	next := last.Add(time.Duration(ureal) * time.Millisecond)
	h.forms.extra["faLastTime"] = &next
	ugame = ureal
	if h.scriptSkipping() {
		ugame *= 32
	}
	game, real = ugame, ureal
	if h.timeStop || h.script.frameActionTimeStop {
		// Rust globals.tick_frame 的 frame_action_time_stop 分支整体不更新计数器
		// （game/real 都不推进）；faLastTime 已前进，解冻后不补跳。每帧回调仍执行。
		game, real = 0, 0
	}
	return game, real, ugame, ureal
}

// isExcallFrameActionReg 判定帧动作注册是否属于 EXCALL 私有形态（本地舞台链
// 或 EXCALL 合成表单键）。
func isExcallFrameActionReg(reg *frameActionReg) bool {
	if reg == nil || len(reg.formChain) == 0 {
		return false
	}
	head := reg.formChain[0]
	if head == excallStageChainHead() {
		return true
	}
	return head == int32(synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION)) ||
		head == int32(synthExcallKey(1, vm.ELM_EXCALL_FRAME_ACTION_CH))
}

func (h *hostBridge) allFrameActionRegsInOrder() []*frameActionReg {
	var out []*frameActionReg
	formIDs := make([]uint32, 0, len(h.forms.frameActions))
	for id := range h.forms.frameActions {
		formIDs = append(formIDs, id)
	}
	sort.Slice(formIDs, func(i, j int) bool { return formIDs[i] < formIDs[j] })
	for _, id := range formIDs {
		out = append(out, h.forms.frameActions[id])
	}
	listIDs := make([]uint32, 0, len(h.forms.frameActionLists))
	for id := range h.forms.frameActionLists {
		listIDs = append(listIDs, id)
	}
	sort.Slice(listIDs, func(i, j int) bool { return listIDs[i] < listIDs[j] })
	for _, id := range listIDs {
		out = append(out, h.forms.frameActionLists[id]...)
	}
	if len(h.forms.objectFrameActions) > 0 {
		keys := make([]objectFrameActionKey, 0, len(h.forms.objectFrameActions))
		for k := range h.forms.objectFrameActions {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			if a.stage != b.stage {
				return a.stage < b.stage
			}
			if a.kind != b.kind {
				return a.kind < b.kind
			}
			if a.idx != b.idx {
				return a.idx < b.idx
			}
			if a.selector != b.selector {
				return a.selector < b.selector
			}
			if a.objIdx != b.objIdx {
				return a.objIdx < b.objIdx
			}
			if a.child != b.child {
				return a.child < b.child
			}
			return a.channel < b.channel
		})
		for _, k := range keys {
			out = append(out, h.forms.objectFrameActions[k])
		}
	}
	return out
}

// enterFrameActionCommand 同步执行一次帧动作回调（per-frame 或 finish）。
// 调用参数按 Rust make_frame_action_call_args 拼装。vm/pck 缺失或场景未找到
// 时返回 false（不改状态、不 panic）。
func (h *hostBridge) enterFrameActionCommand(scnName, cmdName string, formChain, objectChain []int32, storedArgs []vm.Value) bool {
	if h == nil || h.s == nil || h.s.vm == nil || h.s.pck == nil || cmdName == "" {
		return false
	}
	sceneNo := h.s.pck.FindSceneNo(scnName)
	if sceneNo < 0 {
		if scnName == "" {
			sceneNo = h.s.vm.SceneNo()
		} else {
			core.Logf("siglus: frame action scene %q not found for cmd %q", scnName, cmdName)
			return false
		}
	}
	if sceneNo < 0 {
		return false
	}
	oldChain, oldObject := h.globals.CurrentObjectChain, h.globals.CurrentStageObject
	h.globals.CurrentObjectChain = cloneInt32s(objectChain)
	defer func() {
		h.globals.CurrentObjectChain, h.globals.CurrentStageObject = oldChain, oldObject
	}()
	callArgs := make([]vm.Value, 0, len(storedArgs)+2)
	if len(formChain) > 0 {
		callArgs = append(callArgs, vm.ElementValue(cloneInt32s(formChain)))
	}
	if len(objectChain) > 0 {
		callArgs = append(callArgs, vm.ElementValue(cloneInt32s(objectChain)))
	}
	callArgs = append(callArgs, storedArgs...)
	// 帧动作必须在对白/按键等待期间照常运行。把回调压到主脚本栈会
	// 一同被 WaitPoll 阻塞，还会每帧重入同一个未曾运行的回调。
	if _, found, err := h.s.vm.RunUserCommandInline(sceneNo, cmdName, vm.FM_VOID, callArgs); err != nil || !found {
		core.Logf("siglus: frame action call %s/%s failed: %v", scnName, cmdName, err)
		return false
	}
	return true
}

// runInlineFrameActionFinish exposes the finishing action's END_FLAG and
// counter even if START has already replaced that slot with a new action.
func (h *hostBridge) runInlineFrameActionFinish(pending *pendingFrameActionFinish) {
	if pending == nil || pending.live == nil {
		return
	}
	snap := pending.snapshot
	formChain, objectChain := pending.formChain, pending.objectChain
	if len(formChain) == 0 {
		formChain = snap.formChain
	}
	if len(objectChain) == 0 {
		objectChain = snap.objectChain
	}
	reg := pending.live
	outer := *reg
	*reg = snap
	reg.counter.set(max(0, snap.endTime))
	reg.scnName, reg.cmdName, reg.endFlag = "", "", true
	h.enterFrameActionCommand(snap.scnName, snap.cmdName, formChain, objectChain, snap.args)
	if pending.reinitAfter {
		reinitFrameActionReg(reg)
	} else {
		*reg = outer
	}
}

// tickFrameActions 推进帧动作计数器并依注册顺序执行回调。
// 由 hostBridge.TickFrame 调用。
func (h *hostBridge) tickFrameActions() {
	h.tickFrameActionsAt(time.Now())
}

// tickFrameActionsAt 是 tickFrameActions 的可注入时钟版本（测试用）。
func (h *hostBridge) tickFrameActionsAt(now time.Time) {
	if !h.ensureForms() {
		return
	}
	game, real, ugame, ureal := h.frameActionDeltaBoth(now)
	regs := h.allFrameActionRegsInOrder()
	if real > 0 || ureal > 0 {
		for _, reg := range regs {
			if reg == nil {
				continue
			}
			if isExcallFrameActionReg(reg) {
				if ureal > 0 {
					reg.counter.tick(ugame, ureal)
				}
			} else if real > 0 {
				reg.counter.tick(game, real)
			}
		}
	}

	// 延迟 finish 优先。限制每帧的工作量，防止回调彼此反复替换。
	for budget := 64; budget > 0; budget-- {
		pending := h.popFrameActionFinish()
		if pending == nil {
			break
		}
		h.runInlineFrameActionFinish(pending)
	}

	for _, reg := range regs {
		if reg == nil || reg.cmdName == "" {
			continue
		}
		// Rust 顺序：do_action（per-frame）先行，随后检查结束并 finish。
		scn, cmd := reg.scnName, reg.cmdName
		h.enterFrameActionCommand(scn, cmd, reg.formChain, reg.objectChain, reg.args)
		if reg.scnName == scn && reg.cmdName == cmd && reg.endTime >= 0 && reg.counter.value() >= reg.endTime {
			finishScn, finishCmd := reg.scnName, reg.cmdName
			finishArgs := cloneFrameActionArgs(reg.args)
			finishFormChain := cloneInt32s(reg.formChain)
			finishObjectChain := cloneInt32s(reg.objectChain)
			// begin_frame_action_finish 的状态切换：计数器置 endTime、
			// 清 scn/cmd、endFlag=true（回调可见），随后统一 reinit。
			reg.counter.set(reg.endTime)
			reg.scnName = ""
			reg.cmdName = ""
			reg.endFlag = true
			h.enterFrameActionCommand(finishScn, finishCmd, finishFormChain, finishObjectChain, finishArgs)
			reinitFrameActionReg(reg)
		}
	}
}
