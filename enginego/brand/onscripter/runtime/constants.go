package runtime

// 本文件是 ONScripter 各头文件里枚举常量的直译。数值必须与原版一致：
// 脚本、存档和归档里存的就是这些数字。
const (
	// ONScripter.h 的精灵/参数上限。
	MaxSpriteNum  = 1000
	MaxSprite2Num = 256
	MaxTextureNum = 16
	MaxParamNum   = 100
	MaxEffectNum  = 256

	DefaultVolume       = 100
	OnsMixChannels      = 50
	OnsMixExtraChannels = 4
	MixWaveChannel      = OnsMixChannels + 0
	MixBgmChannel       = OnsMixChannels + 1
	MixLoopBgmChannel0  = OnsMixChannels + 2
	MixLoopBgmChannel1  = OnsMixChannels + 3

	DefaultFontSize        = 26
	DefaultDialogFontSize  = 18
	DefaultTextSpeedLow    = 40
	DefaultTextSpeedMiddle = 20
	DefaultTextSpeedHigh   = 10
	MaxPageList            = 16
)

// AnimationInfo.h 的转场/混合模式。
const (
	TransAlpha    = 1
	TransTopLeft  = 2
	TransCopy     = 3
	TransString   = 4
	TransDirect   = 5
	TransPallette = 6
	TransTopRight = 7
	TransMask     = 8
	TransLayer    = 9

	BlendNormal = 0
	BlendAdd    = 1
	BlendSub    = 2
)

// ButtonLink.h 的按钮类型。
const (
	NormalButton    = 0
	SpriteButton    = 1
	LookbackButton  = 2
	TmpSpriteButton = 3
)

// FontInfo.h 的排版方向。
const (
	YokoMode = 0
	TateMode = 1
)

// ScriptHandler.h 的 token 结束标记。
const (
	EndNone      = 0
	EndComma     = 1
	End1ByteChar = 2
	EndCommaRead = 4 // for LUA
)

// ScriptHandler.h 的变量类型位。
const (
	VarNone  = 0
	VarInt   = 1
	VarArray = 2
	VarStr   = 4
	VarConst = 8
	VarPtr   = 16
)

// ScriptParser.h 的返回码与点击状态。
const (
	RetNomatch  = 0
	RetSkipLine = 1
	RetContinue = 2
	RetNoRead   = 4
	RetEol      = 8

	ClickNone    = 0
	ClickWait    = 1
	ClickNewpage = 2
	ClickEol     = 4
)

// ScriptParser.h 的解析模式。
const (
	NormalMode = iota
	DefineMode
)

// ScriptParser.h 的系统调用编号。
const (
	SystemNull = iota
	SystemSkip
	SystemReset
	SystemSave
	SystemLoad
	SystemLookback
	SystemWindowerase
	SystemMenu
	SystemYesno
	SystemAutomode
	SystemEnd
)

// ScriptParser.h 的 LogInfo 下标。
const (
	LabelLog = 0
	FileLog  = 1
)

// ScriptParser.h 的语音槽位。
const (
	ClickvoiceNormal  = 0
	ClickvoiceNewpage = 1
	ClickvoiceNum     = 2

	SelectvoiceOpen   = 0
	SelectvoiceOver   = 1
	SelectvoiceSelect = 2
	SelectvoiceNum    = 3

	MenuselectvoiceOpen   = 0
	MenuselectvoiceCancel = 1
	MenuselectvoiceOver   = 2
	MenuselectvoiceClick  = 3
	MenuselectvoiceWarn   = 4
	MenuselectvoiceYes    = 5
	MenuselectvoiceNo     = 6
	MenuselectvoiceNum    = 7
)

// ScriptHandler.h 的嵌套信息类型。
const (
	NestLabel = 0
	NestFor   = 1
)

// ScriptParser.h 的 Ruby 阶段。
const (
	RubyNone = iota
	RubyBody
	RubyRuby
)

// ONScripter.h 的事件等待模式（可组合位）。
const (
	IdleEventMode  = 0
	WaitRclickMode = 1
	WaitButtonMode = 2
	WaitInputMode  = 4 | 8
	WaitTimerMode  = 32
	WaitVoiceMode  = 128
	WaitTextMode   = 256
)

// ONScripter.h 的刷新位。
const (
	RefreshNoneMode   = 0
	RefreshNormalMode = 1
	RefreshSayaMode   = 2
	RefreshShadowMode = 4
	RefreshTextMode   = 8
	RefreshCursorMode = 16
)

// ONScripter.h 的显示模式。
const (
	DisplayModeNormal = 0
	DisplayModeText   = 1
)

// ONScripter.h 的跳过模式。
const (
	SkipNone   = 0
	SkipNormal = 1
	SkipToEol  = 2
	SkipToEop  = 4
)

// ONScripter.h 的 trap 位。
const (
	TrapNone       = 0
	TrapLeftClick  = 1
	TrapRightClick = 2
	TrapNextSelect = 4
	TrapStop       = 8
	TrapClicked    = 16
)

// ONScripter.h 的选择肢模式。
const (
	SelectGotoMode  = 0
	SelectGosubMode = 1
	SelectNumMode   = 2
	SelectCselMode  = 3
)

// ONScripter.h 的编辑模式。
const (
	NotEditMode           = 0
	EditSelectMode        = 1
	EditVariableIndexMode = 2
	EditVariableNumMode   = 3
	EditMp3VolumeMode     = 4
	EditVoiceVolumeMode   = 5
	EditSeVolumeMode      = 6
)

// ONScripter.h 的声音类型位。
const (
	SoundNone    = 0
	SoundPreload = 1
	SoundChunk   = 2
	SoundMusic   = 4
	SoundMidi    = 8
	SoundOther   = 16
)

// ONScripter.h 的 WAVE 播放状态。
const (
	WavePlay = iota
	WavePreload
	WavePlayLoaded
)

// 动画 alpha 混合模式。
const (
	AlphaBlendConst         = 1
	AlphaBlendMultiple      = 2
	AlphaBlendFadeMask      = 3
	AlphaBlendCrossfadeMask = 4
)

// 文本对齐（core.TextRun.Align 的取值）。
const (
	AlignLeft   = 0
	AlignCenter = 1
	AlignRight  = 2
)
