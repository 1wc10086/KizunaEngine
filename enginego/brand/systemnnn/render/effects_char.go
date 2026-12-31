package render

import (
	"math"
	"strconv"
)

// translucentPicture draws masked pixels with a percentage weight. The 255
// mask case uses a 256 denominator while partial masks use 255, matching the
// original's MMX contract.
func translucentPicture(out *Surface, texture *Texture, src, dst Rect, percent int) {
	if !texture.HasMask || percent <= 0 {
		return
	}
	weight := minInt(100, percent) * 256 / 100
	picturePixels(out, texture, src, dst, func(pixel, sample []byte) {
		mask := int(sample[3])
		if mask == 0 {
			return
		}
		srcWeight := weight
		if mask != 255 {
			srcWeight = mask * weight / 256
		}
		dstWeight := 255 - srcWeight
		if mask == 255 {
			dstWeight = 256 - srcWeight
		}
		for c := 0; c < 3; c++ {
			pixel[c] = byte((int(sample[c])*srcWeight + int(pixel[c])*dstWeight) >> 8)
		}
	})
}

// bufferAnimation is effect 19: plays a texture from another slot.
func bufferAnimation(out *Surface, layers *[32]Layer, l *Layer) {
	start := param(l, 4)
	frame := animationIndex(l.Count, param(l, 2), maxInt(1, param(l, 1)), param(l, 3) != 0)
	index := clampInt64(int64(start)+int64(frame), 0, 15)
	buffer := &layers[index]
	if buffer.Texture == nil {
		return
	}
	dst := destination(buffer)
	src := Rect{0, 0, dst.Width, dst.Height}
	if start == 0 || start == 1 {
		normalPicture(out, buffer.Texture, src, dst, start == 1)
	} else {
		percent := interpolate(l, param(l, 7), param(l, 6), param(l, 8), param(l, 9))
		translucentPicture(out, buffer.Texture, src, dst, percent)
	}
}

// spriteAnimation is effect 63: a grid sprite sheet with per-frame timing.
func spriteAnimation(out *Surface, l *Layer) {
	length := int(duration(l))
	if l.Texture == nil || l.Count >= uint32(length) {
		return
	}
	texture := l.Texture
	w, h := param(l, 1), param(l, 2)
	if w < 1 || h < 1 {
		return
	}
	columns, rows := texture.CanvasWidth/w, texture.CanvasHeight/h
	if columns == 0 || rows == 0 {
		return
	}
	span := maxInt(1, length-1)
	tick := minInt(int(l.Count), span-1)
	interpolateFrame := func(start, end int) int {
		return clampInt(int64(start) + (int64(end)-int64(start))*int64(tick)/int64(span))
	}
	index := tick / maxInt(1, param(l, 3))
	if param(l, 9) > 0 {
		index %= param(l, 9)
	}
	if index/columns >= rows {
		return
	}
	src := Rect{(index % columns) * w, (index / columns) * h, w, h}
	dst := Rect{interpolateFrame(param(l, 6), param(l, 4)), interpolateFrame(param(l, 7), param(l, 5)), w, h}
	mode := param(l, 8)
	if mode == 2 {
		percent := interpolateFrame(param(l, 11), param(l, 10))
		if percent != 100 {
			translucentPicture(out, texture, src, dst, percent)
		} else if texture.HasMask {
			normalPicture(out, texture, src, dst, true)
		}
	} else {
		normalPicture(out, texture, src, dst, mode != 0)
	}
}

// newFaceCycle reseeds effect 98's mouth-cycle timer.
func newFaceCycle(l *Layer) {
	speaking := param(l, 6)&1 != 0
	average := int64(maxInt(0, param(l, 10)))
	if !speaking {
		average = int64(maxInt(0, param(l, 8)))
	}
	variation := int64(maxInt(0, param(l, 9)))
	if speaking {
		variation = int64(maxInt(0, param(l, 11)))
	}
	span := max64(1, 2*variation*average/100)
	sample := int64(randomNext(&l.EffectState.Seed)&0x7fff) % span
	setParam(l, 13, 0)
	setParam(l, 14, maxInt(1, clampInt(average+sample-span/2)))
}

// advanceFace ticks effect 98's mouth animation.
func advanceFace(l *Layer) {
	l.Count = 0
	tick := int64(param(l, 13)) + 1
	frame := tick - int64(param(l, 14))
	if frame < 0 {
		setParam(l, 13, int(tick))
		return
	}
	count := int64(maxInt(1, param(l, 3)))
	speed := int64(maxInt(1, param(l, 7)))
	length := count * speed
	if param(l, 5) != 0 {
		length = (count*2 - 2) * speed
	}
	shortCycle := param(l, 12) != 0 && frame == (count-1)*speed &&
		int((randomNext(&l.EffectState.Seed)&0x7fff)%100) < param(l, 12)
	var skip int64
	if shortCycle && param(l, 5) != 0 {
		skip = speed * 2
	}
	if (shortCycle && param(l, 5) == 0) || frame+skip >= length || tick+skip >= math.MaxInt32 {
		newFaceCycle(l)
	} else {
		setParam(l, 13, int(tick+skip))
	}
}

// faceAnimation is effect 98: draws one mouth cell from a grid.
func faceAnimation(out *Surface, layers *[32]Layer, slot uint, speaking bool) {
	layer := &layers[slot]
	phase := int64(param(layer, 13)) - int64(param(layer, 14))
	mode := param(layer, 6)
	if phase < 0 || (mode&1 != 0 && !speaking) {
		return
	}
	buffer := param(layer, 4)
	index := slot
	if buffer != -1 {
		index = uint(buffer)
	}
	if index >= uint(len(layers)) || layers[index].Texture == nil {
		return
	}
	source := &layers[index]
	w, h, count := param(layer, 1), param(layer, 2), maxInt(1, param(layer, 3))
	if w <= 0 || h <= 0 {
		return
	}
	frame := phase / int64(maxInt(1, param(layer, 7)))
	if param(layer, 5) != 0 && frame >= int64(count) {
		frame = 2*int64(count) - 1 - frame
	}
	x := max64(0, frame) * int64(w)
	if x >= int64(source.Texture.CanvasWidth) {
		return
	}
	dst := destination(source)
	normalPicture(out, source.Texture, Rect{int(x), 0, w, h}, Rect{dst.X, dst.Y, w, h}, mode&2 != 0)
}

// scaledSprite samples a source rectangle into a destination rectangle with
// 16.16 fixed-point coordinates.
func scaledSprite(out *Surface, texture *Texture, src, dst Rect, percent int) {
	if dst.Width < 1 || dst.Height < 1 || percent < 1 {
		return
	}
	const unit = int64(65536)
	left, top := maxInt(0, dst.X), maxInt(0, dst.Y)
	right := int(min64(int64(out.Width), int64(dst.X)+int64(dst.Width)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(dst.Height)))
	if left >= right || top >= bottom {
		return
	}
	scaleX := int64(src.Width) * unit / int64(dst.Width)
	scaleY := int64(src.Height) * unit / int64(dst.Height)
	sourceX := int64(src.X)*unit + (int64(left)-int64(dst.X))*int64(src.Width)*unit/int64(dst.Width)
	sourceY := int64(src.Y)*unit + (int64(top)-int64(dst.Y))*int64(src.Height)*unit/int64(dst.Height)
	weight := minInt(100, percent) * 256 / 100
	key := texel(texture, 0, 0)
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			sample := texel(texture, int((sourceX+int64(x-left)*scaleX)/unit),
				int((sourceY+int64(y-top)*scaleY)/unit))
			if texture.HasMask {
				if sample[3] == 0 {
					continue
				}
			} else if sample == key {
				continue
			}
			alpha := weight
			if texture.HasMask {
				alpha = sample[3] * weight / 256
			}
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				if alpha >= 255 {
					out.RGB[at+c] = byte(sample[c])
				} else {
					out.RGB[at+c] = byte(((sample[c] * alpha) >> 8) + ((int(out.RGB[at+c]) * (255 - alpha)) >> 8))
				}
			}
		}
	}
}

// sentence is effect 133: typewriter text-grid reveal with per-cell effects.
func sentence(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	w, h := param(l, 1), param(l, 2)
	if w < 1 || h < 1 {
		return
	}
	columns, rows := texture.CanvasWidth/w, texture.CanvasHeight/h
	if columns == 0 || rows == 0 {
		return
	}
	cells := columns * rows
	steps := clampIntRange(param(l, 5), 1, math.MaxInt32/cells)
	total := clampIntRange(interpolate(l, 0, cells*steps, param(l, 6), param(l, 7)), 0, cells*steps)
	vertical := param(l, 3) != 0
	count := total / steps
	perLine := columns
	if vertical {
		perLine = rows
	}
	complete := count / perLine
	partial := count % perLine
	dst := destination(l)
	at := func(source Rect) Rect {
		return Rect{clampInt(int64(dst.X) + int64(source.X)), clampInt(int64(dst.Y) + int64(source.Y)),
			source.Width, source.Height}
	}
	put := func(source Rect) { normalPicture(out, texture, source, at(source), true) }
	if vertical {
		if complete != 0 {
			put(Rect{(columns - complete) * w, 0, complete * w, rows * h})
		}
		if partial != 0 {
			put(Rect{(columns - complete - 1) * w, 0, w, partial * h})
		}
	} else {
		if complete != 0 {
			put(Rect{0, 0, columns * w, complete * h})
		}
		if partial != 0 {
			put(Rect{0, complete * h, partial * w, h})
		}
	}
	progress := int(int64(total%steps) * 100 / int64(steps))
	if progress == 0 {
		return
	}
	cell := Rect{partial * w, complete * h, w, h}
	if vertical {
		cell = Rect{(columns - complete - 1) * w, partial * h, w, h}
	}
	switch param(l, 4) {
	case 0:
		put(cell)
	case 1:
		translucentPicture(out, texture, cell, at(cell), progress)
	case 2, 3, 5, 6:
		effectType := param(l, 4)
		scale := progress
		if effectType >= 5 {
			scale = 200 - progress
		}
		dw, dh := w*scale/100, h*scale/100
		shape := Rect{cell.X + (w-dw)/2, cell.Y + (h-dh)/2, dw, dh}
		if effectType == 3 {
			put(shape)
		} else {
			percent := 100
			if effectType == 6 {
				percent = progress
			}
			scaledSprite(out, texture, cell, at(shape), percent)
		}
	case 4:
		if vertical {
			cell.Height = h * progress / 100
		} else {
			cell.Width = w * progress / 100
		}
		put(cell)
	}
}

// once is effect 75: draws during a script window and remembers it ran.
func once(out *Surface, l *Layer, background bool) {
	count := int64(l.Count)
	begin := int64(param(l, 1))
	if !l.EffectState.OnceDrawn || (count >= begin && count < begin+int64(param(l, 2))) {
		ordinary(out, l, background)
	}
	l.EffectState.OnceDrawn = true
}

// fullAnimation is effect 79: plays dwq/an/anNNN.dwq frames through the host
// animation texture provider.
func fullAnimation(out *Surface, l *Layer, animation AnimationTexture) {
	if animation == nil {
		return
	}
	number := param(l, 1)
	frame := minU32(l.Count, uint32(maxInt(1, int(duration(l)))-1)) / uint32(maxInt(1, param(l, 2)))
	if number < 0 || number > 999 || frame > 999 {
		return
	}
	padded := func(n uint32) string {
		text := strconv.Itoa(int(n) + 1000)
		return text[1:]
	}
	texture := animation("dwq/an/an" + padded(uint32(number)) + padded(frame) + ".dwq")
	if texture == nil {
		return
	}
	canvas := Rect{0, 0, texture.CanvasWidth, texture.CanvasHeight}
	paint(out, texture, canvas, canvas, 100, [3]int{}, false)
}

// blendAnimationFrames cross-blends two animation frames with mask weighting.
func blendAnimationFrames(out *Surface, first *Texture, aPos Point, second *Texture, bPos Point,
	dst Rect, firstPercent, secondPercent int) {
	firstWeight := (firstPercent*256 + 50) / 100
	secondWeight := (secondPercent*256 + 50) / 100
	mask := first.HasMask && second.HasMask
	right := int(min64(int64(out.Width), int64(dst.X)+int64(dst.Width)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(dst.Height)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		for x := maxInt(0, dst.X); x < right; x++ {
			a := texel(first, aPos.X+x-dst.X, aPos.Y+y-dst.Y)
			b := texel(second, bPos.X+x-dst.X, bPos.Y+y-dst.Y)
			wa, wb := firstWeight*64, secondWeight*64
			if mask && a[3] != 255 {
				wa = firstWeight * a[3] / 4
			}
			if mask && b[3] != 255 {
				wb = secondWeight * b[3] / 4
			}
			at := (y*out.Width + x) * 3
			remaining := 0
			if mask {
				remaining = maxInt(0, 16384-wa-wb)
			}
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte(minInt(255, ((a[c]*wa)>>14)+((b[c]*wb)>>14)+
					((int(out.RGB[at+c])*remaining)>>14)))
			}
		}
	}
}

// externalAnimation is effect 137: host-provided bg animation frames with an
// optional cross-fade from the previous frame.
func externalAnimation(out *Surface, l *Layer, background bool, animation AnimationTexture, off bool) {
	if animation == nil {
		return
	}
	image := func(frame int) *Texture { return animation("bg/bganime" + strconv.Itoa(frame)) }
	texture := image(animationFrame(l, off))
	if texture == nil || param(l, 7) != 0 {
		return
	}
	percent := interpolate(l, 0, 10000, 0, 0)
	at := func(start, end int) int { return clampInt(int64(start) + int64(end-start)*int64(percent)/10000) }
	src := Rect{0, 0, texture.CanvasWidth, texture.CanvasHeight}
	dst := Rect{at(l.From.X, l.To.X), at(l.From.Y, l.To.Y), src.Width, src.Height}
	transition := param(l, 5)
	if param(l, 13) != 0 && transition > 0 && l.Count < uint32(transition) {
		previous := image(param(l, 15))
		if previous != nil {
			remaining := 100 - int(int64(l.Count)*100/int64(transition))
			overlap := Rect{dst.X, dst.Y, minInt(previous.CanvasWidth, dst.Width),
				minInt(previous.CanvasHeight, dst.Height)}
			blendAnimationFrames(out, previous, Point{}, texture, Point{}, overlap, remaining, 100-remaining)
			return
		}
	}
	normalPicture(out, texture, src, dst, !background && !l.Opaque)
}

// turnNew is effect 140: a masked character rotated and scaled with optional
// bilinear filtering and add/subtract blending.
func turnNew(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	opacity := clampIntRange(interpolate(l, param(l, 12), param(l, 11), param(l, 17), param(l, 18)), 0, 100)
	if opacity == 0 {
		return
	}
	zx := maxInt(1, interpolate(l, clampInt(int64(param(l, 9))*100), clampInt(int64(param(l, 7))*100), param(l, 15), param(l, 16))/100)
	zy := maxInt(1, interpolate(l, clampInt(int64(param(l, 10))*100), clampInt(int64(param(l, 8))*100), param(l, 15), param(l, 16))/100)
	angle := interpolate(l, clampInt(int64(param(l, 4))*10), clampInt(int64(param(l, 3))*10), param(l, 13), param(l, 14))
	normalized := (angle%3600 + 3600) % 3600
	theta := float64(normalized) * (3.14159265358979323846 / 1800.0)
	cs := float64(float32(math.Cos(-theta)))
	sn := float64(float32(math.Sin(-theta)))
	var add [3]int
	for c := 0; c < 3; c++ {
		add[c] = interpolate(l, param(l, 24+c), param(l, 21+c), param(l, 19), param(l, 20))
	}
	dst := destination(l)
	cx := clampInt(int64(texture.CanvasWidth/2) + int64(param(l, 5)))
	cy := clampInt(int64(texture.CanvasHeight/2) + int64(param(l, 6)))
	screenX := float64(dst.X) + float64(cx)
	screenY := float64(dst.Y) + float64(cy)
	minX, maxX := screenX, screenX
	minY, maxY := screenY, screenY
	forwardCos := math.Cos(theta)
	forwardSin := math.Sin(theta)
	for _, yy := range [2]int{0, texture.CanvasHeight} {
		for _, xx := range [2]int{0, texture.CanvasWidth} {
			dx := (float64(xx) - float64(cx)) * float64(zx) / 100
			dy := (float64(yy) - float64(cy)) * float64(zy) / 100
			x := screenX + forwardCos*dx - forwardSin*dy
			y := screenY + forwardSin*dx + forwardCos*dy
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
	}
	left := int(clampF(minX-2, 0, float64(out.Width)))
	right := int(clampF(maxX+2, 0, float64(out.Width)))
	top := int(clampF(minY-2, 0, float64(out.Height)))
	bottom := int(clampF(maxY+2, 0, float64(out.Height)))
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			dx := float64(x) - screenX
			dy := float64(y) - screenY
			fx := float64(cx) + (cs*dx-sn*dy)*100/float64(zx) + 0.5
			fy := float64(cy) + (sn*dx+cs*dy)*100/float64(zy) + 0.5
			if fx < 0 || fy < 0 || fx >= float64(texture.CanvasWidth) || fy >= float64(texture.CanvasHeight) {
				continue
			}
			sx, sy := int(fx), int(fy)
			src := texel(texture, sx, sy)
			if param(l, 2) == 1 {
				ax0, ay0 := fx-float64(sx), fy-float64(sy)
				ax, ay := 0.5+ax0, 0.5+ay0
				if ax0 >= 0.5 {
					ax = 1.5 - ax0
				}
				if ay0 >= 0.5 {
					ay = 1.5 - ay0
				}
				directionX, directionY := -1.0, -1.0
				if ax0 >= 0.5 {
					directionX = 1
				}
				if ay0 >= 0.5 {
					directionY = 1
				}
				xx := fx + directionX*100.0/float64(zx)
				yy := fy + directionY*100.0/float64(zy)
				tx, ty := sx, sy
				if xx >= 0 && xx < float64(texture.CanvasWidth) {
					tx = int(xx)
				}
				if yy >= 0 && yy < float64(texture.CanvasHeight) {
					ty = int(yy)
				}
				s10 := texel(texture, tx, sy)
				s01 := texel(texture, sx, ty)
				s11 := texel(texture, tx, ty)
				w00 := int(ax * ay * 256)
				w10 := int((1 - ax) * ay * 256)
				w01 := int(ax * (1 - ay) * 256)
				w11 := int((1 - ax) * (1 - ay) * 256)
				for c := 0; c < 4; c++ {
					src[c] = (src[c]*w00 + s10[c]*w10 + s01[c]*w01 + s11[c]*w11) >> 8
				}
			}
			if src[3] == 0 {
				continue
			}
			alpha := 256 * src[3] * opacity / (100 * 255)
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				col := clampIntRange(src[c]+add[c], 0, 255)
				v := col
				switch param(l, 1) {
				case 0:
					if src[3] != 255 || opacity != 100 {
						v = (col*alpha + int(out.RGB[di+c])*(256-alpha)) >> 8
					}
				case 1:
					v = minInt(255, int(out.RGB[di+c])+((col*alpha)>>8))
				case 2:
					v = maxInt(0, int(out.RGB[di+c])-((col*alpha)>>8))
				}
				out.RGB[di+c] = byte(v)
			}
		}
	}
}

// turn is effect 64: affine rotate/scale of a character with fixed-point
// inverse mapping and optional key/add modes.
func turn(out *Surface, l *Layer) {
	if l.Texture == nil {
		return
	}
	texture := l.Texture
	dst := destination(l)
	if param(l, 25) == 2 || param(l, 25) == 3 {
		t := float32(interpolate(l, 0, 10000, param(l, 34), param(l, 35))) * 0.0001
		offset := func(axis int) int {
			a := float32(param(l, 26+axis))
			b := float32(param(l, 28+axis))
			c := float32(param(l, 30+axis))
			d := float32(param(l, 32+axis))
			return spline(t, a, b, c, d, param(l, 25) == 3)
		}
		dst.X = clampInt(int64(dst.X) + int64(offset(0)))
		dst.Y = clampInt(int64(dst.Y) + int64(offset(1)))
	}
	scale := maxInt(1, interpolate(l, clampInt(int64(param(l, 6))*10),
		clampInt(int64(param(l, 5))*10), param(l, 12), param(l, 13))/10)
	a := interpolate(l, clampInt(int64(param(l, 2))*10), clampInt(int64(param(l, 1))*10),
		param(l, 10), param(l, 11))
	normalized := (a%3600 + 3600) % 3600
	theta := float64(normalized) * (3.14159 / 1800.0)
	co := math.Cos(theta) / float64(scale) * 100
	si := math.Sin(theta) / float64(scale) * 100
	screenX := float64(out.Width/2) + float64(dst.X)
	screenY := float64(out.Height/2) + float64(dst.Y)
	originX := float64(texture.CanvasWidth/2) + float64(param(l, 3))
	originY := float64(texture.CanvasHeight/2) + float64(param(l, 4))
	opacity := clampIntRange(interpolate(l, param(l, 9), param(l, 8), param(l, 14), param(l, 15)), 0, 100)
	key := texel(texture, 0, 0)
	mode := param(l, 7)
	if mode == 2 && !texture.HasMask {
		mode = 1
	}
	if mode != 0 && mode != 1 && !texture.HasMask {
		return
	}
	var add [3]int
	for c := 0; c < 3; c++ {
		if param(l, 16) != 0 {
			add[c] = interpolate(l, param(l, 20+c), param(l, 17+c), param(l, 23), param(l, 24))
		}
	}
	fixed := func(v float64) int64 {
		v = clampF(v, -1000000000, 1000000000)
		whole := int64(v)
		if v < 0 {
			whole--
		}
		fraction := int64((v-float64(whole))*65536) & 65535
		return whole*65536 + fraction
	}
	x0 := fixed(co*-screenX - si*-screenY + originX + 0.5)
	y0 := fixed(si*-screenX + co*-screenY + originY + 0.5)
	xx := fixed(co)
	xy := fixed(-si)
	yx := fixed(si)
	yy := fixed(co)
	for y := 0; y < out.Height; y++ {
		for x := 0; x < out.Width; x++ {
			sx := (x0 + xx*int64(x) + xy*int64(y)) >> 16
			sy := (y0 + yx*int64(x) + yy*int64(y)) >> 16
			if sx < 0 || sy < 0 || sx >= int64(texture.CanvasWidth) || sy >= int64(texture.CanvasHeight) {
				continue
			}
			src := texel(texture, int(sx), int(sy))
			if mode == 1 && src[0] == key[0] && src[1] == key[1] && src[2] == key[2] {
				continue
			}
			if mode != 0 && mode != 1 && src[3] == 0 {
				continue
			}
			alpha := 255
			if mode == 0 || mode == 1 {
				alpha = 255
			} else {
				alpha = (src[3] * (256 * opacity / 100)) >> 8
			}
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				col := clampIntRange(src[c]+add[c], 0, 255)
				if alpha == 255 {
					out.RGB[di+c] = byte(col)
				} else {
					out.RGB[di+c] = byte(((col * alpha) >> 8) + ((int(out.RGB[di+c]) * (256 - alpha)) >> 8))
				}
			}
		}
	}
}

// charaBureTick advances effect 132's jitter interval.
func charaBureTick(l *Layer) {
	if param(l, 20) < param(l, 21) {
		setParam(l, 20, param(l, 20)+1)
		return
	}
	seed := &l.EffectState.Seed
	jitter := func(base, span int) int {
		divisor := max64(1, int64(base)*int64(span))
		sample := int64(randomNext(seed)&0x7fff) % divisor
		return clampInt((int64(base)*100 - sample) / 100)
	}
	setParam(l, 22, param(l, 24))
	setParam(l, 23, param(l, 25))
	setParam(l, 24, jitter(param(l, 1), param(l, 4)))
	setParam(l, 25, jitter(param(l, 2), param(l, 4)))
	setParam(l, 21, jitter(param(l, 3), param(l, 5)))
	if (randomNext(seed)&0x7fff)%100 < 50 {
		setParam(l, 24, -param(l, 24))
	}
	if (randomNext(seed)&0x7fff)%100 < 50 {
		setParam(l, 25, -param(l, 25))
	}
	setParam(l, 20, 0)
}

// charaBure is effect 132: the jittered character draw.
func charaBure(out *Surface, l *Layer, slot uint) {
	if l.Texture == nil {
		return
	}
	tick := uint32(maxInt(0, param(l, 20)))
	length, effectType, delay := param(l, 21), param(l, 6), param(l, 7)
	dx := interpolateAt(l, param(l, 22), param(l, 24), effectType, delay, tick, length)
	dy := interpolateAt(l, param(l, 23), param(l, 25), effectType, delay, tick, length)
	dst := destination(l)
	src := Rect{0, 0, l.Texture.CanvasWidth, l.Texture.CanvasHeight}
	normalPicture(out, l.Texture, src,
		Rect{clampInt(int64(dst.X) + int64(dx)), clampInt(int64(dst.Y) + int64(dy)), src.Width, src.Height},
		slot >= 4 && slot != 14 && !l.Opaque)
}

// charaGhost is effect 110: a vertical opacity ramp over the character.
func charaGhost(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	dst := destination(l)
	if texture.CanvasWidth <= 0 || texture.CanvasHeight <= 0 {
		return
	}
	up := interpolate(l, clampInt(int64(param(l, 1))*256), clampInt(int64(param(l, 2))*256),
		param(l, 5), param(l, 6)) / 100
	down := interpolate(l, clampInt(int64(param(l, 3))*256), clampInt(int64(param(l, 4))*256),
		param(l, 5), param(l, 6)) / 100
	right := int(min64(int64(out.Width), int64(dst.X)+int64(texture.CanvasWidth)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(texture.CanvasHeight)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		yy := int64(y) + max64(0, -int64(dst.Y))
		opacity := int(clampInt64(int64(up)+(int64(down)-int64(up))*yy/int64(texture.CanvasHeight), 0, 256))
		for x := maxInt(0, dst.X); x < right; x++ {
			src := texel(texture, x-dst.X, y-dst.Y)
			alpha := (src[3] * opacity) >> 8
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				if src[3] == 255 && opacity == 256 {
					out.RGB[at+c] = byte(src[c])
				} else {
					out.RGB[at+c] = byte(((src[c] * alpha) >> 8) + ((int(out.RGB[at+c]) * (256 - alpha)) >> 8))
				}
			}
		}
	}
}

// balanceCurve is the per-lightness response table of effect 120.
func balanceCurve(effectType, light int) int {
	switch effectType {
	case 1:
		return 255 - light
	case 2:
		if light < 128 {
			return 128 + light
		}
		return light
	case 3:
		return light
	case 4:
		return maxInt(0, (127-light)*2)
	case 5:
		return minInt(light, 255-light) * 2
	case 6:
		return maxInt(0, (light-128)*2)
	case 7:
		if light < 85 {
			return 255
		}
		return maxInt(0, (254-light)*3/2)
	case 8:
		if light >= 85 && light <= 170 {
			return 255
		}
		return minInt(light, 255-light)*3/2 + 127
	case 9:
		if light < 170 {
			return light * 3 / 2
		}
		return 255
	}
	return 255
}

// colorBalance is effect 120: per-lightness channel shifts with optional
// luminance preservation.
func colorBalance(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	var shift [3]int
	for c := 0; c < 3; c++ {
		shift[c] = interpolate(l, param(l, 4+c), param(l, 1+c), param(l, 8), param(l, 9))
	}
	var table [256][3]int
	weight := [3]float32{0.299, 0.587, 0.114}
	for i := 0; i < 256; i++ {
		var delta [3]float32
		for c := 0; c < 3; c++ {
			delta[c] = float32(int64(shift[c]) * int64(balanceCurve(param(l, 10+c), i)) / 256)
		}
		adjust := float32(0)
		if param(l, 13) != 0 {
			adjust = delta[0]*weight[0] + delta[1]*weight[1] + delta[2]*weight[2]
		}
		for c := 0; c < 3; c++ {
			table[i][c] = int(clampF(float64(delta[c]-adjust/weight[c]*0.33333), -255, 255))
		}
	}
	characterPixels(out, l, func(dst, src []byte) {
		a := int(src[3])
		if a == 0 {
			return
		}
		light := (77*int(src[0]) + 150*int(src[1]) + 29*int(src[2])) >> 8
		for c := 0; c < 3; c++ {
			shade := clampIntRange(int(src[c])+table[light][c], 0, 255)
			dst[c] = byte((shade*a + int(dst[c])*(256-a)) >> 8)
		}
	})
}

// psychedelic is effect 130: a per-channel multiply/add colour cycle.
func psychedelic(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	var multiply, add [3]int
	for c := 0; c < 3; c++ {
		multiply[c] = fixedPercent(l, param(l, 6+c), param(l, 3+c), param(l, 1), param(l, 2)) & 65535
		add[c] = interpolate(l, param(l, 12+c), param(l, 9+c), param(l, 15), param(l, 16)) & 255
	}
	characterPixels(out, l, func(dst, src []byte) {
		a := int(src[3])
		if a == 0 {
			return
		}
		for c := 0; c < 3; c++ {
			shade := ((((int(src[c]) * multiply[c]) & 65535) >> 8) + add[c]) & 255
			if a == 255 {
				dst[c] = byte(shade)
			} else {
				dst[c] = byte((shade*(a+1) + int(dst[c])*(255-a)) >> 8)
			}
		}
	})
}

// metal is effect 112: a moving specular band over the character.
func metal(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	dst := destination(l)
	mode, size := param(l, 1), maxInt(0, param(l, 2))
	grad := clampInt(int64(param(l, 3)) * int64(size) / 100)
	span := size
	switch mode {
	case 0:
		span += texture.CanvasHeight
	case 1:
		span += texture.CanvasWidth
	default:
		span += texture.CanvasWidth + texture.CanvasHeight
	}
	span = clampInt(int64(span))
	start := interpolate(l, 0, span, param(l, 4), param(l, 5))
	right := int(min64(int64(out.Width), int64(dst.X)+int64(texture.CanvasWidth)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(texture.CanvasHeight)))
	top := maxInt(0, dst.Y)
	for y := top; y < bottom; y++ {
		for x := maxInt(0, dst.X); x < right; x++ {
			sx := clampInt(int64(x) - int64(dst.X))
			sy := clampInt(int64(y) - int64(dst.Y))
			src := texel(texture, sx, sy)
			if src[3] == 0 {
				continue
			}
			var k int64
			switch mode {
			case 0:
				k = int64(sy) + int64(size) - int64(start)
			case 1:
				k = int64(sx) + int64(size) - int64(start)
			default:
				index := int64(x)
				if mode == 2 {
					index += int64(out.Height) - int64(y-top)
				} else {
					index += int64(y - top)
				}
				k = index - (int64(start) - int64(size) + int64(dst.X) + int64(dst.Y))
			}
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				var amount int64
				if k >= 0 && k < int64(size) {
					amount = int64(param(l, 6+c))
					if grad > 0 && k < int64(grad) {
						amount = amount * k / int64(grad)
					} else if grad > 0 && k >= int64(size-grad) {
						amount = int64(param(l, 6+c)) * (int64(size) - k) / int64(grad)
					}
					amount = clampInt64(amount, 0, 255)
				}
				col := clampIntRange(src[c]+int(amount), 0, 255)
				if src[3] == 255 {
					out.RGB[di+c] = byte(col)
				} else {
					out.RGB[di+c] = byte(((col * src[3]) >> 8) + ((int(out.RGB[di+c]) * (256 - src[3])) >> 8))
				}
			}
		}
	}
}

// charaMosaic is effect 139: mosaic sampling inside a script window.
func charaMosaic(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	texture := l.Texture
	dst := destination(l)
	w, h := int64(out.Width), int64(out.Height)
	var sx, sy int64
	if param(l, 3) == 1 {
		sx = int64(texture.CanvasWidth/2) + int64(param(l, 4))
		sy = int64(texture.CanvasHeight/2) + int64(param(l, 5))
	}
	sw, sh := int64(texture.CanvasWidth), int64(texture.CanvasHeight)
	if param(l, 3) == 1 {
		sw, sh = int64(param(l, 6)), int64(param(l, 7))
	}
	var tx, ty int64
	if param(l, 8) == 1 {
		tx, ty = int64(param(l, 9)), int64(param(l, 10))
	}
	tw, th := w, h
	if param(l, 8) == 1 {
		tw, th = int64(param(l, 11)), int64(param(l, 12))
	}
	left := max64(0, max64(int64(dst.X), max64(int64(dst.X)+sx, tx)))
	top := max64(0, max64(int64(dst.Y), max64(int64(dst.Y)+sy, ty)))
	right := min64(w, min64(int64(dst.X)+int64(texture.CanvasWidth), min64(int64(dst.X)+sx+sw, tx+tw)))
	bottom := min64(h, min64(int64(dst.Y)+int64(texture.CanvasHeight), min64(int64(dst.Y)+sy+sh, ty+th)))
	dr := min64(w, int64(dst.X)+int64(texture.CanvasWidth))
	db := min64(h, int64(dst.Y)+int64(texture.CanvasHeight))
	for y := maxInt(0, dst.Y); y < int(db); y++ {
		for x := maxInt(0, dst.X); x < int(dr); x++ {
			if int64(x) >= left && int64(x) < right && int64(y) >= top && int64(y) < bottom {
				continue
			}
			src := texel(texture, clampInt(int64(x)-int64(dst.X)), clampInt(int64(y)-int64(dst.Y)))
			a := src[3]
			if a == 0 {
				continue
			}
			di := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				if a == 255 {
					out.RGB[di+c] = byte(src[c])
				} else {
					out.RGB[di+c] = byte(((src[c] * a) >> 8) + ((int(out.RGB[di+c]) * (256 - a)) >> 8))
				}
			}
		}
	}
	if left >= right || top >= bottom {
		return
	}
	bw, bh := maxInt(1, param(l, 1)), maxInt(1, param(l, 2))
	seed := l.EffectState.Seed ^ (l.Count * 0x9e3779b9)
	for y := top; y < bottom; {
		sizeY := int(min64(int64(bh), bottom-y))
		for x := left; x < right; {
			sizeX := int(min64(int64(bw), right-x))
			rx := int(randomNext(&seed) % uint32(sizeX))
			ry := int(randomNext(&seed) % uint32(sizeY))
			sample := texel(texture, clampInt(x+int64(rx)-int64(dst.X)), clampInt(y+int64(ry)-int64(dst.Y)))
			if sample[3] == 0 && param(l, 13) == 1 {
				attempts := int64(sizeX) * int64(sizeY)
				for i := int64(0); i < attempts && sample[3] == 0; i++ {
					rx = int(randomNext(&seed) % uint32(sizeX))
					ry = int(randomNext(&seed) % uint32(sizeY))
					sample = texel(texture, clampInt(x+int64(rx)-int64(dst.X)), clampInt(y+int64(ry)-int64(dst.Y)))
				}
				for i := int64(0); i < attempts; i++ {
					rx++
					if rx >= sizeX {
						rx = 0
						ry = (ry + 1) % sizeY
					}
					sample = texel(texture, clampInt(x+int64(rx)-int64(dst.X)), clampInt(y+int64(ry)-int64(dst.Y)))
					if sample[3] != 0 {
						break
					}
				}
			}
			if sample[3] != 0 {
				for yy := 0; yy < sizeY; yy++ {
					for xx := 0; xx < sizeX; xx++ {
						di := ((int(y)+yy)*out.Width + int(x) + xx) * 3
						original := texel(texture, clampInt(x+int64(xx)-int64(dst.X)), clampInt(y+int64(yy)-int64(dst.Y)))
						percent := param(l, 15)
						if param(l, 14) == 0 {
							if sample[3] == 255 {
								percent = 100
							} else {
								percent = sample[3] * 100 / 255
							}
						}
						alpha := clampIntRange(percent, 0, 100) * 256 / 100
						for c := 0; c < 3; c++ {
							var v int
							if param(l, 13) == 0 {
								if original[3] == 255 {
									v = sample[c]
								} else {
									v = (sample[c]*original[3] + int(out.RGB[di+c])*(255-original[3])) >> 8
								}
							} else {
								v = (sample[c]*alpha + int(out.RGB[di+c])*(256-alpha)) >> 8
							}
							if param(l, 13) != 0 || original[3] != 0 {
								out.RGB[di+c] = byte(v)
							}
						}
					}
				}
			}
			x += int64(sizeX)
		}
		y += int64(sizeY)
	}
}

// rainbow is effect 96: a scrolling rainbow tint through the texture mask.
func rainbow(out *Surface, l *Layer) {
	if l.Texture == nil || !l.Texture.HasMask {
		return
	}
	colors := [7][3]int{{255, 0, 0}, {255, 255, 0}, {0, 255, 0}, {0, 255, 255},
		{0, 0, 255}, {255, 0, 255}, {255, 0, 0}}
	weight := clampIntRange(fixedPercent(l, param(l, 2), param(l, 1), param(l, 3), param(l, 4)), 0, 256)
	h := out.Height
	segment := (h + 5) / 6
	texture := l.Texture
	dst := destination(l)
	bottom := int(min64(int64(h), int64(dst.Y)+int64(texture.CanvasHeight)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		phase := (y + h - (l.EffectState.OffsetY % h)) % h
		index := phase / segment
		if index > 5 {
			index = 5
		}
		var tint [3]int
		for c := 0; c < 3; c++ {
			tint[c] = (colors[index][c] + (colors[index+1][c]-colors[index][c])*(phase%segment)/segment) * weight >> 8
		}
		w := texture.CanvasWidth
		picturePixels(out, texture, Rect{0, y - dst.Y, w, 1}, Rect{dst.X, y, w, 1}, func(pixel, sample []byte) {
			a := int(sample[3])
			if a == 0 {
				return
			}
			for c := 0; c < 3; c++ {
				shade := tint[c] + ((int(sample[c]) * (256 - weight)) >> 8)
				if a == 255 {
					pixel[c] = byte(shade)
				} else {
					pixel[c] = byte(((shade * a) >> 8) + ((int(pixel[c]) * (256 - a)) >> 8))
				}
			}
		})
	}
}

// maskAppear is effect 123: reveal a character through another layer's mask.
func maskAppear(out *Surface, layers *[32]Layer, slot uint) {
	l := &layers[slot]
	if l.Texture == nil || !l.Texture.HasMask || param(l, 1) < 0 || param(l, 1) >= len(layers) {
		return
	}
	maskLayer := &layers[param(l, 1)]
	if maskLayer.Texture == nil {
		return
	}
	texture, mask := l.Texture, maskLayer.Texture
	if mask.CanvasWidth < out.Width || mask.CanvasHeight < out.Height {
		return
	}
	progress := interpolate(l, param(l, 7), param(l, 6), param(l, 3), param(l, 4))
	multi := int64(clampIntRange(param(l, 2), 0, 127))
	minus := 256 * multi
	wide := 256 + minus
	position := clampInt64(int64(progress)*wide/100, 0, wide) - minus
	dst := destination(l)
	right := int(min64(int64(out.Width), int64(dst.X)+int64(texture.CanvasWidth)))
	bottom := int(min64(int64(out.Height), int64(dst.Y)+int64(texture.CanvasHeight)))
	for y := maxInt(0, dst.Y); y < bottom; y++ {
		for x := maxInt(0, dst.X); x < right; x++ {
			src := texel(texture, x-dst.X, y-dst.Y)
			m := texel(mask, x, y)
			if src[3] == 0 {
				continue
			}
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				ch := m[c]
				if param(l, 5) != 0 {
					ch = 255 - m[c]
				}
				weight := clampInt64(int64(ch)*multi+position, 0, 255)
				a := int((weight * int64(src[3])) >> 8)
				out.RGB[at+c] = byte((src[c]*a + int(out.RGB[at+c])*(256-a)) >> 8)
			}
		}
	}
}

// zoomIn is effects 37/122: crop-and-zoom around a script rectangle.
func zoomIn(out *Surface, l *Layer, clipped bool) {
	if l.Texture == nil {
		return
	}
	t := l.Texture
	w, h := out.Width, out.Height
	if t.CanvasWidth < w || t.CanvasHeight < h ||
		(!clipped && (t.CanvasWidth != w || t.CanvasHeight != h)) {
		return
	}
	percent := interpolate(l, clampInt(int64(param(l, 8))*100), clampInt(int64(param(l, 7))*100),
		param(l, 5), param(l, 6))
	crop := func(delta int64, base int) int {
		return clampInt(int64(base) + (delta*int64(percent)+5000)/10000)
	}
	x0 := maxInt(0, crop(int64(param(l, 1)), 0))
	y0 := maxInt(0, crop(int64(param(l, 2)), 0))
	x1 := minInt(w, crop(int64(param(l, 1))+int64(param(l, 3))-1-int64(w), w))
	y1 := minInt(h, crop(int64(param(l, 2))+int64(param(l, 4))-1-int64(h), h))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	dx := int64(x1-x0) * 65536 / int64(w)
	dy := int64(y1-y0) * 65536 / int64(h)
	cx, cy, vx, vy, square := 0, 0, 1, 0, 0
	if clipped {
		position := interpolate(l, 0, 10000, param(l, 18), param(l, 19))
		vector := func(end, start int) int {
			return clampInt(int64(param(l, start)) + (int64(param(l, end))-int64(param(l, start)))*int64(position)/10000)
		}
		cx, cy = vector(9, 14), vector(10, 15)
		vx, vy = vector(11, 16), vector(12, 17)
		square = param(l, 13)
		if vx == 0 && vy == 0 {
			vx = 1
		}
		if square != 0 && (vx == 0 || vy == 0) {
			return
		}
		if square == 1 {
			cx, cy, vx, vy = param(l, 9), param(l, 10), param(l, 11), param(l, 12)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if clipped && !clipVisible(x, y, cx, cy, vx, vy, square != 0) {
				continue
			}
			src := texel(t, x0+int((int64(x)*dx)>>16), y0+int((int64(y)*dy)>>16))
			at := (y*out.Width + x) * 3
			for c := 0; c < 3; c++ {
				out.RGB[at+c] = byte(src[c])
			}
		}
	}
	if clipped && param(l, 20) > 0 {
		var color [3]int
		for i := 0; i < 3; i++ {
			color[i] = interpolate(l, param(l, 28+i), param(l, 22+i), param(l, 31), param(l, 32))
		}
		zoomOutline(out, cx, cy, vx, vy, square != 0, param(l, 20), color,
			interpolate(l, param(l, 25), param(l, 21), param(l, 26), param(l, 27)))
	}
}

// clipVisible is the shared half-plane/square test of effects 136 and 122.
func clipVisible(x, y, cx, cy, vx, vy int, square bool) bool {
	if square {
		endX := int64(cx) + int64(vx)
		endY := int64(cy) + int64(vy)
		if vy > 0 {
			endY--
		} else {
			endY++
		}
		return int64(x) >= min64(int64(cx), endX) && int64(x) < max64(int64(cx), endX) &&
			int64(y) >= min64(int64(cy), endY) && int64(y) <= max64(int64(cy), endY)
	}
	if vy == 0 {
		if vx > 0 {
			return y >= cy
		}
		return y <= cy
	}
	if vx == 0 {
		if vy < 0 {
			return x >= cx
		}
		return x <= cx
	}
	f := float32(vx) / float32(vy)
	adjust := float32(0)
	if vy >= 0 {
		adjust = -1
	}
	raw := float64(float32(int64(y)-int64(cy))*f + adjust + 0.5)
	limit := int64(cx) + int64(clampF(raw, -1e9, 1e9))
	if vy < 0 {
		return int64(x) >= limit
	}
	return int64(x) <= limit
}

// zoomOutline draws the crosshair outline used by effect 122.
func zoomOutline(out *Surface, cx, cy, vx, vy int, square bool, lineSize int, color [3]int, percent int) {
	lineSize = clampIntRange(lineSize, 0, maxInt(out.Width, out.Height)*2)
	if lineSize == 0 {
		return
	}
	if !square {
		if absInt(vx) > absInt(vy) {
			f := float32(vy) / float32(vx)
			x0 := float32(-lineSize)
			x1 := float32(out.Width) + float32(lineSize)
			y0 := (float32(cx) + float32(lineSize)) * -f
			y0 += float32(cy)
			y1 := f * (float32(out.Width) + float32(lineSize) - float32(cx))
			y1 += float32(cy)
			for i := 0; i < lineSize; i++ {
				offset := float32(i) - float32(lineSize/2)
				line(out, x0, y0+offset, x1, y1+offset, color, percent)
			}
		} else {
			f := float32(vx) / float32(vy)
			y0 := float32(-lineSize)
			y1 := float32(out.Height) + float32(lineSize)
			x0 := (float32(cy) + float32(lineSize)) * -f
			x0 += float32(cx)
			x1 := f * (float32(out.Height) + float32(lineSize) - float32(cy))
			x1 += float32(cx)
			for i := 0; i < lineSize; i++ {
				offset := float32(i) - float32(lineSize/2)
				line(out, x0+offset, y0, x1+offset, y1, color, percent)
			}
		}
		return
	}
	x0 := min64(int64(cx), int64(cx)+int64(vx))
	x1 := max64(int64(cx), int64(cx)+int64(vx))
	y0 := min64(int64(cy), int64(cy)+int64(vy))
	y1 := max64(int64(cy), int64(cy)+int64(vy))
	left := clampInt(x0 - int64(lineSize/2))
	top := clampInt(y0 - int64(lineSize/2))
	span := clampInt(x1 - x0 + int64(lineSize))
	box(out, left, top, span, lineSize, color, percent)
	lower := maxInt(clampInt(y1-int64(lineSize/2)), clampInt(int64(top)+int64(lineSize)))
	lowerHeight := clampInt(max64(0, y1-int64(lineSize/2)+int64(lineSize)-int64(lower)))
	box(out, left, lower, span, lowerHeight, color, percent)
	gap := clampInt(int64(lower) - int64(top) - int64(lineSize))
	if gap > 0 {
		box(out, left, clampInt(int64(top)+int64(lineSize)), lineSize, gap, color, percent)
		right := clampInt(x1 - int64(lineSize/2))
		rightWidth := lineSize
		if int64(right) < int64(left)+int64(rightWidth) {
			rightWidth -= span
			right = clampInt(int64(left) + int64(span))
		}
		if rightWidth > 0 {
			box(out, right, clampInt(int64(top)+int64(lineSize)), rightWidth, gap, color, percent)
		}
	}
}
