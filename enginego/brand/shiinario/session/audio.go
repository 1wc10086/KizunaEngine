package session

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	runtime "kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core"
)

const maximumPendingAudioEvents = 4096

const (
	kzAudioBGM       = uint32(0)
	kzAudioSE        = uint32(1)
	kzAudioVoice     = uint32(2)
	kzAudioStopBGM   = uint32(3)
	kzAudioStopVoice = uint32(4)
	kzAudioStopSE    = uint32(5)
	kzAudioStopAll   = uint32(9)
	kzAudioVolume    = uint32(7)
	kzAudioPause     = uint32(10)
	kzAudioResume    = uint32(11)
)

type audioTrack struct {
	name string
	path string
	role runtime.AudioRole
	event core.AudioEvent
	playing bool
	anchor uint32
}

// A delayed callback from the shared mixer can outlive a game session.
var audioSequence atomic.Uint32

func nextAudioSerial() uint32 {
	serial := audioSequence.Add(1)
	if serial == 0 {
		serial = audioSequence.Add(1)
	}
	return serial
}

// onAudioCommand tracks logical channels as well as sending work to Flutter.
// Open, stopped and paused buffers must remain addressable after a cold load.
func (s *Session) onAudioCommand(command runtime.AudioCommand) {
	handle := command.Handle
	if handle < 0 {
		return
	}
	if command.Role == runtime.AudioRoleMovie {
		if command.Kind == runtime.AudioSetVolume {
			s.movieVolumes[handle] = command.Volume
		}
		return
	}
	track := s.audioTracks[handle]
	if track == nil {
		track = &audioTrack{}
		s.audioTracks[handle] = track
	}
	if command.Role != runtime.AudioRoleUnknown {
		track.role = command.Role
	}
	if command.Name != "" {
		track.name = command.Name
	}
	if command.Kind == runtime.AudioOpen || command.Kind == runtime.AudioPlay && track.path == "" {
		track.path = s.audioFile(track.name, command.Data)
		if track.path == "" && command.Kind == runtime.AudioPlay {
			track.path = s.savedAudioPath(track.name, "")
		}
	}
	channel := command.Channel
	if channel < 0 {
		channel = handle
	}
	key := uint32(channel)
	gain := audioGain(command.Volume, track.role, command.Decibels)
	event := core.AudioEvent{
		Path: track.path, Volume: gain, Loop: command.Loop,
		Channel: key, Group: parseAudioGroup(command.Group),
		StartMS: uint32(min(uint64(max(command.StartOffsetMs, 0)), uint64(^uint32(0)))),
	}
	switch command.Kind {
	case runtime.AudioOpen:
		track.event = event
		track.playing = false
		return
	case runtime.AudioPlay:
		event.Kind = audioRoleKind(track.role)
		if event.Kind == ^uint32(0) || event.Path == "" {
			track.playing = false
			core.Logf("shiinario: audio play handle=%d name=%q has no materialized path; completing immediately", handle, command.Name)
			if s.machine != nil {
				s.machine.NotifyAudioCompleted(handle)
			}
			return
		}
		if other := s.audioTracks[s.audioChannelHandle[key]]; other != nil && other != track {
			other.playing = false
		}
		s.audioChannelHandle[key] = handle
		event.Serial = nextAudioSerial()
		track.event, track.playing, track.anchor = event, true, s.Milliseconds()
	case runtime.AudioStop, runtime.AudioRelease:
		event.Kind = audioStopKind(track.role)
		track.playing = false
		if s.audioChannelHandle[key] == handle {
			delete(s.audioChannelHandle, key)
		}
		if command.Kind == runtime.AudioRelease {
			delete(s.audioTracks, handle)
		}
	case runtime.AudioPause:
		event.Kind = kzAudioPause
		if track.playing && !track.event.Paused {
			track.event.StartMS = track.position(s.Milliseconds())
			track.event.Paused = true
		}
	case runtime.AudioResume:
		event.Kind = kzAudioResume
		if track.event.Paused {
			track.event.Paused = false
			track.anchor = s.Milliseconds()
		}
	case runtime.AudioSetVolume:
		event.Kind = kzAudioVolume
		track.event.Volume = gain
	default:
		return
	}
	s.appendAudio(event)
}

func (a *audioTrack) position(now uint32) uint32 {
	if a.event.Paused || a.event.Loop {
		return a.event.StartMS
	}
	return a.event.StartMS + now - a.anchor
}

func (s *Session) appendAudio(event core.AudioEvent) {
	if len(s.audio) == maximumPendingAudioEvents {
		// Keep the newest control state. Script queues can produce a burst while
		// the host isolate is busy, but retaining thousands of stale volume updates
		// would make the next frame large and delay the current game sound.
		copy(s.audio, s.audio[len(s.audio)/2:])
		s.audio = s.audio[:len(s.audio)/2]
	}
	s.audio = append(s.audio, event)
}

func audioRoleKind(role runtime.AudioRole) uint32 {
	switch role {
	case runtime.AudioRoleBGM:
		return kzAudioBGM
	case runtime.AudioRoleSE:
		return kzAudioSE
	case runtime.AudioRoleVoice:
		return kzAudioVoice
	default:
		return ^uint32(0)
	}
}

func audioStopKind(role runtime.AudioRole) uint32 {
	switch role {
	case runtime.AudioRoleBGM:
		return kzAudioStopBGM
	case runtime.AudioRoleVoice:
		return kzAudioStopVoice
	default:
		return kzAudioStopSE
	}
}

// OpenShiina's 0x4A15E0 table is used by both music and movie sound.
var musicGains = func() [101]float64 {
	volumes := [...]int{
	-10000, -6643, -5643, -5058, -4643, -4321, -4058, -3836, -3643, -3473, -3321, -3184,
	-3058, -2943, -2836, -2736, -2643, -2556, -2473, -2395, -2321, -2251, -2184, -2120,
	-2058, -2000, -1943, -1888, -1836, -1785, -1736, -1689, -1643, -1599, -1556, -1514,
	-1473, -1434, -1395, -1358, -1321, -1286, -1251, -1217, -1184, -1152, -1120, -1089,
	-1058, -1029, -1000, -971, -943, -915, -888, -862, -836, -810, -785, -761,
	-736, -713, -689, -666, -643, -621, -599, -577, -556, -535, -514, -494,
	-473, -454, -434, -415, -395, -377, -358, -340, -321, -304, -286, -268,
	-251, -234, -217, -200, -184, -168, -152, -136, -120, -104, -89, -74,
	-58, -43, -29, -14, 0,
	}
	var gains [101]float64
	for i, volume := range volumes {
		gains[i] = decibelGain(volume)
	}
	return gains
}()

func musicGain(volume int) float64 {
	return musicGains[max(0, min(volume, 100))]
}

func decibelGain(volume int) float64 {
	if volume <= -10000 {
		return 0
	}
	return math.Pow(10, float64(min(volume, 0))/2000)
}

func audioGain(volume int, role runtime.AudioRole, direct bool) float64 {
	if role == runtime.AudioRoleBGM && !direct {
		return musicGain(volume)
	}
	return decibelGain(volume)
}

// AudioOpen already read the archive member for the script-visible metadata.
// Reuse those bytes and materialize only when the backend needs a file path.
func (s *Session) audioFile(name string, data []byte) string {
	if len(data) == 0 {
		return s.mediaPath(name, nil)
	}
	prepared, err := prepareAudio(data)
	if err != nil {
		core.Logf("shiinario: audio %q: %v", name, err)
		return ""
	}
	if len(prepared) == len(data) && s.data != nil {
		if path, ok := s.data.LooseFile(decodeScriptPath(name)); ok {
			return path
		}
	}
	if s.media == nil {
		return ""
	}
	path, err := s.media.Materialize(decodeScriptPath(name), prepared)
	if err != nil {
		core.Logf("shiinario: audio %q: %v", name, err)
		return ""
	}
	return path
}

func (s *Session) mediaPath(name string, data []byte) string {
	if name == "" && len(data) == 0 {
		return ""
	}
	if filepath.IsAbs(name) {
		if _, err := os.Stat(name); err == nil {
			return name
		}
	}
	virtual := decodeScriptPath(name)
	if len(data) == 0 && s.data != nil {
		if loose, ok := s.data.LooseFile(virtual); ok {
			if _, err := os.Stat(loose); err == nil {
				return loose
			}
		}
		if s.media != nil {
			if cached := s.media.paths[virtual]; cached != "" {
				if _, err := os.Stat(cached); err == nil {
					return cached
				}
			}
		}
		if s.machine != nil {
			data, _ = s.machine.ReadScriptFile(name)
		} else {
			data, _ = s.readGameFile(virtual)
		}
	}
	if len(data) == 0 || s.media == nil {
		return ""
	}
	path, err := s.media.Materialize(virtual, data)
	if err != nil {
		return ""
	}
	return path
}

func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.audio) == 0 {
		return nil
	}
	out := append([]core.AudioEvent(nil), s.audio...)
	s.audio = s.audio[:0]
	return out
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.NotifyAudioInstanceCompleted(file, voice, channel, 0)
}

func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil || s.disposed {
		return
	}
	handle := s.audioChannelHandle[channel]
	track := s.audioTracks[handle]
	if track == nil || !track.playing || serial != 0 && serial != track.event.Serial ||
		!samePath(track.path, file) || voice != (track.role == runtime.AudioRoleVoice) {
		return
	}
	track.playing = false
	delete(s.audioChannelHandle, channel)
	s.machine.NotifyAudioCompleted(handle)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func parseAudioGroup(group string) uint32 {
	value, err := strconv.ParseUint(group, 10, 32)
	if err != nil {
		return 0
	}
	return uint32(value)
}

var _ core.AudioNotifier = (*Session)(nil)
