package nativeops

import (
	"kizuna/enginego/brand/shiinario/vm"
)

// The scalar versions of ScnVm.NativeKernels.cpp. The C++ kernels call
// VectorRows' plain loops (the bytes the x86 code gives) when no SIMD is
// available; the Go routines below are those plain loops, so they match every
// SIMD path. The large fixed-point zoom/pan kernels (subpixel32, enlarge32,
// scale32 and its builds, blur32, scale16, enlarge16, scale area) are not
// reproduced; see doc.go.

// compare16 ports the Re:Rem Plus / Maki Fes! byte compare routine.
func (c *nativeCtx) compare16() {
	x := uint32(c.arg(0))
	y := uint32(c.arg(1))
	result := int32(0)
	for k := 0; k < 16; k++ {
		p := int8(c.u8(vm.Add32(x, uint32(k))))
		q := int8(c.u8(vm.Add32(y, uint32(k))))
		if p != q {
			if p > q {
				result = 1
			} else {
				result = -1
			}
			break
		}
	}
	c.w32(c.args.F, uint32(result))
}

// blend32 ports the Oreimo / Ero-On! blend: each byte is
// (a*w + b*w2) & 0xFFFF >> 8, with a clear first byte taking the other
// picture's other three bytes.
func (c *nativeCtx) blend32() {
	dst := c.arg(0)
	pa := c.arg(1)
	pb := c.arg(2)
	stepD := c.arg(3)
	stepA := c.arg(4)
	stepB := c.arg(5)
	width := c.arg(6)
	height := c.arg(7)
	ra := uint32(c.arg(8))
	rb := uint32(c.arg(9))
	if width <= 0 || height <= 0 || ra+rb == 0 {
		return
	}
	w := uint32(uint64(rb) * 0x101 / uint64(ra+rb))
	w2 := 0x101 - w
	// Rows are blended a segment at a time (read, blend, write), so a
	// destination sharing bytes with a source still sees each segment's
	// original source bytes, and no segment is wider than segBytes.
	const segBytes = 65536
	rowBytes := int64(width) * 4
	for y := int32(0); y < height; y++ {
		dRow := vm.Add32(uint32(dst), uint32(int64(y)*int64(stepD)))
		aRow := vm.Add32(uint32(pa), uint32(int64(y)*int64(stepA)))
		bRow := vm.Add32(uint32(pb), uint32(int64(y)*int64(stepB)))
		for off := int64(0); off < rowBytes; off += segBytes {
			n := int64(segBytes)
			if n > rowBytes-off {
				n = rowBytes - off
			}
			rowA := c.read(vm.Add32(aRow, uint32(off)), int(n))
			rowB := c.read(vm.Add32(bRow, uint32(off)), int(n))
			if c.err != nil {
				return
			}
			for p := 0; p < int(n); p += 4 {
				aClear := rowA[p] == 0
				bClear := rowB[p] == 0
				for k := 0; k < 4; k++ {
					va := uint32(rowA[p+k])
					if k > 0 && aClear {
						va = uint32(rowB[p+k])
					}
					vb := uint32(rowB[p+k])
					if k > 0 && bClear {
						vb = uint32(rowA[p+k])
					}
					sum := (va*w + vb*w2) & 0xFFFF
					rowA[p+k] = byte(sum >> 8)
				}
			}
			c.write(vm.Add32(dRow, uint32(off)), rowA)
			if c.err != nil {
				return
			}
		}
	}
}

// shift32 ports Pure Love!'s fractional-pixel row move, 16-bit lanes
// wrapping as the x86 MMX words do.
func (c *nativeCtx) shift32() {
	dst := c.arg(0)
	src := c.arg(1)
	stepD := c.arg(2)
	stepS := c.arg(3)
	width := c.arg(4)
	height := c.arg(5)
	fx := uint32(c.arg(6))
	fy := uint32(c.arg(7))
	if width <= 0 || height <= 0 {
		return
	}
	w00 := uint16((16 - fx) * (16 - fy))
	w01 := uint16(fx * (16 - fy))
	w10 := uint16((16 - fx) * fy)
	w11 := uint16(fx * fy)
	// Segments of a row are read (with the next pixel for the weights) and
	// written before the next segment, as the x86 loop goes pixel by pixel;
	// a destination overlapping the source therefore cannot smear a row
	// that has not been read yet.
	const segBytes = 65536
	rowBytes := int64(width) * 4
	output := make([]byte, segBytes)
	for y := int32(0); y < height; y++ {
		dRow := vm.Add32(uint32(dst), uint32(int64(y)*int64(stepD)))
		sRow := vm.Add32(uint32(src), uint32(int64(y)*int64(stepS)))
		sNext := vm.Add32(sRow, uint32(stepS))
		for off := int64(0); off < rowBytes; off += segBytes {
			n := int64(segBytes)
			if n > rowBytes-off {
				n = rowBytes - off
			}
			top := c.read(vm.Add32(sRow, uint32(off)), int(n)+4)
			bottom := c.read(vm.Add32(sNext, uint32(off)), int(n)+4)
			if c.err != nil {
				return
			}
			for k := int64(0); k < n; k++ {
				sum := uint32(top[k])*uint32(w00) + uint32(top[k+4])*uint32(w01) +
					uint32(bottom[k])*uint32(w10) + uint32(bottom[k+4])*uint32(w11)
				output[k] = byte(uint16(sum) >> 8)
			}
			c.write(vm.Add32(dRow, uint32(off)), output[:n])
			if c.err != nil {
				return
			}
		}
	}
}

// ruleAlpha ports the rule fade's alpha byte (VectorRows::RuleAlphaPlain).
func (c *nativeCtx) ruleAlpha(invert bool) {
	dst := c.arg(0)
	ps := c.arg(1)
	pm := c.arg(2)
	stepD := c.arg(3)
	stepS := c.arg(4)
	stepM := c.arg(5)
	width := c.arg(6)
	height := c.arg(7)
	imax := c.arg(8)
	imin := c.arg(9)
	if width == 0 || height == 0 {
		return
	}
	divisor := uint32(imax - imin + 1)
	if divisor == 0 {
		c.fallback("rule alpha")
		return
	}
	q := uint16(0x8080 / divisor)
	bias := uint16(0)
	if imin != 0 {
		bias = uint16(imin - 1)
	}
	maxValue := int16(imax)
	minValue := int16(imin)
	byteCount := int(width) * 4
	for y := int32(0); y < height; y++ {
		d := vm.Add32(uint32(dst), uint32(y*stepD))
		rowS := c.read(vm.Add32(uint32(ps), uint32(y*stepS)), byteCount)
		rowM := c.read(vm.Add32(uint32(pm), uint32(y*stepM)), byteCount)
		if c.err != nil {
			return
		}
		output := append([]byte(nil), rowS...)
		for p := 0; p < byteCount; p += 4 {
			var m int16
			if invert {
				m = int16(255 - rowM[p+3])
			} else {
				m = int16(rowM[p+3])
			}
			belowMax := maxValue > m
			inside := belowMax && m > minValue
			s := int32(output[p])
			var w uint16
			if inside {
				w = uint16(int32(m) - int32(bias))
			}
			product := int32(int16(uint16(uint32(w)*uint32(q)))) * s
			v := uint32(product) >> 15
			var extra uint32
			if !belowMax {
				extra = uint32(s)
			}
			output[p] = byte(v | extra)
		}
		c.write(d, output)
	}
}

// maskByte0 ports Raillore 3D9CA7: the first byte of each pixel times (the
// second byte of the mask's pixel + 1), >> 8.
func (c *nativeCtx) maskByte0() {
	const width = 1920
	const height = 1080
	const rowBytes = width * 4
	dst := c.arg(0)
	src := c.arg(1)
	step := c.arg(2)
	// Each row's mask bytes are read before its first bytes are written
	// (the C++ rows lambda's order), so an in-place or overlapping row
	// pair gives the x86 bytes whatever the stride.
	for y := int32(0); y < height; y++ {
		address := vm.Add32(uint32(dst), uint32(y*step))
		mask := c.read(vm.Add32(uint32(src), uint32(y*step)), rowBytes)
		row := c.read(address, rowBytes)
		if c.err != nil {
			return
		}
		for x := 0; x < rowBytes; x += 4 {
			row[x] = byte(uint32(row[x]) * (uint32(mask[x+1]) + 1) >> 8)
		}
		c.write(address, row)
	}
}

// enlargeMovie ports Sorcery Jokers' 3:2 movie enlargement (a 1280x720 BGR
// frame to 1920x1080, each 2x2 pixel block becoming 3x3). The 12-byte mask /
// count scratch area lives 0x30 bytes before the routine and is rewritten.
func (c *nativeCtx) enlargeMovie() {
	const pitch = 1920 * 3
	const pairRows = 360
	const pairs = 640
	dst := c.arg(0)
	src := c.arg(1)
	scratch := vm.Sub32(c.target, 0x30)
	// Each pair of source rows is read before its three rows are written,
	// so pairs keep the x86 order even if the pictures share bytes; the
	// Read/Write helpers also cross part boundaries the C++ Bytes view
	// would refuse.
	r0 := make([]byte, pitch)
	r1 := make([]byte, pitch)
	r2 := make([]byte, pitch)
	for y := 0; y < pairRows; y++ {
		top := c.read(vm.Add32(uint32(src), uint32(2*y*pitch)), pairs*6)
		bottom := c.read(vm.Add32(uint32(src), uint32((2*y+1)*pitch)), pairs*6)
		if c.err != nil {
			return
		}
		for i, o := 0, 0; i < pairs*6; i, o = i+6, o+9 {
			for k := 0; k < 3; k++ {
				pa := top[i+k]
				pb := top[i+3+k]
				pc := bottom[i+k]
				pd := bottom[i+3+k]
				r0[o+k] = pa
				r0[o+3+k] = byte((uint32(pa) + uint32(pb)) >> 1)
				r0[o+6+k] = pb
				r1[o+k] = byte((uint32(pa) + uint32(pc)) >> 1)
				r1[o+3+k] = byte((uint32(pa) + uint32(pb) + uint32(pc) + uint32(pd)) >> 2)
				r1[o+6+k] = byte((uint32(pb) + uint32(pd)) >> 1)
				r2[o+k] = pc
				r2[o+3+k] = byte((uint32(pc) + uint32(pd)) >> 1)
				r2[o+6+k] = pd
			}
		}
		base := vm.Add32(uint32(dst), uint32(3*y*pitch))
		c.write(base, r0)
		c.write(vm.Add32(base, pitch), r1)
		c.write(vm.Add32(base, uint32(2*pitch)), r2)
	}
	c.w32(scratch, 0xFFFFFF)
	c.w32(vm.Add32(scratch, 4), 0)
	c.w32(vm.Add32(scratch, 8), 0)
}
