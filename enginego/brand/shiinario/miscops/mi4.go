package miscops

// decodeMI4 ports formats/Mi4.cpp (from GARbro's ImageMI4): "MAI4", width
// and height at 8 and 12, then BGR pixels coded as bits (a dword at a time,
// high bit first) and literal bytes. Coding v2 is tried first, v1 when v2
// runs past the data or the picture. It returns the picture as top-down BGR
// rows, or false when the data is not MI4 or neither coding reads it.
func decodeMI4(data []byte) (mi4Bitmap, bool) {
	if len(data) < 16 || data[0] != 'M' || data[1] != 'A' || data[2] != 'I' || data[3] != '4' {
		return mi4Bitmap{}, false
	}
	width := int(uint32(data[8]) | uint32(data[9])<<8 | uint32(data[10])<<16 | uint32(data[11])<<24)
	height := int(uint32(data[12]) | uint32(data[13])<<8 | uint32(data[14])<<16 | uint32(data[15])<<24)
	if width == 0 || height == 0 || width > 16384 || height > 16384 {
		return mi4Bitmap{}, false
	}
	reader := &mi4Reader{data: data, stride: width * 3, out: make([]byte, width*3*height)}
	reader.unpack(true)
	if reader.failed {
		reader.unpack(false)
		if reader.failed {
			return mi4Bitmap{}, false
		}
	}
	return mi4Bitmap{width: width, height: height, bgr: reader.out}, true
}

// mi4Reader is native Reader: a failed read (past the data, or a reference
// above the picture) sets failed instead of throwing.
type mi4Reader struct {
	data     []byte
	pos      int
	stride   int
	out      []byte
	bitCount int
	bits     uint32
	failed   bool
}

func (r *mi4Reader) unpack(second bool) {
	r.pos = 0x10
	r.bitCount = 0
	r.bits = 0
	r.failed = false
	for i := range r.out {
		r.out[i] = 0
	}
	r.loadBits()
	if second {
		r.unpackV2()
	} else {
		r.unpackV1()
	}
}

func (r *mi4Reader) loadBits() {
	for i := 0; i < 4 && r.pos < len(r.data); i++ {
		r.bits = (r.bits >> 8) | uint32(r.data[r.pos])<<24
		r.pos++
		r.bitCount += 8
	}
}

func (r *mi4Reader) bit() uint32 {
	bit := r.bits >> 31
	r.bits <<= 1
	r.bitCount--
	if r.bitCount == 0 {
		r.loadBits()
	}
	return bit
}

func (r *mi4Reader) bitsN(count int) uint32 {
	avail := min(count, r.bitCount)
	var bits uint32
	if avail != 0 {
		bits = r.bits >> (32 - avail)
	}
	if avail >= 32 {
		r.bits = 0
	} else {
		r.bits <<= avail
	}
	r.bitCount -= avail
	count -= avail
	if r.bitCount == 0 {
		r.loadBits()
		if count > 0 {
			bits = bits<<count | r.bits>>(32-count)
			r.bits <<= count
			r.bitCount -= count
		}
	}
	return bits
}

func (r *mi4Reader) byteVal() byte {
	if r.pos >= len(r.data) {
		r.failed = true
		return 0
	}
	value := r.data[r.pos]
	r.pos++
	return value
}

// above is the pixel at dst+offset of the row above.
func (r *mi4Reader) above(dst, offset int) byte {
	at := dst - r.stride + offset
	if at < 0 || at >= len(r.out) {
		r.failed = true
		return 0
	}
	return r.out[at]
}

func (r *mi4Reader) unpackV1() {
	dst := 0
	var b, g, rr byte
	for dst < len(r.out) && !r.failed {
		if r.bit() == 0 {
			if r.bit() != 0 {
				b = r.byteVal()
				g = r.byteVal()
				rr = r.byteVal()
			} else if r.bit() != 0 {
				v := byte(r.bitsN(2))
				if v == 3 {
					b = r.above(dst, 0)
					g = r.above(dst, 1)
					rr = r.above(dst, 2)
				} else {
					b += byte(v - 1)
					g += byte(r.bitsN(2) - 1)
					rr += byte(r.bitsN(2) - 1)
				}
			} else if r.bit() != 0 {
				v := byte(r.bitsN(3))
				if v == 7 {
					b = r.above(dst, 3)
					g = r.above(dst, 4)
					rr = r.above(dst, 5)
				} else {
					b += byte(v - 3)
					g += byte(r.bitsN(3) - 3)
					rr += byte(r.bitsN(3) - 3)
				}
			} else if r.bit() != 0 {
				v := byte(r.bitsN(4))
				if v == 0xF {
					b = r.above(dst, -3)
					g = r.above(dst, -2)
					rr = r.above(dst, -1)
				} else {
					b += byte(v - 7)
					g += byte(r.bitsN(4) - 7)
					rr += byte(r.bitsN(4) - 7)
				}
			} else {
				b += byte(r.bitsN(5) - 15)
				g += byte(r.bitsN(5) - 15)
				rr += byte(r.bitsN(5) - 15)
			}
		}
		r.out[dst] = b
		r.out[dst+1] = g
		r.out[dst+2] = rr
		dst += 3
	}
}

func (r *mi4Reader) unpackV2() {
	dst := 0
	var b, g, rr byte
	for dst < len(r.out) && !r.failed {
		if r.bit() == 0 {
			if r.bit() != 0 {
				// As GARbro: a literal pixel past the data's end leaves
				// the one before.
				if r.pos < len(r.data) {
					b = r.byteVal()
					g = r.byteVal()
					rr = r.byteVal()
				}
			} else if r.bit() != 0 {
				v := byte(r.bitsN(2))
				if v == 3 {
					b = r.above(dst, 0)
					g = r.above(dst, 1)
					rr = r.above(dst, 2)
				} else {
					b += byte(v - 1)
					v = byte(r.bitsN(2))
					if v == 3 {
						if r.bit() != 0 {
							b = r.above(dst, -3)
							g = r.above(dst, -2)
							rr = r.above(dst, -1)
						} else {
							b = r.above(dst, 3)
							g = r.above(dst, 4)
							rr = r.above(dst, 5)
						}
					} else {
						g += byte(v - 1)
						rr += byte(r.bitsN(2) - 1)
					}
				}
			} else if r.bit() != 0 {
				v := byte(r.bitsN(3))
				if v == 7 {
					b = r.above(dst, 0)
					g = r.above(dst, 1)
					rr = r.above(dst, 2)
					b += byte(r.bitsN(3) - 3)
					g += byte(r.bitsN(3) - 3)
					rr += byte(r.bitsN(3) - 3)
				} else {
					b += byte(v - 3)
					g += byte(r.bitsN(3) - 3)
					rr += byte(r.bitsN(3) - 3)
				}
			} else if r.bit() != 0 {
				b += byte(r.bitsN(4) - 7)
				g += byte(r.bitsN(4) - 7)
				rr += byte(r.bitsN(4) - 7)
			} else {
				b += byte(r.bitsN(5) - 15)
				g += byte(r.bitsN(5) - 15)
				rr += byte(r.bitsN(5) - 15)
			}
		}
		r.out[dst] = b
		r.out[dst+1] = g
		r.out[dst+2] = rr
		dst += 3
	}
}
