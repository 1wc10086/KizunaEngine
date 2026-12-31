// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.SCREEN 表单（对应 Rust runtime/forms/screen.rs）。
//
// 一条链按 selector 分流：EFFECT（按下标的效果块，含子事件操作）、
// QUAKE（按下标的震屏块）、SHAKE（记下编号与起始时刻），其余标量/事件
// 选择子都落到 0 号效果块上。效果的标量属性与事件属性共用同一批
// IntEvent：标量 op 与 _EVE op 只差读法，内部按规范 op（ELM_EFFECT_*
// 的标量码）建键。QUAKE.WAIT 直接检查目标震屏块的运行状态。

import (
	"math"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

// shakeStep 是 Gameexe SHAKE.n 表的一步（x,y,timeMs）。
type shakeStep struct {
	x, y, timeMS int32
}

// loadShakeTemplates 解析 SHAKE.CNT 张步进表：每条 entry 的值是扁平有符号
// 十进制数序列，按三元组切分（尾部不完整三元组丢弃，Rust as_chunks 同序）。
func loadShakeTemplates(cfg *format.GameexeConfig) [][]shakeStep {
	cnt := 16
	if cfg == nil {
		return make([][]shakeStep, cnt)
	}
	if v, ok := cfg.GetI64("SHAKE.CNT"); ok && v >= 0 {
		cnt = int(min(v, 256))
	}
	out := make([][]shakeStep, cnt)
	for i := range out {
		e, ok := cfg.GetIndexedEntry("SHAKE", i)
		if !ok {
			continue
		}
		nums := parseSignedDecimals(e.Value)
		var steps []shakeStep
		for j := 0; j+2 < len(nums)+1 && j+2 <= len(nums)-1; j += 3 {
			steps = append(steps, shakeStep{
				x:      int32(clampI64(nums[j], math.MinInt32, math.MaxInt32)),
				y:      int32(clampI64(nums[j+1], math.MinInt32, math.MaxInt32)),
				timeMS: int32(clampI64(nums[j+2], 0, math.MaxInt32)),
			})
		}
		out[i] = steps
	}
	return out
}

func clampI64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// parseSignedDecimals 从文本里抽有符号十进制整数（Rust
// parse_signed_decimal_numbers：跳过分隔符读数）。
func parseSignedDecimals(s string) []int64 {
	var out []int64
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '-' || c == '+' || (c >= '0' && c <= '9') {
			j := i
			neg := false
			if s[j] == '-' || s[j] == '+' {
				neg = s[j] == '-'
				j++
			}
			var n int64
			digits := 0
			for ; j < len(s) && s[j] >= '0' && s[j] <= '9'; j++ {
				n = n*10 + int64(s[j]-'0')
				digits++
			}
			if digits > 0 {
				if neg {
					n = -n
				}
				out = append(out, n)
				i = j
				continue
			}
		}
		i++
	}
	return out
}

// tickShake drives the table on the game clock, including skip acceleration.
func (h *hostBridge) tickShake(now time.Time) {
	f := h.forms
	if f.shakeNo < 0 || h.s == nil || int(f.shakeNo) >= len(h.s.shakeTemplates) {
		return
	}
	last := formExtra(h, "shakeLast", func() *time.Time { return new(time.Time) })
	if last.IsZero() {
		*last = now
		return
	}
	if h.timeStop {
		// TIME_STOP 冻结抖动（Rust screen_forms.tick 在 !time_stop_flag 块内）；
		// 推进游标避免解冻补跳。
		*last = now
		return
	}
	real := now.Sub(*last).Milliseconds()
	if real > 0 {
		*last = last.Add(time.Duration(real) * time.Millisecond)
	}
	delta := h.screenGameDelta(real)
	f.shakeCurTime = int32(min(int64(f.shakeCurTime)+int64(delta), math.MaxInt32))
	steps := h.s.shakeTemplates[f.shakeNo]
	var total int64
	for _, step := range steps {
		if int64(f.shakeCurTime)-total < int64(step.timeMS) {
			f.shakeCurX, f.shakeCurY = step.x, step.y
			return
		}
		total += int64(max(step.timeMS, 0))
	}
	// 全部步进走完：抖动结束（Rust end()）。
	f.shakeNo = -1
	f.shakeCurTime, f.shakeCurX, f.shakeCurY = 0, 0, 0
}

func (h *hostBridge) screenGameDelta(realMS int64) int32 {
	gameMS := max(0, realMS)
	if h.scriptSkipping() {
		gameMS *= 32
	}
	return int32(min(gameMS, math.MaxInt32))
}

// syncFrameEffects 把 session 的 SCREEN 效果/震屏/抖动组装成帧参数下发
// 舞台（Rust collect_* 后由 apply_stage_render_effects 消费）。
func (h *hostBridge) syncFrameEffects() {
	if h.s == nil || h.s.stage == nil {
		return
	}
	var fx stage.FrameEffects
	for _, e := range h.forms.effects {
		if e == nil {
			continue
		}
		p := effectParamOf(e)
		if p.Used() {
			fx.ScreenEffects = append(fx.ScreenEffects, p)
		}
	}
	if !h.script.quakeStopFlag {
		for _, q := range h.forms.quakes {
			if q == nil || !quakeIsActive(q) {
				continue
			}
			fx.ScreenQuakes = append(fx.ScreenQuakes, stage.QuakeParam{
				QuakeType: q.quakeType, Vec: q.vec, Power: q.power,
				CurTime: q.curTime, TotalTime: q.totalTime,
				Ending: q.ending, EndCur: q.endCur, EndTotal: q.endTotal,
				Cnt: q.cnt, EndCnt: q.endCnt,
				CenterX: q.centerX, CenterY: q.centerY,
				BeginOrder: q.beginOrder, BeginLayer: q.beginLayer,
				EndOrder: q.endOrder, EndLayer: q.endLayer,
				Active: true,
			})
		}
	}
	if h.forms.shakeNo >= 0 {
		fx.ShakeX, fx.ShakeY = h.forms.shakeCurX, h.forms.shakeCurY
	}
	// Rust apply_stage_render_effects：SCREEN 效果/震屏只作用于普通全局舞台
	// 拥有的 sprite（apply_*_to_owner(normal_stage_form)）；EXCALL 独立舞台只
	// 吃自己的 STAGE.EFFECT/QUAKE。SHAKE 是最后的整帧平移，所有形态都应用。
	h.s.stage.SetFrameEffects(fx)
	if h.s.excall != nil {
		h.s.excall.SetFrameEffects(stage.FrameEffects{ShakeX: fx.ShakeX, ShakeY: fx.ShakeY})
	}
	// 遮罩表同步（MASK.CREATE 名 + X/Y 事件总和值；解析在舞台侧缓存）。
	if len(h.forms.masks) > 0 {
		specs := make([]stage.MaskSpec, 0, len(h.forms.masks))
		for i, m := range h.forms.masks {
			if m == nil || !m.hasName || m.name == "" {
				continue
			}
			specs = append(specs, stage.MaskSpec{
				No: int32(i), Name: m.name,
				X: m.xEv.totalValue(), Y: m.yEv.totalValue(),
			})
		}
		if h.s.stage != nil {
			h.s.stage.SetMasks(specs)
		}
		if h.s.excall != nil {
			h.s.excall.SetMasks(specs)
		}
	}
	// 雾状态同步（global_more.go）：名字/纹理、near/far、X 事件总和。
	// Rust 在 globals.tick_frame 里每帧推进 fog_global.frame()，这里在
	// 事件 tick 之后、舞台推进之前镜像同一份状态。
	h.syncFogToStage()
}

func effectParamOf(e *effectState) stage.EffectParam {
	get := func(op int32) int32 {
		if ev, ok := e.events[op]; ok && ev != nil {
			return ev.totalValue()
		}
		return 0
	}
	return stage.EffectParam{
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

// --- 效果块 ---------------------------------------------------------------

func (h *hostBridge) ensureEffectSize(n int) {
	for len(h.forms.effects) < n {
		h.forms.effects = append(h.forms.effects, newEffectState())
	}
	if len(h.forms.effects) > n {
		// Rust ensure_effect_len 会截断。被丢的表项对等待而言等同"不存在"
		// （wait.rs 查不到时视为结束）：先结束其事件，挂着的等待下一拍解除。
		for _, e := range h.forms.effects[n:] {
			if e == nil {
				continue
			}
			for _, ev := range e.events {
				if ev != nil {
					ev.endEvent()
				}
			}
		}
		h.forms.effects = h.forms.effects[:n]
	}
}

func (h *hostBridge) ensureEffect(idx int) *effectState {
	h.ensureEffectSize(idx + 1)
	return h.forms.effects[idx]
}

// effectCanonicalOp 把事件 op 及其标量对应物归一到同一个规范键。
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

// effectEvent 取（或新建并跟踪）规范键对应的 IntEvent。
func (h *hostBridge) effectEvent(effect *effectState, op int32) *intEventState {
	key, ok := effectCanonicalOp(op)
	if !ok {
		return nil
	}
	if effect.events == nil {
		effect.events = make(map[int32]*intEventState, 8)
	}
	if ev, ok := effect.events[key]; ok && ev != nil {
		return ev
	}
	ev := h.newTrackedEvent(0)
	effect.events[key] = ev
	return ev
}

// screenNormalizeScalar 把字节范围的属性（MONO/BRIGHT/色彩等）夹到 0..255。
func screenNormalizeScalar(op int32, value int32) int32 {
	switch op {
	case vm.ELM_EFFECT_MONO, vm.ELM_EFFECT_MONO_EVE,
		vm.ELM_EFFECT_REVERSE, vm.ELM_EFFECT_REVERSE_EVE,
		vm.ELM_EFFECT_BRIGHT, vm.ELM_EFFECT_BRIGHT_EVE,
		vm.ELM_EFFECT_DARK, vm.ELM_EFFECT_DARK_EVE,
		vm.ELM_EFFECT_COLOR_R, vm.ELM_EFFECT_COLOR_R_EVE,
		vm.ELM_EFFECT_COLOR_G, vm.ELM_EFFECT_COLOR_G_EVE,
		vm.ELM_EFFECT_COLOR_B, vm.ELM_EFFECT_COLOR_B_EVE,
		vm.ELM_EFFECT_COLOR_RATE, vm.ELM_EFFECT_COLOR_RATE_EVE,
		vm.ELM_EFFECT_COLOR_ADD_R, vm.ELM_EFFECT_COLOR_ADD_R_EVE,
		vm.ELM_EFFECT_COLOR_ADD_G, vm.ELM_EFFECT_COLOR_ADD_G_EVE,
		vm.ELM_EFFECT_COLOR_ADD_B, vm.ELM_EFFECT_COLOR_ADD_B_EVE:
		return min(max(value, 0), 255)
	}
	return value
}

func effectScalarSlot(effect *effectState, op int32) *int32 {
	switch op {
	case vm.ELM_EFFECT_WIPE_COPY:
		return &effect.wipeCopy
	case vm.ELM_EFFECT_WIPE_ERASE:
		return &effect.wipeErase
	case vm.ELM_EFFECT_BEGIN_ORDER:
		return &effect.beginOrder
	case vm.ELM_EFFECT_BEGIN_LAYER:
		return &effect.beginLayer
	case vm.ELM_EFFECT_END_ORDER:
		return &effect.endOrder
	case vm.ELM_EFFECT_END_LAYER:
		return &effect.endLayer
	}
	return nil
}

// getOrSetEffectScalar 处理效果块的标量属性（事件属性与普通标量各一支）。
func (h *hostBridge) getOrSetEffectScalar(effect *effectState, op int32, args []vm.Value, meta vm.CallMeta) bool {
	if ev := h.effectEvent(effect, op); ev != nil {
		switch meta.AlID {
		case 0:
			h.StackPush(vm.IntValue(int64(ev.totalValue())))
			return true
		case 1:
			value := screenNormalizeScalar(op, int32(intArg(args, 0)))
			ev.setValue(value)
			ev.frame()
			h.pushDefault(meta.RetForm)
			return true
		}
		return false
	}
	if slot := effectScalarSlot(effect, op); slot != nil {
		switch meta.AlID {
		case 0:
			h.StackPush(vm.IntValue(int64(*slot)))
			return true
		case 1:
			value := int32(intArg(args, 0))
			if op == vm.ELM_EFFECT_WIPE_COPY || op == vm.ELM_EFFECT_WIPE_ERASE {
				value = boolInt32(value != 0)
			}
			*slot = value
			h.pushDefault(meta.RetForm)
			return true
		}
		return false
	}
	return false
}

func boolInt32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// resetEffectState 原地重置效果块：事件对象在跟踪表里，只能逐个 reinit。
func resetEffectState(effect *effectState) {
	for _, ev := range effect.events {
		ev.reinit()
	}
	effect.beginOrder, effect.beginLayer = 0, math.MinInt32
	effect.endOrder, effect.endLayer = 0, math.MaxInt32
	effect.wipeCopy, effect.wipeErase = 0, 0
}

// runScreenIntEvent 在效果事件上执行子操作并产生与 Rust 一致的栈效果。
func (h *hostBridge) runScreenIntEvent(ev *intEventState, subOp int32, args []vm.Value, meta vm.CallMeta) bool {
	waitKey, isWait, ok := runIntEventOp(ev, subOp, args)
	if !ok {
		h.pushDefault(meta.RetForm)
		return true
	}
	if isWait {
		h.startEventWait(ev, waitKey, meta.RetForm != int64(vm.FM_VOID))
		return true
	}
	if subOp == vm.ELM_INTEVENT_CHECK {
		h.StackPush(vm.IntValue(boolInt64(ev.checkEvent())))
		return true
	}
	h.pushDefault(meta.RetForm)
	return true
}

// screenToEffectProp 把 SCREEN 标量选择子映射为 EFFECT 标量 op。
func screenToEffectProp(selector int32) (int32, bool) {
	switch selector {
	case vm.ELM_SCREEN_X:
		return vm.ELM_EFFECT_X, true
	case vm.ELM_SCREEN_Y:
		return vm.ELM_EFFECT_Y, true
	case vm.ELM_SCREEN_Z:
		return vm.ELM_EFFECT_Z, true
	case vm.ELM_SCREEN_MONO:
		return vm.ELM_EFFECT_MONO, true
	case vm.ELM_SCREEN_REVERSE:
		return vm.ELM_EFFECT_REVERSE, true
	case vm.ELM_SCREEN_BRIGHT:
		return vm.ELM_EFFECT_BRIGHT, true
	case vm.ELM_SCREEN_DARK:
		return vm.ELM_EFFECT_DARK, true
	case vm.ELM_SCREEN_COLOR_R:
		return vm.ELM_EFFECT_COLOR_R, true
	case vm.ELM_SCREEN_COLOR_G:
		return vm.ELM_EFFECT_COLOR_G, true
	case vm.ELM_SCREEN_COLOR_B:
		return vm.ELM_EFFECT_COLOR_B, true
	case vm.ELM_SCREEN_COLOR_RATE:
		return vm.ELM_EFFECT_COLOR_RATE, true
	case vm.ELM_SCREEN_COLOR_ADD_R:
		return vm.ELM_EFFECT_COLOR_ADD_R, true
	case vm.ELM_SCREEN_COLOR_ADD_G:
		return vm.ELM_EFFECT_COLOR_ADD_G, true
	case vm.ELM_SCREEN_COLOR_ADD_B:
		return vm.ELM_EFFECT_COLOR_ADD_B, true
	}
	return 0, false
}

// screenToEffectEvent 把 SCREEN 事件选择子映射为 EFFECT 事件 op。
func screenToEffectEvent(selector int32) (int32, bool) {
	switch selector {
	case vm.ELM_SCREEN_X_EVE:
		return vm.ELM_EFFECT_X_EVE, true
	case vm.ELM_SCREEN_Y_EVE:
		return vm.ELM_EFFECT_Y_EVE, true
	case vm.ELM_SCREEN_Z_EVE:
		return vm.ELM_EFFECT_Z_EVE, true
	case vm.ELM_SCREEN_MONO_EVE:
		return vm.ELM_EFFECT_MONO_EVE, true
	case vm.ELM_SCREEN_REVERSE_EVE:
		return vm.ELM_EFFECT_REVERSE_EVE, true
	case vm.ELM_SCREEN_BRIGHT_EVE:
		return vm.ELM_EFFECT_BRIGHT_EVE, true
	case vm.ELM_SCREEN_DARK_EVE:
		return vm.ELM_EFFECT_DARK_EVE, true
	case vm.ELM_SCREEN_COLOR_R_EVE:
		return vm.ELM_EFFECT_COLOR_R_EVE, true
	case vm.ELM_SCREEN_COLOR_G_EVE:
		return vm.ELM_EFFECT_COLOR_G_EVE, true
	case vm.ELM_SCREEN_COLOR_B_EVE:
		return vm.ELM_EFFECT_COLOR_B_EVE, true
	case vm.ELM_SCREEN_COLOR_RATE_EVE:
		return vm.ELM_EFFECT_COLOR_RATE_EVE, true
	case vm.ELM_SCREEN_COLOR_ADD_R_EVE:
		return vm.ELM_EFFECT_COLOR_ADD_R_EVE, true
	case vm.ELM_SCREEN_COLOR_ADD_G_EVE:
		return vm.ELM_EFFECT_COLOR_ADD_G_EVE, true
	case vm.ELM_SCREEN_COLOR_ADD_B_EVE:
		return vm.ELM_EFFECT_COLOR_ADD_B_EVE, true
	}
	return 0, false
}

// --- 震屏块 ---------------------------------------------------------------

func (h *hostBridge) ensureQuakeSize(n int) {
	for len(h.forms.quakes) < n {
		h.forms.quakes = append(h.forms.quakes, &quakeState{quakeType: -1})
	}
	if len(h.forms.quakes) > n {
		clear(h.forms.quakes[n:])
		h.forms.quakes = h.forms.quakes[:n]
	}
}

func quakeReset(q *quakeState) {
	*q = quakeState{quakeType: -1}
}

func quakeStartKind(q *quakeState, quakeType int32, timeMs int64, cnt, endCnt int32) {
	q.quakeType = quakeType
	q.curTime = 0
	q.totalTime = int32(min(max(timeMs, int64(math.MinInt32)), int64(math.MaxInt32)))
	q.cnt = cnt
	q.endCnt = endCnt
	q.ending = false
	q.endCur = 0
	q.endTotal = 0
	if q.totalTime <= 0 || quakeType < 0 || quakeType > 3 {
		quakeReset(q)
	}
}

func quakeEndMs(q *quakeState, timeMs int64) {
	ms := int32(min(max(timeMs, 0), int64(math.MaxInt32)))
	if ms == 0 {
		quakeReset(q)
		return
	}
	if q.quakeType < 0 {
		return
	}
	q.ending = true
	q.endCur = 0
	q.endTotal = ms
}

func quakeCheckValue(q *quakeState) int32 {
	if q.quakeType < 0 {
		return 0
	}
	if q.ending {
		return 2
	}
	return 1
}

func quakeIsActive(q *quakeState) bool {
	return q != nil && q.quakeType >= 0 && q.totalTime > 0
}

func tickQuakeState(q *quakeState, delta int32) {
	if !quakeIsActive(q) || delta <= 0 {
		return
	}
	d := int64(delta)
	q.curTime = int32(min(int64(q.curTime)+d, int64(math.MaxInt32)))
	if q.ending {
		q.endCur = int32(min(int64(q.endCur)+d, int64(math.MaxInt32)))
	}
	loopForever := q.cnt == 0 && q.endCnt == 0
	span := int64(q.totalTime) * (int64(q.cnt) + int64(q.endCnt))
	if (!loopForever && int64(q.curTime) >= span) || (q.ending && q.endCur >= q.endTotal) {
		quakeReset(q)
	}
}

// tickQuakes 按游戏时钟增量推进全部震屏块（由 tickFormEvents 调用）。
// TIME_STOP 冻结；SCRIPT.SET_QUAKE_STOP_FLAG 不冻结推进（siglus_rs 只在
// collect_screen_quakes 渲染收集时读该标志，ScreenFormState::tick 照常走）。
func (h *hostBridge) tickQuakes(now time.Time) {
	if h.timeStop {
		// TIME_STOP：只推进游标不推进状态，解冻后不补跳
		// （Rust screen_forms.tick 在 !time_stop_flag 块内）。
		if v, ok := h.forms.extra["quakeLast"]; ok {
			if tp, ok := v.(*time.Time); ok && tp != nil {
				*tp = now
			}
		}
		return
	}
	last := formExtra(h, "quakeLast", func() *time.Time { return new(time.Time) })
	if last.IsZero() {
		*last = now
		return
	}
	delta := now.Sub(*last).Milliseconds()
	*last = last.Add(time.Duration(delta) * time.Millisecond)
	if delta <= 0 {
		return
	}
	d := h.screenGameDelta(delta)
	for _, q := range h.forms.quakes {
		if q != nil {
			tickQuakeState(q, d)
		}
	}
}

type screenQuakeWait struct {
	index   int
	keySkip bool
}

func (h *hostBridge) startScreenQuakeWait(index int, keySkip bool) {
	if !quakeIsActive(h.forms.quakes[index]) {
		return
	}
	h.screenQuakeWait = screenQuakeWait{index: index, keySkip: keySkip}
	h.keyDownSeen = false
	h.waitKind = waitScreenQuake
	h.blockGen++
	h.RequestProcBoundary(vm.ProcTimeWait)
}

func (h *hostBridge) finishScreenQuakeWait(stop bool) {
	index := h.screenQuakeWait.index
	if stop && index < len(h.forms.quakes) && h.forms.quakes[index] != nil {
		quakeReset(h.forms.quakes[index])
	}
	h.screenQuakeWait = screenQuakeWait{}
	h.waitKind = waitNone
	h.blockGen++
	h.scriptNeedsPump = true
}

func (h *hostBridge) tickScreenQuakeWait() {
	if h.waitKind != waitScreenQuake {
		return
	}
	index := h.screenQuakeWait.index
	if index >= len(h.forms.quakes) || !quakeIsActive(h.forms.quakes[index]) {
		h.finishScreenQuakeWait(false)
	} else if h.scriptSkipping() {
		h.finishScreenQuakeWait(true)
	}
}

// quakeStartFlags 返回 (allRange, wait, keySkip, isStart)。
func quakeStartFlags(op int32) (bool, bool, bool, bool) {
	switch op {
	case vm.ELM_QUAKE_START:
		return false, false, false, true
	case vm.ELM_QUAKE_START_WAIT:
		return false, true, false, true
	case vm.ELM_QUAKE_START_WAIT_KEY:
		return false, true, true, true
	case vm.ELM_QUAKE_START_NOWAIT:
		return false, false, false, true
	case vm.ELM_QUAKE_START_ALL:
		return true, false, false, true
	case vm.ELM_QUAKE_START_ALL_WAIT:
		return true, true, false, true
	case vm.ELM_QUAKE_START_ALL_WAIT_KEY:
		return true, true, true, true
	case vm.ELM_QUAKE_START_ALL_NOWAIT:
		return true, false, false, true
	}
	return false, false, false, false
}

func lastListArg(args []vm.Value) []vm.Value {
	if len(args) == 0 {
		return nil
	}
	list, ok := args[len(args)-1].Unwrap().AsList()
	if !ok {
		return nil
	}
	return list
}

func listIntArg(list []vm.Value, index int) int64 {
	if index >= len(list) {
		return 0
	}
	n, _ := list[index].AsI64()
	return n
}

func (h *hostBridge) parseQuakeCommand(idx int, op int32, args []vm.Value) bool {
	q := h.forms.quakes[idx]
	if allRange, wait, keySkip, isStart := quakeStartFlags(op); isStart {
		quakeType := int32(intArg(args, 0))
		timeMs := int64(1000)
		if len(args) > 1 {
			timeMs = intArg(args, 1)
		}
		cnt := int32(intArg(args, 2))
		endCnt := int32(intArg(args, 3))
		if allRange {
			q.beginOrder = int32(math.MinInt32)
			if len(args) > 4 {
				q.beginOrder = int32(intArg(args, 4))
			}
			q.endOrder = math.MaxInt32
			if len(args) > 5 {
				q.endOrder = int32(intArg(args, 5))
			}
		} else {
			q.beginOrder = int32(intArg(args, 4))
			q.endOrder = int32(intArg(args, 5))
		}
		opt := lastListArg(args)
		q.power = int32(listIntArg(opt, 0))
		if quakeType == 2 {
			q.vec = 0
			q.centerX = int32(listIntArg(opt, 1))
			q.centerY = int32(listIntArg(opt, 2))
		} else {
			q.vec = int32(listIntArg(opt, 1))
			q.centerX, q.centerY = 0, 0
		}
		quakeStartKind(q, quakeType, timeMs, cnt, endCnt)
		if wait {
			h.startScreenQuakeWait(idx, keySkip)
		}
		h.StackPush(vm.IntValue(0))
		return true
	}

	switch op {
	case vm.ELM_QUAKE_END:
		quakeEndMs(q, intArg(args, 0))
		h.StackPush(vm.IntValue(0))
	case vm.ELM_QUAKE_CHECK:
		h.StackPush(vm.IntValue(int64(quakeCheckValue(q))))
	case vm.ELM_QUAKE_WAIT, vm.ELM_QUAKE_WAIT_KEY:
		h.startScreenQuakeWait(idx, op == vm.ELM_QUAKE_WAIT_KEY)
		h.StackPush(vm.IntValue(0))
	default:
		return false
	}
	return true
}

// --- 表单分派 ---------------------------------------------------------------

// screenCommand 处理 GLOBAL.SCREEN（chain[0]=ELM_GLOBAL_SCREEN）。
func (h *hostBridge) screenCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		return false
	}
	if len(chain) == 1 {
		if meta.RetForm != 0 {
			h.pushDefault(meta.RetForm)
		}
		return true
	}
	selector := chain[1]

	if selector == vm.ELM_SCREEN_EFFECT {
		if len(chain) == 3 {
			switch chain[2] {
			case vm.ELM_EFFECTLIST_RESIZE:
				h.ensureEffectSize(int(max(intArg(args, 0), 0)))
				h.StackPush(vm.IntValue(0))
				return true
			case vm.ELM_EFFECTLIST_GET_SIZE:
				h.StackPush(vm.IntValue(int64(len(h.forms.effects))))
				return true
			}
			return false
		}
		if len(chain) < 4 || chain[2] != vm.ElmArray {
			return false
		}
		idx := int(max(int64(chain[3]), 0))
		effect := h.ensureEffect(idx)
		if len(chain) == 4 {
			if meta.RetForm != 0 {
				h.pushDefault(meta.RetForm)
			}
			return true
		}
		op := chain[4]
		if op == vm.ELM_EFFECT_INIT && len(args) == 0 && meta.RetForm == 0 {
			resetEffectState(effect)
			h.StackPush(vm.IntValue(0))
			return true
		}
		if len(chain) >= 6 {
			ev := h.effectEvent(effect, op)
			if ev == nil {
				return false
			}
			return h.runScreenIntEvent(ev, chain[5], args, meta)
		}
		return h.getOrSetEffectScalar(effect, op, args, meta)
	}

	if selector == vm.ELM_SCREEN_QUAKE {
		if len(chain) < 4 || chain[2] != vm.ElmArray {
			return false
		}
		idx := int(max(int64(chain[3]), 0))
		h.ensureQuakeSize(idx + 1)
		if len(chain) == 4 {
			if meta.RetForm != 0 {
				h.pushDefault(meta.RetForm)
			}
			return true
		}
		return h.parseQuakeCommand(idx, chain[4], args)
	}

	if selector == vm.ELM_SCREEN_SHAKE {
		if len(args) == 0 {
			return false
		}
		// 编号越界时 Rust start() 直接拒绝（状态不变），这里同样不启动。
		no := intArg(args, 0)
		if h.s != nil && no >= 0 && int(no) < len(h.s.shakeTemplates) {
			h.forms.shakeNo = no
			h.forms.shakeStart = time.Now()
			h.forms.shakeCurTime, h.forms.shakeCurX, h.forms.shakeCurY = 0, 0, 0
			if v, ok := h.forms.extra["shakeLast"]; ok {
				if tp, ok := v.(*time.Time); ok && tp != nil {
					*tp = time.Now()
				}
			}
		}
		h.StackPush(vm.IntValue(0))
		return true
	}

	if effectOp, ok := screenToEffectProp(selector); ok {
		return h.getOrSetEffectScalar(h.ensureEffect(0), effectOp, args, meta)
	}
	if effectOp, ok := screenToEffectEvent(selector); ok {
		if len(chain) != 3 {
			return false
		}
		ev := h.effectEvent(h.ensureEffect(0), effectOp)
		if ev == nil {
			return false
		}
		return h.runScreenIntEvent(ev, chain[2], args, meta)
	}
	return false
}
