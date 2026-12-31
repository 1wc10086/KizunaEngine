package vm

// VM 状态、宿主契约与场景源接口。
//
// 边界：VM 只解释字节码并维护脚本可见状态；画面/音频/影片/设置界面全部
// 经 Host 接口交给会话层实现。这样 VM 能在测试里用一个假 Host 跑完整
// 合成场景，不需要图像解码器或 Flutter。

import (
	"fmt"
)

// Host 是 VM 与宿主之间的唯一通道。
//
// 所有方法都在会话的逻辑锁下调用（capi 每个 op 持 handle.mu），实现不必
// 自己加锁；但**不得**在方法里回调 VM（会重入）。
type Host interface {
	WaitPoll() bool
	BlockGeneration() uint64
	ProcGeneration() uint64
	RequestProcBoundary(kind ProcKind)

	StackPush(v Value)
	StackPop() (Value, bool)
	StackClear()
	StackLen() int

	TakeReadFlagRequest() bool
	SubmitReadFlagNo(no int32)
	DiscardReadFlagNoRequest()

	TakePendingSelPointResult() (int32, bool)

	TickFrame()
	SyncScriptInputFromRuntime()
	BeginInputFrame()
	InputNextFrame()

	// DispatchForm 执行一条表单命令。args 由 VM 拥有，实现不得保留引用。
	DispatchForm(formID uint32, args []Value) bool

	Globals() *Globals

	SetMessage(text string)
	SetName(name string)
	MarkRuntimeLoadCompleted()
}

// MwndTextHost 是可选宿主能力（不进 Host 接口，避免破坏既有实现）：
// CD_TEXT/CD_NAME 优先按当前 MWND 下标写入消息窗，宿主未实现时回落
// SetMessage/SetName。方法签名由会话层按此定义实现。
type MwndTextHost interface {
	CurrentMwndTextIndex() int32
	SetMessageToMwnd(idx int32, text string)
	SetNameToMwnd(idx int32, name string)
}

// LegacyWorldSyncHost 是可选宿主钩子：旧 GLOBAL.WORLD 链改写到 FRONT
// STAGE.WORLD 后，宿主把 FRONT 世界列表同步回 BACK（Rust
// sync_legacy_global_worlds_from_front）。世界列表归会话/舞台层持有，
// VM 只在宿主实现该接口时调用。
type LegacyWorldSyncHost interface {
	SyncLegacyWorldsFromFront()
}

// RuntimeIDMap 是 Rust RuntimeConstants（ctx.ids）的子集：运行时表单/元素
// 码覆盖，零值表示标准码（与 Rust ids==0 回落一致）。当前无包内来源填充
// 非零值（Rust 侧同样只有 Default），会话层可在构造 VMConfig 时注入。
type RuntimeIDMap struct {
	FormGlobalStage      uint32
	FormGlobalMov        uint32
	FormGlobalBgm        uint32
	FormGlobalBgmTable   uint32
	FormGlobalMath       uint32
	FormGlobalPcm        uint32
	FormGlobalPcmch      uint32
	FormGlobalSe         uint32
	FormGlobalPcmEvent   uint32
	FormGlobalExcall     uint32
	FormGlobalScreen     uint32
	FormGlobalMsgbk      uint32
	FormGlobalKoeST      uint32
	FormGlobalKey        uint32
	FormGlobalFrameAction uint32

	ElmArray       int32
	StageElmObject int32
	StageElmWorld  int32
}

// ProcKind 是 proc 边界类别（让出脚本循环的原因）。
type ProcKind uint8

const (
	ProcScript ProcKind = iota
	ProcDisp
	ProcFrame
	ProcCommand
	ProcMessageBlock
	ProcMessageWait
	ProcKeyWait
	ProcTimeWait
	ProcMovieWait
	ProcWipeWait
	ProcAudioWait
	ProcEventWait
	ProcSelection
	ProcSystemModal
)

// VMConfig 是 form 号可注入配置。
type VMConfig struct {
	FmVoid, FmInt, FmStr, FmLabel, FmList, FmIntList, FmStrList int32
	MaxSteps                                                    uint64

	// IDs 是运行时码覆盖（零值=标准码恒等）；FormRemap 是显式表单 remap，
	// 命中时优先于 canonical 规则。两者都由 canonicalRuntimeFormID 消费。
	IDs      RuntimeIDMap
	FormRemap map[uint32]uint32

	// InlineMaxSteps 是 RunUserCommandInline 的步数上限（0=100000）。
	InlineMaxSteps uint64
}

func DefaultVMConfig() VMConfig {
	return VMConfig{
		FmVoid: FM_VOID, FmInt: FM_INT, FmStr: FM_STR,
		FmLabel: FM_LABEL, FmList: FM_LIST, FmIntList: FM_INTLIST, FmStrList: FM_STRLIST,
	}
}

// CallMeta 是"当前正在执行的命令元素链"（等价 Rust 的 ctx.vm_call）。
// 表单实现靠它拿到完整的元素链与重载编号。
type CallMeta struct {
	Element []int32
	AlID    int64
	RetForm int64
}

// SceneSource 是 VM 访问剧本包的最小接口。
type SceneSource interface {
	SceneCount() int
	FindSceneNo(name string) int
	FindIncCmdNo(name string) (uint32, bool)
	SceneData(scnNo int) []byte
	IncCmd(index uint32) (scnNo int32, offset int32, ok bool)
	IncCmdCount() int
	IncProp(index int) (form int32, size int32, ok bool)
	IncPropCount() int
	IncCmdName(index uint32) string
	StringCodec() SceneCodec
	SceneNameByNo(scnNo int) string
}

// SceneCodec 是剧本字符串编码的本地枚举（与 format.SceneStringCodec 对齐）。
// 用本地类型而不是直接依赖 format：VM 的单测用内存夹具时不需要构造整包。
type SceneCodec int

const (
	SceneCodecPlain SceneCodec = iota
	SceneCodecXor
)

// 编译期断言：VM 实现的接口。
var _ = fmt.Sprintf

// resumePoint 与 sceneExecFrame 的定义在 vm_api.go / exec.go 里使用。
type gosubReturn struct {
	pc      int
	retForm int32
}

type sceneExecFrame struct {
	Stream           *SceneStream
	CurrentSceneNo   int
	CurrentSceneName string
	CurrentLineNo    int32
	CallDepth        int
}

// VM 是单个剧本 VM。Siglus 只有一个脚本线程，因此不需要内部锁；
// 并发访问由会话层的 handle.mu 串行化。
type VM struct {
	cfg  VMConfig
	host Host

	stream *SceneStream

	intStack      []int32
	strStack      []string
	elementPoints []int

	callStack        []*CallFrame
	callFramePool    []*CallFrame
	gosubReturnStack []gosubReturn

	userProps      map[uint16]*UserPropCell
	sceneUserProps map[int]map[uint16]*UserPropCell

	sceneStack []sceneExecFrame

	savePoint     *ResumePoint
	selPointStack []*ResumePoint

	currentSceneNo   int
	currentSceneName string
	currentLineNo    int32

	unknownOpcodes map[uint8]uint64
	unknownForms   map[int32]uint64

	steps  uint64
	halted bool

	// 组合链递归深度上限：REF 写透传/尾组合成环时返回错误而不是栈溢出。
	assignDepth  int
	commandDepth int

	delayedRetForm             int32
	scriptInputSyncedThisFrame bool
	yieldSafeAfterStep         bool

	scenes                SceneSource
	sceneStreams          []cachedStream
	sceneStreamBytes      int
	sceneNameResolveCache map[string]int
	userCmdResolveCache   map[int]map[string]ResolvedUserCommand

	callFlagCount int

	// vmCall 是当前命令的元素链（表单实现经 CurrentCall 读取）。
	vmCall *CallMeta

	// inlineDepth 防 RunUserCommandInline 经宿主回调重入。
	inlineDepth int
}

// ResolvedUserCommand 是解析后的用户命令入口。
type ResolvedUserCommand struct {
	EncodedNo      int
	Name           string
	TargetSceneNo  int
	TargetOffset   int
	IncludeCommand bool
}

// ResumePoint 是 SAVEPOINT/SELPOINT 快照。
type ResumePoint struct {
	Stream *SceneStream

	IntStack      []int32
	StrStack      []string
	ElementPoints []int

	CallStack        []*CallFrame
	GosubReturnStack []gosubReturn

	UserProps      map[uint16]*UserPropCell
	SceneUserProps map[int]map[uint16]*UserPropCell

	CurrentSceneNo   int
	CurrentSceneName string
	CurrentLineNo    int32

	sceneReturns []sceneExecFrame
	selectionRuntime any

	ScriptInputSynced bool
}

// NewVM 构造 VM。callFlagCount 来自 Gameexe 的 CALL_FLAG.CNT（缺省 50，上限 256）。
func NewVM(cfg VMConfig, stream *SceneStream, host Host, scenes SceneSource, callFlagCount int) *VM {
	if callFlagCount <= 0 || callFlagCount > MaxCallFlagCount {
		callFlagCount = DefaultCallFlagCount
	}
	v := &VM{
		cfg: cfg, host: host, scenes: scenes, stream: stream,
		callStack:             make([]*CallFrame, 0, 8),
		callFramePool:         make([]*CallFrame, 0, 8),
		userProps:             make(map[uint16]*UserPropCell, 64),
		sceneUserProps:        make(map[int]map[uint16]*UserPropCell, 4),
		currentSceneNo:        -1,
		currentLineNo:         -1,
		unknownOpcodes:        make(map[uint8]uint64, 8),
		unknownForms:          make(map[int32]uint64, 8),
		delayedRetForm:        -1,
		sceneNameResolveCache: make(map[string]int, 16),
		userCmdResolveCache:   make(map[int]map[string]ResolvedUserCommand, 8),
		callFlagCount:         callFlagCount,
	}
	v.callStack = append(v.callStack, v.baseFrame())
	return v
}

func (v *VM) baseFrame() *CallFrame {
	return NewCallFrame(v.cfg.FmVoid, false, false, 0, v.callFlagCount)
}

// --- 栈 ----------------------------------------------------------------------

func (v *VM) pushInt(x int32)  { v.intStack = append(v.intStack, x) }
func (v *VM) pushStr(s string) { v.strStack = append(v.strStack, s) }

func (v *VM) pushDefaultForRet(retForm int32) {
	switch retForm {
	case v.cfg.FmInt, v.cfg.FmLabel:
		v.pushInt(0)
	case v.cfg.FmStr:
		v.pushStr("")
	}
}

func (v *VM) pushElement(elm []int32) {
	v.elementPoints = append(v.elementPoints, len(v.intStack))
	v.intStack = append(v.intStack, elm...)
}

func (v *VM) popInt() (int32, error) {
	if len(v.intStack) == 0 {
		return 0, fmt.Errorf("int stack underflow: %s", v.errorContext())
	}
	x := v.intStack[len(v.intStack)-1]
	v.intStack = v.intStack[:len(v.intStack)-1]
	return x, nil
}

func (v *VM) peekInt() (int32, error) {
	if len(v.intStack) == 0 {
		return 0, fmt.Errorf("int stack underflow (peek): %s", v.errorContext())
	}
	return v.intStack[len(v.intStack)-1], nil
}

func (v *VM) popStr() (string, error) {
	if len(v.strStack) == 0 {
		return "", fmt.Errorf("str stack underflow: %s", v.errorContext())
	}
	s := v.strStack[len(v.strStack)-1]
	v.strStack = v.strStack[:len(v.strStack)-1]
	return s, nil
}

func (v *VM) peekStr() (string, error) {
	if len(v.strStack) == 0 {
		return "", fmt.Errorf("str stack underflow (peek): %s", v.errorContext())
	}
	return v.strStack[len(v.strStack)-1], nil
}

// popElement 弹出元素链。返回的是**拷贝**（审计结论，不可改 view/scratch）：
// 链会被表单/全局上下文长期持有；且 execAssignInstr 先弹 rhs 元素再弹目标链、
// execArg 循环连弹多条，元素还要存进槽位——view 与共享 scratch 都会被后续
// pop/push 覆盖。拷贝即正确性边界。
func (v *VM) popElement() ([]int32, error) {
	if len(v.elementPoints) == 0 {
		return nil, fmt.Errorf("element stack underflow (missing ELM_POINT): %s", v.errorContext())
	}
	start := v.elementPoints[len(v.elementPoints)-1]
	v.elementPoints = v.elementPoints[:len(v.elementPoints)-1]
	if start < 0 || start > len(v.intStack) {
		return nil, fmt.Errorf("invalid element point start=%d len=%d: %s", start, len(v.intStack), v.errorContext())
	}
	elm := make([]int32, len(v.intStack)-start)
	copy(elm, v.intStack[start:])
	v.intStack = v.intStack[:start]
	return elm, nil
}

func (v *VM) streamPC() int {
	if v.stream == nil {
		return 0
	}
	return v.stream.PC
}

func (v *VM) unknownForm(form int32, where string) { v.unknownForms[form]++ }
func (v *VM) unknownOpcode(op uint8)               { v.unknownOpcodes[op]++ }

// formatSceneCodec 是旧名字的别名（迁移期兼容）。
type formatSceneCodec = SceneCodec

const (
	sceneCodecPlain = SceneCodecPlain
	sceneCodecXor   = SceneCodecXor
)

// SceneCodecFromFormat 把字符串编码的布尔标记映射成 VM 的本地枚举。
// （由 session 适配层调用：format 的 Xor 对应 true。）
func SceneCodecFromFormat(xor bool) SceneCodec {
	if xor {
		return SceneCodecXor
	}
	return SceneCodecPlain
}
