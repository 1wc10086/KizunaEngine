// SPDX-License-Identifier: GPL-3.0-or-later

package emote

// E-mote type-4 Particle.
//
// Ported from eluna_rs emote.rs (parse_particle_static_config,
// ParticleFrameState, particle_rng_next, spawn_particle_instance,
// particle_spawn_count, remap_particle_with_emitter_transform). Only the
// Siglus parse path wires parseParticleConfig and only the Siglus stencil
// walk calls drawEmitter, so YU-RIS players keep their existing behavior.

import "math"

const (
	particleTau = 2 * math.Pi
	// particleSpawnGuard bounds the catch-up loop when the countdown is far
	// behind (damaged or extreme fmin/fmax data).
	particleSpawnGuard = 4096
	// particleEpsilon is the f32 EPSILON used by the native comparisons.
	particleEpsilon = 1.1920929e-07
)

type particleMotionRef struct {
	object string
	motion string
}

// particleConfig mirrors native layerInfo+740 type-4 static fields.
type particleConfig struct {
	particle            int
	maxNum              int
	accelRatio          float64
	inheritAngle        bool
	inheritOpacity      int
	inheritVelocity     int
	flyDirection        int
	applyZoomToVelocity int
	deleteOutsideScreen bool
	motionList          []particleMotionRef
	triVolume           bool
}

// parseParticleConfig reads the type-4 emitter fields. It returns nil for any
// other layer type, matching parse_particle_static_config.
func parseParticleConfig(layer psbObject) *particleConfig {
	if tag(layer["type"], 0) != 4 {
		return nil
	}
	return &particleConfig{
		particle:            tag(layer["particle"], 0),
		maxNum:              max(0, tag(layer["particleMaxNum"], 0)),
		accelRatio:          particleFinite(number(layer["particleAccelRatio"], 1), 1),
		inheritAngle:        tag(layer["particleInheritAngle"], 0) != 0,
		inheritOpacity:      tag(layer["particleInheritOpacity"], 1),
		inheritVelocity:     tag(layer["particleInheritVelocity"], 0),
		flyDirection:        tag(layer["particleFlyDirection"], 0),
		applyZoomToVelocity: tag(layer["particleApplyZoomToVelocity"], 0),
		deleteOutsideScreen: tag(layer["particleDeleteOutsideScreen"], 0) != 0,
		motionList:          parseParticleMotionList(layer),
		triVolume:           tag(layer["particleTriVolume"], 0) != 0,
	}
}

// parseParticleMotionList accepts both encodings recovered from the DLL: a
// list of [object, motion] pairs, or objects with object/src/"0" and
// motion/name/"1" fields.
func parseParticleMotionList(layer psbObject) []particleMotionRef {
	items := values(layer["particleMotionList"])
	if items == nil {
		return nil
	}
	out := make([]particleMotionRef, 0, len(items))
	for _, item := range items {
		if pair := values(item); pair != nil {
			if len(pair) < 2 {
				continue
			}
			objectName, motionName := text(pair[0]), text(pair[1])
			if objectName == "" || motionName == "" {
				continue
			}
			out = append(out, particleMotionRef{object: objectName, motion: motionName})
			continue
		}
		entry := object(item)
		objectName := particleFirstString(entry, "object", "src", "0")
		motionName := particleFirstString(entry, "motion", "name", "1")
		if objectName == "" || motionName == "" {
			continue
		}
		out = append(out, particleMotionRef{object: objectName, motion: motionName})
	}
	return out
}

// particleFirstString returns the first string-valued field in key order,
// including an empty string, matching PsbValue::field_str chaining.
func particleFirstString(o psbObject, keys ...string) string {
	for _, key := range keys {
		if s, ok := o[key].(string); ok {
			return s
		}
	}
	return ""
}

// particleFrame mirrors the native decoded frame payload at frameInfo+208
// (sub_1033D0E0 defaults).
type particleFrame struct {
	trigger     int
	fmin, fmax  float64
	vmin, vmax  float64
	amin, amax  float64
	zmin, zmax  float64
	rangeSpread float64
}

func defaultParticleFrame() particleFrame {
	return particleFrame{fmin: 10, fmax: 10, zmin: 1, zmax: 1}
}

// readParticleFrame decodes the type-4 "prt" payload of one frame content.
// The bool reports whether the payload is present at all.
func readParticleFrame(content psbObject) (particleFrame, bool) {
	raw, present := content["prt"]
	if !present {
		return particleFrame{}, false
	}
	prt := object(raw)
	frame := defaultParticleFrame()
	frame.trigger = tag(prt["trigger"], 0)
	frame.fmin = number(prt["fmin"], 10)
	frame.fmax = number(prt["fmax"], 10)
	frame.vmin = number(prt["vmin"], 0)
	frame.vmax = number(prt["vmax"], 0)
	frame.amin = number(prt["amin"], 0)
	frame.amax = number(prt["amax"], 0)
	frame.zmin = number(prt["zmin"], 1)
	frame.zmax = number(prt["zmax"], 1)
	frame.rangeSpread = number(prt["range"], 0)
	return frame, true
}

// interpolateParticleFrame linearly interpolates the nine float channels with
// the raw frame factor t. trigger stays the current-frame step value.
func interpolateParticleFrame(a, b *particleFrame, t float64) *particleFrame {
	if a == nil || b == nil {
		return a
	}
	out := *a
	out.fmin = lerp(a.fmin, b.fmin, t)
	out.fmax = lerp(a.fmax, b.fmax, t)
	out.vmin = lerp(a.vmin, b.vmin, t)
	out.vmax = lerp(a.vmax, b.vmax, t)
	out.amin = lerp(a.amin, b.amin, t)
	out.amax = lerp(a.amax, b.amax, t)
	out.zmin = lerp(a.zmin, b.zmin, t)
	out.zmax = lerp(a.zmax, b.zmax, t)
	out.rangeSpread = lerp(a.rangeSpread, b.rangeSpread, t)
	return &out
}

func particleFinite(value, fallback float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fallback
	}
	return value
}

// particleRNGNext is the deterministic xorshift64* stream. The native manager
// RNG seed is host-global and absent from the PSB, so the distribution and
// call order are preserved rather than the exact numbers.
func particleRNGNext(state *uint64) float64 {
	x := *state
	if x == 0 {
		x = 1
	}
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	*state = x
	bits := (x * 0x2545F4914F6CDD1D) >> 40
	return float64(bits) / float64(1<<24)
}

func particleRandomRange(state *uint64, a, b float64) float64 {
	lo := particleFinite(a, 0)
	hi := particleFinite(b, lo)
	return lo + (hi-lo)*particleRNGNext(state)
}

func particleRandomIndex(state *uint64, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	index := int(math.Floor(particleRNGNext(state) * float64(count)))
	if index > count-1 {
		index = count - 1
	}
	if index < 0 {
		index = 0
	}
	return index, true
}

// particleTransformFromAffine converts Go's affine {a,b,c,d,x,y} to the
// native EmoteTransform2D array [m11, m12, m21, m22, tx, ty]. Go composes
// point() as (a*x+c*y+x, b*x+d*y+y), so m12 is c and m21 is b.
func particleTransformFromAffine(m affine) [6]float64 {
	return [6]float64{m.a, m.c, m.b, m.d, m.x, m.y}
}

func particleTransformVector(transform [6]float64, v [2]float64) [2]float64 {
	return [2]float64{
		transform[0]*v[0] + transform[1]*v[1],
		transform[2]*v[0] + transform[3]*v[1],
	}
}

// particleTransformScale is sqrt(abs(det(M))), the exact native tri-volume Z
// scale (sub_1038CD60 determinant, fabs, sqrt).
func particleTransformScale(transform [6]float64) float64 {
	return math.Sqrt(math.Abs(transform[0]*transform[3] - transform[1]*transform[2]))
}

func particleEmitterAngleDegrees(transform [6]float64) float64 {
	return math.Atan2(transform[2], transform[0]) * 180 / math.Pi
}

func particleRemEuclid360(value float64) float64 {
	value = math.Mod(value, 360)
	if value < 0 {
		value += 360
	}
	return value
}

// particleMotionLookup resolves a motion's duration and loop flag. ok is
// false when the motion is missing, which the native code treats as finished.
type particleMotionLookup func(objectName, motionName string) (last float64, looped bool, ok bool)

// playerParticleMotion binds the lookup to the parsed model.
func playerParticleMotion(p *Player, objectName, motionName string) (float64, bool, bool) {
	if p == nil || p.model == nil {
		return 0, false, false
	}
	m := p.model.motions[motionKey{object: objectName, name: motionName}]
	if m == nil {
		return 0, false, false
	}
	return m.last, m.loop >= 0 && m.loop < m.last, true
}

func particleInstanceFinished(lookup particleMotionLookup, particle *particleInstance) bool {
	if particle == nil {
		return true
	}
	if lookup == nil {
		return true
	}
	last, looped, ok := lookup(particle.objectName, particle.motionName)
	if !ok {
		return true
	}
	return !looped && last > 0 && particle.ageTicks >= last
}

// particleEmitterState is the per-StepFrame emitter transform snapshot.
type particleEmitterState struct {
	transform  [6]float64
	position   [3]float64
	opacity    float64
	coordinate int
}

func particleAffineInverseLinear(transform [6]float64) ([4]float64, bool) {
	det := transform[0]*transform[3] - transform[1]*transform[2]
	if math.IsNaN(det) || math.IsInf(det, 0) || math.Abs(det) <= particleEpsilon {
		return [4]float64{}, false
	}
	inv := 1 / det
	return [4]float64{
		transform[3] * inv,
		-transform[1] * inv,
		-transform[2] * inv,
		transform[0] * inv,
	}, true
}

func particleApplyLinear4(m [4]float64, point [2]float64) [2]float64 {
	return [2]float64{
		m[0]*point[0] + m[1]*point[1],
		m[2]*point[0] + m[3]*point[1],
	}
}

// remapParticleWithEmitterTransform carries live particles (and their
// velocities) from the previous emitter frame into the current one when
// inheritVelocity==2.
func remapParticleWithEmitterTransform(particle *particleInstance, previousOrigin, currentOrigin [3]float64, previousTransform, currentTransform [6]float64, coordinate int) {
	if particle == nil {
		return
	}
	inv, ok := particleAffineInverseLinear(previousTransform)
	if !ok {
		return
	}
	currentLinear := [4]float64{
		currentTransform[0], currentTransform[1],
		currentTransform[2], currentTransform[3],
	}
	if coordinate == 1 {
		rel := [2]float64{
			particle.position[0] - previousOrigin[0],
			particle.position[2] - previousOrigin[2],
		}
		local := particleApplyLinear4(inv, rel)
		mapped := particleApplyLinear4(currentLinear, local)
		particle.position[0] = currentOrigin[0] + mapped[0]
		particle.position[2] = currentOrigin[2] + mapped[1]
		localV := particleApplyLinear4(inv, [2]float64{particle.velocity[0], particle.velocity[2]})
		mappedV := particleApplyLinear4(currentLinear, localV)
		particle.velocity[0] = mappedV[0]
		particle.velocity[2] = mappedV[1]
		return
	}
	rel := [2]float64{
		particle.position[0] - previousOrigin[0],
		particle.position[1] - previousOrigin[1],
	}
	local := particleApplyLinear4(inv, rel)
	mapped := particleApplyLinear4(currentLinear, local)
	particle.position[0] = currentOrigin[0] + mapped[0]
	particle.position[1] = currentOrigin[1] + mapped[1]
	localV := particleApplyLinear4(inv, [2]float64{particle.velocity[0], particle.velocity[1]})
	mappedV := particleApplyLinear4(currentLinear, localV)
	particle.velocity[0] = mappedV[0]
	particle.velocity[1] = mappedV[1]
}

// particleInstance is one live child MMotionPlayer.
type particleInstance struct {
	serial           uint64
	objectName       string
	motionName       string
	ageTicks         float64
	position         [3]float64
	velocity         [3]float64
	angleDegrees     float64
	zoom             float64
	opacity          float64
	accelRatio       float64
	hasEnteredScreen bool
}

// particleEmitter is the persistent native type-4 emitter state.
type particleEmitter struct {
	initialized      bool
	countdownTicks   float64
	rngState         uint64
	nextSerial       uint64
	lastPosition     [3]float64
	lastTransform    [6]float64
	lastAngleDegrees float64
	particles        []particleInstance

	// Go-side bookkeeping: one StepFrame per emitter per Advance, trigger
	// detection from the serialized frame cursor, and liveness for the host
	// dirty flag.
	lastFrameIndex  int
	hasFrameIndex   bool
	triggerScope    motionKey
	hasTriggerScope bool
	lastSeenPass    uint64
}

// newParticleEmitter seeds the stream from the structural layer path with
// FNV-1a, like ParticleEmitterRuntime::new.
func newParticleEmitter(key string, state particleEmitterState, angle float64) *particleEmitter {
	seed := uint64(0xcbf29ce484222325)
	for i := 0; i < len(key); i++ {
		seed ^= uint64(key[i])
		seed *= 0x100000001b3
	}
	if seed == 0 {
		seed = 1
	}
	return &particleEmitter{
		rngState:         seed,
		lastPosition:     state.position,
		lastTransform:    state.transform,
		lastAngleDegrees: angle,
	}
}

// spawnParticleInstance mirrors spawn_particle_instance, including the exact
// order of RNG draws.
func spawnParticleInstance(lookup particleMotionLookup, emitter particleEmitterState, frame particleFrame, config *particleConfig, runtime *particleEmitter, deltaTicks float64) *particleInstance {
	if config == nil || runtime == nil {
		return nil
	}
	motionIndex, ok := particleRandomIndex(&runtime.rngState, len(config.motionList))
	if !ok {
		return nil
	}
	motionRef := config.motionList[motionIndex]
	var local [3]float64
	switch config.particle {
	case 1:
		azimuth := particleRandomRange(&runtime.rngState, 0, particleTau)
		if config.triVolume {
			polar := particleRandomRange(&runtime.rngState, 0, particleTau)
			radius := math.Cbrt(particleRNGNext(&runtime.rngState)) * 16
			local[0] = math.Cos(azimuth) * math.Cos(polar) * radius
			local[1] = math.Sin(azimuth) * math.Cos(polar) * radius
			local[2] = math.Sin(polar) * radius
		} else {
			radius := math.Sqrt(particleRNGNext(&runtime.rngState)) * 16
			local[0] = math.Cos(azimuth) * radius
			local[1] = math.Sin(azimuth) * radius
		}
	case 2:
		local[0] = particleRandomRange(&runtime.rngState, -16, 16)
		local[1] = particleRandomRange(&runtime.rngState, -16, 16)
		if config.triVolume {
			local[2] = particleRandomRange(&runtime.rngState, -16, 16)
		}
	}

	transformed := particleTransformVector(emitter.transform, [2]float64{local[0], local[1]})
	zOffset := local[2] * particleTransformScale(emitter.transform)
	coordinate := emitter.coordinate
	position := emitter.position
	if coordinate == 1 {
		position[0] += transformed[0]
		position[2] += transformed[1]
		position[1] += zOffset
	} else {
		position[0] += transformed[0]
		position[1] += transformed[1]
		position[2] += zOffset
	}

	speed := particleRandomRange(&runtime.rngState, frame.vmin, frame.vmax)
	var directionDegrees float64
	switch config.flyDirection {
	case 1:
		directionDegrees = math.Atan2(transformed[1], transformed[0]) * 180 / math.Pi
	case 2:
		directionDegrees = math.Atan2(transformed[1], transformed[0])*180/math.Pi + 180
	default:
		directionDegrees = particleEmitterAngleDegrees(emitter.transform)
	}
	spread := particleRandomRange(&runtime.rngState, -frame.rangeSpread, frame.rangeSpread)
	directionDegrees += spread
	direction := directionDegrees * math.Pi / 180

	horizontalFactor := 1.0
	zFactor := 0.0
	if (config.flyDirection == 1 || config.flyDirection == 2) && zOffset != 0 {
		horizontal := math.Hypot(transformed[0], transformed[1])
		distance := math.Hypot(horizontal, zOffset)
		if distance > particleEpsilon {
			horizontalFactor = horizontal / distance
			zFactor = zOffset / distance
			if config.flyDirection == 2 {
				zFactor = -zFactor
			}
		}
	}

	if config.flyDirection == 2 && lookup != nil {
		if last, _, ok := lookup(motionRef.object, motionRef.motion); ok {
			durationSeconds := last / 60
			distance := math.Sqrt(transformed[0]*transformed[0] + transformed[1]*transformed[1] + zOffset*zOffset)
			if durationSeconds > particleEpsilon {
				if math.Abs(config.accelRatio-1) <= particleEpsilon {
					speed = distance / durationSeconds / 60
				} else if config.accelRatio > 0 {
					growth := math.Pow(config.accelRatio, durationSeconds)
					denom := growth - 1
					if math.Abs(denom) > particleEpsilon {
						speed = math.Log(config.accelRatio) * distance / denom / 60
					}
				}
			}
		}
	}

	var velocity [3]float64
	if coordinate == 1 {
		velocity[0] = math.Cos(direction) * speed * horizontalFactor
		velocity[2] = math.Sin(direction) * speed * horizontalFactor
		velocity[1] = speed * zFactor
	} else {
		velocity[0] = math.Cos(direction) * speed * horizontalFactor
		velocity[1] = math.Sin(direction) * speed * horizontalFactor
		velocity[2] = speed * zFactor
	}

	angleRandom := particleRandomRange(&runtime.rngState, frame.amin, frame.amax)
	flipX := emitter.transform[0] < 0
	flipY := emitter.transform[3] < 0
	if flipX != flipY {
		angleRandom = -angleRandom
	}
	var angleDegrees float64
	if config.inheritAngle {
		inherited := directionDegrees
		if flipX {
			inherited += 180
		}
		angleDegrees = particleRemEuclid360(inherited + angleRandom)
	} else {
		angleDegrees = particleRemEuclid360(angleRandom)
	}

	zoom := particleRandomRange(&runtime.rngState, frame.zmin, frame.zmax)
	if config.flyDirection != 2 {
		switch config.applyZoomToVelocity {
		case 1:
			for i := range velocity {
				velocity[i] *= zoom
			}
		case 2:
			if math.Abs(zoom) > particleEpsilon {
				for i := range velocity {
					velocity[i] /= zoom
				}
			}
		}
	}

	if config.inheritVelocity == 1 && deltaTicks > particleEpsilon {
		for i := 0; i < 3; i++ {
			velocity[i] += (emitter.position[i] - runtime.lastPosition[i]) / deltaTicks
		}
	}

	opacity := 1.0
	if config.inheritOpacity != 0 {
		opacity = emitter.opacity
	}
	serial := runtime.nextSerial
	runtime.nextSerial++
	return &particleInstance{
		serial:       serial,
		objectName:   motionRef.object,
		motionName:   motionRef.motion,
		position:     position,
		velocity:     velocity,
		angleDegrees: angleDegrees,
		zoom:         zoom,
		opacity:      opacity,
		accelRatio:   config.accelRatio,
	}
}

// particleSpawnCount mirrors particle_spawn_count. triggered is the native
// layer+36 dirty bit for the current serialized frame transition.
func particleSpawnCount(visible bool, frame particleFrame, runtime *particleEmitter, triggered bool, deltaTicks float64) int {
	if runtime == nil {
		return 0
	}
	if !visible {
		runtime.initialized = false
		return 0
	}
	if frame.trigger == 1 {
		runtime.initialized = true
		if !triggered {
			return 0
		}
		count := math.Floor(particleRandomRange(&runtime.rngState, frame.fmin, frame.fmax))
		return int(bounded(count, 0, particleSpawnGuard))
	}
	if frame.fmin <= 0 || frame.fmax <= 0 {
		runtime.initialized = true
		return 0
	}
	if !runtime.initialized {
		runtime.initialized = true
		lo := 60 / max(frame.fmin, particleEpsilon)
		hi := 60 / max(frame.fmax, particleEpsilon)
		runtime.countdownTicks += particleRandomRange(&runtime.rngState, lo, hi)
	}
	runtime.countdownTicks -= max(deltaTicks, 0)
	count, guard := 0, 0
	for runtime.countdownTicks <= 0 && guard < particleSpawnGuard {
		count++
		guard++
		lo := 60 / max(frame.fmin, particleEpsilon)
		hi := 60 / max(frame.fmax, particleEpsilon)
		interval := math.Abs(particleRandomRange(&runtime.rngState, lo, hi))
		runtime.countdownTicks += max(interval, particleEpsilon)
	}
	return count
}
