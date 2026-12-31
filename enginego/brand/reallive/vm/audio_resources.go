package vm

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/audio"
	assets "kizuna/enginego/brand/siglus/format"
)

type audioResourceKey struct {
	kind format.Kind
	name string
}

// PrepareAudio maps event paths to playable files. Decoded samples live in a
// per-game directory so replay does not repeatedly decode the same cue.
func (s *Sys) PrepareAudio(directory string) {
	s.audioDirectory = directory
	s.audioClips = make(map[audioResourceKey]audio.Clip)
}

func (s *Sys) CloseAudioResources() {
	if s.temporaryAudio {
		_ = os.RemoveAll(s.audioDirectory)
	}
	s.audioClips = nil
	s.voiceClips = nil
}

func (s *Sys) SyncAudioSettings() {
	settings := &s.Settings
	s.Sound.Settings = audio.Settings{
		Volume:        [4]int32{settings.Volume[0], settings.Volume[2], settings.Volume[3], settings.Volume[1]},
		Enabled:       [4]bool{settings.Enabled[0], settings.Enabled[2], settings.Enabled[3], settings.Enabled[1]},
		BgmKoeFade:    settings.BgmKoeFade,
		BgmKoeFadeVol: settings.BgmKoeFadeVol,
		KoeMode:       settings.KoeMode,
		UseKoe:        settings.UseKoe,
	}
}

func (s *Sys) Clip(name string, kind format.Kind) audio.Clip {
	key := audioResourceKey{kind, strings.ToLower(name)}
	if result, ok := s.audioClips[key]; ok {
		return result
	}
	path, ok := s.Resources.Find(kind, name)
	if !ok {
		return audio.Clip{}
	}
	clip, err := s.playableClip(path)
	if err != nil {
		s.logAudio(err)
		return audio.Clip{}
	}
	if s.audioClips == nil {
		s.audioClips = make(map[audioResourceKey]audio.Clip)
	}
	s.audioClips[key] = clip
	return clip
}

func (s *Sys) logAudio(err error) {
	if err != nil && s.Log != nil {
		s.Log("reallive audio: %v", err)
	}
}

func (s *Sys) playableClip(path string) (audio.Clip, error) {
	file, err := os.Open(path)
	if err != nil {
		return audio.Clip{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return audio.Clip{}, err
	}
	clip := audio.Clip{Path: path}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".nwa", ".owp":
		stamp := fmt.Sprintf("%s:%d:%d", path, info.Size(), info.ModTime().UnixNano())
		if strings.EqualFold(filepath.Ext(path), ".owp") {
			return s.materializeClip(stamp, ".ogg", func() ([]byte, error) {
				return assets.OWPRead(file, info.Size(), assets.OWPDefaultXORKey)
			})
		}
		return s.materializeAudio(stamp+":stream", ".wav", func(dst *os.File) error {
			nwa, err := assets.NWAOpen(file, 0)
			if err != nil {
				return err
			}
			return nwa.WriteWAV(dst)
		})
	case ".wav":
		// The RIFF header supplies duration. Reading it from ReaderAt
		// keeps large cached BGM files off the allocation path.
		clip.Rate, clip.Frames = format.ProbeWAV(file, info.Size())
	case ".ogg":
		if metadata, ok := assets.ProbeOggVorbis(file, info.Size()); ok {
			clip.Rate = uint32(metadata.SampleRate)
			clip.Frames = uint32(min(uint64(metadata.DurationMS)*uint64(clip.Rate)/1000, uint64(^uint32(0))))
		}
	}
	return clip, nil
}

func (s *Sys) materializeClip(key, extension string, decode func() ([]byte, error)) (audio.Clip, error) {
	return s.materializeAudio(key, extension, func(dst *os.File) error {
		data, err := decode()
		if err != nil {
			return err
		}
		_, err = dst.Write(data)
		return err
	})
}

func (s *Sys) materializeAudio(key, extension string, write func(*os.File) error) (audio.Clip, error) {
	if s.audioDirectory == "" {
		dir, err := os.MkdirTemp("", "kizuna-reallive-audio-")
		if err != nil {
			return audio.Clip{}, err
		}
		s.audioDirectory, s.temporaryAudio = dir, true
	}
	hash := sha256.Sum256([]byte(key))
	path := filepath.Join(s.audioDirectory, fmt.Sprintf("%x%s", hash, extension))
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.MkdirAll(s.audioDirectory, 0o755); err != nil {
			return audio.Clip{}, err
		}
		file, err := os.CreateTemp(s.audioDirectory, ".audio-*")
		if err != nil {
			return audio.Clip{}, err
		}
		defer os.Remove(file.Name())
		writeErr := write(file)
		closeErr := file.Close()
		if writeErr != nil {
			return audio.Clip{}, writeErr
		}
		if closeErr != nil {
			return audio.Clip{}, closeErr
		}
		// The player only opens complete files, even when two sessions
		// populate the cache for the same game.
		if err := os.Rename(file.Name(), path); err != nil {
			return audio.Clip{}, err
		}
	}
	return s.playableClip(path)
}

func (s *Sys) VoiceClip(id int32) audio.Clip {
	if id < 0 {
		return audio.Clip{}
	}
	if clip, ok := s.voiceClips[id]; ok {
		return clip
	}
	clip := s.findVoiceClip(id)
	if clip.Path != "" {
		if s.voiceClips == nil {
			s.voiceClips = make(map[int32]audio.Clip)
		}
		s.voiceClips[id] = clip
	}
	return clip
}

func (s *Sys) findVoiceClip(id int32) audio.Clip {
	bank, sample := id/100000, uint32(id%100000)
	prefix := fmt.Sprintf("z%04d", bank)
	if path, ok := s.Resources.Find(format.KindKoe, prefix); ok {
		clip, err := s.archiveVoice(path, sample)
		if err != nil {
			s.logAudio(err)
		}
		return clip
	}
	loose := fmt.Sprintf("%s%05d", prefix, sample)
	if clip := s.Clip(loose, format.KindKoe); clip.Path != "" {
		return clip
	}
	return s.Clip(fmt.Sprintf("%04d/%s", bank, loose), format.KindKoe)
}

func (s *Sys) archiveVoice(path string, sample uint32) (audio.Clip, error) {
	file, err := os.Open(path)
	if err != nil {
		return audio.Clip{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return audio.Clip{}, err
	}
	size := info.Size()
	key := fmt.Sprintf("%s:%d:%d:%d", path, size, info.ModTime().UnixNano(), sample)
	var magic [6]byte
	if _, err := file.ReadAt(magic[:], 0); err == nil && string(magic[:]) == "KOEPAC" {
		return s.materializeClip(key, ".wav", func() ([]byte, error) {
			pack, err := assets.KoepacOpen(file, size)
			if err != nil {
				return nil, err
			}
			return pack.KoepacEntryWAV(file, size, sample)
		})
	}
	if strings.EqualFold(filepath.Ext(path), ".ovk") {
		return s.materializeAudio(key, ".ogg", func(dst *os.File) error {
			pack, err := assets.OVKOpen(file, size)
			if err != nil {
				return err
			}
			entry, ok := pack.FindByNo(sample)
			if !ok {
				return fmt.Errorf("voice %d not found in %s", sample, path)
			}
			_, err = io.Copy(dst, io.NewSectionReader(file, int64(entry.Offset), int64(entry.Size)))
			return err
		})
	}
	// An archive without KOEPAC magic or an OVK extension uses the NWK
	// index. Its entries can carry any format the regular loader accepts.
	pack, err := assets.NwkOpen(file, size)
	if err != nil {
		return audio.Clip{}, err
	}
	data, err := pack.ReadEntry(file, size, sample)
	if err != nil {
		return audio.Clip{}, err
	}
	switch {
	case bytes.HasPrefix(data, []byte("OggS")):
		return s.materializeClip(key, ".ogg", func() ([]byte, error) { return data, nil })
	case bytes.HasPrefix(data, []byte("RIFF")):
		return s.materializeClip(key, ".wav", func() ([]byte, error) { return data, nil })
	case len(data) > 4 && data[0]^assets.OWPDefaultXORKey == 'O' &&
		data[1]^assets.OWPDefaultXORKey == 'g' &&
		data[2]^assets.OWPDefaultXORKey == 'g' &&
		data[3]^assets.OWPDefaultXORKey == 'S':
		return s.materializeClip(key, ".ogg", func() ([]byte, error) {
			return assets.OWPRead(bytes.NewReader(data), int64(len(data)), assets.OWPDefaultXORKey)
		})
	default:
		return s.materializeClip(key, ".wav", func() ([]byte, error) {
			pcm, err := format.DecodeNWA(data)
			if err != nil {
				return nil, err
			}
			return pcm.WAV(), nil
		})
	}
}
