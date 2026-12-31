package vm

// 属性寻址与用户属性读写（spec 03 §5）。
//
// 元素链用 int32 序列表达属性：首元素是 owner/form，后续是选择器与下标。
// VM 只处理四类 owner：
//
//	0    FORM      → 交给表单分派（STAGE[1].OBJECT[3].X）
//	125  CALL_PROP → 当前调用帧的形参（CD_DEC_PROP 声明 / CD_ARG 写入）
//	126  USER_CMD  → 用户命令入口（压帧执行脚本过程）
//	127  USER_PROP → VM 自己的属性表（GLOBAL.A、场景局部变量）
//
// 多级属性用 32 位 FNV-1（先异或后乘）压成一个键存进同一张 map，与参考
// 实现一致：换成嵌套 map 会让存档的字段顺序与旧版不同。

import (
	"fmt"
	"strconv"
)

// fnv31 是原引擎的链键算法。
func fnv31(parts []int32) int32 {
	h := uint32(0x811C9DC5)
	for _, p := range parts {
		h ^= uint32(p)
		h *= 0x01000193
	}
	return int32(h)
}

func isArrayMarker(code int32) bool {
	return code == ElmArray
}

func extractArrayIndex(elm []int32) (int32, bool) {
	if len(elm) >= 3 && isArrayMarker(elm[1]) && elm[2] >= 0 {
		return elm[2], true
	}
	return 0, false
}

// --- 属性读取 ---------------------------------------------------------------

func (v *VM) execProperty(elm []int32) error {
	if len(elm) == 0 {
		v.pushInt(0)
		return nil
	}
	// CALL 头（FM_CALL/FM_CALLLIST/GLOBAL.CUR_CALL）是 VM 级寻址，
	// 必须在表单分派之前拦截（见 callhead.go）。
	if isCallHead(elm[0]) {
		return v.execCallProperty(elm)
	}
	head := elm[0]
	switch owner := ElementOwner(head); owner {
	case OwnerCallProp:
		propID := ElementCode(head)
		idx, ok := v.findCallPropIndex(propID)
		if !ok {
			// 形参不存在：原实现报错；这里推默认值让脚本继续（损坏场景不应
			// 让整部作品卡死），但错误仍记录于 unknownForms。
			v.unknownForm(propID, "exec_property")
			v.pushDefaultForRet(v.cfg.FmInt)
			return nil
		}
		if v.pushCallPropFast(idx, elm[1:]) {
			return nil
		}
		v.pushCallPropResult(idx, elm[1:], elm)
		return nil
	case OwnerUserProp:
		propID := ElementCode(head)
		cell := v.userPropCell(propID)
		v.pushUserPropCellResult(cell, elm[1:], elm)
		return nil
	case OwnerCallCmd, OwnerUserCmd:
		// 命令形态的 owner 不能当属性读。
		return fmt.Errorf("unsupported property owner %d for element %v", owner, elm)
	case OwnerForm:
		// Rust exec_property 顺序：legacy WORLD → global indexed list 直派 → 父槽 → 紧凑合成 → 普通分派。
		// 直派门控必须显式存在：A..G/X/Z/S/M/NAMAE 的 [head,ARRAY,…] 链在
		// cmd_global.cpp 里先于对象/父槽解析，省略这层会让后续父槽/紧凑改动
		// 有机会把 B[43] 这类链改写成别的语义（Rust vm.rs:7732）。
		if rewritten := v.legacyWorldChain(elm); rewritten != nil {
			return v.execProperty(rewritten)
		}
		if v.isGlobalIndexedListChain(elm) {
			return v.dispatchProperty(elm)
		}
		if v.tryParentSlotProperty(elm) {
			return nil
		}
		if synthetic := v.tryCompactObjectChain(elm, false); synthetic != nil {
			if err := v.dispatchProperty(synthetic); err != nil {
				return err
			}
			v.updateCompactContextFromObjectDispatchChain(synthetic)
			return nil
		}
		return v.dispatchProperty(elm)
	}
	return fmt.Errorf("unsupported property owner %d for element %v", ElementOwner(head), elm)
}

// dispatchProperty 交给表单读属性，并把返回值物化到 VM 栈。
func (v *VM) dispatchProperty(elm []int32) error {
	formID := v.canonicalRuntimeFormID(uint32(elm[0]))
	v.vmCall = &CallMeta{Element: elm, AlID: 0, RetForm: int64(v.cfg.FmInt)}
	handled := v.host.DispatchForm(formID, nil)
	v.vmCall = nil
	if !handled {
		// 未知属性读：推默认值继续（见 dispatchCommand 的容错说明），
		// 不让一条冷门属性把整部作品卡死在标题。
		v.unknownForm(int32(formID), "property:"+fmt.Sprint(elm))
		v.pushInt(0)
		return nil
	}
	if v.host.StackLen() == 0 {
		v.pushDefaultForRet(v.cfg.FmInt)
		return nil
	}
	val, ok := v.host.StackPop()
	if !ok {
		v.pushDefaultForRet(v.cfg.FmInt)
		return nil
	}
	// Rust exec_property 用 push_return_value_raw 按返回值的实际形态压栈：
	// 属性读没有 retForm 操作数，形态由被读属性决定。旧实现以 FM_INT
	// 物化会把字符串/元素属性读压成 int 0，后续 popStr/popElement 立即
	// 在空栈上 underflow（00grp36 真实触发形态）。
	v.pushReturnValueRaw(val)
	return nil
}

// --- 属性写入 ---------------------------------------------------------------

func (v *VM) execAssign(elm []int32, alID int32, rhs Value) error {
	if len(elm) == 0 {
		return nil
	}
	if v.assignDepth > 64 {
		return fmt.Errorf("assign recursion too deep at %v", elm)
	}
	v.assignDepth++
	defer func() { v.assignDepth-- }()
	if isCallHead(elm[0]) {
		return v.execCallAssign(elm, alID, rhs)
	}
	head := elm[0]
	switch owner := ElementOwner(head); owner {
	case OwnerUserProp:
		propID := ElementCode(head)
		// `A[-1] = x` 是"不作为"：原实现直接忽略，不重建根。
		if len(elm) >= 3 && isArrayMarker(elm[1]) && elm[2] < 0 {
			return nil
		}
		if v.execUserPropListCommand(propID, elm[1:], alID, v.cfg.FmVoid, []Value{rhs}) {
			return nil
		}
		idx, hasIdx := extractArrayIndex(elm)
		cell := v.userPropCell(propID)
		v.assignUserProp(propID, cell, idx, hasIdx, rhs)
		return nil
	case OwnerCallProp:
		propID := ElementCode(head)
		idx, ok := v.findCallPropIndex(propID)
		if !ok {
			return fmt.Errorf("missing direct CALL_PROP assign id=%d for %v", propID, elm)
		}
		if composed := v.composeCallPropTail(idx, elm[1:]); composed != nil {
			return v.execAssign(composed, alID, rhs)
		}
		return v.assignCallPropResult(idx, elm[1:], rhs)
	case OwnerForm:
		// Rust exec_assign 顺序：legacy WORLD → global indexed list 直派 → 父槽 → 紧凑合成 → 普通分派。
		if rewritten := v.legacyWorldChain(elm); rewritten != nil {
			if err := v.execAssign(rewritten, alID, rhs); err != nil {
				return err
			}
			v.syncLegacyWorldsFromFront()
			return nil
		}
		if v.isGlobalIndexedListChain(elm) {
			return v.dispatchAssign(elm, alID, rhs)
		}
		if v.tryParentSlotAssign(elm, rhs) {
			return nil
		}
		if synthetic := v.tryCompactObjectChain(elm, true); synthetic != nil {
			if err := v.dispatchAssign(synthetic, alID, rhs); err != nil {
				return err
			}
			v.updateCompactContextFromObjectDispatchChain(synthetic)
			return nil
		}
		return v.dispatchAssign(elm, alID, rhs)
	case OwnerCallCmd:
		return fmt.Errorf("invalid CALL_CMD owner: raw_head=%d cmd_no=%d", head, ElementCode(head))
	case OwnerUserCmd:
		return v.dispatchOwnerCommand(owner, head, v.cfg.FmVoid, []Value{rhs})
	}
	return fmt.Errorf("unsupported assignment owner %d for element %v", ElementOwner(head), elm)
}

func (v *VM) dispatchAssign(elm []int32, alID int32, rhs Value) error {
	formID := v.canonicalRuntimeFormID(uint32(elm[0]))
	v.vmCall = &CallMeta{Element: elm, AlID: int64(alID), RetForm: int64(v.cfg.FmVoid)}
	handled := v.host.DispatchForm(formID, []Value{rhs})
	v.vmCall = nil
	if !handled {
		// 未知属性写：静默跳过（栈在 assign 语义下无需留值）。
		v.unknownForm(int32(formID), "assign:"+fmt.Sprint(elm))
		return nil
	}
	v.host.StackClear()
	return nil
}

// --- 命令分派 ---------------------------------------------------------------

func (v *VM) execCommand(elm []int32, alID, retForm int32, args []Value) error {
	if len(elm) == 0 {
		v.pushDefaultForRet(retForm)
		return nil
	}
	if v.commandDepth > 64 {
		v.pushDefaultForRet(retForm)
		return fmt.Errorf("command recursion too deep at %v", elm)
	}
	v.commandDepth++
	defer func() { v.commandDepth-- }()
	if isCallHead(elm[0]) {
		return v.execCallCommand(elm, alID, retForm, args)
	}
	head := elm[0]
	switch owner := ElementOwner(head); owner {
	case OwnerCallProp:
		propID := ElementCode(head)
		idx, ok := v.findCallPropIndex(propID)
		if !ok {
			v.pushDefaultForRet(retForm)
			return nil
		}
		return v.execCallPropCommand(idx, elm[1:], alID, retForm, args)
	case OwnerUserProp:
		propID := ElementCode(head)
		if v.execUserPropListCommand(propID, elm[1:], alID, retForm, args) {
			return nil
		}
		cell := v.userPropCell(propID)
		if composed := v.composeUserPropTail(propID, elm[1:], elm); composed != nil {
			return v.execCommand(composed, alID, retForm, args)
		}
		if cell.Form == v.cfg.FmStr && len(elm) == 2 {
			v.evalStrCommand(cell.StrValue, elm[1], args, nil, alID, retForm)
			return nil
		}
		v.pushDefaultForRet(retForm)
		return nil
	case OwnerForm:
		// Rust exec_command_element 顺序：legacy WORLD → global indexed list 直派 →
		// 紧凑合成 → VM 内建场景表单 → 普通分派。
		if rewritten := v.legacyWorldChain(elm); rewritten != nil {
			if err := v.execCommand(rewritten, alID, retForm, args); err != nil {
				return err
			}
			v.syncLegacyWorldsFromFront()
			return nil
		}
		if v.isGlobalIndexedListChain(elm) {
			return v.dispatchCommand(elm, alID, retForm, args)
		}
		if synthetic := v.tryCompactObjectChain(elm, true); synthetic != nil {
			if err := v.dispatchCommand(synthetic, alID, retForm, args); err != nil {
				return err
			}
			v.updateCompactContextFromObjectDispatchChain(synthetic)
			return nil
		}
		// GLOBAL.JUMP/FARCALL 与 SYSCOM.CALL_EX 是 VM 层拦截（Rust
		// exec_builtin_scene_form），不走宿主表单分派：它们要换场景流并维护返回栈。
		if handled, err := v.execBuiltinSceneForm(elm, alID, retForm, args); handled {
			return err
		}
		return v.dispatchCommand(elm, alID, retForm, args)
	case OwnerUserCmd, OwnerCallCmd:
		return v.dispatchOwnerCommand(owner, head, retForm, args)
	}
	return fmt.Errorf("unsupported command owner %d for element %v", ElementOwner(head), elm)
}

func (v *VM) dispatchCommand(elm []int32, alID, retForm int32, args []Value) error {
	formID := v.canonicalRuntimeFormID(uint32(elm[0]))
	host := v.host
	v.vmCall = &CallMeta{Element: elm, AlID: int64(alID), RetForm: int64(retForm)}
	handled := host.DispatchForm(formID, args)
	v.vmCall = nil
	if !handled {
		// 未处理命令容错（与 execProperty 缺失 CALL_PROP 推默认值同策）：
		// 记录后按 retForm 推默认值继续执行。理由：发行包脚本常含当前
		// 移植未覆盖的冷门表单（新版引擎命令、特定作品扩展），原版在
		// 桌面程序里也只是无操作/断言；让一条命令杀掉整个会话的代价
		// 远大于跳过它。结构性错误（owner 非法、栈下溢等）仍走 error。
		v.unknownForm(int32(formID), "command:"+fmt.Sprint(elm))
		v.pushDefaultForRet(retForm)
		return nil
	}
	if retForm == v.cfg.FmVoid {
		host.StackClear()
		return nil
	}
	if host.StackLen() > 0 {
		return v.takeCtxReturn(retForm)
	}
	if host.WaitPoll() {
		// 命令开启等待：返回值挂起，等 wait 结束后的第一步补 push。
		if len(v.callStack) > 0 {
			v.callStack[len(v.callStack)-1].DelayedRetForm = retForm
		} else {
			v.delayedRetForm = retForm
		}
		return nil
	}
	v.pushDefaultForRet(retForm)
	return nil
}

// --- 用户属性 ---------------------------------------------------------------

func (v *VM) userPropCell(propID int32) *UserPropCell {
	if c, ok := v.userProps[uint16(propID)]; ok && c != nil {
		return c
	}
	declForm, declSize := v.userPropDecl(propID)
	cell := newUserPropCell(propID, declForm, declSize)
	v.userProps[uint16(propID)] = &cell
	return &cell
}

// userPropDecl 返回属性声明 (form, size)。
//
// 查询顺序（与原实现一致）：
//  1. 包级 INC_PROP 表（跨场景共享的属性）；
//  2. 当前场景自己的 scn_prop_list（编号减去包级条数）；
//  3. 都没有 → LIST/0。
func (v *VM) userPropDecl(propID int32) (int32, int) {
	if v.scenes != nil {
		if form, size, ok := v.scenes.IncProp(int(propID)); ok && propID >= 0 {
			if size < 0 {
				size = 0
			}
			return form, int(size)
		}
		incCount := v.scenes.IncPropCount()
		localIdx := propID - int32(incCount)
		if localIdx >= 0 {
			// 场景局部属性声明只有 (form,size)，没有"是否存在"标记；
			// form=0 且 size=0 视为未声明。
			form, size := v.sceneLocalPropDecl(int(localIdx))
			if form != 0 || size != 0 {
				return form, size
			}
		}
	}
	return FM_LIST, 0
}

func (v *VM) sceneLocalPropDecl(idx int) (int32, int) {
	if v.stream == nil {
		return 0, 0
	}
	h := &v.stream.Header
	if idx < 0 || idx >= int(h.ScnPropCnt) {
		return 0, 0
	}
	off := int(h.ScnPropListOfs) + idx*8
	chunk := v.stream.Chunk
	if off < 0 || off+8 > len(chunk) {
		return 0, 0
	}
	form := int32(uint32(chunk[off]) | uint32(chunk[off+1])<<8 | uint32(chunk[off+2])<<16 | uint32(chunk[off+3])<<24)
	size := int32(uint32(chunk[off+4]) | uint32(chunk[off+5])<<8 | uint32(chunk[off+6])<<16 | uint32(chunk[off+7])<<24)
	if size < 0 {
		size = 0
	}
	return form, int(size)
}

func newUserPropCell(propID, form int32, size int) UserPropCell {
	if size < 0 {
		size = 0
	}
	elm := []int32{ElementCreate(OwnerUserProp, 0, propID)}
	switch form {
	case FM_INT:
		return UserPropCell{Form: FM_INT, Element: elm}
	case FM_STR:
		return UserPropCell{Form: FM_STR, Element: elm}
	case FM_INTLIST:
		return UserPropCell{Form: FM_INTLIST, Element: elm, IntList: make([]int32, size)}
	case FM_STRLIST:
		return UserPropCell{Form: FM_STRLIST, Element: elm, StrList: make([]string, size)}
	case FM_LIST:
		items := make([]UserPropCell, size)
		for i := range items {
			items[i] = UserPropCell{
				Form:    FM_LIST,
				Element: []int32{ElementCreate(OwnerUserProp, 0, propID), ElmArray, int32(i)},
			}
		}
		return UserPropCell{Form: FM_LIST, Element: elm, ListItems: items}
	}
	return UserPropCell{Form: form, Element: elm}
}

func (v *VM) pushUserPropCellResult(cell *UserPropCell, sub []int32, fullElm []int32) {
	if len(sub) == 1 && isArrayMarker(sub[0]) {
		sub = nil
	}
	switch cell.Form {
	case FM_INT:
		if len(sub) == 0 {
			v.pushInt(cell.IntValue)
			return
		}
	case FM_STR:
		if len(sub) == 0 {
			v.pushStr(cell.StrValue)
			return
		}
		op := sub[0]
		var params []int32
		if len(sub) > 1 {
			params = sub[1:]
		}
		v.evalStrOp(cell.StrValue, op, "", params, 0, v.cfg.FmStr)
		return
	case FM_INTLIST:
		v.intListDispatchRead(cell.IntList, sub, cell.Element)
		return
	case FM_STRLIST:
		v.strListRead(cell.StrList, sub, cell.Element)
		return
	case FM_INTREF, FM_STRREF, FM_INTLISTREF, FM_STRLISTREF:
		v.pushElement(cell.Element)
		return
	}
	// LIST：`PROP[3]` 取第 3 个槽再递归。
	if len(sub) >= 2 && isArrayMarker(sub[0]) {
		i := sub[1]
		if i < 0 {
			i = 0
		}
		for len(cell.ListItems) <= int(i) {
			cell.ListItems = append(cell.ListItems, UserPropCell{
				Form:    FM_LIST,
				Element: []int32{ElementCreate(OwnerUserProp, 0, ElementCode(fullElm[0])), ElmArray, int32(len(cell.ListItems))},
			})
		}
		v.pushUserPropCellResult(&cell.ListItems[i], sub[2:], fullElm)
		return
	}
	v.pushElement(cell.Element)
}

func (v *VM) assignUserProp(propID int32, cell *UserPropCell, arrayIdx int32, hasIdx bool, rhs Value) {
	u := rhs.Unwrap()
	if !hasIdx {
		*cell = userPropCellFromValue(u, cell.Form, cell.Element, propID)
		return
	}
	i := int(arrayIdx)
	switch cell.Form {
	case FM_INTLIST:
		if i >= 0 && i < len(cell.IntList) {
			if n, ok := u.AsI64(); ok {
				cell.IntList[i] = int32(n)
			}
		}
	case FM_STRLIST:
		if i >= 0 && i < len(cell.StrList) {
			if s, ok := u.AsStr(); ok {
				cell.StrList[i] = s
			}
		}
	default:
		// 下标写进 LIST 槽位（Rust assign_user_prop 的 else 分支）：标量根
		// 形态（FM_INT/FM_STR）保持不变，值落在 list_items[i]。
		for len(cell.ListItems) <= i {
			cell.ListItems = append(cell.ListItems, UserPropCell{
				Form:    FM_LIST,
				Element: []int32{ElementCreate(OwnerUserProp, 0, propID), ElmArray, int32(len(cell.ListItems))},
			})
		}
		slotElm := []int32{ElementCreate(OwnerUserProp, 0, propID), ElmArray, arrayIdx}
		cell.ListItems[i] = userPropCellFromValue(u, FM_LIST, slotElm, propID)
	}
}

func (v *VM) intListDispatchRead(vals []int32, sub []int32, fallbackElm []int32) {
	if len(sub) == 1 && isArrayMarker(sub[0]) {
		sub = nil
	}
	if len(sub) == 0 {
		v.pushElement(fallbackElm)
		return
	}
	if len(sub) >= 2 && isArrayMarker(sub[0]) {
		i := int(sub[1])
		if len(sub) == 2 {
			if i >= 0 && i < len(vals) {
				v.pushInt(vals[i])
			} else {
				v.pushInt(0)
			}
			return
		}
	}
	if len(sub) >= 1 {
		if bw := intlistBitWidth(sub[0]); bw > 0 && len(sub) >= 3 && isArrayMarker(sub[1]) {
			v.pushInt(intlistBitGet(vals, bw, int(sub[2])))
			return
		}
	}
	if len(sub) == 1 && sub[0] == IntlistopGetSize {
		v.pushInt(int32(len(vals)))
		return
	}
	composed := make([]int32, 0, len(fallbackElm)+len(sub))
	composed = append(composed, fallbackElm...)
	composed = append(composed, sub...)
	v.pushElement(composed)
}

func intlistBitWidth(op int32) int32 {
	switch op {
	case IntlistopBit:
		return 1
	case IntlistopBit2:
		return 2
	case IntlistopBit4:
		return 4
	case IntlistopBit8:
		return 8
	case IntlistopBit16:
		return 16
	}
	return 32
}

func intlistBitGet(vals []int32, bit int32, idx int) int32 {
	if bit <= 0 || idx < 0 {
		return 0
	}
	if bit == 32 {
		if idx < len(vals) {
			return vals[idx]
		}
		return 0
	}
	per := 32 / bit
	w := idx / int(per)
	if w >= len(vals) {
		return 0
	}
	shift := uint((idx % int(per)) * int(bit))
	mask := (uint32(1) << uint(bit)) - 1
	return int32((uint32(vals[w]) >> shift) & mask)
}

// execUserPropListCommand 处理 INTLIST/STRLIST 的命令形式（Rust
// exec_user_prop_list_command 同构）：BIT 前缀在 execIntListCommand 内拆，
// INIT 额外把根槽形态/元素重置为声明形态。
func (v *VM) execUserPropListCommand(propID int32, sub []int32, alID, retForm int32, args []Value) bool {
	if len(sub) == 0 {
		return false
	}
	cell := v.userPropCell(propID)
	declForm, declSize := v.userPropDecl(propID)
	switch cell.Form {
	case FM_INTLIST:
		handled := v.execIntListCommand(&cell.IntList, cell.Element, declSize, sub, alID, retForm, args)
		if handled {
			if _, op := splitIntListBit(sub); len(op) == 1 && op[0] == IntlistopInit {
				cell.Form = declForm
				cell.Element = defaultUserPropElement(propID)
			}
		}
		return handled
	case FM_STRLIST:
		handled := v.execStrListCommand(&cell.StrList, cell.Element, declSize, sub, alID, retForm, args)
		if handled && len(sub) == 1 && sub[0] == StrlistopInit {
			cell.Form = declForm
			cell.Element = defaultUserPropElement(propID)
		}
		return handled
	}
	return false
}

// splitIntListBit 拆 BIT/BIT2/BIT4/BIT8/BIT16 前缀：无前缀时 bit=32、op=sub。
func splitIntListBit(sub []int32) (bit int32, op []int32) {
	if len(sub) == 0 {
		return 32, sub
	}
	switch sub[0] {
	case IntlistopBit:
		return 1, sub[1:]
	case IntlistopBit2:
		return 2, sub[1:]
	case IntlistopBit4:
		return 4, sub[1:]
	case IntlistopBit8:
		return 8, sub[1:]
	case IntlistopBit16:
		return 16, sub[1:]
	}
	return 32, sub
}

// getUserIntListValue 按位宽读（Rust get_user_int_list_value）：越界返回 false。
func getUserIntListValue(vals []int32, bit, idx int32) (int32, bool) {
	if idx < 0 {
		return 0, false
	}
	if bit == 32 {
		if int(idx) < len(vals) {
			return vals[idx], true
		}
		return 0, false
	}
	per := 32 / bit
	w := int(idx) / int(per)
	if w >= len(vals) {
		return 0, false
	}
	shift := uint((idx % per) * bit)
	mask := (uint32(1) << uint(bit)) - 1
	return int32((uint32(vals[w]) >> shift) & mask), true
}

func argAsI64(args []Value, i int, fallback int64) int64 {
	if i < len(args) {
		if n, ok := args[i].AsI64(); ok {
			return n
		}
	}
	return fallback
}

// execIntListCommand 执行 INTLIST 命令（BIT 前缀已在此拆分）。
// 命令路径写越界一律丢弃（Rust get_mut 语义），读命中与否互斥压栈（值 XOR 默认值）。
func (v *VM) execIntListCommand(list *[]int32, element []int32, declSize int, sub []int32, alID, retForm int32, args []Value) bool {
	bit, op := splitIntListBit(sub)
	if len(op) >= 2 && isArrayMarker(op[0]) {
		idx := op[1]
		if alID == 0 {
			if n, ok := getUserIntListValue(*list, bit, idx); ok {
				v.pushInt(n)
			} else {
				v.pushDefaultForRet(retForm)
			}
		} else {
			setUserIntListValue(*list, bit, idx, int32(argAsI64(args, 0, 0)))
			v.pushDefaultForRet(retForm)
		}
		return true
	}
	if len(op) == 1 {
		switch op[0] {
		case IntlistopInit:
			n := declSize
			if n < 0 {
				n = 0
			}
			*list = make([]int32, n)
			v.pushDefaultForRet(retForm)
			return true
		case IntlistopResize:
			n := argAsI64(args, 0, 0)
			if n < 0 {
				n = 0
			}
			v.resizeInt32List(list, int(n))
			v.pushDefaultForRet(retForm)
			return true
		case IntlistopGetSize:
			v.pushInt(int32(len(*list)) * (32 / bit))
			return true
		case IntlistopClear:
			start := argAsI64(args, 0, 0)
			end := argAsI64(args, 1, start)
			var value int32
			if alID != 0 && len(args) > 2 {
				value = int32(argAsI64(args, 2, 0))
			}
			if start <= end && len(*list) > 0 {
				// 只遍历合法下标区间（立即数填值与 Rust 全区间循环等价、上界有界）。
				per := int64(32 / bit)
				lo := start
				if lo < 0 {
					lo = 0
				}
				hi := end
				if maxIdx := int64(len(*list))*per - 1; hi > maxIdx {
					hi = maxIdx
				}
				for i := lo; i <= hi; i++ {
					setUserIntListValue(*list, bit, int32(i), value)
				}
			}
			v.pushDefaultForRet(retForm)
			return true
		case IntlistopSets:
			idx := int32(argAsI64(args, 0, 0))
			if len(args) > 1 {
				for _, a := range args[1:] {
					n, _ := a.AsI64()
					setUserIntListValue(*list, bit, idx, int32(n))
					if idx < 2147483647 {
						idx++
					}
				}
			}
			v.pushDefaultForRet(retForm)
			return true
		}
	}
	// 未命中任何操作：不压栈、返回未处理（Rust exec_user_prop_list_command
	// handled=false），由调用方按形态补默认值/透传赋值，绝不能在此多压元素。
	return false
}

// execStrListCommand 执行 STRLIST 命令：写越界丢弃、无自动扩容；读值与默认互斥压栈。
func (v *VM) execStrListCommand(list *[]string, element []int32, declSize int, sub []int32, alID, retForm int32, args []Value) bool {
	if len(sub) >= 2 && isArrayMarker(sub[0]) {
		idx := sub[1]
		inRange := idx >= 0 && int(idx) < len(*list)
		var val string
		if inRange {
			val = (*list)[idx]
		}
		if len(sub) == 2 {
			if alID == 0 {
				if inRange {
					v.pushStr(val)
				} else {
					v.pushDefaultForRet(retForm)
				}
			} else {
				if inRange {
					s, _ := args0Str(args)
					(*list)[idx] = s
				}
				v.pushDefaultForRet(retForm)
			}
		} else if inRange {
			v.evalStrCommand(val, sub[2], args, sub[3:], alID, retForm)
		} else {
			v.pushDefaultForRet(retForm)
		}
		return true
	}
	if len(sub) == 1 {
		switch sub[0] {
		case StrlistopInit:
			n := declSize
			if n < 0 {
				n = 0
			}
			*list = make([]string, n)
			v.pushDefaultForRet(retForm)
			return true
		case StrlistopResize:
			n := argAsI64(args, 0, 0)
			if n < 0 {
				n = 0
			}
			resizeStringList(list, int(n))
			v.pushDefaultForRet(retForm)
			return true
		case StrlistopGetSize:
			v.pushInt(int32(len(*list)))
			return true
		}
	}
	// 未命中任何操作：不压栈、返回未处理（Rust exec_user_prop_list_command
	// handled=false），由调用方按形态补默认值/透传赋值，绝不能在此多压元素。
	return false
}

func args0Str(args []Value) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	return args[0].AsStr()
}

func (v *VM) resizeInt32List(list *[]int32, n int) {
	if n < 0 {
		n = 0
	}
	if n <= len(*list) {
		*list = (*list)[:n]
		return
	}
	grown := make([]int32, n)
	copy(grown, *list)
	*list = grown
}

func resizeStringList(list *[]string, n int) {
	if n < 0 {
		n = 0
	}
	if n <= len(*list) {
		*list = (*list)[:n]
		return
	}
	grown := make([]string, n)
	copy(grown, *list)
	*list = grown
}

func (v *VM) isDirectValueForm(form int32) bool {
	return form == v.cfg.FmInt || form == v.cfg.FmStr ||
		form == v.cfg.FmIntList || form == v.cfg.FmStrList
}

func defaultUserPropElement(propID int32) []int32 {
	return []int32{ElementCreate(OwnerUserProp, 0, propID)}
}

func defaultUserPropSlotElement(propID int32, idx int32) []int32 {
	return []int32{ElementCreate(OwnerUserProp, 0, propID), ElmArray, idx}
}

// composeUserPropTail 与 Rust compose_user_prop_tail 同构。三个守卫缺一不可：
// 直值形态不组合、默认根元素不组合、LIST 槽位走槽元素——缺守卫时
// cell.Element 为自身默认元素会拼出与原链相同的链，execCommand 无限递归
// 栈溢出（KMMC 开局过渡场景真实触发过）。
func (v *VM) composeUserPropTail(propID int32, sub []int32, fullElm []int32) []int32 {
	if len(sub) == 0 || (len(sub) == 1 && isArrayMarker(sub[0])) {
		return nil
	}
	cell := v.userPropCell(propID)
	if v.isDirectValueForm(cell.Form) {
		return nil
	}
	// LIST 槽位：sub 形如 [ARRAY, idx, rest...]
	if len(sub) >= 2 && isArrayMarker(sub[0]) && sub[1] >= 0 {
		idx := sub[1]
		rest := sub[2:]
		if int(idx) < len(cell.ListItems) {
			slot := &cell.ListItems[idx]
			if len(slot.Element) == 0 || sameElement(slot.Element, defaultUserPropSlotElement(propID, idx)) {
				return nil
			}
			if len(rest) == 0 || v.isDirectValueForm(slot.Form) {
				return slot.Element
			}
			out := make([]int32, 0, len(slot.Element)+len(rest))
			out = append(out, slot.Element...)
			out = append(out, rest...)
			if sameElement(out, fullElm) {
				return nil
			}
			return out
		}
		return nil
	}
	if len(cell.Element) == 0 || sameElement(cell.Element, defaultUserPropElement(propID)) {
		return nil
	}
	out := make([]int32, 0, len(cell.Element)+len(sub))
	out = append(out, cell.Element...)
	out = append(out, sub...)
	if sameElement(out, fullElm) {
		return nil
	}
	return out
}

// --- 形参 -------------------------------------------------------------------

func (v *VM) currentFrame() *CallFrame {
	if len(v.callStack) == 0 {
		return nil
	}
	return v.callStack[len(v.callStack)-1]
}

func (v *VM) findCallPropIndex(propID int32) (int, bool) {
	f := v.currentFrame()
	if f == nil || propID < 0 || int(propID) >= len(f.UserProps) {
		return 0, false
	}
	return int(propID), true
}

// pushCallPropFastInFrame 是 pushCallPropFast 的按帧版本：CALLLIST[n]
// 访问非顶帧时按帧操作（见 callhead.go），顶层路径走同名包装。
func (v *VM) pushCallPropFastInFrame(f *CallFrame, idx int, sub []int32) bool {
	if f == nil || idx < 0 || idx >= len(f.UserProps) {
		return false
	}
	p := &f.UserProps[idx]
	plain := len(sub) == 0 || (len(sub) == 1 && isArrayMarker(sub[0]))
	switch p.Kind {
	case CPVInt:
		if plain {
			v.pushInt(p.VInt)
			return true
		}
	case CPVStr:
		if plain {
			v.pushStr(p.VStr)
			return true
		}
	case CPVIntList:
		if len(sub) >= 2 && isArrayMarker(sub[0]) && sub[1] >= 0 && len(sub) == 2 {
			i := int(sub[1])
			if i < len(p.VInts) {
				v.pushInt(p.VInts[i])
			} else {
				v.pushInt(0)
			}
			return true
		}
		if len(sub) == 1 && sub[0] == IntlistopGetSize {
			v.pushInt(int32(len(p.VInts)))
			return true
		}
	case CPVStrList:
		if len(sub) >= 2 && isArrayMarker(sub[0]) && sub[1] >= 0 && len(sub) == 2 {
			i := int(sub[1])
			if i < len(p.VStrs) {
				v.pushStr(p.VStrs[i])
			} else {
				v.pushStr("")
			}
			return true
		}
		if len(sub) == 1 && sub[0] == StrlistopGetSize {
			v.pushInt(int32(len(p.VStrs)))
			return true
		}
	}
	return false
}

func (v *VM) pushCallPropFast(idx int, sub []int32) bool {
	return v.pushCallPropFastInFrame(v.currentFrame(), idx, sub)
}

func (v *VM) pushCallPropResultInFrame(f *CallFrame, idx int, sub []int32, fullElm []int32) {
	if len(sub) == 1 && isArrayMarker(sub[0]) {
		sub = nil
	}
	if f == nil || idx < 0 || idx >= len(f.UserProps) {
		v.pushDefaultForRet(v.cfg.FmInt)
		return
	}
	p := &f.UserProps[idx]
	plain := len(sub) == 0
	switch p.Form {
	case v.cfg.FmInt:
		if plain && p.Kind == CPVInt {
			v.pushInt(p.VInt)
			return
		}
	case v.cfg.FmStr:
		if plain && p.Kind == CPVStr {
			v.pushStr(p.VStr)
			return
		}
		if len(sub) > 0 {
			var params []int32
			if len(sub) > 1 {
				params = sub[1:]
			}
			v.evalStrOp(p.VStr, sub[0], "", params, 0, v.cfg.FmStr)
			return
		}
	case v.cfg.FmIntList:
		v.intListDispatchRead(p.VInts, sub, p.Element)
		return
	case v.cfg.FmStrList:
		v.strListRead(p.VStrs, sub, p.Element)
		return
	case FM_INTREF, FM_STRREF:
		if plain {
			elm := p.EffectiveElement()
			if len(elm) == 0 || sameElement(elm, fullElm) || isDefaultCallPropElm(elm, p.PropID) {
				v.pushDefaultForRet(v.cfg.FmInt)
				return
			}
			v.pushElement(elm)
			return
		}
	case FM_INTLISTREF, FM_STRLISTREF:
		v.pushElement(p.EffectiveElement())
		return
	}
	v.pushElement(p.Element)
}

func (v *VM) strListRead(vals []string, sub []int32, fallbackElm []int32) {
	if len(sub) == 1 && isArrayMarker(sub[0]) {
		sub = nil
	}
	if len(sub) == 0 {
		v.pushElement(fallbackElm)
		return
	}
	if len(sub) >= 2 && isArrayMarker(sub[0]) {
		i := int(sub[1])
		var s string
		if i >= 0 && i < len(vals) {
			s = vals[i]
		}
		if len(sub) == 2 {
			v.pushStr(s)
			return
		}
		var params []int32
		if len(sub) > 3 {
			params = sub[3:]
		}
		v.evalStrOp(s, sub[2], "", params, 0, FM_STR)
		return
	}
	if len(sub) == 1 && sub[0] == StrlistopGetSize {
		v.pushInt(int32(len(vals)))
		return
	}
	v.pushElement(fallbackElm)
}

func sameElement(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isDefaultCallPropElm(elm []int32, propID int32) bool {
	return len(elm) == 1 && elm[0] == ElementCreate(OwnerCallProp, 0, propID)
}

// EffectiveElement 返回形参的实际引用目标（引用型形参优先取已绑定的链）。
func (p *CallProp) EffectiveElement() []int32 {
	if p.Kind == CPVElement && len(p.VElm) > 0 {
		return p.VElm
	}
	return p.Element
}

func (v *VM) pushCallPropResult(idx int, sub []int32, fullElm []int32) {
	v.pushCallPropResultInFrame(v.currentFrame(), idx, sub, fullElm)
}

func (v *VM) assignCallPropResultInFrame(f *CallFrame, idx int, sub []int32, rhs Value) error {
	if f == nil {
		return fmt.Errorf("call stack underflow assigning CALL_PROP")
	}
	p := &f.UserProps[idx]
	u := rhs.Unwrap()
	switch p.Form {
	case v.cfg.FmInt:
		if len(sub) == 0 && u.Kind == VInt {
			p.Kind = CPVInt
			p.VInt = int32(u.N)
			return nil
		}
	case v.cfg.FmStr:
		if len(sub) == 0 && u.Kind == VStr {
			p.Kind = CPVStr
			p.VStr = u.S
			return nil
		}
	case v.cfg.FmIntList:
		bit, index, ok := intlistAssignmentSubscript(sub)
		if !ok || u.Kind != VInt {
			return fmt.Errorf("unsupported call prop assign form=%d sub=%v", p.Form, sub)
		}
		if bit == 32 && index >= 0 {
			for len(p.VInts) <= int(index) {
				p.VInts = append(p.VInts, 0)
			}
			p.VInts[index] = int32(u.N)
			return nil
		}
		wordCount := int(index)/int(32/bit) + 1
		for len(p.VInts) < wordCount {
			p.VInts = append(p.VInts, 0)
		}
		setUserIntListValue(p.VInts, bit, index, int32(u.N))
		return nil
	case v.cfg.FmStrList:
		if len(sub) >= 2 && isArrayMarker(sub[0]) && u.Kind == VStr {
			idx2 := sub[1]
			if idx2 < 0 {
				idx2 = 0
			}
			for len(p.VStrs) <= int(idx2) {
				p.VStrs = append(p.VStrs, "")
			}
			p.VStrs[idx2] = u.S
			return nil
		}
	case FM_INTREF, FM_STRREF, FM_INTLISTREF, FM_STRLISTREF:
		if u.Kind != VElement {
			return fmt.Errorf("unsupported call prop assign form=%d sub=%v", p.Form, sub)
		}
		p.Element = u.Elm
		p.Kind = CPVElement
		p.VElm = u.Elm
		return nil
	}
	return fmt.Errorf("unsupported call prop assign form=%d sub=%v", p.Form, sub)
}

func intlistAssignmentSubscript(sub []int32) (bit int32, index int32, ok bool) {
	if len(sub) == 2 && isArrayMarker(sub[0]) {
		return 32, sub[1], true
	}
	if len(sub) == 3 && isArrayMarker(sub[1]) {
		if bw := intlistBitWidth(sub[0]); bw > 0 && bw != 32 {
			return bw, sub[2], true
		}
	}
	return 0, 0, false
}

func setUserIntListValue(vals []int32, bit, idx, val int32) {
	if idx < 0 {
		return
	}
	if bit == 32 {
		if int(idx) < len(vals) {
			vals[idx] = val
		}
		return
	}
	per := 32 / bit
	w := int(idx) / int(per)
	if w >= len(vals) {
		return
	}
	shift := uint((idx % per) * bit)
	mask := ((uint32(1) << uint(bit)) - 1) << shift
	encoded := (uint32(val) << shift) & mask
	vals[w] = int32((uint32(vals[w]) &^ mask) | encoded)
}

func (v *VM) assignCallPropResult(idx int, sub []int32, rhs Value) error {
	return v.assignCallPropResultInFrame(v.currentFrame(), idx, sub, rhs)
}

func (v *VM) composeCallPropTailInFrame(f *CallFrame, idx int, sub []int32) []int32 {
	if f == nil || idx < 0 || idx >= len(f.UserProps) {
		return nil
	}
	p := &f.UserProps[idx]
	if len(sub) == 0 || (len(sub) == 1 && isArrayMarker(sub[0])) {
		return nil
	}
	switch p.Form {
	case FM_INT, FM_STR, FM_INTLIST, FM_STRLIST, FM_INTREF, FM_STRREF, FM_INTLISTREF, FM_STRLISTREF:
		return nil
	}
	base := p.EffectiveElement()
	if len(base) == 0 || isDefaultCallPropElm(base, p.PropID) {
		// 默认元素自引用：组合会拼出与原链几乎相同的链并无限递归。
		return nil
	}
	out := make([]int32, 0, len(base)+len(sub))
	out = append(out, base...)
	out = append(out, sub...)
	return out
}

func (v *VM) composeCallPropTail(idx int, sub []int32) []int32 {
	return v.composeCallPropTailInFrame(v.currentFrame(), idx, sub)
}

func (v *VM) execCallPropCommandInFrame(f *CallFrame, idx int, sub []int32, alID, retForm int32, args []Value) error {
	if f == nil || idx < 0 || idx >= len(f.UserProps) {
		v.pushDefaultForRet(retForm)
		return nil
	}
	p := &f.UserProps[idx]
	if composed := v.composeCallPropTailInFrame(f, idx, sub); composed != nil {
		return v.execCommand(composed, alID, retForm, args)
	}
	switch p.Form {
	case v.cfg.FmInt:
		if len(sub) == 0 {
			if alID != 0 && len(args) > 0 {
				if n, ok := args[0].AsI64(); ok {
					p.Kind = CPVInt
					p.VInt = int32(n)
				}
				v.pushDefaultForRet(retForm)
				return nil
			}
			v.pushInt(p.VInt)
			return nil
		}
		v.pushElement(p.Element)
		return nil
	case v.cfg.FmStr:
		if len(sub) == 0 {
			if alID != 0 && len(args) > 0 {
				if s, ok := args[0].AsStr(); ok {
					p.Kind = CPVStr
					p.VStr = s
				}
				v.pushDefaultForRet(retForm)
				return nil
			}
			v.pushStr(p.VStr)
			return nil
		}
		v.evalStrCommand(p.VStr, sub[0], args, sub[1:], alID, retForm)
		return nil
	case v.cfg.FmIntList:
		// Rust exec_call_prop_command 每分支恰压一次：列表命令未命中时
		// 补元素恰一次，命中时绝不能再叠 falls-through 的 pushElement。
		if !v.execIntListCommand(&p.VInts, p.Element, p.DeclSize, sub, alID, retForm, args) {
			v.pushElement(p.Element)
		}
		return nil
	case v.cfg.FmStrList:
		if !v.execStrListCommand(&p.VStrs, p.Element, p.DeclSize, sub, alID, retForm, args) {
			v.pushElement(p.Element)
		}
		return nil
	case FM_INTREF, FM_STRREF, FM_INTLISTREF, FM_STRLISTREF:
		if len(sub) == 0 && alID == 0 {
			v.pushElement(p.EffectiveElement())
			return nil
		}
		if alID != 0 && len(args) > 0 {
			if elm, ok := args[0].AsElement(); ok {
				p.Element = elm
				p.Kind = CPVElement
				p.VElm = elm
				v.pushDefaultForRet(retForm)
				return nil
			}
		}
		v.pushElement(p.Element)
		return nil
	}
	v.pushElement(p.Element)
	return nil
}

func (v *VM) execCallPropCommand(idx int, sub []int32, alID, retForm int32, args []Value) error {
	return v.execCallPropCommandInFrame(v.currentFrame(), idx, sub, alID, retForm, args)
}

// --- 字符串算子 --------------------------------------------------------------

// CD_COMMAND carries MID/LEFT/RIGHT offsets in the typed argument list.
// Element-tail offsets are only a fallback for older call forms that supply
// no arguments. Keep argument positions: SEARCH reads a string in slot zero,
// while MID reads start and length from slots zero and one.
func (v *VM) evalStrCommand(cur string, op int32, args []Value, params []int32, alID, retForm int32) {
	var offsets [2]int32
	if n := min(len(args), len(offsets)); n > 0 {
		params = offsets[:n]
		for i := range params {
			params[i] = int32(argAsI64(args, i, 0))
		}
	}
	needle, _ := args0Str(args)
	v.evalStrOp(cur, op, needle, params, alID, retForm)
}

// evalStrOp 执行字符串算子。params 是整数参数（SEARCH 的 needle 通过
// CALL_PROP 的字符串实参传入，整数入口只用于索引类算子）。
func (v *VM) evalStrOp(cur string, op int32, needle string, params []int32, alID, retForm int32) {
	switch op {
	case StropUpper:
		v.pushStr(asciiUpper(cur))
	case StropLower:
		v.pushStr(asciiLower(cur))
	case StropCnt:
		v.pushInt(int32(utf16Len(cur)))
	case StropLen:
		v.pushInt(int32(displayWidth(cur)))
	case StropLeft:
		v.pushStr(utf16SliceUnits(cur, 0, int(paramAt(params, 0)), true))
	case StropLeftLen:
		v.pushStr(leftByDisplayWidth(cur, int(paramAt(params, 0))))
	case StropRight:
		n := int(paramAt(params, 0))
		v.pushStr(utf16SliceUnits(cur, utf16Len(cur)-n, n, true))
	case StropRightLen:
		v.pushStr(rightByDisplayWidth(cur, int(paramAt(params, 0))))
	case StropMid:
		start := int(paramAt(params, 0))
		if alID == 0 || len(params) <= 1 {
			v.pushStr(utf16SliceUnits(cur, start, 0, false))
		} else {
			v.pushStr(utf16SliceUnits(cur, start, int(paramAt(params, 1)), true))
		}
	case StropMidLen:
		start := int(paramAt(params, 0))
		hasLen := alID != 0 && len(params) > 1
		length := 0
		if hasLen {
			length = int(paramAt(params, 1))
		}
		v.pushStr(midByDisplayWidth(cur, start, length, hasLen))
	case StropSearch, StropSearchLast:
		v.pushInt(SearchStringOp(cur, needle, op == StropSearchLast))
	case StropGetCode:
		// 负下标不走 paramAt 的钳制：Rust usize 转换失败即 -1。
		pos := int32(0)
		if len(params) > 0 {
			pos = params[0]
		}
		if pos < 0 {
			v.pushInt(-1)
			return
		}
		units := utf16Units(cur)
		if int(pos) < len(units) {
			v.pushInt(int32(units[pos]))
		} else {
			v.pushInt(-1)
		}
	case StropTonum:
		v.pushInt(parseIntLike(cur))
	default:
		v.pushDefaultForRet(retForm)
	}
}

func paramAt(params []int32, i int) int32 {
	if i < 0 || i >= len(params) || params[i] < 0 {
		return 0
	}
	return params[i]
}

// parseIntLike 是 Rust i32 解析（TONUM）：可选符号+纯数字、全串匹配，
// 前缀数字/空格/溢出/空一律 0（"12x"→0 而非 12）。
func parseIntLike(s string) int32 {
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0
	}
	return int32(n)
}

// --- 紧凑对象链 --------------------------------------------------------------

// stageFormCode/stageObjectCode 等是 ctx.ids 的回落点：覆盖为 0 取标准码。
func (v *VM) stageFormCode() int32 {
	if v.cfg.IDs.FormGlobalStage != 0 {
		return int32(v.cfg.IDs.FormGlobalStage)
	}
	return ELM_GLOBAL_STAGE
}

func (v *VM) elmArrayCode() int32 {
	if v.cfg.IDs.ElmArray != 0 {
		return v.cfg.IDs.ElmArray
	}
	return ElmArray
}

func (v *VM) stageObjectCode() int32 {
	if v.cfg.IDs.StageElmObject != 0 {
		return v.cfg.IDs.StageElmObject
	}
	return STAGE_ELM_OBJECT
}

func (v *VM) stageWorldCode() int32 {
	if v.cfg.IDs.StageElmWorld != 0 {
		return v.cfg.IDs.StageElmWorld
	}
	return STAGE_ELM_WORLD
}

func (v *VM) isArrayCode(code int32) bool {
	return code == ElmArray || (v.cfg.IDs.ElmArray != 0 && code == v.cfg.IDs.ElmArray)
}

// isStageFormID 对应 Rust stage::is_stage_form_id（含 EXCALL 本地命名空间 ^0x4000）。
func (v *VM) isStageFormID(form int32) bool {
	primary := v.stageFormCode()
	if form == primary || form == ELM_GLOBAL_STAGE ||
		form == primary^0x4000 || form == ELM_GLOBAL_STAGE^0x4000 ||
		form == ELM_GLOBAL_BACK || form == ELM_GLOBAL_FRONT || form == ELM_GLOBAL_NEXT {
		return true
	}
	return false
}

// isStageAliasForm 对应 Rust is_stage_global_form（无本地命名空间）：compact 守卫用。
func (v *VM) isStageAliasForm(form int32) bool {
	return form == v.stageFormCode() || form == ELM_GLOBAL_STAGE ||
		form == ELM_GLOBAL_BACK || form == ELM_GLOBAL_FRONT || form == ELM_GLOBAL_NEXT
}

func compactObjectOpAllowed(op int32) bool { return op >= 0 && op <= 187 }

func objectArrayPropertyOp(op int32) bool {
	switch op {
	case ELM_OBJECT_CHILD, ELM_OBJECT_X_REP, ELM_OBJECT_Y_REP, ELM_OBJECT_Z_REP,
		ELM_OBJECT_TR_REP, ELM_OBJECT_F, ELM_OBJECT_FRAME_ACTION_CH:
		return true
	}
	return false
}

func (v *VM) isCurrentObjectChildTail(elm []int32) bool {
	if len(elm) < 2 || elm[0] < 0 || !v.isArrayCode(elm[1]) {
		return false
	}
	if objectArrayPropertyOp(elm[0]) {
		return false
	}
	if len(elm) == 2 {
		return true
	}
	if objectArrayPropertyOp(elm[2]) {
		return elm[2] == ELM_OBJECT_CHILD
	}
	return v.isArrayCode(elm[2]) || elm[2] == ElmUp || compactObjectOpAllowed(elm[2])
}

// compactChildHost 是可选宿主能力：当前对象是否有第 childIdx 个子对象。
// VM 没有舞台对象表（归会话层）。Rust current_object_has_child_index 查真实
// 对象表，未命中即假；宿主未实现时同样返回假，绝不能回落到恒真——恒真会把
// [slot, ARRAY, idx, ...] 形的无关链（索引列表/父槽）合成到当前对象的子
// 对象上去，压栈形态随之错位。生产宿主（session）实现本接口做真实探测。
type compactChildHost interface {
	CurrentObjectHasChildIndex(childIdx int32) bool
}

func (v *VM) currentObjectHasChildIndex(childIdx int32) bool {
	if childIdx < 0 {
		return false
	}
	if h, ok := v.host.(compactChildHost); ok {
		return h.CurrentObjectHasChildIndex(childIdx)
	}
	return false
}

// tryCompactObjectChain 合成紧凑链的完整形态（Rust try_compact_object_chain）：
// 绝对形 [op, stage(0..2), ARRAY, obj, ...] → STAGE[stage].OBJECT[obj].op...；
// 环境子形 [child, ARRAY, idx, ...] → 当前对象前缀 + OBJECT_CHILD[child]...
// 命中返回合成链，未命中返回 nil。allowAmbiguousSingle 区分属性读（单码不算）。
func (v *VM) tryCompactObjectChain(elm []int32, allowAmbiguousSingle bool) []int32 {
	if len(elm) == 0 {
		return nil
	}
	op := elm[0]
	if len(elm) == 1 && !allowAmbiguousSingle {
		return nil
	}
	if !compactObjectOpAllowed(op) {
		return nil
	}
	elmArray := v.elmArrayCode()
	stageObject := v.stageObjectCode()

	// 已是绝对舞台别名形（STAGE.OBJECT[k]）：不二次合成。
	if len(elm) >= 4 && v.isStageAliasForm(elm[0]) && elm[1] == stageObject && v.isArrayCode(elm[2]) {
		return nil
	}
	// EXCALL.STAGE[k] 与绝对紧凑形同形：保留其私有舞台链。
	excallForm := ELM_GLOBAL_EXCALL
	if v.cfg.IDs.FormGlobalExcall != 0 {
		excallForm = int32(v.cfg.IDs.FormGlobalExcall)
	}
	if len(elm) >= 4 && (elm[0] == ELM_GLOBAL_EXCALL || elm[0] == excallForm) &&
		elm[1] == ELM_EXCALL_STAGE && v.isArrayCode(elm[2]) {
		return nil
	}

	// 环境子形：前缀必须是可解析的对象引用（Rust 前缀只由 update_from_element 写入）。
	if g := v.host.Globals(); g != nil && len(g.CurrentObjectChain) > 0 && !v.isStageFormID(elm[0]) &&
		!isGlobalIndexedListHead(elm[0]) &&
		v.isCurrentObjectChildTail(elm) && v.currentObjectHasChildIndex(elm[0]) {
		prefix := g.CurrentObjectChain
		if _, _, _, ok := v.stageObjectBasePos(prefix); ok {
			synthetic := make([]int32, 0, len(prefix)+3+len(elm))
			synthetic = append(synthetic, prefix...)
			synthetic = append(synthetic, ELM_OBJECT_CHILD, elmArray, elm[0])
			if len(elm) > 2 {
				if elm[2] == ELM_OBJECT_CHILD {
					synthetic = append(synthetic, elm[3:]...)
				} else {
					synthetic = append(synthetic, elm[2:]...)
				}
			}
			return synthetic
		}
	}

	// 绝对形。
	if len(elm) >= 4 && elm[1] >= 0 && elm[1] <= 2 && v.isArrayCode(elm[2]) && elm[3] >= 0 {
		synthetic := make([]int32, 0, len(elm)+3)
		synthetic = append(synthetic,
			v.stageFormCode(), elmArray, elm[1], stageObject, elmArray, elm[3], op)
		synthetic = append(synthetic, elm[4:]...)
		return synthetic
	}
	return nil
}

// stageObjectBasePos 解析舞台对象链根部（OBJECT 六段 / MWND·BTNSELITEM 九段），
// 返回根部长度与 (stage, obj)。Rust update_* 中 stage_storage 归一化在 Go 侧
// 折叠为「首码同属舞台表单族」的检查（存储容器由表单实现按首码区分）。
func (v *VM) stageObjectBasePos(elm []int32) (pos int, stageIdx int32, objIdx int32, ok bool) {
	if len(elm) == 0 || !v.isStageFormID(elm[0]) {
		return 0, 0, 0, false
	}
	if len(elm) >= 6 && v.isArrayCode(elm[1]) && elm[2] >= 0 &&
		elm[3] == v.stageObjectCode() && v.isArrayCode(elm[4]) && elm[5] >= 0 {
		return 6, elm[2], elm[5], true
	}
	if len(elm) >= 9 && v.isArrayCode(elm[1]) && elm[2] >= 0 && v.isArrayCode(elm[4]) && elm[5] >= 0 &&
		v.isArrayCode(elm[7]) && elm[8] >= 0 {
		if elm[3] == STAGE_ELM_MWND && (elm[6] == ELM_MWND_OBJECT || elm[6] == ELM_MWND_BUTTON || elm[6] == ELM_MWND_FACE) {
			return 9, elm[2], elm[8], true
		}
		if elm[3] == STAGE_ELM_BTNSELITEM && elm[6] == ELM_BTNSELITEM_OBJECT {
			return 9, elm[2], elm[8], true
		}
	}
	return 0, 0, 0, false
}

func (v *VM) childWalkEnd(elm []int32, pos int) int {
	for pos+2 < len(elm) && elm[pos] == ELM_OBJECT_CHILD && v.isArrayCode(elm[pos+1]) && elm[pos+2] >= 0 {
		pos += 3
	}
	return pos
}

// updateCompactContextFromObjectDispatchChain 从已分派链截取对象引用并存入上下文
// （Rust 同名函数）：基段 + CHILD 链，尾部操作码不入上下文。
// CurrentStageObject[1] 用对象下标作回落（Rust 运行时槽位需舞台后端分配，VM 无此表）。
func (v *VM) updateCompactContextFromObjectDispatchChain(elm []int32) {
	pos, stageIdx, objIdx, ok := v.stageObjectBasePos(elm)
	if !ok {
		return
	}
	pos = v.childWalkEnd(elm, pos)
	g := v.host.Globals()
	if g == nil {
		return
	}
	g.CurrentObjectChain = append([]int32(nil), elm[:pos]...)
	g.CurrentStageObject = [2]int{int(stageIdx), int(objIdx)}
}

// updateCompactContextFromElement 严格形：整链必须是纯对象引用才存上下文
// （Rust update_compact_context_from_element，元素返回值路径用）。
func (v *VM) updateCompactContextFromElement(elm []int32) {
	pos, stageIdx, objIdx, ok := v.stageObjectBasePos(elm)
	if !ok {
		return
	}
	if v.childWalkEnd(elm, pos) != len(elm) {
		return
	}
	g := v.host.Globals()
	if g == nil {
		return
	}
	g.CurrentObjectChain = append([]int32(nil), elm...)
	g.CurrentStageObject = [2]int{int(stageIdx), int(objIdx)}
}

// --- 父槽属性（[slot, ARRAY, parent>0] 三段形） --------------------------------

func (v *VM) parentSlotAmbientObjectGuard(slot int32) bool {
	g := v.host.Globals()
	return g != nil && len(g.CurrentObjectChain) > 0 && compactObjectOpAllowed(slot)
}

// isGlobalIndexedListHead 判 GLOBAL 索引列表头（A-G/Z/X 整型、S/M/NAMAE 字符串）：
// Rust 在父槽之前直派这些链（值在表单列表存储里），父槽不得截胡。
func isGlobalIndexedListHead(head int32) bool {
	switch head {
	case ELM_GLOBAL_A, ELM_GLOBAL_B, ELM_GLOBAL_C, ELM_GLOBAL_D, ELM_GLOBAL_E,
		ELM_GLOBAL_F, ELM_GLOBAL_G, ELM_GLOBAL_Z, ELM_GLOBAL_X,
		ELM_GLOBAL_S, ELM_GLOBAL_M, ELM_GLOBAL_NAMAE_LOCAL, ELM_GLOBAL_NAMAE_GLOBAL:
		return true
	}
	return false
}

// isGlobalIndexedListChain 对应 Rust is_global_indexed_list_chain：
// `len>=3 && is_global_indexed_list_head(elm[0]) && elm[1]==ARRAY`。
// cmd_global.cpp 在对象分派之前解析这些显式列表根，因此属性读/写/命令三条
// 路径都必须先直派，不能被父槽或紧凑对象链截胡（Rust vm.rs:7127）。
func (v *VM) isGlobalIndexedListChain(elm []int32) bool {
	return len(elm) >= 3 && isGlobalIndexedListHead(elm[0]) && v.isArrayCode(elm[1])
}

// tryParentSlotProperty 读父槽（Rust try_parent_slot_property）：不在对象链内、
// 或槽位不是紧凑对象算子时生效；字符串袋命中优先于整型袋。
func (v *VM) tryParentSlotProperty(elm []int32) bool {
	if len(elm) != 3 || !v.isArrayCode(elm[1]) || elm[2] <= 0 {
		return false
	}
	if isGlobalIndexedListHead(elm[0]) {
		return false
	}
	if v.parentSlotAmbientObjectGuard(elm[0]) {
		return false
	}
	g := v.host.Globals()
	if g == nil {
		return false
	}
	parent := uint32(elm[2])
	slot := elm[0]
	if m := g.StrProps[parent]; m != nil {
		if s, ok := m[slot]; ok {
			v.pushStr(s)
			return true
		}
	}
	// Rust try_parent_slot_property：ret_form 为 STR 时未命中也压空串，
	// 否则压 intProps（缺省 0）。直达属性读时 vmCall 为空、ret 取 FM_INT，
	// 与 Rust 的 unwrap_or(fm_int) 一致。
	if v.vmCall != nil && int32(v.vmCall.RetForm) == v.cfg.FmStr {
		v.pushStr("")
		return true
	}
	var val int64
	if m := g.IntProps[parent]; m != nil {
		val = m[slot]
	}
	v.pushInt(int32(val))
	return true
}

// tryParentSlotAssign 写父槽（Rust try_parent_slot_assign）：仅 Int/Str（Named 已拆）。
func (v *VM) tryParentSlotAssign(elm []int32, rhs Value) bool {
	if len(elm) != 3 || !v.isArrayCode(elm[1]) || elm[2] <= 0 {
		return false
	}
	if isGlobalIndexedListHead(elm[0]) {
		return false
	}
	if v.parentSlotAmbientObjectGuard(elm[0]) {
		return false
	}
	g := v.host.Globals()
	if g == nil {
		return false
	}
	u := rhs.Unwrap()
	parent := uint32(elm[2])
	slot := elm[0]
	switch u.Kind {
	case VStr:
		if g.StrProps == nil {
			g.StrProps = make(map[uint32]map[int32]string, 4)
		}
		m := g.StrProps[parent]
		if m == nil {
			m = make(map[int32]string, 4)
			g.StrProps[parent] = m
		}
		m[slot] = u.S
	case VInt:
		if g.IntProps == nil {
			g.IntProps = make(map[uint32]map[int32]int64, 4)
		}
		m := g.IntProps[parent]
		if m == nil {
			m = make(map[int32]int64, 4)
			g.IntProps[parent] = m
		}
		m[slot] = u.N
	default:
		return false
	}
	return true
}

// --- 运行时表单 id 规范化（Rust canonical_runtime_form_id） -------------------

func matchesRuntimeFormID(formID, runtimeID, canonical uint32) bool {
	return formID == canonical || (runtimeID != 0 && formID == runtimeID)
}

// canonicalRuntimeFormID 把运行时表单 id 映回标准码（显式 FormRemap 优先）：
// 舞台族（含 EXCALL 本地 ^0x4000 与 BACK/FRONT/NEXT 别名）统一回 STAGE。
// 非零 RuntimeIDMap 来源当前只有会话注入（Rust 侧同样只有 Default），
// 零值配置恒等、与旧行为一致。Element 首码不改写，存储容器仍按原首码判定。
func (v *VM) canonicalRuntimeFormID(formID uint32) uint32 {
	if v.cfg.FormRemap != nil {
		if to, ok := v.cfg.FormRemap[formID]; ok {
			return to
		}
	}
	ids := v.cfg.IDs
	if v.isStageFormID(int32(formID)) {
		return FORM_GLOBAL_STAGE
	}
	switch {
	case matchesRuntimeFormID(formID, ids.FormGlobalMov, FORM_GLOBAL_MOV):
		return FORM_GLOBAL_MOV
	case matchesRuntimeFormID(formID, ids.FormGlobalBgm, FORM_GLOBAL_BGM):
		return FORM_GLOBAL_BGM
	case matchesRuntimeFormID(formID, ids.FormGlobalBgmTable, FORM_GLOBAL_BGM_TABLE):
		return FORM_GLOBAL_BGM_TABLE
	case matchesRuntimeFormID(formID, ids.FormGlobalMath, FORM_GLOBAL_MATH):
		return FORM_GLOBAL_MATH
	case matchesRuntimeFormID(formID, ids.FormGlobalPcm, FORM_GLOBAL_PCM):
		return FORM_GLOBAL_PCM
	case matchesRuntimeFormID(formID, ids.FormGlobalPcmch, FORM_GLOBAL_PCMCH):
		return FORM_GLOBAL_PCMCH
	case matchesRuntimeFormID(formID, ids.FormGlobalSe, FORM_GLOBAL_SE):
		return FORM_GLOBAL_SE
	case matchesRuntimeFormID(formID, ids.FormGlobalPcmEvent, FORM_GLOBAL_PCMEVENT):
		return FORM_GLOBAL_PCMEVENT
	case matchesRuntimeFormID(formID, ids.FormGlobalExcall, FORM_GLOBAL_EXCALL):
		return FORM_GLOBAL_EXCALL
	case matchesRuntimeFormID(formID, ids.FormGlobalScreen, FORM_GLOBAL_SCREEN):
		return FORM_GLOBAL_SCREEN
	case matchesRuntimeFormID(formID, ids.FormGlobalMsgbk, FORM_GLOBAL_MSGBK):
		return FORM_GLOBAL_MSGBK
	case matchesRuntimeFormID(formID, ids.FormGlobalKoeST, FORM_GLOBAL_KOE_ST):
		return FORM_GLOBAL_KOE_ST
	case matchesRuntimeFormID(formID, ids.FormGlobalKey, FORM_GLOBAL_KEY):
		return FORM_GLOBAL_KEY
	case matchesRuntimeFormID(formID, ids.FormGlobalFrameAction, FORM_GLOBAL_FRAME_ACTION):
		return FORM_GLOBAL_FRAME_ACTION
	}
	return formID
}

// syncLegacyWorldsFromFront 委托宿主实现 LegacyWorldSyncHost（世界列表归会话层）。
func (v *VM) syncLegacyWorldsFromFront() {
	if h, ok := v.host.(LegacyWorldSyncHost); ok {
		h.SyncLegacyWorldsFromFront()
	}
}

// --- 用户命令 ---------------------------------------------------------------

func (v *VM) dispatchOwnerCommand(owner, rawHead, retForm int32, args []Value) error {
	cmdNo := ElementCode(rawHead)
	if owner == OwnerCallCmd {
		return fmt.Errorf("invalid CALL_CMD owner: raw_head=%d cmd_no=%d", rawHead, cmdNo)
	}
	if owner != OwnerUserCmd {
		return fmt.Errorf("unsupported command owner %d", owner)
	}
	if v.currentSceneNo < 0 {
		return fmt.Errorf("USER_CMD executed without a current scene")
	}
	cmd, ok := v.resolveUserCommandByID(v.currentSceneNo, cmdNo)
	if !ok {
		return fmt.Errorf("unknown user command %d in scene %s", cmdNo, v.currentSceneName)
	}
	return v.enterResolvedUserCommand(cmd, retForm, args, false, false)
}

// RunUserCommandByName 按名字调用用户命令（表单层的按钮/frame action 用）。
func (v *VM) RunUserCommandByName(sceneNo int, name string, retForm int32, args []Value) error {
	cmd, ok := v.resolveUserCommandByName(sceneNo, name)
	if !ok {
		return fmt.Errorf("unknown user command %q in scene %d", name, sceneNo)
	}
	return v.enterResolvedUserCommand(cmd, retForm, args, false, false)
}

// resolveUserCommandByName 按名字解析用户命令（大小写不敏感，只折 ASCII）。
func (v *VM) resolveUserCommandByName(sceneNo int, name string) (ResolvedUserCommand, bool) {
	if v.scenes == nil || name == "" {
		return ResolvedUserCommand{}, false
	}
	if cached, ok := v.userCmdResolveCache[sceneNo][name]; ok {
		return cached, true
	}
	var resolved ResolvedUserCommand
	found := false
	// 先查 include 表（跨场景命令），再查本地表。
	if no, ok := v.scenes.FindIncCmdNo(name); ok {
		scnNo, offset, has := v.scenes.IncCmd(no)
		if has {
			resolved = ResolvedUserCommand{
				EncodedNo: int(no), Name: name,
				TargetSceneNo: int(scnNo), TargetOffset: int(offset), IncludeCommand: true,
			}
			found = true
		}
	}
	if !found {
		stream, err := v.cachedSceneStream(sceneNo)
		if err == nil {
			for no, n := range stream.ScnCmdNameMap {
				if ASCIIEqualFold(n, name) {
					off, oerr := stream.ScnCmdOffset(int32(no))
					if oerr == nil {
						resolved = ResolvedUserCommand{
							EncodedNo: int(no), Name: n,
							TargetSceneNo: sceneNo, TargetOffset: off,
						}
						found = true
					}
					break
				}
			}
		}
	}
	if found {
		byName := v.userCmdResolveCache[sceneNo]
		if byName == nil {
			byName = make(map[string]ResolvedUserCommand, 8)
			v.userCmdResolveCache[sceneNo] = byName
		}
		byName[name] = resolved
	}
	return resolved, found
}

func (v *VM) resolveUserCommandByID(sceneNo int, cmdNo int32) (ResolvedUserCommand, bool) {
	if v.scenes == nil {
		return ResolvedUserCommand{}, false
	}
	incCnt := v.scenes.IncCmdCount()
	if int(cmdNo) < incCnt && cmdNo >= 0 {
		scnNo, offset, ok := v.scenes.IncCmd(uint32(cmdNo))
		if !ok || scnNo < 0 || offset < 0 {
			return ResolvedUserCommand{}, false
		}
		return ResolvedUserCommand{
			EncodedNo: int(cmdNo), Name: v.scenes.IncCmdName(uint32(cmdNo)),
			TargetSceneNo: int(scnNo), TargetOffset: int(offset), IncludeCommand: true,
		}, true
	}
	stream, err := v.cachedSceneStream(sceneNo)
	if err != nil {
		return ResolvedUserCommand{}, false
	}
	local := cmdNo - int32(incCnt)
	if local < 0 {
		return ResolvedUserCommand{}, false
	}
	off, err := stream.ScnCmdOffset(local)
	if err != nil {
		return ResolvedUserCommand{}, false
	}
	return ResolvedUserCommand{
		EncodedNo: int(cmdNo), Name: stream.ScnCmdNameMap[uint32(local)],
		TargetSceneNo: sceneNo, TargetOffset: off,
	}, true
}

func (v *VM) enterResolvedUserCommand(cmd ResolvedUserCommand, retForm int32, args []Value, excall, frameAction bool) error {
	if cmd.TargetSceneNo == v.currentSceneNo {
		return v.enterCurrentSceneUserCmd(cmd.TargetOffset, retForm, args, excall, frameAction)
	}
	return v.enterSceneUserCmd(cmd, retForm, args, excall, frameAction)
}

func (v *VM) enterCurrentSceneUserCmd(offset int, retForm int32, args []Value, excall, frameAction bool) error {
	caller := v.currentFrame()
	if caller == nil {
		return fmt.Errorf("call stack underflow entering user command")
	}
	retPC := v.stream.PC
	caller.ReturnPC = retPC
	caller.ReturnSceneNo = v.currentSceneNo
	caller.ReturnSceneName = v.currentSceneName
	caller.ReturnLineNo = v.currentLineNo
	caller.RetForm = retForm
	for _, a := range args {
		v.pushCallArgValue(a)
	}
	callee := v.takeCallFrame(v.cfg.FmVoid, excall, frameAction, len(args))
	callee.CallType = 3
	callee.ReturnOverridePC = retPC
	callee.ReturnOverrideForm = retForm
	v.callStack = append(v.callStack, callee)
	if err := v.stream.SetPC(offset); err != nil {
		return err
	}
	if excall {
		v.markExcallScriptProcRequested()
	}
	return nil
}

func (v *VM) enterSceneUserCmd(cmd ResolvedUserCommand, retForm int32, args []Value, excall, frameAction bool) error {
	stream, err := v.cachedSceneStream(cmd.TargetSceneNo)
	if err != nil {
		return err
	}
	caller := v.currentFrame()
	if caller == nil {
		return fmt.Errorf("call stack underflow entering cross-scene user command")
	}
	retPC := v.stream.PC
	caller.ReturnPC = retPC
	caller.ReturnSceneNo = v.currentSceneNo
	caller.ReturnSceneName = v.currentSceneName
	caller.ReturnLineNo = v.currentLineNo
	caller.RetForm = retForm
	for _, a := range args {
		v.pushCallArgValue(a)
	}
	callee := v.takeCallFrame(v.cfg.FmVoid, excall, frameAction, len(args))
	callee.CallType = 3
	v.callStack = append(v.callStack, callee)

	saved := sceneExecFrame{
		Stream:           v.stream,
		CurrentSceneNo:   v.currentSceneNo,
		CurrentSceneName: v.currentSceneName,
		CurrentLineNo:    v.currentLineNo,
		CallDepth:        len(v.callStack),
	}
	v.sceneStack = append(v.sceneStack, saved)
	v.stashCurrentSceneUserProps()
	v.stream = stream
	v.currentSceneNo = cmd.TargetSceneNo
	// Include targets can be entered before any FARCALL has loaded them by
	// name. Callbacks registered there still need the pack's real scene name.
	v.currentSceneName = v.SceneNameByNo(cmd.TargetSceneNo)
	v.currentLineNo = -1
	v.activateSceneUserPropScope(cmd.TargetSceneNo)
	if err := v.stream.SetPC(cmd.TargetOffset); err != nil {
		return err
	}
	if excall {
		v.markExcallScriptProcRequested()
	}
	return nil
}

// legacyWorldChain 把旧 GLOBAL.WORLD 链（头 47，与 MSGBTN 同号）改写为
// FRONT 的 STAGE.WORLD 链（Rust legacy_global_world_stage_chain）：
// [47, ARRAY, idx, tail...] → [FORM_STAGE, ARRAY, 1(FRONT), STAGE_WORLD,
// ARRAY, idx, tail...]；[47, CREATE|DESTROY] → 对应列表 op。
// 其余 47 开头的链（MSGBTN 等）原样通过。
func (v *VM) legacyWorldChain(elm []int32) []int32 {
	if len(elm) < 2 || elm[0] != LegacyGlobalWorldElement {
		return nil
	}
	stageForm := v.stageFormCode()
	elmArray := v.elmArrayCode()
	stageWorld := v.stageWorldCode()
	if v.isArrayCode(elm[1]) {
		if len(elm) < 3 || elm[2] < 0 {
			return nil
		}
		out := []int32{stageForm, elmArray, 1, stageWorld, elmArray, elm[2]}
		return append(out, elm[3:]...)
	}
	if len(elm) == 2 && (elm[1] == ELM_WORLDLIST_CREATE_WORLD || elm[1] == ELM_WORLDLIST_DESTROY_WORLD) {
		return []int32{stageForm, elmArray, 1, stageWorld, elm[1]}
	}
	return nil
}

// execBuiltinSceneForm 拦截 GLOBAL.JUMP / GLOBAL.FARCALL / SYSCOM.CALL_EX
// （Rust vm.rs exec_builtin_scene_form 的等价实现）。返回 handled=false 时
// 调用方按普通表单分派处理。
func (v *VM) execBuiltinSceneForm(elm []int32, alID, retForm int32, args []Value) (bool, error) {
	if len(elm) == 0 {
		return false, nil
	}
	argStr := func(i int) string {
		if i < len(args) {
			s, _ := args[i].Unwrap().AsStr()
			return s
		}
		return ""
	}
	argInt := func(i int) int32 {
		if i < len(args) {
			n, _ := args[i].Unwrap().AsI64()
			return int32(n)
		}
		return 0
	}
	scratch := func() []Value {
		if alID >= 1 && len(args) > 2 {
			return args[2:]
		}
		return nil
	}
	// 调用栈计数四操作（Rust exec_builtin_global_control）：INIT 收至基帧、
	// DEL 按量删除（非正忽略）、SET 只缩不涨、GET 压当前深度。
	switch elm[0] {
	case ELM_GLOBAL_INIT_CALL_STACK:
		v.ShrinkCallStackTo(1)
		return true, nil
	case ELM_GLOBAL_DEL_CALL_STACK:
		if d := argInt(0); d > 0 {
			dst := v.CallStackLen() - int(d)
			if dst < 1 {
				dst = 1
			}
			v.ShrinkCallStackTo(dst)
		}
		return true, nil
	case ELM_GLOBAL_SET_CALL_STACK_CNT:
		if dst := argInt(0); dst >= 1 && int(dst) < v.CallStackLen() {
			v.ShrinkCallStackTo(int(dst))
		}
		return true, nil
	case ELM_GLOBAL_GET_CALL_STACK_CNT:
		cnt := v.CallStackLen()
		switch retForm {
		case v.cfg.FmInt, v.cfg.FmLabel:
			v.pushInt(int32(cnt))
		case v.cfg.FmStr:
			v.pushStr(strconv.Itoa(cnt))
		}
		return true, nil
	}
	if elm[0] == ELM_GLOBAL_JUMP {
		name := argStr(0)
		var z int32
		if alID >= 1 {
			z = argInt(1)
		}
		if name != "" {
			if err := v.jumpToSceneName(name, z); err != nil {
				return true, err
			}
		}
		return true, nil
	}
	if elm[0] == ELM_GLOBAL_FARCALL {
		name := argStr(0)
		var z int32
		if alID >= 1 {
			z = argInt(1)
		}
		if name != "" {
			if err := v.farcallSceneName(name, z, v.cfg.FmInt, false, scratch()); err != nil {
				return true, err
			}
		} else {
			v.pushDefaultForRet(v.cfg.FmInt)
		}
		return true, nil
	}
	if (elm[0] == ELM_GLOBAL_SYSCOM || elm[0] == FM_SYSCOM) && len(elm) >= 2 && elm[1] == ELM_SYSCOM_CALL_EX {
		name := argStr(0)
		var z int32
		if alID == 1 {
			z = argInt(1)
		}
		var sc []Value
		if alID == 1 && len(args) > 2 {
			sc = args[2:]
		}
		if err := v.farcallSceneName(name, z, v.cfg.FmVoid, true, sc); err != nil {
			return true, err
		}
		v.host.StackClear()
		return true, nil
	}
	return false, nil
}

func (v *VM) jumpToSceneName(name string, zNo int32) error {
	if v.scenes == nil {
		return fmt.Errorf("scene not found: %s", name)
	}
	no := v.scenes.FindSceneNo(name)
	if no < 0 {
		return fmt.Errorf("scene not found: %s", name)
	}
	// 必须先按旧场景号暂存局部属性：loadSceneStream 会改 currentSceneNo。
	v.stashCurrentSceneUserProps()
	if err := v.loadSceneStream(name, zNo); err != nil {
		return err
	}
	v.activateSceneUserPropScope(no)
	v.currentLineNo = -1
	return nil
}

func (v *VM) farcallSceneName(name string, zNo int32, retForm int32, excall bool, scratchArgs []Value) error {
	if v.scenes == nil {
		return fmt.Errorf("scene not found: %s", name)
	}
	no := v.scenes.FindSceneNo(name)
	if no < 0 {
		return fmt.Errorf("scene not found: %s", name)
	}
	stream, err := v.cachedSceneStream(no)
	if err != nil {
		return err
	}
	// A callback may FARCALL a different Z label in its own scene. Cached
	// streams are shared, so capture the return PC before seeking the callee.
	callerPC := v.stream.PC
	if zNo == 0 && stream.Header.ZLabelCnt == 0 {
		if err := stream.SetPC(0); err != nil {
			return err
		}
	} else if err := stream.JumpToZLabel(max(zNo, 0)); err != nil {
		return err
	}
	caller := v.currentFrame()
	if caller == nil {
		return fmt.Errorf("call stack underflow entering FARCALL")
	}
	caller.ReturnPC = callerPC
	caller.ReturnSceneNo = v.currentSceneNo
	caller.ReturnSceneName = v.currentSceneName
	caller.ReturnLineNo = v.currentLineNo
	caller.RetForm = retForm
	// scratch 只填被调帧 L/K（Rust call_scratch_from_args）：不压 VM 栈、不截断任何栈。
	callee := v.takeCallFrame(v.cfg.FmVoid, excall, false, len(scratchArgs))
	callee.IntArgs, callee.StrArgs = v.callScratchFromArgs(scratchArgs)
	callee.ArgCnt = len(scratchArgs)
	callee.CallType = 2 // FARCALL（frame.go 约定）
	v.callStack = append(v.callStack, callee)

	saved := sceneExecFrame{
		Stream:           v.stream,
		CurrentSceneNo:   v.currentSceneNo,
		CurrentSceneName: v.currentSceneName,
		CurrentLineNo:    v.currentLineNo,
		CallDepth:        len(v.callStack),
	}
	v.sceneStack = append(v.sceneStack, saved)
	v.stashCurrentSceneUserProps()
	v.stream = stream
	v.currentSceneNo = no
	v.currentSceneName = name
	v.currentLineNo = -1
	v.activateSceneUserPropScope(no)
	if excall {
		v.markExcallScriptProcRequested()
	}
	return nil
}

func (v *VM) sceneNameOf(no int) string {
	for name, n := range v.sceneNameResolveCache {
		if n == no {
			return name
		}
	}
	return fmt.Sprintf("scene#%d", no)
}

// callScratchFromArgs 把实参分流进空白 L/K（Rust call_scratch_from_args）：
// int/str 各用独立计数器，NamedArg 先拆包，其余形态忽略，溢出槽位丢弃。
func (v *VM) callScratchFromArgs(args []Value) ([]int32, []string) {
	intArgs := make([]int32, v.callFlagCount)
	strArgs := make([]string, v.callFlagCount)
	intPos, strPos := 0, 0
	for _, a := range args {
		u := a.Unwrap()
		switch u.Kind {
		case VInt:
			if intPos < len(intArgs) {
				intArgs[intPos] = int32(u.N)
				intPos++
			}
		case VStr:
			if strPos < len(strArgs) {
				strArgs[strPos] = u.S
				strPos++
			}
		}
	}
	return intArgs, strArgs
}

func (v *VM) pushCallArgValue(val Value) {
	u := val.Unwrap()
	switch u.Kind {
	case VInt:
		v.pushInt(int32(u.N))
	case VStr:
		v.pushStr(u.S)
	case VElement:
		v.pushElement(u.Elm)
	case VList:
		for _, item := range u.List {
			v.pushCallArgValue(item)
		}
	}
}

// --- 场景局部属性的作用域 -------------------------------------------------------

func (v *VM) stashCurrentSceneUserProps() {
	if v.currentSceneNo < 0 {
		return
	}
	shared := v.sharedUserPropCount()
	local := make(map[uint16]*UserPropCell, len(v.userProps))
	kept := make(map[uint16]*UserPropCell, shared+1)
	for id, cell := range v.userProps {
		if shared > 0 && int(id) < shared {
			kept[id] = cell
			continue
		}
		local[id] = cell
	}
	if len(local) > 0 {
		v.sceneUserProps[v.currentSceneNo] = local
	}
	v.userProps = kept
}

func (v *VM) activateSceneUserPropScope(sceneNo int) {
	v.currentSceneNo = sceneNo
	if saved, ok := v.sceneUserProps[sceneNo]; ok {
		for id, cell := range saved {
			v.userProps[id] = cell
		}
		delete(v.sceneUserProps, sceneNo)
	}
}

func (v *VM) restoreCrossSceneUserPropScope(sceneNo int) {
	v.stashCurrentSceneUserProps()
	v.activateSceneUserPropScope(sceneNo)
}

func (v *VM) sharedUserPropCount() int {
	if v.scenes == nil {
		return 0
	}
	return v.scenes.IncPropCount()
}
