package gallery

import (
	"math"
	"strings"
)

// 版面常量取自原程序数据段（1280x720 逻辑画布）。
var (
	GridXs     = [5]float32{96.0, 272.0, 448.0, 624.0, 800.0}
	GridYs     = [5]float32{32.0, 144.0, 256.0, 368.0, 480.0}
	GridXsHD   = [5]float32{64.0, 214.0, 364.0, 514.0, 664.0}
	GridYsHD   = [3]float32{110.0, 260.0, 410.0}
	GridYsHost = [5]float32{88.0, 182.0, 276.0, 370.0, 464.0}
)

const (
	CellW  = 140.0
	CellH  = 90.0
	ThumbW = 128.0
	ThumbH = 80.0
)

var (
	BtnMode     = Rect{96.0, 570.0, 448.0, 612.0}
	BtnBack     = Rect{600.0, 570.0, 720.0, 612.0}
	BtnNext     = Rect{720.0, 570.0, 844.0, 612.0}
	BtnReturn   = Rect{844.0, 570.0, 946.0, 612.0}
	BtnBackHD   = Rect{896.0, 650.0, 1024.0, 718.0}
	BtnNextHD   = Rect{1024.0, 650.0, 1152.0, 718.0}
	BtnReturnHD = Rect{1152.0, 650.0, 1280.0, 718.0}
)

// 子目录界面族（memories/cg/）：7x3 格贴在画面顶部的 thumbBase.png（1280x360）上，
// 页码圆点 select.png 在 y=400 居中排一行，底栏按钮取 baseOver.png 的局部。
const (
	CgSubdirPerPage = 21
	CgSubdirCols    = 7
	CgSubdirCellH   = 96.0
	CgSubdirDotY    = 400.0
	CgSubdirDotSize = 48.0
)

var (
	CgSubdirCellX  = [7]float32{36.0, 212.0, 384.0, 560.0, 732.0, 908.0, 1080.0}
	CgSubdirCellX1 = [7]float32{200.0, 376.0, 552.0, 724.0, 900.0, 1072.0, 1248.0}
	CgSubdirCellY  = [3]float32{36.0, 140.0, 244.0}
	CgSubdirThumbX = [7]float32{43.0, 217.0, 392.0, 566.0, 740.0, 914.0, 1088.0}
	CgSubdirThumbY = [3]float32{41.0, 145.0, 248.0}

	CgSubdirBtnPrev = Rect{334.0, 579.0, 537.0, 671.0}
	CgSubdirBtnExit = Rect{571.0, 579.0, 707.0, 671.0}
	CgSubdirBtnNext = Rect{746.0, 579.0, 886.0, 671.0}
)

// CgSubdirCellRect 返回第 cell 个缩略图格的命中矩形（合法范围 0..20）。
func CgSubdirCellRect(cell int) Rect {
	if cell < 0 {
		return Rect{}
	}
	c, r := cell%CgSubdirCols, cell/CgSubdirCols
	if r >= len(CgSubdirCellY) {
		return Rect{}
	}
	return Rect{CgSubdirCellX[c], CgSubdirCellY[r], CgSubdirCellX1[c], CgSubdirCellY[r] + CgSubdirCellH}
}

// CgSubdirThumbRect 是缩略图在格子里的绘制矩形：四边按原程序的左上偏移对称内缩。
func CgSubdirThumbRect(cell int) Rect {
	cr := CgSubdirCellRect(cell)
	if cr == (Rect{}) {
		return Rect{}
	}
	c, r := cell%CgSubdirCols, cell/CgSubdirCols
	dx, dy := CgSubdirThumbX[c]-cr[0], CgSubdirThumbY[r]-cr[1]
	return Rect{CgSubdirThumbX[c], CgSubdirThumbY[r], cr[2] - dx, cr[3] - dy}
}

// CgSubdirDotRect 是页码圆点的矩形。
func CgSubdirDotRect(page, pages int, lw float32) Rect {
	x0 := float32(math.Floor(float64((lw - float32(pages)*CgSubdirDotSize) / 2.0)))
	x := x0 + float32(page)*CgSubdirDotSize
	return Rect{x, CgSubdirDotY, x + CgSubdirDotSize, CgSubdirDotY + CgSubdirDotSize}
}

// FitThumb 按原比例把缩略图缩放到 ThumbW x ThumbH 以内。
func FitThumb(w, h uint32) (float32, float32) {
	if w == 0 || h == 0 {
		return ThumbW, ThumbH
	}
	scale := min(ThumbW/float32(w), ThumbH/float32(h))
	return float32(w) * scale, float32(h) * scale
}

// CgList 返回静态鉴赏表；只有 mode 0 用第一张表，其余都落到第二张，与参考实现一致。
func CgList(mode int) []string {
	if mode == 0 {
		return CgListMode0
	}
	return CgListMode1
}

// CgGallery 是 CG 鉴赏的版面状态：静态/动态条目、分页、缩略图和看图窗口。
type CgGallery struct {
	Mode           int
	Page           int
	Pages          int
	Display        []int
	DynamicEntries []DynamicCg // nil 表示使用静态 CgList；非 nil（含空切片）表示动态发现结果
	UnlockAll      bool
	HD             bool
	// HostLayout 是宿主自绘的非 HD 版面：格子下移给标题让位；有底图时按原作美术坐标。
	HostLayout bool
	// Subdir 是子目录界面族 memories/cg/ 版面。
	Subdir  bool
	Viewer  *CgViewer
	Fade    uint8
	Closing bool
	Dead    bool
}

// OpenCgGallery 对应 CgGallery::open：先展开解锁对，再由 persist 持久化（可为 nil）。
func OpenCgGallery(seen *CgSeen, persist func(*CgSeen)) *CgGallery {
	if seen != nil {
		seen.ApplyPairs()
		if persist != nil {
			persist(seen)
		}
	}
	g := &CgGallery{}
	g.Rebuild()
	return g
}

// OpenDynamicCgGallery 用封包发现的条目打开鉴赏；unlockAll 对应通关后的全解锁。
func OpenDynamicCgGallery(entries []DynamicCg, unlockAll, hd bool) *CgGallery {
	if entries == nil {
		entries = []DynamicCg{}
	}
	g := &CgGallery{DynamicEntries: entries, UnlockAll: unlockAll, HD: hd}
	g.Rebuild()
	return g
}

// PerPage 返回当前版面每页格数。
func (g *CgGallery) PerPage() int {
	if g.Subdir {
		return CgSubdirPerPage
	}
	if g.HD {
		return 15
	}
	return 25
}

// UseSubdir 换成子目录版面（21 格一页）并按新页数重排。
func (g *CgGallery) UseSubdir() {
	g.Subdir = true
	g.Rebuild()
}

// CellXY 返回第 cell 格左上角坐标；越界时 ok 为 false。
func (g *CgGallery) CellXY(cell int) (x, y float32, ok bool) {
	if cell < 0 {
		return 0, 0, false
	}
	col, row := cell%5, cell/5
	if g.HD {
		if row >= len(GridYsHD) {
			return 0, 0, false
		}
		return GridXsHD[col], GridYsHD[row], true
	}
	ys := GridYs
	if g.HostLayout {
		ys = GridYsHost
	}
	if row >= len(ys) {
		return 0, 0, false
	}
	return GridXs[col], ys[row], true
}

// Rebuild 按当前模式/版面重算显示条目与页数，并把页码夹回有效范围。
func (g *CgGallery) Rebuild() {
	if g.DynamicEntries != nil {
		g.Display = make([]int, len(g.DynamicEntries))
		for i := range g.Display {
			g.Display[i] = i
		}
	} else {
		list := CgList(g.Mode)
		g.Display = g.Display[:0]
		for i, name := range list {
			if strings.HasPrefix(name, "*") {
				g.Display = append(g.Display, i)
			}
		}
	}
	per := g.PerPage()
	g.Pages = (len(g.Display) + per - 1) / per
	if g.Pages < 1 {
		g.Pages = 1
	}
	if g.Page > g.Pages-1 {
		g.Page = g.Pages - 1
	}
	if g.Page < 0 {
		g.Page = 0
	}
}

// CellEntry 返回第 cell 格对应的条目名（静态表里保留开头的 *）。
func (g *CgGallery) CellEntry(cell int) (string, bool) {
	abs := cell + g.PerPage()*g.Page
	if abs < 0 || abs >= len(g.Display) {
		return "", false
	}
	idx := g.Display[abs]
	if g.DynamicEntries != nil {
		if idx < 0 || idx >= len(g.DynamicEntries) {
			return "", false
		}
		return g.DynamicEntries[idx].Name, true
	}
	list := CgList(g.Mode)
	if idx < 0 || idx >= len(list) {
		return "", false
	}
	return list[idx], true
}

func (g *CgGallery) cellDynamic(cell int) (*DynamicCg, bool) {
	abs := cell + g.PerPage()*g.Page
	if abs < 0 || abs >= len(g.Display) {
		return nil, false
	}
	idx := g.Display[abs]
	if g.DynamicEntries == nil || idx < 0 || idx >= len(g.DynamicEntries) {
		return nil, false
	}
	return &g.DynamicEntries[idx], true
}

// CellThumb 返回格子里要画的缩略图资源名。
func (g *CgGallery) CellThumb(cell int) (string, bool) {
	if cg, ok := g.cellDynamic(cell); ok {
		return cg.Thumb, true
	}
	entry, ok := g.CellEntry(cell)
	if !ok {
		return "", false
	}
	return "cgthumb\\" + DisplayName(entry), true
}

// CellUnlocked 判断这一格是否已解锁：全解锁，或原图/任一差分看过。
func (g *CgGallery) CellUnlocked(cell int, seen *CgSeen) bool {
	if g.UnlockAll {
		_, ok := g.CellEntry(cell)
		return ok
	}
	if cg, ok := g.cellDynamic(cell); ok {
		for _, name := range cg.Variants {
			if seen.Contains(name) {
				return true
			}
		}
		return false
	}
	entry, ok := g.CellEntry(cell)
	return ok && seen.Contains(DisplayName(entry))
}

// DisplayName 去掉静态表条目开头的 *。
func DisplayName(entry string) string {
	return strings.TrimPrefix(entry, "*")
}

// ViewerNames 返回点开这一格时能看的图：动态条目只给看过的差分，
// 静态条目则带上同组后续差分，直到下一个 * 开头的组首图。
func (g *CgGallery) ViewerNames(cell int, seen *CgSeen) []string {
	entry, ok := g.CellEntry(cell)
	if !ok {
		return nil
	}
	if cg, ok := g.cellDynamic(cell); ok {
		names := make([]string, 0, len(cg.Variants))
		for _, name := range cg.Variants {
			if g.UnlockAll || seen.Contains(name) {
				names = append(names, name)
			}
		}
		return names
	}
	list := CgList(g.Mode)
	start := g.PerPage()*g.Page + cell
	if start < 0 || start >= len(g.Display) {
		return nil
	}
	idx := g.Display[start]
	names := []string{DisplayName(entry)}
	for i := idx + 1; i < len(list); i++ {
		name := list[i]
		if strings.HasPrefix(name, "*") {
			break
		}
		names = append(names, name)
	}
	return names
}

// Command 处理鉴赏页的通用指令：2 上一页、3 下一页、4 关闭。
func (g *CgGallery) Command(cmd int) {
	switch cmd {
	case 2:
		if g.Page == 0 {
			g.Page = max(g.Pages-1, 0)
		} else {
			g.Page--
		}
	case 3:
		if g.Pages < 1 {
			g.Pages = 1
		}
		g.Page = (g.Page + 1) % g.Pages
	case 4:
		g.Close()
	}
}

// Close 开始淡出。
func (g *CgGallery) Close() {
	g.Closing = true
}

// Tick 推进淡入/淡出；淡出结束置 Dead，由宿主退回 Memories。
func (g *CgGallery) Tick() {
	if g.Closing {
		g.Fade = saturatingSub8(g.Fade, 10)
		if g.Fade == 0 {
			g.Dead = true
		}
	} else {
		g.Fade = saturatingAdd8(g.Fade, 10)
	}
}

// Alpha 是当前透明度 0..1。
func (g *CgGallery) Alpha() float32 {
	return float32(g.Fade) / 255.0
}

// CgHitKind 是鉴赏页命中的目标类型。
type CgHitKind int

const (
	CgHitNone CgHitKind = iota
	CgHitViewer
	CgHitCell
	CgHitDot
	CgHitPrev
	CgHitNext
	CgHitReturn
)

// CgHit 描述一次命中；Index 在 Cell/Dot 时是格子或页码。
type CgHit struct {
	Kind  CgHitKind
	Index int
}

// HitTest 对应参考实现的点击分派：看图窗口优先，其次是子目录版面或通用版面。
// 参考实现只在 Fade 满时响应，宿主应在调用前检查；这里只做纯几何判断。
func (g *CgGallery) HitTest(lw, x, y float32) CgHit {
	if g.Viewer != nil {
		return CgHit{Kind: CgHitViewer}
	}
	if g.Subdir {
		for cell := 0; cell < g.PerPage(); cell++ {
			if InRect(x, y, CgSubdirCellRect(cell)) {
				return CgHit{Kind: CgHitCell, Index: cell}
			}
		}
		for p := 0; p < g.Pages; p++ {
			if InRect(x, y, CgSubdirDotRect(p, g.Pages, lw)) {
				return CgHit{Kind: CgHitDot, Index: p}
			}
		}
		switch {
		case InRect(x, y, CgSubdirBtnPrev):
			return CgHit{Kind: CgHitPrev}
		case InRect(x, y, CgSubdirBtnNext):
			return CgHit{Kind: CgHitNext}
		case InRect(x, y, CgSubdirBtnExit):
			return CgHit{Kind: CgHitReturn}
		}
		return CgHit{Kind: CgHitNone}
	}
	for cell := 0; cell < g.PerPage(); cell++ {
		cx, cy, ok := g.CellXY(cell)
		if !ok {
			continue
		}
		if x >= cx && x < cx+CellW && y >= cy && y < cy+CellH {
			return CgHit{Kind: CgHitCell, Index: cell}
		}
	}
	back, next, ret := BtnBack, BtnNext, BtnReturn
	if g.HD {
		back, next, ret = BtnBackHD, BtnNextHD, BtnReturnHD
	}
	if InRect(x, y, back) {
		return CgHit{Kind: CgHitPrev}
	}
	if InRect(x, y, next) && g.Pages >= 2 {
		return CgHit{Kind: CgHitNext}
	}
	if InRect(x, y, ret) {
		return CgHit{Kind: CgHitReturn}
	}
	return CgHit{Kind: CgHitNone}
}

// Click 应用一次点击的状态变化（对应 engine.rs 的分派，去掉实际绘制与音频）：
// 看图窗口里推进一张，格子上打开 viewer，页码/翻页/返回按钮更新状态。
// missing 由宿主报告资源缺失，可为 nil（表示不做跳过）。
func (g *CgGallery) Click(lw, x, y float32, seen *CgSeen, missing func(string) bool) {
	if g.Viewer != nil {
		g.Viewer.Advance()
		g.SkipMissing(missing)
		return
	}
	if g.Fade < 255 {
		return
	}
	hit := g.HitTest(lw, x, y)
	switch hit.Kind {
	case CgHitCell:
		if seen != nil && g.CellUnlocked(hit.Index, seen) {
			names := g.ViewerNames(hit.Index, seen)
			if len(names) > 0 {
				g.Viewer = NewCgViewer(names)
				g.SkipMissing(missing)
			}
		}
	case CgHitDot:
		g.Page = hit.Index
	case CgHitPrev:
		g.Command(2)
	case CgHitNext:
		g.Command(3)
	case CgHitReturn:
		g.Command(4)
	}
}

// SkipMissing 对应 viewer_skip_missing：连续跳过宿主报告缺失的图，最多 1000 次。
func (g *CgGallery) SkipMissing(missing func(string) bool) {
	if missing == nil {
		return
	}
	for i := 0; i < 1000; i++ {
		v := g.Viewer
		if v == nil || v.Closing {
			return
		}
		name, ok := v.Current()
		if ok && !missing(name) {
			return
		}
		v.Advance()
	}
}
