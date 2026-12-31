// Package ini 解析 AVG32 的 GAMEEXE.INI / SETUP.INI（对应 Rust crates/avg32/src/ini.rs）。
//
// 键名全部按前缀匹配，并且刻意保留原版的各种怪癖：无编号的 #SEL= 按出现
// 顺序编号、#SEEN_SRT 是 #SEEN_START 的同义词、#MSG_SPEED 带着 +8 偏置
// 存回等等。数值解析只跳过空格、允许负号，逐位累加，溢出按 int32 回绕，
// 与 Rust 参考实现一致。
package ini

import (
	"strings"

	"kizuna/enginego/brand/avg32/effect"
)

const (
	MaxSel  = 256 // #SEL 预设槽位数
	MaxSe   = 16  // #SE. 音效槽位数
	MaxMenu = 32  // #SYSCOM. 菜单项数上限
)

// DsTrack 是一条 #DSTRACK 音轨。
type DsTrack struct {
	Name    string
	File    string
	CutSize int32 // 循环回跳的字节偏移（#DSTRACK=..-..-<cut>）
}

// Directory 是一个 #DIRC. 目录映射。
type Directory struct {
	Directory string
	Mode      byte // 'P'（打包进 Archive）或 'N'（散文件）
	Archive   string
}

// SysCom 是一个 #SYSCOM.<n> 系统菜单项。
type SysCom struct {
	Name    string
	Enabled bool
	Items   map[int]string
}

// Ini 是一份 AVG32 配置。
type Ini struct {
	Sel             []*effect.Effect // 长度 256，未配置为 nil
	CD              map[int]string
	Dsound          []DsTrack
	Names           [26]string
	WakuFile        string
	SaveFile        string
	Caption         string
	Directories     map[string]Directory
	BgmDir          string
	KoeDir          string
	MovDir          string
	Exfont          string
	RegName         string
	SaveHeader      string
	SaveNoTitle     string
	CgmFile         string
	UseFont         string
	SE              [MaxSe]string
	MusicType       int32
	MusicLinear     int32
	WavLinear       int32
	KoeLinear       int32
	KoeType         int32
	ExfontX         int32
	ExfontY         int32
	ExfontMaxX      int32
	ExfontMaxY      int32
	ColorTable      [16][3]int32
	FadeTable       [16][3]int32
	Shake           [][][3]int32 // 16 组
	WinColor        [3]int32
	WinColorFlag    int32
	Syscom          map[int]SysCom
	WinAttrArea     [4]int32
	WinX            int32
	WinY            int32
	MesX            int32
	MesY            int32
	SubWinX         int32
	SubWinY         int32
	SubWinMin       int32
	SysWin          [2]int32
	SubPos          [2]int32
	FontX           int32
	FontY           int32
	FontColor       int32
	MesWait         int32 // 每字符毫秒数（#MSG_SPEED，按原版带 +8 偏置保存）
	FontSize        int32
	NameIndent      int32
	NameSpace       int32
	SelBlinkCount   int32
	SelBlinkTime    int32
	StartSeen       int32
	MenuSeen        int32
	SaveFileCount   int32
	DefaultFadeTime int32
	MesIconWait     int32
	MesIconX        int32
	MesIconY        int32
	MesIconCount    int32
	NovelMode       int32
	Values          map[string]int32
}

// Default 返回与 Rust Ini::default 相同的初值。
func Default() Ini {
	directories := map[string]Directory{}
	for _, entry := range [][2]string{
		{"PDT", "PDT"},
		{"WAV", "WAV"},
		{"TXT", "DAT"},
		{"ANM", "DAT"},
		{"ARD", "DAT"},
		{"CUR", "DAT"},
		{"***", "DAT"},
	} {
		directories[entry[0]] = Directory{Directory: entry[1], Mode: 'N'}
	}
	return Ini{
		Sel:          make([]*effect.Effect, MaxSel),
		CD:           map[int]string{},
		Directories:  directories,
		BgmDir:       "BGM",
		KoeDir:       "KOE",
		MovDir:       "MOV",
		CgmFile:      "MODE.CGM",
		Shake:        make([][][3]int32, 16),
		Syscom:       map[int]SysCom{},
		Values:       map[string]int32{},
		MesIconWait:  100,
		MesIconX:     16,
		MesIconY:     16,
		MesIconCount: 16,
	}
}

// lineScanner 是一个配置行游标：字符查找、数字读取、字符串读取。
type lineScanner struct {
	text string
	at   int
}

func newLine(text string) *lineScanner {
	return &lineScanner{text: text}
}

func (l *lineScanner) rest() string {
	if l.at > len(l.text) {
		return ""
	}
	return l.text[l.at:]
}

func (l *lineScanner) peek() (byte, bool) {
	if l.at < len(l.text) {
		return l.text[l.at], true
	}
	return 0, false
}

// search 前进到下一个 wanted 之后；行先结束则返回 false 且停在行尾。
func (l *lineScanner) search(wanted byte) bool {
	if offset := strings.IndexByte(l.rest(), wanted); offset >= 0 {
		l.at += offset + 1
		return true
	}
	l.at = len(l.text)
	return false
}

// number 读一个十进制整数：只跳空格、可带负号、逐位累加并回绕。
func (l *lineScanner) number() int32 {
	for {
		if b, ok := l.peek(); ok && b == ' ' {
			l.at++
		} else {
			break
		}
	}
	negative := false
	if b, ok := l.peek(); ok && b == '-' {
		negative = true
		l.at++
	}
	var value int32
	for {
		b, ok := l.peek()
		if !ok || b < '0' || b > '9' {
			break
		}
		value = value*10 + int32(b-'0')
		l.at++
	}
	if negative {
		return -value
	}
	return value
}

// string 读引号内的内容；没有成对的引号则为空串（游标照旧前进）。
func (l *lineScanner) string() string {
	if !l.search('"') {
		return ""
	}
	start := l.at
	if !l.search('"') {
		return ""
	}
	// 对应 Rust 的 from_utf8_lossy：非法字节换成替换符。
	return strings.ToValidUTF8(l.text[start:l.at-1], "\uFFFD")
}

func asciiUpper(s string) string {
	b := []byte(s)
	for k, c := range b {
		if c >= 'a' && c <= 'z' {
			b[k] = c - 'a' + 'A'
		}
	}
	return string(b)
}

func asciiUpperByte(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - 'a' + 'A'
	}
	return c
}

func isUpperASCII(c byte) bool { return c >= 'A' && c <= 'Z' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// Parse 解析 GAMEEXE.INI 文本（已从 Shift-JIS 解码）和可选的 SETUP.INI。
func Parse(gameexe string, setup *string) Ini {
	ini := Default()
	selNumber := 0
	for _, line := range strings.Split(gameexe, "\n") {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "#") {
			ini.item(line, &selNumber)
		}
	}
	if setup != nil {
		for _, line := range strings.Split(*setup, "\n") {
			ini.setupItem(strings.TrimRight(line, "\r\n"))
		}
	}
	ini.finish()
	return ini
}

func (i *Ini) item(text string, selNumber *int) {
	line := newLine(text)
	is := func(prefix string) bool { return strings.HasPrefix(text, prefix) }
	switch {
	case is("#CDTRACK"):
		line.search('=')
		digits := line.rest()
		if len(digits) >= 2 && isDigit(digits[0]) && isDigit(digits[1]) {
			track := int(digits[0]-'0')*10 + int(digits[1]-'0')
			if line.search('=') {
				i.CD[track] = line.string()
			}
		}
	case is("#DSTRACK"):
		line.search('=')
		line.search('-')
		line.search('-')
		cutSize := line.number()
		line.search('=')
		file := line.string()
		name := file
		if line.search('=') {
			name = line.string()
		}
		if len(i.Dsound) < 100 {
			i.Dsound = append(i.Dsound, DsTrack{Name: name, File: file, CutSize: cutSize})
		}
	case is("#DIRC."):
		kind := strings.TrimPrefix(text, "#DIRC.")
		var key strings.Builder
		for _, c := range kind {
			if c == '=' || c == ' ' {
				break
			}
			key.WriteRune(c)
		}
		line.search('=')
		directory := line.string()
		line.search('=')
		for {
			if b, ok := line.peek(); ok && b == ' ' {
				line.at++
			} else {
				break
			}
		}
		mode := byte('N')
		if b, ok := line.peek(); ok {
			mode = asciiUpperByte(b)
		}
		archive := ""
		if line.search(':') {
			archive = line.string()
		}
		i.Directories[asciiUpper(key.String())] = Directory{
			Directory: directory,
			Mode:      mode,
			Archive:   archive,
		}
	case is("#SE."):
		line.search('.')
		index := line.number()
		if index >= 0 && index < MaxSe {
			line.search('=')
			i.SE[index] = line.string()
		}
	case is("#SEL.") || is("#SEL="):
		var index int32
		if is("#SEL.") {
			line.search('.')
			index = line.number()
		} else {
			// 无编号的 #SEL= 按出现顺序编号；即使越界，计数也照常前进。
			index = int32(*selNumber)
			*selNumber++
		}
		if index >= 0 && index < MaxSel {
			var values [15]int32
			line.search('=')
			values[0] = line.number()
			for k := 1; k < len(values); k++ {
				line.search(',')
				values[k] = line.number()
			}
			preset := effect.FromSel(values[:])
			i.Sel[index] = &preset
		}
	case is("#WAKUPDT"):
		line.search('=')
		i.WakuFile = line.string()
	case is("#EXFONT_N_NAME"):
		line.search('=')
		i.Exfont = line.string()
	case is("#EXFONT_N_XSIZE"):
		line.search('=')
		i.ExfontX = line.number()
	case is("#EXFONT_N_YSIZE"):
		line.search('=')
		i.ExfontY = line.number()
	case is("#EXFONT_N_XCONT"):
		line.search('=')
		i.ExfontMaxX = line.number()
	case is("#EXFONT_N_YCONT"):
		line.search('=')
		i.ExfontMaxY = line.number()
	case is("#CAPTION"):
		line.search('=')
		i.Caption = line.string()
	case is("#SAVENOTITLE"):
		line.search('=')
		i.SaveNoTitle = line.string()
	case is("#NAME."):
		rest := text[len("#NAME."):]
		if len(rest) > 0 {
			index := int32(rest[0]) - int32('A')
			// 只接受单个大写字母：#NAME.AB 之类是多字母名字，忽略。
			single := len(rest) < 2 || !isUpperASCII(rest[1])
			if index >= 0 && index < 26 && single {
				line.search('=')
				i.Names[index] = line.string()
			}
		}
	case is("#COLOR_TABLE") || is("#FADE_TABLE"):
		line.search('.')
		index := line.number()
		if index >= 0 && index < 16 {
			line.search('=')
			r := line.number()
			line.search(',')
			g := line.number()
			line.search(',')
			b := line.number()
			colour := [3]int32{r, g, b}
			if is("#COLOR_TABLE") {
				i.ColorTable[index] = colour
			} else {
				i.FadeTable[index] = colour
			}
		}
	case is("#WINDOW_ATTR="):
		line.search('=')
		i.WinColor[0] = line.number()
		line.search(',')
		i.WinColor[1] = line.number()
		line.search(',')
		i.WinColor[2] = line.number()
	case is("#WINDOW_ATTR_AREA"):
		line.search('=')
		for index := range i.WinAttrArea {
			if index > 0 {
				line.search(',')
			}
			i.WinAttrArea[index] = line.number()
		}
	case is("#WINDOW_ATTR_TYPE"):
		line.search('=')
		i.WinColorFlag = line.number()
	case is("#WINDOW_MSG_POS"):
		i.WinX, i.WinY = pair(line)
	case is("#WINDOW_COM_POS"):
		i.SubWinX, i.SubWinY = pair(line)
	case is("#WINDOW_SYS_POS"):
		x, y := pair(line)
		i.SysWin = [2]int32{x, y}
	case is("#WINDOW_SUB_POS"):
		x, y := pair(line)
		i.SubPos = [2]int32{x, y}
	case is("#COM_WIND_MIN_SIZE"):
		line.search('=')
		i.SubWinMin = line.number()
	case is("#MESSAGE_SIZE"):
		i.MesX, i.MesY = pair(line)
	case is("#MSG_MOJI_SIZE"):
		i.FontX, i.FontY = pair(line)
	case is("#FONT_SIZE"):
		line.search('=')
		i.FontSize = line.number()
	case is("#MOJI_COLOR"):
		line.search('=')
		i.FontColor = line.number()
	case is("#MSG_SPEED"):
		line.search('=')
		speed := line.number()
		if speed < 0 {
			speed = 0
		}
		// +8 是原版存储格式的偏置，读回时保持原样；0 表示瞬间显示。
		if speed != 0 {
			i.MesWait = speed + 8
		} else {
			i.MesWait = 0
		}
	case is("#NAME_AFTER_SPACE"):
		line.search('=')
		i.NameSpace = line.number()
	case is("#NAME_INDENT_SPACE"):
		line.search('=')
		i.NameIndent = line.number()
	case is("#SEL_BLINK_COUNT"):
		line.search('=')
		i.SelBlinkCount = line.number()
	case is("#SEL_BLINK_SPEED"):
		line.search('=')
		i.SelBlinkTime = line.number()
	case is("#FADE_TIME"):
		line.search('=')
		i.DefaultFadeTime = line.number()
	case is("#MUSIC_TYPE"):
		line.search('=')
		i.MusicType = line.number()
	case is("#MUSIC_LINEAR_PAC"):
		line.search('=')
		i.MusicLinear = line.number()
	case is("#WAVE_LINEAR_PAC"):
		line.search('=')
		i.WavLinear = line.number()
	case is("#KOE_LINEAR_PAC"):
		line.search('=')
		i.KoeLinear = line.number()
	case is("#RETN_SPEED"):
		line.search('=')
		i.MesIconWait = line.number()
	case is("#RETN_CONT"):
		line.search('=')
		i.MesIconCount = line.number()
	case is("#RETN_XSIZE"):
		line.search('=')
		i.MesIconX = line.number()
	case is("#RETN_YSIZE"):
		line.search('=')
		i.MesIconY = line.number()
	case is("#SHAKE."):
		line.search('.')
		index := line.number()
		if index >= 0 && index < 16 {
			line.search('=')
			var steps [][3]int32
			for {
				b, ok := line.peek()
				if !ok || b != '(' || len(steps) >= 16 {
					break
				}
				line.at++
				x := line.number()
				line.search(',')
				y := line.number()
				line.search(',')
				wait := line.number()
				line.search(')')
				steps = append(steps, [3]int32{x, y, wait})
			}
			i.Shake[index] = steps
		}
	case is("#SEEN_START") || is("#SEEN_SRT"):
		// #SEEN_SRT 是原版的拼写错误，作为 #SEEN_START 的同义词接受。
		line.search('=')
		i.StartSeen = line.number()
	case is("#SEEN_MENU"):
		line.search('=')
		i.MenuSeen = line.number()
	case is("#SAVENAME"):
		line.search('=')
		i.SaveFile = line.string()
	case is("#REGNAME"):
		line.search('=')
		i.RegName = line.string()
	case is("#SAVETITLE"):
		line.search('=')
		i.SaveHeader = line.string()
	case is("#SAVEFILETIME"):
		line.search('=')
		digits := line.rest()
		var count int32
		if len(digits) >= 2 {
			count = (int32(digits[0])-int32('0'))*10 + int32(digits[1]) - int32('0')
		}
		// 原版只认 1..=30，其余（含 00）一律回落到 30。
		if count >= 1 && count <= 30 {
			i.SaveFileCount = count
		} else {
			i.SaveFileCount = 30
		}
	case is("#NVL_SYSTEM"):
		line.search('=')
		i.NovelMode = line.number()
	case is("#SYSCOM."):
		line.search('.')
		index := line.number()
		if index < 0 || index >= MaxMenu {
			return
		}
		// 即使本行没有可识别的分支，原版也会把这一项插进表里（条目存在但未启用）。
		entry := i.Syscom[int(index)]
		if entry.Items == nil {
			entry.Items = map[int]string{}
		}
		if b, ok := line.peek(); ok {
			switch b {
			case '.':
				line.at++
				item := line.number()
				line.search('=')
				if item < 0 {
					item = 0
				}
				entry.Items[int(item)] = line.string()
			case '=':
				line.at++
				if b2, ok2 := line.peek(); ok2 && b2 == 'U' {
					entry.Enabled = true
					entry.Name = line.string()
				}
			}
		}
		i.Syscom[int(index)] = entry
	case is("#KOE_DOUBLE_PAC"):
		line.search('=')
		i.KoeType = line.number()
	case is("#CGM_FILE"):
		line.search('=')
		if name := line.string(); name != "" {
			i.CgmFile = name
		}
	case is("#USEFONT"):
		line.search('=')
		i.UseFont = line.string()
	default:
		if rest, ok := strings.CutPrefix(text, "#"); ok {
			// 其余单值系统设置（#MOJI_KAGE=000 之类）原样存进 Values。
			key := rest
			if eq := strings.IndexByte(rest, '='); eq >= 0 {
				key = rest[:eq]
			}
			if line.search('=') {
				digits := line.rest()
				if len(digits) > 0 && (isDigit(digits[0]) || digits[0] == '-') {
					i.Values[strings.TrimSpace(key)] = line.number()
				}
			}
		}
	}
}

func (i *Ini) setupItem(text string) {
	value := func(prefix string) (string, bool) {
		rest, ok := strings.CutPrefix(text, prefix)
		if !ok {
			return "", false
		}
		eq := strings.IndexByte(rest, '=')
		if eq < 0 {
			return "", false
		}
		var b strings.Builder
		count := 0
		for _, c := range rest[eq+1:] {
			if c == ' ' {
				continue
			}
			if count >= 32 {
				break
			}
			b.WriteRune(c)
			count++
		}
		return b.String(), true
	}
	if directory, ok := value("BGM_FOLDER"); ok {
		i.BgmDir = directory
	} else if directory, ok := value("KOE_FOLDER"); ok {
		i.KoeDir = directory
	} else if directory, ok := value("MOV_FOLDER"); ok {
		i.MovDir = directory
	}
}

func (i *Ini) finish() {
	if i.NovelMode != 0 && i.FontX == 0 {
		i.FontX = 12
	}
	// 字宽两倍与字高取小，是原版一屏能排下的上限。
	limit := i.FontX * 2
	if i.FontY < limit {
		limit = i.FontY
	}
	if i.FontSize == 0 {
		i.FontSize = limit
	} else {
		if limit != 0 && limit < i.FontSize {
			i.FontSize = limit
		}
		if i.FontX == 0 {
			i.FontX = i.FontSize / 2
		}
		if i.FontY == 0 {
			i.FontY = i.FontSize + 2
		}
	}
	if i.FontSize == 0 {
		i.FontSize = 16
		i.FontY = 18
		i.FontX = 8
	}
	// 宽高都取偶数，原版按 2 的倍数对齐字形。
	i.FontX &= ^int32(1)
	i.FontY &= ^int32(1)
	if i.MenuSeen == 0 {
		// 没有 #SEEN_MENU 时沿用 #SEEN_START，菜单与正篇共用已读进度。
		i.MenuSeen = i.StartSeen
	}
	if i.SaveFileCount == 0 {
		i.SaveFileCount = 30
	}
	if i.MesIconCount <= 0 {
		i.MesIconCount = 1
	}
}

// Value 读一个单值系统设置，缺失为 0。
func (i *Ini) Value(key string) int32 {
	return i.Values[key]
}

// SetValue 写一个单值系统设置。
func (i *Ini) SetValue(key string, value int32) {
	if i.Values == nil {
		i.Values = map[string]int32{}
	}
	i.Values[key] = value
}

// SelAt 对应 Ini::sel：克隆预设并把 curcount/prevtime/srcpdt/dstpdt 重置，
// 让效果从缓冲 1 过渡到 0；越界或未配置时用零值效果。
func (i *Ini) SelAt(index int32, now uint64) effect.Effect {
	var e effect.Effect
	if index >= 0 && int(index) < len(i.Sel) && i.Sel[index] != nil {
		e = *i.Sel[index]
	}
	e.CurCount = 0
	e.PrevTime = now
	e.SrcPdt = 1
	e.DstPdt = 0
	return e
}

func pair(line *lineScanner) (int32, int32) {
	line.search('=')
	first := line.number()
	line.search(',')
	return first, line.number()
}
