package session

import (
	"math"
	"slices"

	"kizuna/enginego/brand/softpal/vm"
)

func effectSignature(sig uint64, dx, dy int32, flash uint32, alpha float32, fx vm.RasterEffect, depth int32) uint64 {
	for _, v := range []uint32{uint32(dx), uint32(dy), flash, math.Float32bits(alpha),
		math.Float32bits(fx.Phase), math.Float32bits(fx.X), math.Float32bits(fx.Y), uint32(depth)} {
		sig = (sig ^ uint64(v)) * 1099511628211
	}
	return sig
}

// Raster samples the same range-reduced cosine polynomial as PAL's hardware
// path. The compositor clamps UV at the outer texture edge, including atlases.
func rasterWave(coordinate, phase float32) float32 {
	cycles := (coordinate*512+phase*512)*0.0019531245343387127 + 0.25
	angle := (cycles-float32(math.Floor(float64(cycles))))*6.2831854820251465 - 3.1415927410125732
	square := angle*angle
	v := square*-2.5239850742764247e-7 + 2.476090048730839e-5
	v = square*v - 0.001388839678838849
	v = square*v + 0.04166664183139801
	v = square*v - 0.5
	return square*v + 1
}

func rasterCoordinates(fx vm.RasterEffect, u, v float32, width, height int) (int, int) {
	x := (u+rasterWave(v, fx.Phase)*fx.X*0.1)*float32(width)
	y := (v+rasterWave(u, fx.Phase)*fx.Y*0.1)*float32(height)
	return int(min(float32(width-1), max(0, x))), int(min(float32(height-1), max(0, y)))
}

// Only the scene prefix already drawn into pixels participates in global
// raster. Foreground UI is drawn after this compositor pass.
func (s *Session) drawRasterStageLocked(pixels []byte, width, height int, fx vm.RasterEffect) {
	s.effectPixels = append(s.effectPixels[:0], pixels...)
	uOffsets := make([]float32, width)
	for x := range uOffsets {
		u := (float32(x)+0.5)/float32(width)
		uOffsets[x] = rasterWave(u, fx.Phase)*fx.Y*0.1
	}
	for y := 0; y < height; y++ {
		v := (float32(y)+0.5)/float32(height)
		offset := rasterWave(v, fx.Phase)*fx.X*0.1*float32(width)
		for x, delta := range uOffsets {
			sx := int(min(float32(width-1), max(0, float32(x)+0.5+offset)))
			sy := int(min(float32(height-1), max(0, (v+delta)*float32(height))))
			i, j := (y*width+x)*4, (sy*width+sx)*4
			copy(pixels[i:i+4], s.effectPixels[j:j+4])
		}
	}
}

func (s *Session) shiftFrameLocked(pixels []byte, width, height int, dx, dy int32) {
	s.effectPixels = append(s.effectPixels[:0], pixels...)
	clear(pixels)
	for a := 3; a < len(pixels); a += 4 {
		pixels[a] = 255
	}
	x, y := int(dx), int(dy)
	left, right := max(0, x), min(width, width+x)
	top, bottom := max(0, y), min(height, height+y)
	if left >= right || top >= bottom {
		return
	}
	for row := top; row < bottom; row++ {
		src, dst := ((row-y)*width+left-x)*4, (row*width+left)*4
		copy(pixels[dst:dst+(right-left)*4], s.effectPixels[src:src+(right-left)*4])
	}
}

func flashFrame(pixels []byte, rgb uint32, alpha float32) {
	r := float32((rgb>>16)&255)*alpha
	g := float32((rgb>>8)&255)*alpha
	b := float32(rgb&255)*alpha
	remain := 1-alpha
	for pixel := range slices.Chunk(pixels, 4) {
		pixel[0] = byte(float32(pixel[0])*remain+r+0.5)
		pixel[1] = byte(float32(pixel[1])*remain+g+0.5)
		pixel[2] = byte(float32(pixel[2])*remain+b+0.5)
	}
}
