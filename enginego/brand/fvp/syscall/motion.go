// motion.rs 全套：Motion*(Alpha/Move/MoveR/MoveS2/MoveZ/Pause/Anim) 与 V3D*。
// 参数序以 Rust Syscaller 的 get_var 顺序为准（duration 第 6 位附近、typ 次之、reverse 末位
// 且按"非 Nil 即逆向"判定）；不可靠的源/目标参（非 Int 或越界）回退为 prim 当前值
// （各 handler 注释标明回退表）。动画推进由 MotionManager.Tick 在 session 帧循环驱动。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// motionTypeOK 插值类型 ∈[0,5]（None=0/Linear=1/Accelerate=2/Decelerate=3/Rebound=4/Bounce=5，
// Rust MoveMotionType::try_from 原值域；MotionAlpha 的 typ 语义不同，单独处理）。
func motionTypeOK(args []script.Value, i int) (int32, bool) {
	v, ok := argInt(args, i)
	if !ok || v < 0 || v > 5 {
		return 0, false
	}
	return v, true
}

// durationOK 时长 ∈[1,300000]。
func durationOK(args []script.Value, i int) (int32, bool) {
	v, ok := argInt(args, i)
	if !ok || v <= 0 || v > 300000 {
		return 0, false
	}
	return v, true
}

// primOr fallbackInt: Int∈[lo,hi] 用该值，否则用 def。
func pickInt(args []script.Value, i int, lo, hi int32, def int32) int32 {
	if v, ok := argInt(args, i); ok && v >= lo && v <= hi {
		return v
	}
	return def
}

// MotionAlpha(id, srcAlpha, dstAlpha, duration, typ, reverse)：
// typ 任意类型都启动：只有 Int 1 是立即型，其余（0/负值/越界/Nil/非 Int）一律线性
// （Rust int_or_default(typ,0) 后 try_into 失败回落 Linear，绝不拒绝）。
// src/dst 越界回退 prim 当前 Alpha。
func MotionAlpha(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	p := w.primOf(id)
	cur := int32(0)
	if p != nil {
		cur = int32(p.Alpha)
	}
	src := pickInt(args, 1, 0, 255, cur)
	dst := pickInt(args, 2, 0, 255, cur)
	dur, ok := durationOK(args, 3)
	if !ok {
		return script.NilValue()
	}
	typ := int32(0) // 默认 Linear
	if v, ok := argInt(args, 4); ok && v == 1 {
		typ = 1 // 仅 1=Immediate；2..5 在 AlphaMotionType 无定义，照 Rust 回落 Linear
	}
	w.Motion.SetAlphaMotion(id, src, dst, dur, typ, argNonNil(args, 5))
	if typ == 1 && p != nil {
		p.Alpha = uint8(src) // 立即型：当场落值（资源 Tick 也会处理，双保险无副作用）
	}
	return script.NilValue()
}

func MotionAlphaStop(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	w.Motion.StopAlphaMotion(id)
	return script.NilValue()
}

func MotionAlphaTest(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestAlphaMotion(id))
}

// MotionMove(id, srcX, srcY, dstX, dstY, duration, typ, reverse)：
// src/dst 非 Int 回退 prim 当前 X/Y。
func MotionMove(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	p := w.primOf(id)
	cx, cy := int32(0), int32(0)
	if p != nil {
		cx, cy = int32(p.X), int32(p.Y)
	}
	srcX := pickInt(args, 1, -1<<30, 1<<30-1, cx)
	srcY := pickInt(args, 2, -1<<30, 1<<30-1, cy)
	dstX := pickInt(args, 3, -1<<30, 1<<30-1, cx)
	dstY := pickInt(args, 4, -1<<30, 1<<30-1, cy)
	dur, ok := durationOK(args, 5)
	if !ok {
		return script.NilValue()
	}
	typ, ok := motionTypeOK(args, 6)
	if !ok {
		return script.NilValue()
	}
	w.Motion.SetMoveMotion(id, srcX, srcY, dstX, dstY, dur, typ, argNonNil(args, 7))
	return script.NilValue()
}

func MotionMoveStop(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	w.Motion.StopMoveMotion(id)
	return script.NilValue()
}

func MotionMoveTest(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestMoveMotion(id))
}

// MotionMoveR(id, srcR, dstR, duration, typ, reverse)：src/dst 非 Int 回退 prim.Rotation。
func MotionMoveR(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	cur := int32(0)
	if p := w.primOf(id); p != nil {
		cur = int32(p.Rotation)
	}
	src := pickInt(args, 1, -1<<30, 1<<30-1, cur)
	dst := pickInt(args, 2, -1<<30, 1<<30-1, cur)
	dur, ok := durationOK(args, 3)
	if !ok {
		return script.NilValue()
	}
	typ, ok := motionTypeOK(args, 4)
	if !ok {
		return script.NilValue()
	}
	w.Motion.SetRotationMotion(id, src, dst, dur, typ, argNonNil(args, 5))
	return script.NilValue()
}

func MotionMoveRStop(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	w.Motion.StopRotationMotion(id)
	return script.NilValue()
}

func MotionMoveRTest(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestRotationMotion(id))
}

// MotionMoveS2 uses the script's axis-paired order. The Rust syscall wrapper's
// local names differ from its callee signature, so args 2 and 3 feed dstX and srcY.
func MotionMoveS2(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	curW, curH := int32(1000), int32(1000)
	if p := w.primOf(id); p != nil {
		curW, curH = int32(p.FactorX), int32(p.FactorY)
	}
	srcW := pickInt(args, 1, 100, 10000, curW)
	dstW := pickInt(args, 2, 100, 10000, curW)
	srcH := pickInt(args, 3, 100, 10000, curH)
	dstH := pickInt(args, 4, 100, 10000, curH)
	dur, ok := durationOK(args, 5)
	if !ok {
		return script.NilValue()
	}
	typ, ok := motionTypeOK(args, 6)
	if !ok {
		return script.NilValue()
	}
	w.Motion.SetScaleMotion(id, srcW, srcH, dstW, dstH, dur, typ, argNonNil(args, 7))
	return script.NilValue()
}

func MotionMoveS2Stop(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	w.Motion.StopScaleMotion(id)
	return script.NilValue()
}

func MotionMoveS2Test(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestScaleMotion(id))
}

// MotionMoveZ(id, srcZ, dstZ, duration, typ, reverse)：src/dst 任意 Int 都收，
// 只有非 Int 才回退 prim.Z（i16 窄化在资源层 ZMotion 字段，Rust syscall 不做范围拒绝）。
func MotionMoveZ(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	cur := int32(0)
	if p := w.primOf(id); p != nil {
		cur = int32(p.Z)
	}
	src := cur
	if v, ok := argInt(args, 1); ok {
		src = v
	}
	dst := cur
	if v, ok := argInt(args, 2); ok {
		dst = v
	}
	dur, ok := durationOK(args, 3)
	if !ok {
		return script.NilValue()
	}
	typ, ok := motionTypeOK(args, 4)
	if !ok {
		return script.NilValue()
	}
	w.Motion.SetZMotion(id, src, dst, dur, typ, argNonNil(args, 5))
	return script.NilValue()
}

func MotionMoveZStop(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	w.Motion.StopZMotion(id)
	return script.NilValue()
}

func MotionMoveZTest(w *World, args []script.Value) script.Value {
	id, ok := validPrimArg(args, 0)
	if !ok || w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestZMotion(id))
}

// MotionPause(id, pause)：id∈[0,4095]；Int 0→Paused=false、1→true、Nil→查询返回 Int(0/1)。
func MotionPause(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id > 4095 {
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok {
		switch v {
		case 0:
			p.Paused = false
			return script.NilValue()
		case 1:
			p.Paused = true
			return script.NilValue()
		}
		return script.NilValue()
	}
	if argIsNil(args, 1) {
		if p.Paused {
			return script.IntValue(1)
		}
		return script.IntValue(0)
	}
	return script.NilValue()
}

// MotionAnim(primID, sprtPrimID, time, mode)：mode Int<=1→SetAnimMotion(mode=1)、
// Int<=2→SetAnimMotion(mode=2)、其余→AppendAnimMotion（Rust match 原序，含负值落第一分支）。
func MotionAnim(w *World, args []script.Value) script.Value {
	primID := argIntOr(args, 0, 0)
	sprtID := argIntOr(args, 1, 0)
	timeMS := argIntOr(args, 2, 0)
	if w.Motion == nil {
		return script.NilValue()
	}
	mode := argAt(args, 3)
	if v, ok := mode.AsInt(); ok && v <= 1 {
		w.Motion.SetAnimMotion(primID, sprtID, timeMS, 1)
	} else if v, ok := mode.AsInt(); ok && v <= 2 {
		w.Motion.SetAnimMotion(primID, sprtID, timeMS, 2)
	} else {
		w.Motion.AppendAnimMotion(primID, sprtID, timeMS)
	}
	return script.NilValue()
}

func MotionAnimStop(w *World, args []script.Value) script.Value {
	if w.Motion != nil {
		w.Motion.StopAnimMotion(argIntOr(args, 0, 0))
	}
	return script.NilValue()
}

func MotionAnimTest(w *World, args []script.Value) script.Value {
	if w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestAnimMotion(argIntOr(args, 0, 0)))
}

// V3DSet(x, y, z)：非 Int 分量保持 Motion 当前值，Motion.SetV3D 直写三维值（不启运动）。
func V3DSet(w *World, args []script.Value) script.Value {
	if w.Motion != nil {
		x, y, z := w.Motion.GetV3DX(), w.Motion.GetV3DY(), w.Motion.GetV3DZ()
		if v, ok := argInt(args, 0); ok {
			x = v
		}
		if v, ok := argInt(args, 1); ok {
			y = v
		}
		if v, ok := argInt(args, 2); ok {
			z = v
		}
		w.Motion.SetV3D(x, y, z)
	}
	return script.NilValue()
}

// V3DMotion(destX, destY, destZ, duration, typ, reverse)：dest Nil→保持 Motion 当前值；
// 校验后 Motion.SetV3DMotion(dest, dur, typ, reverse非Nil)（extra 尾参口径见资源 motionExtra）。
func V3DMotion(w *World, args []script.Value) script.Value {
	if w.Motion == nil {
		return script.NilValue()
	}
	dx, dy, dz := w.Motion.GetV3DX(), w.Motion.GetV3DY(), w.Motion.GetV3DZ()
	if v, ok := argInt(args, 0); ok {
		dx = v
	} else if !argIsNil(args, 0) {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok {
		dy = v
	} else if !argIsNil(args, 1) {
		return script.NilValue()
	}
	if v, ok := argInt(args, 2); ok {
		dz = v
	} else if !argIsNil(args, 2) {
		return script.NilValue()
	}
	dur, ok := durationOK(args, 3)
	if !ok {
		return script.NilValue()
	}
	typ, ok := motionTypeOK(args, 4)
	if !ok {
		return script.NilValue()
	}
	_ = w.Motion.SetV3DMotion(dx, dy, dz, dur, typ, argNonNil(args, 5))
	return script.NilValue()
}

// V3DMotionPause(pause)：Int0/1 设暂停、Nil 查询返回 Int（Motion.GetV3DMotionPaused）、其余 Nil。
func V3DMotionPause(w *World, args []script.Value) script.Value {
	if v, ok := argInt(args, 0); ok {
		switch v {
		case 0:
			if w.Motion != nil {
				w.Motion.SetV3DMotionPaused(false)
			}
			return script.NilValue()
		case 1:
			if w.Motion != nil {
				w.Motion.SetV3DMotionPaused(true)
			}
			return script.NilValue()
		}
		return script.NilValue()
	}
	if argIsNil(args, 0) {
		if w.Motion != nil && w.Motion.GetV3DMotionPaused() {
			return script.IntValue(1)
		}
		return script.IntValue(0)
	}
	return script.NilValue()
}

func V3DMotionStop(w *World, _ []script.Value) script.Value {
	if w.Motion != nil {
		_ = w.Motion.StopV3DMotion()
	}
	return script.NilValue()
}

func V3DMotionTest(w *World, _ []script.Value) script.Value {
	if w.Motion == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Motion.TestV3DMotion())
}
