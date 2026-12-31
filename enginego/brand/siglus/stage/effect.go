// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"

	"kizuna/enginego/brand/siglus/vm"
)

// STAGE.EFFECT + 帧效果应用（Rust forms/stage.rs dispatch_stage_effect_* 与
// runtime/mod.rs apply_stage_render_effects 移植）。
//
// 应用顺序与 Rust 一致（disp_proc_stage_ready）：SCREEN 效果 → SCREEN 震屏 →
// 本 stage 效果 → 本 stage 震屏 → SHAKE 平移。效果按 (order,layer) 排序器
// 范围过滤，值合并走 Rust 的 combine_lerp / color_rate 公式。SCREEN 侧的
// 效果/震屏/抖动由 session 每帧经 SetFrameEffects 喂入（其事件真值在会话层），
// STAGE 侧效果存在舞台自己的列表里、由 TickWorlds 一并推进事件时间。

// EffectParam 是一帧效果参数（session 桥与舞台自有效果共用同一形状）。
type EffectParam struct {
	X, Y, Z                                    int32
	Mono, Reverse, Bright, Dark                int32
	ColorR, ColorG, ColorB                     int32
	ColorRate                                  int32
	ColorAddR, ColorAddG, ColorAddB            int32
	BeginOrder, BeginLayer, EndOrder, EndLayer int32
}

// Used 报告效果是否任一分量非零（Rust effect_is_use，session 桥接用）。
func (e *EffectParam) Used() bool { return e.used() }

func (e *EffectParam) used() bool {
	return e.X != 0 || e.Y != 0 || e.Z != 0 || e.Mono != 0 || e.Reverse != 0 ||
		e.Bright != 0 || e.Dark != 0 || e.ColorR != 0 || e.ColorG != 0 || e.ColorB != 0 ||
		e.ColorRate != 0 || e.ColorAddR != 0 || e.ColorAddG != 0 || e.ColorAddB != 0
}

// QuakeParam 是震屏参数帧（Rust ScreenQuakeState 的渲染相关字段）。
type QuakeParam struct {
	QuakeType              int32
	Vec, Power             int32
	CurTime, TotalTime     int32
	Ending                 bool
	EndCur, EndTotal       int32
	Cnt, EndCnt            int32
	CenterX, CenterY       int32
	BeginOrder, BeginLayer int32
	EndOrder, EndLayer     int32
	Active                 bool
}

// FrameEffects 是 session 每帧下发的 SCREEN 侧渲染参数。
type FrameEffects struct {
	ScreenEffects  []EffectParam
	ScreenQuakes   []QuakeParam
	ShakeX, ShakeY int32
}

// SetFrameEffects 接收 session 的帧效果；内容变化才抬 fxRev（project 缓存
// 一并按 fxRev 失效，静止帧零成本复用）。
func (r *Runtime) SetFrameEffects(fx FrameEffects) {
	if frameEffectsEqual(r.frameFx, fx) {
		return
	}
	r.frameFx = fx
	r.fxRev++
}

func frameEffectsEqual(a, b FrameEffects) bool {
	if a.ShakeX != b.ShakeX || a.ShakeY != b.ShakeY {
		return false
	}
	if len(a.ScreenEffects) != len(b.ScreenEffects) || len(a.ScreenQuakes) != len(b.ScreenQuakes) {
		return false
	}
	for i := range a.ScreenEffects {
		if a.ScreenEffects[i] != b.ScreenEffects[i] {
			return false
		}
	}
	for i := range a.ScreenQuakes {
		if a.ScreenQuakes[i] != b.ScreenQuakes[i] {
			return false
		}
	}
	return true
}

// --- 震屏曲线（Rust globals.rs ScreenQuakeState::transform 移植） ---

type quakeTransform struct {
	x, y      int32
	scale     float64
	rotateDeg float64
	centerX   int32
	centerY   int32
}

func speedUpLimit(now, start, startValue, end, endValue int32) int32 {
	if start == end {
		return endValue
	}
	lo := float64(min(start, end))
	hi := float64(max(start, end))
	t := min(max(float64(now), lo), hi)
	s, e := float64(start), float64(end)
	sv, ev := float64(startValue), float64(endValue)
	return int32((t-s)*(t-s)*(ev-sv)/((e-s)*(e-s)) + sv)
}

func speedDownLimit(now, start, startValue, end, endValue int32) int32 {
	if start == end {
		return endValue
	}
	lo := float64(min(start, end))
	hi := float64(max(start, end))
	t := min(max(float64(now), lo), hi)
	s, e := float64(start), float64(end)
	sv, ev := float64(startValue), float64(endValue)
	return int32(-(t-e)*(t-e)*(ev-sv)/((e-s)*(e-s)) + ev)
}

func linearLimit(now, start int32, startValue float64, end int32, endValue float64) float64 {
	if start == end {
		return endValue
	}
	if now <= min(start, end) {
		if start < end {
			return startValue
		}
		return endValue
	}
	if now >= max(start, end) {
		if start < end {
			return endValue
		}
		return startValue
	}
	return (endValue-startValue)*float64(now-start)/float64(end-start) + startValue
}

func quakeTransformOf(q *QuakeParam) quakeTransform {
	const scaleUnit = 1000
	if !q.Active {
		return quakeTransform{scale: 1}
	}
	quarter := max(q.TotalTime/4, 1)
	jump := ((q.CurTime % max(q.TotalTime, 1)) + max(q.TotalTime, 1)) % max(q.TotalTime, 1)
	var xSign, ySign int32
	switch q.Vec {
	case 0:
		xSign, ySign = 0, -1
	case 1:
		xSign, ySign = 1, -1
	case 2:
		xSign, ySign = 1, 0
	case 3:
		xSign, ySign = 1, 1
	case 4:
		xSign, ySign = 0, 1
	case 5:
		xSign, ySign = -1, 1
	case 6:
		xSign, ySign = -1, 0
	case 7:
		xSign, ySign = -1, -1
	}
	var x, y, scale, rotate int32
	scale = scaleUnit
	tt := q.TotalTime
	switch q.QuakeType {
	case 0:
		var v int32
		switch {
		case jump < tt/4:
			v = speedUpLimit(jump, 0, 0, quarter, q.Power/2)
		case jump < tt/2:
			v = speedDownLimit(jump-tt/4, 0, q.Power/2, quarter, q.Power)
		case jump < tt*3/4:
			v = speedUpLimit(jump-tt/2, 0, q.Power, quarter, q.Power/2)
		default:
			v = speedDownLimit(jump-tt*3/4, 0, q.Power/2, quarter, 0)
		}
		x, y = v*xSign, v*ySign
	case 1:
		var v int32
		switch {
		case jump < tt/4:
			v = speedDownLimit(jump, 0, 0, quarter, q.Power/2)
		case jump < tt/2:
			v = speedUpLimit(jump-tt/4, 0, q.Power/2, quarter, 0)
		case jump < tt*3/4:
			v = speedDownLimit(jump-tt/2, 0, 0, quarter, -q.Power/2)
		default:
			v = speedUpLimit(jump-tt*3/4, 0, -q.Power/2, quarter, 0)
		}
		x, y = v*xSign, v*ySign
	case 2:
		power := min(max(q.Power, 0), 255)
		maxScale := int32(256 * scaleUnit / max(1, 256-power))
		halfScale := (maxScale-scaleUnit)/2 + scaleUnit
		switch {
		case jump < tt/4:
			scale = speedUpLimit(jump, 0, scaleUnit, quarter, halfScale)
		case jump < tt/2:
			scale = speedDownLimit(jump-tt/4, 0, halfScale, quarter, maxScale)
		case jump < tt*3/4:
			scale = speedUpLimit(jump-tt/2, 0, maxScale, quarter, halfScale)
		default:
			scale = speedDownLimit(jump-tt*3/4, 0, halfScale, quarter, scaleUnit)
		}
	}
	loopForever := q.Cnt == 0 && q.EndCnt == 0
	if !loopForever && q.CurTime >= tt*q.Cnt {
		fade := linearLimit(q.CurTime, tt*q.Cnt, 1.0, tt*(q.Cnt+q.EndCnt), 0.0)
		x = int32(float64(x) * fade)
		y = int32(float64(y) * fade)
		scale = int32(float64(scale-scaleUnit)*fade + scaleUnit)
		rotate = int32(float64(rotate) * fade)
	}
	if q.Ending && q.EndTotal > 0 {
		fade := linearLimit(q.EndCur, 0, 1.0, q.EndTotal, 0.0)
		x = int32(float64(x) * fade)
		y = int32(float64(y) * fade)
		scale = int32(float64(scale-scaleUnit)*fade + scaleUnit)
		rotate = int32(float64(rotate) * fade)
	}
	return quakeTransform{
		x: x, y: y, scale: float64(scale) / scaleUnit,
		rotateDeg: float64(rotate) / 1000.0,
		centerX:   q.CenterX, centerY: q.CenterY,
	}
}

// applyQuake 把震屏变换应用到仿射：平移直接加，缩放/旋转绕"图片中心+
// quake center"枢轴（Rust sprite.pivot += center 后 scale/rotate 绕 pivot）。
// 屏幕点变换 p' = P + S·R·(p−P)，故 L' = S·R·L，t' = P + S·R·(t−P)，
// 其中 P 是枢轴的屏幕坐标（用未变换的 aff 求出）。
func applyQuake(aff *affine, tr quakeTransform, pivotLocalX, pivotLocalY float64) {
	aff.tx += float64(tr.x)
	aff.ty += float64(tr.y)
	if tr.scale == 1 && tr.rotateDeg == 0 {
		return
	}
	px := aff.ax*pivotLocalX + aff.bx*pivotLocalY + aff.tx
	py := aff.ay*pivotLocalX + aff.by*pivotLocalY + aff.ty
	cos, sin := math.Cos(tr.rotateDeg*math.Pi/180), math.Sin(tr.rotateDeg*math.Pi/180)
	s := tr.scale
	ax, ay := aff.ax, aff.ay
	bx, by := aff.bx, aff.by
	aff.ax = s * (cos*ax - sin*ay)
	aff.ay = s * (sin*ax + cos*ay)
	aff.bx = s * (cos*bx - sin*by)
	aff.by = s * (sin*bx + cos*by)
	dx, dy := aff.tx-px, aff.ty-py
	aff.tx = px + s*(cos*dx-sin*dy)
	aff.ty = py + s*(sin*dx+cos*dy)
}

// sorterInRange 复刻 Rust in_sorter_range：(order,layer) 是有符号字典序元组，
// begin>end 时交换成区间。不能用 order<<32|layer 的打包键比较：layer 被当成
// 无符号数后负层大于正层，默认范围 (0,MinInt32)..(0,MaxInt32) 反而漏掉普通
// sprite（layer=0）。
func sorterInRange(order, layer, beginOrder, beginLayer, endOrder, endLayer int32) bool {
	if sorterLE(beginOrder, beginLayer, endOrder, endLayer) {
		return sorterLE(beginOrder, beginLayer, order, layer) &&
			sorterLE(order, layer, endOrder, endLayer)
	}
	return sorterLE(endOrder, endLayer, order, layer) &&
		sorterLE(order, layer, beginOrder, beginLayer)
}

func combineLerp(base, parent int32) int32 {
	p := min(max(parent, 0), 255)
	return 255 - (255-base)*(255-p)/255
}

func applyEffectParam(fx *spriteEffects, aff *affine, e *EffectParam) {
	aff.tx += float64(e.X)
	aff.ty += float64(e.Y)
	fx.compose(spriteEffects{
		mono: e.Mono, reverse: e.Reverse, bright: e.Bright, dark: e.Dark,
		colorRate: e.ColorRate, color: [3]int32{e.ColorR, e.ColorG, e.ColorB},
		colorAdd: [3]int32{e.ColorAddR, e.ColorAddG, e.ColorAddB},
	})
}

// compose combines a parent effect using Siglus's remaining-intensity rule.
// A silhouette's DARK=255 therefore reaches each facial layer in its subtree.
func (fx *spriteEffects) compose(parent spriteEffects) {
	fx.mono = combineLerp(fx.mono, parent.mono)
	fx.reverse = combineLerp(fx.reverse, parent.reverse)
	fx.bright = combineLerp(fx.bright, parent.bright)
	fx.dark = combineLerp(fx.dark, parent.dark)
	sr := fx.colorRate
	pr := clampByte(parent.colorRate)
	if sr+pr > 0 {
		denom := 255*255 - (255-sr)*(255-pr)
		parentRate := pr * 255 * 255 / max(1, denom)
		for i := range fx.color {
			fx.color[i] = (fx.color[i]*(255-parentRate) + clampByte(parent.color[i])*parentRate) / 255
		}
	}
	fx.colorRate = combineLerp(sr, pr)
	for i := range fx.colorAdd {
		fx.colorAdd[i] = clampByte(fx.colorAdd[i] + parent.colorAdd[i])
	}
}

func applyEffectList(fx *spriteEffects, aff *affine, order, layer int32, list []EffectParam) {
	for i := range list {
		e := &list[i]
		if !sorterInRange(order, layer, e.BeginOrder, e.BeginLayer, e.EndOrder, e.EndLayer) {
			continue
		}
		applyEffectParam(fx, aff, e)
	}
}

// applyQuakeList 应用一组震屏（范围按 order 的 lo..hi，Rust quake_order_
// affects_sprite 只看 order；枢轴 = 物件中心 + 本震屏的 center）。
func applyQuakeList(aff *affine, order int32, list []QuakeParam, pivotLocalX, pivotLocalY float64) {
	for i := range list {
		q := &list[i]
		if !q.Active {
			continue
		}
		lo, hi := q.BeginOrder, q.EndOrder
		if lo > hi {
			lo, hi = hi, lo
		}
		if order < lo || order > hi {
			continue
		}
		tr := quakeTransformOf(q)
		applyQuake(aff, tr, pivotLocalX+float64(tr.centerX), pivotLocalY+float64(tr.centerY))
	}
}

// --- 舞台自有效果（STAGE.EFFECT） ---

type stageEffectState struct {
	events     map[int32]*intEvent
	beginOrder int32
	beginLayer int32
	endOrder   int32
	endLayer   int32
	wipeCopy   int32
	wipeErase  int32
}

func newStageEffectState() *stageEffectState {
	e := &stageEffectState{events: make(map[int32]*intEvent, 8)}
	// Rust ScreenEffectState::default：范围 (0,MinInt32)..(0,MaxInt32)。
	// 只按 order 限定时，任意 layer 都应命中；缺省 0/0 会把范围缩成一个点。
	e.beginLayer, e.endLayer = math.MinInt32, math.MaxInt32
	return e
}

func (e *stageEffectState) reinit() {
	*e = *newStageEffectState()
}

func (e *stageEffectState) cloneForWipe() *stageEffectState {
	old := *e
	old.events = make(map[int32]*intEvent, len(e.events))
	for operation, event := range e.events {
		if event != nil {
			copyEvent := *event
			old.events[operation] = &copyEvent
		}
	}
	return &old
}

func (e *stageEffectState) event(canonical int32) *intEvent {
	if e.events == nil {
		e.events = make(map[int32]*intEvent, 8)
	}
	if ev, ok := e.events[canonical]; ok && ev != nil {
		return ev
	}
	ev := newIntEvent(0)
	e.events[canonical] = &ev
	return &ev
}

func (e *stageEffectState) eventReadonly(canonical int32) *intEvent {
	if e.events == nil {
		return nil
	}
	return e.events[canonical]
}

func (e *stageEffectState) param() EffectParam {
	get := func(op int32) int32 {
		if ev := e.eventReadonly(op); ev != nil {
			return ev.totalValue()
		}
		return 0
	}
	return EffectParam{
		X: get(vm.ELM_EFFECT_X), Y: get(vm.ELM_EFFECT_Y), Z: get(vm.ELM_EFFECT_Z),
		Mono: get(vm.ELM_EFFECT_MONO), Reverse: get(vm.ELM_EFFECT_REVERSE),
		Bright: get(vm.ELM_EFFECT_BRIGHT), Dark: get(vm.ELM_EFFECT_DARK),
		ColorR: get(vm.ELM_EFFECT_COLOR_R), ColorG: get(vm.ELM_EFFECT_COLOR_G), ColorB: get(vm.ELM_EFFECT_COLOR_B),
		ColorRate:  get(vm.ELM_EFFECT_COLOR_RATE),
		ColorAddR:  get(vm.ELM_EFFECT_COLOR_ADD_R),
		ColorAddG:  get(vm.ELM_EFFECT_COLOR_ADD_G),
		ColorAddB:  get(vm.ELM_EFFECT_COLOR_ADD_B),
		BeginOrder: e.beginOrder, BeginLayer: e.beginLayer,
		EndOrder: e.endOrder, EndLayer: e.endLayer,
	}
}

// effectCanonicalOp 把事件 op 与标量 op 归一（与 session/screen.go 同口径）。
func effectCanonicalOp(op int32) (int32, bool) {
	switch op {
	case vm.ELM_EFFECT_X, vm.ELM_EFFECT_X_EVE:
		return vm.ELM_EFFECT_X, true
	case vm.ELM_EFFECT_Y, vm.ELM_EFFECT_Y_EVE:
		return vm.ELM_EFFECT_Y, true
	case vm.ELM_EFFECT_Z, vm.ELM_EFFECT_Z_EVE:
		return vm.ELM_EFFECT_Z, true
	case vm.ELM_EFFECT_MONO, vm.ELM_EFFECT_MONO_EVE:
		return vm.ELM_EFFECT_MONO, true
	case vm.ELM_EFFECT_REVERSE, vm.ELM_EFFECT_REVERSE_EVE:
		return vm.ELM_EFFECT_REVERSE, true
	case vm.ELM_EFFECT_BRIGHT, vm.ELM_EFFECT_BRIGHT_EVE:
		return vm.ELM_EFFECT_BRIGHT, true
	case vm.ELM_EFFECT_DARK, vm.ELM_EFFECT_DARK_EVE:
		return vm.ELM_EFFECT_DARK, true
	case vm.ELM_EFFECT_COLOR_R, vm.ELM_EFFECT_COLOR_R_EVE:
		return vm.ELM_EFFECT_COLOR_R, true
	case vm.ELM_EFFECT_COLOR_G, vm.ELM_EFFECT_COLOR_G_EVE:
		return vm.ELM_EFFECT_COLOR_G, true
	case vm.ELM_EFFECT_COLOR_B, vm.ELM_EFFECT_COLOR_B_EVE:
		return vm.ELM_EFFECT_COLOR_B, true
	case vm.ELM_EFFECT_COLOR_RATE, vm.ELM_EFFECT_COLOR_RATE_EVE:
		return vm.ELM_EFFECT_COLOR_RATE, true
	case vm.ELM_EFFECT_COLOR_ADD_R, vm.ELM_EFFECT_COLOR_ADD_R_EVE:
		return vm.ELM_EFFECT_COLOR_ADD_R, true
	case vm.ELM_EFFECT_COLOR_ADD_G, vm.ELM_EFFECT_COLOR_ADD_G_EVE:
		return vm.ELM_EFFECT_COLOR_ADD_G, true
	case vm.ELM_EFFECT_COLOR_ADD_B, vm.ELM_EFFECT_COLOR_ADD_B_EVE:
		return vm.ELM_EFFECT_COLOR_ADD_B, true
	}
	return 0, false
}

func effectByteNormalize(op int32, v int32) int32 {
	switch op {
	case vm.ELM_EFFECT_MONO, vm.ELM_EFFECT_REVERSE, vm.ELM_EFFECT_BRIGHT, vm.ELM_EFFECT_DARK,
		vm.ELM_EFFECT_COLOR_R, vm.ELM_EFFECT_COLOR_G, vm.ELM_EFFECT_COLOR_B,
		vm.ELM_EFFECT_COLOR_RATE, vm.ELM_EFFECT_COLOR_ADD_R, vm.ELM_EFFECT_COLOR_ADD_G, vm.ELM_EFFECT_COLOR_ADD_B:
		return clampByte(v)
	}
	return v
}

func (r *Runtime) ensureStageEffects(stageIdx, n int) []*stageEffectState {
	list := r.stageEffects[stageIdx]
	for len(list) < n {
		list = append(list, nil)
	}
	for i := range list[:n] {
		if list[i] == nil {
			list[i] = newStageEffectState()
		}
	}
	r.stageEffects[stageIdx] = list
	return list
}

func (r *Runtime) dispatchStageEffectList(stageIdx int, op int32, args []vm.Value) (vm.Value, bool) {
	switch op {
	case vm.ELM_EFFECTLIST_RESIZE:
		n := min(maxObjects, max(0, int(intArg(args, 0))))
		list := r.ensureStageEffects(stageIdx, n)
		clear(list[n:])
		r.stageEffects[stageIdx] = list[:n]
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_EFFECTLIST_GET_SIZE:
		return vm.IntValue(int64(len(r.stageEffects[stageIdx]))), true
	}
	return vm.Value{}, false
}

func (r *Runtime) dispatchStageEffectItem(stageIdx int32, idx int32, op int32, tail []int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool) {
	if idx < 0 || idx >= maxObjects {
		return objectDefault(meta.RetForm), true
	}
	list := r.ensureStageEffects(int(stageIdx), int(idx)+1)
	effect := list[idx]
	if op == vm.ELM_EFFECT_INIT {
		effect.reinit()
		r.revision++
		return vm.IntValue(0), true
	}
	if canonical, ok := effectCanonicalOp(op); ok {
		ev := effect.event(canonical)
		if len(tail) > 0 {
			return r.dispatchStageEffectEventTail(stageIdx, idx, canonical, ev, tail, meta, args)
		}
		if meta.AlID == 1 {
			v := effectByteNormalize(canonical, intArg(args, 0))
			ev.setValue(v)
			ev.curValue = v
			r.revision++
			return vm.IntValue(0), true
		}
		if meta.AlID == 0 {
			return vm.IntValue(int64(ev.totalValue())), true
		}
		return vm.IntValue(0), true
	}
	// 标量属性（begin/end/wipe）。
	var slot *int32
	switch op {
	case vm.ELM_EFFECT_WIPE_COPY:
		slot = &effect.wipeCopy
	case vm.ELM_EFFECT_WIPE_ERASE:
		slot = &effect.wipeErase
	case vm.ELM_EFFECT_BEGIN_ORDER:
		slot = &effect.beginOrder
	case vm.ELM_EFFECT_BEGIN_LAYER:
		slot = &effect.beginLayer
	case vm.ELM_EFFECT_END_ORDER:
		slot = &effect.endOrder
	case vm.ELM_EFFECT_END_LAYER:
		slot = &effect.endLayer
	}
	if slot != nil {
		if meta.AlID == 1 {
			v := intArg(args, 0)
			if op == vm.ELM_EFFECT_WIPE_COPY || op == vm.ELM_EFFECT_WIPE_ERASE {
				v = int32(boolToInt(v != 0))
			}
			if *slot != v {
				*slot = v
				r.revision++
			}
			return vm.IntValue(0), true
		}
		return vm.IntValue(int64(*slot)), true
	}
	return vm.Value{}, false
}

// dispatchStageEffectEventTail 处理 *_EVE 的事件尾（tail[0] 是子操作码）。
// WAIT/WAIT_KEY 按 Rust wait_stage_effect 口径登记舞台等待：会话收到
// StageWaitRequest 后阻塞 VM，并每帧用 StageWaitActive 轮询同一个
// Runtime；WAIT_KEY 的 DECIDE down-up 走 FinishStageWait。
func (r *Runtime) dispatchStageEffectEventTail(stageIdx, idx, canonical int32, ev *intEvent, tail []int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool) {
	switch tail[0] {
	case 0, 7: // SET / SET_REAL
		for _, a := range args {
			if a.Kind == vm.VNamed && a.Name == 0 {
				if n, ok := a.AsI64(); ok {
					ev.setValue(int32(n))
					ev.curValue = int32(n)
				}
			}
		}
		if len(args) >= 4 {
			real := int32(0)
			if tail[0] == 7 {
				real = 1
			}
			ev.setEvent(intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3), real)
		}
		r.revision++
		return vm.IntValue(0), true
	case 1, 8: // LOOP / LOOP_REAL
		if len(args) >= 5 {
			real := int32(0)
			if tail[0] == 8 {
				real = 1
			}
			ev.loopEvent(intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3), intArg(args, 4), real)
		}
		r.revision++
		return vm.IntValue(0), true
	case 2, 9: // TURN / TURN_REAL
		if len(args) >= 5 {
			real := int32(0)
			if tail[0] == 9 {
				real = 1
			}
			ev.loopEvent(intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3), intArg(args, 4), real)
			ev.loopType = 2
		}
		r.revision++
		return vm.IntValue(0), true
	case 3: // END
		ev.endEvent()
		r.revision++
		return vm.IntValue(0), true
	case 5: // CHECK
		return vm.IntValue(boolToInt(ev.checkEvent())), true
	case 4, 10: // WAIT / WAIT_KEY
		keySkip := tail[0] == 10
		r.emitStageWait(StageWaitRequest{
			Kind: StageWaitEffect, Stage: stageIdx, Index: idx, Op: canonical,
			KeySkip: keySkip, Returns: keySkip,
		})
		return vm.IntValue(0), true
	}
	return vm.Value{}, false
}

// stageEffectParams 把某 stage 的自有效果转成参数帧（collect 时用）。
func (r *Runtime) stageEffectParams(stageIdx int) []EffectParam {
	list := r.stageEffects[stageIdx]
	if len(list) == 0 {
		return nil
	}
	out := make([]EffectParam, 0, len(list))
	for _, e := range list {
		if e == nil {
			continue
		}
		p := e.param()
		if p.used() {
			out = append(out, p)
		}
	}
	return out
}

func (r *Runtime) stageQuakeParams(stageIdx int) []QuakeParam {
	list := r.quakes[stageIdx]
	if len(list) == 0 {
		return nil
	}
	out := make([]QuakeParam, 0, len(list))
	for _, q := range list {
		if q == nil {
			continue
		}
		out = append(out, quakeStateToParam(q))
	}
	return out
}

func quakeStateToParam(q *quakeState) QuakeParam {
	return QuakeParam{
		QuakeType: q.qtype, Vec: q.vec, Power: q.power,
		CurTime: q.curTime, TotalTime: q.timeMS,
		Ending: q.ending, EndCur: q.endCur, EndTotal: q.endTotal,
		Cnt: q.cnt, EndCnt: q.endCnt,
		CenterX: q.centerX, CenterY: q.centerY,
		BeginOrder: q.beginOrder, BeginLayer: q.beginLayer,
		EndOrder: q.endOrder, EndLayer: q.endLayer,
		Active: q.active && q.qtype >= 0 && q.timeMS > 0,
	}
}
