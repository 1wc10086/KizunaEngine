package classic

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

type sound struct {
	kind   uint32
	name   string
	loop   bool
	serial uint32
	// ch 非 0 时作为显式播放/停止通道下发给 Flutter（如 LINK op9 的分组音效通道），
	// 0 保持原有 kind 推导的默认通道（BGM/普通 SE 无通道键，voice 走 0x2000，循环 SE 走 0x1001）。
	ch    uint32
	label   string  // 语音所属角色标签：决定新旧语音包优先级、角色静音与角色音量，并参与缓存 key。
	vol     float64 // kind==7 音量事件的绝对线性增益。
	preview bool    // 设置窗试听：使用草稿角色音量/新旧语音选项，不污染正篇语音状态。
}

func (s *Session) queue(kind uint32, name string) {
	if name == "" && kind < 3 {
		return
	}
	if kind == 1 && s.skip && s.muteSkipSE {
		return
	}
	if kind == 2 {
		label := s.voiceKey(s.line.Speaker, name)
		s.voiceLabel = label
		s.clip = name
		if s.skip && (s.nativeOptions.flags == 0 || s.muteSkipVoice) {
			return
		}
		s.voiceSerial = nextClipSerial()
		s.voicePath = ""
		s.voice = true
		s.timeVoice(name)
	}
	if kind == 4 {
		if !s.voice {
			return
		}
		s.voice = false
		s.voicePath = ""
		s.revealVoiceWindow()
		s.timeVoice("")
	}
	if kind == 0 || kind == 3 {
		if name == s.bgm {
			return
		}
		s.bgm = name
	}
	if len(s.sounds) >= 32 {
		s.sounds = s.sounds[1:]
	}
	var serial uint32
	if kind == 2 {
		serial = s.voiceSerial
	}
	s.sounds = append(s.sounds, sound{kind: kind, name: name, serial: serial, label: s.voiceLabel, loop: kind == 0 || kind == 2 && s.voiceLoopEnabled() && s.panel.page == ""})
}

func (s *Session) voiceGain(label string) float64 {
	return s.voiceGainFor(label, false)
}

func (s *Session) voiceGainFor(label string, preview bool) float64 {
	if preview && s.panel.page == "settings" {
		// 试听必须使用尚未 apply 的草稿角色音量/静音，否则用户调完滑条点试听听不到变化。
		p := s.panel.options
		if label != "" && p.muted[label] || s.panel.draft.disabled[2] || s.panel.draft.db[2] <= -10000 {
			return 0
		}
		g := s.panel.draft.gain(2)
		for i, name := range s.voices.labels {
			if name == label && i < len(p.castDB) && p.castDB[i] < 0 {
				if p.castDB[i] <= -10000 {
					return 0
				}
				g *= math.Pow(10, float64(p.castDB[i])/2000)
				break
			}
		}
		return g
	}
	if label != "" && s.muted[label] || s.disabled[2] || s.db[2] <= -10000 {
		return 0
	}
	g := s.gain(2)
	if label != "" {
		for i, name := range s.voices.labels {
			if name == label && i < len(s.castDB) && s.castDB[i] < 0 {
				if s.castDB[i] <= -10000 {
					return 0
				}
				g *= math.Pow(10, float64(s.castDB[i])/2000)
				break
			}
		}
	}
	return g
}

func (s *Session) Audio() []core.AudioEvent {
	pending := s.sounds
	s.sounds = nil
	var out []core.AudioEvent
	for _, p := range pending {
		// Dart game_audio 的 _channels 是所有 Kind 共用的单张 map：凡 Channel != 0xFFFFFFFF
		// 的事件都会挤进同一个整数槽。默认 Channel=0 会让 BGM 与一次性 SE 互抢 0 号槽，
		// 因此默认显式置 _noTarget（Channel/Group 均为 0xFFFFFFFF），让 BGM 回 _bgm 槽、
		// 一次性 SE 进可重叠的 _effects 环；语音仍固定 0x2000 以便 0x2000 的 Kind=4 精确停止。
		event := core.AudioEvent{Kind: p.kind, Channel: 0xFFFFFFFF, Group: 0xFFFFFFFF, Volume: 1, Loop: p.loop, Serial: p.serial}
		if p.kind == 5 || p.kind == 1 && p.loop {
			event.Channel = 0x1001
		}
		if p.kind == 2 || p.kind == 4 {
			event.Channel = 0x2000
		}
		if p.ch != 0 {
			event.Channel = p.ch
		}
		if p.kind == 7 {
			event.Volume = p.vol
			out = append(out, event)
			continue
		}
		if p.kind == 2 {
			label := p.label
			if label == "" {
				label = s.voiceLabel
			}
			vg := s.voiceGainFor(label, p.preview)
			if vg <= 0 {
				// 角色被静音或角色音量拉到 -10000：原版表现为该句不出声并截断上一句残留语音。
				out = append(out, core.AudioEvent{Kind: 4, Channel: 0x2000, Group: 0xFFFFFFFF})
				continue
			}
			event.Volume = vg
		} else if p.kind < 3 {
			event.Volume = s.gain(p.kind)
			if event.Volume == 0 {
				continue
			}
		}
		if p.kind < 3 {
			event.Path = s.audioPath(p)
			if p.kind == 2 && p.serial == s.voiceSerial {
				s.voicePath = event.Path
			}
			if event.Path == "" {
				continue
			}
		}
		out = append(out, event)
	}
	return out
}

// The archive's suffix denotes its bank, not its codec. Publish an
// absolute path only after the whole file is visible to the Flutter player.
func (s *Session) audioPath(p sound) string {
	if s.cache == "" {
		return ""
	}
	// 缓存 key 纳入 kind、角色标签与新旧语音包顺序：否则同名语音一旦从旧包（或新包）
	// 落盘，切换新/旧后仍命中旧缓存文件，听起来“切换无效”。kind 也隔离 BGM/SE 同名文件。
	voiceGroups := []string{"voi", "voi_new", "voi_old", "vo1", "vo2", "vo3", "vo4", "vo5"}
	resolvedName := p.name
	if p.kind == 2 {
		label := p.label
		if label == "" {
			label = s.voiceKey(s.line.Speaker, p.name)
		}
		if pack := s.voicePackGroups(s.voiceOldForLabel(label, p.preview)); len(pack) > 0 {
			voiceGroups = pack
		}
		// 双语音包不同名的作品（狂淫学園/耻辱诊察室）按原版映射表把新名换算成 voi_old 旧名；
		// 只有映射存在且 voi_old 中确有该文件时才改查旧名，否则按原包顺序回退（与 sub_406c80 返回 1 不覆盖一致）。
		if s.voiceOldForLabel(label, p.preview) {
			nb := voiceBaseName(resolvedName)
			for i, lname := range s.voices.labels {
				if lname != label || i >= len(s.voices.oldKeys) {
					continue
				}
				if ob, ok := s.voices.oldMaps[i][nb]; ok && s.hasVoiceGroupEntry(ob, "voi_old") {
					resolvedName = ob
					voiceGroups = []string{"voi_old"}
				}
				break
			}
		}
	}
	// 缓存 key 用实际解析后的文件名与资源组：新名与旧名不同天然隔离，同名不同序的包列表也互不串用。
	digest := sha256.Sum256([]byte(resolvedName + "\x00" + strconv.Itoa(int(p.kind)) + "\x00" + strings.Join(voiceGroups, ",")))
	prefix := filepath.Join(s.cache, fmt.Sprintf("classic-%d-%x", p.kind, digest[:16]))
	for _, ext := range []string{".ogg", ".wav", ".mid"} {
		if st, err := os.Stat(prefix + ext); err == nil && st.Size() > 0 {
			return prefix + ext
		}
	}
	if p.kind == 0 && s.layout.size == 0x488 && len(p.name) > 3 && p.name[:3] == "bgm" {
		if path := s.discTrack(p.name, prefix); path != "" {
			return path
		}
	}
	// 新旧语音包同名资源按角色设置决定优先组；非语音仍走原固定顺序。
	groups := [][]string{{"bgm", "mid"}, {"sed", "wav"}, voiceGroups}
	b, err := s.resource(resolvedName, groups[p.kind]...)
	if err != nil || len(b) < 4 {
		return ""
	}
	var ext string
	switch string(b[:4]) {
	case "OggS":
		ext = ".ogg"
	case "RIFF":
		ext = ".wav"
	case "MThd":
		ext = ".mid"
	default:
		return ""
	}
	f, err := os.CreateTemp(s.cache, ".classic-*")
	if err != nil {
		return ""
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), prefix+ext) != nil {
		return ""
	}
	return prefix + ext
}

// 记住脚本期望的循环音，即使暂时静音也能在应用设置时恢复当前环境。
func (s *Session) setLoopEffect(name string) {
	if s.loopEffect != "" {
		s.queue(5, "")
	}
	s.loopEffect = name
	if name == "" || !s.loopSE || s.disabled[1] || s.skip && s.muteSkipSE {
		return
	}
	s.queue(1, name)
	s.sounds[len(s.sounds)-1].loop = true
}
