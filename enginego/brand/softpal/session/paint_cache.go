package session

import (
	"slices"
	"kizuna/enginego/brand/softpal/vm"
)

const paintedSurfaceBudget = 64 << 20

type paintedSurface struct {
	source *decodedTexture
	backup []byte
	solid bool
	color uint32
	paint vm.PaintRequest
	paints []vm.PaintRequest
	texture *decodedTexture
}

func hasPaints(sp *vm.Sprite) bool {
	return sp.Paint.Asset != "" || len(sp.Paints) != 0
}

func sameSurface(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func (s *Session) paintedTextureLocked(tex *decodedTexture, sp *vm.Sprite) []byte {
	if !hasPaints(sp) {
		return tex.rgba
	}
	if result := s.resolvePaintedTextureLocked(tex, sp); result != nil {
		return result.rgba
	}
	return nil
}

// Paint commands depend on the source pixels and the complete ordered
// command list. Motion, position and layer opacity can change independently,
// so keep the resulting surface immutable and reuse its GPU texture ID.
func (s *Session) resolvePaintedTextureLocked(tex *decodedTexture, sp *vm.Sprite) *decodedTexture {
	cached, found := s.paintedSurfaces[sp.Generation]
	if found && cached.source.width == tex.width && cached.source.height == tex.height &&
		cached.source.cellW == tex.cellW && cached.source.cellH == tex.cellH &&
		sameSurface(cached.source.rgba, tex.rgba) && sameSurface(cached.backup, sp.FilterBackup) &&
		cached.solid == sp.Solid && (!sp.Solid || cached.color == sp.Color) &&
		cached.paint == sp.Paint && slices.Equal(cached.paints, sp.Paints) {
		return cached.texture
	}
	pixels := s.replayPaintsLocked(tex, sp)
	if tex.width <= 0 || tex.height <= 0 || uint64(tex.width)*uint64(tex.height)*4 != uint64(len(pixels)) {
		return nil
	}
	result := &decodedTexture{width: tex.width, height: tex.height, cellW: tex.cellW, cellH: tex.cellH, rgba: pixels}
	if len(pixels) > paintedSurfaceBudget {
		return result
	}
	if found {
		s.paintedBytes -= len(cached.texture.rgba)
		delete(s.paintedSurfaces, sp.Generation)
	}
	if s.paintedSurfaces == nil || s.paintedBytes+len(pixels) > paintedSurfaceBudget {
		s.paintedSurfaces = make(map[uint32]paintedSurface)
		s.paintedBytes = 0
	}
	s.paintedSurfaces[sp.Generation] = paintedSurface{
		source: tex, backup: sp.FilterBackup, solid: sp.Solid, color: sp.Color,
		paint: sp.Paint, paints: slices.Clone(sp.Paints), texture: result,
	}
	s.paintedBytes += len(pixels)
	return result
}
