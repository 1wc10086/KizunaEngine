// SPDX-License-Identifier: MPL-2.0

package session

import (
	"encoding/binary"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

func (h *hostBridge) voiceCommand(op int32, args []vm.Value, returns bool) bool {
	s := &h.sound
	switch op {
	case vm.ELM_GLOBAL_KOE, vm.ELM_GLOBAL_KOE_PLAY_WAIT, vm.ELM_GLOBAL_KOE_PLAY_WAIT_KEY,
		vm.ELM_GLOBAL_EXKOE, vm.ELM_GLOBAL_EXKOE_PLAY_WAIT, vm.ELM_GLOBAL_EXKOE_PLAY_WAIT_KEY:
		extra := op == vm.ELM_GLOBAL_EXKOE || op == vm.ELM_GLOBAL_EXKOE_PLAY_WAIT || op == vm.ELM_GLOBAL_EXKOE_PLAY_WAIT_KEY
		no, chara := positionalSoundInt(args, 0, 0), positionalSoundInt(args, 1, -1)
		wait := op != vm.ELM_GLOBAL_KOE && op != vm.ELM_GLOBAL_EXKOE
		key := op == vm.ELM_GLOBAL_KOE_PLAY_WAIT_KEY || op == vm.ELM_GLOBAL_EXKOE_PLAY_WAIT_KEY
		if extra {
			if value, ok := namedSoundInt(args, 0); ok {
				no = value
			}
			if value, ok := namedSoundInt(args, 1); ok {
				chara = value
			}
			if op == vm.ELM_GLOBAL_EXKOE {
				value, _ := namedSoundInt(args, 2)
				wait = value != 0
				value, _ = namedSoundInt(args, 3)
				key = value != 0
			}
		} else {
			h.readFlagRequested = true
		}
		s.lastVoice, s.lastChara, s.lastVoiceExtra = no, chara, extra
		h.stopVoice()
		if no >= 0 {
			rate := h.jitanRate()
			h.loadMouthTable(no)
			path, err := h.s.voiceFile(no)
			if err != nil {
				core.Logf("siglus: KOE %d: %v", no, err)
			} else {
				s.nextSerial++
				s.lastVoicePath = path
				s.voice = soundInstance{path: path, serial: s.nextSerial, started: time.Now(), rate: rate}
				h.soundEvent(soundVoice, voiceChannel, core.AudioEvent{
					Path: path, Serial: s.voice.serial, Volume: h.foldedVolume(1, float64(s.voiceVolume)/255), Rate: rate,
				})
			}
		}
		if wait {
			h.waitForSound(false, false, true, false, key, returns)
		}
	case vm.ELM_GLOBAL_KOE_WAIT, vm.ELM_GLOBAL_KOE_WAIT_KEY:
		h.waitForSound(false, false, true, false, op == vm.ELM_GLOBAL_KOE_WAIT_KEY, returns)
	case vm.ELM_GLOBAL_KOE_STOP:
		h.stopVoiceFade(optionalSoundInt(args, 0, 0))
	case vm.ELM_GLOBAL_KOE_CHECK:
		h.StackPush(vm.IntValue(boolInt(s.voice.path != "")))
	case vm.ELM_GLOBAL_KOE_CHECK_GET_KOE_NO:
		h.StackPush(vm.IntValue(s.lastVoice))
	case vm.ELM_GLOBAL_KOE_CHECK_GET_CHARA_NO:
		h.StackPush(vm.IntValue(s.lastChara))
	case vm.ELM_GLOBAL_KOE_CHECK_IS_EX_KOE:
		h.StackPush(vm.IntValue(boolInt(s.lastVoiceExtra)))
	case vm.ELM_GLOBAL_KOE_SET_VOLUME, vm.ELM_GLOBAL_KOE_SET_VOLUME_MAX, vm.ELM_GLOBAL_KOE_SET_VOLUME_MIN:
		if op == vm.ELM_GLOBAL_KOE_SET_VOLUME && len(args) == 0 {
			// Rust global.rs KOE_SET_VOLUME：无参数时重置为 255（不是保留旧值）。
			s.voiceVolume = 255
		} else {
			setSoundVolume(&s.voiceVolume, op, vm.ELM_GLOBAL_KOE_SET_VOLUME_MAX, vm.ELM_GLOBAL_KOE_SET_VOLUME_MIN, args)
		}
		fadeMS := int64(0)
		if op == vm.ELM_GLOBAL_KOE_SET_VOLUME {
			fadeMS = optionalSoundInt(args, 1, 0)
		} else {
			fadeMS = optionalSoundInt(args, 0, 0)
		}
		ev := core.AudioEvent{Volume: h.foldedVolume(1, float64(s.voiceVolume)/255)}
		if ms := min(max(fadeMS, 0), 120000); ms > 0 {
			ev.Frames = fadeFrames(ms)
		}
		h.soundEvent(soundVolume, voiceChannel, ev)
	case vm.ELM_GLOBAL_KOE_GET_VOLUME:
		h.StackPush(vm.IntValue(s.voiceVolume))
	default:
		return false
	}
	return true
}

func (h *hostBridge) stopVoice() {
	if h.sound.voice.path != "" {
		h.soundEvent(soundStopVoice, voiceChannel, core.AudioEvent{})
		h.sound.voice = soundInstance{}
	}
}

// stopVoiceFade 是 GLOBAL.KOE_STOP 的带淡出版本（Rust KoeEngine::stop(Option<fade>)）：
// fade>0 时发淡出事件；Rust Slot 在淡出期间 is_playing 即为 false，宿主淡出结束
// 也不会再发完成通知，所以这里立即清掉 voice 槽，KOE.CHECK/WAIT 不会挂住。
func (h *hostBridge) stopVoiceFade(fadeMS int64) {
	if h.sound.voice.path == "" {
		return
	}
	if ms := min(max(fadeMS, 0), 120000); ms > 0 {
		h.soundEvent(soundFade, voiceChannel, core.AudioEvent{Frames: fadeFrames(ms)})
		h.sound.voice = soundInstance{}
		return
	}
	h.stopVoice()
}

// positionalSoundInt 按位置取整数参数（Rust positional_arg().and_then(as_i64)）：
// 只跳过 NamedArg，其余位置参数无论是不是整数都占一个下标；命中的位置不是
// 整数时返回 fallback（不再向后找）。
//
// 旧实现只数整数参数，前面的字符串参数（PCMCH PLAY 的文件名、KOE 的路径）
// 不占位，导致 `PCMCH.PLAY("x", fade)` 的 fade 永远取不到。BGM 表单更严格
// （Rust arg_int 直接 args.get(idx)，NamedArg 也占位），用 rawSoundInt。
func positionalSoundInt(args []vm.Value, index int, fallback int64) int64 {
	for _, arg := range args {
		if arg.Kind == vm.VNamed {
			continue
		}
		if index == 0 {
			if n, ok := arg.AsI64(); ok {
				return n
			}
			return fallback
		}
		index--
	}
	return fallback
}

// jitanRate 返回当前 KOE 播放倍速（JITAN）。普通播放看 NORMAL_ONOFF
// （AUTO 模式时看 AUTO_MODE_ONOFF），未启用恒 1.0；速度值钳 100..400（百分比）。
func (h *hostBridge) jitanRate() float64 { return h.jitanRateMode(false) }

func (h *hostBridge) jitanRateMode(replay bool) float64 {
	enabled := false
	if replay {
		enabled = h.cfgGetInt(vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF, 0) != 0
	} else if h.cfgGetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, 0) != 0 {
		enabled = h.cfgGetInt(vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF, 0) != 0
	} else {
		enabled = h.cfgGetInt(vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF, 0) != 0
	}
	if !enabled {
		return 1.0
	}
	return float64(clampInt64(h.cfgGetInt(vm.ELM_SYSCOM_GET_JITAN_SPEED, 100), 100, 400)) / 100
}

// voiceReplay 重播最近一次 KOE（SYSCOM.REPLAY_KOE）：文件/角色由 voice 层
// 跟踪（lastVoice/lastChara），倍速走回播开关（Rust replay 路径同口径）。
func (h *hostBridge) voiceReplay() {
	s := &h.sound
	no := s.lastVoice
	if no < 0 {
		return
	}
	rate := h.jitanRateMode(true)
	h.loadMouthTable(no)
	path := s.lastVoicePath
	if path == "" {
		p, err := h.s.voiceFile(no)
		if err != nil {
			core.Logf("siglus: REPLAY_KOE %d: %v", no, err)
			return
		}
		path = p
	}
	h.stopVoice()
	s.nextSerial++
	s.lastVoicePath = path
	s.voice = soundInstance{path: path, serial: s.nextSerial, started: time.Now(), rate: rate}
	h.soundEvent(soundVoice, voiceChannel, core.AudioEvent{
		Path: path, Serial: s.voice.serial, Volume: h.foldedVolume(1, float64(s.voiceVolume)/255), Rate: rate,
	})
}

// loadMouthTable 载入当前 KOE 的 .vol.csv 口型表（UTF-16 首行 CSV，60fps 一格）；
// 缺文件不是错误（原版留空表），解析失败只记日志留空。
func (h *hostBridge) loadMouthTable(koeNo int64) {
	s := &h.sound
	s.mouthTable, s.mouthKoeNo = nil, koeNo
	if h.s == nil || koeNo < 0 {
		return
	}
	sceneNo := koeNo / 100000
	stem := fmt.Sprintf("z%09d.vol.csv", koeNo)
	var candidates []string
	for _, dir := range []string{fmt.Sprintf("%04d", sceneNo), fmt.Sprintf("%d", sceneNo)} {
		candidates = append(candidates, "koe/"+dir+"/"+stem)
	}
	if h.s.appendDir != "" {
		candidates = append(candidates, h.s.appendDir+"/koe/"+fmt.Sprintf("%04d", sceneNo)+"/"+stem)
	}
	var path string
	for _, rel := range candidates {
		if p := resource.CaseFile(h.s.root, rel); p != "" {
			path = p
			break
		}
	}
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		core.Logf("siglus: mouth table %s: %v", path, err)
		return
	}
	text, err := decodeUTF16CSV(data)
	if err != nil {
		core.Logf("siglus: mouth table %s: %v", path, err)
		return
	}
	line := text
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	if strings.TrimSpace(line) == "" {
		return
	}
	for _, part := range strings.Split(line, ",") {
		v, perr := strconv.ParseFloat(strings.TrimSpace(part), 32)
		if perr != nil {
			core.Logf("siglus: mouth table %s value %q: %v", path, part, perr)
			return
		}
		s.mouthTable = append(s.mouthTable, float32(v))
	}
}

func decodeUTF16CSV(data []byte) (string, error) {
	body := data
	bigEndian := false
	switch {
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		body = data[2:]
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		body = data[2:]
		bigEndian = true
	}
	if len(body)%2 != 0 {
		return "", fmt.Errorf("odd UTF-16 byte length %d", len(body))
	}
	units := make([]uint16, len(body)/2)
	for i := range units {
		if bigEndian {
			units[i] = binary.BigEndian.Uint16(body[i*2:])
		} else {
			units[i] = binary.LittleEndian.Uint16(body[i*2:])
		}
	}
	return string(utf16.Decode(units)), nil
}

// emoteMouth follows sync_emote_object_recursive. Zero is a valid live
// sample (closed mouth); stop-mouth and EXKOE use the scripted fallback.
func (h *hostBridge) emoteMouth(voiceNo, mouth int32) (float64, bool) {
	s := &h.sound
	if !h.script.emoteMouthStopFlag && !s.lastVoiceExtra && s.voice.path != "" &&
		voiceNo >= 0 && s.lastChara == int64(voiceNo) {
		return float64(h.mouthVolume()), true
	}
	return float64(mouth) / 1000, true
}

// mouthVolume 当前语音帧的口型值（emoteMouth 消费）：
// 表按 60fps 一格，帧号 = 已播毫秒×60/1000（播放倍速计入已播时长）。
func (h *hostBridge) mouthVolume() float32 {
	s := &h.sound
	if s.voice.path == "" || len(s.mouthTable) == 0 || s.voice.started.IsZero() {
		return 0
	}
	rate := s.voice.rate
	if rate <= 0 {
		rate = 1
	}
	elapsedMS := float64(time.Since(s.voice.started).Milliseconds()) * rate
	frame := int(elapsedMS * 60 / 1000)
	if frame < 0 || frame >= len(s.mouthTable) {
		return 0
	}
	return s.mouthTable[frame]
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
