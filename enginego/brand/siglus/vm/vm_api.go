package vm

// VM 的公共入口：宿主泵、场景启动、快照、TickFrame。

import (
	"fmt"
)

// SetSceneForStart 告知 VM 启动场景（在 StartScene 之前调用，用于场景名
// 反查表尚未装载时给出名称）。
func (v *VM) SetSceneForStart(sceneNo int, name string) {
	if v.stream != nil && len(v.sceneStreams) == 0 {
		v.retainSceneStream(sceneNo, v.stream)
	}
	v.currentSceneNo = sceneNo
	v.currentSceneName = name
	if name != "" {
		v.sceneNameResolveCache[name] = sceneNo
	}
}

// SceneNameByNo 通过场景源反查场景名（跨场景调用时填 currentSceneName）。
func (v *VM) SceneNameByNo(sceneNo int) string {
	if v.scenes != nil {
		if n := v.scenes.SceneNameByNo(sceneNo); n != "" {
			return n
		}
	}
	return v.sceneNameOf(sceneNo)
}

// StartScene 在指定场景名（及 z 标签）上启动脚本。
func (v *VM) StartScene(sceneName string, zNo int32) error {
	if err := v.loadSceneStream(sceneName, zNo); err != nil {
		return err
	}
	// 重开脚本：栈与调用帧全部重置，只保留基帧。
	for i := 1; i < len(v.callStack); i++ {
		v.recycleCallFrame(v.callStack[i])
	}
	v.callStack = v.callStack[:1]
	v.baseFrameReset(v.callStack[0])
	v.intStack = v.intStack[:0]
	v.strStack = v.strStack[:0]
	v.elementPoints = v.elementPoints[:0]
	v.gosubReturnStack = v.gosubReturnStack[:0]
	v.sceneStack = v.sceneStack[:0]
	v.userProps = make(map[uint16]*UserPropCell, 64)
	v.sceneUserProps = make(map[int]map[uint16]*UserPropCell, 4)
	v.savePoint = nil
	v.selPointStack = v.selPointStack[:0]
	v.steps = 0
	v.halted = false
	v.delayedRetForm = -1
	return nil
}

// CallConfiguredScene 进入 Gameexe 配置的系统场景（SAVE_SCENE 等，
// Rust call_syscom_scene：farcall + excall 帧）。场景返回后调用方继续。
func (v *VM) CallConfiguredScene(name string, zNo int32) error {
	return v.farcallSceneName(name, zNo, v.cfg.FmVoid, true, nil)
}

// RunButtonAction 执行按钮决定动作（Rust run_pending_button_action）：
// 有命令名时按"设置时的场景"解析用户命令并入栈（跨场景走既有远调用帧），
// 只有 z 号时 farcall 到该场景的 z 入口。scnName 为空表示当前场景。
func (v *VM) RunButtonAction(scnName, cmdName string, zNo int32) error {
	if scnName == "" {
		scnName = v.currentSceneName
	}
	if cmdName != "" {
		if v.scenes == nil {
			return fmt.Errorf("button action: scene source unavailable")
		}
		no := v.scenes.FindSceneNo(scnName)
		if no < 0 {
			return fmt.Errorf("button action: scene %q not found", scnName)
		}
		cmd, ok := v.resolveUserCommandByName(no, cmdName)
		if !ok {
			return fmt.Errorf("button action: unknown user command %q in scene %q", cmdName, scnName)
		}
		return v.enterResolvedUserCommand(cmd, v.cfg.FmVoid, nil, false, false)
	}
	if zNo >= 0 {
		// Numeric WAKU callbacks are system calls. Their scripts may allocate
		// EXCALL and must leave the interrupted story's stage intact.
		return v.CallConfiguredScene(scnName, zNo)
	}
	return nil
}

// RunUserCommandInline 同步内联执行一个用户命令（Rust run_user_cmd_inline_at_offset
// 的有界核心）：进入命令帧后以 stepInner(false) 跑到 RETURN/等待/边界，
// 捕获返回值并把调用方状态精确复原（栈内容克隆、非仅长度截断）。
// 返回值同时压到宿主栈（与 dispatch 返回路径一致），ok=false 表示命令不存在。
// 重入（宿主回调中再次调用）直接报错。本 API 供 frame-action 式回调选用；
// 会话现有队列仍走 RunButtonAction/RunUserCommandByName 的入栈+泵路径。
func (v *VM) RunUserCommandInline(sceneNo int, name string, retForm int32, args []Value) (Value, bool, error) {
	if v.inlineDepth > 0 {
		return Value{}, false, fmt.Errorf("inline user command re-entered: %s", name)
	}
	if v.stream == nil {
		return Value{}, false, fmt.Errorf("inline user command without a current stream")
	}
	cmd, ok := v.resolveUserCommandByName(sceneNo, name)
	if !ok {
		return Value{}, false, nil
	}
	// 检查点：栈内容深拷贝（被调命令可能消费调用方未完成表达式的操作数）。
	savedInt := append([]int32(nil), v.intStack...)
	savedStr := append([]string(nil), v.strStack...)
	savedPts := append([]int(nil), v.elementPoints...)
	savedStream := v.stream
	savedPC := v.stream.PC
	savedLine := v.currentLineNo
	savedNo := v.currentSceneNo
	savedName := v.currentSceneName
	savedHalted := v.halted
	savedSteps := v.steps
	savedDelayedReturn := v.delayedRetForm
	baseDepth := len(v.callStack)
	baseSceneDepth := len(v.sceneStack)
	baseGosub := len(v.gosubReturnStack)
	var callerPC int
	var callerRetForm int32
	var callerSceneNo int
	var callerSceneName string
	var callerLine int32
	if baseDepth > 0 {
		cf := v.callStack[baseDepth-1]
		callerPC, callerRetForm = cf.ReturnPC, cf.RetForm
		callerSceneNo, callerSceneName, callerLine = cf.ReturnSceneNo, cf.ReturnSceneName, cf.ReturnLineNo
	}
	restore := func() {
		for len(v.callStack) > baseDepth {
			top := v.callStack[len(v.callStack)-1]
			v.callStack = v.callStack[:len(v.callStack)-1]
			v.recycleCallFrame(top)
		}
		if len(v.sceneStack) > baseSceneDepth {
			v.sceneStack = v.sceneStack[:baseSceneDepth]
		}
		if v.currentSceneNo != savedNo {
			v.restoreCrossSceneUserPropScope(savedNo)
		}
		v.stream = savedStream
		v.currentSceneNo = savedNo
		v.currentSceneName = savedName
		v.currentLineNo = savedLine
		if v.stream != nil {
			_ = v.stream.SetPC(savedPC)
		}
		v.intStack = append(v.intStack[:0], savedInt...)
		v.strStack = append(v.strStack[:0], savedStr...)
		v.elementPoints = append(v.elementPoints[:0], savedPts...)
		if baseDepth > 0 && len(v.callStack) >= baseDepth {
			cf := v.callStack[baseDepth-1]
			cf.ReturnPC, cf.RetForm = callerPC, callerRetForm
			cf.ReturnSceneNo, cf.ReturnSceneName, cf.ReturnLineNo = callerSceneNo, callerSceneName, callerLine
		}
		if len(v.gosubReturnStack) > baseGosub {
			v.gosubReturnStack = v.gosubReturnStack[:baseGosub]
		}
		v.halted = savedHalted
		v.steps = savedSteps
		v.delayedRetForm = savedDelayedReturn
	}
	v.inlineDepth++
	defer func() { v.inlineDepth-- }()
	if err := v.enterResolvedUserCommand(cmd, retForm, args, false, false); err != nil {
		restore()
		return Value{}, true, err
	}
	maxSteps := v.cfg.InlineMaxSteps
	if maxSteps == 0 {
		maxSteps = 100000
	}
	v.steps = 0
	var runErr error
	var steps uint64
	for {
		if v.halted || len(v.callStack) <= baseDepth {
			break
		}
		procGen := v.host.ProcGeneration()
		blockGen := v.host.BlockGeneration()
		running, err := v.stepInner(false)
		if err != nil {
			runErr = err
			break
		}
		if !running || v.halted {
			break
		}
		if v.host.ProcGeneration() != procGen {
			break
		}
		if v.host.BlockGeneration() != blockGen && v.host.WaitPoll() {
			break
		}
		steps++
		if steps >= maxSteps {
			runErr = fmt.Errorf("inline user command exceeded max steps: %s", name)
			break
		}
	}
	completed := len(v.callStack) <= baseDepth && runErr == nil
	var captured Value
	hasCaptured := false
	if completed {
		switch retForm {
		case v.cfg.FmInt, v.cfg.FmLabel:
			if len(v.intStack) > len(savedInt) {
				captured = IntValue(int64(v.intStack[len(v.intStack)-1]))
				hasCaptured = true
			}
		case v.cfg.FmStr:
			if len(v.strStack) > len(savedStr) {
				captured = StrValue(v.strStack[len(v.strStack)-1])
				hasCaptured = true
			}
		}
	}
	restore()
	if runErr != nil {
		return Value{}, true, runErr
	}
	if hasCaptured {
		v.host.StackPush(captured)
	}
	return captured, true, nil
}

func (v *VM) baseFrameReset(f *CallFrame) {
	for i := range f.IntArgs {
		f.IntArgs[i] = 0
	}
	for i := range f.StrArgs {
		f.StrArgs[i] = ""
	}
	f.UserProps = f.UserProps[:0]
	f.ReturnPC = 0
	f.ReturnSceneNo = -1
	f.ReturnSceneName = ""
	f.ReturnLineNo = -1
	f.RetForm = v.cfg.FmVoid
	f.ReturnOverridePC = -1
	f.DelayedRetForm = -1
}

// RunScriptProc 执行一轮脚本泵：不停步进，直到命令请求 proc 边界/等待/返回/终止。
//
// 这正是 C++ 的 tnm_proc_script()：它没有"每条指令让出"的概念，所以宿主每帧
// 调一次，脚本就能跑到下一条会让出的命令。
func (v *VM) RunScriptProc(budget uint64) (bool, error) {
	v.steps = 0
	return v.runScriptProcContinue(budget)
}

func (v *VM) runScriptProcContinue(budget uint64) (bool, error) {
	if v.halted {
		return false, nil
	}
	// Rust 在 is_blocked() 前后各取一次 proc 生成计数：一次已完成的
	// MESSAGE_KEY_WAIT 可能顺带请求了 DISP 边界，即使刚解除阻塞也必须让出，
	// 否则宿主来不及呈现这一帧（vm.rs:4060-4066）。
	procGenBeforeWait := v.host.ProcGeneration()
	if v.host.WaitPoll() {
		return true, nil
	}
	if v.host.ProcGeneration() != procGenBeforeWait {
		return true, nil
	}
	if !v.scriptInputSyncedThisFrame {
		v.host.SyncScriptInputFromRuntime()
		v.host.BeginInputFrame()
		v.host.InputNextFrame()
		v.scriptInputSyncedThisFrame = true
	}
	for {
		procGenBefore := v.host.ProcGeneration()
		running, err := v.stepInner(true)
		if err != nil {
			v.halted = true
			return false, err
		}
		if !running || v.halted {
			return running, nil
		}
		if v.host.WaitPoll() {
			return true, nil
		}
		if v.host.ProcGeneration() != procGenBefore {
			return true, nil
		}
		// Preserve the instruction pointer and both stacks across scheduler
		// yields. A title polling a property must not hold the C API lock
		// indefinitely and prevent the host from delivering input.
		if budget > 0 && v.steps >= budget && (v.yieldSafeAfterStep || v.steps >= budget*2) {
			return true, nil
		}
	}
}

// IsHalted 报告脚本是否终止。
func (v *VM) IsHalted() bool { return v.halted }

// IsBlocked 报告是否处于等待（宿主据此决定本帧是否继续 pump）。
func (v *VM) IsBlocked() bool { return v.host.WaitPoll() }

// StepOnce 单步执行（诊断/测试用）。
func (v *VM) StepOnce() (bool, error) { return v.Step() }

// RunLoop 一直执行到终止（只用于测试；实际播放由 Host 驱动）。
func (v *VM) RunLoop() error {
	for {
		running, err := v.Step()
		if err != nil {
			return err
		}
		if !running {
			return nil
		}
	}
}

// TickFrame 推进帧：复位本帧输入同步标记并委托宿主 TickFrame。
// 按钮/frame-action 队列归会话层持有：宿主在 TickFrame 内经
// RunButtonAction/RunUserCommandByName 进入命令帧，随后由脚本泵执行；
// 同步内联执行走 RunUserCommandInline（不经本路径，避免双重入栈）。
func (v *VM) TickFrame() {
	v.scriptInputSyncedThisFrame = false
	v.host.TickFrame()
}

// CurrentCall exposes the borrowed element chain during synchronous dispatch.
// The host may inspect it only during DispatchForm.
func (v *VM) CurrentCall() CallMeta {
	if v.vmCall == nil {
		return CallMeta{}
	}
	return *v.vmCall
}

// SceneName 返回当前场景名（供 GLOBAL.GET_SCENE_NAME）。
func (v *VM) SceneName() string { return v.currentSceneName }

// LineNo 返回当前行号（供 GLOBAL.GET_LINE_NO）。
func (v *VM) LineNo() int32 { return v.currentLineNo }

// ReadFlagCount belongs to the current scene stream, including after a jump.
func (v *VM) ReadFlagCount() int { return int(v.stream.Header.ReadFlagCnt) }

// PC 返回当前指令指针（存档用）。
func (v *VM) PC() int {
	if v.stream == nil {
		return 0
	}
	return v.stream.PC
}

// SceneNo 返回当前场景编号。
func (v *VM) SceneNo() int { return v.currentSceneNo }

// --- SAVEPOINT / SELPOINT ----------------------------------------------------

// MakeSavePoint 建立快照（GLOBAL.SAVEPOINT）。建快照前临时压 1、建完弹出：
// 读档恢复后栈上多出的这个 1 让脚本能区分"刚从存档点载入"与正常推进
// （Rust vm.rs GLOBAL_SAVEPOINT 同序；快照深拷贝栈，弹不掉已存的 1）。
func (v *VM) MakeSavePoint(capture func()) {
	v.pushInt(1)
	v.savePoint = v.makeResumePoint()
	if capture != nil {
		capture()
	}
	v.intStack = v.intStack[:len(v.intStack)-1]
}

// ShrinkCallStackTo 把逻辑调用栈收至 n 帧（至少保留基帧 1），并剪掉
// sceneStack 里更深的返回条目（Rust shrink_call_stack_to）。
func (v *VM) ShrinkCallStackTo(n int) {
	if n < 1 {
		n = 1
	}
	if n > len(v.callStack) {
		n = len(v.callStack)
	}
	for len(v.callStack) > n {
		top := v.callStack[len(v.callStack)-1]
		v.callStack = v.callStack[:len(v.callStack)-1]
		v.recycleCallFrame(top)
	}
	for len(v.sceneStack) > 0 && v.sceneStack[len(v.sceneStack)-1].CallDepth > n {
		v.sceneStack = v.sceneStack[:len(v.sceneStack)-1]
	}
}

// AssignToChain 把值写回元素链指向的属性（供 DATABASE.GET_DATA、
// MOUSE.GET_POS、SYSTEM.GET_CALENDAR 的引用参数）。走与脚本赋值完全相同的
// execAssign：用户/调用属性、舞台对象、全局列表一并覆盖，旧的 session 侧
// 影子列表只认得 [form,ARRAY,idx] 两形，写进影子后脚本变量永远读不到。
func (v *VM) AssignToChain(chain []int32, value Value) error {
	return v.execAssign(chain, 1, value)
}

// ReadIntListRef 读 chain[ARRAY, start+i]（i=0..count-1）的 int 值，逐项走
// execProperty。对应 Rust exec_syscom_save_value_intlistref 的读侧：目标链
// 可能指向 VM 自有属性（USER_PROP/CALL_PROP），只读写宿主全局列表袋会丢值。
func (v *VM) ReadIntListRef(chain []int32, start, count int) []int32 {
	out := make([]int32, count)
	for i := 0; i < count; i++ {
		target := make([]int32, 0, len(chain)+2)
		target = append(target, chain...)
		target = append(target, ElmArray, int32(start+i))
		v.pushElement(target)
		elm, err := v.popElement()
		if err != nil {
			continue
		}
		if err := v.execProperty(elm); err != nil {
			continue
		}
		if n, err := v.popInt(); err == nil {
			out[i] = n
		}
	}
	return out
}

// WriteIntListRef 把 values[i] 写到 chain[ARRAY, start+i]，逐项走 execAssign。
// 与 Rust 同侧同构：全局列表经宿主表单、VM 自有属性经 execAssign 分发。
func (v *VM) WriteIntListRef(chain []int32, start int, values []int32) {
	for i, val := range values {
		target := make([]int32, 0, len(chain)+2)
		target = append(target, chain...)
		target = append(target, ElmArray, int32(start+i))
		_ = v.execAssign(target, 1, IntValue(int64(val)))
	}
}

// CallStackLen 返回当前逻辑调用栈深度（GLOBAL.GET_CALL_STACK_CNT）。
func (v *VM) CallStackLen() int { return len(v.callStack) }

// ClearSavePoint 丢弃快照。
func (v *VM) ClearSavePoint() { v.savePoint = nil }

// HasSavePoint 报告快照是否存在且有内容。
func (v *VM) HasSavePoint() bool {
	return v.savePoint != nil
}

// RestoreSavePoint 恢复快照（"从存档点加载"）。
func (v *VM) RestoreSavePoint() bool {
	if v.savePoint == nil {
		return false
	}
	v.restoreResumePoint(v.savePoint, true)
	return true
}

// RestoreLastSelPoint 恢复到最近的选择肢快照（不清除 savePoint）。
func (v *VM) RestoreLastSelPoint() bool {
	n := len(v.selPointStack)
	if n == 0 {
		return false
	}
	return v.RestoreSelectionPoint(v.selPointStack[n-1])
}

// StackSelPoint 压入一个快照（GLOBAL.STACK_SELPOINT）。
func (v *VM) StackSelPoint() {
	v.selPointStack = append(v.selPointStack, v.makeSelectionPoint())
}

type selectionRuntimeHost interface {
	SnapshotSelectionRuntime() any
	RestoreSelectionRuntime(any) bool
}

func (v *VM) makeSelectionPoint() *ResumePoint {
	point := v.makeResumePoint()
	if host, ok := v.host.(selectionRuntimeHost); ok {
		point.selectionRuntime = host.SnapshotSelectionRuntime()
	}
	if host, ok := v.host.(interface{ SelectionPointCreated(*ResumePoint) }); ok {
		host.SelectionPointCreated(point)
	}
	return point
}

func (v *VM) RestoreSelectionPoint(point *ResumePoint) bool {
	if point == nil {
		return false
	}
	if host, ok := v.host.(selectionRuntimeHost); ok && !host.RestoreSelectionRuntime(point.selectionRuntime) {
		return false
	}
	v.restoreResumePoint(point, false)
	return true
}

func cloneSceneReturns(in []sceneExecFrame) []sceneExecFrame {
	out := append([]sceneExecFrame(nil), in...)
	for i := range out {
		out[i].Stream = out[i].Stream.Clone()
	}
	return out
}

// DropSelPoint 弹出一个快照。
func (v *VM) DropSelPoint() {
	if n := len(v.selPointStack); n > 0 {
		v.selPointStack[n-1] = nil
		v.selPointStack = v.selPointStack[:n-1]
	}
}

// ClearSelPoints 清空选择肢快照。
func (v *VM) ClearSelPoints() {
	clear(v.selPointStack)
	v.selPointStack = v.selPointStack[:0]
}

// SelPointDepth 返回快照数量（GLOBAL.CHECK_SELPOINT）。
func (v *VM) SelPointDepth() int { return len(v.selPointStack) }

// TakePendingSelPoint 把宿主的选择结果变成 selpoint（tickFrame 调用）。
func (v *VM) TakePendingSelPoint() {
	result, ok := v.host.TakePendingSelPointResult()
	if !ok {
		return
	}
	// Materialize the pending command return before cloning its frame. A
	// restored selection must see the same result exactly once.
	v.host.StackPush(IntValue(int64(result)))
	v.materializeDelayedReturn()
	v.host.StackClear()
	v.selPointStack = []*ResumePoint{v.makeSelectionPoint()}
}

// makeResumePoint 深拷贝当前可恢复状态。
func (v *VM) makeResumePoint() *ResumePoint {
	stream := v.stream.Clone()

	ints := make([]int32, len(v.intStack))
	copy(ints, v.intStack)
	strs := make([]string, len(v.strStack))
	copy(strs, v.strStack)
	pts := make([]int, len(v.elementPoints))
	copy(pts, v.elementPoints)

	frames := make([]*CallFrame, len(v.callStack))
	for i, f := range v.callStack {
		nf := *f
		nf.UserProps = deepCopyCallProps(f.UserProps)
		nf.IntArgs = append([]int32(nil), f.IntArgs...)
		nf.StrArgs = append([]string(nil), f.StrArgs...)
		frames[i] = &nf
	}

	gosub := make([]gosubReturn, len(v.gosubReturnStack))
	copy(gosub, v.gosubReturnStack)

	userProps := deepCopyUserProps(v.userProps)
	sceneUserProps := make(map[int]map[uint16]*UserPropCell, len(v.sceneUserProps))
	for no, m := range v.sceneUserProps {
		sceneUserProps[no] = deepCopyUserProps(m)
	}

	return &ResumePoint{
		Stream: stream, IntStack: ints, StrStack: strs, ElementPoints: pts,
		CallStack: frames, GosubReturnStack: gosub,
		UserProps: userProps, SceneUserProps: sceneUserProps,
		CurrentSceneNo: v.currentSceneNo, CurrentSceneName: v.currentSceneName,
		CurrentLineNo:     v.currentLineNo,
		ScriptInputSynced: v.scriptInputSyncedThisFrame,
		sceneReturns: cloneSceneReturns(v.sceneStack),
	}
}

// restoreResumePoint 深拷贝安装快照（恢复后与快照点零别名：同一 SELPOINT 可重复恢复）。
// clearSavePoint 仅存档点恢复为真；SELPOINT 恢复不清除 savePoint（Rust 同序）。
func (v *VM) restoreResumePoint(p *ResumePoint, clearSavePoint bool) {
	v.stream = p.Stream.Clone()
	v.sceneStack = cloneSceneReturns(p.sceneReturns)
	v.intStack = append(v.intStack[:0], p.IntStack...)
	v.strStack = append(v.strStack[:0], p.StrStack...)
	v.elementPoints = append(v.elementPoints[:0], p.ElementPoints...)
	for _, f := range v.callStack {
		v.recycleCallFrame(f)
	}
	v.callStack = v.callStack[:0]
	for _, f := range p.CallStack {
		v.callStack = append(v.callStack, cloneCallFrameDeep(f))
	}
	if len(v.callStack) == 0 {
		v.callStack = append(v.callStack, v.baseFrame())
	}
	v.gosubReturnStack = append(v.gosubReturnStack[:0], p.GosubReturnStack...)
	v.userProps = deepCopyUserProps(p.UserProps)
	v.sceneUserProps = make(map[int]map[uint16]*UserPropCell, len(p.SceneUserProps))
	for no, m := range p.SceneUserProps {
		v.sceneUserProps[no] = deepCopyUserProps(m)
	}
	v.currentSceneNo = p.CurrentSceneNo
	v.currentSceneName = p.CurrentSceneName
	v.currentLineNo = p.CurrentLineNo
	if clearSavePoint {
		v.savePoint = nil
	}
	v.halted = false
	v.delayedRetForm = -1
	v.host.StackClear()
	v.scriptInputSyncedThisFrame = p.ScriptInputSynced
}

// cloneCallFrameDeep 深拷贝一帧（L/K 保留 RESIZE 后的长度，不截回 callFlagCount）。
func cloneCallFrameDeep(f *CallFrame) *CallFrame {
	if f == nil {
		return nil
	}
	nf := *f
	nf.UserProps = deepCopyCallProps(f.UserProps)
	nf.IntArgs = append([]int32(nil), f.IntArgs...)
	nf.StrArgs = append([]string(nil), f.StrArgs...)
	return &nf
}

func deepCopyCallProps(in []CallProp) []CallProp {
	if len(in) == 0 {
		return nil
	}
	out := make([]CallProp, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].Element = append([]int32(nil), in[i].Element...)
		out[i].VElm = append([]int32(nil), in[i].VElm...)
		out[i].VInts = append([]int32(nil), in[i].VInts...)
		out[i].VStrs = append([]string(nil), in[i].VStrs...)
	}
	return out
}

func deepCopyUserProps(in map[uint16]*UserPropCell) map[uint16]*UserPropCell {
	out := make(map[uint16]*UserPropCell, len(in))
	for k, c := range in {
		out[k] = deepCopyCell(c)
	}
	return out
}

func deepCopyCell(c *UserPropCell) *UserPropCell {
	if c == nil {
		return nil
	}
	n := *c
	n.Element = append([]int32(nil), c.Element...)
	n.IntList = append([]int32(nil), c.IntList...)
	n.StrList = append([]string(nil), c.StrList...)
	if len(c.ListItems) > 0 {
		n.ListItems = make([]UserPropCell, len(c.ListItems))
		for i := range c.ListItems {
			sub := deepCopyCell(&c.ListItems[i])
			n.ListItems[i] = *sub
		}
	}
	return &n
}

// --- 错误上下文 ---------------------------------------------------------------

func (v *VM) errorContext() string {
	return fmt.Sprintf("scene=%s line=%d pc=0x%x", v.currentSceneName, v.currentLineNo, v.streamPC())
}

// Halt 立即终止脚本（SYSCOM END_GAME 等宿主请求用）。
func (v *VM) Halt() {
	v.halted = true
}
