// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"image"
	"math"
	"strconv"
)

// motionLayerPose is the StepFrame snapshot of one layer. Nested players
// have separate snapshots, so lookups cannot bind to a different instance.
type motionLayerPose struct {
	layer        *poseLayer
	motion       motionKey
	path, slot   string
	drawOrder    string
	time         float64
	depth        int
	sample       poseSample
	context      poseContext
	meshA, meshB *bezierPatch
	position     [3]float64 // post-MeshChain; context retains the raw position
}

type motionPose struct {
	layers []motionLayerPose
	shift  [3]float64
}

type motionFrameKey struct {
	motion *motion
	slot   string
}

type motionFrameHistory struct {
	previous, next map[motionFrameKey]poseSample
}

func (history motionFrameHistory) sample(m *motion, slot string, frame poseSample) poseSample {
	id := motionFrameKey{motion: m, slot: slot}
	if frame.frameIndex >= 0 && frame.frameType == 0 {
		// A serialized HOLD changes the frame cursor but leaves the last
		// decoded transform and specialized channels untouched.
		frame.state = readPose(nil)
		if previous, ok := history.previous[id]; ok {
			frame.state, frame.pathTangent = previous.state, previous.pathTangent
			frame.pathTangentDegrees = previous.pathTangentDegrees
		}
	}
	if history.next != nil {
		history.next[id] = frame
	}
	return frame
}

func emoteLayerPath(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

func motionSlotIndex(index uint64) string {
	// Numeric sibling and particle indices must sort numerically inside
	// an instance, even once the draw pass appends deferred children.
	const zeros = "0000000000000000"
	digits := strconv.FormatUint(index, 16)
	return zeros[:len(zeros)-len(digits)] + digits
}

func (p *Player) stepMotionPose(m *motion, now float64, root poseContext, depth int, budget *int, path, slot string, history motionFrameHistory) motionPose {
	var pose motionPose
	localTime := m.at(now)
	for i, l := range m.layers {
		p.stepLayerPose(&pose.layers, m, l, localTime, root, root, depth+1, budget, path, slot, i, history)
	}
	if p.siglus {
		// Native specialized order: groundCorrection -> Anchor -> MeshChain.
		p.applyGroundCorrection(pose.layers)
		pose.shift = anchorMotionShift(pose.layers)
	}
	for i := range pose.layers {
		layer := &pose.layers[i]
		if i != 0 {
			layer.context.translate(pose.shift)
		}
		layer.position = layer.context.position()
		// Only Shape and Camera consume the post-Anchor MeshChain position.
		if p.siglus && nativeMeshChainPositionConsumer(layer.layer.kind) {
			xy := applyMeshChainToPoint(layer.context.meshChain, [2]float64{layer.position[0], layer.position[1]})
			layer.position[0], layer.position[1] = xy[0], xy[1]
		}
	}
	if p.siglus {
		// 下一帧 groundCorrection / 嵌套方向模式 2 的“上一场景”位置。
		p.collectGroundPositions(pose.layers)
	}
	return pose
}

func (p *Player) stepLayerPose(out *[]motionLayerPose, m *motion, l *poseLayer, now float64, parent, root poseContext, depth int, budget *int, path, slot string, index int, history motionFrameHistory) {
	if depth >= maxSceneDepth || *budget <= 0 {
		return
	}
	*budget--
	id := strconv.Itoa(index)
	name := id
	if l.hasLabel || l.label != "" {
		name = l.label
	}
	path, slot = emoteLayerPath(path, name), emoteLayerPath(slot, motionSlotIndex(uint64(index)))
	scopeTime := now
	if q := l.param; q != nil {
		now = 0
		if v, ok := p.effective[q.name]; ok && q.end != q.begin && q.divisions > 0 {
			if q.integer {
				v = math.Trunc(v)
			}
			now = (bounded(v, min(q.begin, q.end), max(q.begin, q.end)) - q.begin) * q.divisions / (q.end - q.begin)
		}
	}
	f := l.sample(now)
	if p.siglus && (l.kind == 9 || l.kind == 4 || l.kind == layerKindModel) {
		f = history.sample(m, slot, f)
	}
	s := f.state
	var ctx poseContext
	if p.siglus {
		ctx = l.transformWithRoot(parent, root.matrix, root.linear, root.motionIndependentInherit, s)
		if l.inherit&0x400 == 0 {
			ctx.alpha = s.opacity
			if !root.motionIndependentInherit {
				ctx.alpha *= root.alpha
			}
		}
	} else {
		ctx = l.transform(parent, root.matrix, s)
	}
	ctx.meshChain, ctx.meshCombineStart, ctx.motionRoot = parent.meshChain, parent.meshCombineStart, parent.motionRoot
	ctx.noteMotionRoot()
	meshA, meshB := s.mesh, f.meshNext
	var meshCombo siglusLayerMeshResult
	if p.siglus {
		meshCombo = p.siglusLayerMesh(l, parent.meshInherit, s, f, ctx.meshDivX, ctx.meshDivY)
		meshA, meshB = meshCombo.meshA, meshCombo.meshB
		ctx.meshInherit = meshCombo.childInherit
		if l.meshTransform == 1 && l.meshSyncChild&7 != 0 && meshCombo.drawMesh != nil {
			ctx.meshSync = &meshSyncState{patch: meshCombo.drawMesh, mask: l.meshSyncChild & 7, coordinate: l.plane}
		}
	} else if l.meshTransform == 1 && l.meshSyncChild&7 != 0 && s.mesh != nil {
		ctx.meshSync = &meshSyncState{patch: s.mesh, mask: l.meshSyncChild & 7, coordinate: l.plane}
	}
	*out = append(*out, motionLayerPose{
		layer: l, path: path, slot: slot, time: now, depth: depth, sample: f, context: ctx, meshA: meshA, meshB: meshB,
	})
	child := ctx
	if l.inherit&0x400000 != 0 {
		child = parent
		child.meshInherit = ctx.meshInherit
		child.meshDivX, child.meshDivY = ctx.meshDivX, ctx.meshDivY
	}
	if p.siglus {
		child.meshChain, child.meshCombineStart = p.siglusMeshChainTop(l, meshCombo.localMesh, ctx.matrix, parent.meshChain, parent.meshCombineStart)
	}
	if !p.siglus {
		scopeTime = now
	}
	for i, l := range l.children {
		p.stepLayerPose(out, m, l, scopeTime, child, root, depth+1, budget, path, slot, i, history)
	}
}

func (c poseContext) position() [3]float64 {
	return [3]float64{c.matrix.x, c.matrix.y, c.z}
}

func (c *poseContext) translate(shift [3]float64) {
	c.matrix.x += shift[0]
	c.matrix.y += shift[1]
	c.z += shift[2]
}

func (p *Player) nestedContext(pose *motionPose, index int, clip image.Rectangle) poseContext {
	ctx := pose.layers[index].context
	ctx.clip = clip
	// Unlike the root layer's own draw, a pending nested player always
	// inherits the scope's Anchor shift, even when attached to layer zero.
	if index == 0 {
		ctx.translate(pose.shift)
	}
	ctx.motionRoot, ctx.meshChain, ctx.meshCombineStart = &motionRootState{}, nil, 0
	ctx.motionIndependentInherit = pose.layers[index].layer.motionIndependentInherit
	// Eluna's layer context never populates mesh_parameters. Its shared-ID
	// gate therefore drops the inherited patch for a non-independent child.
	if p.siglus && !ctx.motionIndependentInherit {
		ctx.meshInherit = nil
	}
	return ctx
}

func nativeMotionClip(ctx poseContext, offset [2]float64) image.Rectangle {
	// StepFrameBounds transforms the two opposite +/-16 corners and
	// subtracts the transformed active-frame offset. It consumes raw
	// post-Anchor translation, never the post-MeshChain shape position.
	x0, y0 := ctx.matrix.point(-16-offset[0], -16-offset[1])
	x1, y1 := ctx.matrix.point(16-offset[0], 16-offset[1])
	// Match the fragment test inclusively at pixel centers.
	return pixelBounds(math.Ceil(min(x0, x1)-.5), math.Ceil(min(y0, y1)-.5),
		math.Floor(max(x0, x1)-.5)+1, math.Floor(max(y0, y1)-.5)+1, ctx.clip)
}
