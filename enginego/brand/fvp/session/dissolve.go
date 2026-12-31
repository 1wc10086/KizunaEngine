package session

import fvpres "kizuna/enginego/brand/fvp/resource"

func wipesPreviousFrame(kind fvpres.DissolveType) bool {
	return kind == fvpres.DissolveMaskFadeIn || kind == fvpres.DissolveMaskFadeInOut
}

// A mask wipe uses the last displayed frame for its entire lifetime. The
// serial distinguishes consecutive transitions using the same mask.
func (s *Session) captureMaskFrameLocked(size int) {
	motion := s.world.Motion
	if motion == nil || !wipesPreviousFrame(fvpres.DissolveType(motion.Dissolve.Type)) {
		s.maskFrame = nil
		return
	}
	serial := motion.Dissolve.Serial
	if s.maskFrame != nil && s.maskSerial == serial {
		return
	}
	s.maskFrame = nil
	if len(s.framePixels) == size {
		s.maskFrame = append([]byte(nil), s.framePixels...)
		s.maskSerial = serial
	}
}

func (s *Session) applyDissolveLocked(pixels []byte, width, height int) {
	motion, colors := s.world.Motion, s.world.Colors
	if motion == nil || colors == nil {
		return
	}
	dissolve := motion.Dissolve
	kind := fvpres.DissolveType(dissolve.Type)
	switch kind {
	case fvpres.DissolveStatic, fvpres.DissolveColoredFadeIn, fvpres.DissolveColoredFadeOut:
		blendOverlay(pixels, colors.GetEntry(uint8(dissolve.ColorID)), dissolve.Alpha)
	case fvpres.DissolveMaskFadeIn, fvpres.DissolveMaskFadeInOut, fvpres.DissolveMaskFadeOut:
		if graph := motion.DissolveMask; graph != nil && graph.Image != nil {
			s.applyMaskLocked(pixels, width, height, graph.Image, kind, dissolve.Alpha)
		}
	}
	overlay := motion.Dissolve2
	blendOverlay(pixels, colors.GetEntry(uint8(overlay.ColorID)), overlay.Alpha)
}

func blendOverlay(pixels []byte, color fvpres.ColorItem, alpha float32) {
	if alpha <= 0 || color.A == 0 {
		return
	}
	rgba := [4]byte{color.R, color.G, color.B, color.A}
	weight := int(alpha*255 + 0.5)
	for i := 0; i < len(pixels); i += 4 {
		blitPixel(pixels, i, rgba[:], 0, weight, false)
	}
}

func (s *Session) applyMaskLocked(pixels []byte, width, height int, mask *fvpres.Image,
	kind fvpres.DissolveType, alpha float32) {
	wipe := wipesPreviousFrame(kind)
	if wipe && len(s.maskFrame) != len(pixels) {
		return
	}
	// Wait=4 alpha-tests the mask for a hard edge. Wait=5/6 use the
	// reference 510-step ramp to soften the edge across two mask ranges.
	var opacity [256]int
	phase := int(alpha*510 + 0.5)
	for a := range opacity {
		if kind == fvpres.DissolveMaskFadeIn {
			if a >= int((1-alpha)*255) {
				opacity[a] = 255
			}
		} else {
			opacity[a] = min(255, max(0, a+phase-255))
		}
	}
	var black = [4]byte{0, 0, 0, 255}
	for y := 0; y < height; y++ {
		row := y * mask.Height / height * mask.Width
		for x := 0; x < width; x++ {
			i := (y*width + x) * 4
			m := (row + x*mask.Width/width) * 4
			weight := opacity[mask.RGBA[m+3]]
			if wipe {
				blitPixel(pixels, i, s.maskFrame, i, weight, false)
			} else {
				blitPixel(pixels, i, black[:], 0, weight, false)
			}
		}
	}
}
