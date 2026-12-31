// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"math"
	"strings"
)

// Siglus E-mote loopControl / mirrorControl 运行时。
//
// 参考 vendor/eluna_rs/src/runtime.rs：
//   LoopControl / LoopTransition / LoopControlState
//   MirrorControl / EmoteRuntimePipeline.mirror_enabled（metadata.mirror，+390）
//   parse_loop_controls / parse_loop_transition / parse_mirror_control
//   init_loop_states / evaluate_loop_control / loop_control_overwrites_variable
//   variable_is_mirrored / active_mirror_state（运行时 +389 XOR metadata +390）
//   evaluate_mirror_control / apply_post_control_variable_passes
//
// 只在 NewSiglusPlayer 路径启用；YU-RIS 的 NewPlayer 不解析这两类 metadata，
// 字段保持零值（mirrorControl 为 nil、mirrorMetadata/runtimeMirror 为 false），
// Mirror 经 XOR 判定恒为关闭，行为完全不变。
//
// 语义要点（与参考一致）：
//   - LoopControl 按自身 elapsed 逐项推进 transitionList（保留残差，不由全局
//     时间推导），值以当前项的 start/end 线性插值直接覆盖 var_loop；它在
//     Difference 叠加之后生效，同名变量不再叠加差值。
//   - Mirror 只作用于 effective（已求值引用图），从不改逻辑变量 p.vars；
//     且在物理 solver 输出覆盖之前执行（Mirror → Clamp → Physics），与参考
//     sub_10276500 的尾随顺序一致。
//   - 仅 mirrorControl 的 pattern 列表本身永不开启镜像：必须有 active mirror
//     （metadata.mirror XOR 运行时/用户开关）才按子串匹配取反。

type loopControl struct {
	label       string
	enabled     bool
	varLoop     string
	transitions []loopTransition
}

type loopTransition struct {
	start, end, durationTicks float64
}

// loopControlState 对应 LoopControlState；value/valid 是最近一次求值结果，
// 供 refreshVariables 写入 effective（构造时以 0 步长求值播种，与参考构造器
// 的 evaluate_runtime_pipeline(0) 一致）。
type loopControlState struct {
	index        int
	elapsedTicks float64
	value        float64
	valid        bool
}

// mirrorControlDef 对应 MirrorControl（variableMatchList 子串 pattern 列表）。
type mirrorControlDef struct {
	patterns []string
}

func parseLoopControls(meta psbObject) []loopControl {
	var out []loopControl
	for _, raw := range values(meta["loopControl"]) {
		c := object(raw)
		control := loopControl{
			label:   text(c["label"]),
			enabled: tag(c["enabled"], 1) != 0,
			varLoop: text(c["var_loop"]),
		}
		for _, rawTransition := range values(c["transitionList"]) {
			if transition, ok := parseLoopTransition(rawTransition); ok {
				control.transitions = append(control.transitions, transition)
			}
		}
		out = append(out, control)
	}
	return out
}

// parseLoopTransition 对应 parse_loop_transition：列表形式 [start,end,duration]
// 或对象形式 {start,end,duration|duration_ticks}，duration 钳为非负。
func parseLoopTransition(v any) (loopTransition, bool) {
	if items := values(v); items != nil {
		if len(items) < 3 || items[0] == nil || items[1] == nil || items[2] == nil {
			return loopTransition{}, false
		}
		return loopTransition{
			start:         number(items[0], 0),
			end:           number(items[1], 0),
			durationTicks: math.Max(0, number(items[2], 0)),
		}, true
	}
	c := object(v)
	if c["start"] == nil || c["end"] == nil {
		return loopTransition{}, false
	}
	duration, ok := c["duration"]
	if !ok || duration == nil {
		duration, ok = c["duration_ticks"]
		if !ok || duration == nil {
			return loopTransition{}, false
		}
	}
	return loopTransition{
		start:         number(c["start"], 0),
		end:           number(c["end"], 0),
		durationTicks: math.Max(0, number(duration, 0)),
	}, true
}

func initLoopStates(controls []loopControl) []loopControlState {
	out := make([]loopControlState, len(controls))
	for i := range controls {
		evaluateLoopControl(&controls[i], &out[i], 0)
	}
	return out
}

// evaluateLoopControl 复刻 evaluate_loop_control（sub_101FF170）：elapsed 先累加
// 本步长，再逐项消费整段 duration（保留残差）；duration<=eps 的项直接跳过并
// 清零残差。求值结果写入 state.value，由调用方覆盖 effective[varLoop]。
func evaluateLoopControl(control *loopControl, state *loopControlState, deltaTicks float64) {
	if !control.enabled || control.varLoop == "" || len(control.transitions) == 0 {
		state.valid = false
		return
	}
	state.index %= len(control.transitions)
	state.elapsedTicks += deltaTicks
	for i := 0; i < len(control.transitions)+1; i++ {
		duration := control.transitions[state.index].durationTicks
		if duration > physicsEpsilonTicks && state.elapsedTicks < duration {
			break
		}
		if duration > physicsEpsilonTicks {
			state.elapsedTicks -= duration
		} else {
			state.elapsedTicks = 0
		}
		state.index = (state.index + 1) % len(control.transitions)
	}
	item := control.transitions[state.index]
	ratio := 1.0
	if math.Abs(item.durationTicks) > physicsEpsilonTicks {
		ratio = state.elapsedTicks / item.durationTicks
	}
	state.value = (1-ratio)*item.start + item.end*ratio
	state.valid = true
}

// loopControlOverwritesVariable 复刻 loop_control_overwrites_variable：启用的
// LoopControl 以 var_loop 为输出引用时，Difference 叠加必须跳过该变量。
func loopControlOverwritesVariable(controls []loopControl, name string) bool {
	for _, control := range controls {
		if control.enabled && control.varLoop != "" && control.varLoop == name {
			return true
		}
	}
	return false
}

func parseMirrorControl(meta psbObject) *mirrorControlDef {
	raw := meta["mirrorControl"]
	if raw == nil {
		return nil
	}
	c := object(raw)
	control := &mirrorControlDef{}
	for _, item := range values(c["variableMatchList"]) {
		if s, ok := item.(string); ok {
			control.patterns = append(control.patterns, s)
		}
	}
	return control
}

// activeMirrorState 复刻 sub_1026E290：active mirror（+388）是运行时/用户开关
// （+389）与 metadata.mirror（+390）的 XOR。
func activeMirrorState(runtimeMirror, metadataMirror bool) bool {
	return runtimeMirror != metadataMirror
}

// ActiveMirrorEnabled 返回当前 active mirror 状态（+388）。
func (p *Player) ActiveMirrorEnabled() bool {
	return activeMirrorState(p.runtimeMirror, p.mirrorMetadata)
}

// RuntimeMirrorEnabled 返回运行时/用户 mirror 开关（+389）。
func (p *Player) RuntimeMirrorEnabled() bool { return p.runtimeMirror }

// SetRuntimeMirrorEnabled 设置运行时/用户 mirror 开关（+389）；effective 在下一次
// refreshVariables 时按 XOR 结果重算，逻辑变量不受影响。
func (p *Player) SetRuntimeMirrorEnabled(enabled bool) {
	p.runtimeMirror = enabled
	p.dirty = true
}

// variableIsMirrored 复刻 sub_10271C20 的谓词：active mirror 关闭、或没有
// mirrorControl 时恒为 false；否则任一 pattern 为变量名的子串即命中。
func (p *Player) variableIsMirrored(name string) bool {
	if !p.ActiveMirrorEnabled() || p.mirrorControl == nil {
		return false
	}
	for _, pattern := range p.mirrorControl.patterns {
		if strings.Contains(name, pattern) {
			return true
		}
	}
	return false
}

// applyMirrorPass 复刻 evaluate_mirror_control：只对 effective 中的已求值引用
// 取反，绝不回写逻辑变量。调用点必须在控制器输出之后、Clamp 与物理输出覆盖
// 之前（apply_post_control_variable_passes 的 Mirror → Clamp 顺序）。
func (p *Player) applyMirrorPass() {
	for name, value := range p.effective {
		if p.variableIsMirrored(name) {
			p.effective[name] = -value
		}
	}
}

// applySiglusControllerOutputs 把 selector/transition/loop 的本帧状态写入
// effective。推进只发生在 evaluateSiglusControlStep（Advance 路径），本函数
// 不推进状态，因此 refreshVariables 可重复调用而不重复消费时间。
func (p *Player) applySiglusControllerOutputs() {
	for i := range p.selectorControls {
		if i < len(p.selectorStates) {
			p.effective[p.selectorControls[i].label] = float64(p.selectorStates[i].current)
		}
	}
	for i := range p.transitionControls {
		if i < len(p.transitionStates) {
			p.effective[p.transitionControls[i].label] = p.transitionStates[i].current
		}
	}
	for i := range p.loopControls {
		if i < len(p.loopStates) && p.loopStates[i].valid {
			p.effective[p.loopControls[i].varLoop] = p.loopStates[i].value
		}
	}
}
