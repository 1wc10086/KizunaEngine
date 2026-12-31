// SPDX-License-Identifier: GPL-3.0-or-later

package emote

// Type-4 Particle runtime and draw pass.
//
// The Rust reference keeps this state on EmoteStaticScene between StepFrame
// calls. The Go player owns the same persistent map in particleRuntime, keyed
// by the structural layer slot path, so re-rendering one host tick is
// idempotent while particles keep their serials and RNG stream.

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
)

type particleRuntime struct {
	emitters     map[string]*particleEmitter
	pendingTicks float64
	passSeq      uint64
	passSet      bool
	passCount    uint64
	// joinTarget transfer list: emitters owned by joinable type-4 layers in
	// traversal order. The pool is built during one pass and consumed by the
	// next, mirroring JoinReusePool's emitter half.
	joinPool   []*particleEmitter
	joinCursor int
	joinNext   []*particleEmitter
	joinDone   map[string]struct{}
}

// advance accumulates the host clock between scene builds, independently
// of wrapped motion time and even if no emitter was visible last frame.
func (r *particleRuntime) advance(deltaTicks float64) {
	if r.passSet {
		r.pendingTicks += deltaTicks
	}
}

// fork deep-copies mutable playback state; the template and its copies must
// not share particle instances.
func (r *particleRuntime) fork() particleRuntime {
	out := particleRuntime{
		pendingTicks: r.pendingTicks, passSeq: r.passSeq, passSet: r.passSet, passCount: r.passCount,
	}
	if len(r.emitters) == 0 {
		return out
	}
	out.emitters = make(map[string]*particleEmitter, len(r.emitters))
	for key, emitter := range r.emitters {
		clone := *emitter
		clone.particles = append([]particleInstance(nil), emitter.particles...)
		out.emitters[key] = &clone
	}
	// Join candidates can outlive a slot in the current scene. Copy the
	// candidate snapshots rather than sharing their live particle slices.
	for _, entry := range r.joinNext {
		clone := *entry
		clone.particles = append([]particleInstance(nil), entry.particles...)
		out.joinNext = append(out.joinNext, &clone)
	}
	return out
}

const (
	// maxParticleEmitters bounds persistent per-path emitter state. The native
	// map only grows, but a damaged scene could mint unbounded particle child
	// paths; keep the oldest-seen entries bounded instead.
	maxParticleEmitters = 4096
	// particleEmitterIdleFrames drops emitters whose owning layer has been
	// absent long enough that it can no longer be resumed.
	particleEmitterIdleFrames = 600
)

// beginPass consumes the scene delta once. Rebuilding for a variable change
// at the same host time can resample emitters without aging particles twice.
func (r *particleRuntime) beginPass(p *Player) float64 {
	if r.passSet && r.passSeq == p.frameSeq {
		return 0
	}
	r.passSet, r.passSeq = true, p.frameSeq
	r.passCount++
	r.pruneEmitters()
	r.joinPool, r.joinCursor, r.joinNext, r.joinDone = r.joinNext, 0, nil, nil
	delta := r.pendingTicks
	r.pendingTicks = 0
	if p.paused {
		return 0
	}
	return delta
}

// takeJoinEmitter consumes the next compatible previous emitter for a
// joinTarget layer. first is false when this layer was already processed in
// the current pass (for example by a second draw walk in the same frame).
func (r *particleRuntime) takeJoinEmitter(key string) (previous *particleEmitter, first bool) {
	if r.joinDone == nil {
		r.joinDone = make(map[string]struct{})
	}
	if _, done := r.joinDone[key]; done {
		return nil, false
	}
	r.joinDone[key] = struct{}{}
	if r.joinCursor < len(r.joinPool) {
		previous = r.joinPool[r.joinCursor]
		r.joinCursor++
	}
	return previous, true
}

func (r *particleRuntime) pruneEmitters() {
	for key, emitter := range r.emitters {
		if emitter.lastSeenPass+particleEmitterIdleFrames < r.passCount {
			delete(r.emitters, key)
		}
	}
	for len(r.emitters) > maxParticleEmitters {
		oldestKey := ""
		var oldest uint64
		first := true
		for key, emitter := range r.emitters {
			if first || emitter.lastSeenPass < oldest {
				oldestKey, oldest, first = key, emitter.lastSeenPass, false
			}
		}
		delete(r.emitters, oldestKey)
	}
}

// drawEmitter is the StepFrameParticle entry for one type-4 layer. The
// Siglus stencil walk calls it after ordinary and nested Model scopes.
func (r *particleRuntime) drawEmitter(p *Player, walk *stencilWalk, frame *motionLayerPose, clip image.Rectangle, depth int, stack []stencilAncestor, env emoteDrawEnv) {
	if r == nil || p == nil || walk == nil || frame == nil || frame.layer == nil || walk.budget <= 0 {
		return
	}
	config := frame.layer.particle
	payload := frame.sample.state.particle
	if config == nil || payload == nil {
		return
	}
	key := frame.slot
	if key != "" {
		key += "\x00" + frame.path
	} else {
		key = frame.path
	}
	if key == "" {
		key = "motion/" + frame.motion.object + "/" + frame.motion.name + "/rank/" + strconv.Itoa(frame.layer.rank)
	}
	ctx := frame.context
	// Native EmoteTransform2D is [m11, m12, m21, m22, tx, ty], while Go's
	// affine is {a,b,c,d,x,y} with point() = (a*x+c*y+x, b*x+d*y+y).
	transform := particleTransformFromAffine(ctx.matrix)
	viewX := float64(p.w)/2 - p.origin[0]
	viewY := float64(p.h)/2 - p.origin[1]
	// The native raw XYZ lives in model space, before the public player
	// transform; the Go affine already includes that view translation.
	state := particleEmitterState{
		transform:  transform,
		position:   [3]float64{ctx.matrix.x - viewX, ctx.matrix.y - viewY, ctx.z},
		opacity:    ctx.alpha,
		coordinate: ctx.plane,
	}
	angle := particleEmitterAngleDegrees(transform)
	if r.emitters == nil {
		r.emitters = make(map[string]*particleEmitter)
	}
	joinPrevious, joinFirst := (*particleEmitter)(nil), false
	if frame.layer.joinTarget && !strings.Contains(frame.slot, "/!particle/") {
		joinPrevious, joinFirst = r.takeJoinEmitter(key)
		if joinFirst && joinPrevious != nil {
			// sub_103A20E0 transfers type-4 runtime ownership to the replacement
			// layer; an existing same-path emitter always wins.
			if _, exists := r.emitters[key]; !exists {
				clone := *joinPrevious
				clone.particles = append([]particleInstance(nil), joinPrevious.particles...)
				r.emitters[key] = &clone
			}
		}
	}
	emitter := r.emitters[key]
	if emitter == nil {
		// The reference seeds its RNG from the authored path; the structural
		// prefix in the map key only disambiguates duplicate layer names.
		emitter = newParticleEmitter(frame.path, state, angle)
		r.emitters[key] = emitter
	}
	if joinFirst {
		r.joinNext = append(r.joinNext, emitter)
	}
	emitter.lastSeenPass = r.passCount
	if !emitter.hasTriggerScope || emitter.triggerScope != frame.motion {
		emitter.triggerScope, emitter.hasTriggerScope = frame.motion, true
		emitter.hasFrameIndex = false
	}
	triggered := frame.sample.frameIndex >= 0 && frame.sample.frameType != 0 &&
		(!emitter.hasFrameIndex || emitter.lastFrameIndex != frame.sample.frameIndex)
	emitter.lastFrameIndex, emitter.hasFrameIndex = frame.sample.frameIndex, true
	// HOLD preserves visibility and emitter parameters without triggering.
	r.stepEmitter(p, emitter, state, angle, config, *payload, triggered, ctx.alpha > 0, walk.particleDelta)

	var screen [4]float64
	hasScreen := false
	if walk.particleScreen != nil {
		// Authored Feedback bounds are model-space; child draw bounds are
		// canvas-space, so re-apply the public view translation.
		bounds := *walk.particleScreen
		screen = [4]float64{bounds[0] + viewX, bounds[1] + viewY, bounds[2] + viewX, bounds[3] + viewY}
		if screen[0] > screen[2] {
			screen[0], screen[2] = screen[2], screen[0]
		}
		if screen[1] > screen[3] {
			screen[1], screen[3] = screen[3], screen[1]
		}
		hasScreen = true
	}
	snapshot := append([]particleInstance(nil), emitter.particles...)
	var outside []uint64
	for i := range snapshot {
		if walk.budget <= 0 || len(walk.draws) >= maxDrawItems {
			break
		}
		particle := snapshot[i]
		start := len(walk.draws)
		startEmitters := len(walk.emitters)
		startModels := p.model3d.outputCount()
		startShapes := len(p.shapeFrames)
		startCameras := len(p.cameraScopes)
		child := particleChildContext(frame, particle, clip, viewX, viewY)
		path := frame.path + "/@particle/" + strconv.FormatUint(particle.serial, 10)
		// The structural slot keeps emission order on Z ties: deferred
		// particle children sort after their emitter using the same padded
		// numeric index scheme as authored siblings.
		slot := frame.slot + "/!particle/" + motionSlotIndex(particle.serial)
		p.drawMotionStencil(
			walk,
			motionKey{object: particle.objectName, name: particle.motionName},
			particle.ageTicks, child, depth+1, path, slot,
			emoteLayerPath(frame.drawOrder, motionSlotIndex(particle.serial)), stack, env,
		)
		applyParentParticleClip(walk.draws[start:], env)
		if !config.deleteOutsideScreen || !hasScreen {
			continue
		}
		bounds, ok := particleDrawBounds(walk.draws[start:])
		if !ok {
			continue
		}
		inside := particleRectsOverlap(bounds, screen)
		native := emitter.find(particle.serial)
		if native == nil {
			continue
		}
		if inside {
			native.hasEnteredScreen = true
		} else if native.hasEnteredScreen {
			outside = append(outside, particle.serial)
			// Native sub_10357200 removes the child player before the
			// surviving players enter their final StepFrame loop; roll back
			// the materialized draw output to preserve that visibility.
			walk.draws = walk.draws[:start]
			walk.emitters = walk.emitters[:startEmitters]
			p.model3d.truncateOutput(startModels)
			p.shapeFrames = p.shapeFrames[:startShapes]
			p.cameraScopes = p.cameraScopes[:startCameras]
		}
	}
	if len(outside) > 0 {
		emitter.particles = slices.DeleteFunc(emitter.particles, func(particle particleInstance) bool {
			return slices.Contains(outside, particle.serial)
		})
	}
}

func (r *particleRuntime) stepEmitter(p *Player, emitter *particleEmitter, state particleEmitterState, angle float64, config *particleConfig, frame particleFrame, triggered, visible bool, delta float64) {
	lookup := func(objectName, motionName string) (float64, bool, bool) {
		return playerParticleMotion(p, objectName, motionName)
	}
	if config.inheritVelocity == 2 && emitter.initialized &&
		(emitter.lastPosition != state.position || emitter.lastTransform != state.transform) {
		for i := range emitter.particles {
			particle := &emitter.particles[i]
			remapParticleWithEmitterTransform(particle, emitter.lastPosition, state.position, emitter.lastTransform, state.transform, state.coordinate)
			particle.angleDegrees = particleRemEuclid360(particle.angleDegrees + (angle - emitter.lastAngleDegrees))
		}
	}
	if config.inheritOpacity == 2 {
		for i := range emitter.particles {
			emitter.particles[i].opacity = state.opacity
		}
	}
	if delta > 0 {
		for i := range emitter.particles {
			particle := &emitter.particles[i]
			for axis := 0; axis < 3; axis++ {
				particle.position[axis] += particle.velocity[axis] * delta
			}
			accel := 0.0
			if particle.accelRatio > 0 {
				accel = math.Pow(particle.accelRatio, delta/60)
			}
			for axis := range particle.velocity {
				particle.velocity[axis] *= accel
			}
			particle.ageTicks += delta
		}
	}
	emitter.particles = slices.DeleteFunc(emitter.particles, func(particle particleInstance) bool {
		return particleInstanceFinished(lookup, &particle)
	})
	spawnCount := particleSpawnCount(visible, frame, emitter, triggered, delta)
	for i := 0; i < spawnCount; i++ {
		if particle := spawnParticleInstance(lookup, state, frame, config, emitter, delta); particle != nil {
			emitter.particles = append(emitter.particles, *particle)
		}
	}
	if config.maxNum == 0 {
		emitter.particles = emitter.particles[:0]
	} else if len(emitter.particles) > config.maxNum {
		emitter.particles = slices.Delete(emitter.particles, 0, len(emitter.particles)-config.maxNum)
	}
	emitter.lastPosition = state.position
	emitter.lastTransform = state.transform
	emitter.lastAngleDegrees = angle
}

func (e *particleEmitter) find(serial uint64) *particleInstance {
	for i := range e.particles {
		if e.particles[i].serial == serial {
			return &e.particles[i]
		}
	}
	return nil
}

// particleChildContext builds the independent child MMotionPlayer scope for
// one particle: translation to the particle position, rotation/zoom linear
// block, inherited opacity, and the emitter's MeshChain/mask lineage.
// position is model-space (view removed); viewX/viewY restore canvas space.
func particleChildContext(frame *motionLayerPose, particle particleInstance, clip image.Rectangle, viewX, viewY float64) poseContext {
	linear := rotate(particle.angleDegrees).then(affine{a: particle.zoom, d: particle.zoom})
	ctx := frame.context
	x := particle.position[0] + viewX
	y := particle.position[1] + viewY
	ctx.matrix = affine{
		a: linear.a, b: linear.b, c: linear.c, d: linear.d,
		x: x, y: y,
	}
	// In XZ, child transforms use the parent's linear block on the X/Z
	// delta but add it to the raw XYZ origin, not to the projected Z.
	ctx.z = particle.position[2]
	ctx.linear = linearPose{sx: particle.zoom, sy: particle.zoom, angle: particle.angleDegrees}
	ctx.alpha = particle.opacity
	ctx.clip = clip
	ctx.motionRoot = &motionRootState{}
	ctx.motionIndependentInherit = false
	ctx.meshChain = frame.context.meshChain
	ctx.meshCombineStart = frame.context.meshCombineStart
	ctx.meshInherit = nil
	ctx.meshSync = nil
	// A particle child is a new MMotionPlayer: its mesh subdivision starts
	// from the player defaults and is only overridden by its own layers.
	ctx.meshDivX, ctx.meshDivY = 1, 1
	return ctx
}

func applyParentParticleClip(draws []stencilComposedDraw, env emoteDrawEnv) {
	if !env.hasClipRect {
		return
	}
	for i := range draws {
		draw := &draws[i].draw
		if !draw.hasClipRect {
			draw.clipRect, draw.hasClipRect = env.clipRect, true
			continue
		}
		if rect, ok := particleIntersectClipRect(env.clipRect, draw.clipRect); ok {
			draw.clipRect = rect
		} else {
			// intersect_clip_rect(...).or(Some(parent_rect)): an empty
			// intersection falls back to the parent rectangle.
			draw.clipRect = env.clipRect
		}
	}
}

func particleIntersectClipRect(a, b [4]float64) ([4]float64, bool) {
	rect := [4]float64{
		max(a[0], b[0]), max(a[1], b[1]),
		min(a[2], b[2]), min(a[3], b[3]),
	}
	return rect, rect[0] <= rect[2] && rect[1] <= rect[3]
}

func particleRectsOverlap(a, b [4]float64) bool {
	// sub_103478B0: strict rectangle overlap; touching an edge is outside.
	return a[0] < b[2] && b[0] < a[2] && a[1] < b[3] && b[1] < a[3]
}

// particleDrawBounds is the Go equivalent of compute_bounds over one child
// player's materialized sprites.
func particleDrawBounds(draws []stencilComposedDraw) ([4]float64, bool) {
	var rect [4]float64
	set := false
	for i := range draws {
		draw := &draws[i].draw
		if draw.opacity <= 0 || draw.tex == nil {
			continue
		}
		next, ok := particleSpriteBounds(draw)
		if !ok {
			continue
		}
		if !set {
			rect, set = next, true
			continue
		}
		rect[0], rect[1] = min(rect[0], next[0]), min(rect[1], next[1])
		rect[2], rect[3] = max(rect[2], next[2]), max(rect[3], next[3])
	}
	return rect, set
}

func particleSpriteBounds(draw *spriteDraw) ([4]float64, bool) {
	if draw == nil || draw.tex == nil || draw.icon.Rect.Empty() {
		return [4]float64{}, false
	}
	w, h := float64(draw.icon.Rect.Dx()), float64(draw.icon.Rect.Dy())
	originX, originY := draw.icon.OriginX, draw.icon.OriginY
	u0, v0, u1, v1 := 0.0, 0.0, 1.0, 1.0
	if draw.meshA != nil {
		u0, v0, u1, v1 = particleMeshControlBounds(draw.meshA)
		if draw.meshB != nil {
			bu0, bv0, bu1, bv1 := particleMeshControlBounds(draw.meshB)
			u0, v0 = min(u0, bu0), min(v0, bv0)
			u1, v1 = max(u1, bu1), max(v1, bv1)
		}
	}
	corners := [4][2]float64{
		{u0*w - originX, v0*h - originY},
		{u1*w - originX, v0*h - originY},
		{u0*w - originX, v1*h - originY},
		{u1*w - originX, v1*h - originY},
	}
	rect := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, corner := range corners {
		x, y := draw.matrix.point(corner[0], corner[1])
		if math.IsNaN(x) || math.IsNaN(y) {
			continue
		}
		rect[0], rect[1] = min(rect[0], x), min(rect[1], y)
		rect[2], rect[3] = max(rect[2], x), max(rect[3], y)
	}
	if rect[0] > rect[2] || rect[1] > rect[3] {
		return [4]float64{}, false
	}
	return rect, true
}

func particleMeshControlBounds(mesh *bezierPatch) (u0, v0, u1, v1 float64) {
	u0, v0 = math.Inf(1), math.Inf(1)
	u1, v1 = math.Inf(-1), math.Inf(-1)
	for _, point := range mesh.xy {
		if math.IsNaN(point[0]) || math.IsNaN(point[1]) {
			continue
		}
		u0, v0 = min(u0, point[0]), min(v0, point[1])
		u1, v1 = max(u1, point[0]), max(v1, point[1])
	}
	if u0 > u1 || v0 > v1 {
		return 0, 0, 1, 1
	}
	return u0, v0, u1, v1
}
