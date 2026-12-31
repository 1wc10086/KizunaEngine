package render

import "math"

var snowSize = [6]int{64, 48, 32, 24, 16, 8}
var snowRow = [6]int{0, 64, 112, 144, 168, 184}
var flowerSize = [3]int{32, 16, 8}
var flowerRow = [3]int{0, 32, 48}

func fallingSize(l *Layer, particle *Particle) int {
	if l.Effect == 12 {
		return flowerSize[clampIntRange(particle.Row, 0, 2)]
	}
	return snowSize[clampIntRange(particle.Row, 0, 5)]
}

// fallingSpawn seeds one snow/flower particle.
func fallingSpawn(l *Layer, particle *Particle, width, height int, index int) {
	flower := l.Effect == 12
	if flower {
		switch {
		case index < 50:
			particle.Row = 2
		case index < 85:
			particle.Row = 1
		default:
			particle.Row = 0
		}
		particle.Variant = 0
	} else {
		effectType := randomBelow(l, 25600)
		switch {
		case effectType < 1:
			particle.Row = 0
		case effectType < 10:
			particle.Row = 1
		case effectType < 2000:
			particle.Row = 2
		case effectType < 6000:
			particle.Row = 3
		case effectType < 14000:
			particle.Row = 4
		default:
			particle.Row = 5
		}
		particle.Variant = randomBelow(l, 4)
	}
	size := fallingSize(l, particle)
	origin := func(limit int) int {
		low := randomBelow(l, 32768)
		high := 0
		if l.Effect != 57 {
			high = 32768 * randomBelow(l, 16)
		}
		return (low + high) % (limit * 40) * 64 / size
	}
	particle.X = origin(width)
	particle.Y = origin(height)
	if flower {
		particle.VelocityX = randomBelow(l, 600) - 300
		particle.VelocityY = randomBelow(l, 150) + 200
	} else {
		particle.VelocityX = randomBelow(l, 300) - 150
		particle.VelocityY = randomBelow(l, 200) + 500
	}
	particle.Phase = 0
	particle.Period = randomBelow(l, 10) + 20
	if flower {
		particle.Period += 10
	}
}

// fallingTick animates snow/flower particles.
func fallingTick(l *Layer, width, height int) {
	flower := l.Effect == 12
	for i := range l.EffectState.Particles {
		particle := &l.EffectState.Particles[i]
		low, high := 20, 29
		if flower {
			low, high = 30, 39
		}
		period := clampIntRange(particle.Period, low, high)
		phase := (maxInt(0, particle.Phase)%period + 1) % period
		angle := float64(phase) * 3.14159 * 2 / float64(period)
		if flower {
			angle = float64(phase+period/4) * 3.14159 * 2 / float64(period)
		}
		factor := 1000.0
		if flower {
			factor = 2000.0
		}
		dx := int((math.Cos(angle+3.14159*2/float64(period))-math.Cos(angle))*factor + 0.5)
		dy := 0
		if flower {
			dy = int((math.Sin(float64(phase%(period/2))*3.14159*2/float64(period)) - 0.8) * 300)
		}
		particle.Phase = phase
		particle.X = clampInt(int64(particle.X) + int64(particle.VelocityX) + int64(dx))
		particle.Y = clampInt(int64(particle.Y) + int64(particle.VelocityY) + int64(dy))
		y := int64(particle.Y) * int64(fallingSize(l, particle)) / (40 * 64)
		if y >= int64(height) {
			fallingSpawn(l, particle, width, height, i)
			particle.Y = -1000
		}
	}
}

// fallingSprites draws the snow/flower sprite sheet cells.
func fallingSprites(out *Surface, l *Layer, assets AnimationTexture) {
	if assets == nil {
		return
	}
	flower := l.Effect == 12
	name, fallback := "sys/ta_eff_snow", "sys/eff_snow"
	if flower {
		name, fallback = "sys/ta_eff_saku", "sys/eff_saku"
	}
	texture := assets(name)
	if texture == nil {
		texture = assets(fallback)
	}
	if texture == nil {
		return
	}
	particles := l.EffectState.Particles
	count := len(particles)
	if flower {
		count = minInt(count, maxInt(0, param(l, 3)))
	}
	start, end := param(l, 1), param(l, 2)
	if !flower && start == -1 {
		start = 0
	}
	if !flower && end == -1 {
		end = 5
	}
	limit := 5
	if flower {
		limit = 2
	}
	for i := 0; i < count; i++ {
		particle := &particles[i]
		if particle.Row < start || particle.Row > end || particle.Row < 0 || particle.Row > limit {
			continue
		}
		row := particle.Row
		size := fallingSize(l, particle)
		sy := snowRow[row]
		if flower {
			sy = flowerRow[row]
		}
		frame := particle.Variant
		if flower {
			period := clampIntRange(particle.Period, 30, 39)
			frame = (maxInt(0, particle.Phase) % period) * 8 / period
			if frame >= 5 {
				frame = 8 - frame
			}
		}
		if frame < 0 || frame > 4 {
			continue
		}
		x := clampInt(int64(particle.X) * int64(size) / (40 * 64))
		y := clampInt(int64(particle.Y) * int64(size) / (40 * 64))
		normalPicture(out, texture, Rect{size * frame, sy, size, size}, Rect{x, y, size, size}, true)
	}
}

// sparkleSpawn seeds one effect-42 sparkle.
func sparkleSpawn(l *Layer, particle *Particle, width, height int) {
	particle.Phase = 0
	particle.Period = randomBelow(l, 8) + 5
	axis := func(start, span, size int) int {
		position := int64(start) + int64(randomBelow(l, int64(span))) - 32
		return int(min64(max64(32, position), int64(size-32)))
	}
	particle.X = axis(param(l, 2), param(l, 4), width)
	particle.Y = axis(param(l, 3), param(l, 5), height)
}

// sparklesTick advances effect-42 sparkles.
func sparklesTick(l *Layer, width, height int) {
	for i := range l.EffectState.Particles {
		particle := &l.EffectState.Particles[i]
		if particle.Phase < clampIntRange(particle.Period, 5, 12)-1 {
			particle.Phase++
		} else {
			sparkleSpawn(l, particle, width, height)
		}
	}
}

// sparkles draws effect 42 using the host's kirakira texture.
func sparkles(out *Surface, l *Layer, assets AnimationTexture) {
	if assets == nil {
		return
	}
	texture := assets("sys/kirakira")
	if texture == nil || texture.CanvasWidth < 64 || texture.CanvasHeight < 64 {
		return
	}
	for i := range l.EffectState.Particles {
		particle := &l.EffectState.Particles[i]
		length := clampIntRange(particle.Period, 5, 12)
		phase := clampIntRange(particle.Phase, 0, length)
		peak := (length*7 + 5) / 10
		brightness := (length - phase) * 100 / maxInt(1, length-peak)
		if phase <= peak {
			brightness = phase * 100 / peak
		}
		threshold := 255 - brightness*255/100
		picturePixels(out, texture, Rect{0, 0, 64, 64}, Rect{particle.X, particle.Y, 64, 64},
			func(pixel, sample []byte) {
				add := maxInt(0, int(sample[2])-threshold)
				for c := 0; c < 3; c++ {
					pixel[c] = byte(minInt(255, int(pixel[c])+add))
				}
			})
	}
}

// raysTick advances effect 15's sun rays.
func raysTick(l *Layer) {
	for i := range l.EffectState.Particles {
		ray := &l.EffectState.Particles[i]
		if ray.Phase > 1 {
			ray.Phase--
			continue
		}
		ray.Reverse = !ray.Reverse
		if ray.Reverse {
			ray.Phase = 60 + randomBelow(l, 160)
		} else {
			ray.Phase = 1 + randomBelow(l, 2)
		}
	}
}

// sunRays is effect 15: slanted light rays from one edge.
func sunRays(out *Surface, l *Layer) {
	length := uint32(maxInt(1, int(duration(l))))
	frame := uint32(1)
	if duration(l) != 0 {
		frame = minU32(l.Count, length)
	}
	light := int(uint64(frame) * 65536 / uint64(length))
	width, height := out.Width, out.Height/2
	fromRight := 0
	if param(l, 1) != 0 {
		fromRight = 1
	}
	direction := 1
	if fromRight != 0 {
		direction = -1
	}
	rays := l.EffectState.Particles
	for i := 0; i < minInt(5, len(rays)); i++ {
		if !rays[i].Reverse {
			continue
		}
		start := (width*fromRight + direction*(i-2)*96) * 256
		velocity := direction * (i*128 + 96)
		initial := light + (7-i)*height*256/7 - 336*256
		for y := 0; y < height; y++ {
			fixed := start + velocity*y
			left := fixed / 256
			if fixed < 0 {
				left = (fixed - 255) / 256
			}
			shade := initial - y*256
			for x := maxInt(0, -left); x < 48 && left+x < width; x++ {
				add := maxInt(0, (shade+minInt(x, 48-x)*2048)/256)
				if add == 0 {
					continue
				}
				at := (y*out.Width + (left + x)) * 3
				for c := 0; c < 3; c++ {
					out.RGB[at+c] = byte(minInt(255, int(out.RGB[at+c])+add))
				}
			}
		}
	}
}

// flareTick advances effect 51's flare lifetimes packed in parameters.
func flareTick(l *Layer) {
	count := packedCount(l, 1, 8, 20)
	for i := 0; i < count; i++ {
		at := 16 + i*8
		flare := l.Parameters[at : at+8]
		visible := 0
		if flare[6] > 1 {
			visible = 1
		}
		flare[7] = int32(visible)
		if visible != 0 {
			flare[6]--
		} else {
			flare[6] = int32(randomBelow(l, 60) + 30)
		}
	}
}

// sunFlare is effect 51: additive flare disks travelling along a line.
func sunFlare(out *Surface, l *Layer) {
	length := int64(maxInt(1, int(duration(l))))
	frame := int64(1)
	if duration(l) != 0 {
		frame = int64(minU32(l.Count, uint32(length)))
	}
	at := func(start, end int) int {
		return clampInt(int64(param(l, start)) + (int64(param(l, end))-int64(param(l, start)))*frame/length)
	}
	x0, y0, x1, y1 := at(2, 4), at(3, 5), at(6, 8), at(7, 9)
	count := packedCount(l, 1, 8, 20)
	for i := 0; i < count; i++ {
		flare := l.Parameters[16+i*8 : 16+i*8+8]
		if flare[7] == 0 {
			continue
		}
		x := clampInt(int64(x0) + (int64(x1)-int64(x0))*int64(flare[0])/100)
		y := clampInt(int64(y0) + (int64(y1)-int64(y0))*int64(flare[0])/100)
		radius := clampIntRange(int(flare[1]), 1, 135)
		inner := clampIntRange(int(flare[2]), 0, radius-1)
		disk := Ellipse{x, y, radius, radius}
		color := [3]int{int(flare[3]), int(flare[4]), int(flare[5])}
		if inner == 0 {
			ellipseOverlay(out, disk, nil, color, 100, true)
			continue
		}
		width, height := out.Width, out.Height
		top := max64(0, int64(y)-int64(radius))
		bottom := min64(int64(height), int64(y)+int64(radius)+1)
		for row := top; row < bottom; row++ {
			span := disk.Span(int(row), width)
			distance := int(abs64(row - int64(y)))
			add := func(from, to int) {
				for column := from; column < to; column++ {
					pixel := (int(row)*out.Width + column) * 3
					for c := 0; c < 3; c++ {
						out.RGB[pixel+c] = byte(minInt(255, int(out.RGB[pixel+c])+(color[c]&255)))
					}
				}
			}
			if distance > inner {
				add(span[0], span[1])
			} else {
				extent := int(math.Sqrt(float64(inner*inner-distance*distance)) + 0.5)
				low := min64(int64(width-1), int64(x)-int64(extent))
				high := max64(int64(span[0]), int64(x)+int64(extent))
				add(span[0], int(min64(low, int64(span[1]))))
				if high < int64(span[1]) {
					add(int(high), span[1]-1)
				}
			}
		}
	}
}

// flareInit seeds effect 51's packed flare records.
func flareInit(l *Layer) {
	count := param(l, 1)
	ensureParams(l, maxInt(len(l.Parameters), 16+count*8))
	rings := 0
	for i := 0; i < count; i++ {
		at := 16 + i*8
		flare := l.Parameters[at : at+8]
		flare[0] = int32((i+1)*150/count + randomBelow(l, int64(150/count)))
		flare[1] = int32(16 + randomBelow(l, 64))
		if i == count-1 {
			flare[1] = int32(12 + randomBelow(l, 12))
		}
		flare[2] = 0
		for c := 0; c < 3; c++ {
			flare[3+c] = int32(24 + randomBelow(l, 64))
		}
		if rings < param(l, 10) && (randomBelow(l, 100) < 18 || i == count-3) {
			flare[1] = int32(72 + randomBelow(l, 64))
			flare[2] = int32(maxInt(3, int(flare[1])-20-randomBelow(l, 16)))
			for c := 0; c < 3; c++ {
				flare[3+c] = int32(10 + randomBelow(l, 24))
			}
			rings++
		}
		flare[6] = int32(20 + randomBelow(l, 30))
	}
	flareTick(l)
}

// speedStreakSpawn seeds one effect-85 streak.
func speedStreakSpawn(l *Layer, streak *Particle, initial bool) {
	length := int64(maxInt(81, param(l, 2)))
	speed := param(l, 4)
	streak.Y = clampInt(int64(param(l, 9)) + int64(randomBelow(l, int64(param(l, 11))-2)))
	base := int64(param(l, 8))
	switch {
	case initial:
		streak.X = clampInt(base - length + int64(randomBelow(l, int64(param(l, 10))+length*2)))
	case speed < 0:
		streak.X = clampInt(base + int64(param(l, 10)) + int64(randomBelow(l, length+1)))
	default:
		streak.X = clampInt(base - length*2 + int64(randomBelow(l, length+1)))
	}
	variation := maxInt(1, absInt(speed/4))
	streak.VelocityX = clampInt(int64(speed) + int64(randomBelow(l, int64(2*variation))) - int64(variation))
	streak.Variant = clampInt(length + int64(randomBelow(l, length/2)))
	streak.Reverse = randomBelow(l, 2) != 0
}

// speedStreakTick advances effect 85.
func speedStreakTick(l *Layer) {
	left := int64(param(l, 8)) - int64(param(l, 2))*125/100
	right := int64(param(l, 8)) + int64(param(l, 10))
	for i := range l.EffectState.Particles {
		streak := &l.EffectState.Particles[i]
		streak.X = clampInt(int64(streak.X) + int64(streak.VelocityX))
		if param(l, 4) > 0 {
			if int64(streak.X) > right {
				speedStreakSpawn(l, streak, false)
			}
		} else if int64(streak.X) < left {
			speedStreakSpawn(l, streak, false)
		}
	}
}

// speedStreaks draws effect 85's motion lines.
func speedStreaks(out *Surface, l *Layer) {
	left := clampIntRange(param(l, 8), 0, out.Width)
	right := min64(int64(out.Width), int64(param(l, 8))+int64(param(l, 10)))
	color := [3]int{param(l, 5) & 255, param(l, 6) & 255, param(l, 7) & 255}
	for i := range l.EffectState.Particles {
		streak := &l.EffectState.Particles[i]
		start := int64(streak.X)
		end := start + int64(streak.Variant)
		row := func(y int64, solid, fade int) {
			if y < 0 || y >= int64(out.Height) {
				return
			}
			first := max64(int64(left), start)
			last := min64(right, end-int64(solid))
			if last > first {
				box(out, int(first), int(y), int(last-first), 1, color, 100)
			}
			origin := end - int64(fade)
			tail := min64(right, origin+64)
			for x := max64(int64(left), origin); x < tail; x++ {
				opacity := 255 - int(x-origin)*4
				at := (int(y)*out.Width + int(x)) * 3
				for c := 0; c < 3; c++ {
					out.RGB[at+c] = byte((color[c]*opacity + int(out.RGB[at+c])*(255-opacity)) >> 8)
				}
			}
		}
		if streak.Reverse {
			row(int64(streak.Y), 80, 80)
		}
		row(int64(streak.Y)+1, 64, 64)
		if streak.Reverse {
			row(int64(streak.Y)+2, 64, 80)
		}
	}
}

// noiseSpawn seeds one noise band of effect 106.
func noiseSpawn(l *Layer, band *NoiseBand, height int) {
	state := l.EffectState
	rnd := func(n int64) int {
		return int(randomNext(&state.Seed) % uint32(clampInt64(n, 1, math.MaxInt32)))
	}
	remaining := int64(param(l, 6))
	lifeDelta := remaining * 2 / 10
	if lifeDelta > 0 {
		remaining += int64(rnd(lifeDelta*2)) - lifeDelta
	}
	band.Remaining = maxInt(1, clampInt(remaining))
	length := int64(param(l, 4))
	lengthDelta := int64(param(l, 5)) * length / 100
	if lengthDelta > 0 {
		length += int64(rnd(min64(lengthDelta, 1073741823)*2)) - lengthDelta
	}
	band.Length = int(clampInt64(length, 1, 1048576))
	span := maxInt(1, height-band.Length)
	band.Y = rnd(int64(span))
	band.Strength = 20 + rnd(60)
}

// noiseRaster rebuilds effect 106's per-row horizontal displacement.
func noiseRaster(l *Layer, width, height int) {
	state := l.EffectState
	state.Raster = resizeSlice(state.Raster, height)
	clear(state.Raster)
	if l.Texture == nil {
		return
	}
	if param(l, 8) > 0 {
		for i := range state.Raster {
			amount := clampInt((int64(randomNext(&state.Seed)%uint32(param(l, 8))) + 50) / 100)
			if amount != 0 {
				delta := amount
				if randomNext(&state.Seed)%2 == 0 {
					delta = -delta
				}
				state.Raster[i] = delta
			}
		}
	}
	wave := clampIntRange(param(l, 3), 1, 1048576)
	strength := clampIntRange(param(l, 2), -100000, 100000)
	dst := destination(l)
	for i := range state.Bands {
		band := &state.Bands[i]
		power := max64(1, int64(strength)*int64(band.Strength)/100)
		half := maxInt(1, band.Length/2)
		r := 100
		for y := 0; y < band.Length; y++ {
			if y%wave == 0 {
				r = int(randomNext(&state.Seed)%70) + 30
			}
			waveMul := wave - (y%wave)*2
			sign := 1
			if y%(wave*2) >= wave {
				sign = -1
			}
			edge := y % half
			if y >= half {
				if y < half*2 {
					edge = half - edge
				} else {
					edge = 0
				}
			}
			delta := int64(r) * int64(edge) * int64(waveMul) * power /
				(int64(half) * int64(wave) * 100) * int64(sign)
			yy := int64(band.Y) + int64(dst.Y) + int64(y)
			if yy >= 0 && yy < int64(height) {
				state.Raster[yy] = clampInt(int64(state.Raster[yy]) + delta)
			}
		}
	}
}

// noiseTick advances effect 106.
func noiseTick(l *Layer, width, height int) {
	if l.Texture == nil {
		return
	}
	state := l.EffectState
	pictureHeight := l.Texture.CanvasHeight
	for i := range state.Bands {
		band := &state.Bands[i]
		band.Remaining--
		if band.Remaining <= 0 {
			noiseSpawn(l, band, pictureHeight)
		}
		band.Y = clampInt(int64(band.Y) + int64(param(l, 7)))
		if band.Y < -band.Length || band.Y >= pictureHeight {
			noiseSpawn(l, band, pictureHeight)
		}
		band.Strength += int(randomNext(&state.Seed)%10) - 6
		if randomNext(&state.Seed)%100 < 2 {
			band.Strength += int(randomNext(&state.Seed)%160) - 40
		}
		band.Strength = clampIntRange(band.Strength, 30, 100)
	}
	noiseRaster(l, width, height)
}

// fireflySpawn seeds one effect-138 firefly.
func fireflySpawn(l *Layer, fly *Firefly, randomStart bool) {
	state := l.EffectState
	rnd := func(n int) int {
		return int(randomNext(&state.Seed) % uint32(maxInt(1, n)))
	}
	fly.X = float32(clampInt(int64(param(l, 8)) + int64(rnd(param(l, 10)))))
	fly.Y = float32(clampInt(int64(param(l, 9)) + int64(rnd(param(l, 11)))))
	ratio := func(r int) float32 {
		if r <= 0 {
			return 1
		}
		v := 100.0 + float32(rnd(clampInt(int64(r)*2))) - float32(r/2)
		return maxFloat32(1.0, v) / 100.0
	}
	fly.SpeedX = float32(param(l, 12)) * ratio(param(l, 14))
	fly.SpeedY = float32(param(l, 13)) * ratio(param(l, 14))
	fly.Period = clampInt(int64(rnd(clampInt(int64(param(l, 21))*4))) + int64(param(l, 21)))
	fly.Phase = rnd(fly.Period)
	fly.In = maxInt(0, int(clampF(float64(param(l, 15))*float64(ratio(param(l, 17))), 0, 1e7)))
	fly.Out = maxInt(0, int(clampF(float64(param(l, 16))*float64(ratio(param(l, 17))), 0, 1e7)))
	keep := max64(1, int64(param(l, 0))-int64(fly.In)-int64(fly.Out))
	fly.Keep = maxInt(1, int(clampF(float64(keep)*float64(ratio(param(l, 17))), 0, 1e7)))
	life := clampInt(int64(fly.In) + int64(fly.Keep) + int64(fly.Out))
	if randomStart {
		fly.Frame = rnd(life)
	} else {
		fly.Frame = 0
	}
}

func maxFloat32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// fireflyTick advances effect 138.
func fireflyTick(l *Layer, width, height int) {
	angle := float64(param(l, 22)) * (3.14159 * 2 / 360.0)
	for i := range l.EffectState.Fireflies {
		fly := &l.EffectState.Fireflies[i]
		if fly.Period == 0 {
			if param(l, 20) != 0 {
				fireflySpawn(l, fly, false)
			}
			continue
		}
		fly.Frame++
		if fly.Frame > fly.In+fly.Keep+fly.Out {
			if param(l, 19) == 0 {
				fly.Period = 0
				continue
			}
			fly.Frame = 0
		}
		fly.X += fly.SpeedX
		fly.Y += fly.SpeedY
		fly.Phase = (fly.Phase + 1) % fly.Period
		wave := math.Cos(float64(fly.Phase)*3.14159*2/float64(fly.Period)) * float64(param(l, 23))
		if param(l, 22) == -1 {
			if math.Abs(float64(fly.SpeedX)) > math.Abs(float64(fly.SpeedY)) {
				fly.Y += float32(wave*0.2 + 0.5)
			} else {
				fly.X += float32(wave*0.2 + 0.5)
			}
		} else {
			fly.X += float32(wave*0.2*math.Cos(angle) + 0.5)
			fly.Y += float32(wave*0.2*math.Sin(angle) + 0.5)
		}
		leftBound := float32(-int64(param(l, 2)) / 2)
		rightBound := float32(int64(width) + int64(param(l, 2))/2)
		topBound := float32(-int64(param(l, 3)) / 2)
		bottomBound := float32(int64(height) + int64(param(l, 3))/2)
		if (fly.SpeedX < 0 && fly.X < leftBound) || (fly.SpeedX >= 0 && fly.X > rightBound) ||
			(fly.SpeedY < 0 && fly.Y < topBound) || (fly.SpeedY >= 0 && fly.Y > bottomBound) {
			fly.Period = 0
		}
	}
}

// fireflies draws effect 138's sprite-sheet fireflies.
func fireflies(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	t := l.Texture
	if param(l, 2) <= 0 || param(l, 3) <= 0 {
		return
	}
	cellW, cellH := param(l, 2), param(l, 3)
	cols, rows := t.CanvasWidth/cellW, t.CanvasHeight/cellH
	if cols <= 0 || rows <= 0 {
		return
	}
	for i := range l.EffectState.Fireflies {
		fly := &l.EffectState.Fireflies[i]
		if fly.Period == 0 {
			continue
		}
		x := int(clampF(float64(fly.X), -1e7, 1e7)) - cellW/2
		y := int(clampF(float64(fly.Y), -1e7, 1e7)) - cellH/2
		frame := fly.Frame
		if param(l, 5) > 1 {
			frame /= param(l, 5)
		}
		sx := (frame % cols) * cellW
		sy := (i % rows) * cellH
		percent := param(l, 6)
		switch {
		case fly.Frame < fly.In:
			percent = clampInt(int64(param(l, 6)) + (int64(param(l, 7))-int64(param(l, 6)))*int64(fly.Frame)/int64(maxInt(1, fly.In)))
		case fly.Frame < fly.In+fly.Keep:
			percent = param(l, 7)
		case fly.Frame < fly.In+fly.Keep+fly.Out:
			percent = clampInt(int64(param(l, 7)) - (int64(param(l, 7))-int64(param(l, 6)))*int64(fly.Frame-fly.In-fly.Keep)/int64(maxInt(1, fly.Out)))
		}
		percent = minInt(maxInt(percent, param(l, 6)), param(l, 7))
		if percent == 0 {
			continue
		}
		signed := int64(percent)
		if param(l, 4) == 1 {
			signed = -signed
		}
		subtract := signed < 0
		scale := int(min64(65535, abs64(signed)*256/100))
		right := int(min64(int64(out.Width), int64(x)+int64(cellW)))
		bottom := int(min64(int64(out.Height), int64(y)+int64(cellH)))
		for yy := maxInt(0, y); yy < bottom; yy++ {
			for xx := maxInt(0, x); xx < right; xx++ {
				src := texel(t, sx+xx-x, sy+yy-y)
				if src[3] == 0 {
					continue
				}
				at := (yy*out.Width + xx) * 3
				for c := 0; c < 3; c++ {
					amount := minInt(255, (src[c]*scale)>>8)
					if subtract {
						amount = -amount
					}
					target := clampIntRange(int(out.RGB[at+c])+amount, 0, 255)
					out.RGB[at+c] = byte(((target * src[3]) >> 8) + ((int(out.RGB[at+c]) * (256 - src[3])) >> 8))
				}
			}
		}
	}
}

// oldFireflySpawn seeds one effect-71 firefly.
func oldFireflySpawn(l *Layer, fly *OldFirefly, defaults bool) {
	state := l.EffectState
	rnd := func(n int64) int64 {
		return int64(randomNext(&state.Seed)) % clampInt64(n, 1, math.MaxInt32)
	}
	x, y, w, h := param(l, 2), param(l, 3), param(l, 4), param(l, 5)
	if defaults {
		x, y, w, h = 600, 300, 100, 100
	}
	fly.X = (int64(x) + rnd(int64(w))) * 256
	fly.Y = (int64(y) + rnd(int64(h))) * 256
	speed := func(v int) int64 {
		base := int64(v) * 256
		delta := max64(1, abs64(base/2))
		return base + rnd(delta) - delta/2
	}
	sx, sy := param(l, 6), param(l, 7)
	if defaults {
		sx, sy = -3, -2
	}
	fly.SpeedX = speed(sx)
	fly.SpeedY = speed(sy)
	wobble := param(l, 15)
	if defaults {
		wobble = 15
	}
	fly.Period = clampInt(rnd(int64(wobble)*4) + int64(wobble))
	fly.Phase = clampInt(rnd(int64(fly.Period)))
}

// oldFireflyTick advances effect 71.
func oldFireflyTick(l *Layer, width, height int) {
	state := l.EffectState
	start := clampIntRange(param(l, 12), 0, 600)
	end := minInt(600, start+param(l, 1))
	end = minInt(end, len(state.OldFireflies))
	angle := float64(param(l, 16)) * (3.14159 * 2 / 360.0)
	for i := start; i < end; i++ {
		fly := &state.OldFireflies[i]
		if fly.Period == 0 {
			if param(l, 11) != 0 {
				oldFireflySpawn(l, fly, false)
			}
			continue
		}
		fly.X += fly.SpeedX
		fly.Y += fly.SpeedY
		fly.Phase = (fly.Phase + 1) % fly.Period
		wave := math.Cos(float64(fly.Phase)*3.14159*2/float64(fly.Period)) * float64(param(l, 17)) * 256
		if param(l, 16) == -1 {
			delta := int64(clampF(wave*0.2+0.5, -1e12, 1e12))
			if abs64(fly.SpeedX) > abs64(fly.SpeedY) {
				fly.Y += delta
			} else {
				fly.X += delta
			}
		} else {
			fly.X += int64(clampF(wave*0.2*math.Cos(angle)+0.5, -1e12, 1e12))
			fly.Y += int64(clampF(wave*0.2*math.Sin(angle)+0.5, -1e12, 1e12))
		}
		x, y := fly.X/256, fly.Y/256
		if (fly.SpeedX < 0 && x < 4) || (fly.SpeedX >= 0 && x > int64(width)-4) ||
			(fly.SpeedY < 0 && y < 4) || (fly.SpeedY >= 0 && y > int64(height)-4) {
			fly.Period = 0
		}
	}
}

// oldFireflies draws effect 71's soft 8x8 glows.
func oldFireflies(out *Surface, l *Layer) {
	start := clampIntRange(param(l, 12), 0, 600)
	end := minInt(600, start+param(l, 1))
	end = minInt(end, len(l.EffectState.OldFireflies))
	length := uint32(maxInt(1, int(duration(l))))
	percent := clampInt64(100+(int64(param(l, 14))-100)*int64(l.Count)/int64(length), 0, 100)
	for i := start; i < end; i++ {
		fly := &l.EffectState.OldFireflies[i]
		if fly.Period == 0 {
			continue
		}
		x, y := fly.X>>8, fly.Y>>8
		if x < 4 || y < 4 || x >= int64(out.Width)-4 || y >= int64(out.Height)-4 {
			continue
		}
		for yy := 0; yy < 8; yy++ {
			for xx := 0; xx < 8; xx++ {
				dx, dy := (xx-4)*2+1, (yy-4)*2+1
				radius := math.Sqrt(float64(dx*dx + dy*dy))
				attenuation := int(radius * radius * 2)
				at := (int(y-4+int64(yy))*out.Width + int(x-4+int64(xx))) * 3
				for c := 0; c < 3; c++ {
					source := int64(param(l, 8+c))
					amount := int(clampInt64((abs64(source)-int64(attenuation))*percent/100, 0, 255))
					if source < 0 {
						amount = -amount
					}
					out.RGB[at+c] = byte(clampIntRange(int(out.RGB[at+c])+amount, 0, 255))
				}
			}
		}
	}
}

// rainSpawn seeds one effect-13 raindrop.
func rainSpawn(l *Layer, drop *RainDrop, width, height int, initial bool) {
	state := l.EffectState
	rnd := func(n int64) int64 {
		return int64(randomNext(&state.Seed)) % clampInt64(n, 1, math.MaxInt32)
	}
	direction := int64(param(l, 1)) + rnd(16) - 8
	spread := abs64(direction * int64(height) / 256)
	drop.X = (rnd(int64(width)+spread*2) - spread) * 256
	drop.Y = -rnd(int64(param(l, 3))) * 256
	drop.Speed = clampInt(int64(param(l, 3)) + rnd(int64(maxInt(1, param(l, 3)/2))))
	drop.Length = clampInt(int64(maxInt(1, param(l, 4)/2)) + rnd(int64(param(l, 4))))
	drop.Direction = direction * 256
	if initial {
		drop.Y = (rnd(int64(height)+int64(param(l, 4))) - int64(param(l, 4))) * 256
	}
}

// rainTick advances effect 13's drops.
func rainTick(l *Layer, width, height int) {
	for i := range l.EffectState.Drops {
		drop := &l.EffectState.Drops[i]
		drop.X += drop.Direction * int64(drop.Speed) / 256
		drop.Y += int64(drop.Speed) * 256
		if drop.Y >= int64(height)*256 {
			rainSpawn(l, drop, width, height, false)
		}
	}
}

// rain draws effect 13's slanted rain lines.
func rain(out *Surface, l *Layer) {
	color := [3]int{clampIntRange(param(l, 5), 0, 255), clampIntRange(param(l, 6), 0, 255),
		clampIntRange(param(l, 7), 0, 255)}
	for i := range l.EffectState.Drops {
		drop := &l.EffectState.Drops[i]
		x := (drop.X + 128) >> 8
		y := drop.Y / 256
		if y >= int64(out.Height) || y+int64(drop.Length) < 0 {
			continue
		}
		dx := (drop.Direction * int64(drop.Length)) >> 16
		dy := int64(drop.Length)
		length := max64(1, max64(abs64(dx), dy))
		steps := min64(length, 1000000)
		for i := int64(0); i <= steps; i++ {
			xx := x + (dx*i+length/2)/length
			yy := y + (dy*i+length/2)/length
			if xx < 0 || yy < 0 || xx >= int64(out.Width) || yy >= int64(out.Height) {
				continue
			}
			at := (int(yy)*out.Width + int(xx)) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte(color[c])
			}
		}
	}
}
