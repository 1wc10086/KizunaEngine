package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kizuna/enginego/core"
)

// 本文件是 ONScripter_file.cpp / ONScripter_file2.cpp 的移植：存档的读写。
// 字节布局严格保持原版 2.8 的格式（含版本标记、定长字段与变量长文本），
// 以便与原版引擎的存档互通。

const (
	saveFileMagic        = "ONS"
	saveFileVersionMajor = 2
	saveFileVersionMinor = 8
)

// saveB2i 把布尔值写成原版使用的 0/1。
func saveB2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// saveFormatInt 对应 ScriptHandler::getStringFromInteger 的单字节路径：
// 右对齐到 numColumn 列，zeroInserted 时补 0（符号在填充之后）。
func saveFormatInt(no, numColumn int, zeroInserted bool) string {
	minus := 0
	if no < 0 {
		minus = 1
		no = -no
	}
	digits := 1
	for n := no; n >= 10; n /= 10 {
		digits++
	}
	if numColumn < 0 {
		numColumn = digits + minus
	}
	if digits+minus > numColumn {
		// 原版从低位保留 num_column 位，多余的高位直接丢弃。
		for i := 0; i < digits+minus-numColumn; i++ {
			no /= 10
		}
	}
	if minus == 1 {
		no = -no
	}
	if zeroInserted {
		return fmt.Sprintf("%0*d", numColumn, no)
	}
	return fmt.Sprintf("%*d", numColumn, no)
}

// SearchSaveFile 对应 ONScripter::searchSaveFile：查询存档是否存在并填时间信息。
func (e *Engine) SearchSaveFile(saveFileInfo *SaveFileInfo, no int) {
	numColumn := 1
	if e.NumSaveFile >= 10 {
		numColumn = 2
	}
	saveFileInfo.SjisNo = saveFormatInt(no, numColumn, false)

	dir := e.SaveDir
	if dir == "" {
		dir = e.ArchivePath
	}
	st, err := os.Stat(filepath.Join(dir, fmt.Sprintf("save%d.dat", no)))
	if err != nil {
		saveFileInfo.Valid = false
		return
	}

	t := time.Unix(st.ModTime().Unix(), 0)
	saveFileInfo.Month = int(t.Month())
	saveFileInfo.Day = t.Day()
	saveFileInfo.Hour = t.Hour()
	saveFileInfo.Minute = t.Minute()

	saveFileInfo.Valid = true
	saveFileInfo.SjisMonth = saveFormatInt(saveFileInfo.Month, 2, false)
	saveFileInfo.SjisDay = saveFormatInt(saveFileInfo.Day, 2, false)
	saveFileInfo.SjisHour = saveFormatInt(saveFileInfo.Hour, 2, false)
	saveFileInfo.SjisMinute = saveFormatInt(saveFileInfo.Minute, 2, true)
}

// ReadSaveStrFromFile 对应 ONScripter::readSaveStrFromFile：
// 取存档末尾追加的 "str"* 片段。失败返回空串（原版返回 NULL）。
func (e *Engine) ReadSaveStrFromFile(no int) string {
	filename := fmt.Sprintf("save%d.dat", no)
	length := e.LoadFileIOBuf(filename)
	if length == 0 {
		core.Logf("readSaveStrFromFile: can't open save file %s", filename)
		return ""
	}

	p := length - 1
	if p < 3 || e.FileIOBuf[p] != '*' || e.FileIOBuf[p-1] != '"' {
		return ""
	}
	p -= 2
	for e.FileIOBuf[p] != '"' && p > 0 {
		p--
	}
	if e.FileIOBuf[p] != '"' {
		return ""
	}
	length = length - p - 3
	return string(e.FileIOBuf[p+1 : p+1+length])
}

// LoadSaveFile 对应 ONScripter::loadSaveFile：校验魔数与版本后恢复状态。
func (e *Engine) LoadSaveFile(no int) int {
	filename := fmt.Sprintf("save%d.dat", no)
	length := e.LoadFileIOBuf(filename)
	if length == 0 {
		core.Logf("can't open save file %s", filename)
		return -1
	}
	// LoadFileIOBuf 在缓冲区已足够大时不会更新长度，这里补上以免读到旧数据。
	e.FileIOBufLen = length

	// 魔数
	i := 0
	for ; i < len(saveFileMagic); i++ {
		if e.ReadChar() != saveFileMagic[i] {
			break
		}
	}
	if i != len(saveFileMagic) {
		e.FileIOBufPtr = 0
		core.Logf("Save file version is unknown")
		return e.LoadSaveFile2(saveFileVersionMajor*100 + saveFileVersionMinor)
	}

	fileVersion := int(e.ReadChar()) * 100
	fileVersion += int(e.ReadChar())
	core.Logf("Save file version is %d.%d", fileVersion/100, fileVersion%100)
	if fileVersion > saveFileVersionMajor*100+saveFileVersionMinor {
		core.Logf("Save file is newer than %d.%d, please use the latest ONScripter.", saveFileVersionMajor, saveFileVersionMinor)
		return -1
	}
	if fileVersion >= 200 {
		return e.LoadSaveFile2(fileVersion)
	}
	core.Logf("Save file is too old.")
	return -1
}

// SaveMagicNumber 对应 ONScripter::saveMagicNumber。
func (e *Engine) SaveMagicNumber(outputFlag bool) {
	for i := 0; i < len(saveFileMagic); i++ {
		e.WriteChar(saveFileMagic[i], outputFlag)
	}
	e.WriteChar(saveFileVersionMajor, outputFlag)
	e.WriteChar(saveFileVersionMinor, outputFlag)
}

// StoreSaveFile 对应 ONScripter::storeSaveFile：
// 先空跑统计长度，再分配并真正序列化到 SaveDataBuf。
func (e *Engine) StoreSaveFile() {
	e.FileIOBufPtr = 0
	e.SaveMagicNumber(false)
	e.SaveSaveFile2(false)
	e.AllocFileIOBuf()
	e.SaveMagicNumber(true)
	e.SaveSaveFile2(true)
	e.SaveDataLen = e.FileIOBufPtr
	copy(e.SaveDataBuf, e.FileIOBuf[:e.SaveDataLen])
}

// WriteSaveFile 对应 ONScripter::writeSaveFile。
func (e *Engine) WriteSaveFile(no int, savestr string) int {
	e.SaveAll()

	filename := fmt.Sprintf("save%d.dat", no)
	copy(e.FileIOBuf, e.SaveDataBuf[:e.SaveDataLen])
	e.FileIOBufPtr = e.SaveDataLen
	if e.SaveFileIOBuf(filename, 0, savestr) != 0 {
		core.Logf("can't open save file %s for writing", filename)
		return -1
	}

	// 原版另外写一份去掉魔数的 sav/saveN.dat（失败不算错误）。
	magicLen := len(saveFileMagic) + 2
	filename = fmt.Sprintf("sav/save%d.dat", no)
	if e.SaveFileIOBuf(filename, magicLen, savestr) != 0 {
		core.Logf("can't open save file %s for writing (not an error)", filename)
	}
	return 0
}

// LoadSaveFile2 对应 ONScripter::loadSaveFile2：从 FileIOBuf 恢复引擎状态。
func (e *Engine) LoadSaveFile2(fileVersion int) int {
	e.StopSMPEG()
	e.DeleteNestInfo()

	e.ReadInt() // 1 ... < 2.96, 2 ... >= 2.96
	e.SentenceFont.IsBold = e.ReadInt() == 1
	e.SentenceFont.IsShadow = e.ReadInt() == 1

	e.ReadInt() // 0
	e.RmodeFlag = e.ReadInt() == 1
	e.SentenceFont.Color[0] = uint8(e.ReadInt())
	e.SentenceFont.Color[1] = uint8(e.ReadInt())
	e.SentenceFont.Color[2] = uint8(e.ReadInt())
	e.CursorInfo[0].Remove()

	var tmpName string
	e.ReadStr(&tmpName)
	e.LoadCursor(0, tmpName, 0, 0, false)
	e.ReadStr(&tmpName)
	e.LoadCursor(1, tmpName, 0, 0, false)

	e.WindowEffect.Effect = e.ReadInt()
	e.WindowEffect.Duration = e.ReadInt()
	e.ReadStr(&e.WindowEffect.Anim.ImageName) // 大概是动画图片名

	e.SentenceFont.Clear()
	// ttf_font 由宿主的文字渲染负责，Go 版 Font 没有对应字段。
	e.SentenceFont.TopXY[0] = e.ReadInt()
	e.SentenceFont.TopXY[1] = e.ReadInt()
	e.SentenceFont.NumXY[0] = e.ReadInt()
	e.SentenceFont.NumXY[1] = e.ReadInt()
	e.SentenceFont.FontSizeXY[0] = e.ReadInt()
	e.SentenceFont.FontSizeXY[1] = e.ReadInt()
	e.SentenceFont.PitchXY[0] = e.ReadInt()
	e.SentenceFont.PitchXY[1] = e.ReadInt()
	for i := 0; i < 3; i++ {
		e.SentenceFont.WindowColor[2-i] = e.ReadChar()
	}
	e.SentenceFont.IsTransparent = e.ReadChar() == 0x00
	e.SentenceFont.WaitTime = e.ReadInt()

	ai := &e.SentenceFontInfo
	ai.Remove()
	ai.OrigPos.X = e.ReadInt()
	ai.OrigPos.Y = e.ReadInt()
	ai.OrigPos.W = e.ReadInt() + 1 - ai.OrigPos.X
	ai.OrigPos.H = e.ReadInt() + 1 - ai.OrigPos.Y
	ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
	ai.ScalePosWH(e.ScreenRatio1, e.ScreenRatio2)
	e.ReadStr(&ai.ImageName)
	if !e.SentenceFont.IsTransparent && ai.ImageName != "" {
		e.ParseTaggedString(ai)
		e.SetupAnimationInfo(ai, &e.SentenceFont)
	}

	if e.ReadInt() == 1 {
		e.CursorInfo[0].AbsFlag = false
	} else {
		e.CursorInfo[0].AbsFlag = true
	}
	if e.ReadInt() == 1 {
		e.CursorInfo[1].AbsFlag = false
	} else {
		e.CursorInfo[1].AbsFlag = true
	}
	e.CursorInfo[0].OrigPos.X = e.ReadInt()
	e.CursorInfo[1].OrigPos.X = e.ReadInt()
	e.CursorInfo[0].OrigPos.Y = e.ReadInt()
	e.CursorInfo[1].OrigPos.Y = e.ReadInt()
	e.CursorInfo[0].ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
	e.CursorInfo[1].ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)

	// 背景
	e.BgInfo.Remove()
	e.ReadStr(&e.BgInfo.FileName)
	e.CreateBackground()

	for i := 0; i < 3; i++ {
		e.TachiInfo[i].Remove()
		e.ReadStr(&e.TachiInfo[i].ImageName)
		if e.TachiInfo[i].ImageName != "" {
			e.ParseTaggedString(&e.TachiInfo[i])
			e.SetupAnimationInfo(&e.TachiInfo[i], &e.SentenceFont)
		}
	}
	for i := 0; i < 3; i++ {
		e.TachiInfo[i].OrigPos.X = e.ReadInt()
	}
	for i := 0; i < 3; i++ {
		e.TachiInfo[i].OrigPos.Y = e.ReadInt()
	}
	for i := 0; i < 3; i++ {
		e.TachiInfo[i].ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
	}

	e.ReadInt() // 0
	e.ReadInt() // 0
	e.ReadInt() // 0
	if fileVersion >= 203 {
		e.ReadInt() // -1
		e.ReadInt() // -1
		e.ReadInt() // -1
	}

	for i := 0; i < MaxTextureNum; i++ {
		e.TextureInfo[i].Reset()
	}
	e.SmpegInfo = nil

	for i := 0; i < MaxSpriteNum; i++ {
		ai := &e.SpriteInfo[i]
		ai.Remove()
		e.ReadStr(&ai.ImageName)
		if ai.ImageName != "" {
			e.ParseTaggedString(ai)
			e.SetupAnimationInfo(ai, &e.SentenceFont)
		}
		ai.OrigPos.X = e.ReadInt()
		ai.OrigPos.Y = e.ReadInt()
		ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
		ai.Visible = e.ReadInt() == 1
		ai.CurrentCell = e.ReadInt()
		if fileVersion >= 203 {
			ai.Trans = e.ReadInt()
		}
	}

	e.ReadVariables(0, e.Script.GlobalVariableBorder)

	// gosub/for 嵌套栈：存档里按链表顺序平铺，读取时从尾部倒着走。
	numNest := e.ReadInt()
	e.LastNestInfo = &e.RootNestInfo
	if numNest > 0 {
		e.FileIOBufPtr += (numNest - 1) * 4
		for numNest > 0 {
			info := &NestInfo{}
			if e.LastNestInfo == &e.RootNestInfo {
				e.LastNestInfo = info
			}
			i := e.ReadInt()
			if i > 0 {
				info.NestMode = NestLabel
				info.NextScript = i // 原版 getAddress(i)：NextScript 已是下标
				e.FileIOBufPtr -= 8
				numNest--
			} else {
				info.NestMode = NestFor
				info.NextScript = -i
				e.FileIOBufPtr -= 16
				if e.FileIOBufPtr < 0 {
					e.FileIOBufPtr = 0
				}
				info.VarNo = e.ReadInt()
				info.To = e.ReadInt()
				info.Step = e.ReadInt()
				e.FileIOBufPtr -= 16
				if e.FileIOBufPtr < 0 { // 防损坏存档把读指针弄成负数
					e.FileIOBufPtr = 0
				}
				numNest -= 4
			}
			info.Next = e.RootNestInfo.Next
			if e.RootNestInfo.Next != nil {
				e.RootNestInfo.Next.Previous = info
			}
			e.RootNestInfo.Next = info
			info.Previous = &e.RootNestInfo
		}
		numNest = e.ReadInt()
		e.FileIOBufPtr += numNest * 4
	}
	// 原版 pretext_buf 是指向下一条脚本的指针；Go 版用剩余剧本文本的快照。
	if off := e.LastNestInfo.NextScript; off > 0 && off <= len(e.Script.ScriptBuffer) {
		e.PretextBuf = string(e.Script.ScriptBuffer[off:])
	} else {
		e.PretextBuf = ""
	}

	e.MonocroFlag = e.ReadInt() == 1
	for i := 0; i < 3; i++ {
		e.MonocroColor[2-i] = uint8(e.ReadInt())
	}
	for i := 0; i < 256; i++ {
		e.MonocroColorLUT[i][0] = uint8((int(e.MonocroColor[0]) * i) >> 8)
		e.MonocroColorLUT[i][1] = uint8((int(e.MonocroColor[1]) * i) >> 8)
		e.MonocroColorLUT[i][2] = uint8((int(e.MonocroColor[2]) * i) >> 8)
	}
	e.NegaMode = e.ReadInt()

	// 声音
	e.StopCommand()
	e.LoopbgmstopCommand()
	e.StopAllDWAVE()

	e.ReadStr(&e.MidiFileName)
	e.ReadStr(&e.WaveFileName)
	if i := e.ReadInt(); i >= 0 {
		e.CurrentCdTrack = i
	}

	// play, playonce (MIDI)
	if e.ReadInt() == 1 {
		e.MidiPlayLoopFlag = true
		e.CurrentCdTrack = -2
		e.PlaySound(e.MidiFileName, SoundMidi, e.MidiPlayLoopFlag, 0)
	} else {
		e.MidiPlayLoopFlag = false
	}

	// wave, waveloop
	e.WavePlayLoopFlag = e.ReadInt() == 1
	if e.WaveFileName != "" && e.WavePlayLoopFlag {
		e.PlaySound(e.WaveFileName, SoundChunk, e.WavePlayLoopFlag, MixWaveChannel)
	}

	// play, playonce (CD)
	e.CdPlayLoopFlag = e.ReadInt() == 1
	if e.CurrentCdTrack >= 0 {
		e.PlayCDAudio()
	}

	// bgm, mp3, mp3loop
	e.MusicPlayLoopFlag = e.ReadInt() == 1
	e.Mp3saveFlag = e.ReadInt() == 1
	e.ReadStr(&e.MusicFileName)
	if e.MusicFileName != "" {
		e.PlaySound(e.MusicFileName, SoundMusic|SoundMidi, e.MusicPlayLoopFlag, MixBgmChannel)
	}

	e.EraseTextWindowMode = e.ReadInt()
	e.ReadInt() // 1

	e.BarclearCommand()
	for i := 0; i < MaxParamNum; i++ {
		param := e.ReadInt()
		if param != 0 {
			ai := NewAnimation()
			e.BarInfo[i] = ai
			ai.TransMode = TransCopy
			ai.NumOfCells = 1

			ai.Param = param
			ai.OrigPos.X = e.ReadInt()
			ai.OrigPos.Y = e.ReadInt()
			ai.MaxWidth = e.ReadInt()
			ai.OrigPos.W = 0
			ai.OrigPos.H = e.ReadInt()
			ai.MaxParam = e.ReadInt()

			ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)

			for k := 0; k < 3; k++ {
				ai.Color[2-k] = e.ReadChar()
			}
			e.ReadChar() // 0x00

			if ai.MaxParam > 0 {
				w := ai.MaxWidth * ai.Param / ai.MaxParam
				if ai.MaxWidth > 0 && w > 0 {
					ai.OrigPos.W = w
				}
			}
			ai.ScalePosWH(e.ScreenRatio1, e.ScreenRatio2)
			ai.AllocImage(ai.Pos.W, ai.Pos.H)
			ai.Fill(ai.Color[0], ai.Color[1], ai.Color[2], 0xff)
		} else {
			e.ReadInt() // -1
			e.ReadInt() // 0
			e.ReadInt() // 0
			e.ReadInt() // 0
			e.ReadInt() // 0
			e.ReadInt() // 0
		}
	}

	e.PrnumclearCommand()
	for i := 0; i < MaxParamNum; i++ {
		param := e.ReadInt()
		if e.PrnumInfo[i] != nil { // 原版在 clear 之后判断，实际总是走 else 分支
			ai := NewAnimation()
			e.PrnumInfo[i] = ai
			ai.TransMode = TransString
			ai.NumOfCells = 1
			ai.ColorList = make([][3]uint8, 1)

			ai.Param = param
			ai.OrigPos.X = e.ReadInt()
			ai.OrigPos.Y = e.ReadInt()
			ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
			ai.FontSizeXY[0] = e.ReadInt()
			ai.FontSizeXY[1] = e.ReadInt()
			ai.FontPitch[0] = ai.FontSizeXY[0]
			ai.FontPitch[1] = ai.FontSizeXY[1]
			for k := 0; k < 3; k++ {
				ai.ColorList[0][2-k] = e.ReadChar()
			}
			e.ReadChar() // 0x00

			numBuf := saveFormatInt(ai.Param, 3, false)
			e.SetStr(&ai.FileName, numBuf, -1)
			e.SetupAnimationInfo(ai, &e.SentenceFont)
		} else {
			e.ReadInt() // -1
			e.ReadInt() // 0
			e.ReadInt() // 0
			e.ReadInt() // 0
			e.ReadInt() // 0
		}
	}

	e.ReadInt() // 1
	e.ReadInt() // 0
	e.ReadInt() // 1
	e.BtndefInfo.Remove()
	// blt_texture 由宿主管理，Go 端口没有对应纹理对象。
	e.ReadStr(&e.BtndefInfo.ImageName)
	if e.BtndefInfo.ImageName != "" {
		e.ParseTaggedString(&e.BtndefInfo)
		e.SetupAnimationInfo(&e.BtndefInfo, &e.SentenceFont)
		// 原版把 surface 混合模式设为 NONE；Go 的 Surface 没有该状态。
	}

	if fileVersion >= 202 {
		e.ReadArrayVariable()
	}

	e.ReadInt() // 0
	if e.ReadChar() == 1 {
		e.EraseTextWindowMode = 2
	}
	e.ReadChar() // 0
	e.ReadChar() // 0
	e.ReadChar() // 0
	e.ReadStr(&e.LoopBgmName[0])
	e.ReadStr(&e.LoopBgmName[1])
	if e.LoopBgmName[0] != "" {
		if e.LoopBgmName[1] != "" {
			e.PlaySound(e.LoopBgmName[1], SoundPreload|SoundChunk, false, MixLoopBgmChannel1)
		}
		e.PlaySound(e.LoopBgmName[0], SoundChunk, false, MixLoopBgmChannel0)
	}

	if fileVersion >= 201 {
		e.SentenceFont.RubyOnFlag = e.ReadInt() == 1
		e.RubyStruct.FontSizeXY[0] = e.ReadInt()
		e.RubyStruct.FontSizeXY[1] = e.ReadInt()
		e.ReadStr(&e.RubyStruct.FontName)
	}

	if fileVersion >= 204 {
		e.ReadInt()

		for i := 0; i < MaxSprite2Num; i++ {
			ai := &e.Sprite2Info[i]
			ai.Remove()
			e.ReadStr(&ai.ImageName)
			if ai.ImageName != "" {
				e.ParseTaggedString(ai)
				e.SetupAnimationInfo(ai, &e.SentenceFont)
			}
			ai.OrigPos.X = e.ReadInt()
			ai.OrigPos.Y = e.ReadInt()
			ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
			ai.ScaleX = e.ReadInt()
			ai.ScaleY = e.ReadInt()
			ai.Rot = e.ReadInt()
			ai.Visible = e.ReadInt() == 1
			ai.Trans = e.ReadInt()
			ai.BlendingMode = e.ReadInt()
			ai.AffinePos.X = 0
			ai.AffinePos.Y = 0
			ai.AffinePos.W = ai.Pos.W
			ai.AffinePos.H = ai.Pos.H
			ai.CalcAffineMatrix()
		}

		e.ReadInt()
		e.ReadInt()
		if fileVersion >= 205 {
			e.ReadInt() // 1
		}
		e.ReadInt()
		e.ReadInt()
		e.ReadInt()
		e.ReadInt()
		if fileVersion >= 205 {
			e.ReadChar() // 0
		}
	}

	if fileVersion >= 206 {
		e.ReadInt() // 0
		e.ReadInt() // 160
		e.ReadInt() // 320
		e.ReadInt() // 480
		if fileVersion >= 207 {
			e.UnderlineValue = e.ReadInt()
		} else {
			e.ReadInt() // 480
		}
	}

	textNum := e.ReadInt()
	e.StartPage = e.CurrentPage
	for i := 0; i < textNum && e.CurrentPage != nil; i++ {
		e.ClearCurrentPage()
		for {
			ch := e.ReadChar()
			if ch == 0 {
				// 原版把结尾的 0 也 add 进去再 text_count--；Go 版不保存该字节，
				// 页文本与计数保持一致。
				break
			}
			e.CurrentPage.Add(ch)
		}
		if fileVersion == 203 {
			e.ReadChar() // 0
		}
		e.CurrentPage = e.CurrentPage.Next
	}
	e.ClearCurrentPage()

	if fileVersion >= 205 {
		page := e.StartPage
		j := e.ReadInt()
		for i := 0; i < j && page != nil; i++ {
			var tag string
			e.ReadStr(&tag)
			if tag != "" {
				page.Tag = []byte(tag)
			} else {
				page.Tag = nil // 原版 readStr 对空串返回 NULL
			}
			page = page.Next
		}
	} else if fileVersion >= 204 {
		e.ReadInt()
		e.ReadInt()
	}

	i := e.ReadInt()
	e.CurrentLabelInfo = e.Script.GetLabelByLine(i)
	e.CurrentLine = i - e.CurrentLabelInfo.StartLine
	buf := e.Script.GetAddressByLine(i)

	j := e.ReadInt()
	for k := 0; k < j; k++ {
		for buf < len(e.Script.ScriptBuffer) && e.Script.ScriptBuffer[buf] != ':' {
			buf++
		}
		buf++
	}
	e.Script.SetCurrent(buf)

	e.DisplayMode = DisplayModeText
	e.ShelterDisplayMode = DisplayModeText
	e.ClickstrState = ClickNone
	e.DrawCursorFlag = false

	return 0
}

// SaveSaveFile2 对应 ONScripter::saveSaveFile2。
func (e *Engine) SaveSaveFile2(outputFlag bool) {
	e.WriteInt(2, outputFlag) // 2.8 起固定写 2
	e.WriteInt(saveB2i(e.SentenceFont.IsBold), outputFlag)
	e.WriteInt(saveB2i(e.SentenceFont.IsShadow), outputFlag)

	e.WriteInt(0, outputFlag)
	e.WriteInt(saveB2i(e.RmodeFlag), outputFlag)
	e.WriteInt(int(e.SentenceFont.Color[0]), outputFlag)
	e.WriteInt(int(e.SentenceFont.Color[1]), outputFlag)
	e.WriteInt(int(e.SentenceFont.Color[2]), outputFlag)
	e.WriteStr(e.CursorInfo[0].ImageName, outputFlag)
	e.WriteStr(e.CursorInfo[1].ImageName, outputFlag)

	e.WriteInt(e.WindowEffect.Effect, outputFlag)
	e.WriteInt(e.WindowEffect.Duration, outputFlag)
	e.WriteStr(e.WindowEffect.Anim.ImageName, outputFlag)

	e.WriteInt(e.SentenceFont.TopXY[0], outputFlag)
	e.WriteInt(e.SentenceFont.TopXY[1], outputFlag)
	e.WriteInt(e.SentenceFont.NumXY[0], outputFlag)
	e.WriteInt(e.SentenceFont.NumXY[1], outputFlag)
	e.WriteInt(e.SentenceFont.FontSizeXY[0], outputFlag)
	e.WriteInt(e.SentenceFont.FontSizeXY[1], outputFlag)
	e.WriteInt(e.SentenceFont.PitchXY[0], outputFlag)
	e.WriteInt(e.SentenceFont.PitchXY[1], outputFlag)
	for i := 0; i < 3; i++ {
		e.WriteChar(e.SentenceFont.WindowColor[2-i], outputFlag)
	}
	transChar := byte(0xff)
	if e.SentenceFont.IsTransparent {
		transChar = 0x00
	}
	e.WriteChar(transChar, outputFlag)
	e.WriteInt(e.SentenceFont.WaitTime, outputFlag)

	e.WriteInt(e.SentenceFontInfo.OrigPos.X, outputFlag)
	e.WriteInt(e.SentenceFontInfo.OrigPos.Y, outputFlag)
	e.WriteInt(e.SentenceFontInfo.OrigPos.W+e.SentenceFontInfo.OrigPos.X-1, outputFlag)
	e.WriteInt(e.SentenceFontInfo.OrigPos.H+e.SentenceFontInfo.OrigPos.Y-1, outputFlag)
	e.WriteStr(e.SentenceFontInfo.ImageName, outputFlag)

	e.WriteInt(saveB2i(!e.CursorInfo[0].AbsFlag), outputFlag)
	e.WriteInt(saveB2i(!e.CursorInfo[1].AbsFlag), outputFlag)
	e.WriteInt(e.CursorInfo[0].OrigPos.X, outputFlag)
	e.WriteInt(e.CursorInfo[1].OrigPos.X, outputFlag)
	e.WriteInt(e.CursorInfo[0].OrigPos.Y, outputFlag)
	e.WriteInt(e.CursorInfo[1].OrigPos.Y, outputFlag)

	e.WriteStr(e.BgInfo.FileName, outputFlag)
	for i := 0; i < 3; i++ {
		e.WriteStr(e.TachiInfo[i].ImageName, outputFlag)
	}
	for i := 0; i < 3; i++ {
		e.WriteInt(e.TachiInfo[i].OrigPos.X, outputFlag)
	}
	for i := 0; i < 3; i++ {
		e.WriteInt(e.TachiInfo[i].OrigPos.Y, outputFlag)
	}

	e.WriteInt(0, outputFlag)
	e.WriteInt(0, outputFlag)
	e.WriteInt(0, outputFlag)

	e.WriteInt(-1, outputFlag)
	e.WriteInt(-1, outputFlag)
	e.WriteInt(-1, outputFlag)

	for i := 0; i < MaxSpriteNum; i++ {
		ai := &e.SpriteInfo[i]
		e.WriteStr(ai.ImageName, outputFlag)
		e.WriteInt(ai.OrigPos.X, outputFlag)
		e.WriteInt(ai.OrigPos.Y, outputFlag)
		e.WriteInt(saveB2i(ai.Visible), outputFlag)
		e.WriteInt(ai.CurrentCell, outputFlag)
		e.WriteInt(ai.Trans, outputFlag)
	}

	e.WriteVariables(0, e.Script.GlobalVariableBorder, outputFlag)

	// 嵌套栈
	numNest := 0
	for info := e.RootNestInfo.Next; info != nil; info = info.Next {
		if info.NestMode == NestLabel {
			numNest++
		} else if info.NestMode == NestFor {
			numNest += 4
		}
	}
	e.WriteInt(numNest, outputFlag)
	for info := e.RootNestInfo.Next; info != nil; info = info.Next {
		if info.NestMode == NestLabel {
			e.WriteInt(info.NextScript, outputFlag) // 即原版 getOffset
		} else if info.NestMode == NestFor {
			e.WriteInt(info.VarNo, outputFlag)
			e.WriteInt(info.To, outputFlag)
			e.WriteInt(info.Step, outputFlag)
			e.WriteInt(-info.NextScript, outputFlag)
		}
	}

	e.WriteInt(saveB2i(e.MonocroFlag), outputFlag)
	for i := 0; i < 3; i++ {
		e.WriteInt(int(e.MonocroColor[2-i]), outputFlag)
	}
	e.WriteInt(e.NegaMode, outputFlag)

	// 声音
	e.WriteStr(e.MidiFileName, outputFlag)
	e.WriteStr(e.WaveFileName, outputFlag)
	if e.CurrentCdTrack >= 0 {
		e.WriteInt(e.CurrentCdTrack, outputFlag)
	} else {
		e.WriteInt(-1, outputFlag)
	}
	e.WriteInt(saveB2i(e.MidiPlayLoopFlag), outputFlag)
	e.WriteInt(saveB2i(e.WavePlayLoopFlag), outputFlag)
	e.WriteInt(saveB2i(e.CdPlayLoopFlag), outputFlag)
	e.WriteInt(saveB2i(e.MusicPlayLoopFlag), outputFlag)
	e.WriteInt(saveB2i(e.Mp3saveFlag), outputFlag)
	if e.Mp3saveFlag {
		e.WriteStr(e.MusicFileName, outputFlag)
	} else {
		e.WriteStr("", outputFlag) // 原版写 NULL
	}

	e.WriteInt(saveB2i(e.EraseTextWindowMode > 0), outputFlag)
	e.WriteInt(1, outputFlag)

	for i := 0; i < MaxParamNum; i++ {
		if ai := e.BarInfo[i]; ai != nil {
			e.WriteInt(ai.Param, outputFlag)
			e.WriteInt(ai.OrigPos.X, outputFlag)
			e.WriteInt(ai.OrigPos.Y, outputFlag)
			e.WriteInt(ai.MaxWidth, outputFlag)
			e.WriteInt(ai.OrigPos.H, outputFlag)
			e.WriteInt(ai.MaxParam, outputFlag)
			for j := 0; j < 3; j++ {
				e.WriteChar(ai.Color[2-j], outputFlag)
			}
			e.WriteChar(0x00, outputFlag)
		} else {
			e.WriteInt(0, outputFlag)
			e.WriteInt(-1, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
		}
	}

	for i := 0; i < MaxParamNum; i++ {
		if ai := e.PrnumInfo[i]; ai != nil {
			e.WriteInt(ai.Param, outputFlag)
			e.WriteInt(ai.OrigPos.X, outputFlag)
			e.WriteInt(ai.OrigPos.Y, outputFlag)
			e.WriteInt(ai.FontSizeXY[0], outputFlag)
			e.WriteInt(ai.FontSizeXY[1], outputFlag)
			for j := 0; j < 3; j++ {
				e.WriteChar(ai.ColorList[0][2-j], outputFlag)
			}
			e.WriteChar(0x00, outputFlag)
		} else {
			e.WriteInt(0, outputFlag)
			e.WriteInt(-1, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
			e.WriteInt(0, outputFlag)
		}
	}

	e.WriteInt(1, outputFlag)
	e.WriteInt(0, outputFlag)
	e.WriteInt(1, outputFlag)
	e.WriteStr(e.BtndefInfo.ImageName, outputFlag)

	e.WriteArrayVariable(outputFlag)

	e.WriteInt(0, outputFlag)
	eraseChar := byte(0)
	if e.EraseTextWindowMode == 2 {
		eraseChar = 1
	}
	e.WriteChar(eraseChar, outputFlag)
	e.WriteChar(0, outputFlag)
	e.WriteChar(0, outputFlag)
	e.WriteChar(0, outputFlag)
	e.WriteStr(e.LoopBgmName[0], outputFlag)
	e.WriteStr(e.LoopBgmName[1], outputFlag)

	e.WriteInt(saveB2i(e.SentenceFont.RubyOnFlag), outputFlag)
	e.WriteInt(e.RubyStruct.FontSizeXY[0], outputFlag)
	e.WriteInt(e.RubyStruct.FontSizeXY[1], outputFlag)
	e.WriteStr(e.RubyStruct.FontName, outputFlag)

	e.WriteInt(0, outputFlag)

	for i := 0; i < MaxSprite2Num; i++ {
		ai := &e.Sprite2Info[i]
		e.WriteStr(ai.ImageName, outputFlag)
		e.WriteInt(ai.OrigPos.X, outputFlag)
		e.WriteInt(ai.OrigPos.Y, outputFlag)
		e.WriteInt(ai.ScaleX, outputFlag)
		e.WriteInt(ai.ScaleY, outputFlag)
		e.WriteInt(ai.Rot, outputFlag)
		e.WriteInt(saveB2i(ai.Visible), outputFlag)
		e.WriteInt(ai.Trans, outputFlag)
		e.WriteInt(ai.BlendingMode, outputFlag)
	}

	e.WriteInt(0, outputFlag)
	e.WriteInt(0, outputFlag)
	e.WriteInt(1, outputFlag) // 205 起加入
	e.WriteInt(0, outputFlag)
	e.WriteInt(0, outputFlag)
	e.WriteInt(0, outputFlag)
	e.WriteInt(0, outputFlag)
	e.WriteChar(0, outputFlag) // 205 起加入

	e.WriteInt(0, outputFlag)                      // 206 起加入
	e.WriteInt(e.Script.ScreenWidth/4, outputFlag) // 206 起，208 改变含义
	e.WriteInt(e.Script.ScreenWidth/2, outputFlag)
	e.WriteInt(e.Script.ScreenWidth*3/4, outputFlag)
	e.WriteInt(e.UnderlineValue, outputFlag) // 207 起

	page := e.CurrentPage
	numPage := 0
	for page != nil && page != e.StartPage {
		page = page.Previous
		numPage++
	}

	e.WriteInt(numPage, outputFlag)
	for i := 0; i < numPage && page != nil; i++ {
		for j := 0; j < page.TextCount; j++ {
			e.WriteChar(page.Text[j], outputFlag)
		}
		e.WriteChar(0, outputFlag)
		page = page.Next
	}

	page = e.StartPage
	e.WriteInt(numPage, outputFlag)
	for i := 0; i < numPage && page != nil; i++ {
		for j := 0; j < len(page.Tag); j++ {
			e.WriteChar(page.Tag[j], outputFlag)
		}
		e.WriteChar(0, outputFlag)
		page = page.Next
	}

	e.WriteInt(e.CurrentLabelInfo.StartLine+e.CurrentLine, outputFlag)
	buf := e.Script.GetAddressByLine(e.CurrentLabelInfo.StartLine + e.CurrentLine)

	i := 0
	if !e.Script.IsText() {
		cur := e.Script.GetCurrent(true)
		for buf != cur && buf >= 0 && buf < len(e.Script.ScriptBuffer) {
			if e.Script.ScriptBuffer[buf] == ':' {
				i++
			}
			buf++
		}
	}
	e.WriteInt(i, outputFlag)
}
