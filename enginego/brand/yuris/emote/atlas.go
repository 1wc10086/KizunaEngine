// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"
)

const maxAtlasPixels = 16 << 20

// Icon holds the sampled rectangle and the displacement of its pivot from
// the top left, in source pixels. Gutter pixels used for filtering are not in Rect.
type Icon struct {
	Rect             image.Rectangle
	OriginX, OriginY float64
}

type Atlas struct {
	Pixels *image.NRGBA
	Icons  map[string]Icon
}

// DecodeAtlases publishes tightly packed straight RGBA. The PSB document can
// be released afterwards; none of the decoder buffers alias a game archive.
func (d *Document) DecodeAtlases() (map[string]Atlas, error) {
	return d.decodeAtlases(maxAtlasPixels)
}

func (d *Document) decodeAtlases(budget int) (map[string]Atlas, error) {
	if d == nil {
		return nil, fmt.Errorf("%w: no PSB document", ErrUnsupportedTex)
	}
	sources := object(d.Root["source"])
	if len(sources) > 512 {
		return nil, fmt.Errorf("%w: too many texture sources", ErrPSBLimit)
	}
	out := make(map[string]Atlas)
	for _, name := range sortedKeys(sources) {
		def := object(sources[name])
		icons := object(def["icon"])
		if len(icons) == 0 {
			// Some source entries are layout metadata rather than textures.
			continue
		}
		if len(icons) > 8192 {
			return nil, fmt.Errorf("%w: too many icons", ErrPSBLimit)
		}
		var page Atlas
		var err error
		if texture := object(def["texture"]); texture != nil {
			page, err = d.packedAtlas(texture, icons, budget)
		} else {
			page, err = d.iconAtlas(icons, budget)
		}
		if err != nil {
			return nil, fmt.Errorf("emote: atlas %q: %w", name, err)
		}
		if page.Pixels != nil {
			budget -= page.Pixels.Bounds().Dx() * page.Pixels.Bounds().Dy()
			out[name] = page
		}
	}
	return out, nil
}

func (d *Document) packedAtlas(texture, icons psbObject, budget int) (Atlas, error) {
	img, err := d.decodeTexture(texture, budget)
	if err != nil {
		return Atlas{}, err
	}
	out := Atlas{Pixels: img, Icons: make(map[string]Icon, len(icons))}
	for name, raw := range icons {
		v := object(raw)
		x, y := tag(v["left"], -1), tag(v["top"], -1)
		scale := number(v["resolution"], 1)
		if scale <= 0 {
			scale = 1
		}
		w, h := math.Round(number(v["width"], 0)*scale), math.Round(number(v["height"], 0)*scale)
		if w <= 0 || h <= 0 {
			// An empty icon is an authored proxy; it emits no geometry.
			continue
		}
		if x < 0 || y < 0 || w > float64(img.Rect.Max.X-x) || h > float64(img.Rect.Max.Y-y) {
			return Atlas{}, fmt.Errorf("%w: icon %q is outside its page", ErrUnsupportedTex, name)
		}
		out.Icons[name] = iconAt(v, image.Rect(x, y, x+int(w), y+int(h)))
	}
	return out, nil
}

func iconAt(v psbObject, rect image.Rectangle) Icon {
	return Icon{Rect: rect, OriginX: number(v["originX"], 0), OriginY: number(v["originY"], 0)}
}

// Older models store one resource per icon. Pack a deterministic shelf page
// with a one-pixel replicated gutter to avoid sampling another icon's texels.
func (d *Document) iconAtlas(icons psbObject, budget int) (Atlas, error) {
	type item struct {
		name       string
		x, y, w, h int
		data       psbObject
	}
	var items []item
	var area, width int
	for _, name := range sortedKeys(icons) {
		v := object(icons[name])
		if v["pixel"] == nil && v["data"] == nil && v["resource"] == nil {
			continue
		}
		w, h := tag(v["width"], 0), tag(v["height"], 0)
		if w <= 0 || h <= 0 {
			continue
		}
		if w > 4094 || h > 4094 || (w+2)*(h+2) > budget-area {
			return Atlas{}, fmt.Errorf("%w: oversized icon set", ErrPSBLimit)
		}
		area += (w + 2) * (h + 2)
		width = max(width, w+2)
		items = append(items, item{name: name, w: w, h: h, data: v})
	}
	if len(items) == 0 {
		return Atlas{}, nil
	}
	width = max(width, int(math.Ceil(math.Sqrt(float64(area)))))
	pack := func(w int) int {
		x, y, row := 0, 0, 0
		for i := range items {
			it := &items[i]
			if x+it.w+2 > w {
				x, y, row = 0, y+row, 0
			}
			it.x, it.y = x+1, y+1
			x, row = x+it.w+2, max(row, it.h+2)
		}
		return y + row
	}
	height := pack(width)
	if height > 4096 && width < 4096 {
		width = 4096
		height = pack(width)
	}
	if width > 4096 || height > 4096 || width*height > budget {
		return Atlas{}, fmt.Errorf("%w: icon page would use %d×%d pixels", ErrPSBLimit, width, height)
	}
	out := Atlas{Pixels: image.NewNRGBA(image.Rect(0, 0, width, height)), Icons: make(map[string]Icon, len(items))}
	for _, it := range items {
		img, err := d.decodeTexture(it.data, it.w*it.h)
		if err != nil {
			return Atlas{}, fmt.Errorf("icon %q: %w", it.name, err)
		}
		rect := image.Rect(it.x, it.y, it.x+it.w, it.y+it.h)
		out.Icons[it.name] = iconAt(it.data, rect)
		for y := -1; y <= it.h; y++ {
			sy := max(0, min(y, it.h-1))
			to, from := out.Pixels.PixOffset(it.x, it.y+y), img.PixOffset(0, sy)
			copy(out.Pixels.Pix[to:to+it.w*4], img.Pix[from:from+it.w*4])
			copy(out.Pixels.Pix[to-4:to], img.Pix[from:from+4])
			copy(out.Pixels.Pix[to+it.w*4:to+(it.w+1)*4], img.Pix[from+(it.w-1)*4:from+it.w*4])
		}
	}
	return out, nil
}

func resourceIndex(v any, depth int) (int, bool) {
	if depth > 4 {
		return 0, false
	}
	switch v := v.(type) {
	case ResourceRef:
		return int(v), uint64(v) <= uint64(math.MaxInt)
	case int64:
		return int(v), v >= 0 && v <= math.MaxInt
	case map[string]any:
		for _, key := range [...]string{"resource", "index", "data"} {
			if n, ok := resourceIndex(v[key], depth+1); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func (d *Document) decodeTexture(def psbObject, budget int) (*image.NRGBA, error) {
	width, height := tag(def["width"], 0), tag(def["height"], 0)
	if width <= 0 || height <= 0 || width > 4096 || height > 4096 || width*height > budget {
		return nil, fmt.Errorf("%w: atlas has invalid dimensions %d×%d", ErrPSBLimit, width, height)
	}
	var data []byte
	for _, field := range [...]string{"pixel", "resource", "data"} {
		if i, ok := resourceIndex(def[field], 0); ok && i < len(d.Resources) {
			data = d.Resources[i]
			break
		}
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: missing ordinary pixel resource", ErrUnsupportedTex)
	}
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != width || cfg.Height != height {
			return nil, fmt.Errorf("%w: PNG page dimensions don't match metadata", ErrUnsupportedTex)
		}
		im, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnsupportedTex, err)
		}
		if packed, ok := im.(*image.NRGBA); ok {
			return packed, nil
		}
		out := image.NewNRGBA(image.Rect(0, 0, width, height))
		draw.Draw(out, out.Rect, im, im.Bounds().Min, draw.Src)
		return out, nil
	}
	kind := strings.ToUpper(text(def["type"]))
	bpp := 4
	switch kind {
	case "RGBA4444", "A4R4G4B4":
		bpp = 2
	case "", "RGBA", "RGBA8", "BERGBA8", "LERGBA8", "BGRA8", "BGRA", "ARGB8", "A8R8G8B8", "D3DFMTA8R8G8B8", "BGRX8", "X8R8G8B8", "D3DFMTX8R8G8B8", "RGBX8", "RGBX":
		if tag(def["bitCount"], 32) != 32 {
			return nil, fmt.Errorf("%w: texture with non-32-bit packing", ErrUnsupportedTex)
		}
	default:
		return nil, fmt.Errorf("%w: texture packing %q", ErrUnsupportedTex, kind)
	}
	pixels := width * height
	if strings.EqualFold(text(def["compress"]), "RL") {
		var ok bool
		data, ok = decodeAtlasRuns(data, pixels, bpp)
		if !ok {
			return nil, fmt.Errorf("%w: invalid RL pixel stream", ErrUnsupportedTex)
		}
	}
	if len(data) != pixels*bpp {
		return nil, fmt.Errorf("%w: %d texture bytes, want %d", ErrUnsupportedTex, len(data), pixels*bpp)
	}
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	if bpp == 2 {
		for i := 0; i < pixels; i++ {
			p := binary.LittleEndian.Uint16(data[i*2:])
			out.Pix[i*4], out.Pix[i*4+1] = byte(p>>8&15)*17, byte(p>>4&15)*17
			out.Pix[i*4+2], out.Pix[i*4+3] = byte(p&15)*17, byte(p>>12)*17
		}
		return out, nil
	}
	rgba := false
	opaque := false
	switch kind {
	case "", "RGBA", "RGBA8":
		switch strings.ToLower(text(d.Root["spec"])) {
		case "common", "ems", "vita", "psp", "ps3":
			rgba = true
		}
	case "BERGBA8":
		rgba = true
	case "BGRX8", "X8R8G8B8", "D3DFMTX8R8G8B8":
		opaque = true
	case "RGBX8", "RGBX":
		rgba, opaque = true, true
	}
	if rgba && !opaque {
		copy(out.Pix, data)
		return out, nil
	}
	for i := 0; i < len(data); i += 4 {
		r, g, b, a := data[i], data[i+1], data[i+2], data[i+3]
		if !rgba {
			r, b = b, r
		}
		if opaque {
			a = 255
		}
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = r, g, b, a
	}
	return out, nil
}

func decodeAtlasRuns(data []byte, pixels, stride int) ([]byte, bool) {
	out := make([]byte, pixels*stride)
	pos := 0
	for len(data) > 0 {
		command := data[0]
		data = data[1:]
		if command&0x80 == 0 {
			n := (int(command) + 1) * stride
			if n > len(data) || n > len(out)-pos {
				return nil, false
			}
			copy(out[pos:pos+n], data[:n])
			pos, data = pos+n, data[n:]
		} else {
			n := (int(command&0x7f) + 3) * stride
			if stride > len(data) || n > len(out)-pos {
				return nil, false
			}
			for end := pos + n; pos < end; pos += stride {
				copy(out[pos:pos+stride], data[:stride])
			}
			data = data[stride:]
		}
	}
	return out, pos == len(out)
}
