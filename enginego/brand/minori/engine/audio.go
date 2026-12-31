package engine

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/audio"
	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/state"
)

// AudioKind 是宿主需要执行的一类媒体动作。
//
// 引擎只描述“谁在哪个通道以什么参数播放/停止”，路径物化和实际解码由 session
// 与 Flutter 完成，因此这里不依赖任何平台播放器。
type AudioKind uint8

const (
	AudioBGM AudioKind = iota
	AudioBGM2
	AudioSE
	AudioVoice
	AudioStopBGM
	AudioStopBGM2
	AudioStopSE
	AudioStopVoice
	AudioStopAll
)

// AudioCommand 是一条待交给宿主的音频命令。
type AudioCommand struct {
	Kind AudioKind
	Name string
	// Volume 是 0..1 的最终增益（已乘作品音量设置）。
	Volume float64
	// Pan 是 -100..100 的声像。
	Pan int32
	// Loop 只对 BGM/SE 有意义。
	Loop bool
	// Channel 是 SE 通道下标（0..15）或 BGM/语音通道。
	Channel uint32
	// FadeIn/FadeOut 是引擎 100Hz 时钟的 tick 数；0 表示立即。
	FadeIn  int64
	FadeOut int64
	// Muted 为真表示设置里关掉了这类声音；session 仍可保留事件用于状态恢复，
	// 但不应启动新的解码器。
	Muted bool
}

// AudioMixer 把 Minori 脚本的音频指令翻译成宿主命令，并记住每个通道的当前状态。
//
// 为什么在 Go 里维护通道表：宿主只负责播放，存档恢复和设置页改动音量时需要
// 重新发出“当前应该是什么”的命令；只看脚本的下一条指令无法知道上一首 BGM。
type AudioMixer struct {
	settings *state.Settings
	voiceKeys []string
	pending  []AudioCommand
	bgm      string
	bgm2     string
	voice    string
	se       [audio.MaxSEChannels]string
}

// NewAudioMixer 建一个混音状态；settings 由会话持有，引擎设置页会原地修改它。
func NewAudioMixer(settings *state.Settings) *AudioMixer {
	return &AudioMixer{settings: settings}
}

// Drain 取走本帧命令，保留通道状态。
func (m *AudioMixer) Drain() []AudioCommand {
	out := m.pending
	m.pending = nil
	return out
}

// BGM/BGM2/Voice/SE 返回通道当前资源名（空串表示没有）。
func (m *AudioMixer) BGM() string   { return m.bgm }
func (m *AudioMixer) BGM2() string  { return m.bgm2 }
func (m *AudioMixer) Voice() string { return m.voice }
func (m *AudioMixer) SE(channel int) string {
	if channel < 0 || channel >= len(m.se) {
		return ""
	}
	return m.se[channel]
}

func (m *AudioMixer) push(cmd AudioCommand) {
	if cmd.Volume < 0 {
		cmd.Volume = 0
	}
	if cmd.Volume > 1 {
		cmd.Volume = 1
	}
	m.pending = append(m.pending, cmd)
}

// PlayBGM 处理 .playBGM/.playBGM2。
func (m *AudioMixer) PlayBGM(p *format.PlayBgm) {
	if p == nil {
		return
	}
	secondary := p.Secondary
	if p.File.Tag == format.ArgStar {
		m.stopBGM(secondary, p.FadeOut())
		return
	}
	name, volume, pan := audio.ParseVolPan(p.File.String(), p.Volume())
	kind := AudioBGM
	muted := m.settings.MuteBGM
	base := m.settings.VolumeBGM
	channel := uint32(0)
	if secondary {
		kind = AudioBGM2
		channel = 1
	}
	// 文件名里的 [音量,声像] 先按脚本值缩放，再乘设置里的主音量。
	final := float64(volume) / 100 * float64(base) / 100
	m.push(AudioCommand{
		Kind: kind, Name: name, Volume: final, Pan: pan, Loop: true,
		Channel: channel, FadeIn: p.FadeIn(), FadeOut: p.FadeOut(), Muted: muted,
	})
	if secondary {
		m.bgm2 = name
	} else {
		m.bgm = name
	}
}

func (m *AudioMixer) stopBGM(secondary bool, fade int64) {
	kind := AudioStopBGM
	channel := uint32(0)
	if secondary {
		kind = AudioStopBGM2
		channel = 1
		m.bgm2 = ""
	} else {
		m.bgm = ""
	}
	m.push(AudioCommand{Kind: kind, Channel: channel, FadeOut: fade})
}

// PlaySE 处理 .playSE/.playSE2..16。
func (m *AudioMixer) PlaySE(p *format.PlaySe) {
	if p == nil {
		return
	}
	channel := p.ChannelIndex()
	if channel < 0 || channel >= audio.MaxSEChannels {
		return
	}
	if p.File.Tag == format.ArgStar {
		m.se[channel] = ""
		m.push(AudioCommand{Kind: AudioStopSE, Channel: uint32(channel), FadeOut: p.FadeOut()})
		return
	}
	base, muted := m.settings.SEMix(p.File.String())
	name, volume, pan := audio.ParseVolPan(p.File.String(), base)
	final := float64(volume) / 100
	m.se[channel] = name
	m.push(AudioCommand{
		Kind: AudioSE, Name: name, Volume: final, Pan: pan, Loop: p.Looping(),
		Channel: uint32(channel), FadeIn: p.FadeIn(), FadeOut: p.FadeOut(), Muted: muted,
	})
}

// PlayVoice 处理 .playVoice；name 为 `*` 表示停止语音。
func (m *AudioMixer) PlayVoice(name string) {
	m.StopVoice()
	if name == "*" { return }
	if i:=strings.LastIndexAny(name,"/\\");i>=0 { name=name[i+1:] }
	allowed, _ := m.settings.VoiceAllowed(name, m.voiceKeys)
	if !allowed || m.settings.MuteVoice {
		// 角色静音时原程序不发声；仍记录当前语音名会让“停止上一句”逻辑
		// 误以为有声音在播，所以这里直接当作没有播放。
		m.voice = ""
		return
	}
	file, volume, pan := audio.ParseVolPan(name, m.settings.VolumeVoice)
	m.voice = file
	m.push(AudioCommand{
		Kind: AudioVoice, Name: file, Volume: float64(volume) / 100, Pan: pan,
		Muted: m.settings.MuteVoice,
	})
}

// StopVoice 在推进对白时掐掉上一句语音。
func (m *AudioMixer) StopVoice() {
	if m.voice == "" {
		return
	}
	m.voice = ""
	m.push(AudioCommand{Kind: AudioStopVoice})
}

// StopAll 在回标题/退出时清空所有通道。
func (m *AudioMixer) StopAll() {
	m.bgm, m.bgm2, m.voice = "", "", ""
	m.se = [audio.MaxSEChannels]string{}
	m.push(AudioCommand{Kind: AudioStopAll})
}

// Restore 重放存档里的循环音频状态（BGM 与 SE），供读档后恢复。
func (m *AudioMixer) Restore(system map[string]string) {
	for _,secondary:=range []bool{false,true} {
		prefix,kind:= "bgm",AudioBGM
		if secondary { prefix,kind="bgm2",AudioBGM2 }
		if name:=system[prefix+"_Filename"];name!="" {
			file,_,pan:=audio.ParseVolPan(name,100)
			scriptVolume:=parsePercent(system[prefix+"_Volume"],100)
			volume:=scriptVolume*m.settings.VolumeBGM/100
			if secondary { m.bgm2=file } else { m.bgm=file }
			m.push(AudioCommand{Kind:kind,Name:file,Volume:float64(volume)/100,Pan:pan,Loop:true,Muted:m.settings.MuteBGM})
		} else if !secondary || m.bgm2!="" {
			m.stopBGM(secondary,0)
		}
	}
	for i := 0; i < audio.MaxSEChannels; i++ {
		key := audio.SEChannelNames[i] + "_Filename"
		name := system[key]
		if name == "" {
			continue
		}
		base, muted := m.settings.SEMix(name)
		file, volume, pan := audio.ParseVolPan(name, base)
		m.se[i] = file
		m.push(AudioCommand{Kind: AudioSE, Name: file, Volume: float64(volume) / 100, Pan: pan, Loop: true, Channel: uint32(i), Muted: muted})
	}
}

func parsePercent(value string, fallback int64) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return fallback
	}
	if n < 0 {
		return 0
	}
	if n > 100 {
		return 100
	}
	return n
}
