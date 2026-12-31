// SPDX-License-Identifier: MPL-2.0

package session

// OBJECTEVENT 表单（对应 Rust runtime/forms/object_event.rs）。
//
// Rust 的事件存放在每个舞台对象自己的 prop_events 里；Go 侧舞台（stage 包）
// 没有事件状态，事件注册表放在 session 的 extra["objectEvents"] 中，键是
// (stage, obj, 标量属性码)。tickFormEvents 先推进全部事件（frame()），随后
// tickObjectEvents 把动画值写回舞台对象标量属性。
//
// 舞台读写走并行批次提供的契约（stage 包）:
//   ObjectProp(stageIdx, objIdx, op) (int64, bool)
//   SetObjectProp(stageIdx, objIdx, op, value) bool
// op 是标量 ELM_OBJECT_* 码；stage 索引 back=0、front=1、next=2。
//
// 链形态（与 Rust 的两个入口等价，并额外接受舞台全链写法）:
//   [FM_OBJECTEVENT, OBJECTEVENT_*op]                        （对象上下文）
//   [FM_OBJECTEVENTLIST, ARRAY, obj, OBJECTEVENT_*op]
//   [STAGE, ARRAY, s, OBJECT, ARRAY, obj, tail...]
//   [BACK|FRONT|NEXT, OBJECT, ARRAY, obj, tail...]
//   紧凑链：[OBJECT, ARRAY, obj, tail...] 或直接 [tail...]（上下文补齐）
// tail 可以是 OBJECTEVENT_* 操作码、[*_EVE 标量属性, INTEVENT_* 子操作]，
// 或单个标量属性码（无事件子操作时直通舞台读写）。

import (
	"slices"
	"strconv"
	"strings"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// objectEventKey 是 session 侧事件注册表的键。op 为标量 ELM_OBJECT_* 码；
// ELM_OBJECT_ALL_EVE 是 WAIT_ALL 的合成哨兵事件（op 存取该码）。
// child 是 CHILD 下标路径（"1"、"1/2"；空串 = 根对象本身）——没有它，
// OBJECT[n].CHILD[m].TR_EVE 这类链会解析失败（真实标题脚本常见写法）。
type objectEventKey struct {
	form  int32 // 舞台形态：0=主舞台，1=EXCALL 独立舞台
	stage int32
	obj   int32
	child string
	list  embeddedEventList
	op    int32
	slot  int32 // repeat-list index; ordinary and unindexed properties use zero
}

type embeddedEventList struct {
	kind, owner, selector int32
}

func (key objectEventKey) target() objectEventKey {
	key.op, key.slot = 0, 0
	return key
}

func (key objectEventKey) location() stage.FrameActionLocator {
	return stage.FrameActionLocator{
		Stage: key.stage, Idx: key.list.owner, Kind: key.list.kind,
		Selector: key.list.selector, ObjIdx: key.obj, ChildPath: parseChildPath(key.child),
	}
}

const objectRepeatSlotLimit = stage.ObjectRepeatSlotLimit

func isObjectRepeatProp(op int32) bool { return stage.ObjectRepeatAxis(op) >= 0 }

func objectEventPropertyOp(op int32) (int32, bool) {
	if prop, ok := objectScalarPropForEve(op); ok {
		return prop, true
	}
	if isObjectRepeatProp(op) {
		return op, true
	}
	return 0, false
}

// objectEventFormOfChain 从链头判定事件归属的舞台形态：EXCALL 本地链 → 1，
// 其余 → 0。紧凑链（无形态头）回落当前对象链的形态。
func (h *hostBridge) objectEventFormOfChain(chain []int32) int32 {
	if h == nil || h.s == nil {
		return 0
	}
	head := int32(0)
	if len(chain) > 0 {
		head = normalizeChainHead(chain)
	} else if h.globals != nil {
		if c := h.globals.CurrentObjectChain; len(c) > 0 {
			head = normalizeChainHead(c)
		}
	}
	if head == excallStageChainHead() {
		return 1
	}
	return 0
}

// childPathString 把 CHILD 下标路径编码为注册表键段。
func childPathString(path []int32) string {
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	for i, c := range path {
		if i > 0 {
			b.WriteByte('/')
		}
		b.WriteString(strconv.FormatInt(int64(c), 10))
	}
	return b.String()
}

func parseChildPath(s string) []int32 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "/")
	out := make([]int32, len(parts))
	for i, part := range parts {
		n, _ := strconv.ParseInt(part, 10, 32)
		out[i] = int32(n)
	}
	return out
}

// consumeChildSegments 消费链尾连续的 CHILD[ARRAY, idx] 段并返回路径与剩余尾。
func consumeChildSegments(tail []int32) ([]int32, []int32) {
	var path []int32
	for len(tail) >= 3 && normalizeChainHead(tail) == vm.ELM_OBJECT_CHILD && isObjectArrayMarker(tail[1]) {
		path = append(path, tail[2])
		tail = tail[3:]
	}
	return path, tail
}

func (h *hostBridge) objectEventRegistry() map[objectEventKey]*intEventState {
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
	if v, ok := h.forms.extra["objectEvents"]; ok {
		if m, ok := v.(map[objectEventKey]*intEventState); ok {
			return m
		}
	}
	m := make(map[objectEventKey]*intEventState, 16)
	h.forms.extra["objectEvents"] = m
	return m
}

// objectEventFor 取或新建 (stage,obj,标量属性) 的事件；新建时用舞台当前标量
// 值作初值，这样 SET 的插值起点是脚本看到的当前属性值。
func (h *hostBridge) objectEventFor(stage, obj int32, child string, prop, form, slot int32) *intEventState {
	return h.objectEventByKey(objectEventKey{form: form, stage: stage, obj: obj, child: child, op: prop, slot: slot})
}

func (h *hostBridge) objectEventByKey(key objectEventKey) *intEventState {
	reg := h.objectEventRegistry()
	if ev, ok := reg[key]; ok && ev != nil {
		return ev
	}
	def := int32(0)
	if rt := h.stageForObjectForm(key.form); rt != nil {
		if v, ok := key.value(rt); ok {
			def = int32(v)
		}
	}
	ev := h.newTrackedEvent(def)
	ev.externClock = key.form == 1
	reg[key] = ev
	return ev
}

// stageForObjectForm 把对象事件注册表里的形态标记映射到 Runtime。
func (h *hostBridge) stageForObjectForm(form int32) *stage.Runtime {
	if h.s == nil {
		return nil
	}
	if form == 1 {
		return h.s.excall
	}
	return h.s.stage
}

// ambientStageObject 返回紧凑对象上下文 (stage,obj)。优先用 VM 的
// CurrentStageObject，其次解析 CurrentObjectChain 的舞台全链/紧凑链形态。
func (h *hostBridge) ambientStageObject() (int32, int32, string, bool) {
	if h == nil || h.globals == nil {
		return 0, 0, "", false
	}
	if cs := h.globals.CurrentStageObject; cs[0] >= 0 && cs[1] >= 0 {
		return int32(cs[0]), int32(cs[1]), "", true
	}
	chain := h.globals.CurrentObjectChain
	if len(chain) == 0 {
		return 0, 0, "", false
	}
	// 用不带上下文的解析器拆全链，避免递归。
	if s, o, c, _, ok := parseObjectEventChainShape(chain, 0, 0, "", false); ok {
		return s, o, c, true
	}
	return 0, 0, "", false
}

func isObjectArrayMarker(code int32) bool {
	return code == vm.ElmArray || code == 0
}

// parseObjectEventChainShape 把链拆成 (stage, obj, childPath, tail)。
// hasAmbient=false 时不读任何上下文（供 ambientStageObject 自举）。
// CHILD 段在拆出根对象后统一消费（见 consumeChildSegments）。
func parseObjectEventChainShape(chain []int32, ambStage, ambObj int32, ambChild string, hasAmbient bool) (int32, int32, string, []int32, bool) {
	stage, obj, tail, ok := parseObjectEventChainInner(chain, ambStage, ambObj, hasAmbient)
	if !ok {
		return 0, 0, "", nil, false
	}
	childPath, rest := consumeChildSegments(tail)
	child := childPathString(childPath)
	// 紧凑链（FM_OBJECTEVENT 或无链头的 tail 形态）没有显式根对象，
	// 其 CHILD 段相对上下文对象定位，要拼到 ambChild 之后；全链的
	// CHILD 段从根对象起算，忽略上下文。
	switch normalizeChainHead(chain) {
	case vm.FM_OBJECTEVENT:
		if ambChild != "" && child != "" {
			child = ambChild + "/" + child
		} else if child == "" {
			child = ambChild
		}
	default:
		// 仅当 Inner 走的是 default 分支（链本身即 tail）时才拼接；
		// 全链形态（STAGE/BACK/FRONT/OBJECT…）不会落在这里。
		if head := normalizeChainHead(chain); head != vm.ELM_GLOBAL_STAGE && head != vm.FM_STAGELIST &&
			head != vm.ELM_GLOBAL_BACK && head != vm.ELM_GLOBAL_FRONT && head != vm.ELM_GLOBAL_NEXT &&
			head != vm.ELM_STAGE_OBJECT && head != vm.FM_OBJECTEVENTLIST && head != excallStageChainHead() {
			if ambChild != "" && child != "" {
				child = ambChild + "/" + child
			} else if child == "" {
				child = ambChild
			}
		}
	}
	return stage, obj, child, rest, true
}

func parseObjectEventChainInner(chain []int32, ambStage, ambObj int32, hasAmbient bool) (int32, int32, []int32, bool) {
	if len(chain) == 0 {
		return 0, 0, nil, false
	}
	head := normalizeChainHead(chain)
	switch head {
	case vm.FM_OBJECTEVENT:
		if len(chain) < 2 || !hasAmbient {
			return 0, 0, nil, false
		}
		return ambStage, ambObj, chain[1:], true
	case vm.FM_OBJECTEVENTLIST:
		if len(chain) < 4 || !isObjectArrayMarker(chain[1]) || !hasAmbient {
			return 0, 0, nil, false
		}
		return ambStage, chain[2], chain[3:], true
	case vm.ELM_GLOBAL_STAGE, vm.FM_STAGELIST, excallStageChainHead():
		if len(chain) < 3 || !isObjectArrayMarker(chain[1]) {
			return 0, 0, nil, false
		}
		return parseObjectTailAfterStage(chain[2], chain[3:], ambObj, hasAmbient)
	case vm.ELM_GLOBAL_BACK:
		return parseObjectTailAfterStage(0, chain[1:], ambObj, hasAmbient)
	case vm.ELM_GLOBAL_FRONT:
		return parseObjectTailAfterStage(1, chain[1:], ambObj, hasAmbient)
	case vm.ELM_GLOBAL_NEXT:
		return parseObjectTailAfterStage(2, chain[1:], ambObj, hasAmbient)
	case vm.ELM_STAGE_OBJECT:
		if len(chain) < 3 || !isObjectArrayMarker(chain[1]) || !hasAmbient {
			return 0, 0, nil, false
		}
		return ambStage, chain[2], chain[3:], true
	default:
		if !hasAmbient {
			return 0, 0, nil, false
		}
		return ambStage, ambObj, chain, true
	}
}

func parseObjectTailAfterStage(stage int32, rest []int32, ambObj int32, hasAmbient bool) (int32, int32, []int32, bool) {
	if len(rest) >= 2 && normalizeChainHead(rest) == vm.ELM_STAGE_OBJECT && isObjectArrayMarker(rest[1]) {
		if len(rest) < 3 {
			return 0, 0, nil, false
		}
		return stage, rest[2], rest[3:], true
	}
	if hasAmbient {
		return stage, ambObj, rest, true
	}
	return 0, 0, nil, false
}

func (h *hostBridge) parseObjectEventChain(chain []int32) (int32, int32, string, []int32, bool) {
	ambStage, ambObj, ambChild, hasAmbient := h.ambientStageObject()
	return parseObjectEventChainShape(chain, ambStage, ambObj, ambChild, hasAmbient)
}

// --- OBJECTEVENT_* 操作码分类（Rust target_for_set_loop_turn_stop_wait） ---

type objectEventOpKind int

const (
	objectEventKindSet objectEventOpKind = iota
	objectEventKindLoop
	objectEventKindTurn
	objectEventKindStop
	objectEventKindWait
	objectEventKindStopAll
	objectEventKindWaitAll
)

// classifyObjectEventOp 把 OBJECTEVENT_* 码映射到标量属性码与操作类别。
func classifyObjectEventOp(op int32) (prop int32, kind objectEventOpKind, ok bool) {
	switch op {
	case vm.ELM_OBJECTEVENT_SET_X:
		return vm.ELM_OBJECT_X, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_Y:
		return vm.ELM_OBJECT_Y, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_Z:
		return vm.ELM_OBJECT_Z, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_SCALE_X:
		return vm.ELM_OBJECT_SCALE_X, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_SCALE_Y:
		return vm.ELM_OBJECT_SCALE_Y, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_SCALE_Z:
		return vm.ELM_OBJECT_SCALE_Z, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_ROTATE_X:
		return vm.ELM_OBJECT_ROTATE_X, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_ROTATE_Y:
		return vm.ELM_OBJECT_ROTATE_Y, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_ROTATE_Z:
		return vm.ELM_OBJECT_ROTATE_Z, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_SET_TR:
		return vm.ELM_OBJECT_TR, objectEventKindSet, true
	case vm.ELM_OBJECTEVENT_LOOP_X:
		return vm.ELM_OBJECT_X, objectEventKindLoop, true
	case vm.ELM_OBJECTEVENT_LOOP_Y:
		return vm.ELM_OBJECT_Y, objectEventKindLoop, true
	case vm.ELM_OBJECTEVENT_LOOP_Z:
		return vm.ELM_OBJECT_Z, objectEventKindLoop, true
	case vm.ELM_OBJECTEVENT_LOOP_TR:
		return vm.ELM_OBJECT_TR, objectEventKindLoop, true
	case vm.ELM_OBJECTEVENT_TURN_X:
		return vm.ELM_OBJECT_X, objectEventKindTurn, true
	case vm.ELM_OBJECTEVENT_TURN_Y:
		return vm.ELM_OBJECT_Y, objectEventKindTurn, true
	case vm.ELM_OBJECTEVENT_TURN_Z:
		return vm.ELM_OBJECT_Z, objectEventKindTurn, true
	case vm.ELM_OBJECTEVENT_TURN_TR:
		return vm.ELM_OBJECT_TR, objectEventKindTurn, true
	case vm.ELM_OBJECTEVENT_STOP_X:
		return vm.ELM_OBJECT_X, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_Y:
		return vm.ELM_OBJECT_Y, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_Z:
		return vm.ELM_OBJECT_Z, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_SCALE_X:
		return vm.ELM_OBJECT_SCALE_X, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_SCALE_Y:
		return vm.ELM_OBJECT_SCALE_Y, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_SCALE_Z:
		return vm.ELM_OBJECT_SCALE_Z, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_ROTATE_X:
		return vm.ELM_OBJECT_ROTATE_X, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_ROTATE_Y:
		return vm.ELM_OBJECT_ROTATE_Y, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_ROTATE_Z:
		return vm.ELM_OBJECT_ROTATE_Z, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_TR:
		return vm.ELM_OBJECT_TR, objectEventKindStop, true
	case vm.ELM_OBJECTEVENT_STOP_ALL:
		return 0, objectEventKindStopAll, true
	case vm.ELM_OBJECTEVENT_WAIT_X:
		return vm.ELM_OBJECT_X, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_Y:
		return vm.ELM_OBJECT_Y, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_Z:
		return vm.ELM_OBJECT_Z, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_SCALE_X:
		return vm.ELM_OBJECT_SCALE_X, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_SCALE_Y:
		return vm.ELM_OBJECT_SCALE_Y, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_SCALE_Z:
		return vm.ELM_OBJECT_SCALE_Z, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_ROTATE_X:
		return vm.ELM_OBJECT_ROTATE_X, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_ROTATE_Y:
		return vm.ELM_OBJECT_ROTATE_Y, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_ROTATE_Z:
		return vm.ELM_OBJECT_ROTATE_Z, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_TR:
		return vm.ELM_OBJECT_TR, objectEventKindWait, true
	case vm.ELM_OBJECTEVENT_WAIT_ALL:
		return 0, objectEventKindWaitAll, true
	}
	return 0, 0, false
}

// objectScalarPropForEve 把 *_EVE 属性码映射到标量属性码。
func objectScalarPropForEve(eve int32) (int32, bool) {
	switch eve {
	case vm.ELM_OBJECT_PATNO_EVE:
		return vm.ELM_OBJECT_PATNO, true
	case vm.ELM_OBJECT_X_EVE:
		return vm.ELM_OBJECT_X, true
	case vm.ELM_OBJECT_Y_EVE:
		return vm.ELM_OBJECT_Y, true
	case vm.ELM_OBJECT_Z_EVE:
		return vm.ELM_OBJECT_Z, true
	case vm.ELM_OBJECT_X_REP_EVE:
		return vm.ELM_OBJECT_X_REP, true
	case vm.ELM_OBJECT_Y_REP_EVE:
		return vm.ELM_OBJECT_Y_REP, true
	case vm.ELM_OBJECT_Z_REP_EVE:
		return vm.ELM_OBJECT_Z_REP, true
	case vm.ELM_OBJECT_CENTER_X_EVE:
		return vm.ELM_OBJECT_CENTER_X, true
	case vm.ELM_OBJECT_CENTER_Y_EVE:
		return vm.ELM_OBJECT_CENTER_Y, true
	case vm.ELM_OBJECT_CENTER_Z_EVE:
		return vm.ELM_OBJECT_CENTER_Z, true
	case vm.ELM_OBJECT_CENTER_REP_X_EVE:
		return vm.ELM_OBJECT_CENTER_REP_X, true
	case vm.ELM_OBJECT_CENTER_REP_Y_EVE:
		return vm.ELM_OBJECT_CENTER_REP_Y, true
	case vm.ELM_OBJECT_CENTER_REP_Z_EVE:
		return vm.ELM_OBJECT_CENTER_REP_Z, true
	case vm.ELM_OBJECT_SCALE_X_EVE:
		return vm.ELM_OBJECT_SCALE_X, true
	case vm.ELM_OBJECT_SCALE_Y_EVE:
		return vm.ELM_OBJECT_SCALE_Y, true
	case vm.ELM_OBJECT_SCALE_Z_EVE:
		return vm.ELM_OBJECT_SCALE_Z, true
	case vm.ELM_OBJECT_ROTATE_X_EVE:
		return vm.ELM_OBJECT_ROTATE_X, true
	case vm.ELM_OBJECT_ROTATE_Y_EVE:
		return vm.ELM_OBJECT_ROTATE_Y, true
	case vm.ELM_OBJECT_ROTATE_Z_EVE:
		return vm.ELM_OBJECT_ROTATE_Z, true
	case vm.ELM_OBJECT_TR_EVE:
		return vm.ELM_OBJECT_TR, true
	case vm.ELM_OBJECT_TR_REP_EVE:
		return vm.ELM_OBJECT_TR_REP, true
	case vm.ELM_OBJECT_CLIP_LEFT_EVE:
		return vm.ELM_OBJECT_CLIP_LEFT, true
	case vm.ELM_OBJECT_CLIP_TOP_EVE:
		return vm.ELM_OBJECT_CLIP_TOP, true
	case vm.ELM_OBJECT_CLIP_RIGHT_EVE:
		return vm.ELM_OBJECT_CLIP_RIGHT, true
	case vm.ELM_OBJECT_CLIP_BOTTOM_EVE:
		return vm.ELM_OBJECT_CLIP_BOTTOM, true
	case vm.ELM_OBJECT_SRC_CLIP_LEFT_EVE:
		return vm.ELM_OBJECT_SRC_CLIP_LEFT, true
	case vm.ELM_OBJECT_SRC_CLIP_TOP_EVE:
		return vm.ELM_OBJECT_SRC_CLIP_TOP, true
	case vm.ELM_OBJECT_SRC_CLIP_RIGHT_EVE:
		return vm.ELM_OBJECT_SRC_CLIP_RIGHT, true
	case vm.ELM_OBJECT_SRC_CLIP_BOTTOM_EVE:
		return vm.ELM_OBJECT_SRC_CLIP_BOTTOM, true
	case vm.ELM_OBJECT_MONO_EVE:
		return vm.ELM_OBJECT_MONO, true
	case vm.ELM_OBJECT_REVERSE_EVE:
		return vm.ELM_OBJECT_REVERSE, true
	case vm.ELM_OBJECT_BRIGHT_EVE:
		return vm.ELM_OBJECT_BRIGHT, true
	case vm.ELM_OBJECT_DARK_EVE:
		return vm.ELM_OBJECT_DARK, true
	case vm.ELM_OBJECT_COLOR_R_EVE:
		return vm.ELM_OBJECT_COLOR_R, true
	case vm.ELM_OBJECT_COLOR_G_EVE:
		return vm.ELM_OBJECT_COLOR_G, true
	case vm.ELM_OBJECT_COLOR_B_EVE:
		return vm.ELM_OBJECT_COLOR_B, true
	case vm.ELM_OBJECT_COLOR_RATE_EVE:
		return vm.ELM_OBJECT_COLOR_RATE, true
	case vm.ELM_OBJECT_COLOR_ADD_R_EVE:
		return vm.ELM_OBJECT_COLOR_ADD_R, true
	case vm.ELM_OBJECT_COLOR_ADD_G_EVE:
		return vm.ELM_OBJECT_COLOR_ADD_G, true
	case vm.ELM_OBJECT_COLOR_ADD_B_EVE:
		return vm.ELM_OBJECT_COLOR_ADD_B, true
	}
	return 0, false
}

func paddedObjectEventArgs(args []vm.Value, n int) []vm.Value {
	out := make([]vm.Value, n)
	for i := range out {
		if i < len(args) {
			out[i] = args[i]
		} else {
			out[i] = vm.IntValue(0)
		}
	}
	return out
}

func (h *hostBridge) objectAnyEventActive(target objectEventKey) bool {
	for key, ev := range h.objectEventRegistry() {
		if key.target() == target && key.op != vm.ELM_OBJECT_ALL_EVE && ev != nil && ev.checkEvent() {
			return true
		}
	}
	return false
}

func (h *hostBridge) objectEndAllEvents(target objectEventKey) {
	for key, ev := range h.objectEventRegistry() {
		if key.target() == target && key.op != vm.ELM_OBJECT_ALL_EVE && ev != nil {
			ev.endEvent()
		}
	}
}

// objectWaitAllEvent 取 WAIT_ALL 的合成哨兵事件（键 op=ELM_OBJECT_ALL_EVE）。
// tickObjectEvents 每帧按注册表实际活跃状态同步它，tickFormEvents 的等待
// 轮询随后在同一帧看到正确状态。
func (h *hostBridge) objectWaitAllEvent(key objectEventKey) *intEventState {
	reg := h.objectEventRegistry()
	key.op = vm.ELM_OBJECT_ALL_EVE
	if ev, ok := reg[key]; ok && ev != nil {
		return ev
	}
	ev := h.newTrackedEvent(0)
	ev.externClock = key.form == 1
	reg[key] = ev
	return ev
}

func syncObjectWaitAllEvent(ev *intEventState, active bool) {
	if ev == nil {
		return
	}
	if active {
		ev.loopType = 0
		ev.endTime = 1<<31 - 1
		ev.delayTime = 0
		ev.curTime = 0
		ev.speedType = -1
	} else {
		ev.loopType = -1
		ev.curValue = ev.value
	}
}

// startObjectEventWait 在事件活跃时进入事件等待并返回 true 表示已接管（不压栈）；
// 不活跃时压 0 并返回 false。returns 为 RetForm 非 VOID（等待结束时补推结果）。
func (h *hostBridge) startObjectEventWait(ev *intEventState, keySkip bool, meta vm.CallMeta) bool {
	if ev == nil || !ev.checkEvent() {
		h.StackPush(vm.IntValue(0))
		return false
	}
	h.startEventWait(ev, keySkip, meta.RetForm != int64(vm.FM_VOID))
	return true
}

// runObjectEventKind 执行 OBJECTEVENT_* 的 SET/LOOP/TURN/STOP（Rust 参数布局；
// LOOP/TURN 的 speedType 在 OBJECTEVENT 形态恒为 0）。
func (h *hostBridge) runObjectEventKind(ev *intEventState, kind objectEventOpKind, args []vm.Value) bool {
	switch kind {
	case objectEventKindSet:
		_, _, ok := runIntEventOp(ev, vm.ELM_INTEVENT_SET, args)
		return ok
	case objectEventKindLoop:
		_, _, ok := runIntEventOp(ev, vm.ELM_INTEVENT_LOOP, paddedObjectEventArgs(args, 5))
		return ok
	case objectEventKindTurn:
		_, _, ok := runIntEventOp(ev, vm.ELM_INTEVENT_TURN, paddedObjectEventArgs(args, 5))
		return ok
	case objectEventKindStop:
		_, _, ok := runIntEventOp(ev, vm.ELM_INTEVENT_END, nil)
		return ok
	}
	return false
}

// applyObjectEventNamedStart 对应 Rust stage 的 apply_named_event_start：
// OBJECT.*_EVE 的 SET/SET_REAL 把 NamedArg id 0（start := v）写进事件当前
// 值与动画值，随后 set_event 的 start_value 便从该值起算。只改 value/curValue，
// 不动 defValue（与 int_event 表单的整结构重置不同）。
func applyObjectEventNamedStart(ev *intEventState, args []vm.Value) {
	if ev == nil {
		return
	}
	for _, arg := range args {
		if arg.Kind != vm.VNamed || arg.Name != 0 {
			continue
		}
		if v, ok := arg.Unwrap().AsI64(); ok {
			ev.value = int32(v)
			ev.curValue = int32(v)
		}
	}
}

// objectEventCommand 处理 OBJECTEVENT 表单命令（见文件头链形态说明）。
// 无法识别链形态或属性时返回 false 且不压栈，交给上层继续分派。
func (h *hostBridge) objectEventCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	// 事件归属哪个舞台形态由链头决定（EXCALL 本地链 → EXCALL 独立舞台）。
	form := h.objectEventFormOfChain(chain)
	rt := h.stageForObjectForm(form)
	// Rust object_event::dispatch_list：FM_OBJECTEVENTLIST[ARRAY, idx]（无操作
	// 码）是属性式读取，回推元素链本身而不是取对象事件值。
	if normalizeChainHead(chain) == vm.FM_OBJECTEVENTLIST && len(chain) == 3 &&
		isObjectArrayMarker(chain[1]) {
		h.StackPush(vm.ElementValue(cloneInt32s(chain)))
		return true
	}
	stageIdx, obj, child, tail, ok := h.parseObjectEventChain(chain)
	key := objectEventKey{form: form, stage: stageIdx, obj: obj, child: child}
	if rt != nil {
		if loc, rest, found := rt.LocateObject(chain); found && loc.Kind != 0 {
			key = objectEventKey{
				form: form, stage: loc.Stage, obj: loc.ObjIdx, child: childPathString(loc.ChildPath),
				list: embeddedEventList{kind: loc.Kind, owner: loc.Idx, selector: loc.Selector},
			}
			tail, ok = rest, true
		}
	}
	if !ok || len(tail) == 0 || key.stage < 0 {
		return false
	}
	target := key
	event := func(prop, slot int32) *intEventState {
		key.op, key.slot = prop, slot
		return h.objectEventByKey(key)
	}
	t0 := normalizeChainHead(tail)

	// 1) OBJECTEVENT_* 单码形态（Rust dispatch / dispatch_list）。
	if prop, kind, isObjOp := classifyObjectEventOp(t0); isObjOp {
		switch kind {
		case objectEventKindWaitAll:
			if h.objectAnyEventActive(target) {
				pseudo := h.objectWaitAllEvent(target)
				syncObjectWaitAllEvent(pseudo, true)
				h.startObjectEventWait(pseudo, false, meta)
				return true
			}
			h.StackPush(vm.IntValue(0))
			return true
		case objectEventKindStopAll:
			h.objectEndAllEvents(target)
			h.StackPush(vm.IntValue(0))
			return true
		case objectEventKindWait:
			ev := event(prop, 0)
			h.startObjectEventWait(ev, false, meta)
			return true
		default:
			ev := event(prop, 0)
			if kind == objectEventKindSet {
				key.syncStart(rt, ev)
			}
			if h.runObjectEventKind(ev, kind, args) {
				key.applyFrame(rt, ev)
			}
			h.StackPush(vm.IntValue(0))
			return true
		}
	}

	// 2) ALL_EVE + INTEVENT 子操作。
	if t0 == vm.ELM_OBJECT_ALL_EVE {
		if len(tail) < 2 {
			return false
		}
		switch tail[1] {
		// ALLEVENT_END/WAIT/CHECK（0/1/2）与 INTEVENT 的 END/WAIT/CHECK 同义，
		// 是 ALL_EVE 的原生子码；只认 INTEVENT 码会让标准写法落到默认分支。
		case vm.ELM_INTEVENT_END, vm.ELM_ALLEVENT_END:
			h.objectEndAllEvents(target)
		case vm.ELM_INTEVENT_WAIT, vm.ELM_ALLEVENT_WAIT:
			if h.objectAnyEventActive(target) {
				pseudo := h.objectWaitAllEvent(target)
				syncObjectWaitAllEvent(pseudo, true)
				h.startObjectEventWait(pseudo, false, meta)
				return true
			}
		case vm.ELM_INTEVENT_WAIT_KEY:
			if h.objectAnyEventActive(target) {
				pseudo := h.objectWaitAllEvent(target)
				syncObjectWaitAllEvent(pseudo, true)
				h.startObjectEventWait(pseudo, true, meta)
				return true
			}
		case vm.ELM_INTEVENT_CHECK, vm.ELM_ALLEVENT_CHECK:
			h.StackPush(vm.IntValue(boolInt(h.objectAnyEventActive(target))))
			return true
		default:
			core.Logf("siglus: unsupported OBJECT ALL_EVE sub-op %d", tail[1])
			h.StackPush(vm.IntValue(0))
			return true
		}
		h.StackPush(vm.IntValue(0))
		return true
	}

	// Indexed scalar X_REP[n] and X_REP_EVE[n] address one canonical entry.
	if prop, ok := objectEventPropertyOp(t0); ok && isObjectRepeatProp(prop) &&
		len(tail) == 3 && tail[1] == vm.ElmArray {
		slot := tail[2]
		if slot < 0 || slot >= objectRepeatSlotLimit {
			h.StackPush(vm.IntValue(0))
			return true
		}
		ev := event(prop, slot)
		if meta.AlID == 1 {
			v := int32(intArg(args, 0))
			ev.setValue(v)
			if rt != nil {
				key.setValue(rt, v)
			}
			h.StackPush(vm.IntValue(0))
		} else {
			h.StackPush(vm.IntValue(int64(ev.value)))
		}
		return true
	}

	// 3) [*_EVE, INTEVENT command] or [*_REP_EVE, ARRAY, slot, command].
	if prop, ok := objectEventPropertyOp(t0); ok {
		var slot int32
		if isObjectRepeatProp(prop) {
			if len(tail) == 2 && tail[1] == vm.ELM_INTEVENTLIST_RESIZE && len(args) == 1 {
				count := int(min(int64(objectRepeatSlotLimit), max(0, intArg(args, 0))))
				h.resizeObjectRepeatEvents(rt, target, prop, count)
				h.StackPush(vm.IntValue(0))
				return true
			}
			if len(tail) >= 3 && tail[1] == vm.ElmArray {
				slot = tail[2]
				if slot < 0 || slot >= objectRepeatSlotLimit {
					h.StackPush(vm.IntValue(0))
					return true
				}
				tail = tail[2:]
			}
		}
		ev := event(prop, slot)
		if len(tail) == 1 {
			if meta.AlID == 1 {
				v := int32(intArg(args, 0))
				ev.setValue(v)
				if rt != nil {
					key.setValue(rt, v)
				}
				h.StackPush(vm.IntValue(0))
			} else {
				h.StackPush(vm.IntValue(int64(ev.value)))
			}
			return true
		}
		// Rust dispatch_int_event_arg_slot：tail [subop, ARRAY, slot] 是命令参数
		// 槽定位（SET 的 start 槽），优先于普通子操作解释。赋值形态取 RHS，
		// 读取形态回推事件当前值；VOID 访问是记账，不跑 SET/LOOP/TURN。
		if len(tail) >= 4 && tail[2] == vm.ElmArray {
			subOp, slot := tail[1], tail[3]
			var setVal *int32
			if meta.AlID == 1 && len(args) > 0 {
				if n, ok := args[0].Unwrap().AsI64(); ok {
					v := int32(n)
					setVal = &v
				}
			}
			if setVal != nil {
				if (subOp == vm.ELM_INTEVENT_SET || subOp == vm.ELM_INTEVENT_SET_REAL) && slot == 0 {
					ev.setValue(*setVal)
					if rt != nil {
						key.setValue(rt, *setVal)
					}
				}
				h.pushDefault(meta.RetForm)
				return true
			}
			if meta.RetForm == int64(vm.FM_VOID) {
				h.StackPush(vm.IntValue(0))
				return true
			}
			h.StackPush(vm.IntValue(int64(ev.value)))
			return true
		}
		sub := tail[1]
		if sub == vm.ELM_INTEVENT_GET_EVENT_VALUE {
			h.StackPush(vm.IntValue(int64(ev.totalValue())))
			return true
		}
		if sub == vm.ELM_INTEVENT___SET {
			v := int32(intArg(args, 0))
			ev.setValue(v)
			if rt != nil {
				key.setValue(rt, v)
			}
			h.StackPush(vm.IntValue(0))
			return true
		}
		// Rust stage 的 SET/SET_REAL 先应用 NamedArg id 0（start := v）再
		// set_event；参数不足时该子操作被忽略（LOOP/TURN 需 5 参）。
		if sub == vm.ELM_INTEVENT_SET || sub == vm.ELM_INTEVENT_SET_REAL {
			key.syncStart(rt, ev)
			applyObjectEventNamedStart(ev, args)
			if len(args) < 4 {
				h.StackPush(vm.IntValue(0))
				return true
			}
		}
		if (sub == vm.ELM_INTEVENT_LOOP || sub == vm.ELM_INTEVENT_LOOP_REAL ||
			sub == vm.ELM_INTEVENT_TURN || sub == vm.ELM_INTEVENT_TURN_REAL) && len(args) < 5 {
			h.StackPush(vm.IntValue(0))
			return true
		}
		waitKey, isWait, handled := runIntEventOp(ev, sub, args)
		if !handled {
			core.Logf("siglus: unsupported OBJECTEVENT sub-op eve=%d sub=%d", t0, sub)
			h.StackPush(vm.IntValue(0))
			return true
		}
		if isWait {
			h.startObjectEventWait(ev, waitKey, meta)
			return true
		}
		if sub == vm.ELM_INTEVENT_CHECK {
			h.StackPush(vm.IntValue(boolInt(ev.checkEvent())))
			return true
		}
		key.applyFrame(rt, ev)
		h.StackPush(vm.IntValue(0))
		return true
	}

	// 4) 裸标量属性（无事件子操作）：直通舞台读写。
	if len(tail) == 1 {
		if key.list.kind != 0 {
			return false // Runtime.Dispatch owns the embedded object's scalar commands.
		}
		if rt == nil {
			h.StackPush(vm.IntValue(0))
			return true
		}
		if meta.AlID == 1 {
			if rt.SetObjectChildProp(stageIdx, obj, parseChildPath(child), t0, intArg(args, 0)) {
				h.StackPush(vm.IntValue(0))
				return true
			}
			return false
		}
		if v, ok := rt.ObjectChildProp(stageIdx, obj, parseChildPath(child), t0); ok {
			h.StackPush(vm.IntValue(v))
			return true
		}
		return false
	}

	return false
}

func (key objectEventKey) value(rt *stage.Runtime) (int64, bool) {
	if key.list.kind != 0 {
		return rt.EmbeddedEventValue(key.location(), key.op, key.slot)
	}
	if isObjectRepeatProp(key.op) {
		return rt.ObjectRepeatValue(key.stage, key.obj, parseChildPath(key.child), key.op, key.slot)
	}
	return rt.ObjectChildProp(key.stage, key.obj, parseChildPath(key.child), key.op)
}

func (key objectEventKey) setValue(rt *stage.Runtime, value int32) {
	if key.list.kind != 0 {
		rt.SetEmbeddedEventValue(key.location(), key.op, key.slot, value, nil)
	} else if isObjectRepeatProp(key.op) {
		rt.SetObjectRepeatValue(key.stage, key.obj, parseChildPath(key.child), key.op, key.slot, int64(value))
	} else {
		rt.SetObjectChildProp(key.stage, key.obj, parseChildPath(key.child), key.op, int64(value))
	}
}

func (key objectEventKey) syncStart(rt *stage.Runtime, ev *intEventState) {
	if rt != nil && !ev.checkEvent() {
		if v, ok := key.value(rt); ok {
			ev.setValue(int32(v))
		}
	}
}

func (key objectEventKey) applyFrame(rt *stage.Runtime, ev *intEventState) {
	if rt == nil {
		return
	}
	if isObjectRepeatProp(key.op) && (ev.checkEvent() || ev.finishedFrame) {
		key.setValue(rt, ev.totalValue())
		ev.finishedFrame = false
	} else if ev.checkEvent() {
		if key.list.kind != 0 {
			rt.SetEmbeddedEventValue(key.location(), key.op, key.slot, ev.totalValue(), &ev.value)
		} else {
			rt.SetObjectChildEventProp(key.stage, key.obj, parseChildPath(key.child), key.op, ev.totalValue(), ev.value)
		}
	} else if ev.finishedFrame {
		// Idle entries remain queryable but must not overwrite direct writes
		// on every tick. Publish the terminal value exactly once.
		if key.list.kind != 0 {
			rt.FinishEmbeddedEvent(key.location(), key.op, ev.totalValue())
		} else {
			rt.FinishObjectEvent(key.stage, key.obj, parseChildPath(key.child), key.op, ev.totalValue())
		}
		ev.finishedFrame = false
	}
}

func (h *hostBridge) resizeObjectRepeatEvents(rt *stage.Runtime, obj objectEventKey, prop int32, count int) {
	reg := h.objectEventRegistry()
	for key, ev := range reg {
		if key.target() == obj &&
			key.op == prop && int(key.slot) >= count {
			ev.endEvent()
			delete(reg, key)
		}
	}
	if rt != nil {
		if obj.list.kind != 0 {
			rt.ResizeEmbeddedEventValues(obj.location(), prop, count)
		} else {
			rt.ResizeObjectRepeatValues(obj.stage, obj.obj, parseChildPath(obj.child), prop, count)
		}
	}
}

func (h *hostBridge) moveWipeObjectEvents(excall bool, changes stage.WipeChanges) {
	form := int32(0)
	if excall {
		form = 1
	}
	reg := h.objectEventRegistry()
	moved := make(map[objectEventKey]*intEventState)
	discarded := make(map[*intEventState]bool)
	for key, ev := range reg {
		if key.form != form || ev == nil || key.list.kind == 2 {
			continue
		}
		if key.stage == 2 {
			discarded[ev] = true
			ev.endEvent()
			delete(reg, key)
			continue
		}
		replace, copied := changes.Objects[key.obj]
		if key.list.kind == 1 {
			copied = slices.Contains(changes.Windows, key.list.owner)
			replace = copied
		}
		if !copied || (key.stage == 0 && !replace) {
			continue
		}
		dst := key
		dst.stage++
		if key.stage == 1 && !replace {
			// Kept FRONT objects and their NEXT copies animate independently.
			clone := *ev
			ev = &clone
			h.forms.events = append(h.forms.events, ev)
		} else {
			delete(reg, key)
		}
		moved[dst] = ev
	}
	for key, ev := range moved {
		reg[key] = ev
	}
	if len(discarded) > 0 {
		h.forms.events = slices.DeleteFunc(h.forms.events, func(ev *intEventState) bool {
			return discarded[ev]
		})
	}
}

// tickObjectEvents 把已推进（frame()）的活跃事件动画值写回舞台对象，并同步
// WAIT_ALL 哨兵事件。必须在 tickFormEvents 的事件推进之后、等待轮询之前运行
// （formstate.go 中 tickQuakes/tickObjectEvents 的挂钩顺序保证这一点）。
func (h *hostBridge) tickObjectEvents() {
	if h == nil || h.forms == nil {
		return
	}
	reg := h.objectEventRegistry()
	if len(reg) == 0 {
		return
	}
	var active map[objectEventKey]bool
	for key, ev := range reg {
		if ev == nil || key.op == vm.ELM_OBJECT_ALL_EVE {
			continue
		}
		if ev.checkEvent() {
			if active == nil {
				active = make(map[objectEventKey]bool)
			}
			active[key.target()] = true
		}
		rt := h.stageForObjectForm(key.form)
		if key.stage != 2 || rt != nil && rt.Wiping() {
			key.applyFrame(rt, ev)
		}
	}
	for key, ev := range reg {
		if ev == nil || key.op != vm.ELM_OBJECT_ALL_EVE {
			continue
		}
		syncObjectWaitAllEvent(ev, active[key.target()])
	}
}
