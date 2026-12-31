// Package audio ports RealLive's sound bookkeeping to Go.
//
// Nothing is decoded or mixed here: the Go side keeps the same virtual-clock
// state machine as the Rust engine and appends Event values to a queue. The
// Flutter host owns the audio device and consumes the queue, so behaviour
// (waits, fades, loop flags, channel reuse) stays deterministic in tests.
package audio

import (
	"math"
	"strconv"
	"strings"

	format "kizuna/enginego/brand/reallive/format"
)

// Event kinds appended to the queue. Kind 9 covers every change to an
// already playing voice: volume ramps, loop mode and pause/resume.
const (
	EventBgmStart   uint32 = 1
	EventBgmStop    uint32 = 2
	EventWavStart   uint32 = 3
	EventWavStop    uint32 = 4
	EventKoeStart   uint32 = 5
	EventKoeStop    uint32 = 6
	EventMovieStart uint32 = 7
	EventMovieStop  uint32 = 8
	EventVolume     uint32 = 9
	EventFadeOut    uint32 = 10
	EventPause      uint32 = 11
	EventResume     uint32 = 12
	EventLoopMode   uint32 = 13
)

// Event groups: which subsystem an event belongs to. Channel is the PCM
// channel for GroupWAV (0..WavChannels-1) and ChannelNone for GroupSE.
const (
	GroupBGM uint32 = iota
	GroupWAV
	GroupSE
	GroupKOE
	GroupMovie
)

// ChannelNone marks an event that is not tied to a PCM channel.
const ChannelNone uint32 = ^uint32(0)

// Event is one command for the Flutter audio host.
//
// Kind selects the meaning:
//
//	1 BGM start    Path is the track file; Names is [requested name, file];
//	               Frames/StartMS describe the trimmed clip and seek offset.
//	2 BGM stop     Serial identifies the voice that stopped.
//	3 WAV/SE start Group says which; Channel is the PCM channel (ChannelNone
//	               for interface sounds).
//	4 WAV/SE stop
//	5 KOE start    Path is the resolved voice name; Names is [voice id].
//	6 KOE stop
//	7 movie start  Path is the host-provided movie sound name.
//	8 movie stop
//	9 voice update Volume is the current/target volume, StartMS the fade
//	               duration in ms, Loop/Paused the current flags.
//
// Volume is 0..1 after settings and script volume; the host multiplies the
// device volume itself. Serial is unique per started voice, so a stop or
// update can be matched to its start.
type Event struct {
	Kind    uint32
	Path    string
	Volume  float64
	Loop    bool
	Channel uint32
	Group   uint32
	Names   []string
	Frames  uint32
	StartMS uint32
	Paused  bool
	Serial  uint32
	FadeInMS uint32
	LoopStartMS uint32
	LoopEndMS uint32
}

// Audio channel groups used by Settings.
const (
	ChannelBGM = iota
	ChannelPCM
	ChannelSE
	ChannelKOE
	ChannelCount
)

// Settings is the subset of engine settings the sound state machine reads.
// The VM fills it in; the defaults are everything enabled at full volume.
type Settings struct {
	Enabled [ChannelCount]bool
	Volume  [ChannelCount]int32
	// Music ducks under voice playback.
	BgmKoeFade    bool
	BgmKoeFadeVol int32
	// KoeMode 2 is "text only": no voice is played.
	KoeMode int32
	// UseKoe maps a #KOEONOFF switch to whether it is on.
	UseKoe map[int32]bool
}

// DefaultSettings enables every channel at full volume.
func DefaultSettings() Settings {
	settings := Settings{
		BgmKoeFade:    true,
		BgmKoeFadeVol: 255,
		UseKoe:        make(map[int32]bool),
	}
	for i := range settings.Enabled {
		settings.Enabled[i] = true
		settings.Volume[i] = 255
	}
	return settings
}

// Track is one #DSTRACK entry: a named music track and its frame range.
type Track struct {
	File       string
	From       int32
	To         int32
	LoopedFrom int32
}

// StartAt is where a BGM track starts (DEBUG_MPLAY_*).
type StartAt struct {
	MS      uint64
	Frame   uint32
	ByFrame bool
}

// StartAtMS seeks to a millisecond offset.
func StartAtMS(ms uint64) StartAt { return StartAt{MS: ms} }

// StartAtFrame seeks to a sample-frame offset.
func StartAtFrame(frame uint32) StartAt { return StartAt{Frame: frame, ByFrame: true} }

// Clip is what the host knows about a decoded sound: enough for the state
// machine to time it. The Go side never decodes or mixes samples.
type Clip struct {
	Path   string
	Frames uint32 // sample frames
	Rate   uint32 // frames per second
}

// DurationMS is the playback length in milliseconds (Rust Pcm::duration_ms).
func (c Clip) DurationMS() uint64 { return durationMS(c.Frames, c.Rate) }

// WavChannels is the number of PCM channels (#WAV_CHANNELS in the engine).
const WavChannels = 16

// A volume moving towards a target.
type ramp struct {
	from     int32
	to       int32
	start    uint64
	duration uint64
}

func fixedRamp(value int32) ramp { return ramp{from: value, to: value} }

func (r ramp) value(now uint64) int32 {
	if r.duration == 0 || now >= r.start+r.duration {
		return r.to
	}
	t := float64(now-r.start) / float64(r.duration)
	return int32(math.Round(float64(r.from) + float64(r.to-r.from)*t))
}

func (r *ramp) retarget(now uint64, to int32, duration uint64) {
	*r = ramp{from: r.value(now), to: clamp255(to), start: now, duration: duration}
}

// voice is one started sound: the Rust Voice without the audio handle.
type voice struct {
	serial    uint32
	group     uint32
	channel   uint32
	path      string
	names     []string
	frames    uint32
	startMS   uint32
	rate      uint32
	volume    float64
	started   uint64
	duration  uint64
	looped    bool
	endsAt    uint64
	hasEndsAt bool
	pausedAt  uint64
	paused    bool
}

// setLooped switches looping while playing; a sound that stops looping ends
// at the end of its current pass.
func (v *voice) setLooped(looped bool, now uint64) {
	if v.looped == looped {
		return
	}
	if !looped && v.duration > 0 {
		played := satSub(now, v.started)
		v.started = now - played%v.duration
	}
	v.looped = looped
}

func (v *voice) playing(now uint64) bool {
	if v.paused {
		return true
	}
	if v.hasEndsAt && now >= v.endsAt {
		return false
	}
	return v.looped || now < v.started+v.duration
}

type wavName struct {
	name   string
	looped bool
}

type seEntry struct {
	file    string
	channel int32
}

type queuedBgm struct {
	name   string
	clip   Clip
	looped bool
	fadeIn uint64
	at     uint64
	from   *StartAt
}

// Sound mirrors the Rust Sound state machine. Decoding, sample mixing and
// the device are replaced by the Event queue (TakeEvents).
type Sound struct {
	Settings Settings

	tracks        map[string]Track
	seTable       map[int32]seEntry
	KoeCharacters map[int32]int32

	bgm       *voice
	bgmName   string
	bgmClip   Clip
	bgmLooped bool
	queuedBgm *queuedBgm

	wav      [WavChannels]*voice
	wavNames [WavChannels]wavName
	wavClips [WavChannels]Clip

	koe   *voice
	se    []*voice
	movie *voice

	bgmVolume ramp
	wavVolume [WavChannels]ramp
	koeVolume ramp
	seVolume  ramp

	// Last emitted effective volumes, so Update only reports real changes.
	applied [1 + WavChannels + 1]float64
	events  []Event
	serial  uint32
}

// New builds a Sound from Gameexe.ini tables (#DSTRACK, #SE.nnn, #KOEONOFF).
func New(exe *format.Gameexe) *Sound {
	if exe == nil {
		exe = &format.Gameexe{}
	}
	s := &Sound{
		Settings:      DefaultSettings(),
		tracks:        make(map[string]Track),
		seTable:       make(map[int32]seEntry),
		KoeCharacters: make(map[int32]int32),
	}
	// The original channel multipliers begin at full volume, independently
	// of the player's saved mixer settings.
	s.bgmVolume, s.koeVolume, s.seVolume = fixedRamp(255), fixedRamp(255), fixedRamp(255)
	for i := range s.wavVolume {
		s.wavVolume[i] = fixedRamp(255)
	}
	for _, entry := range exe.Filter("DSTRACK") {
		ints := entry.Ints()
		strs := entry.Strs()
		if len(strs) == 0 {
			continue
		}
		name := strs[0]
		if len(strs) > 1 {
			name = strs[1]
		}
		track := Track{File: strs[0]}
		if len(ints) > 0 {
			track.From = ints[0]
		}
		if len(ints) > 1 {
			track.To = ints[1]
		}
		if len(ints) > 2 {
			track.LoopedFrom = ints[2]
		}
		s.tracks[strings.ToLower(name)] = track
	}
	for _, entry := range exe.Filter("SE.") {
		number, ok := entry.KeyNumber(1)
		if !ok {
			continue
		}
		file := ""
		if strs := entry.Strs(); len(strs) > 0 {
			file = strs[0]
		}
		channel := int32(-1)
		if ints := entry.Ints(); len(ints) > 0 {
			channel = ints[0]
		}
		s.seTable[number] = seEntry{file: file, channel: channel}
	}
	for _, entry := range exe.Filter("KOEONOFF.") {
		parts := entry.KeyParts()
		if len(parts) < 3 {
			continue
		}
		usekoe, err := strconv.ParseInt(parts[1], 10, 32)
		if err != nil {
			continue
		}
		for _, id := range strings.Split(strings.Trim(parts[2], "()"), ",") {
			value, err := strconv.ParseInt(strings.TrimSpace(id), 10, 32)
			if err == nil {
				s.KoeCharacters[int32(value)] = int32(usekoe)
			}
		}
	}
	return s
}

// ---- event helpers ---------------------------------------------------------

func startKind(group uint32) uint32 {
	switch group {
	case GroupBGM:
		return EventBgmStart
	case GroupKOE:
		return EventKoeStart
	case GroupMovie:
		return EventMovieStart
	default:
		return EventWavStart
	}
}

func stopKind(group uint32) uint32 {
	switch group {
	case GroupBGM:
		return EventBgmStop
	case GroupKOE:
		return EventKoeStop
	case GroupMovie:
		return EventMovieStop
	default:
		return EventWavStop
	}
}

// TakeEvents returns the pending events and empties the queue.
func (s *Sound) TakeEvents() []Event {
	events := s.events
	s.events = nil
	return events
}

// DrainEvents discards the pending events.
func (s *Sound) DrainEvents() { s.events = nil }

func (s *Sound) emit(event Event) { s.events = append(s.events, event) }

func (s *Sound) nextSerial() uint32 {
	s.serial++
	if s.serial == 0 {
		s.serial = 1
	}
	return s.serial
}

// startVoice records a started sound and publishes its start event.
func (s *Sound) startVoice(path string, rate, frames, startMS uint32, looped bool, volume float64, now uint64, group, channel uint32, names []string) *voice {
	v := &voice{
		serial:   s.nextSerial(),
		group:    group,
		channel:  channel,
		path:     path,
		names:    append([]string(nil), names...),
		frames:   frames,
		startMS:  startMS,
		rate:     rate,
		volume:   volume,
		started:  now,
		duration: durationMS(frames, rate),
		looped:   looped,
	}
	// Compressed formats without probed duration report their actual end
	// through the host. A bounded fallback prevents abandoned waits.
	if v.duration == 0 {
		v.duration = 60_000
	}
	s.emit(Event{
		Kind:    startKind(group),
		Path:    path,
		Volume:  volume,
		Loop:    looped,
		Channel: channel,
		Group:   group,
		Names:   v.names,
		Frames:  frames,
		StartMS: startMS,
		Serial:  v.serial,
	})
	// A fresh voice already has this volume; do not repeat it from Update.
	switch group {
	case GroupBGM:
		s.applied[0] = volume
	case GroupKOE:
		s.applied[1+WavChannels] = volume
	case GroupWAV:
		if channel < WavChannels {
			s.applied[1+channel] = volume
		}
	}
	return v
}

func (s *Sound) stopVoice(v *voice) {
	if v == nil {
		return
	}
	s.emit(Event{
		Kind:    stopKind(v.group),
		Path:    v.path,
		Volume:  v.volume,
		Loop:    v.looped,
		Channel: v.channel,
		Group:   v.group,
		Names:   v.names,
		Frames:  v.frames,
		StartMS: v.startMS,
		Paused:  v.paused,
		Serial:  v.serial,
	})
}

// updateVoice publishes a property change for a voice. fade is carried in
// StartMS for the host (Kind 9 only).
func (s *Sound) updateVoice(v *voice, volume float64, fade uint64) {
	if v == nil {
		return
	}
	v.volume = volume
	if fade > math.MaxUint32 {
		fade = math.MaxUint32
	}
	s.emit(Event{
		Kind:    EventVolume,
		Path:    v.path,
		Volume:  volume,
		Loop:    v.looped,
		Channel: v.channel,
		Group:   v.group,
		Names:   v.names,
		Frames:  v.frames,
		StartMS: uint32(fade),
		Paused:  v.paused,
		Serial:  v.serial,
	})
}

// fadeOutVoice stops immediately for fade 0, otherwise marks the voice as
// ending and asks the host to fade it out.
func (s *Sound) fadeOutVoice(slot **voice, now, fade uint64) {
	v := *slot
	if v == nil {
		return
	}
	if fade == 0 {
		s.stopVoice(v)
		*slot = nil
		return
	}
	v.endsAt = now + fade
	v.hasEndsAt = true
	s.updateVoice(v, 0, fade)
	s.events[len(s.events)-1].Kind = EventFadeOut
}

// volumeOf is the Rust volume_of: settings volume times script volume, with
// music ducked under voices.
func (s *Sound) volumeOf(index int, now uint64, script int32) float64 {
	if !s.Settings.Enabled[index] {
		return 0
	}
	volume := float64(clamp255(s.Settings.Volume[index])) / 255
	volume *= float64(clamp255(script)) / 255
	if index == ChannelBGM && s.Settings.BgmKoeFade && s.KoePlaying(now) {
		volume *= float64(clamp255(s.Settings.BgmKoeFadeVol)) / 255
	}
	return volume
}

// ---- BGM -------------------------------------------------------------------

func (s *Sound) BgmFile(name string) string {
	if track, ok := s.tracks[strings.ToLower(name)]; ok && track.File != "" {
		return track.File
	}
	return name
}

func (s *Sound) SeFile(number int32) (string, bool) {
	entry, ok := s.seTable[number]
	return entry.file, ok && entry.file != ""
}

// BgmPlay is bgmPlay / bgmLoop. clip describes the decoded file.
func (s *Sound) BgmPlay(now uint64, name string, looped bool, fadeIn, fadeOut uint64, clip Clip) {
	s.BgmPlayFrom(now, name, looped, fadeIn, fadeOut, nil, clip)
}

// BgmPlayFrom is BgmPlay starting at an offset (DEBUG_MPLAY_*).
func (s *Sound) BgmPlayFrom(now uint64, name string, looped bool, fadeIn, fadeOut uint64, from *StartAt, clip Clip) {
	if fadeOut > 0 && s.BgmPlaying(now) {
		s.fadeOutVoice(&s.bgm, now, fadeOut)
		var fromCopy *StartAt
		if from != nil {
			value := *from
			fromCopy = &value
		}
		s.queuedBgm = &queuedBgm{
			name:   name,
			clip:   clip,
			looped: looped,
			fadeIn: fadeIn,
			at:     now + fadeOut,
			from:   fromCopy,
		}
		return
	}
	if s.bgm != nil {
		s.stopVoice(s.bgm)
		s.bgm = nil
	}
	s.queuedBgm = nil
	s.bgmName = name
	s.bgmClip = clip
	s.bgmLooped = looped

	if clip.Path == "" {
		return
	}
	start, frames, loop := uint32(0), clip.Frames, uint32(0)
	names := []string{name}
	if track, ok := s.tracks[strings.ToLower(name)]; ok {
		names = append(names, track.File)
		start = min(clip.Frames, uint32(max(track.From, 0)))
		frames = trimFrames(clip.Frames, track.From, track.To)
		loop = max(start, uint32(max(track.LoopedFrom, 0)))
	}
	offset := uint64(0)
	if from != nil {
		if from.ByFrame {
			offset = uint64(from.Frame)
		} else {
			offset = uint64(from.MS) * uint64(clip.Rate) / 1000
		}
	}
	skipped := uint32(min(offset, uint64(frames)))
	frames -= skipped
	toMS := func(frame uint32) uint32 { return uint32(durationMS(frame, clip.Rate)) }
	startMS := toMS(start + skipped)

	volume := s.volumeOf(ChannelBGM, now, s.bgmVolume.value(now))
	s.bgm = s.startVoice(clip.Path, clip.Rate, frames, startMS, looped, volume, now, GroupBGM, 0, names)
	event := &s.events[len(s.events)-1]
	event.FadeInMS = uint32(min(fadeIn, math.MaxUint32))
	if clip.Rate > 0 && frames > 0 {
		event.LoopStartMS = toMS(max(loop, start+skipped))
		event.LoopEndMS = toMS(start + skipped + frames)
	}
}

// SetBgmLoop is MCHANGELOOP / MCHANGEONESHOT.
func (s *Sound) SetBgmLoop(looped bool, now uint64) bool {
	s.bgmLooped = looped
	if s.bgm == nil {
		return false
	}
	changed := s.bgm.looped != looped
	s.bgm.setLooped(looped, now)
	if changed {
		s.emitLoopMode(s.bgm)
	}
	return true
}

// A loop toggle keeps the playhead. Rust uses the whole trimmed clip,
// including its intro, when switching back to looping.
func (s *Sound) emitLoopMode(v *voice) {
	event := Event{
		Kind: EventLoopMode, Channel: v.channel, Group: v.group,
		Loop: v.looped, Serial: v.serial,
	}
	if v.group == GroupBGM && v.looped && v.frames > 0 {
		event.LoopStartMS = v.startMS
		event.LoopEndMS = v.startMS + uint32(durationMS(v.frames, v.rate))
	}
	s.emit(event)
}

// BgmLoop reports the loop flag of the current BGM.
func (s *Sound) BgmLoop() bool { return s.bgmLooped }

func (s *Sound) BgmStop() {
	s.stopVoice(s.bgm)
	s.bgm = nil
	s.queuedBgm = nil
	s.bgmName = ""
	s.bgmClip = Clip{}
}

func (s *Sound) BgmFadeOut(now, fade uint64) {
	s.queuedBgm = nil
	s.fadeOutVoice(&s.bgm, now, fade)
}

func (s *Sound) BgmPlaying(now uint64) bool {
	return s.bgm != nil && s.bgm.playing(now)
}

// BgmStatus is bgmStatus: 0 stopped, 1 playing, 2 fading out.
func (s *Sound) BgmStatus(now uint64) int32 {
	switch {
	case s.bgm != nil && s.bgm.playing(now) && s.bgm.hasEndsAt:
		return 2
	case s.bgm != nil && s.bgm.playing(now):
		return 1
	default:
		return 0
	}
}

func (s *Sound) BgmPause(now uint64) {
	v := s.bgm
	if v == nil || v.paused {
		return
	}
	v.paused = true
	v.pausedAt = now
	s.updateVoice(v, v.volume, 0)
	s.events[len(s.events)-1].Kind = EventPause
}

func (s *Sound) BgmResume(now uint64) {
	v := s.bgm
	if v == nil || !v.paused {
		return
	}
	v.started += satSub(now, v.pausedAt)
	v.paused = false
	v.pausedAt = 0
	s.updateVoice(v, v.volume, 0)
	s.events[len(s.events)-1].Kind = EventResume
}

func (s *Sound) BgmRewind(now uint64) bool {
	if s.bgmName == "" {
		return false
	}
	s.BgmPlay(now, s.bgmName, s.bgmLooped, 0, 0, s.bgmClip)
	return true
}

func (s *Sound) SetBgmVolume(now uint64, volume int32, fade uint64) {
	s.bgmVolume.retarget(now, volume, fade)
}

func (s *Sound) BgmVolume(now uint64) int32 { return s.bgmVolume.value(now) }

// ---- PCM channels ----------------------------------------------------------

// WavPlay is the wavPlay family. channel < 0 picks a free channel.
// It returns the channel and whether a sound was started.
func (s *Sound) WavPlay(now uint64, name string, channel int, looped bool, fadeIn uint64, clip Clip) (int, bool) {
	if name == "" || clip.Path == "" {
		return -1, false
	}
	index := channel
	if index < 0 {
		index = 0
		for c := 0; c < WavChannels; c++ {
			if s.wav[c] == nil || !s.wav[c].playing(now) {
				index = c
				break
			}
		}
	} else if index >= WavChannels {
		index = WavChannels - 1
	}
	if s.wav[index] != nil {
		s.stopVoice(s.wav[index])
		s.wav[index] = nil
	}
	volume := s.volumeOf(ChannelPCM, now, s.wavVolume[index].value(now))
	s.wav[index] = s.startVoice(clip.Path, clip.Rate, clip.Frames, 0, looped, volume, now, GroupWAV, uint32(index), []string{name})
	s.events[len(s.events)-1].FadeInMS = uint32(min(fadeIn, math.MaxUint32))
	s.wavNames[index] = wavName{name: name, looped: looped}
	s.wavClips[index] = clip
	return index, true
}

// SetWavLoop is PCMCHANGELOOP / PCMCHANGEONESHOT.
func (s *Sound) SetWavLoop(channel int, looped bool, now uint64) bool {
	if channel < 0 || channel >= WavChannels {
		return false
	}
	s.wavNames[channel].looped = looped
	v := s.wav[channel]
	if v == nil {
		return false
	}
	changed := v.looped != looped
	v.setLooped(looped, now)
	if changed {
		s.emitLoopMode(v)
	}
	return true
}

// WavRewind replays the channel's last sound from the start (wavRewind).
func (s *Sound) WavRewind(now uint64, channel int) bool {
	if channel < 0 || channel >= WavChannels {
		return false
	}
	entry := s.wavNames[channel]
	if entry.name == "" || !s.WavPlaying(channel, now) {
		return false
	}
	s.WavPlay(now, entry.name, channel, entry.looped, 0, s.wavClips[channel])
	return true
}

func (s *Sound) WavStop(channel int, fade uint64, now uint64) {
	if channel < 0 || channel >= WavChannels {
		return
	}
	s.fadeOutVoice(&s.wav[channel], now, fade)
}

func (s *Sound) WavStopAll(fade uint64, now uint64) {
	for c := 0; c < WavChannels; c++ {
		s.fadeOutVoice(&s.wav[c], now, fade)
	}
}

func (s *Sound) WavPlaying(channel int, now uint64) bool {
	if channel < 0 || channel >= WavChannels {
		return false
	}
	return s.wav[channel] != nil && s.wav[channel].playing(now)
}

func (s *Sound) SetWavVolume(channel int, now uint64, volume int32, fade uint64) {
	if channel < 0 || channel >= WavChannels {
		return
	}
	s.wavVolume[channel].retarget(now, volume, fade)
}

func (s *Sound) WavVolume(channel int, now uint64) int32 {
	if channel < 0 || channel >= WavChannels {
		return 0
	}
	return s.wavVolume[channel].value(now)
}

func (s *Sound) SetSeVolume(now uint64, volume int32, fade uint64) {
	s.seVolume.retarget(now, volume, fade)
}

func (s *Sound) SeVolume(now uint64) int32 { return s.seVolume.value(now) }

// ---- interface sounds ------------------------------------------------------

func (s *Sound) HasSe(number int32) bool {
	entry, ok := s.seTable[number]
	return ok && entry.file != ""
}

// SePlay is sePlay(n) / interface sounds: #SE.nnn.
func (s *Sound) SePlay(now uint64, number int32, clip Clip) bool {
	entry, ok := s.seTable[number]
	if !ok || entry.file == "" {
		return false
	}
	s.pruneSe(now)
	path := clip.Path
	if path == "" {
		path = entry.file
	}
	volume := s.volumeOf(ChannelSE, now, s.seVolume.value(now))
	v := s.startVoice(path, clip.Rate, clip.Frames, 0, false, volume, now, GroupSE, ChannelNone, []string{entry.file})
	s.se = append(s.se, v)
	return true
}

func (s *Sound) pruneSe(now uint64) {
	kept := s.se[:0]
	for _, v := range s.se {
		if v.playing(now) {
			kept = append(kept, v)
		}
	}
	s.se = kept
}

// ---- voices ----------------------------------------------------------------

// CharacterEnabled reports whether a voice of character should play
// (#KOEONOFF / UseKoe).
func (s *Sound) CharacterEnabled(character int32) bool {
	usekoe, ok := s.KoeCharacters[character]
	if !ok {
		return true
	}
	enabled, ok := s.Settings.UseKoe[usekoe]
	if !ok {
		return true
	}
	return enabled
}

// KoePlay starts a resolved archive entry or loose voice file.
func (s *Sound) KoePlay(now uint64, id int32, clip Clip) bool {
	if s.koe != nil {
		s.stopVoice(s.koe)
		s.koe = nil
	}
	if s.Settings.KoeMode == 2 || !s.Settings.Enabled[ChannelKOE] {
		return false
	}
	if clip.Path == "" {
		return false
	}
	volume := s.volumeOf(ChannelKOE, now, s.koeVolume.value(now))
	s.koe = s.startVoice(clip.Path, clip.Rate, clip.Frames, 0, false, volume, now, GroupKOE, 0, []string{strconv.FormatInt(int64(id), 10)})
	return true
}

func (s *Sound) KoeStop() {
	s.stopVoice(s.koe)
	s.koe = nil
}

func (s *Sound) KoePlaying(now uint64) bool {
	return s.koe != nil && s.koe.playing(now)
}

func (s *Sound) SetKoeVolume(now uint64, volume int32, fade uint64) {
	s.koeVolume.retarget(now, volume, fade)
}

func (s *Sound) KoeVolume(now uint64) int32 { return s.koeVolume.value(now) }

// ---- movies ----------------------------------------------------------------

// MovieGain reads the same mixer gain as the reference's movie sound track.
func (s *Sound) MovieGain(now uint64) float64 {
	return s.volumeOf(ChannelBGM, now, 255)
}

// MoviePlay starts a movie's sound track (at the music volume).
func (s *Sound) MoviePlay(now uint64, clip Clip) {
	if s.movie != nil {
		s.stopVoice(s.movie)
		s.movie = nil
	}
	volume := s.volumeOf(ChannelBGM, now, 255)
	s.movie = s.startVoice(clip.Path, clip.Rate, clip.Frames, 0, false, volume, now, GroupMovie, 0, []string{clip.Path})
}

func (s *Sound) MovieStop() {
	s.stopVoice(s.movie)
	s.movie = nil
}

// ---- housekeeping ----------------------------------------------------------

// Update is called once per frame: starts queued music, retires finished
// voices and publishes volume changes.
func (s *Sound) Update(now uint64) {
	if s.queuedBgm != nil && now >= s.queuedBgm.at {
		queued := s.queuedBgm
		s.queuedBgm = nil
		s.BgmPlayFrom(now, queued.name, queued.looped, queued.fadeIn, 0, queued.from, queued.clip)
	}
	if s.bgm != nil && !s.bgm.playing(now) {
		s.stopVoice(s.bgm)
		s.bgm = nil
	}
	for c := 0; c < WavChannels; c++ {
		if s.wav[c] != nil && !s.wav[c].playing(now) {
			// Let a natural end finish at the device. The VM clock includes
			// decoder startup time, so stopping here can truncate the cue.
			if s.wav[c].hasEndsAt {
				s.stopVoice(s.wav[c])
			}
			s.wav[c] = nil
		}
	}
	if s.koe != nil && !s.koe.playing(now) {
		s.koe = nil
	}
	s.pruneSe(now)
	s.applyVolumes(now)
}

func (s *Sound) applyVolumes(now uint64) {
	var wanted [1 + WavChannels + 1]float64
	wanted[0] = s.volumeOf(ChannelBGM, now, s.bgmVolume.value(now))
	for c := 0; c < WavChannels; c++ {
		wanted[1+c] = s.volumeOf(ChannelPCM, now, s.wavVolume[c].value(now))
	}
	wanted[1+WavChannels] = s.volumeOf(ChannelKOE, now, s.koeVolume.value(now))

	for i, value := range wanted {
		changed := int32(math.Round(value*255)) != int32(math.Round(s.applied[i]*255))
		s.applied[i] = value
		if !changed {
			continue
		}
		switch {
		case i == 0:
			if s.bgm != nil && !s.bgm.hasEndsAt {
				s.updateVoice(s.bgm, value, 0)
			}
		case i == 1+WavChannels:
			if s.koe != nil {
				s.updateVoice(s.koe, value, 0)
			}
		default:
			c := i - 1
			if s.wav[c] != nil && !s.wav[c].hasEndsAt {
				s.updateVoice(s.wav[c], value, 0)
			}
		}
	}
}

// StopAll stops every voice immediately.
func (s *Sound) StopAll() {
	s.BgmStop()
	for c := 0; c < WavChannels; c++ {
		s.stopVoice(s.wav[c])
		s.wav[c] = nil
	}
	s.KoeStop()
	for _, v := range s.se {
		s.stopVoice(v)
	}
	s.se = nil
	s.MovieStop()
}

// CurrentBgm is the music to resume after loading a save: (name, looped, ok).
func (s *Sound) CurrentBgm(now uint64) (string, bool, bool) {
	if s.BgmPlaying(now) && s.bgmName != "" {
		return s.bgmName, s.bgmLooped, true
	}
	return "", false, false
}

// ---- small helpers ---------------------------------------------------------

func durationMS(frames, rate uint32) uint64 {
	if rate == 0 {
		return 0
	}
	return uint64(frames) * 1000 / uint64(rate)
}

// trimFrames applies a #DSTRACK from/to range to a decoded clip.
func trimFrames(frames uint32, from, to int32) uint32 {
	start := uint64(0)
	if from > 0 {
		start = uint64(from)
	}
	if start > uint64(frames) {
		start = uint64(frames)
	}
	end := uint64(frames)
	if to > 0 && uint64(to) < end {
		end = uint64(to)
	}
	if end < start {
		end = start
	}
	return uint32(end - start)
}

func clamp255(value int32) int32 {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return value
}

func satSub(a, b uint64) uint64 {
	if a < b {
		return 0
	}
	return a - b
}

// WavFading reports a fade-out that will stop the current voice.
func (s *Sound) WavFading(channel int, now uint64) bool {
	if channel < 0 || channel >= len(s.wav) {
		return false
	}
	voice := s.wav[channel]
	return voice != nil && voice.hasEndsAt && voice.playing(now)
}

func (s *Sound) Complete(path string, serial uint32) {
	match := func(v *voice) bool {
		return v != nil && !v.looped && v.path == path && (serial == 0 || serial == v.serial)
	}
	if match(s.bgm) {
		s.bgm = nil
	}
	if match(s.koe) {
		s.koe = nil
	}
	for i, voice := range s.wav {
		if match(voice) {
			s.wav[i] = nil
		}
	}
	for i := len(s.se)-1; i >= 0; i-- {
		if match(s.se[i]) {
			s.se = append(s.se[:i], s.se[i+1:]...)
		}
	}
}
