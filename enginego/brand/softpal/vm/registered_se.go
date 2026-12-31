package vm

import "strings"

type SEPrefix struct {
	Name string
	Set bool
	Volume, Enabled int32
}

type SEChannelControl struct {
	Volume int32
	HasVolume bool
	Frequency int32
}

type RegisteredSE struct {
	Prefix [4]SEPrefix
	Channels [16]SEChannelControl
	Levels [3]Volume
	LevelsSet [3]bool
	Pan int32
}

func (s *RegisteredSE) LaneLevel(lane int32) int32 {
	if lane >= 0 && lane < 3 && s.LevelsSet[lane] {
		return s.Levels[lane].Effective()
	}
	return 100
}

func (m *Machine) registeredSEExt(index uint16, a *Assets) Outcome {
	if index >= 8 && index <= 12 {
		return m.registeredSEPrefix(index, a)
	}
	counts := [...]int{3, 3, 5, 2, 2, 1, 1, 1, 0, 0, 0, 0, 0, 1, 2, 3, 1, 7, 3}
	args := m.popArgs(counts[index])
	if len(args) != counts[index] {
		return blockOutcome()
	}
	se := &m.Audio.RegisteredSE
	switch index {
	case 0, 2, 17:
		slot, value, flags, fade, lane := args[0], args[1], int32(0), int32(0), args[2]
		if index == 0 {
			slot, value = args[1], args[0]
		} else {
			flags, fade, lane = args[2], args[3], args[4]
			if slot == -1 {
				slot = m.nextFreeAudioSlot(audioGroupSE, 16)
			}
		}
		if slot < 0 || slot >= 16 || lane < 0 || lane >= 3 {
			return continueOutcome()
		}
		m.stopAudio(audioGroupSE, slot, 0)
		if index != 0 && flags&9 == 0 && m.SkipState&5 != 0 {
			return valueOutcome(slot)
		}
		control := &se.Channels[slot]
		if index == 17 {
			control.Volume, control.HasVolume, control.Frequency = args[5], true, args[6]
		}
		if name, ok := m.resolveResourceString(value, a); usableAudioName(name, ok) {
			state := &AudioSlot{Asset: name, Volume: 100, Lane: lane, Preloaded: index == 0, Paused: index == 0}
			m.setAudioSlot(audioGroupSE, slot, state)
			for i := len(se.Prefix)-1; i >= 0; i-- {
				if record := se.Prefix[i]; record.Set && strings.HasPrefix(name, record.Name) {
					state.Volume = clampPercent(record.Volume)
					state.SEPrefixApplied = true
					break
				}
			}
			if index != 0 {
				m.playRegisteredSE(slot, state, flags, fade)
			}
		}
		if index == 0 {
			return continueOutcome()
		}
		return m.registeredSEWait(slot, flags, slot)
	case 1:
		slot, flags := args[0], args[1]
		if slot < 0 || slot >= 16 || (flags&9 == 0 && m.SkipState&5 != 0) {
			return continueOutcome()
		}
		if state := m.audioSlot(audioGroupSE, slot); state != nil {
			state.SEPrefixApplied = false
			m.playRegisteredSE(slot, state, flags, args[2])
		}
		out := m.registeredSEWait(slot, flags, 1)
		if out.kind == outWait {
			return out
		}
		return continueOutcome()
	case 3, 6:
		for slot := int32(0); slot < 16; slot++ {
			if args[0] != -1 && args[0] != slot {
				continue
			}
			state := m.audioSlot(audioGroupSE, slot)
			if index == 3 {
				se.Channels[slot] = SEChannelControl{}
			}
			if state == nil {
				continue
			}
			fade := int32(0)
			if index == 3 && m.SkipState == 0 {
				fade = max(0, args[1])
			}
			m.stopAudio(audioGroupSE, slot, fade)
			if index == 3 && state.Preloaded {
				state.Paused, state.Loop = true, false
				m.setAudioSlot(audioGroupSE, slot, state)
			}
		}
		return continueOutcome()
	case 4, 14:
		lane := args[1]
		if lane < 0 || lane >= 3 {
			return continueOutcome()
		}
		if !se.LevelsSet[lane] {
			se.Levels[lane].Percent, se.LevelsSet[lane] = 100, true
		}
		if index == 4 {
			se.Levels[lane].Percent = clampPercent(args[0])
		} else {
			se.Levels[lane].Muted = args[0] != 0
		}
		m.Audio.Emit(AudioCommand{Kind: AudioSetVolume, Group: audioGroupSE, Volume: se.LaneLevel(lane), HasLane: true, Lane: lane})
		return continueOutcome()
	case 5:
		if lane := args[0]; lane >= 0 && lane < 3 {
			if se.LevelsSet[lane] {
				return valueOutcome(se.Levels[lane].Percent)
			}
			return valueOutcome(100)
		}
	case 7:
		if out := m.registeredSEWait(args[0], 2, 1); out.kind == outWait {
			return out
		}
	case 13:
		limit := m.Audio.VoicePanLimit
		se.Pan = (clampI32(args[0], 0, 20)*limit)/10-limit
	case 15, 18:
		slot := args[0]
		if slot < 0 || slot >= 16 {
			return continueOutcome()
		}
		control := &se.Channels[slot]
		if index == 15 {
			control.Frequency = max(0, args[1])
			if state := m.audioSlot(audioGroupSE, slot); state != nil && args[2] != 0 && args[1] > 0 {
				state.Frequency = args[1]
			}
		} else {
			control.Volume, control.HasVolume = args[1], args[1] >= 0
		}
	case 16:
		if state := m.audioSlot(audioGroupSE, args[0]); state != nil {
			if state.Frequency > 0 {
				return valueOutcome(state.Frequency)
			}
			if a.AudioSampleRate != nil {
				return valueOutcome(a.AudioSampleRate(state.Asset))
			}
		}
		return valueOutcome(-1)
	}
	return continueOutcome()
}

func (m *Machine) playRegisteredSE(slot int32, state *AudioSlot, flags, fade int32) {
	se := &m.Audio.RegisteredSE
	control := se.Channels[slot]
	state.Paused, state.Loop = false, flags&1 != 0
	if !state.SEPrefixApplied {
		state.Volume, state.Frequency = 100, control.Frequency
		if control.HasVolume {
			state.Volume = clampPercent(control.Volume)
		}
	}
	m.Audio.Emit(AudioCommand{
		Kind: AudioPlay, Group: audioGroupSE, Slot: slot, Asset: state.Asset, Loop: state.Loop,
		Volume: state.Volume, HasLane: true, Lane: state.Lane, Frequency: state.Frequency,
		FadeMS: registeredFadeMS(flags, fade, 0),
	})
	if flags&0x20 != 0 {
		state.Pan = se.Pan
		m.Audio.Emit(AudioCommand{Kind: AudioPan, Group: audioGroupSE, Slot: slot, Pan: se.Pan})
		se.Pan = 0
	}
}

func (m *Machine) registeredSEWait(slot, flags, value int32) Outcome {
	if slot >= 0 && slot < 16 && flags&2 != 0 && m.SkipState&0x30 == 0 {
		return waitOutcome(value, Wait{Kind: WaitSoundEffect, N: slot})
	}
	return valueOutcome(value)
}

func (m *Machine) SoundEffectWaitReady(slot int32) bool {
	if !m.sePlaying(slot) {
		return true
	}
	keys := m.Input.KeyPush
	if m.Buttons.ReleaseMode() {
		keys = m.Input.KeyPull
	}
	if m.SkipState == 0 && keys&(KeyMouseLeft|KeyReturn|KeySpace) == 0 {
		return false
	}
	m.stopAudio(audioGroupSE, slot, 1000)
	return true
}

func (m *Machine) registeredSEPrefix(index uint16, a *Assets) Outcome {
	counts := [...]int{4, 1, 2, 2, 1}
	args := m.popArgs(counts[index-8])
	if len(args) != counts[index-8] {
		return blockOutcome()
	}
	slot := args[0]
	if slot < 0 || slot >= 4 {
		return continueOutcome()
	}
	record := &m.Audio.RegisteredSE.Prefix[slot]
	switch index {
	case 8:
		if args[1] == 0x0fffffff {
			*record = SEPrefix{}
		} else {
			name, _ := m.resolveResourceString(args[1], a)
			*record = SEPrefix{Name: name, Set: true, Volume: args[2], Enabled: args[3]}
		}
	case 9:
		if record.Set {
			return valueOutcome(record.Volume)
		}
	case 10:
		record.Set, record.Volume, record.Enabled = true, args[1], 1
	case 11:
		if record.Set {
			record.Enabled = args[1]
		}
	case 12:
		if record.Set {
			return valueOutcome(record.Enabled)
		}
		return valueOutcome(-1)
	}
	return continueOutcome()
}
