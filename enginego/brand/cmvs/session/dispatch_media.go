// 音频与影片分派。
//
// 音频：引擎只发事件（core.AudioEvent），解码与混音由 Flutter 的 fvp/SoLoud
// 做。事件 Kind 与全仓协议一致：0 BGM、1 SE、2 语音、3 停BGM、4 停语音、
// 5 停SE、7 音量、8 淡出（Frames 为 60fps 帧数）、9 停全部。
// 音量一律由 Go 侧把原版的 0..256 乘积链算完再发绝对增益（/256），
// 与 siglus 的做法相同：宿主不用再猜原版的 master*se>>8 规则。
package session

import (
	"fmt"
	"math"

	"kizuna/enginego/core"
)

// 音频事件 Kind（与 Dart protocol_consts 的 KzAudioKind 对齐）。
const (
	auBGM       = 0
	auSE        = 1
	auVoice     = 2
	auStopBGM   = 3
	auStopVoice = 4
	auStopSE    = 5
	auVolume    = 7
	auFadeOut   = 8
	auStopAll   = 9
)

const seChannels = 5

// isAudioCmd 判断是否音频家族（CMVS 0xa0.. 与 CVNS 0x4a0.. / 0x4ef / 0x4ff）。
func isAudioCmd(cmd uint16) bool {
	if cmd >= 0xa0 && cmd <= 0xb7 {
		return true
	}
	switch cmd {
	case 0xba, 0x238, 0x239, 0x23a, 0x23b, 0x23c, 0x23d, 0x23e, 0x23f, 0x241,
		0x2d6, 0x2d7, 0x2d8, 0x2d9, 0x2da, 0x2db, 0x2dc, 0x2dd, 0xaf:
		return true
	}
	if cmd >= 0x4a0 && cmd <= 0x4c7 {
		return true
	}
	return cmd == 0x4ef || cmd == 0x4ff || cmd == 0x4ac
}

// effectiveGain256 按 Rust 的无符号乘积链算有效音量：master*kind>>8，
// 再乘单次音量(>0 时) >>8。volume<=0 表示用 100%（原版约定）。
func (s *Session) effectiveGain256(kindVolume uint32, volume int32) float64 {
	eff := s.settings.master * kindVolume >> 8
	if volume > 0 {
		eff = uint32(volume) * eff >> 8
	}
	if eff > 256 {
		eff = 256
	}
	return float64(eff) / 256.0
}

func (s *Session) cvnsGainPercent(volPercent uint32, vol int32) float64 {
	// CVNS 是百分比链：(kind%/100) 再乘单次百分比，近似为浮点乘积。
	g := float64(volPercent) / 100.0
	if vol > 0 {
		g *= float64(vol) / 100.0
	}
	if g > 1 {
		g = 1
	}
	return g
}

// startAudio 取资源、物化并发出播放事件；enabled=false 时只完成命令不发事件（与 Rust 一致）。
func (s *Session) startAudio(tableCmd uint16, name []byte, ev core.AudioEvent, enabled bool) (string, float64, bool, error) {
	if !enabled {
		return "", ev.Volume, false, nil
	}
	data, ok, err := s.readAudioBytes(tableCmd, name)
	if err != nil {
		return "", 0, false, err
	}
	if !ok {
		return "", 0, false, nil
	}
	path, err := s.materializeAudio(name, data)
	if err != nil {
		return "", 0, false, err
	}
	return path, ev.Volume, true, nil
}

func (s *Session) cmdAudio(c *callCtx) (bool, error) {
	if c.cmd >= 0x400 {
		return s.cmdAudioCvns(c)
	}
	return s.cmdAudioCmvs(c)
}

func (s *Session) cmdAudioCmvs(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0xa0, 0xa4: // play BGM (pair)
		pair := c.cmd == 0xa4
		primary, err := c.argS(1)
		if err != nil {
			return false, err
		}
		var secondary []byte
		base := 1
		if pair {
			secondary, err = c.argS(2)
			if err != nil {
				return false, err
			}
			base = 2
		}
		fadeMS, err := c.arg(base + 1)
		if err != nil {
			return false, err
		}
		loopedRaw, err := c.arg(base + 2)
		if err != nil {
			return false, err
		}
		if len(primary) >= 32 || len(secondary) >= 32 {
			return false, fmt.Errorf("cmvs: BGM file name exceeds the 32-byte device limit")
		}
		vol := s.effectiveGain256(s.settings.bgm, -1)
		if len(primary) > 0 && s.settings.bgmOn {
			path, _, ok, err := s.startAudio(strMusic, primary, core.AudioEvent{Kind: auBGM, Volume: vol, Loop: loopedRaw != 0, FadeInMS: fadeMS}, true)
			if err != nil {
				return false, err
			}
			if ok {
				s.audioSerial++
				s.pushAudio(core.AudioEvent{Kind: auBGM, Path: path, Volume: vol, Loop: loopedRaw != 0, FadeInMS: fadeMS, Serial: s.audioSerial, Channel: 0})
			}
		}
		s.bgmName = decodeText(primary)
		s.bgmNames = [2][]byte{append([]byte(nil), primary...), append([]byte(nil), secondary...)}
		n := 3
		if pair {
			n = 4
		}
		return c.finish(n)
	case 0xa1: // stop BGM: 不弹栈（Rust 0x4000）
		s.pushAudio(core.AudioEvent{Kind: auStopBGM})
		s.bgmName = ""
		s.bgmNames = [2][]byte{}
		return c.finish(0)
	case 0xa2: // fade BGM out
		fadeMS, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auFadeOut, Frames: msToFrames(fadeMS)})
		s.bgmName = ""
		s.bgmNames = [2][]byte{}
		return false, nil
	case 0xa6, 0xaf: // voice play (af 带 rate)
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		volV, err := c.argI(3)
		if err != nil {
			return false, err
		}
		startF, err := c.arg(4)
		if err != nil {
			return false, err
		}
		rate := float64(1)
		nArgs := 4
		if c.cmd == 0xaf {
			rateRaw, err := c.arg(5)
			if err != nil {
				return false, err
			}
			rate = float64(math.Float32frombits(rateRaw))
			if rate < 1.0 || rate > 3.0 {
				rate = 1.0
			}
			nArgs = 5
		}
		if ch >= 4 {
			return false, fmt.Errorf("cmvs: voice channel outside 0..3")
		}
		if len(name) >= 32 {
			return false, fmt.Errorf("cmvs: voice file name exceeds the 32-byte device limit")
		}
		vol := s.effectiveGain256(s.settings.voice, volV)
		started := false
		if s.settings.voiceOn {
			path, _, ok, err := s.startAudio(strVoice, name, core.AudioEvent{Kind: auVoice, Volume: vol}, true)
			if err != nil {
				return false, err
			}
			if ok {
				s.audioSerial++
				s.pushAudio(core.AudioEvent{Kind: auVoice, Path: path, Volume: vol, Channel: ch, Serial: s.audioSerial, Rate: rate})
				s.voicePlaying[ch] = true
				s.voiceStartedAt[ch] = s.clockMS
				started = true
			}
		}
		_ = startF
		if _, err := c.finish(nArgs); err != nil {
			return false, err
		}
		c.set0b(started)
		return false, nil
	case 0xa8: // voice stop
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if int(ch) < len(s.voicePlaying) {
			s.voicePlaying[ch] = false
		}
		s.pushAudio(core.AudioEvent{Kind: auStopVoice, Channel: ch})
		return false, nil
	case 0xa9: // voice fade out
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		fadeMS, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if int(ch) < len(s.voicePlaying) {
			s.voicePlaying[ch] = false
		}
		s.pushAudio(core.AudioEvent{Kind: auFadeOut, Channel: ch, Frames: msToFrames(fadeMS)})
		return false, nil
	case 0xaa, 0xb7: // voice/SE position query
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		var pos uint32
		if c.cmd == 0xaa && int(ch) < 4 && s.voicePlaying[ch] {
			pos = s.clockMS - s.voiceStartedAt[ch]
		}
		if c.cmd == 0xb7 && int(ch) < len(s.seStartedAt) && s.sePlaying[ch] {
			pos = s.clockMS - s.seStartedAt[ch]
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(pos)
		return false, nil
	case 0xb0, 0xba: // SE play / fade-in
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		volV, err := c.argI(3)
		if err != nil {
			return false, err
		}
		shift := 0
		var fadeMS uint32
		if c.cmd == 0xba {
			fadeMS, err = c.arg(4)
			if err != nil {
				return false, err
			}
			shift = 1
		}
		loopedRaw, err := c.arg(4 + shift)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(5 + shift); err != nil {
			return false, err
		}
		if ch >= seChannels {
			return false, fmt.Errorf("cmvs: SE channel outside 0..5")
		}
		if len(name) > 32 {
			return false, fmt.Errorf("cmvs: SE file name exceeds the 32-byte record")
		}
		vol := s.effectiveGain256(s.settings.se, volV)
		started := false
		if s.settings.seOn {
			path, _, ok, err := s.startAudio(strSE, name, core.AudioEvent{Kind: auSE, Volume: vol}, true)
			if err != nil {
				return false, err
			}
			if ok {
				s.audioSerial++
				s.pushAudio(core.AudioEvent{Kind: auSE, Path: path, Volume: vol, Channel: ch, Serial: s.audioSerial, Loop: loopedRaw != 0, FadeInMS: fadeMS})
				s.captureNativeSE(ch, name, volV, loopedRaw != 0, loopedRaw != 0)
				if int(ch) < len(s.sePlaying) {
					s.sePlaying[ch] = true
					s.seStartedAt[ch] = s.clockMS
				}
				started = true
			}
		}
		n := 5 + shift
		if _, err := c.finish(n); err != nil {
			return false, err
		}
		if started {
			c.set0(1)
		}
		return false, nil
	case 0xb1: // start SE (channel, loop)
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(2); err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if int(ch) < len(s.sePlaying) && s.sePlaying[ch] {
			s.seStartedAt[ch] = s.clockMS
		}
		return false, nil
	case 0xb3: // stop SE
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: ch})
		if int(ch) < len(s.sePlaying) {
			s.sePlaying[ch] = false
			s.nativeSE[ch] = nativeSE{}
		}
		return false, nil
	case 0xb5: // stop all SE
		s.pushAudio(core.AudioEvent{Kind: auStopAll})
		for i := range s.sePlaying {
			s.sePlaying[i] = false
			s.nativeSE[i] = nativeSE{}
		}
		return c.finish(0)
	case 0xb6: // fade SE
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		fadeMS, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auFadeOut, Channel: ch, Frames: msToFrames(fadeMS)})
		return false, nil
	case 0x238, 0x23a, 0x23c, 0x23e: // ducking setters
		v, err := c.argI(1)
		if err != nil {
			return false, err
		}
		switch c.cmd {
		case 0x238:
			if v < 0 {
				v = 0
			}
			if v > 100 {
				v = 100
			}
			s.ducking.percent = v
		case 0x23a:
			if v > 2000 {
				v = 2000
			}
			s.ducking.fadeMS = uint32(v)
		case 0x23c:
			if v > 3000 {
				v = 3000
			}
			s.ducking.waitMS = uint32(v)
		case 0x23e:
			s.ducking.includeFading = v != 0
		}
		return c.finish(1)
	case 0x239, 0x23b, 0x23d, 0x23f: // ducking getters
		var v uint32
		switch c.cmd {
		case 0x239:
			v = uint32(s.ducking.percent)
		case 0x23b:
			v = s.ducking.fadeMS
		case 0x23d:
			v = s.ducking.waitMS
		case 0x23f:
			v = boolU32(s.ducking.includeFading)
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(v)
		return false, nil
	case 0x241: // stop channel 15
		s.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: 15})
		return c.finish(0)
	default:
		// 0x2d6..0x2dd 音频设置（mode,value）
		if c.cmd >= 0x2d6 && c.cmd <= 0x2dd {
			return s.cmdAudioSettings(c)
		}
		return false, fmt.Errorf("cmvs: unhandled audio command 0x%x", c.cmd)
	}
}

func msToFrames(ms uint32) uint32 {
	// 宿主的淡出以 60fps 帧计数（与 siglus 的 Frames 口径一致）。
	return (ms*60 + 999) / 1000
}

func (s *Session) cmdAudioSettings(c *callCtx) (bool, error) {
	mode, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if mode != 0 {
		v, err := c.argI(2)
		if err != nil {
			return false, err
		}
		if c.cmd >= 0x2d9 {
			if v < 0 {
				v = 0
			}
			if v > 256 {
				v = 256
			}
			uv := uint32(v)
			switch c.cmd {
			case 0x2d9:
				s.settings.master = uv
			case 0x2da:
				s.settings.bgm = uv
			case 0x2db:
				s.settings.se = uv
			case 0x2dc:
				s.settings.voice = uv
			case 0x2dd:
				s.settings.movie = uv
			}
		} else {
			enabled := v != 0
			switch c.cmd {
			case 0x2d6:
				s.settings.bgmOn = enabled
			case 0x2d7:
				s.settings.seOn = enabled
			case 0x2d8:
				s.settings.voiceOn = enabled
			}
		}
		return c.finish(2)
	}
	if _, err := c.arg(2); err != nil {
		return false, err
	}
	var v uint32
	switch c.cmd {
	case 0x2d6:
		v = boolU32(s.settings.bgmOn)
	case 0x2d7:
		v = boolU32(s.settings.seOn)
	case 0x2d8:
		v = boolU32(s.settings.voiceOn)
	case 0x2d9:
		v = s.settings.master
	case 0x2da:
		v = s.settings.bgm
	case 0x2db:
		v = s.settings.se
	case 0x2dc:
		v = s.settings.voice
	case 0x2dd:
		v = s.settings.movie
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	c.set0(v)
	return false, nil
}

func (s *Session) cmdAudioCvns(c *callCtx) (bool, error) {
	// CVNS 音频：百分声音量表（vols[0]=master,1=bgm,2=se,3=voice,4=movie 近似按 Rust 的 kind 序）。
	vol := func(kind int) float64 {
		if kind < 0 || kind >= len(s.settings.cvnsVol) {
			return 1
		}
		return float64(s.settings.cvnsVol[kind]) / 100.0
	}
	_ = vol
	switch c.cmd {
	case 0x4a0, 0x4a7: // BGM
		name, err := c.argS(1)
		if err != nil {
			return false, err
		}
		fadeMS, err := c.arg(2)
		if err != nil {
			return false, err
		}
		loopedRaw, err := c.arg(3)
		if err != nil {
			return false, err
		}
		n := 3
		if c.cmd == 0x4a7 {
			if _, err := c.arg(4); err != nil {
				return false, err
			}
			n = 4
		}
		if len(name) >= 64 {
			return false, fmt.Errorf("cmvs: BGM file name exceeds the 64-byte device limit")
		}
		gain := s.cvnsGainPercent(volPctMul(s.settings.cvnsVol[0], s.settings.cvnsVol[1]), -1)
		if len(name) > 0 && s.settings.bgmOn {
			path, _, ok, err := s.startAudio(strMusic, name, core.AudioEvent{Kind: auBGM, Volume: gain}, true)
			if err != nil {
				return false, err
			}
			if ok {
				s.audioSerial++
				s.pushAudio(core.AudioEvent{Kind: auBGM, Path: path, Volume: gain, Loop: loopedRaw != 0, FadeInMS: fadeMS, Serial: s.audioSerial})
			}
		}
		s.bgmName = decodeText(name)
		s.bgmNames = [2][]byte{append([]byte(nil), name...)}
		return c.finish(n)
	case 0x4a4: // BGM position
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		pos := uint32(^uint32(0))
		if s.bgmName != "" {
			pos = 0
		}
		c.set0(pos)
		return false, nil
	case 0x4ad, 0x4b0: // SE play / fade-in
		withFade := c.cmd == 0x4ad
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		volV, err := c.argI(3)
		if err != nil {
			return false, err
		}
		shift := 0
		var fadeMS uint32
		if withFade {
			fadeMS, err = c.arg(4)
			if err != nil {
				return false, err
			}
			shift = 1
		}
		loopedRaw, err := c.arg(4 + shift)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(5 + shift); err != nil {
			return false, err
		}
		gain := s.cvnsGainPercent(volPctMul(s.settings.cvnsVol[0], s.settings.cvnsVol[2]), volV)
		if s.settings.seOn {
			path, _, ok, err := s.startAudio(strSE, name, core.AudioEvent{Kind: auSE, Volume: gain}, true)
			if err != nil {
				return false, err
			}
			if ok {
				s.audioSerial++
				hostCh := ch
				s.captureNativeSE(ch, name, volV, loopedRaw != 0, loopedRaw != 0)
				if int(ch) < len(s.sePlaying) {
					s.sePlaying[ch] = true
					s.seStartedAt[ch] = s.clockMS
				}
				_ = hostCh
				s.pushAudio(core.AudioEvent{Kind: auSE, Path: path, Volume: gain, Channel: ch, Serial: s.audioSerial, Loop: loopedRaw != 0, FadeInMS: fadeMS})
			}
		}
		return c.finish(5 + shift)
	case 0x4ae, 0x4b1: // SE restart/start
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		loopedRaw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if s.settings.seOn && int(ch) < len(s.sePlaying) && s.sePlaying[ch] {
			s.seStartedAt[ch] = s.clockMS
		}
		_ = loopedRaw
		return false, nil
	case 0x4af, 0x4be: // pan SE/voice: (channel, pan -100..100) -> 宿主 pan 事件
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		panV, err := c.argI(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: 13, Channel: ch, Volume: float64(panV)})
		return false, nil
	case 0x4b2: // pause SE
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		pausedRaw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		kind := uint32(10)
		if pausedRaw == 0 {
			kind = 11
		} else {
			kind = 10
		}
		s.pushAudio(core.AudioEvent{Kind: kind, Channel: ch})
		return false, nil
	case 0x4b3: // stop SE
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: ch})
		if int(ch) < len(s.sePlaying) {
			s.sePlaying[ch] = false
			s.nativeSE[ch] = nativeSE{}
		}
		return false, nil
	case 0x4b4: // stop all SE
		s.pushAudio(core.AudioEvent{Kind: auStopAll})
		for i := range s.sePlaying {
			s.sePlaying[i] = false
			s.nativeSE[i] = nativeSE{}
		}
		return c.finish(0)
	case 0x4b5: // fade SE out
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		fadeMS, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auFadeOut, Channel: ch, Frames: msToFrames(fadeMS)})
		return false, nil
	case 0x4b6: // SE position
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		var pos uint32
		if int(ch) < len(s.seStartedAt) && s.sePlaying[ch] {
			pos = s.clockMS - s.seStartedAt[ch]
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(pos)
		return false, nil
	case 0x4b7, 0x4bd: // SE/voice gain multiplier
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		mul, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if int(ch) < len(s.seGainMul) {
			s.seGainMul[ch] = mul
		}
		s.pushAudio(core.AudioEvent{Kind: auVolume, Channel: ch, Volume: float64(mul) / 100.0})
		return false, nil
	case 0x4b8: // voice play
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		volV, err := c.argI(3)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(4); err != nil {
			return false, err
		}
		if ch >= 4 {
			return false, fmt.Errorf("cmvs: CVNS voice channel outside 0..3")
		}
		gain := s.cvnsGainPercent(volPctMul(s.settings.cvnsVol[0], s.settings.cvnsVol[3]), volV)
		started := false
		if s.settings.voiceOn {
			path, _, ok, err := s.startAudio(strVoice, name, core.AudioEvent{Kind: auVoice, Volume: gain}, true)
			if err != nil {
				return false, err
			}
			if ok {
				s.audioSerial++
				s.pushAudio(core.AudioEvent{Kind: auVoice, Path: path, Volume: gain, Channel: ch, Serial: s.audioSerial})
				s.voicePlaying[ch] = true
				s.voiceStartedAt[ch] = s.clockMS
				started = true
			}
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		c.set0b(started)
		return false, nil
	case 0x4b9: // voice start
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(2); err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if int(ch) < 4 && s.voicePlaying[ch] {
			s.voiceStartedAt[ch] = s.clockMS
		}
		return false, nil
	case 0x4ba: // voice stop (同 CMVS 布局)
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if int(ch) < len(s.voicePlaying) {
			s.voicePlaying[ch] = false
		}
		s.pushAudio(core.AudioEvent{Kind: auStopVoice, Channel: ch})
		return false, nil
	case 0x4bb: // voice fade out
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		fadeMS, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if int(ch) < len(s.voicePlaying) {
			s.voicePlaying[ch] = false
		}
		s.pushAudio(core.AudioEvent{Kind: auFadeOut, Channel: ch, Frames: msToFrames(fadeMS)})
		return false, nil
	case 0x4bc: // voice position
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		var pos uint32
		if int(ch) < 4 && s.voicePlaying[ch] {
			pos = s.clockMS - s.voiceStartedAt[ch]
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(pos)
		return false, nil
	case 0x4bf: // voice stereo peak: 近似返回衰减值
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		var v uint32
		if int(ch) < 4 && s.voicePlaying[ch] {
			v = 200
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(v)
		return false, nil
	case 0x4c5, 0x4c6, 0x4c7, 0x4ef, 0x4ff: // aux SE: play/pos/stop/gain/peak - 简化为 SE 通道事件
		return s.cmdCvnsAuxSE(c)
	case 0x4ac: // master volume percent
		v, err := c.argI(1)
		if err != nil {
			return false, err
		}
		if v > 100 {
			v = 100
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.settings.cvnsVol[0] = uint32(v)
		s.settings.master = uint32(v) * 256 / 100
		s.pushAudio(core.AudioEvent{Kind: auVolume, Volume: float64(v) / 100.0})
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled CVNS audio command 0x%x", c.cmd)
}

func volPctMul(a, b uint32) uint32 {
	return a * b / 100
}

func (s *Session) cmdCvnsAuxSE(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x4c5: // play aux SE: (channel, name, volume, loop?, start?) 近似 CMVS SE 布局
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		volV, err := c.argI(3)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(4); err != nil {
			return false, err
		}
		if _, err := c.arg(5); err != nil {
			return false, err
		}
		gain := s.cvnsGainPercent(volPctMul(s.settings.cvnsVol[0], s.settings.cvnsVol[2]), volV)
		if s.settings.seOn {
			if path, _, ok, err := s.startAudio(strSE, name, core.AudioEvent{Kind: auSE, Volume: gain}, true); err != nil {
				return false, err
			} else if ok {
				s.audioSerial++
				s.pushAudio(core.AudioEvent{Kind: auSE, Path: path, Volume: gain, Channel: ch, Serial: s.audioSerial})
			}
		}
		return c.finish(5)
	case 0x4c6: // aux SE position
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	case 0x4c7: // stop aux SE
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: ch})
		return false, nil
	case 0x4ef: // aux SE gain
		ch, err := c.arg(1)
		if err != nil {
			return false, err
		}
		mul, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		s.pushAudio(core.AudioEvent{Kind: auVolume, Channel: ch, Volume: float64(mul) / 100.0})
		return false, nil
	case 0x4ff: // aux SE stereo peak
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled CVNS aux audio 0x%x", c.cmd)
}

// ---------------- 影片 ----------------

func (s *Session) cmdMovie(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0xc0, 0xc4, 0x4c0: // open fullscreen movie
		name, err := c.argS(1)
		if err != nil {
			return false, err
		}
		path, found, rerr := s.readMovieFile(name)
		if rerr != nil {
			return false, rerr
		}
		if !found {
			if _, err := c.finish(1); err != nil {
				return false, err
			}
			c.set0(0)
			if c.cmd == 0xc4 {
				s.stopNativeMovie()
			} else {
				s.pushAudio(core.AudioEvent{Kind: auStopBGM})
			}
			return false, nil
		}
		native, err := openNativeMovie(path, 0)
		if err != nil {
			return false, fmt.Errorf("cmvs: movie %q: %w", decodeText(name), err)
		}
		if c.cmd == 0xc4 && (native == nil || native.reader.Info.Kind != "MGV1") {
			return false, fmt.Errorf("cmvs: expected MGV1 movie")
		}
		s.stopNativeMovie()
		s.stopHostMovie()
		if native != nil {
			native.modal = c.cmd == 0x4c0
			if err := s.startNativeMovieAudio(native); err != nil {
				return false, err
			}
			flags := uint16(0x4004)
			if native.modal {
				flags = 0xc004
			}
			stop, err := c.done(flags)
			if err != nil {
				return false, err
			}
			s.movieSerial++
			s.nativeMovie = native
			s.pendingMovie = nil
			s.beatDirty()
			c.set0(1)
			return stop, nil
		}
		path, splitAudio, err := s.prepareHostMovie(path)
		if err != nil {
			return false, fmt.Errorf("cmvs: movie %q: %w", decodeText(name), err)
		}
		s.movieSerial++
		s.pendingMovie = &pendingMovie{path: path, serial: s.movieSerial, splitAudio: splitAudio}
		s.movieStartedAt = s.clockMS
		stop, err := c.finish(1)
		if err != nil {
			return false, err
		}
		c.set0(1)
		// CVNS 模态影片完成时带 yield 位（Rust 0xc004）：本帧停住，下一帧继续。
		if c.cmd == 0x4c0 {
			return c.doneExtraYield()
		}
		return stop, nil
	case 0xc5:
		if s.nativeMovie != nil && s.nativeMovie.reader.Info.Kind == "MGV1" {
			s.stopNativeMovie()
		}
		return c.finish(0)
	case 0xc1: // stop movie
		s.stopNativeMovie()
		s.stopHostMovie()
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	case 0xc2, 0xc6: // movie frame query
		var frame uint32 = ^uint32(0)
		if s.nativeMovie != nil && (c.cmd != 0xc6 || s.nativeMovie.reader.Info.Kind == "MGV1") {
			frame = s.nativeMovie.frame
		} else if c.cmd != 0xc6 && s.pendingMovie != nil {
			frame = (s.clockMS - s.movieStartedAt) / 33
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(frame)
		return false, nil
	case 0x308, 0x309, 0x30a, 0x30b, 0x30c, 0x30e, 0x31a, 0x31e:
		return s.cmdNativeSceneMovie(c)
	}
	return false, fmt.Errorf("cmvs: unhandled movie command 0x%x", c.cmd)
}

// doneExtraYield 在命令已完成后再让出一帧（CVNS 模态影片开场的一帧停顿）。
func (c *callCtx) doneExtraYield() (bool, error) {
	// 命令已经通过 finish(1) 完成并前进；这里只需要让 pump 本帧停止。
	return true, nil
}

// PlaybackSurfaceMovies 未实现：场景影片不经宿主表面帧路径（见上方说明）。
func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie { return nil }
