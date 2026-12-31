package session

import (
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
	"kizuna/enginego/core"
)

func parameterAudioGain(p *rt.RuntimeParameters, level, enable script.Word) float64 {
	if p.Get(enable) == 0 || p.Get(rt.ParamTotalSwitch) == 0 {
		return 0
	}
	volume := float64(min(100, max(0, p.Get(level)))) / 100
	if level != rt.ParamTotalVolume {
		volume *= float64(min(100, max(0, p.Get(rt.ParamTotalVolume)))) / 100
	}
	return volume
}

func (s *Session) applyAudioSettings(events []core.AudioEvent) []core.AudioEvent {
	if len(events) == 0 && !s.settingGainDirty {
		return events
	}
	params := s.engine.Runtime().SnapshotEffectiveParameters()
	gain := func(channel uint32) float64 {
		switch {
		case channel >= uiSoundChannel:
			return parameterAudioGain(&params, rt.ParamSoundVolume, rt.ParamSoundSwitch)
		case channel >= voiceChannelBase:
			return parameterAudioGain(&params, rt.ParamVoiceVolume, rt.ParamVoiceSwitch)
		case channel >= seChannelBase:
			return parameterAudioGain(&params, rt.ParamSoundVolume, rt.ParamSoundSwitch)
		default:
			// Music previews carry their own slider value in the event.
			if s.panel != nil && s.panel.mode == rt.ModeListenBgm && s.gallery.musicPlaying {
				if params.Get(rt.ParamMusicSwitch) == 0 {
					return 0
				}
				return parameterAudioGain(&params, rt.ParamTotalVolume, rt.ParamTotalSwitch)
			}
			return parameterAudioGain(&params, rt.ParamMusicVolume, rt.ParamMusicSwitch)
		}
	}
	if s.audioGains == nil {
		s.audioGains = make(map[uint32]float64)
	}
	for i := range events {
		event := &events[i]
		switch event.Kind {
		case audioKzBGM, audioKzSE, audioKzVoice, audioKzVolume:
			s.audioGains[event.Channel] = event.Volume
			event.Volume *= gain(event.Channel)
		case audioKzStopBGM, audioKzStopVoice, audioKzStopSE:
			delete(s.audioGains, event.Channel)
		case audioKzStopAll:
			clear(s.audioGains)
		}
	}
	if s.settingGainDirty {
		for channel, value := range s.audioGains {
			events = append(events, core.AudioEvent{Kind: audioKzVolume, Channel: channel, Volume: value * gain(channel)})
		}
		s.settingGainDirty = false
	}
	return events
}
