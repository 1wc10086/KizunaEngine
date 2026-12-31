// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"math"
	"strconv"
)

// StepFrameModel (sub_103552F0) resolves the type-6 clock and direction
// after the motion's own transforms. Nested MMotionPlayers have independent
// lookup scopes. Eluna exposes the resulting Model state; the Siglus 2D
// renderer does not submit type-6 geometry.

const model3DEpsilon32 = 1.1920929e-07 // f32::EPSILON，与参考阈值一致。

// layerKindModel 是 type-6 Model 层；sceneModel.warnings 以层类型为键。
const layerKindModel = 6

// HasModelLayers 报告模型是否含 type-6 Model 层。宿主可据此决定是否创建
// 3D 后端；Siglus 解析路径把它记在 sceneModel.hasModelLayers，YU-RIS 路径
// 仍以 warnings 标记（行为不变）。
func (p *Player) HasModelLayers() bool {
	if p.model == nil {
		return false
	}
	if p.model.hasModelLayers {
		return true
	}
	_, ok := p.model.warnings[layerKindModel]
	return ok
}

// --- 帧载荷 ---

// model3dFrame 是 type-6 帧的 model 对象（native frame+208）。
type model3dFrame struct {
	looped          bool
	directionType   int
	directionTarget string
	timeOffsetTicks float64
	// motionDirectionType 是同一 content 中 motion.dt（native 缺省 1）。
	// eluna 只在 motion.dt==3 时生成路径切线，Model pass 的 dt==3 再消费它；
	// 两个 dt 各自独立，不能互相替代。
	motionDirectionType int
}

// parseModel3DFrame 解析 content.model；nil 表示该帧没有 model 载荷
// （参考 `if let Some(model) = content.field("model")` 不成立）。
func parseModel3DFrame(content psbObject) *model3dFrame {
	raw, ok := content["model"]
	if !ok || raw == nil {
		return nil
	}
	model := object(raw)
	f := &model3dFrame{
		looped:              boolLikeField(model, "loop", false),
		directionType:       tag(model["dt"], 0),
		directionTarget:     text(model["dtgt"]),
		timeOffsetTicks:     number(model["timeOffset"], 0),
		motionDirectionType: 1,
	}
	if motion := object(content["motion"]); motion != nil {
		f.motionDirectionType = tag(motion["dt"], 1)
	}
	return f
}

// --- StepFrameModel 纯函数 pass ---

// model3dRuntimeState 对应 eluna EmoteModelRuntimeState（emote.rs:518）。
type model3dRuntimeState struct {
	localTimeTicks  float64
	looped          bool
	directionType   int
	direction       *[3]float64
	directionTarget string
}

// model3dScopeLayer 是一个 MMotionPlayer 作用域内一层的快照。
// 只有 frame 非 nil 的层是 type-6 模型层；其余层仅为 dt=4 的目标查找存在。
//   - path：authored 路径（motionLayerPose.path），dt=4 的 target 匹配用；
//   - slot：结构路径（motionLayerPose.slot），previous 位置的键，粒子多实例
//     也靠它区分。Rust 的 previous_positions 以 path 为键；Go 改用 slot，
//     因为 authored label 可重复（参考自身也注明 label 不是唯一身份）。
//   - raw：post-Anchor、pre-MeshChain 的 model 空间合成位置
//     （motionLayerPose.context.position() 减去视图平移）。
type model3dScopeLayer struct {
	path        string
	slot        string
	label       string
	hasLabel    bool
	raw         [3]float64
	z           float64
	opacity     float64
	plane       int
	visible     bool
	frameStart  float64
	frame       *model3dFrame
	pathTangent *[3]float64
	source      string
	icon        string
}

// model3dResolved 是某层在 pass 后的 runtime；Index 指回输入切片。
type model3dResolved struct {
	Index   int
	Runtime model3dRuntimeState
}

// resolveModel3DScope 是 apply_model_specialized_pass 的逐式移植。
// previous 以 slot 为键（上一场景的 raw 位置），可为 nil（首帧 → dt=2 无方向）。
func resolveModel3DScope(layers []model3dScopeLayer, motionTimeTicks float64, previous map[string][3]float64) []model3dResolved {
	out := make([]model3dResolved, 0, len(layers))
	for i := range layers {
		in := &layers[i]
		if in.frame == nil || !in.visible {
			continue
		}
		// 新选中的 model 帧把时钟初始化为 currentMotionTime - frameStart +
		// timeOffset；后续 tick 加 player delta。单调 StepFrame 下两者等价。
		local := motionTimeTicks - in.frameStart + in.frame.timeOffsetTicks
		local = model3DFinite(local, 0)
		runtime := model3dRuntimeState{
			localTimeTicks: local,
			looped:         in.frame.looped,
			directionType:  in.frame.directionType,
		}
		if in.frame.directionTarget != "" {
			runtime.directionTarget = in.frame.directionTarget
		}
		switch in.frame.directionType {
		case 2:
			// dt=2：layer+108 raw 的“当前减上一帧”精确位移。
			if local != 0 {
				if prev, ok := previous[in.slot]; ok {
					delta := [3]float64{
						in.raw[0] - prev[0],
						in.raw[1] - prev[1],
						in.raw[2] - prev[2],
					}
					runtime.direction = &delta
				}
			}
		case 3:
			// dt=3：StepLayer 生成的两点路径差，原样保留，不要归一化成角度。
			if in.pathTangent != nil {
				tangent := *in.pathTangent
				runtime.direction = &tangent
			}
		case 4:
			// dt=4：target 的 +612..620 减去本层 raw 合成 XYZ。
			if target, ok := findModel3DTarget(layers, in.frame.directionTarget); ok {
				delta := [3]float64{
					target[0] - in.raw[0],
					target[1] - in.raw[1],
					target[2] - in.raw[2],
				}
				runtime.direction = &delta
			}
		}
		out = append(out, model3dResolved{Index: i, Runtime: runtime})
	}
	return out
}

// findModel3DTarget 复刻 find_layer_state_position(raw=true)：作用域内首个
// label 或 path 等于 target 的层，取其 raw 位置。
func findModel3DTarget(layers []model3dScopeLayer, target string) ([3]float64, bool) {
	for i := range layers {
		in := &layers[i]
		if (in.hasLabel && in.label == target) || in.path == target {
			return in.raw, true
		}
	}
	return [3]float64{}, false
}

// model3DFinite 是 finite_or：NaN/Inf 回退。
func model3DFinite(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

// --- 坐标路径（MBeziersPathEntity）与切线 ---

// model3DNumberList 读取 PSB 数值列表；任何非数值项使整个列表失败
// （对应 Rust `as_f32()` 链式 Option）。
func model3DNumberList(v any) ([]float64, bool) {
	items := values(v)
	if items == nil {
		return nil, false
	}
	out := make([]float64, len(items))
	for i, item := range items {
		n := number(item, math.NaN())
		if math.IsNaN(n) {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

// model3DSpline 解析 x/y/p 三段（easing_piece_values）。
func model3DSpline(piece psbObject) (spline, bool) {
	xs, okX := model3DNumberList(piece["x"])
	ys, okY := model3DNumberList(piece["y"])
	ps, okP := model3DNumberList(piece["p"])
	if !okX || !okY || !okP || len(xs) < 2 || len(xs) != len(ys) || len(xs) != len(ps) {
		return spline{}, false
	}
	for i := 1; i < len(xs); i++ {
		if !(xs[i] > xs[i-1]) {
			return spline{}, false
		}
	}
	return spline{x: xs, y: ys, p: ps}, true
}

// model3DEvalSpline 是 evaluate_native_easing_piece 的逐式移植
// （sub_10397990/sub_1034A4B0 的三次样条二阶导表示）。
func model3DEvalSpline(p spline, x float64) float64 {
	interval := 0
	for interval+1 < len(p.x)-1 && x > p.x[interval+1] {
		interval++
	}
	for interval > 0 && x < p.x[interval] {
		interval--
	}
	x0, x1 := p.x[interval], p.x[interval+1]
	h := x1 - x0
	if math.IsNaN(h) || math.IsInf(h, 0) || math.Abs(h) <= model3DEpsilon32 {
		return p.y[interval]
	}
	u := (x - x0) / h
	oneMinusU := 1 - u
	cubicU := u*u*u - u
	cubicV := oneMinusU*oneMinusU*oneMinusU - oneMinusU
	linear := oneMinusU*p.y[interval] + u*p.y[interval+1]
	return linear + h*h*(cubicU*p.p[interval+1]+cubicV*p.p[interval])/6
}

// model3DSplineClamped 是 evaluate_native_spline_piece_clamped：区间外取端点。
func model3DSplineClamped(p spline, x float64) float64 {
	if x <= p.x[0] {
		return p.y[0]
	}
	if x >= p.x[len(p.x)-1] {
		return p.y[len(p.y)-1]
	}
	return model3DEvalSpline(p, x)
}

// evaluateModel3DPath 是 evaluate_native_beziers_path 的移植。返回采样得到的
// 贝塞尔点 [u,v]（不是参数 t）。
func evaluateModel3DPath(path psbObject, t float64) ([2]float64, bool) {
	if path == nil {
		return [2]float64{}, false
	}
	pathX, okX := model3DNumberList(path["x"])
	pathY, okY := model3DNumberList(path["y"])
	times, okT := model3DNumberList(path["t"])
	splines := values(path["s"])
	if !okX || !okY || !okT || len(times) < 2 || len(splines) == 0 {
		return [2]float64{}, false
	}
	segments := len(times) - 1
	if len(splines) < segments {
		return [2]float64{}, false
	}
	required := segments*3 + 1
	if len(pathX) < required || len(pathY) < required {
		return [2]float64{}, false
	}
	// sub_10349D50 的缓存段索引；单次求值时无状态选择等价。
	segment := 0
	for segment+1 < segments && t > times[segment+1] {
		segment++
	}
	for segment > 0 && times[segment] > t {
		segment--
	}
	t0, t1 := times[segment], times[segment+1]
	span := t1 - t0
	local := 0.0
	if !math.IsNaN(span) && !math.IsInf(span, 0) && math.Abs(span) > model3DEpsilon32 {
		local = (t - t0) / span
	}
	piece, ok := model3DSpline(object(splines[segment]))
	if !ok {
		return [2]float64{}, false
	}
	u := model3DSplineClamped(piece, local)
	v := 1 - u
	b0, b1 := v*v*v, 3*v*v*u
	b2, b3 := 3*v*u*u, u*u*u
	base := segment * 3
	return [2]float64{
		b0*pathX[base] + b1*pathX[base+1] + b2*pathX[base+2] + b3*pathX[base+3],
		b0*pathY[base] + b1*pathY[base+1] + b2*pathY[base+2] + b3*pathY[base+3],
	}, true
}

// interpolateModel3DCoordinate 是 interpolate_native_coordinate 的移植：
// 无 cp 或路径无效时逐分量线性插值；有 cp 时在 xy（plane 0）或 xz（plane 1）
// 平面内按贝塞尔点旋转，另一轴仍线性。
func interpolateModel3DCoordinate(start, end [3]float64, t float64, plane int, cp psbObject) [3]float64 {
	if start == end {
		return start
	}
	point, ok := evaluateModel3DPath(cp, t)
	if !ok {
		return [3]float64{
			lerp(start[0], end[0], t),
			lerp(start[1], end[1], t),
			lerp(start[2], end[2], t),
		}
	}
	u, v := point[0], point[1]
	if plane == 0 {
		dx, dy := end[0]-start[0], end[1]-start[1]
		return [3]float64{
			start[0] + dx*u - dy*v,
			start[1] + dy*u + dx*v,
			lerp(start[2], end[2], t),
		}
	}
	dx, dz := end[0]-start[0], end[2]-start[2]
	return [3]float64{
		start[0] + dx*u - dz*v,
		lerp(start[1], end[1], t),
		start[2] + dz*u + dx*v,
	}
}

// model3DPathTangent 复刻 sub_10355BF0 的方向模式 3 采样：在 t 与 t+0.0001
// 处各求一次坐标路径（接近键尾时把对偶回退到 [1-0.0001,1]），返回两点差。
// coordEase 是该帧的 ccc 缓动（空曲线为恒等）。
func model3DPathTangent(start, end [3]float64, t float64, plane int, cp psbObject, coordEase easeCurve) *[3]float64 {
	t0, t1 := t, t+0.0001
	if t1 >= 1 {
		t1 = 1
		t0 = 1 - 0.0001
	}
	// frame_easing 先 finite_or 再 clamp。
	eased := func(x float64) float64 {
		return coordEase.at(bounded(model3DFinite(x, 0), 0, 1))
	}
	p0 := interpolateModel3DCoordinate(start, end, eased(t0), plane, cp)
	p1 := interpolateModel3DCoordinate(start, end, eased(t1), plane, cp)
	tangent := [3]float64{p1[0] - p0[0], p1[1] - p0[1], p1[2] - p0[2]}
	return &tangent
}

// model3DTangentForSample 供 poseLayer.sample 使用：cur/next 是相邻键的
// 未插值状态，t 是已做 unit 截断与 clamp 的插值系数。
func model3DTangentForSample(cur, next poseState, t float64, plane int, cp psbObject, coordEase easeCurve) *[3]float64 {
	return model3DPathTangent(
		[3]float64{cur.x, cur.y, cur.z},
		[3]float64{next.x, next.y, next.z},
		t, plane, cp, coordEase,
	)
}

// --- 宿主侧输出 ---

// Model3DTicksPerSecond 是 E-mote 时间轴 tick 速率（1 tick = 1/60 秒，
// Player.Advance 亦以该单位推进）。
const Model3DTicksPerSecond = 60

// Model3DFrame 是一次 StepFrameModel 的最终结果加上层的摆放信息。
// 参考 renderer 不绘制它；宿主 3D 后端可以消费。LocalTimeTicks 是未回绕的
// 模型时钟（tick），Looped 交给后端按自身片段时长处理回绕：参考 pass 本身
// 不做任何回绕。
type Model3DFrame struct {
	Path    string
	Slot    string
	Label   string
	Raw     [3]float64
	Z       float64
	Opacity float64
	Plane   int
	Source  string
	Icon    string

	LocalTimeTicks  float64
	Looped          bool
	DirectionType   int
	Direction       *[3]float64
	DirectionTarget string
}

// Model3DBackend 是宿主可选的 type-6 3D 后端。参考实现里不存在这样的后端，
// 所以接口刻意保持最小：宿主决定资源加载、相机与绘制。
type Model3DBackend interface {
	Model3DFrame(frame Model3DFrame)
}

// --- 每 Player 运行时状态 ---

type model3dScope struct {
	start int
	time  float64
}

type model3dEntry struct {
	layer model3dScopeLayer
}

// model3dState 是 Player 的 type-6 运行时。零值可用；方法均为 nil 安全，
// 因而 YU-RIS 玩家（字段为 nil）不产生任何开销或行为变化。
type model3dState struct {
	previous        map[string][3]float64 // 上一次 commit 时整场景的 raw 位置（slot 键）
	pending         map[string][3]float64 // 本次行走写入、下一次 commit 生效
	scopes          []model3dScope
	entries         []model3dEntry
	resolved        []Model3DFrame
	backend         Model3DBackend
	hasPendingFrame bool
}

func newModel3DState() *model3dState {
	return &model3dState{
		previous: make(map[string][3]float64),
		pending:  make(map[string][3]float64),
	}
}

// cloneModel3DState 供 Player.Fork：只复制跨帧状态，不复制作用域/输出。
func cloneModel3DState(src *model3dState) *model3dState {
	if src == nil {
		return nil
	}
	return &model3dState{
		previous:        cloneModel3DPositions(src.previous),
		pending:         cloneModel3DPositions(src.pending),
		backend:         src.backend,
		hasPendingFrame: src.hasPendingFrame,
	}
}

func cloneModel3DPositions(in map[string][3]float64) map[string][3]float64 {
	if in == nil {
		return nil
	}
	out := make(map[string][3]float64, len(in))
	for key, position := range in {
		out[key] = position
	}
	return out
}

// beginFrame replaces the pending snapshot. Multiple evaluations at the
// same host tick still compare against the last committed frame.
func (s *model3dState) beginFrame() {
	if s == nil {
		return
	}
	s.entries = s.entries[:0]
	s.resolved = s.resolved[:0]
	s.scopes = s.scopes[:0]
	clear(s.pending)
	s.hasPendingFrame = true
}

// beginScope 进入一个 MMotionPlayer 作用域。调用方紧接着记全该作用域的
// pose.layers 并立即 endScope()，因此各作用域互不重叠（等价 scope_end 在
// nested 之前捕获）。pending 跨同一帧的各个 scope 累积。
func (s *model3dState) beginScope(motionTimeTicks float64) {
	if s == nil {
		return
	}
	s.scopes = append(s.scopes, model3dScope{start: len(s.entries), time: motionTimeTicks})
}

// note 记录一层（按遍历顺序，即 Rust layer_states 的 preorder）。
func (s *model3dState) note(layer model3dScopeLayer) {
	if s == nil {
		return
	}
	if layer.slot == "" {
		layer.slot = layer.path
	}
	if layer.slot == "" {
		layer.slot = "#" + strconv.Itoa(len(s.entries))
	}
	if layer.path == "" {
		layer.path = layer.slot
	}
	s.entries = append(s.entries, model3dEntry{layer: layer})
	if s.pending == nil {
		s.pending = make(map[string][3]float64)
	}
	s.pending[layer.slot] = layer.raw
	s.hasPendingFrame = true
}

// noteLayer 是 motionLayerPose 的适配器。依赖共享文件中的两个字段：
// poseState.model（见 parseModel3DFrame）与 poseSample.pathTangent。
//
// viewX/viewY 是根 poseContext 的视图平移，用于把 canvas 坐标还原为参考的
// model 空间 raw_position（context.position() 含该平移）；传入已还原的
// copy 坐标时传 0/0。
//
// visible 与 eluna layer_state.visible 对齐（base_visible &&
// opacity_multiplier > 0）：Go 用 context.alpha > 0，父链不透明度已累积。
// type-0 HOLD 帧不因 frame type 被排除：sample 已回退到上一非 hold 键的解码
// 状态（含 model 载荷与 opa），参考的 specialized_frame 同样是 held 状态；
// 只有 held opa/父链为 0 才不可见。
func (s *model3dState) noteLayer(frame *motionLayerPose, viewX, viewY float64) {
	if s == nil || frame == nil {
		return
	}
	position := frame.context.position()
	s.note(model3dScopeLayer{
		path:        frame.path,
		slot:        frame.slot,
		label:       frame.layer.label,
		hasLabel:    frame.layer.hasLabel,
		raw:         [3]float64{position[0] - viewX, position[1] - viewY, position[2]},
		z:           frame.context.z,
		opacity:     frame.context.alpha,
		plane:       frame.layer.plane,
		visible:     frame.context.alpha > 0,
		frameStart:  frame.sample.start,
		frame:       frame.sample.state.model,
		pathTangent: frame.sample.pathTangent,
		source:      frame.sample.state.source,
		icon:        frame.sample.state.icon,
	})
}

// endScope 退出作用域并按该作用域时间解析 [start, end) 的条目。作用域立即
// 收尾（nested 尚未追加），所以父 pass 只更新自己的层；结果按作用域顺序
// 追加到 resolved。
func (s *model3dState) endScope() {
	if s == nil || len(s.scopes) == 0 {
		return
	}
	scope := s.scopes[len(s.scopes)-1]
	s.scopes = s.scopes[:len(s.scopes)-1]
	if scope.start > len(s.entries) {
		scope.start = len(s.entries)
	}
	layers := make([]model3dScopeLayer, len(s.entries)-scope.start)
	for i := range layers {
		layers[i] = s.entries[scope.start+i].layer
	}
	for _, resolved := range resolveModel3DScope(layers, scope.time, s.previous) {
		layer := &layers[resolved.Index]
		s.resolved = append(s.resolved, Model3DFrame{
			Path: layer.path, Slot: layer.slot, Label: layer.label, Raw: layer.raw,
			Z: layer.z, Opacity: layer.opacity, Plane: layer.plane,
			Source: layer.source, Icon: layer.icon,
			LocalTimeTicks: resolved.Runtime.localTimeTicks, Looped: resolved.Runtime.looped,
			DirectionType: resolved.Runtime.directionType, Direction: resolved.Runtime.direction,
			DirectionTarget: resolved.Runtime.directionTarget,
		})
	}
}

// commit 把最近一次行走的位置发布为下一帧的 previous（dt=2 的上一场景）。
// 必须每帧恰好调用一次（Advance 推进之后），不要在两次同时间 rebuild 之间
// 调用，否则第二次 rebuild 会看到零位移。
func (s *model3dState) commit() {
	if s == nil || !s.hasPendingFrame {
		return
	}
	s.hasPendingFrame = false
	old := s.previous
	s.previous = s.pending
	if old == nil {
		old = make(map[string][3]float64, len(s.previous))
	}
	clear(old)
	s.pending = old
}

// frames 返回本次行走解析出的 type-6 runtime（作用域顺序）。
func (s *model3dState) frames() []Model3DFrame {
	if s == nil {
		return nil
	}
	frames := append([]Model3DFrame(nil), s.resolved...)
	for i := range frames {
		if direction := frames[i].Direction; direction != nil {
			copy := *direction
			frames[i].Direction = &copy
		}
	}
	return frames
}

func (s *model3dState) outputCount() int {
	if s == nil {
		return 0
	}
	return len(s.resolved)
}

func (s *model3dState) truncateOutput(count int) {
	if s != nil {
		s.resolved = s.resolved[:count]
	}
}

func (s *model3dState) setBackend(backend Model3DBackend) {
	if s == nil {
		return
	}
	s.backend = backend
}

// flush 把最终 runtime 推送给宿主后端；宿主可在 Render 之后调用。
func (s *model3dState) flush() {
	if s == nil || s.backend == nil {
		return
	}
	for _, frame := range s.frames() {
		s.backend.Model3DFrame(frame)
	}
}
