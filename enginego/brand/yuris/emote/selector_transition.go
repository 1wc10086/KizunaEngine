// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import "math"

// Siglus E-mote selectorControl / transitionControl 运行时。
//
// 参考 vendor/eluna_rs/src/runtime.rs：
//   SelectorControl / SelectorOption / SelectorControlState / ActiveSelectorControl
//   TransitionControl / ScalarTransitionState
//   parse_selector_controls / parse_transition_controls
//   init_selector_states / init_transition_states
//   evaluate_selector_control / apply_selector_target / set_selector_target
//   evaluate_transition_control / advance_scalar_transition_state
//   set_scalar_transition_target / set_selector_option
//   set_control_variable 的 selector（类型 8）与 transition 路由分支
//
// 只在 NewSiglusPlayer 路径启用；YU-RIS 的 NewPlayer 不解析这两类 metadata，
// selectorLabels/transitionLabels 保持 nil，SetVariable 与时间线命令的路由
// 自然回落到原有行为。
//
// 语义要点（与参考一致）：
//   - 选择器命令开始时立即切换选项索引，选项的 on/off 目标以 command 的
//     duration * 归一化剩余距离 retarget 到关联的 EPTransitionControl，
//     选择器自身只按原 duration 计时（不插值索引）。
//   - 非 queuing 的 timed 选择器命令无条件取消当前计时与队列。
//   - EPTransitionControl::Set 的 shouldReplace 规则与 Mouth 共用同一 ActiveScalar
//     结构，但由本文件按 ScalarTransitionState 独立实现。
//   - 构造时 Select(0,0,0)：关联 transition 立即落到选项 0 的 on/off 值。

type selectorControl struct {
	label   string
	enabled bool
	options []selectorOption
}

type selectorOption struct {
	label             string
	offValue, onValue float64
}

type transitionControl struct {
	label   string
	enabled bool
}

type scalarTransitionCommand struct {
	target        float64
	durationTicks float64
	easing        float64
}

type scalarTransitionActive struct {
	start, target float64
	invDuration   float64
	easing        float64
	progress      float64
}

// scalarTransitionState 对应 ScalarTransitionState（EPTransitionControl 单通道）。
type scalarTransitionState struct {
	current float64
	active  *scalarTransitionActive
	queue   []scalarTransitionCommand
}

type selectorActive struct {
	invDuration float64
	progress    float64
}

// selectorControlState 对应 SelectorControlState。
type selectorControlState struct {
	current int
	active  *selectorActive
	queue   []scalarTransitionCommand
}

func parseSelectorControls(meta psbObject) []selectorControl {
	var out []selectorControl
	for _, raw := range values(meta["selectorControl"]) {
		c := object(raw)
		if tag(c["enabled"], 1) == 0 || c["label"] == nil {
			continue
		}
		control := selectorControl{label: text(c["label"]), enabled: true}
		for _, rawOption := range values(c["optionList"]) {
			o := object(rawOption)
			if o["label"] == nil || o["offValue"] == nil || o["onValue"] == nil {
				continue
			}
			control.options = append(control.options, selectorOption{
				label:    text(o["label"]),
				offValue: number(o["offValue"], 0),
				onValue:  number(o["onValue"], 0),
			})
		}
		out = append(out, control)
	}
	return out
}

func parseTransitionControls(meta psbObject) []transitionControl {
	var out []transitionControl
	for _, raw := range values(meta["transitionControl"]) {
		c := object(raw)
		if tag(c["enabled"], 1) == 0 || c["label"] == nil {
			continue
		}
		out = append(out, transitionControl{label: text(c["label"]), enabled: true})
	}
	return out
}

// initTransitionStates 对应 init_transition_states：EPTransitionControl 构造时
// current/start/target 全部零填充。
func initTransitionStates(controls []transitionControl) []scalarTransitionState {
	out := make([]scalarTransitionState, len(controls))
	return out
}

// initSelectorStates 对应 init_selector_states：每个选择器构造后立即
// Select(0, 0, 0)，把关联 transition 落到选项 0 的 on/off 值。
func initSelectorStates(controls []selectorControl, transitionControls []transitionControl, transitionStates []scalarTransitionState) []selectorControlState {
	out := make([]selectorControlState, len(controls))
	for i := range controls {
		applySelectorTarget(&controls[i], &out[i], 0, 0, 0, transitionControls, transitionStates)
	}
	return out
}

func transitionIndexByLabel(controls []transitionControl, label string) (int, bool) {
	for i, control := range controls {
		if control.enabled && control.label == label {
			return i, true
		}
	}
	return 0, false
}

// SetSelectorOption 复刻 set_selector_option：label 不存在或选项越界返回 false；
// 命中时以立即命令（duration 0）写入选项索引，关联 transition 同步跳到目标值。
func (p *Player) SetSelectorOption(label string, optionIndex int) bool {
	idx, ok := p.selectorLabels[label]
	if !ok || idx < 0 || idx >= len(p.selectorControls) {
		return false
	}
	if optionIndex < 0 || optionIndex >= len(p.selectorControls[idx].options) {
		return false
	}
	return p.SetVariable(label, float64(optionIndex), 0)
}

// routeSelectorTarget 把数值命令路由到 EPSelectorControl::Set。
func (p *Player) routeSelectorTarget(idx int, target, durationTicks, easing float64, queuing bool) {
	if idx < 0 || idx >= len(p.selectorControls) || idx >= len(p.selectorStates) {
		return
	}
	setSelectorTarget(&p.selectorControls[idx], &p.selectorStates[idx], target, durationTicks, easing, queuing, p.transitionControls, p.transitionStates)
}

// setScalarTransitionTarget 复刻 EPTransitionControl::Set（sub_10218860，
// 单通道实例）：queuing 时仅入队；非 queuing 时同目标且新时长不短于剩余
// 时长则忽略，否则替换当前命令。
func setScalarTransitionTarget(state *scalarTransitionState, target, durationTicks, easing float64, queuing bool) {
	if durationTicks > 0 && !math.IsNaN(durationTicks) {
		command := scalarTransitionCommand{target: target, durationTicks: durationTicks, easing: easing}
		if queuing {
			state.queue = append(state.queue, command)
			return
		}
		shouldReplace := true
		if active := state.active; active != nil {
			remaining := math.Inf(1)
			if math.Abs(active.invDuration) > physicsEpsilonTicks {
				remaining = (1 - active.progress) / active.invDuration
			}
			shouldReplace = active.target != target || durationTicks <= remaining
		}
		if shouldReplace {
			state.queue = nil
			state.active = nil
			state.queue = append(state.queue, command)
		}
		return
	}
	state.queue = nil
	state.active = nil
	state.current = target
}

// advanceScalarTransitionState 复刻 advance_scalar_transition_state：命令完成时
// 同一次 Step 内可连续启动队列中的下一条。
func advanceScalarTransitionState(state *scalarTransitionState, deltaTicks float64) {
	guard := len(state.queue) + 2
	for i := 0; i < guard; i++ {
		if state.active == nil {
			if len(state.queue) == 0 {
				break
			}
			command := state.queue[0]
			state.queue = state.queue[1:]
			if len(state.queue) == 0 {
				state.queue = nil
			}
			state.active = &scalarTransitionActive{
				start: state.current, target: command.target,
				invDuration: 1 / command.durationTicks, easing: command.easing, progress: 0,
			}
		}
		active := state.active
		active.progress += deltaTicks * active.invDuration
		if active.progress-1 >= -0.000099999997 {
			active.progress = 1
			state.current = active.target
			state.active = nil
			continue
		}
		state.current = active.start + (active.target-active.start)*nativeControlEasing(active.progress, active.easing)
		break
	}
}

// evaluateTransitionControl 推进 transition 并保留本帧值（由调用方写入 effective）。
func evaluateTransitionControl(control *transitionControl, state *scalarTransitionState, deltaTicks float64) {
	if !control.enabled {
		return
	}
	advanceScalarTransitionState(state, deltaTicks)
}

// setSelectorTarget 复刻 EPSelectorControl::Set（sub_1020EE10）：非 queuing 的
// timed 命令无条件取消当前计时与队列；duration<=0 立即应用目标。
func setSelectorTarget(control *selectorControl, state *selectorControlState, target, durationTicks, easing float64, queuing bool, transitionControls []transitionControl, transitionStates []scalarTransitionState) {
	if durationTicks > 0 && !math.IsNaN(durationTicks) {
		if !queuing {
			state.queue = nil
			state.active = nil
		}
		state.queue = append(state.queue, scalarTransitionCommand{target: target, durationTicks: durationTicks, easing: easing})
		return
	}
	state.queue = nil
	state.active = nil
	applySelectorTarget(control, state, target, 0, easing, transitionControls, transitionStates)
}

// applySelectorTarget 复刻 sub_1020D910：截断取整为选项索引；对每个能解析到
// EPTransitionControl 的 option，先以 Step(0) 推进其状态，再按归一化剩余
// on/off 距离缩放 duration 后 retarget（settled 且已在目标值时不重复下发）。
func applySelectorTarget(control *selectorControl, state *selectorControlState, target, durationTicks, easing float64, transitionControls []transitionControl, transitionStates []scalarTransitionState) {
	state.current = int(target)
	for optionIndex, option := range control.options {
		transitionIndex, ok := transitionIndexByLabel(transitionControls, option.label)
		if !ok || transitionIndex >= len(transitionStates) {
			continue
		}
		transition := &transitionStates[transitionIndex]
		advanceScalarTransitionState(transition, 0)
		targetValue := option.offValue
		if state.current == optionIndex {
			targetValue = option.onValue
		}
		normalizedDistance := math.Abs((transition.current - targetValue) / (option.onValue - option.offValue))
		isAnimating := transition.active != nil || len(transition.queue) != 0
		if isAnimating || math.Abs(transition.current-targetValue) >= physicsEpsilonTicks {
			setScalarTransitionTarget(transition, targetValue, durationTicks*normalizedDistance, easing, false)
		}
	}
}

// evaluateSelectorControl 复刻 EPSelectorControl::Step（sub_1020DB50）：不插值
// 索引；命令启动时立即切换选项并 retarget 关联 transition，自身按原 duration
// 计时，完成后同一次 Step 可继续启动下一条命令。
func evaluateSelectorControl(control *selectorControl, state *selectorControlState, deltaTicks float64, transitionControls []transitionControl, transitionStates []scalarTransitionState) {
	if !control.enabled {
		return
	}
	guard := len(state.queue) + 2
	for i := 0; i < guard; i++ {
		if state.active == nil {
			if len(state.queue) == 0 {
				break
			}
			command := state.queue[0]
			state.queue = state.queue[1:]
			if len(state.queue) == 0 {
				state.queue = nil
			}
			applySelectorTarget(control, state, command.target, command.durationTicks, command.easing, transitionControls, transitionStates)
			state.active = &selectorActive{invDuration: 1 / command.durationTicks, progress: 0}
		}
		active := state.active
		active.progress += deltaTicks * active.invDuration
		if active.progress-1 >= -0.000099999997 {
			active.progress = 1
			state.active = nil
			continue
		}
		break
	}
}

// cloneSelectorStates 深拷贝选择器状态（active 指针与队列切片独立）。
func cloneSelectorStates(in []selectorControlState) []selectorControlState {
	if len(in) == 0 {
		return nil
	}
	out := make([]selectorControlState, len(in))
	for i := range in {
		out[i] = in[i]
		if in[i].active != nil {
			a := *in[i].active
			out[i].active = &a
		}
		out[i].queue = append([]scalarTransitionCommand(nil), in[i].queue...)
	}
	return out
}

// cloneScalarTransitionStates 深拷贝 transition 状态（active 指针与队列切片独立）。
func cloneScalarTransitionStates(in []scalarTransitionState) []scalarTransitionState {
	if len(in) == 0 {
		return nil
	}
	out := make([]scalarTransitionState, len(in))
	for i := range in {
		out[i] = in[i]
		if in[i].active != nil {
			a := *in[i].active
			out[i].active = &a
		}
		out[i].queue = append([]scalarTransitionCommand(nil), in[i].queue...)
	}
	return out
}
