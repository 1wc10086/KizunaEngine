package vm

// 调用帧与用户属性（对应 vm.rs 的 CallFrame / CallProp / UserPropCell）。
//
// 这三个结构决定了 Siglus 的属性作用域语义：调用帧是"函数栈"，帧里的
// user_props 是形参（CD_DEC_PROP 声明、CD_ARG 传入），VM 级的 user_props 是
// 全局/场景属性（GLOBAL.A、STAGE 之外的变量都在这里）。
//
// Go 版必须复用帧（帧池），因为 frame action 每帧按名字调用脚本过程，
// 每次分配一个 50 槽的 int/str 参数表在 60fps 下是持续的 GC 压力。

// CallPropValueKind 是形参值的形态。
type CallPropValueKind uint8

const (
	CPVInt CallPropValueKind = iota
	CPVStr
	CPVElement
	CPVIntList
	CPVStrList
)

// CallProp 是一个形参声明。
type CallProp struct {
	ScnNo    int32
	PropID   int32
	Form     int32
	DeclSize int
	Element  []int32
	Kind     CallPropValueKind
	VInt     int32
	VStr     string
	VElm     []int32
	VInts    []int32
	VStrs    []string
}

// UserPropCell 是用户属性（GLOBAL.A/B/…、场景局部属性）的一个槽。
//
// Form 决定该槽的"类型"：INT 存 IntValue，STR 存 StrValue，INTLIST/STRLIST
// 存列表，LIST 存嵌套的 ListItems。原引擎按声明类型固定下来，VM 在写入时
// 只在同类型内赋值，否则会改变后续读取的返回类型。
type UserPropCell struct {
	Form      int32
	IntValue  int32
	StrValue  string
	Element   []int32
	IntList   []int32
	StrList   []string
	ListItems []UserPropCell
}

// CallFrame 是一次调用（GOSUB / FARCALL / 用户命令）。
//
// 字段语义：
//   - CallType 0=NONE 1=GOSUB 2=FARCALL 3=USER_CMD（含内联执行）
//   - ReturnSceneNo/Name/LineNo 记录"调用方"的场景（跨场景返回时用）
//   - ReturnOverridePC/Form 是内联执行的续点（Rust 独有；C++ 存档不含此字段）
//   - ArgCnt 是形参数量（CD_ARG 校验用）
//   - DelayedRetForm 被等待阻塞的命令在此挂起返回值，等待结束后补 push
//   - IntArgs/StrArgs 是 CALL_FLAG.CNT 槽的 L/K 数组（C++ 的 cur_call.L/K）
type CallFrame struct {
	CallType int32
	ReturnPC int

	ReturnSceneNo   int
	ReturnSceneName string
	ReturnLineNo    int32

	RetForm int32

	ReturnOverridePC   int
	ReturnOverrideForm int32

	ExcallProc      bool
	FrameActionProc bool

	ArgCnt int

	DelayedRetForm int32 // -1 = 无

	UserProps []CallProp

	IntArgs []int32
	StrArgs []string
}

// NewCallFrame 按 C++ 的缺省值构造一个帧。
// callFlagCount 由 gameexe 的 CALL_FLAG.CNT 决定（缺省 50，上限 256）。
func NewCallFrame(retForm int32, excall, frameAction bool, argCnt, callFlagCount int) *CallFrame {
	args := make([]int32, callFlagCount)
	strs := make([]string, callFlagCount)
	return &CallFrame{
		CallType:         0,
		ReturnPC:         0,
		ReturnSceneNo:    -1,
		ReturnSceneName:  "",
		ReturnLineNo:     -1,
		RetForm:          retForm,
		ReturnOverridePC: -1,
		ExcallProc:       excall,
		FrameActionProc:  frameAction,
		ArgCnt:           argCnt,
		DelayedRetForm:   -1,
		UserProps:        nil,
		IntArgs:          args,
		StrArgs:          strs,
	}
}

// resetForReuse 把帧恢复到可复用状态（帧池取出时调用）。
//
// L/K 数组保持原长度：C++ 的 cur_call.L/K 是固定槽位，脚本可能通过
// CALL.L[i] 读写；缩短长度会让原本"读到 0"的位置变成越界错误。
func (f *CallFrame) resetForReuse(retForm int32, excall, frameAction bool, argCnt int) {
	f.CallType = 0
	f.ReturnPC = 0
	f.ReturnSceneNo = -1
	f.ReturnSceneName = ""
	f.ReturnLineNo = -1
	f.RetForm = retForm
	f.ReturnOverridePC = -1
	f.ReturnOverrideForm = 0
	f.ExcallProc = excall
	f.FrameActionProc = frameAction
	f.ArgCnt = argCnt
	f.DelayedRetForm = -1
	f.UserProps = f.UserProps[:0]
	for i := range f.IntArgs {
		f.IntArgs[i] = 0
	}
	for i := range f.StrArgs {
		f.StrArgs[i] = ""
	}
}

// callPropValueFromRHS 把一个右值转换成形参值（CD_ASSIGN 写 CALL_PROP 时用）。
func callPropValueFromRHS(v Value) (CallPropValueKind, int32, string, []int32) {
	switch v.Kind {
	case VInt:
		return CPVInt, int32(v.N), "", nil
	case VStr:
		return CPVStr, 0, v.S, nil
	case VElement:
		return CPVElement, 0, "", v.Elm
	default:
		// List 在形参里只能落到"元素链空"的引用形态。
		return CPVElement, 0, "", nil
	}
}

// userPropCellFromValue 按声明 form 把一个右值转成属性槽。
func userPropCellFromValue(v Value, declaredForm int32, element []int32, propID int32) UserPropCell {
	v = v.Unwrap()
	switch v.Kind {
	case VInt:
		return UserPropCell{Form: FM_INT, IntValue: int32(v.N), Element: element}
	case VStr:
		return UserPropCell{Form: FM_STR, StrValue: v.S, Element: element}
	case VElement:
		// 元素链写入：形态取**声明形态**（INT 属性的元素写入会覆盖成引用，
		// 原实现按声明的 form 保留）。
		return UserPropCell{Form: declaredForm, Element: v.Elm}
	case VList:
		switch declaredForm {
		case FM_INTLIST:
			vals := make([]int32, len(v.List))
			for i := range v.List {
				if n, ok := v.List[i].AsI64(); ok {
					vals[i] = int32(n)
				}
			}
			return UserPropCell{Form: FM_INTLIST, IntList: vals, Element: element}
		case FM_STRLIST:
			vals := make([]string, len(v.List))
			for i := range v.List {
				if s, ok := v.List[i].AsStr(); ok {
					vals[i] = s
				}
			}
			return UserPropCell{Form: FM_STRLIST, StrList: vals, Element: element}
		default:
			items := make([]UserPropCell, len(v.List))
			for i := range v.List {
				slotElm := []int32{
					ElementCreate(OwnerUserProp, 0, propID),
					ElmArray, int32(i),
				}
				items[i] = userPropCellFromValue(v.List[i], FM_LIST, slotElm, propID)
			}
			return UserPropCell{Form: FM_LIST, Element: element, ListItems: items}
		}
	}
	// 兜底：空列表/未知 → 保持声明形态的空槽。
	if declaredForm == 0 {
		declaredForm = FM_LIST
	}
	return UserPropCell{Form: declaredForm, Element: element}
}
