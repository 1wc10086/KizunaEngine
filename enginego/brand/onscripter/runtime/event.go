package runtime

import "strconv"

// 本文件是 ONScripter_event.cpp 的移植：输入分发、等待循环与定时器。
//
// 原版在 runEventLoop 里阻塞于 SDL_WaitEvent；这里 VM 跑在协程中，
// awaitHostEvent 先取宿主队列，队列为空时才 yieldAndReceive 让出。

// Key* 是宿主键码：字母/数字用 ASCII，特殊键用 >= 0x100000 的值。
// vm.go 的 PressKey 直接投递这些常量。
const (
	KeyNone       = 0
	KeyEsc        = 0x100001
	KeyReturn     = 0x100002
	KeyKpEnter    = 0x100003
	KeySpace      = 0x100004
	KeyLeft       = 0x100005
	KeyRight      = 0x100006
	KeyUp         = 0x100007
	KeyDown       = 0x100008
	KeyPageUp     = 0x100009
	KeyPageDown   = 0x10000a
	KeyTab        = 0x10000b
	KeyInsert     = 0x10000c
	KeyBackspace  = 0x10000d
	KeyDelete     = 0x10000e
	KeyHome       = 0x10000f
	KeyEnd        = 0x100010
	KeyCtrl       = 0x100011 // 左 Ctrl
	KeyRightCtrl  = 0x100012
	KeyShift      = 0x100013 // 左 Shift
	KeyRightShift = 0x100014
	KeyMinus      = 0x100015
	KeyKpMinus    = 0x100016
	KeyKp0        = 0x100020
	KeyKp1        = 0x100021
	KeyKp2        = 0x100022
	KeyKp3        = 0x100023
	KeyKp4        = 0x100024
	KeyKp5        = 0x100025
	KeyKp6        = 0x100026
	KeyKp7        = 0x100027
	KeyKp8        = 0x100028
	KeyKp9        = 0x100029
	KeyF1         = 0x100100
	KeyF2         = 0x100101
	KeyF3         = 0x100102
	KeyF4         = 0x100103
	KeyF5         = 0x100104
	KeyF6         = 0x100105
	KeyF7         = 0x100106
	KeyF8         = 0x100107
	KeyF9         = 0x100108
	KeyF10        = 0x100109
	KeyF11        = 0x10010a
	KeyF12        = 0x10010b
)

// 与 SDL 事件编号一致，供 ButtonState.EventType 使用。
const (
	evMouseDown  = 0x401
	evMouseUp    = 0x402
	evMouseWheel = 0x403
)

// SDL KMOD_ALT 掩码。
const evModAltMask = 0x300

// evSetButtonStr 写 ButtonState.Str（原版的 sprintf）。
func evSetButtonStr(bs *ButtonState, s string) {
	for i := range bs.Str {
		bs.Str[i] = 0
	}
	copy(bs.Str[:], s)
}

// evKeyDigit 把主键盘/小键盘数字统一成 0-9，其它键返回 -1。
func evKeyDigit(key int) int {
	switch {
	case key >= '0' && key <= '9':
		return key - '0'
	case key >= KeyKp0 && key <= KeyKp9:
		return key - KeyKp0
	}
	return -1
}

// FlushEventSub 对应 flushEventSub：只处理与声音通道有关的事件。
func (e *Engine) FlushEventSub(ev HostEvent) {
	if ev.Kind != HostAudioDone {
		return
	}
	ch := int(ev.Channel)
	if ch < 0 || ch >= len(e.WaveChannels) {
		return
	}
	// 原版在这里释放 Mix_Chunk；宿主已完成解码，只清理登记。
	e.WaveChannels[ch] = ""
	e.WaveChannelLoop[ch] = false
	// 双通道 loop bgm：第一通道播完后接着播第二通道。
	if ch == MixLoopBgmChannel0 && e.LoopBgmName[1] != "" &&
		e.WaveChannels[MixLoopBgmChannel1] != "" {
		e.PlaySound(e.LoopBgmName[1], SoundChunk, true, MixLoopBgmChannel1)
	}
}

// FlushEvent 对应 flushEvent：排空宿主队列，丢弃非声音事件。
func (e *Engine) FlushEvent() {
	for {
		ev, ok := e.PopHostEvent()
		if !ok {
			return
		}
		e.FlushEventSub(ev)
	}
}

// evRemoveEvent 从队列里删除某一类事件（原版 removeEvent）。
func (e *Engine) evRemoveEvent(kind HostEventKind) {
	q := e.Bridge.EventQueue[:0]
	for _, ev := range e.Bridge.EventQueue {
		if ev.Kind != kind {
			q = append(q, ev)
		}
	}
	e.Bridge.EventQueue = q
}

// awaitHostEvent 是 waitEvent 唯一的阻塞点：队列里有事件就直接取，
// 否则按等待位让出，等宿主把下一个事件送回 ResumeCh。
func (e *Engine) awaitHostEvent(waitCount int) HostEvent {
	if ev, ok := e.PopHostEvent(); ok {
		return ev
	}
	return e.yieldAndReceive(e.StepForWait(waitCount))
}

// WaitEventSub 对应 waitEventSub(count)：count 是绝对到期时间
// （waitEvent 已把相对毫秒加到当前时钟上）。
func (e *Engine) WaitEventSub(count int) {
	e.NextTime = count
	if e.TimerEvent(true) {
		return
	}
	// 原版 removeEvent(ONS_BREAK_EVENT)：break 在这里直接处理，无需清理。
	e.RunEventLoop(e.EventMode)
}

// WaitEvent 对应 waitEvent：处理完系统菜单后返回是否要退出等待。
func (e *Engine) WaitEvent(count int) bool {
	if count > 0 {
		count += e.Now()
	}
	for {
		e.WaitEventSub(count)
		if e.SystemMenuMode == SystemNull {
			break
		}
		ret := e.ExecuteSystemCall()
		if ret == 1 {
			return true
		}
		if ret == 2 {
			return false
		}
	}
	return false
}

// TrapHandler 对应 trapHandler。
func (e *Engine) TrapHandler() bool {
	if e.EventMode&(WaitButtonMode|WaitTextMode) != 0 {
		return false
	}
	if e.TrapMode&TrapStop != 0 {
		e.TrapMode |= TrapClicked
		return false
	}
	e.TrapMode = TrapNone
	e.StopAnimation(e.ClickstrState)
	e.SetCurrentLabel(e.TrapDist)
	e.CurrentButtonState.Button = 0
	return true
}

// MouseMoveEvent 对应 mouseMoveEvent。
func (e *Engine) MouseMoveEvent(x, y int) bool {
	e.CurrentButtonState.X = x
	e.CurrentButtonState.Y = y
	if e.EventMode&WaitButtonMode != 0 {
		e.MouseOverCheck(x, y)
		if e.GetmouseoverFlag &&
			e.CurrentOverButton >= e.GetmouseoverLower &&
			e.CurrentOverButton <= e.GetmouseoverUpper {
			e.CurrentButtonState.Button = e.CurrentOverButton
			return true
		}
	}
	return false
}

// MousePressEvent 对应 mousePressEvent。eventType 是 evMouseDown/evMouseUp，
// button 用 SDL 约定（1 左 2 中 3 右），longPress 表示长按抬起。
func (e *Engine) MousePressEvent(eventType uint32, button, x, y int, longPress bool) bool {
	if e.VariableEditMode != NotEditMode {
		return false
	}
	if e.AutomodeFlag {
		e.AutomodeFlag = false
		return false
	}
	if (button == 3 && e.TrapMode&TrapRightClick != 0) ||
		(button == 1 && e.TrapMode&TrapLeftClick != 0) {
		if e.TrapHandler() {
			return true
		}
	}

	// Touch input can arrive without a preceding pointer motion event.
	// Resolve the hovered sprite using this event's coordinates before click.
	if e.EventMode&WaitButtonMode != 0 {
		e.MouseOverCheck(x, y)
	} else {
		e.LastMouseState.X = x
		e.LastMouseState.Y = y
	}
	e.CurrentButtonState.X = x
	e.CurrentButtonState.Y = y
	e.CurrentButtonState.DownFlag = false
	e.SkipMode &^= SkipNormal

	longpressFlag := longPress && button == 1 && eventType == evMouseUp
	// 比原版多接受 WAIT_INPUT：逐字显示时（event_mode 只有 TIMER|INPUT）
	// 右键也应该能打开菜单，这是玩家实际期待的行为，且不改变等待语义。
	if ((button == 3 && eventType == evMouseUp) || longpressFlag) &&
		((e.RmodeFlag && e.EventMode&(WaitTextMode|WaitInputMode) != 0 && e.DisplayMode&DisplayModeText != 0) ||
			e.EventMode&(WaitButtonMode|WaitRclickMode) != 0) {
		e.CurrentButtonState.Button = -1
		evSetButtonStr(&e.CurrentButtonState, "RCLICK")
		// 原版只在 WAIT_TEXT_MODE 下进菜单；这里把逐字等待（WAIT_INPUT）也算上，
		// 与上面放宽的右键条件保持一致。
		if e.EventMode&(WaitTextMode|WaitInputMode) != 0 {
			if e.RootRMenuLink.Next != nil {
				e.SystemMenuMode = SystemMenu
			} else {
				e.SystemMenuMode = SystemWindowerase
			}
		}
	} else if button == 1 && (eventType == evMouseUp || e.BtndownFlag) {
		e.CurrentButtonState.Button = e.CurrentOverButton
		if e.CurrentOverButton == -1 {
			if !e.BexecFlag {
				e.CurrentButtonState.Button = 0
			}
			evSetButtonStr(&e.CurrentButtonState, "LCLICK")
		} else {
			evSetButtonStr(&e.CurrentButtonState, "S"+strconv.Itoa(e.CurrentOverButton))
			if e.BexecFlag && e.CurrentButtonLink != nil {
				cbl := e.CurrentButtonLink
				if cbl.ExbtnCtl[2] != "" {
					checkSrcRect := cbl.ImageRect
					checkDstRect := Rect{}
					e.DecodeExbtnControl(cbl.ExbtnCtl[2], &checkSrcRect, &checkDstRect)
				} else {
					e.SpriteInfo[cbl.SpriteNo].Visible = true
					e.SpriteInfo[cbl.SpriteNo].SetCell(2)
					e.DirtyRect.Add(cbl.ImageRect)
				}
				e.Flush(e.RefreshMode(), nil, true, false)
			}
		}
		if eventType == evMouseDown {
			e.CurrentButtonState.DownFlag = true
		}
	} else if e.GetmclickFlag && button == 2 {
		e.CurrentButtonState.Button = -70
		evSetButtonStr(&e.CurrentButtonState, "MCLICK")
	} else {
		return false
	}

	if e.EventMode&(WaitInputMode|WaitButtonMode) != 0 {
		if e.EventMode&WaitTextMode == 0 {
			e.SkipMode |= SkipToEol
		}
		e.PlayClickVoice()
		e.StopAnimation(e.ClickstrState)
		return true
	}
	return false
}

// MouseWheelEvent 对应 mouseWheelEvent；坐标沿用上次指针位置。
func (e *Engine) MouseWheelEvent(wheel int) bool {
	if e.VariableEditMode != NotEditMode {
		return false
	}
	if e.AutomodeFlag {
		e.AutomodeFlag = false
		return false
	}
	e.CurrentButtonState.DownFlag = false
	e.SkipMode &^= SkipNormal

	if wheel > 0 &&
		(e.BexecFlag ||
			e.EventMode&WaitTextMode != 0 ||
			(e.UsewheelFlag && e.EventMode&WaitButtonMode != 0) ||
			e.SystemMenuMode == SystemLookback) {
		e.CurrentButtonState.Button = -2
		evSetButtonStr(&e.CurrentButtonState, "WHEELUP")
		if e.EventMode&WaitTextMode != 0 {
			e.SystemMenuMode = SystemLookback
		}
	} else if wheel < 0 &&
		(e.BexecFlag ||
			(e.EnableWheeldownAdvanceFlag && e.EventMode&WaitTextMode != 0) ||
			(e.UsewheelFlag && e.EventMode&WaitButtonMode != 0) ||
			e.SystemMenuMode == SystemLookback) {
		if e.EventMode&WaitTextMode != 0 {
			e.CurrentButtonState.Button = 0
		} else {
			e.CurrentButtonState.Button = -3
		}
		evSetButtonStr(&e.CurrentButtonState, "WHEELDOWN")
	} else {
		return false
	}

	if e.EventMode&(WaitInputMode|WaitButtonMode) != 0 {
		if e.EventMode&WaitTextMode == 0 {
			e.SkipMode |= SkipToEol
		}
		e.PlayClickVoice()
		e.StopAnimation(e.ClickstrState)
		return true
	}
	return false
}

// VariableEditModeKey 对应 variableEditMode。
// 原版函数与 Engine.VariableEditMode 字段同名，Go 里字段占用了这个名字。
func (e *Engine) VariableEditModeKey(key int) {
	if d := evKeyDigit(key); d >= 0 {
		e.VariableEditNum = e.VariableEditNum*10 + d
	} else {
		switch key {
		case 'm':
			if e.VariableEditMode != EditSelectMode {
				return
			}
			e.VariableEditMode = EditMp3VolumeMode
			e.VariableEditNum = e.MusicVolume
		case 's':
			if e.VariableEditMode != EditSelectMode {
				return
			}
			e.VariableEditMode = EditSeVolumeMode
			e.VariableEditNum = e.SeVolume
		case 'v':
			if e.VariableEditMode != EditSelectMode {
				return
			}
			e.VariableEditMode = EditVoiceVolumeMode
			e.VariableEditNum = e.VoiceVolume
		case 'n':
			if e.VariableEditMode != EditSelectMode {
				return
			}
			e.VariableEditMode = EditVariableIndexMode
			e.VariableEditNum = 0
		case KeyMinus, KeyKpMinus:
			if e.VariableEditMode == EditVariableNumMode && e.VariableEditNum == 0 {
				e.VariableEditSign = -1
			}
		case KeyBackspace:
			if e.VariableEditNum != 0 {
				e.VariableEditNum /= 10
			} else if e.VariableEditSign == -1 {
				e.VariableEditSign = 1
			}
		case KeyReturn, KeyKpEnter:
			switch e.VariableEditMode {
			case EditVariableIndexMode:
				e.VariableEditIndex = e.VariableEditNum
				e.VariableEditNum = e.Script.GetVariableData(e.VariableEditIndex).Num
				if e.VariableEditNum < 0 {
					e.VariableEditNum = -e.VariableEditNum
					e.VariableEditSign = -1
				} else {
					e.VariableEditSign = 1
				}
			case EditVariableNumMode:
				e.Script.SetNumVariable(e.VariableEditIndex, e.VariableEditSign*e.VariableEditNum)
			case EditMp3VolumeMode:
				e.MusicVolume = e.VariableEditNum
			case EditSeVolumeMode:
				e.SeVolume = e.VariableEditNum
			case EditVoiceVolumeMode:
				e.VoiceVolume = e.VariableEditNum
			}
			if e.VariableEditMode == EditVariableIndexMode {
				e.VariableEditMode = EditVariableNumMode
			} else {
				e.VariableEditMode = EditSelectMode
			}
		case KeyEsc:
			if e.VariableEditMode == EditSelectMode {
				e.VariableEditMode = NotEditMode
				return
			}
			e.VariableEditMode = EditSelectMode
		}
	}
	// 标题栏文字由宿主显示，原版的 setCaption 在这里省略。
}

// ShiftCursorOnButton 对应 shiftCursorOnButton：把逻辑光标移到第 diff 个按钮。
func (e *Engine) ShiftCursorOnButton(diff int) {
	num := 0
	for bl := e.RootButtonLink.Next; bl != nil; bl = bl.Next {
		num++
	}
	e.ShortcutMouseLine += diff
	if e.ShortcutMouseLine < 0 {
		e.ShortcutMouseLine = num - 1
	} else if e.ShortcutMouseLine >= num {
		e.ShortcutMouseLine = 0
	}

	bl := e.RootButtonLink.Next
	for i := 0; i < e.ShortcutMouseLine && bl != nil; i++ {
		bl = bl.Next
	}
	if bl == nil {
		return
	}
	x := bl.SelectRect.X + bl.SelectRect.W/2
	y := bl.SelectRect.Y + bl.SelectRect.H/2
	if x < 0 {
		x = 0
	} else if x >= e.ScreenWidth {
		x = e.ScreenWidth - 1
	}
	if y < 0 {
		y = 0
	} else if y >= e.ScreenHeight {
		y = e.ScreenHeight - 1
	}
	x = x*e.ScreenDeviceWidth/e.ScreenWidth + e.RenderViewRect.X
	y = y*e.ScreenDeviceHeight/e.ScreenHeight + e.RenderViewRect.Y
	e.ShiftOverButton = bl.No
	e.WarpMouse(x, y)
}

// KeyDownEvent 对应 keyDownEvent。
func (e *Engine) KeyDownEvent(key int) bool {
	switch key {
	case KeyEsc:
		e.CurrentButtonState.EventType = evMouseDown
		e.CurrentButtonState.EventButton = 3 // SDL_BUTTON_RIGHT
	case KeyKpEnter:
		e.CurrentButtonState.EventType = evMouseDown
		e.CurrentButtonState.EventButton = 1 // SDL_BUTTON_LEFT
	case KeyLeft:
		e.CurrentButtonState.EventType = evMouseDown
		e.CurrentButtonState.EventButton = uint32(evMouseWheel & 0xff)
		e.CurrentButtonState.Y = 1
	case KeyRight:
		e.CurrentButtonState.EventType = evMouseDown
		e.CurrentButtonState.EventButton = uint32(evMouseWheel & 0xff)
		e.CurrentButtonState.Y = -1
	}

	ctrlPressed := false
	switch key {
	case KeyRightCtrl:
		e.CtrlPressedStatus |= 0x01
		evSetButtonStr(&e.CurrentButtonState, "CTRL")
		ctrlPressed = true
	case KeyCtrl:
		e.CtrlPressedStatus |= 0x02
		evSetButtonStr(&e.CurrentButtonState, "CTRL")
		ctrlPressed = true
	case KeyRightShift:
		e.ShiftPressedStatus |= 0x01
	case KeyShift:
		e.ShiftPressedStatus |= 0x02
	}
	if !ctrlPressed {
		return false
	}
	e.CurrentButtonState.Button = 0
	e.PlayClickVoice()
	e.StopAnimation(e.ClickstrState)
	return true
}

// KeyUpEvent 对应 keyUpEvent。
func (e *Engine) KeyUpEvent(key int) {
	switch key {
	case KeyEsc:
		e.CurrentButtonState.EventType = evMouseUp
		e.CurrentButtonState.EventButton = 3
	case KeyKpEnter:
		e.CurrentButtonState.EventType = evMouseUp
		e.CurrentButtonState.EventButton = 1
	case KeyLeft:
		e.CurrentButtonState.EventType = evMouseUp
		e.CurrentButtonState.EventButton = uint32(evMouseWheel & 0xff)
		e.CurrentButtonState.Y = 1
	case KeyRight:
		e.CurrentButtonState.EventType = evMouseUp
		e.CurrentButtonState.EventButton = uint32(evMouseWheel & 0xff)
		e.CurrentButtonState.Y = -1
	}

	switch key {
	case KeyRightCtrl:
		e.CtrlPressedStatus &^= 0x01
	case KeyCtrl:
		e.CtrlPressedStatus &^= 0x02
	case KeyRightShift:
		e.ShiftPressedStatus &^= 0x01
	case KeyShift:
		e.ShiftPressedStatus &^= 0x02
	}
}

// KeyPressEvent 对应 keyPressEvent。down 为真表示 SDL_KEYDOWN。
func (e *Engine) KeyPressEvent(key, mod int, down bool) bool {
	e.CurrentButtonState.Button = 0
	e.CurrentButtonState.DownFlag = false
	if e.AutomodeFlag {
		e.AutomodeFlag = false
		return false
	}

	if !down {
		if mod&evModAltMask != 0 && key == KeyReturn {
			e.SetFullScreen(!e.FullscreenMode)
			return true
		}
		if key == KeyF10 {
			e.StretchMode = !e.FullscreenMode
			e.SetFullScreen(!e.FullscreenMode)
			return true
		}
		if e.VariableEditMode != NotEditMode {
			e.VariableEditModeKey(key)
			return false
		}
		if e.EditFlag && key == 'z' {
			e.VariableEditMode = EditSelectMode
			e.VariableEditSign = 1
			e.VariableEditNum = 0
		}
	}

	if !down {
		e.SkipMode &^= SkipNormal
	}

	if e.ShiftPressedStatus != 0 && key == 'q' && e.CurrentMode == NormalMode {
		e.EndCommand()
	}

	if e.TrapMode&TrapLeftClick != 0 &&
		(key == KeyReturn || key == KeyKpEnter || key == KeySpace) {
		if e.TrapHandler() {
			return true
		}
	} else if e.TrapMode&TrapRightClick != 0 && key == KeyEsc {
		if e.TrapHandler() {
			return true
		}
	}

	if e.EventMode&WaitButtonMode != 0 &&
		(((!down || e.BtndownFlag) &&
			((!e.GetenterFlag && key == KeyReturn) ||
				(!e.GetenterFlag && key == KeyKpEnter))) ||
			((e.SpclclkFlag || !e.UseescspcFlag) && key == KeySpace)) {
		if key == KeyReturn || key == KeyKpEnter ||
			(e.SpclclkFlag && key == KeySpace) {
			e.CurrentButtonState.Button = e.CurrentOverButton
			if e.CurrentOverButton == -1 {
				if !e.BexecFlag {
					e.CurrentButtonState.Button = 0
				}
				evSetButtonStr(&e.CurrentButtonState, "RETURN")
			} else {
				evSetButtonStr(&e.CurrentButtonState, "S"+strconv.Itoa(e.CurrentOverButton))
				if e.BexecFlag && e.CurrentButtonLink != nil {
					cbl := e.CurrentButtonLink
					if cbl.ExbtnCtl[2] != "" {
						checkSrcRect := cbl.ImageRect
						checkDstRect := Rect{}
						e.DecodeExbtnControl(cbl.ExbtnCtl[2], &checkSrcRect, &checkDstRect)
					} else {
						e.SpriteInfo[cbl.SpriteNo].Visible = true
						e.SpriteInfo[cbl.SpriteNo].SetCell(2)
						e.DirtyRect.Add(cbl.ImageRect)
					}
					e.Flush(e.RefreshMode(), nil, true, false)
				}
			}
			if down {
				e.CurrentButtonState.DownFlag = true
			}
		} else {
			e.CurrentButtonState.Button = -1
			if !e.BexecFlag {
				e.CurrentButtonState.Button = 0
			}
			evSetButtonStr(&e.CurrentButtonState, "SPACE")
		}
		e.PlayClickVoice()
		e.StopAnimation(e.ClickstrState)
		return true
	}

	if down {
		return false
	}

	if e.EventMode&(WaitInputMode|WaitButtonMode) != 0 &&
		(e.AutoclickTime == 0 || e.EventMode&WaitButtonMode != 0) {
		switch {
		case !e.UseescspcFlag && key == KeyEsc:
			e.CurrentButtonState.Button = -1
			evSetButtonStr(&e.CurrentButtonState, "RCLICK")
			if e.RmodeFlag && e.EventMode&WaitTextMode != 0 {
				if e.RootRMenuLink.Next != nil {
					e.SystemMenuMode = SystemMenu
				} else {
					e.SystemMenuMode = SystemWindowerase
				}
			}
		case e.UseescspcFlag && key == KeyEsc:
			e.CurrentButtonState.Button = -10
		case !e.SpclclkFlag && e.UseescspcFlag && key == KeySpace:
			e.CurrentButtonState.Button = -11
		case ((!e.GetcursorFlag && key == KeyLeft) || key == 'h') &&
			(e.EventMode&WaitTextMode != 0 ||
				(e.UsewheelFlag && !e.GetcursorFlag && e.EventMode&WaitButtonMode != 0) ||
				e.SystemMenuMode == SystemLookback):
			e.CurrentButtonState.Button = -2
			evSetButtonStr(&e.CurrentButtonState, "WHEELUP")
			if e.EventMode&WaitTextMode != 0 {
				e.SystemMenuMode = SystemLookback
			}
		case ((!e.GetcursorFlag && key == KeyRight) || key == 'l') &&
			((e.EnableWheeldownAdvanceFlag && e.EventMode&WaitTextMode != 0) ||
				(e.UsewheelFlag && e.EventMode&WaitButtonMode != 0) ||
				e.SystemMenuMode == SystemLookback):
			if e.EventMode&WaitTextMode != 0 {
				e.CurrentButtonState.Button = 0
			} else {
				e.CurrentButtonState.Button = -3
			}
			evSetButtonStr(&e.CurrentButtonState, "WHEELDOWN")
		case ((!e.GetcursorFlag && key == KeyUp) || key == 'k' || key == 'p') &&
			e.EventMode&WaitButtonMode != 0:
			e.ShiftCursorOnButton(1)
			return false
		case ((!e.GetcursorFlag && key == KeyDown) || key == 'j' || key == 'n') &&
			e.EventMode&WaitButtonMode != 0:
			e.ShiftCursorOnButton(-1)
			return false
		case e.GetpageupFlag && key == KeyPageUp:
			e.CurrentButtonState.Button = -12
			evSetButtonStr(&e.CurrentButtonState, "PAGEUP")
		case e.GetpagedownFlag && key == KeyPageDown:
			e.CurrentButtonState.Button = -13
			evSetButtonStr(&e.CurrentButtonState, "PAGEDOWN")
		case e.GetenterFlag && (key == KeyReturn || key == KeyKpEnter):
			e.CurrentButtonState.Button = -19
		case e.GettabFlag && key == KeyTab:
			e.CurrentButtonState.Button = -20
		case e.GetcursorFlag && key == KeyUp:
			e.CurrentButtonState.Button = -40
			evSetButtonStr(&e.CurrentButtonState, "UP")
		case e.GetcursorFlag && key == KeyRight:
			e.CurrentButtonState.Button = -41
			evSetButtonStr(&e.CurrentButtonState, "RIGHT")
		case e.GetcursorFlag && key == KeyDown:
			e.CurrentButtonState.Button = -42
			evSetButtonStr(&e.CurrentButtonState, "DOWN")
		case e.GetcursorFlag && key == KeyLeft:
			e.CurrentButtonState.Button = -43
			evSetButtonStr(&e.CurrentButtonState, "LEFT")
		case e.GetinsertFlag && key == KeyInsert:
			e.CurrentButtonState.Button = -50
		case e.GetzxcFlag && key == 'z':
			e.CurrentButtonState.Button = -51
		case e.GetzxcFlag && key == 'x':
			e.CurrentButtonState.Button = -52
		case e.GetzxcFlag && key == 'c':
			e.CurrentButtonState.Button = -53
		case e.GetfunctionFlag && key >= KeyF1 && key <= KeyF12:
			e.CurrentButtonState.Button = -21 - (key - KeyF1)
			evSetButtonStr(&e.CurrentButtonState, "F"+strconv.Itoa(key-KeyF1+1))
		case e.BexecFlag && key >= '0' && key <= '9':
			e.CurrentButtonState.Button = -1 // dummy
			evSetButtonStr(&e.CurrentButtonState, strconv.Itoa(key-'0'))
		case e.BexecFlag && key >= 'a' && key <= 'z':
			e.CurrentButtonState.Button = -1 // dummy
			evSetButtonStr(&e.CurrentButtonState, string(rune('A'+key-'a')))
		case e.BexecFlag && (key == KeyShift || key == KeyRightShift):
			e.CurrentButtonState.Button = -1 // dummy
			evSetButtonStr(&e.CurrentButtonState, "SHIFT")
		}

		if e.CurrentButtonState.Button != 0 {
			e.StopAnimation(e.ClickstrState)
			return true
		}
	}

	if e.EventMode&WaitInputMode != 0 &&
		(e.AutoclickTime == 0 || e.EventMode&WaitButtonMode != 0) {
		if key == KeyReturn || key == KeyKpEnter || key == KeySpace {
			if e.EventMode&WaitTextMode == 0 {
				e.SkipMode |= SkipToEol
			}
			e.PlayClickVoice()
			e.StopAnimation(e.ClickstrState)
			return true
		}
	}

	if e.EventMode&WaitInputMode != 0 {
		switch {
		case key == 's' && !e.AutomodeFlag:
			e.SkipMode |= SkipNormal
			e.StopAnimation(e.ClickstrState)
			return true
		case key == 'o':
			if e.SkipMode&SkipToEop != 0 {
				e.SkipMode &^= SkipToEop
			} else {
				e.SkipMode |= SkipToEop
			}
			if e.SkipMode&SkipToEop != 0 {
				e.StopAnimation(e.ClickstrState)
				return true
			}
		case key == 'a' && !e.AutomodeFlag:
			e.AutomodeFlag = true
			e.SkipMode &^= SkipNormal
			e.StopAnimation(e.ClickstrState)
			return true
		case key == '0':
			e.TextSpeedNo++
			if e.TextSpeedNo > 2 {
				e.TextSpeedNo = 0
			}
			e.SentenceFont.WaitTime = -1
		case key == '1':
			e.TextSpeedNo = 0
			e.SentenceFont.WaitTime = -1
		case key == '2':
			e.TextSpeedNo = 1
			e.SentenceFont.WaitTime = -1
		case key == '3':
			e.TextSpeedNo = 2
			e.SentenceFont.WaitTime = -1
		}
	}

	if e.EventMode&(WaitInputMode|WaitButtonMode) != 0 && key == 'f' {
		// alt+f 切换全屏
		if e.FullscreenMode {
			e.Menu_windowCommand()
		} else {
			e.Menu_fullCommand()
		}
	}
	return false
}

// HandleBreakEvent 对应 ONS_BREAK_EVENT 分支，返回是否应退出 runEventLoop。
func (e *Engine) HandleBreakEvent() bool {
	if e.EventMode&WaitVoiceMode != 0 && e.WaveChannels[0] != "" {
		e.NextTime = -1
		e.TimerEvent(false)
		return false
	}

	if e.AutomodeFlag || e.AutoclickTime > 0 {
		e.CurrentButtonState.Button = 0
	} else if e.UsewheelFlag {
		e.CurrentButtonState.Button = -5
		evSetButtonStr(&e.CurrentButtonState, "TIMEOUT")
	} else {
		e.CurrentButtonState.Button = -2
		evSetButtonStr(&e.CurrentButtonState, "TIMEOUT")
	}

	if e.EventMode&(WaitInputMode|WaitButtonMode) != 0 &&
		(e.ClickstrState == ClickWait || e.ClickstrState == ClickNewpage) {
		e.PlayClickVoice()
		e.StopAnimation(e.ClickstrState)
	}
	return true
}

// TimerEvent 对应 timerEvent，返回是否应退出 runEventLoop。
// 原版到期时 SDL_PushEvent(ONS_BREAK_EVENT)，这里直接处理 break。
func (e *Engine) TimerEvent(initFlag bool) bool {
	currentTime := e.Now()
	remainingTime := e.NextTime
	if e.NextTime > 0 {
		remainingTime -= currentTime
		if remainingTime < 0 {
			remainingTime = 0
		}
	}

	if remainingTime == 0 && !initFlag {
		return e.HandleBreakEvent()
	}

	duration := 0
	if e.EventMode&WaitTimerMode != 0 {
		e.ProceedAnimation(currentTime)
		duration = e.CalcDurationToNextAnimation() - currentTime
		if duration < 0 {
			duration = 0
		}
	}

	if remainingTime == 0 && initFlag {
		return e.HandleBreakEvent()
	}

	if duration > 0 {
		if duration > remainingTime && remainingTime > 0 {
			duration = remainingTime
		}
		e.Bridge.TimerDeadline = int64(currentTime + duration)
	} else if remainingTime > 0 {
		e.Bridge.TimerDeadline = int64(currentTime + remainingTime)
	}
	return false
}

// RunEventLoop 对应 runEventLoop。
//
// waitCount 是当前等待位掩码（event_mode），传给 StepForWait 决定让出原因；
// 到期时间放在 e.NextTime / e.Bridge.TimerDeadline。
func (e *Engine) RunEventLoop(waitCount int) {
	for {
		event := e.awaitHostEvent(waitCount)
		switch event.Kind {
		case HostPointerMove:
			if e.MouseMoveEvent(event.X, event.Y) {
				return
			}
			if e.BtndownFlag {
				btn := event.Button
				if btn == 0 {
					btn = 1
				}
				if e.MousePressEvent(evMouseDown, btn, event.X, event.Y, false) {
					return
				}
			}

		case HostPointerDown:
			e.CurrentButtonState.EventType = evMouseDown
			e.CurrentButtonState.EventButton = uint32(event.Button)
			if !e.BtndownFlag {
				continue
			}
			if e.MousePressEvent(evMouseDown, event.Button, event.X, event.Y, false) {
				return
			}

		case HostPointerUp:
			e.CurrentButtonState.EventType = evMouseUp
			e.CurrentButtonState.EventButton = uint32(event.Button)
			if e.MousePressEvent(evMouseUp, event.Button, event.X, event.Y, false) {
				return
			}

		case HostPointerTap:
			// 轻点：等价于左键按下再抬起，这里只处理抬起。
			if e.MouseMoveEvent(event.X, event.Y) {
				return
			}
			e.CurrentButtonState.EventType = evMouseUp
			e.CurrentButtonState.EventButton = 1
			if e.MousePressEvent(evMouseUp, 1, event.X, event.Y, false) {
				return
			}

		case HostRightClick:
			// 与右键抬起完全相同。
			e.CurrentButtonState.EventType = evMouseUp
			e.CurrentButtonState.EventButton = 3
			if e.MousePressEvent(evMouseUp, 3, event.X, event.Y, false) {
				return
			}

		case HostWheel:
			if e.MouseWheelEvent(event.Wheel) {
				return
			}

		case HostKeyDown:
			ret := e.KeyDownEvent(event.Key)
			if e.BtndownFlag {
				ret = e.KeyPressEvent(event.Key, event.Mod, true) || ret
			}
			if ret {
				return
			}

		case HostKeyUp:
			e.KeyUpEvent(event.Key)
			if e.KeyPressEvent(event.Key, event.Mod, false) {
				return
			}

		case HostChoice:
			// 宿主点了第 N 个选择肢：select 命令读取 button-1。
			e.CurrentButtonState.Button = event.Choice + 1
			if name := e.SelectvoiceFileNames[SelectvoiceSelect]; name != "" {
				e.PlaySound(name, SoundChunk, false, MixWaveChannel)
			}
			e.StopAnimation(e.ClickstrState)
			return

		case HostTick:
			// 宿主 tick 推进引擎时钟；动画与定时器都以它为准。
			e.Bridge.NowMS += int64(e.Bridge.TickMS)
			if e.Bridge.TimerDeadline == 0 ||
				int64(e.Now()) >= e.Bridge.TimerDeadline {
				e.Bridge.TimerDeadline = 0
				if e.TimerEvent(false) {
					return
				}
			}

		case HostAudioDone:
			e.FlushEventSub(event)
			if event.Channel != 0 || e.EventMode&WaitVoiceMode == 0 {
				continue
			}
			e.EventMode &^= WaitVoiceMode
			if e.HandleBreakEvent() {
				return
			}

		case HostReleaseAll:
			// 宿主进入后台：释放所有按键状态。
			e.CtrlPressedStatus = 0
			e.ShiftPressedStatus = 0
			e.CurrentButtonState.DownFlag = false
			e.BtndownFlag = false
			e.NumFingers = 0

		case HostCancelPress:
			e.CurrentButtonState.DownFlag = false
			e.BtndownFlag = false

		case HostLoadSlot:
			// 读档后旧调用栈已无意义：LoadSaveFile 恢复了脚本位置与引擎状态，
			// 用 vmRestart 让协程退出，session 随后在新协程里继续。
			if e.LoadSaveFile(event.Choice) == 0 {
				e.runLuaLoadCallback(event.Choice)
				panic(vmRestart{})
			}
			return

		case HostShutdown:
			e.EndCommand()
			return
		}
	}
}
