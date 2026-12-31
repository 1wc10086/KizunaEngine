package rt

import (
	"math"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// 嵌套上限（引擎同族限制；超过 = rt.nesting）。
const nestLimit = 64

// GOSUBMaxCalls 是允许的 GOSUB 次数（引擎同族）。
const GOSUBMaxCalls = 64

// --- 执行器接口实现 ---

// StepCommand 泵一条命令（调度器调用）。
func (v *Vm) StepCommand(task *TaskNode) (StepOutcome, diag.Diag) {
	st := v.execFor(task)
	if st == nil {
		return StepFinish, diag.Diag{}
	}
	sf, d := v.ensureScript(st.ScriptID)
	if d.Code != "" {
		return StepFinish, d
	}
	if uint64(st.PC) >= uint64(sf.GroupCount()) {
		// pc 越界 = 任务体走完（引擎同族）。
		return StepFinish, diag.Diag{}
	}
	// 引擎 FUN_00404398：取指后先自增，再分派。
	// sf 已在上面 ensureScript 拿到：直接传指针，避免再一次 map 探测。
	cmd, d := v.fillCmdIn(sf, st.ScriptID, st.PC)
	if d.Code != "" {
		return StepFinish, d
	}
	if cmd == nil {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeInternal, diag.BoundaryScript),
			"命令视图缺失 s%d pc=%d", st.ScriptID, st.PC)
	}
	v.rememberCommand(st.ScriptID, cmd)
	// Command distribution is opt-in and does not require event recording.
	if v.countCommands {
		if v.cmdCounts == nil {
			v.cmdCounts = make(map[string]uint64, 256)
		}
		v.cmdCounts[cmd.Name]++
	}
	// fetch-then-increment: 先推进 PC 再分派（参考实现同序）。

	// 不能再用「分派后 st.PC 仍等于 cmd.PC ⇒ 没跳转」来推断：跨脚本跳转时
	// 调用方与目标的 pc 完全可能相同（实测 87 pc13 GOSUB → 3 pc13），
	// 那种推断会把目标 pc 再自增 1，直接跳过被调脚本的第一条命令
	// （表现：es_charname 的错误分支被误执行、启动卡死在黑屏）。
	next := cmd.PC + 1
	st.PC = next
	// 统一事件：把每个窗口的求值结果记为参数（失败则省略该窗口，真正的失败
	// 由处理器报出）。控制流窗口（跳转目标是组号，不是表达式）只记成功者。
	// 域命令复用同一批求值结果（Command 与 DomainCall 之间无状态变化）。
	var domainArgs []ArgValue
	// 关闭事件录制时不求值也不分类；域处理器仍按原顺序求值实际参数。
	if v.recordEvents {
		args := v.evalArgWindows(st, cmd)
		if v.domainUsesGenericArgs(cmd) {
			domainArgs = args
		}
		v.recordCommand(st, cmd, args)
	}
	out, d := v.dispatchWithArgs(st, task, cmd, domainArgs)

	// 把执行位同步回任务记录（参考 `task.pc = st.pc; task.script_id = st.script_id`）。
	//
	// 必须有这一步：TASKINFO[FILE/LINE/SCRIPTPOS]、TASK SCRIPTPOS 恢复、
	// 以及"同 ID 任务换入口"都读任务记录里的 pc/script；不同步的话任务永远
	// 显示脚本入口 pc，调度器重启该任务时也会从旧位置跑。
	task.PC = st.PC
	task.ScriptID = st.ScriptID
	if d.Code != "" {
		if d.Severity == diag.SeverityFatal {
			// Fatal = **任务终止**，不是"本帧让出"。
			//
			// 参考实现（`step_command` 的 `Err` 分支）对 Fatal 发出 TaskFinish
			// 并把任务从执行位里摘掉；调度器据此标记 Finished。此处曾返回
			// `StepYield`，调度器把它当普通让出：任务保留、pc 停在这条命令上，
			// 下一帧又执行同一条并再次 Fatal —— 表现为**每帧重试同一条命令、
			// pc 永不前进**（实测 `双子の恋は見抜けない` 启动后 900 帧画面全黑，
			// 任务一直停在同一 pc，steps 逐帧递增）。
			//
			// 必须与参考同型：终止任务并把致命错误交给调度器记录。
			//
			// 这里**不再**发 TaskFinish 事件：调度器在 StepFinish/命令错误
			// 收束时统一经 TaskRemoved 发出（参考 vm.rs 的 task_removed 与
			// step_command Err 分支同型）。两处都发会让 trace 出现重复终止
			// 事件（同一任务两次 TaskFinish），对拍前缀因此错位。
			return StepFinish, d
		}
		v.emitDiag(d)
		// A declined or unimplemented command has no effect, but unlike WAIT
		// it doesn't end the task's work for this frame.
		return StepContinue, diag.Diag{}
	}
	return out, diag.Diag{}
}

// recordCommand 记 Command 事件并按 opcode 累计触发次数。
func (v *Vm) recordCommand(st *ExecState, cmd *Cmd, args []ArgValue) {
	v.emit(&VmEvent{Kind: EventCommand, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Args: args})
}

// domainUsesGenericArgs 报告域事件的参数是否由通用求值路径提供。
//
// 三个例外（INPUT/MOUSE、有宿主的 SOUNDINFO、有宿主的 SAVE/LOAD/SAVEEND）
// 在处理器里自己求值/发事件，DomainCall 不由通用路径发出 ⇒ 不能复用。
func (v *Vm) domainUsesGenericArgs(cmd *Cmd) bool {
	switch cmd.Name {
	case "INPUT", "MOUSE":
		return false
	case "SOUNDINFO":
		return v.sound == nil
	case "SAVE", "LOAD", "SAVEEND":
		return v.saveHost == nil
	}
	return int(cmd.Opcode) < len(v.handlerOf) && v.handlerOf[cmd.Opcode] == HandlerDomain
}

// execFor 取（或建）任务的执行位。
//
// 同一任务连续推进时执行位留在 execSlot（按调度器创建序号比较），首次/
// 换任务才查 map —— 与参考实现的 exec_slot 缓存同构。
func (v *Vm) execFor(task *TaskNode) *ExecState {
	if v.execSlot != nil && v.execSlotSeq == task.Seq {
		return v.execSlot
	}
	if st, ok := v.exec[task.ID]; ok {
		v.execSlot = st
		v.execSlotID = task.ID
		v.execSlotSeq = task.Seq
		return st
	}
	st := NewExecState(task.ScriptID, task.PC)
	v.exec[task.ID] = st
	v.execSlot = st
	v.execSlotID = task.ID
	v.execSlotSeq = task.Seq
	return st
}

// --- 分派 ---

func (v *Vm) dispatchWithArgs(st *ExecState, task *TaskNode, cmd *Cmd, domainArgs []ArgValue) (StepOutcome, diag.Diag) {
	kind := HandlerUnknown
	if int(cmd.Opcode) < len(v.handlerOf) {
		kind = v.handlerOf[cmd.Opcode]
	}
	switch kind {
	case HandlerGosub:
		return v.opGosub(st, cmd)
	case HandlerReturn:
		return v.opReturn(st, cmd)
	case HandlerGo:
		return v.opGo(st, cmd)
	case HandlerIf:
		return v.opIf(st, cmd)
	case HandlerElse:
		return v.opElse(st, cmd)
	case HandlerIfblend:
		return v.opIfblend(st, cmd)
	case HandlerIfend:
		return v.opIfend(st, cmd)
	case HandlerIfbreak:
		return v.opIfbreak(st, cmd)
	case HandlerIfcontinue:
		return v.opIfcontinue(st, cmd)
	case HandlerLoop:
		return v.opLoop(st, cmd)
	case HandlerLoopend:
		return v.opLoopend(st, cmd)
	case HandlerLoopbreak:
		return v.opLoopbreak(st, cmd)
	case HandlerLoopcontinue:
		return v.opLoopcontinue(st, cmd)
	case HandlerWait:
		return v.opWait(st, task, cmd)
	case HandlerFps:
		return v.opFps(st, cmd)
	case HandlerEnd:
		return v.opEnd(st, cmd)
	case HandlerLet:
		return v.opLet(st, cmd)
	case HandlerDeclare:
		return v.opDeclare(st, cmd)
	case HandlerMath:
		return v.opMath(st, cmd)
	case HandlerTask:
		return v.opTask(st, task, cmd)
	case HandlerTaskend:
		return v.opTaskend(st, task, cmd)
	case HandlerTaskinfo:
		return v.opTaskinfo(st, task, cmd)
	case HandlerSysteminfo:
		return v.opSysteminfo(st, cmd)
	case HandlerFileinfo:
		return v.opFileinfo(st, cmd)
	case HandlerText:
		// 5xx 的 TEXT 是场景文本装载（FILE/LET/CLEAR），与 0.495 的属性设置
		// 同名不同义；按工程 ysc 版本门控，不按参数表猜。
		if v.isCommercial5xx() {
			return v.opTextFile555(st, cmd)
		}
		return v.opText(st, cmd)
	case HandlerTextOut:
		return v.opTextOut(st, cmd)
	case HandlerWord:
		return v.opWord(st, cmd)
	case HandlerReturnCode:
		// 5xx 只追加 'E' 并无条件置清缓冲请求；旧版按 AUTOCLICK/AUTORETURN/
		// AUTOPAGE 追加 C/R/P。
		if v.isCommercial5xx() {
			return v.opReturnCode555(st, cmd)
		}
		return v.opReturnCode(st, cmd)
	case HandlerMovie:
		return v.opMovie(st, cmd)
	case HandlerMovieend:
		return v.opMovieend(st, cmd)
	case HandlerMovieinfo:
		return v.opMovieinfo(st, cmd)
	case HandlerNoopEval:
		for _, w := range cmd.Windows {
			if w.Rec.Length == 0 {
				continue
			}
			_, _ = v.evalWindow(st, &w)
		}
		return StepContinue, diag.Diag{}
	case HandlerNoop:
		return StepContinue, diag.Diag{}
	case HandlerScriptError:
		// 官方 0.495 默认槽 0x459e90：报一次「スクリプト実行エラー」并返回 -1
		// （本帧让出，不终止任务）。诊断按**槽位**去重：同一 opcode 只报一次
		// （长跑里同一个默认槽不会刷满诊断流）。
		if v.scriptErrorSlots == nil {
			v.scriptErrorSlots = map[byte]bool{}
		}
		if !v.scriptErrorSlots[cmd.Opcode] {
			v.scriptErrorSlots[cmd.Opcode] = true
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeScriptError, diag.BoundaryScript),
				"命令 `%s` 未在官方分发表覆盖, 落到默认槽 0x459e90: 官方报「[内部エラー] スクリプト実行エラーが発生しました。」并返回 -1(本帧让出,不终止任务)", cmd.Name))
		}
		return StepYield, diag.Diag{}
	case HandlerVaract:
		return v.opVaract(st, cmd)
	case HandlerDialog:
		return v.opDialog(st, task, cmd)
	case HandlerTextinfo:
		return v.opTextinfo(st, cmd)
	case HandlerLabelinfo:
		return v.opLabelinfo(st, cmd)
	case HandlerMath3d:
		return v.opMath3d(st, cmd)
	case HandlerDomain:
		return v.opDomainWithArgs(st, task, cmd, domainArgs)
	// 以下命令有内核语义（不是"转发给域就完事"）：它们改变量域 / 资产 /
	// 存档元数据，宿主无法从事件参数里推断出结果。
	case HandlerCsv:
		return v.opCsv(st, cmd)
	case HandlerCsvinfo:
		return v.opCsvinfo(st, cmd)
	case HandlerClipact:
		return v.opClipact(st, cmd)
	case HandlerClipinfo:
		return v.opClipinfo(st, cmd)
	case HandlerErrorTable:
		return v.opErrorTable(st, cmd)
	case HandlerReginfo:
		return v.opReginfo(st, cmd)
	case HandlerCommercialProduct:
		return v.opCommercialProduct(st, cmd)
	case HandlerVarinfo:
		return v.opVarinfo(st, cmd)
	case HandlerYmv:
		return v.opYmv(st, cmd)
	case HandlerYmvinfo:
		return v.opYmvinfo(st, cmd)
	case HandlerFileact:
		// FILEACT 就地删除/复制：内核只发域事件；存档宿主在命令时刻执行。
		return v.opDomainWithArgs(st, task, cmd, domainArgs)
	case HandlerCginfo:
		return v.opCginfo(st, cmd)
	case HandlerWindowinfo:
		return v.opWindowinfo(st, cmd)
	case HandlerFontinfo:
		return v.opFontinfo(st, cmd)
	case HandlerUnknown:
		return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
			"命令 `%s` 无处理器（手册无页或语义未取证）", cmd.Name)
	default:
		// 其余处理器（CGINFO/WINDOWINFO 等）按域事件处理：
		// 语义由图形/系统域承担，内核只负责把参数原样交给宿主/图层状态机。
		return v.opDomainWithArgs(st, task, cmd, domainArgs)
	}
}

// --- 求值辅助 ---

// evalWindow reuses the VM's evaluator and the command's decoded operands.
// Neither needs to be rebuilt on every visit to a hot command site.
func (v *Vm) evalWindow(st *ExecState, w *CmdWindow) (Value, diag.Diag) {
	return v.evalWindowFlavor(st, w, false)
}

// Integer parameter evaluation truncates numeric operands before division,
// not just the result. LOOP[SET] relies on this for transition iteration counts.
func (v *Vm) evalWindowInt(st *ExecState, w *CmdWindow) (int64, diag.Diag) {
	val, d := v.evalWindowFlavor(st, w, true)
	if d.Code != "" {
		return 0, d
	}
	if val.Kind == ValueStr {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
			"整数参数收到 %s", val.TypeName())
	}
	return val.integerOperand().Int, diag.Diag{}
}

func (v *Vm) evalWindowFlavor(_ *ExecState, w *CmdWindow, integer bool) (Value, diag.Diag) {
	if len(w.Payload) == 0 {
		return IntValue(0), diag.Diag{}
	}
	if w.Const != nil {
		return w.Const.Clone(), diag.Diag{}
	}
	// A single 0x48 value load does not need the expression stack.
	if w.SingleVar != nil {
		return v.Read(*w.SingleVar, nil)
	}
	if v.eval == nil {
		v.eval = &Evaluator{access: v, codec: v.codec, tunnel: v.textTunnel}
	}
	// 站点的简单表达式快路径（常量/变量/一次整数二元运算）：跳过槽栈。
	if w.Simple.Kind != SimpleNone {
		if integer {
			return v.eval.EvalSimpleInt(w.Simple)
		}
		return v.eval.EvalSimple(w.Simple)
	}
	instrs := w.Instrs
	if !w.HasInstrs {
		var d diag.Diag
		instrs, d = decodeWindow(w.Payload, false)
		if d.Code != "" {
			return Value{}, d
		}
	}
	return v.eval.evalValueInstrs(instrs, integer)
}

// evalLvalueWindow 解析左值窗口（求值器复用理由同 evalWindow）。
func (v *Vm) evalLvalueWindow(st *ExecState, w *CmdWindow) (LValue, diag.Diag) {
	if len(w.Payload) == 0 {
		return LValue{}, diag.WithDetail(diag.Fatal(diag.CodeExprMalformed, diag.BoundaryScript), "左值窗口为空")
	}
	if v.eval == nil {
		v.eval = &Evaluator{access: v, codec: v.codec, tunnel: v.textTunnel}
	}
	// 站点预编译计划：变量 + 简单下标，跳过槽栈与逐指令分派。
	if w.lvaluePlanOK {
		return v.eval.EvalLValuePlan(w.lvaluePlan)
	}
	if w.HasInstrs {
		return v.eval.EvalLValueInstrs(w.Instrs)
	}
	return v.eval.EvalLValue(w.Payload)
}

// canonicalVar 把 ERIS 旧式空间归一化到数值/字符串域。
func (v *Vm) canonicalVar(r VarRef) VarRef {
	switch r.Space {
	case SpaceLegacyNum:
		return VarRef{Space: SpaceAt, ID: r.ID}
	case SpaceLegacyStr:
		return VarRef{Space: SpaceDollar, ID: r.ID}
	}
	return r
}

// paramPlan 取 (opcode, 参数槽) 的参数计划。
//
// `slot` 是窗口 kind（Rust `param_plan(opcode, w.rec.kind)`），计划表按它
// 直接下标；返回的 Number 是 PINTn/PSTRn 的 n（用于 _PINT(n) 等），缺声明
// 时按参考实现回落到 (1, Raw)，而不是 0 —— 0 会被调用方当成越界。
func (v *Vm) paramPlan(opcode int, slot uint16) (int, ParamKind) {
	if opcode < 0 || opcode >= len(v.paramPlans) {
		return 1, ParamOther
	}
	plan := v.paramPlans[opcode]
	if int(slot) >= len(plan) {
		return 1, ParamOther
	}
	p := plan[slot]
	if p.Number <= 0 {
		return 1, p.Type
	}
	return p.Number, p.Type
}

// labelFromWindow 从窗口取必需的标签目标（字节级查表）。
func (v *Vm) labelFromWindow(st *ExecState, cmd *Cmd, index int) (Label, diag.Diag) {
	label, d := v.labelFromWindowOpt(st, cmd, index, false)
	if d.Code != "" {
		return Label{}, d
	}
	return *label, diag.Diag{}
}

// labelFromWindowOpt only treats an evaluated empty string as a no-op for GO.
// Missing labels must not fall through to SYSTEM_START's following END.
func (v *Vm) labelFromWindowOpt(st *ExecState, cmd *Cmd, index int, allowEmpty bool) (*Label, diag.Diag) {
	if index >= len(cmd.Windows) {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"%s 需要第 %d 个标签窗口", cmd.Name, index)
	}
	w := &cmd.Windows[index]
	if len(w.Payload) == 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"%s 标签窗口为空", cmd.Name)
	}
	// The cached literal and the label table are read-only. Dynamic labels
	// are evaluated once; their expression may read a stateful system variable.
	name := w.Const
	if name == nil {
		value, d := v.evalWindow(st, w)
		if d.Code != "" {
			return nil, d
		}
		name = &value
	}
	if name.Kind != ValueStr {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
			"%s 标签必须是字符串，得到 %s", cmd.Name, name.TypeName())
	}
	if len(name.Str) == 0 && allowEmpty {
		return nil, diag.Diag{}
	}
	if label := v.tables.Boot.Labels.GetBytes(name.Str); label != nil {
		return label, diag.Diag{}
	}
	return nil, diag.WithDetail(diag.Fatal(diag.CodeLabel, diag.BoundaryScript),
		"标签不存在: %q", v.codec.Decode(name.Str))
}

func (v *Vm) ensureScript(scriptID uint32) (*ScriptFile, diag.Diag) {
	// 同一脚本连续执行时命中缓存，省掉 tables.Scripts map 探测。
	// 指针稳定性：Scripts 只增不删（translation_tunnel_alloc 的扫描是
	// 独立 TableSet），所以 (id, ptr) 一旦命中即可复用。
	if v.scriptSlot != nil && v.scriptSlotID == scriptID {
		if !v.scriptSlot.runtimePrepared {
			v.prepareScriptRuntime(scriptID, v.scriptSlot)
		}
		return v.scriptSlot, diag.Diag{}
	}
	sf := v.tables.Script(scriptID)
	if sf == nil {
		var d diag.Diag
		sf, d = v.tables.LoadScript(v.src, scriptID)
		if d.Code != "" {
			return nil, d
		}
	}
	v.scriptSlot, v.scriptSlotID = sf, scriptID
	if !sf.runtimePrepared {
		v.prepareScriptRuntime(scriptID, sf)
	}
	return sf, diag.Diag{}
}

// prepareScriptRuntime 在脚本首次进入执行期时应用 YSVR 局部初值与商业声明。
func (v *Vm) prepareScriptRuntime(scriptID uint32, sf *ScriptFile) {
	// A read-only codec probe can populate the script cache before the
	// first GO. Apply YSVR defaults at first VM entry, not first decode.
	v.applyScriptLocalsIfAbsent(scriptID)
	v.prepareCommercialDeclarations(scriptID, sf)
	sf.runtimePrepared = true
}

func (v *Vm) jumpTo(st *ExecState, scriptID, pc uint32, baseA byte, kind JumpKind, fromPC uint32) diag.Diag {
	sf, d := v.ensureScript(scriptID)
	if d.Code != "" {
		return d
	}
	// Validate before changing the cursor; an invalid GO target used to be
	// mistaken for a normal end of script on the next fetch.
	if uint64(pc) >= uint64(sf.GroupCount()) {
		return diag.WithDetail(diag.Fatal(diag.CodeLabel, diag.BoundaryScript),
			"跳转目标 s%d pc%d 超出脚本 %d 组", scriptID, pc, sf.GroupCount())
	}
	v.emitJump(st.ScriptID, fromPC, scriptID, pc, kind)
	st.ScriptID = scriptID
	st.PC = pc
	st.BaseA = baseA
	return diag.Diag{}
}

// --- 控制流 ---

func (v *Vm) opGosub(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript), "GOSUB 至少需要 # 标签窗口")
	}
	label, d := v.labelFromWindow(st, cmd, 0)
	if d.Code != "" {
		return StepYield, d
	}
	// StepCommand has already advanced st.PC before dispatching GOSUB.
	frame := NewGosubFrame(st.ScriptID, st.PC, st.BaseA)
	var argOrdinal uint32
	for i := 1; i < len(cmd.Windows); i++ {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		// 参数序号是窗口的 **kind**（Rust `w.rec.kind`），不是 `slot`。
		// slot 的 u16 是「求值 subtype + 复合算子」（低字节 subtype，高字节
		// 1/2 表示 +=/-=），拿它当参数下标会把 `es.S.GO("ES.FIRST")` 这类
		// 实参塞进错误的参数槽 —— 表现为系统初始化任务永远不收第一个场景，
		// 画面停在黑屏 idle 循环。
		n, _ := v.paramPlan(int(cmd.Opcode), uint16(w.Rec.Kind))
		idx := n - 1
		if idx < 0 || idx >= 16 {
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
				"GOSUB 参数编号 %d 越界", n)
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		value, d := v.callArgument(st, w, name)
		if d.Code != "" {
			return StepYield, d
		}
		if v.translation != nil {
			value = v.translation.TranslateCallArg(st.ScriptID, cmd.PC, argOrdinal, value)
		}
		argOrdinal++
		frame.args.put(idx, name, value)
	}
	if len(st.Frames) > GOSUBMaxCalls {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeNesting, diag.BoundaryScript),
			"GOSUB 嵌套 %d 超过上限 %d", len(st.Frames)-1, GOSUBMaxCalls)
	}
	frame.IfDepth = len(st.IfStack)
	frame.LoopDepth = len(st.Loops)
	st.Frames = append(st.Frames, frame)
	return StepContinue, v.jumpTo(st, uint32(label.ScriptID), label.PC, label.BaseA, JumpGosub, cmd.PC)
}

func (v *Vm) opReturn(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(st.Frames) <= 1 {
		return StepFinish, diag.Diag{}
	}
	var ret callParameters
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		// 同 GOSUB：参数序号 = 窗口 kind（Rust `w.rec.kind`）。
		n, _ := v.paramPlan(int(cmd.Opcode), uint16(w.Rec.Kind))
		idx := n - 1
		if idx < 0 || idx >= 16 {
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
				"RETURN 参数编号 %d 越界", n)
		}
		value, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		ret.put(idx, argNameOf(cmd.ParamNames, int(w.Rec.Kind)), value)
	}
	frame := st.Frames[len(st.Frames)-1]
	st.Frames = st.Frames[:len(st.Frames)-1]
	if len(st.IfStack) > frame.IfDepth {
		st.IfStack = st.IfStack[:frame.IfDepth]
	}
	if len(st.Loops) > frame.LoopDepth {
		st.Loops = st.Loops[:frame.LoopDepth]
	}
	if len(st.Frames) > 0 {
		st.Frames[len(st.Frames)-1].returns = ret
	}
	return StepContinue, v.jumpTo(st, frame.ReturnScript, frame.ReturnPC, frame.BaseA, JumpReturn, cmd.PC)
}

func (v *Vm) opGo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	label, d := v.labelFromWindowOpt(st, cmd, 0, true)
	if d.Code != "" {
		return StepYield, d
	}
	if label == nil {
		return StepContinue, diag.Diag{}
	}
	return StepContinue, v.jumpTo(st, uint32(label.ScriptID), label.PC, label.BaseA, JumpGo, cmd.PC)
}

// evalCondition 是条件窗口求值（IF/ELSE 共用策略）：可恢复失败按「假」处理。
func (v *Vm) evalCondition(st *ExecState, w *CmdWindow) (bool, diag.Diag) {
	val, d := v.evalWindow(st, w)
	if d.Code != "" {
		if d.Severity == diag.SeverityFatal {
			return false, d
		}
		v.emitDiag(d)
		return false, diag.Diag{}
	}
	t, d := val.Truthy()
	if d.Code != "" {
		if d.Severity == diag.SeverityFatal {
			return false, d
		}
		v.emitDiag(d)
		return false, diag.Diag{}
	}
	return t, diag.Diag{}
}

func (v *Vm) opIf(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) < 3 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"IF 需要 3 个窗口（条件/ELSE 目标/出口）")
	}
	if len(st.IfStack) >= nestLimit {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeNesting, diag.BoundaryScript),
			"IF 嵌套 %d 超过上限 %d", len(st.IfStack), nestLimit)
	}
	endPC := cmd.Windows[2].Rec.Length
	st.IfStack = append(st.IfStack, IfFrame{EntryPC: cmd.PC, EndPC: endPC, BaseA: st.BaseA, LoopDepth: len(st.Loops)})
	truthy, d := v.evalCondition(st, &cmd.Windows[0])
	if d.Code != "" {
		return StepYield, d
	}
	if truthy {
		return StepContinue, diag.Diag{}
	}
	elsePC := cmd.Windows[1].Rec.Length
	to := elsePC
	if to == 0 {
		to = endPC
	}
	if to == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"IF 假分支目标为 0（ELSE 目标与出口都未给）")
	}
	v.emitJump(st.ScriptID, cmd.PC, st.ScriptID, to, JumpIfFalse)
	st.PC = to
	return StepContinue, diag.Diag{}
}

func (v *Vm) opElse(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) == 0 {
		return StepContinue, diag.Diag{}
	}
	if len(cmd.Windows) < 3 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"ELSE 的窗口数既不是 0 也不是 3")
	}
	if len(st.IfStack) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript), "ELSE 无配对 IF")
	}
	top := st.IfStack[len(st.IfStack)-1]
	truthy := true
	if len(cmd.Windows[0].Payload) > 0 {
		var d diag.Diag
		truthy, d = v.evalCondition(st, &cmd.Windows[0])
		if d.Code != "" {
			return StepYield, d
		}
	}
	if truthy {
		return StepContinue, diag.Diag{}
	}
	next := cmd.Windows[1].Rec.Length
	to := next
	if to == 0 {
		to = top.EndPC
	}
	v.emitJump(st.ScriptID, cmd.PC, st.ScriptID, to, JumpElse)
	st.PC = to
	return StepContinue, diag.Diag{}
}

func (v *Vm) opIfblend(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(st.IfStack) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript), "IFBLEND 无配对 IF")
	}
	top := st.IfStack[len(st.IfStack)-1]
	v.emitJump(st.ScriptID, cmd.PC, st.ScriptID, top.EndPC, JumpElse)
	st.PC = top.EndPC
	return StepContinue, diag.Diag{}
}

func (v *Vm) opIfend(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(st.IfStack) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"IFEND 无配对 IF（s%d pc=%d）", st.ScriptID, cmd.PC)
	}
	st.IfStack = st.IfStack[:len(st.IfStack)-1]
	return StepContinue, diag.Diag{}
}

func (v *Vm) levelParam(st *ExecState, cmd *Cmd) (int, diag.Diag) {
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return 0, d
		}
		n, ok := val.AsInt()
		if !ok {
			return 1, diag.Diag{}
		}
		// Negative levels mean no unwind; converting a very large level
		// must also not wrap into a valid one on a 32-bit host.
		n = max(n, 0)
		if n > int64(nestLimit) {
			return nestLimit + 1, diag.Diag{}
		}
		return int(n), diag.Diag{}
	}
	return 1, diag.Diag{}
}

func (v *Vm) opIfbreak(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	lv, d := v.levelParam(st, cmd)
	if d.Code != "" {
		return StepYield, d
	}
	return v.ifBreakTo(st, cmd, lv, false)
}

func (v *Vm) opIfcontinue(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	lv, d := v.levelParam(st, cmd)
	if d.Code != "" {
		return StepYield, d
	}
	return v.ifBreakTo(st, cmd, lv, true)
}

func (v *Vm) ifBreakTo(st *ExecState, cmd *Cmd, lv int, cont bool) (StepOutcome, diag.Diag) {
	if lv == 0 {
		return StepContinue, diag.Diag{}
	}
	if len(st.IfStack) < lv {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"IFBREAK/IFCONTINUE 层级 %d 越界（IF 深度 %d）", lv, len(st.IfStack))
	}
	keep := len(st.IfStack) - lv
	target := st.IfStack[keep]
	to := target.EndPC
	if cont {
		to = target.EntryPC
		st.IfStack = st.IfStack[:keep]
	} else {
		st.IfStack = st.IfStack[:keep+1]
	}
	st.BaseA = target.BaseA
	kind := JumpIfBreak
	if cont {
		kind = JumpIfContinue
	}
	v.emitJump(st.ScriptID, cmd.PC, st.ScriptID, to, kind)
	st.PC = to
	return StepContinue, diag.Diag{}
}

func (v *Vm) opLoop(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) < 2 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"LOOP 需要 2 个窗口（SET/LOOPEND 目标）")
	}
	if len(st.Loops) >= nestLimit {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeNesting, diag.BoundaryScript),
			"LOOP 嵌套 %d 超过上限 %d", len(st.Loops), nestLimit)
	}
	limit := int64(-1)
	if len(cmd.Windows[0].Payload) > 0 {
		n, d := v.evalWindowInt(st, &cmd.Windows[0])
		if d.Code != "" {
			return StepYield, d
		}
		limit = n
	}
	endPC := cmd.Windows[1].Rec.Length
	st.Loops = append(st.Loops, LoopFrame{
		BodyPC: cmd.PC + 1, EndPC: endPC, Limit: limit, Counter: 1,
		IfDepth: len(st.IfStack), BaseA: st.BaseA,
	})
	if limit == 0 {
		st.PC = endPC
	}
	return StepContinue, diag.Diag{}
}

func (v *Vm) opLoopend(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(st.Loops) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"LOOPEND 无配对 LOOP（s%d pc=%d）", st.ScriptID, cmd.PC)
	}
	top := st.Loops[len(st.Loops)-1]
	counter := top.Counter + 1
	continueLoop := top.Limit < 0 || counter <= top.Limit
	if continueLoop {
		st.Loops[len(st.Loops)-1].Counter = counter
		st.BaseA = top.BaseA
		v.emitJump(st.ScriptID, cmd.PC, st.ScriptID, top.BodyPC, JumpLoopBack)
		st.PC = top.BodyPC
	} else {
		st.Loops = st.Loops[:len(st.Loops)-1]
	}
	return StepContinue, diag.Diag{}
}

func (v *Vm) opLoopbreak(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	lv, d := v.levelParam(st, cmd)
	if d.Code != "" {
		return StepYield, d
	}
	return v.loopJump(st, cmd, lv, false)
}

func (v *Vm) opLoopcontinue(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	lv, d := v.levelParam(st, cmd)
	if d.Code != "" {
		return StepYield, d
	}
	return v.loopJump(st, cmd, lv, true)
}

func (v *Vm) loopJump(st *ExecState, cmd *Cmd, lv int, cont bool) (StepOutcome, diag.Diag) {
	if lv == 0 {
		return StepContinue, diag.Diag{}
	}
	if len(st.Loops) < lv {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"LOOPBREAK/LOOPCONTINUE 层级 %d 越界（LOOP 深度 %d）", lv, len(st.Loops))
	}
	keep := len(st.Loops) - lv
	target := st.Loops[keep]
	st.Loops = st.Loops[:keep+1]
	if !cont {
		st.Loops[len(st.Loops)-1].Limit = 0
		st.Loops[len(st.Loops)-1].Counter = 0
	}
	if len(st.IfStack) > target.IfDepth {
		st.IfStack = st.IfStack[:target.IfDepth]
	}
	st.BaseA = target.BaseA
	kind := JumpLoopBreak
	if cont {
		kind = JumpLoopContinue
	}
	v.emitJump(st.ScriptID, cmd.PC, st.ScriptID, target.EndPC, kind)
	st.PC = target.EndPC
	return StepContinue, diag.Diag{}
}

func (v *Vm) opWait(st *ExecState, task *TaskNode, cmd *Cmd) (StepOutcome, diag.Diag) {
	var frames *uint32
	var timeMS *uint32
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		n, ok := val.AsInt()
		if !ok {
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"WAIT 参数必须是整数, 得到 %s", val.TypeName())
		}
		switch w.Rec.Kind {
		case 0:
			u := uint32(n)
			if n < 0 {
				u = 0
			}
			frames = &u
		case 1:
			u := uint32(n)
			if n < 0 {
				u = 0
			}
			timeMS = &u
		default:
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
				"WAIT 未声明参数序号 %d（工程 ysc 只有 FRAME/TIME）", w.Rec.Kind)
		}
	}
	if frames == nil && timeMS == nil {
		// 裸 WAIT[]：一帧休憩（手册 basic/task.html）。
		one := uint32(1)
		task.WaitFrames = 1
		v.emit(&VmEvent{Kind: EventWait, Frame: v.frame, TaskID: string(task.ID), Frames: &one})
		return StepYield, diag.Diag{}
	}
	// 与参考 `op_wait`(yu-rt/src/vm/handlers/control.rs:557-558)同序：
	// FRAME 无条件写入（缺省 0），TIME 期限也**无条件重建**。
	//
	// 旧实现只在 TIME 在场时赋 DeadlineMS，于是「先 WAIT[TIME=…]、再
	// WAIT[FRAME=n]」会残留上一轮的绝对期限：本任务仍受旧时钟门控，
	// FRAME 到期后还要白等到旧 deadline（表现为莫名的额外停顿）。
	// 参考是 `task.deadline_ms = time.map(|now + ms|)`，time 缺席即 None。
	task.WaitFrames = 0
	if frames != nil {
		task.WaitFrames = *frames
	}
	task.DeadlineMS = nil
	if timeMS != nil {
		deadline := v.NowMS() + *timeMS
		task.DeadlineMS = &deadline
	}
	v.emit(&VmEvent{Kind: EventWait, Frame: v.frame, TaskID: string(task.ID), Frames: frames, TimeMS: timeMS})
	return StepYield, diag.Diag{}
}

func (v *Vm) opFps(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	fps := v.fps
	skip := v.skip
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		n, _ := val.AsInt()
		switch w.Rec.Kind {
		case 0:
			if n < 1 || n > 256 {
				return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
					"FPS[SET=%d] 超出手册范围 1..256", n)
			}
			fps = uint32(n)
		case 1:
			skip = n != 0
		default:
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
				"FPS 未声明参数序号 %d", w.Rec.Kind)
		}
	}
	v.fps = fps
	v.skip = skip
	v.emit(&VmEvent{Kind: EventFps, Frame: v.frame, FPS: fps, Skip: skip})
	return StepContinue, diag.Diag{}
}

func (v *Vm) opEnd(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	restart := false
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		if w.Rec.Kind == 0 {
			// 官方 mov [0x80152c], al ⇒ 只保留低 8 位。
			restart = (val.Int & 0xFF) != 0
		}
	}
	v.restart = restart
	// 重启位必须进任务报告/StepExitProgram 载荷：宿主用 ProgramExit.Restart
	// 决定是重新启动进程还是彻底退出。
	v.programRestart = restart
	v.emit(&VmEvent{Kind: EventEnd, Frame: v.frame, Restart: restart})
	return StepExitProgram, diag.Diag{}
}

// --- 变量 ---

// opLet 实现 LET（手册 variable/let.html；引擎 §3.17 opcode 54 + §3.10）。
//
// 写入经**左值写入器**（WriteLValue）：系统变量目标先走系统变量写入，
// 未取证族报 Unimplemented（可恢复，不杀任务），而不是当成普通变量写坏。
// 复合赋值码在窗口 slot 高字节（语料实测 0..8）：0 直接写、1..8 复合算子。
func (v *Vm) opLet(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) != 2 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"LET 窗口数 %d != 2", len(cmd.Windows))
	}
	lval, d := v.evalLvalueWindow(st, &cmd.Windows[0])
	if d.Code != "" {
		return StepYield, d
	}
	if lval.Var.Space == SpaceOther {
		// 未知前缀先归一化；写到未知空间的语义未取证（DIV-RT-017）。
		lval.Var = v.canonicalVar(lval.Var)
		if lval.Var.Space == SpaceOther {
			return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeExprUnsupported, diag.BoundaryScript),
				"写入未取证变量空间 %s;本次写入被忽略", lval.Var.Display())
		}
	}
	lval.Var = v.canonicalVar(lval.Var)
	rhs, d := v.evalWindow(st, &cmd.Windows[1])
	if d.Code != "" {
		return StepYield, d
	}
	code := byte(cmd.Windows[0].Rec.Slot >> 8)
	if code == 0 {
		if d := v.WriteLValueOwned(lval, rhs); d.Code != "" {
			return StepYield, d
		}
		return StepContinue, diag.Diag{}
	}
	cur, d := v.ReadLValue(lval)
	if d.Code != "" {
		return StepYield, d
	}
	value, d := compound(code, cur, rhs)
	if d.Code != "" {
		return StepYield, d
	}
	if d := v.WriteLValue(lval, value); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// compound 计算复合赋值码（语料实测 0..8；LET 窗口 slot 高字节）。
func compound(code byte, cur, rhs Value) (Value, diag.Diag) {
	switch code {
	case 0:
		return rhs, diag.Diag{}
	case 1:
		return cur.Add(rhs)
	case 2:
		return cur.Sub(rhs)
	case 3:
		return cur.Mul(rhs)
	case 4:
		return cur.Div(rhs)
	case 5:
		return cur.Rem(rhs)
	case 6:
		return cur.BitAnd(rhs)
	case 7:
		return cur.BitOr(rhs)
	case 8:
		return cur.BitXor(rhs)
	default:
		return Value{}, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
			"LET 复合赋值码 %d 超出语料观测范围 0..8", code)
	}
}

// opDeclare 实现 INT/FLT/STR 声明（手册 variable/*.html）。
//
// 声明窗口 = 变量引用（数组时末条 0x29 前是各维长度）；**初始值窗口 =
// 第一条非空载荷**（`window[1]` 非空时它就是初值，不是维度）。dims 来自
// 引用里写的下标。同型同维复用已有槽存储（ResetDeclared），循环里反复声明
// 同一变量时不再每轮重建两个 Vec。
func (v *Vm) opDeclare(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript), "声明命令缺少窗口")
	}
	var ty ElemType
	switch cmd.Name {
	case "INT", "S_INT":
		ty = ElemInt
	case "FLT", "S_FLT":
		ty = ElemFloat
	default:
		ty = ElemStr
	}
	lval, d := v.evalLvalueWindow(st, &cmd.Windows[0])
	if d.Code != "" {
		return StepYield, d
	}
	lval.Var = v.canonicalVar(lval.Var)
	dims := make([]int, len(lval.Indices))
	for i, n := range lval.Indices {
		if n < 0 {
			n = 0
		}
		dims[i] = int(n)
	}
	// 初值：第二条非空窗口（官方 ycd：`INT[LET][初値]`；初值可能是表达式）。
	init := ty.DefaultValue()
	if len(cmd.Windows) > 1 && len(cmd.Windows[1].Payload) > 0 {
		val, d := v.evalWindow(st, &cmd.Windows[1])
		if d.Code != "" {
			return StepYield, d
		}
		init = val
	}
	v.store.ResetDeclared(lval.Var, ty, dims, init)
	return StepContinue, diag.Diag{}
}

// mathChain 是官方判定链的原序(与槽位序不同)——首个在场的旗标生效。
//
// 为什么必须按这个顺序而不是"参数表顺序":各函数在 ysc 表里的槽号是版本相关
// 的,但官方处理体的判定链写死为 4,7,10,5,8,6,9,13,...;脚本依赖这个优先级
// (同时给两个函数时取链上靠前者)。用槽位序会在多旗标时选错函数。
var mathChain = []int{4, 7, 10, 5, 8, 6, 9, 13, 11, 12, 14, 15, 16, 17, 18, 19, 20, 21}

func (v *Vm) opMath(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	// MATH[SET/SET2/SETSTR/函数旗标... LET]
	//
	// LET 目标保留下标:`MATH[... LET=@A(i)]` 写 A[i]。丢下标会让
	// LOOP 里几十次写全落在 [0](语料 es_First.yst:145 用 POW 填 2 的幂表)。
	var target *LValue
	var setRaw Value
	var set, set2 float64
	var setStr []byte
	hasSet := false
	present := map[int]bool{}

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		slot := int(w.Rec.Kind)
		switch slot {
		case 0: // LET
			lval, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lval.Var = v.canonicalVar(lval.Var)
			target = &lval
		case 1: // SET
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			f, _ := val.AsFloat()
			setRaw, set, hasSet = val, f, true
		case 2: // SET2
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			f2, _ := val.AsFloat()
			set2 = f2
		case 3: // SETSTR:HASH 的字符串输入
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if val.Kind == ValueStr {
				setStr = val.Str
			}
		default:
			// 旗标按**在场**记(不按值):官方判定链测的是窗口是否出现,
			// 按值判断会让 `MATH[ABS=0 ...]` 这类调用被静默丢参。
			if _, d := v.evalWindow(st, w); d.Code != "" {
				return StepYield, d
			}
			present[slot] = true
		}
	}
	if target == nil {
		return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript), "MATH 缺 LET")
	}

	slot := -1
	for _, s := range mathChain {
		if present[s] {
			slot = s
			break
		}
	}
	if slot < 0 {
		// 无函数旗标:官方判定链全部落空，行为未取证。内核缺省 = 写出 SET 的
		// 浮点值（set 缺省 0），不另造语义。
		if d := v.store.WriteOwned(target.Var, target.Indices, FloatValue(set)); d.Code != "" {
			return StepYield, d
		}
		return StepContinue, diag.Diag{}
	}
	fname := argNameOf(cmd.ParamNames, slot)
	out, ok := v.mathApply(fname, set, set2, setRaw, hasSet, setStr)
	if !ok {
		// 官方处理体对未声明的函数参数走到默认分支 `rt.cmd.slot` Fatal
		// (0x455540 之前的形状检查)。这里同样 Fatal，不静默吞掉。
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
			"MATH 未声明参数 `%s`", fname)
	}
	if d := v.store.WriteOwned(target.Var, target.Indices, out); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// mathApply 计算一个 MATH 函数。返回 ok=false 表示该函数名未取证。
//
// 结果类型有硬规则:ABS(整数入)/RND/HASH 走**整数写**,其余走浮点写
// (官方两条出口 0x455540 / 0x4555e4)。混用会让脚本读到错误类型的变量。
func (v *Vm) mathApply(name string, set, set2 float64, raw Value, hasSet bool, setStr []byte) (Value, bool) {
	switch name {
	case "SIN":
		return FloatValue(math.Sin(set)), true
	case "ASIN":
		return FloatValue(math.Asin(set)), true
	case "SINH":
		return FloatValue(math.Sinh(set)), true
	case "COS":
		return FloatValue(math.Cos(set)), true
	case "ACOS":
		return FloatValue(math.Acos(set)), true
	case "COSH":
		return FloatValue(math.Cosh(set)), true
	case "TAN":
		return FloatValue(math.Tan(set)), true
	case "ATAN":
		return FloatValue(math.Atan(set)), true
	case "ATAN2":
		return FloatValue(math.Atan2(set, set2)), true
	case "TANH":
		return FloatValue(math.Tanh(set)), true
	case "SQRT":
		return FloatValue(math.Sqrt(set)), true
	case "EXP":
		return FloatValue(math.Exp(set)), true
	case "LOG":
		return FloatValue(math.Log(set)), true
	case "LOG10":
		return FloatValue(math.Log10(set)), true
	case "POW":
		return FloatValue(math.Pow(set, set2)), true
	case "ABS":
		// SET 类型为整数 ⇒ 整数取绝对值 + 整数写;否则浮点 fabs。
		if hasSet && raw.Kind == ValueInt {
			n := raw.Int
			if n < 0 {
				n = -n
			}
			return IntValue(n), true
		}
		return FloatValue(math.Abs(set)), true
	case "RND":
		// SET/SET2 取 64 位整数,反向时交换;r = rand32 % (max-min+1);结果 min+r。
		// span 用 int128 等价的溢出安全写法：lo/hi 取到极值时 `hi-lo+1` 在
		// int64 会回绕成负数（参考实现用 i128）；这里用 uint64 域计算模数，
		// 极端跨度按"整个 64 位域"处理。
		a, b := int64(set), int64(set2)
		lo, hi := a, b
		if lo > hi {
			lo, hi = hi, lo
		}
		var span uint64
		if hi >= lo {
			// hi - lo + 1 在 int64 可能溢出；用 uint64 逐项差算。
			span = uint64(hi) - uint64(lo) + 1
		}
		if span == 0 {
			return IntValue(0), true
		}
		r := uint64(v.rng.Next())
		// r%span 是 [0,span) 的偏移；lo + 偏移 用 int64 加（偏移 < span 恒不溢出）。
		return IntValue(lo + int64(r%span)), true
	case "HASH":
		// HASH 对序号 3 的字符串求 CRC-32(旁线 §3.20)。
		return IntValue(int64(crc32Checksum(setStr))), true
	}
	return Value{}, false
}

// crc32Checksum 是标准 IEEE CRC-32(HASH 与 YSTB 密钥校验同族)。
func crc32Checksum(data []byte) uint32 {
	crc := ^uint32(0)
	for _, b := range data {
		crc ^= uint32(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xEDB88320
			} else {
				crc >>= 1
			}
		}
	}
	return ^crc
}

// --- 任务 ---

// familyIndexOf 返回 `TINT`/`TINT2`… 的后缀序号（无后缀 = 0）；
// 非本族返回 -1。与 `_TINT(1..)` 的 n-1 同口径。
func familyIndexOf(name, prefix string) int {
	rest := strings.TrimPrefix(name, prefix)
	if rest == "" {
		return 0
	}
	n := 0
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return -1
		}
		n = n*10 + int(rest[i]-'0')
		if n > 64 {
			return -1
		}
	}
	return n
}

// opTask 实现 TASK（手册 control/task.html）。
//
// **无 ID = 执行者自身**（手册：タスクＩＤを指定しなかった場合、この命令を
// 実行した自身のタスクが対象）。E/A 只在参数**存在**时写任务记录（引擎
// 0x450bb1/0x450bbf 均为「标志非零才写」；缺省由任务构造器给 1），避免
// `TASK[ID=X Z=…]` 把已禁用的任务重新打开。
//
// SCRIPTPOS 是位置信息上覆盖（手册例 4），实为脚本位标装载；本移植解码后
// 应用到目标任务的执行位。RESTART 只请求"本 vsync 再跑一逻辑帧"。
func (v *Vm) opTask(st *ExecState, task *TaskNode, cmd *Cmd) (StepOutcome, diag.Diag) {
	var id *TaskID
	enabled, active := true, true
	enabledParam, activeParam := false, false
	priority := int64(1)
	var label *Label
	var tints [16]int64
	var tflts [16]float64
	tstrs := [16][]byte{}
	var scriptPosBlob []byte
	requestRestart := false

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		pname := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch {
		case pname == "ID":
			if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
				tid := TaskID(string(val.Str))
				id = &tid
			}
		case pname == "E":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, ok := val.AsInt()
			if !ok {
				n = 1
			}
			enabled = n != 0
			enabledParam = true
		case pname == "A":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, ok := val.AsInt()
			if !ok {
				n = 1
			}
			active = n != 0
			activeParam = true
		case pname == "Z":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, _ := val.AsInt()
			priority = n
		case pname == "SCRIPTPOS":
			if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
				scriptPosBlob = append([]byte(nil), val.Str...)
			}
		case pname == "#" || pname == "":
			if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
				lb := v.tables.Boot.Labels.GetBytes(val.Str)
				if lb == nil {
					return StepYield, diag.WithDetail(diag.Fatal(diag.CodeLabel, diag.BoundaryScript),
						"TASK 入口标签不存在:%q", format.DecodeText(val.Str))
				}
				label = lb
			}
		case strings.HasPrefix(pname, "TINT"):
			if idx := familyIndexOf(pname, "TINT"); idx >= 0 && idx < 16 {
				val, d := v.evalWindow(st, w)
				if d.Code != "" {
					return StepYield, d
				}
				n, _ := val.AsInt()
				tints[idx] = n
			}
		case strings.HasPrefix(pname, "TFLT"):
			if idx := familyIndexOf(pname, "TFLT"); idx >= 0 && idx < 16 {
				val, d := v.evalWindow(st, w)
				if d.Code != "" {
					return StepYield, d
				}
				f, _ := val.AsFloat()
				tflts[idx] = f
			}
		case strings.HasPrefix(pname, "TSTR"):
			if idx := familyIndexOf(pname, "TSTR"); idx >= 0 && idx < 16 {
				if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
					tstrs[idx] = append([]byte(nil), val.Str...)
				}
			}
		case pname == "RESTART":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if n, _ := val.AsInt(); n != 0 {
				requestRestart = true
			}
		case pname == "TEXTPOS":
			// 0.495 TASK 处理体没有该槽分支：参数照常求值后丢弃。
			if _, d := v.evalWindow(st, w); d.Code != "" {
				return StepYield, d
			}
		default:
			return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"TASK 参数 `%s`(槽 %d)未实现(0.495 处理体无该槽分支)", pname, w.Rec.Kind)
		}
	}
	if id == nil {
		self := task.ID
		id = &self
	}
	targetID := *id
	// 标签窗口也可能以 M 形载荷直接给出（按名查表）。
	if label == nil {
		for i := range cmd.Windows {
			w := &cmd.Windows[i]
			if len(w.Payload) == 0 || w.Payload[0] != 'M' {
				continue
			}
			if lb, d := v.labelFromWindow(st, cmd, i); d.Code == "" {
				l := lb
				label = &l
				break
			}
		}
	}
	// SCRIPTPOS 解码（旧 8 字节 blob 走兼容路径；新/官方串走线格式解码）。
	var decoded *ScriptPos
	var decodedSID *uint32
	if len(scriptPosBlob) > 0 {
		sp, sid, d := v.decodeScriptPosCompat(scriptPosBlob)
		if d.Code != "" {
			return StepYield, d
		}
		decoded, decodedSID = sp, sid
	}
	if label != nil {
		seed := TaskSeed{
			ID: targetID, ScriptID: uint32(label.ScriptID), PC: label.PC,
			Enabled: enabled, Active: active, Priority: priority,
		}
		fresh := NewExecState(seed.ScriptID, seed.PC)
		fresh.TaskInts = tints
		fresh.TaskFloats = tflts
		fresh.TaskStrs = tstrs
		if targetID == task.ID {
			// 目标 = 自身：引擎直接写当前任务记录的 pc/脚本号，不是另建一条
			// 执行流（块/循环/调用栈随新入口重置）。TEXTLINE/NEXTVOICE 保留
			// （引擎复用任务记录，只写 +0x20/+0x3c 与 T*、E/A、SCRIPTPOS）。
			fresh.TextLine = st.TextLine
			fresh.NextVoice = st.NextVoice
			if decoded != nil {
				v.applyDecodedScriptPos(fresh, decoded, *decodedSID)
			}
			*st = *fresh
			v.execSlot = st
		} else {
			// 同 ID 重配置 = 换入口（复用任务记录并重载脚本表）。
			if old, ok := v.exec[targetID]; ok {
				fresh.TextLine = old.TextLine
				fresh.NextVoice = old.NextVoice
			}
			if decoded != nil {
				v.applyDecodedScriptPos(fresh, decoded, *decodedSID)
			}
			v.exec[targetID] = fresh
		}
		v.effects = append(v.effects, Effect{Kind: EffectSpawnTask, Seed: seed})
		v.effects = append(v.effects, Effect{Kind: EffectRequestExtraFrame})
		v.emit(&VmEvent{Kind: EventTaskSpawn, Frame: v.frame, TaskID: string(seed.ID),
			ScriptID: seed.ScriptID, PC: seed.PC, Enabled: enabled, Main: false})
	} else {
		// SCRIPTPOS 无 # 形态（手册例 4：对既有任务做「位置ロード」）。
		if decoded != nil {
			if targetID == task.ID {
				v.applyDecodedScriptPos(st, decoded, *decodedSID)
			} else if targetSt, ok := v.exec[targetID]; ok {
				v.applyDecodedScriptPos(targetSt, decoded, *decodedSID)
			} else if v.taskExists(targetID) {
				// 目标任务还没有执行位：按解码出的入口新建，再落完整状态。
				fresh := NewExecState(*decodedSID, decoded.PC)
				v.applyDecodedScriptPos(fresh, decoded, *decodedSID)
				v.exec[targetID] = fresh
			} else {
				return StepYield, diag.WithDetail(diag.Fatal(diag.CodeTask, diag.BoundaryScript),
					"TASK SCRIPTPOS: 目标任务 `%s` 不存在", targetID)
			}
		}
		// E/A 只写命令里**实际给出**的参数；否则 `TASK[ID=X Z=…]` 会重新打开
		// 已禁用的任务。
		if enabledParam {
			v.effects = append(v.effects, Effect{Kind: EffectSetEnabled, ID: targetID, Enable: enabled})
		}
		if activeParam {
			v.effects = append(v.effects, Effect{Kind: EffectSetActive, ID: targetID, Enable: active})
		}
	}
	if requestRestart {
		v.effects = append(v.effects, Effect{Kind: EffectRequestExtraFrame})
	}
	return StepContinue, diag.Diag{}
}

// taskExists 报告任务是否在链上（未结束）。
func (v *Vm) taskExists(id TaskID) bool {
	for i := range v.taskView {
		if v.taskView[i].ID == id && !v.taskView[i].Finished {
			return true
		}
	}
	return false
}

// decodeScriptPosCompat 解码 SCRIPTPOS：优先引擎线格式；旧内核 8 字节 blob
// 走兼容路径（`[script_id u32 LE][pc u32 LE]`，无三栈与 text_line）。
func (v *Vm) decodeScriptPosCompat(blob []byte) (*ScriptPos, *uint32, diag.Diag) {
	if sid, pc, ok := DecodeLegacyScriptPosBlob(blob); ok {
		if len(v.tables.Boot.Scripts.PathOf(uint16(sid))) == 0 {
			return nil, nil, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript),
				"SCRIPTPOS: 旧内核 blob 的脚本号 %d 不在 yst_list 清单", sid)
		}
		s := sid
		return &ScriptPos{PC: pc}, &s, diag.Diag{}
	}
	sp, _, err := DecodeScriptPos(blob, v.ScriptPosWire())
	if err != nil {
		return nil, nil, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript), "%v", err)
	}
	sid, d := v.ScriptIDByPath(sp.ScriptName)
	if d.Code != "" {
		return nil, nil, d
	}
	// 线格式的 pc 与三栈帧位是 **code 段字节偏移**：内核执行期只消费组下标，
	// 必须在唯一解码边界换算（DIV-RT-084）。V2 有 code 偏移表 ⇒ 换算；
	// V5 无表 ⇒ 原值透传。GOSUB 帧按该帧自己的 return_script 取映射。
	v.ScriptPosWireToGroups(sp, sid)
	s := sid
	return sp, &s, diag.Diag{}
}

// applyDecodedScriptPos 把解码出的执行位写进执行状态（不覆盖 next_voice）。
func (v *Vm) applyDecodedScriptPos(exec *ExecState, sp *ScriptPos, sid uint32) {
	ApplyScriptPos(exec, sp, sid)
}

func (v *Vm) opTaskend(st *ExecState, task *TaskNode, cmd *Cmd) (StepOutcome, diag.Diag) {
	id := task.ID
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		if w.Rec.Kind != 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		if val.Kind == ValueStr {
			id = TaskID(string(val.Str))
		}
	}
	if id == task.ID {
		// 自身：调度器 Finish 分支摘链（执行位随 Finish 路径丢弃）。
		return StepFinish, diag.Diag{}
	}
	v.effects = append(v.effects, Effect{Kind: EffectFinishTask, ID: id})
	return StepContinue, diag.Diag{}
}

// TaskinfoFacts 是 TASKINFO 所需的任务执行位标量投影。
type TaskinfoFacts struct {
	SID       uint32
	PC        uint32
	OriginSID uint32
	OriginPC  uint32
	TextLine  int64
	NextVoice int64
	IfNest    int64
	GosubNest int64
	LoopNest  int64
}

func (v *Vm) factsOf(exec *ExecState) TaskinfoFacts {
	if exec == nil {
		return TaskinfoFacts{}
	}
	f := TaskinfoFacts{
		SID: exec.ScriptID, PC: exec.PC,
		TextLine: exec.TextLine, NextVoice: exec.NextVoice,
		IfNest: int64(len(exec.IfStack)), GosubNest: int64(len(exec.Frames)) - 1,
		LoopNest: int64(len(exec.Loops)),
	}
	if f.GosubNest < 0 {
		f.GosubNest = 0
	}
	// 引擎 task+0x144[0]：第一层 GOSUB 的返回位（调用方脚本/调用点）。
	// 内核 frames[0] 是基帧，frames[1] 才是第一层 GOSUB。
	if len(exec.Frames) >= 2 {
		fr := exec.Frames[1]
		f.OriginSID, f.OriginPC = fr.ReturnScript, fr.ReturnPC
	} else {
		f.OriginSID, f.OriginPC = exec.ScriptID, exec.PC
	}
	return f
}

// taskinfoOrder 是引擎处理体的固定分派顺序（0.495 0x4523fc；不是窗口顺序）。
var taskinfoOrder = [16]string{
	"EXIST", "E", "A", "Z", "FILE", "FILE0", "LINE", "LINE0", "TEXTLINE",
	"NEXTVOICE", "IFNEST", "GOSUBNEST", "LOOPNEST", "FILENO", "FILENO0", "SCRIPTPOS",
}

// opTaskinfo 实现 TASKINFO（手册 control/taskinfo.html + 引擎 0x4523fc）。
//
// 全部 16 槽按**引擎固定顺序**取最靠前的一项（存在性短路，不看值）；
// ID 未命中时按 LET 目标类型写默认值（INT 0 / FLT 0.0 / STR 空串）。
func (v *Vm) opTaskinfo(st *ExecState, task *TaskNode, cmd *Cmd) (StepOutcome, diag.Diag) {
	var id *TaskID
	var target *LValue
	present := make(map[int]bool)
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		switch argNameOf(cmd.ParamNames, int(w.Rec.Kind)) {
		case "ID":
			if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
				tid := TaskID(string(val.Str))
				id = &tid
			}
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		default:
			// 与引擎参数序言一致：所有窗口都求值（未选中的查询也不跳过）。
			if _, d := v.evalWindow(st, w); d.Code != "" {
				return StepYield, d
			}
			present[int(w.Rec.Kind)] = true
		}
	}
	if id == nil {
		self := task.ID
		id = &self
	}
	targetID := *id
	// 引擎从任务链表取记录；泵期间读同步过来的投影，只需 E/A/Z 三个标量。
	var enabled, active bool
	var priority int64
	found := false
	for i := range v.taskView {
		if v.taskView[i].ID == targetID && !v.taskView[i].Finished {
			enabled, active, priority = v.taskView[i].Enabled, v.taskView[i].Active, v.taskView[i].Priority
			found = true
			break
		}
	}
	if !found {
		// 引擎 0x452918：ID 未命中 ⇒ 按 LET 目标类型写默认值，不去读当前状态。
		if target != nil {
			v.writeTaskinfoDefault(*target)
		}
		return StepContinue, diag.Diag{}
	}
	// 在场的槽号 → 参数名 → 顺序位置，取最靠前一项。
	best := -1
	for slot := range present {
		name := argNameOf(cmd.ParamNames, slot)
		for pos := range taskinfoOrder {
			if name == taskinfoOrder[pos] {
				if best < 0 || pos < best {
					best = pos
				}
				break
			}
		}
	}
	if best < 0 {
		// GOLABEL/GOSUBLABEL/TEXTPOS 与未知槽：0.495 处理体无分支，不写 LET。
		return StepContinue, diag.Diag{}
	}
	query := taskinfoOrder[best]
	var exec *ExecState
	if targetID == task.ID {
		exec = st
	} else {
		exec = v.exec[targetID]
	}
	facts := v.factsOf(exec)
	var value Value
	switch query {
	case "EXIST":
		value = IntValue(1)
	case "E":
		value = boolInt(enabled)
	case "A":
		value = boolInt(active)
	case "Z":
		value = IntValue(priority)
	case "FILE":
		value = StrValue(append([]byte(nil), v.tables.Boot.Scripts.PathOf(uint16(facts.SID))...))
	case "FILENO":
		value = IntValue(int64(facts.SID))
	case "LINE":
		value = IntValue(v.scriptLine(facts.SID, facts.PC))
	case "FILE0":
		value = StrValue(append([]byte(nil), v.tables.Boot.Scripts.PathOf(uint16(facts.OriginSID))...))
	case "FILENO0":
		value = IntValue(int64(facts.OriginSID))
	case "LINE0":
		value = IntValue(v.scriptLine(facts.OriginSID, facts.OriginPC))
	case "TEXTLINE":
		value = IntValue(facts.TextLine)
	case "NEXTVOICE":
		value = IntValue(facts.NextVoice)
	case "IFNEST":
		value = IntValue(facts.IfNest)
	case "GOSUBNEST":
		value = IntValue(facts.GosubNest)
	case "LOOPNEST":
		value = IntValue(facts.LoopNest)
	case "SCRIPTPOS":
		blob, d := v.EncodeScriptPosForTask(exec, facts.SID, facts.PC)
		if d.Code != "" {
			return StepYield, d
		}
		value = StrValue(blob)
	}
	if target != nil {
		if d := v.writeTaskinfoValue(*target, query, value); d.Code != "" {
			return StepYield, d
		}
		// 引擎 FILENO0 写完不返回，继续检查 SCRIPTPOS；两者同时存在时
		// SCRIPTPOS 二次写入覆盖（0x4525fa/0x4528fa）。
		if query == "FILENO0" && present[slotOfName(cmd.ParamNames, "SCRIPTPOS")] {
			blob, d := v.EncodeScriptPosForTask(exec, facts.SID, facts.PC)
			if d.Code != "" {
				return StepYield, d
			}
			if d := v.writeTaskinfoValue(*target, "SCRIPTPOS", StrValue(blob)); d.Code != "" {
				return StepYield, d
			}
		}
	}
	return StepContinue, diag.Diag{}
}

func slotOfName(names []string, want string) int {
	for i, n := range names {
		if n == want {
			return i
		}
	}
	return -1
}

// writeTaskinfoDefault 按 LET 目标当前类型写默认值（INT 0 / FLT 0.0 / STR 空）。
func (v *Vm) writeTaskinfoDefault(target LValue) {
	var v0 Value
	if slot := v.store.Slot(target.Var); slot != nil {
		switch slot.Ty {
		case ElemFloat:
			v0 = FloatValue(0)
		case ElemStr:
			v0 = StrValue(nil)
		default:
			v0 = IntValue(0)
		}
	} else {
		v0 = IntValue(0)
	}
	_ = v.WriteLValueOwned(target, v0)
}

// writeTaskinfoValue 是 TASKINFO 的 LET 类型闸门。
//
// 引擎写字符串走 0x43f0d8（目标必须 STR），写数值走 0x455540（目标必须
// INT/FLT）；类型不符时只留一条 Recoverable 诊断（按 query + 目标类型去重），
// 不把值硬转进异型变量。
func (v *Vm) writeTaskinfoValue(target LValue, query string, value Value) diag.Diag {
	slot := v.store.Slot(target.Var)
	if slot == nil {
		// 未声明 / 系统变量目标交给 WriteLValue 报挂号。
		return v.WriteLValueOwned(target, value)
	}
	ty := slot.Ty
	compatible := (value.Kind == ValueStr && ty == ElemStr) ||
		(value.Kind != ValueStr && (ty == ElemInt || ty == ElemFloat))
	if compatible {
		return v.WriteLValueOwned(target, value)
	}
	key := query + ":" + ty.String()
	if v.taskinfoTypeReported == nil {
		v.taskinfoTypeReported = map[string]bool{}
	}
	if !v.taskinfoTypeReported[key] {
		v.taskinfoTypeReported[key] = true
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarType, diag.BoundaryScript),
			"TASKINFO[%s] LET 目标类型 %s 与查询值类型不符;按引擎不写入", query, ty.String()))
	}
	return diag.Diag{}
}

// scriptLine 返回脚本号 + pc 的源码行（引擎 task+0x38[pc]）。
// pc 是「下一条命令」下标，查表用当前命令下标 pc-1。
func (v *Vm) scriptLine(sid, pc uint32) int64 {
	sf := v.tables.Script(sid)
	if sf == nil {
		return -1
	}
	if pc == 0 {
		pc = 1
	}
	if line, ok := sf.SourcePosition(int(pc - 1)); ok {
		return int64(line)
	}
	return -1
}

// opSysteminfo 实现 SYSTEMINFO（手册无页；语义来自引擎 v494 0x450478 逐槽反汇编）。
//   - SCRIPTFILE(0)：NO(1 基) → yst_list 里的源文件名（越界写空串）；
//   - SCRIPTNUM(1) ：脚本总数 = yst_list 条目数；
//   - TEXTNUM(2)   ：NO → 该脚本的文本数（越界写 0）；
//   - EMOTE(3)     ：E-mote 运行时标志（无可呈现的模型时返回 0）。
func (v *Vm) opSysteminfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var target *LValue
	var no *int64
	want := [4]bool{}
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		switch argNameOf(cmd.ParamNames, int(w.Rec.Kind)) {
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		case "NO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					nn := n
					no = &nn
				}
			}
		case "SCRIPTFILE":
			want[0] = evalFlag(v, st, w)
		case "SCRIPTNUM":
			want[1] = evalFlag(v, st, w)
		case "TEXTNUM":
			want[2] = evalFlag(v, st, w)
		case "EMOTE":
			want[3] = evalFlag(v, st, w)
		default:
			// 0.495 处理体对其它槽零读取：DIV-RT-011 手册缺页的事实保留在
			// 分支结构里；多出来的声明参数不求值、不写回。
		}
	}
	if target == nil {
		return StepContinue, diag.Diag{}
	}
	count := int64(len(v.tables.Boot.Scripts.Entries))
	var answers []Value
	if want[1] {
		answers = append(answers, IntValue(count))
	}
	if want[2] {
		n := int64(0)
		if no != nil && *no >= 1 && *no <= count {
			if tc, ok := v.tables.Boot.Scripts.TextCount(uint16(*no - 1)); ok {
				n = int64(tc)
			}
		}
		answers = append(answers, IntValue(n))
	}
	if want[0] {
		var name []byte
		if no != nil && *no >= 1 && *no <= count {
			name = append([]byte(nil), v.tables.Boot.Scripts.PathOf(uint16(*no-1))...)
		}
		answers = append(answers, StrValue(name))
	}
	if want[3] {
		var capability int64
		if host, ok := v.gfxHost.(interface{ EmoteCapability() int64 }); ok {
			capability = host.EmoteCapability()
		}
		answers = append(answers, IntValue(capability))
	}
	for _, val := range answers {
		if d := v.WriteLValueOwned(*target, val); d.Code != "" {
			return StepYield, d
		}
	}
	return StepContinue, diag.Diag{}
}

// evalFlag 求值一个查询旗标（非 0 = 请求该项）；空窗口 = false。
func evalFlag(v *Vm, st *ExecState, w *CmdWindow) bool {
	val, d := v.evalWindow(st, w)
	if d.Code != "" {
		return false
	}
	n, _ := val.AsInt()
	return n != 0
}

// opFileinfo 实现 FILEINFO（手册 file/fileinfo.html；引擎 0x44286c）。
//
// 只实现有证据的查询项：
//   - FOLDER(目录)：FindFirstFileA + FILE_ATTRIBUTE_DIRECTORY，只认散盘；
//     包内文件夹不可查（手册注明）。
//   - SIZE(文件)：FindFirstFileA → nFileSizeLow（32 位）；目录 = 0、
//     包内文件同样查不到大小（手册注明）。
//   - RELATION(关联 exe)：FindExecutableA；纯内核不做 OS 关联查询，
//     非 Windows 宿主恒空串（脚本判空走「无关联」分支）。
//   - EXIST(存在)：包内/散盘四种策略，缺它存档界面与启动恢复的
//     FILEINFO 闸恒 0。
//
// 写回只在查询旗标**在场**时发生（无查询项 / 无 LET / 无 FILE 时官方直接
// 返回 0，不写任何变量）。
func (v *Vm) opFileinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	names := cmd.ParamNames
	var file, folder, cgfile []byte
	exist, sizeFlag, relation := false, false, false
	var target *LValue
	var args []ArgValue
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(names, int(w.Rec.Kind))
		switch name {
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			varRef := lv.Var
			// 事件带上引用身份与当前值（写回仍走 writeTarget 做，读值只是事件事实）。
			if val, rd := v.ReadLValue(lv); rd.Code == "" {
				ref := varRef
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val, Ref: &ref})
			}
			target = &lv
		case "FILE", "FOLDER", "CGFILE":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				continue
			}
			if val.Kind == ValueStr {
				path := append([]byte{}, val.Str...)
				switch name {
				case "FILE":
					file = path
				case "FOLDER":
					folder = path
				case "CGFILE":
					cgfile = path
				}
			}
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		case "EXIST":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				continue
			}
			exist = truthyFloat(val)
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		case "SIZE":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				continue
			}
			sizeFlag = truthyFloat(val)
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		case "RELATION":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				continue
			}
			relation = truthyFloat(val)
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		default:
			if val, d := v.evalWindow(st, w); d.Code == "" {
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		}
	}
	// 事件流与实现前一致（File 域；宿主忽略 FILEINFO 本身）。
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "FILEINFO", Domain: DomainFile, Args: args})
	// CGFILE uses the image extension table. Keep FILE exact: applying this
	// search there would make the script mistake sheets for individual images.
	if exist && target != nil && cgfile != nil {
		return StepContinue, v.WriteLValueOwned(*target, IntValue(boolToInt(v.probeImageAsset(cgfile))))
	}
	if folder != nil {
		if target == nil {
			return StepContinue, diag.Diag{}
		}
		if exist {
			present := v.diskDirExists(folder)
			if d := v.WriteLValueOwned(*target, IntValue(boolToInt(present))); d.Code != "" {
				return StepYield, d
			}
			return StepContinue, diag.Diag{}
		}
		if sizeFlag {
			if d := v.WriteLValueOwned(*target, IntValue(0)); d.Code != "" {
				return StepYield, d
			}
			return StepContinue, diag.Diag{}
		}
		if relation {
			ty := ElemInt
			if slot := v.store.Slot(target.Var); slot != nil {
				ty = slot.Ty
			}
			if d := v.WriteLValueOwned(*target, ty.DefaultValue()); d.Code != "" {
				return StepYield, d
			}
		}
		return StepContinue, diag.Diag{}
	}
	if relation {
		if file == nil {
			v.emitDiag(diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"FILEINFO RELATION=1 缺 FILE(file/fileinfo.html 例 4)"))
			return StepContinue, diag.Diag{}
		}
		if target != nil {
			// 纯内核不做 OS 关联查询（无 win32 依赖）：非 Windows 宿主 = 空串。
			if d := v.WriteLValueOwned(*target, StrValue(nil)); d.Code != "" {
				return StepYield, d
			}
		}
		return StepContinue, diag.Diag{}
	}
	if sizeFlag {
		if file == nil {
			v.emitDiag(diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"FILEINFO SIZE=1 缺 FILE(file/fileinfo.html 例 3)"))
			return StepContinue, diag.Diag{}
		}
		len64 := v.resolveFileSize(file)
		if target != nil {
			if d := v.WriteLValueOwned(*target, IntValue(len64)); d.Code != "" {
				return StepYield, d
			}
		}
		return StepContinue, diag.Diag{}
	}
	if !exist || target == nil || file == nil {
		return StepContinue, diag.Diag{}
	}
	present := false
	if key, d := vfs.NewLookupKey(file, v.NameCodec()); d.Code == "" {
		present = v.src != nil && v.src.Exists(key)
	} else {
		v.emitDiag(d)
	}
	// 注意：这里**不做**图像扩展名探测。
	//
	// 引擎的 FILEINFO[EXIST] 是精确路径查询（参考实现 `src.exists(&key)`）。
	// 扩展名探测只发生在图形层加载资产时（CG[FILE]），不在存在性查询里。
	// 曾在这里按 `.png/.bmp/...` 补扩展名试过：带扩展名的探测命中后半成品
	// 的按钮图被当成"分离图存在"，脚本走进 split-image 分支并弹出
	// 「ON画像が存在しません」警告框，启动停在对话框上（表现为黑屏）。
	//
	// 「散盘」策略：路径以注入的 $_SAVE_PATH 为前缀 ⇒ save 根文件系统判存在。
	// 缺它则存档界面的槽存在判定与启动恢复的 FILEINFO 闸恒 0。
	if !present {
		present = v.saveRootExists(file)
	}
	if d := v.WriteLValueOwned(*target, IntValue(boolToInt(present))); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// hasFileExtension 报告路径最后一段是否带扩展名（'/' 或 '\' 之后含 '.'）。
//
// 只用于"该不该按图像扩展名探测"：带扩展名的名字已是完整文件名，
// 再拼 `.png` 会变成 `a.png.png`，与引擎行为相反。
func hasFileExtension(path []byte) bool {
	start := 0
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			start = i + 1
			break
		}
	}
	for i := start; i < len(path); i++ {
		if path[i] == '.' {
			return true
		}
	}
	return false
}

// probeImageAsset 按 yscfg 的探测序给无扩展名路径补扩展名查存在性。
//
// 探测序来自工程配置（A5：不内置顺序）；配置缺失时退回手册默认
// .png/.bmp/.jpg/.gif —— FILEINFO 是"存在性查询"，退回默认只会多命中
// 真实存在的图，不会把不存在的文件误判成存在。
func (v *Vm) probeImageAsset(base []byte) bool {
	if key, ok := v.assetKey(base); ok && v.src.Exists(key) {
		return true
	}
	if len(base) == 0 || hasFileExtension(base) {
		return false
	}
	order := ProbeOrderForVersion(v.tables.Boot.Config.ImageExtOrder, v.tables.Boot.Yscm.Version)
	if len(order) == 0 {
		order = DefaultProbeOrder()
	}
	order = AppendWebpFallback(order, hasFileExtension(base))
	for _, f := range order {
		ext, ok := f.Extension()
		if !ok || ext == "" {
			continue
		}
		name := make([]byte, 0, len(base)+len(ext))
		name = append(name, base...)
		name = append(name, ext...)
		if key, ok := v.assetKey(name); ok && v.src.Exists(key) {
			return true
		}
	}
	return false
}

func truthyFloat(val Value) bool {
	switch val.Kind {
	case ValueInt:
		return val.Int != 0
	case ValueFloat:
		return val.Float != 0
	}
	return false
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// --- 文本 ---

// opText 实现 TEXT（手册 text/text.html；引擎 0x453448）。
//
// 处理次序照引擎：
//  1. ID = 后续文本自动输出的目标文本层（text_layer_probe 命中后设置该层
//     表面尺寸，未命中报错并**跳过后续参数**、本帧让出）；
//  2. OUTPUTMODE = 输出模式字节（0=手动 / 非 0=自动）；
//  3. CLICKBUTTON/SKIPBUTTON 1..4（`0` 写哨兵 0x3ff）；
//  4. WAIT = 每字符等待毫秒；
//  5. CLICK=1：追加 'C'；**自动模式返回 -1（本帧让出）**、手动模式继续；
//  6. RETURN/PAGE/CLICKRETURN/CLICKPAGE 值必须恰为 1（否则不改）；
//  7. CLEAR=1：清空文本与标志；
//  8. AUTORETURN/AUTOPAGE/AUTOCLICK 原值保存。
func (v *Vm) opText(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	names := cmd.ParamNames
	vals := make([]*Value, len(cmd.Windows))
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		got := val
		vals[i] = &got
	}
	get := func(n string) *Value {
		slot := indexOfName(names, n)
		if slot < 0 {
			return nil
		}
		for i := range cmd.Windows {
			w := &cmd.Windows[i]
			if w.Rec.Length == 0 || int(w.Rec.Kind) != slot {
				continue
			}
			return vals[i]
		}
		return nil
	}
	intOf := func(val *Value) (int64, bool) {
		if val == nil {
			return 0, false
		}
		return val.AsInt()
	}
	// p0 ID：目标文本层（CP932 原始字节）。
	// 未命中：官方报错并返回 -1，**不更新** LayerID（保留旧层），同一命令后续
	// 参数全部跳过。
	if val := get("ID"); val != nil {
		id := append([]byte(nil), val.CastToStr().Str...)
		if v.textLayerProbe != nil {
			w, h, ok := v.textLayerProbe(id)
			if !ok {
				v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeTextLayer, diag.BoundaryScript),
					"TEXT[ID] 未命中已存在层 %q;官方报错并返回 -1(保留旧层,后续参数跳过)", string(id)))
				return StepYield, diag.Diag{}
			}
			if string(v.text.LayerID) != string(id) {
				// 只换目标层；旧层像素留在旧层。
				v.text.ResetSurfaceEpoch()
				v.text.LayerID = id
			}
			// 设定目标层表面尺寸，供折行使用。
			v.text.SetWindow(w, h)
		} else {
			v.text.LayerID = id
		}
	}
	// p1 OUTPUTMODE（引擎只存 AL）。
	if n, ok := intOf(get("OUTPUTMODE")); ok {
		v.text.SetOutputMode(n)
	}
	// p2..p9 CLICKBUTTON1..4 / SKIPBUTTON1..4。
	for i, name := range [4]string{"CLICKBUTTON", "CLICKBUTTON2", "CLICKBUTTON3", "CLICKBUTTON4"} {
		if n, ok := intOf(get(name)); ok {
			SetTextButton(&v.text.clickButtons[i], n)
		}
	}
	for i, name := range [4]string{"SKIPBUTTON", "SKIPBUTTON2", "SKIPBUTTON3", "SKIPBUTTON4"} {
		if n, ok := intOf(get(name)); ok {
			SetTextButton(&v.text.skipButtons[i], n)
		}
	}
	// p10 WAIT。
	if n, ok := intOf(get("WAIT")); ok {
		v.text.WaitMS = n
	}
	// p15 CLICK：先写 'C'；**自动模式本帧让出**（跳过其后控制项与 CLEAR）。
	if n, ok := intOf(get("CLICK")); ok && n == 1 {
		v.text.PushFlagSized(TextFlagClick)
		if v.text.OutputMode() != 0 {
			v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
				Name: "TEXT", Domain: DomainGraphics})
			return StepYield, diag.Diag{}
		}
	}
	// p11..p14 控制标志（值必须**恰为 1**；官方在追加前写宽/高表）。
	for _, pair := range [][2]any{
		{"RETURN", TextFlagReturn},
		{"PAGE", TextFlagPage},
		{"CLICKRETURN", TextFlagClickReturn},
		{"CLICKPAGE", TextFlagClickPage},
	} {
		fname := pair[0].(string)
		flag := pair[1].(byte)
		if n, ok := intOf(get(fname)); ok && n == 1 {
			v.text.PushFlagSized(flag)
		}
	}
	// p16 CLEAR=1：清空文本与标志。
	if n, ok := intOf(get("CLEAR")); ok && n == 1 {
		v.text.Clear()
	}
	// p17..p19 AUTO*（任意值原样保存）。
	if n, ok := intOf(get("AUTORETURN")); ok {
		v.text.AutoReturn = n
	}
	if n, ok := intOf(get("AUTOPAGE")); ok {
		v.text.AutoPage = n
	}
	if n, ok := intOf(get("AUTOCLICK")); ok {
		v.text.AutoClick = n
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "TEXT", Domain: DomainGraphics})
	return StepContinue, diag.Diag{}
}

// opTextOut 实现 `_`（文本输出通道；手册 basic/basic.html ●テキスト表示）。
//
// 下划线 + 式：值直接进入文本流。逐字符写 '1'/'2' 到 $_TEXT_FLAG（由
// TextState.AppendText 承担）。
func (v *Vm) opTextOut(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		bytes := val.CastToStr().Str
		// `_` and WORD have distinct checks in the bytecode handlers: `_`
		// cannot fill the last character slot, whereas WORD may do so.
		const maxTextBytes = 0x1ffe
		if len(bytes) >= maxTextBytes-len(v.text.Bytes) {
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeTextOutLimit, diag.BoundaryScript),
				"_ 写入后的 _TEXT 达到 %d 字节", maxTextBytes))
			return StepYield, diag.Diag{}
		}
		const maxSourceBytes = 0x400
		if len(bytes) > maxSourceBytes {
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeTextOutLimit, diag.BoundaryScript),
				"_ 源串大于 %d 字节", maxSourceBytes))
			return StepYield, diag.Diag{}
		}
		bytes = foldTextOutBytes(bytes, v.TextCodec())
		v.text.AppendText(bytes)
		v.emit(&VmEvent{Kind: EventText, Frame: v.frame, LayerID: append([]byte(nil), v.text.LayerID...),
			Bytes: bytes})
	}
	return StepContinue, diag.Diag{}
}

// foldTextOutBytes mirrors `_`'s single-byte filtering. Preserve complete UTF-8
// units and legacy lead/trail pairs (including tunnel carriers) byte for byte.
// WORD carries raw text and must not apply this filter.
func foldTextOutBytes(data []byte, codec format.Codec) []byte {
	out := append([]byte(nil), data...)
	for i := 0; i < len(data); {
		width := codec.CharLenAt(data, i)
		if width == 1 && !(codec != format.CodecUTF8 && codec.IsLead(data[i])) &&
			(data[i] < 0x20 || data[i] > 0x7e) {
			out[i] = ' '
		}
		i += width
	}
	return out
}

// opWord 实现 WORD（文本段；YSCom 把一行剧本文本编译为若干 WORD + 行尾
// RETURNCODE；载荷全部是 CP932 原始字节，无表达式壳）。
//
// 缺窗口 = Fatal（官方处理体直接读首窗口）。
func (v *Vm) opWord(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) == 0 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"WORD 缺文本窗口")
	}
	// WORD is not a 0x4d expression record. Treating the first byte as a
	// delimiter drops everything after its next occurrence in ordinary prose.
	text := cmd.Windows[0].Payload
	if v.translation != nil {
		if translated, ok := v.translation.LookupWord(st.ScriptID, cmd.PC); ok {
			text = translated
		}
	}
	// The on-screen text buffer is byte-addressed, including after translation.
	const maxTextBytes = 0x1ffe
	if len(text) > maxTextBytes-len(v.text.Bytes) {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeTextOutLimit, diag.BoundaryScript),
			"WORD 写入后的 _TEXT 超过 %d 字节", maxTextBytes))
		return StepYield, diag.Diag{}
	}
	v.text.AppendText(text)
	v.emit(&VmEvent{Kind: EventText, Frame: v.frame, LayerID: append([]byte(nil), v.text.LayerID...),
		Bytes: append([]byte(nil), text...)})
	return StepContinue, diag.Diag{}
}

// opReturnCode 实现 RETURNCODE（一行文本的行尾标记；引擎 0x44c390）。
//
// 唯一窗口的 `kind` 是编译器写入的**本脚本内文本行计数**（0 参数命令的窗口
// 不可能有参数序号）。引擎先把窗口记录的 dword 抄进任务记录：
//   - 行号 = `kind | flag<<8`（u32，**不能**用 u8 kind——单脚本文本行超 255
//     时会截断）；
//   - 打包值 = `line | slot<<16`（TASKINFO[TEXTLINE] 原样读回）；
//   - next_voice = `length`（TASKINFO[NEXTVOICE] 原样读回）。
//
// 行尾标志：自动模式按 AUTOCLICK/AUTORETURN/AUTOPAGE 追加 'C'/'R'/'P'；
// 手动模式置清屏请求；最后恒追加 'E' 并让出（task+9）。
func (v *Vm) opReturnCode(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var lineID, packedLine, nextVoice uint32
	if len(cmd.Windows) > 0 {
		w := &cmd.Windows[0]
		lineID = uint32(w.Rec.Kind) | uint32(w.Rec.Flag)<<8
		packedLine = lineID | uint32(w.Rec.Slot)<<16
		nextVoice = w.Rec.Length
	}
	st.TextLine = int64(int32(packedLine))
	st.NextVoice = int64(int32(nextVoice))
	if v.text.OutputMode() != 0 {
		if v.text.AutoClick != 0 {
			v.text.PushFlagSized(TextFlagClick)
		}
		if v.text.AutoReturn != 0 {
			v.text.PushFlagSized(TextFlagReturn)
		}
		if v.text.AutoPage != 0 {
			v.text.PushFlag(TextFlagPage)
		}
	} else {
		v.text.ClearPending = true
	}
	v.text.PushFlag(TextFlagEnd)
	v.textLine = st.TextLine
	v.nextVoice = st.NextVoice
	v.emit(&VmEvent{Kind: EventReturnCode, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC, Line: lineID})
	return StepTextYield, diag.Diag{}
}

// --- 影片 ---

// movieArg 按参数名在已求值参数里取整数（名字来自工程 ysc 表，不写死槽号）。
func (v *Vm) movieArgInt(params []string, args []ArgValue, name string) (int64, bool) {
	slot := indexOfName(params, name)
	if slot < 0 {
		return 0, false
	}
	for i := range args {
		if args[i].Slot == slot {
			switch args[i].Value.Kind {
			case ValueInt:
				return args[i].Value.Int, true
			case ValueFloat:
				return int64(math.Round(args[i].Value.Float)), true
			}
			return 0, false
		}
	}
	return 0, false
}

// movieArgFloat 取浮点（X/Y/SX/SY 是 F 槽，整数原值也接受）。
func (v *Vm) movieArgFloat(params []string, args []ArgValue, name string) (float64, bool) {
	slot := indexOfName(params, name)
	if slot < 0 {
		return 0, false
	}
	for i := range args {
		if args[i].Slot == slot {
			f, ok := args[i].Value.AsFloat()
			return f, ok
		}
	}
	return 0, false
}

// probeMovieCodec 探测影片容器编解码（MOVIEINFO[CODEC] 与 MOVIE[FILE] 的同一判定）。
//
// 只读文件头（PROBE_BYTES），CODEC 判定不需要整部影片。
func (v *Vm) probeMovieCodec(file []byte) format.MovieCodec {
	const probeBytes = 0x20
	head, ok := v.openAssetPrefix(file, probeBytes)
	if !ok {
		return format.MovieMissing
	}
	return format.ProbeCodec(head)
}

// opMovie 实现 MOVIE（手册 movie/movie.html；引擎 0x44b134）。
//
// 处理顺序（逐段锚点）：
//  1. X/Y/SX/SY 先落全局，**缺省也会覆盖**：X/Y 缺省 0，SX/SY 缺省用影片
//     原尺寸（播放时再按窗口等比换算）；内核用 0 表示"未指定"交给宿主。
//  2. FILE：可读才记文件名并清播放位，失败原状返回（Missing ⇒ 可恢复诊断）。
//  3. VOLUME 落全局并下发播放器。
//  4. PLAY：1 = 开始播放，0 = 停止（并清播放位）。
func (v *Vm) opMovie(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	args := v.evalArgWindows(st, cmd)
	params := cmd.ParamNames
	// 1. 几何：每条命令都按本次参数重写（缺省值同文档）。
	geom := MovieGeometryXY{
		X:  mustF(v.movieArgFloat(params, args, "X")),
		Y:  mustF(v.movieArgFloat(params, args, "Y")),
		SX: mustF(v.movieArgFloat(params, args, "SX")),
		SY: mustF(v.movieArgFloat(params, args, "SY")),
	}
	v.movieGeometry = geom
	if v.movieHost != nil {
		v.movieHost.SetGeometry(MoviePlacement{X: geom.X, Y: geom.Y, SX: geom.SX, SY: geom.SY})
	}

	// 2. FILE：先验证可读（官方 fopen），成功才进入影片模式。
	if slot := indexOfName(params, "FILE"); slot >= 0 {
		for i := range args {
			if args[i].Slot != slot {
				continue
			}
			if args[i].Value.Kind != ValueStr || len(args[i].Value.Str) == 0 {
				break
			}
			file := append([]byte(nil), args[i].Value.Str...)
			if v.probeMovieCodec(file) == format.MovieMissing {
				v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeMovieFile, diag.BoundaryScript),
					"MOVIE 影片不存在或不可读:%s", format.DecodeText(file)))
				break
			}
			v.movieFile = file
			v.moviePlaying = false
			if v.movieHost != nil {
				// 只有装了播放后端才把整份影片读进内存（官方 MOVIE 也是此时打开文件）。
				data, ok := v.openAssetBytes(file)
				if !ok {
					v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeMovieFile, diag.BoundaryScript),
						"MOVIE 影片读取失败:%s", format.DecodeText(file)))
					break
				}
				if derr := v.movieHost.Open(file, data); derr.Code != "" {
					v.emitDiag(derr)
				}
			}
			break
		}
	}

	// 3. VOLUME
	if volume, ok := v.movieArgInt(params, args, "VOLUME"); ok {
		v.movieVolume = volume
		if v.movieHost != nil {
			v.movieHost.SetVolume(volume)
		}
	}
	// 4. PLAY
	if play, ok := v.movieArgInt(params, args, "PLAY"); ok {
		v.moviePlaying = play != 0
		if v.movieHost != nil {
			if derr := v.movieHost.SetPlaying(v.moviePlaying); derr.Code != "" {
				v.emitDiag(derr)
			}
		}
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Domain: DomainMovie, Args: args})
	return StepContinue, diag.Diag{}
}

func mustF(f float64, ok bool) float64 {
	if !ok {
		return 0
	}
	return f
}

// opMovieend 实现 MOVIEEND（引擎 0x44b9d8）：停止并退出影片模式。
// 清文件名/播放位、音量重置 256（几何 **不清**）。
func (v *Vm) opMovieend(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	args := v.evalArgWindows(st, cmd)
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Domain: DomainMovie, Args: args})
	if v.movieHost != nil {
		v.movieHost.Close()
	}
	v.movieFile = nil
	v.moviePlaying = false
	v.movieVolume = 256
	return StepContinue, diag.Diag{}
}

// opMovieinfo 实现 MOVIEINFO[PLAY, X, Y, SX, SY, VOLUME, CODEC, LET]（引擎 0x44ba2c）。
//
// 官方七字段是**顺序 if + 各自写 LET + ret**：多字段同时给出时**槽号最小
// 的字段生效**；一个字段都没给时直接返回，不写 LET。判定看参数**存在标志**
// 而不是值是否非零——`PLAY=0` 同样应写回 0。
//
// CODEC 分支把 CODEC **参数本身**当作待探测文件名（不是 MOVIE[FILE] 的当前
// 影片）；文件不存在写 0、MPEG-1 写 1、MPEG-2 写 2、其它写 255。
func (v *Vm) opMovieinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	params := cmd.ParamNames
	var targets []*LValue
	var eventArgs []ArgValue
	var flags []string
	var codecFile []byte
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		pname := argNameOf(params, int(w.Rec.Kind))
		if pname == "LET" {
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			ref := lv.Var
			if val, rd := v.ReadLValue(lv); rd.Code == "" {
				eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val, Ref: &ref})
			}
			targets = append(targets, &lv)
			continue
		}
		// 官方按「参数存在」选择字段（存在标志），不看数值。
		flags = append(flags, pname)
		if val, d := v.evalWindow(st, w); d.Code == "" {
			if pname == "CODEC" && val.Kind == ValueStr {
				codecFile = append([]byte(nil), val.Str...)
			}
			eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		}
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Domain: DomainMovie, Args: eventArgs})
	if len(targets) == 0 {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"MOVIEINFO 缺 LET 目标"))
		return StepContinue, diag.Diag{}
	}
	// 官方判定顺序 = 槽号顺序；取第一个给出的字段。
	var flag string
	for _, f := range []string{"PLAY", "X", "Y", "SX", "SY", "VOLUME", "CODEC"} {
		if contains(flags, f) {
			flag = f
			break
		}
	}
	if flag == "" {
		return StepContinue, diag.Diag{}
	}
	var out Value
	switch flag {
	case "PLAY":
		// 优先问播放后端（官方 [0x801760] 由播放器结束事件清 0）；无后端时
		// 退回内核记录的播放意图。
		playing := v.moviePlaying
		if v.movieHost != nil {
			playing = v.movieHost.IsPlaying()
		}
		out = boolInt(playing)
	case "X":
		out = IntValue(int64(math.Round(v.movieGeometry.X)))
	case "Y":
		out = IntValue(int64(math.Round(v.movieGeometry.Y)))
	case "SX":
		out = IntValue(int64(math.Round(v.movieGeometry.SX)))
	case "SY":
		out = IntValue(int64(math.Round(v.movieGeometry.SY)))
	case "VOLUME":
		out = IntValue(v.movieVolume)
	default:
		code := int64(0)
		if codecFile != nil {
			code = v.probeMovieCodec(codecFile).OfficialCode()
		}
		out = IntValue(code)
	}
	for _, t := range targets {
		if d := v.WriteLValueOwned(*t, out); d.Code != "" {
			return StepYield, d
		}
	}
	return StepContinue, diag.Diag{}
}

// --- 域命令 ---

func (v *Vm) opDomain(st *ExecState, task *TaskNode, cmd *Cmd) (StepOutcome, diag.Diag) {
	return v.opDomainWithArgs(st, task, cmd, nil)
}

// opDomainWithArgs 是域命令的实装入口。domainArgs 来自通用求值路径（可能
// 为 nil：调用方是例外分支时这里再求值一次）。
func (v *Vm) opDomainWithArgs(st *ExecState, task *TaskNode, cmd *Cmd, domainArgs []ArgValue) (StepOutcome, diag.Diag) {
	// 有宿主的 SAVE/LOAD/SAVEEND/SOUNDINFO 自己逐窗口求值（需要 SET/LET 的
	// 左值身份，通用参数表给不了），所以**先分派、再求通用参数**。
	//
	// 旧顺序先无条件 evalArgWindows 再进 opSave/opLoad/opSaveend/opSoundinfo，
	// 那批通用参数随后整份丢弃 —— 每条存档/声音查询命令白求值一遍全部窗口。
	// 参考实现用 `domain_args.take()` 复用，但它的 op_save 也走通用入口；
	// 本移植的处理器要引用身份，直接跳过更划算，语义不变（这些分支不发
	// 通用 DomainCall 事件，事件由处理器自己发）。
	switch cmd.Name {
	case "SAVE":
		if v.saveHost != nil {
			return v.opSave(st, cmd)
		}
	case "LOAD":
		if v.saveHost != nil {
			return v.opLoad(st, cmd)
		}
	case "SAVEEND":
		if v.saveHost != nil {
			return v.opSaveend(st, cmd)
		}
	case "SOUNDINFO":
		if v.sound != nil {
			return v.opSoundinfo(st, cmd)
		}
	}
	args := domainArgs
	if args == nil {
		args = v.evalArgWindows(st, cmd)
	}
	names := cmd.ParamNames
	switch cmd.Name {
	case "FILEACT":
		// FILEACT 就地删除/复制：交给存档宿主在**命令时刻**执行（推迟到帧末
		// 会让「先删旧槽、再 SAVE 刷盘」删掉刚写出的新档）。
	case "SYSTEM":
		v.applySystemScreen(args, names)
	case "EMOTE":
		if gfx, ok := v.gfxHost.(*GfxState); ok {
			gfx.applyEmote(args, v.DecodeText)
		}
	case "EMOTEINFO":
		if gfx, ok := v.gfxHost.(*GfxState); ok && gfx.emote != nil {
			gfx.emoteDiag("EMOTEINFO", emoteInvalid, "EMOTEINFO's script query fields are not fully verified")
		}
	case "SOUND":
		if v.sound != nil {
			v.applySoundCommand(args, names)
		}
	case "SOUNDEND":
		// 最小 VM（测试/壳）可能没有声音状态机：参考只在宿主在位时消费
		// SOUND/ SOUNDEND，这里同口径跳过应用（事件仍照常发出）。
		if v.sound != nil {
			for i := range args {
				if argNameOf(names, args[i].Slot) == "ID" {
					v.sound.ApplySoundend(args[i].Value.Str)
				}
			}
		}
	case "INPUT":
		v.applyInputCommand(args, names)
	case "MOUSE":
		v.applyMouseCommand(st, cmd, args, names)
	case "WHEEL":
		// WHEEL 由宿主直接推（InputState.Wheel）；命令形态只记事件。
	case "FONT":
		// FONT 写文本状态子集（+0x20..+0x34），保证 WORD/_ 追加时按官方快照。
		v.applyFontArgs(cmd, args)
	}
	domain, _ := domainOf(cmd.Name)
	ev := VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Domain: domain, Args: args}
	v.emit(&ev)
	// 存档/文件域的域事件必须在命令时刻同步喂给存档宿主（FILEACT 就地执行）。
	if ev.Domain == DomainSave || ev.Domain == DomainFile {
		v.FeedSaveHost(&ev)
	}
	return StepContinue, diag.Diag{}
}

// evalArgWindows 把命令窗口逐条求值成参数表。
func (v *Vm) evalArgWindows(st *ExecState, cmd *Cmd) []ArgValue {
	var args []ArgValue
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		// 解码阶段已判定该窗口表达式必然求值失败：直接跳过，不要再求一次。
		//
		// 参考 `vm/handlers.rs:401` 的 `if w.eval_fails { continue; }`。
		// 旧实现把这个标志算出来（fillCmd 里置位）却全仓无读取点，
		// 于是失败窗口每次都重走一遍解码 + 求值，产生无谓开销。
		if w.EvalFails {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			continue
		}
		arg := ArgValue{Slot: int(w.Rec.Kind), Value: val}
		// 复合赋值算子 = 窗口 slot 的高字节（1 = +=，2 = -=）。
		comp := int(w.Rec.Slot >> 8)
		if comp == 1 || comp == 2 {
			delta := val
			if comp == 2 {
				neg, d := val.Neg()
				if d.Code == "" {
					delta = neg
				}
			}
			arg.Offset = &delta
		}
		args = append(args, arg)
	}
	return args
}
