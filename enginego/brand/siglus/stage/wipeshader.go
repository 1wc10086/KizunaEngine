// SPDX-License-Identifier: MPL-2.0

package stage

import "math"

// Shader wipe families (Rust wipe.wgsl affected_color kinds that need the
// FX transition shader on the DrawList path). Wipe options are already
// stored generically on WipeConfig (Options/OptionCount, filled by the
// session from the wipe argument list for every type), so no per-type
// storage is needed here.
func wipeShaderFamily(t int32) bool {
	switch t {
	case 50, 200, 210, 211, 212, 213, 214, 215, 220, 221, 230, 231, 240, 241, 242, 243, 300, 301:
		return true
	}
	return false
}

// fxParams packs the wipe options for DrawOp.FxParams (option(i) indexing
// as in wipe.wgsl). Types 242/243 overwrite slot 15 with the per-wipe
// random seed, mirroring Rust wipe_uniform (the explosion center derives
// from that seed, not from a script option).
func (w *wipeState) fxParams() [16]float64 {
	var p [16]float64
	for i := 0; i < 16; i++ {
		if i < w.OptionCount && i < len(w.Options) {
			p[i] = float64(w.Options[i])
		}
	}
	if w.Type == 242 || w.Type == 243 {
		p[15] = float64(w.seedOrDefault())
	}
	return p
}

func (w *wipeState) optF(i int, fallback int32) float64 {
	return float64(w.option(i, fallback))
}

// --- CPU composite for the bitmap/Compose path ---
//
// The FRONT (current) and NEXT (old) buffers hold their complete scenes,
// including the under layer, in opaque BGRA. The formulas below port
// wipe.wgsl's affected_color; alpha_over between the two opaque scenes stands
// in for Rust's alpha_over(under, ...) because under is already baked
// into both buffers (the separable under texture does not exist here).
// Sampling is nearest-texel with clamp-to-edge instead of bilinear
// sample_or_zero for the same reason. Runs only during an active wipe
// on the bitmap path; steady state pays nothing.

type wipeRGBA struct{ r, g, b, a float64 }

type wipeScene struct {
	buf  []byte
	w, h int
}

func (s wipeScene) at(x, y int) wipeRGBA {
	x = min(max(x, 0), s.w-1)
	y = min(max(y, 0), s.h-1)
	i := (y*s.w + x) * 4
	if i < 0 || i+3 >= len(s.buf) {
		return wipeRGBA{a: 1}
	}
	return wipeRGBA{
		r: float64(s.buf[i+2]) / 255,
		g: float64(s.buf[i+1]) / 255,
		b: float64(s.buf[i]) / 255,
		a: float64(s.buf[i+3]) / 255,
	}
}

// sampleUV samples at normalized uv (clamped), nearest texel.
func (s wipeScene) sampleUV(u, v float64) wipeRGBA {
	x := int(clampF64(u, 0, 1) * float64(s.w))
	y := int(clampF64(v, 0, 1) * float64(s.h))
	return s.at(min(x, s.w-1), min(y, s.h-1))
}

// sampleUVLinear samples at normalized uv (clamped) with bilinear filtering,
// matching the GPU render-target sampler (Linear, ClampToEdge) the page wipe
// samples through. Texel centers sit at (i+0.5)/size.
func (s wipeScene) sampleUVLinear(u, v float64) wipeRGBA {
	if s.w <= 0 || s.h <= 0 {
		return wipeRGBA{}
	}
	fx := clampF64(u, 0, 1)*float64(s.w) - 0.5
	fy := clampF64(v, 0, 1)*float64(s.h) - 0.5
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	tx, ty := fx-float64(x0), fy-float64(y0)
	c00, c10 := s.at(x0, y0), s.at(x0+1, y0)
	c01, c11 := s.at(x0, y0+1), s.at(x0+1, y0+1)
	lerp := func(a, b float64) float64 {
		return a + (b-a)*tx
	}
	top := wipeRGBA{
		r: lerp(c00.r, c10.r),
		g: lerp(c00.g, c10.g),
		b: lerp(c00.b, c10.b),
		a: lerp(c00.a, c10.a),
	}
	bot := wipeRGBA{
		r: lerp(c01.r, c11.r),
		g: lerp(c01.g, c11.g),
		b: lerp(c01.b, c11.b),
		a: lerp(c01.a, c11.a),
	}
	return wipeRGBA{
		r: top.r + (bot.r-top.r)*ty,
		g: top.g + (bot.g-top.g)*ty,
		b: top.b + (bot.b-top.b)*ty,
		a: top.a + (bot.a-top.a)*ty,
	}
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func wipeAlphaOver(dst, src wipeRGBA) wipeRGBA {
	outA := src.a + dst.a*(1-src.a)
	if outA <= 1e-6 {
		return wipeRGBA{}
	}
	return wipeRGBA{
		r: (src.r*src.a + dst.r*dst.a*(1-src.a)) / outA,
		g: (src.g*src.a + dst.g*dst.a*(1-src.a)) / outA,
		b: (src.b*src.a + dst.b*dst.a*(1-src.a)) / outA,
		a: outA,
	}
}

func wipeMix(a, b wipeRGBA, t float64) wipeRGBA {
	return wipeRGBA{
		r: a.r + (b.r-a.r)*t,
		g: a.g + (b.g-a.g)*t,
		b: a.b + (b.b-a.b)*t,
		a: a.a + (b.a-a.a)*t,
	}
}

// rectSample is wipe.wgsl rect_sample: outside the rect is transparent.
func (s wipeScene) rectSample(u, v float64, rect [4]float64, alpha float64) wipeRGBA {
	lx := (u - rect[0]) / max(rect[2], 1e-6)
	ly := (v - rect[1]) / max(rect[3], 1e-6)
	if lx < 0 || lx > 1 || ly < 0 || ly > 1 {
		return wipeRGBA{}
	}
	c := s.sampleUV(lx, ly)
	c.a *= alpha
	return c
}

// uvBoxSample is wipe.wgsl sample_uv_box (clamped sampling).
func (s wipeScene) uvBoxSample(u, v float64, box [4]float64, alpha float64) wipeRGBA {
	c := s.sampleUV(box[0]+u*box[2], box[1]+v*box[3])
	c.a *= alpha
	return c
}

// sampleMosaic is wipe.wgsl sample_mosaic at pixel (x,y).
func (s wipeScene) sampleMosaic(x, y int, size float64) wipeRGBA {
	cell := max(size, 1)
	sx := int(math.Floor(math.Floor((float64(x)+0.5)/cell)*cell + cell*0.5))
	sy := int(math.Floor(math.Floor((float64(y)+0.5)/cell)*cell + cell*0.5))
	return s.at(sx, sy)
}

// sampleExplosion is wipe.wgsl explosion (16 taps toward center).
func (s wipeScene) sampleExplosion(u, v, cu, cv, power float64) wipeRGBA {
	var sum wipeRGBA
	dx := (cu - u) * power / 16
	dy := (cv - v) * power / 16
	for i := 0; i < 16; i++ {
		c := s.sampleUV(u+dx*float64(i), v+dy*float64(i))
		sum.r += c.r
		sum.g += c.g
		sum.b += c.b
		sum.a += c.a
	}
	return wipeRGBA{sum.r / 16, sum.g / 16, sum.b / 16, sum.a / 16}
}

// wipeMoveRect is wipe.wgsl move_rect.
func wipeMoveRect(direction, mode int, p float64, incoming bool) [4]float64 {
	if mode == 0 {
		return [4]float64{0, 0, 1, 1}
	}
	if mode == 1 {
		var start, end [2]float64
		if incoming {
			switch direction {
			case 0:
				start[1] = -1
			case 1:
				start[1] = 1
			case 2:
				start[0] = -1
			default:
				start[0] = 1
			}
		} else {
			switch direction {
			case 0:
				end[1] = 1
			case 1:
				end[1] = -1
			case 2:
				end[0] = 1
			default:
				end[0] = -1
			}
		}
		return [4]float64{start[0] + (end[0]-start[0])*p, start[1] + (end[1]-start[1])*p, 1, 1}
	}
	scale := p
	if !incoming {
		scale = 1 - p
	}
	scale = max(scale, 1e-6)
	rect := [4]float64{0, 0, 1, 1}
	if direction <= 1 {
		rect[3] = scale
		if direction == 1 {
			rect[1] = 1 - scale
		}
	} else {
		rect[2] = scale
		if direction == 3 {
			rect[0] = 1 - scale
		}
	}
	return rect
}

// wipeScaleRect is wipe.wgsl scale_rect (W,H are the logical screen size
// for mode 11 anchors).
func (w *wipeState) wipeScaleRect(mode int, sv, lw, lh float64) [4]float64 {
	s := max(sv, 1e-6)
	ax, ay := 0.5, 0.5
	sx, sy := s, s
	switch mode {
	case 1:
		ax, ay = 0, 0
	case 2:
		ax, ay = 1, 0
	case 3:
		ax, ay = 0, 1
	case 4:
		ax, ay = 1, 1
	case 5:
		sx = 1
	case 6:
		sy = 1
	case 7:
		ax, ay, sx = 0, 0, 1
	case 8:
		ax, ay, sx = 0, 1, 1
	case 9:
		ax, ay, sy = 0, 0, 1
	case 10:
		ax, ay, sy = 1, 0, 1
	case 11:
		ax = w.optF(2, 0) / max(lw, 1)
		ay = w.optF(3, 0) / max(lh, 1)
	}
	return [4]float64{ax * (1 - sx), ay * (1 - sy), sx, sy}
}

// wipeScaleUV is wipe.wgsl scale_uv.
func (w *wipeState) wipeScaleUV(mode int, rate, lw, lh float64) [4]float64 {
	vrate := rate
	switch mode {
	case 0:
		return [4]float64{0.5 - 0.5*rate, 0.5 - 0.5*vrate, rate, vrate}
	case 1:
		return [4]float64{0, 0, rate, vrate}
	case 2:
		return [4]float64{1 - rate, 0, rate, vrate}
	case 3:
		return [4]float64{0, 1 - vrate, rate, vrate}
	case 4:
		return [4]float64{1 - rate, 1 - vrate, rate, vrate}
	case 5:
		vrate = 0.49 + (1-0.49)*clampF64(vrate, 0, 1)
		return [4]float64{0, 1 - vrate, 1, 2*vrate - 1}
	case 6:
		rate = 0.49 + (1-0.49)*clampF64(rate, 0, 1)
		return [4]float64{1 - rate, 0, 2*rate - 1, 1}
	case 7:
		return [4]float64{0, 0, 1, vrate}
	case 8:
		return [4]float64{0, 1 - vrate, 1, vrate}
	case 9:
		return [4]float64{0, 0, rate, 1}
	case 10:
		return [4]float64{1 - rate, 0, rate, 1}
	case 11:
		x := w.optF(2, 0) / max(lw, 1)
		y := w.optF(3, 0) / max(lh, 1)
		return [4]float64{x - x*rate, y - y*vrate, rate, vrate}
	}
	return [4]float64{0, 0, 1, 1}
}

// wipeRasterOffset is wipe.wgsl raster_offset.
func wipeRasterOffset(u, v float64, vertical bool, fraction, wave, power, p float64) (float64, float64) {
	axis := u
	if vertical {
		axis = v
	}
	phase := axis*max(fraction, 1)*2*math.Pi + p*wave*2*math.Pi
	amp := math.Sin(phase) * power
	if vertical {
		return 0, amp
	}
	return amp, 0
}

// wipeTriangular is wipe.wgsl triangular_parameter.
func wipeTriangular(kind int, reverse bool, p float64) float64 {
	var value float64
	switch {
	case kind == 0:
		value = 1 - p
	case kind == 10:
		value = p
	default:
		threshold := clampF64(float64(kind)/10, 1e-6, 0.999999)
		if p < threshold {
			value = p / threshold
		} else {
			value = (1 - p) / (1 - threshold)
		}
	}
	if reverse {
		value = 1 - value
	}
	return clampF64(value, 0, 1)
}

// wipeShaderComposite samples immutable FRONT and NEXT sources. The wipe
// belongs to the current projection, which may be EXCALL's local wipe.
func (wp *wipeState) wipeShaderComposite(dst, current, old []byte, w, h int) {
	kind := wp.Type
	p := clampF64(float64(wp.progress), 0, 1)
	front := wipeScene{buf: current, w: w, h: h}
	back := wipeScene{buf: old, w: w, h: h}
	lw, lh := float64(w), float64(h)
	opt := wp.optF
	for y := 0; y < h; y++ {
		v := (float64(y) + 0.5) / lh
		for x := 0; x < w; x++ {
			u := (float64(x) + 0.5) / lw
			cur := front.at(x, y)
			nxt := back.at(x, y)
			var out wipeRGBA
			switch kind {
			case 50:
				// wipe_shimi_source over the old scene.
				brightness := 0.299*cur.r + 0.587*cur.g + 0.114*cur.b
				reverse := int(opt(1, 0)) != 0
				hide := brightness > p
				if reverse {
					hide = brightness < 1-p
				}
				processed := cur
				if hide {
					processed.a = cur.a * max(float64(wp.maskFade())*p, 0)
				}
				out = wipeAlphaOver(nxt, processed)
			case 200:
				dir := int(opt(0, 0)) % 4
				cmode := int(opt(1, 0))
				nmode := int(opt(2, 0))
				c := front.rectSample(u, v, wipeMoveRect(dir, cmode, p, false), 1)
				n := back.rectSample(u, v, wipeMoveRect(dir, nmode, p, true), 1)
				if cmode == 0 {
					out = wipeAlphaOver(n, c)
				} else {
					out = wipeAlphaOver(c, n)
				}
			case 210, 211:
				incoming := kind == 210
				base := nxt
				if !incoming {
					base = cur
				}
				rect := wp.wipeScaleRect(int(opt(0, 0)), selectF(incoming, p, 1-p), lw, lh)
				alpha := 1.0
				if int(opt(1, 0)) == 1 {
					alpha = selectF(incoming, 1-p, p)
				}
				src := back
				if incoming {
					src = front
				}
				out = wipeAlphaOver(base, src.rectSample(u, v, rect, alpha))
			case 212:
				if p < 0.5 {
					rate := 1 + (0.001-1)*(p*2)
					out = front.uvBoxSample(u, v, wp.wipeScaleUV(int(opt(0, 0)), rate, lw, lh), 1)
				} else {
					rate := 0.001 + (1-0.001)*((p-0.5)*2)
					out = back.uvBoxSample(u, v, wp.wipeScaleUV(int(opt(0, 0)), rate, lw, lh), 1)
				}
			case 213:
				rate := 0.333 + (1-0.333)*p
				n := back.uvBoxSample(u, v, wp.wipeScaleUV(int(opt(0, 0)), rate, lw, lh), p)
				out = wipeAlphaOver(cur, n)
			case 214:
				rate := 1 + (0.333-1)*p
				c := front.uvBoxSample(u, v, wp.wipeScaleUV(int(opt(0, 0)), rate, lw, lh), 1-p)
				out = wipeAlphaOver(nxt, c)
			case 215:
				sx := clampF64(opt(2, 0)/max(lw, 1), 0, 1)
				sy := clampF64(opt(3, 0)/max(lh, 1), 0, 1)
				ex := clampF64(opt(4, 0)/max(lw, 1), 0, 1)
				ey := clampF64(opt(5, 0)/max(lh, 1), 0, 1)
				specified := [4]float64{
					min(sx, ex), min(sy, ey),
					max(math.Abs(ex-sx), 1/max(lw, 1)),
					max(math.Abs(ey-sy), 1/max(lh, 1)),
				}
				alpha := 1.0
				switch int(opt(0, 0)) {
				case 1:
					alpha = p
				case 2:
					alpha = 1 - p
				}
				if int(opt(1, 0)) == 0 {
					rect := mix4(specified, [4]float64{0, 0, 1, 1}, p)
					out = wipeAlphaOver(cur, back.rectSample(u, v, rect, alpha))
				} else {
					rect := mix4([4]float64{0, 0, 1, 1}, specified, p)
					out = wipeAlphaOver(nxt, front.rectSample(u, v, rect, alpha))
				}
			case 220, 221:
				vertical := int(opt(0, 0)) == 0
				dim := lw
				if vertical {
					dim = lh
				}
				fraction := dim / max(opt(1, 1), 1)
				power := opt(3, 0) / max(dim, 1)
				if kind == 220 {
					ox, oy := wipeRasterOffset(u, v, vertical, fraction, opt(2, 0), power, p)
					oldS := back.sampleUV(u-ox*p, v-oy*p)
					newS := front.sampleUV(u+ox*(1-p), v+oy*(1-p))
					out = wipeMix(oldS, newS, p)
				} else {
					reverse := int(opt(4, 0)) != 0
					t := selectF(!reverse, p, 1-p)
					ox, oy := wipeRasterOffset(u, v, vertical, fraction, opt(2, 0), power, t)
					if !reverse {
						warped := front.sampleUV(u+ox*(1-t), v+oy*(1-t))
						warped.a *= t
						out = wipeAlphaOver(nxt, warped)
					} else {
						warped := back.sampleUV(u+ox*(1-t), v+oy*(1-t))
						warped.a *= t
						out = wipeAlphaOver(cur, warped)
					}
				}
			case 230:
				first := p < 0.5
				local := selectF(first, p*2, (p-0.5)*2)
				f := selectF(first, local, 1-local)
				size := 1 + (max(opt(0, 1), 1)-1)*f
				if first {
					out = back.sampleMosaic(x, y, size)
				} else {
					out = front.sampleMosaic(x, y, size)
				}
			case 231:
				useNext := int(opt(1, 0)) != 0
				size := max(opt(0, 1), 1) + (1-max(opt(0, 1), 1))*p
				if useNext {
					src := back.sampleMosaic(x, y, size)
					src.a *= p
					out = wipeAlphaOver(cur, src)
				} else {
					src := front.sampleMosaic(x, y, size)
					src.a *= 1 - p
					out = wipeAlphaOver(nxt, src)
				}
			case 240, 241, 242, 243:
				out = wp.wipeExplosionPixel(kind, u, v, p, front, back, cur, nxt, lw, lh)
			default:
				return
			}
			// Both source scenes are opaque; a fully transparent result
			// (both rects missed) keeps the FRONT/under pixel already in
			// dst instead of writing black.
			if out.a <= 1e-6 {
				continue
			}
			i := (y*w + x) * 4
			dst[i] = byte(math.Round(clampF64(out.b, 0, 1) * 255))
			dst[i+1] = byte(math.Round(clampF64(out.g, 0, 1) * 255))
			dst[i+2] = byte(math.Round(clampF64(out.r, 0, 1) * 255))
		}
	}
}

func selectF(cond bool, a, b float64) float64 {
	if cond {
		return a
	}
	return b
}

func mix4(a, b [4]float64, t float64) [4]float64 {
	return [4]float64{
		a[0] + (b[0]-a[0])*t,
		a[1] + (b[1]-a[1])*t,
		a[2] + (b[2]-a[2])*t,
		a[3] + (b[3]-a[3])*t,
	}
}

// wipeExplosionPixel is the 240-243 branch of wipe.wgsl affected_color.
func (w *wipeState) wipeExplosionPixel(kind int32, u, v, p float64, front, back wipeScene, cur, nxt wipeRGBA, lw, lh float64) wipeRGBA {
	opt := w.optF
	baseIsCurrent := false
	if kind == 241 {
		baseIsCurrent = int(opt(7, 0)) == 0
	}
	if kind == 243 {
		baseIsCurrent = int(opt(5, 0)) == 0
	}
	base := nxt
	processedScene := front
	if baseIsCurrent {
		base = cur
		processedScene = back
	}
	le241 := kind <= 241
	alphaType := int(selectF(le241, opt(2, 0), opt(0, 0)))
	alphaReverse := int(selectF(le241, opt(3, 0), opt(1, 0))) != 0
	visibleAlpha := 1 - wipeTriangular(alphaType, alphaReverse, p)
	powerType := int(selectF(le241, opt(4, 0), opt(2, 0)))
	powerReverse := int(selectF(le241, opt(5, 0), opt(3, 0))) != 0
	power := wipeTriangular(powerType, powerReverse, p)
	coefficient := max(selectF(le241, opt(4, 0), opt(6, 0)), 0)
	var cu, cv float64
	if le241 {
		cu = opt(0, 0) / max(lw, 1)
		cv = opt(1, 0) / max(lh, 1)
	} else {
		seed := float64(w.seedOrDefault())
		cu = fractF(math.Sin(seed*12.9898) * 43758.5453)
		cv = fractF(math.Sin(seed*78.233) * 43758.5453)
	}
	blurred := processedScene.sampleExplosion(u, v, cu, cv, power*coefficient)
	processed := wipeRGBA{r: blurred.r, g: blurred.g, b: blurred.b, a: visibleAlpha}
	return wipeAlphaOver(base, processed)
}

func fractF(v float64) float64 { return v - math.Floor(v) }
