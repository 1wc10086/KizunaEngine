package vm

// VMState 是"存档需要的 VM 状态"的公开快照。
//
// 与 ResumePoint 的区别：ResumePoint 含 Stream 指针与 CallFrame 指针（内部
// 恢复用，不可序列化）；VMState 只含**可写入磁盘的标量**，由 session 层
// 编码进自己的存档格式。
//
// Frames/GosubReturns/SceneUserProps 为追加字段（gob 按名解码，旧存档
// 缺失读零值）：
//   - Frames 非空时 RestoreState 恢复调用栈并按 Rust
//     restore_saved_scene_stack 的规则重建 sceneStack；
//   - HasGosubReturns 由 SnapshotState 恒置真，区分"存了空栈"与"旧档
//     未存"；Frames 非空但 HasGosubReturns 为假（原版 .sav 恢复路径）
//     时清空 gosub 返回栈，与 Rust 加载时 gosub_return_stack.clear() 一致；
//   - HasSceneUserProps 同理区分未存与存了空表。

// GosubReturnSnapshot 是 gosubReturn 的可序列化镜像。
type GosubReturnSnapshot struct {
	PC      int
	RetForm int32
}

// SceneStackSnapshot 是 sceneExecFrame 的可序列化镜像（流按场景号重开并定位 PC）。
type SceneStackSnapshot struct {
	SceneNo   int
	SceneName string
	LineNo    int32
	CallDepth int
	PC        int
}

// VMState 是可序列化的 VM 快照。
type VMState struct {
	SceneNo   int
	SceneName string
	PC        int
	LineNo    int32

	IntStack      []int32
	StrStack      []string
	ElementPoints []int

	// UserProps 用值（而不是指针）以便 gob 编码。
	UserProps map[uint16]UserPropCell

	Frames           []CallFrame
	GosubReturns     []GosubReturnSnapshot
	HasGosubReturns  bool
	SceneUserProps   map[int]map[uint16]UserPropCell
	HasSceneUserProps bool

	// SceneStack 显式保存跨场景返回栈；HasSceneStack 恒由 SnapshotState 置真
	// 以区分旧档未存。恢复时优先于 Frames 推导的 sceneStack。
	SceneStack    []SceneStackSnapshot
	HasSceneStack bool
}

// SnapshotState 导出 VM 状态（存档用）。
func (v *VM) SnapshotState() VMState {
	st := VMState{
		SceneNo: v.currentSceneNo, SceneName: v.currentSceneName,
		PC:            v.pc(),
		LineNo:        v.currentLineNo,
		IntStack:      append([]int32(nil), v.intStack...),
		StrStack:      append([]string(nil), v.strStack...),
		ElementPoints: append([]int(nil), v.elementPoints...),
		UserProps:     make(map[uint16]UserPropCell, len(v.userProps)),
	}
	for id, cell := range v.userProps {
		if cell != nil {
			st.UserProps[id] = *deepCopyCell(cell)
		}
	}
	st.Frames = make([]CallFrame, 0, len(v.callStack))
	for _, f := range v.callStack {
		if f == nil {
			continue
		}
		nf := *f
		nf.UserProps = deepCopyCallProps(f.UserProps)
		nf.IntArgs = append([]int32(nil), f.IntArgs...)
		nf.StrArgs = append([]string(nil), f.StrArgs...)
		st.Frames = append(st.Frames, nf)
	}
	st.GosubReturns = make([]GosubReturnSnapshot, 0, len(v.gosubReturnStack))
	for _, g := range v.gosubReturnStack {
		st.GosubReturns = append(st.GosubReturns, GosubReturnSnapshot{PC: g.pc, RetForm: g.retForm})
	}
	st.HasGosubReturns = true
	st.SceneUserProps = make(map[int]map[uint16]UserPropCell, len(v.sceneUserProps))
	st.HasSceneUserProps = true
	for no, m := range v.sceneUserProps {
		cells := make(map[uint16]UserPropCell, len(m))
		for id, cell := range m {
			if cell != nil {
				cells[id] = *deepCopyCell(cell)
			}
		}
		st.SceneUserProps[no] = cells
	}
	st.SceneStack = make([]SceneStackSnapshot, 0, len(v.sceneStack))
	for _, fr := range v.sceneStack {
		pc := 0
		if fr.Stream != nil {
			pc = fr.Stream.PC
		}
		st.SceneStack = append(st.SceneStack, SceneStackSnapshot{
			SceneNo: fr.CurrentSceneNo, SceneName: fr.CurrentSceneName,
			LineNo: fr.CurrentLineNo, CallDepth: fr.CallDepth, PC: pc,
		})
	}
	st.HasSceneStack = true
	return st
}

// RestoreState 从存档恢复 VM 状态。
//
// 恢复范围：栈、用户属性、场景流+PC；Frames 非空时还恢复调用栈（并重建
// sceneStack）、场景用户属性作用域与 gosub 返回栈（规则见文件头）。
// Frames 为空（旧存档或未携带帧的来源）时保持原行为：只恢复场景+PC+栈，
// 不动现有调用栈之外的额外状态。
func (v *VM) RestoreState(st VMState) {
	v.intStack = append(v.intStack[:0], st.IntStack...)
	v.strStack = append(v.strStack[:0], st.StrStack...)
	v.elementPoints = append(v.elementPoints[:0], st.ElementPoints...)
	v.userProps = make(map[uint16]*UserPropCell, len(st.UserProps))
	for id, cell := range st.UserProps {
		c := cell
		v.userProps[id] = &c
	}
	if st.HasSceneUserProps {
		v.sceneUserProps = make(map[int]map[uint16]*UserPropCell, len(st.SceneUserProps))
		for no, cells := range st.SceneUserProps {
			m := make(map[uint16]*UserPropCell, len(cells))
			for id, cell := range cells {
				c := cell
				m[id] = &c
			}
			v.sceneUserProps[no] = m
		}
	}
	// 重开场景流并定位到存档 PC。
	if v.scenes != nil {
		if stream, err := v.cachedSceneStream(st.SceneNo); err == nil {
			v.stream = stream
			_ = v.stream.SetPC(st.PC)
		}
	}
	v.currentSceneNo = st.SceneNo
	v.currentSceneName = st.SceneName
	if st.LineNo != 0 {
		v.currentLineNo = st.LineNo
	}
	v.halted = false
	v.delayedRetForm = -1

	if st.HasGosubReturns {
		v.gosubReturnStack = v.gosubReturnStack[:0]
		for _, g := range st.GosubReturns {
			v.gosubReturnStack = append(v.gosubReturnStack, gosubReturn{pc: g.PC, retForm: g.RetForm})
		}
	}
	if len(st.Frames) > 0 {
		v.restoreFrames(st.Frames)
		if !st.HasGosubReturns {
			// 原版存档没有独立的 gosub 返回栈：Rust 加载时清掉它。
			v.gosubReturnStack = v.gosubReturnStack[:0]
		}
	}
	if st.HasSceneStack {
		v.restoreSceneStackSnapshot(st.SceneStack)
	}
}

// restoreSceneStackSnapshot 按快照重开各调用方场景流并定位返回 PC。
func (v *VM) restoreSceneStackSnapshot(entries []SceneStackSnapshot) {
	v.sceneStack = v.sceneStack[:0]
	if v.scenes == nil {
		return
	}
	for _, e := range entries {
		stream, err := v.cachedSceneStream(e.SceneNo)
		if err != nil {
			continue
		}
		_ = stream.SetPC(e.PC)
		v.sceneStack = append(v.sceneStack, sceneExecFrame{
			Stream:           stream,
			CurrentSceneNo:   e.SceneNo,
			CurrentSceneName: e.SceneName,
			CurrentLineNo:    e.LineNo,
			CallDepth:        e.CallDepth,
		})
	}
}

// restoreFrames 安装快照帧并重建 sceneStack（restore_saved_scene_stack 镜像）。
func (v *VM) restoreFrames(frames []CallFrame) {
	for _, f := range v.callStack {
		v.recycleCallFrame(f)
	}
	v.callStack = v.callStack[:0]
	for i := range frames {
		src := frames[i]
		f := v.takeCallFrame(src.RetForm, src.ExcallProc, src.FrameActionProc, src.ArgCnt)
		f.CallType = src.CallType
		f.ReturnPC = src.ReturnPC
		f.ReturnSceneNo = src.ReturnSceneNo
		f.ReturnSceneName = src.ReturnSceneName
		f.ReturnLineNo = src.ReturnLineNo
		f.RetForm = src.RetForm
		f.ReturnOverridePC = src.ReturnOverridePC
		f.ReturnOverrideForm = src.ReturnOverrideForm
		f.ExcallProc = src.ExcallProc
		f.FrameActionProc = src.FrameActionProc
		f.ArgCnt = src.ArgCnt
		f.DelayedRetForm = src.DelayedRetForm
		f.UserProps = deepCopyCallProps(src.UserProps)
		// L/K 保留存档长度（脚本 RESIZE 过的尾巴不截回 callFlagCount）。
		f.IntArgs = cloneIntArgsPreserving(src.IntArgs, v.callFlagCount)
		f.StrArgs = cloneStrArgsPreserving(src.StrArgs, v.callFlagCount)
		v.callStack = append(v.callStack, f)
	}
	if len(v.callStack) == 0 {
		v.callStack = append(v.callStack, v.baseFrame())
	}
	v.rebuildSceneStackFromFrames(frames)
}

// rebuildSceneStackFromFrames 镜像 Rust restore_saved_scene_stack：
// 只按帧中可证的跨场景边界（callee 为 FARCALL=2 / USER_CMD=3 且调用方与
// 被调方场景名不同）重建 SceneExecFrame；不臆测场景、不同名不建栈条目。
func (v *VM) rebuildSceneStackFromFrames(frames []CallFrame) {
	v.sceneStack = v.sceneStack[:0]
	// 先把每帧的返回场景号从名字解析出来（原版存档不带场景号）。
	for i := range frames {
		if frames[i].ReturnSceneNo < 0 && frames[i].ReturnSceneName != "" && v.scenes != nil {
			if no := v.scenes.FindSceneNo(frames[i].ReturnSceneName); no >= 0 {
				v.callStack[i].ReturnSceneNo = no
			}
		}
	}
	for calleeIdx := 1; calleeIdx < len(frames); calleeIdx++ {
		ct := frames[calleeIdx].CallType
		if ct != 2 && ct != 3 {
			continue
		}
		callerName := frames[calleeIdx-1].ReturnSceneName
		if callerName == "" {
			continue
		}
		calleeName := frames[calleeIdx].ReturnSceneName
		if calleeIdx+1 == len(frames) {
			calleeName = v.currentSceneName
		}
		if calleeName == "" || asciiEqualFold(callerName, calleeName) {
			continue
		}
		callerNo := frames[calleeIdx-1].ReturnSceneNo
		if callerNo < 0 && v.scenes != nil {
			callerNo = v.scenes.FindSceneNo(callerName)
		}
		if callerNo < 0 || v.scenes == nil {
			continue
		}
		stream, err := v.cachedSceneStream(callerNo)
		if err != nil {
			continue
		}
		_ = stream.SetPC(frames[calleeIdx-1].ReturnPC)
		v.sceneStack = append(v.sceneStack, sceneExecFrame{
			Stream:           stream,
			CurrentSceneNo:   callerNo,
			CurrentSceneName: callerName,
			CurrentLineNo:    frames[calleeIdx-1].ReturnLineNo,
			CallDepth:        calleeIdx + 1,
		})
	}
}

// cloneIntArgsPreserving 克隆 L（nil 时补空白默认长；非 nil 保长不截断）。
func cloneIntArgsPreserving(in []int32, n int) []int32 {
	if in == nil {
		return make([]int32, n)
	}
	return append([]int32(nil), in...)
}

func cloneStrArgsPreserving(in []string, n int) []string {
	if in == nil {
		return make([]string, n)
	}
	return append([]string(nil), in...)
}

func (v *VM) pc() int {
	if v.stream == nil {
		return 0
	}
	return v.stream.PC
}
