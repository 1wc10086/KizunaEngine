package rt

import "strings"

// 宿主音频事件种类（core 协议口径：0=BGM 1=SE 2=VOICE 3=stopBgm 4=stopVoice
// 5=stopSe 7=volume 8=fadeOut 10=pause 11=resume）。
//
// 这些常量必须与 Flutter 侧 `KzAudioKind` 逐值一致：宿主按数值分派，错一位就
// 会把"暂停"当成"淡出"执行。6=voiceSequence 与 9=stopAll 由其它品牌使用，
// 本内核不产生，但保留编号空位以免将来冲突。
const (
	AudioKindBGM       = uint32(0)
	AudioKindSE        = uint32(1)
	AudioKindVoice     = uint32(2)
	AudioKindStopBGM   = uint32(3)
	AudioKindStopVoice = uint32(4)
	AudioKindStopSE    = uint32(5)
	AudioKindVolume    = uint32(7)
	AudioKindFadeOut   = uint32(8)
	AudioKindPause     = uint32(10)
	AudioKindResume    = uint32(11)
)

// audioKindFor 按资产路径分类音频种类。
//
// YU-RIS 的节点模型不携带 KIND 参数；官方播放层按路径归类（voice/ 目录是
// 音声、se/ 是效果音、其余是 BGM）。节点没有文件名时（例如容器节点）落回
// BGM：容器本身不出声，"停止"事件落到 BGM 槽不会误伤音声/效果音。
//
// 按**路径段**判定而不是任意子串：早期实现用 `contains("se/")`，会把
// `bgm/house/…`（段尾恰好是 "se/"）误判成效果音，宿主于是把 BGM 的停止事件
// 发到 SE 槽 —— 表现为"停 BGM 停不掉，反而掐掉音效"。段比较没有这个问题。
//
// 大小写用 strings.ToLower 而不是逐字节折小写：CP932 双字节字符的尾字节可能
// 落在 ASCII 大写区间（`コ`=83 52 的尾字节是 'R'），逐字节改写会改坏字符
// （yu-rt 的 VARACT 已踩过同类事故）。
func audioKindFor(path []byte) uint32 {
	p := strings.ToLower(strings.ReplaceAll(string(path), "\\", "/"))
	segments := strings.Split(p, "/")
	for _, seg := range segments {
		// 目录段整体相等，或以 voice/ボイス 开头的同类命名（voice_a、ボイス01）。
		if seg == "voice" || seg == "\u30dc\u30a4\u30b9" ||
			strings.HasPrefix(seg, "voice") || strings.HasPrefix(seg, "\u30dc\u30a4\u30b9") {
			return AudioKindVoice
		}
	}
	for _, seg := range segments {
		// 只认 `se` 整段或 `se_`/`se-` 前缀：`bgm/house/…` 的 "house" 段
		// 不能被当成效果音（早期 contains("se/") 就出过这个错）。
		if seg == "se" || strings.HasPrefix(seg, "se_") || strings.HasPrefix(seg, "se-") {
			return AudioKindSE
		}
	}
	return AudioKindBGM
}

// soundCommand 是既有 handler（handlers_extra.go applySoundCommand）的参数投影。
//
// 为什么保留这个零值结构而不是直接改 handler：handler 不在本文件的改动范围
// （FILE OWNERSHIP 只允许 sound*.go），而它的调用签名 `ApplySound(cmd)` 已经被
// 既有代码依赖。结构里那些 `*Present` 位是给**新**调用方补"参数在场但值为 0"
// 的语义用的（E=0 关节点、PAUSE=0 解除暂停这类官方行为），handler 不填它们，
// 由 ApplySound 的兼容适配器按"非零即在场"折算。
type soundCommand struct {
	id          []byte
	file        []byte
	filePresent bool
	play        int64
	pause       int64
	fade        int64
	end         int64
	loop        int64
	volume      float64
	hasVolume   bool
	pan         int64
	pitch       int64
	// enabled 是官方 E 参数（0 = 节点在表中但不参与混音）。
	enabled int64
	// start 是 START 指定的起始播放位置（毫秒）。
	start   int64
	restart int64

	// 以下 *Present 位只在直接构造 soundCommand 的新代码里使用。
	ePresent       bool
	playPresent    bool
	pausePresent   bool
	fadePresent    bool
	startPresent   bool
	restartPresent bool
	endPresent     bool
	loopPresent    bool
	panPresent     bool
	pitchPresent   bool
}

// SoundCommand 是官方 SOUND 的完整参数集（Option 语义：nil = 参数未出现）。
//
// 与参考 `state.rs::SoundCommand` 逐项对应。用指针而不是值+标志，是因为
// 官方处理体按"参数槽是否存在"分支（`0x684162 != 0` 建叶子、PLAY 是 0 仍要
// 停播），而零值无法区分"参数为 0"与"参数缺席"——这正是旧实现把 PLAY=0
// 当成"没给 PLAY"的根因。
type SoundCommand struct {
	ID   []byte
	File []byte
	// FilePresent 覆盖"参数在但值类型不符（File 未填）"的边角。
	FilePresent bool
	E           *int64
	Play        *int64
	Pause       *int64
	Fade        *int64
	Start       *int64
	Restart     *int64
	End         *int64
	Loop        *int64
	Volume      *int64
	Pan         *int64
	Pitch       *int64
	// AllowUnverifiedFile 是**适配器专用**开关：旧 handler（handlers_extra.go）
	// 不校验文件是否存在，若按官方口径"缺文件即整条命令不应用"，既有脚本会
	// 突然静音。设置它之后，候选探测**仍然会做**（装载器可用时），只是
	// "全部候选都不存在"时退化为"按候选名记录、照常处理后续参数"而不是
	// 返回 false —— 保证 handler 路径的可观察行为在装载器接线前后一致。
	//
	// 忠实路径（ApplySoundCommand 直接调用、不设本位）不退化：缺文件 ⇒ 整条
	// 命令不应用（官方 `FUN_0040c9b4()==1` 的 return 0）。
	AllowUnverifiedFile bool
}

// ApplyCommand 是 ApplySoundCommand 的公开别名（宿主/测试更愿意用这个名字）。
func (s *SoundState) ApplyCommand(cmd SoundCommand) bool { return s.ApplySoundCommand(cmd) }
