// AVG32 的消息窗和选择肢沿用原版的半角格、标点悬挂与括号缩进。
// PDT 缓冲接收画出的字形和窗口，BACKUPPDT 保存原背景供隐藏窗口时恢复。

package runtime

import (
	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/effect"
	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/pdtmgr"
)

// MesWin 是消息窗的文本缓冲与显示状态(对应 Rust MesWin)。
type MesWin struct {
	Buf  []byte
	Ptr  int
	CurX int32
	CurY int32

	// redraw 表示书本模式下窗口刚重新显示,排版要重来。
	redraw bool
	// hankaku 是当前字符是否为半角(0xFE)模式。
	hankaku bool
	// indent 是括号缩进的目标列,indentFlag 是【】「」的嵌套状态。
	indent     int32
	indentFlag int32
	// curTime 是逐字打印的上一拍时间。
	curTime uint64

	// icon 是图标动画帧,iconBase 是上一帧时间,iconShown 是图标是否在场。
	icon      int32
	iconBase  uint64
	iconShown bool

	// savedGeometry 是选择肢子窗口临时改尺寸前的 [mes_x, mes_y, win_x, win_y]。
	savedGeometry    [4]int32
	hasSavedGeometry bool

	SubWindow      bool
	Shown          bool
	Style          int32
	StyleForce     int32
	X1, Y1, X2, Y2 int32
	DoubleText     bool
	doubleLine     bool
}

// Reset 回到干净状态(读档/回标题,对应 Rust MesWin::reset)。
func (m *MesWin) Reset() {
	m.Buf = nil
	m.Ptr = 0
	m.CurX = 0
	m.CurY = 0
	m.indentFlag = 0
	m.indent = 0
	m.iconShown = false
	m.Shown = false
	m.redraw = false
	m.icon = 0
	m.DoubleText = false
	m.doubleLine = false
}

// at 返回 Ptr+offset 处的字节,越界为 0(对应 Rust MesWin::at)。
func (m *MesWin) at(offset int) byte {
	index := m.Ptr + offset
	if index < 0 || index >= len(m.Buf) {
		return 0
	}
	return m.Buf[index]
}

// charAt 解码 Ptr+offset 处的字符及其字节长度(对应 Rust MesWin::char_at)。
func (m *MesWin) charAt(offset int) (rune, int) {
	index := m.Ptr + offset
	if index < 0 {
		index = 0
	}
	if index > len(m.Buf) {
		index = len(m.Buf)
	}
	return nls.CharAt(m.Buf[index:])
}

// HasPendingText 表示缓冲里还有没打印的字符。
func (m *MesWin) HasPendingText() bool { return m.at(0) != 0 }

// IsEmpty 表示还没打印过任何东西。
func (m *MesWin) IsEmpty() bool { return m.Ptr == 0 }

// selectItem 是一个选择肢条目(对应 Rust SelectItem)。
type selectItem struct {
	text   []byte
	enable int32
	colour int32
	id     int32
}

// Selection 是选择肢的状态机(对应 Rust Selection)。
// 字段不导出:剧本和系统层只通过 System 的方法使用它。
type Selection struct {
	items       []selectItem
	drawn       bool
	old         int32
	finish      int32
	finishCount int32
	finishBase  uint64
	curID       int32
	keySelect   bool
	lastMouse   [2]int32
	// ready 区分"零值"与 Rust 的 Default:
	// System.Sel 是零值字段,而 Rust Default 里 old/last_mouse 是 -1。
	ready bool
}

// ensure 给零值 Selection 补上 Rust Default 的初值。
func (sel *Selection) ensure() {
	if sel.ready {
		return
	}
	sel.old = -1
	sel.lastMouse = [2]int32{-1, -1}
	sel.ready = true
}

// maxSelect 是一屏选择肢的上限(与 Rust MAX_SELECT 一致)。
const maxSelect = 24

// isSymbolRow 判断字符是否落在 Shift-JIS 第 1 行(0x81xx,全角标点与符号)。
func isSymbolRow(character rune) bool {
	code, ok := nls.SjisCode(character)
	return ok && code>>8 == 0x81
}

// hangsAtLineEnd 表示标点可以悬挂在右边界外,开括号不可以。
//
// 0x8165..0x817A 里奇数低位是开括号/引号,把下一字挤到行尾会很难看,
// 所以它们不悬挂(对应 Rust hangs_at_line_end)。
func hangsAtLineEnd(character rune) bool {
	code, ok := nls.SjisCode(character)
	if !ok || code>>8 != 0x81 {
		return false
	}
	low := byte(code)
	return !(low >= 0x65 && low <= 0x7a && low&1 != 0)
}

// ---- 颜色与模式 ---------------------------------------------------------------

// novel 表示书本(NVL_SYSTEM)模式。
func (s *System) novel() bool { return s.Ini().NovelMode != 0 }

// textColour 是正文颜色(#MOJI_COLOR 在颜色表里的项)。
func (s *System) textColour() [3]byte {
	ini := s.Ini()
	index := int(clamp32(ini.FontColor, 0, 15))
	colour := ini.ColorTable[index]
	return [3]byte{
		byte(clamp32(colour[0], 0, 255)),
		byte(clamp32(colour[1], 0, 255)),
		byte(clamp32(colour[2], 0, 255)),
	}
}

// tableColour 取颜色表第 index 项(选择肢的不可选项颜色)。
func (s *System) tableColour(index int32) [3]byte {
	colour := s.Ini().ColorTable[int(clamp32(index, 0, 15))]
	return [3]byte{
		byte(clamp32(colour[0], 0, 255)),
		byte(clamp32(colour[1], 0, 255)),
		byte(clamp32(colour[2], 0, 255)),
	}
}

// shadowColour 是文字阴影色;没有开 #MOJI_KAGE 时为 nil。
func (s *System) shadowColour() *[3]byte {
	ini := s.Ini()
	if ini.Value("MOJI_KAGE") == 0 {
		return nil
	}
	colour := s.tableColour(ini.Value("KAGE_COLOR"))
	return &colour
}

// ---- 窗口几何与边框 -------------------------------------------------------------

// windowRect 是消息窗的当前矩形。
func (s *System) windowRect() pdtmgr.Rect {
	return pdtmgr.NewRect(s.Mes.X1, s.Mes.Y1, s.Mes.X2, s.Mes.Y2)
}

// ensureWaku 保证 WAKUPDT 里有一张边框图(没有 #WAKUPDT 时是纯键色窗口)。
func (s *System) ensureWaku() {
	if s.Gfx.Get(pdtmgr.WakuPDT) != nil {
		return
	}
	waku := buffer.Screen()
	if name := s.Ini().WakuFile; name != "" {
		if image := s.LoadImage(name); image != nil {
			waku.CopyImage(image)
			s.Gfx.Set(pdtmgr.WakuPDT, waku)
			return
		}
	}
	// 没有边框图:整个区域都是(可着色的)键色。
	for i := range waku.RGB {
		waku.RGB[i] = 0
	}
	s.Gfx.Set(pdtmgr.WakuPDT, waku)
}

// wakuKey 是边框图的透明键色(左上角像素)。
func (s *System) wakuKey() [3]byte {
	if waku := s.Gfx.Get(pdtmgr.WakuPDT); waku != nil {
		return waku.Pixel(0)
	}
	return [3]byte{0, 0, 0}
}

// ---- 0x04:消息窗 ---------------------------------------------------------------

// MesSetup 重建 MESWINPDT 里的窗口图(对应 Rust mes_setup)。
//
// 九宫格拼接:四角与四边从 WAKUPDT 的花纹里取块,中间填键色,再按
// #WINDOW_ATTR_AREA 给"纸面"区域上色并写掩码。掩码不是 alpha 而是
// "不透明度":128 表示半透明,合成时用乘法(见 MesDrawWaku)。
func (s *System) MesSetup(style int32) {
	redraw := s.Mes.Shown
	redrawIcon := s.Mes.iconShown
	s.Mes.Style = style
	hadWaku := s.Gfx.Get(pdtmgr.WakuPDT) != nil
	if hadWaku && !s.novel() {
		s.MesHide()
	}
	s.ensureWaku()
	if s.novel() {
		if redraw {
			s.Gfx.Copy(pdtmgr.Full(), int32(pdtmgr.MesWinPDT), 0, 0, 0, 0)
			if s.Sel.drawn {
				s.Sel.drawn = false
			} else {
				s.MesResetPos()
				s.MesPrintAll()
			}
		} else {
			s.Mes.Shown = false
			s.Mes.iconShown = false
		}
		return
	}
	pattern := style - 1
	if s.Mes.StyleForce != 0 {
		pattern = s.Mes.StyleForce
	}
	pattern = clamp32(pattern, 0, 3)

	s.Gfx.Set(pdtmgr.MesWinPDT, buffer.Screen())
	s.Gfx.FillRect(pdtmgr.Full(), int32(pdtmgr.MesWinPDT), [3]int32{255, 255, 255})
	ini := s.Ini()
	fontX, fontY := ini.FontX, ini.FontY
	columns := ini.MesX
	if !s.Mes.SubWindow {
		columns = ini.MesX + 1
	}
	maxX := ini.WinX + ((columns*fontX*2 + 31) & 0xfff0)
	maxY := ini.WinY + ((ini.MesY*fontY + 31) & 0xfff0)
	x1, y1 := ini.WinX, ini.WinY
	if maxX > 639 {
		x1 -= maxX - 640
		maxX = 640
	}
	if maxY > 479 {
		y1 -= maxY - 480
		maxY = 480
	}
	s.Mes.X1, s.Mes.Y1, s.Mes.X2, s.Mes.Y2 = x1, y1, maxX-1, maxY-1

	base := pattern * 100
	waku := int32(pdtmgr.WakuPDT)
	target := int32(pdtmgr.MesWinPDT)
	copyRect := func(sx1, sy1, sx2, sy2, dx, dy int32) {
		s.Gfx.Copy(pdtmgr.NewRect(sx1, sy1, sx2, sy2), waku, dx, dy, target, 0)
	}
	copyRect(8, 8+base, 39, 31+base, x1, y1)
	copyRect(8, 48+base, 39, 71+base, x1, maxY-24)
	for x := x1 + 32; x < maxX-32; x++ {
		copyRect(40, 8+base, 40, 31+base, x, y1)
		copyRect(40, 48+base, 40, 71+base, x, maxY-24)
	}
	right := x1 + 32 + max32(maxX-x1-64, 0)
	copyRect(88, 8+base, 119, 31+base, right, y1)
	copyRect(88, 48+base, 119, 71+base, right, maxY-24)
	for y := y1 + 24; y < maxY-24; y++ {
		copyRect(8, 32+base, 39, 32+base, x1, y)
		copyRect(88, 32+base, 119, 32+base, maxX-32, y)
	}
	key := s.wakuKey()
	s.Gfx.FillRect(
		pdtmgr.NewRect(x1+8, y1+8, maxX-8, maxY-8),
		target,
		[3]int32{int32(key[0]), int32(key[1]), int32(key[2])},
	)

	// 纸面上色:只有落在 #WINDOW_ATTR_AREA 里的键色像素才变成窗口色;
	// 边框像素保持原样并记全不透明。
	area := s.Ini().WinAttrArea
	winColour := s.Ini().WinColor
	tint := [3]byte{
		byte(clamp32(winColour[0], 0, 255)),
		byte(clamp32(winColour[1], 0, 255)),
		byte(clamp32(winColour[2], 0, 255)),
	}
	opaque := s.Ini().WinColorFlag != 0
	window := s.Gfx.Get(pdtmgr.MesWinPDT)
	for i := range window.Mask {
		window.Mask[i] = 0
	}
	for y := max32(y1, 0); y < min(maxY, int32(buffer.Avg32Height)); y++ {
		for x := max32(x1, 0); x < min(maxX, int32(buffer.Avg32Width)); x++ {
			at := window.At(x, y)
			if window.Pixel(at) != key {
				window.Mask[at] = 255
				continue
			}
			if x >= x1+area[0] && y >= y1+area[1] && x < maxX-area[2] && y < maxY-area[3] {
				window.SetPixel(at, tint)
				if opaque {
					window.Mask[at] = 255
				} else {
					window.Mask[at] = 128
				}
			}
		}
	}
	if redraw {
		s.MesDraw()
		if s.Sel.drawn {
			s.Sel.drawn = false
		} else {
			s.MesResetPos()
			s.MesPrintAll()
			if redrawIcon {
				s.MesDrawIcon(0)
			}
		}
	} else {
		s.Mes.Shown = false
		s.Mes.iconShown = false
	}
}

// MesDrawWaku 把窗口合成到背后的屏幕上(对应 Rust mes_draw_waku)。
//
// 掩码 128 的半透明是乘法而不是 alpha 插值:AVG32 的颜色已经按掩码预乘,
// 原版的半透明窗口就是把前景色乘上背景色再除以 256。掩码 0 露出背景,
// 255 直接覆盖。
func (s *System) MesDrawWaku() {
	rect := s.windowRect()
	window := s.Gfx.Get(pdtmgr.MesWinPDT)
	backup := s.Gfx.Get(pdtmgr.BackupPDT)
	if window == nil || backup == nil {
		return
	}
	display := s.Gfx.Display()
	for y := max32(rect.Y1, 0); y <= min(rect.Y2, int32(buffer.Avg32Height-1)); y++ {
		for x := max32(rect.X1, 0); x <= min(rect.X2, int32(buffer.Avg32Width-1)); x++ {
			at := display.At(x, y)
			mask := window.Mask[at]
			back := backup.Pixel(at)
			var colour [3]byte
			switch mask {
			case 0:
				colour = back
			case 255:
				colour = window.Pixel(at)
			default:
				front := window.Pixel(at)
				for channel := 0; channel < 3; channel++ {
					colour[channel] = byte((uint32(front[channel]) * uint32(back[channel])) >> 8)
				}
			}
			display.SetPixel(at, colour)
		}
	}
	s.Gfx.Present(rect)
}

// MesDraw 显示窗口(对应 Rust mes_draw)。
func (s *System) MesDraw() {
	if s.Mes.Shown {
		return
	}
	s.PlaySE(2)
	s.Mes.Shown = true
	s.Mes.iconShown = false
	if s.novel() {
		s.Gfx.AllCopy(0, int32(pdtmgr.BackupPDT), 0)
		s.Gfx.AllCopy(int32(pdtmgr.BackupPDT), int32(pdtmgr.MesWinPDT), 0)
		s.Gfx.ColorMask(pdtmgr.Full(), int32(pdtmgr.MesWinPDT), s.Ini().WinColor)
		s.WindowEffect = effect.Effect{
			Sx2:      639,
			Sy2:      479,
			Cmd:      4,
			SrcPdt:   int32(pdtmgr.MesWinPDT),
			DstPdt:   0,
			StepTime: uint32(max32(s.Ini().DefaultFadeTime, 0)),
			PrevTime: s.Now(),
		}
	} else {
		rect := s.windowRect()
		s.Gfx.Copy(rect, 0, rect.X1, rect.Y1, int32(pdtmgr.BackupPDT), 0)
		s.MesDrawWaku()
	}
}

// MesHide 隐藏窗口(对应 Rust mes_hide)。
func (s *System) MesHide() {
	if !s.Mes.Shown {
		return
	}
	s.Mes.Shown = false
	s.Mes.iconShown = false
	if s.novel() {
		s.WindowEffect = effect.Effect{
			Sx2:      639,
			Sy2:      479,
			Cmd:      4,
			SrcPdt:   int32(pdtmgr.BackupPDT),
			DstPdt:   0,
			StepTime: uint32(max32(s.Ini().DefaultFadeTime, 0)),
			PrevTime: s.Now(),
		}
	} else {
		rect := s.windowRect()
		s.Gfx.Copy(rect, int32(pdtmgr.BackupPDT), rect.X1, rect.Y1, 0, 0)
	}
}

// MesHideTemp 是玩家"暂时隐藏窗口"的开关(对应 Rust mes_hide_temp)。
func (s *System) MesHideTemp() {
	if !s.Mes.Shown {
		return
	}
	if s.novel() {
		s.Gfx.AllCopy(int32(pdtmgr.BackupPDT), 0, 0)
	} else {
		rect := s.windowRect()
		s.Gfx.Copy(rect, int32(pdtmgr.BackupPDT), rect.X1, rect.Y1, 0, 0)
	}
}

// MesClear 清掉当前消息(对应 Rust mes_clear)。
func (s *System) MesClear() {
	page := s.Mes.Buf
	s.Mes.Buf = nil
	s.RecordBacklog(page)
	s.Mes.Ptr = 0
	s.Mes.CurX = 0
	s.Mes.CurY = 0
	s.Mes.indentFlag = 0
	s.Mes.indent = 0
	s.Mes.iconShown = false
	s.Mes.doubleLine = false
	s.redrawWindowBackground()
}

// redrawWindowBackground 重画窗口底下的画面(对应 Rust redraw_window_background)。
func (s *System) redrawWindowBackground() {
	if !s.Mes.Shown {
		return
	}
	if s.novel() {
		s.Gfx.Copy(pdtmgr.Full(), int32(pdtmgr.MesWinPDT), 0, 0, 0, 0)
	} else {
		s.MesDrawWaku()
	}
}

// MesClearWindow 是同一条消息里的翻页(对应 Rust mes_clear_window)。
func (s *System) MesClearWindow() {
	end := min(s.Mes.Ptr, len(s.Mes.Buf))
	if end < 0 {
		end = 0
	}
	// 先快照再改写同一块底层数组,否则 rest 会被记录历史的逻辑影响。
	shown := append([]byte(nil), s.Mes.Buf[:end]...)
	s.RecordBacklog(shown)
	rest := append([]byte(nil), s.Mes.Buf[end:]...)
	s.Mes.Buf = rest
	s.Mes.Ptr = 0
	s.Mes.CurX = s.Mes.indent
	s.Mes.CurY = 0
	s.Mes.iconShown = false
	s.Mes.doubleLine = false
	s.redrawWindowBackground()
}

// MesSet 追加一个文本包(对应 Rust mes_set)。
//
// 0xFE 是半角包,0xFF 是全角包(其中的 `＊Ａ` 换成角色名、`＊００` 换成
// 外字编号),其余类型只记下标记字节。包尾的 NUL 截断。
func (s *System) MesSet(packet []byte) {
	s.Mouse.StartPdtDraw()
	if len(packet) == 0 {
		return
	}
	kind := packet[0]
	text := packet[1:]
	end := len(text)
	for i, b := range text {
		if b == 0 {
			end = i
			break
		}
	}
	text = text[:end]
	s.Mes.Buf = append(s.Mes.Buf, kind)
	switch kind {
	case 0xfe:
		s.Mes.Buf = append(s.Mes.Buf, text...)
	case 0xff:
		rest := func(at int) []byte {
			if at < 0 || at > len(text) {
				return nil
			}
			return text[at:]
		}
		at := 0
		for at < len(text) {
			character, length := nls.CharAt(rest(at))
			if length < 1 {
				length = 1
			}
			if character == '＊' {
				// `＊` + 全角字母/数字。
				code, codeLength := nls.CharAt(rest(at + length))
				if code >= '０' && code <= '９' {
					ones, onesLength := nls.CharAt(rest(at + length + codeLength))
					tens := int32(code - '０')
					onesValue := int32(0)
					if ones >= '０' && ones <= '９' {
						onesValue = int32(ones - '０')
					}
					s.Mes.Buf = append(s.Mes.Buf, text[at:min(at+length, len(text))]...)
					s.Mes.Buf = append(s.Mes.Buf, byte(clamp32(tens*10+onesValue, 0, 255)))
					at += length + codeLength + onesLength
				} else {
					name := s.Name(int32(code) - int32('Ａ'))
					s.Mes.Buf = append(s.Mes.Buf, name...)
					at += length + codeLength
				}
			} else {
				s.Mes.Buf = append(s.Mes.Buf, text[at:min(at+length, len(text))]...)
				at += length
			}
		}
	}
	s.Mes.curTime = s.Now()
}

// MesResetPos 从头开始排版(对应 Rust mes_reset_pos)。
func (s *System) MesResetPos() {
	s.Mes.Ptr = 0
	s.Mes.CurX = 0
	s.Mes.CurY = 0
	s.Mes.indentFlag = 0
	s.Mes.indent = 0
	s.Mes.DoubleText = false
	s.Mes.doubleLine = false
}

// newLine 换行到列 to,双倍行高的行要额外跳一行(对应 Rust new_line)。
func (s *System) newLine(to int32) {
	s.Mes.CurX = to
	s.Mes.CurY++
	if s.Mes.doubleLine {
		s.Mes.CurY++
		s.Mes.doubleLine = false
	}
}

// mesPutChar 排版并画出下一个字符(对应 Rust mes_put_char)。
//
// 先处理控制字节和【】「」缩进状态,再决定是否折行,最后按格子算坐标。
func (s *System) mesPutChar() {
	if s.novel() {
		s.mesPutCharNovel()
		return
	}
	specialIndent := int32(0)
layout:
	for {
		switch s.Mes.at(0) {
		case 0:
			return
		case 0x0d:
			s.Mes.Ptr++
			s.newLine(s.Mes.indent)
			return
		case 0xfe:
			s.Mes.hankaku = true
			s.Mes.Ptr++
			continue
		case 0xff:
			s.Mes.hankaku = false
			s.Mes.Ptr++
			continue
		}
		character, length := s.Mes.charAt(0)
		switch character {
		case '【':
			// 名字标记:回到行首,不缩进。
			s.Mes.indentFlag = 0
			s.Mes.indent = 0
			s.Mes.CurX = 0
			s.Mes.Ptr += length
		case '】':
			// 后面跟的全角空格决定缩进列。
			if next, _ := s.Mes.charAt(length); next == '\u3000' {
				s.Mes.indent = s.Mes.CurX
				s.Mes.indentFlag = 1
				step := length
				for {
					space, spaceLength := s.Mes.charAt(step)
					if space != '\u3000' {
						break
					}
					s.Mes.Ptr += step
					s.Mes.indent += 2
					step = spaceLength
				}
			} else {
				s.Mes.indentFlag = 0
				s.Mes.Ptr += length
			}
		case '「', '『':
			if s.Mes.indentFlag == 0 {
				s.Mes.indent = s.Mes.CurX + 2
			}
			s.Mes.indentFlag++
			break layout
		case '」', '』':
			s.Mes.indentFlag--
			if s.Mes.indentFlag <= 0 {
				specialIndent = s.Mes.indent
				s.Mes.indent = 0
			}
			break layout
		default:
			if s.Mes.indentFlag == 0 {
				s.Mes.indentFlag = 99
			}
			break layout
		}
	}

	ini := s.Ini()
	mesX, mesY := ini.MesX, ini.MesY
	fontX, fontY, fontSize := ini.FontX, ini.FontY, ini.FontSize
	// 行尾留两格:标点可以悬挂,开括号不行(见 hangsAtLineEnd)。
	if s.Mes.CurX >= mesX*2-2 {
		character, _ := s.Mes.charAt(0)
		wrap := s.Mes.CurX >= mesX*2 || !hangsAtLineEnd(character)
		if wrap {
			to := s.Mes.indent
			if specialIndent != 0 {
				to = specialIndent
			}
			s.newLine(to)
			if s.Mes.CurY == mesY {
				return
			}
		}
	}
	x1, y1, x2, y2 := s.Mes.X1, s.Mes.Y1, s.Mes.X2, s.Mes.Y2
	x := s.Mes.CurX*fontX + x1 + (fontSize-fontX*2)/2 + (x2-x1-fontX*mesX*2+fontX)/2
	y := y1 + s.Mes.CurY*fontY + fontSize + (y2-y1-fontY*mesY)/2
	size := fontSize
	if s.Mes.DoubleText {
		size = fontSize * 2
		y += fontY
		s.Mes.doubleLine = true
	}
	colour := s.textColour()
	character, length := s.Mes.charAt(0)
	if s.Mes.hankaku && length == 1 {
		s.drawTextChar(x, y, character, size, colour)
		s.Mes.Ptr++
		if s.Mes.DoubleText {
			s.Mes.CurX += 2
		} else {
			s.Mes.CurX++
		}
	} else if character == '＊' {
		// 外字:字符后面的一个字节是 #EXFONT_N 里的编号。
		x = s.Mes.CurX*fontX + x1 + (fontSize-fontX*2)/2 + (x2-x1-fontX*mesX*2+fontX)/2
		y = y1 + s.Mes.CurY*fontY + (y2-y1-fontY*mesY)/2
		glyph := int32(s.Mes.at(length))
		s.putExfont(x, y, glyph)
		s.Mes.Ptr += length + 1
		s.Mes.CurX += 2
	} else {
		s.drawTextChar(x, y, character, size, colour)
		if length < 1 {
			length = 1
		}
		s.Mes.Ptr += length
		if s.Mes.DoubleText {
			s.Mes.CurX += 4
		} else {
			s.Mes.CurX += 2
		}
	}
}

// mesPutCharNovel 是书本模式的排版(对应 Rust mes_put_char_novel)。
func (s *System) mesPutCharNovel() {
	ini := s.Ini()
	mesX, mesY := ini.MesX, ini.MesY
	fontX, fontY := ini.FontX, ini.FontY
	winX, winY := ini.WinX, ini.WinY
	if s.Mes.CurY >= mesY {
		return
	}
layout:
	for {
		switch s.Mes.at(0) {
		case 0:
			return
		case 0x0d:
			s.Mes.Ptr++
			s.Mes.CurX = s.Mes.indent
			s.Mes.CurY++
			return
		case 0xff, 0xfe:
			// 书本模式不分半角/全角,标记字节只跳过。
			s.Mes.hankaku = false
			s.Mes.Ptr++
			continue
		}
		character, length := s.Mes.charAt(0)
		switch character {
		case '【':
			s.Mes.indentFlag = 0
			s.Mes.indent = 0
			s.Mes.CurX = 0
			s.Mes.Ptr += length
		case '】':
			s.Mes.indentFlag = 1000
			s.Mes.Ptr += length
		case '「', '『':
			if s.Mes.indentFlag == 1000 {
				s.Mes.indent = s.Mes.CurX
			}
			s.Mes.indentFlag++
			break layout
		case '」', '』':
			s.Mes.indentFlag--
			if s.Mes.indentFlag <= 0 {
				s.Mes.indent = 0
			} else if s.Mes.indentFlag == 1000 {
				s.Mes.indent = 0
				s.Mes.indentFlag = 0
			}
			break layout
		default:
			if s.Mes.indentFlag == 0 {
				s.Mes.indentFlag = 99
			}
			break layout
		}
	}
	character, length := s.Mes.charAt(0)
	if s.Mes.CurX >= mesX*2-2 {
		next, _ := s.Mes.charAt(length)
		wrap := s.Mes.CurX >= mesX*2 || !hangsAtLineEnd(character) || isSymbolRow(next)
		if wrap {
			s.Mes.CurX = s.Mes.indent
			s.Mes.CurY++
			if s.Mes.CurY >= mesY {
				return
			}
		}
	}
	x := s.Mes.CurX*fontX + winX
	y := s.Mes.CurY*fontY + winY
	s.putNovelChar(x, y, character)
	if length < 1 {
		length = 1
	}
	s.Mes.Ptr += length
	s.Mes.CurX += 2
	// 原版在字后紧跟换行时立刻吃掉落行,避免下一拍重复处理。
	if s.Mes.at(0) == 0x0d {
		s.Mes.CurX = 0
		s.Mes.CurY++
		s.Mes.Ptr++
		s.Mes.indentFlag = 0
		s.Mes.indent = 0
	}
}

// putNovelChar 还原 FN.DAT 的 24×24 字模。字模以反向覆盖度存储，
// 先在右下方压暗底图，再按正文颜色合成原位字形。
func (s *System) putNovelChar(x, y int32, character rune) {
	ini := s.Ini()
	colour := s.textColour()
	var glyph []byte
	if s.NovelFont != nil {
		if code, ok := nls.SjisCode(character); ok {
			glyph = s.NovelFont.Glyph(code)
		}
	}
	if glyph == nil {
		size := ini.FontSize
		s.drawChar(0, x+2, y+size+2, character, size, [3]byte{0, 0, 0})
		s.drawChar(0, x, y+size, character, size, colour)
		return
	}

	display := s.Gfx.Display()
	for pass := 0; pass < 2; pass++ {
		offset := int32(0)
		if pass == 0 {
			offset = 2
		}
		for row := int32(0); row < 24; row++ {
			for col := int32(0); col < 24; col++ {
				px, py := x+col+offset, y+row+offset
				if !display.Contains(px, py) {
					continue
				}
				packed := glyph[row*12+col/2]
				nibble := (packed >> (4 * (col & 1))) & 0x0f
				value := int32(nibble) * 17
				at := display.At(px, py)
				pixel := display.Pixel(at)
				for channel, base := range pixel {
					component := int32(base)
					if pass == 0 {
						component -= (component * (256 - value)) >> 8
					} else {
						component += ((int32(colour[channel])+1-component)*(255-value)) >> 8
					}
					pixel[channel] = byte(clamp32(component, 0, 255))
				}
				display.SetPixel(at, pixel)
			}
		}
	}
	s.Gfx.Present(pdtmgr.NewRect(x, y, x+ini.FontX*2+1, y+ini.FontY+1))
}

// putExfont 画一个 EXFONT 外字(对应 Rust put_exfont)。
//
// 外字是真正的图像,不能变成文字 run:两遍叠加,先按字形覆盖度压暗背景
// 造出阴影,再往文字颜色上提。
func (s *System) putExfont(x, y, index int32) {
	ini := s.Ini()
	width, height := ini.ExfontX, ini.ExfontY
	columns := max32(ini.ExfontMaxX, 1)
	size := ini.FontSize
	textColour := s.textColour()
	colour := [3]int32{int32(textColour[0]), int32(textColour[1]), int32(textColour[2])}
	font := s.Gfx.Get(pdtmgr.ExFontPDT)
	if font == nil {
		return
	}
	gx := (index % columns) * width
	gy := (index / columns) * height
	display := s.Gfx.Display()
	for pass := int32(0); pass < 2; pass++ {
		ox, oy, w, h := int32(2), int32(2), size, size
		if pass != 0 {
			ox, oy, w, h = 1, 1, width, height
		}
		for row := int32(0); row < h; row++ {
			for column := int32(0); column < w; column++ {
				sx, sy := gx+column, gy+row
				px, py := x+ox+column, y+oy+row
				if !font.Contains(sx, sy) || !display.Contains(px, py) {
					continue
				}
				source := font.Pixel(font.At(sx, sy))
				if source == [3]byte{0, 0, 0} {
					continue
				}
				at := display.At(px, py)
				pixel := display.Pixel(at)
				values := [3]int32{int32(pixel[0]), int32(pixel[1]), int32(pixel[2])}
				for channel := int32(0); channel < 3; channel++ {
					weight := int32(source[2-channel])
					if pass == 0 {
						values[channel] -= (values[channel] * weight) >> 8
					} else {
						values[channel] += ((colour[channel] + 1 - values[channel]) * weight) >> 8
					}
				}
				display.SetPixel(at, [3]byte{
					byte(clamp32(values[0], 0, 255)),
					byte(clamp32(values[1], 0, 255)),
					byte(clamp32(values[2], 0, 255)),
				})
			}
		}
	}
}

// MesPrintAll 一次打印完当前消息(对应 Rust mes_print_all)。
// 返回 0 表示打完,-1 表示整页已满,1 表示还有内容。
func (s *System) MesPrintAll() int32 {
	if !s.Mes.HasPendingText() {
		return 0
	}
	if !s.Mes.Shown {
		s.MesDraw()
		if s.novel() {
			s.Mes.redraw = true
		}
		return 1
	}
	if s.novel() && s.Mes.redraw {
		s.Mes.redraw = false
		s.MesResetPos()
	}
	result := int32(1)
	for s.Mes.HasPendingText() {
		s.mesPutChar()
		if !s.Mes.HasPendingText() {
			result = 0
			break
		}
		if s.Mes.CurY >= s.Ini().MesY {
			result = -1
			break
		}
	}
	s.Gfx.Present(s.windowRect())
	return result
}

// MesPrint 按 #MSG_SPEED 逐字打印(对应 Rust mes_print)。
func (s *System) MesPrint() int32 {
	if s.Ini().MesWait == 0 {
		return s.MesPrintAll()
	}
	if !s.Mes.HasPendingText() {
		return 0
	}
	now := s.Now()
	elapsed := uint64(0)
	if now >= s.Mes.curTime {
		elapsed = now - s.Mes.curTime
	}
	if elapsed < uint64(s.Ini().MesWait) {
		return 1
	}
	s.Mes.curTime = now
	if !s.Mes.Shown {
		s.MesDraw()
		if s.novel() {
			s.Mes.redraw = true
		}
		return 1
	}
	if s.novel() && s.Mes.redraw {
		s.Mes.redraw = false
		// 只保留已打印的前缀重画一遍,之后再恢复完整缓冲。
		saved := s.Mes.Buf
		end := min(max(s.Mes.Ptr, 0), len(saved))
		s.Mes.Buf = append([]byte(nil), saved[:end]...)
		s.MesResetPos()
		s.MesPrintAll()
		s.Mes.Buf = saved
	}
	s.mesPutChar()
	s.Gfx.Present(s.windowRect())
	if !s.Mes.HasPendingText() {
		return 0
	}
	if s.Mes.CurY >= s.Ini().MesY {
		return -1
	}
	return 1
}

// ChangeFontColor 改正文颜色(0x14:xx,对应 Rust change_font_color)。
func (s *System) ChangeFontColor(colour int32) {
	s.IniMut().FontColor = colour
}

// ChangeWindowStyle 强制窗口花纹(对应 Rust change_window_style)。
func (s *System) ChangeWindowStyle(style int32) {
	s.Mes.StyleForce = style
	s.MesSetup(s.Mes.Style)
}

// MesDrawIcon 画"点击继续"图标(对应 Rust mes_draw_icon)。
func (s *System) MesDrawIcon(kind int32) {
	if !s.Mes.Shown {
		return
	}
	ini := s.Ini()
	if s.novel() {
		x, y := s.Mes.CurX, s.Mes.CurY
		if x >= ini.MesX*2 {
			x = 0
			y++
		}
		s.drawNovelIcon(x*ini.FontX+ini.WinX, y*ini.FontY+ini.WinY, kind)
		return
	}
	iconW, iconH := ini.MesIconX, ini.MesIconY
	wait := ini.MesIconWait
	count := max32(ini.MesIconCount, 1)
	ix, iy := s.Mes.X2-iconW-7, s.Mes.Y2-iconH-7
	now := s.Now()
	if !s.Mes.iconShown {
		// 图标底下保留边框图右下角的花纹,并吃掉图标出现前的点击。
		s.Gfx.Copy(
			pdtmgr.NewRect(ix, iy, s.Mes.X2-8, s.Mes.Y2-8),
			0,
			640-iconW,
			480-iconH,
			int32(pdtmgr.WakuPDT),
			0,
		)
		s.Mes.iconShown = true
		s.Mes.iconBase = now
		s.Mouse.Button(now)
	}
	if now < s.Mes.iconBase+uint64(max32(wait, 0)) {
		return
	}
	s.Mes.iconBase = now
	waku := s.Gfx.Get(pdtmgr.WakuPDT)
	if waku == nil {
		return
	}
	key := waku.Pixel(0)
	display := s.Gfx.Display()
	for y := int32(0); y < iconH; y++ {
		for x := int32(0); x < iconW; x++ {
			sx, sy := 160+s.Mes.icon*iconW+x, 8+y
			bx, by := 640-iconW+x, 480-iconH+y
			dx, dy := ix+x, iy+y
			if !waku.Contains(sx, sy) || !waku.Contains(bx, by) || !display.Contains(dx, dy) {
				continue
			}
			source := waku.Pixel(waku.At(sx, sy))
			colour := waku.Pixel(waku.At(bx, by))
			if source != key {
				colour = source
			}
			display.SetPixel(display.At(dx, dy), colour)
		}
	}
	s.Gfx.Present(pdtmgr.NewRect(ix, iy, s.Mes.X2-8, s.Mes.Y2-8))
	s.Mes.icon = (s.Mes.icon + 1) % count
}

// drawNovelIcon 画书本模式的点击图标(对应 Rust draw_novel_icon)。
func (s *System) drawNovelIcon(x, y, kind int32) {
	if !s.Mes.Shown {
		return
	}
	now := s.Now()
	wait := uint64(max32(s.Ini().MesIconWait, 0))
	if !s.Mes.iconShown {
		s.Mes.iconShown = true
		if now >= wait {
			s.Mes.iconBase = now - wait
		} else {
			s.Mes.iconBase = 0
		}
	}
	if now < s.Mes.iconBase+wait {
		return
	}
	s.Mes.iconBase = now
	waku := s.Gfx.Get(pdtmgr.WakuPDT)
	back := s.Gfx.Get(pdtmgr.MesWinPDT)
	if waku == nil || back == nil {
		return
	}
	key := waku.Pixel(0)
	display := s.Gfx.Display()
	for row := int32(0); row < 24; row++ {
		for column := int32(0); column < 32; column++ {
			sx, sy := 160+s.Mes.icon*32+column, kind*48+48+row
			dx, dy := x+column, y+row
			if !waku.Contains(sx, sy) || !display.Contains(dx, dy) {
				continue
			}
			source := waku.Pixel(waku.At(sx, sy))
			colour := source
			if source == key {
				colour = back.Pixel(back.At(dx, dy))
			}
			display.SetPixel(display.At(dx, dy), colour)
		}
	}
	s.Gfx.Present(pdtmgr.NewRect(x, y, x+31, y+23))
	s.Mes.icon = (s.Mes.icon + 1) % 8
}

// MesHideIcon 去掉点击图标(对应 Rust mes_hide_icon)。
func (s *System) MesHideIcon() {
	if !(s.Mes.iconShown && s.Mes.Shown) {
		return
	}
	s.Mes.iconShown = false
	ini := s.Ini()
	if s.novel() {
		x, y := s.Mes.CurX, s.Mes.CurY
		if x >= ini.MesX*2 {
			x = 0
			y++
		}
		px, py := x*ini.FontX+ini.WinX, y*ini.FontY+ini.WinY
		s.Gfx.Copy(pdtmgr.NewRect(px, py, px+31, py+23), int32(pdtmgr.MesWinPDT), px, py, 0, 0)
	} else {
		w, h := ini.MesIconX, ini.MesIconY
		s.Gfx.Copy(
			pdtmgr.NewRect(640-w, 480-h, 639, 479),
			int32(pdtmgr.WakuPDT),
			s.Mes.X2-w-7,
			s.Mes.Y2-h-7,
			0,
			0,
		)
	}
}

// MesLineFeed 是消息里一次点击之后的处理(对应 Rust mes_line_feed)。
// 返回 -1 表示书本模式整页已满。
func (s *System) MesLineFeed() int32 {
	if !s.Mes.Shown {
		return 0
	}
	if s.novel() {
		s.Mes.CurX = 0
		s.Mes.CurY++
		if s.Mes.Ptr < len(s.Mes.Buf) {
			s.Mes.Buf = s.Mes.Buf[:s.Mes.Ptr]
		}
		s.Mes.Buf = append(s.Mes.Buf, 0x0d)
		s.Mes.Ptr++
		s.Mes.indentFlag = 0
		s.Mes.indent = 0
		if s.Mes.CurY >= s.Ini().MesY {
			return -1
		}
	} else {
		page := s.Mes.Buf
		s.Mes.Buf = nil
		s.RecordBacklog(page)
		s.Mes.Ptr = 0
		s.Mes.CurX = 0
		s.Mes.CurY = 0
		s.Mes.indentFlag = 0
		s.Mes.indent = 0
		s.Mes.DoubleText = false
		s.MesDrawWaku()
	}
	return 0
}

// CheckNovelSave 表示现在是不是一个干净的存档点:书本模式只在页尾允许存档。
func (s *System) CheckNovelSave() bool {
	return !s.novel() || s.Mes.IsEmpty()
}

// SetNovelMode 切换书本模式(#NVL_SYSTEM,对应 Rust set_novel_mode)。
func (s *System) SetNovelMode(enabled int32) {
	s.IniMut().NovelMode = enabled
	s.MesSetup(s.Mes.Style)
}

// MesSetPos 改窗口原点(0x31,对应 Rust mes_set_pos)。
func (s *System) MesSetPos(x, y int32) {
	if x != 0 || y != 0 {
		s.MesHide()
		s.IniMut().WinX = x
		s.IniMut().WinY = y
		s.MesSetup(s.Mes.Style)
	}
}

// MesSetSize 改消息窗行列数(0x31,对应 Rust mes_set_size)。
func (s *System) MesSetSize(width, height int32) {
	s.MesHide()
	s.IniMut().MesX = width
	s.IniMut().MesY = height
	s.MesSetup(s.Mes.Style)
}

// SetFontSize 改字格大小(对应 Rust set_font_size)。
func (s *System) SetFontSize(width, height int32) {
	s.IniMut().FontX = width
	s.IniMut().FontY = height
	s.MesSetup(s.Mes.Style)
}

// SetWindowColour 改窗口色与不透明标志(0x32,对应 Rust set_window_colour)。
func (s *System) SetWindowColour(flag int32, colour [3]int32) {
	s.IniMut().WinColorFlag = flag
	s.IniMut().WinColor = colour
	s.MesSetup(s.Mes.Style)
}

// ---- 选择肢 ---------------------------------------------------------------------

// SelectAddItem 增加一个选择肢(对应 Rust select_add_item)。
// enable:1 可选,0 显示但不可选,-1 隐藏(仍占编号)。
func (s *System) SelectAddItem(text []byte, enable, colour int32) {
	s.Sel.curID++
	if enable == -1 || len(s.Sel.items) >= maxSelect {
		return
	}
	var item []byte
	at := 0
	for at < len(text) && text[at] != 0 {
		character, length := nls.CharAt(text[at:])
		if length < 1 {
			length = 1
		}
		if character == '＊' {
			letter, letterLength := nls.CharAt(text[min(at+length, len(text)):])
			index := int32(0)
			if letter != 0 {
				index = int32(letter) - int32('Ａ')
			}
			item = append(item, s.Name(index)...)
			at += length + letterLength
		} else {
			item = append(item, text[at:min(at+length, len(text))]...)
			at += length
		}
	}
	s.Sel.items = append(s.Sel.items, selectItem{text: item, enable: enable, colour: colour, id: s.Sel.curID})
	s.Sel.drawn = false
}

// SelectSubWindowSetup 为选择肢临时改窗口尺寸(对应 Rust select_sub_window_setup)。
func (s *System) SelectSubWindowSetup() {
	if !s.novel() {
		s.MesHide()
	}
	ini := s.Ini()
	s.Mes.savedGeometry = [4]int32{ini.MesX, ini.MesY, ini.WinX, ini.WinY}
	s.Mes.hasSavedGeometry = true
	longest := ini.SubWinMin
	for _, item := range s.Sel.items {
		if length := int32(len(item.text)); length > longest {
			longest = length
		}
	}
	count := int32(len(s.Sel.items))
	subX, subY := ini.SubWinX, ini.SubWinY
	mutable := s.IniMut()
	mutable.MesX = (longest + 1) / 2
	mutable.MesY = max32(count, 1)
	mutable.WinX = subX
	mutable.WinY = subY
	s.Mes.SubWindow = true
	s.MesSetup(s.Mes.Style)
}

// SelectSubWindowClose 恢复选择肢前的窗口尺寸(对应 Rust select_sub_window_close)。
func (s *System) SelectSubWindowClose() {
	if !s.novel() {
		s.MesHide()
	}
	if s.Mes.hasSavedGeometry {
		geometry := s.Mes.savedGeometry
		s.Mes.hasSavedGeometry = false
		mutable := s.IniMut()
		mutable.MesX = geometry[0]
		mutable.MesY = geometry[1]
		mutable.WinX = geometry[2]
		mutable.WinY = geometry[3]
	}
	s.Mes.SubWindow = false
	s.MesSetup(s.Mes.Style)
}

// selectGeometry 是选择肢文字区的 (左, 右, 顶)。
func (s *System) selectGeometry() (int32, int32, int32) {
	ini := s.Ini()
	x1, y1, x2, y2 := s.Mes.X1, s.Mes.Y1, s.Mes.X2, s.Mes.Y2
	left := x1 + (ini.FontSize-ini.FontX*2)/2 + (x2-x1-ini.FontX*ini.MesX*2)/2
	right := left + ini.MesX*2*ini.FontX - (ini.FontSize-ini.FontX*2)/2
	top := y1 + (ini.FontSize-ini.FontY)/2 + 4 + (y2-y1-ini.FontY*ini.MesY)/2
	return left, right, top
}

// selectRowRect 是第 index 个选择肢的高亮矩形。
//
// 条目比行数多时排成两列:右列从水平中线开始,行号取模。
func (s *System) selectRowRect(index int32) pdtmgr.Rect {
	ini := s.Ini()
	left, right, top := s.selectGeometry()
	half := (s.Mes.X2 - s.Mes.X1) >> 1
	rows := max32(ini.MesY, 1)
	row := index
	if int32(len(s.Sel.items)) > rows {
		if index >= rows {
			left += half
		} else {
			right -= half - 1
		}
		row = index % rows
	}
	return pdtmgr.NewRect(
		left,
		row*ini.FontY+top,
		right-1,
		(row+1)*ini.FontY+top-1,
	)
}

// invertRow 同时反色选项文字与背景。
func (s *System) invertRow(index int32) {
	s.Gfx.Invert(s.selectRowRect(index), 0)
}

// Select 推进选择肢状态机(对应 Rust select)。
// 返回 -1 表示还在选择,否则返回被选项的 id(隐藏条目也占编号)。
func (s *System) Select() int32 {
	s.Sel.ensure()
	if s.novel() {
		return s.selectNovel()
	}
	if s.Sel.finish != 0 {
		return s.selectFinish()
	}
	if len(s.Sel.items) == 0 {
		return 0
	}
	iniRows := max32(s.Ini().MesY, 1)
	if !s.Sel.drawn {
		s.MesDraw()
		s.Sel.drawn = true
		s.Sel.old = -1
		ini := s.Ini()
		fontX, fontY, fontSize, mesX := ini.FontX, ini.FontY, ini.FontSize, ini.MesX
		x1, y1, x2, y2 := s.Mes.X1, s.Mes.Y1, s.Mes.X2, s.Mes.Y2
		baseColour := s.textColour()
		for index, item := range s.Sel.items {
			column := int32(index)
			x := x1 + (fontSize-fontX*2)/2 + (x2-x1-fontX*mesX*2+fontX)/2
			row := column
			if column >= iniRows {
				x += (x2 - x1) >> 1
				row = column % iniRows
			}
			y := y1 + row*fontY + fontSize + (y2-y1-fontY*iniRows)/2
			colour := baseColour
			if item.enable == 0 {
				colour = s.tableColour(item.colour)
			}
			s.drawStringAt(0, x, y, item.text, fontSize, colour, true)
		}
		s.Gfx.Present(s.windowRect())
		now := s.Now()
		s.Mouse.Button(now)
		s.Sel.keySelect = false
	}
	now := s.Now()
	x, y, button := s.Mouse.State(now)
	if x != s.Sel.lastMouse[0] || y != s.Sel.lastMouse[1] {
		s.Sel.lastMouse = [2]int32{x, y}
		s.Sel.keySelect = false
	}
	left, right, top := s.selectGeometry()
	count := int32(len(s.Sel.items))
	choice := int32(-1)
	if s.Sel.keySelect {
		choice = s.Sel.old
	}
	switch s.KeyInput() {
	case 0x1e:
		choice = s.Sel.old
		if s.Sel.old != 0 {
			if s.Sel.old == -1 {
				choice = count - 1
			} else {
				choice = s.Sel.old - 1
			}
			for choice >= 0 && s.Sel.items[choice].enable == 0 {
				choice--
			}
		}
		s.Sel.keySelect = true
	case 0x1f:
		choice = s.Sel.old
		if choice+1 < count {
			for {
				choice++
				if choice >= count {
					choice = -1
					break
				}
				if s.Sel.items[choice].enable != 0 {
					break
				}
			}
		}
		s.Sel.keySelect = true
	}
	fontY := max32(s.Ini().FontY, 1)
	if !s.Sel.keySelect &&
		x >= left && x < right &&
		y >= top && y < fontY*count+top && y < fontY*iniRows+top {
		choice = (y - top) / fontY
		if count > iniRows && x >= ((s.Mes.X2-s.Mes.X1)>>1)+left {
			choice += iniRows
		}
		if choice >= count || s.Sel.items[choice].enable == 0 {
			choice = -1
		}
	}
	if choice != s.Sel.old {
		if s.Sel.old != -1 {
			s.invertRow(s.Sel.old)
		}
		if choice != -1 {
			s.invertRow(choice)
			s.PlaySE(0)
		}
		s.Sel.old = choice
	}
	clicked := button == 0 || (s.Sel.keySelect && s.Mouse.Button(now))
	if clicked && s.Sel.old != -1 {
		s.Mouse.Flush()
		s.Sel.finish = s.Sel.old + 1
		s.Sel.finishCount = 0
		s.Sel.finishBase = now
		s.Sel.old = 0
		s.Sel.drawn = false
		s.PlaySE(1)
	}
	return -1
}

// selectNovel 是书本模式的选择肢(对应 Rust select_novel)。
func (s *System) selectNovel() int32 {
	if s.Sel.finish != 0 {
		return s.selectFinish()
	}
	if len(s.Sel.items) == 0 {
		return 0
	}
	ini := s.Ini()
	winX, winY := ini.WinX, ini.WinY
	fontX, fontY := ini.FontX, max32(ini.FontY, 1)
	if !s.Sel.drawn {
		s.MesDraw()
		if s.WindowEffect.Active() {
			return -1
		}
		s.MesClear()
		s.Sel.drawn = true
		s.Sel.old = 0
		items := append([]selectItem(nil), s.Sel.items...)
		for index, item := range items {
			x := winX
			y := winY + int32(index)*fontY
			at := 0
			for at < len(item.text) {
				character, length := nls.CharAt(item.text[at:])
				if length < 1 {
					length = 1
				}
				at += length
				s.putNovelChar(x, y, character)
				x += fontX * 2
			}
		}
		now := s.Now()
		s.Mouse.Button(now)
		wait := uint64(max32(s.Ini().MesIconWait, 0))
		s.Mes.icon = 0
		if now >= wait {
			s.Mes.iconBase = now - wait
		} else {
			s.Mes.iconBase = 0
		}
		s.drawNovelIcon(winX-32, winY, 2)
		s.Sel.keySelect = false
	}
	now := s.Now()
	x, y, button := s.Mouse.State(now)
	if x != s.Sel.lastMouse[0] || y != s.Sel.lastMouse[1] {
		s.Sel.lastMouse = [2]int32{x, y}
		s.Sel.keySelect = false
	}
	count := int32(len(s.Sel.items))
	choice := s.Sel.old
	switch s.KeyInput() {
	case 0x1e:
		choice = s.Sel.old - 1
		for choice >= 0 && s.Sel.items[choice].enable == 0 {
			choice--
		}
		if choice == -1 {
			choice = s.Sel.old
		}
		s.Sel.keySelect = true
	case 0x1f:
		for {
			choice++
			if choice >= count {
				choice = s.Sel.old
				break
			}
			if s.Sel.items[choice].enable != 0 {
				break
			}
		}
		s.Sel.keySelect = true
	}
	if !s.Sel.keySelect && y >= winY && y < fontY*count+winY {
		choice = (y - winY) / fontY
		if s.Sel.items[choice].enable == 0 {
			choice = s.Sel.old
		}
	}
	if choice != s.Sel.old {
		x1 := winX - 32
		row := s.Sel.old*fontY + winY
		s.Gfx.Copy(pdtmgr.NewRect(x1, row, x1+31, row+23), int32(pdtmgr.MesWinPDT), x1, row, 0, 0)
		s.Sel.old = choice
		s.Mes.icon = 0
		wait := uint64(max32(s.Ini().MesIconWait, 0))
		if now >= wait {
			s.Mes.iconBase = now - wait
		} else {
			s.Mes.iconBase = 0
		}
		s.PlaySE(0)
	}
	clicked := button == 0 || (s.Sel.keySelect && s.Mouse.Button(now))
	if clicked {
		s.Mouse.Flush()
		s.Sel.finish = s.Sel.old + 1
		s.Sel.finishCount = 0
		s.Sel.finishBase = now
		s.Sel.drawn = false
		s.PlaySE(1)
	}
	old := s.Sel.old
	s.drawNovelIcon(winX-32, old*fontY+winY, 2)
	return -1
}

// selectFinish 闪烁被选项,闪完返回它的 id(对应 Rust select_finish)。
func (s *System) selectFinish() int32 {
	s.Sel.curID = 0
	now := s.Now()
	result := int32(-1)
	blink := uint64(max32(s.Ini().SelBlinkTime, 0))
	elapsed := uint64(0)
	if now >= s.Sel.finishBase {
		elapsed = now - s.Sel.finishBase
	}
	if elapsed >= blink || s.CheckSkip() {
		s.Sel.finishBase = now
		if s.novel() {
			ini := s.Ini()
			x1 := ini.WinX - 32
			row := (s.Sel.finish-1)*ini.FontY + ini.WinY
			if s.Sel.finishCount&1 != 0 {
				wait := uint64(max32(s.Ini().MesIconWait, 0))
				s.Mes.icon = 0
				if now >= wait {
					s.Mes.iconBase = now - wait
				} else {
					s.Mes.iconBase = 0
				}
				s.drawNovelIcon(x1, row, 2)
			} else {
				s.Gfx.Copy(pdtmgr.NewRect(x1, row, x1+31, row+23), int32(pdtmgr.MesWinPDT), x1, row, 0, 0)
			}
		} else {
			s.invertRow(s.Sel.finish - 1)
		}
		s.Sel.finishCount++
		if s.Sel.finishCount > s.Ini().SelBlinkCount*2 || s.CheckSkip() {
			chosen := s.Sel.finish
			s.Sel.finish = 0
			id := chosen
			if index := chosen - 1; index >= 0 && int(index) < len(s.Sel.items) {
				id = s.Sel.items[index].id
			}
			s.Sel.items = nil
			result = id
		}
	}
	return result
}

// SelectClear 清空选择肢状态(对应 Rust select_clear)。
func (s *System) SelectClear() {
	s.Sel = Selection{old: -1, lastMouse: [2]int32{-1, -1}, ready: true}
}

// ---- 0x66:直接往缓冲画字 -------------------------------------------------------

// DrawBufferString 执行 0x66。负缓冲号和其他绘图指令一样只写缓冲 0，
// 脚本可以在后续操作中指定何时呈现。
func (s *System) DrawBufferString(x, y int32, bufferIndex int32, colour [3]int32, text []byte) {
	index, update, ok := pdtmgr.Resolve(bufferIndex)
	if !ok {
		return
	}
	s.Gfx.Ensure(index)
	size := s.Ini().FontSize
	c := [3]byte{
		byte(clamp32(colour[0], 0, 255)),
		byte(clamp32(colour[1], 0, 255)),
		byte(clamp32(colour[2], 0, 255)),
	}
	s.drawStringAt(index, x, y+size, text, size, c, false)
	if index == 0 && update {
		width := (int32(len(text)) + 1) * (s.Ini().FontX + 1)
		s.Gfx.Present(pdtmgr.NewRect(x, y, x+width, y+s.Ini().FontY))
	}
}
