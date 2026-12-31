// 选择肢：selection.c 的移植。
//
// 上游在 sel_select() 里阻塞地跑一个事件循环，直到点击/回车/右键。Go 不能挂起
// 调用栈，所以这里把它拆成状态机：selSelect 负责布局与绘制并把 Step 置为
// AwaitChoice；Pointer/PressKey/Choose 驱动高亮与最终选择；selFinish 执行
// 上游循环之后的所有动作（跳转、回调、清消息窗）。
package engine

import (
	"kizuna/enginego/brand/xsystem35/gfx"
	"kizuna/enginego/core"
)

// 选择肢上限（selection.c 的 ELEMENT_MAX/ELEMENT_LENGTH）。
const (
	selectionElementMax    = 20
	selectionElementLength = 101
)

// 选择窗口初始鼠标位置比例（selection.c 的宏）。
const (
	mouseInitXRatio = 5
	mouseInitYRatio = 30
)

// 选择窗口里的一个元素。
type SelectionElement struct {
	Text  string
	Value int
}

// Selection 对应上游 selection.h 的 sel_t，外加 selection.c 的 static 状态。
type Selection struct {
	WindowFrameType          int
	FrameCgNoTop             int
	FrameCgNoMid             int
	FrameCgNoBot             int
	FrameDot                 int
	MsgFontSize              int
	MsgFontColor             int
	WinFrameColor            int
	WinBackgroundColor       int
	WinElementEncloseColor   int
	SelectedElementColor     int
	WinBackgroundTransparent int
	EncloseType              int
	ClearMsgWindow           bool
	WinResizeWidth           bool
	WinResizeHeight          bool
	WinNo                    int
	WinInfo                  [selWinMax]WindowInfo
	InSetting                bool

	// ---- selection.c 的 static 状态 ----
	Elements         []SelectionElement
	MaxElementLength int
	SaveArea         gfx.Rect
	SaveImg          *gfx.Region
	SaveImg2         *gfx.Region
	WorkR            []gfx.Rect
	CBSelectPage     int
	CBSelectAddress  int
	CBCancelPage     int
	CBCancelAddress  int
	DefaultElement   int
	LastElement      int
	KeyMode          bool
	PreElement       int
	CurElement       int
	MousePX          int
	MousePY          int
	// KeyAt 是方向键上次移动的时刻（毫秒），用于按键重复节流。
	KeyAt int64
	// Active 表示选择窗口正在等待玩家。
	Active bool
	// selCancel 表示玩家用右键/Esc 取消（返回值 -1）。
	Cancelled bool
}

// selWin 返回当前选择窗口（对应上游 sel.win）。
func (e *Engine) selWin() *WindowInfo { return &e.Sel.WinInfo[e.Sel.WinNo] }

// selInit 对应 sel_init。
func (e *Engine) selInit() {
	s := &e.Sel
	s.WindowFrameType = 0
	s.FrameCgNoTop = 0
	s.FrameCgNoMid = 0
	s.FrameCgNoBot = 0
	s.FrameDot = 0
	s.MsgFontSize = 16
	s.MsgFontColor = 255
	s.WinFrameColor = 255
	s.WinBackgroundColor = 0
	s.WinElementEncloseColor = 255
	s.SelectedElementColor = 0
	s.WinBackgroundTransparent = 255
	s.EncloseType = 0
	s.ClearMsgWindow = true
	s.WinResizeWidth = false
	s.WinResizeHeight = true

	for i := range s.WinInfo {
		s.WinInfo[i] = WindowInfo{X: 450, Y: 100, Width: 150, Height: 100}
	}
	s.WinNo = 1
	s.WinInfo[1].Save = true
	s.InSetting = false

	s.Elements = nil
	s.MaxElementLength = 0
	s.SaveImg = nil
	s.SaveImg2 = nil
	s.CBSelectPage = 0
	s.CBSelectAddress = 0
	s.CBCancelPage = 0
	s.CBCancelAddress = 0
	s.DefaultElement = 1
	s.LastElement = 0
	s.Active = false
}

// selReduce 对应 sel_reduce。
func (e *Engine) selReduce(no int) {
	if len(e.Sel.Elements) > no {
		e.Sel.Elements = e.Sel.Elements[:no]
	}
}

// selGetNumberOf 对应 sel_getnumberof。
func (e *Engine) selGetNumberOf() int { return len(e.Sel.Elements) }

// selGetText 对应 sel_gettext（上游是 1 基）。
func (e *Engine) selGetText(no int) string {
	if no-1 < 0 || no-1 >= len(e.Sel.Elements) {
		return ""
	}
	return e.Sel.Elements[no-1].Text
}

// selGoto 对应 sel_goto。
func (e *Engine) selGoto(no, flag int) {
	if no-1 >= 0 && no-1 < len(e.Sel.Elements) {
		e.slJmpNear(e.Sel.Elements[no-1].Value)
	}
	if flag != 0 {
		e.Sel.InSetting = false
		e.Sel.Elements = nil
		e.Sel.MaxElementLength = 0
	}
}

// selReturnGoto 对应 sel_returengoto。
func (e *Engine) selReturnGoto(no, flag int) {
	if no-1 >= 0 && no-1 < len(e.Sel.Elements) {
		e.slReturnGoto(e.Sel.Elements[no-1].Value)
	}
	if flag != 0 {
		e.Sel.InSetting = false
		e.Sel.Elements = nil
		e.Sel.MaxElementLength = 0
	}
}

// selSetDefaultElement 对应 sel_setDefaultElement。
func (e *Engine) selSetDefaultElement(typ int) { e.Sel.DefaultElement = typ }

// selSetCallback 对应 sel_setCallback。
func (e *Engine) selSetCallback(typ, page, adr int) {
	switch typ {
	case 1:
		e.Sel.CBSelectPage = page
		e.Sel.CBSelectAddress = adr
	case 2:
		e.Sel.CBCancelPage = page
		e.Sel.CBCancelAddress = adr
	}
}

// selGetLastElement 对应 sel_getLastElement。
func (e *Engine) selGetLastElement() int { return e.Sel.LastElement }

// selGetRegisteredElementNumber 对应 sel_getRegistoredElementNumber。
func (e *Engine) selGetRegisteredElementNumber() int { return len(e.Sel.Elements) }

// selGetRegisteredElementWidth 对应 sel_getRegistoredElementWidth。
func (e *Engine) selGetRegisteredElementWidth() int { return e.Sel.MaxElementLength }

// selGetRegisteredElementStrLen 对应 sel_getRegistoredElement_strlen。
func (e *Engine) selGetRegisteredElementStrLen() int {
	maximum := 0
	for i := range e.Sel.Elements {
		if n := len(e.Sel.Elements[i].Text); n > maximum {
			maximum = n
		}
	}
	return maximum
}

// selSetFontSize 对应 sel_setFontSize。
func (e *Engine) selSetFontSize(size int) { e.Sel.MsgFontSize = size }

// selAddElement 对应 sel_addElement：同一选择肢的多段文本会拼接。
func (e *Engine) selAddElement(str string) {
	i := len(e.Sel.Elements) - 1
	if i < 0 {
		if len(e.Sel.Elements) >= selectionElementMax {
			return
		}
		e.Sel.Elements = append(e.Sel.Elements, SelectionElement{})
		i = 0
	}
	cur := e.Sel.Elements[i]
	if len(cur.Text) < selectionElementLength-1 {
		room := selectionElementLength - 1 - len(cur.Text)
		if len(str) > room {
			str = str[:room]
		}
		cur.Text += str
		e.Sel.Elements[i] = cur
	}
}

// selAddRetValue 对应 sel_addRetValue：开启一个新元素，记住选择后的跳转地址。
func (e *Engine) selAddRetValue(val int) {
	if len(e.Sel.Elements) >= selectionElementMax {
		return
	}
	e.Sel.Elements = append(e.Sel.Elements, SelectionElement{Value: val})
}

// selFixElement 对应 sel_fixElement。
func (e *Engine) selFixElement() {
	if n := len(e.Sel.Elements); n > 0 {
		l := len(e.Sel.Elements[n-1].Text) / 2
		if l > e.Sel.MaxElementLength {
			e.Sel.MaxElementLength = l
		}
	}
}

// selDrawLineFrame 对应 selection.c 的 drawLineFrame。
func (e *Engine) selDrawLineFrame(x, y, width, height int) {
	s := &e.Sel
	fc := e.AGS.PalettePixel(uint32(s.WinFrameColor))
	bc := e.AGS.PalettePixel(uint32(s.WinBackgroundColor))
	e.AGS.DrawRectangle(x-8, y-8, width+16, height+16, fc)
	e.AGS.DrawRectangle(x-7, y-7, width+14, height+14, fc)
	e.AGS.DrawRectangle(x-6, y-6, width+12, height+12, fc)
	e.AGS.DrawRectangle(x-5, y-5, width+10, height+10, bc)
	e.AGS.DrawRectangle(x-4, y-4, width+8, height+8, bc)
	e.AGS.DrawRectangle(x-3, y-3, width+6, height+6, fc)
	e.AGS.DrawRectangle(x-2, y-2, width+4, height+4, bc)
	e.AGS.DrawRectangle(x-1, y-1, width+2, height+2, bc)
}

// selInitWindow 对应 selection.c 的 init_selwindow。
func (e *Engine) selInitWindow() {
	s := &e.Sel
	win := e.selWin()
	r := gfx.Rect{X: win.X, Y: win.Y}
	if s.WinResizeWidth {
		r.W = 4 + s.MsgFontSize*s.MaxElementLength
	} else {
		r.W = 4 + win.Width
	}
	if s.WinResizeHeight {
		r.H = 2 + (s.MsgFontSize+2)*len(s.Elements)
	} else {
		r.H = 2 + maxInt((s.MsgFontSize+2)*len(s.Elements), win.Height)
	}

	if win.Save {
		s.SaveArea = gfx.Rect{X: r.X - s.FrameDot, Y: r.Y - s.FrameDot, W: r.W + 2*s.FrameDot, H: r.H + 2*s.FrameDot}
		s.SaveImg = e.AGS.SaveRegion(s.SaveArea.X, s.SaveArea.Y, s.SaveArea.W, s.SaveArea.H)
	} else {
		s.SaveArea = r
	}

	if s.WinBackgroundTransparent == 255 {
		e.AGS.FillRectangle(r.X, r.Y, r.W, r.H, e.AGS.PalettePixel(uint32(s.WinBackgroundColor)))
	} else {
		e.AGS.WrapColor(r.X, r.Y, r.W, r.H, s.WinBackgroundColor, s.WinBackgroundTransparent)
	}

	switch s.WindowFrameType {
	case WindowFrameEmpty:
	case WindowFrameLine:
		e.selDrawLineFrame(r.X, r.Y, r.W, r.H)
	case WindowFrameCG:
		e.logInfo("frameType is CG %d,%d,%d", s.FrameCgNoTop, s.FrameCgNoMid, s.FrameCgNoBot)
	}
	for i := range s.Elements {
		e.AGS.DrawString(r.X+2, r.Y+i*(s.MsgFontSize+2)+2, s.Elements[i].Text, s.MsgFontColor, s.MsgFontSize)
	}
	e.AGS.UpdateArea(s.SaveArea.X, s.SaveArea.Y, s.SaveArea.W, s.SaveArea.H)
}

// selRemoveWindow 对应 selection.c 的 remove_selwindow。
func (e *Engine) selRemoveWindow() {
	s := &e.Sel
	if e.selWin().Save {
		e.AGS.RestoreRegion(s.SaveImg, s.SaveArea.X, s.SaveArea.Y)
		e.AGS.UpdateArea(s.SaveArea.X, s.SaveArea.Y, s.SaveArea.W, s.SaveArea.H)
		s.SaveImg = nil
	}
}

// selWhereElement 对应 selection.c 的 whereElement：返回鼠标下的元素下标。
func (e *Engine) selWhereElement() int {
	s := &e.Sel
	if s.KeyMode {
		if absInt(s.MousePX-e.mouseX) > 2 || absInt(s.MousePY-e.mouseY) > 2 {
			s.KeyMode = false
		} else {
			return -1
		}
	}
	s.MousePX = e.mouseX
	s.MousePY = e.mouseY
	for i := range s.WorkR {
		r := s.WorkR[i]
		if e.mouseX >= r.X && e.mouseX < r.X+r.W && e.mouseY >= r.Y && e.mouseY < r.Y+r.H {
			return i
		}
	}
	return -1
}

// selLineEncloseElement 对应 lineEncloseElement。
func (e *Engine) selLineEncloseElement(r gfx.Rect, col int, thick bool) {
	pixel := e.AGS.PalettePixel(uint32(col))
	e.AGS.DrawRectangle(r.X, r.Y, r.W+2, r.H+2, pixel)
	if thick {
		e.AGS.DrawRectangle(r.X+1, r.Y+1, r.W, r.H, pixel)
	}
	e.AGS.UpdateArea(r.X, r.Y, r.W+2, r.H+2)
}

// selEncloseElement 对应 encloseElement。sw=0 取消高亮，sw=1 高亮。
func (e *Engine) selEncloseElement(sw, no int) {
	s := &e.Sel
	if no < 0 || no >= len(s.WorkR) {
		return
	}
	r := s.WorkR[no]
	if sw == 0 {
		e.AGS.RestoreRegion(s.SaveImg2, r.X, r.Y)
		e.AGS.UpdateArea(r.X, r.Y, r.W+2, r.H+2)
		s.SaveImg2 = nil
		return
	}
	s.SaveImg2 = e.AGS.SaveRegion(r.X, r.Y, r.W+2, r.H+2)
	switch s.EncloseType {
	case 0:
		e.selLineEncloseElement(r, s.WinFrameColor, true)
	case 1:
		e.selLineEncloseElement(r, 255, false)
	case 2:
		e.AGS.FillRectangle(r.X, r.Y, r.W+2, r.H+2, e.AGS.PalettePixel(uint32(s.MsgFontColor)))
		e.AGS.DrawString(r.X+2, r.Y+2, s.Elements[no].Text, s.WinBackgroundColor, s.MsgFontSize)
		e.AGS.UpdateArea(r.X, r.Y, r.W+2, r.H+2)
	}
}

// selSelect 对应 sel_select 的“进入等待”部分。
//
// 与上游的差别：选择窗口的绘制/高亮由 Flutter 宿主负责（core.Choices +
// 选择覆盖层），Go 侧保留选择逻辑（元素表、返回值、回调、默认项、取消）。
// 理由见 PORTING.md 的宿主持有分工：UI 归 Flutter，VM 只维护状态。
func (e *Engine) selSelect() {
	s := &e.Sel
	if e.MsgSkip.Flags&msgskipStopOnMenu != 0 {
		e.msgSkipActivate(false)
	}
	s.Active = true
	s.SaveImg2 = nil
	s.KeyMode = false
	s.CurElement = -1
	s.PreElement = -1
	e.pendingChoice = -1
	// 选择窗口由引擎自己画（宿主把 xsystem35 标记为引擎自绘 UI）：
	// 底图、边框、每个选项的文字都进同一帧，点击命中也在 Go 侧完成。
	e.selInitWindow()
	s.WorkR = make([]gfx.Rect, len(s.Elements))
	for i := range s.Elements {
		s.WorkR[i].X = e.selWin().X
		s.WorkR[i].Y = e.selWin().Y + i*(s.MsgFontSize+2)
		if s.WinResizeWidth {
			s.WorkR[i].W = 2 + s.MsgFontSize*s.MaxElementLength
		} else {
			s.WorkR[i].W = 2 + e.selWin().Width
		}
		s.WorkR[i].H = 2 + s.MsgFontSize
	}

	e.blockWait(core.StepAwaitChoice, 0, func() bool {
		if e.pendingChoice >= 0 {
			return true
		}
		if e.inputPulse&sys35KeySPC != 0 { // 右键/Esc：取消选择
			e.inputPulse = 0
			s.Cancelled = true
			return true
		}
		// 方向键：上游按住即移动，这里按 200ms 节流，避免 60Hz 泵把光标
		// 一口气推到末尾。
		if key := e.getKeyInfo(); key&0xf != 0 && e.nowMS-s.KeyAt >= 200 {
			s.KeyAt = e.nowMS
			cur := s.PreElement
			switch {
			case key&1 != 0:
				if cur > 0 {
					cur--
				} else if cur < 0 {
					cur = 0
				}
			case key&2 != 0:
				if cur < len(s.Elements)-1 {
					cur++
				}
			case key&4 != 0:
				cur = 0
			case key&8 != 0:
				cur = len(s.Elements) - 1
			}
			e.selSetHighlight(cur)
		}
		if e.inputPulse&sys35KeyRET != 0 { // 点击/回车
			e.inputPulse = 0
			idx := e.selWhereElement()
			if idx < 0 {
				idx = s.PreElement
			}
			if idx >= 0 {
				e.pendingChoice = idx
				return true
			}
		}
		return s.Cancelled
	})
	idx := e.pendingChoice
	if s.Cancelled {
		idx = -1
	}
	s.Cancelled = false
	s.Active = false
	e.pendingChoice = -1
	e.selFinish(idx)
}

// selPointer 处理选择窗口里的指针事件。op 语义与 core.Engine.Pointer 一致。
//
// 宿主通常自己画选择层并直接调用 Choose；这里保留命中测试，是为了兼容
// 不画覆盖层、只把点击转发给引擎的宿主。
func (e *Engine) selPointer(op uint32, x, y int32) {
	s := &e.Sel
	if !s.Active {
		return
	}
	e.mouseX, e.mouseY = int(x), int(y)
	switch op {
	case 4: // 右键取消
		e.pendingChoice = -1
		s.Cancelled = true
	case 3, 2, 1:
		cur := e.selWhereElement()
		if cur >= 0 {
			e.pendingChoice = cur
		}
	}
}

// selKey 处理选择窗口里的按键。code 是上游 SYS35KEY_* 的位组合。
func (e *Engine) selKey(code uint32) {
	s := &e.Sel
	if !s.Active {
		return
	}
	if code == sys35KeySPC {
		e.pendingChoice = -1
		s.Cancelled = true
		return
	}
	if code&0xf != 0 {
		s.KeyMode = true
		cur := -1
		if code&1 != 0 {
			if s.PreElement > 0 {
				cur = s.PreElement - 1
			} else if s.PreElement < 0 {
				cur = 0
			}
		}
		if code&2 != 0 && s.PreElement < len(s.Elements)-1 {
			cur = s.PreElement + 1
		}
		if code&4 != 0 {
			cur = 0
		}
		if code&8 != 0 {
			cur = len(s.Elements) - 1
		}
		if cur >= 0 {
			s.PreElement = cur
			s.CurElement = cur
		}
		return
	}
	if code == sys35KeyRET && s.CurElement >= 0 {
		e.pendingChoice = s.CurElement
	}
}

// selChoose 由 core.Engine.Choose 调用：选中第 index 个元素（0 基）。
func (e *Engine) selChoose(index uint32) bool {
	if !e.Sel.Active {
		return false
	}
	if int(index) >= len(e.Sel.Elements) {
		return false
	}
	e.pendingChoice = int(index)
	e.Sel.Cancelled = false
	return true
}

// selFinish 对应 sel_select 循环之后的全部动作。
func (e *Engine) selFinish(curElement int) {
	s := &e.Sel
	// 先取出跳转地址：窗口状态随后被清空，晚取就丢了。
	target := 0
	if curElement >= 0 && curElement < len(s.Elements) {
		target = s.Elements[curElement].Value
	}
	if s.SaveImg2 != nil {
		e.AGS.DelRegion(s.SaveImg2)
		s.SaveImg2 = nil
	}
	s.Active = false
	s.Elements = nil
	s.MaxElementLength = 0
	s.WorkR = nil
	e.selRemoveWindow()

	if s.ClearMsgWindow {
		e.msgNextPage(true)
	}
	if curElement != -1 {
		e.slJmpNear(target)
		if s.CBSelectPage != 0 {
			e.slCallFar2(s.CBSelectPage-1, s.CBSelectAddress)
		}
		s.LastElement = curElement + 1
	} else {
		e.slJmpNear(e.slGetIndex())
		if s.CBCancelPage != 0 {
			e.slCallFar2(s.CBCancelPage-1, s.CBCancelAddress)
		}
		s.LastElement = 0
	}
	// 选择结束：VM 从新位置继续执行。
	e.Step = core.StepContinue
}

// selSetHighlight 移动高亮框：先恢复旧区域，再保存并画新区域。
func (e *Engine) selSetHighlight(no int) {
	s := &e.Sel
	if s.PreElement == no {
		return
	}
	if s.PreElement >= 0 {
		e.selEncloseElement(0, s.PreElement)
	}
	if no >= 0 && no < len(s.Elements) {
		e.selEncloseElement(1, no)
	}
	s.PreElement = no
	s.CurElement = no
}

// selGetResult 是给命令层读“上次选择结果”的辅助。
func (e *Engine) selGetResult() int { return e.Sel.LastElement }

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
