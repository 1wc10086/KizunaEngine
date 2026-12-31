package game

// 本文件把音频命令转成 AudioEvent，并维护 PC 存档需要的简化音频状态。
//
// 移植边界：这里不解码 PCM、不混音、不判断语音时长。宿主播放器消费
// AudioEvent 的原始 SystemEvent；只有菜单/地点所需的 BGM 号、语音名与
// 通道占用计数会被记录，供存档摘要与恢复提示使用。

import "kizuna/enginego/brand/systemnnn/script"

// 音频系统命令操作码（与参考 nnn::audio 常量一致）。
const (
	audioMusic         script.Word = 0x33330007
	audioVoice         script.Word = 0x33330008
	audioSound         script.Word = 0x33330009
	audioNextFadeSE    script.Word = 0x33330066
	audioNextFadeVoice script.Word = 0x33330067
	audioVolumeSE      script.Word = 0x33330068
	audioVolumeVoice   script.Word = 0x33330069
	audioVolumeMusic   script.Word = 0x3333006a
	audioSetVoiceFlag  script.Word = 0x3333006c
)

// isAudioCommand 判断操作码是否属于音频族。
func isAudioCommand(opcode script.Word) bool {
	switch opcode {
	case audioMusic, audioVoice, audioSound, audioNextFadeSE, audioNextFadeVoice,
		audioVolumeSE, audioVolumeVoice, audioVolumeMusic, audioSetVoiceFlag:
		return true
	}
	return false
}

// copySystemEvent 深拷贝事件参数；VM 的参数缓冲只在回调期间有效。
func copySystemEvent(event script.SystemEvent) script.SystemEvent {
	out := event
	if len(event.Parameters) > 0 {
		out.Parameters = append([]script.Value(nil), event.Parameters...)
	}
	return out
}

// queueAudio 记录一条音频事件（带脚本位置）。
func (s *Session) queueAudio(event script.SystemEvent) {
	s.audioEvents = append(s.audioEvents, AudioEvent{
		Script:  s.frame.Script,
		Word:    s.frame.Word,
		Command: copySystemEvent(event),
	})
}

// observeAudio 更新简化音频状态并记录事件。
func (s *Session) observeAudio(event *script.SystemEvent) {
	parameters := event.Parameters
	switch event.Opcode {
	case audioMusic:
		if len(parameters) >= 1 {
			if parameters[0] > 0 {
				s.audio.BGMNumber = parameters[0]
				if len(parameters) >= 2 {
					s.audio.BGMPlays = parameters[1]
				}
				if len(parameters) >= 3 {
					s.audio.BGMVolume = parameters[2]
				}
			} else {
				s.audio.BGMNumber = -1
			}
		}
	case audioVoice:
		if len(parameters) >= 2 && parameters[0] >= 0 && parameters[1] >= 0 && parameters[1] < 4 {
			channel := parameters[1]
			if event.HasText {
				s.audio.VoiceName[channel] = event.Text
			}
			s.audio.Voice[channel] = parameters[0]
			s.audio.VoiceSeen[channel]++
		}
	case audioSound:
		if len(parameters) >= 2 && parameters[0] >= 0 && parameters[1] >= 0 && parameters[1] < 4 {
			s.audio.Sound[parameters[1]] = parameters[0]
		}
	}
}

// resetAudio 清空一次性音频状态（读档/新游戏）。
func (s *Session) resetAudio() {
	s.audio = AudioSaveState{BGMNumber: -1}
}

// pcMusicEvent 构造 PC 恢复用的 BGM 事件；number 是 1 基脚本号。
func pcMusicEvent(number script.Value, plays, volume script.Value) script.SystemEvent {
	return script.SystemEvent{
		Opcode:     audioMusic,
		Parameters: []script.Value{number, plays, volume, 0, 0},
	}
}
