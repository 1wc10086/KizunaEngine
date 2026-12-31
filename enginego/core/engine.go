package core

import "unsafe"

type Step int

const (
	StepContinue    Step = 0
	StepAwaitInput  Step = 1
	StepAwaitChoice Step = 2
	StepAwaitSelect Step = 3
	StepWait        Step = 4
	StepFinished    Step = 5
	StepFaulted     Step = 6
	StepAwaitName   Step = 7
	// StepAwaitTitle 表示"引擎停在主界面（标题菜单）"。
	// 单独占一个 step 而不是复用 StepAwaitSelect：两者在宿主侧要画的东西完全不同
	// （地图要贴按钮图 + 命中掩码，标题要画菜单项），混用会让宿主分不清该渲染哪个。
	StepAwaitTitle Step = 8
	// StepAwaitMovie 表示"脚本在等影片播完"。
	// 影片由宿主的平台解码器播（引擎不解 MPEG-1），播放期间脚本必须停住：
	// 否则同一轮 run() 会把影片后面的对白全部执行掉，玩家看到的是
	// 影片还没播完、剧情已经跳过一大段。宿主播完调 OpMovieDone 才会继续。
	StepAwaitMovie Step = 9
)

type Info struct {
	Width      int
	Height     int
	Title      string
	Version    string
	SceneCount int
	EntryCount int
}

type Scene struct {
	ID     uint32
	Name   string
	Title  string
	Group  uint32
	Index  uint32
	Images []string
	// Unlocked 表示这个场景是否已在鉴赏里解锁（来自原引擎的全局存档）。
	Unlocked bool
}

type Slot struct {
	Index   uint32
	Title   string
	SavedAt string
	Summary string
	Exists  bool
}

type AudioEvent struct {
	Kind    uint32
	Path    string
	Volume  float64
	Loop    bool
	Channel uint32
	Group   uint32
	Names   []string
	Frames  uint32
	// StartMS is a device playback offset, not the engine's scheduling clock.
	StartMS uint32
	Paused bool
	Serial uint32
	// HasLoopRegion 表示 Loop 只在 [LoopStartMS, LoopEndMS) 内循环（Siglus
	// BGM 脚本条目的 [start,end,repeat] 区间，见 forms/bgm.rs）。未置位时
	// 宿主整文件循环——旧行为。LoopEndMS 应大于起始位置单位（毫秒）。
	HasLoopRegion bool
	LoopStartMS   uint32
	LoopEndMS     uint32
	// FadeInMS 是播放开始时的淡入时长（毫秒）；0 表示立即满音量（旧行为）。
	// 只在 start 类事件上有意义；宿主必须从 0 增益渐进，不能跳变。
	FadeInMS uint32
	// Rate 是播放倍速（JITAN 语音变速 1.0–4.0）；0 表示 1.0（旧行为）。
	Rate float64
}

type TextState struct {
	Speaker  string
	Text     string
	Awaiting uint32
}

type Choice struct {
	Name  string
	Value int32
	// Disabled 为真时宿主不得让玩家选择这一项（Siglus SELBTN 的
	// itemType=0「不可选」）。Value 仍保留原始编号，脚本侧序号不变。
	Disabled bool
}

const (
	PlaybackModeAuto uint32 = 1 << iota
	PlaybackModeSkip
)

type State struct {
	PlaybackModes uint32
	Bgm                  string
	PC                   uint32
	Scene                uint32
	Animating            bool
	WaitMs               uint32
	MessageWindowVisible bool
	// EngineMessageWindow 表示这一帧的对话框是引擎自己画进帧里的。
	// 宿主据此决定是否隐藏 Flutter 的 MessageBox：只靠设置开关不够，
	// 没有 [message window] 配置的作品仍需要 Flutter 兜底。
	EngineMessageWindow bool
	AwaitingName        bool
	// PromptIsYesNo 表示 AwaitingName 对应的不是文字输入，而是原引擎的
	// GetYesNoMessage：宿主应显示“是/否”而不是文本框。
	PromptIsYesNo bool
	// EnginePrompt 表示 emon 已经把 prompt 对话框画进帧里。宿主不能再叠
	// NameDialog；文字输入只保留一个透明的 IME 输入层。
	EnginePrompt     bool
	// PromptMaxLength 是 DIALOG[INPUTLIMIT] 的文本上限；0 表示无上限。
	PromptMaxLength uint32
	BackLogActive   bool
	ReplayActive     bool
	InstructionStart uint32
	NamePrompt       string
	// HostRequest 是引擎请求宿主执行的界面动作（打开设置、退出游戏等）。
	//
	// 引擎自己画不出 Flutter 的设置页，也不该直接关掉宿主页面；把"要做什么"
	// 放进每次状态快照里，由宿主按自己的路由处理。Serial 单调递增，宿主据此
	// 判断是不是新请求（同一请求会被状态轮询反复读到）。
	HostRequest       string
	HostRequestSerial uint32
	// MessageUnread 表示当前停在屏幕上的这句对白在显示前是“未读”。
	// 宿主用它实现原版「未読文章もスキップする」：关闭时，跳过遇到
	// 未读句子必须停下。必须由引擎在 markMessageRead 之前算出来，宿主
	// 自己无法区分“刚读到”和“以前读过”。
	MessageUnread bool
	// CeaseSkip/SkipUnread 是原版设置里的「選択肢でスキップを解除する」
	// 与「未読文章もスキップする」。宿主的自动推进逻辑据此决定何时停。
	CeaseSkip  bool
	SkipUnread bool
	// AutoWait 是「オート再生速度」（0..100，越大越快），来自引擎设置。
	// 宿主原来用固定文本长度公式，改了这个滑块也不会生效。
	AutoWait int
}

type TextUnit struct {
	ID   string
	File string
	Text string
}

// TextRevealBand is a clip segment relative to a text run's horizontal
// origin. Opacity is expressed in sixty-fourths.
type TextRevealBand struct {
	Left, Right int32
	Opacity uint8
}

// TextRevealMask is immutable once attached to a published run.
type TextRevealMask struct {
	Bands []TextRevealBand
}

// TextRun 是一段交给宿主绘制的文字。引擎不再把字形栅格进帧位图：布局
// （折行、基线、行距）仍由 Go 决定，Flutter 只负责用平台字体把这段文字
// 画到 (X, Y) 的基线上。这样既不需要内置 TTF，也保留了原版排版坐标。
//
// 坐标是引擎坐标系（与帧位图同尺寸）。Y 是文字基线，不是顶边：
// Flutter 的字体 ascent 与旧内嵌字体不同，按顶边对齐会让整行上下漂移。
type TextRun struct {
	Text string
	X    int32
	Y    int32
	Size int32
	// Color/Outline 均为 0xAARRGGBB。Outline 的 alpha 跟随正文淡出。
	Color   uint32
	Outline uint32
	// Shadow 为旧客户端保留的对角偏移；新客户端使用 ShadowX/ShadowY。
	Shadow int32
	// Color2 是 0xRRGGBB 渐变终点；HasColor2=false 时保持纯色。
	Color2    uint32
	HasColor2 bool
	Gradation uint32
	// 描边和阴影参数。阴影 X/Y 分开，避免斜向阴影被压成单轴偏移。
	StrokeColor uint32
	StrokeWidth int32
	ShadowX     int32
	ShadowY     int32
	ShadowColor uint32
	// Align 保留给宿主：0=左，1=居中，2=右。引擎已把 X 算成行的实际起点，
	// 宿主按左对齐绘制即可；字段保留是为了未来支持逐字重排。
	Align uint32
	// Width 是该行可用的最大宽度（0 表示不限制），用于宿主的调试与裁剪。
	Width int32
	// ClipWidth trims visible pixels from the right without changing line layout.
	ClipWidth int32
	RevealMask *TextRevealMask
	Bold  bool
	// FontFamily is a presentation hint; layout coordinates already belong to
	// the engine. A missing platform font falls back to the system face.
	FontFamily string
	// ImageAsset 非空表示这一段是**外字图像**（YURIS 的 CG 素材直接当字符画），
	// 不是字形文本：宿主应按这个资产名加载图片、按 ImageWidth/ImageHeight 缩放、
	// 按 ImageTint 着色后贴到 (X, Y)。此时 Text 为空串。
	//
	// 为什么要在协议里单独开一组字段：外字是引擎用「CG→SIZE2→MEIDO→MERGE2」
	// 归约出来的（见 rt/gfx_cgact.go 的 lowerGlyphChain），字形像素来自图片
	// 而不是系统字体，宿主必须自己解码图片才能画出来。
	ImageAsset  string
	ImageWidth  int32
	ImageHeight int32
	// ImageTint 是 0xRRGGBB 乘法着色（0 且 ImageHasTint=false 表示不着色）。
	ImageTint    uint32
	ImageHasTint bool
	// Rotation 是文字顺时针旋转角（度），绕 (X, Y) 旋转；0 表示不旋转。
	// Siglus 的旋转文字对象与斜置 MWND 需要它，旧宿主忽略该字段字段。
	Rotation float64
	// Alpha 是文字不透明度 0..1；HasAlpha=false 时按 1.0 处理（旧行为）。
	// 与对象 TR（透明度）联动，宿主绘制时必须乘进文字 alpha。
	Alpha    float32
	HasAlpha bool
	// Vertical 为真表示竖排（自上而下，列自右向左）。Size 仍是字高；
	// Width 是整块可用宽。宿主按竖排布局逐字摆放。
	Vertical bool

	// Order/Layer is the draw sorter of this run's source node in the engine
	// render tree. The host merges runs with DrawOps carrying the same
	// sorter space so text composites in the original layer order instead of
	// always painting on top.
	Order, Layer int32
	// WipeOrder/WipeLayer is the sorter WIPE partitions on (the top-level
	// OBJECT/MWND/BTNSEL sorter, shared by the whole subtree).
	WipeOrder, WipeLayer int32
	// WipePartition is the active WIPE band of this run: 0 when no wipe is
	// running, otherwise 1=under, 2=target, 3=over. The host routes target
	// text into the wipe scene render, under text below both scenes and over
	// text above the transition.
	WipePartition int32
	// WipeOld marks a run from the pre-wipe scene snapshot. The host paints
	// it into the old-scene pass so the transition crossfades real old text
	// against the new text instead of only fading the new one in.
	WipeOld bool

	// Seq is the DFS insertion ordinal of this run (1-based, 0 = none): the
	// first sprite index of its object group in the flattened sprite stream.
	// DrawOps carry Seq too, so the host merges the two streams by tree order
	// instead of comparing numeric sorters across sibling subtrees.
	// SeqBefore is set when the group drew no sprite: the run then belongs
	// before the op at Seq rather than at the same sorter.
	Seq       int32
	SeqBefore bool
}

// TextRunTopAligned marks Y as the top of the glyph cell in Align.
// Other runs use Y as the alphabetic baseline.
const TextRunTopAligned uint32 = 1 << 31

// TextRunPixelsPresent preserves text for the host's text consumers when the
// engine has already blended the glyph into the displayed frame.
const TextRunPixelsPresent uint32 = 1 << 30

// TextRunNoAntialias requests hard glyph edges. An unset bit preserves
// platform defaults for older engines and runs outside the dialogue window.
const TextRunNoAntialias uint32 = 1 << 29

type Frame struct {
	Width  int
	Height int
	Pixels []byte
}

type Engine interface {
	Open(dir string) (Info, error)
	Info() Info
	Start(entry uint32) (Step, error)
	Run(budget uint32) (Step, error)
	Advance() (Step, error)
	Choose(index uint32) (Step, error)
	Pointer(op uint32, x int32, y int32) (Step, error)
	Compose(dst unsafe.Pointer, n int) (bool, error)
	Scenes() []Scene
	Slots() []Slot
	Save(slot uint32, title string) error
	Load(slot uint32) (Step, error)
	AssetSize(path string) int
	ReadAsset(path string, dst unsafe.Pointer, n int) int
	Audio() []AudioEvent
	Text() TextState
	Choices() []Choice
	State() State
	TextList() []TextUnit
	LastError() string
}

// TextRunSignature 计算一组文字覆盖层的稳定指纹。协议层用它判断"位图没变但
// 文字变了"：逐字显示、悬停高亮、淡入都只改文字，不碰帧位图，宿主仍需要
// 一次新帧才能重画文字。FNV-1a 足够快（每帧几十条 run），也不需要加密强度。
func TextRunSignature(runs []TextRun) uint64 {
	const prime = 1099511628211
	hash := uint64(14695981039346656037)
	mix := func(value uint64) {
		hash ^= value
		hash *= prime
	}
	for i := range runs {
		run := &runs[i]
		// 外字段必须进入指纹：外字只有图像（Text 为空串），不含它们的话
		// 换字前后指纹相同，宿主不会发布新帧 —— 外字永远停在上一次的样子。
		for k := 0; k < len(run.ImageAsset); k++ {
			mix(uint64(run.ImageAsset[k]))
		}
		mix(uint64(uint32(run.ImageWidth)))
		mix(uint64(uint32(run.ImageHeight)))
		mix(uint64(run.ImageTint))
		if run.ImageHasTint {
			mix(1)
		}
		mix(uint64(uint32(run.X)))
		mix(uint64(uint32(run.Y)))
		mix(uint64(uint32(run.Size)))
		mix(uint64(run.Color))
		mix(uint64(run.Outline))
		mix(uint64(run.Color2))
		if run.HasColor2 {
			mix(1)
		}
		mix(uint64(run.Gradation))
		mix(uint64(run.StrokeColor))
		mix(uint64(uint32(run.StrokeWidth)))
		mix(uint64(uint32(run.Shadow)))
		mix(uint64(uint32(run.ShadowX)))
		mix(uint64(uint32(run.ShadowY)))
		mix(uint64(run.ShadowColor))
		mix(uint64(uint32(run.Width)))
		if run.ClipWidth > 0 {
			mix(uint64(uint32(run.ClipWidth)))
		}
		if run.RevealMask != nil {
			for _, band := range run.RevealMask.Bands {
				mix(uint64(uint32(band.Left)))
				mix(uint64(uint32(band.Right)))
				mix(uint64(band.Opacity))
			}
		}
		if run.Bold {
			mix(1)
		}
		if len(run.FontFamily)!=0 {
			mix(uint64(len(run.FontFamily)))
			for j:=0;j<len(run.FontFamily);j++ {mix(uint64(run.FontFamily[j]))}
		}
		// 旋转/透明/竖排必须进指纹：只改其中一项时宿主也要重绘该 run。
		mix(uint64(int64(run.Rotation * 1000)))
		if run.HasAlpha {
			mix(uint64(run.Alpha * 1000))
		}
		if run.Vertical {
			mix(1)
		}
		// The composite sorter decides where this run lands among the draw
		// ops: a reorder without any style change must still republish.
		mix(uint64(uint32(run.Order)))
		mix(uint64(uint32(run.Layer)))
		mix(uint64(uint32(run.WipeOrder)))
		mix(uint64(uint32(run.WipeLayer)))
		mix(uint64(uint32(run.WipePartition)))
		if run.WipeOld {
			mix(1)
		}
		mix(uint64(uint32(run.Seq)))
		if run.SeqBefore {
			mix(1)
		}
		mix(uint64(len(run.Text)))
		for j := 0; j < len(run.Text); j++ {
			mix(uint64(run.Text[j]))
		}
	}
	return hash
}
