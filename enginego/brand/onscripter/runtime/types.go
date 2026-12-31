// Package runtime is the Go port of ONScripter's interpreter core. The file
// layout mirrors the original C++ translation units so the port can be audited
// one file at a time: script.go ≈ ScriptHandler.cpp, parser.go ≈
// ScriptParser.cpp, engine.go ≈ ONScripter.cpp, command*.go ≈
// ONScripter_command.cpp, and so on.
//
// 设计约定（移植时始终遵守）：
//   - 剧本地址是 Script.ScriptBuffer 的下标（int），不是 Go 指针。原版到处
//     做 char* 算术；用下标可以安全地保存/恢复，也不会让 GC 追踪大量内部指针。
//   - 剧本字节保持原文件编码（CP932 或 UTF-8），与原版一致：存档里的偏移、
//     标签和 kidoku 位图都是按原始字节算的。只有交给宿主的文本才转成 UTF-8。
//   - 像素统一是 32 位 0xAARRGGBB（内存小端序即 B,G,R,A），与 SDL 的
//     ARGB8888 掩码一致；宿主缓冲正好需要这个字节序，合成时零拷贝直写。
package runtime

import (
	"kizuna/enginego/brand/onscripter/archive"
	"kizuna/enginego/core"
)

// Rect 对应 SDL_Rect。
type Rect struct {
	X, Y, W, H int
}

// Empty 报告矩形是否没有面积。
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// LabelInfo 对应 ScriptHandler::LabelInfo。
type LabelInfo struct {
	Name         string
	LabelHeader  int // 指向 "*label" 的偏移
	StartAddress int // 标签后第一条指令的偏移
	StartLine    int
	NumOfLines   int
}

// Alias 对应 ScriptHandler 的数字/字符串别名节点。
type Alias struct {
	Alias string
	Num   int
	Str   string
}

// VariableData 对应 ScriptHandler::VariableData。
type VariableData struct {
	Num           int
	NumLimitFlag  bool
	NumLimitUpper int
	NumLimitLower int
	Str           string
}

// Reset 清空一个变量；limitReset 为真时同时清除上下限设置。
func (v *VariableData) Reset(limitReset bool) {
	v.Num = 0
	if limitReset {
		v.NumLimitFlag = false
	}
	v.Str = ""
}

// ExtendedVariableData 对应 ScriptHandler::ExtendedVariableData：
// 超出 variable_range 的变量（脚本可以引用任意编号）。
type ExtendedVariableData struct {
	No int
	Vd VariableData
}

// ArrayVariable 对应 ScriptHandler::ArrayVariable。
type ArrayVariable struct {
	Next   *ArrayVariable
	No     int
	NumDim int
	Dim    [20]int
	Data   []int
}

// TotalSize 返回所有维度之积。
func (a *ArrayVariable) TotalSize() int {
	total := 1
	for i := 0; i < a.NumDim; i++ {
		total *= a.Dim[i]
	}
	return total
}

// VariableInfo 对应 ScriptHandler::VariableInfo。
type VariableInfo struct {
	Type  int
	VarNo int
	Array ArrayVariable
}

// LogLink 对应 ScriptHandler::LogLink。
type LogLink struct {
	Next *LogLink
	Name string
}

// LogInfo 对应 ScriptHandler::LogInfo。
type LogInfo struct {
	RootLog    LogLink
	CurrentLog *LogLink
	NumLogs    int
	Filename   string
}

// ScriptContext 对应 ScriptHandler::ScriptContext（Lua 外部脚本用）。
type ScriptContext struct {
	Prev, Next      *ScriptContext
	CurrentScript   int
	NextScript      int
	EndStatus       int
	CurrentVariable VariableInfo
	PushedVariable  VariableInfo
}

// Script 是 ScriptHandler 的移植。
//
// 原版用 char* 在 script_buffer 里游走；这里全部换成下标，语义不变。
type Script struct {
	SaveDir      string
	ArchivePath  string
	ScreenWidth  int
	ScreenHeight int

	VariableRange        int
	GlobalVariableBorder int

	Reader archive.Reader

	VariableData         []VariableData
	ExtendedVariableData []ExtendedVariableData
	numExtendedVariable  int
	maxExtendedVariable  int

	NumAliases []Alias
	StrAliases []Alias

	RootArrayVariable    *ArrayVariable
	CurrentArrayVariable *ArrayVariable

	// LogInfo[LabelLog]/LogInfo[FileLog] 对应原版 log_info[2]。
	LogInfo [2]LogInfo

	ScriptBuffer       []byte
	ScriptBufferLength int

	StringBuffer      []byte
	StringCounter     int
	SavedStringBuffer []byte
	StrStringBuffer   []byte

	LabelInfo   []LabelInfo
	NumOfLabels int

	SkipEnabled    bool
	KidokuskipFlag bool
	KidokuBuffer   []byte

	TextFlag     bool
	EndStatus    int
	LinepageFlag bool
	ClickstrList []byte
	EnglishMode  bool

	CurrentScript       int
	NextScript          int
	WaitScript          int
	PushedCurrentScript int
	PushedNextScript    int

	IsInternalScript bool
	ScriptContexts   []ScriptContext

	KeyTable     [256]byte
	KeyTableFlag bool

	// ForceUTF8 表示剧本本身就是 UTF-8（原版 coding2utf16->force_utf8）。
	// 为假时按 CP932/GBK 处理两字节字符。剧本缓冲区始终保持原始字节。
	ForceUTF8 bool
	// Coding 是剧本的文本编码（CodingSJIS/CodingGBK/CodingUTF8），
	// 只影响"交给宿主的文本"与别名/文件名的转换，不影响逐字节解析。
	Coding int
	// CodingOverride >= 0 时跳过自动检测（ons_args 的 --enc 选项）。
	CodingOverride int

	CurrentVariable VariableInfo
	PushedVariable  VariableInfo
}

// UserFuncLUT 对应 ScriptParser::UserFuncLUT。
type UserFuncLUT struct {
	Command string
	LuaFlag bool
}

// Kinsoku 对应 ScriptParser::Kinsoku（最多两字节的字符）。
type Kinsoku struct {
	Chr [2]byte
}

// RMenuLink 对应 ScriptParser::RMenuLink。
type RMenuLink struct {
	Next         *RMenuLink
	Label        string
	SystemCallNo int
}

// SaveFileInfo 对应 ScriptParser::SaveFileInfo。
type SaveFileInfo struct {
	Valid      bool
	Month      int
	Day        int
	Hour       int
	Minute     int
	SjisNo     string
	SjisMonth  string
	SjisDay    string
	SjisHour   string
	SjisMinute string
}

// EffectLink 对应 ScriptParser::EffectLink。
type EffectLink struct {
	Next     *EffectLink
	No       int
	Effect   int
	Duration int
	Anim     Animation
}

// RubyStruct 对应 ScriptParser::RubyStruct。
type RubyStruct struct {
	Stage      int
	BodyCount  int
	RubyStart  int
	RubyEnd    int
	RubyCount  int
	Margin     int
	FontSizeXY [2]int
	FontName   string
}

// Page 对应 ScriptParser::Page。
type Page struct {
	Next, Previous *Page
	Text           []byte
	TextCount      int
	Tag            []byte
}

// Add 追加一个字节并按需扩容（原版固定容量 + 倍增）。
func (p *Page) Add(ch byte) {
	p.Text = append(p.Text, ch)
	p.TextCount = len(p.Text)
}

// NestInfo 对应 ScriptParser::NestInfo。
type NestInfo struct {
	Previous, Next *NestInfo
	NestMode       int
	NextScript     int
	VarNo          int
	To             int
	Step           int
	TextgosubFlag  bool
}

// Parser 是 ScriptParser 的移植。它拥有 Script（原版成员 script_h）。
type Parser struct {
	Script Script

	UserFuncHash [26][]UserFuncLUT

	RootNestInfo NestInfo
	LastNestInfo *NestInfo
	// LastTilde 对应原版 ScriptParser 的 last_tilde（'~' 命令的跳转地址）。
	LastTilde NestInfo

	CurrentMode int
	DebugLevel  int

	ArchivePath string
	SaveDir     string
	NsaPath     string
	NsaOffset   int

	GlobalonFlag    bool
	LabellogFlag    bool
	FilelogFlag     bool
	KidokuskipFlag  bool
	KidokumodeFlag  bool
	AutosaveoffFlag bool

	ZOrder int

	RmodeFlag               bool
	WindowbackFlag          bool
	UsewheelFlag            bool
	UseescspcFlag           bool
	ModeWaveDemoFlag        bool
	ModeSayaFlag            bool
	ModeExtFlag             bool
	ForceButtonShortcutFlag bool
	ZenkakkoFlag            bool
	PagetagFlag             bool
	WindowchipSpriteNo      int

	StringBufferOffset int

	CurrentLabelInfo LabelInfo
	CurrentLine      int

	ScreenRatio1       int
	ScreenRatio2       int
	ScreenWidth        int
	ScreenHeight       int
	ScreenDeviceWidth  int
	ScreenDeviceHeight int
	DeviceWidth        int
	DeviceHeight       int
	ScreenScaleRatio1  float32
	ScreenScaleRatio2  float32
	ScreenRect         Rect
	RenderViewRect     Rect
	ScreenBpp          int

	VersionStr     string
	UnderlineValue int
	SaveDirEnvdata string

	RootEffectLink EffectLink
	LastEffectLink *EffectLink
	WindowEffect   EffectLink
	TmpEffect      EffectLink
	EffectBlank    int
	EffectSkipFlag int
	EffectCutFlag  bool

	LookbackSp    [2]int
	LookbackColor [3]uint8

	BreakFlag bool
	TransMode int

	NumSaveFile  int
	SaveMenuName string
	LoadMenuName string
	SaveItemName string

	SaveDataBuf  []byte
	FileIOBuf    []byte
	FileIOBufPtr int
	FileIOBufLen int
	SaveDataLen  int

	RenderFontOutline bool
	DefaultEnvFont    string
	DefaultTextSpeed  [3]int

	PageList    []Page
	StartPage   *Page
	CurrentPage *Page
	MaxPageList int

	ClickstrLine       int
	ClickstrState      int
	LinepageMode       int
	NumCharsInSentence int
	LineEnterStatus    int
	PageEnterStatus    int
	InTextbtnFlag      bool
	EnglishMode        bool

	StartKinsoku    []Kinsoku
	EndKinsoku      []Kinsoku
	NumStartKinsoku int
	NumEndKinsoku   int
	IsKinsoku       bool

	MusicVolume int
	VoiceVolume int
	SeVolume    int

	ClickvoiceFileNames      [ClickvoiceNum]string
	SelectvoiceFileNames     [SelectvoiceNum]string
	MenuselectvoiceFileNames [MenuselectvoiceNum]string

	CurrentFont   *Font
	SentenceFont  Font
	MenuFont      Font
	RubyFont      Font
	DialogFont    Font
	RubyStruct    RubyStruct
	ShadeDistance [2]int

	RootRMenuLink  RMenuLink
	RMenuLinkNum   int
	RMenuLinkWidth int

	TextgosubLabel         string
	PretextgosubLabel      string
	PretextBuf             string
	LoadgosubLabel         string
	TextgosubClickstrState int

	KeyTable [256]byte
	// keyTableValid 对应原版 key_table != NULL。
	keyTableValid bool
	Lua           *LuaHandler

	// Layers 对应原版的全局 layer_info[MAX_LAYER_NUM]。
	Layers [MaxLayerNum]LayerInfo
	// Owner 指回所属 Engine：少数原版全局对象（ons）在 Go 里需要显式引用，
	// 例如 setlayer 命令要访问精灵表与画面尺寸。
	Owner *Engine
}

// ButtonState 对应 ONScripter::ButtonState。
type ButtonState struct {
	EventType    uint32
	EventButton  uint32
	X, Y, Button int
	Str          [16]byte
	DownFlag     bool
}

// BreakupCell 对应 ONScripter 的 BreakupCell。
type BreakupCell struct {
	CellX, CellY int
	Dir          int
	State        int
	Radius       int
}

// SelectLink 对应 ONScripter::SelectLink。
type SelectLink struct {
	Next  *SelectLink
	Text  string
	Label string
}

// ButtonLink 对应 ButtonLink.h。
type ButtonLink struct {
	Next       *ButtonLink
	ButtonType int
	No         int
	SpriteNo   int
	ExbtnCtl   [3]string
	SelectRect Rect
	ImageRect  Rect
	Anim       [2]*Animation
	ShowFlag   int
}

// Insert 对应 ButtonLink::insert：把 button 插到当前节点之后。
func (b *ButtonLink) Insert(button *ButtonLink) {
	if button == nil {
		return
	}
	button.Next = b.Next
	b.Next = button
}

// Engine 是 ONScripter 的移植：内嵌 Parser，拥有渲染、事件、声音和菜单状态。
type Engine struct {
	Parser

	EventMode    int
	IsScriptRead bool

	WmTitleString string
	WmIconString  string

	FullscreenMode bool
	StretchMode    bool
	WindowMode     bool

	CdaudioFlag                bool
	DefaultFont                string
	RegistryFile               string
	DllFile                    string
	GetretStr                  string
	GetretInt                  int
	EnableWheeldownAdvanceFlag bool
	DisableRescaleFlag         bool
	EditFlag                   bool
	KeyExeFile                 string
	Vsync                      bool
	Video                      bool
	CacheFont                  bool
	ScreenDirtyFlag            bool

	CurrentButtonState ButtonState
	LastMouseState     ButtonState

	RootButtonLink    ButtonLink
	CurrentButtonLink *ButtonLink
	ExbtnDButtonLink  ButtonLink
	IsExbtnEnabled    bool

	Btntime2Flag        bool
	BtntimeValue        int
	InternalButtonTimer int
	BtnwaitTime         int
	BtndownFlag         bool
	TransbtnFlag        bool

	CurrentOverButton int
	ShiftOverButton   int

	BexecFlag       bool
	GetzxcFlag      bool
	GettabFlag      bool
	GetpageupFlag   bool
	GetpagedownFlag bool
	GetmclickFlag   bool
	GetinsertFlag   bool
	GetfunctionFlag bool
	GetenterFlag    bool
	GetcursorFlag   bool
	SpclclkFlag     bool

	GetmouseoverFlag  bool
	GetmouseoverLower int
	GetmouseoverUpper int

	RootSelectLink    SelectLink
	SelectLabelInfo   NestInfo
	ShortcutMouseLine int

	BtndefInfo   Animation
	BgInfo       Animation
	CursorInfo   [2]Animation
	TachiInfo    [3]Animation
	SpriteInfo   []Animation
	Sprite2Info  []Animation
	TextureInfo  []Animation
	BarInfo      [MaxParamNum]*Animation
	PrnumInfo    [MaxParamNum]*Animation
	LookbackInfo [4]Animation
	DialogInfo   Animation

	HumanOrder         [3]int
	AllSpriteHideFlag  bool
	AllSprite2HideFlag bool
	ShowDialogFlag     bool

	DirtyRect DirtyRect

	EffectCounter         int
	EffectDuration        int
	EffectTimerResolution int
	EffectStartTime       int
	EffectStartTimeOld    int
	UpdateEffectDstFlag   bool

	BreakupCells     []BreakupCell
	BreakupCellforms []bool
	BreakupMask      []bool

	SinTable   []int
	CosTable   []int
	WhirlTable []int

	NextTime           int
	VariableEditMode   int
	VariableEditIndex  int
	VariableEditNum    int
	VariableEditSign   int
	ShiftPressedStatus int
	CtrlPressedStatus  int
	NumFingers         int

	MonocroFlag     bool
	MonocroColor    [3]uint8
	MonocroColorLUT [256][3]uint8
	NegaMode        int

	RefreshShadowTextMode int

	AccumulationSurface *Surface
	BackupSurface       *Surface
	ScreenSurface       *Surface
	EffectDstSurface    *Surface
	EffectSrcSurface    *Surface
	EffectTmpSurface    *Surface
	ScreenshotSurface   *Surface
	ScreenshotW         int
	ScreenshotH         int
	ImageSurface        *Surface
	MaxTextureWidth     int
	MaxTextureHeight    int
	BltTextureSrcRect   Rect

	TmpImageBuf            []byte
	MeanSizeOfLoadedImages uint64
	NumLoadedImages        uint64
	ResizeBuffer           []byte

	SystemMenuEnterFlag bool
	SystemMenuMode      int

	ShelterEventMode      int
	ShelterDisplayMode    int
	ShelterDrawCursorFlag bool
	CachedPage            *Page
	ShelterButtonLink     ButtonLink
	ShelterSelectLink     SelectLink
	ShelterMouseState     ButtonState

	CdromDriveNumber  int
	DefaultCdromDrive string
	CdaudioOnFlag     bool
	VolumeOnFlag      bool
	AudioOpenFlag     bool

	WavePlayLoopFlag bool
	WaveFileName     string
	// WaveChannels 记录每个混音通道正在播放的文件（空串表示空闲）。
	// 原版用 Mix_Chunk* 判断通道忙闲；播放交给 Flutter 后，
	// 这里只保留脚本可见的逻辑状态，由 host 的 audioDone 回调清空。
	WaveChannels    [OnsMixChannels + OnsMixExtraChannels]string
	WaveChannelLoop [OnsMixChannels + OnsMixExtraChannels]bool
	// AudioSerial 单调递增，宿主用它区分同一通道上的新旧事件。
	AudioSerial                uint32
	MidiPlayLoopFlag           bool
	MidiFileName               string
	CurrentCdTrack             int
	CdPlayLoopFlag             bool
	MusicPlayLoopFlag          bool
	MusicLoopbackOffset        float64
	Mp3saveFlag                bool
	MusicFileName              string
	MusicBuffer                []byte
	Mp3fadeStart               uint32
	Mp3fadeoutDuration         uint32
	Mp3fadeinDuration          uint32
	Mp3fadeoutDurationInternal uint32
	Mp3fadeinDurationInternal  uint32
	FadeoutMusicFileName       string
	LoopBgmName                [2]string

	LayerSmpegBuffer   []byte
	LayerSmpegLoopFlag bool
	SmpegInfo          *Animation

	DisplayMode         int
	SkipMode            int
	EffectTmp           int
	TrapMode            int
	TrapDist            string
	InternalTimer       int64
	AutomodeFlag        bool
	AutomodeTime        int64
	AutoclickTime       int64
	SaveonFlag          bool
	InternalSaveonFlag  bool
	NewLineSkipFlag     bool
	TextSpeedNo         int
	IsKinsoku           bool
	TextInfo            Animation
	SentenceFontInfo    Animation
	FontFile            string
	EraseTextWindowMode int
	TextOnFlag          bool
	DrawCursorFlag      bool
	IndentOffset        int
	ForceWindowWidth    int
	ForceWindowHeight   int
	Sharpness           float32

	// ---- 宿主桥接状态（原版对应 SDL 窗口/音频设备）----
	// AudioEvents 是自上次 drain 以来产生的声音指令；session 把它转成 wire 事件。
	AudioEvents []core.AudioEvent
	glyphs     *glyphRenderer
	frameDirty bool

	// TextRuns holds dialogue rendered by the host when a game font is unavailable.
	TextRuns        []core.TextRun
	ShelterTextRuns []core.TextRun
	// FrameTextRuns 是 ComposeFrame 输出的当帧文字（正文 + 按钮/对话框）。
	FrameTextRuns []core.TextRun
	// DialogTextRuns 是系统对话框（yes/no、存读档确认）里的文字，坐标已是绝对值。
	DialogTextRuns []core.TextRun
	// RunSink 非空时 DrawGlyph 把文字写进它而不是默认文字层；
	// 对话框等临时排版用它收集文字，用完立刻恢复。
	RunSink *[]core.TextRun
	// MoviePath 非空表示当前有影片要交给宿主播放。
	MoviePath   string
	MovieSerial int
	// PendingStep 是 VM 当前让出给宿主的原因。
	PendingStep core.Step

	// LastErrorText 是最近一次致命错误（session 通过 LastError 读取）。
	LastErrorText string

	// Bridge 是宿主输入与 VM 协程的通道（见 host.go）。
	Bridge HostBridge
}
