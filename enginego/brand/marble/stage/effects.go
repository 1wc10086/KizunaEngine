package stage

import (
	"image"
	"time"
)

// EffectTiming describes the outer timer loop in Marble's L00420570. Some
// loops (the full blend) contain several timed substeps per nominal level.
//
// Evidence per case (MOFUKUDUMA EXE.DAT.RecStudio.c unless noted):
//   - 9  -> case 9 calls L00426588(5) -> L0042660C(12), 40 ms per step.
//   - 13 -> case 0xd calls L00426588(4) -> L0042660C(2), 50 ms per step.
//   - 15 -> case 0xf moves a 128-row band from -124 in +8 steps while < 664;
//     the loop waits on L004BA510 (vsync), so the 16 ms here is the
//     60 Hz frame period, not a Sleep() argument.
//   - 18 -> case 0x12 opens two bands at 32 px per L004204EC(40); the
//     decompiled loop's shift makes the exact frame count ambiguous,
//     so 13 frames follow the verified 32 px / 40 ms rate.
//   - 19 -> case 0x13 advances 20 px per L004204EC(15) up to 800 px width.
//
// Mode 5 without a wipeset mask has no dedicated projection here; the session
// masked path owns the verified two-stage S016 ramp.
//
// Mode 4 is a version-dependent branch: SOULEATER setup.exe.Hex-Rays.c:21423
// copies the new surface directly, while older builds expand a centred pane
// from fields 11912/11916. session/visual.go owns both schedules, so this
// records the direct-copy timing and leaves the pane to the session.
// Modes 21-24 are CPU raster effects in effect_raster.go and never reach
// Effect: their blend pulls two source coordinates per pixel.
func EffectTiming(mode, speed int) (steps int, tick time.Duration) {
	ms := 0
	switch mode {
	case 1:
		steps, ms = 16, 15
	case 2:
		steps, ms = 16, 20
	case 3:
		steps, ms = 70, 20
	case 4:
		// Direct surface copy (SOULEATER case 4); no timed loop.
		steps, ms = 1, 0
	case 6:
		steps, ms = 256-48, 10
	case 7:
		steps, ms = 40, 10
	case 8:
		steps, ms = 54, 10
	case 9:
		steps, ms = 22, 40
	case 10:
		steps, ms = 57, 30
	case 11:
		steps, ms = 59, 30
	case 12:
		steps, ms = 135, 20
	case 13:
		steps, ms = 129, 50
	case 14:
		steps, ms = 50, 20
	case 15:
		steps, ms = 99, 16
	case 16:
		steps, ms = 95, 30
	case 17:
		if speed < 1 || speed > 128 {
			speed = 16
		}
		steps, ms = 4*speed, 50
	case 18:
		// Twelve drawn frames reach a 384-pixel strip; the following full
		// copy is the transition endpoint, not an extra timed frame.
		steps, ms = 12, 40
	case 19:
		steps, ms = 40, 15
	case 20:
		steps, ms = 20, 80
	}
	return steps, time.Duration(ms) * time.Millisecond
}

// Effect projects a step without mutating either scene. For blends the caller
// passes a flattened opaque new scene: applying the fade separately to actors
// and their background would reveal the old scene through the new actors.
func Effect(before, after Scene, mode, step, total int, seed uint32) Scene {
	if total <= 0 || step >= total {
		return after
	}
	out := before.Clone()
	put := func(box image.Rectangle, alpha uint8) {
		box = box.Intersect(bounds)
		if box.Empty() || alpha == 0 {
			return
		}
		if len(after.Layers) == 0 {
			l := Rect(box, after.Clear|0xff000000)
			l.Opacity = alpha
			out.Add(l)
			return
		}
		for _, l := range after.Layers {
			clip := box
			if !l.Clip.Empty() {
				clip = clip.Intersect(l.Clip)
			}
			if clip.Empty() {
				continue
			}
			l.Clip = clip
			l.Opacity = uint8(uint16(l.Opacity) * uint16(alpha) / 255)
			out.Add(l)
		}
	}
	p := step + 1
	switch mode {
	case 1, 2: // interlaced columns/rows
		limit := Width
		if mode == 2 {
			limit = Height
		}
		for i := 0; i < limit; i += 16 {
			if mode == 1 {
				put(image.Rect(i, 0, i+p, Height), 255)
			} else {
				put(image.Rect(0, i, Width, i+p), 255)
			}
		}
	case 3: // alternating blades sweep left to right, 16 pixels per blade
		for x := 0; x < Width; x += 16 {
			n := min(16, max(0, p-x/16))
			if n != 0 {
				put(image.Rect(x, 0, x+n, Height), 255)
			}
		}
	case 4: // direct copy: the new surface replaces the screen at once
		return after
	case 9: // L0042660C(12): whole-frame dissolve, 12 levels per tick
		put(bounds, uint8(min(255, p*12)))
	case 13: // L0042660C(2): slow whole-frame dissolve
		put(bounds, uint8(min(255, p*2)))
	case 6:
		put(bounds, uint8(min(255, 48+step)))
	case 7, 8: // the two edges close in on the center
		if mode == 7 {
			y := min(Height/2, p*8)
			put(image.Rect(0, 0, Width, y), 255)
			put(image.Rect(0, Height-y, Width, Height), 255)
		} else {
			x := min(Width/2, p*8)
			put(image.Rect(0, 0, x, Height), 255)
			put(image.Rect(Width-x, 0, Width, Height), 255)
		}
	case 10, 11: // diagonal wave of expanding square cells
		size := 64
		if mode == 11 {
			size = 32
		}
		for y := 0; y < Height; y += size {
			for x := 0; x < Width; x += size {
				n := min(size/2, max(0, p-x/size-y/size))
				if n == 0 {
					continue
				}
				cx, cy := x+size/2, y+size/2
				put(image.Rect(cx-n, cy-n, cx+n, cy+n), 255)
			}
		}
	case 12: // byte-ramp sweep, eight pixels per engine tick
		front := -280 + 8*p
		for x := 0; x < Width; x += 8 {
			a := uint8(min(255, max(0, front+256-x)))
			put(image.Rect(x, 0, x+8, Height), a)
		}
	case 14: // shuffle the two interlaced scan lines independently
		var order [Height * 2]int
		for i := range order {
			order[i] = i
		}
		for i := range order {
			seed = seed*1664525 + 1013904223
			j := int(seed % uint32(len(order)))
			order[i], order[j] = order[j], order[i]
		}
		var bits [Height]uint8
		for _, i := range order[:min(len(order), p*24)] {
			bits[i%Height] |= uint8(1) << uint(i/Height)
		}
		for y, b := range bits {
			if b != 0 {
				put(image.Rect(0, y, Width, y+1), [...]uint8{0, 128, 128, 255}[b])
			}
		}
	case 15:
		// Case 0xf: the verified geometry is a 128-row band whose top runs
		// from -124 in 8 px steps; rows above it are already new and rows
		// below are still old. The original fills the band with a 2400-byte
		// per-pass budget, which Scene cannot carry as exact bytes; the
		// 8-row alpha strips below are an alpha projection of that blend.
		top := -124 + 8*step
		if top > 0 {
			put(image.Rect(0, 0, Width, min(top, Height)), 255)
		}
		for y := max(0, top); y < min(Height, top+128); y += 8 {
			n := min(8, top+128-y)
			a := uint8(255 * n / 128)
			put(image.Rect(0, y, Width, y+n), a)
		}
	case 16: // diagonal bands, advancing 20-pixel strips
		for y := 0; y < Height; y += 4 {
			x := min(Width, max(0, 20*p-y))
			if x != 0 {
				put(image.Rect(0, y, x, y+4), 255)
			}
		}
	case 17:
		level := 1 + step/4
		put(bounds, uint8(min(255, level*4*255/total)))
	case 18:
		// Case 0x12 samples the new image from the two bands flanking x=400
		// (400-w..400 and 400..400+w) and stretches them to the outer edges;
		// w grows by 32 per 40 ms tick, so the centre splits open.
		w := min(400, p*32)
		put(image.Rect(0, 0, w, Height), 255)
		put(image.Rect(Width-w, 0, Width, Height), 255)
	case 19:
		// Case 0x13 draws strip A at dest x=0 with width v from surface 980,
		// then strip B at dest x=v with width 800-v from surface 984, raising
		// v by 20 every 15 ms tick. Surface 980 is the revealed picture in
		// cases 7,8,0x11 and 0x13, so the new frame grows from the left edge.
		// The second strip is the outgoing frame's remainder; a Scene cannot
		// express the two-strip seam exactly, so this projects the new side.
		w := min(Width, p*20)
		if w != 0 {
			put(image.Rect(0, 0, w, Height), 255)
		}
	default:
		// Modes 21-24 are two-coordinate CPU blends handled by RasterEffect.
		return after
	}
	return out
}

// MosaicBlocks is the two halves of L00420570 case 20: block sampling grows
// on the old picture, switches source, then runs the same sizes backwards.
func MosaicBlocks(step int) (size int, after bool) {
	blocks := [...]int{2, 3, 4, 6, 8, 12, 16, 20, 28, 40}
	step = min(19, max(0, step))
	if step < 10 {
		return blocks[step], false
	}
	return blocks[19-step], true
}
