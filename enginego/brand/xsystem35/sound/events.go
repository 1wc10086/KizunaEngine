// 本文件定义音频控制层对宿主的事件协议。
//
// 对应上游：music.c 里对 mixer/SDL_mixer 的直接调用。本移植不真正播放音频：
// Manager 维护与上游相同的通道状态机，把"此刻该播什么"记录成 Event 队列，
// 由 session 转成 core.AudioEvent 交给 Flutter 播放。
//
// 与其它文件的边界：Manager（manager.go）产生事件；本文件只有数据类型和
// 通道编号约定，不含状态机。
package sound

// EventKind 是事件种类。
//
// 取值是宿主协议里的语义分类，不是上游的枚举（上游没有事件队列）。
type EventKind uint8

const (
	// EventPlay 开始播放一个文件。
	EventPlay EventKind = iota
	// EventStop 停止某个通道。
	EventStop
	// EventFade 从当前音量淡到 Volume，FadeMS 毫秒；Stop 表示淡出后停止。
	EventFade
	// EventPause 暂停某个通道（上游只有 MIDI 的 pause/unpause）。
	EventPause
	// EventResume 取消暂停。
	EventResume
	// EventVolume 立即改变某个通道的音量。
	EventVolume
)

// String 返回事件名的调试文本。
func (k EventKind) String() string {
	switch k {
	case EventPlay:
		return "play"
	case EventStop:
		return "stop"
	case EventFade:
		return "fade"
	case EventPause:
		return "pause"
	case EventResume:
		return "resume"
	case EventVolume:
		return "volume"
	default:
		return "unknown"
	}
}

// Event 是一条音频控制事件。
//
// 字段与任务契约一致：
//   - Kind    事件种类；
//   - Channel 宿主通道号（见下面的通道编号约定）；
//   - Path    已物化的音频文件绝对路径（WAV/MID/OGG/MP3）；停止类事件带上
//     该通道最后播放的路径，方便宿主按路径匹配；
//   - Volume  有效音量增益，0.0–1.0（与 core.AudioEvent.Volume 同量纲，
//     已经乘过 volume valancer）；
//   - Loop    宿主是否应循环播放。宿主协议只有布尔循环，上游的循环遍数
//     （loop>1）由 Manager 内部计数并在播完后发 EventStop；
//   - Stop    仅对 EventFade 有意义：淡出结束后停止；
//   - FadeMS  仅对 EventFade 有意义：淡入淡出时长；
//   - Serial  单调递增的事件序号，宿主用它丢弃过期事件。
type Event struct {
	Kind    EventKind
	Channel int
	Path    string
	Volume  float64
	Loop    bool
	Stop    bool
	FadeMS  int
	LoopStartMS uint32
	LoopEndMS uint32
	Serial  uint32
}

// 通道编号约定。
//
// 上游没有"通道号"这个概念：MIDI 是单独的 music 设备，PCM 是 mixer 的
// slot（0 = S 命令，1–128 = wavXXX，即 wav 通道 ch 对应 slot ch+1）。
// 宿主协议用 uint32 通道号区分播放器实例，因此这里给出稳定的映射：
//
//	MIDI                    -> 0
//	PCM slot s (0..128)      -> 1 + s
//	流式 BGM/CD             -> 0x100
//
// 这样 MIDI 与 S 命令（slot 0）不会撞号，wav 通道 ch 的宿主通道就是 ch+2。
const (
	// ChannelMIDI 是 MIDI 音乐通道。
	ChannelMIDI = 0
	// ChannelPCMBase 是 PCM slot 的起始通道号：slot s -> ChannelPCMBase+s。
	ChannelPCMBase = 1
	// ChannelBGM 给 CD 音轨和 ALD 流式 BGM 共用。
	ChannelBGM = 0x100
)

// PCMChannel 返回 PCM slot 对应的宿主通道号。
func PCMChannel(slot int) int { return ChannelPCMBase + slot }
