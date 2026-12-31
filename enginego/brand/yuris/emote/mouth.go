// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import "math"

// EPMouthControl（口型）：label 立即改整数口型帧，talkLabel 走带时长/缓动的
// 标量命令队列。参考 vendor/eluna_rs/src/runtime.rs：
//   MouthControl / MouthControlState / ActiveScalarControl / TimedControlCommand
//   parse_mouth_controls / init_mouth_states / evaluate_mouth_control
//   set_mouth_talk_target / set_control_variable 的 mouth 分支
//
// 仅在 Siglus 路径启用；YU-RIS 不解析 mouthControl，行为不变。

type mouthControl struct {
	label      string
	talkLabel  string
	enabled    bool
	beginFrame int
}

type mouthScalarCommand struct {
	target        float64
	durationTicks float64
	easing        float64
}

type mouthScalarState struct {
	start, target float64
	invDuration   float64
	easing        float64
	progress      float64
}

type mouthControlState struct {
	beginFrame int
	current    float64
	active     *mouthScalarState
	queue      []mouthScalarCommand
}

// SetFaceTalk applies Siglus's live mouth input without invalidating a static
// pose on every frame when the mouth is already at the same value.
func (p *Player) SetFaceTalk(value float64) {
	const name = "face_talk"
	if idx, ok := p.mouthLabels[name]; ok {
		if p.mouthStates[idx].beginFrame == int(value) {
			return
		}
	} else if idx, ok := p.mouthTalkLabels[name]; ok {
		state := &p.mouthStates[idx]
		if state.current == value && state.active == nil && len(state.queue) == 0 {
			return
		}
	} else if p.vars[name] == value {
		if _, transitioning := p.transitions[name]; !transitioning {
			return
		}
	}
	p.SetVariable(name, value, 0)
}

func parseMouthControls(meta psbObject) []mouthControl {
	var out []mouthControl
	for _, raw := range values(meta["mouthControl"]) {
		c := object(raw)
		if tag(c["enabled"], 1) == 0 || c["label"] == nil || c["talkLabel"] == nil || c["beginFrame"] == nil {
			continue
		}
		out = append(out, mouthControl{
			label:      text(c["label"]),
			talkLabel:  text(c["talkLabel"]),
			enabled:    true,
			beginFrame: tag(c["beginFrame"], 0),
		})
	}
	return out
}

func initMouthStates(controls []mouthControl) []mouthControlState {
	out := make([]mouthControlState, len(controls))
	for i, c := range controls {
		out[i] = mouthControlState{beginFrame: c.beginFrame}
	}
	return out
}

// setMouthTalkTarget 复刻 sub_10200C30。
func setMouthTalkTarget(state *mouthControlState, target, durationTicks, easing float64, queuing bool) {
	if durationTicks > 0 && !math.IsNaN(durationTicks) && !math.IsInf(durationTicks, 0) {
		command := mouthScalarCommand{target: target, durationTicks: durationTicks, easing: easing}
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

// evaluateMouthControl 复刻 evaluate_mouth_control：完成时同一次 Step 内可
// 连续启动队列中的下一条命令。
func evaluateMouthControl(control *mouthControl, state *mouthControlState, deltaTicks float64) {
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
			state.active = &mouthScalarState{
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

// cloneMouthStates 深拷贝活动命令与队列（切片独立）。
func cloneMouthStates(in []mouthControlState) []mouthControlState {
	if len(in) == 0 {
		return nil
	}
	out := make([]mouthControlState, len(in))
	for i := range in {
		out[i] = in[i]
		if in[i].active != nil {
			a := *in[i].active
			out[i].active = &a
		}
		out[i].queue = append([]mouthScalarCommand(nil), in[i].queue...)
	}
	return out
}
