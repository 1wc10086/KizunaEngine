package session

import (
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// Names and prefixes are from the SoundSettings tree. The VM's effect
// channel is a playback slot, not the group number used in env.ini.
var summerBuses = [...]struct {
	key, label, prefix string
}{
	{"fx0", "挿入ピストン", "bgpis"},
	{"fx1", "手コキ/足コキ", "bghou"},
	{"fx2", "指マン/クンニ", "bgai"},
	{"fx3", "潮吹き", "cohuki"},
	{"fx4", "射精音", "syasei"},
	{"fx5", "その他", "se"},
	{"vo0", "checkbox00_天川夏音", "kano"},
	{"vo1", "checkbox01_観月和夏菜", "waka"},
	{"vo2", "checkbox02_日傘鈴夏", "suzu"},
	{"vo3", "checkbox03_八月朔月心夏", "kona"},
}

const summerVoiceBase = 6

type summerMixer struct {
	samples [summerVoiceBase + 5][]string
	nextSample [summerVoiceBase + 5]int
	levels [summerVoiceBase + 5]int
	muted  [5]bool
	voices [5][]string
	speakers []string
	effects  [summerVoiceBase][]string
}

func summerBusOffset(data []byte, i int) (int, bool) {
	if i < summerVoiceBase {
		return format.EnvironmentBus(data, -1, summerBuses[i].label)
	}
	return format.EnvironmentBus(data, i-summerVoiceBase, "マルチ設定")
}

func loadCamoMixer(root string, profile *mapProfile, settings *format.SettingTag) *summerMixer {
	if profile != nil {
		return loadGroupedMixer(root, profile.speakers(), settings)
	}
	return loadGroupedMixer(root, nil, settings)
}

func loadGroupedMixer(root string, speakers []string, settings *format.SettingTag) *summerMixer {
	m := &summerMixer{speakers: speakers}
	count := len(summerBuses)
	if len(speakers) != 0 {
		count = summerVoiceBase + len(speakers)
		m.collectVoiceKeys(settings)
	}
	data, _ := readSlotBytes(filepath.Join(root, "Save", "env.ini"), 1<<20)
	for i := 0; i < count; i++ {
		m.levels[i] = 100
		if off, ok := summerBusOffset(data, i); ok {
			m.levels[i] = int(binary.LittleEndian.Uint32(data[off:]))
		}
	}
	for i := 0; i < count-summerVoiceBase; i++ {
		name := summerMapPeople[i]
		if len(speakers) != 0 {
			name = speakers[i]
		}
		enabled, ok := format.EnvironmentCharacterFlag(data, i, name)
		m.muted[i] = ok && !enabled
	}
	return m
}

func (a *audioMaterializer) channelGain(name string, voice bool) float64 {
	level := a.mixer.Effects
	if voice {
		level = a.mixer.Voice
	}
	gain := float64(level) / 100
	if a.island == nil {
		return gain
	}
	if at := strings.LastIndexAny(name, ":/\\"); at >= 0 {
		name = name[at+1:]
	}
	name = strings.TrimPrefix(strings.ToLower(name), "bgc_")
	if len(a.island.speakers) != 0 {
		for i, keys := range a.island.voices {
			for _, key := range keys {
				if strings.HasPrefix(name, key) {
					return a.island.voiceGain(i, gain)
				}
			}
		}
		if voice {
			return a.island.voiceGain(len(a.island.speakers)-1, gain)
		}
		// LINK uses Japanese effect prefixes and can assign several
		// of them to one bus. Channel numbers only identify loop slots.
		for i, keys := range a.island.effects {
			for _, key := range keys {
				if strings.HasPrefix(name, key) {
					return gain * float64(a.island.levels[i]) / 100
				}
			}
		}
	}
	for i, bus := range summerBuses {
		if i == summerVoiceBase && len(a.island.speakers) != 0 {
			break
		}
		if strings.HasPrefix(name, bus.prefix) {
			if i >= summerVoiceBase && a.island.muted[i-summerVoiceBase] {
				return 0
			}
			return gain * float64(a.island.levels[i]) / 100
		}
	}
	return gain * float64(a.island.levels[5]) / 100
}

func summerChannel(key string) int {
	if key == "vo4" {
		return summerVoiceBase + 4
	}
	for i, bus := range summerBuses {
		if key == bus.key {
			return i
		}
	}
	return -1
}

func soundBarOrigin(key string) int {
	switch {
	case strings.HasPrefix(key, "fx"):
		return 480
	case strings.HasPrefix(key, "vo") && key != "voice":
		return 873
	}
	return 175
}

func (s *Session) volumeAtKey(key string, x int32) int {
	x = s.settingsInputX(x)
	if s.linkControls() && summerChannel(strings.TrimPrefix(key, "volume:")) >= summerVoiceBase {
		return min(100, max(0, (int(x)-1062)*100/130))
	}
	if s.summer || s.mapStyle != nil {
		return min(100, max(0, (int(x)-s.camoBarX(strings.TrimPrefix(key, "volume:")))/2))
	}
	return s.volumeAt(x)
}

func (s *Session) summerSoundButtons() []vrmButton {
	buttons := make([]vrmButton, 0, 2*len(summerBuses))
	for i, bus := range summerBuses {
		x, y := soundBarOrigin(bus.key), 241+i*72
		key := "mute:"+bus.key
		if i >= summerVoiceBase {
			y = 241+(i-summerVoiceBase)*92
			key = "speaker:"+strconv.Itoa(i-summerVoiceBase)
		}
		label := strings.ReplaceAll(bus.label, "/", "")
		buttons = append(buttons, s.camoCheckButton(key, label, x-45, y, 168),
			vrmButton{key: "volume:"+bus.key, label: label, enabled: true,
				rect: image.Rect(x-20, y+21, x+220, y+55)})
	}
	return buttons
}

func (s *Session) toggleSummerVoice(value string) error {
	i, err := strconv.Atoi(value)
	if s.audio.island == nil || err != nil || i < 0 || i >= len(s.audio.island.muted) {
		return nil
	}
	enabled := s.audio.island.muted[i]
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	names := s.camoGalleryCast()
	if s.mapStyle != nil {
		names = s.mapStyle.speakers()
	}
	if i >= len(names) {
		return nil
	}
	if err == nil && format.SetEnvironmentCharacterFlag(data, i, names[i], enabled) {
		err = writeSaveAtomically(path, data)
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	s.audio.island.muted[i] = !enabled
	s.updateSummerGains()
	return nil
}

func (s *Session) writeSummerLevel(i, level int) error {
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if err == nil {
		if off, ok := summerBusOffset(data, i); ok {
			binary.LittleEndian.PutUint32(data[off:], uint32(level))
			err = writeSaveAtomically(path, data)
		}
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	s.audio.island.levels[i] = level
	s.updateSummerGains()
	return nil
}

func (s *Session) updateSummerGains() {
	for group, id := range s.loopEffects {
		if id >= 0 && int(id) < len(s.audio.files) {
			s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioVolume, Channel: seChannelBase+uint32(group),
				Volume: s.audio.channelGain(s.audio.files[id], false)})
		}
	}
	if len(s.lastVoices) > 0 {
		s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioVolume, Channel: voiceChannel,
			Volume: s.audio.channelGain(s.lastVoices[len(s.lastVoices)-1], true)})
	}
	s.invalidate()
}
