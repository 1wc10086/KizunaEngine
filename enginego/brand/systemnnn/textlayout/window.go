package textlayout

// WindowGeometry is the canvas-relative message and name window geometry that
// DialogueStyle.canvas() computes from messageWindow.xtx.
type WindowGeometry struct {
	CanvasWidth  int
	CanvasHeight int
	WindowX      int
	WindowY      int
	WindowWidth  int
	WindowHeight int
	NameX        int
	NameY        int
	NameWidth    int
	NameHeight   int
}

// NewWindowGeometry clamps the window ini values to the canvas.
//
// The canvas is at least 1x1. Message origins clamp to [0,canvas] while sizes
// clamp to [1,canvas]; the name window uses the same rules, mirroring the
// reference's private number(values,key,fallback,min,max) helper.
func NewWindowGeometry(windowConfig map[string]string, width, height int) WindowGeometry {
	g := WindowGeometry{CanvasWidth: max(1, width), CanvasHeight: max(1, height)}
	number := func(key string, fallback, low, high int) int {
		return Clamp(Number(windowConfig, key, fallback), low, high)
	}
	g.WindowX = number("printX", 0, 0, g.CanvasWidth)
	g.WindowY = number("printY", 300, 0, g.CanvasHeight)
	g.WindowWidth = number("sizeX", 640, 1, g.CanvasWidth)
	g.WindowHeight = number("sizeY", 180, 1, g.CanvasHeight)
	g.NameX = number("namePrintX", 0, 0, g.CanvasWidth)
	g.NameY = number("namePrintY", 200, 0, g.CanvasHeight)
	g.NameWidth = number("nameSizeX", 640, 1, g.CanvasWidth)
	g.NameHeight = number("nameSizeY", 100, 1, g.CanvasHeight)
	return g
}

// BodyX clamps the body origin horizontally.
func (g WindowGeometry) BodyX(text TextSetting) int {
	return Clamp(text.X, 0, g.CanvasWidth-1)
}

// BodyY clamps the body origin vertically.
func (g WindowGeometry) BodyY(text TextSetting) int {
	return Clamp(text.Y, 0, g.CanvasHeight-1)
}

// BodyWidth is the remaining canvas width, leaving a margin of at most 80
// pixels or a quarter of the canvas.
func (g WindowGeometry) BodyWidth(text TextSetting) int {
	return max(1, g.CanvasWidth-g.BodyX(text)-min(80, g.CanvasWidth/4))
}

// BodyHeight is the remaining canvas height, leaving a margin of at most 10
// pixels or a quarter of the canvas.
func (g WindowGeometry) BodyHeight(text TextSetting) int {
	return max(1, g.CanvasHeight-g.BodyY(text)-min(10, g.CanvasHeight/4))
}

// FontWeight validates the configured Android font weight: out-of-range
// values fall back to 700.
func FontWeight(game map[string]string) int {
	weight := Number(game, "fontWeight", 700)
	if weight < 0 || weight > 1000 {
		return 700
	}
	return weight
}

// ConfigColor reads prefixR/G/B from config, clamps each component to 0..255,
// and returns opaque ARGB. Missing components take the matching byte of
// fallback, like DialogueStyle.color().
func ConfigColor(config map[string]string, prefix string, fallback uint32) uint32 {
	component := func(key string, defaultValue uint32) uint32 {
		return uint32(Clamp(Number(config, key, int(defaultValue)), 0, 255))
	}
	r := component(prefix+"R", (fallback>>16)&0xff)
	g := component(prefix+"G", (fallback>>8)&0xff)
	b := component(prefix+"B", fallback&0xff)
	return 0xff000000 | r<<16 | g<<8 | b
}
