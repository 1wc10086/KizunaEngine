// Theora 帧重建、整数 IDCT、运动补偿、环路滤波（theora/mod.rs、dsp.rs）。
// 按上游标量路径实现，避免依赖处理器专用 SIMD 指令。
package format

import "fmt"

type theoraFrame struct{ planes [3][]byte }
type theoraDecoder struct {
	geometry         *theoraGeometry
	setup            *theoraSetup
	state            *theoraState
	frames           [3]theoraFrame
	previous, golden int
	started, failed  bool
}

func newTheoraDecoder(id theoraIdent, setup *theoraSetup) *theoraDecoder {
	g := newTheoraGeometry(id)
	d := &theoraDecoder{geometry: g, setup: setup, state: newTheoraState(g)}
	for i := range d.frames {
		for p, size := range g.sizes {
			d.frames[i].planes[p] = make([]byte, size[0]*size[1])
		}
	}
	return d
}
func (d *theoraDecoder) decode(packet []byte) error {
	if d.failed {
		return fmt.Errorf("Theora decoder must be reset after a failed packet")
	}
	if len(packet) == 0 {
		if !d.started {
			return fmt.Errorf("first Theora frame is empty")
		}
		return nil
	}
	d.failed = true
	b := theoraBits{data: packet}
	if b.read(1) != 0 {
		return fmt.Errorf("Theora header in data packet")
	}
	intra := b.read(1) == 0
	if !d.started && !intra {
		return fmt.Errorf("first Theora frame must be intra")
	}
	var qis [3]int
	qis[0] = int(b.read(6))
	n := 1
	for n < 3 && b.read(1) != 0 {
		qis[n] = int(b.read(6))
		n++
	}
	if intra && b.read(3) != 0 {
		return fmt.Errorf("nonzero Theora frame reserved bits")
	}
	if b.err != nil {
		return b.err
	}
	if err := d.state.decode(&b, intra, n, d.geometry, d.setup); err != nil {
		return err
	}
	current := 0
	for current == d.previous || current == d.golden {
		current++
	}
	d.reconstruct(current, qis, intra)
	d.filter(current, d.setup.limits[qis[0]])
	d.previous = current
	if intra {
		d.golden = current
	}
	d.started = true
	d.failed = false
	return nil
}

var theoraZigzag = [64]int{0, 1, 8, 16, 9, 2, 3, 10, 17, 24, 32, 25, 18, 11, 4, 5, 12, 19, 26, 33, 40, 48, 41, 34, 27, 20, 13, 6, 7, 14, 21, 28, 35, 42, 49, 56, 57, 50, 43, 36, 29, 22, 15, 23, 30, 37, 44, 51, 58, 59, 52, 45, 38, 31, 39, 46, 53, 60, 61, 54, 47, 55, 62, 63}

func theoraIDCT1D(in [8]int16) [8]int16 {
	var y [8]int32
	for i, v := range in {
		y[i] = int32(v)
	}
	mul := func(c, v int32) int32 { return c * v >> 16 }
	a := mul(46341, int32(int16(y[0]+y[4])))
	b := mul(46341, int32(int16(y[0]-y[4])))
	c := mul(25080, y[2]) - mul(60547, y[6])
	d := mul(60547, y[2]) + mul(25080, y[6])
	e := mul(12785, y[1]) - mul(64277, y[7])
	f := mul(54491, y[5]) - mul(36410, y[3])
	g := mul(36410, y[5]) + mul(54491, y[3])
	h := mul(64277, y[1]) + mul(12785, y[7])
	ef := mul(46341, int32(int16(e-f)))
	hg := mul(46341, int32(int16(h-g)))
	t := [8]int32{a + d, b + c, b - c, a - d, e + f, hg - ef, hg + ef, h + g}
	return [8]int16{int16(t[0] + t[7]), int16(t[1] + t[6]), int16(t[2] + t[5]), int16(t[3] + t[4]), int16(t[3] - t[4]), int16(t[2] - t[5]), int16(t[1] - t[6]), int16(t[0] - t[7])}
}
func theoraIDCT(coeffs *[64]int16, n int) [8][8]int16 {
	var rows [8][8]int16
	side := 8
	if n <= 3 {
		side = 2
	} else if n <= 10 {
		side = 4
	}
	for y := 0; y < side; y++ {
		var row [8]int16
		copy(row[:], coeffs[y*8:y*8+side])
		rows[y] = theoraIDCT1D(row)
	}
	for x := 0; x < 8; x++ {
		var col [8]int16
		for y := 0; y < side; y++ {
			col[y] = rows[y][x]
		}
		col = theoraIDCT1D(col)
		for y := 0; y < 8; y++ {
			rows[y][x] = int16((int32(col[y]) + 8) >> 4)
		}
	}
	return rows
}
func theoraClip(v int) byte { return byte(min(max(v, 0), 255)) }
func (d *theoraDecoder) reconstruct(current int, qis [3]int, intra bool) {
	g, s := d.geometry, d.state
	frame := &d.frames[current]
	previous, golden := &d.frames[d.previous], &d.frames[d.golden]
	if !intra {
		for p := range frame.planes {
			copy(frame.planes[p], previous.planes[p])
		}
	}
	for _, bi := range s.codedBlocks {
		block := g.blocks[bi]
		p := block.plane
		width, height := g.sizes[p][0], g.sizes[p][1]
		x, y := block.x*8, block.y*8
		mode := s.modes[block.mb]
		n := int(s.ncoeffs[bi])
		table := p
		if mode != 1 {
			table += 3
		}
		dcQ := int32(d.setup.quant[table][qis[0]][0])
		coeffs := &s.coeffs[bi]
		var rows [8][8]int16
		if n <= 1 {
			dc := int16((int32(coeffs[0])*dcQ + 15) >> 5)
			for i := range rows {
				for j := range rows[i] {
					rows[i][j] = dc
				}
			}
		} else {
			ac := &d.setup.quant[table][qis[s.qi[bi]]]
			var dqc [64]int16
			dqc[0] = int16(int32(coeffs[0]) * dcQ)
			for zi := 1; zi < n; zi++ {
				ci := theoraZigzag[zi]
				dqc[ci] = int16(int32(coeffs[zi]) * int32(ac[ci]))
			}
			rows = theoraIDCT(&dqc, n)
		}
		if mode == 1 {
			for row := 0; row < 8; row++ {
				for col := 0; col < 8; col++ {
					frame.planes[p][(y+row)*width+x+col] = theoraClip(128 + int(rows[row][col]))
				}
			}
			continue
		}
		source := previous.planes[p]
		if mode == 5 || mode == 6 {
			source = golden.planes[p]
		}
		divisor := 2
		if p != 0 {
			divisor = 4
		}
		mv := s.vectors[bi]
		var first, second [2]int
		for i, v := range mv {
			first[i] = int(v) / divisor
			second[i] = theoraSign(int(v)) * ((theoraAbs(int(v)) + divisor - 1) / divisor)
		}
		for row := 0; row < 8; row++ {
			ry1 := min(max(y+row+first[1], 0), height-1) * width
			ry2 := min(max(y+row+second[1], 0), height-1) * width
			for col := 0; col < 8; col++ {
				rx1 := min(max(x+col+first[0], 0), width-1)
				rx2 := min(max(x+col+second[0], 0), width-1)
				pred := (int(source[ry1+rx1]) + int(source[ry2+rx2])) >> 1
				frame.planes[p][(y+row)*width+x+col] = theoraClip(pred + int(rows[row][col]))
			}
		}
	}
}
func theoraFilter(pixels []byte, start, step, advance int, limit uint8) {
	for i := 0; i < 8; i++ {
		a := start + advance*i
		p0, p1, p2, p3 := int(pixels[a]), int(pixels[a+step]), int(pixels[a+2*step]), int(pixels[a+3*step])
		r := (p0 - 3*p1 + 3*p2 - p3 + 4) >> 3
		delta := theoraSign(r) * min(theoraAbs(r), max(2*int(limit)-theoraAbs(r), 0))
		pixels[a+step] = theoraClip(p1 + delta)
		pixels[a+2*step] = theoraClip(p2 - delta)
	}
}
func (d *theoraDecoder) filter(current int, limit uint8) {
	if limit == 0 {
		return
	}
	g := d.geometry
	for p, size := range g.sizes {
		width, height := size[0], size[1]
		bw, bh := width/8, height/8
		raster := g.raster[p]
		pixels := d.frames[current].planes[p]
		for by := 0; by < bh; by++ {
			y := by * 8
			ri := by * bw
			for bx := 0; bx < bw; bx++ {
				bi := raster[ri+bx]
				if d.state.coded[bi] == 0 {
					continue
				}
				x := bx * 8
				if bx > 0 {
					theoraFilter(pixels, y*width+x-2, 1, width, limit)
				}
				if by > 0 {
					theoraFilter(pixels, (y-2)*width+x, width, 1, limit)
				}
				if bx+1 < bw && d.state.coded[raster[ri+bx+1]] == 0 {
					theoraFilter(pixels, y*width+x+6, 1, width, limit)
				}
				if by+1 < bh && d.state.coded[raster[ri+bx+bw]] == 0 {
					theoraFilter(pixels, (y+6)*width+x, width, 1, limit)
				}
			}
		}
	}
}

// Theora 原生编码面自下往上，MGV 可声明裁剪后的画面或完整填充表面。
func (d *theoraDecoder) rgba(id theoraIdent, width, height int) *Image {
	left, bottom := 0, 0
	if width == id.picw && height == id.pich {
		left, bottom = id.picx, id.picy
	}
	frame := &d.frames[d.previous]
	rgba := make([]byte, width*height*4)
	cw := id.width / 2
	for row := 0; row < height; row++ {
		y := bottom + height - 1 - row
		for col := 0; col < width; col++ {
			x := left + col
			c := y/2*cw + x/2
			cb, cr := int(frame.planes[1][c])-128, int(frame.planes[2][c])-128
			luma := 298*int(frame.planes[0][y*id.width+x]) - 4640
			at := 4 * (row*width + col)
			rgba[at] = theoraClip((luma + 409*cr) >> 8)
			rgba[at+1] = theoraClip((luma - 100*cb - 208*cr) >> 8)
			rgba[at+2] = theoraClip((luma + 516*cb) >> 8)
			rgba[at+3] = 255
		}
	}
	return &Image{W: width, H: height, RGBA: rgba}
}
