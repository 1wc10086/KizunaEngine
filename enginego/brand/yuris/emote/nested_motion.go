// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import "math"

// Nested type-3 MMotionPlayer launch, ported from eluna
// sub_10355BF0 / resolve_pending_nested_motions:
//
//   - the child player is deferred until every base layer of the enclosing
//     scope has finalized, so direction mode 4 can name a later sibling;
//   - direction modes 1..4 rotate the already-composed layer matrix by the
//     angle difference (never a transform rebuild), reversing it under a
//     single-axis flip;
//   - child time is parent local time - frame start + timeOffset.

// motionFramePayload is the native frame content motion payload
// (sub_1033D0E0 defaults: flags=0, dt=1, dofst=0, docmpl=false, dtgt="").
type motionFramePayload struct {
	flags           uint32
	directionType   int
	directionOffset float64
	offsetComplete  bool
	directionTarget string
}

// pendingNestedMotion is one deferred type-3 child player.
type pendingNestedMotion struct {
	key        motionKey
	layerPath  string
	slot       string
	drawOrder  string
	parentTime float64
	frame      motionLayerPose
	ctx        poseContext
	stack      []stencilAncestor
	env        emoteDrawEnv
	scope      stencilMotionScope
	label      string
	register   bool
}

// findPoseLayerPosition ports find_layer_state_position(raw=true): first layer
// in scope order whose label or exact path matches, returning the
// post-MeshChain position.
func findPoseLayerPosition(layers []motionLayerPose, target string) ([3]float64, bool) {
	for i := range layers {
		layer := &layers[i]
		if (layer.layer.hasLabel && layer.layer.label == target) || layer.path == target {
			return layer.position, true
		}
	}
	return [3]float64{}, false
}

// applyNestedMotionDirection ports apply_nested_motion_direction_resolved.
// base angle is the nested root's composite rotation; mode 2/4 use the current
// world origin and the active coordinate plane.
func (p *Player) applyNestedMotionDirection(ctx *poseContext, state *poseState, path string, tangentDegrees *float64, target func(string) ([3]float64, bool)) {
	baseAngle := ctx.linear.angle
	current := ctx.position()
	var displacement [3]float64
	if p.groundPrevious != nil {
		raw := p.modelPosition(current)
		previous, ok := p.groundPrevious[path]
		if !ok {
			// MMotionPlayer reset zeroes layer+108: a missing previous entry
			// is the first/reset frame.
			previous = raw
		}
		displacement = [3]float64{
			raw[0] - previous[0], raw[1] - previous[1], raw[2] - previous[2],
		}
	}
	offset := state.motion.directionOffset
	var targetAngle float64
	switch state.motion.directionType {
	case 1:
		// Ordinary composite angle + authored offset.
		targetAngle = normalizeDegrees(baseAngle + offset)
	case 2:
		// Post-StepFrame current-minus-previous displacement.
		var degrees float64
		switch ctx.plane {
		case 0:
			degrees = math.Atan2(displacement[1], displacement[0]) * 180 / math.Pi
		case 1:
			degrees = math.Atan2(displacement[2], displacement[0]) * 180 / math.Pi
		default:
			return
		}
		targetAngle = normalizeDegrees(degrees + offset)
	case 3:
		// Local authored coordinate-path tangent.
		if tangentDegrees == nil {
			return
		}
		targetAngle = normalizeDegrees(*tangentDegrees + offset)
	case 4:
		// Point from the finalized position to dtgt in the same player.
		if state.motion.directionTarget == "" || target == nil {
			return
		}
		targetPosition, ok := target(state.motion.directionTarget)
		if !ok {
			return
		}
		var degrees float64
		switch ctx.plane {
		case 0:
			degrees = math.Atan2(targetPosition[1]-current[1], targetPosition[0]-current[0]) * 180 / math.Pi
		case 1:
			degrees = math.Atan2(targetPosition[2]-current[2], targetPosition[0]-current[0]) * 180 / math.Pi
		default:
			return
		}
		targetAngle = normalizeDegrees(degrees + offset)
	default:
		return
	}
	if targetAngle == baseAngle {
		return
	}
	// sub_10355BF0 post-multiplies the composed matrix by R(delta); it does
	// not rebuild the transform with the new angle inside transformOrder.
	delta := targetAngle - baseAngle
	if ctx.linear.flipX != ctx.linear.flipY {
		delta = -delta
	}
	// Native rotation() applies finite_or(angle, 0).
	if !isFinite(delta) {
		delta = 0
	}
	ctx.matrix = ctx.matrix.then(rotate(delta))
	ctx.linear.angle = targetAngle
}

// resolveNestedMotion launches one deferred child player: direction first,
// then the child's own inheritance scope, then recursion with the native child
// time expression.
func (p *Player) resolveNestedMotion(walk *stencilWalk, pending pendingNestedMotion, pose *motionPose) {
	ctx := pending.ctx
	if p.siglus {
		target := func(name string) ([3]float64, bool) { return findPoseLayerPosition(pose.layers, name) }
		p.applyNestedMotionDirection(&ctx, &pending.frame.sample.state, pending.layerPath, pending.frame.sample.pathTangentDegrees, target)
	}
	start := len(walk.draws)
	childTime := pending.parentTime - pending.frame.sample.start + pending.frame.sample.state.timeOffset
	if !isFinite(childTime) {
		childTime = 0
	}
	p.drawMotionStencil(
		walk,
		pending.key,
		max(0, childTime),
		ctx,
		pending.frame.depth+1,
		pending.layerPath,
		pending.slot+"/!motion",
		pending.drawOrder,
		pending.stack,
		pending.env,
	)
	if pending.register {
		// The label was reserved at queue time (duplicate detection); fill in
		// the emitted span now that the deferred player has run.
		pending.scope[pending.label] = stencilDrawRange{first: start, end: len(walk.draws)}
	}
}
