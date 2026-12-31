package render

import "math"

// condensationPatterns are the stamped steam and wipe stencils of effect 97,
// generated once with the same xorshift sequence and iteration order as the
// reference so the visual pattern is identical.
type condensationPatterns struct {
	steam [4][32 * 32]byte
	wipe  [2][128 * 128]byte
}

var defaultCondensationPatterns = buildCondensationPatterns()

func buildCondensationPatterns() condensationPatterns {
	var patterns condensationPatterns
	seed := uint32(0x7f4a7c15)
	for s := range patterns.steam {
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				dx, dy := x-16, y-16
				distance := int(math.Sqrt(float64(dx*dx + dy*dy)))
				noise := int(randomNext(&seed) & 7)
				patterns.steam[s][y*32+x] = byte(maxInt(1, 9-distance+noise))
			}
		}
	}
	for s := range patterns.wipe {
		for y := 0; y < 128; y++ {
			for x := 0; x < 128; x++ {
				dx, dy := x-64, y-64
				distance := int(math.Sqrt(float64(dx*dx + dy*dy)))
				noise := int(randomNext(&seed) & 31)
				patterns.wipe[s][y*128+x] = byte((20 + noise) * maxInt(0, 64-distance) / 64)
			}
		}
	}
	return patterns
}

func updateCondensation(mask []byte, texture *Texture, area Rect, delta func(x, y int) int) {
	crop := texture.Content()
	left, top := maxInt(area.X, crop.X), maxInt(area.Y, crop.Y)
	right, bottom := minInt(area.X+area.Width, crop.X+crop.Width), minInt(area.Y+area.Height, crop.Y+crop.Height)
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			at := (y-crop.Y)*texture.PixelWidth() + (x - crop.X)
			if at < 0 || at >= len(mask) {
				continue
			}
			mask[at] = byte(clampIntRange(int(mask[at])+delta(x-area.X, y-area.Y), 0, 255))
		}
	}
}

// bathWindowTick updates effect 97's condensation mask from stamped steam and
// cursor wipes. The layer counter is deliberately kept at zero.
func bathWindowTick(l *Layer, width, height int, cursor Point) {
	l.Count = 0
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	w, h := texture.CanvasWidth, texture.CanvasHeight
	if w < 1 || h < 1 {
		return
	}
	area := uint64(texture.PixelWidth()) * uint64(texture.PixelHeight())
	if area > uint64(MaxPixels) || uint64(len(texture.RGBA)) != area*4 {
		return
	}
	state := l.EffectState
	if uint64(len(state.Condensation)) != area {
		state.Condensation = make([]byte, area)
		for i := uint64(0); i < area; i++ {
			state.Condensation[i] = texture.RGBA[i*4+3]
		}
	}
	patterns := &defaultCondensationPatterns
	count := clampIntRange(param(l, 3), 0, 32)
	columns := maxInt(1, w/8)
	var steam [32]Point
	for i := 0; i < count; i++ {
		x := (randomBelow(l, int64(columns)) - 2) * 8
		y := randomBelow(l, int64(h)) - 16
		steam[i] = Point{x, y}
	}
	pattern := randomBelow(l, 4)
	for i := 0; i < count; i++ {
		pos := steam[i]
		stamp := &patterns.steam[pattern]
		size := minInt(32, columns*8-pos.X)
		updateCondensation(state.Condensation, texture, Rect{pos.X, pos.Y, size, 32},
			func(x, y int) int {
				if y < 0 || y >= 32 || x < 0 || x >= 32 {
					return 0
				}
				return int(stamp[y*32+x])
			})
		pattern = (pattern + 1) % 4
	}
	moved := cursor.X != state.OffsetX || cursor.Y != state.OffsetY
	state.OffsetX, state.OffsetY = cursor.X, cursor.Y
	if !moved || cursor.X < 0 || cursor.X >= width || cursor.Y < 0 || cursor.Y >= height {
		return
	}
	half := clampIntRange(param(l, 1), 8, 128) / 2
	wipeArea := Rect{cursor.X - half, cursor.Y - half, half * 2, half * 2}
	if wipeArea.X >= w || wipeArea.Y >= h {
		return
	}
	stamp := &patterns.wipe[randomBelow(l, 2)]
	updateCondensation(state.Condensation, texture, wipeArea, func(x, y int) int {
		// The reference scales into the 128x128 stencil; clamp keeps a
		// malformed area from indexing outside it.
		sx := x * 128 / wipeArea.Width
		sy := y * 128 / wipeArea.Height
		if sx < 0 || sx >= 128 || sy < 0 || sy >= 128 {
			return 0
		}
		return -int(stamp[sy*128+sx])
	})
}

// bathWindow is effect 97's draw: the texture composited through the
// condensation mask.
func bathWindow(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	area := Rect{param(l, 4), param(l, 5), param(l, 6), param(l, 7)}
	mask := l.EffectState.Condensation
	if !texture.HasMask || len(mask) == 0 {
		normalPicture(out, texture, area, area, true)
		return
	}
	width := minInt(area.Width, texture.Width)
	height := minInt(area.Height, texture.Height)
	bottom := min64(int64(out.Height), int64(area.Y)+int64(height))
	right := min64(int64(out.Width), int64(area.X)+int64(width))
	for y := maxInt(0, area.Y); y < int(bottom); y++ {
		for x := maxInt(0, area.X); x < int(right); x++ {
			sx := int64(area.X) + int64(x-area.X) - int64(texture.ContentX)
			sy := int64(area.Y) + int64(y-area.Y) - int64(texture.ContentY)
			if sx < 0 || sy < 0 || sx >= int64(texture.Width) || sy >= int64(texture.Height) {
				continue
			}
			si := (int(sy)*texture.PixelWidth() + int(sx)) * 4
			index := si / 4
			if index >= len(mask) {
				continue
			}
			a := int(mask[index])
			if a == 0 {
				continue
			}
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				if a == 255 {
					out.RGB[di+c] = texture.RGBA[si+c]
				} else {
					out.RGB[di+c] = byte(((int(texture.RGBA[si+c]) * a) >> 8) +
						((int(out.RGB[di+c]) * (256 - a)) >> 8))
				}
			}
		}
	}
}

// rain2 is effect 56: a tiled texture scrolling in up to four parallax planes.
func rain2(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	t := l.Texture
	w, h := t.CanvasWidth, t.CanvasHeight
	if w <= 0 || h <= 0 {
		return
	}
	for n := param(l, 3) - 1; n >= 0; n-- {
		if n >= len(l.EffectState.Rain) {
			continue
		}
		plane := &l.EffectState.Rain[n]
		x, y := clampInt(plane.X/100), clampInt(plane.Y/100)
		startX, startY := 0, 0
		if x > 0 {
			startX = -1
		}
		if y > 0 {
			startY = -1
		}
		endX := int64(0)
		if x+w < out.Width {
			endX = (int64(out.Width) - int64(x) - int64(w) + int64(w) - 1) / int64(w)
		}
		endY := int64(0)
		if y+h < out.Height {
			endY = (int64(out.Height) - int64(y) - int64(h) + int64(h) - 1) / int64(h)
		}
		for j := int64(startY); j <= endY; j++ {
			for i := int64(startX); i <= endX; i++ {
				normalPicture(out, t, Rect{0, 0, w, h},
					Rect{clampInt(int64(x) + i*int64(w)), clampInt(int64(y) + j*int64(h)), w, h}, true)
			}
		}
	}
}

// rain4 is effect 102: a perspective rain field built from texture copies at
// decreasing scale.
func rain4(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	t := l.Texture
	if t.CanvasWidth <= 0 || t.CanvasHeight <= 0 {
		return
	}
	p := func(i int) int { return param(l, i) }
	count, high, low := p(1), p(2), p(3)
	span := high - low
	if span <= 0 {
		span = 1
	}
	var distances [4]int
	start, best := 0, 10000
	if p(4) < 0 {
		best = 0
	}
	for i := 0; i < count && i < len(distances); i++ {
		d := int64(l.EffectState.Distance) + int64(span)*int64(i)/int64(count)
		if d > int64(high) {
			d = (d-int64(low))%int64(span) + int64(low)
		}
		distances[i] = clampInt(d)
		if (p(4) < 0 && d > int64(best)) || (p(4) >= 0 && d < int64(best)) {
			best = clampInt(d)
			start = i
		}
	}
	key := texel(t, 0, 0)
	for n := 0; n < count; n++ {
		if count == 0 {
			break
		}
		d := distances[start]
		if d == 0 {
			d = 1
		}
		step := 1
		if p(4) < 0 {
			step = -1
		}
		start = (start + step + count) % count
		if d < 0 {
			continue
		}
		alpha := 100
		if p(8) > 0 {
			fromLow, fromHigh := d-low, high-d
			if fromLow < p(8) {
				alpha = clampInt(int64(fromLow)*(100-int64(p(7)))/int64(p(8)) + int64(p(7)))
			} else if fromHigh < p(8) {
				alpha = clampInt(int64(fromHigh)*(100-int64(p(7)))/int64(p(8)) + int64(p(7)))
			}
		}
		alpha = clampIntRange(alpha, 1, 100)
		w := clampInt(int64(t.CanvasWidth) * 100 / int64(d))
		h := clampInt(int64(t.CanvasHeight) * 100 / int64(d))
		if w <= 0 || h <= 0 {
			continue
		}
		x0, y0 := p(5)-w/2, p(6)-h/2
		firstX, firstY := int64(0), int64(0)
		if x0 > 0 {
			firstX = -((int64(x0) + int64(w) - 1) / int64(w))
		}
		if y0 > 0 {
			firstY = -((int64(y0) + int64(h) - 1) / int64(h))
		}
		lastX, lastY := int64(0), int64(0)
		if x0+w < out.Width {
			lastX = (int64(out.Width) - int64(x0) - int64(w) + int64(w) - 1) / int64(w)
		}
		if y0+h < out.Height {
			lastY = (int64(out.Height) - int64(y0) - int64(h) + int64(h) - 1) / int64(h)
		}
		stepX := int64(t.CanvasWidth) * 65536 / int64(w)
		stepY := int64(t.CanvasHeight) * 65536 / int64(h)
		for j := firstY; j <= lastY; j++ {
			for i := firstX; i <= lastX; i++ {
				tx := int64(x0) + i*int64(w)
				ty := int64(y0) + j*int64(h)
				left, top := int(max64(0, tx)), int(max64(0, ty))
				right := int(min64(int64(out.Width), tx+int64(w)))
				bottom := int(min64(int64(out.Height), ty+int64(h)))
				skipX := (int64(left) - tx) * int64(t.CanvasWidth) * 65536 / int64(w)
				skipY := (int64(top) - ty) * int64(t.CanvasHeight) * 65536 / int64(h)
				for y := top; y < bottom; y++ {
					for x := left; x < right; x++ {
						sx := int((skipX + int64(x-left)*stepX) >> 16)
						sy := int((skipY + int64(y-top)*stepY) >> 16)
						src := texel(t, sx, sy)
						if t.HasMask {
							if src[3] == 0 {
								continue
							}
						} else if src[0] == key[0] && src[1] == key[1] && src[2] == key[2] {
							continue
						}
						a := alpha * 256 / 100
						if t.HasMask {
							if alpha == 100 {
								a = src[3]
							} else {
								a = (src[3] * (alpha * 256 / 100)) >> 8
							}
						}
						at := (y*out.Width + x) * 3
						for c := 0; c < 3; c++ {
							if alpha == 100 && (!t.HasMask || a == 255) {
								out.RGB[at+c] = byte(src[c])
							} else {
								out.RGB[at+c] = byte(((src[c] * a) >> 8) + ((int(out.RGB[at+c]) * (255 - a)) >> 8))
							}
						}
					}
				}
			}
		}
	}
}

// sunaTick refreshes effect 29's sand noise words, alternating the half of
// each 32-bit word that is regenerated.
func sunaTick(l *Layer) {
	state := l.EffectState
	w := maxInt(0, param(l, 8)&^7)
	h := maxInt(0, param(l, 9)&^1)
	words := w * h / 16
	state.NoisePhase ^= 1
	for i := 0; i < words/2 && i*2+int(state.NoisePhase) < len(state.Noise); i++ {
		value := (randomNext(&state.Seed) & 0x7fff) | ((randomNext(&state.Seed) & 0x7fff) << 16)
		state.Noise[i*2+int(state.NoisePhase)] ^= value
	}
}

// suna is effect 29: the sand grain overlay.
func suna(out *Surface, l *Layer) {
	p := func(i int) int { return param(l, i) }
	left, top := maxInt(0, p(6)&^7), maxInt(0, p(7)&^1)
	w := minInt(maxInt(0, p(8)&^7), out.Width-left)
	h := minInt(maxInt(0, p(9)&^1), out.Height-top)
	if w < 8 || h < 2 {
		return
	}
	alpha := 256
	if p(1) != 0 {
		alpha = clampIntRange(interpolate(l, clampInt(int64(p(3))*256/100), clampInt(int64(p(2))*256/100), p(4), p(5)), 0, 256)
	}
	if alpha == 0 {
		return
	}
	noise := l.EffectState.Noise
	index := 0
	for y := 0; y < h/2; y++ {
		for x := 0; x < w/8; x++ {
			if index >= len(noise) {
				return
			}
			word := noise[index] << 1
			index++
			for k := 0; k < 4; k++ {
				gray := int((word >> (k * 8)) & 255)
				for dy := 0; dy < 2; dy++ {
					for dx := 0; dx < 2; dx++ {
						at := ((top+y*2+dy)*out.Width + (left + x*8 + k*2 + dx)) * 3
						for c := 0; c < 3; c++ {
							if alpha == 256 {
								out.RGB[at+c] = byte(gray)
							} else {
								out.RGB[at+c] = byte(((gray * alpha) >> 8) + ((int(out.RGB[at+c]) * (256 - alpha)) >> 8))
							}
						}
					}
				}
			}
		}
	}
}
