package vm

// 手写的保护上限（codes_gen.go 之外的补充）。
//
// 原实现里这些限制是"靠 Vec 长度/递归深度自然失败"，Go 显式写出来，
// 防止损坏脚本把进程拖死。

const (
	maxArgListDepth      = 64      // FM_LIST 参数嵌套深度
	maxArgListCount      = 1 << 16 // 单条指令的实参/具名参数上限
	maxIntStackDepth     = 1 << 20
	maxSceneStreams      = 1 << 14
	maxInlineExecSteps   = 1 << 22 // 单次内联执行的步数上限
	maxFrameActionRounds = 64      // 一帧内 frame-action finish 的排空轮数
)
