package runtime

// 本文件是 ONScripter_command.cpp 第 2710-3538 行的移植：
// flushoutCommand .. btndownCommand。

import (
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

// cmdDInsertButton 对应 ButtonLink::insert：插到链表头。
func cmdDInsertButton(list, button *ButtonLink) {
	button.Next = list.Next
	list.Next = button
}

// cmdDRemoveSprite 对应 ButtonLink::removeSprite：删掉指定精灵的按钮。
func cmdDRemoveSprite(list *ButtonLink, no int) {
	bl := list
	for bl.Next != nil {
		if bl.Next.SpriteNo == no && bl.Next.ButtonType == SpriteButton {
			bl.Next = bl.Next.Next
		} else {
			bl = bl.Next
		}
	}
}

// cmdDBlitFull 等价于 SDL_BlitSurface(src, NULL, dst, NULL)。
func cmdDBlitFull(dst, src *Surface) {
	if dst == nil || src == nil {
		return
	}
	dst.CopyFrom(src, Rect{W: src.W, H: src.H}, 0, 0)
}

// cmdDCStr 取 C 字符串（到 NUL 为止）。
func cmdDCStr(buf []byte) string {
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

// cmdDSetCStr 对应 sprintf(dst, "%s")，保留 NUL 终止。
func cmdDSetCStr(dst *[16]byte, s string) {
	for i := range dst {
		dst[i] = 0
	}
	copy(dst[:], s)
}

// cmdDStrncmp 对应 strncmp 的 C 字符串语义。
func cmdDStrncmp(a, b string, n int) int {
	for i := 0; i < n; i++ {
		var ca, cb byte
		if i < len(a) {
			ca = a[i]
		}
		if i < len(b) {
			cb = b[i]
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		if ca == 0 {
			return 0
		}
	}
	return 0
}

// cmdDAtoi 对应 atoi：跳过前导空白，解析可选符号和数字。
func cmdDAtoi(s string) int {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	sign := 1
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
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

// FlushoutCommand 对应 ONScripter::flushoutCommand：
// 30 个阶段淡出到白色。
func (e *Engine) FlushoutCommand() int {
	e.TmpEffect.Duration = e.Script.ReadInt()
	e.TmpEffect.Effect = MaxEffectNum + 3

	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)

	if e.SetEffect(&e.TmpEffect) {
		return RetContinue
	}

	e.SetStr(&e.BgInfo.FileName, "white", -1)
	e.CreateBackground()
	cmdDBlitFull(e.EffectDstSurface, e.BgInfo.ImageSurface)
	cmdDBlitFull(e.EffectTmpSurface, e.AccumulationSurface)
	for e.DoEffect(&e.TmpEffect, true) {
	}

	return RetContinue
}

// FileexistCommand 对应 ONScripter::fileexistCommand。
func (e *Engine) FileexistCommand() int {
	e.Script.ReadInt()
	e.Script.PushVariable()
	buf := string(e.Script.ReadStr())

	length := int64(0)
	if e.Script.Reader != nil {
		length = e.Script.Reader.FileLength(buf)
	}
	val := 0
	if length > 0 {
		val = 1
	}
	e.Script.SetInt(&e.Script.PushedVariable, val, 0)

	return RetContinue
}

// Exec_dllCommand 对应 ONScripter::exec_dllCommand：
// 只支持 fileutil.dll 的 mkdir，其余参数从 dll.txt 里查表。
func (e *Engine) Exec_dllCommand() int {
	buf := string(e.Script.ReadStr())
	c := strings.IndexByte(buf, '/')
	dllName := buf
	if c >= 0 {
		dllName = buf[:c]
	} else {
		c = len(buf)
	}

	if dllName == "fileutil.dll" {
		if strings.HasPrefix(buf[c:], "/mkdir") {
			c += 7
			if c > len(buf) {
				c = len(buf)
			}
			dir := filepath.Join(e.ArchivePath, buf[c:])
			_ = os.Mkdir(dir, 0o755)
		}
		return RetContinue
	}

	data, err := os.ReadFile(e.DllFile)
	if err != nil {
		core.Logf("Cannot open file [%s] while reading %s", e.DllFile, dllName)
		return RetContinue
	}

	lines := strings.Split(string(data), "\n")
	foundFlag := false
	for i := 0; i < len(lines) && !foundFlag; i++ {
		line := strings.TrimSuffix(lines[i], "\r")
		if len(line) == 0 || line[0] != '[' {
			continue
		}
		cc := 0
		for cc < len(line) && line[cc] != ']' {
			cc++
		}
		n := len(dllName)
		if cc-1 > n {
			n = cc - 1
		}
		if cmdDStrncmp(line[1:], dllName, n) != 0 {
			continue
		}
		foundFlag = true
		for i++; i < len(lines); i++ {
			l2 := strings.TrimSuffix(lines[i], "\r")
			cc = 0
			for cc < len(l2) && (l2[cc] == ' ' || l2[cc] == '\t') {
				cc++
			}
			if strings.HasPrefix(l2[cc:], "str") {
				cc += 3
				for cc < len(l2) && (l2[cc] == ' ' || l2[cc] == '\t') {
					cc++
				}
				if cc >= len(l2) || l2[cc] != '=' {
					continue
				}
				cc++
				for cc < len(l2) && l2[cc] != '"' {
					cc++
				}
				if cc >= len(l2) {
					continue
				}
				cc++
				c2 := cc
				for c2 < len(l2) && l2[c2] != '"' {
					c2++
				}
				e.SetStr(&e.GetretStr, l2[cc:c2], -1)
				core.Logf("  getret_str = %s", e.GetretStr)
			} else if strings.HasPrefix(l2[cc:], "ret") {
				cc += 3
				for cc < len(l2) && (l2[cc] == ' ' || l2[cc] == '\t') {
					cc++
				}
				if cc >= len(l2) || l2[cc] != '=' {
					continue
				}
				cc++
				for cc < len(l2) && (l2[cc] == ' ' || l2[cc] == '\t') {
					cc++
				}
				e.GetretInt = cmdDAtoi(l2[cc:])
				core.Logf("  getret_int = %d", e.GetretInt)
			} else if cc < len(l2) && l2[cc] == '[' {
				break
			}
		}
	}

	if !foundFlag {
		core.Logf("  The DLL is not found in %s.", e.DllFile)
	}

	return RetContinue
}

// ExbtnCommand 对应 ONScripter::exbtnCommand。
func (e *Engine) ExbtnCommand() int {
	spriteNo := -1
	no := 0
	var bl *ButtonLink

	if e.Script.IsName("exbtn_d") || e.Script.IsName("bdef") {
		bl = &e.ExbtnDButtonLink
		for i := 0; i < 3; i++ {
			bl.ExbtnCtl[i] = ""
		}
	} else {
		cellcheckFlag := e.Script.IsName("cellcheckexbtn")
		spriteNo = e.Script.ReadInt()
		no = e.Script.ReadInt()

		if no < 1 || spriteNo < 0 || spriteNo >= MaxSpriteNum ||
			e.SpriteInfo[spriteNo].ImageSurface == nil ||
			(cellcheckFlag && e.SpriteInfo[spriteNo].NumOfCells < 2) ||
			(!cellcheckFlag && e.SpriteInfo[spriteNo].NumOfCells == 0) {
			e.Script.ReadStr()
			return RetContinue
		}

		bl = &ButtonLink{}
		cmdDInsertButton(&e.RootButtonLink, bl)
		e.IsExbtnEnabled = true
	}

	buf := string(e.Script.ReadStr())

	bl.ButtonType = SpriteButton
	bl.SpriteNo = spriteNo
	bl.No = no
	e.SetStr(&bl.ExbtnCtl[1], buf, -1)

	if spriteNo >= 0 &&
		(e.SpriteInfo[spriteNo].ImageSurface != nil ||
			e.SpriteInfo[spriteNo].TransMode == TransString) {
		bl.ImageRect = e.SpriteInfo[spriteNo].Pos
		bl.SelectRect = bl.ImageRect
	}

	return RetContinue
}

// ErasetextwindowCommand 对应 ONScripter::erasetextwindowCommand。
func (e *Engine) ErasetextwindowCommand() int {
	e.EraseTextWindowMode = e.Script.ReadInt()
	return RetContinue
}

// EndCommand 对应 ONScripter::endCommand。
func (e *Engine) EndCommand() int {
	e.Quit()
	e.StopSMPEG()
	// 原版这里 exit(0)；移植后让 VM 自然结束。
	return RetContinue
}

// DwavestopCommand 对应 ONScripter::dwavestopCommand。
func (e *Engine) DwavestopCommand() int {
	ch := e.Script.ReadInt()
	if ch < 0 {
		ch = 0
	} else if ch >= OnsMixChannels {
		ch = OnsMixChannels - 1
	}

	if e.WaveChannels[ch] != "" {
		// Mix_Pause + Mix_FreeChunk：停掉并释放该通道。
		if ch == 0 {
			e.sndStop(sndKindStopVoice, ch)
		} else {
			e.sndStop(sndKindStopSE, ch)
		}
		e.WaveChannels[ch] = ""
		e.WaveChannelLoop[ch] = false
	}

	return RetContinue
}

// DwaveCommand 对应 ONScripter::dwaveCommand。
func (e *Engine) DwaveCommand() int {
	playMode := WavePlay
	loopFlag := false

	if e.Script.IsName("dwaveloop") {
		loopFlag = true
	} else if e.Script.IsName("dwaveload") {
		playMode = WavePreload
	} else if e.Script.IsName("dwaveplayloop") {
		playMode = WavePlayLoaded
		loopFlag = true
	} else if e.Script.IsName("dwaveplay") {
		playMode = WavePlayLoaded
	}

	ch := e.Script.ReadInt()
	if ch < 0 {
		ch = 0
	} else if ch >= OnsMixChannels {
		ch = OnsMixChannels - 1
	}

	if playMode == WavePlayLoaded {
		// Mix_PlayChannel：重放已载入的 chunk。
		e.PlaySound(e.WaveChannels[ch], SoundChunk, loopFlag, ch)
	} else {
		buf := string(e.Script.ReadStr())
		format := SoundChunk
		if playMode == WavePreload {
			format |= SoundPreload
		}
		e.PlaySound(buf, format, loopFlag, ch)
	}

	return RetContinue
}

// DvCommand 对应 ONScripter::dvCommand：播放 voice 目录下的语音。
func (e *Engine) DvCommand() int {
	buf := e.Script.GetStringBuffer()
	name := ""
	if len(buf) > 2 {
		name = string(buf[2:])
	}
	// RELATIVEPATH 为空、DELIMITER 为 '/'（Android/Linux）。
	e.PlaySound("voice/"+name+".wav", SoundChunk, false, 0)

	return RetContinue
}

// DrawtextCommand 对应 ONScripter::drawtextCommand。
func (e *Engine) DrawtextCommand() int {
	clip := Rect{X: 0, Y: 0, W: e.AccumulationSurface.W, H: e.AccumulationSurface.H}
	e.TextInfo.BlendOnSurface(e.AccumulationSurface, 0, 0, clip, 255)
	return RetContinue
}

// Drawsp3Command 对应 ONScripter::drawsp3Command。
func (e *Engine) Drawsp3Command() int {
	spriteNo := e.Script.ReadInt()
	cellNo := e.Script.ReadInt()
	alpha := e.Script.ReadInt()
	x := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	y := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2

	ai := &e.SpriteInfo[spriteNo]
	oldCellNo := ai.CurrentCell
	ai.SetCell(cellNo)

	ai.Mat[0][0] = e.Script.ReadInt()
	ai.Mat[0][1] = e.Script.ReadInt()
	ai.Mat[1][0] = e.Script.ReadInt()
	ai.Mat[1][1] = e.Script.ReadInt()

	denom := (ai.Mat[0][0]*ai.Mat[1][1] - ai.Mat[0][1]*ai.Mat[1][0]) / 1000
	if denom != 0 {
		ai.InvMat[0][0] = ai.Mat[1][1] * 1000 / denom
		ai.InvMat[0][1] = -ai.Mat[0][1] * 1000 / denom
		ai.InvMat[1][0] = -ai.Mat[1][0] * 1000 / denom
		ai.InvMat[1][1] = ai.Mat[0][0] * 1000 / denom
	}

	ai.BlendOnSurface2(e.AccumulationSurface, x, y, e.ScreenRect, alpha)
	ai.SetCell(oldCellNo)

	return RetContinue
}

// Drawsp2Command 对应 ONScripter::drawsp2Command。
func (e *Engine) Drawsp2Command() int {
	spriteNo := e.Script.ReadInt()
	cellNo := e.Script.ReadInt()
	alpha := e.Script.ReadInt()

	ai := &e.SpriteInfo[spriteNo]
	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	ai.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
	ai.ScaleX = e.Script.ReadInt()
	ai.ScaleY = e.Script.ReadInt()
	ai.Rot = e.Script.ReadInt()
	ai.CalcAffineMatrix()
	ai.SetCell(cellNo)

	ai.BlendOnSurface2(e.AccumulationSurface, ai.Pos.X, ai.Pos.Y, e.ScreenRect, alpha)

	return RetContinue
}

// DrawspCommand 对应 ONScripter::drawspCommand。
func (e *Engine) DrawspCommand() int {
	spriteNo := e.Script.ReadInt()
	cellNo := e.Script.ReadInt()
	alpha := e.Script.ReadInt()
	x := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	y := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2

	ai := &e.SpriteInfo[spriteNo]
	oldCellNo := ai.CurrentCell
	ai.SetCell(cellNo)
	clip := Rect{X: 0, Y: 0, W: e.AccumulationSurface.W, H: e.AccumulationSurface.H}
	ai.BlendOnSurface(e.AccumulationSurface, x, y, clip, alpha)
	ai.SetCell(oldCellNo)

	return RetContinue
}

// DrawfillCommand 对应 ONScripter::drawfillCommand。
func (e *Engine) DrawfillCommand() int {
	r := e.Script.ReadInt()
	g := e.Script.ReadInt()
	b := e.Script.ReadInt()

	e.AccumulationSurface.FillRect(
		Rect{W: e.AccumulationSurface.W, H: e.AccumulationSurface.H},
		ARGB(uint8(r), uint8(g), uint8(b), 0xff))

	return RetContinue
}

// DrawclearCommand 对应 ONScripter::drawclearCommand。
func (e *Engine) DrawclearCommand() int {
	e.AccumulationSurface.FillRect(
		Rect{W: e.AccumulationSurface.W, H: e.AccumulationSurface.H},
		ARGB(0, 0, 0, 0xff))
	return RetContinue
}

// DrawbgCommand 对应 ONScripter::drawbgCommand。
func (e *Engine) DrawbgCommand() int {
	clip := Rect{X: 0, Y: 0, W: e.AccumulationSurface.W, H: e.AccumulationSurface.H}
	e.BgInfo.BlendOnSurface(e.AccumulationSurface, e.BgInfo.Pos.X, e.BgInfo.Pos.Y, clip, 255)
	return RetContinue
}

// Drawbg2Command 对应 ONScripter::drawbg2Command。
func (e *Engine) Drawbg2Command() int {
	bi := e.BgInfo
	bi.OrigPos.X = e.Script.ReadInt()
	bi.OrigPos.Y = e.Script.ReadInt()
	bi.ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
	bi.ScaleX = e.Script.ReadInt()
	bi.ScaleY = e.Script.ReadInt()
	bi.Rot = e.Script.ReadInt()
	bi.CalcAffineMatrix()

	bi.BlendOnSurface2(e.AccumulationSurface, bi.Pos.X, bi.Pos.Y, e.ScreenRect, 255)

	return RetContinue
}

// DrawCommand 对应 ONScripter::drawCommand。
func (e *Engine) DrawCommand() int {
	e.FlushDirect(e.ScreenRect, RefreshNoneMode)
	e.DirtyRect.Clear()
	return RetContinue
}

// DeletescreenshotCommand 对应 ONScripter::deletescreenshotCommand。
func (e *Engine) DeletescreenshotCommand() int {
	if e.ScreenshotSurface != nil {
		e.ScreenshotSurface = nil
	}
	return RetContinue
}

// DelayCommand 对应 ONScripter::delayCommand。
func (e *Engine) DelayCommand() int {
	val := e.Script.ReadInt()

	if e.SkipMode&SkipNormal != 0 || e.CtrlPressedStatus != 0 {
		return RetContinue
	}

	e.EventMode = WaitTimerMode | WaitInputMode
	e.WaitEvent(val)

	return RetContinue
}

// DefineresetCommand 对应 ONScripter::defineresetCommand。
func (e *Engine) DefineresetCommand() int {
	e.SaveGlovalData()

	e.Script.Reset()
	e.Parser.Reset()
	e.Reset()

	e.SetCurrentLabel("define")

	if e.LoadFileIOBuf("gloval.sav") > 0 {
		e.ReadVariables(e.Script.GlobalVariableBorder, e.Script.VariableRange)
	}

	// 命令注册发生在 define 重置；system.lua 要在 game 命令中读取，
	// 这样 define 段用 nsa/arc 挂载的资源已可用。
	if e.Lua != nil && e.Lua.OwnsState && e.Lua.L != nil {
		e.Lua.L.Close()
	}
	e.Lua = &LuaHandler{Engine: e}
	if err := e.Lua.Init(&e.Script); err != nil {
		core.Logf("onscripter: lua init failed: %v", err)
	}

	e.CurrentMode = DefineMode

	return RetContinue
}

// CspCommand 对应 ONScripter::cspCommand：清除精灵。
func (e *Engine) CspCommand() int {
	e.LeaveTextDisplayMode(false)

	csp2Flag := false
	if e.Script.IsName("csp2") {
		csp2Flag = true
	}

	no := e.Script.ReadInt()
	var si []Animation
	num := 0
	if csp2Flag {
		num = MaxSprite2Num
		si = e.Sprite2Info
	} else {
		num = MaxSpriteNum
		si = e.SpriteInfo
	}

	if no == -1 {
		for i := 0; i < num && i < len(si); i++ {
			if si[i].Visible {
				if csp2Flag {
					e.DirtyRect.Add(si[i].BoundingRect)
				} else {
					e.DirtyRect.Add(si[i].Pos)
				}
			}
			if si[i].ImageName != "" {
				si[i].OrigPos.X = -1000
				si[i].OrigPos.Y = -1000
				si[i].ScalePosXY(e.ScreenRatio1, e.ScreenRatio2)
			}
			if !csp2Flag {
				cmdDRemoveSprite(&e.RootButtonLink, i)
			}
			si[i].Remove()
		}
	} else if no >= 0 && no < MaxSpriteNum && no < len(si) {
		if si[no].Visible {
			if csp2Flag {
				e.DirtyRect.Add(si[no].BoundingRect)
			} else {
				e.DirtyRect.Add(si[no].Pos)
			}
		}
		if !csp2Flag {
			cmdDRemoveSprite(&e.RootButtonLink, no)
		}
		si[no].Remove()
	}

	return RetContinue
}

// CselgotoCommand 对应 ONScripter::cselgotoCommand。
func (e *Engine) CselgotoCommand() int {
	cselNo := e.Script.ReadInt()

	counter := 0
	link := e.RootSelectLink.Next
	for link != nil {
		if cselNo == counter {
			counter++
			break
		}
		counter++
		link = link.Next
	}
	if link == nil {
		e.ErrorAndExit("cselgoto: no select link")
	}

	e.SetCurrentLabel(link.Label)
	e.DeleteSelectLink()
	e.NewPage()

	return RetContinue
}

// CselbtnCommand 对应 ONScripter::cselbtnCommand。
func (e *Engine) CselbtnCommand() int {
	cselNo := e.Script.ReadInt()
	buttonNo := e.Script.ReadInt()

	cselInfo := e.SentenceFont
	cselInfo.RubyOnFlag = false
	cselInfo.TopXY[0] = e.Script.ReadInt()
	cselInfo.TopXY[1] = e.Script.ReadInt()

	counter := 0
	link := e.RootSelectLink.Next
	for link != nil {
		if cselNo == counter {
			counter++
			break
		}
		counter++
		link = link.Next
	}
	if link == nil || link.Text == "" {
		return RetContinue
	}

	cselInfo.SetLineArea(len(link.Text)/2 + 1)
	cselInfo.Clear()
	button := e.GetSelectableSentence(link.Text, &cselInfo, true, false)
	cmdDInsertButton(&e.RootButtonLink, button)
	button.No = buttonNo
	button.SpriteNo = cselNo

	// 原版把 ttf_font 拷回 sentence_font；Go 侧字形由宿主渲染，无需复制。

	return RetContinue
}

// ClickCommand 对应 ONScripter::clickCommand。
func (e *Engine) ClickCommand() int {
	lrclickFlag := false
	if e.Script.IsName("lrclick") {
		lrclickFlag = true
	}

	e.SkipMode &^= SkipNormal

	e.EventMode = WaitTimerMode | WaitInputMode
	if lrclickFlag {
		e.EventMode |= WaitRclickMode
	}
	e.WaitEvent(-1)

	if lrclickFlag {
		if e.CurrentButtonState.Button == -1 {
			e.GetretInt = 0
		} else {
			e.GetretInt = 1
		}
	}

	return RetContinue
}

// ClCommand 对应 ONScripter::clCommand：清除立绘。
func (e *Engine) ClCommand() int {
	e.LeaveTextDisplayMode(false)

	loc := byte(0)
	if b := e.Script.ReadLabel(); len(b) > 0 {
		loc = b[0]
	}

	if loc == 'l' || loc == 'a' {
		e.DirtyRect.Add(e.TachiInfo[0].Pos)
		e.TachiInfo[0].Remove()
	}
	if loc == 'c' || loc == 'a' {
		e.DirtyRect.Add(e.TachiInfo[1].Pos)
		e.TachiInfo[1].Remove()
	}
	if loc == 'r' || loc == 'a' {
		e.DirtyRect.Add(e.TachiInfo[2].Pos)
		e.TachiInfo[2].Remove()
	}

	el := e.ParseEffect(true)
	if e.SetEffect(el) {
		return RetContinue
	}
	for e.DoEffect(el, true) {
	}

	return RetContinue
}

// ChvolCommand 对应 ONScripter::chvolCommand：调整通道音量。
func (e *Engine) ChvolCommand() int {
	ch := e.Script.ReadInt()
	if ch < 0 {
		ch = 0
	} else if ch >= OnsMixChannels {
		ch = OnsMixChannels - 1
	}

	vol := e.Script.ReadInt()
	if e.WaveChannels[ch] != "" {
		// Mix_Volume(ch, vol * MIX_MAX_VOLUME / 100)；宿主音量是百分比。
		e.sndAppendVolume(vol, ch)
	}

	return RetContinue
}

// CheckpageCommand 对应 ONScripter::checkpageCommand。
func (e *Engine) CheckpageCommand() int {
	e.Script.ReadVariable(false)
	e.Script.PushVariable()

	if e.Script.PushedVariable.Type != VarInt &&
		e.Script.PushedVariable.Type != VarArray {
		e.ErrorAndExit("checkpage: no integer variable.")
	}

	pageNo := e.Script.ReadInt()

	page := e.CurrentPage
	for page != nil && page != e.StartPage && pageNo > 0 {
		pageNo--
		page = page.Previous
	}

	if pageNo > 0 {
		e.Script.SetInt(&e.Script.PushedVariable, 0, 0)
	} else {
		e.Script.SetInt(&e.Script.PushedVariable, 1, 0)
	}

	return RetContinue
}

// CheckkeyCommand 对应 ONScripter::checkkeyCommand。
func (e *Engine) CheckkeyCommand() int {
	e.Script.ReadVariable(false)
	e.Script.PushVariable()
	str := e.Script.ReadStr()

	if cmdDCStr(e.CurrentButtonState.Str[:]) == cmdDCStr(str) {
		e.Script.SetInt(&e.Script.PushedVariable, 1, 0)
	} else {
		e.Script.SetInt(&e.Script.PushedVariable, 0, 0)
	}

	return RetContinue
}

// CellCommand 对应 ONScripter::cellCommand。
func (e *Engine) CellCommand() int {
	spriteNo := e.Script.ReadInt()
	no := e.Script.ReadInt()

	e.SpriteInfo[spriteNo].SetCell(no)
	e.DirtyRect.Add(e.SpriteInfo[spriteNo].Pos)

	return RetContinue
}

// CaptionCommand 对应 ONScripter::captionCommand。
func (e *Engine) CaptionCommand() int {
	buf := string(e.Script.ReadStr())
	buf2 := e.Script.DecodeTextString(buf)

	e.SetStr(&e.WmTitleString, buf2, -1)
	e.SetStr(&e.WmIconString, buf2, -1)
	// 宿主没有窗口标题栏，省略原版的 setCaption。

	return RetContinue
}

// BtnwaitCommand 对应 ONScripter::btnwaitCommand。
func (e *Engine) BtnwaitCommand() int {
	delFlag := false
	textbtnFlag := false
	bexecIntFlag := false
	e.BexecFlag = false

	if e.Script.IsName("btnwait2") {
		e.LeaveTextDisplayMode(false)
	} else if e.Script.IsName("btnwait") {
		delFlag = true
		e.LeaveTextDisplayMode(false)
	} else if e.Script.IsName("textbtnwait") {
		textbtnFlag = true
	} else if e.Script.IsName("bexec") {
		e.BexecFlag = true
	}

	if e.BexecFlag {
		e.Script.ReadStr()
		e.Script.PushVariable()
		if e.Script.GetEndStatus()&EndComma != 0 {
			bexecIntFlag = true
			e.Script.ReadInt()
		}
		e.GetpageupFlag = true
		e.GetpagedownFlag = true
		e.GetmclickFlag = true
		e.GetfunctionFlag = true
	} else {
		e.Script.ReadInt()
	}

	bl := e.RootButtonLink.Next
	for bl != nil {
		bl.ShowFlag = 0
		if bl.ButtonType == SpriteButton {
			if bl.ExbtnCtl[0] != "" {
				checkSrcRect := bl.ImageRect
				checkDstRect := Rect{}
				e.DecodeExbtnControl(bl.ExbtnCtl[0], &checkSrcRect, &checkDstRect)
			} else {
				e.SpriteInfo[bl.SpriteNo].Visible = true
				e.SpriteInfo[bl.SpriteNo].SetCell(0)
			}
		} else if bl.ButtonType == TmpSpriteButton {
			bl.ShowFlag = 1
			e.SpriteInfo[bl.SpriteNo].Visible = true
			e.SpriteInfo[bl.SpriteNo].SetCell(0)
		} else if bl.Anim[1] != nil {
			bl.ShowFlag = 2
		}
		e.DirtyRect.Add(bl.ImageRect)
		bl = bl.Next
	}

	if e.IsExbtnEnabled && e.ExbtnDButtonLink.ExbtnCtl[1] != "" {
		checkSrcRect := e.ScreenRect
		if e.IsExbtnEnabled {
			e.DecodeExbtnControl(e.ExbtnDButtonLink.ExbtnCtl[1], &checkSrcRect, nil)
		}
	}

	if (textbtnFlag || e.BexecFlag) &&
		(e.SkipMode&SkipNormal != 0 ||
			(e.SkipMode&SkipToEop != 0 && (e.TextgosubClickstrState&0x03) == ClickWait) ||
			e.CtrlPressedStatus != 0) {
		e.WaitEventSub(0) // 检查 keyup 事件
		e.CurrentButtonState.Button = 0
		if e.BexecFlag {
			e.CurrentButtonState.Button = -1
		}
		if e.SkipMode&SkipNormal != 0 ||
			(e.SkipMode&SkipToEop != 0 && (e.TextgosubClickstrState&0x03) == ClickWait) {
			cmdDSetCStr(&e.CurrentButtonState.Str, "SKIP")
		} else {
			cmdDSetCStr(&e.CurrentButtonState.Str, "CTRL")
		}
	} else {
		e.ShortcutMouseLine = 0
		e.SkipMode &^= SkipNormal

		e.Flush(e.RefreshMode(), nil, true, false)

		e.EventMode = WaitButtonMode
		e.RefreshMouseOverButton()

		t := -1
		if e.BtntimeValue >= 0 {
			if e.Btntime2Flag {
				e.EventMode |= WaitVoiceMode
			}
			t = e.BtntimeValue
		}
		e.InternalButtonTimer = e.Now()

		if textbtnFlag {
			e.EventMode |= WaitInputMode
			if e.BtntimeValue == -1 {
				if e.AutomodeFlag {
					e.EventMode |= WaitVoiceMode
					if e.AutomodeTime < 0 {
						autoT := int(-e.AutomodeTime) * e.NumCharsInSentence
						if t == -1 || t > autoT {
							t = autoT
						}
					} else {
						if t == -1 || t > int(e.AutomodeTime) {
							t = int(e.AutomodeTime)
						}
					}
				} else if e.AutoclickTime > 0 &&
					(t == -1 || t > int(e.AutoclickTime)) {
					t = int(e.AutoclickTime)
				}
			}
		}

		e.EventMode |= WaitTimerMode
		e.WaitEvent(t)
		e.SkipMode &^= SkipToEol
	}

	e.BtnwaitTime = e.Now() - e.InternalButtonTimer
	e.NumCharsInSentence = 0

	if e.BexecFlag {
		vd := e.Script.GetVariableData(e.Script.PushedVariable.VarNo)
		e.SetStr(&vd.Str, cmdDCStr(e.CurrentButtonState.Str[:]), -1)
		if bexecIntFlag {
			if e.CurrentButtonState.Button >= 0 {
				e.Script.SetInt(&e.Script.CurrentVariable, e.CurrentButtonState.Button, 0)
			} else {
				e.Script.SetInt(&e.Script.CurrentVariable, -1, 0)
			}
		}
	} else {
		e.Script.SetInt(&e.Script.CurrentVariable, e.CurrentButtonState.Button, 0)
	}

	if e.CurrentButtonState.Button >= 1 && delFlag {
		e.DeleteButtonLink()
	}

	e.EventMode = IdleEventMode
	e.DisableGetButtonFlag()

	bl = e.RootButtonLink.Next
	for bl != nil {
		bl.ShowFlag = 0
		bl = bl.Next
	}

	return RetContinue
}

// BtntimeCommand 对应 ONScripter::btntimeCommand。
func (e *Engine) BtntimeCommand() int {
	btimeFlag := false
	if e.Script.IsName("btime") {
		btimeFlag = true
		e.Btntime2Flag = false
	} else if e.Script.IsName("btntime2") {
		e.Btntime2Flag = true
	} else {
		e.Btntime2Flag = false
	}

	e.BtntimeValue = e.Script.ReadInt()

	if btimeFlag && e.Script.GetEndStatus()&EndComma != 0 {
		if e.Script.ReadInt() == 1 {
			e.Btntime2Flag = true
		}
	}

	return RetContinue
}

// BtndownCommand 对应 ONScripter::btndownCommand。
func (e *Engine) BtndownCommand() int {
	e.BtndownFlag = e.Script.ReadInt() == 1
	return RetContinue
}
