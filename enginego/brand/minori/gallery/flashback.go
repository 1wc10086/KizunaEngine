package gallery

import (
	"sort"
	"strings"
)

// FlashbackEntry 是一条场景回想记录：脚本、显示标签与可选的缩略图。
type FlashbackEntry struct {
	Script string
	Label  string
	Thumb  *string
}

// FlashbackHitKind 是回想菜单命中的目标类型。
type FlashbackHitKind int

const (
	FlashbackHitNone FlashbackHitKind = iota
	FlashbackHitCell
	FlashbackHitPrev
	FlashbackHitNext
	FlashbackHitReturn
)

// FlashbackHit 描述一次命中；Index 在 Cell 时是格子序号。
type FlashbackHit struct {
	Kind  FlashbackHitKind
	Index int
}

// FlashbackPerPage 是通用列表的每页格数（3 列 x 4 行）。
const FlashbackPerPage = 12

// DiscoverFlashbacks 从脚本名发现回想场景，并在系统资源里找缩略图。
func DiscoverFlashbacks(scripts, sysEntries []string) []FlashbackEntry {
	matched := make([]string, 0, len(scripts))
	for _, name := range scripts {
		if IsFlashbackScript(name) {
			matched = append(matched, name)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		return asciiLower(matched[i]) < asciiLower(matched[j])
	})
	uniq := make([]string, 0, len(matched))
	for _, name := range matched {
		if len(uniq) > 0 && asciiLower(uniq[len(uniq)-1]) == asciiLower(name) {
			continue
		}
		uniq = append(uniq, name)
	}

	entries := make([]FlashbackEntry, 0, len(uniq))
	for _, script := range uniq {
		stem := script
		if s, ok := strings.CutSuffix(stem, ".sc"); ok {
			stem = s
		} else if s, ok := strings.CutSuffix(stem, ".SC"); ok {
			stem = s
		}
		short := stem
		for _, prefix := range []string{"fb_", "FB_", "mem", "MEM"} {
			if s, ok := strings.CutPrefix(short, prefix); ok {
				short = s
				break
			}
		}
		label := asciiUpper(strings.ReplaceAll(short, "_", " "))
		entries = append(entries, FlashbackEntry{
			Script: script,
			Label:  label,
			Thumb:  findThumb(sysEntries, stem, short),
		})
	}
	return entries
}

// IsFlashbackScript 判断脚本名是否属于场景回想；memop/recall 是系统脚本，排除。
func IsFlashbackScript(name string) bool {
	low := asciiLower(name)
	if !strings.HasSuffix(low, ".sc") || low == "memop.sc" || low == "recall.sc" {
		return false
	}
	return strings.HasPrefix(low, "fb_") || strings.HasPrefix(low, "mem")
}

func findThumb(sysEntries []string, stem, short string) *string {
	stemPng := asciiLower(stem) + ".png"
	shortPng := asciiLower(short) + ".png"
	for _, entry := range sysEntries {
		low := asciiLower(strings.ReplaceAll(entry, "\\", "/"))
		if !strings.Contains(low, "recall/thumb/") && !strings.Contains(low, "flash") {
			continue
		}
		if strings.HasSuffix(low, "/"+stemPng) ||
			strings.HasSuffix(low, "/"+shortPng) ||
			low == stemPng || low == shortPng {
			thumb := entry
			return &thumb
		}
	}
	return nil
}

// FlashbackSlot 是作品自带回想版面上的一块：命中矩形与要运行的脚本。
type FlashbackSlot struct {
	Rect   Rect
	Script string
}

// FlashbackMenu 是回想菜单状态：通用列表或作品自带版面。
type FlashbackMenu struct {
	Entries []FlashbackEntry
	Page    int
	Pages   int
	Hover   *int
	HD      bool
	Fade    uint8
	Closing bool
	Dead    bool
	// Board 是作品自带回想版面（memories\recall\recall.png）上的各块与脚本；
	// 为空时用通用列表。版面模式下 Hover 指块序号，等于块数时指 EXIT。
	Board     []FlashbackSlot
	BoardExit Rect
}

// OpenFlashbackMenu 打开通用列表。
func OpenFlashbackMenu(entries []FlashbackEntry, hd bool) *FlashbackMenu {
	pages := (len(entries) + FlashbackPerPage - 1) / FlashbackPerPage
	if pages < 1 {
		pages = 1
	}
	return &FlashbackMenu{Entries: entries, Pages: pages, HD: hd}
}

// OpenFlashbackBoard 打开作品自带版面。
func OpenFlashbackBoard(board []FlashbackSlot, exit Rect, hd bool) *FlashbackMenu {
	m := OpenFlashbackMenu(nil, hd)
	m.Board = board
	m.BoardExit = exit
	return m
}

// BoardAt 返回指针所在的块；等于块数表示 EXIT。
func (m *FlashbackMenu) BoardAt(x, y float32) (int, bool) {
	for i, slot := range m.Board {
		if InRect(x, y, slot.Rect) {
			return i, true
		}
	}
	if InRect(x, y, m.BoardExit) {
		return len(m.Board), true
	}
	return 0, false
}

// BoardStep 在版面模式下按方向移动悬停项（dir 为 ±1），EXIT 也参与循环。
func (m *FlashbackMenu) BoardStep(dir int) {
	if len(m.Board) == 0 {
		return
	}
	n := len(m.Board) + 1
	// 与参考实现一致：没有悬停项时无论方向都先落在第一项。
	h := 0
	if m.Hover != nil {
		h = int(remEuclid(int64(*m.Hover)+int64(dir), int64(n)))
	}
	m.Hover = &h
}

// PageEntry 返回当前页的第 cell 条记录。
func (m *FlashbackMenu) PageEntry(cell int) (*FlashbackEntry, bool) {
	idx := m.Page*FlashbackPerPage + cell
	if idx < 0 || idx >= len(m.Entries) {
		return nil, false
	}
	return &m.Entries[idx], true
}

// HoverAt 根据指针位置更新通用列表的悬停格；空格子不悬停。
func (m *FlashbackMenu) HoverAt(lw, lh, x, y float32) {
	hit := FlashbackHitTest(lw, lh, x, y)
	if hit.Kind == FlashbackHitCell {
		if _, ok := m.PageEntry(hit.Index); ok {
			cell := hit.Index
			m.Hover = &cell
			return
		}
	}
	m.Hover = nil
}

// PrevPage 循环到上一页。
func (m *FlashbackMenu) PrevPage() {
	if m.Page == 0 {
		m.Page = max(m.Pages-1, 0)
	} else {
		m.Page--
	}
}

// NextPage 循环到下一页。
func (m *FlashbackMenu) NextPage() {
	pages := max(m.Pages, 1)
	m.Page = (m.Page + 1) % pages
}

// Close 开始淡出。
func (m *FlashbackMenu) Close() {
	m.Closing = true
}

// Tick 推进淡入/淡出（每帧 12）。
func (m *FlashbackMenu) Tick() {
	if m.Closing {
		m.Fade = saturatingSub8(m.Fade, 12)
		if m.Fade == 0 {
			m.Dead = true
		}
	} else {
		m.Fade = saturatingAdd8(m.Fade, 12)
	}
}

// Alpha 是当前透明度 0..1。
func (m *FlashbackMenu) Alpha() float32 {
	return float32(m.Fade) / 255.0
}

// FlashbackCellRects 是通用列表 12 格的矩形。
func FlashbackCellRects(lw, lh float32) [FlashbackPerPage]Rect {
	marginX := lw * 0.08
	topY := lh * 0.14
	bottomY := lh * 0.84
	const cols, rows = 3, 4
	const gapX, gapY = 18.0, 14.0
	cellW := ((lw - marginX*2.0) - gapX*(cols-1)) / cols
	cellH := ((bottomY - topY) - gapY*(rows-1)) / rows
	var out [FlashbackPerPage]Rect
	for i := range out {
		col, row := i%cols, i/cols
		x0 := marginX + float32(col)*(cellW+gapX)
		y0 := topY + float32(row)*(cellH+gapY)
		out[i] = Rect{x0, y0, x0 + cellW, y0 + cellH}
	}
	return out
}

// FlashbackControlRects 是上一页/下一页/返回三个按钮。
func FlashbackControlRects(lw, lh float32) [3]Rect {
	y0 := lh * 0.88
	y1 := lh * 0.96
	btnW := min(max(lw*0.13, 110.0), 160.0)
	const gap = 14.0
	total := btnW*3.0 + gap*2.0
	xStart := lw - lw*0.08 - total
	return [3]Rect{
		{xStart, y0, xStart + btnW, y1},
		{xStart + btnW + gap, y0, xStart + btnW*2.0 + gap, y1},
		{xStart + (btnW+gap)*2.0, y0, xStart + total, y1},
	}
}

// FlashbackHitTest 先测 12 个格子，再测底部按钮。
func FlashbackHitTest(lw, lh, x, y float32) FlashbackHit {
	for i, r := range FlashbackCellRects(lw, lh) {
		if InRect(x, y, r) {
			return FlashbackHit{Kind: FlashbackHitCell, Index: i}
		}
	}
	for i, r := range FlashbackControlRects(lw, lh) {
		if InRect(x, y, r) {
			switch i {
			case 0:
				return FlashbackHit{Kind: FlashbackHitPrev}
			case 1:
				return FlashbackHit{Kind: FlashbackHitNext}
			default:
				return FlashbackHit{Kind: FlashbackHitReturn}
			}
		}
	}
	return FlashbackHit{Kind: FlashbackHitNone}
}
