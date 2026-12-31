// Theora 数据包的块标记、预测模式、运动向量、DCT 系数与 DC 预测（theora/packet.rs）。
package format

import "fmt"

type theoraState struct {
	coded, modes, qi, ncoeffs []uint8
	vectors                   [][2]int16
	coeffs                    [][64]int16
	codedBlocks               []int
	active                    []theoraActive
	partial, full, runs       []uint8
	dirtyQI                   bool
}
type theoraActive struct{ block, pos int }

func newTheoraState(g *theoraGeometry) *theoraState {
	n := len(g.blocks)
	sb := len(g.sbCounts)
	return &theoraState{coded: make([]byte, n), modes: make([]byte, len(g.macroblocks)), qi: make([]byte, n), ncoeffs: make([]byte, n), vectors: make([][2]int16, n), coeffs: make([][64]int16, n), codedBlocks: make([]int, 0, n), active: make([]theoraActive, 0, n), partial: make([]byte, sb), full: make([]byte, sb), runs: make([]byte, max(n, sb))}
}

func theoraRuns(b *theoraBits, out []byte, long bool) error {
	if len(out) == 0 {
		return nil
	}
	value := byte(b.read(1))
	pos := 0
	shortTable := [6][2]int{{1, 1}, {3, 1}, {5, 1}, {7, 2}, {11, 2}, {15, 4}}
	longTable := [7][2]int{{1, 0}, {2, 1}, {4, 1}, {6, 2}, {10, 3}, {18, 4}, {34, 12}}
	for pos < len(out) {
		var spec [2]int
		if long {
			spec = longTable[b.unary(6)]
		} else {
			spec = shortTable[b.unary(5)]
		}
		length := spec[0] + int(b.read(spec[1]))
		if b.err != nil {
			return b.err
		}
		if length > len(out)-pos {
			return fmt.Errorf("Theora run exceeds block count")
		}
		for i := 0; i < length; i++ {
			out[pos+i] = value
		}
		pos += length
		if pos == len(out) {
			break
		}
		if long && length == 4129 {
			value = byte(b.read(1))
		} else {
			value ^= 1
		}
	}
	return b.err
}
func theoraVectorComponent(b *theoraBits, fixed bool) int16 {
	var value int16
	var sign uint32
	if fixed {
		value, sign = int16(b.read(5)), b.read(1)
	} else {
		switch prefix := b.read(3); prefix {
		case 0:
			return 0
		case 1:
			return 1
		case 2:
			return -1
		case 3:
			value, sign = 2, b.read(1)
		case 4:
			value, sign = 3, b.read(1)
		default:
			extra := b.read(int(prefix - 2))
			value, sign = int16(1<<(prefix-3))+int16(extra>>1), extra&1
		}
	}
	if sign != 0 {
		return -value
	}
	return value
}
func theoraVector(b *theoraBits, fixed bool) [2]int16 {
	return [2]int16{theoraVectorComponent(b, fixed), theoraVectorComponent(b, fixed)}
}
func theoraReference(mode byte) int {
	switch mode {
	case 1:
		return 0
	case 5, 6:
		return 2
	default:
		return 1
	}
}
func theoraAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func theoraSign(v int) int {
	if v < 0 {
		return -1
	}
	if v > 0 {
		return 1
	}
	return 0
}

func (s *theoraState) decode(b *theoraBits, intra bool, nqis int, g *theoraGeometry, setup *theoraSetup) error {
	initial := byte(0)
	if intra {
		initial = 1
	}
	for i := range s.coded {
		s.coded[i] = initial
	}
	for i := range s.modes {
		s.modes[i] = initial
	}
	if s.dirtyQI {
		clear(s.qi)
		s.dirtyQI = false
	}
	if !intra {
		if err := theoraRuns(b, s.partial, true); err != nil {
			return err
		}
		n := 0
		for _, p := range s.partial {
			if p == 0 {
				n++
			}
		}
		if err := theoraRuns(b, s.runs[:n], true); err != nil {
			return err
		}
		cursor := 0
		for i, p := range s.partial {
			if p == 0 {
				s.full[i] = s.runs[cursor]
				cursor++
			}
		}
		n = 0
		for i, p := range s.partial {
			if p != 0 {
				n += g.sbCounts[i]
			}
		}
		if err := theoraRuns(b, s.runs[:n], false); err != nil {
			return err
		}
		cursor, offset := 0, 0
		for i, count := range g.sbCounts {
			dst := s.coded[offset : offset+count]
			if s.partial[i] != 0 {
				copy(dst, s.runs[cursor:cursor+count])
				cursor += count
			} else {
				for j := range dst {
					dst[j] = s.full[i]
				}
			}
			offset += count
		}
		if err := s.decodeModes(b, g); err != nil {
			return err
		}
		if err := s.decodeVectors(b, g); err != nil {
			return err
		}
	}
	if nqis > 1 {
		s.dirtyQI = true
		for q := 0; q < nqis-1; q++ {
			n := 0
			for i, c := range s.coded {
				if c != 0 && s.qi[i] == byte(q) {
					n++
				}
			}
			if err := theoraRuns(b, s.runs[:n], true); err != nil {
				return err
			}
			cursor := 0
			for i, c := range s.coded {
				if c != 0 && s.qi[i] == byte(q) {
					s.qi[i] += s.runs[cursor]
					cursor++
				}
			}
		}
	}
	if err := s.decodeCoeffs(b, g, setup); err != nil {
		return err
	}
	s.predictDC(g)
	return nil
}
func (s *theoraState) decodeModes(b *theoraBits, g *theoraGeometry) error {
	alphabets := [6][8]byte{{3, 4, 2, 0, 1, 5, 6, 7}, {3, 4, 0, 2, 1, 5, 6, 7}, {3, 2, 4, 0, 1, 5, 6, 7}, {3, 2, 0, 4, 1, 5, 6, 7}, {0, 3, 4, 2, 1, 5, 6, 7}, {0, 5, 3, 4, 2, 1, 6, 7}}
	scheme := int(b.read(3))
	var alphabet [8]byte
	switch {
	case scheme == 0:
		var used uint8
		for mode := 0; mode < 8; mode++ {
			i := b.read(3)
			if used&(1<<i) != 0 {
				return fmt.Errorf("invalid Theora mode permutation")
			}
			used |= 1 << i
			alphabet[i] = byte(mode)
		}
	case scheme < 7:
		alphabet = alphabets[scheme-1]
	}
	for i, blocks := range g.macroblocks {
		coded := false
		for _, bi := range blocks[:4] {
			coded = coded || s.coded[bi] != 0
		}
		if coded {
			if scheme == 7 {
				s.modes[i] = byte(b.read(3))
			} else {
				s.modes[i] = alphabet[b.unary(7)]
			}
		}
	}
	return b.err
}
func (s *theoraState) decodeVectors(b *theoraBits, g *theoraGeometry) error {
	fixed := b.read(1) != 0
	var last, prior [2]int16
	for i, blocks := range g.macroblocks {
		mode := s.modes[i]
		if mode == 7 {
			var sum [2]int16
			newest := last
			for _, bi := range blocks[:4] {
				if s.coded[bi] != 0 {
					mv := theoraVector(b, fixed)
					s.vectors[bi] = mv
					newest = mv
					sum[0] += mv[0]
					sum[1] += mv[1]
				}
			}
			prior, last = last, newest
			var average [2]int16
			for j, v := range sum {
				average[j] = int16(theoraSign(int(v)) * ((theoraAbs(int(v)) + 2) / 4))
			}
			s.vectors[blocks[4]], s.vectors[blocks[5]] = average, average
			continue
		}
		var mv [2]int16
		switch mode {
		case 2:
			prior = last
			last = theoraVector(b, fixed)
			mv = last
		case 3:
			mv = last
		case 4:
			last, prior = prior, last
			mv = last
		case 6:
			mv = theoraVector(b, fixed)
		}
		for _, bi := range blocks {
			s.vectors[bi] = mv
		}
	}
	return b.err
}

// Table 7.38 的 extra 位数、零游程、游程位数、幅度、幅度位数。
var theoraCoeffSpecs = [25][5]int{{3, 1, 3, 0, 0}, {6, 1, 6, 0, 0}, {0, 0, 0, 1, 0}, {0, 0, 0, -1, 0}, {0, 0, 0, 2, 0}, {0, 0, 0, -2, 0}, {1, 0, 0, 3, 0}, {1, 0, 0, 4, 0}, {1, 0, 0, 5, 0}, {1, 0, 0, 6, 0}, {2, 0, 0, 7, 1}, {3, 0, 0, 9, 2}, {4, 0, 0, 13, 3}, {5, 0, 0, 21, 4}, {6, 0, 0, 37, 5}, {10, 0, 0, 69, 9}, {1, 1, 0, 1, 0}, {1, 2, 0, 1, 0}, {1, 3, 0, 1, 0}, {1, 4, 0, 1, 0}, {1, 5, 0, 1, 0}, {3, 6, 2, 1, 0}, {4, 10, 3, 1, 0}, {2, 1, 0, 2, 1}, {3, 2, 1, 2, 1}}

func theoraCoeff(b *theoraBits, token int) (run int, value int16, eob int) {
	if token < 7 {
		switch {
		case token < 3:
			return 0, 0, token
		case token < 6:
			return 0, 0, (1 << (token - 1)) + int(b.read(token-1)) - 1
		default:
			n := int(b.read(12))
			if n == 0 {
				return 0, 0, -2
			}
			return 0, 0, n - 1
		}
	}
	spec := theoraCoeffSpecs[token-7]
	extra := int(b.read(spec[0]))
	run = spec[1] + (extra & ((1 << spec[2]) - 1))
	value = int16(spec[3] + ((extra >> spec[2]) & ((1 << spec[4]) - 1)))
	if extra&(1<<(spec[2]+spec[4])) != 0 {
		value = -value
	}
	return run, value, -1
}
func (s *theoraState) decodeCoeffs(b *theoraBits, g *theoraGeometry, setup *theoraSetup) error {
	s.active = s.active[:0]
	s.codedBlocks = s.codedBlocks[:0]
	for i, c := range s.coded {
		if c != 0 {
			s.codedBlocks = append(s.codedBlocks, i)
			s.active = append(s.active, theoraActive{block: i})
			clear(s.coeffs[i][:])
			s.ncoeffs[i] = 0
		}
	}
	eobs := 0
	var tables [2]int
	for ti := 0; ti < 64; ti++ {
		if ti <= 1 {
			tables = [2]int{int(b.read(4)), int(b.read(4))}
		}
		if len(s.active) == 0 {
			break
		}
		group := 64
		switch {
		case ti == 0:
			group = 0
		case ti <= 5:
			group = 16
		case ti <= 14:
			group = 32
		case ti <= 27:
			group = 48
		}
		remaining := 0
		activeLen := len(s.active)
		for cursor := 0; cursor < activeLen; cursor++ {
			entry := s.active[cursor]
			if entry.pos != ti {
				s.active[remaining] = entry
				remaining++
				continue
			}
			bi := entry.block
			if eobs != 0 {
				eobs--
				s.ncoeffs[bi] = byte(ti)
				continue
			}
			table := group + tables[0]
			if bi >= g.lumaBlocks {
				table = group + tables[1]
			}
			token := setup.huffman[table].token(b)
			run, value, endRun := theoraCoeff(b, token)
			if b.err != nil {
				return b.err
			}
			if endRun != -1 {
				eobs = endRun
				if endRun == -2 {
					eobs = remaining + activeLen - cursor - 1
				}
				s.ncoeffs[bi] = byte(ti)
				continue
			}
			end := ti + run
			if value != 0 {
				end++
			}
			if end > 64 {
				return fmt.Errorf("Theora coefficient run exceeds block")
			}
			if value != 0 {
				s.coeffs[bi][ti+run] = value
				s.ncoeffs[bi] = byte(end)
			} else if end == 64 {
				s.ncoeffs[bi] = byte(ti)
			}
			if end < 64 {
				entry.pos = end
				s.active[remaining] = entry
				remaining++
			}
		}
		s.active = s.active[:remaining]
	}
	if eobs != 0 || len(s.active) != 0 {
		return fmt.Errorf("unfinished Theora coefficient stream")
	}
	return b.err
}
func (s *theoraState) predictDC(g *theoraGeometry) {
	weights := [16][5]int{{0, 0, 0, 0, 0}, {1, 0, 0, 0, 0}, {0, 1, 0, 0, 0}, {1, 0, 0, 0, 0}, {0, 0, 1, 0, 0}, {1, 0, 1, 0, 1}, {0, 0, 1, 0, 0}, {29, -26, 29, 0, 5}, {0, 0, 0, 1, 0}, {75, 0, 0, 53, 7}, {0, 1, 0, 1, 1}, {75, 0, 0, 53, 7}, {0, 0, 1, 0, 0}, {75, 0, 0, 53, 7}, {0, 3, 10, 3, 4}, {29, -26, 29, 0, 5}}
	for plane, size := range g.sizes {
		bw, bh := size[0]/8, size[1]/8
		raster := g.raster[plane]
		var last [3]int
		for y := 0; y < bh; y++ {
			for x := 0; x < bw; x++ {
				ri := y*bw + x
				bi := raster[ri]
				if s.coded[bi] == 0 {
					continue
				}
				rfi := theoraReference(s.modes[g.blocks[bi].mb])
				neighbors := [4]int{ri - 1, ri - bw - 1, ri - bw, ri - bw + 1}
				available := [4]bool{x > 0, x > 0 && y > 0, y > 0, x+1 < bw && y > 0}
				var dc [4]int
				mask := 0
				for i, ok := range available {
					if ok {
						bj := raster[neighbors[i]]
						if s.coded[bj] != 0 && theoraReference(s.modes[g.blocks[bj].mb]) == rfi {
							dc[i] = int(s.coeffs[bj][0])
							mask |= 1 << i
						}
					}
				}
				pred := last[rfi]
				if mask != 0 {
					w := weights[mask]
					sum := dc[0]*w[0] + dc[1]*w[1] + dc[2]*w[2] + dc[3]*w[3]
					pred = sum / (1 << w[4])
				}
				if mask&7 == 7 {
					for _, i := range [3]int{2, 0, 1} {
						if theoraAbs(pred-dc[i]) > 128 {
							pred = dc[i]
							break
						}
					}
				}
				value := int16(int(s.coeffs[bi][0]) + pred)
				s.coeffs[bi][0] = value
				last[rfi] = int(value)
			}
		}
	}
}
