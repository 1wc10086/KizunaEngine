package gfx

// Support for the grp module (1:33): the compositing and filtering
// operations the minimal Surface in surface.go does not provide. The
// implementations follow the Rust reference (surface.rs) so the ported grp
// commands behave the same.

import (
	"math"

	"kizuna/enginego/brand/reallive/format"
)

// Blend selects how source pixels are combined with the destination.
type Blend uint8

const (
	// BlendCopy replaces the destination (blended by opacity).
	BlendCopy Blend = iota
	// BlendMask alpha-blends using the source mask.
	BlendMask
	BlendAdd
	// BlendSub subtracts the inverted source (grpSub).
	BlendSub
	BlendMaskAdd
	BlendMaskSub
	BlendAnd
	BlendOr
)

// usesMask reports whether the blend weights by the source alpha.
func (b Blend) usesMask() bool {
	return b == BlendMask || b == BlendMaskAdd || b == BlendMaskSub
}

// ExternalMask is a mask applied during a blit (...WithMask, ...InvMask).
type ExternalMask struct {
	Mask   *Surface
	Invert bool
	Offset [2]int32
	// Levels quantises to this many grey levels (0 = none).
	Levels int32
	// Threshold scales each level by threshold/256 (0 = unchanged).
	Threshold int32
}

// level is the mask coverage at a destination pixel.
func (m *ExternalMask) level(x, y int32) uint32 {
	value := int32(255)
	if m.Mask != nil && m.Mask.Width > 0 && m.Mask.Height > 0 {
		mx := (x + m.Offset[0]) % m.Mask.Width
		if mx < 0 {
			mx += m.Mask.Width
		}
		my := (y + m.Offset[1]) % m.Mask.Height
		if my < 0 {
			my += m.Mask.Height
		}
		// Greyscale masks store the level in every channel.
		value = int32(m.Mask.Pixel(mx, my)[0])
	}
	if m.Invert {
		value = 255 - value
	}
	if m.Levels > 1 {
		step := 255.0 / float64(m.Levels-1)
		value = int32(math.Round(float64(value)/step) * step)
	}
	if m.Threshold != 0 {
		value = value * m.Threshold / 256
	}
	return uint32(clampInt32(value, 0, 255))
}

// SurfaceFromImage wraps a decoded image as a drawing surface.
func SurfaceFromImage(image format.Image) *Surface {
	surface := NewSurface(int32(image.Width), int32(image.Height))
	copy(surface.RGBA, image.Pixels)
	return surface
}

// Clone deep-copies the surface (the Rust reference snapshots share
// copy-on-write handles; copying the pixels behaves the same).
func (s *Surface) Clone() *Surface { return cloneSurface(s) }

func lerp8(dst, src uint8, alpha uint32) uint8 {
	return uint8((uint32(dst)*(255-alpha) + uint32(src)*alpha + 127) / 255)
}

func (s *Surface) at(x, y int32) int {
	return (int(y)*int(s.Width) + int(x)) * 4
}

// FillRect paints a rectangle like the reference fill: with full opacity the
// colour (alpha included) replaces the pixels; otherwise only RGB is blended,
// keeping the destination alpha.
func (s *Surface) FillRect(area format.Rect, colour [4]uint8, opacity uint8) {
	area = area.Intersect(s.Rect())
	alpha := uint32(opacity)
	for y := area.Y; y < area.Bottom(); y++ {
		for x := area.X; x < area.Right(); x++ {
			at := s.at(x, y)
			if alpha == 255 {
				copy(s.RGBA[at:at+4], colour[:])
				continue
			}
			for c := 0; c < 3; c++ {
				s.RGBA[at+c] = lerp8(s.RGBA[at+c], colour[c], alpha)
			}
		}
	}
}

// Outline draws a one-pixel outline (grpOutline).
func (s *Surface) Outline(area format.Rect, colour [4]uint8, opacity uint8) {
	if area.Empty() {
		return
	}
	s.FillRect(format.NewRect(area.X, area.Y, area.W, 1), colour, opacity)
	s.FillRect(format.NewRect(area.X, area.Bottom()-1, area.W, 1), colour, opacity)
	s.FillRect(format.NewRect(area.X, area.Y+1, 1, area.H-2), colour, opacity)
	s.FillRect(format.NewRect(area.Right()-1, area.Y+1, 1, area.H-2), colour, opacity)
}

// mapPixels applies f to every pixel of area, blending the result by opacity.
func (s *Surface) mapPixels(area format.Rect, opacity uint8, f func([3]uint8) [3]uint8) {
	area = area.Intersect(s.Rect())
	alpha := uint32(opacity)
	for y := area.Y; y < area.Bottom(); y++ {
		for x := area.X; x < area.Right(); x++ {
			at := s.at(x, y)
			old := [3]uint8{s.RGBA[at], s.RGBA[at+1], s.RGBA[at+2]}
			next := f(old)
			for c := 0; c < 3; c++ {
				s.RGBA[at+c] = lerp8(old[c], next[c], alpha)
			}
		}
	}
}

// Invert is grpInvert.
func (s *Surface) Invert(area format.Rect, opacity uint8) {
	s.mapPixels(area, opacity, func(p [3]uint8) [3]uint8 {
		return [3]uint8{255 - p[0], 255 - p[1], 255 - p[2]}
	})
}

// Mono is grpMono: the weighted grey of each pixel.
func (s *Surface) Mono(area format.Rect, opacity uint8) {
	s.mapPixels(area, opacity, func(p [3]uint8) [3]uint8 {
		grey := uint8((uint32(p[0])*77 + uint32(p[1])*151 + uint32(p[2])*28) >> 8)
		return [3]uint8{grey, grey, grey}
	})
}

// Colour is grpColour/grpLight: positive components screen, negative ones
// multiply.
func (s *Surface) Colour(area format.Rect, rgb [3]int32, opacity uint8) {
	s.mapPixels(area, opacity, func(p [3]uint8) [3]uint8 {
		return applyTint(p, rgb)
	})
}

// applyTint screens positive components and multiplies negative ones.
func applyTint(p [3]uint8, rgb [3]int32) [3]uint8 {
	out := p
	for c := 0; c < 3; c++ {
		v := clampInt32(rgb[c], -255, 255)
		x := int32(p[c])
		if v >= 0 {
			out[c] = uint8(255 - (255-x)*(255-v)/255)
		} else {
			out[c] = uint8(x * (255 + v) / 255)
		}
	}
	return out
}

// Blit copies srcRect of src to (dx, dy), combining with the blend mode and
// an optional external mask.
func (s *Surface) Blit(src *Surface, srcRect format.Rect, dx, dy int32, opacity uint8, blend Blend, mask *ExternalMask) {
	if src == nil {
		return
	}
	// Clip against both surfaces, keeping the destination aligned.
	requested := srcRect
	srcRect = srcRect.Intersect(src.Rect())
	dx += srcRect.X - requested.X
	dy += srcRect.Y - requested.Y
	if dx < 0 {
		srcRect.X -= dx
		srcRect.W += dx
		dx = 0
	}
	if dy < 0 {
		srcRect.Y -= dy
		srcRect.H += dy
		dy = 0
	}
	srcRect.W = min(srcRect.W, s.Width-dx)
	srcRect.H = min(srcRect.H, s.Height-dy)
	if srcRect.Empty() || opacity == 0 {
		return
	}
	if blend == BlendCopy && opacity == 255 && mask == nil && len(src.RGBA) > 0 && len(s.RGBA) > 0 &&
		&src.RGBA[0] != &s.RGBA[0] {
		for row := int32(0); row < srcRect.H; row++ {
			from, to := src.at(srcRect.X, srcRect.Y+row), s.at(dx, dy+row)
			n := int(srcRect.W) * 4
			copy(s.RGBA[to:to+n], src.RGBA[from:from+n])
		}
		return
	}
	op := uint32(opacity)
	for row := int32(0); row < srcRect.H; row++ {
		sy := srcRect.Y + row
		ty := dy + row
		for column := int32(0); column < srcRect.W; column++ {
			sx := srcRect.X + column
			tx := dx + column
			from := src.at(sx, sy)
			sp := [4]uint8{src.RGBA[from], src.RGBA[from+1], src.RGBA[from+2], src.RGBA[from+3]}
			if blend == BlendMask && opacity == 255 && mask == nil && sp[3] == 255 {
				to := s.at(tx, ty)
				copy(s.RGBA[to:to+4], src.RGBA[from:from+4])
				continue
			}
			alpha := op
			if blend.usesMask() {
				alpha = alpha * uint32(sp[3]) / 255
			}
			if mask != nil {
				alpha = alpha * mask.level(tx, ty) / 255
			}
			if alpha == 0 {
				continue
			}
			at := s.at(tx, ty)
			combine(s.RGBA[at:at+4], sp, alpha, blend, op)
		}
	}
}

// combine merges one source pixel into a destination pixel.
func combine(d []byte, s [4]uint8, alpha uint32, blend Blend, opacity uint32) {
	switch blend {
	case BlendCopy:
		if alpha == 255 {
			copy(d, s[:])
			return
		}
		for c := 0; c < 3; c++ {
			d[c] = lerp8(d[c], s[c], alpha)
		}
		d[3] = lerp8(d[3], s[3], opacity)
	case BlendMask:
		for c := 0; c < 3; c++ {
			d[c] = lerp8(d[c], s[c], alpha)
		}
		d[3] = uint8(min(uint32(d[3])+(255-uint32(d[3]))*alpha/255, 255))
	case BlendAdd, BlendMaskAdd:
		for c := 0; c < 3; c++ {
			d[c] = uint8(min(uint32(d[c])+uint32(s[c])*alpha/255, 255))
		}
	case BlendSub, BlendMaskSub:
		for c := 0; c < 3; c++ {
			inverted := 255 - uint32(s[c])
			d[c] = uint8(max(uint32(d[c])-inverted*alpha/255, 0))
		}
	case BlendAnd:
		for c := 0; c < 3; c++ {
			d[c] = lerp8(d[c], d[c]&s[c], alpha)
		}
	case BlendOr:
		for c := 0; c < 3; c++ {
			d[c] = lerp8(d[c], d[c]|s[c], alpha)
		}
	}
}

// SwapWith exchanges srcRect of other with the same-sized area at (dx, dy).
func (s *Surface) SwapWith(other *Surface, srcRect format.Rect, dx, dy int32) {
	for row := int32(0); row < srcRect.H; row++ {
		for column := int32(0); column < srcRect.W; column++ {
			sx, sy := srcRect.X+column, srcRect.Y+row
			tx, ty := dx+column, dy+row
			if !other.Rect().Contains(sx, sy) || !s.Rect().Contains(tx, ty) {
				continue
			}
			a := other.at(sx, sy)
			b := s.at(tx, ty)
			for c := 0; c < 4; c++ {
				other.RGBA[a+c], s.RGBA[b+c] = s.RGBA[b+c], other.RGBA[a+c]
			}
		}
	}
}

// StretchBlit scales srcRect of src into dstRect (bilinear).
func (s *Surface) StretchBlit(src *Surface, srcRect, dstRect format.Rect, opacity uint8, blend Blend) {
	if srcRect.Empty() || dstRect.Empty() || src == nil {
		return
	}
	clip := dstRect.Intersect(s.Rect())
	sxScale := float64(srcRect.W) / float64(dstRect.W)
	syScale := float64(srcRect.H) / float64(dstRect.H)
	op := uint32(opacity)
	for ty := clip.Y; ty < clip.Bottom(); ty++ {
		for tx := clip.X; tx < clip.Right(); tx++ {
			fx := float64(srcRect.X) + (float64(tx-dstRect.X)+0.5)*sxScale - 0.5
			fy := float64(srcRect.Y) + (float64(ty-dstRect.Y)+0.5)*syScale - 0.5
			sp := sampleBilinear(src, fx, fy, srcRect)
			alpha := op
			if blend.usesMask() {
				alpha = alpha * uint32(sp[3]) / 255
			}
			if alpha == 0 {
				continue
			}
			at := s.at(tx, ty)
			combine(s.RGBA[at:at+4], sp, alpha, blend, op)
		}
	}
}

// sampleBilinear interpolates premultiplied so transparent edges do not
// bleed.
func sampleBilinear(src *Surface, fx, fy float64, bounds format.Rect) [4]uint8 {
	x0 := math.Floor(fx)
	y0 := math.Floor(fy)
	tx := fx - x0
	ty := fy - y0
	clampX := func(x int32) int32 { return clampInt32(x, bounds.X, bounds.Right()-1) }
	clampY := func(y int32) int32 { return clampInt32(y, bounds.Y, bounds.Bottom()-1) }
	ix, iy := int32(x0), int32(y0)
	p00 := src.Pixel(clampX(ix), clampY(iy))
	p10 := src.Pixel(clampX(ix+1), clampY(iy))
	p01 := src.Pixel(clampX(ix), clampY(iy+1))
	p11 := src.Pixel(clampX(ix+1), clampY(iy+1))
	weights := [4]float64{
		(1 - tx) * (1 - ty),
		tx * (1 - ty),
		(1 - tx) * ty,
		tx * ty,
	}
	pixels := [4][4]uint8{p00, p10, p01, p11}
	var out [4]uint8
	alpha := 0.0
	for i, pixel := range pixels {
		alpha += float64(pixel[3]) * weights[i]
	}
	for c := 0; c < 3; c++ {
		premultiplied := 0.0
		for i, pixel := range pixels {
			premultiplied += float64(pixel[c]) * float64(pixel[3]) * weights[i]
		}
		if alpha > 0 {
			out[c] = uint8(clampInt32(int32(math.Round(premultiplied/alpha)), 0, 255))
		}
	}
	out[3] = uint8(clampInt32(int32(math.Round(alpha)), 0, 255))
	return out
}

// Transform is an affine map from source to destination coordinates:
// translate the origin to 0, scale, rotate (clockwise), translate to the
// destination.
type Transform struct {
	origin [2]float64
	dest   [2]float64
	cos    float64
	sin    float64
	scale  [2]float64
}

// NewTransform builds the map used by grpRotate.
func NewTransform(origin, dest [2]float64, degrees float64, scale [2]float64) Transform {
	radians := degrees * math.Pi / 180
	return Transform{origin: origin, dest: dest, cos: math.Cos(radians), sin: math.Sin(radians), scale: scale}
}

// Forward maps a source point to destination coordinates.
func (t Transform) Forward(x, y float64) (float64, float64) {
	x = (x - t.origin[0]) * t.scale[0]
	y = (y - t.origin[1]) * t.scale[1]
	return x*t.cos - y*t.sin + t.dest[0], x*t.sin + y*t.cos + t.dest[1]
}

// Inverse maps a destination point back to source coordinates.
func (t Transform) Inverse(x, y float64) (float64, float64) {
	x -= t.dest[0]
	y -= t.dest[1]
	rx := x*t.cos + y*t.sin
	ry := -x*t.sin + y*t.cos
	sx, sy := math.Inf(1), math.Inf(1)
	if t.scale[0] != 0 {
		sx = rx / t.scale[0]
	}
	if t.scale[1] != 0 {
		sy = ry / t.scale[1]
	}
	return sx + t.origin[0], sy + t.origin[1]
}

// isTranslation reports whether the map only moves the picture.
func (t Transform) isTranslation() bool {
	return t.sin == 0 && t.cos == 1 && t.scale == [2]float64{1, 1}
}

// Bounds is the destination bounding box of a source rectangle.
func (t Transform) Bounds(rect format.Rect) format.Rect {
	corners := [4][2]float64{
		{float64(rect.X), float64(rect.Y)},
		{float64(rect.Right()), float64(rect.Y)},
		{float64(rect.X), float64(rect.Bottom())},
		{float64(rect.Right()), float64(rect.Bottom())},
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, corner := range corners {
		x, y := t.Forward(corner[0], corner[1])
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}
	x0, y0 := math.Floor(minX), math.Floor(minY)
	x1, y1 := math.Ceil(maxX), math.Ceil(maxY)
	return format.NewRect(int32(x0), int32(y0), int32(x1-x0), int32(y1-y0))
}

// RotateBlit is grpRotate: it scales srcRect by scale (percent), rotates it
// by angle tenths of a degree clockwise around origin (source coordinates)
// and places that point at destOrigin, clipped to clip.
func (s *Surface) RotateBlit(src *Surface, srcRect format.Rect, origin, destOrigin [2]float64, clip format.Rect, angleTenths int32, scale [2]float64, opacity uint8, blend Blend) {
	transform := NewTransform(origin, destOrigin, float64(angleTenths)/10, [2]float64{scale[0] / 100, scale[1] / 100})
	s.DrawTransformed(src, srcRect, &transform, clip, opacity, blend)
}

// DrawTransformed draws srcRect of src through an affine transform.
func (s *Surface) DrawTransformed(src *Surface, srcRect format.Rect, transform *Transform, clip format.Rect, opacity uint8, blend Blend) {
	if src == nil {
		return
	}
	srcRect = srcRect.Intersect(src.Rect())
	if srcRect.Empty() || opacity == 0 {
		return
	}
	if transform.isTranslation() {
		dx, dy := transform.dest[0]-transform.origin[0], transform.dest[1]-transform.origin[1]
		ix, iy := int32(dx), int32(dy)
		if float64(ix) == dx && float64(iy) == dy {
			target := format.NewRect(srcRect.X+ix, srcRect.Y+iy, srcRect.W, srcRect.H).Intersect(clip)
			if !target.Empty() {
				source := format.NewRect(target.X-ix, target.Y-iy, target.W, target.H)
				s.Blit(src, source, target.X, target.Y, opacity, blend, nil)
			}
			return
		}
	}
	bounds := transform.Bounds(srcRect).Intersect(clip).Intersect(s.Rect())
	op := uint32(opacity)
	identity := transform.isTranslation()
	for ty := bounds.Y; ty < bounds.Bottom(); ty++ {
		for tx := bounds.X; tx < bounds.Right(); tx++ {
			fx, fy := transform.Inverse(float64(tx)+0.5, float64(ty)+0.5)
			var sp [4]uint8
			if identity {
				sx, sy := int32(math.Floor(fx)), int32(math.Floor(fy))
				if !srcRect.Contains(sx, sy) {
					continue
				}
				sp = src.Pixel(sx, sy)
			} else {
				if fx < float64(srcRect.X)-0.5 || fy < float64(srcRect.Y)-0.5 ||
					fx > float64(srcRect.Right())+0.5 || fy > float64(srcRect.Bottom())+0.5 {
					continue
				}
				sp = sampleBilinear(src, fx-0.5, fy-0.5, srcRect)
			}
			alpha := op
			if blend.usesMask() {
				alpha = alpha * uint32(sp[3]) / 255
			}
			if alpha == 0 {
				continue
			}
			at := s.at(tx, ty)
			combine(s.RGBA[at:at+4], sp, alpha, blend, op)
		}
	}
}

// grpMasks holds grpLoadMask surfaces per Graphics. Graphics has no mask
// field and its file must stay untouched, so the table lives beside it.
var grpMasks = make(map[*Graphics]map[int32]*Surface)

// SetGrpMask stores a mask surface under a mask number (grpLoadMask).
func (g *Graphics) SetGrpMask(index int32, surface *Surface) {
	masks, ok := grpMasks[g]
	if !ok {
		masks = make(map[int32]*Surface)
		grpMasks[g] = masks
	}
	masks[index] = surface
}

// GrpMask returns a stored mask surface.
func (g *Graphics) GrpMask(index int32) (*Surface, bool) {
	masks, ok := grpMasks[g]
	if !ok {
		return nil, false
	}
	surface, ok := masks[index]
	return surface, ok
}
