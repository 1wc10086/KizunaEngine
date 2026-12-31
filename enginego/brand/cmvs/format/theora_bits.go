// Theora 3.2 的头、熵编码和量化矩阵，对应 cmvs-video/src/theora/{bits,headers}.rs。
package format

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

// 位流为最高位优先。错误保持至当前解析结束，所有长度和索引在使用前验证。
type theoraBits struct {
	data []byte
	pos  int
	err  error
}

func (b *theoraBits) read(n int) uint32 {
	if b.err != nil {
		return 0
	}
	if n < 0 || n > 32 || n > len(b.data)*8-b.pos {
		b.err = fmt.Errorf("truncated Theora bitstream")
		return 0
	}
	var v uint32
	for n > 0 {
		offset := b.pos & 7
		count := min(n, 8-offset)
		v = v<<count | uint32(b.data[b.pos/8]>>uint(8-offset-count))&((1<<count)-1)
		b.pos += count
		n -= count
	}
	return v
}
func (b *theoraBits) unary(limit int) int {
	for i := 0; i < limit; i++ {
		if b.read(1) == 0 {
			return i
		}
	}
	return limit
}

type theoraTree struct {
	root     int
	branches [][2]int
}

func parseTheoraTree(b *theoraBits) (theoraTree, error) {
	var t theoraTree
	leaves := 0
	var node func(int) (int, error)
	node = func(depth int) (int, error) {
		if depth > 32 {
			return 0, fmt.Errorf("Theora Huffman code exceeds 32 bits")
		}
		if b.read(1) != 0 {
			leaves++
			if leaves > 32 {
				return 0, fmt.Errorf("too many Theora Huffman leaves")
			}
			return -1 - int(b.read(5)), b.err
		}
		if b.err != nil {
			return 0, b.err
		}
		if len(t.branches) >= 31 {
			return 0, fmt.Errorf("too many Theora Huffman branches")
		}
		index := len(t.branches)
		t.branches = append(t.branches, [2]int{})
		left, err := node(depth + 1)
		if err != nil {
			return 0, err
		}
		right, err := node(depth + 1)
		if err != nil {
			return 0, err
		}
		t.branches[index] = [2]int{left, right}
		return index, nil
	}
	root, err := node(0)
	t.root = root
	return t, err
}
func (t *theoraTree) token(b *theoraBits) int {
	node := t.root
	for node >= 0 && b.err == nil {
		node = t.branches[node][b.read(1)]
	}
	if b.err != nil {
		return 0
	}
	return -1 - node
}

type theoraIdent struct {
	width, height, picw, pich, picx, picy int
	frn, frd                              uint32
}

func theoraBody(packet []byte, kind byte) ([]byte, error) {
	if len(packet) < 7 || packet[0] != kind || string(packet[1:7]) != "theora" {
		return nil, fmt.Errorf("invalid Theora header signature")
	}
	return packet[7:], nil
}
func parseTheoraIdent(packet []byte) (theoraIdent, error) {
	var id theoraIdent
	body, err := theoraBody(packet, 0x80)
	if err != nil {
		return id, err
	}
	b := theoraBits{data: body}
	if b.read(8) != 3 || b.read(8) != 2 {
		return id, fmt.Errorf("unsupported Theora version (expected 3.2)")
	}
	b.read(8)
	id.width, id.height = int(b.read(16))*16, int(b.read(16))*16
	id.picw, id.pich = int(b.read(24)), int(b.read(24))
	id.picx, id.picy = int(b.read(8)), int(b.read(8))
	id.frn, id.frd = b.read(32), b.read(32)
	b.read(24)
	b.read(24)
	b.read(8)
	b.read(24)
	b.read(11)
	if b.read(2) != 0 || b.read(3) != 0 {
		return id, fmt.Errorf("Theora requires YUV420 and zero reserved bits")
	}
	if b.err != nil {
		return id, b.err
	}
	if id.width == 0 || id.height == 0 || id.frn == 0 || id.frd == 0 || id.picw == 0 || id.pich == 0 || id.picw+id.picx > id.width || id.pich+id.picy > id.height || uint64(id.width)*uint64(id.height)*4 > movieMaxPayload {
		return id, fmt.Errorf("invalid or oversized Theora geometry/rate")
	}
	return id, nil
}
func parseTheoraComments(packet []byte) error {
	rest, err := theoraBody(packet, 0x81)
	if err != nil {
		return err
	}
	word := func() (int, error) {
		if len(rest) < 4 {
			return 0, fmt.Errorf("truncated Theora comment")
		}
		n := binary.LittleEndian.Uint32(rest)
		rest = rest[4:]
		if uint64(n) > uint64(len(rest))+4 {
			return 0, fmt.Errorf("oversized Theora comment")
		}
		return int(n), nil
	}
	skip := func() error {
		n, err := word()
		if err != nil {
			return err
		}
		if n > len(rest) {
			return fmt.Errorf("truncated Theora comment string")
		}
		rest = rest[n:]
		return nil
	}
	if err := skip(); err != nil {
		return err
	}
	count, err := word()
	if err != nil {
		return err
	}
	if count > len(rest)/4 {
		return fmt.Errorf("oversized Theora comment count")
	}
	for i := 0; i < count; i++ {
		if err := skip(); err != nil {
			return err
		}
	}
	return nil
}

type theoraSetup struct {
	limits  [64]uint8
	quant   [6][64][64]uint16
	huffman [80]theoraTree
}

func parseTheoraSetup(packet []byte) (*theoraSetup, error) {
	body, err := theoraBody(packet, 0x82)
	if err != nil {
		return nil, err
	}
	b := theoraBits{data: body}
	out := new(theoraSetup)
	n := int(b.read(3))
	for i := range out.limits {
		out.limits[i] = uint8(b.read(n))
	}
	var scales [2][64]uint32
	for i := range scales {
		n = int(b.read(4)) + 1
		for j := range scales[i] {
			scales[i][j] = b.read(n)
		}
	}
	count := int(b.read(9)) + 1
	if count > 384 {
		return nil, fmt.Errorf("too many Theora base matrices")
	}
	base := make([][64]uint32, count)
	for i := range base {
		for j := range base[i] {
			base[i][j] = b.read(8)
		}
	}
	indexBits := bits.Len(uint(count - 1))
	var ranges [6][][2]int
	for table := range ranges {
		if table != 0 && b.read(1) == 0 {
			source := table - 1
			if table >= 3 && b.read(1) != 0 {
				source = table - 3
			}
			ranges[table] = ranges[source]
			continue
		}
		first := int(b.read(indexBits))
		if first >= count {
			return nil, fmt.Errorf("invalid Theora base matrix index")
		}
		row := [][2]int{{0, first}}
		for qi := 0; qi < 63; {
			qi += int(b.read(bits.Len(uint(62-qi)))) + 1
			index := int(b.read(indexBits))
			if qi > 63 || index >= count {
				return nil, fmt.Errorf("invalid Theora quantization range")
			}
			row = append(row, [2]int{qi, index})
		}
		ranges[table] = row
	}
	if b.err != nil {
		return nil, b.err
	}
	for table, row := range ranges {
		pair := 0
		for qi := 0; qi < 64; qi++ {
			for qi > row[pair+1][0] {
				pair++
			}
			lo, a := row[pair][0], row[pair][1]
			hi, z := row[pair+1][0], row[pair+1][1]
			for ci := 0; ci < 64; ci++ {
				v := (2*uint32(hi-qi)*base[a][ci] + 2*uint32(qi-lo)*base[z][ci] + uint32(hi-lo)) / uint32(2*(hi-lo))
				scale, minValue := scales[0][qi], uint32(8)
				if ci == 0 {
					scale, minValue = scales[1][qi], 16
				}
				minValue <<= table / 3
				out.quant[table][qi][ci] = uint16(min(max(v*scale/100*4, minValue), 4096))
			}
		}
	}
	for i := range out.huffman {
		tree, err := parseTheoraTree(&b)
		if err != nil {
			return nil, err
		}
		out.huffman[i] = tree
	}
	return out, b.err
}
