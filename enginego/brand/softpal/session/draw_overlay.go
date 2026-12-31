package session

import (
	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

// Keep screen-level effects after the ordered PAL layers. The previous
// presented scene is retained so saves and interrupted fades can capture it.
type gpuSceneOverlay struct {
	transition *sceneTransition
	elapsed, serial uint32
	x, y int32
	flashColor uint32
	flashAlpha float32
}

func (s *Session) sceneOverlayLocked(caps core.DrawListCapabilities, window vm.WindowEffects) (gpuSceneOverlay, bool) {
	var overlay gpuSceneOverlay
	if window.Raster.X != 0 || window.Raster.Y != 0 {
		return overlay, false
	}
	if effect := s.transition; effect != nil {
		overlay.elapsed = s.totalMS - effect.started
		if overlay.elapsed >= effect.duration {
			s.transition = nil
		} else {
			mask := effect.id >= 10 && effect.id <= 49
			if effect.id != 1 && effect.id != 3 && effect.id != 5 && !mask {
				return overlay, false
			}
			if mask && caps&core.DrawListTransitionPSC == 0 {
				return overlay, false
			}
			if effect.id == 3 && caps&core.DrawListAffineLayers == 0 {
				return overlay, false
			}
			overlay.transition, overlay.serial = effect, s.effectSerial
		}
	}
	overlay.x, overlay.y = window.ShakeOffset(s.totalMS)
	overlay.flashColor, overlay.flashAlpha = window.FlashColor(s.totalMS)
	if caps&core.DrawListSolidRects == 0 && (overlay.flashAlpha != 0 ||
		overlay.transition != nil && overlay.transition.id == 5) {
		return overlay, false
	}
	return overlay, true
}

func (o gpuSceneOverlay) signature(sig uint64) uint64 {
	if o.transition != nil {
		sig = (sig ^ uint64(o.serial)) * 1099511628211
		sig = (sig ^ uint64(o.elapsed)) * 1099511628211
	}
	return effectSignature(sig, o.x, o.y, o.flashColor, o.flashAlpha, vm.RasterEffect{}, 0)
}

func (o gpuSceneOverlay) transitionAlpha() int32 {
	progress := float32(o.elapsed) / float32(o.transition.duration)
	if o.transition.id == 5 {
		return int32(progress * 255)
	}
	return int32((1 - progress) * 255)
}

func (s *Session) appendGPUSceneOverlay(pass *core.DrawPass, list *core.DrawList, overlay gpuSceneOverlay,
	caps core.DrawListCapabilities, assets map[uint32]*decodedTexture, surfaces map[*byte]*decodedTexture) bool {
	width, height := int32(pass.W), int32(pass.H)
	if overlay.transition != nil {
		alpha := overlay.transitionAlpha()
		if overlay.transition.id == 1 || overlay.transition.id == 3 || overlay.transition.id >= 10 {
			sprite := vm.Sprite{
				Surface: overlay.transition.pixels, Width: width, Height: height,
				ScaleX: 100, ScaleY: 100, Alpha: alpha,
			}
			if overlay.transition.id == 3 {
				w, h, x, y := transitionCrop(width, height, overlay.elapsed, overlay.transition.duration)
				sprite.Alpha = 255
				if w == 0 || h == 0 {
					sprite.Alpha = 0
				}
				sprite.X, sprite.Y = x, x
				sprite.Rect = [4]int32{x,y,x+w,y+h}
			}
			if overlay.transition.id >= 10 {
				sprite.Alpha = 255
			}
			op, desc, texture, ok := s.spriteDrawOpLocked(&sprite, caps, surfaces, nil)
			if !ok {
				return false
			}
			if texture != nil {
				if overlay.transition.id >= 10 {
					mask := s.sceneMaskTexture(overlay.transition, width, height)
					if mask == nil {
						return false
					}
					op.Kind, op.FxMode, op.MaskTex = core.OpKindTransition, palMaskTransition, mask.id
					op.FxParams[0] = float64(alpha)
					op.FxParams[1] = float64(min(len(overlay.transition.mask), int(width)*int(height)))
					if assets[mask.id] == nil {
						assets[mask.id] = mask
						list.Textures = append(list.Textures, core.TexDesc{ID:mask.id,W:uint32(width),H:uint32(height),Rev:1})
					}
				}
				op.Order = 2147483647
				pass.Ops = append(pass.Ops, op)
				if assets[desc.ID] == nil {
					assets[desc.ID] = texture
					list.Textures = append(list.Textures, desc)
				}
			}
		} else if alpha != 0 {
			pass.Ops = append(pass.Ops, core.DrawOp{
				Kind: core.OpKindSolid, W: width, H: height, Color: 0xffffffff, Order: 2147483647,
				Alpha: float32(alpha) / 255,
			})
		}
	}
	if overlay.x != 0 || overlay.y != 0 {
		// Shifting the composed canvas would discard its off-screen pixels.
		// Apply the same shifted viewport to every translated draw op.
		clip := [4]int32{max(0, overlay.x), max(0, overlay.y), min(width, width+overlay.x), min(height, height+overlay.y)}
		if clip[0] >= clip[2] || clip[1] >= clip[3] {
			pass.Ops = pass.Ops[:0]
		} else {
			for i := range pass.Ops {
				op := &pass.Ops[i]
				op.X += overlay.x
				op.Y += overlay.y
				op.Clip = &clip
				if op.Affine != nil {
					op.Affine[4] += float64(overlay.x)
					op.Affine[5] += float64(overlay.y)
				}
			}
		}
	}
	if overlay.flashAlpha != 0 {
		pass.Ops = append(pass.Ops, core.DrawOp{
			Kind: core.OpKindSolid, W: width, H: height, Order: 2147483647,
			Color: 0xff000000 | overlay.flashColor&0xffffff, Alpha: overlay.flashAlpha,
		})
	}
	return true
}
