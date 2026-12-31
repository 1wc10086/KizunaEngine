package runtime

import (
	"kizuna/enginego/core"
)

// 本文件是 ONScripter_command.cpp 第 49..776 行的移植：
// yesnoboxCommand .. setcursorCommand。

// YesnoboxCommand 对应 ONScripter::yesnoboxCommand。
func (e *Engine) YesnoboxCommand() int {
	yesnoFlag := true
	if e.Script.IsName("okcancelbox") {
		yesnoFlag = false
	}

	e.Script.ReadInt()
	e.Script.PushVariable()

	e.Script.ReadStr()
	mes1 := string(e.Script.SaveStringBuffer())
	mes2 := string(e.Script.ReadStr())
	tmpButtonLink := e.RootButtonLink.Next
	e.RootButtonLink.Next = nil
	e.BuildDialog(yesnoFlag, mes1, mes2)

	e.ShowDialogFlag = true
	e.DirtyRect.Add(e.DialogInfo.Pos)
	e.Flush(e.RefreshMode(), nil, true, false)

	for {
		e.EventMode = WaitButtonMode
		e.WaitEvent(-1)

		if e.CurrentButtonState.Button == -1 || e.CurrentButtonState.Button == 2 {
			e.Script.SetInt(&e.Script.PushedVariable, 0, 0)
			break
		} else if e.CurrentButtonState.Button == 1 {
			e.Script.SetInt(&e.Script.PushedVariable, 1, 0)
			break
		}
	}

	e.ShowDialogFlag = false
	// 原版 delete 掉对话框新建的按钮链；Go 交给 GC，只需恢复原链头。
	e.RootButtonLink.Next = tmpButtonLink
	e.DirtyRect.Add(e.DialogInfo.Pos)
	e.Flush(e.RefreshMode(), nil, true, false)

	return RetContinue
}

// WavestopCommand 对应 ONScripter::wavestopCommand。
func (e *Engine) WavestopCommand() int {
	if e.WaveChannels[MixWaveChannel] != "" {
		// 原版 Mix_Pause + Mix_FreeChunk；宿主侧用停止事件释放通道。
		e.sndStop(sndKindStopSE, MixWaveChannel)
		e.WaveChannels[MixWaveChannel] = ""
		e.WaveChannelLoop[MixWaveChannel] = false
	}
	e.WaveFileName = ""

	return RetContinue
}

// WaveCommand 对应 ONScripter::waveCommand。
func (e *Engine) WaveCommand() int {
	e.WavePlayLoopFlag = false
	if e.Script.IsName("waveloop") {
		e.WavePlayLoopFlag = true
	}

	e.WavestopCommand()

	e.SetStr(&e.WaveFileName, string(e.Script.ReadStr()), -1)
	e.PlaySound(e.WaveFileName, SoundChunk, e.WavePlayLoopFlag, MixWaveChannel)

	return RetContinue
}

// WaittimerCommand 对应 ONScripter::waittimerCommand。
func (e *Engine) WaittimerCommand() int {
	count := e.Script.ReadInt() + int(e.InternalTimer) - e.Now()
	if count < 0 {
		count = 0
	}

	e.EventMode = WaitTimerMode
	e.WaitEvent(count)

	return RetContinue
}

// WaitCommand 对应 ONScripter::waitCommand。
func (e *Engine) WaitCommand() int {
	e.EventMode = WaitTimerMode
	e.WaitEvent(e.Script.ReadInt())

	return RetContinue
}

// VspCommand 对应 ONScripter::vspCommand。
func (e *Engine) VspCommand() int {
	e.LeaveTextDisplayMode(false)

	vsp2Flag := false
	if e.Script.IsName("vsp2") {
		vsp2Flag = true
	}

	no := e.Script.ReadInt()
	v := e.Script.ReadInt()

	if vsp2Flag {
		e.Sprite2Info[no].Visible = v == 1
		e.DirtyRect.Add(e.Sprite2Info[no].BoundingRect)
	} else {
		e.SpriteInfo[no].Visible = v == 1
		e.DirtyRect.Add(e.SpriteInfo[no].Pos)
	}

	return RetContinue
}

// VoicevolCommand 对应 ONScripter::voicevolCommand。
func (e *Engine) VoicevolCommand() int {
	e.VoiceVolume = e.Script.ReadInt()
	if e.WaveChannels[0] != "" {
		e.sndAppendVolume(e.VoiceVolume, 0)
	}

	return RetContinue
}

// VCommand 对应 ONScripter::vCommand（v0 这类语音快捷命令）。
func (e *Engine) VCommand() int {
	buf := e.Script.GetStringBuffer()
	rest := ""
	if len(buf) > 1 {
		rest = string(buf[1:])
	}
	// Linux/Android 下 RELATIVEPATH 为空、DELIMITER 为 '/'。
	e.PlaySound("wav/"+rest+".wav", SoundChunk, false, MixWaveChannel)

	return RetContinue
}

// TrapCommand 对应 ONScripter::trapCommand。
func (e *Engine) TrapCommand() int {
	isClicked := e.TrapMode&TrapClicked != 0

	if e.Script.IsName("lr_trap") {
		e.TrapMode = TrapLeftClick | TrapRightClick
	} else if e.Script.IsName("r_trap") {
		e.TrapMode = TrapRightClick
	} else if e.Script.IsName("trap") {
		e.TrapMode = TrapLeftClick
	}

	if e.Script.CompareString("off") {
		e.Script.ReadLabel()
		e.TrapMode = TrapNone
		return RetContinue
	} else if e.Script.CompareString("stop") {
		e.Script.ReadLabel()
		e.TrapMode |= TrapStop
		return RetContinue
	} else if e.Script.CompareString("resume") {
		e.Script.ReadLabel()
		if isClicked {
			e.TrapHandler()
		}
		return RetContinue
	}

	buf := string(e.Script.ReadStr())
	if len(buf) > 0 && buf[0] == '*' {
		e.SetStr(&e.TrapDist, buf[1:], -1)
	} else {
		core.Logf("trapCommand: [%s] is not supported", buf)
	}

	return RetContinue
}

// TransbtnCommand 对应 ONScripter::transbtnCommand。
func (e *Engine) TransbtnCommand() int {
	e.TransbtnFlag = true

	return RetContinue
}

// TextspeeddefaultCommand 对应 ONScripter::textspeeddefaultCommand。
func (e *Engine) TextspeeddefaultCommand() int {
	e.SentenceFont.WaitTime = -1
	return RetContinue
}

// TextspeedCommand 对应 ONScripter::textspeedCommand。
func (e *Engine) TextspeedCommand() int {
	e.SentenceFont.WaitTime = e.Script.ReadInt()

	return RetContinue
}

// TextshowCommand 对应 ONScripter::textshowCommand。
func (e *Engine) TextshowCommand() int {
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	e.RefreshShadowTextMode = RefreshNormalMode | RefreshShadowMode | RefreshTextMode
	e.Flush(e.RefreshMode(), nil, true, false)

	return RetContinue
}

// TextonCommand 对应 ONScripter::textonCommand。
func (e *Engine) TextonCommand() int {
	if e.WindowchipSpriteNo >= 0 {
		e.SpriteInfo[e.WindowchipSpriteNo].Visible = true
	}

	e.EnterTextDisplayMode(true)

	e.TextOnFlag = true

	return RetContinue
}

// TextoffCommand 对应 ONScripter::textoffCommand。
func (e *Engine) TextoffCommand() int {
	if e.WindowchipSpriteNo >= 0 {
		e.SpriteInfo[e.WindowchipSpriteNo].Visible = false
	}

	e.LeaveTextDisplayMode(true)

	e.TextOnFlag = false

	return RetContinue
}

// TexthideCommand 对应 ONScripter::texthideCommand。
func (e *Engine) TexthideCommand() int {
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	e.RefreshShadowTextMode = RefreshNormalMode | RefreshShadowMode
	e.Flush(e.RefreshMode(), nil, true, false)

	return RetContinue
}

// TextcolorCommand 对应 ONScripter::textcolorCommand。
func (e *Engine) TextcolorCommand() int {
	e.ReadColor(&e.SentenceFont.Color, string(e.Script.ReadStr()))

	return RetContinue
}

// TextclearCommand 对应 ONScripter::textclearCommand。
func (e *Engine) TextclearCommand() int {
	e.NewPage()
	return RetContinue
}

// TexecCommand 对应 ONScripter::texecCommand。
func (e *Engine) TexecCommand() int {
	if e.TextgosubClickstrState == ClickNewpage {
		e.NewPage()
	} else if e.TextgosubClickstrState == (ClickWait | ClickEol) {
		e.ProcessEOT()
		e.PageEnterStatus = 0
	}

	e.SaveonFlag = true

	return RetContinue
}

// TateyokoCommand 对应 ONScripter::tateyokoCommand。
func (e *Engine) TateyokoCommand() int {
	e.SentenceFont.SetTateyokoMode(e.Script.ReadInt())

	return RetContinue
}

// TalCommand 对应 ONScripter::talCommand。
func (e *Engine) TalCommand() int {
	e.LeaveTextDisplayMode(false)

	loc := byte(0)
	if label := e.Script.ReadLabel(); len(label) > 0 {
		loc = label[0]
	}
	no, trans := -1, 0
	if loc == 'l' {
		no = 0
	} else if loc == 'c' {
		no = 1
	} else if loc == 'r' {
		no = 2
	}

	if no >= 0 {
		trans = e.Script.ReadInt()
	}
	if no >= 0 {
		e.TachiInfo[no].Trans = trans
		e.DirtyRect.Add(e.TachiInfo[no].Pos)
	}

	el := e.ParseEffect(true)
	if e.SetEffect(el) {
		return RetContinue
	}
	for e.DoEffect(el, true) {
	}

	return RetContinue
}

// TablegotoCommand 对应 ONScripter::tablegotoCommand。
func (e *Engine) TablegotoCommand() int {
	count := 0
	no := e.Script.ReadInt()

	for e.Script.GetEndStatus()&EndComma != 0 {
		buf := string(e.Script.ReadStr())
		if count == no {
			label := ""
			if len(buf) > 1 {
				label = buf[1:]
			}
			e.SetCurrentLabel(label)
			break
		}
		count++
	}

	return RetContinue
}

// SystemcallCommand 对应 ONScripter::systemcallCommand。
func (e *Engine) SystemcallCommand() int {
	e.SystemMenuMode = e.GetSystemCallNo(string(e.Script.ReadLabel()))

	e.ExecuteSystemCall()

	return RetContinue
}

// StrspCommand 对应 ONScripter::strspCommand。
func (e *Engine) StrspCommand() int {
	e.LeaveTextDisplayMode(false)

	v := true
	if e.Script.IsName("strsph") {
		v = false
	}

	spriteNo := e.Script.ReadInt()
	ai := &e.SpriteInfo[spriteNo]
	ai.FontSizeXY[0] = -1

	if ai.ImageSurface != nil && ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}

	ai.RemoveTag()
	e.SetStr(&ai.FileName, string(e.Script.ReadStr()), -1)
	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)

	fi := NewFont()
	fi.Color = [3]uint8{0xff, 0xff, 0xff}
	fi.IsNewlineAccepted = true
	fi.NumXY[0] = e.Script.ReadInt()
	fi.NumXY[1] = e.Script.ReadInt()
	fi.FontSizeXY[0] = e.Script.ReadInt()
	fi.FontSizeXY[1] = e.Script.ReadInt()
	fi.PitchXY[0] = e.Script.ReadInt() + fi.FontSizeXY[0]
	fi.PitchXY[1] = e.Script.ReadInt() + fi.FontSizeXY[1]
	fi.IsBold = e.Script.ReadInt() != 0
	fi.IsShadow = e.Script.ReadInt() != 0

	buffer := e.Script.GetNext()
	for e.Script.GetEndStatus()&EndComma != 0 {
		ai.NumOfCells++
		e.Script.ReadStr()
	}
	if ai.NumOfCells == 0 {
		ai.NumOfCells = 1
		ai.ColorList = make([][3]uint8, ai.NumOfCells)
		ai.ColorList[0] = [3]uint8{0xff, 0xff, 0xff}
	} else {
		ai.ColorList = make([][3]uint8, ai.NumOfCells)
		e.Script.SetCurrent(buffer)
		for i := 0; i < ai.NumOfCells; i++ {
			e.ReadColor(&ai.ColorList[i], string(e.Script.ReadStr()))
		}
	}

	ai.TransMode = TransString
	ai.Trans = -1
	ai.Visible = v
	ai.IsSingleLine = false
	ai.IsTightRegion = false
	ai.IsRubyDrawable = e.SentenceFont.RubyOnFlag
	e.SetupAnimationInfo(ai, &fi)
	if ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}

	return RetContinue
}

// StopCommand 对应 ONScripter::stopCommand。
func (e *Engine) StopCommand() int {
	e.Mp3stopCommand()
	e.WavestopCommand()

	return RetContinue
}

// Sp_rgb_gradationCommand 对应 ONScripter::sp_rgb_gradationCommand。
func (e *Engine) Sp_rgb_gradationCommand() int {
	no := e.Script.ReadInt()
	upperR := e.Script.ReadInt()
	upperG := e.Script.ReadInt()
	upperB := e.Script.ReadInt()
	lowerR := e.Script.ReadInt()
	lowerG := e.Script.ReadInt()
	lowerB := e.Script.ReadInt()
	keyR := uint32(e.Script.ReadInt())
	keyG := uint32(e.Script.ReadInt())
	keyB := uint32(e.Script.ReadInt())
	alpha := uint32(e.Script.ReadInt())

	var ai *Animation
	if no == -1 {
		ai = &e.SentenceFontInfo
	} else {
		ai = &e.SpriteInfo[no]
	}
	surface := ai.ImageSurface
	if surface == nil {
		return RetContinue
	}

	// 像素格式固定为 ARGB8888：通道损失位为 0。
	const (
		rShift = 16
		gShift = 8
		bShift = 0
		aShift = 24
	)
	keyMask := keyR<<rShift | keyG<<gShift | keyB<<bShift
	rgbMask := uint32(0x00ff0000 | 0x0000ff00 | 0x000000ff)

	// 找出 key 色的上下边界行。
	upperBound, lowerBound := 0, 0
	isKeyFound := false
	for i := 0; i < surface.H; i++ {
		for j := 0; j < surface.W; j++ {
			if surface.Pix[i*surface.W+j]&rgbMask == keyMask {
				if !isKeyFound {
					isKeyFound = true
					upperBound = i
					lowerBound = i
				} else {
					lowerBound = i
				}
				break
			}
		}
	}

	// 在上下边界之间把 key 色替换成渐变颜色。
	for i := upperBound; i <= lowerBound; i++ {
		base := i * surface.W
		color := alpha << aShift
		if upperBound != lowerBound {
			color |= uint32((lowerR-upperR)*(i-upperBound)/(lowerBound-upperBound)+upperR) << rShift
			color |= uint32((lowerG-upperG)*(i-upperBound)/(lowerBound-upperBound)+upperG) << gShift
			color |= uint32((lowerB-upperB)*(i-upperBound)/(lowerBound-upperBound)+upperB) << bShift
		} else {
			color |= uint32(upperR) << rShift
			color |= uint32(upperG) << gShift
			color |= uint32(upperB) << bShift
		}

		for j := 0; j < surface.W; j++ {
			idx := base + j
			if surface.Pix[idx]&rgbMask == keyMask {
				surface.Pix[idx] = color
			}
		}
	}

	if ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}

	return RetContinue
}

// SpstrCommand 对应 ONScripter::spstrCommand。
func (e *Engine) SpstrCommand() int {
	e.DecodeExbtnControl(string(e.Script.ReadStr()), nil, nil)

	return RetContinue
}

// SpreloadCommand 对应 ONScripter::spreloadCommand。
func (e *Engine) SpreloadCommand() int {
	no := e.Script.ReadInt()
	var ai *Animation
	if no == -1 {
		ai = &e.SentenceFontInfo
	} else {
		ai = &e.SpriteInfo[no]
	}

	e.ParseTaggedString(ai)
	e.SetupAnimationInfo(ai, nil)

	if ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}

	return RetContinue
}

// SplitCommand 对应 ONScripter::splitCommand。
func (e *Engine) SplitCommand() int {
	e.Script.ReadStr()
	saveBuf := e.Script.SaveStringBuffer()

	delimiter := byte(0)
	if buf := e.Script.ReadStr(); len(buf) > 0 {
		delimiter = buf[0]
	}

	for e.Script.GetEndStatus()&EndComma != 0 {
		c := 0
		for c < len(saveBuf) && saveBuf[c] != delimiter && saveBuf[c] != 0 {
			c += e.Script.CharLen(saveBuf, c)
		}

		token := string(saveBuf[:c])

		e.Script.ReadVariable(false)
		if e.Script.CurrentVariable.Type&VarInt != 0 ||
			e.Script.CurrentVariable.Type&VarArray != 0 {
			e.Script.SetInt(&e.Script.CurrentVariable, cmdAAtoi(token), 0)
		} else if e.Script.CurrentVariable.Type&VarStr != 0 {
			e.SetStr(&e.Script.GetVariableData(e.Script.CurrentVariable.VarNo).Str, token, -1)
		}

		saveBuf = saveBuf[c:]
		if len(saveBuf) > 0 && saveBuf[0] != 0 {
			saveBuf = saveBuf[1:]
		}
	}

	return RetContinue
}

// SpclclkCommand 对应 ONScripter::spclclkCommand。
func (e *Engine) SpclclkCommand() int {
	if !e.ForceButtonShortcutFlag {
		e.SpclclkFlag = true
	}
	return RetContinue
}

// SpbtnCommand 对应 ONScripter::spbtnCommand。
func (e *Engine) SpbtnCommand() int {
	cellcheckFlag := false
	if e.Script.IsName("cellcheckspbtn") {
		cellcheckFlag = true
	}

	spriteNo := e.Script.ReadInt()
	no := e.Script.ReadInt()
	if no < 1 ||
		spriteNo < 0 ||
		spriteNo >= MaxSpriteNum ||
		e.SpriteInfo[spriteNo].ImageSurface == nil {
		return RetContinue
	}

	if cellcheckFlag {
		if e.SpriteInfo[spriteNo].NumOfCells < 2 {
			return RetContinue
		}
	} else {
		if e.SpriteInfo[spriteNo].NumOfCells == 0 {
			return RetContinue
		}
	}

	button := &ButtonLink{}
	// ButtonLink::insert：头插。
	button.Next = e.RootButtonLink.Next
	e.RootButtonLink.Next = button

	button.ButtonType = SpriteButton
	button.SpriteNo = spriteNo
	button.No = no

	if e.SpriteInfo[spriteNo].ImageSurface != nil ||
		e.SpriteInfo[spriteNo].TransMode == TransString {
		button.ImageRect = e.SpriteInfo[spriteNo].Pos
		button.SelectRect = e.SpriteInfo[spriteNo].Pos
	}

	return RetContinue
}

// SkipoffCommand 对应 ONScripter::skipoffCommand。
func (e *Engine) SkipoffCommand() int {
	e.SkipMode &^= SkipNormal

	return RetContinue
}

// SevolCommand 对应 ONScripter::sevolCommand。
func (e *Engine) SevolCommand() int {
	e.SeVolume = e.Script.ReadInt()

	for i := 1; i < OnsMixChannels; i++ {
		if e.WaveChannels[i] != "" {
			e.sndAppendVolume(e.SeVolume, i)
		}
	}

	if e.WaveChannels[MixLoopBgmChannel0] != "" {
		e.sndAppendVolume(e.SeVolume, MixLoopBgmChannel0)
	}
	if e.WaveChannels[MixLoopBgmChannel1] != "" {
		e.sndAppendVolume(e.SeVolume, MixLoopBgmChannel1)
	}

	return RetContinue
}

// SetwindowCore 对应 ONScripter::setwindowCore。
func (e *Engine) SetwindowCore() {
	// 原版清空 ttf_font 指针；Go 侧字形由宿主渲染，无需处理。
	e.SentenceFont.TopXY[0] = e.Script.ReadInt()
	e.SentenceFont.TopXY[1] = e.Script.ReadInt()
	e.SentenceFont.NumXY[0] = e.Script.ReadInt()
	e.SentenceFont.NumXY[1] = e.Script.ReadInt()
	e.SentenceFont.FontSizeXY[0] = e.Script.ReadInt()
	e.SentenceFont.FontSizeXY[1] = e.Script.ReadInt()
	e.SentenceFont.PitchXY[0] = e.Script.ReadInt() + e.SentenceFont.FontSizeXY[0]
	e.SentenceFont.PitchXY[1] = e.Script.ReadInt() + e.SentenceFont.FontSizeXY[1]
	e.SentenceFont.WaitTime = e.Script.ReadInt()
	e.SentenceFont.IsBold = e.Script.ReadInt() != 0
	e.SentenceFont.IsShadow = e.Script.ReadInt() != 0

	buf := string(e.Script.ReadStr())
	e.DirtyRect.Add(e.SentenceFontInfo.Pos)

	ai := &e.SentenceFontInfo
	if len(buf) > 0 && buf[0] == '#' {
		e.SentenceFont.IsTransparent = true
		e.ReadColor(&e.SentenceFont.WindowColor, buf)

		ai.Remove()
		ai.OrigPos.X = e.Script.ReadInt()
		ai.OrigPos.Y = e.Script.ReadInt()
		ai.OrigPos.W = e.Script.ReadInt() - ai.OrigPos.X + 1
		ai.OrigPos.H = e.Script.ReadInt() - ai.OrigPos.Y + 1
		ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
		ai.ScalePosWH(e.ScreenRatio1, e.ScreenRatio2)
	} else {
		ai.SetImageName(buf)
		e.ParseTaggedString(ai)
		e.SetupAnimationInfo(ai, nil)
		ai.OrigPos.X = e.Script.ReadInt()
		ai.OrigPos.Y = e.Script.ReadInt()
		ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)

		e.SentenceFont.IsTransparent = false
		e.SentenceFont.WindowColor = [3]uint8{0xff, 0xff, 0xff}
	}

	e.SentenceFont.OldXY[0] = e.SentenceFont.X(false)
	e.SentenceFont.OldXY[1] = e.SentenceFont.Y(false)
}

// Setwindow3Command 对应 ONScripter::setwindow3Command。
func (e *Engine) Setwindow3Command() int {
	e.SetwindowCore()

	e.ClearCurrentPage()
	e.IndentOffset = 0
	e.LineEnterStatus = 0
	e.PageEnterStatus = 0
	e.DisplayMode = DisplayModeNormal
	e.Flush(e.RefreshMode(), &e.SentenceFontInfo.Pos, true, false)

	return RetContinue
}

// Setwindow2Command 对应 ONScripter::setwindow2Command。
func (e *Engine) Setwindow2Command() int {
	buf := string(e.Script.ReadStr())
	if len(buf) > 0 && buf[0] == '#' {
		e.SentenceFont.IsTransparent = true
		e.ReadColor(&e.SentenceFont.WindowColor, buf)
		e.SentenceFontInfo.Remove()
	} else {
		e.SentenceFont.IsTransparent = false
		e.SentenceFontInfo.SetImageName(buf)
		e.ParseTaggedString(&e.SentenceFontInfo)
		e.SetupAnimationInfo(&e.SentenceFontInfo, nil)
	}
	e.RepaintCommand()

	return RetContinue
}

// SetwindowCommand 对应 ONScripter::setwindowCommand。
func (e *Engine) SetwindowCommand() int {
	e.SetwindowCore()

	e.LookbackflushCommand()
	e.IndentOffset = 0
	e.LineEnterStatus = 0
	e.PageEnterStatus = 0
	e.DisplayMode = DisplayModeNormal
	e.Flush(e.RefreshMode(), &e.SentenceFontInfo.Pos, true, false)

	return RetContinue
}

// SetcursorCommand 对应 ONScripter::setcursorCommand。
func (e *Engine) SetcursorCommand() int {
	absFlag := false
	if e.Script.IsName("abssetcursor") {
		absFlag = true
	}

	no := e.Script.ReadInt()
	e.Script.ReadStr()
	buf := string(e.Script.SaveStringBuffer())
	x := e.Script.ReadInt()
	y := e.Script.ReadInt()

	e.LoadCursor(no, buf, x, y, absFlag)

	return RetContinue
}

// cmdAAtoi 模拟 C 的 atoi：跳过空白，读可选符号与连续数字。
func cmdAAtoi(s string) int {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	sign := 1
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		if s[i] == '-' {
			sign = -1
		}
		i++
	}
	n := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		n = n*10 + int(s[i]-'0')
		i++
	}
	return sign * n
}
