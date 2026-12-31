package render

import "encoding/binary"

// blendKind is the compositing mode selected by the sprite flags.
type blendKind uint8

const (
	blendAlpha blendKind = iota
	blendTint
	blendAdd
	blendSilhouette
	blendOpaque
	blendMask
)

// spriteBlend carries the tables FUN_0044346A builds. A value is created on
// the stack per sprite, so composing a list stays allocation-free.
type spriteBlend struct {
	kind     blendKind
	alpha    int
	t1       [256]byte
	t2       [256]byte
	tint     [3]int
	tintPart [3]int
}

// StepTable is ScnVm::StepTable: the stepped scaling table with an initial
// half step.
func StepTable(table []byte, weight, total int) {
	if weight == 0 {
		for i := range table {
			table[i] = 0
		}
		return
	}
	counter := uint32(total) >> 1
	value := 0
	for i := 0; ; i++ {
		table[i] = byte(value)
		if i+1 == 256 {
			return
		}
		if counter >= uint32(weight) {
			counter -= uint32(weight)
		} else {
			counter = counter - uint32(weight) + uint32(total)
			value++
		}
	}
}

// makeSpriteBlend mirrors FUN_0044346A plus the SpriteDrawable flag checks.
// The returned bool is false for a plain copy.
func makeSpriteBlend(flags uint32, tint uint32) (spriteBlend, bool) {
	var b spriteBlend
	alpha := int(flags & 0x1FF)
	if flags&0x0C000000 != 0 {
		if flags&0x08000000 != 0 {
			b.kind = blendOpaque
		} else {
			b.kind = blendMask
		}
		return b, true
	}
	switch flags & 0x70000000 {
	case 0:
		return b, false
	case 0x40000000:
		b.kind = blendAlpha
		b.alpha = alpha
	case 0x20000000:
		b.kind = blendTint
		b.alpha = min(alpha, 0x100)
	case 0x60000000:
		b.kind = blendSilhouette
		b.alpha = min(alpha, 0x100)
	case 0x10000000:
		b.kind = blendAdd
		b.alpha = alpha
	default:
		b.kind = blendAdd
		b.alpha = min(alpha, 0x100)
	}
	if b.kind == blendAlpha || b.kind == blendAdd || b.kind == blendTint || b.kind == blendSilhouette {
		StepTable(b.t1[:], b.alpha, 256)
		StepTable(b.t2[:], 256-b.alpha, 256)
		b.tint[0] = int(tint & 0xFF)
		b.tint[1] = int((tint >> 8) & 0xFF)
		b.tint[2] = int((tint >> 16) & 0xFF)
		for k := 0; k < 3; k++ {
			b.tintPart[k] = int(b.t1[b.tint[k]])
		}
	}
	return b, true
}

// BlendByte mirrors the engine's d + ((source-d) * alpha >> 8). Go's signed
// right shift is arithmetic, like the C++ int shift.
func BlendByte(d, source, alpha int) byte {
	return byte(((source-d)*alpha >> 8) + d)
}

// fill24 writes one colour over n pixels.
func fill24(row []byte, d, n int, b, g, r byte) {
	for i := 0; i < n; i++ {
		row[d] = b
		row[d+1] = g
		row[d+2] = r
		d += 3
	}
}

// alphaPixels mirrors AlphaPixelsPlain: ABGR source pixels over BGR
// destination pixels. table is the optional alpha translation table.
func alphaPixels(row []byte, d int, payload []byte, off, n int, table *[256]byte) {
	for i := 0; i < n; i++ {
		s := off + i*4
		alpha := payload[s]
		if table != nil {
			alpha = table[alpha]
		}
		switch alpha {
		case 0xFF:
			row[d] = payload[s+1]
			row[d+1] = payload[s+2]
			row[d+2] = payload[s+3]
		case 0:
			// leave the destination
		default:
			row[d] = BlendByte(int(row[d]), int(payload[s+1]), int(alpha))
			row[d+1] = BlendByte(int(row[d+1]), int(payload[s+2]), int(alpha))
			row[d+2] = BlendByte(int(row[d+2]), int(payload[s+3]), int(alpha))
		}
		d += 3
	}
}

// colourAlpha mirrors ColourAlpha: one BGR colour at alpha over n pixels.
func colourAlpha(row []byte, d int, b, g, r byte, alpha int, n int) {
	for i := 0; i < n; i++ {
		row[d] = BlendByte(int(row[d]), int(b), alpha)
		row[d+1] = BlendByte(int(row[d+1]), int(g), alpha)
		row[d+2] = BlendByte(int(row[d+2]), int(r), alpha)
		d += 3
	}
}

// drawRun writes one run into a BGR row. address is the virtual byte offset
// of row[d] used by the MMX-alignment branches; only its low three bits
// matter.
func drawRun(row []byte, d int, method RunMethod, n int, payload []byte, off, address int, blend *spriteBlend) {
	if n <= 0 {
		return
	}
	if blend != nil {
		switch blend.kind {
		case blendAlpha:
			drawRunAlpha(row, d, method, n, payload, off, address, blend)
			return
		case blendTint:
			drawRunTint(row, d, method, n, payload, off, address, blend)
			return
		case blendAdd:
			drawRunAdd(row, d, method, n, payload, off, address, blend)
			return
		case blendOpaque:
			drawRunOpaque(row, d, method, n, payload, off)
			return
		case blendMask:
			drawRunMask(row, d, method, n, payload, off)
			return
		case blendSilhouette:
			// Silhouette is drawn by drawRowRuns, which knows about pending
			// opaque runs.
			return
		}
	}
	switch method {
	case RunBGR:
		copy(row[d:d+n*3], payload[off:off+n*3])
	case RunColor:
		fill24(row, d, n, payload[off], payload[off+1], payload[off+2])
	case RunBGRA:
		alphaPixels(row, d, payload, off, n, nil)
	default:
		if method >= RunColorA {
			colourAlpha(row, d, payload[off+1], payload[off+2], payload[off+3], int(payload[off]), n)
		}
	}
}

func drawRunAlpha(row []byte, d int, method RunMethod, n int, payload []byte, off, address int, b *spriteBlend) {
	switch method {
	case RunBGR:
		a := b.alpha
		bb := 256 - a
		left, at := n*3, 0
		head := (-address) & 7
		table := func(i int) byte {
			return byte(int(b.t1[payload[off+i]]) + int(b.t2[row[d+i]]))
		}
		block := func(i int) byte {
			s := int(payload[off+i])
			dd := int(row[d+i])
			return byte(min(255, ((s*a+dd*bb)&0xFFFF)>>8))
		}
		if head != 0 {
			for h := head & 3; h > 0 && left > 0; h-- {
				row[d+at] = table(at)
				at++
				left--
			}
			if left > 0 && left < 4 {
				for ; left > 0; left-- {
					row[d+at] = table(at)
					at++
				}
			} else if left > 0 && head&4 != 0 {
				for q := 0; q < 4; q++ {
					row[d+at+q] = block(at + q)
				}
				at += 4
				left -= 4
			}
		}
		for ; left >= 8; at, left = at+8, left-8 {
			for q := 0; q < 8; q++ {
				row[d+at+q] = block(at + q)
			}
		}
		if left >= 4 {
			for q := 0; q < 4; q++ {
				row[d+at+q] = block(at + q)
			}
			at += 4
			left -= 4
		}
		for ; left > 0; left-- {
			row[d+at] = table(at)
			at++
		}
	case RunColor:
		a := b.alpha
		bb := 256 - a
		c0 := byte(int(payload[off]) * a >> 8)
		c1 := byte(int(payload[off+1]) * a >> 8)
		c2 := byte(int(payload[off+2]) * a >> 8)
		tablePixel := func(at int) {
			row[at] = byte(int(b.t2[row[at]]) + int(c0))
			row[at+1] = byte(int(b.t2[row[at+1]]) + int(c1))
			row[at+2] = byte(int(b.t2[row[at+2]]) + int(c2))
		}
		left := n
		if left < 15 {
			for ; left > 0; left-- {
				tablePixel(d)
				d += 3
			}
			return
		}
		abs := address
		for ; abs&7 != 0 && left > 0; left-- {
			tablePixel(d)
			d += 3
			abs += 3
		}
		for groups := left >> 3; groups > 0; groups-- {
			for q := 0; q < 24; q++ {
				var c byte
				switch q % 3 {
				case 0:
					c = c0
				case 1:
					c = c1
				default:
					c = c2
				}
				v := min(255, int(row[d+q])*bb>>8)
				row[d+q] = byte(v + int(c))
			}
			d += 24
			abs += 24
		}
		for left &= 7; left > 0; left-- {
			tablePixel(d)
			d += 3
		}
	case RunBGRA:
		alphaPixels(row, d, payload, off, n, &b.t1)
	default:
		if method >= RunColorA {
			alpha := int(b.t1[payload[off]])
			colourAlpha(row, d, payload[off+1], payload[off+2], payload[off+3], alpha, n)
		}
	}
}

func drawRunTint(row []byte, d int, method RunMethod, n int, payload []byte, off, address int, b *spriteBlend) {
	t2 := &b.t2
	switch method {
	case RunBGR:
		table := func(pixels int) {
			for k := 0; k < pixels*3; k++ {
				v := int(payload[off+k])
				row[d+k] = byte(int(t2[v]) + b.tintPart[k%3])
			}
			d += pixels * 3
			off += pixels * 3
		}
		left := n
		if left < 15 {
			table(left)
			return
		}
		head := address & 3
		table(head)
		left -= head
		if address&4 != 0 {
			table(4)
			left -= 4
		}
		a := b.alpha
		for groups := left >> 3; groups > 0; groups-- {
			for k := 0; k < 24; k++ {
				c := int(payload[off+k])
				row[d+k] = byte((((b.tint[k%3]-c)*a & 0xFFFF) >> 8) + c)
			}
			d += 24
			off += 24
		}
		left &= 7
		if left >= 4 {
			table(4)
			left -= 4
		}
		table(left)
	case RunColor:
		pb := byte(int(t2[payload[off]]) + b.tintPart[0])
		pg := byte(int(t2[payload[off+1]]) + b.tintPart[1])
		pr := byte(int(t2[payload[off+2]]) + b.tintPart[2])
		fill24(row, d, n, pb, pg, pr)
	case RunBGRA:
		for i := 0; i < n; i++ {
			s := off + i*4
			alpha := int(payload[s])
			for k := 0; k < 3; k++ {
				source := int(t2[payload[s+1+k]]) + b.tintPart[k]
				row[d+k] = BlendByte(int(row[d+k]), source, alpha)
			}
			d += 3
		}
	default:
		if method >= RunColorA {
			alpha := int(payload[off])
			tb := int(t2[payload[off+1]]) + b.tintPart[0]
			tg := int(t2[payload[off+2]]) + b.tintPart[1]
			tr := int(t2[payload[off+3]]) + b.tintPart[2]
			for i := 0; i < n; i++ {
				row[d] = BlendByte(int(row[d]), tb, alpha)
				row[d+1] = BlendByte(int(row[d+1]), tg, alpha)
				row[d+2] = BlendByte(int(row[d+2]), tr, alpha)
				d += 3
			}
		}
	}
}

func addSaturated(d, v int) byte { return byte(min(255, d+v)) }

func drawRunAdd(row []byte, d int, method RunMethod, n int, payload []byte, off, address int, b *spriteBlend) {
	switch method {
	case RunBGR:
		bytes := n * 3
		k := 0
		if n >= 5 {
			for ; ((address+k)&7) != 0; k++ {
				row[d+k] = addSaturated(int(row[d+k]), int(b.t1[payload[off+k]]))
			}
			a := b.alpha
			end := k + ((bytes - k) &^ 7)
			for ; k < end; k++ {
				row[d+k] = addSaturated(int(row[d+k]), (int(payload[off+k])*a&0xFFFF)>>8)
			}
		}
		for ; k < bytes; k++ {
			row[d+k] = addSaturated(int(row[d+k]), int(b.t1[payload[off+k]]))
		}
	case RunColor:
		b0 := int(b.t1[payload[off]])
		g0 := int(b.t1[payload[off+1]])
		r0 := int(b.t1[payload[off+2]])
		for i := 0; i < n; i++ {
			row[d] = addSaturated(int(row[d]), b0)
			row[d+1] = addSaturated(int(row[d+1]), g0)
			row[d+2] = addSaturated(int(row[d+2]), r0)
			d += 3
		}
	case RunBGRA:
		for i := 0; i < n; i++ {
			s := off + i*4
			alpha := int(payload[s])
			for k := 0; k < 3; k++ {
				row[d+k] = addSaturated(int(row[d+k]), int(b.t1[payload[s+1+k]])*alpha>>8)
			}
			d += 3
		}
	default:
		if method >= RunColorA {
			alpha := int(payload[off])
			addB := int(b.t1[payload[off+1]]) * alpha >> 8
			addG := int(b.t1[payload[off+2]]) * alpha >> 8
			addR := int(b.t1[payload[off+3]]) * alpha >> 8
			for i := 0; i < n; i++ {
				row[d] = addSaturated(int(row[d]), addB)
				row[d+1] = addSaturated(int(row[d+1]), addG)
				row[d+2] = addSaturated(int(row[d+2]), addR)
				d += 3
			}
		}
	}
}

func drawRunOpaque(row []byte, d int, method RunMethod, n int, payload []byte, off int) {
	switch method {
	case RunBGR:
		copy(row[d:d+n*3], payload[off:off+n*3])
	case RunColor:
		fill24(row, d, n, payload[off], payload[off+1], payload[off+2])
	case RunBGRA:
		for i := 0; i < n; i++ {
			s := off + i*4
			row[d] = payload[s+1]
			row[d+1] = payload[s+2]
			row[d+2] = payload[s+3]
			d += 3
		}
	default:
		if method >= RunColorA {
			// The executable writes blue, green, blue for the one-colour
			// ABGR run (DrawRunOpaque's case 0), quirk kept.
			for i := 0; i < n; i++ {
				row[d] = payload[off+1]
				row[d+1] = payload[off+2]
				row[d+2] = payload[off+1]
				d += 3
			}
		}
	}
}

func drawRunMask(row []byte, d int, method RunMethod, n int, payload []byte, off int) {
	switch method {
	case RunBGR, RunColor:
		for k := 0; k < n*3; k++ {
			row[d+k] = 0xFF
		}
	case RunBGRA:
		for i := 0; i < n; i++ {
			a := payload[off+i*4]
			row[d], row[d+1], row[d+2] = a, a, a
			d += 3
		}
	default:
		if method >= RunColorA {
			a := payload[off]
			for i := 0; i < n; i++ {
				row[d], row[d+1], row[d+2] = a, a, a
				d += 3
			}
		}
	}
}

// drawRowRuns is DrawRowPlain / DrawRowSilhouette: walk the row's runs,
// skip pixels before the left clip, draw at most visible pixels.
func drawRowRuns(row []byte, rowData *Row, skip, visible, address int, blend *spriteBlend) {
	if visible <= 0 {
		return
	}
	if blend != nil && blend.kind == blendSilhouette {
		drawRowSilhouette(row, rowData, skip, visible, address, blend)
		return
	}
	cursor := runCursor{data: rowData.Data}
	pos := 0
	endVisible := skip + visible
	for pos < endVisible {
		method, count, dataAt, _, ok := cursor.next()
		if !ok {
			break
		}
		start := max(pos, skip)
		stop := min(pos+count, endVisible)
		if start < stop {
			n := stop - start
			off := dataAt
			switch method {
			case RunBGR:
				off += (start - pos) * 3
			case RunBGRA:
				off += (start - pos) * 4
			}
			drawRun(row, (start-skip)*3, method, n, rowData.Data, off, address+(start-skip)*3, blend)
		}
		pos += count
	}
}

// drawRowSilhouette is the 0x60000000 mode: the tint colour shows through the
// sprite's shape. Opaque BGR runs are collected and painted at the point the
// next ABGR run starts, as the executable's pending counter does.
func drawRowSilhouette(row []byte, rowData *Row, skip, visible, address int, b *spriteBlend) {
	cursor := runCursor{data: rowData.Data}
	pos := 0
	endVisible := skip + visible
	pending := 0
	pendingD := 0
	paintPending := func(n, d, addr int) {
		for i := 0; i < n; i++ {
			for k := 0; k < 3; k++ {
				row[d+k] = byte(int(b.t2[row[d+k]]) + b.tintPart[k])
			}
			d += 3
		}
	}
	for pos < endVisible {
		method, count, dataAt, _, ok := cursor.next()
		if !ok {
			break
		}
		start := max(pos, skip)
		stop := min(pos+count, endVisible)
		if start >= stop {
			pos += count
			continue
		}
		n := stop - start
		d := (start - skip) * 3
		switch {
		case method < RunBGR:
			if pending > 0 {
				paintPending(pending, pendingD, address+pendingD)
				pending = 0
			}
		case method < RunBGRA:
			if pending == 0 {
				pendingD = d
			}
			pending += n
		default:
			if pending > 0 {
				paintPending(pending, pendingD, address+pendingD)
				pending = 0
			}
			paintTint(row, d, method, n, rowData.Data, dataAt, b)
		}
		pos += count
	}
	if pending > 0 {
		paintPending(pending, pendingD, address+pendingD)
	}
}

// paintTint applies the silhouette tint to one ABGR run.
func paintTint(row []byte, d int, method RunMethod, n int, data []byte, off int, b *spriteBlend) {
	if method >= RunColorA {
		weight := int(b.t1[data[off]])
		for i := 0; i < n; i++ {
			for k := 0; k < 3; k++ {
				row[d+k] = byte(int(row[d+k]) + ((b.tint[k]-int(row[d+k]))*weight >> 8))
			}
			d += 3
		}
		return
	}
	for i := 0; i < n; i++ {
		s := off + i*4
		weight := int(b.t1[data[s]])
		for k := 0; k < 3; k++ {
			row[d+k] = byte(int(row[d+k]) + ((b.tint[k]-int(row[d+k]))*weight >> 8))
		}
		d += 3
	}
}

// inverseAlpha holds 2^24/a, the division Over does once per alpha.
var inverseAlpha [256]uint32

func init() {
	for a := uint32(1); a < 256; a++ {
		inverseAlpha[a] = 0x1000000 / a
	}
}

// overABGR is ScnVm::VectorRows::Over for the layer pictures, whose pixels
// have the alpha byte first (A,B,G,R).
func overABGR(dst, source uint32) uint32 {
	sa := source & 0xFF
	if sa == 0 {
		return dst
	}
	da := dst & 0xFF
	if sa == 0xFF || da == 0 {
		return source
	}
	a := ((0xFE01 - (0xFF-sa)*(0xFF-da)) * 0x10203) >> 24
	if a == 0 {
		return dst & 0xFFFFFF00
	}
	inverse := inverseAlpha[a]
	result := a
	for k := uint32(8); k <= 24; k += 8 {
		s := (source >> k) & 0xFF
		d := (dst >> k) & 0xFF
		sum := s*sa*0xFF + (0xFF-sa)*da*d
		result |= uint32(uint64(sum)*uint64(inverse)>>32) << k
	}
	return result
}

// overBGRA is the same blend for the BGRA surface convention (alpha last).
func overBGRA(dst, source uint32) uint32 {
	sa := (source >> 24) & 0xFF
	if sa == 0 {
		return dst
	}
	da := (dst >> 24) & 0xFF
	if sa == 0xFF || da == 0 {
		return source
	}
	a := ((0xFE01 - (0xFF-sa)*(0xFF-da)) * 0x10203) >> 24
	if a == 0 {
		return dst & 0x00FFFFFF
	}
	inverse := inverseAlpha[a]
	result := a << 24
	for k := uint32(0); k <= 16; k += 8 {
		s := (source >> k) & 0xFF
		d := (dst >> k) & 0xFF
		sum := s*sa*0xFF + (0xFF-sa)*da*d
		result |= uint32(uint64(sum)*uint64(inverse)>>32) << k
	}
	return result
}

// overPixelsABGR applies overABGR to n consecutive pixels.
func overPixelsABGR(dst, src []byte, n int) {
	for i := 0; i < n; i++ {
		o := i * 4
		d := binaryLE32(dst[o:])
		s := binaryLE32(src[o:])
		putLE32(dst[o:], overABGR(d, s))
	}
}

func binaryLE32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
func putLE32(b []byte, v uint32) { binary.LittleEndian.PutUint32(b, v) }

// OverABGR is the layer-picture over blend (alpha-first pixels).
func OverABGR(dst, source uint32) uint32 { return overABGR(dst, source) }

// OverBGRA is the same blend for a BGRA surface (alpha last).
func OverBGRA(dst, source uint32) uint32 { return overBGRA(dst, source) }

// OverPixelsABGR applies the over blend to n alpha-first pixels.
func OverPixelsABGR(dst, src []byte, n int) { overPixelsABGR(dst, src, n) }
