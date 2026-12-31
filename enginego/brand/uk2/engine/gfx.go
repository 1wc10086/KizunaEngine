// UK2.EXE 的图形原语（seg018-seg057）：页控制、调色板、平面缓冲传输、
// 16x16 单元（chip）操作、字形栅格化，以及 PDT34 解码进 VRAM。
//
// 这个文件对应参考实现的 engine/gfx.rs。
package engine

import (
	"kizuna/enginego/brand/uk2/font"
)

// GBUF_HEADER 是平面缓冲的头部字节数。
const GBUF_HEADER = 16

// CELL_BYTES 是一个 16x16 单元（四平面）的字节数。
const CELL_BYTES = 128

// ---- 页 ----

// setPages 是 sub_1F7DA(display, access)。
func (e *Engine) setPages(display, access uint16) {
	e.Vram.Display = int(display & 1)
	e.Vram.Access = int(access & 1)
	e.SetW(DISPLAY_PAGE, display)
	e.SetW(ACCESS_PAGE, access)
	e.Vram.Dirty = true
}

// accessBack 在保留显示页的情况下画到隐藏页。
func (e *Engine) accessBack() {
	display := e.W(DISPLAY_PAGE)
	e.setPages(display, display^1)
}

// accessFront 把访问页切回显示页。
func (e *Engine) accessFront() {
	display := e.W(DISPLAY_PAGE)
	e.setPages(display, display)
}

// ---- 调色板 ----

// applyPalette 是 sub_1F676：把 DS:67C 装进模拟调色板。
func (e *Engine) applyPalette() error {
	if e.W(PALETTE_LOCK) == 1 {
		return nil
	}
	if err := e.WaitVsync(); err != nil {
		return err
	}
	for index := uint16(0); index < 16; index++ {
		word := e.W(PALETTE + index*2)
		g := (word >> 8) & 0xf
		r := (word >> 4) & 0xf
		b := word & 0xf
		e.Vram.Palette[index] = (g << 8) | (r << 4) | b
	}
	e.Vram.Dirty = true
	return nil
}

// selectPaletteBank 是 sub_1F6E8：选择 COLOR.TBL 的调色板组
// （值为 0x1000 的项保持不变）。
func (e *Engine) selectPaletteBank(bank uint16) error {
	if bank < 1 || int32(bank) > int32(e.Sw(PALETTE_BANK_COUNT)) {
		return nil
	}
	for index := uint16(0); index < 16; index++ {
		value := e.W(PALETTE + bank*32 + index*2)
		if value != 0x1000 {
			e.SetW(PALETTE+index*2, value)
		}
	}
	return e.applyPalette()
}

// paletteSteps 是 sub_1FCFD：把 DS:5AC0 的每个颜色逐分量向 DS:5AA0
// 靠近一步，并记录每一级中间调色板。
func (e *Engine) paletteSteps(steps *[16][16]uint16) int {
	const TARGET uint16 = 0x5AA0
	const WORK uint16 = 0x5AC0
	count := 0
	for {
		done := true
		for c := uint16(0); c < 16; c++ {
			if e.W(WORK+c*2) != e.W(TARGET+c*2) {
				done = false
				break
			}
		}
		if done || count >= 15 {
			return count
		}
		count++
		for c := 15; c >= 0; c-- {
			t := e.W(TARGET + uint16(c)*2)
			v := e.W(WORK + uint16(c)*2)
			step := func(cur, want int32) int32 {
				if cur == want {
					return cur
				}
				if cur < want {
					return cur + 1
				}
				return cur - 1
			}
			tg := int32(int16(t&0x0f00) >> 8)
			tr := int32(int16(t&0x00f0) >> 4)
			tb := int32(int16(t & 0x000f))
			g := step(int32(int16(v&0x0f00)>>8), tg) & 0xf
			r := step(int32(int16(v&0x00f0)>>4), tr) & 0xf
			b := step(int32(int16(v&0x000f)), tb) & 0xf
			word := uint16((g << 8) | (r << 4) | b)
			e.SetW(WORK+uint16(c)*2, word)
			steps[count-1][c] = word
		}
	}
}

// fadeToBank 是 sub_1FEFB(wait, bank)：调色板渐变到 COLOR.TBL 的某一组。
func (e *Engine) fadeToBank(wait, bank uint16) error {
	if bank < 1 || int32(bank) > int32(e.Sw(PALETTE_BANK_COUNT)) {
		return nil
	}
	// sub_1FE17
	target := PALETTE_BANKS + (bank-1)*32
	lower, higher := 0, 0
	for c := uint16(0); c < 16; c++ {
		cur := int32(e.Sw(PALETTE + c*2))
		want := int32(e.Sw(target + c*2))
		if cur < want {
			lower++
		}
		if cur > want {
			higher++
		}
	}
	var steps [16][16]uint16
	var start, end, delta int32
	if lower > higher {
		e.Mem.Memcpy(dsPtr(0x5AA0), dsPtr(PALETTE), 32)
		e.Mem.Memcpy(dsPtr(0x5AC0), dsPtr(target), 32)
		n := int32(e.paletteSteps(&steps))
		start = n - 1
		end = -1
		delta = -1
	} else if lower < higher {
		e.Mem.Memcpy(dsPtr(0x5AC0), dsPtr(PALETTE), 32)
		e.Mem.Memcpy(dsPtr(0x5AA0), dsPtr(target), 32)
		n := int32(e.paletteSteps(&steps))
		start = 0
		end = n
		delta = 1
	} else {
		start, end, delta = 0, 0, 0
	}
	for start != end {
		if err := e.WaitTicks(uint32(wait)); err != nil {
			return err
		}
		for c := uint16(0); c < 16; c++ {
			e.SetW(PALETTE+c*2, steps[start][c])
		}
		if err := e.applyPalette(); err != nil {
			return err
		}
		start += delta
	}
	return e.selectPaletteBank(bank)
}

// ---- 平面缓冲（"GBUF"：16 字节头 + 每行四平面） ----

// gbufGet 是 sub_1FA7C：把 page 的闭区间字节列/行矩形读进 buf。
func (e *Engine) gbufGet(x1, y1, x2, y2 int32, page uint16, buf FarPtr) {
	width := int(max(x2-x1+1, 0))
	rows := int(max(y2-y1+1, 0))
	e.Mem.Ww(ptrAdd(buf, 6), uint16(y1))
	e.Mem.Ww(ptrAdd(buf, 4), uint16(x1))
	stride := int(e.Mem.Rw(buf))
	data := GBUF_HEADER
	skip := int64(stride) - int64(width)
	subW := int(e.Mem.Rw(ptrAdd(buf, 8)))
	if subW > 0 {
		subY := int(e.Mem.Rw(ptrAdd(buf, 14)))
		subX := int(e.Mem.Rw(ptrAdd(buf, 12)))
		data += subY*subW + subX
		skip -= int64(subX)
	}
	p := int(page & 1)
	start := int(max(y1, 0))*RowBytes + int(max(x1, 0))
	out := e.Mem.Slice(buf)
	offset := start
	for r := 0; r < rows; r++ {
		for plane := 0; plane < 4; plane++ {
			for x := 0; x < width; x++ {
				var value byte
				if at := offset + x; at >= 0 && at < PlaneBytes {
					value = e.Vram.Pages[p][plane][at]
				}
				if data >= 0 && data < len(out) {
					out[data] = value
				}
				data++
			}
			data = int(int64(data) + skip)
		}
		offset += RowBytes
	}
}

// gbufAllocGet 是 sub_1FBDB：分配缓冲并读入矩形。
func (e *Engine) gbufAllocGet(x1, y1, x2, y2 int32, page uint16) FarPtr {
	width := int(max(x2-x1+1, 0))
	rows := int(max(y2-y1+1, 0))
	buf := e.Mem.Alloc(width*rows*4 + GBUF_HEADER)
	e.Mem.Ww(buf, uint16(width))
	e.Mem.Ww(ptrAdd(buf, 2), uint16(rows))
	e.gbufGet(x1, y1, x2, y2, page, buf)
	return buf
}

// gbufPut 是 sub_1FA2E/sub_1F8F9：把缓冲写到字节列 x、行 y。
func (e *Engine) gbufPut(x, y int32, buf FarPtr, page uint16) {
	if buf == 0 {
		return
	}
	header := e.Mem.ReadBytes(buf, GBUF_HEADER)
	word := func(at int) int {
		return int(uint16(header[at]) | uint16(header[at+1])<<8)
	}
	var width, rows, skip, data int
	if word(8) == 0 {
		width, rows, skip, data = word(0), word(2), 0, GBUF_HEADER
	} else {
		width = word(8)
		rows = word(10)
		skip = word(0) - word(8)
		data = GBUF_HEADER + word(12) + word(14)*word(0)*4
	}
	source := e.Mem.Slice(buf)
	p := int(page & 1)
	offset := int(max(y, 0))*RowBytes + int(max(x, 0))
	for r := 0; r < rows; r++ {
		for plane := 0; plane < 4; plane++ {
			for column := 0; column < width; column++ {
				var value byte
				if at := data + column; at >= 0 && at < len(source) {
					value = source[at]
				}
				if offset+column < PlaneBytes {
					e.Vram.SetPage(p, plane, offset+column, value)
				}
			}
			data += width + skip
		}
		offset += RowBytes
	}
}

// gbufMergeSprite 是 sub_2098E：把访问页（按缓冲自己的位置）并入 buf，
// 颜色 8 视为透明。
func (e *Engine) gbufMergeSprite(buf FarPtr) {
	width := int(e.Mem.Rw(buf))
	rows := int(e.Mem.Rw(ptrAdd(buf, 2)))
	x := int(e.Mem.Rw(ptrAdd(buf, 4)))
	y := int(e.Mem.Rw(ptrAdd(buf, 6)))
	access := e.Vram.Access
	out := e.Mem.Slice(buf)
	data := GBUF_HEADER
	for row := 0; row < rows; row++ {
		line := (y+row)*RowBytes + x
		for column := 0; column < width; column++ {
			at := line + column
			var p [4]byte
			for k := 0; k < 4; k++ {
				if at >= 0 && at < PlaneBytes {
					p[k] = e.Vram.Pages[access][k][at]
				}
			}
			mask := ^(p[0] | p[1] | p[2]) & p[3]
			if mask == 0xff {
				continue
			}
			for k := 0; k < 4; k++ {
				slot := data + k*width + column
				if slot < 0 || slot >= len(out) {
					continue
				}
				if mask == 0 {
					out[slot] = p[k]
				} else if k < 3 {
					out[slot] = (out[slot] & mask) | p[k]
				} else {
					out[slot] = (out[slot] & mask) | (p[k] &^ mask)
				}
			}
		}
		data += width * 4
	}
}

// ---- 16x16 单元 ----

// cellsGrab 是 sub_234AC：从访问页抓取 w 字节列 x h 行的单元，
// 从 index 开始依次存成 128 字节的单元。
func (e *Engine) cellsGrab(x, y, w, h uint16, buf FarPtr, index uint16) {
	cols := w / 2
	cellRows := h / 16
	cell := uint32(index)
	for cy := uint16(0); cy < cellRows; cy++ {
		for cx := uint16(0); cx < cols; cx++ {
			base := (int(y)+int(cy)*16)*RowBytes + int(x) + int(cx)*2
			for slot, plane := range [4]int{3, 0, 1, 2} {
				for row := 0; row < 16; row++ {
					at := base + row*RowBytes
					b0 := e.Vram.Get(plane, at)
					b1 := e.Vram.Get(plane, at+1)
					dst := ptrAdd(buf, int32(cell*128)+int32(row*8+slot*2))
					e.Mem.Wb(dst, b0)
					e.Mem.Wb(ptrAdd(dst, 1), b1)
				}
			}
			cell++
		}
	}
}

// cellsAllocGrab 是 sub_2342D：为一个矩形分配单元缓冲并抓取。
func (e *Engine) cellsAllocGrab(x1, y1, x2, y2 uint16) FarPtr {
	w := x2 - x1 + 1
	h := y2 - y1 + 1
	buf := e.Mem.Alloc(int(w) * int(h) * 4)
	e.cellsGrab(x1, y1, w, h, buf, 0)
	return buf
}

// cellPut 把一个单元放回访问页。mode：1 = sub_23158（保留亮度平面），
// 2 = sub_230C4（所有平面），3 = sub_231DE（清空亮度平面）。
func (e *Engine) cellPut(x, y uint16, buf FarPtr, index, mode uint16) {
	base := int(y)*RowBytes + int(x)
	src := ptrAdd(buf, int32(index)*128)
	for slot, plane := range [4]int{3, 0, 1, 2} {
		if plane == 3 && mode == 1 {
			continue
		}
		for row := 0; row < 16; row++ {
			at := base + row*RowBytes
			var b0, b1 byte
			if plane == 3 && mode == 3 {
				b0, b1 = 0, 0
			} else {
				p := ptrAdd(src, int32(row*8+slot*2))
				b0 = e.Mem.Rb(p)
				b1 = e.Mem.Rb(ptrAdd(p, 1))
			}
			e.Vram.Set(plane, at, b0)
			e.Vram.Set(plane, at+1, b1)
		}
	}
}

// cellCopy 是 sub_233DD：复制一个 128 字节的单元。
func (e *Engine) cellCopy(dst, src FarPtr, index uint16) {
	e.Mem.Memcpy(dst, ptrAdd(src, int32(index)*128), CELL_BYTES)
}

// cellOverlayMask 是 sub_23272：用源亮度平面作保留掩码叠加。
func (e *Engine) cellOverlayMask(dst, src FarPtr, index uint16) {
	s0 := ptrAdd(src, int32(index)*128)
	for row := int32(0); row < 16; row++ {
		s := ptrAdd(s0, row*8)
		d := ptrAdd(dst, row*8)
		mask := e.Mem.Rw(s)
		value := e.Mem.Rw(d) & mask
		e.Mem.Ww(d, value)
		for k := int32(1); k < 4; k++ {
			v := (e.Mem.Rw(ptrAdd(d, k*2)) & mask) | e.Mem.Rw(ptrAdd(s, k*2))
			e.Mem.Ww(ptrAdd(d, k*2), v)
		}
	}
}

// cellOverlayEither 是 sub_232E7：任一亮度平面置位时取源。
func (e *Engine) cellOverlayEither(dst, src FarPtr, index uint16) {
	s0 := ptrAdd(src, int32(index)*128)
	for row := int32(0); row < 16; row++ {
		s := ptrAdd(s0, row*8)
		d := ptrAdd(dst, row*8)
		mask := e.Mem.Rw(s) | e.Mem.Rw(d)
		for k := int32(1); k < 4; k++ {
			v := (e.Mem.Rw(ptrAdd(s, k*2)) & mask) | (e.Mem.Rw(ptrAdd(d, k*2)) &^ mask)
			e.Mem.Ww(ptrAdd(d, k*2), v)
		}
	}
}

// cellOverlayAnd 是 sub_2336E：亮度平面相与，目标亮度置位处把源颜色
// 平面或进去。
func (e *Engine) cellOverlayAnd(dst, src FarPtr, index uint16) {
	s0 := ptrAdd(src, int32(index)*128)
	for row := int32(0); row < 16; row++ {
		s := ptrAdd(s0, row*8)
		d := ptrAdd(dst, row*8)
		keep := e.Mem.Rw(d)
		value := e.Mem.Rw(s) & keep
		e.Mem.Ww(d, value)
		for k := int32(1); k < 4; k++ {
			v := e.Mem.Rw(ptrAdd(d, k*2)) | (e.Mem.Rw(ptrAdd(s, k*2)) & keep)
			e.Mem.Ww(ptrAdd(d, k*2), v)
		}
	}
}

// ---- 整页效果 ----

// copyPage 是 sub_20CA7：把平面从一页复制到另一页。
func (e *Engine) copyPage(src, dst, planes uint16) {
	for plane := 0; plane < 4; plane++ {
		if planes&(uint16(1)<<uint(plane)) != 0 {
			copy(e.Vram.Pages[int(dst)&1][plane][:], e.Vram.Pages[int(src)&1][plane][:])
		}
	}
	// 参考实现经 plane_mut 写显示页时会置 dirty；直接拷平面字节必须补上，
	// 否则 PALETTE_LOCK 等提前返回的路径会让显示页漏掉一帧重绘。
	if int(dst)&1 == e.Vram.Display {
		e.Vram.Dirty = true
	}
}

// dissolve 是 sub_20039：把背页隔行溶解复制到前页。
func (e *Engine) dissolve(width, height, dst, src uint16) error {
	front := int(e.W(DISPLAY_PAGE) & 1)
	back := front ^ 1
	table := uint16(0x7F0)
	for pass := 0; pass < 8; pass++ {
		for odd := 0; odd < 2; odd++ {
			first := int32(int8(e.B(table)))
			table++
			row := first
			for row < int32(height) {
				for plane := 0; plane < 4; plane++ {
					column := odd
					for column < int(width) {
						s := int(src) + int(row)*RowBytes + column
						d := int(dst) + int(row)*RowBytes + column
						value := e.Vram.GetPage(back, plane, s)
						e.Vram.SetPage(front, plane, d, value)
						column += 2
					}
				}
				row += 8
			}
			e.Present()
			if err := e.WaitTicks(2); err != nil {
				return err
			}
		}
	}
	display := e.W(DISPLAY_PAGE)
	e.setPages(display, display)
	return nil
}

// ---- 字形 ----

// drawGlyph 是 sub_21FA5(str, x, y, colour, bold)：在像素位置 x、行 y
// 画一个字符。半角字符返回 1。
func (e *Engine) drawGlyph(text []byte, x, y int32, colour uint16, bold int32) uint16 {
	c := byte(0)
	if len(text) > 0 {
		c = text[0]
	}
	foreign := c == font.ForeignGlyph && len(text) >= 3
	half := !foreign && (c < 0x80 || (c >= 0xa0 && c < 0xc0))
	halfWord := uint16(0)
	if half {
		halfWord = 1
	}
	e.SetW(GLYPH_HALF, halfWord)
	var glyph [32]byte
	if half && e.Mem.D(ANK_FONT) != 0 {
		var index uint16
		if c < 0xa0 {
			index = uint16(c) - 0x20
		} else {
			index = uint16(c) - 0x40
		}
		src := ANK_FONT_DATA + index*16
		for row := uint16(0); row < 16; row++ {
			glyph[row] = e.B(src + row)
		}
	} else if half {
		// ANK ROM 回退（只有在 kana.pdt1 装入之前可达）：前 16 字节保持 0。
	} else if foreign {
		glyph = e.foreignGlyph(text[1], text[2])
	} else {
		trail := byte(0)
		if len(text) > 1 {
			trail = text[1]
		}
		glyph = e.Kanji.SjisGlyph(c, trail)
	}
	e.rasterGlyph(&glyph, x, y, colour, bold)
	return halfWord
}

// rasterGlyph 是 sub_220A6：把 16 行字形移到位置并按光栅操作绘制。
func (e *Engine) rasterGlyph(glyph *[32]byte, x, y int32, colour uint16, bold int32) {
	g := *glyph
	if e.W(GLYPH_HALF) != 0 {
		var half [16]byte
		copy(half[:], g[:16])
		for row := 0; row < 16; row++ {
			g[row*2] = half[row]
			g[row*2+1] = 0
		}
	}
	column := x / 8
	shift := x % 8
	if shift < 0 {
		shift += 8
		column--
	}
	mapped := e.B(GLYPH_COLOUR_MAP + (colour & 0xf))
	for {
		var rows [16][3]byte
		for row := 0; row < 16; row++ {
			w := uint32(g[row*2])<<8 | uint32(g[row*2+1])
			shifted := (w << 8) >> uint32(shift)
			rows[row] = [3]byte{byte(shifted >> 16), byte(shifted >> 8), byte(shifted)}
		}
		op := e.W(GLYPH_OP)
		count := 3
		if op == 2 || op == 4 {
			count = 2
		}
		if op >= 1 && op <= 4 {
			for plane := 0; plane < 4; plane++ {
				set := (mapped>>uint(plane))&1 != 0
				for row := 0; row < 16; row++ {
					line := y + int32(row)
					if line < 0 || line >= 400 {
						continue
					}
					for k := 0; k < count; k++ {
						col := column + int32(k)
						if col < 0 || col >= 80 {
							continue
						}
						at := int(line)*RowBytes + int(col)
						bits := rows[row][k]
						old := e.Vram.Get(plane, at)
						var value byte
						if op == 3 {
							if set {
								value = old
							} else {
								value = old | bits
							}
						} else {
							if set {
								value = old | bits
							} else {
								value = old &^ bits
							}
						}
						e.Vram.Set(plane, at, value)
					}
				}
			}
		}
		if bold <= 0 {
			break
		}
		bold--
		shift++
	}
}

// ---- PDT34 ----

// loadFile 是 sub_2276B：把一个资源整个读进新的堆块。
func (e *Engine) loadFile(name []byte) (FarPtr, error) {
	bytes, err := e.readResource(name)
	if err != nil {
		return 0, err
	}
	return e.Mem.AllocBytes(bytes), nil
}

// pdtDecode 是 sub_22893：把内存里的 PDT 解码到访问页并公布其矩形。
func (e *Engine) pdtDecode(pdt FarPtr) {
	if e.Mem.Rb(pdt) == 0x34 {
		e.pdtDecodeBody(ptrAdd(pdt, 1))
	}
	e.publishPdtRect()
}

// publishPdtRect 从 DS:29F3A 指向的矩形刷新 PDT_* 字。
func (e *Engine) publishPdtRect() {
	rect := e.Mem.D(l(0x29F3A))
	left := e.Mem.Rw(rect)
	top := e.Mem.Rw(ptrAdd(rect, 2))
	right := e.Mem.Rw(ptrAdd(rect, 4))
	bottom := e.Mem.Rw(ptrAdd(rect, 6))
	e.SetW(PDT_LEFT, left)
	e.SetW(PDT_RIGHT, right)
	e.SetW(PDT_TOP, top)
	e.SetW(PDT_BOTTOM, bottom)
}

// pdtDecodeBody 是 sub_226B7 / sub_225BE。
func (e *Engine) pdtDecodeBody(data FarPtr) {
	if e.W(PDT_PALETTE) == 1 {
		e.Mem.Memcpy(dsPtr(PALETTE_BANKS), data, 32)
	}
	marker4 := e.Mem.Rb(ptrAdd(data, 0x20))
	marker3 := e.Mem.Rb(ptrAdd(data, 0x21))
	rect := ptrAdd(data, 0x22)
	e.Mem.SetD(l(0x29F3A), rect)
	left := e.Mem.Rw(rect)
	top := e.Mem.Rw(ptrAdd(rect, 2))
	right := e.Mem.Rw(ptrAdd(rect, 4))
	bottom := e.Mem.Rw(ptrAdd(rect, 6))
	width := byte((right - left + 1) & 0xff)
	pairs := byte((int32(int16(bottom))-int32(int16(top)))/2 + 1)
	start := int(top)*RowBytes + int(left)
	bytes := e.Mem.Slice(ptrAdd(data, 0x2a))
	cursor := 0
	next := func() byte {
		value := byte(0)
		if cursor < len(bytes) {
			value = bytes[cursor]
		}
		cursor++
		return value
	}
	for plane := 0; plane < 4; plane++ {
		for column := 0; column < int(width); column++ {
			at := start + column
			done := uint32(0)
			for done < uint32(pairs) {
				first := next()
				var run, topByte, bottomByte byte
				if first == marker4 {
					run = next()
					topByte = next()
					bottomByte = next()
				} else if first == marker3 {
					run = next()
					topByte = next()
					bottomByte = topByte
				} else {
					run = 1
					topByte = first
					bottomByte = next()
				}
				for run > 0 {
					run--
					e.Vram.Set(plane, at, topByte)
					e.Vram.Set(plane, at+RowBytes, bottomByte)
					at += RowBytes * 2
					done++
				}
			}
		}
	}
}

// pdtShow 是 sub_22952：装入并显示一个 PDT 到访问页。
func (e *Engine) pdtShow(name []byte) error {
	if len(name) == 0 || name[0] == 0 {
		return nil
	}
	buf, err := e.loadFile(name)
	if err != nil {
		return err
	}
	e.pdtDecode(buf)
	e.Mem.Free(buf)
	return nil
}

// pdtRect 是 sub_228D0：只读取 PDT 的矩形。
func (e *Engine) pdtRect(name []byte) error {
	bytes, err := e.readResource(name)
	if err != nil {
		return err
	}
	if len(bytes) > 0 && bytes[0] == 0x34 && len(bytes) >= 0x2b {
		word := func(at int) uint16 {
			return uint16(bytes[at]) | uint16(bytes[at+1])<<8
		}
		e.SetW(PDT_LEFT, word(0x23))
		e.SetW(PDT_RIGHT, word(0x27))
		e.SetW(PDT_TOP, word(0x25))
		e.SetW(PDT_BOTTOM, word(0x29))
	}
	return nil
}

// pdtToCells 是 sub_1EDC4(name, buffer)：在访问页显示 PDT 并把它的矩形
// 切成 16x16 单元（buffer 为空时分配）。
func (e *Engine) pdtToCells(name []byte, buffer FarPtr) (FarPtr, error) {
	if len(name) == 0 || name[0] == 0 {
		return 0, nil
	}
	cursor := e.cursorShow(0)
	if err := e.pdtShow(name); err != nil {
		return 0, err
	}
	left, right, top, bottom := e.W(PDT_LEFT), e.W(PDT_RIGHT), e.W(PDT_TOP), e.W(PDT_BOTTOM)
	if buffer == 0 {
		buffer = e.cellsAllocGrab(left, top, right, bottom)
	} else {
		e.cellsGrab(left, top, right-left+1, bottom-top+1, buffer, 0)
	}
	e.cursorShow(cursor)
	return buffer, nil
}

// cursorShow 是 sub_21A38：显示（1）/隐藏（0）软件光标，返回之前的状态。
func (e *Engine) cursorShow(state uint16) uint16 {
	previous := e.W(CURSOR_SHOWN)
	if e.W(CURSOR_ENABLED) != 0 && state != previous {
		e.SetW(CURSOR_SHOWN, state)
		e.SetW(CURSOR_SHOWN2, state)
		e.Vram.Dirty = true
	}
	return previous
}
