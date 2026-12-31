// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"

	"kizuna/enginego/brand/siglus/vm"
)

// WORLD 世界与相机（Rust forms/stage.rs dispatch_world_* 与 runtime/globals.rs
// WorldState 移植）。旧实现完全没有 WORLD 分派：STAGE[s].WORLD[...] 落 VM
// 默认推 0，脚本读写全丢、依赖世界坐标的标题直接卡死或画面错位。

// intEvent 是 Rust IntEvent 的 Go 移植：value 是存储值（oneshot 设置立即
// 落到目标值），curValue 是每帧插值出的动画值（渲染侧取它）。
type intEvent struct {
	defValue   int32
	value      int32
	curTime    int32
	endTime    int32
	delayTime  int32
	startValue int32
	curValue   int32
	endValue   int32
	loopType   int32 // -1 无，0 一次性，1 循环，2 往返
	speedType  int32 // -1 无，0 线性，1 加速，2 减速
	realFlag   int32
}

func newIntEvent(def int32) intEvent {
	e := intEvent{defValue: def, loopType: -1, speedType: -1}
	e.reinit()
	return e
}

func (e *intEvent) reinit() {
	e.value = e.defValue
	e.curTime = 0
	e.endTime = 0
	e.delayTime = 0
	e.startValue = e.defValue
	e.curValue = e.defValue
	e.endValue = e.defValue
	e.loopType = -1
	e.speedType = -1
	e.realFlag = 0
}

func (e *intEvent) setValue(v int32) { e.value = v }
func (e *intEvent) getValue() int32  { return e.value }
func (e *intEvent) totalValue() int32 {
	return e.curValue
}

func (e *intEvent) setEvent(value, totalTime, delayTime, speedType, realFlag int32) {
	e.curTime = 0
	e.endTime = totalTime
	e.delayTime = delayTime
	e.startValue = e.value
	e.curValue = e.value
	e.endValue = value
	e.loopType = 0
	e.speedType = speedType
	e.realFlag = realFlag
	e.value = value
}

func (e *intEvent) loopEvent(startValue, endValue, loopTime, delayTime, speedType, realFlag int32) {
	e.curTime = 0
	e.endTime = loopTime
	e.delayTime = delayTime
	e.startValue = startValue
	e.curValue = startValue
	e.endValue = endValue
	e.loopType = 1
	e.speedType = speedType
	e.realFlag = realFlag
}

func (e *intEvent) endEvent() {
	e.loopType = -1
	e.curValue = e.value
}

func (e *intEvent) checkEvent() bool { return e.loopType != -1 }

func (e *intEvent) tick(deltaGame, deltaReal int32) {
	if e.loopType == -1 {
		e.curValue = e.value
		return
	}
	delta := deltaGame
	if e.realFlag != 0 {
		delta = deltaReal
	}
	e.curTime = int32(min(int64(e.curTime)+int64(delta), math.MaxInt32))
	e.curValue = e.value
	endTime, startValue, endValue := e.endTime, e.startValue, e.endValue
	curTime := e.curTime - e.delayTime
	if e.loopType == 0 && curTime-endTime >= 0 {
		e.loopType = -1
		return
	}
	if curTime <= 0 {
		e.curValue = startValue
		return
	}
	if endTime <= 0 {
		e.curValue = endValue
		return
	}
	if e.loopType == 1 {
		curTime %= endTime
	}
	if e.loopType == 2 {
		curTime %= endTime * 2
		if curTime-endTime > 0 {
			curTime = endTime - (curTime - endTime)
		}
	}
	switch e.speedType {
	case 0:
		e.curValue = int32(float64(endValue-startValue)*float64(curTime)/float64(endTime) + float64(startValue))
	case 1:
		ct, et := float64(curTime), float64(endTime)
		e.curValue = int32(float64(endValue-startValue)*ct*ct/et/et + float64(startValue))
	case 2:
		ct, et := float64(curTime-endTime), float64(endTime)
		e.curValue = int32(-float64(endValue-startValue)*ct*ct/et/et + float64(endValue))
	}
}

type worldState struct {
	no            int32
	mode          int32
	eye, pint, up [3]intEvent
	viewAngle     int32
	mono          int32
	order         int32
	layer         int32
	wipeCopy      int32
	wipeErase     int32
	// SET_CAMERA_EVE_XZ_ROTATE animates an arc around PINT; the stored
	// eye values become the destination immediately for script queries.
	xzLoop, xzCur, xzEnd, xzDelay, xzSpeed int32
	scriptEvents                           map[int32]*intEvent
	extraInt                               map[int32]int64
	extraStr                               map[int32]string
	// World lights/fog (Rust globals LightState/FogGlobalState are global,
	// but launch scripts bind them per world through session state; the
	// stage keeps per-world copies here for the mesh rasterizer and bake
	// fog). Empty/default = no world lights (mesh falls back to a default
	// directional) and fog disabled, so steady-state cost stays zero.
	lights     []WorldLight
	fogEnabled bool
	fogNear    float32
	fogFar     float32
	fogColor   [3]float32 // RGB 0..1 (Rust fog default 0.62 grey when enabled w/o color)
}

func newWorldState(no int32) *worldState {
	w := &worldState{no: no}
	w.reinit()
	return w
}

func (w *worldState) reinit() {
	w.mode = 1
	w.eye = [3]intEvent{newIntEvent(0), newIntEvent(0), newIntEvent(-1000)}
	w.pint = [3]intEvent{newIntEvent(0), newIntEvent(0), newIntEvent(0)}
	w.up = [3]intEvent{newIntEvent(0), newIntEvent(1), newIntEvent(0)}
	w.viewAngle = 450
	w.mono, w.order, w.layer, w.wipeCopy, w.wipeErase = 0, 0, 0, 0, 0
	w.xzLoop, w.xzCur, w.xzEnd, w.xzDelay, w.xzSpeed = -1, 0, 0, 0, 0
	w.scriptEvents = nil
	w.extraInt = nil
	w.extraStr = nil
	w.lights = nil
	w.fogEnabled = false
	w.fogNear, w.fogFar, w.fogColor = 0, 0, [3]float32{}
}

func (r *Runtime) ensureWorldList(stageIdx, cnt int) []*worldState {
	list := r.worlds[stageIdx]
	if len(list) < cnt {
		for i := len(list); i < cnt; i++ {
			list = append(list, newWorldState(int32(i)))
		}
	}
	r.worlds[stageIdx] = list
	return list
}

func (r *Runtime) dispatchWorldList(stageIdx, op int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool) {
	list := r.worlds[stageIdx]
	switch op {
	case vm.ELM_WORLDLIST_CREATE_WORLD:
		old := len(list)
		r.worlds[stageIdx] = append(list, newWorldState(int32(old)))
		r.revision++
		return vm.IntValue(int64(old)), true
	case vm.ELM_WORLDLIST_DESTROY_WORLD:
		if n := len(r.worlds[stageIdx]); n > 0 {
			r.worlds[stageIdx] = r.worlds[stageIdx][:n-1]
		}
		r.revision++
		return vm.IntValue(0), true
	}
	// 裸 WORLD（无 op）：有返回值取长度；无返回值创建（Rust 双形态）。
	if meta.RetForm != 0 {
		return vm.IntValue(int64(len(list))), true
	}
	old := len(list)
	r.worlds[stageIdx] = append(list, newWorldState(int32(old)))
	r.revision++
	return vm.IntValue(int64(old)), true
}

// dispatchWorldItem 处理 STAGE[s].WORLD[idx].<op>（含 *_EVE 事件尾）。
func (r *Runtime) dispatchWorldItem(stageIdx int32, idx int32, op int32, tail []int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool) {
	if idx < 0 || idx >= maxObjects {
		return objectDefault(meta.RetForm), true
	}
	r.ensureWorldList(int(stageIdx), int(idx)+1)
	w := r.worlds[stageIdx][idx]

	setV, hasSet := int64(0), false
	if meta.AlID == 1 && len(args) == 1 {
		if n, ok := args[0].AsI64(); ok {
			setV, hasSet = n, true
		}
	}
	isEventTail := len(tail) > 0 && tail[0] >= 0 && tail[0] <= 4

	scalar := func(field *int32) (vm.Value, bool) {
		if hasSet {
			*field = int32(setV)
			r.revision++
			return vm.IntValue(0), true
		}
		return vm.IntValue(int64(*field)), true
	}
	cameraScalar := func(ev *intEvent) (vm.Value, bool) {
		if isEventTail {
			return r.dispatchIntEventLike(ev, args, meta)
		}
		if hasSet {
			ev.setValue(int32(setV))
			r.revision++
			return vm.IntValue(0), true
		}
		return vm.IntValue(int64(ev.getValue())), true
	}

	switch op {
	case vm.ELM_WORLD_INIT:
		no := w.no
		w.reinit()
		w.no = no
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_WORLD_GET_NO:
		return vm.IntValue(int64(w.no)), true
	case vm.ELM_WORLD_CAMERA_EYE_X:
		return cameraScalar(&w.eye[0])
	case vm.ELM_WORLD_CAMERA_EYE_Y:
		return cameraScalar(&w.eye[1])
	case vm.ELM_WORLD_CAMERA_EYE_Z:
		return cameraScalar(&w.eye[2])
	case vm.ELM_WORLD_CAMERA_PINT_X:
		return cameraScalar(&w.pint[0])
	case vm.ELM_WORLD_CAMERA_PINT_Y:
		return cameraScalar(&w.pint[1])
	case vm.ELM_WORLD_CAMERA_PINT_Z:
		return cameraScalar(&w.pint[2])
	case vm.ELM_WORLD_CAMERA_UP_X:
		return cameraScalar(&w.up[0])
	case vm.ELM_WORLD_CAMERA_UP_Y:
		return cameraScalar(&w.up[1])
	case vm.ELM_WORLD_CAMERA_UP_Z:
		return cameraScalar(&w.up[2])
	case vm.ELM_WORLD_CAMERA_EYE_X_EVE:
		return r.worldCameraEvent(w, &w.eye[0], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_EYE_Y_EVE:
		return r.worldCameraEvent(w, &w.eye[1], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_EYE_Z_EVE:
		return r.worldCameraEvent(w, &w.eye[2], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_PINT_X_EVE:
		return r.worldCameraEvent(w, &w.pint[0], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_PINT_Y_EVE:
		return r.worldCameraEvent(w, &w.pint[1], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_PINT_Z_EVE:
		return r.worldCameraEvent(w, &w.pint[2], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_UP_X_EVE:
		return r.worldCameraEvent(w, &w.up[0], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_UP_Y_EVE:
		return r.worldCameraEvent(w, &w.up[1], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_UP_Z_EVE:
		return r.worldCameraEvent(w, &w.up[2], tail, meta, args)
	case vm.ELM_WORLD_CAMERA_VIEW_ANGLE:
		return scalar(&w.viewAngle)
	case vm.ELM_WORLD_MONO:
		return scalar(&w.mono)
	case vm.ELM_WORLD_ORDER:
		return scalar(&w.order)
	case vm.ELM_WORLD_LAYER:
		return scalar(&w.layer)
	case vm.ELM_WORLD_WIPE_COPY:
		return scalar(&w.wipeCopy)
	case vm.ELM_WORLD_WIPE_ERASE:
		return scalar(&w.wipeErase)
	case vm.ELM_WORLD_SET_CAMERA_EYE:
		w.eye[0].setValue(intArg(args, 0))
		w.eye[1].setValue(intArg(args, 1))
		w.eye[2].setValue(intArg(args, 2))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_WORLD_SET_CAMERA_PINT:
		w.pint[0].setValue(intArg(args, 0))
		w.pint[1].setValue(intArg(args, 1))
		w.pint[2].setValue(intArg(args, 2))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_WORLD_SET_CAMERA_UP:
		w.up[0].setValue(intArg(args, 0))
		w.up[1].setValue(intArg(args, 1))
		w.up[2].setValue(intArg(args, 2))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_WORLD_CALC_CAMERA_EYE:
		dist := float64(intArg(args, 0))
		rh := float64(intArg(args, 1)) / 10 * math.Pi / 180
		rv := float64(intArg(args, 2)) / 10 * math.Pi / 180
		px, py, pz := float64(w.pint[0].getValue()), float64(w.pint[1].getValue()), float64(w.pint[2].getValue())
		w.eye[0].setValue(int32(px - dist*math.Sin(rh)*math.Cos(rv)))
		w.eye[1].setValue(int32(py + dist*math.Sin(rv)))
		w.eye[2].setValue(int32(pz - dist*math.Cos(rh)*math.Cos(rv)))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_WORLD_CALC_CAMERA_PINT:
		dist := float64(intArg(args, 0))
		rh := float64(intArg(args, 1)) / 10 * math.Pi / 180
		rv := float64(intArg(args, 2)) / 10 * math.Pi / 180
		ex, ey, ez := float64(w.eye[0].getValue()), float64(w.eye[1].getValue()), float64(w.eye[2].getValue())
		w.pint[0].setValue(int32(ex + dist*math.Sin(rh)*math.Cos(rv)))
		w.pint[1].setValue(int32(ey + dist*math.Sin(rv)))
		w.pint[2].setValue(int32(ez + dist*math.Cos(rh)*math.Cos(rv)))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_WORLD_SET_CAMERA_EVE_XZ_ROTATE:
		x, z := intArg(args, 0), intArg(args, 1)
		w.xzLoop, w.xzCur, w.xzEnd, w.xzDelay, w.xzSpeed = 0, 0, intArg(args, 2), intArg(args, 3), intArg(args, 4)
		w.eye[0].startValue = w.eye[0].value
		w.eye[2].startValue = w.eye[2].value
		w.eye[0].curValue = w.eye[0].startValue
		w.eye[2].curValue = w.eye[2].startValue
		w.eye[0].endValue = x
		w.eye[2].endValue = z
		w.eye[0].setValue(x)
		w.eye[2].setValue(z)
		r.revision++
		return vm.IntValue(0), true
	}

	if isEventTail {
		if w.scriptEvents == nil {
			w.scriptEvents = make(map[int32]*intEvent)
		}
		ev, ok := w.scriptEvents[op]
		if !ok {
			created := newIntEvent(0)
			ev = &created
			w.scriptEvents[op] = ev
		}
		return r.dispatchIntEventLike(ev, args, meta)
	}
	// 未知 op：Rust 回落 extra_int/extra_str 存储（MODE 等运行时注册码走这里）。
	if hasSet {
		if s, ok := args[0].AsStr(); ok {
			if w.extraStr == nil {
				w.extraStr = make(map[int32]string)
			}
			w.extraStr[op] = s
		} else {
			if w.extraInt == nil {
				w.extraInt = make(map[int32]int64)
			}
			w.extraInt[op] = setV
		}
		r.revision++
		return vm.IntValue(0), true
	}
	if s, ok := w.extraStr[op]; ok {
		return vm.StrValue(s), true
	}
	return vm.IntValue(w.extraInt[op]), true
}

// worldCameraEvent 处理 CAMERA_*_EVE 码：带事件尾走事件分派，否则标量读写。
func (r *Runtime) worldCameraEvent(w *worldState, ev *intEvent, tail []int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool) {
	if len(tail) > 0 && tail[0] >= 0 && tail[0] <= 4 {
		return r.dispatchIntEventLike(ev, args, meta)
	}
	if meta.AlID == 1 && len(args) == 1 {
		if n, ok := args[0].AsI64(); ok {
			ev.setValue(int32(n))
			r.revision++
			return vm.IntValue(0), true
		}
	}
	return vm.IntValue(int64(ev.getValue())), true
}

// dispatchIntEventLike 复刻 Rust dispatch_int_event_like 的参数个数语义：
// 0 参 = CHECK（有返回值时）/END，4 参 = 一次性事件，5 参 = 循环事件。
func (r *Runtime) dispatchIntEventLike(ev *intEvent, args []vm.Value, meta vm.CallMeta) (vm.Value, bool) {
	switch len(args) {
	case 0:
		if meta.RetForm != 0 {
			return vm.IntValue(boolToInt(ev.checkEvent())), true
		}
		ev.endEvent()
		return vm.IntValue(0), true
	case 4:
		ev.setEvent(intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3), 0)
		r.revision++
		return vm.IntValue(0), true
	case 5:
		ev.loopEvent(intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3), intArg(args, 4), 0)
		r.revision++
		return vm.IntValue(0), true
	}
	return vm.IntValue(0), true
}

func (w *worldState) tickXZRotate(game int32) {
	if w.xzLoop < 0 {
		return
	}
	w.xzCur = int32(min(int64(w.xzCur)+int64(game), math.MaxInt32))
	t, end := int64(w.xzCur)-int64(w.xzDelay), int64(w.xzEnd)
	if w.xzLoop == 0 && t >= end {
		w.xzLoop = -1
		return
	}
	x, z := &w.eye[0], &w.eye[2]
	if t <= 0 {
		x.curValue, z.curValue = x.startValue, z.startValue
		return
	}
	if end <= 0 {
		return
	}
	switch w.xzLoop {
	case 1:
		t %= end
	case 2:
		t %= end * 2
		if t > end {
			t = 2*end - t
		}
	}
	cur, total := float64(t), float64(end)
	switch w.xzSpeed {
	case 1:
		cur = math.Trunc(cur * cur / total)
	case 2:
		diff := cur - total
		cur = math.Trunc(total - diff*diff/total)
	}
	// Moving the camera around the focal point uses the shortest angle.
	// Interpolating X/Z as independent scalars would cut across the arc.
	px, pz := float64(w.pint[0].curValue), float64(w.pint[2].curValue)
	sx, sz := float64(x.startValue)-px, float64(z.startValue)-pz
	ex, ez := float64(x.endValue)-px, float64(z.endValue)-pz
	startRadius, endRadius := math.Hypot(sx, sz), math.Hypot(ex, ez)
	startAngle, endAngle := math.Atan2(sz, sx), math.Atan2(ez, ex)
	blend := cur / total
	radius := startRadius + (endRadius-startRadius)*blend
	angle := startAngle + math.Remainder(endAngle-startAngle, 2*math.Pi)*blend
	x.curValue, z.curValue = int32(px+math.Cos(angle)*radius), int32(pz+math.Sin(angle)*radius)
}

// TickWorlds 按游戏时钟推进全部世界相机事件（session 每帧调用）。
func (r *Runtime) TickWorlds() {
	game, real := r.ganClock.game, r.ganClock.real
	gameDelta, realDelta := game-r.worldClock, real-r.worldRealClock
	r.worldClock, r.worldRealClock = game, real
	if gameDelta <= 0 && realDelta <= 0 {
		return
	}
	d := int32(min(gameDelta, math.MaxInt32))
	rd := int32(min(realDelta, math.MaxInt32))
	changed := false
	cameraChanged := false
	for st := range r.worlds {
		for _, w := range r.worlds[st] {
			if w == nil {
				continue
			}
			eye, target, up, _ := w.cameraValues()
			for i := range w.eye {
				w.eye[i].tick(d, rd)
				w.pint[i].tick(d, rd)
				w.up[i].tick(d, rd)
			}
			for _, ev := range w.scriptEvents {
				ev.tick(d, rd)
			}
			w.tickXZRotate(d)
			nextEye, nextTarget, nextUp, _ := w.cameraValues()
			cameraChanged = cameraChanged || eye != nextEye || target != nextTarget || up != nextUp
		}
		// 舞台自有效果事件与舞台震屏状态同帧推进（Rust ScreenFormState::tick）。
		for _, e := range r.stageEffects[st] {
			if e == nil {
				continue
			}
			for _, ev := range e.events {
				if ev.checkEvent() {
					changed = true
				}
				ev.tick(d, rd)
			}
		}
		for _, q := range r.quakes[st] {
			if q == nil || q.qtype < 0 {
				continue
			}
			changed = true
			q.curTime += d
			if q.ending {
				q.endCur += d
			}
			loopForever := q.cnt == 0 && q.endCnt == 0
			span := int64(q.timeMS) * (int64(q.cnt) + int64(q.endCnt))
			if (!loopForever && int64(q.curTime) >= span) || (q.ending && q.endCur >= q.endTotal) {
				q.reinit()
			}
		}
	}
	if cameraChanged {
		r.revision++
	}
	// 效果事件/震屏活跃时每帧推进参数帧（project 按 fxRev 失效自有缓存）。
	if changed {
		r.fxRev++
	}
}

// --- WORLD camera / lights / fog for rendering (render_math.rs port) ---

// WorldLight mirrors Rust LightState (globals.rs): Kind 0=directional,
// 1=point, 2=spot (3=shadow-map spot is treated as spot; no shadow pass).
// Atten is (constant, linear, quadratic, range); Cone is
// (innerCos, outerCos, falloff, shadowFlag) as in sprite.wgsl.
type WorldLight struct {
	ID       int32
	Kind     int32
	Diffuse  [4]float32
	Ambient  [4]float32
	Specular [4]float32
	Pos      [3]float32
	Dir      [3]float32
	Atten    [4]float32
	Cone     [4]float32
}

// SetWorldLights replaces a world's light list (session wiring point; no
// ELM_WORLD_* dispatch codes exist for lights in the Go VM tables, so
// script-created lights reach the stage through this setter only).
func (r *Runtime) SetWorldLights(stageIdx, worldIdx int32, lights []WorldLight) {
	if r == nil || stageIdx < 0 || int(stageIdx) >= stageCount || worldIdx < 0 || int(worldIdx) >= maxObjects {
		return
	}
	r.ensureWorldList(int(stageIdx), int(worldIdx)+1)
	r.worlds[stageIdx][worldIdx].lights = append([]WorldLight(nil), lights...)
	r.revision++
}

// SetWorldFog enables a world's flat fog (near/far in world units,
// color RGB 0..1). Fog applies only to objects with FOG_USE!=0 whose WORLD
// index matches; disabled worlds cost nothing.
func (r *Runtime) SetWorldFog(stageIdx, worldIdx int32, near, far float32, color [3]float32) {
	if r == nil || stageIdx < 0 || int(stageIdx) >= stageCount || worldIdx < 0 || int(worldIdx) >= maxObjects {
		return
	}
	r.ensureWorldList(int(stageIdx), int(worldIdx)+1)
	w := r.worlds[stageIdx][worldIdx]
	w.fogEnabled = true
	w.fogNear, w.fogFar, w.fogColor = near, far, color
	r.revision++
}

// cameraBasis is render_math.rs camera_basis: orthonormal
// (forward, right, up) from eye/target/up.
type cameraBasis struct {
	eye, target, forward, right, up [3]float64
}

func camSub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func camAdd(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func camDot(a, b [3]float64) float64    { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func camCross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func camNorm(v [3]float64) [3]float64 {
	l := math.Sqrt(camDot(v, v))
	if l <= 1e-12 {
		return [3]float64{}
	}
	return [3]float64{v[0] / l, v[1] / l, v[2] / l}
}

func cameraBasisFrom(eye, target, up [3]float64) cameraBasis {
	forward := camNorm(camSub(target, eye))
	right := camNorm(camCross(up, forward))
	if camDot(right, right) <= 1e-12 {
		// Eye looking along up: pick any perpendicular (Rust normalize
		// would yield zero; a stable fallback avoids NaNs).
		alt := [3]float64{1, 0, 0}
		if math.Abs(forward[0]) > 0.9 {
			alt = [3]float64{0, 1, 0}
		}
		right = camNorm(camCross(forward, alt))
	}
	up2 := camNorm(camCross(forward, right))
	return cameraBasis{eye: eye, target: target, forward: forward, right: right, up: up2}
}

func defaultCameraBasis() cameraBasis {
	return cameraBasisFrom([3]float64{0, 0, -1000}, [3]float64{0, 0, 0}, [3]float64{0, 1, 0})
}

// renderValue is the value the renderer should see this frame: with no
// event running that is the stored value (TickWorlds would copy it into
// curValue on its next tick); with an event it is the animated curValue.
func (e *intEvent) renderValue() int32 {
	if e.loopType == -1 {
		return e.value
	}
	return e.curValue
}

func (w *worldState) cameraValues() (eye, target, up [3]float64, viewAngle int32) {
	for i := 0; i < 3; i++ {
		eye[i] = float64(w.eye[i].renderValue())
		target[i] = float64(w.pint[i].renderValue())
		up[i] = float64(w.up[i].renderValue())
	}
	if w.xzLoop >= 0 {
		eye[0], eye[2] = float64(w.eye[0].curValue), float64(w.eye[2].curValue)
	}
	return eye, target, up, w.viewAngle
}

func (w *worldState) isDefaultCamera() bool {
	eye, target, up, viewAngle := w.cameraValues()
	return eye == [3]float64{0, 0, -1000} && target == [3]float64{} && up == [3]float64{0, 1, 0} && viewAngle == 450
}

func (r *Runtime) worldAt(stage, idx int32) *worldState {
	if r == nil || stage < 0 || int(stage) >= stageCount || idx < 0 || int(idx) >= len(r.worlds[stage]) {
		return nil
	}
	return r.worlds[stage][idx]
}

// worldCamera returns the camera for (stage, world idx): basis + vertical
// FOV in degrees. ok=false when the world slot does not exist (callers
// then use the default camera, matching Rust's Sprite defaults).
func (r *Runtime) worldCamera(stage, idx int32) (cameraBasis, float64, bool) {
	w := r.worldAt(stage, idx)
	if w == nil {
		return defaultCameraBasis(), 45, false
	}
	eye, target, up, viewAngle := w.cameraValues()
	return cameraBasisFrom(eye, target, up), float64(viewAngle) / 10, true
}

// worldForObject resolves an object's WORLD slot when the owning stage is
// unknown (mesh attach/tick paths): the mesh tick threads the real stage
// into meshObjectState.stage; otherwise prefer a stage whose world camera
// was actually configured, falling back to FRONT.
func (r *Runtime) worldForObject(o *object) *worldState {
	if r == nil || o == nil || o.world < 0 {
		return nil
	}
	if o.mesh != nil && o.mesh.stage >= 0 {
		if w := r.worldAt(o.mesh.stage, o.world); w != nil {
			return w
		}
	}
	for _, st := range [...]int32{front, back, next} {
		if w := r.worldAt(st, o.world); w != nil && !w.isDefaultCamera() {
			return w
		}
	}
	return r.worldAt(front, o.world)
}

// projectPoint is render_math.rs project_point (perspective branch):
// returns screen x/y and camera-space depth cz; ok=false behind near.
func projectPoint(b cameraBasis, viewAngleDeg, winW, winH float64, p [3]float64) (float64, float64, float64, bool) {
	rel := camSub(p, b.eye)
	cx, cy, cz := camDot(rel, b.right), camDot(rel, b.up), camDot(rel, b.forward)
	if cz <= 1e-3 {
		return 0, 0, cz, false
	}
	if winW <= 0 {
		winW = 1280
	}
	if winH <= 0 {
		winH = 720
	}
	vfov := viewAngleDeg * math.Pi / 180
	vfov = min(max(vfov, 1e-3), math.Pi-1e-3)
	tanHalfV := max(math.Tan(vfov*0.5), 1e-3)
	tanHalfH := max(tanHalfV*winW/winH, 1e-3)
	xNdc := cx / (cz * tanHalfH)
	yNdc := cy / (cz * tanHalfV)
	return (xNdc + 1) * 0.5 * winW, (1 - yNdc) * 0.5 * winH, cz, true
}

// fogFactorForDepth is the shared linear fog term (sprite.wgsl fog):
// clamp((depth-near)/max(far-near,eps),0,1).
func fogFactorForDepth(depth, near, far float32) float32 {
	span := far - near
	if span < 1e-5 {
		span = 1e-5
	}
	t := (depth - near) / span
	if t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}
