package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

type mixerSettings struct {
	BGM     int
	Effects int
	Voice   int
}

func readMixerSettings(root string) mixerSettings {
	settings := mixerSettings{BGM: 100, Effects: 100, Voice: 100}
	if data, err := os.ReadFile(filepath.Join(root, "Save", "env.ini")); err == nil {
		if bgm, effects, voice, ok := format.EnvironmentVolumes(data); ok {
			return mixerSettings{BGM: bgm, Effects: effects, Voice: voice}
		}
	}
	return settings
}

func (s *Session) loadProtagonistNames() {
	s.vrmFirstName, s.vrmLastName = s.params.FirstName, s.params.LastName
	path := filepath.Join(s.root, "Save", "env.ini")
	if data, err := readSlotBytes(path, 1<<20); err == nil {
		if first, last, ok := format.EnvironmentNames(data); ok {
			if first != "" {
				s.vrmFirstName = first
			}
			if last != "" {
				s.vrmLastName = last
			}
			return
		}
	}

}

func (s *Session) saveProtagonistNames(first, last string) error {
	path := filepath.Join(s.root, "Save", "env.ini")
	if data, err := readSlotBytes(path, 1<<20); err == nil {
		if _, _, ok := format.EnvironmentNames(data); ok {
			updated, err := format.WithEnvironmentNames(data, first, last)
			if err != nil {
				return err
			}
			return writeSaveAtomically(path, updated)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// Do not synthesize a partial sound tree for editions without env.ini.
	return nil
}

func (s *Session) mixerButtons() []menuButton {
	mix := s.audio.mixer
	return []menuButton{
		{"bgm-", fmt.Sprintf("ＢＧＭ %d%%　−", mix.BGM), mix.BGM > 0},
		{"bgm+", "ＢＧＭ　＋", mix.BGM < 100},
		{"effects-", fmt.Sprintf("効果音 %d%%　−", mix.Effects), mix.Effects > 0},
		{"effects+", "効果音　＋", mix.Effects < 100},
		{"voice-", fmt.Sprintf("音声 %d%%　−", mix.Voice), mix.Voice > 0},
		{"voice+", "音声　＋", mix.Voice < 100},
		{"app-settings", "アプリ設定", true},
		{"back", "戻る", true},
	}
}

func (s *Session) adjustMixer(key string) error {
	delta := -10
	if strings.HasSuffix(key, "+") {
		delta = 10
	}
	mix := s.audio.mixer
	switch key[:len(key)-1] {
	case "bgm":
		mix.BGM = min(max(mix.BGM+delta, 0), 100)
	case "effects":
		mix.Effects = min(max(mix.Effects+delta, 0), 100)
	case "voice":
		mix.Voice = min(max(mix.Voice+delta, 0), 100)
	}
	return s.setMixer(mix)
}

func (s *Session) setMixer(mix mixerSettings) error {
	old := s.audio.mixer
	if old == mix {
		return nil
	}
	var events []core.AudioEvent
	addGain := func(channel uint32, value int) {
		events = append(events, core.AudioEvent{
			Kind: audioVolume, Channel: channel, Volume: float64(value) / 100,
		})
	}
	if old.BGM != mix.BGM {
		addGain(0, mix.BGM)
	}
	if old.Effects != mix.Effects {
		for group := range uint32(16) {
			addGain(seChannelBase+group, mix.Effects)
		}
	}
	if old.Voice != mix.Voice {
		addGain(voiceChannel, mix.Voice)
	}
	// 只有已经存在且能够验证的原版文件才写回。没有该文件的发行版
	// 仍可在当前会话调整音量，避免生成一个缺少其它设置块的 env.ini。
	path := filepath.Join(s.root, "Save", "env.ini")
	if data, err := readSlotBytes(path, 1<<20); err == nil {
		if _, _, _, ok := format.EnvironmentVolumes(data); ok {
			if err := format.SetEnvironmentVolumes(data, mix.BGM, mix.Effects, mix.Voice); err != nil {
				return err
			}
			if err := writeSaveAtomically(path, data); err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	s.audio.mixer = mix
	s.audioEvents = append(s.audioEvents, events...)
	if s.audio.island != nil {
		s.updateSummerGains()
	}
	s.invalidate()
	return nil
}

func (s *Session) SetOption(key uint32, value bool) {
	switch key {
	case 0:
		if s.showMessageFrame != value {
			s.showMessageFrame = value
			s.invalidate()
		}
	case 1:
		if value && (s.lineVoice.loop || s.camoSettings.SkipVoice) {
			s.stopLineVoice()
		}
		s.vrmSkip = value
		if value {
			// A line shown in full during skip must stay revealed when
			// manual playback resumes.
			s.vrmReveal.finish()
		}
		s.armAuto(time.Now())
		s.invalidate()
	case 2:
		if value && s.lineVoice.loop {
			s.stopLineVoice()
		}
		s.vrmAuto = value
		s.armAuto(time.Now())
		s.invalidate()
	}
}

const kayokoFlagIndex = 3

func (s *Session) loadRouteAvailability() {
	data, err := readSlotBytes(filepath.Join(s.root, "Save", "env.ini"), 1<<20)
	if err == nil {
		if enabled, ok := format.EnvironmentCharacterFlag(data, kayokoFlagIndex, routeCharacters[3]); ok {
			s.progress.KayokoAvailable = enabled
		}
	}
}

func (s *Session) saveRouteAvailability(enabled bool) {
	if s.replaying || enabled == s.progress.KayokoAvailable {
		return
	}
	s.progress.KayokoAvailable, s.progress.dirty = enabled, true
	path := filepath.Join(s.root, "Save", "env.ini")
	if data, err := readSlotBytes(path, 1<<20); err == nil {
		if format.SetEnvironmentCharacterFlag(data, kayokoFlagIndex, routeCharacters[3], enabled) {
			if err := writeSaveAtomically(path, data); err != nil {
				core.Logf("kaguya: character availability: %v", err)
			}
		}
	}
	s.flushProgress()
}
