// SPDX-License-Identifier: MPL-2.0

package session

import (
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const (
	soundBGM       uint32 = 0
	soundSE        uint32 = 1
	soundVoice     uint32 = 2
	soundStopBGM   uint32 = 3
	soundStopVoice uint32 = 4
	soundStopSE    uint32 = 5
	soundVolume    uint32 = 7
	soundFade      uint32 = 8
	soundStopAll   uint32 = 9
	soundPause     uint32 = 10
	soundResume    uint32 = 11
	bgmChannel     uint32 = 0
	seBaseChannel  uint32 = 1
	seSlots               = 16
	voiceChannel          = seBaseChannel + seSlots
	soundNoGroup          = ^uint32(0)
)

const (
	bgmStopped = iota
	bgmPlaying
	bgmFading
	bgmPaused
)

// bgmPendingAction 是 BGM 淡出结束后的动作（Rust BgmPlayerSlot.pending 的
// PendingBgmActionKind）。淡出期间 bgmState 保持 bgmFading：BGM.CHECK 返回
// FADE_OUT，BGM.WAIT_FADE 继续等待，与 Rust check_state/is_fade_out_doing 一致。
type bgmPendingAction uint8

const (
	bgmPendingNone bgmPendingAction = iota
	bgmPendingStop
	bgmPendingPause
)

type soundInstance struct {
	path        string
	serial      uint32
	started     time.Time
	startSample int64
	sampleRate  int64
	loop        bool
	rate        float64 // 播放倍速（JITAN 语音变速；0=1.0）
	// BGM 区域（采样点）：loopStart=repeat_sample、loopEnd=end_sample。
	// loopEnd<=0 表示失败/未知（按整文件循环）；暂停用 elapsedBaseMS 累计
	// 已播时长，避免改写 startSample 破坏循环公式。
	loopStartSample, loopEndSample int64
	elapsedBaseMS                  int64
}

type soundState struct {
	nextSerial uint32
	// bgmChannelCur 是当前 BGM 使用的声道（0/1 轮转）：Rust 有
	// TNM_BGM_PLAYER_CNT=2 个播放器用于交叉淡入淡出；新曲在另一声道起播，
	// 旧曲在自己的声道上淡出（Dart 的 _channels 按 channel 独立保存 voice）。
	bgmChannelCur uint32
	bgm           soundInstance
	bgmName       string
	bgmState      int64
	bgmVolume     int64
	bgmFadeUntil  time.Time
	bgmPending    bgmPendingAction
	// bgmResumeAt 是 BGM.RESUME 具名 delay 的到期时间（Rust resume_script
	// 的 delay_deadline）：到期前保持暂停，由 TickFrame 恢复。
	bgmResumeAt                       time.Time
	bgmResumeFadeMS                   int64
	se                                [seSlots]soundInstance
	seVolume                          int64
	voice                             soundInstance
	voiceVolume, lastVoice, lastChara int64
	lastVoiceExtra                    bool
	lastVoicePath                     string
	// mouthTable 是当前 KOE 的 .vol.csv 口型表（60fps 一格，见 voice.go）。
	mouthTable                                                   []float32
	mouthKoeNo                                                   int64
	waitingForBGM, waitingForSE, waitingForVoice, waitingForFade bool
	key, returns                                                 bool
	// pcmchWaitActive 是 PCMCH.WAIT 的独立完成谓词（按通道状态判断），
	// 不再把 PCMCH 镜像到 voice 槽——那样会与正在播放的 KOE 互相干扰。
	pcmchWaitActive func() bool
}

var (
	_ core.AudioNotifier       = (*Session)(nil)
	_ core.SerialAudioNotifier = (*Session)(nil)
)

func (s *soundState) bgmCh() uint32 {
	if s.bgmChannelCur > 1 {
		s.bgmChannelCur = 0
	}
	return s.bgmChannelCur
}

func (h *hostBridge) soundEvent(kind, channel uint32, event core.AudioEvent) {
	event.Kind, event.Channel, event.Group = kind, channel, soundNoGroup
	h.audioEvents = append(h.audioEvents, event)
}

func (h *hostBridge) bgmCommand(op int32, args []vm.Value, returns bool) bool {
	s := &h.sound
	switch op {
	case vm.ELM_BGM_PLAY, vm.ELM_BGM_PLAY_ONESHOT, vm.ELM_BGM_PLAY_WAIT,
		vm.ELM_BGM_READY, vm.ELM_BGM_READY_ONESHOT:
		name := stringArg(args, 0)
		if requested, ok := namedSoundArg(args, 0); ok {
			name, _ = requested.AsStr()
		}
		if name == "" {
			// 空名不是未处理命令：原版记录后推 ok 继续。返回 false 会让
			// VM 把整条命令判为 fault，标题上一个资源缺失就整会话死。
			core.Logf("siglus: BGM.PLAY with empty name ignored")
			return true
		}
		loop := op == vm.ELM_BGM_PLAY || op == vm.ELM_BGM_READY
		wait := op == vm.ELM_BGM_PLAY_WAIT
		ready := op == vm.ELM_BGM_READY || op == vm.ELM_BGM_READY_ONESHOT
		if val, ok := namedSoundInt(args, 1); ok {
			loop = val != 0
		}
		if val, ok := namedSoundInt(args, 2); ok {
			wait = val != 0
		}
		// 淡入/淡出：Rust bgm.rs 用严格位置下标 arg_int(args,1/2)（args[0]
		// 是曲名，NamedArg 也占位），不能按"跳过非整数"取。READY 的位置参
		// 只有 fade_out（默认 100）；READY_ONESHOT 与 PLAY 族同序。
		fadeInMS, fadeOutMS := int64(0), int64(0)
		if v, ok := rawSoundInt(args, 1); ok {
			fadeInMS = v
		}
		if v, ok := rawSoundInt(args, 2); ok {
			fadeOutMS = v
		}
		if op == vm.ELM_BGM_READY {
			fadeInMS = 0
			fadeOutMS = 100
			if v, ok := rawSoundInt(args, 1); ok {
				fadeOutMS = v
			}
		}
		if val, ok := namedSoundInt(args, 4); ok {
			fadeInMS = val
		}
		if val, ok := namedSoundInt(args, 5); ok {
			fadeOutMS = val
		}
		if fadeInMS < 0 {
			fadeInMS = 0
		}
		if fadeOutMS < 0 {
			fadeOutMS = 0
		}
		// Rust bgm.rs：wait 变体强制 loop=false；随后 play_name_script 对
		// 同名且双方都循环的正在播放曲目直接 no-op（场景切换重复 PLAY
		// 不应把曲目从头重放）。
		if wait {
			loop = false
		}
		if s.bgmState == bgmPlaying && s.bgm.loop && loop &&
			strings.EqualFold(strings.TrimSpace(s.bgmName), strings.TrimSpace(name)) {
			h.markListenedByName(name, true)
			return true
		}
		file, start, loopEnd, repeat, bgmIdx := h.s.bgmResourceEx(name)
		if val, ok := namedSoundInt(args, 3); ok && val >= 0 {
			start = min(val, int64(^uint32(0)))
		}
		path, err := h.s.audioFileIdx("bgm", file, int64(bgmIdx))
		if err != nil {
			// 资源缺失/解码失败只记日志继续（与 SE/KOE 一致）：BGM 是
			// 背景层，丢一首不能让脚本死。wait 语义下也不进入等待，
			// 否则无声音源永远等不到完成回调。
			core.Logf("siglus: BGM.PLAY %s: %v", name, err)
			return true
		}
		// 双声道交接：新曲在另一声道起播，旧曲在旧声道上淡出/停止。
		oldCh := s.bgmCh()
		newCh := uint32(0)
		if oldCh == 0 {
			newCh = 1
		}
		if s.bgm.path != "" && s.bgmState != bgmStopped {
			if fadeOutMS > 0 {
				ms := min(fadeOutMS, 120000)
				h.soundEvent(soundFade, oldCh, core.AudioEvent{Frames: uint32((ms*60 + 999) / 1000)})
			} else {
				h.soundEvent(soundStopBGM, oldCh, core.AudioEvent{})
			}
		}
		rate := soundtrackRate(path)
		endSamples := loopEnd
		if endSamples < 0 && loop && rate > 0 {
			// 条目未给 end_sample（-1=文件末尾）：循环区间需要总时长，
			// 探测一次（按源路径缓存）。
			if dur := h.s.audioDurationMS(path); dur > 0 {
				endSamples = int64(dur) * rate / 1000
			}
		}
		if repeat < 0 {
			repeat = 0
		}
		if endSamples > 0 && repeat > endSamples {
			repeat = endSamples
		}
		hasLoopRegion := loop && rate > 0 && endSamples > repeat && endSamples > 0
		s.nextSerial++
		s.bgmResumeAt, s.bgmResumeFadeMS = time.Time{}, 0
		s.bgmPending, s.bgmFadeUntil = bgmPendingNone, time.Time{}
		s.bgm = soundInstance{
			path: path, serial: s.nextSerial, loop: loop && !wait,
			started: time.Now(), startSample: start, sampleRate: rate,
			loopStartSample: repeat, loopEndSample: endSamples,
		}
		// 没有有效循环区间时不要谎报 Loop（否则宿主整文件循环，与 Rust
		// has_loop_region=false 的单次/窗口播放不同）。
		if endSamples > 0 && repeat >= endSamples {
			s.bgm.loop = false
		}
		s.bgmName, s.bgmState = name, bgmPlaying
		if ready {
			s.bgmState = bgmPaused
		}
		h.markListenedByName(name, true)
		offset := uint32(0)
		if s.bgm.sampleRate > 0 {
			offset = uint32(min(int64(^uint32(0)), start*1000/s.bgm.sampleRate))
		}
		// Rust ready_slot 以 fade_in=0 起播（start_slot_internal 的 start_paused
		// 分支），READY 族即使带 fade_in 参数也不淡入。
		fadeInEvent := fadeInMS
		if ready {
			fadeInEvent = 0
		}
		event := core.AudioEvent{
			Path: path, Serial: s.bgm.serial, Volume: h.foldedVolume(0, float64(s.bgmVolume)/255),
			Loop: s.bgm.loop, StartMS: offset, Paused: ready,
			FadeInMS: uint32(min(fadeInEvent, int64(^uint32(0)))),
		}
		// 循环区间 [repeat, end)（Gameexe 条目 [4]=repeat [3]=end；只是
		// 起播位置 start 时从 start 播到 end，之后回到 repeat）。
		if hasLoopRegion && s.bgm.loop {
			event.HasLoopRegion = true
			event.LoopStartMS = uint32(min(int64(^uint32(0)), repeat*1000/s.bgm.sampleRate))
			event.LoopEndMS = uint32(min(int64(^uint32(0)), endSamples*1000/s.bgm.sampleRate))
		}
		s.bgmChannelCur = newCh
		h.soundEvent(soundBGM, newCh, event)
		if wait && !ready {
			h.waitForSound(true, false, false, false, false, returns)
		}
	case vm.ELM_BGM_STOP:
		if s.bgmState == bgmStopped {
			return true
		}
		ms := optionalSoundInt(args, 0, 100)
		if ms > 0 {
			ms = min(ms, 60000)
			s.bgmState = bgmFading
			s.bgmPending = bgmPendingStop
			s.bgmFadeUntil = time.Now().Add(time.Duration(ms) * time.Millisecond)
			h.soundEvent(soundFade, s.bgmCh(), core.AudioEvent{Frames: fadeFrames(ms)})
		} else {
			h.stopBGM()
		}
	case vm.ELM_BGM_PAUSE:
		// Rust bgm.rs PAUSE：fade=arg0（缺省 100）。pause_fade 先清掉未到的
		// resume delay；fade>0 时音量淡到 0 后才真正暂停（pending Pause），
		// 淡出期间 CHECK=FADE_OUT、WAIT_FADE 仍等待。
		ms := optionalSoundInt(args, 0, 100)
		if s.bgmState == bgmPlaying || s.bgmState == bgmPaused || s.bgmState == bgmFading {
			s.bgmResumeAt, s.bgmResumeFadeMS = time.Time{}, 0
		}
		if s.bgmState == bgmPlaying || s.bgmState == bgmFading {
			if ms > 0 {
				ms = min(ms, 60000)
				s.bgmState = bgmFading
				s.bgmPending = bgmPendingPause
				s.bgmFadeUntil = time.Now().Add(time.Duration(ms) * time.Millisecond)
				h.soundEvent(soundPause, s.bgmCh(), core.AudioEvent{Frames: fadeFrames(ms)})
			} else {
				h.pauseBGMNow()
			}
		}
	case vm.ELM_BGM_RESUME, vm.ELM_BGM_RESUME_WAIT:
		// Rust resume_script：RESUME 的具名 delay 到期前保持暂停
		// （delay_deadline），RESUME_WAIT 无 delay、立即恢复后再等。
		var delayMS int64
		if op == vm.ELM_BGM_RESUME {
			delayMS, _ = namedSoundInt(args, 0)
		}
		fadeMS := optionalSoundInt(args, 0, 0)
		if s.bgmState == bgmFading && s.bgmPending == bgmPendingPause {
			// 暂停淡出未完成时 resume：Rust 直接 resume 并清 pending。
			s.bgmPending, s.bgmFadeUntil = bgmPendingNone, time.Time{}
			s.bgmState = bgmPaused
		}
		if s.bgmState == bgmPaused {
			if delayMS > 0 {
				s.bgmResumeAt = time.Now().Add(time.Duration(delayMS) * time.Millisecond)
				s.bgmResumeFadeMS = fadeMS
			} else {
				h.resumeBGMChan(fadeMS)
			}
		}
		if op == vm.ELM_BGM_RESUME_WAIT {
			h.waitForSound(true, false, false, false, false, returns)
		}
	case vm.ELM_BGM_WAIT, vm.ELM_BGM_WAIT_KEY:
		h.waitForSound(true, false, false, false, op == vm.ELM_BGM_WAIT_KEY, returns)
	case vm.ELM_BGM_WAIT_FADE, vm.ELM_BGM_WAIT_FADE_KEY:
		h.waitForSound(false, false, false, true, op == vm.ELM_BGM_WAIT_FADE_KEY, returns)
	case vm.ELM_BGM_SET_VOLUME, vm.ELM_BGM_SET_VOLUME_MAX, vm.ELM_BGM_SET_VOLUME_MIN:
		setSoundVolume(&s.bgmVolume, op, vm.ELM_BGM_SET_VOLUME_MAX, vm.ELM_BGM_SET_VOLUME_MIN, args)
		fadeMS := int64(0)
		if op == vm.ELM_BGM_SET_VOLUME {
			fadeMS = optionalSoundInt(args, 1, 0)
		} else {
			fadeMS = optionalSoundInt(args, 0, 0)
		}
		ev := core.AudioEvent{Volume: h.foldedVolume(0, float64(s.bgmVolume)/255)}
		if ms := min(max(fadeMS, 0), 120000); ms > 0 {
			ev.Frames = fadeFrames(ms)
		}
		// Rust set_volume_raw_fade 只作用在 players 里的活动槽：旧曲在交接时
		// 已移入 retired，所以只发当前声道。
		if s.bgmState != bgmStopped {
			h.soundEvent(soundVolume, s.bgmCh(), ev)
		}
	case vm.ELM_BGM_GET_VOLUME:
		h.StackPush(vm.IntValue(s.bgmVolume))
	case vm.ELM_BGM_GET_REGIST_NAME:
		h.StackPush(vm.StrValue(s.bgmName))
	case vm.ELM_BGM_CHECK:
		h.StackPush(vm.IntValue(s.bgmState))
	case vm.ELM_BGM_GET_PLAY_POS:
		h.StackPush(vm.IntValue(s.elapsedSamples()))
	default:
		return false
	}
	return true
}

func (h *hostBridge) stopBGM() {
	h.sound.bgmState, h.sound.bgm = bgmStopped, soundInstance{}
	h.sound.bgmFadeUntil = time.Time{}
	h.sound.bgmPending = bgmPendingNone
	h.sound.bgmResumeAt, h.sound.bgmResumeFadeMS = time.Time{}, 0
	h.soundEvent(soundStopBGM, h.sound.bgmCh(), core.AudioEvent{})
}

// pauseBGMNow 立即暂停：累计已播时长并清 started（Rust pause 的 paused_at 分支）。
func (h *hostBridge) pauseBGMNow() {
	s := &h.sound
	if !s.bgm.started.IsZero() {
		s.bgm.elapsedBaseMS += time.Since(s.bgm.started).Milliseconds()
	}
	s.bgm.started = time.Time{}
	s.bgmState = bgmPaused
	s.bgmFadeUntil = time.Time{}
	s.bgmPending = bgmPendingNone
	h.soundEvent(soundPause, s.bgmCh(), core.AudioEvent{})
}

// finishBGMPause 在暂停淡出的截止时间收尾（host.go TickFrame）。淡出期间音频
// 仍在播放，按 Rust「paused_at 之前都算已播」口径把这段计入 elapsedBaseMS。
func (h *hostBridge) finishBGMPause() {
	s := &h.sound
	if !s.bgm.started.IsZero() {
		s.bgm.elapsedBaseMS += time.Since(s.bgm.started).Milliseconds()
	}
	s.bgm.started = time.Time{}
	s.bgmState = bgmPaused
	s.bgmFadeUntil = time.Time{}
	s.bgmPending = bgmPendingNone
	// 宿主淡出通常已在终点暂停；补一条普通 pause 是幂等的（若淡出被取消，
	// 它也保证音频真的停在暂停态）。
	h.soundEvent(soundPause, s.bgmCh(), core.AudioEvent{})
}

// resumeBGMChan 立即恢复当前暂停的 BGM（Rust resume_script 的无 delay 路径）。
// fadeMS>0 时发带帧数的 resume，宿主从 0 音量淡入到当前目标音量。
func (h *hostBridge) resumeBGMChan(fadeMS int64) {
	s := &h.sound
	s.bgmResumeAt, s.bgmResumeFadeMS = time.Time{}, 0
	if !s.bgm.started.IsZero() {
		// 暂停淡出未完成就 resume：Rust paused_for=0，淡出期间算已播。
		s.bgm.elapsedBaseMS += time.Since(s.bgm.started).Milliseconds()
	}
	s.bgm.started = time.Now()
	s.bgmState = bgmPlaying
	s.bgmFadeUntil = time.Time{}
	s.bgmPending = bgmPendingNone
	ev := core.AudioEvent{}
	if ms := min(max(fadeMS, 0), 120000); ms > 0 {
		ev.Frames = fadeFrames(ms)
	}
	h.soundEvent(soundResume, s.bgmCh(), ev)
}

// tickBGMResume 到期恢复带 delay 的 BGM（host.go TickFrame 每帧调用）。
func (h *hostBridge) tickBGMResume(now time.Time) {
	s := &h.sound
	if s.bgmState != bgmPaused || s.bgmResumeAt.IsZero() || now.Before(s.bgmResumeAt) {
		return
	}
	h.resumeBGMChan(s.bgmResumeFadeMS)
}

func (s *soundState) elapsedSamples() int64 {
	b := &s.bgm
	if b.sampleRate <= 0 {
		return b.startSample
	}
	elapsedMS := b.elapsedBaseMS
	if s.bgmState == bgmPlaying && !b.started.IsZero() {
		elapsedMS += time.Since(b.started).Milliseconds()
	}
	elapsed := elapsedMS * b.sampleRate / 1000
	// Rust BgmPlayerSlot::play_pos_samples：有循环区间时先播 [start,
	// restart) 的引导段，再在 [restart, end) 内取模；没有循环区间则停在
	// 播放窗末尾。
	if b.loop && b.loopStartSample < b.loopEndSample {
		restart, end, start := b.loopStartSample, b.loopEndSample, b.startSample
		span := end - restart
		if span <= 0 {
			return end
		}
		if start < restart {
			intro := restart - start
			if elapsed < intro {
				return start + elapsed
			}
			return restart + (elapsed-intro)%span
		}
		return restart + elapsed%span
	}
	pos := b.startSample + elapsed
	if !b.loop && b.loopEndSample > b.startSample && pos > b.loopEndSample {
		pos = b.loopEndSample
	}
	return pos
}

func (h *hostBridge) seCommand(op int32, args []vm.Value, returns bool) bool {
	s := &h.sound
	switch op {
	case vm.ELM_SE_PLAY, vm.ELM_SE_PLAY_BY_SE_NO, vm.ELM_SE_PLAY_BY_FILE_NAME:
		name := stringArg(args, 0)
		seIdx := int64(-1)
		if op != vm.ELM_SE_PLAY_BY_FILE_NAME && h.s.gameexe != nil {
			seIdx = intArg(args, 0)
			name, _ = h.s.gameexe.GetIndexedUnquoted("SE", int(seIdx))
		}
		if name == "" {
			return true
		}
		if path, err := h.s.audioFileIdxTry([]string{"wav", "se", "pcm"}, name, seIdx); err == nil {
			index := s.effectSlot()
			s.nextSerial++
			s.se[index] = soundInstance{path: path, serial: s.nextSerial, started: time.Now()}
			h.soundEvent(soundSE, seBaseChannel+uint32(index), core.AudioEvent{
				Path: path, Volume: h.foldedVolume(3, float64(s.seVolume)/255), Serial: s.nextSerial,
			})
		} else {
			core.Logf("siglus: SE.PLAY %s: %v", name, err)
		}
	case vm.ELM_SE_PLAY_BY_KOE_NO:
		// 按角色语音表编号解析成品路径，直接在 SE 通道播放（Rust
		// se.rs PLAY_BY_KOE_NO 回落 store_or_push_se_prop 前先走 voice 表）。
		if h.s != nil {
			if path, err := h.s.voiceFile(intArg(args, 0)); err == nil && path != "" {
				index := s.effectSlot()
				s.nextSerial++
				s.se[index] = soundInstance{path: path, serial: s.nextSerial, started: time.Now()}
				h.soundEvent(soundSE, seBaseChannel+uint32(index), core.AudioEvent{
					Path: path, Volume: h.foldedVolume(3, float64(s.seVolume)/255), Serial: s.nextSerial,
				})
			} else {
				core.Logf("siglus: SE.PLAY_BY_KOE_NO %d: %v", intArg(args, 0), err)
				// Rust se.rs 失败时回落 store_or_push_se_prop（由 DispatchForm
				// 调 storeOrPushProp 完成属性存取）。
				return false
			}
		} else {
			return false
		}
	case vm.ELM_SE_STOP:
		// 带淡出时长时发 fade 事件（Frames=毫秒×60/1000），否则立即停。
		fadeMS := optionalSoundInt(args, 0, 0)
		ms := min(max(fadeMS, 0), 120000)
		for i, se := range s.se {
			if se.path == "" {
				continue
			}
			if ms > 0 {
				h.soundEvent(soundFade, seBaseChannel+uint32(i), core.AudioEvent{Frames: fadeFrames(ms)})
			} else {
				h.soundEvent(soundStopSE, seBaseChannel+uint32(i), core.AudioEvent{})
			}
		}
		// Rust Slot 在淡出期间 is_playing 即为 false（fade_until 置位），宿主
		// 淡出到点后直接停声、不会再发完成通知；这里同步清槽，SE.CHECK/WAIT
		// 不会一直挂着。
		clear(s.se[:])
	case vm.ELM_SE_CHECK:
		if s.hasSE() {
			h.StackPush(vm.IntValue(1))
		} else {
			h.StackPush(vm.IntValue(0))
		}
	case vm.ELM_SE_WAIT, vm.ELM_SE_WAIT_KEY:
		h.waitForSound(false, true, false, false, op == vm.ELM_SE_WAIT_KEY, returns)
	case vm.ELM_SE_SET_VOLUME, vm.ELM_SE_SET_VOLUME_MAX, vm.ELM_SE_SET_VOLUME_MIN:
		setSoundVolume(&s.seVolume, op, vm.ELM_SE_SET_VOLUME_MAX, vm.ELM_SE_SET_VOLUME_MIN, args)
		fadeMS := int64(0)
		if op == vm.ELM_SE_SET_VOLUME {
			fadeMS = optionalSoundInt(args, 1, 0)
		} else {
			fadeMS = optionalSoundInt(args, 0, 0)
		}
		ev := core.AudioEvent{Volume: h.foldedVolume(3, float64(s.seVolume)/255)}
		if ms := min(max(fadeMS, 0), 120000); ms > 0 {
			ev.Frames = fadeFrames(ms)
		}
		for i, se := range s.se {
			if se.path != "" {
				h.soundEvent(soundVolume, seBaseChannel+uint32(i), ev)
			}
		}
	case vm.ELM_SE_GET_VOLUME:
		h.StackPush(vm.IntValue(s.seVolume))
	default:
		return false
	}
	return true
}

func (s *soundState) effectSlot() int {
	oldest := 0
	for i := range s.se {
		if s.se[i].path == "" {
			return i
		}
		if s.se[i].started.Before(s.se[oldest].started) {
			oldest = i
		}
	}
	return oldest
}

func (s *soundState) hasSE() bool {
	for _, item := range s.se {
		if item.path != "" {
			return true
		}
	}
	return false
}

func (s *soundState) blocked() bool {
	return (s.waitingForBGM && s.bgmState == bgmPlaying && !s.bgm.loop) ||
		(s.waitingForFade && s.bgmState == bgmFading) ||
		(s.waitingForSE && s.hasSE()) ||
		(s.waitingForVoice && s.voice.path != "") ||
		(s.pcmchWaitActive != nil && s.pcmchWaitActive())
}

func (h *hostBridge) waitForSound(bgm, se, voice, fade, key, returns bool) {
	s := &h.sound
	s.waitingForBGM, s.waitingForSE, s.waitingForVoice, s.waitingForFade = bgm, se, voice, fade
	if !s.blocked() {
		if returns {
			h.StackPush(vm.IntValue(0))
		}
		return
	}
	s.key, s.returns = key, returns
	h.waitKind = waitAudio
	h.blockGen++
	h.RequestProcBoundary(vm.ProcAudioWait)
}

func (h *hostBridge) endAudioWait(result int64) {
	s := &h.sound
	h.waitKind = waitNone
	h.blockGen++
	if s.returns {
		h.StackPush(vm.IntValue(result))
	}
	s.waitingForBGM, s.waitingForSE, s.waitingForVoice, s.waitingForFade = false, false, false, false
	s.key, s.returns = false, false
	s.pcmchWaitActive = nil
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.NotifyAudioInstanceCompleted(file, voice, channel, 0)
}

func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return
	}
	state := &s.host.sound
	if channel == voiceChannel && voice {
		if state.voice.path == file && (serial == 0 || serial == state.voice.serial) {
			state.voice = soundInstance{}
		}
		return
	}
	if voice {
		return
	}
	if channel == state.bgmCh() {
		if state.bgm.path == file && (serial == 0 || serial == state.bgm.serial) {
			state.bgmState, state.bgm = bgmStopped, soundInstance{}
		}
	} else if channel >= seBaseChannel && channel < seBaseChannel+seSlots {
		entry := &state.se[channel-seBaseChannel]
		if entry.path == file && (serial == 0 || serial == entry.serial) {
			*entry = soundInstance{}
		}
	} else if channel >= pcmBaseChannel && channel < pcmBaseChannel+pcmMaxChannels {
		s.host.clearPCMChannel(channel-pcmBaseChannel, file, serial)
	}
}

func optionalSoundInt(args []vm.Value, index int, fallback int64) int64 {
	if index < len(args) {
		if n, ok := args[index].AsI64(); ok {
			return n
		}
	}
	return fallback
}

// rawSoundInt 严格按位置取整数（Rust bgm.rs 的 arg_int）：NamedArg 也占一个
// 下标，值经 AsI64 穿透 NamedArg；越界或该位置不是整数时返回 false。
func rawSoundInt(args []vm.Value, index int) (int64, bool) {
	if index < 0 || index >= len(args) {
		return 0, false
	}
	return args[index].AsI64()
}

// fadeFrames 把毫秒淡入淡出换算成音频事件的 60fps 帧数（向上取整，短淡出
// 不会变成 0=立即停止）。
func fadeFrames(ms int64) uint32 {
	if ms <= 0 {
		return 0
	}
	return uint32(min((ms*60+999)/1000, int64(^uint32(0))))
}

// bgmPausedLike 报告 BGM 是否已暂停或正在淡出到暂停。Rust pause_fade 一开始就
// 置 pause_flag，暂停淡出期间的存档应按暂停记录（bgmState 此时仍是 bgmFading）。
func (s *soundState) bgmPausedLike() bool {
	return s.bgmState == bgmPaused ||
		(s.bgmState == bgmFading && s.bgmPending == bgmPendingPause)
}

func namedSoundArg(args []vm.Value, id int32) (vm.Value, bool) {
	for _, v := range args {
		if v.Kind == vm.VNamed && v.Name == id {
			return v.Unwrap(), true
		}
	}
	return vm.Value{}, false
}

func namedSoundInt(args []vm.Value, id int32) (int64, bool) {
	v, ok := namedSoundArg(args, id)
	if !ok {
		return 0, false
	}
	return v.AsI64()
}

func setSoundVolume(dst *int64, op, maximum, minimum int32, args []vm.Value) {
	switch op {
	case maximum:
		*dst = 255
	case minimum:
		*dst = 0
	default:
		*dst = min(255, max(0, optionalSoundInt(args, 0, *dst)))
	}
}

func (s *Session) bgmResource(name string) (string, int64) {
	file, start, _, _, _ := s.bgmResourceEx(name)
	return file, start
}

// bgmResourceEx 取 BGM 条目的 (文件, start, end, repeat, 表下标)：
// 条目项 [2]=startSample [3]=endSample [4]=repeatSample（采样点口径）。
func (s *Session) bgmResourceEx(name string) (string, int64, int64, int64, int) {
	if s.gameexe != nil {
		count := min(4096, s.gameexe.IndexedCount("BGM"))
		for i := range count {
			entry, ok := s.gameexe.GetIndexedEntry("BGM", i)
			if !ok || len(entry.ValueItems) < 2 || !strings.EqualFold(trimQuotes(entry.ValueItems[0]), name) {
				continue
			}
			file := trimQuotes(entry.ValueItems[1])
			if file == "" {
				continue
			}
			at := func(idx int, def int64) int64 {
				if idx < len(entry.ValueItems) {
					if v, err := strconv.ParseInt(trimQuotes(entry.ValueItems[idx]), 10, 64); err == nil {
						return v
					}
				}
				return def
			}
			return file, max(0, at(2, 0)), at(3, -1), at(4, 0), i
		}
	}
	return strings.TrimSpace(name), 0, -1, 0, -1
}

func soundtrackRate(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0
	}
	// 完整页扫描探采样率（format.ProbeOggVorbis）；旧的只读头部窗口会漏掉
	// id 头不在首页的流。WAV 只需 fmt 块，读头部窗口解析即可。
	if info, ok := format.ProbeOggVorbis(f, st.Size()); ok && info.SampleRate > 0 {
		return int64(info.SampleRate)
	}
	var header [64 << 10]byte
	n, _ := f.ReadAt(header[:], 0)
	if n >= 28 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WAVE" {
		for i := 12; i+16 <= n; i++ {
			if string(header[i:i+4]) == "fmt " {
				return int64(binary.LittleEndian.Uint32(header[i+12 : i+16]))
			}
		}
		if string(header[8:16]) == "WAVEfmt " {
			return int64(binary.LittleEndian.Uint32(header[24:28]))
		}
	}
	return 0
}
