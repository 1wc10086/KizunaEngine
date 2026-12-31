package session

import (
	"image"
	"image/color"
	"image/draw"

	res "kizuna/enginego/brand/fvp/resource"
)

type textSurfaceStamp struct {
	revision uint64
	visible  int
	image    *res.Image
	content  image.Rectangle
}

func (s *Session) updateTextSurfacesLocked() {
	w := s.world
	if s.fonts == nil || len(s.fonts.sources) == 0 {
		return
	}
	for slot, text := range w.Texts {
		if text == nil {
			continue
		}
		text.Reflow()
		stamp := &s.textSurfaces[slot]
		graph := w.Graphs.Get(4064 + slot)
		if stamp.revision == text.VisualRevision && stamp.visible == text.VisibleRunes && stamp.image == graph.Image {
			continue
		}
		stamp.revision, stamp.visible = text.VisualRevision, text.VisibleRunes
		if text.W <= 0 || text.H <= 0 || text.VisibleRunes <= 0 {
			if stamp.image != nil && graph.Image == stamp.image {
				graph.Unload()
			}
			stamp.image = nil
			stamp.content = image.Rectangle{}
			continue
		}
		width, height := int(text.W), int(text.H)
		// The original buffer clips the text. Cap dirty surfaces to the
		// largest supported viewport to avoid oversized script allocations.
		width, height = min(width, 2048), min(height, 2048)
		dst := stamp.image
		if dst == nil || dst.Width != width || dst.Height != height {
			dst = &res.Image{Width: width, Height: height, RGBA: make([]byte, width*height*4)}
		} else {
			// Only the last ink rectangle can have nontransparent pixels.
			for y := stamp.content.Min.Y; y < stamp.content.Max.Y; y++ {
				row := y * width * 4
				clear(dst.RGBA[row+stamp.content.Min.X*4 : row+stamp.content.Max.X*4])
			}
		}
		canvas := &image.NRGBA{Pix: dst.RGBA, Stride: width*4, Rect: image.Rect(0, 0, width, height)}
		var ink image.Rectangle
		style := text.Style
		fg, stroke, shadow := uniformColor(style.Color1), uniformColor(style.Color2), uniformColor(style.Color3)
		var visible = text.VisibleRunes
		for _, line := range text.ContentLines {
			if visible <= 0 {
				break
			}
			for _, glyph := range line.Glyphs {
				if glyph.BaseEnd > visible {
					break
				}
				if glyph.Gaiji != "" {
					ink = ink.Union(s.drawGaiji(canvas, glyph, fg))
				} else {
					ink = ink.Union(s.drawGlyph(canvas, glyph.Rune, glyph.X, glyph.Y, line.StyleFont, line.Size,
						style.OutlineSize, style.ShadowDist, fg, stroke, shadow))
				}
			}
			for _, ruby := range line.RubyRuns {
				if ruby.BaseEnd <= visible {
					for _, ch := range ruby.Text {
						ink = ink.Union(s.drawGlyph(canvas, ch, ruby.X, ruby.Y, ruby.Font, ruby.Size, ruby.Outline,
							style.ShadowDist, fg, stroke, shadow))
					}
				}
			}
			for range line.Text {
				visible--
			}
		}
		graph.LoadFromImage(dst)
		graph.SetDisplaySize(int(text.W), int(text.H))
		graph.OffsetX, graph.OffsetY = uint16(text.OffsetX), uint16(text.OffsetY)
		stamp.image = dst
		stamp.content = ink.Intersect(canvas.Rect)
	}
}

func uniformColor(argb uint32) *image.Uniform {
	c := res.ColorItemFromUint32(argb)
	return image.NewUniform(color.NRGBA(c))
}

func (s *Session) drawGlyph(dst *image.NRGBA, ch rune, x, baseline, fontID, size, outline, shadow int32,
	fg, stroke, shade *image.Uniform) image.Rectangle {
	eff := res.EffectiveTextFontSize(float32(size), outline, shadow)
	mask, bounds := s.fonts.mask(fontID, ch, eff)
	if mask == nil {
		mask, bounds = s.fonts.mask(fontID, '□', eff)
		if mask == nil {
			return image.Rectangle{}
		}
	}
	target := bounds.Add(image.Pt(int(x), int(baseline)))
	ink := target
	if distance := int(shadow+3)/4; distance > 0 {
		shadowRect := target.Add(image.Pt(distance, distance))
		draw.DrawMask(dst, shadowRect, shade, image.Point{}, mask, image.Point{}, draw.Over)
		ink = ink.Union(shadowRect)
	}
	if radius := int(outline+3)/4; radius > 0 {
		ink = ink.Union(target.Inset(-radius))
		for y := -radius; y <= radius; y++ {
			for x := -radius; x <= radius; x++ {
				if x*x+y*y <= radius*radius {
					draw.DrawMask(dst, target.Add(image.Pt(x, y)), stroke, image.Point{}, mask, image.Point{}, draw.Over)
				}
			}
		}
	}
	draw.DrawMask(dst, target, fg, image.Point{}, mask, image.Point{}, draw.Over)
	return ink
}

func (s *Session) drawGaiji(dst *image.NRGBA, glyph res.TextGlyph, fg *image.Uniform) image.Rectangle {
	if s.world.Gaiji == nil {
		return image.Rectangle{}
	}
	graph, ok := s.world.Gaiji.GetTexture(glyph.Gaiji, glyph.GaijiSize)
	if !ok || graph.Image == nil {
		return image.Rectangle{}
	}
	picture := graph.Image
	mask := &image.NRGBA{Pix: picture.RGBA, Stride: picture.Width * 4, Rect: image.Rect(0, 0, picture.Width, picture.Height)}
	rect := mask.Bounds().Add(image.Pt(int(glyph.X), int(glyph.Y)-picture.Height))
	draw.DrawMask(dst, rect, fg, image.Point{}, mask, image.Point{}, draw.Over)
	return rect
}
