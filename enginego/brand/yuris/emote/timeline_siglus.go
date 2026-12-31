// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import "math"

// Siglus 时间推进：逐变量命令流（不是无状态插值曲线）。
//
// 参考 vendor/eluna_rs/src/runtime.rs：
//   TimelinePlayMode / ActiveTimelineState / EmoteTimelineFrame
//   play_timeline / stop_timeline / seek_active_timeline
//   advance_active_timeline_to / progress_active_timelines
//   issue_timeline_frame_command / set_difference_timeline_target
//   progress_difference_timeline_targets_for / advance_timeline_blend
//   set_timeline_blend_transition / progress_ticks_internal
//
// 与 YU-RIS 的 stateless 采样路径分离：p.siglus 为真时才使用本文件，
// NewPlayer 行为保持不变。命令在跨越帧边界时发出，duration 取
// next.time - command_time - 1；difference 轨写入独立目标并按 blend 叠加。

type timelinePlayMode struct {
	flags   uint32
	looping bool
}

func (m timelinePlayMode) isParallel() bool   { return m.flags&(1<<0) != 0 }
func (m timelinePlayMode) isDifference() bool { return m.flags&(1<<1) != 0 }

type siglusTimelineState struct {
	mode        timelinePlayMode
	elapsed     float64
	cursors     []int // 每个变量一个游标；-1 = 尚未越过任何帧
	blend       float64
	blendTarget *variableTween
	blendQueue  []variableTween
	// stop_when_blend_idle：blend 过渡空闲时擦除该时间线。
	stopWhenBlendIdle bool
}

func (p *Player) initSiglusTimelineRuntime() {
	p.siglusRuns = make(map[string]*siglusTimelineState)
	p.siglusDiff = make(map[string]map[string]*variableTween)
}

func (p *Player) clearSiglusRuns() {
	p.siglusRuns = make(map[string]*siglusTimelineState)
	p.siglusDiff = make(map[string]map[string]*variableTween)
}

// playSiglusTimeline 复刻 MEmotePlayer::PlayTimeline：bit0 非并行时先停掉
// 其它主时间线；随后重建运行时并 seek 到 0。
func (p *Player) playSiglusTimeline(name string, flags int32) bool {
	t := p.timelines[name]
	if t == nil {
		return false
	}
	mode := timelinePlayMode{flags: uint32(flags)}
	if !mode.isParallel() {
		p.clearSiglusRuns()
	}
	state := &siglusTimelineState{mode: mode, blend: 1, cursors: make([]int, len(t.tracks))}
	for i := range state.cursors {
		state.cursors[i] = -1
	}
	p.siglusRuns[name] = state
	delete(p.siglusDiff, name)
	p.seekSiglusTimeline(name, 0)
	p.dirty = true
	return true
}

// stopSiglusTimeline 复刻 stop_timeline：空名清空全部运行时状态。
func (p *Player) stopSiglusTimeline(name string) {
	if name == "" {
		p.clearSiglusRuns()
		return
	}
	delete(p.siglusRuns, name)
	delete(p.siglusDiff, name)
}

// seekSiglusTimeline 复刻 sub_1026A660：重建每个变量游标，并发出 target 时刻
// 之前最后一个非 hold 命令（duration 用剩余时长）。
func (p *Player) seekSiglusTimeline(name string, timeTicks float64) {
	t := p.timelines[name]
	if t == nil {
		return
	}
	state := p.siglusRuns[name]
	if state == nil {
		return
	}
	if len(state.cursors) != len(t.tracks) {
		state.cursors = make([]int, len(t.tracks))
		for i := range state.cursors {
			state.cursors[i] = -1
		}
	}
	target := math.Max(0, timeTicks)
	state.elapsed = target
	for vi := range t.tracks {
		tr := &t.tracks[vi]
		if len(tr.keys) == 0 {
			continue
		}
		cursor, latest := -1, -1
		for i := range tr.keys {
			if tr.keys[i].at > target {
				break
			}
			cursor = i
			if !tr.keys[i].hold {
				latest = i
			}
		}
		state.cursors[vi] = cursor
		if latest >= 0 {
			p.issueSiglusFrameCommand(name, tr, latest, target, state.mode)
		}
	}
}

// advanceSiglusTo 复刻 sub_1026B1F0：只在跨越帧边界时发命令。
func (p *Player) advanceSiglusTo(name string, target float64, inclusive bool) {
	t := p.timelines[name]
	if t == nil {
		return
	}
	state := p.siglusRuns[name]
	if state == nil {
		return
	}
	if len(state.cursors) != len(t.tracks) {
		state.cursors = make([]int, len(t.tracks))
		for i := range state.cursors {
			state.cursors[i] = -1
		}
	}
	for vi := range t.tracks {
		tr := &t.tracks[vi]
		if len(tr.keys) == 0 {
			continue
		}
		cursor := state.cursors[vi]
		for {
			next := 0
			if cursor >= 0 {
				next = cursor + 1
			}
			if next >= len(tr.keys) {
				break
			}
			nextTime := tr.keys[next].at
			crossed := target >= nextTime
			if !inclusive {
				crossed = target > nextTime
			}
			if !crossed {
				break
			}
			cursor = next
			p.issueSiglusFrameCommand(name, tr, cursor, target, state.mode)
		}
		state.cursors[vi] = cursor
	}
	state.elapsed = target
}

// issueSiglusFrameCommand 复刻 sub_1026A660/sub_1026B1F0：hold 帧只推进游标；
// duration = next.time - command_time - 1（无下一帧时为 0）。
func (p *Player) issueSiglusFrameCommand(timelineName string, tr *track, index int, commandTime float64, mode timelinePlayMode) {
	if index < 0 || index >= len(tr.keys) {
		return
	}
	key := tr.keys[index]
	if key.hold {
		return
	}
	duration := 0.0
	if index+1 < len(tr.keys) {
		duration = math.Max(0, tr.keys[index+1].at-commandTime-1)
	}
	if mode.isDifference() {
		p.setSiglusDiffTarget(timelineName, tr.name, key.value, duration, key.easing)
		return
	}
	p.setSiglusVariableTimed(tr.name, key.value, duration, key.easing)
}

// setSiglusVariableTimed 复刻 set_variable_timed_internal 的普通变量分支：
// 控制器变量（此处为 eye/eyebrow 图遍历）先行路由。
func (p *Player) setSiglusVariableTimed(name string, value, timeTicks, easing float64) {
	if name == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	// 与参考 set_control_variable 同序：mouth -> selector/transition -> eye/eyebrow。
	if idx, ok := p.mouthLabels[name]; ok {
		p.mouthStates[idx].beginFrame = int(value)
		return
	}
	if idx, ok := p.mouthTalkLabels[name]; ok {
		setMouthTalkTarget(&p.mouthStates[idx], value, timeTicks, easing, p.queuing)
		return
	}
	if idx, ok := p.selectorLabels[name]; ok {
		p.routeSelectorTarget(idx, value, timeTicks, easing, p.queuing)
		return
	}
	if idx, ok := p.transitionLabels[name]; ok {
		if idx >= 0 && idx < len(p.transitionStates) {
			setScalarTransitionTarget(&p.transitionStates[idx], value, timeTicks, easing, p.queuing)
		}
		return
	}
	if idx, ok := p.eyeLabels[name]; ok {
		setGraphControlTarget(&p.eyeStates[idx].graph, value, timeTicks, easing, p.queuing)
		return
	}
	if idx, ok := p.eyebrowLabels[name]; ok {
		setGraphControlTarget(&p.eyebrowStates[idx].graph, value, timeTicks, easing, p.queuing)
		return
	}
	if p.vars == nil {
		p.vars = make(map[string]float64)
	}
	if _, ok := p.vars[name]; !ok {
		p.vars[name] = 0
	}
	from := p.vars[name]
	if timeTicks <= 0 || math.IsNaN(timeTicks) || math.IsInf(timeTicks, 0) {
		p.vars[name] = value
		delete(p.transitions, name)
		return
	}
	p.transitions[name] = variableTween{from: from, to: value, duration: timeTicks, easing: easing}
}

// setSiglusDiffTarget 复刻 set_difference_timeline_target。
func (p *Player) setSiglusDiffTarget(timelineName, variableName string, value, timeTicks, easing float64) {
	if variableName == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	m := p.siglusDiff[timelineName]
	if m == nil {
		m = make(map[string]*variableTween)
		p.siglusDiff[timelineName] = m
	}
	tw := m[variableName]
	if tw == nil {
		tw = &variableTween{from: 0, to: 0}
		m[variableName] = tw
	}
	tw.from = tw.value()
	tw.to = value
	tw.elapsed = 0
	tw.duration = math.Max(0, timeTicks)
	tw.easing = easing
}

// progressSiglusDiffTargets 复刻 progress_difference_timeline_targets_for。
func (p *Player) progressSiglusDiffTargets(timelineName string, deltaTicks float64) {
	if math.IsNaN(deltaTicks) || math.IsInf(deltaTicks, 0) || deltaTicks <= 0 {
		return
	}
	m := p.siglusDiff[timelineName]
	if m == nil {
		return
	}
	for _, tw := range m {
		tw.elapsed += deltaTicks
		if tw.duration > 0 {
			tw.elapsed = math.Min(tw.elapsed, tw.duration)
		}
	}
}

// advanceSiglusTimelines 复刻 sub_10275350 + sub_10275810 的时间推进。
func (p *Player) advanceSiglusTimelines(deltaTicks float64) {
	if math.IsNaN(deltaTicks) || math.IsInf(deltaTicks, 0) || deltaTicks <= 0 {
		return
	}
	names := make([]string, 0, len(p.siglusRuns))
	for name := range p.siglusRuns {
		names = append(names, name)
	}
	finished := make([]string, 0, len(names))
	for _, name := range names {
		t := p.timelines[name]
		if t == nil {
			finished = append(finished, name)
			continue
		}
		state := p.siglusRuns[name]
		remaining := deltaTicks
		current := state.elapsed
		naturalFinished := false

		authoredLoop := t.begin >= 0 && t.end > t.begin
		compatLoop := !authoredLoop && state.mode.looping && t.last > 0
		loopBegin, loopEnd := 0.0, t.last
		if authoredLoop {
			loopBegin, loopEnd = t.begin, t.end
		}
		if authoredLoop || compatLoop {
			for remaining > 0 && loopEnd > loopBegin {
				toEnd := math.Max(0, loopEnd-current)
				if remaining < toEnd {
					current += remaining
					p.advanceSiglusTo(name, current, true)
					remaining = 0
				} else {
					// 先非包含地推进到 loopEnd，再 seek 回 loopBegin 消费残差。
					p.advanceSiglusTo(name, loopEnd, false)
					remaining -= toEnd
					current = loopBegin
					p.seekSiglusTimeline(name, loopBegin)
					if toEnd <= physicsEpsilonTicks && remaining > 0 {
						remaining = 0
					}
				}
			}
		} else {
			end := math.Max(0, t.last)
			target := math.Min(current+remaining, end)
			p.advanceSiglusTo(name, target, true)
			naturalFinished = target >= end-physicsEpsilonTicks
		}

		if state.mode.isDifference() {
			p.advanceSiglusBlend(state, deltaTicks)
			p.progressSiglusDiffTargets(name, deltaTicks)
		}
		stopOnIdle := state.stopWhenBlendIdle && state.blendTarget == nil && len(state.blendQueue) == 0
		if naturalFinished || stopOnIdle {
			finished = append(finished, name)
		}
	}
	for _, name := range finished {
		delete(p.siglusRuns, name)
		delete(p.siglusDiff, name)
	}
}

func (p *Player) advanceSiglusBlend(state *siglusTimelineState, deltaTicks float64) {
	if math.IsNaN(deltaTicks) || math.IsInf(deltaTicks, 0) || deltaTicks < 0 {
		return
	}
	for {
		if state.blendTarget == nil && !startNextSiglusBlend(state) {
			return
		}
		target := state.blendTarget
		target.elapsed += deltaTicks
		if target.duration > 0 {
			target.elapsed = math.Min(target.elapsed, target.duration)
		}
		t := 1.0
		if target.duration > 0 {
			t = math.Min(1, math.Max(0, target.elapsed/target.duration))
		}
		state.blend = target.from + (target.to-target.from)*nativeControlEasing(t, target.easing)
		if t < 1-1e-4 {
			return
		}
		state.blend = target.to
		state.blendTarget = nil
		if len(state.blendQueue) == 0 {
			return
		}
	}
}

func startNextSiglusBlend(state *siglusTimelineState) bool {
	if len(state.blendQueue) == 0 {
		state.blendTarget = nil
		return false
	}
	command := state.blendQueue[0]
	state.blendQueue = state.blendQueue[1:]
	if len(state.blendQueue) == 0 {
		state.blendQueue = nil
	}
	state.blendTarget = &variableTween{
		from:     state.blend,
		to:       command.to,
		duration: command.duration,
		easing:   command.easing,
	}
	return true
}

// setSiglusBlendRatio 复刻 set_timeline_blend_transition。
func (p *Player) setSiglusBlendRatio(name string, value, timeTicks, easing float64, stopWhenDone, queuing bool) {
	if name == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	state := p.siglusRuns[name]
	if state == nil {
		return
	}
	if timeTicks <= 0 || math.IsNaN(timeTicks) || math.IsInf(timeTicks, 0) {
		state.blendQueue = nil
		state.blendTarget = nil
		state.blend = value
	} else if queuing {
		state.blendQueue = append(state.blendQueue, variableTween{to: value, duration: math.Max(0, timeTicks), easing: easing})
	} else {
		if state.blendTarget != nil && state.blendTarget.to == value {
			remaining := math.Max(0, state.blendTarget.duration-state.blendTarget.elapsed)
			if timeTicks > remaining {
				return
			}
		}
		state.blendQueue = nil
		state.blendTarget = nil
		state.blendQueue = append(state.blendQueue, variableTween{to: value, duration: math.Max(0, timeTicks), easing: easing})
		startNextSiglusBlend(state)
	}
	state.stopWhenBlendIdle = stopWhenDone
	p.dirty = true
}

// applySiglusDiff 把 difference 轨的当前目标值按 blend 叠加到 effective。
func (p *Player) applySiglusDiff() {
	for timelineName, vars := range p.siglusDiff {
		blend := 0.0
		if run := p.siglusRuns[timelineName]; run != nil {
			blend = run.blend
		}
		if math.Abs(blend) <= physicsEpsilonTicks {
			continue
		}
		for name, tw := range vars {
			if _, ok := p.prePhysicsOutputs[name]; ok {
				continue
			}
			// LoopControl 在 Difference 之后覆盖 var_loop，差值不得再叠加
			//（参考 evaluated_variable_states 的 loop_control_overwrites 跳过）。
			if loopControlOverwritesVariable(p.loopControls, name) {
				continue
			}
			p.effective[name] += tw.value() * blend
		}
	}
}

// evaluateSiglusControls 复刻 sub_10268A30 的固定步长控制器循环（cap 1.1）。
func (p *Player) evaluateSiglusControls(deltaTicks float64) {
	if math.IsNaN(deltaTicks) || math.IsInf(deltaTicks, 0) {
		return
	}
	if deltaTicks > 0 {
		remaining := deltaTicks
		for remaining > 0 {
			step := math.Min(remaining, controlStepCapTicks)
			p.evaluateSiglusControlStep(step)
			remaining -= step
			if remaining <= physicsEpsilonTicks {
				break
			}
		}
		return
	}
	p.evaluateSiglusControlStep(0)
}

func (p *Player) evaluateSiglusControlStep(step float64) {
	for i := range p.eyeControls {
		evaluateEyeControl(&p.eyeControls[i], &p.eyeStates[i], step)
	}
	for i := range p.eyebrowControls {
		evaluateEyebrowControl(&p.eyebrowControls[i], &p.eyebrowStates[i], step)
	}
	for i := range p.mouthControls {
		evaluateMouthControl(&p.mouthControls[i], &p.mouthStates[i], step)
	}
	// sub_10268A30 固定步长顺序：Selector 先 retarget 关联 transition，
	// 随后 Transition 本步推进，Loop 覆盖输出，Wind 最后。
	for i := range p.selectorControls {
		if i < len(p.selectorStates) {
			evaluateSelectorControl(&p.selectorControls[i], &p.selectorStates[i], step, p.transitionControls, p.transitionStates)
		}
	}
	for i := range p.transitionControls {
		if i < len(p.transitionStates) {
			evaluateTransitionControl(&p.transitionControls[i], &p.transitionStates[i], step)
		}
	}
	for i := range p.loopControls {
		if i < len(p.loopStates) {
			evaluateLoopControl(&p.loopControls[i], &p.loopStates[i], step)
		}
	}
	if p.wind != nil && !p.paused {
		p.wind.step(step)
	}
}

// advanceSiglus 复刻 progress_ticks_internal(include_physics=true) 的顺序：
// 基础 motion clock → outer rot/force → 时间线命令 → 控制器/物理 → 变量 tween。
func (p *Player) advanceSiglus(deltaTicks float64) {
	m := p.model.motions[p.base]
	if (m.dynamic || p.model.hasModelLayers) && (m.last <= 0 || p.baseClock < m.last || m.loop >= 0 && m.loop < m.last) {
		p.baseClock = m.at(p.baseClock + deltaTicks)
		p.dirty = true
	}
	if p.model.hasParticleLayers {
		p.particles.advance(deltaTicks)
		p.dirty = true
	}
	p.progressOuterRot(deltaTicks)
	p.progressOuterForces(deltaTicks)
	p.advanceSiglusTimelines(deltaTicks)
	p.evaluateSiglusControls(deltaTicks)
	p.eyeAdvanced = p.frameSeq
	if p.physicsEnabled && deltaTicks > physicsEpsilonTicks {
		p.applySiglusVariablesOnly()
		p.capturePrePhysicsOutputs()
		p.sampleAnchors()
		p.evaluatePhysicsControls(deltaTicks)
	}
	p.progressTweens(deltaTicks)
}
