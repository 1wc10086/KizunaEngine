// other_anm.rs 中非 legacy 的部分：LipAnim/LipSync/Dissolve/Snow/SnowStart/SnowStop。
// 口型/雪的配置与推进归 MotionManager（SetLipMotion/SetSnowMotion 等），World 只保留
// 镜像（SnowActive/SnowParams 供组合层判断）。
package syscall

import (
	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
)

// Dissolve starts the same mask or palette transition used by the rfvp renderer.
func Dissolve(w *World, args []script.Value) script.Value {
	duration, ok := argInt(args, 0)
	if !ok || duration < 1 || duration > 300000 || w.Motion == nil {
		return script.NilValue()
	}
	value := argAt(args, 1)
	motion := w.Motion
	kind := resource.DissolveColoredFadeIn
	color := motion.Dissolve.ColorID
	if path, ok := value.AsString(); ok {
		mask := resource.NewGraphBuff()
		if err := mask.LoadFromVFS(w.VFS, path); err != nil {
			w.logOnce("dissolve:"+path, "fvp: dissolve mask %q: %v", path, err)
			return script.NilValue()
		}
		if mask.LoadKind != resource.GraphLoadMask {
			w.logOnce("dissolve:"+path, "fvp: dissolve mask %q is not an 8-bit NVSG", path)
			return script.NilValue()
		}
		motion.DissolveMask = mask
		kind = resource.DissolveMaskFadeIn
		if argAt(args, 2).Kind == script.KindTrue {
			kind = resource.DissolveMaskFadeInOut
		}
	} else if id, ok := value.AsInt(); ok {
		if id < 1 || id > 255 {
			return script.NilValue()
		}
		color = id
		kind = resource.DissolveColoredFadeOut
		if prim := motion.MaskPrim; prim != nil {
			prim.X = int16(argIntOr(args, 3, 0))
			prim.Y = int16(argIntOr(args, 4, 0))
			prim.W = int16(argIntOr(args, 5, int32(w.ScreenW)))
			prim.H = int16(argIntOr(args, 6, int32(w.ScreenH)))
		}
	}
	motion.StartDissolveDur(uint32(duration), int32(kind), color, -1)
	return script.NilValue()
}

// LipAnim(id, typ, id2, dur, id3, dur2, id4, dur3)：
// typ=Nil→停该 prim 口型（Motion.StopLipMotion）；typ Int∈[0,3]→Motion.SetLipMotion 存配置。
// 校验范围照 Rust（prim 1..4095、dur 1..300000、id4 可 0）。
func LipAnim(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	if argIsNil(args, 1) {
		if w.Motion != nil {
			w.Motion.StopLipMotion(id)
		}
		if w.Lips != nil {
			delete(w.Lips, id)
		}
		return script.NilValue()
	}
	slot, ok := argInt(args, 1)
	if !ok || slot < 0 || slot > 3 {
		return script.NilValue()
	}
	id2, ok1 := argInt(args, 2)
	d2, ok2 := argInt(args, 3)
	id3, ok3 := argInt(args, 4)
	d3, ok4 := argInt(args, 5)
	// Rust：id4 为 Nil 时按 0（无第四帧），只有其它非 Int 才拒绝。
	id4, ok5 := int32(0), true
	if !argIsNil(args, 6) {
		id4, ok5 = argInt(args, 6)
	}
	d4, ok6 := argInt(args, 7)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return script.NilValue()
	}
	validPrimOrZero := func(v int32, zeroOK bool) bool {
		if v == 0 && zeroOK {
			return true
		}
		return v >= 1 && v <= 4095
	}
	validDur := func(v int32) bool { return v >= 1 && v <= 300000 }
	if !validPrimOrZero(id2, false) || !validDur(d2) || !validPrimOrZero(id3, false) || !validDur(d3) ||
		!validPrimOrZero(id4, true) || !validDur(d4) {
		return script.NilValue()
	}
	if w.Lips == nil {
		w.Lips = make(map[int32]lipRec)
	}
	w.Lips[id] = lipRec{
		BgmSlot:          slot,
		FramePrims:       [3]int32{id2, id3, id4},
		FrameDurationsMS: [3]int32{d2, d3, d4},
	}
	if w.Motion != nil {
		_ = w.Motion.SetLipMotion(id, slot, id2, d2, id3, d3, id4, d4)
	}
	return script.NilValue()
}

// LipSync(id, sync)：sync=Int!=0 / True → 启用；Nil → 禁用并由资源 Tick 复位第一帧。
// 帧选择（按 BGM 在播态轮播）由 MotionManager.tickLips 推进（BGMPlaying 由 session 每帧同步）。
func LipSync(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	v := argAt(args, 1)
	enable := false
	switch v.Kind {
	case script.KindInt:
		enable = v.Int != 0
	case script.KindTrue:
		enable = true
	case script.KindNil:
		enable = false
	default:
		return script.NilValue()
	}
	if w.LipSyncOn == nil {
		w.LipSyncOn = make(map[int32]bool)
	}
	w.LipSyncOn[id] = enable
	if w.Motion != nil {
		w.Motion.SetLipSync(id, enable)
	}
	return script.NilValue()
}

// bgmSlotPlaying BGM 槽（Audio 通道）是否在播（供 SyncMotionBGM/口型同步）。
func (w *World) bgmSlotPlaying(slot int32) bool {
	t := w.AudioState[audioKeyBase+slot]
	return t != nil && t.Playing && !t.Finished
}

// Snow(id∈[0,1], w, h, arg3..arg17)：共 18 参 → Motion.SetSnowMotion(id, arg1..arg17, screenW, screenH)，
// 全参存 World.SnowParams 镜像。Rust 要求全部 18 个参数都是 Int 且各自在范围内，任一不合法
// 整条拒绝（无副作用）；范围表逐条照 other_anm.rs snow。
func Snow(w *World, args []script.Value) script.Value {
	ranges := [18][2]int32{
		{0, 1},        // id
		{0, 4096},     // width
		{0, 4096},     // height
		{0, 4095},     // arg3
		{2, 64},       // arg4
		{2, 64},       // arg5
		{1, 16},       // arg6
		{10, 10000},   // arg7
		{10, 10000},   // arg8
		{1, 1024},     // arg9
		{1, 1024},     // arg10
		{-4096, 4096}, // arg11（Rust 代码是 -4096..=4096，日志文案写 0..4096）
		{-4096, 4096}, // arg12
		{0, 1024},     // arg13
		{0, 255},      // arg14
		{0, 255},      // arg15
		{10, 10000},   // arg16
		{0, 255},      // arg17
	}
	params := make([]int32, 18)
	for i := 0; i < 18; i++ {
		v, ok := argInt(args, i)
		if !ok || v < ranges[i][0] || v > ranges[i][1] {
			return script.NilValue()
		}
		params[i] = v
	}
	id := params[0]
	if w.SnowParams == nil {
		w.SnowParams = make(map[int32][]int32)
	}
	if w.SnowActive == nil {
		w.SnowActive = make(map[int32]bool)
	}
	w.SnowParams[int32(id)] = params
	w.SnowActive[int32(id)] = true
	if w.Motion != nil {
		p := make([]int32, 17)
		copy(p, params[1:])
		w.Motion.SetSnowMotion(uint32(id),
			p[0], p[1], p[2], p[3], p[4], p[5], p[6], p[7], p[8], p[9], p[10], p[11], p[12], p[13], p[14], p[15], p[16],
			int32(w.ScreenW), int32(w.ScreenH))
	}
	return script.NilValue()
}

// SnowStart(id)/SnowStop(id) → Motion.StartSnowMotion/StopSnowMotion + 镜像。
func SnowStart(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id > 1 {
		return script.NilValue()
	}
	if w.SnowActive == nil {
		w.SnowActive = make(map[int32]bool)
	}
	w.SnowActive[id] = true
	if w.Motion != nil {
		w.Motion.StartSnowMotion(uint32(id))
	}
	return script.NilValue()
}

func SnowStop(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id > 1 {
		return script.NilValue()
	}
	if w.SnowActive == nil {
		w.SnowActive = make(map[int32]bool)
	}
	w.SnowActive[id] = false
	if w.Motion != nil {
		w.Motion.StopSnowMotion(uint32(id))
	}
	return script.NilValue()
}
