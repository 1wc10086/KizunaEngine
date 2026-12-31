package session

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/stage"
)

type effectSurfaces struct {
	after                     string
	beforeRaster, afterRaster *image.RGBA
	mosaic                    string
	mosaicStep                int
}

func (s *Session) releasedEffects() {
	if key := s.effectPixels.after; key != "" {
		delete(s.generated, key)
		s.render.Forget(key)
	}
	if key := s.effectPixels.mosaic; key != "" {
		delete(s.generated, key)
		s.render.Forget(key)
	}
	s.effectPixels = effectSurfaces{}
	s.effectStep = -1
}

func (s *Session) effectImage(img image.Image) string {
	s.generatedID++
	key := fmt.Sprintf("#effect-%d", s.generatedID)
	s.generated[key] = img
	return key
}

func textureScene(key string, clear uint32) stage.Scene {
	return stage.Scene{Clear: clear, Layers: []stage.Layer{stage.Sprite(key, 0, 0)}}
}

func (s *Session) isOpaqueBackdrop(scene stage.Scene) bool {
	if len(scene.Layers) != 1 {
		return false
	}
	l := scene.Layers[0]
	if l.X != 0 || l.Y != 0 || l.Opacity != 255 || !l.Clip.Empty() || !l.Source.Empty() {
		return false
	}
	img, err := s.render.Image(l.Asset)
	if err != nil {
		return false
	}
	b := img.Bounds()
	if b.Dx() != stage.Width || b.Dy() != stage.Height {
		return false
	}
	// MOFUKUDUMA's full-screen PRS is the resource decoder's three-channel
	// image.RGBA; real alpha PRS is NRGBA and takes the flattening path.
	_, ok := img.(*image.RGBA)
	return ok
}

func (s *Session) fadeScreen(toBlack bool, args string) error {
	speed, err := integer(args)
	if err != nil || speed < 0 || speed > 600000 {
		return fmt.Errorf("invalid fade speed %q", args)
	}
	old := s.sceneAt()
	if toBlack {
		s.visual.Overlay = ""
		if err := s.setGraphic("S000,0", false); err != nil {
			return err
		}
	}
	s.playTransition(old, 3)
	if tr := &s.visual.Transition; tr.Duration > 0 && tr.BlendStep > 0 {
		// The fade commands supply the same one-shot speed index used by
		// mode 3's alpha ramp. The script's S016 value stays unchanged.
		_, tick, step := maskTiming(speed)
		tr.Tick, tr.BlendStep, tr.Steps = tick, step, 256/step
		tr.Duration = time.Duration(tr.Steps) * tick
		s.wait(tr.Duration, true)
	}
	return nil
}

const emotionTexturePrefix = "#marble:manpu:"

func (s *Session) emotionTexture(name string) (image.Image, error) {
	img, err := s.packs.Image(name)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if b.Dx() < 2 || b.Dx()%2 != 0 {
		return img, nil
	}
	return sheetCoverage(img, b.Dx()/2, b.Dy(), 0)
}

func (s *Session) emotionOverlay(args string) error {
	f := fields(args)
	if f[0] == "" || strings.EqualFold(f[0], "OFF") {
		s.visual.Overlay = ""
		s.dirty()
		return nil
	}
	if len(f) != 1 && len(f) != 2 && len(f) != 4 {
		return fmt.Errorf("invalid MANPU operands %q", args)
	}
	at := s.visual.OverlayAt
	if len(f) == 4 {
		x, ex := integer(f[2])
		y, ey := integer(f[3])
		if ex != nil || ey != nil || x < -stage.Width || x > stage.Width || y < -stage.Height || y > stage.Height {
			return fmt.Errorf("invalid MANPU position %q", args)
		}
		at = image.Pt(x, y)
	}
	if !s.isImage(f[0]) {
		return nil
	}
	key := emotionTexturePrefix + f[0]
	if _, err := s.render.Image(key); err != nil {
		return err
	}
	s.visual.Overlay, s.visual.OverlayAt = key, at
	s.dirty()
	return nil
}

func maskTiming(speed int) (steps int, tick time.Duration, delta int) {
	// SOULEATER L00425CD4 selects the per-tick difference and interval from
	// S016, then walks 256-delta → 0 → 255. Return both halves of that ramp.
	if speed < 0 || speed > 16 {
		speed = 0
	}
	delta = [...]int{4, 32, 32, 32, 16, 16, 8, 8, 4, 4, 4, 2, 2, 1, 1, 1, 1}[speed]
	ms := [...]int{8, 4, 8, 12, 8, 12, 8, 12, 8, 10, 12, 8, 12, 8, 12, 16, 20}[speed]
	return 512/delta - 1, time.Duration(ms) * time.Millisecond, delta
}

func (s *Session) maskedTransition(tr transition, after stage.Scene, step int) stage.Scene {
	e := &s.effectPixels
	if e.mosaic != "" && e.mosaicStep == step {
		return textureScene(e.mosaic, after.Clear)
	}
	var err error
	if e.beforeRaster == nil {
		e.beforeRaster, err = s.render.Raster(tr.Before)
		if err != nil {
			_, _ = s.fail(err)
			return after
		}
	}
	if e.afterRaster == nil {
		e.afterRaster, err = s.render.Raster(after)
		if err != nil {
			_, _ = s.fail(err)
			return after
		}
	}
	mask, err := s.render.Image(tr.Mask)
	if err != nil {
		_, _ = s.fail(err)
		return after
	}
	bias := (step+1)*tr.MaskDelta - 256
	img := image.NewRGBA(e.afterRaster.Bounds())
	m := mask.Bounds()
	for y := 0; y < stage.Height; y++ {
		for x := 0; x < stage.Width; x++ {
			off := img.PixOffset(x, y)
			r, g, b, _ := mask.At(m.Min.X+x*m.Dx()/stage.Width, m.Min.Y+y*m.Dy()/stage.Height).RGBA()
			for k, source := range [...]uint32{r, g, b} {
				a := min(255, max(0, int(source>>8)+bias))
				img.Pix[off+k] = byte((int(e.beforeRaster.Pix[off+k])*(255-a) + int(e.afterRaster.Pix[off+k])*a + 127) / 255)
			}
			img.Pix[off+3] = 255
		}
	}
	if e.mosaic != "" {
		delete(s.generated, e.mosaic)
		s.render.Forget(e.mosaic)
	}
	e.mosaic, e.mosaicStep = s.effectImage(img), step
	return textureScene(e.mosaic, after.Clear)
}

// Share the two opaque source textures over all transition ticks. Only a
// multi-layer scene is flattened; the normal one-background case never makes
// a second bitmap or crosses the ABI with the whole frame every tick.
func (s *Session) effectScene(tr transition, after stage.Scene, step int) stage.Scene {
	if tr.Mask != "" && tr.MaskDelta > 0 {
		return s.maskedTransition(tr, after, step)
	}
	e := &s.effectPixels
	if count, _ := stage.RasterEffectTiming(tr.Mode); count > 0 {
		if e.mosaic != "" && e.mosaicStep == step {
			return textureScene(e.mosaic, after.Clear)
		}
		var err error
		if e.beforeRaster == nil {
			e.beforeRaster, err = s.render.Raster(tr.Before)
			if err != nil {
				_, _ = s.fail(err)
				return after
			}
		}
		if e.afterRaster == nil {
			e.afterRaster, err = s.render.Raster(after)
			if err != nil {
				_, _ = s.fail(err)
				return after
			}
		}
		img := image.NewRGBA(e.afterRaster.Bounds())
		if !stage.RasterEffect(img, e.beforeRaster, e.afterRaster, tr.Mode, step) {
			return after
		}
		if e.mosaic != "" {
			delete(s.generated, e.mosaic)
			s.render.Forget(e.mosaic)
		}
		e.mosaic, e.mosaicStep = s.effectImage(img), step
		return textureScene(e.mosaic, after.Clear)
	}
	if tr.Mode == 20 {
		if e.mosaic != "" && e.mosaicStep == step {
			return textureScene(e.mosaic, after.Clear)
		}
		block, next := stage.MosaicBlocks(step)
		scene, src := tr.Before, &e.beforeRaster
		if next {
			scene, src = after, &e.afterRaster
		}
		if *src == nil {
			img, err := s.render.Raster(scene)
			if err != nil {
				return after
			}
			*src = img
		}
		img := image.NewRGBA((*src).Bounds())
		for y := 0; y < stage.Height; y += block {
			for x := 0; x < stage.Width; x += block {
				box := image.Rect(x, y, min(stage.Width, x+block), min(stage.Height, y+block))
				draw.Draw(img, box, image.NewUniform((*src).RGBAAt(x, y)), image.Point{}, draw.Src)
			}
		}
		if e.mosaic != "" {
			// The published texture keeps its pixels until a new list replaces it.
			delete(s.generated, e.mosaic)
			s.render.Forget(e.mosaic)
		}
		e.mosaic, e.mosaicStep = s.effectImage(img), step
		return textureScene(e.mosaic, after.Clear)
	}
	if len(after.Layers) > 0 && !s.isOpaqueBackdrop(after) {
		if e.after == "" {
			img, err := s.render.Raster(after)
			if err != nil {
				return after
			}
			e.after = s.effectImage(img)
		}
		after = textureScene(e.after, after.Clear)
	}
	if tr.BlendStep > 0 {
		out := tr.Before.Clone()
		appendEffectCrop(&out, after, image.Rect(0, 0, stage.Width, stage.Height), uint8(min(255, step*tr.BlendStep)))
		return out
	}
	if tr.Mode == 5 {
		// Case 5 without a mask: schedule one tile per tick and keep up
		// to sixteen overlapping tile dissolves. The shuffle is replayable.
		out := tr.Before.Clone()
		var order [100]int
		for i := range order {
			order[i] = i
		}
		seed := tr.Seed
		for i := range order {
			seed = seed*214013 + 2531011
			j := int((seed>>16)&32767) % len(order)
			order[i], order[j] = order[j], order[i]
		}
		for i, tile := range order[:min(len(order), step+1)] {
			x, y := (tile%10)*80, (tile/10)*60
			appendEffectCrop(&out, after, image.Rect(x, y, x+80, y+60), uint8(min(255, (step-i+1)*16)))
		}
		return out
	}
	if tr.Mode == 4 {
		// Emit horizontal runs of the original centered wipe instead of
		// redrawing the whole 800×600 image on every tick.
		radius := 5 + step*10
		out := tr.Before.Clone()
		for y := max(0, stage.Height/2-radius); y < min(stage.Height, stage.Height/2+radius+1); y++ {
			dy := y - stage.Height/2
			x := int(math.Sqrt(float64(radius*radius - dy*dy)))
			clip := image.Rect(max(0, stage.Width/2-x), y, min(stage.Width, stage.Width/2+x+1), y+1)
			appendEffectCrop(&out, after, clip, 255)
		}
		return out
	}
	return stage.Effect(tr.Before, after, tr.Mode, step, tr.Steps, tr.Seed)
}

func appendEffectCrop(out *stage.Scene, src stage.Scene, clip image.Rectangle, opacity uint8) {
	if len(src.Layers) == 0 {
		layer := stage.Rect(clip, src.Clear|0xff000000)
		layer.Opacity = opacity
		out.Add(layer)
		return
	}
	for _, layer := range src.Layers {
		if layer.Clip.Empty() {
			layer.Clip = clip
		} else {
			layer.Clip = layer.Clip.Intersect(clip)
		}
		if !layer.Clip.Empty() {
			layer.Opacity = uint8(uint16(layer.Opacity) * uint16(opacity) / 255)
			out.Add(layer)
		}
	}
}
