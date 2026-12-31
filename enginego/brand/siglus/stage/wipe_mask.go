// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

func (w WipeConfig) option(i int, fallback int32) int {
	if i < w.OptionCount && i < len(w.Options) {
		return int(w.Options[i])
	}
	return int(fallback)
}

func (w *wipeState) maskFade() float32 {
	mode := w.option(0, 0)
	if mode < 0 || mode > 7 {
		return 1
	}
	return 1 - 1/float32(uint32(1)<<mode)
}

func (w *wipeState) coverage(gray byte) int32 {
	if w.progress <= 0 {
		return 0
	}
	if w.progress >= 1 {
		return 255
	}
	threshold := 1 - float32(gray)/255
	fade := w.maskFade()
	if fade == 0 {
		if w.progress >= threshold {
			return 255
		}
		return 0
	}
	return int32(math.Round(float64(min(1, max(0, (w.progress-threshold*(1-fade))/fade)) * 255)))
}

// A supplied mask takes precedence over generated patterns for wipe kinds
// that read a mask texture. Other transitions use their own shader geometry.
func (r *Runtime) wipeMask(w WipeConfig) *picture {
	if w.MaskName != "" && (w.Type == 900 || (w.Type >= 5 && w.Type < 200 && w.Type != 50)) {
		if mask := r.externalWipeMask(w.MaskName); mask != nil {
			return mask
		}
	}

	width, height := r.bounds.Dx(), r.bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil
	}
	count := min(len(w.Options), max(0, w.OptionCount))
	if generated := generateWipeMask(w.Type, w.Options[:count], width, height, w.seedOrDefault()); generated != nil {
		return r.store.newPicture(generated.G00Frame)
	}
	return nil
}

func (r *Runtime) externalWipeMask(name string) *picture {
	var file string
	for _, sub := range [...]string{"", "dat"} {
		file = resource.Find(r.store.gameDir, r.store.roots, sub, name, []string{".png", ".bmp", ".jpg", ".g00"})
		if file != "" {
			break
		}
	}
	if file == "" {
		core.Logf("siglus: wipe mask %q not found", name)
		return nil
	}
	album, err := r.store.read(file)
	if err != nil {
		core.Logf("siglus: read wipe mask %q: %v", name, err)
		return nil
	}
	source, err := r.store.frame(album, 0)
	if err != nil {
		core.Logf("siglus: decode wipe mask %q: %v", name, err)
		return nil
	}
	mask := make([]byte, len(source.Pixels))
	for i := 0; i < len(mask); i += 4 {
		p := source.Pixels[i : i+4]
		gray := byte((int(p[2])*299 + int(p[1])*587 + int(p[0])*114) * int(p[3]) / 255000)
		mask[i], mask[i+1], mask[i+2], mask[i+3] = gray, gray, gray, 255
	}
	return r.store.newPicture(format.G00Frame{Width: source.Width, Height: source.Height, Pixels: mask})
}
