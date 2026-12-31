package vm

import "strings"

type VoiceInfo struct {
	Name string
	Volume, Enabled int32
}

type VoicePan struct {
	Name string
	Target, Mode int32
}

func (m *Machine) voiceConfigExt(index uint16, a *Assets) Outcome {
	audio := &m.Audio
	switch index {
	case 4:
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome()
		}
		if slot := args[0]; slot >= -1 && slot < 32 {
			entry := audio.VoiceInfo[slot+1]
			if args[1] != -1 {
				entry.Name, _ = m.resolveResourceString(args[1], a)
			}
			entry.Volume, entry.Enabled = args[2], args[3]
			audio.VoiceInfo[slot+1], audio.VoiceInfoPresent[slot+1] = entry, true
			audio.VoiceRegistryUsed = true
			return valueOutcome(1)
		}
		return valueOutcome(0)
	case 5:
		args := m.popArgs(3)
		slot, enabled := textArg(args, 0, -1), textArg(args, 1, 1) != 0
		if slot < 0 {
			m.Text.VoiceEnabled = enabled
		} else {
			if audio.VoiceUnitsEnabled == nil {
				audio.VoiceUnitsEnabled = make(map[int32]bool)
			}
			audio.VoiceUnitsEnabled[slot] = enabled
		}
	case 6, 13:
		slot := textArg(m.popArgs(1), 0, -1)
		enabled, ok := audio.VoiceUnitsEnabled[slot]
		if slot < 0 || !ok {
			enabled = m.Text.VoiceEnabled
		}
		return valueOutcome(boolToI32(enabled))
	case 7:
		args := m.popArgs(1)
		if len(args) == 0 {
			return blockOutcome()
		}
		audio.VoiceRegistryUsed, audio.VoiceRegistryEnabled = true, args[0] != 0
	case 11:
		slot := textArg(m.popArgs(1), 0, 0)
		if v, ok := audio.VoiceUnitsVolume[slot]; ok {
			return valueOutcome(v)
		}
		return valueOutcome(audio.Voice.Percent)
	case 12:
		args := m.popArgs(3)
		if audio.VoiceUnitsVolume == nil {
			audio.VoiceUnitsVolume = make(map[int32]int32)
		}
		audio.VoiceUnitsVolume[textArg(args, 0, 0)] = clampPercent(textArg(args, 1, 100))
	case 14:
		audio.VoicePanLimit = clampI32(textArg(m.popArgs(1), 0, 0), 0, 100)*100
	case 15:
		audio.VoicePanEnabled = textArg(m.popArgs(1), 0, 1) != 0
	case 16:
		args := m.popArgs(4)
		slot, target, mode := textArg(args, 0, 0), textArg(args, 1, -1), textArg(args, 3, 0)
		if slot < 0 || slot >= 16 {
			return valueOutcome(0)
		}
		if target == -1 && mode == 0 {
			audio.VoicePans[slot] = VoicePan{}
		} else {
			name, _ := m.resolveScriptString(textArg(args, 2, 0), a)
			encoded, err := a.NLS.Encode(name)
			if err != nil || len(encoded) > 32 {
				return valueOutcome(0)
			}
			audio.VoicePans[slot] = VoicePan{Name: name, Target: target, Mode: mode}
		}
	case 17:
		return valueOutcome(boolToI32(audio.VoicePanEnabled))
	}
	return valueOutcome(1)
}

func (m *Machine) voiceChannelPercent(name string, flags int32, a *Assets) int32 {
	audio := &m.Audio
	if flags&0x40 != 0 {
		return 100
	}
	if audio.VoiceRegistryUsed {
		if !audio.VoiceRegistryEnabled {
			return 100
		}
		name, _, _ = strings.Cut(name, "\x00")
		for i, entry := range audio.VoiceInfo[1:] {
			prefix, _, _ := strings.Cut(entry.Name, "\x00")
			if audio.VoiceInfoPresent[i+1] && strings.HasPrefix(name, prefix) {
				if entry.Enabled != 0 {
					return clampPercent(entry.Volume)
				}
				return 0
			}
		}
		if audio.VoiceInfoPresent[0] && audio.VoiceInfo[0].Enabled != 0 {
			return clampPercent(audio.VoiceInfo[0].Volume)
		}
		return 0
	}
	if a.VoiceUnit != nil {
		if slot, ok := a.VoiceUnit(name); ok {
			if enabled, configured := audio.VoiceUnitsEnabled[slot]; configured && !enabled {
				return 0
			}
			if v, configured := audio.VoiceUnitsVolume[slot]; configured {
				return v
			}
		}
	}
	return 100
}

func (m *Machine) playVoiceLane(slot int32, name string, flags, fadeMS int32, a *Assets) {
	m.playAudio(audioGroupVoice, slot, name, flags&1 != 0, m.voiceChannelPercent(name, flags, a), fadeMS)
	if !m.Audio.VoicePanEnabled || flags&0x80 != 0 {
		return
	}
	name = strings.ToLower(name)
	for _, pan := range m.Audio.VoicePans {
		if pan.Name != "" && strings.HasPrefix(name, strings.ToLower(pan.Name)) {
			state := m.audioSlot(audioGroupVoice, slot)
			state.VoicePan = &pan
			m.updateVoicePan(slot, state, a.Width)
			return
		}
	}
}

// Follow the same sprite through a changing action transform without
// enqueueing redundant audio commands during ADV's idle frame ticks.
func (m *Machine) UpdateVoicePan(width int32) {
	if !m.Audio.VoicePanEnabled {
		return
	}
	for slot := int32(0); slot <= 8; slot++ {
		if state := m.audioSlot(audioGroupVoice, slot); state != nil && state.VoicePan != nil {
			m.updateVoicePan(slot, state, width)
		}
	}
}

func (m *Machine) updateVoicePan(slot int32, state *AudioSlot, width int32) {
	entry := state.VoicePan
	center := float64(clampI32(entry.Target, 0, 20))*96
	if entry.Mode == 0 {
		sp := m.spriteAt(entry.Target)
		if sp == nil || width <= 0 {
			return
		}
		view := m.SpriteVisual(entry.Target, sp)
		center = (float64(view.X)+float64(view.Width/2))*1920/float64(width)
	}
	limit := float64(m.Audio.VoicePanLimit)
	pan := int32(min(1920, max(0, center))/1920*2*limit-limit)
	if state.Pan == pan {
		return
	}
	state.Pan = pan
	m.Audio.Emit(AudioCommand{Kind: AudioPan, Group: audioGroupVoice, Slot: slot, Pan: pan})
}
