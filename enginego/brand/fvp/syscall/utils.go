// utils.rs 的 syscall 群：参数序与返回值逐条照 Rust 原文（含 ExitMode 返回 True 的特例、
// WindowMode 的 -1..6 语义表、DissolveWait 的 Nil 轮询模式）。
package syscall

import (
	"fmt"
	mrand "math/rand/v2"
	"runtime"

	"kizuna/enginego/brand/fvp/script"
	"kizuna/enginego/core"
)

// randSeed 进程级平台随机种子：math/rand/v2 全局源由运行时随机播种，不再跨进程固定。
var randSeed = func() uint32 {
	s := mrand.Uint32() | 1 // 保证非 0，xorshift 状态 0 无意义
	if s == 0x9E3779B9 {    // 避开 NewWorld 的初始哨兵，否则每次都重新播种
		s++
	}
	return s
}()

// Rand() → Float[0,1)。Rust 每次调用都取平台随机流（platform_random::next_f32）。
// Go 侧保留每 World 的 xorshift（既有测试要求同进程两个 World 的序列一致），
// 但种子改为进程启动时从平台随机源取一次，序列不再跨进程固定。
func Rand(w *World, _ []script.Value) script.Value {
	if w.RandState == 0x9E3779B9 { // NewWorld 的初始常量：首次调用换成平台种子
		w.RandState = randSeed
	}
	return script.FloatValue(w.nextRandFloat())
}

// BreakPoint() → Nil，仅记日志（Rust break_point）。
func BreakPoint(w *World, _ []script.Value) script.Value {
	core.Logf("fvp: BREAKPOINT")
	return script.NilValue()
}

// Debmess(msg, var) → Nil。Rust Debmess 直接转调 DebugMessage：args[0] 是消息字符串、
// args[1] 是附带值（与文件头 "Debmess(level,msg)" 注释不同，以实现代码为准）；
// 消息非字符串返回 Nil。
func Debmess(w *World, args []script.Value) script.Value {
	msg, ok := argAt(args, 0).AsString()
	if !ok {
		return script.NilValue()
	}
	core.Logf("fvp DEBUG => %s: %v", msg, argAt(args, 1))
	return script.NilValue()
}

// FloatToInt(v) → Int；非 Float 返回 Int(0)（Rust float_to_int 的兜底值是 0 而非 Nil）。
func FloatToInt(w *World, args []script.Value) script.Value {
	if f, ok := argAt(args, 0).AsFloat(); ok {
		return script.IntValue(int32(f))
	}
	return script.IntValue(0)
}

// IntToText(value, width) → 左侧零填充字符串；任一参数非 Int 返回 Nil。
// Rust 用 `width as usize`：负 Int 会变成约 2^64 的宽度，必然分配爆炸。Go 侧没有该语义，
// 负数按 0 处理（唯一的防护性偏离）；非负宽度照 Rust 原样使用，不再钳到 64。
func IntToText(w *World, args []script.Value) script.Value {
	v, ok1 := argInt(args, 0)
	width, ok2 := argInt(args, 1)
	if !ok1 || !ok2 {
		return script.NilValue()
	}
	if width < 0 {
		width = 0
	}
	return script.StringValue(fmt.Sprintf("%0*d", int(width), v))
}

// SysProjFolder(dir) → Nil（Rust system_project_dir 直接返回 Nil，不回填路径）。
func SysProjFolder(w *World, _ []script.Value) script.Value {
	return script.NilValue()
}

// SysAtSkipName(a, b) → Nil（Rust 原样空实现）。
func SysAtSkipName(w *World, _ []script.Value) script.Value {
	return script.NilValue()
}

// WindowMode(mode)，mode∈[-1,6]，语义表照 Rust window_mode：
//
// 移动宿主（cfg android/ios，本移植的运行目标）先走专用分支：
//
//	0/1/-1 → CanFullscreen=true、render_flag=1，统一返回 1（宿主本就全屏）
//	2 → 返回 1；3 → True
//
// 其余（含桌面分支的 0/1/-1/2/3 与所有平台的 4/5/6）：
//
//	0 窗口化置 render_flag=0 返回 0；1 非独占全屏置 1 返回 1；
//	-1 独占全屏：CanFullscreen 时置 2 返回 -1，否则保持不变返回 1；
//	2 查询（内部 2→-1、3→-2 映射）；3 查询独占支持（True/Nil）；
//	4/5 置 IsFirstFrame true/false 返回 Nil；6 查询 IsFirstFrame（True/Nil）。
//
// 非 Int 或越界返回 Nil。
func WindowMode(w *World, args []script.Value) script.Value {
	mode, ok := argInt(args, 0)
	if !ok || mode < -1 || mode > 6 {
		return script.NilValue()
	}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		switch mode {
		case 0, 1, -1:
			w.CanFullscreen = true
			w.RenderFlag = 1
			return script.IntValue(1)
		case 2:
			return script.IntValue(1)
		case 3:
			return script.TrueValue()
		}
	}
	switch mode {
	case 0:
		w.RenderFlag = 0
		return script.IntValue(0)
	case 1:
		w.RenderFlag = 1
		return script.IntValue(1)
	case -1:
		if w.CanFullscreen {
			w.RenderFlag = 2
			return script.IntValue(-1)
		}
		return script.IntValue(1)
	case 2:
		out := w.RenderFlag
		switch out {
		case 2:
			out = -1
		case 3:
			out = -2
		}
		return script.IntValue(out)
	case 3:
		return trueOrNil(w.CanFullscreen)
	case 4:
		w.IsFirstFrame = true
		return script.NilValue()
	case 5:
		w.IsFirstFrame = false
		return script.NilValue()
	case 6:
		return trueOrNil(w.IsFirstFrame)
	}
	return script.NilValue()
}

// ExitMode(mode)，语义照 Rust exit_mode：
// 非 Int 返回 True（特例）；0: 若 ClosePending 则清之并返回 True，否则 Nil；
// 1: CloseImmediate=true；2: CloseImmediate=false；
// 3: LockScripter=true、记录 LastThread、清 MainExited、手动 break（TM.BreakAll）；
// 4: LockScripter=false、清 MainExited。其余返回 Nil。
func ExitMode(w *World, args []script.Value) script.Value {
	mode, ok := argInt(args, 0)
	if !ok {
		return script.TrueValue()
	}
	switch mode {
	case 0:
		if w.ClosePending {
			w.ClosePending = false
			return script.TrueValue()
		}
	case 1:
		w.CloseImmediate = true
	case 2:
		w.CloseImmediate = false
	case 3:
		w.LockScripter = true
		w.LastThread = w.CurrentThreadID()
		w.MainExited = false
		w.breakAll()
	case 4:
		w.LockScripter = false
		w.MainExited = false
	}
	return script.NilValue()
}

// TitleMenu(title) —— Rust title_menu 是空操作返回 Nil（标题界面由主循环负责，
// 这个 syscall 不触发任何切换），参数 title 忽略。
func TitleMenu(w *World, _ []script.Value) script.Value {
	return script.NilValue()
}

// ExitDialog() —— Rust request_exit_dialog + should_break（原引擎弹 Yes/No，rfvp 直接确认退出）。
// Go 侧：HostAction="exit" 交宿主走正常关闭路径，并 break 当前帧。
func ExitDialog(w *World, _ []script.Value) script.Value {
	w.SetHostAction("exit")
	w.breakAll()
	return script.NilValue()
}

// MenuMessSkip(x) → Nil（nullsub_2 空桩，world.rs 注册为 nullsub_2）。
func MenuMessSkip(w *World, _ []script.Value) script.Value {
	return script.NilValue()
}

// DissolveWait()，argc=1，两种模式照 Rust DissolveWait 实现：
//   - 参数为 Nil：轮询谓词——溶解进行中返回 True，否则 Nil（不入队）。
//   - 参数非 Nil：溶解进行中入队 RequestDissolveWait 阻塞当前线程，返回 Nil。
func DissolveWait(w *World, args []script.Value) script.Value {
	active := w.DissolveActive()
	if argIsNil(args, 0) {
		return trueOrNil(active)
	}
	if active {
		w.enqueue(script.ThreadRequest{Kind: script.RequestDissolveWait})
	}
	return script.NilValue()
}

// DissolveActive reports the script-controlled transition, independently of
// the internal loading overlay.
func (w *World) DissolveActive() bool {
	return w.Motion != nil && !w.Motion.IsDissolveDone()
}
