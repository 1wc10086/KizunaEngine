package runtime

import (
	"fmt"

	"kizuna/enginego/core"
)

// 本文件是 ONScripter_rmenu.cpp 的移植：右键系统菜单、存读档界面、
// 回想、确认对话框与窗口擦除。
//
// 文字仍然只产出 run：菜单里的文字用 DrawString 写进 accumulation 的文字层，
// 按钮文字挂在临时 ButtonLink 的动画上，由 ComposeFrame 重放。

// 对话框与消息文本（UTF-8 字面量，绘制前统一转成剧本编码）。
const (
	dialogW       = 241
	dialogH       = 167
	dialogHeader  = 32
	dialogFooter  = 64
	dialogButtonW = 96
	dialogButtonH = 42

	msgSaveExist    = "%s%s %s/%s—%s:%s"
	msgSaveEmpty    = "%s%s ————————"
	msgSaveConfirm  = "`Save slot %s%s?"
	msgLoadConfirm  = "`Load slot %s%s?"
	msgResetConfirm = "`Return Title?"
	msgEndConfirm   = "`Exit Game?"
	msgYes          = "Yes"
	msgNo           = "No"
	msgOK           = "OK"
	msgCancel       = "Cancel"
)

// drawUTF8 把 UTF-8 文本转成剧本编码后交给 DrawString。
func (e *Engine) drawUTF8(text string, color [3]uint8, info *Font, flush bool, surface *Surface, cache *Animation) {
	e.DrawString(string(e.Script.EncodeText(text)), color, info, flush, surface, nil, cache, true)
}

// utf8Units 返回 UTF-8 文本在字体网格里的半角格数。
func (e *Engine) utf8Units(text string) int {
	return e.HalfWidthUnits(e.Script.EncodeText(text))
}

// EnterSystemCall 对应 ONScripter::enterSystemCall：保存被系统界面遮蔽的状态。
func (e *Engine) EnterSystemCall() {
	e.ShelterTextRuns = append(e.ShelterTextRuns[:0], e.TextRuns...)
	if e.RootButtonLink.Next != nil {
		e.ShelterButtonLink = *e.RootButtonLink.Next
	}
	e.RootButtonLink.Next = nil
	if e.RootSelectLink.Next != nil {
		e.ShelterSelectLink = *e.RootSelectLink.Next
	}
	e.RootSelectLink.Next = nil
	e.ShelterEventMode = e.EventMode
	e.ShelterMouseState.X = e.LastMouseState.X
	e.ShelterMouseState.Y = e.LastMouseState.Y
	e.EventMode = IdleEventMode
	e.ShelterDisplayMode = e.DisplayMode
	e.DisplayMode = DisplayModeText
	e.ShelterDrawCursorFlag = e.DrawCursorFlag
	e.DrawCursorFlag = false
}

// LeaveSystemCall 对应 ONScripter::leaveSystemCall。
func (e *Engine) LeaveSystemCall(restoreFlag bool) {
	e.CurrentFont = &e.SentenceFont
	e.DisplayMode = e.ShelterDisplayMode
	if restoreFlag {
		e.CurrentPage = e.CachedPage
		e.TextRuns = append(e.TextRuns[:0], e.ShelterTextRuns...)
		if e.BackupSurface != nil && e.TextInfo.ImageSurface != nil {
			e.TextInfo.ImageSurface.CopyFrom(e.BackupSurface,
				Rect{X: 0, Y: 0, W: e.BackupSurface.W, H: e.BackupSurface.H}, 0, 0)
		}
		e.RootButtonLink.Next = &e.ShelterButtonLink
		e.RootSelectLink.Next = &e.ShelterSelectLink
		e.EventMode = e.ShelterEventMode
		e.DrawCursorFlag = e.ShelterDrawCursorFlag
		if e.EventMode&WaitButtonMode != 0 {
			e.WarpMouse(e.ShelterMouseState.X, e.ShelterMouseState.Y)
		}
	}
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	e.Flush(e.RefreshMode(), nil, true, false)
	e.RefreshMouseOverButton()
	e.SystemMenuMode = SystemNull
}

// ExecuteSystemCall 对应 ONScripter::executeSystemCall。
func (e *Engine) ExecuteSystemCall() int {
	if e.TextInfo.ImageSurface != nil && e.BackupSurface != nil {
		e.BackupSurface.CopyFrom(e.TextInfo.ImageSurface,
			Rect{X: 0, Y: 0, W: e.TextInfo.ImageSurface.W, H: e.TextInfo.ImageSurface.H}, 0, 0)
	}
	e.EnterSystemCall()
	for e.SystemMenuMode != SystemNull {
		e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
		switch e.SystemMenuMode {
		case SystemSkip:
			e.ExecuteSystemSkip()
			return 2
		case SystemReset:
			if e.ExecuteSystemReset() {
				return 1
			}
		case SystemSave:
			e.ExecuteSystemSave()
		case SystemLoad:
			if e.ExecuteSystemLoad() {
				return 1
			}
		case SystemLookback:
			e.ExecuteSystemLookback()
		case SystemWindowerase:
			e.ExecuteWindowErase()
		case SystemMenu:
			e.ExecuteSystemMenu()
		case SystemAutomode:
			e.ExecuteSystemAutomode()
			return 2
		case SystemEnd:
			e.ExecuteSystemEnd()
		default:
			e.LeaveSystemCall(true)
		}
	}
	return 0
}

// ExecuteSystemMenu 对应 ONScripter::executeSystemMenu。
func (e *Engine) ExecuteSystemMenu() {
	e.CurrentFont = &e.MenuFont
	if name := e.MenuselectvoiceFileNames[MenuselectvoiceOpen]; name != "" {
		e.PlaySound(name, SoundChunk, false, MixWaveChannel)
	}
	e.clearTextLayer()
	e.Flush(e.RefreshMode(), nil, true, false)

	e.MenuFont.NumXY[0] = max(1, e.RMenuLinkWidth)
	e.MenuFont.NumXY[1] = max(1, e.RMenuLinkNum)
	e.MenuFont.TopXY[0] = (e.ScreenWidth*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[0]*e.MenuFont.PitchXY[0]) / 2
	e.MenuFont.TopXY[1] = (e.ScreenHeight*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[1]*e.MenuFont.PitchXY[1]) / 2
	e.MenuFont.SetXY((e.MenuFont.NumXY[0]-e.RMenuLinkWidth)/2, (e.MenuFont.NumXY[1]-e.RMenuLinkNum)/2)

	counter := 1
	for link := e.RootRMenuLink.Next; link != nil; link = link.Next {
		button := e.GetSelectableSentence(link.Label, &e.MenuFont, false, false)
		e.RootButtonLink.Insert(button)
		button.No = counter
		counter++
		e.Flush(e.RefreshMode(), nil, true, false)
	}
	e.FlushEvent()
	e.RefreshMouseOverButton()

	e.EventMode = WaitButtonMode
	for {
		e.WaitEventSub(-1)
		if e.CurrentButtonState.Button != 0 {
			break
		}
	}
	e.DeleteButtonLink()

	if e.CurrentButtonState.Button == -1 {
		if name := e.MenuselectvoiceFileNames[MenuselectvoiceCancel]; name != "" {
			e.PlaySound(name, SoundChunk, false, MixWaveChannel)
		}
		e.LeaveSystemCall(true)
		return
	}
	if name := e.MenuselectvoiceFileNames[MenuselectvoiceClick]; name != "" {
		e.PlaySound(name, SoundChunk, false, MixWaveChannel)
	}
	counter = 1
	for link := e.RootRMenuLink.Next; link != nil; link = link.Next {
		if e.CurrentButtonState.Button == counter {
			e.SystemMenuMode = link.SystemCallNo
			break
		}
		counter++
	}
}

// ExecuteSystemSkip 对应 ONScripter::executeSystemSkip。
func (e *Engine) ExecuteSystemSkip() {
	e.SkipMode |= SkipNormal
	e.LeaveSystemCall(true)
}

// ExecuteSystemAutomode 对应 ONScripter::executeSystemAutomode。
func (e *Engine) ExecuteSystemAutomode() {
	e.AutomodeFlag = true
	e.SkipMode &^= SkipNormal
	core.Logf("systemcall_automode: change to automode")
	e.LeaveSystemCall(true)
}

// ExecuteSystemReset 对应 ONScripter::executeSystemReset。
func (e *Engine) ExecuteSystemReset() bool {
	if e.ExecuteSystemYesNo(SystemReset, 0) {
		e.ResetCommand()
		e.LeaveSystemCall(false)
		return true
	}
	e.LeaveSystemCall(true)
	return false
}

// ExecuteSystemEnd 对应 ONScripter::executeSystemEnd。
func (e *Engine) ExecuteSystemEnd() {
	if e.ExecuteSystemYesNo(SystemEnd, 0) {
		e.EndCommand()
	} else {
		e.LeaveSystemCall(true)
	}
}

// ExecuteWindowErase 对应 ONScripter::executeWindowErase。
func (e *Engine) ExecuteWindowErase() {
	if e.WindowchipSpriteNo >= 0 {
		e.SpriteInfo[e.WindowchipSpriteNo].Visible = false
	}
	e.DisplayMode = DisplayModeNormal
	mode := RefreshNormalMode
	if e.ModeSayaFlag {
		mode = RefreshSayaMode
	}
	e.Flush(mode, nil, true, false)
	e.EventMode = WaitTimerMode | WaitButtonMode
	e.WaitEventSub(-1)
	if e.WindowchipSpriteNo >= 0 {
		e.SpriteInfo[e.WindowchipSpriteNo].Visible = true
	}
	e.LeaveSystemCall(true)
}

// ExecuteSystemLoad 对应 ONScripter::executeSystemLoad。
func (e *Engine) ExecuteSystemLoad() bool {
	e.CurrentFont = &e.MenuFont
	e.clearTextLayer()

	e.MenuFont.NumXY[0] = (len(e.SaveItemName)+1)/2 + 2 + 13
	e.MenuFont.NumXY[1] = e.NumSaveFile + 2
	e.MenuFont.TopXY[0] = (e.ScreenWidth*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[0]*e.MenuFont.PitchXY[0]) / 2
	e.MenuFont.TopXY[1] = (e.ScreenHeight*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[1]*e.MenuFont.PitchXY[1]) / 2
	e.MenuFont.SetXY((e.MenuFont.NumXY[0]-e.utf8Units(e.LoadMenuName)/2)/2, 0)
	white := [3]uint8{0xff, 0xff, 0xff}
	e.drawUTF8(e.LoadMenuName, white, &e.MenuFont, true, e.AccumulationSurface, &e.TextInfo)
	e.MenuFont.NewLine()
	e.MenuFont.NewLine()
	e.Flush(e.RefreshMode(), nil, true, false)

	var saveFileInfo SaveFileInfo
	for i := 1; i <= e.NumSaveFile; i++ {
		e.SearchSaveFile(&saveFileInfo, i)
		e.MenuFont.SetXY((e.MenuFont.NumXY[0]-(len(e.SaveItemName)/2+15))/2, -1)
		var buffer string
		nofileFlag := false
		if saveFileInfo.Valid {
			buffer = fmt.Sprintf(msgSaveExist, e.SaveItemName, saveFileInfo.SjisNo,
				saveFileInfo.SjisMonth, saveFileInfo.SjisDay, saveFileInfo.SjisHour, saveFileInfo.SjisMinute)
		} else {
			buffer = fmt.Sprintf(msgSaveEmpty, e.SaveItemName, saveFileInfo.SjisNo)
			nofileFlag = true
		}
		button := e.GetSelectableSentence(string(e.Script.EncodeText(buffer)), &e.MenuFont, false, nofileFlag)
		e.RootButtonLink.Insert(button)
		button.No = i
		e.Flush(e.RefreshMode(), nil, true, false)
	}
	e.RefreshMouseOverButton()

	e.EventMode = WaitButtonMode
	for {
		e.WaitEventSub(-1)
		if e.CurrentButtonState.Button > 0 {
			e.SearchSaveFile(&saveFileInfo, e.CurrentButtonState.Button)
			if !saveFileInfo.Valid {
				continue
			}
		}
		if e.CurrentButtonState.Button != 0 {
			break
		}
	}

	if e.CurrentButtonState.Button > 0 {
		fileNo := e.CurrentButtonState.Button
		e.DeleteButtonLink()
		if e.ExecuteSystemYesNo(SystemLoad, fileNo) {
			e.CurrentFont = &e.SentenceFont
			e.SystemMenuMode = 0 // 让 mp3stopCommand 处理淡出
			if e.LoadSaveFile(fileNo) != 0 {
				return false
			}
			e.LeaveSystemCall(false)
			e.SaveonFlag = true
			e.InternalSaveonFlag = true
			e.TextOnFlag = false
			e.IndentOffset = 0
			e.LineEnterStatus = 0
			e.PageEnterStatus = 0
			e.StringBufferOffset = 0
			e.BreakFlag = false
			e.FlushEvent()
			e.runLuaLoadCallback(fileNo)
			if e.LoadgosubLabel != "" {
				e.GosubReal(e.LoadgosubLabel, e.Script.GetCurrent(false), false)
			}
			return true
		}
		return false
	}
	e.DeleteButtonLink()
	e.LeaveSystemCall(true)
	return false
}

// ExecuteSystemSave 对应 ONScripter::executeSystemSave。
func (e *Engine) ExecuteSystemSave() {
	e.CurrentFont = &e.MenuFont
	e.clearTextLayer()

	e.MenuFont.NumXY[0] = (len(e.SaveItemName)+1)/2 + 2 + 13
	e.MenuFont.NumXY[1] = e.NumSaveFile + 2
	e.MenuFont.TopXY[0] = (e.ScreenWidth*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[0]*e.MenuFont.PitchXY[0]) / 2
	e.MenuFont.TopXY[1] = (e.ScreenHeight*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[1]*e.MenuFont.PitchXY[1]) / 2
	e.MenuFont.SetXY((e.MenuFont.NumXY[0]-e.utf8Units(e.SaveMenuName)/2)/2, 0)
	white := [3]uint8{0xff, 0xff, 0xff}
	e.drawUTF8(e.SaveMenuName, white, &e.MenuFont, true, e.AccumulationSurface, &e.TextInfo)
	e.MenuFont.NewLine()
	e.MenuFont.NewLine()
	e.Flush(e.RefreshMode(), nil, true, false)

	for i := 1; i <= e.NumSaveFile; i++ {
		var saveFileInfo SaveFileInfo
		e.SearchSaveFile(&saveFileInfo, i)
		e.MenuFont.SetXY((e.MenuFont.NumXY[0]-(len(e.SaveItemName)/2+15))/2, -1)
		var buffer string
		nofileFlag := false
		if saveFileInfo.Valid {
			buffer = fmt.Sprintf(msgSaveExist, e.SaveItemName, saveFileInfo.SjisNo,
				saveFileInfo.SjisMonth, saveFileInfo.SjisDay, saveFileInfo.SjisHour, saveFileInfo.SjisMinute)
		} else {
			buffer = fmt.Sprintf(msgSaveEmpty, e.SaveItemName, saveFileInfo.SjisNo)
			nofileFlag = true
		}
		button := e.GetSelectableSentence(string(e.Script.EncodeText(buffer)), &e.MenuFont, false, nofileFlag)
		e.RootButtonLink.Insert(button)
		button.No = i
		e.Flush(e.RefreshMode(), nil, true, false)
	}
	e.RefreshMouseOverButton()

	e.EventMode = WaitButtonMode
	for {
		e.WaitEventSub(-1)
		if e.CurrentButtonState.Button != 0 {
			break
		}
	}
	e.DeleteButtonLink()
	if e.CurrentButtonState.Button > 0 {
		fileNo := e.CurrentButtonState.Button
		if e.ExecuteSystemYesNo(SystemSave, fileNo) {
			if e.SaveonFlag && e.InternalSaveonFlag {
				e.StoreSaveFile()
			}
			e.WriteSaveFile(fileNo, "")
			e.LeaveSystemCall(true)
		}
		return
	}
	e.LeaveSystemCall(true)
}

// ExecuteSystemYesNo 对应 ONScripter::executeSystemYesNo。
func (e *Engine) ExecuteSystemYesNo(caller, fileNo int) bool {
	e.CurrentFont = &e.MenuFont
	e.clearTextLayer()
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)

	var name string
	switch caller {
	case SystemSave, SystemLoad:
		var info SaveFileInfo
		e.SearchSaveFile(&info, fileNo)
		if caller == SystemSave {
			name = fmt.Sprintf(msgSaveConfirm, e.SaveItemName, info.SjisNo)
		} else {
			name = fmt.Sprintf(msgLoadConfirm, e.SaveItemName, info.SjisNo)
		}
	case SystemReset:
		name = msgResetConfirm
	case SystemEnd:
		name = msgEndConfirm
	}

	e.MenuFont.NumXY[0] = max(1, e.utf8Units(name)/2)
	e.MenuFont.NumXY[1] = 3
	e.MenuFont.TopXY[0] = (e.ScreenWidth*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[0]*e.MenuFont.PitchXY[0]) / 2
	e.MenuFont.TopXY[1] = (e.ScreenHeight*e.ScreenRatio2/e.ScreenRatio1 - e.MenuFont.NumXY[1]*e.MenuFont.PitchXY[1]) / 2
	e.MenuFont.SetXY(0, 0)
	white := [3]uint8{0xff, 0xff, 0xff}
	e.drawUTF8(name, white, &e.MenuFont, true, e.AccumulationSurface, &e.TextInfo)
	e.Flush(e.RefreshMode(), nil, true, false)

	offset1 := max(1, e.utf8Units(name)/5)
	offset2 := max(1, e.utf8Units(name)/2-offset1)
	e.MenuFont.SetXY(offset1-2, 2)
	button := e.GetSelectableSentence(string(e.Script.EncodeText(msgYes)), &e.MenuFont, false, false)
	e.RootButtonLink.Insert(button)
	button.No = 1
	e.MenuFont.SetXY(offset2, 2)
	button = e.GetSelectableSentence(string(e.Script.EncodeText(msgNo)), &e.MenuFont, false, false)
	e.RootButtonLink.Insert(button)
	button.No = 2
	e.Flush(e.RefreshMode(), nil, true, false)
	e.RefreshMouseOverButton()

	e.EventMode = WaitButtonMode
	for {
		e.WaitEventSub(-1)
		if e.CurrentButtonState.Button != 0 {
			break
		}
	}
	e.DeleteButtonLink()
	if e.CurrentButtonState.Button == 1 {
		if name := e.MenuselectvoiceFileNames[MenuselectvoiceYes]; name != "" {
			e.PlaySound(name, SoundChunk, false, MixWaveChannel)
		}
		return true
	}
	if name := e.MenuselectvoiceFileNames[MenuselectvoiceNo]; name != "" {
		e.PlaySound(name, SoundChunk, false, MixWaveChannel)
	}
	return false
}

// SetupLookbackButton 对应 ONScripter::setupLookbackButton。
func (e *Engine) SetupLookbackButton() {
	e.DeleteButtonLink()
	if e.CurrentPage == nil {
		return
	}
	if e.CurrentPage.Previous != nil && e.CurrentPage.Previous.TextCount > 0 && e.CurrentPage != e.StartPage {
		button := &ButtonLink{No: 1}
		e.RootButtonLink.Insert(button)
		if e.LookbackSp[0] >= 0 {
			button.ButtonType = SpriteButton
			button.SpriteNo = e.LookbackSp[0]
			si := &e.SpriteInfo[button.SpriteNo]
			si.Visible = true
			button.SelectRect = si.Pos
			button.ImageRect = si.Pos
		} else {
			button.ButtonType = LookbackButton
			button.SelectRect = e.SentenceFontInfo.Pos
			button.SelectRect.H /= 3
			button.ShowFlag = 2
			button.Anim[0] = &e.LookbackInfo[0]
			button.Anim[1] = &e.LookbackInfo[1]
			button.ImageRect.X = e.SentenceFontInfo.Pos.X + e.SentenceFontInfo.Pos.W - button.Anim[0].Pos.W
			button.ImageRect.Y = e.SentenceFontInfo.Pos.Y
			button.ImageRect.W = button.Anim[0].Pos.W
			button.ImageRect.H = button.Anim[0].Pos.H
			button.Anim[0].Pos.X = button.ImageRect.X
			button.Anim[1].Pos.X = button.ImageRect.X
			button.Anim[0].Pos.Y = button.ImageRect.Y
			button.Anim[1].Pos.Y = button.ImageRect.Y
		}
	} else if e.LookbackSp[0] >= 0 {
		e.SpriteInfo[e.LookbackSp[0]].Visible = false
	}

	if e.CurrentPage.Next != e.CachedPage {
		button := &ButtonLink{No: 2}
		e.RootButtonLink.Insert(button)
		if e.LookbackSp[1] >= 0 {
			button.ButtonType = SpriteButton
			button.SpriteNo = e.LookbackSp[1]
			si := &e.SpriteInfo[button.SpriteNo]
			si.Visible = true
			button.SelectRect = si.Pos
			button.ImageRect = si.Pos
		} else {
			button.ButtonType = LookbackButton
			button.SelectRect = e.SentenceFontInfo.Pos
			button.SelectRect.Y += e.SentenceFontInfo.Pos.H * 2 / 3
			button.SelectRect.H /= 3
			button.ShowFlag = 2
			button.Anim[0] = &e.LookbackInfo[2]
			button.Anim[1] = &e.LookbackInfo[3]
			button.ImageRect.X = e.SentenceFontInfo.Pos.X + e.SentenceFontInfo.Pos.W - button.Anim[0].Pos.W
			button.ImageRect.Y = e.SentenceFontInfo.Pos.Y + e.SentenceFontInfo.Pos.H - button.Anim[0].Pos.H
			button.ImageRect.W = button.Anim[0].Pos.W
			button.ImageRect.H = button.Anim[0].Pos.H
			button.Anim[0].Pos.X = button.ImageRect.X
			button.Anim[1].Pos.X = button.ImageRect.X
			button.Anim[0].Pos.Y = button.ImageRect.Y
			button.Anim[1].Pos.Y = button.ImageRect.Y
		}
	} else if e.LookbackSp[1] >= 0 {
		e.SpriteInfo[e.LookbackSp[1]].Visible = false
	}
}

// ExecuteSystemLookback 对应 ONScripter::executeSystemLookback。
func (e *Engine) ExecuteSystemLookback() {
	e.CurrentFont = &e.SentenceFont
	if e.CurrentPage == nil {
		return
	}
	e.CurrentPage = e.CurrentPage.Previous
	if e.CurrentPage == nil || e.CurrentPage.TextCount == 0 {
		if e.LookbackSp[0] >= 0 {
			e.SpriteInfo[e.LookbackSp[0]].Visible = false
		}
		if e.LookbackSp[1] >= 0 {
			e.SpriteInfo[e.LookbackSp[1]].Visible = false
		}
		e.LeaveSystemCall(true)
		return
	}
	for {
		e.SetupLookbackButton()
		e.RefreshMouseOverButton()
		e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
		e.Flush(e.RefreshMode()&^RefreshTextMode, nil, true, false)

		saved := e.SentenceFont.Color
		e.SentenceFont.Color = e.LookbackColor
		e.RestoreTextBuffer(e.AccumulationSurface)
		e.SentenceFont.Color = saved
		e.Flush(RefreshNoneMode, nil, true, false)

		e.EventMode = WaitButtonMode
		e.WaitEventSub(-1)
		if e.CurrentButtonState.Button == 0 ||
			(e.CurrentPage == e.StartPage && e.CurrentButtonState.Button == -2) {
			continue
		}
		if e.CurrentButtonState.Button == -1 ||
			(e.CurrentButtonState.Button == -3 && e.CurrentPage.Next == e.CachedPage) ||
			e.CurrentButtonState.Button <= -4 {
			e.EventMode = IdleEventMode
			e.DeleteButtonLink()
			if e.LookbackSp[0] >= 0 {
				e.SpriteInfo[e.LookbackSp[0]].Visible = false
			}
			if e.LookbackSp[1] >= 0 {
				e.SpriteInfo[e.LookbackSp[1]].Visible = false
			}
			e.LeaveSystemCall(true)
			return
		}
		if e.CurrentButtonState.Button == 1 || e.CurrentButtonState.Button == -2 {
			e.CurrentPage = e.CurrentPage.Previous
		} else {
			e.CurrentPage = e.CurrentPage.Next
		}
	}
}

// BuildDialog 对应 ONScripter::buildDialog：画确认框的底图与按钮。
func (e *Engine) BuildDialog(yesnoFlag bool, mes1, mes2 string) {
	s := NewSurface(dialogW, dialogH)
	s.Fill(ARGB(255, 255, 255, 255))
	s.FillRect(Rect{X: 2, Y: dialogHeader, W: dialogW - 4, H: dialogH - dialogHeader - 2}, ARGB(255, 105, 105, 105))
	s.FillRect(Rect{X: 3, Y: dialogHeader + 1, W: dialogW - 6, H: dialogH - dialogHeader - 4}, ARGB(255, 255, 255, 255))
	s.FillRect(Rect{X: 3, Y: dialogH - 3 - dialogFooter, W: dialogW - 6, H: dialogFooter}, ARGB(255, 240, 240, 240))

	e.DialogInfo.DeleteSurface(true)
	e.DialogInfo.NumOfCells = 1
	e.DialogInfo.SetImage(s)
	e.DialogInfo.Pos.X = (e.ScreenWidth - e.DialogInfo.Pos.W) / 2
	e.DialogInfo.Pos.Y = (e.ScreenHeight - e.DialogInfo.Pos.H) / 2

	// 文字：原版画进对话框位图；这里收集成绝对坐标的 run。
	e.DialogTextRuns = e.DialogTextRuns[:0]
	sink := &e.DialogTextRuns
	oldSink := e.RunSink
	e.RunSink = sink
	black := [3]uint8{0, 0, 0}

	e.DialogFont.TopXY[0] = e.DialogInfo.Pos.X + 7
	e.DialogFont.TopXY[1] = e.DialogInfo.Pos.Y + dialogHeader + 5
	e.DialogFont.NumXY[0] = (dialogW - 7*2) / max(1, e.DialogFont.PitchXY[0])
	e.DialogFont.NumXY[1] = 3
	e.DialogFont.Clear()
	e.drawUTF8(mes1, black, &e.DialogFont, false, nil, nil)

	e.DialogFont.TopXY[0] = e.DialogInfo.Pos.X + 5
	e.DialogFont.TopXY[1] = e.DialogInfo.Pos.Y + (dialogHeader-e.DialogFont.FontSizeXY[1])/2
	e.DialogFont.SetLineArea(max(1, e.utf8Units(mes2)/2+1))
	e.DialogFont.Clear()
	e.drawUTF8(mes2, black, &e.DialogFont, false, nil, nil)
	e.RunSink = oldSink

	messages := [2]string{msgYes, msgNo}
	if !yesnoFlag {
		messages = [2]string{msgOK, msgCancel}
	}
	for i := 0; i < 2; i++ {
		bs := NewSurface(dialogButtonW*2, dialogButtonH)
		for j := 0; j < 2; j++ {
			x := dialogButtonW * j
			bs.FillRect(Rect{X: x, Y: 0, W: dialogButtonW, H: dialogButtonH}, ARGB(255, 105, 105, 105))
			bs.FillRect(Rect{X: x, Y: 0, W: dialogButtonW - 1, H: dialogButtonH - 1}, ARGB(255, 255, 255, 255))
			bs.FillRect(Rect{X: x + 1, Y: 1, W: dialogButtonW - 2, H: dialogButtonH - 2}, ARGB(255, 227, 227, 227))
			col := uint8(240)
			if j == 1 {
				col = 214
			}
			bs.FillRect(Rect{X: x + 2, Y: 2, W: dialogButtonW - 6, H: dialogButtonH - 6}, ARGB(255, col, col, col))
		}

		btn := &ButtonLink{No: i + 1, ButtonType: TmpSpriteButton}
		btn.Anim[0] = NewAnimation()
		btn.Anim[0].NumOfCells = 2
		btn.Anim[0].SetImage(bs)
		btn.ShowFlag = 1
		btn.Anim[0].Pos.X = e.DialogInfo.Pos.X + (dialogW-3-(dialogButtonW+8)*(2-i))*e.ScreenRatio1/e.ScreenRatio2
		btn.Anim[0].Pos.Y = e.DialogInfo.Pos.Y + (dialogH-3-(dialogFooter+dialogButtonH)/2)*e.ScreenRatio1/e.ScreenRatio2
		btn.Anim[0].Visible = true
		btn.SelectRect = btn.Anim[0].Pos
		btn.ImageRect = btn.Anim[0].Pos
		e.RootButtonLink.Insert(btn)

		// 按钮文字按绝对坐标单独排版（两格：普通/悬停）。
		rect := Rect{X: 2, Y: 2, W: dialogButtonW - 4, H: dialogButtonH - 4}
		e.DialogFont.TopXY[0] = btn.Anim[0].Pos.X + rect.X + (rect.W-e.utf8Units(messages[i])*e.DialogFont.PitchXY[0]/2)/2
		e.DialogFont.TopXY[1] = btn.Anim[0].Pos.Y + rect.Y + (rect.H-e.DialogFont.FontSizeXY[1])/2
		e.DialogFont.SetLineArea(max(1, e.utf8Units(messages[i])/2+1))
		e.DialogFont.Clear()
		e.RunSink = sink
		e.drawUTF8(messages[i], black, &e.DialogFont, false, nil, nil)
		e.RunSink = oldSink
	}
}
