package vm

import (
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/audio"
	"kizuna/enginego/brand/reallive/vm/text"
)

// Music (1:20), PCM channels (1:21), sound effects (1:22) and voices (1:23).
//
// The Go side keeps the original's state machine but never mixes samples:
// every voice change becomes an audio.Event that the Flutter host plays.
// Clips are resolved through Sys.Clip so durations (and therefore waits)
// still come from the real files when they decode.

func ms(value int32) uint64 { return uint64(max(value, 0)) }

// reportAudio records a non-fatal media error.
func reportAudio(m *Machine, message string) {
	m.Report(message)
}

// dispatchBGM executes module 1:20.
func dispatchBGM(m *Machine, command *format.Command) (Next, error) {
	m.Sys.SyncAudioSettings()
	now := m.Sys.Now()
	switch command.Op.Opcode {
	// bgmLoop, bgmPlayEx, bgmPlay
	case 0, 1, 2:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		fadeIn, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		fadeOut, err := m.IntParamOr(command, 2, 0)
		if err != nil {
			return NextAdvance, err
		}
		looped := command.Op.Opcode != 2
		m.Sys.Sound.BgmPlay(now, name, looped, ms(fadeIn), ms(fadeOut), m.Sys.Clip(m.Sys.Sound.BgmFile(name), format.KindBgm))
		if command.Op.Opcode == 1 {
			waitEvent(m, WaitEvent{Kind: WaitBgm}, false)
		}
	case 3:
		waitEvent(m, WaitEvent{Kind: WaitBgm}, false)
	case 4:
		if m.Sys.Sound.BgmStatus(now) == 1 {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 5, 6:
		m.Sys.Sound.BgmStop()
	case 7, 107:
		m.Store = m.Sys.Sound.BgmStatus(now)
	case 8:
		if !m.Sys.Sound.BgmRewind(now) {
			reportAudio(m, "bgm rewind failed")
		}
	case 9:
		m.Sys.Sound.BgmPause(now)
	case 10:
		m.Sys.Sound.BgmResume(now)
	case 11:
		m.Store = m.Sys.Sound.BgmVolume(now)
	case 12:
		volume, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		fade, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetBgmVolume(now, volume, ms(fade))
	case 13:
		fade, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetBgmVolume(now, 255, ms(fade))
	case 14:
		fade, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetBgmVolume(now, 0, ms(fade))
	case 105:
		fade, err := m.IntParamOr(command, 0, 1000)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.BgmFadeOut(now, ms(fade))
	case 106:
		fade, err := m.IntParamOr(command, 0, 1000)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.BgmFadeOut(now, ms(fade))
		waitEvent(m, WaitEvent{Kind: WaitBgm}, false)
	// bgmTimer: milliseconds since the track started (the host owns the
	// playback position, so it reports it through Sys.BgmTimeMS).
	case 200:
		m.Store = m.Sys.BgmTimeMS
	// MCHANGELOOP / MCHANGEONESHOT: the playing track loops or not.
	case 15, 16:
		m.Sys.Sound.SetBgmLoop(command.Op.Opcode == 15, now)
	// MCHANGE(name): another track, looping as the current one does.
	case 300:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		looped := m.Sys.Sound.BgmStatus(now) == 0 || m.Sys.Sound.BgmLoop()
		m.Sys.Sound.BgmPlay(now, name, looped, 0, 0, m.Sys.Clip(m.Sys.Sound.BgmFile(name), format.KindBgm))
	// DEBUG_MPLAY(_WAIT, _ONESHOT)_MILLISECOND / _SECOND / _SAMPLE(name,
	// position): music from a point in the track.
	case 1000, 1001, 1002, 2000, 2001, 2002, 3000, 3001, 3002:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		at, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		at = max(at, 0)
		var from *audio.StartAt
		switch command.Op.Opcode / 1000 {
		case 1:
			value := audio.StartAtMS(uint64(at))
			from = &value
		case 2:
			value := audio.StartAtMS(uint64(at) * 1000)
			from = &value
		default:
			value := audio.StartAtFrame(uint32(at))
			from = &value
		}
		variant := command.Op.Opcode % 1000
		m.Sys.Sound.BgmPlayFrom(now, name, variant == 0, 0, 0, from, m.Sys.Clip(m.Sys.Sound.BgmFile(name), format.KindBgm))
		if variant == 1 {
			waitEvent(m, WaitEvent{Kind: WaitBgm}, false)
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

func channelParam(m *Machine, command *format.Command, index int) (int, error) {
	value, err := m.IntParam(command, index)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, nil
	}
	if value >= audio.WavChannels {
		return audio.WavChannels - 1, nil
	}
	return int(value), nil
}

// dispatchPCM executes module 1:21.
func dispatchPCM(m *Machine, command *format.Command) (Next, error) {
	m.Sys.SyncAudioSettings()
	now := m.Sys.Now()
	switch command.Op.Opcode {
	// wavPlay, wavPlayEx, wavLoop
	case 0, 1, 2:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		channel := -1
		if len(command.Params) > 1 {
			if channel, err = channelParam(m, command, 1); err != nil {
				return NextAdvance, err
			}
		}
		fadeIn, err := m.IntParamOr(command, 2, 0)
		if err != nil {
			return NextAdvance, err
		}
		looped := command.Op.Opcode == 2
		played, ok := m.Sys.Sound.WavPlay(now, name, channel, looped, ms(fadeIn), m.Sys.Clip(name, format.KindWav))
		if ok && command.Op.Opcode == 1 {
			waitEvent(m, WaitEvent{Kind: WaitWav, Channel: played}, false)
		}
	case 3:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		waitEvent(m, WaitEvent{Kind: WaitWav, Channel: channel}, false)
	case 4, 7:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if m.Sys.Sound.WavPlaying(channel, now) {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 5:
		if len(command.Params) == 0 {
			m.Sys.Sound.WavStopAll(0, now)
			break
		}
		fallthrough
	case 9, 10:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.WavStop(channel, 0, now)
	case 11:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = m.Sys.Sound.WavVolume(channel, now)
	case 12:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		volume, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		fade, err := m.IntParamOr(command, 2, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetWavVolume(channel, now, volume, ms(fade))
	case 13, 14:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		fade, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		volume := int32(0)
		if command.Op.Opcode == 13 {
			volume = 255
		}
		m.Sys.Sound.SetWavVolume(channel, now, volume, ms(fade))
	case 20:
		m.Sys.Sound.WavStopAll(0, now)
	// PCMEVENT_LOOP / _RANDOM / _ONESHOT(event, (name, [weight,] min, max)...)
	case 40, 41, 42:
		number, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		mode := audio.PcmEventOneShot
		switch command.Op.Opcode {
		case 40:
			mode = audio.PcmEventLoop
		case 41:
			mode = audio.PcmEventRandom
		}
		var entries []audio.PcmEventEntry
		for index := 1; index < len(command.Params); index++ {
			pieces, err := m.ComplexParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if len(pieces) == 0 {
				continue
			}
			name, err := m.EvalStr(&pieces[0])
			if err != nil {
				return NextAdvance, err
			}
			var ints []int32
			for i := 1; i < len(pieces); i++ {
				value, err := m.EvalInt(&pieces[i])
				if err != nil {
					return NextAdvance, err
				}
				ints = append(ints, value)
			}
			weight := int32(1)
			waits := ints
			if mode == audio.PcmEventRandom && len(ints) >= 3 {
				weight, waits = ints[0], ints[1:]
			}
			entry := audio.PcmEventEntry{Name: name, Weight: weight}
			if len(waits) > 0 {
				entry.WaitMin = waits[0]
			}
			if len(waits) > 1 {
				entry.WaitMax = waits[1]
			}
			entries = append(entries, entry)
		}
		if old, ok := m.Sys.PCMEvents[number]; ok {
			old.Stop(now, m.Sys.Sound, true)
		}
		m.Sys.PCMEvents[number] = audio.NewPcmEvent(mode, entries)
	// PCMEVENT_STOP(event, stop sound) / PCMEVENT_STOPALL(stop sound)
	case 50, 51:
		var numbers []int32
		var stopSound int32
		var err error
		if command.Op.Opcode == 50 {
			number, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			numbers = []int32{number}
			if stopSound, err = m.IntParamOr(command, 1, 0); err != nil {
				return NextAdvance, err
			}
		} else {
			for number := range m.Sys.PCMEvents {
				numbers = append(numbers, number)
			}
			if stopSound, err = m.IntParamOr(command, 0, 0); err != nil {
				return NextAdvance, err
			}
		}
		for _, number := range numbers {
			if event, ok := m.Sys.PCMEvents[number]; ok {
				event.Stop(now, m.Sys.Sound, stopSound != 0)
				delete(m.Sys.PCMEvents, number)
			}
		}
	// PCMEVENT_CHECK(event)
	case 52:
		number, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if _, ok := m.Sys.PCMEvents[number]; ok {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// PCMEVENT_WAIT(event)
	case 53:
		number, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		waitEvent(m, WaitEvent{Kind: WaitPcmEvent, Number: number}, false)
	// PCMBUF_LOAD / PCMBUF_FREE / PCMBUF_FREEALL: preloading; files are read
	// when played.
	case 1000, 1001, 1002:
	// wavRewind(channel)
	case 8:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if !m.Sys.Sound.WavRewind(now, channel) {
			reportAudio(m, "wav rewind failed")
		}
	// PCMCHANGELOOP / PCMCHANGEONESHOT(channel)
	case 15, 16:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetWavLoop(channel, command.Op.Opcode == 15, now)
	// PCMSTOPALLMAIN / PCMSTOPALLEXTRA: the first / second half of channels.
	case 21, 22:
		half := audio.WavChannels / 2
		from, to := 0, half
		if command.Op.Opcode == 22 {
			from, to = half, audio.WavChannels
		}
		for channel := from; channel < to; channel++ {
			m.Sys.Sound.WavStop(channel, 0, now)
		}
	// PCMVOLSETALL(volume) / PCMVOLMAXALL(time) / PCMVOLMINALL(time)
	case 32, 33, 34:
		volume := int32(0)
		fade := uint64(0)
		var err error
		switch command.Op.Opcode {
		case 32:
			volume, err = m.IntParam(command, 0)
		case 33:
			volume = 255
			fadeValue, errFade := m.IntParamOr(command, 0, 0)
			err, fade = errFade, ms(fadeValue)
		default:
			fadeValue, errFade := m.IntParamOr(command, 0, 0)
			err, fade = errFade, ms(fadeValue)
		}
		if err != nil {
			return NextAdvance, err
		}
		for channel := 0; channel < audio.WavChannels; channel++ {
			m.Sys.Sound.SetWavVolume(channel, now, volume, fade)
		}
	// PCMFADECHECK(channel)
	case 107:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = objBool(m.Sys.Sound.WavFading(channel, now))
	// PCMPLAYWAITKEY(name, channel) / PCMWAITKEY(channel): a click ends the
	// wait.
	case 201:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		channel, err := channelParam(m, command, 1)
		if err != nil {
			return NextAdvance, err
		}
		played, ok := m.Sys.Sound.WavPlay(now, name, channel, false, 0, m.Sys.Clip(name, format.KindWav))
		if ok {
			waitEvent(m, WaitEvent{Kind: WaitWav, Channel: played}, true)
		}
	case 203:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		waitEvent(m, WaitEvent{Kind: WaitWav, Channel: channel}, true)
	case 105, 106:
		channel, err := channelParam(m, command, 0)
		if err != nil {
			return NextAdvance, err
		}
		fade, err := m.IntParamOr(command, 1, 1000)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.WavStop(channel, ms(fade), now)
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// dispatchSE executes module 1:22.
func dispatchSE(m *Machine, command *format.Command) (Next, error) {
	m.Sys.SyncAudioSettings()
	now := m.Sys.Now()
	switch command.Op.Opcode {
	case 0:
		number, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.PlaySE(number)
	// SEVOLGET / SEVOLSET(volume) / SEVOLMAX(time) / SEVOLMIN(time)
	case 11:
		m.Store = m.Sys.Sound.SeVolume(now)
	case 12, 13, 14:
		volume := int32(0)
		fade := uint64(0)
		var err error
		switch command.Op.Opcode {
		case 12:
			volume, err = m.IntParam(command, 0)
		case 13:
			volume = 255
			fadeValue, errFade := m.IntParamOr(command, 0, 0)
			err, fade = errFade, ms(fadeValue)
		default:
			fadeValue, errFade := m.IntParamOr(command, 0, 0)
			err, fade = errFade, ms(fadeValue)
		}
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetSeVolume(now, volume, fade)
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// koePlay starts a voice and records it for the backlog.
func koePlay(m *Machine, id int32, character *int32) {
	m.Sys.LastKoe = [2]int32{id, 0}
	if character != nil {
		m.Sys.LastKoe[1] = *character
	}
	active := m.Sys.Text.Active
	m.Sys.Text.CurrentPage.Voices = append(m.Sys.Text.CurrentPage.Voices, id)
	state := &m.Sys.Text.States[active]
	state.KoeMarkers = append(state.KoeMarkers, text.KoeMarker{X: state.X, Y: state.Y, Koe: id})
	if m.Sys.ShouldFastForward() {
		return
	}
	m.Sys.SyncAudioSettings()
	if character != nil && !m.Sys.Sound.CharacterEnabled(*character) {
		return
	}
	now := m.Sys.Now()
	m.Sys.Sound.KoePlay(now, id, m.Sys.VoiceClip(id))
}

// dispatchKOE executes module 1:23.
func dispatchKOE(m *Machine, command *format.Command) (Next, error) {
	m.Sys.SyncAudioSettings()
	now := m.Sys.Now()
	switch command.Op.Opcode {
	// koePlay, koePlayEx, koePlayExC and the "Do" variants, which play
	// whatever the character switches say.
	case 0, 1, 7, 8, 9, 10:
		id, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		var character *int32
		if len(command.Params) > 1 {
			value, err := m.IntParam(command, 1)
			if err != nil {
				return NextAdvance, err
			}
			character = &value
		}
		honour := command.Op.Opcode == 0 || command.Op.Opcode == 1 || command.Op.Opcode == 7
		if !honour {
			character = nil
		}
		koePlay(m, id, character)
		switch command.Op.Opcode {
		case 1, 9:
			waitEvent(m, WaitEvent{Kind: WaitKoe}, false)
		case 7, 10:
			waitEvent(m, WaitEvent{Kind: WaitKoe}, true)
		}
	case 3:
		waitEvent(m, WaitEvent{Kind: WaitKoe}, false)
	case 4:
		if m.Sys.Sound.KoePlaying(now) {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// KOE_REPLAY_CLEAR: drop the voice-replay markers.
	case 101:
		for index := range m.Sys.Text.States {
			m.Sys.Text.States[index].KoeMarkers = nil
		}
	case 5:
		m.Sys.Sound.KoeStop()
	case 6:
		waitEvent(m, WaitEvent{Kind: WaitKoe}, true)
	case 11:
		m.Store = m.Sys.Sound.KoeVolume(now)
	case 12:
		volume, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		fade, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Sound.SetKoeVolume(now, volume, ms(fade))
	case 13, 14:
		fade, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		volume := int32(0)
		if command.Op.Opcode == 13 {
			volume = 255
		}
		m.Sys.Sound.SetKoeVolume(now, volume, ms(fade))
	// KOE_DONT_MEMORY / KOEPLAYWAIT_ / KOEPLAYWAITKEY_ and the EX forms
	// (which ignore the character switches): a voice that is not
	// remembered for replay or the backlog.
	case 15, 16, 17, 18, 19, 20:
		id, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if !m.Sys.ShouldFastForward() {
			m.Sys.Sound.KoePlay(now, id, m.Sys.VoiceClip(id))
		}
		switch (command.Op.Opcode - 15) % 3 {
		case 1:
			waitEvent(m, WaitEvent{Kind: WaitKoe}, false)
		case 2:
			waitEvent(m, WaitEvent{Kind: WaitKoe}, true)
		}
	// SET_KOEFILEMODE(mode): which voice archives to read; any is read.
	case 100:
		mode, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Remembered[23100] = mode
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
