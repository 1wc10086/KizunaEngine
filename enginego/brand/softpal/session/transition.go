package session

import (
	"fmt"
	"math"
	"slices"

	"kizuna/enginego/brand/softpal/gfx"
	"kizuna/enginego/brand/softpal/vm"
)

type sceneTransition struct {
	id                int32
	started, duration uint32
	pixels            []byte
	mask              []byte
	maskTexture       *decodedTexture
	capturedNew       bool
	cancelOnClick     bool
}

// captureTransitionLocked copies the last presented frame before the next
// compose overwrites the buffer. PAL masks index their blue channel one byte
// per framebuffer pixel in file order, independent of the screen size.
func (s *Session) captureTransitionLocked() {
	effect := s.machine.Run
	if effect.EffectSerial == s.effectSerial {
		return
	}
	s.effectSerial = effect.EffectSerial
	s.transition = nil
	if !effect.EffectActive || effect.LastRunArg1 <= 0 {
		return
	}
	id := effect.EffectID
	if !(id >= 1 && id <= 3 || id == 5 || id == 6 || id >= 10 && id <= 49) {
		return
	}
	gpuFrame := s.listDisplayed
	pixels := s.previousPixelsLocked()
	if len(pixels) == 0 {
		return
	}
	// The on-demand GPU capture already owns its buffer. Software Compose
	// will overwrite its frame buffer on the next sample, so detach it.
	if !gpuFrame {
		pixels = slices.Clone(pixels)
	}
	t := &sceneTransition{
		id: id, started: effect.LastRunTimeMS, duration: uint32(effect.LastRunArg1),
		pixels: pixels, cancelOnClick: effect.EffectArg != 0,
	}
	if id >= 10 {
		name := fmt.Sprintf("Mask%02d.bmp", id-10)
		tex := s.loadTexture("Mask/" + name)
		if tex == nil {
			tex = s.loadTexture(name)
		}
		if tex == nil {
			return
		}
		t.mask = make([]byte, len(tex.rgba)/4)
		for i := range t.mask {
			t.mask[i] = tex.rgba[i*4+2]
		}
	}
	s.transition = t
}

func (t *sceneTransition) draw(dst []byte, width, height int, elapsed uint32) {
	if len(t.pixels) != len(dst) {
		return
	}
	progress := float32(elapsed) / float32(t.duration)
	switch t.id {
	case 2:
		gfx.SmoothCross(t.pixels, width, height)
	case 3:
		cw, ch, cx, cy := transitionCrop(int32(width), int32(height), elapsed, t.duration)
		w,h,x,y := int(cw),int(ch),int(cx),int(cy)
		// The D3D callback uses the x offset in both destination lanes,
		// while the sampled rectangle has the actual vertical offset.
		for row := 0; row < h && x+row < height; row++ {
			d, src := ((x+row)*width+x)*4, ((y+row)*width+x)*4
			copy(dst[d:d+w*4], t.pixels[src:src+w*4])
		}
		return
	case 6:
		if !t.capturedNew && elapsed > t.duration/2 {
			copy(t.pixels, dst)
			t.capturedNew = true
		}
		index := int(progress * 256)
		sine := float32(math.Sin(float64(index) * math.Pi / 256))
		block := ((256 - int(uint8((1-sine)*255))) >> 1) + 1
		mosaicTransition(dst, t.pixels, width, height, block)
		return
	}
	threshold := int((1 - progress) * 255)
	for i := 0; i < len(dst); i += 4 {
		alpha := threshold
		switch {
		case t.id == 5:
			alpha = int(progress * 255)
		case t.id >= 10:
			alpha = 255
			if index := i / 4; index < len(t.mask) {
				alpha = transitionMaskAlpha(int(t.mask[index]), threshold)
			}
		}
		for c := 0; c < 3; c++ {
			value := int(t.pixels[i+c])
			if t.id == 5 {
				value = 255
			}
			dst[i+c] = byte((value*alpha + int(dst[i+c])*(255-alpha) + 127) / 255)
		}
	}
}

func transitionMaskAlpha(level, threshold int) int {
	if level < threshold {
		return 255
	}
	return max(0, min(255, threshold+31)-level) * 8
}

// PAL shrinks to block-sized samples, then scales back with truncated
// 7-bit fixed-point steps. Combining both lookups avoids a second buffer.
func mosaicTransition(dst, src []byte, width, height, block int) {
	shrink := float32(1) / float32(block)
	sw, sh := max(1, int(float32(width)*shrink)), max(1, int(float32(height)*shrink))
	shrinkStep := int(float32(128) / shrink)
	zoomX, zoomY := int(float32(128)/(float32(width)/float32(sw))),
		int(float32(128)/(float32(height)/float32(sh)))
	for y := 0; y < height; y++ {
		sy := min(height-1, (min(sh-1, y*zoomY>>7)*shrinkStep)>>7)
		for x := 0; x < width; x++ {
			sx := min(width-1, (min(sw-1, x*zoomX>>7)*shrinkStep)>>7)
			d, s := (y*width+x)*4, (sy*width+sx)*4
			copy(dst[d:d+4], src[s:s+4])
		}
	}
}

// The native two-sprite alpha transition combines both weighted layers before
// applying the remaining background contribution. Separate source-over calls
// would darken regions where both textures overlap.
func (s *Session) drawSpriteCrossfadeLocked(dst []byte, width,height int, old,next *vm.Sprite) {
	if old.Alpha==0 {
		s.drawSpriteLocked(dst,width,height,next,false)
		return
	}
	if next.Alpha==0 {
		s.drawSpriteLocked(dst,width,height,old,false)
		return
	}
	if old.RenderMode>1 || next.RenderMode>1 {
		s.drawSpriteLocked(dst,width,height,old,false)
		s.drawSpriteLocked(dst,width,height,next,false)
		return
	}
	for i := range s.fadePixels {
		if len(s.fadePixels[i]) != len(dst) {
			s.fadePixels[i] = make([]byte, len(dst))
		} else {
			clear(s.fadePixels[i])
		}
	}
	first, second := s.fadePixels[0], s.fadePixels[1]
	saved := s.opaqueBlend
	s.opaqueBlend = false
	s.drawSpriteLocked(first,width,height,old,true,true)
	s.drawSpriteLocked(second,width,height,next,true,true)
	s.opaqueBlend = saved
	for i:=0;i<len(dst);i+=4 {
		if first[i+3] == 0 && second[i+3] == 0 {
			continue
		}
		remaining:=255-min(255,int(first[i+3])+int(second[i+3]))
		for c:=0;c<3;c++ {
			dst[i+c]=byte(min(255,int(first[i+c])+int(second[i+c])+(int(dst[i+c])*remaining+127)/255))
		}
	}
}

// Effect 3 reveals the new scene by cropping the old framebuffer. It does
// not rescale the captured image. Share the quantized rectangle between paths.
func transitionCrop(width, height int32, elapsed, duration uint32) (w,h,x,y int32) {
	if width <= 0 || height <= 0 || duration == 0 {
		return
	}
	progress := float32(min(elapsed,duration))/float32(duration)
	w = int32((1-progress)*float32(width))
	h = int32(int64(w)*int64(height)/int64(width))
	x, y = (width-w)/2, (height-h)/2
	return
}
