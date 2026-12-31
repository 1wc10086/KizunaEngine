package format

import "fmt"

// filterImageRows applies a sampled box or triangle horizontally, including alpha.
// The original samples from -radius in steps, so the centre may be skipped.
// Per-residue prefix sums keep even a large radius linear in the image size.
func filterImageRows(image Image, triangular bool, extra uint32) ([]byte, error) {
	radius, stride := int64(max(extra&0xffff, 1)), int64(max(extra>>16, 1))
	width := int64(image.W)
	out := make([]byte, len(image.RGBA))
	if width <= 0 || image.H <= 0 {
		return out, nil
	}
	type samples struct {
		first, left, last int64
		weight            uint32
	}
	layout := make([]samples, width)
	weights := func(first, last, origin int64) int64 {
		count := (last-first)/stride + 1
		distance := (first + last - 2*origin) * count / 2
		if distance < 0 {
			distance = -distance
		}
		return count*(radius+1) - distance
	}
	for x := range width {
		first := x - radius + (max(radius-x, 0)+stride-1)/stride*stride
		bound := min(x+radius, width-1)
		if first > bound {
			return nil, fmt.Errorf("horizontal image filter has no in-bounds samples")
		}
		last := first + (bound-first)/stride*stride
		left := first - stride
		if first < x {
			left = first + (x-1-first)/stride*stride
		}
		weight := (last-first)/stride + 1
		if triangular {
			weight = 0
			if left >= first {
				weight += weights(first, left, x)
			}
			if right := left + stride; right <= last {
				weight += weights(right, last, x)
			}
		}
		if uint32(weight) == 0 {
			return nil, fmt.Errorf("horizontal image filter has no in-bounds samples")
		}
		layout[x] = samples{first, left, last, uint32(weight)}
	}
	plain, indexed := make([][4]uint32, width), make([][4]uint32, width)
	sum := func(table [][4]uint32, first, last int64, channel int) uint32 {
		value := table[last][channel]
		if first >= stride {
			value -= table[first-stride][channel]
		}
		return value
	}
	for y := range image.H {
		srcRow := image.RGBA[y*image.W*4 : (y+1)*image.W*4]
		dstRow := out[y*image.W*4 : (y+1)*image.W*4]
		for x := range width {
			for c := range 4 {
				value := uint32(srcRow[x*4+int64(c)])
				plain[x][c] = value
				if triangular {
					indexed[x][c] = uint32(x) * value
				}
				if x >= stride {
					plain[x][c] += plain[x-stride][c]
					if triangular {
						indexed[x][c] += indexed[x-stride][c]
					}
				}
			}
		}
		for x, at := range layout {
			for c := range 4 {
				value := sum(plain, at.first, at.last, c)
				if triangular {
					position := int64(x)
					value = 0
					if at.left >= at.first {
						value = uint32(radius+1-position)*sum(plain, at.first, at.left, c) +
							sum(indexed, at.first, at.left, c)
					}
					if right := at.left + stride; right <= at.last {
						value += uint32(radius+1+position)*sum(plain, right, at.last, c) -
							sum(indexed, right, at.last, c)
					}
				}
				dstRow[x*4+c] = byte(value / at.weight)
			}
		}
	}
	return out, nil
}
