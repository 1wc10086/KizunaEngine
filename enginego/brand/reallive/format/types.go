package format

// Shared value types for the RealLive port.
//
// These live in one file on purpose: they are the contract between the
// format decoders, the VM and the Flutter presentation layer. Keeping them
// here (instead of in each decoder) lets the packages stay independent.

// Image is a decoded RGBA image. Pixels are 4 bytes per pixel, row-major,
// R,G,B,A. RealLive's native surfaces are BGRA; conversion happens at the
// presentation boundary, never in the decoders.
type Image struct {
	Width  int
	Height int
	Pixels []byte
	// Regions are the named sub-rectangles stored in G00 files (used by
	// graphic commands that address a pattern number).
	Regions []Region
}

// Region is a named sub-rectangle of an image.
type Region struct {
	Number int32
	Rect   Rect
	Origin [2]int32
}

// Rect is a rectangle in engine coordinates.
type Rect struct {
	X, Y, W, H int32
}

// NewRect builds a rectangle from position and size.
func NewRect(x, y, w, h int32) Rect { return Rect{X: x, Y: y, W: w, H: h} }

// RectFromCorners builds a rectangle from two opposite corners (any order).
func RectFromCorners(x1, y1, x2, y2 int32) Rect {
	if x2 < x1 {
		x1, x2 = x2, x1
	}
	if y2 < y1 {
		y1, y2 = y2, y1
	}
	return Rect{X: x1, Y: y1, W: x2 - x1 + 1, H: y2 - y1 + 1}
}

// Right is the first column past the rectangle.
func (r Rect) Right() int32 { return r.X + r.W }

// Bottom is the first row past the rectangle.
func (r Rect) Bottom() int32 { return r.Y + r.H }

// Empty reports whether the rectangle covers nothing.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Intersect is the overlap of two rectangles (possibly empty).
func (r Rect) Intersect(other Rect) Rect {
	x1, y1 := max32(r.X, other.X), max32(r.Y, other.Y)
	x2, y2 := min32(r.Right(), other.Right()), min32(r.Bottom(), other.Bottom())
	if x2 <= x1 || y2 <= y1 {
		return Rect{X: x1, Y: y1}
	}
	return Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}

// Contains reports whether a point lies inside the rectangle.
func (r Rect) Contains(x, y int32) bool {
	return x >= r.X && x < r.Right() && y >= r.Y && y < r.Bottom()
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// Pcm is decoded audio: 16-bit signed little-endian stereo samples at Rate.
type Pcm struct {
	Rate     uint32
	Channels uint16
	Samples  []byte
}

// Frames is the number of sample frames (one frame is all channels).
func (p Pcm) Frames() int {
	if p.Channels == 0 {
		return 0
	}
	return len(p.Samples) / 2 / int(p.Channels)
}

// DurationMS is the playback length in milliseconds.
func (p Pcm) DurationMS() uint64 {
	if p.Rate == 0 {
		return 0
	}
	return uint64(p.Frames()) * 1000 / uint64(p.Rate)
}

// WAV wraps the samples in a RIFF/WAVE container so the Flutter host can
// play decoded NWA/OVK audio through its normal media pipeline.
func (p Pcm) WAV() []byte {
	data := p.Samples
	channels := p.Channels
	if channels == 0 {
		channels = 2
	}
	rate := p.Rate
	if rate == 0 {
		rate = 44100
	}
	byteRate := rate * uint32(channels) * 2
	blockAlign := channels * 2
	out := make([]byte, 0, 44+len(data))
	out = append(out, "RIFF"...)
	out = appendLE32(out, uint32(36+len(data)))
	out = append(out, "WAVEfmt "...)
	out = appendLE32(out, 16)
	out = appendLE16(out, 1) // PCM
	out = appendLE16(out, channels)
	out = appendLE32(out, rate)
	out = appendLE32(out, byteRate)
	out = appendLE16(out, blockAlign)
	out = appendLE16(out, 16)
	out = append(out, "data"...)
	out = appendLE32(out, uint32(len(data)))
	return append(out, data...)
}

func appendLE16(out []byte, value uint16) []byte {
	return append(out, byte(value), byte(value>>8))
}

func appendLE32(out []byte, value uint32) []byte {
	return append(out, byte(value), byte(value>>8), byte(value>>16), byte(value>>24))
}
