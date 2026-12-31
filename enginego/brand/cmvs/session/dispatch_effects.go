// 实际接入四槽粒子效果池，保留原版参数数目、随机序列和释放顺序。
package session

import (
	"fmt"
	"kizuna/enginego/core"
	"math"
)

func (s *Session) effectPool() *effPool {
	if s.effects == nil {
		s.effects = effNewPool()
	}
	return s.effects
}

func (s *Session) effectImage(name []byte) (*effImage, error) {
	pixels, found, err := s.loadImage(name)
	if err != nil || !found {
		return nil, err
	}
	return &effImage{Name: append([]byte(nil), name...), Pixels: pixels, Alpha: true}, nil
}

func (s *Session) particleCommand(c *callCtx) (bool, error) {
	count := 1
	switch c.cmd {
	case 0x2a1, 0x2a2, 0x2a4, 0x2a5:
		count = 8
	case 0x2a3, 0x2a6, 0x2a7:
		count = 6
	case 0x2a8:
		count = 4
	}
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	if args[0] >= 4 {
		return c.finish(count)
	}
	slot := uint8(args[0])
	pool := s.effectPool()
	if c.cmd == 0x2a0 {
		if err := pool.replaceSlot(slot, effectAudio{s}); err != nil {
			return false, err
		}
		return c.finish(1)
	}
	if c.cmd == 0x2ae {
		result := ^uint32(0)
		if value, ok := pool.queryLegacyEffect(slot); ok {
			result = value
		} else if fragments := pool.Fragments[slot]; fragments != nil {
			if !fragments.Complete {
				result = 0
			}
		} else if !pool.hasSlot(slot) {
			return false, fmt.Errorf("cmvs: effect query requires an existing effect")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(result)
		return false, nil
	}
	random := effNewRandom(s.randState)
	if c.cmd == 0x2a8 {
		if args[1] > 255 {
			return false, fmt.Errorf("cmvs: fragment source outside 0..255")
		}
		object := s.scene.Objects[uint8(args[1])]
		if object == nil {
			return c.finish(4)
		}
		size := [2]uint32{}
		if object.Image != nil {
			size = [2]uint32{uint32(object.Image.W), uint32(object.Image.H)}
		}
		if args[2] == 0 || args[2] > 32767 || size[0] > 32767 || size[1] > 32767 ||
			uint64((size[0]+19)/20)*uint64((size[1]+19)/20) > 16384 {
			return false, fmt.Errorf("cmvs: fragment geometry exceeds limit")
		}
		fragments := effNewFragmentEffect(size, [2]uint32{args[2], args[3]}, random)
		if err := pool.replaceSlot(slot, effectAudio{s}); err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		delete(s.scene.Objects, uint8(args[1]))
		object.LogicalSize, fragments.Pool = size, object
		pool.Fragments[slot], s.randState = fragments, random.State
		return false, nil
	}
	name, err := c.m.ResolveString(args[1])
	if err != nil {
		return false, err
	}
	field, err := effNameField(name)
	if err != nil {
		return false, err
	}
	template := &effSavedEffect{Name: field}
	copy(template.Words[:], args[2:])
	switch c.cmd {
	case 0x2a1:
		template.Kind = effSavedLegacyRain
	case 0x2a2:
		template.Kind = effSavedFalling
	case 0x2a3:
		template.Kind = effSavedLegacyFlakes
	case 0x2a4:
		template.Kind = effSavedRain
	case 0x2a5:
		template.Kind = effSavedParticles
	case 0x2a6:
		template.Kind = effSavedCollision
	case 0x2a7:
		template.Kind = effSavedFadingParticles
	default:
		return false, fmt.Errorf("cmvs: unregistered particle command 0x%x", c.cmd)
	}
	raw, err := template.encode()
	if err != nil {
		return false, err
	}
	budget := 64 << 20
	candidate, err := effLoadEffectPools([]effEffectRecord{{Slot: uint16(slot), Bytes: raw}}, s.effectImage, random, &budget, false)
	if err != nil {
		return false, err
	}
	if err := pool.replaceSlot(slot, effectAudio{s}); err != nil {
		return false, err
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	for key, effect := range candidate.Rain {
		pool.Rain[key] = effect
	}
	for key, effect := range candidate.Falling {
		pool.Falling[key] = effect
	}
	for key, effect := range candidate.LegacyFlakes {
		pool.LegacyFlakes[key] = effect
	}
	for key, effect := range candidate.Particles {
		pool.Particles[key] = effect
	}
	for key, effect := range candidate.Collision {
		pool.Collision[key] = effect
	}
	s.randState = random.State
	return false, nil
}

func (s *Session) advanceParticles(delta uint32) error {
	if s.effects == nil || !s.effects.hasEffectPools() {
		return nil
	}
	random := effNewRandom(s.randState)
	view := [3]float32{}
	for i := range view {
		view[i] = math.Float32frombits(s.effectView.Words[i])
	}
	camera := &effCamera{Position: view, Angle: [2]float32{math.Float32frombits(s.effectView.Words[3]), math.Float32frombits(s.effectView.Words[4])}}
	ctx := &effContext{Random: random, View: view, Camera: camera, Audio: effectAudio{s}, Volume: uint32(s.effectiveGain256(s.settings.se, 256) * 256)}
	var triangles []effTriangle
	if len(s.effects.Collision) != 0 && !s.effects.allCollisionFading() {
		var err error
		triangles, err = effCollisionTriangles(func(slot uint8) *sceneObject { return s.scene.Objects[slot] })
		if err != nil {
			return err
		}
	}
	s.effects.advance(delta, ctx, triangles)
	if err := s.effects.advanceLegacy(delta, ctx); err != nil {
		return err
	}
	for i, v := range camera.Position {
		s.effectView.Words[i] = math.Float32bits(v)
	}
	for i, v := range camera.Angle {
		s.effectView.Words[3+i] = math.Float32bits(v)
	}
	s.randState = random.State
	s.beatDirty()
	return nil
}

// legacyEffectCommand 接入旧版 3D 特效构造器，并共享现代粒子效果的四个槽位。
func (s *Session) legacyEffectCommand(c *callCtx) (bool, error) {
	count := 1
	switch c.cmd {
	case 0x290:
		count = 3
	case 0x296:
		count = 2
	case 0x2af:
		count = 4
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	if a[0] > 3 {
		return c.finish(count)
	}
	pool := s.effectPool()
	if c.cmd == 0x2af {
		if !pool.hasSlot(uint8(a[0])) {
			return false, fmt.Errorf("cmvs: effect parameter needs an existing effect")
		}
		if err := pool.setLegacyEffect(a[0], a[1], a[2], a[3]); err != nil {
			return false, err
		}
		return c.finish(count)
	}
	load := func(name []byte) (*effImage, error) {
		img, err := s.effectImage(name)
		if err == nil && img == nil {
			err = fmt.Errorf("cmvs: legacy effect image %q did not decode", name)
		}
		return img, err
	}
	images := func(names [][]byte) ([]effImage, error) {
		out := make([]effImage, 0, len(names))
		for _, name := range names {
			img, err := load(name)
			if err != nil {
				return nil, err
			}
			out = append(out, *img)
		}
		return out, nil
	}
	random := effNewRandom(s.randState)
	var effect effLegacyEffect
	var view *[5]float32
	sounds := map[uint8]string{}
	switch c.cmd {
	case 0x290:
		floor, err := c.m.ResolveString(a[1])
		if err != nil {
			return false, err
		}
		cover, err := c.m.ResolveString(a[2])
		if err != nil {
			return false, err
		}
		imgs, err := images([][]byte{floor, cover})
		if err != nil {
			return false, err
		}
		effect = effNewSnowField(imgs[0], imgs[1])
	case 0x291:
		effect = &effWalk{Base: [3]uint32{0, math.Float32bits(1.5), 0}, Requested: -1}
		view = &[5]float32{0, 1.5, 0, 35, 0}
		sounds = map[uint8]string{16: "se001d.wav", 17: "se001e.wav", 20: "se003c.wav"}
	case 0x292:
		imgs, err := images(effCircleImages[:])
		if err != nil {
			return false, err
		}
		effect = effNewCircle(imgs)
		sounds = map[uint8]string{16: "SE006.ogg", 17: "SE006c.wav"}
	case 0x293:
		effect, err = effNewCurtain(load)
		view = &[5]float32{0, 3.2, 0, 0, 0}
	case 0x294:
		effect, err = effNewMagic(load, random)
		view = &[5]float32{0, 1, 0, 0, 0}
		sounds = map[uint8]string{16: "st03_magic1b.wav"}
	case 0x295:
		imgs, err := images([][]byte{[]byte("ci001a.pb3"), []byte("ci001b.pb3"), []byte("ci001c.pb3")})
		if err != nil {
			return false, err
		}
		effect = effNewSprites(imgs)
		sounds = map[uint8]string{16: "SE035a.ogg", 17: "SE037b.ogg"}
	case 0x296:
		imgs, err := images([][]byte{[]byte("po_bg510c.pb3"), []byte("it008d2.pb3")})
		if err != nil {
			return false, err
		}
		effect = effNewFloatingPlanes(imgs)
	case 0x297:
		effect, err = effNewVortex(load, random)
		view = &[5]float32{}
	}
	if err != nil {
		return false, err
	}
	audio := effectAudio{s}
	if _, err := pool.installLegacy(a[0], effect, audio); err != nil {
		return false, err
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	if s.effectSounds == nil {
		s.effectSounds = make(map[uint8]string)
	}
	for slot, name := range sounds {
		s.effectSounds[slot] = name
	}
	if view != nil {
		for i, v := range view {
			s.effectView.Words[i] = math.Float32bits(v)
		}
	}
	s.randState = random.State
	s.beatDirty()
	return false, nil
}

type effectAudio struct{ session *Session }

func (a effectAudio) PlayPreloaded(slot uint8, volume uint32) error {
	s := a.session
	name := s.effectSounds[slot]
	if name == "" {
		return nil
	}
	path, gain, ok, err := s.startAudio(strSE, []byte(name), core.AudioEvent{Kind: auSE, Volume: float64(volume) / 256}, s.settings.seOn)
	if err == nil && ok {
		s.audioSerial++
		s.pushAudio(core.AudioEvent{Kind: auSE, Path: path, Volume: gain, Channel: uint32(slot), Serial: s.audioSerial})
	}
	return err
}
func (a effectAudio) StopPreloaded(slot uint8) error { return a.Stop(uint32(slot)) }
func (a effectAudio) ReleasePreloaded(slot uint8) error {
	delete(a.session.effectSounds, slot)
	return a.Stop(uint32(slot))
}
func (a effectAudio) Stop(channel uint32) error {
	a.session.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: channel})
	return nil
}

func (s *Session) collisionMeshCommand(c *callCtx) (bool, error) {
	count := 1
	if c.cmd == 0x332 {
		count = 4
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	object := s.scene.Object(a[0])
	if object == nil {
		return false, fmt.Errorf("cmvs: collision mesh needs an existing object")
	}
	var vertex [3]uint32
	if count == 4 {
		copy(vertex[:], a[1:])
		for _, word := range vertex {
			v := float64(math.Float32frombits(word))
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return false, fmt.Errorf("cmvs: non-finite collision vertex")
			}
		}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x330:
		vertices := make([][3]uint32, 0, 128)
		object.CollisionVertices = &vertices
	case 0x331:
		object.CollisionVertices = nil
	case 0x332:
		if vertices := object.CollisionVertices; vertices != nil && len(*vertices) < 128 {
			*vertices = append(*vertices, vertex)
		}
	}
	return false, nil
}
