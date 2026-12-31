// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"image"
	"math"
	"slices"
	"sort"
	"strings"
)

type poseContext struct {
	matrix   affine
	linear   linearPose
	z, alpha float64
	plane    int
	clip     image.Rectangle
	// meshSync 是父层（meshTransform==1 且 meshSyncChildMask 低 3 位非零）
	// 传给子层的网格 warp 状态；Siglus 专用。
	meshSync *meshSyncState
	// meshChain/meshCombineStart 是 MeshChain 祖先链与折叠后缀起点
	// （deform.go advanceNativeMeshCombineChain）；Siglus 专用。沿子树
	// 传播，嵌套 motion 边界重置。
	meshChain        []meshChainEntry
	meshCombineStart int
	// meshInherit 是传给子层的继承网格（eluna child_ctx.mesh_patch）：每层
	// 在 meshSyncChild&8 时把 self/child/帧 patch 逐个 combinedWith 并入，
	// 子层 sprite 的 draw 网格再由本层 self/combinator 与帧网格叠加其上。
	// 嵌套 motion 边界不重置（eluna pending nested 携带 child ctx），与
	// meshChain 的重置口径不同；Siglus 专用。
	meshInherit *bezierPatch
	// meshDivX/meshDivY 是当前层已解析的继承细分（eluna ctx.mesh_division，
	// 根缺省 1,1；本层 authored meshDivision 覆盖）。transform 统一解析。
	meshDivX, meshDivY       int
	motionIndependentInherit bool
	// motionRoot 是本 MMotionPlayer 作用域的首层世界位置持有者（canvas
	// 空间 x,y 与 z），供 type-10 Feedback 衰减的根位置（feedback.go）。
	// 每次 buildDraws/buildStencilDraws/sampleAnchors 新建；嵌套 motion
	// 边界换新持有者。首个被访问的层在 transform 后写入。
	motionRoot *motionRootState
}

// motionRootState 共享本作用域首层位置（canvas x,y + z）。
type motionRootState struct {
	pos   [3]float64
	isSet bool
}

type spriteDraw struct {
	tex          *image.NRGBA
	icon         Icon
	matrix       affine
	clip         image.Rectangle
	z            float64
	opacity      float64
	colors       [4]uint32
	blend        int
	meshA, meshB *bezierPatch
	meshT        float64
	// stencil wipe（type-12 授权）：scale/bias/enabled， fragment 内调制 alpha。
	wipe [3]float64
	// 逐片元模型空间裁剪（type-7 screenBounds 传播）。hasClipRect 为门控。
	clipRect    [4]float64
	hasClipRect bool
	// quadFlipX/quadFlipY 仅 type-10 feedback quad 路径：authored bounds
	// 宽度/高度为负时对采样 UV 沿该轴翻转（eluna uv_left/right 翻转）。
	quadFlipX, quadFlipY bool
}

type poseSample struct {
	state        poseState
	meshNext     *bezierPatch
	meshT, start float64
	drawable     bool
	frameIndex   int
	frameType    int
	pathTangent  *[3]float64
	// pathTangentDegrees 是方向模式 3 的角度形式（按坐标平面投影），
	// 参考 motion_path_tangent_degrees。
	pathTangentDegrees *float64
}

// noteMotionRoot 记录本作用域首层位置（须在 transform 之后、发射/反馈之前）。
func (c *poseContext) noteMotionRoot() {
	if c.motionRoot != nil && !c.motionRoot.isSet {
		c.motionRoot.pos = [3]float64{c.matrix.x, c.matrix.y, c.z}
		c.motionRoot.isSet = true
	}
}

// siglusMeshChainTop 计算本层传给子层的 MeshChain 链（advanceNativeMeshCombineChain）。
// 仅 Siglus；active 为 meshTransform==1 且 shape-sync 位(bit8)；entry 的 patch
// 是本层 localMesh（self patch + 帧间插值 patch，与 eluna local_mesh_patch
// 同源、不含 child patch 与祖先继承），无 domain 时不追加。
func (p *Player) siglusMeshChainTop(l *poseLayer, localMesh *bezierPatch, transform affine, parentChain []meshChainEntry, parentStart int) ([]meshChainEntry, int) {
	active := l.meshTransform == 1 && l.meshSyncChild&0x8 != 0
	var cur *meshChainEntry
	if active && localMesh != nil && localMesh.domain != nil {
		cur = &meshChainEntry{patch: localMesh, transform: transform}
	}
	return advanceNativeMeshCombineChain(parentChain, parentStart, cur, active, l.meshCombine)
}

func (p *Player) buildDraws() {
	clear(p.draws)
	p.draws = p.draws[:0]
	p.beginSpecializedFrame()
	// Logical view origin is independent of the host's outer layer transform.
	// A character that moves or changes pose must not auto-fit each frame.
	view := identity
	view.x = float64(p.w)/2 - p.origin[0]
	view.y = float64(p.h)/2 - p.origin[1]
	root := poseContext{matrix: view, linear: linearPose{sx: 1, sy: 1}, alpha: 1, clip: p.canvas.Bounds(), motionRoot: &motionRootState{}}
	budget := maxModelNodes
	p.drawMotion(p.base, p.baseClock, root, 0, &budget)
	// Encounter order is deterministic at equal Z (stable depth sort).
	slices.SortStableFunc(p.draws, func(a, b spriteDraw) int {
		if a.z < b.z {
			return -1
		}
		if a.z > b.z {
			return 1
		}
		return 0
	})
}

func (p *Player) drawMotion(key motionKey, now float64, ctx poseContext, depth int, budget *int) {
	m := p.model.motions[key]
	if m == nil || depth >= maxSceneDepth || *budget <= 0 {
		return
	}
	for _, l := range m.layers {
		p.drawLayer(l, m.at(now), ctx, ctx.matrix, depth+1, budget)
	}
}

func (p *Player) drawLayer(l *poseLayer, now float64, parent poseContext, root affine, depth int, budget *int) {
	if depth >= maxSceneDepth || *budget <= 0 || len(p.draws) >= maxDrawItems || parent.clip.Empty() {
		return
	}
	*budget--
	if l.param != nil {
		q := l.param
		now = 0
		if v, ok := p.effective[q.name]; ok && q.end != q.begin && q.divisions > 0 {
			if q.integer {
				v = math.Trunc(v)
			}
			now = (bounded(v, min(q.begin, q.end), max(q.begin, q.end)) - q.begin) * q.divisions / (q.end - q.begin)
		}
	}
	f := l.sample(now)
	s := f.state
	ctx := l.transform(parent, root, s)
	ctx.meshChain, ctx.meshCombineStart, ctx.motionRoot = parent.meshChain, parent.meshCombineStart, parent.motionRoot
	ctx.noteMotionRoot()
	// Siglus meshCombinator 分路与帧网格合并（result 五路见 deform.go）。
	// 本层 draw 网格（祖先继承+self+帧插值）作为子层 meshSync 源；
	// childInherit 是传给子层/嵌套 motion 的 &8 门控继承网格。
	var meshCombo siglusLayerMeshResult
	if p.siglus {
		meshCombo = p.siglusLayerMesh(l, parent.meshInherit, s, f, ctx.meshDivX, ctx.meshDivY)
		ctx.meshInherit = meshCombo.childInherit
		if l.meshTransform == 1 && l.meshSyncChild&0x7 != 0 && meshCombo.drawMesh != nil {
			ctx.meshSync = &meshSyncState{patch: meshCombo.drawMesh, mask: l.meshSyncChild & 0x7, coordinate: l.plane}
		}
	}
	if l.haveClip {
		ctx.clip = ctx.clip.Intersect(quadBounds(ctx.matrix, l.clip[0], l.clip[1], l.clip[2], l.clip[3], ctx.clip))
	}
	if f.drawable && l.kind == 3 {
		if nested, ok := nestedMotion(s.source, s.icon); ok {
			// 嵌套 motion 是独立 MMotionPlayer：MeshChain 与 motion-root 作用域重置。
			savedRoot := ctx.motionRoot
			ctx.motionRoot, ctx.meshChain, ctx.meshCombineStart = &motionRootState{}, nil, 0
			p.drawMotion(nested, max(0, now-f.start+s.timeOffset), ctx, depth+1, budget)
			ctx.motionRoot = savedRoot
		}
	} else if f.drawable && (l.kind == 0 || l.kind == 12) && ctx.alpha > 0 {
		page := p.atlases[s.source]
		if icon, ok := page.Icons[s.icon]; ok && page.Pixels != nil && !icon.Rect.Empty() {
			meshA, meshB := s.mesh, f.meshNext
			if p.siglus {
				// self/继承已并入 meshA/meshB（网格光栅 drawMesh 本身不变）。
				meshA, meshB = meshCombo.meshA, meshCombo.meshB
			}
			p.draws = append(p.draws, spriteDraw{
				tex: page.Pixels, icon: icon, matrix: ctx.matrix, clip: ctx.clip,
				z: ctx.z, opacity: ctx.alpha, colors: s.colors, blend: s.blend,
				meshA: meshA, meshB: meshB, meshT: f.meshT,
			})
		}
	}
	// MeshChain 条目变换为本层 StepFrame 累积矩阵（warp 前、inherit-skip 前）。
	ownMatrix := ctx.matrix
	// inherit-skip 只换继承变换源，不回滚本层已解析的细分与 &8 网格继承
	// （eluna child_ctx 口径）；故替换为 parent 后恢复这两项。
	divX, divY := ctx.meshDivX, ctx.meshDivY
	inheritMesh := ctx.meshInherit
	if l.inherit&0x400000 != 0 {
		// The bit belongs to the parent being skipped, not to its child.
		parent.clip = ctx.clip
		ctx = parent
		ctx.meshInherit = inheritMesh
		ctx.meshDivX, ctx.meshDivY = divX, divY
	}
	// MeshChain 只传给子层（本层 sprite 不变，对应原生 pass 在 travel 后运行）。
	if p.siglus {
		ctx.meshChain, ctx.meshCombineStart = p.siglusMeshChainTop(l, meshCombo.localMesh, ownMatrix, parent.meshChain, parent.meshCombineStart)
	} else {
		ctx.meshChain, ctx.meshCombineStart = parent.meshChain, parent.meshCombineStart
	}
	ctx.motionRoot = parent.motionRoot
	for _, child := range l.children {
		p.drawLayer(child, now, ctx, root, depth+1, budget)
	}
}

func nestedMotion(src, icon string) (motionKey, bool) {
	if path, ok := strings.CutPrefix(src, "motion/"); ok {
		obj, name, valid := strings.Cut(path, "/")
		return motionKey{obj, name}, valid && obj != "" && name != ""
	}
	return motionKey{src, icon}, src != "" && icon != ""
}

func (l *poseLayer) sample(now float64) poseSample {
	i := sort.Search(len(l.frames), func(i int) bool { return l.frames[i].at > now }) - 1
	if i < 0 {
		return poseSample{state: readPose(nil), frameIndex: -1}
	}
	f := l.frames[i]
	out := poseSample{state: f.state, start: f.at, drawable: f.kind != 0, frameIndex: i, frameType: f.kind}
	if f.kind == 0 {
		// Type 0 clears the drawable, not the layer inheritance channels.
		// Recover transforms from the preceding authored key deterministically.
		if f.previous >= 0 {
			out.state = l.frames[f.previous].state
		}
		return out
	}
	if f.kind != 3 || i+1 >= len(l.frames) || l.frames[i+1].kind == 0 {
		return out
	}
	n := l.frames[i+1]
	dt := now - f.at
	if f.unit > 0 {
		dt = math.Trunc(dt/f.unit) * f.unit
	}
	t := bounded(dt/(n.at-f.at), 0, 1)
	p, q := &out.state, &n.state
	coord, angle := f.ease[0].at(t), f.ease[1].at(t)
	zoom, shear, color := f.ease[2].at(t), f.ease[3].at(t), f.ease[4].at(t)
	// sub_10355BF0 方向模式 3：在 t 与 t+0.0001 处各采样一次坐标路径，
	// 由差值同时得到向量与角度；与 type-6 Model 是否存在无关。
	if p.motion.directionType == 3 {
		out.pathTangent = model3DTangentForSample(f.state, n.state, t, l.plane, f.modelPath, f.ease[0])
		if tangent := out.pathTangent; tangent != nil {
			switch l.plane {
			case 0:
				degrees := normalizeDegrees(math.Atan2(tangent[1], tangent[0]) * 180 / math.Pi)
				out.pathTangentDegrees = &degrees
			case 1:
				degrees := normalizeDegrees(math.Atan2(tangent[2], tangent[0]) * 180 / math.Pi)
				out.pathTangentDegrees = &degrees
			}
		}
	}
	if f.modelPath != nil {
		pos := interpolateModel3DCoordinate([3]float64{p.x, p.y, p.z}, [3]float64{q.x, q.y, q.z}, coord, l.plane, f.modelPath)
		p.x, p.y, p.z = pos[0], pos[1], pos[2]
	} else {
		p.x, p.y, p.z = lerp(p.x, q.x, coord), lerp(p.y, q.y, coord), lerp(p.z, q.z, coord)
	}
	p.opacity = math.Round(lerp(p.opacity, q.opacity, t)*255) / 255
	p.linear.angle = lerpAngle(p.linear.angle, q.linear.angle, angle)
	p.linear.sx, p.linear.sy = lerp(p.linear.sx, q.linear.sx, zoom), lerp(p.linear.sy, q.linear.sy, zoom)
	p.linear.shx, p.linear.shy = lerp(p.linear.shx, q.linear.shx, shear), lerp(p.linear.shy, q.linear.shy, shear)
	for j := range p.colors {
		p.colors[j] = interpolateColor(p.colors[j], q.colors[j], color)
	}
	// type-5 Camera：StepLayer 只插值 fov，target 保持当前帧值。
	if p.camera != nil {
		camera := *p.camera
		if q.camera != nil {
			camera.fov = lerp(camera.fov, q.camera.fov, t)
		}
		p.camera = &camera
	}
	// motion.docmpl 要求把方向偏移补间到下一帧（ACC 缓动、最短角）。
	if p.motion.offsetComplete && q.motion.directionType != 0 {
		p.motion.directionOffset = lerpAngle(p.motion.directionOffset, q.motion.directionOffset, angle)
	}
	if p.mesh != nil && q.mesh != nil {
		out.meshNext, out.meshT = q.mesh, t
	}
	// Type-10 feedback timespan: linear key interpolation.
	if p.hasFeedbackTimespan && q.hasFeedbackTimespan {
		p.feedbackTimespan = lerp(p.feedbackTimespan, q.feedbackTimespan, t)
	}
	p.particle = interpolateParticleFrame(p.particle, q.particle, t)
	// Type-12 wipe: the reference interpolates threshold/softness with the
	// frame's wcc easing, then re-expands scale/bias.
	if p.hasWipe && q.hasWipe && p.wipeEnabled {
		wt := f.wipeEase.at(t)
		threshold := lerp(p.wipeThreshold, q.wipeThreshold, wt)
		softness := lerp(p.wipeSoftness, q.wipeSoftness, wt)
		p.wipeScale, p.wipeBias = wipeScaleBias(threshold, softness)
	}
	return out
}

func interpolateColor(c, d uint32, t float64) uint32 {
	weight := uint32(bounded(t, 0, 1) * 256)
	var out uint32
	for shift := 0; shift < 32; shift += 8 {
		a, b := c>>shift&255, d>>shift&255
		out |= ((a*(256-weight) + b*weight) >> 8) << shift
	}
	return out
}

func (l *poseLayer) transform(p poseContext, root affine, st poseState) poseContext {
	return l.transformWithRoot(p, root, linearPose{sx: 1, sy: 1}, false, st)
}

func (l *poseLayer) transformWithRoot(p poseContext, root affine, rootLinear linearPose, independent bool, st poseState) poseContext {
	// 父层 meshSyncChild：先 warp 本子层坐标/旋转/缩放，再构建局部矩阵。
	if p.meshSync != nil {
		st = applyMeshSyncToState(p.meshSync, st, l.inherit)
	}
	own, mixed, inherit := st.linear, st.linear, l.inherit
	if inherit&4 != 0 {
		mixed.flipX = own.flipX != p.linear.flipX
	}
	if inherit&8 != 0 {
		mixed.flipY = own.flipY != p.linear.flipY
	}
	if inherit&0x10 != 0 {
		mixed.angle += p.linear.angle
	}
	if inherit&0x20 != 0 {
		mixed.sx *= p.linear.sx
	}
	if inherit&0x40 != 0 {
		mixed.sy *= p.linear.sy
	}
	if inherit&0x80 != 0 {
		mixed.shx += p.linear.shx
	}
	if inherit&0x100 != 0 {
		mixed.shy += p.linear.shy
	}
	var mat affine
	if inherit&0x1fc == 0x1fc {
		mat = p.matrix.then(own.matrix(l.order))
	} else if independent {
		mat = mixed.matrix(l.order)
	} else {
		// Partial inheritance already selected some of the root channels.
		// Remove exactly those before applying the root matrix as a whole.
		relative := mixed
		if inherit&4 != 0 {
			relative.flipX = mixed.flipX != rootLinear.flipX
		}
		if inherit&8 != 0 {
			relative.flipY = mixed.flipY != rootLinear.flipY
		}
		if inherit&0x10 != 0 {
			relative.angle -= rootLinear.angle
		}
		if inherit&0x20 != 0 && rootLinear.sx != 0 {
			relative.sx /= rootLinear.sx
		}
		if inherit&0x40 != 0 && rootLinear.sy != 0 {
			relative.sy /= rootLinear.sy
		}
		if inherit&0x80 != 0 {
			relative.shx -= rootLinear.shx
		}
		if inherit&0x100 != 0 {
			relative.shy -= rootLinear.shy
		}
		root.x, root.y = 0, 0
		mat = root.then(relative.matrix(l.order))
	}
	// 细分继承：父层已解析值（根缺省 1,1）被本层 authored meshDivision 覆盖。
	divX, divY := max(1, p.meshDivX), max(1, p.meshDivY)
	if l.hasMeshDiv {
		divX, divY = l.meshDiv[0], l.meshDiv[1]
	}
	z := p.z + st.z
	if p.plane == 0 {
		mat.x, mat.y = p.matrix.point(st.x, st.y)
	} else {
		xz := p.matrix
		xz.x, xz.y = 0, 0
		dx, dz := xz.point(st.x, st.z)
		mat.x, mat.y = p.matrix.x+dx, p.matrix.y+st.y
		z = p.z + dz
	}
	return poseContext{matrix: mat, linear: mixed, z: z, alpha: p.alpha * st.opacity, plane: l.plane, clip: p.clip, meshDivX: divX, meshDivY: divY}
}

func (p linearPose) matrix(order [4]int) affine {
	fx, fy := 1.0, 1.0
	if p.flipX {
		fx = -1
	}
	if p.flipY {
		fy = -1
	}
	stage := [4]affine{
		{a: fx, d: fy}, rotate(p.angle), {a: p.sx, d: p.sy},
		{a: 1, b: p.shy, c: p.shx, d: 1},
	}
	m := identity
	for _, n := range order {
		m = stage[n].then(m)
	}
	return m
}
