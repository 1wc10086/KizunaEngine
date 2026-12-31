package vm

// HIK animated backgrounds (`bgrLoadHaikei` with a `.hik` file): layers of
// image frames, optionally scrolling and clipped, that animate on their own
// clock. The format is a flat list of tagged little-endian integers (and
// length-prefixed strings); the tags follow rlvm's reading of it.
//
// This is the Go port of hik.rs. Render draws straight into the local
// gfx.Surface: it exposes BlitMask, a masked pixel blit, so there is no need
// to hand the session a draw list to paint.

import (
	"bytes"
	"fmt"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// HikFrame is one image shown inside an animation.
type HikFrame struct {
	Opacity int32
	Image   format.Image
	// Pattern is the image region, or -1 for the first.
	Pattern  int32
	LengthMS int32
}

// HikAnimation is a timed sequence of frames on one layer.
type HikAnimation struct {
	// Multiframe advances frames with time (otherwise the first is shown).
	Multiframe bool
	// NextMode is what happens at the end: 0 repeat, 3 continue with the
	// layer's next animation.
	NextMode int32
	Frames   []HikFrame
	TotalMS  int32
}

// HikLayer is one composited layer of a HIK script.
type HikLayer struct {
	Offset     [2]int32
	Scrolling  bool
	ScrollFrom [2]int32
	ScrollTo   [2]int32
	// ScrollMS is the duration of one horizontal / vertical scroll cycle.
	ScrollMS   [2]int32
	UseClip    bool
	Clip       *format.Rect
	Animations []HikAnimation
}

// HikScript is a parsed .hik file.
type HikScript struct {
	Size   [2]int32
	Layers []HikLayer
}

// hikReader walks the tagged little-endian stream.
type hikReader struct {
	data []byte
	at   int
}

func (r *hikReader) i32() (int32, error) {
	if r.at < 0 || r.at+4 > len(r.data) {
		return 0, fmt.Errorf("HIK: truncated")
	}
	v := int32(uint32(r.data[r.at]) |
		uint32(r.data[r.at+1])<<8 |
		uint32(r.data[r.at+2])<<16 |
		uint32(r.data[r.at+3])<<24)
	r.at += 4
	return v, nil
}

func (r *hikReader) string() (string, error) {
	length, err := r.i32()
	if err != nil {
		return "", err
	}
	n := int(length)
	if n < 0 {
		n = 0
	}
	if r.at+n > len(r.data) {
		return "", fmt.Errorf("HIK: truncated string")
	}
	raw := r.data[r.at : r.at+n]
	r.at += n
	// Names are NUL-terminated inside their length-prefixed field; invalid
	// UTF-8 is replaced like the Rust reference's from_utf8_lossy.
	if end := bytes.IndexByte(raw, 0); end >= 0 {
		raw = raw[:end]
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD"), nil
}

func (r *hikReader) skip(words int) error {
	for i := 0; i < words; i++ {
		if _, err := r.i32(); err != nil {
			return err
		}
	}
	return nil
}

func (r *hikReader) pair() ([2]int32, error) {
	x, err := r.i32()
	if err != nil {
		return [2]int32{}, err
	}
	y, err := r.i32()
	if err != nil {
		return [2]int32{}, err
	}
	return [2]int32{x, y}, nil
}

// hikCurrentLayer is the layer being filled; records are read in order.
func hikCurrentLayer(script *HikScript) (*HikLayer, error) {
	if len(script.Layers) == 0 {
		return nil, fmt.Errorf("HIK: data before a layer")
	}
	return &script.Layers[len(script.Layers)-1], nil
}

func hikCurrentAnimation(script *HikScript) (*HikAnimation, error) {
	layer, err := hikCurrentLayer(script)
	if err != nil {
		return nil, err
	}
	if len(layer.Animations) == 0 {
		return nil, fmt.Errorf("HIK: data before an animation")
	}
	return &layer.Animations[len(layer.Animations)-1], nil
}

func hikCurrentFrame(script *HikScript) (*HikFrame, error) {
	animation, err := hikCurrentAnimation(script)
	if err != nil {
		return nil, err
	}
	if len(animation.Frames) == 0 {
		return nil, fmt.Errorf("HIK: data before a frame")
	}
	return &animation.Frames[len(animation.Frames)-1], nil
}

func hikMaxI32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func hikClampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// HikScriptParse parses a HIK file; load fetches the images its frames name.
func HikScriptParse(data []byte, load func(name string) (format.Image, bool)) (*HikScript, error) {
	r := &hikReader{data: data}
	first, err := r.i32()
	if err != nil {
		return nil, err
	}
	if first != 10000 {
		return nil, fmt.Errorf("HIK: bad magic")
	}
	second, err := r.i32()
	if err != nil {
		return nil, err
	}
	if second != 10000 {
		return nil, fmt.Errorf("HIK: bad magic")
	}
	script := &HikScript{}
	for r.at < len(r.data) {
		tag, err := r.i32()
		if err != nil {
			return nil, err
		}
		switch {
		case (tag >= 10100 && tag <= 10102) || tag == 20000 || tag == 21000 ||
			tag == 21003 || tag == 21100 || tag == 21203 || tag == 30000 || tag == 40000:
			if err := r.skip(1); err != nil {
				return nil, err
			}
		case tag == 10103:
			size, err := r.pair()
			if err != nil {
				return nil, err
			}
			script.Size = size
		case tag == 20001:
			if err := r.skip(1); err != nil {
				return nil, err
			}
			script.Layers = append(script.Layers, HikLayer{})
		case tag == 20100:
			if _, err := r.string(); err != nil {
				return nil, err
			}
		case tag == 20101:
			offset, err := r.pair()
			if err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			layer.Offset = offset
		case tag == 21001 || tag == 21101:
			if err := r.skip(4); err != nil {
				return nil, err
			}
		case tag == 21002:
			if err := r.skip(5); err != nil {
				return nil, err
			}
		case tag == 21200:
			flag, err := r.i32()
			if err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			layer.Scrolling = flag != 0
		case tag == 21201:
			from, err := r.pair()
			if err != nil {
				return nil, err
			}
			to, err := r.pair()
			if err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			layer.ScrollFrom = from
			layer.ScrollTo = to
		case tag == 21202:
			ms, err := r.pair()
			if err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			layer.ScrollMS = ms
		case tag == 21301:
			flag, err := r.i32()
			if err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			layer.UseClip = flag != 0
		case tag == 21300:
			x1, err := r.i32()
			if err != nil {
				return nil, err
			}
			y1, err := r.i32()
			if err != nil {
				return nil, err
			}
			x2, err := r.i32()
			if err != nil {
				return nil, err
			}
			y2, err := r.i32()
			if err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			clip := format.RectFromCorners(x1, y1, x2, y2)
			layer.Clip = &clip
		case tag == 30001:
			if err := r.skip(1); err != nil {
				return nil, err
			}
			layer, err := hikCurrentLayer(script)
			if err != nil {
				return nil, err
			}
			layer.Animations = append(layer.Animations, HikAnimation{})
		case tag == 30100:
			flag, err := r.i32()
			if err != nil {
				return nil, err
			}
			animation, err := hikCurrentAnimation(script)
			if err != nil {
				return nil, err
			}
			animation.Multiframe = flag != 0
		case tag == 30101:
			mode, err := r.i32()
			if err != nil {
				return nil, err
			}
			animation, err := hikCurrentAnimation(script)
			if err != nil {
				return nil, err
			}
			animation.NextMode = mode
		case tag == 30102:
			if err := r.skip(1); err != nil {
				return nil, err
			}
		case tag == 40101:
			if err := r.skip(31); err != nil {
				return nil, err
			}
			animation, err := hikCurrentAnimation(script)
			if err != nil {
				return nil, err
			}
			animation.Frames = append(animation.Frames, HikFrame{
				Opacity: 255,
				// A blank placeholder: 40100 fills it in when the image
				// record follows.
				Image:    format.Image{Width: 1, Height: 1, Pixels: make([]byte, 4)},
				Pattern:  -1,
				LengthMS: 0,
			})
		case tag == 40102:
			opacity, err := r.i32()
			if err != nil {
				return nil, err
			}
			frame, err := hikCurrentFrame(script)
			if err != nil {
				return nil, err
			}
			frame.Opacity = opacity
		case tag == 40103:
			if err := r.skip(2); err != nil {
				return nil, err
			}
		case tag == 40100:
			name, err := r.string()
			if err != nil {
				return nil, err
			}
			if load == nil {
				return nil, fmt.Errorf("HIK frame image %s: no loader", name)
			}
			image, ok := load(name)
			if !ok {
				return nil, fmt.Errorf("HIK frame image %s", name)
			}
			pattern, err := r.i32()
			if err != nil {
				return nil, err
			}
			length, err := r.i32()
			if err != nil {
				return nil, err
			}
			frame, err := hikCurrentFrame(script)
			if err != nil {
				return nil, err
			}
			frame.Image = image
			frame.Pattern = pattern
			frame.LengthMS = length
		default:
			return nil, fmt.Errorf("HIK: unknown tag %d", tag)
		}
	}
	for index := range script.Layers {
		layer := &script.Layers[index]
		if !layer.UseClip {
			layer.Clip = nil
		}
		for animationIndex := range layer.Animations {
			animation := &layer.Animations[animationIndex]
			total := int32(0)
			for _, f := range animation.Frames {
				total += hikMaxI32(f.LengthMS, 0)
			}
			animation.TotalMS = total
		}
	}
	// Records come last layer first.
	for i, j := 0, len(script.Layers)-1; i < j; i, j = i+1, j-1 {
		script.Layers[i], script.Layers[j] = script.Layers[j], script.Layers[i]
	}
	return script, nil
}

// hikLayerState is one layer's playback: which animation is showing and when
// it started.
type hikLayerState struct {
	animation int
	started   uint64
}

// HikRenderer is a HIK script being shown.
type HikRenderer struct {
	// Name is the file it came from (saved games re-load it).
	Name    string
	Script  *HikScript
	Created uint64
	// Offset is `HAIKEI_SET_POS*`: it shifts what each frame shows.
	Offset [2]int32
	// layers is per layer: animation index and when it started.
	layers []hikLayerState
}

// NewHikRenderer starts playing script at time now (milliseconds).
func NewHikRenderer(name string, script *HikScript, now uint64) *HikRenderer {
	if script == nil {
		script = &HikScript{}
	}
	layers := make([]hikLayerState, len(script.Layers))
	for index := range layers {
		layers[index].started = now
	}
	return &HikRenderer{
		Name:    name,
		Script:  script,
		Created: now,
		layers:  layers,
	}
}

// NextAnimation is `HAIKEI_NEXT`: every layer moves on to its next animation.
func (r *HikRenderer) NextAnimation(now uint64) {
	for index := range r.layers {
		if index >= len(r.Script.Layers) {
			continue
		}
		count := len(r.Script.Layers[index].Animations)
		if count < 1 {
			count = 1
		}
		r.layers[index].animation = (r.layers[index].animation + 1) % count
		r.layers[index].started = now
	}
}

// Render composes the layers at time now into frame. Layers are drawn in
// script order; each frame's region is offset by Offset and clipped by the
// layer's clip rectangle.
func (r *HikRenderer) Render(frame *gfx.Surface, now uint64) {
	if frame == nil || r.Script == nil {
		return
	}
	var since int64
	if now > r.Created {
		since = int64(now - r.Created)
	}
	for index, layer := range r.Script.Layers {
		if len(layer.Animations) == 0 || index >= len(r.layers) {
			continue
		}
		dest := layer.Offset
		if layer.Scrolling {
			dest[0] += layer.ScrollFrom[0]
			dest[1] += layer.ScrollFrom[1]
			if xt := layer.ScrollMS[0]; xt > 0 {
				p := float64(since%int64(xt)) / float64(xt)
				dest[0] += int32(float64(layer.ScrollTo[0]-layer.ScrollFrom[0]) * p)
			}
			if yt := layer.ScrollMS[1]; yt > 0 {
				p := float64(since%int64(yt)) / float64(yt)
				dest[1] += int32(float64(layer.ScrollTo[1]-layer.ScrollFrom[1]) * p)
			}
		}
		state := &r.layers[index]
		if state.animation >= len(layer.Animations) {
			state.animation = len(layer.Animations) - 1
		}
		animation := &layer.Animations[state.animation]
		chosen := 0
		if animation.Multiframe && animation.TotalMS > 0 {
			var elapsed int64
			if now > state.started {
				elapsed = int64(now - state.started)
			}
			advanced := false
			for elapsed > int64(animation.TotalMS) {
				if animation.NextMode == 3 {
					state.animation = (state.animation + 1) % len(layer.Animations)
				}
				elapsed -= int64(animation.TotalMS)
				animation = &layer.Animations[state.animation]
				advanced = true
				if animation.TotalMS <= 0 {
					break
				}
			}
			if advanced {
				if elapsed < 0 {
					elapsed = 0
				}
				if uint64(elapsed) <= now {
					state.started = now - uint64(elapsed)
				} else {
					state.started = 0
				}
			}
			for i, f := range animation.Frames {
				chosen = i
				elapsed -= int64(hikMaxI32(f.LengthMS, 0))
				if elapsed < 0 {
					break
				}
			}
		}
		if chosen >= len(animation.Frames) {
			continue
		}
		f := &animation.Frames[chosen]
		pattern := f.Pattern
		if pattern < 0 {
			pattern = 0
		}
		region := format.NewRect(0, 0, int32(f.Image.Width), int32(f.Image.Height))
		if int(pattern) < len(f.Image.Regions) {
			region = f.Image.Regions[pattern].Rect
		}
		// The +1 mirrors hik.rs: regions store an inclusive far corner and
		// the source rect is built one past it (the blit clips the excess).
		src := format.RectFromCorners(
			region.X+r.Offset[0],
			region.Y+r.Offset[1],
			region.X+region.W+r.Offset[0],
			region.Y+region.H+r.Offset[1],
		)
		at := dest
		if layer.Clip != nil {
			// Clip the destination, moving the source with it.
			d := format.NewRect(at[0], at[1], src.W, src.H).Intersect(*layer.Clip)
			src = format.NewRect(src.X+d.X-at[0], src.Y+d.Y-at[1], d.W, d.H)
			at = [2]int32{d.X, d.Y}
		}
		if src.W <= 0 || src.H <= 0 {
			continue
		}
		// BlitMask intersects the source with the image but keeps the
		// destination anchored at its origin, so clip here first and shift
		// the destination the way format.Surface.Blit does.
		requested := src
		src = src.Intersect(format.NewRect(0, 0, int32(f.Image.Width), int32(f.Image.Height)))
		at[0] += src.X - requested.X
		at[1] += src.Y - requested.Y
		if src.W <= 0 || src.H <= 0 {
			continue
		}
		opacity := uint8(hikClampI32(f.Opacity, 0, 255))
		frame.BlitMask(f.Image, src, at[0], at[1], opacity)
	}
}
