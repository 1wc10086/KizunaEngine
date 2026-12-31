package runtime

import (
	"fmt"

	"kizuna/enginego/core"
)

// 本文件是 ONScripter_sound.cpp 的移植。宿主（Flutter）负责解码与播放，
// 引擎只产生 core.AudioEvent 并维护脚本可见的通道状态。

// core.AudioEvent.Kind 的取值，与宿主侧 KzAudioKind 一致。
const (
	sndKindBGM       = uint32(0)
	sndKindSE        = uint32(1)
	sndKindVoice     = uint32(2)
	sndKindStopBGM   = uint32(3)
	sndKindStopVoice = uint32(4)
	sndKindStopSE    = uint32(5)
	sndKindVolume    = uint32(7)
	sndKindStopAll   = uint32(9)
)

// sndNextSerial 返回下一个非零音频序号；宿主用它区分同一通道上的新旧事件。
func (e *Engine) sndNextSerial() uint32 {
	e.AudioSerial++
	if e.AudioSerial == 0 {
		e.AudioSerial++
	}
	return e.AudioSerial
}

// sndAppend 追加一条播放/音量指令。
func (e *Engine) sndAppend(kind uint32, path string, volume int, loop bool, channel int) {
	e.AudioEvents = append(e.AudioEvents, core.AudioEvent{
		Kind:    kind,
		Path:    path,
		Volume:  float64(volume) / 100,
		Loop:    loop,
		Channel: uint32(channel),
		Serial:  e.sndNextSerial(),
	})
}

// sndStop 追加一条停止指令；Path 留空表示停止整个类别。
func (e *Engine) sndStop(kind uint32, channel int) {
	e.AudioEvents = append(e.AudioEvents, core.AudioEvent{
		Kind:    kind,
		Channel: uint32(channel),
		Serial:  e.sndNextSerial(),
	})
}

// sndHasFile 报告归档里是否存在该文件。没有归档读者时交给宿主判断。
func (e *Engine) sndHasFile(name string) bool {
	if e.Script.Reader == nil {
		return true
	}
	return e.Script.Reader.FileLength(name) > 0
}

// PlaySound 对应 ONScripter::playSound。
//
// 原版在这里解码文件并交给 SDL_mixer；移植后只把「放什么、多大音量、
// 是否循环、哪个通道」写成事件。filename 保留剧本里的原始字节（可能不是
// UTF-8），由 session 负责物化为真实路径。
func (e *Engine) PlaySound(filename string, format int, loop bool, channel int) int {
	if filename == "" {
		return SoundNone
	}
	if channel < 0 || channel >= len(e.WaveChannels) {
		core.Logf("wave channel %d out of range", channel)
		return SoundNone
	}

	kind := sndKindSE
	volume := e.SeVolume
	switch channel {
	case MixBgmChannel, MixLoopBgmChannel0, MixLoopBgmChannel1:
		kind = sndKindBGM
		volume = e.MusicVolume
	case 0:
		kind = sndKindVoice
		volume = e.VoiceVolume
	}

	if format&SoundPreload != 0 {
		// 预载不播放，只登记通道占用。
		e.WaveChannels[channel] = filename
		e.WaveChannelLoop[channel] = loop
		return SoundChunk
	}

	e.sndAppend(kind, filename, volume, loop, channel)
	e.WaveChannels[channel] = filename
	e.WaveChannelLoop[channel] = loop
	if channel == MixBgmChannel {
		e.MusicFileName = filename
		e.MusicPlayLoopFlag = loop
	}

	switch {
	case format&SoundMusic != 0:
		return SoundMusic
	case format&SoundChunk != 0:
		return SoundChunk
	default:
		return SoundOther
	}
}

// PlayCDAudio 对应 ONScripter::playCDAudio。
// 没有 CD-ROM，cdaudio_flag 打开时只能记录一条日志；否则按原版顺序
// 尝试 cd/trackNN.{mp3,ogg,wav}。
func (e *Engine) PlayCDAudio() {
	if e.CdaudioFlag {
		core.Logf("cd audio is not supported on this host")
		return
	}
	if e.CurrentCdTrack < 0 {
		return
	}
	tracks := []struct {
		ext    string
		format int
	}{
		{".mp3", SoundMusic},
		{".ogg", SoundMusic},
		{".wav", SoundMusic | SoundChunk},
	}
	for _, track := range tracks {
		name := fmt.Sprintf("cd/track%02d%s", e.CurrentCdTrack, track.ext)
		if !e.sndHasFile(name) {
			continue
		}
		ret := e.PlaySound(name, track.format, e.CdPlayLoopFlag, MixBgmChannel)
		if ret == SoundMusic || ret == SoundChunk {
			return
		}
	}
}

// PlayMIDI 对应 ONScripter::playMIDI。
// 引擎不解码 MIDI，只把文件作为 BGM 事件交给宿主。
func (e *Engine) PlayMIDI(loopFlag bool) int {
	if e.MidiFileName == "" {
		core.Logf("midi playback is not supported without a file")
		return -1
	}
	e.sndAppend(sndKindBGM, e.MidiFileName, e.MusicVolume, loopFlag, MixBgmChannel)
	e.WaveChannels[MixBgmChannel] = e.MidiFileName
	e.WaveChannelLoop[MixBgmChannel] = loopFlag
	e.MidiPlayLoopFlag = loopFlag
	e.CurrentCdTrack = -2
	return 0
}

// PlayMPEG 对应 ONScripter::playMPEG。影片交给宿主解码器播放，
// 脚本在这里等宿主回报播完。
func (e *Engine) PlayMPEG(filename string, clickFlag, loopFlag bool) int {
	return e.sndPlayMovie(filename)
}

// PlayAVI 对应 ONScripter::playAVI。
func (e *Engine) PlayAVI(filename string, clickFlag bool) int {
	return e.sndPlayMovie(filename)
}

// sndPlayMovie 把影片路径交给宿主并等待 HostMovieDone。
func (e *Engine) sndPlayMovie(filename string) int {
	if !e.Video {
		core.Logf("skip movie %s (video disabled)", filename)
		return 0
	}
	if filename == "" {
		return 0
	}
	// playMPEG/playAVI 在打开播放器前先查资源，缺失的影片直接跳过。
	if !e.sndHasFile(filename) {
		core.Logf("onscripter: movie file not found: %s", filename)
		return 0
	}
	e.MoviePath = filename
	e.MovieSerial++
	defer func() { e.MoviePath = "" }()
	for {
		ev := e.yieldAndReceive(core.StepAwaitMovie)
		if ev.Kind == HostMovieDone {
			return 0
		}
		if ev.Kind == HostShutdown {
			return -1
		}
	}
}

// StopBGM 对应 ONScripter::stopBGM。
func (e *Engine) StopBGM(continueFlag bool) {
	e.Mp3fadeoutDurationInternal = 0

	e.sndStop(sndKindStopBGM, MixBgmChannel)
	e.WaveChannels[MixBgmChannel] = ""
	e.WaveChannelLoop[MixBgmChannel] = false

	if !continueFlag {
		e.MusicFileName = ""
		e.MusicPlayLoopFlag = false
		e.MusicBuffer = nil

		e.MidiFileName = ""
		e.MidiPlayLoopFlag = false

		e.CurrentCdTrack = -1
	}
}

// StopAllDWAVE 对应 ONScripter::stopAllDWAVE：停掉所有 WAVE 通道（不含 BGM）。
func (e *Engine) StopAllDWAVE() {
	sePlaying := false
	voicePlaying := false
	for ch := 0; ch < OnsMixChannels; ch++ {
		if e.WaveChannels[ch] == "" {
			continue
		}
		if ch == 0 {
			voicePlaying = true
		} else {
			sePlaying = true
		}
		e.WaveChannels[ch] = ""
		e.WaveChannelLoop[ch] = false
	}
	if voicePlaying {
		e.sndStop(sndKindStopVoice, 0)
	}
	if sePlaying {
		e.sndStop(sndKindStopSE, MixWaveChannel)
	}
}

// PlayClickVoice 对应 ONScripter::playClickVoice。
func (e *Engine) PlayClickVoice() {
	switch e.ClickstrState {
	case ClickNewpage:
		if name := e.ClickvoiceFileNames[ClickvoiceNewpage]; name != "" {
			e.PlaySound(name, SoundChunk, false, MixWaveChannel)
		}
	case ClickWait:
		if name := e.ClickvoiceFileNames[ClickvoiceNormal]; name != "" {
			e.PlaySound(name, SoundChunk, false, MixWaveChannel)
		}
	}
}

// NotifyAudioDone 由 session 在宿主报告播放完成时调用，释放通道。
func (e *Engine) NotifyAudioDone(channel uint32, voice bool) {
	if int(channel) >= len(e.WaveChannels) {
		return
	}
	e.WaveChannels[channel] = ""
	e.WaveChannelLoop[channel] = false
}

// sndAppendVolume 追加一条音量指令（原版 Mix_VolumeMusic 的替代）。
func (e *Engine) sndAppendVolume(volume, channel int) {
	e.AudioEvents = append(e.AudioEvents, core.AudioEvent{
		Kind:    sndKindVolume,
		Volume:  float64(volume) / 100,
		Channel: uint32(channel),
		Serial:  e.sndNextSerial(),
	})
}

// sndFadeDuration 返回本次淡入/淡出时长；跳过或按住 Ctrl 时立即完成。
func (e *Engine) sndFadeDuration(duration uint32) int {
	if e.SkipMode&(SkipNormal|SkipToEop) != 0 || e.CtrlPressedStatus != 0 {
		return 0
	}
	return int(duration)
}

// sndFadeBGMOut 对应 flushEventSub 的 BGM_FADEOUT 分支：按时间线性
// 降低音量，结束后停止 BGM。计时循环保持原版算法。
func (e *Engine) sndFadeBGMOut() {
	start := int(e.Mp3fadeStart)
	if start == 0 {
		start = e.Now()
	}
	for {
		cur := e.sndFadeDuration(e.Mp3fadeoutDurationInternal)
		elapsed := e.Now() - start
		if elapsed < 0 {
			elapsed = 0
		}
		if cur <= elapsed {
			break
		}
		volume := (cur - elapsed) * e.MusicVolume / cur
		e.sndAppendVolume(volume, MixBgmChannel)
		e.WaitTimerFrame()
	}
	e.sndAppendVolume(0, MixBgmChannel)
	e.StopBGM(false)
}

// sndFadeBGMIn 对应 flushEventSub 的 BGM_FADEIN 分支。
func (e *Engine) sndFadeBGMIn() {
	start := int(e.Mp3fadeStart)
	if start == 0 {
		start = e.Now()
	}
	for {
		cur := e.sndFadeDuration(e.Mp3fadeinDurationInternal)
		elapsed := e.Now() - start
		if elapsed < 0 {
			elapsed = 0
		}
		if cur <= elapsed {
			break
		}
		volume := elapsed * e.MusicVolume / cur
		e.sndAppendVolume(volume, MixBgmChannel)
		e.WaitTimerFrame()
	}
	e.sndAppendVolume(e.MusicVolume, MixBgmChannel)
	e.Mp3fadeinDurationInternal = 0
}
