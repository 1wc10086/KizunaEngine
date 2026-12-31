package session

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/core"
	"kizuna/enginego/core/wady"
)

const (
	audioBGM     = 0
	audioSE      = 1
	audioVoice   = 2
	audioStopBGM = 3
	audioStopCV  = 4
	audioStopSE  = 5
	audioGain    = 7
	audioFade    = 8
	audioStopAll = 9
)

const (
	channelBGM = iota
	channelVoice
	channelSE
	channelLoopSE
	channelRadar
)

type cue struct {
	file   string
	length time.Duration
}

type cueKey struct {
	kind resource.Kind
	name string
}

type mixer struct {
	assets    *resource.Set
	dir       string
	files     map[cueKey]cue
	pending   []core.AudioEvent
	playing   [5]string
	lastVoice string
	voiceEnd  time.Duration
	fadeEnd   time.Duration
	volume    [5]byte // master, music, voice, SE, loop SE
	enabled   [5]bool
}

func newMixer(assets *resource.Set, dir string) mixer {
	return mixer{assets: assets, dir: dir, files: make(map[cueKey]cue)}
}

func audioID(kind resource.Kind, logical string) string {
	name := strings.ToUpper(strings.TrimSpace(logical))
	if kind == resource.Music && len(name) == 2 && name[0] >= '0' && name[0] <= '9' && name[1] >= '0' && name[1] <= '9' {
		return "M" + name
	}
	return name
}

func (m *mixer) materialize(kind resource.Kind, logical string) (cue, error) {
	name := audioID(kind, logical)
	key := cueKey{kind, name}
	if tr, ok := m.files[key]; ok {
		return tr, nil
	}
	size, ok := m.assets.Stat(kind, name)
	if !ok {
		return cue{}, fmt.Errorf("dxlib: audio %q not found in %v", name, kind)
	}
	if size <= 0 || size > 96<<20 {
		return cue{}, fmt.Errorf("dxlib: invalid audio size for %q: %d", name, size)
	}
	r, err := m.assets.Stream(kind, name)
	if err != nil {
		return cue{}, err
	}
	defer r.Close()
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return cue{}, err
	}
	extension := ".ogg"
	if string(header[:]) == "WADY" {
		extension = ".wav"
	} else if string(header[:]) != "OggS" {
		return cue{}, fmt.Errorf("dxlib: unknown sound signature for %q", logical)
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return cue{}, err
	}
	// The source is an immutable bank member. The cache is private to the
	// session, so switching to a patched bank can never play an old cue.
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", kind, name)))
	path := filepath.Join(m.dir, fmt.Sprintf("%x%s", digest[:12], extension))
	if extension == ".wav" {
		data, err := m.assets.Read(kind, name)
		if err != nil {
			return cue{}, err
		}
		wav, err := wady.Decode(data)
		if err != nil {
			return cue{}, fmt.Errorf("dxlib: WADY %q: %w", name, err)
		}
		if err := core.AtomicWrite(path, wav); err != nil {
			return cue{}, err
		}
		bytesPerSecond := binary.LittleEndian.Uint32(wav[28:32])
		tr := cue{file: path, length: time.Duration(len(wav)-44) * time.Second / time.Duration(bytesPerSecond)}
		m.files[key] = tr
		return tr, nil
	}
	if err := copyBankMember(path, header[:], r, size-int64(len(header))); err != nil {
		return cue{}, err
	}
	tr := cue{file: path, length: vorbisDuration(path)}
	m.files[key] = tr
	return tr, nil
}

func copyBankMember(path string, prefix []byte, r io.Reader, size int64) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".cue-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(prefix); err == nil {
		_, err = io.CopyN(f, r, size)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Get voice duration from the final Ogg page rather than a platform callback:
// muted audio and foreground pauses must not make autoplay hang.
func vorbisDuration(path string) time.Duration {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var head [128]byte
	n, _ := f.ReadAt(head[:], 0)
	at := strings.Index(string(head[:n]), "\x01vorbis")
	if at < 0 || at+16 > n {
		return 0
	}
	rate := binary.LittleEndian.Uint32(head[at+12:])
	info, err := f.Stat()
	if err != nil || rate == 0 {
		return 0
	}
	buf := make([]byte, min(info.Size(), 1<<16))
	n, _ = f.ReadAt(buf, info.Size()-int64(len(buf)))
	for i := n - 27; i >= 0; i-- {
		if string(buf[i:i+4]) == "OggS" && buf[i+4] == 0 && buf[i+5]&4 != 0 {
			samples := binary.LittleEndian.Uint64(buf[i+6:])
			if samples <= uint64(rate)*24*60*60 {
				return time.Duration(samples) * time.Second / time.Duration(rate)
			}
			break
		}
	}
	return 0
}

// DxLib applies a 32-step gain curve after multiplying the two 8-bit
// settings. Using a linear product directly makes middle settings too loud.
var nativeGain = [...]byte{
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 14, 16, 18, 20,
	23, 26, 30, 35, 40, 45, 50, 60, 70, 80, 90, 100, 120, 150, 200, 255,
}

func (m *mixer) gain(channel int) float64 {
	group := min(channel+1, len(m.volume)-1)
	if !m.enabled[0] || !m.enabled[group] {
		return 0
	}
	step := int(m.volume[0]) * int(m.volume[group]) >> 11
	return float64(nativeGain[step]) / 255
}

func (m *mixer) play(kind resource.Kind, name string, channel int, loop bool, now time.Duration) error {
	name = audioID(kind, name)
	if name == "" || name == "OFF" || name == "-" || name == "SE_000" && channel == channelSE {
		m.stop(channel)
		return nil
	}
	if loop && m.playing[channel] == name && (channel != channelBGM || m.fadeEnd == 0) {
		return nil
	}
	tr, err := m.materialize(kind, name)
	if err != nil {
		return err
	}
	event := uint32(audioSE)
	switch channel {
	case channelBGM:
		event = audioBGM
		if m.fadeEnd != 0 {
			m.stop(channelBGM)
		}
	case channelVoice:
		event = audioVoice
		m.lastVoice = name
		m.voiceEnd = now + tr.length
	}
	m.playing[channel] = name
	m.pending = append(m.pending, core.AudioEvent{Kind: event, Path: tr.file, Channel: uint32(channel), Volume: m.gain(channel), Loop: loop})
	return nil
}

func (m *mixer) stop(channel int) {
	if m.playing[channel] == "" {
		return
	}
	event := uint32(audioStopSE)
	switch channel {
	case channelBGM:
		event = audioStopBGM
		m.fadeEnd = 0
	case channelVoice:
		event = audioStopCV
		m.voiceEnd = 0
	}
	m.pending = append(m.pending, core.AudioEvent{Kind: event, Channel: uint32(channel)})
	m.playing[channel] = ""
}

func (m *mixer) stopAll() {
	for channel := range m.playing {
		m.stop(channel)
	}
	m.lastVoice = ""
}

func (m *mixer) fadeMusic(rate int, now time.Duration) {
	if m.playing[channelBGM] == "" {
		return
	}
	if rate <= 0 {
		m.stop(channelBGM)
		return
	}
	// The Windows mixer subtracts the operand from 3000 each update.
	frames := 3000/rate + 1
	m.fadeEnd = now + time.Duration(frames)*time.Second/60
	m.pending = append(m.pending, core.AudioEvent{Kind: audioFade, Channel: channelBGM, Frames: uint32(frames)})
}

func (m *mixer) update(now time.Duration) {
	if m.fadeEnd != 0 && now >= m.fadeEnd {
		m.stop(channelBGM)
	}
}

func (m *mixer) setVolume(group int, value byte, enabled bool) {
	m.volume[group], m.enabled[group] = value, enabled
	for channel, name := range m.playing {
		if name != "" && (group == 0 || group == min(channel+1, len(m.volume)-1)) {
			m.pending = append(m.pending, core.AudioEvent{Kind: audioGain, Channel: uint32(channel), Volume: m.gain(channel)})
		}
	}
}
