package session

import (
	"io"
	"sort"

	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

const (
	audioBGM      uint32 = 0
	audioSE       uint32 = 1
	audioVoice    uint32 = 2
	audioStopBGM  uint32 = 3
	audioStopVoice uint32 = 4
	audioStopSE   uint32 = 5
	audioStopAll  uint32 = 9
	audioVolume   uint32 = 7
	audioFade     uint32 = 8
	audioPause    uint32 = 10
	audioResume   uint32 = 11
	audioPan      uint32 = 13
)

type audioTrack struct {
	group, slot int32
	lane int32
	name, path  string
	serial      uint32
	volume      float64
	channelGain float64
}

type audioMixer struct {
	tracks map[uint32]audioTrack
	master float64
}

func (s *Session) collectAudioLocked() {
	mixer := &s.audioMix
	if mixer.tracks == nil {
		mixer.tracks = make(map[uint32]audioTrack)
		mixer.master = float64(s.machine.Audio.Master.Effective()) / 100
	}
	for _, cmd := range s.machine.Audio.Drain() {
		if cmd.Kind == vm.AudioPlay {
			s.startAudioLocked(cmd)
			continue
		}
		if cmd.Group == 0 && cmd.Kind == vm.AudioSetVolume {
			mixer.master = float64(cmd.Volume) / 100
		}
		channels := make([]uint32, 0, len(mixer.tracks))
		for channel, track := range mixer.tracks {
			if track.group == cmd.Group || cmd.Group == 0 {
				if (cmd.Kind == vm.AudioSetVolume && (!cmd.HasLane || cmd.Lane == track.lane)) ||
					(cmd.Kind != vm.AudioSetVolume && (cmd.Slot < 0 || cmd.Slot == track.slot)) {
					channels = append(channels, channel)
				}
			}
		}
		sort.Slice(channels, func(i, j int) bool { return channels[i] < channels[j] })
		for _, channel := range channels {
			s.controlAudioLocked(channel, cmd)
		}
	}
}

func (s *Session) startAudioLocked(cmd vm.AudioCommand) {
	if cmd.Group < 1 || cmd.Group > 4 || cmd.Slot < 0 || cmd.Slot > 127 {
		s.machine.Audio.Complete(cmd.Group, cmd.Slot, cmd.Asset)
		return
	}
	channel := s.audioChannelLocked(cmd.Group, cmd.Slot)
	resource := s.audioResourceLocked(cmd.Asset)
	if resource == "" {
		s.machine.Audio.Complete(cmd.Group, cmd.Slot, cmd.Asset)
		return
	}
	path, err := s.materializeAudioLocked(resource)
	if err != nil {
		core.Logf("softpal: audio resource %q: %v",resource,err)
		s.machine.Audio.Complete(cmd.Group,cmd.Slot,cmd.Asset)
		return
	}
	s.audioSeq++
	if s.audioSeq == 0 {
		s.audioSeq++
	}
	kind := audioSE
	switch cmd.Group {
	case 1:
		kind = audioBGM
	case 3:
		kind = audioVoice
	}
	volume := float64(cmd.Volume) / 100
	settings := &s.machine.Audio
	group := [...]vm.Volume{{}, settings.BGM, settings.SE, settings.Voice, settings.BGV}
	channelGain := 1.0
	if cmd.HasLane && cmd.Group == 2 {
		channelGain = volume
		volume = float64(settings.RegisteredSE.LaneLevel(cmd.Lane))/100
	}
	if cmd.Group == 3 {
		channelGain = volume
		volume = float64(settings.Voice.Effective())/100
	}
	if !cmd.HasLane && group[cmd.Group].Muted {
		volume = 0
	}
	track := audioTrack{group: cmd.Group, slot: cmd.Slot, name: cmd.Asset, path: path, serial: s.audioSeq, volume: volume, channelGain: channelGain, lane: cmd.Lane}
	s.audioMix.tracks[channel] = track
	event := core.AudioEvent{
		Kind: kind, Path: path, Channel: channel, Serial: track.serial,
		Volume: volume * channelGain * s.audioMix.master, Loop: cmd.Loop, FadeInMS: uint32(max(0, cmd.FadeMS)),
	}
	if cmd.Frequency > 0 {
		if base := s.audioSampleRateLocked(resource); base > 0 {
			event.Rate = float64(cmd.Frequency)/float64(base)
		}
	}
	if cmd.Loop && cmd.LoopSamples[0] >= 0 && cmd.LoopSamples[1] > cmd.LoopSamples[0] {
		if rate := s.audioSampleRateLocked(resource); rate > 0 && cmd.LoopSamples[1] <= 0xffffffff {
			event.HasLoopRegion = true
			event.LoopStartMS = uint32(cmd.LoopSamples[0]*1000/int64(rate))
			event.LoopEndMS = uint32(cmd.LoopSamples[1]*1000/int64(rate))
		}
	}
	if cmd.Range.Enabled {
		s.applyAudioRangeLocked(&event, resource, cmd.Range)
	}
	s.audioOut = append(s.audioOut, event)
}

func (s *Session) controlAudioLocked(channel uint32, cmd vm.AudioCommand) {
	track := s.audioMix.tracks[channel]
	event := core.AudioEvent{Channel: channel, Serial: track.serial}
	switch cmd.Kind {
	case vm.AudioMove:
		track.slot = cmd.OtherSlot
		s.audioMix.tracks[channel] = track
		return
	case vm.AudioSetVolume:
		if cmd.Group != 0 {
			track.volume = float64(cmd.Volume) / 100
			s.audioMix.tracks[channel] = track
		}
		event.Kind = audioVolume
		event.Volume = track.volume * track.channelGain * s.audioMix.master
	case vm.AudioStop, vm.AudioFade:
		event.Kind = audioStopSE
		switch track.group {
		case 1:
			event.Kind = audioStopBGM
		case 3:
			event.Kind = audioStopVoice
		}
		if cmd.FadeMS > 0 {
			event.Kind = audioFade
			event.Frames = uint32((int64(cmd.FadeMS)*60 + 999) / 1000)
		}
		if cmd.Kind != vm.AudioFade {
			delete(s.audioMix.tracks, channel)
		}
	case vm.AudioPause:
		event.Kind = audioPause
	case vm.AudioResume:
		event.Kind = audioResume
	case vm.AudioPan:
		event.Kind = audioPan
		event.Volume = float64(cmd.Pan) / 10000
	default:
		return
	}
	s.audioOut = append(s.audioOut, event)
}

func (s *Session) audioResourceLocked(name string) string {
	if name == "" {
		return ""
	}
	for _, extension := range [...]string{"", ".ogg", ".wav", ".wma", ".mp3", ".mix"} {
		path := name + extension
		if s.rm.Exists(path) {
			return path
		}
	}
	return ""
}

// The host owns device handles. Recreate saved live lanes after VM restore
// so stale callbacks cannot finish a newly restored instance in the same slot.
func (s *Session) restoreAudioLocked() {
	clear(s.audioMix.tracks)
	s.audioMix.master = float64(s.machine.Audio.Master.Effective()) / 100
	if s.audioMix.tracks == nil {
		s.audioMix.tracks = make(map[uint32]audioTrack)
	}
	s.audioOut = []core.AudioEvent{{Kind: audioStopAll}}
	s.machine.Audio.Drain()
	keys := make([]int64, 0, len(s.machine.Audio.Slots))
	for key := range s.machine.Audio.Slots {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, key := range keys {
		group, slot := int32(key >> 32), int32(uint32(key))
		track := s.machine.Audio.Slots[key]
		if track == nil || track.Asset == "" || (track.Preloaded && track.Paused) || (track.Paused && group != 4) {
			continue
		}
		s.machine.Audio.Emit(vm.AudioCommand{
			Kind: vm.AudioPlay, Group: group, Slot: slot,
			Asset: track.Asset, Loop: track.Loop, Volume: track.Volume, Range: track.Range,
			HasLane: s.assets.Registered && group == 2, Lane: track.Lane, Frequency: track.Frequency, LoopSamples: track.LoopSamples,
		})
		if track.Pan != 0 {
			s.machine.Audio.Emit(vm.AudioCommand{Kind: vm.AudioPan, Group: group, Slot: slot, Pan: track.Pan})
		}
		if track.Paused {
			s.machine.Audio.Emit(vm.AudioCommand{Kind: vm.AudioPause, Group: group, Slot: slot})
		}
		if track.StopPending {
			fade := int32(track.StopAtMS-s.machine.TimeMS)
			if fade > 0 {
				s.machine.Audio.Emit(vm.AudioCommand{Kind: vm.AudioFade, Group: group, Slot: slot, FadeMS: fade})
			}
		}
	}
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.NotifyAudioInstanceCompleted(file, voice, channel, 0)
}

// The serial distinguishes a completion delivered late from another
// playback of the same filename on a reused channel.
func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	track, found := s.audioMix.tracks[channel]
	if !found || s.machine == nil || file != track.path || (serial != 0 && serial != track.serial) {
		return
	}
	s.machine.Audio.Complete(track.group, track.slot, track.name)
	delete(s.audioMix.tracks, channel)
}

// The application channel normally equals the VM lane. Native auto BGM
// can move a playing lane's logical index without restarting its decoder.
func (s *Session) audioChannelLocked(group, slot int32) uint32 {
	base := uint32(0xe000 + group*0x100)
	if group != 1 {
		return base + uint32(slot)
	}
	for channel, active := range s.audioMix.tracks {
		if active.group == group && active.slot == slot {
			return channel
		}
	}
	channel := base + uint32(slot)
	if _, occupied := s.audioMix.tracks[channel]; occupied {
		return base + uint32(1-slot)
	}
	return channel
}

func (s *Session) applyAudioRangeLocked(event *core.AudioEvent, resource string, offsets vm.PCMRange) {
	r, err := s.rm.OpenStream(resource)
	if err != nil {
		return
	}
	defer r.Close()
	meta := format.ProbePCMLayout(r, event.Loop && offsets.LoopEnd == 0 && offsets.LoopStart > 0)
	if offsets.Initial >= 0 {
		event.StartMS = meta.Milliseconds(uint32(offsets.Initial))
	}
	if !event.Loop || offsets.LoopStart < 0 || offsets.LoopEnd < 0 {
		return
	}
	end := uint32(offsets.LoopEnd)
	if end == 0 {
		end = meta.DecodedBytes
	}
	startMS, endMS := meta.Milliseconds(uint32(offsets.LoopStart)), meta.Milliseconds(end)
	if endMS > startMS {
		event.HasLoopRegion = true
		event.LoopStartMS, event.LoopEndMS = startMS, endMS
	}
}

func (s *Session) readVoicePlaylistLocked(name string) ([]string, bool) {
	r, err := s.rm.OpenStream(name)
	if err != nil {
		return nil, false
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, 64*4096+1))
	if err != nil {
		return nil, false
	}
	return format.ParseMIX(data)
}

func (s *Session) audioSampleRateLocked(name string) int32 {
	path := s.audioResourceLocked(name)
	if path == "" {
		return -1
	}
	r, err := s.rm.OpenStream(path)
	if err != nil {
		return -1
	}
	defer r.Close()
	rate := format.ProbePCMLayout(r, false).Rate
	if rate == 0 || rate > 384000 {
		return -1
	}
	return int32(rate)
}
