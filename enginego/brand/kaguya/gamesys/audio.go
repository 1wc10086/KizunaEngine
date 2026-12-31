package gamesys

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

func isMissing(err error) bool { return errors.Is(err, os.ErrNotExist) }

func (s *Session) Audio() []core.AudioEvent {
	events := s.events
	s.events = nil
	return events
}

func (s *Session) startBGM(name string) error {
	if name == "" {
		s.stopBGM()
		return nil
	}
	if s.bgm == name {
		return nil
	}
	file, err := s.soundFile("bgm", name)
	if err != nil {
		return fmt.Errorf("kaguya: GAME_SYS BGM %q: %w", name, err)
	}
	s.bgm = name
	s.events = append(s.events, core.AudioEvent{Kind: 0, Path: file, Loop: true, Volume: s.gain(0, name, false)})
	return nil
}

func (s *Session) stopBGM() {
	if s.bgm != "" {
		s.events = append(s.events, core.AudioEvent{Kind: 3})
		s.bgm = ""
	}
}

func (s *Session) finishVoice() {
	if s.voice {
		s.events = append(s.events, core.AudioEvent{Kind: 4, Channel: 0x2000})
		s.voice, s.repeating, s.voiceFile = false, false, ""
	}
}

func (s *Session) playVoice(name string) {
	s.replayVoice(name, false)
}

func (s *Session) replayVoice(name string, loop bool) {
	if name == "" {
		return
	}
	for _, source := range []string{"vo1", "vo2"} {
		if s.playSound(source, name, 2, 0x2000) {
			event := &s.events[len(s.events)-1]
			s.voiceSerial++
			event.Serial, event.Loop = s.voiceSerial, loop
			s.voice, s.repeating, s.voiceFile, s.dirty = true, loop, event.Path, true
			return
		}
	}
}

func (s *Session) playSound(source, name string, kind, channel uint32) bool {
	file, err := s.soundFile(source, name)
	if err != nil {
		return false
	}
	s.events = append(s.events, core.AudioEvent{Kind: kind, Path: file, Volume: s.gain(kind, name, false), Channel: channel})
	return true
}

func (s *Session) soundIndex(source string) map[string]string {
	if index := s.env.audioIndex[source]; index != nil {
		return index
	}
	archive := s.archives[source]
	if archive == nil {
		return nil
	}
	// Voice operands usually omit the character directory. Index each
	// archive once instead of allocating and scanning thousands of names
	// on every line, including misses in VO1 that resolve in VO2.
	if s.env.audioIndex == nil {
		s.env.audioIndex = make(map[string]map[string]string)
	}
	index := make(map[string]string)
	for _, item := range archive.Names() {
		key := strings.TrimSuffix(path.Base(item), path.Ext(item))
		if _, ok := index[key]; !ok {
			index[key] = item
		}
	}
	s.env.audioIndex[source] = index
	return index
}

func (s *Session) soundFile(source, name string) (string, error) {
	archive := s.archives[source]
	if s.cache == "" || name == "" || archive == nil {
		return "", os.ErrNotExist
	}
	name = strings.ReplaceAll(name, "\\", "/")
	ext := strings.ToLower(path.Ext(name))
	if ext == ".voi" || ext == "" {
		name = strings.TrimSuffix(name, path.Ext(name)) + ".ogg"
	}
	file := filepath.Join(s.cache, source+"_"+strings.ReplaceAll(strings.TrimLeft(name, "/"), "/", "_"))
	if _, err := os.Stat(file); err == nil {
		return file, nil
	}
	asset, err := archive.Read(name)
	if isMissing(err) && source != "bgm" {
		stem := strings.ToLower(path.Base(strings.TrimSuffix(name, path.Ext(name))))
		index := s.soundIndex(source)
		if item := index[stem]; item != "" {
			asset, err = archive.Read(item)
		}
	}
	if err != nil {
		return "", err
	}
	if !bytes.HasPrefix(asset, []byte("OggS")) {
		return "", fmt.Errorf("unsupported audio container")
	}
	if err := writeAtomic(file, asset); err != nil {
		return "", err
	}
	return file, nil
}

// The VM uses zero-based indices. Keep the four persistent effect channels
// distinct from UI sounds and the host's voice bus.
func (s *Session) playLoop(name string, channel uint32) bool {
	if channel >= 0x1000 {
		channel -= 0x1000
	}
	if channel >= uint32(len(s.loops)) || name == "" {
		return false
	}
	if s.loops[channel] == name {
		return true
	}
	file, err := s.soundFile("wav", name)
	if err != nil {
		return false
	}
	s.loops[channel] = name
	s.events = append(s.events, core.AudioEvent{
		Kind: 1, Path: file, Loop: true, Channel: 0x1000+channel, Volume: s.gain(1, name, true),
	})
	return true
}

func (s *Session) stopLoop(channel uint32) {
	if channel >= 0x1000 {
		channel -= 0x1000
	}
	if channel < uint32(len(s.loops)) {
		s.loops[channel] = ""
		s.events = append(s.events, core.AudioEvent{Kind: 5, Channel: 0x1000+channel})
	}
}

func (s *Session) gain(kind uint32, name string, loop bool) float64 {
	e := &s.env
	if len(e.data) == 0 {
		return 1
	}
	volume := func(toggle, level int) float64 {
		if !e.enabled(toggle) {
			return 0
		}
		return float64(max(0, min(100, e.value(level)))) / 100
	}
	master := volume(0x08, 0x74)
	if kind == 0 {
		return master * volume(0x0c, 0x78)
	}
	if kind == 2 && !e.enabled(0x10) {
		return 0
	}
	stem := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
	owner := s.voiceGroups[stem]
	if owner == "" && len(s.voiceGroups) != 0 && path.Ext(stem) == "" {
		owner = s.voiceGroups[stem+".ogg"]
	}
	if owner != "" {
		stem = owner
	}
	prefixes := []string{"rub", "aqu", "kag", "dai"}
	if voices, ok := earlyVoices[s.progress.product]; ok {
		prefixes = voices
	} else if e.dorm {
		prefixes = []string{"tow", "set"}
	} else if s.progress.product == "KA-0125" {
		prefixes = []string{"mok", "aki", "kok"}
	} else if s.progress.product == "KA-0120" {
		prefixes = []string{"sha", "rin", "kur"}
	} else if s.progress.product == "KA-0115" {
		prefixes = []string{"lux", "ame", "pur", "mil"}
	}
	if compactLayout(s.progress.product) != 0 {
		// These panels have a single switch per speaker. Treating the
		// absent second bank as "muted" silences the entire t_ group.
		group := strings.TrimPrefix(strings.TrimPrefix(stem, "t_"), "bgc_")
		if kind == 2 || owner != "" || group != stem {
			i := compactSpeaker(s.progress.product, prefixes, group)
			if i >= 0 {
				if !e.enabled(0x10) {
					return 0
				}
				return master * volume(0x9c+4*i, 0x22c+4*i)
			}
		}
	} else {
		for i, prefix := range prefixes {
			if prefix == "" {
				continue
			}
			if kind == 2 && strings.HasPrefix(stem, prefix) {
				return master * volume(0x9c+4*i, 0x22c+4*i)
			}
			if strings.HasPrefix(stem, "t_"+prefix) && !e.enabled(0x164+4*i) {
				return 0
			}
		}
	}
	if kind == 2 {
		if isLegacyBoard(s.progress.product) {
			if s.progress.product == "old-mini" {
				for i, prefix := range [...]string{"yur", "mai", "rei", "yuu"} {
					if strings.HasPrefix(stem, prefix) {
						return master * volume(0x9c+4*i, 0x22c+4*i)
					}
				}
				// 配角由 VO2 目录分类。缓存文件和脚本常常只有文件名，
				// 因此即使命中缓存也要使用同一个资源索引找回分组。
				base := path.Base(strings.ReplaceAll(name, "\\", "/"))
				key := strings.ToLower(strings.TrimSuffix(base, path.Ext(base)))
				switch path.Base(path.Dir(s.soundIndex("vo2")[key])) {
				case "女性モブキャラ":
					return master * volume(0x9c+4*4, 0x228)
				case "男性モブキャラ":
					return master * volume(0x9c+5*4, 0x228)
				}
			}
			return master * volume(0x10,0x228)
		}
		return master
	}
	if loop {
		return master * volume(0x18, 0x80)
	}
	return master * volume(0x14, 0x7c)
}

func (s *Session) refreshGains() {
	update := func(channel uint32, volume float64) {
		s.events = append(s.events, core.AudioEvent{Kind: 7, Channel: channel, Volume: volume})
	}
	if s.bgm != "" {
		update(0, s.gain(0, s.bgm, false))
	}
	if s.voice {
		update(0x2000, s.gain(2, s.lastVoice, false))
	}
	for i, name := range s.loops {
		if name != "" {
			update(0x1000+uint32(i), s.gain(1, name, true))
		}
	}
}


// A completion can arrive after a restart on the same channel, including
// replaying the very same file. Only the current instance may release AUTO.
func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	if serial == s.voiceSerial {
		s.NotifyAudioCompleted(file, voice, channel)
	}
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	if voice && channel == 0x2000 && s.voice && file == s.voiceFile {
		s.voice, s.repeating, s.voiceFile, s.dirty = false, false, "", true
	}
}
