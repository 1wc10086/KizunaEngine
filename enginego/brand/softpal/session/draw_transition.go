package session

import (
	"math"

	"kizuna/enginego/core"
)

// The shared fragment shader reserves these modes for PAL's two-image
// weighted transition and byte-indexed scene mask.
const (
	palMaskTransition = 3000
	palSpriteTransition = 3001
)

func (s *Session) sceneMaskTexture(t *sceneTransition, width,height int32) *decodedTexture {
	if t.maskTexture != nil {
		return t.maskTexture
	}
	if width <= 0 || height <= 0 || int64(width)*int64(height)>4096*4096 {
		return nil
	}
	pixels:=make([]byte,int(width)*int(height)*4)
	for i:=0;i<len(pixels);i+=4 {
		if i/4 < len(t.mask) {
			pixels[i]=t.mask[i/4]
		}
		pixels[i+3]=255
	}
	s.nextTextureID++
	t.maskTexture=&decodedTexture{id:s.nextTextureID,width:int(width),height:int(height),rgba:pixels}
	return t.maskTexture
}

func (s *Session) spriteFadeOpLocked(draw *spriteDraw,caps core.DrawListCapabilities,
	surfaces map[*byte]*decodedTexture, tints map[drawTextureTint]*decodedTexture,
	assets map[uint32]*decodedTexture,list *core.DrawList) (core.DrawOp,bool) {
	var result core.DrawOp
	if caps&core.DrawListTransitionPSC==0 || draw.sprite.RenderMode>1 || draw.outgoing.RenderMode>1 {
		return result,false
	}
	next, nextDesc, nextTex, nextOK := s.spriteDrawOpLocked(&draw.sprite,caps,surfaces,tints)
	old, oldDesc, oldTex, oldOK := s.spriteDrawOpLocked(draw.outgoing,caps,surfaces,tints)
	if !nextOK || !oldOK || nextTex==nil || oldTex==nil {
		return result,false
	}
	nextMap, nextBounds, nextSource, ok := spriteFadeProjection(next, nextTex)
	if !ok {
		return result, false
	}
	oldMap, oldBounds, oldSource, ok := spriteFadeProjection(old, oldTex)
	if !ok {
		return result, false
	}
	x := int32(max(0, min(float64(list.Width), math.Floor(min(nextBounds[0], oldBounds[0])))))
	y := int32(max(0, min(float64(list.Height), math.Floor(min(nextBounds[1], oldBounds[1])))))
	right := int32(max(0, min(float64(list.Width), math.Ceil(max(nextBounds[2], oldBounds[2])))))
	bottom := int32(max(0, min(float64(list.Height), math.Ceil(max(nextBounds[3], oldBounds[3])))))
	result = core.DrawOp{Kind: core.OpKindTransition, Tex: next.Tex, MaskTex: old.Tex,
		X: x, Y: y, W: right-x, H: bottom-y, Alpha: next.Alpha, Fade: float64(old.Alpha),
		FxMode: palSpriteTransition, Order: draw.depth}
	// Anchor both inverses in the clipped draw rectangle. The shader only
	// shades the combined bounds, even for a small animated face overlay.
	for i, m := range [2][6]float64{nextMap, oldMap} {
		m[4] += m[0]*float64(x)+m[2]*float64(y)
		m[5] += m[1]*float64(x)+m[3]*float64(y)
		copy(result.FxParams[i*6:], m[:])
	}
	copy(result.FxParams[12:], []float64{nextSource[0], nextSource[1], oldSource[0], oldSource[1]})
	for _, pair := range []struct{desc core.TexDesc; tex *decodedTexture}{{nextDesc,nextTex},{oldDesc,oldTex}} {
		if assets[pair.desc.ID]==nil {
			assets[pair.desc.ID]=pair.tex
			list.Textures=append(list.Textures,pair.desc)
		}
	}
	return result,true
}

// A transition's sprite projection maps atlas pixels into stage coordinates.
// Pack each source corner into an exactly representable 24-bit float so the
// two atlas rectangles fit beside the two inverse transforms on the wire.
func spriteFadeProjection(op core.DrawOp, tex *decodedTexture) (inverse [6]float64,
	bounds [4]float64, source [2]float64, ok bool) {
	if op.Kind != core.OpKindLayer || op.Clip != nil || op.W <= 0 || op.H <= 0 ||
		tex.width <= 0 || tex.height <= 0 || tex.width > 4096 || tex.height > 4096 {
		return
	}
	r := [4]int32{0, 0, int32(tex.width), int32(tex.height)}
	if op.Source != nil {
		r = *op.Source
	}
	if r[0] < 0 || r[1] < 0 || r[2] > int32(tex.width) || r[3] > int32(tex.height) ||
		r[2] <= r[0] || r[3] <= r[1] {
		return
	}
	source = [2]float64{float64(r[0]+4096*r[1]), float64(r[2]-1+4096*(r[3]-1))}
	if m := op.Affine; m != nil {
		det := m[0]*m[3]-m[1]*m[2]
		if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
			return
		}
		inverse = [6]float64{m[3]/det, -m[1]/det, -m[2]/det, m[0]/det, 0, 0}
		inverse[4] = -inverse[0]*m[4]-inverse[2]*m[5]
		inverse[5] = -inverse[1]*m[4]-inverse[3]*m[5]
		bounds = [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for _, x := range [2]float64{float64(r[0]), float64(r[2])} {
			for _, y := range [2]float64{float64(r[1]), float64(r[3])} {
				px, py := m[0]*x+m[2]*y+m[4], m[1]*x+m[3]*y+m[5]
				bounds = [4]float64{min(bounds[0], px), min(bounds[1], py), max(bounds[2], px), max(bounds[3], py)}
			}
		}
	} else {
		sx, sy := float64(r[2]-r[0])/float64(op.W), float64(r[3]-r[1])/float64(op.H)
		inverse = [6]float64{sx, 0, 0, sy, float64(r[0])-sx*float64(op.X), float64(r[1])-sy*float64(op.Y)}
		bounds = [4]float64{float64(op.X), float64(op.Y), float64(op.X)+float64(op.W), float64(op.Y)+float64(op.H)}
	}
	return inverse, bounds, source, true
}
