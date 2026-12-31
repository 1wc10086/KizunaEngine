package vm

import "strings"

// Audio extcalls: category 4 (BGM), 5 (SE) and 13 (voice/BGV).
//
// Ported from softpal-rs `dispatch_bgm_ext`, `dispatch_se_ext`,
// `dispatch_voice_ext`, the registered-SE wrappers and the BGV helpers. The VM
// never decodes or mixes audio: it tracks the script-visible volume groups and
// sound slots and queues AudioCommand verbs that the Flutter host executes.
//
// Groups follow AudioCommand.Group: 0 master, 1 BGM, 2 SE, 3 voice, 4 BGV.

const (
	audioGroupMaster int32 = 0
	audioGroupBGM    int32 = 1
	audioGroupSE     int32 = 2
	audioGroupVoice  int32 = 3
	audioGroupBGV    int32 = 4
)

// audioSlotKey packs (group, slot) the way the native sound wrapper table
// keys its entries.
func audioSlotKey(group, slot int32) int64 {
	return int64(group)<<32 | int64(uint32(slot))
}

func (m *Machine) audioSlot(group, slot int32) *AudioSlot {
	return m.Audio.Slots[audioSlotKey(group, slot)]
}

func (m *Machine) setAudioSlot(group, slot int32, state *AudioSlot) {
	if m.Audio.Slots == nil {
		m.Audio.Slots = make(map[int64]*AudioSlot)
	}
	m.Audio.Slots[audioSlotKey(group, slot)] = state
}

func (m *Machine) clearAudioSlot(group, slot int32) {
	delete(m.Audio.Slots, audioSlotKey(group, slot))
}

// nextFreeAudioSlot mirrors next_free_audio_slot: the lowest empty lane, or 0
// when every lane is busy (the native fallback).
func (m *Machine) nextFreeAudioSlot(group, limit int32) int32 {
	for slot := int32(0); slot < limit; slot++ {
		if m.audioSlot(group, slot) == nil {
			return slot
		}
	}
	return 0
}

// clampPercent matches the native percent clamp used by every volume setter.
func clampPercent(v int32) int32 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// setGroupVolume stores a configured percent and queues the audible level.
// Native keeps the configured value while muted, so Volume carries both and
// the command gets Effective().
func (m *Machine) setGroupVolume(group int32, target *Volume, percent int32) {
	target.Percent = clampPercent(percent)
	m.Audio.Emit(AudioCommand{Kind: AudioSetVolume, Group: group, Volume: target.Effective()})
}

// setGroupMuted gates a group without touching its configured percent.
func (m *Machine) setGroupMuted(group int32, target *Volume, muted bool) {
	target.Muted = muted
	m.Audio.Emit(AudioCommand{Kind: AudioSetVolume, Group: group, Volume: target.Effective()})
}

// playAudio records a slot and queues its play verb. Volume is the channel
// percent; the host applies group volume on top of it.
func (m *Machine) playAudio(group, slot int32, name string, loop bool, volume, fadeMS int32) {
	volume = clampPercent(volume)
	m.setAudioSlot(group, slot, &AudioSlot{Asset: name, Volume: volume, Loop: loop})
	m.Audio.Emit(AudioCommand{
		Kind: AudioPlay, Group: group, Slot: slot, Asset: name,
		Loop: loop, Volume: volume, FadeMS: max32(fadeMS, 0),
	})
}

// stopAudio clears one lane (slot < 0: every lane of the group) and queues
// the stop verb.
func (m *Machine) stopAudio(group, slot, fadeMS int32) {
	if slot < 0 {
		for key := range m.Audio.Slots {
			if int32(key>>32) == group {
				delete(m.Audio.Slots, key)
			}
		}
	} else {
		m.clearAudioSlot(group, slot)
	}
	m.Audio.Emit(AudioCommand{Kind: AudioStop, Group: group, Slot: slot, FadeMS: max32(fadeMS, 0)})
}

// usableAudioName rejects unresolved names, empty slots and the native "#"
// clear sentinel, all of which the original treats as a no-op.
func usableAudioName(name string, ok bool) bool {
	return ok && name != "" && name != "#"
}

// slotWrapperResult mirrors bgm_wrapper_result: newer wrappers return the
// slot into the destination; the original profile is void and preserves it.
func slotWrapperResult(slot int32, a *Assets) Outcome {
	if a.Extended || a.Registered {
		return valueOutcome(slot)
	}
	return continueOutcome()
}

// bgmFadeDuration mirrors bgm_fade_duration: the fade only applies with flag
// bit 2, and skip state quarters the duration.
func (m *Machine) bgmFadeDuration(flags, duration int32) int32 {
	d := uint32(duration)
	if m.SkipState != 0 {
		d >>= 4
	}
	return int32(d * uint32(flags&4))
}

// audioExt routes one audio extcall. Handled=false falls back to the audited
// null-handler path (pop the signature count, write zero, continue).
func (m *Machine) audioExt(category, index uint16, a *Assets) (Outcome, bool) {
	switch category {
	case 4:
		return m.bgmExt(index, a)
	case 5:
		return m.seExt(index, a)
	case 13:
		return m.voiceExt(index, a)
	}
	return Outcome{}, false
}

// bgmExt implements Game category 4, the BGM wrappers. Pop counts follow the
// reference runtime: 7 play, 2 stop, 1 for volume/mute setters, 5 for load and
// 3 for play-loaded.
func (m *Machine) queueBGM(slot int32, state *AudioSlot, fadeMS int32) {
	m.Audio.Emit(AudioCommand{
		Kind: AudioPlay, Group: audioGroupBGM, Slot: slot, Asset: state.Asset,
		Loop: state.Loop, Volume: state.Volume, FadeMS: max(0, fadeMS), Range: state.Range,
	})
}

func (m *Machine) bgmExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // bgm_play(slot, name, flags, fade_units, initial, loop_start, loop_end)
		args := m.popArgs(7)
		if len(args) < 7 {
			return blockOutcome(), true
		}
		slot := args[0]
		auto := slot == -1
		if auto {
			slot = 0
		}
		if slot < 0 || slot > 1 {
			return continueOutcome(), true
		}
		name, ok := m.resolveResourceString(args[1], a)
		if !usableAudioName(name, ok) {
			return slotWrapperResult(slot, a), true
		}
		if auto {
			a0, a1 := m.audioSlot(audioGroupBGM, 0), m.audioSlot(audioGroupBGM, 1)
			if a0 != nil && a1 != nil {
				m.stopAudio(audioGroupBGM, -1, 0)
			} else if a0 != nil {
				m.setAudioSlot(audioGroupBGM, 1, a0)
				m.Audio.Emit(AudioCommand{Kind: AudioMove, Group: audioGroupBGM, Slot: 0, OtherSlot: 1})
			}
		}
		state := &AudioSlot{
			Asset: name, Volume: m.Audio.BGM.Percent, Loop: args[2]&1 != 0,
			Range: PCMRange{Enabled: args[2]&16 != 0, Initial: args[4], LoopStart: args[5], LoopEnd: args[6]},
		}
		m.setAudioSlot(audioGroupBGM, slot, state)
		m.queueBGM(slot, state, m.bgmFadeDuration(args[2], args[3]))
		return slotWrapperResult(slot, a), true

	case 1: // bgm_stop(slot, fade_ms)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		fade := args[1]
		if m.SkipState != 0 {
			fade >>= 4
		}
		for slot := int32(0); slot < 2; slot++ {
			if args[0] != -1 && args[0] != slot {
				continue
			}
			if m.audioSlot(audioGroupBGM, slot) == nil {
				continue
			}
			m.stopAudio(audioGroupBGM, slot, fade)
		}
		return continueOutcome(), true

	case 2: // bgm_set_volume(volume)
		args := m.popArgs(1)
		volume := int32(100)
		if len(args) > 0 {
			volume = args[0]
		}
		m.setGroupVolume(audioGroupBGM, &m.Audio.BGM, volume)
		return valueOutcome(1), true

	case 3: // bgm_get_volume()
		m.popArgs(0)
		return valueOutcome(m.Audio.BGM.Percent), true

	case 4: // bgm_get_auto_volume()
		m.popArgs(0)
		if !m.Audio.BGMAutoSet {
			return valueOutcome(100), true
		}
		return valueOutcome(m.Audio.BGMAutoVolume.Percent), true

	case 6: // bgm_set_auto_volume(enabled, volume)
		args := m.popArgs(2)
		enabled := int32(0)
		if len(args) > 0 {
			enabled = args[0]
		}
		if len(args) > 1 {
			m.Audio.BGMAutoVolume.Percent = clampPercent(args[1])
			m.Audio.BGMAutoSet = true
		}
		m.Audio.BGMAutoVolume.Muted = enabled == 0
		if enabled == 0 {
			m.Audio.Emit(AudioCommand{Kind: AudioSetVolume, Group: audioGroupBGM, Volume: m.Audio.BGM.Effective()})
		}
		return valueOutcome(1), true

	case 8: // get_bgm_filename(value)
		name, ok := m.resolveResourceString(textArg(m.popArgs(1), 0, 0), a)
		if !ok {
			return valueOutcome(0), true
		}
		return valueOutcome(dynamicStringHandle(m.Strings.Alloc(name))), true

	case 9: // bgm_load(slot, name, initial, loop_start, loop_end)
		args := m.popArgs(5)
		if len(args) < 5 {
			return blockOutcome(), true
		}
		slot := args[0]
		if slot < 0 || slot > 1 {
			return continueOutcome(), true
		}
		name, ok := m.resolveResourceString(args[1], a)
		if usableAudioName(name, ok) {
			// Preloaded: tracked but not playing until bgm_play_loaded.
			m.setAudioSlot(audioGroupBGM, slot, &AudioSlot{
				Asset: name, Volume: m.Audio.BGM.Percent, Paused: true, Preloaded: true,
				Range: PCMRange{Enabled: args[2]|args[3]|args[4] != 0, Initial: args[2], LoopStart: args[3], LoopEnd: args[4]},
			})
		}
		return slotWrapperResult(slot, a), true

	case 10: // bgm_play_loaded(slot, flags, fade_units)
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		slot := args[0]
		if slot < 0 || slot > 1 {
			return continueOutcome(), true
		}
		if state := m.audioSlot(audioGroupBGM, slot); state != nil && state.Asset != "" {
			state.Paused, state.Preloaded = false, false
			state.Loop = args[1]&1 != 0
			m.queueBGM(slot, state, m.bgmFadeDuration(args[1], args[2]))
		}
		return slotWrapperResult(slot, a), true

	case 11: // set_master_volume(volume)
		args := m.popArgs(1)
		volume := int32(100)
		if len(args) > 0 {
			volume = args[0]
		}
		m.setGroupVolume(audioGroupMaster, &m.Audio.Master, volume)
		return valueOutcome(1), true

	case 12: // get_master_volume()
		m.popArgs(0)
		return valueOutcome(m.Audio.Master.Percent), true

	case 13: // mute_master_volume(muted)
		args := m.popArgs(1)
		muted := int32(1)
		if len(args) > 0 {
			muted = args[0]
		}
		m.setGroupMuted(audioGroupMaster, &m.Audio.Master, muted != 0)
		return valueOutcome(1), true

	case 14: // bgm_mute(muted)
		args := m.popArgs(1)
		muted := int32(1)
		if len(args) > 0 {
			muted = args[0]
		}
		m.setGroupMuted(audioGroupBGM, &m.Audio.BGM, muted != 0)
		return valueOutcome(1), true

	case 15: // mute_bgm_auto_volume(muted)
		m.Audio.BGMAutoVolume.Muted = textArg(m.popArgs(1), 0, 1) != 0
		return valueOutcome(1), true
	}
	return Outcome{}, false
}

// seExt implements Game category 5. The base profile uses the classic SE
// wrappers; the registered profile routes the same indices through the newer
// EXE wrappers, which additionally preload lanes and take a lane selector.
func (m *Machine) seExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // se_load(slot, name) / registered preload(name, slot, lane)
		if a.Registered {
			args := m.popArgs(3)
			if len(args) < 3 {
				return blockOutcome(), true
			}
			if name, ok := m.resolveResourceString(args[0], a); ok {
				m.setAudioSlot(audioGroupSE, args[1], &AudioSlot{Asset: name, Volume: 100, Paused: true, Preloaded: true})
			}
			return continueOutcome(), true
		}
		count := 2
		if a.Extended {
			count = 3
		}
		args := m.popArgs(count)
		if len(args) < count {
			return blockOutcome(), true
		}
		slot, nameValue := args[0], args[1]
		if a.Extended {
			// The extended layout pushes name first, then slot.
			slot, nameValue = args[1], args[0]
		}
		if name, ok := m.resolveResourceString(nameValue, a); ok {
			m.setAudioSlot(audioGroupSE, slot, &AudioSlot{Asset: name, Volume: 100, Paused: true, Preloaded: true})
		}
		return valueOutcome(slot), true

	case 1:
		if a.Registered { // registered play of a preloaded lane(slot, flags, fade)
			args := m.popArgs(3)
			if len(args) < 3 {
				return blockOutcome(), true
			}
			slot := args[0]
			if slot < 0 || slot >= 16 {
				return continueOutcome(), true
			}
			if state := m.audioSlot(audioGroupSE, slot); state != nil && state.Asset != "" {
				state.Paused, state.Preloaded = false, false
				state.Loop = args[1]&1 != 0
				m.Audio.Emit(AudioCommand{
					Kind: AudioPlay, Group: audioGroupSE, Slot: slot, Asset: state.Asset,
					Loop: state.Loop, Volume: state.Volume,
					FadeMS: registeredFadeMS(args[1], args[2], m.SkipState),
				})
			}
			return continueOutcome(), true
		}
		if a.Extended { // extended se_play(slot, flags, loop)
			args := m.popArgs(3)
			if len(args) < 3 {
				return blockOutcome(), true
			}
			if state := m.audioSlot(audioGroupSE, args[0]); state != nil {
				state.Paused, state.Preloaded = false, false
				state.Loop = args[2] != 0
				m.Audio.Emit(AudioCommand{
					Kind: AudioPlay, Group: audioGroupSE, Slot: args[0], Asset: state.Asset,
					Loop: state.Loop, Volume: state.Volume,
				})
			}
			return valueOutcome(1), true
		}
		fallthrough

	case 2: // se_play(slot, name, unknown, flags, volume)
		args := m.popArgs(5)
		if len(args) < 5 {
			return blockOutcome(), true
		}
		slot := args[0]
		if slot == -1 {
			slot = m.nextFreeAudioSlot(audioGroupSE, 16)
		}
		name, ok := m.resolveResourceString(args[1], a)
		if !usableAudioName(name, ok) {
			return valueOutcome(slot), true
		}
		m.playAudio(audioGroupSE, slot, name, args[3]&1 != 0, args[4], 0)
		return valueOutcome(slot), true

	case 3, 6: // se_stop(slot, fade_ms)
		args := m.popArgs(2)
		slot := int32(-1)
		if len(args) > 0 {
			slot = args[0]
		}
		fade := int32(0)
		if index == 3 && len(args) > 1 && m.SkipState == 0 {
			fade = max32(args[1], 0)
		}
		m.stopAudio(audioGroupSE, slot, fade)
		if a.Registered {
			return continueOutcome(), true
		}
		return valueOutcome(1), true

	case 4: // se_set_volume(volume, slot)
		args := m.popArgs(2)
		volume, slot := int32(100), int32(0)
		if len(args) > 0 {
			volume = args[0]
		}
		if len(args) > 1 {
			slot = args[1]
		}
		volume = clampPercent(volume)
		if state := m.audioSlot(audioGroupSE, slot); state != nil {
			state.Volume = volume
		} else {
			m.setAudioSlot(audioGroupSE, slot, &AudioSlot{Volume: volume})
		}
		m.setGroupVolume(audioGroupSE, &m.Audio.SE, m.effectiveSELevel())
		if a.Registered {
			return continueOutcome(), true
		}
		return valueOutcome(1), true

	case 5: // se_get_volume(slot)
		args := m.popArgs(1)
		slot := int32(0)
		if len(args) > 0 {
			slot = args[0]
		}
		if state := m.audioSlot(audioGroupSE, slot); state != nil {
			return valueOutcome(state.Volume), true
		}
		return valueOutcome(m.Audio.SE.Percent), true

	case 7: // se_wait(slot)
		args := m.popArgs(1)
		slot := int32(-1)
		if len(args) > 0 {
			slot = args[0]
		}
		if m.sePlaying(slot) {
			// Native rewinds the PC and re-polls; the host owns completion
			// here, so a one-frame wait is the portable equivalent.
			return waitOutcome(1, Wait{Kind: WaitFrame, N: 1}), true
		}
		return valueOutcome(1), true

	case 14: // se_mute(mute_flag, slot)
		args := m.popArgs(2)
		flag := int32(1)
		if len(args) > 0 {
			flag = args[0]
		}
		m.setGroupMuted(audioGroupSE, &m.Audio.SE, flag != 0)
		return valueOutcome(1), true
	}
	return Outcome{}, false
}

// registeredFadeMS applies a fade only when the native flag bit 2 is set and
// the skip state is clear.
func registeredFadeMS(flags, fade, skipState int32) int32 {
	if flags&4 == 0 || skipState != 0 {
		return 0
	}
	return max32(fade, 0)
}

// effectiveSELevel projects the per-lane SE percentages onto the single host
// SE group by taking the loudest active lane (native plays each lane, but the
// AudioCommand surface has one group level).
func (m *Machine) effectiveSELevel() int32 {
	best := int32(0)
	found := false
	for key, state := range m.Audio.Slots {
		if int32(key>>32) != audioGroupSE || state.Paused {
			continue
		}
		found = true
		if state.Volume > best {
			best = state.Volume
		}
	}
	if !found {
		return 100
	}
	return best
}

// sePlaying reports whether a tracked SE lane is still active. slot -1 checks
// every lane, like the native wait mask.
func (m *Machine) sePlaying(slot int32) bool {
	for key, state := range m.Audio.Slots {
		if int32(key>>32) != audioGroupSE || state.Paused {
			continue
		}
		lane := int32(uint32(key))
		if slot == -1 || lane == slot {
			return true
		}
	}
	return false
}

// voiceExt implements Game category 13 (voice, BGV and the wait aliases).
func (m *Machine) voiceExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // voice_play(slot, name, flags, fade_ms)
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		slot := args[0]
		if slot == -1 {
			slot = m.nextFreeAudioSlot(audioGroupVoice, 8)
		}
		name, ok := m.resolveResourceString(args[1], a)
		if !usableAudioName(name, ok) {
			return valueOutcome(0), true
		}
		fade := int32(0)
		if args[2]&4 != 0 {
			fade = max32(args[3], 0)
		}
		if slot < 0 || slot >= 8 {
			return valueOutcome(0), true
		}
		m.playVoiceResource(slot, name, args[2], fade, a)
		if a.Registered {
			return valueOutcome(slot), true
		}
		// Koikake's wrapper preserves the destination operand.
		return continueOutcome(), true

	case 1: // voice_stop(slot, fade_ms)
		args := m.popArgs(2)
		slot := int32(-1)
		if len(args) > 0 {
			slot = args[0]
		}
		fade := int32(0)
		if len(args) > 1 {
			fade = max32(args[1], 0)
		}
		m.stopAudio(audioGroupVoice, slot, fade)
		return valueOutcome(1), true

	case 2: // voice_set_volume(volume)
		args := m.popArgs(1)
		volume := int32(100)
		if len(args) > 0 {
			volume = args[0]
		}
		m.Text.VoiceVolume = clampPercent(volume)
		m.setGroupVolume(audioGroupVoice, &m.Audio.Voice, volume)
		return valueOutcome(1), true

	case 3: // voice_get_volume()
		m.popArgs(0)
		return valueOutcome(m.Audio.Voice.Percent), true

	case 4, 5, 6, 7, 11, 12, 13, 14, 15, 16, 17:
		return m.voiceConfigExt(index, a), true

	case 8: // bgv_play(slot, name, flags, fade_ms)
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		slot := args[0]
		if slot == -1 {
			slot = m.nextFreeAudioSlot(audioGroupBGV, 8)
		}
		if slot < 0 || slot >= 8 {
			return valueOutcome(0), true
		}
		if m.audioSlot(audioGroupBGV, slot) != nil {
			m.stopAudio(audioGroupBGV, slot, 0)
		}
		name, ok := m.resolveResourceString(args[1], a)
		if !usableAudioName(name, ok) || strings.HasSuffix(strings.ToLower(name), ".mix") {
			return valueOutcome(slot), true
		}
		fade := int32(0)
		if args[2]&4 != 0 && m.SkipState == 0 {
			fade = max32(args[3], 0)
		}
		m.playAudio(audioGroupBGV, slot, name, args[2]&1 != 0, m.Audio.BGV.Percent, fade)
		// Native returns the selected lane even when loading fails.
		return valueOutcome(slot), true

	case 9: // bgv_stop(slot, fade_ms)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		fade := max32(args[1], 0)
		if m.Audio.BGV.Muted || m.SkipState != 0 {
			fade = 0
		}
		for slot := int32(0); slot < 8; slot++ {
			if args[0] != -1 && args[0] != slot {
				continue
			}
			state := m.audioSlot(audioGroupBGV, slot)
			if state == nil {
				continue
			}
			if fade == 0 {
				m.stopAudio(audioGroupBGV, slot, 0)
			} else {
				state.Loop, state.StopPending = false, true
				state.StopAtMS = m.TimeMS+uint32(fade)
				m.Audio.Emit(AudioCommand{Kind: AudioFade, Group: audioGroupBGV, Slot: slot, FadeMS: fade})
			}
		}
		return valueOutcome(1), true

	case 10: // bgv_enable(flag)
		m.Text.BGVEnabled = textArg(m.popArgs(1), 0, 1) != 0
		return valueOutcome(1), true


	case 18: // voice_wait(slot)
		args := m.popArgs(1)
		slot := int32(-1)
		if len(args) > 0 {
			slot = args[0]
		}
		if m.VoicePlaying(slot) {
			// Re-run the wrapper after one frame so it can observe the
			// completion callback without losing its consumed argument.
			m.Stack = append(m.Stack, slot)
			m.PC -= m.ExtcallInstrSize
			return waitOutcome(1, Wait{Kind: WaitFrame, N: 1}), true
		}
		return valueOutcome(1), true

	case 19: // bgv_pause(slot, paused, fade_ms)
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		slot, paused := args[0], args[1] != 0
		fade := max32(args[2], 0)
		apply := func(lane int32) {
			state := m.audioSlot(audioGroupBGV, lane)
			if state == nil || state.Paused == paused {
				return
			}
			state.Paused = paused
			kind := AudioResume
			if paused {
				kind = AudioPause
			}
			m.Audio.Emit(AudioCommand{Kind: kind, Group: audioGroupBGV, Slot: lane, Asset: state.Asset, FadeMS: fade})
		}
		if slot == -1 {
			for lane := int32(0); lane < 8; lane++ {
				apply(lane)
			}
		} else {
			apply(slot)
		}
		return valueOutcome(1), true

	case 20: // bgv_mute(muted)
		args := m.popArgs(1)
		muted := int32(1)
		if len(args) > 0 {
			muted = args[0]
		}
		m.setGroupMuted(audioGroupBGV, &m.Audio.BGV, muted != 0)
		return valueOutcome(1), true

	case 21: // set_bgv_volume(percent)
		args := m.popArgs(1)
		volume := int32(100)
		if len(args) > 0 {
			volume = args[0]
		}
		m.setGroupVolume(audioGroupBGV, &m.Audio.BGV, volume)
		return valueOutcome(1), true

	case 22: // get_bgv_volume()
		m.popArgs(0)
		return valueOutcome(m.Audio.BGV.Percent), true

	case 23: // voice slot bookkeeping
		m.popArgs(1)
		return valueOutcome(1), true

	case 24: // voice_mute(muted)
		args := m.popArgs(1)
		muted := int32(1)
		if len(args) > 0 {
			muted = args[0]
		}
		m.setGroupMuted(audioGroupVoice, &m.Audio.Voice, muted != 0)
		return valueOutcome(1), true

	case 25:
		m.popArgs(2)
		return valueOutcome(1), true

	case 26:
		m.popArgs(0)
		return valueOutcome(1), true

	case 28, 29, 30, 31, 32, 34, 35, 36:
		// Category 13 aliases of the category 7 wait family.
		waitIndex := map[uint16]uint16{28: 0, 29: 1, 30: 2, 31: 3, 32: 4, 34: 6, 35: 7, 36: 8}
		return m.dispatchWaitExt(waitIndex[index]), true
	}
	return Outcome{}, false
}

// voicePlaying reports whether a tracked voice lane is active. slot -1 checks
// the eight ADV lanes, matching the native 0xFF wait mask.
func (m *Machine) VoicePlaying(slot int32) bool {
	for key, state := range m.Audio.Slots {
		if int32(key>>32) != audioGroupVoice || state.Paused {
			continue
		}
		lane := int32(uint32(key))
		if slot == -1 {
			if lane >= 0 && lane < 8 {
				return true
			}
			continue
		}
		if lane == slot {
			return true
		}
	}
	return false
}
