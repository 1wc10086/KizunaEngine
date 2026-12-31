// 消息窗口与文字输出：message.c 的移植。
//
// 上游把字形栅格进 8bpp DIB；本移植把文字追加成 core.TextRun，由 Flutter 用
// 平台字体绘制。窗口背景、边框、退避区域仍然是真实像素，所以视觉结构与
// 上游一致，只有字形来源换了。
package engine

import (
	"kizuna/enginego/brand/xsystem35/gfx"
)

// 窗口边框类型（windowframe.h）。
const (
	WindowFrameEmpty = iota
	WindowFrameLine
	WindowFrameCG
)

// Message 对应上游 message.h 的 msg_t。
type Message struct {
	MsgFontSize                   int
	MsgFontColor                  int
	WinFrameColor                 int
	WinBackgroundColor            int
	HitAnyKeyMsgColor             int
	WinBackgroundTransparent      int
	WinBackgroundTransparentColor int

	AutoPageChange bool
	LineIncrement  int

	// MG 命令相关：把显示中的消息读进字符串变量。
	MgGetString     bool
	MgDspMsg        bool
	MgStartStrVarNo int
	MgCurStrVarNo   int
	MgPolicyR       int
	MgPolicyA       int

	WinNo   int
	WinInfo [msgWinMax]WindowInfo
}

// 消息窗口的私有状态（message.c 的 static 变量）。
type messageState struct {
	frameType  int
	frameDot   int
	curX, curY int
	// nextLineIsAfterKaigyou 表示上一行已经越过窗口底部：下一次输出前要先
	// 等待玩家并翻页（上游同名变量）。
	nextLineIsAfterKaigyou bool
}

// msgInit 对应 msg_init。
func (e *Engine) msgInit() {
	m := &e.Msg
	m.MsgFontSize = 16
	m.MsgFontColor = 255
	m.WinFrameColor = 255
	m.WinBackgroundColor = 0
	m.HitAnyKeyMsgColor = 255
	m.WinBackgroundTransparent = 255
	m.AutoPageChange = true
	m.LineIncrement = 2
	m.WinBackgroundTransparentColor = -1
	m.MgGetString = false
	m.MgDspMsg = true
	m.MgStartStrVarNo = 1
	m.MgCurStrVarNo = 1
	m.MgPolicyR = 0
	m.MgPolicyA = 0

	for i := range m.WinInfo {
		m.WinInfo[i] = WindowInfo{}
		m.WinInfo[i].X = 100
		m.WinInfo[i].Y = 300
		m.WinInfo[i].Width = 400
		m.WinInfo[i].Height = 90
	}
	m.WinNo = 1
	m.WinInfo[1].Save = true

	e.msgState = messageState{}
}

// msgWin 返回当前消息窗口（对应上游 msg.win）。
func (e *Engine) msgWin() *WindowInfo { return &e.Msg.WinInfo[e.Msg.WinNo] }

// msgSetFontSize 对应 msg_setFontSize。
func (e *Engine) msgSetFontSize(size int) { e.Msg.MsgFontSize = size }

// msgPutMessage 对应 msg_putMessage。
func (e *Engine) msgPutMessage(m string) {
	st := &e.msgState
	if st.nextLineIsAfterKaigyou {
		e.hitAnyKey()
		e.msgNextPage(true)
	}

	e.texthookMessage(m)
	if e.Msg.MgGetString {
		e.msgCopyToStrVar(m)
	}
	e.lastMessage = m
	if !e.Msg.MgDspMsg {
		return
	}

	advance, drawn := e.AGS.DrawString(st.curX, st.curY, m, e.Msg.MsgFontColor, e.Msg.MsgFontSize)
	st.curX += advance

	if e.messageWaitEnable && e.messageWaitTime > 0 && !e.messageWaitCancelled && !e.msgSkipIsSkipping() {
		for x := 0; x < drawn.W; x += 16 {
			e.AGS.UpdateArea(drawn.X+x, drawn.Y, 16, drawn.H)
			key := e.getInputInfo()
			if e.messageWaitCancel && key != 0 {
				e.messageWaitCancelled = true
				e.AGS.UpdateArea(drawn.X, drawn.Y, drawn.W, drawn.H)
				break
			}
			e.sleep(e.messageWaitTime * 10)
			e.schedOnEvent(schedSleep)
		}
	} else {
		e.AGS.UpdateArea(drawn.X, drawn.Y, drawn.W, drawn.H)
	}
}

// msgNextLine 对应 msg_nextLine。
func (e *Engine) msgNextLine() {
	e.texthookNewline()
	if e.Msg.MgGetString {
		e.msgGetAtR()
		return
	}
	st := &e.msgState
	win := e.msgWin()
	st.curX = win.X
	st.curY += e.Msg.MsgFontSize + e.Msg.LineIncrement
	if st.curY+e.Msg.MsgFontSize > win.Y+win.Height {
		st.nextLineIsAfterKaigyou = true
	}
}

// msgNextPage 对应 msg_nextPage。
func (e *Engine) msgNextPage(innerclear bool) {
	e.texthookNextpage()
	win := e.msgWin()
	if innerclear {
		if e.Msg.WinBackgroundTransparent == 255 {
			e.AGS.FillRectangle(win.X, win.Y, win.Width, win.Height, e.AGS.PalettePixel(uint32(e.Msg.WinBackgroundColor)))
		} else {
			if win.SavedImg != nil {
				if e.msgState.frameType != WindowFrameLine {
					e.AGS.PutRegion(win.SavedImg, win.X, win.Y)
				} else {
					e.AGS.PutRegion(win.SavedImg, win.X-8, win.Y-8)
				}
			}
			e.AGS.WrapColor(win.X, win.Y, win.Width, win.Height, e.Msg.WinBackgroundColor, e.Msg.WinBackgroundTransparent)
		}
	}
	if e.msgState.frameType == WindowFrameLine {
		e.drawMessageLineFrame(win)
	}
	st := &e.msgState
	st.curX = win.X
	st.curY = win.Y + e.Msg.LineIncrement
	if st.nextLineIsAfterKaigyou {
		if e.Msg.MgGetString {
			e.msgGetAtA()
		}
	}
	st.nextLineIsAfterKaigyou = false
}

// msgOpenWindow 对应 msg_openWindow。
func (e *Engine) msgOpenWindow(w, c1, c2, n, m int) {
	st := &e.msgState
	win := e.msgWin()
	st.frameType = w
	switch w {
	case WindowFrameEmpty:
		if m == 0 {
			e.msgShowWindow(win)
		} else if win.SavedImg != nil {
			e.AGS.PutRegion(win.SavedImg, win.X, win.Y)
			e.AGS.UpdateArea(win.X, win.Y, win.Width, win.Height)
		}
		st.frameDot = 0
	case WindowFrameLine:
		if m == 0 {
			e.msgShowWindow(win)
		} else if win.SavedImg != nil {
			e.AGS.PutRegion(win.SavedImg, win.X-8, win.Y-8)
			e.AGS.UpdateArea(win.X-8, win.Y-8, win.Width+16, win.Height+16)
		}
		st.frameDot = 8
	case WindowFrameCG:
		st.frameDot = m
	}
	if m == 0 {
		e.msgNextPage(n == 0)
	}
	_ = c1
	_ = c2
}

// msgShowWindow 是 msg_openWindow 的保存/显示部分（上游重复写了两遍，这里合并）。
func (e *Engine) msgShowWindow(win *WindowInfo) {
	if win.SavedImg != nil {
		e.AGS.DelRegion(win.SavedImg)
	}
	if win.Save {
		if e.msgState.frameType == WindowFrameLine {
			win.SavedImg = e.AGS.SaveRegion(win.X-8, win.Y-8, win.Width+16, win.Height+16)
		} else {
			win.SavedImg = e.AGS.SaveRegion(win.X, win.Y, win.Width, win.Height)
		}
	} else {
		win.SavedImg = nil
	}
}

// msgSetMessageLocation 对应 msg_setMessageLocation。
func (e *Engine) msgSetMessageLocation(x, y int) {
	e.msgState.curX = x
	e.msgState.curY = y
	e.msgState.nextLineIsAfterKaigyou = false
}

// msgGetMessageLocation 对应 msg_getMessageLocation。
func (e *Engine) msgGetMessageLocation() (x, y int) {
	return e.msgState.curX, e.msgState.curY
}

// slRestoreTextColor 对应 message.c 的 sl_restoreTextColor。
func (e *Engine) slRestoreTextColor(typ, color byte) {
	if typ != 0 {
		e.Sel.MsgFontColor = int(color)
	} else {
		e.Msg.MsgFontColor = int(color)
	}
}

// slRestoreTextSize 对应 message.c 的 sl_restoreTextSize。
func (e *Engine) slRestoreTextSize(typ byte, size int) {
	if typ != 0 {
		e.Sel.MsgFontSize = size
	} else {
		e.Msg.MsgFontSize = size
	}
}

// msgHitAnyKey 对应 msg_hitAnyKey：在窗口右下角画“▼”。
func (e *Engine) msgHitAnyKey() {
	prompt := e.fromUTF8("▼")
	win := e.msgWin()
	x := win.X + win.Width - e.Msg.MsgFontSize
	y := win.Y + win.Height - e.Msg.MsgFontSize
	e.AGS.DrawString(x, y, prompt, e.Msg.HitAnyKeyMsgColor, e.Msg.MsgFontSize)
	e.AGS.UpdateArea(x, y, e.Msg.MsgFontSize, e.Msg.MsgFontSize)
}

// drawMessageLineFrame 对应 message.c 的 drawLineFrame。
func (e *Engine) drawMessageLineFrame(i *WindowInfo) {
	fc := e.AGS.PalettePixel(uint32(e.Msg.WinFrameColor))
	bc := e.AGS.PalettePixel(uint32(e.Msg.WinBackgroundColor))
	e.AGS.DrawRectangle(i.X-8, i.Y-8, i.Width+16, i.Height+16, fc)
	e.AGS.DrawRectangle(i.X-7, i.Y-7, i.Width+14, i.Height+14, fc)
	e.AGS.DrawRectangle(i.X-6, i.Y-6, i.Width+12, i.Height+12, fc)
	e.AGS.DrawRectangle(i.X-5, i.Y-5, i.Width+10, i.Height+10, bc)
	e.AGS.DrawRectangle(i.X-4, i.Y-4, i.Width+8, i.Height+8, bc)
	e.AGS.DrawRectangle(i.X-3, i.Y-3, i.Width+6, i.Height+6, fc)
	e.AGS.DrawRectangle(i.X-2, i.Y-2, i.Width+4, i.Height+4, bc)
	e.AGS.DrawRectangle(i.X-1, i.Y-1, i.Width+2, i.Height+2, bc)
	e.AGS.UpdateArea(i.X-8, i.Y-8, i.Width+16, i.Height+16)
}

// msgCopyToStrVar 对应 message.c 的 copyMsgToStrVar。
func (e *Engine) msgCopyToStrVar(m string) {
	if e.svarLength(e.Msg.MgCurStrVarNo) == 0 {
		e.svarSet(e.Msg.MgCurStrVarNo, m)
	} else {
		e.svarAppend(e.Msg.MgCurStrVarNo, m)
	}
}

// msgGetAtR 对应 msgget_at_r。
func (e *Engine) msgGetAtR() {
	if e.Msg.MgPolicyR == 1 {
		return
	}
	e.Msg.MgCurStrVarNo++
}

// msgGetAtA 对应 msgget_at_a。
func (e *Engine) msgGetAtA() {
	switch e.Msg.MgPolicyA {
	case 0:
		e.Msg.MgCurStrVarNo = e.Msg.MgStartStrVarNo
	case 1:
		e.Msg.MgCurStrVarNo++
		e.svarSet(e.Msg.MgCurStrVarNo, "")
	case 2:
		e.svarSet(e.Msg.MgCurStrVarNo, "")
		e.Msg.MgCurStrVarNo++
	case 3:
	}
}

// msgMg6Command 对应 msg_mg6_command。
func (e *Engine) msgMg6Command(sw int) {
	switch sw {
	case 0:
		e.Msg.MgCurStrVarNo--
	case 1:
		e.Msg.MgCurStrVarNo++
	case 2:
		// 上游注释：“还没”，保持不动。
	}
}

// sysAddMsg 对应 nact.c 的 sys_addMsg：按半角模式转换后分派到选择肢或消息窗。
func (e *Engine) sysAddMsg(str string) {
	var msg string
	switch e.MsgHankakuMode {
	case 0:
		msg = e.han2zen(str)
	case 1:
		msg = e.zen2han(str)
	case 2:
		msg = str
	default:
		return
	}
	if e.Sel.InSetting {
		e.selAddElement(msg)
	} else {
		if e.IsMsgOut {
			e.msgPutMessage(msg)
		}
		e.msgSkipOnMessage()
	}
}

// sysSetHankakuMode 对应 sys_setHankakuMode。
func (e *Engine) sysSetHankakuMode(mode int) { e.MsgHankakuMode = mode }

// sysSetCharacterEncoding 对应 sys_setCharacterEncoding。
func (e *Engine) sysSetCharacterEncoding(encoding CharacterEncoding) {
	if encoding == ShiftJIS {
		encoding = e.legacyEncoding
	}
	e.Encoding = encoding
	e.AGS.TextEncoding = e.gfxEncoding()
}

// 供命令读取/写入的消息等待状态（对应 nact->messagewait_*）。
var _ = gfx.Rect{}
