package gfx

// Filter applies one PAL sprite option in place. The caller owns the
// unfiltered backup because painting can interleave with option changes.
func Filter(pixels []byte, width, height int, mode int32) {
	switch mode {
	case 1, 2:
		for i := 0; i < len(pixels); i += 4 {
			gray := (3*int(pixels[i]) + 6*int(pixels[i+1]) + int(pixels[i+2])) / 10
			rgb := [3]byte{byte(gray), byte(gray), byte(gray)}
			if mode == 1 {
				rgb = tonePalette[gray]
			}
			copy(pixels[i:i+3], rgb[:])
		}
	case 3:
		SmoothCross(pixels, width, height)
	case 4:
		for i := 0; i < len(pixels); i += 4 {
			if pixels[i+3] != 0 {
				pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] =
					255-pixels[i], 255-pixels[i+1], 255-pixels[i+2], 255
			}
		}
	case 5, 6, 7, 8, 9, 10, 11, 12:
		w, h := width/2, height/2
		if w == 0 || h == 0 {
			return
		}
		small := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				from, to := (2*y*width+2*x)*4, (y*w+x)*4
				copy(small[to:to+4], pixels[from:from+4])
			}
		}
		upscaleTwo(blur(small, w, h, int(mode-5)), w, h, pixels, width)
	case 13:
		copy(pixels, blur(pixels, width, height, 1))
	}
}

// SmoothCross uses PAL's in-place five-point filter, including the boundary
// traversal order. Sampling from a separate source changes the left/top taps.
func SmoothCross(pixels []byte, width, height int) {
	if width < 3 || height < 3 {
		return
	}
	stride := width * 4
	for y := 1; y < height-1; y++ {
		for x := 1; x < width-1; x++ {
			for c := 0; c < 3; c++ {
				i := y*stride + x*4 + c
				v := int(pixels[i])*4 + int(pixels[i-4]) + int(pixels[i+4]) +
					int(pixels[i-stride]) + int(pixels[i+stride])
				pixels[i] = byte(v >> 3)
			}
		}
	}
	copyPixel := func(dst, src int) {
		copy(pixels[dst*4:dst*4+4], pixels[src*4:src*4+4])
	}
	for x := 0; x < width-1; x++ {
		copyPixel(x, width+x)
	}
	for y := 0; y < height-1; y++ {
		copyPixel(y*width+width-1, y*width+width-2)
	}
	for x := width - 1; x > 0; x-- {
		copyPixel((height-1)*width+x, (height-2)*width+x)
	}
	for y := height - 1; y > 0; y-- {
		copyPixel(y*width, y*width+1)
	}
}

func blur(source []byte, width, height, level int) []byte {
	horizontal := blurPass(source, width, height, level, true)
	return blurPass(horizontal, width, height, level, false)
}

func blurPass(input []byte, width, height, level int, horizontal bool) []byte {
	out := make([]byte, len(input))
	weights := &blurWeights[level]
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			position, extent := y, height
			if horizontal {
				position, extent = x, width
			}
			interior := position >= 8 && position+8 < extent
			var sum [4]int
			denominator := 0
			for k, w := range weights {
				at := position + k - 8
				if at < 0 || at >= extent || w == 0 {
					continue
				}
				offset := (at*width + x)*4
				if horizontal {
					offset = (y*width + at)*4
				}
				denominator += int(w)
				if interior || input[offset+3] != 0 {
					for c := range sum {
						sum[c] += int(w) * int(input[offset+c])
					}
				}
			}
			dst := (y*width + x)*4
			if interior {
				for c := range sum {
					out[dst+c] = byte(sum[c] >> (level+1))
				}
			} else if denominator == 0 || sum[3] == 0 {
				copy(out[dst:dst+4], input[dst:dst+4])
			} else {
				for c := range sum {
					out[dst+c] = byte(sum[c] / denominator)
				}
			}
		}
	}
	return out
}

func upscaleTwo(src []byte, width, height int, dst []byte, stride int) {
	for y := 0; y < height*2; y++ {
		for x := 0; x < width*2; x++ {
			sx, sy := x/2, y/2
			nx, ny := min(sx+1, width-1), min(sy+1, height-1)
			fx, fy := (x%2)*64, (y%2)*64
			for c := 0; c < 4; c++ {
				a, b := int(src[(sy*width+sx)*4+c]), int(src[(sy*width+nx)*4+c])
				d, e := int(src[(ny*width+sx)*4+c]), int(src[(ny*width+nx)*4+c])
				dst[(y*stride+x)*4+c] = byte(((128-fy)*((128-fx)*a+fx*b) +
					fy*((128-fx)*d+fx*e)) >> 14)
			}
		}
	}
}
