package archive

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
)

// The four entry packers ShiinaRio uses. Each starts with an 8-byte header:
//
//	0..3  signature ('YH1', 'YPK', 'YLZ', or "Ylz" in WARC 1.0)
//	4..7  little-endian unpacked size (Ylz16 uses it as the exact output size)
//
// The payload is optionally obfuscated by an XOR schedule before the real
// decompressor runs. Decoders write into a caller-provided, exactly sized
// output buffer: a back reference outside the buffer is ErrCorrupt, never a
// panic or an out-of-bounds slice.

// inflateInto inflates a zlib stream into out, stopping when out is full. A
// truncated input is tolerated exactly as OpenShiina's miniz loop does (the
// bytes produced so far are kept); a malformed header or corrupt decompressor
// state is ErrCorrupt. The return value is the number of bytes written.
func inflateInto(input, out []byte) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	reader, err := zlib.NewReader(bytes.NewReader(input))
	if err != nil {
		return 0, fmt.Errorf("%w: invalid zlib stream", ErrCorrupt)
	}
	defer reader.Close()
	total := 0
	for total < len(out) {
		n, err := reader.Read(out[total:])
		total += n
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return total, fmt.Errorf("%w: invalid zlib data", ErrCorrupt)
		}
	}
	return total, nil
}

// xorTail applies OpenShiina's post-dword XOR schedule to the remaining bytes.
// When shiftKey is true each tail byte consumes one key byte (YLZ); YPK uses the
// same low key byte for every tail byte.
func xorTail(input []byte, start int, key uint32, shiftKey bool) {
	for i := start; i < len(input); i++ {
		input[i] ^= byte(key)
		if shiftKey {
			key >>= 8
		}
	}
}

func unpackYH1(input, output []byte) error {
	if len(input) < 8 {
		return ErrCorrupt
	}
	if input[3] != 0 {
		key := uint32(0x6393528e) ^ uint32(0x4b4d)
		for i := 2; i < len(input)/4; i++ {
			if err := xorLE32(input, 4*i, key); err != nil {
				return err
			}
		}
	}
	return unpackHuffman(input, 8, output, len(input)-8)
}

func unpackYPK(input, output []byte) error {
	if len(input) < 9 {
		return ErrCorrupt
	}
	if input[3] != 0 {
		key := ^uint32(0x4b4d4b4d)
		i := 2
		for ; i < len(input)/4; i++ {
			if err := xorLE32(input, 4*i, key); err != nil {
				return err
			}
		}
		xorTail(input, i*4, key, false)
	}
	if input[8] != 0x78 {
		return fmt.Errorf("%w: YPK zlib signature missing", ErrWrongScheme)
	}
	if _, err := inflateInto(input[8:], output); err != nil {
		return err
	}
	return nil
}

func unpackYLZ(input, output []byte) error {
	if len(input) < 8 {
		return ErrCorrupt
	}
	if input[3] != 0 {
		key := uint32(0x4b4d4b4d)
		i := 2
		for ; i < len(input)/4; i++ {
			if err := xorLE32(input, 4*i, key); err != nil {
				return err
			}
		}
		xorTail(input, i*4, key, true)
	}
	reader := ylzReader{input: input, src: 8, output: output}
	return reader.unpack()
}

// ---------------------------------------------------------------------------
// YH1: bit-oriented Huffman stream with a 12-bit look-up table.

const huffmanTableBits = 12

type huffmanReader struct {
	src       []byte
	dst       []byte
	origin    int
	total     int
	inputPos  int
	remaining int64
	curBits   int
	cache     uint32
	curIndex  uint16
	tree      [2][511]uint16
}

func (h *huffmanReader) treeAt(side, node int) (uint16, error) {
	if node < 0 || node >= 511 {
		return 0, ErrCorrupt
	}
	return h.tree[side][node], nil
}

func (h *huffmanReader) readU32() (uint32, error) {
	if h.remaining >= 4 {
		if err := need(h.src, h.inputPos, 4); err != nil {
			return 0, err
		}
		v := leU32At(h.src, h.inputPos)
		h.inputPos += 4
		h.remaining -= 4
		return v, nil
	}
	if h.remaining > 0 {
		if err := need(h.src, h.inputPos, 1); err != nil {
			return 0, err
		}
		v := uint32(h.src[h.inputPos])
		h.inputPos++
		h.remaining--
		shift := 8
		for h.remaining > 0 {
			if err := need(h.src, h.inputPos, 1); err != nil {
				return 0, err
			}
			v |= uint32(h.src[h.inputPos]) << uint(shift)
			h.inputPos++
			h.remaining--
			shift += 8
		}
		return v, nil
	}
	return 0, ErrCorrupt
}

func (h *huffmanReader) getBits(requested int) (uint32, error) {
	ret := uint32(0)
	if requested > h.curBits {
		requested -= h.curBits
		ret |= (h.cache & maskBits(h.curBits)) << uint(requested)
		v, err := h.readU32()
		if err != nil {
			return 0, err
		}
		h.cache = v
		h.curBits = 32
	}
	h.curBits -= requested
	return ret | (maskBits(requested) & (h.cache >> uint(h.curBits))), nil
}

// createTree reads the pre-order tree. Internal nodes are numbered from 256 up;
// 511 is the C# player's node limit and also keeps recursion shallow.
func (h *huffmanReader) createTree() (uint16, error) {
	bit, err := h.getBits(1)
	if err != nil {
		return 0, err
	}
	if bit != 0 {
		i := h.curIndex
		h.curIndex++
		if i >= 511 {
			return 0, ErrCorrupt
		}
		left, err := h.createTree()
		if err != nil {
			return 0, err
		}
		h.tree[0][i] = left
		right, err := h.createTree()
		if err != nil {
			return 0, err
		}
		h.tree[1][i] = right
		return i, nil
	}
	v, err := h.getBits(8)
	if err != nil {
		return 0, err
	}
	return uint16(v), nil
}

func (h *huffmanReader) buildTable(root uint16) ([]uint32, error) {
	table := make([]uint32, 1<<huffmanTableBits)
	type work struct {
		node, code, length int
	}
	stack := []work{{node: int(root)}}
	for len(stack) > 0 {
		w := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if w.node < 256 || w.length == huffmanTableBits {
			shift := huffmanTableBits - w.length
			if shift < 0 {
				return nil, ErrCorrupt
			}
			start := w.code << uint(shift)
			count := 1 << uint(shift)
			if start < 0 || start+count > len(table) {
				return nil, ErrCorrupt
			}
			item := uint32(w.length<<16 | w.node)
			for j := 0; j < count; j++ {
				table[start+j] = item
			}
			continue
		}
		left, err := h.treeAt(0, w.node)
		if err != nil {
			return nil, err
		}
		right, err := h.treeAt(1, w.node)
		if err != nil {
			return nil, err
		}
		stack = append(stack,
			work{node: int(left), code: w.code << 1, length: w.length + 1},
			work{node: int(right), code: w.code<<1 | 1, length: w.length + 1},
		)
	}
	return table, nil
}

func (h *huffmanReader) unpack() error {
	h.inputPos = h.origin
	h.remaining = int64(h.total)
	h.curBits = 0
	h.cache = 0
	h.curIndex = 256
	root, err := h.createTree()
	if err != nil {
		return err
	}
	if root < 256 {
		for i := range h.dst {
			h.dst[i] = byte(root)
		}
		return nil
	}
	table, err := h.buildTable(root)
	if err != nil {
		return err
	}

	var buffer uint64
	if h.curBits != 0 {
		buffer = uint64(h.cache & maskBits(h.curBits))
	}
	bits := h.curBits
	for i := range h.dst {
		if bits < huffmanTableBits && h.remaining > 0 {
			v, err := h.readU32()
			if err != nil {
				return err
			}
			buffer = buffer<<32 | uint64(v)
			bits += 32
		}
		var peek uint32
		if bits >= huffmanTableBits {
			peek = uint32(buffer >> uint(bits-huffmanTableBits))
		} else {
			peek = uint32(buffer << uint(huffmanTableBits-bits))
		}
		peek &= (1 << huffmanTableBits) - 1
		item := table[peek]
		length := int(item >> 16)
		node := int(item & 0xFFFF)
		if length > bits {
			return ErrCorrupt
		}
		bits -= length
		for node >= 256 {
			if bits == 0 {
				if h.remaining <= 0 {
					return ErrCorrupt
				}
				v, err := h.readU32()
				if err != nil {
					return err
				}
				buffer = uint64(v)
				bits = 32
			}
			bits--
			side := int((buffer >> uint(bits)) & 1)
			child, err := h.treeAt(side, node)
			if err != nil {
				return err
			}
			node = int(child)
		}
		h.dst[i] = byte(node)
	}
	return nil
}

func unpackHuffman(src []byte, origin int, dst []byte, total int) error {
	if total < 0 || origin < 0 || origin > len(src) || total > len(src)-origin {
		return ErrCorrupt
	}
	reader := huffmanReader{src: src, dst: dst, origin: origin, total: total}
	return reader.unpack()
}

// ---------------------------------------------------------------------------
// YLZ: control bits read MSB-first from 32-bit little-endian control words.

type ylzReader struct {
	input  []byte
	src    int
	output []byte
	ctl    uint32
	mask   uint32
}

func (y *ylzReader) take() (byte, error) {
	v, err := at(y.input, y.src)
	if err != nil {
		return 0, err
	}
	y.src++
	return v, nil
}

func (y *ylzReader) getCtlBit() (bool, error) {
	bit := y.ctl&y.mask != 0
	y.mask >>= 1
	if y.mask == 0 {
		v, err := leU32(y.input, y.src)
		if err != nil {
			return false, err
		}
		y.src += 4
		y.ctl = v
		y.mask = 0x80000000
	}
	return bit, nil
}

func (y *ylzReader) getBits(n int) (int, error) {
	v := 0
	for i := 0; i < n; i++ {
		v <<= 1
		bit, err := y.getCtlBit()
		if err != nil {
			return 0, err
		}
		if bit {
			v |= 1
		}
	}
	return v, nil
}

func (y *ylzReader) unpack() error {
	// The first call only loads the first control word; its returned bit is
	// intentionally not consumed.
	if _, err := y.getCtlBit(); err != nil {
		return err
	}
	dst := 0
	for dst < len(y.output) {
		literal, err := y.getCtlBit()
		if err != nil {
			return err
		}
		if literal {
			v, err := y.take()
			if err != nil {
				return err
			}
			y.output[dst] = v
			dst++
			continue
		}

		next, err := y.getCtlBit()
		if err != nil {
			return err
		}
		low, err := y.take()
		if err != nil {
			return err
		}
		offset := int(low) - 0x10000
		ah := 0xff
		count := 0
		if next {
			ctrl, err := y.getCtlBit()
			if err != nil {
				return err
			}
			if ctrl {
				b, err := y.getBits(1)
				if err != nil {
					return err
				}
				ah = ah<<1 | b
			} else {
				ctrl, err = y.getCtlBit()
				if err != nil {
					return err
				}
				if ctrl {
					b, err := y.getBits(1)
					if err != nil {
						return err
					}
					ah = ah<<1 | b
					offset -= 0x200
				} else {
					ctrl, err = y.getCtlBit()
					if err != nil {
						return err
					}
					if ctrl {
						b, err := y.getBits(2)
						if err != nil {
							return err
						}
						ah = ah<<2 | b
						offset -= 0x400
					} else {
						ctrl, err = y.getCtlBit()
						if err != nil {
							return err
						}
						if ctrl {
							b, err := y.getBits(3)
							if err != nil {
								return err
							}
							ah = ah<<3 | b
							offset -= 0x800
						} else {
							b, err := y.getBits(4)
							if err != nil {
								return err
							}
							ah = ah<<4 | b
							offset -= 0x1000
						}
					}
				}
			}

			ctrl, err = y.getCtlBit()
			if err != nil {
				return err
			}
			if ctrl {
				count = 3
			} else {
				ctrl, err = y.getCtlBit()
				if err != nil {
					return err
				}
				if ctrl {
					count = 4
				} else {
					ctrl, err = y.getCtlBit()
					if err != nil {
						return err
					}
					if ctrl {
						b, err := y.getBits(1)
						if err != nil {
							return err
						}
						count = 5 + b
					} else {
						ctrl, err = y.getCtlBit()
						if err != nil {
							return err
						}
						if ctrl {
							b, err := y.getBits(2)
							if err != nil {
								return err
							}
							count = 7 + b
						} else {
							ctrl, err = y.getCtlBit()
							if err != nil {
								return err
							}
							if ctrl {
								b, err := y.getBits(3)
								if err != nil {
									return err
								}
								count = 0x0B + b
							} else {
								v, err := y.take()
								if err != nil {
									return err
								}
								count = 0x13 + int(v)
							}
						}
					}
				}
			}
		} else {
			ctrl, err := y.getCtlBit()
			if err != nil {
				return err
			}
			if ctrl {
				b, err := y.getBits(3)
				if err != nil {
					return err
				}
				ah <<= 3
				ah |= b
				ah = (ah - 1) & 0xFF
				count = 2
			} else if offset&0xFF == 0xFF {
				return nil
			} else {
				count = 2
			}
		}
		offset += (ah & 0xFF) << 8
		if err := copyOverlapped(y.output, dst+offset, dst, count); err != nil {
			return err
		}
		dst += count
	}
	return nil
}

// ---------------------------------------------------------------------------
// WARC 1.0 "Ylz": payload XORed with 0xE6, 16-bit little-endian control words
// consumed LSB-first.

type ylz16Reader struct {
	input    []byte
	src      int
	ctl      int
	bitCount int
}

func (y *ylz16Reader) take() (byte, error) {
	v, err := at(y.input, y.src)
	if err != nil {
		return 0, err
	}
	y.src++
	return v, nil
}

func (y *ylz16Reader) getCtlBit() (int, error) {
	bit := y.ctl & 1
	y.ctl >>= 1
	y.bitCount--
	if y.bitCount <= 0 {
		v, err := leU16(y.input, y.src)
		if err != nil {
			return 0, err
		}
		y.src += 2
		y.ctl = int(v)
		y.bitCount = 16
	}
	return bit, nil
}

func unpackYlz16(input []byte, unpackedSize int) ([]byte, error) {
	if unpackedSize < 0 || unpackedSize > maxEntrySize {
		return nil, ErrCorrupt
	}
	for i := range input {
		input[i] ^= 0xE6
	}
	reader := ylz16Reader{input: input}
	if _, err := reader.getCtlBit(); err != nil {
		return nil, err
	}
	output := make([]byte, unpackedSize)
	dst := 0
	for dst < len(output) {
		bit, err := reader.getCtlBit()
		if err != nil {
			return nil, err
		}
		if bit != 0 {
			v, err := reader.take()
			if err != nil {
				return nil, err
			}
			output[dst] = v
			dst++
			continue
		}

		second, err := reader.getCtlBit()
		if err != nil {
			return nil, err
		}
		var offset, count int
		if second == 0 {
			b1, err := reader.getCtlBit()
			if err != nil {
				return nil, err
			}
			b2, err := reader.getCtlBit()
			if err != nil {
				return nil, err
			}
			count = b1<<1 | b2
			count += 2
			low, err := reader.take()
			if err != nil {
				return nil, err
			}
			offset = int(low) - 0x100
		} else {
			lo, err := reader.take()
			if err != nil {
				return nil, err
			}
			hi, err := reader.take()
			if err != nil {
				return nil, err
			}
			offset = int(lo) + (int(hi&0xF8) << 5) - 0x2000
			count = int(hi & 7)
			if count == 0 {
				v, err := reader.take()
				if err != nil {
					return nil, err
				}
				if v == 0 {
					break
				}
				count = int(v) + 9
			} else {
				count += 2
			}
		}
		if err := copyOverlapped(output, dst+offset, dst, count); err != nil {
			return nil, err
		}
		dst += count
	}
	return output, nil
}
