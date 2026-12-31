package runtime

import (
	"encoding/binary"
	"math/rand"
	"os"
	"strings"

	"kizuna/enginego/core"
)

// 本文件移植 ONScripter_command.cpp 第 777-1535 行：
// selectCommand .. mp3Command。

// SelectCommand 对应 ONScripter::selectCommand。
func (e *Engine) SelectCommand() int {
	e.EnterTextDisplayMode(true)

	selectMode := SelectGotoMode
	switch {
	case e.Script.IsName("selnum"):
		selectMode = SelectNumMode
	case e.Script.IsName("selgosub"):
		selectMode = SelectGosubMode
	case e.Script.IsName("select"):
		selectMode = SelectGotoMode
	case e.Script.IsName("csel"):
		selectMode = SelectCselMode
	}

	if selectMode == SelectNumMode {
		e.Script.ReadVariable(true)
		e.Script.PushVariable()
	}

	commaFlag := true
	if selectMode == SelectCselMode {
		if e.SaveonFlag && e.InternalSaveonFlag {
			e.StoreSaveFile()
		}
		e.SaveonFlag = false
	}
	e.ShortcutMouseLine = -1

	xy := [2]int{e.SentenceFont.XY[0], e.SentenceFont.XY[1]}

	if name := e.SelectvoiceFileNames[SelectvoiceOpen]; name != "" {
		e.PlaySound(name, SoundChunk, false, MixWaveChannel)
	}

	last := &e.RootSelectLink
	for {
		nextCh := e.Script.scriptAt(e.Script.GetNext())
		if nextCh != 0x0a && commaFlag {
			buf := e.Script.ReadStr()
			commaFlag = e.Script.GetEndStatus()&EndComma != 0
			if selectMode != SelectNumMode && !commaFlag {
				e.ErrorAndExit("select: missing comma.")
			}

			// 文本部分
			slink := &SelectLink{}
			e.SetStr(&slink.Text, string(buf), -1)

			// 标签部分
			if selectMode != SelectNumMode {
				e.Script.ReadStr()
				sb := e.Script.GetStringBuffer()
				label := ""
				if len(sb) > 1 {
					label = string(sb[1:])
				}
				e.SetStr(&slink.Label, label, -1)
			}
			last.Next = slink
			last = slink

			commaFlag = e.Script.GetEndStatus()&EndComma != 0
		} else if nextCh == 0x0a {
			pos := e.Script.GetNext() + 1 // 吃掉换行
			for e.Script.scriptAt(pos) == ' ' || e.Script.scriptAt(pos) == '\t' {
				pos++
			}

			if commaFlag && e.Script.scriptAt(pos) == ',' {
				e.ErrorAndExit("select: double comma.")
			}

			comma2Flag := false
			if e.Script.scriptAt(pos) == ',' {
				comma2Flag = true
				pos++
				for e.Script.scriptAt(pos) == ' ' || e.Script.scriptAt(pos) == '\t' {
					pos++
				}
			}
			e.Script.SetCurrent(pos)

			if e.Script.scriptAt(pos) == 0x0a {
				commaFlag = commaFlag || comma2Flag
				continue
			}

			if !commaFlag && !comma2Flag {
				e.SelectLabelInfo.NextScript = pos
				break
			}
			commaFlag = true
		} else { // select 在行中间结束
			e.SelectLabelInfo.NextScript = e.Script.GetNext()
			break
		}
	}

	if selectMode != SelectCselMode {
		counter := 1
		for slink := e.RootSelectLink.Next; slink != nil; slink = slink.Next {
			if slink.Text != "" {
				button := e.GetSelectableSentence(slink.Text, &e.SentenceFont, true, false)
				// ButtonLink::insert：插在根节点之后。
				button.Next = e.RootButtonLink.Next
				e.RootButtonLink.Next = button
				button.No = counter
			}
			counter++
		}
	}

	if selectMode == SelectCselMode {
		e.SetCurrentLabel("customsel")
		return RetContinue
	}
	e.AutomodeFlag = false
	e.SentenceFont.XY[0] = xy[0]
	e.SentenceFont.XY[1] = xy[1]

	e.Flush(e.RefreshMode(), nil, true, false)
	e.RefreshMouseOverButton()

	e.EventMode = WaitTextMode | WaitButtonMode | WaitTimerMode
	for {
		e.SkipMode &^= SkipNormal
		if e.WaitEvent(-1) {
			return RetContinue
		}
		if e.CurrentButtonState.Button > 0 && e.SkipMode&SkipNormal == 0 {
			break
		}
	}

	if name := e.SelectvoiceFileNames[SelectvoiceSelect]; name != "" {
		e.PlaySound(name, SoundChunk, false, MixWaveChannel)
	}
	e.DeleteButtonLink()

	counter := 1
	last = e.RootSelectLink.Next
	for last != nil {
		if e.CurrentButtonState.Button == counter {
			counter++
			break
		}
		counter++
		last = last.Next
	}

	if selectMode == SelectGotoMode {
		if last != nil {
			e.SetCurrentLabel(last.Label)
		}
	} else if selectMode == SelectGosubMode {
		if last != nil {
			e.GosubReal(last.Label, e.SelectLabelInfo.NextScript, false)
		}
	} else { // selnum
		e.Script.SetInt(&e.Script.PushedVariable, e.CurrentButtonState.Button-1, 0)
		e.CurrentLabelInfo = e.Script.GetLabelByAddress(e.SelectLabelInfo.NextScript)
		e.CurrentLine = e.Script.GetLineByAddress(e.SelectLabelInfo.NextScript)
		e.Script.SetCurrent(e.SelectLabelInfo.NextScript)
	}
	e.DeleteSelectLink()

	e.NewPage()
	return RetContinue
}

// SavetimeCommand 对应 ONScripter::savetimeCommand。
func (e *Engine) SavetimeCommand() int {
	no := e.Script.ReadInt()

	var info SaveFileInfo
	e.SearchSaveFile(&info, no)

	e.Script.ReadVariable(true)
	if !info.Valid {
		e.Script.SetInt(&e.Script.CurrentVariable, 0, 0)
		for i := 0; i < 3; i++ {
			e.Script.ReadVariable(true)
		}
		return RetContinue
	}

	e.Script.SetInt(&e.Script.CurrentVariable, info.Month, 0)
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, info.Day, 0)
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, info.Hour, 0)
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, info.Minute, 0)

	return RetContinue
}

// SavescreenshotCommand 对应 ONScripter::savescreenshotCommand。
func (e *Engine) SavescreenshotCommand() int {
	deleteFlag := true
	if e.Script.IsName("savescreenshot2") {
		deleteFlag = false
	}
	_ = deleteFlag // 原版此处也未使用

	if e.ScreenshotSurface == nil {
		e.ScreenshotSurface = new(Animation).Alloc32BitSurface(e.ScreenWidth, e.ScreenHeight)
	}
	surface := new(Animation).Alloc32BitSurface(e.ScreenshotW, e.ScreenshotH)
	ResizeSurface(e.ScreenshotSurface, surface)

	buf := e.Script.ReadStr()

	// 文件名里的反斜杠统一成正斜杠；存档目录优先。
	imgpath := strings.ReplaceAll(string(buf), "\\", "/")
	savepath := imgpath
	useSaveDir := false
	if e.SaveDir != "" {
		savename := imgpath
		if idx := strings.LastIndex(imgpath, "/"); idx >= 0 {
			savename = imgpath[idx+1:]
		}
		savepath = savename
		useSaveDir = true
	}

	fp, err := e.Script.Fopen(savepath, "wb", useSaveDir)
	if err != nil {
		core.Logf("Save screenshot failed: %s", err)
		return RetContinue
	}
	if err := cmdBSaveBMP(fp, surface); err != nil {
		core.Logf("Save screenshot failed: %s", err)
	}
	fp.Close()

	return RetContinue
}

// cmdBSaveBMP 把 32 位 ARGB 画布写成 BMP（对应 SDL_SaveBMP_RW）。
func cmdBSaveBMP(fp *os.File, s *Surface) error {
	if s == nil {
		return nil
	}
	rowSize := s.W * 4
	imageSize := rowSize * s.H
	hdr := make([]byte, 54)
	hdr[0], hdr[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(hdr[2:], uint32(54+imageSize))
	binary.LittleEndian.PutUint32(hdr[10:], 54)
	binary.LittleEndian.PutUint32(hdr[14:], 40)
	binary.LittleEndian.PutUint32(hdr[18:], uint32(s.W))
	binary.LittleEndian.PutUint32(hdr[22:], uint32(s.H))
	binary.LittleEndian.PutUint16(hdr[26:], 1)
	binary.LittleEndian.PutUint16(hdr[28:], 32)
	binary.LittleEndian.PutUint32(hdr[34:], uint32(imageSize))
	if _, err := fp.Write(hdr); err != nil {
		return err
	}

	row := make([]byte, rowSize)
	for y := s.H - 1; y >= 0; y-- {
		for x := 0; x < s.W; x++ {
			p := s.Pix[y*s.W+x]
			row[x*4] = byte(p)
			row[x*4+1] = byte(p >> 8)
			row[x*4+2] = byte(p >> 16)
			row[x*4+3] = byte(p >> 24)
		}
		if _, err := fp.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// SavepointCommand 对应 ONScripter::savepointCommand。
func (e *Engine) SavepointCommand() int {
	e.StoreSaveFile()
	return RetContinue
}

// SaveonCommand 对应 ONScripter::saveonCommand。
func (e *Engine) SaveonCommand() int {
	if !e.AutosaveoffFlag {
		e.SaveonFlag = true
	}
	return RetContinue
}

// SaveoffCommand 对应 ONScripter::saveoffCommand。
func (e *Engine) SaveoffCommand() int {
	if !e.AutosaveoffFlag {
		if e.SaveonFlag && e.InternalSaveonFlag {
			e.StoreSaveFile()
		}
		e.SaveonFlag = false
	}
	return RetContinue
}

// SavegameCommand 对应 ONScripter::savegameCommand。
func (e *Engine) SavegameCommand() int {
	savegame2Flag := false
	if e.Script.IsName("savegame2") {
		savegame2Flag = true
	}

	no := e.Script.ReadInt()

	savestr := ""
	if savegame2Flag {
		savestr = string(e.Script.ReadStr())
	}

	if e.SaveonFlag && e.InternalSaveonFlag {
		e.StoreSaveFile()
	}
	e.WriteSaveFile(no, savestr)

	return RetContinue
}

// SavefileexistCommand 对应 ONScripter::savefileexistCommand。
func (e *Engine) SavefileexistCommand() int {
	e.Script.ReadInt()
	e.Script.PushVariable()
	no := e.Script.ReadInt()

	var info SaveFileInfo
	e.SearchSaveFile(&info, no)

	exist := 0
	if info.Valid {
		exist = 1
	}
	e.Script.SetInt(&e.Script.PushedVariable, exist, 0)

	return RetContinue
}

// RndCommand 对应 ONScripter::rndCommand。
func (e *Engine) RndCommand() int {
	var upper, lower int

	if e.Script.IsName("rnd2") {
		e.Script.ReadInt()
		e.Script.PushVariable()

		lower = e.Script.ReadInt()
		upper = e.Script.ReadInt()
	} else {
		e.Script.ReadInt()
		e.Script.PushVariable()

		lower = 0
		upper = e.Script.ReadInt() - 1
	}

	e.Script.SetInt(&e.Script.PushedVariable,
		lower+int(float64(upper-lower+1)*rand.Float64()), 0)

	return RetContinue
}

// RmodeCommand 对应 ONScripter::rmodeCommand。
func (e *Engine) RmodeCommand() int {
	e.RmodeFlag = e.Script.ReadInt() == 1
	return RetContinue
}

// ResettimerCommand 对应 ONScripter::resettimerCommand。
func (e *Engine) ResettimerCommand() int {
	e.InternalTimer = int64(e.Now())
	return RetContinue
}

// ResetCommand 对应 ONScripter::resetCommand。
func (e *Engine) ResetCommand() int {
	fadeout := e.Mp3fadeoutDuration
	e.Mp3fadeoutDuration = 0 // reset 期间不做淡出
	e.ResetSub()
	e.Mp3fadeoutDuration = fadeout

	if len(e.PageList) > 0 {
		e.StartPage = &e.PageList[0]
		e.CurrentPage = e.StartPage
	}
	e.ClearCurrentPage()
	e.Flush(e.RefreshMode(), &e.SentenceFontInfo.Pos, true, false)

	// 初始化局部变量
	for i := 0; i < e.Script.GlobalVariableBorder; i++ {
		e.Script.GetVariableData(i).Reset(false)
	}

	e.SetCurrentLabel("start")
	e.StoreSaveFile()

	return RetContinue
}

// RepaintCommand 对应 ONScripter::repaintCommand。
func (e *Engine) RepaintCommand() int {
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	e.Flush(e.RefreshMode(), nil, true, false)
	return RetContinue
}

// QuakeCommand 对应 ONScripter::quakeCommand。
func (e *Engine) QuakeCommand() int {
	quakeType := 2
	if e.Script.IsName("quakey") {
		quakeType = 0
	} else if e.Script.IsName("quakex") {
		quakeType = 1
	}

	e.TmpEffect.No = e.Script.ReadInt()
	e.TmpEffect.Duration = e.Script.ReadInt()
	if e.TmpEffect.Duration < e.TmpEffect.No*4 {
		e.TmpEffect.Duration = e.TmpEffect.No * 4
	}
	e.TmpEffect.Effect = MaxEffectNum + quakeType

	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	if e.AccumulationSurface != nil && e.EffectDstSurface != nil {
		e.EffectDstSurface.CopyFrom(e.AccumulationSurface,
			Rect{W: e.AccumulationSurface.W, H: e.AccumulationSurface.H}, 0, 0)
	}

	if e.SetEffect(&e.TmpEffect) {
		return RetContinue
	}
	for e.DoEffect(&e.TmpEffect, false) {
	}

	return RetContinue
}

// PuttextCommand 对应 ONScripter::puttextCommand。
func (e *Engine) PuttextCommand() int {
	e.EnterTextDisplayMode(false)

	e.Script.ReadStr()

	e.StringBufferOffset = 0
	if e.Script.GetEndStatus()&End1ByteChar != 0 {
		e.StringBufferOffset = 1 // 跳过开头的 `
	}

	s := e.LineEnterStatus
	for e.ProcessText() {
	}
	e.LineEnterStatus = s

	return RetContinue
}

// PrnumclearCommand 对应 ONScripter::prnumclearCommand。
func (e *Engine) PrnumclearCommand() int {
	for i := 0; i < MaxParamNum; i++ {
		if e.PrnumInfo[i] != nil {
			e.DirtyRect.Add(e.PrnumInfo[i].Pos)
			e.PrnumInfo[i] = nil
		}
	}
	return RetContinue
}

// PrnumCommand 对应 ONScripter::prnumCommand。
func (e *Engine) PrnumCommand() int {
	e.LeaveTextDisplayMode(false)

	no := e.Script.ReadInt()
	if no < 0 || no >= MaxParamNum {
		e.Script.ReadInt()
		e.Script.ReadInt()
		e.Script.ReadInt()
		e.Script.ReadInt()
		e.Script.ReadInt()
		e.Script.ReadStr()
		return RetContinue
	}

	if e.PrnumInfo[no] != nil {
		e.DirtyRect.Add(e.PrnumInfo[no].Pos)
	}
	ai := NewAnimation()
	e.PrnumInfo[no] = ai
	ai.TransMode = TransString
	ai.NumOfCells = 1
	ai.SetCell(0)
	ai.ColorList = make([][3]uint8, ai.NumOfCells)

	ai.Param = e.Script.ReadInt()
	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	cmdBScalePos(ai, e.ScreenRatio1, e.ScreenRatio2)
	ai.FontSizeXY[0] = e.Script.ReadInt()
	ai.FontSizeXY[1] = e.Script.ReadInt()
	ai.FontPitch[0] = ai.FontSizeXY[0]
	ai.FontPitch[1] = ai.FontSizeXY[1]

	buf := e.Script.ReadStr()
	e.ReadColor(&ai.ColorList[0], string(buf))

	numBuf := make([]byte, 7)
	n := e.Script.GetStringFromInteger(numBuf, ai.Param, 3, false)
	e.SetStr(&ai.FileName, string(numBuf[:n]), -1)

	e.SetupAnimationInfo(ai, nil)
	e.DirtyRect.Add(ai.Pos)

	return RetContinue
}

// PrintCommand 对应 ONScripter::printCommand。
func (e *Engine) PrintCommand() int {
	e.LeaveTextDisplayMode(false)

	el := e.ParseEffect(true)
	if e.SetEffect(el) {
		return RetContinue
	}
	for e.DoEffect(el, false) {
	}

	return RetContinue
}

// PlaystopCommand 对应 ONScripter::playstopCommand。
func (e *Engine) PlaystopCommand() int {
	e.StopBGM(false)
	return RetContinue
}

// PlayCommand 对应 ONScripter::playCommand。
func (e *Engine) PlayCommand() int {
	loopFlag := true
	if e.Script.IsName("playonce") {
		loopFlag = false
	}

	buf := e.Script.ReadStr()
	if len(buf) > 0 && buf[0] == '*' {
		e.CdPlayLoopFlag = loopFlag
		newCdTrack := 0
		for i := 1; i < len(buf) && buf[i] >= '0' && buf[i] <= '9'; i++ {
			newCdTrack = newCdTrack*10 + int(buf[i]-'0')
		}
		e.StopBGM(false)
		e.CurrentCdTrack = newCdTrack
		e.PlayCDAudio()
	} else { // MIDI
		e.StopBGM(false)

		e.MidiFileName = string(buf)
		e.MidiPlayLoopFlag = loopFlag
		if e.PlayMIDI(e.MidiPlayLoopFlag) < 0 {
			core.Logf("can't play MIDI file %s", e.MidiFileName)
		}
	}

	return RetContinue
}

// OfscopyCommand 对应 ONScripter::ofscopyCommand。
func (e *Engine) OfscopyCommand() int {
	tmp := new(Animation).Alloc32BitSurface(e.RenderViewRect.W, e.RenderViewRect.H)
	if e.ScreenSurface != nil {
		tmp.CopyFrom(e.ScreenSurface, e.RenderViewRect, 0, 0)
	}
	ResizeSurface(tmp, e.AccumulationSurface)
	return RetContinue
}

// NegaCommand 对应 ONScripter::negaCommand。
func (e *Engine) NegaCommand() int {
	e.NegaMode = e.Script.ReadInt()
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
	return RetContinue
}

// NextcselCommand 对应 ONScripter::nextcselCommand。
func (e *Engine) NextcselCommand() int {
	e.Script.ReadInt()

	val := 0
	if e.LastNestInfo != &e.RootNestInfo && e.LastNestInfo.NestMode == NestLabel {
		pos := e.LastNestInfo.NextScript
		for {
			ch := e.Script.scriptAt(pos)
			if ch != ' ' && ch != '\t' && ch != 0x0a {
				break
			}
			pos++
		}
		matched := true
		for i := 0; i < 4; i++ {
			if e.Script.scriptAt(pos+i) != "csel"[i] {
				matched = false
				break
			}
		}
		if matched {
			val = 1
		}
	}
	e.Script.SetInt(&e.Script.CurrentVariable, val, 0)

	return RetContinue
}

// MspCommand 对应 ONScripter::mspCommand。
func (e *Engine) MspCommand() int {
	e.LeaveTextDisplayMode(false)

	msp2Flag := false
	if e.Script.IsName("msp2") {
		msp2Flag = true
	}

	no := e.Script.ReadInt()
	var ai *Animation
	if msp2Flag {
		ai = &e.Sprite2Info[no]
		e.DirtyRect.Add(ai.BoundingRect)
	} else {
		ai = &e.SpriteInfo[no]
		e.DirtyRect.Add(ai.Pos)
	}

	ai.OrigPos.X += e.Script.ReadInt()
	ai.OrigPos.Y += e.Script.ReadInt()
	cmdBScalePos(ai, e.ScreenRatio1, e.ScreenRatio2)
	if msp2Flag {
		ai.ScaleX += e.Script.ReadInt()
		ai.ScaleY += e.Script.ReadInt()
		ai.Rot += e.Script.ReadInt()
		ai.CalcAffineMatrix()
		e.DirtyRect.Add(ai.BoundingRect)
	} else {
		e.DirtyRect.Add(ai.Pos)
	}

	if e.Script.GetEndStatus()&EndComma != 0 {
		if ai.Trans == -1 {
			ai.Trans = 255 + e.Script.ReadInt()
		} else {
			ai.Trans += e.Script.ReadInt()
		}
		if ai.Trans < 0 {
			ai.Trans = 0
		} else if ai.Trans > 255 {
			ai.Trans = 255
		}
	}

	return RetContinue
}

// cmdBScalePos 对应 AnimationInfo::scalePosXY：只缩放位置坐标。
func cmdBScalePos(ai *Animation, screenRatio1, screenRatio2 int) {
	ai.Pos.X = ai.OrigPos.X * screenRatio1 / screenRatio2
	ai.Pos.Y = ai.OrigPos.Y * screenRatio1 / screenRatio2
}

// MpegplayCommand 对应 ONScripter::mpegplayCommand。
func (e *Engine) MpegplayCommand() int {
	e.Script.ReadStr()
	saveBuf := e.Script.SaveStringBuffer()

	clickFlag := e.Script.ReadInt() == 1

	e.StopBGM(false)
	if e.PlayMPEG(string(saveBuf), clickFlag, false) != 0 {
		e.EndCommand()
	}

	e.RepaintCommand()

	return RetContinue
}

// Mp3volCommand 对应 ONScripter::mp3volCommand。
func (e *Engine) Mp3volCommand() int {
	e.MusicVolume = e.Script.ReadInt()
	e.sndAppendVolume(e.MusicVolume, MixBgmChannel)
	return RetContinue
}

// Mp3stopCommand 对应 ONScripter::mp3stopCommand。
func (e *Engine) Mp3stopCommand() int {
	playing := e.WaveChannels[MixBgmChannel] != ""
	if playing && e.Mp3fadeoutDurationInternal > 0 { // 已经在淡出
		return RetContinue
	}

	if playing && e.Mp3fadeoutDuration > 0 {
		e.Mp3fadeoutDurationInternal = e.Mp3fadeoutDuration
		e.Mp3fadeStart = uint32(e.Now())
		e.FadeoutMusicFileName = e.MusicFileName

		ext := ""
		if idx := strings.LastIndex(e.MusicFileName, "."); idx >= 0 {
			ext = e.MusicFileName[idx+1:]
		}
		if ext == "OGG" || ext == "ogg" {
			// ogg 不等待淡出结束
			e.EventMode = IdleEventMode
			e.WaitEvent(0)
			e.MusicFileName = ""
			return RetContinue
		}
		// 其它格式等淡出结束
		e.EventMode = WaitTimerMode
		e.sndFadeBGMOut()
		return RetContinue
	}

	e.StopBGM(false)
	return RetContinue
}

// Mp3fadeoutCommand 对应 ONScripter::mp3fadeoutCommand。
func (e *Engine) Mp3fadeoutCommand() int {
	e.Mp3fadeoutDuration = uint32(e.Script.ReadInt())
	return RetContinue
}

// Mp3fadeinCommand 对应 ONScripter::mp3fadeinCommand。
func (e *Engine) Mp3fadeinCommand() int {
	e.Mp3fadeinDuration = uint32(e.Script.ReadInt())
	return RetContinue
}

// Mp3Command 对应 ONScripter::mp3Command。
func (e *Engine) Mp3Command() int {
	loopFlag := false
	if e.Script.IsName("mp3save") {
		e.Mp3saveFlag = true
	} else if e.Script.IsName("bgmonce") {
		e.Mp3saveFlag = false
	} else if e.Script.IsName("mp3loop") || e.Script.IsName("bgm") {
		e.Mp3saveFlag = true
		loopFlag = true
	} else {
		e.Mp3saveFlag = false
	}

	e.Mp3stopCommand()
	e.StopBGM(false)

	e.MusicPlayLoopFlag = loopFlag
	e.MusicLoopbackOffset = 0

	buf := e.Script.ReadStr()
	if len(buf) == 0 || buf[0] == 0 {
		return RetContinue
	}

	pos := 0
	if buf[pos] == '(' {
		// 解析 "(秒数)" 形式的循环回跳偏移
		pos++
		integerFlag := true
		decimal := 0.1
		for pos < len(buf) && buf[pos] != ')' && buf[pos] != 0 {
			if buf[pos] >= '0' && buf[pos] <= '9' {
				if integerFlag {
					e.MusicLoopbackOffset = e.MusicLoopbackOffset*10 + float64(buf[pos]-'0')
				} else {
					e.MusicLoopbackOffset += decimal * float64(buf[pos]-'0')
					decimal *= 0.1
				}
			} else if buf[pos] == '.' {
				integerFlag = false
			}
			pos++
		}
		if pos < len(buf) && buf[pos] == ')' {
			pos++
		}
	}

	tmp := e.MusicVolume
	e.MusicFileName = string(buf[pos:])

	if e.Mp3fadeinDuration > 0 {
		e.MusicVolume = 0
	}

	e.PlaySound(e.MusicFileName,
		SoundMusic|SoundMidi|SoundChunk,
		e.MusicPlayLoopFlag, MixBgmChannel)

	e.MusicVolume = tmp

	if e.Mp3fadeinDuration > 0 {
		e.Mp3fadeinDurationInternal = e.Mp3fadeinDuration
		e.Mp3fadeStart = uint32(e.Now())

		ext := ""
		if idx := strings.LastIndex(e.MusicFileName, "."); idx >= 0 {
			ext = e.MusicFileName[idx+1:]
		}
		if ext == "OGG" || ext == "ogg" {
			// ogg 不等待淡入结束
			e.EventMode = IdleEventMode
			e.WaitEvent(0)
		} else {
			// 其它格式等淡入结束
			e.sndFadeBGMIn()
		}
	}

	return RetContinue
}
