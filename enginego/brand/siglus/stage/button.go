// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"

	"kizuna/enginego/brand/siglus/vm"
)

// 对象按钮（SET_BUTTON 系列）与 STAGE.OBJBTNGROUP 分组状态。
// 链形：
//   OBJECT[n].SET_BUTTON(al_id 0/1/2) / SET_BUTTON_GROUP / CLEAR_BUTTON 等
//   OBJBTNGROUP[n].START|END|GET_DECIDED_NO|...（ELM_GROUP_*）
//   OBJBTNGROUP.ALLOC/FREE（ELM_GROUPLIST_*，len(tail)==2 列表 op）

// 按钮状态常量（Rust TNM_BTN_STATE_*）。
const (
	btnStateNormal  = 0
	btnStateHit     = 1
	btnStatePush    = 2
	btnStateSelect  = 3
	btnStateDisable = 4
)

const (
	groupNotDecided     = -2
	groupCanceled       = -1
	groupResultNone     = 0
	groupResultDecided  = 1
	groupResultCanceled = -1
)

func resetButton(o *object) {
	o.btnEnabled = false
	o.btnNo = 0
	o.groupNo = -1
	o.actionNo = -1
	o.btnSeNo = -1
	o.decidedScn = ""
	o.decidedCmd = ""
	o.decidedZ = -1
	o.btnCut = 0
	o.btnState = btnStateNormal
	o.btnPushKeep = false
	o.btnAlphaTest = 0
	o.btnHit = false
	o.btnPushed = false
	o.sysType, o.sysTypeOpt, o.btnMode = 0, 0, 0
	o.frameActScn, o.frameActCmd = "", ""
}

// dispatchObjectButton 处理按钮相关对象 op（签名/参数顺序按 Rust stage.rs）。
func (r *Runtime) dispatchObjectButton(o *object, stageIdx int32, op int32, overload int64, args []vm.Value) (vm.Value, bool) {
	switch op {
	case vm.ELM_OBJECT_CLEAR_BUTTON:
		resetButton(o)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_SET_BUTTON:
		// al_id 0:(no) 1:(no,group) 2:(no,group,action,se)；缺省参按 Rust 置 0。
		var buttonNo, groupNo, actionNo, seNo int32
		buttonNo = intArg(args, 0)
		if overload >= 1 {
			groupNo = intArg(args, 1)
		}
		if overload >= 2 {
			actionNo = intArg(args, 2)
			seNo = intArg(args, 3)
		}
		o.btnEnabled = true
		o.btnNo = buttonNo
		o.groupNo = groupNo
		o.actionNo = actionNo
		o.btnSeNo = seNo
		o.btnHit = false
		if groupNo >= 0 {
			r.ensureGroup(int(stageIdx), int(groupNo))
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_SET_BUTTON_GROUP:
		if overload == 1 {
			if elm, ok := firstElementArg(args); ok {
				if idx, ok := r.groupIndexFromElement(elm); ok {
					o.groupNo = idx
				}
			}
		} else {
			o.groupNo = intArg(args, 0)
		}
		if o.groupNo >= 0 {
			r.ensureGroup(int(stageIdx), int(o.groupNo))
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_SET_BUTTON_CALL:
		// Rust 在此把当前场景名快照进 decided_action_scn_name——回调按
		// "设置时的场景"解析，而不是按下时的人在哪。舞台经 sceneNameHook
		// 拿到场景名（session 注册）；钩子缺席时留空，退回本场景解析。
		if cmd, ok := stringArg(args, 0); ok {
			o.decidedCmd = cmd
		}
		if r.sceneNameHook != nil {
			o.decidedScn = r.sceneNameHook()
		}
		o.decidedZ = -1
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_CLEAR_BUTTON_CALL:
		o.decidedScn = ""
		o.decidedCmd = ""
		o.decidedZ = -1
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_SET_BUTTON_STATE_NORMAL:
		o.btnState = btnStateNormal
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_SET_BUTTON_STATE_SELECT:
		o.btnState = btnStateSelect
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_SET_BUTTON_STATE_DISABLE:
		o.btnState = btnStateDisable
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_GET_BUTTON_STATE:
		return vm.IntValue(int64(o.btnState)), true
	case vm.ELM_OBJECT_GET_BUTTON_NO:
		return vm.IntValue(int64(o.btnNo)), true
	case vm.ELM_OBJECT_GET_BUTTON_HIT_STATE:
		if o.actionNo >= 0 && o.btnHit {
			return vm.IntValue(btnStateHit), true
		}
		return vm.IntValue(btnStateNormal), true
	case vm.ELM_OBJECT_GET_BUTTON_REAL_STATE:
		if o.actionNo < 0 {
			return vm.IntValue(btnStateNormal), true
		}
		state := o.btnState
		if state != btnStateSelect && state != btnStateDisable {
			if g := r.groupAt(int(stageIdx), int(o.groupNo)); g != nil && o.groupNo >= 0 {
				switch o.btnNo {
				case g.decidedNo:
					state = btnStatePush
				case g.pushedNo:
					state = btnStatePush
				case g.hitNo:
					state = btnStateHit
				}
			} else if o.btnPushed {
				state = btnStatePush
			} else if o.btnHit {
				state = btnStateHit
			}
		}
		return vm.IntValue(int64(state)), true
	case vm.ELM_OBJECT_SET_BUTTON_PUSHKEEP:
		o.btnPushKeep = intArg(args, 0) != 0
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_GET_BUTTON_PUSHKEEP:
		return vm.IntValue(boolToInt(o.btnPushKeep)), true
	case vm.ELM_OBJECT_SET_BUTTON_ALPHA_TEST:
		o.btnAlphaTest = intArg(args, 0)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_GET_BUTTON_ALPHA_TEST:
		return vm.IntValue(int64(o.btnAlphaTest)), true
	}
	return vm.Value{}, false
}

func (r *Runtime) groupIndexFromElement(elm []int32) (int32, bool) {
	t, ok := r.target(elm)
	if !ok {
		return 0, false
	}
	tail := t.tail
	if len(tail) >= 3 && tail[0] == vm.ELM_STAGE_OBJBTNGROUP && tail[1] == vm.ElmArray {
		return tail[2], true
	}
	return 0, false
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// --- OBJBTNGROUP 分组状态 ---

type groupState struct {
	started        bool
	waitFlag       bool
	cancelFlag     bool
	cancelSeNo     int32
	hitNo          int32
	pushedNo       int32
	decidedNo      int32
	result         int32
	resultButtonNo int32
	order          int32
	layer          int32
	cancelPriority int32
	// Rust Unknown op 的兜底属性表（ON_HIT_NO 等未建模 op 走这里）。
	props    map[int32]int64
	strProps map[int32]string
}

func newGroupState() *groupState {
	return &groupState{
		cancelSeNo: -1,
		hitNo:      -1,
		pushedNo:   -1,
		decidedNo:  groupNotDecided,
		props:      make(map[int32]int64),
		strProps:   make(map[int32]string),
	}
}

// reinit 只重置标量状态，保留 props 表（与 Rust GroupState::reinit 一致）。
func (g *groupState) reinit() {
	g.started = false
	g.waitFlag = false
	g.cancelFlag = false
	g.cancelSeNo = -1
	g.hitNo = -1
	g.pushedNo = -1
	g.decidedNo = groupNotDecided
	g.result = groupResultNone
	g.resultButtonNo = 0
	g.order = 0
	g.layer = 0
	g.cancelPriority = 0
}

// initSel 对应 Rust GroupState::init_sel：重置选择状态但**保留**
// ORDER/LAYER（脚本通常先设层级再 START/SEL；旧实现调 reinit 把它们清零，
// 导致按钮叠加顺序与取消优先级丢失）。
func (g *groupState) initSel() {
	g.cancelPriority = 0
	g.cancelSeNo = -1
	g.decidedNo = groupNotDecided
	g.result = groupResultNone
	g.resultButtonNo = 0
	g.started = false
	g.waitFlag = false
	g.cancelFlag = false
	g.hitNo = -1
	g.pushedNo = -1
}

func (r *Runtime) ensureGroup(stage, idx int) *groupState {
	if idx < 0 || idx >= maxObjects {
		return nil
	}
	list := r.groups[stage]
	for len(list) <= idx {
		list = append(list, newGroupState())
	}
	// A sparse restored list can reserve a slot without storing its state.
	// Materialize it before INIT, START or any result query uses it.
	if list[idx] == nil {
		list[idx] = newGroupState()
	}
	r.groups[stage] = list
	return list[idx]
}

// groupAt 只读查询，不增长列表（GET_BUTTON_REAL_STATE / HitButton 用）。
func (r *Runtime) groupAt(stage, idx int) *groupState {
	if stage < 0 || stage >= stageCount || idx < 0 || idx >= len(r.groups[stage]) {
		return nil
	}
	return r.groups[stage][idx]
}

func (r *Runtime) dispatchGroupList(stage int, op int32, args []vm.Value) (vm.Value, bool) {
	switch op {
	case vm.ELM_GROUPLIST_ALLOC:
		n := int(min(maxObjects, max(0, intArg(args, 0))))
		list := make([]*groupState, n)
		for i := range list {
			list[i] = newGroupState()
		}
		r.groups[stage] = list
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_GROUPLIST_FREE:
		r.groups[stage] = nil
		r.revision++
		return vm.IntValue(0), true
	}
	return vm.Value{}, false
}

func (r *Runtime) dispatchGroupItem(stageIdx, idx, op int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	if idx < 0 || idx >= maxObjects {
		return objectDefault(retForm), true
	}
	g := r.ensureGroup(int(stageIdx), int(idx))
	switch op {
	case vm.ELM_GROUP_ORDER:
		return scalarField(&g.order, r, overload, retForm, args), true
	case vm.ELM_GROUP_LAYER:
		return scalarField(&g.layer, r, overload, retForm, args), true
	case vm.ELM_GROUP_CANCEL_PRIORITY:
		return scalarField(&g.cancelPriority, r, overload, retForm, args), true
	case vm.ELM_GROUP_INIT:
		g.reinit()
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_GROUP_START, vm.ELM_GROUP_START_CANCEL:
		g.initSel()
		if op == vm.ELM_GROUP_START_CANCEL {
			g.cancelFlag = true
			g.cancelSeNo = -1
			if len(args) > 0 {
				g.cancelSeNo = intArg(args, 0)
			}
		}
		g.started = true
		g.decidedNo = groupNotDecided
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_GROUP_SEL, vm.ELM_GROUP_SEL_CANCEL:
		// Rust 此处阻塞 VM 等待选择（wait_key）：结果回填后脚本继续。
		// Go 舞台没有等待通道，经 groupSelHook 把“进入选择等待”交给
		// 会话（waitGroup），会话每帧轮询 GroupDecided 后唤醒 VM；
		// 无钩子时只置标志返回（独立测试用）。
		g.initSel()
		g.cancelFlag = op == vm.ELM_GROUP_SEL_CANCEL
		if g.cancelFlag {
			g.cancelSeNo = -1
			if len(args) > 0 {
				g.cancelSeNo = intArg(args, 0)
			}
		}
		g.waitFlag = true
		g.started = true
		r.revision++
		if r.groupSelHook != nil {
			r.groupSelHook(stageIdx, idx, retForm)
		}
		return vm.IntValue(0), true
	case vm.ELM_GROUP_END:
		g.started = false
		g.waitFlag = false
		g.decidedNo = groupNotDecided
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_GROUP_GET_HIT_NO:
		return vm.IntValue(int64(g.hitNo)), true
	case vm.ELM_GROUP_GET_PUSHED_NO:
		return vm.IntValue(int64(g.pushedNo)), true
	case vm.ELM_GROUP_GET_DECIDED_NO:
		return vm.IntValue(int64(g.decidedNo)), true
	case vm.ELM_GROUP_GET_RESULT:
		return vm.IntValue(int64(g.result)), true
	case vm.ELM_GROUP_GET_RESULT_BUTTON_NO:
		return vm.IntValue(int64(g.resultButtonNo)), true
	}
	// 未建模 op：Rust 的 props 兜底（al_id=1 单参写入，其余按 retForm 读取）。
	if len(args) == 1 && (overload == 1 || retForm == int64(vm.FM_VOID)) {
		if s, ok := args[0].AsStr(); ok {
			if g.strProps[op] != s {
				g.strProps[op] = s
				r.revision++
			}
		} else if n, ok := args[0].AsI64(); ok {
			if g.props[op] != n {
				g.props[op] = n
				r.revision++
			}
		}
		return vm.IntValue(0), true
	}
	if retForm == int64(vm.FM_STR) {
		return vm.StrValue(g.strProps[op]), true
	}
	if retForm == int64(vm.FM_VOID) {
		return vm.Value{}, false
	}
	return vm.IntValue(g.props[op]), true
}

// GroupDecided 报告分组是否已决定或取消（供会话的 SEL 等待轮询）。
func (r *Runtime) GroupDecided(stageIdx, idx int32) bool {
	g := r.groupAt(int(stageIdx), int(idx))
	return g != nil && g.result != groupResultNone
}

// GroupDecidedNo 返回分组决定号（取消时为 -1；无分组时 0）。
func (r *Runtime) GroupDecidedNo(stageIdx, idx int32) (int32, bool) {
	g := r.groupAt(int(stageIdx), int(idx))
	if g == nil {
		return 0, false
	}
	return g.decidedNo, true
}

// CancelButtonGroup cancels the highest-priority running group on this form.
// START_CANCEL and SEL_CANCEL both use this path. Equal priorities keep
// stage/slot order, as in the original input pass.
func (r *Runtime) CancelButtonGroup() (sound int32, canceled bool) {
	var g *groupState
	for _, list := range r.groups {
		for _, candidate := range list {
			if candidate != nil && candidate.started && candidate.cancelFlag &&
				(g == nil || candidate.cancelPriority > g.cancelPriority) {
				g = candidate
			}
		}
	}
	if g == nil {
		return -1, false
	}
	g.started = false
	g.waitFlag = false
	g.result = groupResultCanceled
	g.decidedNo = groupCanceled
	g.resultButtonNo = g.hitNo
	g.hitNo, g.pushedNo = -1, -1
	r.revision++
	return g.cancelSeNo, true
}

// scalarField 是标量属性的读/写二态（与对象 property() 的既有逻辑一致）。
func scalarField(field *int32, r *Runtime, overload, retForm int64, args []vm.Value) vm.Value {
	if len(args) == 1 && (overload == 1 || retForm == int64(vm.FM_VOID)) {
		if n := intArg(args, 0); *field != n {
			*field = n
			r.revision++
		}
		return vm.IntValue(0)
	}
	return vm.IntValue(int64(*field))
}

// --- 命中测试（session 输入层桥接） ---
//
// 状态机按 Rust 输入桥：每帧/每次指针移动刷新 hit（悬停在最上层按钮上），
// 按下置 pushed，松开时仍压在同一按钮（或 push-keep）才 decide 并把动作
// 入队（session 决定何时真正入栈执行）。旧实现只有 tap 时一次性命中，
// GET_BUTTON_HIT_STATE 粘滞为真、REAL_STATE 永远到不了 PUSH、悬停反馈
// 完全缺失——脚本以"移动到按钮上变色、按下不放读状态"驱动的界面全灭。

// ButtonHit 描述一次按钮决定（松开时的命中）。ObjIdx 是命中对象在所属
// stage 列表中的下标（CHILD/内嵌对象为其根索引）。SceneName 由舞台在
// SET_BUTTON_CALL 时经 sceneNameHook 填入（或 MWND 模板自带），session
// 据此跨场景回调——只按当前场景名解析会让跨场景回调用不上。
type ButtonHit struct {
	Decided   bool
	StageIdx  int32
	ObjIdx    int32
	ButtonNo  int32
	ActionNo  int32
	SceneName string
	CmdName   string
	ZNo       int32
	// SENo 是决定时的按钮 SE 编号（-1=无），由 session 播放。
	SENo int32
	// SysType 非 0 表示 MWND 系统按钮（1=save…15，见 host 的 syscom 映射）；
	// SceneName 非空时优先走用户命令回调，两者都不影响分组决定本身。
	SysType    int32
	SysTypeOpt int32
	Mode       int32
}

func makeButtonHit(o *object, stage, idx int32) ButtonHit {
	return ButtonHit{
		Decided: true, StageIdx: stage, ObjIdx: idx,
		ButtonNo: o.btnNo, ActionNo: o.actionNo,
		SceneName: o.decidedScn, CmdName: o.decidedCmd, ZNo: o.decidedZ,
		SENo:    o.btnSeNo,
		SysType: o.sysType, SysTypeOpt: o.sysTypeOpt, Mode: o.btnMode,
	}
}

// hitCandidate 是一次命中搜索的胜出者（最上层按钮对象）。
type hitCandidate struct {
	obj   *object
	stage int32
	idx   int32
}

// buttonEligible 是按钮可命中的静态条件（启用、未禁用、未 click-disable，
// 且未被 SYSCOM 的 MWND 按钮禁用表关掉）。
func buttonRegistered(o *object) bool {
	return o != nil && o.btnEnabled && (o.actionNo >= 0 || o.groupNo >= 0) && o.clickDisable == 0
}

func (r *Runtime) buttonEligible(o *object) bool {
	if !buttonRegistered(o) || o.btnState == btnStateDisable || r.buttonTouchDisabled() ||
		!r.buttonModeVisible(o) || !r.buttonFeatureEnabled(o) {
		return false
	}
	if o.mwndBtnIdx >= 0 && (r.mwndBtnOffAll || r.mwndBtnOff[o.mwndBtnIdx]) {
		return false
	}
	return true
}

// findButton 从上层 stage（FRONT→NEXT→BACK）顶部向下找第一个包含 (x,y)
// 的按钮对象：先走真实 sprite（含 CHILD 与 MWND/BTNSELITEM 内嵌对象），
// 找不到再走回退几何（无 picture 的文字/矩形/数字/GAN 未绑图对象）——
// Rust 的 object_button_fallback_sprite 同样不依赖渲染收集。
func (r *Runtime) findButton(x, y int32) (hitCandidate, bool) {
	if !image.Pt(int(x), int(y)).In(r.bounds) {
		return hitCandidate{}, false
	}
	for _, st := range []int{front, next, back} {
		sprites := r.collectStage(nil, st, buttonHitContext{enabled: true})
		for i := len(sprites) - 1; i >= 0; i-- {
			s := &sprites[i]
			if s.hitOwner == nil {
				continue
			}
			if s.dstClipContains(x, y) && s.containsPoint(x, y) {
				return hitCandidate{obj: s.hitOwner, stage: s.stage, idx: s.objIndex}, true
			}
		}
	}
	for _, st := range []int{front, next, back} {
		cands := r.collectFallback(st)
		for i := len(cands) - 1; i >= 0; i-- {
			s := &cands[i]
			if s.dstClipContains(x, y) && s.containsPoint(x, y) {
				return hitCandidate{obj: s.obj, stage: s.stage, idx: s.objIndex}, true
			}
		}
	}
	return hitCandidate{}, false
}

// collectFallback 按 collect 的分段顺序生成无图回退 sprite（只有仿射与
// 源矩形，没有像素）。disp==0 的子树整棵跳过、透明度逐级相乘须 >0、
// scale 为 0 跳过——与 collectObject 的可见性口径一致。
func (r *Runtime) collectFallback(stage int) []sprite {
	var out []sprite
	identity := affine{ax: 1, by: 1}
	var walk func(o *object, parent affine, hasParent bool, parentAlpha int32, rootIdx int32)
	walk = func(o *object, parent affine, hasParent bool, parentAlpha int32, rootIdx int32) {
		// 祖先不可见时整棵子树不可命中；按钮资格只判自身，不向 CHILD 遗传。
		if o == nil || o.disp == 0 || !r.buttonModeVisible(o) {
			return
		}
		aff, ok3d := r.objectAffine3D(o, int32(stage))
		if !ok3d {
			return // camera-culled subtree cannot be hit
		}
		if hasParent {
			aff = parent.compose(aff)
		}
		alpha := clampByte(o.transparency) * o.repeatAlpha() / 255 * parentAlpha / 255
		if buttonRegistered(o) && alpha > 0 && o.scaleX != 0 && o.scaleY != 0 &&
			(o.btnAlphaTest == 0 || o.album == nil && o.picture == nil) {
			if w, h, ok := fallbackSize(o); ok && w > 0 && h > 0 {
				// Rectangle transforms already scale a single color pixel.
				if o.kind == 1 {
					w, h = 1, 1
				}
				out = append(out, sprite{
					order: o.order, layer: o.layer,
					src:     image.Rect(0, 0, w, h),
					dstClip: r.bounds,
					ax:      aff.ax, ay: aff.ay, bx: aff.bx, by: aff.by, tx: aff.tx, ty: aff.ty,
					obj: o, stage: int32(stage), objIndex: rootIdx,
				})
			}
		}
		childParent := childObjectSpace(o)
		if hasParent {
			childParent = parent.compose(childParent)
		}
		for _, ch := range o.children {
			walk(ch, childParent, true, alpha, rootIdx)
		}
	}
	for i, m := range r.mwnds[stage].items {
		if m == nil || !m.open || !r.mwndRenderVisible(m) {
			continue
		}
		walk(&m.object, identity, false, 255, int32(i))
		for bi, o := range m.buttonList {
			walk(o, r.mwndButtonParent(m, bi), true, 255, int32(i))
		}
		for fi, o := range m.faceList {
			walk(o, r.mwndFaceParent(m, fi), true, 255, int32(i))
		}
		for _, o := range m.objectList {
			walk(o, r.mwndWindowParent(m), true, 255, int32(i))
		}
	}
	for i, item := range r.btnsels[stage] {
		if item == nil {
			continue
		}
		for _, o := range item.objects {
			walk(o, identity, false, 255, int32(i))
		}
		for _, o := range item.generated {
			walk(o, identity, false, 255, int32(i))
		}
	}
	for i, obj := range r.lists[stage].objects {
		walk(obj, identity, false, 255, int32(i))
	}
	return out
}

// fallbackSize 给无图对象估回退源尺寸：矩形用 rectSize，图片用图册帧尺寸
// （不解码像素），文字按字号×字数、数字按位数估格——只求命中区不离谱，
// 精确版式由渲染侧决定（文字真值在 Flutter）。
func fallbackSize(o *object) (int, int, bool) {
	switch o.kind {
	case 1:
		w, h := o.rectSize()
		return w, h, true
	case 3:
		size := int(o.strParam[0])
		if size <= 0 {
			size = 12
		}
		space := int(o.strParam[1])
		perLine := int(o.strParam[2])
		runes := len([]rune(o.text))
		if runes == 0 {
			return size, size, true
		}
		if perLine <= 0 {
			perLine = runes
		}
		lines := (runes + perLine - 1) / perLine
		return perLine * size, lines*size + (lines-1)*space, true
	case 5:
		digits := int(o.numParam[0])
		if digits <= 0 {
			digits = countDigits(o.numberValue)
		}
		return digits * 12, 12, true
	default:
		if o.album != nil || o.picture != nil {
			w, h := o.pictureSize(o.pattern)
			return w, h, w > 0 && h > 0
		}
	}
	return 0, 0, false
}

func countDigits(v int64) int {
	if v == 0 {
		return 1
	}
	n := 0
	if v < 0 {
		n++
		v = -v
	}
	for ; v > 0; v /= 10 {
		n++
	}
	return n
}

// walkAllObjects 以回调遍历全部舞台对象（含所有列表与 CHILD 树、开闭
// MWND 不分），供 hit/pushed 状态清理使用。
func (r *Runtime) walkAllObjects(fn func(o *object)) {
	var walk func(o *object)
	walk = func(o *object) {
		if o == nil {
			return
		}
		fn(o)
		for _, ch := range o.children {
			walk(ch)
		}
	}
	for st := range r.lists {
		for _, o := range r.lists[st].objects {
			walk(o)
		}
		for _, m := range r.mwnds[st].items {
			if m == nil {
				continue
			}
			walk(&m.object)
			for _, o := range m.buttonList {
				walk(o)
			}
			for _, o := range m.faceList {
				walk(o)
			}
			for _, o := range m.objectList {
				walk(o)
			}
		}
		for _, item := range r.btnsels[st] {
			if item == nil {
				continue
			}
			for _, o := range item.objects {
				walk(o)
			}
			for _, o := range item.generated {
				walk(o)
			}
		}
	}
}

// RefreshHover 按指针位置刷新悬停态：最上层按钮 hit=true（其余清零），
// 已 START 分组的 hitNo 同步当前悬停按钮（不在组内则 -1）。指针静止时
// 对象移动也会改变命中——session 每帧在位置/舞台修订变化时调用。
func (r *Runtime) RefreshHover(x, y int32) {
	r.refreshHover(x, y)
}

func (r *Runtime) refreshHover(x, y int32) (hitCandidate, bool) {
	cand, ok := r.findButton(x, y)
	eligible := ok && r.buttonEligible(cand.obj)
	changed := false
	r.walkAllObjects(func(o *object) {
		next := eligible && o == cand.obj
		changed = changed || next != o.btnHit
		o.btnHit = next
	})
	for st := range r.groups {
		for gi, g := range r.groups[st] {
			if g == nil || !g.started {
				continue
			}
			next := int32(-1)
			if eligible && cand.stage == int32(st) && cand.obj.groupNo == int32(gi) {
				next = cand.obj.btnNo
			}
			changed = changed || next != g.hitNo
			g.hitNo = next
		}
	}
	if changed {
		r.revision++
	}
	return cand, ok
}

// PressButton 记录按下：刷新悬停后把最上层按钮置 pushed，分组的
// pushedNo 同步。没有按钮被按下时返回 false（调用方照常走推进语义）。
func (r *Runtime) PressButton(x, y int32) bool {
	cand, ok := r.refreshHover(x, y)
	r.CancelButtonPress()
	if !ok {
		return false
	}
	r.pushedObj, r.pushedStage, r.pushedIdx = cand.obj, cand.stage, cand.idx
	if r.buttonEligible(cand.obj) {
		cand.obj.btnPushed = true
		if g := r.groupAt(int(cand.stage), int(cand.obj.groupNo)); g != nil && g.started {
			g.pushedNo = cand.obj.btnNo
		}
		r.revision++
	}
	return true
}

// ReleaseButton 记录松开并判定：按下时的按钮仍在指针下（或 push-keep）
// 才 decide——分组按钮同步 stamp 结果，独立按钮返回 ButtonHit 供 session
// 入队回调/系统动作。consumed 表示本次松开被按钮消费（session 此时不应
// 再把它当作对白推进）。只压在按钮上又滑开的行为与 Rust 一样不决定。
func (r *Runtime) ReleaseButton(x, y int32) (ButtonHit, bool) {
	cand, ok := r.refreshHover(x, y)
	pushed := r.pushedObj
	if pushed == nil {
		return ButtonHit{}, false
	}
	stage, idx := r.pushedStage, r.pushedIdx
	same := ok && cand.obj == pushed
	// A disabled hit still captures the pointer. It must not activate a
	// lower button or fall through to the message advance handler.
	decided := pushed.btnPushed && r.buttonEligible(pushed) && (same || pushed.btnPushKeep)
	r.CancelButtonPress()
	if decided {
		if g := r.groupAt(int(stage), int(pushed.groupNo)); g != nil && g.started {
			// GroupState::decide ends hover and press. Scripts poll GET_HIT_NO
			// separately from GET_DECIDED_NO to show and hide tooltips.
			g.hitNo, g.pushedNo = -1, -1
			g.decidedNo = pushed.btnNo
			g.result = groupResultDecided
			g.resultButtonNo = pushed.btnNo
			g.started = false
			g.waitFlag = false
		}
	}
	if !decided {
		return ButtonHit{}, true
	}
	return makeButtonHit(pushed, stage, idx), true
}

// CancelButtonPress drops the hold without signaling a decision, even for a
// button that keeps its press when the pointer moves outside its bounds.
func (r *Runtime) CancelButtonPress() {
	pushed := r.pushedObj
	if pushed == nil {
		return
	}
	if g := r.groupAt(int(r.pushedStage), int(pushed.groupNo)); g != nil {
		g.pushedNo = -1
	}
	pushed.btnPushed = false
	r.pushedObj, r.pushedStage, r.pushedIdx = nil, 0, 0
	r.revision++
}

// TapButton 是 press+release 的融合形态（触屏 tap 无中间帧）：按下置
// pushed 后立即在同一点松开判定。返回 (hit, consumed)。
func (r *Runtime) TapButton(x, y int32) (ButtonHit, bool) {
	r.PressButton(x, y)
	return r.ReleaseButton(x, y)
}

// HitButton 保留旧签名兼容（tap 融合判定）。新代码用 Tap/ReleaseButton。
func (r *Runtime) HitButton(x, y int32) (ButtonHit, bool) {
	hit, _ := r.TapButton(x, y)
	return hit, hit.Decided
}

// containsPoint 用 sprite 仿射逆变换把屏幕点映射回图片坐标后做包含判断；
// btnAlphaTest 开启时额外要求命中像素 alpha 非 0。
func (s *sprite) containsPoint(x, y int32) bool {
	det := s.ax*s.by - s.ay*s.bx
	if det == 0 {
		return false
	}
	px := float64(x) + 0.5 - s.tx
	py := float64(y) + 0.5 - s.ty
	sx := (s.by*px - s.bx*py) / det
	sy := (-s.ay*px + s.ax*py) / det
	if sx < float64(s.src.Min.X) || sx >= float64(s.src.Max.X) ||
		sy < float64(s.src.Min.Y) || sy >= float64(s.src.Max.Y) {
		return false
	}
	owner := s.hitOwner
	if owner == nil {
		owner = s.obj
	}
	if owner != nil && owner.btnAlphaTest != 0 && s.pic != nil {
		ix, iy := int(sx), int(sy)
		if ix < 0 || iy < 0 || ix >= s.pic.Width || iy >= s.pic.Height {
			return false
		}
		if s.pic.Pixels[(iy*s.pic.Width+ix)*4+3] == 0 {
			return false
		}
	}
	return true
}
