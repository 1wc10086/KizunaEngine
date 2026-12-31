// parts.rs 全套：PartsLoad/RGB/Select/Assign/Motion{,Pause,Stop,Test}。
// 参数序照 Rust Syscaller；id∈[0,64)（Stop/Test 为 1..63）；
// 多数 handler 末尾调 NextFreeID 回收运动槽（Rust 原义，返回值丢弃）。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// partsIDOK 取 parts 号（0..63）。
func partsIDOK(args []script.Value, i int) (int32, bool) {
	id, ok := argInt(args, i)
	if !ok || id < 0 || id >= 64 {
		return 0, false
	}
	return id, true
}

// freePartsSlot 回收该 parts 的待播运动槽位（忽略返回的空闲号）。
func (w *World) freePartsSlot(id int32) {
	if w.Parts != nil {
		_, _ = w.Parts.NextFreeID(uint8(id))
	}
}

// PartsLoad(id, path)：path=Nil→卸载保留名；字符串→经 VFS 装入；末尾回收槽位。
func PartsLoad(w *World, args []script.Value) script.Value {
	id, ok := partsIDOK(args, 0)
	if !ok || w.Parts == nil {
		return script.NilValue()
	}
	if argIsNil(args, 1) {
		w.Parts.UnloadKeepName(uint8(id))
	} else if path, ok := argAt(args, 1).AsString(); ok {
		if err := w.Parts.Load(uint16(id), path, w.VFS); err != nil {
			w.logOnce("partsload:"+path, "fvp: PartsLoad %s: %v", path, err)
		}
	}
	// 资源层 Load/Unload 都把部件 Running 清零（=未暂停），World 的暂停镜像必须同步清掉，
	// 否则后续 PartsMotionPause/Test 还按旧暂停态处理（PartsPaused 只是镜像，不是真源）。
	delete(w.PartsPaused, uint8(id))
	w.freePartsSlot(id)
	return script.NilValue()
}

// PartsRGB(id, r, g, b)：各通道须 Int∈[0,200]，否则该分量取默认 100（Rust 原义）。
func PartsRGB(w *World, args []script.Value) script.Value {
	id, ok := partsIDOK(args, 0)
	if !ok || w.Parts == nil {
		return script.NilValue()
	}
	ch := func(i int) uint8 {
		if v, ok := argInt(args, i); ok && v >= 0 && v <= 200 {
			return uint8(v)
		}
		return 100
	}
	w.Parts.SetRGB(uint16(id), ch(1), ch(2), ch(3))
	return script.NilValue()
}

// PartsSelect(id, entryID)：entry∈[0,256) 时以瞬间帧（duration=0）选帧绘制；
// 失败不阻断（Rust draw 失败仅记日志），末尾回收槽位。
func PartsSelect(w *World, args []script.Value) script.Value {
	id, ok := partsIDOK(args, 0)
	if !ok || w.Parts == nil {
		return script.NilValue()
	}
	if entry, ok := argInt(args, 1); ok && entry >= 0 && entry < 256 {
		// Rust draw_parts_to_texture：把第 entry 帧静态画到部件纹理（非运动播放）。
		if w.Motion != nil {
			w.Motion.DrawPartsToTexture(uint8(id), uint32(entry))
		}
	}
	w.freePartsSlot(id)
	return script.NilValue()
}

// PartsAssign(partsID, primID)：prim∈[0,4096) 时把 parts 绑到 prim；末尾回收槽位。
func PartsAssign(w *World, args []script.Value) script.Value {
	id, ok := partsIDOK(args, 0)
	if !ok || w.Parts == nil {
		return script.NilValue()
	}
	if prim, ok := argInt(args, 1); ok && prim >= 0 && prim < 4096 {
		w.Parts.AssignPrimID(uint8(id), uint16(prim))
	}
	w.freePartsSlot(id)
	return script.NilValue()
}

// PartsMotion(id, entryID, duration)：校验后启动部件动画并记最近一次配置（Pause 恢复用）。
func PartsMotion(w *World, args []script.Value) script.Value {
	id, ok := partsIDOK(args, 0)
	if !ok || w.Parts == nil {
		return script.NilValue()
	}
	entry, ok1 := argInt(args, 1)
	dur, ok2 := argInt(args, 2)
	if !ok1 || !ok2 || entry < 0 || entry >= 256 || dur < 1 || dur > 300000 {
		return script.NilValue()
	}
	_ = w.Parts.SetMotion(uint8(id), uint8(entry), uint32(dur))
	if w.PartsLast == nil {
		w.PartsLast = make(map[uint8][2]uint32)
	}
	w.PartsLast[uint8(id)] = [2]uint32{uint32(entry), uint32(dur)}
	return script.NilValue()
}

// PartsMotionPause(id, on)：on∈{0,1}。Rust 置部件运行旗保留进度；
// 资源 SetPaused(id, paused) 即此义（部件 Running 旗为暂停位，Tick 时冻结运动）。
func PartsMotionPause(w *World, args []script.Value) script.Value {
	id, ok := partsIDOK(args, 0)
	if !ok || w.Parts == nil {
		return script.NilValue()
	}
	on, ok := argInt(args, 1)
	if !ok || (on != 0 && on != 1) {
		return script.NilValue()
	}
	if w.PartsPaused == nil {
		w.PartsPaused = make(map[uint8]bool)
	}
	w.PartsPaused[uint8(id)] = on != 0
	w.Parts.SetPaused(uint8(id), on != 0)
	return script.NilValue()
}

// PartsMotionStop(id)：id∈[1,64)。
func PartsMotionStop(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 1 || id >= 64 || w.Parts == nil {
		return script.NilValue()
	}
	_ = w.Parts.StopMotion(uint8(id))
	return script.NilValue()
}

// PartsMotionTest(id) → True/Nil。Rust 只测运动槽是否在跑，不看部件暂停位
// （暂停只冻结 Tick 推进，parts_manager.rs tick_motions 里另行判断）。
func PartsMotionTest(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 1 || id >= 64 || w.Parts == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Parts.TestMotion(uint8(id)))
}
