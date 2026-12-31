// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/siglus/format"
)

type picturePart struct {
	name                 string
	x, y, pattern, blend int32
}

// SetPictureSeenHook reports successful script resource loads, so the
// session can update CGTABLE without coupling image decoding to game flags.
func (r *Runtime) SetPictureSeenHook(hook func(string)) {
	r.pictureSeen = hook
}

func (r *Runtime) markPictureSeen(name string) {
	if r.pictureSeen == nil || name == "" {
		return
	}
	if !strings.Contains(name, "|") {
		r.pictureSeen(name)
		return
	}
	for _, token := range strings.Split(strings.ReplaceAll(name, " ", ""), "|") {
		// The asset has already loaded, so every source token is valid.
		if part, err := parsePicturePart(token); err == nil && part.name != "" {
			r.pictureSeen(part.name)
		}
	}
}

func parsePicturePart(token string) (picturePart, error) {
	name, params, hasParams := strings.Cut(token, "(")
	part := picturePart{name: name}
	if !hasParams {
		return part, nil
	}
	params, ok := strings.CutSuffix(params, ")")
	if !ok {
		return part, fmt.Errorf("unterminated composed G00 parameter list %q", token)
	}
	fields := strings.Split(params, ",")
	if len(fields) < 2 {
		return part, fmt.Errorf("composed G00 requires x,y in %q", token)
	}
	for i, field := range fields {
		if v, named := strings.CutPrefix(field, "blend="); i >= 2 && named {
			n, err := strconv.ParseInt(v, 10, 32)
			if err != nil {
				return part, err
			}
			part.blend = int32(n)
			continue
		}
		n, err := strconv.ParseInt(field, 10, 32)
		if err != nil {
			return part, err
		}
		switch i {
		case 0:
			part.x = int32(n)
		case 1:
			part.y = int32(n)
		default:
			part.pattern = int32(n)
		}
	}
	return part, nil
}

func (ps *pictureStore) composeAlbum(desc string) (*picture, error) {
	base, rest, _ := strings.Cut(desc, "|")
	first, err := parsePicturePart(base)
	if err != nil {
		return nil, err
	}
	var frame format.G00Frame
	if first.name == "" {
		w, h := int(first.x), int(first.y)
		if w <= 0 || h <= 0 || w > 16384 || h > 16384 || int64(w)*int64(h) > (64<<20)/4 {
			return nil, fmt.Errorf("invalid composed G00 canvas %dx%d", w, h)
		}
		frame = format.G00Frame{
			Width: w, Height: h, OriginalWidth: w, OriginalHeight: h,
			Pixels: make([]byte, w*h*4),
		}
	} else {
		_, src, err := ps.loadFrom(first.name, first.pattern, false, true)
		if err != nil {
			return nil, err
		}
		frame = src.cloneFrame()
	}
	for {
		raw, next, more := strings.Cut(rest, "|")
		part, err := parsePicturePart(raw)
		if err != nil {
			return nil, err
		}
		_, src, err := ps.loadFrom(part.name, part.pattern, false, true)
		if err != nil {
			return nil, err
		}
		// Component offsets are relative to the G00 anchor, not the top
		// left of the trimmed rectangle or the untrimmed canvas.
		x := int(part.x) + frame.CenterX - src.CenterX
		y := int(part.y) + frame.CenterY - src.CenterY
		overlayPicture(&frame, &src.G00Frame, x, y, part.blend)
		if !more {
			break
		}
		rest = next
	}
	return ps.newPicture(frame), nil
}

func overlayPicture(dst, src *format.G00Frame, x, y int, mode int32) {
	left, top := max(x, 0), max(y, 0)
	right, bottom := min(x+src.Width, dst.Width), min(y+src.Height, dst.Height)
	for dy := top; dy < bottom; dy++ {
		di := (dy*dst.Width + left) * 4
		si := ((dy-y)*src.Width + left - x) * 4
		for dx := left; dx < right; dx++ {
			blendPicturePixel(dst.Pixels[di:di+4], src.Pixels[si:si+4], mode)
			di += 4
			si += 4
		}
	}
}

func blendPicturePixel(dst, src []byte, mode int32) {
	sa, da := int(src[3]), int(dst[3])
	if sa == 0 {
		return
	}
	if da == 0 || (sa == 255 && mode != 1 && mode != 3) {
		copy(dst, src)
		return
	}
	a := sa + da - sa*da/255
	for k := 0; k < 3; k++ {
		sc, dc := int(src[k]), int(dst[k])
		switch mode {
		case 1:
			mixed := min(sc+dc, 255)
			dst[k] = byte((sa*da*mixed + sa*(255-da)*sc + (255-sa)*da*dc) / a / 255)
		case 3:
			mixed := sc * dc / 255
			dst[k] = byte((sa*da*mixed + sa*(255-da)*sc + (255-sa)*da*dc) / a / 255)
		default:
			dst[k] = byte(min(255, ((255*sa*sc+(255-sa)*da*dc)>>8)/a))
		}
	}
	dst[3] = byte(a)
}
