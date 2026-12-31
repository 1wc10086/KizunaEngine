package render

import (
	"math"
	"strconv"
)

func petalPattern(l *Layer) int {
	frames := maxInt(1, param(l, 18))
	between := maxInt(1, param(l, 22))
	return maxInt(1, clampInt(int64(frames)*int64(between)))
}

// petalSpawn seeds one effect-70 petal.
func petalSpawn(l *Layer, particle *Particle) {
	radius := maxInt(0, param(l, 8))
	sway := maxInt(0, param(l, 17))
	particle.Variant = randomBelow(l, int64(maxInt(1, param(l, 5)))*int64(petalPattern(l)))
	around := func(center int) int {
		return clampInt((int64(center) + int64(randomBelow(l, int64(radius)*2)) - int64(radius/2)) * 100)
	}
	particle.X = around(param(l, 6))
	particle.Y = around(param(l, 7))
	wind := func(v int) int {
		speed := int64(v) * 100
		span := max64(1, abs64(speed/2))
		return clampInt(speed + int64(randomBelow(l, span)) - span/2)
	}
	particle.VelocityX = wind(param(l, 9))
	particle.VelocityY = wind(param(l, 10))
	particle.Period = clampInt(int64(sway)/2 + int64(randomBelow(l, int64(sway))) + 2)
	particle.Phase = randomBelow(l, int64(particle.Period))
	particle.Reverse = param(l, 19) != 0 && randomBelow(l, 100) < 50
}

// petalsTick advances effect 70's petals.
func petalsTick(l *Layer, width, height int) {
	if l.Count >= uint32(maxInt(1, int(duration(l)))) || l.Texture == nil {
		return
	}
	p := func(i int) int { return param(l, i) }
	pattern := petalPattern(l)
	w, h := maxInt(0, p(2))/2, maxInt(0, p(3))/2
	swayX := -float64(p(10)) * float64(p(16)) * 0.2
	swayY := float64(p(9)) * float64(p(16)) * 0.2
	count := minInt(len(l.EffectState.Particles), maxInt(0, p(1)))
	for i := 0; i < count; i++ {
		particle := &l.EffectState.Particles[i]
		if particle.Variant < 0 {
			if p(11) == 0 {
				continue
			}
			petalSpawn(l, particle)
		}
		if p(18) > 1 {
			offset := particle.Variant % pattern
			next := (offset + 1) % pattern
			if particle.Reverse {
				next = pattern - 1
				if offset != 0 {
					next = offset - 1
				}
			}
			particle.Variant = clampInt(int64(particle.Variant) - int64(offset) + int64(next))
		}
		period := maxInt(1, particle.Period)
		particle.Phase = (maxInt(0, particle.Phase)%period + 1) % period
		wave := math.Sin(float64(particle.Phase) * 3.14159 * 2 / float64(period))
		drift := func(current, velocity int, sway float64) int {
			delta := int(clampF(wave*sway+0.5, math.MinInt32, math.MaxInt32))
			return clampInt(int64(current) + int64(velocity) + int64(delta))
		}
		particle.X = drift(particle.X, particle.VelocityX, swayX)
		particle.Y = drift(particle.Y, particle.VelocityY, swayY)
		x, y := particle.X/100, particle.Y/100
		if (particle.VelocityX < 0 && x < -w) || (particle.VelocityX >= 0 && int64(x) > int64(width)+int64(w)) ||
			(particle.VelocityY < 0 && y < -h) || (particle.VelocityY >= 0 && int64(y) > int64(height)+int64(h)) {
			particle.Variant = -1
		}
	}
}

// petals draws effect 70's petal sprites with optional frame blending.
func petals(out *Surface, l *Layer) {
	if l.Texture == nil || l.Count >= uint32(maxInt(1, int(duration(l)))) || param(l, 4) == -1 {
		return
	}
	texture := l.Texture
	p := func(i int) int { return param(l, i) }
	w, h := p(2), p(3)
	blend := maxInt(1, p(22))
	frames := maxInt(1, p(18))
	if w < 1 || h < 1 {
		return
	}
	columns, rows := texture.CanvasWidth/w, texture.CanvasHeight/h
	if columns == 0 || rows == 0 {
		return
	}
	opacity := clampIntRange(interpolate(l, p(15), p(14), p(20), p(21)), 0, 100)
	if opacity == 0 {
		return
	}
	tile := func(n int) Point { return Point{(n % columns) * w, (n / columns) * h} }
	count := minInt(len(l.EffectState.Particles), maxInt(0, p(1)))
	for i := 0; i < count; i++ {
		particle := &l.EffectState.Particles[i]
		if particle.Variant < 0 {
			continue
		}
		index := particle.Variant / blend
		if index/columns >= rows {
			continue
		}
		a := tile(index)
		dst := Rect{particle.X/100 - w/2, particle.Y/100 - h/2, w, h}
		if blend == 1 {
			src := Rect{a.X, a.Y, w, h}
			if opacity == 100 {
				normalPicture(out, texture, src, dst, true)
			} else {
				translucentPicture(out, texture, src, dst, opacity)
			}
			continue
		}
		inCycle := index % frames
		next := (inCycle + 1) % frames
		if particle.Reverse {
			next = frames - 1
			if inCycle != 0 {
				next = inCycle - 1
			}
		}
		alternate := int64(index) - int64(inCycle) + int64(next)
		if alternate/int64(columns) >= int64(rows) {
			continue
		}
		percent := int(int64(particle.Variant%blend) * 100 / int64(blend))
		blendAnimationFrames(out, texture, a, texture, tile(int(alternate)), dst,
			(100-percent)*opacity/100, percent*opacity/100)
	}
}

func attachment(l *Layer, sides int) int {
	var options [4]int
	count := 0
	for i := 0; i < 4; i++ {
		if sides&(1<<i) != 0 {
			options[count] = i + 1
			count++
		}
	}
	if count < 2 {
		return options[0]
	}
	return options[randomBelow(l, int64(count))]
}

func pinSprite(l *Layer, sprite []int32, side, width, height int) {
	switch side {
	case 1:
		sprite[3] = int32(param(l, 2) / 2)
	case 2:
		sprite[2] = int32(width - param(l, 1)/2)
	case 3:
		sprite[3] = int32(height - param(l, 2)/2)
	case 4:
		sprite[2] = int32(param(l, 1) / 2)
	}
}

// spriteSpawn seeds one wandering sprite (effects 27/108).
func spriteSpawn(l *Layer, index, width, height int, initial bool) {
	ensureParams(l, 16+(index+1)*8)
	sprite := l.Parameters[16+index*8 : 16+index*8+8]
	show, hide := param(l, 8), param(l, 9)
	phase := randomBelow(l, int64(show)+int64(hide))
	if phase < show || !initial {
		sprite[0] = int32(maxInt(1, clampInt(int64(show)/2+int64(randomBelow(l, int64(show))))))
	} else {
		sprite[0] = 0
	}
	sprite[1] = int32(maxInt(1, clampInt(int64(hide)/2+int64(randomBelow(l, int64(hide))))))
	sprite[2] = int32(randomBelow(l, int64(width)))
	sprite[3] = int32(randomBelow(l, int64(height)))
	sprite[4], sprite[5] = 0, 0
	if l.Effect == 27 && initial {
		sprite[6] = int32(attachment(l, param(l, 4)))
	}
	if initial || l.Effect == 108 {
		side := param(l, 4)
		if l.Effect == 27 {
			side = int(sprite[6])
		}
		pinSprite(l, sprite, side, width, height)
	}
}

// spritesTick advances effects 27/108.
func spritesTick(l *Layer, width, height int) {
	if l.Count > 10000 {
		l.Count = 0
	}
	attached := param(l, 4)
	frames := param(l, 6)
	rate := maxInt(1, param(l, 7))
	jitter := maxInt(0, param(l, 10))
	count := packedCount(l, 3, 8, 16)
	for i := 0; i < count; i++ {
		sprite := l.Parameters[16+i*8 : 16+i*8+8]
		if sprite[0] > 0 {
			sprite[0]--
		} else if sprite[1] <= 1 {
			spriteSpawn(l, i, width, height, false)
			sprite = l.Parameters[16+i*8 : 16+i*8+8]
		} else {
			sprite[1]--
		}
		if frames > 1 {
			if int(sprite[5]) >= rate-1 {
				sprite[5] = 0
				sprite[4] = int32((clampIntRange(int(sprite[4]), 0, frames-1) + 1) % frames)
			} else {
				sprite[5]++
			}
		}
		walk := func(current, bound int) int {
			step := randomBelow(l, int64(jitter)*2+1)
			return clampIntRange(current+step-jitter, 0, bound-1)
		}
		sprite[2] = int32(walk(int(sprite[2]), width))
		sprite[3] = int32(walk(int(sprite[3]), height))
		if l.Effect == 27 && attached != 0 && param(l, 11) > 0 && randomBelow(l, 10000) < param(l, 11) {
			sprite[6] = int32(attachment(l, attached))
		}
		side := attached
		if l.Effect == 27 {
			side = int(sprite[6])
		}
		pinSprite(l, sprite, side, width, height)
	}
}

// wanderingSprites draws effects 27/108.
func wanderingSprites(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	w, h := param(l, 1), param(l, 2)
	variants := maxInt(1, param(l, 5))
	if w < 1 || h < 1 || w > l.Texture.CanvasWidth || h > l.Texture.CanvasHeight {
		return
	}
	count := packedCount(l, 3, 8, 16)
	for i := 0; i < count; i++ {
		sprite := l.Parameters[16+i*8 : 16+i*8+8]
		if sprite[0] <= 0 || sprite[4] < 0 || int(sprite[4]) >= l.Texture.CanvasHeight/h {
			continue
		}
		src := Rect{i % variants * w, int(sprite[4]) * h, w, h}
		dst := Rect{clampInt(int64(sprite[2]) - int64(w/2)), clampInt(int64(sprite[3]) - int64(h/2)), w, h}
		normalPicture(out, l.Texture, src, dst, true)
	}
}

func fishSpeed(l *Layer) int {
	minimum := int64(param(l, 11))
	speed := minimum + int64(randomBelow(l, int64(param(l, 12))-minimum+1))
	if randomBelow(l, 100) < 50 {
		speed = -speed
	}
	return clampInt(speed)
}

// fishSpawn seeds one fish of effect 111.
func fishSpawn(l *Layer, index int) {
	ensureParams(l, 16+(index+1)*4)
	fish := l.Parameters[16+index*4 : 16+index*4+4]
	fish[0] = int32(clampInt(int64(param(l, 4)) + int64(randomBelow(l, int64(param(l, 6))-int64(param(l, 2))))))
	fish[1] = int32(clampInt(int64(param(l, 5)) + int64(randomBelow(l, int64(param(l, 7))-int64(param(l, 3))))))
	fish[2] = int32(fishSpeed(l))
	fish[3] = 0
}

// fishTick advances effect 111.
func fishTick(l *Layer) {
	if l.Count > 10000 {
		l.Count = 0
	}
	p := func(i int) int { return param(l, i) }
	maxX := max64(int64(p(4)), int64(p(4))+int64(p(6))-int64(p(2)))
	maxY := max64(int64(p(5)), int64(p(5))+int64(p(7))-int64(p(3)))
	frames := max64(1, int64(p(9))*int64(p(10)))
	count := packedCount(l, 1, 4, 40)
	for i := 0; i < count; i++ {
		fish := l.Parameters[16+i*4 : 16+i*4+4]
		if p(13) > 0 && randomBelow(l, 10000) < p(13) {
			fish[2] = int32(fishSpeed(l))
			fish[3] = 0
			fish[1] = int32(clampInt(clampInt64(int64(fish[1])+int64(randomBelow(l, 5))-2,
				int64(p(5)), maxY)))
		}
		x := int64(fish[0]) + int64(fish[2])
		if (x < int64(p(4)) && fish[2] < 0) || (x > maxX && fish[2] > 0) {
			fish[2] = int32(clampInt(-int64(fish[2])))
		}
		fish[0] = int32(clampInt(clampInt64(x, int64(p(4)), maxX)))
		fish[3] = int32((int64(maxInt(0, int(fish[3]))) + 1) % min64(frames, math.MaxInt32))
	}
}

// swimmingFish draws effect 111.
func swimmingFish(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	w, h := param(l, 2), param(l, 3)
	if w < 1 || h < 1 || w > l.Texture.CanvasWidth || h > l.Texture.CanvasHeight {
		return
	}
	species := maxInt(1, param(l, 8))
	frames := maxInt(1, param(l, 9))
	speed := maxInt(1, param(l, 10))
	count := packedCount(l, 1, 4, 40)
	for i := 0; i < count; i++ {
		fish := l.Parameters[16+i*4 : 16+i*4+4]
		col := i%species*2 + boolInt(fish[2] > 0)
		row := maxInt(0, int(fish[3])) / speed % frames
		if col >= l.Texture.CanvasWidth/w || row >= l.Texture.CanvasHeight/h {
			continue
		}
		normalPicture(out, l.Texture, Rect{col * w, row * h, w, h},
			Rect{int(fish[0]), int(fish[1]), w, h}, true)
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

var circleTable = func() [360][2]int {
	var table [360][2]int
	for i := range table {
		theta := float64(i) * 3.14159 / 180
		table[i] = [2]int{int(math.Cos(theta)*256 + 0.5), int(math.Sin(theta)*256 + 0.5)}
	}
	return table
}()

// spiralSprites is effect 104.
func spiralSprites(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	p := func(i int) int { return param(l, i) }
	w, h := p(1), p(2)
	variants := maxInt(1, p(3))
	angles := clampIntRange(p(4), 1, 360)
	if w < 1 || h < 1 || w > l.Texture.CanvasWidth || h > l.Texture.CanvasHeight {
		return
	}
	span := max64(1, abs64(int64(p(10))-int64(p(9))))
	count := clampIntRange(p(5), 0, 10000)
	directions := maxInt(1, p(6))
	offset := 360 / directions
	angleSpan := 360 / angles
	for i := 0; i < count; i++ {
		tick := int64(l.EffectState.Distance) + int64(i) - int64(p(11))
		if tick < 0 {
			continue
		}
		radius := (tick % span) * int64(p(7)) % span
		r := int64(p(9)) + radius
		if p(10) < p(9) {
			r = max64(0, int64(p(9))-radius)
		}
		bearing := ((tick%360)*int64(p(8)) + int64(i*360/count) + int64((i+1)*offset)) % 360
		angle := int((bearing + 360) % 360)
		vector := circleTable[angle]
		x := clampInt(int64(p(12)) + r*int64(vector[0])/256 - int64(w/2))
		y := clampInt(int64(p(13)) + r*int64(vector[1])/256 - int64(h/2))
		row := i % variants
		col := ((angle + angleSpan/2) % 360) / angleSpan % angles
		if col >= l.Texture.CanvasWidth/w || row >= l.Texture.CanvasHeight/h {
			continue
		}
		normalPicture(out, l.Texture, Rect{col * w, row * h, w, h}, Rect{x, y, w, h}, true)
	}
}

// staffRoll is effect 80: a vertical scroll of chained textures with a
// per-segment opacity ramp.
func staffRoll(out *Surface, l *Layer, slot uint, assets AnimationTexture) {
	if l.Texture == nil {
		return
	}
	width, height := out.Width, out.Height
	p := func(i int) int { return param(l, i) }
	var bounds [6]int
	bounds[5] = height
	for i := 1; i < 5; i++ {
		bounds[i] = clampIntRange(p(7+i), bounds[i-1], height)
	}
	dst := destination(l)
	count := clampIntRange(p(12), 1, 4096)
	buffers := maxInt(1, p(13))
	maskMode := p(1)
	for i := 0; i < count; i++ {
		startY := int64(dst.Y) + int64(l.Texture.CanvasHeight)*int64(i)
		if startY >= int64(height) {
			break
		}
		var texture *Texture
		if i == 0 {
			texture = l.Texture
		} else if assets != nil && slot+1+uint((i-1)%buffers) <= 16 && l.Texture.Name != "" {
			texture = assets(l.Texture.Name + "_" + strconv.Itoa(i+1))
		}
		if texture == nil || (maskMode == 2 && !texture.HasMask) {
			continue
		}
		right := min64(int64(width), int64(dst.X)+int64(texture.CanvasWidth))
		bottom := min64(int64(height), startY+int64(texture.CanvasHeight))
		key := texel(texture, 0, 0)
		for y := max64(0, startY); y < bottom; y++ {
			segment := upperBound(bounds[:], int(y)) - 1
			start, end := int64(p(2+segment)), int64(p(3+segment))
			percent := start + (end-start)*(y-int64(bounds[segment]))/int64(bounds[segment+1]-bounds[segment])
			opacity := int(clampInt64(percent*256/100, 0, 256))
			if opacity == 0 {
				continue
			}
			src := Rect{0, int(y - startY), texture.CanvasWidth, 1}
			row := Rect{dst.X, int(y), texture.CanvasWidth, 1}
			if right <= int64(maxInt(0, dst.X)) {
				continue
			}
			picturePixels(out, texture, src, row, func(pixel, sample []byte) {
				if maskMode == 2 {
					if sample[3] == 0 {
						return
					}
				} else if int(sample[0]) == key[0] && int(sample[1]) == key[1] && int(sample[2]) == key[2] {
					return
				}
				weight := opacity
				if maskMode == 2 {
					weight = (int(sample[3]) * opacity) >> 8
				}
				for c := 0; c < 3; c++ {
					pixel[c] = byte(((int(sample[c]) * weight) >> 8) + ((int(pixel[c]) * (256 - weight)) >> 8))
				}
			})
		}
	}
}

func upperBound(sorted []int, value int) int {
	low, high := 0, len(sorted)
	for low < high {
		middle := (low + high) / 2
		if sorted[middle] <= value {
			low = middle + 1
		} else {
			high = middle
		}
	}
	return low
}

// sway is effect 92: a textured row displacement with a cosine easing loop.
func sway(out *Surface, layers *[32]Layer, slot uint) {
	layer := &layers[slot]
	p := func(i int) int { return param(layer, i) }
	texture := referencedPicture(layers, slot, p(7))
	if texture == nil || p(5) != 2 {
		return
	}
	dst := destination(layer)
	left, top := maxInt(0, dst.X), maxInt(0, dst.Y)
	right := int(min64(int64(out.Width), int64(dst.X)+int64(texture.CanvasWidth)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(texture.CanvasHeight)))
	if left >= right || top >= bottom {
		return
	}
	width, height := right-left, bottom-top
	loop := maxInt(1, p(1))
	length := maxInt(1, int(duration(layer)))
	tick := int(minU32(layer.Count, uint32(math.MaxInt32)))
	if p(1) > 0 {
		tick %= loop
	}
	tick = minInt(tick, length-1)
	turn := int(int64(clampIntRange(p(4), 0, 100)) * int64(loop) / 100)
	returning := tick >= turn
	phase := float64(tick) / float64(maxInt(1, turn))
	if returning {
		phase = float64(tick-turn) / float64(maxInt(1, loop-turn))
	}
	easing := (1 - math.Cos(phase*3.14159)) * 0.5
	span := float64(p(2)) + float64(p(3))
	base := -float64(p(3)) + span*easing
	if returning {
		base = float64(p(2)) - span*easing
	}
	frequency := maxInt(1, p(10))
	for y := 0; y < height; y++ {
		phaseY := float64((int64(y)+int64(p(12)))%int64(frequency)) * (6.28318 / float64(frequency))
		flutter := 0.0
		if p(9) > 0 {
			flutter = float64(p(9)) * math.Cos(phaseY)
		}
		row := y
		if p(8) != 0 {
			row = height - y
		}
		amount := 1 - math.Sin(float64(row)*(3.14159/(2.0*float64(height))))
		shift := int64((base+flutter)*amount + 0.5)
		displacedRow(out, texture, clampInt(int64(left)+shift), top+y, left-dst.X, top-dst.Y+y, width, true)
	}
}

func referencedPicture(layers *[32]Layer, self uint, index int) *Texture {
	if index == -1 {
		return layers[self].Texture
	}
	if index >= 0 && index < len(layers) {
		return layers[index].Texture
	}
	return nil
}

// displacedRow copies one texture row at an x offset, with alpha blending.
func displacedRow(out *Surface, texture *Texture, x, y, start, row, width int, alpha bool) {
	src := Rect{start, row, width, 1}
	dst := Rect{x, y, width, 1}
	if !alpha || !texture.HasMask {
		normalPicture(out, texture, src, dst, alpha)
		return
	}
	picturePixels(out, texture, src, dst, func(pixel, sample []byte) {
		a := int(sample[3])
		if a == 0 {
			return
		}
		for c := 0; c < 3; c++ {
			if a == 255 {
				pixel[c] = sample[c]
			} else {
				pixel[c] = byte(((int(sample[c]) * a) >> 8) + ((int(pixel[c]) * (255 - a)) >> 8))
			}
		}
	})
}

// grassGustSpawn seeds one wind gust of effect 93.
func grassGustSpawn(l *Layer, wave *Particle, initial bool) {
	p := func(i int) int { return param(l, i) }
	wave.Phase = randomBelow(l, 50)
	factor := 50 + randomBelow(l, 100)
	power := clampInt(int64(p(6)) * int64(p(8)) / 100)
	wave.Variant = clampInt(int64(power) * int64(factor) / 100)
	wave.VelocityY = maxInt(1, clampInt(int64(p(9))*(70+int64(randomBelow(l, 60)))/100))
	if p(5) == 0 {
		wave.Y = p(4)
	} else {
		wave.Y = p(3)
	}
	wave.Row = maxInt(1, clampInt(int64(p(10))*(80+int64(randomBelow(l, 40)))/100))
	if initial {
		move := randomBelow(l, int64(p(3))-int64(p(4)))
		wave.Phase = 0
		if p(5) == 0 {
			wave.Y = clampInt(int64(wave.Y) + int64(move))
		} else {
			wave.Y = clampInt(int64(wave.Y) - int64(move))
		}
	}
}

// grassGustTick advances effect 93's gusts.
func grassGustTick(l *Layer) {
	waves := l.EffectState.Particles
	count := minInt(len(waves), maxInt(0, param(l, 7)))
	outbound := param(l, 5) == 0
	for i := 0; i < count; i++ {
		wave := &waves[i]
		if wave.Phase > 0 {
			wave.Phase--
			continue
		}
		if outbound {
			wave.Y = clampInt(int64(wave.Y) + int64(wave.VelocityY))
		} else {
			wave.Y = clampInt(int64(wave.Y) - int64(wave.VelocityY))
		}
		if (outbound && wave.Y > param(l, 3)) || (!outbound && wave.Y < param(l, 4)) {
			grassGustSpawn(l, wave, false)
		}
	}
}

// grass is effect 93: perspective grass with travelling gusts.
func grass(out *Surface, layers *[32]Layer, slot uint) {
	layer := &layers[slot]
	p := func(i int) int { return param(layer, i) }
	texture := referencedPicture(layers, slot, p(11))
	if texture == nil {
		return
	}
	width, height := texture.CanvasWidth, out.Height
	size := clampIntRange(p(2), 1, height)
	near := float64(clampIntRange(p(4), 1, math.MaxInt32-1))
	far := math.Max(near+1, float64(p(3)))
	project := far / (far - near) * float64(size)
	phase := float64(layer.Count) * (3.14159 * 10 / float64(height))
	if p(5) == 1 {
		phase = -phase
	}
	dst := destination(layer)
	bottom := int(min64(int64(height), int64(dst.Y)+int64(texture.CanvasHeight)))
	waves := layer.EffectState.Particles
	count := minInt(len(waves), maxInt(0, p(7)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		row := y - dst.Y
		distance := project * near / math.Max(0.1, project-float64(size)+float64(row))
		scale := near / distance
		shift := math.Trunc(float64(p(6))*scale*math.Cos(distance*0.08+phase) + 0.5)
		if row < size {
			for i := 0; i < count; i++ {
				wave := &waves[i]
				if wave.Phase > 0 {
					continue
				}
				from := math.Max(1.0, float64(wave.Y)-float64(wave.Row))
				to := math.Max(from+0.1, float64(wave.Y)+float64(wave.Row))
				dot := func(depth float64) float64 {
					return math.Trunc(float64(size) - (depth-near)*project/depth)
				}
				if float64(row) >= dot(to) && float64(row) <= dot(from) {
					shift += (1 - math.Cos((distance-from)*6.28318/(to-from))) *
						float64(wave.Variant) * scale
				}
			}
		}
		offset := int64(clampF(shift+0.5, -4294967296, 4294967296))
		displacedRow(out, texture, clampInt(int64(dst.X)+offset), y, 0, row, width, false)
	}
}

// cloudTick scrolls effect 82's texture offsets.
func cloudTick(l *Layer) {
	l.Count = 0
	if l.Texture == nil || l.Texture.CanvasWidth < 1 || l.Texture.CanvasHeight < 1 {
		return
	}
	wrap := func(current, velocity, length int) int {
		limit := length * 100
		phase := (int64(current) + int64(velocity)) % int64(limit)
		if phase < 0 {
			phase += int64(limit)
		}
		return int(phase)
	}
	l.EffectState.OffsetX = wrap(l.EffectState.OffsetX, param(l, 2), l.Texture.CanvasWidth)
	l.EffectState.OffsetY = wrap(l.EffectState.OffsetY, param(l, 3), l.Texture.CanvasHeight)
}

// clouds is effect 82: a perspective-warped texture with a vertical tint.
func clouds(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	w, h := texture.CanvasWidth, texture.CanvasHeight
	if w < 1 || h < 1 {
		return
	}
	p := func(i int) int { return param(l, i) }
	rows := clampIntRange(p(1), 1, out.Height)
	near := math.Max(1, float64(p(5)))
	far := math.Max(near+1, float64(p(6)))
	perspective := (far - near) / far
	scale := 100.0 / float64(maxInt(1, p(7)))
	half := out.Width / 2
	mask := p(8) != 0 && texture.HasMask
	tintMode := p(9) != 0
	start := clampIntRange(p(13), 0, rows-1)
	length := rows - start
	const unit = int64(65536)
	span := int64(w) * unit
	state := l.EffectState
	for y := 0; y < rows; y++ {
		depth := near / (1 - float64(y+1)*perspective/float64(rows))
		scaleX := scale * depth / near
		whole := int64(scaleX)
		fraction := min64(65535, int64((scaleX-float64(whole))*65536+0.5))
		step := (whole%int64(w))*unit + fraction
		center := int64(half)*unit + int64(state.OffsetX)*unit/100
		phase := (center - int64(half)*step) % span
		if phase < 0 {
			phase += span
		}
		sourceRow := float64(state.OffsetY)*0.01 + (depth-near)*scale
		sy := (int(math.Mod(math.Trunc(sourceRow), float64(h))) + h) % h
		var shift [3]int
		if tintMode && y >= start {
			for c := 0; c < 3; c++ {
				channel := clampIntRange(p(10+c), -255, 255)
				value := (absInt(channel)*(y-start) + length/2) / length
				if channel < 0 {
					value = -value
				}
				shift[c] = value
			}
		}
		columns := out.Width
		if tintMode && !mask {
			columns = out.Width / 2 * 2
		}
		for x := 0; x < columns; x++ {
			source := texel(texture, int(phase/unit), sy)
			phase += step
			if phase >= span {
				phase -= span
			}
			a := 255
			if mask {
				a = source[3]
			}
			if a == 0 {
				continue
			}
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				shade := clampIntRange(source[c]+shift[c], 0, 255)
				if a == 255 {
					out.RGB[at+c] = byte(shade)
				} else {
					out.RGB[at+c] = byte((shade*a + int(out.RGB[at+c])*(256-a)) >> 8)
				}
			}
		}
	}
}

// shoreTick advances effect 83's two wave phases.
func shoreTick(l *Layer) {
	waves := l.EffectState.Particles
	if len(waves) != 2 {
		return
	}
	speed := [2][3]int{{8130, 121, 71}, {105, 40, 8102}}
	for i := range waves {
		wave := &waves[i]
		wave.X = ((wave.X & 8191) + speed[i][0]) & 8191
		wave.Y = ((wave.Y & 8191) + speed[i][1]) & 8191
		wave.Variant = ((wave.Variant & 8191) + speed[i][2]) & 8191
		wave.Row = ((wave.Row & 2047) + (param(l, 7+i) & 2047)) & 2047
	}
}

// shore is effect 83: a shoreline overlay blending two wave fronts.
func shore(out *Surface, l *Layer) {
	waves := l.EffectState.Particles
	if len(waves) != 2 {
		return
	}
	p := func(i int) int { return param(l, i) }
	amplitude := [2][3]float64{{30, 21, 10}, {30, 23, 10}}
	frequency := [2][3]float64{{33.2, -18.0, 16.7}, {22.6, -17.1, 35.7}}
	var phase [2][3]float64
	var drift [2]float64
	for i := range waves {
		wave := &waves[i]
		phase[i] = [3]float64{
			float64(wave.X&8191) * 6.2831852 / 8192,
			float64(wave.Y&8191) * 6.2831852 / 8192,
			float64(wave.Variant&8191) * 6.2831852 / 8192,
		}
		drift[i] = (1 + math.Cos(float64(wave.Row&2047)*6.28318/2048)) * float64(p(9+i)) * 0.5
	}
	w, h := out.Width, out.Height
	start := clampIntRange(p(5), 0, h-1)
	height := clampIntRange(p(6), 0, h-start)
	first := clampIntRange(p(1), 0, 100)
	second := first*2 - first*first/100
	drawStrip := func(y, left, right, amount int) {
		keep := (100 - amount) * 128 / 100
		var add [3]int
		for c := 0; c < 3; c++ {
			add[c] = clampIntRange(p(2+c), 0, 255) * amount / 100
		}
		for x := left; x < right; x++ {
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte(((int(out.RGB[at+c]) * keep) >> 7) + add[c])
			}
		}
	}
	bound := func(v float64) int { return int(clampF(v, 0, float64(w))) }
	for y := 0; y < height; y++ {
		perspectiveValue := math.Max(1, float64(p(14))) * 0.01
		scale := perspectiveValue + (1-perspectiveValue)*(float64(p(5))+float64(y))/float64(h)
		edge := float64(p(13)-w/2)*scale + float64(w/2)
		var breakwater [2]int
		for i := range waves {
			ripple := 0.0
			for j := 0; j < 3; j++ {
				ripple += amplitude[i][j] * math.Cos(float64(y)/float64(h)*frequency[i][j]+phase[i][j])
			}
			breakwater[i] = bound(edge - drift[i]*scale - ripple*float64(p(11+i))*0.01)
		}
		left, right := breakwater[0], breakwater[1]
		if left > right {
			left, right = right, left
		}
		drawStrip(start+y, left, right, first)
		drawStrip(start+y, right, maxInt(1, bound(edge)), second)
	}
}

// bura is effect 74: a quadrant mirror/warp around a moving centre.
func bura(out *Surface, l *Layer) {
	p := func(i int) int { return param(l, i) }
	w, h := out.Width, out.Height
	count := int(l.Count)
	length := maxInt(1, int(duration(l)))
	cx := clampInt(clampInt64(int64(p(11))+(int64(p(1))-int64(p(11)))*int64(count)/int64(length), 0, int64(w)))
	cy := clampInt(clampInt64(int64(p(12))+(int64(p(2))-int64(p(12)))*int64(count)/int64(length), 0, int64(h)))
	mul := interpolate(l, clampInt(int64(p(4))*100), clampInt(int64(p(3))*100), p(7), p(8))
	zoom := math.Max(100.0, float64(mul)/100.0)
	ps := interpolate(l, p(6), p(5), p(9), p(10))
	a := int(clampInt64(int64(ps)*256/100, 0, 256))
	b := int(clampInt64((100-int64(ps))*256/100, 0, 256))
	for halfY := 0; halfY < 2; halfY++ {
		for halfX := 0; halfX < 2; halfX++ {
			spanX, spanY := cx, cy
			if halfX != 0 {
				spanX = w - cx
			}
			if halfY != 0 {
				spanY = h - cy
			}
			if spanX == 0 || spanY == 0 {
				continue
			}
			signX, signY := -1.0, -1.0
			if halfX != 0 {
				signX = 1
			}
			if halfY != 0 {
				signY = 1
			}
			srcX := float64(cx) + signX*float64(spanX)*100.0/zoom
			srcY := float64(cy) + signY*float64(spanY)*100.0/zoom
			fixed := func(v float64) int64 {
				return int64(clampF(v*65536, -1e12, 1e12))
			}
			startX := clampInt64(fixed(srcX), 0, (int64(w)<<16)-1)
			startY := clampInt64(fixed(srcY), 0, (int64(h)<<16)-1)
			stepX := fixed((float64(cx) - srcX) / float64(spanX))
			stepY := fixed((float64(cy) - srcY) / float64(spanY))
			for yy := 0; yy < spanY; yy++ {
				py := int((startY + stepY*int64(yy)) >> 16)
				if py < 0 || py >= h {
					continue
				}
				dy := yy
				if halfY != 0 {
					dy = h - 1 - yy
				}
				for xx := 0; xx < spanX; xx++ {
					px := int((startX + stepX*int64(xx)) >> 16)
					if px < 0 || px >= w {
						continue
					}
					dx := xx
					if halfX != 0 {
						dx = w - 1 - xx
					}
					src := (py*w + px) * 3
					dst := (dy*w + dx) * 3
					for c := 0; c < 3; c++ {
						out.RGB[dst+c] = byte((int(out.RGB[src+c])*a + int(out.RGB[dst+c])*b) >> 8)
					}
				}
			}
		}
	}
}

// change is effect 40: cross-fades this layer with another slot's texture.
func change(out *Surface, layers *[32]Layer, slot uint) {
	l := &layers[slot]
	otherIndex := param(l, 1)
	if l.Texture == nil || otherIndex < 0 || otherIndex >= len(layers) {
		return
	}
	other := &layers[otherIndex]
	if other.Texture == nil || !other.Texture.HasMask ||
		other.Texture.CanvasWidth != l.Texture.CanvasWidth ||
		other.Texture.CanvasHeight != l.Texture.CanvasHeight {
		return
	}
	trans := interpolate(l, param(l, 3), param(l, 2), param(l, 6), param(l, 7))
	ratio := interpolate(l, 100, 0, param(l, 4), param(l, 5))
	a := clampIntRange(clampInt(int64(ratio)*int64(trans)/100), 0, 100)
	b := clampIntRange(clampInt((100-int64(ratio))*int64(trans)/100), 0, 100)
	ps1 := (a*256 + 50) / 100
	ps2 := (b*256 + 50) / 100
	dst := destination(l)
	w := minInt(dst.Width, l.Source.Width)
	h := minInt(dst.Height, l.Source.Height)
	intersects := func(t *Texture) bool {
		left := max64(int64(l.Source.X), int64(t.ContentX))
		top := max64(int64(l.Source.Y), int64(t.ContentY))
		right := min64(int64(l.Source.X)+int64(w), int64(t.ContentX)+int64(t.Width))
		bottom := min64(int64(l.Source.Y)+int64(h), int64(t.ContentY)+int64(t.Height))
		return left < right && top < bottom
	}
	if !intersects(l.Texture) || !intersects(other.Texture) {
		return
	}
	right := min64(int64(out.Width), int64(dst.X)+int64(w))
	bottom := min64(int64(out.Height), int64(dst.Y)+int64(h))
	contains := func(t *Texture, sx, sy int) bool {
		return sx >= t.ContentX && sy >= t.ContentY &&
			int64(sx) < int64(t.ContentX)+int64(t.Width) &&
			int64(sy) < int64(t.ContentY)+int64(t.Height)
	}
	for y := maxInt(0, dst.Y); y < int(bottom); y++ {
		for x := maxInt(0, dst.X); x < int(right); x++ {
			sx := clampInt(int64(l.Source.X) + int64(x-dst.X))
			sy := clampInt(int64(l.Source.Y) + int64(y-dst.Y))
			if sx < 0 || sy < 0 || sx >= l.Texture.CanvasWidth || sy >= l.Texture.CanvasHeight {
				continue
			}
			if !contains(l.Texture, sx, sy) && !contains(other.Texture, sx, sy) {
				continue
			}
			s1 := texel(l.Texture, sx, sy)
			s2 := texel(other.Texture, sx, sy)
			di := (y*out.Width + x) * 3
			if !l.Texture.HasMask || !other.Texture.HasMask {
				for c := 0; c < 3; c++ {
					out.RGB[di+c] = byte(minInt(255, ((s1[c]*ps1)>>8)+((s2[c]*ps2)>>8)))
				}
				continue
			}
			alpha1 := (ps1 * s1[3]) >> 8
			alpha2 := (ps2 * s2[3]) >> 8
			total := alpha1 + alpha2
			for c := 0; c < 3; c++ {
				src := clampIntRange((s1[c]*alpha1+s2[c]*alpha2)>>8, 0, 255)
				out.RGB[di+c] = byte(clampIntRange((src*total+int(out.RGB[di+c])*(256-total))>>8, 0, 255))
			}
		}
	}
}
