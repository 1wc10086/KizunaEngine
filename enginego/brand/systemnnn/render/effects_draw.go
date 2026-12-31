package render

// drawEffect renders one known effect slot. The reference dispatches the
// large families first and then falls through to a shared "ordinary picture
// plus optional post pass" chain; keeping that structure makes the layer
// ordering and the saved-screen reads identical.
func drawEffect(out *Surface, layers *[32]Layer, slot uint, saved *Surface, background bool,
	animation AnimationTexture, animationOff, speaking bool) error {
	l := &layers[slot]
	if geometryEffect(l.Effect) {
		geometry(out, l, background)
		return nil
	}
	switch l.Effect {
	case 0:
		ordinary(out, l, background)
		return nil
	case 12, 14, 57:
		ordinary(out, l, background)
		fallingSprites(out, l, animation)
		return nil
	case 15:
		ordinary(out, l, background)
		sunRays(out, l)
		return nil
	case 18:
		ordinary(out, l, background)
		shake(out, l)
		return nil
	case 19:
		bufferAnimation(out, layers, l)
		return nil
	case 26:
		ordinary(out, l, background)
		rememberedEdges(out, l)
		return nil
	case 27, 108:
		wanderingSprites(out, l)
		return nil
	case 28:
		ordinary(out, l, background)
		circularMask(out, l)
		return nil
	case 32:
		ordinary(out, l, background)
		meltDown(out, l)
		return nil
	case 33:
		ordinary(out, l, background)
		relief(out, l)
		return nil
	case 36:
		stretch(out, l)
		return nil
	case 39:
		ordinary(out, l, background)
		scrollingPicture(out, l)
		return nil
	case 42:
		ordinary(out, l, background)
		sparkles(out, l, animation)
		return nil
	case 48:
		bossDeath(out, l)
		return nil
	case 51:
		ordinary(out, l, background)
		sunFlare(out, l)
		return nil
	case 59:
		simpleLayerWipe(out, layers, slot, saved)
		return nil
	case 63:
		spriteAnimation(out, l)
		return nil
	case 68:
		ordinary(out, l, background)
		curtain(out, l)
		return nil
	case 69:
		ripple(out, layers, slot, saved)
		return nil
	case 70:
		petals(out, l)
		return nil
	case 72:
		camouflage(out, l)
		return nil
	case 75:
		once(out, l, background)
		return nil
	case 76:
		slashBlur(out, l)
		return nil
	case 78:
		dualMask(out, layers, slot)
		return nil
	case 79:
		fullAnimation(out, l, animation)
		return nil
	case 80:
		staffRoll(out, l, slot, animation)
		return nil
	case 82:
		clouds(out, l)
		return nil
	case 83:
		ordinary(out, l, background)
		shore(out, l)
		return nil
	case 84:
		fusuma(out, layers, l)
		return nil
	case 85:
		ordinary(out, l, background)
		speedStreaks(out, l)
		return nil
	case 90:
		characterFlash(out, l)
		return nil
	case 91:
		waterfall(out, layers, slot)
		return nil
	case 92:
		sway(out, layers, slot)
		return nil
	case 93:
		grass(out, layers, slot)
		return nil
	case 96:
		rainbow(out, l)
		return nil
	case 97:
		bathWindow(out, l)
		return nil
	case 98:
		faceAnimation(out, layers, slot, speaking)
		return nil
	case 101:
		movingMaskWipe(out, layers, slot, saved)
		return nil
	case 103:
		ordinary(out, l, background)
		target(out, l)
		return nil
	case 104:
		spiralSprites(out, l)
		return nil
	case 105:
		movieWarp(out, l)
		return nil
	case 107:
		characterRaster(out, l)
		return nil
	case 111:
		swimmingFish(out, l)
		return nil
	case 120:
		colorBalance(out, l)
		return nil
	case 121:
		dualMask(out, layers, slot)
		return nil
	case 130:
		psychedelic(out, l)
		return nil
	case 132:
		charaBure(out, l, slot)
		return nil
	case 133:
		sentence(out, l)
		return nil
	case 137:
		externalAnimation(out, l, background, animation, animationOff)
		return nil
	}
	if ordinaryEffect(l.Effect) {
		ordinary(out, l, background)
	}
	switch {
	case l.Effect == 81:
		shards(out, l)
	case l.Effect == 67:
		perspective(out, l)
	case l.Effect == 60:
		maskWipe(out, layers, slot, saved)
	case l.Effect == 55:
		oldFilm(out, l)
	case l.Effect == 109:
		oldLamp(out, l)
	case l.Effect == 23:
		raster(out, l)
	case l.Effect == 22:
		kagerou(out, l)
	case l.Effect == 24:
		water(out, l)
	case l.Effect == 86:
		zantetsu(out, l)
	case l.Effect == 123:
		maskAppear(out, layers, slot)
	case l.Effect == 37 || l.Effect == 122:
		zoomIn(out, l, l.Effect == 122)
	case l.Effect == 110:
		charaGhost(out, l)
	case l.Effect == 71:
		oldFireflies(out, l)
	case l.Effect == 13:
		rain(out, l)
	case l.Effect == 106:
		charaNoise(out, l)
	case l.Effect == 138:
		fireflies(out, l)
	case l.Effect == 29:
		suna(out, l)
	case l.Effect == 56:
		rain2(out, l)
	case l.Effect == 102:
		rain4(out, l)
	case l.Effect == 140:
		turnNew(out, l)
	case l.Effect == 64:
		turn(out, l)
	case l.Effect == 40:
		change(out, layers, slot)
	case l.Effect == 112:
		metal(out, l)
	case l.Effect == 139:
		charaMosaic(out, l)
	case l.Effect == 136:
		taclip(out, l)
	case l.Effect == 77 || l.Effect == 125 || l.Effect == 126:
		size := blurSize(l)
		if l.Effect == 77 {
			blurScreenPicture(out, l, size[0], size[1])
		} else {
			cache := l.Effect == 126 && background && l.EffectState != nil && l.Count >= duration(l)
			blurCharacter(out, l, size[0], size[1], l.Effect == 126, cache)
		}
	case l.Effect == 74:
		bura(out, l)
	case l.Effect == 20:
		var add [3]int
		for i := 0; i < 3; i++ {
			add[i] = interpolate(l, 0, param(l, i+1), param(l, 4), param(l, 5))
		}
		screenAdd(out, add, 0, out.Height)
	case l.Effect == 43:
		mosaicEffect(out, l)
	case l.Effect == 50:
		gradientEffect(out, l)
	case l.Effect == 31:
		contrastEffect(out, l)
	case l.Effect == 128 || l.Effect == 129:
		greyEffect(out, l)
	case l.Effect == 124 || l.Effect == 127:
		sepiaEffect(out, l)
	case l.Effect == 131:
		channelAddEffect(out, l)
	case l.Effect == 62 || l.Effect == 119:
		splineMoveEffect(out, l, background)
	case l.Effect == 94:
		wrapScrollEffect(out, l)
	default:
		return errUnsupportedEffect(l.Effect)
	}
	return nil
}

// ordinaryEffect lists the effects whose only base pass is the plain picture
// before their post pass.
func ordinaryEffect(e int) bool {
	switch e {
	case 13, 20, 22, 23, 24, 29, 31, 43, 50, 55, 71, 74, 128, 129:
		return true
	}
	return false
}
