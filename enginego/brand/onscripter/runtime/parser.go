package runtime

import (
	"os"
	"strconv"

	"kizuna/enginego/brand/onscripter/archive"
	"kizuna/enginego/core"
)

// 本文件是 ScriptParser.cpp 的移植：定义段解析、页面缓冲、
// 存读档字节流、文件名/按键表与禁则处理。

const (
	versionStr1 = "ONScripter"
	versionStr2 = "Copyright (C) 2001-2019 Studio O.G.A. All Rights Reserved.\n          (C) 2014-2019 jh10001"
)

// Reset 对应 ScriptParser::reset。
func (p *Parser) Reset() {
	for i := range p.UserFuncHash {
		p.UserFuncHash[i] = nil
	}
	p.NsaPath = ""

	p.GlobalonFlag = false
	p.LabellogFlag = false
	p.FilelogFlag = false
	p.KidokuskipFlag = false
	p.KidokumodeFlag = true
	p.AutosaveoffFlag = false

	p.RmodeFlag = true
	p.WindowbackFlag = false
	p.UsewheelFlag = false
	p.UseescspcFlag = false
	p.ModeWaveDemoFlag = false
	p.ModeSayaFlag = false
	p.ModeExtFlag = false
	p.SentenceFont.RubyOnFlag = false
	p.ZenkakkoFlag = false
	p.PagetagFlag = false
	p.WindowchipSpriteNo = -1
	p.StringBufferOffset = 0

	p.BreakFlag = false
	p.TransMode = TransTopLeft

	p.VersionStr = versionStr1 + "\n" + versionStr2 + "\n"
	p.ZOrder = 499

	p.TextgosubLabel = ""
	p.PretextgosubLabel = ""
	p.PretextBuf = ""
	p.LoadgosubLabel = ""
	p.TextgosubClickstrState = ClickNone

	p.LookbackSp[0], p.LookbackSp[1] = -1, -1
	p.LookbackColor = [3]uint8{0xff, 0xff, 0x00}

	p.SaveMenuName = "＜save＞"
	p.LoadMenuName = "＜load＞"
	p.SaveItemName = "data"
	p.NumSaveFile = 9

	p.SentenceFont.Reset()
	p.MenuFont.Reset()
	p.RubyFont.Reset()
	p.DialogFont.Reset()
	p.CurrentFont = &p.SentenceFont
	p.ShadeDistance[0], p.ShadeDistance[1] = 1, 1

	p.DefaultTextSpeed = [3]int{DefaultTextSpeedLow, DefaultTextSpeedMiddle, DefaultTextSpeedHigh}
	p.MaxPageList = MaxPageList + 1
	p.NumCharsInSentence = 0
	p.PageList = nil
	p.StartPage, p.CurrentPage = nil, nil

	p.ClickstrLine = 0
	p.ClickstrState = ClickNone
	p.LinepageMode = 0
	p.EnglishMode = false

	p.ClickvoiceFileNames = [ClickvoiceNum]string{}
	p.SelectvoiceFileNames = [SelectvoiceNum]string{}
	p.MenuselectvoiceFileNames = [MenuselectvoiceNum]string{}

	p.MenuFont.FontSizeXY = [2]int{DefaultFontSize, DefaultFontSize}
	p.MenuFont.TopXY = [2]int{0, 16}
	p.MenuFont.NumXY = [2]int{32, 23}
	p.MenuFont.PitchXY = [2]int{p.MenuFont.FontSizeXY[0], 2 + p.MenuFont.FontSizeXY[1]}
	p.MenuFont.WindowColor = [3]uint8{0xcc, 0xcc, 0xcc}

	p.RootRMenuLink = RMenuLink{}
	p.RMenuLinkNum = 0
	p.RMenuLinkWidth = 0

	p.DialogFont.FontSizeXY = [2]int{DefaultDialogFontSize, DefaultDialogFontSize}
	p.DialogFont.PitchXY = [2]int{p.DialogFont.FontSizeXY[0], 2 + p.DialogFont.FontSizeXY[1]}
	p.DialogFont.IsBold = false
	p.DialogFont.IsShadow = false

	p.EffectBlank = 10
	p.EffectSkipFlag = 1
	p.EffectCutFlag = false

	p.WindowEffect = EffectLink{Effect: 1, Duration: 0}
	p.RootEffectLink = EffectLink{No: 0, Effect: 0, Duration: 0}
	p.LastEffectLink = &p.RootEffectLink

	p.CurrentMode = DefineMode
}

// OpenScript 对应 ScriptParser::openScript：先尝试 NSA/NS2，失败退回松散文件。
func (p *Parser) OpenScript() int {
	var keyTable []byte
	if p.keyTableValid {
		keyTable = p.KeyTable[:]
	}
	p.Script.Reader = archive.NewNsaReader(0, p.ArchivePath, archive.ArchiveTypeNs2, keyTable)
	if err := p.Script.Reader.Open(p.NsaPath); err != nil {
		direct := archive.NewDirectReader(p.ArchivePath, keyTable)
		_ = direct.Open("")
		p.Script.Reader = direct
	}
	if err := p.Script.OpenScript(p.ArchivePath); err != nil {
		_ = p.Script.Reader.Close()
		p.Script.Reader = nil
		core.Logf("onscripter: read script: %v", err)
		return -1
	}
	p.Script.DetectCoding()
	p.ScreenWidth = p.Script.ScreenWidth
	p.ScreenHeight = p.Script.ScreenHeight
	return 0
}

// ConvHexToDec 十六进制字符转数值。
func (p *Parser) ConvHexToDec(ch byte) uint8 {
	switch {
	case ch >= '0' && ch <= '9':
		return ch - '0'
	case ch >= 'a' && ch <= 'f':
		return ch - 'a' + 10
	case ch >= 'A' && ch <= 'F':
		return ch - 'A' + 10
	}
	p.ErrorAndExit("convHexToDec: not valid character for color.")
	return 0
}

// ReadColor 解析 #RRGGBB。
func (p *Parser) ReadColor(color *[3]uint8, buf string) {
	if len(buf) < 7 || buf[0] != '#' {
		p.ErrorAndExit("readColor: no preceding #.")
		return
	}
	color[0] = p.ConvHexToDec(buf[1])<<4 | p.ConvHexToDec(buf[2])
	color[1] = p.ConvHexToDec(buf[3])<<4 | p.ConvHexToDec(buf[4])
	color[2] = p.ConvHexToDec(buf[5])<<4 | p.ConvHexToDec(buf[6])
}

// DeleteRMenuLink 清空右键菜单项。
func (p *Parser) DeleteRMenuLink() {
	p.RootRMenuLink.Next = nil
	p.RMenuLinkNum = 0
	p.RMenuLinkWidth = 0
}

// GetSystemCallNo 把 rmenu 的系统名映射成编号。
func (p *Parser) GetSystemCallNo(buffer string) int {
	switch buffer {
	case "skip":
		return SystemSkip
	case "reset":
		return SystemReset
	case "save":
		return SystemSave
	case "load":
		return SystemLoad
	case "lookback":
		return SystemLookback
	case "windowerase":
		return SystemWindowerase
	case "rmenu":
		return SystemMenu
	case "automode":
		return SystemAutomode
	case "end":
		return SystemEnd
	}
	core.Logf("Unsupported system call %s", buffer)
	return -1
}

// SaveGlovalData 保存全局变量区。
func (p *Parser) SaveGlovalData() {
	if !p.GlobalonFlag {
		return
	}
	p.FileIOBufPtr = 0
	p.WriteVariables(p.Script.GlobalVariableBorder, p.Script.VariableRange, false)
	p.AllocFileIOBuf()
	p.WriteVariables(p.Script.GlobalVariableBorder, p.Script.VariableRange, true)
	if p.SaveFileIOBuf("gloval.sav", 0, "") != 0 {
		p.ErrorAndExit("can't open gloval.sav for writing.")
	}
}

// AllocFileIOBuf 准备一次序列化：先按已统计的长度扩容，然后把写指针归零。
func (p *Parser) AllocFileIOBuf() {
	if p.FileIOBufPtr > p.FileIOBufLen {
		p.FileIOBufLen = p.FileIOBufPtr
		p.FileIOBuf = make([]byte, p.FileIOBufLen)
		p.SaveDataBuf = make([]byte, p.FileIOBufLen)
		copy(p.SaveDataBuf, p.FileIOBuf[:p.SaveDataLen])
	}
	p.FileIOBufPtr = 0
}

// SaveFileIOBuf 把 FileIOBuf 写到文件；savestr 非空时按原版追加 "str"*。
func (p *Parser) SaveFileIOBuf(filename string, offset int, savestr string) int {
	useSaveDir := filename != "envdata"
	fp, err := p.Script.Fopen(filename, "wb", useSaveDir)
	if err != nil {
		return -1
	}
	end := p.FileIOBufPtr
	if end > len(p.FileIOBuf) {
		end = len(p.FileIOBuf)
	}
	n, _ := fp.Write(p.FileIOBuf[offset:end])
	if savestr != "" {
		fp.Write([]byte{'"'})
		fp.Write([]byte(savestr))
		fp.Write([]byte{'"', '*'})
	}
	fp.Close()
	if n != end-offset {
		return -2
	}
	return 0
}

// LoadFileIOBuf 读入整个文件并返回长度。
func (p *Parser) LoadFileIOBuf(filename string) int {
	useSaveDir := filename != "envdata"
	fp, err := p.Script.Fopen(filename, "rb", useSaveDir)
	if err != nil {
		return 0
	}
	defer fp.Close()
	st, err := fp.Stat()
	if err != nil {
		return 0
	}
	p.FileIOBufPtr = int(st.Size())
	p.AllocFileIOBuf()
	n, _ := fp.Read(p.FileIOBuf)
	p.FileIOBufPtr = 0
	return n
}

// WriteChar 序列化一个字节；outputFlag 为假时只推进指针。
func (p *Parser) WriteChar(c byte, outputFlag bool) {
	if outputFlag {
		if p.FileIOBufPtr < len(p.FileIOBuf) {
			p.FileIOBuf[p.FileIOBufPtr] = c
		}
	}
	p.FileIOBufPtr++
}

// ReadChar 反序列化一个字节。
func (p *Parser) ReadChar() byte {
	if p.FileIOBufPtr >= p.FileIOBufLen || p.FileIOBufPtr >= len(p.FileIOBuf) {
		return 0
	}
	ch := p.FileIOBuf[p.FileIOBufPtr]
	p.FileIOBufPtr++
	return ch
}

// WriteInt 小端序写 32 位整数。
func (p *Parser) WriteInt(i int, outputFlag bool) {
	if outputFlag {
		for k := 0; k < 4; k++ {
			if p.FileIOBufPtr < len(p.FileIOBuf) {
				p.FileIOBuf[p.FileIOBufPtr] = byte(i >> (8 * k))
			}
			p.FileIOBufPtr++
		}
		return
	}
	p.FileIOBufPtr += 4
}

// ReadInt 小端序读 32 位整数。
func (p *Parser) ReadInt() int {
	if p.FileIOBufPtr+3 >= p.FileIOBufLen || p.FileIOBufPtr+3 >= len(p.FileIOBuf) {
		return 0
	}
	b := p.FileIOBuf[p.FileIOBufPtr:]
	v := int(b[3])<<24 | int(b[2])<<16 | int(b[1])<<8 | int(b[0])
	p.FileIOBufPtr += 4
	return v
}

// WriteStr 写以 0 结尾的字符串。
func (p *Parser) WriteStr(s string, outputFlag bool) {
	if s != "" {
		if outputFlag {
			copy(p.FileIOBuf[p.FileIOBufPtr:], s)
		}
		p.FileIOBufPtr += len(s)
	}
	p.WriteChar(0, outputFlag)
}

// ReadStr 读以 0 结尾的字符串。
func (p *Parser) ReadStr(dst *string) {
	counter := 0
	for p.FileIOBufPtr+counter < p.FileIOBufLen && p.FileIOBufPtr+counter < len(p.FileIOBuf) {
		c := p.FileIOBuf[p.FileIOBufPtr+counter]
		counter++
		if c == 0 {
			break
		}
	}
	*dst = ""
	if counter > 1 {
		*dst = string(p.FileIOBuf[p.FileIOBufPtr : p.FileIOBufPtr+counter-1])
	}
	p.FileIOBufPtr += counter
}

// WriteVariables 序列化 [from,to) 的变量。
func (p *Parser) WriteVariables(from, to int, outputFlag bool) {
	for i := from; i < to; i++ {
		vd := p.Script.GetVariableData(i)
		p.WriteInt(vd.Num, outputFlag)
		p.WriteStr(vd.Str, outputFlag)
	}
}

// ReadVariables 反序列化 [from,to) 的变量。
func (p *Parser) ReadVariables(from, to int) {
	for i := from; i < to; i++ {
		vd := p.Script.GetVariableData(i)
		vd.Num = p.ReadInt()
		p.ReadStr(&vd.Str)
	}
}

// WriteArrayVariable 序列化所有数组变量。
func (p *Parser) WriteArrayVariable(outputFlag bool) {
	for av := p.Script.GetRootArrayVariable(); av != nil; av = av.Next {
		for i := 0; i < av.TotalSize(); i++ {
			ch := uint32(av.Data[i])
			if outputFlag {
				p.FileIOBuf[p.FileIOBufPtr] = byte(ch)
				p.FileIOBuf[p.FileIOBufPtr+1] = byte(ch >> 8)
				p.FileIOBuf[p.FileIOBufPtr+2] = byte(ch >> 16)
				p.FileIOBuf[p.FileIOBufPtr+3] = byte(ch >> 24)
			}
			p.FileIOBufPtr += 4
		}
	}
}

// ReadArrayVariable 反序列化所有数组变量。
func (p *Parser) ReadArrayVariable() {
	for av := p.Script.GetRootArrayVariable(); av != nil; av = av.Next {
		for i := 0; i < av.TotalSize(); i++ {
			if p.FileIOBufPtr+3 >= p.FileIOBufLen {
				return
			}
			av.Data[i] = int(p.FileIOBuf[p.FileIOBufPtr]) |
				int(p.FileIOBuf[p.FileIOBufPtr+1])<<8 |
				int(p.FileIOBuf[p.FileIOBufPtr+2])<<16 |
				int(p.FileIOBuf[p.FileIOBufPtr+3])<<24
			p.FileIOBufPtr += 4
		}
	}
}

// WriteLog 序列化标签/文件访问日志（名字异或 0x84 后存成 quoted 行）。
func (p *Parser) WriteLog(info *LogInfo) {
	p.FileIOBufPtr = 0
	outputFlag := false
	for n := 0; n < 2; n++ {
		p.WriteString(strconv.Itoa(info.NumLogs), outputFlag)
		p.WriteChar(0x0a, outputFlag)
		cur := info.RootLog.Next
		for i := 0; i < info.NumLogs && cur != nil; i++ {
			p.WriteChar('"', outputFlag)
			for j := 0; j < len(cur.Name); j++ {
				p.WriteChar(cur.Name[j]^0x84, outputFlag)
			}
			p.WriteChar('"', outputFlag)
			cur = cur.Next
		}
		if n == 1 {
			break
		}
		p.AllocFileIOBuf()
		outputFlag = true
	}
	if p.SaveFileIOBuf(info.Filename, 0, "") != 0 {
		core.Logf("can't write %s", info.Filename)
		panic(&FatalError{Message: "can't write " + info.Filename})
	}
}

// WriteString 是 WriteLog 的内部辅助。
func (p *Parser) WriteString(s string, outputFlag bool) {
	for i := 0; i < len(s); i++ {
		p.WriteChar(s[i], outputFlag)
	}
}

// ReadLog 反序列化日志。
func (p *Parser) ReadLog(info *LogInfo) {
	p.Script.ResetLog(info)
	if p.LoadFileIOBuf(info.Filename) > 0 {
		count := 0
		for {
			ch := p.ReadChar()
			if ch == 0x0a {
				break
			}
			count = count*10 + int(ch) - '0'
		}
		for i := 0; i < count; i++ {
			p.ReadChar()
			var buf []byte
			for {
				ch := p.ReadChar()
				if ch == '"' {
					break
				}
				buf = append(buf, ch^0x84)
			}
			p.Script.FindAndAddLog(info, string(buf), true)
		}
	}
}

// ErrorAndExit 对应 ScriptParser::errorAndExit：记录位置后终止解析。
func (p *Parser) ErrorAndExit(str string) {
	p.ErrorAndExitReason(str, "")
}

// ErrorAndExitReason 带原因版本的 ErrorAndExit。
func (p *Parser) ErrorAndExitReason(str, reason string) {
	if reason != "" {
		core.Logf(" *** Parse error at %s:%d [%s]; %s ***", p.CurrentLabelInfo.Name, p.CurrentLine, str, reason)
	} else {
		core.Logf(" *** Parse error at %s:%d [%s] ***", p.CurrentLabelInfo.Name, p.CurrentLine, str)
	}
	panic(&FatalError{Message: "parse error: " + str})
}

// DeleteNestInfo 清空 gosub/for 嵌套栈。
func (p *Parser) DeleteNestInfo() {
	p.RootNestInfo.Next = nil
	p.LastNestInfo = &p.RootNestInfo
}

// SetStr 对应 setStr：Go 里字符串是值，num>=0 时按字节截断。
func (p *Parser) SetStr(dst *string, src string, num int) {
	if num >= 0 && len(src) > num {
		src = src[:num]
	}
	*dst = src
}

// SetCurrentLabel 定位到标签。
func (p *Parser) SetCurrentLabel(label string) {
	p.CurrentLabelInfo = p.Script.LookupLabel(label)
	p.CurrentLine = p.Script.GetLineByAddress(p.CurrentLabelInfo.StartAddress)
	p.Script.SetCurrent(p.CurrentLabelInfo.StartAddress)
}

// ReadToken 读一个 token，并处理 linepage 模式插入的点击等待。
func (p *Parser) ReadToken() {
	p.Script.ReadToken()
	p.StringBufferOffset = 0
	if p.Script.IsText() && p.LinepageMode > 0 {
		ch := byte('@')
		if p.LinepageMode == 1 || p.SentenceFont.GetRemainingLine() <= p.ClickstrLine {
			ch = '\\'
		}
		buf := p.Script.StringBuffer
		if len(buf) > 0 && buf[len(buf)-1] == 0x0a {
			buf[len(buf)-1] = ch
			p.Script.AddStringBuffer(0x0a)
		} else {
			p.Script.AddStringBuffer(ch)
		}
	}
}

// ReadEffect 读一个 effect 参数（编号[,时长[,图片]]）。
func (p *Parser) ReadEffect(effect *EffectLink) int {
	num := 1
	effect.Effect = p.Script.ReadInt()
	if p.Script.GetEndStatus()&EndComma != 0 {
		num++
		effect.Duration = p.Script.ReadInt()
		if p.Script.GetEndStatus()&EndComma != 0 {
			num++
			effect.Anim.SetImageName(string(p.Script.ReadStr()))
		} else {
			effect.Anim.Remove()
		}
	} else if effect.Effect < 0 || effect.Effect > 255 {
		core.Logf("Effect %d is out of range and is switched to 0.", effect.Effect)
		effect.Effect = 0
	}
	return num
}

// ParseEffect 解析一个 effect 引用。
func (p *Parser) ParseEffect(initFlag bool) *EffectLink {
	if initFlag {
		p.TmpEffect.Anim.Remove()
	}
	num := p.ReadEffect(&p.TmpEffect)
	if num > 1 {
		return &p.TmpEffect
	}
	if p.TmpEffect.Effect == 0 || p.TmpEffect.Effect == 1 {
		return &p.TmpEffect
	}
	for link := &p.RootEffectLink; link != nil; link = link.Next {
		if link.No == p.TmpEffect.Effect {
			return link
		}
	}
	core.Logf("Effect No. %d is not found.", p.TmpEffect.Effect)
	panic(&FatalError{Message: "effect not found"})
}

// Fopen 打开相对游戏目录或存档目录的文件。
func (p *Parser) Fopen(path, mode string, useSaveDir bool) (*os.File, error) {
	return p.Script.Fopen(path, mode, useSaveDir)
}

// CreateKeyTable 从原版 EXE 推导解密密钥表（对应原版 createKeyTable）。
func (p *Parser) CreateKeyTable(keyExe string) {
	if keyExe == "" {
		return
	}
	fp, err := os.Open(keyExe)
	if err != nil {
		core.Logf("createKeyTable: can't open EXE file %s", keyExe)
		return
	}
	data, _ := os.ReadFile(keyExe) // 小文件；失败时 data 为空
	fp.Close()

	var ring [256]byte
	ringStart, ringLast := 0, 0
	var ch byte
	found := false
	for _, c := range data {
		ch = c
		i := ringStart
		count := 0
		for i != ringLast && ring[i] != ch {
			count++
			i = (i + 1) % 256
		}
		if i == ringLast && count == 255 {
			break
		}
		if i != ringLast {
			ringStart = (i + 1) % 256
		}
		ring[ringLast] = ch
		ringLast = (ringLast + 1) % 256
		found = true
	}
	if !found {
		p.ErrorAndExit("createKeyTable: can't find a key table.")
	}
	ring[ringLast] = ch
	for i := 0; i < 256; i++ {
		p.KeyTable[ring[(ringStart+i)%256]] = byte(i)
	}
	p.keyTableValid = true
}

// SetKinsoku 设置行首/行尾禁则字符。
func (p *Parser) SetKinsoku(startChrs, endChrs string, add bool) {
	parse := func(chrs string) []Kinsoku {
		var out []Kinsoku
		for i := 0; i < len(chrs); {
			var k Kinsoku
			k.Chr[0] = chrs[i]
			i++
			if k.Chr[0] > 0x80 && k.Chr[0] != 0xff && i < len(chrs) {
				k.Chr[1] = chrs[i]
				i++
			}
			out = append(out, k)
		}
		return out
	}
	start := parse(startChrs)
	end := parse(endChrs)
	if add {
		p.StartKinsoku = append(p.StartKinsoku, start...)
		p.EndKinsoku = append(p.EndKinsoku, end...)
	} else {
		p.StartKinsoku = start
		p.EndKinsoku = end
	}
	p.NumStartKinsoku = len(p.StartKinsoku)
	p.NumEndKinsoku = len(p.EndKinsoku)
}

// IsStartKinsoku 判断 str 是否以行首禁则字符开头。
func (p *Parser) IsStartKinsoku(str string) bool {
	if len(str) == 0 {
		return false
	}
	var second byte
	if len(str) > 1 {
		second = str[1]
	}
	for i := 0; i < p.NumStartKinsoku; i++ {
		if p.StartKinsoku[i].Chr[0] == str[0] && p.StartKinsoku[i].Chr[1] == second {
			return true
		}
	}
	return false
}

// IsEndKinsoku 判断 str 是否以行尾禁则字符开头。
func (p *Parser) IsEndKinsoku(str string) bool {
	if len(str) == 0 {
		return false
	}
	var second byte
	if len(str) > 1 {
		second = str[1]
	}
	for i := 0; i < p.NumEndKinsoku; i++ {
		if p.EndKinsoku[i].Chr[0] == str[0] && p.EndKinsoku[i].Chr[1] == second {
			return true
		}
	}
	return false
}
