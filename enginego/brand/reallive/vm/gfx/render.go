package gfx

// Pixel rendering of object trees into a Surface: the Go counterpart of
// Object::render in the Rust reference (object.rs). The DrawOp path in
// graphics.go stays for hosts that only need descriptions; this path
// composites the actual pixels, including clipping, alpha, transforms and the
// colour pipeline.

import (
	"math"

	"kizuna/enginego/brand/reallive/format"
)

// imageSurfaceView wraps an image's pixels as a Surface without copying:
// drawing only reads the source.
func imageSurfaceView(image format.Image) *Surface {
	surface := &Surface{
		Width:  int32(image.Width),
		Height: int32(image.Height),
		RGBA:   image.Pixels,
	}
	if len(surface.RGBA) < int(surface.Width)*int(surface.Height)*4 {
		// A malformed image must not make the renderer read out of bounds.
		return NewSurface(surface.Width, surface.Height)
	}
	return surface
}

// ownClippedRegion limits a pattern rectangle by an object's own clip, which
// is expressed relative to the pattern. An empty result means nothing shows.
func ownClippedRegion(rect format.Rect, own *format.Rect) format.Rect {
	if own == nil || rect.Empty() {
		return rect
	}
	x1 := max32(rect.X+own.X, rect.X)
	y1 := max32(rect.Y+own.Y, rect.Y)
	x2 := min32(rect.X+rect.W-1, x1+own.W-1)
	y2 := min32(rect.Y+rect.H-1, y1+own.H-1)
	if x2 < x1 || y2 < y1 {
		return format.Rect{}
	}
	return format.NewRect(x1, y1, x2-x1+1, y2-y1+1)
}

// Render draws the object onto dst. parent is the combined parameters of the
// enclosing parent object, or nil at the top level.
func (o *Object) Render(dst *Surface, ctx *RenderContext, parent *ObjectParams) {
	o.renderAt(dst, ctx, parent, [2]int32{})
}

// renderAt is Render with a draw offset applied to the top-level object (the
// shake offset of draw_objects_offset). Children inherit it through the
// parent's combined position.
func (o *Object) renderAt(dst *Surface, ctx *RenderContext, parent *ObjectParams, offset [2]int32) {
	if dst == nil || ctx == nil {
		return
	}
	p := &o.Params
	if !p.Visible || o.Data == nil {
		return
	}
	px, py := int32(0), int32(0)
	parentAlpha := int32(255)
	parentScale := [2]float64{1, 1}
	if parent != nil {
		adjustX, adjustY := parent.AdjustSum()
		px, py = parent.X+adjustX, parent.Y+adjustY
		parentAlpha = parent.ComputedAlpha()
		parentScale[0], parentScale[1] = parent.Scale()
	} else {
		px, py = offset[0], offset[1]
	}
	alpha := p.ComputedAlpha() * parentAlpha / 255
	clip := o.renderClip(ctx.Screen, parent, px, py)
	switch o.Data.Kind {
	case ObjectDataRect:
		// A filter: shade what lies beneath.
		area := format.NewRect(o.Data.Rect.X+px, o.Data.Rect.Y+py, o.Data.Rect.W, o.Data.Rect.H).
			Intersect(clip)
		if !area.Empty() && p.HasEffects() {
			opacity := uint8(clampInt32(alpha, 0, 255))
			params := *p
			dst.mapPixels(area, opacity, func(rgb [3]uint8) [3]uint8 {
				shaded := params.Shade([4]uint8{rgb[0], rgb[1], rgb[2], 255})
				return [3]uint8{shaded[0], shaded[1], shaded[2]}
			})
		}
	case ObjectDataParent:
		combined := *p
		combined.X += px
		combined.Y += py
		combined.Alpha = alpha
		combined.AdjustAlpha = fullAdjustAlpha()
		for _, child := range o.Data.Children {
			if child != nil {
				child.renderAt(dst, ctx, &combined, [2]int32{})
			}
		}
	case ObjectDataDigits:
		adjustX, adjustY := p.AdjustSum()
		x := p.X + adjustX + px
		y := p.Y + adjustY + py
		image := ctx.objectImage(o.Data.Image)
		for _, pattern := range DigitPatterns(&p.Digits) {
			region := RegionOf(image, pattern)
			if pattern >= 0 {
				o.drawRegion(dst, image, region, [2]int32{x, y}, [2]int32{},
					alpha, clip, parentScale)
			}
			if p.Digits.Space > 0 {
				x += p.Digits.Space
			} else {
				x += region.Rect.W
			}
		}
	case ObjectDataDrift:
		o.renderDrift(dst, ctx.objectImage(o.Data.Image), ctx, alpha, clip, [2]int32{px, py})
	case ObjectDataText:
		// Glyphs are the host's job: collect the draw data instead.
		if alpha <= 0 {
			return
		}
		adjustX, adjustY := p.AdjustSum()
		draw := RenderTextObject(&p.Text, ctx.Colours)
		draw.X = p.X + adjustX + px
		draw.Y = p.Y + adjustY + py
		scaleX, scaleY := p.Scale()
		draw.ScaleX = scaleX * parentScale[0]
		draw.ScaleY = scaleY * parentScale[1]
		draw.Rotation = float64(p.Rotation) / 10
		draw.Alpha = clampInt32(alpha, 0, 255)
		ctx.Text = append(ctx.Text, draw)
	case ObjectDataFile, ObjectDataGan:
		pattern, frameOffset, frameAlpha := o.CurrentFrame(ctx.Now)
		if pattern < 0 {
			return
		}
		pattern += max32(p.Button.State, 0) * boolToInt32(p.Button.IsButton != 0)
		alpha = alpha * clampInt32(frameAlpha, 0, 255) / 255
		region := RegionOf(o.Data.Image, pattern)
		adjustX, adjustY := p.AdjustSum()
		position := [2]int32{
			p.X + adjustX + px + frameOffset[0],
			p.Y + adjustY + py + frameOffset[1],
		}
		o.drawRegion(dst, ctx.objectImage(o.Data.Image), region, position, region.Origin,
			alpha, clip, parentScale)
	}
}

// ChildButtonBounds uses the same transform and clip as the pixel renderer.
// The normal pattern fixes the hit area while hover and press art changes.
func (o *Object) ChildButtonBounds(now uint64, colours [][3]uint8, screen format.Rect, parent *ObjectParams) format.Rect {
	ax, ay := parent.AdjustSum()
	px, py := parent.X+ax, parent.Y+ay
	clip := o.renderClip(screen, parent, px, py).Intersect(screen)

	var region format.Region
	var frameOffset [2]int32
	switch {
	case o.Data != nil && (o.Data.Kind == ObjectDataFile || o.Data.Kind == ObjectDataGan):
		pattern, offset, _ := o.CurrentFrame(now)
		region = RegionOf(o.Data.Image, pattern)
		frameOffset = offset
	case o.Data != nil && o.Data.Kind == ObjectDataText:
		width, height := textDimensions(&o.Params.Text)
		region.Rect = format.NewRect(0, 0, width, height)
	default:
		return o.Bounds(now, colours, [2]int32{px, py}).Intersect(clip)
	}

	ax, ay = o.Params.AdjustSum()
	position := [2]int32{px + o.Params.X + ax + frameOffset[0], py + o.Params.Y + ay + frameOffset[1]}
	sx, sy := parent.Scale()
	source, transform, ok := o.regionGeometry(region, position, region.Origin, [2]float64{sx, sy})
	if !ok {
		return format.Rect{}
	}
	return transform.Bounds(source).Intersect(clip)
}

// drawRegion draws one pattern with the object's transform and colour
// pipeline (blit_region in the reference).
func (o *Object) drawRegion(dst *Surface, image format.Image, region format.Region, position, patternOrigin [2]int32, alpha int32, clip format.Rect, parentScale [2]float64) {
	if alpha <= 0 {
		return
	}
	srcRect, transform, ok := o.regionGeometry(region, position, patternOrigin, parentScale)
	if !ok {
		return
	}
	source := imageSurfaceView(image)
	blend := BlendMask
	switch o.Params.Composite {
	case 1:
		blend = BlendMaskAdd
	case 2:
		blend = BlendMaskSub
	}
	opacity := uint8(clampInt32(alpha, 0, 255))
	if o.Params.HasEffects() {
		params := o.Params
		drawTransformedShaded(dst, source, srcRect, &transform, clip, opacity, blend, params.Shade)
		return
	}
	dst.DrawTransformed(source, srcRect, &transform, clip, opacity, blend)
}

// regionGeometry is the source rectangle and affine map of a pattern: the
// object's origin (or the pattern's) is placed at its position and scaling
// and rotation happen around origin plus rep origin.
func (o *Object) regionGeometry(region format.Region, position, patternOrigin [2]int32, parentScale [2]float64) (format.Rect, Transform, bool) {
	p := &o.Params
	// Own clipping is expressed relative to the pattern.
	rect := ownClippedRegion(region.Rect, p.OwnClip)
	if rect.Empty() {
		return format.Rect{}, Transform{}, false
	}
	anchor := patternOrigin
	if p.Origin != [2]int32{} {
		anchor = p.Origin
	}
	scaleX, scaleY := p.Scale()
	scale := [2]float64{scaleX * parentScale[0], scaleY * parentScale[1]}
	pivot := [2]int32{anchor[0] + p.RepOrigin[0], anchor[1] + p.RepOrigin[1]}
	// Pattern-local coordinates become bitmap coordinates by adding the
	// region's top-left corner.
	origin := [2]float64{float64(pivot[0] + rect.X), float64(pivot[1] + rect.Y)}
	dest := [2]float64{
		float64(position[0] + pivot[0] - anchor[0]),
		float64(position[1] + pivot[1] - anchor[1]),
	}
	return rect, NewTransform(origin, dest, float64(p.Rotation)/10, scale), true
}

// renderDrift draws the particles of a drift object.
func (o *Object) renderDrift(dst *Surface, image format.Image, ctx *RenderContext, alpha int32, clip format.Rect, offset [2]int32) {
	if alpha <= 0 {
		return
	}
	source := imageSurfaceView(image)
	opacity := uint8(clampInt32(alpha, 0, 255))
	for _, particle := range o.driftParticles(ctx.Now, offset) {
		region := RegionOf(image, particle.Pattern)
		if region.Rect.Empty() {
			continue
		}
		transform := NewTransform(
			[2]float64{},
			[2]float64{
				float64(particle.X - region.Rect.X),
				float64(particle.Y - region.Rect.Y),
			},
			0,
			[2]float64{1, 1},
		)
		dst.DrawTransformed(source, region.Rect, &transform, clip, opacity, BlendMask)
	}
}

// drawTransformedShaded is DrawTransformed with a colour pipeline applied to
// every sampled source pixel before it is blended.
func drawTransformedShaded(dst, src *Surface, srcRect format.Rect, transform *Transform, clip format.Rect, opacity uint8, blend Blend, shade func([4]uint8) [4]uint8) {
	if src == nil {
		return
	}
	srcRect = srcRect.Intersect(src.Rect())
	if srcRect.Empty() || opacity == 0 {
		return
	}
	bounds := transform.Bounds(srcRect).Intersect(clip).Intersect(dst.Rect())
	op := uint32(opacity)
	identity := transform.isTranslation()
	for ty := bounds.Y; ty < bounds.Bottom(); ty++ {
		for tx := bounds.X; tx < bounds.Right(); tx++ {
			fx, fy := transform.Inverse(float64(tx)+0.5, float64(ty)+0.5)
			var pixel [4]uint8
			if identity {
				sx, sy := int32(math.Floor(fx)), int32(math.Floor(fy))
				if !srcRect.Contains(sx, sy) {
					continue
				}
				pixel = src.Pixel(sx, sy)
			} else {
				if fx < float64(srcRect.X)-0.5 || fy < float64(srcRect.Y)-0.5 ||
					fx > float64(srcRect.Right())+0.5 || fy > float64(srcRect.Bottom())+0.5 {
					continue
				}
				pixel = sampleBilinear(src, fx-0.5, fy-0.5, srcRect)
			}
			pixel = shade(pixel)
			alpha := op
			if blend.usesMask() {
				alpha = alpha * uint32(pixel[3]) / 255
			}
			if alpha == 0 {
				continue
			}
			at := dst.at(tx, ty)
			combine(dst.RGBA[at:at+4], pixel, alpha, blend, op)
		}
	}
}
