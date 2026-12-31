// 本文件对应 Rust cmvs-core/src/format/jbp1.rs：JBP1（PB3B type 2/3）图像解码，
// 含反量化+整数 IDCT、YCbCr 4:2:0 转 RGBA 与 MCU 渲染。熵解码底层在 jbpd.go；
// PB3/PB2 外层的 alpha 平面在 pb3.go/pb2.go 叠加。SIMD 与多线程仅为加速，
// 语义与这里的标量路径相同。
package format

import "fmt"

// FLAGS：仅此游戏的 4:2:0 + 显式量化表模式（bit27 量化，bits28-29=1 子采样）。
// 对应 Rust jbp1.rs:30。
const cmvsJbp1Flags = 0x58c00002

// ac_col_mask[pos]：ORDER[pos]>=8 时该列曾有 AC 系数（列级跳过依据）。
// 对应 Rust jbp1.rs:18-27 AC_COL_MASK。
var cmvsJbp1AcColMask = func() [64]uint8 {
	var out [64]uint8
	for i := 0; i < 64; i++ {
		at := cmvsOrder[i]
		if at >= 8 {
			out[i] = uint8(1) << uint(at&7)
		}
	}
	return out
}()

// scale=(c*v)>>16，32 位回绕乘法+算术右移（与原版整数 IDCT 一致，Rust jbp1.rs:48-60）。
func cmvsScale(c, v int32) int32 { return (c * v) >> 16 }

// cmvsJbp1Odd：奇半部，输入 x1/x3/x5/x7（Rust jbp1.rs:62-84 odd）。
func cmvsJbp1Odd(x1, x3, x5, x7 int32) [4]int32 {
	a := cmvsScale(77062, x5+x1+x7+x3)
	b := a + cmvsScale(-25570, x5+x1)
	c := a + cmvsScale(-128553, x7+x3)
	d := cmvsScale(-167963, x5+x3)
	e := cmvsScale(-58980, x7+x1)
	return [4]int32{
		e + b + cmvsScale(98390, x1),
		d + c + cmvsScale(201373, x3),
		d + b + cmvsScale(134553, x5),
		c + e + cmvsScale(19571, x7),
	}
}

// cmvsJbp1Even：偶半部，输出 [x0+x4 ± t2, x0-x4 ± t6]（Rust jbp1.rs:86-108 even）。
func cmvsJbp1Even(x0, x2, x4, x6 int32) [4]int32 {
	z := cmvsScale(35467, x2+x6)
	t2 := z + cmvsScale(50159, x2)
	t6 := z + cmvsScale(-121094, x6)
	sum := x0 + x4
	diff := x0 - x4
	return [4]int32{sum + t2, diff + t6, diff - t6, sum - t2}
}

// JBP1 IDCT：先列后行；列无 AC 时整列填 (coeff*quant) 截断 i16；行末 >>3；全程不做 level shift。
func cmvsJbp1IDCTScalar(block *[64]int16, quant []byte, acCols uint8) {
	for c := 0; c < 8; c++ {
		if acCols&(1<<uint(c)) == 0 {
			value := int16(int32(block[c]) * int32(quant[c]))
			block[c] = value
			block[8+c] = value
			block[16+c] = value
			block[24+c] = value
			block[32+c] = value
			block[40+c] = value
			block[48+c] = value
			block[56+c] = value
			continue
		}
		x0 := int32(block[c]) * int32(quant[c])
		x1 := int32(block[8+c]) * int32(quant[8+c])
		x2 := int32(block[16+c]) * int32(quant[16+c])
		x3 := int32(block[24+c]) * int32(quant[24+c])
		x4 := int32(block[32+c]) * int32(quant[32+c])
		x5 := int32(block[40+c]) * int32(quant[40+c])
		x6 := int32(block[48+c]) * int32(quant[48+c])
		x7 := int32(block[56+c]) * int32(quant[56+c])
		e := cmvsJbp1Even(x0, x2, x4, x6)
		o := cmvsJbp1Odd(x1, x3, x5, x7)
		block[c] = int16(e[0] + o[0])
		block[8+c] = int16(e[1] + o[1])
		block[16+c] = int16(e[2] + o[2])
		block[24+c] = int16(e[3] + o[3])
		block[32+c] = int16(e[3] - o[3])
		block[40+c] = int16(e[2] - o[2])
		block[48+c] = int16(e[1] - o[1])
		block[56+c] = int16(e[0] - o[0])
	}
	for r := 0; r < 8; r++ {
		base := r * 8
		e := cmvsJbp1Even(int32(block[base]), int32(block[base+2]), int32(block[base+4]), int32(block[base+6]))
		o := cmvsJbp1Odd(int32(block[base+1]), int32(block[base+3]), int32(block[base+5]), int32(block[base+7]))
		block[base] = int16((e[0] + o[0]) >> 3)
		block[base+1] = int16((e[1] + o[1]) >> 3)
		block[base+2] = int16((e[2] + o[2]) >> 3)
		block[base+3] = int16((e[3] + o[3]) >> 3)
		block[base+4] = int16((e[3] - o[3]) >> 3)
		block[base+5] = int16((e[2] - o[2]) >> 3)
		block[base+6] = int16((e[1] - o[1]) >> 3)
		block[base+7] = int16((e[0] - o[0]) >> 3)
	}
}

func cmvsJbp1IDCT(block *[64]int16, quant []byte, dcOnly bool, acCols uint8) {
	if dcOnly {
		value := int16(int32(block[0]) * int32(quant[0]))
		filled := int16(int32(value) >> 3)
		for i := range block {
			block[i] = filled
		}
		return
	}
	cmvsJbp1IDCTScalar(block, quant, acCols)
}

// YCbCr 4:2:0 一行 16 像素 -> RGBA 不透明。checkBounds 时报告任一中间值落于原 768 表 [-256,511] 外。
func cmvsYCbCrRowToRGBA(luma *[16]int16, cb, cr *[8]int16, out *[64]byte, checkBounds bool) bool {
	var tbWide, tgWide, trWide [16]int32
	for k := 0; k < 8; k++ {
		tb := cmvsScale(116112, int32(cb[k]))
		tg := -(cmvsScale(46784, int32(cr[k])) + cmvsScale(22544, int32(cb[k])))
		tr := cmvsScale(91888, int32(cr[k]))
		tbWide[k*2], tbWide[k*2+1] = tb, tb
		tgWide[k*2], tgWide[k*2+1] = tg, tg
		trWide[k*2], trWide[k*2+1] = tr, tr
	}
	outside := false
	for x := 0; x < 16; x++ {
		l := int32(luma[x]) + 128
		r := l + trWide[x]
		g := l + tgWide[x]
		b := l + tbWide[x]
		if checkBounds {
			if uint32(r+256) >= 768 || uint32(g+256) >= 768 || uint32(b+256) >= 768 {
				outside = true
			}
		}
		out[x*4] = byte(clampI32(r, 0, 255))
		out[x*4+1] = byte(clampI32(g, 0, 255))
		out[x*4+2] = byte(clampI32(b, 0, 255))
		out[x*4+3] = 255
	}
	return outside
}

func clampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cmvsJbp1DecodeACBlock(ac *cmvsBits, acTable *cmvsAcTable, block *[64]int16) (bool, uint8, error) {
	dcOnly := true
	var acCols uint8
	pos := 1
	for pos < 64 {
		ac.ensure(32)
		entry := acTable.entry(ac.peek())
		switch entry & 0xc0 {
		case cmvsAcTagCoeff:
			ac.consume(uint32(entry & 0x3f))
			at := cmvsOrder[pos]
			block[at] = int16(entry >> 16)
			dcOnly = false
			acCols |= cmvsJbp1AcColMask[pos]
			pos++
		case cmvsAcTagRun:
			ac.consume(uint32(entry & 0x3f))
			pos += int(entry >> 16)
			if pos > 64 {
				if err := ac.check(); err != nil {
					return false, 0, err
				}
				return false, 0, fmt.Errorf("JBP1 零游程超出块")
			}
		case cmvsAcTagEob:
			ac.consume(uint32(entry & 0x3f))
			return dcOnly, acCols, nil
		default:
			slow := acTable.decodeSlow(ac, entry)
			switch slow.kind {
			case cmvsAcSlowEob:
				return dcOnly, acCols, nil
			case cmvsAcSlowRunOutOfRange:
				if err := ac.check(); err != nil {
					return false, 0, err
				}
				return false, 0, fmt.Errorf("JBP1 零游程选择子越界")
			case cmvsAcSlowRun:
				pos += slow.run
				if pos > 64 {
					if err := ac.check(); err != nil {
						return false, 0, err
					}
					return false, 0, fmt.Errorf("JBP1 零游程超出块")
				}
			case cmvsAcSlowCoeff:
				at := cmvsOrder[pos]
				block[at] = slow.coeff
				if slow.coeff != 0 {
					dcOnly = false
					acCols |= cmvsJbp1AcColMask[pos]
				}
				pos++
			}
		}
	}
	return dcOnly, acCols, nil
}

// cmvsJbp1Row：取 MCU 中第 y 行的亮度/色度样本（4:2:0，色度每两行重复）。
func cmvsJbp1Row(luma *[16]int16, cb, cr *[8]int16, samples *[6][64]int16, y int) {
	lumaRow := (y & 7) * 8
	lumaTop := (y >> 3) * 2
	copy(luma[:8], samples[lumaTop][lumaRow:lumaRow+8])
	copy(luma[8:], samples[lumaTop+1][lumaRow:lumaRow+8])
	chromaRow := (y >> 1) * 8
	copy(cb[:], samples[4][chromaRow:chromaRow+8])
	copy(cr[:], samples[5][chromaRow:chromaRow+8])
}

// 渲染一个 16x16 MCU（含边缘裁剪与填充像素钳制校验，与 Rust 标量路径等价）。
func cmvsRenderJbp1MCU(samples *[6][64]int16, mx, my, storedW, storedH int, rgba []byte) error {
	cols := storedW - mx*16
	if cols > 16 {
		cols = 16
	}
	y0 := my * 16
	if cols == 16 && y0+16 <= storedH {
		// 内部 MCU：整宽 16 行直写（对应 Rust jbp1.rs:959-988 快速分支）。
		rowAt := (y0*storedW + mx*16) * 4
		rowStride := storedW * 4
		for y := 0; y < 16; y++ {
			var luma [16]int16
			var cb, cr [8]int16
			cmvsJbp1Row(&luma, &cb, &cr, samples, y)
			var out [64]byte
			if cmvsYCbCrRowToRGBA(&luma, &cb, &cr, &out, true) {
				return fmt.Errorf("JBP1 样本超出原钳制表")
			}
			copy(rgba[rowAt:rowAt+64], out[:])
			rowAt += rowStride
		}
		return nil
	}
	for y := 0; y < 16; y++ {
		// 0x1400e47b0 查表以 luma+384+色度项为下标：0..256 得 0，256..512 减 256，
		// 512..768 得 255。越界时原版会读到相邻数据，因此直接拒绝（Rust jbp1.rs:990-1017）。
		var luma [16]int16
		var cb, cr [8]int16
		cmvsJbp1Row(&luma, &cb, &cr, samples, y)
		var out [64]byte
		if cmvsYCbCrRowToRGBA(&luma, &cb, &cr, &out, true) {
			return fmt.Errorf("JBP1 样本超出原钳制表")
		}
		absY := y0 + y
		if absY >= storedH {
			continue
		}
		at := (absY*storedW + mx*16) * 4
		copy(rgba[at:at+cols*4], out[:cols*4])
	}
	return nil
}

func decodeJBP1Internal(data []byte) (*Image, error) {
	if len(data) > cmvsJbpMaxPayload || len(data) < 4 || string(data[:4]) != "JBP1" {
		return nil, fmt.Errorf("JBP1 流不合规")
	}
	flags, err := cmvsWordAt(data, 8)
	if err != nil {
		return nil, err
	}
	if flags != cmvsJbp1Flags {
		return nil, fmt.Errorf("JBP1 flags 不支持")
	}
	dims, err := cmvsWordAt(data, 16)
	if err != nil {
		return nil, err
	}
	width, height := int(dims&0xffff), int(dims>>16)
	paddedW := cmvsCeilDiv(width, 16) * 16
	paddedH := cmvsCeilDiv(height, 16) * 16
	bitDepth, err := cmvsWordAt(data, 20)
	if err != nil {
		return nil, err
	}
	if width == 0 || height == 0 || paddedW*paddedH > cmvsJbpMaxPayload/4 || bitDepth != 24 {
		return nil, fmt.Errorf("JBP1 尺寸/位深不支持")
	}
	// Go 侧额外的单边上限（Rust 只按总字节数限制），只拒绝不可能的极端宽高比。
	if err := cmvsCheckSize(width, height); err != nil {
		return nil, err
	}
	tableV, err := cmvsWordAt(data, 4)
	if err != nil {
		return nil, err
	}
	table := int(tableV)
	if table < 36 || table > len(data)-272 {
		return nil, fmt.Errorf("JBP1 表偏移越界")
	}
	head := data[table : table+272]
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
	quantLuma := head[144:208]
	quantChroma := head[208:272]
	start := table + 272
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
		return nil, fmt.Errorf("JBP1 流越界")
	}
	dc := cmvsNewBits(data[start:split])
	ac := cmvsNewBits(data[split:end])
	columns, rows := paddedW/16, paddedH/16
	// 全部 DC 差分先行并全图累积（i16 回绕，保持 16 位）。
	values := make([]int16, columns*rows*6)
	var prev int16
	for i := range values {
		prev += dcTable.decode(dc)
		values[i] = prev
	}
	if err := dc.check(); err != nil {
		return nil, err
	}
	rgba := make([]byte, width*height*4)
	dcIndex := 0
	for my := 0; my < rows; my++ {
		for mx := 0; mx < columns; mx++ {
			var samples [6][64]int16
			for n := 0; n < 6; n++ {
				samples[n][0] = values[dcIndex]
				dcIndex++
				dcOnly, acCols, err := cmvsJbp1DecodeACBlock(ac, &acTable, &samples[n])
				if err != nil {
					return nil, err
				}
				q := quantLuma
				if n >= 4 {
					q = quantChroma
				}
				cmvsJbp1IDCT(&samples[n], q, dcOnly, acCols)
			}
			if err := ac.check(); err != nil {
				return nil, err
			}
			if err := cmvsRenderJbp1MCU(&samples, mx, my, width, height, rgba); err != nil {
				return nil, err
			}
		}
	}
	return &Image{W: width, H: height, RGBA: rgba}, nil
}

// DecodeJBP1 解独立 JBP1 流为不透明 RGBA（alpha=255；外层 PB alpha 另行叠加）。
func DecodeJBP1(data []byte) (*Image, error) {
	return decodeJBP1Internal(data)
}
