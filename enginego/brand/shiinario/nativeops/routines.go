package nativeops

import (
	"bytes"
	"encoding/binary"
	"math/bits"

	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core/textcodec"
)

var (
	cpuidNoSSE2   = cp932Bytes("SSE2 をサポートしていません")
	cpuidNoSSE2JP = cp932Bytes("ＣＰＵが《ＳＳＥ２》に対応していません")
)

func cp932Bytes(text string) []byte {
	encoded, err := textcodec.EncodeCP932(text)
	if err != nil {
		return nil
	}
	return encoded
}

// ---- START 75A84 / 75EE4 / 85384: CPUID ----

func (c *nativeCtx) cpuid() {
	features := int32(0x11)
	code := c.read(c.task.CodeBase, int(c.task.CodeSize))
	contains := func(needle []byte) bool {
		return len(needle) > 0 && bytes.Contains(code, needle)
	}
	if contains(cpuidNoSSE2) || contains(cpuidNoSSE2JP) || contains([]byte("does not supported to SSE2")) {
		features = 0x71
	}
	c.setL(0, features)
	c.w32(vm.Sub32(c.target, 4), uint32(features))
}

// ---- Thumbnail / ThumbnailAt ----

// thumbnail ports ScnVm::ThumbnailAt: each output byte is the average of a
// block x block square of BGR input bytes. dstStride 0 means rows one after
// the other. One block-row of the source is read, averaged and written
// before the next, so a destination inside the source picture still gets
// the x86 loop's row-by-row bytes (and the gaps between destination rows
// are never touched).
func (c *nativeCtx) thumbnail(block, columns, rows, dst, src, stride, dstStride int32) {
	if columns <= 0 || rows <= 0 {
		return
	}
	segBytes := int64(columns) * int64(block) * 3
	if block <= 0 || segBytes > maxNativeBytes {
		// sum/(block*block) is a division by zero, and a segment past the
		// read cap cannot be buffered a row at a time.
		c.fallback("thumbnail")
		return
	}
	rowBytes := int64(columns) * 3
	if dstStride == 0 {
		dstStride = int32(rowBytes)
	}
	sums := make([]int, int(rowBytes))
	output := make([]byte, int(rowBytes))
	denom := int(block) * int(block)
	for by := int32(0); by < rows; by++ {
		for i := range sums {
			sums[i] = 0
		}
		for y := int32(0); y < block; y++ {
			rowAddr := vm.Add32(uint32(src), uint32((int64(by)*int64(block)+int64(y))*int64(stride)))
			row := c.read(rowAddr, int(segBytes))
			if c.err != nil {
				return
			}
			for bx := int32(0); bx < columns; bx++ {
				base := int(bx) * int(block) * 3
				for k := 0; k < 3; k++ {
					sum := sums[int(bx)*3+k]
					for x := 0; x < int(block); x++ {
						sum += int(row[base+k+x*3])
					}
					sums[int(bx)*3+k] = sum
				}
			}
		}
		for i, sum := range sums {
			output[i] = byte(sum / denom)
		}
		c.write(vm.Add32(uint32(dst), uint32(int64(by)*int64(dstStride))), output)
		if c.err != nil {
			return
		}
	}
}

// ---- Row copies ----

// copyRows ports ScnVm::CopyRows. Rows move one at a time (MoveMemory per
// row), so overlapping rows or blocks keep the x86 loop's forward order:
// a destination row written now is what a later overlapping source row
// reads.
func (c *nativeCtx) copyRows(dst, dstStride, src, srcStride, rows, rowBytes int32) {
	for y := int32(0); y < rows; y++ {
		c.move(vm.Add32(uint32(dst), uint32(int64(y)*int64(dstStride))),
			vm.Add32(uint32(src), uint32(int64(y)*int64(srcStride))), rowBytes)
		if c.err != nil {
			return
		}
	}
}

// rowsApartCopy ports the rowsApart lambda of START 75E25 / 76273: rows bytes
// from src one after the other into dst, rows bytes+4 apart.
func (c *nativeCtx) rowsApartCopy(rows, rowBytes int32) {
	dst := c.arg(0)
	src := c.arg(1)
	stride := rowBytes + 4
	// Per-row moves in forward order, as in copyRows.
	for y := int32(0); y < rows; y++ {
		c.move(vm.Add32(uint32(dst), uint32(y*stride)), vm.Add32(uint32(src), uint32(y*rowBytes)), rowBytes)
	}
}

// blockCopy ports ScnVm::BlockCopy.
func (c *nativeCtx) blockCopy(rows, rowBytes, stride int32) {
	src := c.arg(0)
	dst := c.arg(1)
	// Per-row moves in forward order, as in copyRows.
	for y := int32(0); y < rows; y++ {
		c.move(vm.Add32(uint32(dst), uint32(y*stride)), vm.Add32(uint32(src), uint32(y*rowBytes)), rowBytes)
	}
}

// ---- XorStream ----

// xorStream ports ScnVm::XorStream.
func (c *nativeCtx) xorStream(count int32) {
	key := uint32(c.arg(0))
	data := c.read64(uint32(c.arg(1)), int64(count)*4)
	if c.err != nil || len(data) < 4 {
		return
	}
	for i := 0; i+4 <= len(data); i += 4 {
		word := binary.LittleEndian.Uint32(data[i:]) ^ key
		binary.LittleEndian.PutUint32(data[i:], word)
		key = byteSwap(bits.RotateLeft32(key+1, 3))
	}
	c.write(uint32(c.arg(1)), data)
}

// ---- 24/32-bit casts ----

func (c *nativeCtx) to32Bits(width, height int32) {
	if width <= 0 || height <= 0 {
		return
	}
	src := c.arg(0)
	dst := c.arg(1)
	stride := c.arg(2)
	// Each source row is read before its destination row is written, so
	// overlapping rows keep the x86 loop's forward order.
	s, d := uint32(src), uint32(dst)
	row := make([]byte, int(width)*4)
	for y := int32(0); y < height; y++ {
		input := c.read(s, int(width)*3)
		if c.err != nil {
			return
		}
		for x := int32(0); x < width; x++ {
			row[4*x] = 0xFF
			row[4*x+1] = input[3*x]
			row[4*x+2] = input[3*x+1]
			row[4*x+3] = input[3*x+2]
		}
		c.write(d, row)
		s = vm.Add32(s, uint32(width*3))
		d = vm.Add32(d, uint32(stride))
	}
}

func (c *nativeCtx) bgrTo32() {
	src := c.arg(0)
	dst := c.arg(1)
	width := c.arg(2)
	height := c.arg(3)
	stride := c.arg(4)
	if width <= 0 || height <= 0 {
		return
	}
	// Segments of a row are converted and written before the next segment
	// is read (forward order, as the x86 loop), and no segment is wider
	// than segPix pixels whatever the picture width.
	const segPix = 16384
	s, d := uint32(src), uint32(dst)
	output := make([]byte, segPix*4)
	for y := int32(0); y < height; y++ {
		for off := int32(0); off < width; {
			n := width - off
			if n > segPix {
				n = segPix
			}
			input := c.read(vm.Add32(s, uint32(int64(off)*3)), int(n)*3)
			if c.err != nil {
				return
			}
			row := output[:int(n)*4]
			for x := int32(0); x < n; x++ {
				row[4*x] = 0xFF
				row[4*x+1] = input[3*x]
				row[4*x+2] = input[3*x+1]
				row[4*x+3] = input[3*x+2]
			}
			c.write(vm.Add32(d, uint32(int64(off)*4)), row)
			if c.err != nil {
				return
			}
			off += n
		}
		s = vm.Add32(s, uint32(int64(width)*3))
		d = vm.Add32(d, uint32(stride))
	}
}

func (c *nativeCtx) bgrFrom32() {
	src := c.arg(0)
	dst := c.arg(1)
	width := c.arg(2)
	height := c.arg(3)
	stride := c.arg(4)
	if width <= 0 || height <= 0 {
		return
	}
	// Segments as in bgrTo32: read, convert, write, in forward order.
	const segPix = 16384
	s, d := uint32(src), uint32(dst)
	output := make([]byte, segPix*3)
	for y := int32(0); y < height; y++ {
		for off := int32(0); off < width; {
			n := width - off
			if n > segPix {
				n = segPix
			}
			input := c.read(vm.Add32(s, uint32(int64(off)*4)), int(n)*4)
			if c.err != nil {
				return
			}
			row := output[:int(n)*3]
			for x := int32(0); x < n; x++ {
				row[3*x] = input[4*x+1]
				row[3*x+1] = input[4*x+2]
				row[3*x+2] = input[4*x+3]
			}
			c.write(vm.Add32(d, uint32(int64(off)*3)), row)
			if c.err != nil {
				return
			}
			off += n
		}
		s = vm.Add32(s, uint32(stride))
		d = vm.Add32(d, uint32(int64(width)*3))
	}
}

// ---- Move16 ----

// move16 ports ScnVm::Move16: 32-bit pixels moved by a fraction of a pixel
// with the MMX 16-bit word arithmetic of the x86 code.
func (c *nativeCtx) move16() {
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
	right := fx != 0
	below := fy != 0
	rowBytes := int64(width) * 4
	if !right && !below {
		for y := int32(0); y < height; y++ {
			dRow := vm.Add32(uint32(dst), uint32(int64(y)*int64(stepD)))
			sRow := vm.Add32(uint32(src), uint32(int64(y)*int64(stepS)))
			for off := int64(0); off < rowBytes; off += 65536 {
				n := int64(65536)
				if n > rowBytes-off {
					n = rowBytes - off
				}
				c.move(vm.Add32(dRow, uint32(off)), vm.Add32(sRow, uint32(off)), int32(n))
				if c.err != nil {
					return
				}
			}
		}
		return
	}
	w00 := uint16((16 - fx) * (16 - fy))
	w10 := uint16(fx * (16 - fy))
	w01 := uint16((16 - fx) * fy)
	w11 := uint16(fx * fy)
	// Segments are read (with the next pixel right/below) and written in
	// forward order, as the x86 loop goes, whatever the overlap.
	const segBytes = 65536
	output := make([]byte, segBytes)
	for y := int32(0); y < height; y++ {
		base := vm.Add32(uint32(src), uint32(int64(y)*int64(stepS)))
		dRow := vm.Add32(uint32(dst), uint32(int64(y)*int64(stepD)))
		for off := int64(0); off < rowBytes; off += segBytes {
			n := int64(segBytes)
			if n > rowBytes-off {
				n = rowBytes - off
			}
			readLen := int(n)
			if right {
				readLen += 4
			}
			top := c.read(vm.Add32(base, uint32(off)), readLen)
			bottom := top
			if below {
				bottom = c.read(vm.Add32(vm.Add32(base, uint32(stepS)), uint32(off)), readLen)
			}
			if c.err != nil {
				return
			}
			for i := int64(0); i < n; i++ {
				s := uint32(top[i]) * uint32(w00)
				if right {
					s += uint32(top[i+4]) * uint32(w10)
				}
				if below {
					s += uint32(bottom[i]) * uint32(w01)
				}
				if right && below {
					s += uint32(bottom[i+4]) * uint32(w11)
				}
				output[i] = byte((s & 0xFFFF) >> 8)
			}
			c.write(vm.Add32(dRow, uint32(off)), output[:n])
			if c.err != nil {
				return
			}
		}
	}
}

// ---- Saturation ----

// saturation ports ScnVm::Saturation for the two Re: Rem Plus table layouts.
func (c *nativeCtx) saturation(tableOffset int32) {
	dst := c.arg(0)
	src := c.arg(1)
	count := uint32(c.arg(2))
	k := c.arg(3)
	if count == 0 {
		return
	}
	tables := vm.Add32(c.target, uint32(tableOffset))
	byteCount := int64(count) * 3
	if dst == src || apart(int64(dst), byteCount, int64(src), byteCount) {
		// Buffered a chunk at a time so no count can force a huge
		// allocation; a chunk's pixels are read before they are written.
		const chunkPix = 8192
		for done := uint32(0); done < count; {
			m := uint32(chunkPix)
			if m > count-done {
				m = count - done
			}
			pixels := c.read(vm.Add32(uint32(src), done*3), int(m)*3)
			if c.err != nil {
				return
			}
			for i := 0; i+2 < len(pixels); i += 3 {
				px := c.saturationPixel(tables, k, int(pixels[i]), int(pixels[i+1]), int(pixels[i+2]))
				pixels[i] = px[0]
				pixels[i+1] = px[1]
				pixels[i+2] = px[2]
			}
			c.write(vm.Add32(uint32(dst), done*3), pixels)
			if c.err != nil {
				return
			}
			done += m
		}
		return
	}
	s, d := uint32(src), uint32(dst)
	for n := uint32(0); n < count; n++ {
		px := c.saturationPixel(tables, k, int(c.u8(s)), int(c.u8(vm.Add32(s, 1))), int(c.u8(vm.Add32(s, 2))))
		c.w8(d, px[0])
		c.w8(vm.Add32(d, 1), px[1])
		c.w8(vm.Add32(d, 2), px[2])
		s = vm.Add32(s, 3)
		d = vm.Add32(d, 3)
	}
}

func (c *nativeCtx) saturationPixel(tables uint32, k int32, b, g, r int) [3]byte {
	down := func(table uint32, numerator, span int32) (fine, coarse int) {
		e := span * k
		q := (numerator << 8) / span
		product := c.i32(vm.Add32(table, uint32(q*4))) * e
		coarseValue := e
		if coarseValue < 0 {
			coarseValue += 0xFF
		}
		coarse = int(coarseValue >> 8)
		if product < 0 {
			product += 0xFFFF
		}
		fine = int(product >> 16)
		return
	}
	b32, g32, r32 := int32(b), int32(g), int32(r)
	if b32 > g32 {
		if r32 > b32 {
			v1, v2 := down(vm.Add32(tables, 0x1000), b32-g32, r32-g32)
			return [3]byte{byte(r32 - int32(v1)), byte(r32 - int32(v2)), byte(r32)}
		}
		if g32 > r32 {
			v1, v2 := down(tables, g32-r32, b32-r32)
			return [3]byte{byte(b32), byte(b32 - int32(v1)), byte(b32 - int32(v2))}
		}
		v1, v2 := down(vm.Add32(tables, 0x1800), g32-r32, b32-g32)
		return [3]byte{byte(b32), byte(b32 - int32(v2)), byte(b32 - int32(v1))}
	}
	if r32 > g32 {
		v1, v2 := down(vm.Add32(tables, 0x1000), b32-g32, r32-b32)
		return [3]byte{byte(r32 - int32(v2)), byte(r32 - int32(v1)), byte(r32)}
	}
	if b32 > r32 {
		v1, v2 := down(vm.Add32(tables, 0x800), r32-b32, g32-r32)
		return [3]byte{byte(g32 - int32(v1)), byte(g32), byte(g32 - int32(v2))}
	}
	if g32 == b32 {
		return [3]byte{byte(g32), byte(g32), byte(g32)}
	}
	v1, v2 := down(vm.Add32(tables, 0x800), r32-b32, g32-b32)
	return [3]byte{byte(g32 - int32(v2)), byte(g32), byte(g32 - int32(v1))}
}

// saturationSorcery ports START 215A56's saturation (the dword-table variant).
func (c *nativeCtx) saturationSorcery() {
	dst := c.arg(0)
	src := c.arg(1)
	count := uint32(c.arg(2))
	k := c.arg(3)
	if count == 0 {
		return
	}
	// The loop below reads a pixel's three bytes before writing them (the
	// order Saturation's overlap case uses), so overlapping blocks keep
	// the x86 bytes with no size cap.
	tables := vm.Add32(c.target, 0xA7A)
	sar16 := func(x int32) int32 { return (x + ((x >> 31) & 0xFFFF)) >> 16 }
	sar8 := func(x int32) int32 { return (x + ((x >> 31) & 0xFF)) >> 8 }
	table := func(at, index int32) int32 {
		return c.i32(vm.Add32(tables, uint32(at)+uint32(index)*4))
	}
	s, d := uint32(src), uint32(dst)
	for n := uint32(0); n < count; n++ {
		b := int32(c.u8(s))
		g := int32(c.u8(vm.Add32(s, 1)))
		r := int32(c.u8(vm.Add32(s, 2)))
		var nb, ng, nr byte
		if b > g {
			if r > b {
				e := (r - g) * k
				q := ((b - g) << 8) / (r - g)
				nb = byte(r - sar16(table(0x1000, q)*e))
				ng = byte(r - sar8(e))
				nr = byte(r)
			} else if g > r {
				e := (b - r) * k
				q := ((g - r) << 8) / (b - r)
				nb = byte(b)
				ng = byte(b - sar16(table(0, q)*e))
				nr = byte(b - sar8(e))
			} else {
				e := (b - g) * k
				q := ((g - r) << 8) / (b - g)
				nb = byte(b)
				ng = byte(b - sar8(e))
				nr = byte(b - sar16(table(0x1800, q)*e))
			}
		} else if r > g {
			e := (r - b) * k
			q := ((b - g) << 8) / (r - b)
			nb = byte(r - sar8(e))
			ng = byte(r - sar16(table(0x1000, q)*e))
			nr = byte(r)
		} else if b > r {
			e := (g - r) * k
			q := ((r - b) << 8) / (g - r)
			nb = byte(g - sar16(table(0x800, q)*e))
			ng = byte(g)
			nr = byte(g - sar8(e))
		} else if g == b {
			nb, ng, nr = byte(g), byte(g), byte(g)
		} else {
			e := (g - b) * k
			q := ((r - b) << 8) / (g - b)
			nb = byte(g - sar8(e))
			ng = byte(g)
			nr = byte(g - sar16(table(0x800, q)*e))
		}
		c.w8(d, nb)
		c.w8(vm.Add32(d, 1), ng)
		c.w8(vm.Add32(d, 2), nr)
		s = vm.Add32(s, 3)
		d = vm.Add32(d, 3)
	}
}

// ---- Montage table ----

func (c *nativeCtx) montageFind() {
	key := c.arg(0)
	table := c.i32(vm.Add32(c.args.B, 0x328))
	entries := int32(vm.Add32(uint32(table), 8))
	count := int32((c.u32(vm.Add32(uint32(table), 4)) - 8) / 24)
	c.setL(1, entries)
	c.setL(5, count)
	c.setL(4, count-1)
	c.setL(3, 0)
	name := c.read(uint32(key), 16)
	if c.err != nil {
		return
	}
	zero := -1
	for i, b := range name {
		if b == 0 {
			zero = i
			break
		}
	}
	length := 16
	if zero >= 0 {
		length = zero + 1
	}
	upperASCII(name, length)
	c.write(uint32(key), name[:length])
	c.setL(2, int32(length))
	compare := func(index int32) int32 {
		probe := c.read(vm.Add32(uint32(entries), uint32(index)*24), length)
		if c.err != nil {
			return 0
		}
		at := 0
		for at < length && probe[at] == name[at] {
			at++
		}
		if at == length {
			return 0
		}
		if int8(probe[at]) > int8(name[at]) {
			return 1
		}
		return -1
	}
	low, high, found := int32(0), count-1, int32(0)
	for {
		if low >= high {
			found = low
			if compare(found) != 0 {
				c.setL(0, -1)
				return
			}
			break
		}
		middle := int32(uint32(low+high) >> 1)
		order := compare(middle)
		if order == 0 {
			found = middle
			break
		}
		if order > 0 {
			high = middle - 1
			c.setL(4, high)
		} else {
			low = middle + 1
			c.setL(3, low)
		}
	}
	c.setL(0, int32(uint32(entries)+uint32(found)*24))
}

// ---- Dword arithmetic ----

func (c *nativeCtx) addDwords(value int32) {
	count := uint32(c.arg(1))
	// mapDwords runs in 64 KiB chunks and a zero count is a no-op there.
	address := uint32(c.arg(0))
	c.mapDwords(address, address, int64(count)*4, func(x uint32) uint32 { return x + uint32(value) })
}

// ---- Record matching ----

func (c *nativeCtx) matchRecords() {
	b := c.args.B
	l := c.args.Stack
	for c.u32(vm.Add32(b, 0x174)) != c.u32(vm.Add32(b, 0x170)) {
		if c.err != nil {
			return
		}
		matched := false
		left := c.i32(vm.Add32(b, 0x178))
		if left != 0 {
			record := c.read(uint32(c.i32(vm.Add32(l, 4))), 40)
			entry := c.i32(vm.Add32(l, 8))
			for {
				if c.err != nil {
					return
				}
				if c.i32(uint32(entry)) == -1 {
					entry = int32(vm.Add32(uint32(entry), 0x30))
					continue
				}
				other := c.read(uint32(entry), 40)
				if c.err != nil {
					return
				}
				if bytes.Equal(record, other) {
					c.w32(uint32(entry), 0xFFFFFFFF)
					c.w32(vm.Add32(b, 0x178), uint32(c.i32(vm.Add32(b, 0x178))-1))
					matched = true
					break
				}
				left--
				if left == 0 {
					break
				}
				entry = int32(vm.Add32(uint32(entry), 0x30))
			}
		}
		if !matched {
			recordPtr := c.i32(vm.Add32(l, 4))
			c.w32(vm.Add32(uint32(c.i32(uint32(recordPtr))), 0x5C), 1)
		}
		c.w32(vm.Add32(b, 0x174), uint32(c.i32(vm.Add32(b, 0x174))+0x30))
		c.w32(vm.Add32(l, 4), uint32(c.i32(vm.Add32(l, 4))+0x30))
	}
	if c.i32(vm.Add32(b, 0x178)) == 0 {
		return
	}
	entry := c.i32(vm.Add32(l, 8))
	for {
		if c.err != nil {
			return
		}
		if c.i32(uint32(entry)) != -1 {
			c.w32(vm.Add32(uint32(c.i32(uint32(entry))), 0x5C), 1)
		}
		left := c.i32(vm.Add32(b, 0x178)) - 1
		c.w32(vm.Add32(b, 0x178), uint32(left))
		if left == 0 {
			break
		}
		entry = int32(vm.Add32(uint32(entry), 0x30))
	}
}

// ---- Text measuring ----

func (c *nativeCtx) textWidth(wide int32) {
	p := c.arg(0)
	table := c.arg(2)
	width := int32(0)
	for scanned := 0; scanned < maxStringScan; scanned++ {
		b := c.u8(uint32(p))
		if c.err != nil {
			return
		}
		if b == 0 {
			break
		}
		switch {
		case b == '[':
			table = c.arg(1)
			p = int32(vm.Add32(uint32(p), 1))
		case b == ']' || b == '}':
			table = c.arg(2)
			p = int32(vm.Add32(uint32(p), 1))
		case b == '{':
			table = c.arg(3)
			p = int32(vm.Add32(uint32(p), 1))
		case isLead(b):
			width += wide
			p = int32(vm.Add32(uint32(p), 2))
		default:
			width += int32(c.u8(vm.Add32(uint32(table), uint32(b))))
			p = int32(vm.Add32(uint32(p), 1))
		}
	}
	c.setL(0, width)
	c.setL(1, table)
}

func (c *nativeCtx) wcsIndexL() {
	initial := c.arg(0)
	p := initial
	char := uint16(uint32(c.arg(1)))
	result := int32(-1)
	for scanned := 0; scanned < maxStringScan; scanned++ {
		word := c.u16(uint32(p))
		if c.err != nil {
			return
		}
		if word == 0 {
			break
		}
		if word == char {
			result = int32(uint32(p-initial) >> 1)
			break
		}
		p = int32(vm.Add32(uint32(p), 2))
	}
	c.setL(0, result)
}

func (c *nativeCtx) wcsIndexF() {
	char := uint16(c.u32(c.args.F))
	initial := c.i32(vm.Add32(c.args.F, 4))
	p := initial
	result := int32(-1)
	for scanned := 0; scanned < maxStringScan; scanned++ {
		word := c.u16(uint32(p))
		if c.err != nil {
			return
		}
		if word == 0 {
			break
		}
		if word == char {
			result = int32(uint32(p-initial) >> 1)
			break
		}
		p = int32(vm.Add32(uint32(p), 2))
	}
	c.w32(vm.Add32(c.args.F, 8), uint32(result))
}

func (c *nativeCtx) strIndexF() {
	char := byte(uint32(c.u32(c.args.F)))
	start := c.i32(vm.Add32(c.args.F, 4))
	initial := start
	result := int32(-1)
	for scanned := 0; scanned < maxStringScan; scanned++ {
		b := c.u8(uint32(start))
		if c.err != nil {
			return
		}
		if b == 0 {
			break
		}
		if b == char {
			result = start - initial
			break
		}
		start = int32(vm.Add32(uint32(start), 1))
	}
	c.w32(vm.Add32(c.args.F, 8), uint32(result))
}

func (c *nativeCtx) strrchr() {
	s := c.arg(1)
	found := int32(0)
	char := byte(uint32(c.arg(2)))
	for scanned := 0; scanned < maxStringScan; scanned++ {
		if s == 0 {
			break
		}
		b := c.u8(uint32(s))
		if b == 0 {
			break
		}
		if isLead(b) {
			s = int32(vm.Add32(uint32(s), 1))
			if c.u8(uint32(s)) == 0 {
				break
			}
		} else if b == char {
			found = s
		}
		s = int32(vm.Add32(uint32(s), 1))
	}
	c.setL(0, found)
}

func (c *nativeCtx) strnicmp() {
	p := c.arg(0)
	q := c.arg(1)
	n := uint32(c.arg(2))
	lower := func(b byte) byte {
		if b >= 'A' && b <= 'Z' {
			return b | 0x20
		}
		return b
	}
	for n != 0 {
		x := lower(c.u8(uint32(p)))
		y := lower(c.u8(uint32(q)))
		if c.err != nil {
			return
		}
		if x != y {
			break
		}
		n--
		if n == 0 || x == 0 || y == 0 {
			break
		}
		p = int32(vm.Add32(uint32(p), 1))
		q = int32(vm.Add32(uint32(q), 1))
	}
	c.setL(3, int32(n))
}

// ---- Samples and masks ----

func (c *nativeCtx) samples(n, stride int32) {
	src := uint32(c.arg(0))
	dst := uint32(c.arg(1))
	d := dst
	for y := int32(0); y < n; y++ {
		s := vm.Add32(src, uint32(y*stride))
		for x := int32(0); x < n; x++ {
			value := (uint32(c.u8(vm.Add32(s, uint32(x*3)))) << 6) / 255
			c.w8(d, byte(value))
			d = vm.Add32(d, 1)
		}
	}
}

func (c *nativeCtx) mask(n, stride int32) {
	if n == 0 {
		n = 256
	}
	src := uint32(c.arg(0))
	dst := uint32(c.arg(1))
	d := dst
	for y := int32(0); y < n; y++ {
		for x := int32(0); x < n; x++ {
			value := (uint32(c.u8(vm.Add32(src, uint32(y*stride)+uint32(x*3)))) << 6) / 255
			c.w8(d, byte(value))
			d = vm.Add32(d, 1)
		}
		src = vm.Add32(src, uint32(stride))
	}
}

func (c *nativeCtx) mask22() {
	const side = 22
	const stride = 3072
	src := c.arg(0)
	dst := c.arg(1)
	// Each source row is read and its output row written before the next
	// source row, so overlapping pictures keep the forward order.
	output := make([]byte, side)
	for y := 0; y < side; y++ {
		row := c.read(vm.Add32(uint32(src), uint32(y*stride)), side*3)
		if c.err != nil {
			return
		}
		for x := 0; x < side; x++ {
			output[x] = byte((uint32(row[3*x]) << 6) / 255)
		}
		c.write(vm.Add32(uint32(dst), uint32(y*side)), output)
		if c.err != nil {
			return
		}
	}
}

// ---- Enlarging ----

func (c *nativeCtx) enlargeWhole(n, width, height, srcBack, dstBack int32) {
	dst := c.arg(0)
	dstStride := c.arg(1)
	src := c.arg(2)
	srcStride := c.arg(3)
	inBytes := width * 4
	outBytes := inBytes * n
	// Each source row is read and its n destination rows written before
	// the next source row (the C++ rows lambda's per-row order), so
	// overlapping pictures, short strides and the srcBack/dstBack row
	// overlaps all keep the x86 forward order.
	s, d := uint32(src), uint32(dst)
	output := make([]byte, int(outBytes))
	for y := int32(0); y < height; y++ {
		input := c.read(s, int(inBytes))
		if c.err != nil {
			return
		}
		for x := int32(0); x < width; x++ {
			for k := int32(0); k < n; k++ {
				copy(output[(x*n+k)*4:], input[x*4:x*4+4])
			}
		}
		dd := d
		for k := int32(0); k < n; k++ {
			c.write(dd, output)
			dd = vm.Add32(dd, uint32(dstStride))
		}
		s = vm.Add32(s, uint32(srcStride-srcBack))
		d = vm.Add32(dd, uint32(-dstBack))
	}
}

func (c *nativeCtx) enlargeThreeHalves(pairs, pairRows, srcBack, dstBack int32) {
	width32 := pairs * 8
	outBytes := pairs * 12
	dst := c.arg(0)
	dstStride := c.arg(1)
	src := c.arg(2)
	srcStride := c.arg(3)
	// Each pair of source rows is read before its three rows are written,
	// in forward order, whatever the strides or overlap.
	r0 := make([]byte, int(outBytes))
	r1 := make([]byte, int(outBytes))
	r2 := make([]byte, int(outBytes))
	for y := int32(0); y < pairRows; y++ {
		from := vm.Add32(uint32(src), uint32(y*(2*srcStride-srcBack)))
		to := vm.Add32(uint32(dst), uint32(y*(3*dstStride-dstBack)))
		top := c.read(from, int(width32))
		bottom := c.read(vm.Add32(from, uint32(srcStride)), int(width32))
		if c.err != nil {
			return
		}
		for i, o := 0, 0; i < int(width32); i, o = i+8, o+12 {
			for k := 0; k < 4; k++ {
				pa := top[i+k]
				pb := top[i+4+k]
				pc := bottom[i+k]
				pd := bottom[i+4+k]
				r0[o+k] = pa
				r0[o+4+k] = byte((uint32(pa) + uint32(pb)) >> 1)
				r0[o+8+k] = pb
				r1[o+k] = byte((uint32(pa) + uint32(pc)) >> 1)
				r1[o+4+k] = byte((uint32(pa) + uint32(pb) + uint32(pc) + uint32(pd)) >> 2)
				r1[o+8+k] = byte((uint32(pb) + uint32(pd)) >> 1)
				r2[o+k] = pc
				r2[o+4+k] = byte((uint32(pc) + uint32(pd)) >> 1)
				r2[o+8+k] = pd
			}
		}
		c.write(to, r0)
		c.write(vm.Add32(to, uint32(dstStride)), r1)
		c.write(vm.Add32(to, uint32(2*dstStride)), r2)
	}
}

// ---- ClearFrame ----

func (c *nativeCtx) clearFrame() {
	const width = 348
	const height = 208
	dst := c.arg(0)
	stride := c.arg(1)
	top := c.arg(2)
	bottom := c.arg(3)
	left := c.arg(4)
	right := c.arg(5)
	middle := int32(height) - top - bottom
	// The fills below are the x86 loop's own: a count of 0 (or less)
	// fills nothing, a count past the picture fills on into the next
	// row, and a short stride just overlaps the fills that follow.
	for y := int32(0); y < top; y++ {
		c.fill(vm.Add32(uint32(dst), uint32(y*stride)), width*4, 0)
	}
	for y := int32(0); y < bottom; y++ {
		c.fill(vm.Add32(uint32(dst), uint32((int32(height)-bottom+y)*stride)), width*4, 0)
	}
	for y := int32(0); y < middle; y++ {
		base := vm.Add32(uint32(dst), uint32((top+y)*stride))
		c.fill(base, left*4, 0)
		c.fill(vm.Add32(base, uint32((width-right)*4)), right*4, 0)
	}
}

// ---- BlankS25 ----

func (c *nativeCtx) blankS25(clear bool) {
	dst := c.arg(0)
	bytes := c.arg(1)
	code := c.arg(2)
	stride := c.arg(3)
	frameBytes := c.arg(4)
	frames := c.arg(5)
	w := c.arg(6)
	h := c.arg(7)
	// The header and frame writes below are the x86 loops' own: frames
	// or h of 0 (or less) run no frame/row loop, and the flat address
	// space takes writes past the cleared byte count as the code does.
	if clear {
		c.fill(uint32(dst), bytes, 0)
	}
	c.w32(uint32(dst), 0x353253)
	c.w32(vm.Add32(uint32(dst), 4), uint32(frames))
	frame := vm.Add32(uint32(dst), uint32(8+4*frames))
	for f := int32(0); f < frames; f++ {
		c.w32(vm.Add32(uint32(dst), uint32(8+4*f)), uint32(4*frames+8+f*frameBytes))
	}
	for f := int32(0); f < frames; f++ {
		c.w32(frame, uint32(w))
		c.w32(vm.Add32(frame, 4), uint32(h))
		if !clear {
			c.w32(vm.Add32(frame, 8), 0)
			c.w32(vm.Add32(frame, 0xC), 0)
			c.w32(vm.Add32(frame, 0x10), 0)
		}
		rows := vm.Add32(frame, 0x14)
		row := vm.Add32(rows, uint32(4*h))
		for y := int32(0); y < h; y++ {
			c.w32(vm.Add32(rows, uint32(4*y)), vm.Sub32(row, uint32(dst))+uint32(y*stride))
		}
		for y := int32(0); y < h; y++ {
			c.w32(row, uint32(code)<<16)
			c.w32(vm.Add32(row, 4), uint32(w))
			row = vm.Add32(row, uint32(stride))
		}
		frame = vm.Add32(frame, uint32(frameBytes))
	}
	c.setL(8, 0)
}

// ---- Misc scalar routines ----

func (c *nativeCtx) scaleFirstBytes() {
	const width = 348
	const height = 208
	dst := c.arg(0)
	stride := c.arg(1)
	factor := uint32(c.arg(2))
	// Rows are read, scaled and written one at a time in forward order,
	// so a stride shorter than a row just overlaps the next read.
	for y := int32(0); y < height; y++ {
		address := vm.Add32(uint32(dst), uint32(y*stride))
		row := c.read(address, width*4)
		if c.err != nil {
			return
		}
		for x := 0; x < width*4; x += 4 {
			row[x] = byte(uint32(row[x]) * factor >> 8)
		}
		c.write(address, row)
	}
}

func (c *nativeCtx) copyInverted() {
	dst := c.arg(0)
	src := c.arg(1)
	count := uint32(c.arg(2))
	var words int64
	if c.arg(3) == 0 {
		words = int64(count>>3) * 2
	} else {
		words = int64(count >> 2)
	}
	// Inverted a dword at a time in forward order (chunked when apart),
	// so overlapping blocks and any count keep the x86 bytes.
	c.mapDwordsAny(uint32(dst), uint32(src), words*4, func(x uint32) uint32 { return ^x })
}

func (c *nativeCtx) notBytes() {
	dst := c.arg(0)
	src := c.arg(1)
	count := uint32(c.arg(2))
	var byteCount int64
	if c.arg(3) == 0 {
		byteCount = int64(count>>3) * 8
	} else {
		byteCount = int64(count>>2) * 4
	}
	c.mapDwordsAny(uint32(dst), uint32(src), byteCount, func(x uint32) uint32 { return ^x })
}

func (c *nativeCtx) invertDwords() {
	address := c.arg(0)
	count := c.arg(1)
	if count <= 0 {
		return
	}
	c.mapDwords(uint32(address), uint32(address), int64(count)*4, func(x uint32) uint32 { return ^x })
}

func (c *nativeCtx) invert32() {
	address := c.arg(0)
	count := uint32(c.arg(1))
	c.mapDwords(uint32(address), uint32(address), int64(count)*4, func(x uint32) uint32 { return ^x })
}

func (c *nativeCtx) xor32() {
	dst := c.arg(0)
	src := c.arg(4)
	count := uint32(c.arg(3))
	value := uint32(c.arg(5))
	value |= value << 8
	value |= value << 16
	byteCount := int64(count) * 4
	c.mapDwordsAny(uint32(dst), uint32(src), byteCount, func(x uint32) uint32 { return x ^ value })
}

func (c *nativeCtx) xorDwords() {
	dst := c.arg(0)
	count := c.arg(3)
	src := c.arg(4)
	key := uint32(c.arg(5))
	key |= key << 8
	key |= key << 16
	if count <= 0 {
		return
	}
	byteCount := int64(count) * 4
	if dst == src || apart(int64(dst), byteCount, int64(src), byteCount) {
		c.mapDwords(uint32(dst), uint32(src), byteCount, func(x uint32) uint32 { return x ^ key })
		return
	}
	for i := int32(0); i < count; i++ {
		at := vm.Add32(uint32(dst), uint32(i)*4)
		from := vm.Add32(uint32(src), uint32(i)*4)
		c.w32(at, c.u32(from)^key)
	}
}

func (c *nativeCtx) grey400x300() {
	d := uint32(c.arg(0))
	s := uint32(c.arg(1))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			b := uint32(c.u8(s))
			g := uint32(c.u8(vm.Add32(s, 1)))
			r := uint32(c.u8(vm.Add32(s, 2)))
			v := byte((b*114478 + g*586611 + r*298912) / 1000000)
			c.w8(d, v)
			c.w8(vm.Add32(d, 1), v)
			c.w8(vm.Add32(d, 2), v)
			s = vm.Add32(s, 3)
			d = vm.Add32(d, 3)
		}
		d = vm.Add32(d, 4)
	}
}

func (c *nativeCtx) mixTwo() {
	dst := c.arg(0)
	first := c.arg(1)
	second := c.arg(2)
	dstStride := c.arg(3)
	firstStride := c.arg(4)
	secondStride := c.arg(5)
	width := uint32(c.arg(6))
	height := uint32(c.arg(7))
	shareB := uint32(c.arg(8))
	shareA := uint32(c.arg(9))
	sum := shareA + shareB
	if width == 0 || height == 0 || sum == 0 {
		return
	}
	wa := uint32(uint64(shareA) * 257 / uint64(sum))
	wb := 257 - wa
	// Segments of a row are read from both sources, mixed and written
	// before the next segment: the forward order the x86 loop gives,
	// in place (dst at a source) or apart, whatever the strides.
	const segBytes = 65536
	rowBytes := int64(width) * 4
	for y := uint32(0); y < height; y++ {
		fRow := vm.Add32(uint32(first), uint32(int64(y)*int64(firstStride)))
		sRow := vm.Add32(uint32(second), uint32(int64(y)*int64(secondStride)))
		dRow := vm.Add32(uint32(dst), uint32(int64(y)*int64(dstStride)))
		for off := int64(0); off < rowBytes; off += segBytes {
			n := int64(segBytes)
			if n > rowBytes-off {
				n = rowBytes - off
			}
			rowA := c.read(vm.Add32(fRow, uint32(off)), int(n))
			rowB := c.read(vm.Add32(sRow, uint32(off)), int(n))
			if c.err != nil {
				return
			}
			for k := 0; k < int(n); k += 4 {
				clearA := rowA[k] == 0
				clearB := rowB[k] == 0
				for j := 0; j < 4; j++ {
					va := uint32(rowA[k+j])
					if j > 0 && clearA {
						va = uint32(rowB[k+j])
					}
					vb := uint32(rowB[k+j])
					if j > 0 && clearB {
						vb = uint32(rowA[k+j])
					}
					mixed := (va*wa + vb*wb) >> 8
					if mixed > 255 {
						mixed = 255
					}
					rowA[k+j] = byte(mixed)
				}
			}
			c.write(vm.Add32(dRow, uint32(off)), rowA)
			if c.err != nil {
				return
			}
		}
	}
}

func (c *nativeCtx) sepia(thirdOff bool) {
	dst := c.arg(0)
	src := c.arg(1)
	count := uint32(c.arg(2))
	byteCount := int64(count/24) * 24
	// Under 24 bytes (or an empty count) the chunk loop runs zero times;
	// otherwise each 24-byte-aligned chunk is read before it is written,
	// which is also the order the third-pixel lookahead needs.
	const chunk = 24 * 4096
	var third [3]int
	for done := int64(0); done < byteCount; done += chunk {
		n := chunk
		if int64(n) > byteCount-done {
			n = int(byteCount - done)
		}
		buffer := c.read(vm.Add32(uint32(src), uint32(done)), n)
		if c.err != nil {
			return
		}
		for i := 0; i < n; i += 3 {
			b0 := int(buffer[i])
			b1 := int(buffer[i+1])
			b2 := int(buffer[i+2])
			if thirdOff && i%24 == 0 {
				third[0] = int(buffer[i+3])
				third[1] = int(buffer[i+4])
				third[2] = int(buffer[i+5]) | int(buffer[i+8])
			}
			if thirdOff && i%24 == 6 {
				b0, b1, b2 = third[0], third[1], third[2]
			}
			y := (b0*151 + b1*77 + b2*29) >> 8
			buffer[i] = byte(y * 145 >> 8)
			buffer[i+1] = byte(y * 200 >> 8)
			buffer[i+2] = byte(y * 240 >> 8)
		}
		c.write(vm.Add32(uint32(dst), uint32(done)), buffer)
	}
}

func (c *nativeCtx) grid24() {
	width := uint32(c.arg(9))
	start := (uint32(c.arg(4))*width + uint32(c.arg(3))) * 3
	across := uint32(c.arg(7))
	down := uint32(c.arg(8))
	step := 3 * uint32(c.arg(5))
	rowStep := 3 * uint32(c.arg(6)) * width
	dst := int32(uint32(c.arg(1)) + start)
	src := int32(uint32(c.arg(2)) + start)
	if across == 0 || down == 0 {
		return
	}
	extent := int64(down-1)*int64(rowStep) + int64(across-1)*int64(step) + 3
	if dst == src {
		return
	}
	rows := down
	if rowStep == 0 {
		rows = 1
	}
	columns := across
	if step == 0 {
		columns = 1
	}
	// Apart and in one bufferable extent: the snapshot copy. Otherwise
	// (overlapping blocks, or an extent past the buffer cap) each pixel
	// is copied in forward order, as the x86 loop does it.
	if extent <= 0x10000000 && apart(int64(dst), extent, int64(src), extent) {
		to := c.read64(uint32(dst), extent)
		from := c.read64(uint32(src), extent)
		if c.err != nil {
			return
		}
		row := int64(0)
		for j := uint32(0); j < rows; j++ {
			at := row
			for i := uint32(0); i < columns; i++ {
				copy(to[at:at+3], from[at:at+3])
				at += int64(step)
			}
			row += int64(rowStep)
		}
		c.write(uint32(dst), to)
		return
	}
	dstU, srcU := uint32(dst), uint32(src)
	for j := uint32(0); j < rows; j++ {
		for i := uint32(0); i < columns; i++ {
			off := j*rowStep + i*step
			for k := uint32(0); k < 3; k++ {
				c.w8(vm.Add32(dstU, off+k), c.u8(vm.Add32(srcU, off+k)))
			}
			if c.err != nil {
				return
			}
		}
	}
}

func (c *nativeCtx) redLine() {
	at := c.i32(vm.Add32(c.args.F, 0xE10))
	step := c.i32(vm.Add32(c.args.F, 0xE1C))
	down := c.i32(vm.Add32(c.args.F, 0xE20))
	dx := uint32(c.i32(vm.Add32(c.args.F, 0xE14)))
	dy := uint32(c.i32(vm.Add32(c.args.F, 0xE18)))
	across := dx > dy
	count, other := dx, dy
	main, side := step, down
	if !across {
		count, other = dy, dx
		main, side = down, step
	}
	// A count of 0 draws nothing; any other count steps that many times.

	offsets := [15]int32{0, 1, 2, 3, 4, 5, -3, -2, -1, 0x960, 0x961, 0x962, -0x960, -0x95F, -0x95E}
	values := [15]byte{0, 0, 0xFF, 0, 0, 0xFF, 0, 0, 0xFF, 0, 0, 0xFF, 0, 0, 0xFF}
	errorValue := count >> 1
	for n := uint32(0); n < count; n++ {
		for k := 0; k < 15; k++ {
			c.w8(vm.Add32(uint32(at), uint32(offsets[k])), values[k])
		}
		at = int32(vm.Add32(uint32(at), uint32(main)))
		errorValue += other
		if errorValue >= count {
			errorValue -= count
			at = int32(vm.Add32(uint32(at), uint32(side)))
		}
	}
}

func (c *nativeCtx) palette8() {
	const width = 400
	const height = 300
	const out = width * 2 * 3
	source := c.arg(0)
	dst := c.arg(1)
	scale := uint32(c.arg(2))
	tables := vm.Add32(vm.Sub32(c.target, 0xB80), 0xD70)
	// The palette and shift tables are built (into Go memory and the
	// module tables) before any destination row is written, and each
	// source row is read just before its two destination rows, so
	// overlapping blocks keep that order and need no interpreter.
	var colour [256]uint32
	shift := func(e uint32, by uint32) uint32 {
		return ((e >> by) & 0xFF) * scale >> 8
	}
	for i := 0; i < 256; i++ {
		e := c.u32(vm.Add32(uint32(source), uint32(4*i)))
		if scale != 0x100 {
			ebx := ((shift(e, 24)<<8|shift(e, 16))<<8 | shift(e, 8)) << 8
			e = shift(e, 0) | ebx
		}
		colour[i] = e
		base := vm.Add32(uint32(tables), uint32(4*i))
		c.w32(base, e)
		c.w32(vm.Add32(uint32(tables), uint32(0x400+4*i)), e<<24)
		c.w32(vm.Add32(uint32(tables), uint32(0x800+4*i)), e>>8)
		c.w32(vm.Add32(uint32(tables), uint32(0xC00+4*i)), e<<16)
		c.w32(vm.Add32(uint32(tables), uint32(0x1000+4*i)), e>>16)
		c.w32(vm.Add32(uint32(tables), uint32(0x1400+4*i)), e<<8)
	}
	line := make([]uint32, out/4)
	buffer := make([]byte, out)
	for y := 0; y < height; y++ {
		row := c.read(vm.Add32(uint32(source), uint32(0x400+(height-1-y)*width)), width)
		if c.err != nil {
			return
		}
		for x := 0; x < width; x += 2 {
			p := colour[row[x]]
			q := colour[row[x+1]]
			k := (x / 2) * 3
			line[k] = p | p<<24
			line[k+1] = p>>8 | q<<16
			line[k+2] = q>>16 | q<<8
		}
		for j, value := range line {
			binary.LittleEndian.PutUint32(buffer[j*4:], value)
		}
		at := vm.Add32(uint32(dst), uint32(2*y*out))
		c.write(at, buffer)
		c.write(vm.Add32(at, uint32(out)), buffer)
	}
}

func (c *nativeCtx) copy32() {
	dst := c.arg(0)
	src := c.arg(1)
	stepD := c.arg(2)
	stepS := c.arg(3)
	width := uint32(c.arg(4))
	height := uint32(c.arg(5))
	if width == 0 || height == 0 {
		return
	}
	rowBytes := int64(width) * 4
	// Each row moves in pieces of at most 1 MiB, forward row by row, so
	// overlapping rectangles keep the x86 copy order at any size.
	for y := uint32(0); y < height; y++ {
		dRow := vm.Add32(uint32(dst), y*uint32(stepD))
		sRow := vm.Add32(uint32(src), y*uint32(stepS))
		for off := int64(0); off < rowBytes; off += 1 << 20 {
			n := int64(1 << 20)
			if n > rowBytes-off {
				n = rowBytes - off
			}
			c.move(vm.Add32(dRow, uint32(off)), vm.Add32(sRow, uint32(off)), int32(n))
			if c.err != nil {
				return
			}
		}
	}
}

func (c *nativeCtx) space8740() {
	p := c.arg(0)
	n := c.arg(1)
	if n == 0 {
		return
	}
	n--
	if n == 0 {
		return
	}
	for n != 0 {
		if c.u16(uint32(p)) == 0x4081 {
			c.w16(uint32(p), 0x4087)
			p = int32(vm.Add32(uint32(p), 2))
			n--
			if n == 0 {
				break
			}
			n--
		} else {
			p = int32(vm.Add32(uint32(p), 1))
			n--
		}
	}
}

func (c *nativeCtx) fullwidth() {
	dst := c.arg(0)
	src := c.arg(1)
	table := vm.Add32(c.target, 0x34)
	d, s := uint32(dst), uint32(src)
	for scanned := 0; scanned < maxStringScan; scanned++ {
		ch := c.u8(s)
		if c.err != nil {
			return
		}
		if ch == 0 {
			break
		}
		if isLead(ch) {
			c.w16(d, c.u16(s))
			s = vm.Add32(s, 2)
			d = vm.Add32(d, 2)
		} else if ch >= 0x20 && ch <= 0x7E {
			c.w16(d, c.u16(vm.Add32(table, uint32(2*ch))))
			s = vm.Add32(s, 1)
			d = vm.Add32(d, 2)
		} else {
			c.w8(d, c.u8(s))
			s = vm.Add32(s, 1)
			d = vm.Add32(d, 1)
		}
	}
	c.w8(d, 0)
}

func (c *nativeCtx) swap() {
	p := c.arg(0)
	q := c.arg(1)
	n := uint32(c.arg(2))
	if apart(int64(p), int64(n), int64(q), int64(n)) {
		// Swapped a bufferful at a time, whatever the count.
		const seg = 65536
		for off := uint32(0); off < n; {
			m := uint32(seg)
			if m > n-off {
				m = n - off
			}
			x := c.read(vm.Add32(uint32(p), off), int(m))
			y := c.read(vm.Add32(uint32(q), off), int(m))
			if c.err != nil {
				return
			}
			c.write(vm.Add32(uint32(p), off), y)
			c.write(vm.Add32(uint32(q), off), x)
			if c.err != nil {
				return
			}
			off += m
		}
		return
	}
	for k := n >> 2; k > 0; k-- {
		x := c.u32(uint32(p))
		y := c.u32(uint32(q))
		c.w32(uint32(p), y)
		c.w32(uint32(q), x)
		p = int32(vm.Add32(uint32(p), 4))
		q = int32(vm.Add32(uint32(q), 4))
	}
	for k := n & 3; k > 0; k-- {
		x := c.u8(uint32(p))
		y := c.u8(uint32(q))
		c.w8(uint32(p), y)
		c.w8(uint32(q), x)
		p = int32(vm.Add32(uint32(p), 1))
		q = int32(vm.Add32(uint32(q), 1))
	}
}

func (c *nativeCtx) montageUpper() {
	table := c.i32(vm.Add32(c.args.B, 0x328))
	count := (c.u32(vm.Add32(uint32(table), 4)) - 8) / 24
	entry := vm.Add32(uint32(table), 8)
	for ; count > 0; count-- {
		name := c.read(entry, 16)
		if c.err != nil {
			return
		}
		zero := 16
		for i, b := range name {
			if b == 0 {
				zero = i
				break
			}
		}
		upperASCII(name, zero)
		c.write(entry, name)
		entry = vm.Add32(entry, 24)
	}
}

func (c *nativeCtx) checksum() {
	p := uint32(c.arg(0))
	n := uint32(c.arg(1))
	sum := uint32(0)
	const chunk = 1 << 16
	for left := n >> 2; left > 0; {
		words := left
		if words > chunk/4 {
			words = chunk / 4
		}
		data := c.read(p, int(words)*4)
		if c.err != nil {
			return
		}
		for k := 0; k < int(words)*4; k += 4 {
			sum = bits.RotateLeft32(sum+binary.LittleEndian.Uint32(data[k:]), -3)
		}
		p = vm.Add32(p, words*4)
		left -= words
	}
	rest := int(n & 3)
	if rest != 0 {
		tail := uint32(0)
		for k := rest - 1; k >= 0; k-- {
			tail = tail<<8 | uint32(c.u8(vm.Add32(p, uint32(k))))
		}
		sum = bits.RotateLeft32(sum+tail, -3)
	}
	c.setL(0, int32(sum))
}

func (c *nativeCtx) escapeCopy() {
	src := uint32(c.arg(0))
	dst := uint32(c.arg(1))
	set := c.read(uint32(c.arg(2)), 5)
	if c.err != nil {
		return
	}
	doubled := [5]byte{set[0], set[1], set[2], set[3], set[4]}
	var output []byte
	for p, scanned := src, 0; scanned < maxStringScan; scanned++ {
		b := c.u8(p)
		if c.err != nil {
			return
		}
		if b == 0 {
			break
		}
		if isLead(b) {
			output = append(output, b, c.u8(vm.Add32(p, 1)))
			p = vm.Add32(p, 2)
			continue
		}
		for _, value := range doubled {
			if value == b {
				output = append(output, b)
				break
			}
		}
		output = append(output, b)
		p = vm.Add32(p, 1)
	}
	output = append(output, 0)
	c.write(dst, output)
}

func (c *nativeCtx) findMark() {
	p := c.arg(0)
	kind := int32(0)
	for scanned := 0; scanned < maxStringScan; scanned++ {
		b := c.u8(uint32(p))
		if c.err != nil {
			return
		}
		if b == 0 {
			break
		}
		switch {
		case b == '[':
			kind = 1
		case b == '{':
			kind = 2
		case isLead(b):
			kind = 3
		default:
			kind = 0
		}
		if kind != 0 {
			break
		}
		p = int32(vm.Add32(uint32(p), 1))
	}
	c.setL(0, kind)
	if kind != 0 {
		c.setL(1, p)
	}
}

func (c *nativeCtx) unrelocateS25() {
	picture := c.arg(0)
	frames := c.i32(vm.Add32(uint32(picture), 4))
	if frames <= 0 {
		return
	}
	for i := int32(0); i < frames; i++ {
		at := vm.Add32(uint32(picture), uint32(8+4*i))
		frame := c.i32(at)
		if frame == 0 {
			continue
		}
		c.w32(at, uint32(frame-picture))
		height := c.i32(vm.Add32(uint32(frame), 4))
		for y := int32(0); y < height; y++ {
			row := vm.Add32(uint32(frame), uint32(0x14+4*y))
			c.w32(row, uint32(c.i32(row)-picture))
		}
	}
}

func (c *nativeCtx) skipDoubleBytes() {
	p := c.arg(5)
	var b byte
	for scanned := 0; scanned < maxStringScan; scanned++ {
		b = c.u8(uint32(p))
		if c.err != nil {
			return
		}
		if !isLead(b) {
			break
		}
		p = int32(vm.Add32(uint32(p), 2))
	}
	if b == 0 {
		c.setL(1, 0)
	} else {
		c.setL(1, p)
	}
}

func (c *nativeCtx) ruleWipe(pixels int32) {
	dst := c.arg(0)
	pa := c.arg(1)
	pb := c.arg(2)
	pm := c.arg(3)
	from := c.arg(4)
	span := c.arg(5)
	pixelsBytes := int64(pixels) * 4
	if span == 0 {
		// 0x10000/span below is a division by zero in the x86 code too.
		c.fallback("rule wipe")
		return
	}
	low := int16(from)
	if from < 0 {
		low = 0
	}
	high := int16(from + span)
	start := uint16(from)
	quotient := uint32(0x10000) / uint32(span)
	packed := quotient<<16 | quotient
	q := [2]uint16{uint16(packed), uint16(packed >> 16)}
	if !apart(int64(dst), pixelsBytes, int64(pa), pixelsBytes) ||
		!apart(int64(dst), pixelsBytes, int64(pb), pixelsBytes) ||
		!apart(int64(dst), pixelsBytes, int64(pm), pixelsBytes) {
		// Overlapping: a byte at a time from A, B and the mask, written
		// as it is read, the x86 loop's order.
		dU, aU, bU, mU := uint32(dst), uint32(pa), uint32(pb), uint32(pm)
		for i := int64(0); i < pixelsBytes; i++ {
			at := uint32(i)
			ba := c.u8(vm.Add32(aU, at))
			bb := c.u8(vm.Add32(bU, at))
			m := int16(c.u8(vm.Add32(mU, at)))
			aboveLow := m > low
			belowHigh := high > m
			between := aboveLow && belowHigh
			t := 0
			rest := 0
			if between {
				t = int((uint16(int32(m)-int32(start)) * q[i&1]) >> 8 & 0xFF)
				rest = int(uint16(-t) & 0xFF)
			}
			outside := 0
			if !aboveLow {
				outside |= int(ba)
			}
			if !belowHigh {
				outside |= int(bb)
			}
			value := uint16(int(ba)*rest + int(bb)*t)
			c.w8(vm.Add32(dU, at), byte(value>>8|uint16(outside)))
			if c.err != nil {
				return
			}
		}
		return
	}
	bytesA := c.read64(uint32(pa), pixelsBytes)
	bytesB := c.read64(uint32(pb), pixelsBytes)
	mask := c.read64(uint32(pm), pixelsBytes)
	if c.err != nil {
		return
	}
	output := make([]byte, int(pixelsBytes))
	for i := range output {
		m := int16(mask[i])
		aboveLow := m > low
		belowHigh := high > m
		between := aboveLow && belowHigh
		t := 0
		rest := 0
		if between {
			t = int((uint16(int32(m)-int32(start)) * q[i&1]) >> 8 & 0xFF)
			rest = int(uint16(-t) & 0xFF)
		}
		outside := 0
		if !aboveLow {
			outside |= int(bytesA[i])
		}
		if !belowHigh {
			outside |= int(bytesB[i])
		}
		value := uint16(int(bytesA[i])*rest + int(bytesB[i])*t)
		output[i] = byte(value>>8 | uint16(outside))
	}
	c.write(uint32(dst), output)
}

func (c *nativeCtx) count32(stride int32) {
	src := c.arg(0)
	for k := int32(0); k < 3; k++ {
		count := int32(0)
		if src != 0 {
			for y := int32(0); y < 32; y++ {
				for x := int32(0); x < 32; x++ {
					if c.u8(vm.Add32(uint32(src), uint32(k*96+y*stride+x*3))) != 0 {
						count++
					}
				}
			}
		}
		c.setL(int(1+k), count)
	}
}

func (c *nativeCtx) copy856() {
	const rows = 482
	const rowBytes = 856 * 3
	const stride = 5760
	dst := c.arg(0)
	src := c.arg(4)
	// Per-row copies in forward order, as in copyRows.
	for y := int32(0); y < rows; y++ {
		row := c.read(vm.Add32(uint32(src), uint32(y*stride)), rowBytes)
		c.write(vm.Add32(uint32(dst), uint32(y*rowBytes)), row)
	}
}

// memcmp reports 0 when the count bytes at x and y are equal, else 1, in l[3].
func (c *nativeCtx) memcmp() {
	x := c.arg(0)
	y := c.arg(1)
	count := c.arg(2)
	result := int32(0)
	// Compared a bufferful at a time; a count of 0 (or less) compares
	// equal without reading, as the C++ version's count-0 case does.
	const seg = 65536
	for off := int32(0); off < count; {
		n := int32(seg)
		if n > count-off {
			n = count - off
		}
		a := c.read(vm.Add32(uint32(x), uint32(off)), int(n))
		b := c.read(vm.Add32(uint32(y), uint32(off)), int(n))
		if c.err != nil {
			return
		}
		if !bytes.Equal(a, b) {
			result = 1
			break
		}
		off += n
	}
	c.setL(3, result)
}

// ---- Small names used by the registry ----

func (c *nativeCtx) ret() {}
