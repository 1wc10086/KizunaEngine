package vm

// VM 主循环与全部 CD_* 指令解码（spec 03 §4）。
//
// stepInner 的三段顺序是语义：先问等待 → 再物化延迟返回 → 最后取指令。
// 换顺序会让被阻塞的命令提前恢复，或被等待吞掉一条指令。

import (
	"errors"
	"fmt"
)

// ErrHalted 表示脚本已终止（EOF、未知指令或显式 halt）。
var ErrHalted = errors.New("vm: script halted")

// Step 执行一条指令；running=false 表示终止。
func (v *VM) Step() (bool, error) {
	r, err := v.stepInner(true)
	if err != nil {
		// 半消费的指令绝不重试：从操作数中间继续解码只会把后续字节读成 CD_NONE。
		v.halted = true
		return false, err
	}
	return r, nil
}

func (v *VM) stepInner(respectWait bool) (bool, error) {
	v.yieldSafeAfterStep = false
	if v.halted {
		return false, nil
	}
	host := v.host
	if respectWait {
		if host.WaitPoll() {
			return true, nil
		}
		v.materializeDelayedReturn()
	}
	if v.cfg.MaxSteps > 0 && v.steps >= v.cfg.MaxSteps {
		return false, fmt.Errorf("VM reached SIGLUS_VM_MAX_STEPS=%d (possible infinite loop) scene=%s line=%d pc=0x%x",
			v.cfg.MaxSteps, v.currentSceneName, v.currentLineNo, v.streamPC())
	}
	v.steps++

	op, err := v.stream.popU8()
	if err != nil {
		// 指令流走到头：跨场景边界按返回处理，否则终止。
		if v.atCrossSceneReturnBoundary() {
			if ok, rerr := v.returnFromScene(nil); rerr == nil && ok {
				return true, nil
			}
		}
		v.halted = true
		return false, nil
	}

	switch op {
	case CDNL:
		line, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		v.currentLineNo = line
		v.yieldSafeAfterStep = true
		// 栈上还有活元素（未完成的属性链）时保留紧凑对象上下文。
		if len(v.elementPoints) == 0 {
			g := host.Globals()
			g.CurrentObjectChain = nil
			g.CurrentStageObject = [2]int{-1, -1}
		}

	case CDPush:
		form, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		if err := v.execPush(form); err != nil {
			return false, err
		}
	case CDPop:
		form, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		v.execPop(form)
	case CDCopy:
		form, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		v.execCopy(form)
	case CDElmPoint:
		v.elementPoints = append(v.elementPoints, len(v.intStack))
	case CDCopyElm:
		if len(v.elementPoints) == 0 {
			return false, fmt.Errorf("COPY_ELM without a prior ELM_POINT: %s", v.errorContext())
		}
		start := v.elementPoints[len(v.elementPoints)-1]
		end := len(v.intStack)
		v.elementPoints = append(v.elementPoints, end)
		v.intStack = append(v.intStack, v.intStack[start:end]...)
	case CDProperty:
		elm, err := v.popElement()
		if err != nil {
			return false, err
		}
		if err := v.execProperty(elm); err != nil {
			return false, err
		}
	case CDDecProp:
		if err := v.execDecProp(); err != nil {
			return false, err
		}
	case CDArg:
		if err := v.execArg(); err != nil {
			return false, err
		}
	case CDGoto:
		label, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		if err := v.stream.JumpToLabel(max0i32(label)); err != nil {
			return false, err
		}
	case CDGotoTrue:
		label, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		cond, err := v.popInt()
		if err != nil {
			return false, err
		}
		if cond != 0 {
			if err := v.stream.JumpToLabel(max0i32(label)); err != nil {
				return false, err
			}
		}
	case CDGotoFalse:
		label, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		cond, err := v.popInt()
		if err != nil {
			return false, err
		}
		if cond == 0 {
			if err := v.stream.JumpToLabel(max0i32(label)); err != nil {
				return false, err
			}
		}
	case CDGosub, CDGosubStr:
		if err := v.execGosub(op == CDGosubStr); err != nil {
			return false, err
		}
	case CDReturn:
		args, err := v.popArgList()
		if err != nil {
			return false, err
		}
		if v.atCrossSceneReturnBoundary() {
			ok, rerr := v.returnFromScene(args)
			if rerr != nil {
				return false, rerr
			}
			if ok {
				return true, nil
			}
			v.halted = true
			return false, nil
		}
		if len(v.callStack) <= 1 {
			v.halted = true
			return false, nil
		}
		frameAction, rerr := v.execReturn(args)
		if rerr != nil {
			return false, rerr
		}
		if frameAction {
			return false, nil
		}
	case CDAssign:
		if err := v.execAssignInstr(); err != nil {
			return false, err
		}
	case CDOperate1:
		form, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		opr, err := v.stream.popU8()
		if err != nil {
			return false, err
		}
		v.execOperate1(form, opr)
	case CDOperate2:
		formL, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		formR, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		opr, err := v.stream.popU8()
		if err != nil {
			return false, err
		}
		v.execOperate2(formL, formR, opr)
	case CDCommand:
		if err := v.execCommandInstr(respectWait); err != nil {
			return false, err
		}
		v.finishMessageInstruction()
	case CDText:
		// 字节流里只有 read-flag 编号；正文来自 VM 栈（编译器先用 CD_PUSH FM_STR 压入）。
		readFlag, err := v.stream.popI32()
		if err != nil {
			return false, err
		}
		text, err := v.popStr()
		if err != nil {
			return false, err
		}
		// 宿主实现 MwndTextHost 时按当前 MWND 下标投递（Rust cd_text_current_mwnd）。
		if mh, ok := host.(MwndTextHost); ok {
			mh.SetMessageToMwnd(mh.CurrentMwndTextIndex(), text)
		} else {
			host.SetMessage(text)
		}
		host.SubmitReadFlagNo(readFlag)
		v.finishMessageInstruction()
	case CDName:
		// 名字同样来自 VM 栈（CD_PUSH FM_STR 先压入）。
		name, err := v.popStr()
		if err != nil {
			return false, err
		}
		if mh, ok := host.(MwndTextHost); ok {
			mh.SetNameToMwnd(mh.CurrentMwndTextIndex(), name)
		} else {
			host.SetName(name)
		}
		v.finishMessageInstruction()
	case CDSelBlockStart:
		// 选择块起点没有独立 VM 语义（选项由 UI 命令处理）。
	case CDSelBlockEnd:
		// 选择块结束时压 0：脚本用它作默认选项下标。
		v.pushInt(0)
	case CDEOF:
		if v.atCrossSceneReturnBoundary() {
			if ok, rerr := v.returnFromScene(nil); rerr == nil && ok {
				return true, nil
			}
		}
		v.halted = true
		return false, nil
	case CDNone:
		v.unknownOpcode(op)
		v.halted = true
		return false, nil
	default:
		v.unknownOpcode(op)
		v.halted = true
		return false, nil
	}
	return true, nil
}

// A savepoint triggered by a text command must see its completed VM stack,
// including the return value and any read-flag operands.
func (v *VM) finishMessageInstruction() {
	if host, ok := v.host.(interface{ FinishMessageInstruction() }); ok {
		host.FinishMessageInstruction()
	}
}

func max0i32(x int32) int32 {
	if x < 0 {
		return 0
	}
	return x
}

// materializeDelayedReturn 把挂起的返回值补到 VM 栈（等待结束后的第一步）。
func (v *VM) materializeDelayedReturn() {
	host := v.host
	var rf int32 = -1
	if n := len(v.callStack); n > 0 {
		if v.callStack[n-1].DelayedRetForm >= 0 {
			rf = v.callStack[n-1].DelayedRetForm
			v.callStack[n-1].DelayedRetForm = -1
		}
	} else if v.delayedRetForm >= 0 {
		rf = v.delayedRetForm
		v.delayedRetForm = -1
	}
	if rf < 0 {
		return
	}
	if host.StackLen() == 0 {
		v.pushDefaultForRet(rf)
		return
	}
	if err := v.takeCtxReturn(rf); err != nil {
		// 返回值形态不符：兜底推默认值，绝不让等待结束后的第一步失败。
		v.pushDefaultForRet(rf)
	}
}

// --- CD_PUSH / POP / COPY ----------------------------------------------------

func (v *VM) execPush(form int32) error {
	// 编码恒为 form+value 两槽（与 ScanInstruction 一致）：先无条件消费 value，
	// VOID/其它形态仅丢弃该槽；切勿只在 INT/STR 分支消费，否则静态扫描与运行时错位。
	imm, err := v.stream.popI32()
	if err != nil {
		return err
	}
	switch form {
	case v.cfg.FmVoid:
		return nil
	case v.cfg.FmInt:
		v.pushInt(imm)
		return nil
	case v.cfg.FmStr:
		if imm < 0 {
			v.pushStr("")
			return nil
		}
		s, err := v.stream.GetString(uint32(imm))
		if err != nil {
			return err
		}
		v.pushStr(s)
		return nil
	}
	v.unknownForm(form, "exec_push")
	return nil
}

func (v *VM) execPop(form int32) {
	switch form {
	case v.cfg.FmInt, v.cfg.FmLabel:
		_, _ = v.popInt()
	case v.cfg.FmStr:
		_, _ = v.popStr()
	case v.cfg.FmVoid:
	}
}

func (v *VM) execCopy(form int32) {
	switch form {
	case v.cfg.FmInt:
		if x, err := v.peekInt(); err == nil {
			v.pushInt(x)
		} else {
			v.pushInt(0)
		}
	case v.cfg.FmStr:
		if s, err := v.peekStr(); err == nil {
			v.pushStr(s)
		} else {
			v.pushStr("")
		}
	}
}

// --- CD_DEC_PROP / CD_ARG ----------------------------------------------------

func (v *VM) execDecProp() error {
	form, err := v.stream.popI32()
	if err != nil {
		return err
	}
	propID, err := v.stream.popI32()
	if err != nil {
		return err
	}
	size := 0
	if form == v.cfg.FmIntList || form == v.cfg.FmStrList {
		n, err := v.popInt()
		if err != nil {
			return err
		}
		if n > 0 {
			size = int(n)
		}
		if size > 1<<16 {
			return fmt.Errorf("property size too large: %d at %s", size, v.errorContext())
		}
	}
	p := CallProp{
		ScnNo: int32(v.currentSceneNo), PropID: propID,
		Form: form, DeclSize: size,
		Element: []int32{ElementCreate(OwnerCallProp, 0, propID)},
	}
	switch form {
	case v.cfg.FmInt:
		p.Kind = CPVInt
	case v.cfg.FmStr:
		p.Kind = CPVStr
	case v.cfg.FmIntList:
		p.Kind = CPVIntList
		p.VInts = make([]int32, size)
	case v.cfg.FmStrList:
		p.Kind = CPVStrList
		p.VStrs = make([]string, size)
	default:
		p.Kind = CPVElement
		p.VElm = p.Element
	}
	if len(v.callStack) == 0 {
		return fmt.Errorf("call stack underflow declaring property: %s", v.errorContext())
	}
	f := v.callStack[len(v.callStack)-1]
	f.UserProps = append(f.UserProps, p)
	return nil
}

func (v *VM) execArg() error {
	if len(v.callStack) == 0 {
		return fmt.Errorf("call stack underflow in CD_ARG: %s", v.errorContext())
	}
	f := v.callStack[len(v.callStack)-1]
	// frame action 的首个声明必须是 FM_FRAMEACTION，数量必须与 ArgCnt 一致。
	if f.FrameActionProc {
		if len(f.UserProps) == 0 || f.UserProps[0].Form != FM_FRAMEACTION {
			return fmt.Errorf("frame_action CD_ARG requires first argument to be FM_FRAMEACTION")
		}
		if f.ArgCnt != len(f.UserProps) {
			return fmt.Errorf("frame_action CD_ARG argument count mismatch: declared=%d actual=%d", len(f.UserProps), f.ArgCnt)
		}
	}
	// 实参在栈上逆序：表单表从后往前弹。
	values := make([]Value, len(f.UserProps))
	for i := len(values) - 1; i >= 0; i-- {
		switch f.UserProps[i].Form {
		case v.cfg.FmInt:
			n, err := v.popInt()
			if err != nil {
				return err
			}
			values[i] = IntValue(int64(n))
		case v.cfg.FmStr:
			s, err := v.popStr()
			if err != nil {
				return err
			}
			values[i] = StrValue(s)
		default:
			elm, err := v.popElement()
			if err != nil {
				return err
			}
			values[i] = ElementValue(elm)
		}
	}
	for i := range f.UserProps {
		p := &f.UserProps[i]
		val := values[i]
		switch val.Kind {
		case VInt:
			p.Kind = CPVInt
			p.VInt = int32(val.N)
		case VStr:
			p.Kind = CPVStr
			p.VStr = val.S
		default:
			// 元素/列表实参：写入声明的形参（引用型同时保存到 Value）。
			p.Element = val.Elm
			switch p.Form {
			case FM_INTREF, FM_STRREF, FM_INTLISTREF, FM_STRLISTREF, FM_LIST:
				k, n, s, elm := callPropValueFromRHS(val)
				p.Kind, p.VInt, p.VStr, p.VElm = k, n, s, elm
			}
		}
	}
	return nil
}

// --- GOSUB / RETURN ----------------------------------------------------------

func (v *VM) execGosub(isStr bool) error {
	label, err := v.stream.popI32()
	if err != nil {
		return err
	}
	args, err := v.popArgList()
	if err != nil {
		return err
	}
	if len(v.callStack) == 0 {
		return fmt.Errorf("call stack underflow entering GOSUB: %s", v.errorContext())
	}
	retPC := v.stream.PC
	retForm := v.cfg.FmInt
	if isStr {
		retForm = v.cfg.FmStr
	}
	caller := v.callStack[len(v.callStack)-1]
	caller.ReturnPC = retPC
	caller.ReturnSceneNo = v.currentSceneNo
	caller.ReturnSceneName = v.currentSceneName
	caller.ReturnLineNo = v.currentLineNo
	caller.RetForm = retForm
	v.gosubReturnStack = append(v.gosubReturnStack, gosubReturn{pc: retPC, retForm: retForm})

	// 实参分流进独立 int/str 计数器的 L/K scratch（Rust call_scratch_from_args）：
	// CD_ARG 之外的 CALL.L/K 读靠它，ArgCnt 与实参个数一致。
	callee := v.takeCallFrame(v.cfg.FmVoid, false, false, len(args))
	callee.IntArgs, callee.StrArgs = v.callScratchFromArgs(args)
	callee.ArgCnt = len(args)
	callee.CallType = 1
	callee.ReturnOverridePC = retPC
	callee.ReturnOverrideForm = retForm
	v.callStack = append(v.callStack, callee)
	return v.stream.JumpToLabel(max0i32(label))
}

// execReturn 处理普通返回；返回 true 表示被调是 frame action proc。
func (v *VM) execReturn(args []Value) (bool, error) {
	if len(v.callStack) == 0 {
		return false, nil
	}
	callee := v.callStack[len(v.callStack)-1]
	v.callStack = v.callStack[:len(v.callStack)-1]
	if len(v.callStack) == 0 {
		v.halted = true
		v.recycleCallFrame(callee)
		return false, nil
	}
	returnPC := callee.ReturnOverridePC
	retForm := callee.ReturnOverrideForm
	if returnPC < 0 {
		caller := v.callStack[len(v.callStack)-1]
		returnPC = caller.ReturnPC
		retForm = caller.RetForm
	}
	if err := v.stream.SetPC(returnPC); err != nil {
		return false, err
	}
	switch retForm {
	case v.cfg.FmInt, v.cfg.FmLabel:
		var n int64
		if len(args) > 0 {
			if x, ok := args[0].AsI64(); ok {
				n = x
			}
		}
		v.pushInt(int32(n))
	case v.cfg.FmStr:
		var s string
		if len(args) > 0 {
			if x, ok := args[0].AsStr(); ok {
				s = x
			}
		}
		v.pushStr(s)
	}
	if callee.ExcallProc {
		v.markExcallScriptProcPopRequested()
	}
	wasFrameAction := callee.FrameActionProc
	v.recycleCallFrame(callee)
	return wasFrameAction, nil
}

// --- CD_ASSIGN ---------------------------------------------------------------

func (v *VM) execAssignInstr() error {
	if _, err := v.stream.popI32(); err != nil { // left_form（简单赋值恒为 1，仅跳过）
		return err
	}
	rightForm, err := v.stream.popI32()
	if err != nil {
		return err
	}
	alID, err := v.stream.popI32()
	if err != nil {
		return err
	}
	rhs, err := v.popValueForForm(rightForm)
	if err != nil {
		return err
	}
	elm, err := v.popElement()
	if err != nil {
		return err
	}
	return v.execAssign(elm, alID, rhs)
}

func (v *VM) popValueForForm(form int32) (Value, error) {
	switch form {
	case v.cfg.FmVoid:
		return IntValue(0), nil
	case v.cfg.FmInt, v.cfg.FmLabel:
		n, err := v.popInt()
		if err != nil {
			return Value{}, err
		}
		return IntValue(int64(n)), nil
	case v.cfg.FmStr:
		s, err := v.popStr()
		if err != nil {
			return Value{}, err
		}
		return StrValue(s), nil
	case v.cfg.FmList:
		args, err := v.popArgList()
		if err != nil {
			return Value{}, err
		}
		return Value{Kind: VList, List: args}, nil
	default:
		elm, err := v.popElement()
		if err != nil {
			return Value{}, err
		}
		return ElementValue(elm), nil
	}
}

// popArgList 弹出实参列表：i32 count + count 个 form；值在栈上逆序。
func (v *VM) popArgList() ([]Value, error) {
	cnt, err := v.stream.popI32()
	if err != nil {
		return nil, err
	}
	if cnt < 0 {
		return nil, fmt.Errorf("negative arg_cnt=%d at %s", cnt, v.errorContext())
	}
	if int(cnt) > maxArgListCount {
		return nil, fmt.Errorf("arg_cnt too large: %d", cnt)
	}
	out := make([]Value, cnt)
	for i := int(cnt) - 1; i >= 0; i-- {
		form, err := v.stream.popI32()
		if err != nil {
			return nil, err
		}
		val, err := v.popValueForForm(form)
		if err != nil {
			return nil, err
		}
		out[i] = val
	}
	return out, nil
}

// --- CD_COMMAND --------------------------------------------------------------

// execCommandInstr 解码并执行 CD_COMMAND。respectWait 与 stepInner 的语义门控
// 保持一致：只有正常脚本泵（非帧动作/内联回调）才在命令开启等待时提前让出；
// 内联路径靠自己的循环处理 block-generation 变化（spec 03 §4.3）。
func (v *VM) execCommandInstr(respectWait bool) error {
	argListID, err := v.stream.popI32()
	if err != nil {
		return err
	}
	args, err := v.popArgList()
	if err != nil {
		return err
	}
	elm, err := v.popElement()
	if err != nil {
		return err
	}
	namedCnt, err := v.stream.popI32()
	if err != nil {
		return err
	}
	if namedCnt < 0 {
		return fmt.Errorf("negative named_arg_cnt=%d at %s", namedCnt, v.errorContext())
	}
	if int(namedCnt) > maxArgListCount {
		return fmt.Errorf("named_arg_cnt too large: %d", namedCnt)
	}
	namedIDs := make([]int32, namedCnt)
	for i := range namedIDs {
		id, err := v.stream.popI32()
		if err != nil {
			return err
		}
		namedIDs[i] = id
	}
	// 具名参数从尾部反向前缀绑定：args[len-1-a] 对应 namedIDs[a]。
	if n := min(len(namedIDs), len(args)); n > 0 {
		for a := 0; a < n; a++ {
			idx := len(args) - 1 - a
			args[idx] = NamedArg(namedIDs[a], args[idx])
		}
	}
	retForm, err := v.stream.popI32()
	if err != nil {
		return err
	}
	host := v.host
	host.TakeReadFlagRequest()
	blockGen := host.BlockGeneration()
	procGen := host.ProcGeneration()
	cmdErr := v.execCommand(elm, argListID, retForm, args)
	// 无论命令本身成功与否，read-flag 都必须按布局消费，否则后续指令整体错位。
	if host.TakeReadFlagRequest() {
		if v.stream.Resolved {
			if exp, ok := v.stream.CommandReadFlagNoAtCurrentPC(); ok {
				rf, rerr := v.stream.popI32()
				if rerr != nil {
					return rerr
				}
				if rf != exp {
					return fmt.Errorf("scene read-flag layout mismatch at pc=0x%x: expected %d, got %d", v.streamPC(), exp, rf)
				}
				host.SubmitReadFlagNo(rf)
			} else {
				// 该命令没有尾随 flag：绝不能吞下一个字节。
				host.DiscardReadFlagNoRequest()
			}
		} else {
			rf, rerr := v.stream.popI32()
			if rerr != nil {
				return rerr
			}
			host.SubmitReadFlagNo(rf)
		}
	}
	if cmdErr != nil {
		return cmdErr
	}
	if host.ProcGeneration() != procGen {
		return nil
	}
	if respectWait && host.BlockGeneration() != blockGen && host.WaitPoll() {
		return nil
	}
	return nil
}

// --- 运算 --------------------------------------------------------------------

func (v *VM) execOperate1(formCode int32, opr uint8) {
	if formCode != v.cfg.FmInt {
		v.unknownForm(formCode, "operate_1")
		v.pushInt(0)
		return
	}
	x, err := v.popInt()
	if err != nil {
		v.pushInt(0)
		return
	}
	switch opr {
	case OpMinus:
		v.pushInt(-x)
	case OpTilde:
		v.pushInt(^x)
	default:
		v.pushInt(x)
	}
}

func (v *VM) execOperate2(formL, formR int32, opr uint8) {
	switch {
	case formL == v.cfg.FmInt && formR == v.cfg.FmInt:
		r, err := v.popInt()
		if err != nil {
			v.pushInt(0)
			return
		}
		l, err := v.popInt()
		if err != nil {
			v.pushInt(0)
			return
		}
		v.pushInt(calcIntInt(l, r, opr))
	case formL == v.cfg.FmStr && formR == v.cfg.FmInt:
		n, err := v.popInt()
		if err != nil {
			v.pushInt(0)
			return
		}
		s, err := v.popStr()
		if err != nil {
			v.pushInt(0)
			return
		}
		v.pushStr(calcStrInt(s, n, opr))
	case formL == v.cfg.FmStr && formR == v.cfg.FmStr:
		r, err := v.popStr()
		if err != nil {
			v.pushInt(0)
			return
		}
		l, err := v.popStr()
		if err != nil {
			v.pushInt(0)
			return
		}
		res, isStr := calcStrStr(l, r, opr)
		if isStr {
			v.pushStr(res.S)
		} else {
			v.pushInt(int32(res.N))
		}
	default:
		// 未知形态组合不消费栈上值、推 0（Rust exec_operate_2 同序）。
		v.unknownForm(formL, "exec_operate_2.left")
		v.unknownForm(formR, "exec_operate_2.right")
		v.pushInt(0)
	}
}

// --- 帧池 --------------------------------------------------------------------

func (v *VM) takeCallFrame(retForm int32, excall, frameAction bool, argCnt int) *CallFrame {
	if n := len(v.callFramePool); n > 0 {
		f := v.callFramePool[n-1]
		v.callFramePool = v.callFramePool[:n-1]
		f.resetForReuse(retForm, excall, frameAction, argCnt)
		return f
	}
	return NewCallFrame(retForm, excall, frameAction, argCnt, v.callFlagCount)
}

func (v *VM) recycleCallFrame(f *CallFrame) {
	if f == nil || len(v.callFramePool) >= 16 {
		return
	}
	f.UserProps = nil
	f.ReturnOverridePC = -1
	f.DelayedRetForm = -1
	v.callFramePool = append(v.callFramePool, f)
}

// --- takeCtxReturn -----------------------------------------------------------

// takeCtxReturn 把宿主栈返回值物化到 VM 栈。
func (v *VM) takeCtxReturn(retForm int32) error {
	host := v.host
	switch retForm {
	case v.cfg.FmVoid:
		host.StackClear()
		return nil
	case v.cfg.FmInt, v.cfg.FmLabel:
		val, ok := host.StackPop()
		if !ok {
			return fmt.Errorf("missing command return value for ret_form=%d: %s", retForm, v.errorContext())
		}
		n, ok := val.AsI64()
		if !ok {
			// 形态不符（常见于引用型返回值被当整数读）：推 0 继续而不是
			// 整会话 fault——标题到开局的过渡场景里真实发生过。
			v.unknownForm(retForm, "return-not-int:"+fmt.Sprint(val.Kind))
			v.pushInt(0)
			return nil
		}
		v.pushInt(int32(n))
		return nil
	case v.cfg.FmStr:
		val, ok := host.StackPop()
		if !ok {
			return fmt.Errorf("missing command return value for ret_form=str: %s", v.errorContext())
		}
		s, ok := val.AsStr()
		if !ok {
			v.unknownForm(retForm, "return-not-str:"+fmt.Sprint(val.Kind))
			v.pushStr("")
			return nil
		}
		v.pushStr(s)
		return nil
	}
	val, ok := host.StackPop()
	if !ok {
		return fmt.Errorf("missing command return value for ret_form=%d: %s", retForm, v.errorContext())
	}
	elm, ok := val.AsElement()
	if !ok {
		v.unknownForm(retForm, "return-not-element:"+fmt.Sprint(val.Kind))
		v.pushElement(nil)
		return nil
	}
	// 元素返回值顺带建立紧凑对象上下文（Rust push_return_value_raw 同序）。
	v.updateCompactContextFromElement(elm)
	v.pushElement(elm)
	return nil
}

// pushReturnValueRaw 按宿主返回值的实际形态压栈（Rust push_return_value_raw）：
// Int→int 栈、Str→str 栈、Element→元素栈（并顺带建立紧凑对象上下文）。
// 只用于属性读分派（无 retForm 操作数）；命令分派仍走 takeCtxReturn 严格按形态。
func (v *VM) pushReturnValueRaw(val Value) {
	u := val.Unwrap()
	switch u.Kind {
	case VInt:
		v.pushInt(int32(u.N))
	case VStr:
		v.pushStr(u.S)
	case VElement:
		v.updateCompactContextFromElement(u.Elm)
		v.pushElement(u.Elm)
	default:
		v.pushElement(nil)
	}
}

// --- 跨场景 ----------------------------------------------------------------

func (v *VM) atCrossSceneReturnBoundary() bool {
	if len(v.sceneStack) == 0 {
		return false
	}
	return v.sceneStack[len(v.sceneStack)-1].CallDepth == len(v.callStack)
}

func (v *VM) returnFromScene(args []Value) (bool, error) {
	n := len(v.sceneStack)
	if n == 0 {
		return false, nil
	}
	saved := v.sceneStack[n-1]
	if saved.CallDepth != len(v.callStack) {
		return false, fmt.Errorf("cross-scene RETURN at wrong call depth: current=%d expected=%d", len(v.callStack), saved.CallDepth)
	}
	if len(v.callStack) == 0 {
		return false, fmt.Errorf("call stack underflow returning from scene")
	}
	callee := v.callStack[len(v.callStack)-1]
	v.callStack = v.callStack[:len(v.callStack)-1]
	v.sceneStack = v.sceneStack[:n-1]
	if len(v.callStack) == 0 {
		return false, fmt.Errorf("caller frame missing returning from scene")
	}
	caller := v.callStack[len(v.callStack)-1]
	v.restoreCrossSceneUserPropScope(saved.CurrentSceneNo)
	v.stream = saved.Stream
	v.currentSceneNo = saved.CurrentSceneNo
	v.currentSceneName = saved.CurrentSceneName
	v.currentLineNo = saved.CurrentLineNo
	if err := v.stream.SetPC(caller.ReturnPC); err != nil {
		return false, err
	}
	switch caller.RetForm {
	case v.cfg.FmInt, v.cfg.FmLabel:
		var x int64
		if len(args) > 0 {
			if a, ok := args[0].AsI64(); ok {
				x = a
			}
		}
		v.pushInt(int32(x))
	case v.cfg.FmStr:
		var s string
		if len(args) > 0 {
			if a, ok := args[0].AsStr(); ok {
				s = a
			}
		}
		v.pushStr(s)
	}
	if callee.ExcallProc {
		v.markExcallScriptProcPopRequested()
	}
	v.recycleCallFrame(callee)
	return true, nil
}

func (v *VM) markExcallScriptProcPopRequested() {
	g := v.host.Globals()
	g.ExcallState.ExCallFlag = false
	// A configuration scene can return into an enclosing EXCALL menu.
	// Preserve the parent's input ownership until that frame returns.
	for _, frame := range v.callStack {
		if frame.ExcallProc {
			g.ExcallState.ExCallFlag = true
			break
		}
	}
	g.ExcallState.ScriptProcPopRequested = true
	v.host.RequestProcBoundary(ProcScript)
}

func (v *VM) markExcallScriptProcRequested() {
	v.halted = false
	g := v.host.Globals()
	g.ExcallState.ExCallFlag = true
	g.ExcallState.ScriptProcRequested = true
	v.host.RequestProcBoundary(ProcScript)
}

// --- 场景流 -----------------------------------------------------------------

func (v *VM) loadSceneStream(name string, zNo int32) error {
	if v.scenes == nil {
		return fmt.Errorf("scene not found: %s", name)
	}
	no := v.scenes.FindSceneNo(name)
	if no < 0 {
		return fmt.Errorf("scene not found: %s", name)
	}
	v.currentSceneName = name
	stream, err := v.cachedSceneStream(no)
	if err != nil {
		return err
	}
	v.stream = stream
	v.currentSceneNo = no
	v.currentLineNo = -1
	v.sceneNameResolveCache[name] = no
	if zNo == 0 && stream.Header.ZLabelCnt == 0 {
		return v.stream.SetPC(0)
	}
	return v.stream.JumpToZLabel(zNo)
}

type cachedStream struct {
	no     int
	stream *SceneStream
}

const (
	sceneStreamLimit     = 16
	sceneStreamByteLimit = 12 << 20
)

// A stream holds a reference to its decompressed scene. Bound this cache
// independently of Scene.pck so evicted archive entries can be collected.
func (v *VM) cachedSceneStream(no int) (*SceneStream, error) {
	for i, entry := range v.sceneStreams {
		if entry.no == no {
			copy(v.sceneStreams[1:i+1], v.sceneStreams[:i])
			v.sceneStreams[0] = entry
			return entry.stream.Clone(), nil
		}
	}
	if v.scenes == nil {
		return nil, fmt.Errorf("scene %d: no scene source", no)
	}
	data := v.scenes.SceneData(no)
	if len(data) == 0 {
		return nil, fmt.Errorf("scene %d: empty scene data", no)
	}
	stream, err := NewSceneStream(data, v.scenes.StringCodec())
	if err != nil {
		return nil, err
	}
	if len(data) <= sceneStreamByteLimit {
		v.retainSceneStream(no, stream)
		return stream.Clone(), nil
	}
	return stream, nil
}

func (v *VM) retainSceneStream(no int, stream *SceneStream) {
	size := len(stream.Chunk)
	if size > sceneStreamByteLimit {
		return
	}
	for len(v.sceneStreams) >= sceneStreamLimit || v.sceneStreamBytes+size > sceneStreamByteLimit {
		last := len(v.sceneStreams) - 1
		v.sceneStreamBytes -= len(v.sceneStreams[last].stream.Chunk)
		v.sceneStreams[last] = cachedStream{}
		v.sceneStreams = v.sceneStreams[:last]
	}
	v.sceneStreams = append(v.sceneStreams, cachedStream{})
	copy(v.sceneStreams[1:], v.sceneStreams)
	v.sceneStreams[0] = cachedStream{no: no, stream: stream}
	v.sceneStreamBytes += size
}
