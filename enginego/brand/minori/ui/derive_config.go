package ui

// 本文件移植 crates/engine/src/ui_derive.rs 的设置页行推导：
// 在扁平 configBase.png 上通用检测 14x14 / 15x15 的亮色细框勾选框，
// 并按各版式的原程序角色顺序排列。
//
// 兼容性说明：只读像素、不依赖 GPU；检测区域与阈值照搬 Rust 版，
// 坐标换算使用逻辑尺寸，与 1280x720、1024x640、800x600 三种底图一致。

import (
	"math"
	"sort"

	"kizuna/enginego/brand/minori/gfx"
)

// satInt 对应 Rust 的 `f32 as isize`：NaN 变 0，超出范围饱和。
func satInt(v float32) int {
	if math.IsNaN(float64(v)) {
		return 0
	}
	f := math.Trunc(float64(v))
	if f <= math.MinInt32 {
		return math.MinInt32
	}
	if f >= math.MaxInt32 {
		return math.MaxInt32
	}
	return int(f)
}

// clampInt 把 v 限制在 [lo, hi]。
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// FlatVoiceCheckboxes 在 base 的 region 内检测所有 14x14 / 15x15 亮细框勾选框。
//
// 利用四条边框相对紧邻内圈与紧邻外圈（含投影）的局部亮度跳变，对亮/暗底图均稳健。
// 返回按列聚类（左列到右列）、每列按 y 升序排列的逻辑坐标方框左上角 (bx, by)。
func FlatVoiceCheckboxes(base *gfx.Image, region Rect) [][][2]float32 {
	if base == nil || base.W < 24 || base.H < 24 ||
		int64(len(base.RGBA)) < int64(base.W)*int64(base.H)*4 {
		return nil
	}
	w, h := base.W, base.H
	sx := float32(w) / maxF32(base.LogicalW, 1)
	sy := float32(h) / maxF32(base.LogicalH, 1)
	x0 := clampInt(satInt(float32(math.Floor(float64(region[0]*sx)))), 2, w-18)
	y0 := clampInt(satInt(float32(math.Floor(float64(region[1]*sy)))), 2, h-18)
	x1 := clampInt(satInt(float32(math.Ceil(float64(region[2]*sx)))), x0, w-18)
	y1 := clampInt(satInt(float32(math.Ceil(float64(region[3]*sy)))), y0, h-18)

	lum := func(x, y int) float32 {
		i := (y*w + x) * 4
		r := float32(base.RGBA[i])
		g := float32(base.RGBA[i+1])
		b := float32(base.RGBA[i+2])
		return r*0.299 + g*0.587 + b*0.114
	}

	type cand struct {
		score  float32
		bx, by int
	}
	var cands []cand
	for by := y0; by < y1; by++ {
		for bx := x0; bx < x1; bx++ {
			var best cand
			hasBest := false
			for _, sz := range [2]int{15, 14} {
				if bx+sz+2 > w || by+sz+2 > h {
					continue
				}
				span := float32(sz - 2)
				innerSpan := float32(sz - 4)
				var topB, botB, lefB, rigB float32
				borderMin := float32(255)
				for i := 1; i < sz-1; i++ {
					t := lum(bx+i, by)
					b := lum(bx+i, by+sz-1)
					l := lum(bx, by+i)
					r := lum(bx+sz-1, by+i)
					topB += t
					botB += b
					lefB += l
					rigB += r
					borderMin = minF32(borderMin, minF32(minF32(t, b), minF32(l, r)))
				}
				if borderMin < 120 {
					continue
				}
				topB /= span
				botB /= span
				lefB /= span
				rigB /= span
				if minF32(minF32(topB, botB), minF32(lefB, rigB)) < 155 {
					continue
				}

				var topIn, botIn, lefIn, rigIn float32
				for i := 2; i < sz-2; i++ {
					topIn += minF32(lum(bx+i, by+1), lum(bx+i, by+2))
					botIn += minF32(lum(bx+i, by+sz-2), lum(bx+i, by+sz-3))
					lefIn += minF32(lum(bx+1, by+i), lum(bx+2, by+i))
					rigIn += minF32(lum(bx+sz-2, by+i), lum(bx+sz-3, by+i))
				}
				topIn /= innerSpan
				botIn /= innerSpan
				lefIn /= innerSpan
				rigIn /= innerSpan
				inMin := minF32(
					minF32(topB-topIn, botB-botIn),
					minF32(lefB-lefIn, rigB-rigIn),
				)
				if inMin < 12 {
					continue
				}

				var topOut, botOut, lefOut, rigOut float32
				for i := 1; i < sz-1; i++ {
					topOut += minF32(lum(bx+i, by-1), lum(bx+i, by-2))
					lefOut += minF32(lum(bx-1, by+i), lum(bx-2, by+i))
					botOut += minF32(lum(bx+i, by+sz), lum(bx+i, by+sz+1))
					rigOut += minF32(lum(bx+sz, by+i), lum(bx+sz+1, by+i))
				}
				topOut /= span
				lefOut /= span
				botOut /= span
				rigOut /= span
				outMin := minF32(
					minF32(topB-topOut, botB-botOut),
					minF32(lefB-lefOut, rigB-rigOut),
				)
				if outMin < 12 {
					continue
				}
				score := (topB - topIn) + (botB - botIn) + (lefB - lefIn) + (rigB - rigIn) +
					(topB - topOut) + (botB - botOut) + (lefB - lefOut) + (rigB - rigOut)
				if !hasBest || score > best.score {
					best = cand{score, bx, by}
					hasBest = true
				}
			}
			if hasBest {
				cands = append(cands, best)
			}
		}
	}

	sort.SliceStable(cands, func(i, j int) bool {
		return totalCmp(cands[i].score, cands[j].score) > 0
	})
	var kept [][2]int
	for _, c := range cands {
		keep := true
		for _, k := range kept {
			if absInt(c.bx-k[0]) <= 12 && absInt(c.by-k[1]) <= 12 {
				keep = false
				break
			}
		}
		if keep {
			kept = append(kept, [2]int{c.bx, c.by})
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i][0] != kept[j][0] {
			return kept[i][0] < kept[j][0]
		}
		return kept[i][1] < kept[j][1]
	})

	invX := 1 / sx
	invY := 1 / sy
	var cols [][][2]float32
	for _, k := range kept {
		pt := [2]float32{float32(k[0]) * invX, float32(k[1]) * invY}
		if len(cols) > 0 {
			last := cols[len(cols)-1]
			if absF32(pt[0]-last[0][0]) <= 6 {
				cols[len(cols)-1] = append(last, pt)
				continue
			}
		}
		cols = append(cols, [][2]float32{pt})
	}
	for ci := range cols {
		col := cols[ci]
		sort.SliceStable(col, func(i, j int) bool {
			return totalCmp(col[i][1], col[j][1]) < 0
		})
	}
	return cols
}

// DeriveFlatVoiceRows 从扁平 configBase.png 推导角色配音勾选框的绘制坐标与
// 点击矩形（按版式角色顺序排列）。子目录版式（行由 SubdirRows 推导）返回 nil。
func DeriveFlatVoiceRows(base *gfx.Image, layout ConfigLayout) *FlatVoiceRows {
	var region Rect
	switch layout {
	case ConfigLayoutHD:
		region = Rect{555, 415, 810, 600}
	case ConfigLayoutStandard:
		region = Rect{655, 360, 900, 540}
	case ConfigLayoutClassic:
		region = Rect{550, 355, 795, 548}
	default: // ConfigLayoutSubdir
		return nil
	}
	cols := FlatVoiceCheckboxes(base, region)
	total := 0
	for _, col := range cols {
		total += len(col)
	}
	if total < 2 {
		return nil
	}

	// 计算统一行高步长，用于生成紧致且不越界（不碰到 OK/CANCEL）的点击热区。
	minDy := float32(math.MaxFloat32)
	for _, col := range cols {
		for i := 0; i+1 < len(col); i++ {
			dy := col[i+1][1] - col[i][1]
			if dy > 8 && dy < minDy {
				minDy = dy
			}
		}
	}
	step := minDy
	if math.IsNaN(float64(step)) || math.IsInf(float64(step), 0) {
		step = 32
	}
	halfPad := clampF32((step-15)*0.5, 2, 11)

	// 按各版式原程序角色表顺序重排 (col_idx, row_idx)：
	// - HD：列优先（先左列自上而下，再右列自上而下）；
	// - Standard：行优先（每行从左到右）；
	// - Classic：两列等长按行优先，左列比右列多 1 时先左前 m 项、
	//   再右 m 项、末项为左列底项。
	var indices [][2]int
	switch layout {
	case ConfigLayoutHD:
		for ci, col := range cols {
			for ri := range col {
				indices = append(indices, [2]int{ci, ri})
			}
		}
	case ConfigLayoutStandard:
		maxRows := 0
		for _, col := range cols {
			if len(col) > maxRows {
				maxRows = len(col)
			}
		}
		for ri := 0; ri < maxRows; ri++ {
			for ci, col := range cols {
				if ri < len(col) {
					indices = append(indices, [2]int{ci, ri})
				}
			}
		}
	case ConfigLayoutClassic:
		if len(cols) == 2 && len(cols[0]) == len(cols[1])+1 {
			m := len(cols[1])
			for ri := 0; ri < m; ri++ {
				indices = append(indices, [2]int{0, ri})
			}
			for ri := 0; ri < m; ri++ {
				indices = append(indices, [2]int{1, ri})
			}
			indices = append(indices, [2]int{0, m})
		} else {
			maxRows := 0
			for _, col := range cols {
				if len(col) > maxRows {
					maxRows = len(col)
				}
			}
			for ri := 0; ri < maxRows; ri++ {
				for ci, col := range cols {
					if ri < len(col) {
						indices = append(indices, [2]int{ci, ri})
					}
				}
			}
		}
	default:
		return nil
	}

	rows := &FlatVoiceRows{}
	for _, idx := range indices {
		ci, ri := idx[0], idx[1]
		bx, by := cols[ci][ri][0], cols[ci][ri][1]
		rows.Checks = append(rows.Checks, [2]float32{bx - 1, by - 12})
		x0 := maxF32(bx-4, region[0])
		var x1 float32
		if ci+1 < len(cols) {
			x1 = maxF32(cols[ci+1][0][0]-4, x0+24)
		} else {
			x1 = region[2]
		}
		y0 := maxF32(by-halfPad, region[1])
		y1 := minF32(by+15+halfPad, region[3])
		rows.Hits = append(rows.Hits, [4]float32{x0, y0, x1, y1})
	}
	return rows
}
