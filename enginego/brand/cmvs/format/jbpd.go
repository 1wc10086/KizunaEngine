// 本文件对应 Rust cmvs-core/src/format/jbpd.rs：JBP 熵解码共享底层（Bits 位读取、
// Huffman 树与融合 DC/AC 查表、JBPD/JBPE 帧解码、整数 IDCT），以及 CMV9 掩码帧的
// 格式层解码（decode_masked_with 语义）。jbp1.go 复用这里的表与位读取；SIMD
// （SSE2/NEON/AVX2）、多线程 band 调度与 patch/band 流式输出只是同一语义的加速或
// 渲染层切分，不在此移植。
package format

import (
	"fmt"
	"math/bits"
)

// cmvsJbpMaxPayload：Rust cmvs-core/src/lib.rs:111 `MAX_PAYLOAD = 64 * 1024 * 1024`。
// 包级 cmvsMaxPayload（image.go，512MiB）是 Go 侧统一容器上限；JBP1/JBPD 按原版收紧。
const cmvsJbpMaxPayload = 64 << 20

// zigzag 扫描；JBP1 与 JBPD 共用（Rust jbpd::ORDER，jbpd.rs:12-16）。
var cmvsOrder = [64]int{
	0, 1, 8, 16, 9, 2, 3, 10, 17, 24, 32, 25, 18, 11, 4, 5, 12, 19, 26, 33, 40, 48, 41, 34, 27, 20,
	13, 6, 7, 14, 21, 28, 35, 42, 49, 56, 57, 50, 43, 36, 29, 22, 15, 23, 30, 37, 44, 51, 58, 59,
	52, 45, 38, 31, 39, 46, 53, 60, 61, 54, 47, 55, 62, 63,
}

// cmvsJbpdRow 是 0x1400b51c0 的行变换系数表（Rust jbpd.rs:17-38 ROW，值逐一对应）。
var cmvsJbpdRow = [4][32]int32{
	{16384, 21407, 16384, 8867, 16384, -8867, 16384, -21407, 16384, 8867, -16384, -21407, -16384, 21407, 16384, -8867, 22725, 19266, 19266, -4520, 12873, -22725, 4520, -12873, 12873, 4520, -22725, -12873, 4520, 19266, 19266, -22725},
	{22725, 29692, 22725, 12288, 22725, -12299, 22725, -29692, 22725, 12299, -22725, -29692, -22725, 29692, 22725, -12299, 31521, 26722, 26722, -6270, 17855, -31521, 6270, -17855, 17855, 6270, -31521, -17855, 6270, 26722, 26722, -31521},
	{21407, 27969, 21407, 11585, 21407, -11585, 21407, -27969, 21407, 11585, -21407, -27969, -21407, 27969, 21407, -11585, 29692, 25172, 25172, -5906, 16819, -29692, 5906, -16819, 16819, 5906, -29692, -16819, 5906, 25172, 25172, -29692},
	{19266, 25172, 19266, 10426, 19266, -10426, 19266, -25172, 19266, 10426, -19266, -25172, -19266, 25172, 19266, -10426, 26722, 22654, 22654, -5315, 15137, -26722, 5315, -15137, 15137, 5315, -26722, -15137, 5315, 22654, 22654, -26722},
}

// cmvsJbpdRowTable：第 r 行使用的系数表下标（Rust jbpd.rs:52 ROW_TABLE）。
var cmvsJbpdRowTable = [8]int{0, 1, 2, 3, 0, 3, 2, 1}

func cmvsSatI16(x int32) int16 {
	if x > 32767 {
		return 32767
	}
	if x < -32768 {
		return -32768
	}
	return int16(x)
}
func cmvsAddI16(a, b int16) int16 { return cmvsSatI16(int32(a) + int32(b)) }
func cmvsSubI16(a, b int16) int16 { return cmvsSatI16(int32(a) - int32(b)) }
func cmvsMulI16(a, b int16) int16 { return int16((int32(a) * int32(b)) >> 16) }

func cmvsJbpdIDCTRow(x []int16, c *[32]int32) [8]int16 {
	var row [8]int16
	for j := 0; j < 4; j++ {
		e := int32(1024) + int32(x[0])*c[2*j] + int32(x[2])*c[2*j+1] + int32(x[4])*c[8+2*j] + int32(x[6])*c[9+2*j]
		o := int32(x[1])*c[16+2*j] + int32(x[3])*c[17+2*j] + int32(x[5])*c[24+2*j] + int32(x[7])*c[25+2*j]
		row[j] = cmvsSatI16((e + o) >> 11)
		row[7-j] = cmvsSatI16((e - o) >> 11)
	}
	return row
}

func cmvsJbpdIDCTColumn(x [8]int16) [8]int16 {
	a := cmvsSubI16(cmvsMulI16(13036, x[1]), x[7])
	b := cmvsAddI16(cmvsMulI16(x[7], 13036), x[1])
	d := cmvsAddI16(cmvsAddI16(cmvsMulI16(x[5], -21746), x[5]), x[3])
	e := cmvsSubI16(x[5], cmvsAddI16(cmvsMulI16(-21746, x[3]), x[3]))
	f := cmvsAddI16(cmvsAddI16(d, b), 1)
	g := cmvsAddI16(cmvsSubI16(a, e), 1)
	h := cmvsAddI16(a, e)
	i := cmvsSubI16(b, d)
	j := cmvsAddI16(cmvsMulI16(x[6], 27146), x[2])
	k := cmvsSubI16(cmvsMulI16(27146, x[2]), x[6])
	l := cmvsAddI16(x[4], x[0])
	m := cmvsSubI16(l, j)
	ig := cmvsAddI16(i, g)
	n := cmvsAddI16(ig, cmvsMulI16(-19195, ig)) | 1
	igs := cmvsSubI16(i, g)
	p := cmvsAddI16(cmvsMulI16(-19195, igs), igs) | 1
	q := cmvsAddI16(cmvsAddI16(l, j), 32)
	s := cmvsSubI16(x[0], x[4])
	t := cmvsAddI16(cmvsSubI16(s, k), 31)
	u := cmvsAddI16(cmvsAddI16(s, k), 32)
	v := cmvsAddI16(m, 31)
	return [8]int16{
		cmvsAddI16(f, q) >> 6, cmvsAddI16(u, n) >> 6, cmvsAddI16(t, p) >> 6, cmvsAddI16(h, v) >> 6,
		cmvsSubI16(v, h) >> 6, cmvsSubI16(t, p) >> 6, cmvsSubI16(u, n) >> 6, cmvsSubI16(q, f) >> 6,
	}
}

// JBPD IDCT 标量版（与 Rust idct_scalar 一致）：先行后列，rows 位图跳过全零行；dc_only 全块填列 0 结果。
func cmvsJbpdIDCT(block *[64]int16, rows uint8, dcOnly bool) {
	if dcOnly {
		r0 := cmvsSatI16((1024 + int32(block[0])*cmvsJbpdRow[0][0]) >> 11)
		col := cmvsJbpdIDCTColumn([8]int16{r0})
		for r := 0; r < 8; r++ {
			for c := 0; c < 8; c++ {
				block[r*8+c] = col[r]
			}
		}
		return
	}
	for r := 0; r < 8; r++ {
		if rows&(1<<uint(r)) != 0 {
			row := cmvsJbpdIDCTRow(block[r*8:r*8+8], &cmvsJbpdRow[cmvsJbpdRowTable[r]])
			copy(block[r*8:r*8+8], row[:])
		}
	}
	if rows == 1 {
		for c := 0; c < 8; c++ {
			var in [8]int16
			in[0] = block[c]
			out := cmvsJbpdIDCTColumn(in)
			for r := 0; r < 8; r++ {
				block[r*8+c] = out[r]
			}
		}
		return
	}
	for c := 0; c < 8; c++ {
		var in [8]int16
		for r := 0; r < 8; r++ {
			in[r] = block[r*8+c]
		}
		out := cmvsJbpdIDCTColumn(in)
		for r := 0; r < 8; r++ {
			block[r*8+c] = out[r]
		}
	}
}

// Bits：每字节低位先出，64 位缓冲 LSB-first；越界读零并由 check() 在用后报错（与 Rust 一致）。
type cmvsBits struct {
	data   []byte
	next   int
	buffer uint64
	count  uint32
}

func cmvsNewBits(data []byte) *cmvsBits { return &cmvsBits{data: data} }

func (b *cmvsBits) ensure(min uint32) {
	if b.count < min {
		if len(b.data)-b.next >= 8 {
			var word uint64
			for i := 0; i < 8; i++ {
				word |= uint64(b.data[b.next+i]) << uint(8*i)
			}
			b.buffer |= word << b.count
			taken := (64 - b.count) >> 3
			b.next += int(taken)
			b.count += taken << 3
		} else {
			b.refillTail()
		}
	}
}

// refill_tail：尾部逐字节补零，保证至少 57 位有效（截断靠 check 发现）。
func (b *cmvsBits) refillTail() {
	for b.count <= 56 {
		var by byte
		if b.next >= 0 && b.next < len(b.data) {
			by = b.data[b.next]
		}
		b.buffer |= uint64(by) << b.count
		b.next++
		b.count += 8
	}
}
func (b *cmvsBits) peek() uint64 { return b.buffer }
func (b *cmvsBits) consume(n uint32) {
	b.buffer >>= n
	b.count -= n
}
func (b *cmvsBits) check() error {
	consumed := b.next*8 - int(b.count)
	if consumed < 0 {
		consumed = 0
	}
	if consumed > len(b.data)*8 {
		return fmt.Errorf("JBP 位流截断")
	}
	return nil
}
func (b *cmvsBits) runSelectorReady() (int, bool) {
	ones := jbpdTrailingOnes64(b.buffer)
	if ones > 16 {
		ones = 16
	}
	if ones == 16 {
		b.consume(16)
		return 0, false
	}
	b.consume(uint32(ones + 1))
	return ones, true
}

// signed_ready：缓冲低 n 位按 MSB-first 读有符号值（JBP 符号约定：高位 0 为负）。
func (b *cmvsBits) signedReady(n int) int16 {
	if n == 0 {
		return 0
	}
	rev := bits.Reverse16(uint16(b.buffer))
	b.consume(uint32(n))
	v := int32(rev >> uint(16-n))
	negMask := ^(int32(int16(rev)) >> 15)
	return int16(v - (((1 << uint(n)) - 1) & negMask))
}

func cmvsJbpSignedFromLSB(rawLSB uint, width uint) int16 {
	rawMSB := bits.Reverse32(uint32(rawLSB)) >> (32 - width)
	half := uint32(1) << (width - 1)
	if rawMSB < half {
		return int16(int32(rawMSB) - (1 << width) + 1)
	}
	return int16(rawMSB)
}

const cmvsDcBits = 10
const cmvsDcMask = (1 << cmvsDcBits) - 1

type cmvsTree struct{ children [31][2]uint8 }

// Tree::new：16 叶权重反复合并两最小者（平局取低索引），首子在 bit0，权重和须 <2099999999。
func cmvsNewTree(data []byte) (cmvsTree, error) {
	var tree cmvsTree
	var weights [31]uint32
	var active [31]bool
	leafCount := len(data) / 4
	if leafCount > 16 {
		leafCount = 16
	}
	for i := 0; i < leafCount; i++ {
		weights[i] = uint32(data[i*4]) | uint32(data[i*4+1])<<8 | uint32(data[i*4+2])<<16 | uint32(data[i*4+3])<<24
		active[i] = true
	}
	count := leafCount
	for merge := 0; merge < 15; merge++ {
		a, b := -1, -1
		for i := 0; i < count; i++ {
			if !active[i] {
				continue
			}
			w := weights[i]
			if a < 0 || w < weights[a] {
				b, a = a, i
			} else if b < 0 || w < weights[b] {
				b = i
			}
		}
		if a < 0 || b < 0 {
			return tree, fmt.Errorf("JBP Huffman 频率不足")
		}
		sum := uint64(weights[a]) + uint64(weights[b])
		if sum >= 2099999999 {
			return tree, fmt.Errorf("JBP Huffman 频率溢出")
		}
		active[a], active[b] = false, false
		weights[count] = uint32(sum)
		active[count] = true
		tree.children[count] = [2]uint8{uint8(a), uint8(b)}
		count++
	}
	return tree, nil
}

type cmvsDcTable struct {
	children [31][2]uint8
	table    []int32
}

func cmvsNewDcTable(tree cmvsTree) cmvsDcTable {
	t := cmvsDcTable{children: tree.children, table: make([]int32, 1<<cmvsDcBits)}
	var fill func(node, depth, lsb int)
	fill = func(node, depth, lsb int) {
		if node < 16 {
			rem := cmvsDcBits - depth
			symbol := node
			if symbol == 0 {
				entry := int32(depth)
				for suffix := 0; suffix < 1<<uint(rem); suffix++ {
					t.table[lsb|(suffix<<uint(depth))] = entry
				}
			} else if depth+symbol <= cmvsDcBits {
				mask := (1 << uint(symbol)) - 1
				totalBits := int32(depth + symbol)
				for suffix := 0; suffix < 1<<uint(rem); suffix++ {
					diff := cmvsJbpSignedFromLSB(uint(suffix&mask), uint(symbol))
					t.table[lsb|(suffix<<uint(depth))] = (int32(diff) << 16) | totalBits
				}
			} else {
				entry := int32(0x40) | int32(depth) | (int32(node) << 8)
				for suffix := 0; suffix < 1<<uint(rem); suffix++ {
					t.table[lsb|(suffix<<uint(depth))] = entry
				}
			}
		} else if depth == cmvsDcBits {
			t.table[lsb] = int32(0x40) | int32(cmvsDcBits) | (int32(node) << 8)
		} else {
			left, right := tree.children[node][0], tree.children[node][1]
			fill(int(left), depth+1, lsb)
			fill(int(right), depth+1, lsb|(1<<uint(depth)))
		}
	}
	fill(30, 0, 0)
	return t
}

func (t *cmvsDcTable) decode(b *cmvsBits) int16 {
	b.ensure(32)
	entry := t.table[int(b.peek()&cmvsDcMask)]
	if entry&0x40 == 0 {
		b.consume(uint32(entry & 0x3f))
		return int16(entry >> 16)
	}
	b.consume(uint32(entry & 0x3f))
	node := int((entry >> 8) & 0xff)
	for node >= 16 {
		node = int(t.children[node][b.peek()&1])
		b.consume(1)
	}
	return b.signedReady(node)
}

const cmvsAcBits = 11
const cmvsAcMask = (1 << cmvsAcBits) - 1

const (
	cmvsAcTagCoeff int32 = 0x00
	cmvsAcTagRun   int32 = 0x40
	cmvsAcTagEob   int32 = 0x80
	cmvsAcTagSlow  int32 = 0xc0
)

type cmvsAcSlowKind int

const (
	cmvsAcSlowEob cmvsAcSlowKind = iota
	cmvsAcSlowRun
	cmvsAcSlowCoeff
	cmvsAcSlowRunOutOfRange
)

type cmvsAcSlow struct {
	kind  cmvsAcSlowKind
	run   int
	coeff int16
}

type cmvsAcTable struct {
	children [31][2]uint8
	runs     [16]uint8
	table    []int32
}

func cmvsNewAcTable(tree cmvsTree, runs [16]uint8) cmvsAcTable {
	t := cmvsAcTable{children: tree.children, runs: runs, table: make([]int32, 1<<cmvsAcBits)}
	var fill func(node, depth, lsb int)
	fill = func(node, depth, lsb int) {
		if node < 16 {
			rem := cmvsAcBits - depth
			if node == 15 {
				entry := cmvsAcTagEob | int32(depth)
				for suffix := 0; suffix < 1<<uint(rem); suffix++ {
					t.table[lsb|(suffix<<uint(depth))] = entry
				}
			} else if node == 0 {
				slowEntry := cmvsAcTagSlow | int32(depth)
				for suffix := 0; suffix < 1<<uint(rem); suffix++ {
					ones := jbpdTrailingOnes(uint(suffix))
					var entry int32
					if ones < rem {
						advance := int32(runs[ones]) + 1
						totalBits := int32(depth + ones + 1)
						entry = (advance << 16) | cmvsAcTagRun | totalBits
					} else {
						entry = slowEntry
					}
					t.table[lsb|(suffix<<uint(depth))] = entry
				}
			} else {
				symbol := node
				if depth+symbol <= cmvsAcBits {
					mask := (1 << uint(symbol)) - 1
					totalBits := int32(depth + symbol)
					for suffix := 0; suffix < 1<<uint(rem); suffix++ {
						coeff := cmvsJbpSignedFromLSB(uint(suffix&mask), uint(symbol))
						t.table[lsb|(suffix<<uint(depth))] = (int32(coeff) << 16) | cmvsAcTagCoeff | totalBits
					}
				} else {
					entry := cmvsAcTagSlow | int32(depth) | (int32(node) << 8)
					for suffix := 0; suffix < 1<<uint(rem); suffix++ {
						t.table[lsb|(suffix<<uint(depth))] = entry
					}
				}
			}
		} else if depth == cmvsAcBits {
			t.table[lsb] = cmvsAcTagSlow | int32(cmvsAcBits) | (int32(node) << 8)
		} else {
			left, right := tree.children[node][0], tree.children[node][1]
			fill(int(left), depth+1, lsb)
			fill(int(right), depth+1, lsb|(1<<uint(depth)))
		}
	}
	fill(30, 0, 0)
	return t
}

func (t *cmvsAcTable) entry(peek uint64) int32 {
	return t.table[int(peek&cmvsAcMask)]
}

func (t *cmvsAcTable) decodeSlow(b *cmvsBits, entryVal int32) cmvsAcSlow {
	b.consume(uint32(entryVal & 0x3f))
	node := int((entryVal >> 8) & 0xff)
	for node >= 16 {
		node = int(t.children[node][b.peek()&1])
		b.consume(1)
	}
	if node == 15 {
		return cmvsAcSlow{kind: cmvsAcSlowEob}
	}
	if node == 0 {
		if run, ok := b.runSelectorReady(); ok {
			return cmvsAcSlow{kind: cmvsAcSlowRun, run: int(t.runs[run]) + 1}
		}
		return cmvsAcSlow{kind: cmvsAcSlowRunOutOfRange}
	}
	return cmvsAcSlow{kind: cmvsAcSlowCoeff, coeff: b.signedReady(node)}
}

func cmvsWordAt(data []byte, at int) (uint32, error) {
	v, err := cmvsU32At(data, at)
	if err != nil {
		return 0, fmt.Errorf("JBP 头截断")
	}
	return v, nil
}

// JBPD AC：系数在解码时即乘量化表（与 JBP1 不同，JBP1 在 IDCT 内乘）。
func cmvsJbpdDecodeACBlock(ac *cmvsBits, acTable *cmvsAcTable, q []byte, block *[64]int16) (uint8, bool, error) {
	rowMask := uint8(1)
	dcOnly := true
	pos := 1
	for pos < 64 {
		ac.ensure(32)
		entry := acTable.entry(ac.peek())
		switch entry & 0xc0 {
		case cmvsAcTagCoeff:
			ac.consume(uint32(entry & 0x3f))
			at := cmvsOrder[pos]
			coeff := int16(int32(int16(entry>>16)) * int32(q[at]))
			block[at] = coeff
			rowMask |= 1 << uint(at>>3)
			if coeff != 0 {
				dcOnly = false
			}
			pos++
		case cmvsAcTagRun:
			ac.consume(uint32(entry & 0x3f))
			pos += int(entry >> 16)
			if pos > 64 {
				if err := ac.check(); err != nil {
					return 0, false, err
				}
				return 0, false, fmt.Errorf("JBPD 零游程超出块")
			}
		case cmvsAcTagEob:
			ac.consume(uint32(entry & 0x3f))
			return rowMask, dcOnly, nil
		default:
			slow := acTable.decodeSlow(ac, entry)
			switch slow.kind {
			case cmvsAcSlowEob:
				return rowMask, dcOnly, nil
			case cmvsAcSlowRunOutOfRange:
				if err := ac.check(); err != nil {
					return 0, false, err
				}
				return 0, false, fmt.Errorf("JBPD 零游程选择子越界")
			case cmvsAcSlowRun:
				pos += slow.run
				if pos > 64 {
					if err := ac.check(); err != nil {
						return 0, false, err
					}
					return 0, false, fmt.Errorf("JBPD 零游程超出块")
				}
			case cmvsAcSlowCoeff:
				at := cmvsOrder[pos]
				coeff := int16(int32(slow.coeff) * int32(q[at]))
				block[at] = coeff
				rowMask |= 1 << uint(at>>3)
				if coeff != 0 {
					dcOnly = false
				}
				pos++
			}
		}
	}
	return rowMask, dcOnly, nil
}

// alpha_sample：JBPE alpha 样本须在 -128..=383 可验证钳制表内，输出 clamp(v,0,255)。
func cmvsJbpdAlphaSample(v int16) (byte, error) {
	if v >= -128 && v <= 383 {
		if v < 0 {
			return 0, nil
		}
		if v > 255 {
			return 255, nil
		}
		return byte(v), nil
	}
	return 0, fmt.Errorf("JBPE alpha 样本超出钳制表")
}

func cmvsRenderJbpdMCU(samples *[10][64]int16, x0, y0, w, h int, alpha bool, pixels []byte) error {
	bh := h - y0
	if bh > 16 {
		bh = 16
	}
	bw := w - x0
	if bw > 16 {
		bw = 16
	}
	rowAt := (y0*w + x0) * 4
	rowStride := w * 4
	for y := 0; y < bh; y++ {
		lumaTop := (y >> 3) * 2
		lumaOff := (y & 7) * 8
		var luma [16]int16
		copy(luma[:8], samples[lumaTop][lumaOff:lumaOff+8])
		copy(luma[8:], samples[lumaTop+1][lumaOff:lumaOff+8])
		chromaOff := (y >> 1) * 8
		var cb, cr [8]int16
		copy(cb[:], samples[4][chromaOff:chromaOff+8])
		copy(cr[:], samples[5][chromaOff:chromaOff+8])
		var out [64]byte
		cmvsYCbCrRowToRGBA(&luma, &cb, &cr, &out, false)
		if alpha {
			alphaTop := 6 + lumaTop
			for x := 0; x < bw; x++ {
				v, err := cmvsJbpdAlphaSample(samples[alphaTop+(x>>3)][lumaOff+(x&7)])
				if err != nil {
					return err
				}
				out[x*4+3] = v
			}
		}
		copy(pixels[rowAt:rowAt+bw*4], out[:bw*4])
		rowAt += rowStride
	}
	return nil
}

// cmvsJbpdMask：CMV9 外层掩码（Rust MaskedDecode，jbpd.rs:1236-1240）。
// staticBlocks 决定掩码置位的是静态块（true）还是普通帧要画的动态块（false的反义，
// 即普通帧画 clear 位）；base 尺寸仅在提供基础帧时校验。
type cmvsJbpdMask struct {
	mask         []byte
	staticBlocks bool
	baseW, baseH int
	hasBase      bool
}

type cmvsParsedJbpd struct {
	w, h, rows, cols, count, perMCU int
	presentMCUs                     int
	tiles                           []byte
	quant                           []byte
	acTable                         cmvsAcTable
	values                          []int16
	ac                              *cmvsBits
}

func cmvsParseJbpd(data []byte, alpha bool) (*cmvsParsedJbpd, error) {
	return cmvsParseJbpdMasked(data, alpha, nil)
}

func cmvsParseJbpdMasked(data []byte, alpha bool, masked *cmvsJbpdMask) (*cmvsParsedJbpd, error) {
	sig := "JBPD"
	bpp := 24
	headSize := 272
	if alpha {
		sig = "JBPE"
		bpp = 32
		headSize = 336 // JBPE 多第三张 alpha 量化表
	}
	if len(data) > cmvsJbpMaxPayload || len(data) < 4 || string(data[:4]) != sig {
		return nil, fmt.Errorf("JBPD 帧不合规")
	}
	flags, err := cmvsWordAt(data, 8)
	if err != nil {
		return nil, err
	}
	// 仅容忍 bit12 复用掩码位（无掩码的独立帧路径会跳过之），其余须 0x58c00002。
	if flags&^0x1000 != 0x58c00002 {
		return nil, fmt.Errorf("JBPD flags 不支持")
	}
	dims, err := cmvsWordAt(data, 16)
	if err != nil {
		return nil, err
	}
	w, h := int(dims&65535), int(dims>>16)
	bitDepth, err := cmvsWordAt(data, 20)
	if err != nil {
		return nil, err
	}
	if w == 0 || h == 0 || w*h > cmvsJbpMaxPayload/4 || bitDepth != uint32(bpp) {
		return nil, fmt.Errorf("JBPD 尺寸/位深不支持")
	}
	if err := cmvsCheckSize(w, h); err != nil {
		return nil, err
	}
	tableV, err := cmvsWordAt(data, 4)
	if err != nil {
		return nil, err
	}
	// 普通帧的表偏移相对 +4 的头部起点；CMV9 静态基础帧（static_blocks）没有这 4 字节。
	table := int(tableV)
	if masked == nil || !masked.staticBlocks {
		table += 4
	}
	if table < 44 || table > len(data)-headSize {
		return nil, fmt.Errorf("JBPD 表偏移越界")
	}
	head := data[table : table+headSize]
	var runs [16]uint8
	copy(runs[:], head[128:144])
	dcTree, err := cmvsNewTree(head[:64])
	if err != nil {
		return nil, err
	}
	acTree, err := cmvsNewTree(head[64:128])
	if err != nil {
		return nil, err
	}
	dcTable := cmvsNewDcTable(dcTree)
	acTable := cmvsNewAcTable(acTree, runs)
	quant := head[144:headSize]
	mcus := cmvsCeilDiv(w, 16) * cmvsCeilDiv(h, 16)
	perMCU := 6
	if alpha {
		perMCU = 10
	}
	layout := table + headSize
	if alpha {
		dcCount, err := cmvsWordAt(data, layout)
		if err != nil {
			return nil, err
		}
		if int(dcCount) != mcus*perMCU {
			return nil, fmt.Errorf("JBPE DC 计数与 MCU 网格不一致")
		}
		layout += 4
	}
	layoutWord, err := cmvsWordAt(data, layout)
	if err != nil {
		return nil, err
	}
	rows := int(layoutWord & 255)
	cols := int((layoutWord >> 8) & 255)
	count := int(layoutWord >> 16)
	if rows != cmvsCeilDiv(h, 256) || cols != cmvsCeilDiv(w, 256) || count != rows*cols {
		return nil, fmt.Errorf("JBPD tile 网格与尺寸不一致")
	}
	if layout+4+count*2 > len(data) {
		return nil, fmt.Errorf("JBPD tiles 截断")
	}
	tiles := data[layout+4 : layout+4+count*2]
	start := layout + ((4 + count*2 + 3) &^ 3)
	if flags&0x1000 != 0 {
		if masked != nil {
			// CMV9 掩码帧：流内自带 2 字节掩码长度 + 复用掩码正文，先跳过。
			length, err := cmvsU16At(data, start)
			if err != nil {
				return nil, fmt.Errorf("CMV9 复用掩码截断")
			}
			start += 2 + int(length)
		} else {
			// 独立帧：复用掩码按 MCU 网格计字节并 4 对齐跳过。
			start += (cmvsCeilDiv(mcus, 8) + 3) &^ 3
		}
	}
	splitV, err := cmvsWordAt(data, 28)
	if err != nil {
		return nil, err
	}
	endV, err := cmvsWordAt(data, 32)
	if err != nil {
		return nil, err
	}
	split := start + int(splitV)
	end := split + int(endV)
	if split < start || end < split || split > len(data) || end > len(data) {
		return nil, fmt.Errorf("JBPD 流越界")
	}
	dcData := data[start:split]
	acData := data[split:end]
	if masked != nil {
		if len(masked.mask) != cmvsCeilDiv(mcus, 8) ||
			(masked.hasBase && (masked.baseW != w || masked.baseH != h)) {
			return nil, fmt.Errorf("CMV9 基础掩码或尺寸不一致")
		}
	}
	// present：掩码位等于 staticBlocks 极性时该 MCU 才出现；无掩码时全画。
	present := func(index int) bool {
		if masked == nil {
			return true
		}
		set := masked.mask[index/8]&(128>>uint(index%8)) != 0
		return set == masked.staticBlocks
	}
	presentMCUs := mcus
	if masked != nil {
		presentMCUs = 0
		for i := 0; i < mcus; i++ {
			if present(i) {
				presentMCUs++
			}
		}
	}
	blocks := presentMCUs * perMCU
	if masked != nil {
		dcCount, err := cmvsWordAt(data, 36)
		if err != nil {
			return nil, err
		}
		if int(dcCount) != blocks {
			return nil, fmt.Errorf("CMV9 DC 计数与块掩码不一致")
		}
	}
	dc := cmvsNewBits(dcData)
	values := make([]int16, blocks)
	var prev int16
	for i := 0; i < blocks; i++ {
		prev += dcTable.decode(dc)
		values[i] = prev
	}
	if err := dc.check(); err != nil {
		return nil, err
	}
	return &cmvsParsedJbpd{w: w, h: h, rows: rows, cols: cols, count: count, perMCU: perMCU, presentMCUs: presentMCUs, tiles: tiles, quant: quant, acTable: acTable, values: values, ac: cmvsNewBits(acData)}, nil
}

func cmvsDecodeJbpdInner(data []byte, alpha bool) (*Image, error) {
	return cmvsDecodeJbpdMasked(data, alpha, nil, nil)
}

// cmvsDecodeJbpdMasked：对应 Rust decode_inner（jbpd.rs:1384）的标量单线程语义。
// masked 非空时只解码极性匹配的 MCU，base 非空时在其像素上叠加。
func cmvsDecodeJbpdMasked(data []byte, alpha bool, masked *cmvsJbpdMask, base *Image) (*Image, error) {
	parsed, err := cmvsParseJbpdMasked(data, alpha, masked)
	if err != nil {
		return nil, err
	}
	w, h := parsed.w, parsed.h
	var pixels []byte
	if base != nil {
		if base.W != w || base.H != h || len(base.RGBA) < w*h*4 {
			return nil, fmt.Errorf("CMV9 基础帧尺寸不一致")
		}
		pixels = append([]byte(nil), base.RGBA[:w*h*4]...)
	} else {
		pixels = make([]byte, w*h*4)
	}
	dcIndex := 0
	mcuIndex := 0
	for tile := 0; tile < parsed.count; tile++ {
		ty := tile / parsed.cols * 256
		tx := tile % parsed.cols * 256
		nr := int(parsed.tiles[tile*2])
		nc := int(parsed.tiles[tile*2+1])
		wantNr := cmvsCeilDiv(minInt(256, h-ty), 16)
		wantNc := cmvsCeilDiv(minInt(256, w-tx), 16)
		if nr != wantNr || nc != wantNc {
			return nil, fmt.Errorf("JBPD tile 范围与网格不一致")
		}
		for by := 0; by < nr; by++ {
			for bx := 0; bx < nc; bx++ {
				draw := true
				if masked != nil {
					set := masked.mask[mcuIndex/8]&(128>>uint(mcuIndex%8)) != 0
					draw = set == masked.staticBlocks
					mcuIndex++
				}
				if !draw {
					continue
				}
				var samples [10][64]int16
				for n := 0; n < parsed.perMCU; n++ {
					var q []byte
					switch {
					case n < 4:
						q = parsed.quant[0:64]
					case n < 6:
						q = parsed.quant[64:128]
					default:
						q = parsed.quant[128:192]
					}
					samples[n][0] = int16(int32(parsed.values[dcIndex]) * int32(q[0]))
					dcIndex++
					rowMask, dcOnly, err := cmvsJbpdDecodeACBlock(parsed.ac, &parsed.acTable, q, &samples[n])
					if err != nil {
						return nil, err
					}
					cmvsJbpdIDCT(&samples[n], rowMask, dcOnly)
				}
				if err := parsed.ac.check(); err != nil {
					return nil, err
				}
				if err := cmvsRenderJbpdMCU(&samples, tx+bx*16, ty+by*16, w, h, alpha, pixels); err != nil {
					return nil, err
				}
			}
		}
	}
	return &Image{W: w, H: h, RGBA: pixels}, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// DecodeJBPD 解独立 JBPD(JBPD)/带 alpha 的 JBPE 帧为 RGBA 直通。
func DecodeJBPD(data []byte) (*Image, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("JBPD 数据截断")
	}
	switch string(data[:4]) {
	case "JBPD":
		return cmvsDecodeJbpdInner(data, false)
	case "JBPE":
		return cmvsDecodeJbpdInner(data, true)
	}
	return nil, fmt.Errorf("JBPD 魔数不符: %q", string(data[:4]))
}

// jbpdTrailingOnes 等价 Rust u32/u64::trailing_ones：低位连续 1 的个数。
// Go 标准库没有直接对应函数，用"取反后数尾零"实现（全 1 时得到位宽，全 0 时得到 0，
// 与 Rust 一致）。
func jbpdTrailingOnes(x uint) int { return bits.TrailingZeros(uint(^x)) }

func jbpdTrailingOnes64(x uint64) int { return bits.TrailingZeros64(^x) }
