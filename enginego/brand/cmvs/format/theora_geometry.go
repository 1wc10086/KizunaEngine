// 对应 theora/geometry.rs，保留超块 Hilbert 顺序及宏块与像素块的映射。
package format

type theoraBlock struct{ x, y, mb, plane int }
type theoraGeometry struct {
	blocks      []theoraBlock
	macroblocks [][6]int
	raster      [3][]int
	sizes       [3][2]int
	sbCounts    []int
	lumaBlocks  int
}

func newTheoraGeometry(id theoraIdent) *theoraGeometry {
	g := &theoraGeometry{sizes: [3][2]int{{id.width, id.height}, {id.width / 2, id.height / 2}, {id.width / 2, id.height / 2}}}
	mw, mh := id.width/16, id.height/16
	macroMap := make([]int, mw*mh)
	for sy := 0; sy < (mh+1)/2; sy++ {
		for sx := 0; sx < (mw+1)/2; sx++ {
			for _, d := range [4][2]int{{0, 0}, {0, 1}, {1, 1}, {1, 0}} {
				x, y := sx*2+d[0], sy*2+d[1]
				if x < mw && y < mh {
					macroMap[y*mw+x] = len(g.macroblocks)
					g.macroblocks = append(g.macroblocks, [6]int{})
				}
			}
		}
	}
	hilbert := [16][2]int{{0, 0}, {1, 0}, {1, 1}, {0, 1}, {0, 2}, {0, 3}, {1, 3}, {1, 2}, {2, 2}, {2, 3}, {3, 3}, {3, 2}, {3, 1}, {2, 1}, {2, 0}, {3, 0}}
	for p, size := range g.sizes {
		bw, bh := size[0]/8, size[1]/8
		g.raster[p] = make([]int, bw*bh)
		for sy := 0; sy < (bh+3)/4; sy++ {
			for sx := 0; sx < (bw+3)/4; sx++ {
				start := len(g.blocks)
				for _, d := range hilbert {
					x, y := sx*4+d[0], sy*4+d[1]
					if x >= bw || y >= bh {
						continue
					}
					mx, my, slot := x, y, p+3
					if p == 0 {
						mx, my, slot = x/2, y/2, (y%2)*2+x%2
					}
					mb := macroMap[my*mw+mx]
					bi := len(g.blocks)
					g.macroblocks[mb][slot] = bi
					g.raster[p][y*bw+x] = bi
					g.blocks = append(g.blocks, theoraBlock{x, y, mb, p})
				}
				g.sbCounts = append(g.sbCounts, len(g.blocks)-start)
			}
		}
	}
	g.lumaBlocks = len(g.macroblocks) * 4
	return g
}
