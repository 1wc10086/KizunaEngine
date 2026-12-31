package graphicsops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// scale16Entry is one destination row or column of ScnVm.Scale16's table.
type scale16Entry struct {
	flags int
	count int
	first uint32
	last  uint32
}

type scale16Work struct {
	rowWeights []uint32
	colWeights []uint32
	rows       []scale16Entry
	cols       []scale16Entry
	rowFrom    []int
	colFrom    []int
	line       []byte
	sum        []int
	opaque     []bool
	acc        []int
	clear      []bool
	output     []byte
}

// makeScale16Axis is MakeScale16Axis. weights is the reusable v[0..n]
// vector; entries receives one entry per destination pixel.
func makeScale16Axis(weights []uint32, entries []scale16Entry, n, s, start uint32) ([]scale16Entry, uint32, bool) {
	entries = entries[:0]
	if n == 0 {
		return entries, 0, true
	}
	if cap(weights) < int(n)+1 {
		weights = make([]uint32, n+1)
	} else {
		weights = weights[:n+1]
	}
	acc, w := s>>1, uint32(0)
	for i := uint32(0); ; i++ {
		weights[i] = w
		if i == n {
			break
		}
		before := acc
		acc -= 0x100
		if before <= 0x100 {
			w++
			acc += s
		}
	}
	whole := weights[n]
	count := int(n >> 4)
	if cap(entries) < count {
		entries = make([]scale16Entry, count)
	} else {
		entries = entries[:count]
	}
	r := (start & 15) * n >> 4
	for k := 0; k < count; k++ {
		flags, wholes := 0, 0
		rest, sum := s, uint32(0)
		var first, last, head uint32
		if r != 0 {
			head = n - r
			rest = s + r - n
			if head > n || head >= uint32(len(weights)) {
				return entries, 0, false
			}
			first = weights[head]
			flags |= 0x80
			sum += first
			r = 0
		}
		if rest >= n {
			q := rest / n
			if q > 0x7FFFFFFF {
				return entries, 0, false
			}
			wholes = int(q)
			sum += whole * q
			rest -= q * n
		}
		if rest != 0 {
			if rest > n || rest >= uint32(len(weights)) {
				return entries, 0, false
			}
			last = weights[rest]
			flags |= 0x40
			sum += last
			r = rest
		}
		if sum < 0x100 && flags != 0 {
			if flags == 0x80 || (flags == 0xC0 && head >= rest) {
				first++
			} else {
				last++
			}
		}
		entries[k] = scale16Entry{flags: flags, count: wholes, first: first, last: last}
	}
	return entries, whole, true
}

func scale16Weight(a, b uint32) uint32 {
	sum := int32(int16(a&0xFFFF))*int32(int16(b&0xFFFF)) +
		int32(int16(a>>16))*int32(int16(b>>16))
	v := uint32(sum) >> 8
	if v > 0x7FFF {
		return 0x7FFF
	}
	return v
}

func scale16Load(line []byte, sum []int, opaque []bool, add bool) {
	for i := range sum {
		if i >= len(line) {
			break
		}
		if add {
			sum[i] += int(line[i])
		} else {
			sum[i] = int(line[i])
		}
	}
	for x := range opaque {
		at := x*4 + 3
		if at >= len(line) {
			break
		}
		if add {
			opaque[x] = opaque[x] && line[at] == 0xFF
		} else {
			opaque[x] = line[at] == 0xFF
		}
	}
}

func scale16Columns(sum []int, opaque []bool, wy, wholeCol uint32, cols []scale16Entry, colFrom, acc []int, clear []bool) {
	wWhole := int(scale16Weight(wholeCol, wy))
	for c, e := range cols {
		o := c * 4
		x := colFrom[c]
		a0, a1, a2, a3 := acc[o], acc[o+1], acc[o+2], acc[o+3]
		notOpaque := clear[c]
		if e.flags&0x80 != 0 {
			w := int(scale16Weight(e.first, wy))
			if i := x * 4; i >= 0 && i+3 < len(sum) {
				a0 += sum[i] * w
				a1 += sum[i+1] * w
				a2 += sum[i+2] * w
				a3 += sum[i+3] * w
			}
			if x >= 0 && x < len(opaque) {
				notOpaque = notOpaque || !opaque[x]
			}
			x++
		}
		if e.count > 0 {
			s0, s1, s2, s3 := 0, 0, 0, 0
			for n := 0; n < e.count; n++ {
				i := (x + n) * 4
				if i < 0 || i+3 >= len(sum) {
					continue
				}
				s0 += sum[i]
				s1 += sum[i+1]
				s2 += sum[i+2]
				s3 += sum[i+3]
				if x+n >= 0 && x+n < len(opaque) {
					notOpaque = notOpaque || !opaque[x+n]
				}
			}
			a0 += s0 * wWhole
			a1 += s1 * wWhole
			a2 += s2 * wWhole
			a3 += s3 * wWhole
			x += e.count
		}
		if e.flags&0x40 != 0 {
			w := int(scale16Weight(e.last, wy))
			if i := x * 4; i >= 0 && i+3 < len(sum) {
				a0 += sum[i] * w
				a1 += sum[i+1] * w
				a2 += sum[i+2] * w
				a3 += sum[i+3] * w
			}
			if x >= 0 && x < len(opaque) {
				notOpaque = notOpaque || !opaque[x]
			}
		}
		acc[o] = a0 & 0xFFFF
		acc[o+1] = a1 & 0xFFFF
		acc[o+2] = a2 & 0xFFFF
		acc[o+3] = a3 & 0xFFFF
		clear[c] = notOpaque
	}
}

func resizeSlice[T any](slice []T, n int) []T {
	if cap(slice) < n {
		return make([]T, n)
	}
	return slice[:n]
}

func readInto(m *runtime.Machine, address uint32, dst []byte) error {
	data, err := m.ReadBytes(address, int32(len(dst)))
	if err != nil {
		return err
	}
	copy(dst, data)
	return nil
}

func (s *state) scale16(m *runtime.Machine, a []int32) error {
	dst, dstPitch := uint32(a[0]), int(a[1])
	dl, dt, dr, db := int(a[2]), int(a[3]), int(a[4]), int(a[5])
	src, srcPitch := uint32(a[6]), int(a[7])
	sl, st, sr, sb := int(a[8]), int(a[9]), int(a[10]), int(a[11])
	if dstPitch <= 0 || srcPitch <= 0 {
		return fmt.Errorf("graphicsops: scale16 pitch %d/%d", dstPitch, srcPitch)
	}
	if dl < 0 || dt < 0 || sl < 0 || st < 0 {
		return fmt.Errorf("graphicsops: scale16 negative origin %d,%d from %d,%d", dl, dt, sl, st)
	}
	dw, dh, sw, sh := dr-dl, db-dt, sr-sl, sb-st
	if dw == 0 || dh == 0 || sw == 0 || sh == 0 {
		return nil
	}
	if dw < 0 || dh < 0 || sw < 0 || sh < 0 || dw > 0x7FFFFF || dh > 0x7FFFFF || sw > 0x7FFFFF || sh > 0x7FFFFF {
		return fmt.Errorf("graphicsops: scale16 rectangles %d,%d,%d,%d -> %d,%d,%d,%d", sl, st, sr, sb, dl, dt, dr, db)
	}
	if dw > 1<<20 || dh > 1<<20 || sw > 1<<20 || sh > 1<<20 {
		return fmt.Errorf("graphicsops: scale16 rectangle too large")
	}
	w := &s.scale16Work
	var rowWhole, colWhole uint32
	var ok bool
	w.rowWeights = resizeSlice(w.rowWeights, int(dh)+1)
	w.rows, rowWhole, ok = makeScale16Axis(w.rowWeights, w.rows, uint32(dh), uint32(sh), uint32(st))
	if !ok {
		return fmt.Errorf("graphicsops: scale16 row table")
	}
	w.colWeights = resizeSlice(w.colWeights, int(dw)+1)
	w.cols, colWhole, ok = makeScale16Axis(w.colWeights, w.cols, uint32(dw), uint32(sw), uint32(sl))
	if !ok {
		return fmt.Errorf("graphicsops: scale16 column table")
	}

	nc := len(w.cols)
	w.colFrom = resizeSlice(w.colFrom, nc)
	width, x := 0, 0
	for c, e := range w.cols {
		w.colFrom[c] = x
		a := x + boolInt(e.flags&0x80 != 0)
		if end := a + e.count + boolInt(e.flags&0x40 != 0); end > width {
			width = end
		}
		x = a + e.count
	}
	if width <= 0 || nc <= 0 {
		return nil
	}
	nr := len(w.rows)
	w.rowFrom = resizeSlice(w.rowFrom, nr)
	y := 0
	for r, e := range w.rows {
		w.rowFrom[r] = y
		y += e.count + boolInt(e.flags&0x80 != 0)
	}
	if nr <= 0 {
		return nil
	}

	w.line = resizeSlice(w.line, width*4)
	w.sum = resizeSlice(w.sum, width*4)
	w.opaque = resizeSlice(w.opaque, width)
	w.acc = resizeSlice(w.acc, nc*4)
	w.clear = resizeSlice(w.clear, nc)
	w.output = resizeSlice(w.output, nc*4)

	srcBase := add32(src, int64(uint32(st)>>4)*int64(srcPitch)+int64(uint32(sl)>>4)*4)
	dstBase := add32(dst, int64(uint32(dt)>>4)*int64(dstPitch)+int64(uint32(dl)>>4)*4)
	for r := 0; r < nr; r++ {
		for i := range w.acc {
			w.acc[i] = 0
		}
		for i := range w.clear {
			w.clear[i] = false
		}
		e := w.rows[r]
		row := w.rowFrom[r]
		if e.flags&0x80 != 0 {
			if err := readInto(m, add32(srcBase, int64(row)*int64(srcPitch)), w.line); err != nil {
				return err
			}
			row++
			scale16Load(w.line, w.sum, w.opaque, false)
			scale16Columns(w.sum, w.opaque, e.first, colWhole, w.cols, w.colFrom, w.acc, w.clear)
		}
		if e.count > 0 {
			for k := 0; k < e.count; k++ {
				if err := readInto(m, add32(srcBase, int64(row)*int64(srcPitch)), w.line); err != nil {
					return err
				}
				row++
				scale16Load(w.line, w.sum, w.opaque, k > 0)
			}
			scale16Columns(w.sum, w.opaque, rowWhole, colWhole, w.cols, w.colFrom, w.acc, w.clear)
		}
		if e.flags&0x40 != 0 {
			if err := readInto(m, add32(srcBase, int64(row)*int64(srcPitch)), w.line); err != nil {
				return err
			}
			scale16Load(w.line, w.sum, w.opaque, false)
			scale16Columns(w.sum, w.opaque, e.last, colWhole, w.cols, w.colFrom, w.acc, w.clear)
		}
		for c := 0; c < nc; c++ {
			o := c * 4
			w.output[o] = byte(w.acc[o] >> 8)
			w.output[o+1] = byte(w.acc[o+1] >> 8)
			w.output[o+2] = byte(w.acc[o+2] >> 8)
			if w.clear[c] {
				w.output[o+3] = byte(w.acc[o+3] >> 8)
			} else {
				w.output[o+3] = 0xFF
			}
		}
		if err := m.WriteBytes(add32(dstBase, int64(r)*int64(dstPitch)), w.output); err != nil {
			return err
		}
	}
	return nil
}

// enlarge16Row is one destination row of Enlarge16.
type enlarge16Row struct {
	source int
	mixed  bool
	upper  int
	lower  int
}

type enlarge16Work struct {
	entries  []byte
	from     []int
	mixLeft  []int
	mixRight []int
	left     []int
	right    []int
	rows     []enlarge16Row
	upper    []byte
	lower    []byte
	mixed    []byte
	output   []byte
}

func (s *state) enlarge16(m *runtime.Machine, a []int32, scale int, opaque bool) error {
	dst, dstPitch := uint32(a[0]), int(a[1])
	dl, dt, dr, db := int(a[2]), int(a[3]), int(a[4]), int(a[5])
	src, srcPitch := uint32(a[6]), int(a[7])
	sl, st, sr, sb := int(a[8]), int(a[9]), int(a[10]), int(a[11])
	table := uint32(a[12])
	if dstPitch <= 0 || srcPitch <= 0 {
		return fmt.Errorf("graphicsops: enlarge16 pitch %d/%d", dstPitch, srcPitch)
	}
	if dl < 0 || dt < 0 || sl < 0 || st < 0 {
		return fmt.Errorf("graphicsops: enlarge16 negative origin %d,%d from %d,%d", dl, dt, sl, st)
	}
	dW, dH, sW, sH := dr-dl, db-dt, sr-sl, sb-st
	if dW == 0 || dH == 0 || sW == 0 || sH == 0 {
		return nil
	}
	if sW < 0 || sH < 0 || dW < sW || dH < sH || dW > 0x7FFFFF || dH > 0x7FFFFF {
		return fmt.Errorf("graphicsops: enlarge16 rectangles %d,%d,%d,%d -> %d,%d,%d,%d", sl, st, sr, sb, dl, dt, dr, db)
	}
	if sW > 1<<20 || sH > 1<<20 || dW > 1<<20 || dH > 1<<20 {
		return fmt.Errorf("graphicsops: enlarge16 rectangle too large")
	}
	w := &s.enlarge16Work
	w.entries = resizeSlice(w.entries, (sW+1)*8)
	for i := 0; i < sW; i++ {
		value := uint16(i * scale / sW)
		for k := 0; k < 4; k++ {
			w.entries[i*8+k*2] = byte(value)
			w.entries[i*8+k*2+1] = byte(value >> 8)
		}
	}
	if sW > 0 {
		if err := m.WriteBytes(table, w.entries[:sW*8]); err != nil {
			return err
		}
	}
	if err := readInto(m, add32(table, int64(sW*8)), w.entries[sW*8:(sW+1)*8]); err != nil {
		return err
	}
	weight := func(entry, lane int) int {
		if entry < 0 || entry > sW {
			return 0
		}
		return int(w.entries[entry*8+lane*2]) | int(w.entries[entry*8+lane*2+1])<<8
	}

	columns := dW >> 4
	w.from = resizeSlice(w.from, columns)
	w.mixLeft = resizeSlice(w.mixLeft, columns)
	w.mixRight = resizeSlice(w.mixRight, columns)
	w.left = resizeSlice(w.left, columns*4)
	w.right = resizeSlice(w.right, columns*4)
	x := dW - int(uint32((sl&15)*sW)>>4)
	at, width := 0, 1
	for c := 0; c < columns; c++ {
		w.from[c] = at
		if x < sW {
			w.mixLeft[c] = x
			w.mixRight[c] = sW - x
			if at+2 > width {
				width = at + 2
			}
			at++
			x += dW - sW
		} else {
			w.mixLeft[c] = -1
			if at+1 > width {
				width = at + 1
			}
			x -= sW
			if x == 0 {
				at++
				x = dW
			}
		}
	}
	for c := 0; c < columns; c++ {
		if w.mixLeft[c] >= 0 {
			for k := 0; k < 4; k++ {
				w.left[c*4+k] = weight(w.mixLeft[c], k)
				w.right[c*4+k] = weight(w.mixRight[c], k)
			}
		}
	}

	countRows := dH >> 4
	w.rows = resizeSlice(w.rows, countRows)
	y := dH - int(uint32((st&15)*sH)>>4)
	source := 0
	for r := 0; r < countRows; r++ {
		if y >= sH {
			w.rows[r] = enlarge16Row{source: source}
			y -= sH
			if y == 0 {
				source++
				y = dH
			}
		} else {
			w.rows[r] = enlarge16Row{
				source: source,
				mixed:  true,
				upper:  ((y << 8) / sH) & 0xFFFF,
				lower:  (((sH - y) << 8) / sH) & 0xFFFF,
			}
			source++
			y += dH - sH
		}
	}
	w.upper = resizeSlice(w.upper, width*4)
	w.lower = resizeSlice(w.lower, width*4)
	w.mixed = resizeSlice(w.mixed, width*4)
	w.output = resizeSlice(w.output, columns*4)

	srcBase := add32(src, int64(uint32(st)>>4)*int64(srcPitch)+int64(uint32(sl)>>4)*4)
	dstBase := add32(dst, int64(uint32(dt)>>4)*int64(dstPitch)+int64(uint32(dl)>>4)*4)
	for r := 0; r < countRows; r++ {
		row := w.rows[r]
		if err := readInto(m, add32(srcBase, int64(row.source)*int64(srcPitch)), w.upper); err != nil {
			return err
		}
		if !row.mixed {
			copy(w.mixed, w.upper)
		} else {
			if err := readInto(m, add32(srcBase, int64(row.source+1)*int64(srcPitch)), w.lower); err != nil {
				return err
			}
			for i := range w.mixed {
				upper := (uint32(w.upper[i]) * uint32(row.upper)) & 0xFFFF
				lower := (uint32(w.lower[i]) * uint32(row.lower)) & 0xFFFF
				w.mixed[i] = byte(((upper + lower) & 0xFFFF) >> 8)
			}
		}
		rowMixed := opaque && row.mixed
		for c := 0; c < columns; c++ {
			o := c * 4
			p := w.from[c] * 4
			if w.mixLeft[c] < 0 {
				if p >= 0 && p+3 < len(w.mixed) {
					copy(w.output[o:o+4], w.mixed[p:p+4])
				}
				if rowMixed {
					w.output[o] = 0xFF
				}
				continue
			}
			for k := 0; k < 4; k++ {
				if p+k < 0 || p+4+k >= len(w.mixed) || o+k >= len(w.output) {
					continue
				}
				upper := (uint32(w.mixed[p+k]) * uint32(w.left[o+k])) & 0xFFFF
				lower := (uint32(w.mixed[p+4+k]) * uint32(w.right[o+k])) & 0xFFFF
				w.output[o+k] = byte(((upper + lower) & 0xFFFF) >> 8)
			}
			if opaque {
				w.output[o] = 0xFF
			}
		}
		if err := m.WriteBytes(add32(dstBase, int64(r)*int64(dstPitch)), w.output); err != nil {
			return err
		}
	}
	return nil
}

type areaWork struct {
	wx    []uint16
	wy    []uint16
	bytes []byte
}

func areaWeights(weights []uint16, n, s int) []uint16 {
	weights = resizeSlice(weights, n+1)
	for i := 0; i <= n; i++ {
		weights[i] = uint16(i * 256 / s)
	}
	return weights
}

func areaWeight(x, y uint16) uint16 {
	return uint16(uint32(x) * uint32(y) >> 8)
}

func writeAreaWeights(m *runtime.Machine, address uint32, weights []uint16, scratch []byte) ([]byte, error) {
	need := len(weights) * 8
	if cap(scratch) < need {
		scratch = make([]byte, need)
	} else {
		scratch = scratch[:need]
	}
	for i, weight := range weights {
		for k := 0; k < 4; k++ {
			scratch[i*8+2*k] = byte(weight)
			scratch[i*8+2*k+1] = byte(weight >> 8)
		}
	}
	return scratch, m.WriteBytes(address, scratch)
}

func (s *state) scaleArea(m *runtime.Machine, a []int32, opaque bool) error {
	dst, dstStride := uint32(a[0]), int(a[1])
	dtx, dty := int(a[2]), int(a[3])
	dW, dH := int(a[4])-dtx, int(a[5])-dty
	src, srcStride := uint32(a[6]), int(a[7])
	stx, sty := int(a[8]), int(a[9])
	sW, sH := int(a[10])-stx, int(a[11])-sty
	tableX, tableY := uint32(a[12]), uint32(a[13])
	if dW == 0 || dH == 0 || sW == 0 || sH == 0 {
		return nil
	}
	cols, rows := dW>>4, dH>>4
	if dW < 16 || dH < 16 || sW < dW || sH < dH || sW > 0x100000 || sH > 0x100000 ||
		dW > 0x100000 || dH > 0x100000 ||
		dtx < 0 || dty < 0 || stx < 0 || sty < 0 || dstStride < cols*4 || srcStride <= 0 ||
		cols <= 0 || rows <= 0 || cols > 1<<16 || rows > 1<<16 {
		return fmt.Errorf("graphicsops: scale area rectangles %d,%d,%d,%d -> %d,%d,%d,%d", stx, sty, stx+sW, sty+sH, dtx, dty, dtx+dW, dty+dH)
	}
	w := &s.areaWork
	w.wx = areaWeights(w.wx, dW, sW)
	w.wy = areaWeights(w.wy, dH, sH)
	var err error
	w.bytes, err = writeAreaWeights(m, tableX, w.wx, w.bytes)
	if err != nil {
		return err
	}
	w.bytes, err = writeAreaWeights(m, tableY, w.wy, w.bytes)
	if err != nil {
		return err
	}

	wholeX, wholeY := w.wx[dW], w.wy[dH]
	var sum [4]uint16
	add := func(p uint32, weight uint16) error {
		data, err := m.ReadBytes(p, 4)
		if err != nil {
			return err
		}
		for k := 0; k < 4; k++ {
			sum[k] = uint16(sum[k] + uint16(data[k])*weight)
		}
		return nil
	}
	addRow := func(p uint32, weight uint16, rx int) error {
		units := sW
		if rx != 0 {
			if dW-rx < 0 || dW-rx > dW {
				return fmt.Errorf("graphicsops: scale area rx %d", rx)
			}
			if err := add(p, areaWeight(w.wx[dW-rx], weight)); err != nil {
				return err
			}
			units = sW + rx - dW
			p = vm.Add32(p, 4)
		}
		if units >= dW {
			whole := areaWeight(wholeX, weight)
			for ; units >= dW; units -= dW {
				if err := add(p, whole); err != nil {
					return err
				}
				p = vm.Add32(p, 4)
			}
		}
		if units != 0 {
			if units < 0 || units > dW {
				return fmt.Errorf("graphicsops: scale area unit %d", units)
			}
			if err := add(p, areaWeight(w.wx[units], weight)); err != nil {
				return err
			}
		}
		return nil
	}

	start := add32(src, int64(uint32(sty)>>4)*int64(srcStride)+int64(uint32(stx)>>4)*4)
	target := add32(dst, int64(uint32(dty)>>4)*int64(dstStride)+int64(uint32(dtx)>>4)*4)
	rx0 := int(uint32((stx&15)*dW) >> 4)
	ry0 := int(uint32((sty&15)*dH) >> 4)
	ry := ry0
	for row := 0; row < rows; row++ {
		rx, column, at := rx0, start, target
		for col := 0; col < cols; col++ {
			sum = [4]uint16{}
			line, left := column, sH
			if ry != 0 {
				if ry > dH {
					return fmt.Errorf("graphicsops: scale area ry %d", ry)
				}
				if err := addRow(line, w.wy[dH-ry], rx); err != nil {
					return err
				}
				left = sH - dH + ry
				line = vm.Add32(line, uint32(srcStride))
			}
			for ; left >= dH; left -= dH {
				if err := addRow(line, wholeY, rx); err != nil {
					return err
				}
				line = vm.Add32(line, uint32(srcStride))
			}
			if left != 0 {
				if left < 0 || left > dH {
					return fmt.Errorf("graphicsops: scale area left %d", left)
				}
				if err := addRow(line, w.wy[left], rx); err != nil {
					return err
				}
			}
			output := []byte{byte(sum[0] >> 8), byte(sum[1] >> 8), byte(sum[2] >> 8), byte(sum[3] >> 8)}
			if opaque {
				output[0] = 0xFF
			}
			if err := m.WriteBytes(at, output); err != nil {
				return err
			}
			at = vm.Add32(at, 4)
			across := sW
			if rx != 0 {
				across = sW + rx - dW
				column = vm.Add32(column, 4)
			}
			for ; across >= dW; across -= dW {
				column = vm.Add32(column, 4)
			}
			rx = across
		}
		target = vm.Add32(target, uint32(dstStride))
		down := sH
		if ry != 0 {
			down = sH - dH + ry
			start = vm.Add32(start, uint32(srcStride))
		}
		for ; down >= dH; down -= dH {
			start = vm.Add32(start, uint32(srcStride))
		}
		ry = down
	}
	return nil
}
