package ui

// 本文件移植 crates/engine/src/ui_derive.rs 的图像推导部分：
// 从素材图的像素差异推导按钮、路线竖条、回想版面、文字面板、滑轨与圆点。
//
// 兼容性说明：
//   - 图像统一使用 gfx.Image（vfs 解码也返回它），这里只读像素，不依赖 GPU；
//   - Rust 的 Option 用 (值, ok) 或 nil 切片表示；所有越界读取先检查，
//     损坏的素材只会让推导失败，不会让宿主崩溃；
//   - 正常素材上的区域合并、阈值尝试与回退顺序与 Rust 版逐项一致。

import (
	"math"
	"sort"

	"kizuna/enginego/brand/minori/gfx"
)

// Rect 是逻辑坐标矩形 [x0, y0, x1, y1]；判定时右、下边界不含。
type Rect [4]float32

const (
	// tileSize 是推导时把图分成的小块边长（像素）。
	tileSize = 4
	// mergeGap 是合并成同一按钮的最大间距（逻辑像素）。
	mergeGap = 6.0
	// minArea 是当作杂点的最小面积（逻辑像素²）。
	minArea = 1024.0
	// sheetMaxCoverage 是按钮拼图的最大覆盖率；超过说明是整屏高亮图。
	sheetMaxCoverage = 0.6
)

// thresholds 是依次尝试的差异阈值（0..255）：取第一个得到预期块数的阈值。
var thresholds = [8]float32{8, 12, 16, 20, 24, 32, 48, 64}

// px 读取 (x, y) 的像素并返回 [r, g, b, a]；RGB 按 alpha 预乘，与 Rust 版一致。
// 调用方保证坐标在界内且缓冲足够。
func px(img *gfx.Image, x, y int) [4]float32 {
	i := (y*img.W + x) * 4
	a := float32(img.RGBA[i+3])
	k := a / 255
	return [4]float32{
		float32(img.RGBA[i]) * k,
		float32(img.RGBA[i+1]) * k,
		float32(img.RGBA[i+2]) * k,
		a,
	}
}

// pdiff 返回两像素各通道差的最大值。
func pdiff(a, b [4]float32) float32 {
	best := float32(0)
	for c := 0; c < 4; c++ {
		d := a[c] - b[c]
		if d < 0 {
			d = -d
		}
		if d > best {
			best = d
		}
	}
	return best
}

// colorGreater 比较两个颜色字节组的字典序（用于与 Rust 的 (n, color) 排序键对齐）。
func colorGreater(a, b [4]byte) bool {
	for i := 0; i < 4; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// borderColor 取图边框上出现最多的颜色作为底色（按钮可能贴着某个角画）。
// 全透明像素归一成 [0,0,0,0]，计数相同时取字典序更大的颜色，
// 与 Rust 的 max_by_key(|(c, n)| (*n, *c)) 结果一致。
func borderColor(img *gfx.Image) [4]float32 {
	counts := map[[4]byte]int{}
	add := func(x, y int) {
		i := (y*img.W + x) * 4
		var c [4]byte
		copy(c[:], img.RGBA[i:i+4])
		if c[3] == 0 {
			c = [4]byte{}
		}
		counts[c]++
	}
	for x := 0; x < img.W; x++ {
		add(x, 0)
		add(x, img.H-1)
	}
	for y := 0; y < img.H; y++ {
		add(0, y)
		add(img.W-1, y)
	}
	var best [4]byte
	bestN := 0
	for c, n := range counts {
		if n > bestN || (n == bestN && colorGreater(c, best)) {
			best, bestN = c, n
		}
	}
	k := float32(best[3]) / 255
	return [4]float32{
		float32(best[0]) * k,
		float32(best[1]) * k,
		float32(best[2]) * k,
		float32(best[3]),
	}
}

// diffGrid 是每个 4x4 小块的平均差异。
// reference 为 nil 时与底色（borderColor）比较，否则与参考图逐像素比较。
type diffGrid struct {
	cols, rows int
	cell       []float32
	// sx、sy 是一个小块对应的逻辑像素宽高。
	sx, sy float32
}

// newDiffGrid 构造差异网格；空图、缓冲不足或参考图尺寸不符时返回 nil。
func newDiffGrid(img, reference *gfx.Image) *diffGrid {
	if img == nil || img.W == 0 || img.H == 0 ||
		int64(len(img.RGBA)) < int64(img.W)*int64(img.H)*4 {
		return nil
	}
	if reference != nil {
		if reference.W != img.W || reference.H != img.H || len(reference.RGBA) < len(img.RGBA) {
			return nil
		}
	}
	cols, rows := img.W/tileSize, img.H/tileSize
	corner := borderColor(img)
	cell := make([]float32, cols*rows)
	for ty := 0; ty < rows; ty++ {
		for tx := 0; tx < cols; tx++ {
			var sum float32
			for y := ty * tileSize; y < (ty+1)*tileSize; y++ {
				for x := tx * tileSize; x < (tx+1)*tileSize; x++ {
					other := corner
					if reference != nil {
						other = px(reference, x, y)
					}
					sum += pdiff(px(img, x, y), other)
				}
			}
			cell[ty*cols+tx] = sum / float32(tileSize*tileSize)
		}
	}
	sx := float32(tileSize) * maxF32(img.LogicalW, 1) / float32(img.W)
	sy := float32(tileSize) * maxF32(img.LogicalH, 1) / float32(img.H)
	return &diffGrid{cols: cols, rows: rows, cell: cell, sx: sx, sy: sy}
}

// coverage 返回超过阈值的小块比例。
func (g *diffGrid) coverage(threshold float32) float32 {
	n := 0
	for _, v := range g.cell {
		if v > threshold {
			n++
		}
	}
	total := len(g.cell)
	if total == 0 {
		total = 1
	}
	return float32(n) / float32(total)
}

// regions 返回超过阈值的 4 连通区域（逻辑坐标），合并相邻区域并去掉杂点。
func (g *diffGrid) regions(threshold float32) []Rect {
	return g.regionsMin(threshold, minArea)
}

// regionsMin 是 regions 的可指定最小面积版本；minArea 为 0 时保留全部区域。
func (g *diffGrid) regionsMin(threshold, minArea float32) []Rect {
	cols, rows := g.cols, g.rows
	seen := make([]bool, cols*rows)
	var boxes []Rect
	for start := 0; start < cols*rows; start++ {
		if seen[start] || g.cell[start] <= threshold {
			continue
		}
		seen[start] = true
		stack := []int{start}
		x0, y0 := cols, rows
		x1, y1 := 0, 0
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := i%cols, i/cols
			if x < x0 {
				x0 = x
			}
			if y < y0 {
				y0 = y
			}
			if x > x1 {
				x1 = x
			}
			if y > y1 {
				y1 = y
			}
			push := func(j int) {
				if !seen[j] && g.cell[j] > threshold {
					seen[j] = true
					stack = append(stack, j)
				}
			}
			if x > 0 {
				push(i - 1)
			}
			if x+1 < cols {
				push(i + 1)
			}
			if y > 0 {
				push(i - cols)
			}
			if y+1 < rows {
				push(i + cols)
			}
		}
		boxes = append(boxes, Rect{
			float32(x0) * g.sx, float32(y0) * g.sy,
			float32(x1+1) * g.sx, float32(y1+1) * g.sy,
		})
	}
	merged := mergeNear(boxes, mergeGap)
	out := make([]Rect, 0, len(merged))
	for _, r := range merged {
		if rectArea(r) >= minArea {
			out = append(out, r)
		}
	}
	return out
}

// rectArea 是矩形面积；负宽高按普通乘法处理（与 Rust 一致）。
func rectArea(r Rect) float32 {
	return (r[2] - r[0]) * (r[3] - r[1])
}

// rectUnion 是两个矩形的外接矩形。
func rectUnion(a, b Rect) Rect {
	return Rect{
		minF32(a[0], b[0]), minF32(a[1], b[1]),
		maxF32(a[2], b[2]), maxF32(a[3], b[3]),
	}
}

// centerIn 报告 r 的中心是否落在 outer 内（右下边界不含）。
func centerIn(r, outer Rect) bool {
	cx, cy := (r[0]+r[2])/2, (r[1]+r[3])/2
	return cx >= outer[0] && cx < outer[2] && cy >= outer[1] && cy < outer[3]
}

// mergeBy 反复合并满足 near 的两个矩形，直到不再变化。
// 删除时把末尾元素换到空位（对应 Rust 的 swap_remove），保持剩余顺序一致。
func mergeBy(boxes []Rect, near func(Rect, Rect) bool) []Rect {
	for {
		changed := false
		for i := 0; i < len(boxes) && !changed; i++ {
			for j := i + 1; j < len(boxes); j++ {
				if near(boxes[i], boxes[j]) {
					boxes[i] = rectUnion(boxes[i], boxes[j])
					boxes[j] = boxes[len(boxes)-1]
					boxes = boxes[:len(boxes)-1]
					changed = true
					break
				}
			}
		}
		if !changed {
			return boxes
		}
	}
}

// mergeNear 合并相距不超过 gap 的矩形。
func mergeNear(boxes []Rect, gap float32) []Rect {
	return mergeBy(boxes, func(a, b Rect) bool {
		return a[0]-gap < b[2] && b[0]-gap < a[2] && a[1]-gap < b[3] && b[1]-gap < a[3]
	})
}

// mergeColumns 把横向重叠超过较窄一方一半的矩形并成一列：
// 竖条里与底图相同的部分会把高亮切成几段。
func mergeColumns(boxes []Rect) []Rect {
	return mergeBy(boxes, func(a, b Rect) bool {
		overlap := minF32(a[2], b[2]) - maxF32(a[0], b[0])
		return overlap > 0.5*minF32(a[2]-a[0], b[2]-b[0])
	})
}

// totalCmp 是 f32 的全序比较，对应 Rust 的 f32::total_cmp。
func totalCmp(a, b float32) int {
	ia := math.Float32bits(a)
	ib := math.Float32bits(b)
	if ia == ib {
		return 0
	}
	if ia&0x80000000 != 0 {
		ia = ^ia
	} else {
		ia |= 0x80000000
	}
	if ib&0x80000000 != 0 {
		ib = ^ib
	} else {
		ib |= 0x80000000
	}
	if ia < ib {
		return -1
	}
	return 1
}

// ReadingOrder 按阅读顺序排序：先按行（纵向有重叠算同一行），行内从左到右。
func ReadingOrder(rects []Rect) {
	sort.SliceStable(rects, func(i, j int) bool {
		a, b := rects[i], rects[j]
		sameRow := a[1] < b[3] && b[1] < a[3]
		if sameRow {
			return totalCmp(a[0], b[0]) < 0
		}
		return totalCmp(a[1], b[1]) < 0
	})
}

// ColumnOrder 按列排序：左缘相差 16 像素以内算同一列，列内从上到下。
func ColumnOrder(rects []Rect) {
	sort.SliceStable(rects, func(i, j int) bool {
		a, b := rects[i], rects[j]
		if absF32(a[0]-b[0]) <= 16 {
			return totalCmp(a[1], b[1]) < 0
		}
		return totalCmp(a[0], b[0]) < 0
	})
}

// SheetRegions 返回按钮拼图（白底或透明底上只画按钮）里的各个按钮。
// 画了东西的小块超过 60% 时说明是整屏高亮图，返回 nil。
func SheetRegions(over *gfx.Image) []Rect {
	grid := newDiffGrid(over, nil)
	if grid == nil {
		return nil
	}
	if grid.coverage(24) > sheetMaxCoverage {
		return nil
	}
	regions := grid.regions(24)
	if len(regions) == 0 {
		return nil
	}
	return regions
}

// RegionsWithCount 返回整屏高亮图与底图相比恰好得到 expected 块时的各块。
// 第二个返回值为 false 表示所有阈值都得不到该块数。
func RegionsWithCount(over, base *gfx.Image, expected int) ([]Rect, bool) {
	grid := newDiffGrid(over, base)
	if grid == nil {
		return nil, false
	}
	for _, t := range thresholds {
		if regions := grid.regions(t); len(regions) == expected {
			return regions, true
		}
	}
	return nil, false
}

// AskButtons 返回 `ask\` 确认页的按钮，按阅读顺序：
// 第一个是“继续”一侧，最后一个是“返回／另一选项”一侧。
//
// 有 *Blur.png（各按钮的常态图）时只保留底图上已经画着常态按钮的那些，
// 其余按钮属于要满足条件才出现的选项。
func AskButtons(over, base, blur *gfx.Image) []Rect {
	var buttons []Rect
	if regions := SheetRegions(over); regions != nil {
		buttons = regions
	} else {
		grid := newDiffGrid(over, base)
		if grid == nil {
			return nil
		}
		buttons = grid.regions(20)
	}
	if blur != nil {
		var shown []Rect
		for _, r := range buttons {
			if sameFraction(base, blur, r) >= 0.8 {
				shown = append(shown, r)
			}
		}
		if len(shown) > 0 {
			buttons = shown
		}
	}
	ReadingOrder(buttons)
	if len(buttons) == 0 {
		return nil
	}
	return buttons
}

// sameFraction 是区域内两张图几乎相同（差异 < 16）的像素比例。
func sameFraction(a, b *gfx.Image, r Rect) float32 {
	if a == nil || b == nil || a.W != b.W || a.H != b.H || a.W == 0 {
		return 0
	}
	if int64(len(a.RGBA)) < int64(a.W)*int64(a.H)*4 ||
		int64(len(b.RGBA)) < int64(b.W)*int64(b.H)*4 {
		return 0
	}
	sx := float32(a.W) / maxF32(a.LogicalW, 1)
	sy := float32(a.H) / maxF32(a.LogicalH, 1)
	x0, y0 := int(f32ToU32(r[0]*sx)), int(f32ToU32(r[1]*sy))
	x1 := int(minU32(f32ToU32(r[2]*sx), uint32(a.W)))
	y1 := int(minU32(f32ToU32(r[3]*sy), uint32(a.H)))
	var same, total uint32
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			total++
			if pdiff(px(a, x, y), px(b, x, y)) < 16 {
				same++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float32(same) / float32(total)
}

// RouteBars 返回路线选择页上一排 expected 根竖条（从左到右）。
// 竖条顶边对齐、宽度相近；先按列合并，再把一排统一成同样的上下边。
func RouteBars(over, base *gfx.Image, expected int) []Rect {
	if expected == 0 {
		return nil
	}
	grid := newDiffGrid(over, base)
	if grid == nil {
		return nil
	}
	for _, t := range thresholds {
		columns := mergeColumns(grid.regions(t))
		for _, anchor := range columns {
			var row []Rect
			for _, r := range columns {
				w := r[2] - r[0]
				aw := anchor[2] - anchor[0]
				if absF32(r[1]-anchor[1]) <= 12 && absF32(w-aw) <= 0.25*aw {
					row = append(row, r)
				}
			}
			if len(row) != expected {
				continue
			}
			top := float32(math.MaxFloat32)
			bottom := float32(0)
			for _, r := range row {
				top = minF32(top, r[1])
				bottom = maxF32(bottom, r[3])
			}
			for i := range row {
				row[i][1] = top
				row[i][3] = bottom
			}
			sort.SliceStable(row, func(i, j int) bool { return totalCmp(row[i][0], row[j][0]) < 0 })
			return row
		}
	}
	return nil
}

// LocateTemplate 在整屏底图 base 上找小图 template（按钮的悬停图）的位置。
//
// 底图上画着同一个按钮的常态（颜色不同），所以在悬停图不透明的像素上比较
// 亮度的归一化相关。整图对不上时（常态与悬停的排版略有不同，例如图标与文字
// 的间距），只用最大的一组不透明列（通常是图标）来定位。exclude 内（文字区）不找。
func LocateTemplate(template, base *gfx.Image, exclude *Rect) (Rect, bool) {
	if template == nil || base == nil {
		return Rect{}, false
	}
	tw, th, bw, bh := template.W, template.H, base.W, base.H
	if tw == 0 || th == 0 || tw > bw || th > bh {
		return Rect{}, false
	}
	if int64(len(base.RGBA)) < int64(bw)*int64(bh)*4 {
		return Rect{}, false
	}
	lum := func(r, g, b uint8) float32 {
		return float32(r)*0.3 + float32(g)*0.59 + float32(b)*0.11
	}
	baseLum := make([]float32, 0, bw*bh)
	for i := 0; i+4 <= len(base.RGBA); i += 4 {
		baseLum = append(baseLum,
			lum(base.RGBA[i], base.RGBA[i+1], base.RGBA[i+2])*float32(base.RGBA[i+3])/255)
	}
	if len(baseLum) < bw*bh {
		return Rect{}, false
	}
	type point struct {
		x, y int
		lum  float32
	}
	var opaque []point
	for y := 0; y < th; y++ {
		for x := 0; x < tw; x++ {
			i := (y*tw + x) * 4
			if i+4 > len(template.RGBA) {
				continue
			}
			p := template.RGBA[i : i+4]
			if p[3] > 128 {
				opaque = append(opaque, point{x, y, lum(p[0], p[1], p[2])})
			}
		}
	}
	sx := maxF32(base.LogicalW, 1) / float32(bw)
	sy := maxF32(base.LogicalH, 1) / float32(bh)
	excluded := func(ox, oy int) bool {
		if exclude == nil {
			return false
		}
		r := *exclude
		cx := (float32(ox) + float32(tw)/2) * sx
		cy := (float32(oy) + float32(th)/2) * sy
		return cx >= r[0] && cx < r[2] && cy >= r[1] && cy < r[3]
	}
	// 在 pixels 上算模板放在 (ox, oy) 时的归一化相关。
	ncc := func(pixels []point, ox, oy int) float32 {
		n := float32(len(pixels))
		var st, sb, stt, sbb, stb float32
		for _, p := range pixels {
			b := baseLum[(oy+p.y)*bw+ox+p.x]
			t := p.lum
			st += t
			sb += b
			stt += t * t
			sbb += b * b
			stb += t * b
		}
		cov := stb - st*sb/n
		vt := stt - st*st/n
		vb := sbb - sb*sb/n
		if vt <= 1e-3 || vb <= 1e-3 {
			return -1
		}
		return cov / float32(math.Sqrt(float64(vt*vb)))
	}
	search := func(pixels []point) (float32, int, int) {
		if len(pixels) < 16 {
			return -1, 0, 0
		}
		coarse := make([]point, 0, len(pixels))
		for _, p := range pixels {
			if p.x%2 == 0 && p.y%2 == 0 {
				coarse = append(coarse, p)
			}
		}
		best := float32(-2)
		bestX, bestY := 0, 0
		for oy := 0; oy <= bh-th; oy += 2 {
			for ox := 0; ox <= bw-tw; ox += 2 {
				if excluded(ox, oy) {
					continue
				}
				if c := ncc(coarse, ox, oy); c > best {
					best, bestX, bestY = c, ox, oy
				}
			}
		}
		fine := float32(-2)
		fineX, fineY := bestX, bestY
		for oy := maxInt(bestY-2, 0); oy <= minInt(bestY+2, bh-th); oy++ {
			for ox := maxInt(bestX-2, 0); ox <= minInt(bestX+2, bw-tw); ox++ {
				if c := ncc(pixels, ox, oy); c > fine {
					fine, fineX, fineY = c, ox, oy
				}
			}
		}
		return fine, fineX, fineY
	}
	rect := func(ox, oy int) Rect {
		return Rect{
			float32(ox) * sx, float32(oy) * sy,
			float32(ox+tw) * sx, float32(oy+th) * sy,
		}
	}
	if score, ox, oy := search(opaque); score >= 0.45 {
		return rect(ox, oy), true
	}
	// 按全透明的列把不透明部分分组，取像素最多的一组。
	colCount := make([]int, tw)
	for _, p := range opaque {
		colCount[p.x]++
	}
	type group struct{ start, end, n int }
	var groups []group
	for x := 0; x < tw; {
		if colCount[x] == 0 {
			x++
			continue
		}
		start := x
		n := 0
		for x < tw && colCount[x] > 0 {
			n += colCount[x]
			x++
		}
		groups = append(groups, group{start, x, n})
	}
	bestGroup := group{}
	found := false
	for _, g := range groups {
		// Rust 的 max_by_key 在并列时取最后一个，这里用 >= 对齐。
		if !found || g.n >= bestGroup.n {
			bestGroup, found = g, true
		}
	}
	if !found {
		return Rect{}, false
	}
	part := make([]point, 0, len(opaque))
	for _, p := range opaque {
		if p.x >= bestGroup.start && p.x < bestGroup.end {
			part = append(part, p)
		}
	}
	if len(part) == len(opaque) {
		return Rect{}, false
	}
	if score, ox, oy := search(part); score >= 0.8 {
		return rect(ox, oy), true
	}
	return Rect{}, false
}

// CenterPanel 返回整屏底图中央那块颜色连成一片的面板：
// 从中心向四周找到颜色明显变化处，再往里收 inset。
func CenterPanel(base *gfx.Image, inset float32) (Rect, bool) {
	if base == nil {
		return Rect{}, false
	}
	w, h := base.W, base.H
	if w < 8 || h < 8 || int64(len(base.RGBA)) < int64(w)*int64(h)*4 {
		return Rect{}, false
	}
	cx, cy := w/2, h/2
	c := px(base, cx, cy)
	if c[3] < 128 {
		return Rect{}, false
	}
	same := func(x, y int) bool { return pdiff(px(base, x, y), c) < 24 }
	left := 0
	for x := cx - 1; x >= 0; x-- {
		if !same(x, cy) {
			left = x + 1
			break
		}
	}
	right := w
	for x := cx; x < w; x++ {
		if !same(x, cy) {
			right = x
			break
		}
	}
	top := 0
	for y := cy - 1; y >= 0; y-- {
		if !same(cx, y) {
			top = y + 1
			break
		}
	}
	bottom := h
	for y := cy; y < h; y++ {
		if !same(cx, y) {
			bottom = y
			break
		}
	}
	sx := maxF32(base.LogicalW, 1) / float32(w)
	sy := maxF32(base.LogicalH, 1) / float32(h)
	r := Rect{
		float32(left)*sx + inset, float32(top)*sy + inset,
		float32(right)*sx - inset, float32(bottom)*sy - inset,
	}
	if r[2]-r[0] > 64 && r[3]-r[1] > 64 {
		return r, true
	}
	return Rect{}, false
}

// f32ToU32 对应 Rust 的 `f32 as u32`：NaN 与负数变 0，超出上限饱和。
func f32ToU32(v float32) uint32 {
	if math.IsNaN(float64(v)) || v <= 0 {
		return 0
	}
	if v >= float32(math.MaxUint32) {
		return math.MaxUint32
	}
	return uint32(v)
}

// cropImage 截取底图的一块（逻辑坐标），返回截图和它在原图上的逻辑偏移。
func cropImage(img *gfx.Image, r Rect) (*gfx.Image, float32, float32, bool) {
	if img == nil || img.W <= 0 || img.H <= 0 ||
		int64(len(img.RGBA)) < int64(img.W)*int64(img.H)*4 {
		return nil, 0, 0, false
	}
	sx := float32(img.W) / maxF32(img.LogicalW, 1)
	sy := float32(img.H) / maxF32(img.LogicalH, 1)
	x0 := int(f32ToU32(maxF32(r[0], 0) * sx))
	y0 := int(f32ToU32(maxF32(r[1], 0) * sy))
	x1 := int(minU32(f32ToU32(r[2]*sx), uint32(img.W)))
	y1 := int(minU32(f32ToU32(r[3]*sy), uint32(img.H)))
	if x1 <= x0 || y1 <= y0 {
		return nil, 0, 0, false
	}
	w, h := x1-x0, y1-y0
	rgba := make([]byte, 0, w*h*4)
	for y := y0; y < y1; y++ {
		start := (y*img.W + x0) * 4
		rgba = append(rgba, img.RGBA[start:start+w*4]...)
	}
	out := &gfx.Image{
		RGBA:     rgba,
		W:        w,
		H:        h,
		LogicalW: float32(w) / sx,
		LogicalH: float32(h) / sy,
	}
	return out, float32(x0) / sx, float32(y0) / sy, true
}

// LocateTemplateIn 只在底图的 region 范围内找小图（见 LocateTemplate）。
func LocateTemplateIn(template, base *gfx.Image, region Rect) (Rect, bool) {
	part, ox, oy, ok := cropImage(base, region)
	if !ok {
		return Rect{}, false
	}
	r, ok := LocateTemplate(template, part, nil)
	if !ok {
		return Rect{}, false
	}
	return Rect{r[0] + ox, r[1] + oy, r[2] + ox, r[3] + oy}, true
}

// SliderTracks 返回设置页底图上的滑轨：明亮、低饱和度的横条
// （容许刻度标记造成的小间隙），宽 >=150、高 >=10。
func SliderTracks(base *gfx.Image) []Rect {
	if base == nil || base.W <= 0 || base.H <= 0 ||
		int64(len(base.RGBA)) < int64(base.W)*int64(base.H)*4 {
		return nil
	}
	w, h := base.W, base.H
	bright := func(x, y int) bool {
		i := (y*w + x) * 4
		p := base.RGBA[i : i+3]
		mn, mx := uint8(255), uint8(0)
		for _, v := range p {
			if v < mn {
				mn = v
			}
			if v > mx {
				mx = v
			}
		}
		return mn >= 170 && mx-mn <= 40
	}
	type track [4]int
	var tracks []track
	for y := 0; y < h; y++ {
		x := 0
		for x < w {
			if !bright(x, y) {
				x++
				continue
			}
			start, end, gap := x, x, 0
			for x < w && gap <= 8 {
				if bright(x, y) {
					end = x
					gap = 0
				} else {
					gap++
				}
				x++
			}
			if end+1-start >= 150 {
				run := [2]int{start, end + 1}
				found := false
				for i := range tracks {
					t := &tracks[i]
					if t[3]+1 == y && absInt(t[0]-run[0]) < 10 && absInt(t[2]-run[1]) < 10 {
						t[3] = y
						found = true
						break
					}
				}
				if !found {
					tracks = append(tracks, track{run[0], y, run[1], y})
				}
			}
		}
	}
	sx := maxF32(base.LogicalW, 1) / float32(w)
	sy := maxF32(base.LogicalH, 1) / float32(h)
	var out []Rect
	for _, t := range tracks {
		if t[3]-t[1] >= 10 {
			out = append(out, Rect{
				float32(t[0]) * sx, float32(t[1]) * sy,
				float32(t[2]) * sx, float32(t[3]+1) * sy,
			})
		}
	}
	return out
}

// ColorDots 返回 region 内与 color 相近（各通道差 < 40）的圆点中心，直径 14..40；
// 按列排（左缘相差 20 以内算同一列，列内从上到下）。
func ColorDots(base *gfx.Image, color [3]uint8, region Rect) [][2]float32 {
	part, ox, oy, ok := cropImage(base, region)
	if !ok {
		return nil
	}
	probe := &gfx.Image{
		RGBA:     append([]byte(nil), part.RGBA...),
		W:        part.W,
		H:        part.H,
		LogicalW: part.LogicalW,
		LogicalH: part.LogicalH,
	}
	// 把相近颜色的像素标成不透明，其余透明，再按连通区域找圆点。
	for i := 0; i+4 <= len(probe.RGBA); i += 4 {
		near := true
		for c := 0; c < 3; c++ {
			d := int(probe.RGBA[i+c]) - int(color[c])
			if d < 0 {
				d = -d
			}
			if d >= 40 {
				near = false
				break
			}
		}
		if near {
			copy(probe.RGBA[i:i+4], []byte{255, 255, 255, 255})
		} else {
			copy(probe.RGBA[i:i+4], []byte{0, 0, 0, 0})
		}
	}
	grid := newDiffGrid(probe, nil)
	if grid == nil {
		return nil
	}
	var dots []Rect
	for _, r := range grid.regionsMin(128, 0) {
		w, h := r[2]-r[0], r[3]-r[1]
		if w >= 14 && w <= 40 && h >= 14 && h <= 40 {
			dots = append(dots, r)
		}
	}
	sort.SliceStable(dots, func(i, j int) bool {
		a, b := dots[i], dots[j]
		if absF32(a[0]-b[0]) <= 20 {
			return totalCmp(a[1], b[1]) < 0
		}
		return totalCmp(a[0], b[0]) < 0
	})
	out := make([][2]float32, 0, len(dots))
	for _, r := range dots {
		out = append(out, [2]float32{(r[0]+r[2])/2 + ox, (r[1]+r[3])/2 + oy})
	}
	return out
}

// absInt 是整数绝对值。
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// maxInt 返回较大者。
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// minInt 返回较小者。
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// minU32 返回较小者。
func minU32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}
