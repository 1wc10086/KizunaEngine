package session

import (
	"math"
	"sort"
	"strings"

	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

type drawTextureTint struct {
	Texture *decodedTexture
	Color uint32
}

func (s *Session) DrawList() core.DrawList {
	return s.DrawListWithCapabilities(0)
}

// DrawListWithCapabilities gives the host immutable PAL textures and ordered
// quads. Keep a software path for effects with different blend/alpha rules.
func (s *Session) DrawListWithCapabilities(caps core.DrawListCapabilities) core.DrawList {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rm == nil || s.machine == nil {
		return core.DrawList{}
	}
	width, height := s.info.Width, s.info.Height
	list := core.DrawList{Version: 1, Width: int32(width), Height: int32(height), Nearest: true, Clear: 0xff000000}
	window := s.machine.Effects
	overlay, supported := s.sceneOverlayLocked(caps, window)
	if !supported {
		list.Unsupported = "softpal scene effect"
		return list
	}
	draws := s.drawListLocked()
	sig := s.textFrameSignature(s.frameSignature(draws))
	sig = overlay.signature(sig)
	if s.list.Sig == sig && s.listCaps == caps {
		s.listDisplayed = true
		return s.list
	}
	draws = append(draws, s.bitmapDrawsLocked()...)
	sort.SliceStable(draws, func(i, j int) bool { return draws[i].depth < draws[j].depth })
	pass := core.DrawPass{Target: core.PassScreen, W: uint32(width), H: uint32(height)}
	assets := make(map[uint32]*decodedTexture)
	surfaces := make(map[*byte]*decodedTexture)
	tints := make(map[drawTextureTint]*decodedTexture)
	for i := range draws {
		draw := &draws[i]
		if draw.outgoing != nil && draw.outgoing.Alpha > 0 && draw.sprite.Alpha > 0 {
			op, ok := s.spriteFadeOpLocked(draw, caps, surfaces, tints, assets, &list)
			if !ok {
				list.Unsupported = "softpal sprite fade"
				return list
			}
			pass.Ops = append(pass.Ops, op)
			continue
		}
		sprite := &draw.sprite
		if draw.outgoing != nil && sprite.Alpha <= 0 {
			sprite = draw.outgoing
		}
		op, desc, texture, supported := s.spriteDrawOpLocked(sprite, caps, surfaces, tints)
		if !supported {
			list.Unsupported = "softpal sprite effect"
			return list
		}
		if op.W == 0 || op.H == 0 {
			continue
		}
		op.Order = draw.depth
		pass.Ops = append(pass.Ops, op)
		if texture != nil && assets[desc.ID] == nil {
			assets[desc.ID] = texture
			list.Textures = append(list.Textures, desc)
		}
	}
	if !s.appendGPUSceneOverlay(&pass, &list, overlay, caps, assets, surfaces) {
		list.Unsupported = "softpal scene capture"
		return list
	}
	list.Sig, list.ListID = sig, sig
	list.Passes = []core.DrawPass{pass}
	// Keep one predecessor during an asynchronous texture upload. Asset IDs
	// live on the decoded texture; dynamically rasterized labels get a new ID.
	s.previousListTextures, s.listTextures = s.listTextures, assets
	s.list, s.listCaps, s.listDraws, s.listOverlay = list, caps, draws, overlay
	s.listSurfaces, s.listTints = surfaces, tints
	s.listDisplayed = true
	return list
}

func (s *Session) spriteDrawOpLocked(sp *vm.Sprite, caps core.DrawListCapabilities, surfaces map[*byte]*decodedTexture, tints map[drawTextureTint]*decodedTexture) (core.DrawOp, core.TexDesc, *decodedTexture, bool) {
	var desc core.TexDesc
	var op core.DrawOp
	mode := sp.RenderMode
	if !s.assets.Registered && mode > 4 {
		mode = 1
	}
	if mode > 2 || sp.Movie != nil || sp.Raster.X != 0 || sp.Raster.Y != 0 {
		return op, desc, nil, false
	}
	if sp.Alpha <= 0 || sp.ScaleX <= 0 || sp.ScaleY <= 0 {
		return op, desc, nil, true
	}
	alpha := float32(min(sp.Alpha, 255))/255
	var texture *decodedTexture
	switch {
	case len(sp.Surface) != 0:
		if sp.Width <= 0 || sp.Height <= 0 || uint64(sp.Width)*uint64(sp.Height)*4 != uint64(len(sp.Surface)) {
			return op, desc, nil, false
		}
		key := &sp.Surface[0]
		texture = surfaces[key]
		if texture == nil {
			texture = s.listSurfaces[key]
		}
		if texture == nil || texture.width != int(sp.Width) || texture.height != int(sp.Height) ||
			texture.cellW != int(sp.CellWidth) || texture.cellH != int(sp.CellHeight) {
			texture = &decodedTexture{width: int(sp.Width), height: int(sp.Height), rgba: sp.Surface, cellW: int(sp.CellWidth), cellH: int(sp.CellHeight)}
		}
		surfaces[key] = texture
	case sp.Solid:
		if !hasPaints(sp) && (caps&core.DrawListSolidRects == 0 || sp.RotZ%512 != 0) {
			return op, desc, nil, false
		}
		if strings.EqualFold(sp.Asset, "BK_BLACK") || strings.EqualFold(sp.Asset, "BK_WHITE") {
			normalized := *sp
			normalized.X, normalized.Y, normalized.ScaleX, normalized.ScaleY = 0, 0, 100, 100
			sp = &normalized
		}
		texture = &decodedTexture{width: int(sp.Width), height: int(sp.Height)}
	default:
		texture = s.loadTexture(sp.Asset)
		if texture == nil {
			return op, desc, nil, true
		}
	}
	if hasPaints(sp) {
		painted := s.resolvePaintedTextureLocked(texture, sp)
		if painted == nil {
			return op, desc, nil, false
		}
		if sp.Solid {
			normalized := *sp
			normalized.Solid, normalized.TintSet = false, false
			sp = &normalized
		}
		texture = painted
	}
	l, t, r, b := spriteSourceRect(sp, texture)
	w, h := r-l, b-t
	if w <= 0 || h <= 0 {
		return op, desc, nil, true
	}
	centerX := float64(int64(sp.X)-int64(sp.CenterX)) + float64(w)/2
	centerY := float64(int64(sp.Y)-int64(sp.CenterY)) + float64(h)/2
	sx, sy := float64(sp.ScaleX)/100, float64(sp.ScaleY)/100
	if sp.ScaleAtOrigin {
		centerX += float64(w)*(sx-1)/2
		centerY += float64(h)*(sy-1)/2
	}
	op = core.DrawOp{Alpha: alpha, X: int32(centerX-float64(w)*sx/2), Y: int32(centerY-float64(h)*sy/2),
		W: int32(float64(w)*sx), H: int32(float64(h)*sy)}
	if mode == 2 {
		// The screen is opaque and PAL adds the source premultiplied by
		// texture and layer alpha, which is the wire's plus blend.
		op.Blend = 1
	}
	if sp.Solid {
		if sx != 1 || sy != 1 {
			return op, desc, nil, false
		}
		op.Kind, op.Color = core.OpKindSolid, sp.Color
		return op, desc, nil, true
	}
	rotation := sp.RotZ%512
	if rotation != 0 || sx != 1 || sy != 1 || l != 0 || t != 0 || r != texture.width || b != texture.height {
		if caps&core.DrawListAffineLayers == 0 {
			return op, desc, nil, false
		}
		sin, cos := math.Sincos(float64(rotation)*(2*math.Pi/512))
		xx, yx, xy, yy := cos*sx, sin*sx, -sin*sy, cos*sy
		op.Affine = &[6]float64{xx, yx, xy, yy, centerX-xx*(float64(l)+float64(w)/2)-xy*(float64(t)+float64(h)/2),
			centerY-yx*(float64(l)+float64(w)/2)-yy*(float64(t)+float64(h)/2)}
		op.Source = &[4]int32{int32(l), int32(t), int32(r), int32(b)}
		op.W, op.H = int32(w), int32(h)
	}
	if sp.TintSet && sp.Color&0xffffff != 0xffffff {
		key := drawTextureTint{Texture: texture, Color: sp.Color & 0xffffff}
		tinted := tints[key]
		if tinted == nil {
			tinted = s.listTints[key]
		}
		if tinted == nil {
			view := *texture
			view.id, view.tinted, view.tint = 0, true, key.Color
			tinted = &view
		}
		if tints != nil {
			tints[key] = tinted
		}
		texture = tinted
	}
	if texture.id == 0 {
		s.nextTextureID++
		texture.id = s.nextTextureID
	}
	op.Tex = texture.id
	desc = core.TexDesc{ID: texture.id, W: uint32(texture.width), H: uint32(texture.height), Rev: 1}
	if sp.Surface != nil {
		desc.Kind = core.TexOffscreen
	}
	return op, desc, texture, true
}

// BakeTextureInto converts PAL's straight RGBA to the premultiplied BGRA
// expected by Flutter. Textures are uploaded on cache misses, not each frame.
func (s *Session) BakeTextureInto(id uint32, dst []byte) (core.BakedTexInfo, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.listTextures[id]
	if p == nil {
		p = s.previousListTextures[id]
	}
	if p == nil || len(dst) < len(p.rgba) {
		return core.BakedTexInfo{}, 0
	}
	if p.tinted {
		r, g, b := uint32(byte(p.tint>>16)), uint32(byte(p.tint>>8)), uint32(byte(p.tint))
		for i := 0; i < len(p.rgba); i += 4 {
			src, out := p.rgba[i:i+4], dst[i:i+4]
			a := uint32(src[3])
			out[0], out[1], out[2], out[3] = byte(uint32(src[2])*a*b/65025),
				byte(uint32(src[1])*a*g/65025), byte(uint32(src[0])*a*r/65025), src[3]
		}
	} else {
		for i := 0; i < len(p.rgba); i += 4 {
			src, out := p.rgba[i:i+4], dst[i:i+4]
			a := uint16(src[3])
			out[0], out[1], out[2], out[3] = byte(uint16(src[2])*a/255), byte(uint16(src[1])*a/255), byte(uint16(src[0])*a/255), src[3]
		}
	}
	return core.BakedTexInfo{W: p.width, H: p.height, Rev: 1}, len(p.rgba)
}

// A save or scene transition can need the previous pixels even when the
// display has used quads exclusively. Rasterize the stored draw order on
// demand, leaving Compose's published-frame signature untouched.
func (s *Session) previousPixelsLocked() []byte {
	if !s.listDisplayed {
		return s.framePixels
	}
	w, h := s.info.Width, s.info.Height
	pixels := make([]byte, w*h*4)
	s.drawSceneLocked(pixels, w, h, s.listDraws, vm.WindowEffects{})
	overlay := s.listOverlay
	if overlay.transition != nil {
		overlay.transition.draw(pixels, w, h, overlay.elapsed)
	}
	if overlay.x != 0 || overlay.y != 0 {
		s.shiftFrameLocked(pixels, w, h, overlay.x, overlay.y)
	}
	if overlay.flashAlpha != 0 {
		flashFrame(pixels, overlay.flashColor, overlay.flashAlpha)
	}
	return pixels
}

func (s *Session) resetDrawListLocked() {
	s.list = core.DrawList{}
	s.listDraws = nil
	s.paintedSurfaces, s.paintedBytes = nil, 0
	s.listOverlay = gpuSceneOverlay{}
	s.listTextures, s.previousListTextures = nil, nil
	s.listSurfaces, s.listTints = nil, nil
	s.bitmapLines = nil
	s.waitMarkCache = waitMarkCache{}
	s.listDisplayed = false
}

var _ core.DrawListReporter = (*Session)(nil)
var _ core.DrawListCapabilityReporter = (*Session)(nil)
var _ core.DrawListBakeProvider = (*Session)(nil)
