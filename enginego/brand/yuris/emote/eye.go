// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"math"
	"math/rand"
	"sort"
)

// EPEyeControl（自然眨眼 + 视线图遍历）的逐函数移植。
//
// 参考 vendor/eluna_rs/src/runtime.rs：
//   EyeControl / EyeControlState / GraphControlState / EyeBlinkState
//   parse_eye_controls / init_eye_states / evaluate_eye_control
//   advance_graph_control / build_ep_graph_route / set_graph_control_target
//
// 只在 NewSiglusPlayer 路径启用（YU-RIS 的 NewPlayer 不解析 eyeControl），
// 以免改变既有 YU-RIS 的渲染与动画时序。眨眼状态由 Player 既有的帧 clock
// （Advance 的 dt）推进，不引入新的时间源。

// f32::EPSILON，原实现用它判 blink_frame_count / (end-begin) 是否为零。
const eyeFloatEpsilon = 1.1920929e-07

type eyeBlinkState uint8

const (
	eyeBlinkIdle eyeBlinkState = iota
	eyeBlinkClosing
	eyeBlinkClosedHold
	eyeBlinkOpening
)

type eyeControl struct {
	label            string
	enabled          bool
	beginFrame       int
	endFrame         int
	blinkIntervalMin float64
	blinkIntervalMax float64
	blinkFrameCount  float64
	blinkEnabled     bool
	edge             [][2]float64
	node             [][]float64
}

// eyeControlState 与参考 EyeControlState 对应；output 是本帧求值结果，
// 由 refreshVariables 覆盖到 effective，避免 Variable() 重复推进状态。
type eyeControlState struct {
	graph      graphControlState
	blinkState eyeBlinkState
	blinkFrame float64
	blinkTimer float64
	output     float64
}

type graphControlCommand struct {
	target         float64
	durationTicks  float64
	easingExponent float64
}

type graphControlState struct {
	stage             int
	current           float64
	invDuration       float64
	direction         float64
	segmentTarget     float64
	totalDistance     float64
	traversedDistance float64
	easingExponent    float64
	route             [][2]float64
	queue             []graphControlCommand
}

type graphVertex struct {
	line  int
	value float64
}

type graphArc struct {
	to         int
	weight     float64
	segment    [2]float64
	hasSegment bool
}

type graphRoute struct {
	segments      [][2]float64
	totalDistance float64
}

// parseEyeControls 对应 parse_eye_controls：只保留 enabled 且关键字段齐全的项。
func parseEyeControls(meta psbObject) []eyeControl {
	var out []eyeControl
	for _, raw := range values(meta["eyeControl"]) {
		c := object(raw)
		if tag(c["enabled"], 1) == 0 {
			continue
		}
		// 原实现用 field_str/field_i64/field_f32 的 ? 语义：缺字段即跳过。
		if text(c["label"]) == "" || c["beginFrame"] == nil || c["endFrame"] == nil ||
			c["blinkIntervalMin"] == nil || c["blinkIntervalMax"] == nil || c["blinkFrameCount"] == nil {
			continue
		}
		out = append(out, eyeControl{
			label:            text(c["label"]),
			enabled:          true,
			beginFrame:       tag(c["beginFrame"], 0),
			endFrame:         tag(c["endFrame"], 0),
			blinkIntervalMin: number(c["blinkIntervalMin"], 0),
			blinkIntervalMax: number(c["blinkIntervalMax"], 0),
			blinkFrameCount:  number(c["blinkFrameCount"], 0),
			blinkEnabled:     tag(c["blinkEnabled"], 1) != 0,
			edge:             parseGraphEdges(c["edge"]),
			node:             parseGraphNodes(c["node"]),
		})
	}
	return out
}

func parseGraphEdges(v any) [][2]float64 {
	var out [][2]float64
	for _, raw := range values(v) {
		items := values(raw)
		if len(items) < 2 {
			continue
		}
		out = append(out, [2]float64{number(items[0], 0), number(items[1], 0)})
	}
	return out
}

func parseGraphNodes(v any) [][]float64 {
	var out [][]float64
	for _, raw := range values(v) {
		items := values(raw)
		if items == nil {
			continue
		}
		node := make([]float64, 0, len(items))
		for _, item := range items {
			node = append(node, number(item, 0))
		}
		out = append(out, node)
	}
	return out
}

func initEyeStates(controls []eyeControl) []eyeControlState {
	out := make([]eyeControlState, len(controls))
	for i, c := range controls {
		begin := float64(c.beginFrame)
		out[i] = eyeControlState{
			graph:      newGraphControlState(begin),
			blinkState: eyeBlinkIdle,
			blinkFrame: begin,
			// 首帧前输出保持 begin（睁眼），避免未 Advance 时读到 0。
			output: begin,
			// 构造时即随机化首次眨眼间隔，避免所有角色同步眨眼。
			blinkTimer: nativeRandomRange(c.blinkIntervalMin, c.blinkIntervalMax),
		}
	}
	return out
}

// cloneEyeStates 深拷贝眨眼/视线状态：route 与 queue 是切片，直接结构体拷贝
// 会与模板共享底层数组（append/pop 会互相影响）。
func cloneEyeStates(in []eyeControlState) []eyeControlState {
	if len(in) == 0 {
		return nil
	}
	out := make([]eyeControlState, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].graph.route = append([][2]float64(nil), in[i].graph.route...)
		out[i].graph.queue = append([]graphControlCommand(nil), in[i].graph.queue...)
	}
	return out
}

// cloneEyebrowStates 深拷贝眉部图遍历状态（route/queue 切片独立）。
func cloneEyebrowStates(in []eyebrowControlState) []eyebrowControlState {
	if len(in) == 0 {
		return nil
	}
	out := make([]eyebrowControlState, len(in))
	for i := range in {
		out[i] = in[i]
		out[i].graph.route = append([][2]float64(nil), in[i].graph.route...)
		out[i].graph.queue = append([]graphControlCommand(nil), in[i].graph.queue...)
	}
	return out
}

func newGraphControlState(begin float64) graphControlState {
	return graphControlState{
		current:        begin,
		direction:      1,
		segmentTarget:  begin,
		easingExponent: 1,
	}
}

func graphLineContains(edge [2]float64, value float64) bool {
	return edge[0] <= value && value <= edge[1]
}

func graphFindLine(edges [][2]float64, value float64) (int, bool) {
	for i, edge := range edges {
		if graphLineContains(edge, value) {
			return i, true
		}
	}
	return 0, false
}

func graphVertexIndex(vertices []graphVertex, line int, value float64) (int, bool) {
	for i, v := range vertices {
		if v.line == line && v.value == value {
			return i, true
		}
	}
	return 0, false
}

// buildEPGraphRoute 逐段移植 sub_101FBF00：同线最短，否则按零权交叉点建图
// 做稳定 Dijkstra，返回有序线段与总距离。
func buildEPGraphRoute(edges [][2]float64, nodes [][]float64, start, goal float64) graphRoute {
	fallback := graphRoute{segments: [][2]float64{{goal, goal}}}
	startLine, ok := graphFindLine(edges, start)
	if !ok {
		return fallback
	}
	goalLine, ok := graphFindLine(edges, goal)
	if !ok {
		return fallback
	}
	if startLine == goalLine {
		return graphRoute{
			segments:      [][2]float64{{start, goal}},
			totalDistance: math.Abs(goal - start),
		}
	}

	linePoints := make([][]float64, len(edges))
	linePoints[startLine] = append(linePoints[startLine], start)
	linePoints[goalLine] = append(linePoints[goalLine], goal)
	for _, node := range nodes {
		for _, point := range node {
			if line, ok := graphFindLine(edges, point); ok {
				linePoints[line] = append(linePoints[line], point)
			}
		}
	}
	for i := range linePoints {
		points := linePoints[i]
		sort.Float64s(points)
		unique := points[:0]
		for j, v := range points {
			if j == 0 || v != points[j-1] {
				unique = append(unique, v)
			}
		}
		linePoints[i] = unique
	}

	var vertices []graphVertex
	for line, points := range linePoints {
		for _, v := range points {
			vertices = append(vertices, graphVertex{line: line, value: v})
		}
	}
	startVertex, ok := graphVertexIndex(vertices, startLine, start)
	if !ok {
		return fallback
	}
	goalVertex, ok := graphVertexIndex(vertices, goalLine, goal)
	if !ok {
		return fallback
	}

	arcs := make([][]graphArc, len(vertices))
	for line, points := range linePoints {
		for k := 0; k+1 < len(points); k++ {
			a, b := points[k], points[k+1]
			ai, ok1 := graphVertexIndex(vertices, line, a)
			bi, ok2 := graphVertexIndex(vertices, line, b)
			if !ok1 || !ok2 {
				continue
			}
			dist := math.Abs(b - a)
			arcs[ai] = append(arcs[ai], graphArc{to: bi, weight: dist, segment: [2]float64{a, b}, hasSegment: true})
			arcs[bi] = append(arcs[bi], graphArc{to: ai, weight: dist, segment: [2]float64{b, a}, hasSegment: true})
		}
	}
	// EPGraph::Cross：同一 node 内不同线之间零权互连。
	for _, node := range nodes {
		var junction []int
		for _, point := range node {
			line, ok := graphFindLine(edges, point)
			if !ok {
				continue
			}
			idx, ok := graphVertexIndex(vertices, line, point)
			if !ok {
				continue
			}
			found := false
			for _, j := range junction {
				if j == idx {
					found = true
					break
				}
			}
			if !found {
				junction = append(junction, idx)
			}
		}
		for _, from := range junction {
			for _, to := range junction {
				if from != to {
					arcs[from] = append(arcs[from], graphArc{to: to})
				}
			}
		}
	}

	distance := make([]float64, len(vertices))
	visited := make([]bool, len(vertices))
	previous := make([]int, len(vertices))
	prevSegment := make([][2]float64, len(vertices))
	prevHas := make([]bool, len(vertices))
	for i := range distance {
		distance[i] = math.Inf(1)
		previous[i] = -1
	}
	distance[startVertex] = 0
	for range vertices {
		best := -1
		bestDistance := math.Inf(1)
		for i, d := range distance {
			if !visited[i] && d < bestDistance {
				best, bestDistance = i, d
			}
		}
		if best < 0 || best == goalVertex {
			break
		}
		visited[best] = true
		for _, arc := range arcs[best] {
			if nd := distance[best] + arc.weight; nd < distance[arc.to] {
				distance[arc.to] = nd
				previous[arc.to] = best
				if arc.hasSegment {
					prevSegment[arc.to] = arc.segment
					prevHas[arc.to] = true
				} else {
					prevHas[arc.to] = false
				}
			}
		}
	}
	if math.IsInf(distance[goalVertex], 1) {
		return fallback
	}

	var reverse [][2]float64
	for cursor := goalVertex; cursor != startVertex; {
		if previous[cursor] < 0 {
			return fallback
		}
		if prevHas[cursor] {
			reverse = append(reverse, prevSegment[cursor])
		}
		cursor = previous[cursor]
	}
	for i, j := 0, len(reverse)-1; i < j; i, j = i+1, j-1 {
		reverse[i], reverse[j] = reverse[j], reverse[i]
	}
	return graphRoute{segments: reverse, totalDistance: distance[goalVertex]}
}

func graphActiveDestination(state *graphControlState) float64 {
	if n := len(state.route); n > 0 {
		return state.route[n-1][1]
	}
	return state.segmentTarget
}

func setGraphControlTarget(state *graphControlState, target, durationTicks, easing float64, queuing bool) {
	if durationTicks <= 0 || math.IsNaN(durationTicks) || math.IsInf(durationTicks, 0) {
		state.queue = nil
		state.route = nil
		state.stage = 0
		state.current = target
		state.segmentTarget = target
		state.totalDistance = 0
		state.traversedDistance = 0
		return
	}

	command := graphControlCommand{
		target:         target,
		durationTicks:  durationTicks,
		easingExponent: nativeEasingExponent(easing),
	}
	if queuing {
		state.queue = append(state.queue, command)
		return
	}

	shouldReplace := true
	if state.stage != 0 {
		if graphActiveDestination(state) != target {
			shouldReplace = true
		} else {
			remaining := 0.0
			if state.totalDistance > 0 && state.easingExponent > 0 && state.invDuration > 0 {
				distanceFraction := state.traversedDistance / state.totalDistance
				timeFraction := math.Pow(distanceFraction, 1/state.easingExponent)
				remaining = (1 - timeFraction) / state.invDuration
			}
			shouldReplace = durationTicks <= remaining
		}
	}
	if shouldReplace {
		state.queue = nil
		state.route = nil
		state.stage = 0
		state.queue = append(state.queue, command)
	}
}

func nativeEasingExponent(easing float64) float64 {
	if math.IsNaN(easing) || math.IsInf(easing, 0) || easing == 0 {
		return 1
	}
	if easing < 0 {
		return 1 / (1 - easing)
	}
	return easing + 1
}

func nativeRandomRange(min, max float64) float64 {
	return min + (max-min)*rand.Float64()
}

func nativeGraphDirection(delta float64) float64 {
	if delta < 0 {
		return -1
	}
	return 1
}

// advanceGraphControl 逐段移植 sub_101E2970 的 0/1/2 阶段循环：跨段时同一次
// Step 内可继续消费下一段，不能合并为整路径插值。
func advanceGraphControl(edges [][2]float64, nodes [][]float64, state *graphControlState, deltaTicks float64) {
	guard := (len(state.queue)+len(state.route))*3 + 16
	for i := 0; i < guard; i++ {
		switch state.stage {
		case 0:
			if len(state.queue) == 0 {
				return
			}
			command := state.queue[0]
			state.queue = state.queue[1:]
			if len(state.queue) == 0 {
				state.queue = nil
			}
			route := buildEPGraphRoute(edges, nodes, state.current, command.target)
			state.route = route.segments
			state.totalDistance = route.totalDistance
			state.traversedDistance = 0
			state.invDuration = 1 / command.durationTicks
			state.easingExponent = command.easingExponent
			state.stage = 1
		case 1:
			if len(state.route) == 0 {
				state.stage = 0
				continue
			}
			segment := state.route[0]
			state.route = state.route[1:]
			if len(state.route) == 0 {
				state.route = nil
			}
			start, end := segment[0], segment[1]
			if start == end {
				state.current = end
				continue
			}
			state.current = start
			state.segmentTarget = end
			state.direction = nativeGraphDirection(end - start)
			state.stage = 2
		case 2:
			oldTimeFraction := math.Pow(state.traversedDistance/state.totalDistance, 1/state.easingExponent)
			easedDistanceFraction := math.Pow(deltaTicks*state.invDuration+oldTimeFraction, state.easingExponent)
			advanceDistance := easedDistanceFraction*state.totalDistance - state.traversedDistance
			state.current += state.direction * advanceDistance

			reached := false
			if state.direction <= 0 {
				reached = state.current-state.segmentTarget <= 1e-4
			} else {
				reached = state.current-state.segmentTarget >= -1e-4
			}
			if reached {
				correction := (state.segmentTarget - state.current) * state.direction
				state.current = state.segmentTarget
				state.stage = 1
				state.traversedDistance += correction
				continue
			}
			state.traversedDistance += advanceDistance
			return
		default:
			state.stage = 0
		}
	}
}

// --- eyebrowControl（EPEyebrowControl：仅图遍历，无眨眼）---
// 参考 parse_eyebrow_controls / init_eyebrow_states / evaluate_eyebrow_control。
// 与 eyeControl 共用 GraphControlState 的最短路径遍历。

type eyebrowControl struct {
	label      string
	enabled    bool
	beginFrame int
	edge       [][2]float64
	node       [][]float64
}

type eyebrowControlState struct {
	graph graphControlState
}

func parseEyebrowControls(meta psbObject) []eyebrowControl {
	var out []eyebrowControl
	for _, raw := range values(meta["eyebrowControl"]) {
		c := object(raw)
		if tag(c["enabled"], 1) == 0 || c["label"] == nil || c["beginFrame"] == nil {
			continue
		}
		out = append(out, eyebrowControl{
			label:      text(c["label"]),
			enabled:    true,
			beginFrame: tag(c["beginFrame"], 0),
			edge:       parseGraphEdges(c["edge"]),
			node:       parseGraphNodes(c["node"]),
		})
	}
	return out
}

func initEyebrowStates(controls []eyebrowControl) []eyebrowControlState {
	out := make([]eyebrowControlState, len(controls))
	for i, c := range controls {
		out[i] = eyebrowControlState{graph: newGraphControlState(float64(c.beginFrame))}
	}
	return out
}

// evaluateEyebrowControl 推进图遍历并返回本帧值（由调用方写入 effective）。
func evaluateEyebrowControl(control *eyebrowControl, state *eyebrowControlState, deltaTicks float64) float64 {
	if !control.enabled {
		return state.graph.current
	}
	advanceGraphControl(control.edge, control.node, &state.graph, deltaTicks)
	return state.graph.current
}

// evaluateEyeControl 推进眨眼状态机与视线图，并写出本帧眼睛开合值。
func evaluateEyeControl(control *eyeControl, state *eyeControlState, deltaTicks float64) {
	if !control.enabled {
		return
	}
	advanceGraphControl(control.edge, control.node, &state.graph, deltaTicks)

	begin := float64(control.beginFrame)
	end := float64(control.endFrame)
	for i := 0; i < 8; i++ {
		switch state.blinkState {
		case eyeBlinkIdle:
			if control.blinkEnabled && int(state.blinkFrame) == control.beginFrame {
				state.blinkTimer -= deltaTicks
				if state.blinkTimer <= 0 {
					state.blinkState = eyeBlinkClosing
					continue
				}
			}
		case eyeBlinkClosing:
			if math.Abs(control.blinkFrameCount) > eyeFloatEpsilon {
				state.blinkFrame += (end - begin) * (2.5 * deltaTicks / control.blinkFrameCount)
			} else {
				state.blinkFrame = end
			}
			if state.blinkFrame >= end {
				state.blinkFrame = end
				state.blinkTimer = control.blinkFrameCount / 5
				state.blinkState = eyeBlinkClosedHold
				continue
			}
		case eyeBlinkClosedHold:
			state.blinkTimer -= deltaTicks
			if state.blinkTimer <= 0 {
				state.blinkState = eyeBlinkOpening
				state.blinkTimer = nativeRandomRange(control.blinkIntervalMin, control.blinkIntervalMax)
				continue
			}
		case eyeBlinkOpening:
			if math.Abs(control.blinkFrameCount) > eyeFloatEpsilon {
				state.blinkFrame -= (end - begin) * (2.5 * deltaTicks / control.blinkFrameCount)
			} else {
				state.blinkFrame = begin
			}
			if state.blinkFrame <= begin {
				state.blinkFrame = begin
				state.blinkState = eyeBlinkIdle
				continue
			}
		}
		break
	}

	graphValue := state.graph.current
	output := graphValue
	if graphValue >= begin && graphValue <= end && math.Abs(end-begin) > eyeFloatEpsilon {
		output = graphValue + (state.blinkFrame-begin)*(end-graphValue)/(end-begin)
	}
	state.output = output
}
