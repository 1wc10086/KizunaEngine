// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"image"
	"math"
	"math/rand"
)

// Siglus E-mote 物理运行时（bust/hair/parts 控制器 + 风 + 外力/外旋）。
//
// 参考 vendor/eluna_rs/src/runtime.rs：
//   BustPhysicsState / HairPhysicsState / WindState / Vector2TransitionState
//   parse_physics_controls / init_bust_states / init_hair_states
//   step_bust_physics(_once) / step_hair_physics(_once) / apply_pend_bend
//   progress_wind / set_vector2_transition_target / step_vector2_transition
//   physics_output_response / rotated_down / PHYSICS_* 常量
//
// 只在 NewSiglusPlayer 路径启用：YU-RIS 的 NewPlayer 不解析这些 metadata，
// 行为保持不变。物理输出写入 p.vars（可查询），并在 refreshVariables 中按
// 参考顺序（Mirror/Clamp 后再覆盖 solver 输出）回放。

const (
	// PHYSICS_MAX_SUBSTEP_TICKS：每个物理子步最多推进 1 tick。
	physicsMaxSubstepTicks = 1.0
	// PHYSICS_EPSILON_TICKS：与参考一致的正 tick 阈值（f32::EPSILON）。
	physicsEpsilonTicks = 1.1920929e-07
	// CONTROL_STEP_CAP_TICKS：sub_10268A30 每个控制器循环迭代 min(remaining, 1.1)。
	controlStepCapTicks = 1.1
	// PEND_BEND_POWER_STEP / PEND_BEND_TRIGGER_VALUE：摆锤弯曲振荡器参数。
	pendBendPowerStep    = 0.03125
	pendBendTriggerValue = 28.0
	physicsTAU           = 2 * math.Pi
)

type physicsControlKind int

const (
	physicsBust physicsControlKind = iota
	physicsHair
	physicsParts
)

// physicsControl 对应 PhysicsControlDefinition。fields 保留原始 control
// 对象（含 param 子表），字段读取遵循参考的 param 优先、顶层兜底顺序。
type physicsControl struct {
	kind      physicsControlKind
	label     string
	enabled   bool
	baseLayer string
	parameter string
	varLR     string
	varUD     string
	varLRM    string
	fields    psbObject
}

type bustPhysicsState struct {
	root, bob, vel [3]float64
	ofs            float64
	// group_first_tick 与 controller_first_tick 是两组独立的首帧标志。
	groupFirstTick      bool
	controllerFirstTick bool
	// root_delta 首帧捕获 root-anchor，之后 root.xy 跟随 anchor 移动。
	rootDelta [2]float64
	// last_anchor 保存未加 OuterForce 的 baseLayer 点，供下一帧插值。
	lastAnchor *[3]float64
}

type hairPhysicsState struct {
	bob [2][3]float64
	vel [2][3]float64
	ofs float64
	// first_tick 组更新标志；root_offset 是 root = target_baseLayer + root_offset。
	firstTick  bool
	rootOffset [3]float64
	lastAnchor *[3]float64
	bendPhase  float64
	bendPower  float64
}

type windPulse struct {
	active   bool
	position float64
	power    float64
}

type windState struct {
	start, goal           float64
	speed, powMin, powMax float64
	elapsedTicks          float64
	spawnAccumulator      float64
	signedSpeed           float64
	pulses                [128]windPulse
}

type vector2Command struct {
	target         [2]float64
	durationTicks  float64
	easingExponent float64
}

// vector2Transition 对应 Vector2TransitionState（outer force）。
type vector2Transition struct {
	current, start, target [2]float64
	active                 bool
	invDuration            float64
	easingExponent         float64
	progress               float64
	queue                  []vector2Command
}

func parsePhysicsControls(meta psbObject, key string, kind physicsControlKind) []physicsControl {
	var out []physicsControl
	for _, raw := range values(meta[key]) {
		c := object(raw)
		out = append(out, physicsControl{
			kind:      kind,
			label:     text(c["label"]),
			enabled:   tag(c["enabled"], 1) != 0,
			baseLayer: text(c["baseLayer"]),
			parameter: text(c["parameter"]),
			varLR:     text(c["var_lr"]),
			varUD:     text(c["var_ud"]),
			varLRM:    text(c["var_lrm"]),
			fields:    c,
		})
	}
	return out
}

// physicsField 复刻 physics_field_f32：param 子表优先，其次 control 顶层。
func physicsField(def *physicsControl, key string, fallback float64) float64 {
	if param := object(def.fields["param"]); param != nil {
		if v, ok := param[key]; ok {
			return number(v, fallback)
		}
	}
	if v, ok := def.fields[key]; ok {
		return number(v, fallback)
	}
	return fallback
}

func physicsFieldInt(def *physicsControl, key string, fallback int) int {
	if param := object(def.fields["param"]); param != nil {
		if v, ok := param[key]; ok {
			return tag(v, fallback)
		}
	}
	if v, ok := def.fields[key]; ok {
		return tag(v, fallback)
	}
	return fallback
}

// physicsFieldList2 复刻 physics_field_f32_list_2：param 的 [a,b] 非全零时
// 采用，否则回落到顶层字段；标量会展开成 [v,v]。
func physicsFieldList2(def *physicsControl, key string) [2]float64 {
	if param := object(def.fields["param"]); param != nil {
		if parsed := parseFloatList2(param[key]); parsed != [2]float64{0, 0} {
			return parsed
		}
	}
	return parseFloatList2(def.fields[key])
}

func parseFloatList2(v any) [2]float64 {
	if items := values(v); items != nil {
		if len(items) == 0 {
			return [2]float64{}
		}
		a := number(items[0], 0)
		b := a
		if len(items) >= 2 {
			b = number(items[1], a)
		}
		return [2]float64{a, b}
	}
	s := number(v, 0)
	return [2]float64{s, s}
}

// parseVec3Field 读取 {x,y,z}；缺项为 0。
func parseVec3Field(parent any, key string) [3]float64 {
	m := object(parent)
	if m == nil {
		return [3]float64{}
	}
	v := object(m[key])
	if v == nil {
		return [3]float64{}
	}
	return [3]float64{number(v["x"], 0), number(v["y"], 0), number(v["z"], 0)}
}

// cloneHairStates 深拷贝摆锤状态；lastAnchor 指向不可变值（每次整体替换），
// 浅拷贝指针即可。
func cloneHairStates(in []hairPhysicsState) []hairPhysicsState {
	if len(in) == 0 {
		return nil
	}
	out := make([]hairPhysicsState, len(in))
	copy(out, in)
	return out
}

func initBustStates(controls []physicsControl) []bustPhysicsState {
	var out []bustPhysicsState
	for i := range controls {
		def := &controls[i]
		if def.kind != physicsBust {
			continue
		}
		param := def.fields["param"]
		out = append(out, bustPhysicsState{
			root:                parseVec3Field(param, "op"),
			bob:                 parseVec3Field(param, "p"),
			vel:                 parseVec3Field(param, "pv"),
			ofs:                 number(object(param)["ofs"], 0),
			groupFirstTick:      true,
			controllerFirstTick: true,
		})
	}
	return out
}

func initHairStates(controls []physicsControl) []hairPhysicsState {
	var out []hairPhysicsState
	for i := range controls {
		def := &controls[i]
		if def.kind != physicsHair && def.kind != physicsParts {
			continue
		}
		lengths := physicsFieldList2(def, "length")
		param := def.fields["param"]
		root := parseVec3Field(param, "op")
		rest0 := [3]float64{root[0], root[1] + lengths[0], root[2]}
		rest1 := [3]float64{rest0[0], rest0[1] + lengths[1], rest0[2]}
		out = append(out, hairPhysicsState{
			bob:        [2][3]float64{vec3FieldOr(param, "p", rest0, 0), vec3FieldOr(param, "p", rest1, 1)},
			vel:        [2][3]float64{vec3FieldOr(param, "pv", [3]float64{}, 0), vec3FieldOr(param, "pv", [3]float64{}, 1)},
			ofs:        number(object(param)["ofs"], 0),
			firstTick:  true,
			rootOffset: root,
			bendPhase:  number(object(param)["bendR"], 0),
			bendPower:  number(object(param)["bendS"], 0),
		})
	}
	return out
}

// vec3FieldOr 读取 param[key] 列表的第 index 个 {x,y,z}，缺失时用 fallback。
func vec3FieldOr(param any, key string, fallback [3]float64, index int) [3]float64 {
	items := values(object(param)[key])
	if index >= len(items) {
		return fallback
	}
	v := object(items[index])
	if v == nil {
		return fallback
	}
	return [3]float64{number(v["x"], fallback[0]), number(v["y"], fallback[1]), number(v["z"], fallback[2])}
}

// --- 向量辅助（与 runtime.rs 同式） ---

func subVec3(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func addVec3(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func scaleVec3(a [3]float64, s float64) [3]float64 {
	return [3]float64{a[0] * s, a[1] * s, a[2] * s}
}
func dotVec3(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func vec3Len(a [3]float64) float64    { return math.Sqrt(dotVec3(a, a)) }
func lerpVec3(a, b [3]float64, t float64) [3]float64 {
	return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

// rotatedDown 复刻 rotated_down：全局力基 (0,1,0) 按 -angle 旋转。
func rotatedDown(angle float64) [3]float64 {
	c, s := math.Cos(-angle), math.Sin(-angle)
	return [3]float64{-s, c, 0}
}

// physicsOutputResponse 复刻 sub_1021A4F0：atan((1.15*v)*(PI/80))/(PI/80)。
func physicsOutputResponse(v float64) float64 {
	const k = math.Pi / 80
	return math.Atan((1.15*v)*k) / k
}

// --- 风 ---

// StartWind 复刻 sub_10279810 / start_wind：负速度交换端点并取正；退化请求
// 销毁当前风场；起点/目标/速度按玩家 scale 归一化。
func (p *Player) StartWind(start, goal, speed, powMin, powMax float64) {
	if math.IsNaN(start) || math.IsInf(start, 0) || math.IsNaN(goal) || math.IsInf(goal, 0) ||
		math.IsNaN(speed) || math.IsInf(speed, 0) || math.IsNaN(powMin) || math.IsInf(powMin, 0) ||
		math.IsNaN(powMax) || math.IsInf(powMax, 0) {
		return
	}
	if speed < 0 {
		start, goal = goal, start
		speed = -speed
	}
	if start == goal || speed == 0 || (powMin == 0 && powMax == 0) {
		p.wind = nil
		p.dirty = true
		return
	}
	playerScale := 1.0
	if p.scale > 0 && !math.IsInf(p.scale, 0) {
		playerScale = p.scale
	}
	start /= playerScale
	goal /= playerScale
	speed /= playerScale
	signed := speed
	if goal < start {
		signed = -speed
	}
	p.wind = &windState{
		start: start, goal: goal, speed: speed, powMin: powMin, powMax: powMax,
		signedSpeed: signed,
	}
	p.dirty = true
}

func (p *Player) StopWind() {
	p.wind = nil
	p.dirty = true
}

func (w *windState) step(deltaTicks float64) {
	if w == nil || math.IsNaN(deltaTicks) || math.IsInf(deltaTicks, 0) || deltaTicks <= 0 {
		return
	}
	w.elapsedTicks += deltaTicks
	w.spawnAccumulator += deltaTicks
	for w.spawnAccumulator >= 0 {
		w.spawnAccumulator -= 1
		if rand.Float64() < 0.0625 {
			for i := range w.pulses {
				if w.pulses[i].active {
					continue
				}
				w.pulses[i].active = true
				w.pulses[i].position = w.start
				w.pulses[i].power = w.powMin + (w.powMax-w.powMin)*rand.Float64()
				break
			}
		}
	}
	for i := range w.pulses {
		pulse := &w.pulses[i]
		if !pulse.active {
			continue
		}
		pulse.position += w.signedSpeed * deltaTicks
		if (w.signedSpeed > 0 && pulse.position > w.goal) ||
			(w.signedSpeed < 0 && w.goal > pulse.position) {
			pulse.active = false
		}
	}
}

// sampleWind 复刻 sub_1021B1B0：脉冲严格支撑区间 (pos-2*power, pos+2*power)。
func sampleWind(w *windState, x float64) float64 {
	if w == nil {
		return 0
	}
	for i := range w.pulses {
		pulse := &w.pulses[i]
		if !pulse.active {
			continue
		}
		radius := pulse.power * 2
		if x > pulse.position-radius && pulse.position+radius > x {
			if w.signedSpeed < 0 {
				return -pulse.power
			}
			return pulse.power
		}
	}
	return 0
}

// --- 外力 / 外旋 ---

// SetOuterForce 复刻 IEmotePlayer::set_outer_force：label 仅 bust/hair/parts。
func (p *Player) SetOuterForce(label string, x, y, timeTicks, easing float64) {
	if label != "bust" && label != "hair" && label != "parts" {
		return
	}
	if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
		return
	}
	duration := 0.0
	if !math.IsNaN(timeTicks) && !math.IsInf(timeTicks, 0) {
		duration = math.Max(0, timeTicks)
	}
	if state := p.outerForceStates[label]; state != nil {
		setVector2TransitionTarget(state, [2]float64{x, y}, duration, easing, p.queuing)
	}
	p.dirty = true
}

func (p *Player) OuterForce(label string) [2]float64 {
	if state := p.outerForceStates[label]; state != nil {
		return state.current
	}
	return [2]float64{}
}

// SetOuterRot 复刻 IEmotePlayer::set_outer_rot；目标取最短角路径。
func (p *Player) SetOuterRot(rot, timeTicks, easing float64) {
	if math.IsNaN(rot) || math.IsInf(rot, 0) {
		return
	}
	duration := 0.0
	if !math.IsNaN(timeTicks) && !math.IsInf(timeTicks, 0) {
		duration = math.Max(0, timeTicks)
	}
	if duration <= physicsEpsilonTicks {
		p.outerRot = normalizeDegrees(rot)
		p.outerRotTarget = nil
	} else {
		p.outerRotTarget = &variableTween{
			from:     p.outerRot,
			to:       shortestAngleTarget(p.outerRot, rot),
			duration: duration,
			easing:   easing,
		}
	}
	p.dirty = true
}

func (p *Player) OuterRot() float64 {
	if p.outerRot > 180 {
		return p.outerRot - 360
	}
	return p.outerRot
}

func normalizeDegrees(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	// 与 rem_euclid(360) 等价，且能处理多圈输入。
	mod := math.Mod(v, 360)
	if mod < 0 {
		mod += 360
	}
	return mod
}

func shortestAngleTarget(start, target float64) float64 {
	if target <= start {
		if start-target > 180 {
			target += 360
		}
	} else if target-start > 180 {
		target -= 360
	}
	return target
}

func (p *Player) progressOuterRot(deltaTicks float64) {
	target := p.outerRotTarget
	if target == nil {
		return
	}
	target.elapsed += math.Max(0, deltaTicks)
	if target.duration > 0 {
		target.elapsed = math.Min(target.elapsed, target.duration)
	}
	t := 1.0
	if target.duration > 0 {
		t = math.Min(1, math.Max(0, target.elapsed/target.duration))
	}
	p.outerRot = normalizeDegrees(target.from + (target.to-target.from)*nativeControlEasing(t, target.easing))
	if t < 0.9999 {
		p.outerRotTarget = target
	} else {
		p.outerRot = normalizeDegrees(target.to)
		p.outerRotTarget = nil
	}
}

func (p *Player) progressOuterForces(deltaTicks float64) {
	for _, state := range p.outerForceStates {
		stepVector2Transition(state, deltaTicks)
	}
}

func setVector2TransitionTarget(state *vector2Transition, target [2]float64, durationTicks, easing float64, queuing bool) {
	duration := math.Max(0, durationTicks)
	exponent := nativeEasingExponent(easing)
	if duration <= physicsEpsilonTicks {
		state.queue = nil
		state.current = target
		state.start = target
		state.target = target
		state.active = false
		state.invDuration = 0
		state.easingExponent = exponent
		state.progress = 1
		return
	}
	command := vector2Command{target: target, durationTicks: duration, easingExponent: exponent}
	if queuing {
		state.queue = append(state.queue, command)
		return
	}
	if state.active && state.target == target && state.invDuration > 0 {
		remaining := math.Max(0, 1-state.progress) / state.invDuration
		if duration > remaining {
			return
		}
	}
	state.queue = nil
	state.active = false
	state.queue = append(state.queue, command)
	startNextVector2Transition(state)
}

func startNextVector2Transition(state *vector2Transition) bool {
	if len(state.queue) == 0 {
		state.active = false
		return false
	}
	command := state.queue[0]
	state.queue = state.queue[1:]
	if len(state.queue) == 0 {
		state.queue = nil
	}
	state.start = state.current
	state.target = command.target
	state.invDuration = 0
	if command.durationTicks > physicsEpsilonTicks {
		state.invDuration = 1 / command.durationTicks
	}
	state.easingExponent = command.easingExponent
	state.progress = 0
	state.active = true
	return true
}

func stepVector2Transition(state *vector2Transition, deltaTicks float64) {
	if math.IsNaN(deltaTicks) || math.IsInf(deltaTicks, 0) || deltaTicks < 0 {
		return
	}
	for {
		if !state.active && !startNextVector2Transition(state) {
			return
		}
		state.progress += deltaTicks * state.invDuration
		if state.progress >= 0.9999 {
			state.progress = 1
			state.current = state.target
			state.active = false
			if len(state.queue) == 0 {
				return
			}
			continue
		}
		eased := math.Pow(math.Min(1, math.Max(0, state.progress)), state.easingExponent)
		state.current = [2]float64{
			state.start[0] + (state.target[0]-state.start[0])*eased,
			state.start[1] + (state.target[1]-state.start[1])*eased,
		}
		return
	}
}

// --- 玩家级物理 ---

func (p *Player) SetPhysicsEnabled(enabled bool) { p.physicsEnabled = enabled }
func (p *Player) IsPhysicsEnabled() bool         { return p.physicsEnabled }

func (p *Player) ResetPhysics() {
	p.bustStates = initBustStates(p.physicsControls)
	p.hairStates = initHairStates(p.physicsControls)
	p.dirty = true
}

func (p *Player) SetHairScale(scale float64) {
	if !math.IsNaN(scale) && !math.IsInf(scale, 0) && scale >= 0 {
		p.hairScale = scale
	}
}
func (p *Player) SetPartsScale(scale float64) {
	if !math.IsNaN(scale) && !math.IsInf(scale, 0) && scale >= 0 {
		p.partsScale = scale
	}
}
func (p *Player) SetBustScale(scale float64) {
	if !math.IsNaN(scale) && !math.IsInf(scale, 0) && scale >= 0 {
		p.bustScale = scale
	}
}

func (p *Player) SetQueuing(queuing bool) { p.queuing = queuing }
func (p *Player) Queuing() bool           { return p.queuing }

// capturePrePhysicsOutputs 记录物理输出引用在本帧 solver 之前的值，供
// refreshVariables 复原（避免 Mirror/Clamp 二次作用于 solver 输出）。
func (p *Player) capturePrePhysicsOutputs() {
	if p.prePhysicsOutputs == nil {
		p.prePhysicsOutputs = make(map[string]float64)
	} else {
		clear(p.prePhysicsOutputs)
	}
	for i := range p.physicsControls {
		def := &p.physicsControls[i]
		if !def.enabled {
			continue
		}
		for _, name := range []string{def.varLR, def.varUD, def.varLRM} {
			if name == "" {
				continue
			}
			if _, ok := p.prePhysicsOutputs[name]; ok {
				continue
			}
			p.prePhysicsOutputs[name] = p.vars[name]
		}
	}
}

// physicsAnchor 复刻 physics_anchor_with_player_transform：默认/0x200 走
// p*scale+coord，0x100 走 (p+coord)*scale；旋转不折叠进点。
func (p *Player) physicsAnchor(anchor [3]float64) [3]float64 {
	if p.transformOrderMask&0x100 != 0 {
		anchor[0] = (anchor[0] + p.coord[0]) * p.scale
		anchor[1] = (anchor[1] + p.coord[1]) * p.scale
	} else {
		anchor[0] = anchor[0]*p.scale + p.coord[0]
		anchor[1] = anchor[1]*p.scale + p.coord[1]
	}
	anchor[2] *= p.scale
	return anchor
}

// layerWorldPose 在 sampleAnchors 记录的层位姿中查找 baseLayer（label、
// path 或 path 后缀），返回世界 XYZ 与弧度角。
func (p *Player) layerWorldPose(baseLayer string) ([3]float64, float64) {
	if baseLayer == "" {
		return [3]float64{}, 0
	}
	for i := range p.anchors {
		a := &p.anchors[i]
		if a.label == baseLayer || a.path == baseLayer || hasPathSuffix(a.path, baseLayer) {
			return a.pos, a.angle
		}
	}
	return [3]float64{}, 0
}

func hasPathSuffix(path, suffix string) bool {
	if len(suffix) > len(path) {
		return false
	}
	return path[len(path)-len(suffix):] == suffix
}

// evaluatePhysicsControls 复刻 evaluate_physics_controls：按 physics_controls
// 顺序取 bust_idx / pend_idx，解析 anchor，叠加 OuterForce，步进 solver。
func (p *Player) evaluatePhysicsControls(deltaTicks float64) {
	if deltaTicks <= physicsEpsilonTicks {
		return
	}
	bustIdx, pendIdx := 0, 0
	for i := range p.physicsControls {
		def := &p.physicsControls[i]
		var anchor [3]float64
		var outer [2]float64
		var scale float64
		switch def.kind {
		case physicsBust:
			anchor, _ = p.layerWorldPose(def.baseLayer)
			anchor = p.physicsAnchor(anchor)
			outer = p.OuterForce("bust")
			scale = p.bustScale
			if bustIdx < len(p.bustStates) {
				stepBustPhysics(&p.bustStates[bustIdx], def, deltaTicks, anchor, p.physicsAngleRad(), outer, scale, p)
			}
			bustIdx++
		case physicsHair:
			anchor, _ = p.layerWorldPose(def.baseLayer)
			anchor = p.physicsAnchor(anchor)
			outer = p.OuterForce("hair")
			scale = p.hairScale
			if pendIdx < len(p.hairStates) {
				stepHairPhysics(&p.hairStates[pendIdx], def, deltaTicks, anchor, p.physicsAngleRad(), outer, p.wind, scale, p)
			}
			pendIdx++
		case physicsParts:
			anchor, _ = p.layerWorldPose(def.baseLayer)
			anchor = p.physicsAnchor(anchor)
			outer = p.OuterForce("parts")
			scale = p.partsScale
			if pendIdx < len(p.hairStates) {
				stepHairPhysics(&p.hairStates[pendIdx], def, deltaTicks, anchor, p.physicsAngleRad(), outer, p.wind, scale, p)
			}
			pendIdx++
		}
	}
}

// physicsAngleRad 复刻 sub_10276980 + outer_rot：玩家旋转（度）加 EPRotate。
func (p *Player) physicsAngleRad() float64 {
	return (p.rot + p.OuterRot()) * math.Pi / 180
}

// setPhysicsOutput 写 solver 输出到逻辑变量，并登记到本帧 physicsOutputs。
func (p *Player) setPhysicsOutput(name string, value float64) {
	if name == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	if p.vars == nil {
		p.vars = make(map[string]float64)
	}
	p.vars[name] = value
	if p.physicsOutputs == nil {
		p.physicsOutputs = make(map[string]float64)
	}
	p.physicsOutputs[name] = value
}

// stepBustPhysics 复刻 sub_10273DA0 组更新 + sub_101D4300 控制器。
func stepBustPhysics(state *bustPhysicsState, def *physicsControl, deltaTicks float64,
	targetAnchor [3]float64, angleRad float64, outer [2]float64, outputScale float64, p *Player) {
	if !def.enabled {
		return
	}
	// 参考在组更新末端会减掉 OuterForce，所以插值起点是不带力的 base。
	forcedTarget := [3]float64{targetAnchor[0] + outer[0], targetAnchor[1] + outer[1], targetAnchor[2]}
	if state.groupFirstTick {
		state.groupFirstTick = false
		stepBustPhysicsOnce(state, def, 0, forcedTarget, angleRad, outputScale, p)
		state.lastAnchor = &[3]float64{targetAnchor[0], targetAnchor[1], targetAnchor[2]}
		return
	}
	previous := targetAnchor
	if state.lastAnchor != nil {
		previous = *state.lastAnchor
	}
	if deltaTicks > physicsEpsilonTicks {
		elapsed := 0.0
		for deltaTicks-physicsEpsilonTicks > elapsed {
			step := math.Min(deltaTicks-elapsed, physicsMaxSubstepTicks)
			elapsed += step
			ratio := math.Min(1, math.Max(0, elapsed/deltaTicks))
			stepBustPhysicsOnce(state, def, step, lerpVec3(previous, forcedTarget, ratio), angleRad, outputScale, p)
		}
	}
	state.lastAnchor = &[3]float64{targetAnchor[0], targetAnchor[1], targetAnchor[2]}
}

func stepBustPhysicsOnce(state *bustPhysicsState, def *physicsControl, dt float64,
	inputAnchor [3]float64, angleRad, outputScale float64, p *Player) {
	gravity := physicsField(def, "gravity", 0)
	spring := physicsField(def, "spring", 0)
	friction := physicsField(def, "friction", 0)
	scaleX := physicsField(def, "scale_x", 1)
	scaleY := physicsField(def, "scale_y", 1)

	if state.controllerFirstTick {
		state.rootDelta = [2]float64{state.root[0] - inputAnchor[0], state.root[1] - inputAnchor[1]}
		state.controllerFirstTick = false
	} else {
		state.root[0] = inputAnchor[0] + state.rootDelta[0]
		state.root[1] = inputAnchor[1] + state.rootDelta[1]
	}

	down := rotatedDown(angleRad)
	disp := subVec3(state.root, state.bob)
	// 精确积分顺序：spring -> gravity -> friction -> position。
	state.vel[0] += spring * dt * disp[0]
	state.vel[1] += spring * dt * disp[1]
	state.vel[2] += spring * dt * disp[2]
	state.vel[0] += gravity * dt * down[0]
	state.vel[1] += gravity * dt * down[1]
	damp := 1 - friction*dt
	state.vel[0] *= damp
	state.vel[1] *= damp
	state.vel[2] *= damp
	state.bob[0] += state.vel[0] * dt
	state.bob[1] += state.vel[1] * dt
	state.bob[2] += state.vel[2] * dt

	outDisp := subVec3(state.root, state.bob)
	outDisp[0] *= outputScale
	outDisp[1] *= outputScale
	outDisp[2] *= outputScale
	varLR := physicsOutputResponse(-outDisp[0] * scaleX)
	varUD := physicsOutputResponse((-outDisp[1] - state.ofs) * scaleY)
	p.setPhysicsOutput(def.varLR, varLR)
	p.setPhysicsOutput(def.varUD, varUD)
}

// stepHairPhysics 复刻 sub_10274480/sub_102749E0 组更新 + sub_10274A80。
func stepHairPhysics(state *hairPhysicsState, def *physicsControl, deltaTicks float64,
	targetAnchor [3]float64, angleRad float64, outer [2]float64, wind *windState,
	outputScale float64, p *Player) {
	if !def.enabled {
		return
	}
	if state.firstTick {
		for j := range state.bob {
			state.bob[j] = addVec3(state.bob[j], targetAnchor)
		}
		state.lastAnchor = &[3]float64{targetAnchor[0], targetAnchor[1], targetAnchor[2]}
		state.firstTick = false
		stepHairPhysicsOnce(state, def, 0, targetAnchor, angleRad, outer, wind, outputScale, p)
		return
	}
	if deltaTicks <= physicsEpsilonTicks {
		return
	}
	previous := targetAnchor
	if state.lastAnchor != nil {
		previous = *state.lastAnchor
	}
	elapsed := 0.0
	for deltaTicks-physicsEpsilonTicks > elapsed {
		step := math.Min(deltaTicks-elapsed, physicsMaxSubstepTicks)
		elapsed += step
		ratio := math.Min(1, math.Max(0, elapsed/deltaTicks))
		stepHairPhysicsOnce(state, def, step, lerpVec3(previous, targetAnchor, ratio), angleRad, outer, wind, outputScale, p)
	}
	state.lastAnchor = &[3]float64{targetAnchor[0], targetAnchor[1], targetAnchor[2]}
}

func stepHairPhysicsOnce(state *hairPhysicsState, def *physicsControl, dt float64,
	targetAnchor [3]float64, angleRad float64, outer [2]float64, wind *windState,
	outputScale float64, p *Player) {
	gravity := physicsField(def, "gravity", 0)
	frictionX := physicsField(def, "friction_x", 0)
	frictionY := physicsField(def, "friction_y", 0)
	bRate := physicsField(def, "b_rate", 0)
	vBound := physicsField(def, "v_bound", 0)
	bendSpd := physicsField(def, "bend_spd", 0)
	bendVol := physicsField(def, "bend_vol", 0)
	lengths := physicsFieldList2(def, "length")
	scaleX := physicsFieldList2(def, "scale_x")
	scaleY := physicsFieldList2(def, "scale_y")
	udEft := physicsFieldInt(def, "ud_eft", 0)
	if udEft < 0 {
		udEft = 0
	}
	if udEft > 1 {
		udEft = 1
	}

	root := [3]float64{
		targetAnchor[0] + outer[0] + state.rootOffset[0],
		targetAnchor[1] + outer[1] + state.rootOffset[1],
		targetAnchor[2] + state.rootOffset[2],
	}
	rest0 := [3]float64{root[0], root[1] + lengths[0], root[2]}
	rest1 := [3]float64{rest0[0], rest0[1] + lengths[1], rest0[2]}
	rest := [2][3]float64{rest0, rest1}
	down := rotatedDown(angleRad)
	gravityVec := [3]float64{down[0] * gravity, down[1] * gravity, 0}

	for j := 0; j < 2; j++ {
		hinge := root
		if j == 1 {
			hinge = state.bob[0]
		}
		hingeToBob := subVec3(state.bob[j], hinge)
		dist := vec3Len(hingeToBob)
		segLen := math.Max(lengths[j], physicsEpsilonTicks)
		if dist > segLen && dist > physicsEpsilonTicks {
			outward := scaleVec3(hingeToBob, 1/dist)
			inward := scaleVec3(outward, -1)
			excess := dist - segLen
			if excess > 0.015625 {
				if j == 1 {
					state.bob[j] = addVec3(state.bob[j], scaleVec3(inward, excess))
					radial := dotVec3(state.vel[j], inward)
					state.vel[j] = addVec3(state.vel[j], scaleVec3(inward, -radial*vBound*dt))
				} else {
					state.vel[j] = addVec3(state.vel[j], scaleVec3(inward, excess*bRate*dt))
				}
			}
		}
		state.vel[j][0] += gravityVec[0] * dt
		state.vel[j][1] += gravityVec[1] * dt
		state.vel[j][2] += gravityVec[2] * dt
		// 风在重力之后、摩擦之前采样，作为 X 速度脉冲（不乘 dt）。
		state.vel[j][0] += sampleWind(wind, state.bob[j][0])
		// 只阻尼 X/Y；Z 刻意不衰减。
		state.vel[j][0] -= state.vel[j][0] * frictionX * dt
		state.vel[j][1] -= state.vel[j][1] * frictionY * dt
		state.bob[j] = addVec3(state.bob[j], scaleVec3(state.vel[j], dt))
	}

	d0 := subVec3(rest[0], state.bob[0])
	d1 := subVec3(rest[1], state.bob[1])
	varLR := physicsOutputResponse(-d0[0] * scaleX[0] * outputScale)
	varLRM := physicsOutputResponse(-d1[0] * scaleX[1] * outputScale)
	udDisp := d0[1]
	if udEft == 1 {
		udDisp = d1[1]
	}
	varUD := physicsOutputResponse((state.ofs - udDisp) * scaleY[udEft] * outputScale)

	applyPendBend(state, bendSpd, bendVol, dt, &varLR, &varLRM)
	p.setPhysicsOutput(def.varLR, varLR)
	p.setPhysicsOutput(def.varLRM, varLRM)
	p.setPhysicsOutput(def.varUD, varUD)
}

// applyPendBend 复刻 sub_10202260 的弯曲后处理。
func applyPendBend(state *hairPhysicsState, bendSpd, bendVol, dt float64, varLR, varLRM *float64) {
	if bendSpd == 0 || bendVol == 0 {
		return
	}
	trigger := math.Abs(*varLR)
	if trigger <= pendBendTriggerValue {
		state.bendPower = math.Max(0, state.bendPower-pendBendPowerStep*dt)
	} else {
		state.bendPower = math.Min(1, state.bendPower+pendBendPowerStep*dt)
	}
	state.bendPhase = math.Mod(state.bendPhase+bendSpd*state.bendPower*dt, physicsTAU)
	bend := math.Sin(state.bendPhase) * state.bendPower * bendVol
	*varLRM += bend
	*varLR -= bend
}

// --- 场景 anchor 采样 ---

type layerAnchor struct {
	label string
	path  string
	pos   [3]float64
	angle float64
}

// sampleAnchors 走一遍当前姿态，记录每个带 label 的层世界位置与弧度角。
// 与 pose.go drawLayer 同步维护；仅 Siglus 物理使用。
func (p *Player) sampleAnchors() {
	p.anchors = p.anchors[:0]
	view := identity
	view.x = float64(p.w)/2 - p.origin[0]
	view.y = float64(p.h)/2 - p.origin[1]
	root := poseContext{matrix: view, linear: linearPose{sx: 1, sy: 1}, alpha: 1, clip: image.Rect(0, 0, p.w, p.h), motionRoot: &motionRootState{}}
	budget := maxModelNodes
	p.collectAnchors(p.base, p.baseClock, root, 0, &budget, "", "")
}

func (p *Player) collectAnchors(key motionKey, now float64, ctx poseContext, depth int, budget *int, path, slot string) {
	m := p.model.motions[key]
	if m == nil || depth >= maxSceneDepth || *budget <= 0 {
		return
	}
	pose := p.stepMotionPose(m, now, ctx, depth, budget, path, slot, motionFrameHistory{previous: p.motionFrames})
	for i := range pose.layers {
		frame := &pose.layers[i]
		if frame.layer.label != "" {
			matrix := frame.context.matrix
			p.anchors = append(p.anchors, layerAnchor{
				label: frame.layer.label, path: frame.path, pos: frame.position,
				angle: math.Atan2(matrix.c, matrix.a),
			})
		}
		if frame.layer.kind == 3 && frame.sample.drawable && (!p.siglus || frame.context.alpha > 0) {
			f := frame.sample
			if nested, ok := nestedMotion(f.state.source, f.state.icon); ok {
				nestedCtx := p.nestedContext(&pose, i, ctx.clip)
				if p.siglus {
					target := func(name string) ([3]float64, bool) { return findPoseLayerPosition(pose.layers, name) }
					p.applyNestedMotionDirection(&nestedCtx, &f.state, frame.path, f.pathTangentDegrees, target)
				}
				p.collectAnchors(nested, max(0, frame.time-f.start+f.state.timeOffset),
					nestedCtx, frame.depth+1, budget, frame.path, frame.slot+"/!motion")
			}
		}
	}
}
