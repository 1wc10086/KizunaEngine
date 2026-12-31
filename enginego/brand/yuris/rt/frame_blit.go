package rt

import "math"

// drawSurface keeps clipping and sampling out of the blend loop. With point
// sampling only the horizontal source byte offsets need a temporary table;
// natural-size layers do not allocate one at all.
func (r *renderCtx) drawSurface(dst, src *rsSurface, layer *Layer, mask *rsSurface, fade, ta float64, transition bool) {
	r.drawSurfaceWithMaskTransform(dst, src, layer, mask, fade, ta, transition, 0)
}

func (r *renderCtx) drawSurfaceWithMaskTransform(dst, src *rsSurface, layer *Layer, mask *rsSurface, fade, ta float64, transition bool, transform TransitionMaskTransform) {
	if !rsSurfaceValid(src) || !rsSurfaceValid(dst) {
		return
	}
	baseW, baseH := src.w, src.h
	if size := layer.ImageSize(); size != nil {
		if size.Width != 0 {
			baseW = int(size.Width)
		}
		if size.Height != 0 {
			baseH = int(size.Height)
		}
	}
	sx, sy := layer.AffineScale()
	w := int(math.Round(float64(baseW) * sx))
	h := int(math.Round(float64(baseH) * sy))
	x, y := int(math.Round(layer.Transform.X)), int(math.Round(layer.Transform.Y))
	flipX, flipY := w < 0, h < 0
	if flipX {
		x += w
		w = -w
	}
	if flipY {
		y += h
		h = -h
	}
	if w <= 0 || h <= 0 {
		return
	}
	x0, y0 := max(0, x), max(0, y)
	x1, y1 := min(dst.w, x+w), min(dst.h, y+h)
	if clip := layer.Clip; clip != nil {
		if clip.Width <= 0 || clip.Height <= 0 {
			return
		}
		x0, y0 = max(x0, int(clip.X)), max(y0, int(clip.Y))
		x1 = int(min(int64(x1), clip.X+clip.Width))
		y1 = int(min(int64(y1), clip.Y+clip.Height))
	}
	if x0 >= x1 || y0 >= y1 {
		return
	}

	a := int32(layer.Alpha)
	alpha := min(max(a, 0), 255)
	mode := layer.Blend.EngineEffective()
	var maskAlpha [256]int32
	masked := transition && rsSurfaceValid(mask)
	if transition {
		// Pass1 uses A/256 rather than the fixed pipeline's uint8 clamp.
		alpha = pscLayerAlpha8(a)
		if masked {
			for value := range maskAlpha {
				red := value
				if transform&MaskReverse != 0 {
					red = 255 - red
				}
				cov := (fade - 0.5*float64(red+1)/256) * ta
				maskAlpha[value] = mulAlpha8(alpha, int32(math.Round(min(max(cov, 0), 1)*255)))
			}
			// Constant coverage means no mask sampling, not a different blend
			// mode: the shader's source color must still bypass modulation.
			if maskAlpha[0] == maskAlpha[255] {
				alpha, masked = maskAlpha[0], false
			}
		} else {
			cov := min(max(fade*ta, 0), 1)
			alpha = mulAlpha8(alpha, int32(math.Round(cov*255)))
		}
	}
	// Modes such as Screen use source color even at zero alpha. Only skip
	// zero coverage for modes whose color equation is then the identity.
	if alpha == 0 && (mode == BlendNormal || mode == BlendAdd || mode == BlendSubtract) {
		return
	}

	width := x1 - x0
	if !masked && mode == BlendNormal && w == src.w && h == src.h && !flipX && !flipY {
		for dy := y0; dy < y1; dy++ {
			si := ((dy-y)*src.w + x0 - x) * 4
			di := (dy*dst.w + x0) * 4
			srow := src.pix[si : si+width*4]
			drow := dst.pix[di : di+width*4]
			if alpha == 255 && src.opaque {
				copy(drow, srow)
				continue
			}
			for i := 0; i < len(drow); i += 4 {
				a8 := int32(srow[i+3])
				if alpha != 255 {
					a8 = mulAlpha8(a8, alpha)
				}
				blendNormalRGB(drow, i, srow, i, a8)
			}
		}
		return
	}

	// These tables are proportional to the clipped window, not the untrusted
	// destination dimensions. Reuse them across layer draws within the composer.
	cols := drawColumns(&r.c.drawCols, width, x0-x, w, src.w, flipX)
	maskFlipX := flipX != (transform&MaskFlipX != 0)
	maskFlipY := flipY != (transform&MaskFlipY != 0)
	var maskCols []int
	if masked {
		maskCols = drawColumns(&r.c.maskCols, width, x0-x, w, mask.w, maskFlipX)
	}
	for dy := y0; dy < y1; dy++ {
		si := pointSample(dy-y, h, src.h, flipY) * src.w * 4
		di := (dy*dst.w + x0) * 4
		srow := src.pix[si : si+src.w*4]
		drow := dst.pix[di : di+width*4]
		var mrow []byte
		if masked {
			mi := pointSample(dy-y, h, mask.h, maskFlipY) * mask.w * 4
			mrow = mask.pix[mi : mi+mask.w*4]
		}
		for col, i := range cols {
			layerAlpha := alpha
			if masked {
				layerAlpha = maskAlpha[mrow[maskCols[col]]]
			}
			a8 := mulAlpha8(int32(srow[i+3]), layerAlpha)
			j := col * 4
			if mode == BlendNormal {
				blendNormalRGB(drow, j, srow, i, a8)
			} else {
				r, g, b, _ := blendPixelWithStage(int32(drow[j]), int32(drow[j+1]), int32(drow[j+2]), int32(drow[j+3]),
					int32(srow[i]), int32(srow[i+1]), int32(srow[i+2]), a8, alpha, mode, transition)
				drow[j], drow[j+1], drow[j+2] = r, g, b
			}
		}
	}
}

func drawColumns(buf *[]int, n, start, dest, source int, flip bool) []int {
	if cap(*buf) < n {
		*buf = make([]int, n)
	}
	cols := (*buf)[:n]
	for i := range cols {
		cols[i] = pointSample(start+i, dest, source, flip) * 4
	}
	return cols
}

// Nearest uses pixel centers (D3D9 point sampling), independently for the
// source image and its mask. The intermediate products also fit on 32-bit hosts.
func pointSample(pos, dest, source int, flip bool) int {
	if flip {
		pos = dest - 1 - pos
	}
	if dest == source {
		return pos
	}
	return int(((2*int64(pos) + 1) * int64(source)) / (2 * int64(dest)))
}

func mulAlpha8(value, alpha int32) int32 { return (value*alpha + 127) / 255 }

// The screen and the completed offscreen group are both opaque. Alpha is
// not re-used as a blend factor inside the pass, so only RGB needs blending.
func blendNormalRGB(dst []byte, i int, src []byte, j int, a int32) {
	if a == 0 {
		return
	}
	inv := 255 - a
	dst[i] = byte((int32(src[j])*a + int32(dst[i])*inv + 127) / 255)
	dst[i+1] = byte((int32(src[j+1])*a + int32(dst[i+1])*inv + 127) / 255)
	dst[i+2] = byte((int32(src[j+2])*a + int32(dst[i+2])*inv + 127) / 255)
}
