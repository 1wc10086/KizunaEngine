package session

import (
	"path"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// Only descend into the test subtree. A character can have many ordinary
// file patterns, and the first one need not be the preview recording.
func collectSamples(names []string, node *format.SettingTag, testing bool) []string {
	testing = testing || node.Name == "テストファイル"
	if testing && node.Name == "ファイル" {
		for _, field := range node.Values {
			if field.Key == "Name" && field.Value != "" {
				name := field.Value
				if strings.EqualFold(path.Ext(name), ".voi") {
					name = name[:len(name)-4]+".ogg"
				}
				return append(names, format.ResolveLINKAudio(name))
			}
		}
	}
	for i := range node.Children {
		names = collectSamples(names, &node.Children[i], testing)
	}
	return names
}

func (s *Session) stopSample() {
	if s.advanced.sample != "" {
		s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioStopVoice, Channel: voiceChannel})
		s.advanced.sample = ""
	}
}

func (s *Session) playSample(key string) {
	i := summerChannel(key)
	if i < 0 || s.audio == nil || s.audio.island == nil {
		return
	}
	m := s.audio.island
	if len(m.samples[i]) == 0 {
		return
	}
	if s.advanced.sample == key && s.advanced.loop {
		s.stopSample()
		s.invalidate()
		return
	}
	name := m.samples[i][m.nextSample[i]]
	m.nextSample[i] = (m.nextSample[i]+1)%len(m.samples[i])
	// A preview occupies the one speech channel even for an effect. Use
	// the selected row's gain so overlapping file prefixes cannot redirect it.
	gain := float64(s.audio.mixer.Effects*s.audio.island.levels[i])/10000
	if i >= summerVoiceBase {
		gain = s.audio.island.voiceGain(i-summerVoiceBase, float64(s.audio.mixer.Voice)/100)
	}
	events := s.audio.voicePlayback([]string{name}, &gain)
	s.advanced.sample = ""
	s.lineVoice = dialogueVoice{}
	for j := range events {
		if events[j].Kind == audioVoice {
			events[j].Loop = s.advanced.loop
			s.advanced.sample = key
		}
	}
	s.audioEvents = append(s.audioEvents, events...)
	s.invalidate()
}

type dialogueVoice struct {
	path   string
	serial uint32
	loop   bool
	until  time.Time
}

// The preview, history and story share one decoder channel. Track only
// successful play events, never a muted or missing recording. The serial
// counter survives a load so a late callback cannot end a restored line.
func (s *Session) playLineVoice(names []string, loop bool) {
	events := s.audio.voiceEvents(names)
	for i := range events {
		event := &events[i]
		switch event.Kind {
		case audioStopVoice:
			s.lineVoice = dialogueVoice{}
		case audioVoice:
			s.voiceSerial++
			if s.voiceSerial == 0 {
				s.voiceSerial++
			}
			event.Serial, event.Loop = s.voiceSerial, loop
			s.lineVoice = dialogueVoice{
				path: event.Path, serial: event.Serial, loop: loop,
				until: time.Now().Add(60 * time.Second),
			}
		}
	}
	s.audioEvents = append(s.audioEvents, events...)
}

func (s *Session) stopLineVoice() {
	if s.lineVoice.path != "" {
		s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioStopVoice, Channel: voiceChannel})
		s.lineVoice = dialogueVoice{}
	}
}
