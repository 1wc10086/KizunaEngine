package runtime

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/onscripter/archive"
	"kizuna/enginego/core"
)

// 本文件是 ScriptParser_command.cpp 的移植：定义段命令的执行体。
// 顺序与原文件一致（倒序字典序），便于逐段对照。

// ZenkakkoCommand 对应 zenkakkoCommand。
func (p *Parser) ZenkakkoCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("zenkakko: not in the define section")
	}
	p.ZenkakkoFlag = true

	return RetContinue
}

// WindowchipCommand 对应 windowchipCommand。
func (p *Parser) WindowchipCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("windowchip: not in the define section")
	}
	p.WindowchipSpriteNo = p.Script.ReadInt()

	return RetContinue
}

// WindowbackCommand 对应 windowbackCommand。
func (p *Parser) WindowbackCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("windowback: not in the define section")
	}
	p.WindowbackFlag = true

	return RetContinue
}

// VersionstrCommand 对应 versionstrCommand。
func (p *Parser) VersionstrCommand() int {
	saveBuf := string(p.Script.ReadStr())
	buf := string(p.Script.ReadStr())
	p.VersionStr = saveBuf + "\n" + buf + "\n"

	return RetContinue
}

// UsewheelCommand 对应 usewheelCommand。
func (p *Parser) UsewheelCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("usewheel: not in the define section")
	}
	p.UsewheelFlag = true

	return RetContinue
}

// UseescspcCommand 对应 useescspcCommand。
func (p *Parser) UseescspcCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("useescspc: not in the define section")
	}
	if !p.ForceButtonShortcutFlag {
		p.UseescspcFlag = true
	}

	return RetContinue
}

// UnderlineCommand 对应 underlineCommand。
func (p *Parser) UnderlineCommand() int {
	p.UnderlineValue = p.Script.ReadInt()

	return RetContinue
}

// TransmodeCommand 对应 transmodeCommand。
func (p *Parser) TransmodeCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("transmode: not in the define section")
	}
	if p.Script.CompareString("leftup") {
		p.TransMode = TransTopLeft
	} else if p.Script.CompareString("copy") {
		p.TransMode = TransCopy
	} else if p.Script.CompareString("alpha") {
		p.TransMode = TransAlpha
	} else if p.Script.CompareString("righttup") {
		p.TransMode = TransTopRight
	}
	p.Script.ReadLabel()

	return RetContinue
}

// TimeCommand 对应 timeCommand。
func (p *Parser) TimeCommand() int {
	now := time.Now()

	p.Script.ReadVariable(false)
	p.Script.SetInt(&p.Script.CurrentVariable, now.Hour(), 0)

	p.Script.ReadVariable(false)
	p.Script.SetInt(&p.Script.CurrentVariable, now.Minute(), 0)

	p.Script.ReadVariable(false)
	p.Script.SetInt(&p.Script.CurrentVariable, now.Second(), 0)

	return RetContinue
}

// TextgosubCommand 对应 textgosubCommand。
func (p *Parser) TextgosubCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("textgosub: not in the define section")
	}
	label := string(p.Script.ReadStr())
	if len(label) > 0 {
		label = label[1:]
	}
	p.SetStr(&p.TextgosubLabel, label, -1)

	return RetContinue
}

// TanCommand 对应 tanCommand。
func (p *Parser) TanCommand() int {
	p.Script.ReadInt()
	p.Script.PushVariable()

	val := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, int(math.Tan(math.Pi*float64(val)/180.0)*1000.0), 0)

	return RetContinue
}

// SubCommand 对应 subCommand。
func (p *Parser) SubCommand() int {
	val1 := p.Script.ReadInt()
	p.Script.PushVariable()

	val2 := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, val1-val2, 0)

	return RetContinue
}

// StraliasCommand 对应 straliasCommand。
func (p *Parser) StraliasCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("stralias: not in the define section")
	}
	saveBuf := string(p.Script.ReadLabel())
	buf := string(p.Script.ReadStr())
	p.Script.AddStrAlias(saveBuf, buf)

	return RetContinue
}

// SoundpressplginCommand 对应 soundpressplginCommand。
func (p *Parser) SoundpressplginCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("soundpressplgin: not in the define section")
	}
	buf := string(p.Script.ReadStr())
	var buf2 [12]byte
	copy(buf2[:], buf)
	// 只支持 nbzplgin.dll
	for i := 0; i < 12; i++ {
		if buf2[i] >= 'A' && buf2[i] <= 'Z' {
			buf2[i] += 'a' - 'A'
		}
	}
	if string(buf2[:]) != "nbzplgin.dll" {
		core.Logf(" *** plugin %s is not available, ignored. ***", buf)
		return RetContinue
	}

	pos := strings.IndexByte(buf, '|')
	if pos < 0 {
		return RetContinue
	}
	p.Script.Reader.RegisterCompressionType(buf[pos+1:], archive.NBZCompression)

	return RetContinue
}

// SkipCommand 对应 skipCommand。
func (p *Parser) SkipCommand() int {
	val := p.Script.ReadInt()
	if val == 0 {
		val = 1
	}

	line := p.CurrentLabelInfo.StartLine + p.CurrentLine + val

	buf := p.Script.GetAddressByLine(line)
	p.CurrentLabelInfo = p.Script.GetLabelByAddress(buf)
	p.CurrentLine = p.Script.GetLineByAddress(buf)

	p.Script.SetCurrent(buf)

	return RetContinue
}

// SinCommand 对应 sinCommand。
func (p *Parser) SinCommand() int {
	p.Script.ReadInt()
	p.Script.PushVariable()

	val := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, int(math.Sin(math.Pi*float64(val)/180.0)*1000.0), 0)

	return RetContinue
}

// ShadedistanceCommand 对应 shadedistanceCommand。
func (p *Parser) ShadedistanceCommand() int {
	p.ShadeDistance[0] = p.Script.ReadInt() * p.ScreenRatio1 / p.ScreenRatio2
	if p.ShadeDistance[0] == 0 {
		p.ShadeDistance[0] = 1
	}
	p.ShadeDistance[1] = p.Script.ReadInt() * p.ScreenRatio1 / p.ScreenRatio2
	if p.ShadeDistance[1] == 0 {
		p.ShadeDistance[1] = 1
	}

	return RetContinue
}

// SetlayerCommand 对应 setlayerCommand。
func (p *Parser) SetlayerCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("setlayer: not in the define section")
	}
	no := p.Script.ReadInt()
	interval := p.Script.ReadInt()
	dll := string(p.Script.ReadStr())

	layer := p.LayerAt(no)
	if layer == nil || p.Owner == nil {
		core.Logf("setlayer: invalid layer number %d", no)
		return RetContinue
	}
	layer.Interval = uint32(max(0, interval))
	layer.Handler = nil

	// 与原版一样按文件名（忽略目录）匹配 DLL。
	base := dll
	if idx := strings.LastIndexAny(dll, "/\\"); idx >= 0 {
		base = dll[idx+1:]
	}
	switch {
	case strings.HasPrefix(base, "oldmovie.dll"):
		layer.Handler = NewOldMovieLayer(p.Owner, p.ScreenWidth, p.ScreenHeight)
	case strings.HasPrefix(base, "snow.dll"):
		layer.Handler = NewFuruLayer(p.Owner, p.ScreenWidth, p.ScreenHeight, false, p.Script.Reader)
	case strings.HasPrefix(base, "hana.dll"):
		layer.Handler = NewFuruLayer(p.Owner, p.ScreenWidth, p.ScreenHeight, true, p.Script.Reader)
	default:
		core.Logf("setlayer: layer effect '%s' is not implemented.", dll)
		return RetContinue
	}
	core.Logf("Setup layer effect for '%s'.", dll)
	return RetContinue
}

// SetkinsokuCommand 对应 setkinsokuCommand。
func (p *Parser) SetkinsokuCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("setkinsoku: not in the define section")
	}
	start := string(p.Script.ReadStr())
	end := string(p.Script.ReadStr())
	p.SetKinsoku(start, end, false)

	return RetContinue
}

// SelectvoiceCommand 对应 selectvoiceCommand。
func (p *Parser) SelectvoiceCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("selectvoice: not in the define section")
	}
	for i := 0; i < SelectvoiceNum; i++ {
		p.SetStr(&p.SelectvoiceFileNames[i], string(p.Script.ReadStr()), -1)
	}

	return RetContinue
}

// SelectcolorCommand 对应 selectcolorCommand。
func (p *Parser) SelectcolorCommand() int {
	p.ReadColor(&p.SentenceFont.OnColor, string(p.Script.ReadStr()))
	p.ReadColor(&p.SentenceFont.OffColor, string(p.Script.ReadStr()))

	return RetContinue
}

// SavenumberCommand 对应 savenumberCommand。
func (p *Parser) SavenumberCommand() int {
	p.NumSaveFile = p.Script.ReadInt()

	return RetContinue
}

// SavenameCommand 对应 savenameCommand。
func (p *Parser) SavenameCommand() int {
	p.SetStr(&p.SaveMenuName, string(p.Script.ReadStr()), -1)
	p.SetStr(&p.LoadMenuName, string(p.Script.ReadStr()), -1)
	p.SetStr(&p.SaveItemName, string(p.Script.ReadStr()), -1)

	return RetContinue
}

// SavedirCommand 对应 savedirCommand。
func (p *Parser) SavedirCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("savedir: not in the define section")
	}
	path := string(p.Script.ReadStr())

	// 不覆盖命令行选项给出的保存目录。
	if p.SaveDir == "" {
		p.SaveDir = filepath.Join(p.ArchivePath, path)
		if _, err := os.Stat(p.SaveDir); err != nil {
			core.Logf("savedir: %s doesn't exist.", p.SaveDir)
			p.SaveDir = ""
			return RetContinue
		}
		p.Script.SetSaveDir(p.SaveDir)
		p.SaveDirEnvdata = path
	}

	return RetContinue
}

// RubyonCommand 对应 rubyonCommand。
func (p *Parser) RubyonCommand() int {
	p.SentenceFont.RubyOnFlag = true

	next := p.Script.NextScript
	ch := pcScriptByteAt(&p.Script, next)
	if ch == 0x0a || ch == ':' || ch == ';' {
		p.RubyStruct.FontSizeXY = [2]int{-1, -1}
		p.SetStr(&p.RubyStruct.FontName, "", -1)
	} else {
		p.RubyStruct.FontSizeXY[0] = p.Script.ReadInt()
		p.RubyStruct.FontSizeXY[1] = p.Script.ReadInt()

		if p.Script.GetEndStatus()&EndComma != 0 {
			p.SetStr(&p.RubyStruct.FontName, string(p.Script.ReadStr()), -1)
		} else {
			p.SetStr(&p.RubyStruct.FontName, "", -1)
		}
	}

	return RetContinue
}

// RubyoffCommand 对应 rubyoffCommand。
func (p *Parser) RubyoffCommand() int {
	p.SentenceFont.RubyOnFlag = false

	return RetContinue
}

// RoffCommand 对应 roffCommand。
func (p *Parser) RoffCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("roff: not in the define section")
	}
	p.RmodeFlag = false

	return RetContinue
}

// RmenuCommand 对应 rmenuCommand。
func (p *Parser) RmenuCommand() int {
	p.DeleteRMenuLink()

	link := &p.RootRMenuLink
	commaFlag := true
	for commaFlag {
		link.Next = &RMenuLink{}

		buf := string(p.Script.ReadStr())
		p.SetStr(&link.Next.Label, buf, -1)
		if p.RMenuLinkWidth < len(buf)/2+1 {
			p.RMenuLinkWidth = len(buf)/2 + 1
		}

		link.Next.SystemCallNo = p.GetSystemCallNo(string(p.Script.ReadLabel()))

		link = link.Next
		p.RMenuLinkNum++

		commaFlag = p.Script.GetEndStatus()&EndComma != 0
	}

	return RetContinue
}

// ReturnCommand 对应 returnCommand。
func (p *Parser) ReturnCommand() int {
	if p.LastNestInfo.Previous == nil || p.LastNestInfo.NestMode != NestLabel {
		p.ErrorAndExit("return: not in gosub")
	}

	p.CurrentLabelInfo = p.Script.GetLabelByAddress(p.LastNestInfo.NextScript)
	p.CurrentLine = p.Script.GetLineByAddress(p.LastNestInfo.NextScript)

	label := string(p.Script.ReadStr())
	if len(label) == 0 || label[0] != '*' {
		p.Script.SetCurrent(p.LastNestInfo.NextScript)
	} else {
		p.SetCurrentLabel(label[1:])
	}

	textgosubFlag := p.LastNestInfo.TextgosubFlag

	p.LastNestInfo = p.LastNestInfo.Previous
	p.LastNestInfo.Next = nil

	// 行尾返回时开启 pretext。
	if textgosubFlag && (p.TextgosubClickstrState&(ClickNewpage|ClickEol)) != 0 {
		p.LineEnterStatus = 0
		p.PageEnterStatus = 0
	}

	return RetContinue
}

// PretextgosubCommand 对应 pretextgosubCommand。
func (p *Parser) PretextgosubCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("pretextgosub: not in the define section")
	}
	label := string(p.Script.ReadStr())
	if len(label) > 0 {
		label = label[1:]
	}
	p.SetStr(&p.PretextgosubLabel, label, -1)

	return RetContinue
}

// PagetagCommand 对应 pagetagCommand。
func (p *Parser) PagetagCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("pagetag: not in the define section")
	}
	p.PagetagFlag = true

	return RetContinue
}

// NumaliasCommand 对应 numaliasCommand。
func (p *Parser) NumaliasCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("numalias: numalias: not in the define section")
	}
	saveBuf := string(p.Script.ReadLabel())
	no := p.Script.ReadInt()
	p.Script.AddNumAlias(saveBuf, no)

	return RetContinue
}

// NsadirCommand 对应 nsadirCommand。
func (p *Parser) NsadirCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("nsadir: not in the define section")
	}
	p.NsaPath = string(p.Script.ReadStr()) + "/"

	return RetContinue
}

// NsaCommand 对应 nsaCommand。
func (p *Parser) NsaCommand() int {
	if p.Script.IsName("ns2") {
		p.NsaOffset = 1
	} else if p.Script.IsName("ns3") {
		p.NsaOffset = 2
	}

	if p.Script.Reader != nil {
		_ = p.Script.Reader.Close()
	}
	var keyTable []byte
	if p.keyTableValid {
		keyTable = p.KeyTable[:]
	}
	p.Script.Reader = archive.NewNsaReader(p.NsaOffset, p.ArchivePath,
		archive.ArchiveTypeNsa|archive.ArchiveTypeNs2, keyTable)
	if err := p.Script.Reader.Open(p.NsaPath); err != nil {
		core.Logf(" *** failed to open nsa or ns2 archive, ignored.  ***")
	}

	return RetContinue
}

// NextCommand 对应 nextCommand。
func (p *Parser) NextCommand() int {
	if p.LastNestInfo.Previous == nil || p.LastNestInfo.NestMode != NestFor {
		p.ErrorAndExit("next: not in for loop\n")
	}

	var val int
	if !p.BreakFlag {
		val = p.Script.GetVariableData(p.LastNestInfo.VarNo).Num
		p.Script.SetNumVariable(p.LastNestInfo.VarNo, val+p.LastNestInfo.Step)
	}

	val = p.Script.GetVariableData(p.LastNestInfo.VarNo).Num

	if p.BreakFlag ||
		(p.LastNestInfo.Step > 0 && val > p.LastNestInfo.To) ||
		(p.LastNestInfo.Step < 0 && val < p.LastNestInfo.To) {
		p.BreakFlag = false
		p.LastNestInfo = p.LastNestInfo.Previous
		p.LastNestInfo.Next = nil
	} else {
		p.Script.SetCurrent(p.LastNestInfo.NextScript)
		p.CurrentLabelInfo = p.Script.GetLabelByAddress(p.LastNestInfo.NextScript)
		p.CurrentLine = p.Script.GetLineByAddress(p.LastNestInfo.NextScript)
	}

	return RetContinue
}

// MulCommand 对应 mulCommand。
func (p *Parser) MulCommand() int {
	val1 := p.Script.ReadInt()
	p.Script.PushVariable()

	val2 := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, val1*val2, 0)

	return RetContinue
}

// MovCommand 对应 movCommand。
func (p *Parser) MovCommand() int {
	count := 1

	sb := p.Script.GetStringBuffer()
	if p.Script.IsName("mov10") {
		count = 10
	} else if p.Script.IsName("movl") {
		count = -1 // 无限
	} else if len(sb) > 3 && sb[3] >= '3' && sb[3] <= '9' {
		count = int(sb[3] - '0')
	}

	p.Script.ReadVariable(false)

	typ := p.Script.CurrentVariable.Type
	if typ == VarInt || typ == VarArray {
		p.Script.PushVariable()
		loopFlag := p.Script.GetEndStatus()&EndComma != 0
		i := 0
		for (count == -1 || i < count) && loopFlag {
			no := p.Script.ReadInt()
			loopFlag = p.Script.GetEndStatus()&EndComma != 0
			p.Script.SetInt(&p.Script.PushedVariable, no, i)
			i++
		}
	} else if typ == VarStr {
		p.Script.PushVariable()
		buf := string(p.Script.ReadStr())
		p.SetStr(&p.Script.GetVariableData(p.Script.PushedVariable.VarNo).Str, buf, -1)
	} else {
		p.ErrorAndExit("mov: no variable")
	}

	return RetContinue
}

// Mode_wave_demoCommand 对应 mode_wave_demoCommand。
func (p *Parser) Mode_wave_demoCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("mode_wave_demo: not in the define section")
	}
	p.ModeWaveDemoFlag = true

	return RetContinue
}

// Mode_sayaCommand 对应 mode_sayaCommand。
func (p *Parser) Mode_sayaCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("mode_saya: not in the define section")
	}
	p.ModeSayaFlag = true

	return RetContinue
}

// Mode_extCommand 对应 mode_extCommand。
func (p *Parser) Mode_extCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("mode_ext: not in the define section")
	}
	p.ModeExtFlag = true

	return RetContinue
}

// ModCommand 对应 modCommand。
func (p *Parser) ModCommand() int {
	val1 := p.Script.ReadInt()
	p.Script.PushVariable()

	val2 := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, val1%val2, 0)

	return RetContinue
}

// MidCommand 对应 midCommand。
func (p *Parser) MidCommand() int {
	p.Script.ReadStr()
	if p.Script.CurrentVariable.Type != VarStr {
		p.ErrorAndExit("mid: no string variable")
	}
	no := p.Script.CurrentVariable.VarNo

	saveBuf := string(p.Script.ReadStr())
	start := p.Script.ReadInt()
	length := p.Script.ReadInt()

	vd := p.Script.GetVariableData(no)
	if start < 0 || start >= len(saveBuf) {
		vd.Str = ""
	} else {
		if length < 0 {
			length = 0
		}
		end := start + length
		if end > len(saveBuf) || end < start {
			end = len(saveBuf)
		}
		vd.Str = saveBuf[start:end]
	}

	return RetContinue
}

// MenusetwindowCommand 对应 menusetwindowCommand。
func (p *Parser) MenusetwindowCommand() int {
	// 原版此处清空 menu_font.ttf_font；本移植由宿主渲染字形，没有字体指针。
	p.MenuFont.FontSizeXY[0] = p.Script.ReadInt()
	p.MenuFont.FontSizeXY[1] = p.Script.ReadInt()
	p.MenuFont.PitchXY[0] = p.Script.ReadInt() + p.MenuFont.FontSizeXY[0]
	p.MenuFont.PitchXY[1] = p.Script.ReadInt() + p.MenuFont.FontSizeXY[1]
	p.MenuFont.IsBold = p.Script.ReadInt() != 0
	p.MenuFont.IsShadow = p.Script.ReadInt() != 0

	buf := string(p.Script.ReadStr())
	if len(buf) > 0 { // 这种情况下逗号可有可无
		p.ReadColor(&p.MenuFont.WindowColor, buf)
	} else {
		p.MenuFont.WindowColor = [3]uint8{0x99, 0x99, 0x99}
	}

	return RetContinue
}

// MenuselectvoiceCommand 对应 menuselectvoiceCommand。
func (p *Parser) MenuselectvoiceCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("menuselectvoice: not in the define section")
	}
	for i := 0; i < MenuselectvoiceNum; i++ {
		p.SetStr(&p.MenuselectvoiceFileNames[i], string(p.Script.ReadStr()), -1)
	}

	return RetContinue
}

// MenuselectcolorCommand 对应 menuselectcolorCommand。
func (p *Parser) MenuselectcolorCommand() int {
	p.ReadColor(&p.MenuFont.OnColor, string(p.Script.ReadStr()))
	p.ReadColor(&p.MenuFont.OffColor, string(p.Script.ReadStr()))
	p.ReadColor(&p.MenuFont.NoFileColor, string(p.Script.ReadStr()))

	return RetContinue
}

// MaxkaisoupageCommand 对应 maxkaisoupageCommand。
func (p *Parser) MaxkaisoupageCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("maxkaisoupage: not in the define section")
	}
	p.MaxPageList = p.Script.ReadInt() + 1

	return RetContinue
}

// LuasubCommand 对应 luasubCommand。
func (p *Parser) LuasubCommand() int {
	cmd := string(p.Script.ReadLabel())

	if len(cmd) > 0 && cmd[0] >= 'a' && cmd[0] <= 'z' {
		idx := int(cmd[0] - 'a')
		p.UserFuncHash[idx] = append(p.UserFuncHash[idx], UserFuncLUT{Command: cmd, LuaFlag: true})
	}

	return RetContinue
}

// LuacallCommand 对应 luacallCommand。
func (p *Parser) LuacallCommand() int {
	// Lua 回调的注册在 lua_bind.go；这里只消费参数。
	_ = p.Script.ReadLabel()

	return RetContinue
}

// LookbackspCommand 对应 lookbackspCommand。
func (p *Parser) LookbackspCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("lookbacksp: not in the define section")
	}
	for i := 0; i < 2; i++ {
		p.LookbackSp[i] = p.Script.ReadInt()
	}

	if p.FilelogFlag {
		p.Script.FindAndAddLog(&p.Script.LogInfo[FileLog], "uoncur.bmp", true)
		p.Script.FindAndAddLog(&p.Script.LogInfo[FileLog], "uoffcur.bmp", true)
		p.Script.FindAndAddLog(&p.Script.LogInfo[FileLog], "doncur.bmp", true)
		p.Script.FindAndAddLog(&p.Script.LogInfo[FileLog], "doffcur.bmp", true)
	}

	return RetContinue
}

// LookbackcolorCommand 对应 lookbackcolorCommand。
func (p *Parser) LookbackcolorCommand() int {
	p.ReadColor(&p.LookbackColor, string(p.Script.ReadStr()))

	return RetContinue
}

// LoadgosubCommand 对应 loadgosubCommand。
func (p *Parser) LoadgosubCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("loadgosub: not in the define section")
	}
	label := string(p.Script.ReadStr())
	if len(label) > 0 {
		label = label[1:]
	}
	p.SetStr(&p.LoadgosubLabel, label, -1)

	return RetContinue
}

// LinepageCommand 对应 linepageCommand。
func (p *Parser) LinepageCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("linepage: not in the define section")
	}
	if p.Script.IsName("linepage2") {
		p.LinepageMode = 2
		p.ClickstrLine = p.Script.ReadInt()
	} else {
		p.LinepageMode = 1
	}
	p.Script.SetLinepage(true)

	return RetContinue
}

// LenCommand 对应 lenCommand。
func (p *Parser) LenCommand() int {
	p.Script.ReadInt()
	p.Script.PushVariable()

	buf := string(p.Script.ReadStr())
	p.Script.SetInt(&p.Script.PushedVariable, len(buf), 0)

	return RetContinue
}

// LabellogCommand 对应 labellogCommand。
func (p *Parser) LabellogCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("labellog: not in the define section")
	}
	p.LabellogFlag = true
	p.ReadLog(&p.Script.LogInfo[LabelLog])

	return RetContinue
}

// KidokuskipCommand 对应 kidokuskipCommand。
func (p *Parser) KidokuskipCommand() int {
	p.KidokuskipFlag = true
	p.Script.LoadKidokuData()

	return RetContinue
}

// KidokumodeCommand 对应 kidokumodeCommand。
func (p *Parser) KidokumodeCommand() int {
	p.KidokumodeFlag = p.Script.ReadInt() == 1

	return RetContinue
}

// ItoaCommand 对应 itoaCommand。
func (p *Parser) ItoaCommand() int {
	itoa2Flag := p.Script.IsName("itoa2")

	p.Script.ReadVariable(false)
	if p.Script.CurrentVariable.Type != VarStr {
		p.ErrorAndExit("itoa: no string variable.")
	}
	no := p.Script.CurrentVariable.VarNo

	val := p.Script.ReadInt()

	valStr := strconv.Itoa(val)
	if itoa2Flag && !p.Script.ForceUTF8 {
		// 非 UTF-8 模式下原版 getStringFromInteger 输出全角数字（CP932）。
		digits := valStr
		var b []byte
		for i := 0; i < len(digits); i++ {
			if digits[i] == '-' {
				b = append(b, 0x81, 0x7c) // 全角减号
			} else {
				b = append(b, 0x82, 0x4f+digits[i]-'0')
			}
		}
		valStr = string(b)
	}
	p.SetStr(&p.Script.GetVariableData(no).Str, valStr, -1)

	return RetContinue
}

// IntlimitCommand 对应 intlimitCommand。
func (p *Parser) IntlimitCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("intlimit: not in the define section")
	}
	no := p.Script.ReadInt()

	vd := p.Script.GetVariableData(no)
	vd.NumLimitFlag = true
	vd.NumLimitLower = p.Script.ReadInt()
	vd.NumLimitUpper = p.Script.ReadInt()

	return RetContinue
}

// IncCommand 对应 incCommand。
func (p *Parser) IncCommand() int {
	val := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.CurrentVariable, val+1, 0)

	return RetContinue
}

// IfCommand 对应 ifCommand。
func (p *Parser) IfCommand() int {
	conditionStatus := 0 // 0 ... 无, 1 ... and, 2 ... or
	f := false
	conditionFlag := false

	ifFlag := true
	if p.Script.IsName("notif") {
		ifFlag = false
	}

	// evalOp 用同一套比较规则处理整数和字符串（字符串把 strcmp 结果与 0 比较）。
	evalOp := func(op, left, right int) bool {
		c0 := pcScriptByteAt(&p.Script, op)
		c1 := pcScriptByteAt(&p.Script, op+1)
		switch {
		case c0 == '>' && c1 == '=':
			return left >= right
		case c0 == '<' && c1 == '=':
			return left <= right
		case c0 == '=' && c1 == '=':
			return left == right
		case c0 == '!' && c1 == '=':
			return left != right
		case c0 == '<' && c1 == '>':
			return left != right
		case c0 == '<':
			return left < right
		case c0 == '>':
			return left > right
		case c0 == '=':
			return left == right
		}
		return false
	}
	advanceOp := func(op int) int {
		c0 := pcScriptByteAt(&p.Script, op)
		c1 := pcScriptByteAt(&p.Script, op+1)
		if (c0 == '>' && c1 == '=') || (c0 == '<' && c1 == '=') ||
			(c0 == '=' && c1 == '=') || (c0 == '!' && c1 == '=') ||
			(c0 == '<' && c1 == '>') {
			return op + 2
		}
		if c0 == '<' || c0 == '>' || c0 == '=' {
			return op + 1
		}
		return op
	}

	for {
		if p.Script.CompareString("fchk") {
			p.Script.ReadLabel()
			buf := string(p.Script.ReadStr())
			f = p.Script.FindAndAddLog(&p.Script.LogInfo[FileLog], buf, false) != nil
		} else if p.Script.CompareString("lchk") {
			p.Script.ReadLabel()
			buf := string(p.Script.ReadStr())
			if len(buf) > 0 {
				buf = buf[1:]
			}
			f = p.Script.FindAndAddLog(&p.Script.LogInfo[LabelLog], buf, false) != nil
		} else {
			posBefore := p.Script.NextScript
			no := p.Script.ReadInt()
			typ := p.Script.CurrentVariable.Type
			if typ&VarInt != 0 || typ&VarArray != 0 {
				leftValue := no

				op := p.Script.NextScript
				p.Script.SetCurrent(advanceOp(op))

				rightValue := p.Script.ReadInt()
				f = evalOp(op, leftValue, rightValue)
			} else {
				p.Script.SetCurrent(posBefore)
				saveBuf := string(p.Script.ReadStr())

				op := p.Script.NextScript
				p.Script.SetCurrent(advanceOp(op))

				buf := string(p.Script.ReadStr())
				f = evalOp(op, strings.Compare(saveBuf, buf), 0)
			}
		}

		if !ifFlag {
			f = !f
		}
		conditionFlag = conditionFlag || f
		op := p.Script.NextScript
		c0 := pcScriptByteAt(&p.Script, op)
		if c0 == '|' {
			if conditionStatus == 1 {
				p.ErrorAndExit("if: using & and | at the same time is not supported.")
			}
			for pcScriptByteAt(&p.Script, op) == '|' {
				op++
			}
			p.Script.SetCurrent(op)
			conditionStatus = 2
			continue
		}

		if (conditionStatus == 2 && !conditionFlag) || (conditionStatus != 2 && !f) {
			return RetSkipLine
		}

		if c0 == '&' {
			if conditionStatus == 2 {
				p.ErrorAndExit("if: using & and | at the same time is not supported.")
			}
			for pcScriptByteAt(&p.Script, op) == '&' {
				op++
			}
			p.Script.SetCurrent(op)
			conditionStatus = 1
			continue
		}
		break
	}

	// 执行命令。
	return RetContinue
}

// HumanzCommand 对应 humanzCommand。
func (p *Parser) HumanzCommand() int {
	p.ZOrder = p.Script.ReadInt()

	return RetContinue
}

// GotoCommand 对应 gotoCommand。
func (p *Parser) GotoCommand() int {
	label := string(p.Script.ReadStr())
	if len(label) > 0 {
		label = label[1:]
	}
	p.SetCurrentLabel(label)

	return RetContinue
}

// GosubReal 对应 gosubReal。
func (p *Parser) GosubReal(label string, nextScript int, textgosubFlag bool) {
	p.LastNestInfo.Next = &NestInfo{Previous: p.LastNestInfo}

	p.LastNestInfo = p.LastNestInfo.Next
	p.LastNestInfo.NextScript = nextScript
	p.LastNestInfo.TextgosubFlag = textgosubFlag

	p.SetCurrentLabel(label)
}

// GosubCommand 对应 gosubCommand。
func (p *Parser) GosubCommand() int {
	buf := string(p.Script.ReadStr())
	if len(buf) > 0 {
		buf = buf[1:]
	}
	p.GosubReal(buf, p.Script.NextScript, false)

	return RetContinue
}

// GlobalonCommand 对应 globalonCommand。
func (p *Parser) GlobalonCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("globalon: not in the define section")
	}
	p.GlobalonFlag = true

	return RetContinue
}

// GetparamCommand 对应 getparamCommand。
func (p *Parser) GetparamCommand() int {
	if p.LastNestInfo.Previous == nil || p.LastNestInfo.NestMode != NestLabel {
		p.ErrorAndExit("getparam: not in a subroutine")
	}

	getparam2Flag := p.Script.IsName("getparam2")

	var endStatus, endStatus2 int
	for {
		p.Script.ReadVariable(false)
		endStatus2 = p.Script.GetEndStatus()

		p.Script.PushVariable()

		p.Script.PushCurrent(p.LastNestInfo.NextScript)

		typ := p.Script.PushedVariable.Type
		if typ&VarPtr != 0 {
			p.Script.ReadVariable(false)
			p.Script.SetInt(&p.Script.PushedVariable, p.Script.CurrentVariable.VarNo, 0)
		} else if typ&(VarInt|VarArray) != 0 {
			p.Script.SetInt(&p.Script.PushedVariable, p.Script.ReadInt(), 0)
		} else if typ&VarStr != 0 {
			buf := string(p.Script.ReadStr())
			p.SetStr(&p.Script.GetVariableData(p.Script.PushedVariable.VarNo).Str, buf, -1)
		}

		endStatus = p.Script.GetEndStatus()

		p.LastNestInfo.NextScript = p.Script.NextScript
		p.Script.PopCurrent()

		if endStatus&EndComma == 0 {
			break
		}
	}

	if getparam2Flag {
		for endStatus2&EndComma != 0 {
			p.Script.ReadVariable(false)
			endStatus2 = p.Script.GetEndStatus()

			typ := p.Script.CurrentVariable.Type
			if typ&VarPtr != 0 {
				p.Script.SetInt(&p.Script.CurrentVariable, 0, 0)
			} else if typ&(VarInt|VarArray) != 0 {
				p.Script.SetInt(&p.Script.CurrentVariable, 0, 0)
			} else if typ&VarStr != 0 {
				p.SetStr(&p.Script.GetVariableData(p.Script.CurrentVariable.VarNo).Str, "", -1)
			}
		}
	}

	return RetContinue
}

// ForCommand 对应 forCommand。
func (p *Parser) ForCommand() int {
	p.LastNestInfo.Next = &NestInfo{Previous: p.LastNestInfo}

	p.LastNestInfo = p.LastNestInfo.Next
	p.LastNestInfo.NestMode = NestFor

	p.Script.ReadVariable(false)
	if p.Script.CurrentVariable.Type != VarInt {
		p.ErrorAndExit("for: no integer variable.")
	}

	p.LastNestInfo.VarNo = p.Script.CurrentVariable.VarNo

	p.Script.PushVariable()

	if !p.Script.CompareString("=") {
		p.ErrorAndExit("for: missing '='")
	}

	p.Script.SetCurrent(p.Script.NextScript + 1)
	from := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, from, 0)

	if !p.Script.CompareString("to") {
		p.ErrorAndExit("for: missing 'to'")
	}

	p.Script.ReadLabel()

	p.LastNestInfo.To = p.Script.ReadInt()

	if p.Script.CompareString("step") {
		p.Script.ReadLabel()
		p.LastNestInfo.Step = p.Script.ReadInt()
	} else {
		p.LastNestInfo.Step = 1
	}

	if (p.LastNestInfo.Step > 0 && from > p.LastNestInfo.To) ||
		(p.LastNestInfo.Step < 0 && from < p.LastNestInfo.To) {
		p.BreakFlag = true
	} else {
		p.BreakFlag = false
	}

	// 记录循环体起点。
	p.LastNestInfo.NextScript = p.Script.NextScript

	return RetContinue
}

// FilelogCommand 对应 filelogCommand。
func (p *Parser) FilelogCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("filelog: not in the define section")
	}
	p.FilelogFlag = true
	p.ReadLog(&p.Script.LogInfo[FileLog])

	return RetContinue
}

// EnglishCommand 对应 englishCommand。
func (p *Parser) EnglishCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("english: not in the define section.")
	}
	p.Script.SetEnglishMode(true)

	return RetContinue
}

// EffectcutCommand 对应 effectcutCommand。
func (p *Parser) EffectcutCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("effectcut: not in the define section.")
	}
	p.EffectCutFlag = true

	return RetContinue
}

// EffectblankCommand 对应 effectblankCommand。
func (p *Parser) EffectblankCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("effectblank: not in the define section")
	}
	p.EffectBlank = p.Script.ReadInt()

	return RetContinue
}

// EffectskipCommand 对应 effectskipCommand。
func (p *Parser) EffectskipCommand() int {
	p.EffectSkipFlag = p.Script.ReadInt()

	return RetContinue
}

// EffectCommand 对应 effectCommand。
func (p *Parser) EffectCommand() int {
	var elink *EffectLink

	if p.Script.IsName("windoweffect") {
		elink = &p.WindowEffect
	} else {
		if p.CurrentMode != DefineMode {
			p.ErrorAndExit("effect: not in the define section")
		}

		elink = &EffectLink{}
		elink.No = p.Script.ReadInt()
		if elink.No < 2 || elink.No > 255 {
			p.ErrorAndExit("effect: effect number out of range")
		}

		p.LastEffectLink.Next = elink
		p.LastEffectLink = elink
	}

	p.ReadEffect(elink)

	return RetContinue
}

// DivCommand 对应 divCommand。
func (p *Parser) DivCommand() int {
	val1 := p.Script.ReadInt()
	p.Script.PushVariable()

	val2 := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, val1/val2, 0)

	return RetContinue
}

// DimCommand 对应 dimCommand。
func (p *Parser) DimCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("dim: not in the define section")
	}
	p.Script.DeclareDim()

	return RetContinue
}

// DefvoicevolCommand 对应 defvoicevolCommand。
func (p *Parser) DefvoicevolCommand() int {
	p.VoiceVolume = p.Script.ReadInt()

	return RetContinue
}

// DefsubCommand 对应 defsubCommand。
func (p *Parser) DefsubCommand() int {
	cmd := string(p.Script.ReadLabel())

	if len(cmd) > 0 && cmd[0] >= 'a' && cmd[0] <= 'z' {
		idx := int(cmd[0] - 'a')
		p.UserFuncHash[idx] = append(p.UserFuncHash[idx], UserFuncLUT{Command: cmd})
	}

	return RetContinue
}

// DefsevolCommand 对应 defsevolCommand。
func (p *Parser) DefsevolCommand() int {
	p.SeVolume = p.Script.ReadInt()

	return RetContinue
}

// Defmp3volCommand 对应 defmp3volCommand。
func (p *Parser) Defmp3volCommand() int {
	p.MusicVolume = p.Script.ReadInt()

	return RetContinue
}

// DefaultspeedCommand 对应 defaultspeedCommand。
func (p *Parser) DefaultspeedCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("defaultspeed: not in the define section")
	}
	for i := 0; i < 3; i++ {
		p.DefaultTextSpeed[i] = p.Script.ReadInt()
	}

	return RetContinue
}

// DefaultfontCommand 对应 defaultfontCommand。
func (p *Parser) DefaultfontCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("defaultfont: not in the define section")
	}
	p.SetStr(&p.DefaultEnvFont, string(p.Script.ReadStr()), -1)

	return RetContinue
}

// DecCommand 对应 decCommand。
func (p *Parser) DecCommand() int {
	val := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.CurrentVariable, val-1, 0)

	return RetContinue
}

// DateCommand 对应 dateCommand。
func (p *Parser) DateCommand() int {
	now := time.Now()

	p.Script.ReadInt()
	p.Script.SetInt(&p.Script.CurrentVariable, now.Year()%100, 0)

	p.Script.ReadInt()
	p.Script.SetInt(&p.Script.CurrentVariable, int(now.Month()), 0)

	p.Script.ReadInt()
	p.Script.SetInt(&p.Script.CurrentVariable, now.Day(), 0)

	return RetContinue
}

// CosCommand 对应 cosCommand。
func (p *Parser) CosCommand() int {
	p.Script.ReadInt()
	p.Script.PushVariable()

	val := p.Script.ReadInt()
	p.Script.SetInt(&p.Script.PushedVariable, int(math.Cos(math.Pi*float64(val)/180.0)*1000.0), 0)

	return RetContinue
}

// CmpCommand 对应 cmpCommand。
func (p *Parser) CmpCommand() int {
	p.Script.ReadInt()
	p.Script.PushVariable()

	saveBuf := string(p.Script.ReadStr())
	buf := string(p.Script.ReadStr())

	p.Script.SetInt(&p.Script.PushedVariable, strings.Compare(saveBuf, buf), 0)

	return RetContinue
}

// ClickvoiceCommand 对应 clickvoiceCommand。
func (p *Parser) ClickvoiceCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("clickvoice: not in the define section")
	}
	for i := 0; i < ClickvoiceNum; i++ {
		p.SetStr(&p.ClickvoiceFileNames[i], string(p.Script.ReadStr()), -1)
	}

	return RetContinue
}

// ClickstrCommand 对应 clickstrCommand。
func (p *Parser) ClickstrCommand() int {
	buf := string(p.Script.ReadStr())

	p.ClickstrLine = p.Script.ReadInt()

	p.Script.SetClickstr(buf)

	return RetContinue
}

// BreakCommand 对应 breakCommand。
func (p *Parser) BreakCommand() int {
	if p.LastNestInfo.Previous == nil || p.LastNestInfo.NestMode != NestFor {
		p.ErrorAndExit("break: not in for loop\n")
	}

	next := p.Script.NextScript
	if pcScriptByteAt(&p.Script, next) == '*' {
		p.LastNestInfo = p.LastNestInfo.Previous
		p.LastNestInfo.Next = nil

		label := string(p.Script.ReadStr())
		if len(label) > 0 {
			label = label[1:]
		}
		p.SetCurrentLabel(label)
	} else {
		p.BreakFlag = true
	}

	return RetContinue
}

// AutosaveoffCommand 对应 autosaveoffCommand。
func (p *Parser) AutosaveoffCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("autosaveoff: not in the define section")
	}
	p.AutosaveoffFlag = true

	return RetContinue
}

// AtoiCommand 对应 atoiCommand。
func (p *Parser) AtoiCommand() int {
	p.Script.ReadInt()
	p.Script.PushVariable()

	buf := string(p.Script.ReadStr())

	// C atoi：跳过空白、可选符号、读取连续数字，遇到非数字停止。
	i := 0
	for i < len(buf) && (buf[i] == ' ' || buf[i] == '\t' || buf[i] == '\n' || buf[i] == '\r') {
		i++
	}
	sign := 1
	if i < len(buf) && (buf[i] == '+' || buf[i] == '-') {
		if buf[i] == '-' {
			sign = -1
		}
		i++
	}
	val := 0
	for i < len(buf) && buf[i] >= '0' && buf[i] <= '9' {
		val = val*10 + int(buf[i]-'0')
		i++
	}
	val *= sign

	p.Script.SetInt(&p.Script.PushedVariable, val, 0)

	return RetContinue
}

// ArcCommand 对应 arcCommand。
func (p *Parser) ArcCommand() int {
	buf := string(p.Script.ReadStr())
	if i := strings.IndexByte(buf, '|'); i >= 0 {
		buf = buf[:i]
	}

	var keyTable []byte
	if p.keyTableValid {
		keyTable = p.KeyTable[:]
	}

	switch p.Script.Reader.ArchiveName() {
	case "direct":
		if p.Script.Reader != nil {
			_ = p.Script.Reader.Close()
		}
		p.Script.Reader = archive.NewSarReader(p.ArchivePath, keyTable)
		if err := p.Script.Reader.Open(buf); err != nil {
			core.Logf(" *** failed to open archive %s, ignored.  ***", buf)
		}
	case "sar":
		if err := p.Script.Reader.Open(buf); err != nil {
			core.Logf(" *** failed to open archive %s, ignored.  ***", buf)
		}
	}
	// nsa 命令之后的 arc 命令直接跳过。

	return RetContinue
}

// AddkinsokuCommand 对应 addkinsokuCommand。
func (p *Parser) AddkinsokuCommand() int {
	if p.CurrentMode != DefineMode {
		p.ErrorAndExit("addkinsoku: not in the define section")
	}
	start := string(p.Script.ReadStr())
	end := string(p.Script.ReadStr())
	p.SetKinsoku(start, end, true)

	return RetContinue
}

// AddCommand 对应 addCommand。
func (p *Parser) AddCommand() int {
	p.Script.ReadVariable(false)

	typ := p.Script.CurrentVariable.Type
	if typ == VarInt || typ == VarArray {
		val := p.Script.GetIntVariable(&p.Script.CurrentVariable)
		p.Script.PushVariable()

		p.Script.SetInt(&p.Script.PushedVariable, val+p.Script.ReadInt(), 0)
	} else if typ == VarStr {
		no := p.Script.CurrentVariable.VarNo

		buf := string(p.Script.ReadStr())
		vd := p.Script.GetVariableData(no)
		vd.Str = vd.Str + buf
	} else {
		p.ErrorAndExit("add: no variable.")
	}

	return RetContinue
}

// pcScriptByteAt 返回剧本缓冲区 pos 处的字节；越界当作 C 字符串结尾 0。
func pcScriptByteAt(s *Script, pos int) byte {
	if pos < 0 || pos >= len(s.ScriptBuffer) {
		return 0
	}
	return s.ScriptBuffer[pos]
}
