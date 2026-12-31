package vm

// CALL 头属性链（FM_CALL / FM_CALLLIST / GLOBAL.CUR_CALL）。
//
// 这是 VM 级寻址而非表单：链头是“当前调用帧”，尾部是 L（整型参数表）、
// K（字符串参数表）或某个 CALL_PROP 形参。原版在 vm.rs 的
// exec_call_property / exec_call_assign / exec_call_command 前置拦截；
// Go 侧此前漏了这一层，任何 CUR_CALL[..] 读都会掉到表单分派报
// “unhandled form property chain” 并整会话 fault——真实作品的
// _start/_menu 常用 CUR_CALL 存临时值，第一个标题就会死在这里。
//
// 帧选择：CUR_CALL/FM_CALL = 当前（栈顶）帧；FM_CALLLIST[n] = 从栈顶
// 向下数第 n 帧（resolve_call_frame_index 的 rev 语义）。

import (
	"fmt"
)

// isCallHead 判断链头是否为 CALL 家族（三者同义，只是脚本写法不同）。
func isCallHead(head int32) bool {
	return head == FM_CALL || head == FM_CALLLIST || head == ELM_GLOBAL_CUR_CALL
}

// resolveCallFrameIndex 把 CALLLIST 的 rev 索引换算成绝对帧下标。
func (v *VM) resolveCallFrameIndex(rev int32) (int, bool) {
	if rev < 0 {
		return 0, false
	}
	depth := len(v.callStack)
	if int(rev) >= depth {
		return 0, false
	}
	return depth - 1 - int(rev), true
}

// callHeadFrame 解析链头并给出帧下标与尾部链。
// command=true 时畸形链不报错（由调用方压默认值），与 Rust exec_call_command 一致。
func (v *VM) callHeadFrame(elm []int32) (frameIdx int, tail []int32, ok bool) {
	head := elm[0]
	if head == FM_CALLLIST {
		if len(elm) < 3 || !isArrayMarker(elm[1]) {
			return 0, nil, false
		}
		idx, found := v.resolveCallFrameIndex(elm[2])
		if !found {
			return 0, nil, false
		}
		return idx, elm[3:], true
	}
	if len(v.callStack) == 0 {
		return 0, nil, false
	}
	return len(v.callStack) - 1, elm[1:], true
}

func callPropElement(propID int32) []int32 {
	return []int32{ElementCreate(OwnerCallProp, 0, propID)}
}

// findCallPropIndexInFrame 与 Rust 一样直接以 CALL_PROP 码作下标（槽位
// 由 CD_DEC_PROP 按序声明，prop_id 字段不参与查找）。
func findCallPropIndexInFrame(f *CallFrame, propID int32) (int, bool) {
	if f == nil || propID < 0 || int(propID) >= len(f.UserProps) {
		return 0, false
	}
	return int(propID), true
}

// ensureCallPropIndexForAssign 赋值时补齐形参槽（Rust 同名函数）：
// 槽位缺失就按稠密下标补元素形态空槽，再把目标槽类型改成右值类型。
func (v *VM) ensureCallPropIndexForAssign(f *CallFrame, propID int32, rhs Value) (int, error) {
	if idx, ok := findCallPropIndexInFrame(f, propID); ok {
		return idx, nil
	}
	if propID < 0 {
		return 0, fmt.Errorf("negative CALL_PROP id %d", propID)
	}
	for len(f.UserProps) <= int(propID) {
		idx := int32(len(f.UserProps))
		elm := callPropElement(idx)
		f.UserProps = append(f.UserProps, CallProp{
			ScnNo: int32(v.currentSceneNo), PropID: idx,
			Form: v.cfg.FmList, Element: elm,
			Kind: CPVElement, VElm: elm,
		})
	}
	kind, vi, vs, velm := callPropValueFromRHS(rhs)
	p := &f.UserProps[propID]
	p.Form = formFromCallPropKind(kind, v)
	p.Element = callPropElement(propID)
	p.Kind = kind
	p.VInt, p.VStr, p.VElm = vi, vs, velm
	return int(propID), nil
}

func formFromCallPropKind(kind CallPropValueKind, v *VM) int32 {
	switch kind {
	case CPVInt:
		return v.cfg.FmInt
	case CPVStr:
		return v.cfg.FmStr
	case CPVElement:
		return v.cfg.FmList
	}
	return v.cfg.FmList
}

// --- 属性读 --------------------------------------------------------------

func (v *VM) execCallProperty(elm []int32) error {
	// 无当前帧：Rust 报 call stack underflow（属性读路径）。
	frameIdx, tail, ok := v.callHeadFrame(elm)
	if !ok || len(v.callStack) == 0 {
		return fmt.Errorf("call stack underflow reading CALL property %v", elm)
	}
	f := v.callStack[frameIdx]
	if len(tail) == 0 {
		v.pushElement(elm)
		return nil
	}
	switch tail[0] {
	case ELM_CALL_L:
		sub := tail[1:]
		if len(sub) == 0 {
			v.pushElement(elm)
			return nil
		}
		if len(sub) >= 2 && isArrayMarker(sub[0]) {
			var val int32
			if sub[1] >= 0 && int(sub[1]) < len(f.IntArgs) {
				val = f.IntArgs[sub[1]]
			}
			v.pushInt(val)
			return nil
		}
		if sub[0] == IntlistopGetSize {
			v.pushInt(int32(len(f.IntArgs)))
			return nil
		}
		v.pushElement(elm[:len(elm)-len(sub)])
		return nil
	case ELM_CALL_K:
		sub := tail[1:]
		if len(sub) == 0 {
			v.pushElement(elm)
			return nil
		}
		if len(sub) >= 2 && isArrayMarker(sub[0]) {
			val := ""
			if sub[1] >= 0 && int(sub[1]) < len(f.StrArgs) {
				val = f.StrArgs[sub[1]]
			}
			if len(sub) == 2 {
				v.pushStr(val)
			} else {
				v.evalStrOp(val, sub[2], "", nil, 0, v.cfg.FmStr)
			}
			return nil
		}
		if sub[0] == StrlistopGetSize {
			v.pushInt(int32(len(f.StrArgs)))
			return nil
		}
		v.pushElement(elm[:len(elm)-len(sub)])
		return nil
	}
	if ElementOwner(tail[0]) != OwnerCallProp {
		return fmt.Errorf("invalid CALL property owner for %v", elm)
	}
	propID := ElementCode(tail[0])
	idx, found := findCallPropIndexInFrame(f, propID)
	if !found {
		return fmt.Errorf("missing CALL_PROP id=%d for %v", propID, elm)
	}
	sub := tail[1:]
	if v.pushCallPropFastInFrame(f, idx, sub) {
		return nil
	}
	v.pushCallPropResultInFrame(f, idx, sub, elm)
	return nil
}

// --- 属性写 --------------------------------------------------------------

func (v *VM) execCallAssign(elm []int32, alID int32, rhs Value) error {
	frameIdx, tail, ok := v.callHeadFrame(elm)
	if !ok || len(v.callStack) == 0 {
		// Rust 在无帧时静默吞掉赋值（Ok(true)）。
		return nil
	}
	f := v.callStack[frameIdx]
	if len(tail) == 0 {
		return nil
	}
	u := rhs.Unwrap()
	switch tail[0] {
	case ELM_CALL_L:
		sub := tail[1:]
		if len(sub) >= 2 && isArrayMarker(sub[0]) && u.Kind == VInt {
			if sub[1] >= 0 && int(sub[1]) < len(f.IntArgs) {
				f.IntArgs[sub[1]] = int32(u.N)
			}
		}
		return nil
	case ELM_CALL_K:
		sub := tail[1:]
		if len(sub) >= 2 && isArrayMarker(sub[0]) && u.Kind == VStr {
			if sub[1] >= 0 && int(sub[1]) < len(f.StrArgs) {
				f.StrArgs[sub[1]] = u.S
			}
		}
		return nil
	}
	if ElementOwner(tail[0]) != OwnerCallProp {
		return fmt.Errorf("invalid CALL assign owner for %v", elm)
	}
	propID := ElementCode(tail[0])
	sub := tail[1:]
	idx, err := v.ensureCallPropIndexForAssign(f, propID, rhs)
	if err != nil {
		return err
	}
	if composed := v.composeCallPropTailInFrame(f, idx, sub); composed != nil {
		return v.execAssign(composed, alID, rhs)
	}
	p := &f.UserProps[idx]
	// 标量 REF 写透传：sub 为空且形参是 INTREF/STRREF 时，赋值写到引用
	// 目标元素本身；重绑形参会丢掉调用方变量（与 Rust 同注）。
	if len(sub) == 0 && (p.Form == FM_INTREF || p.Form == FM_STRREF) {
		target := p.EffectiveElement()
		if len(target) == 0 || sameElement(target, elm) || isDefaultCallPropElm(target, p.PropID) {
			return fmt.Errorf("unbound scalar CALL_PROP assignment form=%d target=%v access=%v", p.Form, target, elm)
		}
		return v.execAssign(target, alID, rhs)
	}
	return v.assignCallPropResultInFrame(f, idx, sub, rhs)
}

// --- 命令 ----------------------------------------------------------------

func (v *VM) execCallCommand(elm []int32, alID, retForm int32, args []Value) error {
	frameIdx, tail, ok := v.callHeadFrame(elm)
	if !ok || len(v.callStack) == 0 {
		v.pushDefaultForRet(retForm)
		return nil
	}
	f := v.callStack[frameIdx]
	if len(tail) == 0 {
		v.pushDefaultForRet(retForm)
		return nil
	}
	switch tail[0] {
	case ELM_CALL_L:
		sub := tail[1:]
		if len(sub) == 0 {
			v.pushDefaultForRet(retForm)
			return nil
		}
		if len(sub) >= 2 && isArrayMarker(sub[0]) {
			idx := sub[1]
			if alID == 1 {
				var rhs int32
				if len(args) > 0 {
					if n, isInt := args[0].AsI64(); isInt {
						rhs = int32(n)
					}
				}
				if idx >= 0 && int(idx) < len(f.IntArgs) {
					f.IntArgs[idx] = rhs
				}
				v.pushDefaultForRet(retForm)
			} else {
				var val int32
				if idx >= 0 && int(idx) < len(f.IntArgs) {
					val = f.IntArgs[idx]
				}
				v.pushInt(val)
			}
			return nil
		}
		return v.callListIntCommand(f, sub[0], alID, retForm, args)
	case ELM_CALL_K:
		sub := tail[1:]
		if len(sub) == 0 {
			v.pushDefaultForRet(retForm)
			return nil
		}
		if len(sub) >= 2 && isArrayMarker(sub[0]) {
			idx := sub[1]
			val := ""
			if idx >= 0 && int(idx) < len(f.StrArgs) {
				val = f.StrArgs[idx]
			}
			if len(sub) == 2 {
				if alID == 1 {
					rhs := ""
					if len(args) > 0 {
						rhs, _ = args[0].AsStr()
					}
					if idx >= 0 && int(idx) < len(f.StrArgs) {
						f.StrArgs[idx] = rhs
					}
					v.pushDefaultForRet(retForm)
				} else {
					v.pushStr(val)
				}
			} else {
				v.evalStrCommand(val, sub[2], args, sub[3:], alID, retForm)
			}
			return nil
		}
		return v.callListStrCommand(f, sub[0], alID, retForm, args)
	}
	if ElementOwner(tail[0]) != OwnerCallProp {
		return fmt.Errorf("unsupported CALL command chain %v", elm)
	}
	propID := ElementCode(tail[0])
	idx, found := findCallPropIndexInFrame(f, propID)
	if !found {
		return fmt.Errorf("missing CALL_PROP command id=%d for %v", propID, elm)
	}
	return v.execCallPropCommandInFrame(f, idx, tail[1:], alID, retForm, args)
}

func (v *VM) callListIntCommand(f *CallFrame, op int32, alID, retForm int32, args []Value) error {
	switch op {
	case IntlistopInit:
		f.IntArgs = make([]int32, v.callFlagCount)
	case IntlistopResize:
		newLen := 0
		if len(args) > 0 {
			if n, ok := args[0].AsI64(); ok && n > 0 {
				newLen = int(n)
			}
		}
		// 上限保护：CALL_FLAG.CNT 之外脚本可任意 RESIZE，损坏场景会爆内存；
		// 与 int_list 表单同一上限（见 lists.go 的 flagListResizeMax 口径）。
		if newLen > 1000000 {
			newLen = 1000000
		}
		for len(f.IntArgs) < newLen {
			f.IntArgs = append(f.IntArgs, 0)
		}
		f.IntArgs = f.IntArgs[:newLen]
	case IntlistopGetSize:
		v.pushInt(int32(len(f.IntArgs)))
	case IntlistopClear:
		var start int64
		end := start
		if len(args) > 0 {
			start, _ = args[0].AsI64()
			end = start
		}
		if len(args) > 1 {
			end, _ = args[1].AsI64()
		}
		var value int32
		if alID != 0 && len(args) > 2 {
			if n, ok := args[2].AsI64(); ok {
				value = int32(n)
			}
		}
		if start <= end {
			for i := start; i <= end; i++ {
				if i >= 0 && i < int64(len(f.IntArgs)) {
					f.IntArgs[i] = value
				}
			}
		}
	case IntlistopSets:
		var start int64
		if len(args) > 0 {
			start, _ = args[0].AsI64()
		}
		for off, a := range args {
			if off == 0 {
				continue
			}
			i := start + int64(off-1)
			if i >= 0 && i < int64(len(f.IntArgs)) {
				if n, ok := a.AsI64(); ok {
					f.IntArgs[i] = int32(n)
				}
			}
		}
	default:
		v.pushDefaultForRet(retForm)
	}
	return nil
}

func (v *VM) callListStrCommand(f *CallFrame, op int32, alID, retForm int32, args []Value) error {
	switch op {
	case StrlistopInit:
		f.StrArgs = make([]string, v.callFlagCount)
	case StrlistopResize:
		newLen := 0
		if len(args) > 0 {
			if n, ok := args[0].AsI64(); ok && n > 0 {
				newLen = int(n)
			}
		}
		if newLen > 1000000 {
			newLen = 1000000
		}
		for len(f.StrArgs) < newLen {
			f.StrArgs = append(f.StrArgs, "")
		}
		f.StrArgs = f.StrArgs[:newLen]
	case StrlistopGetSize:
		v.pushInt(int32(len(f.StrArgs)))
	default:
		v.pushDefaultForRet(retForm)
	}
	return nil
}
