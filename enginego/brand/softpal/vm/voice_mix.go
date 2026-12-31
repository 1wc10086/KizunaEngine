package vm

import "strings"

func (m *Machine) playVoiceResource(slot int32, name string, flags, fadeMS int32, a *Assets) {
	playlist := name
	if !strings.HasSuffix(strings.ToLower(name), ".mix") {
		playlist += ".mix"
	}
	if a.ReadVoicePlaylist != nil {
		if names, valid := a.ReadVoicePlaylist(playlist); valid {
			// The playlist owns the eight ordinary voice lanes. Slot 8 is
			// reserved for the independently triggered system voice.
			for lane := int32(0); lane < 8; lane++ {
				if m.audioSlot(audioGroupVoice, lane) != nil {
					m.stopAudio(audioGroupVoice, lane, 0)
				}
			}
			for i, member := range names[:min(8, len(names))] {
				m.playVoiceLane(int32(i), member, flags, fadeMS, a)
			}
			return
		}
	}
	m.playVoiceLane(slot, name, flags, fadeMS, a)
}
