package format

import (
	"encoding/binary"
	"errors"
)

// unpackBMR 是 ArcLINK.cs 里 BmrDecoder 的移植。
//
// BMR 头 0x14 字节："BMR" + step(u8) + finalSize + key + huffmanSize，
// 之后是 MSB-first 位流：先递归展开一棵 Huffman 树，解出 huffmanSize 个
// 字节，再做 MTF 逆变换、按 key 重排，最后 step!=0 时做按 step 分列的 RLE。
// 每一步的顺序都不能换，原地依赖很重。
func unpackBMR(data []byte) ([]byte, error) {
	if len(data) < 0x14 || string(data[:3]) != "BMR" {
		return nil, errors.New("kaguya: bmr: bad header")
	}
	step := int(data[3])
	finalSize := int(int32(binary.LittleEndian.Uint32(data[4:])))
	key := int(int32(binary.LittleEndian.Uint32(data[8:])))
	huffmanSize := int(int32(binary.LittleEndian.Uint32(data[12:])))
	if finalSize < 0 || huffmanSize < 0 || step < 0 {
		return nil, errors.New("kaguya: bmr: negative size")
	}

	out := make([]byte, huffmanSize)
	bits := &msbBits{data: data[0x14:]}
	h := &bmrHuffman{bits: bits, token: 256}
	root, err := h.createTree()
	if err != nil {
		return nil, err
	}
	for dst := 0; dst < len(out); {
		symbol := root
		for symbol >= 0x100 {
			b := bits.bit()
			if b < 0 {
				return nil, errors.New("kaguya: bmr: unexpected eof")
			}
			symbol = h.tree[b][symbol-0x100]
		}
		out[dst] = byte(symbol)
		dst++
	}
	undoMoveToFront(out)
	out = bmrDecode(out, key)
	if step != 0 {
		return bmrRLE(out, step, finalSize)
	}
	return out, nil
}

// bmrHuffman 的节点用 256 起的编号表示内部节点，叶子直接是 0..255。
type bmrHuffman struct {
	bits  *msbBits
	token uint16
	tree  [2][256]uint16
}

func (h *bmrHuffman) createTree() (uint16, error) {
	b := h.bits.bit()
	if b < 0 {
		return 0, errors.New("kaguya: bmr: unexpected eof")
	}
	if b != 0 {
		v := h.token
		h.token++
		if v-256 >= 256 {
			return 0, errors.New("kaguya: bmr: huffman tree too large")
		}
		left, err := h.createTree()
		if err != nil {
			return 0, err
		}
		right, err := h.createTree()
		if err != nil {
			return 0, err
		}
		h.tree[0][v-256] = left
		h.tree[1][v-256] = right
		return v, nil
	}
	v := h.bits.getBits(8)
	if v < 0 {
		return 0, errors.New("kaguya: bmr: unexpected eof")
	}
	return uint16(v), nil
}

// undoMoveToFront 是标准 MTF 逆变换：字典每次把命中的字节移到最前。
func undoMoveToFront(data []byte) {
	var dict [256]byte
	for i := range dict {
		dict[i] = byte(i)
	}
	for i, v := range data {
		b := dict[v]
		data[i] = b
		for j := int(v); j > 0; j-- {
			dict[j] = dict[j-1]
		}
		dict[0] = b
	}
}

// bmrDecode 按字节频率做稳定排序得到分布表，再从 key 开始沿表跳转还原
// 原始顺序。这是原版的一种廉价置换，必须逐行照搬。
func bmrDecode(input []byte, key int) []byte {
	if len(input) == 0 {
		return nil
	}
	var freq [256]int
	for _, b := range input {
		freq[b]++
	}
	for i := 1; i < 256; i++ {
		freq[i] += freq[i-1]
	}
	distrib := make([]int, len(input))
	for i := len(input) - 1; i >= 0; i-- {
		v := input[i]
		freq[v]--
		distrib[freq[v]] = i
	}
	out := make([]byte, len(input))
	pos := key
	if pos < 0 || pos >= len(distrib) {
		// 损坏的数据；原版会越界崩溃，这里退化为原样返回。
		copy(out, input)
		return out
	}
	for i := range out {
		pos = distrib[pos]
		out[i] = input[pos]
	}
	return out
}

// bmrRLE 按 step 列交错还原：每一列单独做 (byte, count) 游程。
func bmrRLE(input []byte, step, finalSize int) ([]byte, error) {
	out := make([]byte, finalSize)
	src := 0
	next := func() (byte, error) {
		if src >= len(input) {
			return 0, errors.New("kaguya: bmr: rle overrun")
		}
		b := input[src]
		src++
		return b, nil
	}
	for i := 0; i < step && i < len(out); i++ {
		v1, err := next()
		if err != nil {
			return nil, err
		}
		out[i] = v1
		dst := i + step
		for dst < len(out) {
			v2, err := next()
			if err != nil {
				return nil, err
			}
			out[dst] = v2
			dst += step
			if v2 == v1 {
				count, err := next()
				if err != nil {
					return nil, err
				}
				c := int(count)
				if c&0x80 != 0 {
					ext, err := next()
					if err != nil {
						return nil, err
					}
					c = int(ext) + ((c & 0x7F) << 8) + 128
				}
				for c > 0 && dst < len(out) {
					out[dst] = v2
					dst += step
					c--
				}
				if dst < len(out) {
					v2, err = next()
					if err != nil {
						return nil, err
					}
					out[dst] = v2
					dst += step
				}
			}
			v1 = v2
		}
	}
	return out, nil
}
