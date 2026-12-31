package vm

// Globals 是跨表单共享的脚本可见状态（对应 runtime/globals.rs 的
// GlobalState 的脚本侧子集）。
//
// 刻意只包含 VM 需要的部分：画面/音频/存档等归属宿主（Session），VM 不持有
// 它们的真值，避免同一状态两份来源。表单实现若要读画面状态，经 Host 查询。

// WipeState 是一次擦除过渡的参数（原引擎 WIPE 系列命令写入）。
type WipeState struct {
	Active     bool
	Type       int32
	TimeMS     int32
	BeginOrder int32
	EndOrder   int32
	BeginLayer int32
	EndLayer   int32
}

// ExcallState 是 EXCALL（系统界面场景）的脚本 proc 请求位。
type ExcallState struct {
	ExCallFlag             bool
	ScriptProcRequested    bool
	ScriptProcPopRequested bool
}

// FrameActionState 是一个帧动作（每帧按名字调用脚本过程）的注册项。
//
// 原引擎用"form id + 当前对象链"描述它；这里保留同样的定位信息，执行时由
// VM 的 TickFrame 拼出调用参数。
type FrameActionState struct {
	// CmdName 为空表示该帧没有注册回调。
	CmdName string
	ScnName string
	// EndTime < 0 表示不自动结束；否则计数器到达该值后执行 finish 回调。
	EndTime int32
	EndFlag bool
	// ObjectChain 是该帧动作所属对象（紧凑链），空表示全局表单级。
	ObjectChain      []int32
	FrameActionChain []int32
}

// Globals 是脚本可见的跨表单状态。
//
// 字段命名尽量与参考实现一致，便于对照；不用的字段不保留（渲染/音频由宿主
// 拥有，放进 VM 会制造第二份真值）。
type Globals struct {
	// 当前紧凑对象上下文：`OBJ[3].CHILD[2].X` 这类省略 stage 的写法靠它定位。
	CurrentObjectChain []int32
	CurrentStageObject [2]int // {stage, runtime slot}

	// 擦除（WIPE）状态。
	Wipe WipeState

	// EXCALL proc 请求位。
	ExcallState ExcallState

	// 帧动作表（formID → 注册项）。键是表单 id（FRAME_ACTION 79 等）。
	FrameActions map[uint32]*FrameActionState

	// WipeDone 由宿主设置：擦除动画播完为 true。
	WipeDone bool

	// IntProps/StrProps 是泛型父表单属性袋（Rust globals.int_props/str_props）：
	// 键为父表单 id，内层键为槽位（元素链首码）。VM 的 try_parent_slot_*
	// 路径读写这里；表单处理器经宿主侧 prop_access 等价路径读写同一语义。
	IntProps map[uint32]map[int32]int64
	StrProps map[uint32]map[int32]string
}

func NewGlobals() *Globals {
	return &Globals{
		CurrentStageObject: [2]int{-1, -1},
		FrameActions:       make(map[uint32]*FrameActionState, 8),
		IntProps:           make(map[uint32]map[int32]int64, 8),
		StrProps:           make(map[uint32]map[int32]string, 8),
	}
}
