package rt

import (
	"bytes"
	"image"
	"math"
	"strings"

	"kizuna/enginego/brand/yuris/emote"
)

const (
	emoteMissing         = "gfx.emote.missing"
	emoteInvalid         = "gfx.emote.unsupported"
	maxEmotePlayers      = 4
	maxEmoteSurfaceBytes = 96 << 20
)

type emoteBackend struct {
	load      func([]byte) ([]byte, bool)
	key       *uint32
	players   map[string]*emoteLayer
	previous  uint32
	haveClock bool
	ready     bool
	warned    map[string]bool
}

type emoteLayer struct {
	player    *emote.Player
	layer     *Layer
	file      string
	published *rsSurface
}

// EnableEmote is opt-in. A decoder, a library name or a PSB extension alone
// must not advertise a feature that a particular game cannot render.
func (g *GfxState) EnableEmote(loader func([]byte) ([]byte, bool), key *uint32) bool {
	if loader == nil || g.emote != nil {
		return false
	}
	g.emote = &emoteBackend{load: loader, players: make(map[string]*emoteLayer), warned: make(map[string]bool)}
	if key != nil {
		k := *key
		g.emote.key = &k
	}
	return true
}

func (g *GfxState) EmoteCapability() int64 {
	if g.emote != nil && g.emote.ready {
		return 1
	}
	return 0
}

func (g *GfxState) openEmote(file []byte) (*emote.Player, *image.NRGBA, bool) {
	b := g.emote
	if b == nil {
		return nil, nil, false
	}
	data, ok := b.load(file)
	if !ok {
		if ext := string(file); len(ext) >= 4 && strings.EqualFold(ext[len(ext)-4:], ".psb") {
			g.emoteDiag("CG", emoteMissing, "PSB resource unavailable")
		}
		return nil, nil, false
	}
	if len(data) < 4 || (!bytes.Equal(data[:4], []byte("PSB\x00")) && !bytes.Equal(data[:3], []byte("mdf"))) {
		g.emoteDiag("CG", emoteInvalid, "resource is not a supported PSB container")
		return nil, nil, false
	}
	doc, err := emote.Parse(data, b.key)
	if err != nil {
		g.emoteDiag("CG", emoteInvalid, "PSB parser: %v", err)
		return nil, nil, false
	}
	player, err := emote.NewPlayer(doc)
	if err != nil {
		g.emoteDiag("CG", emoteInvalid, "PSB model: %v", err)
		return nil, nil, false
	}
	pixels, _ := player.Render()
	if !emoteHasPixels(pixels) {
		g.emoteDiag("CG", emoteInvalid, "PSB base pose produced no supported pixels")
		return nil, nil, false
	}
	for _, w := range player.Warnings() {
		g.emoteDiag("CG", emoteInvalid, "%s", w)
	}
	return player, pixels, true
}

// ProbeEmote is optional startup evidence for scripts that branch on
// SYSTEMINFO[EMOTE] before their first character CG. No layer is created.
func (g *GfxState) ProbeEmote(file []byte) bool {
	if _, _, ok := g.openEmote(file); ok {
		g.emote.ready = true
		return true
	}
	return false
}

func emoteHasPixels(im *image.NRGBA) bool {
	if im == nil {
		return false
	}
	for i := 3; i < len(im.Pix); i += 4 {
		if im.Pix[i] != 0 {
			return true
		}
	}
	return false
}

func (g *GfxState) emoteCanBind(id string, n int) bool {
	b := g.emote
	if b == nil || b.players[id] == nil && len(b.players) >= maxEmotePlayers {
		return false
	}
	for name, live := range b.players {
		if name != id && live.published != nil {
			n += live.player.ResidentBytes() + len(live.published.pix)
		}
	}
	return n <= maxEmoteSurfaceBytes
}

func (g *GfxState) bindEmote(l *Layer, path []byte, player *emote.Player, im *image.NRGBA) bool {
	b := g.emote
	id := string(l.ID)
	if b == nil || player == nil || im == nil {
		return false
	}
	n := player.ResidentBytes() + len(im.Pix)
	if !g.emoteCanBind(id, n) {
		g.emoteDiag("CG", emoteInvalid, "too many live E-mote surface pixels")
		return false
	}
	binding := &emoteLayer{player: player, layer: l, file: string(path)}
	b.players[id] = binding
	b.ready = true
	g.publishEmote(binding, im)
	l.Texture = TextureRef{Kind: TextureKindNone}
	l.Kind.Size = &SizeU32{Width: uint32(im.Rect.Dx()), Height: uint32(im.Rect.Dy())}
	l.Fill, l.DisplayRect = nil, nil
	l.scaleBase, l.maskTransform = TextureRef{}, 0
	l.AlphaAware = true
	l.ResetStatus()
	return true
}

func (g *GfxState) publishEmote(b *emoteLayer, im *image.NRGBA) {
	if im == nil {
		return
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	out := b.published
	if out == nil || out.w != w || out.h != h || out.shared || out.frozen || out.owner != b.layer || b.layer.surface != out {
		// COPY and SAVE may hold the old pixels. Detach only when someone
		// actually pinned them; the usual animation frame reuses its buffer.
		out = newRSSurface(w, h)
		out.enableUploadTiles()
	}
	changed := b.published != out
	if out.tiles != nil {
		// Pixel compare once per tile. The animation target already contains
		// the whole scene, but transparent/still tiles need no new texture.
		for i := range out.tiles.cells {
			tile := out.uploadTile(i)
			area := tile.area
			dirty := false
			for y := area.Min.Y; y < area.Max.Y; y++ {
				p0 := (y*w + area.Min.X) * 4
				p1 := p0 + area.Dx()*4
				from := im.Pix[im.PixOffset(area.Min.X, y):][:area.Dx()*4]
				if !bytes.Equal(out.pix[p0:p1], from) {
					copy(out.pix[p0:p1], from)
					dirty = true
				}
			}
			if dirty {
				out.dirtyUploadRect(area)
				changed = true
			}
		}
	} else if !bytes.Equal(out.pix, im.Pix) {
		copy(out.pix, im.Pix)
		changed = true
	}
	if changed {
		out.writeRev++
		b.layer.surfaceRev = g.nextTextureSeq()
		b.published = out
		g.setLayerSurface(b.layer, out)
		g.visualRev++
	}
}

// AdvanceEmote uses the same millisecond clock as the VM. Modal playback and
// a paused surface do not accrue display ticks, and uint32 wrap stays valid.
func (g *GfxState) AdvanceEmote(nowMS int64) bool {
	b := g.emote
	if b == nil {
		return false
	}
	now := uint32(nowMS)
	var dt uint32
	if b.haveClock {
		dt = now - b.previous
		if dt > 1<<31 {
			dt = 0
		}
	}
	b.previous, b.haveClock = now, true
	before := g.visualRev
	for path, slot := range b.players {
		n := g.nodes[path]
		if n == nil || n.layer != slot.layer || n.layer.surface != slot.published || n.layer.Texture.Kind != TextureKindNone {
			delete(b.players, path)
			continue
		}
		slot.player.Advance(float64(dt) * .06)
		if slot.layer.Visible && slot.layer.Alpha > 0 {
			if im, dirty := slot.player.Render(); dirty {
				g.publishEmote(slot, im)
			}
		}
	}
	return before != g.visualRev
}

func (g *GfxState) liveEmote(l *Layer) *emoteLayer {
	if l == nil || g.emote == nil || l.Texture.Kind != TextureKindNone {
		return nil
	}
	if b := g.emote.players[string(l.ID)]; b != nil && b.layer == l && b.published == l.surface {
		return b
	}
	return nil
}

func (g *GfxState) emoteDiag(command, code, format string, args ...any) {
	if g.emote == nil || g.emote.warned[code] {
		return
	}
	g.emote.warned[code] = true
	g.pushDiag(command, gfxRecoverable(code, format, args...))
}

func (g *GfxState) emoteTarget(params []gfxParam) *emoteLayer {
	var id []byte
	var idno *int64
	for _, p := range params {
		switch p.Name {
		case "ID":
			id, _ = p.Value.AsBytes()
		case "IDNO":
			if v, ok := p.Value.AsInt(); ok {
				idno = &v
			}
		}
	}
	if len(id) == 0 {
		return nil
	}
	path := NormalizePath(id, idno, false).Path
	if node := g.nodes[string(path)]; node != nil {
		return g.liveEmote(node.layer)
	}
	return nil
}

func (g *GfxState) applyEmote(args []ArgValue, codec func([]byte) string) {
	if g.emote == nil {
		return
	}
	params, _ := g.resolveArgs("EMOTE", args)
	slot := g.emoteTarget(params)
	if slot == nil {
		g.emoteDiag("EMOTE", emoteMissing, "E-mote command has no live character layer")
		return
	}
	var timeTicks float64
	var variable string
	var value EngineValue
	var haveValue bool
	for _, p := range params {
		switch p.Name {
		case "TIME":
			timeTicks = max(0, emoteNumber(p.Value)*.06)
		case "VAR":
			variable = codec(p.Value.Str)
		case "SET":
			value, haveValue = p.Value, true
		}
	}
	if variable != "" && haveValue && (value.Kind == ValueFloat || value.Kind == ValueInt) {
		if !slot.player.SetVariable(variable, emoteNumber(value), timeTicks) {
			g.emoteDiag("EMOTE", emoteInvalid, "E-mote variable is not declared by the model")
		}
	}
	for _, p := range params {
		switch p.Name {
		case "BUST", "HAIR", "PARTS", "SMOOTH":
			if (p.Value.Kind == ValueInt || p.Value.Kind == ValueFloat) && !slot.player.SetVariable(p.Name, emoteNumber(p.Value), timeTicks) {
				g.emoteDiag("EMOTE", emoteInvalid, "E-mote controller %s is not supported by this model", p.Name)
			}
		case "E":
			slot.player.SetVisible(emoteNumber(p.Value) != 0)
		case "PLAY", "DPLAY", "STOP", "DSTOP":
			name := codec(p.Value.Str)
			if p.Name == "PLAY" || p.Name == "DPLAY" {
				if !slot.player.Play(name, p.Name == "DPLAY") {
					g.emoteDiag("EMOTE", emoteInvalid, "E-mote timeline is not declared by the model")
				}
			} else {
				slot.player.Stop(name, p.Name == "DSTOP")
			}
		}
	}
	if slot.layer.Visible {
		if im, dirty := slot.player.Render(); dirty {
			g.publishEmote(slot, im)
		}
	}
}

func emoteNumber(v EngineValue) float64 {
	if v.Kind == ValueFloat && !math.IsNaN(v.Float) && !math.IsInf(v.Float, 0) {
		return v.Float
	}
	return float64(v.Int)
}
