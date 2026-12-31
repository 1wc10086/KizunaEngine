package classic

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// slotThumb 缓存缩略图文件。mtime 或大小变化时重新解码，删档后立即失效。
type slotThumb struct {
	mod, size int64
	img       *format.Image
}

// Load/Save 共用同一套矩形。每个版本的底图已经包含槽位边框和说明，
// 这里仅把活动存档的文字、焦点和缩略图放进预留位置。
type slotGrid struct {
	cols, rows, left, top, dx, dy, width, height int
	navX, navY, navW                             int
	previewX, previewY, previewW, previewH       int
}

type slotSpecInfo struct {
	count, span, pages, tabs int
	cols, rows               int
}

// slotSpec 给出原版各作 Save/Load 的精确槽数、每页槽数、页数和数字页签数。
// 原版底图常已烘焙页码/边框，不能按通用 2×10 网格推算页数（会出现越界页）。
func (s *Session) slotSpec() slotSpecInfo {
	// 两作共用三页普通档和各一页快存、自动档。每页都是十格，
	// 但前者为单列文字，后者为两排缩略图，不能复用默认的两列十行。
	if s.linkAlbum!=nil {
		if s.linkAlbum.wide { return slotSpecInfo{50,10,5,5,1,10} }
		return slotSpecInfo{50,10,5,5,5,2}
	}
	if l, ok := s.wflSlotLayout(); ok {
		span := l.grid.cols * l.grid.rows
		return slotSpecInfo{10*span, span, 10, 10, l.grid.cols, l.grid.rows}
	}
	if s.rpgNative != nil {
		if s.rpgNative.dc2 {
			return slotSpecInfo{50, 10, 5, 5, 2, 5}
		}
		return slotSpecInfo{100, 10, 10, 10, 2, 5}
	}
	if s.book != nil {
		switch s.book.cg {
		case 0x4e65f8: // KATEONE：三页普通档，读档另有快存、自动存档各一页。
			return slotSpecInfo{50, 10, 5, 5, 1, 10}
		case 0x4fd300, 0x51a3e0, 0x4cc410, 0x4d7b50: // kyouin / chijoku / mahokoi / nurse：10×3 滚动列表，无编号页签
			return slotSpecInfo{30, 10, 3, 0, 1, 10}
		case 0x49ed18: // dokidoki：单屏 30 槽
			return slotSpecInfo{30, 30, 1, 0, 3, 10}
		case 0x49c158: // scd1：22×5
			return slotSpecInfo{110, 22, 5, 5, 2, 11}
		case 0x4a8790: // scd2：32×1
			return slotSpecInfo{32, 32, 1, 0, 2, 16}
		case 0x4a43b8: // maho：20×10
			return slotSpecInfo{200, 20, 10, 10, 2, 10}
		case 0x49aa80: // onnakyou_dvd：10×10（2×5 布局）
			return slotSpecInfo{100, 10, 10, 10, 2, 5}
		case 0x46c0a0: // cosplay：20×2
			return slotSpecInfo{40, 20, 2, 2, 2, 10}
		case 0x4a9618: // serina：22×10
			return slotSpecInfo{220, 22, 10, 10, 2, 11}
		case 0x42da48: // onnakyou1：20×2，仅 BACK/NEXT/戻る
			return slotSpecInfo{40, 20, 2, 0, 2, 10}
		}
	}
	switch {
	case s.plain || s.layout.size == 0x444: // mamotte：1×10×3
		return slotSpecInfo{30, 10, 3, 0, 1, 10}
	case s.layout.size == 0x474: // ochiyuku：2×10×2
		return slotSpecInfo{30, 20, 2, 2, 2, 10}
	case s.layout.size == 0x488: // shokoujo：3×10×1（p01..p10 属于相册而非存档页签）
		return slotSpecInfo{30, 30, 1, 0, 3, 10}
	case s.layout.size == 0x20b0:
		return slotSpecInfo{40, 20, 2, 0, 2, 10}
	}
	return slotSpecInfo{30, 20, 2, 2, 2, 10}
}

func (s *Session) hasSlotBanks() bool {
	return s.linkSave==linkStream || s.linkAlbum!=nil
}

func (s *Session) thumbnailSlots() bool {
	return s.linkAlbum!=nil && !s.linkAlbum.wide
}

func (s *Session) slotGrid() slotGrid {
	if s.thumbnailSlots() { return slotGrid{5,2,2,113,159,187,158,185,642,508,149,0,0,0,0} }
	if l, ok := s.wflSlotLayout(); ok { return l.grid }
	var g slotGrid
	switch s.ui.load {
	case "load画面":
		if s.info.Width == 800 {
			g = slotGrid{1, 10, 50, 35, 0, 32, 697, 30, 482, 511, 293, 96, 383, 238, 178}
		} else {
			g = slotGrid{1, 10, 24, 54, 0, 24, 569, 23, 381, 433, 246, 90, 325, 171, 131}
		}
	case "ロード画面":
		if s.info.Width == 800 {
			g = slotGrid{1, 10, 51, 74, 0, 27, 638, 26, 458, 531, 293, 45, 372, 268, 209}
		} else {
			g = slotGrid{2, 10, 34, 55, 290, 35, 280, 31, 436, 398, 100, 0, 0, 0, 0}
		}
	case "load_bg":
		g = slotGrid{2, 10, 34, 79, 290, 32, 280, 30, 520, 425, 100, 0, 0, 0, 0}
	case "savebg":
		g = slotGrid{2, 5, 22, 90, 308, 62, 284, 52, 245, 425, 150, 0, 0, 0, 0}
	case "load1":
		g = slotGrid{2, 10, 31, 78, 292, 33, 285, 29, 534, 416, 76, 0, 0, 0, 0}
	case "load", "save":
		if s.layout.size == 0x474 {
			g = slotGrid{2, 10, 51, 58, 273, 36, 264, 32, 497, 415, 88, 0, 0, 0, 0}
		} else {
			g = slotGrid{2, 10, 37, 110, 292, 30, 273, 23, 515, 414, 86, 0, 0, 0, 0}
		}
	case "bgload":
		g = slotGrid{2, 5, 36, 68, 298, 54, 265, 49, 548, 421, 74, 55, 340, 160, 120}
	case "loadbg":
		switch {
		case s.layout.size == 0x2de0:
			g = slotGrid{2, 11, 33, 52, 307, 24, 268, 22, 546, 443, 85, 41, 330, 160, 120}
		case s.book != nil && s.book.cg == 0x4a8790:
			g = slotGrid{2, 16, 41, 52, 291, 24, 267, 22, 548, 443, 85, 0, 0, 0, 0}
		case s.book != nil && s.book.cg == 0x49c158:
			g = slotGrid{2, 11, 41, 52, 291, 24, 267, 22, 548, 443, 85, 41, 330, 160, 120}
		default:
			g = slotGrid{2, 10, 41, 52, 291, 24, 267, 22, 548, 443, 85, 41, 330, 160, 120}
		}
	default:
		g = slotGrid{2, 10, 34, 55, 290, 35, 280, 31, 520, 425, 100, 0, 0, 0, 0}
	}
	// 列×行必须与原版每页槽数一致，否则页码热区和偏移会算错。
	sp := s.slotSpec()
	g.cols, g.rows = sp.cols, sp.rows
	return g
}

func (s *Session) slotMaxPages(_ int) int {
	if s.hasSlotBanks() && s.panel.page == "save" {
		return kateQuickBase / 10
	}
	return s.slotSpec().pages
}

// 原版摘要文件 SAVE%04d.SUM 为 Shift-JIS 文本；缺失时先读 LINK 伴随
// .LOG 的最后一句，再回退到存档槽字段。结果按面板缓存，避免每帧读盘。
func (s *Session) slotSummary(n int) string {
	p := &s.panel
	if p.summaryReady == nil {
		p.summaryReady = make(map[int]bool)
	}
	if p.summaries == nil {
		p.summaries = make(map[int]string)
	}
	if p.summaryReady[n] {
		return p.summaries[n]
	}
	p.summaryReady[n] = true
	if s.rpgNative != nil {
		// 原生 RPG .SUM 是二进制预览图，绝不作为文本摘要读取。
		p.summaries[n] = ""
		return ""
	}
	path := s.slotPath(uint32(n))
	summary := readSummaryText(companion(path, ".SUM"))
	if summary == "" {
		summary = readLogSummary(companion(path, ".LOG"))
	}
	p.summaries[n] = summary
	return summary
}

func readSummaryText(path string) string {
	st, err := os.Stat(path)
	if err != nil || st.Size() <= 0 || st.Size() > 64<<10 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	b = bytes.TrimRight(b, "\r\n")
	if len(b) == 0 {
		return ""
	}
	if !utf8.Valid(b) {
		if d, err := japanese.ShiftJIS.NewDecoder().Bytes(b); err == nil {
			b = d
		}
	}
	return cleanSummary(string(b))
}

func readLogSummary(path string) string {
	st, err := os.Stat(path)
	if err != nil || st.Size() <= 0 || st.Size() > 4<<20 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	rows, ok := parseLinkLog(b)
	if !ok || len(rows) == 0 {
		return ""
	}
	row := rows[len(rows)-1]
	text := strings.TrimSpace(row.text)
	if text == "" {
		text = row.speaker
	}
	return cleanSummary(strings.Join(strings.Fields(text), " "))
}

func cleanSummary(text string) string {
	var out []rune
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			continue
		}
		out = append(out, r)
		if len(out) >= 40 {
			break
		}
	}
	return strings.TrimSpace(string(out))
}

// slotLatest 返回时间戳最新的已有槽位。原版标题栏会标出最近存档。
func (s *Session) slotLatest() int {
	p := &s.panel
	if p.latestSet {
		return p.latest
	}
	p.latestSet, p.latest = true, -1
	best := ""
	for n, v := range p.slots {
		if !v.Exists {
			continue
		}
		key := v.SavedAt + "\x00" + v.Title
		if p.latest < 0 || key > best {
			p.latest, best = n, key
		}
	}
	return p.latest
}

func (s *Session) slotLabel(n int, v core.Slot, width int) string {
	index := n
	if s.hasSlotBanks() && n >= kateQuickBase {
		index %= 10
	}
	num := fmt.Sprintf("%02d", index+1)
	if !v.Exists {
		return num + "  ----"
	}
	title := s.slotSummary(n)
	if title == "" {
		title = strings.TrimSpace(v.SavedAt)
	}
	if title == "" {
		title = strings.TrimSpace(strings.TrimSuffix(v.Title, ".scr"))
	}
	label := num
	if title != "" {
		label = num + " " + title
	}
	limit := max(1, (width-8)/10)
	if s.slotLatest() == n {
		// 保留尾部最新的星标，截断只作用于摘要本身。
		r := []rune(title)
		room := max(0, limit-len([]rune(num))-3)
		if len(r) > room {
			title = string(r[:room])
		}
		label = num + " " + title + " ★"
	}
	r := []rune(label)
	if len(r) > limit {
		label = string(r[:limit])
	}
	return label
}

func (s *Session) slotItems() []core.TitleMenuItem {
	p := &s.panel
	g := s.slotGrid()
	sp := s.slotSpec()
	count := sp.count
	span := max(1, sp.span)
	out := make([]core.TitleMenuItem, 0, span+sp.tabs+4)
	for j := 0; j < span && p.offset+j < count; j++ {
		n := p.offset + j
		v := p.slots[n]
		label := s.slotLabel(n, v, g.width)
		r := button("cell:"+strconv.Itoa(n), label, g.left+j/g.rows*g.dx, g.top+j%g.rows*g.dy, g.width, g.height)
		if s.thumbnailSlots() {
			r.X=int32(g.left+j%g.cols*g.dx)
			r.Y=int32(g.top+j/g.cols*g.dy)
		}
		r.Enabled = p.page == "save" || v.Exists
		out = append(out, r)
	}
	if p.slotArtSet != nil { return append(out, p.slotArtSet.items...) }
	pages := s.slotMaxPages(count)
	if sp.tabs == 0 {
		// 无数字页签的原版界面用 BACK/NEXT（或 前へ/次へ）翻页。
		if pages > 1 {
			plabel, nlabel := "前へ", "次へ"
			px, nx, ny, pw := 60, 180, s.info.Height-44, 100
			if s.book != nil && s.book.cg == 0x42da48 || s.layout.size == 0x20b0 {
				plabel, nlabel = "BACK", "NEXT"
				px, nx, ny, pw = 234, 328, 409, 80
			} else if p.background != nil {
				plabel, nlabel = "", ""
			}
			if cur := p.offset / span; cur > 0 {
				out = append(out, button("prev", plabel, px, ny, pw, 28))
			}
			if cur := p.offset / span; cur+1 < pages {
				out = append(out, button("next", nlabel, nx, ny, pw, 28))
			}
		}
	} else if s.thumbnailSlots() {
		for j:=range pages {
			x:=[...]int{1,158,315,472,628,785}
			out=append(out,button("slotpage:"+strconv.Itoa(j),"",x[j],68,x[j+1]-x[j],41))
		}
	} else if s.hasSlotBanks() {
		for j := range pages {
			out = append(out, button("slotpage:"+strconv.Itoa(j), "", 57+140*j, 5, 139, 21))
		}
	} else {
		x, y, w := 52, 12, 27
		switch s.ui.load {
		case "load画面":
			x, y, w = 340, 331, 46
		case "ロード画面":
			x, y, w = 436, 398, 52
		case "bgload":
			x, y, w = 318, 340, min(26, (s.info.Width-330)/max(1, pages))
		case "load1":
			x, y, w = 36, 415, 25
		case "load", "save":
			x, y, w = 48, 74, 29
			if s.layout.size == 0x474 {
				y = 414
			}
		case "savebg":
			x, y, w = 198, 45, 76
		case "loadbg":
			if s.info.Width == 800 {
				x, y, w = 240, 8, 40
			} else if g.rows == 16 {
				x, y, w = 427, 11, 27
			} else if s.layout.size == 0x2de0 {
				x, y, w = 38, 16, 32
			} else {
				x, y, w = 49, 14, 22
			}
		}
		for j := range min(pages, sp.tabs) {
			key := "slotpage:" + strconv.Itoa(j)
			label := strconv.Itoa(j + 1)
			// 底图已带页码或已设背景时只保留热区/下划线，避免叠字。
			if p.background != nil && !s.hasSlotBanks() {
				label = ""
			}
			if s.book != nil && s.book.cg == 0x49c158 && j < 5 {
				label = ""
			}
			out = append(out, button(key, label, x+j*w, y, w, 25))
		}
	}
	label := "戻る"
	if s.linkSave != 0 && p.background != nil {
		label = ""
	}
	h:=min(39,max(1,s.info.Height-g.navY-1))
	if s.thumbnailSlots() { h=82 }
	out=append(out,button("back",label,g.navX,g.navY,g.navW,h))
	return out
}

func (s *Session) slotPage(key string) bool {
	p := &s.panel
	if (p.page != "load" && p.page != "save") || !strings.HasPrefix(key, "slotpage:") {
		return false
	}
	span := max(1, s.slotSpec().span)
	n, err := strconv.Atoi(key[9:])
	if err == nil && n >= 0 && n < s.slotMaxPages(s.slotCount()) {
		p.offset = n * span
		if s.ui.load == "load1" {
			if im := s.art(p.page + strconv.Itoa(n+1)); im != nil {
				p.background = im
			} else {
				p.background = s.art(p.page + "1")
			}
		}
	}
	return true
}

func (s *Session) panelBase() {
	if s.step == core.StepAwaitTitle {
		s.frame.Blit(s.title, 0, 0)
	} else if s.stage != nil {
		s.frame.Blit(s.stage, 0, 0)
	} else {
		s.frame.Clear(0xff000000)
	}
	if b := s.panel.background; b != nil {
		s.stamp(b, b.OffsetX, b.OffsetY, 256)
	}
}

func (s *Session) slotArt(name string) *format.Image {
	p := &s.panel
	if p.parts == nil {
		p.parts = make(map[string]*format.Image)
	}
	if m, ok := p.parts[name]; ok {
		return m
	}
	m := s.art(name)
	p.parts[name] = m
	return m
}

func (s *Session) drawSlots(items []core.TitleMenuItem) {
	p := &s.panel
	g := s.slotGrid()
	s.panelBase()
	if p.background == nil {
		s.frame.FillRect(24, 40, s.info.Width-48, max(0, s.info.Height-90), 0xff303030)
	}
	if p.slotArtSet != nil {
		s.drawSlotArtwork(p.slotArtSet, items)
		return
	}
	selected := p.offset
	for _, r := range items {
		x, y, w, h := int(r.X), int(r.Y), int(r.Width), int(r.Height)
		active := r.Key == s.focus
		if s.thumbnailSlots() && strings.HasPrefix(r.Key,"cell:") {
			n,_:=strconv.Atoi(r.Key[5:])
			s.stamp(s.gridThumbnail(n),x+15,y+31,256)
		}
		if strings.HasPrefix(r.Key, "cell:") && active {
			selected, _ = strconv.Atoi(r.Key[5:])
			if s.thumbnailSlots() {
				s.stamp(s.slotArt("saveload選択枠"),x,y,256)
			} else if s.hasSlotBanks() {
				s.stamp(s.slotArt("セーブロード選択枠"), x, y, 256)
			} else {
				s.frame.FillRect(x, y+max(0, h-2), w, 2, 0xfff8d469)
			}
		}
		if (r.Key == "prev" || r.Key == "next") && active {
			s.frame.FillRect(x, y+max(0, h-2), w, 2, 0xffe5aa55)
		}
		if strings.HasPrefix(r.Key, "slotpage:") {
			n, _ := strconv.Atoi(r.Key[9:])
			current := n*max(1, s.slotSpec().span) == p.offset
			if s.hasSlotBanks() {
				state := 0
				if current {
					state = 2
				} else if active {
					state = 1
				}
				if s.thumbnailSlots() { state++ }
				s.stamp(s.slotArt(fmt.Sprintf("ページ%dボタン%d", n+1, state)), x, y, 256)
			} else if current || active {
				s.frame.FillRect(x, y+max(0, h-2), w, 2, 0xffe5aa55)
			}
		}
		if r.Key == "back" && r.Label == "" {
			stem := "saveキャンセル"
			state := 0
			if s.info.Width == 640 {
				stem = "saveキャンボタン"
			}
			if active {
				state = 1
				if s.down {
					state = 2
				}
			}
			if s.thumbnailSlots() {
				stem=p.page+"キャンセル"
				state++
			}
			im := s.slotArt(stem + strconv.Itoa(state))
			// kyouin 系只有 1/2 两态，常态回退到 1。
			if im == nil && state == 0 {
				im = s.slotArt(stem + "1")
			}
			if im != nil {
				s.stamp(im, x, y, 256)
			}
		}
	}
	if g.previewW <= 0 || g.previewH <= 0 || s.linkSave == 0 {
		return
	}
	if p.previewKey != selected+1 {
		p.previewKey = selected + 1
		p.preview = nil
		if selected >= 0 && p.slots[selected].Exists {
			path := companion(s.slotPath(uint32(selected)), ".BMP")
			if st, err := os.Stat(path); err == nil && st.Size() <= 4<<20 {
				if b, err := os.ReadFile(path); err == nil {
					p.preview = keyedPicture(b, false)
				}
			}
		}
		if p.preview == nil {
			key := "no_save"
			if s.info.Width == 800 {
				key = "データなし画像"
			}
			p.preview = s.slotArt(key)
		}
	}
	if m := p.preview; m != nil {
		// 等比居中缩放，不拉伸盖住底图边框。
		w, h := g.previewW, g.previewH
		sw, sh := w, h
		if m.Width > 0 && m.Height > 0 {
			if m.Width*h > w*m.Height {
				sh = max(1, m.Height*w/m.Width)
			} else {
				sw = max(1, m.Width*h/m.Height)
			}
		}
		im := gfx.Surface{W: m.Width, H: m.Height, Pix: m.Pix}
		s.frame.Blit(im.Scale(sw, sh, true), g.previewX+(w-sw)/2, g.previewY+(h-sh)/2)
	}
}

func (s *Session) slotText() []core.TextRun {
	var out []core.TextRun
	for _, r := range s.slotItems() {
		if r.Label == "" {
			continue
		}
		cell := strings.HasPrefix(r.Key, "cell:")
		size := max(8, min(18, int(r.Height)*2/3))
		if cell {
			size = max(8, min(size, (int(r.Width)-8)/max(1, utf8.RuneCountInString(r.Label))))
		}
		if cell && s.thumbnailSlots() {
			r.Y+=128
			r.Height=40
			size=min(size,14)
		}
		x := int(r.X) + 5
		color := uint32(0xffffffff)
		outline := uint32(0xff151522)
		if cell {
			if s.hasSlotBanks() || s.info.Width == 800 && s.linkSave == 0 {
				color, outline = 0xff222233, 0xffffffff
			}
			if !r.Enabled && !s.hasSlotBanks() {
				color = 0xffacacb2
			}
			if s.layout.size == 0x2de0 || s.book != nil && s.book.cg == 0x4a8790 {
				x += 16
			}
		} else {
			x = int(r.X) + (int(r.Width)-utf8.RuneCountInString(r.Label)*size)/2
		}
		out = append(out, core.TextRun{Text: r.Label, Color: color, Outline: outline, X: int32(x), Y: r.Y + int32((int(r.Height)+size)/2) - 2, Size: int32(size)})
	}
	return out
}

// 同一页会因鼠标移动重绘多次。缩略图只在第一次显示时解码和缩放，
// 复用面板缓存，退出窗口时和其他部件一同释放。
func (s *Session) gridThumbnail(n int) *format.Image {
	if !s.panel.slots[n].Exists { return s.slotArt("データなし") }
	key:="thumb:"+strconv.Itoa(n)
	if im,ok:=s.panel.parts[key];ok { return im }
	path:=companion(s.slotPath(uint32(n)),".BMP")
	var im *format.Image
	if st,err:=os.Stat(path); err==nil && st.Size()>0 && st.Size()<=4<<20 {
		if b,err:=os.ReadFile(path);err==nil { im=keyedPicture(b,false) }
	}
	if im==nil { return s.slotArt("データなし") }
	src:=gfx.Surface{W:im.Width,H:im.Height,Pix:im.Pix}
	dst:=src.Scale(128,96,true)
	im=&format.Image{Width:128,Height:96,Pix:dst.Pix}
	if s.panel.parts==nil { s.panel.parts=make(map[string]*format.Image) }
	s.panel.parts[key]=im
	return im
}
