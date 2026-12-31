// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"math"

	"kizuna/enginego/brand/siglus/vm"
)

const weatherFadeMS = 1000

// weatherParams uses the original local-save field order. In particular the
// radial form's MOVE_TIME aliases both movement axes on disk.
type weatherParams struct {
	kind, count, patternMode, firstPattern, lastPattern, patternTime int64
	moveX, moveY, waveTimeX, waveTimeY, wavePowerX, wavePowerY       int64
	centerX, centerY, rotate, rangePercent, minZoom, maxZoom         int64
	scaleX, scaleY, activeTime                                       int64
	real                                                             bool
}

func (p weatherParams) disk() [21]int32 {
	return [21]int32{
		int32(p.kind), int32(p.count), int32(p.patternMode), int32(p.firstPattern), int32(p.lastPattern), int32(p.patternTime),
		int32(p.moveX), int32(p.moveY), int32(p.waveTimeX), int32(p.waveTimeY), int32(p.wavePowerX), int32(p.wavePowerY),
		int32(p.centerX), int32(p.centerY), int32(p.rotate), int32(p.rangePercent), int32(p.minZoom), int32(p.maxZoom),
		int32(p.scaleX), int32(p.scaleY), int32(p.activeTime),
	}
}

func weatherParamsFromDisk(data [21]int32, real bool) weatherParams {
	return weatherParams{
		int64(data[0]), int64(data[1]), int64(data[2]), int64(data[3]), int64(data[4]), int64(data[5]),
		int64(data[6]), int64(data[7]), int64(data[8]), int64(data[9]), int64(data[10]), int64(data[11]),
		int64(data[12]), int64(data[13]), int64(data[14]), int64(data[15]), int64(data[16]), int64(data[17]),
		int64(data[18]), int64(data[19]), int64(data[20]), real,
	}
}

type weatherParticle struct {
	state, elapsed, duration, life, movement, wave       int64
	x, y, distance, angle, moveX, moveY                  int64
	waveTimeX, waveTimeY, wavePowerX, wavePowerY, rotate int64
	scaleX, scaleY, minZoom, maxZoom                     int64
	real, rebuild                                        bool
	pattern                                              int32
}

type weatherWork struct {
	params    weatherParams
	particles []weatherParticle
	seed      uint32
	seeded    bool
}

func (w *weatherWork) random() int64 {
	if !w.seeded {
		w.seed, w.seeded = 0x1234abcd, true
	}
	w.seed = w.seed*1103515245 + 12345
	return int64(w.seed >> 16 & 0x7fff)
}

func (w *weatherWork) randMod(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return w.random() % n
}

func (w *weatherWork) jitter(value, base, span int64) int64 {
	return value * (base + w.randMod(span)) / 100
}

func weatherAbs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func (w *weatherWork) setup(state, width, height int64) weatherParticle {
	p := w.params
	s := weatherParticle{state: state, scaleX: p.scaleX, scaleY: p.scaleY, real: p.real}
	maxDistance := int64(0)
	if p.kind == 1 {
		s.x, s.y = w.randMod(max(1, width)), w.randMod(max(1, height))
		s.moveX, s.moveY = w.jitter(p.moveX, 90, 20), w.jitter(p.moveY, 90, 20)
		s.movement = w.random()
	} else {
		dx, dy := max(p.centerX, width-p.centerX), max(p.centerY, height-p.centerY)
		maxDistance = int64(math.Sqrt(float64(dx)*float64(dx) + float64(dy)*float64(dy)))
		s.distance = w.randMod(maxDistance) * p.rangePercent / 100
		s.angle = w.randMod(3600)
		s.moveX, s.moveY = w.jitter(weatherAbs(p.moveX), 80, 40), w.jitter(weatherAbs(p.moveY), 80, 40)
	}
	s.waveTimeX, s.waveTimeY = w.jitter(p.waveTimeX, 90, 20), w.jitter(p.waveTimeY, 90, 20)
	s.wavePowerX, s.wavePowerY = w.jitter(p.wavePowerX, 90, 20), w.jitter(p.wavePowerY, 90, 20)
	s.wave = w.random()
	if p.kind == 1 {
		s.life = w.jitter(p.activeTime, 80, 40)
		s.duration = s.life
		if state == 0 {
			s.duration = w.randMod(3000)
		}
	} else {
		s.rotate = w.jitter(p.rotate, 90, 20)
		s.minZoom, s.maxZoom = p.minZoom, p.maxZoom
		s.life = weatherAbs(p.moveX)*maxDistance/1000 - weatherFadeMS
		s.duration = s.life
		if state == 0 {
			s.duration = w.randMod(max(1, 2*weatherFadeMS+s.life))
		}
		s.movement = w.randMod(weatherAbs(s.duration))
	}
	return s
}

func (r *Runtime) setWeather(o *object, kind int64, args []vm.Value) {
	p := weatherParams{kind: kind, scaleX: 1000, scaleY: 1000}
	// A and B share the pattern arguments but have distinct IDs for their
	// motion and timing parameters. The compiler passes them as named values.
	params := []*int64{&p.count, &p.patternMode, &p.firstPattern, &p.lastPattern, &p.patternTime,
		&p.moveX, &p.moveY, &p.waveTimeX, &p.wavePowerX, &p.waveTimeY, &p.wavePowerY}
	realID := int32(11)
	if kind == 1 {
		p.activeTime = 45000
		params = append(params, nil, &p.scaleX, &p.scaleY, &p.activeTime)
	} else {
		p.moveX, p.moveY, p.rangePercent, p.minZoom, p.maxZoom = 1000, 1000, 100, 1000, 1000
		params[6] = nil
		params = append(params, &p.centerX, &p.centerY, &p.rangePercent, &p.minZoom, &p.maxZoom, &p.rotate, nil, &p.scaleX, &p.scaleY)
		realID = 17
	}
	for _, arg := range args {
		if arg.Kind != vm.VNamed || arg.Name < 0 || int(arg.Name) >= len(params) {
			continue
		}
		value, _ := arg.AsI64()
		value = min(math.MaxInt32, max(math.MinInt32, value))
		if arg.Name == realID {
			p.real = value != 0
		} else if field := params[arg.Name]; field != nil {
			*field = value
		}
	}
	if kind == 2 {
		p.moveY = p.moveX
	}
	r.resizeWeather(o, p)
}

func weatherParticleCount(count int64) int {
	// Script data is untrusted. Type A can emit four sprites per particle.
	return int(min(16384, max(0, count)))
}

func (r *Runtime) resizeWeather(o *object, p weatherParams) {
	r.hasWeather = true
	w := &o.weather
	w.params = p
	for i := range w.particles {
		w.particles[i].rebuild = true
	}
	width, height := int64(r.bounds.Dx()), int64(r.bounds.Dy())
	for len(w.particles) < weatherParticleCount(p.count) {
		w.particles = append(w.particles, w.setup(0, width, height))
	}
}

func (w *weatherWork) advance(gameMS, realMS, width, height int64) bool {
	p := w.params
	count := weatherParticleCount(p.count)
	visibleChanged := false
	for i := range w.particles {
		s := &w.particles[i]
		if i >= count && s.state == 0 {
			continue
		}
		delta := gameMS
		if s.real {
			delta = realMS
		}
		wasVisible := s.state != 0
		s.elapsed, s.movement, s.wave = s.elapsed+delta, s.movement+delta, s.wave+delta
		if (i >= count || s.rebuild) && s.state == 2 && s.duration-s.elapsed >= 3000 {
			s.elapsed = s.duration - 1500
		}
	transition:
		for s.elapsed > s.duration {
			overflow := s.elapsed - s.duration
			s.state = (s.state + 1) % 4
			switch s.state {
			case 0:
				if i < count {
					*s = w.setup(1, width, height)
				}
				break transition
			case 1:
				s.movement, s.duration, s.elapsed = overflow, weatherFadeMS, overflow
			case 2:
				s.duration, s.elapsed = s.life, overflow
			case 3:
				s.duration, s.elapsed = weatherFadeMS, overflow
			}
		}
		if s.state != 0 {
			first, last := min(p.firstPattern, p.lastPattern), max(p.firstPattern, p.lastPattern)
			pattern, span := p.firstPattern, last-first+1
			switch {
			case p.patternMode == 1 && p.patternTime > 0:
				pattern = first + max(0, s.movement)%p.patternTime*span/p.patternTime
			case p.patternMode == 2:
				pattern = first + w.randMod(span)
			}
			s.pattern = int32(min(math.MaxInt32, max(0, pattern)))
		}
		visibleChanged = visibleChanged || wasVisible || s.state != 0
	}
	return visibleChanged
}

func (s weatherParticle) alpha() int32 {
	switch s.state {
	case 1:
		return int32(min(weatherFadeMS, max(0, s.elapsed)) * 255 / weatherFadeMS)
	case 2:
		return 255
	case 3:
		duration := s.duration
		if duration <= 0 {
			duration = weatherFadeMS
		}
		return int32(min(duration, max(0, duration-s.elapsed)) * 255 / duration)
	}
	return 0
}

func weatherWave(time, period, power int64) int64 {
	if period == 0 || power == 0 {
		return 0
	}
	return int64(math.Round(math.Sin(float64(time)/float64(weatherAbs(period))*2*math.Pi) * float64(power)))
}

func weatherWrap(value, extent int64) int64 {
	if value > 0 {
		return value % extent
	}
	return extent - (-value % extent)
}

func (w *weatherWork) placement(s weatherParticle, width, height int64) (x, y int64, sx, sy float64) {
	p := w.params
	waveX := weatherWave(s.wave, s.waveTimeX, s.wavePowerX)
	waveY := weatherWave(s.wave, s.waveTimeY, s.wavePowerY)
	if p.kind == 1 {
		x, y = s.x+waveX, s.y+waveY
		if s.moveX != 0 {
			x += int64(1000 / float64(s.moveX) * float64(max(0, s.movement)))
		}
		if s.moveY != 0 {
			y += int64(1000 / float64(s.moveY) * float64(max(0, s.movement)))
		}
		return weatherWrap(x, width), weatherWrap(y, height), float64(s.scaleX) / 1000, float64(s.scaleY) / 1000
	}
	total := max(1, s.life+2*weatherFadeMS)
	movement := max(0, s.movement)
	if s.moveX == 0 {
		movement = total - movement
	}
	radial, orthogonal := float64(s.distance+waveY), float64(waveX)
	if s.moveX != 0 {
		t := float64(movement) / float64(s.moveX)
		radial += 1000 * t * t
	}
	sin, cos := math.Sincos((float64(s.angle) + radial*float64(s.rotate)/1000) * math.Pi / 1800)
	process := min(1000, max(0, movement*1000/total))
	zoom := float64(s.minZoom+(s.maxZoom-s.minZoom)*process/1000) / 1000
	return p.centerX + int64(radial*cos-orthogonal*sin), p.centerY + int64(radial*sin+orthogonal*cos), zoom, zoom
}

func (r *Runtime) tickWeather(gameMS, realMS int64) {
	if !r.hasWeather {
		return
	}
	width, height := int64(r.bounds.Dx()), int64(r.bounds.Dy())
	changed := false
	r.walkAllObjects(func(o *object) {
		if o.kind == 4 && o.weather.params.kind != 0 && o.weather.advance(gameMS, realMS, width, height) && o.disp != 0 {
			changed = true
		}
	})
	if changed {
		r.revision++
	}
}

func (r *Runtime) appendWeatherSprites(dst []sprite, o *object, aff affine, alpha int32, clip image.Rectangle, stage, rootIdx, sorterOrder, sorterLayer, rootOrder, rootLayer, tone, mask int32, fx spriteEffects) []sprite {
	width, height := int64(r.bounds.Dx()), int64(r.bounds.Dy())
	w := &o.weather
	if alpha == 0 || width <= 0 || height <= 0 || o.file == "" || len(w.particles) == 0 {
		return dst
	}
	r.ensurePatternAlbum(o)
	if o.album == nil {
		return dst
	}
	for _, particle := range w.particles {
		opacity := particle.alpha() * alpha / 255
		if opacity == 0 {
			continue
		}
		frame, _ := r.store.frame(o.album, particle.pattern)
		if frame == nil {
			continue
		}
		x, y, sx, sy := w.placement(particle, width, height)
		scaled := affine{ax: aff.ax * sx, ay: aff.ay * sx, bx: aff.bx * sy, by: aff.by * sy}
		// Rust 天气后端 sprite 走 object_anchor=false：局部点 p 映射为
		//   sprite.x + pivot + M·(p − pivot)
		// 其中 sprite.x = OBJECT.X + X_REP + CENTER_X_REP + 粒子位置、
		// pivot = CENTER + CENTER_REP、M = 物体(缩放·旋转) × 粒子缩放。
		// aff 是物体自身的 object_anchor=true 仿射，满足
		// aff.t + aff.A·pivot = OBJECT.X + X_REP，因此可由 aff 组合出该平移。
		// 旧实现把粒子纹理中心放在 aff.tx + x，且减掉 G00 cut center；Rust 的
		// 天气 sprite texture_center 恒为 0，cut center 不参与变换。
		pivotX := float64(o.centerX + o.centerRepX)
		pivotY := float64(o.centerY + o.centerRepY)
		scaled.tx = aff.tx + (aff.ax*pivotX + aff.bx*pivotY) +
			float64(o.centerRepX) + float64(x) + pivotX -
			(scaled.ax*pivotX + scaled.bx*pivotY)
		scaled.ty = aff.ty + (aff.ay*pivotX + aff.by*pivotY) +
			float64(o.centerRepY) + float64(y) + pivotY -
			(scaled.ay*pivotX + scaled.by*pivotY)
		dst = r.appendObjectSprite(dst, o, frame, scaled, opacity, clip, stage, rootIdx, sorterOrder, sorterLayer, rootOrder, rootLayer, tone, mask, fx, nil)
		if w.params.kind != 1 {
			continue
		}
		// Rectangle copies across each edge keep a particle continuous
		// as its anchor wraps to the opposite side of the screen.
		wrapX, wrapY := int64(0), int64(0)
		if float64(x)-float64(frame.CenterX)*sx < 0 {
			wrapX = width
		} else if float64(x)+float64(frame.Width-frame.CenterX)*sx >= float64(width) {
			wrapX = -width
		}
		if float64(y)-float64(frame.CenterY)*sy < 0 {
			wrapY = height
		} else if float64(y)+float64(frame.Height-frame.CenterY)*sy >= float64(height) {
			wrapY = -height
		}
		for i, offset := range [...][2]int64{{wrapX, 0}, {0, wrapY}, {wrapX, wrapY}} {
			if offset == [2]int64{} || i == 2 && (wrapX == 0 || wrapY == 0) {
				continue
			}
			wrapped := scaled
			wrapped.tx += float64(offset[0])
			wrapped.ty += float64(offset[1])
			dst = r.appendObjectSprite(dst, o, frame, wrapped, opacity, clip, stage, rootIdx, sorterOrder, sorterLayer, rootOrder, rootLayer, tone, mask, fx, nil)
		}
	}
	return dst
}
