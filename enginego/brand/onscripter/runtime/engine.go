package runtime

import (
	"path/filepath"
	"time"

	"kizuna/enginego/core"
)

// 本文件是 ONScripter.cpp 的移植：引擎状态、画面/文字层管理、
// 主执行循环与命令分派。

// NewEngine 对应 ONScripter::ONScripter。
func NewEngine() *Engine {
	e := &Engine{}
	e.Owner = e
	e.Script.CodingOverride = -1
	e.IsScriptRead = false
	e.CdromDriveNumber = 0
	e.CdaudioFlag = false
	e.DefaultFont = ""
	e.RegistryFile = "registry.txt"
	e.DllFile = "dll.txt"
	e.GetretStr = ""
	e.EnableWheeldownAdvanceFlag = false
	e.DisableRescaleFlag = false
	e.EditFlag = false
	e.KeyExeFile = ""
	e.FullscreenMode = false
	e.StretchMode = false
	e.WindowMode = false
	// C++ 的 AnimationInfo 构造函数会 reset 每个实例；Go 的零值不会，
	// 所以显式初始化，保证 TransMode/Direction/Mat 等默认值与之一致。
	e.SpriteInfo = make([]Animation, MaxSpriteNum)
	e.Sprite2Info = make([]Animation, MaxSprite2Num)
	e.TextureInfo = make([]Animation, MaxTextureNum)
	for i := range e.SpriteInfo {
		e.SpriteInfo[i].Reset()
	}
	for i := range e.Sprite2Info {
		e.Sprite2Info[i].Reset()
		e.Sprite2Info[i].AffineFlag = true
	}
	for i := range e.TextureInfo {
		e.TextureInfo[i].Reset()
	}
	e.BtndefInfo.Reset()
	e.BgInfo.Reset()
	for i := range e.CursorInfo {
		e.CursorInfo[i].Reset()
	}
	for i := range e.TachiInfo {
		e.TachiInfo[i].Reset()
	}
	for i := range e.LookbackInfo {
		e.LookbackInfo[i].Reset()
	}
	e.DialogInfo.Reset()
	e.TextInfo.Reset()
	e.SentenceFontInfo.Reset()
	// FontInfo 的构造函数设置了颜色，reset() 不会重置它们。
	e.SentenceFont = NewFont()
	e.MenuFont = NewFont()
	e.RubyFont = NewFont()
	e.DialogFont = NewFont()
	e.CurrentFont = &e.SentenceFont
	e.Vsync = true
	e.Video = true
	e.InitBridge()
	return e
}

// Reset 对应 ONScripter::reset。
func (e *Engine) Reset() {
	e.AutomodeFlag = false
	e.AutomodeTime = 1000
	e.AutoclickTime = 0
	e.Btntime2Flag = false
	e.BtntimeValue = -1
	e.BtnwaitTime = 0
	e.TransbtnFlag = false
	e.DisableGetButtonFlag()
	e.SystemMenuEnterFlag = false
	e.SystemMenuMode = SystemNull
	e.ShiftPressedStatus = 0
	e.CtrlPressedStatus = 0
	e.DisplayMode = DisplayModeNormal
	e.EventMode = IdleEventMode
	e.AllSpriteHideFlag = false
	e.AllSprite2HideFlag = false
	e.BreakupCells = nil
	e.BreakupMask = nil
	e.BreakupCellforms = nil
	if len(e.ResizeBuffer) != 16 {
		e.ResizeBuffer = make([]byte, 16)
	}
	e.CurrentOverButton = -1
	e.ShiftOverButton = -1
	e.CurrentButtonLink = nil
	e.NumFingers = 0
	e.VariableEditMode = NotEditMode
	e.NewLineSkipFlag = false
	e.TextOnFlag = true
	e.DrawCursorFlag = false
	e.GetretStr = ""
	e.GetretInt = 0
	e.WavePlayLoopFlag = false
	e.MidiPlayLoopFlag = false
	e.MusicPlayLoopFlag = false
	e.MusicLoopbackOffset = 0
	e.CdPlayLoopFlag = false
	e.Mp3saveFlag = false
	e.Mp3fadeStart = 0
	e.Mp3fadeoutDuration = 0
	e.Mp3fadeinDuration = 0
	e.Mp3fadeoutDurationInternal = 0
	e.Mp3fadeinDurationInternal = 0
	e.CurrentCdTrack = -1
	e.ResetSub()
}

// ResetSub 对应 ONScripter::resetSub。
func (e *Engine) ResetSub() {
	for i := 0; i < e.Script.GlobalVariableBorder; i++ {
		e.Script.GetVariableData(i).Reset(false)
	}
	for i := 0; i < 3; i++ {
		e.HumanOrder[i] = 2 - i // "rcl"
	}
	e.RefreshShadowTextMode = RefreshNormalMode | RefreshShadowMode | RefreshTextMode
	e.EraseTextWindowMode = 1
	e.SkipMode = SkipNone
	e.MonocroFlag = false
	e.MonocroColor = [3]uint8{}
	e.NegaMode = 0
	e.ClickstrState = ClickNone
	e.TrapMode = TrapNone
	e.TrapDist = ""
	e.SaveonFlag = true
	e.InternalSaveonFlag = true
	e.IsKinsoku = true
	e.IndentOffset = 0
	e.LineEnterStatus = 0
	e.PageEnterStatus = 0
	e.InTextbtnFlag = false
	e.ResetSentenceFont()
	e.DeleteNestInfo()
	e.DeleteButtonLink()
	e.DeleteSelectLink()
	e.StopCommand()
	e.LoopbgmstopCommand()
	e.StopAllDWAVE()
	e.LoopBgmName[1] = ""
	e.StopSMPEG()
	e.BtndefInfo.Reset()
	e.BgInfo.Reset()
	e.BgInfo.FileName = "black"
	e.CreateBackground()
	for i := 0; i < 3; i++ {
		e.TachiInfo[i].Reset()
	}
	for i := 0; i < MaxSpriteNum; i++ {
		e.SpriteInfo[i].Reset()
	}
	for i := 0; i < MaxSprite2Num; i++ {
		e.Sprite2Info[i].Reset()
	}
	for i := 0; i < MaxTextureNum; i++ {
		e.TextureInfo[i].Reset()
	}
	e.SmpegInfo = nil
	e.BarclearCommand()
	e.PrnumclearCommand()
	for i := 0; i < 2; i++ {
		e.CursorInfo[i].Reset()
	}
	e.ShowDialogFlag = false
	for i := 0; i < 4; i++ {
		e.LookbackInfo[i].Reset()
	}
	e.SentenceFontInfo.Reset()
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)
}

// ResetSentenceFont 对应 ONScripter::resetSentenceFont。
func (e *Engine) ResetSentenceFont() {
	e.SentenceFont.Reset()
	e.SentenceFont.FontSizeXY = [2]int{DefaultFontSize, DefaultFontSize}
	e.SentenceFont.TopXY = [2]int{21, 16}
	e.SentenceFont.NumXY = [2]int{23, 16}
	e.SentenceFont.PitchXY = [2]int{e.SentenceFont.FontSizeXY[0], 2 + e.SentenceFont.FontSizeXY[1]}
	e.SentenceFont.WaitTime = 20
	e.SentenceFont.WindowColor = [3]uint8{0x99, 0x99, 0x99}
	e.SentenceFontInfo.OrigPos = Rect{X: 0, Y: 0, W: e.Script.ScreenWidth + 1, H: e.Script.ScreenHeight + 1}
	e.SentenceFontInfo.Pos.X = e.SentenceFontInfo.OrigPos.X * e.ScreenRatio1 / e.ScreenRatio2
	e.SentenceFontInfo.Pos.Y = e.SentenceFontInfo.OrigPos.Y * e.ScreenRatio1 / e.ScreenRatio2
	e.SentenceFontInfo.Pos.W = e.SentenceFontInfo.OrigPos.W * e.ScreenRatio1 / e.ScreenRatio2
	e.SentenceFontInfo.Pos.H = e.SentenceFontInfo.OrigPos.H * e.ScreenRatio1 / e.ScreenRatio2
	e.SentenceFont.OldXY[0] = e.SentenceFont.X(false)
	e.SentenceFont.OldXY[1] = e.SentenceFont.Y(false)
}

// OpenScript 对应 ONScripter::openScript。
func (e *Engine) OpenScript() int {
	if e.IsScriptRead {
		return 0
	}
	if e.KeyExeFile != "" {
		e.CreateKeyTable(e.KeyExeFile)
		e.Script.SetKeyTable(e.KeyTable[:])
	}
	result := e.Parser.OpenScript()
	e.IsScriptRead = result == 0
	return result
}

// Now 返回引擎时钟（毫秒）。宿主 tick 推进它，动画与超时都按它计算。
func (e *Engine) Now() int {
	return int(e.Bridge.NowMS)
}

// RealNow 返回系统时钟，仅用于与真实时间相关的命令（date/time/存档时间）。
func RealNow() int {
	return int(time.Now().UnixMilli())
}

// SetupDisplay 是 initSDL 的移植：不需要窗口与渲染器，
// 只把画面尺寸、比例和脏区初始化好。
func (e *Engine) SetupDisplay() {
	e.ScreenBpp = 32
	e.ScreenRatio1 = 1
	e.ScreenRatio2 = 1
	e.ScreenWidth = e.Script.ScreenWidth
	e.ScreenHeight = e.Script.ScreenHeight
	e.ScreenDeviceWidth = e.ScreenWidth
	e.ScreenDeviceHeight = e.ScreenHeight
	e.DeviceWidth = e.ScreenWidth
	e.DeviceHeight = e.ScreenHeight
	e.ScreenScaleRatio1 = 1
	e.ScreenScaleRatio2 = 1
	e.UnderlineValue = e.Script.ScreenHeight
	e.DirtyRect.SetDimension(e.ScreenWidth, e.ScreenHeight)
	e.ScreenRect = Rect{X: 0, Y: 0, W: e.ScreenWidth, H: e.ScreenHeight}
	e.RenderViewRect = e.ScreenRect
}

// Init 对应 ONScripter::init：分配画布、初始化字体与变量、执行 define 段。
func (e *Engine) Init() int {
	e.SetupDisplay()

	e.ImageSurface = NewSurface(1, 1)
	e.AccumulationSurface = NewSurface(e.ScreenWidth, e.ScreenHeight)
	e.frameDirty = true
	e.BackupSurface = NewSurface(e.ScreenWidth, e.ScreenHeight)
	e.EffectSrcSurface = NewSurface(e.ScreenWidth, e.ScreenHeight)
	e.EffectDstSurface = NewSurface(e.ScreenWidth, e.ScreenHeight)
	e.EffectTmpSurface = NewSurface(e.ScreenWidth, e.ScreenHeight)
	e.ScreenshotSurface = nil
	e.ScreenshotW = e.ScreenWidth
	e.ScreenshotH = e.ScreenHeight

	e.EffectTmp = 0
	e.TmpImageBuf = nil
	e.MeanSizeOfLoadedImages = 0
	e.NumLoadedImages = 10 // 抑制启动时的瞬时增长

	e.TextInfo.NumOfCells = 1
	e.TextInfo.AllocImage(e.ScreenWidth, e.ScreenHeight)
	e.TextInfo.Fill(0, 0, 0, 0)

	if e.DefaultFont != "" {
		e.FontFile = e.DefaultFont
	} else {
		e.FontFile = "default.ttf"
	}
	e.loadGlyphRenderer()

	e.WaveFileName = ""
	e.MidiFileName = ""
	e.MusicFileName = ""
	e.FadeoutMusicFileName = ""
	e.MusicBuffer = nil
	e.LayerSmpegBuffer = nil
	e.LayerSmpegLoopFlag = false
	e.LoopBgmName[0], e.LoopBgmName[1] = "", ""

	e.BreakupCells = nil
	e.BreakupMask = nil
	e.BreakupCellforms = nil
	e.InternalTimer = int64(e.Now())
	e.TrapDist = ""
	e.ResizeBuffer = make([]byte, 16)
	for i := 0; i < MaxParamNum; i++ {
		e.BarInfo[i] = nil
		e.PrnumInfo[i] = nil
	}

	e.LoadEnvData()
	e.DefineresetCommand()
	e.ReadToken()

	if !e.SentenceFont.OpenFont() {
		core.Logf("can't open font file: %s", e.FontFile)
		return -1
	}
	return 0
}

// Flush 对应 ONScripter::flush。先按请求更新累积画面，再清除脏区；
// ComposeFrame 直接读这张画面，按钮悬停和菜单也依赖这里完成合成。
func (e *Engine) Flush(refreshMode int, rect *Rect, clearDirtyFlag bool, directFlag bool) {
	if directFlag {
		if rect != nil {
			e.FlushDirect(*rect, refreshMode)
		}
	} else {
		if rect != nil {
			e.DirtyRect.Add(*rect)
		}
		if dirty := e.DirtyRect.BoundingBox; !dirty.Empty() {
			e.FlushDirect(dirty, refreshMode)
		}
	}
	if clearDirtyFlag {
		e.DirtyRect.Clear()
	}
}

// FlushDirect 对应 ONScripter::flushDirect：把该区域从场景层重新合成到
// accumulation。原版在这里上传纹理；我们只维护 accumulation 与脏区，
// 宿主随后通过 OpCompose 取走像素。
func (e *Engine) FlushDirect(rect Rect, refreshMode int) {
	dst := rect
	dst.X--
	dst.Y--
	dst.W += 2
	dst.H += 2
	if doClipping(&dst, e.ScreenRect, nil) != 0 || (dst.W == 2 && dst.H == 2) {
		return
	}
	e.RefreshSurface(e.AccumulationSurface, &rect, refreshMode)
	e.frameDirty = true
	e.ScreenDirtyFlag = false
}

// MouseOverCheck 对应 ONScripter::mouseOverCheck：做按钮命中并刷新按钮外观。
func (e *Engine) MouseOverCheck(x, y int) {
	e.LastMouseState.X = x
	e.LastMouseState.Y = y

	button := -1
	var maxBl *ButtonLink
	maxAlpha := uint(0)
	c := 0
	for bl := e.RootButtonLink.Next; bl != nil; bl = bl.Next {
		if x >= bl.SelectRect.X && x < bl.SelectRect.X+bl.SelectRect.W &&
			y >= bl.SelectRect.Y && y < bl.SelectRect.Y+bl.SelectRect.H {
			if !e.TransbtnFlag || e.ShiftOverButton == bl.No {
				maxBl = bl
				break
			}
			alpha := uint8(0)
			if bl.ButtonType == SpriteButton && maxAlpha < uint(e.SpriteInfo[bl.SpriteNo].GetAlpha(x, y)) {
				alpha = e.SpriteInfo[bl.SpriteNo].GetAlpha(x, y)
				maxAlpha = uint(alpha)
				maxBl = bl
			} else if bl.ButtonType == NormalButton && bl.Anim[0] != nil && maxAlpha < uint(bl.Anim[0].GetAlpha(x, y)) {
				alpha = bl.Anim[0].GetAlpha(x, y)
				maxAlpha = uint(alpha)
				maxBl = bl
			}
		}
		c++
	}
	if maxBl != nil {
		button = maxBl.No
	}

	if e.CurrentOverButton != button {
		dirty := e.DirtyRect
		e.DirtyRect.Clear()

		checkSrcRect := Rect{}
		checkDstRect := Rect{}
		if e.CurrentOverButton != -1 {
			cbl := e.CurrentButtonLink
			if cbl != nil {
				cbl.ShowFlag = 0
				checkSrcRect = cbl.ImageRect
				switch cbl.ButtonType {
				case SpriteButton:
					if cbl.ExbtnCtl[0] != "" {
						e.DecodeExbtnControl(cbl.ExbtnCtl[0], &checkSrcRect, &checkDstRect)
					} else {
						e.SpriteInfo[cbl.SpriteNo].Visible = true
						e.SpriteInfo[cbl.SpriteNo].SetCell(0)
					}
				case TmpSpriteButton:
					cbl.ShowFlag = 1
					cbl.Anim[0].Visible = true
					cbl.Anim[0].SetCell(0)
				default:
					if cbl.Anim[1] != nil {
						cbl.ShowFlag = 2
					}
				}
				e.DirtyRect.Add(cbl.ImageRect)
			}
		}

		if e.IsExbtnEnabled && e.ExbtnDButtonLink.ExbtnCtl[1] != "" {
			e.DecodeExbtnControl(e.ExbtnDButtonLink.ExbtnCtl[1], &checkSrcRect, &checkDstRect)
		}

		if maxBl != nil {
			if e.SystemMenuMode != SystemNull {
				if name := e.MenuselectvoiceFileNames[MenuselectvoiceOver]; name != "" {
					e.PlaySound(name, SoundChunk, false, MixWaveChannel)
				}
			} else if name := e.SelectvoiceFileNames[SelectvoiceOver]; name != "" {
				e.PlaySound(name, SoundChunk, false, MixWaveChannel)
			}
			checkDstRect = maxBl.ImageRect
			switch maxBl.ButtonType {
			case SpriteButton:
				if !e.BexecFlag || maxBl.ExbtnCtl[1] == "" {
					e.SpriteInfo[maxBl.SpriteNo].Visible = true
					e.SpriteInfo[maxBl.SpriteNo].SetCell(1)
				}
				if maxBl.ExbtnCtl[1] != "" {
					e.DecodeExbtnControl(maxBl.ExbtnCtl[1], &checkSrcRect, &checkDstRect)
				}
			case TmpSpriteButton:
				maxBl.ShowFlag = 1
				maxBl.Anim[0].Visible = true
				maxBl.Anim[0].SetCell(1)
			default:
				maxBl.ShowFlag = 1
			}
			e.DirtyRect.Add(maxBl.ImageRect)
			e.CurrentButtonLink = maxBl
			e.ShortcutMouseLine = c
		}

		e.Flush(e.RefreshMode(), nil, true, false)
		e.DirtyRect = dirty
	}

	e.CurrentOverButton = button
	e.ShiftOverButton = -1
}

// WarpMouse 对应 warpMouse：宿主没有物理光标，只更新逻辑位置。
func (e *Engine) WarpMouse(x, y int) {
	e.LastMouseState.X = x
	e.LastMouseState.Y = y
}

// SetFullScreen 对应 setFullScreen；显示模式由宿主管理，这里只记录状态。
func (e *Engine) SetFullScreen(fullscreen bool) {
	if fullscreen != e.FullscreenMode {
		e.FullscreenMode = fullscreen
	}
}

// ExecuteLabel 对应 ONScripter::executeLabel：解释器的顶层循环。
func (e *Engine) ExecuteLabel() {
	for {
		for e.CurrentLine < e.CurrentLabelInfo.NumOfLines {
			if e.DebugLevel > 0 {
				core.Logf("***** executeLabel %s:%d/%d *****", e.CurrentLabelInfo.Name, e.CurrentLine, e.CurrentLabelInfo.NumOfLines)
			}
			if len(e.Script.GetStringBuffer()) > 0 && e.Script.GetStringBuffer()[0] == '~' {
				e.LastTilde.NextScript = e.Script.GetNext()
				e.ReadToken()
				continue
			}
			if e.BreakFlag && !e.Script.IsName("next") {
				if len(e.Script.GetStringBuffer()) > e.StringBufferOffset &&
					e.Script.GetStringBuffer()[e.StringBufferOffset] == 0x0a {
					e.CurrentLine++
				}
				sb := e.Script.GetStringBuffer()
				ch := byte(0)
				if e.StringBufferOffset < len(sb) {
					ch = sb[e.StringBufferOffset]
				}
				if ch != ':' && ch != ';' && ch != 0x0a {
					e.Script.SkipToken()
				}
				e.ReadToken()
				continue
			}
			if e.KidokuskipFlag && e.SkipMode&SkipNormal != 0 && e.KidokumodeFlag && !e.Script.IsKidoku() {
				e.SkipMode &^= SkipNormal
			}
			ret := e.ParseLine()
			if ret&(RetSkipLine|RetEol) != 0 {
				if ret&RetSkipLine != 0 {
					e.Script.SkipLine(1)
				}
				e.CurrentLine++
				if e.CurrentLine >= e.CurrentLabelInfo.NumOfLines {
					break
				}
			}
			if ret&RetNoRead == 0 {
				e.ReadToken()
			}
			if e.Bridge.Budget > 0 {
				e.Bridge.Budget--
				if e.Bridge.Budget == 0 {
					ev := e.yieldAndReceive(core.StepContinue)
					e.PushHostEvent(ev)
				}
			}
			if e.Bridge.Quit {
				return
			}
		}
		e.CurrentLabelInfo = e.Script.LookupLabelNext(e.CurrentLabelInfo.Name)
		e.CurrentLine = 0
		if e.CurrentLabelInfo.StartAddress >= 0 {
			e.Script.SetCurrent(e.CurrentLabelInfo.LabelHeader)
			e.ReadToken()
			continue
		}
		break
	}
	core.Logf(" ***** End *****")
	e.EndCommand()
}

// RunScript 对应 ONScripter::runScript。
func (e *Engine) RunScript() {
	e.ReadToken()
	e.ParseLine()
}

// ParseLine 对应 ONScripter::parseLine：命令分派。
func (e *Engine) ParseLine() int {
	if e.DebugLevel > 0 {
		core.Logf("ONScripter::parseLine %s", string(e.Script.GetStringBuffer()))
	}
	cmd := e.Script.GetStringBuffer()
	if len(cmd) == 0 {
		return RetContinue
	}
	if cmd[0] == ';' || cmd[0] == '*' || cmd[0] == ':' {
		return RetContinue
	}
	if e.Script.IsText() {
		if e.CurrentMode == DefineMode {
			e.ErrorAndExit("text cannot be displayed in define section.")
		}
		return e.TextCommand()
	}
	name := string(cmd)
	if cmd[0] != '_' {
		if cmd[0] >= 'a' && cmd[0] <= 'z' {
			idx := int(cmd[0] - 'a')
			for _, uf := range e.UserFuncHash[idx] {
				if uf.Command == name {
					if uf.LuaFlag {
						if e.Lua != nil {
							if !e.Lua.CallFunction(false, name) {
								e.ErrorAndExit(e.Lua.ErrorStr)
							}
						}
					} else {
						e.GosubReal(name, e.Script.GetNext(), false)
					}
					return RetContinue
				}
			}
		}
	} else {
		name = string(cmd[1:])
	}
	if fn := lookupCommand(name); fn != nil {
		return fn(e)
	}
	if cmd[0] == 0x0a {
		return RetContinue | RetEol
	}
	if cmd[0] == 'v' && len(cmd) > 1 && cmd[1] >= '0' && cmd[1] <= '9' {
		return e.VCommand()
	}
	if cmd[0] == 'd' && len(cmd) > 2 && cmd[1] == 'v' && cmd[2] >= '0' && cmd[2] <= '9' {
		return e.DvCommand()
	}
	core.Logf(" command [%s] is not supported yet!!", name)
	e.Script.SkipToken()
	return RetContinue
}

// DeleteButtonLink 对应 ONScripter::deleteButtonLink。
func (e *Engine) DeleteButtonLink() {
	bl := e.RootButtonLink.Next
	for bl != nil {
		next := bl.Next
		if bl == e.CurrentButtonLink {
			e.CurrentOverButton = -1
		}
		bl = next
	}
	e.RootButtonLink.Next = nil
	for i := 0; i < 3; i++ {
		e.ExbtnDButtonLink.ExbtnCtl[i] = ""
	}
	e.IsExbtnEnabled = false
}

// RefreshMouseOverButton 对应 ONScripter::refreshMouseOverButton。
func (e *Engine) RefreshMouseOverButton() {
	e.CurrentOverButton = -1
	e.ShiftOverButton = -1
	e.CurrentButtonLink = e.RootButtonLink.Next
	e.MouseOverCheck(e.LastMouseState.X, e.LastMouseState.Y)
}

// DeleteSelectLink 对应 ONScripter::deleteSelectLink。
func (e *Engine) DeleteSelectLink() {
	e.RootSelectLink.Next = nil
}

// ClearCurrentPage 对应 ONScripter::clearCurrentPage。
func (e *Engine) ClearCurrentPage() {
	e.SentenceFont.Clear()
	num := (e.SentenceFont.NumXY[0]*2 + 1) * e.SentenceFont.NumXY[1]
	if e.SentenceFont.GetTateyokoMode() == TateMode {
		num = (e.SentenceFont.NumXY[1]*2 + 1) * e.SentenceFont.NumXY[0]
	}
	if e.CurrentPage != nil {
		if cap(e.CurrentPage.Text) < num {
			e.CurrentPage.Text = make([]byte, 0, num)
		} else {
			e.CurrentPage.Text = e.CurrentPage.Text[:0]
		}
		e.CurrentPage.TextCount = 0
		e.CurrentPage.Tag = nil
	}
	e.NumCharsInSentence = 0
	e.InternalSaveonFlag = true
	e.clearTextLayer()
	e.CachedPage = e.CurrentPage
}

func (e *Engine) clearTextLayer() {
	e.TextInfo.Fill(0, 0, 0, 0)
	e.TextRuns = e.TextRuns[:0]
}

// ShadowTextDisplay 对应 ONScripter::shadowTextDisplay：把文字层的窗口色
// 或 tagged 图片叠到 accumulation 上。
func (e *Engine) ShadowTextDisplay(surface *Surface, clip Rect) {
	if e.CurrentFont == nil || surface == nil {
		return
	}
	if e.CurrentFont.IsTransparent {
		rect := e.ScreenRect
		if e.CurrentFont == &e.SentenceFont {
			rect = e.SentenceFontInfo.Pos
		}
		if doClipping(&rect, clip, nil) != 0 {
			return
		}
		if rect.X+rect.W > surface.W {
			rect.W = surface.W - rect.X
		}
		if rect.Y+rect.H > surface.H {
			rect.H = surface.H - rect.Y
		}
		color := e.CurrentFont.WindowColor
		for y := rect.Y; y < rect.Y+rect.H; y++ {
			row := surface.Pix[y*surface.W : y*surface.W+surface.W]
			for x := rect.X; x < rect.X+rect.W; x++ {
				p := row[x]
				row[x] = uint32(uint32(p>>24)<<24) |
					uint32(Red(p))*uint32(color[0])/255<<16 |
					uint32(Green(p))*uint32(color[1])/255<<8 |
					uint32(Blue(p))*uint32(color[2])/255
			}
		}
	} else if e.SentenceFontInfo.ImageSurface != nil {
		e.DrawTaggedSurface(surface, &e.SentenceFontInfo, clip)
	}
}

// NewPage 对应 ONScripter::newPage。
func (e *Engine) NewPage() {
	if e.CurrentPage != nil && e.CurrentPage.TextCount != 0 {
		e.CurrentPage = e.CurrentPage.Next
		if e.StartPage == e.CurrentPage {
			e.StartPage = e.StartPage.Next
		}
		e.ClearCurrentPage()
	}
	e.PageEnterStatus = 0
	e.Flush(e.RefreshMode(), &e.SentenceFontInfo.Pos, true, false)
}

// GetSelectableSentence 对应 ONScripter::getSelectableSentence：
// 把一行可点击文字做成临时按钮。
func (e *Engine) GetSelectableSentence(buffer string, info *Font, flushFlag bool, nofileFlag bool) *ButtonLink {
	currentTextXY := [2]int{info.XY[0], info.XY[1]}
	bl := &ButtonLink{}
	bl.ButtonType = TmpSpriteButton
	bl.ShowFlag = 1
	ai := NewAnimation()
	bl.Anim[0] = ai
	ai.TransMode = TransString
	ai.IsSingleLine = false
	ai.NumOfCells = 2
	ai.ColorList = make([][3]uint8, ai.NumOfCells)
	for i := 0; i < 3; i++ {
		if nofileFlag {
			ai.ColorList[0][i] = info.NoFileColor[i]
		} else {
			ai.ColorList[0][i] = info.OffColor[i]
		}
		ai.ColorList[1][i] = info.OnColor[i]
	}
	ai.FileName = buffer
	ai.OrigPos.X = info.X(true)
	ai.OrigPos.Y = info.Y(true)
	ai.Pos.X = ai.OrigPos.X * e.ScreenRatio1 / e.ScreenRatio2
	ai.Pos.Y = ai.OrigPos.Y * e.ScreenRatio1 / e.ScreenRatio2
	ai.Visible = true
	e.SetupAnimationInfo(ai, info)
	bl.SelectRect = ai.Pos
	bl.ImageRect = ai.Pos
	info.NewLine()
	if info.GetTateyokoMode() == YokoMode {
		info.XY[0] = currentTextXY[0]
	} else {
		info.XY[1] = currentTextXY[1]
	}
	e.DirtyRect.Add(bl.ImageRect)
	return bl
}

// DecodeExbtnControl 对应 ONScripter::decodeExbtnControl：解析 exbtn 的控制串。
func (e *Engine) DecodeExbtnControl(ctlStr string, checkSrcRect, checkDstRect *Rect) {
	i := 0
	for i < len(ctlStr) {
		com := ctlStr[i]
		i++
		switch com {
		case 'C', 'c':
			spriteNo := e.getNumberFromBuffer(ctlStr, &i)
			spriteNo2 := spriteNo
			cellNo := -1
			if i < len(ctlStr) && ctlStr[i] == '-' {
				i++
				spriteNo2 = e.getNumberFromBuffer(ctlStr, &i)
			}
			for k := spriteNo; k <= spriteNo2; k++ {
				e.RefreshSprite(k, false, cellNo, nil, nil)
			}
		case 'P', 'p':
			spriteNo := e.getNumberFromBuffer(ctlStr, &i)
			cellNo := 0
			if i < len(ctlStr) && ctlStr[i] == ',' {
				i++
				cellNo = e.getNumberFromBuffer(ctlStr, &i)
			}
			e.RefreshSprite(spriteNo, true, cellNo, checkSrcRect, checkDstRect)
		case 'S', 's':
			spriteNo := e.getNumberFromBuffer(ctlStr, &i)
			if spriteNo < 0 {
				spriteNo = 0
			} else if spriteNo >= OnsMixChannels {
				spriteNo = OnsMixChannels - 1
			}
			if i >= len(ctlStr) || ctlStr[i] != ',' {
				continue
			}
			i++
			if i >= len(ctlStr) || ctlStr[i] != '(' {
				continue
			}
			i++
			start := i
			for i < len(ctlStr) && ctlStr[i] != ')' && ctlStr[i] != 0 {
				i++
			}
			e.PlaySound(ctlStr[start:i], SoundChunk, false, spriteNo)
			if i < len(ctlStr) && ctlStr[i] == ')' {
				i++
			}
		case 'M', 'm':
			spriteNo := e.getNumberFromBuffer(ctlStr, &i)
			ai := &e.SpriteInfo[spriteNo]
			rect := ai.Pos
			if i >= len(ctlStr) || ctlStr[i] != ',' {
				continue
			}
			i++
			ai.OrigPos.X = e.getNumberFromBuffer(ctlStr, &i)
			if i >= len(ctlStr) || ctlStr[i] != ',' {
				continue
			}
			i++
			ai.OrigPos.Y = e.getNumberFromBuffer(ctlStr, &i)
			ai.Pos.X = ai.OrigPos.X * e.ScreenRatio1 / e.ScreenRatio2
			ai.Pos.Y = ai.OrigPos.Y * e.ScreenRatio1 / e.ScreenRatio2
			e.DirtyRect.Add(rect)
			ai.Visible = true
			e.DirtyRect.Add(ai.Pos)
		}
	}
}

// getNumberFromBuffer 对应 ONScripter::getNumberFromBuffer。
func (e *Engine) getNumberFromBuffer(s string, pos *int) int {
	ret := 0
	for *pos < len(s) && s[*pos] >= '0' && s[*pos] <= '9' {
		ret = ret*10 + int(s[*pos]) - '0'
		(*pos)++
	}
	return ret
}

// SaveAll 对应 ONScripter::saveAll。
func (e *Engine) SaveAll() {
	e.SaveEnvData()
	e.SaveGlovalData()
	if e.FilelogFlag {
		e.WriteLog(&e.Script.LogInfo[FileLog])
	}
	if e.LabellogFlag {
		e.WriteLog(&e.Script.LogInfo[LabelLog])
	}
	if e.KidokuskipFlag {
		e.Script.SaveKidokuData()
	}
}

// LoadEnvData 对应 ONScripter::loadEnvData。
func (e *Engine) LoadEnvData() {
	e.VolumeOnFlag = true
	e.TextSpeedNo = 1
	e.SkipMode &^= SkipToEop
	e.DefaultEnvFont = ""
	e.CdaudioOnFlag = true
	e.DefaultCdromDrive = ""
	e.KidokumodeFlag = true
	e.SaveDirEnvdata = ""
	e.AutomodeTime = 1000

	if e.LoadFileIOBuf("envdata") > 0 {
		if e.ReadInt() == 1 && !e.WindowMode {
			e.Menu_fullCommand()
		}
		if e.ReadInt() == 0 {
			e.VolumeOnFlag = false
		}
		e.TextSpeedNo = e.ReadInt()
		if e.ReadInt() == 1 {
			e.SkipMode |= SkipToEop
		}
		e.ReadStr(&e.DefaultEnvFont)
		if e.DefaultEnvFont == "" {
			e.DefaultEnvFont = "simhei"
		}
		if e.ReadInt() == 0 {
			e.CdaudioOnFlag = false
		}
		e.ReadStr(&e.DefaultCdromDrive)
		e.VoiceVolume = DefaultVolume - e.ReadInt()
		e.SeVolume = DefaultVolume - e.ReadInt()
		e.MusicVolume = DefaultVolume - e.ReadInt()
		if e.ReadInt() == 0 {
			e.KidokumodeFlag = false
		}
		e.ReadInt()
		e.ReadStr(&e.SaveDirEnvdata)
		if e.SaveDir == "" && e.SaveDirEnvdata != "" {
			e.SaveDir = filepath.Join(e.ArchivePath, e.SaveDirEnvdata)
			e.Script.SetSaveDir(e.SaveDir)
		}
		e.AutomodeTime = int64(e.ReadInt())
	} else {
		e.DefaultEnvFont = "simhei"
		e.VoiceVolume = DefaultVolume
		e.SeVolume = DefaultVolume
		e.MusicVolume = DefaultVolume
	}
}

// SaveEnvData 对应 ONScripter::saveEnvData。
func (e *Engine) SaveEnvData() {
	e.FileIOBufPtr = 0
	outputFlag := false
	for i := 0; i < 2; i++ {
		fullscreen := 0
		if e.FullscreenMode {
			fullscreen = 1
		}
		e.WriteInt(fullscreen, outputFlag)
		vol := 0
		if e.VolumeOnFlag {
			vol = 1
		}
		e.WriteInt(vol, outputFlag)
		e.WriteInt(e.TextSpeedNo, outputFlag)
		skip := 0
		if e.SkipMode&SkipToEop != 0 {
			skip = 1
		}
		e.WriteInt(skip, outputFlag)
		e.WriteStr(e.DefaultEnvFont, outputFlag)
		cd := 0
		if e.CdaudioOnFlag {
			cd = 1
		}
		e.WriteInt(cd, outputFlag)
		e.WriteStr(e.DefaultCdromDrive, outputFlag)
		e.WriteInt(DefaultVolume-e.VoiceVolume, outputFlag)
		e.WriteInt(DefaultVolume-e.SeVolume, outputFlag)
		e.WriteInt(DefaultVolume-e.MusicVolume, outputFlag)
		km := 0
		if e.KidokumodeFlag {
			km = 1
		}
		e.WriteInt(km, outputFlag)
		e.WriteInt(0, outputFlag)
		e.WriteStr(e.SaveDirEnvdata, outputFlag)
		e.WriteInt(int(e.AutomodeTime), outputFlag)
		if i == 1 {
			break
		}
		e.AllocFileIOBuf()
		outputFlag = true
	}
	e.SaveFileIOBuf("envdata", 0, "")
}

// RefreshMode 对应 ONScripter::refreshMode。
func (e *Engine) RefreshMode() int {
	if e.DisplayMode&DisplayModeText != 0 {
		return e.RefreshShadowTextMode
	}
	return RefreshNormalMode
}

// Quit 对应 ONScripter::quit：保存全局数据、停止声音并释放画布。
func (e *Engine) Quit() {
	e.SaveAll()
	e.StopBGM(false)
	e.TextInfo.DeleteSurface(true)
	e.AccumulationSurface = nil
	e.BackupSurface = nil
	e.EffectSrcSurface = nil
	e.EffectDstSurface = nil
	e.EffectTmpSurface = nil
	e.Bridge.Quit = true
}

// DisableGetButtonFlag 对应 ONScripter::disableGetButtonFlag。
func (e *Engine) DisableGetButtonFlag() {
	e.BexecFlag = false
	e.BtndownFlag = false
	e.GetzxcFlag = false
	e.GettabFlag = false
	e.GetpageupFlag = false
	e.GetpagedownFlag = false
	e.GetmclickFlag = false
	e.GetinsertFlag = false
	e.GetfunctionFlag = false
	e.GetenterFlag = false
	e.GetcursorFlag = false
	e.GetmouseoverFlag = false
	e.SpclclkFlag = false
}
