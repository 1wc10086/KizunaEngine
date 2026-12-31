package gfx

import (
	"math"

	"kizuna/enginego/brand/reallive/format"
)

// TransitionParams is the parameter block of a #SEL screen effect.
type TransitionParams struct {
	Time          int32
	Style         int32
	Direction     int32
	Interpolation int32
	XSize         int32
	YSize         int32
	A             int32
	B             int32
	Opacity       int32
	C             int32
}

// TransitionParamsFromSEL builds a transition from the 16 values of
// #SEL.nnn or the long form of grpOpen:
// x1 y1 x2 y2 dx dy time style direction interpolation xsize ysize a b
// opacity c.
func TransitionParamsFromSEL(values []int32) TransitionParams {
	get := func(i int) int32 {
		if i < len(values) {
			return values[i]
		}
		return 0
	}
	opacity := int32(255)
	if len(values) > 14 {
		opacity = get(14)
	}
	return TransitionParams{
		Time:          get(6),
		Style:         get(7),
		Direction:     get(8),
		Interpolation: get(9),
		XSize:         get(10),
		YSize:         get(11),
		A:             get(12),
		B:             get(13),
		Opacity:       opacity,
		C:             get(15),
	}
}

// TransitionParamsInstant shows the new picture immediately.
func TransitionParamsInstant() TransitionParams {
	return TransitionParams{Opacity: 255}
}

// TransitionNoise is deterministic per-cell noise in [0, 1). The exact hash
// matters: random styles must look the same on every run.
func TransitionNoise(seed int64) float64 {
	z := uint64(seed) + 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return float64(z>>11) / float64(uint64(1)<<53)
}

// TransitionBayer4 is the 4x4 ordered-dither matrix used by styles 4 and 5.
var TransitionBayer4 = [4][4]uint8{
	{0, 8, 2, 10},
	{12, 4, 14, 6},
	{3, 11, 1, 9},
	{15, 7, 13, 5},
}

// TransitionLerpPixel interpolates two RGBA pixels. The result is opaque, like
// the reference (transitions always paint an opaque frame).
func TransitionLerpPixel(a, b [4]uint8, t float64) [4]uint8 {
	t = TransitionClampProgress(t)
	mix := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t))
	}
	return [4]uint8{mix(a[0], b[0]), mix(a[1], b[1]), mix(a[2], b[2]), 255}
}

// TransitionSampleKind selects which picture (or colour) a geometric style
// samples at a screen pixel.
type TransitionSampleKind uint8

const (
	TransitionSampleKindBefore TransitionSampleKind = iota
	TransitionSampleKindAfter
	TransitionSampleKindBlend
	TransitionSampleKindSolid
)

// TransitionSample is where one output pixel of a geometric style comes from.
type TransitionSample struct {
	Kind   TransitionSampleKind
	FromX  float64 // before-picture source (KindBefore, KindBlend)
	FromY  float64
	ToX    float64 // after-picture source (KindAfter, KindBlend)
	ToY    float64
	Amount float64  // blend weight for KindBlend
	Colour [4]uint8 // KindSolid
}

// TransitionSampleBefore samples the old picture.
func TransitionSampleBefore(x, y float64) TransitionSample {
	return TransitionSample{Kind: TransitionSampleKindBefore, FromX: x, FromY: y}
}

// TransitionSampleAfter samples the new picture.
func TransitionSampleAfter(x, y float64) TransitionSample {
	return TransitionSample{Kind: TransitionSampleKindAfter, ToX: x, ToY: y}
}

// TransitionSampleBlend mixes the old picture at one place with the new picture
// at another.
func TransitionSampleBlend(beforeX, beforeY, afterX, afterY, amount float64) TransitionSample {
	return TransitionSample{
		Kind:   TransitionSampleKindBlend,
		FromX:  beforeX,
		FromY:  beforeY,
		ToX:    afterX,
		ToY:    afterY,
		Amount: amount,
	}
}

// TransitionSampleSolid paints a fixed colour instead of a source picture.
func TransitionSampleSolid(colour [4]uint8) TransitionSample {
	return TransitionSample{Kind: TransitionSampleKindSolid, Colour: colour}
}

// TransitionSamplePixel samples a surface at a fractional point. Outside the
// surface it returns opaque black, matching the reference sampler.
func TransitionSamplePixel(s *Surface, x, y float64) [4]uint8 {
	if s == nil {
		return [4]uint8{0, 0, 0, 255}
	}
	xi := int32(math.Floor(x))
	yi := int32(math.Floor(y))
	if xi < 0 || yi < 0 || xi >= s.Width || yi >= s.Height {
		return [4]uint8{0, 0, 0, 255}
	}
	return s.Pixel(xi, yi)
}

// TransitionSurfacePixel reads a surface pixel, treating a missing surface as
// transparent black.
func TransitionSurfacePixel(s *Surface, x, y int32) [4]uint8 {
	if s == nil {
		return [4]uint8{}
	}
	return s.Pixel(x, y)
}

// TransitionReveal is the per-pixel reveal time and soft-edge length of a
// reveal style.
type TransitionReveal func(x, y int32) (at, edge float64)

// TransitionRender draws the transition at progress t (0..=1) and returns a new
// opaque surface of the same size as after.
func TransitionRender(tr TransitionParams, progress float64, before, after *Surface) *Surface {
	t := TransitionClampProgress(progress)
	w, h := after.Width, after.Height
	out := NewSurface(w, h)
	if t >= 1 {
		copy(out.RGBA, after.RGBA)
		return out
	}
	soft := 1.0
	if tr.Interpolation > 0 {
		exponent := tr.Interpolation
		if exponent > 8 {
			exponent = 8
		}
		soft = math.Max(math.Pow(2, float64(exponent))*2.5, 1)
	}
	// Reveal styles return the pixel's reveal time and the length (in
	// progress units) of its soft edge.
	if reveal, ok := TransitionRevealFunction(tr, w, h, soft); ok {
		for y := int32(0); y < h; y++ {
			for x := int32(0); x < w; x++ {
				at, edge := reveal(x, y)
				var alpha float64
				if edge <= 0 {
					if t >= at {
						alpha = 1
					}
				} else {
					alpha = TransitionClampProgress((t-at)/edge + 0.5)
				}
				var pixel [4]uint8
				switch {
				case alpha <= 0:
					pixel = TransitionSurfacePixel(before, x, y)
				case alpha >= 1:
					pixel = after.Pixel(x, y)
				default:
					pixel = TransitionLerpPixel(TransitionSurfacePixel(before, x, y), after.Pixel(x, y), alpha)
				}
				offset := (int(y)*int(w) + int(x)) * 4
				copy(out.RGBA[offset:offset+4], pixel[:])
			}
		}
		return out
	}
	geometric := TransitionGeometricFunction(tr, w, h, t)
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			sample := geometric(float64(x)+0.5, float64(y)+0.5)
			var pixel [4]uint8
			switch sample.Kind {
			case TransitionSampleKindBefore:
				pixel = TransitionSamplePixel(before, sample.FromX, sample.FromY)
			case TransitionSampleKindAfter:
				pixel = TransitionSamplePixel(after, sample.ToX, sample.ToY)
			case TransitionSampleKindBlend:
				pixel = TransitionLerpPixel(
					TransitionSamplePixel(before, sample.FromX, sample.FromY),
					TransitionSamplePixel(after, sample.ToX, sample.ToY),
					sample.Amount,
				)
			default:
				pixel = sample.Colour
			}
			offset := (int(y)*int(w) + int(x)) * 4
			copy(out.RGBA[offset:offset+4], pixel[:])
		}
	}
	return out
}

// TransitionSweep is a linear sweep along an axis given a pixel position p in
// 0..length; it returns the reveal time and edge width in progress units.
func TransitionSweep(p, length, soft float64) (float64, float64) {
	span := length + soft
	return (p + soft/2) / span, soft / span
}

// TransitionRevealFunction returns the per-pixel reveal time for reveal styles,
// or ok=false when the style is geometric.
func TransitionRevealFunction(tr TransitionParams, w, h int32, soft float64) (TransitionReveal, bool) {
	wf, hf := float64(w), float64(h)
	dir := tr.Direction
	style := tr.Style
	cellX := tr.XSize
	if cellX < 1 {
		cellX = 1
	}
	cellY := cellX
	if tr.YSize > 0 {
		cellY = tr.YSize
	}
	strip := int32(16)
	if tr.XSize > 0 {
		strip = tr.XSize
	} else if tr.YSize > 0 {
		strip = tr.YSize
	}
	centreX, centreY := TransitionShapeCentre(dir, wf, hf)
	switch style {
	// Fades: every pixel together. The easing of 50 and 54 is applied to
	// the progress by the caller.
	case 0, 50, 54:
		return func(_, _ int32) (float64, float64) { return 0.5, 1 }, true
	case 1:
		return func(_, _ int32) (float64, float64) { return 0, 0 }, true
	case 2:
		return func(_, _ int32) (float64, float64) { return 1, 0 }, true
	// Dithered fades: ordered-dither thresholds over cells.
	case 4, 5:
		interpolation := tr.Interpolation
		if interpolation < 0 {
			interpolation = 0
		}
		steps := 1 + float64(interpolation)
		diagonal := style == 5
		cx, cy := tr.XSize, tr.YSize
		if cx <= 0 {
			cx = 1
		}
		if cy <= 0 {
			cy = 1
		}
		return func(x, y int32) (float64, float64) {
			i, j := int(x/cx), int(y/cy)
			if diagonal {
				i, j = i+j, i+3*j
			}
			threshold := float64(TransitionBayer4[j%4][i%4]) / 16
			return threshold*(1-1.0/16) + 0.5/16, steps / 16
		}, true
	// Wipes.
	case 10, 280, 281, 282, 283, 284, 285, 290, 291, 292, 293, 294, 295:
		return func(x, y int32) (float64, float64) {
			switch dir % 4 {
			case 0:
				return TransitionSweep(float64(y), hf, soft)
			case 1:
				return TransitionSweep(hf-float64(y)-1, hf, soft)
			case 2:
				return TransitionSweep(float64(x), wf, soft)
			default:
				return TransitionSweep(wf-float64(x)-1, wf, soft)
			}
		}, true
	// Square / diamond / plus shapes shrinking inwards.
	case 25, 27, 45, 140:
		shape := style
		cx, cy := centreX, centreY
		reach := math.Max(wf, hf) / 2
		if shape == 27 {
			reach = (wf + hf) / 2
		}
		if dir != 0 {
			reach *= 2
		}
		return func(x, y int32) (float64, float64) {
			dx := math.Abs(float64(x) + 0.5 - cx)
			dy := math.Abs(float64(y) + 0.5 - cy)
			var d float64
			switch shape {
			case 25:
				d = math.Max(dx, dy)
			case 27:
				d = dx + dy
			default:
				// Plus: distance to the nearest arm.
				d = math.Min(dx, dy)
			}
			// Inwards: the outside first.
			return TransitionSweep(reach-d, reach, soft)
		}, true
	// Rows / alternate columns wiping inwards.
	case 30, 31, 100:
		verticalStrips := style == 31 || dir >= 2
		alternate := style == 31
		return func(x, y int32) (float64, float64) {
			var pos, length float64
			var index int32
			if verticalStrips {
				pos, length, index = float64(y), hf, x/strip
			} else {
				pos, length, index = float64(x), wf, y/strip
			}
			reversed := (alternate && index%2 == 1) || dir%2 == 1
			p := pos
			if reversed {
				p = length - pos - 1
			}
			return TransitionSweep(p, length, soft)
		}, true
	// Blocks wiping in alternate directions / brick pattern.
	case 101, 102:
		brick := style == 102
		return func(x, y int32) (float64, float64) {
			row := y / cellY
			var shift int32
			if brick && row%2 == 1 {
				shift = cellX / 2
			}
			column := (x + shift) / cellX
			local := float64((x + shift) % cellX)
			reversed := (row+column)%2 == 1
			p := local
			if reversed {
				p = float64(cellX) - local - 1
			}
			return TransitionSweep(p, float64(cellX), soft)
		}, true
	// Wipe inwards / outwards (from both edges).
	case 110, 111:
		outwards := style == 111
		return func(x, y int32) (float64, float64) {
			var pos, length float64
			if dir >= 2 {
				pos, length = float64(x), wf
			} else {
				pos, length = float64(y), hf
			}
			fromEdge := math.Min(pos, length-pos-1)
			half := length / 2
			p := fromEdge
			if outwards {
				p = half - fromEdge
			}
			return TransitionSweep(p, half, soft)
		}, true
	// Venetian blinds.
	case 120:
		return func(x, y int32) (float64, float64) {
			var pos int32
			var reversed bool
			switch dir % 4 {
			case 0:
				pos, reversed = y%strip, false
			case 1:
				pos, reversed = y%strip, true
			case 2:
				pos, reversed = x%strip, false
			default:
				pos, reversed = x%strip, true
			}
			p := pos
			if reversed {
				p = strip - pos - 1
			}
			return TransitionSweep(float64(p), float64(strip), math.Min(soft, float64(strip)))
		}, true
	// Diagonal wipe.
	case 130:
		return func(x, y int32) (float64, float64) {
			fx, fy := float64(x), float64(y)
			var d float64
			switch dir % 4 {
			case 0:
				d = fx + fy
			case 1:
				d = fx + (hf - fy)
			case 2:
				d = (wf - fx) + fy
			default:
				d = (wf - fx) + (hf - fy)
			}
			return TransitionSweep(d, wf+hf, soft)
		}, true
	// Rotating plus: angular sweep around the centre, four arms.
	case 150:
		cx, cy := centreX, centreY
		return func(x, y int32) (float64, float64) {
			angle := math.Atan2(float64(y)+0.5-cy, float64(x)+0.5-cx)
			quarter := math.Pi / 2
			phase := math.Mod(angle, quarter)
			if phase < 0 {
				phase += quarter
			}
			phase /= quarter
			return phase*0.95 + 0.025, 0.05
		}, true
	// Square fades: spiral, linear, rotating, wiping; wiping diamonds.
	case 61, 62, 63, 64, 65:
		cx, cy := cellX, cellY
		if cx < 8 {
			cx = 8
		}
		if cy < 8 {
			cy = 8
		}
		columns := (w + cx - 1) / cx
		rows := (h + cy - 1) / cy
		total := float64(columns * rows)
		if total < 1 {
			total = 1
		}
		order := TransitionSpiralOrLinear(style, columns, rows)
		return func(x, y int32) (float64, float64) {
			rank := order(x/cx, y/cy)
			start := float64(rank) / total * 0.75
			var local float64
			switch style {
			case 63:
				// Rotating: fade by angle inside the cell.
				a := math.Atan2(float64(y%cy)-float64(cy)/2, float64(x%cx)-float64(cx)/2)
				local = (a + math.Pi) / (2 * math.Pi)
			case 64:
				// Wiping inside the cell.
				local = float64(x%cx) / float64(cx)
			case 65:
				// Diamonds.
				dx := math.Abs(float64(x%cx)-float64(cx)/2) / float64(cx)
				dy := math.Abs(float64(y%cy)-float64(cy)/2) / float64(cy)
				local = dx + dy
			default:
				local = 0.5
			}
			edge := 0.05
			if style == 61 || style == 62 {
				edge = 0.25
			}
			return start + local*0.25, edge
		}, true
	// Random block / row fades.
	case 180, 181:
		rowsStyle := style == 181
		return func(x, y int32) (float64, float64) {
			var key int64
			if rowsStyle {
				if dir >= 2 {
					key = int64(x / strip)
				} else {
					key = int64(y / strip)
				}
			} else {
				key = int64(y/cellY)*10007 + int64(x/cellX)
			}
			return TransitionNoise(key)*0.8 + 0.1, 0.2
		}, true
	// Columns wiping randomly.
	case 200, 201, 202, 203, 204:
		variant := style - 200
		return func(x, y int32) (float64, float64) {
			var along, length float64
			var index int32
			if dir >= 2 {
				along, length, index = float64(x), wf, y/strip
			} else {
				along, length, index = float64(y), hf, x/strip
			}
			delay := TransitionNoise(int64(index)) * 0.5
			fromEdge := math.Min(along, length-along-1)
			var p float64
			switch variant {
			// Inwards: from both ends; outwards: from the middle.
			case 2:
				p = fromEdge / (length / 2)
			case 3:
				p = 1 - fromEdge/(length/2)
			case 4:
				if index%2 == 0 {
					p = fromEdge / (length / 2)
				} else {
					p = 1 - fromEdge/(length/2)
				}
			default:
				if variant == 1 && index%2 == 1 {
					p = 1 - along/length
				} else {
					p = along / length
				}
			}
			return delay + p*0.5, 0.02
		}, true
	// Mask wipes: the new picture appears in order of brightness of a
	// procedural gradient (no mask file is referenced by #SEL).
	case 900, 901, 902, 903:
		return func(x, y int32) (float64, float64) {
			v := (float64(x)/wf + float64(y)/hf) / 2
			if style%2 == 1 {
				v = 1 - v
			}
			return TransitionSweep(v*100, 100, soft/4)
		}, true
	}
	return nil, false
}

// TransitionSpiralOrLinear ranks cells for the square fades (styles 61-65).
func TransitionSpiralOrLinear(style, columns, rows int32) func(i, j int32) int32 {
	if columns <= 0 || rows <= 0 {
		return func(int32, int32) int32 { return 0 }
	}
	size := columns * rows
	if size < 1 {
		size = 1
	}
	ranks := make([]int32, size)
	if style == 61 {
		// Spiral from the outside in.
		top, left, bottom, right := int32(0), int32(0), rows-1, columns-1
		rank := int32(0)
		for top <= bottom && left <= right {
			for i := left; i <= right; i++ {
				ranks[top*columns+i] = rank
				rank++
			}
			for j := top + 1; j <= bottom; j++ {
				ranks[j*columns+right] = rank
				rank++
			}
			if top < bottom {
				for i := right - 1; i >= left; i-- {
					ranks[bottom*columns+i] = rank
					rank++
				}
			}
			if left < right {
				for j := bottom - 1; j >= top+1; j-- {
					ranks[j*columns+left] = rank
					rank++
				}
			}
			top++
			left++
			bottom--
			right--
		}
	} else {
		for index := range ranks {
			i := int32(index) % columns
			j := int32(index) / columns
			if style == 62 {
				ranks[index] = j*columns + i
			} else {
				ranks[index] = i + j
			}
		}
		if style != 62 {
			// Diagonal ranks are not unique; scale to the cell count.
			maximum := columns + rows - 2
			if maximum < 1 {
				maximum = 1
			}
			for index := range ranks {
				// int64 avoids overflowing on large screens; the reference
				// uses i32 arithmetic here.
				ranks[index] = int32(int64(ranks[index]) * int64(columns*rows-1) / int64(maximum))
			}
		}
	}
	return func(i, j int32) int32 {
		i = TransitionClampCell(i, 0, columns-1)
		j = TransitionClampCell(j, 0, rows-1)
		index := j*columns + i
		if index < 0 || int(index) >= len(ranks) {
			return 0
		}
		return ranks[index]
	}
}

// TransitionMotion is one of the six basic motions of scroll, squash and slide
// styles.
type TransitionMotion uint8

const (
	// TransitionMotionScrollScroll: the new picture pushes the old one out (15).
	TransitionMotionScrollScroll TransitionMotion = iota
	// TransitionMotionScrollSquash: the new picture pushes the old one, which is
	// squashed (16).
	TransitionMotionScrollSquash
	// TransitionMotionSquashScroll: the new picture unfolds while the old one
	// scrolls away (17).
	TransitionMotionSquashScroll
	// TransitionMotionSquashSquash: both pictures are squashed (18).
	TransitionMotionSquashSquash
	// TransitionMotionSlideOn: the new picture slides over the still old one (20).
	TransitionMotionSlideOn
	// TransitionMotionSlideOff: the old picture slides away off the still new one
	// (21).
	TransitionMotionSlideOff
)

// TransitionMotionAt reports which picture shows at u (distance from the edge the
// motion starts at, 0..length) after travelling p, and at which u of that
// picture. The first result is true for the new picture.
func TransitionMotionAt(kind TransitionMotion, u, length, p float64) (bool, float64) {
	rest := math.Max(length-p, 1e-6)
	covered := math.Max(p, 1e-6)
	if u < p {
		var source float64
		switch kind {
		case TransitionMotionSquashScroll, TransitionMotionSquashSquash:
			source = u / covered * length
		case TransitionMotionSlideOff:
			source = u
		default:
			source = length - p + u
		}
		return true, source
	}
	var source float64
	switch kind {
	case TransitionMotionScrollSquash, TransitionMotionSquashSquash:
		source = (u - p) / rest * length
	case TransitionMotionSlideOn:
		source = u
	default:
		source = u - p
	}
	return false, source
}

// TransitionAxis maps screen points onto the axis a transition travels along.
type TransitionAxis struct {
	Horizontal bool
	Reversed   bool
	Len        float64
}

// TransitionAxisFor builds the axis for a direction: (along, across, length).
func TransitionAxisFor(direction int32, w, h float64) TransitionAxis {
	horizontal := direction%4 >= 2
	length := h
	if horizontal {
		length = w
	}
	return TransitionAxis{Horizontal: horizontal, Reversed: direction%2 == 1, Len: length}
}

// Along is the coordinate along the travel direction.
func (a TransitionAxis) Along(x, y float64) float64 {
	v := y
	if a.Horizontal {
		v = x
	}
	if a.Reversed {
		return a.Len - v
	}
	return v
}

// Across is the coordinate perpendicular to the travel direction.
func (a TransitionAxis) Across(x, y float64) float64 {
	if a.Horizontal {
		return y
	}
	return x
}

// Point is the inverse mapping: axis coordinates back to screen space.
func (a TransitionAxis) Point(u, across float64) (float64, float64) {
	v := u
	if a.Reversed {
		v = a.Len - u
	}
	v = TransitionClampRange(v, 0, a.Len-1e-6)
	if a.Horizontal {
		return v, across
	}
	return across, v
}

// TransitionMotionSample resolves a motion to a source sample on an axis.
func TransitionMotionSample(axis TransitionAxis, kind TransitionMotion, u, across, length, p, offset float64) TransitionSample {
	newPicture, source := TransitionMotionAt(kind, u, length, p)
	x, y := axis.Point(source+offset, across)
	if newPicture {
		return TransitionSampleAfter(x, y)
	}
	return TransitionSampleBefore(x, y)
}

// TransitionGeometricFunction returns the per-pixel source for styles that move
// pictures around instead of revealing them.
func TransitionGeometricFunction(tr TransitionParams, w, h int32, t float64) func(x, y float64) TransitionSample {
	wf, hf := float64(w), float64(h)
	axis := TransitionAxisFor(tr.Direction, wf, hf)
	length := axis.Len
	stripValue := tr.XSize
	if stripValue <= 0 {
		if tr.YSize > 0 {
			stripValue = tr.YSize
		} else {
			stripValue = 16
		}
	}
	strip := float64(stripValue)
	style := tr.Style
	motionOf := func(style int32) TransitionMotion {
		switch style {
		case 16, 118:
			return TransitionMotionScrollSquash
		case 17, 119:
			return TransitionMotionSquashScroll
		case 18:
			return TransitionMotionSquashSquash
		case 20, 34, 36, 112, 114, 190, 220, 221, 222, 223, 224:
			return TransitionMotionSlideOn
		case 21, 35, 37, 113, 115, 191:
			return TransitionMotionSlideOff
		default:
			return TransitionMotionScrollScroll
		}
	}
	switch style {
	// Whole-screen scrolls, squashes and slides.
	case 15, 16, 17, 18, 20, 21:
		kind := motionOf(style)
		return func(x, y float64) TransitionSample {
			return TransitionMotionSample(axis, kind, axis.Along(x, y), axis.Across(x, y), length, t*length, 0)
		}
	// Two halves moving towards the centre (inwards) or away from it
	// (outwards).
	case 112, 113, 114, 115, 116, 117, 118, 119:
		kind := motionOf(style)
		outwards := style == 113 || style == 114 || style == 117 || style == 119
		half := length / 2
		return func(x, y float64) TransitionSample {
			along := axis.Along(x, y)
			across := axis.Across(x, y)
			first := along < half
			// Distance from the edge where this half's motion starts.
			var u float64
			switch {
			case first && !outwards:
				u = along
			case !first && !outwards:
				u = length - along
			case first && outwards:
				u = half - along
			default:
				u = along - half
			}
			newPicture, source := TransitionMotionAt(kind, TransitionClampRange(u, 0, half), half, t*half)
			var back float64
			switch {
			case first && !outwards:
				back = source
			case !first && !outwards:
				back = length - source
			case first && outwards:
				back = half - source
			default:
				back = half + source
			}
			px, py := axis.Point(back, across)
			if newPicture {
				return TransitionSampleAfter(px, py)
			}
			return TransitionSampleBefore(px, py)
		}
	// Strips: alternate directions, transparent slides, random delays.
	case 34, 35, 36, 37, 38, 39, 190, 191, 220, 221, 222, 223, 224, 230, 231, 232, 233, 234, 240, 241, 242, 243, 244:
		kind := motionOf(style)
		transparent := style == 38 || style == 39
		random := style >= 220
		alternate := style == 34 || style == 35 || style == 190 || style == 191 || style%10 == 1 || style%10 == 4
		return func(x, y float64) TransitionSample {
			across := axis.Across(x, y)
			index := int64(math.Floor(across / strip))
			delay := 0.0
			if random {
				delay = TransitionNoise(index) * 0.5
			}
			local := TransitionClampProgress((t - delay) / (1 - delay))
			flipped := alternate && index%2 == 1
			stripAxis := axis
			stripAxis.Reversed = axis.Reversed != flipped
			u := stripAxis.Along(x, y)
			if transparent {
				// The new picture slides in (38) or the old slides out (39)
				// while the two blend.
				shift := (1 - local) * length * 0.25
				su := u
				if style == 38 {
					su = u + shift
				}
				sx, sy := stripAxis.Point(su, across)
				return TransitionSampleBlend(x, y, sx, sy, local)
			}
			return TransitionMotionSample(stripAxis, kind, u, across, length, local*length, 0)
		}
	// TV switching off: the old picture collapses to a line, then the new
	// picture opens from it.
	case 40:
		return func(x, y float64) TransitionSample {
			cy := hf / 2
			old := t < 0.5
			var scale float64
			if old {
				scale = math.Max(1-t*2, 0.002)
			} else {
				scale = math.Max((t-0.5)*2, 0.002)
			}
			sy := cy + (y-cy)/scale
			if sy < 0 || sy >= hf {
				return TransitionSampleSolid([4]uint8{0, 0, 0, 255})
			}
			if old {
				return TransitionSampleBefore(x, sy)
			}
			return TransitionSampleAfter(x, sy)
		}
	// Zooms (optionally rotating) combined with a fade.
	case 160, 161, 162, 163, 164, 165, 166, 260, 261, 262, 263, 264, 265, 266, 267, 268, 269, 270:
		cx, cy := TransitionShapeCentre(tr.Direction, wf, hf)
		if style == 165 || style == 166 {
			cx, cy = 0, 0
		}
		return func(x, y float64) TransitionSample {
			// (new picture grows in, degrees of rotation while zooming)
			var growNew bool
			var rotate float64
			switch style {
			case 160, 163, 165:
				growNew, rotate = true, 0
			case 161, 164, 166:
				growNew, rotate = false, 0
			case 162:
				growNew, rotate = t >= 0.5, 0
			case 260:
				growNew, rotate = true, 360
			case 261:
				growNew, rotate = false, 360
			case 262:
				growNew, rotate = t >= 0.5, 360
			case 263:
				growNew, rotate = true, -360
			case 264:
				growNew, rotate = false, -360
			case 265:
				growNew, rotate = true, 90
			case 266:
				growNew, rotate = false, 90
			case 267:
				growNew, rotate = true, 180
			case 268:
				growNew, rotate = false, 180
			case 269:
				growNew, rotate = true, 90
			default:
				growNew, rotate = false, 90
			}
			if growNew {
				local := t
				if style == 162 || style == 262 {
					local = (t - 0.5) * 2
				}
				sx, sy := TransitionRotateScale(x, y, cx, cy, math.Max(local, 0.01), (1-local)*rotate)
				if TransitionSampleIn(sx, sy, wf, hf) {
					return TransitionSampleBlend(x, y, sx, sy, math.Sqrt(local))
				}
				return TransitionSampleBefore(x, y)
			}
			local := t
			if style == 162 || style == 262 {
				local = t * 2
			}
			sx, sy := TransitionRotateScale(x, y, cx, cy, math.Max(1-local, 0.01), local*rotate)
			if TransitionSampleIn(sx, sy, wf, hf) {
				return TransitionSampleBlend(sx, sy, x, y, local*local)
			}
			return TransitionSampleAfter(x, y)
		}
	// Ripples: rows (or columns) displaced by a wave that grows and settles,
	// switching (170, 171) or crossfading (194-197).
	case 170, 171, 194, 195, 196, 197:
		return func(x, y float64) TransitionSample {
			amplitude := math.Sin(t*math.Pi) * 24
			columns := style == 171 || style == 196 || style == 197
			position := y
			if columns {
				position = x
			}
			phase := position/16 + t*12
			offset := math.Sin(phase) * amplitude
			var dx, dy float64
			if columns {
				dx, dy = x, TransitionClampRange(y+offset, 0, hf-1e-6)
			} else {
				dx, dy = TransitionClampRange(x+offset, 0, wf-1e-6), y
			}
			var amount float64
			if style == 170 || style == 171 {
				if t < 0.5 {
					amount = 0
				} else {
					amount = 1
				}
			} else {
				amount = t
			}
			return TransitionSampleBlend(dx, dy, dx, dy, amount)
		}
	// Pixellation in, out, and out-and-in.
	case 185, 186, 187:
		return func(x, y float64) TransitionSample {
			var block float64
			var newPicture bool
			switch style {
			case 185:
				block, newPicture = (1-t)*32, true
			case 186:
				block, newPicture = t*32, false
			default:
				if t < 0.5 {
					block, newPicture = t*64, false
				} else {
					block, newPicture = (1-t)*64, true
				}
			}
			block = math.Floor(math.Max(block, 1))
			px := math.Floor(x/block) * block
			py := math.Floor(y/block) * block
			if newPicture {
				return TransitionSampleAfter(px, py)
			}
			if style == 186 {
				return TransitionSampleBlend(px, py, x, y, TransitionClampProgress((t-0.8)*5))
			}
			return TransitionSampleBefore(px, py)
		}
	}
	// Anything else: a crossfade.
	return func(x, y float64) TransitionSample {
		return TransitionSampleBlend(x, y, x, y, t)
	}
}

// TransitionRotateScale maps a screen point through a rotation and scale around
// (cx, cy).
func TransitionRotateScale(x, y, cx, cy, scale, degrees float64) (float64, float64) {
	radians := degrees * math.Pi / 180
	dx, dy := x-cx, y-cy
	c, s := math.Cos(radians), math.Sin(radians)
	return cx + (dx*c+dy*s)/scale, cy + (-dx*s+dy*c)/scale
}

// TransitionSampleIn reports whether a point lies inside a w x h picture.
func TransitionSampleIn(x, y, w, h float64) bool {
	return x >= 0 && x < w && y >= 0 && y < h
}

// TransitionEased is the progress curve for a style: accelerating (50) and
// decelerating (54) fades bend the linear time.
func TransitionEased(style int32, t float64) float64 {
	switch style {
	case 50:
		return t * t
	case 54:
		return 1 - (1-t)*(1-t)
	default:
		return t
	}
}

// TransitionSelRects is the destination rectangle an effect copies into and the
// source offset, for callers that compose the after picture themselves.
func TransitionSelRects(values []int32) (format.Rect, [2]int32) {
	get := func(i int) int32 {
		if i < len(values) {
			return values[i]
		}
		return 0
	}
	rect := format.RectFromCorners(get(0), get(1), get(2), get(3))
	return rect, [2]int32{get(4), get(5)}
}

// TransitionShapeCentre is the centre point for centred shapes: direction 0 is
// the centre and 1-4 the corners.
func TransitionShapeCentre(direction int32, w, h float64) (float64, float64) {
	switch direction {
	case 1:
		return 0, 0
	case 2:
		return w, 0
	case 3:
		return 0, h
	case 4:
		return w, h
	default:
		return w / 2, h / 2
	}
}

// TransitionClampProgress clamps a progress value to 0..1.
func TransitionClampProgress(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// TransitionClampRange clamps v to lo..hi, tolerating an empty range.
func TransitionClampRange(v, lo, hi float64) float64 {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// TransitionClampCell clamps an integer cell coordinate to lo..hi.
func TransitionClampCell(v, lo, hi int32) int32 {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ---- running transition -------------------------------------------------

// Transition is a running screen transition: the parameter block, the two
// pictures it blends and its start time.
type Transition struct {
	Params TransitionParams
	// Before is the screen as it was when the transition started; nil is
	// treated as transparent.
	Before *Surface
	// After is the screen to show at the end.
	After *Surface
	Start uint64
	// Frame is the last rendered frame, nil before the first Update and once
	// the transition ended.
	Frame *Surface
}

// NewTransition starts a transition at `start`.
func NewTransition(params TransitionParams, before, after *Surface, start uint64) *Transition {
	return &Transition{Params: params, Before: before, After: after, Start: start}
}

// Length is the transition time in milliseconds (never negative).
func (t *Transition) Length() uint64 {
	if t == nil || t.Params.Time <= 0 {
		return 0
	}
	return uint64(t.Params.Time)
}

// Progress is the eased progress at now, 0..1.
func (t *Transition) Progress(now uint64) float64 {
	if t == nil {
		return 1
	}
	length := t.Length()
	if length == 0 || now <= t.Start {
		if length == 0 {
			return 1
		}
		return TransitionEased(t.Params.Style, 0)
	}
	progress := float64(now-t.Start) / float64(length)
	if progress > 1 {
		progress = 1
	}
	return TransitionEased(t.Params.Style, progress)
}

// Finished reports whether the transition is over at now.
func (t *Transition) Finished(now uint64) bool {
	if t == nil {
		return true
	}
	length := t.Length()
	return length == 0 || now >= t.Start+length
}

// Update renders the frame at now and reports whether the transition is still
// running. A finished transition drops its frame.
func (t *Transition) Update(now uint64) bool {
	if t == nil {
		return false
	}
	if t.Finished(now) || t.After == nil {
		t.Frame = nil
		return false
	}
	t.Frame = TransitionRender(t.Params, t.Progress(now), t.Before, t.After)
	return true
}

// Draw paints the transition frame into frame, replacing what is there (the
// reference's compose shows the transition frame instead of the scene). It
// reports whether a frame was drawn.
func (t *Transition) Draw(frame *Surface) bool {
	if t == nil || frame == nil || t.Frame == nil {
		return false
	}
	area := t.Frame.Rect().Intersect(frame.Rect())
	if area.Empty() {
		return false
	}
	frame.Blit(t.Frame, area, area.X, area.Y, 255, BlendCopy, nil)
	return true
}
