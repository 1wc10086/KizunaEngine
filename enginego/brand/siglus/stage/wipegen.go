// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"

	"kizuna/enginego/brand/siglus/format"
)

// This file is a faithful port of siglus_rs's runtime/wipe_mask.rs
// (eng_mask_00_4x4 through eng_mask_08_srect): the built-in wipe masks are
// baked once, at wipe start, into a full-screen 8-bit grayscale grid, and the
// transition shader applies wipe progress against that grid per frame.
// grayMask mirrors Rust's GrayMask; every make* helper mirrors the Rust
// function of the same name. Widths/heights stay int32 so arithmetic wraps
// exactly as Rust i32 does; only linearI32 widens to int64, as Rust does.

// grayMask is Rust's GrayMask: a width*height grid of gray bytes.
type grayMask struct {
	width, height int32
	pixels        []uint8
}

func newGrayMask(width, height int32) *grayMask {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	return &grayMask{width: width, height: height, pixels: make([]uint8, int(width)*int(height))}
}

func (m *grayMask) get(x, y int32) (uint8, bool) {
	if x < 0 || y < 0 || x >= m.width || y >= m.height {
		return 0, false
	}
	return m.pixels[y*m.width+x], true
}

func (m *grayMask) set(x, y int32, gray uint8, reverse bool) {
	if x < 0 || y < 0 || x >= m.width || y >= m.height {
		return
	}
	if reverse {
		gray = 255 - gray
	}
	m.pixels[y*m.width+x] = gray
}

func (m *grayMask) fillBox(x1, y1, x2, y2 int32, gray uint8, reverse bool) {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	if x1 < 0 {
		x1 = 0
	}
	if y1 < 0 {
		y1 = 0
	}
	if x2 > m.width-1 {
		x2 = m.width - 1
	}
	if y2 > m.height-1 {
		y2 = m.height - 1
	}
	if x1 > x2 || y1 > y2 {
		return
	}
	if reverse {
		gray = 255 - gray
	}
	for y := y1; y <= y2; y++ {
		row := m.pixels[y*m.width+x1 : y*m.width+x2+1]
		for i := range row {
			row[i] = gray
		}
	}
}

// line is Rust's Bresenham line(), reproduced step for step.
func (m *grayMask) line(x0, y0, x1, y1 int32, gray uint8, reverse bool) {
	dx := abs32(x1 - x0)
	sx := int32(-1)
	if x0 < x1 {
		sx = 1
	}
	dy := -abs32(y1 - y0)
	sy := int32(-1)
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		m.set(x0, y0, gray, reverse)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := err * 2
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

func (m *grayMask) emptyBox(x1, y1, x2, y2 int32, gray uint8, reverse bool) {
	m.line(x1, y1, x2, y1, gray, reverse)
	m.line(x1, y2, x2, y2, gray, reverse)
	m.line(x1, y1+1, x1, y2-1, gray, reverse)
	m.line(x2, y1+1, x2, y2-1, gray, reverse)
}

// copyFrom blits src at (dstX,dstY) with clipping, matching Rust's
// per-pixel copy_from (which routes through get/set bounds checks).
func (m *grayMask) copyFrom(src *grayMask, dstX, dstY int32) {
	sx0, sy0 := int32(0), int32(0)
	if dstX < 0 {
		sx0 = -dstX
	}
	if dstY < 0 {
		sy0 = -dstY
	}
	dx0, dy0 := dstX+sx0, dstY+sy0
	w := min(src.width-sx0, m.width-dx0)
	h := min(src.height-sy0, m.height-dy0)
	if w <= 0 || h <= 0 {
		return
	}
	for row := int32(0); row < h; row++ {
		s := (sy0+row)*src.width + sx0
		d := (dy0+row)*m.width + dx0
		copy(m.pixels[d:d+w], src.pixels[s:s+w])
	}
}

// tiledTo repeats the mask over a width*height grid, as Rust's tiled_to.
func (m *grayMask) tiledTo(width, height int32) *grayMask {
	out := newGrayMask(width, height)
	if m.width <= 0 || m.height <= 0 {
		return out
	}
	for y := int32(0); y < out.height; y++ {
		sy := y % m.height
		src := m.pixels[sy*m.width : (sy+1)*m.width]
		dst := out.pixels[y*out.width : (y+1)*out.width]
		for x := int32(0); x < out.width; {
			n := copy(dst[x:], src)
			if n == 0 {
				break
			}
			x += int32(n)
		}
	}
	return out
}

func clampI32(value, lo, hi int32) int32 {
	if value < lo {
		return lo
	}
	if value > hi {
		return hi
	}
	return value
}

// saturatingSub1 mirrors Rust's saturating_sub(1).
func saturatingSub1(v int32) int32 {
	if v <= 0 {
		return 0
	}
	return v - 1
}

func divCeil32(a, b int32) int32 {
	return (a + b - 1) / b
}

// remEuclid32 mirrors Rust's rem_euclid for the (always positive) divisors
// used here: 2, 4 and the clamped slice length.
func remEuclid32(a, b int32) int32 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

// linearI32 is Rust's integer linear_limit, including its int64 widening.
func linearI32(value, inMin, outMin, inMax, outMax int32) int32 {
	if inMax == inMin {
		return outMax
	}
	num := (int64(outMax) - int64(outMin)) * (int64(value) - int64(inMin))
	return int32(int64(outMin) + num/(int64(inMax)-int64(inMin)))
}

func linearF64(value, inMin, outMin, inMax, outMax float64) float64 {
	if math.Abs(inMax-inMin) <= 2.220446049250313e-16 { // f64::EPSILON
		return outMax
	}
	return outMin + (outMax-outMin)*((value-inMin)/(inMax-inMin))
}

// wipeOpt mirrors Rust's opt(): options[index] or the fallback.
func wipeOpt(options []int32, index int, fallback int32) int32 {
	if index >= 0 && index < len(options) {
		return options[index]
	}
	return fallback
}

func grayFromPalette(index int32, reverse bool) uint8 {
	gray := uint8(255 - clampI32(index, 0, 255))
	if reverse {
		return 255 - gray
	}
	return gray
}

// makePattern mirrors Rust's make_pattern (kept for parity; the dispatch
// below uses makeDynamicPattern with the same cell-fill logic).
func makePattern(cells int, patW, patH int32, reverse bool, cmap []uint8) *grayMask {
	if patW < 1 {
		patW = 1
	}
	if patH < 1 {
		patH = 1
	}
	out := newGrayMask(patW*int32(cells), patH*int32(cells))
	for cy := 0; cy < cells; cy++ {
		for cx := 0; cx < cells; cx++ {
			out.fillBox(int32(cx)*patW, int32(cy)*patH,
				(int32(cx)+1)*patW-1, (int32(cy)+1)*patH-1,
				cmap[cy*cells+cx], reverse)
		}
	}
	return out
}

func makeDirection(width, height int32, reverse bool, dir int32) *grayMask {
	dir = remEuclid32(dir, 4)
	if dir == 1 || dir == 3 {
		reverse = !reverse
	}
	var dimsW, dimsH, count int32
	if dir <= 1 {
		dimsW, dimsH, count = 1, height, height
	} else {
		dimsW, dimsH, count = width, 1, width
	}
	out := newGrayMask(dimsW, dimsH)
	for i := int32(0); i < count; i++ {
		pal := linearI32(i, 0, 0, saturatingSub1(count), 255)
		gray := uint8(255 - pal)
		if dir <= 1 {
			out.set(0, i, gray, reverse)
		} else {
			out.set(i, 0, gray, reverse)
		}
	}
	return out.tiledTo(width, height)
}

func makeDirectionSlice(width, height int32, reverse bool, dir, sliceLen int32) *grayMask {
	dir = remEuclid32(dir, 4)
	sliceLen = clampI32(sliceLen, 2, 128)
	var length int32
	if dir <= 1 {
		length = height
	} else {
		length = width
	}
	count := (length + sliceLen - 1) / sliceLen
	if dir == 1 || dir == 3 {
		reverse = !reverse
	}
	var dimsW, dimsH int32
	if dir <= 1 {
		dimsW, dimsH = 1, height
	} else {
		dimsW, dimsH = width, 1
	}
	one := newGrayMask(dimsW, dimsH)
	for band := int32(0); band < count; band++ {
		startPal := linearI32(band, 0, 0, saturatingSub1(count), 127)
		endPal := startPal + 128
		for j := int32(0); j < sliceLen; j++ {
			pos := band*sliceLen + j
			if pos >= length {
				break
			}
			pal := linearI32(j, 0, startPal, sliceLen-1, endPal)
			gray := uint8(255 - pal)
			if dir <= 1 {
				one.set(0, pos, gray, reverse)
			} else {
				one.set(pos, 0, gray, reverse)
			}
		}
	}
	return one.tiledTo(width, height)
}

func makeDirectionBlind(width, height int32, reverse bool, dir, blindLen int32) *grayMask {
	blindLen = clampI32(blindLen, 2, 128)
	if remEuclid32(dir, 4) <= 1 {
		return makeDirection(width, blindLen, reverse, dir).tiledTo(width, height)
	}
	return makeDirection(blindLen, height, reverse, dir).tiledTo(width, height)
}

func makeDirectionSlant(width, height int32, reverse bool, dir int32) *grayMask {
	dir = remEuclid32(dir, 4)
	if dir == 2 || dir == 3 {
		reverse = !reverse
	}
	count := width + height - 1
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			var i int32
			if dir == 0 || dir == 3 {
				i = x + y
			} else {
				i = width - 1 - x + y
			}
			pal := linearI32(i, 0, 0, saturatingSub1(count), 255)
			out.set(x, y, uint8(255-pal), reverse)
		}
	}
	return out
}

func makeDirectionBlockBlind(width, height int32, reverse bool, dir, blindLen, blockLen int32) *grayMask {
	dir = remEuclid32(dir, 4)
	blind := clampI32(blindLen, 2, 128) / 2
	if blind < 1 {
		blind = 1
	}
	block := clampI32(blockLen, 1, 128)
	var patternW, patternH int32
	if dir <= 1 {
		patternW, patternH = block*2, blind*2
	} else {
		patternW, patternH = blind*2, block*2
	}
	if dir == 1 || dir == 3 {
		reverse = !reverse
	}
	pattern := newGrayMask(patternW, patternH)
	if dir <= 1 {
		count := patternH
		shifted := blind
		for i := int32(0); i < count; i++ {
			pal := linearI32(i, 0, 0, count-1, 255)
			pattern.fillBox(0, i, block-1, i, uint8(255-pal), reverse)
			pattern.fillBox(block, shifted, block*2-1, shifted, uint8(255-pal), reverse)
			shifted = (shifted + 1) % count
		}
	} else {
		count := patternW
		shifted := blind
		for i := int32(0); i < count; i++ {
			pal := linearI32(i, 0, 0, count-1, 255)
			pattern.fillBox(i, 0, i, block-1, uint8(255-pal), reverse)
			pattern.fillBox(shifted, block, shifted, block*2-1, uint8(255-pal), reverse)
			shifted = (shifted + 1) % count
		}
	}
	return pattern.tiledTo(width, height)
}

func makeRandomBlocks(width, height, patW, patH int32, seed uint32) *grayMask {
	patW = clampI32(patW, 1, 128)
	patH = clampI32(patH, 1, 128)
	cols := divCeil32(width, patW)
	rows := divCeil32(height, patH)
	count := cols * rows
	if count < 1 {
		count = 1
	}
	values := make([]uint8, count)
	for i := range values {
		values[i] = uint8(linearI32(int32(i), 0, 0, saturatingSub1(count), 255))
	}
	// Rust replaces std::random_shuffle (process-global C RNG, not portable)
	// with this stable per-wipe Fisher-Yates LCG; replicate it bit-exactly.
	rng := seed | 1
	for i := len(values) - 1; i >= 1; i-- {
		rng = rng*1103515245 + 12345
		j := int(rng>>16) % (i + 1)
		values[i], values[j] = values[j], values[i]
	}
	out := newGrayMask(width, height)
	for row := int32(0); row < rows; row++ {
		for col := int32(0); col < cols; col++ {
			gray := values[row*cols+col]
			out.fillBox(col*patW, row*patH, (col+1)*patW-1, (row+1)*patH-1, gray, false)
		}
	}
	return out
}

func makeRandomLine(width, height, dir, lineLen int32, seed uint32) *grayMask {
	if dir == 0 {
		return makeRandomBlocks(width, 1, lineLen, 1, seed).tiledTo(width, height)
	}
	return makeRandomBlocks(1, height, 1, lineLen, seed).tiledTo(width, height)
}

func makeRandomSlantLine(width, height, dir, lineLen int32, seed uint32) *grayMask {
	tmpLen := width + saturatingSub1(height)
	line := makeRandomBlocks(tmpLen, 1, lineLen, 1, seed)
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		var offset int32
		if dir == 0 {
			offset = y
		} else {
			offset = height - 1 - y
		}
		for x := int32(0); x < width; x++ {
			if gray, ok := line.get(x+offset, 0); ok {
				out.set(x, y, gray, false)
			}
		}
	}
	return out
}

func makeRandomCross(width, height, patW, patH int32, seed uint32) *grayMask {
	vertical := makeRandomBlocks(1, height, 1, patH, seed).tiledTo(width, height)
	horizontal := makeRandomBlocks(width, 1, patW, 1, seed^0x9e3779b9).tiledTo(width, height)
	out := newGrayMask(width, height)
	for i := range out.pixels {
		out.pixels[i] = max(vertical.pixels[i], horizontal.pixels[i])
	}
	return out
}

func makeRandomSlantCross(width, height, lineLen int32, seed uint32) *grayMask {
	a := makeRandomSlantLine(width, height, 0, lineLen, seed)
	b := makeRandomSlantLine(width, height, 1, lineLen, seed^0x9e3779b9)
	out := newGrayMask(width, height)
	for i := range out.pixels {
		out.pixels[i] = max(a.pixels[i], b.pixels[i])
	}
	return out
}

func makeBothDirection(width, height int32, reverse bool, dir int32) *grayMask {
	dir = remEuclid32(dir, 2)
	out := newGrayMask(width, height)
	if dir == 0 {
		upper := height / 2
		lower := divCeil32(height, 2)
		out.copyFrom(makeDirection(1, max(1, upper), reverse, 0), 0, 0)
		lowerMask := makeDirection(1, max(1, lower), reverse, 1)
		for x := int32(0); x < width; x++ {
			out.copyFrom(lowerMask, x, upper)
		}
		upperMask := makeDirection(1, max(1, upper), reverse, 0)
		for x := int32(0); x < width; x++ {
			out.copyFrom(upperMask, x, 0)
		}
	} else {
		left := width / 2
		right := divCeil32(width, 2)
		leftMask := makeDirection(max(1, left), 1, reverse, 2)
		rightMask := makeDirection(max(1, right), 1, reverse, 3)
		for y := int32(0); y < height; y++ {
			out.copyFrom(leftMask, 0, y)
			out.copyFrom(rightMask, left, y)
		}
	}
	return out
}

// copyCrop mirrors Rust's copy_crop (a copy_from under a second name).
func copyCrop(dst, src *grayMask, dx, dy int32) {
	dst.copyFrom(src, dx, dy)
}

func makeBothDirectionSlice(width, height int32, reverse bool, dir, sliceLen int32) *grayMask {
	slice := clampI32(sliceLen, 2, 128)
	out := newGrayMask(width, height)
	if remEuclid32(dir, 2) == 0 {
		upper := height / 2
		lower := (height + 1) / 2
		a := remEuclid32(slice-remEuclid32(upper, slice), slice)
		upperMask := makeDirectionSlice(1, max(1, upper+a), reverse, 0, slice)
		for x := int32(0); x < width; x++ {
			copyCrop(out, upperMask, x, -a)
		}
		a = remEuclid32(slice-remEuclid32(lower, slice), slice)
		lowerMask := makeDirectionSlice(1, max(1, lower+a), reverse, 1, slice)
		for x := int32(0); x < width; x++ {
			copyCrop(out, lowerMask, x, upper)
		}
	} else {
		left := width / 2
		right := (width + 1) / 2
		a := remEuclid32(slice-remEuclid32(left, slice), slice)
		leftMask := makeDirectionSlice(max(1, left+a), 1, reverse, 2, slice)
		for y := int32(0); y < height; y++ {
			copyCrop(out, leftMask, -a, y)
		}
		a = remEuclid32(slice-remEuclid32(right, slice), slice)
		rightMask := makeDirectionSlice(max(1, right+a), 1, reverse, 3, slice)
		for y := int32(0); y < height; y++ {
			copyCrop(out, rightMask, left, y)
		}
	}
	return out
}

func makeBothDirectionBlindFunc(width, height int32, reverse bool, dir, blindLen int32) *grayMask {
	blind := clampI32(blindLen, 2, 128)
	out := newGrayMask(width, height)
	if remEuclid32(dir, 4) <= 1 {
		pattern := makeDirection(width, blind, reverse, dir)
		if remEuclid32(dir, 4) == 0 {
			y := height - blind
			for y+blind > 0 {
				out.copyFrom(pattern, 0, y)
				y -= blind
			}
		} else {
			y := int32(0)
			for y < height {
				out.copyFrom(pattern, 0, y)
				y += blind
			}
		}
	} else {
		pattern := makeDirection(blind, height, reverse, dir)
		if remEuclid32(dir, 4) == 2 {
			x := width - blind
			for x+blind > 0 {
				out.copyFrom(pattern, x, 0)
				x -= blind
			}
		} else {
			x := int32(0)
			for x < width {
				out.copyFrom(pattern, x, 0)
				x += blind
			}
		}
	}
	return out
}

func makeBothDirectionBlind(width, height int32, reverse bool, dir, blindLen int32) *grayMask {
	out := newGrayMask(width, height)
	if remEuclid32(dir, 2) == 0 {
		upper := height / 2
		lower := divCeil32(height, 2)
		a := makeBothDirectionBlindFunc(1, max(1, upper), reverse, 0, blindLen)
		b := makeBothDirectionBlindFunc(1, max(1, lower), reverse, 1, blindLen)
		for x := int32(0); x < width; x++ {
			out.copyFrom(a, x, 0)
			out.copyFrom(b, x, upper)
		}
	} else {
		left := width / 2
		right := divCeil32(width, 2)
		a := makeBothDirectionBlindFunc(max(1, left), 1, reverse, 2, blindLen)
		b := makeBothDirectionBlindFunc(max(1, right), 1, reverse, 3, blindLen)
		for y := int32(0); y < height; y++ {
			out.copyFrom(a, 0, y)
			out.copyFrom(b, left, y)
		}
	}
	return out
}

func makeBothDirectionStripe(width, height int32, reverse bool, dir, stripeLen int32) *grayMask {
	stripe := clampI32(stripeLen, 1, 128)
	pitch := stripe * 2
	var pattern *grayMask
	if remEuclid32(dir, 2) == 0 {
		pattern = newGrayMask(1, height)
	} else {
		pattern = newGrayMask(width, 1)
	}
	if remEuclid32(dir, 2) == 0 {
		count := (height + pitch - 1) / pitch
		y1 := int32(0)
		for i := int32(0); i < count; i++ {
			pal := linearI32(i, 0, 0, saturatingSub1(count), 255)
			pattern.fillBox(0, y1, 0, y1+stripe-1, uint8(255-pal), reverse)
			y1 += stripe
			pattern.fillBox(0, y1, 0, y1+stripe-1, uint8(pal), reverse)
			y1 += stripe
		}
	} else {
		count := (width + pitch - 1) / pitch
		x1 := int32(0)
		for i := int32(0); i < count; i++ {
			pal := linearI32(i, 0, 0, saturatingSub1(count), 255)
			pattern.fillBox(x1, 0, x1+stripe-1, 0, uint8(255-pal), reverse)
			x1 += stripe
			pattern.fillBox(x1, 0, x1+stripe-1, 0, uint8(pal), reverse)
			x1 += stripe
		}
	}
	return pattern.tiledTo(width, height)
}

func makeBothDirectionStripe2(width, height int32, reverse bool, dir, stripeLen int32) *grayMask {
	stripe := clampI32(stripeLen, 1, 128)
	var pattern *grayMask
	if remEuclid32(dir, 2) == 0 {
		pattern = newGrayMask(stripe*2, height)
	} else {
		pattern = newGrayMask(width, stripe*2)
	}
	if remEuclid32(dir, 2) == 0 {
		for y := int32(0); y < height; y++ {
			pal := linearI32(y, 0, 0, height-1, 255)
			pattern.fillBox(0, y, stripe-1, y, uint8(255-pal), reverse)
			pattern.fillBox(stripe, y, stripe*2-1, y, uint8(pal), reverse)
		}
	} else {
		for x := int32(0); x < width; x++ {
			pal := linearI32(x, 0, 0, width-1, 255)
			pattern.fillBox(x, 0, x, stripe-1, uint8(255-pal), reverse)
			pattern.fillBox(x, stripe, x, stripe*2-1, uint8(pal), reverse)
		}
	}
	return pattern.tiledTo(width, height)
}

func makeCrossDirection(width, height int32, reverse bool) *grayMask {
	left := width / 2
	right := divCeil32(width, 2)
	upper := height / 2
	lower := divCeil32(height, 2)
	out := newGrayMask(width, height)

	q0 := makeDirection(max(1, left), 1, reverse, 2)
	for y := int32(0); y < upper; y++ {
		out.copyFrom(q0, 0, y)
	}
	q1 := makeDirection(max(1, right), 1, reverse, 3)
	for y := upper; y < height; y++ {
		out.copyFrom(q1, left, y)
	}
	q2 := makeDirection(1, max(1, upper), reverse, 0)
	for x := left; x < width; x++ {
		out.copyFrom(q2, x, 0)
	}
	q3 := makeDirection(1, max(1, lower), reverse, 1)
	for x := int32(0); x < left; x++ {
		out.copyFrom(q3, x, upper)
	}
	return out
}

func makeCrossDirectionSlice(width, height int32, reverse bool, sliceLen int32) *grayMask {
	slice := clampI32(sliceLen, 2, 128)
	left := width / 2
	right := (width + 1) / 2
	upper := height / 2
	lower := (height + 1) / 2
	out := newGrayMask(width, height)

	a := remEuclid32(slice-remEuclid32(left, slice), slice)
	q0 := makeDirectionSlice(max(1, left+a), 1, reverse, 2, slice)
	for y := int32(0); y < upper; y++ {
		out.copyFrom(q0, -a, y)
	}
	a = remEuclid32(slice-remEuclid32(right, slice), slice)
	q1 := makeDirectionSlice(max(1, right+a), 1, reverse, 3, slice)
	for y := upper; y < height; y++ {
		out.copyFrom(q1, left, y)
	}
	a = remEuclid32(slice-remEuclid32(upper, slice), slice)
	q2 := makeDirectionSlice(1, max(1, upper+a), reverse, 0, slice)
	for x := left; x < width; x++ {
		out.copyFrom(q2, x, -a)
	}
	a = remEuclid32(slice-remEuclid32(lower, slice), slice)
	q3 := makeDirectionSlice(1, max(1, lower+a), reverse, 1, slice)
	for x := int32(0); x < left; x++ {
		out.copyFrom(q3, x, upper)
	}
	return out
}

func makeCrossDirectionBlind(width, height int32, reverse bool, blindLen int32) *grayMask {
	left := width / 2
	right := divCeil32(width, 2)
	upper := height / 2
	lower := divCeil32(height, 2)
	out := newGrayMask(width, height)

	q0 := makeBothDirectionBlindFunc(max(1, left), 1, reverse, 2, blindLen)
	for y := int32(0); y < upper; y++ {
		out.copyFrom(q0, 0, y)
	}
	q1 := makeBothDirectionBlindFunc(max(1, right), 1, reverse, 3, blindLen)
	for y := upper; y < height; y++ {
		out.copyFrom(q1, left, y)
	}
	q2 := makeBothDirectionBlindFunc(1, max(1, upper), reverse, 0, blindLen)
	for x := left; x < width; x++ {
		out.copyFrom(q2, x, 0)
	}
	q3 := makeBothDirectionBlindFunc(1, max(1, lower), reverse, 1, blindLen)
	for x := int32(0); x < left; x++ {
		out.copyFrom(q3, x, upper)
	}
	return out
}

func quadrantAndLocalAngle(x, y, cx, cy float64) (int, float64) {
	angle := math.Atan2(y-cy, x-cx) * (180.0 / math.Pi)
	if angle < 0 {
		angle += 360
	}
	switch {
	case angle < 90:
		return 2, angle
	case angle < 180:
		return 3, angle - 90
	case angle < 270:
		return 0, angle - 180
	default:
		return 1, angle - 270
	}
}

func makeAroundOne(width, height int32, reverse bool, dir int32) *grayMask {
	dir = remEuclid32(dir, 4)
	cx := float64(width)/2 - 0.5
	cy := float64(height)/2 - 0.5
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			quadrant, local := quadrantAndLocalAngle(float64(x), float64(y), cx, cy)
			segment := (quadrant + 4 - int(dir)) % 4
			localPal := int32(math.Round(linearF64(local, 0, 0, 90, 63)))
			out.pixels[y*width+x] = grayFromPalette(int32(segment)*64+localPal, reverse)
		}
	}
	return out
}

func makeAroundHalf(width, height int32, reverse bool, dir int32) *grayMask {
	dir = remEuclid32(dir, 2)
	cx := float64(width)/2 - 0.5
	cy := float64(height)/2 - 0.5
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			q, local := quadrantAndLocalAngle(float64(x), float64(y), cx, cy)
			high := (dir == 0 && (q == 1 || q == 3)) || (dir != 0 && (q == 0 || q == 2))
			base := int32(0)
			if high {
				base = 128
			}
			pal := base + int32(math.Round(linearF64(local, 0, 0, 90, 127)))
			out.pixels[y*width+x] = grayFromPalette(pal, reverse)
		}
	}
	return out
}

func makeAroundDivide(width, height int32, reverse bool, divideMod int32) *grayMask {
	divide := int32(1) << clampI32(divideMod, 0, 4)
	cx := float64(width)/2 - 0.5
	cy := float64(height)/2 - 0.5
	sector := 90.0 / float64(divide)
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			_, local := quadrantAndLocalAngle(float64(x), float64(y), cx, cy)
			within := math.Mod(local, sector)
			pal := int32(math.Round(linearF64(within, 0, 0, sector, 255)))
			out.pixels[y*width+x] = grayFromPalette(pal, reverse)
		}
	}
	return out
}

func clockwiseAngle(startX, startY, vx, vy float64) float64 {
	dot := startX*vx + startY*vy
	cross := startX*vy - startY*vx
	angle := math.Atan2(cross, dot) * (180.0 / math.Pi)
	if angle < 0 {
		angle += 360
	}
	return angle
}

type vec2f struct{ x, y float64 }

type fanSpec struct{ origin, start vec2f }

func fanMask(width, height int32, reverse bool, origin, start vec2f, palStart, palEnd int32) *grayMask {
	minAngle, maxAngle := 90.0, 0.0
	lastX := float64(max(0, width-1))
	lastY := float64(max(0, height-1))
	for _, corner := range [4]vec2f{{0, 0}, {lastX, 0}, {0, lastY}, {lastX, lastY}} {
		angle := clockwiseAngle(start.x, start.y, corner.x-origin.x, corner.y-origin.y)
		if angle <= 90 {
			minAngle = min(minAngle, angle)
			maxAngle = max(maxAngle, angle)
		}
	}
	if maxAngle <= minAngle {
		minAngle, maxAngle = 0, 90
	}
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			angle := clockwiseAngle(start.x, start.y, float64(x)-origin.x, float64(y)-origin.y)
			if angle <= 90 {
				pal := int32(math.Round(linearF64(angle, minAngle, float64(palStart), maxAngle, float64(palEnd))))
				out.pixels[y*width+x] = grayFromPalette(pal, reverse)
			}
		}
	}
	return out
}

func makeOogiCenter(width, height int32, reverse bool) *grayMask {
	cx := float64(width)/2 - 0.5
	cy := float64(height)/2 - 0.5
	out := newGrayMask(width, height)
	for y := int32(0); y < height; y++ {
		for x := int32(0); x < width; x++ {
			q, local := quadrantAndLocalAngle(float64(x), float64(y), cx, cy)
			localReverse := reverse
			if q == 1 || q == 3 {
				localReverse = !reverse
			}
			pal := int32(math.Round(linearF64(local, 0, 0, 90, 255)))
			out.pixels[y*width+x] = grayFromPalette(pal, localReverse)
		}
	}
	return out
}

func cornerOrigin(width, height, dir int32, distant bool) (vec2f, vec2f) {
	d := 0.0
	if distant {
		d = float64(min(width, height))
	}
	switch remEuclid32(dir, 4) {
	case 0:
		return vec2f{-d, -d}, vec2f{1, 0}
	case 1:
		return vec2f{float64(width) - 1 + d, -d}, vec2f{0, 1}
	case 2:
		return vec2f{-d, float64(height) - 1 + d}, vec2f{0, -1}
	default:
		return vec2f{float64(width) - 1 + d, float64(height) - 1 + d}, vec2f{-1, 0}
	}
}

func makeOogiCorner(width, height int32, reverse bool, dir int32, distant bool) *grayMask {
	origin, start := cornerOrigin(width, height, dir, distant)
	return fanMask(width, height, reverse, origin, start, 0, 255)
}

func edgeFans(width, height, dir int32, distant bool) [2]fanSpec {
	switch remEuclid32(dir, 4) {
	case 0:
		d := 0.0
		if distant {
			d = float64(height)
		}
		return [2]fanSpec{
			{vec2f{float64(width) / 2, -d}, vec2f{1, 0}},
			{vec2f{float64(width)/2 - 1, -d}, vec2f{0, 1}},
		}
	case 1:
		d := 0.0
		if distant {
			d = float64(height)
		}
		return [2]fanSpec{
			{vec2f{float64(width)/2 - 1, float64(height) - 1 + d}, vec2f{-1, 0}},
			{vec2f{float64(width) / 2, float64(height) - 1 + d}, vec2f{0, -1}},
		}
	case 2:
		d := 0.0
		if distant {
			d = float64(width)
		}
		return [2]fanSpec{
			{vec2f{-d, float64(height)/2 - 1}, vec2f{0, -1}},
			{vec2f{-d, float64(height) / 2}, vec2f{1, 0}},
		}
	default:
		d := 0.0
		if distant {
			d = float64(width)
		}
		return [2]fanSpec{
			{vec2f{float64(width) - 1 + d, float64(height) / 2}, vec2f{0, 1}},
			{vec2f{float64(width) - 1 + d, float64(height)/2 - 1}, vec2f{-1, 0}},
		}
	}
}

func makeOogiEdge(width, height int32, reverse bool, dir, mode int32, distant bool) *grayMask {
	fans := edgeFans(width, height, dir, distant)
	a, b := fans[0], fans[1]
	var aMask, bMask *grayMask
	if mode == 0 {
		aMask = fanMask(width, height, reverse, a.origin, a.start, 0, 127)
		bMask = fanMask(width, height, reverse, b.origin, b.start, 128, 255)
	} else {
		aMask = fanMask(width, height, reverse, a.origin, a.start, 0, 255)
		bMask = fanMask(width, height, !reverse, b.origin, b.start, 0, 255)
	}
	out := aMask
	for i := range out.pixels {
		if bMask.pixels[i] != 0 {
			out.pixels[i] = bMask.pixels[i]
		}
	}
	return out
}

func makeSquare(width, height int32, reverse bool) *grayMask {
	out := newGrayMask(width, height)
	count := divCeil32(max(width, height), 2)
	if count < 1 {
		count = 1
	}
	ax2 := width - 1
	ay2 := height - 1
	bx1 := width/2 - 1
	by1 := height/2 - 1
	bx2 := bx1 + 1
	by2 := by1 + 1
	for i := int32(0); i < count; i++ {
		pal := linearI32(i, 0, 0, count-1, 255)
		out.emptyBox(
			linearI32(i, 0, 0, count-1, bx1),
			linearI32(i, 0, 0, count-1, by1),
			linearI32(i, 0, ax2, count-1, bx2),
			linearI32(i, 0, ay2, count-1, by2),
			uint8(255-pal), reverse)
	}
	return out
}

func makeRhombus(width, height int32, reverse bool) *grayMask {
	out := newGrayMask(width, height)
	quadrants := [...]struct{ startX, startY, xLen, yLen, xDir, yDir int32 }{
		{0, 0, width / 2, height / 2, 1, 1},
		{width - 1, 0, (width + 1) / 2, height / 2, -1, 1},
		{0, height - 1, width / 2, (height + 1) / 2, 1, -1},
		{width - 1, height - 1, (width + 1) / 2, (height + 1) / 2, -1, -1},
	}
	for _, q := range quadrants {
		if q.xLen <= 0 || q.yLen <= 0 {
			continue
		}
		count := q.xLen + q.yLen - 1
		x1, y1 := q.startX, q.startY
		x2, y2 := q.startX, q.startY
		for i := int32(0); i < count; i++ {
			pal := linearI32(i, 0, 0, count-1, 255)
			out.line(x1, y1, x2, y2, uint8(255-pal), reverse)
			if abs32(x1-q.startX) < q.xLen-1 {
				x1 += q.xDir
			} else {
				y1 += q.yDir
			}
			if abs32(y2-q.startY) < q.yLen-1 {
				y2 += q.yDir
			} else {
				x2 += q.xDir
			}
		}
	}
	return out
}

func makeJyuuji(width, height int32, reverse bool) *grayMask {
	centerX := width/2 - 1
	centerY := height/2 - 1
	length := max(max(abs32(centerX), abs32(width-centerX)),
		max(abs32(centerY), abs32(height-centerY)))
	count := max(1, length)
	out := newGrayMask(width, height)
	starts := [...]struct {
		x1, y1, x2, y2, dx, dy int32
	}{
		{centerX - length, centerY - length, centerX, centerY, -1, -1},
		{centerX + 1 + length, centerY - length, centerX + 1, centerY, 1, -1},
		{centerX - length, centerY + 1 + length, centerX, centerY + 1, -1, 1},
		{centerX + 1 + length, centerY + 1 + length, centerX + 1, centerY + 1, 1, 1},
	}
	for _, s := range starts {
		x2, y2 := s.x2, s.y2
		for i := int32(0); i < count; i++ {
			pal := uint8(linearI32(i, 0, 0, count-1, 255))
			out.emptyBox(s.x1, s.y1, x2, y2, pal, reverse)
			x2 += s.dx
			y2 += s.dy
		}
	}
	return out
}

func makeTelevision(width, height int32, reverse bool) *grayMask {
	out := newGrayMask(width, height)
	count := height / 16
	if count == 0 {
		count = 1
	}
	x1, y1 := int32(0), int32(0)
	x2, y2 := width-1, height-1
	for i := int32(0); i < count; i++ {
		pal := linearI32(i, 0, 0, count-1, 15)
		out.line(x1, y1, x2, y1, uint8(255-pal), reverse)
		out.line(x1, y2, x2, y2, uint8(255-pal), reverse)
		y1++
		y2--
	}
	yAlpha := (height - count*2) / 2
	count = width / 2
	if count&1 != 0 {
		count++
	}
	span := max(1, count)
	for i := int32(0); i < span; i++ {
		pal := linearI32(i, 0, 16, span-1, 255)
		yAdd := linearI32(i*3, 0, 0, span-1, yAlpha)
		out.fillBox(x1, y1+yAdd, x2, y2-yAdd, uint8(255-pal), reverse)
		x1++
		x2--
	}
	return out
}

func withGap(base *grayMask, patW, patH int32) *grayMask {
	out := newGrayMask(patW, patH*2)
	out.copyFrom(base, 0, 0)
	out.copyFrom(base, -(patW / 2), patH)
	out.copyFrom(base, patW/2, patH)
	return out
}

func prepareSrect(patW, patH int32, gap bool) (int32, int32) {
	patW = clampI32(patW, 4, 128)
	patH = clampI32(patH, 4, 128)
	if gap {
		patW &^= 1
		patH &^= 1
	}
	return patW, patH
}

func makeSrect(width, height, patW, patH int32, gap bool, build func(pw, ph int32) *grayMask) *grayMask {
	pw, ph := prepareSrect(patW, patH, gap)
	base := build(pw, ph)
	pattern := base
	if gap {
		pattern = withGap(base, pw, ph)
	}
	return pattern.tiledTo(width, height)
}

// patternSelection mirrors Rust's pattern_selection: mode (clamped 0..7)
// picks one cells*cells slice out of the concatenated TURN_* table.
func patternSelection(all []uint8, cells int, mode int32) []uint8 {
	mode = clampI32(mode, 0, 7)
	size := cells * cells
	start := int(mode) * size
	return all[start : start+size]
}

func makeDynamicPattern(width, height int32, cells int, patW, patH int32, reverse bool, cmap []uint8) *grayMask {
	maxPat := int32(128)
	if cells == 8 {
		maxPat = 64
	}
	patW = clampI32(patW, 1, maxPat)
	patH = clampI32(patH, 1, maxPat)
	pattern := newGrayMask(patW*int32(cells), patH*int32(cells))
	for y := 0; y < cells; y++ {
		for x := 0; x < cells; x++ {
			pattern.fillBox(int32(x)*patW, int32(y)*patH,
				(int32(x)+1)*patW-1, (int32(y)+1)*patH-1,
				cmap[y*cells+x], reverse)
		}
	}
	return pattern.tiledTo(width, height)
}

// generateGrayMask is Rust's generate() dispatch. It returns nil for wipe
// types Rust does not generate a mask for.
func generateGrayMask(wipeType int32, options []int32, width, height int32, seed uint32) *grayMask {
	width = max(1, width)
	height = max(1, height)
	switch {
	case wipeType == 5 || wipeType == 101:
		return makeDirectionSlice(width, height, false, wipeOpt(options, 1, 0), wipeOpt(options, 2, 16))
	case wipeType == 10:
		return makeDynamicPattern(width, height, 4, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1), false, jiwa9_4[:])
	case wipeType == 11:
		return makeDynamicPattern(width, height, 4, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1), false, jiwa7_4[:])
	case wipeType == 20:
		return makeDynamicPattern(width, height, 4, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1),
			wipeOpt(options, 4, 0) != 0, patternSelection(turnAround4[:], 4, wipeOpt(options, 3, 0)))
	case wipeType == 21:
		return makeDynamicPattern(width, height, 4, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1),
			wipeOpt(options, 4, 0) != 0, patternSelection(turnRet4[:], 4, wipeOpt(options, 3, 0)))
	case wipeType == 22:
		return makeDynamicPattern(width, height, 4, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1),
			wipeOpt(options, 4, 0) != 0, patternSelection(turnDown4[:], 4, wipeOpt(options, 3, 0)))
	case wipeType == 30:
		return makeDynamicPattern(width, height, 8, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1),
			wipeOpt(options, 4, 0) != 0, patternSelection(turnAround8[:], 8, wipeOpt(options, 3, 0)))
	case wipeType == 31:
		return makeDynamicPattern(width, height, 8, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1),
			wipeOpt(options, 4, 0) != 0, patternSelection(turnRet8[:], 8, wipeOpt(options, 3, 0)))
	case wipeType == 32:
		return makeDynamicPattern(width, height, 8, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1),
			wipeOpt(options, 4, 0) != 0, patternSelection(turnDown8[:], 8, wipeOpt(options, 3, 0)))
	case wipeType == 40:
		return makeRandomBlocks(width, height, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1), seed)
	case wipeType == 41:
		return makeRandomLine(width, height, wipeOpt(options, 1, 0), wipeOpt(options, 2, 1), seed)
	case wipeType == 42:
		return makeRandomSlantLine(width, height, wipeOpt(options, 1, 0), wipeOpt(options, 2, 1), seed)
	case wipeType == 43:
		return makeRandomCross(width, height, wipeOpt(options, 1, 1), wipeOpt(options, 2, 1), seed)
	case wipeType == 44:
		return makeRandomSlantCross(width, height, wipeOpt(options, 1, 1), seed)
	case wipeType == 60:
		return makeAroundOne(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0))
	case wipeType == 61:
		return makeAroundHalf(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0))
	case wipeType == 62:
		return makeAroundDivide(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0))
	case wipeType == 63:
		return makeOogiCenter(width, height, wipeOpt(options, 1, 0) != 0)
	case wipeType == 64:
		return makeOogiCorner(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0), false)
	case wipeType == 65 || wipeType == 66:
		return makeOogiEdge(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0), wipeType-65, false)
	case wipeType == 67:
		return makeOogiCorner(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0), true)
	case wipeType == 68 || wipeType == 69:
		return makeOogiEdge(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0), wipeType-68, true)
	case wipeType >= 70 && wipeType <= 79:
		gap := wipeOpt(options, 5, 0) != 0
		reverse := gap
		if wipeType == 73 {
			reverse = wipeOpt(options, 4, 0) != 0
		}
		p1 := wipeOpt(options, 1, 64)
		p2 := wipeOpt(options, 2, 64)
		p3 := wipeOpt(options, 3, 0)
		p4 := wipeOpt(options, 4, 0)
		return makeSrect(width, height, p1, p2, p3 != 0, func(pw, ph int32) *grayMask {
			switch wipeType {
			case 70:
				return makeAroundOne(pw, ph, reverse, p4)
			case 71:
				return makeAroundHalf(pw, ph, reverse, p4)
			case 72:
				return makeAroundDivide(pw, ph, reverse, p4)
			case 73:
				return makeOogiCenter(pw, ph, reverse)
			case 74:
				return makeOogiCorner(pw, ph, reverse, p4, false)
			case 75, 76:
				return makeOogiEdge(pw, ph, reverse, p4, wipeType-75, false)
			case 77:
				return makeOogiCorner(pw, ph, reverse, p4, true)
			default: // 78, 79
				return makeOogiEdge(pw, ph, reverse, p4, wipeType-78, true)
			}
		})
	case wipeType == 80:
		return makeSquare(width, height, wipeOpt(options, 1, 0) != 0)
	case wipeType == 81:
		return makeRhombus(width, height, wipeOpt(options, 1, 0) != 0)
	case wipeType == 82:
		return makeJyuuji(width, height, wipeOpt(options, 1, 0) != 0)
	case wipeType == 83:
		return makeTelevision(width, height, wipeOpt(options, 1, 0) != 0)
	case wipeType >= 90 && wipeType <= 93:
		reverse := wipeOpt(options, 4, 0) != 0
		return makeSrect(width, height, wipeOpt(options, 1, 64), wipeOpt(options, 2, 64),
			wipeOpt(options, 3, 0) != 0, func(pw, ph int32) *grayMask {
				switch wipeType {
				case 90:
					return makeSquare(pw, ph, reverse)
				case 91:
					return makeRhombus(pw, ph, reverse)
				case 92:
					return makeJyuuji(pw, ph, reverse)
				default: // 93
					return makeTelevision(pw, ph, reverse)
				}
			})
	case wipeType == 100:
		return makeDirection(width, height, false, wipeOpt(options, 1, 0))
	case wipeType == 102:
		return makeDirectionBlind(width, height, false, wipeOpt(options, 1, 0), wipeOpt(options, 2, 16))
	case wipeType == 110:
		return makeDirectionSlant(width, height, false, wipeOpt(options, 1, 0))
	case wipeType == 111:
		return makeDirectionBlockBlind(width, height, false, wipeOpt(options, 1, 0),
			wipeOpt(options, 2, 16), wipeOpt(options, 3, 16))
	case wipeType == 120:
		return makeBothDirection(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 0))
	case wipeType == 121:
		return makeBothDirectionSlice(width, height, wipeOpt(options, 3, 0) != 0,
			wipeOpt(options, 1, 0), wipeOpt(options, 2, 16))
	case wipeType == 122:
		return makeBothDirectionBlind(width, height, wipeOpt(options, 3, 0) != 0,
			wipeOpt(options, 1, 0), wipeOpt(options, 2, 16))
	case wipeType == 130:
		return makeBothDirectionStripe(width, height, false, wipeOpt(options, 1, 0), wipeOpt(options, 2, 16))
	case wipeType == 131:
		return makeBothDirectionStripe2(width, height, false, wipeOpt(options, 1, 0), wipeOpt(options, 2, 16))
	case wipeType == 132:
		dir := wipeOpt(options, 1, 0)
		blind := clampI32(wipeOpt(options, 2, 16), 2, 128)
		block := wipeOpt(options, 3, 16)
		if dir == 0 {
			return makeBothDirectionStripe2(width, blind, false, 0, block).tiledTo(width, height)
		}
		return makeBothDirectionStripe2(blind, height, false, 1, block).tiledTo(width, height)
	case wipeType == 140:
		return makeCrossDirection(width, height, wipeOpt(options, 1, 0) != 0)
	case wipeType == 141:
		return makeCrossDirectionSlice(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 16))
	case wipeType == 142:
		return makeCrossDirectionBlind(width, height, wipeOpt(options, 2, 0) != 0, wipeOpt(options, 1, 16))
	case wipeType >= 150 && wipeType <= 152:
		pw := wipeOpt(options, 1, 64)
		ph := wipeOpt(options, 2, 64)
		preparedW, preparedH := prepareSrect(pw, ph, false)
		pw, ph = preparedW*2, preparedH*2
		var pattern *grayMask
		switch wipeType {
		case 150:
			pattern = makeCrossDirection(pw, ph, wipeOpt(options, 3, 0) != 0)
		case 151:
			pattern = makeCrossDirectionSlice(pw, ph, wipeOpt(options, 4, 0) != 0, wipeOpt(options, 3, 16))
		default: // 152
			pattern = makeCrossDirectionBlind(pw, ph, wipeOpt(options, 4, 0) != 0, wipeOpt(options, 3, 16))
		}
		return pattern.tiledTo(width, height)
	default:
		return nil
	}
}

// generateWipeMask bakes a full-size RGBA8888 grayscale picture from a gray
// mask: every channel carries the mask value (the transition shader samples
// R, the CPU fallback samples byte 2), alpha is opaque. It returns nil for
// wipe types with no generated mask, which the caller treats as a plain
// crossfade, matching Rust's generate() returning None.
func generateWipeMask(wipeType int32, options []int32, width, height int, seed uint32) *picture {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	mask := generateGrayMask(wipeType, options, int32(width), int32(height), seed)
	if mask == nil {
		return nil
	}
	pixels := make([]byte, len(mask.pixels)*4)
	for i, g := range mask.pixels {
		j := i * 4
		pixels[j], pixels[j+1], pixels[j+2], pixels[j+3] = g, g, g, 255
	}
	return &picture{G00Frame: format.G00Frame{
		Width: int(mask.width), Height: int(mask.height), Pixels: pixels,
	}}
}

// Pattern tables copied byte-for-byte from wipe_mask.rs (JIWA9_4, JIWA7_4,
// TURN_AROUND_4, TURN_RET_4, TURN_DOWN_4, TURN_AROUND_8, TURN_RET_8,
// TURN_DOWN_8); TURN_* tables hold 8 consecutive mode blocks selected by
// patternSelection.

var jiwa9_4 = [16]uint8{
	255, 64, 192, 32, 96, 160, 128, 160, 192, 0, 224, 64, 128, 160, 96, 160,
}

var jiwa7_4 = [16]uint8{
	255, 43, 213, 0, 85, 170, 128, 170, 213, 0, 255, 43, 128, 170, 85, 170,
}

var turnAround4 = [128]uint8{
	255, 238, 221, 204, 68, 51, 34, 187, 85, 0, 17, 170, 102, 119, 136, 153,
	102, 85, 68, 255, 119, 0, 51, 238, 136, 17, 34, 221, 153, 170, 187, 204,
	153, 136, 119, 102, 170, 17, 0, 85, 187, 34, 51, 68, 204, 221, 238, 255,
	204, 187, 170, 153, 221, 34, 17, 136, 238, 51, 0, 119, 255, 68, 85, 102,
	204, 221, 238, 255, 187, 34, 51, 68, 170, 17, 0, 85, 153, 136, 119, 102,
	255, 68, 85, 102, 238, 51, 0, 119, 221, 34, 17, 136, 204, 187, 170, 153,
	102, 119, 136, 153, 85, 0, 17, 170, 68, 51, 34, 187, 255, 238, 221, 204,
	153, 170, 187, 204, 136, 17, 34, 221, 119, 0, 51, 238, 102, 85, 68, 255,
}

var turnRet4 = [128]uint8{
	255, 238, 221, 204, 187, 170, 153, 136, 119, 102, 85, 68, 51, 34, 17, 0,
	204, 221, 238, 255, 136, 153, 170, 187, 68, 85, 102, 119, 0, 17, 34, 51,
	51, 34, 17, 0, 119, 102, 85, 68, 187, 170, 153, 136, 255, 238, 221, 204,
	0, 17, 34, 51, 68, 85, 102, 119, 136, 153, 170, 187, 204, 221, 238, 255,
	255, 187, 119, 51, 238, 170, 102, 34, 221, 153, 85, 17, 204, 136, 68, 0,
	204, 136, 68, 0, 221, 153, 85, 17, 238, 170, 102, 34, 255, 187, 119, 51,
	51, 119, 187, 255, 34, 102, 170, 238, 17, 85, 153, 221, 0, 68, 136, 204,
	0, 68, 136, 204, 17, 85, 153, 221, 34, 102, 170, 238, 51, 119, 187, 255,
}

var turnDown4 = [128]uint8{
	255, 238, 221, 204, 136, 153, 170, 187, 119, 102, 85, 68, 0, 17, 34, 51,
	204, 221, 238, 255, 187, 170, 153, 136, 68, 85, 102, 119, 51, 34, 17, 0,
	0, 17, 34, 51, 119, 102, 85, 68, 136, 153, 170, 187, 255, 238, 221, 204,
	51, 34, 17, 0, 68, 85, 102, 119, 187, 170, 153, 136, 204, 221, 238, 255,
	255, 136, 119, 0, 238, 153, 102, 17, 221, 170, 85, 34, 204, 187, 68, 51,
	204, 187, 68, 51, 221, 170, 85, 34, 238, 153, 102, 17, 255, 136, 119, 0,
	0, 119, 136, 255, 17, 102, 153, 238, 34, 85, 170, 221, 51, 68, 187, 204,
	51, 68, 187, 204, 34, 85, 170, 221, 17, 102, 153, 238, 0, 119, 136, 255,
}

var turnAround8 = [512]uint8{
	255, 251, 247, 243, 239, 235, 231, 227, 146, 142, 138, 134, 130, 126, 121, 223,
	150, 65, 61, 56, 52, 48, 117, 219, 154, 69, 16, 12, 8, 44, 113, 215,
	158, 73, 20, 0, 4, 40, 109, 211, 162, 77, 24, 28, 32, 36, 105, 207,
	166, 81, 85, 89, 93, 97, 101, 203, 170, 174, 178, 182, 186, 191, 195, 199,
	170, 166, 162, 158, 154, 150, 146, 255, 174, 81, 77, 73, 69, 65, 142, 251,
	178, 85, 24, 20, 16, 61, 138, 247, 182, 89, 28, 0, 12, 56, 134, 243,
	186, 93, 32, 4, 8, 52, 130, 239, 191, 97, 36, 40, 44, 48, 126, 235,
	195, 101, 105, 109, 113, 117, 121, 231, 199, 203, 207, 211, 215, 219, 223, 227,
	199, 195, 191, 186, 182, 178, 174, 170, 203, 101, 97, 93, 89, 85, 81, 166,
	207, 105, 36, 32, 28, 24, 77, 162, 211, 109, 40, 4, 0, 20, 73, 158,
	215, 113, 44, 8, 12, 16, 69, 154, 219, 117, 48, 52, 56, 61, 65, 150,
	223, 121, 126, 130, 134, 138, 142, 146, 227, 231, 235, 239, 243, 247, 251, 255,
	227, 223, 219, 215, 211, 207, 203, 199, 231, 121, 117, 113, 109, 105, 101, 195,
	235, 126, 48, 44, 40, 36, 97, 191, 239, 130, 52, 8, 4, 32, 93, 186,
	243, 134, 56, 12, 0, 28, 89, 182, 247, 138, 61, 16, 20, 24, 85, 178,
	251, 142, 65, 69, 73, 77, 81, 174, 255, 146, 150, 154, 158, 162, 166, 170,
	227, 231, 235, 239, 243, 247, 251, 255, 223, 121, 126, 130, 134, 138, 142, 146,
	219, 117, 48, 52, 56, 61, 65, 150, 215, 113, 44, 8, 12, 16, 69, 154,
	211, 109, 40, 4, 0, 20, 73, 158, 207, 105, 36, 32, 28, 24, 77, 162,
	203, 101, 97, 93, 89, 85, 81, 166, 199, 195, 191, 186, 182, 178, 174, 170,
	255, 146, 150, 154, 158, 162, 166, 170, 251, 142, 65, 69, 73, 77, 81, 174,
	247, 138, 61, 16, 20, 24, 85, 178, 243, 134, 56, 12, 0, 28, 89, 182,
	239, 130, 52, 8, 4, 32, 93, 186, 235, 126, 48, 44, 40, 36, 97, 191,
	231, 121, 117, 113, 109, 105, 101, 195, 227, 223, 219, 215, 211, 207, 203, 199,
	170, 174, 178, 182, 186, 191, 195, 199, 166, 81, 85, 89, 93, 97, 101, 203,
	162, 77, 24, 28, 32, 36, 105, 207, 158, 73, 20, 0, 4, 40, 109, 211,
	154, 69, 16, 12, 8, 44, 113, 215, 150, 65, 61, 56, 52, 48, 117, 219,
	146, 142, 138, 134, 130, 126, 121, 223, 255, 251, 247, 243, 239, 235, 231, 227,
	199, 203, 207, 211, 215, 219, 223, 227, 195, 101, 105, 109, 113, 117, 121, 231,
	191, 97, 36, 40, 44, 48, 126, 235, 186, 93, 32, 4, 8, 52, 130, 239,
	182, 89, 28, 0, 12, 56, 134, 243, 178, 85, 24, 20, 16, 61, 138, 247,
	174, 81, 77, 73, 69, 65, 142, 251, 170, 166, 162, 158, 154, 150, 146, 255,
}

var turnRet8 = [512]uint8{
	255, 251, 247, 243, 239, 235, 231, 227, 223, 219, 215, 211, 207, 203, 199, 195,
	191, 186, 182, 178, 174, 170, 166, 162, 158, 154, 150, 146, 142, 138, 134, 130,
	126, 121, 117, 113, 109, 105, 101, 97, 93, 89, 85, 81, 77, 73, 69, 65,
	61, 56, 52, 48, 44, 40, 36, 32, 28, 24, 20, 16, 12, 8, 4, 0,
	227, 231, 235, 239, 243, 247, 251, 255, 195, 199, 203, 207, 211, 215, 219, 223,
	162, 166, 170, 174, 178, 182, 186, 191, 130, 134, 138, 142, 146, 150, 154, 158,
	97, 101, 105, 109, 113, 117, 121, 126, 65, 69, 73, 77, 81, 85, 89, 93,
	32, 36, 40, 44, 48, 52, 56, 61, 0, 4, 8, 12, 16, 20, 24, 28,
	28, 24, 20, 16, 12, 8, 4, 0, 61, 56, 52, 48, 44, 40, 36, 32,
	93, 89, 85, 81, 77, 73, 69, 65, 126, 121, 117, 113, 109, 105, 101, 97,
	158, 154, 150, 146, 142, 138, 134, 130, 191, 186, 182, 178, 174, 170, 166, 162,
	223, 219, 215, 211, 207, 203, 199, 195, 255, 251, 247, 243, 239, 235, 231, 227,
	0, 4, 8, 12, 16, 20, 24, 28, 32, 36, 40, 44, 48, 52, 56, 61,
	65, 69, 73, 77, 81, 85, 89, 93, 97, 101, 105, 109, 113, 117, 121, 126,
	130, 134, 138, 142, 146, 150, 154, 158, 162, 166, 170, 174, 178, 182, 186, 191,
	195, 199, 203, 207, 211, 215, 219, 223, 227, 231, 235, 239, 243, 247, 251, 255,
	255, 223, 191, 158, 126, 93, 61, 28, 251, 219, 186, 154, 121, 89, 56, 24,
	247, 215, 182, 150, 117, 85, 52, 20, 243, 211, 178, 146, 113, 81, 48, 16,
	239, 207, 174, 142, 109, 77, 44, 12, 235, 203, 170, 138, 105, 73, 40, 8,
	231, 199, 166, 134, 101, 69, 36, 4, 227, 195, 162, 130, 97, 65, 32, 0,
	227, 195, 162, 130, 97, 65, 32, 0, 231, 199, 166, 134, 101, 69, 36, 4,
	235, 203, 170, 138, 105, 73, 40, 8, 239, 207, 174, 142, 109, 77, 44, 12,
	243, 211, 178, 146, 113, 81, 48, 16, 247, 215, 182, 150, 117, 85, 52, 20,
	251, 219, 186, 154, 121, 89, 56, 24, 255, 223, 191, 158, 126, 93, 61, 28,
	28, 61, 93, 126, 158, 191, 223, 255, 24, 56, 89, 121, 154, 186, 219, 251,
	20, 52, 85, 117, 150, 182, 215, 247, 16, 48, 81, 113, 146, 178, 211, 243,
	12, 44, 77, 109, 142, 174, 207, 239, 8, 40, 73, 105, 138, 170, 203, 235,
	4, 36, 69, 101, 134, 166, 199, 231, 0, 32, 65, 97, 130, 162, 195, 227,
	0, 32, 65, 97, 130, 162, 195, 227, 4, 36, 69, 101, 134, 166, 199, 231,
	8, 40, 73, 105, 138, 170, 203, 235, 12, 44, 77, 109, 142, 174, 207, 239,
	16, 48, 81, 113, 146, 178, 211, 243, 20, 52, 85, 117, 150, 182, 215, 247,
	24, 56, 89, 121, 154, 186, 219, 251, 28, 61, 93, 126, 158, 191, 223, 255,
}

var turnDown8 = [512]uint8{
	255, 251, 247, 243, 239, 235, 231, 227, 195, 199, 203, 207, 211, 215, 219, 223,
	191, 186, 182, 178, 174, 170, 166, 162, 130, 134, 138, 142, 146, 150, 154, 158,
	126, 121, 117, 113, 109, 105, 101, 97, 65, 69, 73, 77, 81, 85, 89, 93,
	61, 56, 52, 48, 44, 40, 36, 32, 0, 4, 8, 12, 16, 20, 24, 28,
	227, 231, 235, 239, 243, 247, 251, 255, 223, 219, 215, 211, 207, 203, 199, 195,
	162, 166, 170, 174, 178, 182, 186, 191, 158, 154, 150, 146, 142, 138, 134, 130,
	97, 101, 105, 109, 113, 117, 121, 126, 93, 89, 85, 81, 77, 73, 69, 65,
	32, 36, 40, 44, 48, 52, 56, 61, 28, 24, 20, 16, 12, 8, 4, 0,
	0, 4, 8, 12, 16, 20, 24, 28, 61, 56, 52, 48, 44, 40, 36, 32,
	65, 69, 73, 77, 81, 85, 89, 93, 126, 121, 117, 113, 109, 105, 101, 97,
	130, 134, 138, 142, 146, 150, 154, 158, 191, 186, 182, 178, 174, 170, 166, 162,
	195, 199, 203, 207, 211, 215, 219, 223, 255, 251, 247, 243, 239, 235, 231, 227,
	28, 24, 20, 16, 12, 8, 4, 0, 32, 36, 40, 44, 48, 52, 56, 61,
	93, 89, 85, 81, 77, 73, 69, 65, 97, 101, 105, 109, 113, 117, 121, 126,
	158, 154, 150, 146, 142, 138, 134, 130, 162, 166, 170, 174, 178, 182, 186, 191,
	223, 219, 215, 211, 207, 203, 199, 195, 227, 231, 235, 239, 243, 247, 251, 255,
	255, 195, 191, 130, 126, 65, 61, 0, 251, 199, 186, 134, 121, 69, 56, 4,
	247, 203, 182, 138, 117, 73, 52, 8, 243, 207, 178, 142, 113, 77, 48, 12,
	239, 211, 174, 146, 109, 81, 44, 16, 235, 215, 170, 150, 105, 85, 40, 20,
	231, 219, 166, 154, 101, 89, 36, 24, 227, 223, 162, 158, 97, 93, 32, 28,
	227, 223, 162, 158, 97, 93, 32, 28, 231, 219, 166, 154, 101, 89, 36, 24,
	235, 215, 170, 150, 105, 85, 40, 20, 239, 211, 174, 146, 109, 81, 44, 16,
	243, 207, 178, 142, 113, 77, 48, 12, 247, 203, 182, 138, 117, 73, 52, 8,
	251, 199, 186, 134, 121, 69, 56, 4, 255, 195, 191, 130, 126, 65, 61, 0,
	0, 61, 65, 126, 130, 191, 195, 255, 4, 56, 69, 121, 134, 186, 199, 251,
	8, 52, 73, 117, 138, 182, 203, 247, 12, 48, 77, 113, 142, 178, 207, 243,
	16, 44, 81, 109, 146, 174, 211, 239, 20, 40, 85, 105, 150, 170, 215, 235,
	24, 36, 89, 101, 154, 166, 219, 231, 28, 32, 93, 97, 158, 162, 223, 227,
	28, 32, 93, 97, 158, 162, 223, 227, 24, 36, 89, 101, 154, 166, 219, 231,
	20, 40, 85, 105, 150, 170, 215, 235, 16, 44, 81, 109, 146, 174, 211, 239,
	12, 48, 77, 113, 142, 178, 207, 243, 8, 52, 73, 117, 138, 182, 203, 247,
	4, 56, 69, 121, 134, 186, 199, 251, 0, 61, 65, 126, 130, 191, 195, 255,
}
