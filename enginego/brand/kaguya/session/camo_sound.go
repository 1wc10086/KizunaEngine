package session

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"image"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// Read only the file keys below each character. Test file names and the
// order of voice archives do not identify the speaker. One actor can use
// multiple prefixes, including an alias in the effects archive.
func (m *summerMixer) collectVoiceKeys(node *format.SettingTag) {
	if node == nil {
		return
	}
	if node.Name == "タイプ" {
		for _, field := range node.Values {
			if field.Key == "Name" {
				for i, bus := range summerBuses[:summerVoiceBase] {
					if field.Value == bus.label {
						m.samples[i] = collectSamples(nil, node, false)
						m.effects[i] = appendVoiceKeys(m.effects[i], node)
						return
					}
				}
			}
		}
	}
	if node.Name == "キャラクタ" {
		for _, field := range node.Values {
			if field.Key != "Name" {
				continue
			}
			for i, name := range m.speakers {
				if field.Value == name {
					m.samples[summerVoiceBase+i] = collectSamples(nil, node, false)
					m.voices[i] = appendVoiceKeys(m.voices[i], node)
					return
				}
			}
		}
	}
	for i := range node.Children {
		m.collectVoiceKeys(&node.Children[i])
	}
}

func appendVoiceKeys(keys []string, node *format.SettingTag) []string {
	if node.Name == "キー" {
		for _, item := range node.Values {
			if item.Key == "Value" && item.Value != "" {
				key := strings.ToLower(item.Value)
				// channelGain normalizes the bgc_ alias before matching.
				if !strings.HasPrefix(key, "bgc_") {
					keys = append(keys, key)
				}
			}
		}
	}
	for i := range node.Children {
		keys = appendVoiceKeys(keys, &node.Children[i])
	}
	return keys
}

func (m *summerMixer) voiceGain(i int, master float64) float64 {
	if m.muted[i] {
		return 0
	}
	return master * float64(m.levels[summerVoiceBase+i]) / 100
}

func (s *Session) camoBarX(key string) int {
	if s.mapStyle == nil {
		return soundBarOrigin(key)
	}
	// Relative origins from the three slider groups in Start.exe.
	switch {
	case strings.HasPrefix(key, "fx"):
		return 420 + 57
	case strings.HasPrefix(key, "vo") && key != "voice":
		return 763 + 56
	default:
		return 89 + 51
	}
}

func (s *Session) mapSoundButtons() []vrmButton {
	buttons := make([]vrmButton, 0, 2*(summerVoiceBase+5))
	add := func(key, toggle, label string, x, y, dy int) {
		bar := s.camoBarX(key)
		if i := summerChannel(key); s.desktopDialogs() && i >= 0 && len(s.audio.island.samples[i]) != 0 {
			buttons = append(buttons, vrmButton{key: "sample:"+key, label: "試聴", enabled: true,
				rect: image.Rect(x+182, y-4, x+242, y+22)})
		}
		buttons = append(buttons,
			s.camoCheckButton(toggle, label, x, y, 168),
			vrmButton{key: "volume:" + key, label: label, enabled: true,
				rect: image.Rect(bar-20, y+dy-17, bar+220, y+dy+17)})
	}
	for i, bus := range summerBuses[:summerVoiceBase] {
		add(bus.key, "mute:"+bus.key, strings.ReplaceAll(bus.label, "/", ""), 420, 241+i*72, 36)
	}
	for i, name := range s.mapStyle.voiceLabels {
		if name == "" {
			continue
		}
		id := strconv.Itoa(i)
		add("vo"+id, "speaker:"+id, name, 763, 241+i*87, 46)
	}
	return buttons
}

// Reset only the sound tab. Write the recognized nested records together,
// without touching other preference bytes or creating a partial env.ini.
func (s *Session) resetGroupedSound() error {
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	m := s.audio.island
	if err == nil {
		for i := range m.levels {
			if off, ok := summerBusOffset(data, i); ok {
				binary.LittleEndian.PutUint32(data[off:], 100)
			}
		}
		for i, name := range m.speakers {
			format.SetEnvironmentCharacterFlag(data, i, name, true)
		}
		if err := writeSaveAtomically(path, data); err != nil {
			return err
		}
	}
	for i := range m.levels {
		m.levels[i] = 100
	}
	m.muted = [5]bool{}
	clear(s.vrmUnmuted)
	s.updateSummerGains()
	return s.setMixer(mixerSettings{BGM: 100, Effects: 100, Voice: 100})
}
