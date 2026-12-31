package session

import (
	"math"

	"kizuna/enginego/core"
)

// Savepoints capture the last presented frame on every ADV line. At 128x72
// a thumbnail needs only one percent of the 720p samples. Traverse the retained
// GPU quads at those coordinates so a savepoint does not rasterize a full frame.
func (s *Session) sampleRetainedListLocked(width, height, block int) []byte {
	if len(s.list.Passes) != 1 || s.list.Passes[0].Target != core.PassScreen ||
		s.list.Width <= 0 || s.list.Height <= 0 || width <= 0 || height <= 0 || block <= 0 {
		return nil
	}
	pixels := make([]byte, width*height*4)
	fillSurface(pixels, width, height, [4]int32{}, s.list.Clear)
	for _, op := range s.list.Passes[0].Ops {
		if !s.sampleThumbnailOp(pixels, width, height, block, op) {
			return nil
		}
	}
	return pixels
}

func (s *Session) sampleThumbnailOp(pixels []byte, width, height, block int, op core.DrawOp) bool {
	if op.W <= 0 || op.H <= 0 || op.Alpha <= 0 {
		return true
	}
	if op.Blend > 1 || op.Kind != core.OpKindLayer && op.Kind != core.OpKindSolid {
		return false
	}
	tex := s.listTextures[op.Tex]
	if op.Kind == core.OpKindLayer && (tex == nil || tex.width <= 0 || tex.height <= 0) {
		return false
	}
	mode := int32(1)
	if op.Blend == 1 {
		mode = 2
	}
	clip := [4]int32{0, 0, s.list.Width, s.list.Height}
	if op.Clip != nil {
		clip = *op.Clip
	}
	var source [4]int32
	if tex != nil {
		source = [4]int32{0, 0, int32(tex.width), int32(tex.height)}
		if op.Source != nil {
			source = *op.Source
		}
	}
	tint := uint32(0xffffff)
	if tex != nil && tex.tinted {
		tint = tex.tint
	}
	var inv [4]float64
	if op.Affine != nil {
		m := op.Affine
		det := m[0]*m[3]-m[1]*m[2]
		if det == 0 || math.IsNaN(det) {
			return false
		}
		inv = [4]float64{m[3]/det, -m[1]/det, -m[2]/det, m[0]/det}
	}
	for y := 0; y < height; y++ {
		py := int32(y/block*block*int(s.list.Height)/height)
		if py < clip[1] || py >= clip[3] {
			continue
		}
		for x := 0; x < width; x++ {
			px := int32(x/block*block*int(s.list.Width)/width)
			if px < clip[0] || px >= clip[2] {
				continue
			}
			pixel := op.Color
			if op.Affine == nil {
				if int64(px) < int64(op.X) || int64(px) >= int64(op.X)+int64(op.W) ||
					int64(py) < int64(op.Y) || int64(py) >= int64(op.Y)+int64(op.H) {
					continue
				}
			}
			if tex != nil && op.Kind == core.OpKindLayer {
				var u,v float64
				if m := op.Affine; m != nil {
					dx, dy := float64(px)+0.5-m[4], float64(py)+0.5-m[5]
					u, v = inv[0]*dx+inv[2]*dy, inv[1]*dx+inv[3]*dy
				} else {
					u = float64(int64(px)-int64(op.X))*float64(tex.width)/float64(op.W)
					v = float64(int64(py)-int64(op.Y))*float64(tex.height)/float64(op.H)
				}
				if u < float64(source[0]) || u >= float64(source[2]) || v < float64(source[1]) || v >= float64(source[3]) {
					continue
				}
				at := (int(v)*tex.width+int(u))*4
				if at < 0 || at+4 > len(tex.rgba) {
					return false
				}
				pixel = uint32(tex.rgba[at+3])<<24 | uint32(tex.rgba[at])<<16 | uint32(tex.rgba[at+1])<<8 | uint32(tex.rgba[at+2])
			}
			di := (y*width+x)*4
			blendPAL(pixels[di:di+3], pixel, tint, float64(op.Alpha), mode)
		}
	}
	return true
}
