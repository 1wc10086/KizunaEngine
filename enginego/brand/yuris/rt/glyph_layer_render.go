package rt

import (
	"errors"
	"image"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/glyph"
)

// LayerTextPainter rasterizes a script draw in the target's coordinate space.
// It never lays out automatic TEXT itself; that path supplies its own cells.
type LayerTextPainter interface {
	PaintText(pixels []byte, width, height int, draw TextDraw) bool
}

// A painter that knows its ink bounds can invalidate a few upload tiles. The
// old painter contract remains valid; it conservatively dirties the whole layer.
type boundedTextPainter interface {
	paintText(pixels []byte, width, height int, draw TextDraw) image.Rectangle
}

// SetLayerTextPainter binds a per-game font catalog. The painter is called on
// the same serialized path as CGACT, with no synchronous Dart callback.
func (g *GfxState) SetLayerTextPainter(p LayerTextPainter) { g.layerTextPainter = p }

func (v *Vm) loadFontCatalog() {
	g, ok := v.gfxHost.(*GfxState)
	if !ok || v.fontCatalogLoaded {
		return
	}
	p, ok := g.layerTextPainter.(*GameTextPainter)
	if !ok {
		return
	}
	v.fontCatalogLoaded = true
	names, fallback := p.FontCatalog(v.Codec())
	v.SetFontFamilies(names)
	var engineNames [][]byte
	for _, name := range [...]string{"ＭＳ ゴシック", "標準ゴシック", "ＭＳ Ｐゴシック", "ＭＳ 明朝", "標準明朝"} {
		if raw, d := v.Codec().Encode(name); d.Code == "" {
			engineNames = append(engineNames, raw)
		}
	}
	v.SetFontSelectionMeta(engineNames, fallback)
}

// GameTextPainter keeps font blobs and glyph caches scoped to a game session.
type GameTextPainter struct {
	source       *glyph.Source
	renderer     *glyph.Renderer
	catalog      []scriptFont
	catalogCodec format.Codec
	haveCatalog  bool
	// display is the text decode boundary (codec + optional SJIS tunnel table).
	// Zero value keeps the historical behaviour: every draw decodes with the
	// codec stored on the draw itself.
	display format.DisplayConfig
	// defaultFace is a host-selected family used only where the engine would
	// otherwise fall back to its stock/ platform default. An installed explicit
	// FONT[NAME]/FONT[NO] still wins, and a patch remap face wins over both.
	defaultFace *glyph.Face
	// forced is an optional patch font face + its own renderer (FONTCHANGER
	// route). The renderer is mandatory: glyph.Renderer rejects a Face that
	// does not belong to its own Source, so a patch face cannot be rasterized
	// by the game renderer. When set the face wins over both FONT[NAME] and
	// FONT[NO]; the game/system source stays available for per-glyph fallback.
	forced     *glyph.Face
	forcedRend *glyph.Renderer
}

type scriptFont struct {
	name []byte
	face glyph.Face
}

// SetDefaultFontFamily chooses a host preference for the engine's "default"
// face. It is deliberately not a global override: installed script FONT
// selections and patch remap faces retain their higher precedence.
func (p *GameTextPainter) SetDefaultFontFamily(family string) bool {
	face, ok := p.source.FindFamily(family)
	if !ok {
		return false
	}
	p.defaultFace = &face
	p.haveCatalog = false // The catalog's fallback row must follow the new choice.
	return true
}

func (p *GameTextPainter) defaultOrSourceFace() (glyph.Face, error) {
	if p.defaultFace != nil && p.defaultFace.Valid() {
		return *p.defaultFace, nil
	}
	return p.source.DefaultFace()
}

// FontCatalog enumerates only representable names and puts the actual fallback
// first. Numeric FONT selection reads the same ordering as FONTINFO[NO].
func (p *GameTextPainter) FontCatalog(codec format.Codec) (names [][]byte, defaultName []byte) {
	if !p.haveCatalog || p.catalogCodec != codec {
		p.haveCatalog, p.catalogCodec = true, codec
		p.catalog = p.catalog[:0]
		seen := make(map[string]struct{})
		appendFace := func(name string, face glyph.Face) {
			raw, d := codec.Encode(name)
			if d.Code != "" || len(raw) == 0 {
				return
			}
			if _, ok := seen[string(raw)]; !ok {
				seen[string(raw)] = struct{}{}
				p.catalog = append(p.catalog, scriptFont{raw, face})
			}
		}
		if face, err := p.defaultOrSourceFace(); err == nil {
			appendFace(p.source.FamilyOf(face), face)
		}
		for _, e := range p.source.Catalog() {
			appendFace(e.Name, e.Face)
		}
	}
	for _, face := range p.catalog {
		names = append(names, face.name)
	}
	if face, err := p.defaultOrSourceFace(); err == nil {
		defaultName, _ = codec.Encode(p.source.FamilyOf(face))
	}
	return names, defaultName
}

func NewGameTextPainter(gameRoot string) (*GameTextPainter, error) {
	source, err := glyph.LoadGame(gameRoot)
	if err != nil {
		return nil, err
	}
	renderer := glyph.NewRenderer(source, glyph.CacheLimits{})
	// The reference soft renderer allows recovered gradient styles.
	renderer.SetPolicy(glyph.PolicyReference)
	renderer.SetFallback(true)
	return &GameTextPainter{source: source, renderer: renderer}, nil
}

// SetDisplayConfig injects the display decode boundary (global codec plus an
// optional SJIS tunnel table). Clearing the tunnel restores plain decoding.
//
// Only decoding changes: the tunnel is consulted for draw bytes, never for
// font family names, and a nil tunnel keeps the exact fast path the painter
// used before this hook existed.
func (p *GameTextPainter) SetDisplayConfig(config format.DisplayConfig) {
	p.display = config
}

// SetForcedFont pins every draw to one validated patch face, overriding both
// FONT[NAME] and FONT[NO] (the FONTCHANGER remap-font route: the whole game is
// re-mapped, so a script that names a stock family must still get the patch
// glyphs). It does not merge the patch source into the game source; the game
// and system faces remain available for per-glyph fallback.
//
// A nil source (or one with no usable face) returns the glyph error and leaves
// the previous override untouched, so a bad patch cannot silently blank text.
func (p *GameTextPainter) SetForcedFont(src *glyph.Source) error {
	if src == nil {
		return errors.New("glyph: forced font source is nil")
	}
	// Only the supplied source can own this face. Prefer its first embedded
	// family over the device default (a small remap font need not resemble it).
	catalog := src.Catalog()
	var face glyph.Face
	for _, family := range catalog {
		if family.Origin == glyph.OriginEmbedded {
			face = family.Face
			break
		}
	}
	if !face.Valid() {
		return errors.New("glyph: patch font has no embedded face")
	}
	// Dedicated renderer bound to the patch source: a Face is only valid in
	// the Source that produced it, so the game renderer cannot rasterize it.
	rend := glyph.NewRenderer(src, glyph.CacheLimits{})
	rend.SetPolicy(glyph.PolicyReference)
	rend.SetFallback(true)
	p.forced, p.forcedRend = &face, rend
	p.renderer.ClearCache()
	return nil
}

// ClearForcedFont removes a previously installed patch face override.
func (p *GameTextPainter) ClearForcedFont() {
	if p.forced == nil {
		return
	}
	p.forced, p.forcedRend = nil, nil
	p.renderer.ClearCache()
}

// decodeDraw decodes one draw's bytes through the configured text boundary.
func (p *GameTextPainter) decodeDraw(raw []byte, codec format.Codec) string {
	if p.display.Tunnel == nil {
		return codec.Decode(raw)
	}
	return format.NewTextCodecWithTunnel(p.display.Default, p.display.Tunnel).
		DecodeLossyString(raw)
}

func (p *GameTextPainter) PaintText(pixels []byte, w, h int, d TextDraw) bool {
	return !p.paintText(pixels, w, h, d).Empty()
}

func (p *GameTextPainter) paintText(pixels []byte, w, h int, d TextDraw) image.Rectangle {
	if d.X < -1<<30 || d.X > 1<<30 || d.Y < -1<<30 || d.Y > 1<<30 {
		return image.Rectangle{}
	}
	s := d.Style
	// NAME is a family name, not display text: the tunnel maps dialogue bytes,
	// so resolving it through the tunnel would corrupt non-CP932 family names.
	name := strings.TrimSpace(d.Codec.Decode(s.Name))
	rend := p.renderer
	var face glyph.Face
	if p.forced != nil && p.forced.Valid() {
		// Patch font: the whole game is re-mapped, so NAME/NO must not win.
		face, rend = *p.forced, p.forcedRend
	} else if name != "" {
		face, _ = p.source.FindFamily(name)
	} else if s.FontNo != nil && *s.FontNo > 0 {
		if !p.haveCatalog || p.catalogCodec != d.Codec {
			p.FontCatalog(d.Codec)
		}
		if *s.FontNo <= int64(len(p.catalog)) {
			face = p.catalog[*s.FontNo-1].face
		}
	}
	if !face.Valid() {
		var err error
		switch {
		case s.FontNo != nil && *s.FontNo > 0 && name == "":
			// An explicit out-of-range font index is the reference's
			// glyph.missing case, not an invitation to substitute a family.
			return image.Rectangle{}
		default:
			// A missing named family or the unnamed default uses the host's
			// chosen default, exactly like TextComposer::set_default_font.
			face, err = p.defaultOrSourceFace()
		}
		if err != nil {
			return image.Rectangle{}
		}
		rend = p.renderer
	}
	sx, sy := int(s.SizeX), int(s.SizeY)
	if sx <= 0 {
		sx = int(DefaultFontSize)
	}
	if sy <= 0 {
		sy = int(DefaultFontSize)
	}
	style := glyph.Style{
		Face: face, SX: sx, SY: sy, Bold: s.Bold, AA: glyph.AAGrayscale,
		Color: s.Color, Color2: s.Color, Gradation: int(s.Gradation),
		DrawMode: glyph.DrawMode(s.DrawMode),
	}
	if s.Color2 != nil {
		style.Color2 = *s.Color2
	}
	if !s.Antialias {
		style.AA = glyph.AANone
	}
	y := int(d.Y) + rend.AscentPx(face, sy)
	x := int(d.X)
	offsets, n := d.CompositeOffsets()
	chars := p.decodeDraw(d.Bytes, d.Codec)
	bounds := image.Rect(0, 0, w, h)
	var dirty image.Rectangle
	for _, ch := range chars {
		if ch == 0 {
			break
		}
		im, err := rend.RenderGlyph(ch, style)
		if err != nil || im == nil {
			// A missing glyph does not erase the following dialogue. Preserve
			// its half/full-width space when no fallback face contains it.
			x += rend.CellWidth(style, ch >= utf8.RuneSelf)
			continue
		}
		if im.W != 0 && im.H != 0 {
			for _, off := range offsets[:n] {
				px, py := x+int(off[0]), y+int(off[1])
				x0, y0 := px+im.X, py+im.Y
				ink := image.Rect(x0, y0, x0+im.W, y0+im.H).Intersect(bounds)
				if !ink.Empty() {
					im.DrawOnto(pixels, w, h, px, py, style.DrawMode == glyph.DrawBlend)
					dirty = dirty.Union(ink)
				}
			}
		}
		x += int((int64(im.Advance) + 128) / 256)
		if x >= w+256 {
			break
		}
	}
	return dirty
}

func (c *FrameComposer) applyCurrentText(layer *Layer, draws []TextDraw, pageClear bool) {
	if layer == nil || layer.IsGroup() {
		return
	}
	r := c.commandRenderCtx()
	base := r.baseCommandSurface(layer, false)
	w, h := 0, 0
	if base != nil {
		w, h = base.w, base.h
	}
	if size := layer.ImageSize(); size != nil && size.Width != 0 && size.Height != 0 {
		if !validLayerSurfaceSize(int64(size.Width), int64(size.Height)) {
			return
		}
		w, h = int(size.Width), int(size.Height)
	}
	if !validLayerSurfaceSize(int64(w), int64(h)) {
		return
	}
	if !pageClear && (len(draws) == 0 || c.state.layerTextPainter == nil) {
		return
	}
	var out *rsSurface
	// A text surface is owned by this live layer. Reuse it for the next reveal
	// batch; cloning a full-size message window for every glyph makes CPU and
	// memory traffic scale with the whole canvas instead of the changed text.
	//
	// Reuse is only safe when nothing else aliases the working buffer. A COPY
	// snapshot or SAVE capture marks the surface shared; appending glyphs into
	// it would then rewrite command-time pixels those holders already observed.
	if layer.surface != nil && layer.surface.textOwned && !layer.surface.shared &&
		layer.surface.w == w && layer.surface.h == h {
		out = layer.surface
		if pageClear {
			out.fill([4]uint8{})
		}
	} else {
		switch {
		case pageClear || base == nil:
			out = newRSSurface(w, h)
		case w == base.w && h == base.h:
			// The base may be a shared or frozen surface (asset, snapshot);
			// clone so glyph writes never reach a command-time holder.
			out = base.clone()
		case base.w == 1 && base.h == 1:
			out = newRSSurface(w, h)
			out.fill([4]uint8(base.pix[:4]))
		default:
			out = resizeNearest(base, w, h)
		}
	}
	// Glyph writes mutate this buffer in place, so it is never frozen and
	// never shared until a consumer pins it.
	out.frozen, out.shared = false, false
	var dirty image.Rectangle
	if pageClear {
		dirty = out.bounds()
	}
	if painter := c.state.layerTextPainter; painter != nil {
		if bounded, ok := painter.(boundedTextPainter); ok {
			for _, draw := range draws {
				dirty = dirty.Union(bounded.paintText(out.pix, w, h, draw))
			}
		} else {
			for _, draw := range draws {
				if painter.PaintText(out.pix, w, h, draw) {
					dirty = out.bounds()
				}
			}
		}
	}
	if !dirty.Empty() {
		out.enableUploadTiles()
		out.dirtyUploadRect(dirty)
		// DRAWMODE=replace may write transparent texels even into an opaque
		// base; do not let the compositor use its opaque fast path after it.
		out.opaque = false
		// Later appends may mutate this surface. Pixel consumers such as COPY
		// must freeze their own bytes instead of retaining this working buffer.
		out.textOwned = true
		out.textRev++
		out.scratch = true
		layer.AlphaAware = true
		if layer.surface == out {
			// setLayerSurface treats an identical pointer as unchanged; the pixels
			// did change in place, so downstream frame and texture caches need a revision.
			layer.surfaceRev = c.state.nextTextureSeq()
		} else {
			c.state.setLayerSurface(layer, out)
		}
	}
}

// maxPendingLayerTextDraws 是单层**待烘焙**绘制项上限。到顶先烘焙再排队，
// 防止逐字路径在一次像素读取之间堆积整页字形。
const maxPendingLayerTextDraws = 512

// Script renderers often send CGACT[TEXT] once per character. Adjacent draws
// share one copy of their layer; every pixel reader first flushes that layer,
// so COPY, CGINFO, MERGE and SAVE still observe command-time pixels.
func (g *GfxState) queueLayerText(layer *Layer, draw TextDraw) {
	if g.pendingTextLayers == nil {
		g.pendingTextLayers = make(map[string]*Layer)
	}
	if len(layer.textDraws) >= maxPendingLayerTextDraws {
		g.flushLayerText(layer)
	}
	layer.textDraws = append(layer.textDraws, draw)
	g.pendingTextLayers[string(layer.ID)] = layer
}

func (g *GfxState) discardLayerText(layer *Layer) {
	if len(layer.textDraws) != 0 {
		clear(layer.textDraws)
		layer.textDraws = layer.textDraws[:0]
		delete(g.pendingTextLayers, string(layer.ID))
	}
}

func (g *GfxState) flushLayerText(layer *Layer) {
	if g.pixelComposer == nil || len(layer.textDraws) == 0 {
		return
	}
	g.pixelComposer.applyCurrentText(layer, layer.textDraws, false)
	g.discardLayerText(layer)
}

func (g *GfxState) flushFrameText() {
	for _, layer := range g.pendingTextLayers {
		g.flushLayerText(layer)
	}
}

func (g *GfxState) commitTextFrame(layer *Layer, steps []TextStep) {
	if layer == nil || g.pixelComposer == nil || len(steps) == 0 {
		return
	}
	// Only the suffix after the last clear contributes to the surface. Batch
	// its glyphs so a fast reveal clones the canvas once, not once per glyph.
	clearPage := false
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].Kind == TextStepPageClear {
			clearPage = true
			steps = steps[i+1:]
			break
		}
	}
	draws := make([]TextDraw, 0, len(steps))
	for _, step := range steps {
		if step.Kind != TextStepGlyph {
			continue
		}
		d := step.Glyph
		style := g.styleSnapshot()
		if slot, ok := g.text.Slots.At(int(d.BNO)); ok {
			style = slot
		}
		style.SizeX, style.SizeY = int64(d.Width), int64(d.Height)
		style.Color, style.Color2 = d.FG, &d.BG
		style.Antialias, style.Bold = d.Antialias, d.Bold
		style.Gradation, style.DrawMode = int64(d.Gradation), int64(d.DrawMode)
		draws = append(draws, TextDraw{Target: layer.ID, Bytes: d.Bytes, Codec: d.Codec, X: d.X, Y: d.Y, Style: style})
	}
	if clearPage {
		g.discardLayerText(layer)
	} else {
		g.flushLayerText(layer)
	}
	g.pixelComposer.applyCurrentText(layer, draws, clearPage)
}
