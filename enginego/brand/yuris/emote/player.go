// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"fmt"
	"image"
	"maps"
	"math"
	"slices"
	"sort"
)

const (
	maxPlayerPixels = 4 << 20
	maxLiveTracks   = 32
)

// Player is the Go host for a parsed character. The game supplies the clock;
// displaying, capturing or copying a frame never advances a timeline.
type Player struct {
	model       *sceneModel
	atlases     map[string]Atlas
	canvas      *image.NRGBA
	w, h        int
	origin      [2]float64
	baseClock   float64
	base        motionKey
	baseName    string
	visible     bool
	dirty       bool
	vars        map[string]float64
	effective   map[string]float64
	transitions map[string]variableTween
	timelines   map[string]*timeline
	primary     timelineRun
	parallel    []timelineRun
	clamps      []variableClamp
	notes       []string
	draws       []spriteDraw

	// EPEyeControl（自然眨眼）状态。仅 NewSiglusPlayer 解析并启用；
	// YU-RIS 的 NewPlayer 这些字段保持零值，行为完全不变。
	eyeControls []eyeControl
	eyeStates   []eyeControlState
	eyeLabels   map[string]int
	// frameSeq/eyeAdvanced 保证眨眼状态每帧只推进一次（Render 与 Variable
	// 都可能调用 refreshVariables）；frameDelta 是最近一次 Advance 的 dt。
	frameSeq    uint64
	eyeAdvanced uint64
	frameDelta  float64

	// --- Siglus 运行时（仅 NewSiglusPlayer 启用）---
	// 物理/变形/时间推进的参考等价行为全部走 p.siglus 分支；YU-RIS 的
	// NewPlayer 这些字段保持零值，渲染与动画时序不变。
	siglus             bool
	paused             bool
	scale              float64
	coord              [2]float64
	rot                float64
	transformOrderMask uint32
	queuing            bool
	physicsEnabled     bool
	physicsControls    []physicsControl
	bustStates         []bustPhysicsState
	hairStates         []hairPhysicsState
	wind               *windState
	outerForceStates   map[string]*vector2Transition
	outerRot           float64
	outerRotTarget     *variableTween
	prePhysicsOutputs  map[string]float64
	physicsOutputs     map[string]float64
	anchors            []layerAnchor
	motionFrames       map[motionFrameKey]poseSample
	model3d            *model3dState
	particles          particleRuntime
	hairScale          float64
	partsScale         float64
	bustScale          float64
	// Siglus 命令流时间线运行时。
	siglusRuns map[string]*siglusTimelineState
	siglusDiff map[string]map[string]*variableTween
	// eyebrowControl（图遍历，无眨眼）。
	eyebrowControls []eyebrowControl
	eyebrowLabels   map[string]int
	eyebrowStates   []eyebrowControlState
	// mouthControl（口型帧 + talkLabel 缓动）。
	mouthControls   []mouthControl
	mouthStates     []mouthControlState
	mouthLabels     map[string]int
	mouthTalkLabels map[string]int
	// selectorControl / transitionControl（选项切换 + 标量过渡）。仅
	// NewSiglusPlayer 解析；只读定义共享，状态在 Fork 时深拷贝。
	selectorControls   []selectorControl
	selectorStates     []selectorControlState
	selectorLabels     map[string]int
	transitionControls []transitionControl
	transitionStates   []scalarTransitionState
	transitionLabels   map[string]int
	// loopControl（自身 elapsed 的循环插值覆盖）与 mirrorControl。
	loopControls []loopControl
	loopStates   []loopControlState
	// mirrorMetadata 是 metadata.mirror（+390），runtimeMirror 是运行时/用户
	// 开关（+389）；active mirror 为两者 XOR（+388）。
	mirrorControl  *mirrorControlDef
	mirrorMetadata bool
	runtimeMirror  bool
	// E-mote type-10 Feedback 渲染状态（上一帧历史 + 逐层衰减）。由渲染侧
	// feedback.go 惰性初始化；Fork 必须置 nil，避免模板与副本共享可变历史。
	feedback *feedbackPlayerState
	// groundHook 是 groundCorrection 的宿主几何回调；groundPrevious/
	// groundPending 是上一场景与本场景的 raw 层位置（path 键，post-Anchor、
	// pre-MeshChain），供 groundCorrection 与嵌套方向模式 2 使用。
	groundHook     GroundCorrectionHook
	groundPrevious map[string][3]float64
	groundPending  map[string][3]float64
	// shapeFrames/cameraScopes 是最近一次 stencil 场景行走的 type-1/type-5
	// 纯状态输出；rootCameraScope 是根 MMotionPlayer 的作用域根路径。
	shapeFrames     []ShapeFrame
	cameraScopes    []cameraScopeRuntime
	rootCameraScope string
}

func NewPlayer(doc *Document) (*Player, error) {
	return newPlayer(doc, maxAtlasPixels, false)
}

func NewSiglusPlayer(doc *Document) (*Player, error) {
	return newPlayer(doc, 32<<20, true)
}

// newPlayer 的 enableEye 只对 Siglus 打开：解析 metadata.eyeControl 并初始化
// 自然眨眼状态。YU-RIS 走 NewPlayer，保持原行为。
func newPlayer(doc *Document, atlasBudget int, enableEye bool) (*Player, error) {
	if doc == nil {
		return nil, fmt.Errorf("emote: no model")
	}
	var m *sceneModel
	if enableEye {
		// Siglus 专用解析：meshCombinator 的 RawMesh 资源（doc.Resources）在
		// 解析期解码进层结构。YU-RIS 走原 parseScene，combinator 全程零值。
		var err error
		m, err = parseSceneSiglus(doc.Root, doc.Resources)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		m, err = parseScene(doc.Root)
		if err != nil {
			return nil, err
		}
	}
	m.siglus = enableEye
	screen := object(doc.Root["screenSize"])
	w, h := tag(screen["width"], 0), tag(screen["height"], 0)
	if w == 0 && h == 0 {
		// Older PSBs omit screenSize; the device facade supplies a default
		// canvas. A game host can replace it with its logical viewport.
		w, h = 800, 600
	}
	if !validCanvas(w, h) {
		return nil, fmt.Errorf("emote: invalid model screenSize")
	}
	at, err := doc.decodeAtlases(atlasBudget)
	if err != nil {
		return nil, err
	}
	if len(at) == 0 && !m.hasModelLayers {
		return nil, fmt.Errorf("emote: no drawable textures")
	}
	meta := object(doc.Root["metadata"])
	timelines, err := parseTimelines(meta, m.parameters)
	if err != nil {
		return nil, err
	}
	p := &Player{
		model: m, atlases: at,
		origin: [2]float64{number(screen["originX"], 0), number(screen["originY"], 0)},
		base:   m.base, visible: true, vars: m.parameters, effective: make(map[string]float64, len(m.parameters)),
		transitions: make(map[string]variableTween), timelines: timelines, clamps: parseClamps(meta),
	}
	var unsupported []int
	for kind := range m.warnings {
		unsupported = append(unsupported, kind)
	}
	sort.Ints(unsupported)
	if len(unsupported) > 0 {
		p.notes = append(p.notes, fmt.Sprintf("special layer/mask flags not fully supported on layer types %v", unsupported))
	}
	if enableEye && m.badCombinators > 0 {
		p.notes = append(p.notes, fmt.Sprintf("meshCombinator: %d invalid combinator entries ignored (missing variable/key/meshCount, rawMeshList not a resource index or out of range, or RawMesh bytes too short)", m.badCombinators))
	}
	// 告警清单与旧版一致（YU-RIS 行为不变）；Siglus 已移植的控制器不再告警。
	for _, k := range []string{"bustControl", "hairControl", "partsControl", "eyeControl", "selectorControl", "transitionControl"} {
		if len(values(meta[k])) == 0 {
			continue
		}
		if enableEye {
			switch k {
			case "bustControl", "hairControl", "partsControl", "eyeControl", "selectorControl", "transitionControl":
				continue
			}
		}
		p.notes = append(p.notes, k+" uses unsupported controller behavior")
	}
	p.SetCanvas(w, h)
	if enableEye {
		// enableEye 即 Siglus 路径开关：物理、变形、时间推进的专用行为只在这里启用。
		p.siglus = true
		if m.hasModelLayers {
			p.model3d = newModel3DState()
		}
		p.physicsEnabled = true
		p.scale = 1
		p.hairScale, p.partsScale, p.bustScale = 1, 1, 1
		p.outerForceStates = make(map[string]*vector2Transition, 3)
		for _, label := range []string{"bust", "hair", "parts"} {
			p.outerForceStates[label] = &vector2Transition{easingExponent: 1}
		}
		p.prePhysicsOutputs = make(map[string]float64)
		p.physicsOutputs = make(map[string]float64)
		p.initSiglusTimelineRuntime()
		p.eyeControls = parseEyeControls(meta)
		if len(p.eyeControls) > 0 {
			p.eyeStates = initEyeStates(p.eyeControls)
			p.eyeLabels = make(map[string]int, len(p.eyeControls))
			for i, c := range p.eyeControls {
				p.eyeLabels[c.label] = i
			}
		}
		p.eyebrowControls = parseEyebrowControls(meta)
		if len(p.eyebrowControls) > 0 {
			p.eyebrowStates = initEyebrowStates(p.eyebrowControls)
			p.eyebrowLabels = make(map[string]int, len(p.eyebrowControls))
			for i, c := range p.eyebrowControls {
				p.eyebrowLabels[c.label] = i
			}
		}
		p.mouthControls = parseMouthControls(meta)
		if len(p.mouthControls) > 0 {
			p.mouthStates = initMouthStates(p.mouthControls)
			p.mouthLabels = make(map[string]int, len(p.mouthControls))
			p.mouthTalkLabels = make(map[string]int, len(p.mouthControls))
			for i, c := range p.mouthControls {
				p.mouthLabels[c.label] = i
				p.mouthTalkLabels[c.talkLabel] = i
			}
		}
		// transition 必须先于 selector 初始化：选择器构造即 Select(0,0,0)，
		// 会把关联 transition 落到选项 0 的 on/off 值。
		p.transitionControls = parseTransitionControls(meta)
		if len(p.transitionControls) > 0 {
			p.transitionStates = initTransitionStates(p.transitionControls)
			p.transitionLabels = make(map[string]int, len(p.transitionControls))
			for i, c := range p.transitionControls {
				p.transitionLabels[c.label] = i
			}
		}
		p.selectorControls = parseSelectorControls(meta)
		if len(p.selectorControls) > 0 {
			p.selectorStates = initSelectorStates(p.selectorControls, p.transitionControls, p.transitionStates)
			p.selectorLabels = make(map[string]int, len(p.selectorControls))
			for i, c := range p.selectorControls {
				p.selectorLabels[c.label] = i
			}
		}
		p.loopControls = parseLoopControls(meta)
		if len(p.loopControls) > 0 {
			p.loopStates = initLoopStates(p.loopControls)
		}
		p.mirrorControl = parseMirrorControl(meta)
		p.mirrorMetadata = number(meta["mirror"], 0) != 0
		p.physicsControls = append(p.physicsControls, parsePhysicsControls(meta, "bustControl", physicsBust)...)
		p.physicsControls = append(p.physicsControls, parsePhysicsControls(meta, "hairControl", physicsHair)...)
		p.physicsControls = append(p.physicsControls, parsePhysicsControls(meta, "partsControl", physicsParts)...)
		p.bustStates = initBustStates(p.physicsControls)
		p.hairStates = initHairStates(p.physicsControls)
	}
	return p, nil
}

func validCanvas(w, h int) bool {
	return w > 0 && h > 0 && w <= 4096 && h <= 4096 && w*h <= maxPlayerPixels
}

// Fork shares authored atlases and trajectories while separating mutable
// playback state. Siglus uses this when a stage wipe copies an actor.
func (p *Player) Fork() *Player {
	out := *p
	out.vars, out.effective = maps.Clone(p.vars), maps.Clone(p.effective)
	out.transitions = maps.Clone(p.transitions)
	out.parallel = slices.Clone(p.parallel)
	// 眨眼/视线状态是可变播放状态，必须逐对象独立；eyeControls/eyeLabels 是
	// 只读定义，共享即可。route/queue 切片也要深拷贝，避免与模板共享底层数组。
	out.eyeStates = cloneEyeStates(p.eyeStates)
	out.eyebrowStates = cloneEyebrowStates(p.eyebrowStates)
	out.mouthStates = cloneMouthStates(p.mouthStates)
	out.selectorStates = cloneSelectorStates(p.selectorStates)
	out.transitionStates = cloneScalarTransitionStates(p.transitionStates)
	out.loopStates = append([]loopControlState(nil), p.loopStates...)
	// Siglus 可变运行时逐对象独立；只读定义（physicsControls/eyebrowControls
	// /outerForceStates 的 key 集合）共享即可。
	out.siglusRuns = make(map[string]*siglusTimelineState, len(p.siglusRuns))
	for name, run := range p.siglusRuns {
		cp := *run
		cp.cursors = append([]int(nil), run.cursors...)
		cp.blendQueue = append([]variableTween(nil), run.blendQueue...)
		if run.blendTarget != nil {
			bt := *run.blendTarget
			cp.blendTarget = &bt
		}
		out.siglusRuns[name] = &cp
	}
	out.siglusDiff = make(map[string]map[string]*variableTween, len(p.siglusDiff))
	for tl, vars := range p.siglusDiff {
		m := make(map[string]*variableTween, len(vars))
		for name, tw := range vars {
			cp := *tw
			m[name] = &cp
		}
		out.siglusDiff[tl] = m
	}
	out.bustStates = append([]bustPhysicsState(nil), p.bustStates...)
	out.hairStates = append([]hairPhysicsState(nil), p.hairStates...)
	if p.wind != nil {
		w := *p.wind
		out.wind = &w
	}
	out.outerForceStates = make(map[string]*vector2Transition, len(p.outerForceStates))
	for label, st := range p.outerForceStates {
		cp := *st
		cp.queue = append([]vector2Command(nil), st.queue...)
		out.outerForceStates[label] = &cp
	}
	if p.outerRotTarget != nil {
		t := *p.outerRotTarget
		out.outerRotTarget = &t
	}
	out.prePhysicsOutputs = maps.Clone(p.prePhysicsOutputs)
	out.physicsOutputs = maps.Clone(p.physicsOutputs)
	out.anchors = append([]layerAnchor(nil), p.anchors...)
	out.motionFrames = maps.Clone(p.motionFrames)
	out.model3d = cloneModel3DState(p.model3d)
	out.particles = p.particles.fork()
	out.groundPrevious = maps.Clone(p.groundPrevious)
	out.groundPending = maps.Clone(p.groundPending)
	out.shapeFrames = append([]ShapeFrame(nil), p.shapeFrames...)
	out.cameraScopes = append([]cameraScopeRuntime(nil), p.cameraScopes...)
	out.canvas, out.draws, out.dirty = nil, nil, true
	out.feedback = nil
	return &out
}

func (p *Player) Dirty() bool { return p.dirty }

func (p *Player) Warnings() []string { return append([]string(nil), p.notes...) }
func (p *Player) Width() int         { return p.w }
func (p *Player) Height() int        { return p.h }

// Model3DFrames returns the type-6 Model poses resolved by the last Render.
func (p *Player) Model3DFrames() []Model3DFrame { return p.model3d.frames() }

// SetModel3DBackend connects an optional consumer for native Model poses.
// The reference Siglus 2D renderer does not draw these layers itself.
func (p *Player) SetModel3DBackend(backend Model3DBackend) { p.model3d.setBackend(backend) }

// ResidentBytes accounts for decoded atlas and output pixel storage. Hosts
// add their own compositor copy before deciding whether to mount a player.
func (p *Player) ResidentBytes() int {
	n := p.w * p.h * 4
	for _, page := range p.atlases {
		if page.Pixels != nil {
			n += len(page.Pixels.Pix)
		}
	}
	return n
}

func (p *Player) SetCanvas(w, h int) bool {
	if !validCanvas(w, h) {
		return false
	}
	if p.w != w || p.h != h {
		p.w, p.h = w, h
		p.canvas = nil
		p.dirty = true
	}
	return true
}

// SetSiglusTarget projects model coordinates into the E-mote render target.
func (p *Player) SetSiglusTarget(w, h int, repeatX, repeatY int32) bool {
	if !p.SetCanvas(max(1, w), max(1, h)) {
		return false
	}
	// Siglus uses (-repX, +repY) before the D3D9 half-pixel projection.
	// The rasterizer's pixel coordinates increase downwards.
	p.origin = [2]float64{float64(repeatX) + 0.5, float64(repeatY) - 0.5}
	p.dirty = true
	return true
}

func (p *Player) SetVisible(visible bool) {
	if p.visible != visible {
		p.visible, p.dirty = visible, true
	}
}

func (p *Player) SetVariable(name string, value, ticks float64) bool {
	// 参考 set_control_variable 顺序：mouth 优先（label 立即改口型帧，
	// talkLabel 走缓动队列），随后 selector/transition，最后 eye/eyebrow 图目标。
	if idx, ok := p.mouthLabels[name]; ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
			return false
		}
		p.mouthStates[idx].beginFrame = int(value)
		p.dirty = true
		return true
	}
	if idx, ok := p.mouthTalkLabels[name]; ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
			return false
		}
		setMouthTalkTarget(&p.mouthStates[idx], value, ticks, 0, p.queuing)
		p.dirty = true
		return true
	}
	// selector/transition（set_control_variable 类型 8 与标量过渡分支）排在
	// mouth 之后、eye 之前；easing 与 eye 同理不在本 API 暴露，按线性（0）处理。
	if idx, ok := p.selectorLabels[name]; ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
			return false
		}
		p.routeSelectorTarget(idx, value, ticks, 0, p.queuing)
		p.dirty = true
		return true
	}
	if idx, ok := p.transitionLabels[name]; ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
			return false
		}
		if idx >= 0 && idx < len(p.transitionStates) {
			setScalarTransitionTarget(&p.transitionStates[idx], value, ticks, 0, p.queuing)
		}
		p.dirty = true
		return true
	}
	// 眼睛控制器的 label 走 EPEyeControl 的图目标（set_control_variable 的
	// variable-reference 分支），不是普通变量；ticks 作为图遍历时长，easing
	// 未在 Go 的 SetVariable API 中暴露，按线性（0）处理。
	if idx, ok := p.eyeLabels[name]; ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
			return false
		}
		setGraphControlTarget(&p.eyeStates[idx].graph, value, ticks, 0, false)
		p.dirty = true
		return true
	}
	if idx, ok := p.eyebrowLabels[name]; ok {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
			return false
		}
		setGraphControlTarget(&p.eyebrowStates[idx].graph, value, ticks, 0, false)
		p.dirty = true
		return true
	}
	if _, ok := p.vars[name]; !ok || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e9 {
		return false
	}
	// set_variable_immediate 会移除该引用本帧的 pre-physics 快照，避免下一帧
	// 把 solver 输出当成旧值恢复。
	delete(p.prePhysicsOutputs, name)
	if ticks > 0 && ticks <= 1e9 && p.vars[name] != value {
		p.transitions[name] = variableTween{from: p.vars[name], to: value, duration: ticks}
	} else {
		delete(p.transitions, name)
		p.vars[name] = value
	}
	p.dirty = true
	return true
}

func (p *Player) Variable(name string) (float64, bool) {
	p.refreshVariables()
	v, ok := p.effective[name]
	return v, ok
}

func (p *Player) Play(name string, parallel bool) bool {
	return p.play(name, parallel, false)
}

func (p *Player) PlaySiglusTimeline(name string, flags int32) bool {
	if p.siglus {
		return p.playSiglusTimeline(name, flags)
	}
	return p.play(name, flags&1 != 0, flags&2 != 0)
}

func (p *Player) SkipTweens() {
	for name, transition := range p.transitions {
		p.vars[name] = transition.to
		delete(p.transitions, name)
	}
	// 参考 skip() 同时跳过外旋与外力过渡。
	if p.outerRotTarget != nil {
		p.outerRot = normalizeDegrees(p.outerRotTarget.to)
		p.outerRotTarget = nil
	}
	for _, state := range p.outerForceStates {
		if state.active {
			state.current = state.target
		}
		for i := len(state.queue) - 1; i >= 0; i-- {
			state.current = state.queue[i].target
			state.target = state.queue[i].target
		}
		state.queue = nil
		state.start = state.current
		state.active = false
		state.progress = 1
		state.invDuration = 0
	}
	p.dirty = true
}

func (p *Player) ReapplyPose() { p.dirty = true }

func (p *Player) play(name string, parallel, difference bool) bool {
	if p.timelines[name] != nil {
		run := timelineRun{name: name, active: true, difference: difference}
		if !parallel {
			p.primary = run
		} else {
			for i := range p.parallel {
				if p.parallel[i].name == name || !p.parallel[i].active {
					p.parallel[i] = run
					p.dirty = true
					return true
				}
			}
			if len(p.parallel) >= maxLiveTracks {
				return false
			}
			p.parallel = append(p.parallel, run)
		}
	} else if key, ok := p.model.byName[name]; ok && !parallel {
		p.base, p.baseName, p.baseClock = key, name, 0
	} else {
		return false
	}
	p.dirty = true
	return true
}

func (p *Player) Stop(name string, parallel bool) bool {
	if p.siglus {
		if name == "" {
			p.clearSiglusRuns()
			p.dirty = true
			return true
		}
		if _, ok := p.siglusRuns[name]; ok {
			p.stopSiglusTimeline(name)
			p.dirty = true
			return true
		}
		return false
	}
	if !parallel {
		if p.primary.active && (name == "" || p.primary.name == name) {
			p.primary.active = false
			p.dirty = true
			return true
		}
		if p.baseName != "" && (name == "" || p.baseName == name) {
			p.base, p.baseName, p.baseClock = p.model.base, "", 0
			p.dirty = true
			return true
		}
		return false
	}
	changed := false
	for i := range p.parallel {
		if r := &p.parallel[i]; r.active && (name == "" || r.name == name) {
			r.active, changed = false, true
		}
	}
	p.dirty = p.dirty || changed
	return changed
}

func (p *Player) Playing(name string) bool {
	if p.siglus {
		// 参考 is_animating：任意活动轨 blend>0、变量目标、外旋/外力或风。
		if name == "" {
			if len(p.transitions) != 0 || p.wind != nil || p.outerRotTarget != nil {
				return true
			}
			for _, force := range p.outerForceStates {
				if force.active || len(force.queue) != 0 {
					return true
				}
			}
			for _, run := range p.siglusRuns {
				if run.blend > 0 || run.blendTarget != nil || len(run.blendQueue) != 0 {
					return true
				}
			}
			return len(p.siglusRuns) != 0
		}
		if _, ok := p.siglusRuns[name]; ok {
			return true
		}
		if _, ok := p.transitions[name]; ok {
			return true
		}
		return false
	}
	if name == "" && len(p.transitions) != 0 {
		return true
	}
	if p.primary.active && (name == "" || name == p.primary.name) {
		return true
	}
	for _, r := range p.parallel {
		if r.active && (name == "" || name == r.name) {
			return true
		}
	}
	if p.baseName != "" && (name == "" || p.baseName == name) {
		m := p.model.motions[p.base]
		return p.baseClock < m.last || m.loop >= 0 && m.loop < m.last
	}
	return false
}

func (p *Player) Advance(dt float64) {
	if dt <= 0 || math.IsNaN(dt) || math.IsInf(dt, 0) {
		return
	}
	// 眨眼状态复用既有的 Advance 帧 clock；refreshVariables 每帧只消费一次。
	p.frameSeq++
	p.frameDelta = dt
	if p.siglus {
		// 参考 pause 冻结所有时间推进。
		if p.paused {
			return
		}
		p.model3d.commit()
		p.advanceSiglus(dt)
		return
	}
	m := p.model.motions[p.base]
	if m.dynamic && (m.last <= 0 || p.baseClock < m.last || m.loop >= 0 && m.loop < m.last) {
		p.baseClock = m.at(p.baseClock + dt)
		p.dirty = true
	}
	p.progressTweens(dt)
	if p.primary.active {
		p.advanceTimeline(&p.primary, dt)
		p.dirty = true
	}
	for i := range p.parallel {
		if p.parallel[i].active {
			p.advanceTimeline(&p.parallel[i], dt)
			p.dirty = true
		}
	}
}

// progressTweens 推进所有变量目标。YU-RIS 的 easing=0 走线性；Siglus 的
// 命令流带参考 easing，经 sub_1026AD10 转成 pow 指数。
func (p *Player) progressTweens(dt float64) {
	for name, tr := range p.transitions {
		tr.elapsed += dt
		if tr.elapsed >= tr.duration {
			p.vars[name] = tr.to
			delete(p.transitions, name)
		} else {
			p.vars[name] = tr.value()
			p.transitions[name] = tr
		}
		p.dirty = true
	}
}

func (m *motion) at(t float64) float64 {
	if m.last <= 0 || t < m.last {
		return t
	}
	if m.loop >= 0 && m.loop < m.last {
		return m.loop + math.Mod(t-m.loop, m.last-m.loop)
	}
	return m.last
}

// Render returns a player-owned straight RGBA surface. Consumers that keep a
// snapshot past the next Render must take ownership of their own pixel copy.
func (p *Player) Render() (*image.NRGBA, bool) {
	if !p.dirty {
		return p.canvas, false
	}
	p.dirty = false
	if p.canvas == nil {
		p.canvas = image.NewNRGBA(image.Rect(0, 0, p.w, p.h))
	} else {
		clear(p.canvas.Pix)
	}
	if !p.visible {
		p.model3d.beginFrame()
		return p.canvas, true
	}
	p.refreshVariables()
	p.drawSprites()
	p.model3d.flush()
	return p.canvas, true
}
