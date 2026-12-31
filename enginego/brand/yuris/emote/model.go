// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"fmt"
	"sort"
)

const (
	maxSceneDepth = 96
	maxModelNodes = 32768
	maxFrameKeys  = 262144
	maxDrawItems  = 4096
	// layerKindFeedback 是 type-10 Feedback 层；sceneModel.warnings 以层类型为
	// 键，故可用它判断模型是否含 feedback 层（供 Siglus 入口启用反馈）。
	layerKindFeedback = 10
)

type motionKey struct{ object, name string }

type motion struct {
	layers     []*poseLayer
	priority   []motionPriority
	layerCount int
	last       float64
	loop       float64
	dynamic    bool
}

type poseLayer struct {
	kind, inherit, plane, stencil, rank int
	order                               [4]int
	label                               string
	hasLabel                            bool
	param                               *motionParameter
	clip                                [4]float64
	haveClip                            bool
	frames                              []poseKey
	children                            []*poseLayer
	// Siglus 网格变形元数据（YU-RIS 不解析，保持零值）。
	// meshCombine：StepFrameMeshChain 折叠标志（deform.go
	// advanceNativeMeshCombineChain 明确定义）；true 时活动子节点把
	// candidateStart 起的同 transform/domain 祖先链折叠为一条。
	meshTransform int
	meshCombine   bool
	meshSyncChild int
	// Siglus meshCombinator 解析结果（仅 Siglus 解析路径填入；YU-RIS 零值）。
	// meshDiv/hasMeshDiv 是本层 authored meshDivision（eluna 解析口径），
	// 运行时与祖先继承细分合并；combinators 是按 authored 顺序（含坏条目
	// 占位）的 combinatorList，RawMesh 已在解析期解码。
	meshDiv         [2]int
	hasMeshDiv      bool
	meshLayerDomain *[4]float64
	combinators     []meshCombinatorEntry
	// paramKeyPresent：parameterize 对象带 id/key/name 字符串字段（含空串），
	// 供 combinator 首条 self/child 分路区分「有参数化但无名」。
	paramKeyPresent bool
	// kind==10 Feedback：授权 screenBounds（模型坐标，left/top/right/bottom）。
	feedbackBounds    [4]float64
	hasFeedbackBounds bool
	// type-12 composite mask owner：stencilCompositeMaskLayerList 的源层标签。
	compositeMask            []string
	anchorMode               int
	particle                 *particleConfig
	joinTarget               bool
	motionIndependentInherit bool
	// shapeKind 是 type-1 Shape 的授权判别字段（native layerInfo+740，
	// eluna shape_kind）。仅 Siglus 解析路径填入。
	shapeKind int
	// groundCorrection 是 native groundCorrection 标志：宿主几何回调只对
	// 这些层运行。
	groundCorrection bool
	// hasPlane 记录 coordinate 字段是否存在：groundCorrection 请求保留
	// 参考 Option<i64> 的缺失语义，而其它消费者仍按缺省 0 平面。
	hasPlane bool
}

type motionParameter struct {
	name                  string
	begin, end, divisions float64
	integer               bool
}

type poseKey struct {
	at, unit float64
	kind     int
	previous int // last non-hold key; avoids walking a long run of empty keys
	state    poseState
	ease     [5]easeCurve
	// wcc：type-12 stencil wipe 的 threshold/softness 插值缓动。
	wipeEase  easeCurve
	modelPath psbObject
}

type poseState struct {
	x, y, z, opacity, timeOffset float64
	linear                       linearPose
	colors                       [4]uint32
	blend                        int
	source, icon                 string
	mesh                         *bezierPatch
	anchorTarget                 string
	hasAnchorTarget              bool
	clipOffset                   [2]float64
	particle                     *particleFrame
	model                        *model3dFrame
	// frameOffset 是当前帧 ox/oy（native frame_offset）：type-7 边界与
	// Shape case 3 的 quad 原点都消费它。
	frameOffset [2]float64
	// motion 是 frame content 的 motion 载荷（嵌套 motion 方向 dt/dofst/
	// docmpl/dtgt）。仅 Siglus 解析路径填入；directionType 缺省 1。
	motion motionFramePayload
	// camera 是 type-5 Camera 载荷（fov/target）。StepLayer 只插值 fov。
	camera *cameraFrameState
	// kind==10 feedback.timespan（逐帧插值由 sample 的调用方处理；此处为当前键值）。
	feedbackTimespan    float64
	hasFeedbackTimespan bool
	// stencil wipe（type-12 授权字段；scale/bias 已按参考公式展开，
	// threshold/softness 保留用于逐帧缓动插值）。
	wipeEnabled   bool
	wipeReverse   bool
	wipeScale     float64
	wipeBias      float64
	wipeThreshold float64
	wipeSoftness  float64
	hasWipe       bool
}

type linearPose struct {
	sx, sy, angle, shx, shy float64
	flipX, flipY            bool
}

type bezierPatch struct {
	xy     [16][2]float64
	nx, ny int
	// domain 是 meshSyncChild/网格链使用的归一化局部域
	// [-originX,-originY,width,height]；nil 表示未授权。
	domain *[4]float64
}

type sceneModel struct {
	base        motionKey
	motions     map[motionKey]*motion
	byName      map[string]motionKey
	parameters  map[string]float64
	warnings    map[int]struct{}
	easing      []easeCurve
	nodes, keys int
	// stencilClip gates stencilType mask clipping in the rasterizer
	// (Siglus players opt in via Player.SetStencilClipEnabled; the
	// default false keeps YU-RIS rendering byte-identical). It lives on
	// the shared model because Player.Fork shares the model pointer.
	stencilClip bool
	// siglus 标记该模型是否走 Siglus 专用行为（网格细分上限、meshSync 等）。
	// 由 newPlayer 在解析后写入；YU-RIS 保持 false，行为不变。
	siglus bool
	// parseCombinators/combinatorResources 只在 Siglus 解析入口开启（newPlayer
	// 的 Siglus 分支在 parse 前以专属入口调用）；YU-RIS 的 parseScene 全程
	// 不填 combinator，帧网格细分钳制等既有行为也不受解析顺序影响。
	parseCombinators    bool
	combinatorResources [][]byte
	badCombinators      int
	hasAnchorLayers     bool
	hasParticleLayers   bool
	hasModelLayers      bool
}

func parseScene(root psbObject) (*sceneModel, error) {
	return parseSceneMode(root, nil, false)
}

// parseSceneSiglus 是 Siglus 专用入口：解析期按 Document.Resources 解码
// meshCombinator 的 RawMesh 资源并注册其变量。m.siglus 仍由 newPlayer 在
// 解析后写入，与 YU-RIS 共用同一解析顺序（帧网格钳制行为不变）。
func parseSceneSiglus(root psbObject, resources [][]byte) (*sceneModel, error) {
	return parseSceneMode(root, resources, true)
}

func parseSceneMode(root psbObject, resources [][]byte, siglusParse bool) (*sceneModel, error) {
	m := &sceneModel{
		motions: make(map[motionKey]*motion), byName: make(map[string]motionKey),
		parameters: make(map[string]float64), warnings: make(map[int]struct{}),
	}
	if siglusParse {
		m.parseCombinators = true
		m.combinatorResources = resources
	}
	for _, curve := range values(root["easing"]) {
		if len(m.easing) == 4096 {
			return nil, fmt.Errorf("emote: too many easing curves")
		}
		m.easing = append(m.easing, readEasing(curve))
	}
	meta := object(root["metadata"])
	base := object(meta["base"])
	m.base = motionKey{text(base["chara"]), text(base["motion"])}
	table := object(root["object"])
	objects := sortedKeys(table)
	if len(objects) == 0 {
		return nil, fmt.Errorf("emote: missing motion objects")
	}
	if m.base.object == "" {
		m.base.object = objects[0]
		if table["all_parts"] != nil {
			m.base.object = "all_parts"
		}
	}
	for _, name := range objects {
		entries := object(object(table[name])["motion"])
		for _, label := range sortedKeys(entries) {
			if len(m.motions) >= maxModelNodes {
				return nil, fmt.Errorf("emote: too many motions")
			}
			key := motionKey{name, label}
			def := object(entries[label])
			cur := &motion{last: number(def["lastTime"], 0), loop: number(def["loopTime"], -1)}
			rank := 0
			var last float64
			for _, node := range values(def["layer"]) {
				layer, end, err := m.parseLayer(object(node), values(def["parameter"]), 0, &rank)
				if err != nil {
					return nil, err
				}
				cur.layers = append(cur.layers, layer)
				last = max(last, end)
				cur.dynamic = cur.dynamic || layer.timeDriven()
			}
			cur.layerCount = rank
			if siglusParse {
				cur.priority = parseMotionPriority(values(def["priority"]), rank)
				cur.dynamic = cur.dynamic || len(cur.priority) > 1
			}
			if cur.last <= 0 {
				cur.last = last
			}
			m.motions[key] = cur
			if name == m.base.object && m.base.name == "" {
				m.base.name = label
			}
			if _, exists := m.byName[label]; !exists || name == m.base.object {
				m.byName[label] = key
			}
			m.byName[name+"/"+label] = key
		}
	}
	if m.motions[m.base] == nil || len(m.motions[m.base].layers) == 0 {
		return nil, fmt.Errorf("emote: missing base motion")
	}
	return m, nil
}

func (l *poseLayer) timeDriven() bool {
	if l.param == nil && len(l.frames) > 1 || l.kind == 3 {
		// A constant layer can host a child motion with its own timeline.
		return true
	}
	for _, child := range l.children {
		if child.timeDriven() {
			return true
		}
	}
	return false
}

func sortedKeys(m psbObject) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *sceneModel) parseLayer(data psbObject, params []any, depth int, rank *int) (*poseLayer, float64, error) {
	m.nodes++
	if depth >= maxSceneDepth || m.nodes > maxModelNodes {
		return nil, 0, fmt.Errorf("emote: scene layer limit exceeded")
	}
	l := &poseLayer{
		kind: tag(data["type"], 0), inherit: tag(data["inheritMask"], 0),
		plane: tag(data["coordinate"], 0), stencil: tag(data["stencilType"], 0),
		label: text(data["label"]), rank: *rank, order: [4]int{0, 3, 2, 1},
		meshTransform: tag(data["meshTransform"], 0),
		meshCombine:   number(data["meshCombine"], 0) != 0,
		meshSyncChild: tag(data["meshSyncChildMask"], 0),
	}
	*rank++
	_, l.hasLabel = data["label"].(string)
	_, l.hasPlane = data["coordinate"]
	l.groundCorrection = tag(data["groundCorrection"], 0) != 0
	if m.parseCombinators && l.kind == 1 {
		l.shapeKind = tag(data["shape"], 0)
	}
	if m.parseCombinators && l.kind == 3 {
		l.motionIndependentInherit = tag(data["motionIndependentLayerInherit"], 0) != 0
	}
	if m.parseCombinators && l.kind == 9 {
		l.anchorMode = tag(data["anchor"], 0)
		m.hasAnchorLayers = true
	}
	if m.parseCombinators && l.kind == 4 {
		l.particle = parseParticleConfig(data)
		l.joinTarget = tag(data["joinTarget"], 0) != 0
		m.hasParticleLayers = true
	}
	if m.parseCombinators && l.kind == layerKindModel {
		m.hasModelLayers = true
	}
	if l.kind == 10 || l.stencil != 0 || !m.parseCombinators && (l.kind == 4 || l.kind == layerKindModel || l.kind == 9) {
		m.warnings[l.kind] = struct{}{}
	}
	if order := values(data["transformOrder"]); len(order) == 4 {
		var used uint8
		var candidate [4]int
		for i, v := range order {
			n := tag(v, -1)
			if n < 0 || n > 3 {
				break
			}
			used |= 1 << n
			candidate[i] = n
		}
		if used == 15 {
			l.order = candidate
		}
	}
	if parameter := data["parameterize"]; parameter != nil {
		def := object(parameter)
		if i := tag(parameter, -1); def == nil && i >= 0 && i < len(params) {
			def = object(params[i])
		}
		for _, k := range []string{"id", "key", "name"} {
			if _, isStr := def[k].(string); isStr {
				l.paramKeyPresent = true
				break
			}
		}
		p := &motionParameter{
			name: firstText(def, "id", "key", "name"), begin: firstNumber(def, 0, "rangeBegin", "min"),
			end: firstNumber(def, 1, "rangeEnd", "max"), divisions: number(def["division"], 1),
			integer: number(def["discretization"], 0) != 0,
		}
		l.param = p
		if p.name != "" {
			if _, ok := m.parameters[p.name]; !ok {
				m.parameters[p.name] = number(def["default"], 0)
			}
		}
	}
	// Siglus meshCombinator：解析期解码 RawMesh 并注册变量（collect_mesh_
	// combinator_variables 口径：名取 id|key|name|label 首个非空，缺省不覆盖
	// 已注册参数）。YU-RIS 解析路径 parseCombinators 为 false，整块跳过。
	if m.parseCombinators {
		if dx, dy, ok := parseMeshDivisionValue(data["meshDivision"]); ok {
			l.hasMeshDiv = true
			l.meshDiv = [2]int{dx, dy}
		}
		l.meshLayerDomain = layerMeshDomain(data)
		entries, bad := parseMeshCombinators(data, m.combinatorResources)
		l.combinators = entries
		m.badCombinators += bad
		for _, e := range entries {
			if e.varName != "" {
				if _, exists := m.parameters[e.varName]; !exists {
					m.parameters[e.varName] = e.varDefault
				}
			}
		}
	}
	if clip := values(data["screenBounds"]); l.kind == 7 && len(clip) >= 4 {
		l.haveClip = true
		for i := range l.clip {
			l.clip[i] = number(clip[i], 0)
		}
	}
	// kind==10 Feedback owns an object-form screenBounds (left/top/right/bottom).
	if l.kind == 10 {
		if b := object(data["screenBounds"]); b != nil {
			l.feedbackBounds = [4]float64{
				number(b["left"], 0), number(b["top"], 0),
				number(b["right"], 0), number(b["bottom"], 0),
			}
			l.hasFeedbackBounds = true
		}
	}
	// type-12 composite mask owner reads its source layer label list.
	if l.kind == 12 {
		for _, v := range values(data["stencilCompositeMaskLayerList"]) {
			if s := text(v); s != "" {
				l.compositeMask = append(l.compositeMask, s)
			}
		}
	}
	var last float64
	frames := values(data["frameList"])
	m.keys += len(frames)
	if m.keys > maxFrameKeys {
		return nil, 0, fmt.Errorf("emote: too many keyframes")
	}
	for _, frame := range frames {
		f := object(frame)
		c := object(f["content"])
		at, kind := max(0, number(f["time"], 0)), tag(f["type"], 3)
		st := readPose(c)
		if m.parseCombinators {
			// 参考在 evaluate_frame_list 中为每一帧（不只 type-7/Model）
			// 保存 ox/oy、motion 载荷与 camera 载荷。
			st.frameOffset = [2]float64{number(c["ox"], 0), number(c["oy"], 0)}
			if motion := object(c["motion"]); motion != nil {
				st.motion.flags = uint32(number(motion["flags"], 0))
				st.motion.directionType = tag(motion["dt"], 1)
				st.motion.directionOffset = number(motion["dofst"], 0)
				st.motion.offsetComplete = boolLikeField(motion, "docmpl", false)
				st.motion.directionTarget = text(motion["dtgt"])
				st.timeOffset = number(motion["timeOffset"], 0)
			} else if v := c["timeOffset"]; v != nil {
				st.timeOffset = number(v, 0)
			}
			if camera := object(c["camera"]); camera != nil {
				st.camera = &cameraFrameState{fov: number(camera["fov"], 0), target: text(camera["target"])}
			}
		}
		if m.parseCombinators && l.kind == 9 && c["anchor"] != nil {
			st.anchorTarget = text(object(c["anchor"])["target"])
			st.hasAnchorTarget = true
		}
		if m.parseCombinators && l.kind == 7 {
			st.clipOffset = st.frameOffset
		}
		if l.particle != nil {
			if frame, ok := readParticleFrame(c); ok {
				st.particle = &frame
			}
		}
		if m.parseCombinators && l.kind == layerKindModel {
			st.model = parseModel3DFrame(c)
		}
		if tag(data["meshTransform"], 0) == 1 {
			st.mesh = parseContentMeshPatch(c, data["meshDivision"])
			if st.mesh != nil && !m.siglus {
				// YU-RIS 旧路径的细分上限为 32，保持既有光栅行为。
				st.mesh.nx = min(32, max(1, st.mesh.nx))
				st.mesh.ny = min(32, max(1, st.mesh.ny))
			}
			st.mesh = patchWithDomain(st.mesh, parseMeshDomainIcon(text(c["icon"])))
		}
		if l.kind == 7 && !l.haveClip {
			ox, oy := number(c["ox"], 0), number(c["oy"], 0)
			if ox != 0 && oy != 0 {
				l.haveClip = true
				l.clip = [4]float64{-ox, -oy, ox, oy}
			}
		}
		k := poseKey{at: at, unit: firstNumber(c, number(f["ti"], 0), "ti"), kind: kind, state: st}
		if st.model != nil || m.parseCombinators {
			// 参考对任意帧的 cp 都做坐标路径插值；Siglus 全量保留，
			// YU-RIS 仍只在 Model 帧（实际上不会出现）解析。
			k.modelPath = object(c["cp"])
		}
		for i, name := range [...]string{"ccc", "acc", "zcc", "scc", "occ"} {
			if index := tag(c[name], -1); index >= 0 && index < len(m.easing) {
				k.ease[i] = m.easing[index]
			}
		}
		if index := tag(c["wcc"], -1); index >= 0 && index < len(m.easing) {
			k.wipeEase = m.easing[index]
		}
		l.frames = append(l.frames, k)
		last = max(last, at)
	}
	sort.SliceStable(l.frames, func(i, j int) bool { return l.frames[i].at < l.frames[j].at })
	previous := -1
	for i := range l.frames {
		l.frames[i].previous = previous
		if l.frames[i].kind != 0 {
			previous = i
		}
	}
	childLists := [...][]any{values(data["children"]), nil}
	if m.parseCombinators {
		childLists[1] = values(data["layer"])
	}
	for _, list := range childLists {
		for _, child := range list {
			l2, end, err := m.parseLayer(object(child), params, depth+1, rank)
			if err != nil {
				return nil, 0, err
			}
			l.children = append(l.children, l2)
			last = max(last, end)
		}
	}
	return l, last, nil
}

func firstText(def psbObject, keys ...string) string {
	for _, k := range keys {
		if s := text(def[k]); s != "" {
			return s
		}
	}
	return ""
}

func firstNumber(def psbObject, fallback float64, keys ...string) float64 {
	for _, k := range keys {
		if v := def[k]; v != nil {
			return number(v, fallback)
		}
	}
	return fallback
}

func readPose(def psbObject) poseState {
	p := poseState{
		source: text(def["src"]), icon: text(def["icon"]), opacity: bounded(number(def["opa"], 255)/255, 0, 1),
		blend: tag(def["bm"], 16), timeOffset: number(object(def["motion"])["timeOffset"], 0),
		// 参考 DynamicFrameState::default 的 motion dt 缺省为 1。
		motion: motionFramePayload{directionType: 1},
		linear: linearPose{
			sx:    firstNumber(def, 1, "zx", "scale_x", "scaleX", "scale", "zoom"),
			sy:    firstNumber(def, 1, "zy", "scale_y", "scaleY", "scale", "zoom"),
			angle: firstNumber(def, 0, "angle", "rot", "rotation"),
			shx:   number(def["sx"], 0), shy: number(def["sy"], 0),
			flipX: number(def["fx"], 0) != 0, flipY: number(def["fy"], 0) != 0,
		},
	}
	if xyz := values(def["coord"]); len(xyz) >= 3 {
		p.x, p.y, p.z = number(xyz[0], 0), number(xyz[1], 0), number(xyz[2], 0)
	}
	color := uint32(0xffffffff)
	if p.blend&0xf0 != 0 {
		color = 0x808080ff
	}
	list := values(def["color"])
	if len(list) == 1 {
		color = uint32(int64(number(list[0], float64(color))))
	} else if def["color"] != nil && list == nil {
		color = uint32(int64(number(def["color"], float64(color))))
	}
	for i := range p.colors {
		p.colors[i] = color
		if len(list) >= 4 {
			p.colors[i] = uint32(int64(number(list[i], float64(color))))
		}
	}
	// kind==10 Feedback timespan (current key; interpolation is a gap).
	if fb := object(def["feedback"]); fb != nil {
		p.feedbackTimespan = number(fb["timespan"], 0)
		p.hasFeedbackTimespan = true
	}
	// stencil wipe (type-12 authored stc/wrv/wrt/wsf). The reference expands
	// scale/bias from threshold/softness.
	if def["stc"] != nil || def["wrv"] != nil || def["wrt"] != nil || def["wsf"] != nil {
		p.wipeEnabled = boolLikeField(def, "stc", true)
		p.wipeReverse = boolLikeField(def, "wrv", false)
		p.wipeThreshold = number(def["wrt"], 0)
		p.wipeSoftness = number(def["wsf"], 0)
		if p.wipeEnabled {
			p.wipeScale, p.wipeBias = wipeScaleBias(p.wipeThreshold, p.wipeSoftness)
		}
		p.hasWipe = true
	}
	return p
}

// wipeScaleBias expands the native type-12 wipe threshold/softness into the
// shader's scale/bias (eluna StencilWipeFrameState::from_native).
func wipeScaleBias(threshold, softness float64) (float64, float64) {
	scale := 1024 / (1023*softness + 1)
	bias := 1 - (scale+1)*threshold
	return scale, bias
}

// boolLikeField mirrors eluna content_bool_like: a real bool wins, otherwise
// any non-zero integer is true; a missing field yields fallback.
func boolLikeField(def psbObject, name string, fallback bool) bool {
	v := def[name]
	if v == nil {
		return fallback
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return number(v, 0) != 0
}
