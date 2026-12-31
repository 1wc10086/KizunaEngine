// timer.rs 三件套（TimerSet/TimerGet/TimerSuspend），状态归 resource.SlotTimerManager
// （16 数值槽，Tick 语义与 Rust timer_manager 一致：Elapsed 钳到 Resolution 后停用）。
// TimerGet 公式照 Rust 原文：
//
//	default 为 Int∈[1,10000]：enabled→default*elapsed/resolution，否则→default；
//	default 非 Int：enabled→elapsed，否则→0；default 为 Int 但越界→Nil（else-if 链决定的落空）。
//
// 挂起经 SlotTimerManager.Suspend 冻结（Tick 跳过），不再自管累计量。
package syscall

import (
	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
)

// TimerSet(id∈[0,16), resolution∈[1,100000])：elapsed 清零并启用。
func TimerSet(w *World, args []script.Value) script.Value {
	id, ok1 := argInt(args, 0)
	res, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || id < 0 || id >= 16 || res <= 0 || res > 100000 || w.slotTimers == nil {
		return script.NilValue()
	}
	w.slotTimers.SetElapsedMs(int(id), 0)
	w.slotTimers.SetResolution(int(id), uint32(res))
	w.slotTimers.SetEnabled(int(id), true)
	return script.NilValue()
}

// TimerGet(id, default)。
func TimerGet(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id >= 16 || w.slotTimers == nil {
		return script.NilValue()
	}
	enabled := w.slotTimers.GetEnabled(int(id))
	elapsed := w.slotTimers.GetElapsedMs(int(id))
	resolution := w.slotTimers.GetResolution(int(id))
	if resolution == 0 {
		resolution = 1
	}
	if def, isInt := argInt(args, 1); isInt {
		if def < 1 || def > 10000 {
			return script.NilValue() // Rust 的 else-if 链：Int 越界落空到最终 Nil
		}
		if enabled {
			return script.IntValue(int32(uint64(def) * uint64(elapsed) / uint64(resolution)))
		}
		return script.IntValue(def)
	}
	if enabled {
		return script.IntValue(int32(elapsed))
	}
	return script.IntValue(0)
}

// TimerSuspend(on)：suspended = 参数类型不是 True（Rust: set_suspend(!matches!(True))）。
func TimerSuspend(w *World, args []script.Value) script.Value {
	suspended := argAt(args, 0).Kind != script.KindTrue
	if w.slotTimers != nil {
		w.slotTimers.SetSuspend(suspended)
	}
	return script.NilValue()
}

// CaptureSlotTimers copies the script timers without exposing the live manager.
func (w *World) CaptureSlotTimers() *resource.SlotTimerManager {
	if w.slotTimers == nil {
		return nil
	}
	timers := *w.slotTimers
	return &timers
}

func (w *World) RestoreSlotTimers(timers resource.SlotTimerManager) {
	w.slotTimers = &timers
}
