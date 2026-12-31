package vm

type advRevealLine struct {
	runes []rune
	positions []int32
}

func measureADVRevealLine(font *FontSystem, text string) advRevealLine {
	runes := []rune(text)
	positions := make([]int32, len(runes)+1)
	bitmap := font.Bitmap(text, font.Size)
	for i, ch := range runes {
		positions[i+1] = satAdd32(positions[i], font.GlyphAdvance(bitmap, ch, font.Size))
	}
	return advRevealLine{runes: runes, positions: positions}
}

type advRevealAnimation struct {
	progress uint32
	threshold uint32
	width uint32
	continuous, wipe, fade bool
}

func newADVRevealAnimation(text *TextSystem, lines []advRevealLine, width int32, elapsed uint32) advRevealAnimation {
	if !text.AnimationConfigured || text.RevealMS == 0 || elapsed >= text.RevealMS {
		return advRevealAnimation{}
	}
	a := advRevealAnimation{threshold: 64, width: uint32(max(width, 1)), wipe: text.AnimationMode == 0, fade: text.AnimationFade}
	a.continuous = a.wipe && a.fade && !text.AnimationSpaces
	var extent uint32
	for row, line := range lines {
		end := uint32(line.positions[len(line.positions)-1])
		if a.continuous {
			extent = uint32(row)*a.width + end
		} else {
			extent += end
		}
	}
	padding := uint32(64)
	if text.AnimationSpaces {
		padding += 64
	}
	extent = min(extent, ^uint32(0)-padding) + padding
	a.progress = uint32(uint64(elapsed)*uint64(extent)/uint64(text.RevealMS))
	return a
}

func (a *advRevealAnimation) nextLine(width int32) {
	a.threshold += uint32(width)
}

// In the PAL kernels each column within a line has a constant threshold.
// Merge equal adjacent columns so the renderer can reveal a cached glyph
// texture with cropped quads and avoid touching or uploading its pixels.
func (a advRevealAnimation) bands(row int, positions []int32, from, to int, effect int32) []TextRevealBand {
	var bands []TextRevealBand
	origin := positions[from]
	margin := int32(4)
	if !a.continuous && (effect < 0 || effect > 3) {
		margin = 0
	}
	for i := from; i < to; i++ {
		left, right := positions[i], positions[i+1]
		if i+1 == len(positions)-1 {
			if a.continuous {
				right = int32(a.width)
			} else {
				right = satAdd32(right, margin)
			}
		}
		// A glyph surface is bounded by the PAL logical canvas. The cap
		// also protects against oversized font measurements from scripts.
		right = min(right, satAdd32(origin, 16384))
		for x := left; x < right; x++ {
			threshold := a.threshold + uint32(left)
			if a.continuous {
				threshold = uint32(row)*a.width + uint32(x)
			} else if a.wipe {
				threshold += uint32(x-left)
			}
			opacity := revealBandOpacity(uint16(threshold), a.progress, a.fade)
			if opacity == 0 {
				continue
			}
			n := len(bands)
			if n != 0 && bands[n-1].Right == x-origin && bands[n-1].Opacity == opacity {
				bands[n-1].Right++
			} else {
				bands = append(bands, TextRevealBand{Left: x-origin, Right: x-origin+1, Opacity: opacity})
			}
		}
	}
	return bands
}

func revealBandOpacity(threshold uint16, progress uint32, fade bool) uint8 {
	if progress <= uint32(threshold) {
		return 0
	}
	if !fade {
		return 64
	}
	// PAL saturates the ramp start before adding its 64-column window.
	return uint8(min(64, progress-min(progress, 64)+64-uint32(threshold)))
}
