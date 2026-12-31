package stage

import (
	"image"
	"math"
	"sort"
	"time"
)

// RasterEffectTiming covers the modes whose native blit samples two surfaces
// at different coordinates. They share one CPU-produced immutable texture on
// both presentation paths, rather than uploading one texture per scanline.
func RasterEffectTiming(mode int) (int, time.Duration) {
	switch mode {
	case 18:
		return 12, 40 * time.Millisecond
	case 19:
		return 40, 15 * time.Millisecond
	case 21, 22, 23:
		return 248, 15 * time.Millisecond
	case 24:
		return len(rotatingAperture), 40 * time.Millisecond
	}
	return 0, 0
}

type apertureStep struct {
	angle, inner, level int
}

// L00420570, case 0x18: the original starts at 5, halves the angle, computes
// the fill level, adds its increasing bias, then draws ten rotated vertices.
// The radius and angle share the same accumulator, and alternate at each tip.
var rotatingAperture = func() []apertureStep {
	var steps []apertureStep
	for angle, bias := 5, 0; angle < 660; {
		angle /= 2
		level := angle / 2
		angle += bias
		steps = append(steps, apertureStep{angle, (angle + bias) / 2, min(255, level)})
		bias += 4
		angle += 10
	}
	return steps
}()

func RasterEffect(dst, before, after *image.RGBA, mode, step int) bool {
	steps, _ := RasterEffectTiming(mode)
	if step < 0 || step >= steps || dst.Rect != bounds || before.Rect != bounds || after.Rect != bounds {
		return false
	}
	switch mode {
	case 18, 19:
		rasterRoll(dst, before, after, mode, step)
		return true
	case 24:
		rasterAperture(dst, before, after, rotatingAperture[step])
		return true
	}
	a := step + 8
	// The byte scaler in L00426BF0 multiplies by a and 256-a. The
	// two slides use separate source rows so the zero pad stays black.
	for y := 0; y < Height; y++ {
		oldY := y
		if mode == 21 {
			oldY = min(Height-1, max(0, (y-Height/2)*300/(300+a)+Height/2))
		}
		for x := 0; x < Width; x++ {
			x0, x1 := x, x
			switch mode {
			case 21:
				x0 = (x-Width/2)*300/(300+a) + Width/2
			case 22:
				x0, x1 = x+a, x+a-256
			case 23:
				x0, x1 = x+256-a, x-a
			}
			i := dst.PixOffset(x, y)
			i0, i1 := before.PixOffset(x0, oldY), after.PixOffset(x1, y)
			for c := 0; c < 3; c++ {
				old, next := 0, 0
				if x0 >= 0 && x0 < Width {
					old = int(before.Pix[i0+c])
				}
				if x1 >= 0 && x1 < Width {
					next = int(after.Pix[i1+c])
				}
				dst.Pix[i+c] = byte((old*(256-a) + next*a) >> 8)
			}
			dst.Pix[i+3] = 255
		}
	}
	return true
}

func rasterRoll(dst, before, after *image.RGBA, mode, step int) {
	for y := 0; y < Height; y++ {
		line := dst.Pix[dst.PixOffset(0, y) : dst.PixOffset(0, y)+Width*4]
		old := before.Pix[before.PixOffset(0, y) : before.PixOffset(0, y)+Width*4]
		next := after.Pix[after.PixOffset(0, y) : after.PixOffset(0, y)+Width*4]
		if mode == 19 {
			// Two nonoverlapping BitBlts. The arriving tail of the new image
			// is on the left, and the former frame moves right without scaling.
			x := min(Width, step*20+1)
			copy(line[:x*4], next[(Width-x)*4:])
			copy(line[x*4:], old[:(Width-x)*4])
			continue
		}
		// Case 0x12 pushes out the two ends from the center seam. The
		// outside source bands must move with the seam, not just be clipped.
		x := min(Width/2, (step+1)*32)
		copy(line, old)
		copy(line[:x*4], next[(Width/2-x)*4:Width/2*4])
		copy(line[(Width-x)*4:], next[Width/2*4:(Width/2+x)*4])
	}
}

func rasterAperture(dst, before, after *image.RGBA, step apertureStep) {
	var points [10]image.Point
	for i := range points {
		radius := step.angle
		if i%2 == 1 {
			radius = step.inner
		}
		angle := float64(step.angle+i*36) * math.Pi / 180
		points[i] = image.Pt(Width/2+int(math.Round(math.Cos(angle)*float64(radius))),
			Height/2+int(math.Round(math.Sin(angle)*float64(radius))))
	}
	for y := 0; y < Height; y++ {
		var cuts [10]int
		n := 0
		for i, p := range points {
			q := points[(i+1)%len(points)]
			if (p.Y > y) == (q.Y > y) {
				continue
			}
			cuts[n] = p.X + (q.X-p.X)*(y-p.Y)/(q.Y-p.Y)
			n++
		}
		line := cuts[:n]
		sort.Ints(line)
		at := 0
		for x := 0; x < Width; x++ {
			for at < n && x >= line[at] {
				at++
			}
			a := step.level
			if at%2 == 1 {
				a = 255
			}
			i, i0, i1 := dst.PixOffset(x, y), before.PixOffset(x, y), after.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				dst.Pix[i+c] = byte((int(before.Pix[i0+c])*(255-a) + int(after.Pix[i1+c])*a + 127) / 255)
			}
			dst.Pix[i+3] = 255
		}
	}
}
