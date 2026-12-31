// 音频事件桥：把 sound 层的播放指令翻译成 core.AudioEvent。
//
// 上游在进程内直接驱动 PCM/MIDI 设备；Kizuna 的宿主统一负责播放。约定与
// 其它品牌的 audio 通道一致：Kind 0=BGM 1=SE 2=语音，3..5 是对应的停止类，
// 宿主按 Channel 替换/停止同一路声音。
package engine

import "kizuna/enginego/core"

// drainAudio 把声音状态机的命令按原顺序交给宿主播放器。
func (e *Engine) drainAudio() []core.AudioEvent {
	if e.Music == nil {
		return nil
	}
	events := e.Music.DrainEvents()
	out := make([]core.AudioEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, core.AudioEvent{
			Kind:          ev.Kind,
			Path:          ev.Path,
			Volume:        ev.Volume,
			Loop:          ev.Loop,
			Channel:       ev.Channel,
			Group:         0xFFFFFFFF,
			FadeInMS:      ev.FadeMS,
			Frames:        ev.Frames,
			HasLoopRegion: ev.LoopEndMS > ev.LoopStartMS,
			LoopStartMS:   ev.LoopStartMS,
			LoopEndMS:     ev.LoopEndMS,
			Serial:        ev.Serial,
		})
	}
	return out
}

// 宿主能报告 MP3 等只有解码器知道时长的音轨结束。
func (e *Engine) NotifyAudioCompleted(path string, _ bool, channel uint32) {
	e.NotifyAudioInstanceCompleted(path, false, channel, 0)
}

func (e *Engine) NotifyAudioInstanceCompleted(path string, _ bool, channel, serial uint32) {
	if e.Music != nil {
		e.Music.CompleteBGM(path, channel, serial)
	}
}
