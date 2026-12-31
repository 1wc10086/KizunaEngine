package session

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/core"
)

const (
	audioMusic = iota
	audioEffect
	audioVoice
	audioStopMusic
	audioStopVoice
	audioStopEffect
	_
	audioGain
	audioFade
	audioStopAll
)

const (
	channelMusic  = 0
	channelVoice  = 1
	channelEffect = 2
	noAudioGroup  = ^uint32(0)
)

type trackKey struct {
	group resource.Group
	name  string
}

type trackFile struct {
	path     string
	duration time.Duration
}

var (
	errNoTrack        = errors.New("marble: no audio cue")
	errAudioContainer = errors.New("marble: unknown audio container")
)

func (s *Session) materialize(group resource.Group, name string) (trackFile, error) {
	name = strings.ToUpper(strings.TrimSpace(name))
	// A script's resource reference is not a filesystem path. Reject separators
	// before deriving either the private cache filename or loose resource key.
	if name == "" || len(name) > 64 || strings.ContainsAny(name, "/\\:\x00") || strings.Contains(name, "..") {
		return trackFile{}, fmt.Errorf("invalid audio name %q", name)
	}
	key := trackKey{group, name}
	if hit, ok := s.trackCache[key]; ok {
		return hit, nil
	}
	if _, ok := s.packs.Stat(group, name); !ok {
		return trackFile{}, fmt.Errorf("%w: %s", errNoTrack, name)
	}
	r, err := s.packs.Section(group, name)
	if err != nil {
		return trackFile{}, err
	}
	var prefix [64]byte
	n, err := r.ReadAt(prefix[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return trackFile{}, err
	}
	var ext string
	var durationFromFile func(string) time.Duration
	wady := false
	// Several banks omit their filename extension or shorten it to a single
	// byte. Actual container signatures, not the MBL group, select the decoder.
	switch {
	case n >= 4 && string(prefix[:4]) == "OggS":
		ext, durationFromFile = ".ogg", oggDuration
	case n >= 12 && string(prefix[:4]) == "RIFF" && string(prefix[8:12]) == "WAVE":
		ext, durationFromFile = ".wav", wavDuration
	case n >= 48 && string(prefix[:4]) == "WADY":
		ext, durationFromFile, wady = ".wav", wavDuration, true
	default:
		return trackFile{}, fmt.Errorf("%w: %s", errAudioContainer, name)
	}
	folder := filepath.Join(s.cache, "marble-audio")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return trackFile{}, err
	}
	// Hash a bounded prefix and tail, so same-size replacement packs don't keep
	// using the previous cue. Do not read an entire voice file just to name it.
	var tail [64]byte
	off := max(0, r.Size()-int64(len(tail)))
	m, err := r.ReadAt(tail[:], off)
	if err != nil && !errors.Is(err, io.EOF) {
		return trackFile{}, err
	}
	digest := sha256.New()
	_, _ = digest.Write(prefix[:n])
	_, _ = digest.Write(tail[:m])
	path := filepath.Join(folder, fmt.Sprintf("%d-%s-%d-%x%s", group, name, r.Size(), digest.Sum(nil)[:8], ext))
	if !core.FileExists(path) {
		if wady {
			if r.Size() > 96<<20 {
				return trackFile{}, fmt.Errorf("marble: WADY cue %s is too large", name)
			}
			raw, err := io.ReadAll(r)
			if err != nil {
				return trackFile{}, err
			}
			wav, err := resource.DecodeWADY(raw)
			if err != nil {
				return trackFile{}, err
			}
			if err := core.AtomicWrite(path, wav); err != nil {
				return trackFile{}, err
			}
		} else if err := s.copyTrack(path, group, name); err != nil {
			return trackFile{}, err
		}
	}
	tr := trackFile{path: path, duration: durationFromFile(path)}
	s.trackCache[key] = tr
	return tr, nil
}

func (s *Session) copyTrack(path string, group resource.Group, name string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".track-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	copyErr := s.packs.Copy(group, name, f)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func wavDuration(path string) time.Duration {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var header [12]byte
	if _, err := io.ReadFull(f, header[:]); err != nil || string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
		return 0
	}
	remaining := int64(binary.LittleEndian.Uint32(header[4:8])) - 4
	var chunk [8]byte
	var bps, dataSize uint32
	for remaining >= int64(len(chunk)) && (bps == 0 || dataSize == 0) {
		if _, err := io.ReadFull(f, chunk[:]); err != nil {
			return 0
		}
		sz := binary.LittleEndian.Uint32(chunk[4:])
		skip := int64(sz) + int64(sz&1)
		remaining -= int64(len(chunk))
		if skip > remaining {
			return 0
		}
		remaining -= skip
		switch string(chunk[:4]) {
		case "fmt ":
			var fmtHeader [16]byte
			if sz < 16 {
				return 0
			}
			if _, err := io.ReadFull(f, fmtHeader[:]); err != nil {
				return 0
			}
			bps = binary.LittleEndian.Uint32(fmtHeader[8:12])
			skip -= 16
		case "data":
			dataSize = sz
		}
		if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
			return 0
		}
	}
	if bps == 0 {
		return 0
	}
	return time.Duration(dataSize) * time.Second / time.Duration(bps)
}

// Ogg/Vorbis stores the end sample in the last page's granule. Read page
// headers, not audio, to keep the original wait-for-voice behavior independent
// of device callback availability (including silent playback and CI).
func oggDuration(path string) time.Duration {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0
	}
	var h [27]byte
	var table [255]byte
	var start [16]byte
	var rate uint32
	var samples uint64
	for at := int64(0); at+27 <= info.Size(); {
		if _, err := f.ReadAt(h[:], at); err != nil || string(h[:4]) != "OggS" {
			break
		}
		n := int(h[26])
		if _, err := f.ReadAt(table[:n], at+27); err != nil {
			break
		}
		body := int64(0)
		for _, b := range table[:n] {
			body += int64(b)
		}
		at += 27 + int64(n)
		if at+body > info.Size() {
			break
		}
		if rate == 0 && body >= 16 {
			if _, err := f.ReadAt(start[:], at); err == nil && string(start[:7]) == "\x01vorbis" {
				rate = binary.LittleEndian.Uint32(start[12:16])
			}
		}
		granule := binary.LittleEndian.Uint64(h[6:14])
		if granule != ^uint64(0) {
			samples = max(samples, granule)
		}
		at += body
	}
	if rate == 0 || samples/uint64(rate) > 86400 {
		return 0
	}
	return time.Duration(samples/uint64(rate))*time.Second + time.Duration(samples%uint64(rate))*time.Second/time.Duration(rate)
}

func (s *Session) emit(ev core.AudioEvent, channel uint32) {
	ev.Channel, ev.Group = channel, noAudioGroup
	s.pending = append(s.pending, ev)
}

func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.pending
	s.pending = nil
	return out
}

func (s *Session) gain(kind int) float64 {
	opts := s.settings()
	if !opts.SoundEnabled[kind] {
		return 0
	}
	return float64(opts.Volume[0]*opts.Volume[kind+1]) / 10000
}

func (s *Session) updateGain() {
	s.emit(core.AudioEvent{Kind: audioGain, Volume: s.gain(audioMusic)}, channelMusic)
	s.emit(core.AudioEvent{Kind: audioGain, Volume: s.gain(audioVoice)}, channelVoice)
	for slot := range s.curSounds {
		s.emit(core.AudioEvent{Kind: audioGain, Volume: s.gain(audioEffect)}, slot)
	}
}

func (s *Session) music(args string) error {
	id, err := integer(fields(args)[0])
	if err != nil {
		return err
	}
	if id <= 0 {
		if id == 0 {
			s.stopMusic()
		} else if s.bgm != "" {
			// Negative values specify fade length in original 60 Hz ticks.
			n := min(-int64(id), 36000)
			s.bgmStopAt = s.clock.now + time.Duration(n)*time.Second/60
			s.emit(core.AudioEvent{Kind: audioFade, Frames: uint32(n)}, channelMusic)
		}
		return nil
	}
	return s.startMusic(fmt.Sprintf("M%02d", id))
}

func (s *Session) materializeMusic(name string) (trackFile, error) {
	return s.materialize(resource.Music, name)
}

func (s *Session) startMusic(name string) error {
	if name == s.bgm && s.bgmStopAt == 0 {
		return nil
	}
	tr, err := s.materialize(resource.Music, name)
	if err != nil {
		return err
	}
	s.bgm, s.bgmStopAt = name, 0
	s.emit(core.AudioEvent{Kind: audioMusic, Path: tr.path, Volume: s.gain(audioMusic), Loop: true}, channelMusic)
	return nil
}

func (s *Session) stopMusic() {
	if s.bgm != "" {
		s.emit(core.AudioEvent{Kind: audioStopMusic}, channelMusic)
	}
	s.bgm, s.bgmStopAt = "", 0
}

func (s *Session) playVoice(name string) error {
	s.stopVoice()
	if name == "" || name == "0" || name == "-" {
		return nil
	}
	s.lastVoice = ""
	if !s.settings().MaleVoice && strings.HasPrefix(strings.ToUpper(name), "VG") {
		return nil
	}
	tr, err := s.materialize(resource.Voice, name)
	if errors.Is(err, errNoTrack) {
		// Windows treats an unsuccessful voice-bank lookup as no voice and
		// continues the record. VAL2 has one such authored cue in its data.
		core.Logf("marble: voice %s was not present in the archive", name)
		return nil
	}
	if err != nil {
		return err
	}
	s.voice, s.lastVoice = name, name
	s.voiceUntil = s.clock.now + tr.duration
	if s.settings().SoundEnabled[audioVoice] {
		s.emit(core.AudioEvent{Kind: audioVoice, Path: tr.path, Volume: s.gain(audioVoice)}, channelVoice)
	} else {
		s.voice, s.voiceUntil = "", 0
	}
	return nil
}

func (s *Session) stopVoice() {
	if s.voice != "" {
		s.emit(core.AudioEvent{Kind: audioStopVoice}, channelVoice)
	}
	s.voice, s.voiceUntil = "", 0
}

func (s *Session) sound(args string, loop bool) error {
	f := fields(args)
	name := f[0]
	if name == "" || name == "0" {
		s.stopSounds()
		return nil
	}
	if !s.settings().SoundEnabled[audioEffect] {
		return nil
	}
	if upper := strings.ToUpper(name); len(upper) > 3 && strings.HasPrefix(upper, "SEH") && upper[3] >= '0' && upper[3] <= '4' && !s.settings().SEDetail[upper[3]-'0'] {
		return nil
	}
	channel := uint32(channelEffect)
	if len(f) > 1 {
		n, err := strconv.ParseUint(f[1], 10, 8)
		if err != nil {
			return fmt.Errorf("sound channel %q: %w", f[1], err)
		}
		channel += uint32(n)
	}
	tr, err := s.materialize(resource.Sound, name)
	if errors.Is(err, errNoTrack) || errors.Is(err, errAudioContainer) {
		// The original effect loader returns without scheduling a sample when
		// the name or WADY signature fails. One shipped cue has bytes but no
		// WADY header; it must not stop the scenario on playback.
		core.Logf("marble: cannot play sound effect %s: %v", name, err)
		return nil
	}
	if err != nil {
		return err
	}
	// Explicit stop ensures a repeated sample on an addressed channel starts
	// again, not a device-side gain update on the previous playback.
	if s.curSounds[channel] != "" {
		s.emit(core.AudioEvent{Kind: audioStopEffect}, channel)
	}
	s.emit(core.AudioEvent{Kind: audioEffect, Path: tr.path, Volume: s.gain(audioEffect), Loop: loop}, channel)
	s.curSounds[channel] = name
	return nil
}

func (s *Session) stopSounds() {
	for channel := range s.curSounds {
		s.emit(core.AudioEvent{Kind: audioStopEffect}, channel)
	}
	clear(s.curSounds)
}

func (s *Session) cutAudio() {
	s.emit(core.AudioEvent{Kind: audioStopAll}, noAudioGroup)
	s.bgm, s.voice, s.bgmStopAt, s.voiceUntil = "", "", 0, 0
	clear(s.curSounds)
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if voice && s.voice != "" && channel == channelVoice {
		key := trackKey{resource.Voice, strings.ToUpper(s.voice)}
		if tr, ok := s.trackCache[key]; ok && tr.path == file {
			s.voice, s.voiceUntil = "", 0
		}
	}
}
