package runtime

import (
	"io"
	"strings"

	"kizuna/enginego/core"
)

// 本文件移植 ONScripter_command.cpp 第 1536-2709 行：
// movieCommand .. gameCommand。

// cmdCNscVersion 对应原版 version.h 里的 NSC_VERSION。
const cmdCNscVersion = 296

// 回想按钮的默认图片（原版 DEFAULT_LOOKBACK_NAME0..3）。
var cmdCDefaultLookbackNames = [4]string{"uoncur.bmp", "uoffcur.bmp", "doncur.bmp", "doffcur.bmp"}

// MovieCommand 对应 ONScripter::movieCommand。
func (e *Engine) MovieCommand() int {
	if e.Script.CompareString("stop") {
		e.Script.ReadLabel()
		core.Logf(" [movie stop] is not supported yet!!")
		return RetContinue
	}

	e.Script.ReadStr()
	filename := string(e.Script.SaveStringBuffer())

	e.StopBGM(false)

	clickFlag := false
	loopFlag := false

	for e.Script.GetEndStatus()&EndComma != 0 {
		if e.Script.CompareString("pos") { // 尚未支持
			e.Script.ReadLabel()
			e.Script.ReadInt()
			e.Script.ReadInt()
			e.Script.ReadInt()
			e.Script.ReadInt()
			core.Logf(" [movie pos] is not supported yet!!")
		} else if e.Script.CompareString("click") {
			e.Script.ReadLabel()
			clickFlag = true
		} else if e.Script.CompareString("loop") {
			e.Script.ReadLabel()
			loopFlag = true
		} else if e.Script.CompareString("async") { // 尚未支持
			e.Script.ReadLabel()
			core.Logf(" [movie async] is not supported yet!!")
		} else {
			e.Script.ReadLabel()
		}
	}

	if e.PlayMPEG(filename, clickFlag, loopFlag) != 0 {
		e.EndCommand()
	}

	return RetContinue
}

// MovemousecursorCommand 对应 ONScripter::movemousecursorCommand。
func (e *Engine) MovemousecursorCommand() int {
	x := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	y := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	x = x*e.ScreenDeviceWidth/e.ScreenWidth + e.RenderViewRect.X
	y = y*e.ScreenDeviceHeight/e.ScreenHeight + e.RenderViewRect.Y

	e.WarpMouse(x, y)

	return RetContinue
}

// MonocroCommand 对应 ONScripter::monocroCommand。
func (e *Engine) MonocroCommand() int {
	if e.Script.CompareString("off") {
		e.Script.ReadLabel()
		e.MonocroFlag = false
	} else {
		e.MonocroFlag = true
		e.ReadColor(&e.MonocroColor, string(e.Script.ReadStr()))

		for i := 0; i < 256; i++ {
			e.MonocroColorLUT[i][0] = uint8((int(e.MonocroColor[0]) * i) >> 8)
			e.MonocroColorLUT[i][1] = uint8((int(e.MonocroColor[1]) * i) >> 8)
			e.MonocroColorLUT[i][2] = uint8((int(e.MonocroColor[2]) * i) >> 8)
		}
	}

	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)

	return RetContinue
}

// Menu_windowCommand 对应 ONScripter::menu_windowCommand。
func (e *Engine) Menu_windowCommand() int {
	e.SetFullScreen(false)
	return RetContinue
}

// Menu_fullCommand 对应 ONScripter::menu_fullCommand。
func (e *Engine) Menu_fullCommand() int {
	e.SetFullScreen(true)
	return RetContinue
}

// Menu_click_pageCommand 对应 ONScripter::menu_click_pageCommand。
func (e *Engine) Menu_click_pageCommand() int {
	e.SkipMode |= SkipToEop
	return RetContinue
}

// Menu_click_defCommand 对应 ONScripter::menu_click_defCommand。
func (e *Engine) Menu_click_defCommand() int {
	e.SkipMode &^= SkipToEop
	return RetContinue
}

// Menu_automodeCommand 对应 ONScripter::menu_automodeCommand。
func (e *Engine) Menu_automodeCommand() int {
	e.AutomodeFlag = true
	e.SkipMode &^= SkipNormal
	core.Logf("menu_automode: change to automode")

	return RetContinue
}

// Lsp2Command 对应 ONScripter::lsp2Command。
func (e *Engine) Lsp2Command() int {
	e.LeaveTextDisplayMode(false)

	v := true
	if e.Script.IsName("lsph2") ||
		e.Script.IsName("lsph2add") ||
		e.Script.IsName("lsph2sub") {
		v = false
	}

	blendMode := BlendNormal
	if e.Script.IsName("lsp2add") || e.Script.IsName("lsph2add") {
		blendMode = BlendAdd
	} else if e.Script.IsName("lsp2sub") || e.Script.IsName("lsph2sub") {
		blendMode = BlendSub
	}

	no := e.Script.ReadInt()
	ai := &e.Sprite2Info[no]

	if ai.ImageSurface != nil && ai.Visible {
		e.DirtyRect.Add(ai.BoundingRect)
	}
	ai.Visible = v
	ai.BlendingMode = blendMode

	buf := e.Script.ReadStr()
	ai.SetImageName(string(buf))

	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	cmdCScalePos(ai, e.ScreenRatio1, e.ScreenRatio2)
	ai.ScaleX = e.Script.ReadInt()
	ai.ScaleY = e.Script.ReadInt()
	ai.Rot = e.Script.ReadInt()

	if e.Script.GetEndStatus()&EndComma != 0 {
		ai.Trans = e.Script.ReadInt()
	} else {
		ai.Trans = -1
	}

	e.ParseTaggedString(ai)
	e.SetupAnimationInfo(ai, nil)
	ai.CalcAffineMatrix()

	if ai.Visible {
		e.DirtyRect.Add(ai.BoundingRect)
	}

	return RetContinue
}

// LspCommand 对应 ONScripter::lspCommand。
func (e *Engine) LspCommand() int {
	e.LeaveTextDisplayMode(false)

	v := true
	if e.Script.IsName("lsph") {
		v = false
	}

	no := e.Script.ReadInt()
	ai := &e.SpriteInfo[no]

	if ai.ImageSurface != nil && ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}
	ai.Visible = v

	buf := e.Script.ReadStr()
	ai.SetImageName(string(buf))
	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	cmdCScalePos(ai, e.ScreenRatio1, e.ScreenRatio2)

	if e.Script.GetEndStatus()&EndComma != 0 {
		ai.Trans = e.Script.ReadInt()
	} else {
		ai.Trans = -1
	}

	e.ParseTaggedString(ai)
	e.SetupAnimationInfo(ai, nil)

	if ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}

	return RetContinue
}

// LoopbgmstopCommand 对应 ONScripter::loopbgmstopCommand。
func (e *Engine) LoopbgmstopCommand() int {
	// 原版释放两个循环 BGM 通道的 chunk；这里清掉通道状态。
	for ch := MixLoopBgmChannel0; ch <= MixLoopBgmChannel1; ch++ {
		if e.WaveChannels[ch] != "" {
			e.sndStop(sndKindStopBGM, ch)
			e.WaveChannels[ch] = ""
			e.WaveChannelLoop[ch] = false
		}
	}
	e.LoopBgmName[0] = ""

	return RetContinue
}

// LoopbgmCommand 对应 ONScripter::loopbgmCommand。
func (e *Engine) LoopbgmCommand() int {
	e.SetStr(&e.LoopBgmName[0], string(e.Script.ReadStr()), -1)
	e.SetStr(&e.LoopBgmName[1], string(e.Script.ReadStr()), -1)

	e.PlaySound(e.LoopBgmName[1], SoundPreload|SoundChunk, false, MixLoopBgmChannel1)
	e.PlaySound(e.LoopBgmName[0], SoundChunk, false, MixLoopBgmChannel0)

	return RetContinue
}

// LookbackflushCommand 对应 ONScripter::lookbackflushCommand。
func (e *Engine) LookbackflushCommand() int {
	e.CurrentPage = e.CurrentPage.Next
	for i := 0; i < e.MaxPageList-1; i++ {
		e.CurrentPage.TextCount = 0
		e.CurrentPage = e.CurrentPage.Next
	}
	e.ClearCurrentPage()
	e.StartPage = e.CurrentPage

	return RetContinue
}

// LookbackbuttonCommand 对应 ONScripter::lookbackbuttonCommand。
func (e *Engine) LookbackbuttonCommand() int {
	for i := 0; i < 4; i++ {
		e.SetStr(&e.LookbackInfo[i].ImageName, string(e.Script.ReadStr()), -1)
		e.ParseTaggedString(&e.LookbackInfo[i])
		e.SetupAnimationInfo(&e.LookbackInfo[i], nil)
	}

	return RetContinue
}

// LogspCommand 对应 ONScripter::logspCommand。
func (e *Engine) LogspCommand() int {
	e.LeaveTextDisplayMode(false)

	logsp2Flag := false
	if e.Script.IsName("logsp2") {
		logsp2Flag = true
	}

	no := e.Script.ReadInt()
	ai := &e.SpriteInfo[no]

	if ai.ImageSurface != nil && ai.Visible {
		e.DirtyRect.Add(ai.Pos)
	}
	ai.Remove()
	e.SetStr(&ai.FileName, string(e.Script.ReadStr()), -1)

	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	cmdCScalePos(ai, e.ScreenRatio1, e.ScreenRatio2)

	ai.TransMode = TransString
	if logsp2Flag {
		ai.FontSizeXY[0] = e.Script.ReadInt()
		ai.FontSizeXY[1] = e.Script.ReadInt()
		ai.FontPitch[0] = e.Script.ReadInt() + ai.FontSizeXY[0]
		ai.FontPitch[1] = e.Script.ReadInt() + ai.FontSizeXY[1]
	} else {
		ai.FontSizeXY[0] = e.SentenceFont.FontSizeXY[0]
		ai.FontSizeXY[1] = e.SentenceFont.FontSizeXY[1]
		ai.FontPitch[0] = e.SentenceFont.PitchXY[0]
		ai.FontPitch[1] = e.SentenceFont.PitchXY[1]
	}

	// 先数一遍颜色参数，再回到起点逐个读取。
	current := e.Script.GetNext()
	num := 0
	for e.Script.GetEndStatus()&EndComma != 0 {
		e.Script.ReadStr()
		num++
	}

	e.Script.SetCurrent(current)
	if num == 0 {
		ai.NumOfCells = 1
		ai.ColorList = make([][3]uint8, ai.NumOfCells)
		e.ReadColor(&ai.ColorList[0], "#ffffff")
	} else {
		ai.NumOfCells = num
		ai.ColorList = make([][3]uint8, ai.NumOfCells)
		for i := 0; i < num; i++ {
			e.ReadColor(&ai.ColorList[i], string(e.Script.ReadStr()))
		}
	}

	ai.IsSingleLine = false
	ai.IsTightRegion = false
	ai.IsRubyDrawable = e.SentenceFont.RubyOnFlag
	e.SentenceFont.IsNewlineAccepted = true
	e.SetupAnimationInfo(ai, nil)
	e.SentenceFont.IsNewlineAccepted = false
	ai.Visible = true
	e.DirtyRect.Add(ai.Pos)

	return RetContinue
}

// LocateCommand 对应 ONScripter::locateCommand。
func (e *Engine) LocateCommand() int {
	x := e.Script.ReadInt()
	y := e.Script.ReadInt()
	e.SentenceFont.SetXY(x, y)

	return RetContinue
}

// LoadgameCommand 对应 ONScripter::loadgameCommand。
func (e *Engine) LoadgameCommand() int {
	no := e.Script.ReadInt()

	fadeout := e.Mp3fadeoutDuration
	e.Mp3fadeoutDuration = 0 // 读档期间不做淡出
	if e.LoadSaveFile(no) == 0 {
		e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
		e.Flush(e.RefreshMode(), nil, true, false)

		e.SaveonFlag = true
		e.InternalSaveonFlag = true
		e.SkipMode &^= SkipNormal
		e.AutomodeFlag = false
		e.DeleteButtonLink()
		e.DeleteSelectLink()
		e.TextOnFlag = false
		e.IndentOffset = 0
		e.LineEnterStatus = 0
		e.PageEnterStatus = 0
		e.StringBufferOffset = 0
		e.BreakFlag = false

		e.FlushEvent()
		e.runLuaLoadCallback(no)

		if e.LoadgosubLabel != "" {
			e.GosubReal(e.LoadgosubLabel, e.Script.GetCurrent(false), false)
		}
	}

	e.Mp3fadeoutDuration = fadeout

	return RetContinue
}

// LdCommand 对应 ONScripter::ldCommand。
func (e *Engine) LdCommand() int {
	e.LeaveTextDisplayMode(false)

	label := e.Script.ReadLabel()
	loc := byte(0)
	if len(label) > 0 {
		loc = label[0]
	}
	no := -1
	switch loc {
	case 'l':
		no = 0
	case 'c':
		no = 1
	case 'r':
		no = 2
	}

	var buf []byte
	if no >= 0 {
		buf = e.Script.ReadStr()
	}

	if no >= 0 {
		ai := &e.TachiInfo[no]

		if ai.ImageSurface != nil {
			e.DirtyRect.Add(ai.Pos)
		}
		ai.SetImageName(string(buf))
		e.ParseTaggedString(ai)
		e.SetupAnimationInfo(ai, nil)

		if ai.ImageSurface != nil {
			ai.Visible = true
			ai.OrigPos.X = e.ScreenWidth*(no+1)*e.ScreenRatio2/(4*e.ScreenRatio1) - ai.OrigPos.W/2
			ai.OrigPos.Y = e.UnderlineValue - ai.ImageSurface.H*e.ScreenRatio2/e.ScreenRatio1
			cmdCScalePos(ai, e.ScreenRatio1, e.ScreenRatio2)
			e.DirtyRect.Add(ai.Pos)
		}
	}

	el := e.ParseEffect(true)
	if e.SetEffect(el) {
		return RetContinue
	}
	for e.DoEffect(el, true) {
	}

	return RetContinue
}

// LayermessageCommand 对应 ONScripter::layermessageCommand。
func (e *Engine) LayermessageCommand() int {
	no := e.Script.ReadInt()
	message := string(e.Script.ReadStr())

	if layer := e.LayerAt(no); layer != nil && layer.Handler != nil {
		e.GetretStr = layer.Handler.Message(message, &e.GetretInt)
	}

	return RetContinue
}

// KinsokuCommand 对应 ONScripter::kinsokuCommand。
func (e *Engine) KinsokuCommand() int {
	if e.Script.CompareString("on") {
		e.IsKinsoku = true
		e.Script.ReadLabel()
	} else if e.Script.CompareString("off") {
		e.IsKinsoku = false
		e.Script.ReadLabel()
	}

	return RetContinue
}

// JumpfCommand 对应 ONScripter::jumpfCommand。
func (e *Engine) JumpfCommand() int {
	buf := e.Script.GetNext()
	for buf < len(e.Script.ScriptBuffer) &&
		e.Script.ScriptBuffer[buf] != 0 && e.Script.ScriptBuffer[buf] != '~' {
		buf++
	}
	if buf < len(e.Script.ScriptBuffer) && e.Script.ScriptBuffer[buf] == '~' {
		buf++
	}

	e.Script.SetCurrent(buf)
	e.CurrentLabelInfo = e.Script.GetLabelByAddress(buf)
	e.CurrentLine = e.Script.GetLineByAddress(buf)

	return RetContinue
}

// JumpbCommand 对应 ONScripter::jumpbCommand。
func (e *Engine) JumpbCommand() int {
	pos := e.LastTilde.NextScript
	e.Script.SetCurrent(pos)
	e.CurrentLabelInfo = e.Script.GetLabelByAddress(pos)
	e.CurrentLine = e.Script.GetLineByAddress(pos)

	return RetContinue
}

// IspageCommand 对应 ONScripter::ispageCommand。
func (e *Engine) IspageCommand() int {
	e.Script.ReadInt()

	if e.TextgosubClickstrState == ClickNewpage {
		e.Script.SetInt(&e.Script.CurrentVariable, 1, 0)
	} else {
		e.Script.SetInt(&e.Script.CurrentVariable, 0, 0)
	}

	return RetContinue
}

// IsfullCommand 对应 ONScripter::isfullCommand。
func (e *Engine) IsfullCommand() int {
	e.Script.ReadInt()
	if e.FullscreenMode {
		e.Script.SetInt(&e.Script.CurrentVariable, 1, 0)
	} else {
		e.Script.SetInt(&e.Script.CurrentVariable, 0, 0)
	}

	return RetContinue
}

// IsskipCommand 对应 ONScripter::isskipCommand。
func (e *Engine) IsskipCommand() int {
	e.Script.ReadInt()

	if e.AutomodeFlag {
		e.Script.SetInt(&e.Script.CurrentVariable, 2, 0)
	} else if e.SkipMode&SkipNormal != 0 {
		e.Script.SetInt(&e.Script.CurrentVariable, 1, 0)
	} else {
		e.Script.SetInt(&e.Script.CurrentVariable, 0, 0)
	}

	return RetContinue
}

// IsdownCommand 对应 ONScripter::isdownCommand。
func (e *Engine) IsdownCommand() int {
	e.Script.ReadInt()

	// Android 上多指触摸不算按下（原版 ANDROID 分支）。
	if e.NumFingers > 1 {
		e.CurrentButtonState.DownFlag = false
	}

	if e.CurrentButtonState.DownFlag {
		e.Script.SetInt(&e.Script.CurrentVariable, 1, 0)
	} else {
		e.Script.SetInt(&e.Script.CurrentVariable, 0, 0)
	}

	return RetContinue
}

// InputCommand 对应 ONScripter::inputCommand。
func (e *Engine) InputCommand() int {
	e.Script.ReadStr()

	if e.Script.CurrentVariable.Type != VarStr {
		e.ErrorAndExit("input: no string variable.")
	}
	no := e.Script.CurrentVariable.VarNo

	e.Script.ReadStr() // 描述
	buf := e.Script.ReadStr()
	e.SetStr(&e.Script.GetVariableData(no).Str, string(buf), -1)

	core.Logf("*** inputCommand(): $%d is set to the default value: %s", no, string(buf))
	e.Script.ReadInt() // maxlen
	e.Script.ReadInt() // widechar
	if e.Script.GetEndStatus()&EndComma != 0 {
		e.Script.ReadInt() // 窗口宽
		e.Script.ReadInt() // 窗口高
		e.Script.ReadInt() // 文本框宽
		e.Script.ReadInt() // 文本框高
	}

	return RetContinue
}

// IndentCommand 对应 ONScripter::indentCommand。
func (e *Engine) IndentCommand() int {
	e.IndentOffset = e.Script.ReadInt()

	return RetContinue
}

// HumanorderCommand 对应 ONScripter::humanorderCommand。
func (e *Engine) HumanorderCommand() int {
	e.LeaveTextDisplayMode(false)

	buf := e.Script.ReadStr()
	for i := 0; i < 3; i++ {
		ch := byte(0)
		if i < len(buf) {
			ch = buf[i]
		}
		switch ch {
		case 'l':
			e.HumanOrder[i] = 0
		case 'c':
			e.HumanOrder[i] = 1
		case 'r':
			e.HumanOrder[i] = 2
		default:
			e.HumanOrder[i] = -1
		}
	}

	for i := 0; i < 3; i++ {
		if e.TachiInfo[i].ImageSurface != nil {
			e.DirtyRect.Add(e.TachiInfo[i].Pos)
		}
	}

	el := e.ParseEffect(true)
	if e.SetEffect(el) {
		return RetContinue
	}
	for e.DoEffect(el, true) {
	}

	return RetContinue
}

// GetzxcCommand 对应 ONScripter::getzxcCommand。
func (e *Engine) GetzxcCommand() int {
	e.GetzxcFlag = true

	return RetContinue
}

// GetvoicevolCommand 对应 ONScripter::getvoicevolCommand。
func (e *Engine) GetvoicevolCommand() int {
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.VoiceVolume, 0)

	return RetContinue
}

// GetversionCommand 对应 ONScripter::getversionCommand。
func (e *Engine) GetversionCommand() int {
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, cmdCNscVersion, 0)

	return RetContinue
}

// GettimerCommand 对应 ONScripter::gettimerCommand。
func (e *Engine) GettimerCommand() int {
	gettimerFlag := e.Script.IsName("gettimer")
	// "getbtntimer" 走按钮计时分支，无需额外处理。
	e.Script.ReadInt()

	if gettimerFlag {
		e.Script.SetInt(&e.Script.CurrentVariable, e.Now()-int(e.InternalTimer), 0)
	} else {
		e.Script.SetInt(&e.Script.CurrentVariable, e.BtnwaitTime, 0)
	}

	return RetContinue
}

// GettextCommand 对应 ONScripter::gettextCommand。
func (e *Engine) GettextCommand() int {
	e.Script.ReadStr()
	no := e.Script.CurrentVariable.VarNo

	var out []byte
	if e.CurrentPage != nil {
		count := e.CurrentPage.TextCount
		if count > len(e.CurrentPage.Text) {
			count = len(e.CurrentPage.Text)
		}
		for i := 0; i < count; i++ {
			if e.CurrentPage.Text[i] != 0x0a {
				out = append(out, e.CurrentPage.Text[i])
			}
		}
	}

	e.SetStr(&e.Script.GetVariableData(no).Str, string(out), -1)

	return RetContinue
}

// GettaglogCommand 对应 ONScripter::gettaglogCommand。
func (e *Engine) GettaglogCommand() int {
	e.Script.ReadVariable(false)
	e.Script.PushVariable()

	pageNo := e.Script.ReadInt()

	page := e.CurrentPage
	for page != nil && page != e.StartPage && pageNo > 0 {
		pageNo--
		page = page.Previous
	}

	tag := ""
	if page != nil && page.Tag != nil {
		tag = string(page.Tag)
	}
	e.SetStr(&e.Script.GetVariableData(e.Script.PushedVariable.VarNo).Str, tag, -1)

	return RetContinue
}

// GettagCommand 对应 ONScripter::gettagCommand。
//
// 原版把 pretext_buf 当成 script_h 的当前缓冲区逐段解析；Go 端地址是剧本
// 下标，无法指向任意字符串，所以这里直接在 pretext 字符串上切分字段。
func (e *Engine) GettagCommand() int {
	if e.LastNestInfo.Previous == nil || e.LastNestInfo.NestMode != NestLabel {
		e.ErrorAndExit("gettag: not in a subroutine, i.e. pretextgosub")
	}

	openBracket := string(e.Script.EncodeText("【"))
	closeBracket := string(e.Script.EncodeText("】"))

	tag := e.PretextBuf
	if len(tag) > 0 && tag[0] == '[' {
		tag = tag[1:]
	} else if e.ZenkakkoFlag && strings.HasPrefix(tag, openBracket) {
		tag = tag[len(openBracket):]
	} else {
		tag = ""
	}
	// pretext_buf points at the source line, which can have dialogue after
	// the closing bracket. Walk whole encoded characters to find the delimiter.
	tagBytes := []byte(tag)
	for pos := 0; pos < len(tagBytes); pos += e.Script.CharLen(tagBytes, pos) {
		if tagBytes[pos] == ']' || tagBytes[pos] == '\n' || tagBytes[pos] == 0 ||
			(e.ZenkakkoFlag && strings.HasPrefix(tag[pos:], closeBracket)) {
			tag = tag[:pos]
			break
		}
	}

	fields := strings.Split(tag, "/")
	fieldNo := 0

	for {
		e.Script.ReadVariable(false)
		endStatus := e.Script.GetEndStatus()
		e.Script.PushVariable()

		typ := e.Script.PushedVariable.Type
		if typ&(VarInt|VarArray) != 0 {
			val := 0
			if fieldNo < len(fields) {
				pos := 0
				val = e.cmdCParseInt(fields[fieldNo], &pos)
			}
			e.Script.SetInt(&e.Script.PushedVariable, val, 0)
		} else if typ&VarStr != 0 {
			val := ""
			if fieldNo < len(fields) {
				val = fields[fieldNo]
			}
			e.SetStr(&e.Script.GetVariableData(e.Script.PushedVariable.VarNo).Str, val, -1)
		}
		fieldNo++

		if endStatus&EndComma == 0 {
			break
		}
	}

	e.PretextBuf = ""

	return RetContinue
}

// cmdCParseInt 对应 ScriptHandler::parseInt 的常用路径：
// 支持 %变量 引用、数字别名与直接数字。
func (e *Engine) cmdCParseInt(str string, pos *int) int {
	for *pos < len(str) && (str[*pos] == ' ' || str[*pos] == '\t') {
		(*pos)++
	}

	if *pos < len(str) && str[*pos] == '%' {
		(*pos)++
		no := e.cmdCParseInt(str, pos)
		return e.Script.GetVariableData(no).Num
	}

	aliasNo := 0
	directNumFlag := false
	numAliasFlag := false
	var aliasBuf []byte
	bufStart := *pos

	for *pos < len(str) {
		ch := str[*pos]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			if directNumFlag {
				break
			}
			numAliasFlag = true
			if len(aliasBuf) < 255 {
				aliasBuf = append(aliasBuf, ch)
			}
		} else if ch >= '0' && ch <= '9' {
			if !numAliasFlag {
				directNumFlag = true
			}
			if directNumFlag {
				aliasNo = aliasNo*10 + int(ch-'0')
			} else if len(aliasBuf) < 255 {
				aliasBuf = append(aliasBuf, ch)
			}
		} else {
			break
		}
		(*pos)++
	}

	if *pos-bufStart == 0 {
		return 0
	}
	if numAliasFlag {
		found := false
		for i := range e.Script.NumAliases {
			if e.Script.NumAliases[i].Alias == string(aliasBuf) {
				aliasNo = e.Script.NumAliases[i].Num
				found = true
				break
			}
		}
		if !found {
			*pos = bufStart
			return 0
		}
	}
	for *pos < len(str) && (str[*pos] == ' ' || str[*pos] == '\t') {
		(*pos)++
	}

	return aliasNo
}

// GettabCommand 对应 ONScripter::gettabCommand。
func (e *Engine) GettabCommand() int {
	e.GettabFlag = true

	return RetContinue
}

// GetspsizeCommand 对应 ONScripter::getspsizeCommand。
func (e *Engine) GetspsizeCommand() int {
	no := e.Script.ReadInt()

	e.Script.ReadVariable(false)
	e.Script.SetInt(&e.Script.CurrentVariable, e.SpriteInfo[no].OrigPos.W, 0)
	e.Script.ReadVariable(false)
	e.Script.SetInt(&e.Script.CurrentVariable, e.SpriteInfo[no].OrigPos.H, 0)
	if e.Script.GetEndStatus()&EndComma != 0 {
		e.Script.ReadVariable(false)
		e.Script.SetInt(&e.Script.CurrentVariable, e.SpriteInfo[no].NumOfCells, 0)
	}

	return RetContinue
}

// GetspposCommand 对应 ONScripter::getspposCommand。
func (e *Engine) GetspposCommand() int {
	no := e.Script.ReadInt()

	e.Script.ReadVariable(false)
	e.Script.SetInt(&e.Script.CurrentVariable, e.SpriteInfo[no].OrigPos.X, 0)

	e.Script.ReadVariable(false)
	e.Script.SetInt(&e.Script.CurrentVariable, e.SpriteInfo[no].OrigPos.Y, 0)

	return RetContinue
}

// GetspmodeCommand 对应 ONScripter::getspmodeCommand。
func (e *Engine) GetspmodeCommand() int {
	e.Script.ReadVariable(false)
	e.Script.PushVariable()

	no := e.Script.ReadInt()
	if e.SpriteInfo[no].Visible {
		e.Script.SetInt(&e.Script.PushedVariable, 1, 0)
	} else {
		e.Script.SetInt(&e.Script.PushedVariable, 0, 0)
	}

	return RetContinue
}

// GetsevolCommand 对应 ONScripter::getsevolCommand。
func (e *Engine) GetsevolCommand() int {
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.SeVolume, 0)

	return RetContinue
}

// GetscreenshotCommand 对应 ONScripter::getscreenshotCommand。
func (e *Engine) GetscreenshotCommand() int {
	w := e.Script.ReadInt()
	if e.DisableRescaleFlag {
		w = w * e.ScreenRatio1 / e.ScreenRatio2
	}
	h := e.Script.ReadInt()
	if e.DisableRescaleFlag {
		h = h * e.ScreenRatio1 / e.ScreenRatio2
	}
	if w == 0 {
		w = 1
	}
	if h == 0 {
		h = 1
	}

	e.ScreenshotW = w
	e.ScreenshotH = h

	// 全屏时截图尺寸与屏幕不一致，统一按屏幕大小缓存。
	if e.ScreenshotSurface == nil {
		e.ScreenshotSurface = (NewAnimation()).Alloc32BitSurface(e.ScreenWidth, e.ScreenHeight)
	}
	if e.ScreenshotSurface != nil && e.AccumulationSurface != nil {
		e.ScreenshotSurface.CopyFrom(e.AccumulationSurface,
			Rect{X: 0, Y: 0, W: e.AccumulationSurface.W, H: e.AccumulationSurface.H}, 0, 0)
	}

	return RetContinue
}

// GetsavestrCommand 对应 ONScripter::getsavestrCommand。
func (e *Engine) GetsavestrCommand() int {
	e.Script.ReadVariable(false)
	if e.Script.CurrentVariable.Type != VarStr {
		e.ErrorAndExit("getsavestr: no string variable.")
	}
	e.Script.PushVariable()

	no := e.Script.ReadInt()
	buf := e.ReadSaveStrFromFile(no)

	e.SetStr(&e.Script.GetVariableData(e.Script.PushedVariable.VarNo).Str, buf, -1)

	return RetContinue
}

// GetpageupCommand 对应 ONScripter::getpageupCommand。
func (e *Engine) GetpageupCommand() int {
	e.GetpageupFlag = true

	return RetContinue
}

// GetpageCommand 对应 ONScripter::getpageCommand。
func (e *Engine) GetpageCommand() int {
	e.GetpageupFlag = true
	e.GetpagedownFlag = true

	return RetContinue
}

// GetretCommand 对应 ONScripter::getretCommand。
func (e *Engine) GetretCommand() int {
	e.Script.ReadVariable(false)

	typ := e.Script.CurrentVariable.Type
	if typ == VarInt || typ == VarArray {
		e.Script.SetInt(&e.Script.CurrentVariable, e.GetretInt, 0)
	} else if typ == VarStr {
		no := e.Script.CurrentVariable.VarNo
		e.SetStr(&e.Script.GetVariableData(no).Str, e.GetretStr, -1)
	} else {
		e.ErrorAndExit("getret: no variable.")
	}

	return RetContinue
}

// GetregCommand 对应 ONScripter::getregCommand。
//
// 原版借 script_h 的字符串缓冲区逐行解析 registry 文件；Go 端直接按
// INI 语义读取，效果相同。
func (e *Engine) GetregCommand() int {
	e.Script.ReadVariable(false)

	if e.Script.CurrentVariable.Type != VarStr {
		e.ErrorAndExit("getreg: no string variable.")
	}
	no := e.Script.CurrentVariable.VarNo

	path := string(e.Script.ReadStr())
	key := string(e.Script.ReadStr())

	core.Logf("  reading Registry file for [%s] %s", path, key)

	fp, err := e.Script.Fopen(e.RegistryFile, "r", false)
	if err != nil {
		core.Logf("Cannot open file [%s]", e.RegistryFile)
		return RetContinue
	}
	defer fp.Close()

	data, _ := io.ReadAll(fp)

	foundFlag := false
	inSection := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "[") {
			end := strings.IndexByte(line, ']')
			if end < 0 {
				continue
			}
			inSection = line[1:end] == path
			continue
		}
		if !inSection || foundFlag {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		if strings.TrimSpace(line[:eq]) != key {
			continue
		}
		val := strings.TrimSpace(line[eq+1:])
		e.SetStr(&e.Script.GetVariableData(no).Str, val, -1)
		core.Logf("  $%d = %s", no, val)
		foundFlag = true
	}

	if !foundFlag {
		core.Logf("  The key is not found.")
	}

	return RetContinue
}

// GetmclickCommand 对应 ONScripter::getmclickCommand。
func (e *Engine) GetmclickCommand() int {
	e.GetmclickFlag = true

	return RetContinue
}

// Getmp3volCommand 对应 ONScripter::getmp3volCommand。
func (e *Engine) Getmp3volCommand() int {
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.MusicVolume, 0)

	return RetContinue
}

// GetmouseposCommand 对应 ONScripter::getmouseposCommand。
func (e *Engine) GetmouseposCommand() int {
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.CurrentButtonState.X*e.ScreenRatio2/e.ScreenRatio1, 0)

	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.CurrentButtonState.Y*e.ScreenRatio2/e.ScreenRatio1, 0)

	return RetContinue
}

// GetmouseoverCommand 对应 ONScripter::getmouseoverCommand。
func (e *Engine) GetmouseoverCommand() int {
	e.GetmouseoverFlag = true

	e.GetmouseoverLower = e.Script.ReadInt()
	e.GetmouseoverUpper = e.Script.ReadInt()

	return RetContinue
}

// GetlogCommand 对应 ONScripter::getlogCommand。
func (e *Engine) GetlogCommand() int {
	getlogtextFlag := e.Script.IsName("getlogtext")

	e.Script.ReadVariable(false)
	e.Script.PushVariable()

	pageNo := e.Script.ReadInt()

	page := e.CurrentPage
	for page != nil && page != e.StartPage && pageNo > 0 {
		pageNo--
		page = page.Previous
	}

	if pageNo > 0 || page == nil {
		e.SetStr(&e.Script.GetVariableData(e.Script.PushedVariable.VarNo).Str, "", -1)
	} else {
		buf := page.Text
		count := page.TextCount
		if count > len(buf) {
			count = len(buf)
		}
		if getlogtextFlag {
			// 去掉换行，只保留可显示的文字（UTF-8 时按完整字符拷贝）。
			out := make([]byte, 0, count)
			for i := 0; i < count; {
				ch := buf[i]
				if e.Script.ForceUTF8 {
					n := e.Script.CharLen(buf, i)
					if n < 1 {
						n = 1
					}
					if i+n > count {
						n = count - i
					}
					out = append(out, buf[i:i+n]...)
					i += n
				} else if ch > 0x80 && ch != 0xff && i+1 < count {
					out = append(out, buf[i], buf[i+1])
					i += 2
				} else if ch != 0x0a {
					out = append(out, ch)
					i++
				} else {
					i++
				}
			}
			buf = out
			count = len(out)
		}

		e.SetStr(&e.Script.GetVariableData(e.Script.PushedVariable.VarNo).Str, string(buf[:count]), count)
	}

	return RetContinue
}

// GetinsertCommand 对应 ONScripter::getinsertCommand。
func (e *Engine) GetinsertCommand() int {
	e.GetinsertFlag = true

	return RetContinue
}

// GetfunctionCommand 对应 ONScripter::getfunctionCommand。
func (e *Engine) GetfunctionCommand() int {
	e.GetfunctionFlag = true

	return RetContinue
}

// GetenterCommand 对应 ONScripter::getenterCommand。
func (e *Engine) GetenterCommand() int {
	if !e.ForceButtonShortcutFlag {
		e.GetenterFlag = true
	}

	return RetContinue
}

// Getcursorpos2Command 对应 ONScripter::getcursorpos2Command。
func (e *Engine) Getcursorpos2Command() int {
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.SentenceFont.OldXY[0], 0)

	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, e.SentenceFont.OldXY[1], 0)

	return RetContinue
}

// GetcursorposCommand 对应 ONScripter::getcursorposCommand。
func (e *Engine) GetcursorposCommand() int {
	fi := e.SentenceFont

	if fi.IsEndOfLine(0) {
		fi.NewLine()
		for i := 0; i < e.IndentOffset; i++ {
			fi.AdvanceCharInHankaku(2)
		}
	}

	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, fi.X(false), 0)

	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, fi.Y(false), 0)

	return RetContinue
}

// GetcursorCommand 对应 ONScripter::getcursorCommand。
func (e *Engine) GetcursorCommand() int {
	if !e.ForceButtonShortcutFlag {
		e.GetcursorFlag = true
	}

	return RetContinue
}

// GetcselstrCommand 对应 ONScripter::getcselstrCommand。
func (e *Engine) GetcselstrCommand() int {
	e.Script.ReadVariable(false)
	e.Script.PushVariable()

	cselNo := e.Script.ReadInt()

	counter := 0
	link := e.RootSelectLink.Next
	for link != nil {
		matched := cselNo == counter
		counter++
		if matched {
			break
		}
		link = link.Next
	}

	val := ""
	if link != nil {
		val = link.Text
	}
	e.SetStr(&e.Script.GetVariableData(e.Script.PushedVariable.VarNo).Str, val, -1)

	return RetContinue
}

// GetcselnumCommand 对应 ONScripter::getcselnumCommand。
func (e *Engine) GetcselnumCommand() int {
	count := 0
	for link := e.RootSelectLink.Next; link != nil; link = link.Next {
		count++
	}
	e.Script.ReadInt()
	e.Script.SetInt(&e.Script.CurrentVariable, count, 0)

	return RetContinue
}

// GameCommand 对应 ONScripter::gameCommand。
func (e *Engine) GameCommand() int {
	if e.CurrentMode != DefineMode {
		e.ErrorAndExit("game: not in the define section")
	}

	e.CurrentMode = NormalMode

	for i := 0; i < 4; i++ {
		if e.LookbackInfo[i].ImageSurface == nil {
			e.SetStr(&e.LookbackInfo[i].ImageName, cmdCDefaultLookbackNames[i], -1)
			e.ParseTaggedString(&e.LookbackInfo[i])
			e.SetupAnimationInfo(&e.LookbackInfo[i], nil)
		}
	}

	// 初始化文本页环形缓冲。
	e.PageList = make([]Page, e.MaxPageList)
	for i := 0; i < e.MaxPageList-1; i++ {
		e.PageList[i].Next = &e.PageList[i+1]
		e.PageList[i+1].Previous = &e.PageList[i]
	}
	e.PageList[0].Previous = &e.PageList[e.MaxPageList-1]
	e.PageList[e.MaxPageList-1].Next = &e.PageList[0]

	e.ResetCommand()

	e.LoadCursor(0, "", 0, 0, false)
	e.LoadCursor(1, "", 0, 0, false)

	if e.Lua != nil {
		e.Lua.LoadInitScript()
		if e.Lua.IsCallbackEnabled(LuaReset) && !e.Lua.CallFunction(true, "reset") {
			e.ErrorAndExit(e.Lua.ErrorStr)
		}
	}
	return RetContinue
}

// cmdCScalePos 对应 AnimationInfo::scalePosXY：只缩放位置坐标。
func cmdCScalePos(ai *Animation, screenRatio1, screenRatio2 int) {
	ai.Pos.X = ai.OrigPos.X * screenRatio1 / screenRatio2
	ai.Pos.Y = ai.OrigPos.Y * screenRatio1 / screenRatio2
}
